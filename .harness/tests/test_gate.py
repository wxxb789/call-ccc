#!/usr/bin/env python3
"""Subprocess regression tests for `.harness/gate.py` verdict, CLI, JSON, and hygiene rules."""

from __future__ import annotations

import json
import sys
import tempfile
import unittest
from pathlib import Path

from gate_test_helpers import GATE, GateTree, load_shipped_gate


class GateCase(GateTree, unittest.TestCase):
    """Subprocess cases: the shipped gate runs for real against a throw-away tree."""

    def test_required_step_that_skips_fails_the_gate(self) -> None:
        self.write(".harness/gate-required.txt", "parity\n")
        proc = self.gate()
        self.assertEqual(proc.returncode, 1, proc.stdout + proc.stderr)
        self.assertIn("GATE: FAIL", proc.stdout)
        self.assertIn("parity", proc.stdout)
        self.assertNotIn("GATE: PASS", proc.stdout)

    def test_required_go_step_without_sources_fails_the_gate(self) -> None:
        self.write(".harness/gate-required.txt", "gofmt\n")
        proc = self.gate()
        self.assertEqual(proc.returncode, 1, proc.stdout + proc.stderr)
        self.assertIn("REQUIRED but was SKIP", proc.stdout)

    def test_required_secrets_step_when_gitleaks_is_absent_fails(self) -> None:
        self.write(".harness/gate-required.txt", "secrets\n")
        proc = self.gate()
        self.assertEqual(proc.returncode, 1, proc.stdout + proc.stderr)
        self.assertIn("REQUIRED but was SKIP", proc.stdout)
        self.assertNotIn("GATE: PASS", proc.stdout)

    def test_unknown_required_step_name_fails_the_gate(self) -> None:
        self.write(".harness/gate-required.txt", "paritty\n")
        proc = self.gate()
        self.assertEqual(proc.returncode, 1, proc.stdout + proc.stderr)
        self.assertIn("unknown step", proc.stdout)

    def test_unrequired_steps_that_cannot_run_are_disclosed_not_failed(self) -> None:
        """Every non-PASS status (SKIP/BOUNDARY) is named in the partial verdict line."""
        proc = self.gate()
        self.assertEqual(proc.returncode, 0, proc.stdout + proc.stderr)
        for step, status in (
            ("gofmt", "SKIP"),
            ("build", "SKIP"),
            ("vet", "SKIP"),
            ("test", "SKIP"),
            ("portability", "SKIP"),
            ("selftest", "SKIP"),
            ("parity", "SKIP"),
            ("oraclelock", "SKIP"),
            ("citations", "SKIP"),
            ("secrets", "SKIP"),
            ("hygiene", "PASS"),
            ("loc", "SKIP"),
            ("eol", "PASS"),
            ("ruff", "SKIP"),
        ):
            self.assertEqual(self.step_line(proc.stdout, step)[0], status, proc.stdout)
        self.assertEqual(
            self.partial_steps(proc.stdout),
            ["gofmt", "build", "vet", "test", "portability", "selftest", "parity", "oraclelock",
             "citations", "secrets", "loc", "ruff"],
            proc.stdout,
        )

    def test_every_step_runs_once_in_the_documented_order(self) -> None:
        proc = self.gate()
        self.assertEqual(proc.returncode, 0, proc.stdout + proc.stderr)
        names = [row[1] for row in self.step_rows(proc.stdout)]
        self.assertEqual(
            names,
            ["gofmt", "build", "vet", "test", "portability", "selftest", "parity", "oraclelock",
             "citations", "secrets", "hygiene", "loc", "eol", "ruff"],
            proc.stdout,
        )
        gate = load_shipped_gate()
        self.assertEqual(list(gate.KNOWN_STEPS), names, proc.stdout)
        self.assertIn("Timing (slowest first):", proc.stdout)

    def test_comments_and_blank_lines_are_ignored(self) -> None:
        self.write(".harness/gate-required.txt", "# nothing is required yet\n\n")
        proc = self.gate()
        self.assertEqual(proc.returncode, 0, proc.stdout + proc.stderr)

    def test_selftest_step_runs_the_trees_own_tests(self) -> None:
        self.write_sample_test()
        proc = self.gate()
        status, detail = self.step_line(proc.stdout, "selftest")
        self.assertEqual(status, "PASS", proc.stdout + proc.stderr)
        self.assertIn("Ran 1 test", detail)
        self.assertEqual(proc.returncode, 0, proc.stdout + proc.stderr)

    def test_selftest_step_fails_on_a_failing_test(self) -> None:
        self.write_sample_test(passes=False)
        proc = self.gate()
        status, _ = self.step_line(proc.stdout, "selftest")
        self.assertEqual(status, "FAIL", proc.stdout + proc.stderr)
        self.assertEqual(proc.returncode, 1, proc.stdout + proc.stderr)

    def test_the_selftest_failure_names_every_failing_test(self) -> None:
        self.write(
            ".harness/tests/test_sample_failures.py",
            "import unittest\n\n\n"
            "class T(unittest.TestCase):\n"
            "    def test_failure(self):\n        self.assertTrue(False)\n\n"
            "    def test_error(self):\n        raise RuntimeError('sample error')\n",
        )
        proc = self.gate()
        status, detail = self.step_line(proc.stdout, "selftest")
        self.assertEqual(status, "FAIL", proc.stdout + proc.stderr)
        self.assertIn(".harness/tests -> rc=1", detail)
        self.assertIn("2 failing test(s):", proc.stdout)
        self.assertIn("FAIL: test_failure (test_sample_failures.T.test_failure)", proc.stdout)
        self.assertIn("ERROR: test_error (test_sample_failures.T.test_error)", proc.stdout)
        self.assertIn("Ran 2 tests", proc.stdout)
        self.assertEqual(proc.returncode, 1, proc.stdout + proc.stderr)

    def test_a_record_line_printed_by_a_case_is_not_a_failing_test(self) -> None:
        self.write(
            ".harness/tests/test_record_printer.py",
            "import unittest\n\n\n"
            "class T(unittest.TestCase):\n"
            "    def test_prints_a_record(self):\n"
            "        print('FAIL: opencode session export — timed out after 300s')\n"
            "\n"
            "    def test_failure(self):\n"
            "        self.assertTrue(False)\n",
        )
        proc = self.gate()
        status, _ = self.step_line(proc.stdout, "selftest")
        self.assertEqual(status, "FAIL", proc.stdout + proc.stderr)
        self.assertIn("FAIL: opencode session export — timed out after 300s", proc.stdout)
        self.assertIn(
            "\n1 failing test(s):\nFAIL: test_failure (test_record_printer.T.test_failure)\n",
            proc.stdout,
        )

    def test_parity_hook_that_fails_fails_the_gate(self) -> None:
        self.write(".harness/upstream-parity.py", "import sys\n\nsys.exit(1)\n")
        proc = self.gate()
        self.assertEqual(proc.returncode, 1, proc.stdout + proc.stderr)
        self.assertIn("upstream-parity.py -> rc=1", proc.stdout)
        self.assertNotIn("GATE: PASS", proc.stdout)

    def test_oraclelock_hook_that_fails_fails_the_gate(self) -> None:
        self.write(".harness/oracle-lock.py", "import sys\n\nprint('oracle-lock: FAIL — stubbed')\nsys.exit(1)\n")
        proc = self.gate()
        self.assertEqual(proc.returncode, 1, proc.stdout + proc.stderr)
        self.assertIn("oracle-lock.py -> rc=1", proc.stdout)
        self.assertNotIn("GATE: PASS", proc.stdout)

    def test_portability_that_could_not_run_is_a_disclosed_skip(self) -> None:
        self.write(
            ".harness/portability.py",
            "import sys\n"
            "print('portability: INCOMPLETE — no scratch root outside this tree')\n"
            "print('  not checked: the pin checkout')\n"
            "sys.exit(2)\n",
        )
        proc = self.gate()
        status, detail = self.step_line(proc.stdout, "portability")
        self.assertEqual(status, "SKIP", proc.stdout + proc.stderr)
        self.assertIn("portability: INCOMPLETE — no scratch root outside this tree", detail)
        self.assertIn("not checked: the pin checkout", detail)
        self.assertIn("portability", self.partial_steps(proc.stdout), proc.stdout)

    def test_portability_hook_that_fails_fails_the_gate(self) -> None:
        self.write(".harness/portability.py", "import sys\n\nsys.exit(1)\n")
        proc = self.gate()
        status, _ = self.step_line(proc.stdout, "portability")
        self.assertEqual(status, "FAIL", proc.stdout + proc.stderr)
        self.assertEqual(proc.returncode, 1, proc.stdout + proc.stderr)
        self.assertNotIn("GATE: PASS", proc.stdout)

    def test_missing_gofmt_fails_the_gate(self) -> None:
        proc = self.gate(env={"PATH": str(self.no_go_tools())})
        status, detail = self.step_line(proc.stdout, "gofmt")
        self.assertEqual(status, "FAIL", proc.stdout + proc.stderr)
        self.assertIn("gofmt not found (Go toolchain is required)", detail)
        self.assertEqual(proc.returncode, 1, proc.stdout + proc.stderr)
        self.assertNotIn("GATE: PASS", proc.stdout)

    def test_missing_go_fails_the_gate(self) -> None:
        self.write("go.mod", "module example.com/throwaway\n\ngo 1.27\n")
        self.write("main.go", "package main\n")
        proc = self.gate(env={"PATH": str(self.no_go_tools())})
        for step in ("build", "vet", "test"):
            status, detail = self.step_line(proc.stdout, step)
            self.assertEqual(status, "FAIL", proc.stdout + proc.stderr)
            self.assertIn("go not found on PATH", detail)
        self.assertEqual(proc.returncode, 1, proc.stdout + proc.stderr)
        self.assertNotIn("GATE: PASS", proc.stdout)

    def test_cli_unknown_flag_exits_2_on_stderr(self) -> None:
        proc = self.gate(args=["--bogus-flag"])
        self.assertEqual(proc.returncode, 2, proc.stdout + proc.stderr)
        self.assertIn("unknown argument", proc.stderr)
        self.assertEqual(proc.stdout, "")

    def test_cli_unknown_group_exits_2_on_stderr(self) -> None:
        proc = self.gate(args=["--group", "does-not-exist"])
        self.assertEqual(proc.returncode, 2, proc.stdout + proc.stderr)
        self.assertIn("unknown group", proc.stderr)
        self.assertEqual(proc.stdout, "")

    def test_cli_list_prints_steps_and_groups(self) -> None:
        proc = self.gate(args=["--list"])
        self.assertEqual(proc.returncode, 0, proc.stdout + proc.stderr)
        self.assertIn("Steps:", proc.stdout)
        self.assertIn("hygiene", proc.stdout)
        self.assertIn("Groups:", proc.stdout)

    def test_cli_json_emits_schema_v1_and_group_subset(self) -> None:
        proc = self.gate(args=["--group", "hygiene", "--json"])
        self.assertEqual(proc.returncode, 0, proc.stdout + proc.stderr)
        payload = json.loads(proc.stdout)
        self.assertEqual(payload["schema_version"], 1)
        self.assertTrue(payload["ok"])
        self.assertEqual([c["id"] for c in payload["checks"]], ["hygiene"])
        self.assertEqual(payload["checks"][0]["status"], "PASS")
        self.assertIsInstance(payload["checks"][0]["ms"], int)

    def test_cli_runs_from_temp_directory(self) -> None:
        with tempfile.TemporaryDirectory(prefix="gate-cwd-") as td:
            proc = self.gate(args=["--group", "hygiene", "--json"], cwd=Path(td))
        self.assertEqual(proc.returncode, 0, proc.stdout + proc.stderr)
        payload = json.loads(proc.stdout)
        self.assertTrue(payload["ok"])

    def test_gate_prints_unicode_output_under_cp1252_stdio(self) -> None:
        self.write(
            ".harness/portability.py",
            "import sys\n"
            "print('portability: INCOMPLETE — non-ascii \\u2014 \\ufffd')\n"
            "sys.exit(2)\n",
        )
        proc = self.gate(
            env={"PYTHONIOENCODING": "cp1252", "PYTHONUTF8": "0"},
            args=["--group", "portability"],
        )
        self.assertEqual(proc.returncode, 0, proc.stdout + proc.stderr)
        self.assertEqual(self.step_line(proc.stdout, "portability")[0], "SKIP")

    def test_secrets_fails_closed_when_gitleaks_toml_missing(self) -> None:
        (self.root / ".gitleaks.toml").unlink()
        proc = self.gate(args=["--group", "secrets"])
        self.assertEqual(proc.returncode, 1, proc.stdout + proc.stderr)
        status, detail = self.step_line(proc.stdout, "secrets")
        self.assertEqual(status, "FAIL", proc.stdout)
        self.assertIn(".gitleaks.toml", detail)

    def test_secrets_fails_under_ci_true_when_gitleaks_absent(self) -> None:
        proc = self.gate(env={"CI": "true"}, args=["--group", "secrets"])
        self.assertEqual(proc.returncode, 1, proc.stdout + proc.stderr)
        status, detail = self.step_line(proc.stdout, "secrets")
        self.assertEqual(status, "FAIL", proc.stdout)
        self.assertIn("CI=true", detail)

    def test_hygiene_rejects_corporate_mirror_and_sha1_lockfile(self) -> None:
        self.write("notes.txt", "mirror https://pkgs.visualstudio.com/org/_packaging/feed\n")
        self.write("package-lock.json", '{"integrity": "sha1-dGVzdA=="}\n')
        proc = self.gate(args=["--group", "hygiene"])
        self.assertEqual(proc.returncode, 1, proc.stdout + proc.stderr)
        status, _ = self.step_line(proc.stdout, "hygiene")
        self.assertEqual(status, "FAIL", proc.stdout)
        self.assertIn("pkgs.visualstudio.com", proc.stdout)
        self.assertIn("sha1-dGVzdA==", proc.stdout)

    def test_hygiene_rejects_microsoft_io_artifacts_azure_and_private_lockfile_registry(self) -> None:
        self.write("a.txt", "feed https://foo.microsoft.io/pkg\n")
        self.write("b.txt", "feed https://org.artifacts.dev.azure.com/pkg\n")
        self.write("c.txt", "feed https://internal.ms-feed.example/pkg\n")
        self.write(
            "uv.lock",
            '[[package]]\nname = "demo"\nsource = { registry = "https://private.corp.example/simple" }\n',
        )
        self.write(
            "package-lock.json",
            '{"resolved": "https://npm.internal.example/pkg/-/pkg-1.0.0.tgz"}\n',
        )
        proc = self.gate(args=["--group", "hygiene"])
        self.assertEqual(proc.returncode, 1, proc.stdout + proc.stderr)
        status, _ = self.step_line(proc.stdout, "hygiene")
        self.assertEqual(status, "FAIL", proc.stdout)
        self.assertIn("microsoft.io", proc.stdout)
        self.assertIn("artifacts.dev.azure.com", proc.stdout)
        self.assertIn("ms-feed", proc.stdout)
        self.assertIn("non-public registry", proc.stdout)
        self.assertIn("non-public npm registry", proc.stdout)


if __name__ == "__main__":
    unittest.main()
