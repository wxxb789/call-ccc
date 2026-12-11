"""Subprocess plumbing shared by call/ccc harness scripts (stdlib only).

Windows rules honored here: argv arrays only (never a shell), PATHEXT-aware
executable resolution, explicit refusal of Windows ``.cmd``/``.bat`` shims,
temp-file stdio capture (preventing grandchild pipe-inheritance hangs on
timeout), bounded 0.25s polling so Ctrl-C stays responsive, process-tree kill
with ``taskkill /PID <pid> /T /F``, ``CREATE_NO_WINDOW | CREATE_NEW_PROCESS_GROUP``,
and explicit UTF-8 decoding with CRLF->LF normalization.
"""

from __future__ import annotations

import os
import shutil
import signal
import subprocess
import sys
import tempfile
import threading
import time
from collections.abc import Mapping, Sequence
from dataclasses import dataclass
from pathlib import Path

DEFAULT_CMD_TIMEOUT_SECS = 300.0
WAIT_POLL_INTERVAL_SECS = 0.25
MAX_CAPTURE_BYTES = 1 * 1024 * 1024
PATHEXT_FALLBACK = (".com", ".exe", ".bat", ".cmd")

_ACTIVE_LOCK = threading.Lock()
_ACTIVE_PROCS: set[subprocess.Popen[bytes]] = set()


@dataclass(frozen=True)
class CmdOutcome:
    returncode: int | None
    stdout: str
    stderr: str
    setup_error: bool = False
    timed_out: bool = False
    timeout_detail: str = ""
    truncated: bool = False


def is_windows_host() -> bool:
    """True iff the actual OS kernel is Windows (unaffected by simulated ``sys.platform``)."""
    return os.name == "nt"


def creation_flags() -> int:
    """Windows creation flags on a real Windows host, 0 on POSIX (even if ``sys.platform`` is patched)."""
    if not is_windows_host():
        return 0
    return (
        getattr(subprocess, "CREATE_NO_WINDOW", 0)
        | getattr(subprocess, "CREATE_NEW_PROCESS_GROUP", 0)
    )


def no_window_flag() -> int:
    """``CREATE_NO_WINDOW`` on a real Windows host, 0 on POSIX."""
    if not is_windows_host():
        return 0
    return getattr(subprocess, "CREATE_NO_WINDOW", 0)


def canonical_path(path: str | os.PathLike[str]) -> str:
    """Resolve 8.3 short names, junctions and ``..`` before any comparison."""
    return os.path.realpath(os.fspath(path))


def _pathext_suffixes() -> tuple[str, ...]:
    suffixes = tuple(
        suffix.lower()
        for suffix in os.environ.get("PATHEXT", "").split(os.pathsep)
        if suffix
    )
    return suffixes or PATHEXT_FALLBACK


def _resolve_explicit_path(name: str) -> str | None:
    # Use abspath (not realpath/resolve) so Python venv symlinks keep pyvenv.cfg intact.
    if os.path.isfile(name):
        return os.path.abspath(name)
    if not is_windows_host() or os.path.splitext(name)[1]:
        return None
    for suffix in _pathext_suffixes():
        candidate = name + suffix
        if os.path.isfile(candidate):
            return os.path.abspath(candidate)
    return None


def resolve_executable(name: str, path_env: str | None = None) -> str | None:
    """Resolve via PATHEXT search (``shutil.which``) without dereferencing venv symlinks."""
    if os.path.dirname(name):
        return _resolve_explicit_path(name)
    found = shutil.which(name, path=path_env)
    return os.path.abspath(found) if found else None


def normalize_text(text: str) -> str:
    return text.replace("\r\n", "\n").replace("\r", "\n")


def normalize_lines(text: str) -> list[str]:
    return [line for line in normalize_text(text).split("\n") if line.strip()]


def terminate_process_tree(proc: subprocess.Popen[bytes]) -> None:
    if is_windows_host():
        taskkill = shutil.which("taskkill")
        if taskkill is not None:
            try:
                subprocess.run(
                    [taskkill, "/PID", str(proc.pid), "/T", "/F"],
                    stdout=subprocess.DEVNULL,
                    stderr=subprocess.DEVNULL,
                    timeout=10,
                    creationflags=no_window_flag(),
                )
            except (OSError, subprocess.TimeoutExpired):
                pass
        try:
            proc.kill()
        except OSError:
            pass
    else:
        try:
            os.killpg(proc.pid, signal.SIGKILL)
        except OSError:
            try:
                proc.kill()
            except OSError:
                pass
    try:
        proc.wait(timeout=5)
    except subprocess.TimeoutExpired:
        pass


def terminate_active_processes() -> None:
    """Best-effort tree termination for every child currently tracked by ``run_cmd``."""
    with _ACTIVE_LOCK:
        procs = list(_ACTIVE_PROCS)
    for proc in procs:
        terminate_process_tree(proc)


def _read_temp_output(path: Path, max_output_bytes: int | None = MAX_CAPTURE_BYTES) -> tuple[str, bool]:
    size = path.stat().st_size
    with path.open("rb") as handle:
        if max_output_bytes is not None and size > max_output_bytes:
            half = max_output_bytes // 2
            head = handle.read(half) if half > 0 else b""
            if half > 0:
                handle.seek(-half, os.SEEK_END)
                tail_bytes = handle.read(half)
            else:
                tail_bytes = b""
            elided = size - len(head) - len(tail_bytes)
            marker = f"\n[... {elided} bytes elided ...]\n"
            text = (
                head.decode("utf-8", errors="replace")
                + marker
                + tail_bytes.decode("utf-8", errors="replace")
            )
            return normalize_text(text), True
        return normalize_text(handle.read().decode("utf-8", errors="replace")), False


def _wait_for_process(
    proc: subprocess.Popen[bytes], cmd: Sequence[str], timeout: float
) -> int:
    deadline = time.monotonic() + timeout
    while True:
        remaining = deadline - time.monotonic()
        if remaining <= 0:
            rc = proc.poll()
            if rc is not None:
                return rc
            raise subprocess.TimeoutExpired(cmd, timeout)
        try:
            return proc.wait(timeout=min(WAIT_POLL_INTERVAL_SECS, remaining))
        except subprocess.TimeoutExpired:
            if time.monotonic() >= deadline:
                raise subprocess.TimeoutExpired(cmd, timeout) from None


def run_cmd(
    argv: Sequence[str],
    cwd: Path,
    *,
    env: Mapping[str, str] | None = None,
    timeout: float = DEFAULT_CMD_TIMEOUT_SECS,
    max_output_bytes: int | None = MAX_CAPTURE_BYTES,
) -> CmdOutcome:
    if not argv:
        return CmdOutcome(None, "", "empty command argv", setup_error=True)

    cwd = Path(canonical_path(cwd))
    path_env = env.get("PATH") if env is not None else None
    executable = resolve_executable(argv[0], path_env=path_env)
    if executable is None:
        return CmdOutcome(
            127,
            "",
            f"{argv[0]}: executable not found on PATH\n",
            setup_error=True,
        )

    if (is_windows_host() or sys.platform == "win32") and Path(executable).suffix.lower() in (".cmd", ".bat"):
        return CmdOutcome(
            126,
            "",
            f"{argv[0]}: refusing Windows batch shim without shell: {executable}\n",
            setup_error=True,
        )

    cmd = [executable, *argv[1:]]
    with tempfile.TemporaryDirectory(
        prefix="ccc-proc-", ignore_cleanup_errors=True
    ) as tmpdir:
        out_path = Path(tmpdir) / "stdout.txt"
        err_path = Path(tmpdir) / "stderr.txt"
        try:
            with out_path.open("wb") as out_f, err_path.open("wb") as err_f:
                popen_kwargs: dict[str, object] = {
                    "cwd": str(cwd),
                    "stdin": subprocess.DEVNULL,
                    "stdout": out_f,
                    "stderr": err_f,
                }
                if env is not None:
                    popen_kwargs["env"] = dict(env)
                if is_windows_host():
                    popen_kwargs["creationflags"] = creation_flags()
                else:
                    popen_kwargs["start_new_session"] = True
                proc = subprocess.Popen(cmd, **popen_kwargs)  # type: ignore[arg-type]
                with _ACTIVE_LOCK:
                    _ACTIVE_PROCS.add(proc)
                try:
                    rc = _wait_for_process(proc, cmd, timeout)
                except subprocess.TimeoutExpired:
                    terminate_process_tree(proc)
                    timeout_msg = f"command timed out after {timeout:g}s: {argv[0]}"
                    try:
                        stdout, out_trunc = _read_temp_output(out_path, max_output_bytes)
                        stderr, err_trunc = _read_temp_output(err_path, max_output_bytes)
                    except OSError as read_exc:
                        stdout = ""
                        stderr = f"failed to read output after timeout: {read_exc}"
                        out_trunc = err_trunc = False
                    combined_err = f"{timeout_msg}\n{stderr}".strip()
                    return CmdOutcome(
                        -1,
                        stdout,
                        combined_err,
                        timed_out=True,
                        timeout_detail=timeout_msg,
                        truncated=out_trunc or err_trunc,
                    )
                except KeyboardInterrupt:
                    terminate_process_tree(proc)
                    raise
                finally:
                    with _ACTIVE_LOCK:
                        _ACTIVE_PROCS.discard(proc)
        except FileNotFoundError as exc:
            return CmdOutcome(127, "", f"{argv[0]}: {exc}\n", setup_error=True)
        except OSError as exc:
            return CmdOutcome(126, "", f"{argv[0]}: {exc}\n", setup_error=True)
        try:
            stdout, out_trunc = _read_temp_output(out_path, max_output_bytes)
            stderr, err_trunc = _read_temp_output(err_path, max_output_bytes)
        except OSError as exc:
            return CmdOutcome(
                126,
                "",
                f"{argv[0]}: failed to read captured output: {exc}\n",
                setup_error=True,
            )
        return CmdOutcome(rc, stdout, stderr, truncated=out_trunc or err_trunc)
