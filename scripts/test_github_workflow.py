#!/usr/bin/env python3
"""Check the GitHub checks, pinned inputs, and runner shell scripts."""

from pathlib import Path
import re
import subprocess
import unittest

import yaml

from verify_build_inputs import EXPECTED_GOLANGCI_LINT_SHA256, EXPECTED_GOLANGCI_LINT_VERSION


ROOT = Path(__file__).resolve().parents[1]
WORKFLOW = ROOT / ".github/workflows/ci.yml"
PAGES = ROOT / ".github/workflows/pages.yml"
ACTION_REF = re.compile(r"^actions/[\w./-]+@[a-f0-9]{40}$")
REQUIRED_JOBS = {"checks", "native", "scans"}
SHARED_SLOT_SETUP = ("./.github/actions/liboqs",)
PUSH = "github.event_name != 'schedule'"
WEEKLY = "github.event_name == 'schedule'"


def read_yaml(path):
    return yaml.load(path.read_text(), Loader=yaml.BaseLoader)


class GitHubWorkflowTest(unittest.TestCase):
    def setUp(self):
        self.workflow = read_yaml(WORKFLOW)
        self.jobs = self.workflow["jobs"]

    def test_github_only_runs_checks_and_builds(self):
        self.assertEqual(self.workflow["on"]["push"]["branches"], ["master"])
        self.assertEqual(self.workflow["on"]["push"]["paths-ignore"], ["plans/**", "**/*.md"])
        self.assertEqual(set(self.workflow["on"]), {"push", "workflow_dispatch", "schedule"})
        self.assertEqual(self.workflow["permissions"], {"contents": "read"})
        self.assertEqual(set(self.jobs), REQUIRED_JOBS)
        self.assertFalse(any((ROOT / ".gitea/workflows").glob("*.y*ml")))
        pages = read_yaml(PAGES)
        self.assertEqual(set(pages["on"]), {"push", "workflow_dispatch"})
        self.assertEqual(pages["on"]["push"]["branches"], ["master"])
        self.assertEqual(set(pages["jobs"]), {"build"})
        for workflow in (self.workflow, pages):
            self.assertEqual(workflow["permissions"], {"contents": "read"})
            self.assertNotIn("secrets.", str(workflow))
            for job in workflow["jobs"].values():
                self.assertEqual(job["runs-on"], "ubuntu-24.04")
                self.assertNotIn("permissions", job)
        for name in REQUIRED_JOBS:
            self.assertEqual(self.jobs[name]["concurrency"], {
                "group": "mesh-" + name + "-${{ github.event_name }}",
                "cancel-in-progress": "true",
            })

    def test_each_push_runs_the_go_tests_once(self):
        steps = self.jobs["checks"]["steps"]
        uses = [step.get("uses") for step in steps]
        for action in SHARED_SLOT_SETUP:
            self.assertEqual(uses.count(action), 1)
        tests = [step for step in steps if re.search(r"make test(\s|$)", step.get("run", ""))]
        for step in tests:
            self.assertIn("-timeout=30m", step["run"])
        per_push = [step for step in tests if step.get("if") == PUSH]
        self.assertEqual(len(per_push), 1)
        self.assertNotIn("-race", per_push[0]["run"])
        self.assertNotIn("-coverprofile", per_push[0]["run"])
        weekly = {step["name"]: step["run"] for step in tests if step.get("if") == WEEKLY}
        self.assertEqual(set(weekly), {"Test and report coverage", "Race test"})
        self.assertIn("GOFLAGS=-mod=mod go tool cover", weekly["Test and report coverage"])
        self.assertIn("-race", weekly["Race test"])
        self.assertEqual(len(tests), 3)
        self.assertIn("Lint", [step.get("name") for step in steps])
        runs = [step.get("run", "") for job in REQUIRED_JOBS for step in self.jobs[job]["steps"]]
        script_tests = re.findall(r"python3 -B (scripts/test_\w+\.py)", "\n".join(runs))
        self.assertEqual(len(script_tests), len(set(script_tests)))
        for job in REQUIRED_JOBS:
            job_steps = self.jobs[job]["steps"]
            setup_go = next(step for step in job_steps if "actions/setup-go@" in (step.get("uses") or ""))
            self.assertEqual(setup_go["with"]["go-version-file"], "go.mod")

    def test_embedded_and_standalone_server_use_the_same_go_module(self):
        steps = self.jobs["native"]["steps"]
        build = next(step for step in steps if step.get("uses") == "./.github/actions/liboqs")
        suite = next(step for step in steps if "make test-embedded" in step.get("run", ""))
        self.assertIn("test-integration", suite["run"])
        self.assertLess(steps.index(build), steps.index(suite))

    def test_scans_run_on_fresh_runners(self):
        steps = self.jobs["scans"]["steps"]
        for step in steps:
            self.assertIn(step.get("if"), (None, "always()"))
        runs = [step.get("run", "") for step in steps]
        self.assertEqual(sum("govulncheck -scan=package . ./internal/... ./native" in run for run in runs), 2)
        # gosec with -quiet writes no report when it finds nothing, and the upload requires one.
        scan = next(step for step in steps if step.get("name") == "Scan Go and check dependency licenses")
        self.assertIn("-fmt=sarif -out gosec.sarif", scan["run"])
        self.assertNotIn("-quiet", scan["run"])
        self.assertEqual(steps[-1]["with"]["path"], "gosec.sarif")

    def test_make_shim_forwards_every_target_ci_and_the_origin_run(self):
        shim = (ROOT / "makefile").read_text()
        forwarded = set(re.search(r"^build test run[^\n]*:", shim, re.MULTILINE).group(0).rstrip(":").split())
        runs = "\n".join(step.get("run", "") for job in self.jobs.values() for step in job["steps"])
        targets = set(re.findall(r"\bmake ((?:[a-z][\w-]*(?: |$))+)", runs, re.MULTILINE))
        wanted = {word for group in targets for word in group.split() if "=" not in word}
        wanted |= {"build"}
        self.assertLessEqual(wanted, forwarded | {"all"})

    def test_ci_keeps_only_the_binary_and_manifest_from_the_build(self):
        uploads = {}
        for job in ("checks", "native"):
            for step in self.jobs[job]["steps"]:
                if "actions/upload-artifact@" in (step.get("uses") or ""):
                    self.assertEqual(step["if"], PUSH)
                    uploads[step["with"]["name"]] = step["with"]["path"].split()
        self.assertEqual(uploads, {"mesh-go-release": ["mesh", "build/mesh.manifest.json"]})

    def test_pinned_actions_and_job_shell_syntax(self):
        step_groups = [(job["steps"], True) for job in self.jobs.values()]
        step_groups.extend((job["steps"], False) for job in read_yaml(PAGES)["jobs"].values())
        for action_file in (ROOT / ".github/actions").glob("*/action.yml"):
            step_groups.append((read_yaml(action_file)["runs"]["steps"], True))
        for steps, needs_submodules in step_groups:
            for step in steps:
                action = step.get("uses")
                if action and not action.startswith("./"):
                    self.assertRegex(action, ACTION_REF)
                if "actions/checkout@" in (action or ""):
                    self.assertEqual(step["with"]["persist-credentials"], "false")
                    if needs_submodules:
                        self.assertEqual(step["with"]["submodules"], "recursive")
                if "run" in step:
                    with self.subTest(step=step.get("name")):
                        bash = re.sub(r"\$\{\{.*?\}\}", "0" * 40, step["run"])
                        subprocess.run(["bash", "-n"], text=True, input=bash, check=True)
        source = WORKFLOW.read_text()
        for job_id in REQUIRED_JOBS:
            self.assertNotRegex(str(self.jobs[job_id]), r"\$\{\{\s*secrets\.")
        self.assertNotIn("ssh-keyscan", source)
        self.assertNotIn("~/.ssh", source)
        self.assertNotIn("/opt/mesh-src", source)

    def test_linter_pins_and_checksum_are_retained(self):
        step = next(item for item in self.jobs["checks"]["steps"] if item.get("name") == "Install golangci-lint")
        self.assertEqual(step["env"], {
            "GOLANGCI_LINT_VERSION": EXPECTED_GOLANGCI_LINT_VERSION,
            "GOLANGCI_LINT_SHA256": EXPECTED_GOLANGCI_LINT_SHA256,
        })
        self.assertIn("sha256sum --check --strict", step["run"])
        self.assertLess(step["run"].index("sha256sum"), step["run"].index("tar --extract"))


if __name__ == "__main__":
    unittest.main()
