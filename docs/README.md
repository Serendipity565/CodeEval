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
| [提交与评估](evaluation.md) | 完整程序要求、评分依据、教师复核和最新提交展示 |
| [离线对照实验 CLI](benchmark-cli.md) | B0 / B1 / B2 对照实验、3 次重复性评测、多文件指定、多次试验隔离与论文统计表导出 |
| [代码检测](code-similarity.md) | 相似度比对、AI 生成识别、教师操作、接口与限制 |
| [ModernBERT-large 训练报告](reports/modernbert_large_binary_v1/train_summary.md) | 本地 ModernBERT-large 二分类检测器全量微调、温度校准与 105,820 条测试集分项成绩 |
| [演示数据](demo-data.md) | 10 个演示账号与密码、选课关系、操作示例、十一表清空重建、两道 C++ 作业实际评分与快照导出 |

## 示例

[HTML 查重报告](examples/recorded-seed-similarity.html)保留一次检测的提交快照、相似配对与代码证据，使用浏览器打开即可查看。报告的历史提交编号与导入后的数据库主键可能不同，详见[查重验证](demo-data.md#查重验证)。

## 维护约定

- 项目首页维护项目介绍与快速启动；专题细节放在对应文档中。
- 更新配置、评分口径或数据结构时，同步对应专题文档和相关链接。
- 文档以文字、表格和代码示例为主，不保留临时界面验收截图。
- `examples/` 保存有说明和来源的示例报告；原始评分快照由 `server/internal/store/fixtures/` 维护，课程、选课和补充账号由 `server/internal/store/course_seed.go` 维护。
