#!/usr/bin/env python3
"""Download DeepMind CodeContests parquet shards locally (with resume support).

By default, downloads all `valid` and `test` shards plus the first N `train` shards
(default N=5, ~4-5 GB, covering ~1,800+ problems — plenty for sampling 400-1,000
problems without downloading the full ~35 GB train split). Pass `--train-shards -1`
to download every shard in the dataset.
"""

from __future__ import annotations

import argparse
from pathlib import Path
import sys

DEFAULT_OUTPUT_DIR = Path(__file__).resolve().parent / "data" / "code_contests_parquet"


def build_arg_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        description="Download CodeContests parquet files locally for offline sampling and training."
    )
    parser.add_argument(
        "--dataset",
        default="deepmind/code_contests",
        help="Hugging Face dataset repo ID (default: deepmind/code_contests).",
    )
    parser.add_argument(
        "--splits",
        default="valid,test,train",
        help="Comma-separated splits to download from {valid,test,train} (default: valid,test,train).",
    )
    parser.add_argument(
        "--train-shards",
        type=int,
        default=5,
        help="How many `train` parquet shards to download; use -1 for ALL shards, 0 for none (default: 5).",
    )
    parser.add_argument(
        "--output-dir",
        type=Path,
        default=DEFAULT_OUTPUT_DIR,
        help=f"Local destination directory (default: {DEFAULT_OUTPUT_DIR}).",
    )
    parser.add_argument(
        "--dry-run",
        action="store_true",
        default=False,
        help="List which parquet files would be downloaded without downloading them.",
    )
    return parser


def main() -> int:
    args = build_arg_parser().parse_args()
    splits = [s.strip().lower() for s in args.splits.split(",") if s.strip()]
    if not splits:
        raise ValueError("--splits must not be empty.")

    try:
        from huggingface_hub import HfApi, snapshot_download
    except ImportError as exc:
        raise RuntimeError(
            "Missing dependency `huggingface_hub`. Install with: pip install -r requirements.txt"
        ) from exc

    api = HfApi()
    repo_files = sorted(
        f for f in api.list_repo_files(repo_id=args.dataset, repo_type="dataset")
        if f.endswith(".parquet")
    )
    if not repo_files:
        raise RuntimeError(f"No .parquet files found in dataset repo {args.dataset}.")

    selected: list[str] = []
    for split in splits:
        matched = [f for f in repo_files if f"/{split}-" in f or f.startswith(f"{split}-") or f"_{split}" in f]
        if split == "train":
            if args.train_shards == 0:
                matched = []
            elif args.train_shards > 0:
                matched = matched[: args.train_shards]
        selected.extend(matched)

    selected = sorted(dict.fromkeys(selected))
    if not selected:
        raise RuntimeError("No parquet files matched your --splits / --train-shards settings.")

    print(f"[info] Dataset : {args.dataset}")
    print(f"[info] Target  : {args.output_dir}")
    print(f"[info] Files ({len(selected)}):")
    for rel in selected:
        print(f"  - {rel}")

    if args.dry_run:
        print("[dry-run] No files downloaded.")
        return 0

    args.output_dir.mkdir(parents=True, exist_ok=True)
    snapshot_download(
        repo_id=args.dataset,
        repo_type="dataset",
        local_dir=str(args.output_dir),
        allow_patterns=selected,
    )
    print(f"\n[done] Downloaded {len(selected)} parquet file(s) to {args.output_dir}")
    print(
        "Next step: pass `--local-parquet-dir "
        f'"{args.output_dir}"` to `finetune/sample_codecontests.py`.'
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
