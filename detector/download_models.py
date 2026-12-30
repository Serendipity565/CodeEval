"""Offline preflight check for mounted ModernBERT-large weights in /models."""

import json

from model_sources import CHECKPOINT_REPO
from settings import load_settings


def download(settings=None):
    settings = settings or load_settings()
    if not settings.local_enabled:
        print("DeepSeek detection selected; local model verification skipped.", flush=True)
        return
    root = settings.model_dir
    required = [
        root / "manifest.json",
        root / "encoder" / "config.json",
        root / "droiddetect" / "config.json",
        root / "droiddetect" / "pytorch_model.bin",
        root / "droiddetect" / "tokenizer.json",
    ]
    missing = [str(p) for p in required if not (p.is_file() and p.stat().st_size > 0)]
    if missing:
        raise RuntimeError(
            "Local ModernBERT-large model artifacts are missing or empty in "
            f"{root}: {', '.join(missing)}. Ensure ./detector/models contains the exported checkpoint."
        )

    manifest = json.loads((root / "manifest.json").read_text(encoding="utf-8"))
    enc_info = manifest.get("encoder") or {}
    ckpt_info = manifest.get("checkpoint") or {}
    enc_repo = str(enc_info.get("repo") or "")
    enc_rev = str(enc_info.get("revision") or "")
    ckpt_repo = str(ckpt_info.get("repo") or "")
    ckpt_rev = str(ckpt_info.get("revision") or "")
    if ckpt_repo != CHECKPOINT_REPO or not enc_rev or not ckpt_rev:
        raise RuntimeError(
            f"Unexpected model manifest in {root}: expected checkpoint.repo={CHECKPOINT_REPO!r} "
            f"with non-empty encoder/checkpoint revisions, got repo={ckpt_repo!r}."
        )

    ckpt_cfg = json.loads((root / "droiddetect" / "config.json").read_text(encoding="utf-8"))
    if ckpt_cfg.get("num_classes") != 2:
        raise RuntimeError("Expected a binary (num_classes=2) ModernBERT-large checkpoint.")
    enc_cfg = json.loads((root / "encoder" / "config.json").read_text(encoding="utf-8"))
    hidden_size = enc_cfg.get("hidden_size")

    cal_note = ""
    cal_path = root / "calibration.json"
    if cal_path.is_file():
        cal = json.loads(cal_path.read_text(encoding="utf-8"))
        if cal.get("temperature"):
            cal_note = f", T={float(cal['temperature']):.6f}"

    print(
        f"Local ModernBERT-large checkpoint verified ({ckpt_repo}: {ckpt_rev}, "
        f"encoder={enc_repo or 'unknown'}, hidden_size={hidden_size}{cal_note}); offline ready.",
        flush=True,
    )


if __name__ == "__main__":
    download()
