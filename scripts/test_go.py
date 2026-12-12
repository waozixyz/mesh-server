#!/usr/bin/env python3
"""Run handwritten Go and generated Ziran tests in the server package."""

import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile


def run_tests(repo, arguments, env, generated=None):
    # Handwritten tests join the generated package only for this invocation.
    package = repo / "build/go"
    replacement = dict(generated or {})
    for test in sorted((repo / "tests/_go").glob("*_test.go")):
        replacement[str(package / test.name)] = str(test)
    packages = ["./build/go"]
    for directory in (repo / "native", *(repo / "testdata").iterdir()):
        if directory.is_dir() and any(directory.glob("*.go")):
            packages.append("./" + directory.relative_to(repo).as_posix())
    build = repo / "build"
    build.mkdir(exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="go-tests-", dir=build) as output:
        overlay = Path(output) / "overlay.json"
        overlay.write_text(json.dumps({"Replace": replacement}))
        subprocess.run(
            [env.get("GO", "go"), "test", "-overlay", str(overlay), *arguments, *sorted(packages)],
            cwd=repo, env={**env, "MESH_GO_TEST_OVERLAY": str(overlay),
                           "MESH_TEST_ROOT": str(repo)}, check=True,
        )


if __name__ == "__main__":
    run_tests(Path(__file__).resolve().parents[1], sys.argv[1:], os.environ)
