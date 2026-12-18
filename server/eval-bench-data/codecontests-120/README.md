# 公开学术基准数据集：`codecontests-120`（6 题 × 120 份真实 C++ / Python 样本）

本目录是从学术界公开编程竞赛与评测基准 **DeepMind CodeContests**（`deepmind/code_contests`，Apache-2.0 协议）独立筛选并经真实 Linux Docker 沙箱逐份核验构建的 **120 份标准实验数据集**，直接对应开题报告第 5 节的正式实验设计。

> **建议论文引用格式（GB/T 7714 理工科）**：
> Li Y, Choi D, Chung J, et al. Competition-level code generation with AlphaCode[J]. Science, 2022, 378(6624): 1092-1097.
> （数据集公开仓库：`https://huggingface.co/datasets/deepmind/code_contests`，含 Codeforces / AtCoder / AIZU 公开题面、标准输入输出测试用例与真实人类正确/错误提交，与 IBM Project CodeNet 共享同类在线评测代码来源。）

---

## 一、数据集构成与选题覆盖

共选取 **6 道本科程序设计/数据结构经典题**（全部为纯整数标准输出，无大小写或浮点精度判题歧义），每题严格配对 **10 份 C++ + 10 份 Python = 20 份真实人类提交**，总计 **120 份样本（60 C++ + 60 Python）**，便于按语言控制变量公平对比：

| 题号 | 作业 ID (C++ / Python) | 原题编号与名称（CodeContests） | 难度 | 覆盖知识点 | 测试用例 |
| --- | --- | --- | ---: | --- | --- |
| P01 | `A01` / `A02` | `1591_A. Life of a Flower` (`test[45]`) | 800 | 基础语法、循环分支与连续状态边界 | 2 公开 + 6 隐藏 |
| P02 | `A03` / `A04` | `1607_A. Linear Keyboard` (`test[98]`) | 800 | 字符串处理与字符位置映射表 | 2 公开 + 6 隐藏 |
| P03 | `A05` / `A06` | `1551_B1. Wonderful Coloring - 1` (`valid[9]`) | 800 | 哈希频次统计与贪心策略 | 2 公开 + 6 隐藏 |
| P04 | `A07` / `A08` | `1591_B. Array Eversion` (`test[46]`) | 900 | 数组遍历、贪心与时间复杂度对比 ($O(n^2)$ vs $O(n)$) | 2 公开 + 6 隐藏 |
| P05 | `A09` / `A10` | `1582_B. Luntik and Subsequences` (`test[29]`) | 900 | 组合计数与 64 位整数溢出边界 | 2 公开 + 6 隐藏 |
| P06 | `A11` / `A12` | `1566_D1. Seating Arrangements (easy)` (`valid[87]`) | 1100 | 数据结构、排序与严格顺序对统计 | 2 公开 + 6 隐藏 |

### 真实 Docker 沙箱核验分布（全部 120 份已逐份运行验证）

| 语言 | 全部通过 (8/8) | 部分边界缺陷 (1~7/8) | 零分错误答案 (0/8 WA) | 编译错误 (CE) | 运行时异常 (RE) | 合计 | 3 次重复性抽样 (`repeat_target=true`) |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| **C++** | 35 | 22 | 1 | 2 | 0 | **60** | **15** |
| **Python** | 34 | 18 | 6 | 0 | 2 | **60** | **15** |
| **总计** | **69** | **40** | **7** | **2** | **2** | **120** | **30** |

> 每份样本的精确来源（split、rowIdx、bucket、solutionIndex 与真实 Docker 沙箱执行结果）均完整记录在 `provenance.json` 中，论文可 100% 溯源复现。

---

## 二、目录文件说明

- `assignments.json`：12 个作业配置（6 题 × C++/Python），含题面、4 维评分量规（功能 45 / 鲁棒性 20 / 可读性 20 / 效率 15）、课程知识库与 8 组公开/隐藏测试用例。
- `samples.csv`：120 份去标识化代码样本清单（`S001`–`S120`），已分层标记 **30 份重复性抽样样本**。
- `codes/A01..A12/`：120 份独立 C++ / Python 源码文件。
- `dataset_bundle.json`：单文件 JSON 数据包（可直接传给 `--data-file`）。
- `sandbox_cache.jsonl`：已预热完成的全部 120 份真实 Linux Docker 沙箱执行缓存（后续跑 B1/B2 时直接复用，免去重复跑容器时间）。
- `human_ratings_template.csv`：空白双专家盲评登记表（`ExpertA`、`ExpertB` 共 240 行）。
- `provenance.json`：全量学术来源与沙箱核验溯源清单。

---

## 三、如何开展正式 B0 / B1 / B2 对照实验

1. **人工盲评准备**：将 `human_ratings_template.csv` 复制为 `human_ratings.csv`，由两位评分人在隐藏模型输出的条件下独立填写分数（也可只先填前 60 份或先不填直接跑完模型再补填 `analyze`）。
2. **一键运行 B0 / B1 / B2 + 3 次重复性评测**（复用预热好的 `sandbox_cache.jsonl`，支持中断续跑）：
   ```bash
   cd SourceCode/server
   go run ./cmd/eval-bench run \
     --config config.yaml \
     --dataset eval-bench-data/codecontests-120 \
     --sandbox-cache eval-bench-data/codecontests-120/sandbox_cache.jsonl \
     --arms B0,B1,B2 \
     --repeat 3 \
     --concurrency 4 \
     --exp formal-v1
   ```
   > 若想先跑 **60 份** 试水，可只选前 3 道题或按单文件复制一份 `samples_60.csv`，用 `--samples eval-bench-data/codecontests-120/samples_60.csv --exp trial-60` 单独运行，互不覆盖。
3. **补填或修订人工盲评分数后秒级重算论文第六章汇总表（不重调 API）**：
   ```bash
   go run ./cmd/eval-bench analyze \
     --dataset eval-bench-data/codecontests-120 \
     --exp formal-v1 \
     --ratings eval-bench-data/codecontests-120/human_ratings.csv
   ```
4. **导出反馈质量盲评打乱表（B1 vs B2 隐藏来源）**：
   ```bash
   go run ./cmd/eval-bench export-blind \
     --dataset eval-bench-data/codecontests-120 \
     --exp formal-v1
   ```
