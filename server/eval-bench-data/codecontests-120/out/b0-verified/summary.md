# B0 / B1 / B2 对照实验与重复性评测汇总报告

- **生成时间**：2026-12-18 10:07:05 UTC
- **实验名称**：`b0-verified`
- **题目文件**：`SourceCode/server/eval-bench-data/codecontests-120/assignments.json`
- **样本文件**：`SourceCode/server/eval-bench-data/codecontests-120/samples.csv`
- **样本总数**：120（含人工基准：0，重复性抽样：30，B1∩B2 共同有效配对：0）

## 1. 总分准确性与格式可靠性汇总（复用 comparison.go 统计口径）

| 实验组 | 配对数 | 总分有效覆盖率 | 维度可评覆盖率 | AI 均值±SD | 人工均值±SD | 平均偏差 | MAE | RMSE | 5 分内一致率 | 首次格式重试率 | 最终格式失败率 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| B0 (纯沙箱) | 0(仅功能) | 0.0% | 25.0% | N/A | N/A | N/A | N/A | N/A | N/A | 0.0% | 0.0% |

## 2. 分维度误差对比（原始分值 & 百分制归一化）

| 实验组 | 维度 | 配对样本数 | AI 均值(原始) | 人工均值(原始) | 原始 MAE | 原始 RMSE | 归一化 MAE(百分制) | 归一化 RMSE(百分制) | 归一化偏差 | 归一化 5 分内一致率 |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |

## 3. 3 次重复性评测汇总（稳定性）

| 实验组 | 抽样样本数 | 每样本次数 | 单样本标准差均值 (Sample SD) | 单样本总体 SD 均值 (Pop SD) | 最大单样本 SD | 平均极差 (Max-Min) | 最大极差 | 零波动比例 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| - | 0 | - | - | - | - | - | - | - |

## 4. 处理耗时（P50 / P95 / 均值）与调用开销

| 实验组 | 成功运行次 | 平均模型调用次 | 沙箱耗时 P50/P95 (s) | 阶段一 P50/P95 (s) | 阶段二 P50/P95 (s) | 模型总耗时 P50/P95 (s) | 端到端 P50/P95/均值 (s) |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| B0 (纯沙箱) | 120 | 0.00 | 1.46 / 2.50 | - | - | - | 1.46 / 2.50 / 1.43 |

## 5. 按题目分组总分误差汇总

| 题目 | 语言 | 实验组 | 配对数 | AI 均值±SD | 人工均值±SD | MAE | RMSE | 5 分内一致率 |
| --- | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: |
| A01 养花日记（Life of a Flower） [C++] | C++ | B0 (纯沙箱) | 0 | N/A | N/A | N/A | N/A | N/A |
| A02 养花日记（Life of a Flower） [Python] | Python | B0 (纯沙箱) | 0 | N/A | N/A | N/A | N/A | N/A |
| A03 线性键盘（Linear Keyboard） [C++] | C++ | B0 (纯沙箱) | 0 | N/A | N/A | N/A | N/A | N/A |
| A04 线性键盘（Linear Keyboard） [Python] | Python | B0 (纯沙箱) | 0 | N/A | N/A | N/A | N/A | N/A |
| A05 双色染色（Wonderful Coloring - 1） [C++] | C++ | B0 (纯沙箱) | 0 | N/A | N/A | N/A | N/A | N/A |
| A06 双色染色（Wonderful Coloring - 1） [Python] | Python | B0 (纯沙箱) | 0 | N/A | N/A | N/A | N/A | N/A |
| A07 数组翻转收敛（Array Eversion） [C++] | C++ | B0 (纯沙箱) | 0 | N/A | N/A | N/A | N/A | N/A |
| A08 数组翻转收敛（Array Eversion） [Python] | Python | B0 (纯沙箱) | 0 | N/A | N/A | N/A | N/A | N/A |
| A09 近满子序列计数（Luntik and Subsequences） [C++] | C++ | B0 (纯沙箱) | 0 | N/A | N/A | N/A | N/A | N/A |
| A10 近满子序列计数（Luntik and Subsequences） [Python] | Python | B0 (纯沙箱) | 0 | N/A | N/A | N/A | N/A | N/A |
| A11 影院选座不便度（Seating Arrangements Easy） [C++] | C++ | B0 (纯沙箱) | 0 | N/A | N/A | N/A | N/A | N/A |
| A12 影院选座不便度（Seating Arrangements Easy） [Python] | Python | B0 (纯沙箱) | 0 | N/A | N/A | N/A | N/A | N/A |

## 6. 按编程语言分组汇总

| 语言 | 实验组 | 配对数 | AI 均值±SD | 人工均值±SD | MAE | RMSE | 5 分内一致率 |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: |

> 注：B0（纯沙箱测试）严格遵循不将未评分非功能维度补零的原则，总分误差记为 `N/A`，仅在表 2 参与功能正确性维度对比与可评分维度覆盖率对比。
