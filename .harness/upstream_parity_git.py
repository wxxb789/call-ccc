"""Git-query and OS-probe helpers for ``.harness/upstream-parity.py``.

Git-query functions accept injected ``runner`` / ``run_git`` callables so tests that patch
``subprocess`` or git helpers on ``upstream-parity.py`` intercept queries without an external git
binary. Leaf OS probes (``platform_name``, ``symlink_target``, ``executable_bit_supported``) are
imported directly by ``upstream-parity.py`` and patched there when tests exercise alternate platforms.
"""

from __future__ import annotations

import os
import subprocess
from pathlib import Path
from typing import Callable


def decode_paths(raw: bytes) -> list[str]:
    return [entry for entry in raw.decode("utf-8", "surrogateescape").split("\0") if entry]


def git_run(root: Path, *args: str, runner=subprocess) -> bytes | None:
    """Run one git query in a tree, or answer None when git cannot be asked at all."""
    try:
        proc = runner.run(["git", "-C", str(root), *args], capture_output=True, check=False)
    except OSError:
        return None
    if proc.returncode != 0:
        return None
    return proc.stdout


def tree_files(root: Path, run_git: Callable[..., bytes | None] = git_run) -> tuple[list[str] | None, list[str] | None]:
    """Paths git knows about: ``(tracked, present but untracked and not ignored)``."""
    tracked = run_git(root, "ls-files", "-z")
    if tracked is None:
        return None, None
    others = run_git(root, "ls-files", "-z", "--others", "--exclude-standard")
    return decode_paths(tracked), (None if others is None else decode_paths(others))


def ignored_paths(root: Path, paths: list[str], runner=subprocess) -> list[str] | None:
    """The subset of ``paths`` git would skip when adding untracked files, or None if unaskable."""
    if not paths:
        return []
    try:
        proc = runner.run(
            ["git", "-C", str(root), "check-ignore", "-z", "--stdin", "--no-index"],
            input="\0".join(paths).encode("utf-8", "surrogateescape"),
            capture_output=True,
            check=False,
        )
    except OSError:
        return None
    if proc.returncode not in (0, 1):  # 1 means "nothing ignored", which is the good answer
        return None
    return decode_paths(proc.stdout)


def git_config_bool(root: Path, key: str, runner=subprocess) -> tuple[bool | None, bool]:
    """The boolean git records for ``key`` in a tree, and whether git answered at all.

    Exit 1 with no output means unset (``(None, True)``); any other error is ``(None, False)``.
    """
    try:
        proc = runner.run(
            ["git", "-C", str(root), "config", "--type=bool", "--get", key],
            capture_output=True,
            check=False,
        )
    except OSError:
        return None, False
    if proc.returncode == 0:
        answer = proc.stdout.strip().decode("utf-8", "surrogateescape").lower()
        if answer in ("true", "false"):
            return answer == "true", True
        return None, False
    if proc.returncode == 1 and not proc.stdout.strip():
        return None, True
    return None, False


def git_index(root: Path, run_git: Callable[..., bytes | None] = git_run) -> dict[str, tuple[str, str]] | None:
    """``path -> (mode, blob)`` for everything git has staged or committed, or None without git."""
    raw = run_git(root, "ls-files", "-s", "-z")
    if raw is None:
        return None
    index: dict[str, tuple[str, str]] = {}
    for entry in raw.decode("utf-8", "surrogateescape").split("\0"):
        if not entry or "\t" not in entry:
            continue
        meta, _, path = entry.partition("\t")
        parts = meta.split()
        if len(parts) != 3 or parts[2] != "0":
            continue
        index[path] = (parts[0], parts[1])
    return index


def git_modified(root: Path, run_git: Callable[..., bytes | None] = git_run) -> set[str] | None:
    """Paths whose *working-tree* content differs from the index (porcelain col 2), or None."""
    raw = run_git(root, "status", "--porcelain", "-z", "--untracked-files=no")
    if raw is None:
        return None
    modified: set[str] = set()
    for token in raw.decode("utf-8", "surrogateescape").split("\0"):
        if len(token) < 4:
            continue
        status, path = token[:2], token[3:]
        if status[1] != " ":
            modified.add(path)
    return modified


def platform_name() -> str:
    """The platform this process runs on, as ``os.name`` spells it (``posix``, ``nt``)."""
    return os.name


def symlink_target(root: Path, path: str) -> str | None:
    """The target text a carried path holds when it is a symlink, else ``None``."""
    target = root / path
    if not target.is_symlink():
        return None
    return os.readlink(target)


def executable_bit_supported() -> bool:
    """Whether this filesystem reports POSIX mode bits (Windows always answers 0 for st_mode & 0o100)."""
    return os.name != "nt"


def present(root: Path, path: str) -> bool:
    target = root / path
    return target.exists() or target.is_symlink()
