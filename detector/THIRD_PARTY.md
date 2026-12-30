# Model provenance

This service runs CodeEval's locally fine-tuned **ModernBERT-large binary code classifier**
(`modernbert-binary-20261230-31e1f6b9a20c`), following the detection methodology and
resource suite of [Droid](https://aclanthology.org/2025.emnlp-main.1593/)
(`arXiv:2507.10583`, by Daniil Orel, Indraneil Paul, Iryna Gurevych, and Preslav Nakov).

Model weight binaries (`detector/models/`) and training datasets are not committed to this
repository. Docker Compose mounts `./detector/models` into `/models` (read-only for the
inference service): `model-init` reuses local files offline whenever present and
automatically downloads [`Serendipity565/codeeval-modernbert-large-binary`](https://huggingface.co/Serendipity565/codeeval-modernbert-large-binary)
from Hugging Face on a fresh machine.

| Artifact | Source | License | Role |
| --- | --- | --- | --- |
| Fine-tuned checkpoint | [Serendipity565/codeeval-modernbert-large-binary](https://huggingface.co/Serendipity565/codeeval-modernbert-large-binary) (`modernbert-binary-20261230-31e1f6b9a20c`) | Apache-2.0 | CodeEval's fine-tuned & temperature-calibrated (`T=0.764778`) ModernBERT-large binary code detector |
| Base bidirectional encoder | [answerdotai/ModernBERT-large](https://huggingface.co/answerdotai/ModernBERT-large) (`45bb4654a4d5aaff24dd11d4781fa46d39bf8c13`) | Apache-2.0 | Backbone fine-tuned directly into a 395M-parameter binary classifier |
| Training dataset | [project-droid/DroidCollection](https://huggingface.co/datasets/project-droid/DroidCollection) | Apache-2.0 | Full multi-language, multi-model code corpus mapped to binary (`0=HUMAN`, `1=AI`; 845,512 train / 105,787 val / 105,820 test) |

## Architecture, training & calibration

- Architecture: `ModernBERT-large` (`hidden_size=1024`, 28 layers, 395,044,610 params) -> masked mean pooling -> `Linear(1024, 256)` -> `ReLU` -> `Linear(256, 2)`.
- Training objective: Full-parameter fine-tuning (`bf16`, effective batch size 64, `lr=3e-5`, `head_lr=1e-4`, 5 epochs; best checkpoint at Epoch 4 / Step 52,000) optimizing Cross-Entropy (`label_smoothing=0.05`, automatic class weight `human=1.122, ai=1.000`) plus `0.1 * BatchHardSoftMarginTripletLoss` on L2-normalized projected embeddings.
- Calibration: Post-hoc scalar Temperature Scaling (`calibration.json`, $T = 0.764778$) fitted on the full 105,787-row validation split (Val NLL `0.0733 -> 0.0652`, Val ECE `0.0183 -> 0.0058`) and automatically applied by `engine.py` (`softmax(logits / T)[1]`).
- Full held-out test set (105,820 rows, calibrated `T = 0.765`): Accuracy `98.25%`, Macro-F1 `98.25%`, ROC-AUC `0.9969`, Human FPR `1.18%` (`>=80%` `0.90%`, `>=95%` `0.61%`), AI Recall `97.75%`, ECE(10-bin) `0.0061` (down from `0.0178` uncalibrated). See [ModernBERT-large training report](../docs/reports/modernbert_large_binary_v1/train_summary.md).
- Class convention: `0 = HUMAN_GENERATED`, `1 = AI_GENERATED` (merging machine-generated,
  machine-refined, and adversarial machine-generated code).

## CodeEval inference contract

CodeEval uses at most 512 tokens including special tokens per window, a 64 content
token overlap, and a weighted average based on newly covered tokens. Over-limit inputs
fail explicitly instead of silently truncating. Raw source, comments, docstrings, blank
lines, and original offsets are retained. Runtime stays float32, one request and window
at a time, with SDPA attention and offline local loading (~2 GB VRAM on GPU).

All detection scores serve solely as review-prioritization signals for instructors and
never automatically deduct grades.
