#!/usr/bin/env python3
"""Fine-tune `answerdotai/ModernBERT-large` as a binary AI-code detector (following arXiv:2507.10583).

Implements the Droid detection paradigm directly from `answerdotai/ModernBERT-large`:
  - Architecture: ModernBERT-large -> Masked Mean Pooling -> Linear(1024, 256) -> ReLU -> Linear(256, 2)
  - Joint Objective:
        L = CrossEntropyLoss(weight, label_smoothing) + lambda * BatchHardSoftMarginTripletLoss
    where the triplet loss operates in float32 on L2-normalized 256-dim projected embeddings
    (default lambda = 0.1, matching Orel et al., EMNLP 2025).
  - Post-hoc Temperature Scaling (T > 0) fitted on validation logits to minimize NLL & ECE.
  - Built for full `project-droid/DroidCollection` (~1.05M rows) on single-GPU or cluster setups:
      * Reads compact `.parquet` or `.jsonl` splits with low RAM via PyArrow + on-the-fly tokenization.
      * Dynamic batch padding + bf16/fp16 AMP + optional gradient checkpointing.
      * Full fine-tuning by default (matching paper; `--finetune-mode lora` also supported for ablation).
      * Mid-epoch validation, periodic resumable checkpoints (`--resume-from`), and optional
        CodeContests mixing (`--extra-data-dir`, `--extra-train-upsample`) for future retraining.
      * Exports `exported_model/` directly loadable by `detector/engine.py` and `eval_baseline.py`.
"""

from __future__ import annotations

import argparse
from collections import Counter, defaultdict
from datetime import datetime, timezone
import hashlib
import json
import math
import os
from pathlib import Path
import random
import statistics
import sys
import time
import urllib.parse
import urllib.request
from typing import Any

# Auto-fallback to a writable local cache if default ~/.cache/huggingface has permission issues on Windows.
if not os.environ.get("HF_HOME"):
    _default_hf = Path.home() / ".cache" / "huggingface"
    try:
        _default_hf.mkdir(parents=True, exist_ok=True)
        _probe = _default_hf / ".codeeval_write_test"
        _probe.write_text("ok", encoding="utf-8")
        _probe.unlink(missing_ok=True)
    except OSError:
        _local_cache = Path(__file__).resolve().parent / ".hf_cache"
        _local_cache.mkdir(parents=True, exist_ok=True)
        os.environ["HF_HOME"] = str(_local_cache)

import pyarrow as pa
import pyarrow.parquet as pq
import torch
from torch import nn
import torch.nn.functional as F
from torch.utils.data import DataLoader, Dataset
from transformers import AutoConfig, AutoModel, AutoTokenizer, get_cosine_schedule_with_warmup

DETECTOR_DIR = Path(__file__).resolve().parents[1]
if str(DETECTOR_DIR) not in sys.path:
    sys.path.insert(0, str(DETECTOR_DIR))

from model_sources import ENCODER_REPO, ENCODER_REVISION  # noqa: E402

TOKEN_LIMIT = 512
OVERLAP = 64
PROJECTION_DIM = 256
MODERNBERT_LORA_TARGETS = ("Wqkv", "Wo", "Wi")
DEFAULT_DATA_DIR = Path(__file__).resolve().parent / "data" / "droidcollection_binary"
DEFAULT_ENCODER_CACHE_DIR = Path(__file__).resolve().parent / "models" / "modernbert-large"
DEFAULT_OUTPUT_DIR = Path(__file__).resolve().parent / "outputs" / "modernbert_large_binary_v1"

# Standard metadata columns preserved across Parquet / JSONL inputs
META_COLUMNS = (
    "sample_id",
    "code",
    "label",
    "raw_label",
    "language",
    "generator",
    "model_family",
    "domain",
    "problem_id",
    "problem_name",
    "bucket",
    "generator_group",
    "source",
)


def set_seed(seed: int) -> None:
    random.seed(seed)
    torch.manual_seed(seed)
    if torch.cuda.is_available():
        torch.cuda.manual_seed_all(seed)


def _find_split_file(data_dir: Path, split_name: str) -> Path:
    for ext in (".parquet", ".jsonl"):
        cand = data_dir / f"{split_name}{ext}"
        if cand.is_file():
            return cand
    raise FileNotFoundError(
        f"Split file `{split_name}.parquet` or `{split_name}.jsonl` not found in {data_dir}"
    )


def load_split_table(path: Path) -> pa.Table:
    """Load a `.parquet` or `.jsonl` split into a normalized PyArrow Table."""
    if path.suffix.lower() == ".parquet":
        tbl = pq.read_table(path)
        cols = set(tbl.column_names)
        if "code" not in cols or "label" not in cols:
            raise RuntimeError(f"Parquet file {path} must contain `code` and `label` columns.")
        n = tbl.num_rows
        data: dict[str, Any] = {
            "code": tbl.column("code"),
            "label": tbl.column("label").cast(pa.int8()),
        }
        for col in META_COLUMNS:
            if col in ("code", "label"):
                continue
            if col in cols:
                data[col] = tbl.column(col).cast(pa.string())
            else:
                data[col] = pa.array([""] * n, type=pa.string())
        return pa.table(data)

    # JSONL fallback (e.g., CodeContests datasets)
    rows: dict[str, list[Any]] = {c: [] for c in META_COLUMNS}
    with path.open("r", encoding="utf-8") as fh:
        for idx, line in enumerate(fh, start=1):
            line = line.strip()
            if not line:
                continue
            obj = json.loads(line)
            code = str(obj.get("code") or "")
            if not code.strip():
                continue
            label = int(obj["label"])
            rows["sample_id"].append(str(obj.get("sample_id") or f"ROW{idx:06d}"))
            rows["code"].append(code)
            rows["label"].append(label)
            raw_lbl = obj.get("raw_label") or ("HUMAN_GENERATED" if label == 0 else "MACHINE_GENERATED")
            rows["raw_label"].append(str(raw_lbl))
            rows["language"].append(str(obj.get("language") or "unknown"))
            rows["generator"].append(str(obj.get("generator") or ("human" if label == 0 else "unknown")))
            rows["model_family"].append(str(obj.get("model_family") or obj.get("generator") or ("human" if label == 0 else "unknown")))
            rows["domain"].append(str(obj.get("domain") or obj.get("source") or "codecontests"))
            rows["problem_id"].append(str(obj.get("problem_id") or ""))
            rows["problem_name"].append(str(obj.get("problem_name") or ""))
            rows["bucket"].append(str(obj.get("bucket") or str(raw_lbl).lower()))
            rows["generator_group"].append(str(obj.get("generator_group") or ("human" if label == 0 else "seen")))
            rows["source"].append(str(obj.get("source") or "external"))

    arrays = {}
    for col in META_COLUMNS:
        if col == "label":
            arrays[col] = pa.array(rows[col], type=pa.int8())
        else:
            arrays[col] = pa.array(rows[col], type=pa.string())
    return pa.table(arrays)


def stratified_subsample_table(table: pa.Table, max_rows: int, seed: int) -> pa.Table:
    """Deterministically subsample a PyArrow Table stratified by (language, raw_label, label)."""
    n = table.num_rows
    if max_rows <= 0 or n <= max_rows:
        return table
    rng = random.Random(seed)
    langs = table.column("language").to_pylist()
    raw_labels = table.column("raw_label").to_pylist()
    labels = table.column("label").to_pylist()

    strata: dict[tuple[str, str, int], list[int]] = defaultdict(list)
    for idx in range(n):
        strata[(langs[idx] or "unknown", raw_labels[idx] or "", int(labels[idx]))].append(idx)

    chosen: list[int] = []
    leftovers: list[int] = []
    for _key, idxs in sorted(strata.items()):
        rng.shuffle(idxs)
        exact = max_rows * len(idxs) / n
        take = min(len(idxs), int(exact))
        if take == 0 and len(idxs) > 0 and max_rows >= len(strata):
            take = 1
        chosen.extend(idxs[:take])
        leftovers.extend(idxs[take:])

    rng.shuffle(leftovers)
    if len(chosen) > max_rows:
        rng.shuffle(chosen)
        chosen = chosen[:max_rows]
    elif len(chosen) < max_rows:
        chosen.extend(leftovers[: max_rows - len(chosen)])

    chosen.sort()
    return table.take(chosen)


def combine_tables(
    primary: pa.Table,
    extra: pa.Table | None,
    extra_upsample: int = 1,
) -> pa.Table:
    if extra is None or extra.num_rows == 0:
        return primary
    parts = [primary] + [extra] * max(1, extra_upsample)
    return pa.concat_tables(parts, promote_options="default")


class ArrowCodeDataset(Dataset):
    """Low-RAM random-access dataset backed by a PyArrow Table."""

    def __init__(self, table: pa.Table) -> None:
        self.table = table
        self._codes = table.column("code")
        self._labels = table.column("label")
        self._n = table.num_rows

    def __len__(self) -> int:
        return self._n

    def __getitem__(self, idx: int) -> tuple[str, int]:
        return self._codes[idx].as_py(), int(self._labels[idx].as_py())


def make_train_collate_fn(
    tokenizer: Any,
    cls_id: int,
    sep_id: int,
    pad_id: int,
    max_seq_len: int,
    window_mode: str,
    seed: int,
):
    """On-the-fly fast Rust tokenization + dynamic padding to multiple of 8."""
    capacity = max_seq_len - 2
    rng = random.Random(seed)

    def collate(batch: list[tuple[str, int]]) -> dict[str, torch.Tensor]:
        codes = [item[0] for item in batch]
        labels = torch.tensor([item[1] for item in batch], dtype=torch.long)

        if window_mode == "first":
            encoded = tokenizer(
                codes,
                add_special_tokens=False,
                truncation=True,
                max_length=capacity,
            )["input_ids"]
            windows = [[cls_id, *ids, sep_id] for ids in encoded]
        else:
            # Random contiguous 510-token crop for long files (zero extra RAM, covers whole file across epochs)
            encoded = tokenizer(
                codes,
                add_special_tokens=False,
                truncation=False,
            )["input_ids"]
            windows = []
            for ids in encoded:
                if len(ids) > capacity:
                    start = rng.randint(0, len(ids) - capacity)
                    ids = ids[start : start + capacity]
                windows.append([cls_id, *ids, sep_id])

        max_len = max(len(w) for w in windows)
        # Pad to multiple of 8 (capped at max_seq_len) for Tensor Core throughput
        padded_len = min(max_seq_len, ((max_len + 7) // 8) * 8)
        input_ids = torch.full((len(windows), padded_len), pad_id, dtype=torch.long)
        attention_mask = torch.zeros((len(windows), padded_len), dtype=torch.long)
        for i, seq in enumerate(windows):
            length = len(seq)
            input_ids[i, :length] = torch.tensor(seq, dtype=torch.long)
            attention_mask[i, :length] = 1
        return {
            "input_ids": input_ids,
            "attention_mask": attention_mask,
            "labels": labels,
        }

    return collate


class BatchHardSoftMarginTripletLoss(nn.Module):
    """Batch-Hard Soft-Margin Triplet Loss (Orel et al., EMNLP 2025 / arXiv:2507.10583).

    Computes pairwise Euclidean distance on L2-normalized float32 embeddings so distances
    remain bounded in [0, 2] and gradients remain strictly finite under bf16/fp16 autocast.
    Safely returns 0 when a micro-batch lacks valid (anchor, positive, negative) triples.
    """

    def forward(self, embeddings: torch.Tensor, labels: torch.Tensor) -> torch.Tensor:
        if embeddings.size(0) < 3:
            return embeddings.new_zeros((), dtype=torch.float32)

        emb = F.normalize(embeddings.float(), p=2, dim=-1)
        sim = torch.matmul(emb, emb.transpose(0, 1))
        dist = torch.sqrt((2.0 - 2.0 * sim).clamp(min=1e-12))

        n = labels.size(0)
        eye = torch.eye(n, dtype=torch.bool, device=labels.device)
        same_label = labels.unsqueeze(0) == labels.unsqueeze(1)
        pos_mask = same_label & (~eye)
        neg_mask = ~same_label

        valid_anchors = pos_mask.any(dim=1) & neg_mask.any(dim=1)
        if not valid_anchors.any():
            return embeddings.new_zeros((), dtype=torch.float32)

        hardest_pos = dist.masked_fill(~pos_mask, -1.0).max(dim=1).values
        hardest_neg = dist.masked_fill(~neg_mask, float("inf")).min(dim=1).values
        loss = F.softplus(hardest_pos[valid_anchors] - hardest_neg[valid_anchors])
        return loss.mean()


class ModernBertBinaryClassifier(nn.Module):
    """ModernBERT-large binary code classifier compatible with `detector/engine.py`."""

    def __init__(self, encoder: nn.Module, hidden_size: int, projection_dim: int = PROJECTION_DIM) -> None:
        super().__init__()
        self.text_encoder = encoder
        self.text_projection = nn.Linear(hidden_size, projection_dim)
        self.classifier = nn.Linear(projection_dim, 2)

    def forward(
        self,
        input_ids: torch.Tensor,
        attention_mask: torch.Tensor,
        return_embeddings: bool = False,
    ) -> torch.Tensor | tuple[torch.Tensor, torch.Tensor]:
        last_hidden = self.text_encoder(
            input_ids=input_ids,
            attention_mask=attention_mask,
        ).last_hidden_state
        mask = attention_mask.unsqueeze(-1).type_as(last_hidden)
        pooled = (last_hidden * mask).sum(dim=1) / mask.sum(dim=1).clamp(min=1e-6)
        projected = self.text_projection(pooled)
        logits = self.classifier(torch.relu(projected))
        if return_embeddings:
            return logits, projected
        return logits


def verify_tokenizer_special_tokens(tokenizer: Any) -> tuple[int, int, int]:
    cls_id = tokenizer.cls_token_id
    sep_id = tokenizer.sep_token_id
    pad_id = tokenizer.pad_token_id
    if cls_id is None or sep_id is None:
        raise RuntimeError("Tokenizer is missing cls_token_id or sep_token_id.")
    if pad_id is None:
        pad_id = sep_id
    probe = tokenizer("x", add_special_tokens=False)["input_ids"]
    if (
        tokenizer.num_special_tokens_to_add(pair=False) != 2
        or tokenizer("x")["input_ids"] != [cls_id, *probe, sep_id]
    ):
        raise RuntimeError("Unexpected ModernBERT tokenizer special-token template.")
    return int(cls_id), int(sep_id), int(pad_id)


REQUIRED_ENCODER_FILES = (
    "config.json",
    "tokenizer.json",
    "tokenizer_config.json",
    "special_tokens_map.json",
)


def _direct_download_model_file(
    repo_id: str,
    revision: str,
    filename: str,
    dest: Path,
    max_retries: int = 4,
) -> None:
    """Direct resumable HTTP GET download for model files when hf-mirror omits ETag headers."""
    endpoint = os.environ.get("HF_ENDPOINT", "https://huggingface.co").rstrip("/")
    encoded_file = "/".join(urllib.parse.quote(part, safe="") for part in filename.split("/"))
    url = f"{endpoint}/{repo_id}/resolve/{urllib.parse.quote(revision, safe='')}/{encoded_file}"
    token = os.environ.get("HF_TOKEN") or os.environ.get("HUGGING_FACE_HUB_TOKEN")

    dest.parent.mkdir(parents=True, exist_ok=True)
    part_path = dest.with_suffix(dest.suffix + ".part")

    for attempt in range(1, max_retries + 1):
        existing = part_path.stat().st_size if part_path.is_file() else 0
        headers = {"User-Agent": "codeeval-train-modernbert/1.0"}
        if token:
            headers["Authorization"] = f"Bearer {token}"
        if existing > 0:
            headers["Range"] = f"bytes={existing}-"

        req = urllib.request.Request(url, headers=headers, method="GET")
        try:
            with urllib.request.urlopen(req, timeout=120) as resp:
                status = getattr(resp, "status", 200)
                mode = "ab" if (existing > 0 and status == 206) else "wb"
                if mode == "wb":
                    existing = 0
                content_len = resp.headers.get("Content-Length")
                total = (existing + int(content_len)) if content_len and content_len.isdigit() else None

                downloaded = existing
                t0 = time.perf_counter()
                last_log = t0
                with part_path.open(mode) as fh:
                    while True:
                        chunk = resp.read(1024 * 1024)
                        if not chunk:
                            break
                        fh.write(chunk)
                        downloaded += len(chunk)
                        now = time.perf_counter()
                        if now - last_log >= 2.0:
                            mb = downloaded / (1024 * 1024)
                            speed = (downloaded - existing) / max(1e-6, now - t0) / (1024 * 1024)
                            if total:
                                pct = 100.0 * downloaded / total
                                print(
                                    f"  [download] {filename}: {mb:.1f}/{total / (1024 * 1024):.1f} MB "
                                    f"({pct:.1f}%, {speed:.1f} MB/s)",
                                    flush=True,
                                )
                            else:
                                print(f"  [download] {filename}: {mb:.1f} MB ({speed:.1f} MB/s)", flush=True)
                            last_log = now

            if dest.suffix == ".json":
                json.loads(part_path.read_text(encoding="utf-8"))
            elif part_path.stat().st_size < 1024:
                raise RuntimeError(f"Downloaded {filename} looks too small ({part_path.stat().st_size} bytes)")
            part_path.replace(dest)
            print(f"  [ok] {filename} ({dest.stat().st_size / (1024 * 1024):.2f} MB)", flush=True)
            return
        except Exception as exc:
            if attempt >= max_retries:
                raise RuntimeError(f"Failed direct download of {url}: {exc}") from exc
            wait = min(30, 2 ** attempt)
            print(f"  [retry {attempt}/{max_retries}] {filename} failed ({exc}); waiting {wait}s...", flush=True)
            time.sleep(wait)


def ensure_local_encoder(encoder_repo: str, encoder_revision: str, cache_dir: Path) -> Path:
    """Ensure base ModernBERT weights/tokenizer exist locally (handles hf-mirror ETag omission)."""
    repo_as_path = Path(encoder_repo)
    if repo_as_path.is_dir() and (repo_as_path / "config.json").is_file():
        return repo_as_path

    def is_ready(directory: Path) -> bool:
        has_meta = all((directory / f).is_file() and (directory / f).stat().st_size > 0 for f in REQUIRED_ENCODER_FILES)
        has_weights = (
            ((directory / "model.safetensors").is_file() and (directory / "model.safetensors").stat().st_size > 1024)
            or ((directory / "pytorch_model.bin").is_file() and (directory / "pytorch_model.bin").stat().st_size > 1024)
        )
        return has_meta and has_weights

    if is_ready(cache_dir):
        print(f"[info] Using cached base encoder in {cache_dir}", flush=True)
        return cache_dir

    cache_dir.mkdir(parents=True, exist_ok=True)
    # Discover weight filename (prefer model.safetensors)
    weight_file = "model.safetensors"
    try:
        from huggingface_hub import HfApi
        files = set(HfApi().list_repo_files(repo_id=encoder_repo, revision=encoder_revision))
        if "model.safetensors" in files:
            weight_file = "model.safetensors"
        elif "pytorch_model.bin" in files:
            weight_file = "pytorch_model.bin"
    except Exception:
        pass

    target_files = [*REQUIRED_ENCODER_FILES, weight_file]
    print(f"[info] Downloading {encoder_repo}@{encoder_revision} to {cache_dir}...", flush=True)
    try:
        from huggingface_hub import hf_hub_download
        for fname in target_files:
            dest = cache_dir / fname
            if dest.is_file() and dest.stat().st_size > 0:
                continue
            try:
                hf_hub_download(
                    repo_id=encoder_repo,
                    revision=encoder_revision,
                    filename=fname,
                    local_dir=str(cache_dir),
                )
            except Exception as exc:
                print(
                    f"  [warn] huggingface_hub download failed for {fname} ({type(exc).__name__}); "
                    "falling back to direct resumable HTTP download...",
                    flush=True,
                )
                _direct_download_model_file(encoder_repo, encoder_revision, fname, dest)
    except ImportError:
        for fname in target_files:
            dest = cache_dir / fname
            if not (dest.is_file() and dest.stat().st_size > 0):
                _direct_download_model_file(encoder_repo, encoder_revision, fname, dest)

    if not is_ready(cache_dir):
        raise RuntimeError(f"Base encoder download in {cache_dir} is incomplete.")
    return cache_dir


def build_modernbert_model(
    encoder_repo: str,
    encoder_revision: str,
    encoder_cache_dir: Path,
    finetune_mode: str,
    lora_r: int,
    lora_alpha: int,
    lora_dropout: float,
    grad_checkpointing: bool,
) -> tuple[ModernBertBinaryClassifier, Any, bool]:
    local_dir = ensure_local_encoder(encoder_repo, encoder_revision, encoder_cache_dir)
    print(f"[info] Loading {encoder_repo} from {local_dir}...", flush=True)
    tokenizer = AutoTokenizer.from_pretrained(local_dir, local_files_only=True, use_fast=True)
    config = AutoConfig.from_pretrained(local_dir, local_files_only=True)
    config.reference_compile = False
    encoder = AutoModel.from_pretrained(
        local_dir,
        local_files_only=True,
        config=config,
        attn_implementation="sdpa",
    )
    if grad_checkpointing and hasattr(encoder, "gradient_checkpointing_enable"):
        encoder.gradient_checkpointing_enable()

    model = ModernBertBinaryClassifier(encoder, config.hidden_size, PROJECTION_DIM)

    if finetune_mode == "lora":
        try:
            from peft import LoraConfig, get_peft_model
        except ImportError as exc:
            raise RuntimeError("Missing dependency `peft`. Run `uv sync` first.") from exc
        lora_cfg = LoraConfig(
            r=lora_r,
            lora_alpha=lora_alpha,
            lora_dropout=lora_dropout,
            bias="none",
            target_modules=list(MODERNBERT_LORA_TARGETS),
        )
        model.text_encoder = get_peft_model(model.text_encoder, lora_cfg)
        for p in model.text_projection.parameters():
            p.requires_grad = True
        for p in model.classifier.parameters():
            p.requires_grad = True
        return model, tokenizer, True

    for p in model.parameters():
        p.requires_grad = True
    return model, tokenizer, False


def chunk_code_tokens(
    tokenizer: Any,
    code: str,
    cls_id: int,
    sep_id: int,
    max_seq_len: int,
    max_chunks: int,
) -> list[tuple[list[int], int]]:
    """Mirror `detector/engine.py` sliding-window chunking and non-overlapping token weights."""
    ids = tokenizer(code, add_special_tokens=False, truncation=False)["input_ids"]
    if not ids:
        return []
    capacity = max_seq_len - 2
    step = capacity - OVERLAP
    chunks: list[tuple[list[int], int]] = []
    covered = 0
    for start in range(0, len(ids), step):
        end = min(start + capacity, len(ids))
        chunks.append(([cls_id, *ids[start:end], sep_id], end - covered))
        covered = end
        if end == len(ids) or len(chunks) >= max_chunks:
            break
    return chunks


@torch.inference_mode()
def collect_table_logits(
    model: nn.Module,
    table: pa.Table,
    tokenizer: Any,
    cls_id: int,
    sep_id: int,
    pad_id: int,
    device: torch.device,
    amp_dtype: torch.dtype | None,
    eval_batch_size: int,
    max_seq_len: int,
    max_eval_chunks: int,
) -> list[dict[str, Any]]:
    """Stream sliding-window chunks in mini-batches and aggregate per-sample logits."""
    was_training = model.training
    model.eval()

    n = table.num_rows
    codes = table.column("code").to_pylist()
    labels = table.column("label").to_pylist()
    sample_ids = table.column("sample_id").to_pylist()
    raw_labels = table.column("raw_label").to_pylist()
    languages = table.column("language").to_pylist()
    generators = table.column("generator").to_pylist()
    model_families = table.column("model_family").to_pylist()
    domains = table.column("domain").to_pylist()
    buckets = table.column("bucket").to_pylist()
    gen_groups = table.column("generator_group").to_pylist()

    weighted_logits: dict[int, torch.Tensor] = {}
    weight_sums: dict[int, float] = defaultdict(float)

    pending_seqs: list[list[int]] = []
    pending_meta: list[tuple[int, int]] = []  # (sample_idx, weight_tokens)

    def flush_batch() -> None:
        if not pending_seqs:
            return
        max_len = max(len(s) for s in pending_seqs)
        padded_len = min(max_seq_len, ((max_len + 7) // 8) * 8)
        input_ids = torch.full((len(pending_seqs), padded_len), pad_id, dtype=torch.long)
        attention_mask = torch.zeros((len(pending_seqs), padded_len), dtype=torch.long)
        for i, seq in enumerate(pending_seqs):
            input_ids[i, : len(seq)] = torch.tensor(seq, dtype=torch.long)
            attention_mask[i, : len(seq)] = 1

        input_ids = input_ids.to(device, non_blocking=True)
        attention_mask = attention_mask.to(device, non_blocking=True)
        if amp_dtype is not None:
            with torch.amp.autocast(device_type=device.type, dtype=amp_dtype):
                logits = model(input_ids=input_ids, attention_mask=attention_mask)
        else:
            logits = model(input_ids=input_ids, attention_mask=attention_mask)
        logits_cpu = logits.float().cpu()
        for (s_idx, w), row_logit in zip(pending_meta, logits_cpu):
            if s_idx not in weighted_logits:
                weighted_logits[s_idx] = row_logit * float(w)
            else:
                weighted_logits[s_idx] += row_logit * float(w)
            weight_sums[s_idx] += float(w)
        pending_seqs.clear()
        pending_meta.clear()

    # Batch-tokenize codes in blocks of 256 for Rust tokenizer speed
    block_size = 256
    capacity = max_seq_len - 2
    step = capacity - OVERLAP

    for block_start in range(0, n, block_size):
        block_end = min(n, block_start + block_size)
        block_codes = codes[block_start:block_end]
        encoded_block = tokenizer(
            block_codes,
            add_special_tokens=False,
            truncation=False,
        )["input_ids"]

        for offset, ids in enumerate(encoded_block):
            s_idx = block_start + offset
            if not ids:
                continue
            covered = 0
            n_chunks = 0
            for start in range(0, len(ids), step):
                end = min(start + capacity, len(ids))
                pending_seqs.append([cls_id, *ids[start:end], sep_id])
                pending_meta.append((s_idx, end - covered))
                covered = end
                n_chunks += 1
                if len(pending_seqs) >= eval_batch_size:
                    flush_batch()
                if end == len(ids) or n_chunks >= max_eval_chunks:
                    break
    flush_batch()

    if was_training:
        model.train()

    results: list[dict[str, Any]] = []
    for s_idx in range(n):
        if s_idx not in weighted_logits or weight_sums[s_idx] <= 0:
            continue
        avg_logit = weighted_logits[s_idx] / weight_sums[s_idx]
        lbl = int(labels[s_idx])
        results.append({
            "sample_id": sample_ids[s_idx] or f"S{s_idx}",
            "label": lbl,
            "raw_label": raw_labels[s_idx] or ("HUMAN_GENERATED" if lbl == 0 else "MACHINE_GENERATED"),
            "language": languages[s_idx] or "unknown",
            "generator": generators[s_idx] or ("human" if lbl == 0 else "unknown"),
            "model_family": model_families[s_idx] or ("human" if lbl == 0 else "unknown"),
            "domain": domains[s_idx] or "unknown",
            "bucket": buckets[s_idx] or "",
            "generator_group": gen_groups[s_idx] or ("human" if lbl == 0 else "ai"),
            "logit0": float(avg_logit[0].item()),
            "logit1": float(avg_logit[1].item()),
        })
    return results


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
    by_raw_label: dict[str, list[dict[str, Any]]] = defaultdict(list)
    by_domain: dict[str, list[dict[str, Any]]] = defaultdict(list)
    by_family: dict[str, list[dict[str, Any]]] = defaultdict(list)

    for r in records:
        by_lang[str(r.get("language") or "unknown")].append(r)
        by_raw_label[str(r.get("raw_label") or "unknown")].append(r)
        by_domain[str(r.get("domain") or "unknown")].append(r)
        by_family[str(r.get("model_family") or "unknown")].append(r)

    humans = [r for r in records if r["label"] == 0]
    seen_ais = [r for r in records if r["label"] == 1 and r.get("generator_group") == "seen"]
    unseen_ais = [r for r in records if r["label"] == 1 and r.get("generator_group") == "unseen"]

    # Keep top 25 model families by frequency to keep reports compact
    top_families = sorted(by_family.items(), key=lambda kv: len(kv[1]), reverse=True)[:25]

    return {
        "overall": evaluate_records(records, temperature, threshold),
        "seen_vs_human": evaluate_records(humans + seen_ais, temperature, threshold) if seen_ais else None,
        "unseen_vs_human": evaluate_records(humans + unseen_ais, temperature, threshold) if unseen_ais else None,
        "by_raw_label": {k: evaluate_records(v, temperature, threshold) for k, v in sorted(by_raw_label.items())},
        "by_language": {k: evaluate_records(v, temperature, threshold) for k, v in sorted(by_lang.items())},
        "by_domain": {k: evaluate_records(v, temperature, threshold) for k, v in sorted(by_domain.items())},
        "by_model_family": {k: evaluate_records(v, temperature, threshold) for k, v in top_families},
    }


def _encoder_display_name(encoder_repo: str) -> str:
    lower = (encoder_repo or "").lower()
    if "modernbert-large" in lower or lower.endswith("large"):
        return "ModernBERT-large"
    name = Path(encoder_repo).name if encoder_repo else ""
    return name or "ModernBERT-large"


def export_dropin_model(
    model: ModernBertBinaryClassifier,
    is_lora: bool,
    tokenizer: Any,
    export_dir: Path,
    calibration: dict[str, float],
    metadata: dict[str, Any],
    encoder_repo: str,
    encoder_revision: str,
) -> str:
    """Export clean weights directly compatible with `detector/engine.py`."""
    model_cpu = model.to("cpu").eval()
    if is_lora:
        merged_encoder = model_cpu.text_encoder.merge_and_unload()
    else:
        merged_encoder = model_cpu.text_encoder

    export_module = ModernBertBinaryClassifier(
        merged_encoder,
        merged_encoder.config.hidden_size,
        PROJECTION_DIM,
    )
    export_module.text_projection = model_cpu.text_projection
    export_module.classifier = model_cpu.classifier
    export_module = export_module.to(dtype=torch.float32).eval()

    encoder_dir = export_dir / "encoder"
    ckpt_dir = export_dir / "droiddetect"
    encoder_dir.mkdir(parents=True, exist_ok=True)
    ckpt_dir.mkdir(parents=True, exist_ok=True)

    merged_encoder.config.save_pretrained(encoder_dir)
    tokenizer.save_pretrained(ckpt_dir)

    weights_path = ckpt_dir / "pytorch_model.bin"
    torch.save(export_module.state_dict(), weights_path)

    # Compute deterministic short SHA-256 fingerprint for versioned provenance
    h = hashlib.sha256()
    with weights_path.open("rb") as fh:
        for chunk in iter(lambda: fh.read(1024 * 1024), b""):
            h.update(chunk)
    ts_tag = datetime.now(timezone.utc).strftime("%Y%m%d")
    ckpt_revision = f"modernbert-binary-{ts_tag}-{h.hexdigest()[:12]}"

    (ckpt_dir / "config.json").write_text(
        json.dumps(
            {
                "architecture": "ModernBertBinaryClassifier",
                "base_encoder": encoder_repo,
                "num_classes": 2,
                "projection_dim": PROJECTION_DIM,
                "id2label": {"0": "HUMAN_GENERATED", "1": "AI_GENERATED"},
                "label2id": {"HUMAN_GENERATED": 0, "AI_GENERATED": 1},
            },
            indent=2,
        )
        + "\n",
        encoding="utf-8",
    )
    encoder_label = _encoder_display_name(encoder_repo)
    (ckpt_dir / "README.md").write_text(
        f"# CodeEval {encoder_label} Binary Code Detector\n\n"
        f"- Base encoder: `{encoder_repo}` (`{encoder_revision}`)\n"
        f"- Checkpoint revision: `{ckpt_revision}`\n"
        "- Reference paradigm: Orel et al., *Droid: A Resource Suite for AI-Generated Code Detection* (EMNLP 2025, arXiv:2507.10583)\n"
        f"- Calibrated temperature: `{calibration['temperature']}`\n",
        encoding="utf-8",
    )

    manifest = {
        "format": "codeeval-modernbert-binary-v1",
        "encoder": {"repo": encoder_repo, "revision": encoder_revision},
        "checkpoint": {"repo": "local-modernbert-binary", "revision": ckpt_revision},
        "finetune_metadata": metadata,
        "calibration": calibration,
    }
    (export_dir / "manifest.json").write_text(
        json.dumps(manifest, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
    )
    (export_dir / "calibration.json").write_text(
        json.dumps(calibration, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
    )
    return ckpt_revision


def fmt_pct(v: float | None) -> str:
    return "-" if v is None else f"{v * 100:.2f}%"


def fmt_num(v: float | None) -> str:
    return "-" if v is None else f"{v:.4f}"


def render_train_markdown(summary: dict[str, Any]) -> str:
    cfg = summary["config"]
    cal = summary["calibration"]
    raw_t = summary["test_raw"]["overall"]
    cal_t = summary["test_calibrated"]["overall"]

    encoder_label = _encoder_display_name(cfg.get("encoder_repo", ""))
    lines = [
        f"# {encoder_label} 二分类器微调与测试报告（`{cfg['finetune_mode']}`, $\\lambda={cfg['triplet_weight']}$）",
        "",
        f"- 训练时间：`{summary['finished_at']}`（总耗时 `{summary['elapsed_sec']}s`）",
        f"- 底座模型：`{cfg['encoder_repo']}`（`{cfg['encoder_revision']}`）",
        f"- 导出版本：`{summary['checkpoint_revision']}`",
        f"- 训练设备：`{summary['device']}`，混合精度：`{summary['amp_dtype']}`",
        f"- 可训练参数：`{summary['trainable_params']:,}` / `{summary['total_params']:,}`（`{summary['trainable_ratio']}%`）",
        f"- 类别权重：`human={cfg['effective_human_weight']:.3f}`, `ai=1.000`；Label Smoothing：`{cfg['label_smoothing']}`；Triplet Weight：`{cfg['triplet_weight']}`",
        f"- 最佳验证步：`epoch {summary['best_epoch']} / step {summary['best_step']}`（`{cfg['select_metric']} = {summary['best_val_metric']}`）",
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
        "## 二、按原始 4 类来源分项（校准后）",
        "",
        "| 原始类别 | 样本数 | 误报率 (Human) / 检出率 (AI) | 平均 AI 分 |",
        "| --- | ---: | ---: | ---: |",
    ]
    for rl, block in sorted(summary["test_calibrated"]["by_raw_label"].items()):
        rate = block.get("human_fpr") if block.get("human_count") else block.get("ai_recall")
        mean_s = block.get("human_mean_score") if block.get("human_count") else block.get("ai_mean_score")
        lines.append(f"| `{rl}` | {block['count']:,} | {fmt_pct(rate)} | {fmt_pct(mean_s)} |")
    lines.append("")

    lines.append("## 三、按编程语言分项（校准后）")
    lines.append("")
    lines.append("| 语言 | 样本数 | Macro-F1 | ROC-AUC | 人类 FPR | 人类 ≥80% | AI Recall | ECE |")
    lines.append("| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |")
    for lang, block in sorted(summary["test_calibrated"]["by_language"].items()):
        lines.append(
            f"| `{lang}` | {block['count']:,} | {fmt_pct(block['macro_f1'])} | {fmt_num(block['roc_auc'])} | "
            f"{fmt_pct(block.get('human_fpr'))} | {fmt_pct(block.get('human_high_ge_80'))} | "
            f"{fmt_pct(block.get('ai_recall'))} | {fmt_num(block['ece_10bin'])} |"
        )
    lines.append("")

    seen_cal = summary["test_calibrated"].get("seen_vs_human")
    unseen_cal = summary["test_calibrated"].get("unseen_vs_human")
    if seen_cal or unseen_cal:
        lines.append("## 四、Seen LLM vs Unseen LLM 泛化对比（校准后）")
        lines.append("")
        lines.append("| 测试子集 | 样本数 | Accuracy | Macro-F1 | ROC-AUC | 人类 FPR | AI Recall | ECE |")
        lines.append("| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |")
        for title, block in (("Seen LLM vs Human", seen_cal), ("Unseen LLM vs Human", unseen_cal)):
            if not block:
                continue
            lines.append(
                f"| {title} | {block['count']:,} | {fmt_pct(block['accuracy'])} | {fmt_pct(block['macro_f1'])} | "
                f"{fmt_num(block['roc_auc'])} | {fmt_pct(block.get('human_fpr'))} | "
                f"{fmt_pct(block.get('ai_recall'))} | {fmt_num(block['ece_10bin'])} |"
            )
        lines.append("")

    return "\n".join(lines) + "\n"


def build_arg_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        description="Fine-tune answerdotai/ModernBERT-large as a binary code detector (CE + BatchHardSoftMarginTripletLoss + Temperature Scaling)."
    )
    parser.add_argument(
        "--data-dir",
        type=Path,
        default=DEFAULT_DATA_DIR,
        help=f"Directory containing train/val/test.parquet (or .jsonl) (default: {DEFAULT_DATA_DIR}).",
    )
    parser.add_argument(
        "--extra-data-dir",
        type=Path,
        default=None,
        help="Optional second dataset dir (e.g. data/codecontests_dataset_400) to mix into train/val/test.",
    )
    parser.add_argument(
        "--extra-train-upsample",
        type=int,
        default=1,
        help="Repeat factor for --extra-data-dir train split when mixing domain data (default: 1).",
    )
    parser.add_argument("--encoder-repo", default=ENCODER_REPO, help=f"Base encoder repo or local path (default: {ENCODER_REPO}).")
    parser.add_argument("--encoder-revision", default=ENCODER_REVISION, help=f"Pinned encoder revision (default: {ENCODER_REVISION}).")
    parser.add_argument(
        "--encoder-cache-dir",
        type=Path,
        default=DEFAULT_ENCODER_CACHE_DIR,
        help=f"Local cache directory for downloaded ModernBERT encoder weights (default: {DEFAULT_ENCODER_CACHE_DIR}).",
    )
    parser.add_argument(
        "--finetune-mode",
        choices=("full", "lora"),
        default="full",
        help="Full fine-tuning (default, matching arXiv:2507.10583) or LoRA ablation.",
    )
    parser.add_argument("--lora-r", type=int, default=16, help="LoRA rank when --finetune-mode lora (default: 16).")
    parser.add_argument("--lora-alpha", type=int, default=32, help="LoRA alpha (default: 32).")
    parser.add_argument("--lora-dropout", type=float, default=0.05, help="LoRA dropout (default: 0.05).")
    parser.add_argument("--epochs", type=int, default=5, help="Training epochs (default: 5 for ModernBERT-large).")
    parser.add_argument("--batch-size", type=int, default=8, help="Micro-batch size per step (default: 8 for 8GB VRAM; use 64 on large-VRAM GPUs).")
    parser.add_argument("--grad-accum", type=int, default=8, help="Gradient accumulation steps (default: 8, effective batch=64 matching paper).")
    parser.add_argument("--eval-batch-size", type=int, default=32, help="Evaluation batch size (default: 32).")
    parser.add_argument("--lr", type=float, default=3e-5, help="Encoder peak learning rate (default: 3e-5 for ModernBERT-large).")
    parser.add_argument("--head-lr", type=float, default=1e-4, help="Projection & classifier head LR (default: 1e-4).")
    parser.add_argument("--weight-decay", type=float, default=0.01, help="AdamW weight decay (default: 0.01).")
    parser.add_argument("--warmup-ratio", type=float, default=0.1, help="Linear warmup ratio (default: 0.1, matching paper).")
    parser.add_argument("--label-smoothing", type=float, default=0.05, help="Cross-entropy label smoothing (default: 0.05).")
    parser.add_argument(
        "--triplet-weight",
        type=float,
        default=0.1,
        help="Weight lambda for BatchHardSoftMarginTripletLoss (default: 0.1 matching paper; set 0 for CE-only ablation).",
    )
    parser.add_argument(
        "--auto-class-weight",
        action=argparse.BooleanOptionalAction,
        default=True,
        help="Automatically balance Human vs AI loss weight from training class ratio (default: True).",
    )
    parser.add_argument(
        "--human-weight",
        type=float,
        default=1.0,
        help="Additional multiplier on Human (label=0) class weight (default: 1.0).",
    )
    parser.add_argument(
        "--train-window-mode",
        choices=("random", "first"),
        default="random",
        help="How to sample a 512-token window for long training files (default: random).",
    )
    parser.add_argument("--max-eval-chunks", type=int, default=16, help="Max 512-token chunks per val/test sample (default: 16).")
    parser.add_argument(
        "--max-train-samples",
        type=int,
        default=0,
        help="Optional stratified cap on training rows (0 = ALL training rows; useful for smoke tests).",
    )
    parser.add_argument(
        "--val-eval-limit",
        type=int,
        default=20000,
        help="Stratified cap on validation rows for fast mid-epoch/epoch checks (0 = all val rows; default: 20000).",
    )
    parser.add_argument(
        "--test-eval-limit",
        type=int,
        default=0,
        help="Optional stratified cap on final test rows (0 = ALL test rows; default: 0).",
    )
    parser.add_argument(
        "--eval-every-steps",
        type=int,
        default=2000,
        help="Run validation and save checkpoint every N optimizer steps; 0 = only at epoch end (default: 2000).",
    )
    parser.add_argument("--log-every-steps", type=int, default=100, help="Print training metrics every N optimizer steps (default: 100).")
    parser.add_argument(
        "--select-metric",
        choices=("macro_f1", "roc_auc"),
        default="macro_f1",
        help="Validation metric used to pick the best checkpoint (default: macro_f1).",
    )
    parser.add_argument(
        "--grad-checkpointing",
        action=argparse.BooleanOptionalAction,
        default=True,
        help="Enable gradient checkpointing to reduce VRAM during full fine-tuning (default: True).",
    )
    parser.add_argument(
        "--resume-from",
        type=Path,
        default=None,
        help="Path to `checkpoints/latest.pt` to resume an interrupted training run.",
    )
    parser.add_argument("--device", choices=("auto", "cuda", "cpu"), default="auto", help="Training device (default: auto).")
    parser.add_argument("--num-workers", type=int, default=0, help="DataLoader workers (default: 0 for Windows safety).")
    parser.add_argument("--seed", type=int, default=42, help="Random seed (default: 42).")
    parser.add_argument(
        "--output-dir",
        type=Path,
        default=DEFAULT_OUTPUT_DIR,
        help=f"Output directory for checkpoints, reports, and exported_model/ (default: {DEFAULT_OUTPUT_DIR}).",
    )
    return parser


def save_training_checkpoint(
    path: Path,
    model: nn.Module,
    optimizer: torch.optim.Optimizer,
    scheduler: Any,
    scaler: torch.amp.GradScaler,
    epoch: int,
    global_step: int,
    best_metric: float,
    best_epoch: int,
    best_step: int,
) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_suffix(".pt.tmp")
    torch.save(
        {
            "model": model.state_dict(),
            "optimizer": optimizer.state_dict(),
            "scheduler": scheduler.state_dict(),
            "scaler": scaler.state_dict() if scaler.is_enabled() else None,
            "epoch": epoch,
            "global_step": global_step,
            "best_metric": best_metric,
            "best_epoch": best_epoch,
            "best_step": best_step,
        },
        tmp,
    )
    tmp.replace(path)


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
        torch.backends.cuda.matmul.allow_tf32 = True
        torch.backends.cudnn.allow_tf32 = True
        amp_dtype = torch.bfloat16 if torch.cuda.is_bf16_supported() else torch.float16
        device_name = torch.cuda.get_device_name(device)
    else:
        amp_dtype = None
        device_name = "CPU"

    # Load primary dataset (Parquet or JSONL)
    train_table = load_split_table(_find_split_file(args.data_dir, "train"))
    val_table = load_split_table(_find_split_file(args.data_dir, "val"))
    test_table = load_split_table(_find_split_file(args.data_dir, "test"))

    if args.extra_data_dir is not None:
        print(f"[info] Mixing extra dataset from {args.extra_data_dir} (train upsample={args.extra_train_upsample}x)...", flush=True)
        ex_train = load_split_table(_find_split_file(args.extra_data_dir, "train"))
        ex_val = load_split_table(_find_split_file(args.extra_data_dir, "val"))
        ex_test = load_split_table(_find_split_file(args.extra_data_dir, "test"))
        train_table = combine_tables(train_table, ex_train, extra_upsample=args.extra_train_upsample)
        val_table = combine_tables(val_table, ex_val, extra_upsample=1)
        test_table = combine_tables(test_table, ex_test, extra_upsample=1)

    if args.max_train_samples > 0:
        train_table = stratified_subsample_table(train_table, args.max_train_samples, seed=args.seed)
    val_eval_table = stratified_subsample_table(val_table, args.val_eval_limit, seed=args.seed) if args.val_eval_limit > 0 else val_table
    test_eval_table = stratified_subsample_table(test_table, args.test_eval_limit, seed=args.seed) if args.test_eval_limit > 0 else test_table

    # Compute class distribution & automatic class weighting
    train_label_counts = Counter(train_table.column("label").to_pylist())
    n_human = int(train_label_counts.get(0, 0))
    n_ai = int(train_label_counts.get(1, 0))
    if n_human == 0 or n_ai == 0:
        raise RuntimeError(f"Training split must contain both classes; got human={n_human}, ai={n_ai}.")

    if args.auto_class_weight:
        auto_ratio = min(max(n_ai / n_human, 0.25), 4.0)
        eff_human_weight = auto_ratio * args.human_weight
    else:
        eff_human_weight = args.human_weight

    model, tokenizer, is_lora = build_modernbert_model(
        encoder_repo=args.encoder_repo,
        encoder_revision=args.encoder_revision,
        encoder_cache_dir=args.encoder_cache_dir,
        finetune_mode=args.finetune_mode,
        lora_r=args.lora_r,
        lora_alpha=args.lora_alpha,
        lora_dropout=args.lora_dropout,
        grad_checkpointing=args.grad_checkpointing,
    )
    cls_id, sep_id, pad_id = verify_tokenizer_special_tokens(tokenizer)
    model = model.to(device)

    total_params = sum(p.numel() for p in model.parameters())
    trainable_params = sum(p.numel() for p in model.parameters() if p.requires_grad)
    trainable_ratio = round(100.0 * trainable_params / max(1, total_params), 2)

    print(f"[info] Device          : {device} ({device_name}), amp={amp_dtype}", flush=True)
    print(f"[info] Mode            : {args.finetune_mode} (grad_ckpt={args.grad_checkpointing})", flush=True)
    print(f"[info] Trainable params: {trainable_params:,} / {total_params:,} ({trainable_ratio}%)", flush=True)
    print(
        f"[info] Dataset rows    : train={train_table.num_rows:,} (human={n_human:,}, ai={n_ai:,}), "
        f"val={val_eval_table.num_rows:,}/{val_table.num_rows:,}, "
        f"test={test_eval_table.num_rows:,}/{test_table.num_rows:,}",
        flush=True,
    )
    print(
        f"[info] Loss            : CE(human_w={eff_human_weight:.3f}, ls={args.label_smoothing}) "
        f"+ {args.triplet_weight} * BatchHardSoftMarginTripletLoss",
        flush=True,
    )

    train_ds = ArrowCodeDataset(train_table)
    train_collate = make_train_collate_fn(
        tokenizer=tokenizer,
        cls_id=cls_id,
        sep_id=sep_id,
        pad_id=pad_id,
        max_seq_len=TOKEN_LIMIT,
        window_mode=args.train_window_mode,
        seed=args.seed,
    )
    train_loader = DataLoader(
        train_ds,
        batch_size=args.batch_size,
        shuffle=True,
        collate_fn=train_collate,
        num_workers=args.num_workers,
        pin_memory=(device.type == "cuda"),
        drop_last=False,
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

    opt_steps_per_epoch = max(1, math.ceil(len(train_loader) / max(1, args.grad_accum)))
    total_opt_steps = opt_steps_per_epoch * args.epochs
    warmup_steps = int(round(total_opt_steps * args.warmup_ratio))
    scheduler = get_cosine_schedule_with_warmup(optimizer, warmup_steps, total_opt_steps)

    class_weights = torch.tensor([eff_human_weight, 1.0], dtype=torch.float32, device=device)
    ce_criterion = nn.CrossEntropyLoss(weight=class_weights, label_smoothing=args.label_smoothing)
    triplet_criterion = BatchHardSoftMarginTripletLoss()
    scaler = torch.amp.GradScaler("cuda", enabled=(device.type == "cuda" and amp_dtype == torch.float16))

    args.output_dir.mkdir(parents=True, exist_ok=True)
    ckpt_dir = args.output_dir / "checkpoints"
    latest_ckpt_path = ckpt_dir / "latest.pt"
    best_model_path = ckpt_dir / "best_model.pt"

    start_epoch = 1
    global_step = 0
    best_metric = -1.0
    best_epoch = 0
    best_step = 0

    if args.resume_from is not None:
        if not args.resume_from.is_file():
            raise FileNotFoundError(f"--resume-from checkpoint not found: {args.resume_from}")
        state = torch.load(args.resume_from, map_location=device, weights_only=False)
        model.load_state_dict(state["model"])
        optimizer.load_state_dict(state["optimizer"])
        scheduler.load_state_dict(state["scheduler"])
        if scaler.is_enabled() and state.get("scaler") is not None:
            scaler.load_state_dict(state["scaler"])
        start_epoch = int(state["epoch"])
        global_step = int(state["global_step"])
        best_metric = float(state.get("best_metric", -1.0))
        best_epoch = int(state.get("best_epoch", 0))
        best_step = int(state.get("best_step", 0))
        print(
            f"[info] Resumed from {args.resume_from}: epoch={start_epoch}, global_step={global_step}, "
            f"best_{args.select_metric}={best_metric:.4f}",
            flush=True,
        )

    history: list[dict[str, Any]] = []
    train_start_ts = time.perf_counter()

    def run_validation(cur_epoch: int, cur_step: int) -> None:
        nonlocal best_metric, best_epoch, best_step
        v_start = time.perf_counter()
        val_records = collect_table_logits(
            model=model,
            table=val_eval_table,
            tokenizer=tokenizer,
            cls_id=cls_id,
            sep_id=sep_id,
            pad_id=pad_id,
            device=device,
            amp_dtype=amp_dtype,
            eval_batch_size=args.eval_batch_size,
            max_seq_len=TOKEN_LIMIT,
            max_eval_chunks=args.max_eval_chunks,
        )
        val_metrics = evaluate_records(val_records, temperature=1.0, threshold=0.5)
        score_val = float(val_metrics.get(args.select_metric) or 0.0)
        v_sec = round(time.perf_counter() - v_start, 1)
        history.append({
            "epoch": cur_epoch,
            "global_step": cur_step,
            "eval_sec": v_sec,
            "val_metrics": val_metrics,
        })
        print(
            f"[val ep={cur_epoch} step={cur_step}/{total_opt_steps}] "
            f"macro_f1={val_metrics['macro_f1']} auc={val_metrics['roc_auc']} "
            f"human_fpr={val_metrics.get('human_fpr')} ai_recall={val_metrics.get('ai_recall')} "
            f"ece={val_metrics['ece_10bin']} ({v_sec}s)",
            flush=True,
        )
        if score_val > best_metric:
            best_metric = score_val
            best_epoch = cur_epoch
            best_step = cur_step
            ckpt_dir.mkdir(parents=True, exist_ok=True)
            tmp_best = best_model_path.with_suffix(".pt.tmp")
            torch.save(model.state_dict(), tmp_best)
            tmp_best.replace(best_model_path)
            print(f"[best] Saved new best model ({args.select_metric}={best_metric:.4f}) -> {best_model_path}", flush=True)

        save_training_checkpoint(
            latest_ckpt_path,
            model,
            optimizer,
            scheduler,
            scaler,
            cur_epoch,
            cur_step,
            best_metric,
            best_epoch,
            best_step,
        )

    steps_already_done_in_first_epoch = global_step - (start_epoch - 1) * opt_steps_per_epoch
    if steps_already_done_in_first_epoch >= opt_steps_per_epoch:
        start_epoch += 1
        micro_skip_first_epoch = 0
    else:
        micro_skip_first_epoch = max(0, steps_already_done_in_first_epoch * args.grad_accum)

    for epoch in range(start_epoch, args.epochs + 1):
        model.train()
        optimizer.zero_grad(set_to_none=True)
        win_loss = 0.0
        win_ce = 0.0
        win_tri = 0.0
        win_micro = 0
        win_samples = 0
        win_ts = time.perf_counter()

        for micro_step, batch in enumerate(train_loader, start=1):
            if epoch == start_epoch and micro_step <= micro_skip_first_epoch:
                continue

            input_ids = batch["input_ids"].to(device, non_blocking=True)
            attention_mask = batch["attention_mask"].to(device, non_blocking=True)
            labels = batch["labels"].to(device, non_blocking=True)

            if amp_dtype is not None:
                with torch.amp.autocast(device_type=device.type, dtype=amp_dtype):
                    logits, projected = model(
                        input_ids=input_ids,
                        attention_mask=attention_mask,
                        return_embeddings=True,
                    )
                    ce_loss = ce_criterion(logits, labels)
                    if args.triplet_weight > 0:
                        tri_loss = triplet_criterion(projected, labels)
                        total_loss = ce_loss + args.triplet_weight * tri_loss
                    else:
                        tri_loss = logits.new_zeros((), dtype=torch.float32)
                        total_loss = ce_loss
                    scaled_loss = total_loss / args.grad_accum
            else:
                logits, projected = model(
                    input_ids=input_ids,
                    attention_mask=attention_mask,
                    return_embeddings=True,
                )
                ce_loss = ce_criterion(logits, labels)
                if args.triplet_weight > 0:
                    tri_loss = triplet_criterion(projected, labels)
                    total_loss = ce_loss + args.triplet_weight * tri_loss
                else:
                    tri_loss = logits.new_zeros((), dtype=torch.float32)
                    total_loss = ce_loss
                scaled_loss = total_loss / args.grad_accum

            if scaler.is_enabled():
                scaler.scale(scaled_loss).backward()
            else:
                scaled_loss.backward()

            win_loss += float(total_loss.item())
            win_ce += float(ce_loss.item())
            win_tri += float(tri_loss.item())
            win_micro += 1
            win_samples += int(labels.size(0))

            is_opt_step = (micro_step % args.grad_accum == 0) or (micro_step == len(train_loader))
            if is_opt_step:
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
                global_step += 1

                if global_step % args.log_every_steps == 0 or micro_step == len(train_loader):
                    dt = max(1e-6, time.perf_counter() - win_ts)
                    sps = win_samples / dt
                    rem_steps = max(0, total_opt_steps - global_step)
                    eta_min = (rem_steps * args.batch_size * args.grad_accum / max(1e-6, sps)) / 60.0
                    cur_lr = scheduler.get_last_lr()[0]
                    print(
                        f"[ep {epoch}/{args.epochs} step {global_step}/{total_opt_steps}] "
                        f"loss={win_loss / max(1, win_micro):.4f} "
                        f"(ce={win_ce / max(1, win_micro):.4f}, tri={win_tri / max(1, win_micro):.4f}) "
                        f"lr={cur_lr:.2e} speed={sps:.1f} samp/s eta={eta_min:.1f}m",
                        flush=True,
                    )
                    win_loss = win_ce = win_tri = 0.0
                    win_micro = win_samples = 0
                    win_ts = time.perf_counter()

                if args.eval_every_steps > 0 and global_step % args.eval_every_steps == 0 and micro_step < len(train_loader):
                    run_validation(epoch, global_step)

        # End-of-epoch validation + checkpoint
        run_validation(epoch, global_step)

    if best_model_path.is_file():
        model.load_state_dict(torch.load(best_model_path, map_location=device, weights_only=True))
        print(
            f"[info] Restored best checkpoint from ep={best_epoch} step={best_step} "
            f"({args.select_metric}={best_metric:.4f})",
            flush=True,
        )

    # Fit Temperature Scaling on validation logits
    print("[info] Fitting Temperature Scaling on validation split...", flush=True)
    val_best_records = collect_table_logits(
        model=model,
        table=val_eval_table,
        tokenizer=tokenizer,
        cls_id=cls_id,
        sep_id=sep_id,
        pad_id=pad_id,
        device=device,
        amp_dtype=amp_dtype,
        eval_batch_size=args.eval_batch_size,
        max_seq_len=TOKEN_LIMIT,
        max_eval_chunks=args.max_eval_chunks,
    )
    calibration = fit_temperature(val_best_records)
    print(f"[info] Calibration: {json.dumps(calibration)}", flush=True)

    # Final held-out test evaluation (raw T=1.0 vs calibrated T)
    print(f"[info] Evaluating held-out test split ({test_eval_table.num_rows:,} rows)...", flush=True)
    test_records = collect_table_logits(
        model=model,
        table=test_eval_table,
        tokenizer=tokenizer,
        cls_id=cls_id,
        sep_id=sep_id,
        pad_id=pad_id,
        device=device,
        amp_dtype=amp_dtype,
        eval_batch_size=args.eval_batch_size,
        max_seq_len=TOKEN_LIMIT,
        max_eval_chunks=args.max_eval_chunks,
    )
    test_raw = evaluate_full_breakdown(test_records, temperature=1.0, threshold=0.5)
    test_cal = evaluate_full_breakdown(test_records, temperature=calibration["temperature"], threshold=0.5)

    elapsed_total = round(time.perf_counter() - train_start_ts, 2)
    config_record = {
        "encoder_repo": args.encoder_repo,
        "encoder_revision": args.encoder_revision,
        "finetune_mode": args.finetune_mode,
        "lora_r": args.lora_r,
        "lora_alpha": args.lora_alpha,
        "epochs": args.epochs,
        "batch_size": args.batch_size,
        "grad_accum": args.grad_accum,
        "effective_batch_size": args.batch_size * args.grad_accum,
        "lr": args.lr,
        "head_lr": args.head_lr,
        "weight_decay": args.weight_decay,
        "warmup_ratio": args.warmup_ratio,
        "label_smoothing": args.label_smoothing,
        "triplet_weight": args.triplet_weight,
        "auto_class_weight": args.auto_class_weight,
        "human_weight": args.human_weight,
        "effective_human_weight": round(eff_human_weight, 4),
        "train_window_mode": args.train_window_mode,
        "grad_checkpointing": args.grad_checkpointing,
        "select_metric": args.select_metric,
        "seed": args.seed,
        "data_dir": str(args.data_dir),
        "extra_data_dir": str(args.extra_data_dir) if args.extra_data_dir else None,
        "extra_train_upsample": args.extra_train_upsample,
        "train_rows": train_table.num_rows,
        "val_eval_rows": val_eval_table.num_rows,
        "test_eval_rows": test_eval_table.num_rows,
    }

    export_dir = args.output_dir / "exported_model"
    ckpt_revision = export_dropin_model(
        model=model,
        is_lora=is_lora,
        tokenizer=tokenizer,
        export_dir=export_dir,
        calibration=calibration,
        metadata={
            **config_record,
            "best_epoch": best_epoch,
            "best_step": best_step,
            "best_val_metric": round(best_metric, 4),
            "exported_at": datetime.now(timezone.utc).isoformat(),
        },
        encoder_repo=args.encoder_repo,
        encoder_revision=args.encoder_revision,
    )

    summary = {
        "finished_at": datetime.now(timezone.utc).isoformat(),
        "elapsed_sec": elapsed_total,
        "checkpoint_revision": ckpt_revision,
        "device": f"{device} ({device_name})",
        "amp_dtype": str(amp_dtype) if amp_dtype is not None else "float32",
        "total_params": total_params,
        "trainable_params": trainable_params,
        "trainable_ratio": trainable_ratio,
        "best_epoch": best_epoch,
        "best_step": best_step,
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
