# Model provenance

This service runs CodeEval's locally fine-tuned **ModernBERT-base binary code classifier**,
following the detection methodology and resource suite of
[Droid](https://aclanthology.org/2025.emnlp-main.1593/) (`arXiv:2507.10583`,
by Daniil Orel, Indraneil Paul, Iryna Gurevych, and Preslav Nakov).

Models and training datasets are not committed to this repository.

| Artifact | Source | License | Role |
| --- | --- | --- | --- |
| Base bidirectional encoder | [answerdotai/ModernBERT-base](https://huggingface.co/answerdotai/ModernBERT-base) (`8949b909ec900327062f0ebf497f51aef5e6f0c8`) | Apache-2.0 | Backbone fine-tuned directly into a binary classifier |
| Training dataset | [project-droid/DroidCollection](https://huggingface.co/datasets/project-droid/DroidCollection) | Apache-2.0 | Full multi-language, multi-model code corpus mapped to binary (`0=HUMAN`, `1=AI`) |
| External zero-shot baseline (optional) | [project-droid/DroidDetect-Base-Binary](https://huggingface.co/project-droid/DroidDetect-Base-Binary) (`4328ba9443dd870cf7b645571ab9a96e5eed4c2a`) | Apache-2.0 | Retained only for backward-compatible offline baseline comparison |

## Architecture & calibration

- Architecture: `ModernBERT-base` -> masked mean pooling -> `Linear(768, 256)` -> `ReLU` -> `Linear(256, 2)`.
- Training objective: Cross-Entropy (with label smoothing and automatic class balancing)
  plus `0.1 * BatchHardSoftMarginTripletLoss` on L2-normalized projected embeddings.
- Calibration: Post-hoc scalar Temperature Scaling (`calibration.json`, $T > 0$) fitted on
  the validation split and automatically applied by `engine.py` (`softmax(logits / T)[1]`).
- Class convention: `0 = HUMAN_GENERATED`, `1 = AI_GENERATED` (merging machine-generated,
  machine-refined, and adversarial machine-generated code).

## CodeEval inference contract

CodeEval uses at most 512 tokens including special tokens per window, a 64 content
token overlap, and a weighted average based on newly covered tokens. Over-limit inputs
fail explicitly instead of silently truncating. Raw source, comments, docstrings, blank
lines, and original offsets are retained. Runtime stays float32, one request and window
at a time, with SDPA attention and offline local loading.

All detection scores serve solely as review-prioritization signals for instructors and
never automatically deduct grades.
