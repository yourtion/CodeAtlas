# WP2 设计决策：当前结构代际与来源可信边界

日期：2026-10-25。状态：首个实现切片；WP2 尚未整体验收。

## 决策

每个 repo 暂时只保留一个当前结构 generation。结构写入、旧数据删除、revision 与 generation 在同一 PostgreSQL 事务提交。仓库存在仅表示身份已创建；metadata.index_publication 存在且 structure_status=structure_ready 才表示该结构事务已完成。generation 是随机 UUID，每次成功提交产生新值，相同内容重索引也产生新代际。

HTTP 的 commit_hash 透传到 Indexer。接受完整 40/64 位十六进制 revision，保存为小写；它目前是调用者声明，revision_status=reported，不能视为已核验 Git 内容。旧请求缺 revision，成功写入时明确清空旧标签并发布 version_unknown，避免旧 revision 留在新内容上。保留其他 metadata 字段。失败/取消发生在提交前时，旧结构、旧标签和 generation 不变。

带 revision 的请求是完整的“本次索引代码清单”，成功替换该仓已存代码文件，包括删除与重命名；不是整个 Git 仓库已全部支持/覆盖的声明。空清单、incremental、非事务写入目前无法完整表达版本发布，先明确拒绝。无版本旧请求保持按路径更新兼容语义。共享 external 占位文件不属于用户仓版本清单；旧存储将其挂在首次索引的仓库下，本次完整替换必须保留它。

相同 repo 的整个索引运行（包括派生写入）使用 PostgreSQL session advisory lock 串行化。通过 context 将该 DB 的操作固定到持锁连接，支持连接池仅一条连接、跨请求/跨进程竞争、取消等待和失败释放；worker 复用该会话。锁只协调索引入口，直接 CRUD 不构成正式发布 API。非事务旧索引不能覆盖已发布代际，必须明确拒绝。不同 repo 的文件 ID 相撞时拒绝事务，避免旧 parser 全局身份把另一仓数据占用或误连；将来改为 repo scoped ID 时再迁移。

结构提交后 embedding 仍是可选派生状态，运行收据独立返回 embedding_status。首个切片的 publication 只承诺结构就绪，不承诺向量齐全或 graph 增强已经完成。锁覆盖到派生结束，防止前一代嵌入在下一代结构提交后写回。

## 后续读取与来源契约

后续 ReadScope(repo, revision, generation) 使用一致读事务，先严格核对当前 publication，并在同一快照读取内容。旧 scope 已被替换时明确返回不可用；不将最新路径内容冒充旧版本。现有查询尚未接入此接口，首个切片不宣称查询已固定代际。

SourceRef 将包含 repo、revision、generation、规范化仓库相对 path、原文字节哈希和半开 byte_range；行号用于展示。先引入能验证的 manifest 与原始字节身份，再标记来源 verified。当前旧 parse bundle 只有调用者提供的 checksum/路径，不能从中证明 Git revision，所以 reported 状态保持显式。

原文和长期历史版本分别由 WP3 与后续需求处理；未保留的内容明确不可用。首个切片复用 repositories.metadata JSONB，不改既有迁移或新增尚未确定的 SourceRef DDL。

## 验证

第一切片覆盖 A→B、同内容重索引、删除/重命名、空输入/不支持模式、失败与取消保留旧版本、并发发布、派生阶段竞争、两仓同路径与身份冲突；使用真实 PostgreSQL、最大连接数 1/多连接和 production migrations。运行快速与真实全量测试；存储来源检索包含迁移、测试、初始化脚本及 CI。

剩余验收：CLI manifest/Git 与内容校验、repo scoped 身份迁移、ReadScope、一致读取、SourceRef 与旧引用不可用错误。它们完成前，CA-06/07/17 只能记录部分进展，不能关闭 WP2。
