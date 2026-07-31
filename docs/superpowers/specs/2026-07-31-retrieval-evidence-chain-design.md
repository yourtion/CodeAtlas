# 混合检索质量证据链设计（Hybrid Retrieval Evidence Chain）

- **日期**: 2026-07-31
- **状态**: 已批准（设计阶段），待写实现计划
- **范围**: 接入检索评估器到质量门禁测试 + 真 embedding 下建基线 + 固化到 CI，消除"混合检索质量达标"的零证据状态
- **不做**: 解析器改造、图谱结构变更、前端、Testcontainers/Ollama、真实仓库（非 fixture）基线、签名消歧等图谱精度深化项

---

## 1. 背景与目标

### 1.1 问题来源

前四轮迭代（PR#2–#5）已完成：QA 上下文引擎、质量评估系统、跨文件符号消解、精准依赖图 v2。代码层面，检索器（`internal/retrieval/hybrid_retriever.go`）、检索评估器（`internal/quality/retrieval_evaluator.go`）、真值集（`internal/quality/fixtures/retrieval_ground_truth.go`，8 个 query）都已就绪。

但代码就绪 ≠ 质量已验证。基于代码证据，存在三处"影子验证"，导致"混合检索质量达标"这一命题**零可信证据**：

| 位置 | 现状（代码证据） | 问题 |
|---|---|---|
| `tests/integration/quality_gate_test.go` | 调用 `Evaluate(ctx, cfg, graphEval, nil)`——检索评估器传 `nil`，且 `EvaluateConfig.RunRetrieval` 默认 `false` | **检索评估从未在门禁测试里被触发** |
| `internal/quality/retrieval_evaluator.go` | 实现完整（recall@10/MRR/neighbor_hit_rate/mode_compare） | 只在单元测试跑过，**从未在真 DB + 真 embedding 下验证** |
| `tests/integration/quality_gate_test.go:122` `indexRealFixtures` | 只做 `CollectSymbols` + `ResolveEdges` 图谱索引 | **完全不生成 embedding**，检索路径无向量可用 |
| `internal/retrieval/hybrid_retriever_integration_test.go` | 用 `zeroVec` 全零向量 | 只验证 keyword 路径，**从未验证向量召回 + 混合重排** |

结论：至今没有任何证据表明 PR#2 的混合检索器在真实语义向量下能正确召回。这是当前最大的悬空证据债，也是后续所有图谱/检索改动缺乏可信基线的根因。

### 1.2 本轮定位

**让 recall@10 / MRR / neighbor_hit_rate 在真 embedding + 真 DB 下跑通，产出首份真实数值基线，并固化进 CI。**

不做生成、不做新能力，只补证据链。沿用 v2 spec 建立的"先建基线、再升硬门禁"两段式节奏。

### 1.3 成功标准

1. CI 能产出 recall@10 / MRR / neighbor_hit_rate 的真实数值（不再是 zeroVec 影子）
2. 数值记录为基线文档 `docs/superpowers/baselines/2026-07-31-retrieval-baseline.md`
3. 基线确认后，达标指标升为 CI 硬门禁
4. 本地通过 `EMBEDDING_API_KEY` + `make test-integration` 可复现
5. 若基线暴露真实缺陷（如 recall 远低于 0.70），诊断到根因并给出修复或明确后续计划

---

## 2. 方案选择

针对核心约束"embedding 依赖外部 API"，评估了三个方案：

| 方案 | 做法 | 权衡 |
|---|---|---|
| **1. CI 复用 GitHub Models（本轮采用）** | CI 用 `test-coverage.yml` 已配的 GitHub Models（`${{ secrets.GITHUB_TOKEN }}`），本地通过 `EMBEDDING_API_KEY` 门控 | 零新依赖、复用现有配置、改造面最小 |
| 2. Testcontainers + Ollama | 引入 Testcontainers-Go 起 pgvector + 本地 Ollama 提供 embedding | 本地体验最好；但引入新依赖、偏离现有 `make db` 模式、改造面大 |
| 3. 确定性 fake embedder | 基于哈希生成稳定向量，离线可跑 | 完全离线；但 fake 向量不能反映真实语义召回，违背"补真证据"初衷，等于换形式的 zeroVec |

**选择方案 1**：最直接回答"混合检索真实质量行不行"，零新依赖，且符合 v2 spec 已建立的两段式节奏。方案 2 是合理的远期目标但超出本轮范围。

---

## 3. 组件改动与数据流

### 3.1 改动清单

| 文件 | 改动 | 说明 |
|---|---|---|
| `tests/integration/quality_gate_test.go` | **新增** `TestQualityGate_RetrievalMode` | 构造 `RetrievalEvaluator`，配置 `RunRetrieval=true`，对 `RetrievalGroundTruths` 跑真 embedding 评估 |
| `tests/integration/quality_gate_test.go` | **扩展** `indexRealFixtures`（保持签名兼容） | 当前只做图谱索引；在 embedding 环境可用时**额外**生成向量写入 `vectors` 表。无 embedding 时行为不变，保证 `FixtureMode`/`RepoMode` 不回归 |
| `cmd/cli/eval_command.go` | **确认** `--only retrieval` 端到端 | 确保 CLI 能触发检索评估并正确传递 embedding 配置（可能需补配置传递） |
| `.github/workflows/test-coverage.yml` | **新增** eval 步骤 | 在现有测试后追加 `codeatlas eval --fixtures --only retrieval`，复用已配好的 GitHub Models embedding |
| `docs/superpowers/baselines/2026-07-31-retrieval-baseline.md` | **新增** | 记录首轮真实 recall/MRR/neighbor_hit 数值 |

### 3.2 数据流

```
RetrievalGroundTruths (8 queries, 已就绪)
        │
        ▼
indexRealFixtures ──索引──► 真 DB (symbols/edges/files)
        │   ◄──本轮新增──►        │
   Embedder.Generate ◄────── vectors 表（真 embedding，不再是 zeroVec）
        │                        │
        ▼                        ▼
RetrievalEvaluator.Evaluate(query × mode)
        │  每个 query 跑 hybrid/vector/keyword 三种 mode
        │   ├─ vector   （纯向量召回）
        │   ├─ keyword  （BM25 关键词召回）
        │   └─ hybrid   （混合重排）
        ▼
recall@10 / MRR / neighbor_hit_rate / mode_compare
        │
        ▼
   基线文档 + (确认后) CI 硬门禁
```

`RetrievalEvaluator` 接收一个 `RetrievalRunner`（`HybridRetriever` 实现），三种 mode 的指标通过 `metricForMode` 产出，带 bucket 区分。`mode_compare` 在多 mode 时自动计算 hybrid vs vector/keyword 的 recall@k 差值（仅观察）。

---

## 4. 关键设计决策

### 4.1 embedding 门控——环境变量驱动，不 hardcode

检索评估测试用辅助函数判断"能否跑真 embedding"：

```go
// 概念伪代码
func skipIfNoEmbedding(t *testing.T) {
    t.Helper()
    if testing.Short() {
        t.Skip("Skipping integration test in short mode")
    }
    if os.Getenv("EMBEDDING_API_KEY") == "" && os.Getenv("EMBEDDING_API_ENDPOINT") == "" {
        t.Skip("检索评估需要 embedding 环境变量（EMBEDDING_API_KEY / EMBEDDING_API_ENDPOINT）")
    }
}
```

- **CI**：`test-coverage.yml` 已注入 `EMBEDDING_API_KEY: ${{ secrets.GITHUB_TOKEN }}` + GitHub Models 端点 → **跑**
- **本地**：用户配置 `.env` 的 `localhost:1234`（LM Studio）或同等端点 → **跑**
- **本地未配置** → **skip**，不影响 `make test` 快速反馈

关键区分：**"没配置"→ skip**，**"配了但连不上"→ `t.Fatalf` 失败**。后者不能静默放过，否则又是新的影子验证。

### 4.2 先建基线，再升门禁——两段式 commit

仿照 v2 spec 的成熟节奏（先合 `test(quality): 补真值`，再合 `feat(quality): 启用硬门禁`）：

- **Commit 1（建基线）**：接入检索评估，所有指标用 `t.Logf` 观察（不失败）。产出基线文档。
- **Commit 2（升门禁）**：基线确认后，把达标的指标升为 `t.Errorf` 硬门禁。

为什么不一上来就硬门禁？因为 recall@10 在真 embedding 下到底多少**是未知数**。万一首次跑出来 0.45（低于 `ThresholdRecallAtK = 0.70`），硬门禁会让 CI 直接红，而我们还不知道是检索器真有 bug 还是阈值不合理。先观察、建基线、再决策。

相关阈值常量（`internal/quality/metrics.go`）：
- `ThresholdRecallAtK = 0.70`
- `ThresholdMRR = 0.50`
- `ThresholdNeighborHitRate = 0.60`

### 4.3 若基线暴露缺陷，本轮负责诊断修复

本轮**最大的不确定性**。可能的缺陷与排查方向：
- recall 偏低 → embedding 维度不匹配？混合重排权重不对？真值标注问题？
- MRR 偏低 → 重排打分逻辑问题？

本轮不承诺"一定修好"（取决于缺陷复杂度），但承诺**诊断到根因并给出修复或明确的后续计划**。不会出现"跑出来不合格就默默降门禁"。

---

## 5. 错误处理

| 场景 | 处理 |
|---|---|
| embedding API 不可达（CI 抖动 / 本地未开 LM Studio） | `Embedder.Generate` 返回错误 → `t.Fatalf` 明确报错。区分"没配置（skip）"和"配了但连不上（失败）" |
| embedding 维度与迁移硬编码（1024）不匹配 | pgvector 插入报维度错 → 当前已是硬约束，本轮不放宽，测试明确暴露 |
| recall/MRR 计算分母为 0（relevantSet 空） | 沿用 `retrieval_evaluator.go` 现有逻辑：空集时 recall=0，不 panic |
| 某个 query 在某 mode 下零召回 | 记录但不 fatal——这正是 mode_compare 要观察的差异，不应阻断评估 |

---

## 6. 测试策略

本轮本质是**给已有代码补端到端验证**，分三层：

1. **集成测试（本轮核心产出）**
   - `TestQualityGate_RetrievalMode`：真 DB + 真 embedding，跑 8 个 query × 3 mode
   - 断言：评估能跑完不报错；指标值写入基线；Commit 2 阶段追加门禁断言

2. **现有单元测试不回归**
   - `retrieval_evaluator_test.go` / `hybrid_retriever_test.go` 保持绿
   - `make test`（`-short`）确认 fast 路径不受影响

3. **CI 全量验证（对齐 AGENTS.md 要求）**
   - 本地先跑 `make test-integration`（真 DB），不能只跑 `make test` 就声称已验证
   - 确认 `test-coverage.yml` 新增 eval 步骤在 CI 绿

---

## 7. 风险

| 风险 | 概率 | 影响 | 缓解 |
|---|---|---|---|
| 首次跑出 recall 远低于 0.70 | 中 | 高 | 决策 4.2 两段式：先观察建基线，不立即硬门禁；决策 4.3 预留诊断修复空间 |
| `indexRealFixtures` 改造牵动现有图谱门禁测试 | 中 | 中 | 改造时跑全量 `quality_gate_test`，确保 `FixtureMode`/`RepoMode` 不回归 |
| GitHub Models 在 CI 限流/不稳定 | 低 | 中 | eval 步骤设合理 retry；`EMBEDDING_MAX_RETRIES` 已配（3 次） |
| embedding 慢导致 CI 超时 | 低 | 中 | fixture 规模小（8 query），`EMBEDDING_BATCH_SIZE=50` 足够；观察首轮耗时 |

**最大风险**：首轮真 embedding 数字可能暴露 PR#2 检索器的真实缺陷，本轮范围可能从"补证据链"扩展为"诊断并修复检索器"。已在决策 4.3 预留空间。

---

## 8. 相关文件参考

- `internal/quality/retrieval_evaluator.go` — 检索评估器（已实现）
- `internal/quality/report.go` — `Evaluate` 顶层入口（`RunRetrieval` 控制）
- `internal/quality/metrics.go` — 阈值常量
- `internal/quality/fixtures/retrieval_ground_truth.go` — 8 个 query 真值集
- `internal/retrieval/hybrid_retriever.go` — 被评估的混合检索器
- `tests/integration/quality_gate_test.go` — 门禁测试（本轮主要改动点）
- `cmd/cli/eval_command.go` — `codeatlas eval` 命令
- `.github/workflows/test-coverage.yml` — CI（本轮新增 eval 步骤）
- 前序 spec：`docs/superpowers/specs/2026-07-07-quality-eval-system-design.md`、`2026-07-08-precision-graph-v2-design.md`
