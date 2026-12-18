# Pilot DB Benchmark Dataset (`eval-bench-data/pilot-db`)

本目录是由 `eval-bench export-db` 从当前 MySQL 数据库独立复制并去标识化生成的离线实验数据集，与 `internal/store/fixtures/recorded_seed.json` 完全分离、互不共用。

## 文件说明
- `assignments.json`：题目说明、4 维评分量规、课程知识库与公开/隐藏测试用例（不含 `referenceSolution`）。
- `samples.csv`：16 份去标识化代码样本索引（其中 6 份按分数段分层标记 `repeat_target=true` 用于 3 次重复性评测）。
- `codes/`：16 份独立源码文件（`A01` 两数之和 8 份、`A02` TTL-LRU 缓存模拟器 8 份）。
- `dataset_bundle.json`：单文件 JSON 数据包（可直接通过 `--data-file` 传入）。
- `human_ratings_template.csv`：空白双专家盲评登记模板（正式实验时由两位评分人隐藏 AI 输出独立填写）。
- `human_ratings.csv`：**仅用于工具联调与预实验验证**的试评基准（`stage=pilot_baseline`），**不可直接作为毕业论文正式实验人工盲评数据**。

## 多种数据文件指定方式（支持多次独立试验）

### 方式 1：显式指定单个数据文件（最灵活，换任意文件即可做新试验）
```bash
cd SourceCode/server
go run ./cmd/eval-bench run \
  --config config.yaml \
  --assignments eval-bench-data/pilot-db/assignments.json \
  --samples eval-bench-data/pilot-db/samples.csv \
  --ratings eval-bench-data/pilot-db/human_ratings.csv \
  --exp trial-v1
```

### 方式 2：指定单文件 JSON 数据包（`--data-file`）
```bash
cd SourceCode/server
go run ./cmd/eval-bench run \
  --config config.yaml \
  --data-file eval-bench-data/pilot-db/dataset_bundle.json \
  --ratings eval-bench-data/pilot-db/human_ratings.csv \
  --new-run
```

### 方式 3：按目录运行 + 局部覆盖某个文件 + 复用沙箱缓存
```bash
cd SourceCode/server
go run ./cmd/eval-bench run \
  --config config.yaml \
  --dataset eval-bench-data/pilot-db \
  --samples eval-bench-data/pilot-db/samples_round2.csv \
  --sandbox-cache eval-bench-data/pilot-db/out/sandbox_cache.jsonl \
  --exp round2
```

## 多次试验结果隔离说明
- `--exp <名称>`：结果保存到 `<数据目录>/out/<名称>/`，并写入 `experiment_meta.json` 记录本次输入文件，不会覆盖历史试验。
- `--new-run`：自动按时间戳生成 `<数据目录>/out/run-YYYYMMDD-HHMMSS/` 目录。
- `--out <目录>`：直接指定任意输出目录。
- 更换人工评分表后重算指标（不重调 API）：
  ```bash
  go run ./cmd/eval-bench analyze \
    --assignments eval-bench-data/pilot-db/assignments.json \
    --samples eval-bench-data/pilot-db/samples.csv \
    --runs eval-bench-data/pilot-db/out/runs.jsonl \
    --ratings eval-bench-data/pilot-db/human_ratings_v2.csv \
    --out eval-bench-data/pilot-db/out/recalc-v2
  ```
