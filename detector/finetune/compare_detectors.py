#!/usr/bin/env python3
"""Unified multi-detector benchmark for CodeEval's AI-generated code detection module.

Evaluates CodeEval's fine-tuned & temperature-calibrated `ModernBERT-large` binary detector
head-to-head against external open-source AI code binary classifiers, general AI text
detectors, and zero-shot statistical detectors (Fast-DetectGPT) on the exact same `.jsonl`
or `.parquet` test set.

Engineered for single-GPU consumer laptops (e.g. RTX 4060 8 GB VRAM) as well as CUDA servers
and Apple Silicon (`mps`) / CPU:
  - Strictly loads ONE detector at a time and frees VRAM (`gc.collect()` + `torch.cuda.empty_cache()`)
    after each model so peak VRAM never exceeds a single model (~0.6-3.2 GB for the default suite).
  - Resumable per-model caching (`per_model/<key>/predictions.jsonl` + `summary.json`): re-running
    with additional models or after a transient network error reuses finished models automatically.
  - Supports `HF_ENDPOINT` (e.g. `https://hf-mirror.com`), `HF_TOKEN`, and Windows writable
    `HF_HOME` auto-fallback.
  - Produces thesis-ready comparative tables (`comparison_report.md`, `comparison_table.csv`,
    `comparison_summary.json`): Overall metrics (Accuracy, Macro-F1@0.5, Best-F1, ROC-AUC, PR-AUC,
    Human FPR@0.5, >=80%, >=95%, AI Recall, TPR@1%FPR, TPR@5%FPR, ECE, Brier, Latency),
    Per-Language matrices, Per-Category/Variant matrices, Per-Generator detection matrices, and
    paired McNemar significance tests against `ours`.
"""

from __future__ import annotations

import argparse
from collections import Counter, defaultdict
import csv
from dataclasses import dataclass
from datetime import datetime, timezone
import gc
import hashlib
import json
import math
import os
from pathlib import Path
import statistics
import struct
import sys
import time
import urllib.error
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

SCRIPT_DIR = Path(__file__).resolve().parent
DETECTOR_DIR = SCRIPT_DIR.parent
for _p in (str(SCRIPT_DIR), str(DETECTOR_DIR)):
    if _p not in sys.path:
        sys.path.insert(0, _p)

DEFAULT_LOCAL_MODEL_DIR = DETECTOR_DIR / "models"
DEFAULT_EXTERNAL_CACHE_DIR = SCRIPT_DIR / "models" / "baselines"
DEFAULT_OUTPUT_DIR = SCRIPT_DIR / "outputs" / "compare_detectors"

LANGUAGE_ALIASES = {
    "c++": "cpp",
    "cxx": "cpp",
    "cc": "cpp",
    "py": "python",
    "python3": "python",
    "python 3": "python",
    "golang": "go",
    "js": "javascript",
    "c#": "csharp",
    "cs": "csharp",
}


def normalize_language(language: Any) -> str:
    lang = str(language or "").strip().lower()
    return LANGUAGE_ALIASES.get(lang, lang or "unknown")


def ui_bucket(score: float) -> str:
    pct = score * 100.0
    if pct < 30.0:
        return "low (<30%)"
    if pct < 50.0:
        return "partial (30-50%)"
    if pct < 80.0:
        return "moderate_high (50-80%)"
    return "high (>=80%)"


def percentile(values: list[float], q: float) -> float | None:
    if not values:
        return None
    ordered = sorted(values)
    if len(ordered) == 1:
        return ordered[0]
    pos = (len(ordered) - 1) * q
    low = math.floor(pos)
    high = math.ceil(pos)
    if low == high:
        return ordered[low]
    return ordered[low] + (ordered[high] - ordered[low]) * (pos - low)


def normalize_coder_whitespace(code: str) -> str:
    """Whitespace normalization documented by `mparts/CODer-unixcoder`."""
    lines = [line.expandtabs(4).rstrip() for line in code.replace("\r\n", "\n").replace("\r", "\n").splitlines()]
    while lines and not lines[0]:
        lines.pop(0)
    while lines and not lines[-1]:
        lines.pop()
    return "\n".join(lines)


def _sigmoid(x: float) -> float:
    if x >= 0:
        z = math.exp(-x)
        return 1.0 / (1.0 + z)
    z = math.exp(x)
    return z / (1.0 + z)


# ---------------------------------------------------------------------------
# Detector Registry
# ---------------------------------------------------------------------------

@dataclass(frozen=True)
class DetectorSpec:
    key: str
    display_name: str
    category: str
    kind: str  # codeeval_local | hf_seq_cls | desklib | fast_detectgpt
    repo_id: str
    revision: str = "main"
    subfolder: str = ""
    max_tokens: int = 512
    overlap_tokens: int = 64
    default_ai_label_idx: int = 1
    apply_calibration: bool = False
    whitespace_normalize: bool = False
    is_probabilistic: bool = True
    vram_gb_est: str = "~1.0 GB"
    notes: str = ""


DETECTOR_SPECS: dict[str, DetectorSpec] = {
    "ours": DetectorSpec(
        key="ours",
        display_name="CodeEval ModernBERT-Large (Calibrated)",
        category="自研主模型",
        kind="codeeval_local",
        repo_id="Serendipity565/codeeval-modernbert-large-binary",
        max_tokens=512,
        overlap_tokens=64,
        apply_calibration=True,
        vram_gb_est="~1.6 GB",
        notes="本地微调 ModernBERT-large + TripletLoss + 温度缩放校准 (T=0.765)",
    ),
    "ours-uncal": DetectorSpec(
        key="ours-uncal",
        display_name="CodeEval ModernBERT-Large (Uncalibrated)",
        category="自研消融",
        kind="codeeval_local",
        repo_id="Serendipity565/codeeval-modernbert-large-binary",
        max_tokens=512,
        overlap_tokens=64,
        apply_calibration=False,
        vram_gb_est="~1.6 GB",
        notes="同上权重，关闭温度校准 (T=1.0)，用于对比 ECE 与极端误报率",
    ),
    "coder-unixcoder": DetectorSpec(
        key="coder-unixcoder",
        display_name="CODer-UniXcoder (AIGCodeSet)",
        category="开源代码二分类器",
        kind="hf_seq_cls",
        repo_id="mparts/CODer-unixcoder",
        subfolder="seed3/binary",
        max_tokens=256,
        overlap_tokens=32,
        default_ai_label_idx=1,
        whitespace_normalize=True,
        vram_gb_est="~0.6 GB",
        notes="UniXcoder (125M) 在 AIGCodeSet (Python) 微调的二分类器",
    ),
    "unixcoder-codet-m4": DetectorSpec(
        key="unixcoder-codet-m4",
        display_name="UniXcoder (CoDET-M4)",
        category="开源代码二分类器",
        kind="hf_seq_cls",
        repo_id="xcvbbb/unixcoder-codet-m4",
        max_tokens=512,
        overlap_tokens=64,
        default_ai_label_idx=1,
        vram_gb_est="~0.6 GB",
        notes="UniXcoder (125M) 在 CoDET-M4 多语言代码集微调的二分类器",
    ),
    "modernbert-codemirage": DetectorSpec(
        key="modernbert-codemirage",
        display_name="ModernBERT-Base (CodeMirage)",
        category="开源代码二分类器",
        kind="hf_seq_cls",
        repo_id="evamxb/aiss-modern-bert-codemirage",
        max_tokens=512,
        overlap_tokens=64,
        default_ai_label_idx=1,
        vram_gb_est="~0.7 GB",
        notes="ModernBERT-base 在 CodeMirage 微调（注意：在 CodeMirage 上属域内模型）",
    ),
    "modernbert-codet-m4": DetectorSpec(
        key="modernbert-codet-m4",
        display_name="ModernBERT-Base (CoDET-M4)",
        category="开源代码二分类器",
        kind="hf_seq_cls",
        repo_id="evamxb/aiss-modern-bert-codet-m4",
        max_tokens=512,
        overlap_tokens=64,
        default_ai_label_idx=1,
        vram_gb_est="~0.7 GB",
        notes="ModernBERT-base 在 CoDET-M4 微调，同底座跨语料对照",
    ),
    "desklib-deberta": DetectorSpec(
        key="desklib-deberta",
        display_name="Desklib AI Detector (DeBERTa-v3-Large)",
        category="通用文本检测器",
        kind="desklib",
        repo_id="desklib/ai-text-detector-v1.01",
        max_tokens=512,
        overlap_tokens=64,
        vram_gb_est="~1.8 GB",
        notes="RAID 榜单顶尖通用 AI 文本检测器 (DeBERTa-v3-large, 435M)",
    ),
    "chatgpt-roberta": DetectorSpec(
        key="chatgpt-roberta",
        display_name="ChatGPT-Detector (RoBERTa-Base)",
        category="通用文本检测器",
        kind="hf_seq_cls",
        repo_id="Hello-SimpleAI/chatgpt-detector-roberta",
        max_tokens=512,
        overlap_tokens=64,
        default_ai_label_idx=1,
        vram_gb_est="~0.6 GB",
        notes="HC3 训练的经典 RoBERTa-base 通用文本检测基线 (125M)",
    ),
    "fast-detectgpt": DetectorSpec(
        key="fast-detectgpt",
        display_name="Fast-DetectGPT (Qwen2.5-Coder-1.5B)",
        category="零样本统计检测",
        kind="fast_detectgpt",
        repo_id="Qwen/Qwen2.5-Coder-1.5B",
        max_tokens=1024,
        overlap_tokens=0,
        is_probabilistic=False,
        vram_gb_est="~3.2 GB",
        notes="免训练条件概率曲率 (Bao et al. ICLR 2024)，使用 Qwen2.5-Coder-1.5B (bf16/fp16)",
    ),
    "fast-detectgpt-gptneo": DetectorSpec(
        key="fast-detectgpt-gptneo",
        display_name="Fast-DetectGPT (GPT-Neo-2.7B)",
        category="零样本统计检测",
        kind="fast_detectgpt",
        repo_id="EleutherAI/gpt-neo-2.7B",
        max_tokens=1024,
        overlap_tokens=0,
        is_probabilistic=False,
        vram_gb_est="~5.5 GB",
        notes="经典 Fast-DetectGPT GPT-Neo-2.7B 底座 (fp16/bf16)",
    ),
}

SUITES: dict[str, tuple[str, ...]] = {
    "fast": ("ours", "coder-unixcoder", "modernbert-codet-m4", "chatgpt-roberta"),
    "recommended": (
        "ours",
        "ours-uncal",
        "coder-unixcoder",
        "unixcoder-codet-m4",
        "modernbert-codemirage",
        "modernbert-codet-m4",
        "desklib-deberta",
        "chatgpt-roberta",
        "fast-detectgpt",
    ),
    "code-only": (
        "ours",
        "ours-uncal",
        "coder-unixcoder",
        "unixcoder-codet-m4",
        "modernbert-codemirage",
        "modernbert-codet-m4",
    ),
    "full": tuple(DETECTOR_SPECS.keys()),
}


def parse_custom_hf_spec(raw: str, idx: int) -> DetectorSpec:
    """Parse `--hf-model [alias=]org/repo[@subfolder][:ai_idx=1][:max_tokens=512]`."""
    text = raw.strip()
    if not text:
        raise ValueError("Empty --hf-model spec")
    alias = ""
    if "=" in text and (text.index("=") < text.find("/") if "/" in text else False):
        alias, text = text.split("=", 1)
        alias = alias.strip()

    ai_idx = 1
    max_tokens = 512
    parts = text.split(":")
    repo_part = parts[0].strip()
    for opt in parts[1:]:
        if "=" not in opt:
            raise ValueError(f"Invalid option `{opt}` in --hf-model `{raw}` (expected key=value)")
        k, v = opt.split("=", 1)
        k = k.strip().lower()
        if k == "ai_idx":
            ai_idx = int(v)
        elif k == "max_tokens":
            max_tokens = int(v)
        else:
            raise ValueError(f"Unsupported option `{k}` in --hf-model `{raw}`")

    subfolder = ""
    if "@" in repo_part:
        repo_id, subfolder = repo_part.split("@", 1)
        repo_id, subfolder = repo_id.strip(), subfolder.strip()
    else:
        repo_id = repo_part

    key = alias or f"custom-{idx}-{repo_id.split('/')[-1].lower()}"
    key = "".join(ch if (ch.isalnum() or ch in "-_") else "-" for ch in key).strip("-")
    return DetectorSpec(
        key=key,
        display_name=f"{repo_id}" + (f" ({subfolder})" if subfolder else ""),
        category="自定义 HF 模型",
        kind="hf_seq_cls",
        repo_id=repo_id,
        subfolder=subfolder,
        max_tokens=max_tokens,
        default_ai_label_idx=ai_idx,
        vram_gb_est="auto",
        notes=f"用户通过 --hf-model 指定 ({raw})",
    )


# ---------------------------------------------------------------------------
# Smart Label-Mapping Resolver (prevents flipped Human/AI indices!)
# ---------------------------------------------------------------------------

HUMAN_KEYWORDS = (
    "human",
    "real",
    "authentic",
    "original",
    "legit",
    "benign",
)
AI_KEYWORDS = (
    "ai",
    "machine",
    "chatgpt",
    "gpt",
    "llm",
    "bot",
    "fake",
    "synthetic",
    "generated",
    "refined",
    "adversarial",
    "paraphrased",
    "hybrid",
    "model",
    "copilot",
)


def resolve_label_mapping(
    id2label: dict[Any, Any] | None,
    num_labels: int,
    default_ai_idx: int = 1,
) -> dict[str, Any]:
    """Resolve which class indices correspond to AI vs Human from `config.id2label`.

    Handles:
      - Single-logit binary heads (`num_labels == 1` -> sigmoid output is P(AI)).
      - Named binary labels in either order (`0=Human, 1=ChatGPT` or `0=AI, 1=Human`).
      - Multi-class detectors (e.g. 3-class / 4-class Human / Machine / Refined / Adversarial),
        aggregating `P(AI) = sum(P(c) for c in ai_indices)`.
      - Generic `LABEL_0` / `LABEL_1` configs, falling back cleanly to `default_ai_idx`.
    """
    if num_labels <= 1:
        return {
            "mode": "sigmoid",
            "num_labels": num_labels,
            "id2label": {0: "AI"},
            "human_indices": [],
            "ai_indices": [0],
            "resolution": "single_logit_sigmoid",
        }

    normalized: dict[int, str] = {}
    if id2label:
        for k, v in id2label.items():
            try:
                normalized[int(k)] = str(v)
            except (TypeError, ValueError):
                continue

    human_indices: list[int] = []
    ai_indices: list[int] = []

    for idx in range(num_labels):
        raw_name = normalized.get(idx, f"LABEL_{idx}")
        low = raw_name.strip().lower()
        tokens = set(low.replace("-", "_").replace("/", "_").replace(" ", "_").split("_"))

        # Check human first so "HUMAN_GENERATED" is NEVER misclassified as AI due to "generated",
        # while "machine_humanized" is NOT treated as human!
        is_humanized = "humanized" in low or "humanised" in low
        is_human = (not is_humanized) and any(
            kw in tokens or low.startswith(kw) for kw in HUMAN_KEYWORDS
        )
        is_ai = any(kw in tokens or kw in low for kw in AI_KEYWORDS)

        if is_human and not ("machine" in low or "ai_" in low or "_ai" in low or "llm" in low):
            human_indices.append(idx)
        elif is_ai:
            ai_indices.append(idx)

    if human_indices and len(human_indices) < num_labels:
        resolved_ai = [i for i in range(num_labels) if i not in human_indices]
        return {
            "mode": "softmax",
            "num_labels": num_labels,
            "id2label": normalized,
            "human_indices": human_indices,
            "ai_indices": resolved_ai,
            "resolution": "matched_human_complement",
        }

    if ai_indices and len(ai_indices) < num_labels:
        resolved_human = [i for i in range(num_labels) if i not in ai_indices]
        return {
            "mode": "softmax",
            "num_labels": num_labels,
            "id2label": normalized,
            "human_indices": resolved_human,
            "ai_indices": ai_indices,
            "resolution": "matched_ai_labels",
        }

    # Generic LABEL_0 / LABEL_1 fallback
    safe_idx = default_ai_idx if 0 <= default_ai_idx < num_labels else (num_labels - 1)
    return {
        "mode": "softmax",
        "num_labels": num_labels,
        "id2label": normalized,
        "human_indices": [i for i in range(num_labels) if i != safe_idx],
        "ai_indices": [safe_idx],
        "resolution": f"generic_fallback_idx_{safe_idx}",
    }


# ---------------------------------------------------------------------------
# Metrics & Statistical Significance (zero external stats dependencies)
# ---------------------------------------------------------------------------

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


def compute_pr_auc(labels: list[int], scores: list[float]) -> float | None:
    """Exact Average Precision (step-wise area under Precision-Recall curve, matching sklearn)."""
    positives = sum(1 for y in labels if y == 1)
    if positives == 0 or not labels:
        return None
    paired = sorted(zip(scores, labels), key=lambda x: x[0], reverse=True)
    tp = 0
    fp = 0
    prev_recall = 0.0
    ap = 0.0
    i = 0
    n = len(paired)
    while i < n:
        score = paired[i][0]
        while i < n and paired[i][0] == score:
            if paired[i][1] == 1:
                tp += 1
            else:
                fp += 1
            i += 1
        recall = tp / positives
        precision = tp / (tp + fp)
        ap += (recall - prev_recall) * precision
        prev_recall = recall
    return ap


def compute_tpr_at_fpr(labels: list[int], scores: list[float], max_fpr: float) -> float | None:
    """Maximum achievable TPR when keeping Human FPR <= max_fpr across all exact score thresholds."""
    positives = sum(1 for y in labels if y == 1)
    negatives = sum(1 for y in labels if y == 0)
    if positives == 0 or negatives == 0:
        return None
    paired = sorted(zip(scores, labels), key=lambda x: x[0], reverse=True)
    tp = 0
    fp = 0
    best_tpr = 0.0
    i = 0
    n = len(paired)
    while i < n:
        thr = paired[i][0]
        while i < n and paired[i][0] == thr:
            if paired[i][1] == 1:
                tp += 1
            else:
                fp += 1
            i += 1
        fpr = fp / negatives
        if fpr <= max_fpr + 1e-12:
            best_tpr = max(best_tpr, tp / positives)
        else:
            break
    return best_tpr


def compute_best_macro_f1(labels: list[int], scores: list[float]) -> tuple[float | None, float | None]:
    """Exact sweep over all unique score thresholds to find maximum Macro-F1."""
    positives = sum(1 for y in labels if y == 1)
    negatives = sum(1 for y in labels if y == 0)
    if positives == 0 or negatives == 0:
        return None, None
    paired = sorted(zip(scores, labels), key=lambda x: x[0], reverse=True)
    tp = 0
    fp = 0
    best_f1 = -1.0
    best_thr = paired[0][0]
    i = 0
    n = len(paired)
    while i < n:
        thr = paired[i][0]
        while i < n and paired[i][0] == thr:
            if paired[i][1] == 1:
                tp += 1
            else:
                fp += 1
            i += 1
        fn = positives - tp
        tn = negatives - fp
        f1_pos = (2.0 * tp) / (2 * tp + fp + fn) if (2 * tp + fp + fn) > 0 else 0.0
        f1_neg = (2.0 * tn) / (2 * tn + fn + fp) if (2 * tn + fn + fp) > 0 else 0.0
        macro = 0.5 * (f1_pos + f1_neg)
        if macro > best_f1:
            best_f1 = macro
            best_thr = thr
    return best_f1, best_thr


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


def mcnemar_test(
    ref_preds: dict[str, tuple[int, int]],
    other_preds: dict[str, tuple[int, int]],
) -> dict[str, Any] | None:
    """Paired McNemar test comparing reference detector vs another binary classifier.

    Inputs map `sample_id -> (y_true, y_pred)`.
    `b` = ref correct & other wrong; `c` = ref wrong & other correct.
    Uses exact two-sided binomial p-value for small discordant counts (b + c < 25) and
    continuity-corrected chi-square (`df=1`) otherwise.
    """
    shared_ids = set(ref_preds.keys()) & set(other_preds.keys())
    if not shared_ids:
        return None
    b = 0
    c = 0
    both_ok = 0
    both_err = 0
    for sid in shared_ids:
        yt_r, yp_r = ref_preds[sid]
        yt_o, yp_o = other_preds[sid]
        if yt_r != yt_o:
            continue
        r_ok = (yp_r == yt_r)
        o_ok = (yp_o == yt_o)
        if r_ok and not o_ok:
            b += 1
        elif not r_ok and o_ok:
            c += 1
        elif r_ok and o_ok:
            both_ok += 1
        else:
            both_err += 1

    discordant = b + c
    if discordant == 0:
        return {
            "shared": both_ok + both_err,
            "ref_only_correct_b": 0,
            "other_only_correct_c": 0,
            "chi2": 0.0,
            "p_value": 1.0,
            "method": "identical",
        }

    if discordant < 25:
        k = min(b, c)
        prob_tail = sum(math.comb(discordant, i) for i in range(k + 1)) * (0.5 ** discordant)
        p_val = min(1.0, 2.0 * prob_tail)
        chi2 = ((abs(b - c) - 1.0) ** 2) / discordant if abs(b - c) >= 1 else 0.0
        method = "exact_binomial"
    else:
        chi2 = ((abs(b - c) - 1.0) ** 2) / discordant
        p_val = math.erfc(math.sqrt(chi2 / 2.0))
        method = "chi2_continuity_corrected"

    return {
        "shared": both_ok + both_err + discordant,
        "ref_only_correct_b": b,
        "other_only_correct_c": c,
        "chi2": round(chi2, 4),
        "p_value": p_val,
        "method": method,
    }


def summarize_predictions(
    rows: list[dict[str, Any]],
    threshold: float,
    is_probabilistic: bool = True,
) -> dict[str, Any]:
    valid = [r for r in rows if r.get("ai_score") is not None and not r.get("error")]
    errors = len(rows) - len(valid)
    scores = [float(r["ai_score"]) for r in valid]
    latencies = [float(r["latency_ms"]) for r in valid if r.get("latency_ms") is not None]
    buckets = dict(Counter(r["ui_bucket"] for r in valid if r.get("ui_bucket")))

    avg_lat = statistics.mean(latencies) if latencies else None
    summary: dict[str, Any] = {
        "total": len(rows),
        "evaluated": len(valid),
        "errors": errors,
        "is_probabilistic": is_probabilistic,
        "mean_score": round(statistics.mean(scores), 4) if scores else None,
        "median_score": round(statistics.median(scores), 4) if scores else None,
        "avg_latency_ms": round(avg_lat, 2) if avg_lat is not None else None,
        "p50_latency_ms": round(percentile(latencies, 0.50), 2) if latencies else None,
        "p95_latency_ms": round(percentile(latencies, 0.95), 2) if latencies else None,
        "throughput_sps": round(1000.0 / avg_lat, 2) if (avg_lat and avg_lat > 0) else None,
        "ui_buckets": {
            "low (<30%)": buckets.get("low (<30%)", 0),
            "partial (30-50%)": buckets.get("partial (30-50%)", 0),
            "moderate_high (50-80%)": buckets.get("moderate_high (50-80%)", 0),
            "high (>=80%)": buckets.get("high (>=80%)", 0),
        },
    }

    labeled = [r for r in valid if r.get("label") in (0, 1)]
    humans = [r for r in labeled if r["label"] == 0]
    ais = [r for r in labeled if r["label"] == 1]

    if humans:
        h_scores = [float(r["ai_score"]) for r in humans]
        fp_thr = sum(1 for s in h_scores if s >= threshold)
        fp_30 = sum(1 for s in h_scores if s >= 0.30)
        fp_80 = sum(1 for s in h_scores if s >= 0.80)
        fp_95 = sum(1 for s in h_scores if s >= 0.95)
        summary["human_metrics"] = {
            "count": len(humans),
            "fpr_at_threshold": round(fp_thr / len(humans), 4),
            "false_positives_at_threshold": fp_thr,
            "non_low_rate_ge_0.30": round(fp_30 / len(humans), 4),
            "high_tendency_rate_ge_0.80": round(fp_80 / len(humans), 4),
            "extreme_overconfidence_ge_0.95": round(fp_95 / len(humans), 4),
            "mean_score": round(statistics.mean(h_scores), 4),
            "median_score": round(statistics.median(h_scores), 4),
        }

    if ais:
        a_scores = [float(r["ai_score"]) for r in ais]
        tp_thr = sum(1 for s in a_scores if s >= threshold)
        miss_30 = sum(1 for s in a_scores if s < 0.30)
        summary["ai_metrics"] = {
            "count": len(ais),
            "tpr_recall_at_threshold": round(tp_thr / len(ais), 4),
            "fnr_at_threshold": round(1.0 - tp_thr / len(ais), 4),
            "low_tendency_miss_lt_0.30": round(miss_30 / len(ais), 4),
            "mean_score": round(statistics.mean(a_scores), 4),
            "median_score": round(statistics.median(a_scores), 4),
        }

    if humans and ais:
        y_true = [int(r["label"]) for r in labeled]
        y_prob = [float(r["ai_score"]) for r in labeled]
        # Rank metrics use exact raw_score when available (important for unbounded score detectors).
        y_rank = [float(r["raw_score"]) if r.get("raw_score") is not None else float(r["ai_score"]) for r in labeled]
        y_pred = [1 if s >= threshold else 0 for s in y_prob]

        tp = sum(1 for yt, yp in zip(y_true, y_pred) if yt == 1 and yp == 1)
        fp = sum(1 for yt, yp in zip(y_true, y_pred) if yt == 0 and yp == 1)
        tn = sum(1 for yt, yp in zip(y_true, y_pred) if yt == 0 and yp == 0)
        fn = sum(1 for yt, yp in zip(y_true, y_pred) if yt == 1 and yp == 0)

        acc = (tp + tn) / len(y_true)
        prec_pos = tp / (tp + fp) if (tp + fp) else 0.0
        rec_pos = tp / (tp + fn) if (tp + fn) else 0.0
        f1_pos = (2 * prec_pos * rec_pos / (prec_pos + rec_pos)) if (prec_pos + rec_pos) else 0.0

        prec_neg = tn / (tn + fn) if (tn + fn) else 0.0
        rec_neg = tn / (tn + fp) if (tn + fp) else 0.0
        f1_neg = (2 * prec_neg * rec_neg / (prec_neg + rec_neg)) if (prec_neg + rec_neg) else 0.0

        auc = compute_roc_auc(y_true, y_rank)
        pr_auc = compute_pr_auc(y_true, y_rank)
        tpr_1pct = compute_tpr_at_fpr(y_true, y_rank, 0.01)
        tpr_5pct = compute_tpr_at_fpr(y_true, y_rank, 0.05)
        best_f1, best_thr = compute_best_macro_f1(y_true, y_rank)

        ece = compute_ece(y_true, y_prob, n_bins=10) if is_probabilistic else None
        brier = (
            sum((s - y) ** 2 for y, s in zip(y_true, y_prob)) / len(y_true)
            if is_probabilistic
            else None
        )

        summary["binary_metrics"] = {
            "threshold": threshold,
            "tp": tp,
            "fp": fp,
            "tn": tn,
            "fn": fn,
            "accuracy": round(acc, 4),
            "precision_ai": round(prec_pos, 4),
            "recall_ai": round(rec_pos, 4),
            "f1_ai": round(f1_pos, 4),
            "macro_f1": round((f1_pos + f1_neg) / 2.0, 4),
            "best_macro_f1": round(best_f1, 4) if best_f1 is not None else None,
            "best_threshold_raw": round(best_thr, 6) if best_thr is not None else None,
            "roc_auc": round(auc, 4) if auc is not None else None,
            "pr_auc": round(pr_auc, 4) if pr_auc is not None else None,
            "tpr_at_1pct_fpr": round(tpr_1pct, 4) if tpr_1pct is not None else None,
            "tpr_at_5pct_fpr": round(tpr_5pct, 4) if tpr_5pct is not None else None,
            "ece_10bin": round(ece, 4) if ece is not None else None,
            "brier_score": round(brier, 4) if brier is not None else None,
        }

    return summary


# ---------------------------------------------------------------------------
# Detector Wrappers (all return unified dict with ai_score, raw_score, etc.)
# ---------------------------------------------------------------------------

def resolve_torch_device(requested: str) -> tuple[Any, str]:
    import torch

    req = requested.strip().lower()
    if req == "cuda":
        if not torch.cuda.is_available():
            raise RuntimeError("CUDA requested but torch.cuda.is_available() is False.")
        return torch.device("cuda:0"), torch.cuda.get_device_name(0)
    if req == "mps":
        if not (hasattr(torch.backends, "mps") and torch.backends.mps.is_available()):
            raise RuntimeError("MPS requested but torch.backends.mps.is_available() is False.")
        return torch.device("mps"), "Apple Silicon MPS"
    if req == "cpu":
        return torch.device("cpu"), "CPU"
    if req == "auto":
        if torch.cuda.is_available():
            return torch.device("cuda:0"), torch.cuda.get_device_name(0)
        if hasattr(torch.backends, "mps") and torch.backends.mps.is_available():
            return torch.device("mps"), "Apple Silicon MPS"
        return torch.device("cpu"), "CPU"
    raise ValueError(f"Unknown --device value: {requested}")


class BaseDetector:
    def __init__(self, spec: DetectorSpec) -> None:
        self.spec = spec

    def metadata(self) -> dict[str, Any]:
        return {
            "key": self.spec.key,
            "display_name": self.spec.display_name,
            "category": self.spec.category,
            "kind": self.spec.kind,
            "repo_id": self.spec.repo_id,
            "subfolder": self.spec.subfolder or None,
            "is_probabilistic": self.spec.is_probabilistic,
            "notes": self.spec.notes,
        }

    def predict(self, code: str, language: str) -> dict[str, Any]:
        raise NotImplementedError

    def close(self) -> None:
        pass


class CodeEvalLocalDetector(BaseDetector):
    """Wraps CodeEval's production `detector/engine.py` (exact sliding window + calibration)."""

    def __init__(
        self,
        spec: DetectorSpec,
        model_dir: Path,
        device_str: str,
        cpu_threads: int,
        max_chunks: int,
    ) -> None:
        super().__init__(spec)
        import torch
        from settings import Settings
        from engine import Engine

        # Engine's production runtime accepts "auto" | "cuda" | "cpu"; handle "mps" cleanly post-init.
        engine_dev = "cpu" if device_str == "mps" else device_str
        if engine_dev == "auto" and not torch.cuda.is_available():
            engine_dev = "cpu"

        settings = Settings(
            provider="droiddetect",
            token="offline-compare",
            cpu_threads=cpu_threads,
            max_code_bytes=200000,
            device=engine_dev,
            model_dir=model_dir,
            max_chunks=max_chunks,
        )
        if not (model_dir / "manifest.json").is_file():
            from download_models import download

            print(f"[info] Local CodeEval model missing in {model_dir}; fetching from Hugging Face...", flush=True)
            download(settings)

        self.engine = Engine(settings, apply_calibration=spec.apply_calibration)
        if device_str == "mps" or (
            device_str == "auto"
            and not torch.cuda.is_available()
            and hasattr(torch.backends, "mps")
            and torch.backends.mps.is_available()
        ):
            self.engine.device = torch.device("mps")
            self.engine.device_name = "Apple Silicon MPS"
            self.engine.model = self.engine.model.to(device=self.engine.device, dtype=torch.float32).eval()

    def metadata(self) -> dict[str, Any]:
        meta = super().metadata()
        meta["runtime"] = self.engine.runtime_info()
        meta["window_mode"] = "sliding_512_overlap_64"
        return meta

    def predict(self, code: str, language: str) -> dict[str, Any]:
        res = self.engine.detect(code, language)
        score = res.get("aiScore")
        return {
            "ai_score": float(score) if score is not None else None,
            "raw_score": float(score) if score is not None else None,
            "total_tokens": res.get("totalTokens"),
            "chunk_count": len(res.get("chunks") or []),
        }

    def close(self) -> None:
        if hasattr(self, "engine"):
            del self.engine


def _extract_special_token_affixes(tokenizer: Any) -> tuple[list[int], list[int]]:
    """Probe the tokenizer once to find exact [prefix, suffix] special token IDs.

    Avoids `prepare_for_model` silently omitting CLS/SEP on some `PreTrainedTokenizerFast`
    checkpoints (e.g. ModernBERT) and works identically for RoBERTa, UniXcoder, and DeBERTa-v3.
    """
    probe_text = "x"
    plain = tokenizer(probe_text, add_special_tokens=False)["input_ids"]
    full = tokenizer(probe_text, add_special_tokens=True)["input_ids"]
    if plain and len(full) >= len(plain):
        for i in range(len(full) - len(plain) + 1):
            if full[i : i + len(plain)] == plain:
                return full[:i], full[i + len(plain) :]
    # Fallback via cls/bos and sep/eos attributes
    prefix = [tokenizer.cls_token_id] if tokenizer.cls_token_id is not None else (
        [tokenizer.bos_token_id] if tokenizer.bos_token_id is not None else []
    )
    suffix = [tokenizer.sep_token_id] if tokenizer.sep_token_id is not None else (
        [tokenizer.eos_token_id] if tokenizer.eos_token_id is not None else []
    )
    return prefix, suffix


def _wrap_chunk_ids(
    tokenizer: Any,
    chunk_ids: list[int],
    prefix_ids: list[int],
    suffix_ids: list[int],
    max_length: int,
) -> list[int]:
    budget = max(1, max_length - len(prefix_ids) - len(suffix_ids))
    return [*prefix_ids, *chunk_ids[:budget], *suffix_ids]


# ---------------------------------------------------------------------------
# Direct HTTP Model Downloader (works reliably with hf-mirror.com without ETag)
# ---------------------------------------------------------------------------

_INFERENCE_META_EXACT = {
    "config.json",
    "generation_config.json",
    "tokenizer.json",
    "tokenizer_config.json",
    "special_tokens_map.json",
    "added_tokens.json",
    "vocab.json",
    "vocab.txt",
    "merges.txt",
    "spm.model",
    "sentencepiece.bpe.model",
    "tiktoken.model",
    "bpe.codes",
    "preprocessor_config.json",
}

_PROBE_TOKENIZER_FILES = (
    "tokenizer.json",
    "tokenizer_config.json",
    "special_tokens_map.json",
    "added_tokens.json",
    "vocab.json",
    "vocab.txt",
    "merges.txt",
    "spm.model",
    "sentencepiece.bpe.model",
    "generation_config.json",
)


def _hf_endpoint() -> str:
    return (os.environ.get("HF_ENDPOINT") or "https://huggingface.co").strip().rstrip("/")


def _hf_headers(extra: dict[str, str] | None = None) -> dict[str, str]:
    headers = {"User-Agent": "codeeval-compare-detectors/1.0"}
    token = (os.environ.get("HF_TOKEN") or os.environ.get("HUGGING_FACE_HUB_TOKEN") or "").strip()
    if token:
        headers["Authorization"] = f"Bearer {token}"
    if extra:
        headers.update(extra)
    return headers


def _http_get_json(url: str, timeout: int = 30) -> Any:
    req = urllib.request.Request(url, headers=_hf_headers(), method="GET")
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        return json.loads(resp.read().decode("utf-8"))


def _validate_safetensors_file(path: Path) -> bool:
    """Verify `.safetensors` binary header and exact tensor byte coverage without loading tensors."""
    try:
        size = path.stat().st_size
        if size < 16:
            return False
        with path.open("rb") as fh:
            header_len = struct.unpack("<Q", fh.read(8))[0]
            if header_len == 0 or 8 + header_len > size or header_len > 100 * 1024 * 1024:
                return False
            header = json.loads(fh.read(header_len).decode("utf-8"))
        if not isinstance(header, dict):
            return False
        data_bytes = size - 8 - header_len
        max_end = 0
        for key, meta in header.items():
            if key == "__metadata__":
                continue
            if not isinstance(meta, dict) or "data_offsets" not in meta:
                return False
            start, end = meta["data_offsets"]
            if start < 0 or end < start or end > data_bytes:
                return False
            if end > max_end:
                max_end = end
        return max_end == data_bytes
    except Exception:
        return False


def _direct_download_repo_file(
    repo_id: str,
    revision: str,
    remote_rel_path: str,
    dest: Path,
    *,
    optional: bool = False,
    max_retries: int = 4,
) -> bool:
    """Resumable direct HTTP GET download (immune to hf-mirror.com missing ETag headers).

    Returns True if downloaded (or already cached), False if `optional=True` and remote returned 404.
    """
    if dest.is_file() and dest.stat().st_size > 0:
        if dest.suffix == ".safetensors" and not _validate_safetensors_file(dest):
            print(f"  [repair] Removing corrupted/truncated cached file {dest}", flush=True)
            dest.unlink(missing_ok=True)
        else:
            return True

    endpoint = _hf_endpoint()
    encoded_path = "/".join(urllib.parse.quote(part, safe="") for part in remote_rel_path.split("/") if part)
    url = f"{endpoint}/{repo_id}/resolve/{urllib.parse.quote(revision, safe='')}/{encoded_path}"

    dest.parent.mkdir(parents=True, exist_ok=True)
    part_path = dest.with_suffix(dest.suffix + ".part")

    for attempt in range(1, max_retries + 1):
        existing = part_path.stat().st_size if part_path.is_file() else 0
        extra = {"Range": f"bytes={existing}-"} if existing > 0 else None
        req = urllib.request.Request(url, headers=_hf_headers(extra), method="GET")
        try:
            with urllib.request.urlopen(req, timeout=180) as resp:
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
                        if now - last_log >= 3.0:
                            mb = downloaded / (1024 * 1024)
                            speed = (downloaded - existing) / max(1e-6, now - t0) / (1024 * 1024)
                            if total:
                                pct = 100.0 * downloaded / total
                                print(
                                    f"  [download] {remote_rel_path}: {mb:.1f}/{total / (1024 * 1024):.1f} MB "
                                    f"({pct:.1f}%, {speed:.1f} MB/s)",
                                    flush=True,
                                )
                            else:
                                print(f"  [download] {remote_rel_path}: {mb:.1f} MB ({speed:.1f} MB/s)", flush=True)
                            last_log = now

            if total is not None and downloaded < total:
                raise RuntimeError(
                    f"Truncated HTTP body for {remote_rel_path}: received {downloaded}/{total} bytes"
                )
            if dest.suffix == ".json":
                json.loads(part_path.read_text(encoding="utf-8"))
            elif dest.suffix == ".safetensors" and not _validate_safetensors_file(part_path):
                # Corrupt/incomplete safetensors stream (e.g. mirror cut connection without Content-Length).
                part_path.unlink(missing_ok=True)
                raise RuntimeError(f"Downloaded {remote_rel_path} failed safetensors header/size validation")
            part_path.replace(dest)
            size_mb = dest.stat().st_size / (1024 * 1024)
            if size_mb >= 1.0:
                print(f"  [ok] {remote_rel_path} ({size_mb:.2f} MB)", flush=True)
            return True
        except urllib.error.HTTPError as exc:
            if exc.code == 404 and optional:
                part_path.unlink(missing_ok=True)
                return False
            if exc.code in (401, 403, 404) or attempt >= max_retries:
                raise RuntimeError(f"HTTP {exc.code} downloading {url}: {exc.reason}") from exc
            wait = min(30, 2 ** attempt)
            print(f"  [retry {attempt}/{max_retries}] {remote_rel_path} HTTP {exc.code}; waiting {wait}s...", flush=True)
            time.sleep(wait)
        except Exception as exc:
            if attempt >= max_retries:
                raise RuntimeError(f"Failed downloading {url}: {exc}") from exc
            wait = min(30, 2 ** attempt)
            print(f"  [retry {attempt}/{max_retries}] {remote_rel_path} failed ({exc}); waiting {wait}s...", flush=True)
            time.sleep(wait)
    return False


def _select_inference_filenames(filenames: list[str]) -> list[str]:
    """Select only config/tokenizer files and a single weight format (preferring safetensors)."""
    clean = sorted({f for f in filenames if f and "/" not in f})
    meta_files = [f for f in clean if f in _INFERENCE_META_EXACT]

    st_weights = [f for f in clean if f.endswith(".safetensors") or f == "model.safetensors.index.json"]
    bin_weights = [
        f
        for f in clean
        if (f.startswith("pytorch_model") and (f.endswith(".bin") or f.endswith(".bin.index.json")))
    ]
    chosen_weights = st_weights if st_weights else bin_weights
    return sorted(set(meta_files + chosen_weights))


def _list_repo_dir_files(repo_id: str, revision: str, subfolder: str = "") -> list[str] | None:
    """List direct child filenames in `repo_id[/subfolder]` via HF JSON API (direct HTTP GET)."""
    endpoint = _hf_endpoint()
    sub = subfolder.strip("/")
    rev_q = urllib.parse.quote(revision, safe="")

    # 1. Tree API (returns exact files inside root or subfolder)
    tree_url = f"{endpoint}/api/models/{repo_id}/tree/{rev_q}"
    if sub:
        sub_q = "/".join(urllib.parse.quote(p, safe="") for p in sub.split("/"))
        tree_url = f"{tree_url}/{sub_q}"
    try:
        entries = _http_get_json(tree_url, timeout=30)
        if isinstance(entries, list):
            prefix = f"{sub}/" if sub else ""
            names: list[str] = []
            for item in entries:
                if not isinstance(item, dict) or item.get("type") != "file":
                    continue
                path = str(item.get("path") or "")
                if prefix and path.startswith(prefix):
                    rel = path[len(prefix) :]
                elif not prefix:
                    rel = path
                else:
                    continue
                if rel and "/" not in rel:
                    names.append(rel)
            if names:
                return names
    except Exception:
        pass

    # 2. Fallback to model metadata `siblings` list
    try:
        info = _http_get_json(f"{endpoint}/api/models/{repo_id}?revision={rev_q}", timeout=30)
        siblings = info.get("siblings") if isinstance(info, dict) else None
        if isinstance(siblings, list):
            prefix = f"{sub}/" if sub else ""
            names = []
            for sib in siblings:
                rfn = str((sib or {}).get("rfilename") or "")
                if prefix:
                    if not rfn.startswith(prefix):
                        continue
                    rel = rfn[len(prefix) :]
                else:
                    rel = rfn
                if rel and "/" not in rel:
                    names.append(rel)
            if names:
                return names
    except Exception:
        pass

    return None


def _is_local_hf_dir_ready(local_dir: Path) -> bool:
    if not (local_dir / "config.json").is_file() or (local_dir / "config.json").stat().st_size == 0:
        return False

    # Check sharded index first
    for index_name in ("model.safetensors.index.json", "pytorch_model.bin.index.json"):
        idx_path = local_dir / index_name
        if idx_path.is_file() and idx_path.stat().st_size > 0:
            try:
                wmap = json.loads(idx_path.read_text(encoding="utf-8")).get("weight_map") or {}
                shards = sorted(set(wmap.values()))
                if not shards:
                    return False
                for s in shards:
                    sp = local_dir / s
                    if not (sp.is_file() and sp.stat().st_size > 1024):
                        return False
                    if sp.suffix == ".safetensors" and not _validate_safetensors_file(sp):
                        print(f"  [repair] Cached shard {sp} is truncated/corrupted; will re-download.", flush=True)
                        sp.unlink(missing_ok=True)
                        return False
                return True
            except Exception:
                return False

    for single_name in ("model.safetensors", "pytorch_model.bin"):
        wpath = local_dir / single_name
        if wpath.is_file() and wpath.stat().st_size > 1024:
            if wpath.suffix == ".safetensors" and not _validate_safetensors_file(wpath):
                print(f"  [repair] Cached weight {wpath} is truncated/corrupted; will re-download.", flush=True)
                wpath.unlink(missing_ok=True)
                return False
            return True
    return False


def ensure_local_hf_model(
    repo_id: str,
    cache_dir: Path,
    revision: str = "main",
    subfolder: str = "",
) -> Path:
    """Ensure a Hugging Face model (and tokenizer) is downloaded locally via direct HTTP GET.

    Avoids `huggingface_hub` HEAD/ETag failures on mirrors like `hf-mirror.com` and flattens
    optional `subfolder` files into `cache_dir` so Windows `local_files_only=True` loads cleanly.
    """
    as_local = Path(repo_id)
    if as_local.is_dir() and (as_local / "config.json").is_file():
        return as_local

    if _is_local_hf_dir_ready(cache_dir):
        print(f"[cache] Reusing local baseline model in {cache_dir}", flush=True)
        return cache_dir

    sub = subfolder.strip("/")
    prefix = f"{sub}/" if sub else ""
    cache_dir.mkdir(parents=True, exist_ok=True)
    print(f"[download] Preparing {repo_id}" + (f"/{sub}" if sub else "") + f" -> {cache_dir} (via {_hf_endpoint()})", flush=True)

    discovered = _list_repo_dir_files(repo_id, revision, sub)
    if discovered:
        targets = _select_inference_filenames(discovered)
        for fname in targets:
            _direct_download_repo_file(repo_id, revision, f"{prefix}{fname}", cache_dir / fname, optional=False)
        # If subfolder holds weights/config only and tokenizer lives in repo root, fetch root tokenizer files too.
        has_tok = any(
            (cache_dir / t).is_file()
            for t in ("tokenizer.json", "tokenizer_config.json", "vocab.json", "vocab.txt", "spm.model")
        )
        if sub and not has_tok:
            root_files = _list_repo_dir_files(repo_id, revision, "") or []
            for fname in _select_inference_filenames(root_files):
                if fname in _INFERENCE_META_EXACT and fname != "config.json" and not (cache_dir / fname).is_file():
                    _direct_download_repo_file(repo_id, revision, fname, cache_dir / fname, optional=True)
    else:
        # Pure /resolve/ probe fallback when mirror API listing is unavailable
        _direct_download_repo_file(repo_id, revision, f"{prefix}config.json", cache_dir / "config.json", optional=False)
        for fname in _PROBE_TOKENIZER_FILES:
            _direct_download_repo_file(repo_id, revision, f"{prefix}{fname}", cache_dir / fname, optional=True)
        if not _direct_download_repo_file(
            repo_id, revision, f"{prefix}model.safetensors", cache_dir / "model.safetensors", optional=True
        ):
            if _direct_download_repo_file(
                repo_id,
                revision,
                f"{prefix}model.safetensors.index.json",
                cache_dir / "model.safetensors.index.json",
                optional=True,
            ):
                wmap = json.loads((cache_dir / "model.safetensors.index.json").read_text(encoding="utf-8")).get("weight_map") or {}
                for shard in sorted(set(wmap.values())):
                    _direct_download_repo_file(repo_id, revision, f"{prefix}{shard}", cache_dir / shard, optional=False)
            elif not _direct_download_repo_file(
                repo_id, revision, f"{prefix}pytorch_model.bin", cache_dir / "pytorch_model.bin", optional=True
            ):
                if _direct_download_repo_file(
                    repo_id,
                    revision,
                    f"{prefix}pytorch_model.bin.index.json",
                    cache_dir / "pytorch_model.bin.index.json",
                    optional=True,
                ):
                    wmap = json.loads((cache_dir / "pytorch_model.bin.index.json").read_text(encoding="utf-8")).get("weight_map") or {}
                    for shard in sorted(set(wmap.values())):
                        _direct_download_repo_file(repo_id, revision, f"{prefix}{shard}", cache_dir / shard, optional=False)

    if not _is_local_hf_dir_ready(cache_dir):
        raise RuntimeError(
            f"Incomplete model download for {repo_id}" + (f"/{sub}" if sub else "") + f" in {cache_dir}"
        )

    # If a community fine-tune omitted tokenizer files, pull tokenizer files from its base `_name_or_path`.
    has_tok = any(
        (cache_dir / t).is_file()
        for t in ("tokenizer.json", "vocab.json", "vocab.txt", "spm.model", "sentencepiece.bpe.model")
    )
    if not has_tok:
        try:
            cfg = json.loads((cache_dir / "config.json").read_text(encoding="utf-8"))
            base_repo = str(cfg.get("_name_or_path") or "").strip()
            if base_repo and "/" in base_repo and not Path(base_repo).exists() and base_repo != repo_id:
                print(f"  [tokenizer] {repo_id} omitted tokenizer files; fetching from base `{base_repo}`...", flush=True)
                base_files = _list_repo_dir_files(base_repo, "main", "") or list(_PROBE_TOKENIZER_FILES)
                for fname in _select_inference_filenames(base_files):
                    if fname in _INFERENCE_META_EXACT and fname != "config.json" and not (cache_dir / fname).is_file():
                        _direct_download_repo_file(base_repo, "main", fname, cache_dir / fname, optional=True)
        except Exception as exc:
            print(f"  [warn] Base tokenizer fallback skipped ({exc})", flush=True)

    return cache_dir


class HFSequenceClassifierDetector(BaseDetector):
    """Generic wrapper for standard Hugging Face `AutoModelForSequenceClassification` detectors."""

    def __init__(
        self,
        spec: DetectorSpec,
        cache_root: Path,
        device: Any,
        device_name: str,
        window_mode: str = "sliding",
        max_chunks: int = 64,
    ) -> None:
        super().__init__(spec)
        import torch
        from transformers import AutoConfig, AutoModelForSequenceClassification, AutoTokenizer

        self.device = device
        self.device_name = device_name
        self.window_mode = window_mode
        self.max_chunks = max_chunks

        local_dir = ensure_local_hf_model(
            spec.repo_id,
            cache_dir=cache_root / spec.key,
            revision=spec.revision,
            subfolder=spec.subfolder,
        )

        config = AutoConfig.from_pretrained(local_dir, local_files_only=True)
        model_type = getattr(config, "model_type", "")
        if model_type == "modernbert":
            config.reference_compile = False

        self.tokenizer = AutoTokenizer.from_pretrained(local_dir, local_files_only=True)
        load_kwargs: dict[str, Any] = {"local_files_only": True, "config": config}
        if model_type == "modernbert":
            load_kwargs["attn_implementation"] = "sdpa"
        self.model = AutoModelForSequenceClassification.from_pretrained(local_dir, **load_kwargs)
        self.model = self.model.to(device=self.device, dtype=torch.float32).eval()

        # Safely cap usable sequence length (e.g. RoBERTa/UniXcoder max_position_embeddings=514 -> 512 tokens).
        max_pos = getattr(config, "max_position_embeddings", None)
        if isinstance(max_pos, int) and max_pos > 0:
            if model_type in ("roberta", "camembert", "xlm-roberta"):
                usable_pos = max_pos - 2
            else:
                usable_pos = max_pos
            self.max_length = min(spec.max_tokens, usable_pos)
        else:
            self.max_length = spec.max_tokens

        self.label_info = resolve_label_mapping(
            getattr(config, "id2label", None),
            int(getattr(config, "num_labels", 2)),
            default_ai_idx=spec.default_ai_label_idx,
        )
        self.prefix_ids, self.suffix_ids = _extract_special_token_affixes(self.tokenizer)
        print(
            f"[info] {spec.key} ({spec.repo_id}) id2label={self.label_info['id2label']} -> "
            f"ai_indices={self.label_info['ai_indices']} ({self.label_info['resolution']}), "
            f"max_length={self.max_length}, special_affixes=({self.prefix_ids}, {self.suffix_ids}), "
            f"window_mode={self.window_mode}",
            flush=True,
        )

    def metadata(self) -> dict[str, Any]:
        meta = super().metadata()
        meta.update({
            "device": str(self.device),
            "device_name": self.device_name,
            "window_mode": self.window_mode,
            "max_length": self.max_length,
            "label_mapping": self.label_info,
        })
        return meta

    def _score_ids(self, content_ids: list[int]) -> float:
        import torch

        wrapped = _wrap_chunk_ids(
            self.tokenizer, content_ids, self.prefix_ids, self.suffix_ids, self.max_length
        )
        input_ids = torch.tensor([wrapped], device=self.device)
        attention_mask = torch.ones_like(input_ids)
        with torch.inference_mode():
            logits = self.model(input_ids=input_ids, attention_mask=attention_mask).logits
            if self.label_info["mode"] == "sigmoid" or logits.shape[-1] == 1:
                return float(torch.sigmoid(logits.view(-1)[0]).item())
            probs = torch.softmax(logits[0], dim=-1)
            return float(sum(probs[i].item() for i in self.label_info["ai_indices"]))

    def predict(self, code: str, language: str) -> dict[str, Any]:
        text = normalize_coder_whitespace(code) if self.spec.whitespace_normalize else code
        if not text.strip():
            return {"ai_score": None, "raw_score": None, "total_tokens": 0, "chunk_count": 0}

        ids = self.tokenizer(text, add_special_tokens=False, truncation=False)["input_ids"]
        if not ids:
            return {"ai_score": None, "raw_score": None, "total_tokens": 0, "chunk_count": 0}

        n_special = len(self.prefix_ids) + len(self.suffix_ids)
        capacity = max(16, self.max_length - n_special)

        if self.window_mode == "truncate" or len(ids) <= capacity:
            score = self._score_ids(ids[:capacity])
            return {"ai_score": score, "raw_score": score, "total_tokens": len(ids), "chunk_count": 1}

        overlap = min(self.spec.overlap_tokens, capacity // 4)
        step = max(1, capacity - overlap)
        weighted_sum = 0.0
        covered = 0
        chunks = 0
        for start in range(0, len(ids), step):
            end = min(start + capacity, len(ids))
            chunk_score = self._score_ids(ids[start:end])
            weight = end - covered
            weighted_sum += chunk_score * weight
            covered = end
            chunks += 1
            if end == len(ids) or chunks >= self.max_chunks:
                break

        score = weighted_sum / max(1, covered)
        return {
            "ai_score": score,
            "raw_score": score,
            "total_tokens": len(ids),
            "chunk_count": chunks,
        }

    def close(self) -> None:
        if hasattr(self, "model"):
            del self.model
        if hasattr(self, "tokenizer"):
            del self.tokenizer


class DesklibDetector(BaseDetector):
    """Exact loader for `desklib/ai-text-detector-v1.01` (`DesklibAIDetectionModel` on DeBERTa-v3-Large)."""

    def __init__(
        self,
        spec: DetectorSpec,
        cache_root: Path,
        device: Any,
        device_name: str,
        window_mode: str = "sliding",
        max_chunks: int = 64,
    ) -> None:
        super().__init__(spec)
        import torch
        from torch import nn
        from transformers import AutoConfig, AutoModel, AutoTokenizer, PretrainedConfig, PreTrainedModel

        self.device = device
        self.device_name = device_name
        self.window_mode = window_mode
        self.max_chunks = max_chunks
        self.max_length = spec.max_tokens

        local_dir = ensure_local_hf_model(
            spec.repo_id,
            cache_dir=cache_root / spec.key,
            revision=spec.revision,
            subfolder=spec.subfolder,
        )

        class _DesklibAIDetectionModel(PreTrainedModel):
            config_class = PretrainedConfig

            def __init__(self, config: Any) -> None:
                super().__init__(config)
                self.model = AutoModel.from_config(config)
                self.classifier = nn.Linear(config.hidden_size, 1)
                self.init_weights()

            def forward(self, input_ids: torch.Tensor, attention_mask: torch.Tensor) -> torch.Tensor:
                outputs = self.model(input_ids=input_ids, attention_mask=attention_mask)
                last_hidden = outputs[0]
                mask_exp = attention_mask.unsqueeze(-1).expand(last_hidden.size()).float()
                pooled = (last_hidden * mask_exp).sum(dim=1) / torch.clamp(mask_exp.sum(dim=1), min=1e-9)
                return self.classifier(pooled)

        try:
            self.tokenizer = AutoTokenizer.from_pretrained(local_dir, local_files_only=True)
        except Exception as exc:
            raise RuntimeError(
                f"Failed to load tokenizer for {spec.repo_id} from {local_dir} ({exc}). "
                "DeBERTa-v3 requires `sentencepiece` and `protobuf` — run `uv sync` in detector/finetune."
            ) from exc

        self.prefix_ids, self.suffix_ids = _extract_special_token_affixes(self.tokenizer)
        config = AutoConfig.from_pretrained(local_dir, local_files_only=True)
        self.model = _DesklibAIDetectionModel.from_pretrained(
            local_dir, config=config, local_files_only=True
        )
        self.model = self.model.to(device=self.device, dtype=torch.float32).eval()

    def metadata(self) -> dict[str, Any]:
        meta = super().metadata()
        meta.update({
            "device": str(self.device),
            "device_name": self.device_name,
            "window_mode": self.window_mode,
            "max_length": self.max_length,
        })
        return meta

    def _score_ids(self, content_ids: list[int]) -> float:
        import torch

        wrapped = _wrap_chunk_ids(
            self.tokenizer, content_ids, self.prefix_ids, self.suffix_ids, self.max_length
        )
        input_ids = torch.tensor([wrapped], device=self.device)
        attention_mask = torch.ones_like(input_ids)
        with torch.inference_mode():
            logits = self.model(input_ids=input_ids, attention_mask=attention_mask)
            return float(torch.sigmoid(logits.view(-1)[0]).item())

    def predict(self, code: str, language: str) -> dict[str, Any]:
        if not code.strip():
            return {"ai_score": None, "raw_score": None, "total_tokens": 0, "chunk_count": 0}
        ids = self.tokenizer(code, add_special_tokens=False, truncation=False)["input_ids"]
        if not ids:
            return {"ai_score": None, "raw_score": None, "total_tokens": 0, "chunk_count": 0}

        n_special = len(self.prefix_ids) + len(self.suffix_ids)
        capacity = max(16, self.max_length - n_special)

        if self.window_mode == "truncate" or len(ids) <= capacity:
            score = self._score_ids(ids[:capacity])
            return {"ai_score": score, "raw_score": score, "total_tokens": len(ids), "chunk_count": 1}

        overlap = min(self.spec.overlap_tokens, capacity // 4)
        step = max(1, capacity - overlap)
        weighted_sum = 0.0
        covered = 0
        chunks = 0
        for start in range(0, len(ids), step):
            end = min(start + capacity, len(ids))
            chunk_score = self._score_ids(ids[start:end])
            weight = end - covered
            weighted_sum += chunk_score * weight
            covered = end
            chunks += 1
            if end == len(ids) or chunks >= self.max_chunks:
                break

        score = weighted_sum / max(1, covered)
        return {
            "ai_score": score,
            "raw_score": score,
            "total_tokens": len(ids),
            "chunk_count": chunks,
        }

    def close(self) -> None:
        if hasattr(self, "model"):
            del self.model
        if hasattr(self, "tokenizer"):
            del self.tokenizer


def compute_fast_detectgpt_curvature(logits_ref: Any, logits_score: Any, labels: Any) -> float:
    """Exact analytic conditional probability curvature from Bao et al. (ICLR 2024)."""
    import torch

    if logits_ref.size(-1) != logits_score.size(-1):
        vocab = min(logits_ref.size(-1), logits_score.size(-1))
        logits_ref = logits_ref[:, :, :vocab]
        logits_score = logits_score[:, :, :vocab]

    # Always compute log_softmax/softmax in float32 to prevent fp16 overflow in lprobs^2.
    lprobs_score = torch.log_softmax(logits_score.float(), dim=-1)
    probs_ref = torch.softmax(logits_ref.float(), dim=-1)
    target = labels.unsqueeze(-1) if labels.ndim == logits_score.ndim - 1 else labels

    log_likelihood = lprobs_score.gather(dim=-1, index=target).squeeze(-1)
    mean_ref = (probs_ref * lprobs_score).sum(dim=-1)
    var_ref = torch.clamp(
        (probs_ref * torch.square(lprobs_score)).sum(dim=-1) - torch.square(mean_ref),
        min=1e-12,
    )
    discrepancy = (log_likelihood.sum(dim=-1) - mean_ref.sum(dim=-1)) / var_ref.sum(dim=-1).sqrt()
    return float(discrepancy.mean().item())


class FastDetectGPTDetector(BaseDetector):
    """Zero-shot Fast-DetectGPT detector using analytic conditional probability curvature.

    Runs in bfloat16/float16 on CUDA (~3.2 GB VRAM for Qwen2.5-Coder-1.5B, comfortable on RTX 4060).
    Returns raw curvature `d` in `raw_score` and monotonic logistic score `sigmoid((d - 1.0) / 1.5)`
    in `ai_score` (preserving exact ROC-AUC, PR-AUC, TPR@FPR, and Best-F1).
    """

    def __init__(
        self,
        spec: DetectorSpec,
        cache_root: Path,
        device: Any,
        device_name: str,
        score_center: float = 1.0,
        score_scale: float = 1.5,
    ) -> None:
        super().__init__(spec)
        import torch
        from transformers import AutoModelForCausalLM, AutoTokenizer

        self.device = device
        self.device_name = device_name
        self.score_center = score_center
        self.score_scale = score_scale

        if device.type == "cuda":
            self.dtype = torch.bfloat16 if torch.cuda.is_bf16_supported() else torch.float16
        else:
            self.dtype = torch.float32

        local_dir = ensure_local_hf_model(
            spec.repo_id,
            cache_dir=cache_root / spec.key,
            revision=spec.revision,
            subfolder=spec.subfolder,
        )

        self.tokenizer = AutoTokenizer.from_pretrained(local_dir, local_files_only=True)
        self.model = AutoModelForCausalLM.from_pretrained(
            local_dir,
            local_files_only=True,
            torch_dtype=self.dtype,
            low_cpu_mem_usage=True,
        )
        self.model = self.model.to(device=self.device).eval()

    def metadata(self) -> dict[str, Any]:
        meta = super().metadata()
        meta.update({
            "device": str(self.device),
            "device_name": self.device_name,
            "dtype": str(self.dtype),
            "max_tokens": self.spec.max_tokens,
            "window_mode": f"causal_prefix_{self.spec.max_tokens}",
            "score_mapping": f"sigmoid((d - {self.score_center}) / {self.score_scale})",
        })
        return meta

    def predict(self, code: str, language: str) -> dict[str, Any]:
        import torch

        if not code.strip():
            return {"ai_score": None, "raw_score": None, "total_tokens": 0, "chunk_count": 0}
        encoded = self.tokenizer(
            code,
            return_tensors="pt",
            truncation=True,
            max_length=self.spec.max_tokens,
            add_special_tokens=True,
        )
        input_ids = encoded["input_ids"].to(self.device)
        seq_len = int(input_ids.shape[1])
        if seq_len < 2:
            return {"ai_score": None, "raw_score": None, "total_tokens": seq_len, "chunk_count": 0}

        with torch.inference_mode():
            logits = self.model(input_ids=input_ids).logits[:, :-1, :]
            labels = input_ids[:, 1:]
            curvature = compute_fast_detectgpt_curvature(logits, logits, labels)

        if not math.isfinite(curvature):
            raise RuntimeError(f"Non-finite Fast-DetectGPT curvature: {curvature}")

        mapped = _sigmoid((curvature - self.score_center) / self.score_scale)
        return {
            "ai_score": mapped,
            "raw_score": curvature,
            "total_tokens": seq_len,
            "chunk_count": 1,
        }

    def close(self) -> None:
        if hasattr(self, "model"):
            del self.model
        if hasattr(self, "tokenizer"):
            del self.tokenizer


def build_detector(
    spec: DetectorSpec,
    args: argparse.Namespace,
    device: Any,
    device_name: str,
) -> BaseDetector:
    if spec.kind == "codeeval_local":
        return CodeEvalLocalDetector(
            spec=spec,
            model_dir=args.model_dir,
            device_str=args.device,
            cpu_threads=args.cpu_threads,
            max_chunks=args.max_chunks,
        )
    if spec.kind == "hf_seq_cls":
        return HFSequenceClassifierDetector(
            spec=spec,
            cache_root=args.external_cache_dir,
            device=device,
            device_name=device_name,
            window_mode=args.external_window_mode,
            max_chunks=args.max_chunks,
        )
    if spec.kind == "desklib":
        return DesklibDetector(
            spec=spec,
            cache_root=args.external_cache_dir,
            device=device,
            device_name=device_name,
            window_mode=args.external_window_mode,
            max_chunks=args.max_chunks,
        )
    if spec.kind == "fast_detectgpt":
        return FastDetectGPTDetector(
            spec=spec,
            cache_root=args.external_cache_dir,
            device=device,
            device_name=device_name,
        )
    raise ValueError(f"Unsupported detector kind: {spec.kind}")


# ---------------------------------------------------------------------------
# Dataset Loading & Fingerprinting
# ---------------------------------------------------------------------------

def load_eval_rows(
    path: Path,
    split_filter: str,
    lang_filter: set[str],
    limit: int,
    seed: int = 42,
    stratified_limit: bool = True,
) -> list[dict[str, Any]]:
    rows: list[dict[str, Any]] = []
    if path.suffix.lower() == ".parquet":
        import pyarrow.parquet as pq

        table = pq.read_table(path)
        cols = table.column_names
        py_cols = {c: table.column(c).to_pylist() for c in cols}
        for idx in range(table.num_rows):
            obj = {c: py_cols[c][idx] for c in cols}
            if split_filter != "all" and obj.get("dataset_split") != split_filter:
                continue
            lang = normalize_language(obj.get("language"))
            if lang_filter and lang not in lang_filter:
                continue
            obj["language"] = lang
            if not obj.get("sample_id"):
                obj["sample_id"] = f"ROW{idx + 1:06d}"
            rows.append(obj)
    else:
        with path.open("r", encoding="utf-8") as fh:
            for idx, line in enumerate(fh, start=1):
                line = line.strip()
                if not line:
                    continue
                obj = json.loads(line)
                if split_filter != "all" and obj.get("dataset_split") != split_filter:
                    continue
                lang = normalize_language(obj.get("language"))
                if lang_filter and lang not in lang_filter:
                    continue
                obj["language"] = lang
                if not obj.get("sample_id"):
                    obj["sample_id"] = f"ROW{idx:06d}"
                rows.append(obj)

    if limit > 0 and len(rows) > limit:
        if stratified_limit:
            import random

            rng = random.Random(seed)
            groups: dict[Any, list[dict[str, Any]]] = defaultdict(list)
            for r in rows:
                groups[(r.get("label"), r.get("language"), r.get("raw_label") or r.get("bucket"))].append(r)
            for g in groups.values():
                rng.shuffle(g)
            keys = sorted(groups.keys(), key=lambda x: tuple("" if v is None else str(v) for v in x))
            picked: list[dict[str, Any]] = []
            cursors = {k: 0 for k in keys}
            while len(picked) < limit:
                progressed = False
                for k in keys:
                    if cursors[k] < len(groups[k]):
                        picked.append(groups[k][cursors[k]])
                        cursors[k] += 1
                        progressed = True
                        if len(picked) >= limit:
                            break
                if not progressed:
                    break
            rows = picked
        else:
            rows = rows[:limit]

    return rows


def compute_dataset_fingerprint(rows: list[dict[str, Any]]) -> str:
    h = hashlib.sha256()
    h.update(f"n={len(rows)}\n".encode("utf-8"))
    for r in rows:
        sid = str(r.get("sample_id") or "")
        lbl = str(r.get("label"))
        lang = str(r.get("language") or "")
        code_sig = hashlib.md5(str(r.get("code") or "").encode("utf-8", errors="ignore")).hexdigest()[:8]
        h.update(f"{sid}|{lbl}|{lang}|{code_sig}\n".encode("utf-8"))
    return h.hexdigest()[:16]


# ---------------------------------------------------------------------------
# Per-Model Evaluation & Caching
# ---------------------------------------------------------------------------

def evaluate_single_model(
    spec: DetectorSpec,
    rows: list[dict[str, Any]],
    fingerprint: str,
    args: argparse.Namespace,
    device: Any,
    device_name: str,
) -> tuple[dict[str, Any], list[dict[str, Any]]]:
    import torch

    model_out_dir = args.output_dir / "per_model" / spec.key
    pred_path = model_out_dir / "predictions.jsonl"
    summary_path = model_out_dir / "summary.json"

    cache_window_mode = (
        "sliding_512_overlap_64"
        if spec.kind == "codeeval_local"
        else (
            f"causal_prefix_{spec.max_tokens}"
            if spec.kind == "fast_detectgpt"
            else args.external_window_mode
        )
    )

    if args.resume and not args.force and pred_path.is_file() and summary_path.is_file():
        try:
            cached = json.loads(summary_path.read_text(encoding="utf-8"))
            c_meta = cached.get("meta") or {}
            if (
                c_meta.get("dataset_fingerprint") == fingerprint
                and float(c_meta.get("threshold", -1)) == float(args.threshold)
                and c_meta.get("cache_window_mode") == cache_window_mode
                and cached.get("overall", {}).get("total") == len(rows)
            ):
                preds = [
                    json.loads(line)
                    for line in pred_path.read_text(encoding="utf-8").splitlines()
                    if line.strip()
                ]
                print(
                    f"[cache] Reusing completed results for `{spec.key}` "
                    f"(Macro-F1={cached.get('overall', {}).get('binary_metrics', {}).get('macro_f1')}, "
                    f"AUC={cached.get('overall', {}).get('binary_metrics', {}).get('roc_auc')})",
                    flush=True,
                )
                return cached, preds
        except Exception as exc:
            print(f"[cache] Ignoring invalid cache for `{spec.key}` ({exc}); re-running...", flush=True)

    print(f"\n==================== [{spec.key}] {spec.display_name} ====================", flush=True)
    t_load = time.perf_counter()
    detector: BaseDetector | None = None
    predictions: list[dict[str, Any]] = []
    start_eval = time.perf_counter()

    try:
        detector = build_detector(spec, args, device, device_name)
        load_sec = round(time.perf_counter() - t_load, 2)
        det_meta = detector.metadata()
        print(f"[ready] Loaded `{spec.key}` in {load_sec:.2f}s. Evaluating {len(rows)} samples...", flush=True)

        start_eval = time.perf_counter()
        log_every = max(1, min(100, len(rows) // 10 or 1))
        for idx, row in enumerate(rows, start=1):
            code = str(row.get("code") or "")
            lang = row["language"]
            t0 = time.perf_counter()
            err = None
            ai_score = None
            raw_score = None
            total_tokens = None
            chunk_count = None
            try:
                out = detector.predict(code, lang)
                ai_score = out.get("ai_score")
                raw_score = out.get("raw_score")
                total_tokens = out.get("total_tokens")
                chunk_count = out.get("chunk_count")
            except Exception as exc:
                err = str(exc)

            elapsed_ms = round((time.perf_counter() - t0) * 1000.0, 2)
            predictions.append({
                "sample_id": row["sample_id"],
                "language": lang,
                "label": row.get("label"),
                "raw_label": row.get("raw_label"),
                "bucket": row.get("bucket"),
                "generator": row.get("generator"),
                "model_family": row.get("model_family"),
                "generator_group": row.get("generator_group"),
                "domain": row.get("domain"),
                "raw_score": round(float(raw_score), 6) if raw_score is not None else None,
                "ai_score": round(float(ai_score), 6) if ai_score is not None else None,
                "predicted_label": (1 if float(ai_score) >= args.threshold else 0) if ai_score is not None else None,
                "ui_bucket": ui_bucket(float(ai_score)) if ai_score is not None else None,
                "total_tokens": total_tokens,
                "chunk_count": chunk_count,
                "latency_ms": elapsed_ms,
                "error": err,
            })

            if idx % log_every == 0 or idx == len(rows):
                elapsed = time.perf_counter() - start_eval
                rate = idx / max(1e-6, elapsed)
                print(f"  [{spec.key}] {idx}/{len(rows)} ({elapsed:.1f}s, {rate:.1f} samples/s)", flush=True)
    finally:
        if detector is not None:
            detector.close()
            del detector
        gc.collect()
        if torch.cuda.is_available():
            torch.cuda.empty_cache()

    eval_sec = round(time.perf_counter() - start_eval, 2)

    by_lang: dict[str, list[dict[str, Any]]] = defaultdict(list)
    by_raw_label: dict[str, list[dict[str, Any]]] = defaultdict(list)
    by_bucket: dict[str, list[dict[str, Any]]] = defaultdict(list)
    by_generator: dict[str, list[dict[str, Any]]] = defaultdict(list)
    by_gen_group: dict[str, list[dict[str, Any]]] = defaultdict(list)
    by_domain: dict[str, list[dict[str, Any]]] = defaultdict(list)

    for pred in predictions:
        by_lang[pred["language"]].append(pred)
        if pred.get("raw_label"):
            by_raw_label[str(pred["raw_label"])].append(pred)
        if pred.get("bucket"):
            by_bucket[str(pred["bucket"])].append(pred)
        if pred.get("generator"):
            by_generator[str(pred["generator"])].append(pred)
        if pred.get("generator_group"):
            by_gen_group[str(pred["generator_group"])].append(pred)
        if pred.get("domain"):
            by_domain[str(pred["domain"])].append(pred)

    summary = {
        "meta": {
            "evaluated_at": datetime.now(timezone.utc).isoformat(),
            "input": str(args.input),
            "dataset_fingerprint": fingerprint,
            "threshold": args.threshold,
            "cache_window_mode": cache_window_mode,
            "load_elapsed_sec": load_sec,
            "eval_elapsed_sec": eval_sec,
            "detector": det_meta,
        },
        "overall": summarize_predictions(predictions, args.threshold, is_probabilistic=spec.is_probabilistic),
        "by_language": {
            k: summarize_predictions(v, args.threshold, is_probabilistic=spec.is_probabilistic)
            for k, v in sorted(by_lang.items())
        },
        "by_raw_label": {
            k: summarize_predictions(v, args.threshold, is_probabilistic=spec.is_probabilistic)
            for k, v in sorted(by_raw_label.items())
        },
        "by_bucket": {
            k: summarize_predictions(v, args.threshold, is_probabilistic=spec.is_probabilistic)
            for k, v in sorted(by_bucket.items())
        },
        "by_generator_group": {
            k: summarize_predictions(v, args.threshold, is_probabilistic=spec.is_probabilistic)
            for k, v in sorted(by_gen_group.items())
        },
        "by_generator": {
            k: summarize_predictions(v, args.threshold, is_probabilistic=spec.is_probabilistic)
            for k, v in sorted(by_generator.items())
        },
        "by_domain": {
            k: summarize_predictions(v, args.threshold, is_probabilistic=spec.is_probabilistic)
            for k, v in sorted(by_domain.items())
        },
    }

    model_out_dir.mkdir(parents=True, exist_ok=True)
    with pred_path.open("w", encoding="utf-8") as fh:
        for pred in predictions:
            fh.write(json.dumps(pred, ensure_ascii=False) + "\n")
    summary_path.write_text(json.dumps(summary, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    return summary, predictions


# ---------------------------------------------------------------------------
# Comparative Report Generation (Markdown + CSV + JSON)
# ---------------------------------------------------------------------------

def _fmt_pct(val: float | None) -> str:
    return "-" if val is None else f"{val * 100:.2f}%"


def _fmt_num(val: float | None) -> str:
    return "-" if val is None else f"{val:.4f}"


def _fmt_ms(val: float | None) -> str:
    return "-" if val is None else f"{val:.1f}"


def _fmt_p(val: float | None) -> str:
    if val is None:
        return "-"
    if val < 1e-4:
        return "<0.0001***"
    if val < 0.001:
        return f"{val:.4f}***"
    if val < 0.01:
        return f"{val:.4f}**"
    if val < 0.05:
        return f"{val:.4f}*"
    return f"{val:.4f} (ns)"


def render_comparison_markdown(report: dict[str, Any]) -> str:
    meta = report["meta"]
    results = report["models"]
    failures = report["failed_models"]
    mcnemar = report.get("mcnemar_vs_ours") or {}

    lines: list[str] = [
        "# AI 生成代码二分类器横向对比评测报告",
        "",
        f"- 评测时间：`{meta['evaluated_at']}`",
        f"- 数据集：`{meta['input']}`（指纹 `{meta['dataset_fingerprint']}`）",
        f"- 样本规模：**{meta['total_samples']:,}** 条（Human `{meta['human_count']:,}` / AI `{meta['ai_count']:,}`）",
        f"- 运行设备：`{meta['device_name']}`（`{meta['device']}`），判定阈值：`{meta['threshold']}`",
        f"- 外部编码器窗口策略：`{meta['external_window_mode']}`（自研主模型使用 512 词元滑窗、64 词元重叠）",
        "",
        "## 一、总体综合指标对比",
        "",
        "> 说明：对于零样本连续曲率检测器（如 `Fast-DetectGPT`），其核心无阈值排序指标为 **ROC-AUC**、**PR-AUC**、**Best-F1** 与 **TPR@1%/5%FPR**；ECE 与 Brier 仅适用于输出概率分布的有监督分类器。",
        "",
        "| 模型 | 类别 | Acc@0.5 | Macro-F1@0.5 | Best-F1 | ROC-AUC | PR-AUC | 人类 FPR | 人类 ≥80% | 人类 ≥95% | AI Recall | TPR@1%FPR | TPR@5%FPR | ECE | Brier | 耗时(ms) |",
        "| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |",
    ]

    for key, summary in results.items():
        det = summary["meta"]["detector"]
        ov = summary["overall"]
        bm = ov.get("binary_metrics") or {}
        hm = ov.get("human_metrics") or {}
        am = ov.get("ai_metrics") or {}
        is_prob = ov.get("is_probabilistic", True)
        name_cell = f"**{det['display_name']}**" if key == "ours" else det["display_name"]
        ece_str = _fmt_num(bm.get("ece_10bin")) if is_prob else "N/A"
        brier_str = _fmt_num(bm.get("brier_score")) if is_prob else "N/A"
        lines.append(
            f"| {name_cell} | {det['category']} | {_fmt_pct(bm.get('accuracy'))} | "
            f"{_fmt_pct(bm.get('macro_f1'))} | {_fmt_pct(bm.get('best_macro_f1'))} | "
            f"{_fmt_num(bm.get('roc_auc'))} | {_fmt_num(bm.get('pr_auc'))} | "
            f"{_fmt_pct(hm.get('fpr_at_threshold'))} | {_fmt_pct(hm.get('high_tendency_rate_ge_0.80'))} | "
            f"{_fmt_pct(hm.get('extreme_overconfidence_ge_0.95'))} | {_fmt_pct(am.get('tpr_recall_at_threshold'))} | "
            f"{_fmt_pct(bm.get('tpr_at_1pct_fpr'))} | {_fmt_pct(bm.get('tpr_at_5pct_fpr'))} | "
            f"{ece_str} | {brier_str} | {_fmt_ms(ov.get('avg_latency_ms'))} |"
        )
    lines.append("")

    # Section 2: McNemar Significance Test
    if mcnemar:
        lines.extend([
            "## 二、配对显著性检验（McNemar's Test：`ours` vs 各基线，阈值 0.5）",
            "",
            "| 对比基线 | 共享样本 | `ours` 对 / 基线错 (`b`) | `ours` 错 / 基线对 (`c`) | χ² | p-value | 检验方法 |",
            "| --- | ---: | ---: | ---: | ---: | ---: | --- |",
        ])
        for key, stat in mcnemar.items():
            disp = results[key]["meta"]["detector"]["display_name"]
            lines.append(
                f"| {disp} | {stat['shared']:,} | {stat['ref_only_correct_b']:,} | "
                f"{stat['other_only_correct_c']:,} | {stat['chi2']:.2f} | {_fmt_p(stat['p_value'])} | `{stat['method']}` |"
            )
        lines.append("")

    # Section 3: Per-Language Macro-F1 & Human FPR
    all_langs = sorted({lang for s in results.values() for lang in (s.get("by_language") or {}).keys()})
    if all_langs and results:
        lines.extend([
            "## 三、按编程语言分项对比（Macro-F1@0.5 / ROC-AUC）",
            "",
            "| 模型 | " + " | ".join(f"`{lang}`" for lang in all_langs) + " |",
            "| --- | " + " | ".join("---:" for _ in all_langs) + " |",
        ])
        for key, summary in results.items():
            disp = summary["meta"]["detector"]["display_name"]
            cells = []
            for lang in all_langs:
                bm = (summary.get("by_language") or {}).get(lang, {}).get("binary_metrics") or {}
                if bm:
                    cells.append(f"{_fmt_pct(bm.get('macro_f1'))} / {_fmt_num(bm.get('roc_auc'))}")
                else:
                    cells.append("-")
            lines.append(f"| {disp} | " + " | ".join(cells) + " |")
        lines.append("")

        lines.extend([
            "### 按编程语言人类误报率对比（Human FPR@0.5）",
            "",
            "| 模型 | " + " | ".join(f"`{lang}`" for lang in all_langs) + " |",
            "| --- | " + " | ".join("---:" for _ in all_langs) + " |",
        ])
        for key, summary in results.items():
            disp = summary["meta"]["detector"]["display_name"]
            cells = []
            for lang in all_langs:
                hm = (summary.get("by_language") or {}).get(lang, {}).get("human_metrics") or {}
                cells.append(_fmt_pct(hm.get("fpr_at_threshold")))
            lines.append(f"| {disp} | " + " | ".join(cells) + " |")
        lines.append("")

    # Section 4: Per-Category / Variant (e.g. HUMAN vs MACHINE_GENERATED vs REFINED vs ADVERSARIAL / PARAPHRASED)
    all_raw_labels = sorted({rl for s in results.values() for rl in (s.get("by_raw_label") or {}).keys()})
    if len(all_raw_labels) > 1 and results:
        lines.extend([
            "## 四、按原始来源子类别对比（人类误报率 FPR / AI 检出率 Recall @0.5）",
            "",
            "| 模型 | " + " | ".join(f"`{rl}`" for rl in all_raw_labels) + " |",
            "| --- | " + " | ".join("---:" for _ in all_raw_labels) + " |",
        ])
        for key, summary in results.items():
            disp = summary["meta"]["detector"]["display_name"]
            cells = []
            for rl in all_raw_labels:
                st = (summary.get("by_raw_label") or {}).get(rl) or {}
                hm = st.get("human_metrics")
                am = st.get("ai_metrics")
                if hm and not am:
                    cells.append(f"FPR {_fmt_pct(hm.get('fpr_at_threshold'))}")
                elif am and not hm:
                    cells.append(f"Rec {_fmt_pct(am.get('tpr_recall_at_threshold'))}")
                else:
                    cells.append("-")
            lines.append(f"| {disp} | " + " | ".join(cells) + " |")
        lines.append("")

    # Section 5: Per-Domain / Platform Breakdown (e.g. CodeContests, Codeforces, 洛谷, 牛客)
    all_domains = sorted({d for s in results.values() for d in (s.get("by_domain") or {}).keys()})
    if len(all_domains) > 1 and results:
        lines.extend([
            "## 五、按题库/平台来源（Domain）分项对比（Macro-F1@0.5 / 人类 FPR）",
            "",
            "| 模型 | " + " | ".join(f"`{d}`" for d in all_domains) + " |",
            "| --- | " + " | ".join("---:" for _ in all_domains) + " |",
        ])
        for key, summary in results.items():
            disp = summary["meta"]["detector"]["display_name"]
            cells = []
            for dom in all_domains:
                st = (summary.get("by_domain") or {}).get(dom) or {}
                bm = st.get("binary_metrics") or {}
                hm = st.get("human_metrics") or {}
                if bm:
                    cells.append(f"{_fmt_pct(bm.get('macro_f1'))} / {_fmt_pct(hm.get('fpr_at_threshold'))}")
                else:
                    cells.append("-")
            lines.append(f"| {disp} | " + " | ".join(cells) + " |")
        lines.append("")

    # Section 6: Per-Generator Breakdown
    all_gens = sorted({g for s in results.values() for g in (s.get("by_generator") or {}).keys()})
    if 1 < len(all_gens) <= 20 and results:
        sec_num = "六" if len(all_domains) > 1 else "五"
        lines.extend([
            f"## {sec_num}、按生成模型（Generator）分项检出/误报率（@0.5）",
            "",
            "| 生成器 | 样本数 | " + " | ".join(results[k]["meta"]["detector"]["key"] for k in results) + " |",
            "| --- | ---: | " + " | ".join("---:" for _ in results) + " |",
        ])
        first_res = next(iter(results.values()))
        for gen in all_gens:
            cnt = (first_res.get("by_generator") or {}).get(gen, {}).get("evaluated", "-")
            cells = []
            for summary in results.values():
                st = (summary.get("by_generator") or {}).get(gen) or {}
                hm = st.get("human_metrics")
                am = st.get("ai_metrics")
                rate = hm["fpr_at_threshold"] if hm else (am["tpr_recall_at_threshold"] if am else None)
                cells.append(_fmt_pct(rate))
            lines.append(f"| `{gen}` | {cnt} | " + " | ".join(cells) + " |")
        lines.append("")

    if failures:
        lines.extend([
            "## 附：未能运行的模型记录",
            "",
            "| 模型 Key | 仓库 | 失败原因 |",
            "| --- | --- | --- |",
        ])
        for item in failures:
            err_clean = str(item["error"]).replace("\n", " ").replace("|", "\\|")
            lines.append(f"| `{item['key']}` | `{item['repo_id']}` | {err_clean} |")
        lines.append("")

    return "\n".join(lines) + "\n"


def write_comparison_csv(path: Path, report: dict[str, Any]) -> None:
    fieldnames = [
        "key",
        "display_name",
        "category",
        "repo_id",
        "evaluated",
        "errors",
        "accuracy",
        "macro_f1",
        "best_macro_f1",
        "best_threshold_raw",
        "roc_auc",
        "pr_auc",
        "human_fpr",
        "human_ge_80",
        "human_ge_95",
        "ai_recall",
        "tpr_at_1pct_fpr",
        "tpr_at_5pct_fpr",
        "ece_10bin",
        "brier_score",
        "avg_latency_ms",
        "p95_latency_ms",
        "throughput_sps",
    ]
    with path.open("w", encoding="utf-8", newline="") as fh:
        writer = csv.DictWriter(fh, fieldnames=fieldnames)
        writer.writeheader()
        for key, summary in report["models"].items():
            det = summary["meta"]["detector"]
            ov = summary["overall"]
            bm = ov.get("binary_metrics") or {}
            hm = ov.get("human_metrics") or {}
            am = ov.get("ai_metrics") or {}
            writer.writerow({
                "key": key,
                "display_name": det["display_name"],
                "category": det["category"],
                "repo_id": det["repo_id"],
                "evaluated": ov.get("evaluated"),
                "errors": ov.get("errors"),
                "accuracy": bm.get("accuracy"),
                "macro_f1": bm.get("macro_f1"),
                "best_macro_f1": bm.get("best_macro_f1"),
                "best_threshold_raw": bm.get("best_threshold_raw"),
                "roc_auc": bm.get("roc_auc"),
                "pr_auc": bm.get("pr_auc"),
                "human_fpr": hm.get("fpr_at_threshold"),
                "human_ge_80": hm.get("high_tendency_rate_ge_0.80"),
                "human_ge_95": hm.get("extreme_overconfidence_ge_0.95"),
                "ai_recall": am.get("tpr_recall_at_threshold"),
                "tpr_at_1pct_fpr": bm.get("tpr_at_1pct_fpr"),
                "tpr_at_5pct_fpr": bm.get("tpr_at_5pct_fpr"),
                "ece_10bin": bm.get("ece_10bin"),
                "brier_score": bm.get("brier_score"),
                "avg_latency_ms": ov.get("avg_latency_ms"),
                "p95_latency_ms": ov.get("p95_latency_ms"),
                "throughput_sps": ov.get("throughput_sps"),
            })


# ---------------------------------------------------------------------------
# CLI
# ---------------------------------------------------------------------------

def build_arg_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        description="Run unified multi-detector comparison benchmark against CodeEval's ModernBERT-large detector."
    )
    parser.add_argument(
        "--list-models",
        action="store_true",
        default=False,
        help="List all built-in detector presets and suites, then exit.",
    )
    parser.add_argument(
        "--input",
        type=Path,
        default=None,
        help="Input `.jsonl` or `.parquet` benchmark file (e.g. data/external_benchmarks/codemirage/test.jsonl).",
    )
    parser.add_argument(
        "--output-dir",
        type=Path,
        default=DEFAULT_OUTPUT_DIR,
        help=f"Output directory for comparison report and per-model caches (default: {DEFAULT_OUTPUT_DIR}).",
    )
    parser.add_argument(
        "--suite",
        choices=tuple(SUITES.keys()),
        default="recommended",
        help="Built-in model suite to run when --models is omitted (default: recommended).",
    )
    parser.add_argument(
        "--models",
        default="",
        help="Comma-separated preset keys (overrides --suite), e.g. ours,coder-unixcoder,modernbert-codet-m4,desklib-deberta.",
    )
    parser.add_argument(
        "--hf-model",
        action="append",
        default=[],
        help=(
            "Append arbitrary Hugging Face sequence classifier(s). Format: "
            "`[alias=]org/repo[@subfolder][:ai_idx=1][:max_tokens=512]`."
        ),
    )
    parser.add_argument(
        "--model-dir",
        type=Path,
        default=DEFAULT_LOCAL_MODEL_DIR,
        help=f"CodeEval local ModernBERT-large model directory (default: {DEFAULT_LOCAL_MODEL_DIR}).",
    )
    parser.add_argument(
        "--external-cache-dir",
        type=Path,
        default=DEFAULT_EXTERNAL_CACHE_DIR,
        help=f"Local cache directory for direct-downloaded external HF models (default: {DEFAULT_EXTERNAL_CACHE_DIR}).",
    )
    parser.add_argument(
        "--device",
        choices=("auto", "cuda", "mps", "cpu"),
        default="auto",
        help="Inference device (default: auto -> CUDA > MPS > CPU).",
    )
    parser.add_argument(
        "--cpu-threads",
        type=int,
        default=4,
        help="CPU thread count when running on CPU (default: 4).",
    )
    parser.add_argument(
        "--max-chunks",
        type=int,
        default=64,
        help="Max sliding-window chunks per sample (default: 64).",
    )
    parser.add_argument(
        "--external-window-mode",
        choices=("sliding", "truncate"),
        default="sliding",
        help=(
            "Windowing mode for external HF encoders (`sliding` gives every encoder full-file coverage "
            "for maximum fairness; use `truncate` to test out-of-the-box single-window behavior; default: sliding)."
        ),
    )
    parser.add_argument(
        "--threshold",
        type=float,
        default=0.5,
        help="Decision threshold for binary classification metrics (default: 0.5).",
    )
    parser.add_argument(
        "--split-filter",
        default="all",
        help="Optional filter on `dataset_split` field (default: all).",
    )
    parser.add_argument(
        "--languages",
        default="",
        help="Optional comma-separated language filter (e.g. cpp,python,java,go).",
    )
    parser.add_argument(
        "--limit",
        type=int,
        default=0,
        help="Optional stratified sample cap (0 = evaluate all rows; e.g. 2000 for fast RTX 4060 runs).",
    )
    parser.add_argument(
        "--seed",
        type=int,
        default=42,
        help="Random seed when --limit stratified sampling is used (default: 42).",
    )
    parser.add_argument(
        "--no-resume",
        dest="resume",
        action="store_false",
        default=True,
        help="Disable reusing cached per-model results in --output-dir.",
    )
    parser.add_argument(
        "--force",
        action="store_true",
        default=False,
        help="Force re-running selected models even if cached predictions match.",
    )
    parser.add_argument(
        "--fail-fast",
        action="store_true",
        default=False,
        help="Abort immediately if any single model fails to load or run (default: continue & record error).",
    )
    return parser


def print_model_catalog() -> None:
    print("Built-in Detector Presets:\n")
    print(f"{'Key':<24} {'Category':<14} {'VRAM':<10} {'Repo / Source'}")
    print("-" * 96)
    for key, spec in DETECTOR_SPECS.items():
        repo_disp = spec.repo_id + (f" ({spec.subfolder})" if spec.subfolder else "")
        print(f"{key:<24} {spec.category:<14} {spec.vram_gb_est:<10} {repo_disp}")
        if spec.notes:
            print(f"{'':<24} -> {spec.notes}")
    print("\nBuilt-in Suites:")
    for name, members in SUITES.items():
        print(f"  --suite {name:<12}: {', '.join(members)}")


def resolve_selected_specs(args: argparse.Namespace) -> list[DetectorSpec]:
    specs: list[DetectorSpec] = []
    seen_keys: set[str] = set()

    keys = (
        [k.strip() for k in args.models.split(",") if k.strip()]
        if args.models.strip()
        else list(SUITES[args.suite])
    )
    for k in keys:
        if k not in DETECTOR_SPECS:
            raise ValueError(f"Unknown preset `{k}`. Run `--list-models` to inspect available keys.")
        if k not in seen_keys:
            specs.append(DETECTOR_SPECS[k])
            seen_keys.add(k)

    for idx, raw in enumerate(args.hf_model or [], start=1):
        spec = parse_custom_hf_spec(raw, idx)
        if spec.key in seen_keys:
            raise ValueError(f"Duplicate detector key `{spec.key}`.")
        specs.append(spec)
        seen_keys.add(spec.key)

    if not specs:
        raise ValueError("No detectors selected.")
    return specs


def _ensure_utf8_console() -> None:
    for stream in (sys.stdout, sys.stderr):
        if hasattr(stream, "reconfigure"):
            try:
                stream.reconfigure(encoding="utf-8", errors="replace")
            except Exception:
                pass


def main(argv: list[str] | None = None) -> int:
    _ensure_utf8_console()
    args = build_arg_parser().parse_args(argv)
    if args.list_models:
        print_model_catalog()
        return 0
    if args.input is None:
        raise SystemExit("Error: --input is required (or pass --list-models).")
    if not args.input.is_file():
        raise FileNotFoundError(f"Input dataset not found: {args.input}")

    specs = resolve_selected_specs(args)
    lang_filter = {normalize_language(x) for x in args.languages.split(",") if x.strip()}
    rows = load_eval_rows(
        args.input,
        split_filter=args.split_filter,
        lang_filter=lang_filter,
        limit=args.limit,
        seed=args.seed,
    )
    if not rows:
        raise RuntimeError("No samples matched the input file and filters.")

    fingerprint = compute_dataset_fingerprint(rows)
    device, device_name = resolve_torch_device(args.device)
    human_cnt = sum(1 for r in rows if r.get("label") == 0)
    ai_cnt = sum(1 for r in rows if r.get("label") == 1)

    print(
        f"[setup] Input={args.input} | samples={len(rows):,} (Human={human_cnt:,}, AI={ai_cnt:,}) | "
        f"fingerprint={fingerprint} | device={device_name} ({device})",
        flush=True,
    )
    print(f"[setup] Selected detectors ({len(specs)}): {[s.key for s in specs]}", flush=True)

    args.output_dir.mkdir(parents=True, exist_ok=True)
    results: dict[str, dict[str, Any]] = {}
    pred_maps: dict[str, dict[str, tuple[int, int]]] = {}
    failed: list[dict[str, Any]] = []

    for spec in specs:
        try:
            summary, preds = evaluate_single_model(spec, rows, fingerprint, args, device, device_name)
            results[spec.key] = summary
            pred_maps[spec.key] = {
                str(p["sample_id"]): (int(p["label"]), int(p["predicted_label"]))
                for p in preds
                if p.get("label") in (0, 1) and p.get("predicted_label") in (0, 1) and not p.get("error")
            }
        except Exception as exc:
            print(f"[ERROR] Detector `{spec.key}` ({spec.repo_id}) failed: {exc}", flush=True)
            failed.append({
                "key": spec.key,
                "display_name": spec.display_name,
                "repo_id": spec.repo_id,
                "error": str(exc),
            })
            if args.fail_fast:
                raise

    mcnemar_vs_ours: dict[str, Any] = {}
    if "ours" in pred_maps:
        ref_map = pred_maps["ours"]
        for key, other_map in pred_maps.items():
            if key == "ours":
                continue
            stat = mcnemar_test(ref_map, other_map)
            if stat is not None:
                mcnemar_vs_ours[key] = stat

    report = {
        "meta": {
            "evaluated_at": datetime.now(timezone.utc).isoformat(),
            "input": str(args.input),
            "dataset_fingerprint": fingerprint,
            "total_samples": len(rows),
            "human_count": human_cnt,
            "ai_count": ai_cnt,
            "device": str(device),
            "device_name": device_name,
            "threshold": args.threshold,
            "external_window_mode": args.external_window_mode,
        },
        "models": results,
        "mcnemar_vs_ours": mcnemar_vs_ours,
        "failed_models": failed,
    }

    summary_json_path = args.output_dir / "comparison_summary.json"
    summary_md_path = args.output_dir / "comparison_report.md"
    summary_csv_path = args.output_dir / "comparison_table.csv"

    summary_json_path.write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    md_text = render_comparison_markdown(report)
    summary_md_path.write_text(md_text, encoding="utf-8")
    write_comparison_csv(summary_csv_path, report)

    print("\n" + md_text)
    print(f"Saved Markdown report : {summary_md_path}")
    print(f"Saved CSV table       : {summary_csv_path}")
    print(f"Saved JSON summary    : {summary_json_path}")
    return 0 if results else 1


if __name__ == "__main__":
    raise SystemExit(main())
