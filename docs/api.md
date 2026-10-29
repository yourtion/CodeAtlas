# API 服务指南

> CodeAtlas HTTP API 完整参考

## 概述

CodeAtlas API 提供 RESTful 接口用于：
- 仓库管理
- 代码搜索
- 关系查询
- 向量检索

**Base URL**: `http://localhost:8080/api/v1`

## 快速开始

```bash
# 健康检查
curl http://localhost:8080/health

# 搜索函数
curl "http://localhost:8080/api/v1/search?q=main&type=function"

# 查找调用关系
curl "http://localhost:8080/api/v1/relationships?symbol_id=xxx&type=call"
```

## 端点参考

### 仓库管理

#### 创建仓库

```http
POST /api/v1/repositories
Content-Type: application/json

{
  "name": "myproject",
  "url": "https://github.com/user/repo",
  "branch": "main"
}
```

响应：
```json
{
  "repo_id": "uuid",
  "name": "myproject",
  "created_at": "2025-11-20T10:00:00Z"
}
```

#### 获取仓库列表

```http
GET /api/v1/repositories
```

响应：
```json
{
  "repositories": [
    {
      "repo_id": "uuid",
      "name": "myproject",
      "url": "https://github.com/user/repo",
      "branch": "main",
      "commit_hash": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
      "indexed_at": "2025-11-20T10:00:00Z"
    }
  ]
}
```

#### 获取仓库详情

```http
GET /api/v1/repositories/:repo_id
```

#### 删除仓库

```http
DELETE /api/v1/repositories/:repo_id
```

### 索引与阶段收据

`POST /api/v1/index` 接收 `repo_name`、CLI `parse` 生成的 `parse_output` 和可选的 `options`，例如 `skip_vectors`。正常响应包含下列字段（数值为示例）：

```json
{
  "run_id": "uuid",
  "repo_id": "uuid",
  "status": "success",
  "files_processed": 1,
  "symbols_created": 3,
  "nodes_created": 200,
  "edges_created": 2,
  "vectors_created": 0,
  "duration": "100ms",
  "summary": {
    "embedding_status": "disabled",
    "index_publication": {
      "generation": "uuid",
      "revision": "",
      "revision_status": "version_unknown",
      "structure_status": "structure_ready"
    }
  }
}
```

`run_id` 对应服务端 `index_stage` 结构化日志。日志区分解码、验证、元数据、旧数据处理、文件/符号/AST/边、结构提交、图处理和 embedding 请求/入库，包含阶段耗时、累计 `processed`、`committed`、总量与单位。事务内处理完成的数量不等于已经提交；AST 进度按批次采样，最多每秒一次。

schema 验证失败返回 HTTP 400，数据库/结构写入失败返回 HTTP 500，并返回 `status=failed`、`run_id`、`summary.failed_stage` 和 `errors`。同时保留旧客户端读取的 `error`/`details`。结构事务失败时该事务的最终计数为 0；提交后的取消仍保留已提交数量。仓库元数据可能独立存在，不能仅依据仓库列表判定索引就绪。

`summary.embedding_status` 区分 `not_started`、`disabled`、`completed`、`failed`；模型失败与结构写入失败分别记录。事务成功时，`summary.index_publication` 与仓库 `metadata.index_publication` 标识同一个已提交结构代际，和 `commit_hash` 在同一事务发布。首次结构失败可能只留下仓库身份；失败重索引保留旧结构与旧 publication。同仓索引（包含派生写入）串行化。

可选 `commit_hash` 必须是完整 40/64 位十六进制 revision。提供时，本次非空代码文件清单完整替换该仓已索引文件，包括删除和重命名；不支持 incremental、非事务发布或解析报告失败的清单。省略时保持旧请求按路径更新兼容语义，成功写入清空旧 revision 并标记 `version_unknown`。错误配置返回 HTTP 400。两仓同路径需要独立 file ID，旧解析身份碰撞将明确拒绝并回滚。

没有 source_manifest 的非空 revision 仍为 reported。携带有效 Git 字节证明时，服务端独立验证 commit/tree/blob 身份、路径成员、SHA-256、文件大小与范围，并与结构原子发布 git_content_verified 状态和 manifest 收据。该状态表示索引字节与给定 commit 匹配，不认证远端 URL、作者或解析语义。旧请求不会自动升级。见 [WP2 契约](development/wp2-publication-contract.md)。

`options.identity_scheme` 可选 `legacy`（旧请求默认）或 `repo_v1`。后者在服务端统一映射文件、符号、AST 与关系 ID 到仓库命名空间，允许同一份相对路径 bundle 索引到两个仓库。它要求非空、无失败文件的事务化完整清单；即使没有 revision，也完整替换该仓已索引文件。绝对路径、路径逃逸和虚拟 external 文件作为代码输入会被拒绝。重建旧索引时使用相同 repo_id，旧身份及旧 generation 随完整替换失效。publication 中返回实际 identity_scheme。

### 固定 generation 的文件与符号读取

先从索引收据或仓库 `metadata.index_publication` 取得 revision/generation，再调用：

```http
GET /api/v1/repositories/:id/files?generation=<uuid>&revision=<full-commit>
GET /api/v1/files/:file_id/symbols?repo_id=<uuid>&generation=<uuid>&revision=<full-commit>
```

无版本发布的 revision 留空，generation 仍必需。两种读取在同一个只读 REPEATABLE READ 事务中核对仓库发布状态、读取文件/符号，并返回 scope 与每项 source_ref。已经开始的读取可以在旧快照完成；替换发生后再请求旧 generation 返回 HTTP 409 `scope_unavailable`，不会自动取最新同路径文件。

source_ref 包含 repo_id、revision、generation、相对路径 path、SHA-256 content_hash、半开区间 byte_range.start/end 和 revision_status。字节从 0 开始，直接对应原始 UTF-8/CRLF 字节；展示行号仍为符号的 start_line/end_line。hash 来自已索引 checksum；状态可为 git_content_verified、reported 或 version_unknown。后两者只有声明身份。所有状态都不代表已存储原文，原文读取留给 WP3。

不完整/非法 scope 返回 400 `invalid_scope`，其他仓库或不存在的文件返回 404 `file_not_in_scope`，旧绝对路径/无 SHA-256/越界范围返回 409 `source_identity_unavailable`。每次最多读取 1,000 个文件或符号，超出返回 422 `evidence_too_large`，不静默截断；后续再增加分页。

文件符号请求完全不带 scope 参数时保持旧响应。其他查询的可选 scope 见下一节；完全省略 scope 的旧请求保持兼容，不提供固定代际保证。`POST /files` 对已发布仓库返回 409 `published_repository_requires_reindex`，避免旁路修改绕过 generation；未发布的旧上传流程继续兼容。

### Git source_manifest 与多仓查询

CLI `parse --path <Git根> --commit <完整SHA> --output bundle.json` 生成的 parse_output 可直接作为索引输入。source_manifest v1 携带 algorithm（sha1/sha256）、revision、selection=indexed_files、原始 commit/tree 对象及文件字节（JSON base64）。服务端独立验证，不下载请求 URL，也不执行 Git/checkout。它要求 repo_v1、非增量事务发布，文件集合与 parse_output 必须完全一致。上限为 10,000 文件、每 blob 1 MiB、证明材料合计 64 MiB。无效证明在仓库身份创建前返回 400；写入失败则保留旧 publication。完整性范围是本次已索引文件，不等于整个 Git tree 的覆盖率。

`POST /search` 和 `POST /qa` 可增加 scopes 数组：

```json
{
  "query": "Entry",
  "mode": "keyword",
  "scopes": [{"repo_id": "<uuid>", "revision": "<完整SHA>", "generation": "<uuid>"}]
}
```

省略 repo_ids 时从 scopes 推导；同时提供时，两者仓库集合必须一致。1～32 个不同仓库在同一个只读一致快照中核对、召回、展开与取 chunk；查询向量在事务外生成。响应返回实际 scopes，每个主符号/邻居包含 source_ref；QA Markdown 也包含对应身份。图或 chunk 读取失败会使 scoped 请求失败，不用空数组冒充成功。

所有 callers/callees/dependencies/transitive-* 与 `/qa/chunks` 支持 `repo_id/revision/generation` 查询参数，或 URL 编码的 `scopes=[...]` 多仓数组，两种形式不能混用。关系响应包含 subject_source_ref，返回符号必须属于已声明 scope；跨出 scope 返回 409 source_identity_unavailable。每次最多解析 4,096 个不同符号来源，超出返回 422 evidence_too_large。旧 scope 在查询前失效时返回 409 scope_unavailable，不回退最新版本。

QA 的 source 与 chunks 的 content 仍是已索引检索文本，显式标记 source_kind/content_kind=embedding_text。SourceRef 描述对应符号在原文件中的身份与范围，检索文本本身不是原文片段的逐字证明。

### 代码搜索

#### 搜索符号

```http
GET /api/v1/search?q=main&type=function&repo_id=xxx
```

参数：
- `q` - 搜索关键词（必需）
- `type` - 符号类型（可选：function, class, interface, variable）
- `repo_id` - 仓库 ID（可选）
- `language` - 语言（可选：go, javascript, python 等）
- `limit` - 结果数量（默认 20）

响应：
```json
{
  "results": [
    {
      "symbol_id": "uuid",
      "name": "main",
      "kind": "function",
      "signature": "func main()",
      "file_path": "src/main.go",
      "repo_name": "myproject",
      "span": {
        "start_line": 10,
        "end_line": 25
      }
    }
  ],
  "total": 1
}
```

#### 语义搜索

```http
POST /api/v1/search/semantic
Content-Type: application/json

{
  "query": "function that handles user authentication",
  "repo_ids": ["uuid"],
  "limit": 10
}
```

响应：
```json
{
  "results": [
    {
      "symbol_id": "uuid",
      "name": "authenticateUser",
      "similarity": 0.92,
      "file_path": "src/auth.go",
      "snippet": "func authenticateUser(username, password string) error { ... }"
    }
  ]
}
```

### 关系查询

#### 查找调用关系

```http
GET /api/v1/relationships?symbol_id=xxx&type=call&direction=outgoing
```

参数：
- `symbol_id` - 符号 ID（必需）
- `type` - 关系类型（call, import, extends, implements, reference）
- `direction` - 方向（outgoing, incoming, both）
- `depth` - 深度（默认 1）

响应：
```json
{
  "relationships": [
    {
      "edge_id": "uuid",
      "source": {
        "symbol_id": "uuid",
        "name": "main",
        "file_path": "src/main.go"
      },
      "target": {
        "symbol_id": "uuid",
        "name": "processData",
        "file_path": "src/processor.go"
      },
      "edge_type": "call"
    }
  ]
}
```

#### 查找依赖关系

```http
GET /api/v1/dependencies?repo_id=xxx
```

响应：
```json
{
  "dependencies": [
    {
      "package_name": "github.com/gin-gonic/gin",
      "version": "v1.9.0",
      "type": "direct"
    }
  ]
}
```

#### 传递调用链（多跳）

返回从指定符号出发沿调用边递归可达的全部符号，用递归 CTE 在 `edges` 表上
多跳遍历实现。结果按最短跳数升序、去重（含环也不会重复）。

```http
GET /api/v1/symbols/:id/transitive-callees?depth=5
```

| 参数 | 说明 | 默认 |
|------|------|------|
| `id` | 起始符号 ID（路径参数，必填） | — |
| `depth` | 最大跳数（1=直接调用，2=隔一跳，依此类推） | 5 |

**语义**："起始符号的执行会触及哪些代码"——例如查 `main` 的传递调用链
可得到整棵调用子树。

响应：
```json
{
  "symbols": [
    {
      "symbol_id": "...",
      "name": "processData",
      "kind": "function",
      "file_path": "main.go",
      "signature": "func processData()",
      "depth": 1
    }
  ],
  "total": 1,
  "depth": 5
}
```

#### 反向影响范围（多跳）

返回沿调用边反向递归可达的全部符号。

```http
GET /api/v1/symbols/:id/transitive-callers?depth=5
```

**语义**："修改起始符号会影响哪些代码"——例如查某底层函数的传递调用方
可得到所有直接/间接依赖它的入口点。响应结构同上。

> 注：递归深度通过 `depth` 控制（默认 5），防止大型调用图上的递归爆炸。
> 服务端用 `WITH RECURSIVE` + `UNION` 去重，天然防环。

### QA 上下文组装

QA 端点把"检索 + 1 跳图谱扩展"组装为可直接喂给 LLM 的上下文。服务端**不做生成**，只返回结构化上下文块 + 拼好的 Markdown prompt，调用方（CLI / 外部 LLM 工具）自行消费。

#### 提问答上下文

```http
POST /api/v1/qa
Content-Type: application/json

{
  "query": "用户登录流程涉及哪些函数",
  "repo_ids": ["repo-uuid-1", "repo-uuid-2"],
  "language": "go",
  "kind": ["function"],
  "mode": "hybrid",
  "limit": 10,
  "include_source": false,
  "expand_callers": true,
  "expand_callees": true
}
```

请求字段：

| 字段 | 类型 | 默认 | 说明 |
|------|------|------|------|
| `query` | string | — | 自然语言问题或符号名（必填） |
| `repo_ids` | string[] | 全库 | 仓库 ID 列表，支持多仓库过滤 |
| `language` | string | 不限 | 按语言过滤 |
| `kind` | string[] | 不限 | 按符号类型过滤（function/class/...） |
| `mode` | string | `hybrid` | 检索模式：`hybrid`（向量+关键词重排）/`vector`/`keyword` |
| `limit` | int | 10 | Top-K 命中数 |
| `include_source` | bool | false | 是否在 prompt 中内联源码片段（按 chunk 取） |
| `expand_callers` | bool | true | 是否拉取命中符号的 1 跳 caller |
| `expand_callees` | bool | true | 是否拉取命中符号的 1 跳 callee |

> `expand_callers`/`expand_callees` 是三态字段：省略时默认 `true`，显式传 `false` 才关闭。

响应：
```json
{
  "query": "用户登录流程涉及哪些函数",
  "blocks": [
    {
      "symbol": {
        "symbol_id": "uuid",
        "name": "Login",
        "kind": "function",
        "signature": "func Login(ctx, creds) error",
        "file_path": "auth/login.go:42",
        "language": "go",
        "docstring": "..."
      },
      "similarity": 0.87,
      "match_mode": "hybrid",
      "callers": [/* 1 跳调用方，每边 Top-5 */],
      "callees": [/* 1 跳被调用方 */],
      "chunk_id": "vec-xxx"
    }
  ],
  "prompt": "# Code Context\n\n## Question\n...",
  "truncated": false,
  "chunk_ids": ["vec-xxx", "vec-yyy"]
}
```

- `prompt` 是拼好的 Markdown（含 Question / Repositories / Relevant Symbols 三段，每个符号带签名、docstring、callers/callees），可直接粘贴给 LLM。`truncated` 标记是否因 8000 token 软上限被截断（超限时优先保留高相似度 block）。
- `chunk_ids` 是所有 block 的 chunk id 汇总，供按需取源码（见下）。

#### 按 chunk id 取源码

默认路径（`include_source=false`）不返回源码。需要时用此端点批量拉取：

```http
GET /api/v1/qa/chunks?ids=id1,id2,id3
```

| 参数 | 说明 |
|------|------|
| `ids` | 逗号分隔的 chunk id 列表，最多 50 个 |

响应：
```json
{
  "chunks": [
    {
      "chunk_id": "id1",
      "symbol_id": "sym-1",
      "content": "func Login(...) error { ... }"
    }
  ]
}
```


### 文件和符号

#### 获取文件详情

```http
GET /api/v1/files/:file_id
```

响应：
```json
{
  "file_id": "uuid",
  "path": "src/main.go",
  "language": "go",
  "size": 1024,
  "symbols": [
    {
      "symbol_id": "uuid",
      "name": "main",
      "kind": "function"
    }
  ]
}
```

#### 获取符号详情

```http
GET /api/v1/symbols/:symbol_id
```

响应：
```json
{
  "symbol_id": "uuid",
  "name": "main",
  "kind": "function",
  "signature": "func main()",
  "file_path": "src/main.go",
  "span": {
    "start_line": 10,
    "end_line": 25,
    "start_byte": 200,
    "end_byte": 450
  },
  "docstring": "main is the entry point",
  "calls": ["processData", "handleError"],
  "called_by": []
}
```

## 认证

### API Key 认证（推荐）

```bash
curl -H "Authorization: Bearer YOUR_API_KEY" \
  http://localhost:8080/api/v1/search?q=main
```

配置：
```bash
export CODEATLAS_API_KEY=your-secret-key
```

### 基本认证

```bash
curl -u username:password \
  http://localhost:8080/api/v1/search?q=main
```

## 错误处理

### 错误响应格式

```json
{
  "error": {
    "code": "INVALID_REQUEST",
    "message": "Missing required parameter: q",
    "details": {
      "parameter": "q"
    }
  }
}
```

### 错误码

| 状态码 | 错误码 | 说明 |
|--------|--------|------|
| 400 | INVALID_REQUEST | 请求参数错误 |
| 401 | UNAUTHORIZED | 未授权 |
| 404 | NOT_FOUND | 资源不存在 |
| 429 | RATE_LIMIT_EXCEEDED | 超过速率限制 |
| 500 | INTERNAL_ERROR | 服务器内部错误 |

## 集成示例

### JavaScript

```javascript
// 使用 fetch
async function searchCode(query) {
  const response = await fetch(
    `http://localhost:8080/api/v1/search?q=${encodeURIComponent(query)}`,
    {
      headers: {
        'Authorization': 'Bearer YOUR_API_KEY'
      }
    }
  );
  return await response.json();
}

// 使用 axios
const axios = require('axios');

const client = axios.create({
  baseURL: 'http://localhost:8080/api/v1',
  headers: {
    'Authorization': 'Bearer YOUR_API_KEY'
  }
});

async function getRelationships(symbolId) {
  const { data } = await client.get('/relationships', {
    params: { symbol_id: symbolId, type: 'call' }
  });
  return data;
}
```

### Python

```python
import requests

class CodeAtlasClient:
    def __init__(self, base_url, api_key):
        self.base_url = base_url
        self.headers = {'Authorization': f'Bearer {api_key}'}
    
    def search(self, query, symbol_type=None):
        params = {'q': query}
        if symbol_type:
            params['type'] = symbol_type
        
        response = requests.get(
            f'{self.base_url}/search',
            params=params,
            headers=self.headers
        )
        response.raise_for_status()
        return response.json()
    
    def get_relationships(self, symbol_id, edge_type='call'):
        response = requests.get(
            f'{self.base_url}/relationships',
            params={'symbol_id': symbol_id, 'type': edge_type},
            headers=self.headers
        )
        response.raise_for_status()
        return response.json()

# 使用
client = CodeAtlasClient('http://localhost:8080/api/v1', 'YOUR_API_KEY')
results = client.search('main', symbol_type='function')
```

### Go

```go
package main

import (
    "encoding/json"
    "fmt"
    "net/http"
    "net/url"
)

type Client struct {
    BaseURL string
    APIKey  string
    HTTP    *http.Client
}

func (c *Client) Search(query, symbolType string) (map[string]interface{}, error) {
    params := url.Values{}
    params.Add("q", query)
    if symbolType != "" {
        params.Add("type", symbolType)
    }
    
    req, _ := http.NewRequest("GET", 
        c.BaseURL+"/search?"+params.Encode(), nil)
    req.Header.Set("Authorization", "Bearer "+c.APIKey)
    
    resp, err := c.HTTP.Do(req)
    if err != nil {
        return nil, err
    }
    defer resp.Body.Close()
    
    var result map[string]interface{}
    json.NewDecoder(resp.Body).Decode(&result)
    return result, nil
}
```

### cURL

```bash
# 搜索
curl -H "Authorization: Bearer YOUR_API_KEY" \
  "http://localhost:8080/api/v1/search?q=main&type=function"

# 创建仓库
curl -X POST \
  -H "Authorization: Bearer YOUR_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"name":"myproject","url":"https://github.com/user/repo"}' \
  http://localhost:8080/api/v1/repositories

# 查找关系
curl -H "Authorization: Bearer YOUR_API_KEY" \
  "http://localhost:8080/api/v1/relationships?symbol_id=xxx&type=call"
```

## 最佳实践

### 1. 分页

```bash
# 使用 limit 和 offset
curl "http://localhost:8080/api/v1/search?q=main&limit=20&offset=0"
curl "http://localhost:8080/api/v1/search?q=main&limit=20&offset=20"
```

### 2. 过滤

```bash
# 组合多个过滤条件
curl "http://localhost:8080/api/v1/search?q=main&type=function&language=go&repo_id=xxx"
```

### 3. 批量查询

```bash
# 使用 POST 批量查询符号
curl -X POST \
  -H "Content-Type: application/json" \
  -d '{"symbol_ids":["uuid1","uuid2","uuid3"]}' \
  http://localhost:8080/api/v1/symbols/batch
```

### 4. 缓存

```javascript
// 客户端缓存
const cache = new Map();

async function searchWithCache(query) {
  if (cache.has(query)) {
    return cache.get(query);
  }
  
  const result = await searchCode(query);
  cache.set(query, result);
  return result;
}
```

### 5. 错误重试

```python
import time
from requests.adapters import HTTPAdapter
from requests.packages.urllib3.util.retry import Retry

# 配置重试策略
retry_strategy = Retry(
    total=3,
    backoff_factor=1,
    status_forcelist=[429, 500, 502, 503, 504]
)

adapter = HTTPAdapter(max_retries=retry_strategy)
session = requests.Session()
session.mount("http://", adapter)
session.mount("https://", adapter)
```

## 性能优化

### 1. 使用语义搜索

语义搜索比关键词搜索更准确：
```bash
# 关键词搜索（快但不准确）
curl "http://localhost:8080/api/v1/search?q=auth"

# 语义搜索（慢但准确）
curl -X POST \
  -H "Content-Type: application/json" \
  -d '{"query":"function that handles user authentication"}' \
  http://localhost:8080/api/v1/search/semantic
```

### 2. 限制结果数量

```bash
# 只获取前 10 个结果
curl "http://localhost:8080/api/v1/search?q=main&limit=10"
```

### 3. 指定仓库

```bash
# 在特定仓库中搜索（更快）
curl "http://localhost:8080/api/v1/search?q=main&repo_id=xxx"
```

## 速率限制

默认速率限制：
- 每分钟 60 次请求
- 每小时 1000 次请求

响应头：
```
X-RateLimit-Limit: 60
X-RateLimit-Remaining: 59
X-RateLimit-Reset: 1637654400
```

## WebSocket（实时更新）

```javascript
const ws = new WebSocket('ws://localhost:8080/api/v1/ws');

ws.onmessage = (event) => {
  const update = JSON.parse(event.data);
  console.log('Index updated:', update);
};

// 订阅仓库更新
ws.send(JSON.stringify({
  type: 'subscribe',
  repo_id: 'xxx'
}));
```

## 下一步

- 查看 [CLI 工具](cli.md) 了解如何生成索引数据
- 查看 [配置指南](configuration.md) 自定义 API 行为
- 查看 [部署指南](deployment.md) 部署到生产环境
