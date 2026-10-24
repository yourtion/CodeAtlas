#!/usr/bin/env python3
"""Verify real ingestion against parser chunks, then re-embed stored samples."""
import argparse
import hashlib
import json
import math
from pathlib import Path

from probe_ollama import cosine, save
from run import http_json, read_json, symbol_content


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--work-dir", type=Path, required=True)
    parser.add_argument("--model", default="qwen3-embedding:0.6b")
    parser.add_argument("--endpoint", default="http://127.0.0.1:11434/v1/embeddings")
    parser.add_argument("--dimensions", type=int, default=1024)
    args = parser.parse_args()
    database = read_json(args.work_dir / "database-evidence.json")
    output = args.work_dir / "vector-verification"
    output.mkdir(parents=True, exist_ok=True)
    checks = []

    def check(condition, label):
        checks.append({"check": label, "passed": bool(condition)})
        save(output / "checks.json", checks)
        if not condition:
            raise AssertionError(label)

    expected = {}
    for path in (args.work_dir / "parsed").glob("*.json"):
        for file in read_json(path)["files"]:
            for symbol in file["symbols"]:
                content = symbol_content(symbol)
                if content:
                    expected[(symbol["symbol_id"], 0)] = hashlib.md5(content.encode()).hexdigest()
    chunks = database["chunks"]
    actual = {(c["entity_id"], c["chunk_index"]): c["content_md5"] for c in chunks}
    stats = database["vector_stats"]
    check(stats["rows"] == len(expected), "every eligible default chunk has a vector")
    check(len(chunks) == len(actual), "no duplicate entity/chunk entries")
    check(actual == expected, "stored chunk identity and text exactly match parser-derived chunks")
    check(stats["null_embeddings"] == 0, "all embeddings non-NULL")
    check(stats["min_dimensions"] == stats["max_dimensions"] == args.dimensions, "all database vectors have configured dimensions")
    check(stats["min_norm"] > 0 and math.isfinite(stats["max_norm"]), "all database vectors nonzero and finite norm")
    check({c["model"] for c in chunks} == {args.model}, "single configured model across all rows")
    check(all(c["repo_id"] and c["path"] and c["entity_type"] == "symbol" for c in chunks), "every vector resolves to a real repository symbol")
    samples = []
    for item in database["samples"]:
        request = {"model": args.model, "input": [item["content"]]}
        response = http_json(args.endpoint, request, timeout=120)
        save(output / ("reembed-" + item["language"] + ".json"), {"request": request, "response": response})
        check(response["http_status"] == 200, item["language"] + " re-embedding HTTP 200")
        data = response["body"].get("data", [])
        check(len(data) == 1 and len(data[0]["embedding"]) == args.dimensions, item["language"] + " re-embedding shape")
        fresh = data[0]["embedding"]
        score = cosine(item["embedding"], fresh)
        check(score > 0.9999, item["language"] + " stored vector matches real model output")
        samples.append({"language": item["language"], "path": item["path"],
                        "entity_id": item["entity_id"], "cosine": score,
                        "max_absolute_difference": max(abs(a-b) for a, b in zip(item["embedding"], fresh))})
    summary = {"vector_ingestion_verified": True, "model": args.model, "dimensions": args.dimensions,
               "eligible_chunks": len(expected), "stored_vectors": stats["rows"], "samples": samples,
               "repository_revision_present": all(r["commit_hash"] for r in database["repositories"]),
               "scope": "Checks real vector/text ingestion only; does not certify relevance, graph correctness or provenance completeness"}
    save(output / "summary.json", summary)
    print(json.dumps(summary, ensure_ascii=False))


if __name__ == "__main__":
    main()
