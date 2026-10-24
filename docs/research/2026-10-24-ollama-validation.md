# Ollama 嵌入接通验证与 Mattermost 证据复测

日期：2026-10-24。CodeAtlas：`eb4e7cc139f148cb61c1bf56d9abeb0723e833b9`。产品代码未修改。

**嵌入服务已接通，真实向量的生成、存储和查询已验证。完整双仓 AST 索引本轮未通过：主仓库在前置 AST 写入阶段超时。** Mobile 的完整管道成功；另在独立数据库中省略 AST 入库，验证了全部符号/关系/检索文本与真实向量。以下分别报告，不能把组件实验当成完整双仓索引通过。

本轮补足了[10 月 23 日基线](2026-10-23-mattermost-baseline.md)缺少真实嵌入服务的条件，保留历史结果，没有覆盖旧证据。两次使用相同的 29 份固定源码文件和[20 道问题](2026-10-23-mattermost-questions.md)；下载 SHA-256 已逐项核对，查询没有改写。它仍是围绕消息链路的探索集，非全仓评测、独立保留集或运行兼容性验证。

## 1. 嵌入接口验证通过

| 项目 | 实际结果 |
| --- | --- |
| 服务接口返回的版本 | `0.34.0` |
| 已安装模型 | `qwen3-embedding:0.6b`，本轮没有下载模型 |
| 模型 digest | `ac6da0dfba84a81fdbfbaf330198c33cd77c4cdfc53e8bc50eb581914a15621d` |
| CodeAtlas backend | `openai`，使用 OpenAI 兼容协议 |
| endpoint | `http://127.0.0.1:11434/v1/embeddings` |
| 输出维度 | 1024，匹配当前数据库 `vector(1024)` |
| 三文本批量请求 | HTTP 200；条数和 index 顺序正确；所有值有限、向量非零 |
| 单条与批量的一致性 | 同一文本的 cosine 为 1.0 |
| 不同输入 | 产生不同向量 |
| 不存在的模型 | HTTP 404，明确模型不存在 |

首次三文本批量请求约 1,603 ms，重复单条请求约 41 ms。中英文相关示例的 cosine 约 0.512，不相关天气示例约 0.283；这是接口与数值的冒烟观察，不是模型质量基准。请求批量大小为 50，单次嵌入超时为 120 秒，重试数为 0；没有修改 schema、加代理转换或伪造向量。

证据：[原始请求和响应](../../tests/benchmarks/mattermost/results/2026-10-24-ollama/probes/)、[断言结果](../../tests/benchmarks/mattermost/results/2026-10-24-ollama/probes/checks.json)、[配置与模型身份](../../tests/benchmarks/mattermost/results/2026-10-24-ollama/run-notes.json)。[复现命令](../../tests/benchmarks/mattermost/README.md#使用真实-ollama-的验证流程)使用同一个生产嵌入客户端，无需增加 Ollama 专属产品代码。

## 2. 完整管道：主仓超时，mobile 成功

完整输入通过现有 CLI 重新解析，随后调用生产 `POST /api/v1/index`，设置 `skip_vectors=false`。

| 仓库 | 完整 AST 输入 | 索引结果 | 实际向量 |
| --- | ---: | --- | ---: |
| mattermost | 352,364 节点 | 900 秒客户端超时，未收到最终 HTTP 响应；AST 事务取消 | 0 |
| mattermost-mobile | 65,843 节点 | HTTP 200 / success，服务端耗时 26.72 秒 | 381 |

主仓库在运行约 12 分钟时仍执行 `INSERT INTO ast_nodes`，当时该库向量为 0；等待类型未显示锁等待。[该时点的双库活动](../../tests/benchmarks/mattermost/results/2026-10-24-ollama/focused/index-progress.json)同时显示，另一组件库已经写入真实向量。因此本次等待发生在嵌入之前，不能把 900 秒当成模型嵌入耗时。Mobile 最终写入 12 个代码文件、390 个符号、1,693 条边和 65,843 个 AST 节点，完成正常真实嵌入。

数据库最终只有 mobile 的 381 条向量。要求完整双仓的验证器明确以非零状态退出：预期 2,630 条，实际 381 条。仓库元数据记录虽已创建，也不能据此认为主仓内容已经索引成功。

证据：[主仓超时原始记录](../../tests/benchmarks/mattermost/results/2026-10-24-ollama/full/index/mattermost.json)、[mobile 成功响应](../../tests/benchmarks/mattermost/results/2026-10-24-ollama/full/index/mattermost-mobile.json)、[AST 阶段数据库活动](../../tests/benchmarks/mattermost/results/2026-10-24-ollama/full/ast-progress.json)、[最终数据库证据](../../tests/benchmarks/mattermost/results/2026-10-24-ollama/full/database-evidence.json)、[完整验证失败信号](../../tests/benchmarks/mattermost/results/2026-10-24-ollama/full/full-verification-status.json)。

原采集器把 curl 的中间 `100 Continue` 记在 `http_status` 中；同一记录的 exit code 28、900 秒超时与没有最终响应才是判断依据。采集脚本已修正中间状态与最终状态的区分，原始记录保留。这里只调整评测采集器，没有调整产品行为。

本轮没有定位 AST 慢写的根因，也没有修复该性能问题。10 月 23 日同一切片曾成功，单次本地运行不足以认定代码性能回归；应另建最小复现，检查事务、逐节点写入和环境差异。该问题的假设验证、插桩及修复不包含在本轮嵌入接通验证中。

## 3. 隔离 AST 后，全部向量与文本核验通过

在另一空数据库 `codeatlas_mm_ollama_focused` 使用同一产品 API、同一模型与输入。唯一输入变换是清空请求里的 AST nodes：保留全部 22 个代码文件、2,649 个符号、10,573 条关系与原始默认文本。原始 parser JSON 没有修改，省略节点数 418,207 记录在索引证据中。没有手工向数据库插入文本或向量。

| 检查 | 结果 |
| --- | --- |
| 有检索文本的符号 | 2,630；其余 19 个没有默认文本，按现有规则跳过 |
| 正常 API 生成并保存的向量 | 2,630，覆盖全部有文本的符号 |
| NULL 向量 / 重复 entity+chunk | 0 / 0 |
| 存储文本 | 所有 entity ID、chunk_index 和文本 MD5 与 parser 的默认分块逐项一致 |
| 模型和维度 | 全部为 `qwen3-embedding:0.6b`、1024 维 |
| 向量范数 | 最小约 0.9999992，最大约 1.0000008 |
| Go / Swift / TypeScript 重嵌入抽检 | 各一条存储文本重新请求模型；三条 cosine 均为 1.0，最大绝对差均为 0 |

组件实验的主仓与 mobile API 分别耗时约 72.03 秒和 11.33 秒。该时间包含符号/关系写入等工作，仍不能当成纯模型耗时，也不与完整 AST 实验作为吞吐对比。

证据：[两仓索引响应](../../tests/benchmarks/mattermost/results/2026-10-24-ollama/focused/index/)、[全量向量元数据和抽样存储值](../../tests/benchmarks/mattermost/results/2026-10-24-ollama/focused/database-evidence.json)、[入库及重嵌入断言](../../tests/benchmarks/mattermost/results/2026-10-24-ollama/focused/vector-verification/checks.json)、[抽检汇总](../../tests/benchmarks/mattermost/results/2026-10-24-ollama/focused/vector-verification/summary.json)。抽检证明这三条向量与模型结果一致，不代表逐一重新计算了全部 2,630 条向量。

## 4. 20 题结果：入口召回恢复，关键证据仍不足

以下结果全部来自上述**省略 AST 的组件控制实验**，固定 Top-10，并开启 callers/callees 和 include_source。每一阶段输入、HTTP 响应、块内容和逐项判定均保留在[原始查询记录](../../tests/benchmarks/mattermost/results/2026-10-24-ollama/focused/queries/)。完整双仓实验没有通过，不能把本表称为其端到端成绩。

| 模式 | HTTP 成功 | 有结果的原问题 | 返回上下文覆盖必要锚点 |
| --- | ---: | ---: | ---: |
| keyword | 20/20 | 1/20 | 0/62 |
| vector | 20/20 | 20/20 | 1/62 |
| hybrid | 20/20 | 20/20 | 1/62 |
| 简单 keyword 对照（改用 diagnostic_query） | 20/20 | 对照 20/20 | 3/62 |

62 项是题内必要源码子串，跨题可能重复。覆盖统计包括主块及一跳邻居；它是可复查的字面证据指标，不是语义准确率。文档注释可能用其他措辞提供部分答案；不能把 1/62 或“0 题锚点全部齐全”解释成答题准确率。这里没有生成最终答案，也没有给 20 题判人工通过。

vector/hybrid 的 200 个主块各自全部携带 source，与默认分块文本逐项一致；所有返回主符号及可核对邻居均位于请求仓库范围内。但 source 依然是 signature/docstring/semantic_summary，不是完整函数体。上轮 NULL 诊断行导致的取源问题不再是本次限制。[响应核验](../../tests/benchmarks/mattermost/results/2026-10-24-ollama/focused/response-audit.json)

下表按题内唯一 repo+path 统计必要文件覆盖，包含一跳邻居；两种模式的这个宽松文件指标相同。它不能证明方法或路径正确，更不能替代证据覆盖。

| 题号 | vector / hybrid 必要文件 | vector / hybrid 必要锚点 |
| --- | ---: | ---: |
| MM01 | 1/1 | 0/2 |
| MM02 | 1/1 | 0/2 |
| MM03 | 0/2 | 0/2 |
| MM04 | 1/1 | 0/2 |
| MM05 | 1/1 | 0/2 |
| MM06 | 1/1 | 0/2 |
| MM07 | 1/3 | 0/3 |
| MM08 | 1/3 | 0/3 |
| MM09 | 2/3 | 0/4 |
| MM10 | 1/3 | 0/3 |
| MM11 | 0/2 | 0/3 |
| MM12 | 1/4 | 0/4 |
| MM13 | 0/4 | 0/4 |
| MM14 | 2/4 | 0/4 |
| MM15 | 0/2 | 0/3 |
| MM16 | 1/1 | 0/3 |
| MM17 | 1/4 | 0/4 |
| MM18 | 1/3 | 0/4 |
| MM19 | 1/3 | 1/4 |
| MM20 | 1/4 | 0/4 |

机器汇总见 [summary.json](../../tests/benchmarks/mattermost/results/2026-10-24-ollama/focused/summary.json)。值得单独复查的三个例子：

- **MM01：嵌入确实改善了入口召回。** 中文任务将 `rejectOversizedMessage` 排在第一，原始 cosine 约 0.6165；docstring 已说明拒绝发生在 markdown/图片代理处理之前。但是 `source` 没有 `utf8.RuneCountInString(message)`，所以仍缺“按字节还是字符计算”的实现依据。该例是部分有效上下文，不能因锚点 0/2 就判成完全无用。
- **MM03：维护约定仍没有被找到。** vector/hybrid 必要文件均 0/2；首位是 `AllowIdentityPropsUpdate`，来源是一个变量声明。简单关键词虽能找到 `createPostChecks` 所在文件，默认文本仍没有函数内的同步维护约定。
- **MM20：主题接近不等于契约证据。** 首位 `SilentNotification bool` 与静默主题接近，但不能据此回答 HTTP query 的 `silent` 如何进入 flags，更不能把这个字段当成请求 query 的直接映射。

另做了一条明确超出该代码切片范围的天气负对照：keyword 返回 0 块，vector/hybrid 仍各返回 10 块，首位为 `YesterdayOnly`。这说明当前 Top-K 返回机制不能以“非空”证明任务得到支持。[负对照原始响应](../../tests/benchmarks/mattermost/results/2026-10-24-ollama/focused/unrelated-control.json)

## 5. 对迭代判断的影响

这次能够排除“本机没有嵌入服务”作为当前验证障碍。现有 OpenAI 兼容客户端可以直接使用本机模型，数据库维度也兼容。无需先开发新的模型 Adapter。

仍需优先处理的缺口有实际证据支持：

1. **完整索引可靠性与阶段可观测性。** 主仓此次在嵌入前超时。下一轮先复现慢写的最小条件，记录各阶段耗时/覆盖/发布状态，不能把索引请求被接受当成内容已可用。
2. **完整源码与正文证据读取。** 62 个必要项中只有 6 个存在于默认检索文本，接入真实模型不会增加索引中没有的函数体或契约。MM01 已证明“命中正确函数”仍可能不够回答。
3. **入口提取与关联正确性。** Mobile mixin REST 方法仍未单独提取，业务 `client.createPost(...)` 的错误自调用边仍存在；[接入向量后的实际关系响应](../../tests/benchmarks/mattermost/results/2026-10-24-ollama/focused/mobile-create-post-callees.json)没有变化。
4. **HTTP/契约关联与版本来源。** 组件库跨仓符号边仍为 0，OpenAPI 未进入当前解析路径，两仓保存的 commit_hash 仍为空。模型相关性不能替代这些结构与出处。
5. **任务检索策略。** Keyword 的中文删除问题继续存在；当前原问题只有 MM13 有关键词结果。先补证据和输入处理，再分别评估查询分解、模型提示格式或排序调整；本次使用原始任务文本，不引入模型指令前缀或针对题集的改写。

建议保持[迭代指导](../development/iteration-guide.md)的方向，先将 AST 慢写复现和“正确获取并返回证据”作为第一批范围讨论。后续再验证一条真实跨仓 HTTP 链。当前证据支持继续进行有边界的迭代，也表明“嵌入接通”与“可信跨仓上下文”之间仍有明确工程工作。

原始材料入口：[运行配置与完整/组件范围](../../tests/benchmarks/mattermost/results/2026-10-24-ollama/run-notes.json)、[冻结输入哈希](../../tests/benchmarks/mattermost/results/2026-10-24-ollama/input-hashes.json)、[采集脚本快照](../../tests/benchmarks/mattermost/results/2026-10-24-ollama/harness/)。数据库导出是本次实际状态，未提交完整第三方源码树或大型 AST JSON。
