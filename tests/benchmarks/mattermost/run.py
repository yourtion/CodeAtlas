#!/usr/bin/env python3
"""Reproducible exploratory baseline. Never implements a replacement retriever.

Public upstream code stays in --work-dir, outside this repository. Ground-truth
anchors are used only by the audit/scorer, never sent to CodeAtlas.
"""
import argparse
import collections
import concurrent.futures
import hashlib
import json
from pathlib import Path
import subprocess
import time
import urllib.error
import urllib.request

HERE = Path(__file__).resolve().parent


def read_json(path):
    return json.loads(path.read_text())


def write_json(path, data):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(data, ensure_ascii=False, indent=2) + "\n")


def http_json(url, body, timeout=180):
    # Loopback requests must not travel through an environment HTTP proxy.
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    req = urllib.request.Request(url, json.dumps(body).encode(),
                                 {"Content-Type": "application/json"})
    start = time.monotonic()
    try:
        with opener.open(req, timeout=timeout) as response:
            status, raw = response.status, response.read()
    except urllib.error.HTTPError as exc:
        status, raw = exc.code, exc.read()
    except (urllib.error.URLError, TimeoutError) as exc:
        return {"http_status": None, "transport_error": str(exc),
                "elapsed_ms": round((time.monotonic() - start) * 1000)}
    try:
        payload = json.loads(raw)
    except json.JSONDecodeError:
        payload = {"raw": raw.decode(errors="replace")}
    return {"http_status": status, "body": payload,
            "elapsed_ms": round((time.monotonic() - start) * 1000)}


def prepare(args, manifest):
    jobs = [(repo, path) for repo in manifest["repositories"] for path in repo["files"]]

    def fetch(job):
        repo, path = job
        remote = repo["url"].removeprefix("https://github.com/")
        url = f'https://raw.githubusercontent.com/{remote}/{repo["commit"]}/{path}'
        dest = args.work_dir / "sources" / repo["name"] / path
        dest.parent.mkdir(parents=True, exist_ok=True)
        # curl honors the host's configured network proxy; no credentials used.
        subprocess.run(["curl", "-fLsS", "--retry", "2", "--max-time", "60",
                        url, "-o", str(dest)], check=True)
        content = dest.read_bytes()
        return {"repo": repo["name"], "path": path, "url": url,
                "sha256": hashlib.sha256(content).hexdigest(), "bytes": len(content)}

    receipts = []
    errors = []
    with concurrent.futures.ThreadPoolExecutor(max_workers=4) as pool:
        futures = {pool.submit(fetch, job): job for job in jobs}
        for future in concurrent.futures.as_completed(futures):
            repo, path = futures[future]
            try:
                receipts.append(future.result())
            except Exception as exc:
                errors.append({"repo": repo["name"], "path": path, "error": str(exc)})
    write_json(args.work_dir / "download-receipt.json",
               {"files": sorted(receipts, key=lambda x: (x["repo"], x["path"])), "errors": errors})
    print(json.dumps({"downloaded": len(receipts), "errors": errors}))
    if errors:
        raise SystemExit(1)


def parse(args, manifest):
    for repo in manifest["repositories"]:
        output = args.work_dir / "parsed" / f'{repo["name"]}.json'
        output.parent.mkdir(parents=True, exist_ok=True)
        start = time.monotonic()
        with (output.with_suffix(".log")).open("w") as log:
            result = subprocess.run([str(args.cli), "parse", "--path",
                                     str(args.work_dir / "sources" / repo["name"]),
                                     "--workers", "2", "--output", str(output)],
                                    stdout=log, stderr=subprocess.STDOUT)
        print(json.dumps({"repo": repo["name"], "exit_code": result.returncode,
                          "elapsed_seconds": round(time.monotonic() - start, 3)}))
        if result.returncode:
            raise SystemExit(result.returncode)


def index(args, manifest):
    failed = False
    for repo in manifest["repositories"]:
        parsed = read_json(args.work_dir / "parsed" / f'{repo["name"]}.json')
        omitted_nodes = 0
        if args.omit_ast:
            for file in parsed["files"]:
                omitted_nodes += len(file["nodes"])
                file["nodes"] = []
        body = {"repo_id": repo["repo_id"], "repo_name": repo["name"],
                "repo_url": repo["url"], "commit_hash": repo["commit"],
                "parse_output": parsed,
                "options": {"skip_vectors": not args.with_vectors, "batch_size": 100, "worker_count": 2}}
        # Large AST payloads use curl's streaming upload. A single Python
        # sendall hit ENOBUFS on the baseline macOS host; this changes transport
        # only, not parse output, validation or the production index endpoint.
        request_path = args.work_dir / "index" / f'{repo["name"]}-request.json'
        request_path.parent.mkdir(parents=True, exist_ok=True)
        request_path.write_text(json.dumps(body, ensure_ascii=False))
        response_path = request_path.with_name(f'{repo["name"]}-response.json')
        start = time.monotonic()
        uploaded = subprocess.run([
            "curl", "--noproxy", "*", "-sS", "--max-time", str(args.request_timeout),
            "-H", "Content-Type: application/json", "--data-binary", "@" + str(request_path),
            "-o", str(response_path), "-w", "%{http_code}", args.api_url + "/api/v1/index"
        ], capture_output=True, text=True)
        curl_status = int(uploaded.stdout) if uploaded.stdout.isdigit() else None
        result = {"http_status": curl_status if uploaded.returncode == 0 and curl_status is not None and curl_status >= 200 else None,
                  "curl_http_code": curl_status,
                  "elapsed_ms": round((time.monotonic() - start) * 1000),
                  "transport_exit_code": uploaded.returncode,
                  "input_transform": {"omitted_ast_nodes": omitted_nodes,
                                      "symbols_relationships_text_changed": False}}
        if uploaded.returncode:
            result["transport_error"] = uploaded.stderr
        if response_path.exists():
            result["body"] = read_json(response_path)
        write_json(args.work_dir / "index" / f'{repo["name"]}.json', result)
        print(json.dumps({"repo": repo["name"], **result}, ensure_ascii=False), flush=True)
        failed = failed or result["http_status"] != 200 or result.get("body", {}).get("status") != "success"
    if failed:
        raise SystemExit(1)


def normalized_path(path, work_dir, repo):
    prefix = str(work_dir / "sources" / repo) + "/"
    return path[len(prefix):] if path.startswith(prefix) else path


def parsed_catalog(args, manifest):
    catalog = {}
    for repo in manifest["repositories"]:
        parsed = read_json(args.work_dir / "parsed" / f'{repo["name"]}.json')
        for file in parsed["files"]:
            catalog[(repo["name"], normalized_path(file["path"], args.work_dir, repo["name"]))] = file
    return catalog


def symbol_content(symbol):
    # Diagnostic only: matches the unmodified default SymbolChunker fields.
    return "\n".join(symbol.get(key, "") for key in
                     ("signature", "docstring", "semantic_summary") if symbol.get(key))


def audit(args, manifest):
    catalog = parsed_catalog(args, manifest)
    questions = read_json(args.questions)["questions"]
    rows = []
    for q in questions:
        evidence = []
        for item in q["required_evidence"]:
            source = (args.work_dir / "sources" / item["repo"] / item["path"]).read_text()
            anchor = item["anchor"]
            pos = source.find(anchor)
            line = source[:pos].count("\n") + 1 if pos >= 0 else None
            file = catalog.get((item["repo"], item["path"]))
            symbols = file.get("symbols", []) if file else []
            containing = [s for s in symbols if line is not None and
                          s["span"]["start_line"] <= line <= s["span"]["end_line"]]
            evidence.append({**item, "anchor_exists_in_source": pos >= 0,
                             "anchor_line": line, "file_parsed": file is not None,
                             "containing_symbols": [s["name"] for s in containing],
                             "anchor_in_default_chunk": any(anchor in symbol_content(s) for s in symbols)})
        rows.append({"id": q["id"], "category": q["category"], "evidence": evidence})
    write_json(args.work_dir / "source-audit.json", rows)
    missing = [(r["id"], e["path"], e["anchor"]) for r in rows for e in r["evidence"]
               if not e["anchor_exists_in_source"]]
    print(json.dumps({"questions": len(rows), "missing_anchors": missing}, ensure_ascii=False))
    if missing:
        raise SystemExit(1)


def score_response(args, q, response):
    body = response.get("body", {})
    blocks = body.get("blocks") or []
    observations = []
    for expected in q["required_evidence"]:
        def matches(symbol):
            return (args.symbol_repos.get(symbol.get("symbol_id")) == expected["repo"] and
                    normalized_path(symbol.get("file_path", ""), args.work_dir, expected["repo"]) == expected["path"])
        matching = [b for b in blocks if matches(b.get("symbol", {}))]
        neighbor_match = any(matches(s)
                             for b in blocks for side in ("callers", "callees")
                             for s in (b.get(side) or []))
        neighbors = [s for b in blocks for side in ("callers", "callees")
                     for s in (b.get(side) or []) if matches(s)]
        # File presence is a weak proxy, never scored as a complete answer.
        anchor_hit = any(expected["anchor"] in "\n".join([
            b.get("source", ""), b.get("symbol", {}).get("signature", ""),
            b.get("symbol", {}).get("docstring", "")]) for b in matching)
        neighbor_anchor_hit = any(expected["anchor"] in "\n".join([
            s.get("signature", ""), s.get("docstring", "")]) for s in neighbors)
        observations.append({"repo": expected["repo"], "path": expected["path"],
                             "anchor": expected["anchor"], "expected_symbol": expected.get("symbol"),
                             "primary_file_hit": bool(matching),
                             "neighbor_file_hit": neighbor_match,
                             "primary_symbol_hit": any(b.get("symbol", {}).get("name") == expected["symbol"] for b in matching) if expected.get("symbol") else None,
                             "primary_anchor_hit": anchor_hit,
                             "neighbor_anchor_hit": neighbor_anchor_hit,
                             "any_anchor_hit": anchor_hit or neighbor_anchor_hit})
    return {"blocks": len(blocks), "truncated": body.get("truncated"),
            "response_bytes": len(json.dumps(body, ensure_ascii=False).encode()),
            "expected_files": observations,
            "answer_correctness": "not_scored",
            "reason": "File/anchor coverage is diagnostic; no LLM answer or verified path scoring"}


def query(args, manifest):
    repo_ids = {r["name"]: r["repo_id"] for r in manifest["repositories"]}
    # The current response omits repo_id. For diagnostics only, identify a
    # returned symbol by the frozen parser output; never infer repo from name.
    args.symbol_repos = {s["symbol_id"]: repo
                         for (repo, path), f in parsed_catalog(args, manifest).items()
                         for s in f.get("symbols", [])}
    results = []
    for q in read_json(args.questions)["questions"]:
        request = {"query": q["diagnostic_query"] if args.diagnostic_query else q["query"],
                   "repo_ids": [repo_ids[r] for r in q["repo_scope"]],
                   "mode": args.mode, "limit": 10, "include_source": True,
                   "expand_callers": True, "expand_callees": True}
        response = http_json(args.api_url + "/api/v1/qa", request, args.request_timeout)
        results.append({"id": q["id"], "category": q["category"], "phase": args.phase,
                        "api_url": args.api_url,
                        "request": request, "response": response,
                        "diagnostics": score_response(args, q, response)})
        print(q["id"], response["http_status"], results[-1]["diagnostics"]["blocks"], flush=True)
    write_json(args.work_dir / "queries" / f'{args.phase}.json', results)


def diagnostic_sql(args, manifest):
    # This is an explicit intervention after saving as-is results. No generated
    # embeddings, no ground-truth answers, and no new source chunks are injected.
    lines = ["BEGIN;"]
    for file in parsed_catalog(args, manifest).values():
        for symbol in file.get("symbols", []):
            content = symbol_content(symbol)
            if not content:
                continue
            quote = lambda value: "'" + str(value).replace("'", "''") + "'"
            lines.append("INSERT INTO vectors(entity_id,entity_type,embedding,content,model,chunk_index) VALUES ("
                         + quote(symbol["symbol_id"]) + ",'symbol',NULL," + quote(content)
                         + ",'diagnostic-keyword-no-embedding',0) ON CONFLICT DO NOTHING;")
    lines.append("COMMIT;")
    path = args.work_dir / "diagnostic-keyword-seed.sql"
    path.write_text("\n".join(lines) + "\n")
    print(path)


def summarize(args, manifest):
    audit_rows = read_json(args.work_dir / "source-audit.json")
    evidence = [e for q in audit_rows for e in q["evidence"]]
    phases = {}
    question_results = {q["id"]: {"category": q["category"],
                        "necessary_anchor_occurrences": len(q["evidence"]),
                        "anchors_in_default_chunks": sum(e["anchor_in_default_chunk"] for e in q["evidence"]),
                        "phases": {}} for q in audit_rows}
    for path in sorted((args.work_dir / "queries").glob("*.json")):
        rows = read_json(path)
        phases[path.stem] = {
            "questions": len(rows),
            "http_status_counts": dict(collections.Counter(str(r["response"]["http_status"]) for r in rows)),
            "questions_with_blocks": sum(r["diagnostics"]["blocks"] > 0 for r in rows),
            "necessary_anchor_occurrences": sum(len(r["diagnostics"]["expected_files"]) for r in rows),
            "primary_anchor_hits": sum(e["primary_anchor_hit"] for r in rows for e in r["diagnostics"]["expected_files"]),
            "primary_or_neighbor_anchor_hits": sum(e.get("any_anchor_hit", e["primary_anchor_hit"]) for r in rows for e in r["diagnostics"]["expected_files"]),
            "questions_with_all_necessary_anchors": sum(all(e.get("any_anchor_hit", e["primary_anchor_hit"]) for e in r["diagnostics"]["expected_files"]) for r in rows),
            "answer_accuracy": None,
        }
        for row in rows:
            observations = row["diagnostics"]["expected_files"]
            files = {(e["repo"], e["path"]) for e in observations}
            hits = {(e["repo"], e["path"]) for e in observations
                    if e["primary_file_hit"] or e["neighbor_file_hit"]}
            question_results[row["id"]]["phases"][path.stem] = {
                "http_status": row["response"]["http_status"],
                "blocks": row["diagnostics"]["blocks"],
                "required_unique_files": len(files),
                "required_unique_files_hit": len(hits),
                "necessary_anchors_hit": sum(e.get("any_anchor_hit", e["primary_anchor_hit"]) for e in observations),
                "primary_symbols_hit": sum(e.get("primary_symbol_hit") is True for e in observations),
            }
    parse_stats = {}
    for repo in manifest["repositories"]:
        parsed_path = args.work_dir / "parsed" / f'{repo["name"]}.json'
        parsed = read_json(parsed_path)
        parse_stats[repo["name"]] = {
            "input_files": len(repo["files"]), "parsed_files": len(parsed["files"]),
            "symbols": sum(len(f["symbols"]) for f in parsed["files"]),
            "ast_nodes": sum(len(f["nodes"]) for f in parsed["files"]),
            "relationships": len(parsed["relationships"]),
            "parse_output_bytes": parsed_path.stat().st_size,
            "input_bytes": sum((args.work_dir / "sources" / repo["name"] / p).stat().st_size for p in repo["files"]),
            "metadata": parsed["metadata"],
        }
    summary = {
        "codeatlas_commit": manifest["codeatlas_commit"],
        "caveats": ["Selected-file exploratory corpus, not whole-repository coverage or independent holdout",
                    "Consult run-notes for real embedding model, endpoint, ingestion status and any diagnostic interventions",
                    "If diagnostic-text phases are present, those use NULL embeddings; their source completeness cannot be scored as normal ingestion",
                    "File presence and nonempty responses are not answer correctness or verified path coverage"],
        "parse": parse_stats,
        "index_requests": {repo["name"]: read_json(args.work_dir / "index" / f'{repo["name"]}.json')
                           for repo in manifest["repositories"]
                           if (args.work_dir / "index" / f'{repo["name"]}.json').exists()},
        "necessary_evidence": {"occurrences": len(evidence),
                               "source_verified": sum(e["anchor_exists_in_source"] for e in evidence),
                               "in_parsed_files": sum(e["file_parsed"] for e in evidence),
                               "in_default_chunks": sum(e["anchor_in_default_chunk"] for e in evidence)},
        "phases": phases, "questions": question_results,
    }
    write_json(args.work_dir / "summary.json", summary)
    print(json.dumps({"evidence": summary["necessary_evidence"], "phases": phases}, ensure_ascii=False))


def main():
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("command", choices=["prepare", "parse", "index", "audit", "query", "diagnostic-sql", "summarize"])
    ap.add_argument("--work-dir", type=Path, required=True)
    ap.add_argument("--cli", type=Path)
    ap.add_argument("--api-url", default="http://127.0.0.1:18089")
    ap.add_argument("--questions", type=Path, default=HERE / "questions.json")
    ap.add_argument("--mode", choices=["keyword", "vector", "hybrid"], default="keyword")
    ap.add_argument("--phase", default="as-is-keyword")
    ap.add_argument("--diagnostic-query", action="store_true")
    ap.add_argument("--with-vectors", action="store_true", help="Index with the API's real configured embedder; default remains skip_vectors=true")
    ap.add_argument("--omit-ast", action="store_true", help="Explicit controlled experiment: omit AST nodes only from index request, preserving original parse output")
    ap.add_argument("--request-timeout", type=float, default=180, help="Per-request timeout in seconds, including synchronous indexing")
    args = ap.parse_args()
    args.work_dir = args.work_dir.resolve()
    args.work_dir.mkdir(parents=True, exist_ok=True)
    if args.command == "parse" and not args.cli:
        ap.error("parse requires --cli")
    manifest = read_json(HERE / "manifest.json")
    commands = {"prepare": prepare, "parse": parse, "index": index, "audit": audit,
                "query": query, "diagnostic-sql": diagnostic_sql, "summarize": summarize}
    commands[args.command](args, manifest)


if __name__ == "__main__":
    main()
