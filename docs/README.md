# CodeEval 文档

[项目首页](../README.md)

首次运行从[快速启动](../README.md#快速启动docker-compose)开始。本文中的代码路径默认相对于项目根目录；命令另有工作目录要求时会明确标注。

## 开发与维护

| 文档 | 内容 |
| --- | --- |
| [开发与配置](development.md) | 本地开发、后端配置、检查与构建命令 |
| [Docker 部署与迁移](docker-deployment.md) | 统一 Compose、检测实现切换、模型初始化及数据库迁移 |
| [数据库设计](database.md) | 连接与迁移、表关系、字段、队列和人工评分接口 |
| [界面设计规范](design.md) | 视觉变量、页面与组件、交互、可访问性和验收要求 |

## 使用与评估

| 文档 | 内容 |
| --- | --- |
| [提交与评估](evaluation.md) | 完整程序要求、评分依据、多版本对比、教师复核、评估校准记忆与学情统计导出 |
| [代码检测](code-similarity.md) | 相似度比对、AI 生成识别、教师操作、接口与限制 |
| [ModernBERT-large 训练报告](reports/modernbert_large_binary_v1/train_summary.md) | 本地 ModernBERT-large 二分类检测器架构参数、验证收敛轨迹、温度校准及 105,820 条测试集全维度成绩（含 4 类别 / 9 语言 / 11 数据域 / 12 模型家族） |
| [演示数据](demo-data.md) | 24 个演示账号与密码、6 门课程 34 项作业 313 份评分与 AI 检测快照、十一表清空重建及全库快照导出 |

## 维护约定

- 项目首页维护项目介绍与快速启动；专题细节放在对应文档中。
- 更新配置、评分口径或数据结构时，同步对应专题文档和相关链接。
- 文档以文字、表格和代码示例为主，不保留临时界面验收截图。
- 全量演示快照由 `server/internal/store/fixtures/recorded_seed.json` 维护，幂等导入逻辑由 `server/internal/store/recorded_seed.go` 与 `server/internal/store/course_seed.go` 维护。
