#!/usr/bin/env python3
"""Download and prepare `project-droid/DroidCollection` for binary AI-code detection.

Streams Parquet row-groups in two low-memory passes (<500 MB RAM even for all ~1.05M rows):
  1. Downloads all `.parquet` files from `project-droid/DroidCollection` (or reads `--local-parquet-dir`).
  2. Auto-detects schema case-insensitively and recovers Hugging Face ClassLabel names if stored as ints.
  3. Maps 4-class Droid labels into binary:
       - `--binary-mode all-ai` (default): HUMAN_GENERATED -> 0;
         MACHINE_GENERATED / MACHINE_REFINED / MACHINE_GENERATED_ADVERSARIAL -> 1.
       - `--binary-mode strict`: HUMAN_GENERATED -> 0; MACHINE_GENERATED -> 1 (drops refined/adversarial).
  4. Keeps ALL languages and ALL samples by default (`--languages all`, `--max-samples 0`),
     with optional language filtering, per-split caps, and optional 1:1 balancing.
  5. Performs exact normalized-code deduplication and enforces strict zero-overlap across
     train/val/test and any `--exclude-jsonl` evaluation sets (e.g. CodeContests test sets).
  6. Writes compact Parquet splits (`train.parquet`, `val.parquet`, `test.parquet`), a stratified
     `test_eval_sample.jsonl` for quick `eval_baseline.py` checks, and `dataset_summary.{json,md}`.
"""

from __future__ import annotations

import argparse
from collections import Counter, defaultdict
from datetime import datetime, timezone
import hashlib
import json
import os
from pathlib import Path
import random
import re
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

import pyarrow as pa
import pyarrow.parquet as pq

DEFAULT_DATASET_REPO = "project-droid/DroidCollection"
DEFAULT_RAW_DIR = Path(__file__).resolve().parent / "data" / "droidcollection_parquet"
DEFAULT_OUTPUT_DIR = Path(__file__).resolve().parent / "data" / "droidcollection_binary"

LANGUAGE_ALIASES = {
    "c++": "cpp",
    "cxx": "cpp",
    "cc": "cpp",
    "c": "c",
    "py": "python",
    "python3": "python",
    "python 3": "python",
    "python2": "python",
    "golang": "go",
    "js": "javascript",
    "node": "javascript",
    "ts": "typescript",
    "c#": "csharp",
    "cs": "csharp",
    "c-sharp": "csharp",
    "rb": "ruby",
    "rs": "rust",
    "kt": "kotlin",
}

INT_TO_DROID_LABEL = {
    0: "HUMAN_GENERATED",
    1: "MACHINE_GENERATED",
    2: "MACHINE_REFINED",
    3: "MACHINE_GENERATED_ADVERSARIAL",
}

OUT_SCHEMA = pa.schema([
    pa.field("sample_id", pa.string()),
    pa.field("code", pa.string()),
    pa.field("label", pa.int8()),
    pa.field("raw_label", pa.string()),
    pa.field("language", pa.string()),
    pa.field("generator", pa.string()),
    pa.field("model_family", pa.string()),
    pa.field("domain", pa.string()),
    pa.field("generation_mode", pa.string()),
    pa.field("problem_id", pa.string()),
    pa.field("source", pa.string()),
    pa.field("dataset_split", pa.string()),
    pa.field("bucket", pa.string()),
    pa.field("generator_group", pa.string()),
])


def normalize_language(lang: Any) -> str:
    text = str(lang or "").strip().lower()
    return LANGUAGE_ALIASES.get(text, text or "unknown")


def normalize_code_hash(code: str) -> bytes:
    """12-byte SHA-256 digest of line-ending / trailing-whitespace normalized code."""
    normalized = "\n".join(line.rstrip() for line in code.replace("\r\n", "\n").replace("\r", "\n").strip().splitlines())
    return hashlib.sha256(normalized.encode("utf-8", errors="ignore")).digest()[:12]


def collapsed_code_hash(code: str) -> bytes:
    """12-byte SHA-256 digest of whitespace-collapsed code for cross-source exclusion."""
    collapsed = re.sub(r"\s+", " ", code.strip())
    return hashlib.sha256(collapsed.encode("utf-8", errors="ignore")).digest()[:12]


def detect_column(columns: list[str], candidates: tuple[str, ...]) -> str | None:
    lower_map = {c.lower(): c for c in columns}
    for cand in candidates:
        if cand in lower_map:
            return lower_map[cand]
    # Substring fallback for names like "code_snippet" or "programming_language"
    for cand in candidates:
        for low, orig in lower_map.items():
            if cand in low:
                return orig
    return None


def extract_hf_class_names(schema: pa.Schema, label_col: str) -> list[str] | None:
    """Recover Hugging Face datasets ClassLabel names from Parquet schema metadata if present."""
    if not schema.metadata or b"huggingface" not in schema.metadata:
        return None
    try:
        meta = json.loads(schema.metadata[b"huggingface"].decode("utf-8"))
        features = meta.get("info", {}).get("features", {})
        feat = features.get(label_col)
        if isinstance(feat, dict) and feat.get("_type") == "ClassLabel":
            names = feat.get("names")
            if isinstance(names, list) and names:
                return [str(x) for x in names]
    except Exception:
        return None
    return None


def parse_label(raw_val: Any, class_names: list[str] | None, binary_mode: str) -> tuple[int | None, str]:
    """Return (binary_label or None if skipped, canonical raw_label string)."""
    if raw_val is None:
        return None, "UNKNOWN"

    if isinstance(raw_val, bool):
        raw_str = "MACHINE_GENERATED" if raw_val else "HUMAN_GENERATED"
    elif isinstance(raw_val, int):
        if class_names and 0 <= raw_val < len(class_names):
            raw_str = class_names[raw_val].strip().upper()
        else:
            raw_str = INT_TO_DROID_LABEL.get(raw_val, f"CLASS_{raw_val}")
    else:
        text = str(raw_val).strip()
        if text.isdigit():
            idx = int(text)
            if class_names and 0 <= idx < len(class_names):
                raw_str = class_names[idx].strip().upper()
            else:
                raw_str = INT_TO_DROID_LABEL.get(idx, f"CLASS_{idx}")
        else:
            raw_str = text.upper().replace("-", "_").replace(" ", "_")

    # Normalize common human / AI aliases
    if raw_str in ("HUMAN", "HUMAN_GENERATED", "HUMAN_WRITTEN", "0"):
        return 0, "HUMAN_GENERATED"

    if raw_str in ("MACHINE", "AI", "LLM", "MACHINE_GENERATED", "AI_GENERATED", "1"):
        return 1, "MACHINE_GENERATED"

    if "REFIN" in raw_str or "HYBRID" in raw_str or "CO_AUTHOR" in raw_str or "COLLAB" in raw_str:
        canon = "MACHINE_REFINED"
        return (1, canon) if binary_mode == "all-ai" else (None, canon)

    if "ADVERSAR" in raw_str or "HUMANIS" in raw_str or "HUMANIZ" in raw_str or "EVAD" in raw_str:
        canon = "MACHINE_GENERATED_ADVERSARIAL"
        return (1, canon) if binary_mode == "all-ai" else (None, canon)

    if "HUMAN" in raw_str and "MACHINE" not in raw_str and "AI" not in raw_str:
        return 0, raw_str

    if "MACHINE" in raw_str or "AI" in raw_str or "LLM" in raw_str or "GEN" in raw_str:
        return (1, raw_str) if binary_mode == "all-ai" else (None, raw_str)

    return None, raw_str


def infer_split_from_path(rel_path: str) -> str:
    low = rel_path.lower().replace("\\", "/")
    fname = Path(low).name
    for token in ("test", "eval"):
        if fname.startswith(f"{token}-") or fname.startswith(f"{token}_") or f"/{token}/" in low or f"/{token}." in low or f"_{token}." in low or f"-{token}." in low:
            return "test"
    for token in ("validation", "valid", "val", "dev"):
        if fname.startswith(f"{token}-") or fname.startswith(f"{token}_") or f"/{token}/" in low or f"/{token}." in low or f"_{token}." in low or f"-{token}." in low:
            return "val"
    if fname.startswith("train-") or fname.startswith("train_") or "/train/" in low or "/train." in low or "_train." in low or "-train." in low:
        return "train"
    return "unspecified"


def normalize_split_value(val: Any) -> str | None:
    if val is None:
        return None
    s = str(val).strip().lower()
    if s in ("train", "training"):
        return "train"
    if s in ("val", "valid", "validation", "dev"):
        return "val"
    if s in ("test", "testing", "eval"):
        return "test"
    return None


def _direct_download_parquet(dataset_repo: str, rel_path: str, dest: Path, max_retries: int = 4) -> None:
    """Direct resumable HTTP GET fallback when hf-mirror omits ETag/X-Linked-Etag headers."""
    endpoint = os.environ.get("HF_ENDPOINT", "https://huggingface.co").rstrip("/")
    encoded_rel = "/".join(urllib.parse.quote(part, safe="") for part in rel_path.split("/"))
    url = f"{endpoint}/datasets/{dataset_repo}/resolve/main/{encoded_rel}"
    token = os.environ.get("HF_TOKEN") or os.environ.get("HUGGING_FACE_HUB_TOKEN")

    dest.parent.mkdir(parents=True, exist_ok=True)
    part_path = dest.with_suffix(dest.suffix + ".part")

    for attempt in range(1, max_retries + 1):
        existing = part_path.stat().st_size if part_path.is_file() else 0
        headers = {"User-Agent": "codeeval-prepare-droidcollection/1.0"}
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
                                    f"  [download] {rel_path}: {mb:.1f}/{total / (1024 * 1024):.1f} MB "
                                    f"({pct:.1f}%, {speed:.1f} MB/s)",
                                    flush=True,
                                )
                            else:
                                print(f"  [download] {rel_path}: {mb:.1f} MB ({speed:.1f} MB/s)", flush=True)
                            last_log = now

            # Verify valid Parquet magic/footer before replacing destination
            pq.ParquetFile(part_path)
            part_path.replace(dest)
            print(f"  [ok] {rel_path} ({dest.stat().st_size / (1024 * 1024):.1f} MB)", flush=True)
            return
        except Exception as exc:
            if attempt >= max_retries:
                raise RuntimeError(f"Failed direct download of {url}: {exc}") from exc
            wait = min(30, 2 ** attempt)
            print(f"  [retry {attempt}/{max_retries}] {rel_path} failed ({exc}); waiting {wait}s...", flush=True)
            time.sleep(wait)


def download_droidcollection(dataset_repo: str, raw_dir: Path, dry_run: bool) -> list[Path]:
    try:
        from huggingface_hub import HfApi, hf_hub_download
    except ImportError as exc:
        raise RuntimeError(
            "Missing dependency `huggingface_hub`. Run `uv sync` in detector/finetune first."
        ) from exc

    api = HfApi()
    repo_files = sorted(
        f for f in api.list_repo_files(repo_id=dataset_repo, repo_type="dataset")
        if f.endswith(".parquet")
    )
    if not repo_files:
        raise RuntimeError(f"No .parquet files found in Hugging Face dataset repo {dataset_repo}.")

    print(f"[info] Dataset repo : {dataset_repo}")
    print(f"[info] Parquet files ({len(repo_files)}):")
    for rel in repo_files:
        print(f"  - {rel} (inferred split: {infer_split_from_path(rel)})")

    if dry_run:
        return []

    raw_dir.mkdir(parents=True, exist_ok=True)
    local_paths: list[Path] = []
    for idx, rel in enumerate(repo_files, start=1):
        dest = raw_dir / rel
        if dest.is_file() and dest.stat().st_size > 0:
            try:
                pq.ParquetFile(dest)
                print(f"[cache {idx}/{len(repo_files)}] Valid local file: {rel}", flush=True)
                local_paths.append(dest)
                continue
            except Exception:
                dest.unlink(missing_ok=True)

        print(f"[fetch {idx}/{len(repo_files)}] Downloading {rel}...", flush=True)
        try:
            hf_hub_download(
                repo_id=dataset_repo,
                repo_type="dataset",
                filename=rel,
                local_dir=str(raw_dir),
            )
            pq.ParquetFile(dest)
            print(f"  [ok] {rel} ({dest.stat().st_size / (1024 * 1024):.1f} MB)", flush=True)
        except Exception as exc:
            print(
                f"  [warn] huggingface_hub download failed for {rel} ({type(exc).__name__}: {exc}); "
                "falling back to direct resumable HTTP download...",
                flush=True,
            )
            _direct_download_parquet(dataset_repo, rel, dest)
        local_paths.append(dest)
    return sorted(local_paths)


def load_excluded_hashes(paths: list[Path]) -> tuple[set[bytes], set[bytes]]:
    norm_set: set[bytes] = set()
    coll_set: set[bytes] = set()
    for path in paths:
        if not path.is_file():
            raise FileNotFoundError(f"--exclude-jsonl file not found: {path}")
        if path.suffix.lower() == ".parquet":
            pf = pq.ParquetFile(path)
            code_col = detect_column(pf.schema_arrow.names, ("code", "content", "text", "source_code"))
            if not code_col:
                raise RuntimeError(f"No code column found in {path}")
            for batch in pf.iter_batches(batch_size=10000, columns=[code_col]):
                for code in batch.column(0).to_pylist():
                    if code:
                        s = str(code)
                        norm_set.add(normalize_code_hash(s))
                        coll_set.add(collapsed_code_hash(s))
        else:
            with path.open("r", encoding="utf-8") as fh:
                for line in fh:
                    line = line.strip()
                    if not line:
                        continue
                    row = json.loads(line)
                    code = row.get("code") or row.get("Code") or ""
                    if code:
                        s = str(code)
                        norm_set.add(normalize_code_hash(s))
                        coll_set.add(collapsed_code_hash(s))
    return norm_set, coll_set


def stratified_split_indices(
    records: list[tuple[int, int, str, int, str, str]],
    val_ratio: float,
    test_ratio: float,
    seed: int,
    need_test: bool,
) -> dict[tuple[int, int], str]:
    """Deterministically assign 'train' / 'val' / 'test' stratified by (language, raw_label)."""
    rng = random.Random(seed)
    groups: dict[tuple[str, str], list[tuple[int, int]]] = defaultdict(list)
    for file_idx, row_idx, _split, _label, raw_label, lang in records:
        groups[(lang, raw_label)].append((file_idx, row_idx))

    assignment: dict[tuple[int, int], str] = {}
    for _key, items in sorted(groups.items()):
        rng.shuffle(items)
        n = len(items)
        n_test = int(round(n * test_ratio)) if need_test else 0
        n_val = int(round(n * val_ratio))
        if need_test and n >= 20 and n_test == 0 and test_ratio > 0:
            n_test = 1
        if n >= 10 and n_val == 0 and val_ratio > 0:
            n_val = 1
        # Keep at least 1 item in train whenever possible
        if n_test + n_val >= n and n > 1:
            n_test = min(n_test, max(0, n - 2)) if need_test else 0
            n_val = min(n_val, max(0, n - 1 - n_test))
        for pos, key_id in enumerate(items):
            if pos < n_test:
                assignment[key_id] = "test"
            elif pos < n_test + n_val:
                assignment[key_id] = "val"
            else:
                assignment[key_id] = "train"
    return assignment


def balance_split_indices(
    kept_for_split: list[tuple[int, int, int, str, str]],
    seed: int,
) -> set[tuple[int, int]]:
    """Undersample majority class stratified by (language, raw_label) to match minority count."""
    rng = random.Random(seed)
    humans = [r for r in kept_for_split if r[2] == 0]
    ais = [r for r in kept_for_split if r[2] == 1]
    target = min(len(humans), len(ais))
    if target == 0:
        return {(r[0], r[1]) for r in kept_for_split}

    def subsample(items: list[tuple[int, int, int, str, str]], k: int) -> list[tuple[int, int]]:
        if len(items) <= k:
            return [(r[0], r[1]) for r in items]
        by_stratum: dict[tuple[str, str], list[tuple[int, int]]] = defaultdict(list)
        for f_idx, r_idx, _lbl, raw_lbl, lang in items:
            by_stratum[(lang, raw_lbl)].append((f_idx, r_idx))
        selected: list[tuple[int, int]] = []
        total = len(items)
        remainders: list[tuple[float, tuple[str, str], list[tuple[int, int]]]] = []
        for stratum, members in sorted(by_stratum.items()):
            rng.shuffle(members)
            exact = k * len(members) / total
            take = min(len(members), int(exact))
            selected.extend(members[:take])
            if take < len(members):
                remainders.append((exact - take, stratum, members[take:]))
        remainders.sort(key=lambda x: x[0], reverse=True)
        leftover_pool: list[tuple[int, int]] = []
        for _frac, _stratum, rest in remainders:
            leftover_pool.extend(rest)
        need = k - len(selected)
        if need > 0:
            selected.extend(leftover_pool[:need])
        return selected

    return set(subsample(humans, target)) | set(subsample(ais, target))


def render_summary_markdown(summary: dict[str, Any]) -> str:
    lines = [
        "# DroidCollection 二分类数据集准备报告",
        "",
        f"- 生成时间：`{summary['created_at']}`",
        f"- 数据来源：`{summary['dataset_repo']}`",
        f"- 二分类模式：`{summary['binary_mode']}`（`0 = HUMAN_GENERATED`，`1 = AI`）",
        f"- 语言过滤：`{summary['languages']}`",
        f"- 原始扫描总行数：`{summary['scanned_rows']:,}`，过滤/跳过：`{summary['skipped_rows']:,}`，跨源排除：`{summary['excluded_external_rows']:,}`，去重剔除：`{summary['dedup_dropped_rows']:,}`",
        f"- 最终保留样本数：`{summary['total_kept_rows']:,}`",
        "",
        "## 一、Split 分布",
        "",
        "| Split | 总样本数 | Human (0) | AI (1) | AI 占比 | 推荐 Human 类别权重 |",
        "| --- | ---: | ---: | ---: | ---: | ---: |",
    ]
    for split_name in ("train", "val", "test"):
        st = summary["splits"].get(split_name, {})
        total = st.get("total", 0)
        h = st.get("human", 0)
        a = st.get("ai", 0)
        ai_pct = f"{(100.0 * a / total):.2f}%" if total else "-"
        rec_w = f"{(a / h):.3f}" if h > 0 else "-"
        lines.append(f"| `{split_name}` | {total:,} | {h:,} | {a:,} | {ai_pct} | {rec_w} |")
    lines.append("")

    lines.append("## 二、原始类别（`raw_label`）分布")
    lines.append("")
    lines.append("| 原始类别 | 映射标签 | train | val | test | 合计 |")
    lines.append("| --- | ---: | ---: | ---: | ---: | ---: |")
    all_raw = sorted(
        {k for s in summary["splits"].values() for k in s.get("by_raw_label", {}).keys()}
    )
    for rl in all_raw:
        tr = summary["splits"].get("train", {}).get("by_raw_label", {}).get(rl, 0)
        va = summary["splits"].get("val", {}).get("by_raw_label", {}).get(rl, 0)
        te = summary["splits"].get("test", {}).get("by_raw_label", {}).get(rl, 0)
        mapped = 0 if rl == "HUMAN_GENERATED" else 1
        lines.append(f"| `{rl}` | {mapped} | {tr:,} | {va:,} | {te:,} | {tr + va + te:,} |")
    lines.append("")

    lines.append("## 三、编程语言分布")
    lines.append("")
    lines.append("| 语言 | train | val | test | 合计 |")
    lines.append("| --- | ---: | ---: | ---: | ---: |")
    all_langs = sorted(
        {k for s in summary["splits"].values() for k in s.get("by_language", {}).keys()}
    )
    for lang in all_langs:
        tr = summary["splits"].get("train", {}).get("by_language", {}).get(lang, 0)
        va = summary["splits"].get("val", {}).get("by_language", {}).get(lang, 0)
        te = summary["splits"].get("test", {}).get("by_language", {}).get(lang, 0)
        lines.append(f"| `{lang}` | {tr:,} | {va:,} | {te:,} | {tr + va + te:,} |")
    lines.append("")
    return "\n".join(lines) + "\n"


def build_arg_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        description="Download and prepare project-droid/DroidCollection into binary Parquet splits."
    )
    parser.add_argument(
        "--dataset",
        default=DEFAULT_DATASET_REPO,
        help=f"Hugging Face dataset repo ID (default: {DEFAULT_DATASET_REPO}).",
    )
    parser.add_argument(
        "--raw-dir",
        type=Path,
        default=DEFAULT_RAW_DIR,
        help=f"Directory to download/cache raw Parquet files (default: {DEFAULT_RAW_DIR}).",
    )
    parser.add_argument(
        "--local-parquet-dir",
        type=Path,
        default=None,
        help="Use already-downloaded Parquet files from this directory instead of downloading.",
    )
    parser.add_argument(
        "--output-dir",
        type=Path,
        default=DEFAULT_OUTPUT_DIR,
        help=f"Output directory for train/val/test.parquet and summaries (default: {DEFAULT_OUTPUT_DIR}).",
    )
    parser.add_argument(
        "--binary-mode",
        choices=("all-ai", "strict"),
        default="all-ai",
        help="all-ai: merge MACHINE_GENERATED/REFINED/ADVERSARIAL into label=1; strict: only HUMAN vs MACHINE_GENERATED (default: all-ai).",
    )
    parser.add_argument(
        "--languages",
        default="all",
        help="Comma-separated languages to keep, or 'all' for every language in DroidCollection (default: all).",
    )
    parser.add_argument(
        "--val-ratio",
        type=float,
        default=0.05,
        help="Validation fraction carved from train if dataset has no native validation split (default: 0.05).",
    )
    parser.add_argument(
        "--test-ratio",
        type=float,
        default=0.05,
        help="Test fraction carved from train if dataset has no native test split (default: 0.05).",
    )
    parser.add_argument(
        "--balance-train",
        action="store_true",
        default=False,
        help="Optionally undersample majority class in train split to 1:1. Default False keeps ALL DroidCollection rows (use --auto-class-weight in training).",
    )
    parser.add_argument(
        "--no-dedup",
        action="store_true",
        default=False,
        help="Disable exact normalized-code deduplication (cross-split leakage removal still runs).",
    )
    parser.add_argument(
        "--exclude-jsonl",
        type=Path,
        action="append",
        default=[],
        help="Optional external JSONL/Parquet file(s) whose code samples must be excluded to prevent leakage (repeatable).",
    )
    parser.add_argument(
        "--min-code-chars",
        type=int,
        default=10,
        help="Skip empty or trivially tiny snippets shorter than this many stripped chars (default: 10).",
    )
    parser.add_argument(
        "--max-code-bytes",
        type=int,
        default=100000,
        help="Skip snippets larger than CodeEval's 100 KB cap (default: 100000).",
    )
    parser.add_argument(
        "--test-jsonl-samples",
        type=int,
        default=4000,
        help="Also export a stratified JSONL sample of test split for quick eval_baseline.py runs; 0 to disable (default: 4000).",
    )
    parser.add_argument("--seed", type=int, default=42, help="Random seed (default: 42).")
    parser.add_argument(
        "--dry-run",
        action="store_true",
        default=False,
        help="Inspect remote/local Parquet files without downloading or writing output.",
    )
    return parser


def main() -> int:
    args = build_arg_parser().parse_args()

    if args.local_parquet_dir is not None:
        if not args.local_parquet_dir.is_dir():
            raise FileNotFoundError(f"--local-parquet-dir not found: {args.local_parquet_dir}")
        parquet_files = sorted(args.local_parquet_dir.rglob("*.parquet"))
        if not parquet_files:
            raise RuntimeError(f"No .parquet files found under {args.local_parquet_dir}")
        print(f"[info] Using {len(parquet_files)} local Parquet file(s) from {args.local_parquet_dir}")
        if args.dry_run:
            for p in parquet_files:
                pf = pq.ParquetFile(p)
                print(f"  - {p.relative_to(args.local_parquet_dir)}: rows={pf.metadata.num_rows:,}, cols={pf.schema_arrow.names}")
            return 0
    else:
        parquet_files = download_droidcollection(args.dataset, args.raw_dir, args.dry_run)
        if args.dry_run:
            print("[dry-run] Listed remote Parquet files; nothing downloaded.")
            return 0

    lang_filter: set[str] | None = None
    if args.languages.strip().lower() != "all":
        lang_filter = {normalize_language(x) for x in args.languages.split(",") if x.strip()}

    ext_norm_hashes: set[bytes] = set()
    ext_coll_hashes: set[bytes] = set()
    if args.exclude_jsonl:
        ext_norm_hashes, ext_coll_hashes = load_excluded_hashes(args.exclude_jsonl)
        print(f"[info] Loaded {len(ext_norm_hashes):,} external exclusion hashes from {len(args.exclude_jsonl)} file(s).")

    # Inspect schema of first file to report columns
    first_pf = pq.ParquetFile(parquet_files[0])
    first_cols = first_pf.schema_arrow.names
    print(f"[info] Detected Parquet columns: {first_cols}")

    # Pass 1: Lightweight metadata + hash scan across all parquet files
    # Keeps only compact tuples in RAM (<200MB for 1M rows).
    scanned_rows = 0
    skipped_rows = 0
    excluded_external_rows = 0
    dedup_dropped_rows = 0

    # Priority order for split conflict resolution: test > val > train > unspecified
    split_priority = {"test": 3, "val": 2, "train": 1, "unspecified": 0}
    # Map hash -> best (priority, file_idx, row_idx) when deduping
    seen_hash_owner: dict[bytes, tuple[int, int, int]] = {}
    # Store candidate rows as compact tuples:
    # (file_idx, row_idx, raw_split, label, raw_label, lang, norm_hash)
    candidates: list[tuple[int, int, str, int, str, str, bytes]] = []
    file_col_maps: list[tuple[dict[str, str | None], list[str] | None]] = []

    for f_idx, pfile in enumerate(parquet_files):
        pf = pq.ParquetFile(pfile)
        schema = pf.schema_arrow
        cols = schema.names
        col_map = {
            "code": detect_column(cols, ("code", "content", "text", "source_code", "snippet")),
            "label": detect_column(cols, ("label", "class", "category", "target", "is_ai")),
            "language": detect_column(cols, ("language", "lang", "programming_language")),
            "generator": detect_column(cols, ("generator", "model", "model_name", "llm")),
            "model_family": detect_column(cols, ("model_family", "family", "generator_family")),
            "domain": detect_column(cols, ("domain", "source", "dataset", "subset")),
            "generation_mode": detect_column(cols, ("generation_mode", "mode", "refinement_type")),
            "problem_id": detect_column(cols, ("problem_id", "task_id", "id")),
            "split": detect_column(cols, ("split", "dataset_split")),
        }
        if not col_map["code"] or not col_map["label"]:
            raise RuntimeError(
                f"Required columns (code/label) not found in {pfile}. Available columns: {cols}"
            )
        class_names = extract_hf_class_names(schema, col_map["label"])
        file_col_maps.append((col_map, class_names))

        rel_str = str(pfile.relative_to(args.local_parquet_dir or args.raw_dir))
        inferred_split = infer_split_from_path(rel_str)

        read_cols = [c for c in (col_map["code"], col_map["label"], col_map["language"], col_map["split"]) if c]
        row_cursor = 0
        for batch in pf.iter_batches(batch_size=16384, columns=read_cols):
            code_arr = batch.column(col_map["code"]).to_pylist()
            label_arr = batch.column(col_map["label"]).to_pylist()
            lang_arr = batch.column(col_map["language"]).to_pylist() if col_map["language"] else [None] * len(code_arr)
            split_arr = batch.column(col_map["split"]).to_pylist() if col_map["split"] else [None] * len(code_arr)

            for i in range(len(code_arr)):
                local_row_idx = row_cursor + i
                scanned_rows += 1
                raw_code = code_arr[i]
                if not isinstance(raw_code, str):
                    skipped_rows += 1
                    continue
                stripped = raw_code.strip()
                if len(stripped) < args.min_code_chars or len(raw_code.encode("utf-8")) > args.max_code_bytes:
                    skipped_rows += 1
                    continue

                bin_label, raw_label = parse_label(label_arr[i], class_names, args.binary_mode)
                if bin_label is None:
                    skipped_rows += 1
                    continue

                lang = normalize_language(lang_arr[i])
                if lang_filter is not None and lang not in lang_filter:
                    skipped_rows += 1
                    continue

                norm_h = normalize_code_hash(raw_code)
                if ext_norm_hashes:
                    if norm_h in ext_norm_hashes or collapsed_code_hash(raw_code) in ext_coll_hashes:
                        excluded_external_rows += 1
                        continue

                row_split = normalize_split_value(split_arr[i]) or inferred_split
                prio = split_priority[row_split]
                if not args.no_dedup:
                    prev = seen_hash_owner.get(norm_h)
                    if prev is not None:
                        if prio > prev[0]:
                            seen_hash_owner[norm_h] = (prio, f_idx, local_row_idx)
                        dedup_dropped_rows += 1
                        if prio <= prev[0]:
                            continue
                    else:
                        seen_hash_owner[norm_h] = (prio, f_idx, local_row_idx)

                candidates.append((f_idx, local_row_idx, row_split, bin_label, raw_label, lang, norm_h))
            row_cursor += len(code_arr)

        print(
            f"[scan] {rel_str}: scanned={scanned_rows:,}, kept_so_far={len(candidates):,}, skipped={skipped_rows:,}",
            flush=True,
        )

    # Finalize deduplication (drop earlier lower-priority duplicates replaced by val/test)
    if not args.no_dedup:
        filtered_candidates: list[tuple[int, int, str, int, str, str, bytes]] = []
        for item in candidates:
            f_idx, r_idx, _sp, _lbl, _rl, _lang, norm_h = item
            owner = seen_hash_owner.get(norm_h)
            if owner is not None and owner[1] == f_idx and owner[2] == r_idx:
                filtered_candidates.append(item)
        candidates = filtered_candidates
    seen_hash_owner.clear()

    if not candidates:
        raise RuntimeError("No valid samples remained after filtering.")

    # Resolve splits (preserve native splits if present; carve val/test if missing)
    native_counts = Counter(item[2] for item in candidates)
    print(f"[info] Native split counts after scan: {dict(native_counts)}")

    final_split_map: dict[tuple[int, int], str] = {}
    has_native_test = native_counts["test"] > 0
    has_native_val = native_counts["val"] > 0

    if has_native_test and has_native_val:
        for f_idx, r_idx, sp, *_rest in candidates:
            final_split_map[(f_idx, r_idx)] = "train" if sp == "unspecified" else sp
    else:
        pool_to_split: list[tuple[int, int, str, int, str, str]] = []
        for f_idx, r_idx, sp, lbl, rl, lang, _h in candidates:
            if sp == "test":
                final_split_map[(f_idx, r_idx)] = "test"
            elif sp == "val":
                final_split_map[(f_idx, r_idx)] = "val"
            else:
                pool_to_split.append((f_idx, r_idx, sp, lbl, rl, lang))
        carved = stratified_split_indices(
            pool_to_split,
            val_ratio=0.0 if has_native_val else args.val_ratio,
            test_ratio=0.0 if has_native_test else args.test_ratio,
            seed=args.seed,
            need_test=(not has_native_test),
        )
        final_split_map.update(carved)

    # Guarantee zero code-hash leakage from val/test into train even when --no-dedup is used
    eval_hashes = {
        h for f_idx, r_idx, _sp, _lbl, _rl, _lang, h in candidates
        if final_split_map.get((f_idx, r_idx)) in ("val", "test")
    }
    leakage_dropped = 0
    if args.no_dedup and eval_hashes:
        for f_idx, r_idx, _sp, _lbl, _rl, _lang, h in candidates:
            if final_split_map.get((f_idx, r_idx)) == "train" and h in eval_hashes:
                final_split_map.pop((f_idx, r_idx), None)
                leakage_dropped += 1
        if leakage_dropped:
            print(f"[info] Removed {leakage_dropped:,} train duplicates overlapping val/test.")

    # Optional 1:1 balancing on train split
    if args.balance_train:
        train_items = [
            (f_idx, r_idx, lbl, rl, lang)
            for f_idx, r_idx, _sp, lbl, rl, lang, _h in candidates
            if final_split_map.get((f_idx, r_idx)) == "train"
        ]
        keep_train_keys = balance_split_indices(train_items, seed=args.seed)
        removed_balance = 0
        for f_idx, r_idx, _lbl, _rl, _lang in train_items:
            if (f_idx, r_idx) not in keep_train_keys:
                final_split_map.pop((f_idx, r_idx), None)
                removed_balance += 1
        print(f"[info] Balanced train split to 1:1 (removed {removed_balance:,} majority-class train rows).")

    # Free hash list before Pass 2
    candidates.clear()

    # Pass 2: Stream Parquet files again and write train/val/test.parquet in batches
    args.output_dir.mkdir(parents=True, exist_ok=True)
    writers: dict[str, pq.ParquetWriter] = {
        sp: pq.ParquetWriter(args.output_dir / f"{sp}.parquet", OUT_SCHEMA, compression="zstd")
        for sp in ("train", "val", "test")
    }
    buffers: dict[str, dict[str, list[Any]]] = {
        sp: {field.name: [] for field in OUT_SCHEMA} for sp in ("train", "val", "test")
    }

    split_stats: dict[str, dict[str, Any]] = {
        sp: {
            "total": 0,
            "human": 0,
            "ai": 0,
            "by_raw_label": Counter(),
            "by_language": Counter(),
            "by_domain": Counter(),
            "by_model_family": Counter(),
        }
        for sp in ("train", "val", "test")
    }

    def flush_buffer(sp: str) -> None:
        buf = buffers[sp]
        if not buf["sample_id"]:
            return
        table = pa.Table.from_pydict(buf, schema=OUT_SCHEMA)
        writers[sp].write_table(table)
        for lst in buf.values():
            lst.clear()

    counters = {"train": 0, "val": 0, "test": 0}
    try:
        for f_idx, pfile in enumerate(parquet_files):
            pf = pq.ParquetFile(pfile)
            col_map, class_names = file_col_maps[f_idx]
            read_cols = sorted({c for c in col_map.values() if c is not None})
            row_cursor = 0

            for batch in pf.iter_batches(batch_size=16384, columns=read_cols):
                n_rows = batch.num_rows
                # Quick skip if no row in this batch is selected
                selected_offsets = [
                    i for i in range(n_rows) if (f_idx, row_cursor + i) in final_split_map
                ]
                if not selected_offsets:
                    row_cursor += n_rows
                    continue

                cols_py = {name: batch.column(name).to_pylist() for name in read_cols}
                for i in selected_offsets:
                    target_split = final_split_map[(f_idx, row_cursor + i)]
                    code = str(cols_py[col_map["code"]][i])
                    bin_label, raw_label = parse_label(
                        cols_py[col_map["label"]][i], class_names, args.binary_mode
                    )
                    if bin_label is None:
                        continue
                    lang = normalize_language(cols_py[col_map["language"]][i] if col_map["language"] else None)
                    gen_raw = cols_py[col_map["generator"]][i] if col_map["generator"] else None
                    fam_raw = cols_py[col_map["model_family"]][i] if col_map["model_family"] else None
                    dom_raw = cols_py[col_map["domain"]][i] if col_map["domain"] else None
                    mode_raw = cols_py[col_map["generation_mode"]][i] if col_map["generation_mode"] else None
                    pid_raw = cols_py[col_map["problem_id"]][i] if col_map["problem_id"] else None

                    generator = str(gen_raw).strip() if gen_raw not in (None, "") else ("human" if bin_label == 0 else "unknown")
                    model_family = str(fam_raw).strip() if fam_raw not in (None, "") else ("human" if bin_label == 0 else "unknown")
                    domain = str(dom_raw).strip() if dom_raw not in (None, "") else "unknown"
                    gen_mode = str(mode_raw).strip() if mode_raw not in (None, "") else raw_label.lower()
                    problem_id = str(pid_raw).strip() if pid_raw not in (None, "") else ""

                    counters[target_split] += 1
                    sid = f"DC-{target_split[:2].upper()}-{counters[target_split]:07d}"

                    buf = buffers[target_split]
                    buf["sample_id"].append(sid)
                    buf["code"].append(code)
                    buf["label"].append(int(bin_label))
                    buf["raw_label"].append(raw_label)
                    buf["language"].append(lang)
                    buf["generator"].append(generator)
                    buf["model_family"].append(model_family)
                    buf["domain"].append(domain)
                    buf["generation_mode"].append(gen_mode)
                    buf["problem_id"].append(problem_id)
                    buf["source"].append("droidcollection")
                    buf["dataset_split"].append(target_split)
                    buf["bucket"].append(raw_label.lower())
                    buf["generator_group"].append("human" if bin_label == 0 else raw_label.lower())

                    st = split_stats[target_split]
                    st["total"] += 1
                    if bin_label == 0:
                        st["human"] += 1
                    else:
                        st["ai"] += 1
                    st["by_raw_label"][raw_label] += 1
                    st["by_language"][lang] += 1
                    st["by_domain"][domain] += 1
                    st["by_model_family"][model_family] += 1

                    if len(buf["sample_id"]) >= 20000:
                        flush_buffer(target_split)

                row_cursor += n_rows
            print(f"[write] Finished {pfile.name} (train={counters['train']:,}, val={counters['val']:,}, test={counters['test']:,})", flush=True)

        for sp in ("train", "val", "test"):
            flush_buffer(sp)
    finally:
        for writer in writers.values():
            writer.close()

    # Optional stratified JSONL sample from test.parquet for quick eval_baseline.py runs
    test_jsonl_path: Path | None = None
    if args.test_jsonl_samples > 0 and counters["test"] > 0:
        test_jsonl_path = args.output_dir / "test_eval_sample.jsonl"
        test_table = pq.read_table(args.output_dir / "test.parquet")
        n_test = test_table.num_rows
        indices = list(range(n_test))
        if n_test > args.test_jsonl_samples:
            rng = random.Random(args.seed)
            # Stratify by (language, raw_label)
            langs = test_table.column("language").to_pylist()
            rlabels = test_table.column("raw_label").to_pylist()
            strata: dict[tuple[str, str], list[int]] = defaultdict(list)
            for idx in range(n_test):
                strata[(langs[idx], rlabels[idx])].append(idx)
            chosen: list[int] = []
            leftovers: list[int] = []
            for _k, idxs in sorted(strata.items()):
                rng.shuffle(idxs)
                take = min(len(idxs), max(1, int(args.test_jsonl_samples * len(idxs) / n_test)))
                chosen.extend(idxs[:take])
                leftovers.extend(idxs[take:])
            rng.shuffle(leftovers)
            if len(chosen) > args.test_jsonl_samples:
                rng.shuffle(chosen)
                chosen = chosen[: args.test_jsonl_samples]
            elif len(chosen) < args.test_jsonl_samples:
                chosen.extend(leftovers[: args.test_jsonl_samples - len(chosen)])
            indices = sorted(chosen)

        sub = test_table.take(indices)
        cols = sub.column_names
        py_cols = {c: sub.column(c).to_pylist() for c in cols}
        with test_jsonl_path.open("w", encoding="utf-8") as fh:
            for i in range(sub.num_rows):
                rec = {c: py_cols[c][i] for c in cols}
                fh.write(json.dumps(rec, ensure_ascii=False) + "\n")
        print(f"[info] Exported stratified test JSONL sample ({sub.num_rows:,} rows): {test_jsonl_path}")

    summary = {
        "created_at": datetime.now(timezone.utc).isoformat(),
        "dataset_repo": args.dataset,
        "binary_mode": args.binary_mode,
        "languages": args.languages,
        "balance_train": args.balance_train,
        "scanned_rows": scanned_rows,
        "skipped_rows": skipped_rows,
        "excluded_external_rows": excluded_external_rows,
        "dedup_dropped_rows": dedup_dropped_rows + leakage_dropped,
        "total_kept_rows": sum(counters.values()),
        "splits": {
            sp: {
                "total": st["total"],
                "human": st["human"],
                "ai": st["ai"],
                "by_raw_label": dict(st["by_raw_label"].most_common()),
                "by_language": dict(st["by_language"].most_common()),
                "by_domain": dict(st["by_domain"].most_common(25)),
                "by_model_family": dict(st["by_model_family"].most_common(30)),
            }
            for sp, st in split_stats.items()
        },
        "files": {
            "train": str(args.output_dir / "train.parquet"),
            "val": str(args.output_dir / "val.parquet"),
            "test": str(args.output_dir / "test.parquet"),
            "test_eval_sample_jsonl": str(test_jsonl_path) if test_jsonl_path else None,
        },
    }

    summary_json = args.output_dir / "dataset_summary.json"
    summary_md = args.output_dir / "dataset_summary.md"
    summary_json.write_text(json.dumps(summary, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    md_text = render_summary_markdown(summary)
    summary_md.write_text(md_text, encoding="utf-8")

    print("\n" + md_text)
    print(f"Saved summary JSON: {summary_json}")
    print(f"Saved summary MD  : {summary_md}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
