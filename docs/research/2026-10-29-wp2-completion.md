# WP2 完成：Git 字节证明与查询版本闭环

日期：2026-10-29。起点 `f80966d`，工作区干净；远端 main 为 `eb4e7cc`，本地原有 11 个尚未推送提交。用户授权完成 WP2 后提交并推送 main。

## 完成内容

CLI 的显式 --commit 现在从完整提交的原始 Git blob 创建私有快照，解析、checksum、证明字节均来自同一内容；当前工作区、checkout/smudge、export substitution 不参与。支持 SHA-1/SHA-256、CRLF/中文。parse 可输出带证明的离线 bundle，index 可复用 revision 与 repo_v1。

source_manifest v1 包含原始 commit、必要 tree 对象与本次已索引文件字节。服务端在任何数据库写入前独立校验对象 hash、目录成员、regular blob、SHA-256、大小、范围和精确文件集合，禁止路径逃逸与混入伪造字节。结构与 manifest digest 同事务发布，状态为 git_content_verified；失败不改旧代际。该状态不认证远端 URL、作者或 AST 语义。旧 bundle 继续 reported/version_unknown。

所有现有查询均已提供可选 scope。多仓 scope 在一个 REPEATABLE READ 快照核对和读取，SourceRef 覆盖主符号、邻居和 chunk 对应符号；查询向量预先在事务外生成。同一事务的图读取串行完成各结果集，避免并发复用单连接。图/chunk 读取失败、超出声明仓库、失效 generation 均显式失败，成功响应在事务与来源检查完成后才发送。QA JSON 与 Markdown 保留来源；旧检索文本明确标记 embedding_text。

CLI/SDK 可导出/复用 scope 文件，并在 JSON 响应保留来源。完全省略 scope 的请求继续兼容，不能据此声称固定版本。没有新增 DDL；production migration 的来源检查与全量数据库回归已执行。

## 验证结果

专用 PostgreSQL 17.11 / pgvector 0.8.6，端口 55445；Go 1.25.7。真实模型为本机 Ollama qwen3-embedding:0.6b / 1024 维。证据保存于 [2026-10-29-wp2-complete](../../tests/benchmarks/mattermost/results/2026-10-29-wp2-complete/)。

| 验证 | 结果 |
| --- | --- |
| CLI/API 构建、快速全量测试 | 通过 |
| CI 包范围真实 PostgreSQL/Ollama + atomic 全量测试 | 通过，覆盖率 69.7%，高于 CI 50%，90% 目标未达到 |
| Git SHA-1/SHA-256、CRLF/中文与离线 bundle round trip | 通过 |
| 修改 commit/tree/字节、伪造匹配 checksum、缺项/重复项、错误范围/路径/mode | 拒绝，首次失败不创建仓库身份，旧发布保持 |
| 同内容、A→B、删除/改名、空清单/不支持模式、写入错误与取消 | 新旧真实数据库回归通过；空/增量版本发布明确拒绝 |
| 多仓 search keyword/vector/hybrid、QA、关系、传递关系、chunks | scope 与 SourceRef 一致；旧 scope 拒绝 |
| 跨仓邻居未声明、图 SQL 故障、单连接释放、模型 I/O 在事务外 | 正反例通过 |
| 新 CLI scope 文件、旧请求/旧身份迁移兼容 | 通过 |

完整运行保留六个历史跳过项；未改变质量阈值或将真实模型替换成空向量。部分旧 smoke/检索评估仍是非阻断观测，测试 PASS 不等于其业务能力全部验收。整体覆盖率从前一切片 70.7% 变为 69.7%，新增代码已覆盖关键不变量，尚无 90% 的全项目覆盖率声明。

构建后的 CLI→API→真实模型还运行了独立生成 Git 仓库的两仓验收：工作区改成 Dirty 后，显式 commit A 仍索引原始 CRLF 字节；两个 repo 使用同一 commit；scope 文件用于 QA/impact；提交 B 改名后同仓重索引成功、旧 scope 返回 409。完整收据和来源 JSON 在 live/。这是功能验收，不是 Mattermost 20 题相关性或新的性能基准。

## WP2 验收范围

WP2 的发布、来源身份与一致读取契约已完成，可以进入 WP3。当前只保留一个结构代际；不支持的空清单/增量版本发布保持拒绝。证明覆盖 indexed_files，全面发现/跳过清单、原文字节持久化与读取、关键词/embedding 解耦由 WP3 完成。没有宣称整个项目、G1、原文读取或检索质量已经完成。

本次 main 推送结果以最终 git/远端核对为准；本报告记录提交前的功能与本地验收事实。后续 CI 状态另以实际工作流结果报告。
