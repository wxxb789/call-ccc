"""Shared test helpers for `.harness/gate.py` test modules (stdlib only)."""

from __future__ import annotations

import importlib.util
import io
import os
import shutil
import socket
import subprocess
import sys
import tempfile
from contextlib import redirect_stdout
from pathlib import Path, PureWindowsPath
from unittest import mock

GATE = Path(__file__).resolve().parents[1] / "gate.py"
REPO_ROOT = GATE.parents[1]

#: Set for a nested run of this suite so child HostCase copies skip instead of recursing.
SELFCHECK = "CALLCCC_SUITE_SELFCHECK"

REAL_WHICH = shutil.which


def windows_like_which(name, *args, **kwargs):
    """Resolve ``name`` the way Windows resolves it, over the PATH in force."""
    if os.name == "nt" or not isinstance(name, str):
        return REAL_WHICH(name, *args, **kwargs)
    path_env = kwargs.get("path")
    if path_env is None:
        path_env = os.environ.get("PATH", "")
    for directory in path_env.split(os.pathsep):
        if not directory:
            continue
        for candidate in (name, name + ".bat", name + ".exe"):
            path = os.path.join(directory, candidate)
            if os.path.isfile(path):
                return path
    return None


def load_shipped_gate():
    """Import .harness/gate.py as a module so main() can be driven in-process."""
    spec = importlib.util.spec_from_file_location("gate_under_test", GATE)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def tool_result(cmd, rc=0, out="", err=""):
    """A ``CompletedProcess`` shaped like the ones the gate's own ``run()`` returns."""
    return subprocess.CompletedProcess(cmd, rc, out, err)


class WindowsSpelledTree:
    """A root whose ``rglob`` answers with Windows-spelled children, without Windows."""

    def __init__(self, root: str, children: list[str]) -> None:
        self._root = PureWindowsPath(root)
        self._children = [PureWindowsPath(child) for child in children]

    def __fspath__(self) -> str:
        return str(self._root)

    def rglob(self, pattern: str) -> list[PureWindowsPath]:
        return [child for child in self._children if child.match(pattern)]


class GateTree:
    """One throw-away tree, one stub bin and one pinned ``PATH`` per case."""

    def setUp(self) -> None:
        self.root = Path(tempfile.mkdtemp(prefix="gate-root-"))
        (self.root / ".harness").mkdir(parents=True)
        (self.root / ".gitleaks.toml").write_text('title = "test"\n[extend]\nuseDefault = true\n',
                                                  encoding="utf-8", newline="\n")
        self.addCleanup(shutil.rmtree, self.root, ignore_errors=True)
        self.stub_bin = Path(tempfile.mkdtemp(prefix="gate-stub-bin-"))
        self.addCleanup(shutil.rmtree, self.stub_bin, ignore_errors=True)
        self.stub("gofmt")
        self.stub("gcc")

    def stub(self, name: str, exit_code: int = 0, where: Path | None = None) -> None:
        directory = where or self.stub_bin
        directory.mkdir(parents=True, exist_ok=True)
        script = directory / name
        script.write_text(f"#!/bin/sh\nexit {exit_code}\n", encoding="utf-8")
        script.chmod(0o755)
        (directory / f"{name}.bat").write_text(f"@exit /b {exit_code}\r\n", encoding="utf-8")

    def write(self, relative: str, text: str) -> None:
        path = self.root / relative
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(text, encoding="utf-8", newline="\n")

    def write_sample_test(self, passes: bool = True) -> None:
        self.write(
            ".harness/tests/test_sample.py",
            "import unittest\n\n"
            "class T(unittest.TestCase):\n"
            f"    def test_sample(self):\n        self.assertTrue({passes})\n",
        )

    def no_go_tools(self) -> Path:
        directory = Path(tempfile.mkdtemp(prefix="gate-no-go-tools-"))
        self.addCleanup(shutil.rmtree, directory, ignore_errors=True)
        self.stub("gcc", where=directory)
        return directory

    def gate(
        self,
        env: dict[str, str] | None = None,
        args: list[str] | None = None,
        cwd: Path | None = None,
    ) -> subprocess.CompletedProcess:
        """Run the shipped gate against this tree with ``PATH`` pinned to the stub bin."""
        merged = os.environ.copy()
        merged["PATH"] = str(self.stub_bin)
        merged["CALLCCC_GATE_ROOT"] = str(self.root)
        merged.pop("CI", None)
        merged.update(env or {})
        creationflags = getattr(subprocess, "CREATE_NO_WINDOW", 0) if os.name == "nt" else 0
        return subprocess.run(
            [sys.executable, str(GATE), *(args or [])],
            capture_output=True, text=True, encoding="utf-8", errors="replace",
            env=merged, cwd=str(cwd or self.root), timeout=600,
            creationflags=creationflags,
        )

    def run_in_process(self, argv: list[str] | None = None, env_extra: dict[str, str] | None = None,
                       **probes) -> tuple[int, str]:
        """Call the shipped ``main()`` with ``PATH`` pinned and ``probes`` patched."""
        gate = load_shipped_gate()
        gate.ROOT = self.root
        out = io.StringIO()
        env_patch = {"PATH": str(self.stub_bin)}
        if env_extra:
            env_patch.update(env_extra)
        with mock.patch.dict(os.environ, env_patch, clear=False), \
                mock.patch.object(
                    socket, "socket", side_effect=AssertionError("the gate opened a socket")
                ), \
                mock.patch.multiple(gate, **probes), \
                redirect_stdout(out):
            if "CI" not in (env_extra or {}):
                os.environ.pop("CI", None)
            rc = gate.main(argv or [])
        return rc, out.getvalue()

    def verdict(self, stdout: str) -> str:
        lines = [line for line in stdout.splitlines() if line.startswith("GATE:")]
        self.assertEqual(len(lines), 1, stdout)
        return lines[0]

    def step_rows(self, stdout: str) -> list[list[str]]:
        statuses = ("PASS", "FAIL", "SKIP", "BOUNDARY")
        rows: list[list[str]] = []
        for line in stdout.splitlines():
            if not line.startswith("  "):
                continue
            parts = line.split(None, 2)
            if len(parts) >= 2 and parts[0] in statuses:
                rows.append(parts)
        return rows

    def step_line(self, stdout: str, name: str) -> tuple[str, str]:
        rows = [row for row in self.step_rows(stdout) if row[1] == name]
        self.assertEqual(len(rows), 1, stdout)
        return rows[0][0], (rows[0][2] if len(rows[0]) > 2 else "")

    def partial_steps(self, stdout: str) -> list[str]:
        verdict = self.verdict(stdout)
        prefix, sep, rest = verdict.partition("GATE: PASS (partial: ")
        self.assertEqual(prefix, "", verdict)
        self.assertTrue(sep, verdict)
        names, sep, _ = rest.partition(" did not run")
        self.assertTrue(sep, verdict)
        return names.split(", ")
