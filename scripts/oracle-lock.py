#!/usr/bin/env python3
"""Refuse a tree whose frozen 0009a oracle moved. Offline; one manifest beside this script.

Goal 0009a froze `ccc/internal/ccc/oracle_test.go` and `ccc/internal/ccc/testdata/oracle/` as read-only
for the rest of goal 0009, and goal 0009f makes that rule mechanical: `scripts/oracle-lock.txt` records
the SHA-256 of every frozen file, and this check re-derives each one. A changed, missing, added, symlinked
or uncovered file -- and a manifest entry outside the frozen set -- prints a receipt naming the path (and,
for a moved file, the recorded and actual digests), and exits 1.

The lock's limit is stated rather than implied: the bytes can be moved by editing this checker, the gate's
step, `scripts/gate-required.txt` or the manifest in the same change, so the lock makes a move visible in
review or in the gate's `partial` verdict, not impossible. That is the same shape as `upstream-parity.py`'s
manifest, and the reason the manifest is a separate, reviewable diff.

Run by the gate as the required `oraclelock` step (docs/harness.md); also runnable by hand:

    python3 scripts/oracle-lock.py [--root DIR]

Exit codes: 0 every frozen byte matches the lock, 1 the lock is violated or unreadable.
"""

from __future__ import annotations

import argparse
import hashlib
import sys
from pathlib import Path, PurePosixPath

ROOT = Path(__file__).resolve().parent.parent
MANIFEST = Path("scripts") / "oracle-lock.txt"
FROZEN_FILES = ("ccc/internal/ccc/oracle_test.go",)
FROZEN_DIRS = ("ccc/internal/ccc/testdata/oracle",)
HEX = frozenset("0123456789abcdef")


class LockError(Exception):
    """The lock itself cannot be read, so nothing about the tree can be answered."""


class Failure(Exception):
    def __init__(self, offenders: list[str]) -> None:
        super().__init__("the frozen oracle moved")
        self.offenders = offenders


def digest(path: Path) -> str:
    try:
        data = path.read_bytes()
    except OSError as broken:
        raise LockError(f"{path} cannot be read: {broken}") from broken
    return hashlib.sha256(data).hexdigest()


def inside_frozen(relative: str) -> bool:
    canonical = PurePosixPath(relative)
    if "\\" in relative or canonical.as_posix() != relative or ".." in canonical.parts:
        return False
    return relative in FROZEN_FILES or relative.startswith(
        tuple(directory + "/" for directory in FROZEN_DIRS)
    )


def frozen_paths(root: Path) -> list[str]:
    found = [
        relative for relative in FROZEN_FILES
        if (root / relative).exists() or (root / relative).is_symlink()
    ]
    for relative in FROZEN_DIRS:
        directory = root / relative
        if directory.is_dir():
            found.extend(
                path.relative_to(root).as_posix() for path in sorted(directory.rglob("*"))
                if path.is_file() or path.is_symlink()
            )
    return sorted(found)


def read_lock(path: Path) -> dict[str, str]:
    if not path.is_file():
        raise LockError(f"{path} is missing: the frozen oracle has no recorded bytes")
    try:
        text = path.read_text(encoding="utf-8")
    except (OSError, UnicodeDecodeError) as broken:
        raise LockError(f"{path} cannot be read: {broken}") from broken
    entries: dict[str, str] = {}
    for number, line in enumerate(text.splitlines(), start=1):
        text = line.split("#", 1)[0].strip()
        if not text:
            continue
        parts = text.split()
        if len(parts) != 2:
            raise LockError(f"{path}:{number}: expected `<sha256> <path>`, got {line!r}")
        recorded, relative = parts
        if len(recorded) != 64 or not set(recorded) <= HEX:
            raise LockError(f"{path}:{number}: {recorded!r} is not a SHA-256 digest")
        if relative in entries:
            raise LockError(f"{path}:{number}: {relative} is listed twice")
        entries[relative] = recorded
    if not entries:
        raise LockError(f"{path} records no frozen path")
    return entries


def run(root: Path) -> str:
    locked = read_lock(root / MANIFEST)
    on_disk = frozen_paths(root)

    offenders = [
        f"outside: {relative} is recorded but is not a frozen path" for relative in sorted(locked)
        if not inside_frozen(relative)
    ]
    covered = {relative: recorded for relative, recorded in locked.items() if inside_frozen(relative)}
    for relative in sorted(set(covered) - set(on_disk)):
        offenders.append(
            f"missing: {relative} is recorded with sha256 {covered[relative]} but is not in the tree"
        )
    for relative in sorted(set(on_disk) - set(covered)):
        offenders.append(
            f"uncovered: {relative} is inside the frozen set but the lock records nothing for it"
        )
    for relative in sorted(set(covered) & set(on_disk)):
        path = root / relative
        if path.is_symlink():
            offenders.append(f"symlink: {relative} must be a regular file, not a symlink")
            continue
        actual = digest(path)
        if actual != covered[relative]:
            offenders.append(f"moved: {relative} recorded sha256 {covered[relative]}, actual {actual}")
    if offenders:
        raise Failure(offenders)
    return f"{len(on_disk)} frozen file(s) match {MANIFEST.as_posix()}"


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--root", type=Path, default=ROOT, help="tree to check (default: this repo)")
    args = parser.parse_args(argv)

    try:
        summary = run(args.root.resolve())
    except LockError as broken:
        print(f"oracle-lock: FAIL — {broken}")
        return 1
    except Failure as failure:
        print("oracle-lock: FAIL — the frozen 0009a oracle moved, or its lock no longer covers it")
        for offender in failure.offenders:
            print(f"  {offender}")
        print(
            "  the frozen oracle is read-only for goal 0009 (docs/goals/archive/0009a-native-oracle.md); "
            "moving a byte is a deliberate, disclosed act that rewrites scripts/oracle-lock.txt in the "
            "same change"
        )
        return 1
    print(f"oracle-lock: PASS — {summary}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
