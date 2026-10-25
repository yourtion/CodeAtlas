# 全量测试与 WP1 验收收尾

日期：2026-10-25。起点 `f9017e9`；原始证据保留，新结果位于 [2026-10-25-full-suite](../../tests/benchmarks/mattermost/results/2026-10-25-full-suite/)。

真实 PostgreSQL 17.11 / pgvector 0.8.6（本任务专用容器、端口 55442）和 Ollama `qwen3-embedding:0.6b` / 1024 维下，`make test` 与 `make test-integration` 全量通过。没有降低既有质量阈值，也没有将数据库用例替换成短测试。API 配置测试恢复外层环境并读取 DB_PORT，四项数据库测试在该非默认端口实际执行。

CA-23 包含产品问题和评估问题：

- Kotlin/Swift 成员属性读取原来被当成 call，Swift selector 原来被当成立即调用；现在分别保留为 reference，实际调用继续保留 receiver。
- 隐式短名不能跨无互操作依据的运行时绑定；Kotlin 不再误连 Objective-C++ 的 add，Swift 不再误连 C++ 的 name。此约束没有建立完整 receiver 类型推导，WP4 仍需继续。
- import 多候选不再任选头文件函数；同 FQN 用语言/import 线索消歧，保留实际 TargetFile。
- Kotlin/Java 同名方法的真值现在显式指定目标文件并严格核对；补充源码确有的具名 import、ObjC 到 c_add 调用和 selector 引用。调用数量测试接受 qualified target 的短名，解析结果不丢 receiver。

fixture edge_precision=1.0、edge_recall=1.0、cross_file_edge_ratio=0.1101，原门禁为 0.85/0.90/0.10。这是当前固定 fixture 的结果，不代表任意仓库均有相同精度。

## CA-02 同连接初态对照

复用同一冻结 mattermost parse JSON（SHA-256 `74bcb5b9ffd86ea3700c1d486ae431dc88390cdf65169a2f0dd71b3018686aa2`），32,000 个父闭合 AST 节点、45 秒诊断预算。原始产品写入来自导出的 `b02825d`，只复制新探针；修复版本为本轮起点批写实现。各版本独立新库，每个序列复用同一后端连接，各次事务最终回滚。

| 实现 / backend_pid | fresh | after_rollback | after_truncate |
| --- | ---: | ---: | ---: |
| 原始 / 2429 | 25.714 s | 33.360 s | 7.663 s |
| 批写 / 2445 | 0.728 s | 0.778 s | 0.716 s |

新库 reltuples=0；回滚后仍为 0，物理表保留 4,554,752 字节；TRUNCATE 后物理大小归零、reltuples=-1。原始连接采样到 fresh/after_rollback 的父外键计划均为 Seq Scan，after_truncate 均为 ast_nodes_pkey Index Scan，分别有 68/76/54 条样本。顺序扫描在回滚后访问残留页，TRUNCATE 改变表状态并使计划重新选择索引，解释了历史对照方向。该序列没有单独分解每毫秒耗时；不将全部差值归为单一因素，也不以全局关闭顺序扫描作为修复。

批写修复在三种初态均消除了该固定样本的放大，结合上一轮两次独立新库完整双仓和重索引证据，CA-01/02 的固定场景已验收。

## 验证边界

默认全量套件仍有六个已有跳过项：TestIndexWithEmbeddings、TestKotlinParser_FullyQualifiedNames、TestExternalDependencies_Go/Python/Deduplication、TestCppCInterop。真实嵌入与调用互操作由其他执行用例和完整切片覆盖，不将这些占位用例计为执行。非默认 build tags 没有纳入本次默认全量命令。

检索评估实际执行，但部分 recall@10 低于其展示的参考值；这些是现有非阻断观测，不宣称检索质量已解决。部分旧 mobile smoke 用例只记录索引错误而不阻断测试，同样不能据其 PASS 声称所有语言完整入库已成功。

CI 包范围的 atomic 覆盖率运行通过，总覆盖率 **70.1%**，超过当前 CI 的 50% 阈值；90% 仍是目标。首次覆盖率运行受主机混用 Go 1.25.0/1.25.7 影响，无测试包编译失败；固定 GOTOOLCHAIN=go1.25.7 后全量通过。前端生产构建退出 0，保留已有 unused CSS / Browserslist 提示及 pnpm 安装脚本策略提示，未修改前端依赖与锁文件。

WP1 已完成验收；CA-21 的资源/SLO、WP2 来源契约、WP4 receiver/owner 绑定继续按计划推进。
