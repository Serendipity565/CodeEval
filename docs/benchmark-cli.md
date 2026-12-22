# 离线对照实验与重复性评测 CLI（`eval-bench`）

[文档首页](README.md) · [项目首页](../README.md) · [提交与评估](evaluation.md)

`server/cmd/eval-bench` 是面向论文实证研究设计的独立离线实验工具，不侵入 Web 教学主界面，不写回生产 MySQL 数据库，也不与内置演示种子 [`recorded_seed.json`](../server/internal/store/fixtures/recorded_seed.json) 共用数据目录。

该工具用于批量导入脱敏代码样本与人工盲评基准，运行 **B0 / B1 / B2 对照实验** 与 **3 次重复性评测**，直接复用 [`server/internal/domain/comparison.go`](../server/internal/domain/comparison.go) 的统计口径，自动输出论文第六章所需的汇总表、明细表与反馈盲评打乱表。

---

## 实验分组与控制变量原则

| 分组 | 实现入口 | 沙箱测试 | 模型调用 | 评分范围与口径 |
| --- | --- | --- | --- | --- |
| **B0（纯沙箱测试）** | `Service.EvaluateB0`（`provider="rules"`） | 有 | 0 次 | 仅按测试权重评功能维度；非功能维度保持 `unscored=true`、绝不补零，总分指标记为 `N/A`，仅统计功能维度误差与可评分维度覆盖率 |
| **B1（单阶段直评对照）** | `Service.EvaluateB1`（`provider="deepseek-single-stage"`） | 有（与 B0/B2 共享缓存） | 1 次（校验失败最多重试至 2 次） | 与 B2 使用完全相同的模型、温度 `0`、量规、课程知识库、静态与执行证据、JSON 校验策略及功能分覆写规则；仅省略第一阶段事实分析 |
| **B2（两阶段评估）** | `Service.EvaluateB2`（`provider="deepseek-agent"`） | 有（与 B0/B1 共享缓存） | 2 次（阶段一 + 阶段二，各最多重试 1 次） | 复用线上两阶段“事实提取 + 量规评分”流程，离线实验固定关闭校准记忆与历史提交，确保所有样本面对冻结提示词 |

> 同一份代码在 `run` 阶段仅执行一次 Docker 沙箱并缓存 `ExecutionEvidence`，供 B0 / B1 / B2 及全部重复性轮次共享，既节省容器耗时，也保证三组看到的执行事实严格一致。

---

## 子命令一览

命令默认在 `SourceCode/server` 目录下执行：

| 子命令 | 作用 | 是否跑沙箱 | 是否调 DeepSeek |
| --- | --- | --- | --- |
| `export-db` | 从 MySQL 只读导出作业、测试用例与已评分代码，生成完全独立且去标识化的实验数据集与单文件 JSON 包 | 否 | 否 |
| `run` | 执行 B0 / B1 / B2 及 3 次重复性评测（支持中断续跑、并发限流与沙箱缓存复用），完成后自动汇总指标 | 是（可复用缓存） | 是（B1/B2） |
| `analyze` | 读取已有 `runs.jsonl` 与人工盲评 CSV 重算全套指标与汇总表（零 API 费用、秒级出表） | 否 | 否 |
| `export-blind` | 抽取同一份代码的 B1 / B2 反馈，去除来源标签并随机打乱为 `Feedback_A` / `Feedback_B`，导出盲评 CSV 与映射密钥 | 否 | 否 |
| `serve` | 启动离线评测结果可视化看板（复用 CodeEval Design System 深浅主题与原生 SVG 图表，支持单图导出 SVG/PNG 及 `--export-html` 离线单文件报告） | 否 | 否 |

---

## 三种数据文件指定方式

`run`、`analyze`、`export-blind` 均支持以下三种数据输入方式，方便围绕不同数据文件开展多次试验：

1. **按文件分别指定（推荐，改任意单个文件即可开新试验）**
   - `--assignments <path>`：题目、量规、知识库与测试用例 JSON（不含 `referenceSolution`）
   - `--samples <path>`：脱敏代码样本索引 CSV（支持 `code_file` 相对/绝对路径，也支持直接写内联 `code` 列）
   - `--code-dir <dir>`：解析 `samples.csv` 中相对 `code_file` 的根目录（省略时默认取 `--dataset` 或 `--samples` 所在目录）
   - `--ratings <path>`：人工盲评基准 CSV
2. **单文件 JSON 数据包（`--data-file`）**
   - `--data-file <bundle.json>`：单个 JSON 文件同时包含 `assignments`、`samples`（内联源码或路径）及可选 `ratings`；`export-db` 默认会一并生成 `dataset_bundle.json`。
3. **目录模式 + 局部覆盖（`--dataset`）**
   - `--dataset <dir>`：默认读取目录下 `assignments.json`、`samples.csv`、`human_ratings.csv`，并允许用 `--samples`、`--ratings` 等单独覆盖其中某个文件。

---

## 多次试验结果隔离与高频命令对比

为防止多次试验互相覆盖结果，`run` 提供三种输出控制参数：

- `--exp <名称>`：结果写入 `<基础目录>/out/<名称>/`，适合有明确命名的对照轮次（如 `trial-01`、`formal-120`）。
- `--new-run`：自动按当前时间创建 `<基础目录>/out/run-YYYYMMDD-HHMMSS/`，适合快速多轮复测。
- `--out <目录>`：直接指定任意输出目录。
- `--sandbox-cache <路径>`：跨试验复用同一份 `sandbox_cache.jsonl`，代码未变时跳过 Docker 沙箱重跑。

### 常见三条指令的区别与选型

| 场景 | 命令形式 | 是否跑沙箱 | 是否调 API | 适用时机 |
| --- | --- | --- | --- | --- |
| **场景 A：新样本/分文件首跑** | `run --assignments ... --samples ... --ratings ... --exp trial-01` | 是 | 是 | 准备 60~120 份正式样本，经常增删 `samples.csv` 或调整题目文件 |
| **场景 B：同批代码多轮复测** | `run --data-file ... --sandbox-cache ... --new-run` | 否（复用缓存） | 是 | 代码与用例未变，想换提示词、换模型配置或追加一轮评测 |
| **场景 C：更新人工打分重算表** | `analyze --data-file ... --runs ... --ratings ... --out ...` | 否 | 否 | 两位评分人修订人工盲评分数后，零费用秒级重算 MAE/RMSE 汇总表 |

### 常用命令示例

```bash
cd SourceCode/server

# 1. 从当前 MySQL 导出独立、去标识化的实验数据集（含 dataset_bundle.json 与空白盲评模板）
go run ./cmd/eval-bench export-db \
  --config config.yaml \
  --repeat-per-assignment 3 \
  --out eval-bench-data/formal-120

# 2. 显式指定数据文件运行 B0 / B1 / B2 + 3 次重复性评测（支持 Ctrl+C 中断后续跑）
go run ./cmd/eval-bench run \
  --config config.yaml \
  --assignments eval-bench-data/pilot-db/assignments.json \
  --samples eval-bench-data/pilot-db/samples.csv \
  --ratings eval-bench-data/pilot-db/human_ratings.csv \
  --arms B0,B1,B2 \
  --repeat 3 \
  --concurrency 2 \
  --exp trial-01

# 3. 使用单文件数据包 + 复用沙箱缓存 + 自动时间戳目录开展新一轮试验
go run ./cmd/eval-bench run \
  --config config.yaml \
  --data-file eval-bench-data/pilot-db/dataset_bundle.json \
  --ratings eval-bench-data/pilot-db/human_ratings.csv \
  --sandbox-cache eval-bench-data/pilot-db/out/sandbox_cache.jsonl \
  --new-run

# 4. 仅重算统计表（换用协商后的新版人工盲评 CSV，不重新调用 DeepSeek）
go run ./cmd/eval-bench analyze \
  --data-file eval-bench-data/pilot-db/dataset_bundle.json \
  --runs eval-bench-data/pilot-db/out/runs.jsonl \
  --ratings eval-bench-data/pilot-db/human_ratings_v2.csv \
  --out eval-bench-data/pilot-db/out/recalc-v2

# 5. 导出反馈质量盲评表（随机打乱 B1 / B2 顺序并保存映射密钥）
go run ./cmd/eval-bench export-blind \
  --dataset eval-bench-data/pilot-db \
  --runs eval-bench-data/pilot-db/out/runs.jsonl

# 6. 启动离线可视化看板（自动发现 eval-bench-data 下所有实验批次）
go run ./cmd/eval-bench serve \
  --root eval-bench-data \
  --addr 127.0.0.1:8090

# 7. 导出零依赖单文件离线 HTML 看板（可直接双击在浏览器查看或分享）
go run ./cmd/eval-bench serve \
  --root eval-bench-data \
  --export-html eval-bench-data/dashboard-report.html
```

如需在中断后仅重跑此前失败的条目，给 `run` 增加 `--retry-failed` 即可；如需过滤某个阶段的人工评分（例如仅用最终协商分 `final`），给 `run` 或 `analyze` 传 `--rating-stage final`。

---

## 输入 CSV 格式约定

### `samples.csv`

```csv
sample_id,assignment_id,language,source_group,split,repeat_target,code_file
S001,A01,C++,A01-U02,formal,false,codes/A01/S001.cpp
S004,A01,C++,A01-U05,formal,true,codes/A01/S004.cpp
```

- `split`：用于隔离预实验（`pilot`）与正式测试集（`formal`），通过 `--split formal|pilot|all` 筛选。
- `repeat_target`：`true` 表示该样本参与 B1 / B2 的多次重复性评测（默认 3 次）。
- `source_group`：记录同一母本或同一来源的分组标识，便于稳健性分析。

### `human_ratings.csv`

```csv
sample_id,assignment_id,expert_name,stage,duration_seconds,functionality,robustness,maintainability,efficiency,total,comment
S001,A01,ExpertA,independent,180,45,19,17,15,96,边界完整
S001,A01,ExpertB,independent,210,45,18,18,15,96,结构清晰
```

- 维度列支持按统一别名（`functionality`、`robustness`、`maintainability`、`efficiency`）、原始量规 key（`dim_<key>` 或 `<key>`）或 `dim_scores_json` 自动映射。
- 同一 `sample_id` 存在多位独立评分人时，沿用 `comparison.go` 口径先取各专家最新记录再按人等权求均值，并自动附加输出**评分者间初始一致性（MAE / RMSE / 5 分内一致率）**。

---

## 输出文件与统计指标清单

每次试验在输出目录生成以下文件：

| 文件 | 内容说明 |
| --- | --- |
| `experiment_meta.json` | 记录本次试验名称、开始时间、具体输入文件路径、`arms`/`repeat`/`split` 参数，便于多轮溯源 |
| `sandbox_cache.jsonl` | 逐样本沙箱执行证据与耗时缓存（Append-only JSONL） |
| `runs.jsonl` | 逐条 `(sampleId, arm, runIndex)` 原始评估记录（含完整 `Evaluation`、分段耗时、模型调用次数、重试标记与错误分类），支持断点续跑 |
| `summary.md` | 可直接参考写入论文第六章的 Markdown 汇总报告（总分准确性、B1∩B2 共同有效集、分维度原始与百分制归一化误差、3 次重复性、P50/P95 分段耗时、按题目/按语言分组及评分者间一致性） |
| `summary.json` | 与 `summary.md` 对应的全量结构化统计数据，便于 Python/Matplotlib 绘图 |
| `per_sample_comparison.csv` | 逐样本的沙箱通过情况、人工基准分与 B0 / B1 / B2 得分及误差明细，用于典型失败案例剖析 |
| `repeatability_detail.csv` | 重复性抽样样本的 3 次得分、均值、样本标准差（Sample SD）、总体标准差（Pop SD）与极差明细 |
| `blind/blind_feedback.csv` & `blind_key.json` | `export-blind` 生成的匿名 A/B 反馈盲评表与对应来源映射密钥 |

---

## 内置独立数据集

仓库在 `server/eval-bench-data/` 下维护两套彼此独立、且均与 `recorded_seed.json` 隔离的离线实验数据集：

| 数据集目录 | 来源与协议 | 规模与语言 | 重复性抽样 | 定位与用途 |
| --- | --- | --- | ---: | --- |
| [`pilot-db/`](../server/eval-bench-data/pilot-db/README.md) | 本地 MySQL 只读导出并去标识化（2 道 C++ 作业） | 16 份 C++ | 6 份 | 工具链路联调、小样本预实验验证（其 `human_ratings.csv` 标记为 `stage=pilot_baseline`，不可充当正式论文盲评基准） |
| [`codecontests-180/`](../server/eval-bench-data/codecontests-180/README.md) | 单一公开学术基准 **DeepMind CodeContests**（Li et al., *Science* 2022，Apache-2.0） | 180 份（6 题 × 10 C++ + 10 Python + 10 Java；另附均衡 90 份子集 `samples_90.csv`） | 45 份（各语言 15 份） | 对应开题报告第 5 节的正式多语言对照实验集，同源覆盖 C++ / Python / Java 三种语言，含完整溯源 `provenance.json` 与双专家空白盲评表 `human_ratings_template.csv`（不含预跑输出，按需从零运行） |

### `codecontests-180` 题目覆盖与设计要点

- **6 道经典题（全纯整数输出，无大小写或浮点判题歧义）**：`1591_A Life of a Flower`（基础控制流与状态模拟）、`1607_A Linear Keyboard`（字符串与字符位置映射）、`1551_B1 Wonderful Coloring - 1`（哈希频次统计与贪心）、`1591_B Array Eversion`（数组遍历与效率对比）、`1582_B Luntik and Subsequences`（组合计数与 64 位整数溢出边界）、`1566_D1 Seating Arrangements (easy)`（数据结构、排序与严格顺序对统计）。
- **三语言严格控变量配对**：每种语言（C++、Python、Java）均在相同的 6 道题与相同的 8 组公开/隐藏测试用例上各选 60 份真实人类代码，每组涵盖规范正确、风格/实现差异、部分边界缺陷与严重错误样本；Java 样本均已筛选为无 `package` 且主类名为 `Main` 的完整程序，直接适配沙箱 `javac Main.java` / `java Main`。
- **量规命名注意项**：后端 `isFunctionalityCriterion` 通过匹配 key/名称中的 `correct`/`function`/`功能`/`正确`/`实现` 识别功能维度并按沙箱测试权重覆写分数，因此非功能维度（如效率维度）名称应写为“算法效率”而非“算法与实现效率”，避免被误判为功能项。

### 学术规范提醒

- [`pilot-db/`](../server/eval-bench-data/pilot-db/README.md) 中的 `human_ratings.csv`（`stage=pilot_baseline`）仅作联调与预实验演示，**不可直接充当毕业论文正式实验的人工盲评数据**。
- 开展正式论文实验时，请基于 [`codecontests-180/`](../server/eval-bench-data/codecontests-180/README.md)（或另建独立目录）由两位评分人在完全隐藏 AI 输出的条件下填写 `human_ratings_template.csv` 并另存为 `human_ratings.csv`，再运行 `analyze` 生成正式误差对比表；预实验结束后冻结提示词与量规再运行正式集。
