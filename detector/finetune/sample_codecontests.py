#!/usr/bin/env python3
"""Sample C++, Python 3, and Java human solutions from DeepMind CodeContests.

Strictly excludes every problem and source file already present in the local
`server/eval-bench-data/codecontests-180` evaluation benchmark (and any extra
JSONL manifests passed via --exclude-jsonl).

Outputs:
  - human_samples.jsonl : sampled human submissions (label=0)
  - problems.jsonl      : unique sampled problems (for generating matched AI samples)
  - manifest.json       : reproducible provenance and split statistics
"""

from __future__ import annotations

import argparse
from collections import Counter
from datetime import datetime, timezone
import hashlib
import json
from pathlib import Path
import random
import re
import sys
from typing import Any, Iterable

DEFAULT_EXCLUDE_DIR = (
    Path(__file__).resolve().parents[2]
    / "server"
    / "eval-bench-data"
    / "codecontests-180"
)
DEFAULT_OUTPUT_DIR = Path(__file__).resolve().parent / "data" / "codecontests_human"

# DeepMind CodeContests protobuf enum (`contest_problem.proto`):
#   0: UNKNOWN_LANGUAGE, 1: PYTHON (Python 2), 2: CPP, 3: PYTHON3, 4: JAVA
LANGUAGE_MAP: dict[Any, str] = {
    2: "cpp",
    "2": "cpp",
    "CPP": "cpp",
    "C++": "cpp",
    "cpp": "cpp",
    3: "python",
    "3": "python",
    "PYTHON3": "python",
    "python3": "python",
    "python": "python",
    4: "java",
    "4": "java",
    "JAVA": "java",
    "java": "java",
}

SUPPORTED_LANGS = ("cpp", "python", "java")
CF_PREFIX_RE = re.compile(r"^(\d+_[a-z]\d?)\b", re.IGNORECASE)
JAVA_PACKAGE_RE = re.compile(r"^\s*package\s+[\w.]+\s*;", re.MULTILINE)
JAVA_MAIN_RE = re.compile(r"\bpublic\s+class\s+Main\b")


def normalize_name(name: str) -> str:
    return " ".join((name or "").strip().lower().split())


def extract_cf_prefix(name: str) -> str | None:
    match = CF_PREFIX_RE.match((name or "").strip())
    return match.group(1).lower() if match else None


def normalize_code_for_hash(code: str) -> str:
    return code.replace("\r\n", "\n").replace("\r", "\n").strip()


def sha256_code(code: str) -> str:
    return hashlib.sha256(normalize_code_for_hash(code).encode("utf-8")).hexdigest()


def parse_csv_list(value: str) -> list[str]:
    return [item.strip() for item in value.split(",") if item.strip()]


def parse_split_ratios(value: str) -> tuple[float, float, float]:
    parts = [float(x.strip()) for x in value.split(",") if x.strip()]
    if len(parts) != 3 or any(x < 0 for x in parts) or sum(parts) <= 0:
        raise ValueError("--split-ratios must be 3 non-negative numbers like 0.7,0.15,0.15")
    total = sum(parts)
    return (parts[0] / total, parts[1] / total, parts[2] / total)


class ExclusionIndex:
    """Tracks excluded problems and code hashes to prevent any benchmark overlap."""

    def __init__(self) -> None:
        self.names: set[str] = set()
        self.cf_prefixes: set[str] = set()
        self.split_rows: set[tuple[str, int]] = set()
        self.code_hashes: set[str] = set()
        self.sources: list[str] = []

    def add_problem_name(self, name: str | None) -> None:
        if not name:
            return
        norm = normalize_name(name)
        if norm:
            self.names.add(norm)
        prefix = extract_cf_prefix(name)
        if prefix:
            self.cf_prefixes.add(prefix)

    def add_split_row(self, split: str | None, row_idx: Any) -> None:
        if split is None or row_idx is None:
            return
        try:
            self.split_rows.add((str(split).strip().lower(), int(row_idx)))
        except (TypeError, ValueError):
            pass

    def load_codecontests_180_dir(self, directory: Path) -> None:
        if not directory.exists():
            raise FileNotFoundError(
                f"Exclude directory not found: {directory}. "
                "Pass --exclude-dir with the correct path to codecontests-180."
            )
        provenance_path = directory / "provenance.json"
        if not provenance_path.is_file():
            raise FileNotFoundError(
                f"provenance.json not found in {directory}; cannot verify non-overlap."
            )
        provenance = json.loads(provenance_path.read_text(encoding="utf-8"))
        for prob in provenance.get("problems", []):
            self.add_problem_name(prob.get("codeContestsName"))
            self.add_split_row(prob.get("split"), prob.get("rowIdx"))
        for sample in provenance.get("samples", []):
            self.add_problem_name(sample.get("codeContestsName"))
            self.add_split_row(sample.get("split"), sample.get("rowIdx"))

        codes_dir = directory / "codes"
        code_files = 0
        if codes_dir.is_dir():
            for file_path in codes_dir.rglob("*"):
                if file_path.is_file():
                    text = file_path.read_text(encoding="utf-8", errors="replace")
                    if text.strip():
                        self.code_hashes.add(sha256_code(text))
                        code_files += 1
        self.sources.append(
            f"{directory} (problems={len(provenance.get('problems', []))}, code_files={code_files})"
        )

    def load_jsonl(self, path: Path) -> None:
        if not path.is_file():
            raise FileNotFoundError(f"Exclude JSONL file not found: {path}")
        rows = 0
        with path.open("r", encoding="utf-8") as fh:
            for line in fh:
                line = line.strip()
                if not line:
                    continue
                obj = json.loads(line)
                rows += 1
                self.add_problem_name(obj.get("problem_name") or obj.get("codeContestsName") or obj.get("name"))
                self.add_split_row(obj.get("source_split") or obj.get("split"), obj.get("row_idx"))
                if obj.get("code_sha256"):
                    self.code_hashes.add(str(obj["code_sha256"]))
                elif obj.get("code"):
                    self.code_hashes.add(sha256_code(str(obj["code"])))
        self.sources.append(f"{path} (rows={rows})")

    def is_problem_excluded(self, name: str, split: str, row_idx: int) -> bool:
        norm = normalize_name(name)
        if norm and norm in self.names:
            return True
        prefix = extract_cf_prefix(name)
        if prefix and prefix in self.cf_prefixes:
            return True
        if (split.strip().lower(), row_idx) in self.split_rows:
            return True
        return False


def iter_bucket_solutions(bucket_obj: Any) -> Iterable[tuple[int, str, str]]:
    """Yield (solution_index, normalized_language, source_code) from HF or dict schema."""
    if not bucket_obj:
        return
    if isinstance(bucket_obj, dict):
        # Standard HF deepmind/code_contests schema: {"language": [...], "solution": [...]}
        if "language" in bucket_obj and "solution" in bucket_obj:
            langs = bucket_obj.get("language") or []
            codes = bucket_obj.get("solution") or []
            for idx, (raw_lang, raw_code) in enumerate(zip(langs, codes)):
                lang = LANGUAGE_MAP.get(raw_lang)
                if lang and isinstance(raw_code, str):
                    yield idx, lang, raw_code
            return
        # Alternative map schema: {"CPP": [...], "PYTHON3": [...], "JAVA": [...]}
        for raw_lang, code_list in bucket_obj.items():
            lang = LANGUAGE_MAP.get(raw_lang)
            if not lang or not isinstance(code_list, list):
                continue
            for idx, raw_code in enumerate(code_list):
                if isinstance(raw_code, str):
                    yield idx, lang, raw_code
        return

    if isinstance(bucket_obj, list):
        for idx, item in enumerate(bucket_obj):
            if not isinstance(item, dict):
                continue
            lang = LANGUAGE_MAP.get(item.get("language"))
            raw_code = item.get("solution") or item.get("source")
            if lang and isinstance(raw_code, str):
                yield idx, lang, raw_code


def is_valid_code(
    code: str,
    lang: str,
    min_chars: int,
    max_chars: int,
    min_lines: int,
    max_bytes: int,
    java_main_only: bool,
) -> bool:
    if "\x00" in code:
        return False
    cleaned = code.replace("\r\n", "\n").replace("\r", "\n")
    stripped = cleaned.strip()
    if not stripped:
        return False
    if len(stripped) < min_chars or len(stripped) > max_chars:
        return False
    if len(stripped.encode("utf-8")) > max_bytes:
        return False
    non_empty_lines = [ln for ln in stripped.splitlines() if ln.strip()]
    if len(non_empty_lines) < min_lines:
        return False
    if lang == "java" and java_main_only:
        if JAVA_PACKAGE_RE.search(cleaned) or not JAVA_MAIN_RE.search(cleaned):
            return False
    return True


def iter_dataset_rows(
    dataset_name: str,
    splits: list[str],
    streaming: bool,
    local_parquet_dir: Path | None,
) -> Iterable[tuple[str, int, dict[str, Any]]]:
    try:
        from datasets import load_dataset
    except ModuleNotFoundError as exc:
        if exc.name == "datasets":
            raise RuntimeError(
                "Missing dependency `datasets`. Run `uv sync` in detector/finetune/."
            ) from exc
        raise

    if local_parquet_dir is not None:
        if not local_parquet_dir.is_dir():
            raise FileNotFoundError(f"Local parquet directory not found: {local_parquet_dir}")
        for split in splits:
            matched = [
                p for p in sorted(local_parquet_dir.rglob(f"*{split}*.parquet"))
                if ".cache" not in p.parts
            ]
            if not matched:
                print(f"[warn] No parquet files matching *{split}*.parquet under {local_parquet_dir}", file=sys.stderr)
                continue
            print(
                f"[info] Loading local split={split} from {len(matched)} parquet file(s) "
                f"(streaming={streaming})...",
                flush=True,
            )
            ds = load_dataset(
                "parquet",
                data_files={split: [str(p) for p in matched]},
                split=split,
                streaming=streaming,
            )
            for row_idx, row in enumerate(ds):
                yield split, row_idx, row
        return

    for split in splits:
        print(f"[info] Loading {dataset_name} split={split} (streaming={streaming})...", flush=True)
        ds = load_dataset(dataset_name, split=split, streaming=streaming)
        for row_idx, row in enumerate(ds):
            yield split, row_idx, row


def assign_problem_splits(
    problem_keys: list[str],
    ratios: tuple[float, float, float],
    seed: int,
) -> dict[str, str]:
    rng = random.Random(seed)
    shuffled = list(problem_keys)
    rng.shuffle(shuffled)
    n = len(shuffled)
    r_train, r_val, _ = ratios
    n_train = int(round(n * r_train))
    n_val = int(round(n * r_val))
    if n >= 3:
        n_train = max(1, min(n - 2, n_train))
        n_val = max(1, min(n - n_train - 1, n_val))
    assignment: dict[str, str] = {}
    for idx, key in enumerate(shuffled):
        if idx < n_train:
            assignment[key] = "train"
        elif idx < n_train + n_val:
            assignment[key] = "val"
        else:
            assignment[key] = "test"
    return assignment


def build_arg_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        description="Sample C++/Python/Java human solutions from CodeContests without overlapping codecontests-180."
    )
    parser.add_argument(
        "--dataset",
        default="deepmind/code_contests",
        help="Hugging Face dataset repo ID (default: deepmind/code_contests).",
    )
    parser.add_argument(
        "--local-parquet-dir",
        type=Path,
        default=None,
        help="Optional local directory containing CodeContests parquet shards (skips HF Hub download).",
    )
    parser.add_argument(
        "--splits",
        default="valid,test,train",
        help="Comma-separated CodeContests splits to scan in order (default: valid,test,train).",
    )
    parser.add_argument(
        "--streaming",
        action=argparse.BooleanOptionalAction,
        default=True,
        help="Stream parquet shards instead of downloading the full ~30GB train split (default: True).",
    )
    parser.add_argument(
        "--languages",
        default="cpp,python,java",
        help="Comma-separated target languages from {cpp,python,java} (default: cpp,python,java).",
    )
    parser.add_argument(
        "--max-problems",
        type=int,
        default=60,
        help="Number of distinct CodeContests problems to sample (default: 60).",
    )
    parser.add_argument(
        "--pool-factor",
        type=float,
        default=1.5,
        help="Collect up to max_problems * pool_factor candidate problems before shuffling (default: 1.5; set 1.0 for fastest scan).",
    )
    parser.add_argument(
        "--per-problem-correct",
        type=int,
        default=2,
        help="Correct solutions (`solutions`) to sample per (problem, language) (default: 2).",
    )
    parser.add_argument(
        "--per-problem-incorrect",
        type=int,
        default=1,
        help="Incorrect solutions (`incorrect_solutions`) to sample per (problem, language) (default: 1).",
    )
    parser.add_argument(
        "--require-all-languages",
        action=argparse.BooleanOptionalAction,
        default=True,
        help="Require each selected problem to have enough correct solutions in ALL target languages (default: True).",
    )
    parser.add_argument(
        "--min-cf-rating",
        type=int,
        default=800,
        help="Minimum Codeforces difficulty rating; set 0 to disable rating lower bound (default: 800).",
    )
    parser.add_argument(
        "--max-cf-rating",
        type=int,
        default=1800,
        help="Maximum Codeforces difficulty rating; set 0 to disable rating upper bound (default: 1800).",
    )
    parser.add_argument(
        "--allow-unrated",
        action="store_true",
        default=False,
        help="Allow problems with cf_rating == 0 (e.g. non-Codeforces problems) even when rating bounds are set.",
    )
    parser.add_argument(
        "--min-chars",
        type=int,
        default=80,
        help="Minimum non-whitespace-trimmed character length per solution (default: 80).",
    )
    parser.add_argument(
        "--max-chars",
        type=int,
        default=12000,
        help="Maximum character length per solution (default: 12000).",
    )
    parser.add_argument(
        "--min-lines",
        type=int,
        default=5,
        help="Minimum number of non-empty lines per solution (default: 5).",
    )
    parser.add_argument(
        "--max-bytes",
        type=int,
        default=50000,
        help="Maximum UTF-8 byte length per solution (default: 50000).",
    )
    parser.add_argument(
        "--java-main-only",
        action="store_true",
        default=False,
        help="Filter Java solutions to require `public class Main` and no `package` declaration.",
    )
    parser.add_argument(
        "--split-ratios",
        default="0.7,0.15,0.15",
        help="Problem-level train,val,test split ratios (default: 0.7,0.15,0.15).",
    )
    parser.add_argument(
        "--exclude-dir",
        type=Path,
        default=DEFAULT_EXCLUDE_DIR,
        help=f"Path to local codecontests-180 directory to exclude (default: {DEFAULT_EXCLUDE_DIR}).",
    )
    parser.add_argument(
        "--exclude-jsonl",
        type=Path,
        action="append",
        default=[],
        help="Additional JSONL file(s) whose problems/code hashes should also be excluded (repeatable).",
    )
    parser.add_argument(
        "--output-dir",
        type=Path,
        default=DEFAULT_OUTPUT_DIR,
        help=f"Output directory for sampled JSONL and manifest (default: {DEFAULT_OUTPUT_DIR}).",
    )
    parser.add_argument(
        "--seed",
        type=int,
        default=42,
        help="Deterministic random seed (default: 42).",
    )
    return parser


def main() -> int:
    args = build_arg_parser().parse_args()
    languages = [lang.lower() for lang in parse_csv_list(args.languages)]
    invalid_langs = [lang for lang in languages if lang not in SUPPORTED_LANGS]
    if not languages or invalid_langs:
        raise ValueError(f"Unsupported languages: {invalid_langs}. Choose from {SUPPORTED_LANGS}.")
    splits = parse_csv_list(args.splits)
    if not splits:
        raise ValueError("--splits must not be empty.")
    ratios = parse_split_ratios(args.split_ratios)
    if args.max_problems < 1:
        raise ValueError("--max-problems must be >= 1.")
    if args.per_problem_correct < 0 or args.per_problem_incorrect < 0:
        raise ValueError("Per-problem counts must be >= 0.")
    if args.per_problem_correct + args.per_problem_incorrect == 0:
        raise ValueError("At least one of --per-problem-correct or --per-problem-incorrect must be > 0.")

    exclusion = ExclusionIndex()
    exclusion.load_codecontests_180_dir(args.exclude_dir)
    for extra_jsonl in args.exclude_jsonl:
        exclusion.load_jsonl(extra_jsonl)

    print(
        f"[info] Loaded exclusions: {len(exclusion.names)} problem names, "
        f"{len(exclusion.cf_prefixes)} CF prefixes, {len(exclusion.split_rows)} split/row keys, "
        f"{len(exclusion.code_hashes)} code hashes.",
        flush=True,
    )

    pool_target = max(args.max_problems, int(round(args.max_problems * max(1.0, args.pool_factor))))
    candidates: list[dict[str, Any]] = []
    seen_problem_names: set[str] = set()
    seen_cf_prefixes: set[str] = set()
    scanned_rows = 0
    skipped_excluded = 0
    skipped_rating = 0
    skipped_insufficient = 0

    for split_name, row_idx, row in iter_dataset_rows(
        args.dataset, splits, args.streaming, args.local_parquet_dir
    ):
        scanned_rows += 1
        name = str(row.get("name") or "").strip()
        if not name:
            continue

        if exclusion.is_problem_excluded(name, split_name, row_idx):
            skipped_excluded += 1
            continue

        norm_name = normalize_name(name)
        cf_prefix = extract_cf_prefix(name)
        if norm_name in seen_problem_names or (cf_prefix and cf_prefix in seen_cf_prefixes):
            continue

        cf_rating = int(row.get("cf_rating") or 0)
        rating_enabled = args.min_cf_rating > 0 or args.max_cf_rating > 0
        if rating_enabled:
            if cf_rating == 0:
                if not args.allow_unrated:
                    skipped_rating += 1
                    continue
            else:
                if args.min_cf_rating > 0 and cf_rating < args.min_cf_rating:
                    skipped_rating += 1
                    continue
                if args.max_cf_rating > 0 and cf_rating > args.max_cf_rating:
                    skipped_rating += 1
                    continue

        correct_by_lang: dict[str, list[tuple[int, str, str]]] = {lang: [] for lang in languages}
        incorrect_by_lang: dict[str, list[tuple[int, str, str]]] = {lang: [] for lang in languages}
        local_hashes: set[str] = set()

        for bucket_name, target_map in (
            ("solutions", correct_by_lang),
            ("incorrect_solutions", incorrect_by_lang),
        ):
            if bucket_name == "solutions" and args.per_problem_correct == 0:
                continue
            if bucket_name == "incorrect_solutions" and args.per_problem_incorrect == 0:
                continue
            for sol_idx, lang, raw_code in iter_bucket_solutions(row.get(bucket_name)):
                if lang not in target_map:
                    continue
                if not is_valid_code(
                    raw_code,
                    lang,
                    args.min_chars,
                    args.max_chars,
                    args.min_lines,
                    args.max_bytes,
                    args.java_main_only,
                ):
                    continue
                code_norm = raw_code.replace("\r\n", "\n").replace("\r", "\n")
                digest = sha256_code(code_norm)
                if digest in exclusion.code_hashes or digest in local_hashes:
                    continue
                local_hashes.add(digest)
                target_map[lang].append((sol_idx, code_norm, digest))

        def lang_ready(lang: str) -> bool:
            ok_correct = len(correct_by_lang[lang]) >= args.per_problem_correct
            ok_incorrect = (
                args.per_problem_incorrect == 0
                or len(incorrect_by_lang[lang]) >= 1
            )
            return ok_correct and ok_incorrect

        if args.require_all_languages:
            if not all(lang_ready(lang) for lang in languages):
                skipped_insufficient += 1
                continue
        else:
            if not any(
                len(correct_by_lang[lang]) > 0 or len(incorrect_by_lang[lang]) > 0
                for lang in languages
            ):
                skipped_insufficient += 1
                continue

        seen_problem_names.add(norm_name)
        if cf_prefix:
            seen_cf_prefixes.add(cf_prefix)

        candidates.append({
            "problem_key": f"{split_name}:{row_idx}",
            "problem_name": name,
            "description": str(row.get("description") or "").strip(),
            "source_split": split_name,
            "row_idx": row_idx,
            "cf_rating": cf_rating,
            "cf_tags": list(row.get("cf_tags") or []),
            "correct_by_lang": correct_by_lang,
            "incorrect_by_lang": incorrect_by_lang,
        })

        if len(candidates) % 20 == 0 or len(candidates) == pool_target:
            print(
                f"[progress] scanned={scanned_rows}, candidates={len(candidates)}/{pool_target}, "
                f"excluded={skipped_excluded}",
                flush=True,
            )

        if len(candidates) >= pool_target:
            break

    if not candidates:
        raise RuntimeError(
            "No qualifying CodeContests problems found. Try relaxing --min-cf-rating / --max-cf-rating "
            "or --per-problem-correct / --require-all-languages."
        )

    rng = random.Random(args.seed)
    rng.shuffle(candidates)
    selected = candidates[: args.max_problems]
    if len(selected) < args.max_problems:
        print(
            f"[warn] Requested {args.max_problems} problems, but only {len(selected)} matched all filters.",
            file=sys.stderr,
        )

    split_map = assign_problem_splits([p["problem_key"] for p in selected], ratios, args.seed)

    problem_records: list[dict[str, Any]] = []
    sample_records: list[dict[str, Any]] = []
    global_hashes: set[str] = set()

    for p_idx, prob in enumerate(selected, start=1):
        problem_id = f"CC{p_idx:04d}"
        ds_split = split_map[prob["problem_key"]]
        # Final defensive overlap assertion
        if exclusion.is_problem_excluded(prob["problem_name"], prob["source_split"], prob["row_idx"]):
            raise RuntimeError(f"Overlap assertion failed for problem {prob['problem_name']}")

        problem_records.append({
            "problem_id": problem_id,
            "problem_name": prob["problem_name"],
            "source_split": prob["source_split"],
            "row_idx": prob["row_idx"],
            "cf_rating": prob["cf_rating"],
            "cf_tags": prob["cf_tags"],
            "dataset_split": ds_split,
            "description": prob["description"],
        })

        for lang in languages:
            lang_rng = random.Random(f"{args.seed}:{prob['problem_key']}:{lang}")
            for bucket_name, limit in (
                ("solutions", args.per_problem_correct),
                ("incorrect_solutions", args.per_problem_incorrect),
            ):
                if limit <= 0:
                    continue
                pool = list(
                    prob["correct_by_lang"][lang]
                    if bucket_name == "solutions"
                    else prob["incorrect_by_lang"][lang]
                )
                lang_rng.shuffle(pool)
                picked = 0
                for sol_idx, code_norm, digest in pool:
                    if digest in global_hashes or digest in exclusion.code_hashes:
                        continue
                    global_hashes.add(digest)
                    sample_id = f"H{len(sample_records) + 1:05d}"
                    sample_records.append({
                        "sample_id": sample_id,
                        "problem_id": problem_id,
                        "problem_name": prob["problem_name"],
                        "source_split": prob["source_split"],
                        "row_idx": prob["row_idx"],
                        "cf_rating": prob["cf_rating"],
                        "cf_tags": prob["cf_tags"],
                        "language": lang,
                        "bucket": bucket_name,
                        "solution_index": sol_idx,
                        "label": 0,
                        "label_name": "human",
                        "generator": "human_codecontests",
                        "dataset_split": ds_split,
                        "code_sha256": digest,
                        "code": code_norm,
                    })
                    picked += 1
                    if picked >= limit:
                        break

    args.output_dir.mkdir(parents=True, exist_ok=True)
    problems_path = args.output_dir / "problems.jsonl"
    samples_path = args.output_dir / "human_samples.jsonl"
    manifest_path = args.output_dir / "manifest.json"

    with problems_path.open("w", encoding="utf-8") as fh:
        for rec in problem_records:
            fh.write(json.dumps(rec, ensure_ascii=False) + "\n")

    with samples_path.open("w", encoding="utf-8") as fh:
        for rec in sample_records:
            fh.write(json.dumps(rec, ensure_ascii=False) + "\n")

    manifest = {
        "created_at": datetime.now(timezone.utc).isoformat(),
        "dataset": args.dataset,
        "local_parquet_dir": str(args.local_parquet_dir) if args.local_parquet_dir else None,
        "splits_scanned": splits,
        "languages": languages,
        "seed": args.seed,
        "filters": {
            "min_cf_rating": args.min_cf_rating,
            "max_cf_rating": args.max_cf_rating,
            "allow_unrated": args.allow_unrated,
            "require_all_languages": args.require_all_languages,
            "per_problem_correct": args.per_problem_correct,
            "per_problem_incorrect": args.per_problem_incorrect,
            "min_chars": args.min_chars,
            "max_chars": args.max_chars,
            "min_lines": args.min_lines,
            "max_bytes": args.max_bytes,
            "java_main_only": args.java_main_only,
        },
        "exclusions": {
            "sources": exclusion.sources,
            "excluded_problem_names": sorted(exclusion.names),
            "excluded_split_rows": sorted(list(exclusion.split_rows)),
            "excluded_code_hashes_count": len(exclusion.code_hashes),
            "skipped_excluded_rows": skipped_excluded,
        },
        "scan_stats": {
            "scanned_rows": scanned_rows,
            "skipped_rating": skipped_rating,
            "skipped_insufficient": skipped_insufficient,
            "candidate_pool_size": len(candidates),
        },
        "counts": {
            "problems_total": len(problem_records),
            "samples_total": len(sample_records),
            "problems_by_split": dict(Counter(r["dataset_split"] for r in problem_records)),
            "samples_by_language": dict(Counter(r["language"] for r in sample_records)),
            "samples_by_bucket": dict(Counter(r["bucket"] for r in sample_records)),
            "samples_by_split": dict(Counter(r["dataset_split"] for r in sample_records)),
            "samples_by_source_split": dict(Counter(r["source_split"] for r in sample_records)),
        },
        "files": {
            "problems": str(problems_path),
            "human_samples": str(samples_path),
        },
    }
    manifest_path.write_text(json.dumps(manifest, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")

    print("\n=== Sampling complete ===")
    print(f"Problems : {len(problem_records)} -> {problems_path}")
    print(f"Samples  : {len(sample_records)} -> {samples_path}")
    print(f"Manifest : {manifest_path}")
    print(f"By lang  : {manifest['counts']['samples_by_language']}")
    print(f"By bucket: {manifest['counts']['samples_by_bucket']}")
    print(f"By split : {manifest['counts']['samples_by_split']}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
