#!/usr/bin/env python3
"""Download and prepare external OOD AI-code detection benchmarks into CodeEval JSONL format.

Supports two public Hugging Face benchmarks for fair cross-dataset / unseen-LLM evaluation
against CodeEval's `ModernBERT-large` binary detector and external baseline classifiers:

  1. `codemirage` (`HanxiGuo/CodeMirage`, test.csv, ~211 MB)
     - 10 programming languages (filterable to CodeEval's `cpp,python,java,go` or `all`)
     - 10 modern production LLMs (claude-3.5-haiku, deepseek-r1, deepseek-v3, gemini-2.0-*,
       gpt-4o-mini, llama3.3-70b, o3-mini, qwen2.5-coder) + Human baseline
     - Includes both `Normal` and `Paraphrased` AI variants

  2. `aigcodeset` (`basakdemirok/AIGCodeSet`)
     - Python competitive-programming solutions (CodeNet Human vs CODESTRAL / GEMINI / LLAMA)
     - Includes fresh generation (`generate`) and bug-fixing/refinement variants

  3. `system_seed` (local `server/internal/store/fixtures/recorded_seed.json`, zero download)
     - CodeEval's 313 real graded submissions across 6 courses (CodeContests, Codeforces,
       洛谷, 牛客, and DroidCollection) with verified Human / AI-Gen / AI-Refine labels.

Key guarantees:
  - Respects `HF_ENDPOINT` (e.g. `https://hf-mirror.com`) and `HF_TOKEN`, with resumable
    direct HTTP GET downloads so Windows / mirror environments never fail on missing ETags.
  - Exact normalized-code deduplication and optional cross-dataset leakage removal against
    `DroidCollection` training files (`--exclude-parquet` / `--exclude-jsonl`).
  - Deterministic stratified sampling (balanced 50% Human / 50% AI across languages and
    generators/variants) and automatic summary report generation (`dataset_summary.{json,md}`).
"""

from __future__ import annotations

import argparse
from collections import Counter, defaultdict
import csv
from datetime import datetime, timezone
import hashlib
import json
import os
from pathlib import Path
import random
import re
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

# Raise CSV field limit safely for large source files (compatible with Windows C long limits).
_MAX_CSV_FIELD = sys.maxsize
while True:
    try:
        csv.field_size_limit(_MAX_CSV_FIELD)
        break
    except OverflowError:
        _MAX_CSV_FIELD = _MAX_CSV_FIELD // 10

SCRIPT_DIR = Path(__file__).resolve().parent
REPO_ROOT = SCRIPT_DIR.parents[1]
DEFAULT_RAW_ROOT = SCRIPT_DIR / "data" / "external_raw"
DEFAULT_OUT_ROOT = SCRIPT_DIR / "data" / "external_benchmarks"
DEFAULT_SYSTEM_SEED_PATH = REPO_ROOT / "server" / "internal" / "store" / "fixtures" / "recorded_seed.json"

CODEMIRAGE_REPO = "HanxiGuo/CodeMirage"
AIGCODESET_REPO = "basakdemirok/AIGCodeSet"

LANGUAGE_ALIASES = {
    "c++": "cpp",
    "cxx": "cpp",
    "cc": "cpp",
    "cpp": "cpp",
    "c": "c",
    "py": "python",
    "python": "python",
    "python3": "python",
    "python 3": "python",
    "java": "java",
    "go": "go",
    "golang": "go",
    "js": "javascript",
    "javascript": "javascript",
    "c#": "csharp",
    "csharp": "csharp",
    "cs": "csharp",
    "rb": "ruby",
    "ruby": "ruby",
    "rs": "rust",
    "rust": "rust",
    "php": "php",
    "html": "html",
}

# Model families already covered in our training corpus (used only for Seen vs Unseen reporting).
SEEN_MODEL_PREFIXES = (
    "gpt-4o",
    "qwen2.5",
    "llama3.1",
    "llama-3.1",
    "llama3.2",
    "llama-3.2",
    "llama3.3",
    "llama-3.3",
    "codellama",
    "starcoder",
    "phi-",
    "yi-coder",
    "granite-",
    "codegemma",
    "mistral-small",
    "deepseek-coder",
)


def normalize_language(lang: Any) -> str:
    text = str(lang or "").strip().lower()
    return LANGUAGE_ALIASES.get(text, text or "unknown")


def normalize_code_hash(code: str) -> bytes:
    """12-byte SHA-256 of line-ending & trailing-whitespace normalized code."""
    normalized = "\n".join(
        line.rstrip() for line in code.replace("\r\n", "\n").replace("\r", "\n").strip().splitlines()
    )
    return hashlib.sha256(normalized.encode("utf-8", errors="ignore")).digest()[:12]


def collapsed_code_hash(code: str) -> bytes:
    """12-byte SHA-256 of whitespace-collapsed code for cross-source leakage filtering."""
    collapsed = re.sub(r"\s+", " ", code.strip())
    return hashlib.sha256(collapsed.encode("utf-8", errors="ignore")).digest()[:12]


def classify_generator_group(generator: str, label: int) -> str:
    if label == 0:
        return "human"
    gen = (generator or "").strip().lower()
    if not gen or gen == "human":
        return "ai_unknown"
    for prefix in SEEN_MODEL_PREFIXES:
        if gen.startswith(prefix) or prefix in gen:
            return "seen_model_family"
    return "unseen_llm"


def infer_model_family(generator: str, label: int) -> str:
    if label == 0:
        return "human"
    gen = (generator or "").strip().lower()
    for fam, needles in (
        ("deepseek-r1", ("deepseek-r1",)),
        ("deepseek-v3", ("deepseek-v3",)),
        ("deepseek", ("deepseek",)),
        ("claude", ("claude", "anthropic")),
        ("gemini", ("gemini", "gemma")),
        ("openai-o3", ("o3", "o1")),
        ("gpt-4o", ("gpt-4o",)),
        ("openai", ("gpt-", "openai")),
        ("qwen", ("qwen",)),
        ("llama", ("llama",)),
        ("mistral", ("mistral", "codestral")),
    ):
        if any(n in gen for n in needles):
            return fam
    return gen.split("/")[0].split("-")[0] if gen else "unknown"


def _direct_download_dataset_file(
    repo_id: str,
    rel_path: str,
    dest: Path,
    revision: str = "main",
    max_retries: int = 4,
) -> Path:
    """Resumable HTTP GET downloader for Hugging Face datasets (works reliably with hf-mirror.com)."""
    if dest.is_file() and dest.stat().st_size > 0:
        print(f"[cache] Reusing {dest} ({dest.stat().st_size / (1024 * 1024):.1f} MB)", flush=True)
        return dest

    endpoint = (os.environ.get("HF_ENDPOINT") or "https://huggingface.co").strip().rstrip("/")
    token = (os.environ.get("HF_TOKEN") or os.environ.get("HUGGING_FACE_HUB_TOKEN") or "").strip()
    encoded = "/".join(urllib.parse.quote(part, safe="") for part in rel_path.split("/"))
    url = f"{endpoint}/datasets/{repo_id}/resolve/{urllib.parse.quote(revision, safe='')}/{encoded}"

    dest.parent.mkdir(parents=True, exist_ok=True)
    part_path = dest.with_suffix(dest.suffix + ".part")

    for attempt in range(1, max_retries + 1):
        existing = part_path.stat().st_size if part_path.is_file() else 0
        headers = {"User-Agent": "codeeval-benchmark-prep/1.0"}
        if token:
            headers["Authorization"] = f"Bearer {token}"
        if existing > 0:
            headers["Range"] = f"bytes={existing}-"
        req = urllib.request.Request(url, headers=headers, method="GET")
        try:
            print(f"[download] {url} -> {dest}", flush=True)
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
                                    f"  [progress] {rel_path}: {mb:.1f}/{total / (1024 * 1024):.1f} MB "
                                    f"({pct:.1f}%, {speed:.1f} MB/s)",
                                    flush=True,
                                )
                            else:
                                print(f"  [progress] {rel_path}: {mb:.1f} MB ({speed:.1f} MB/s)", flush=True)
                            last_log = now
            part_path.replace(dest)
            print(f"  [ok] {dest.name} ({dest.stat().st_size / (1024 * 1024):.2f} MB)", flush=True)
            return dest
        except Exception as exc:
            if attempt >= max_retries:
                raise RuntimeError(f"Failed to download {url}: {exc}") from exc
            wait = min(30, 2 ** attempt)
            print(f"  [retry {attempt}/{max_retries}] {rel_path} failed ({exc}); waiting {wait}s...", flush=True)
            time.sleep(wait)
    return dest


def load_exclusion_hashes(jsonl_paths: list[Path], parquet_paths: list[Path]) -> tuple[set[bytes], set[bytes]]:
    """Collect normalized & collapsed hashes from training sets to guarantee zero leakage."""
    norm_set: set[bytes] = set()
    coll_set: set[bytes] = set()

    for path in jsonl_paths:
        if not path.is_file():
            raise FileNotFoundError(f"Exclude JSONL file not found: {path}")
        count = 0
        with path.open("r", encoding="utf-8") as fh:
            for line in fh:
                line = line.strip()
                if not line:
                    continue
                obj = json.loads(line)
                code = str(obj.get("code") or "")
                if code.strip():
                    norm_set.add(normalize_code_hash(code))
                    coll_set.add(collapsed_code_hash(code))
                    count += 1
        print(f"[exclude] Loaded {count:,} codes from {path}", flush=True)

    if parquet_paths:
        import pyarrow.parquet as pq

        for path in parquet_paths:
            if not path.is_file():
                raise FileNotFoundError(f"Exclude Parquet file not found: {path}")
            pf = pq.ParquetFile(path)
            code_col = None
            for col in pf.schema_arrow.names:
                if col.lower() == "code":
                    code_col = col
                    break
            if not code_col:
                raise RuntimeError(f"Parquet file {path} has no `code` column.")
            count = 0
            for rg_idx in range(pf.num_row_groups):
                tbl = pf.read_row_group(rg_idx, columns=[code_col])
                for val in tbl.column(code_col).to_pylist():
                    if isinstance(val, str) and val.strip():
                        norm_set.add(normalize_code_hash(val))
                        coll_set.add(collapsed_code_hash(val))
                        count += 1
            print(f"[exclude] Loaded {count:,} codes from {path}", flush=True)

    return norm_set, coll_set


def _detect_col(fieldnames: list[str], candidates: tuple[str, ...]) -> str | None:
    lower_map = {name.strip().lower(): name for name in fieldnames}
    for cand in candidates:
        if cand in lower_map:
            return lower_map[cand]
    return None


def read_codemirage_rows(
    csv_path: Path,
    lang_filter: set[str],
    min_chars: int,
    max_chars: int,
    variants: set[str],
) -> tuple[list[dict[str, Any]], Counter]:
    rows: list[dict[str, Any]] = []
    drop_counts: Counter = Counter()

    with csv_path.open("r", encoding="utf-8", errors="replace", newline="") as fh:
        reader = csv.DictReader(fh)
        if not reader.fieldnames:
            raise RuntimeError(f"Empty CSV or missing header: {csv_path}")
        code_col = _detect_col(reader.fieldnames, ("code", "source_code", "content", "snippet"))
        lang_col = _detect_col(reader.fieldnames, ("language", "lang", "programming_language"))
        src_col = _detect_col(reader.fieldnames, ("source", "generator", "model", "author", "origin"))
        var_col = _detect_col(reader.fieldnames, ("variant", "type", "style", "mode"))
        if not code_col or not src_col:
            raise RuntimeError(
                f"Unexpected CodeMirage CSV schema in {csv_path}. Columns: {reader.fieldnames}"
            )

        for idx, rec in enumerate(reader, start=1):
            code = str(rec.get(code_col) or "")
            stripped = code.strip()
            if len(stripped) < min_chars:
                drop_counts["too_short"] += 1
                continue
            if max_chars > 0 and len(code) > max_chars:
                drop_counts["too_long"] += 1
                continue
            lang = normalize_language(rec.get(lang_col) if lang_col else "unknown")
            if lang_filter and lang not in lang_filter:
                drop_counts["filtered_language"] += 1
                continue

            raw_source = str(rec.get(src_col) or "").strip()
            raw_variant = str(rec.get(var_col) or "").strip() if var_col else ""
            is_human = raw_source.lower() in ("human", "human-written", "human_written", "0")
            label = 0 if is_human else 1

            norm_variant = raw_variant.lower() if raw_variant else ("human" if is_human else "normal")
            if is_human:
                bucket = "human"
                raw_label = "HUMAN_GENERATED"
                generator = "human"
            else:
                if "para" in norm_variant or "rewrit" in norm_variant:
                    bucket = "paraphrased"
                    raw_label = "AI_PARAPHRASED"
                else:
                    bucket = "normal"
                    raw_label = "AI_NORMAL"
                if variants and bucket not in variants:
                    drop_counts["filtered_variant"] += 1
                    continue
                generator = raw_source

            rows.append({
                "sample_id": f"CM{idx:06d}",
                "code": code,
                "label": label,
                "raw_label": raw_label,
                "language": lang,
                "generator": generator,
                "model_family": infer_model_family(generator, label),
                "generator_group": classify_generator_group(generator, label),
                "domain": "CODEMIRAGE",
                "bucket": bucket,
                "source": CODEMIRAGE_REPO,
                "dataset_split": "test",
            })
    return rows, drop_counts


def read_aigcodeset_rows(
    human_csv: Path,
    ai_csv: Path,
    min_chars: int,
    max_chars: int,
) -> tuple[list[dict[str, Any]], Counter]:
    rows: list[dict[str, Any]] = []
    drop_counts: Counter = Counter()

    def _consume(path: Path, forced_label: int, prefix: str) -> None:
        with path.open("r", encoding="utf-8", errors="replace", newline="") as fh:
            reader = csv.DictReader(fh)
            if not reader.fieldnames:
                raise RuntimeError(f"Empty CSV or missing header: {path}")
            code_col = _detect_col(reader.fieldnames, ("code", "source_code", "content"))
            llm_col = _detect_col(reader.fieldnames, ("llm", "generator", "model", "source"))
            prob_col = _detect_col(reader.fieldnames, ("problem_id", "problem"))
            status_col = _detect_col(reader.fieldnames, ("status", "status_in_folder", "mode"))
            if not code_col:
                raise RuntimeError(f"AIGCodeSet CSV missing `code` column: {path} ({reader.fieldnames})")

            for idx, rec in enumerate(reader, start=1):
                code = str(rec.get(code_col) or "")
                stripped = code.strip()
                if len(stripped) < min_chars:
                    drop_counts["too_short"] += 1
                    continue
                if max_chars > 0 and len(code) > max_chars:
                    drop_counts["too_long"] += 1
                    continue

                raw_llm = str(rec.get(llm_col) or "").strip() if llm_col else ""
                status = str(rec.get(status_col) or "").strip().lower() if status_col else ""
                prob_id = str(rec.get(prob_col) or "").strip() if prob_col else ""

                if forced_label == 0:
                    generator = "human"
                    raw_label = "HUMAN_GENERATED"
                    bucket = status or "human"
                else:
                    generator = raw_llm.lower() or "llm"
                    if status in ("generate", "generated", "fresh", ""):
                        raw_label = "AI_GENERATED"
                        bucket = "generate"
                    else:
                        raw_label = "AI_REFINED"
                        bucket = status

                rows.append({
                    "sample_id": f"AIG{prefix}{idx:06d}",
                    "code": code,
                    "label": forced_label,
                    "raw_label": raw_label,
                    "language": "python",
                    "generator": generator,
                    "model_family": infer_model_family(generator, forced_label),
                    "generator_group": classify_generator_group(generator, forced_label),
                    "domain": "AIGCODESET",
                    "bucket": bucket,
                    "problem_id": prob_id or None,
                    "source": AIGCODESET_REPO,
                    "dataset_split": "test",
                })

    _consume(human_csv, 0, "H")
    _consume(ai_csv, 1, "A")
    return rows, drop_counts


def read_system_seed_rows(
    seed_json_path: Path,
    lang_filter: set[str],
    exclude_droid_course: bool = False,
) -> tuple[list[dict[str, Any]], Counter]:
    """Export CodeEval's 313 real graded submissions from `recorded_seed.json`."""
    data = json.loads(seed_json_path.read_text(encoding="utf-8"))
    courses_by_id = {c["sourceId"]: str(c.get("title") or "") for c in data.get("courses") or []}
    rows: list[dict[str, Any]] = []
    drop_counts: Counter = Counter()

    for entry in data.get("assignments") or []:
        asgn = entry.get("assignment") or {}
        course_title = str(asgn.get("courseTitle") or courses_by_id.get(asgn.get("courseSourceId"), "unknown"))
        if exclude_droid_course and "droidcollection" in course_title.lower():
            drop_counts["excluded_droid_course"] += len(entry.get("submissions") or [])
            continue
        lang = normalize_language(asgn.get("language"))
        if lang_filter and lang not in lang_filter:
            drop_counts["filtered_language"] += len(entry.get("submissions") or [])
            continue

        # Infer compact platform tag from course title bracket, e.g. "[洛谷]" -> "洛谷"
        m = re.search(r"\[([^\]]+)\]", course_title)
        domain_tag = m.group(1).strip() if m else course_title
        asgn_id = asgn.get("sourceId")
        asgn_title = str(asgn.get("title") or "")

        for sub in entry.get("submissions") or []:
            code = str(sub.get("code") or "")
            if not code.strip():
                drop_counts["empty_code"] += 1
                continue
            student = str(sub.get("student") or "").strip()
            if student.startswith("ai_refine"):
                label = 1
                raw_label = "AI_REFINED"
                bucket = "ai_refine"
                generator = "ai_refine"
            elif student.startswith("ai_gen") or student.startswith("ai_"):
                label = 1
                raw_label = "AI_GENERATED"
                bucket = "ai_gen"
                generator = "ai_gen"
            elif student.startswith("human") or student == "student01":
                label = 0
                raw_label = "HUMAN_GENERATED"
                bucket = "human"
                generator = "human"
            else:
                drop_counts["unknown_student_role"] += 1
                continue

            sub_id = sub.get("sourceId")
            rows.append({
                "sample_id": f"SEED{int(sub_id):04d}" if sub_id is not None else f"SEED{len(rows) + 1:04d}",
                "problem_id": f"A{asgn_id}" if asgn_id is not None else None,
                "problem_name": asgn_title,
                "code": code,
                "label": label,
                "raw_label": raw_label,
                "language": lang,
                "generator": generator,
                "model_family": "human" if label == 0 else generator,
                "generator_group": "human" if label == 0 else "system_ai",
                "domain": domain_tag,
                "bucket": bucket,
                "source": f"recorded_seed:{course_title}",
                "dataset_split": "test",
            })

    return rows, drop_counts


def deduplicate_and_filter(
    rows: list[dict[str, Any]],
    excl_norm: set[bytes],
    excl_coll: set[bytes],
) -> tuple[list[dict[str, Any]], Counter]:
    seen_norm: set[bytes] = set()
    kept: list[dict[str, Any]] = []
    stats: Counter = Counter()

    for row in rows:
        code = row["code"]
        nh = normalize_code_hash(code)
        if nh in seen_norm:
            stats["internal_duplicate"] += 1
            continue
        if excl_norm and (nh in excl_norm or collapsed_code_hash(code) in excl_coll):
            stats["excluded_leakage"] += 1
            continue
        seen_norm.add(nh)
        kept.append(row)
    return kept, stats


def stratified_sample(
    rows: list[dict[str, Any]],
    max_samples: int,
    balanced: bool,
    seed: int,
) -> list[dict[str, Any]]:
    """Deterministically sample rows stratified by (language, raw_label, generator)."""
    rng = random.Random(seed)
    humans = [r for r in rows if r["label"] == 0]
    ais = [r for r in rows if r["label"] == 1]

    def _stratified_take(pool: list[dict[str, Any]], target: int, key_fn) -> list[dict[str, Any]]:
        if target <= 0 or target >= len(pool):
            out = list(pool)
            rng.shuffle(out)
            return out
        groups: dict[Any, list[dict[str, Any]]] = defaultdict(list)
        for item in pool:
            groups[key_fn(item)].append(item)
        for items in groups.values():
            rng.shuffle(items)

        # Round-robin across strata so every language/generator/variant is represented evenly.
        keys = sorted(groups.keys())
        rng.shuffle(keys)
        selected: list[dict[str, Any]] = []
        cursor = {k: 0 for k in keys}
        while len(selected) < target:
            progressed = False
            for k in keys:
                idx = cursor[k]
                if idx < len(groups[k]):
                    selected.append(groups[k][idx])
                    cursor[k] = idx + 1
                    progressed = True
                    if len(selected) >= target:
                        break
            if not progressed:
                break
        return selected

    if max_samples <= 0:
        if not balanced:
            out = list(rows)
            rng.shuffle(out)
            return out
        half = min(len(humans), len(ais))
        sel_h = _stratified_take(humans, half, lambda r: (r["language"], r["bucket"]))
        sel_a = _stratified_take(ais, half, lambda r: (r["language"], r["bucket"], r["generator"]))
        out = sel_h + sel_a
        rng.shuffle(out)
        return out

    if balanced:
        target_h = min(len(humans), max_samples // 2)
        target_a = min(len(ais), max_samples - target_h)
        # If one side had fewer than half, keep 1:1 balance rather than skewing class ratio.
        pair_n = min(target_h, target_a)
        sel_h = _stratified_take(humans, pair_n, lambda r: (r["language"], r["bucket"]))
        sel_a = _stratified_take(ais, pair_n, lambda r: (r["language"], r["bucket"], r["generator"]))
        out = sel_h + sel_a
        rng.shuffle(out)
        return out

    out = _stratified_take(rows, max_samples, lambda r: (r["label"], r["language"], r["bucket"], r["generator"]))
    rng.shuffle(out)
    return out


def render_summary_markdown(summary: dict[str, Any]) -> str:
    lines = [
        f"# 外部 OOD 评测集整理报告（`{summary['dataset']}`）",
        "",
        f"- 生成时间：`{summary['created_at']}`",
        f"- 数据源：`{summary['repo_id']}`",
        f"- 输出文件：`{summary['output_jsonl']}`",
        f"- 最终样本数：**{summary['total_rows']:,}**（Human `{summary['by_label'].get('0', 0):,}` / AI `{summary['by_label'].get('1', 0):,}`）",
        f"- 过滤与去重统计：`{json.dumps(summary['filter_stats'], ensure_ascii=False)}`",
        "",
        "## 按编程语言分布",
        "",
        "| 语言 | 总样本 | Human | AI |",
        "| --- | ---: | ---: | ---: |",
    ]
    for lang, counts in sorted(summary["by_language_label"].items()):
        h = counts.get("0", 0)
        a = counts.get("1", 0)
        lines.append(f"| `{lang}` | {h + a:,} | {h:,} | {a:,} |")

    lines.extend([
        "",
        "## 按原始子类别 / 变体分布",
        "",
        "| 子类别 (`raw_label`) | 样本数 |",
        "| --- | ---: |",
    ])
    for lbl, cnt in sorted(summary["by_raw_label"].items()):
        lines.append(f"| `{lbl}` | {cnt:,} |")

    lines.extend([
        "",
        "## 按生成来源 (`generator`) 分布",
        "",
        "| 生成器 | 分组 | 样本数 |",
        "| --- | --- | ---: |",
    ])
    for gen, cnt in sorted(summary["by_generator"].items(), key=lambda x: (-x[1], x[0])):
        grp = summary["generator_groups"].get(gen, "-")
        lines.append(f"| `{gen}` | `{grp}` | {cnt:,} |")

    return "\n".join(lines) + "\n"


def build_arg_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        description="Download and prepare external OOD benchmarks (CodeMirage / AIGCodeSet) in CodeEval JSONL format."
    )
    parser.add_argument(
        "--dataset",
        choices=("codemirage", "aigcodeset", "system_seed"),
        default="codemirage",
        help="Benchmark to prepare: `system_seed` (local 313 submissions), `codemirage`, or `aigcodeset` (default: codemirage).",
    )
    parser.add_argument(
        "--seed-json",
        type=Path,
        default=DEFAULT_SYSTEM_SEED_PATH,
        help=f"Path to CodeEval recorded_seed.json when --dataset system_seed (default: {DEFAULT_SYSTEM_SEED_PATH}).",
    )
    parser.add_argument(
        "--exclude-droid-course",
        action="store_true",
        default=False,
        help="When --dataset system_seed, exclude the 61 submissions from the DroidCollection course (keep 252 pure OOD OJ submissions).",
    )
    parser.add_argument(
        "--split",
        choices=("test", "train"),
        default="test",
        help="Split for CodeMirage (default: test, ~211 MB).",
    )
    parser.add_argument(
        "--languages",
        default="cpp,python,java,go",
        help="Comma-separated languages to keep, or `all` (default: cpp,python,java,go).",
    )
    parser.add_argument(
        "--variants",
        default="all",
        help="For CodeMirage AI samples: `all`, `normal`, `paraphrased`, or comma-separated (default: all).",
    )
    parser.add_argument(
        "--max-samples",
        type=int,
        default=2000,
        help="Max stratified samples to write (0 = all; default: 2000, fast & statistically solid on RTX 4060).",
    )
    parser.add_argument(
        "--no-balance",
        action="store_true",
        default=False,
        help="Disable 1:1 Human/AI class balancing during sampling.",
    )
    parser.add_argument(
        "--min-chars",
        type=int,
        default=40,
        help="Minimum non-whitespace character count per code snippet (default: 40).",
    )
    parser.add_argument(
        "--max-chars",
        type=int,
        default=40000,
        help="Maximum character length per snippet (0 = unlimited; default: 40000).",
    )
    parser.add_argument(
        "--raw-dir",
        type=Path,
        default=None,
        help=f"Directory to store raw downloaded CSV files (default: {DEFAULT_RAW_ROOT}/<dataset>).",
    )
    parser.add_argument(
        "--output-dir",
        type=Path,
        default=None,
        help=f"Directory to write prepared test.jsonl and summary (default: {DEFAULT_OUT_ROOT}/<dataset>).",
    )
    parser.add_argument(
        "--local-csv",
        type=Path,
        default=None,
        help="Optional pre-downloaded CodeMirage CSV file (skips download).",
    )
    parser.add_argument(
        "--local-human-csv",
        type=Path,
        default=None,
        help="Optional pre-downloaded AIGCodeSet human CSV file (skips download).",
    )
    parser.add_argument(
        "--local-ai-csv",
        type=Path,
        default=None,
        help="Optional pre-downloaded AIGCodeSet AI CSV file (skips download).",
    )
    parser.add_argument(
        "--exclude-jsonl",
        type=Path,
        action="append",
        default=[],
        help="Optional JSONL file(s) whose code samples must be excluded to prevent leakage.",
    )
    parser.add_argument(
        "--exclude-parquet",
        type=Path,
        action="append",
        default=[],
        help="Optional Parquet file(s) (e.g. data/droidcollection_binary/train.parquet) to exclude for zero leakage.",
    )
    parser.add_argument(
        "--seed",
        type=int,
        default=42,
        help="Random seed for deterministic stratified sampling (default: 42).",
    )
    return parser


def main(argv: list[str] | None = None) -> int:
    for stream in (sys.stdout, sys.stderr):
        if hasattr(stream, "reconfigure"):
            try:
                stream.reconfigure(encoding="utf-8", errors="replace")
            except Exception:
                pass
    args = build_arg_parser().parse_args(argv)
    raw_dir = args.raw_dir or (DEFAULT_RAW_ROOT / args.dataset)
    out_dir = args.output_dir or (DEFAULT_OUT_ROOT / args.dataset)
    out_dir.mkdir(parents=True, exist_ok=True)

    lang_filter: set[str] = set()
    if args.languages.strip().lower() != "all":
        lang_filter = {normalize_language(x) for x in args.languages.split(",") if x.strip()}

    var_filter: set[str] = set()
    if args.variants.strip().lower() != "all":
        var_filter = {x.strip().lower() for x in args.variants.split(",") if x.strip()}

    excl_norm, excl_coll = load_exclusion_hashes(args.exclude_jsonl, args.exclude_parquet)

    if args.dataset == "system_seed":
        repo_id = str(args.seed_json)
        if not args.seed_json.is_file():
            raise FileNotFoundError(f"System seed JSON not found: {args.seed_json}")
        raw_rows, drop_counts = read_system_seed_rows(
            args.seed_json,
            lang_filter=lang_filter,
            exclude_droid_course=args.exclude_droid_course,
        )
        # Keep all 313 (or 252) system submissions intact by default unless user explicitly caps --max-samples.
        keep_all_default = (args.max_samples == 2000 and not args.no_balance)
        dedup_rows, dedup_stats = deduplicate_and_filter(raw_rows, excl_norm, excl_coll)
        if not dedup_rows:
            raise RuntimeError("No rows remained after filtering and deduplication.")
        if keep_all_default:
            sampled = list(dedup_rows)
        else:
            sampled = stratified_sample(
                dedup_rows,
                max_samples=args.max_samples,
                balanced=not args.no_balance,
                seed=args.seed,
            )
    elif args.dataset == "codemirage":
        repo_id = CODEMIRAGE_REPO
        csv_file = args.local_csv
        if csv_file is None:
            filename = f"{args.split}.csv"
            csv_file = _direct_download_dataset_file(CODEMIRAGE_REPO, filename, raw_dir / filename)
        elif not csv_file.is_file():
            raise FileNotFoundError(f"Local CSV not found: {csv_file}")
        raw_rows, drop_counts = read_codemirage_rows(
            csv_file,
            lang_filter=lang_filter,
            min_chars=args.min_chars,
            max_chars=args.max_chars,
            variants=var_filter,
        )
        dedup_rows, dedup_stats = deduplicate_and_filter(raw_rows, excl_norm, excl_coll)
        if not dedup_rows:
            raise RuntimeError("No rows remained after filtering and deduplication.")
        sampled = stratified_sample(
            dedup_rows,
            max_samples=args.max_samples,
            balanced=not args.no_balance,
            seed=args.seed,
        )
    else:
        repo_id = AIGCODESET_REPO
        human_csv = args.local_human_csv
        ai_csv = args.local_ai_csv
        if human_csv is None:
            human_csv = _direct_download_dataset_file(
                AIGCODESET_REPO, "human_selected_dataset.csv", raw_dir / "human_selected_dataset.csv"
            )
        if ai_csv is None:
            ai_csv = _direct_download_dataset_file(
                AIGCODESET_REPO, "created_dataset_with_llms.csv", raw_dir / "created_dataset_with_llms.csv"
            )
        raw_rows, drop_counts = read_aigcodeset_rows(
            human_csv,
            ai_csv,
            min_chars=args.min_chars,
            max_chars=args.max_chars,
        )
        dedup_rows, dedup_stats = deduplicate_and_filter(raw_rows, excl_norm, excl_coll)
        if not dedup_rows:
            raise RuntimeError("No rows remained after filtering and deduplication.")
        sampled = stratified_sample(
            dedup_rows,
            max_samples=args.max_samples,
            balanced=not args.no_balance,
            seed=args.seed,
        )

    out_jsonl = out_dir / "test.jsonl"
    with out_jsonl.open("w", encoding="utf-8") as fh:
        for row in sampled:
            fh.write(json.dumps(row, ensure_ascii=False) + "\n")

    by_label = Counter(str(r["label"]) for r in sampled)
    by_raw_label = Counter(r["raw_label"] for r in sampled)
    by_generator = Counter(r["generator"] for r in sampled)
    gen_groups = {r["generator"]: r["generator_group"] for r in sampled}
    by_lang_label: dict[str, dict[str, int]] = defaultdict(lambda: {"0": 0, "1": 0})
    for r in sampled:
        by_lang_label[r["language"]][str(r["label"])] += 1

    filter_stats = {
        "raw_kept_before_dedup": len(raw_rows),
        "after_dedup_and_exclusion": len(dedup_rows),
        **dict(drop_counts),
        **dict(dedup_stats),
    }

    summary = {
        "dataset": args.dataset,
        "repo_id": repo_id,
        "created_at": datetime.now(timezone.utc).isoformat(),
        "output_jsonl": str(out_jsonl),
        "seed": args.seed,
        "balanced": not args.no_balance,
        "max_samples": args.max_samples,
        "total_rows": len(sampled),
        "by_label": dict(by_label),
        "by_raw_label": dict(by_raw_label),
        "by_generator": dict(by_generator),
        "generator_groups": gen_groups,
        "by_language_label": {k: dict(v) for k, v in sorted(by_lang_label.items())},
        "filter_stats": filter_stats,
    }

    summary_json = out_dir / "dataset_summary.json"
    summary_md = out_dir / "dataset_summary.md"
    summary_json.write_text(json.dumps(summary, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    md_text = render_summary_markdown(summary)
    summary_md.write_text(md_text, encoding="utf-8")

    print("\n" + md_text)
    print(f"Saved JSONL  : {out_jsonl}")
    print(f"Saved summary: {summary_md}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
