# WP2：仓库身份与固定代际文件读取

日期：2026-10-25。起点 `e35204e`，工作区最初干净。本轮延续 WP2，不重复 WP1 性能归因。

## 行为与修复

核对上轮完整替换 SQL 时发现使用了 `<external>` 排除路径，而实际路径为 `__external__`。该错误会删除共享零 UUID 文件，并可能级联删除另一仓指向 external 符号的关系。改为按共享 file ID 保留，纯身份常量集中定义；反例真实创建两仓和共享依赖后重索引占位所属仓，验证文件、符号与另一仓依赖保留。

新增 `identity_scheme=repo_v1`，在 Indexer 公共入口复制并统一转换路径、文件、符号、AST parent 和关系引用。相同 bundle 可上传到两个 repo，不修改调用者输入。路径必须是相对路径；拒绝逃逸、Windows/绝对路径、规范化后重复路径、虚拟文件及清单外引用。新 CLI 的完整 --path 请求默认启用，--input/增量保持 legacy；显式 repo_v1 只接受非空、无失败文件的事务化完整替换。旧身份迁移通过完整清单替换，publication 返回实际方案。

新增文件列表与文件符号的 scoped 读取。ReadScope(repo,revision,generation) 在一个只读 REPEATABLE READ 事务中核对发布并读取数据；所有带 context 的 repository 查询都固定到该快照。并发发布可完成，新请求的旧 generation 返回 scope_unavailable，正在执行的旧快照读取仍能一致完成。支持单连接，异常与取消无事务泄漏。

每个文件/符号返回 SourceRef 的相对路径、SHA-256、半开 byte_range 与完整 scope，保留 reported/version_unknown 状态；不合格旧数据返回 source_identity_unavailable，不猜测路径或 hash。最多 1,000 项，超过明确拒绝，不返回无提示的部分结果。未带任何 scope 参数的旧文件符号接口保持兼容。

同时保护旧 POST /files：持同一个仓库锁检查 publication，已发布仓库要求重新索引，不能绕过 generation 修改结构；未发布仓库的旧上传仍成功。

## 验证

专用 PostgreSQL 17.11 / pgvector 0.8.6，端口 55444；Go 1.25.7。完整运行使用真实 Ollama qwen3-embedding:0.6b / 1024 维。证据位于 [2026-10-25-wp2-scoped-read](../../tests/benchmarks/mattermost/results/2026-10-25-wp2-scoped-read/)。

- 构建 CLI/API：通过。
- make test：通过。
- CI 包范围真实全量测试，atomic 覆盖率：通过，**70.7%**；未达到 90% 目标。
- 跨仓同路径、命名空间全引用转换、输入不变性与确定性：通过。
- legacy→repo_v1 完整替换、旧 scope 拒绝、reported→version_unknown：通过。
- 同一事务中 A 读取后发布 B，再读仍为 A；新事务旧 scope 失败：通过。
- prepared 查询保持原快照，嵌套事务/写入拒绝、单连接资源释放：通过。
- 非法/不完整 scope、另一仓文件、旧绝对路径、错误 hash、越界范围、超上限和取消：通过。
- 完整 HTTP 路由、旧文件符号响应、旁路写入拒绝、未发布仓库旧上传：通过。
- 共享 external 文件及跨仓依赖保留：通过。

默认全量仍有六个既有跳过项，记录于 full.log。检索/mobile smoke 的历史非阻断观测仍沿用上一轮限制，不把测试 PASS 等同所有检索/语言能力已验收。最终补充的 prepared 查询、嵌套事务及旧上传正例单独回归通过；未修改生产逻辑后重复全套。已检索全部 CREATE TABLE 来源，本轮没有 DDL 或迁移变更。

## 范围与下一项

当前 SourceRef 的 hash 来自索引元数据，revision 来自调用者声明；尚未验证实际字节与 Git commit/完整索引清单的绑定。相对路径是解析根目录下的约定，Git 根与前缀还需 manifest 核对。SourceRef 的出现不代表可信来源已完成，也不代表已保存原文。

下一项继续 CLI manifest/Git 与解析字节绑定及服务端核验。search、QA 和调用关系读取仍未接入 scope；原文读取留给 WP3。WP2 整体保持未完成，未重跑完整 Mattermost 性能基准，没有新的吞吐或内存承诺。
