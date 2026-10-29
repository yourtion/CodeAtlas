# CLI 工具指南

> CodeAtlas 命令行工具完整参考

## 概述

CodeAtlas CLI 提供两个主要命令：
- `parse` - 解析代码生成 AST
- `index` - 将解析结果索引到数据库

## Parse 命令

### 基本用法

```bash
# 解析仓库
codeatlas parse --path /path/to/repo

# 解析单个文件
codeatlas parse --file main.go

# 保存到文件
codeatlas parse --path /path/to/repo --output result.json
```

### 选项

#### 必需（二选一）
- `--path, -p` - 仓库或目录路径
- `--file, -f` - 单个文件路径

#### 可选
- `--output, -o` - 输出文件路径（默认 stdout）
- `--language, -l` - 过滤语言（go, javascript, typescript, python, kotlin, java, swift, objc, c, cpp）
- `--workers, -w` - 并发数（默认 CPU 核心数）
- `--verbose, -v` - 详细日志
- `--ignore-pattern` - 忽略模式（可重复）
- `--no-ignore` - 禁用所有忽略规则
- `--semantic` - 启用 LLM 语义增强

### 常用示例

```bash
# 只解析 Go 文件
codeatlas parse --path . --language go

# 使用 4 个并发
codeatlas parse --path . --workers 4

# 忽略测试文件
codeatlas parse --path . \
  --ignore-pattern "*.test.js" \
  --ignore-pattern "*.spec.ts"

# 启用语义增强
export CODEATLAS_LLM_API_KEY=sk-xxx
codeatlas parse --path . --semantic
```

### 输出格式

```json
{
  "files": [
    {
      "file_id": "uuid",
      "path": "src/main.go",
      "language": "go",
      "symbols": [
        {
          "symbol_id": "uuid",
          "name": "main",
          "kind": "function",
          "signature": "func main()",
          "span": {
            "start_line": 10,
            "end_line": 25
          }
        }
      ]
    }
  ],
  "relationships": [
    {
      "edge_id": "uuid",
      "source_id": "uuid",
      "target_id": "uuid",
      "edge_type": "call"
    }
  ],
  "metadata": {
    "total_files": 150,
    "success_count": 145,
    "failure_count": 5
  }
}
```

## Index 命令

### 基本用法

```bash
# 索引解析结果
export CODEATLAS_API_URL=http://localhost:8080
codeatlas index --input result.json --name myproject

# 指定服务器地址
codeatlas index --input result.json \
  --name myproject \
  --api-url http://localhost:8080
```

### 选项

- `--input, -i` - 解析结果文件路径（与 --path 二选一）
- `--name, -n` - 仓库名称（必需）
- `--api-url` - API 服务器地址（也可设置 CODEATLAS_API_URL）
- `--batch-size` - 批处理大小（默认 100）
- `--verbose, -v` - 详细日志
- `--repo-id, -r` - 重索引时使用同一个仓库 ID
- `--commit` - 从指定完整 Git commit 的原始 blob 解析并附带可核验清单；与 --incremental 不兼容
- `--identity-scheme` - repo_v1 或 legacy；完整 --path 默认 repo_v1，有证明的 bundle 自动采用 repo_v1，旧 --input/--incremental 默认 legacy
- `--scope-output` - 将已提交 repo/revision/generation 写成 JSON，供后续查询复用

### 示例

```bash
# 基本索引
codeatlas index -i result.json -n myproject

# 大批量索引
codeatlas index -i result.json -n myproject --batch-size 500

# 远程服务器
codeatlas index -i result.json -n myproject \
  --api-url https://codeatlas.example.com
```

完整 --path 索引默认使用 repo_v1，服务端按 repo_id 隔离同路径文件及所有关系身份，并完整替换该仓索引。首次返回的 repo_id 应在后续重索引时复用；旧 bundle 保持 legacy，可用 --identity-scheme repo_v1 显式迁移，输入必须是规范化仓库相对路径。绝对路径 bundle 应重新用 --path 解析；显式 repo_v1 与 --incremental 不兼容。

显式 --commit 要求 --path 是 Git 根，从原始 commit blob 创建临时快照；当前工作区改动不会被标成该 commit，checkout/smudge 不参与。parse 也支持同名标志，离线 bundle 携带证明，index --input 会复用其中的 revision。无 --commit 的旧输入保持 reported/version_unknown；完整 repo_v1 请求仍按完整清单替换。空清单、解析失败、绝对路径、symlink/gitlink 作为源码叶子、非事务/增量版本发布均不支持。

```bash
codeatlas parse --path /repo --commit <完整SHA> --output bundle.json
codeatlas index --input bundle.json --name myproject --repo-id <uuid> \
  --api-url http://localhost:8080 --scope-output scope.json
codeatlas ask --question Entry --mode keyword --scopes-file scope.json --json \
  --api-url http://localhost:8080
codeatlas search --query Entry --mode hybrid --scopes-file scope.json --json \
  --api-url http://localhost:8080
codeatlas impact --symbol <symbol-id> --scopes-file scope.json --json \
  --api-url http://localhost:8080
```

scope 文件是包含 1～32 个不同仓库条目的 JSON 数组。scoped search 使用服务端的查询向量配置。索引替换后旧 scope 返回不可用，应显式使用新收据；不自动改成最新版本。JSON 与 QA Markdown 均保留来源身份。--include-source 展示的是 indexed retrieval text，文件原文读取留给后续工作。详见 [发布契约](development/wp2-publication-contract.md)。

## Impact 命令

可视化某个符号的"影响范围"——基于多跳可达性查询，把传递调用链或反向影响范围
以分层缩进树形式输出。依赖已索引的代码库与运行中的 API 服务。

### 基本用法

```bash
codeatlas impact --symbol <symbol-id> [options]
```

### 选项

| 选项 | 说明 | 默认 |
|------|------|------|
| `--symbol, -s` | 起始符号 ID（必填） | — |
| `--direction, -d` | 遍历方向：`callees`（正向，默认）或 `callers`（反向） | `callees` |
| `--depth` | 最大跳数（0 表示用服务端默认，通常为 5） | 0 |
| `--api-url` | API 服务地址（或 `CODEATLAS_API_URL` 环境变量） | — |
| `--api-token` | API 认证 token（或 `CODEATLAS_API_TOKEN` 环境变量） | — |

### 两种语义

- **callees（默认）**：起始符号"会调用到哪些代码"。例如查 `main` 得到整棵调用子树，
  直观看到程序入口会触及哪些函数。
- **callers**：起始符号"被哪些代码调用"。例如查某个底层工具函数得到所有直接/间接
  依赖它的入口点，用于评估改动它的影响范围。

### 示例

```bash
# 查某符号的传递调用链（默认 depth=5）
codeatlas impact --symbol abc-123

# 反向：查谁（直接/间接）调用了它
codeatlas impact --symbol abc-123 --direction callers

# 限制只看 3 跳以内
codeatlas impact --symbol abc-123 --depth 3
```

### 输出格式

按 depth（跳数）分层，同层符号按名字排序：

```
Transitive callees (max depth=5, 8 symbols, 47ms)

call (depth=1, 2):
  ├── processData [function]  main.go
  ├── validateInput [function]  main.go

call (depth=2, 3):
  ├── saveToDB [function]  db.go
  ├── logEvent [function]  log.go
  └── parseConfig [function]  config.go
```

> 注：输出按最短跳数分层（BFS），同层符号的精确父节点未追溯。若需完整路径树，
> 需增强 API 返回 parent 信息（当前为集合视图）。

## 环境变量

### LLM 配置（用于 --semantic）

```bash
# OpenAI
export CODEATLAS_LLM_API_KEY=sk-xxx
export CODEATLAS_LLM_MODEL=text-embedding-3-small
export CODEATLAS_LLM_API_URL=https://api.openai.com/v1

# 本地模型
export CODEATLAS_LLM_API_URL=http://localhost:8000/v1
export CODEATLAS_LLM_MODEL=local-model
```

### 数据库配置（用于 index）

```bash
export DB_HOST=localhost
export DB_PORT=5432
export DB_USER=codeatlas
export DB_PASSWORD=codeatlas
export DB_NAME=codeatlas
```

## 支持的语言

| 语言 | 扩展名 | 特性 |
|------|--------|------|
| Go | .go | 包、函数、结构体、接口 |
| JavaScript | .js, .jsx | 模块、函数、类 |
| TypeScript | .ts, .tsx | 类型、接口、装饰器 |
| Python | .py | 模块、函数、类、装饰器 |
| Kotlin | .kt, .kts | 类、函数、属性 |
| Java | .java | 类、方法、注解 |
| Swift | .swift | 类、函数、协议 |
| Objective-C | .h, .m, .mm | 接口、实现、协议 |
| C | .c, .h | 函数、结构体 |
| C++ | .cpp, .hpp | 类、模板、命名空间 |

## 默认忽略规则

### 目录
- `.git/`, `node_modules/`, `vendor/`
- `__pycache__/`, `.venv/`, `venv/`
- `dist/`, `build/`, `.next/`

### 文件
- 二进制: `.exe`, `.dll`, `.so`
- 图片: `.jpg`, `.png`, `.gif`
- 压缩: `.zip`, `.tar`, `.gz`

使用 `--no-ignore` 禁用所有规则。

## 性能优化

### 1. 调整并发数

```bash
# CPU 密集型（小文件）
codeatlas parse --path . --workers 8

# I/O 密集型（大文件）
codeatlas parse --path . --workers 4
```

### 2. 过滤语言

```bash
# 只解析需要的语言
codeatlas parse --path . --language go
```

### 3. 排除不需要的文件

```bash
codeatlas parse --path . \
  --ignore-pattern "vendor/*" \
  --ignore-pattern "*.min.js"
```

### 4. 批量处理

```bash
# 分目录解析
codeatlas parse --path ./backend -o backend.json
codeatlas parse --path ./frontend -o frontend.json

# 分别索引
codeatlas index -i backend.json -r myproject-backend
codeatlas index -i frontend.json -r myproject-frontend
```

## 故障排除

### 解析失败

```bash
# 使用 verbose 查看详细信息
codeatlas parse --path . --verbose

# 检查特定文件
codeatlas parse --file problematic.go --verbose
```

### 内存不足

```bash
# 减少并发数
codeatlas parse --path . --workers 2

# 分批处理
codeatlas parse --path ./src --output src.json
codeatlas parse --path ./lib --output lib.json
```

### 语义增强失败

```bash
# 检查 API key
echo $CODEATLAS_LLM_API_KEY

# 测试连接
curl -H "Authorization: Bearer $CODEATLAS_LLM_API_KEY" \
  https://api.openai.com/v1/models
```

### 索引失败

```bash
# 检查数据库连接
psql -U codeatlas -d codeatlas -c "SELECT 1;"

# 检查 API 服务器
curl http://localhost:8080/health

# 使用小批量
codeatlas index -i result.json -r myproject --batch-size 50
```

## 集成示例

### CI/CD 集成

```yaml
# .github/workflows/parse.yml
name: Parse Codebase
on: [push]
jobs:
  parse:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v2
      - name: Build CLI
        run: make build-cli
      - name: Parse code
        run: ./bin/cli parse --path . --output ast.json
      - name: Upload artifact
        uses: actions/upload-artifact@v2
        with:
          name: ast-output
          path: ast.json
```

### 与 jq 结合

```bash
# 提取所有函数名
codeatlas parse --path . | \
  jq -r '.files[].symbols[] | select(.kind == "function") | .name'

# 统计符号类型
codeatlas parse --path . | \
  jq '[.files[].symbols[].kind] | group_by(.) | 
      map({kind: .[0], count: length})'

# 查找特定文件的符号
codeatlas parse --path . | \
  jq '.files[] | select(.path | contains("main.go")) | .symbols'
```

### 定时任务

```bash
#!/bin/bash
# daily-parse.sh

REPO_PATH="/path/to/repo"
OUTPUT_DIR="/path/to/output"
DATE=$(date +%Y%m%d)

# 解析
codeatlas parse --path "$REPO_PATH" \
  --output "$OUTPUT_DIR/parse-$DATE.json"

# 索引
codeatlas index \
  --input "$OUTPUT_DIR/parse-$DATE.json" \
  --repo-name "myproject"

# 清理旧文件（保留 7 天）
find "$OUTPUT_DIR" -name "parse-*.json" -mtime +7 -delete
```

## 最佳实践

1. **开发环境**: 使用 `--language` 过滤，加快解析速度
2. **生产环境**: 使用 `--semantic` 获得更好的语义理解
3. **大型仓库**: 分目录解析，避免内存问题
4. **CI/CD**: 只解析变更的文件，节省时间
5. **定期索引**: 使用定时任务保持索引最新

## 下一步

- 查看 [API 指南](api.md) 了解如何查询索引数据
- 查看 [配置指南](configuration.md) 自定义解析行为
- 查看 [架构设计](architecture.md) 了解解析器原理
- 查看 [质量评估](evaluation.md) 了解如何评估图谱与检索质量

---

## eval 命令

评估代码知识图谱与检索质量，输出指标报告。

```bash
# 评估真实仓库（结构断言，建基线）
codeatlas eval --repo <repo_id> --db "host=localhost port=5432 user=codeatlas dbname=codeatlas sslmode=disable"

# 评估 fixture 真值集（门禁用）
codeatlas eval --fixtures --db "..." --format json

# 只跑某一类
codeatlas eval --repo <repo_id> --only graph
```

详见 [质量评估指南](evaluation.md)。
