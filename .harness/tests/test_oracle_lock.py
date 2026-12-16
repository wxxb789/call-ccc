#!/usr/bin/env python3
"""Must-fail cases for .harness/oracle-lock.py: every frozen shape is mutated in a copy and must be refused.

A copy needs no git, no Go module and no installed tool; the two gate cases drive the shipped gate's own
main() in-process with its host-dependent gofmt and secrets steps stubbed.
"""

from __future__ import annotations

import importlib.util
import io
import os
import shutil
import subprocess
import sys
import tempfile
import unittest
from contextlib import redirect_stdout
from pathlib import Path
from unittest import mock

ROOT = Path(__file__).resolve().parents[2]
CHECKER = ROOT / ".harness" / "oracle-lock.py"
GATE = ROOT / ".harness" / "gate.py"

FROZEN_FILE = "ccc/internal/ccc/oracle_test.go"
FROZEN_DIR = "ccc/internal/ccc/testdata/oracle"
ARTIFACT = FROZEN_DIR + "/artifact.jsonl"


class Tree:
    """One throw-away copy of the frozen paths, the checker and the lock."""

    def __init__(self) -> None:
        self.root = Path(tempfile.mkdtemp(prefix="oracle-lock-"))

    def close(self) -> None:
        shutil.rmtree(self.root, ignore_errors=True)

    def copy(self, relative: str) -> None:
        target = self.root / relative
        target.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(ROOT / relative, target)

    def build(self, gate: bool, mutate: str | None = None) -> Path:
        self.copy(FROZEN_FILE)
        for path in sorted((ROOT / FROZEN_DIR).rglob("*")):
            if path.is_file():
                self.copy(path.relative_to(ROOT).as_posix())
        self.copy(".harness/oracle-lock.py")
        self.copy(".harness/oracle-lock.txt")
        if gate:
            (self.root / ".harness" / "gate-required.txt").write_text("oraclelock\n", encoding="utf-8")
        if mutate == "artifact":
            artifact = self.root / ARTIFACT
            data = bytearray(artifact.read_bytes())
            data[len(data) // 2] ^= 0x01
            artifact.write_bytes(bytes(data))
        elif mutate == "test":
            frozen = self.root / FROZEN_FILE
            frozen.write_bytes(frozen.read_bytes() + b"\n")
        elif mutate == "added":
            (self.root / FROZEN_DIR / "extra.json").write_text("{}\n", encoding="utf-8")
        elif mutate == "manifest":
            (self.root / ".harness" / "oracle-lock.txt").unlink()
        elif mutate == "deleted":
            (self.root / FROZEN_DIR / "receipt.json").unlink()
        elif mutate == "outside":
            with (self.root / ".harness" / "oracle-lock.txt").open("a", encoding="utf-8") as lock:
                lock.write("0" * 64 + "  docs/README.md\n")
        elif mutate == "malformed":
            with (self.root / ".harness" / "oracle-lock.txt").open("a", encoding="utf-8") as lock:
                lock.write("not-a-digest  " + FROZEN_FILE + "\n")
        elif mutate == "duplicate":
            with (self.root / ".harness" / "oracle-lock.txt").open("a", encoding="utf-8") as lock:
                lock.write("0" * 64 + "  " + FROZEN_FILE + "\n")
        elif mutate is not None:
            raise ValueError(mutate)
        return self.root


class LockCase(unittest.TestCase):
    def tree(self, gate: bool = False, mutate: str | None = None) -> Tree:
        tree = Tree()
        self.addCleanup(tree.close)
        tree.build(gate, mutate)
        return tree

    def run_gate(self, tree: Tree) -> tuple[int, str]:
        """The shipped gate's own ``main()`` over ``tree``, with only its host-dependent gofmt step stubbed."""
        with mock.patch.dict(os.environ, {"CALLCCC_GATE_ROOT": str(tree.root)}):
            spec = importlib.util.spec_from_file_location("gate_under_test", GATE)
            gate = importlib.util.module_from_spec(spec)
            spec.loader.exec_module(gate)
            gate.step_gofmt = lambda files: ("PASS", "stubbed: this case's subject is oraclelock")
            gate.step_secrets = lambda: ("SKIP", "stubbed: this case's subject is oraclelock")
            gate.step_hygiene = lambda: ("PASS", "stubbed: this case's subject is oraclelock")
            gate.step_loc = lambda: ("PASS", "stubbed: this case's subject is oraclelock")
            gate.step_eol = lambda: ("PASS", "stubbed: this case's subject is oraclelock")
            gate.step_ruff = lambda: ("SKIP", "stubbed: this case's subject is oraclelock")
            out = io.StringIO()
            with redirect_stdout(out):
                rc = gate.main([])
        return rc, out.getvalue()

    def checker(self, tree: Tree) -> subprocess.CompletedProcess:
        return subprocess.run(
            [sys.executable, str(tree.root / ".harness" / "oracle-lock.py"), "--root", str(tree.root)],
            capture_output=True, text=True, timeout=120,
        )

    def verdict(self, text: str) -> str:
        lines = [line for line in text.splitlines() if line.startswith("GATE:")]
        self.assertEqual(len(lines), 1, text)
        return lines[0]

    def test_the_committed_tree_passes(self) -> None:
        proc = subprocess.run(
            [sys.executable, str(CHECKER), "--root", str(ROOT)],
            capture_output=True, text=True, timeout=120,
        )
        self.assertEqual(proc.returncode, 0, proc.stdout + proc.stderr)
        self.assertIn("oracle-lock: PASS", proc.stdout)
        self.assertIn("4 frozen file(s)", proc.stdout)

    def test_a_mutated_artifact_is_refused_with_a_receipt(self) -> None:
        tree = self.tree(mutate="artifact")
        proc = self.checker(tree)
        self.assertEqual(proc.returncode, 1, proc.stdout + proc.stderr)
        self.assertIn("oracle-lock: FAIL", proc.stdout)
        self.assertIn(ARTIFACT, proc.stdout)
        self.assertIn("recorded sha256", proc.stdout)
        self.assertIn("actual", proc.stdout)
        self.assertNotIn("oracle-lock: PASS", proc.stdout)

    def test_a_mutated_frozen_test_is_refused(self) -> None:
        tree = self.tree(mutate="test")
        proc = self.checker(tree)
        self.assertEqual(proc.returncode, 1, proc.stdout + proc.stderr)
        self.assertIn("moved: " + FROZEN_FILE, proc.stdout)

    def test_an_added_file_inside_the_frozen_directory_is_refused(self) -> None:
        tree = self.tree(mutate="added")
        proc = self.checker(tree)
        self.assertEqual(proc.returncode, 1, proc.stdout + proc.stderr)
        self.assertIn("uncovered: " + FROZEN_DIR + "/extra.json", proc.stdout)

    def test_a_missing_manifest_is_a_failure_not_a_pass(self) -> None:
        tree = self.tree(mutate="manifest")
        proc = self.checker(tree)
        self.assertEqual(proc.returncode, 1, proc.stdout + proc.stderr)
        self.assertIn("oracle-lock: FAIL", proc.stdout)
        self.assertIn("oracle-lock.txt is missing", proc.stdout)

    def test_a_deleted_frozen_file_is_refused(self) -> None:
        tree = self.tree(mutate="deleted")
        proc = self.checker(tree)
        self.assertEqual(proc.returncode, 1, proc.stdout + proc.stderr)
        self.assertIn("missing: " + FROZEN_DIR + "/receipt.json", proc.stdout)

    def test_a_manifest_entry_outside_the_frozen_set_is_refused(self) -> None:
        tree = self.tree(mutate="outside")
        proc = self.checker(tree)
        self.assertEqual(proc.returncode, 1, proc.stdout + proc.stderr)
        self.assertIn("outside: docs/README.md", proc.stdout)

    def test_a_malformed_manifest_is_refused_without_a_traceback(self) -> None:
        tree = self.tree(mutate="malformed")
        proc = self.checker(tree)
        self.assertEqual(proc.returncode, 1, proc.stdout + proc.stderr)
        self.assertIn("oracle-lock: FAIL", proc.stdout)
        self.assertIn("is not a SHA-256 digest", proc.stdout)
        self.assertNotIn("Traceback", proc.stderr)

    def test_a_duplicate_manifest_entry_is_refused(self) -> None:
        tree = self.tree(mutate="duplicate")
        proc = self.checker(tree)
        self.assertEqual(proc.returncode, 1, proc.stdout + proc.stderr)
        self.assertIn("is listed twice", proc.stdout)

    def checker_module(self):
        spec = importlib.util.spec_from_file_location("oracle_lock_under_test", CHECKER)
        module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)
        return module

    def test_a_traversal_entry_is_classified_outside_the_frozen_set(self) -> None:
        module = self.checker_module()
        self.assertFalse(module.inside_frozen(FROZEN_DIR + "/../escape.json"))
        self.assertFalse(module.inside_frozen(FROZEN_DIR + "\\artifact.jsonl"))

    def assert_symlink_refused(self, relative: str) -> None:
        tree = self.tree()
        module = self.checker_module()
        with mock.patch.object(Path, "is_symlink", lambda path: path.as_posix().endswith(relative)):
            with self.assertRaises(module.Failure) as raised:
                module.run(tree.root)
        self.assertIn("symlink: " + relative, "\n".join(raised.exception.offenders))

    def test_a_symlinked_frozen_directory_is_refused(self) -> None:
        self.assert_symlink_refused(FROZEN_DIR)

    def test_a_symlinked_frozen_test_is_refused(self) -> None:
        self.assert_symlink_refused(FROZEN_FILE)

    def test_a_symlinked_frozen_artifact_is_refused(self) -> None:
        self.assert_symlink_refused(ARTIFACT)

    def test_the_gate_refuses_a_mutated_oracle(self) -> None:
        tree = self.tree(gate=True, mutate="artifact")
        rc, text = self.run_gate(tree)
        self.assertEqual(rc, 1, text)
        self.assertEqual(self.verdict(text), "GATE: FAIL — oraclelock", text)
        self.assertIn("oracle-lock: FAIL", text)
        self.assertIn(ARTIFACT, text)

    def test_the_gate_passes_over_the_unmutated_copy(self) -> None:
        tree = self.tree(gate=True)
        rc, text = self.run_gate(tree)
        self.assertEqual(rc, 0, text)
        self.assertTrue(self.verdict(text).startswith("GATE: PASS"), text)
        statuses = {
            parts[1]: parts[0]
            for parts in (line.split() for line in text.splitlines() if line.startswith("  "))
            if len(parts) > 1 and parts[0] in ("PASS", "FAIL", "SKIP", "BOUNDARY")
        }
        self.assertEqual(statuses.get("oraclelock"), "PASS", text)


if __name__ == "__main__":
    unittest.main()
