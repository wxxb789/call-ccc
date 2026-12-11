"""Shared test helpers for `.harness/tests/test_*_native_check*.py` (stdlib only).

Centralizes module loading by path, result-list capture, selection report fixtures, and
POSIX-shell invocation rendering so individual native-check test modules stay focused on
behavior instead of repeating fixture scaffolding.
"""

from __future__ import annotations

import contextlib
import importlib.util
import shlex
import subprocess
from pathlib import Path
from unittest import mock

HARNESS_DIR = Path(__file__).resolve().parents[1]
REPO_ROOT = HARNESS_DIR.parent

TURN_OUTPUT_MARKER = "the turn's own output (the target's answer, as the harness printed it):"


def load_harness_module(module_name: str, filename: str):
    """Import one `.harness/<filename>` script by path."""
    spec = importlib.util.spec_from_file_location(module_name, HARNESS_DIR / filename)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


@contextlib.contextmanager
def recorded_results(native_check):
    """Isolate and restore ``native_check.RESULTS`` around one test assertion."""
    saved = list(native_check.RESULTS)
    native_check.RESULTS.clear()
    try:
        yield native_check.RESULTS
    finally:
        native_check.RESULTS[:] = saved


def mock_completed(stdout: str = "", stderr: str = "", returncode: int = 0):
    """One harness invocation answer shaped like a ``CompletedProcess``."""
    return mock.Mock(stdout=stdout, stderr=stderr, returncode=returncode)


def completed_process(cmd, rc: int = 0, stdout: str = "", stderr: str = ""):
    return subprocess.CompletedProcess(cmd, rc, stdout, stderr)


def render_shell_invocation(
    cwd,
    home,
    home_env: str,
    arguments: list[str],
    *,
    session_dir_env: str | None = None,
    session_dir: str | None = None,
    also: dict[str, str] | None = None,
    cd_word: str = "cd",
    operator_word: str = "&&",
) -> str:
    """Render one `cd <cwd> && ENV=... <args>` invocation matching `internal/ccc/continue.go`."""
    assignments: list[tuple[str, str]] = [(home_env, str(home))]
    if session_dir_env:
        assignments.append((session_dir_env, str(session_dir)))
    if also:
        assignments.extend((k, str(v)) for k, v in also.items())
    pieces = [shlex.quote(cd_word), shlex.quote(str(cwd)), operator_word]
    pieces += [f"{name}={shlex.quote(value)}" for name, value in sorted(assignments)]
    pieces += [shlex.quote(word) for word in arguments]
    return " ".join(pieces)


def selection_report_document(spec: str = "0-3", *, included: int = 4, excluded: int = 2) -> dict:
    """One coherent selected-conversion JSON report in the schema the core CLI writes."""
    total = included + excluded
    rows = []
    for index in range(total):
        if index < included:
            req = "counterpart" if index == included - 1 and included > 1 else "selected"
            rows.append({
                "position": index, "ordinal": index, "requirement": req,
                "planned": "emit", "disposition": "emitted", "items": 1,
            })
        else:
            rows.append({
                "position": index, "ordinal": index, "requirement": "not-required",
                "planned": "omit", "disposition": "omitted", "items": 0,
            })
    return {
        "conversion": {
            "state": "converted",
            "selection": {
                "spec": spec,
                "ordinal_space": {"min": 0, "max": total - 1, "records": total, "contiguous": True},
                "included": {"count": included},
                "excluded": {"count": excluded},
                "necessities_added": {"count": 1 if included > 1 else 0},
            },
            "record_dispositions": rows,
        },
        "verification": {
            "structure": {
                "state": "verified",
                "selection": {
                    "records": total,
                    "planned_emit": included,
                    "emitted": included,
                    "planned_omit": excluded,
                    "omitted": excluded,
                    "mismatched": 0,
                },
            },
        },
    }
