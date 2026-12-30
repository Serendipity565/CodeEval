# CodeEval AI

CodeEval 是面向编程课程的作业发布与自动评估项目。教师可以设置题目、评分量规和标准输入/输出测试；学生提交完整程序后，系统异步执行测试并生成反馈。教师可按作业启用 DeepSeek 评估，或使用本地规则评估。

当前仓库包含可运行的 Web、API、MySQL 和 Docker 沙箱，不是独立的论文复现项目。

本地检测服务已纳入同一个 `docker-compose.yaml`，统一通过 `server/config.yaml` 配置。
本地分类默认使用 NVIDIA CUDA（已在 RTX 4060 Laptop GPU 上完成 313 份多语言提交推理实测），Compose 已声明一张 GPU；
运行前需让 Docker 能访问 NVIDIA 显卡。推理逐块执行，保留 CPU 配置选项。
Windows、16 GB 内存、RTX 4060 笔记本的目标配置与 WSL2 准备步骤见
[Windows GPU 部署](docs/docker-deployment.md#目标机器windows16-gb-内存rtx-4060)。
默认 Python、Java、C++、Go 使用本地自训并经温度缩放校准的 **ModernBERT-large** 二分类检测器（参考 Droid / EMNLP 2025 范式，版本 `modernbert-binary-20261230-31e1f6b9a20c`，`T = 0.764778`；服务名与 `ai_detection.provider` 保持 `droiddetect` 兼容），其他语言使用 DeepSeek；将 `ai_detection.provider` 改为
`ds` 即可全部切到 DeepSeek，无需修改前端或部署入口。见 [Docker 部署与迁移](docs/docker-deployment.md) 与 [ModernBERT-large 训练报告](docs/reports/modernbert_large_binary_v1/train_summary.md)。

## 功能

- 教师创建课程，在课程内发布作业，查看应提交人数、提交率和未提交名单。
- 学生通过“全部课程 / 已选课程”选课，支持在线编辑与本地源码文件上传提交。
- 教师配置评分量规、参考实现和公开／隐藏测试。
- 学生提交完整程序，异步执行沙箱测试与多语言静态复杂度分析，生成分维度反馈，支持同学生多次提交的版本对比与问题修复追踪。
- 支持 DeepSeek 两阶段评估、教师逐维度复核，以及由教师复核差异驱动的作业级评估校准记忆（候选审核、激活与版本回滚）。
- 提供课程与作业级成绩统计分析、纵向趋势图与 Excel/CSV 成绩单导出。
- 教师可通过“代码检测”比对相似片段、导出报告，或通过本地 ModernBERT-large / 云端 DeepSeek 识别 AI 生成倾向并查看代码依据。

## 快速启动：Docker Compose

需要 Docker 和 Docker Compose。在本目录执行：

```bash
cp server/config.example.yaml server/config.yaml
```

启动前编辑 `server/config.yaml`：设置 `jwt.secret` 和 `sandbox.runner_token`；如需 DeepSeek 检测、AI 用例生成或 AI 评分，再填写 `deepseek.api_key`。同时修改 `docker-compose.yaml` 中的 MySQL 密码，并让 `database.password` 与 `MYSQL_PASSWORD` 一致。`server/config.yaml` 已被 Git 忽略。

```bash
docker compose up -d --build
docker compose ps
```

打开 `http://localhost:3000`，用页面注册教师或学生账号。后端健康检查是 `http://localhost:8080/healthz`。首次启动时 API 会通过 GORM `AutoMigrate` 创建数据库表；无须手工导入 SQL。

本地自训的 ModernBERT-large 权重缓存在 `detector/models/`（已被 Git 忽略，Compose 挂载到 `/models`）。`model-init` 会优先使用本地已有权重（100% 离线跳过下载）；若首次在新机器启动且目录为空，则自动从 Hugging Face 仓库 [`Serendipity565/codeeval-modernbert-large-binary`](https://huggingface.co/Serendipity565/codeeval-modernbert-large-binary) 拉取（国内可提前设置 `HF_ENDPOINT=https://hf-mirror.com` 加速），后续启动直接复用本地文件。切到 `ds` 时跳过本地权重检查与加载。

> 当前 Compose 示例把 3000、8080、8010、8090 和 3306 端口绑定到宿主机所有网络接口。部署到服务器前，请按网络环境限制 API、本地检测服务、Runner 和 MySQL 端口的访问；Runner 挂载 Docker socket，不能直接暴露给不可信客户端。

停止服务：

```bash
docker compose down
```

`docker compose down -v` 会删除 MySQL 数据卷，请仅在确定不需要数据时使用（`detector/models/` 为宿主机绑定目录，不会被 `down -v` 删除）。

## 演示账号

如需直接体验课程、选课与已有评分，在 `server/config.yaml` 中启用初始化，再启动或重新构建后端，无须逐个注册：

```yaml
seed:
  enabled: true
```

```bash
docker compose up -d --build server
```

新建演示账号的统一密码为 **`CodeEval123!`**（末尾为英文感叹号）。已有同名账号的密码不会被重置。

旧版教师账号 `teacher` 会在启用 seed 后升级为 `teacher01`，保留原密码与课程关系；若新账号名已被占用，初始化会报错，不自动合并账号。

| 账号 | 身份 | 推荐体验 |
| --- | --- | --- |
| `teacher01` | 李老师，教师 | 管理 6 门演示课程与 34 项作业，查看班级学情分析、导出成绩单、核验 313 份评分与 GPU AI 检测报告 |
| `student01`、`human02`–`human12` | 学生（真人代码对照，共 12 人） | 选修全部 6 门课程，查看 Python/C++/Java 真人提交的沙箱测试、多维评估与低 AI 倾向报告 |
| `ai_gen01`–`ai_gen09`、`ai_refine01`–`ai_refine02` | 学生（AI 生成 / 润色对照，共 11 人） | 覆盖 AI 直接生成与 AI 润色对照样本，用于体验教师端 AI 检测复核与分块证据 |

全新初始化包含 6 门课程、1 位教师、23 名学生、108 条选课关系、34 项跨语言作业（Python 20 / C++ 12 / Java 2，共 231 组测试）、313 份已评分提交及 313 份本地 GPU AI 检测报告。升级已有数据库时，原有课程归属和已有数据会保留。

完整账号列表、课程与作业分布、演示步骤，以及完整的十一表清空与重建示例，见[演示数据](docs/demo-data.md)。

## 项目结构

| 目录 | 内容 |
| --- | --- |
| `web/` | React、TypeScript、Vite 前端；教师和学生界面 |
| `server/` | Go、Gin API；鉴权、作业、提交、评估队列与 MySQL 持久化 |
| `sandbox/` | Docker Runner 和 Go、Python、Java、C++ 执行镜像 |
| `detector/` | ModernBERT-large CUDA/CPU 本地代码检测 HTTP 服务、离线权重校验、微调与评测脚本 |
| [docs/](docs/README.md) | 开发配置、评估流程、数据库、演示数据和设计规范 |

## 文档

完整目录见 [文档首页](docs/README.md)。

| 需要做什么 | 阅读文档 |
| --- | --- |
| 本地开发、调整配置、运行检查 | [开发与配置](docs/development.md) |
| 了解评分与教师复核 | [提交与评估](docs/evaluation.md) |
| 使用相似度比对与 AI 生成识别、了解算法与接口限制 | [代码检测](docs/code-similarity.md) |
| 查看表结构、持久化队列和人工评分接口 | [数据库设计](docs/database.md) |
| 查看演示账号密码、选课关系、重置演示库、核对实际成绩 | [演示数据](docs/demo-data.md) |
| 修改页面、组件、交互和视觉样式 | [界面设计规范](docs/design.md) |
