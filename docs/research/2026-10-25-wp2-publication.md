# WP2：事务发布首个切片与回归

日期：2026-10-25。起点 `e3b83c6`。WP1 验收完成后，按[发布契约](../development/wp2-publication-contract.md)推进首个切片，WP2 尚未整体验收。

## 已实现行为

CLI 的 `--commit` 原已进入 HTTP 请求，本次修复 handler → Indexer → 数据库的丢失。revision、随机 generation 与结构在同一个事务发布，收据和 repositories.metadata.index_publication 一致。更新失败或提交前取消保留旧结构和旧标签；身份占位不代表发布完成。保留其他用户 metadata。

带完整 revision 的非空代码清单替换该仓已索引文件，删除/重命名会清理旧符号、AST、关系、向量及符号摘要。incremental、非事务、空清单、非完整十六进制 revision、声明解析失败的清单明确拒绝。无 revision 的旧请求按路径更新兼容，成功时清空旧 revision 并发布 version_unknown。已有 publication 禁止被非事务写入覆盖。

同仓整次运行使用数据库 session advisory lock，固定 context 的 DB 操作到持锁连接，覆盖派生写入，避免旧嵌入落到新结构。取消等待、提交失败和派生失败均释放会话；无法确认解锁则丢弃连接。跨仓 file ID 重用明确拒绝；AST/edge upsert 不允许占用另一文件/源的身份，相关事务整体回滚。

## 实际验证

专用 PostgreSQL 17.11 / pgvector 0.8.6，Go 1.25.7，真实 Ollama qwen3-embedding:0.6b / 1024 维。新证据保存于 [WP2 结果目录](../../tests/benchmarks/mattermost/results/2026-10-25-wp2-publication/)，与 WP1 原始结果分开。

| 验证 | 结果 |
| --- | --- |
| make test | 通过 |
| make test-integration，真实数据库与模型 | 通过 |
| CI 包范围 atomic 全量覆盖率 | 通过，总计 70.0%，CI 阈值 50%，目标 90% 未达到 |
| HTTP revision 透传与结构收据；错误 revision/incremental 返回 400 | 通过 |
| A→B、同内容重索引、删除/重命名、旧向量/摘要清理 | 通过 |
| 写入失败、提交前取消、首次失败仅身份占位、单连接无泄漏 | 通过 |
| 并发发布实际等待 PostgreSQL advisory lock；等待取消；前一代嵌入完成后新代发布 | 通过 |
| 模型失败与提交后取消保留结构代际；后续请求仍能取得锁 | 通过 |
| 两仓同路径且不同 ID；file/node/edge 身份冲突拒绝且保留原数据 | 通过 |

存储/身份变更已检索全库 CREATE TABLE 来源（迁移、初始化、测试与 CI）；本切片复用现有 JSONB，不修改迁移或增添 DDL。默认全量的六个历史跳过项与非阻断检索/mobile smoke 观测边界沿用 [WP1 全量报告](2026-10-25-full-suite-validation.md)，未把 PASS 等同所有语言/检索能力已验收。本轮未重跑完整 Mattermost 性能基准；此前 WP1 固定切片与初态结果保留原报告。

## 剩余工作与回退

当前 revision_status=reported，只是调用者声明，尚未核验 Git 与内容 manifest；现有查询尚未固定 ReadScope。SourceRef、规范化相对路径、repo scoped 身份与旧 scope 不可用错误继续推进。CA-06/07/17 不整体关闭，WP2 不标记完成。

没有迁移回退；回退代码不会删除结构，但旧服务不会维护 publication。若恢复旧写入代码，必须将已有 publication 当作失效并重新索引，不能保留字段后仍宣称一致发布。新的完整清单替换语义只适用于显式带 revision 的请求，调用者应先确认提交的清单范围。
