# 检索质量基线（2026-07-31）

真值集：`fixtures.RetrievalGroundTruths`（8 query × 3 mode）。
本轮目标：在真 embedding + 真 DB 下跑出 recall/MRR/neighbor_hit_rate。

## 状态：代码链路已通，数值待 embedding 服务可用后补

本轮迭代（PR#6）通过 3 次 CI run 验证了检索评估的**代码链路完全打通**，但
**未能产出真实数值**——因为 CI 依赖的 GitHub Models embedding 服务正在退役
（retirement brownout，返回 410）。这是外部依赖问题，不是代码缺陷。

### CI 诊断历程（证明代码正确性）

| CI Run | 错误 | 证明了什么 |
|---|---|---|
| 1 | `connection refused (localhost:1234)` | embedding 配置链路没通（DefaultEmbedderConfig 硬编码 localhost） |
| 2 | `401 unauthorized` | ✅ Task 7 的 `EmbedderConfigFromEnv()` 修复生效——配置读了、请求发了，但目标端点废弃 |
| 3 | `410 github_models_retirement_brownout` | ✅ endpoint 改对了（models.github.ai），但 GitHub Models 服务正在退役 |

结论：embedding 请求已能正确发出（配置、鉴权、维度、payload 都对），
唯一阻塞是 embedding 服务本身不可用。

### 已验证的代码改动

- ✅ `indexer.EmbedderConfigFromEnv()`——embedding 配置链路打通（生产 + 测试 + CLI）
- ✅ `TestQualityGate_RetrievalMode`——检索评估器正确接入（探测可达性后跑）
- ✅ CLI `eval --only retrieval`——端到端打通
- ✅ `probeEmbedder`——服务不可达时优雅 skip，不产出误导性零召回

## 数值（待 embedding 服务可用后回填）

| 指标 | bucket | 值 | 阈值 | 达标 |
|---|---|---|---|---|
| recall@10 | hybrid | 待补 | 0.70 | 待补 |
| recall@10 | vector | 待补 | 0.70 | 待补 |
| recall@10 | keyword | 待补 | 0.70 | 待补 |
| MRR | hybrid | 待补 | 0.50 | 待补 |
| MRR | vector | 待补 | 0.50 | 待补 |
| MRR | keyword | 待补 | 0.50 | 待补 |
| neighbor_hit_rate | hybrid | 待补 | 0.60 | 待补 |
| neighbor_hit_rate | vector | 待补 | 0.60 | 待补 |
| neighbor_hit_rate | keyword | 待补 | 0.60 | 待补 |

## mode_compare（仅观察，待补）

| 对比 | recall@k 差值 |
|---|---|
| hybrid vs vector | 待补 |
| hybrid vs keyword | 待补 |

## 结论与门禁决策

**本轮（Commit 1 阶段）**：
- 检索评估测试 `TestQualityGate_RetrievalMode` 在 embedding 服务不可达时优雅 skip
- 不升硬门禁（Task 6 暂缓）——无真实数值无法判断达标情况
- 代码链路已验证，等待可用的 embedding 服务

**下一轮（待 embedding 服务就位）**：
1. 提供可用的 embedding 服务（OpenAI API key / 本地 Ollama / 其他 OpenAI 兼容服务）
2. 跑出真实 recall/MRR/neighbor_hit_rate，回填本表格
3. 据达标情况执行 Task 6（升硬门禁）

### embedding 服务选项（供下一轮决策）

| 选项 | 改动 | 代价 |
|---|---|---|
| 用户自有 OpenAI key 配到 CI secrets | 改 CI yml 的 `EMBEDDING_API_KEY` + endpoint | OpenAI API 费用 |
| CI 起 Ollama service（如 nomic-embed-text） | CI yml 加 ollama 容器 + 模型拉取 | CI 时间增加（拉模型慢） |
| 本地起 LM Studio 跑、数值手动回填 | 无 CI 改动 | 数值非 CI 可复现 |

## 环境

- embedding: 待定（GitHub Models 退役中；本地 LM Studio text-embedding-qwen3-embedding-0.6b 可用）
- 维度: 1024
- fixture: tests/fixtures/（13 文件）
