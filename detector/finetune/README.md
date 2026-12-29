# ModernBERT-base 二分类代码检测微调流程（参考 arXiv:2507.10583，`uv` + RTX 4060）

本目录参考 *Droid: A Resource Suite for AI-Generated Code Detection*（EMNLP 2025，[arXiv:2507.10583](https://arxiv.org/abs/2507.10583)），**直接从 `answerdotai/ModernBERT-base` 从头微调二分类代码检测器**（不再使用第三方预微调的 `project-droid/DroidDetect-Base*` 权重）：

- **模型结构**：`answerdotai/ModernBERT-base` → Masked Mean Pooling → `Linear(768, 256)` → `ReLU` → `Linear(256, 2)`
- **联合损失函数**：
  $$\mathcal{L} = \mathcal{L}_{\text{CE}}(\text{auto\_class\_weight},\ \text{label\_smoothing}=0.05) + 0.1 \cdot \mathcal{L}_{\text{BatchHardSoftMarginTriplet}}$$
- **后校准**：在独立验证集上通过 L-BFGS 拟合标量温度 $T > 0$（Temperature Scaling）最小化 NLL 与 ECE，并写入 `exported_model/calibration.json` 供 `detector/engine.py` 自动加载。
- **全量数据低内存支持**：流式读取 Parquet + DataLoader 在线分词 + 动态对齐 padding + `bf16` 混合精度 + 梯度检查点 + 断点续训，适配单张 RTX 4060（8GB 显存）跑完完整 `project-droid/DroidCollection`（约 105 万条样本）。

---

## 文件说明

| 文件 | 作用 |
| --- | --- |
| `pyproject.toml` / `.python-version` | `uv` 独立环境配置（Python 3.11 + CUDA 12.4 PyTorch + 微调依赖） |
| `prepare_droidcollection.py` | 下载并流式处理全量 `project-droid/DroidCollection` Parquet，4 类转二分类（`0=Human`, `1=AI`）、去重防泄漏、输出 `train/val/test.parquet` 与统计报告 |
| `train_modernbert.py` | **主训练脚本**：基于 `answerdotai/ModernBERT-base` 全参数（或 LoRA 消融）微调 + `BatchHardSoftMarginTripletLoss` + 断点续训 + 温度缩放校准 + 导出 `exported_model/` |
| `eval_baseline.py` | 离线批量评测脚本（支持 `.parquet` / `.jsonl`，支持 `--mode local` 与 `--mode http`，自动识别 `calibration.json`） |
| `download_codecontests.py` / `sample_codecontests.py` / `generate_ai_samples.py` | 可选扩展：后续如需补充 CodeContests 人类样本与当代新模型 AI 样本混合重训，可配合 `train_modernbert.py --extra-data-dir` 直接接入 |

---

## 一、Windows `uv` 一键环境准备

在 Windows PowerShell 中执行：

```powershell
# 1. 安装 uv（只需安装一次；如提示重开终端则重开 PowerShell）
powershell -ExecutionPolicy ByPass -c "irm https://astral.sh/uv/install.ps1 | iex"

# 2. 进入 finetune 目录
cd SourceCode\detector\finetune

# 3. 国内建议先设 PyPI、Hugging Face 镜像与本地可写缓存目录（避免 Windows C:\Users\...\.cache 权限问题）
$env:UV_DEFAULT_INDEX="https://pypi.tuna.tsinghua.edu.cn/simple"
$env:HF_ENDPOINT="https://hf-mirror.com"
$env:HF_HOME="$PWD\.hf_cache"

# 4. 一键同步独立 Python 3.11 + CUDA 12.4 PyTorch + 全部依赖
uv sync

# 5. 验证 RTX 4060 CUDA 可用
uv run python -c "import torch; print(torch.cuda.is_available(), torch.cuda.get_device_name(0) if torch.cuda.is_available() else 'CPU')"
```

---

## 二、第 1 步：下载并准备全量 `project-droid/DroidCollection` 数据

默认保留 **全部语言、全部数据**（约 647 MB Parquet），将 `MACHINE_GENERATED` / `MACHINE_REFINED` / `MACHINE_GENERATED_ADVERSARIAL` 统一归入 `1`（AI 类），`HUMAN_GENERATED` 归入 `0`（人工类），同时做规范化代码去重与跨 split 防泄漏检查：

```powershell
$env:HF_ENDPOINT="https://hf-mirror.com"

# （可选）先干跑查看远程 Parquet 文件列表
uv run python prepare_droidcollection.py --dry-run

# 正式下载并生成 data/droidcollection_binary/{train,val,test}.parquet
uv run python prepare_droidcollection.py `
  --dataset project-droid/DroidCollection `
  --binary-mode all-ai `
  --languages all `
  --output-dir data/droidcollection_binary
```

> 跑完后可查看 `data/droidcollection_binary/dataset_summary.md` 核对各 split、4 个原始子类别与语言分布。  
> 如果本地已有需要隔离的评估集（如 CodeContests 测试集），可追加 `--exclude-jsonl <路径>` 确保零重合。

---

## 三、第 2 步：先跑 2 分钟冒烟测试（强烈建议）

正式开跑全量训练前，先用 2,000 条样本验证显存、速度、Triplet Loss、温度校准与导出权重完全正常：

```powershell
uv run python train_modernbert.py `
  --data-dir data/droidcollection_binary `
  --finetune-mode full `
  --epochs 1 `
  --max-train-samples 2000 `
  --val-eval-limit 500 `
  --test-eval-limit 500 `
  --batch-size 8 `
  --grad-accum 8 `
  --eval-every-steps 0 `
  --log-every-steps 10 `
  --output-dir outputs/smoke_modernbert
```

---

## 四、第 3 步：全量 `DroidCollection` 微调 `ModernBERT-base` 二分类器

参数严格对齐论文 `arXiv:2507.10583`（有效 batch size = `8 × 8 = 64`，`lr = 5e-5`，cosine warmup 10%，`triplet_weight = 0.1`，`epochs = 3`），同时开启自动类别权重、Label Smoothing（0.05）、梯度检查点与每 2,000 步自动验证存档：

```powershell
uv run python train_modernbert.py `
  --data-dir data/droidcollection_binary `
  --finetune-mode full `
  --epochs 3 `
  --batch-size 8 `
  --grad-accum 8 `
  --eval-batch-size 32 `
  --lr 5e-5 `
  --head-lr 1e-4 `
  --warmup-ratio 0.1 `
  --label-smoothing 0.05 `
  --triplet-weight 0.1 `
  --auto-class-weight `
  --grad-checkpointing `
  --val-eval-limit 20000 `
  --eval-every-steps 2000 `
  --log-every-steps 100 `
  --output-dir outputs/modernbert_droidcollection_v1
```

### 中断后续训

如果中途断电、重启或手动 `Ctrl+C`，直接指定 `--resume-from` 从最近一个检查点接着跑：

```powershell
uv run python train_modernbert.py `
  --data-dir data/droidcollection_binary `
  --resume-from outputs/modernbert_droidcollection_v1/checkpoints/latest.pt `
  --output-dir outputs/modernbert_droidcollection_v1
```

### （可选）论文消融对照组：仅交叉熵微调（去掉 Triplet Loss）

```powershell
uv run python train_modernbert.py `
  --data-dir data/droidcollection_binary `
  --finetune-mode full `
  --epochs 3 `
  --batch-size 8 `
  --grad-accum 8 `
  --triplet-weight 0.0 `
  --output-dir outputs/modernbert_ce_only_v1
```

---

## 五、第 4 步：使用统一推理引擎离线复验导出权重

训练完成后，权重与温度校准文件位于 `outputs/modernbert_droidcollection_v1/exported_model/`，可直接用 `detector/engine.py` 复验：

```powershell
# 温度校准后评测（推荐）
uv run python eval_baseline.py `
  --mode local `
  --device auto `
  --model-dir outputs/modernbert_droidcollection_v1/exported_model `
  --use-model-calibration `
  --input data/droidcollection_binary/test_eval_sample.jsonl `
  --output-dir outputs/eval_modernbert_v1

# 也可直接评测完整 test.parquet（--input 支持 .parquet 与 .jsonl）
```

### 接入 CodeEval Docker 服务

`detector/engine.py` 与 `detector/download_models.py` 已支持直接识别并保留自训导出的 `ModernBERT-base` 权重（含 `calibration.json` 温度校准）。将 `outputs/modernbert_droidcollection_v1/exported_model/` 下的全部文件拷贝到 `detector_models` 卷（或在 `docker-compose.yaml` 中将该目录只读挂载到 `/models`）即可直接上线，无需再下载 `DroidDetect-Base-Binary`。

---

## 六、用 CodeContests 构造独立当代新模型测试集（50–80 题，评估用）

`DroidCollection` 覆盖 2025 年中以前的 43 个模型；为了在论文第六章评估对**当代新模型（Unseen LLMs）与去注释算法题**的真实泛化能力，可用保留的三个 CodeContests 脚本抽一小批（如 **60 题**）全部划入 `test` 作为外部测试集（无需做 400 题训练集）：

```powershell
# 1. 下载 CodeContests valid + test 分片（体量很小，不需要下 train 分片）
uv run python download_codecontests.py `
  --splits valid,test `
  --train-shards 0 `
  --output-dir data/code_contests_parquet

# 2. 抽取 60 题人类解法（全部划入 test：--split-ratios 0,0,1），自动排除 codecontests-180
uv run python sample_codecontests.py `
  --local-parquet-dir data/code_contests_parquet `
  --languages cpp,python,java `
  --max-problems 60 `
  --split-ratios 0,0,1 `
  --per-problem-correct 2 `
  --per-problem-incorrect 1 `
  --output-dir data/codecontests_test

# 3. 用当代大模型生成配对 AI 测试样本（直接生成 + 竞赛紧凑无注释 + 去注释三种风格）
uv run python generate_ai_samples.py `
  --problems data/codecontests_test/problems.jsonl `
  --human-samples data/codecontests_test/human_samples.jsonl `
  --output-dir data/codecontests_test_dataset

# 4. 用自训的 ModernBERT 模型在该当代新模型测试集上离线评测
uv run python eval_baseline.py `
  --mode local `
  --device auto `
  --model-dir outputs/modernbert_droidcollection_v1/exported_model `
  --use-model-calibration `
  --input data/codecontests_test_dataset/test.jsonl `
  --output-dir outputs/eval_modernbert_on_codecontests
```

> 若实测效果仍不理想、后续决定补充 CodeContests 数据加入重训，只需在 `prepare_droidcollection.py` 传入 `--exclude-jsonl <测试集>` 防泄漏，再在 `train_modernbert.py` 传入 `--extra-data-dir <目录> --extra-train-upsample 3` 即可，无需改动任何代码。
