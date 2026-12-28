# DroidDetect 领域微调完整流程（RTX 4060 Windows 适用）

本目录提供从 **CodeContests 本地下载 → 三语言人工样本抽取（与本地 180 份零重合）→ 多模型 AI 正样本生成 → 原版基线评测 → RTX 4060 LoRA 微调与温度校准 → 对照验证** 的完整流水线。

## 文件说明

| 脚本 | 作用 |
| --- | --- |
| `download_codecontests.py` | 按需下载 `deepmind/code_contests` parquet 分片到本地（断点续传、支持镜像、默认只下 `valid`+`test`+前 5 个 `train` 分片约 4–5 GB） |
| `sample_codecontests.py` | 抽取 C++ / Python 3 / Java 真实人类解法（含正确与错误解），四重去重确保与 `codecontests-180` 零重合，按**题号**切分 `train / val / test` |
| `generate_ai_samples.py` | 读取 `problems.jsonl`，使用 **4 个 Seen 模型家族 + 2 个 Unseen 模型家族**与 **3 种防作弊风格**并发生成 AI 正样本（支持断点续跑、自动合并 `train/val/test.jsonl`） |
| `eval_baseline.py` | 离线批量评测脚本（支持 Docker `--mode http` 或本地 PyTorch `--mode local`，支持 `--use-model-calibration`），输出 `summary.md` / `summary.json` |
| `train_lora.py` | RTX 4060 8GB 显存友好 LoRA 微调 + Label Smoothing + 验证集 Temperature Scaling 校准 + 导出可直接接入 `detector/engine.py` 的合并权重 |

---

## 一、Windows 环境准备（RTX 4060）

在 Windows PowerShell 进入 `SourceCode\detector` 目录：

```powershell
python -m venv .venv
.venv\Scripts\Activate.ps1

# 1. 先装 CUDA 12.4 版 PyTorch（确保启用 RTX 4060 GPU）
pip install torch==2.6.0 --index-url https://download.pytorch.org/whl/cu124

# 2. 再装基础推理依赖与微调依赖
pip install -r requirements.txt
pip install -r finetune/requirements-finetune.txt

# 3. 验证 GPU 可用（应输出 True 和 RTX 4060）
python -c "import torch; print(torch.cuda.is_available(), torch.cuda.get_device_name(0) if torch.cuda.is_available() else 'CPU')"

# 4. 国内设置 Hugging Face 镜像
$env:HF_ENDPOINT="https://hf-mirror.com"
```

---

## 二、第 1 步：下载 CodeContests parquet 到本地

```powershell
# 默认下载 valid + test + 前 5 个 train 分片（约 4-5 GB，覆盖约 1,800+ 题，足够抽 400-1,000 题）
# 如需全量下载（约 35 GB），把 --train-shards 5 改为 -1
python finetune/download_codecontests.py `
  --splits valid,test,train `
  --train-shards 5 `
  --output-dir finetune/data/code_contests_parquet
```

---

## 三、第 2 步：离线抽取 C++ / Python / Java 人类样本（与本地 180 份零重合）

```powershell
# 抽取 400 道题 × 3 语言 × (2 正确 + 1 错误) ≈ 3,600 份纯人工样本
python finetune/sample_codecontests.py `
  --local-parquet-dir finetune/data/code_contests_parquet `
  --languages cpp,python,java `
  --max-problems 400 `
  --per-problem-correct 2 `
  --per-problem-incorrect 1 `
  --min-cf-rating 800 `
  --max-cf-rating 1800 `
  --output-dir finetune/data/codecontests_human_400
```

---

## 四、第 3 步：生成多模型 AI 正样本并自动合并 `train / val / test`

默认自动读取 `../server/config.yaml` 中的 `deepseek.base_url` 与 `deepseek.api_key`（也可通过环境变量 `$env:MAAS_BASE_URL` / `$env:MAAS_API_KEY` 覆盖，**无需把密钥写进命令行**）。

- **Seen 模型（训练/验证 + 测试 Seen）**：`deepseek-v4.1-flash-1214`, `qwen3-coder-flash`, `ZHIPU/GLM-5.3-Flash`, `kimi/kimi-k2.7-code-highspeed`
- **Unseen 模型（仅测试集）**：`MiniMax/MiniMax-M4`, `stepfun/step-5`

```powershell
# 建议先跑 20 条冒烟测试，确认 6 个模型都能正常返回代码：
python finetune/generate_ai_samples.py `
  --problems finetune/data/codecontests_human_400/problems.jsonl `
  --human-samples finetune/data/codecontests_human_400/human_samples.jsonl `
  --output-dir finetune/data/codecontests_dataset_400 `
  --concurrency 6 `
  --limit-tasks 20 `
  --skip-merge

# 冒烟通过后去掉 --limit-tasks 和 --skip-merge 跑全量（支持随时中断、重跑自动续传）：
python finetune/generate_ai_samples.py `
  --problems finetune/data/codecontests_human_400/problems.jsonl `
  --human-samples finetune/data/codecontests_human_400/human_samples.jsonl `
  --output-dir finetune/data/codecontests_dataset_400 `
  --concurrency 6
```

完成后会在 `finetune/data/codecontests_dataset_400/` 生成：
- `train.jsonl` / `val.jsonl` / `test.jsonl`（严格按题号隔离）
- `merged_manifest.json`（各切分数量与模型分布统计）

---

## 五、第 4 步：跑原版 `DroidDetect-Base-Binary` 零样本基线（微调前）

```powershell
python finetune/eval_baseline.py `
  --mode local `
  --device auto `
  --download-if-missing `
  --model-dir finetune/models/droiddetect-base `
  --input finetune/data/codecontests_dataset_400/test.jsonl `
  --output-dir finetune/outputs/eval_base_droiddetect
```

> 若已启动 Docker 的 `droiddetect` 容器，也可改为 `--mode http --api-url http://localhost:8010 --config ../server/config.yaml`。

---

## 六、第 5 步：RTX 4060 LoRA 微调 + 温度校准（两组对照实验）

### 实验组 A（本文方案）：基于 `DroidDetect-Base-Binary` 领域自适应 LoRA 微调

```powershell
python finetune/train_lora.py `
  --data-dir finetune/data/codecontests_dataset_400 `
  --base-mode droiddetect `
  --base-model-dir finetune/models/droiddetect-base `
  --download-if-missing `
  --finetune-mode lora `
  --lora-r 16 `
  --lora-alpha 32 `
  --epochs 3 `
  --batch-size 8 `
  --grad-accum 4 `
  --lr 5e-5 `
  --head-lr 1e-4 `
  --label-smoothing 0.05 `
  --output-dir finetune/outputs/droiddetect_lora_v1
```

### 对照组 B（论文消融基线）：基于通用 `ModernBERT-base` 从头微调

```powershell
python finetune/train_lora.py `
  --data-dir finetune/data/codecontests_dataset_400 `
  --base-mode modernbert `
  --finetune-mode lora `
  --lora-r 16 `
  --lora-alpha 32 `
  --epochs 3 `
  --batch-size 8 `
  --grad-accum 4 `
  --lr 1e-4 `
  --head-lr 2e-4 `
  --label-smoothing 0.05 `
  --output-dir finetune/outputs/modernbert_lora_v1
```

训练完成后会在各自输出目录生成：
- `train_summary.md` / `train_summary.json`（含验证集温度缩放前后 NLL/ECE、测试集 Overall / Seen vs Unseen / 分语言 / 分模型全套论文表格）
- `exported_model/`（已将 LoRA 合并回 `pytorch_model.bin`，可直接用 `eval_baseline.py` 复验或部署到 CodeEval）

---

## 七、第 6 步：用统一推理引擎复验导出权重（确认零差异）

```powershell
python finetune/eval_baseline.py `
  --mode local `
  --device auto `
  --model-dir finetune/outputs/droiddetect_lora_v1/exported_model `
  --use-model-calibration `
  --input finetune/data/codecontests_dataset_400/test.jsonl `
  --output-dir finetune/outputs/eval_finetuned_droiddetect
```

把最终的 `eval_base_droiddetect/summary.md`、`droiddetect_lora_v1/train_summary.md` 和 `modernbert_lora_v1/train_summary.md` 对照整理，就是毕业论文第 6 章里非常完整的一组实验数据。
