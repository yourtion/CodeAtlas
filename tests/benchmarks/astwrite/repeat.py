#!/usr/bin/env python3
"""Exchange original/fixed order on independent NEW disposable databases."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import subprocess


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--original", type=Path, required=True)
    parser.add_argument("--fixed", type=Path, required=True)
    parser.add_argument("--input", type=Path, required=True)
    parser.add_argument("--output-dir", type=Path, required=True)
    parser.add_argument("--container", required=True)
    parser.add_argument("--db-prefix", required=True)
    parser.add_argument("--nodes", type=int, default=16000)
    args = parser.parse_args()
    if not args.container.startswith("codeatlas-wp1-") or not args.db_prefix.startswith("codeatlas_wp1_"):
        parser.error("requires dedicated WP1 container/database names")
    args.output_dir.mkdir(parents=True, exist_ok=False)
    results = []
    for i, variant in enumerate(["fixed", "original", "original", "fixed"], 1):
        database = f"{args.db_prefix}_{i}"
        subprocess.run(["docker", "exec", args.container, "createdb", "-U", os.environ["DB_USER"], database], check=True)
        binary = getattr(args, variant).resolve()
        command = [str(binary), "--input", str(args.input), "--nodes", str(args.nodes), "--timeout", "45s"]
        run = subprocess.run(command, env=dict(os.environ, DB_NAME=database), capture_output=True, text=True, timeout=60)
        (args.output_dir / f"{i}-{variant}.log").write_text(run.stdout + run.stderr)
        result = {"order": i, "variant": variant, "database": database, "initial_state": "new database",
                  "new_connection": True, "exit_code": run.returncode,
                  "binary_sha256": hashlib.sha256(binary.read_bytes()).hexdigest(),
                  "input_sha256": hashlib.sha256(args.input.read_bytes()).hexdigest(),
                  "result": json.loads(run.stdout.splitlines()[-1])}
        results.append(result)
        (args.output_dir / "results.json").write_text(json.dumps(results, indent=2) + "\n")
        print(json.dumps(result), flush=True)
        if run.returncode:
            raise SystemExit(run.returncode)


if __name__ == "__main__":
    main()
