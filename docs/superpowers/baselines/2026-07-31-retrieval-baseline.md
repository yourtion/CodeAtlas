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
