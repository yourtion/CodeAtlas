# Mattermost 探索性诊断基线

本目录保存一期固定素材清单、模型生成并源码核验的 20 道问题、诊断脚本与实际结果。它不是产品实现、全仓基准或独立保留集。

- [问题与逐条源码证据](../../../docs/research/2026-10-23-mattermost-questions.md)
- [结果、断点与建议](../../../docs/research/2026-10-23-mattermost-baseline.md)
- [固定素材清单](manifest.json)、[机器题集](questions.json)
- [2026-10-23 原始结果](results/2026-10-23/summary.json)

## 使用真实 Ollama 的验证流程

`qwen3-embedding:0.6b` 已在本机验证为 1024 维，可通过现有 OpenAI 兼容客户端连接。使用前仍应验证本机实际模型和端点；不自动下载或替换模型。

```bash
python3 tests/benchmarks/mattermost/probe_ollama.py --output-dir "$MM_WORK/probes"
```

该命令断言真实单条/批量请求、索引顺序、维度、有限值、非零向量、重复一致性和缺失模型错误；完整请求和响应保存在指定目录。一次中英文相关/不相关对照只作冒烟观察，不作为语义检索成绩。

在下文独立数据库/API 流程中使用以下嵌入配置。当前示例模型的实际输出正好匹配现有数据库 `vector(1024)`，不需要修改 schema。CodeAtlas 配置的维度会校验输出长度，当前客户端未通过请求参数缩减模型输出维度。

```dotenv
EMBEDDING_BACKEND=openai
EMBEDDING_API_ENDPOINT=http://127.0.0.1:11434/v1/embeddings
EMBEDDING_API_KEY=
EMBEDDING_MODEL=qwen3-embedding:0.6b
EMBEDDING_DIMENSIONS=1024
EMBEDDING_BATCH_SIZE=50
EMBEDDING_TIMEOUT=120s
EMBEDDING_MAX_RETRIES=0
```

完成正常解析并启动使用上述配置的 API 后，明确开启真实向量索引。`index` 默认仍为 skip_vectors=true，以便复现 10 月 23 日历史结果。

```bash
python3 tests/benchmarks/mattermost/run.py index --work-dir "$MM_WORK" --with-vectors --request-timeout 900
python3 tests/benchmarks/mattermost/run.py query --work-dir "$MM_WORK" --mode keyword --phase ollama-keyword
python3 tests/benchmarks/mattermost/run.py query --work-dir "$MM_WORK" --mode vector --phase ollama-vector
python3 tests/benchmarks/mattermost/run.py query --work-dir "$MM_WORK" --mode hybrid --phase ollama-hybrid
python3 tests/benchmarks/mattermost/run.py query --work-dir "$MM_WORK" --mode keyword --phase ollama-keyword-control --diagnostic-query
python3 tests/benchmarks/mattermost/run.py summarize --work-dir "$MM_WORK"
```

以上 API URL 默认是 18089。本次 10 月 24 日运行使用独立 API 18090、数据库端口 55440，命令显式加 `--api-url http://127.0.0.1:18090`。不要连接到历史测试或开发数据库。不要执行下面的 NULL 文本诊断 seed，它不属于真实模型验证。

索引结束后，通过**只读** SQL 导出真实数据库证据，再验证所有可嵌入 chunk 的 ID/文本哈希、维度、模型与非空情况，并抽取 Go/TypeScript/Swift 各一条存储向量重新生成后比较：

```bash
docker exec -i codeatlas-mm-bench psql -v ON_ERROR_STOP=1 -q -tA \
  -U codeatlas -d codeatlas_mm_bench \
  < tests/benchmarks/mattermost/database-evidence.sql > "$MM_WORK/database-evidence.json"
python3 tests/benchmarks/mattermost/verify_vectors.py --work-dir "$MM_WORK"
```

使用自己的专用容器和数据库名称。本次实际名称记录在相应结果目录 `run-notes.json`。验证器仅证明向量/文本入库与三条重嵌入抽检，不认证召回相关性、调用关系或来源版本完整性。查询结果同时记录必要证据锚点覆盖；命中文件和有结果块仍不能作为答题通过。旧结果文件保留原样，不与这次真实向量结果合并。

若完整索引被 AST 写入阻塞，可以在**另一个空数据库/API**做明确标注的组件控制实验：`index --with-vectors --omit-ast`。它只从请求的每个文件中清空 nodes，保留全部符号、关系及默认检索文本，原始 parse JSON 不修改；响应证据记录省略的 AST 数量。完整索引与该控制实验必须分开存放。组件实验成功只能证明其声明范围内的嵌入/检索链路，不能替代完整 AST 管道通过。

29 份上游完整文件下载到临时目录，不提交第三方源码树或大型 AST JSON。收据保存固定 commit、URL、文件大小和 SHA-256。仓库许可文件也在清单中；使用素材时保留各自许可，不假设整个生态具有同一许可。

## 执行方法

需要 Go/CGO/Tree-sitter 的现有构建环境、Python 3.9+、curl、Docker。以下命令在 CodeAtlas 根目录执行。使用新建的专用数据库，不指向已有开发数据。基线 CodeAtlas commit 和两个上游 commit 均记录在 manifest；测试其他版本时另外保存结果，并记录实际代码版本。工作目录固定后不要在同一次运行中移动它。

```bash
MM_WORK=$(mktemp -d /tmp/codeatlas-mm.XXXXXX)
mkdir -p "$MM_WORK/bin"
go build -o "$MM_WORK/bin/codeatlas" ./cmd/cli
go build -o "$MM_WORK/bin/api" ./cmd/api
python3 tests/benchmarks/mattermost/run.py prepare --work-dir "$MM_WORK"
python3 tests/benchmarks/mattermost/run.py parse --work-dir "$MM_WORK" --cli "$MM_WORK/bin/codeatlas"
python3 tests/benchmarks/mattermost/run.py audit --work-dir "$MM_WORK"

# 首次需要构建；本次实际运行复用了已有 codeatlas-db:latest。
docker build -f docker/Dockerfile -t codeatlas-mm-db .
docker run --name codeatlas-mm-bench \
  -e POSTGRES_USER=codeatlas -e POSTGRES_PASSWORD=codeatlas_bench_only \
  -e POSTGRES_DB=codeatlas_mm_bench -p 127.0.0.1:55439:5432 \
  -d codeatlas-mm-db
docker exec codeatlas-mm-bench pg_isready -U codeatlas -d codeatlas_mm_bench
```

确认数据库 ready 后启动 API（此进程必须保持运行；API 初始化实际迁移）：

```bash
env DB_HOST=127.0.0.1 DB_PORT=55439 DB_USER=codeatlas \
  DB_PASSWORD=codeatlas_bench_only DB_NAME=codeatlas_mm_bench DB_SSLMODE=disable \
  API_HOST=127.0.0.1 API_PORT=18089 ENABLE_AUTH=false \
  EMBEDDING_API_ENDPOINT=http://127.0.0.1:1234/v1/embeddings \
  EMBEDDING_API_KEY= EMBEDDING_DIMENSIONS=1024 EMBEDDING_MAX_RETRIES=0 \
  "$MM_WORK/bin/api" > "$MM_WORK/api.log" 2>&1 &
MM_API_PID=$!
curl --noproxy '*' -fsS http://127.0.0.1:18089/health
```

启动可能尚未完成时重试 health，确认成功再执行下一步。2026-10-23 的 1234 端口没有运行嵌入服务；本例不启动模拟模型。若该端口已有真实服务，应另行标记环境，不能把结果当成同条件复现。

```bash
python3 tests/benchmarks/mattermost/run.py index --work-dir "$MM_WORK"
python3 tests/benchmarks/mattermost/run.py query --work-dir "$MM_WORK" --mode keyword --phase as-is-keyword
python3 tests/benchmarks/mattermost/run.py query --work-dir "$MM_WORK" --mode hybrid --phase as-is-hybrid
```

索引固定使用 skip_vectors=true，并保存两个仓库的索引响应；任一失败返回非零状态，应停止后续结果解释。CLI 默认输出含完整 AST，本切片约 198 MB；index 使用文件经 curl 上传，避免本次 Python 大缓冲发送遇到的本机 ENOBUFS。`query` 保存每题 HTTP 状态，即使是 500；脚本成功退出不代表题目通过。

## 可选诊断介入：与原状结果严格分开

以下仅用于定位关键词层的问题，**不是正常索引流程，不得用于计算向量质量或答题通过率**。必须先保存上面的原状结果。seed 的文本完全来自默认分块字段，不添加题集答案或源码正文。

```bash
python3 tests/benchmarks/mattermost/run.py diagnostic-sql --work-dir "$MM_WORK"
docker exec -i codeatlas-mm-bench psql -v ON_ERROR_STOP=1 -q \
  -U codeatlas -d codeatlas_mm_bench < "$MM_WORK/diagnostic-keyword-seed.sql"
python3 tests/benchmarks/mattermost/run.py query --work-dir "$MM_WORK" --mode keyword --phase diagnostic-text-original
python3 tests/benchmarks/mattermost/run.py query --work-dir "$MM_WORK" --mode keyword --phase diagnostic-text-keyword --diagnostic-query
python3 tests/benchmarks/mattermost/run.py summarize --work-dir "$MM_WORK"
```

诊断行的 embedding 是 NULL。当前 GetByVectorIDs 不能把它扫描到 string，QA 又忽略取源错误，因此诊断响应的 source 完整度不能代表正常向量入库后的情况。summary 有意不提供答题准确率；默认文本的证据覆盖来自独立 audit。

复现后先保存工作目录中的索引响应、queries、source-audit、summary、收据和必要日志，再清理本次创建的资源：

```bash
kill "$MM_API_PID"
docker rm -f -v codeatlas-mm-bench
```

## 结果含义

| 文件/字段 | 用途与限制 |
| --- | --- |
| `download-receipt.json` | 固定版本真实输入和下载哈希 |
| `source-audit.json` | 必要证据是否存在、是否解析、是否进入默认文本；不是答案评分 |
| `queries/*.json` | 每道实际 query、repo_ids、模式、HTTP 状态、原始响应与诊断 |
| `primary_file_hit / neighbor_file_hit` | 主命中/一跳邻居来自必要文件；命中文件不代表命中必要方法或代码 |
| `primary_anchor_hit` | 原始响应恰好含必要子串；不检查语义正确性，NULL 诊断阶段不可用于正常源码完整率 |
| `summary.json` | 不同阶段分开汇总；answer_accuracy 始终为 null |
| `database-*.json` | 本次只读 SQL 统计，记录 commit、跨仓边、文本行数量等 |
| `query-normalization.json` | 20 个原问题在实际 split_identifier/plainto_tsquery 下的结果，揭示中文被删除和英文 AND 组合 |
| `structural-audit.json` 与 `mobile-create-post-callees.json` | 解析符号缺失和真实调用关系错误的独立证据 |
| `input-hashes.json` | 本次脚本/清单/题集指纹；后续修改后需为新运行另存指纹 |

当前 QA 返回体没有 repo_id；诊断脚本根据冻结 parser 输出的 symbol_id 映射仓库后再比较 repo+path。这个外部评分辅助不能算成产品已经返回来源仓库。文件命中按唯一 repo+path 汇总，证据审计则按题内必要项计数，跨题可能重复。

首次基线生成题目、查源码与诊断使用了相同材料，存在探索集偏差。后续需增加独立真实任务、错误关联反例和兼容版本运行验证，再做带真实嵌入服务及固定模型/预算的对照；不要把 diagnostic_query 的结果回填给原问题。

## WP1 完整索引回归（2026-10-25）

[本轮诊断与结果](../../../docs/research/2026-10-25-wp1-ast-reliability.md)保留了原实现 900 秒超时、真实父外键计划、最小写入对照、两次独立新库及同内容重索引。`wp1_full.py` 接收现有冻结素材目录、API/CLI 二进制、专用 Docker 容器和端口，创建两个新的 `codeatlas_wp1_` 数据库；第一库经 CLI 完整写入后执行一次正常 HTTP 重索引，第二库交换两仓顺序。每次均保存全部 AST 并核对 2,630 条真实向量，任何断言失败返回非零退出码。数据库密码从环境读取。

```bash
python3 tests/benchmarks/mattermost/wp1_full.py \
  --frozen-dir "$MM_FROZEN" --output-dir "$MM_RESULTS" \
  --cli "$MM_CLI" --api "$MM_API" --container "$MM_CONTAINER" \
  --db-prefix codeatlas_wp1_repeat --db-port 55441 --api-port 18092
```

先独立构建待测版本的二进制；环境中的 `DB_PASSWORD` 必须对应专用容器。输出目录和数据库前缀每次换新，脚本不会清空旧测试库。`tests/benchmarks/astwrite` 默认提供只回滚的父闭合节点前缀探针，`repeat.py` 可用相同探针对原始/修复二进制交换顺序。额外的 `--state-sequence` 仅允许最初为空且名称以 `codeatlas_wp1_` 开头的专用库，在同一连接依次运行 fresh、after_rollback、after_truncate；最后一种状态会清空该探针库。输出包括 backend_pid、物理大小与初始统计值。局部计划设置只用于诊断，不是产品开关或验收修复。
