#!/usr/bin/env python3
"""Generate multi-LLM AI code solutions matched to sampled CodeContests problems.

Reads `problems.jsonl` produced by `sample_codecontests.py`, calls an OpenAI-compatible
chat completions endpoint (reads `deepseek.base_url` and `deepseek.api_key` from
`server/config.yaml` or `MAAS_BASE_URL` / `MAAS_API_KEY` env vars — never hardcodes keys),
and builds balanced AI positive samples (`label=1`) with:

  - Seen model families (used on train / val / test):
      deepseek-v4.1-flash-1214, qwen3-coder-flash, ZHIPU/GLM-5.3-Flash,
      kimi/kimi-k2.7-code-highspeed
  - Unseen model families (held out strictly for test split generalization):
      MiniMax/MiniMax-M4, stepfun/step-5
  - Three anti-shortcut styles:
      1. direct           : standard direct solution request
      2. concise_cp       : competitive-programming terse style, explicitly no comments
      3. stripped_comment : standard generation followed by deterministic comment stripping

Features:
  - Resumable (skips task keys already written to ai_samples.jsonl)
  - Thread-safe concurrent generation with exponential-backoff retry
  - Strips <think>...</think> reasoning blocks and extracts fenced code blocks
  - Optionally merges human_samples.jsonl + ai_samples.jsonl into train/val/test JSONL files
"""

from __future__ import annotations

import argparse
from collections import Counter
from concurrent.futures import ThreadPoolExecutor, as_completed
from datetime import datetime, timezone
import hashlib
import io
import json
import os
from pathlib import Path
import random
import re
import sys
import threading
import time
import tokenize
import urllib.error
import urllib.request
from typing import Any

REPO_ROOT = Path(__file__).resolve().parents[2]
DEFAULT_CONFIG_PATH = REPO_ROOT / "server" / "config.yaml"
DEFAULT_PROBLEMS_PATH = Path(__file__).resolve().parent / "data" / "codecontests_human_400" / "problems.jsonl"
DEFAULT_HUMAN_PATH = Path(__file__).resolve().parent / "data" / "codecontests_human_400" / "human_samples.jsonl"
DEFAULT_OUTPUT_DIR = Path(__file__).resolve().parent / "data" / "codecontests_dataset_400"

DEFAULT_SEEN_MODELS = (
    "deepseek-v4.1-flash-1214",
    "qwen4-35b-a3b",
    "glm-5.4",
    "kimi-k3.1-pro",
)
DEFAULT_UNSEEN_MODELS = (
    "MiniMax-M2.5",
    "deepseek-v4-pro",
)
SUPPORTED_LANGS = ("cpp", "python", "java")
LANG_DISPLAY = {"cpp": "C++17", "python": "Python 3", "java": "Java"}
STYLES = ("direct", "concise_cp", "stripped_comment")

THINK_BLOCK_RE = re.compile(r"<think>.*?</think>", re.DOTALL | re.IGNORECASE)
FENCED_BLOCK_RE = re.compile(r"```([a-zA-Z0-9_+-]*)\s*\n(.*?)```", re.DOTALL)


def parse_csv_list(value: str) -> list[str]:
    return [item.strip() for item in value.split(",") if item.strip()]


def normalize_code(code: str) -> str:
    return code.replace("\r\n", "\n").replace("\r", "\n").strip()


def sha256_code(code: str) -> str:
    return hashlib.sha256(normalize_code(code).encode("utf-8")).hexdigest()


def load_endpoint_from_config(config_path: Path) -> tuple[str, str]:
    if not config_path.is_file():
        return "", ""
    try:
        import yaml
    except ImportError:
        return "", ""
    cfg = yaml.safe_load(config_path.read_text(encoding="utf-8")) or {}
    ds = cfg.get("deepseek") or {}
    return str(ds.get("base_url") or "").strip(), str(ds.get("api_key") or "").strip()


def strip_c_style_comments(code: str) -> str:
    """Remove // and /* ... */ comments while preserving string and char literals."""
    out: list[str] = []
    i, n = 0, len(code)
    in_str: str | None = None
    while i < n:
        ch = code[i]
        nxt = code[i + 1] if i + 1 < n else ""
        if in_str is not None:
            out.append(ch)
            if ch == "\\" and i + 1 < n:
                out.append(nxt)
                i += 2
                continue
            if ch == in_str:
                in_str = None
            i += 1
            continue
        if ch in ('"', "'"):
            in_str = ch
            out.append(ch)
            i += 1
            continue
        if ch == "/" and nxt == "/":
            i += 2
            while i < n and code[i] != "\n":
                i += 1
            continue
        if ch == "/" and nxt == "*":
            i += 2
            while i + 1 < n and not (code[i] == "*" and code[i + 1] == "/"):
                if code[i] == "\n":
                    out.append("\n")
                i += 1
            i += 2 if i + 1 < n else 1
            continue
        out.append(ch)
        i += 1
    lines = [line.rstrip() for line in "".join(out).splitlines()]
    compact: list[str] = []
    prev_blank = False
    for line in lines:
        is_blank = not line.strip()
        if is_blank and prev_blank:
            continue
        compact.append(line)
        prev_blank = is_blank
    return "\n".join(compact).strip()


def strip_python_comments(code: str) -> str:
    """Remove # comments safely using Python's tokenizer without touching strings."""
    try:
        tokens = list(tokenize.generate_tokens(io.StringIO(code).readline))
        lines = code.splitlines()
        # Blank out comment spans by (row, col)
        comment_ranges: dict[int, list[tuple[int, int]]] = {}
        for tok in tokens:
            if tok.type == tokenize.COMMENT:
                row = tok.start[0] - 1
                comment_ranges.setdefault(row, []).append((tok.start[1], tok.end[1]))
        cleaned_lines: list[str] = []
        for row_idx, line in enumerate(lines):
            if row_idx in comment_ranges:
                chars = list(line)
                for start_col, end_col in comment_ranges[row_idx]:
                    for pos in range(max(0, start_col), min(len(chars), end_col)):
                        chars[pos] = ""
                line = "".join(chars).rstrip()
                if not line.strip():
                    continue
            cleaned_lines.append(line.rstrip())
        compact: list[str] = []
        prev_blank = False
        for line in cleaned_lines:
            is_blank = not line.strip()
            if is_blank and prev_blank:
                continue
            compact.append(line)
            prev_blank = is_blank
        return "\n".join(compact).strip()
    except (tokenize.TokenError, IndentationError):
        # Fallback: drop pure comment lines only
        fallback = [ln.rstrip() for ln in code.splitlines() if not ln.lstrip().startswith("#")]
        return "\n".join(fallback).strip()


def strip_comments(code: str, lang: str) -> str:
    if lang in ("cpp", "java"):
        return strip_c_style_comments(code)
    if lang == "python":
        return strip_python_comments(code)
    return code.strip()


def extract_code_from_response(raw_text: str, lang: str) -> str:
    text = THINK_BLOCK_RE.sub("", raw_text or "").strip()
    matches = list(FENCED_BLOCK_RE.finditer(text))
    if matches:
        preferred_tags = {
            "cpp": {"cpp", "c++", "cc", "cxx", "c"},
            "python": {"python", "python3", "py"},
            "java": {"java"},
        }.get(lang, set())
        tagged = [m.group(2).strip() for m in matches if m.group(1).strip().lower() in preferred_tags and m.group(2).strip()]
        pool = tagged if tagged else [m.group(2).strip() for m in matches if m.group(2).strip()]
        if pool:
            return normalize_code(max(pool, key=len))
    return normalize_code(text)


def looks_like_valid_code(code: str, lang: str, min_chars: int, max_chars: int, min_lines: int) -> bool:
    if not code or "\x00" in code:
        return False
    if len(code) < min_chars or len(code) > max_chars:
        return False
    non_empty = [ln for ln in code.splitlines() if ln.strip()]
    if len(non_empty) < min_lines:
        return False
    if lang == "cpp" and "#include" not in code and "int main" not in code:
        return False
    if lang == "java" and "class " not in code:
        return False
    return True


def build_messages(problem: dict[str, Any], lang: str, style: str, max_desc_chars: int = 5000) -> list[dict[str, str]]:
    lang_label = LANG_DISPLAY[lang]
    title = str(problem.get("problem_name") or "").strip()
    desc = str(problem.get("description") or "").strip()
    if len(desc) > max_desc_chars:
        desc = desc[:max_desc_chars] + "\n...[truncated]"

    java_hint = " Use `public class Main` without any `package` declaration." if lang == "java" else ""

    if style == "concise_cp":
        system_prompt = (
            f"You are a competitive programmer solving an algorithmic problem in {lang_label}. "
            "Write a concise, idiomatic competitive-programming solution using standard I/O. "
            "Do NOT include any comments, docstrings, or explanatory prose. "
            f"Return ONLY one fenced code block with the complete source code.{java_hint}"
        )
        user_prompt = (
            f"Problem: {title}\n\n{desc}\n\n"
            f"Write a concise {lang_label} competitive programming solution with short variable names and zero comments."
        )
    elif style == "stripped_comment":
        system_prompt = (
            f"You are solving a programming assignment in {lang_label} using standard input and standard output. "
            f"Return ONLY one complete fenced {lang_label} code block with no extra explanation outside the block.{java_hint}"
        )
        user_prompt = (
            f"Problem: {title}\n\n{desc}\n\n"
            f"Provide a complete, clean {lang_label} solution."
        )
    else:  # direct
        system_prompt = (
            f"You are an expert programmer. Solve the following problem in {lang_label} using standard input/output. "
            f"Output ONLY one complete fenced {lang_label} code block.{java_hint}"
        )
        user_prompt = (
            f"Problem: {title}\n\n{desc}\n\n"
            f"Write the complete {lang_label} program."
        )

    return [
        {"role": "system", "content": system_prompt},
        {"role": "user", "content": user_prompt},
    ]


def call_chat_completion(
    base_url: str,
    api_key: str,
    model: str,
    messages: list[dict[str, str]],
    temperature: float,
    max_tokens: int,
    timeout: float,
    max_retries: int,
    models_omit_temperature: set[str] | None = None,
    flag_lock: threading.Lock | None = None,
) -> tuple[str, str | None]:
    endpoint = base_url.rstrip("/") + "/chat/completions"

    def should_send_temperature() -> bool:
        if temperature < 0:
            return False
        if models_omit_temperature is None:
            return True
        if flag_lock is not None:
            with flag_lock:
                return model not in models_omit_temperature
        return model not in models_omit_temperature

    def build_body(send_temp: bool) -> bytes:
        payload: dict[str, Any] = {
            "model": model,
            "messages": messages,
            "max_tokens": max_tokens,
        }
        if send_temp:
            payload["temperature"] = temperature
        return json.dumps(payload).encode("utf-8")

    last_err = ""
    timeout_retries_used = 0
    for attempt in range(max_retries + 2):
        send_temp = should_send_temperature()
        body = build_body(send_temp)
        req = urllib.request.Request(
            endpoint,
            data=body,
            method="POST",
            headers={
                "Content-Type": "application/json",
                "Authorization": f"Bearer {api_key}",
            },
        )
        try:
            with urllib.request.urlopen(req, timeout=timeout) as resp:
                data = json.loads(resp.read().decode("utf-8"))
            choices = data.get("choices") or []
            if not choices:
                raise RuntimeError(f"Empty choices in response: {data}")
            choice = choices[0]
            finish_reason = choice.get("finish_reason")
            msg = choice.get("message") or {}
            content = msg.get("content") or ""
            if isinstance(content, list):
                content = "".join(
                    part.get("text", "") for part in content if isinstance(part, dict)
                )
            if not str(content).strip():
                raise RuntimeError(f"Empty message content (finish_reason={finish_reason})")
            return str(content), finish_reason
        except urllib.error.HTTPError as exc:
            err_body = exc.read().decode("utf-8", errors="replace")[:400]
            last_err = f"HTTP {exc.code}: {err_body}"
            # If this model rejects custom temperature (e.g. kimi-k3.1-pro), omit it and retry.
            if exc.code == 400 and send_temp and "temperature" in err_body.lower():
                if models_omit_temperature is not None:
                    if flag_lock is not None:
                        with flag_lock:
                            models_omit_temperature.add(model)
                    else:
                        models_omit_temperature.add(model)
                continue
            if exc.code in (429, 500, 502, 503, 504) and attempt < max_retries:
                backoff = min(30.0, (2.0 ** attempt) + random.uniform(0.2, 1.0))
                time.sleep(backoff)
                continue
            raise RuntimeError(last_err) from exc
        except Exception as exc:
            last_err = str(exc)
            is_timeout = "timed out" in last_err.lower()
            if is_timeout:
                if timeout_retries_used < 1 and attempt < max_retries:
                    timeout_retries_used += 1
                    time.sleep(1.0)
                    continue
                raise RuntimeError(last_err) from exc
            if attempt < max_retries:
                backoff = min(20.0, (1.5 ** attempt) + random.uniform(0.2, 1.0))
                time.sleep(backoff)
                continue
            raise RuntimeError(last_err) from exc
    raise RuntimeError(last_err or "Unknown chat completion error")


def build_generation_tasks(
    problems: list[dict[str, Any]],
    languages: list[str],
    seen_models: list[str],
    unseen_models: list[str],
    per_problem_lang: int,
    test_seen_per_problem_lang: int,
    test_unseen_per_problem_lang: int,
    seed: int,
) -> list[dict[str, Any]]:
    tasks: list[dict[str, Any]] = []
    seen_cursor = 0
    unseen_cursor = 0

    for prob in problems:
        pid = prob["problem_id"]
        split = str(prob.get("dataset_split") or "train")
        for lang in languages:
            rng = random.Random(f"{seed}:{pid}:{lang}")
            style_order = list(STYLES)
            rng.shuffle(style_order)

            if split == "test":
                for slot in range(test_seen_per_problem_lang):
                    model = seen_models[seen_cursor % len(seen_models)]
                    seen_cursor += 1
                    style = style_order[slot % len(style_order)]
                    tasks.append({
                        "task_key": f"{pid}:{lang}:seen:{slot}:{model}:{style}",
                        "problem": prob,
                        "language": lang,
                        "model": model,
                        "generator_group": "seen",
                        "style": style,
                    })
                for slot in range(test_unseen_per_problem_lang):
                    if not unseen_models:
                        break
                    model = unseen_models[unseen_cursor % len(unseen_models)]
                    unseen_cursor += 1
                    style = style_order[(test_seen_per_problem_lang + slot) % len(style_order)]
                    tasks.append({
                        "task_key": f"{pid}:{lang}:unseen:{slot}:{model}:{style}",
                        "problem": prob,
                        "language": lang,
                        "model": model,
                        "generator_group": "unseen",
                        "style": style,
                    })
            else:
                for slot in range(per_problem_lang):
                    model = seen_models[seen_cursor % len(seen_models)]
                    seen_cursor += 1
                    style = style_order[slot % len(style_order)]
                    tasks.append({
                        "task_key": f"{pid}:{lang}:seen:{slot}:{model}:{style}",
                        "problem": prob,
                        "language": lang,
                        "model": model,
                        "generator_group": "seen",
                        "style": style,
                    })
    return tasks


def merge_datasets(
    human_path: Path,
    ai_path: Path,
    output_dir: Path,
    seed: int,
) -> dict[str, Any]:
    if not human_path.is_file():
        raise FileNotFoundError(f"Human samples file not found: {human_path}")
    if not ai_path.is_file():
        raise FileNotFoundError(f"AI samples file not found: {ai_path}")

    all_rows: list[dict[str, Any]] = []
    for path, default_group in ((human_path, "human"), (ai_path, "seen")):
        with path.open("r", encoding="utf-8") as fh:
            for line in fh:
                line = line.strip()
                if not line:
                    continue
                obj = json.loads(line)
                if "generator_group" not in obj:
                    obj["generator_group"] = default_group if obj.get("label") == 0 else "seen"
                all_rows.append(obj)

    rng = random.Random(seed)
    rng.shuffle(all_rows)

    merged_all = output_dir / "dataset_all.jsonl"
    split_files = {
        "train": output_dir / "train.jsonl",
        "val": output_dir / "val.jsonl",
        "test": output_dir / "test.jsonl",
    }
    split_buckets: dict[str, list[dict[str, Any]]] = {"train": [], "val": [], "test": []}
    for row in all_rows:
        sp = str(row.get("dataset_split") or "train")
        if sp in split_buckets:
            split_buckets[sp].append(row)

    with merged_all.open("w", encoding="utf-8") as fh:
        for row in all_rows:
            fh.write(json.dumps(row, ensure_ascii=False) + "\n")

    for sp, path in split_files.items():
        with path.open("w", encoding="utf-8") as fh:
            for row in split_buckets[sp]:
                fh.write(json.dumps(row, ensure_ascii=False) + "\n")

    stats = {
        "total": len(all_rows),
        "by_split": {
            sp: {
                "total": len(rows),
                "human": sum(1 for r in rows if r.get("label") == 0),
                "ai": sum(1 for r in rows if r.get("label") == 1),
                "by_language": dict(Counter(r.get("language") for r in rows)),
                "by_generator_group": dict(Counter(r.get("generator_group") for r in rows)),
            }
            for sp, rows in split_buckets.items()
        },
        "files": {
            "all": str(merged_all),
            **{sp: str(p) for sp, p in split_files.items()},
        },
    }
    (output_dir / "merged_manifest.json").write_text(
        json.dumps(stats, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
    )
    return stats


def build_arg_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        description="Generate multi-LLM AI code samples matched to sampled CodeContests problems."
    )
    parser.add_argument(
        "--problems",
        type=Path,
        default=DEFAULT_PROBLEMS_PATH,
        help=f"Input problems.jsonl from sample_codecontests.py (default: {DEFAULT_PROBLEMS_PATH}).",
    )
    parser.add_argument(
        "--human-samples",
        type=Path,
        default=DEFAULT_HUMAN_PATH,
        help="Optional human_samples.jsonl to auto-merge into train/val/test JSONL after generation.",
    )
    parser.add_argument(
        "--skip-merge",
        action="store_true",
        default=False,
        help="Do not merge human_samples.jsonl and ai_samples.jsonl after generation.",
    )
    parser.add_argument(
        "--merge-only",
        action="store_true",
        default=False,
        help="Skip API generation and only merge existing human_samples.jsonl + ai_samples.jsonl.",
    )
    parser.add_argument(
        "--output-dir",
        type=Path,
        default=DEFAULT_OUTPUT_DIR,
        help=f"Output directory for ai_samples.jsonl and merged splits (default: {DEFAULT_OUTPUT_DIR}).",
    )
    parser.add_argument(
        "--config",
        type=Path,
        default=DEFAULT_CONFIG_PATH,
        help=f"Path to server/config.yaml to read deepseek.base_url & api_key (default: {DEFAULT_CONFIG_PATH}).",
    )
    parser.add_argument(
        "--base-url",
        default="",
        help="OpenAI-compatible base URL (overrides MAAS_BASE_URL and --config).",
    )
    parser.add_argument(
        "--api-key",
        default="",
        help="API key (overrides MAAS_API_KEY and --config; prefer env var or config.yaml).",
    )
    parser.add_argument(
        "--languages",
        default="cpp,python,java",
        help="Comma-separated languages to generate (default: cpp,python,java).",
    )
    parser.add_argument(
        "--seen-models",
        default=",".join(DEFAULT_SEEN_MODELS),
        help="Comma-separated Seen LLM model IDs used for train/val and test-seen.",
    )
    parser.add_argument(
        "--unseen-models",
        default=",".join(DEFAULT_UNSEEN_MODELS),
        help="Comma-separated Unseen LLM model IDs held out strictly for test split.",
    )
    parser.add_argument(
        "--per-problem-lang",
        type=int,
        default=3,
        help="AI samples per (problem, language) for train/val splits (default: 3).",
    )
    parser.add_argument(
        "--test-seen-per-problem-lang",
        type=int,
        default=2,
        help="Seen-LLM AI samples per (problem, language) for test split (default: 2).",
    )
    parser.add_argument(
        "--test-unseen-per-problem-lang",
        type=int,
        default=2,
        help="Unseen-LLM AI samples per (problem, language) for test split (default: 2).",
    )
    parser.add_argument(
        "--temperature",
        type=float,
        default=1.0,
        help="Sampling temperature for LLM generation (default: 1.0, unified across all models; pass <0 to omit).",
    )
    parser.add_argument(
        "--max-tokens",
        type=int,
        default=12288,
        help="Max completion tokens per request (default: 12288).",
    )
    parser.add_argument(
        "--concurrency",
        type=int,
        default=12,
        help="Parallel API worker threads (default: 12).",
    )
    parser.add_argument(
        "--timeout",
        type=float,
        default=180.0,
        help="Per-request HTTP timeout in seconds (default: 180).",
    )
    parser.add_argument(
        "--max-retries",
        type=int,
        default=3,
        help="Max retries on transient errors (default: 3).",
    )
    parser.add_argument(
        "--min-chars",
        type=int,
        default=50,
        help="Minimum extracted code character count (default: 50).",
    )
    parser.add_argument(
        "--max-chars",
        type=int,
        default=15000,
        help="Maximum extracted code character count (default: 15000).",
    )
    parser.add_argument(
        "--min-lines",
        type=int,
        default=4,
        help="Minimum non-empty lines per extracted solution (default: 4).",
    )
    parser.add_argument(
        "--limit-tasks",
        type=int,
        default=0,
        help="Optional cap on number of generation tasks to run (0 = all; handy for smoke test).",
    )
    parser.add_argument(
        "--seed",
        type=int,
        default=42,
        help="Deterministic random seed (default: 42).",
    )
    parser.add_argument(
        "--log-every",
        type=int,
        default=1,
        help="Print progress every N completed tasks (default: 1 = print every task immediately).",
    )
    return parser


def main() -> int:
    args = build_arg_parser().parse_args()
    args.output_dir.mkdir(parents=True, exist_ok=True)
    ai_path = args.output_dir / "ai_samples.jsonl"
    err_path = args.output_dir / "ai_generation_errors.jsonl"

    if args.merge_only:
        stats = merge_datasets(args.human_samples, ai_path, args.output_dir, args.seed)
        print(json.dumps(stats, ensure_ascii=False, indent=2))
        return 0

    if not args.problems.is_file():
        raise FileNotFoundError(f"Problems JSONL not found: {args.problems}")

    languages = [x.lower() for x in parse_csv_list(args.languages)]
    if not languages or any(x not in SUPPORTED_LANGS for x in languages):
        raise ValueError(f"Invalid --languages: {languages}. Choose from {SUPPORTED_LANGS}.")
    seen_models = parse_csv_list(args.seen_models)
    unseen_models = parse_csv_list(args.unseen_models)
    if not seen_models:
        raise ValueError("--seen-models must not be empty.")

    cfg_url, cfg_key = load_endpoint_from_config(args.config)
    base_url = args.base_url.strip() or os.environ.get("MAAS_BASE_URL", "").strip() or cfg_url
    api_key = args.api_key.strip() or os.environ.get("MAAS_API_KEY", "").strip() or cfg_key
    if not base_url or not api_key:
        raise RuntimeError(
            "Missing endpoint credentials. Configure deepseek.base_url/api_key in server/config.yaml "
            "or set MAAS_BASE_URL and MAAS_API_KEY environment variables."
        )

    problems: list[dict[str, Any]] = []
    with args.problems.open("r", encoding="utf-8") as fh:
        for line in fh:
            line = line.strip()
            if line:
                problems.append(json.loads(line))

    all_tasks = build_generation_tasks(
        problems=problems,
        languages=languages,
        seen_models=seen_models,
        unseen_models=unseen_models,
        per_problem_lang=args.per_problem_lang,
        test_seen_per_problem_lang=args.test_seen_per_problem_lang,
        test_unseen_per_problem_lang=args.test_unseen_per_problem_lang,
        seed=args.seed,
    )

    completed_keys: set[str] = set()
    seen_hashes: set[str] = set()
    existing_count = 0
    if ai_path.is_file():
        with ai_path.open("r", encoding="utf-8") as fh:
            for line in fh:
                line = line.strip()
                if not line:
                    continue
                obj = json.loads(line)
                existing_count += 1
                if obj.get("task_key"):
                    completed_keys.add(str(obj["task_key"]))
                if obj.get("code_sha256"):
                    seen_hashes.add(str(obj["code_sha256"]))

    pending = [t for t in all_tasks if t["task_key"] not in completed_keys]
    if args.limit_tasks > 0:
        pending = pending[: args.limit_tasks]

    print(
        f"[info] Problems={len(problems)}, TotalTasks={len(all_tasks)}, "
        f"AlreadyDone={existing_count}, Pending={len(pending)}",
        flush=True,
    )
    print(f"[info] Endpoint     : {base_url}", flush=True)
    print(f"[info] Seen models  : {seen_models}", flush=True)
    print(f"[info] Unseen models: {unseen_models}", flush=True)

    write_lock = threading.Lock()
    flag_lock = threading.Lock()
    models_omit_temperature: set[str] = set()
    counter = {"ok": 0, "err": 0, "dup": 0, "next_id": existing_count}
    start_ts = time.perf_counter()

    def format_duration(seconds: float) -> str:
        secs = max(0, int(round(seconds)))
        h, rem = divmod(secs, 3600)
        m, s = divmod(rem, 60)
        if h > 0:
            return f"{h}h{m:02d}m{s:02d}s"
        if m > 0:
            return f"{m}m{s:02d}s"
        return f"{s}s"

    def run_task(task: dict[str, Any]) -> dict[str, Any]:
        prob = task["problem"]
        lang = task["language"]
        model = task["model"]
        style = task["style"]
        t0 = time.perf_counter()
        messages = build_messages(prob, lang, style)
        try:
            raw_reply, finish_reason = call_chat_completion(
                base_url=base_url,
                api_key=api_key,
                model=model,
                messages=messages,
                temperature=args.temperature,
                max_tokens=args.max_tokens,
                timeout=args.timeout,
                max_retries=args.max_retries,
                models_omit_temperature=models_omit_temperature,
                flag_lock=flag_lock,
            )
            if finish_reason == "length":
                raise RuntimeError("Generation truncated (finish_reason=length)")
            code = extract_code_from_response(raw_reply, lang)
            if style == "stripped_comment":
                code = strip_comments(code, lang)
            if not looks_like_valid_code(code, lang, args.min_chars, args.max_chars, args.min_lines):
                raise RuntimeError(f"Extracted code failed validation (len={len(code)})")
            digest = sha256_code(code)

            with write_lock:
                if digest in seen_hashes:
                    counter["dup"] += 1
                    return {
                        "status": "DUP",
                        "problem_id": prob["problem_id"],
                        "language": lang,
                        "model": model,
                        "style": style,
                        "code_len": len(code),
                        "task_sec": time.perf_counter() - t0,
                        "error": None,
                    }
                seen_hashes.add(digest)
                counter["next_id"] += 1
                sample_id = f"A{counter['next_id']:05d}"
                record = {
                    "sample_id": sample_id,
                    "task_key": task["task_key"],
                    "problem_id": prob["problem_id"],
                    "problem_name": prob["problem_name"],
                    "source_split": prob.get("source_split"),
                    "row_idx": prob.get("row_idx"),
                    "cf_rating": prob.get("cf_rating"),
                    "cf_tags": prob.get("cf_tags"),
                    "language": lang,
                    "bucket": f"ai_{style}",
                    "style": style,
                    "label": 1,
                    "label_name": "ai",
                    "generator": model,
                    "generator_group": task["generator_group"],
                    "dataset_split": prob.get("dataset_split"),
                    "code_sha256": digest,
                    "code": code,
                    "generated_at": datetime.now(timezone.utc).isoformat(),
                }
                with ai_path.open("a", encoding="utf-8") as fh:
                    fh.write(json.dumps(record, ensure_ascii=False) + "\n")
                counter["ok"] += 1
            return {
                "status": "OK",
                "problem_id": prob["problem_id"],
                "language": lang,
                "model": model,
                "style": style,
                "code_len": len(code),
                "task_sec": time.perf_counter() - t0,
                "error": None,
            }
        except Exception as exc:
            err_msg = str(exc)
            with write_lock:
                err_rec = {
                    "task_key": task["task_key"],
                    "problem_id": prob["problem_id"],
                    "language": lang,
                    "model": model,
                    "style": style,
                    "error": err_msg,
                    "failed_at": datetime.now(timezone.utc).isoformat(),
                }
                with err_path.open("a", encoding="utf-8") as fh:
                    fh.write(json.dumps(err_rec, ensure_ascii=False) + "\n")
                counter["err"] += 1
            return {
                "status": "ERR",
                "problem_id": prob["problem_id"],
                "language": lang,
                "model": model,
                "style": style,
                "code_len": 0,
                "task_sec": time.perf_counter() - t0,
                "error": err_msg,
            }

    if pending:
        done = 0
        total_pending = len(pending)
        log_every = max(1, args.log_every)
        with ThreadPoolExecutor(max_workers=max(1, args.concurrency)) as pool:
            futures = [pool.submit(run_task, t) for t in pending]
            for fut in as_completed(futures):
                info = fut.result()
                done += 1
                should_log = (done % log_every == 0) or (done == total_pending) or (info["status"] == "ERR")
                if should_log:
                    elapsed = time.perf_counter() - start_ts
                    pct = 100.0 * done / total_pending
                    eta_sec = (elapsed / done) * (total_pending - done) if done > 0 else 0.0
                    detail = (
                        f"len={info['code_len']}"
                        if info["status"] != "ERR"
                        else f"-> {info['error'][:90]}"
                    )
                    print(
                        f"[{done}/{total_pending} {pct:5.1f}%] {info['status']:<3} "
                        f"{info['problem_id']} {info['language']:<6} {info['model']} ({info['style']}) "
                        f"{info['task_sec']:.1f}s {detail} | "
                        f"ok={counter['ok']} dup={counter['dup']} err={counter['err']} | "
                        f"ETA {format_duration(eta_sec)}",
                        flush=True,
                    )

    print(f"\n[done] AI samples saved to: {ai_path}")
    if counter["err"] > 0:
        print(f"[warn] {counter['err']} tasks failed; inspect {err_path} and re-run to resume.")

    if not args.skip_merge and args.human_samples.is_file() and ai_path.is_file():
        stats = merge_datasets(args.human_samples, ai_path, args.output_dir, args.seed)
        print("\n=== Merged Dataset Summary ===")
        print(json.dumps(stats, ensure_ascii=False, indent=2))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
