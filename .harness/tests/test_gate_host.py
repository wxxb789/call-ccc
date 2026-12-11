#!/usr/bin/env python3
"""Host-isolation self-check cases for `.harness/tests`."""

from __future__ import annotations

import os
import shutil
import subprocess
import sys
import unittest
from unittest import mock

from gate_test_helpers import (
    REPO_ROOT,
    SELFCHECK,
    GateTree,
    load_shipped_gate,
    tool_result,
    windows_like_which,
)


class HostCase(GateTree, unittest.TestCase):
    """Re-runs the full suite in an isolated empty-PATH child and under Windows-without-compiler."""

    GUARDED = (
        "test_suite_holds_in_a_child_whose_path_holds_no_tools",
        "test_suite_holds_when_the_host_answers_windows_without_a_compiler",
    )

    def nested_run(self, windows_without_compiler: bool = False) -> subprocess.CompletedProcess:
        """Run the full test suite in parallel in a child process with no host tools."""
        tools = self.root / "no-host-tools"
        tools.mkdir(parents=True, exist_ok=True)
        env = os.environ.copy()
        env["PATH"] = str(tools)
        env["PYTHONDONTWRITEBYTECODE"] = "1"
        env[SELFCHECK] = "1"
        env.pop("CALLCCC_GATE_ROOT", None)
        runner = REPO_ROOT / ".harness" / "tests" / "run_parallel.py"
        argv = [sys.executable, str(runner), "-v", "--no-descriptions"]
        if windows_without_compiler:
            argv.append("--windows-without-compiler")
        creationflags = getattr(subprocess, "CREATE_NO_WINDOW", 0) if os.name == "nt" else 0
        proc = subprocess.run(
            argv, cwd=str(REPO_ROOT), capture_output=True, text=True,
            encoding="utf-8", errors="replace", env=env, timeout=900,
            creationflags=creationflags,
        )
        if windows_without_compiler:
            with mock.patch("sys.platform", "win32"), \
                    mock.patch.object(shutil, "which", windows_like_which), \
                    mock.patch.dict(os.environ, {"PATH": str(tools)}):
                _, boundary = load_shipped_gate().go_env()
            marker = "windows-without-compiler" if boundary else "this host"
            proc = subprocess.CompletedProcess(
                proc.args, proc.returncode,
                f"nested run: host answer = {marker}\n" + (proc.stdout or ""),
                proc.stderr,
            )
        return proc

    def suite_size(self) -> int:
        loader = unittest.TestLoader()
        return loader.discover(str(REPO_ROOT / ".harness" / "tests"), pattern="test_*.py").countTestCases()

    def nested_statuses(self, text: str) -> dict[str, str]:
        statuses: dict[str, str] = {}
        for line in text.splitlines():
            name, sep, rest = line.partition(" (")
            if not sep or " ... " not in rest:
                continue
            qualifier, close, _ = rest.partition(")")
            if not close or "." not in qualifier:
                continue
            status = rest.rsplit(" ... ", 1)[1].split()
            if not status:
                continue
            statuses[qualifier.strip()] = status[0]
        return statuses

    def status_of(self, statuses: dict[str, str], case: str) -> str:
        matches = [key for key in statuses if key.rsplit(".", 1)[-1] == case]
        self.assertEqual(len(matches), 1, f"{case}: the child printed {sorted(statuses)}")
        return statuses[matches[0]]

    def nested_summary(self, proc: subprocess.CompletedProcess) -> str:
        text = (proc.stdout or "") + (proc.stderr or "")
        ran_lines = [line for line in text.splitlines() if line.startswith("Ran ")]
        ran = ran_lines[-1] if ran_lines else "no 'Ran N tests' line"
        verdict_lines = [line for line in text.splitlines() if line.startswith(("OK", "FAILED"))]
        verdict = verdict_lines[-1] if verdict_lines else "no verdict line"
        broken = []
        for line in text.splitlines():
            if not line.startswith(("FAIL: ", "ERROR: ")):
                continue
            name, sep, rest = line.partition(" (")
            qualifier, close, _ = rest.partition(")")
            if sep and close and "." in qualifier:
                broken.append(name.split(": ", 1)[1].strip())
        summary = f"nested run rc={proc.returncode}: {ran} | {verdict}"
        return summary + (f" | broken: {', '.join(broken)}" if broken else "")

    def assert_nested_green(self, proc: subprocess.CompletedProcess) -> dict[str, str]:
        text = (proc.stdout or "") + (proc.stderr or "")
        summary = self.nested_summary(proc)
        statuses = self.nested_statuses(text)
        self.assertEqual(proc.returncode, 0, summary)
        self.assertEqual(len(statuses), self.suite_size(), summary)
        ran = [line for line in text.splitlines() if line.startswith("Ran ")]
        self.assertTrue(ran, summary)
        self.assertEqual(ran[-1].split()[1], str(self.suite_size()), summary)
        return statuses

    def assert_only_expected_skips(self, statuses: dict[str, str], message: str) -> None:
        expected = sorted(self.GUARDED)
        self.assertEqual(
            sorted(key.rsplit(".", 1)[-1] for key, status in statuses.items() if status != "ok"),
            expected,
            message,
        )
        for name in expected:
            self.assertEqual(self.status_of(statuses, name), "skipped", f"{name}: {message}")

    def test_suite_holds_in_a_child_whose_path_holds_no_tools(self) -> None:
        if os.environ.get(SELFCHECK):
            self.skipTest(f"already a nested run ({SELFCHECK} is set)")
        proc = self.nested_run()
        statuses = self.assert_nested_green(proc)
        self.assert_only_expected_skips(statuses, self.nested_summary(proc))

    def test_suite_holds_when_the_host_answers_windows_without_a_compiler(self) -> None:
        if os.environ.get(SELFCHECK):
            self.skipTest(f"already a nested run ({SELFCHECK} is set)")
        proc = self.nested_run(windows_without_compiler=True)
        message = self.nested_summary(proc)
        self.assertIn("nested run: host answer = windows-without-compiler", proc.stdout, message)
        statuses = self.assert_nested_green(proc)
        for case in (
            "test_go_step_results_are_failures_when_the_tool_fails",
            "test_gate_targets_file_replaces_the_default_pattern",
        ):
            self.assertEqual(self.status_of(statuses, case), "ok", f"{case}: {message}")
        self.assert_only_expected_skips(statuses, message)

    def test_a_record_line_in_the_child_s_output_is_not_a_broken_case(self) -> None:
        record = ("FAIL: opencode session answers within its 300s bound — timed out after 300s: "
                  "opencode session export ses_installed000000000000000")
        case = "test_something_broke"
        previous = f"{case} (test_something.Case.{case})"
        proc = tool_result(
            ["python"], 1, record + "\n",
            f"{previous} ... FAIL\n"
            "======================================================================\n"
            f"FAIL: {previous}\n"
            "----------------------------------------------------------------------\n"
            "Traceback (most recent call last):\n"
            'AssertionError: False is not true\n'
            "\n----------------------------------------------------------------------\n"
            "Ran 1 test in 0.001s\n\nFAILED (failures=1)\n",
        )
        summary = self.nested_summary(proc)
        self.assertIn(f"broken: {case}", summary)
        self.assertNotIn("opencode session", summary)

    def broken_subtest_child(self) -> subprocess.CompletedProcess:
        suite = self.root / "subtest-suite"
        suite.mkdir()
        (suite / "test_subtests.py").write_text(
            "import unittest\n\n"
            "class Case(unittest.TestCase):\n"
            "    def test_only_reports_come_from_subtests(self):\n"
            "        for home in ('one', 'two'):\n"
            "            with self.subTest(home=home):\n"
            "                self.assertTrue(False, f'{home} broke')\n",
            encoding="utf-8",
        )
        creationflags = getattr(subprocess, "CREATE_NO_WINDOW", 0) if os.name == "nt" else 0
        return subprocess.run(
            [sys.executable, "-m", "unittest", "discover", "-v", "-s", str(suite),
             "-p", "test_*.py"],
            capture_output=True, text=True, encoding="utf-8", errors="replace",
            cwd=str(self.root), timeout=300, creationflags=creationflags,
        )

    def test_a_child_broken_inside_a_subtest_is_reported_by_name(self) -> None:
        proc = self.broken_subtest_child()
        text = proc.stdout + proc.stderr
        case = "test_only_reports_come_from_subtests"
        self.assertEqual(proc.returncode, 1, text)
        statuses = self.nested_statuses(text)
        self.assertEqual(self.status_of(statuses, case), "FAIL", text)
        self.assertIn(f"broken: {case}", self.nested_summary(proc))
        with self.assertRaises(AssertionError) as caught:
            self.assert_nested_green(proc)
        self.assertIn(f"broken: {case}", str(caught.exception))

    def test_the_stub_bin_answers_the_windows_compiler_probe(self) -> None:
        gate = load_shipped_gate()
        without_compiler = self.root / "no-compiler"
        self.stub("gofmt", where=without_compiler)
        with mock.patch("sys.platform", "win32"), \
                mock.patch.object(shutil, "which", windows_like_which):
            with mock.patch.dict(os.environ, {"PATH": str(self.stub_bin)}):
                env, boundary = gate.go_env()
            self.assertEqual(env, {"GOFLAGS": "-mod=mod", "CGO_ENABLED": "1"})
            self.assertIsNone(boundary)
            with mock.patch.dict(os.environ, {"PATH": str(without_compiler)}):
                _, missing = gate.go_env()
        self.assertIsInstance(missing, str)
        self.assertIn("C compiler", missing)


if __name__ == "__main__":
    unittest.main()
