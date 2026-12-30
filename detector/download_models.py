"""Verify local ModernBERT-large weights in /models, or download from Hugging Face if missing."""

import json
import os
from pathlib import Path
import time
import urllib.parse
import urllib.request

from model_sources import CHECKPOINT_REPO, HF_MODEL_REPO, HF_MODEL_REVISION, MODEL_FILES
from settings import load_settings

REQUIRED_LOCAL_FILES = (
    "manifest.json",
    "encoder/config.json",
    "droiddetect/config.json",
    "droiddetect/pytorch_model.bin",
    "droiddetect/tokenizer.json",
)


def _check_local_model(root: Path):
    """Return summary dict if a valid local ModernBERT-large checkpoint exists, else None."""
    if not all((root / rel).is_file() and (root / rel).stat().st_size > 0 for rel in REQUIRED_LOCAL_FILES):
        return None
    try:
        manifest = json.loads((root / "manifest.json").read_text(encoding="utf-8"))
        enc_info = manifest.get("encoder") or {}
        ckpt_info = manifest.get("checkpoint") or {}
        enc_repo = str(enc_info.get("repo") or "")
        enc_rev = str(enc_info.get("revision") or "")
        ckpt_repo = str(ckpt_info.get("repo") or "")
        ckpt_rev = str(ckpt_info.get("revision") or "")
        if ckpt_repo != CHECKPOINT_REPO or not enc_rev or not ckpt_rev:
            return None
        ckpt_cfg = json.loads((root / "droiddetect" / "config.json").read_text(encoding="utf-8"))
        if ckpt_cfg.get("num_classes") != 2:
            return None
        enc_cfg = json.loads((root / "encoder" / "config.json").read_text(encoding="utf-8"))
        temp = None
        cal_path = root / "calibration.json"
        if cal_path.is_file():
            cal = json.loads(cal_path.read_text(encoding="utf-8"))
            if cal.get("temperature"):
                temp = float(cal["temperature"])
        return {
            "encoder_repo": enc_repo,
            "checkpoint_repo": ckpt_repo,
            "checkpoint_revision": ckpt_rev,
            "hidden_size": enc_cfg.get("hidden_size"),
            "temperature": temp,
        }
    except (OSError, ValueError, TypeError):
        return None


def _direct_download_file(repo_id: str, revision: str, rel_path: str, dest: Path, max_retries: int = 4) -> None:
    """Resumable HTTP GET fallback for mirrors (e.g. hf-mirror.com) that omit ETag headers."""
    endpoint = (os.environ.get("HF_ENDPOINT") or "https://huggingface.co").strip().rstrip("/")
    token = (os.environ.get("HF_TOKEN") or os.environ.get("HUGGING_FACE_HUB_TOKEN") or "").strip()
    encoded = "/".join(urllib.parse.quote(part, safe="") for part in rel_path.split("/"))
    url = f"{endpoint}/{repo_id}/resolve/{urllib.parse.quote(revision, safe='')}/{encoded}"

    dest.parent.mkdir(parents=True, exist_ok=True)
    part_path = dest.with_suffix(dest.suffix + ".part")

    for attempt in range(1, max_retries + 1):
        existing = part_path.stat().st_size if part_path.is_file() else 0
        headers = {"User-Agent": "codeeval-detector-init/1.0"}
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
                        if now - last_log >= 3.0:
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
            if dest.suffix == ".json":
                json.loads(part_path.read_text(encoding="utf-8"))
            part_path.replace(dest)
            print(f"  [ok] {rel_path} ({dest.stat().st_size / (1024 * 1024):.2f} MB)", flush=True)
            return
        except Exception as exc:
            if attempt >= max_retries:
                raise RuntimeError(f"Failed to download {url}: {exc}") from exc
            wait = min(30, 2 ** attempt)
            print(f"  [retry {attempt}/{max_retries}] {rel_path} failed ({exc}); retrying in {wait}s...", flush=True)
            time.sleep(wait)


def _download_from_hub(repo_id: str, revision: str, root: Path) -> None:
    root.mkdir(parents=True, exist_ok=True)
    # Sanitize empty env vars before importing huggingface_hub.
    for key in ("HF_ENDPOINT", "HF_TOKEN", "HUGGING_FACE_HUB_TOKEN"):
        if key in os.environ and not os.environ[key].strip():
            os.environ.pop(key, None)

    print(f"Local weights missing in {root}; downloading {repo_id}@{revision} from Hugging Face...", flush=True)
    try:
        from huggingface_hub import snapshot_download
        snapshot_download(
            repo_id=repo_id,
            revision=revision,
            local_dir=str(root),
            allow_patterns=list(MODEL_FILES),
        )
    except Exception as exc:
        print(
            f"huggingface_hub download failed ({type(exc).__name__}: {exc}); "
            "falling back to direct resumable HTTP download...",
            flush=True,
        )
        for rel_path in MODEL_FILES:
            dest = root / rel_path
            if dest.is_file() and dest.stat().st_size > 0:
                continue
            _direct_download_file(repo_id, revision, rel_path, dest)


def download(settings=None):
    settings = settings or load_settings()
    if not settings.local_enabled:
        print("DeepSeek detection selected; local model check/download skipped.", flush=True)
        return

    root = settings.model_dir
    info = _check_local_model(root)
    if info is not None:
        cal_note = f", T={info['temperature']:.6f}" if info["temperature"] else ""
        print(
            f"Local ModernBERT-large checkpoint found ({info['checkpoint_repo']}: {info['checkpoint_revision']}, "
            f"encoder={info['encoder_repo'] or 'unknown'}, hidden_size={info['hidden_size']}{cal_note}); "
            "using local files without network download.",
            flush=True,
        )
        return

    repo_id = (os.environ.get("CODEEVAL_MODEL_REPO") or HF_MODEL_REPO).strip()
    revision = (os.environ.get("CODEEVAL_MODEL_REVISION") or HF_MODEL_REVISION).strip()
    _download_from_hub(repo_id, revision, root)

    info = _check_local_model(root)
    if info is None:
        raise RuntimeError(
            f"Downloaded ModernBERT-large artifacts in {root} from {repo_id}@{revision} are incomplete or invalid."
        )
    cal_note = f", T={info['temperature']:.6f}" if info["temperature"] else ""
    print(
        f"ModernBERT-large checkpoint ready ({info['checkpoint_repo']}: {info['checkpoint_revision']}, "
        f"encoder={info['encoder_repo'] or 'unknown'}, hidden_size={info['hidden_size']}{cal_note}).",
        flush=True,
    )


if __name__ == "__main__":
    download()
