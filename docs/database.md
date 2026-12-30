# 数据库设计

[文档首页](README.md) · [项目首页](../README.md)

本文档对应当前后端实现。服务启动时先连接 MySQL、检查连通性，然后调用 GORM `AutoMigrate` 创建或增量更新表结构；当 `server/config.yaml` 中 `seed.enabled: true` 时，再从内置快照导入演示数据。账号、成绩和导出方法见[演示数据](demo-data.md)。

## 1. 数据库连接

连接配置位于 `server/config.yaml`：

```yaml
database:
  host: mysql # 后端在 Compose 内；宿主机运行时用 127.0.0.1
  port: 3306
  name: codeeval
  username: codeeval
  password: 数据库密码
  charset: utf8mb4
  max_idle_conns: 5
  max_open_conns: 20
  conn_max_lifetime_minutes: 30
```

启动顺序：

1. 根据配置生成 MySQL DSN。
2. 使用 GORM MySQL Driver 建立连接。
3. 使用 `PingContext` 在 10 秒内验证数据库可用性。
4. 设置最大空闲连接数、最大连接数和连接生命周期。
5. 执行 `AutoMigrate`。
6. 将未归属课程的已有作业按教师归入“编程实践”，自动加入已有提交的学生；重复启动不会重复迁移。旧版本自动生成且名称、说明均未修改的默认课程同步改为“编程实践”，保留课程 ID、作业和选课关系。
7. 根据 `seed.enabled` 决定是否导入评分快照、补齐课程与选课演示数据；新导入的演示作业优先归属“C++ 程序设计”，已有课程归属保持不变。随后处理仍未归属课程的历史作业。

## 2. 表关系

```text
users (teacher)
  └── course_records.teacher_id
        ├── enrollment_records.course_id → enrollment_records.student_id → users (student)
        └── assignment_records.course_id (teacher_id 保留发布教师)
              ├── test_case_records.assignment_id
              ├── ai_sample_banks.assignment_id
              ├── calibration_memories.assignment_id
              └── submission_records.assignment_id
                    ├── submission_records.student_id → users (student)
                    ├── evaluation_job_records.submission_id
                    ├── ai_detection_records.submission_id
                    └── review_records.submission_id
```

当前共 11 张表，通过索引字段维护逻辑关联，尚未创建物理外键约束。

## 3. AutoMigrate 表结构

### users

| 字段 | 含义 | 约束/说明 |
| --- | --- | --- |
| `id` | 用户 ID | 自增主键 |
| `username` | 登录账号 | 最长 80，唯一索引 |
| `display_name` | 显示名称 | 例如“李老师” |
| `password_hash` | 密码哈希 | bcrypt 哈希，不保存明文密码 |
| `role` | 用户角色 | `teacher` 或 `student`，普通索引 |
| `created_at` | 创建时间 | GORM 自动写入 |

### course_records 与 enrollment_records

`course_records` 保存课程名称（`title`）、说明（`description`）、教师 ID（`teacher_id`）和创建时间。教师只管理自己的课程。

`enrollment_records` 使用 `(course_id, student_id)` 联合主键防止重复选课。学生只可选课，重复请求幂等；本次不提供退课。选课后可以访问课程已有作业，未选课学生无法通过作业详情或提交 API 访问该课程作业。

作业响应增加 `courseId`、`courseTitle`、`expectedStudents`、`submittedStudents` 和 `submissionRate`。应提交人数为当前选课人数；已提交人数为选课学生中有提交记录的去重人数，包含排队和评估失败的提交；提交率使用百分数（0–100），无人选课时为 `null`。名单接口返回每位学生的最近一次提交，尚未提交的学生同样保留。

### assignment_records

| 字段 | 含义 | 约束/说明 |
| --- | --- | --- |
| `id` | 作业 ID | 自增主键 |
| `course_id` | 所属课程 | 普通索引；新作业必须指定教师本人的课程，发布后不可转移 |
| `teacher_id` | 发布教师 ID | 普通索引，逻辑关联 `users.id` |
| `title` | 作业标题 | 必填 |
| `language` | 编程语言 | 如 Go、Python、Java、C++ |
| `description` | 作业要求 | TEXT |
| `status` | 提交状态 | `open` 或 `closed`，默认 `open` |
| `max_submissions` | 每名学生提交次数上限 | 1–100，默认 1 |
| `reference_solution` | 参考代码（选填的本次作业参考答案） | LONGTEXT；仅教师可见，当前仅保存，不参与任何自动评估或生成 |
| `starter_code` | 代码框架，学生编辑器的默认代码 | LONGTEXT，最多 64000 字节；只提供接口、TODO 和输入输出入口，不是答案；旧的私有参考实现不自动迁入 |
| `knowledge_base` | 课程知识库、常见错误和评分边界 | LONGTEXT；作业所有者可通过详情 API 查看，学生不可查看 |
| `due_at` | 截止时间 | 本地时区时间 |
| `rubric_json` | 评分量规 | JSON，所有权重之和必须为 100 |
| `llm_evaluation_enabled` | 是否启用大模型评估 | 默认 `false`；为 `true` 时使用 DeepSeek Flash |
| `created_at` | 创建时间 | GORM 自动写入 |

评分量规 JSON 示例：

```json
[
  {"key":"correctness","name":"功能正确性","description":"通过公开与隐藏测试","weight":45},
  {"key":"robustness","name":"鲁棒性","description":"处理空输入、重复值和异常边界","weight":20},
  {"key":"quality","name":"代码质量","description":"结构、命名和可读性","weight":20},
  {"key":"efficiency","name":"算法效率","description":"时间和空间复杂度","weight":15}
]
```

### submission_records

| 字段 | 含义 | 约束/说明 |
| --- | --- | --- |
| `id` | 提交 ID | 自增主键 |
| `assignment_id` | 所属作业 ID | 普通索引，逻辑关联 `assignment_records.id` |
| `student_id` | 提交学生 ID | 普通索引，逻辑关联 `users.id` |
| `code` | 学生代码 | LONGTEXT |
| `status` | 评估状态 | `queued`、`evaluating`、`needs_review`、`graded` 或 `failed`；教师复核后为 `graded` |
| `evaluation_json` | 原始自动评估结果 | JSON，包含总分、维度得分、证据、置信度、第一阶段分析和评估器版本；教师复核不会覆盖此字段 |
| `submitted_at` | 提交时间 | 由后端写入 |
| `progress` | 评估进度 | 0–100；已完成或失败时为 100 |

### test_case_records

教师配置的标准输入/输出测试。`hidden=true` 的输入与期望输出不会经作业 API 返回给学生；评估结果只保存用例名称、通过状态、退出码和耗时。

| 字段 | 含义 |
| --- | --- |
| `assignment_id` | 所属作业 |
| `name` | 用例名称；应用层要求同一作业内不重复 |
| `input`、`expected` | 标准输入与期望输出 |
| `hidden` | 是否为隐藏用例 |
| `weight` | 计算功能得分的相对权重 |
| `timeout_ms` | 单个用例时间限制，100–10000ms |

### ai_sample_banks

同题 AI 样本库，用于五维度检测的样本对照。启动时自动建表，不存学生源码或教师存档参考答案。

| 字段 | 含义 | 约束/说明 |
| --- | --- | --- |
| assignment_id | 所属作业 | 与 fingerprint 组成联合主键 |
| fingerprint | 内容及生成条件指纹 | SHA-256，包含题目/框架/语言/服务地址/模型/生成规则版本 |
| bank_json | 样本库快照 | JSON，包含三份解答、生成时间和模型标识 |
| created_at | 保存时间 | 服务端写入 |

样本每份成功立即保存，JSON中已保存份数可为1至3；同一作业同一指纹并发写入仅允许份数增长，再读取已保存版本，失败后可继续生成缺失项。修改题目后新建指纹记录，原报告保存自己的匹配证据快照。

### ai_detection_records

每份提交保存一份当前 AI 生成识别报告，启动时通过 AutoMigrate 建表。首次生成写入，显式重新生成成功后使用 submission_id 主键 UPSERT 覆盖，不修改学生成绩。

| 字段 | 含义 |
| --- | --- |
| `submission_id` | 主键，不自增；绑定不可变的原始提交 |
| `assignment_id` | 所属作业索引；读取时校验教师归属与提交范围 |
| `result_json` | 完整识别 JSON：状态、AI 率（可为 null）、评分版本及规则、结论、局限、服务器核验记录（`checks`）、模型、调用次数及生成时间；本地模式保存 `localDetection`（分块行号、词元覆盖、设备、编码器来源与校准温度），云端模式保存五维度分、对照引用、覆盖率、样本比对快照与测试快照（`execution`） |
| `generated_at` | 报告生成时间；读取不更新 |
| `updated_at` | 成功写入/覆盖时间 |

GET 仅读库；POST 默认复用已有报告，regenerate=true 时重新调用模型并更新。生成或存储失败不清空旧报告。题面和参考实现改动不自动重算；新提交有独立主键，不沿用旧报告。

新增核验字段保存在已有 JSON 中，无需新增列；旧报告缺少字段时仍可读取。生成时读取本份提交已有运行证据和此前同学生、同作业最近三份代码；缺少运行证据时可通过既有沙箱执行配置用例，结果只作为识别快照保存，不回写评分。

### evaluation_job_records

持久化评估任务队列。学生提交与队列任务在同一个数据库事务中创建，服务重启不会丢失尚未处理的作业。

| 字段 | 含义 | 约束/说明 |
| --- | --- | --- |
| `submission_id` | 待评估提交 | 唯一索引 |
| `assignment_id` | 作业 ID | 普通索引 |
| `student_id` | 学生 ID | 普通索引 |
| `status` | `queued`、`running`、`completed` 或 `failed` | 普通索引 |
| `attempts` | 已领取次数 | 达到配置上限后不再重试 |
| `locked_by`、`locked_at` | Worker 租约信息 | 用于并发领取和崩溃恢复 |
| `last_error` | 最近一次失败原因 | TEXT |

### review_records

教师复核历史只追加，不覆盖旧修订。API 返回提交时批量读取每份提交最新的复核为 `submission.review`；学生可查看自己的最新复核，完整复核历史仅作业发布教师可查看。

| 字段 | 含义 | 约束/说明 |
| --- | --- | --- |
| `id` | 复核版本 ID | 自增主键；同时用于并发版本检查 |
| `submission_id` | 被复核提交 | 普通索引，逻辑关联 `submission_records.id` |
| `reviewer_id`、`reviewer_name` | 复核教师及当时显示名称 | 只允许作业发布教师写入 |
| `comment` | 复核理由 | 必填；最多 4000 个字符 |
| `dimensions_json` | 人工维度评分及原量规快照 | JSON，包含 `key`、`name`、`score`、`maxScore` |
| `total`、`max_total` | 人工总分及满分 | 由服务端对维度分数求和 |
| `created_at` | 复核时间 | GORM 自动写入；历史按 ID 倒序返回 |

`POST /api/v1/submissions/:id/reviews` 请求：

```json
{
  "dimensions": [{"key":"correctness","score":45},{"key":"robustness","score":18},{"key":"quality","score":17},{"key":"efficiency","score":14}],
  "comment": "已核对边界输入和代码结构，调整代码质量得分。",
  "expectedReviewId": ""
}
```

首次复核时 `expectedReviewId` 必须为空字符串；后续修订必须传当前最新 `review.id`。写入事务先锁定提交行，再比较最新复核 ID；版本过期返回 409，不写入任何修订。成功返回附新复核的 Submission，并将提交 `status` 设为 `graded`、进度设为 100，原自动评估 JSON 保持不变。

`GET /api/v1/submissions/:id/assessment` 返回 `{ "reviews": [] }`，按复核 ID 倒序。复核读写接口均要求教师身份和作业归属；越权访问返回 404。

评分维度按该提交 **原始 `evaluation_json.dimensions` 的 key 和 maxScore** 校验，作业之后改量规不会改变旧提交的评分尺度。所有维度必须各出现一次，每项分数必须显式提供整数，范围为 0 到原满分；缺失或 null 不视为零。尚在排队或运行的提交/任务返回 409；没有原始评估量规的失败提交不能录入人工评分。接口不会把当前作业量规或模型推断分数当作人工输入补齐。

教师提交列表仅包含其发布作业中的提交，界面按每项作业、每名学生保留最新一次提交。学生的“提交记录”展示本人的全部历史，包含失败和评估中的记录，标注提交次数与最新记录；可按作业或成绩筛选，点击记录查看当次代码和评分。作业卡片、编辑页及提交详情提供“历史提交”入口，进入 `/assignments/:id/submissions` 后默认筛选该作业，刷新后保留该范围。底层提交接口返回完整历史，以支持提交次数限制和历史详情访问。

### calibration_memories

作业级评估校准记忆表（非参数化自进化版本库）。当教师复核与机器初评存在明显分差或明确修订理由时，后台异步（或教师手动）触发反思生成新的候选版本（`candidate`）；同一作业同一时间仅允许一个生效版本（`active`），激活新版本或回滚历史版本时自动归档原生效版本（`archived`）。

| 字段 | 含义 | 约束/说明 |
| --- | --- | --- |
| `id` | 校准记忆记录 ID | 自增主键 |
| `assignment_id` | 所属作业 ID | 普通索引，非空 |
| `version` | 作业内递增版本号 | 非空，写入事务按作业锁递增 |
| `status` | 生命周期状态 | `candidate`、`active` 或 `archived`，普通索引 |
| `source_review_id` | 触发反思的教师复核 ID | 普通索引 |
| `source_submission_id` | 触发反思的提交 ID | 普通索引 |
| `score_delta` | 触发时的最大分差 | 整数 |
| `summary` | 本次演化摘要 | TEXT |
| `memory_json` | 校准规则、分析关注清单与去标识化锚点 | JSON（`rules`、`analysisFocus`、`exemplars`），非空；生效条目容量上限为 12 / 8 / 6 |
| `activated_at`、`activated_by` | 激活时间与操作教师姓名 | 仅激活时写入 |
| `created_at` | 创建时间 | GORM 自动写入 |

校准记忆接口（仅作业所属教师可访问）：

- `GET /api/v1/assignments/:id/calibration`：按版本号倒序查看作业的全部校准记忆版本。
- `POST /api/v1/assignments/:id/calibration/reflect`：请求体 `{"submissionId":"提交编号"}`，针对指定已复核提交手动触发一次反思演化。
- `POST /api/v1/assignments/:id/calibration/:memoryId/activate`：激活候选版本或回滚到历史已归档版本。
- `POST /api/v1/assignments/:id/calibration/:memoryId/archive`：归档候选或当前生效版本。

## 4. 相关文档

- [演示数据](demo-data.md)：初始化开关、24 个演示账号与密码、6 门课程分布、十一表清空重建及快照导出。
- [提交与评估](evaluation.md)：评分语义、教师复核、校准记忆自进化、多版本对比及学情统计导出。
- [开发与配置](development.md)：本地启动、数据库配置和检查命令。

## 课程、学情统计与导出接口

- `GET /api/v1/courses`：学生查看全部课程和本人选课状态，教师查看本人课程。
- `POST /api/v1/courses`：教师创建课程，字段 `title`、`description`。
- `POST /api/v1/courses/:id/enroll`：学生选课，重复选课不会增加人数。
- `GET /api/v1/courses/:id/students`：仅课程所属教师可查看全部选课学生，返回 `id`、`name`、`username`、`enrolledAt`；没有作业或提交的学生也包含在内。
- `GET /api/v1/courses/:id/analytics`：仅课程所属教师可查看课程级成绩统计、历次作业均分/标准差纵向趋势与维度均分对比。
- `GET /api/v1/courses/:id/export?format=xlsx|csv`：导出课程成绩汇总矩阵与各作业趋势报表（默认 `xlsx`）。
- `POST /api/v1/assignments`：除既有字段外必须传入 `courseId`，并验证课程归属。
- `GET /api/v1/assignments`：仅返回教师本人或学生已选课程内的作业。
- `GET /api/v1/assignments/:id/students`：作业所有者查看选课学生及其最近提交。
- `GET /api/v1/assignments/:id/analytics`：作业所有者查看班级成绩分布、维度得分率与高频共性问题统计。
- `GET /api/v1/assignments/:id/export?format=xlsx|csv`：导出单次作业成绩与反馈明细及统计摘要报表（默认 `xlsx`）。
