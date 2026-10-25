#!/usr/bin/env python3
"""Assert real local OpenAI-compatible embeddings and preserve raw evidence."""
import argparse
import hashlib
import json
import math
from pathlib import Path
import time
import urllib.error
import urllib.request


def save(path, data):
    path.write_text(json.dumps(data, ensure_ascii=False, indent=2) + "\n")


def cosine(a, b):
    return sum(x * y for x, y in zip(a, b)) / math.sqrt(sum(x*x for x in a) * sum(x*x for x in b))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--url", default="http://127.0.0.1:11434")
    parser.add_argument("--model", default="qwen3-embedding:0.6b")
    parser.add_argument("--dimensions", type=int, default=1024)
    parser.add_argument("--output-dir", type=Path, required=True)
    args = parser.parse_args()
    args.output_dir.mkdir(parents=True, exist_ok=True)
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    checks = []

    def request(name, path, body=None):
        req = urllib.request.Request(args.url + path,
                                     None if body is None else json.dumps(body).encode(),
                                     {} if body is None else {"Content-Type": "application/json"})
        started = time.monotonic()
        try:
            with opener.open(req, timeout=120) as response:
                status, raw = response.status, response.read()
        except urllib.error.HTTPError as exc:
            status, raw = exc.code, exc.read()
        except (urllib.error.URLError, TimeoutError) as exc:
            save(args.output_dir / (name + ".json"), {"request": body, "transport_error": str(exc)})
            raise
        result = {"url": args.url + path, "request": body, "http_status": status,
                  "elapsed_ms": round((time.monotonic() - started) * 1000),
                  "response_sha256": hashlib.sha256(raw).hexdigest(), "body": json.loads(raw)}
        # Preserve only the selected model; don't archive unrelated local model metadata.
        if name == "tags":
            result["body"] = {"models": [{k: v for k, v in m.items() if k != "details"} |
                                        {"details": {k: v for k, v in m.get("details", {}).items() if k != "parent_model"}}
                                        for m in result["body"].get("models", []) if m["name"] == args.model]}
        save(args.output_dir / (name + ".json"), result)
        return result

    def check(condition, message):
        checks.append({"check": message, "passed": bool(condition)})
        save(args.output_dir / "checks.json", checks)
        if not condition:
            raise AssertionError(message)

    def vectors(response, count):
        check(response["http_status"] == 200, "embedding HTTP 200")
        data = response["body"].get("data", [])
        check(len(data) == count, "one vector per input")
        check([item["index"] for item in data] == list(range(count)), "response indices match input order")
        result = [item["embedding"] for item in data]
        check(all(len(v) == args.dimensions for v in result), "all dimensions match database")
        check(all(all(isinstance(x, (int, float)) and math.isfinite(x) for x in v) for v in result), "all vector values finite")
        check(all(sum(x*x for x in v) > 0 for v in result), "all vectors nonzero")
        return result

    request("version", "/api/version")
    tags = request("tags", "/api/tags")
    check(bool(tags["body"].get("models")), "selected model already installed")
    texts = ["用户发送消息时，客户端构造请求，服务端检查消息正文长度和权限。",
             "createPost sends an HTTP request to create a message; the server validates its length and permissions.",
             "A weather forecast predicts rain and wind tomorrow."]
    batch = request("batch", "/v1/embeddings", {"model": args.model, "input": texts})
    batch_vectors = vectors(batch, 3)
    repeat = request("repeat", "/v1/embeddings", {"model": args.model, "input": [texts[0]]})
    repeated = vectors(repeat, 1)[0]
    check(cosine(batch_vectors[0], repeated) > 0.9999, "single and batch embedding consistent")
    check(any(abs(a-b) > 1e-6 for a, b in zip(batch_vectors[0], batch_vectors[2])), "different texts produce different vectors")
    negative = request("missing-model", "/v1/embeddings", {"model": "codeatlas-probe-nonexistent-model", "input": [texts[0]]})
    check(negative["http_status"] >= 400, "missing model returns explicit error")
    summary = {"passed": True, "model": args.model, "endpoint": args.url + "/v1/embeddings",
               "dimensions": args.dimensions, "batch_ms": batch["elapsed_ms"], "repeat_ms": repeat["elapsed_ms"],
               "repeat_cosine": cosine(batch_vectors[0], repeated),
               "related_cross_language_cosine": cosine(batch_vectors[0], batch_vectors[1]),
               "unrelated_cosine": cosine(batch_vectors[0], batch_vectors[2]),
               "semantic_quality": "Only a smoke observation; not a relevance benchmark"}
    save(args.output_dir / "summary.json", summary)
    print(json.dumps(summary, ensure_ascii=False))


if __name__ == "__main__":
    main()
