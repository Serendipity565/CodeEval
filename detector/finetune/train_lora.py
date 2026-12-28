#!/usr/bin/env python3
"""RTX 4060 (8GB VRAM) LoRA fine-tuning + Temperature Scaling calibration for DroidDetect.

Supports two experimental bases for direct thesis comparison:
  1. --base-mode droiddetect (default):
       Continual domain adaptation starting from pinned `project-droid/DroidDetect-Base-Binary`
       (ModernBERT-base + 768->256->2 head), preserving multi-model representations while
       fixing domain shift and false positives on CodeContests / homework code.
  2. --base-mode modernbert:
       Baseline trained from generic `answerdotai/ModernBERT-base` + fresh classification head
       on the exact same data/splits/hyperparameters.

Key properties:
  - Matches `detector/engine.py` exact tokenization ([CLS] + up to 510 content tokens + [SEP],
    overlap=64) and token-weighted chunk aggregation so there is zero train/inference skew.
  - Uses LoRA on ModernBERT's linear layers (`Wqkv`, `Wo`, `Wi`) + trainable projection & classifier.
  - Supports Label Smoothing (`--label-smoothing 0.05`) and optional human-class upweighting
    (`--human-weight 1.0`) to directly curb false positives and extreme overconfidence.
  - Fits Temperature Scaling (T) on the validation set to minimize NLL & ECE.
  - Merges LoRA weights back into a drop-in `exported_model/` directory strictly compatible with
    `detector/engine.py` (`pytorch_model.bin`, encoder alias check, manifest.json, calibration.json).
"""

from __future__ import annotations

import argparse
from collections import Counter, defaultdict
import copy
from datetime import datetime, timezone
import json
import math
from pathlib import Path
import random
import shutil
import statistics
import sys
import time
from typing import Any

import torch
from torch import nn
from torch.utils.data import DataLoader, Dataset
from transformers import AutoConfig, AutoModel, AutoTokenizer, get_cosine_schedule_with_warmup

DETECTOR_DIR = Path(__file__).resolve().parents[1]
if str(DETECTOR_DIR) not in sys.path:
    sys.path.insert(0, str(DETECTOR_DIR))

from model_sources import (  # noqa: E402
    CHECKPOINT_FILES,
    CHECKPOINT_REVISION,
    ENCODER_REPO,
    ENCODER_REVISION,
)
from settings import Settings  # noqa: E402

TOKEN_LIMIT = 512
OVERLAP = 64
DEFAULT_DATA_DIR = Path(__file__).resolve().parent / "data" / "codecontests_dataset_400"
DEFAULT_BASE_MODEL_DIR = Path(__file__).resolve().parent / "models" / "droiddetect-base"
DEFAULT_OUTPUT_DIR = Path(__file__).resolve().parent / "outputs" / "droiddetect_lora_v1"
MODERNBERT_LORA_TARGETS = ("Wqkv", "Wo", "Wi")


def set_seed(seed: int) -> None:
    random.seed(seed)
    torch.manual_seed(seed)
    if torch.cuda.is_available():
        torch.cuda.manual_seed_all(seed)


def load_jsonl(path: Path) -> list[dict[str, Any]]:
    if not path.is_file():
        raise FileNotFoundError(f"JSONL file not found: {path}")
    rows: list[dict[str, Any]] = []
    with path.open("r", encoding="utf-8") as fh:
        for line in fh:
            line = line.strip()
            if line:
                rows.append(json.loads(line))
    return rows


def chunk_code_tokens(
    tokenizer: Any,
    code: str,
    cls_id: int,
    sep_id: int,
    max_chunks: int,
) -> list[tuple[list[int], int]]:
    """Mirror detector/engine.py windowing: returns list of (input_ids, weight_tokens)."""
    ids = tokenizer(code, add_special_tokens=False, truncation=False)["input_ids"]
    if not ids:
        return []
    capacity = TOKEN_LIMIT - 2
    step = capacity - OVERLAP
    chunks: list[tuple[list[int], int]] = []
    covered = 0
    for start in range(0, len(ids), step):
        end = min(start + capacity, len(ids))
        window = [cls_id, *ids[start:end], sep_id]
        weight = end - covered
        chunks.append((window, weight))
        covered = end
        if end == len(ids) or len(chunks) >= max_chunks:
            break
    return chunks


class ChunkDataset(Dataset):
    """Stores pre-tokenized sliding windows for fast, deterministic training & evaluation."""

    def __init__(
        self,
        samples: list[dict[str, Any]],
        tokenizer: Any,
        cls_id: int,
        sep_id: int,
        max_chunks_per_sample: int,
    ) -> None:
        self.items: list[dict[str, Any]] = []
        self.samples = samples
        for sample_idx, row in enumerate(samples):
            code = str(row.get("code") or "")
            if not code.strip():
                continue
            chunks = chunk_code_tokens(tokenizer, code, cls_id, sep_id, max_chunks_per_sample)
            for chunk_idx, (input_ids, weight_tokens) in enumerate(chunks):
                self.items.append({
                    "sample_idx": sample_idx,
                    "chunk_idx": chunk_idx,
                    "input_ids": input_ids,
                    "weight_tokens": weight_tokens,
                    "label": int(row["label"]),
                })

    def __len__(self) -> int:
        return len(self.items)

    def __getitem__(self, idx: int) -> dict[str, Any]:
        return self.items[idx]


def make_collate_fn(pad_token_id: int):
    def collate(batch: list[dict[str, Any]]) -> dict[str, Any]:
        max_len = max(len(item["input_ids"]) for item in batch)
        input_ids = torch.full((len(batch), max_len), pad_token_id, dtype=torch.long)
        attention_mask = torch.zeros((len(batch), max_len), dtype=torch.long)
        labels = torch.tensor([item["label"] for item in batch], dtype=torch.long)
        sample_indices = [item["sample_idx"] for item in batch]
        weight_tokens = [item["weight_tokens"] for item in batch]
        for i, item in enumerate(batch):
            seq = item["input_ids"]
            input_ids[i, : len(seq)] = torch.tensor(seq, dtype=torch.long)
            attention_mask[i, : len(seq)] = 1
        return {
            "input_ids": input_ids,
            "attention_mask": attention_mask,
            "labels": labels,
            "sample_indices": sample_indices,
            "weight_tokens": weight_tokens,
        }

    return collate


class TrainableClassifier(nn.Module):
    """Matches detector/engine.py Classifier with masked mean pooling for batched training."""

    def __init__(self, encoder: nn.Module, hidden_size: int) -> None:
        super().__init__()
        self.text_encoder = encoder
        self.text_projection = nn.Linear(hidden_size, 256)
        self.classifier = nn.Linear(256, 2)

    def forward(self, input_ids: torch.Tensor, attention_mask: torch.Tensor) -> torch.Tensor:
        last_hidden = self.text_encoder(
            input_ids=input_ids, attention_mask=attention_mask
        ).last_hidden_state
        mask = attention_mask.unsqueeze(-1).type_as(last_hidden)
        pooled = (last_hidden * mask).sum(dim=1) / mask.sum(dim=1).clamp(min=1e-6)
        return self.classifier(torch.relu(self.text_projection(pooled)))


class ExportClassifier(nn.Module):
    """Exact state_dict layout required by detector/engine.py strict loader."""

    def __init__(self, encoder: nn.Module, text_projection: nn.Linear, classifier: nn.Linear) -> None:
        super().__init__()
        self.text_encoder = encoder
        self.additional_loss = nn.Module()
        self.additional_loss.sentence_embedder = encoder
        self.text_projection = text_projection
        self.classifier = classifier


def verify_tokenizer_special_tokens(tokenizer: Any) -> tuple[int, int, int]:
    cls_id = tokenizer.cls_token_id
    sep_id = tokenizer.sep_token_id
    pad_id = tokenizer.pad_token_id
    if cls_id is None or sep_id is None:
        raise RuntimeError("Tokenizer is missing cls_token_id or sep_token_id.")
    if pad_id is None:
        pad_id = sep_id
    return int(cls_id), int(sep_id), int(pad_id)


def build_base_model(
    base_mode: str,
    base_model_dir: Path,
    download_if_missing: bool,
) -> tuple[TrainableClassifier, Any, Path | None]:
    if base_mode == "droiddetect":
        manifest_path = base_model_dir / "manifest.json"
        if not manifest_path.is_file():
            if download_if_missing:
                from download_models import download
                print(f"[info] Downloading pinned DroidDetect artifacts to {base_model_dir}...", flush=True)
                download(Settings(
                    provider="droiddetect",
                    token="train",
                    cpu_threads=4,
                    max_code_bytes=100000,
                    device="auto",
                    model_dir=base_model_dir,
                ))
            else:
                raise FileNotFoundError(
                    f"DroidDetect artifacts not found in {base_model_dir}. "
                    "Pass --download-if-missing to download pinned weights first."
                )
        tokenizer = AutoTokenizer.from_pretrained(base_model_dir / "droiddetect", local_files_only=True, use_fast=True)
        config = AutoConfig.from_pretrained(base_model_dir / "encoder", local_files_only=True)
        config.reference_compile = False
        encoder = AutoModel.from_config(config, attn_implementation="sdpa")
        model = TrainableClassifier(encoder, config.hidden_size)

        raw_state = torch.load(
            base_model_dir / "droiddetect" / "pytorch_model.bin",
            map_location="cpu",
            weights_only=True,
        )
        filtered = {
            k: v for k, v in raw_state.items()
            if not k.startswith("additional_loss.sentence_embedder.")
        }
        model.load_state_dict(filtered, strict=True)
        return model, tokenizer, base_model_dir

    # Generic ModernBERT-base baseline (trained from scratch on the classification head)
    print(f"[info] Loading generic {ENCODER_REPO} (revision={ENCODER_REVISION})...", flush=True)
    tokenizer = AutoTokenizer.from_pretrained(ENCODER_REPO, revision=ENCODER_REVISION, use_fast=True)
    config = AutoConfig.from_pretrained(ENCODER_REPO, revision=ENCODER_REVISION)
    config.reference_compile = False
    encoder = AutoModel.from_pretrained(
        ENCODER_REPO,
        revision=ENCODER_REVISION,
        config=config,
        attn_implementation="sdpa",
    )
    model = TrainableClassifier(encoder, config.hidden_size)
    return model, tokenizer, None


def apply_finetune_strategy(
    model: TrainableClassifier,
    finetune_mode: str,
    lora_r: int,
    lora_alpha: int,
    lora_dropout: float,
    grad_checkpointing: bool,
) -> bool:
    if grad_checkpointing and hasattr(model.text_encoder, "gradient_checkpointing_enable"):
        model.text_encoder.gradient_checkpointing_enable()

    if finetune_mode == "lora":
        try:
            from peft import LoraConfig, get_peft_model
        except ImportError as exc:
            raise RuntimeError(
                "Missing dependency `peft`. Install with: "
                "pip install -r finetune/requirements-finetune.txt"
            ) from exc
        lora_cfg = LoraConfig(
            r=lora_r,
            lora_alpha=lora_alpha,
            lora_dropout=lora_dropout,
            bias="none",
            target_modules=list(MODERNBERT_LORA_TARGETS),
        )
        model.text_encoder = get_peft_model(model.text_encoder, lora_cfg)
        # Keep classification head fully trainable
        for param in model.text_projection.parameters():
            param.requires_grad = True
        for param in model.classifier.parameters():
            param.requires_grad = True
        return True

    # Full fine-tuning
    for param in model.parameters():
        param.requires_grad = True
    return False


def compute_roc_auc(labels: list[int], scores: list[float]) -> float | None:
    positives = sum(1 for y in labels if y == 1)
    negatives = sum(1 for y in labels if y == 0)
    if positives == 0 or negatives == 0:
        return None
    indexed = sorted(enumerate(scores), key=lambda item: item[1])
    ranks = [0.0] * len(scores)
    i = 0
    while i < len(indexed):
        j = i
        while j + 1 < len(indexed) and indexed[j + 1][1] == indexed[i][1]:
            j += 1
        avg_rank = (i + j) / 2.0 + 1.0
        for k in range(i, j + 1):
            ranks[indexed[k][0]] = avg_rank
        i = j + 1
    sum_pos_ranks = sum(rank for rank, y in zip(ranks, labels) if y == 1)
    return (sum_pos_ranks - positives * (positives + 1) / 2.0) / (positives * negatives)


def compute_ece(labels: list[int], scores: list[float], n_bins: int = 10) -> float | None:
    if not labels:
        return None
    n = len(labels)
    ece = 0.0
    for b in range(n_bins):
        lo = b / n_bins
        hi = (b + 1) / n_bins
        if b == n_bins - 1:
            members = [(y, s) for y, s in zip(labels, scores) if lo <= s <= hi]
        else:
            members = [(y, s) for y, s in zip(labels, scores) if lo <= s < hi]
        if not members:
            continue
        acc = sum(1 for y, _ in members if y == 1) / len(members)
        conf = sum(s for _, s in members) / len(members)
        ece += (len(members) / n) * abs(acc - conf)
    return ece


@torch.inference_mode()
def collect_sample_logits(
    model: nn.Module,
    dataset: ChunkDataset,
    loader: DataLoader,
    device: torch.device,
    amp_dtype: torch.dtype | None,
) -> list[dict[str, Any]]:
    """Aggregate chunk logits per sample using exact token-coverage weighting."""
    model.eval()
    weighted_logits: dict[int, torch.Tensor] = {}
    weight_sums: dict[int, float] = defaultdict(float)

    for batch in loader:
        input_ids = batch["input_ids"].to(device, non_blocking=True)
        attention_mask = batch["attention_mask"].to(device, non_blocking=True)
        if amp_dtype is not None:
            with torch.amp.autocast(device_type=device.type, dtype=amp_dtype):
                logits = model(input_ids=input_ids, attention_mask=attention_mask)
        else:
            logits = model(input_ids=input_ids, attention_mask=attention_mask)
        logits_cpu = logits.float().cpu()
        for idx, w, row_logit in zip(batch["sample_indices"], batch["weight_tokens"], logits_cpu):
            if idx not in weighted_logits:
                weighted_logits[idx] = row_logit * float(w)
            else:
                weighted_logits[idx] += row_logit * float(w)
            weight_sums[idx] += float(w)

    results: list[dict[str, Any]] = []
    for sample_idx, row in enumerate(dataset.samples):
        if sample_idx not in weighted_logits or weight_sums[sample_idx] <= 0:
            continue
        avg_logit = weighted_logits[sample_idx] / weight_sums[sample_idx]
        results.append({
            "sample_id": row.get("sample_id", f"S{sample_idx}"),
            "problem_id": row.get("problem_id"),
            "problem_name": row.get("problem_name"),
            "language": row.get("language"),
            "bucket": row.get("bucket"),
            "generator": row.get("generator"),
            "generator_group": row.get("generator_group") or ("human" if row.get("label") == 0 else "seen"),
            "label": int(row["label"]),
            "logit0": float(avg_logit[0].item()),
            "logit1": float(avg_logit[1].item()),
        })
    return results


def fit_temperature(val_records: list[dict[str, Any]]) -> dict[str, float]:
    """Optimize scalar temperature T > 0 on validation logits to minimize NLL."""
    logits = torch.tensor([[r["logit0"], r["logit1"]] for r in val_records], dtype=torch.float64)
    labels = torch.tensor([r["label"] for r in val_records], dtype=torch.long)
    criterion = nn.CrossEntropyLoss()

    with torch.no_grad():
        nll_before = float(criterion(logits, labels).item())
        probs_before = torch.softmax(logits, dim=-1)[:, 1].tolist()
        ece_before = compute_ece(labels.tolist(), probs_before) or 0.0

    log_t = nn.Parameter(torch.zeros(1, dtype=torch.float64))
    optimizer = torch.optim.LBFGS([log_t], lr=0.1, max_iter=100, line_search_fn="strong_wolfe")

    def closure():
        optimizer.zero_grad()
        temp = torch.exp(log_t).clamp(min=0.1, max=10.0)
        loss = criterion(logits / temp, labels)
        loss.backward()
        return loss

    optimizer.step(closure)
    best_t = float(torch.exp(log_t).clamp(min=0.1, max=10.0).item())

    with torch.no_grad():
        nll_after = float(criterion(logits / best_t, labels).item())
        probs_after = torch.softmax(logits / best_t, dim=-1)[:, 1].tolist()
        ece_after = compute_ece(labels.tolist(), probs_after) or 0.0

    return {
        "temperature": round(best_t, 6),
        "val_nll_before": round(nll_before, 6),
        "val_nll_after": round(nll_after, 6),
        "val_ece_before": round(ece_before, 6),
        "val_ece_after": round(ece_after, 6),
    }


def evaluate_records(
    records: list[dict[str, Any]],
    temperature: float = 1.0,
    threshold: float = 0.5,
) -> dict[str, Any]:
    if not records:
        return {"count": 0}
    logits = torch.tensor([[r["logit0"], r["logit1"]] for r in records], dtype=torch.float64)
    probs = torch.softmax(logits / temperature, dim=-1)[:, 1].tolist()
    labels = [r["label"] for r in records]
    preds = [1 if p >= threshold else 0 for p in probs]

    tp = sum(1 for y, yp in zip(labels, preds) if y == 1 and yp == 1)
    fp = sum(1 for y, yp in zip(labels, preds) if y == 0 and yp == 1)
    tn = sum(1 for y, yp in zip(labels, preds) if y == 0 and yp == 0)
    fn = sum(1 for y, yp in zip(labels, preds) if y == 1 and yp == 0)

    n = len(labels)
    acc = (tp + tn) / n
    humans = [p for y, p in zip(labels, probs) if y == 0]
    ais = [p for y, p in zip(labels, probs) if y == 1]

    prec_pos = tp / (tp + fp) if (tp + fp) else 0.0
    rec_pos = tp / (tp + fn) if (tp + fn) else 0.0
    f1_pos = (2 * prec_pos * rec_pos / (prec_pos + rec_pos)) if (prec_pos + rec_pos) else 0.0

    prec_neg = tn / (tn + fn) if (tn + fn) else 0.0
    rec_neg = tn / (tn + fp) if (tn + fp) else 0.0
    f1_neg = (2 * prec_neg * rec_neg / (prec_neg + rec_neg)) if (prec_neg + rec_neg) else 0.0

    auc = compute_roc_auc(labels, probs)
    ece = compute_ece(labels, probs, n_bins=10)
    brier = sum((p - y) ** 2 for y, p in zip(labels, probs)) / n

    out: dict[str, Any] = {
        "count": n,
        "human_count": len(humans),
        "ai_count": len(ais),
        "accuracy": round(acc, 4),
        "macro_f1": round((f1_pos + f1_neg) / 2.0, 4),
        "f1_ai": round(f1_pos, 4),
        "precision_ai": round(prec_pos, 4),
        "recall_ai": round(rec_pos, 4),
        "roc_auc": round(auc, 4) if auc is not None else None,
        "ece_10bin": round(ece, 4) if ece is not None else None,
        "brier_score": round(brier, 4),
        "tp": tp,
        "fp": fp,
        "tn": tn,
        "fn": fn,
    }
    if humans:
        out["human_fpr"] = round(sum(1 for p in humans if p >= threshold) / len(humans), 4)
        out["human_high_ge_80"] = round(sum(1 for p in humans if p >= 0.80) / len(humans), 4)
        out["human_extreme_ge_95"] = round(sum(1 for p in humans if p >= 0.95) / len(humans), 4)
        out["human_mean_score"] = round(statistics.mean(humans), 4)
    if ais:
        out["ai_recall"] = round(sum(1 for p in ais if p >= threshold) / len(ais), 4)
        out["ai_mean_score"] = round(statistics.mean(ais), 4)
    return out


def evaluate_full_breakdown(
    records: list[dict[str, Any]],
    temperature: float,
    threshold: float,
) -> dict[str, Any]:
    by_lang: dict[str, list[dict[str, Any]]] = defaultdict(list)
    by_group: dict[str, list[dict[str, Any]]] = defaultdict(list)
    by_gen: dict[str, list[dict[str, Any]]] = defaultdict(list)

    for r in records:
        by_lang[str(r.get("language") or "unknown")].append(r)
        by_group[str(r.get("generator_group") or "unknown")].append(r)
        by_gen[str(r.get("generator") or "unknown")].append(r)

    # Also build paired Seen-vs-Human and Unseen-vs-Human subsets for thesis tables
    humans = [r for r in records if r["label"] == 0]
    seen_ais = [r for r in records if r["label"] == 1 and r.get("generator_group") == "seen"]
    unseen_ais = [r for r in records if r["label"] == 1 and r.get("generator_group") == "unseen"]

    return {
        "overall": evaluate_records(records, temperature, threshold),
        "seen_vs_human": evaluate_records(humans + seen_ais, temperature, threshold) if seen_ais else None,
        "unseen_vs_human": evaluate_records(humans + unseen_ais, temperature, threshold) if unseen_ais else None,
        "by_language": {k: evaluate_records(v, temperature, threshold) for k, v in sorted(by_lang.items())},
        "by_generator_group": {k: evaluate_records(v, temperature, threshold) for k, v in sorted(by_group.items())},
        "by_generator": {k: evaluate_records(v, temperature, threshold) for k, v in sorted(by_gen.items())},
    }


def export_dropin_model(
    model: TrainableClassifier,
    is_lora: bool,
    tokenizer: Any,
    source_droid_dir: Path | None,
    export_dir: Path,
    calibration: dict[str, float],
    metadata: dict[str, Any],
) -> None:
    """Export merged weights in exact detector/engine.py directory layout."""
    model_cpu = model.to("cpu").eval()
    if is_lora:
        merged_encoder = model_cpu.text_encoder.merge_and_unload()
    else:
        merged_encoder = model_cpu.text_encoder

    export_module = ExportClassifier(
        merged_encoder,
        model_cpu.text_projection,
        model_cpu.classifier,
    ).to(dtype=torch.float32).eval()

    encoder_dir = export_dir / "encoder"
    ckpt_dir = export_dir / "droiddetect"
    encoder_dir.mkdir(parents=True, exist_ok=True)
    ckpt_dir.mkdir(parents=True, exist_ok=True)

    # Save encoder config
    merged_encoder.config.save_pretrained(encoder_dir)

    # Save tokenizer + model card metadata
    if source_droid_dir is not None and (source_droid_dir / "droiddetect").is_dir():
        for fname in CHECKPOINT_FILES:
            if fname == "pytorch_model.bin":
                continue
            src = source_droid_dir / "droiddetect" / fname
            if src.is_file():
                shutil.copy2(src, ckpt_dir / fname)
    else:
        tokenizer.save_pretrained(ckpt_dir)
        (ckpt_dir / "config.json").write_text(
            json.dumps({"num_classes": 2, "projection_dim": 256, "base_mode": metadata["base_mode"]}, indent=2) + "\n",
            encoding="utf-8",
        )
        (ckpt_dir / "README.md").write_text(
            "# Fine-tuned ModernBERT Binary Code Detector\n", encoding="utf-8"
        )

    torch.save(export_module.state_dict(), ckpt_dir / "pytorch_model.bin")

    # Manifest retains the revision keys verified by detector/engine.py, plus finetune provenance
    manifest = {
        "encoder": {"repo": ENCODER_REPO, "revision": ENCODER_REVISION},
        "checkpoint": {"repo": "local-finetuned", "revision": CHECKPOINT_REVISION},
        "finetune_metadata": metadata,
        "calibration": calibration,
    }
    (export_dir / "manifest.json").write_text(
        json.dumps(manifest, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
    )
    (export_dir / "calibration.json").write_text(
        json.dumps(calibration, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
    )


def fmt_pct(v: float | None) -> str:
    return "-" if v is None else f"{v * 100:.2f}%"


def fmt_num(v: float | None) -> str:
    return "-" if v is None else f"{v:.4f}"


def render_train_markdown(summary: dict[str, Any]) -> str:
    cfg = summary["config"]
    cal = summary["calibration"]
    raw_t = summary["test_raw"]["overall"]
    cal_t = summary["test_calibrated"]["overall"]
    seen_cal = summary["test_calibrated"].get("seen_vs_human")
    unseen_cal = summary["test_calibrated"].get("unseen_vs_human")

    lines = [
        f"# 微调训练与测试报告（`{cfg['base_mode']}` + `{cfg['finetune_mode']}`）",
        "",
        f"- 训练时间：`{summary['finished_at']}`（总耗时 `{summary['elapsed_sec']}s`）",
        f"- 训练设备：`{summary['device']}`，混合精度：`{summary['amp_dtype']}`",
        f"- 可训练参数：`{summary['trainable_params']:,}` / `{summary['total_params']:,}`（`{summary['trainable_ratio']}%`）",
        f"- 最佳验证 Epoch：`{summary['best_epoch']}`（验证指标 `{cfg['select_metric']} = {summary['best_val_metric']}`）",
        f"- 温度缩放校准：`T = {cal['temperature']}`（Val NLL `{cal['val_nll_before']:.4f} -> {cal['val_nll_after']:.4f}`，Val ECE `{cal['val_ece_before']:.4f} -> {cal['val_ece_after']:.4f}`）",
        "",
        "## 一、测试集总体结果（未校准 vs 温度校准后）",
        "",
        "| 评估模式 | Accuracy | Macro-F1 | ROC-AUC | 人类 FPR | 人类 ≥80% | 人类 ≥95% | AI Recall | ECE(10-bin) |",
        "| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |",
        (
            f"| 原始未校准 (T=1.0) | {fmt_pct(raw_t['accuracy'])} | {fmt_pct(raw_t['macro_f1'])} | "
            f"{fmt_num(raw_t['roc_auc'])} | {fmt_pct(raw_t.get('human_fpr'))} | "
            f"{fmt_pct(raw_t.get('human_high_ge_80'))} | {fmt_pct(raw_t.get('human_extreme_ge_95'))} | "
            f"{fmt_pct(raw_t.get('ai_recall'))} | {fmt_num(raw_t['ece_10bin'])} |"
        ),
        (
            f"| 温度校准后 (T={cal['temperature']:.3f}) | {fmt_pct(cal_t['accuracy'])} | {fmt_pct(cal_t['macro_f1'])} | "
            f"{fmt_num(cal_t['roc_auc'])} | {fmt_pct(cal_t.get('human_fpr'))} | "
            f"{fmt_pct(cal_t.get('human_high_ge_80'))} | {fmt_pct(cal_t.get('human_extreme_ge_95'))} | "
            f"{fmt_pct(cal_t.get('ai_recall'))} | {fmt_num(cal_t['ece_10bin'])} |"
        ),
        "",
    ]

    if seen_cal or unseen_cal:
        lines.append("## 二、Seen LLM vs Unseen LLM 泛化对比（校准后）")
        lines.append("")
        lines.append("| 测试子集 | 样本数 | Accuracy | Macro-F1 | ROC-AUC | 人类 FPR | AI Recall | ECE |")
        lines.append("| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |")
        for title, block in (("Seen LLM vs Human", seen_cal), ("Unseen LLM vs Human", unseen_cal)):
            if not block:
                continue
            lines.append(
                f"| {title} | {block['count']} | {fmt_pct(block['accuracy'])} | {fmt_pct(block['macro_f1'])} | "
                f"{fmt_num(block['roc_auc'])} | {fmt_pct(block.get('human_fpr'))} | "
                f"{fmt_pct(block.get('ai_recall'))} | {fmt_num(block['ece_10bin'])} |"
            )
        lines.append("")

    lines.append("## 三、按语言分项（校准后）")
    lines.append("")
    lines.append("| 语言 | 样本数 | Macro-F1 | ROC-AUC | 人类 FPR | 人类 ≥80% | AI Recall | ECE |")
    lines.append("| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |")
    for lang, block in sorted(summary["test_calibrated"]["by_language"].items()):
        lines.append(
            f"| {lang} | {block['count']} | {fmt_pct(block['macro_f1'])} | {fmt_num(block['roc_auc'])} | "
            f"{fmt_pct(block.get('human_fpr'))} | {fmt_pct(block.get('human_high_ge_80'))} | "
            f"{fmt_pct(block.get('ai_recall'))} | {fmt_num(block['ece_10bin'])} |"
        )
    lines.append("")

    lines.append("## 四、按生成模型分项（校准后）")
    lines.append("")
    lines.append("| 生成来源 | 样本数 | 误报/检出率 | 平均 AI 分 |")
    lines.append("| --- | ---: | ---: | ---: |")
    for gen, block in sorted(summary["test_calibrated"]["by_generator"].items()):
        rate = block.get("human_fpr") if block.get("human_count") else block.get("ai_recall")
        mean_s = block.get("human_mean_score") if block.get("human_count") else block.get("ai_mean_score")
        lines.append(f"| {gen} | {block['count']} | {fmt_pct(rate)} | {fmt_pct(mean_s)} |")
    lines.append("")
    return "\n".join(lines) + "\n"


def build_arg_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        description="Fine-tune DroidDetect-Base-Binary (or ModernBERT-base) with LoRA + Temperature Scaling."
    )
    parser.add_argument(
        "--data-dir",
        type=Path,
        default=DEFAULT_DATA_DIR,
        help=f"Directory containing train.jsonl, val.jsonl, test.jsonl (default: {DEFAULT_DATA_DIR}).",
    )
    parser.add_argument(
        "--base-mode",
        choices=("droiddetect", "modernbert"),
        default="droiddetect",
        help="droiddetect: continual adaptation from DroidDetect-Base-Binary; modernbert: generic baseline (default: droiddetect).",
    )
    parser.add_argument(
        "--base-model-dir",
        type=Path,
        default=DEFAULT_BASE_MODEL_DIR,
        help=f"Local pinned DroidDetect artifacts dir for --base-mode droiddetect (default: {DEFAULT_BASE_MODEL_DIR}).",
    )
    parser.add_argument(
        "--download-if-missing",
        action="store_true",
        default=False,
        help="Auto-download pinned DroidDetect weights into --base-model-dir if absent.",
    )
    parser.add_argument(
        "--finetune-mode",
        choices=("lora", "full"),
        default="lora",
        help="Parameter adaptation mode (default: lora).",
    )
    parser.add_argument("--lora-r", type=int, default=16, help="LoRA rank r (default: 16).")
    parser.add_argument("--lora-alpha", type=int, default=32, help="LoRA alpha (default: 32).")
    parser.add_argument("--lora-dropout", type=float, default=0.05, help="LoRA dropout (default: 0.05).")
    parser.add_argument("--epochs", type=int, default=3, help="Training epochs (default: 3).")
    parser.add_argument("--batch-size", type=int, default=8, help="Per-step batch size (default: 8, fits 8GB VRAM).")
    parser.add_argument("--eval-batch-size", type=int, default=16, help="Evaluation batch size (default: 16).")
    parser.add_argument("--grad-accum", type=int, default=4, help="Gradient accumulation steps (default: 4, eff batch=32).")
    parser.add_argument("--lr", type=float, default=5e-5, help="Learning rate for LoRA / encoder params (default: 5e-5).")
    parser.add_argument("--head-lr", type=float, default=1e-4, help="Learning rate for projection & classifier head (default: 1e-4).")
    parser.add_argument("--weight-decay", type=float, default=0.01, help="AdamW weight decay (default: 0.01).")
    parser.add_argument("--warmup-ratio", type=float, default=0.1, help="Warmup ratio (default: 0.1).")
    parser.add_argument("--label-smoothing", type=float, default=0.05, help="Cross-entropy label smoothing (default: 0.05).")
    parser.add_argument(
        "--human-weight",
        type=float,
        default=1.0,
        help="Class weight for human class (label=0); set e.g. 1.2 to penalize false positives more (default: 1.0).",
    )
    parser.add_argument("--max-train-chunks", type=int, default=3, help="Max 512-token chunks per training sample (default: 3).")
    parser.add_argument("--max-eval-chunks", type=int, default=16, help="Max 512-token chunks per val/test sample (default: 16).")
    parser.add_argument(
        "--select-metric",
        choices=("macro_f1", "roc_auc"),
        default="macro_f1",
        help="Validation metric to select best checkpoint (default: macro_f1).",
    )
    parser.add_argument("--grad-checkpointing", action="store_true", default=False, help="Enable gradient checkpointing.")
    parser.add_argument("--device", choices=("auto", "cuda", "cpu"), default="auto", help="Training device (default: auto).")
    parser.add_argument("--num-workers", type=int, default=0, help="DataLoader workers (default: 0 for Windows safety).")
    parser.add_argument("--seed", type=int, default=42, help="Random seed (default: 42).")
    parser.add_argument(
        "--output-dir",
        type=Path,
        default=DEFAULT_OUTPUT_DIR,
        help=f"Output directory for exported_model/ and training reports (default: {DEFAULT_OUTPUT_DIR}).",
    )
    return parser


def main() -> int:
    args = build_arg_parser().parse_args()
    set_seed(args.seed)

    if args.device == "cuda":
        if not torch.cuda.is_available():
            raise RuntimeError("--device cuda requested, but CUDA is not available.")
        device = torch.device("cuda:0")
    elif args.device == "cpu":
        device = torch.device("cpu")
    else:
        device = torch.device("cuda:0" if torch.cuda.is_available() else "cpu")

    if device.type == "cuda":
        amp_dtype = torch.bfloat16 if torch.cuda.is_bf16_supported() else torch.float16
        device_name = torch.cuda.get_device_name(device)
    else:
        amp_dtype = None
        device_name = "CPU"

    train_rows = load_jsonl(args.data_dir / "train.jsonl")
    val_rows = load_jsonl(args.data_dir / "val.jsonl")
    test_rows = load_jsonl(args.data_dir / "test.jsonl")

    # Verify strict problem-level isolation across splits
    train_pids = {r.get("problem_id") for r in train_rows if r.get("problem_id")}
    val_pids = {r.get("problem_id") for r in val_rows if r.get("problem_id")}
    test_pids = {r.get("problem_id") for r in test_rows if r.get("problem_id")}
    if (train_pids & val_pids) or (train_pids & test_pids) or (val_pids & test_pids):
        raise RuntimeError("Problem ID overlap detected across train/val/test splits! Aborting to prevent leakage.")

    model, tokenizer, source_droid_dir = build_base_model(
        args.base_mode, args.base_model_dir, args.download_if_missing
    )
    cls_id, sep_id, pad_id = verify_tokenizer_special_tokens(tokenizer)
    is_lora = apply_finetune_strategy(
        model,
        args.finetune_mode,
        args.lora_r,
        args.lora_alpha,
        args.lora_dropout,
        args.grad_checkpointing,
    )
    model = model.to(device)

    total_params = sum(p.numel() for p in model.parameters())
    trainable_params = sum(p.numel() for p in model.parameters() if p.requires_grad)
    trainable_ratio = round(100.0 * trainable_params / max(1, total_params), 2)

    print(f"[info] Device         : {device} ({device_name}), amp={amp_dtype}", flush=True)
    print(f"[info] Base / Mode    : {args.base_mode} / {args.finetune_mode}", flush=True)
    print(f"[info] Trainable      : {trainable_params:,} / {total_params:,} ({trainable_ratio}%)", flush=True)
    print(
        f"[info] Samples        : train={len(train_rows)}, val={len(val_rows)}, test={len(test_rows)}",
        flush=True,
    )

    train_ds = ChunkDataset(train_rows, tokenizer, cls_id, sep_id, args.max_train_chunks)
    val_ds = ChunkDataset(val_rows, tokenizer, cls_id, sep_id, args.max_eval_chunks)
    test_ds = ChunkDataset(test_rows, tokenizer, cls_id, sep_id, args.max_eval_chunks)
    print(
        f"[info] Token windows  : train={len(train_ds)}, val={len(val_ds)}, test={len(test_ds)}",
        flush=True,
    )

    collate_fn = make_collate_fn(pad_id)
    train_loader = DataLoader(
        train_ds,
        batch_size=args.batch_size,
        shuffle=True,
        collate_fn=collate_fn,
        num_workers=args.num_workers,
        pin_memory=(device.type == "cuda"),
    )
    val_loader = DataLoader(
        val_ds,
        batch_size=args.eval_batch_size,
        shuffle=False,
        collate_fn=collate_fn,
        num_workers=args.num_workers,
        pin_memory=(device.type == "cuda"),
    )
    test_loader = DataLoader(
        test_ds,
        batch_size=args.eval_batch_size,
        shuffle=False,
        collate_fn=collate_fn,
        num_workers=args.num_workers,
        pin_memory=(device.type == "cuda"),
    )

    encoder_params = [p for n, p in model.named_parameters() if p.requires_grad and n.startswith("text_encoder.")]
    head_params = [p for n, p in model.named_parameters() if p.requires_grad and not n.startswith("text_encoder.")]
    optimizer = torch.optim.AdamW(
        [
            {"params": encoder_params, "lr": args.lr},
            {"params": head_params, "lr": args.head_lr},
        ],
        weight_decay=args.weight_decay,
    )

    steps_per_epoch = max(1, math.ceil(len(train_loader) / max(1, args.grad_accum)))
    total_steps = steps_per_epoch * args.epochs
    warmup_steps = int(round(total_steps * args.warmup_ratio))
    scheduler = get_cosine_schedule_with_warmup(optimizer, warmup_steps, total_steps)

    class_weights = torch.tensor([args.human_weight, 1.0], dtype=torch.float32, device=device)
    criterion = nn.CrossEntropyLoss(weight=class_weights, label_smoothing=args.label_smoothing)
    scaler = torch.amp.GradScaler("cuda", enabled=(device.type == "cuda" and amp_dtype == torch.float16))

    best_metric = -1.0
    best_epoch = 0
    best_state_cpu: dict[str, torch.Tensor] | None = None
    history: list[dict[str, Any]] = []
    start_ts = time.perf_counter()

    for epoch in range(1, args.epochs + 1):
        model.train()
        optimizer.zero_grad(set_to_none=True)
        running_loss = 0.0
        n_batches = 0
        ep_start = time.perf_counter()

        for step, batch in enumerate(train_loader, start=1):
            input_ids = batch["input_ids"].to(device, non_blocking=True)
            attention_mask = batch["attention_mask"].to(device, non_blocking=True)
            labels = batch["labels"].to(device, non_blocking=True)

            if amp_dtype is not None:
                with torch.amp.autocast(device_type=device.type, dtype=amp_dtype):
                    logits = model(input_ids=input_ids, attention_mask=attention_mask)
                    loss = criterion(logits, labels) / args.grad_accum
            else:
                logits = model(input_ids=input_ids, attention_mask=attention_mask)
                loss = criterion(logits, labels) / args.grad_accum

            if scaler.is_enabled():
                scaler.scale(loss).backward()
            else:
                loss.backward()

            running_loss += float(loss.item() * args.grad_accum)
            n_batches += 1

            if step % args.grad_accum == 0 or step == len(train_loader):
                if scaler.is_enabled():
                    scaler.unscale_(optimizer)
                    torch.nn.utils.clip_grad_norm_(model.parameters(), 1.0)
                    scaler.step(optimizer)
                    scaler.update()
                else:
                    torch.nn.utils.clip_grad_norm_(model.parameters(), 1.0)
                    optimizer.step()
                scheduler.step()
                optimizer.zero_grad(set_to_none=True)

            if step % 50 == 0 or step == len(train_loader):
                print(
                    f"[epoch {epoch}/{args.epochs}] step {step}/{len(train_loader)} "
                    f"loss={running_loss / max(1, n_batches):.4f}",
                    flush=True,
                )

        val_records = collect_sample_logits(model, val_ds, val_loader, device, amp_dtype)
        val_metrics = evaluate_records(val_records, temperature=1.0, threshold=0.5)
        score_val = float(val_metrics.get(args.select_metric) or 0.0)
        ep_sec = round(time.perf_counter() - ep_start, 1)
        ep_entry = {
            "epoch": epoch,
            "train_loss": round(running_loss / max(1, n_batches), 4),
            "elapsed_sec": ep_sec,
            "val_metrics": val_metrics,
        }
        history.append(ep_entry)
        print(
            f"[val epoch {epoch}] macro_f1={val_metrics['macro_f1']} auc={val_metrics['roc_auc']} "
            f"human_fpr={val_metrics.get('human_fpr')} ai_recall={val_metrics.get('ai_recall')} "
            f"ece={val_metrics['ece_10bin']} ({ep_sec}s)",
            flush=True,
        )

        if score_val > best_metric:
            best_metric = score_val
            best_epoch = epoch
            best_state_cpu = {k: v.detach().cpu().clone() for k, v in model.state_dict().items()}

    if best_state_cpu is not None:
        model.load_state_dict(best_state_cpu)
        print(f"[info] Restored best checkpoint from epoch {best_epoch} ({args.select_metric}={best_metric:.4f})", flush=True)

    # Fit temperature scaling on validation set
    val_best_records = collect_sample_logits(model, val_ds, val_loader, device, amp_dtype)
    calibration = fit_temperature(val_best_records)
    print(f"[info] Calibration: {json.dumps(calibration)}", flush=True)

    # Evaluate on held-out test split (raw T=1.0 and calibrated T)
    test_records = collect_sample_logits(model, test_ds, test_loader, device, amp_dtype)
    test_raw = evaluate_full_breakdown(test_records, temperature=1.0, threshold=0.5)
    test_cal = evaluate_full_breakdown(test_records, temperature=calibration["temperature"], threshold=0.5)

    args.output_dir.mkdir(parents=True, exist_ok=True)
    export_dir = args.output_dir / "exported_model"
    elapsed_total = round(time.perf_counter() - start_ts, 2)

    config_record = {
        "base_mode": args.base_mode,
        "finetune_mode": args.finetune_mode,
        "lora_r": args.lora_r,
        "lora_alpha": args.lora_alpha,
        "lora_dropout": args.lora_dropout,
        "epochs": args.epochs,
        "batch_size": args.batch_size,
        "grad_accum": args.grad_accum,
        "lr": args.lr,
        "head_lr": args.head_lr,
        "label_smoothing": args.label_smoothing,
        "human_weight": args.human_weight,
        "select_metric": args.select_metric,
        "seed": args.seed,
        "data_dir": str(args.data_dir),
    }

    export_dropin_model(
        model=model,
        is_lora=is_lora,
        tokenizer=tokenizer,
        source_droid_dir=source_droid_dir,
        export_dir=export_dir,
        calibration=calibration,
        metadata={
            **config_record,
            "best_epoch": best_epoch,
            "best_val_metric": round(best_metric, 4),
            "exported_at": datetime.now(timezone.utc).isoformat(),
        },
    )

    summary = {
        "finished_at": datetime.now(timezone.utc).isoformat(),
        "elapsed_sec": elapsed_total,
        "device": f"{device} ({device_name})",
        "amp_dtype": str(amp_dtype) if amp_dtype is not None else "float32",
        "total_params": total_params,
        "trainable_params": trainable_params,
        "trainable_ratio": trainable_ratio,
        "best_epoch": best_epoch,
        "best_val_metric": round(best_metric, 4),
        "config": config_record,
        "history": history,
        "calibration": calibration,
        "test_raw": test_raw,
        "test_calibrated": test_cal,
        "exported_model_dir": str(export_dir),
    }

    summary_json = args.output_dir / "train_summary.json"
    summary_md = args.output_dir / "train_summary.md"
    summary_json.write_text(json.dumps(summary, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    report_md = render_train_markdown(summary)
    summary_md.write_text(report_md, encoding="utf-8")

    print("\n" + report_md)
    print(f"Exported drop-in model: {export_dir}")
    print(f"Saved summary JSON    : {summary_json}")
    print(f"Saved summary MD      : {summary_md}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
