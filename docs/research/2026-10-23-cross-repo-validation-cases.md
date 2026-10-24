# 跨仓库、多语言真实验证项目候选

核实日期：2026-10-23。以下根据官方 GitHub 仓库源码、README、发布记录和官方协议文档整理。本文候选调研阶段未部署项目或执行索引。随后维护者已确认 Mattermost 为一期目标，并完成固定源码切片的 [20 题与现状诊断](2026-10-23-mattermost-baseline.md)。运行兼容性与答题准确率仍未验证。源码链接中的 `main`、`develop` 用于说明核实时的结构，不代表已选定可兼容的版本组合。

## 结论与选择顺序

已确认产品范围：先做 A——针对当前任务收集跨仓库代码、接口与已有说明；B——长期知识保存、编辑和维护可以交给外部系统。本文的“知识上下文”案例用于评估检索与证据交付，不要求 CodeAtlas 建设长期知识库。变更问题也先用于寻找相关实现和约定，不等于已经承诺完整影响分析。

**已确认用 Mattermost 的消息链路作为一期验证目标。** 后续建议用 OpenIM 检验微服务和 SDK 桥接的泛化能力。Matrix/Element 留作原生客户端与协议难例，Immich 用于单仓库多语言对照。后续顺序是依据当前 CodeAtlas 的适配成本作出的建议，不是对项目质量或成熟度的排名。

| 候选 | 仓库与语言形态 | 建议验证对象 | 首轮限制 |
| --- | --- | --- | --- |
| Mattermost | Go 服务端与 React/TypeScript Web 在主仓库，React Native/TypeScript 与 Swift 原生代码在独立 mobile 仓库 | HTTP 契约、字段映射、多个客户端与服务端关联、代码中的协作约定 | 不作为独立业务微服务样本；先限定 API 客户端封装到服务端处理器 |
| OpenIM | Go 微服务、独立 protocol 与 SDK core、TS Web/Electron、Java/ObjC 移动 SDK | HTTP→gRPC→protobuf，以及 WASM/gomobile 桥接 | 仓库与依赖组合更复杂，桥接需要专门规则 |
| Matrix/Element | TS Web/JS SDK、Python/Rust 服务端、Kotlin/Swift 原生端、Rust SDK | 标准协议、版本差异、FFI、规范与实现的知识关联 | 需要补 Rust/UniFFI；Synapse workers 不等同独立业务微服务 |
| Immich | 主要组件在一个 monorepo；TS/Svelte Web、TS 服务端、Python ML、Dart 移动端 | OpenAPI 生成链与多语言服务关联的对照 | 不是真正的多仓库基线；Dart 和 Svelte 单文件组件需要额外适配 |

各行事实来源见下方对应章节。CodeAtlas 本次本地检查的 HEAD 为 `eb4e7cc139f148cb61c1bf56d9abeb0723e833b9`；实际 parser worker 注册了 Go、JS/TS、Python、Kotlin、Java、Swift、ObjC、ObjC++、C、C++，没有 Rust、Dart 或 Svelte 专用解析路径。scanner 能识别 `.rs` 不表示能够解析 Rust。[实际解析分派](../../internal/parser/parser_pool.go#L195)、[Tree-sitter 注册](../../internal/parser/treesitter.go#L7)。语言覆盖接近也不代表 HTTP、RPC 或 FFI 关系已经可用。

## Mattermost：已确认的一期跨仓库案例

官方贡献文档列出 Go Server、React Web、React Native Mobile 和 Electron Desktop；Web 已位于主仓库 `webapp/`，不要继续使用历史上独立的 mattermost-webapp 作为当前主线。[技术概览](https://docs.mattermost.com/developers/contribute/more-info/getting-started)、[Web 仓库说明](https://docs.mattermost.com/developers/contribute/more-info/webapp)。

首轮只需要两个仓库：

- [mattermost/mattermost](https://github.com/mattermost/mattermost)：Web、Go API/业务逻辑、模型和 OpenAPI 文件。
- [mattermost/mattermost-mobile](https://github.com/mattermost/mattermost-mobile)：React Native 客户端，以及能直接发 HTTP 请求的 Swift 原生实现。

本次 GitHub API 返回两者均未归档。Mobile README 有最低服务端版本要求，正式冻结时应记录该要求并验证所选版本；不能仅凭两端有同名接口就认定任意版本可一起运行。[Mobile README](https://github.com/mattermost/mattermost-mobile)。

**已检查到的发送消息链路。** 以下源码链接固定到本次检索得到的 commit，便于复查。这两个 commit 是取证快照，不是已经通过启动验证的兼容版本对。

| 位置 | 观察到的事实 | 固定源码 |
| --- | --- | --- |
| Web API 客户端 | `createPost` 通过 `getPostsRoute()` 发 POST；该路径由 `/api/v4` 与 `/posts` 组合 | [client4.ts](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/webapp/platform/client/src/client4.ts#L2615) |
| 移动端 TS API 客户端 | `ClientPosts.createPost` 使用相同方法和资源路径；路径前缀来自基类的版本配置 | [posts.ts](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/app/client/rest/posts.ts#L42)、[base.ts](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/app/client/rest/base.ts#L134)、[tracking.ts](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/app/client/rest/tracking.ts) |
| iOS 原生客户端 | Swift `createPost` 显式构造 `channel_id`、`message`、`file_ids` JSON，并向 `buildApiUrl(serverUrl, "/posts")` 发 POST | [Network+Posts.swift](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/ios/Gekidou/Sources/Gekidou/Networking/Network%2BPosts.swift#L13) |
| 服务端路由与处理器 | Go `InitPost` 注册 POST，`createPost` 解码 `model.Post`、执行权限/输入检查，再调用 `CreatePostAsUserWithFlags` | [post.go](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/server/channels/api4/post.go#L24)、[路由前缀](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/server/channels/api4/api.go#L207) |
| 接口契约 | OpenAPI 明确 `/api/v4/posts`、POST、`CreatePost`、请求字段与权限说明 | [posts.yaml](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/api/v4/source/posts.yaml#L1) |

Swift 网络层也明确设置 `urlVersion = "/api/v4"`，`buildApiUrl` 将服务地址、版本前缀与 endpoint 拼接，因此上述原生请求可还原为同一 API 路径。[Network.swift](https://github.com/mattermost/mattermost-mobile/blob/9ccfa0ebe9fc443f78dbc9c1c4120b02b51286a4/ios/Gekidou/Sources/Gekidou/Networking/Network.swift)。

首轮的业务边界限定在 API 封装、契约和处理器。网页按钮到状态管理、Swift 入口的调用场景、完整存储和 WebSocket 广播尚未逐跳核实，不应将上表包装成已经追踪完整业务流程。

该案例还包含适合知识上下文评估的证据：Go `createPostChecks` 的源码注释要求修改检查逻辑时同步检查 `scheduledPostChecks`。这是一项维护约定，需要连同出处和版本返回；普通 call 图或只查发送消息接口不一定能够覆盖它。[同步维护约定](https://github.com/mattermost/mattermost/blob/5e4e72fb34096b064351be7f1dc7e4d66e24fd42/server/channels/api4/post.go#L72)。

建议的第一批问题：

1. 哪些已纳入分析范围的 Web、移动端 TS 与 Swift 代码会构造创建消息请求？给出 HTTP 方法、完整路径与源码依据。
2. `channel_id`、`message`、`file_ids` 在客户端、OpenAPI 和服务端模型之间如何对应？无法解析某个转换时指出断点。
3. 修改创建消息的权限或输入检查，需要同时检查什么维护约定？区分源码注释提出的要求和实际调用依赖。
4. `/posts` 与 `/posts/ephemeral` 是否属于同一个操作？测试不能仅凭共同的 `post` 名称误连；同一契约文件已经提供两个独立操作。
5. 移除 mobile 仓库或换成另一个版本后，报告能否明确覆盖范围与版本，而非仍声称“所有客户端已找到”？

这些是候选调研时拟定的问题方向，现已扩展为 [20 道模型生成并源码核验的探索题](2026-10-23-mattermost-questions.md)。独立人工保留集仍待补充；特别是“所有调用者”只能在声明的覆盖范围内成立。

许可按目录记录：主仓库声明服务端源代码可采用 AGPL v3 或商业许可，`webapp/`、`server/public/` 等列出的目录采用 Apache-2.0；mobile 声明 Apache-2.0。不要把整个生态统一记成 MIT 或 Apache。[主仓库许可](https://github.com/mattermost/mattermost/blob/master/LICENSE.txt)、[移动端许可](https://github.com/mattermost/mattermost-mobile/blob/main/LICENSE.txt)。这里仅记录项目声明。

## OpenIM：适合微服务、协议仓库及跨语言桥接的第二个案例

**建议角色：在直接 HTTP 跨仓库关联跑通后，补充真实 RPC 和 SDK 桥接难例。** 它的语言与 CodeAtlas 现有支持较接近，但调用链中存在 WASM、gomobile、JSON 封装和生成协议，不能把“支持 Go/TypeScript/Java/Objective-C 解析”视为已经支持这些连接。

| 部分 | 官方仓库与已核实事实 |
| --- | --- |
| 服务端 | [open-im-server](https://github.com/openimsdk/open-im-server)：Go，包含网关和多个 RPC 服务；API 路由实际取得 auth、user、group、friend、conversation 等服务连接，群组服务注册了 gRPC server，因此微服务不只是 README 中的描述。[路由源码](https://github.com/openimsdk/open-im-server/blob/main/internal/api/router.go)、[群组服务](https://github.com/openimsdk/open-im-server/blob/main/internal/rpc/group/group.go) |
| Web 与桌面 | [openim-electron-demo](https://github.com/openimsdk/openim-electron-demo)：同一仓库支持 Web 和 Electron；依赖 React、TypeScript，并同时声明 WASM 与 Electron SDK 依赖。[package.json](https://github.com/openimsdk/openim-electron-demo/blob/main/package.json) |
| Web SDK 与共享核心 | [openim-sdk-js-wasm](https://github.com/openimsdk/openim-sdk-js-wasm)：TypeScript 包装；[openim-sdk-core](https://github.com/openimsdk/openim-sdk-core)：Go 实现共享核心，支持编译 WASM 与移动平台产物。应使用这里的准确仓库名，不能凭旧名称猜测核心仓库。 |
| 协议 | [protocol](https://github.com/openimsdk/protocol)：独立 protobuf 定义与生成代码仓库；群组请求、响应、服务定义可以作为跨仓库连接依据。[group.proto](https://github.com/openimsdk/protocol/blob/main/group/group.proto) |
| 移动端 | [Android 应用](https://github.com/openimsdk/open-im-android-demo)、[iOS 应用](https://github.com/openimsdk/openim-ios-demo)独立存在；[Android SDK](https://github.com/openimsdk/open-im-sdk-android)提供 Java API，并说明使用 gomobile AAR 与 Go 核心交换 JSON；[iOS SDK](https://github.com/openimsdk/open-im-sdk-ios)提供 Objective-C API，并说明使用 gomobile XCFramework 与核心交换 JSON。首轮不必同时纳入两套移动应用。 |

**已能定位的候选业务：创建群组。** 以下是已经读到的连接证据，不是已实测完整调用追踪；Web UI 中的具体入口、WASM wrapper 到核心 API 的完整中间跳转，仍需在冻结版本时补齐。

1. TypeScript SDK 的 `createGroup` 调用 `window.createGroup`，将参数 JSON 序列化。[src/sdk/index.ts](https://github.com/openimsdk/openim-sdk-js-wasm/blob/main/src/sdk/index.ts)
2. Go WASM 入口把字符串 `createGroup` 注册到 `wrapperGroup.CreateGroup`；这是一种跨语言桥接，不是普通 Go 静态调用。[wasm/cmd/main.go](https://github.com/openimsdk/openim-sdk-core/blob/main/wasm/cmd/main.go)
3. Go 核心 `Group.CreateGroup` 补充创建者和默认所有者，调用服务端并同步本地群组信息。[internal/group/api.go](https://github.com/openimsdk/openim-sdk-core/blob/main/internal/group/api.go)
4. 核心的请求适配器调用 `api.CreateGroup.Invoke`，API 定义把 `group.CreateGroupReq/Resp` 绑定到 `/group/create_group`。[server_api.go](https://github.com/openimsdk/openim-sdk-core/blob/main/internal/group/server_api.go)、[pkg/api/api.go](https://github.com/openimsdk/openim-sdk-core/blob/main/pkg/api/api.go)
5. 服务端 Gin 注册 `POST /group/create_group`，`GroupApi.CreateGroup` 转发到 `group.GroupClient.CreateGroup`，随后落到群组 RPC 实现；请求结构在独立 protocol 仓库定义。[router.go](https://github.com/openimsdk/open-im-server/blob/main/internal/api/router.go)、[internal/api/group.go](https://github.com/openimsdk/open-im-server/blob/main/internal/api/group.go)、[RPC 实现](https://github.com/openimsdk/open-im-server/blob/main/internal/rpc/group/group.go)、[协议定义](https://github.com/openimsdk/protocol/blob/main/group/group.proto)

可据此设计问题：“创建群组的所有者是谁决定的？”“修改群组创建字段后，要检查哪几个仓库？”“同名的 SDK 方法、HTTP 操作和 RPC 方法分别是什么关系？”前两个问题可以要求返回参数来源、协议、实现和同步副作用，而非只搜索同名符号。

**版本与维护。** 发布页面显示服务端 `v3.8.3-patch.18` 于 10 月 13 日发布，核心 SDK `v3.8.3-patch.15` 于 8 月 7 日发布；这支持仍在维护的判断，不能外推每个 demo 的维护强度。[服务端发布](https://github.com/openimsdk/open-im-server/releases)、[SDK 发布](https://github.com/openimsdk/openim-sdk-core/releases)。核实时服务端 `main` 的 `go.mod` 使用 protocol `v0.0.73-alpha.19`，核心 SDK 使用 `v0.0.73-alpha.20`，桌面示例使用 SDK 包 `3.8.3-patch.15.1`。不同版本不自动意味着不兼容，但足以说明不能直接把各仓库 HEAD 当成已验证组合。[服务端 go.mod](https://github.com/openimsdk/open-im-server/blob/main/go.mod)、[核心 go.mod](https://github.com/openimsdk/openim-sdk-core/blob/main/go.mod)、[桌面 package.json](https://github.com/openimsdk/openim-electron-demo/blob/main/package.json)

**许可声明。** 服务端 README 声明 Apache-2.0；核心 SDK、WASM SDK、Android/iOS SDK 和应用示例的仓库许可标识分别核对，不能用服务端许可概括整个生态。核实页面中核心、Android/iOS SDK、Electron/移动应用标识为 AGPL-3.0；部分旧源码头仍有 Apache 声明，制作可分发语料时要按冻结版本保存各自的许可文件。[服务端](https://github.com/openimsdk/open-im-server)、[核心](https://github.com/openimsdk/openim-sdk-core)、[Android SDK](https://github.com/openimsdk/open-im-sdk-android)、[iOS SDK](https://github.com/openimsdk/open-im-sdk-ios)、[Electron 应用](https://github.com/openimsdk/openim-electron-demo)。这里只描述项目声明，不推断不同组件整体的许可结论。

**适配重点。** 先限定“TypeScript SDK → Go 核心 HTTP 客户端 → Go API/RPC → protobuf”，再接入移动端。需要新增 protobuf 契约索引、包版本到源码仓库的映射、WASM/gomobile 桥接规则；尚未补齐的桥接输出为明确断点，不按方法同名生成确定调用边。Flutter 属于可选生态，不需要为了覆盖端的数量在首轮增加 Dart 解析器。

## Matrix / Element：适合标准协议、知识上下文和 FFI 的后期案例

**建议角色：作为泛化与复杂度检验，不作为当前第一轮全生态目标。** 它具备真实 Web、桌面、Android、iOS 和服务端，且有独立协议规范；但当前原生客户端经过 Rust SDK，若不新增 Rust 和 UniFFI 支持，就无法声称移动端链路已贯通。

| 部分 | 官方仓库与已核实事实 |
| --- | --- |
| Web 与桌面 | [element-hq/element-web](https://github.com/element-hq/element-web)：当前是 monorepo，包含 Web 与 Electron 桌面；不是“Web、Desktop 永远两个独立仓库”。[旧 element-desktop](https://github.com/element-hq/element-desktop)已于 2026-03-25 归档。 |
| JS SDK | [matrix-org/matrix-js-sdk](https://github.com/matrix-org/matrix-js-sdk)：独立 TypeScript/JavaScript SDK，承接客户端到 Matrix HTTP API 的调用。 |
| 服务端 | [element-hq/synapse](https://github.com/element-hq/synapse)：Python/Twisted + Rust；旧 [matrix-org/synapse](https://github.com/matrix-org/synapse)已于 2024-04-26 归档，选目标时应使用新仓库。 |
| Android 与 iOS | [element-x-android](https://github.com/element-hq/element-x-android)：Kotlin/Jetpack Compose，使用 Matrix Rust SDK；[element-x-ios](https://github.com/element-hq/element-x-ios)：Swift/SwiftUI，经 Swift package 中的 FFI 使用同一 Rust SDK。 |
| 共享核心与协议 | [matrix-rust-sdk](https://github.com/matrix-org/matrix-rust-sdk)提供 Rust 核心和 UniFFI 绑定；[Matrix Client-Server API](https://spec.matrix.org/latest/client-server-api/)规定端到服务端协议，适合验证“规范—SDK—实现—业务行为”的上下文关联。[bindings 说明](https://github.com/matrix-org/matrix-rust-sdk/blob/main/bindings/README.md) |

**微服务边界需要准确描述。** Synapse 官方建议小实例用单体；worker 模式把功能拆到多个 Python 进程，共享 PostgreSQL，通过 Redis replication 和部分 HTTP 请求通信。因此它可用于跨进程关系验证，但不应宣传成“每个业务微服务都在独立仓库”的标准样本。[workers.md](https://github.com/element-hq/synapse/blob/develop/docs/workers.md)

**已定位的候选业务：创建房间。**

1. Element Web 的 `apps/web/src/createRoom.ts` 构造房间参数，调用 `client.createRoom(createOpts)`；还包含服务端拒绝公开发布房间后，改为私有可见性重试的逻辑。[Web 源码](https://github.com/element-hq/element-web/blob/develop/apps/web/src/createRoom.ts)
2. 独立 SDK 的 `MatrixClient.createRoom` 调用 `authedRequest(Method.Post, "/createRoom", …)`。[SDK 源码](https://github.com/matrix-org/matrix-js-sdk/blob/develop/src/client.ts)
3. Synapse 的 `RoomCreateRestServlet` 注册 `/createRoom`，解析用户请求，交给 room creation handler。[服务端源码](https://github.com/element-hq/synapse/blob/develop/synapse/rest/client/room.py)
4. Matrix 官方规范对应 `POST /_matrix/client/v3/createRoom`；实际 URL 前缀需要结合 SDK HTTP 配置和服务端路由展开，不能只因短路径相同便认定任意部署都相连。[协议规范](https://spec.matrix.org/latest/client-server-api/#post_matrixclientv3createroom)

“公开创建房间失败后为什么会变成私有房间？”比“找到 createRoom”更能检验知识上下文：回答需要客户端重试条件、SDK 请求、服务端权限语义和规范的共同证据。移动端创建房间的完整实现链路本次没有逐跳核实，应作为后续扩展任务。

**维护、迁移与许可。** 新 Synapse 发布页显示 10 月 22 日的 `v1.163.1`；Element X iOS 发布页显示 10 月 21 日的 `26.10.6`，支持当前生态仍持续维护的判断。[Synapse 发布](https://github.com/element-hq/synapse/releases)、[iOS 发布](https://github.com/element-hq/element-x-ios/releases)。旧 Android 客户端仍收到安全更新，但 README 明确不再增加新功能并推荐 Element X；不宜为了绕开 Rust 而把旧客户端当作当前主线。[旧 Android README](https://github.com/element-hq/element-android)

Synapse 声明 AGPL-3.0-or-later / 商业双许可；Element Web 源文件声明 AGPL-3.0-only / GPL-3.0-only / 商业许可选项；Element X 仓库标识 AGPL-3.0 与商业许可文件；Matrix JS SDK、Rust SDK 分别声明 Apache-2.0。应按组件和冻结版本记录，不把 Matrix 协议、SDK 与应用当作同一许可对象。[Synapse README](https://github.com/element-hq/synapse)、[Web 文件声明](https://github.com/element-hq/element-web/blob/develop/apps/web/src/createRoom.ts)、[Android](https://github.com/element-hq/element-x-android)、[iOS](https://github.com/element-hq/element-x-ios)、[JS SDK](https://github.com/matrix-org/matrix-js-sdk)、[Rust SDK](https://github.com/matrix-org/matrix-rust-sdk)

**适配重点。** 初次使用可仅覆盖 Web + JS SDK + Synapse Python 路由，Rust 内部明确标为未覆盖。以后加入 Rust/UniFFI、生成 Swift/Kotlin 绑定的来源映射，以及不同协议版本、实验特性与服务端能力判断。若代码已经迁仓，历史文档链接、包名与当前仓库名之间的映射本身也应进入知识上下文。无论阶段如何，依赖锁文件和实际配置优先于各仓库最新分支的偶然对应关系。

## Immich：多语言单仓库对照

[immich-app/immich](https://github.com/immich-app/immich) 同一仓库中可看到 `web/`、`server/`、`mobile/`、`machine-learning/` 和 `open-api/`。官方架构说明分别为 TypeScript/SvelteKit Web、TypeScript/NestJS 服务端、Dart/Flutter 移动端和 Python/FastAPI ML 服务，并说明客户端使用 OpenAPI 生成 REST 客户端，服务端 DTO 关联 schema。[官方架构](https://docs.immich.app/developer/architecture/)。

它适合比较“同仓库多组件”与“真实跨仓库”的处理差异，并验证协议生成代码的来源映射。不能仅把目录拆成几个逻辑分组就宣称验证了独立仓库版本组合。Dart 与 Svelte 单文件组件会增加当前 CodeAtlas 的适配成本，因此排在首轮之后。官方架构页的部分容器说明与同页服务列表存在差异，本次不据此固定其当前部署拓扑；要启动时应读取选定版本的 compose 配置。仓库声明 AGPL-3.0。[仓库与许可](https://github.com/immich-app/immich)。

## 如何把候选转成可复现的验证目标

Mattermost 的小型验证包及现状诊断已建立，见[复现入口](../../tests/benchmarks/mattermost/README.md)。以下保留候选转为验证目标的要求，未完成项继续作为后续工作：

1. **版本清单。** 记录两个仓库的 URL、完整 commit、选定路径、依赖/生成代码版本、兼容性依据和许可文件位置。静态取证版本与实际运行已验证版本分开标记。
2. **20 个探索问题与独立保留集。** 已记录必要源码证据、可接受的未知项和同名干扰项；当前题集由模型生成并源码核验。还需独立开发者问题与人工复核，不能用全部问题调规则后宣称泛化。
3. **可重复的素材获取。** 以清单获取指定版本，保留必要的配置、类型和调用上下文；不只摘出已经知道正确答案的几行。仓库较大时可先用稀疏检出限定路径，同时公开排除范围。
4. **三种对照。** 比较 `rg + 阅读源码`、现有 CodeAtlas、增加契约关联后的 CodeAtlas。若评估 agent，固定模型、提示与预算；人工答案单独保留，不能混进检索上下文。记录正确性、关键漏项、错误关联、耗时和上下文成本。
5. **版本变化与知识失效。** 之后选一组可核对的历史变更，检查请求/字段映射、索引更新和维护约定。没有合适历史变更时可以用明确标注的受控修改，但不能将其称作真实 PR 评测。

第一阶段验证 API 客户端封装→契约→处理器与出处，不必先编译 iOS/Android 或部署整个系统。第二阶段再启动兼容版本的必要服务，用实际请求校验静态关联；运行轨迹只能证明观察到的路径。第三阶段以 OpenIM 的不同协议和仓库结构检查泛化，避免只适配 Mattermost 的命名和目录。

架构上由这些问题倒推所需能力：仓库集合及版本清单、独立接口/协议对象、代码与契约的证据连接、带来源和适用版本的知识说明。首轮不承诺全程序字段数据流、任意微服务自动发现或全部动态分派。

公开项目能够提供真实代码复杂度、可复现演示和回归测试材料；它仍不能替代外部开发者是否愿意重复使用的验证。案例已选定，功能实施范围仍待讨论；选择 Mattermost 不等于批准一次完成全部建议架构。
