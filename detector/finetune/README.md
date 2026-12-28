# DroidDetect 领域微调完整流程（`uv` + Windows RTX 4060）

本目录已通过 `pyproject.toml` + `.python-version` 配置好 `uv` 独立环境（自动安装独立 Python 3.11，并在 Windows/Linux 上自动拉取 CUDA 12.4 版 `torch==2.6.0`，完全不碰系统原生 Python）。

## 文件说明

| 文件 | 作用 |
| --- | --- |
| `pyproject.toml` / `.python-version` | `uv` 独立环境配置（锁定 Python 3.11 + CUDA 12.4 PyTorch + 微调依赖） |
| `download_codecontests.py` | 按需下载 `deepmind/code_contests` parquet 分片到本地（断点续传、支持镜像、默认只下 `valid`+`test`+前 5 个 `train` 分片约 4–5 GB） |
| `sample_codecontests.py` | 抽取 C++ / Python 3 / Java 真实人类解法（含正确与错误解），四重去重确保与 `codecontests-180` 零重合，按**题号**切分 `train / val / test` |
| `generate_ai_samples.py` | 读取 `problems.jsonl`，使用 **4 个 Seen 模型家族 + 2 个 Unseen 模型家族**与 **3 种防作弊风格**并发生成 AI 正样本（支持断点续跑、自动合并 `train/val/test.jsonl`） |
| `eval_baseline.py` | 离线批量评测脚本（支持 Docker `--mode http` 或本地 PyTorch `--mode local`，支持 `--use-model-calibration`），输出 `summary.md` / `summary.json` |
| `train_lora.py` | RTX 4060 8GB 显存友好 LoRA 微调 + Label Smoothing + 验证集 Temperature Scaling 校准 + 导出可直接接入 `detector/engine.py` 的合并权重 |

---

## 一、Windows `uv` 一键环境准备（无需装系统 Python）

在 Windows PowerShell 中执行：

```powershell
# 1. 安装 uv（只需安装一次；装完如提示需重开终端，重开一个 PowerShell 即可）
powershell -ExecutionPolicy ByPass -c "irm https://astral.sh/uv/install.ps1 | iex"

# 2. 进入 finetune 目录
cd SourceCode\detector\finetune

# 3. 一键自动下载独立 Python 3.11 + CUDA 12.4 PyTorch + 全部依赖
uv sync

# 4. 验证 RTX 4060 CUDA 可用（应输出 True 和你的 RTX 4060 显卡名）
uv run python -c "import torch; print(torch.cuda.is_available(), torch.cuda.get_device_name(0) if torch.cuda.is_available() else 'CPU')"

# 5. 国内拉取 Hugging Face 数据集与权重建议先设镜像
$env:HF_ENDPOINT="https://hf-mirror.com"
```

> 如果 PyPI 装普通包较慢，执行 `uv sync` 前可顺手设一个国内 PyPI 镜像：
> `$env:UV_DEFAULT_INDEX="https://pypi.tuna.tsinghua.edu.cn/simple"`（不影响 `pyproject.toml` 里单独显式指定的 PyTorch CUDA 12.4 源）。

---

## 二、第 1 步：下载 CodeContests parquet 到本地

以下所有命令都在 `SourceCode\detector\finetune` 目录下执行，统一用 `uv run python ...`，无需手动激活虚拟环境：

```powershell
# 默认下载 valid + test + 前 5 个 train 分片（约 4-5 GB，覆盖约 1,800+ 题，足够抽 400-1,000 题）
# 如需全量下载（约 35 GB），把 --train-shards 5 改为 -1
uv run python download_codecontests.py `
  --splits valid,test,train `
  --train-shards 5 `
  --output-dir data/code_contests_parquet
```

---

## 三、第 2 步：离线抽取 C++ / Python / Java 人类样本（与本地 180 份零重合）

```powershell
# 抽取 400 道题 × 3 语言 × (2 正确 + 1 错误) ≈ 3,600 份纯人工样本
uv run python sample_codecontests.py `
  --local-parquet-dir data/code_contests_parquet `
  --languages cpp,python,java `
  --max-problems 400 `
  --per-problem-correct 2 `
  --per-problem-incorrect 1 `
  --min-cf-rating 800 `
  --max-cf-rating 1800 `
  --output-dir data/codecontests_human_400
```

---

## 四、第 3 步：生成多模型 AI 正样本并自动合并 `train / val / test`

脚本默认自动读取 `../../server/config.yaml` 中的 `deepseek.base_url` 与 `deepseek.api_key`（也可通过 `$env:MAAS_BASE_URL` / `$env:MAAS_API_KEY` 覆盖）。

- **Seen 模型（训练/验证 + 测试 Seen，4 个家族最新代）**：`deepseek-v4.1-flash-1214`, `qwen4-35b-a3b`, `glm-5.4`, `kimi-k3.1-pro`
- **Unseen 模型（仅测试集）**：`MiniMax-M2.5`, `deepseek-v4-pro`

```powershell
# 先跑 12 条冒烟测试，确认 4 个 Seen 新模型都能正常返回代码：
uv run python generate_ai_samples.py `
  --problems data/codecontests_human_400/problems.jsonl `
  --human-samples data/codecontests_human_400/human_samples.jsonl `
  --output-dir data/codecontests_dataset_400 `
  --temperature 1.0 `
  --max-tokens 12288 `
  --timeout 180 `
  --concurrency 12 `
  --limit-tasks 12 `
  --skip-merge

# 冒烟通过后跑全量（支持随时中断、重跑自动续传，跑完自动生成 train/val/test.jsonl）：
uv run python generate_ai_samples.py `
  --problems data/codecontests_human_400/problems.jsonl `
  --human-samples data/codecontests_human_400/human_samples.jsonl `
  --output-dir data/codecontests_dataset_400 `
  --temperature 1.0 `
  --max-tokens 12288 `
  --timeout 180 `
  --concurrency 12
```

---

## 五、第 4 步：跑原版 `DroidDetect-Base-Binary` 零样本基线（微调前）

```powershell
uv run python eval_baseline.py `
  --mode local `
  --device auto `
  --download-if-missing `
  --model-dir models/droiddetect-base `
  --input data/codecontests_dataset_400/test.jsonl `
  --output-dir outputs/eval_base_droiddetect
```

> 若 Windows 上已启动 Docker 的 `droiddetect` 容器，也可改为 `--mode http --api-url http://localhost:8010`（自动读 `../../server/config.yaml`）。

---

## 六、第 5 步：RTX 4060 LoRA 微调 + 温度校准（两组对照实验）

### 实验组 A（本文方案）：基于 `DroidDetect-Base-Binary` 领域自适应 LoRA 微调

```powershell
uv run python train_lora.py `
  --data-dir data/codecontests_dataset_400 `
  --base-mode droiddetect `
  --base-model-dir models/droiddetect-base `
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
  --output-dir outputs/droiddetect_lora_v1
```

### 对照组 B（论文消融基线）：基于通用 `ModernBERT-base` 从头微调

```powershell
uv run python train_lora.py `
  --data-dir data/codecontests_dataset_400 `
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
  --output-dir outputs/modernbert_lora_v1
```

---

## 七、第 6 步：用统一推理引擎复验导出权重

```powershell
uv run python eval_baseline.py `
  --mode local `
  --device auto `
  --model-dir outputs/droiddetect_lora_v1/exported_model `
  --use-model-calibration `
  --input data/codecontests_dataset_400/test.jsonl `
  --output-dir outputs/eval_finetuned_droiddetect
```
