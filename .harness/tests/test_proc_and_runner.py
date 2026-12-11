#!/usr/bin/env python3
"""Regression tests for `.harness/lib/proc.py`, `run_parallel.py`, and `install_gitleaks.py`."""

from __future__ import annotations

import hashlib
import io
import os
import shutil
import sys
import tarfile
import tempfile
import unittest
import zipfile
from pathlib import Path
from unittest import mock

HARNESS_DIR = Path(__file__).resolve().parents[1]
if str(HARNESS_DIR) not in sys.path:
    sys.path.insert(0, str(HARNESS_DIR))

import install_gitleaks  # noqa: E402
from lib import proc as proc_lib  # noqa: E402
from gate_test_helpers import GateTree  # noqa: E402


class ProcLibCase(unittest.TestCase):
    """Unit tests for `.harness/lib/proc.py` contracts."""

    def test_simulated_win32_on_posix_does_not_raise_attribute_error(self) -> None:
        with mock.patch("os.name", "posix"), mock.patch("sys.platform", "win32"):
            self.assertFalse(proc_lib.is_windows_host())
            self.assertEqual(proc_lib.creation_flags(), 0)
            self.assertEqual(proc_lib.no_window_flag(), 0)

    def test_creation_flags_uses_getattr_safely_when_attrs_absent(self) -> None:
        with mock.patch("os.name", "nt"), \
                mock.patch.object(proc_lib, "subprocess", mock.Mock(spec=[])):
            self.assertEqual(proc_lib.creation_flags(), 0)
            self.assertEqual(proc_lib.no_window_flag(), 0)

    def test_resolve_executable_preserves_symlink_without_realpath(self) -> None:
        with tempfile.TemporaryDirectory(prefix="ccc-venv-") as tmp:
            root = Path(tmp)
            real_exe = root / "base" / "python"
            real_exe.parent.mkdir(parents=True)
            real_exe.write_text("#!/bin/sh\n", encoding="utf-8")
            venv_link = root / ".venv" / "bin" / "python"
            venv_link.parent.mkdir(parents=True)
            try:
                os.symlink(real_exe, venv_link)
            except OSError:
                # Windows without Developer Mode / SeCreateSymbolicLinkPrivilege: simulate with mock
                venv_link.write_text("#!/bin/sh\n", encoding="utf-8")
                with mock.patch("os.path.realpath", side_effect=AssertionError("must not call realpath")):
                    resolved = proc_lib.resolve_executable(str(venv_link))
                self.assertEqual(resolved, os.path.abspath(str(venv_link)))
                return
            resolved = proc_lib.resolve_executable(str(venv_link))
            self.assertEqual(resolved, os.path.abspath(str(venv_link)))
            self.assertNotEqual(resolved, os.path.realpath(str(venv_link)))

    def test_bounded_head_and_tail_capture_and_unlimited_mode(self) -> None:
        with tempfile.TemporaryDirectory(prefix="ccc-cap-") as tmp:
            cwd = Path(tmp)
            code = "import sys; sys.stdout.write('HEAD:' + ('x' * 5000) + ':TAIL')"
            bounded = proc_lib.run_cmd(
                [sys.executable, "-c", code], cwd=cwd, max_output_bytes=200
            )
            self.assertEqual(bounded.returncode, 0, bounded.stderr)
            self.assertTrue(bounded.truncated)
            self.assertTrue(bounded.stdout.startswith("HEAD:"))
            self.assertTrue(bounded.stdout.endswith(":TAIL"))
            self.assertIn("bytes elided", bounded.stdout)

            unlimited = proc_lib.run_cmd(
                [sys.executable, "-c", code], cwd=cwd, max_output_bytes=None
            )
            self.assertEqual(unlimited.returncode, 0, unlimited.stderr)
            self.assertFalse(unlimited.truncated)
            self.assertEqual(len(unlimited.stdout), 5010)


class ParallelRunnerCase(unittest.TestCase):
    """Fail-closed and worker-mode regression tests for `.harness/tests/run_parallel.py`."""

    RUNNER = Path(__file__).resolve().parent / "run_parallel.py"

    def test_zero_targets_fails_closed(self) -> None:
        with tempfile.TemporaryDirectory(prefix="ccc-empty-tests-") as tmp:
            outcome = proc_lib.run_cmd(
                [sys.executable, str(self.RUNNER), "--tests-dir", tmp],
                cwd=Path(tmp),
            )
            self.assertEqual(outcome.returncode, 1, outcome.stdout + outcome.stderr)
            self.assertIn("no test targets discovered", outcome.stderr)

    def test_discovery_import_error_fails_closed(self) -> None:
        with tempfile.TemporaryDirectory(prefix="ccc-broken-tests-") as tmp:
            (Path(tmp) / "test_gate.py").write_text("this is not valid python ::\n", encoding="utf-8")
            outcome = proc_lib.run_cmd(
                [sys.executable, str(self.RUNNER), "--tests-dir", tmp],
                cwd=Path(tmp),
            )
            self.assertEqual(outcome.returncode, 1, outcome.stdout + outcome.stderr)
            self.assertIn("discovery failed", outcome.stderr)

    def test_single_worker_executes_all_targets(self) -> None:
        with tempfile.TemporaryDirectory(prefix="ccc-single-worker-") as tmp:
            for idx in range(3):
                (Path(tmp) / f"test_mod_{idx}.py").write_text(
                    "import unittest\n"
                    "class T(unittest.TestCase):\n"
                    f"    def test_case_{idx}(self):\n        self.assertTrue(True)\n",
                    encoding="utf-8",
                )
            outcome = proc_lib.run_cmd(
                [sys.executable, str(self.RUNNER), "--tests-dir", tmp, "--workers", "1"],
                cwd=Path(tmp),
            )
            self.assertEqual(outcome.returncode, 0, outcome.stdout + outcome.stderr)
            self.assertIn("Ran 3 tests", outcome.stderr)


class RealGitleaksNegativeCase(GateTree, unittest.TestCase):
    """End-to-end negative/positive secret scan cases when real gitleaks is available."""

    def test_synthetic_secret_fails_and_gitignored_secret_passes(self) -> None:
        real_gitleaks = shutil.which("gitleaks")
        real_git = shutil.which("git")
        if not real_gitleaks or not real_git:
            # On hosts (or HostCase empty-PATH children) without gitleaks/git, verify local SKIP
            # and CI=true FAIL contracts rather than calling skipTest (HostCase allows no extra skips).
            proc = self.gate(args=["--group", "secrets"])
            self.assertEqual(proc.returncode, 0, proc.stdout + proc.stderr)
            self.assertEqual(self.step_line(proc.stdout, "secrets")[0], "SKIP")
            proc_ci = self.gate(env={"CI": "true"}, args=["--group", "secrets"])
            self.assertEqual(proc_ci.returncode, 1, proc_ci.stdout + proc_ci.stderr)
            self.assertEqual(self.step_line(proc_ci.stdout, "secrets")[0], "FAIL")
            return
        # Assemble synthetic GitHub PAT at runtime so this test file itself has no literal secret.
        synthetic_pat = "ghp_" + ("A1b2C3d4E5f6G7h8I9j0K1l2M3n4O5p6Q7r8")
        self.write(".gitignore", "ignored.txt\n")
        self.write("clean.txt", "nothing sensitive here\n")
        self.write("ignored.txt", f"token = {synthetic_pat}\n")
        env = os.environ.copy()
        env["GIT_AUTHOR_NAME"] = "test"
        env["GIT_AUTHOR_EMAIL"] = "test@example.com"
        env["GIT_COMMITTER_NAME"] = "test"
        env["GIT_COMMITTER_EMAIL"] = "test@example.com"
        for cmd in (["git", "init"], ["git", "add", ".gitignore", ".gitleaks.toml", "clean.txt"],
                    ["git", "commit", "-m", "init"]):
            res = proc_lib.run_cmd(cmd, cwd=self.root, env=env)
            self.assertEqual(res.returncode, 0, res.stderr)

        real_path = os.pathsep.join({str(Path(real_gitleaks).parent), str(Path(real_git).parent)})
        proc = self.gate(env={"PATH": real_path}, args=["--group", "secrets"])
        self.assertEqual(proc.returncode, 0, proc.stdout + proc.stderr)
        self.assertEqual(self.step_line(proc.stdout, "secrets")[0], "PASS")

        # Now put the synthetic secret in an untracked non-ignored file -> must fail redacted.
        self.write("leak.txt", f"GITHUB_TOKEN={synthetic_pat}\n")
        proc_leak = self.gate(env={"PATH": real_path}, args=["--group", "secrets"])
        self.assertEqual(proc_leak.returncode, 1, proc_leak.stdout + proc_leak.stderr)
        self.assertEqual(self.step_line(proc_leak.stdout, "secrets")[0], "FAIL")
        self.assertIn("gitleaks reported leaks", proc_leak.stdout)
        self.assertNotIn(synthetic_pat, proc_leak.stdout + proc_leak.stderr)


class InstallGitleaksCase(unittest.TestCase):
    """Unit tests for `.harness/install_gitleaks.py` archive extraction & SHA-256 verification."""

    def test_detect_target_maps_supported_platforms(self) -> None:
        self.assertEqual(install_gitleaks.detect_target("Linux", "x86_64"), ("linux", "x64"))
        self.assertEqual(install_gitleaks.detect_target("Windows", "AMD64"), ("windows", "x64"))
        self.assertEqual(install_gitleaks.detect_target("Darwin", "arm64"), ("darwin", "arm64"))

    def test_extract_zip_and_tar_gz_and_verify_sha256(self) -> None:
        with tempfile.TemporaryDirectory(prefix="ccc-inst-gl-") as tmp:
            root = Path(tmp)
            zip_path = root / "gitleaks_8.30.1_windows_x64.zip"
            with zipfile.ZipFile(zip_path, "w") as zf:
                zf.writestr("gitleaks.exe", b"fake-win-binary")
            out_win = install_gitleaks.extract_binary(zip_path, "gitleaks.exe", root / "win-bin")
            self.assertEqual(out_win.read_bytes(), b"fake-win-binary")

            tgz_path = root / "gitleaks_8.30.1_linux_x64.tar.gz"
            payload = b"fake-linux-binary"
            with tarfile.open(tgz_path, "w:gz") as tf:
                info = tarfile.TarInfo("gitleaks")
                info.size = len(payload)
                tf.addfile(info, io.BytesIO(payload))
            out_lin = install_gitleaks.extract_binary(tgz_path, "gitleaks", root / "lin-bin")
            self.assertEqual(out_lin.read_bytes(), payload)

            expected_sha = hashlib.sha256(zip_path.read_bytes()).hexdigest()
            self.assertEqual(install_gitleaks.sha256_file(zip_path), expected_sha)

    def test_install_rejects_sha256_mismatch(self) -> None:
        with tempfile.TemporaryDirectory(prefix="ccc-inst-bad-") as tmp:
            fake_resp = io.BytesIO(b"tampered-bytes")
            fake_cm = mock.MagicMock()
            fake_cm.__enter__.return_value = fake_resp
            fake_cm.__exit__.return_value = False
            with mock.patch("urllib.request.urlopen", return_value=fake_cm):
                with self.assertRaises(RuntimeError) as caught:
                    install_gitleaks.install(Path(tmp) / "bin", os_tag="linux", arch_tag="x64")
            self.assertIn("SHA-256 mismatch", str(caught.exception))


if __name__ == "__main__":
    unittest.main()
