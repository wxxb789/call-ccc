#!/usr/bin/env python3
"""In-process probe regression tests for `.harness/gate.py`."""

from __future__ import annotations

import os
import sys
import unittest
from pathlib import Path
from unittest import mock

from gate_test_helpers import (
    GateTree,
    WindowsSpelledTree,
    load_shipped_gate,
    tool_result,
)


class GateProbeCase(GateTree, unittest.TestCase):
    """Cases that drive the shipped module in-process with one host probe patched."""

    def test_required_step_reported_as_boundary_fails_the_gate(self) -> None:
        self.write(".harness/gate-required.txt", "build\n")
        self.write("go.mod", "module example.com/throwaway\n\ngo 1.27\n")
        self.write("main.go", "package main\n")
        rc, text = self.run_in_process(
            tracked_go_files=lambda: ["main.go"],
            run=lambda cmd, env=None, timeout=1800, cwd=None: tool_result(cmd),
            go_env=lambda: ({}, "no C compiler on PATH (stubbed)"),
        )
        self.assertEqual(rc, 1, text)
        self.assertIn("REQUIRED but was BOUNDARY", text)
        self.assertIn("GATE: FAIL", text)
        self.assertNotIn("GATE: PASS", text)

    def test_unrequired_boundary_steps_are_disclosed_in_the_partial_verdict(self) -> None:
        self.write("go.mod", "module example.com/throwaway\n\ngo 1.27\n")
        self.write("main.go", "package main\n")
        rc, text = self.run_in_process(
            tracked_go_files=lambda: ["main.go"],
            run=lambda cmd, env=None, timeout=1800, cwd=None: (
                tool_result(cmd, 127, "", "git: not found\n") if cmd[:2] == ["git", "ls-files"] else tool_result(cmd)),
            go_env=lambda: ({}, "no C compiler on PATH (stubbed)"),
        )
        self.assertEqual(rc, 0, text)
        for step in ("build", "vet", "test"):
            status, detail = self.step_line(text, step)
            self.assertEqual(status, "BOUNDARY", text)
            self.assertIn("no C compiler on PATH (stubbed)", detail)
        self.assertEqual(self.step_line(text, "gofmt")[0], "PASS", text)
        self.assertEqual(
            self.partial_steps(text),
            ["build", "vet", "test", "portability", "selftest", "parity", "oraclelock", "citations",
             "secrets", "ruff"],
            text,
        )
        self.assertEqual(self.step_line(text, "portability")[0], "SKIP", text)

    def test_gofmt_failure_results_are_failures_not_skips(self) -> None:
        self.write("main.go", "package main\n")
        _, text = self.run_in_process(
            tracked_go_files=lambda: ["main.go"],
            run=lambda cmd, env=None, timeout=1800, cwd=None: tool_result(cmd, 0, "main.go\n"),
        )
        status, detail = self.step_line(text, "gofmt")
        self.assertEqual(status, "FAIL", text)
        self.assertIn("not gofmt-clean", detail)
        self.assertIn("main.go", text)
        self.assertIn("GATE: FAIL", text)

        rc, text = self.run_in_process(
            tracked_go_files=lambda: ["main.go"],
            run=lambda cmd, env=None, timeout=1800, cwd=None: tool_result(cmd, 2, "", "syntax error\n"),
        )
        status, detail = self.step_line(text, "gofmt")
        self.assertEqual(status, "FAIL", text)
        self.assertIn("syntax error", detail)
        self.assertEqual(rc, 1, text)

    def test_gofmt_checks_the_whole_list_in_bounded_batches(self) -> None:
        files = [f"internal/ccc/fixture_{index:04d}/deeply/nested/name.go" for index in range(400)]
        seen: list[list[str]] = []

        def recording(cmd, env=None, timeout=1800, cwd=None):
            if cmd[0] == "gofmt":
                seen.append(list(cmd))
            return tool_result(cmd)

        rc, text = self.run_in_process(tracked_go_files=lambda: files, run=recording)
        self.assertEqual(rc, 0, text)
        self.assertEqual(self.step_line(text, "gofmt")[0], "PASS", text)
        self.assertGreater(len(seen), 1, "the whole list went to one invocation")
        self.assertEqual([path for cmd in seen for path in cmd[2:]], files)
        for cmd in seen:
            budget = load_shipped_gate().GOFMT_BATCH_CHARS + len("gofmt -l")
            self.assertLessEqual(len(" ".join(cmd)), budget, cmd[:3])

    def test_every_gofmt_batch_is_checked_and_every_answer_is_reported(self) -> None:
        files = [f"internal/ccc/pkg_{index:04d}/deeply/nested/generated_source_file.go"
                 for index in range(200)]
        batches = load_shipped_gate().gofmt_batches(files)
        self.assertGreater(len(batches), 1)
        last_file = files[-1]

        def unformatted_in_the_last_batch(cmd, env=None, timeout=1800, cwd=None):
            out = last_file + "\n" if cmd[2:] == batches[-1] else ""
            return tool_result(cmd, 0, out, "")

        rc, text = self.run_in_process(
            tracked_go_files=lambda: files, run=unformatted_in_the_last_batch)
        status, detail = self.step_line(text, "gofmt")
        self.assertEqual(status, "FAIL", text)
        self.assertIn("not gofmt-clean", detail)
        self.assertIn(last_file, text)
        self.assertEqual(rc, 1, text)

        seen: list[list[str]] = []

        def failing_batch(cmd, env=None, timeout=1800, cwd=None):
            if cmd[0] == "gofmt":
                seen.append(list(cmd))
                if cmd[2:] == batches[0]:
                    return tool_result(cmd, 2, "", "syntax error in batch one\n")
            return tool_result(cmd)

        rc, text = self.run_in_process(tracked_go_files=lambda: files, run=failing_batch)
        status, detail = self.step_line(text, "gofmt")
        self.assertEqual(status, "FAIL", text)
        self.assertIn("syntax error in batch one", detail)
        self.assertIn(f"1 of {len(batches)} batch(es)", detail)
        self.assertEqual([cmd[2:] for cmd in seen], batches, text)
        self.assertEqual(rc, 1, text)

    def test_a_command_line_the_platform_refuses_is_a_step_result_not_a_crash(self) -> None:
        gate = load_shipped_gate()
        gate.ROOT = self.root
        with mock.patch("lib.proc.resolve_executable", return_value=sys.executable), \
                mock.patch("lib.proc.subprocess.Popen",
                           side_effect=OSError("argument list too long")):
            proc = gate.run(["gofmt", "-l", "many.go"])
        self.assertEqual(proc.returncode, 126, proc.stderr)
        self.assertEqual(proc.stdout, "")
        self.assertIn("argument list too long", proc.stderr)

    def test_go_step_results_are_failures_when_the_tool_fails(self) -> None:
        self.stub("go", exit_code=1)
        self.write("go.mod", "module example.com/throwaway\n\ngo 1.27\n")
        self.write("main.go", "package main\n")
        seen: list[list[str]] = []

        def refusing(cmd, env=None, timeout=1800, cwd=None):
            seen.append(list(cmd))
            return tool_result(cmd, 1, "", "boom\n")

        rc, text = self.run_in_process(tracked_go_files=lambda: ["main.go"], run=refusing)
        self.assertEqual(rc, 1, text)
        for step in ("build", "vet", "test"):
            status, detail = self.step_line(text, step)
            self.assertEqual(status, "FAIL", text)
            self.assertIn("rc=1", detail)
        self.assertIn("boom", text)
        self.assertEqual(
            [cmd for cmd in seen if cmd[0] == "go"],
            [
                ["go", "build", "./..."],
                ["go", "vet", "./..."],
                ["go", "test", "-count=1", "./..."],
            ],
            text,
        )

    def test_gate_targets_file_replaces_the_default_pattern(self) -> None:
        self.stub("go")
        self.write("go.mod", "module example.com/throwaway\n\ngo 1.27\n")
        self.write("main.go", "package main\n")
        self.write(
            ".harness/gate-targets.txt",
            "# narrowed on purpose\nexample.com/throwaway/cmd/ccc\nexample.com/throwaway/internal/...\n",
        )
        seen: list[list[str]] = []

        def accepting(cmd, env=None, timeout=1800, cwd=None):
            if cmd[0] == "go":
                seen.append(list(cmd))
            return tool_result(cmd)

        rc, text = self.run_in_process(tracked_go_files=lambda: ["main.go"], run=accepting)
        self.assertEqual(rc, 0, text)
        self.assertEqual(
            seen,
            [
                ["go", "build", "example.com/throwaway/cmd/ccc", "example.com/throwaway/internal/..."],
                ["go", "vet", "example.com/throwaway/cmd/ccc", "example.com/throwaway/internal/..."],
                ["go", "test", "-count=1", "example.com/throwaway/cmd/ccc", "example.com/throwaway/internal/..."],
            ],
            text,
        )
        for step in ("build", "vet", "test"):
            self.assertEqual(self.step_line(text, step)[0], "PASS", text)

    def test_the_go_steps_run_in_this_trees_own_module(self) -> None:
        self.write("agentsview/go.mod", "module go.kenn.io/agentsview\n\ngo 1.27.4\n")
        self.write("ccc/go.mod", "module go.kenn.io/agentsview/ccc\n\ngo 1.27.4\n")
        self.write("ccc/main.go", "package main\n")
        self.stub("go")
        seen: list[tuple[list[str], str]] = []

        def accepting(cmd, env=None, timeout=1800, cwd=None):
            if cmd[0] == "go":
                seen.append((list(cmd), str(cwd)))
            return tool_result(cmd)

        rc, text = self.run_in_process(tracked_go_files=lambda: ["ccc/main.go"], run=accepting)
        self.assertEqual(rc, 0, text)
        self.assertEqual([cmd for cmd, _ in seen], [
            ["go", "build", "./..."],
            ["go", "vet", "./..."],
            ["go", "test", "-count=1", "./..."],
        ], text)
        for _, cwd in seen:
            self.assertEqual(Path(cwd), self.root / "ccc", text)
        for step in ("build", "vet", "test"):
            status, detail = self.step_line(text, step)
            self.assertEqual(status, "PASS", text)
            self.assertIn("(in ccc)", detail, text)

    def test_gate_goflags_file_is_folded_into_the_go_commands(self) -> None:
        self.stub("go")
        self.write("go.mod", "module example.com/throwaway\n\ngo 1.27\n")
        self.write("main.go", "package main\n")
        self.write(".harness/gate-goflags.txt", "# the inherited build tag\n-tags fts5\n")
        self.write(".harness/gate-targets.txt", "./cmd/ccc/...\n")
        seen: list[list[str]] = []

        def accepting(cmd, env=None, timeout=1800, cwd=None):
            if cmd[0] == "go":
                seen.append(list(cmd))
            return tool_result(cmd)

        rc, text = self.run_in_process(tracked_go_files=lambda: ["main.go"], run=accepting)
        self.assertEqual(rc, 0, text)
        self.assertEqual(
            seen,
            [
                ["go", "build", "-tags", "fts5", "./cmd/ccc/..."],
                ["go", "vet", "-tags", "fts5", "./cmd/ccc/..."],
                ["go", "test", "-count=1", "-tags", "fts5", "./cmd/ccc/..."],
            ],
            text,
        )

    def test_go_env_sets_cgo_and_the_windows_c_compiler_boundary(self) -> None:
        gate = load_shipped_gate()
        with mock.patch("sys.platform", "win32"), \
                mock.patch.object(gate.shutil, "which", return_value=None):
            env, boundary = gate.go_env()
        self.assertEqual(env, {"GOFLAGS": "-mod=mod", "CGO_ENABLED": "1"})
        self.assertIsInstance(boundary, str)
        self.assertIn("C compiler", boundary)
        with mock.patch("sys.platform", "win32"), \
                mock.patch.object(gate.shutil, "which", return_value="/usr/bin/gcc"):
            _, with_compiler = gate.go_env()
        self.assertIsNone(with_compiler)
        with mock.patch("sys.platform", "linux"), \
                mock.patch.object(gate.shutil, "which", return_value=None):
            _, on_posix = gate.go_env()
        self.assertIsNone(on_posix)

    def test_missing_binary_is_a_step_result_not_a_crash(self) -> None:
        gate = load_shipped_gate()
        gate.ROOT = self.root
        missing = "ccc-no-such-binary-3f9a2b"
        proc = gate.run([missing])
        self.assertEqual(proc.returncode, 127, proc.stderr)
        self.assertEqual(proc.stdout, "")
        self.assertIn(missing, proc.stderr)

    def test_a_windows_shaped_missing_binary_is_a_named_step_result(self) -> None:
        gate = load_shipped_gate()
        gate.ROOT = self.root
        missing = "ccc-no-such-binary-3f9a2b"
        with mock.patch("lib.proc.resolve_executable", return_value=sys.executable), \
                mock.patch("lib.proc.subprocess.Popen",
                           side_effect=FileNotFoundError(
                               2, "The system cannot find the file specified")):
            proc = gate.run([missing])
        self.assertEqual(proc.returncode, 127, proc.stderr)
        self.assertEqual(proc.stdout, "")
        self.assertIn(missing, proc.stderr)
        self.assertIn("The system cannot find the file specified", proc.stderr)

    def test_windows_batch_shim_is_refused(self) -> None:
        gate = load_shipped_gate()
        gate.ROOT = self.root
        with mock.patch("lib.proc.sys.platform", "win32"), \
                mock.patch("lib.proc.resolve_executable", return_value="C:\\bin\\tool.cmd"):
            proc = gate.run(["tool"])
        self.assertEqual(proc.returncode, 126, proc.stderr)
        self.assertIn("refusing Windows batch shim", proc.stderr)

    def test_secrets_step_scans_this_repositorys_own_files(self) -> None:
        self.stub("gitleaks")
        self.write(".harness/upstream-manifest.txt",
                   "pin " + "a" * 40 + "\nowned\tproject/\nfile\t100644\tabc\t3\tcarried.txt\n")
        self.write("project/ours.txt", "ours\n")
        self.write("carried.txt", "theirs\n")
        seen: list[list[str]] = []
        scopes: list[Path] = []

        def accepting(cmd, env=None, timeout=1800, cwd=None):
            if cmd[0] == "gitleaks":
                seen.append(list(cmd))
                self.assertEqual(cmd[:3], ["gitleaks", "dir", "."])
                self.assertIn("--config", cmd)
                self.assertIn("-v", cmd)
                self.assertIn("--redact=100", cmd)
                scopes.append(Path(cwd))
                staged = sorted(p.name for p in Path(cwd).rglob("*") if p.is_file())
                self.assertEqual(staged, ["ours.txt"], f"scanned {staged}")
            elif cmd[:2] == ["git", "ls-files"]:
                return tool_result(cmd, 127, "", "git: not found\n")
            return tool_result(cmd)

        rc, text = self.run_in_process(run=accepting)
        self.assertEqual(rc, 0, text)
        self.assertEqual(len(seen), 1, text)
        self.assertNotEqual(scopes[0], self.root, text)
        status, detail = self.step_line(text, "secrets")
        self.assertEqual(status, "PASS", text)
        self.assertIn("this repository owns", detail)

    def test_secrets_step_without_a_manifest_says_what_it_scanned(self) -> None:
        self.stub("gitleaks")
        self.write("loose.txt", "no manifest here\n")
        seen: list[tuple[list[str], Path | None]] = []

        def accepting(cmd, env=None, timeout=1800, cwd=None):
            if cmd[0] == "gitleaks":
                seen.append((list(cmd), cwd))
                staged = sorted(p.name for p in Path(cwd).rglob("*") if p.is_file())
                self.assertIn("loose.txt", staged)
            elif cmd[:2] == ["git", "ls-files"]:
                return tool_result(cmd, 127, "", "git: not found\n")
            return tool_result(cmd)

        rc, text = self.run_in_process(run=accepting)
        self.assertEqual(rc, 0, text)
        self.assertEqual(len(seen), 1, text)
        self.assertNotEqual(seen[0][1], self.root, text)
        status, detail = self.step_line(text, "secrets")
        self.assertEqual(status, "PASS", text)
        self.assertIn("no readable carry manifest", detail)
        self.assertIn("whole tree", detail)

    def test_gitleaks_run_that_did_not_complete_fails_closed(self) -> None:
        self.stub("gitleaks", exit_code=1)
        self.write("project/ours.txt", "ours\n")
        rc, text = self.run_in_process(
            run=lambda cmd, env=None, timeout=1800, cwd=None: (
                tool_result(cmd, 1, "", "indexing failed\n")
                if cmd[0] == "gitleaks"
                else tool_result(cmd, 127, "", "git: not found\n")
                if cmd[:2] == ["git", "ls-files"]
                else tool_result(cmd)
            )
        )
        self.assertEqual(rc, 1, text)
        status, detail = self.step_line(text, "secrets")
        self.assertEqual(status, "FAIL", text)
        self.assertIn("did not complete (rc=1)", detail)
        self.assertNotIn("GATE: PASS", text)

    def test_gitleaks_leak_report_fails_the_gate(self) -> None:
        self.stub("gitleaks", exit_code=7)
        self.write("project/ours.txt", "ours\n")
        rc, text = self.run_in_process(
            run=lambda cmd, env=None, timeout=1800, cwd=None: (
                tool_result(cmd, 7, "Finding: ghp_redacted\n")
                if cmd[0] == "gitleaks"
                else tool_result(cmd, 127, "", "git: not found\n")
                if cmd[:2] == ["git", "ls-files"]
                else tool_result(cmd)
            )
        )
        self.assertEqual(rc, 1, text)
        self.assertIn("gitleaks reported leaks", text)
        self.assertNotIn("GATE: PASS", text)

    def test_secrets_fails_closed_when_zero_files_staged(self) -> None:
        self.stub("gitleaks")
        self.write(".harness/upstream-manifest.txt",
                   "pin " + "a" * 40 + "\nowned\tproject/\nfile\t100644\tabc\t3\tcarried.txt\n")
        self.write("carried.txt", "theirs\n")
        rc, text = self.run_in_process(
            argv=["--group", "secrets"],
            run=lambda cmd, env=None, timeout=1800, cwd=None: (
                tool_result(cmd, 127, "", "git: not found\n")
                if cmd[:2] == ["git", "ls-files"]
                else tool_result(cmd)
            ),
        )
        self.assertEqual(rc, 1, text)
        status, detail = self.step_line(text, "secrets")
        self.assertEqual(status, "FAIL", text)
        self.assertIn("staged 0 files", detail)

    def test_secrets_fails_closed_when_scope_staging_errors(self) -> None:
        self.stub("gitleaks")
        rc, text = self.run_in_process(
            argv=["--group", "secrets"],
            secrets_scope=lambda: (None, 0, "staging permission denied"),
        )
        self.assertEqual(rc, 1, text)
        status, detail = self.step_line(text, "secrets")
        self.assertEqual(status, "FAIL", text)
        self.assertIn("staging permission denied", detail)

    def test_secrets_symlink_escape_guard_fails_closed(self) -> None:
        self.stub("gitleaks")
        self.write(".harness/upstream-manifest.txt",
                   "pin " + "a" * 40 + "\nowned\tproject/\n")
        self.write("project/escape.txt", "inside\n")
        outside = Path("/etc/passwd") if os.name != "nt" else Path("C:\\Windows\\System32\\drivers\\etc\\hosts")
        gate = load_shipped_gate()
        gate.ROOT = self.root
        real_realpath = os.path.realpath

        def fake_realpath(p):
            if Path(p).name == "escape.txt":
                return str(outside)
            return real_realpath(p)

        with mock.patch("os.path.realpath", side_effect=fake_realpath):
            scope, copied, note = gate.secrets_scope()
        self.assertIsNone(scope)
        self.assertEqual(copied, 0)
        self.assertIn("escaping repository root", note)

    def test_secrets_uses_git_working_tree_excluding_gitignored_files(self) -> None:
        self.stub("gitleaks")
        self.write(".harness/upstream-manifest.txt",
                   "pin " + "a" * 40 + "\nowned\tproject/\n")
        self.write("project/clean.txt", "safe\n")
        self.write("project/ignored_secret.txt", "secret_not_in_git_ls_files\n")
        staged_names: list[list[str]] = []

        def accepting(cmd, env=None, timeout=1800, cwd=None):
            if cmd[:2] == ["git", "ls-files"]:
                return tool_result(cmd, 0, "project/clean.txt\0", "")
            if cmd[0] == "gitleaks":
                staged_names.append(sorted(p.name for p in Path(cwd).rglob("*") if p.is_file()))
                # Confirm copied file is a copy, not a hardlink to source
                src_stat = (self.root / "project/clean.txt").stat()
                dst_stat = (Path(cwd) / "project/clean.txt").stat()
                self.assertNotEqual((src_stat.st_dev, src_stat.st_ino), (dst_stat.st_dev, dst_stat.st_ino))
            return tool_result(cmd)

        rc, text = self.run_in_process(argv=["--group", "secrets"], run=accepting)
        self.assertEqual(rc, 0, text)
        self.assertEqual(staged_names, [["clean.txt"]])

    def test_only_tracked_go_files_outside_vendor_reach_gofmt(self) -> None:
        self.write("main.go", "package main\n")
        self.write("untracked.go", "package main\n")
        self.write("vendor/vendored.go", "package main\n")
        gate = load_shipped_gate()
        gate.ROOT = self.root
        recorded: list[list[str]] = []
        real_run = gate.run

        def recording(cmd, env=None, timeout=1800, cwd=None):
            if cmd[:2] == ["git", "ls-files"]:
                recorded.append(list(cmd))
                return tool_result(cmd, 0, "main.go\nvendor/vendored.go\n", "")
            if cmd[0] == "gofmt":
                recorded.append(list(cmd))
                return tool_result(cmd)
            return real_run(cmd, env, timeout, cwd)

        with mock.patch.dict(os.environ, {"PATH": str(self.stub_bin)}), \
                mock.patch.object(gate, "run", side_effect=recording):
            found = gate.tracked_go_files()
            status, detail = gate.step_gofmt(found)

        self.assertEqual(recorded, [["git", "ls-files", "*.go"], ["gofmt", "-l", "main.go"]])
        self.assertEqual(found, ["main.go"])
        self.assertEqual(status, gate.PASS, detail)

    def test_tree_without_git_walks_go_files_minus_a_top_level_vendor(self) -> None:
        self.write("main.go", "package main\n")
        self.write("vendor/vendored.go", "package main\n")
        self.write("deep/vendor/nested.go", "package main\n")
        self.write(".git/hooks/sample.go", "package main\n")
        gate = load_shipped_gate()
        gate.ROOT = self.root
        with mock.patch.dict(os.environ, {"PATH": str(self.stub_bin)}):
            found = gate.tracked_go_files()
        self.assertEqual(found, ["deep/vendor/nested.go", "main.go"])

    def test_walk_branch_spells_paths_the_same_on_a_windows_root(self) -> None:
        gate = load_shipped_gate()
        gate.ROOT = WindowsSpelledTree(
            "D:/tree",
            ["D:/tree/main.go", "D:/tree/vendor/vendored.go", "D:/tree/deep/vendor/nested.go"],
        )

        def no_git(cmd, env=None, timeout=1800, cwd=None):
            return tool_result(cmd, 127, "", "git: not found\n")

        with mock.patch.object(gate, "run", side_effect=no_git):
            found = gate.tracked_go_files()
        self.assertEqual(found, ["deep/vendor/nested.go", "main.go"])


if __name__ == "__main__":
    unittest.main()
