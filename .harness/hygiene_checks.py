"""Repository source-hygiene guards for `.harness/gate.py` (stdlib only).

Houses the three owned-file hygiene checks so `gate.py` stays concise:
  - `check_source_loc`: <= 1,000 LOC guard on tracked owned hand-written source files.
  - `check_eol_hygiene`: LF-only / no-CR guard via `git ls-files --eol` on tracked owned files.
  - `check_ruff`: Python static lint (`ruff check`) on `.harness/*.py` and `.harness/lib/*.py`.

Carried upstream `agentsview/` files are skipped via `.harness/upstream-manifest.txt`.
"""

from __future__ import annotations

import os
import shutil
import subprocess
from collections.abc import Callable
from pathlib import Path

from upstream_manifest import Manifest, ManifestError, load_manifest

PASS, FAIL, SKIP = "PASS", "FAIL", "SKIP"

MAX_SOURCE_LOC = 1000

#: Extensions of tracked owned hand-written source files subject to the <= 1,000 LOC guard.
SOURCE_LOC_EXTENSIONS = frozenset({
    ".go",
    ".py",
    ".ts",
    ".tsx",
    ".js",
    ".jsx",
    ".mjs",
    ".cjs",
    ".sh",
    ".bash",
    ".ps1",
    ".yml",
    ".yaml",
})

#: Exact filenames (case-sensitive) always treated as hand-written source files.
SOURCE_LOC_NAMES = frozenset({"Dockerfile", "Makefile", "Justfile"})

#: Generated / lock / fixture filenames or suffixes excluded from the LOC guard.
_GENERATED_MARKERS = (
    ".gen.",
    ".generated.",
    ".pb.go",
    "_generated.go",
    "_string.go",
    ".min.js",
    ".min.css",
)
_EXCLUDED_LOC_NAMES = frozenset({
    "package-lock.json",
    "pnpm-lock.yaml",
    "yarn.lock",
    "bun.lock",
    "bun.lockb",
    "uv.lock",
    "packages.lock.json",
    "Cargo.lock",
    "go.sum",
    "go.mod",
    "upstream-manifest.txt",
    "oracle-lock.txt",
})
_GENERATED_HEADER_MARKERS = (
    b"Code generated",
    b"DO NOT EDIT",
    b"@generated",
)

#: Ruff rules checked on `.harness/*.py` and `.harness/lib/*.py`.
RUFF_SELECT = "E,F,W"
RUFF_IGNORE = "E501"
RUFF_PIN = "ruff==0.15.6"

RunFn = Callable[..., subprocess.CompletedProcess]


def _load_manifest_safe(root: Path) -> Manifest | None:
    manifest_path = root / ".harness" / "upstream-manifest.txt"
    try:
        return load_manifest(manifest_path)
    except (OSError, ManifestError):
        return None


def _tracked_files(root: Path, run_fn: RunFn) -> list[str]:
    """Return tracked repo-relative POSIX paths (falling back to a tree walk without git)."""
    proc = run_fn(["git", "ls-files", "-z"], cwd=root)
    if proc.returncode == 0:
        return [entry for entry in (proc.stdout or "").split("\0") if entry]
    return sorted(
        p.relative_to(root).as_posix()
        for p in root.rglob("*")
        if p.is_file() and ".git" not in p.relative_to(root).parts
    )


def _is_ci() -> bool:
    return os.environ.get("CI", "").strip().lower() in {"1", "true", "yes"}


def is_handwritten_source(rel: str) -> bool:
    """True iff `rel` is a hand-written source/CI/Docker file subject to the LOC guard."""
    parts = Path(rel).parts
    if not parts:
        return False
    name = parts[-1]
    if name in _EXCLUDED_LOC_NAMES:
        return False
    if "testdata" in parts or "fixtures" in parts or "vendor" in parts:
        return False
    if any(marker in name for marker in _GENERATED_MARKERS):
        return False
    if name in SOURCE_LOC_NAMES or name.startswith("Dockerfile."):
        return True
    suffix = Path(name).suffix.lower()
    if suffix in (".yml", ".yaml"):
        # Cover CI workflows (.github/workflows/*.yml) and compose files, plus other owned YAML.
        return True
    return suffix in SOURCE_LOC_EXTENSIONS


def _is_generated_content(raw: bytes) -> bool:
    head = b"\n".join(raw.splitlines()[:5])
    return any(marker in head for marker in _GENERATED_HEADER_MARKERS)


def check_source_loc(
    root: Path,
    run_fn: RunFn,
    max_loc: int = MAX_SOURCE_LOC,
) -> tuple[str, str]:
    """Enforce `<= max_loc` lines on tracked owned hand-written source files.

    Skips carried upstream `agentsview/` files via `.harness/upstream-manifest.txt`,
    generated files, lockfiles, fixtures, and binary files.
    """
    manifest = _load_manifest_safe(root)
    tracked = _tracked_files(root, run_fn)
    owned = [rel for rel in tracked if manifest is None or manifest.is_owned(rel)]
    candidates = [rel for rel in owned if is_handwritten_source(rel)]
    if not candidates:
        return SKIP, "no tracked owned hand-written source files in this tree"

    checked = 0
    violations: list[tuple[int, str]] = []
    for rel in candidates:
        path = root / rel
        if not path.is_file() or path.is_symlink():
            continue
        try:
            raw = path.read_bytes()
        except OSError:
            continue
        if b"\x00" in raw[:8192]:
            continue
        if _is_generated_content(raw):
            continue
        checked += 1
        loc = len(raw.splitlines())
        if loc > max_loc:
            violations.append((loc, rel))

    if violations:
        violations.sort(key=lambda item: (-item[0], item[1]))
        shown = "\n".join(f"  {rel}: {loc} LOC (limit {max_loc})" for loc, rel in violations[:25])
        more = f"\n… and {len(violations) - 25} more" if len(violations) > 25 else ""
        return FAIL, f"{len(violations)} owned source file(s) exceed {max_loc} LOC:\n{shown}{more}"
    return PASS, f"{checked} tracked owned source file(s) <= {max_loc} LOC"


def parse_git_eol_line(line: str) -> tuple[str, str, str] | None:
    """Parse one `git ls-files --eol` line into `(index_eol, worktree_eol, rel_path)`."""
    if "\t" not in line:
        return None
    meta, rel = line.split("\t", 1)
    tokens = meta.split()
    if len(tokens) < 2:
        return None
    return tokens[0], tokens[1], rel


def check_eol_hygiene(root: Path, run_fn: RunFn) -> tuple[str, str]:
    """Enforce LF-only index/working-tree line endings on tracked owned text files.

    Uses `git ls-files --eol` (`i/lf` + CR check) when git is available, skipping carried
    upstream `agentsview/` files via `.harness/upstream-manifest.txt` and binary files.
    Falls back to a direct raw-byte CR check on non-git trees.
    """
    manifest = _load_manifest_safe(root)
    proc = run_fn(["git", "ls-files", "--eol"], cwd=root)
    findings: list[str] = []
    checked = 0

    if proc.returncode == 0:
        for line in (proc.stdout or "").splitlines():
            parsed = parse_git_eol_line(line)
            if parsed is None:
                continue
            i_eol, w_eol, rel = parsed
            if manifest is not None and not manifest.is_owned(rel):
                continue
            if i_eol in ("i/-text", "i/"):
                continue
            path = root / rel
            if not path.is_file() or path.is_symlink():
                continue
            checked += 1
            if i_eol not in ("i/lf", "i/none"):
                findings.append(f"{rel}: index EOL is {i_eol} (expected i/lf)")
                continue
            if w_eol not in ("w/lf", "w/none", "w/-text", "w/"):
                findings.append(f"{rel}: working-tree EOL is {w_eol} (expected w/lf)")
                continue
            try:
                raw = path.read_bytes()
            except OSError:
                continue
            if b"\x00" in raw[:8192]:
                continue
            if b"\r" in raw:
                findings.append(f"{rel}: contains CR (0x0d) byte(s)")
    else:
        rel_paths = sorted(
            p.relative_to(root).as_posix()
            for p in root.rglob("*")
            if p.is_file() and not p.is_symlink() and ".git" not in p.relative_to(root).parts
        )
        for rel in rel_paths:
            if manifest is not None and not manifest.is_owned(rel):
                continue
            path = root / rel
            try:
                raw = path.read_bytes()
            except OSError:
                continue
            if b"\x00" in raw[:8192]:
                continue
            checked += 1
            if b"\r" in raw:
                findings.append(f"{rel}: contains CR (0x0d) byte(s)")

    if checked == 0:
        return SKIP, "no tracked owned text files in this tree"
    if findings:
        shown = "\n".join(f"  {item}" for item in findings[:25])
        more = f"\n… and {len(findings) - 25} more" if len(findings) > 25 else ""
        return FAIL, f"{len(findings)} EOL hygiene finding(s):\n{shown}{more}"
    return PASS, f"{checked} tracked owned text file(s) LF-clean"


def _ruff_targets(root: Path) -> list[str]:
    """Return `.harness/*.py` and `.harness/lib/*.py` relative paths (excluding `.harness/tests/`)."""
    harness_dir = root / ".harness"
    if not harness_dir.is_dir():
        return []
    targets: list[str] = []
    for path in sorted(harness_dir.glob("*.py")):
        if path.is_file():
            targets.append(path.relative_to(root).as_posix())
    lib_dir = harness_dir / "lib"
    if lib_dir.is_dir():
        for path in sorted(lib_dir.glob("*.py")):
            if path.is_file():
                targets.append(path.relative_to(root).as_posix())
    return targets


def check_ruff(root: Path, run_fn: RunFn) -> tuple[str, str]:
    """Run `ruff check` on `.harness/*.py` and `.harness/lib/*.py`."""
    targets = _ruff_targets(root)
    if not targets:
        return SKIP, "no .harness/*.py files in this tree"

    ruff_args = [
        "check",
        "--isolated",
        "--select", RUFF_SELECT,
        "--ignore", RUFF_IGNORE,
        "--no-cache",
        *targets,
    ]
    ruff_bin = shutil.which("ruff")
    uv_bin = shutil.which("uv")
    env: dict[str, str] | None = None
    if ruff_bin:
        cmd = ["ruff", *ruff_args]
    elif uv_bin:
        cmd = ["uv", "run", "--no-project", "--with", RUFF_PIN, "ruff", *ruff_args]
        env = {
            "DOTFILES_PACKAGE_FEEDS": "public",
            "UV_DEFAULT_INDEX": "https://pypi.org/simple",
        }
    else:
        if _is_ci():
            return FAIL, "ruff not installed on CI host (CI=true requires ruff)"
        return SKIP, "ruff not installed on this host (CI installs it)"

    proc = run_fn(cmd, env=env, cwd=root, timeout=300)
    output = ((proc.stdout or "") + ("\n" + proc.stderr if proc.stderr else "")).strip()
    if proc.returncode == 0:
        return PASS, f"{len(targets)} .harness/*.py file(s) ruff-clean"
    snippet = output if len(output) <= 2000 else "…\n" + output[-2000:]
    return FAIL, f"ruff check -> rc={proc.returncode}:\n{snippet}"
