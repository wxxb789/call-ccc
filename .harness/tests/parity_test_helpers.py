"""Shared throw-away parity tree fixtures and helpers for upstream parity tests."""

from __future__ import annotations

import hashlib
import importlib.util
import io
import os
import re
import shutil
import subprocess
import sys
import tempfile
import unittest
from contextlib import redirect_stdout
from pathlib import Path, PureWindowsPath
from unittest import mock


SCRIPTS = Path(__file__).resolve().parents[1]
REPO_ROOT = SCRIPTS.parent
SCRIPT_DIRS = (str(SCRIPTS),)

#: A revision-shaped pin; the exact digits do not matter to any rule under test.
PIN = "0123456789abcdef0123456789abcdef01234567"
REVISION = "fedcba9876543210fedcba9876543210fedcba98"
SNAPSHOT = "internal/pricing/snapshot/litellm_snapshot.json.gz"
TOOL = "internal/pricing/cmd/litellm-snapshot/main.go"
MANIFEST = ".harness/upstream-manifest.txt"
STORED_DEVIATION_UPSTREAM = b"upstream\r\nreadme\n"
STORED_DEVIATION_STORED = b"upstream\nreadme\n"


def platform_scratch_bases(platform: str) -> list[Path]:
    """The scratch roots ``platform`` itself offers, for a host whose env answer is unusable.

    ``tempfile.gettempdir()`` answers from ``TMPDIR``/``TEMP``/``TMP`` and caches the first answer in
    ``tempfile.tempdir``, so a case that poisons that attribute -- the two cases at the bottom of this
    module do exactly that, to pin the leak rule -- takes the environment's answer away from the whole
    process and nothing else is left. POSIX names its own two scratch roots (``/tmp``, ``/var/tmp``);
    Windows has no scratch root of its own to name (``Path("/tmp")`` is ``\\tmp`` on whichever drive
    the process happens to be on, so a list of those finds nothing there and this helper could not
    produce a tree at all), and its answer is the variables its own temp answer is made of, read again
    here. ``.harness/portability.py``'s ``platform_scratch_bases`` is the shipped half of this same
    rule (it reads ``os.name`` through a ``platform_name`` seam, the shape shipped code uses); this
    copy is the suite's, and takes the answer as a parameter so a case can pin both on either host --
    ``os.name`` itself cannot be patched for that on a POSIX host, because ``pathlib`` reads it when a
    ``Path`` is constructed and every ``Path`` call in the case would then fail.
    """
    if platform == "nt":
        return [Path(os.environ[name]) for name in ("TEMP", "TMP") if os.environ.get(name)]
    return [Path("/tmp"), Path("/var/tmp")]


def scratch_tree(prefix: str) -> Path:
    """A throw-away tree for one case, always absolute and always outside the repository.

    ``tempfile.gettempdir()`` answers whatever ``TMPDIR`` says, and a *relative* ``TMPDIR`` -- or one
    that points inside the repository -- would put the tree under the process's current directory
    (the repository root when the gate runs this suite), where a killed run leaves it behind: 81 empty
    ``parity-root-*`` directories were found in the repository root on 2026-11-21 for exactly that
    reason. The base is therefore resolved first, a base inside the repository is refused, and the
    platform's own scratch roots (:func:`platform_scratch_bases`) are the fallback; the patterns are
    named in the repository's own ``.gitignore`` as the second line of defence -- a stray tree must
    never be something ``git status`` offers to commit.
    """
    base = Path(tempfile.gettempdir())
    if not base.is_absolute():
        base = Path(os.path.abspath(base))
    attempts: list[str] = []
    # The environment's own answer is tried as it stands (that is what ``tempfile`` would use); the
    # platform's fallback roots are offered only where one is usable at all.
    candidates: list[Path] = [base]
    candidates.extend(root for root in platform_scratch_bases(os.name)
                      if root.is_dir() and root != base and root != REPO_ROOT
                      and REPO_ROOT not in root.parents)
    for candidate_base in candidates:
        try:
            candidate = Path(tempfile.mkdtemp(prefix=prefix, dir=str(candidate_base))).resolve()
        except OSError as exc:
            attempts.append(f"{candidate_base}: {exc}")
            continue
        if candidate != REPO_ROOT and REPO_ROOT not in candidate.parents:
            return candidate
        shutil.rmtree(candidate, ignore_errors=True)
        attempts.append(f"{candidate_base}: inside {REPO_ROOT}")
    raise AssertionError(
        f"no scratch directory outside {REPO_ROOT} is available ({'; '.join(attempts)}), and a tree "
        f"inside the repository is what this helper exists to prevent")


def tool_result(cmd, rc=0, out="", err=""):
    """A ``CompletedProcess`` shaped like the ones the shipped runners return."""
    return subprocess.CompletedProcess(cmd, rc, out, err)


def load_script(name: str):
    """Import a shipped script by path, with .harness/ on sys.path for its own imports."""
    for directory in SCRIPT_DIRS:
        if directory not in sys.path:
            sys.path.insert(0, directory)
    spec = importlib.util.spec_from_file_location(f"shipped_{name.replace('.', '_').replace('-', '_')}",
                                                  SCRIPTS / name)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def blob_sha1(data: bytes) -> str:
    """git's own object name, so a case can build a manifest without a git binary."""
    return hashlib.sha1(b"blob %d\x00" % len(data) + data).hexdigest()


class ParityTree:
    """One throw-away tree carrying a tiny, valid manifest, plus helpers to break it."""

    def __init__(self) -> None:
        self.root = scratch_tree("parity-root-")
        self.manifest_module = load_script("upstream_manifest.py")
        self.parity = load_script("upstream-parity.py")
        self.import_script = load_script("upstream-import.py")
        self.carried: dict[str, tuple[str, bytes]] = {
            "src/a.txt": ("100644", b"alpha\n"),
            "src/b.sh": ("100755", b"#!/bin/sh\necho beta\n"),
            "docs/note.md": ("100644", b"note\n"),
        }
        # A deviation records the *upstream* blob and holds this tree's own bytes: the two differing is
        # what makes the declaration meaningful. A third element is a declared normalisation -- bytes
        # this tree stores for a path it carries anyway -- and the record then pins those bytes beside
        # upstream's blob, because upstream's digest can never be what the tree holds.
        self.deviations = {"README.md": ("100644", b"upstream readme\n")}
        self.snapshot_bytes = b"snapshot-bytes"
        for path, (mode, data) in self.carried.items():
            self.write_bytes(path, data)
            self.apply_executable_bit(path, mode)
        for path in self.deviations:
            self.write_bytes(path, b"this tree's own file\n")
        self.write_bytes(SNAPSHOT, self.snapshot_bytes)
        self.write(TOOL, self.tool_source(hashlib.sha256(self.snapshot_bytes).hexdigest()))
        self.write("cmd/ccc/pin.go", f'package main\n\nconst upstreamRevision = "{PIN}"\n')
        self.write("docs/upstream.md", f"# Upstream\n\n| Pinned revision | `{PIN}` |\n")
        self.write_manifest()

    def cleanup(self) -> None:
        shutil.rmtree(self.root, ignore_errors=True)

    def tool_source(self, digest: str) -> str:
        return f'package main\n\nconst defaultSnapshotSHA256 = "{digest}"\n'

    def write(self, relative: str, text: str) -> None:
        self.write_bytes(relative, text.encode("utf-8"))

    def write_bytes(self, relative: str, data: bytes) -> None:
        path = self.root / relative
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(data)

    def remove(self, relative: str) -> None:
        (self.root / relative).unlink()

    def apply_executable_bit(self, relative: str, mode: str) -> None:
        """Match the file's mode to the manifest's, where the platform has POSIX mode bits."""
        if mode == "100755" and os.name != "nt":
            path = self.root / relative
            path.chmod(path.stat().st_mode | 0o111)

    def write_manifest(self) -> None:
        lines = [
            "# generated",
            f"pin {PIN}",
            "remote https://example.invalid/agentsview",
            "describe v0-test",
            "commit-date 2026-01-01T00:00:00+00:00",
            f"upstream-files {len(self.carried) + len(self.deviations)}",
            f"carried {len(self.carried)}",
            f"deviations {len(self.deviations) + 1}",
            "owned\tproject/",
        ]
        for path, (mode, data) in sorted(self.carried.items()):
            lines.append(f"file\t{mode}\t{blob_sha1(data)}\t{len(data)}\t{path}")
        for path, deviation in sorted(self.deviations.items()):
            mode, upstream = deviation[0], deviation[1]
            line = (f"skip\t{mode}\t{blob_sha1(upstream)}\t{len(upstream)}\t{path}"
                    f"\tproject-owned: this tree keeps its own file here")
            if len(deviation) > 2:
                stored = deviation[2]
                line += f"\t{blob_sha1(stored)}\t{len(stored)}"
            lines.append(line)
        digest = hashlib.sha256(self.snapshot_bytes).hexdigest()
        lines.append(f"input\t100644\t{digest}\t{len(self.snapshot_bytes)}\t{SNAPSHOT}\tgenerated build input")
        (self.root / MANIFEST).parent.mkdir(parents=True, exist_ok=True)
        (self.root / MANIFEST).write_text("\n".join(lines) + "\n", encoding="utf-8")

    def add_link_record(self, path: str, target: bytes) -> None:
        """Record a carried symlink at path, whose bytes are the link's target text.

        The caller writes the shape the case is about: the link itself, or a regular file holding the
        target text (which is what a checkout that does not create symlinks has at that path).
        """
        self.carried[path] = ("120000", target)
        self.write_manifest()

    def link_shape_runs(self, path: str, target: bytes):
        """Each way this host can hold ``target`` at ``path`` as a link, as a lazy ``(name, patches)``.

        The link rules -- the shape a ``120000`` record's copy must have, and the separator spelling
        this platform's symlink layer stores a link's target in -- are rules of the *link*, and a host
        whose checkouts cannot create one must still test them: the file form holds exactly the bytes an
        ``os.readlink`` of the link would answer (git stores a link as its target text), so the first
        shape writes that file and tells the module's ``symlink_target`` seam what target the link
        holds. Where this host can create a real symlink, that shape follows, so the seam is exercised
        against the real thing too. A case asserts the same rules for every shape it is given.

        A generator because the two shapes replace each other in one tree, and each is written only when
        the case asks for it: run the returned patches before asking for the next shape. The file
        *form*'s own rejection is a different rule with its own cases; these patches say "this path is
        the link" and must not be used for it.
        """
        self.write_bytes(path, target)
        yield "file form, with the link seam answering the target it holds", {
            "symlink_target": self.link_seam({path: target.decode("utf-8")})}
        link = self.root / path
        link.unlink()
        try:
            os.symlink(target.decode("utf-8"), link)
        except (OSError, NotImplementedError):
            # This host cannot create a link: the file form above is the whole of what it can hold, and
            # the case's seam answers the target that link holds.
            self.write_bytes(path, target)
            return
        yield "this host's own symlink", {}

    def link_seam(self, targets: dict[str, str]):
        """A link-reading seam answering ``targets``, deferring to the filesystem for everything else.

        The filesystem's own answer is read once, before the seam is patched in, so deferring cannot
        recurse into this seam.
        """
        filesystem = self.parity.symlink_target

        def seam(root: Path, path: str) -> str | None:
            if path in targets:
                return targets[path]
            return filesystem(root, path)

        return seam

    def add_stored_deviation(self, path: str, upstream: bytes, stored: bytes,
                             mode: str = "100644") -> None:
        """Declare a path this tree carries anyway, pinning the bytes it stores for it.

        The tree is written with the stored bytes, which is what the importer does: upstream's blob is
        what the record names, and the two can differ only by the declared normalisation.
        """
        self.deviations[path] = (mode, upstream, stored)
        self.write_bytes(path, stored)
        self.write_manifest()

    def git_known_paths(self) -> list[str]:
        """The file list a scripted git answers for this throw-away tree: the paths the manifest names.

        The tree is not a repository, so every git answer a case needs is scripted. This list is the
        manifest's own paths: the tree's remaining files (the pin constant, the carried tool, the
        upstream document) are scaffolding the checks read directly, and listing them would make each
        of them an unexplained file in a case that is about something else. A case that *is* about the
        file list, or about a tree nobody can enumerate, passes ``tree_files`` itself.
        """
        try:
            manifest = self.manifest_module.load_manifest(self.root / MANIFEST)
        except self.manifest_module.ManifestError:
            return []  # the case under test is the malformed manifest itself
        return sorted(record.path for record in manifest.records if record.kind != "owned")

    def index_state(self) -> dict[str, tuple[str, str]]:
        """What a scripted git stores for this tree: its index, keyed by path.

        A carried file's entry is the *pinned* blob its record names, so a case that breaks the file on
        disk is caught by the working-tree comparison rather than by an index that was built from the
        modified bytes; a declared deviation's entry is the blob of the file this tree ships, which is
        what an importer writes and what a clone checks out. The generated input is not a git object in
        the manifest's spelling (its record pins a SHA-256), so its entry is the blob its own bytes hash
        to -- the same value the check computes and compares against the index.
        """
        index: dict[str, tuple[str, str]] = {}
        try:
            manifest = self.manifest_module.load_manifest(self.root / MANIFEST)
        except self.manifest_module.ManifestError:
            return index
        for record in manifest.records:
            if record.kind == "owned":
                continue
            if record.kind == "file":
                index[record.path] = (record.mode, record.digest)
                continue
            if record.kind == "skip" and record.stored_digest:
                index[record.path] = (record.mode, record.stored_digest)
                continue
            path = self.root / record.path
            if path.is_file():
                index[record.path] = (record.mode, blob_sha1(path.read_bytes()))
        return index

    def scripted_git(self, **overrides):
        """A scripted repository whose answers describe this tree as a clean checkout of its manifest.

        The tracked list is the manifest's own paths, the index is ``index_state``, nothing is
        untracked, nothing is ignored and ``git status`` reports no modification: the shape a case about
        a *different* rule needs, so its subject cannot fall into the unenumerable-tree verdict or trip
        one of the probes that fails closed. A case that is about one of those answers overrides it.
        """
        return ScriptedGit(tracked=self.git_known_paths(), index=self.index_state(), **overrides)

    @staticmethod
    def gitless_answers() -> dict:
        """The seam answers of a tree git cannot enumerate: no file list, no index, no status.

        This is one coherent state, not four: ``tracked`` is ``None``, so the caller's INCOMPLETE verdict
        covers every rule that needs the list, and the checks that answer from the tree's own bytes still
        run -- and still fail on real drift, which a case below pins.
        """
        return {
            "tree_files": lambda root: (None, None),
            "git_index": lambda root: None,
            "git_modified": lambda root: None,
            "ignored_paths": lambda root, paths: [],
        }

    def run_parity(self, **patches) -> tuple[int, str]:
        """Run the shipped check against this tree, with optional module seams patched.

        The seams are the answers a git-backed run takes from git: the file list, the index, what
        ``git status`` reports, and the ignore answer. Each defaults to this tree's own clean scripted
        answer -- the manifest's paths, an index holding the manifest's bytes, nothing modified and
        nothing ignored -- so that a case about some other rule runs the whole check instead of falling
        into the unenumerable-tree verdict, and a case that *is* about one of those answers passes that
        seam itself. A case that wants the git-less branch passes ``gitless_answers()``, whose four
        answers are the one coherent state a tree without git has.
        """
        if "subprocess" not in patches:
            patches.setdefault("tree_files", lambda root: (self.git_known_paths(), []))
            patches.setdefault("git_index", lambda root: self.index_state())
            patches.setdefault("git_modified", lambda root: set())
            patches.setdefault("ignored_paths", lambda root, paths: [])
            #: ``core.symlinks`` unset, with git answering: the platform's own default decides how a
            #: link may be held, and no case shells out to a tool to hear it.
            patches.setdefault("git_config_bool", lambda root, key: (None, True))
        buffer = io.StringIO()
        with mock.patch.multiple(self.parity, **patches) if patches else _no_patch():
            with redirect_stdout(buffer):
                code = self.parity.main(["--root", str(self.root)])
        return code, buffer.getvalue()

    def break_carried(self, relative: str, data: bytes) -> None:
        self.write_bytes(relative, data)
        mode = self.carried[relative][0]
        self.apply_executable_bit(relative, mode)


class _no_patch:
    def __enter__(self) -> None: return None

    def __exit__(self, *exc) -> bool: return False


class ParityTreeCase:
    """The throw-away tree, its helpers and the two verdict assertions the case classes share.

    Deliberately not a ``unittest.TestCase``: a case class that inherited the *cases* would have every
    one of them discovered twice -- once on the base, once on the subclass -- and a subclass that
    means to exercise one branch would re-run all the other branches' cases too.
    """

    def setUp(self) -> None:
        self.tree = ParityTree()
        self.addCleanup(self.tree.cleanup)

    def assert_clean(self, code: int, output: str) -> None:
        self.assertEqual(code, 0, output)
        self.assertIn("reported by cmd/ccc/pin.go: " + PIN, output)
        self.assertIn(f"carried: {len(self.tree.carried)} file(s) identical to the pinned revision",
                      output)

    def assert_failed(self, code: int, output: str, needle: str) -> None:
        self.assertEqual(code, 1, output)
        self.assertIn("parity: FAIL", output)
        self.assertIn(needle, output)

    def assert_incomplete(self, code: int, output: str) -> None:
        """A tree git could not enumerate is not verified: its own verdict, and never a pass."""
        self.assertEqual(code, 2, output)
        self.assertIn("parity: INCOMPLETE", output)
        self.assertNotIn("parity: FAIL", output)
