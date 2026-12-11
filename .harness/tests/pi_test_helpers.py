"""Shared constants and helpers for Pi native-check tests."""

from __future__ import annotations

import contextlib
import io
import shlex
from pathlib import Path, PureWindowsPath

from native_test_helpers import (
    TURN_OUTPUT_MARKER,
    load_harness_module,
    render_shell_invocation,
)

SCRIPTS = Path(__file__).resolve().parents[1]

SESSION = "01a1e225-a986-7372-bf0f-2c51da684752"
OTHER_SESSION = "00000000-0000-0000-0000-000000000000"
PI = "pi"
PI_HOME_ENV = "PI_CODING_AGENT_DIR"

RESUME_ARGUMENTS = [PI, "--session", SESSION]
EXEC_RESUME_ARGUMENTS = [PI, "--session", SESSION, "--", "<prompt>"]

RENDERINGS = (
    ("workspace", "pi-home"),
    ("work space", "pi home"),
    (r"C:\code\a b", r"C:\Users\a b\.pi"),
    ("it's dir", "it's home"),
)

PATH_FLAVOURS = (Path, PureWindowsPath)
RESUME_CHECK = "the printed resume_command reads as a POSIX shell line naming the session"
EXEC_RESUME_CHECK = "the printed exec_resume_command reads as a POSIX shell line naming the session"
MISSING_TARGET_CHECK = "the target harness (claude) is installed"


def load_native_check():
    return load_harness_module("shipped_pi_native_check", "pi-native-check.py")


NATIVE_CHECK = load_native_check()


def invocation(cwd, home, home_env: str, arguments: list[str],
               session_dir_env: str | None = None, session_dir: str | None = None) -> str:
    return render_shell_invocation(
        cwd, home, home_env, arguments,
        session_dir_env=session_dir_env, session_dir=session_dir,
        cd_word=NATIVE_CHECK.CD_WORD, operator_word=NATIVE_CHECK.OPERATOR_WORD,
    )


def invocation_states(target: dict, target_provider: str = "pi", *, workspace="workspace",
                      home="pi-home") -> dict[str, str]:
    before = len(NATIVE_CHECK.RESULTS)
    with contextlib.redirect_stdout(io.StringIO()):
        NATIVE_CHECK._check_invocation(target, target_provider, workspace, home)
    states = {name: state for name, state, _ in NATIVE_CHECK.RESULTS[before:]}
    del NATIVE_CHECK.RESULTS[before:]
    return states
