#!/usr/bin/env python3
"""WP1 full CLI/API regression in two NEW disposable databases; no input edits."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import subprocess
import time
import urllib.request

from run import read_json, symbol_content, write_json

HERE = Path(__file__).resolve().parent


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--frozen-dir", type=Path, required=True)
    parser.add_argument("--output-dir", type=Path, required=True)
    parser.add_argument("--cli", type=Path, required=True)
    parser.add_argument("--api", type=Path, required=True)
    parser.add_argument("--container", required=True)
    parser.add_argument("--db-prefix", required=True)
    parser.add_argument("--db-port", type=int, required=True)
    parser.add_argument("--api-port", type=int, required=True)
    args = parser.parse_args()
    if not args.container.startswith("codeatlas-wp1-") or not args.db_prefix.startswith("codeatlas_wp1_"):
        parser.error("requires dedicated WP1 container/database names")
    args.output_dir.mkdir(parents=True, exist_ok=False)
    manifest = read_json(HERE / "manifest.json")
    inputs = []
    for source in read_json(args.frozen_dir / "download-receipt.json")["files"]:
        data = (args.frozen_dir / "sources" / source["repo"] / source["path"]).read_bytes()
        assert hashlib.sha256(data).hexdigest() == source["sha256"]
    for repo in manifest["repositories"]:
        path = args.frozen_dir / "parsed" / (repo["name"] + ".json")
        parsed = read_json(path)
        inputs.append({"repo": repo["name"], "sha256": hashlib.sha256(path.read_bytes()).hexdigest(),
                       "files_processed": len(parsed["files"]),
                       "symbols_created": sum(len(f["symbols"]) for f in parsed["files"]),
                       "nodes_created": sum(len(f["nodes"]) for f in parsed["files"]),
                       "edges_created": len(parsed["relationships"]),
                       "vectors_created": sum(bool(symbol_content(s)) for f in parsed["files"] for s in f["symbols"])})
    write_json(args.output_dir / "inputs.json", inputs)
    env = dict(os.environ, DB_HOST="127.0.0.1", DB_PORT=str(args.db_port), DB_USER="codeatlas",
               DB_SSLMODE="disable", API_HOST="127.0.0.1", API_PORT=str(args.api_port), ENABLE_AUTH="false",
               EMBEDDING_API_ENDPOINT="http://127.0.0.1:11434/v1/embeddings", EMBEDDING_API_KEY="",
               EMBEDDING_MODEL="qwen3-embedding:0.6b", EMBEDDING_DIMENSIONS="1024", EMBEDDING_BATCH_SIZE="50",
               EMBEDDING_TIMEOUT="120s", EMBEDDING_MAX_RETRIES="0")
    if not env.get("DB_PASSWORD"):
        parser.error("set the dedicated database DB_PASSWORD in the environment")
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    summary = []
    write_json(args.output_dir / "code-state.json", {
        "head": subprocess.check_output(["git", "rev-parse", "HEAD"], text=True).strip(),
        "diff": subprocess.check_output(["git", "diff"], text=True),
        "api_sha256": hashlib.sha256(args.api.read_bytes()).hexdigest(),
        "cli_sha256": hashlib.sha256(args.cli.read_bytes()).hexdigest(),
        "request_timeout_seconds": 900, "database_initial_state": "new database in existing dedicated instance"})
    for label, repositories in [("new-a", manifest["repositories"]), ("new-b", list(reversed(manifest["repositories"])) )]:
        directory = args.output_dir / label
        (directory / "parsed").mkdir(parents=True)
        for repo in manifest["repositories"]:
            os.link(args.frozen_dir / "parsed" / (repo["name"] + ".json"), directory / "parsed" / (repo["name"] + ".json"))
        database = args.db_prefix + "_" + label.replace("-", "_")
        subprocess.run(["docker", "exec", args.container, "createdb", "-U", "codeatlas", database], check=True)
        env["DB_NAME"] = database
        with (directory / "api.log").open("w") as log:
            api = subprocess.Popen([str(args.api)], env=env, stdout=log, stderr=subprocess.STDOUT)
            try:
                deadline = time.monotonic() + 30
                while True:
                    try:
                        with opener.open(f"http://127.0.0.1:{args.api_port}/health", timeout=2) as response:
                            assert response.status == 200
                        break
                    except Exception:
                        if time.monotonic() > deadline or api.poll() is not None:
                            raise RuntimeError("dedicated API did not become ready")
                        time.sleep(0.2)
                for repo in repositories:
                    command = [str(args.cli), "index", "--input", str(directory / "parsed" / (repo["name"] + ".json")),
                               "--repo-id", repo["repo_id"], "--name", repo["name"], "--url", repo["url"],
                               "--commit", repo["commit"], "--api-url", f"http://127.0.0.1:{args.api_port}",
                               "--workers", "2", "--batch-size", "100", "--timeout", "900s"]
                    start = time.monotonic()
                    run = subprocess.run(command, capture_output=True, text=True, timeout=920)
                    (directory / (repo["name"] + "-cli.log")).write_text(run.stdout + run.stderr)
                    fields = dict(line.split(": ", 1) for line in run.stdout.splitlines() if ": " in line)
                    result = {"database": database, "repo": repo["name"], "exit_code": run.returncode,
                              "elapsed_seconds": round(time.monotonic() - start, 3), "receipt": fields}
                    write_json(directory / (repo["name"] + "-cli.json"), result)
                    print(json.dumps({"phase": label, **result}), flush=True)
                    assert run.returncode == 0 and fields.get("Status") == "success", result
                    expected = next(item for item in inputs if item["repo"] == repo["name"])
                    for field, display in [("files_processed", "Files processed"), ("symbols_created", "Symbols created"),
                                           ("nodes_created", "AST nodes created"), ("edges_created", "Edges created"),
                                           ("vectors_created", "Vectors created")]:
                        assert int(fields[display]) == expected[field], (field, fields, expected)
                    summary.append({"phase": label, **result})
                verify_database(args, directory, database)
                if label == "new-a":
                    # The unchanged-content reindex also preserves raw HTTP receipts.
                    command = ["python3", str(HERE / "run.py"), "index", "--work-dir", str(directory),
                               "--api-url", f"http://127.0.0.1:{args.api_port}", "--with-vectors", "--request-timeout", "900"]
                    with (directory / "reindex.log").open("w") as output:
                        subprocess.run(command, stdout=output, stderr=subprocess.STDOUT, check=True)
                    verify_database(args, directory, database, suffix="-after-reindex")
            finally:
                api.terminate()
                api.wait(timeout=15)
    write_json(args.output_dir / "summary.json", {"status": "success", "runs": summary})


def verify_database(args, directory, database, suffix=""):
    command = ["docker", "exec", "-i", args.container, "psql", "-v", "ON_ERROR_STOP=1", "-q", "-tA", "-U", "codeatlas", "-d", database]
    result = subprocess.run(command, input=(HERE / "database-evidence.sql").read_text(), capture_output=True, text=True, check=True)
    evidence = json.loads(result.stdout)
    assert (evidence["files"], evidence["symbols"], evidence["ast_nodes"], evidence["edges"], evidence["vector_stats"]["rows"]) == (23, 2649, 418207, 10573, 2630), evidence.keys()
    archive_suffix = suffix or "-initial"
    write_json(directory / ("database-evidence" + archive_suffix + ".json"), evidence)
    write_json(directory / "database-evidence.json", evidence)
    with (directory / ("verify-vectors" + suffix + ".log")).open("w") as log:
        subprocess.run(["python3", str(HERE / "verify_vectors.py"), "--work-dir", str(directory)], stdout=log, stderr=subprocess.STDOUT, check=True)
    # Preserve each pass's independent verification receipts.
    target = directory / ("vector-verification" + (suffix or "-initial"))
    import shutil
    shutil.copytree(directory / "vector-verification", target)


if __name__ == "__main__":
    main()
