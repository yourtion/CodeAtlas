# 混合检索质量证据链 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 让 recall@10 / MRR / neighbor_hit_rate 在真 embedding + 真 DB 下跑通，产出首份真实基线并固化进 CI，消除混合检索质量的零证据状态。

**Architecture:** 三处改动串联：(1) 扩展 `indexRealFixtures` 在 embedding 可用时生成向量；(2) 新增 `TestQualityGate_RetrievalMode` 接入 `RetrievalEvaluator`；(3) CLI `eval --only retrieval` 端到端打通（当前 `RunRetrieval: false` 写死，实为新增）+ CI 步骤。两段式：先建基线（Commit 1），再升硬门禁（Commit 2）。

**Tech Stack:** Go 1.25、PostgreSQL + pgvector、urfave/cli/v2、GitHub Actions（复用 GitHub Models embedding）

## Global Constraints

- embedding 环境通过 `EMBEDDING_API_KEY` / `EMBEDDING_API_ENDPOINT` 环境变量门控；缺失时测试 `t.Skip`，配了连不上 `t.Fatalf`
- embedding 维度硬约束 1024（`DefaultEmbedderConfig().Dimensions`，与 DB 迁移一致）
- 本轮**先建基线再升门禁**：Commit 1 用 `t.Logf` 观察，Commit 2 升 `t.Errorf` 硬门禁
- 本地必须跑 `make test-integration`（真 DB）验证，不能只跑 `make test`
- 阈值常量（`internal/quality/metrics.go`）：`ThresholdRecallAtK = 0.70`、`ThresholdMRR = 0.50`、`ThresholdNeighborHitRate = 0.60`
- 不改解析器、不改图谱结构、不动前端、不引入 Testcontainers/Ollama

---

## File Structure

| 文件 | 责任 | 改动类型 |
|---|---|---|
| `tests/integration/quality_gate_test.go` | 门禁测试；新增检索模式 + 扩展索引辅助函数 | Modify |
| `tests/integration/main_test.go`（或现有 SetupTestDB 所在文件） | 测试 DB setup | 可能 Modify（加 embedding 门控 helper） |
| `cmd/cli/eval_command.go` | `codeatlas eval` 命令；当前 `RunRetrieval: false` 写死 | Modify |
| `.github/workflows/test-coverage.yml` | CI；新增 retrieval eval 步骤 | Modify |
| `docs/superpowers/baselines/2026-07-31-retrieval-baseline.md` | 首轮真实基线数值 | Create |

---

## Task 1: 扩展 indexRealFixtures 支持 embedding 生成

**目标**：当前 `indexRealFixtures` 用 `SkipVectors: true`，vectors 表为空。改为 embedding 可用时生成向量，不可用时行为不变（保证 `FixtureMode`/`RepoMode` 不回归）。

**Files:**
- Modify: `tests/integration/quality_gate_test.go`（`indexRealFixtures` 函数，约 122-215 行）
- Test: `tests/integration/quality_gate_test.go`（现有 `TestQualityGate_FixtureMode` / `TestQualityGate_RepoMode` 必须保持绿）

**Interfaces:**
- Consumes: `indexer.NewIndexerWithEmbedder(db, config, embedder)`（`internal/indexer/indexer.go:96`）、`indexer.NewOpenAIEmbedder(config, vectorRepo)`（`internal/indexer/embedder.go:264`）、`indexer.DefaultEmbedderConfig()`（`internal/indexer/embedder.go:239`）
- Produces: `indexRealFixtures` 返回的 repoID 对应的 symbols 在 embedding 可用时同步写入 `vectors` 表

**关键背景**：indexer 在 `SkipVectors=false` 且未注入 embedder 时，会自动用 `DefaultEmbedderConfig()`（读 `EMBEDDING_API_ENDPOINT` 等）创建 embedder（`indexer.go:128-135`）。所以最简做法是：环境变量存在时 `SkipVectors: false`，让 indexer 自建 embedder。

- [ ] **Step 1: 新增 embedding 可用性检测 helper**

在 `tests/integration/quality_gate_test.go` 顶部（`indexRealFixtures` 之前）加：

```go
// embeddingAvailable 检测是否配置了 embedding 环境（CI 用 GitHub Models，本地用 LM Studio）。
// 用于决定 indexRealFixtures 是否生成向量、检索评估测试是否跑。
func embeddingAvailable() bool {
	return os.Getenv("EMBEDDING_API_KEY") != "" || os.Getenv("EMBEDDING_API_ENDPOINT") != ""
}
```

确保 import 了 `"os"`。

- [ ] **Step 2: 修改 indexRealFixtures 的 IndexerConfig.SkipVectors**

定位 `indexRealFixtures` 里的 `config := &indexer.IndexerConfig{...}` 块（约 199-205 行），把 `SkipVectors: true` 改为条件赋值：

```go
	config := &indexer.IndexerConfig{
		RepoID:          repoID,
		RepoName:        "quality-gate-test",
		BatchSize:       10,
		WorkerCount:     2,
		SkipVectors:     !embeddingAvailable(), // embedding 可用时生成向量，否则保持原行为
		UseTransactions: true,
	}
```

- [ ] **Step 3: 验证现有图谱门禁测试不回归（无 embedding 环境）**

Run: `make test-integration`（或 `go test ./tests/integration/ -run 'TestQualityGate_FixtureMode|TestQualityGate_RepoMode' -v`，需真 DB）
Expected: 两个测试 PASS。`embeddingAvailable()` 在无环境变量时返回 false，`SkipVectors: true`，行为与改动前完全一致。

- [ ] **Step 4: 提交**

```bash
git add tests/integration/quality_gate_test.go
git commit -m "refactor(test): indexRealFixtures 支持 embedding 可用时生成向量

SkipVectors 改为条件赋值——embedding 环境变量存在时生成向量，
否则保持原行为。为检索评估门禁铺路。"
```

---

## Task 2: 新增 TestQualityGate_RetrievalMode（建基线，Commit 1）

**目标**：接入 `RetrievalEvaluator`，对 8 个 query × 3 mode 跑真 embedding 评估，本轮用 `t.Logf` 观察（不失败）。

**Files:**
- Modify: `tests/integration/quality_gate_test.go`（新增测试函数 + 辅助）
- Test: 新增的 `TestQualityGate_RetrievalMode`

**Interfaces:**
- Consumes: `quality.NewRetrievalEvaluator(runner, truths, modes)`（`internal/quality/retrieval_evaluator.go:31`）、`retrieval.NewHybridRetriever(vectorRepo, edgeRepo, embedder, cfg)`（`internal/retrieval/hybrid_retriever.go`）、`fixtures.RetrievalGroundTruths`（`internal/quality/fixtures/retrieval_ground_truth.go`）、`quality.EvaluateConfig{RunRetrieval: true, RetrievalModes: [...]}`（`internal/quality/report.go:9`）
- Produces: `TestQualityGate_RetrievalMode` 测试函数

**关键背景**：
- `RetrievalRunner` 接口只需 `Query(ctx, RetrievalRequest) ([]ContextBlock, error)`（`retrieval_evaluator.go:19-21`），`HybridRetriever` 已实现
- `NewHybridRetriever(vectorRepo, edgeRepo, embedder, cfg)` 需要 embedder（vector mode 用于 query embedding）；keyword mode 不调 embedder
- `EvaluateConfig.RetrievalModes` 默认 `["hybrid","vector","keyword"]`（`report.go:15`）
- 真值集 `fixtures.RetrievalGroundTruths` 每个 query 有 `Repos []string`（fixture 文件标识），需映射到 indexRealFixtures 产出的 repoID（单 repo 索引，全部 fixture 在一个 repoID 下）

- [ ] **Step 1: 写测试骨架（先失败验证）**

在 `quality_gate_test.go` 末尾新增：

```go
// TestQualityGate_RetrievalMode 在真 DB + 真 embedding 下跑检索评估，建基线。
// 本轮（Commit 1）用 t.Logf 观察，不卡阈值；Commit 2 升硬门禁。
func TestQualityGate_RetrievalMode(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}
	if !embeddingAvailable() {
		t.Skip("检索评估需要 embedding 环境变量（EMBEDDING_API_KEY / EMBEDDING_API_ENDPOINT）")
	}

	testDB := SetupTestDB(t)
	defer testDB.TeardownTestDB(t)

	ctx := context.Background()
	repoID := indexRealFixtures(t, testDB, ctx)

	// 构造 HybridRetriever（vector mode 需要 embedder 做 query embedding）
	vectorRepo := models.NewVectorRepository(testDB.DB)
	edgeRepo := models.NewEdgeRepository(testDB.DB)
	embedder := indexer.NewOpenAIEmbedder(indexer.DefaultEmbedderConfig(), vectorRepo)
	retriever := retrieval.NewHybridRetriever(vectorRepo, edgeRepo, embedder, retrieval.DefaultHybridRetrieverConfig())

	// 真值集：所有 query 的 Repos 都映射到 indexRealFixtures 的单一 repoID
	truths := make([]quality.RetrievalGroundTruth, len(fixtures.RetrievalGroundTruths))
	copy(truths, fixtures.RetrievalGroundTruths)
	for i := range truths {
		truths[i].Repos = []string{repoID}
	}

	retrievalEval := quality.NewRetrievalEvaluator(retriever, truths, []string{"hybrid", "vector", "keyword"})

	// graphEval 必填（Evaluate 签名要求），但本轮只看检索指标
	symbolRepo := models.NewSymbolRepository(testDB.DB)
	fetcher := quality.NewDefaultGraphFetcher(edgeRepo, symbolRepo)
	graphEval := quality.NewGraphEvaluator(fetcher, nil)

	report, err := quality.Evaluate(ctx, quality.EvaluateConfig{
		Mode:           quality.EvalModeFixture,
		FixtureSet:     "retrieval",
		RepoID:         repoID,
		RepoIDs:        []string{repoID},
		RunRetrieval:   true,
		RetrievalModes: []string{"hybrid", "vector", "keyword"},
	}, graphEval, retrievalEval)
	require.NoError(t, err)

	// Commit 1：仅观察，不卡阈值
	t.Logf("=== Retrieval 模式报告（建基线，不卡阈值）===")
	for _, m := range report.Metrics {
		if m.Category == quality.CategoryRetrieval {
			t.Logf("  %s (bucket=%s) = %.4f threshold=%.2f", m.Name, m.Bucket, m.Value, m.Threshold)
		}
	}
}
```

补 import：
```go
"github.com/yourtionguo/CodeAtlas/internal/retrieval"
"github.com/yourtionguo/CodeAtlas/internal/indexer"
```
（`indexer` 可能已 import，确认不重复）

- [ ] **Step 2: 编译验证**

Run: `go build ./tests/integration/...`
Expected: 编译通过。若 `CategoryRetrieval` 常量名不符，grep `internal/quality/metrics.go` 确认实际名称（可能是 `CategoryRetrieval = "retrieval"`）。

- [ ] **Step 3: 跑测试（需真 DB + embedding 环境）**

本地有 LM Studio 时：
Run: `EMBEDDING_API_ENDPOINT=http://localhost:1234/v1/embeddings go test ./tests/integration/ -run TestQualityGate_RetrievalMode -v`
Expected: PASS，t.Logf 输出 recall@10/MRR/neighbor_hit_rate 的真实数值。

本地无 embedding 时：测试 skip，不阻塞。真正的验证发生在 CI（Task 4 接入后）。

- [ ] **Step 4: 提交**

```bash
git add tests/integration/quality_gate_test.go
git commit -m "test(quality): 新增 TestQualityGate_RetrievalMode——真 embedding 建基线

接入 RetrievalEvaluator，对 8 query × 3 mode 跑真 embedding 评估。
本轮仅 t.Logf 观察，不卡阈值。Commit 2 升硬门禁。"
```

---

## Task 3: 首轮基线跑通 + 记录基线文档

**目标**：在 CI（或本地真 embedding）跑出首轮真实数值，记录到基线文档。这是"补证据链"的核心交付物。

**Files:**
- Create: `docs/superpowers/baselines/2026-07-31-retrieval-baseline.md`
- Modify: `.github/workflows/test-coverage.yml`（先加 CI 步骤，才能在 CI 跑出数值）

**说明**：此 Task 依赖 Task 4 的 CI 步骤先就位才能在 CI 跑。实际执行顺序：先做 Task 4 的 CI 改动，push 后从 CI 日志捞数值，回填本 Task 的基线文档。文档先建占位结构，数值待 CI 跑后填。

- [ ] **Step 1: 建基线文档骨架**

创建 `docs/superpowers/baselines/2026-07-31-retrieval-baseline.md`：

```markdown
# 检索质量基线（2026-07-31）

首轮在真 embedding（CI GitHub Models）+ 真 DB 下跑出的检索评估数值。
真值集：`fixtures.RetrievalGroundTruths`（8 query × 3 mode）。

## 数值

| 指标 | bucket | 值 | 阈值 | 达标 |
|---|---|---|---|---|
| recall@10 | hybrid | TBD | 0.70 | TBD |
| recall@10 | vector | TBD | 0.70 | TBD |
| recall@10 | keyword | TBD | 0.70 | TBD |
| MRR | hybrid | TBD | 0.50 | TBD |
| MRR | vector | TBD | 0.50 | TBD |
| MRR | keyword | TBD | 0.50 | TBD |
| neighbor_hit_rate | hybrid | TBD | 0.60 | TBD |
| neighbor_hit_rate | vector | TBD | 0.60 | TBD |
| neighbor_hit_rate | keyword | TBD | 0.60 | TBD |

## mode_compare（仅观察）

| 对比 | recall@k 差值 |
|---|---|
| hybrid vs vector | TBD |
| hybrid vs keyword | TBD |

## 结论与门禁决策

TBD（CI 跑出数值后填写：哪些达标可升门禁，哪些不达标需诊断）

## 环境

- embedding: GitHub Models（CI）/ LM Studio text-embedding-qwen3-embedding-0.6b（本地）
- 维度: 1024
- fixture: tests/fixtures/（13 文件）
```

- [ ] **Step 2: 提交（占位）**

```bash
git add docs/superpowers/baselines/2026-07-31-retrieval-baseline.md
git commit -m "docs(baseline): 检索质量基线骨架——待 CI 跑出数值回填"
```

- [ ] **Step 3: （Task 4 CI 就位后）从 CI 日志捞数值回填**

从 CI 的 `TestQualityGate_RetrievalMode` 日志捞 recall@10/MRR/neighbor_hit_rate，替换所有 `TBD`。在"结论与门禁决策"段写明：达标项升门禁，不达标项的诊断计划。

- [ ] **Step 4: 提交（回填数值）**

```bash
git add docs/superpowers/baselines/2026-07-31-retrieval-baseline.md
git commit -m "docs(baseline): 检索质量首份真实基线——CI embedding 数值"
```

---

## Task 4: 接入 CI —— test-coverage.yml 新增检索评估

**目标**：让 `TestQualityGate_RetrievalMode` 在 CI 真 embedding 下跑起来。CI 已配 GitHub Models（`EMBEDDING_API_KEY: ${{ secrets.GITHUB_TOKEN }}`），现有测试步骤不带 `-short`，所以新测试会自动被 `go test ./...` 触发——**本 Task 主要确认环境变量齐备**。

**Files:**
- Modify: `.github/workflows/test-coverage.yml`

**关键背景**：CI 的 "Run tests with coverage" 步骤已设 `EMBEDDING_API_ENDPOINT: https://models.inference.ai.azure.com/embeddings`、`EMBEDDING_API_KEY: ${{ secrets.GITHUB_TOKEN }}`、`EMBEDDING_DIMENSIONS: 1024`、`INDEXER_SKIP_VECTORS: false`。Task 1 改了 `SkipVectors` 后，`embeddingAvailable()` 在 CI 会返回 true → 自动生成向量 → `TestQualityGate_RetrievalMode` 不再 skip。

- [ ] **Step 1: 确认 CI 环境变量已覆盖 embeddingAvailable 判定**

读 `.github/workflows/test-coverage.yml` 的 "Run tests with coverage" 步骤 env 块，确认有 `EMBEDDING_API_KEY` 或 `EMBEDDING_API_ENDPOINT`（当前两者都有）。

- [ ] **Step 2: 新增显式 retrieval eval 步骤（可选但推荐，便于基线捞数）**

在 "Run tests with coverage" 步骤**之后**新增一步，用 CLI 跑 retrieval eval（依赖 Task 5 CLI 打通）。若 Task 5 未完成，先只依赖测试步骤的日志捞数，跳过本步：

```yaml
    - name: Run retrieval quality evaluation
      env:
        DB_HOST: localhost
        DB_PORT: 5432
        DB_USER: codeatlas
        DB_PASSWORD: codeatlas
        DB_NAME: codeatlas
        EMBEDDING_BACKEND: openai
        EMBEDDING_API_ENDPOINT: https://models.inference.ai.azure.com/embeddings
        EMBEDDING_API_KEY: ${{ secrets.GITHUB_TOKEN }}
        EMBEDDING_DIMENSIONS: 1024
      run: |
        ./bin/codeatlas eval --fixtures --only retrieval --db "host=localhost port=5432 user=codeatlas dbname=codeatlas sslmode=disable" || true
```

`|| true` 是因为本轮 Commit 1 阶段不卡阈值（CLI 可能在数值不达标时 exit 非 0，但 CI 不应因此红）。

- [ ] **Step 3: 提交**

```bash
git add .github/workflows/test-coverage.yml
git commit -m "ci: 新增检索质量评估步骤——复用 GitHub Models embedding"
```

- [ ] **Step 4: push 后从 CI 日志捞数值，回填 Task 3 基线文档**

---

## Task 5: CLI eval --only retrieval 端到端打通

**目标**：当前 `cmd/cli/eval_command.go:139` 写死 `RunRetrieval: false` 并注释"CLI 暂不支持 retrieval（需 embedder）"。打通它：`--only retrieval` 时构造 embedder + HybridRetriever + RetrievalEvaluator，真正跑检索评估。

**Files:**
- Modify: `cmd/cli/eval_command.go`

**Interfaces:**
- Consumes: `indexer.NewOpenAIEmbedder`、`retrieval.NewHybridRetriever`、`quality.NewRetrievalEvaluator`、`fixtures.RetrievalGroundTruths`、`models.NewVectorRepository` / `NewEdgeRepository` / `NewSymbolRepository`
- Produces: `codeatlas eval --fixtures --only retrieval` 可端到端跑出 recall/MRR

**关键背景**：
- eval_command.go 当前 fixture 模式（约 136-146 行）：`cfg := quality.EvaluateConfig{... RunRetrieval: false}`，`Evaluate(ctx, cfg, graphEval, nil)`
- 打通后：构造 embedder（复用 indexer 的 `DefaultEmbedderConfig` + 环境变量）、retriever、retrievalEval，`RunRetrieval: true`，传入 `Evaluate`

- [ ] **Step 1: 读 eval_command.go fixture 模式分支**

Run: `sed -n '120,170p' cmd/cli/eval_command.go`
确认 fixture 模式的 Evaluate 调用位置和 db handle 获取方式。

- [ ] **Step 2: 改造 fixture 模式：`--only retrieval` 时构造检索评估器**

在 fixture 模式分支里，`--only` 含 `retrieval`（或为空）时，构造 embedder + retriever + retrievalEval。示例改法（替换 `RunRetrieval: false` 块）：

```go
	// 构造检索评估器（仅 fixture 模式 + --only retrieval/空）
	runRetrieval := false
	var retrievalEval *quality.RetrievalEvaluator
	onlyFlag := c.String("only")
	if isFixture && (onlyFlag == "" || onlyFlag == "retrieval") {
		// 需要 embedding 环境变量
		if os.Getenv("EMBEDDING_API_KEY") == "" && os.Getenv("EMBEDDING_API_ENDPOINT") == "" {
			return fmt.Errorf("检索评估需要 EMBEDDING_API_KEY / EMBEDDING_API_ENDPOINT 环境变量")
		}
		vectorRepo := models.NewVectorRepository(db)
		edgeRepo := models.NewEdgeRepository(db)
		embedder := indexer.NewOpenAIEmbedder(indexer.DefaultEmbedderConfig(), vectorRepo)
		retriever := retrieval.NewHybridRetriever(vectorRepo, edgeRepo, embedder, retrieval.DefaultHybridRetrieverConfig())
		retrievalEval = quality.NewRetrievalEvaluator(retriever, fixtures.RetrievalGroundTruths, []string{"hybrid", "vector", "keyword"})
		runRetrieval = true
	}

	cfg := quality.EvaluateConfig{
		Mode:           mode,
		FixtureSet:     "call_analysis",
		RepoID:         repoID,
		RunRetrieval:   runRetrieval,
		RetrievalModes: []string{"hybrid", "vector", "keyword"},
	}
	report, err := quality.Evaluate(ctx, cfg, graphEval, retrievalEval)
```

注意：真值集 `fixtures.RetrievalGroundTruths` 的 `Repos` 字段需映射到实际 repoID——CLI fixture 模式如何索引（是否也用 indexRealFixtures 等价逻辑）需读代码确认；若 CLI 索引的 repoID 与真值 Repos 标识不一致，要在此处重映射（类似 Task 2 Step 1 的 `truths[i].Repos = []string{repoID}`）。

- [ ] **Step 3: 编译验证**

Run: `go build ./cmd/cli/...`
Expected: 编译通过。

- [ ] **Step 4: 手动端到端验证（本地有 embedding 时）**

Run: `./bin/codeatlas eval --fixtures --only retrieval --db "host=localhost port=5432 user=codeatlas dbname=codeatlas sslmode=disable"`
Expected: 输出 recall@10/MRR/neighbor_hit_rate 表格。

本地无 embedding 时，验证错误提示友好：`检索评估需要 EMBEDDING_API_KEY / EMBEDDING_API_ENDPOINT 环境变量`。

- [ ] **Step 5: 提交**

```bash
git add cmd/cli/eval_command.go
git commit -m "feat(cli): eval --only retrieval 端到端打通——构造 embedder+retriever 跑检索评估

替换写死的 RunRetrieval: false，fixture 模式下 --only retrieval
构造 OpenAIEmbedder + HybridRetriever + RetrievalEvaluator。"
```

---

## Task 6: 升硬门禁（Commit 2，依赖基线数值）

**目标**：基线确认后（Task 3 回填），把达标的检索指标升为 `t.Errorf` 硬门禁。**此 Task 必须在看到真实数值后才能决定断言哪些指标、阈值多少**——可能全部升，可能只升 hybrid 模式的，视基线而定。

**Files:**
- Modify: `tests/integration/quality_gate_test.go`（`TestQualityGate_RetrievalMode` 的观察段改断言段）

**关键背景**：当前 Commit 1 是 `t.Logf` 观察。Commit 2 仿照 `TestQualityGate_FixtureMode` 的门禁写法（`for _, m := range report.Metrics { if m.Threshold > 0 && !m.Passed { t.Errorf(...) } }`）。

- [ ] **Step 1: 读基线文档，决定哪些指标升门禁**

读 `docs/superpowers/baselines/2026-07-31-retrieval-baseline.md` 的"结论与门禁决策"段。

- [ ] **Step 2: 把 t.Logf 观察段改为门禁断言**

替换 Task 2 Step 1 里的观察段：

```go
	// 门禁断言：达标的检索指标必须通过（仿 FixtureMode 写法）
	for _, m := range report.Metrics {
		if m.Category == quality.CategoryRetrieval && m.Threshold > 0 && !m.Passed {
			t.Errorf("检索质量门禁失败: %s (bucket=%s) = %.4f, 阈值 %.2f", m.Name, m.Bucket, m.Value, m.Threshold)
		}
	}
```

若某指标基线不达标（如 keyword 模式 recall 天然低），可在此处用 bucket 条件豁免（`m.Bucket != "keyword"`），但必须在基线文档说明理由。

- [ ] **Step 3: 本地验证（有 embedding 环境）**

Run: `EMBEDDING_API_ENDPOINT=http://localhost:1234/v1/embeddings go test ./tests/integration/ -run TestQualityGate_RetrievalMode -v`
Expected: PASS（基线达标的指标断言通过）。

- [ ] **Step 4: 提交**

```bash
git add tests/integration/quality_gate_test.go
git commit -m "feat(quality): 检索指标升硬门禁——recall@10/MRR/neighbor_hit_rate

基于 2026-07-31 基线，达标的检索指标从观察升级为 CI 硬门禁。"
```

---

## Self-Review

**1. Spec coverage（逐节核对）**：
- spec §1.3 成功标准①"CI 产出真实数值" → Task 2 + Task 4 ✅
- spec §1.3 成功标准②"基线文档" → Task 3 ✅
- spec §1.3 成功标准③"升硬门禁" → Task 6 ✅
- spec §1.3 成功标准④"本地可复现" → Task 2 Step 3 + embeddingAvailable 门控 ✅
- spec §1.3 成功标准⑤"缺陷诊断" → Task 3 Step 3 的"结论与门禁决策"段承载（基线不达标时在此记录诊断）✅
- spec §3.1 改动清单 5 项全部覆盖 ✅

**2. Placeholder scan**：Task 3 基线文档的 `TBD` 是**故意的**——数值必须等 CI 跑出才能填，这是设计约束（spec §4.2 两段式），不是 plan 占位。Task 6 的断言阈值"视基线而定"同理。其余步骤代码完整，无占位。

**3. Type consistency**：
- `embeddingAvailable()` 在 Task 1 定义，Task 2 使用 ✅
- `quality.NewRetrievalEvaluator(runner, truths, modes)` 签名一致 ✅
- `quality.EvaluateConfig{RunRetrieval, RetrievalModes}` 字段名一致 ✅
- `indexer.NewOpenAIEmbedder(config, vectorRepo)` 签名一致 ✅
- `retrieval.NewHybridRetriever(vectorRepo, edgeRepo, embedder, cfg)` 签名一致 ✅
- `quality.CategoryRetrieval` 常量需 Task 2 Step 2 grep 确认（已标注）

**4. 执行顺序依赖**：Task 3 的数值回填依赖 Task 4 的 CI 步骤就位——已在 Task 3 说明里显式声明执行顺序调整。
