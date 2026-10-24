**CodeAtlas：项目价值、开源替代方案与迭代取舍**

分析日期：2026-09-21～22。代码基准：`d14de3fcf5986f569d21878a8192d43d76dcb8de`。

目标确认：2026-10-23，维护者明确以“有差异化的开源项目”为首要目标。本次补充目标与投入标准；代码现状、实验和竞品事实仍对应上述分析日期，未对之后的版本重新评估。

后续讨论已将首期范围收敛为“按任务收集跨仓库代码、接口与已有说明”，长期知识沉淀可由外部系统承接。本文保留早期混编语言与影响分析的方向推演；当前优先级以[迭代指导](../development/iteration-guide.md)为准，真实公开案例见[验证候选](2026-10-23-cross-repo-validation-cases.md)。

**建议继续一次有明确退出条件的验证迭代，暂停通用平台的功能扩张。** 最值得验证的定位是：面向移动端混合语言工程，为开发者和 coding agent 提供可复查的变更影响与代码上下文。先选一组语言和一个真实工作流，证明收益，再决定是否继续建设独立产品。

这个判断以“有差异化的开源项目”为准：优先证明一个外部开发者能够复现、愿意持续使用的独特价值，同时控制维护成本。企业功能完整度和付费转化不作为本轮成败标准。目前没有外部用户留存证据，也没有在同一数据集上运行竞品，下面的功能对比不代表性能或准确率排名。

继续投入的理由是已有可复用的解析、存储、查询和评估代码，以及近期对 KMP 工程的实际适配。停止横向扩张的理由是：图谱、混合检索、MCP、影响分析都已有直接替代，而 CodeAtlas 尚未证明精度优势。

建议把差异化假设具体写为：“在选定的 Kotlin↔Java API 变更场景中，提供更可靠、可复查的跨语言影响依据。”验证时同时交付公开样例、可重复的对比脚本和失败边界。跨语言规则、真实反例与可复用评估集是值得持续积累的资产；功能清单、星标数和一次成功演示不足以证明差异化成立。具体交付与采用标准见[迭代指导](../development/iteration-guide.md)。

**现有实现已经是可运行的后端原型，但 README 对产品完成度的描述不够准确。**

| 能力 | 源码核实的现状 | 对后续投入的意义 |
| --- | --- | --- |
| 多语言解析 | Tree-sitter 解析器、并发池、跨文件两遍符号解析已实现；最新提交接入 `.mm`、将 `.ets` 映射到 TypeScript，并改进 Kotlin/Java import 消解 | 有工程积累；扩展名可识别不能证明 ArkTS 语义或跨语言调用正确 |
| 图与存储 | PostgreSQL 关系表、迁移、头文件与实现关联、直接与多跳调用查询均有实现 | 可保留；没有证据要求换图数据库或重写 Go 后端 |
| 检索 | keyword/vector/hybrid 三种模式；QA 上下文增加一跳 callers/callees，默认每侧取 5 个邻居 | 已经有上下文服务的形态；需要证明图扩展实际增益 |
| QA | 返回 JSON 上下文和 Markdown prompt，不负责调用 LLM 生成最终答案 | 这是已有设计中的边界，适合发展为 agent 工具，不需要先补一个聊天产品 |
| 影响分析 | `impact --symbol` 查询多跳可达集合，按最短距离分层展示；不是完整父子路径，也没有从 Git diff 到影响报告的完整流程 | 值得扩展成具体工作流，但“图可达”不能直接等同“行为必受影响” |
| 增量更新 | 有 checksum 筛选与批量 upsert；身份一致性、删除/重命名和陈旧边处理需要验证 | 是正确性要求，不能只作为性能优化看待 |
| Web | 当前页面用延时模拟上传成功，没有真正调用后端 | 不应把它描述为完成的搜索、图谱或问答产品 |
| 评估 | 有图与检索评估器、fixture 真值、质量报告和 CI | 这是可利用的资产，但数据集和指标仍不足以证明实际效果 |
| 团队能力 | 当前鉴权是全局 Bearer token 白名单；没有检视到完整的用户/仓库授权模型或 MCP 服务 | 可先用于受控内部试用；企业产品需要另行验证和建设 |

上述判断对应：[解析与消歧](../../internal/schema/mapper.go#L63)、[混合检索](../../internal/retrieval/hybrid_retriever.go#L69)、[QA 实现](../../internal/qa/service.go#L76)、[QA 原设计](../superpowers/specs/2026-07-06-qa-context-engine-design.md#L1)、[impact 展示边界](../../cmd/cli/impact_command.go#L162)、[模拟上传](../../web/src/App.svelte#L17)、[鉴权](../../internal/api/middleware/auth.go#L10)。

按 Git 跟踪文件统计，项目约有 2.8 万行非测试 Go 和 4.5 万行 Go 测试，共 112 个 Go 测试文件；统计包含示例和 fixture。它已有显著维护成本，代码规模本身不是继续投入的理由。

**本次运行揭示的首要问题是关系正确性，不是缺少更多语言。**

2026-09-21 在本地 Go 1.25.7 / macOS arm64 下完成了 CLI 构建和 `make test`，20 个包级测试目标均通过。第一次运行因沙箱禁止 httptest 监听本地端口失败，放开该环境限制后重跑成功。`make test` 使用 `-short`；本次没有运行真实 PostgreSQL 和 embedding 的全量集成评估，也没有测得新的覆盖率。仓库的 90% 是目标，当前 CI 配置的覆盖率门槛为 50%，两者不能混为已达到的指标。[测试命令](../../Makefile#L46)、[CI 门槛](../../.github/workflows/test-coverage.yml#L114)。

随后用当前 CLI 解析了一个独立的 10 行 Go 样例：

```go
package example

type A struct{}
type B struct{}

func (a A) Run() {}
func (b B) Run() {}

func UseA(a A) { a.Run() }
func UseB(b B) { b.Run() }
```

实际输出为 `UseA → B.Run`、`UseB → B.Run`，第一条是错误关联。源码解释了原因：查候选时剥掉 receiver，只保留方法短名；同文件多个候选按 symbol ID 排序选第一个。排序确定不等于语义正确。这个反例只证明该场景失败，不代表项目整体准确率为某个数值。[短名查找](../../internal/schema/mapper.go#L225)、[同文件候选选择](../../internal/schema/mapper.go#L270)。

对 CodeAtlas 工作区自身执行默认 `parse`，扫描 282 个文件，返回 218 个文件结果、3,400 个符号和 11,423 条关系；10,496 条 call 中 5,380 条有 target ID。错误记录共 66 条：64 条是 JSON/Markdown/YAML/SQL/CSS/HTML 没有解析器，另有 2 条 C++ 语法错误。部分错误仍保留解析结果，因此日志错误数与失败文件数不同。这个工作区含测试和故意构造的语法样例；这些数字只是自用检查，**有 target 的比例不是精度，未解析比例也不是漏报率**。但它确认了默认扫描与支持范围不一致，且现有“代码/文档”定位中的文档处理还不完整。

另外两项应在新功能之前解决：

- **增量身份契约存在明显风险，尚未用数据库复现。** 解析器的 file ID 由路径与 checksum 共同决定，内容变更会生成新 ID；文件 upsert 按 `(repo_id, path)` 冲突更新，却保留数据库旧 file ID。后续符号仍携带解析输出的新 ID，需要验证外键一致性。当前主索引路径也未检视到删除文件、删除符号和旧边回收的完整流程。[ID 生成](../../internal/schema/mapper.go#L66)、[upsert](../../pkg/models/file.go#L163)、[增量筛选](../../internal/indexer/indexer.go#L631)。
- **评估不能及时识别某些错误命中。** 检索评估按符号名称计算命中，`RelevantFiles` 没有参与匹配；同名错误实现可能被计为正确。此外，第一条检索真值有 16 个相关符号，固定 Top-10 的 recall 理论上最多 62.5%，低于默认 70% 阈值，需要重新设计 k、真值粒度或门槛。[评估逻辑](../../internal/quality/retrieval_evaluator.go#L38)、[检索真值](../../internal/quality/fixtures/retrieval_ground_truth.go#L18)、[阈值](../../internal/quality/metrics.go#L121)。

最新的检索基线文件仍明确标注“数值待补”；对应集成测试在 embedding 不可达时跳过，而且目前仅记录检索指标、不对阈值失败。因此“CI 通过”不等于“真实检索质量达标”。7 月的图基线也早于 8 月解析器改动，不能作为当前真实仓库精度。下一轮需要重建基线，而不是延用 README 的 fixture 检测率作产品承诺。[检索基线](../superpowers/baselines/2026-07-31-retrieval-baseline.md#L1)、[检索集成评估](../../tests/integration/quality_gate_test.go#L316)。

**目前直接替代方案已覆盖多数基础功能。** 以下为 2026-09-21～22 查阅官方文档、许可证与部分源码的结果；“文档列出”表示能力声明，不表示本次实测验证。

| 项目 | 已公开的主要能力 | 核实到的边界或取舍 | 对 CodeAtlas 的影响 |
| --- | --- | --- | --- |
| [codebase-memory-mcp](https://github.com/DeusData/codebase-memory-mcp) | 本地二进制、持久图、MCP、Git diff 影响映射、自动更新、结构/文本/语义搜索 | 文档区分确定 CALLS 和未证明唯一目标的 USAGE；广泛语言覆盖不代表每种语言同等精度 | “本地代码图 + agent 上下文”已是直接竞争，轻量部署也是比较项 |
| [CodeGraphContext](https://github.com/CodeGraphContext/CodeGraphContext) | CLI/MCP、调用分析、watch、可视化、嵌入式或外部图后端 | 已提供可选 SCIP；C/C++ 精确模式需要编译数据库，否则回退 Tree-sitter | “接入 MCP/SCIP”都是可借鉴能力，本身不足差异化 |
| [code-graph-rag](https://github.com/vitali87/code-graph-rag) | 图检索、MCP、结构编辑、运行时调用叠加；Memgraph/Neo4j 等后端路径 | Kotlin/Swift 当前属于结构层，官方矩阵明确没有 CALLS 解析；部署依赖较多 | 移动语言深度可能有空间，但必须与其具体版本同条件比较 |
| [GitNexus](https://github.com/abhigyanpatwari/GitNexus) | MCP、混合搜索、上下文、impact、trace、Git diff 检测、分支索引 | 当前许可为 PolyForm Noncommercial；测试明确保留 Java→Kotlin 成员调用解析缺口 | 功能完整度参照；不能把它当 MIT/Apache 类开放商用项目，也不能仅凭缺口认定 CodeAtlas 领先 |

前三个项目当前根许可证均为 MIT：[CBM LICENSE](https://github.com/DeusData/codebase-memory-mcp/blob/main/LICENSE)、[CGC LICENSE](https://github.com/CodeGraphContext/CodeGraphContext/blob/main/LICENSE)、[CGR LICENSE](https://github.com/vitali87/code-graph-rag/blob/main/LICENSE)。GitNexus 单列为源码可见参照，许可证以其 [LICENSE](https://github.com/abhigyanpatwari/GitNexus/blob/main/LICENSE) 为准。

这里最重要的区别是“支持解析多种语言”和“能正确跨语言关联调用”。CGR 的 [语言矩阵](https://github.com/vitali87/code-graph-rag/blob/main/docs/architecture/language-support.md) 明确区分结构层与调用解析；GitNexus 的 [Kotlin JVM accessor 测试](https://github.com/abhigyanpatwari/GitNexus/blob/main/gitnexus/test/integration/resolvers/kotlin-jvm-accessors.test.ts) 对一个 Java 调用 Kotlin getter 的场景断言跨语言 CALLS 为空。它们提示值得验证的具体缺口，不能推广成“竞品都不支持跨语言”。

调研时找到的近期提交可证明这些项目仍有维护活动，但不证明其用户规模或效果：CGC [2026-09-06 版本提交](https://github.com/CodeGraphContext/CodeGraphContext/commit/2ef71b05a2ad1c5fd644c3ba52d77b502adaf1cf)、GitNexus [2026-09-21 修复](https://github.com/abhigyanpatwari/GitNexus/commit/5be80b1fc35df3c1bd9373a7eca213d484723fcd)、CBM [2026-09-22 提交](https://github.com/DeusData/codebase-memory-mcp/commit/e783f73d752f83b689451e3a7e48061cda1202f7)、CGR [2026-09-21 提交](https://github.com/vitali87/code-graph-rag/commit/053d53a5a5e5195b77bdab41820e99aac220a811)。日期按提交记录 UTC 标注；文档的 main 分支会继续变化。

**相邻方案进一步压缩了通用问答平台的空间。**

| 对象 | 本次确认的状态与用途 | 应如何参与对比 |
| --- | --- | --- |
| [aider repo map](https://aider.chat/docs/repomap.html) | Apache-2.0；已有按 token 预算选择定义、签名与相关文件的机制。源码使用名字匹配和图排名，不是编译器级调用解析 | 低成本上下文基线；不能只与“完全没有结构信息”的弱基线比较 |
| [DeepWiki-Open](https://github.com/AsyncFuncAI/deepwiki-open) | MIT；wiki、问答及 codemap 已实现，源码会对引用片段回查行号；不能把它描述为无引用的聊天工具 | 比较代码理解与导览；未核实其有确定性 PR 影响闭包，不把外链产品能力全部算入开源仓库 |
| [Continue](https://github.com/continuedev/continue/blob/main/README.md) | Apache-2.0；README 宣布不再积极维护，并列最终 2.0.0。官方已弃用 `@Codebase`/`@Folder`，转向 agent 文件/搜索工具、rules、MCP | 作为路线演变和代码参考，不列为仍高速迭代的竞品 |
| [Sourcegraph](https://sourcegraph.com/docs/api/mcp) / [SCIP](https://github.com/scip-code/scip) | Sourcegraph 商业产品已有精确导航、MCP、修订对比；当前不能整体称开源。SCIP 是独立 Apache-2.0 协议与工具生态 | 商业产品作能力参照，SCIP 作可选基础设施；协议接入不自动解决跨语言桥接 |

边界来源：[aider 实现](https://github.com/Aider-AI/aider/blob/main/aider/repomap.py)、[aider 许可证](https://github.com/Aider-AI/aider/blob/main/LICENSE.txt)、[DeepWiki codemap](https://github.com/AsyncFuncAI/deepwiki-open/blob/main/api/services/codemap.py)、[DeepWiki 许可证](https://github.com/AsyncFuncAI/deepwiki-open/blob/main/LICENSE)、[Continue 迁移指南](https://docs.continue.dev/guides/codebase-documentation-awareness)、[Sourcegraph 官方公开快照说明](https://github.com/sourcegraph/sourcegraph-public-snapshot)。

图谱的收益也不能预设为“答案更准”。Codebase-Memory 作者的 2026-03-28 预印本在 31 个真实仓库中报告：图方案答案质量 83%，文件探索方案 92%；图方案约使用十分之一的 token、工具调用减少约 2.1 倍。这是作者自报的特定实验，不是本次复测，也不是当前各产品的排名。它支持一个更合理的验证目标：**在质量达标的前提下降低探索成本，或在特定结构任务上减少漏报**。[论文摘要与版本](https://arxiv.org/abs/2603.27277v1)。

**建议把产品问题收敛为：“这次 API 修改会影响哪些调用点，我为什么应该相信这个结果？”**

现有代码最自然的起点是移动端混编工程。最近 `d14de3f` 的提交说明记录了 DMind KMP 工程适配，包括内部 import 消解改善；这说明有真实使用入口，但本次没有重跑 DMind，也没有独立验证其中的百分比。建议先做 Kotlin↔Java 的 API 变更场景，再根据真实需求扩到 KMP `expect/actual`、Swift↔ObjC/ObjC++ 或 ArkTS 桥接。不能一期同时承诺所有边界。

预期用户应能输入一个 diff 或符号，得到受影响候选、完整原因路径、源码定位、索引对应的 commit，以及无法确定的部分。核心价值取决于该结果在选定场景下的质量和使用成本；MCP、引用、置信度字段只是交付与解释手段，竞品也已具备其中多项。

| 优先级 | 应完成的工作 | 完成标准 |
| --- | --- | --- |
| P0：先让结论可信 | 修 receiver/作用域/重载消歧；保存解析来源、调用位置、候选及解析状态；明确 unresolved/ambiguous/external；核实并修复增量身份、删除/重命名、旧边回收 | 复现反例正确；不把无法确定的目标包装成确定调用；连续修改与全量重建结果一致 |
| P0：补可用基线 | 改检索真值身份匹配与阈值设计；准备可复现 embedding 配置；把服务不可达与质量达标分开记录 | 每次报告包含实际执行/跳过状态，固定语料、模型与版本；生成真实结果而非空基线 |
| P1：交付一个工作流 | 从 diff 映射 base/head 符号，再产出影响候选和原因路径；删除符号查 base 图；返回索引新鲜度、覆盖情况与截断状态 | 在真实 PR 上可由开发者逐条复查，不仅输出一棵看似完整的树 |
| P1：接入现有 agent | 少量 MCP 工具，例如查符号、取上下文、分析 diff、解释边、查索引状态；优先只读，控制结果与 token 预算 | agent 在任务中主动使用，并获得可测量的收益；避免堆几十个同质工具 |
| P2：按证据增强语义 | 为一组语言试验编译器/SCIP 后端，保留 Tree-sitter 快速路径；明确构建与覆盖要求 | 在同一数据集上精度收益足以抵偿配置、构建与维护成本 |
| 后续：有使用需求再扩展 | 轻量本地运行、CI 输出、团队共享、权限、更多语言 | 由试用阻力与复用需求驱动，不为功能表完整而做 |

SCIP 是可评估的集成点：现有生态列有 Java/Kotlin、JS/TS、C/C++ 等索引器，CGC 也已实践可选 SCIP。但它不是完整跨语言调用分析的现成答案，且更精确的索引往往需要构建信息。先测一门语言，避免重做所有编译器，也避免一开始建设通用插件平台。[SCIP 官方生态](https://github.com/scip-code/scip)、[CGC 可选 SCIP 说明](https://github.com/CodeGraphContext/CodeGraphContext#scip-indexing-optional)。

暂时保留 Go、PostgreSQL、现有 API、检索与评估分层。个人试用入口可以先降低启动步骤、允许不启用 embedding；是否增加嵌入式存储，应由安装流失和部署成本决定。不要同时维护两套后端来解决尚未证实的需求。

下一阶段暂缓完整聊天 UI、泛化 Agentic RAG、自动 wiki、多模态企业知识接入、3D 图谱和无用户驱动的新增语言。简单报告页或源码路径视图可以服务选定工作流，但不是一条独立平台建设线。

**建议用 4～6 周决定是否继续，而不是直接承诺半年路线图。** 以下是建议的试验预算与判断门槛，不是已经验证的效果承诺；假设一名熟悉仓库的维护者能持续投入，复杂编译器接入不包含在首轮承诺内。

| 时间 | 工作 | 决策点 |
| --- | --- | --- |
| 第 1 周 | 收集 2～3 个真实混编仓库及 20～30 个历史 PR；定义 50～100 个定位/变更问题；对比至少两个直接替代方案 | 若找不到真实用户、真实任务或替代方案的具体缺口，先转为现有项目适配层 |
| 第 2 周 | 修已知错误边与索引一致性；完成基准和报告；在独立保留集上验证 | 若目标场景质量无法达到团队可接受范围，不投入产品外壳 |
| 第 3～4 周 | 一个语言组合的 diff→影响路径，加最小 MCP 入口，接入真实日常任务 | 观察任务正确率、漏报、误报、token、耗时与索引维护成本 |
| 第 5～6 周 | 让 3～5 位目标开发者持续试用，复盘失败任务和重复使用 | 有持续使用及可重复收益才扩展第二组语言或团队能力 |

基准必须包括 `rg + 文件读取`、轻量 repo map、普通关键词/向量检索，以及至少两个直接竞品。固定仓库 commit、相同模型和任务预算，同时报告冷启动、增量耗时、人工配置时间。语言不支持应单列为覆盖缺口，不能用“不支持”制造虚假的精度胜利。

数据应覆盖同名 receiver、重载、接口分派、跨语言绑定、生成代码、删除/重命名和索引过期；把调参集与验收集隔离。历史 PR 的最终 diff 不能直接当全部真值，因为它可能包含顺手重构，或遗漏真正影响点；需要人工标注和反例。图指标要分内部/外部、确定/不确定、不同语言边界，并同时报告精度与覆盖率，避免靠少返回结果提高精度。

建议在试验开始前冻结门槛，例如：在目标任务的保留集上，高可信关系精度达到 95% 左右、关键影响点召回达到 90% 左右；同时比最强基线减少至少约 30% 的上下文或定位时间，且任务成功率不下降。另一个可接受结果是，成本相近但关键漏报显著减少。具体门槛应由使用场景确定，报告样本量与不确定性，不能凭少量满分 fixture 宣称通用 100%。

若达不到这些条件，或试用者持续回到现有工具，建议保留解析适配、跨语言真值和评估工具，把差异化部分贡献给/接到已有项目；停止维护完整平台。若目标只是解决自己或团队的具体问题，内部小工具也可能已经值得保留，不需要同时承担通用开源产品或商业化目标。

本轮只新增本分析文档，没有修改实现。临时运行证据保存在 `/private/tmp/codeatlas-analysis-test-2026-09-21.log`、`/private/tmp/codeatlas-self-parse-2026-09-21.json`、`/private/tmp/codeatlas-two-receivers.json`；临时文件可能被系统清理。复现样例与关键结果已完整记录在本文中。
