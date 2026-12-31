# ModernBERT-large 二分类代码检测微调流程（参考 arXiv:2507.10583）

本目录参考 *Droid: A Resource Suite for AI-Generated Code Detection*（EMNLP 2025，[arXiv:2507.10583](https://arxiv.org/abs/2507.10583)），**直接从 `answerdotai/ModernBERT-large`（395M）全量微调二分类代码检测器**：

- **模型结构**：`answerdotai/ModernBERT-large`（`hidden_size=1024`）→ Masked Mean Pooling → `Linear(1024, 256)` → `ReLU` → `Linear(256, 2)`
- **联合损失函数**：
  $$\mathcal{L} = \mathcal{L}_{\text{CE}}(\text{auto\_class\_weight},\ \text{label\_smoothing}=0.05) + 0.1 \cdot \mathcal{L}_{\text{BatchHardSoftMarginTriplet}}$$
- **后校准**：在独立验证集（105,787 条）上通过 L-BFGS 拟合标量温度 $T = 0.764778$（Temperature Scaling）最小化 NLL 与 ECE，并写入 `calibration.json` 供 `detector/engine.py` 自动加载。
- **当前上线权重**：`modernbert-binary-20261230-31e1f6b9a20c`，已直接部署到 `SourceCode/detector/models/` 并由 `docker-compose.yaml` 只读挂载到 `/models`。完整训练与测试报告见 [train_summary.md](../../docs/reports/modernbert_large_binary_v1/train_summary.md)。

### 已完成模型测试成绩单（全量 105,820 条独立测试集）

最佳模型出自 Epoch 4 / Step 52,000（`val macro_f1 = 0.983`），全量测试集结果如下：

| 评估模式 | Accuracy | Macro-F1 | ROC-AUC | 人类 FPR | 人类 ≥80% | 人类 ≥95% | AI Recall | ECE(10-bin) |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 原始未校准 (T=1.0) | 98.25% | 98.25% | 0.9969 | 1.18% | 0.83% | 0.39% | 97.75% | 0.0178 |
| 温度校准后 (T=0.765) | 98.25% | 98.25% | 0.9969 | 1.18% | 0.90% | 0.61% | 97.75% | 0.0061 |

- **4 类原始来源（校准后）**：`HUMAN_GENERATED`（49,926 条）误报率 `1.18%`（均值 `2.53%`）；`MACHINE_GENERATED`（26,524 条）检出率 `98.94%`；`MACHINE_REFINED`（13,230 条）检出率 `98.65%`；`MACHINE_GENERATED_ADVERSARIAL`（16,140 条）检出率 `95.05%`。
- **9 门语言 Macro-F1（校准后）**：`csharp` `99.22%` / `cpp` `98.53%` / `c` `98.38%` / `java` `98.36%` / `rust` `98.33%` / `python` `98.27%` / `go` `98.06%` / `javascript` `96.60%` / `php` `93.46%`（1,100 条）。

---

## 文件说明

| 文件 | 作用 |
| --- | --- |
| `pyproject.toml` / `.python-version` | `uv` 独立环境配置（Python 3.11 + CUDA 12.4 PyTorch + 微调依赖） |
| `prepare_droidcollection.py` | 下载并流式处理全量 `project-droid/DroidCollection` Parquet，4 类转二分类（`0=Human`, `1=AI`）、去重防泄漏、输出 `train/val/test.parquet` 与统计报告 |
| `train_modernbert.py` | **主训练脚本**：默认基于 `answerdotai/ModernBERT-large` 全参数（或 LoRA 消融）微调 + `BatchHardSoftMarginTripletLoss` + 断点续训 + 温度缩放校准 + 导出 `exported_model/` |
| `eval_baseline.py` | 单模型离线批量评测脚本（默认读取 `../models`，支持 `.parquet` / `.jsonl`，支持 `--mode local` 与 `--mode http`，自动识别 `calibration.json`） |
| `prepare_external_benchmark.py` | 下载并整理外部跨库 OOD 基准（`HanxiGuo/CodeMirage`、`basakdemirok/AIGCodeSet`），支持按语言分层均衡抽样与跨训练集去重防泄漏 |
| `compare_detectors.py` | **多二分类器横向对比评测主脚本**：顺序加载单模型（适配 RTX 4060 8 GB 显存）、断点复用缓存，输出综合总表、分语言/分变体/分生成器矩阵、TPR@1%/5%FPR 与 McNemar 显著性检验 |
| `download_codecontests.py` / `sample_codecontests.py` / `generate_ai_samples.py` | 可选扩展：构造当代新模型 OOD 测试集，或配合 `train_modernbert.py --extra-data-dir` 补充域内重训 |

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

## 四、第 3 步：全量 `DroidCollection` 微调 `ModernBERT-large` 二分类器

参数参考论文 `arXiv:2507.10583` 并针对 `ModernBERT-large`（395M）采用更稳健的编码器学习率（`lr = 3e-5`、`head-lr = 1e-4`、`epochs = 5`，有效 batch size = `64`，cosine warmup 10%，`triplet_weight = 0.1`，`label_smoothing = 0.05`，自动类别权重 `human=1.122, ai=1.000`）：

```powershell
# 大显存单卡（如 A100/H800/4090 等，实际已跑通 full + bf16 配置）
uv run python train_modernbert.py `
  --data-dir data/droidcollection_binary `
  --finetune-mode full `
  --epochs 5 `
  --batch-size 64 `
  --grad-accum 1 `
  --eval-batch-size 64 `
  --lr 3e-5 `
  --head-lr 1e-4 `
  --warmup-ratio 0.1 `
  --label-smoothing 0.05 `
  --triplet-weight 0.1 `
  --auto-class-weight `
  --no-grad-checkpointing `
  --val-eval-limit 0 `
  --eval-every-steps 2000 `
  --log-every-steps 100 `
  --output-dir outputs/modernbert_large_binary_v1
```

> 8 GB 显存显卡（如 RTX 4060）本地复现训练时，改用 `--batch-size 4 --grad-accum 16 --grad-checkpointing`。本地推理仅需约 2 GB 显存，RTX 4060 8 GB 可轻松运行 `ModernBERT-large` float32 推理。

### 中断后续训

如果中途断电、重启或手动 `Ctrl+C`，直接指定 `--resume-from` 从最近一个检查点接着跑：

```powershell
uv run python train_modernbert.py `
  --data-dir data/droidcollection_binary `
  --resume-from outputs/modernbert_large_binary_v1/checkpoints/latest.pt `
  --output-dir outputs/modernbert_large_binary_v1
```

### （可选）论文消融对照组：仅交叉熵微调（去掉 Triplet Loss）

```powershell
uv run python train_modernbert.py `
  --data-dir data/droidcollection_binary `
  --finetune-mode full `
  --epochs 5 `
  --batch-size 8 `
  --grad-accum 8 `
  --lr 3e-5 `
  --triplet-weight 0.0 `
  --output-dir outputs/modernbert_large_ce_only_v1
```

---

## 五、第 4 步：使用统一推理引擎离线复验导出权重

已训练完成的 `ModernBERT-large` 权重与温度校准文件（`T = 0.764778`）已直接放入 `SourceCode/detector/models/`，可直接用 `eval_baseline.py` 复验（默认 `--model-dir` 即指向 `../models`）：

```powershell
# 温度校准后评测（推荐）
uv run python eval_baseline.py `
  --mode local `
  --device auto `
  --model-dir ../models `
  --use-model-calibration `
  --input data/droidcollection_binary/test_eval_sample.jsonl `
  --output-dir outputs/eval_modernbert_large

# 也可直接评测完整 test.parquet（--input 支持 .parquet 与 .jsonl）
```

### 接入 CodeEval Docker 服务

`SourceCode/docker-compose.yaml` 已直接将 `./detector/models` 挂载到检测服务 `/models` 目录（`droiddetect` 只读挂载）。`detector/download_models.py` 会优先离线复用本地已有权重；若在新机器上 `./detector/models` 为空，则自动从 Hugging Face 仓库 [`Serendipity565/codeeval-modernbert-large-binary`](https://huggingface.co/Serendipity565/codeeval-modernbert-large-binary) 拉取完整权重（支持 `HF_ENDPOINT=https://hf-mirror.com` 镜像加速和 `HF_TOKEN`），随后 `detector/engine.py` 按 `hidden_size=1024` 加载权重并自动应用 `calibration.json` 温度校准（`T = 0.764778`）。如需替换为后续新训练的版本，只需将新导出的 `exported_model/` 内容覆盖至 `SourceCode/detector/models/` 并重启 `droiddetect` 容器。

---

## 六、用 CodeContests 构造独立当代新模型测试集（50–80 题，评估用）

`DroidCollection` 覆盖 2025 年中以前的 43 个模型；为了在论文第六章评估对**当代新模型（Unseen LLMs）与去注释算法题**的真实泛化能力，可用保留的三个 CodeContests 脚本抽一小批（如 **60 题**）全部划入 `test` 作为外部测试集（无需做 400 题训练集）：

```powershell
# 1. 下载 CodeContests valid + test 分片（体量很小，不需要下 train 分片）
uv run python download_codecontests.py `
  --splits valid,test `
  --train-shards 0 `
  --output-dir data/code_contests_parquet

# 2. 抽取 60 题人类解法（全部划入 test：--split-ratios 0,0,1；如有本地保留集可追加 --exclude-jsonl 防泄漏）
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

# 4. 用已集成的 ModernBERT-large 模型在该当代新模型测试集上离线评测
uv run python eval_baseline.py `
  --mode local `
  --device auto `
  --model-dir ../models `
  --use-model-calibration `
  --input data/codecontests_test_dataset/test.jsonl `
  --output-dir outputs/eval_modernbert_large_on_codecontests
```

> 若实测效果仍不理想、后续决定补充 CodeContests 数据加入重训，只需在 `prepare_droidcollection.py` 传入 `--exclude-jsonl <测试集>` 防泄漏，再在 `train_modernbert.py` 传入 `--extra-data-dir <目录> --extra-train-upsample 3` 即可，无需改动任何代码。

---

## 七、多二分类器横向对比评测（RTX 4060 8 GB 一键可跑）

为了在论文第六章系统对比你的微调校准模型与其他开源代码二分类器、通用文本检测器及零样本检测器，本目录新增了 **`prepare_external_benchmark.py`** 与 **`compare_detectors.py`**。

- **显存安全**：严格按顺序逐个加载模型，单个跑完立即释放显存（`gc.collect()` + `torch.cuda.empty_cache()`），默认套件峰值显存约 `0.6–3.2 GB`，**RTX 4060 8 GB 笔记本可全程流畅运行**。
- **断点续跑与容错**：每个模型的结果保存在 `<output-dir>/per_model/<key>/`，重复执行自动跳过已完成模型；单个外部仓库拉取异常时默认记录错误并继续跑完其余模型（可加 `--fail-fast` 改为遇错即停）。
- **完整论文指标**：自动输出 `comparison_report.md`、`comparison_table.csv` 与 `comparison_summary.json`，涵盖 **Acc@0.5、Macro-F1@0.5、Best-F1、ROC-AUC、PR-AUC、人类 FPR / ≥80% / ≥95%、AI Recall、TPR@1%FPR、TPR@5%FPR、ECE、Brier、延迟(ms)**、按语言/子类别/生成器矩阵，以及 **`ours` 对各基线的配对 McNemar 显著性检验**。

### 第 1 步：更新依赖（新增 DeBERTa-v3 所需的 `sentencepiece` / `protobuf`）

```powershell
cd SourceCode\detector\finetune
$env:UV_DEFAULT_INDEX="https://pypi.tuna.tsinghua.edu.cn/simple"
$env:HF_ENDPOINT="https://hf-mirror.com"
$env:HF_HOME="$PWD\.hf_cache"

uv sync

# 查看全部内置对比模型、预估显存与套件列表
uv run python compare_detectors.py --list-models
```

### 第 2 步：准备评测数据集（支持 3 种互补基准，按需全跑或任选）

#### 基准 1（最快捷，零下载）：CodeEval 系统内置 313 份真实作业提交（`recorded_seed.json`）

涵盖 CodeContests、Codeforces、洛谷、牛客等 6 门课程（193 份真人提交 + 120 份 AI 生成/润色提交，Python / C++ / Java），RTX 4060 上 **1–2 分钟**即可跑完 9 模型对比：

```powershell
# 导出全部 313 份系统真实提交（若只想测不含 DroidCollection 课程的 252 份纯外部平台题，追加 --exclude-droid-course）
uv run python prepare_external_benchmark.py `
  --dataset system_seed `
  --languages all `
  --output-dir data/external_benchmarks/system_seed
```

#### 基准 2（推荐大规模跨库 OOD）：`HanxiGuo/CodeMirage`（2,000 条，含 DeepSeek-R1/V3、Claude 3.5、Gemini 2.0、o3-mini 及改写变体）

```powershell
$env:HF_ENDPOINT="https://hf-mirror.com"

# 若本地已有训练集 Parquet，建议追加 --exclude-parquet data/droidcollection_binary/train.parquet 保证跨库零泄漏
uv run python prepare_external_benchmark.py `
  --dataset codemirage `
  --split test `
  --languages cpp,python,java,go `
  --max-samples 2000 `
  --output-dir data/external_benchmarks/codemirage
```

> 可选追加 Python 专项外部基准 `basakdemirok/AIGCodeSet`：
> ```powershell
> uv run python prepare_external_benchmark.py --dataset aigcodeset --max-samples 2000 --output-dir data/external_benchmarks/aigcodeset
> ```

### 第 3 步：一键运行多二分类器横向对比

#### ① 在系统真实 313 份作业提交上跑 9 模型对比（最快出结果，强烈建议先跑）

```powershell
$env:HF_ENDPOINT="https://hf-mirror.com"
$env:HF_HOME="$PWD\.hf_cache"

uv run python compare_detectors.py `
  --input data/external_benchmarks/system_seed/test.jsonl `
  --suite recommended `
  --device cuda `
  --output-dir outputs/compare_system_seed
```

#### ② 在外部 OOD 基准（CodeMirage，2,000 条）上跑 9 模型完整套件

```powershell
$env:HF_ENDPOINT="https://hf-mirror.com"
$env:HF_HOME="$PWD\.hf_cache"

# 默认 --suite recommended 包含：
# ours, ours-uncal, coder-unixcoder, unixcoder-codet-m4, modernbert-codemirage,
# modernbert-codet-m4, desklib-deberta, chatgpt-roberta, fast-detectgpt (Qwen2.5-Coder-1.5B)
uv run python compare_detectors.py `
  --input data/external_benchmarks/codemirage/test.jsonl `
  --suite recommended `
  --device cuda `
  --output-dir outputs/compare_codemirage
```

#### ③ 在自训留出测试集（2,000 条）或自建 `CodeContests` 新模型集上跑横向对比

```powershell
# 如果本机保留了之前的留出测试集：
uv run python compare_detectors.py `
  --input data/droidcollection_binary/test_eval_sample.jsonl `
  --suite recommended `
  --limit 2000 `
  --device cuda `
  --output-dir outputs/compare_heldout_test
```

#### 常用自定义选项

- **2 分钟快速冒烟验证**：将 `--suite recommended` 改为 `--suite fast --limit 100`
- **对比外部模型原生截断 vs 统一滑窗**：默认 `--external-window-mode sliding` 给所有外部编码器也加上滑窗以保证最大公平性；若想对比外部模型开箱截断表现，可加 `--external-window-mode truncate`
- **追加任意 Hugging Face 二分类器**：`--hf-model my_baseline=org/repo-name`（支持 `@subfolder` 和 `:ai_idx=1`）
- **查看最终结果**：直接打开 `<output-dir>/comparison_report.md`（论文 Markdown 总表）与 `<output-dir>/comparison_table.csv`（画图用）
