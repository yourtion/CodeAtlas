# Mattermost 一期探索题集：20 个源码核验问题

日期：2026-10-23。对应 CodeAtlas 工作基线：`eb4e7cc139f148cb61c1bf56d9abeb0723e833b9`。

**目的：发现当前“按任务收集跨仓库上下文”的断点。** 题集由大模型提出，再逐项回查固定版本的官方源码；它是探索集，不是独立人工标注的保留集。题目集中在消息创建、线程读取、字段映射与相关维护约定，不能代表整个 Mattermost 的任务分布。本文提供预期证据与行为，**不声称现有 CodeAtlas 已检索到这些证据或答对问题**。

## 固定范围与使用方法

| 仓库 | 固定版本 | 用途 |
|---|---|---|
| [mattermost](https://github.com/mattermost/mattermost) | [`5e4e72fb34096b064351be7f1dc7e4d66e24fd42`](https://github.com/mattermost/mattermost/tree/5e4e72fb34096b064351be7f1dc7e4d66e24fd42) | Go API/模型、Web TypeScript、OpenAPI |
| [mattermost-mobile](https://github.com/mattermost/mattermost-mobile) | [`9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4`](https://github.com/mattermost/mattermost-mobile/tree/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4) | React Native TypeScript、iOS Swift |

这两个 SHA 是静态取证版本，**不是已经部署验证的兼容发布组合**。Web 与 Go 位于同一仓库；移动端位于另一个仓库，因此“跨语言”不自动等于“跨仓库”。

机器数据在 [questions.json](../../tests/benchmarks/mattermost/questions.json)。每题的 `repo_scope` 是实际检索过滤条件；单仓题不得偷偷扩大到另一个仓库。查询不包含答案文件路径。MM02、MM06、MM10、MM16 为英文和明确标识符查询，用来帮助区分中文语义检索失败与代码结构失败；其余以中文任务表达为主。

执行时分别记录：

1. **索引覆盖**：所需文件是否被扫描；符号、完整代码块、注释、YAML 契约是否能够进入索引。未索引的材料不能当作查询没有相关结果。
2. **主问题召回**：保持原始 `query` 输入，记录候选、排名、仓库过滤及实际使用的检索模式。不要用答案路径或后面的诊断关键词暗中改写主查询。
3. **必要证据覆盖**：`required_evidence` 的锚点是真实连续源码子串，`source_line` 是固定版本中的定位行。可以辅助核对返回上下文是否包含必要证据；不能仅凭命中整个文件就算证据齐全，也不能要求回答逐字复制锚点。
4. **关联正确性**：是否区分普通调用、URL 构造、HTTP 方法/路径绑定、JSON 字段映射与注释约定；是否保留每一跳的依据。
5. **上下文可用性**：依据 `expected_behavior` 和 `forbidden_inferences` 检查范围、约束、未知项与伪链路。若系统当前只返回上下文，评估上下文能否支持这些行为，不能据此虚构端到端答题通过率。
6. **失败诊断**：主查询完成后再单独执行 `diagnostic_query`。它有意包含简单关键词，命中只能说明底层材料可能存在，不能回填主问题的成绩。

必要证据是最小核验清单，并非充分答案。例如 MM13 的 API 版本还需 tracking 中的 `urlVersion` 或 OpenAPI 路径；MM17 还需补充 Web 请求构造。严格评审仍要读取返回上下文和预期行为。源码切片本身不含应用/存储/运行证据时，正确输出应明确边界。后续应加入真实外部开发者提出、在实现前冻结的保留题。

## 题目概览

| ID | 类型 | 查询关注点 | 诊断关键词 |
|---|---|---|---|
| MM01 | 单仓 | 服务端创建消息时，在哪里拒绝过长正文？长度按字节还是字符计算，检查发生在图片代理相关处理之前还是之后？ | `rejectOversizedMessage` |
| MM02 | 单仓 | For updatePost and patchPost, which HTTP method and route suffix selects each Go API handler? Distinguish a full update from the patch endpoint. | `patchPost` |
| MM03 | 单仓 | 修改创建消息的权限或业务检查时，源码明确要求同步检查哪个相关功能？请提供这条维护约定的来源，而不只列出调用者。 | `createPostChecks` |
| MM04 | 单仓 | 移动端发送消息时，临时消息标识怎样生成，网络请求前是否先写本地记录，发送失败后哪些逻辑会标记失败或移除记录？ | `pending_post_id` |
| MM05 | 单仓 | iOS 原生发送消息在正文为空时是否一定不发请求？请找出与附件有关的条件，以及它构造的 JSON 字段。 | `fileIds` |
| MM06 | 单仓 | How does the Web getPostThread compatibility wrapper delegate to getPaginatedPostThread, and what default direction does the paginated implementation use? | `getPaginatedPostThread` |
| MM07 | 跨仓 | Web 和移动端发送普通消息分别通过哪个客户端入口提交，服务端如何把这个 HTTP 请求绑定到创建处理器？请区分 HTTP 关联与语言内函数调用。 | `createPost` |
| MM08 | 跨仓 | 准备排查 iOS 发送附件时字段丢失的问题：原生参数、HTTP JSON、服务端消息模型中的附件字段分别叫什么，接口规范如何描述它？ | `file_ids` |
| MM09 | 跨仓 | 移动端的临时发送标识如何写入请求，服务端消息模型用什么字段接收？这些证据是否足以证明失败重试永远不会生成重复消息？ | `pending_post_id` |
| MM10 | 跨仓 | Compare the default direction for Web getPaginatedPostThread and mobile getPostThread. Which server query parameter receives it, and does the server impose the same default as either client? | `getPostThread` |
| MM11 | 跨仓 | 移动端搜索消息时，有团队和没有团队分别走哪个接口？服务端是否有对应的两个路由注册点？ | `searchPostsWithParams` |
| MM12 | 跨仓 | 多个地方都叫 createPost：移动端业务 action、移动端 REST 方法、iOS 原生方法、Go API 处理器分别承担什么职责？哪些关联有证据，哪些不能只凭名字认定？ | `createPost` |
| MM13 | 链路 | 从移动端发送消息的业务动作出发，沿请求包装、URL 组装和 HTTP 边界追踪到服务端创建入口；每一步给出代码依据，并标出跨进程的那一跳。 | `createPost` |
| MM14 | 链路 | 追踪 iOS 原生发送消息从 JSON 组装到完整 URL，再到 Go 服务端路由注册的链路；说明基础地址、API 版本和端点分别由哪里提供。 | `buildApiUrl` |
| MM15 | 链路 | 移动端读取线程时，分页方向和时间游标怎样进入服务端，再传给应用层？当同时提供两种时间游标或不合法方向时，链路在哪里被拒绝？ | `getPostThread` |
| MM16 | 链路 | Trace set_online and silent from the create-post HTTP query into CreatePostFlags and CreatePostAsUserWithFlags. Explain their handler defaults and malformed-value behavior; stop at the application boundary. | `CreatePostAsUserWithFlags` |
| MM17 | 长问题 | 我们计划调整发送消息时的附件关联字段，但第一步只收集改动前的上下文，不修改代码。请覆盖 Web、React Native 和 iOS 原生发送入口，说明现有附件标识如何进入请求以及 Go 模型怎样接收，并找出接口规范中的类型和约定。输出应按仓库、语言和角色组织，附上证据；如果上传文件、服务端校验或旧客户端兼容性没有足够来源，请明确列为待查项，不要根据字段同名就推断整个流程已经打通。 | `file_ids` |
| MM18 | 长问题 | 我们遇到移动端发送消息后网络中断、用户又点重试的场景，希望先理解可能重复显示或重复发送的风险。请整理临时消息标识、先写本地记录、实际发请求、失败状态更新之间的顺序，并核对服务端模型是否接收这个临时标识。请区分客户端禁止自动重试的配置与服务器幂等保证；本轮只需要有来源的代码上下文和仍缺失的证据，不要在没有应用层、存储层或真实网络测试的情况下断言一定重复或绝不重复。 | `pending_post_id` |
| MM19 | 长问题 | 我们准备统一普通消息与定时消息的输入检查，同时避免客户端出现不一致体验。请先定位普通消息的权限、附件和正文长度相关检查，指出源代码中要求同步维护的约定，并说明过长文本为什么需要在某些处理之前被拒绝。还要收集 React Native 与 iOS 原生发送入口作为后续排查对象，但这次不要修改实现，也不要承诺已经找全所有客户端；定时消息实现或其他校验若没有被读取，请把它们作为明确的下一步验证项。 | `createPostChecks` |
| MM20 | 长问题 | 产品准备给集成发送的消息增加静默投递选项，需要先弄清接口契约与客户端改动范围。请收集服务端对静默参数的读取和传递方式、接口规范描述的适用对象及通知语义，并对照 Web 和移动端普通发送方法目前怎样构造请求。请分别标注规范声明、代码直接证明和缺少实现证据的部分，尤其不要把请求 body 里的同名字段当作 query 参数，也不要声称已经验证推送、邮件、未读计数和 WebSocket 的全部运行行为。 | `silent` |

## 每题证据与判定要求

### MM01 · 单仓

服务端创建消息时，在哪里拒绝过长正文？长度按字节还是字符计算，检查发生在图片代理相关处理之前还是之后？

范围：`mattermost`。诊断关键词：`rejectOversizedMessage`。

必要证据：

- [mattermost:server/channels/api4/post.go:66](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/server/channels/api4/post.go#L66)：检查使用 Unicode rune 数而非字节数。
- [mattermost:server/channels/api4/post.go:134](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/server/channels/api4/post.go#L134)：创建路径在图片代理处理前调用检查。

预期行为：

- 定位检查函数及创建入口。
- 说明以 utf8.RuneCountInString 计数且早于 PostWithProxyRemovedFromImageURLs；不要把 rune 等同于用户感知字素。

禁止推断：

- 不得声称该检查覆盖所有其他消息入口。

### MM02 · 单仓

For updatePost and patchPost, which HTTP method and route suffix selects each Go API handler? Distinguish a full update from the patch endpoint.

范围：`mattermost`。诊断关键词：`patchPost`。

必要证据：

- [mattermost:server/channels/api4/post.go:41](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/server/channels/api4/post.go#L41)：完整更新的路由注册。
- [mattermost:server/channels/api4/post.go:42](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/server/channels/api4/post.go#L42)：局部补丁也使用 PUT，但具有 /patch 后缀。

预期行为：

- 分别列出 PUT 单条消息路由和 PUT /patch。
- 以路由注册作为绑定依据。

禁止推断：

- 不能因函数名 patchPost 推断 HTTP PATCH。
- 不要求未核验的应用层更新行为。

### MM03 · 单仓

修改创建消息的权限或业务检查时，源码明确要求同步检查哪个相关功能？请提供这条维护约定的来源，而不只列出调用者。

范围：`mattermost`。诊断关键词：`createPostChecks`。

必要证据：

- [mattermost:server/channels/api4/post.go:77](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/server/channels/api4/post.go#L77)：源码注释明确要求定时消息检查同步维护。
- [mattermost:server/channels/api4/scheduled_post.go:29](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/server/channels/api4/scheduled_post.go#L29)：定时消息 API 的维护约定进一步指向应用层任务。

预期行为：

- 返回 createPostChecks 内维护约定并指向 scheduledPostChecks。
- 区分注释要求与已经证明两个实现完全一致。
- 如返回定时消息检查上下文，还应保留其要求同步 canPostScheduledPost 的进一步约定。

禁止推断：

- 不能只根据注释声称普通消息、定时 API 与后台任务的检查完全一致；应核对各自实现。

### MM04 · 单仓

移动端发送消息时，临时消息标识怎样生成，网络请求前是否先写本地记录，发送失败后哪些逻辑会标记失败或移除记录？

范围：`mattermost-mobile`。诊断关键词：`pending_post_id`。

必要证据：

- [mattermost-mobile:app/actions/remote/post.ts:90](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/app/actions/remote/post.ts#L90)：临时标识由已有值或用户与时间戳组成。
- [mattermost-mobile:app/actions/remote/post.ts:146](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/app/actions/remote/post.ts#L146)：先保存本地临时记录，再调用客户端发送。

预期行为：

- 找到远程 action 的完整 createPost 上下文，说明 pending id、初次 batch、catch 分支。
- 说明部分服务器错误会移除记录，其他分支写 failed=true；不承诺底层存储原子性。

禁止推断：

- 不能把同名 REST 方法误当作包含本地状态逻辑的函数。

### MM05 · 单仓

iOS 原生发送消息在正文为空时是否一定不发请求？请找出与附件有关的条件，以及它构造的 JSON 字段。

范围：`mattermost-mobile`。诊断关键词：`fileIds`。

必要证据：

- [mattermost-mobile:ios/Gekidou/Sources/Gekidou/Networking/Network+Posts.swift:15](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/ios/Gekidou/Sources/Gekidou/Networking/Network%2BPosts.swift#L15)：正文与附件采用 OR 条件。
- [mattermost-mobile:ios/Gekidou/Sources/Gekidou/Networking/Network+Posts.swift:19](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/ios/Gekidou/Sources/Gekidou/Networking/Network%2BPosts.swift#L19)：Swift 参数 fileIds 映射到 JSON 字段 file_ids。

预期行为：

- 说明正文为空但附件非空仍可进入发送分支。
- 列出 channel_id、message、file_ids 及来源。

禁止推断：

- 不能把 Swift 侧允许发起请求等同于服务端保证接收。
- 不能声称两个字段都空时会调用 completionHandler；可见分支没有这样做。

### MM06 · 单仓

How does the Web getPostThread compatibility wrapper delegate to getPaginatedPostThread, and what default direction does the paginated implementation use?

范围：`mattermost`。诊断关键词：`getPaginatedPostThread`。

必要证据：

- [mattermost:webapp/platform/client/src/client4.ts:2681](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/webapp/platform/client/src/client4.ts#L2681)：兼容包装器委托到分页实现。
- [mattermost:webapp/platform/client/src/client4.ts:2690](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/webapp/platform/client/src/client4.ts#L2690)：Web 分页实现默认向下查询。

预期行为：

- 给出包装器到分页方法的关联。
- 说明 Web 默认 direction=down；fetchAll 时 perPage 会变为 undefined。

禁止推断：

- 不能把移动端同名方法的 up 默认值作为 Web 默认值。

### MM07 · 跨仓

Web 和移动端发送普通消息分别通过哪个客户端入口提交，服务端如何把这个 HTTP 请求绑定到创建处理器？请区分 HTTP 关联与语言内函数调用。

范围：`mattermost`、`mattermost-mobile`。诊断关键词：`createPost`。

必要证据：

- [mattermost:webapp/platform/client/src/client4.ts:2615](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/webapp/platform/client/src/client4.ts#L2615)：Web 发送入口。
- [mattermost-mobile:app/client/rest/posts.ts:46](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/app/client/rest/posts.ts#L46)：移动端 REST 发送配置。
- [mattermost:server/channels/api4/post.go:25](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/server/channels/api4/post.go#L25)：Go 创建处理器注册。

预期行为：

- 关联两个客户端 POST 和 Go 注册点，结合 URL 构造或契约给出 /api/v4/posts。
- 指出跨仓连接基于 HTTP 方法与路径，不是 TypeScript 直接调用 Go。

禁止推断：

- 不能仅凭同名 createPost 自动建立已确认调用边。
- 不得扩充为全仓所有发送入口清单。

### MM08 · 跨仓

准备排查 iOS 发送附件时字段丢失的问题：原生参数、HTTP JSON、服务端消息模型中的附件字段分别叫什么，接口规范如何描述它？

范围：`mattermost`、`mattermost-mobile`。诊断关键词：`file_ids`。

必要证据：

- [mattermost-mobile:ios/Gekidou/Sources/Gekidou/Networking/Network+Posts.swift:19](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/ios/Gekidou/Sources/Gekidou/Networking/Network%2BPosts.swift#L19)：Swift 参数与 JSON 键映射。
- [mattermost:server/public/model/post.go:162](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/server/public/model/post.go#L162)：Go 模型与 JSON 键映射。
- [mattermost:api/v4/source/posts.yaml:53](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/api/v4/source/posts.yaml#L53)：OpenAPI 字段说明。

预期行为：

- 串起 fileIds → file_ids → Post.FileIds。
- 返回契约中附件字段的类型与说明；限制描述标明来源是规范。

禁止推断：

- 不能据此断言实际上传二进制文件的流程已覆盖。
- 不能把规范中的数量说明当作已核验运行限制。

### MM09 · 跨仓

移动端的临时发送标识如何写入请求，服务端消息模型用什么字段接收？这些证据是否足以证明失败重试永远不会生成重复消息？

范围：`mattermost`、`mattermost-mobile`。诊断关键词：`pending_post_id`。

必要证据：

- [mattermost-mobile:app/actions/remote/post.ts:100](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/app/actions/remote/post.ts#L100)：移动端填充请求字段。
- [mattermost-mobile:app/actions/remote/post.ts:155](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/app/actions/remote/post.ts#L155)：实际发送包含该字段的 newPost。
- [mattermost:server/public/model/post.go:163](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/server/public/model/post.go#L163)：Go 模型接收映射。
- [mattermost:server/channels/app/post.go:125](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/server/channels/app/post.go#L125)：存在明确限定为缓存窗口的去重机制。

预期行为：

- 证明 pending_post_id 从移动端对象进入 Go 模型的字段对应关系。
- 结合 deduplicateCreatePost，说明已有缓存窗口内去重机制且依赖客户端 pending id；这些证据不构成永不重复或跨故障场景的完整保证。

禁止推断：

- 不能从 PendingPostId 的名字推出 exactly-once 或服务端去重保证。
- 不能因为本题不要求存储实现而忽略已返回的应用层去重证据。

### MM10 · 跨仓

Compare the default direction for Web getPaginatedPostThread and mobile getPostThread. Which server query parameter receives it, and does the server impose the same default as either client?

范围：`mattermost`、`mattermost-mobile`。诊断关键词：`getPostThread`。

必要证据：

- [mattermost:webapp/platform/client/src/client4.ts:2690](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/webapp/platform/client/src/client4.ts#L2690)：Web 默认值。
- [mattermost-mobile:app/client/rest/posts.ts:90](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/app/client/rest/posts.ts#L90)：移动端默认值。
- [mattermost:server/channels/api4/post.go:920](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/server/channels/api4/post.go#L920)：Go 参数未传时局部值为空字符串。

预期行为：

- 分别报告 Web down、mobile up、API handler 未传值时为空字符串。
- 说明 handler 允许 up/down 并传给应用层；应用层最终默认行为未在切片中核验。

禁止推断：

- 不能因为命中同名符号而合并两个客户端默认值。
- 不能宣称空字符串在应用层最终等于 up 或 down。

### MM11 · 跨仓

移动端搜索消息时，有团队和没有团队分别走哪个接口？服务端是否有对应的两个路由注册点？

范围：`mattermost`、`mattermost-mobile`。诊断关键词：`searchPostsWithParams`。

必要证据：

- [mattermost-mobile:app/client/rest/posts.ts:196](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/app/client/rest/posts.ts#L196)：客户端依据 teamId 选择团队内或所有团队搜索。
- [mattermost:server/channels/api4/post.go:39](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/server/channels/api4/post.go#L39)：团队搜索注册。
- [mattermost:server/channels/api4/post.go:40](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/server/channels/api4/post.go#L40)：跨团队搜索注册。

预期行为：

- 列出两个 POST 端点和分别绑定的 Go 处理器。
- 分清跨团队搜索与跨仓库源码检索，不能被词面误导。

禁止推断：

- 不能把两个分支当作一次请求会串行调用的两个处理器。

### MM12 · 跨仓

多个地方都叫 createPost：移动端业务 action、移动端 REST 方法、iOS 原生方法、Go API 处理器分别承担什么职责？哪些关联有证据，哪些不能只凭名字认定？

范围：`mattermost`、`mattermost-mobile`。诊断关键词：`createPost`。

必要证据：

- [mattermost-mobile:app/actions/remote/post.ts:74](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/app/actions/remote/post.ts#L74)：业务 action 签名与本地状态职责。
- [mattermost-mobile:app/client/rest/posts.ts:43](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/app/client/rest/posts.ts#L43)：REST 方法签名。
- [mattermost-mobile:ios/Gekidou/Sources/Gekidou/Networking/Network+Posts.swift:13](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/ios/Gekidou/Sources/Gekidou/Networking/Network%2BPosts.swift#L13)：原生方法是独立实现。
- [mattermost:server/channels/api4/post.go:111](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/server/channels/api4/post.go#L111)：Go 请求处理器。

预期行为：

- 按仓库、语言、文件和职责分列四个候选。
- 指出 action 中 client.createPost 调用点，HTTP 路由可连到 Go；已读代码没有证明 TypeScript action 会调用 Swift createPost。

禁止推断：

- 不能构造 action → REST → Swift → Go 的伪链路。
- 不能将唯一一个 createPost 结果当成已消歧。

### MM13 · 链路

从移动端发送消息的业务动作出发，沿请求包装、URL 组装和 HTTP 边界追踪到服务端创建入口；每一步给出代码依据，并标出跨进程的那一跳。

范围：`mattermost`、`mattermost-mobile`。诊断关键词：`createPost`。

必要证据：

- [mattermost-mobile:app/actions/remote/post.ts:155](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/app/actions/remote/post.ts#L155)：业务动作到客户端方法的调用点。
- [mattermost-mobile:app/client/rest/posts.ts:46](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/app/client/rest/posts.ts#L46)：REST 请求 method/body 配置。
- [mattermost-mobile:app/client/rest/base.ts:135](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/app/client/rest/base.ts#L135)：URL 路径组装。
- [mattermost:server/channels/api4/post.go:25](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/server/channels/api4/post.go#L25)：服务端 HTTP 绑定。

预期行为：

- 展示 action、REST、基础路径构造、服务端注册的顺序与证据。
- API 版本需由 tracking/urlVersion 或规范补充确认；路径拼接和网络边分别标注。
- 请求包装解析不足时报告中断点，不能由词名补全确定边。

禁止推断：

- 不能把 HTTP 边计作普通静态调用。
- 不得延伸到未读应用存储、事件投递的完整链。

### MM14 · 链路

追踪 iOS 原生发送消息从 JSON 组装到完整 URL，再到 Go 服务端路由注册的链路；说明基础地址、API 版本和端点分别由哪里提供。

范围：`mattermost`、`mattermost-mobile`。诊断关键词：`buildApiUrl`。

必要证据：

- [mattermost-mobile:ios/Gekidou/Sources/Gekidou/Networking/Network+Posts.swift:23](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/ios/Gekidou/Sources/Gekidou/Networking/Network%2BPosts.swift#L23)：原生业务端点。
- [mattermost-mobile:ios/Gekidou/Sources/Gekidou/Networking/Network.swift:101](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/ios/Gekidou/Sources/Gekidou/Networking/Network.swift#L101)：原生完整 URL 构造。
- [mattermost:server/channels/api4/api.go:246](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/server/channels/api4/api.go#L246)：Go posts 子路由。
- [mattermost:server/channels/api4/post.go:25](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/server/channels/api4/post.go#L25)：方法和处理器绑定。

预期行为：

- 串联 Swift createPost、buildApiUrl、request、服务端 Posts 子路由与 createPost 注册。
- API 版本由 Network.urlVersion=/api/v4 明确，serverUrl 是输入，不推断部署域名。

禁止推断：

- 不能假设任意相同 /posts 路径都属于同一部署服务。
- 不声称已验证认证凭据、网络成功或版本运行兼容。

### MM15 · 链路

移动端读取线程时，分页方向和时间游标怎样进入服务端，再传给应用层？当同时提供两种时间游标或不合法方向时，链路在哪里被拒绝？

范围：`mattermost`、`mattermost-mobile`。诊断关键词：`getPostThread`。

必要证据：

- [mattermost-mobile:app/client/rest/posts.ts:96](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/app/client/rest/posts.ts#L96)：客户端将 options 中 rest 与方向分页参数拼进 query。
- [mattermost:server/channels/api4/post.go:909](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/server/channels/api4/post.go#L909)：服务端拒绝同时存在的非零时间游标。
- [mattermost:server/channels/api4/post.go:950](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/server/channels/api4/post.go#L950)：经验证的选项传递到应用层边界。

预期行为：

- 说明 query → Go 参数校验 → GetPostsOptions → App.GetPostThread。
- 指出方向仅接受 up/down；时间游标组合和 updatesOnly 约束有明确拒绝分支。

禁止推断：

- 不能跳过 API 校验直接连接到存储查询。
- 不推断应用层 SQL 排序或索引。

### MM16 · 链路

Trace set_online and silent from the create-post HTTP query into CreatePostFlags and CreatePostAsUserWithFlags. Explain their handler defaults and malformed-value behavior; stop at the application boundary.

范围：`mattermost`。诊断关键词：`CreatePostAsUserWithFlags`。

必要证据：

- [mattermost:server/channels/api4/post.go:139](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/server/channels/api4/post.go#L139)：set_online 默认 true。
- [mattermost:server/channels/api4/post.go:150](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/server/channels/api4/post.go#L150)：silent 通过 query 读取并解析。
- [mattermost:server/channels/api4/post.go:159](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/server/channels/api4/post.go#L159)：写入应用层创建选项。

预期行为：

- 说明 set_online 缺省 true，非法值记录警告后仍 true；silent 缺省 false，非法值 SetInvalidParam 后返回。
- 展示两者写入 CreatePostFlags 并传入 CreatePostAsUserWithFlags，明确停在应用层边界。

禁止推断：

- 不能把 handler 的解析行为当成完整通知抑制语义。

### MM17 · 长问题

我们计划调整发送消息时的附件关联字段，但第一步只收集改动前的上下文，不修改代码。请覆盖 Web、React Native 和 iOS 原生发送入口，说明现有附件标识如何进入请求以及 Go 模型怎样接收，并找出接口规范中的类型和约定。输出应按仓库、语言和角色组织，附上证据；如果上传文件、服务端校验或旧客户端兼容性没有足够来源，请明确列为待查项，不要根据字段同名就推断整个流程已经打通。

范围：`mattermost`、`mattermost-mobile`。诊断关键词：`file_ids`。

必要证据：

- [mattermost:api/v4/source/posts.yaml:53](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/api/v4/source/posts.yaml#L53)：接口契约对附件标识的说明。
- [mattermost-mobile:app/actions/remote/post.ts:111](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/app/actions/remote/post.ts#L111)：移动端 action 从附件对象构造字段。
- [mattermost-mobile:ios/Gekidou/Sources/Gekidou/Networking/Network+Posts.swift:19](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/ios/Gekidou/Sources/Gekidou/Networking/Network%2BPosts.swift#L19)：原生 Swift 的显式序列化映射。
- [mattermost:server/public/model/post.go:162](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/server/public/model/post.go#L162)：Go 模型映射。

预期行为：

- 至少收集契约、mobile action、Swift 映射和 Go 模型，再补充 Web createPost 原样序列化 post 的上下文。
- 输出这是现有链路上下文，不是经验证的改名方案或全仓影响清单。
- 将二进制上传、应用校验、部署兼容和遗漏调用方列为未知。

禁止推断：

- 不得凭切片推出所有调用方已穷尽。
- 不能把规范中 5 个文件的描述当作已验证应用层限制。

### MM18 · 长问题

我们遇到移动端发送消息后网络中断、用户又点重试的场景，希望先理解可能重复显示或重复发送的风险。请整理临时消息标识、先写本地记录、实际发请求、失败状态更新之间的顺序，并核对服务端模型是否接收这个临时标识。请区分客户端禁止自动重试的配置与服务器幂等保证；本轮只需要有来源的代码上下文和仍缺失的证据，不要在没有应用层、存储层或真实网络测试的情况下断言一定重复或绝不重复。

范围：`mattermost`、`mattermost-mobile`。诊断关键词：`pending_post_id`。

必要证据：

- [mattermost-mobile:app/actions/remote/post.ts:90](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/app/actions/remote/post.ts#L90)：临时标识来源。
- [mattermost-mobile:app/actions/remote/post.ts:146](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/app/actions/remote/post.ts#L146)：请求前本地保存。
- [mattermost-mobile:app/client/rest/posts.ts:46](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/app/client/rest/posts.ts#L46)：请求配置 noRetry 的证据。
- [mattermost:server/channels/app/post.go:129](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/server/channels/app/post.go#L129)：缓存窗口去重依赖 pending id，空值直接允许正常创建。

预期行为：

- 按执行顺序提供 action 的完整创建和错误分支上下文，以及 REST noRetry 配置。
- 区分 noRetry 调用配置、服务端缓存窗口内去重与无限期/跨故障幂等保证；后两者不能混为一谈。
- 结合模型映射和 deduplicateCreatePost 的空标识、缓存、授权分支说明边界；缓存后端、并发保障与运行故障仍需额外验证。

禁止推断：

- 不宣称网络中断必然对应服务器未写入。
- 不以未索引或未读代码证明机制不存在。

### MM19 · 长问题

我们准备统一普通消息与定时消息的输入检查，同时避免客户端出现不一致体验。请先定位普通消息的权限、附件和正文长度相关检查，指出源代码中要求同步维护的约定，并说明过长文本为什么需要在某些处理之前被拒绝。还要收集 React Native 与 iOS 原生发送入口作为后续排查对象，但这次不要修改实现，也不要承诺已经找全所有客户端；定时消息实现或其他校验若没有被读取，请把它们作为明确的下一步验证项。

范围：`mattermost`、`mattermost-mobile`。诊断关键词：`createPostChecks`。

必要证据：

- [mattermost:server/channels/api4/post.go:77](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/server/channels/api4/post.go#L77)：跨功能维护要求。
- [mattermost:server/channels/api4/post.go:63](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/server/channels/api4/post.go#L63)：提前拒绝超长消息的源码动机。
- [mattermost-mobile:app/client/rest/posts.ts:43](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/app/client/rest/posts.ts#L43)：React Native REST 请求入口。
- [mattermost:server/channels/api4/scheduled_post.go:29](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/server/channels/api4/scheduled_post.go#L29)：定时 API 检查还有同步应用层后台任务的维护约定。

预期行为：

- 说明 createPostChecks 涵盖权限、系统消息类型、附件权限等；正文长度由独立 rejectOversizedMessage 检查。
- 引用 createPostChecks→scheduledPostChecks→canPostScheduledPost 的维护约定；前两个实现已可检查，但后台任务实现不在本题核验范围。
- 输出客户端入口只作为范围内候选，不声称全部改动点。
- iOS 原生入口可由 Network.createPost 补充；不要因必要证据仅列四项而漏掉问题明确要求的入口。

禁止推断：

- 不能把注释约定误当作已建立静态 call 边。
- 不能把定时消息检查的完整性设为本切片已验证事实。

### MM20 · 长问题

产品准备给集成发送的消息增加静默投递选项，需要先弄清接口契约与客户端改动范围。请收集服务端对静默参数的读取和传递方式、接口规范描述的适用对象及通知语义，并对照 Web 和移动端普通发送方法目前怎样构造请求。请分别标注规范声明、代码直接证明和缺少实现证据的部分，尤其不要把请求 body 里的同名字段当作 query 参数，也不要声称已经验证推送、邮件、未读计数和 WebSocket 的全部运行行为。

范围：`mattermost`、`mattermost-mobile`。诊断关键词：`silent`。

必要证据：

- [mattermost:api/v4/source/posts.yaml:24](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/api/v4/source/posts.yaml#L24)：接口规范声明的行为与适用范围。
- [mattermost:server/channels/api4/post.go:150](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/server/channels/api4/post.go#L150)：服务端从 query 读取，非 body。
- [mattermost:webapp/platform/client/src/client4.ts:2618](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/webapp/platform/client/src/client4.ts#L2618)：Web 普通发送方法请求构造。
- [mattermost-mobile:app/client/rest/posts.ts:46](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/app/client/rest/posts.ts#L46)：移动端普通发送方法请求构造。

预期行为：

- 分别返回契约、handler 参数解析、两个客户端 wrapper 的上下文。
- 指出已读普通发送包装器没有专门添加 silent query 的逻辑；这不代表整个仓库不存在其他入口。
- 实际通知、权限、force_notification 交互需要应用实现或运行验证，不能只凭规范宣称成立。

禁止推断：

- 不能认为把 silent 填入 Post 对象就会满足该 API query 参数。
- 不得把跨版本静态样本当作已验证兼容发布组合。

## 本轮题集核验材料清单

题集核验涉及下面 13 份文件。实际下载和索引范围还包括干扰材料及补充实现，以 [manifest.json](../../tests/benchmarks/mattermost/manifest.json) 为准，不能把本表误当作全部实验输入。源码均来自固定版本；本题集不将第三方源码复制到项目里。

| 仓库 | 文件 | 覆盖 |
|---|---|---|
| mattermost | `server/channels/api4/post.go` | 代码、字段、调用与注释证据 |
| mattermost | `server/channels/api4/api.go` | 代码、字段、调用与注释证据 |
| mattermost | `server/public/model/post.go` | 代码、字段、调用与注释证据 |
| mattermost | `api/v4/source/posts.yaml` | 接口契约；无代码符号也需要检索 |
| mattermost | `webapp/platform/client/src/client4.ts` | 代码、字段、调用与注释证据 |
| mattermost-mobile | `app/client/rest/posts.ts` | 代码、字段、调用与注释证据 |
| mattermost-mobile | `app/client/rest/base.ts` | 代码、字段、调用与注释证据 |
| mattermost-mobile | `app/client/rest/tracking.ts` | API 版本与网络包装的补充证据 |
| mattermost-mobile | `app/actions/remote/post.ts` | 代码、字段、调用与注释证据 |
| mattermost-mobile | `ios/Gekidou/Sources/Gekidou/Networking/Network+Posts.swift` | 代码、字段、调用与注释证据 |
| mattermost-mobile | `ios/Gekidou/Sources/Gekidou/Networking/Network.swift` | 代码、字段、调用与注释证据 |
| mattermost | `server/channels/app/post.go` | 代码、字段、调用与注释证据 |
| mattermost | `server/channels/api4/scheduled_post.go` | 代码、字段、调用与注释证据 |

20 个问题共 62 个必要证据条目。条目存在共享来源和重叠业务路径，因此不能把 20 题当成 20 个独立样本计算有统计意义的产品准确率。模型生成与同一模型核验仍可能存在偏差；源码锚点可自动校验，业务答案需要后续人工复核。
