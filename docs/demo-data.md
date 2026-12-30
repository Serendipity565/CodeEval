# 演示数据

[文档首页](README.md) · [项目首页](../README.md)

本文说明内置全量演示快照、演示账号、课程与作业分布、十一表清空重建及导出方法。表结构与迁移机制见[数据库设计](database.md)。

## 开关行为

- `seed.enabled: true`：在 AutoMigrate 后从内置快照幂等补入缺失的演示用户、课程、选课关系、作业、测试用例、已评分提交及本地 GPU AI 检测报告。
- `seed.enabled: false`：执行表结构和已有作业课程归属迁移，不补入演示账号、课程或快照数据。
- 作业的 `llm_evaluation_enabled: true`：学生新提交时调用 `server/config.yaml` 中配置的 DeepSeek 模型（默认 `deepseek-v4-flash`）。
- 作业的 `llm_evaluation_enabled: false`：学生新提交时执行本地规则评估。

## 数据来源

当前内置快照为 **2026-12-30 从数据库只读导出的全量实测快照**，涵盖 **6 门课程、24 个账号（1 位教师 + 23 名学生）、108 条选课关系、34 项跨语言作业（Python 20 / C++ 12 / Java 2，共 231 组测试）、313 份已评分提交及 313 份本地 GPU AI 检测报告**。全部提交均由 Docker 沙箱真实编译运行、DeepSeek 两阶段评估打分（`deepseek-agent` / `deepseek-v4.1-flash-1214`，均分 `78.27`，分数范围 `2–98`），并由本地自训温度校准版 ModernBERT-large（`NVIDIA GeForce RTX 4060 Laptop GPU`、`cuda:0`、`float32`、`T = 0.764778`）生成 `droiddetect-binary-chunks-v1` 检测记录。没有手填的演示总分或伪造教师复核。

原始快照保存在 [`server/internal/store/fixtures/recorded_seed.json`](../server/internal/store/fixtures/recorded_seed.json)（约 5.66 MiB），由 `go:embed` 随后端编译。`SeedMockData` 统一读取并校验快照中的 `users`、`courses` 与 `assignments`（含各提交的 `evaluation` 与 `aiDetection`），通过 [`recorded_seed.go`](../server/internal/store/recorded_seed.go) 和 [`course_seed.go`](../server/internal/store/course_seed.go) 幂等导入，不调用外部模型，也不重新运行沙箱代码。MySQL 本地时间按 Asia/Shanghai 转为 UTC 保存。

## 演示账号与密码

在 `server/config.yaml` 中启用初始化并启动最新后端即可导入：

```yaml
seed:
  enabled: true
```

**新建账号的统一密码：`CodeEval123!`**。密码区分大小写，末尾为英文感叹号。已有同名账号的密码、姓名不会重置；角色不匹配时导入报错，对应事务回滚。

| 账号 | 姓名 | 身份 | 授课 / 已选课程范围 | 说明 |
| --- | --- | --- | --- | --- |
| `teacher01` | 李老师 | 教师 | 全部 6 门演示课程 | 拥有全部 34 项作业、学情分析、导出与 AI 检测管理权限 |
| `student01` | 真人提交1 | 学生 | 全部 6 门课程 | 登录页“先体验一下”学生快捷入口默认账号 |
| `human02`–`human12` | 真人提交2–12 | 学生 | 全部 6 门课程（11 人） | 真实人类解题代码对照账号 |
| `ai_gen01`–`ai_gen05` | AI生成1–5 | 学生 | 全部 6 门课程（5 人） | AI 直接生成代码对照账号 |
| `ai_gen06`–`ai_gen09` | AI生成6–9 | 学生 | 程序设计基础与实践 [DroidCollection]（4 人） | DroidCollection 多模型 AI 生成对照账号 |
| `ai_refine01`–`ai_refine02` | AI润色1–2 | 学生 | 程序设计基础与实践 [DroidCollection]（2 人） | AI 润色改写代码对照账号 |

登录页“先体验一下”中的教师和学生按钮分别填入 `teacher01`、`student01`；体验其余对照账号时手动填写账号与统一密码 `CodeEval123!`。

旧版演示教师账号 `teacher` 在启用 seed 并启动最新后端时自动改名为 `teacher01`，保留用户 ID、原密码、课程、作业与评分关系。若 `teacher01` 已被另一个账号占用，初始化报错并停止，不自动合并或覆盖账号。

密码在导入时以 bcrypt 加密；快照不含密码哈希、API Key、JWT 或 Runner 令牌。已有数据库中的后续提交、教师复核和校准记忆不会被初始化覆盖。

## 课程与作业分布

全新数据库启用 seed 后，包含以下 6 门课程（全部由 `teacher01` 李老师授课）：

| 课程名称 | 选课学生 | 作业数量与语言分布 | 测试用例 | 已评分提交 / AI 检测 |
| --- | ---: | --- | ---: | ---: |
| 程序设计基础与实践 [DroidCollection] | 23 人 | 9 项（Python 8 / C++ 1） | 52 组 | 61 份 / 61 份 |
| 算法基础与多语言编程 [CodeContests] | 17 人 | 5 项（C++ 2 / Python 2 / Java 1） | 40 组 | 40 份 / 40 份 |
| 数据结构与高阶算法 [CodeContests] | 17 人 | 5 项（C++ 3 / Java 1 / Python 1） | 40 组 | 53 份 / 53 份 |
| 算法竞赛专题训练 [Codeforces] | 17 人 | 5 项（Python 5） | 40 组 | 57 份 / 57 份 |
| 信息学竞赛与数据结构 [洛谷] | 17 人 | 5 项（C++ 5） | 32 组 | 54 份 / 54 份 |
| 名企机试与工程算法 [牛客] | 17 人 | 5 项（Python 4 / C++ 1） | 27 组 | 48 份 / 48 份 |
| **合计** | **108 条选课** | **34 项（Python 20 / C++ 12 / Java 2）** | **231 组** | **313 份 / 313 份** |

每份提交均为 `graded`，包含 4 项完整量规评分、沙箱运行证据、多语言静态复杂度指标、实际评估耗时以及已保存的本地 ModernBERT-large AI 检测报告。初始化不写入教师复核、评估任务或校准记忆。

## 推荐演示顺序

1. 使用 `teacher01` 登录，在“课程”中浏览 6 门课程与选课名单，打开任一课程的“成绩分析”页签查看班级均分与标准差纵向趋势，并体验导出 Excel / CSV 成绩单。
2. 进入任一作业详情页，查看成绩分布、维度得分率与高频共性问题，点击任一提交查看沙箱测试、静态复杂度与多维评分证据；存在多次提交的学生可点击“版本对比”查看双栏差异与问题修复追踪。
3. 在提交详情点击“教师复核”调整维度分并填写理由，发布最终成绩，随后在作业校准记忆弹窗中查看或激活自动反思生成的候选规则。
4. 在作业操作区点击“代码检测”，分别体验“相似度比对”与已预置结果的“AI 生成识别”（对比 `student01` / `human*` 与 `ai_gen*` / `ai_refine*` 的分块得分与 HTML 导出）。
5. 退出后使用 `student01` 登录，在“已选课程”“提交记录”与首页学习趋势中查看学生视角体验。

导入和查看已有反馈与 AI 检测报告不需要调用 DeepSeek 或重新推理。发起新提交、生成测试用例、触发校准反思或显式“重新生成” AI 报告时，需要对应配置与服务可用。

## 更新已有演示数据库

将 `server/config.yaml` 中 `seed.enabled` 设为 `true`，重新构建并启动 API；不需要删除数据库或 MySQL 数据卷：

```bash
# 在项目根目录执行（Docker 已启动）
docker compose up -d --build server
```

本地开发时，保持 `seed.enabled: true` 并重启 Go API 即可。初始化按账号、课程、选课与作业幂等补齐缺失记录；保留已有账号密码、课程修改、作业截止时间、新提交、教师复核和校准记忆。补齐后可以关闭 seed。

## 清空并重新初始化演示库

以下示例用于恢复全新的演示状态，会永久清空全部账号、课程、选课、作业、提交、评估任务、人工评分及校准记忆，`TRUNCATE` 不能回滚。仅补充新示例数据时，使用上一节的更新方式即可。

先停止后端，避免评估 Worker 继续写入：

```bash
docker compose stop server
```

连接 MySQL 后，先选择并核对数据库（示例库名为 `codeeval`，若修改过 `database.name` 请替换）：

```sql
USE codeeval;
SELECT DATABASE();

SET FOREIGN_KEY_CHECKS = 0;

TRUNCATE TABLE calibration_memories;
TRUNCATE TABLE ai_sample_banks;
TRUNCATE TABLE ai_detection_records;
TRUNCATE TABLE evaluation_job_records;
TRUNCATE TABLE review_records;
TRUNCATE TABLE submission_records;
TRUNCATE TABLE test_case_records;
TRUNCATE TABLE enrollment_records;
TRUNCATE TABLE assignment_records;
TRUNCATE TABLE course_records;
TRUNCATE TABLE users;

SET FOREIGN_KEY_CHECKS = 1;
```

共 **11 张表**，包含 `calibration_memories`（评估校准记忆）、`ai_sample_banks`（同题 AI 样本）、`ai_detection_records`（AI 识别报告）、`enrollment_records`（选课关系）和 `course_records`（课程）。不要给 SQL 行加 `#` 注释符；若中途报错，处理后确认执行恢复外键检查的语句。

在 `server/config.yaml` 中保持 `seed.enabled: true`，再启动最新后端：

```bash
docker compose up -d --build server
```

本地开发则在项目根目录执行 `make server-dev`。初始化完成后退出网页旧会话并重新登录。

## 导出与校验

在 `server/` 目录运行以下命令，可在单个只读事务中导出全库用户、课程、选课、作业、测试、已评分提交与 AI 检测报告（支持 `-exclude-submissions` 跳过临时测试提交、`-overwrite` 覆盖目标文件）：

```bash
go run ./cmd/export-seed \
  -config config.yaml \
  -exclude-submissions "" \
  -output /tmp/recorded-seed-new.json
```

导出器不迁移或修改数据库，默认不覆盖已有输出文件，并自动执行 `ValidateRecordedSeed` 完整性校验。

本次快照捕获时间：`2026-12-30T15:55:38.374477Z`。文件 SHA-256：`ba346f79d84407f1acaabaf697dc7cda2639ff04ce3b65142834ab9709ef581b`。

自动测试（`server/internal/store/recorded_seed_test.go`、`course_seed_test.go`、`mock_data_test.go`）覆盖快照合法性、首次与重复幂等导入、课程选课还原、AI 检测快照导入及账号角色冲突回滚。
