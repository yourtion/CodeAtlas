# CodeAtlas 文档

> 简洁、实用的 CodeAtlas 使用指南

## 📚 快速导航

### 🚀 [快速开始](quick-start.md)
5 分钟快速上手 CodeAtlas
- DevContainer 一键启动
- Docker Compose 部署
- 本地开发环境搭建

### 📖 用户指南

#### [CLI 工具](cli.md)
命令行工具完整参考
- `parse` - 代码解析
- `index` - 代码索引
- 环境变量配置
- 常见问题

#### [API 服务](api.md)
HTTP API 使用指南
- 端点参考
- 认证方式
- 集成示例
- 最佳实践

### ⚙️ [配置指南](configuration.md)
数据库、API、索引器配置说明

### 🚢 [部署指南](deployment.md)
生产环境部署最佳实践

### 🔧 开发者指南

#### [开发环境](development.md)
- DevContainer 使用
- 本地开发设置
- 测试运行

#### [架构设计](architecture.md)
- 系统架构
- 数据库 Schema
- 解析器设计

#### [第一阶段实施计划：当前执行入口](development/phase-1-implementation-plan.md)

- 下一项任务仅执行 WP1：完整 AST 索引可靠性
- WP1～WP5 的依赖、实施步骤、架构取舍和验收条件
- 跨仓 HTTP、长任务上下文与外部试用的后续入口
- 可直接用于下一任务的交接文本

#### [问题台账：已发现与待验证事项](development/known-issues.md)

- 22 项问题的证据、影响、优先级与对应工作包
- 区分已确认缺口、根因未定、待验证风险和评估缺口
- 记录已完成验证，避免重复立项或误判修复完成

#### [长期迭代指导](development/iteration-guide.md)

- 阶段目标、任务拆分与验收标准
- 跨仓库上下文、模块接口与索引一致性
- 与外部长期知识沉淀的分工
- 迁移、测试、性能与试用决策

#### [项目价值与竞品分析](research/2026-09-22-project-viability.md)

- 当前实现与开源替代方案对比
- 聚焦方向与继续投入条件

#### [跨仓库、多语言验证项目候选](research/2026-10-23-cross-repo-validation-cases.md)

- 配套 Web、服务端和客户端的真实开源项目
- 跨仓库链路证据与首轮验证范围建议

#### [Mattermost 一期：20 题基线与查询断点](research/2026-10-23-mattermost-baseline.md)

- [问题全文、源码依据与禁止推断](research/2026-10-23-mattermost-questions.md)
- 实际索引和查询结果、错误关联及证据缺口
- [固定素材、复现脚本与原始响应](../tests/benchmarks/mattermost/README.md)
- 分批迭代建议，先讨论范围再实施

#### [Ollama 真实嵌入验证与证据复测](research/2026-10-24-ollama-validation.md)

- 模型接口、真实向量入库与重新生成抽检
- 完整 AST 管道和独立组件实验的实际结果
- 20 题三种模式、必要证据覆盖与负对照

#### [AST 写入初探](research/2026-10-24-ast-write-probe.md)

- 小样本与 32,000 节点对照的原始观察
- 测试初态的影响及尚未证实的根因

#### [贡献指南](../CONTRIBUTING.md)
如何为 CodeAtlas 贡献代码

## 🆘 需要帮助？

- 查看 [常见问题](troubleshooting.md)
- 提交 [GitHub Issue](https://github.com/yourtionguo/CodeAtlas/issues)
- 加入 [讨论区](https://github.com/yourtionguo/CodeAtlas/discussions)

---

**文档版本**: 1.0.0 | **最后更新**: 2026-10-24
