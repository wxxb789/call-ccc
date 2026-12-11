#!/usr/bin/env python3
"""Prove the carried AgentsView tree still matches its pinned revision. Offline.

Every carried file must hash to the git blob the manifest recorded for it, every tracked/untracked
non-ignored file outside the manifest must belong to a project-owned prefix, every declared deviation
must still hold what the manifest declares, and every generated build input must match both the
manifest and upstream's pinned SHA-256 (and git's index when git is available).

The working tree is hashed in both git and git-less runs so ``assume-unchanged`` / ``skip-worktree``
cannot mask edits. Carried symlinks (``120000``) accept file-form target text only when the checkout's
``core.symlinks`` (or platform default) disables symlinks, and fold ``\\`` to ``/`` only for real
symlinks on platforms whose symlink layer re-spells separators (Git for Windows). A tree git cannot
enumerate exits 2 (``INCOMPLETE``) after checking everything answerable without a file list.

Run by the gate as the required ``parity`` step (docs/harness.md); also runnable by hand:

    python3 .harness/upstream-parity.py [--root DIR] [--quiet]

Exit codes: 0 verified, 1 violation, 2 incomplete.
"""

from __future__ import annotations

import argparse
import hashlib
import re
import subprocess
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

from upstream_manifest import (  # noqa: E402
    Manifest,
    ManifestError,
    Record,
    blob_sha1,
    detect_layout,
    hashed_path,
    load_manifest,
    pinned_snapshot_sha256,
)
import upstream_parity_git as _git  # noqa: E402
from upstream_parity_git import (  # noqa: E402
    executable_bit_supported,
    platform_name,
    present,
    symlink_target,
)

ROOT = Path(__file__).resolve().parent.parent
MANIFEST_RELATIVE = Path(".harness") / "upstream-manifest.txt"
MANIFEST = ROOT / MANIFEST_RELATIVE
UPSTREAM_DOC = "docs/upstream.md"
PIN_SOURCE = Path("cmd") / "ccc" / "pin.go"
PIN_CONSTANT = re.compile(r'upstreamRevision\s*=\s*"([0-9a-f]{40})"')
PRICING_TOOL = "internal/pricing/cmd/litellm-snapshot/main.go"
PRICING_INPUT = "internal/pricing/snapshot/litellm_snapshot.json.gz"
REVISION = re.compile(r"\b[0-9a-f]{40}\b")

MAX_LISTED = 12


class Failure(Exception):
    """One parity violation, with the paths that caused it."""

    def __init__(self, summary: str, offenders: list[str]):
        super().__init__(summary)
        self.summary = summary
        self.offenders = offenders


class Incomplete(Exception):
    """Verification this host cannot complete (e.g., no git); required gate steps reject it."""

    def __init__(self, summary: str, skipped: list[str]):
        super().__init__(summary)
        self.summary = summary
        self.skipped = skipped


def git_run(root: Path, *args: str) -> bytes | None:
    return _git.git_run(root, *args, runner=subprocess)


def tree_files(root: Path) -> tuple[list[str] | None, list[str] | None]:
    return _git.tree_files(root, run_git=git_run)


def ignored_paths(root: Path, paths: list[str]) -> list[str] | None:
    return _git.ignored_paths(root, paths, runner=subprocess)


def git_config_bool(root: Path, key: str) -> tuple[bool | None, bool]:
    return _git.git_config_bool(root, key, runner=subprocess)


def git_index(root: Path) -> dict[str, tuple[str, str]] | None:
    return _git.git_index(root, run_git=git_run)


def git_modified(root: Path) -> set[str] | None:
    return _git.git_modified(root, run_git=git_run)


def symlinks_unavailable() -> bool:
    return platform_name() == "nt"


def separators_respelled() -> bool:
    return platform_name() == "nt"


def link_paths_may_be_files(root: Path, git_tree: bool) -> bool:
    """Whether a carried ``120000`` record may be a regular file holding the link's target text here."""
    value, answered = git_config_bool(root, "core.symlinks")
    if not answered and git_tree:
        raise Failure(
            "could not ask git whether this checkout creates symlinks, so a carried link's shape "
            "cannot be verified",
            ["git config --type=bool --get core.symlinks"],
        )
    if value is not None:
        return value is False
    return symlinks_unavailable()


def carried_paths(manifest: Manifest) -> list[str]:
    """Every tree-relative path this tree must hold: carried files plus stored deviations."""
    return [manifest.tree_path(record.path) for record in manifest.files] + [
        manifest.tree_path(record.path) for record in manifest.stored_deviations
    ]


def worktree_mode(root: Path, path: str, mode: str) -> tuple[str, bool]:
    """Check a carried path's owner-executable bit (S_IXUSR) on disk against git's stored mode."""
    if mode == "120000":
        return "", False
    if not executable_bit_supported():
        return "", True
    if bool((root / path).stat().st_mode & 0o100) != (mode == "100755"):
        return "mode", False
    return "", False


def worktree_state(
    root: Path, path: str, record: Record, link_files_allowed: bool
) -> tuple[str, bool, bool]:
    """Verify a carried file's working-tree copy against its manifest record.

    Returns ``(problem, mode_unverified, respelled)``. Checked even when git is present so index flags
    like ``assume-unchanged`` / ``skip-worktree`` cannot silence working-tree edits.
    """
    target = root / path
    is_link = symlink_target(root, path) is not None
    if record.mode == "120000":
        if not is_link and not (link_files_allowed and target.is_file()):
            return "shape", False, False
    elif is_link or not target.is_file():
        return "shape", False, False
    digest, size, data = hashed_path(root, path)
    respelled = False
    if digest != record.digest and is_link and separators_respelled():
        # Git for Windows rewrites '/' to '\' in symlink targets; fold only for real links there.
        if blob_sha1(data.replace(b"\\", b"/")) == record.digest:
            digest, respelled = record.digest, True
    if digest != record.digest:
        return "drifted", False, False
    if size != record.size:
        return "size", False, False
    problem, mode_unverified = worktree_mode(root, path, record.mode)
    return problem, mode_unverified, respelled


def check_files(
    root: Path, manifest: Manifest, index: dict[str, tuple[str, str]] | None,
    modified: set[str] | None, link_files_allowed: bool,
) -> tuple[int, int, int, int, int]:
    """Verify every carried file against the pin in both the working tree and git's index."""
    missing, drifted, wrong_shape, wrong_mode = [], [], [], []
    size_mismatch: list[str] = []
    mode_unverified = 0
    symlinks_hashed = 0
    link_files_seen = 0
    respelled_links = 0
    dirty: list[str] = []
    for record in manifest.files:
        path = manifest.tree_path(record.path)
        if not present(root, path):
            missing.append(path)
            continue
        problem, mode_unverified_here, respelled = worktree_state(
            root, path, record, link_files_allowed)
        if problem == "shape":
            wrong_shape.append(path)
            continue
        if problem == "drifted":
            drifted.append(path)
            continue
        if problem == "size":
            size_mismatch.append(path)
            continue
        if problem == "mode":
            wrong_mode.append(path)
            continue
        if mode_unverified_here:
            mode_unverified += 1
        if respelled:
            respelled_links += 1
        if record.mode == "120000":
            symlinks_hashed += 1
            if symlink_target(root, path) is None:
                link_files_seen += 1
        if index is None:
            continue
        mode, blob = index.get(path, ("", ""))
        if not mode:
            missing.append(path)
            continue
        if blob != record.digest:
            drifted.append(path)
            continue
        if mode != record.mode:
            wrong_mode.append(path)
            continue
        if modified is not None and path in modified and not respelled:
            dirty.append(path)
    if missing:
        raise Failure(f"{len(missing)} carried file(s) are absent", missing)
    if wrong_shape:
        raise Failure(f"{len(wrong_shape)} carried path(s) changed file type", wrong_shape)
    if drifted:
        raise Failure(
            f"{len(drifted)} carried file(s) differ from the pinned revision", drifted
        )
    if size_mismatch:
        raise Failure(f"{len(size_mismatch)} carried file(s) changed size", size_mismatch)
    if wrong_mode:
        raise Failure(
            f"{len(wrong_mode)} carried file(s) changed mode (the owner-executable bit or the file "
            f"type)",
            wrong_mode,
        )
    if dirty:
        raise Failure(
            f"{len(dirty)} carried file(s) differ from what git stores for them", dirty
        )
    return len(manifest.files), mode_unverified, symlinks_hashed, link_files_seen, respelled_links


def check_untracked(root: Path, manifest: Manifest, tracked: list[str] | None,
                    others: list[str] | None) -> int:
    """Reject any tracked or non-ignored untracked file outside the manifest and owned prefixes."""
    if tracked is None:
        return 0
    named = {manifest.tree_path(record.path) for record in manifest.records if record.kind != "owned"}
    seen = sorted(set(tracked) | set(others or []))
    unexplained = [path for path in seen if path not in named and not manifest.is_owned(path)]
    if unexplained:
        raise Failure(
            f"{len(unexplained)} file(s) are neither carried nor project-owned",
            unexplained,
        )
    return len(seen)


def check_not_ignored(root: Path, manifest: Manifest, tracked: list[str] | None) -> None:
    """Reject any carried path (including stored deviations) matched by ignore rules."""
    if tracked is None:
        return
    ignored = ignored_paths(root, carried_paths(manifest))
    if ignored is None:
        raise Failure(
            "could not ask git which carried paths are ignored, so the check cannot be completed",
            ["git check-ignore"],
        )
    if ignored:
        raise Failure(
            f"{len(ignored)} carried path(s) match this tree's ignore rules and would be skipped "
            f"by git add",
            ignored,
        )


def check_deviations(
    root: Path, manifest: Manifest, index: dict[str, tuple[str, str]] | None,
    modified: set[str] | None,
) -> tuple[list[str], list[str], list[str], int]:
    """Verify every declared deviation against both the working tree and git's index.

    Returns ``(still_differing, stored, pre_normalisation_on_disk, mode_unverified)``.
    """
    stale: list[str] = []
    notes: list[str] = []
    stored_notes: list[str] = []
    on_disk_only: list[str] = []
    dirty: list[str] = []
    wrong_mode: list[str] = []
    mode_unverified = 0
    for record in manifest.skips:
        path = manifest.tree_path(record.path)
        target = root / path
        on_disk = hashed_path(root, path) if target.is_file() or target.is_symlink() else None
        stored = index.get(path) if index is not None else None
        if stored is None and on_disk is None:
            if not record.stored_digest:
                continue
            stale.append(f"{path}: absent, but the manifest records the bytes this tree stores")
            continue
        if record.stored_digest:
            if record.stored_digest == record.digest:
                stale.append(
                    f"{path}: the stored bytes are recorded as upstream's own, so the path is "
                    f"carried, not deviated")
                continue
            if index is not None:
                if stored is None:
                    stale.append(
                        f"{path}: absent from git's index, but the manifest records the bytes "
                        f"this tree stores")
                    continue
                if stored[1] != record.stored_digest:
                    stale.append(
                        f"{path}: git stores {stored[1]}, the manifest records "
                        f"{record.stored_digest}")
                    continue
                if stored[0] != record.mode:
                    stale.append(
                        f"{path}: git stores mode {stored[0]}, the manifest records "
                        f"{record.mode}")
                    continue
                if on_disk is None:
                    stale.append(
                        f"{path}: it is carried, but the working tree holds no file at it")
                    continue
                if modified is not None and path in modified:
                    dirty.append(path)
                    continue
            elif on_disk[0] not in (record.stored_digest, record.digest):
                stale.append(
                    f"{path}: the file hashes to {on_disk[0]}, neither the bytes this tree "
                    f"stores ({record.stored_digest}) nor upstream's own ({record.digest})")
                continue
            problem, mode_unverified_here = worktree_mode(root, path, record.mode)
            if problem == "mode":
                wrong_mode.append(path)
                continue
            if mode_unverified_here:
                mode_unverified += 1
            if on_disk is not None and on_disk[0] == record.digest:
                on_disk_only.append(path)
            elif on_disk is not None and on_disk[0] != record.stored_digest:
                stale.append(
                    f"{path}: the working tree hashes to {on_disk[0]}, neither the bytes this "
                    f"tree stores ({record.stored_digest}) nor upstream's own ({record.digest})")
                continue
            stored_notes.append(path)
            continue
        if stored is not None and stored[1] == record.digest:
            stale.append(f"{path}: it holds upstream's own bytes, so the declaration is stale")
            continue
        if on_disk is not None and on_disk[0] == record.digest:
            stale.append(
                f"{path}: the working tree holds upstream's own bytes, so the declaration "
                f"is stale")
            continue
        notes.append(path)
    if wrong_mode:
        raise Failure(
            f"{len(wrong_mode)} carried path(s) changed mode (the owner-executable bit)", wrong_mode
        )
    if dirty:
        raise Failure(
            f"{len(dirty)} carried path(s) differ from what git stores for them", dirty
        )
    if stale:
        raise Failure(
            f"{len(stale)} declared deviation(s) do not hold what the manifest declares",
            stale,
        )
    return notes, stored_notes, on_disk_only, mode_unverified


def check_inputs(
    root: Path, manifest: Manifest, index: dict[str, tuple[str, str]] | None
) -> list[str]:
    """Verify generated build inputs on disk, in git's index, and against upstream's pinned SHA-256."""
    problems: list[str] = []
    for record in manifest.inputs:
        path = manifest.tree_path(record.path)
        if not present(root, path):
            problems.append(f"{path}: absent")
            continue
        data = (root / path).read_bytes()
        digest = hashlib.sha256(data).hexdigest()
        if digest != record.digest or len(data) != record.size:
            problems.append(f"{path}: hashes to {digest}, manifest says {record.digest}")
            continue
        if index is None:
            continue
        stored = index.get(path)
        if stored is None:
            problems.append(
                f"{path}: absent from git's index, so a fresh clone would not receive the "
                f"build input the carried go:embed needs (git add -f it)")
            continue
        if stored[0] != record.mode:
            problems.append(
                f"{path}: git stores mode {stored[0]}, the manifest records {record.mode}")
            continue
        blob = blob_sha1(data)
        if stored[1] != blob:
            problems.append(f"{path}: git stores {stored[1]}, its bytes hash to {blob}")
    if problems:
        raise Failure(f"{len(problems)} generated input(s) are not what this tree declares", problems)

    tool_path = manifest.tree_path(PRICING_TOOL)
    pinned = pinned_snapshot_sha256(root / tool_path)
    recorded = next((r.digest for r in manifest.inputs if r.path == PRICING_INPUT), "")
    if not pinned:
        raise Failure(
            f"{tool_path} no longer carries the pinned snapshot SHA-256 the input is verified against",
            [tool_path],
        )
    if recorded != pinned:
        raise Failure(
            f"{manifest.tree_path(PRICING_INPUT)} is recorded as {recorded} but {tool_path} pins "
            f"{pinned}",
            [manifest.tree_path(PRICING_INPUT)],
        )
    return [f"{manifest.tree_path(PRICING_INPUT)} sha256={recorded} (pinned by {tool_path})"]


def check_pin_documented(root: Path, manifest: Manifest) -> None:
    pin = manifest.header.get("pin", "")
    if not REVISION.fullmatch(pin or ""):
        raise Failure("the manifest does not record a 40-hex revision", [MANIFEST.name])
    doc = root / UPSTREAM_DOC
    if not doc.exists() or pin not in doc.read_text(encoding="utf-8"):
        raise Failure(f"{UPSTREAM_DOC} does not record the pinned revision {pin}", [UPSTREAM_DOC])


def check_layout(root: Path, manifest: Manifest) -> None:
    detected = detect_layout(root)
    if manifest.layout != detected:
        raise Failure(
            f"the manifest's layout line says {manifest.layout.spelling!r}, but this tree's own "
            f"go.mod files are {detected.spelling!r} -- the ledger and the tree disagree about where "
            f"the carried tree sits",
            [str(MANIFEST_RELATIVE)],
        )


def pin_source_path(manifest: Manifest) -> str:
    """Where the pin constant lives in this tree, in POSIX form on every platform."""
    return (Path(manifest.layout.module) / PIN_SOURCE).as_posix()


def check_reported_pin(root: Path, manifest: Manifest) -> str:
    """The revision cmd/ccc reports must match the pin."""
    pin = manifest.header["pin"]
    relative = pin_source_path(manifest)
    source = root / relative
    if not source.exists():
        raise Failure(f"{relative} is missing, so the revision the CLI reports cannot be checked",
                      [relative])
    reported = PIN_CONSTANT.search(source.read_text(encoding="utf-8"))
    if not reported:
        raise Failure(f"{relative} no longer carries a literal upstreamRevision constant",
                      [relative])
    if reported.group(1) != pin:
        raise Failure(
            f"{relative} reports {reported.group(1)} but the carried revision is {pin}",
            [relative])
    return reported.group(1)


def run(root: Path) -> list[str]:
    manifest = load_manifest(root / MANIFEST_RELATIVE)
    check_layout(root, manifest)
    check_pin_documented(root, manifest)
    reported_pin = check_reported_pin(root, manifest)
    tracked, others = tree_files(root)
    if tracked is not None and others is None:
        raise Failure(
            "could not ask git which untracked paths this tree would add, so the unexplained-file "
            "check cannot be completed",
            ["git ls-files --others --exclude-standard"],
        )
    index = git_index(root)
    if tracked is not None and index is None:
        raise Failure(
            "could not read git's index, so what a fresh clone would receive cannot be verified",
            ["git ls-files -s"],
        )
    modified = git_modified(root) if index is not None else None
    if index is not None and modified is None:
        raise Failure(
            "could not ask git which carried paths differ from what it stores for them, so the check "
            "cannot be completed",
            ["git status --porcelain"],
        )
    link_files_allowed = (
        link_paths_may_be_files(root, git_tree=tracked is not None)
        if any(record.mode == "120000" for record in manifest.files) else False
    )
    carried_checked, mode_unverified, symlinks_hashed, link_files_seen, respelled_links = check_files(
        root, manifest, index, modified, link_files_allowed)
    check_not_ignored(root, manifest, tracked)
    seen = check_untracked(root, manifest, tracked, others)
    deviations, stored, on_disk_only, stored_mode_unverified = check_deviations(
        root, manifest, index, modified)
    inputs = check_inputs(root, manifest, index)
    if tracked is None:
        raise Incomplete(
            "git could not enumerate this tree, so the checks that need a file list did not run",
            [
                "nothing git would add sits inside the tree unexplained: an unrecorded file inside "
                "the carried tree would not be listed, so it could not be caught",
                "no carried path matches this tree's ignore rules: a carried path git would skip on "
                "add would not be caught",
                "the generated build input is what git stores for it: with no index to read, the "
                "ignored snapshot's presence, mode and stored bytes were not checked",
            ],
        )

    return [
        f"pin {manifest.header['pin']} ({manifest.header.get('describe', '')})",
        f"reported by {pin_source_path(manifest)}: {reported_pin}",
        f"layout: carry root {manifest.layout.carry or '.'}, this repository's module "
        f"{manifest.layout.module}"
        + ("" if manifest.layout.carry
           else " (root layout: carried records name this tree's own paths)"),
        f"carried: {carried_checked} file(s) identical to the pinned revision"
        + ("" if index is None else " (compared through git's own object store)"),
        f"deviations: {len(manifest.skips)} upstream path(s) declared "
        f"({len(stored)} of them carried with the bytes this tree stores)"
        f" + {len(manifest.inputs)} generated input(s), all present as declared",
        f"owned: {len(manifest.owned)} project-owned prefix(es)"
        + (", plus the carry directory's own boundary" if manifest.layout.carry else "")
        + f"; files seen by git: {seen}",
        f"inputs: {'; '.join(inputs)}",
    ] + (
        [f"symlinks hashed by their link target: {symlinks_hashed}"] if symlinks_hashed else []
    ) + (
        [
            f"carried link(s) held as a file with the link's target text: {link_files_seen} "
            f"(this checkout does not create symlinks)"
        ]
        if link_files_seen else []
    ) + (
        [
            f"carried link(s) matched in this platform's own spelling: {respelled_links} "
            f"(its symlink layer stores a link's target with backslashes, so the pin's target was "
            f"folded to compare; git's own working-tree comparison of those links is the same "
            f"spelling, and their index entries are still the pin's)"
        ]
        if respelled_links else []
    ) + (
        [
            f"owner-executable bits not verified for {mode_unverified + stored_mode_unverified} "
            f"file(s): this platform has no POSIX mode bits"
        ]
        if mode_unverified + stored_mode_unverified else []
    ) + (
        [
            "declared deviations still differ from upstream: {listed}{more}".format(
                listed=" ".join(deviations[:MAX_LISTED]),
                more=" …" if len(deviations) > MAX_LISTED else "",
            )
        ]
        if deviations else []
    ) + (
        [
            "declared stored bytes verified: {listed}{more}".format(
                listed=" ".join(stored[:MAX_LISTED]),
                more=" …" if len(stored) > MAX_LISTED else "",
            )
        ]
        if stored else []
    ) + (
        [
            "working tree still holds upstream's pre-normalisation bytes for: {listed}{more} "
            "(git stores the declared bytes; a checkout writes those)".format(
                listed=" ".join(on_disk_only[:MAX_LISTED]),
                more=" …" if len(on_disk_only) > MAX_LISTED else "",
            )
        ]
        if on_disk_only else []
    )


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--root", type=Path, default=ROOT, help="tree to check (default: this repo)")
    parser.add_argument("--quiet", action="store_true", help="print nothing when the check passes")
    args = parser.parse_args(argv)

    try:
        lines = run(args.root.resolve())
    except ManifestError as broken:
        print(f"parity: FAIL — {MANIFEST.name} is malformed: {broken}")
        return 1
    except Failure as failure:
        print(f"parity: FAIL — {failure.summary}")
        for offender in failure.offenders[:MAX_LISTED]:
            print(f"  {offender}")
        if len(failure.offenders) > MAX_LISTED:
            print(f"  … and {len(failure.offenders) - MAX_LISTED} more")
        return 1
    except Incomplete as incomplete:
        print(f"parity: INCOMPLETE — {incomplete.summary}")
        for skipped in incomplete.skipped:
            print(f"  not checked: {skipped}")
        print("  the gate's parity step is required and rejects this: an unverified tree is not a pass")
        return 2
    if not args.quiet:
        for line in lines:
            print(line)
    return 0


if __name__ == "__main__":
    sys.exit(main())
