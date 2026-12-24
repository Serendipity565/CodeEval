# 公开学术基准数据集：`codecontests-180`（6 题 × 180 份真实 C++ / Python / Java 样本）

本目录基于单一公开学术基准 **DeepMind CodeContests**（`deepmind/code_contests`，Apache-2.0 协议）构建，包含 **180 份真实人类提交代码（60 C++ + 60 Python + 60 Java）**，与 `recorded_seed.json` 和 `pilot-db` 完全隔离，未附带任何预跑输出文件，便于你从零独立运行全部对照实验。

> **建议论文引用格式（GB/T 7714 理工科）**：
> Li Y, Choi D, Chung J, et al. Competition-level code generation with AlphaCode[J]. Science, 2022, 378(6624): 1092-1097.
> （数据集公开仓库：`https://huggingface.co/datasets/deepmind/code_contests`，官方包含 C++、Python 与 Java 真实人类提交及公开/隐藏标准输入输出测试用例。）

---

## 一、数据集构成与选题覆盖

共选取 **6 道本科程序设计/数据结构经典题**（全部纯整数标准输出，无大小写或浮点精度判题歧义），每题严格配对 **10 份 C++ + 10 份 Python + 10 份 Java = 30 份真实人类提交**，总计 **180 份样本**，并按语言分层标记 **45 份重复性抽样（15 C++ + 15 Python + 15 Java）**：

| 题号 | 作业 ID (C++ / Python / Java) | 原题编号与名称（CodeContests） | 难度 | 覆盖知识点 | 测试用例 |
| --- | --- | --- | ---: | --- | --- |
| P01 | `A01` / `A02` / `A03` | `1591_A. Life of a Flower` (`test[45]`) | 800 | 基础语法、循环分支与连续状态边界 | 2 公开 + 6 隐藏 |
| P02 | `A04` / `A05` / `A06` | `1607_A. Linear Keyboard` (`test[98]`) | 800 | 字符串处理与字符位置映射表 | 2 公开 + 6 隐藏 |
| P03 | `A07` / `A08` / `A09` | `1551_B1. Wonderful Coloring - 1` (`valid[9]`) | 800 | 哈希频次统计与贪心策略 | 2 公开 + 6 隐藏 |
| P04 | `A10` / `A11` / `A12` | `1591_B. Array Eversion` (`test[46]`) | 900 | 数组遍历、贪心与效率对比（$O(n^2)$ vs $O(n)$） | 2 公开 + 6 隐藏 |
| P05 | `A13` / `A14` / `A15` | `1582_B. Luntik and Subsequences` (`test[29]`) | 900 | 组合计数与 64 位整数溢出边界 | 2 公开 + 6 隐藏 |
| P06 | `A16` / `A17` / `A18` | `1566_D1. Seating Arrangements (easy)` (`valid[87]`) | 1100 | 数据结构、排序与严格顺序对统计 | 2 公开 + 6 隐藏 |

> 每组 `(题目, 语言)` 均分层包含 3 份规范正确、3 份风格/实现差异、2~3 份部分边界缺陷与 1~2 份严重错误样本；全部 Java 样本均已筛选为无 `package` 声明且入口类名为 `Main` 的标准完整程序，直接兼容 CodeEval Java 沙箱（`javac Main.java` + `java Main`）。每份代码的精确来源（`split`、`rowIdx`、`sourceBucket`、`solutionIndex`）均记录在 `provenance.json`。

---

## 二、目录文件说明

- `assignments.json`：18 个作业配置（6 题 × C++/Python/Java），含题面、4 维评分量规（功能正确性 45 / 边界与异常处理 20 / 代码结构与可读性 20 / 算法效率 15）、课程知识库与 8 组公开/隐藏测试用例。
- `samples.csv`：全量 **180 份**去标识化代码样本清单（`S001`–`S180`，45 份标记 `repeat_target=true`）。
- `samples_90.csv`：均衡 **90 份**子集（30 C++ + 30 Python + 30 Java），便于先小规模试跑。
- `codes/A01..A18/`：180 份独立 C++ / Python / Java 源码文件。
- `dataset_bundle.json`：单文件 JSON 数据包（可直接传给 `--data-file`）。
- `human_ratings_template.csv`：空白双专家盲评登记表（`ExpertA`、`ExpertB` 共 360 行）。
- `provenance.json`：全量学术来源溯源清单。

---

## 三、运行命令（你可在本地直接执行）

进入 `SourceCode/server` 目录：

```bash
cd /Users/gaofengjiang/Desktop/CodeEval/SourceCode/server
```

1. **运行全量 180 份（B0 / B1 / B2 + 45 份 × 3 次重复，首次自动执行 Docker 沙箱并生成缓存）**：
   ```bash
   go run ./cmd/eval-bench run \
     --config config.yaml \
     --dataset eval-bench-data/codecontests-180 \
     --arms B0,B1,B2 \
     --repeat 3 \
     --concurrency 4 \
     --exp formal-180
   ```
2. **先跑均衡 90 份子集（30 C++ + 30 Python + 30 Java）**：
   ```bash
   go run ./cmd/eval-bench run \
     --config config.yaml \
     --dataset eval-bench-data/codecontests-180 \
     --samples eval-bench-data/codecontests-180/samples_90.csv \
     --arms B0,B1,B2 \
     --repeat 3 \
     --concurrency 4 \
     --exp trial-90
   ```
3. **后续复测时复用首轮生成的沙箱缓存（跳过 Docker 重跑）**：
   ```bash
   go run ./cmd/eval-bench run \
     --config config.yaml \
     --dataset eval-bench-data/codecontests-180 \
     --sandbox-cache eval-bench-data/codecontests-180/out/formal-180/sandbox_cache.jsonl \
     --arms B0,B1,B2 \
     --repeat 3 \
     --concurrency 4 \
     --exp formal-180-v2
   ```
4. **填完人工盲评表后秒级重算指标（不重调 API）**：
   ```bash
   go run ./cmd/eval-bench analyze \
     --dataset eval-bench-data/codecontests-180 \
     --exp formal-180 \
     --ratings eval-bench-data/codecontests-180/human_ratings.csv
   ```
5. **导出匿名反馈盲评打乱表（B1 vs B2）**：
   ```bash
   go run ./cmd/eval-bench export-blind \
     --dataset eval-bench-data/codecontests-180 \
     --exp formal-180
   ```
