#!/usr/bin/env python3
"""Offline batch evaluator for CodeEval's local ModernBERT-base binary detector (or DroidDetect baseline).

Supports two inference backends:
  1. --mode http  : Calls an already-running CodeEval `droiddetect` Docker container
                    (default http://localhost:8010/v1/detect) using the HMAC token
                    derived from server/config.yaml. Zero extra model download needed.
  2. --mode local : Loads detector/engine.py directly with PyTorch on CUDA/CPU.
                    Use this when running without Docker or evaluating local checkpoints.

Works for both:
  - Pure human JSONL (e.g., human_samples.jsonl from sample_codecontests.py):
    reports FPR, CodeEval 4-bucket distribution, extreme overconfidence rates,
    per-language breakdown, and worst false positives.
  - Mixed human (label=0) + AI (label=1) JSONL:
    additionally reports Accuracy, Precision, Recall, Macro-F1, ROC-AUC, ECE,
    Brier score, and per-generator breakdown (Seen vs Unseen LLMs).
"""

from __future__ import annotations

import argparse
from collections import Counter, defaultdict
from datetime import datetime, timezone
import hashlib
import hmac
import json
import math
from pathlib import Path
import statistics
import sys
import time
import urllib.error
import urllib.request
from typing import Any

DETECTOR_DIR = Path(__file__).resolve().parents[1]
REPO_ROOT = Path(__file__).resolve().parents[2]
DEFAULT_CONFIG_PATH = REPO_ROOT / "server" / "config.yaml"
DEFAULT_INPUT_PATH = Path(__file__).resolve().parent / "data" / "codecontests_human" / "human_samples.jsonl"
DEFAULT_OUTPUT_DIR = Path(__file__).resolve().parent / "outputs" / "baseline_droiddetect"
DEFAULT_LOCAL_MODEL_DIR = Path(__file__).resolve().parent / "models" / "droiddetect-base"


def normalize_language(language: str) -> str:
    lang = (language or "").strip().lower()
    return "cpp" if lang in ("c++", "cxx") else lang


def apply_temperature(prob: float, temperature: float) -> float:
    """Equivalent to softmax(logits / T)[1] for binary softmax outputs."""
    if temperature == 1.0:
        return prob
    if temperature <= 0:
        raise ValueError("temperature must be > 0")
    p = min(max(prob, 1e-7), 1.0 - 1e-7)
    logit = math.log(p / (1.0 - p))
    scaled = logit / temperature
    if scaled >= 0:
        z = math.exp(-scaled)
        return 1.0 / (1.0 + z)
    z = math.exp(scaled)
    return z / (1.0 + z)


def ui_bucket(score: float) -> str:
    """Matches CodeEval's UI classification thresholds in docs/code-similarity.md."""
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


def compute_roc_auc(labels: list[int], scores: list[float]) -> float | None:
    """Exact ROC-AUC via average ranks (Mann-Whitney U), no external dependencies."""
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
    """Expected Calibration Error across equal-width probability bins."""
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


def derive_token_from_config(config_path: Path) -> str:
    if not config_path.is_file():
        raise FileNotFoundError(
            f"Config file not found: {config_path}. "
            "Pass --config /path/to/server/config.yaml or --token directly."
        )
    try:
        import yaml
    except ImportError as exc:
        raise RuntimeError("Missing PyYAML. Install with `pip install PyYAML` or pass --token directly.") from exc
    data = yaml.safe_load(config_path.read_text(encoding="utf-8")) or {}
    secret = (data.get("jwt") or {}).get("secret", "")
    if not isinstance(secret, str) or not secret:
        raise RuntimeError(f"jwt.secret is missing or empty in {config_path}")
    return hmac.new(secret.encode(), b"codeeval-local-detector-v1", hashlib.sha256).hexdigest()


class HttpDetectorClient:
    def __init__(self, api_url: str, token: str, timeout: float = 60.0) -> None:
        self.base_url = api_url.rstrip("/")
        self.token = token
        self.timeout = timeout

    def healthz(self) -> dict[str, Any]:
        req = urllib.request.Request(f"{self.base_url}/healthz", method="GET")
        try:
            with urllib.request.urlopen(req, timeout=15) as resp:
                return json.loads(resp.read().decode("utf-8"))
        except Exception as exc:
            raise RuntimeError(
                f"Failed to reach detector at {self.base_url}/healthz: {exc}. "
                "Make sure `docker compose up -d droiddetect` is running, or use --mode local."
            ) from exc

    def detect(self, code: str, language: str) -> dict[str, Any]:
        payload = json.dumps({"language": language, "code": code}).encode("utf-8")
        req = urllib.request.Request(
            f"{self.base_url}/v1/detect",
            data=payload,
            method="POST",
            headers={
                "Content-Type": "application/json",
                "Authorization": f"Bearer {self.token}",
            },
        )
        try:
            with urllib.request.urlopen(req, timeout=self.timeout) as resp:
                return json.loads(resp.read().decode("utf-8"))
        except urllib.error.HTTPError as exc:
            detail = exc.read().decode("utf-8", errors="replace")
            raise RuntimeError(f"HTTP {exc.code}: {detail}") from exc


class LocalDetectorClient:
    def __init__(
        self,
        model_dir: Path,
        device: str,
        cpu_threads: int,
        max_chunks: int,
        download_if_missing: bool,
        apply_calibration: bool = False,
    ) -> None:
        if str(DETECTOR_DIR) not in sys.path:
            sys.path.insert(0, str(DETECTOR_DIR))
        from settings import Settings
        from engine import Engine

        settings = Settings(
            provider="droiddetect",
            token="offline-eval",
            cpu_threads=cpu_threads,
            max_code_bytes=100000,
            device=device,
            model_dir=model_dir,
            max_chunks=max_chunks,
        )
        manifest_path = model_dir / "manifest.json"
        if not manifest_path.is_file():
            if download_if_missing:
                from download_models import download
                print(f"[info] Model artifacts not found in {model_dir}; downloading pinned weights...", flush=True)
                download(settings)
            else:
                raise FileNotFoundError(
                    f"Model artifacts not found in {model_dir}. "
                    "Pass --download-if-missing to download pinned DroidDetect weights, "
                    "or point --model-dir to your exported ModernBERT model."
                )
        self.engine = Engine(settings, apply_calibration=apply_calibration)

    def healthz(self) -> dict[str, Any]:
        info = self.engine.runtime_info()
        info["status"] = "ready"
        info["mode"] = "local"
        return info

    def detect(self, code: str, language: str) -> dict[str, Any]:
        return self.engine.detect(code, language)


def summarize_group(rows: list[dict[str, Any]], threshold: float) -> dict[str, Any]:
    valid = [r for r in rows if r.get("ai_score") is not None and not r.get("error")]
    errors = len(rows) - len(valid)
    scores = [float(r["ai_score"]) for r in valid]
    buckets = dict(Counter(r["ui_bucket"] for r in valid))

    summary: dict[str, Any] = {
        "total": len(rows),
        "evaluated": len(valid),
        "errors": errors,
        "mean_score": round(statistics.mean(scores), 4) if scores else None,
        "median_score": round(statistics.median(scores), 4) if scores else None,
        "p90_score": round(percentile(scores, 0.90), 4) if scores else None,
        "max_score": round(max(scores), 4) if scores else None,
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
        y_score = [float(r["ai_score"]) for r in labeled]
        y_pred = [1 if s >= threshold else 0 for s in y_score]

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

        auc = compute_roc_auc(y_true, y_score)
        ece = compute_ece(y_true, y_score, n_bins=10)
        brier = sum((s - y) ** 2 for y, s in zip(y_true, y_score)) / len(y_true)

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
            "roc_auc": round(auc, 4) if auc is not None else None,
            "ece_10bin": round(ece, 4) if ece is not None else None,
            "brier_score": round(brier, 4),
        }

    return summary


def fmt_pct(value: float | None) -> str:
    return "-" if value is None else f"{value * 100:.2f}%"


def fmt_num(value: float | None) -> str:
    return "-" if value is None else f"{value:.4f}"


def render_markdown_report(summary: dict[str, Any]) -> str:
    lines: list[str] = []
    meta = summary["meta"]
    overall = summary["overall"]
    lines.append("# 本地代码检测模型评测报告")
    lines.append("")
    lines.append(f"- 评测时间：`{meta['evaluated_at']}`")
    lines.append(f"- 输入文件：`{meta['input']}`")
    lines.append(f"- 推理模式：`{meta['mode']}`（设备：`{meta['runtime'].get('deviceName') or meta['runtime'].get('device')}`）")
    lines.append(f"- 判定阈值：`{meta['threshold']}`，温度系数：`{meta['temperature']}`")
    lines.append(f"- 样本总数：`{overall['total']}`（成功 `{overall['evaluated']}`，失败 `{overall['errors']}`）")
    lines.append("")

    lines.append("## 一、总体结果")
    lines.append("")
    if "human_metrics" in overall:
        hm = overall["human_metrics"]
        lines.append(
            f"- **人类样本（n={hm['count']}）**："
            f"假阳性率 FPR@{meta['threshold']} = **{fmt_pct(hm['fpr_at_threshold'])}** "
            f"({hm['false_positives_at_threshold']}/{hm['count']})，"
            f"高生成倾向（≥80%）= **{fmt_pct(hm['high_tendency_rate_ge_0.80'])}**，"
            f"极端过度自信（≥95%）= **{fmt_pct(hm['extreme_overconfidence_ge_0.95'])}**，"
            f"平均分 = `{fmt_pct(hm['mean_score'])}`"
        )
    if "ai_metrics" in overall:
        am = overall["ai_metrics"]
        lines.append(
            f"- **AI 样本（n={am['count']}）**："
            f"检出率 Recall@{meta['threshold']} = **{fmt_pct(am['tpr_recall_at_threshold'])}**，"
            f"漏检率 FNR = **{fmt_pct(am['fnr_at_threshold'])}**，"
            f"低倾向漏检（<30%）= **{fmt_pct(am['low_tendency_miss_lt_0.30'])}**，"
            f"平均分 = `{fmt_pct(am['mean_score'])}`"
        )
    if "binary_metrics" in overall:
        bm = overall["binary_metrics"]
        lines.append(
            f"- **二分类综合指标**：Accuracy = **{fmt_pct(bm['accuracy'])}**，"
            f"Macro-F1 = **{fmt_pct(bm['macro_f1'])}**，"
            f"ROC-AUC = **{fmt_num(bm['roc_auc'])}**，"
            f"ECE(10-bin) = **{fmt_num(bm['ece_10bin'])}**，"
            f"Brier = `{fmt_num(bm['brier_score'])}`"
        )
    lines.append("")

    b = overall["ui_buckets"]
    lines.append("### CodeEval 界面四区间分布")
    lines.append("")
    lines.append("| 低生成倾向 (<30%) | 部分生成倾向 (30–50%) | 较高生成倾向 (50–80%) | 高生成倾向 (≥80%) |")
    lines.append("| ---: | ---: | ---: | ---: |")
    lines.append(
        f"| {b['low (<30%)']} | {b['partial (30-50%)']} | {b['moderate_high (50-80%)']} | {b['high (>=80%)']} |"
    )
    lines.append("")

    lines.append("## 二、按语言分项统计")
    lines.append("")
    lines.append("| 语言 | 样本数 | 人类 FPR@阈值 | 人类 ≥80% | AI Recall@阈值 | Macro-F1 | ROC-AUC | 平均分 |")
    lines.append("| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |")
    for lang, stats in sorted(summary["by_language"].items()):
        hm = stats.get("human_metrics") or {}
        am = stats.get("ai_metrics") or {}
        bm = stats.get("binary_metrics") or {}
        lines.append(
            f"| {lang} | {stats['evaluated']} | {fmt_pct(hm.get('fpr_at_threshold'))} | "
            f"{fmt_pct(hm.get('high_tendency_rate_ge_0.80'))} | {fmt_pct(am.get('tpr_recall_at_threshold'))} | "
            f"{fmt_pct(bm.get('macro_f1'))} | {fmt_num(bm.get('roc_auc'))} | {fmt_pct(stats.get('mean_score'))} |"
        )
    lines.append("")

    if summary["by_bucket"]:
        lines.append("## 三、按提交来源桶（正确解 vs 错误解）统计")
        lines.append("")
        lines.append("| 来源桶 | 样本数 | 人类 FPR@阈值 | 人类 ≥80% | 平均分 |")
        lines.append("| --- | ---: | ---: | ---: | ---: |")
        for bucket, stats in sorted(summary["by_bucket"].items()):
            hm = stats.get("human_metrics") or {}
            lines.append(
                f"| {bucket} | {stats['evaluated']} | {fmt_pct(hm.get('fpr_at_threshold'))} | "
                f"{fmt_pct(hm.get('high_tendency_rate_ge_0.80'))} | {fmt_pct(stats.get('mean_score'))} |"
            )
        lines.append("")

    if len(summary.get("by_generator_group") or {}) > 1:
        lines.append("## 四、Seen LLM vs Unseen LLM 分组统计")
        lines.append("")
        lines.append("| 分组 | 样本数 | 人类 FPR@阈值 | AI Recall@阈值 | 平均分 | 中位数 |")
        lines.append("| --- | ---: | ---: | ---: | ---: | ---: |")
        for grp, stats in sorted(summary["by_generator_group"].items()):
            hm = stats.get("human_metrics") or {}
            am = stats.get("ai_metrics") or {}
            lines.append(
                f"| {grp} | {stats['evaluated']} | {fmt_pct(hm.get('fpr_at_threshold'))} | "
                f"{fmt_pct(am.get('tpr_recall_at_threshold'))} | {fmt_pct(stats.get('mean_score'))} | "
                f"{fmt_pct(stats.get('median_score'))} |"
            )
        lines.append("")

    if len(summary["by_generator"]) > 1:
        lines.append("## 五、按生成来源（Generator）统计")
        lines.append("")
        lines.append("| 来源 | 样本数 | 检出/误报率 (score≥阈值) | 平均分 | 中位数 |")
        lines.append("| --- | ---: | ---: | ---: | ---: |")
        for gen, stats in sorted(summary["by_generator"].items()):
            hm = stats.get("human_metrics")
            am = stats.get("ai_metrics")
            rate = hm["fpr_at_threshold"] if hm else (am["tpr_recall_at_threshold"] if am else None)
            lines.append(
                f"| {gen} | {stats['evaluated']} | {fmt_pct(rate)} | "
                f"{fmt_pct(stats.get('mean_score'))} | {fmt_pct(stats.get('median_score'))} |"
            )
        lines.append("")

    if summary["worst_false_positives"]:
        lines.append("## 六、典型误报案例（纯人工样本 Top-10 高分）")
        lines.append("")
        lines.append("| 样本 ID | 题名 | 语言 | 来源桶 | Tokens | AI 分数 |")
        lines.append("| --- | --- | --- | --- | ---: | ---: |")
        for item in summary["worst_false_positives"]:
            lines.append(
                f"| {item['sample_id']} | {item.get('problem_name', '')} | {item['language']} | "
                f"{item.get('bucket', '')} | {item.get('total_tokens', '-')} | **{fmt_pct(item['ai_score'])}** |"
            )
        lines.append("")

    return "\n".join(lines) + "\n"


def build_arg_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        description="Run offline batch evaluation for local ModernBERT-base binary detector (or DroidDetect baseline)."
    )
    parser.add_argument(
        "--input",
        type=Path,
        default=DEFAULT_INPUT_PATH,
        help=f"Input JSONL or Parquet file (default: {DEFAULT_INPUT_PATH}).",
    )
    parser.add_argument(
        "--output-dir",
        type=Path,
        default=DEFAULT_OUTPUT_DIR,
        help=f"Directory to write predictions.jsonl, summary.json, summary.md (default: {DEFAULT_OUTPUT_DIR}).",
    )
    parser.add_argument(
        "--mode",
        choices=("http", "local"),
        default="http",
        help="http: call running Docker droiddetect container; local: run PyTorch Engine directly (default: http).",
    )
    parser.add_argument(
        "--api-url",
        default="http://localhost:8010",
        help="Detector HTTP base URL for --mode http (default: http://localhost:8010).",
    )
    parser.add_argument(
        "--config",
        type=Path,
        default=DEFAULT_CONFIG_PATH,
        help=f"Path to CodeEval server/config.yaml to derive HMAC token for --mode http (default: {DEFAULT_CONFIG_PATH}).",
    )
    parser.add_argument(
        "--token",
        default="",
        help="Optional explicit Bearer token for --mode http (overrides --config).",
    )
    parser.add_argument(
        "--model-dir",
        type=Path,
        default=DEFAULT_LOCAL_MODEL_DIR,
        help=f"Local DroidDetect artifact directory for --mode local (default: {DEFAULT_LOCAL_MODEL_DIR}).",
    )
    parser.add_argument(
        "--download-if-missing",
        action="store_true",
        default=False,
        help="For --mode local, download pinned DroidDetect weights into --model-dir if missing.",
    )
    parser.add_argument(
        "--device",
        choices=("auto", "cuda", "cpu"),
        default="auto",
        help="Device for --mode local (default: auto).",
    )
    parser.add_argument(
        "--cpu-threads",
        type=int,
        default=4,
        help="CPU thread count for --mode local (default: 4).",
    )
    parser.add_argument(
        "--max-chunks",
        type=int,
        default=64,
        help="Maximum 512-token chunks per sample for --mode local (default: 64).",
    )
    parser.add_argument(
        "--threshold",
        type=float,
        default=0.5,
        help="Binary classification threshold on calibrated ai_score (default: 0.5).",
    )
    parser.add_argument(
        "--temperature",
        type=float,
        default=1.0,
        help="Optional temperature scaling factor T > 0 (default: 1.0 = uncalibrated).",
    )
    parser.add_argument(
        "--use-model-calibration",
        action="store_true",
        default=False,
        help="For --mode local, load `temperature` from `<model-dir>/calibration.json` if present.",
    )
    parser.add_argument(
        "--default-label",
        type=int,
        choices=(0, 1),
        default=None,
        help="Optional fallback label (0=human, 1=AI) when input JSONL rows omit `label`.",
    )
    parser.add_argument(
        "--split-filter",
        default="all",
        help="Filter rows by dataset_split (e.g. test, val, train, or all; default: all).",
    )
    parser.add_argument(
        "--languages",
        default="",
        help="Optional comma-separated language filter (e.g. cpp,python,java).",
    )
    parser.add_argument(
        "--limit",
        type=int,
        default=0,
        help="Optional max number of samples to evaluate (0 = all).",
    )
    return parser


def load_eval_rows(
    path: Path,
    split_filter: str,
    lang_filter: set[str],
    default_label: int | None,
    limit: int,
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
            lang = normalize_language(str(obj.get("language") or ""))
            if lang_filter and lang not in lang_filter:
                continue
            obj["language"] = lang
            if not obj.get("sample_id"):
                obj["sample_id"] = f"ROW{idx + 1:05d}"
            if obj.get("label") is None and default_label is not None:
                obj["label"] = default_label
            rows.append(obj)
            if limit > 0 and len(rows) >= limit:
                break
        return rows

    with path.open("r", encoding="utf-8") as fh:
        for idx, line in enumerate(fh, start=1):
            line = line.strip()
            if not line:
                continue
            obj = json.loads(line)
            if split_filter != "all" and obj.get("dataset_split") != split_filter:
                continue
            lang = normalize_language(str(obj.get("language") or ""))
            if lang_filter and lang not in lang_filter:
                continue
            obj["language"] = lang
            if "sample_id" not in obj:
                obj["sample_id"] = f"ROW{idx:05d}"
            if "label" not in obj and default_label is not None:
                obj["label"] = default_label
            rows.append(obj)
            if limit > 0 and len(rows) >= limit:
                break
    return rows


def main() -> int:
    args = build_arg_parser().parse_args()
    if not args.input.is_file():
        raise FileNotFoundError(f"Input file not found: {args.input}")
    if args.temperature <= 0:
        raise ValueError("--temperature must be > 0")

    lang_filter = {normalize_language(x) for x in args.languages.split(",") if x.strip()}
    rows = load_eval_rows(args.input, args.split_filter, lang_filter, args.default_label, args.limit)

    if not rows:
        raise RuntimeError("No samples matched the input file and filters.")

    if args.mode == "http":
        token = args.token.strip() or derive_token_from_config(args.config)
        client: HttpDetectorClient | LocalDetectorClient = HttpDetectorClient(args.api_url, token)
    else:
        # When --use-model-calibration is set, apply calibration directly inside Engine (on exact chunk logits).
        client = LocalDetectorClient(
            model_dir=args.model_dir,
            device=args.device,
            cpu_threads=args.cpu_threads,
            max_chunks=args.max_chunks,
            download_if_missing=args.download_if_missing,
            apply_calibration=args.use_model_calibration,
        )

    runtime_info = client.healthz()
    effective_temp = args.temperature
    post_temp = args.temperature
    if runtime_info.get("calibrationApplied") and runtime_info.get("temperature"):
        engine_temp = float(runtime_info["temperature"])
        print(f"[info] Engine applied model calibration.json temperature T={engine_temp}", flush=True)
        if args.temperature == 1.0:
            effective_temp = engine_temp
            post_temp = 1.0  # Already scaled inside Engine; never double-scale.
        else:
            effective_temp = engine_temp * args.temperature
            post_temp = args.temperature
    elif args.mode == "local" and args.use_model_calibration:
        cal_path = args.model_dir / "calibration.json"
        if cal_path.is_file():
            cal_data = json.loads(cal_path.read_text(encoding="utf-8"))
            if cal_data.get("temperature"):
                effective_temp = float(cal_data["temperature"])
                post_temp = effective_temp
                print(f"[info] Loaded calibrated temperature T={effective_temp} from {cal_path}", flush=True)

    print(f"[info] Connected ({args.mode}): {json.dumps(runtime_info, ensure_ascii=False)}", flush=True)
    print(f"[info] Evaluating {len(rows)} samples (threshold={args.threshold}, effective_T={effective_temp})...", flush=True)

    args.output_dir.mkdir(parents=True, exist_ok=True)
    predictions: list[dict[str, Any]] = []
    start_ts = time.perf_counter()

    for idx, row in enumerate(rows, start=1):
        code = str(row.get("code") or "")
        lang = row["language"]
        t0 = time.perf_counter()
        error_msg = None
        raw_score = None
        cal_score = None
        total_tokens = None
        chunk_count = None
        try:
            res = client.detect(code, lang)
            raw_score = res.get("aiScore")
            if raw_score is not None:
                cal_score = apply_temperature(float(raw_score), post_temp)
            total_tokens = res.get("totalTokens")
            chunk_count = len(res.get("chunks") or [])
        except Exception as exc:
            error_msg = str(exc)

        elapsed_ms = round((time.perf_counter() - t0) * 1000.0, 2)
        pred = {
            "sample_id": row["sample_id"],
            "problem_id": row.get("problem_id"),
            "problem_name": row.get("problem_name"),
            "language": lang,
            "bucket": row.get("bucket"),
            "generator": row.get("generator"),
            "generator_group": row.get("generator_group") or ("human" if row.get("label") == 0 else None),
            "dataset_split": row.get("dataset_split"),
            "label": row.get("label"),
            "raw_ai_score": round(float(raw_score), 6) if raw_score is not None else None,
            "ai_score": round(float(cal_score), 6) if cal_score is not None else None,
            "predicted_label": (1 if cal_score >= args.threshold else 0) if cal_score is not None else None,
            "ui_bucket": ui_bucket(cal_score) if cal_score is not None else None,
            "total_tokens": total_tokens,
            "chunk_count": chunk_count,
            "latency_ms": elapsed_ms,
            "error": error_msg,
        }
        predictions.append(pred)

        if idx % 20 == 0 or idx == len(rows):
            elapsed = time.perf_counter() - start_ts
            print(f"[progress] {idx}/{len(rows)} done ({elapsed:.1f}s)", flush=True)

    by_lang: dict[str, list[dict[str, Any]]] = defaultdict(list)
    by_bucket: dict[str, list[dict[str, Any]]] = defaultdict(list)
    by_gen: dict[str, list[dict[str, Any]]] = defaultdict(list)
    by_gen_group: dict[str, list[dict[str, Any]]] = defaultdict(list)
    by_split: dict[str, list[dict[str, Any]]] = defaultdict(list)

    for pred in predictions:
        by_lang[pred["language"]].append(pred)
        if pred.get("bucket"):
            by_bucket[str(pred["bucket"])].append(pred)
        if pred.get("generator"):
            by_gen[str(pred["generator"])].append(pred)
        if pred.get("generator_group"):
            by_gen_group[str(pred["generator_group"])].append(pred)
        if pred.get("dataset_split"):
            by_split[str(pred["dataset_split"])].append(pred)

    worst_fp = sorted(
        [p for p in predictions if p.get("label") == 0 and p.get("ai_score") is not None],
        key=lambda x: x["ai_score"],
        reverse=True,
    )[:10]
    worst_fn = sorted(
        [p for p in predictions if p.get("label") == 1 and p.get("ai_score") is not None],
        key=lambda x: x["ai_score"],
    )[:10]

    summary = {
        "meta": {
            "evaluated_at": datetime.now(timezone.utc).isoformat(),
            "input": str(args.input),
            "mode": args.mode,
            "runtime": runtime_info,
            "threshold": args.threshold,
            "temperature": effective_temp,
            "split_filter": args.split_filter,
            "total_elapsed_sec": round(time.perf_counter() - start_ts, 2),
        },
        "overall": summarize_group(predictions, args.threshold),
        "by_language": {k: summarize_group(v, args.threshold) for k, v in sorted(by_lang.items())},
        "by_bucket": {k: summarize_group(v, args.threshold) for k, v in sorted(by_bucket.items())},
        "by_generator_group": {k: summarize_group(v, args.threshold) for k, v in sorted(by_gen_group.items())},
        "by_generator": {k: summarize_group(v, args.threshold) for k, v in sorted(by_gen.items())},
        "by_dataset_split": {k: summarize_group(v, args.threshold) for k, v in sorted(by_split.items())},
        "worst_false_positives": worst_fp,
        "worst_false_negatives": worst_fn,
    }

    pred_path = args.output_dir / "predictions.jsonl"
    summary_json_path = args.output_dir / "summary.json"
    summary_md_path = args.output_dir / "summary.md"

    with pred_path.open("w", encoding="utf-8") as fh:
        for pred in predictions:
            fh.write(json.dumps(pred, ensure_ascii=False) + "\n")
    summary_json_path.write_text(json.dumps(summary, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    report_md = render_markdown_report(summary)
    summary_md_path.write_text(report_md, encoding="utf-8")

    print("\n" + report_md)
    print(f"Saved predictions : {pred_path}")
    print(f"Saved summary JSON: {summary_json_path}")
    print(f"Saved summary MD  : {summary_md_path}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
