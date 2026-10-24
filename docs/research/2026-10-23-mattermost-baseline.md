# Mattermost 一期：20 题现状基线与查询断点

日期：2026-10-23。CodeAtlas：`eb4e7cc139f148cb61c1bf56d9abeb0723e833b9`。

后续补测：维护者启动 Ollama 后，已完成 [2026-10-24 真实嵌入验证与查询复测](2026-10-24-ollama-validation.md)。下文保留 10 月 23 日无嵌入服务时的历史结果；当前模型通路与完整管道限制以新报告为准。

**结论：目前具备解析、入库、符号搜索和局部关系读取的基础，但距离“按任务收集可信的跨仓库上下文”还有几层关键缺口。** 本次发现了可以复现的入口漏提取、错误调用边、证据文本不足、版本信息丢失和 HTTP 关联缺失。建议按这些断点分批推进，保留现有 Go、Tree-sitter、PostgreSQL、CLI/API 基础。

本轮只生成题集、运行诊断并整理建议，没有修改产品实现。按维护者要求，**先讨论并确定实施范围，再进入功能开发**。下文优先级是建议，不是已经批准或完成的改造。

## 范围与证据强度

Mattermost 已确认为一期案例；A 是按当前任务收集代码、契约和已有说明，B 的长期知识沉淀继续允许外部系统承担。

- 主仓库固定为 [`5e4e72f`](https://github.com/mattermost/mattermost/tree/5e4e72fb34096b064351be7f1dc7e4d66e24fd42)，mobile 固定为 [`9ccfa0e`](https://github.com/mattermost/mattermost-mobile/tree/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4)。它们是静态取证快照，未验证运行兼容性。
- 下载 29 份完整文件，含相关实现、同名干扰项、OpenAPI、README 和许可文件；没有只截取答案行。具体范围见 [manifest](../../tests/benchmarks/mattermost/manifest.json)，不是两个完整仓库。
- [20 道问题及源码依据](2026-10-23-mattermost-questions.md)：6 单仓、6 跨仓、4 链路、4 长问题。由大模型生成，再逐项核验固定源码；4 题为英文，其余以中文任务表达为主。
- 共 62 个题内必要证据项全部核验通过，跨题重复计数。这是探索集，尚无独立人工保留集；必要证据清单也不等于充分答案。
- 使用真实 CLI、生产索引/QA API、独立 PostgreSQL 数据库。保存了 [原始响应和汇总](../../tests/benchmarks/mattermost/results/2026-10-23/summary.json)；[复现说明](../../tests/benchmarks/mattermost/README.md)包含每个阶段的介入条件。

当前 QA 接口返回上下文与 prompt，本轮没有让另一个模型生成最终答案，**不提供答题准确率**。命中文件、出现结果块和路径成立是不同指标。没有运行 Mattermost 服务、iOS 应用或全仓性能测试，也未执行与本次文档工作无关的产品全量测试。

## 已执行结果

| 指标 | mattermost | mattermost-mobile |
| --- | ---: | ---: |
| 输入文件 | 15 | 14 |
| 解析成功文件 | 10 | 12 |
| 解析元数据报告失败 | 0 | 0 |
| 符号 | 2,259 | 390 |
| AST 节点 | 352,364 | 65,843 |
| 关系记录 | 8,880 | 1,693 |
| 格式化解析 JSON | 166,821,033 bytes | 30,817,098 bytes |
| 实际索引接口结果 | success | success |
| 服务端单次索引耗时 | 89.30 秒 | 17.31 秒 |

这些只是本机一次切片运行数据。两仓输入合计约 1.72 MB，格式化解析输出约 197.64 MB；完整 AST 的存储/传输代价值得测量，但目前不足以外推全仓吞吐。最初 Python 大请求上传遇到本机 ENOBUFS，随后用 curl 上传相同数据成功；不把初次传输故障归因于 CodeAtlas。

数据库最终有 22 个代码文件及 1 个虚拟外部文件、2,649 个符号和 10,573 条边。两个请求都传入 commit SHA，但保存的 `commit_hash` 均为空。实际符号边中，跨仓库边为 0。[数据库原始统计](../../tests/benchmarks/mattermost/results/2026-10-23/database-before-diagnostic.json)

本机没有运行嵌入服务，索引选择 `skip_vectors=true`。为了把环境与产品缺口分开，进行了四组查询：

| 阶段 | 条件 | 20 题结果 | 能说明什么 |
| --- | --- | --- | --- |
| 原状 keyword | 真实索引，未生成向量/文本行；原始问题 | 20 个 HTTP 200，全部空结果 | 跳过向量后，关键词也没有可搜的 chunk |
| 原状 hybrid | 同一索引；原始问题 | 20 个 HTTP 500；日志为嵌入端点拒绝连接 | 当前默认路径在此条件下没有自动退回 keyword；不能评价语义模型质量 |
| 文本诊断／原问题 | 在隔离库补入 2,630 条现有默认分块文本，embedding=NULL | 20 个 HTTP 200；仅 MM13 有结果块 | 7 题被预处理成空查询；MM13 实际只剩 URL 与 HTTP，不能算链路理解 |
| 文本诊断／简单关键词 | 同一诊断库，分别使用预先记录的 diagnostic_query | 20 个 HTTP 200；全部有结果块 | 简单标识符能驱动底层召回，但不保证关键文件、方法或证据齐全 |

诊断介入只使用原始 parser 生成的 signature/docstring/semantic_summary，没有注入答案、额外正文或伪造向量。它不是正常索引成功的替代证明。NULL 向量还会使当前 SourceFetcher 读取失败，因此**不使用这组响应计算正常产品的源码完整率**；正文缺口另通过默认分块逻辑和解析输出审计确认。具体介入及限制见 [run-notes](../../tests/benchmarks/mattermost/results/2026-10-23/run-notes.json)。

## 逐题观察

所有题在“原状 keyword”下均为空、在本次“原状 hybrid”下均为环境错误。下表进一步定位文本具备后的断点。文件覆盖包括主命中及一跳邻居，按 repo+path 去重，是宽松诊断指标，不能作为答案通过。默认文本中的锚点数量只衡量必要证据子串是否存在。

| ID | 类型与关注点 | 必要证据在默认文本中 | 原问题有结果块 | 简单关键词命中必要文件 | 主要断点 |
| --- | --- | ---: | --- | ---: | --- |
| MM01 | 单仓：长度检查及顺序 | 0/2 | 否 | 1/1 | 找到函数仍缺检查表达式和顺序 |
| MM02 | 单仓：update/patch 路由 | 0/2 | 否 | 1/1 | 缺路由注册正文；不能由名称猜 HTTP 方法 |
| MM03 | 单仓：同步维护约定 | 0/2 | 否 | 1/2 | 函数内注释未进入默认文本，约定不是 call |
| MM04 | 单仓：临时消息与失败处理 | 0/2 | 否 | 1/1 | 缺函数体内状态与执行顺序 |
| MM05 | 单仓：Swift 空正文及附件 | 0/2 | 否 | 1/1 | 缺条件判断与 JSON 构造 |
| MM06 | 单仓：Web 线程兼容封装 | 0/2 | 否 | 1/1 | 缺委托与默认参数的实现证据 |
| MM07 | 跨仓：客户端到 Go HTTP | 1/3 | 否 | 2/3 | 移动 REST 方法漏提取，缺 HTTP 连接 |
| MM08 | 跨仓：附件字段映射 | 0/3 | 否 | 2/3 | OpenAPI 未索引，缺字段映射 |
| MM09 | 跨仓：临时标识与幂等范围 | 1/4 | 否 | 2/3 | 缺请求到模型映射和去重条件 |
| MM10 | 跨仓：线程默认方向差异 | 0/3 | 否 | 2/3 | 同名召回无法完成跨端参数比较 |
| MM11 | 跨仓：有/无团队的搜索路由 | 0/3 | 否 | 0/2 | 召回 Web/Go SDK 同名方法，遗漏所需移动/路由文件 |
| MM12 | 跨仓：多个 createPost 职责 | 3/4 | 否 | 2/4 | mixin 方法缺失，业务 action 存在错误自调用 |
| MM13 | 链路：移动业务动作到 Go | 0/4 | 是，10 块 | 2/4 | 有候选但没有完整的请求与 HTTP 连接证据 |
| MM14 | 链路：Swift URL 到 Go 路由 | 0/4 | 否 | 2/4 | 能找到 buildApiUrl 与 Swift 调用者，跨 HTTP 断开 |
| MM15 | 链路：线程游标校验 | 0/3 | 否 | 1/2 | 缺客户端方法与服务端条件正文 |
| MM16 | 链路：query 到 flags | 0/3 | 否 | 1/1 | 缺读取、默认值、非法值与赋值过程 |
| MM17 | 长问题：附件变更上下文 | 0/4 | 否 | 3/4 | 契约缺失，尚无多子任务证据组装 |
| MM18 | 长问题：重试与重复风险 | 0/4 | 否 | 1/3 | 召回局部符号不足以解释状态、请求与保证边界 |
| MM19 | 长问题：统一校验及维护约定 | 1/4 | 否 | 1/3 | 缺约定扩展与多客户端上下文 |
| MM20 | 长问题：silent 契约与各端 | 0/4 | 否 | 0/4 | 关键词命中干扰内容；缺契约及 query/body 区分 |

表格来自 [summary.json](../../tests/benchmarks/mattermost/results/2026-10-23/summary.json) 和四份原始响应；问题全文、预期行为和禁止推断见[题集](2026-10-23-mattermost-questions.md)。

## 需要优先讨论的六个断点

### 1. 输入成功不代表任务材料覆盖

scanner 默认跳过没有 grammar 的 YAML/Markdown 等文件，解析统计只统计扫描入选文件。因此本次显示 22/22 成功，同时 3 个 OpenAPI、2 个 README 和 2 个许可文件没有进入解析结果。许可文件不一定需要参与任务检索；OpenAPI 与已有说明却是目标工作流的必要输入。62 个必要证据项中有 3 项来自未索引的契约文件。[scanner](../../internal/parser/scanner.go#L137)、[证据审计](../../tests/benchmarks/mattermost/results/2026-10-23/source-audit.json)

建议区分 discovered/indexed/skipped/failed，并记录原因；对 OpenAPI 和已有文档采用专门提取或文本分块，不要求它们伪装成代码符号。

### 2. 语言支持不等于实际语法与调用正确

`app/client/rest/posts.ts` 中的 `ClientPosts = (...) => class extends superclass` 只产出 5 个符号，没有单独的 REST `createPost` 方法。业务 action 内真实调用 `client.createPost(...)`，解析和实际关系 API 却返回 action 调用自身。这是一个已确认反例；数据库的其他自环不能据此全部认定错误。[结构审计](../../tests/benchmarks/mattermost/results/2026-10-23/structural-audit.json)、[实际 callees 响应](../../tests/benchmarks/mattermost/results/2026-10-23/mobile-create-post-callees.json)

源码位置为 [REST mixin](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/app/client/rest/posts.ts#L42) 和 [业务调用](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/app/actions/remote/post.ts#L155)。当前 JS 类提取关注 class_declaration，resolver 按短名查候选并偏好同文件，解释了这个失效方向；具体修复仍需最小反例验证。[JS parser](../../internal/parser/js_parser.go#L442)、[resolver](../../internal/schema/mapper.go#L265)

首批应覆盖真实 mixin/类字段/箭头方法语法，并保留 receiver、作用域与调用位置。不能确定目标时返回 unresolved/ambiguous，不能因为只剩一个同名候选就产生确定边。

### 3. 检索文本没有携带大部分必要证据

59 个必要证据项所在文件已解析，但默认 SymbolChunker 文本只覆盖全部 62 项中的 6 项。默认文本由 signature、docstring、semantic_summary 拼接；不是完整函数体。原始片段可能仍存在于 AST 节点中，**问题是任务检索与源码读取路径没有把它们交付出来**。[分块逻辑](../../internal/indexer/embedder.go#L188)

当前 QA 的 `source` 又来自 vectors.content，而不是独立的固定版本源文件读取。[SourceFetcher](../../internal/api/handlers/qa_handler.go#L48) 建议将源码 blob/SourceRef、可检索文本块、可选 embedding 分开。关键词和源码读取应在未配置模型时仍可工作；函数正文、邻近注释、契约条目应有各自来源。

### 4. 多仓库过滤还不是跨仓库关系

现有 API 能接收多个 repo_ids，但本次图没有跨仓库符号边，也没有 HTTP 操作、JSON 字段映射和维护约定这类关系的表达。QA 只扩展一跳，每侧默认最多 5 个邻居；其他独立传递调用 API 的存在，也不会自动把 HTTP 边界连起来。[关系类型](../../internal/schema/types.go#L138)、[QA 入口](../../internal/qa/service.go#L86)、[邻居配置](../../internal/retrieval/retriever.go#L71)

一期应先限定 Mattermost HTTP：客户端方法 → 请求构造 → HTTP operation → 服务端路由 → handler。operation 至少包含 workspace/service 身份、API 版本、method、规范化 path 与各自证据；相同路径本身不足以证明两个服务属于同一目标。缺少服务映射时保留候选关系。JSON 字段映射、源码中的维护约定另设关系类型，不能混入语言内 call。

### 5. 原始任务还没有被拆成证据需求

关键词 SQL 使用 `plainto_tsquery('simple', split_identifier(query))`。其中 `split_identifier` 会删除所有非 ASCII 字母和数字，包含中文；本次 MM01/MM03/MM04/MM09/MM11/MM15/MM18 实际变成空查询。MM13 唯一返回 10 个结果块，但实际 SQL 查询只是 `'url' & 'http'`，原来的链路任务信息已经丢失。英文长题又把大量自然语言词以 AND 组合。这里有明确的输入处理问题，不应笼统归因于“中文语义模型不好”。[实际归一化结果](../../tests/benchmarks/mattermost/results/2026-10-23/query-normalization.json)、[SQL 预处理](../../pkg/models/migrations/20260101000003_keyword_search.sql#L22)、[KeywordSearch](../../pkg/models/vector.go#L482)

目前没有任务分解、中文业务词到标识符映射或针对不同证据类型的召回。诊断条件下原问题仅 1/20 有结果、简单词 20/20 有结果，不能外推为向量方案的成绩。保留中文字符只修复输入损失，也不自动获得中英文跨语言检索能力。

后续可将长问题拆为入口、协议、实现、约定、未知项等子需求，分别召回后合并。要先让证据可获取，再固定真实嵌入服务评估 hybrid 与 keyword；是否引入 LLM 规划由对照结果决定，不先增加复杂 agent 编排。

### 6. 返回的上下文缺少可信边界

索引 API 接收 commit_hash 却没有传入 IndexerConfig，本次数据库实测为空。QA SymbolJSON 也未返回 repo_id、commit 或行号范围，部分内部错误未进入响应诊断。调用者无法可靠区分“没有关联”与“索引/提取/读取不完整”。[索引参数](../../internal/api/handlers/index_handler.go#L98)、[响应结构和源码读取](../../internal/qa/service.go#L44)

首期至少返回固定仓库版本集合、SourceRef、关系依据和 missing/unresolved/unsupported/failed 等原因。长期快照与发布设计见[迭代指导](../development/iteration-guide.md)；当前不必为第一次静态任务展示同时建设全部增量与跨版本能力。

## 建议的实施顺序，待讨论确认

| 批次 | 交付范围 | 验收重点 |
| --- | --- | --- |
| 第一批：证据与解析可靠性 | 固定版本透传、独立源码/文本块、跳过原因；修复本例 mixin 提取与错误自调用；区分标识符预处理与自然语言输入 | 按已知入口能取到 MM01/MM03/MM05 的必要正文/约定；MM12 不再把业务 action 误连自身；关闭 embedding 仍可读源和查词；不静默把中文任务当成空查询 |
| 第二批：一条真实跨仓链 | 明确的 HTTP operation、请求/路由前缀还原、OpenAPI 条目和少量字段映射 | MM07/MM08/MM13/MM14 的必要连接逐跳有来源；普通/ephemeral、query/body、同名方法反例不能误连 |
| 第三批：任务上下文交付 | 子需求召回、来源去重、关系与约定扩展、预算和缺口；JSON/Markdown 同源输出 | MM17～MM20 能提供足够证据与明确待查项；使用真实嵌入服务重测；比较 rg+阅读、现有版本、改进版本 |

这是三个有依赖的工作包，不宜立刻并行大改。第一批的验收也不是“20 题全部通过”；先使关键证据与错误边可控，第二批再证明差异化价值。每批保留原查询与历史结果，新增开发者提出的独立保留题，避免围绕这 20 题硬编码目录、符号名或答案。

建议架构保持单体，增加少量明确职责：

```mermaid
flowchart LR
  Manifest[固定仓库版本与文件清单] --> Analysis[代码与契约提取]
  Manifest --> Source[源码和文本块存储]
  Analysis --> Symbols[符号及语言内关系]
  Analysis --> Contract[HTTP 操作与字段证据]
  Symbols --> Query[任务上下文查询]
  Contract --> Query
  Source --> Query
  Embedding[可选向量索引] --> Query
  Query --> Pack[ContextPack：证据、来源、版本、缺口]
  Pack --> Consumer[开发者或 Agent]
```

先复用 `internal/parser/schema/indexer/retrieval/qa` 与 PostgreSQL，把 `chunks` 与 embedding 解耦；协议关系和普通 call 分开。可重建索引及其版本归 CodeAtlas 管，长期结论编辑与知识库写入留给外部系统。更多语言、微服务样本、全图 UI、自动修改代码和长期知识平台不作为这三批的验收条件。

**继续投入的判断应建立在第二批是否能交付可信的跨仓连接上。** 若只提高同名符号搜索命中数，尚不足以支撑差异化；若能稳定返回客户端、契约、服务端实现与维护约定，并清楚标出缺口，就形成了值得外部试用的最小价值。公开案例证明可行性后，仍需真实开发者任务验证使用价值。
