# WP2 设计决策：当前结构代际与来源可信边界

日期：2026-10-25；完成更新：2026-10-29。状态：WP2 已验收。历史切片决策保留，当前行为以下方“完成验收”为准。

## 决策

每个 repo 暂时只保留一个当前结构 generation。结构写入、旧数据删除、revision 与 generation 在同一 PostgreSQL 事务提交。仓库存在仅表示身份已创建；metadata.index_publication 存在且 structure_status=structure_ready 才表示该结构事务已完成。generation 是随机 UUID，每次成功提交产生新值，相同内容重索引也产生新代际。

HTTP 的 commit_hash 透传到 Indexer。接受完整 40/64 位十六进制 revision，保存为小写；它目前是调用者声明，revision_status=reported，不能视为已核验 Git 内容。旧请求缺 revision，成功写入时明确清空旧标签并发布 version_unknown，避免旧 revision 留在新内容上。保留其他 metadata 字段。失败/取消发生在提交前时，旧结构、旧标签和 generation 不变。

带 revision 的请求是完整的“本次索引代码清单”，成功替换该仓已存代码文件，包括删除与重命名；不是整个 Git 仓库已全部支持/覆盖的声明。空清单、incremental、非事务写入目前无法完整表达版本发布，先明确拒绝。无版本旧请求保持按路径更新兼容语义。共享 external 占位文件不属于用户仓版本清单；旧存储将其挂在首次索引的仓库下，本次完整替换必须保留它。

相同 repo 的整个索引运行（包括派生写入）使用 PostgreSQL session advisory lock 串行化。通过 context 将该 DB 的操作固定到持锁连接，支持连接池仅一条连接、跨请求/跨进程竞争、取消等待和失败释放；worker 复用该会话。锁只协调索引入口，直接 CRUD 不构成正式发布 API。非事务旧索引不能覆盖已发布代际，必须明确拒绝。不同 repo 的文件 ID 相撞时拒绝事务，避免旧 parser 全局身份把另一仓数据占用或误连；将来改为 repo scoped ID 时再迁移。

结构提交后 embedding 仍是可选派生状态，运行收据独立返回 embedding_status。首个切片的 publication 只承诺结构就绪，不承诺向量齐全或 graph 增强已经完成。锁覆盖到派生结束，防止前一代嵌入在下一代结构提交后写回。

## 后续读取与来源契约

ReadScope(repo, revision, generation) 使用一致读事务，先严格核对当前 publication，并在同一快照读取内容。旧 scope 已被替换时明确返回不可用；不将最新路径内容冒充旧版本。第二切片已接入文件列表与文件符号 API；search、QA 和调用关系尚未接入，不宣称全部查询已固定代际。

SourceRef 将包含 repo、revision、generation、规范化仓库相对 path、原文字节哈希和半开 byte_range；行号用于展示。先引入能验证的 manifest 与原始字节身份，再标记来源 verified。当前旧 parse bundle 只有调用者提供的 checksum/路径，不能从中证明 Git revision，所以 reported 状态保持显式。

原文和长期历史版本分别由 WP3 与后续需求处理；未保留的内容明确不可用。首个切片复用 repositories.metadata JSONB，不改既有迁移或新增尚未确定的 SourceRef DDL。

## 验证

第一切片覆盖 A→B、同内容重索引、删除/重命名、空输入/不支持模式、失败与取消保留旧版本、并发发布、派生阶段竞争、两仓同路径与身份冲突；使用真实 PostgreSQL、最大连接数 1/多连接和 production migrations。运行快速与真实全量测试；存储来源检索包含迁移、测试、初始化脚本及 CI。

第二切片已验证可选 repo_v1 迁移、文件/符号 ReadScope、SourceRef 与旧 scope 不可用错误。剩余验收优先处理 CLI manifest/Git 与实际内容校验，再接入其他查询；原文读取仍依赖 WP3。它们完成前，CA-06/07/17 只能记录部分进展，不能关闭 WP2。

## 第二切片决策：先闭合身份与读取

核对发现旧清理路径使用了与实际值不同的 external 路径，先改为按固定 file ID 保留共享占位并验证其他仓的依赖不被级联删除。随后先实施身份与读取，避免在尚可跨仓撞 ID、读取混合代际时增加来源标签。

新增显式 identity_scheme=repo_v1：在服务端统一将相对路径、文件/符号/AST/关系身份映射到 repo namespace，不修改调用者原始输入。新 CLI 直接解析的完整请求默认采用它；旧 bundle 与增量请求继续 legacy，调用者可显式选择。repo_v1 只接受非空、事务化的完整清单，迁移会替换整个索引，不与旧身份混用；不支持绝对路径、路径逃逸或共享虚拟文件作为代码清单。

ReadScope 使用只读 REPEATABLE READ 事务，在同一快照核对 repo/revision/generation 并读取文件与符号。新 scoped 文件列表及已有文件符号端点提供可用入口；旧查询仍保持兼容，不自动宣称 scoped。新请求中的旧 generation 返回 scope_unavailable，不静默取最新内容；已开始的读取可以在原快照完成。SourceRef 仅在相对路径、SHA-256 checksum 和字节范围有效时生成，并保留 publication 的 reported/version_unknown 状态。此切片尚未核验 Git/内容，也不提供原文读取，不能声称来源 verified。

## 完成切片决策：Git 字节证明与所有查询的可选 scope

显式 `--commit` 从指定完整提交的原始 Git blob 创建临时解析快照；不读取当前工作区作为该 revision，也不运行 checkout/smudge。路径为 Git 根相对路径，暂不支持把子目录当根。离线 bundle 携带 commit 原始对象、必要 tree 对象与本次解析文件的原始字节；服务端独立重算 Git SHA-1/SHA-256 对象身份、目录成员关系、源码 SHA-256、大小和范围。清单必须与上传文件集合完全一致。校验发生在任何数据库写入前，收据的 manifest digest 与结构同事务发布。

状态使用 `git_content_verified`，仅表示本次索引字节与给定 commit 对象匹配，不认证远端 URL、作者或解析出的语义。旧 bundle 仍为 reported/version_unknown，不自动升级。清单范围是 indexed_files，忽略/不支持文件的全面覆盖仍归 WP3；原文持久化与读取也归 WP3。

search/QA 接受显式 scopes 列表，关系/chunks 接受 scope 查询参数；多仓 scope 在同一个 REPEATABLE READ 快照验证。召回、图展开、chunk 取值和 SourceRef 生成均复用该事务；所有返回符号必须属于声明 scope，不吞掉越界或图 SQL 失败。查询向量在事务外预先生成。旧请求保留兼容行为，不宣称固定版本。JSON 与 Markdown 均携带来源身份，旧 vectors.content 明确标为 embedding_text，不能冒充文件原文。

## 完成验收：2026-10-29

上述 Git 字节证明、所有现有查询的可选 scope、CLI scope 文件与 SDK 来源字段已实现。真实 Git SHA-1/SHA-256、CRLF/中文、脏工作区、伪造证明、旧 scope、跨仓关系、失败回滚与资源释放均通过。完整 PostgreSQL/Ollama 测试和真实 CLI→API→模型两仓端到端验收通过；详见[完成报告](../research/2026-10-29-wp2-completion.md)。

接受的显式限制：每 repo 一个当前结构代际，空清单/增量版本发布拒绝；只证明 indexed_files 中的 regular blob，完整材料覆盖与原文持久化/读取交给 WP3。git_content_verified 不认证远端 URL、作者或解析语义，reported/version_unknown 兼容请求仍可用但不升级。未携带 scope 的旧查询不提供固定版本保证。该范围满足 WP2 的发布与来源身份契约，不代表第一阶段或全部检索质量已完成。
