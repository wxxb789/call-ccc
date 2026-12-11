#!/usr/bin/env python3
"""Git-branch, importer, scratch, manifest, and repository parity tests."""

from __future__ import annotations

import hashlib
import io
import os
import re
import shutil
import subprocess
import tempfile
import unittest
from contextlib import redirect_stdout
from pathlib import Path, PureWindowsPath
from unittest import mock

from parity_test_helpers import (
    MANIFEST,
    PIN,
    REPO_ROOT,
    REVISION,
    SCRIPTS,
    SNAPSHOT,
    STORED_DEVIATION_STORED,
    STORED_DEVIATION_UPSTREAM,
    TOOL,
    ParityTree,
    ParityTreeCase,
    _no_patch,
    blob_sha1,
    load_script,
    platform_scratch_bases,
    scratch_tree,
    tool_result,
)


class ScriptedGit:
    """The git queries the checker makes, answered from a scripted repository state.

    No case in this suite runs a tool: this stand-in is installed as the parity module's
    ``subprocess``, and answers in git's own wire formats (``ls-files -s -z``,
    ``status --porcelain -z``, ``check-ignore -z``), so the shipped parsers and the index branch of
    the deviation rules run for real on any host.
    """

    def __init__(self, tracked=(), others=(), index=None, porcelain=b"", ignored=(), symlinks=None):
        self.tracked = list(tracked)
        self.others = list(others)
        self.index = dict(index or {})
        self.porcelain = porcelain
        self.ignored = list(ignored)
        #: git's ``core.symlinks`` for this scripted checkout: ``True``/``False`` as git records them,
        #: or ``None`` for the key being unset (git's own "the platform default applies" answer).
        self.symlinks = symlinks

    def run(self, cmd, input=None, **kwargs):  # noqa: A002 - the signature subprocess.run has
        args = list(cmd[3:])  # drop "git", "-C" and the tree the query runs in
        if args[:1] == ["ls-files"] and "-s" in args:
            stdout = "\0".join(
                f"{mode} {blob} 0\t{path}" for path, (mode, blob) in sorted(self.index.items()))
        elif args[:1] == ["ls-files"] and "--others" in args:
            stdout = "\0".join(self.others)
        elif args[:1] == ["ls-files"]:
            stdout = "\0".join(self.tracked)
        elif args[:1] == ["status"]:
            stdout = self.porcelain.decode("utf-8")
        elif args[:1] == ["check-ignore"]:
            stdout = "\0".join(self.ignored)
        elif args[:1] == ["config"]:
            if self.symlinks is None:
                # git exits 1 with no output for a key that is set nowhere: the answer the shipped
                # reader takes as "the platform's default applies", not as an unanswered question.
                return tool_result(cmd, 1, b"", b"")
            stdout = "true" if self.symlinks else "false"
        else:
            raise AssertionError(f"the case does not script this git query: {args}")
        # Bytes, like ``subprocess.run(capture_output=True)`` without ``text=True``: the shipped
        # readers decode the output themselves, which is part of what these cases exercise.
        return tool_result(cmd, 0, stdout.encode("utf-8"), b"")


class GitBranchCase(ParityTreeCase, unittest.TestCase):
    """Cases for the shipped git-backed branches: the index and git's own status output.

    ``ParityTree.run_parity`` patches the two seams by default, so these cases hand it a scripted git
    instead -- the branch a real repository takes, which nothing else in the suite reaches.
    """

    def setUp(self) -> None:
        super().setUp()
        # The scripted repository starts as this tree's own clean state: the index holds the manifest's
        # bytes for every path it names (a carried file's pinned blob, a deviation's own copy, the
        # generated input's bytes), and git's file list is the same set of paths.
        self.index = self.tree.index_state()
        self.tracked = self.tree.git_known_paths()

    def stage(self, path: str, data: bytes, mode: str = "100644") -> None:
        self.index[path] = (mode, blob_sha1(data))
        if path not in self.tracked:
            self.tracked.append(path)

    def run_with_git(self, **scripted) -> tuple[int, str]:
        git = ScriptedGit(tracked=self.tracked, index=self.index, **scripted)
        return self.tree.run_parity(subprocess=git)

    def test_a_clean_tree_passes_through_the_git_branch(self) -> None:
        code, output = self.run_with_git()
        self.assert_clean(code, output)
        self.assertIn("compared through git's own object store", output)

    def test_a_generated_input_absent_from_the_index_fails(self) -> None:
        """Correct bytes on disk are not a build input a clone receives: the index has to hold it too.

        The carried ``snapshot/.gitignore`` ignores this file, so git would never list it as untracked
        and nothing but the index says whether a clone gets it -- which is why ``check_untracked``
        accepts the manifest's naming of the path. A working-tree copy that is present, ignored and
        correct is therefore compatible with every other rule here, while a fresh clone has no file at
        all and the carried ``internal/pricing/fallback.go`` has nothing to embed.
        """
        index = dict(self.index)
        del index[SNAPSHOT]
        tracked = [path for path in self.tracked if path != SNAPSHOT]
        # git's untracked list is empty here because the carried snapshot .gitignore matches the path,
        # and the manifest names it -- so the "unexplained file" rule is satisfied while no clone would
        # receive it.
        code, output = self.tree.run_parity(
            subprocess=ScriptedGit(tracked=tracked, index=index))
        self.assert_failed(code, output, "absent from git's index")
        self.assertIn(SNAPSHOT, output)

    def test_a_generated_input_whose_indexed_bytes_differ_fails(self) -> None:
        """The index's blob is compared with the bytes the file must hold, not merely with itself."""
        index = dict(self.index)
        index[SNAPSHOT] = (index[SNAPSHOT][0], "0" * 40)
        code, output = self.tree.run_parity(subprocess=ScriptedGit(self.tracked, index=index))
        self.assert_failed(code, output, SNAPSHOT)
        self.assertIn("git stores", output)

    def test_a_generated_input_whose_indexed_mode_changed_fails(self) -> None:
        """The type git stores the input as is part of what a clone receives."""
        index = dict(self.index)
        index[SNAPSHOT] = ("100755", index[SNAPSHOT][1])
        code, output = self.tree.run_parity(subprocess=ScriptedGit(self.tracked, index=index))
        self.assert_failed(code, output, "git stores mode 100755")

    def test_a_staged_deviation_that_became_upstreams_copy_is_stale(self) -> None:
        """The index is what a clone receives, so upstream's blob there is a stale declaration."""
        self.stage("README.md", self.tree.deviations["README.md"][1])
        code, output = self.run_with_git()
        self.assert_failed(code, output, "it holds upstream's own bytes")

    def test_an_unstaged_deviation_that_became_upstreams_copy_is_stale(self) -> None:
        """The gate reads the working tree: an unstaged copy is the same stale declaration."""
        self.tree.write_bytes("README.md", self.tree.deviations["README.md"][1])
        code, output = self.run_with_git()
        self.assert_failed(code, output, "the working tree holds upstream's own bytes")

    def test_a_worktree_modified_carried_file_is_reported_through_git_status(self) -> None:
        code, output = self.run_with_git(porcelain=b" M docs/note.md\0")
        self.assert_failed(code, output, "differ from what git stores for them")

    def test_a_worktree_edit_git_status_cannot_report_is_still_caught(self) -> None:
        """The bytes are what a carried file *is*, and no index flag may stop that being checked.

        ``git update-index --assume-unchanged`` (or ``skip-worktree``) keeps an edited path out of
        ``git status`` while the pinned blob stays in the index, so every git-backed predicate here
        still agrees: no porcelain entry to report it as dirty, the pinned digest in the index, the
        record's mode. A check that trusted git's own status for the working tree therefore passed for
        modified carried source. The working tree is hashed independently, so the scripted status
        answering "nothing modified" is exactly the case this pins.
        """
        self.tree.break_carried("src/a.txt", b"alpha, locally rewritten\n")
        code, output = self.run_with_git(porcelain=b"")
        self.assert_failed(code, output, "src/a.txt")
        self.assertIn("differ from the pinned revision", output)

    def test_a_same_size_worktree_edit_is_caught_by_its_bytes(self) -> None:
        """The digest decides, not the size: an edit that keeps the length has to be caught too.

        An edited file usually changes length, so a check that compared sizes (and trusted git) would
        still fail those cases. This one is the same size as the pinned bytes and is visible only to
        the hash of the copy this repository ships, with git's index and status both scripted clean.
        """
        self.tree.break_carried("src/a.txt", b"omega\n")  # six bytes, like the pinned b"alpha\n"
        code, output = self.run_with_git(porcelain=b"")
        self.assert_failed(code, output, "src/a.txt")
        self.assertIn("differ from the pinned revision", output)

    def test_a_link_replaced_by_a_file_under_a_silent_status_is_still_caught(self) -> None:
        """A link can be replaced without changing a byte of what git stores, so the shape is the answer.

        ``CLAUDE.md`` is a carried symlink whose blob *is* its target text, so replacing the link with a
        regular file of exactly that text leaves git's index entry (mode ``120000``, the pinned blob)
        and every other predicate here agreeing -- and with ``skip-worktree`` set on the path,
        ``git status`` reports nothing at all. ``core.symlinks=true`` is git saying this checkout
        creates the link, which is the state the pin is about: a check that accepted a file here would
        certify a carried path whose working-tree type, and behaviour, had changed.
        """
        target = b"a.txt"
        self.tree.write_bytes("src/link", target)
        self.tree.add_link_record("src/link", target)
        self.index = self.tree.index_state()
        self.tracked = self.tree.git_known_paths()
        code, output = self.run_with_git(symlinks=True, porcelain=b"")
        self.assert_failed(code, output, "changed file type")
        self.assertIn("src/link", output)

    def test_a_link_held_as_a_file_where_git_says_so_is_the_same_file_accepted(self) -> None:
        """The control for the case above: the same file and the same clean status, one git answer apart.

        A checkout that does not create symlinks holds the link's target text in a file, and git says so
        with ``core.symlinks=false``; there the file *is* the pin's working-tree copy. Without this
        control the shape rule could pass by refusing a file at a link record everywhere, including
        where that is what the checkout is configured to hold.
        """
        target = b"a.txt"
        self.tree.write_bytes("src/link", target)
        self.tree.add_link_record("src/link", target)
        self.index = self.tree.index_state()
        self.tracked = self.tree.git_known_paths()
        code, output = self.run_with_git(symlinks=False, porcelain=b"")
        self.assert_clean(code, output)
        self.assertIn("carried link(s) held as a file with the link's target text: 1", output)

    def test_a_worktree_shape_change_git_status_cannot_report_is_still_caught(self) -> None:
        path = self.tree.root / "docs/note.md"
        path.unlink()
        path.mkdir()
        self.assert_failed(*self.run_with_git(porcelain=b""), "changed file type")

    def test_a_worktree_executable_bit_git_status_cannot_report_is_still_caught(self) -> None:
        """The mode is checked on the file itself, the way the bytes-only branch always checked it."""
        if os.name == "nt":
            self.assertEqual(self.tree.parity.executable_bit_supported(), False)
            return
        os.chmod(self.tree.root / "src/b.sh", 0o644)
        code, output = self.run_with_git(porcelain=b"")
        self.assert_failed(code, output, "src/b.sh")
        self.assertIn("changed mode", output)

    def test_a_carried_path_git_does_not_store_is_absent_from_a_clone(self) -> None:
        """Present on disk is not carried: a fresh clone receives what git's index holds."""
        del self.index["docs/note.md"]
        self.assert_failed(*self.run_with_git(), "absent")

    def test_a_record_whose_size_is_not_the_bytes_size_is_a_failure(self) -> None:
        """The size is checked beside the digest, so a record whose two halves disagree is caught."""
        manifest = self.tree.root / MANIFEST
        text = manifest.read_text(encoding="utf-8")
        line = next(line for line in text.splitlines() if line.endswith("\tsrc/a.txt"))
        manifest.write_text(text.replace(line, line.replace("\t6\t", "\t5\t")), encoding="utf-8")
        self.assert_failed(*self.tree.run_parity(), "changed size")

    def test_a_staged_but_uncommitted_tree_is_not_dirty(self) -> None:
        """The second porcelain column is the working tree; only that one means "modified on disk"."""
        code, output = self.run_with_git(porcelain=b"M  src/a.txt\0")
        self.assert_clean(code, output)

    def test_a_git_status_that_cannot_answer_fails_instead_of_passing(self) -> None:
        """A probe with no answer must not read as "nothing is modified" -- that would look like a pass."""
        code, output = self.tree.run_parity(
            git_index=lambda root: dict(self.index), git_modified=lambda root: None)
        self.assert_failed(code, output, "could not ask git which carried paths differ")

    def test_a_carried_normalisation_is_verified_through_the_index(self) -> None:
        self.tree.add_stored_deviation("README.md", STORED_DEVIATION_UPSTREAM,
                                       STORED_DEVIATION_STORED)
        self.stage("README.md", STORED_DEVIATION_STORED)
        code, output = self.run_with_git()
        self.assert_clean(code, output)
        self.assertIn("declared stored bytes verified: README.md", output)

    def test_a_carried_normalisation_whose_stored_digest_drifted_fails(self) -> None:
        self.tree.add_stored_deviation("README.md", STORED_DEVIATION_UPSTREAM,
                                       STORED_DEVIATION_STORED)
        self.stage("README.md", b"not what the record pins\n")
        self.assert_failed(*self.run_with_git(), "git stores")

    def test_a_carried_normalisation_whose_working_tree_holds_upstreams_bytes_is_disclosed(self) -> None:
        self.tree.add_stored_deviation("README.md", STORED_DEVIATION_UPSTREAM,
                                       STORED_DEVIATION_STORED)
        self.stage("README.md", STORED_DEVIATION_STORED)
        self.tree.write_bytes("README.md", STORED_DEVIATION_UPSTREAM)
        code, output = self.run_with_git()
        self.assert_clean(code, output)
        self.assertIn("working tree still holds upstream's pre-normalisation bytes for: README.md",
                      output)

    def test_a_carried_normalisation_whose_working_tree_holds_neither_fails(self) -> None:
        self.tree.add_stored_deviation("README.md", STORED_DEVIATION_UPSTREAM,
                                       STORED_DEVIATION_STORED)
        self.stage("README.md", STORED_DEVIATION_STORED)
        self.tree.write_bytes("README.md", b"locally rewritten\n")
        self.assert_failed(*self.run_with_git(), "neither the bytes this tree stores")

    def test_a_carried_normalisation_deleted_from_the_worktree_fails(self) -> None:
        """git's index holding the path is not the working tree holding it: the file is carried.

        The stored bytes are verified through the index, so a record alone cannot tell a checkout that
        lost the file from one that has it -- the working tree is what this repository ships, and an
        absent file there is an absent carried path.
        """
        self.tree.add_stored_deviation("README.md", STORED_DEVIATION_UPSTREAM,
                                       STORED_DEVIATION_STORED)
        self.stage("README.md", STORED_DEVIATION_STORED)
        self.tree.remove("README.md")
        self.assert_failed(*self.run_with_git(), "holds no file at it")

    def test_a_carried_normalisation_modified_in_the_worktree_fails(self) -> None:
        """A working tree git reports as modified is the same failure as for a carried file."""
        self.tree.add_stored_deviation("README.md", STORED_DEVIATION_UPSTREAM,
                                       STORED_DEVIATION_STORED)
        self.stage("README.md", STORED_DEVIATION_STORED)
        self.tree.write_bytes("README.md", b"locally rewritten\n")
        code, output = self.run_with_git(porcelain=b" M README.md\0")
        self.assert_failed(code, output, "differ from what git stores for them")
        self.assertIn("README.md", output)

    def test_a_carried_normalisation_whose_index_mode_changed_fails(self) -> None:
        """Its mode is checked where git answers, exactly as a carried file's mode is."""
        self.tree.add_stored_deviation("README.md", STORED_DEVIATION_UPSTREAM,
                                       STORED_DEVIATION_STORED)
        self.stage("README.md", STORED_DEVIATION_STORED, mode="100755")
        self.assert_failed(*self.run_with_git(), "git stores mode 100755")

    def test_a_carried_normalisation_absent_from_the_index_fails(self) -> None:
        """A path this tree carries has to be what git stores, or a fresh clone does not receive it.

        The working tree holds the declared bytes and the record pins them, but the path is not in the
        index -- an unstaged addition, or one removed from it -- so the clone that receives this tree
        would receive no file there at all.
        """
        self.tree.add_stored_deviation("README.md", STORED_DEVIATION_UPSTREAM,
                                       STORED_DEVIATION_STORED)
        self.stage("README.md", STORED_DEVIATION_STORED)
        del self.index["README.md"]
        self.assert_failed(*self.run_with_git(), "absent from git's index")

    def test_a_carried_normalisation_whose_worktree_mode_changed_is_still_caught(self) -> None:
        """The finding's scenario: git's index and status both keep answering as if nothing changed.

        On a POSIX checkout with ``core.filemode=false`` -- and wherever the filesystem keeps no mode
        bits -- flipping the executable bit on the normalised carried path leaves every git-backed
        predicate agreeing: the file hashes to the declared stored digest, the index still records the
        record's mode, and ``git status`` reports nothing. The working tree's own mode is therefore
        asked of the file itself for that path too, which is what makes the declared allowance cover
        its bytes and nothing else.
        """
        if os.name == "nt":
            self.assertEqual(self.tree.parity.executable_bit_supported(), False)
            return
        self.tree.add_stored_deviation("README.md", STORED_DEVIATION_UPSTREAM,
                                       STORED_DEVIATION_STORED)
        self.stage("README.md", STORED_DEVIATION_STORED)
        path = self.tree.root / "README.md"
        path.chmod(path.stat().st_mode | 0o111)
        # The mode check is forced on, like the other mode cases: the rule under test is the
        # comparison, not what this host's filesystem reports.
        git = ScriptedGit(tracked=self.tracked, index=self.index, porcelain=b"")
        code, output = self.tree.run_parity(subprocess=git, executable_bit_supported=lambda: True)
        self.assert_failed(code, output, "README.md")
        self.assertIn("changed mode", output)


class ImportCase(unittest.TestCase):
    """Cases that assert the importer's declarations, which the checker trusts."""

    def setUp(self) -> None:
        self.import_script = load_script("upstream-import.py")

    def layout(self):
        """The shape this tree has, which decides which declarations are the tree's own."""
        return self.import_script.detect_layout(REPO_ROOT)

    def test_every_owned_prefix_exists_in_this_repository(self) -> None:
        """A typo in an owned list would make the checker accept an unexplained file.

        Which list is the tree's own is the layout's answer: in the root layout the prefixes the
        importer spells out, and in the directory layout none at all -- the carry's own directory is
        the boundary there, and a list would be a second spelling of it.
        """
        owned = self.import_script.owned_prefixes(self.layout())
        if self.layout().carry:
            self.assertEqual(owned, (), "the directory layout declares no owned prefix")
        missing = [entry for entry in owned if not (REPO_ROOT / entry).exists()]
        self.assertEqual(missing, [], f"owned entries with no path in the tree: {missing}")

    def test_the_owned_list_and_the_manifest_agree(self) -> None:
        manifest = load_script("upstream_manifest.py").load_manifest(REPO_ROOT / MANIFEST)
        self.assertEqual(sorted(manifest.owned),
                         sorted(self.import_script.owned_prefixes(self.layout())))

    def test_every_path_this_shape_declares_has_a_stated_reason(self) -> None:
        layout = self.layout()
        for path in self.import_script.skip_reasons(layout):
            self.assertTrue(self.import_script.skip_reason(path, layout).strip(), path)
        if not layout.carry:
            for path in (".gitignore", "AGENTS.md", "README.md", "docs/README.md"):
                self.assertIn("project-owned", self.import_script.skip_reason(path, layout))
            self.assertIn("CI definitions",
                          self.import_script.skip_reason(".github/workflows/ci.yml", layout))
        self.assertEqual(self.import_script.skip_reason("internal/parser/claude.go", layout), "")

    def test_no_carried_path_is_declared_project_owned(self) -> None:
        """The importer must not carry a path this repository claims to own, or vice versa.

        The two halves are read in the shape's own terms: at the root layout a carried record's path
        must not match an owned prefix, and at the directory layout -- where nothing outside the carry
        directory is a record at all -- no carried record may be declared a skip. The record paths are
        *upstream* paths in both, which is why the owned question is asked about the tree path.
        """
        manifest = load_script("upstream_manifest.py").load_manifest(REPO_ROOT / MANIFEST)
        layout = self.layout()
        for record in manifest.files:
            if not layout.carry:
                self.assertFalse(manifest.is_owned(record.path), record.path)
            self.assertEqual(self.import_script.skip_reason(record.path, layout), "", record.path)

    def test_the_importer_refuses_a_pin_that_is_not_the_checkouts_head(self) -> None:
        """A pin that is not the checkout's HEAD must stop the import, named as such.

        The rule has its own answer -- the revision reported back differs from ``--pin`` -- and it is
        reached here by the module's own ``git`` seam, because a real two-commit checkout would need a
        host git this suite must not depend on. The answer is asserted by its own words, not by the
        word "HEAD" that the guard above it also prints.
        """
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / ".git").mkdir()
            answer = tool_result(["git"], 0, REVISION + "\n", "")
            with mock.patch.object(self.import_script, "git", lambda *args, **kwargs: answer):
                with self.assertRaises(SystemExit) as raised:
                    self.import_script.main(["--upstream", str(root), "--pin", PIN, "--dry-run"])
            self.assertIn("is not the checkout's HEAD", str(raised.exception))

    def test_the_importer_stops_when_the_revision_cannot_be_confirmed(self) -> None:
        """Without a git answer the revision cannot be confirmed, so the importer must stop."""
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / ".git").mkdir()
            with self.assertRaises(SystemExit) as raised:
                self.import_script.main(["--upstream", str(root), "--pin", PIN, "--dry-run"])
            # Either git is missing or it answered "not a repository": both mean the revision cannot
            # be confirmed, and both must stop the import rather than carry an unverified revision.
            self.assertIn("git rev-parse HEAD failed", str(raised.exception))

    def test_the_importer_refuses_a_directory_that_is_not_a_checkout(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            with self.assertRaises(SystemExit) as raised:
                self.import_script.main(["--upstream", directory, "--dry-run"])
            self.assertIn("not a git checkout", str(raised.exception))

    def test_every_declared_normalisation_is_a_skip_path_with_a_reason(self) -> None:
        """A declared normalisation is carried by the write path, so it must be declared as skipped."""
        for path in self.import_script.NORMALISED:
            self.assertIn("normalised", self.import_script.skip_reason(path), path)


class ImportWriteCase(unittest.TestCase):
    """Cases for the importer's write path, driven without git: what it prunes and what it refuses.

    The importer reads a checkout's git objects, which no case here may need; the step that turns
    those objects into files is a function of its own, so a case can hand it entries and watch the
    tree -- including the shape change that used to crash half-way through a pin update.
    """

    def setUp(self) -> None:
        self.import_script = load_script("upstream-import.py")
        self.manifest_module = load_script("upstream_manifest.py")
        self.root = scratch_tree("import-root-")
        self.addCleanup(shutil.rmtree, self.root, ignore_errors=True)

    def entry(self, path: str, data: bytes, mode: str = "100644"):
        """One entry as the importer builds it: ``(mode, blob, path)`` plus the blob's contents."""
        return (mode, blob_sha1(data), path), {blob_sha1(data): data}

    def previous(self, path: str, data: bytes):
        return self.manifest_module.Manifest(
            {"pin": PIN},
            [self.manifest_module.Record("file", "100644", blob_sha1(data), len(data), path)],
        )

    def write(self, entries, contents, previous=None, prune=False) -> None:
        self.import_script.carry_entries(self.root, entries, contents, previous, prune, False)

    def test_a_file_that_became_a_directory_is_pruned_before_the_write(self) -> None:
        """The revision that carried ``sub`` as a file may carry ``sub/alpha.txt``: prune, then write.

        Written the other way round, the write hits the file the prune is about to remove and stops
        half-way through the tree with a FileExistsError.
        """
        (self.root / "sub").write_bytes(b"carried as a file\n")
        entry, contents = self.entry("sub/alpha.txt", b"alpha\n")
        self.write([entry], contents, self.previous("sub", b"carried as a file\n"), prune=True)
        self.assertEqual((self.root / "sub" / "alpha.txt").read_bytes(), b"alpha\n")

    def test_a_collision_without_prune_is_named_not_a_traceback(self) -> None:
        (self.root / "sub").write_bytes(b"carried as a file\n")
        entry, contents = self.entry("sub/alpha.txt", b"alpha\n")
        with self.assertRaises(SystemExit) as raised:
            self.write([entry], contents)
        message = str(raised.exception)
        self.assertIn("sub is a file", message)
        self.assertIn("sub/alpha.txt", message)
        self.assertNotIsInstance(raised.exception, OSError)

    def test_a_directory_where_the_pin_carries_a_file_is_named(self) -> None:
        (self.root / "note.md").mkdir()
        entry, contents = self.entry("note.md", b"note\n")
        with self.assertRaises(SystemExit) as raised:
            self.write([entry], contents)
        self.assertIn("note.md is a directory", str(raised.exception))

    def test_prune_refuses_a_file_modified_here(self) -> None:
        (self.root / "gone.txt").write_bytes(b"edited here\n")
        with self.assertRaises(SystemExit) as raised:
            self.write([], {}, self.previous("gone.txt", b"carried\n"), prune=True)
        self.assertIn("refusing to prune", str(raised.exception))
        self.assertTrue((self.root / "gone.txt").exists())

    def test_a_declared_normalisation_is_written_with_the_bytes_git_stores(self) -> None:
        """The worktree must equal what a clone checks out, so the write applies the normalisation."""
        path = self.import_script.NORMALISED[0]
        upstream = b"upstream\r\nreadme\n"
        entry, contents = self.entry(path, upstream)
        self.write([entry], contents)
        self.assertEqual((self.root / path).read_bytes(), b"upstream\nreadme\n")

        layout = self.import_script.detect_layout(REPO_ROOT)
        record = self.import_script.deviation_record("100644", blob_sha1(upstream), upstream, path,
                                                     layout)
        self.assertEqual(record.stored_digest, blob_sha1(b"upstream\nreadme\n"))
        self.assertEqual(record.stored_size, len(b"upstream\nreadme\n"))

    def test_a_normalisation_that_rewrites_nothing_is_refused(self) -> None:
        """A pin that already stores LF makes the declaration wrong: the path is carried, not deviated."""
        path = self.import_script.NORMALISED[0]
        already_stored = b"upstream\nreadme\n"
        entry, contents = self.entry(path, already_stored)
        with self.assertRaises(SystemExit) as raised:
            self.write([entry], contents)
        self.assertIn("carry it as a file instead", str(raised.exception))


class ScratchTreeCase(unittest.TestCase):
    """The suite's own scratch trees stay outside the repository: the ``parity-root-*`` leak's rule."""

    def setUp(self) -> None:
        self.addCleanup(setattr, tempfile, "tempdir", tempfile.tempdir)

    def test_a_temp_root_inside_the_repository_is_refused(self) -> None:
        inside = REPO_ROOT / "scratch-tmp-for-parity-cases"
        inside.mkdir(exist_ok=True)
        try:
            tempfile.tempdir = str(inside)
            root = scratch_tree("parity-root-")
        finally:
            shutil.rmtree(inside, ignore_errors=True)
        self.addCleanup(shutil.rmtree, root, ignore_errors=True)
        self.assertTrue(root.is_absolute(), root)
        self.assertNotEqual(root, REPO_ROOT)
        self.assertNotIn(REPO_ROOT, root.parents)

    def test_a_relative_temp_root_does_not_land_under_the_current_directory(self) -> None:
        tempfile.tempdir = "relative-parity-scratch"
        root = scratch_tree("parity-root-")
        self.addCleanup(shutil.rmtree, root, ignore_errors=True)
        self.assertTrue(root.is_absolute(), root)
        self.assertNotIn(REPO_ROOT, root.parents)

    def test_the_platforms_own_scratch_bases_are_pinned_for_both_answers(self) -> None:
        """The fallback the two cases above rely on is pinned for both answers, not for this host's.

        Those cases take the environment's own answer away, so what lets them produce a tree at all is
        this list; on Windows the list they need is not ``/tmp`` (which hangs off the current drive
        there) but the variables ``tempfile`` itself reads. Both answers are driven here, with the
        variables set for the Windows one, so the rule's answer is pinned on either host rather than
        read off the machine the suite happens to run on.
        """
        windows_temp = Path(tempfile.gettempdir()) / "platform-temp"
        with mock.patch.dict(os.environ, {"TEMP": str(windows_temp),
                                          "TMP": str(windows_temp / "alt")}):
            self.assertEqual(platform_scratch_bases("nt"), [windows_temp, windows_temp / "alt"])
            self.assertEqual(platform_scratch_bases("posix"), [Path("/tmp"), Path("/var/tmp")])

    def test_a_scratch_tree_left_in_the_root_is_ignored(self) -> None:
        """The patterns are the leak's third defence: a stray tree is never offered to ``git status``.

        The directory is made and ``git check-ignore`` names the pattern that matched it -- the shape
        measured for the record; a host or a tree without git reads the same rule off the file's own
        four lines instead.
        """
        prefixes = ["parity-root-", "import-root-", "compare-checkout-", "portability-root-"]
        git = shutil.which("git") if (REPO_ROOT / ".git").exists() else None
        if git is None:
            lines = (REPO_ROOT / ".gitignore").read_text(encoding="utf-8").splitlines()
            for prefix in prefixes:
                self.assertIn(f"/{prefix}*/", lines)
            return
        for prefix in prefixes:
            stray = REPO_ROOT / f"{prefix}case"
            stray.mkdir(exist_ok=True)
            self.addCleanup(shutil.rmtree, stray, ignore_errors=True)
            proc = subprocess.run([git, "-C", str(REPO_ROOT), "check-ignore", "-v", stray.name],
                                  capture_output=True, text=True, timeout=60)
            self.assertEqual(proc.returncode, 0, proc.stdout + proc.stderr)
            self.assertIn(f"/{prefix}*/", proc.stdout)
            self.assertIn(stray.name, proc.stdout)


class ManifestCase(unittest.TestCase):
    """Cases for the shared manifest format."""

    def setUp(self) -> None:
        self.module = load_script("upstream_manifest.py")

    def test_an_owned_record_renders_as_one_field(self) -> None:
        record = self.module.Record("owned", "", "", 0, "cmd/ccc/")
        self.assertEqual(record.line, "owned\tcmd/ccc/")

    def test_a_skip_record_carries_its_reason(self) -> None:
        record = self.module.Record("skip", "100644", "abc", 3, "README.md", "project-owned")
        self.assertEqual(record.line, "skip\t100644\tabc\t3\tREADME.md\tproject-owned")

    def test_a_stored_deviation_record_round_trips(self) -> None:
        """The bytes a carried deviation stores are two more fields: digest and size."""
        record = self.module.Record("skip", "100644", "abc", 3, "README.md", "normalised", "def", 4)
        self.assertEqual(record.line, "skip\t100644\tabc\t3\tREADME.md\tnormalised\tdef\t4")
        parsed = self.module.parse_manifest(record.line + "\n")
        self.assertEqual([r.line for r in parsed.stored_deviations], [record.line])
        self.assertEqual((parsed.skips[0].stored_digest, parsed.skips[0].stored_size), ("def", 4))

    def test_a_half_declared_stored_deviation_is_rejected(self) -> None:
        with self.assertRaises(self.module.ManifestError):
            self.module.parse_manifest("skip\t100644\tabc\t3\tREADME.md\treason\tdef\n")

    def test_only_a_skip_record_may_pin_stored_bytes(self) -> None:
        with self.assertRaises(self.module.ManifestError):
            self.module.parse_manifest("file\t100644\tabc\t3\tREADME.md\treason\tdef\t4\n")

    def test_a_stored_size_that_is_not_a_number_is_rejected(self) -> None:
        with self.assertRaises(self.module.ManifestError):
            self.module.parse_manifest("skip\t100644\tabc\t3\tREADME.md\treason\tdef\tbig\n")

    def test_a_manifest_without_a_pin_is_not_a_manifest(self) -> None:
        manifest = self.module.parse_manifest("file\t100644\tabc\t3\tx\n")
        self.assertNotIn("pin", manifest.header)

    def test_a_repeated_header_key_is_rejected(self) -> None:
        with self.assertRaises(self.module.ManifestError):
            self.module.parse_manifest(f"pin {PIN}\npin {PIN}\n")

    def test_an_unknown_header_key_is_rejected(self) -> None:
        with self.assertRaises(self.module.ManifestError):
            self.module.parse_manifest("nonsense value\n")

    def test_the_default_owned_answer_is_false(self) -> None:
        manifest = self.module.parse_manifest("")
        self.assertFalse(manifest.is_owned("anything"))
        self.assertEqual(manifest.files, [])


class RepositoryCase(unittest.TestCase):
    """One case that reads this repository's own manifest: the committed record must hold."""

    def test_the_committed_manifest_describes_this_tree(self) -> None:
        module = load_script("upstream_manifest.py")
        manifest = module.load_manifest(REPO_ROOT / MANIFEST)
        self.assertRegex(manifest.header["pin"], re.compile(r"^[0-9a-f]{40}$"))
        self.assertEqual(manifest.header["carried"], str(len(manifest.files)))
        self.assertTrue(any(record.path == SNAPSHOT for record in manifest.inputs))
        pinned = module.pinned_snapshot_sha256(REPO_ROOT / manifest.tree_path(TOOL))
        self.assertTrue(pinned, "the carried snapshot tool no longer pins a SHA-256")
        recorded = next(record.digest for record in manifest.inputs if record.path == SNAPSHOT)
        self.assertEqual(recorded, pinned)
        for path in ("ccc/cmd/ccc/", "ccc/internal/ccc/", "docs/plans/", ".harness/tests/"):
            self.assertTrue(manifest.is_owned(path), path)
        self.assertFalse(manifest.is_owned(manifest.tree_path("internal/parser/parser.go")),
                         "a carried record's own path must not read as project-owned")

    def test_the_two_modules_declare_one_go_directive(self) -> None:
        """The workflow builds with ``ccc/go.mod``; a carry needing a newer Go must be noticed here.

        ``docs/harness.md`` §CI states the claim -- the workflow, this repository's module and the
        carried tree cannot disagree about the toolchain -- and this is the half a case can hold: in
        the directory layout the two ``go.mod`` files state one ``go`` directive, and this module's
        file declares the layout's one edge (the module path, the requirement, the replace). A pin
        update that raised the carried module's directive without raising ours would leave CI building
        our module with a toolchain the carried code does not accept.
        """
        layout = load_script("upstream_manifest.py").detect_layout(REPO_ROOT)
        if not layout.carry:
            self.skipTest("the root layout has one module: no second directive to compare")
        ours = (REPO_ROOT / layout.module / "go.mod").read_text(encoding="utf-8")
        carried = (REPO_ROOT / layout.carry / "go.mod").read_text(encoding="utf-8")
        self.assertEqual(re.search(r"^go (\S+)$", ours, re.M).group(1),
                         re.search(r"^go (\S+)$", carried, re.M).group(1))
        self.assertIn("module go.kenn.io/agentsview/ccc", ours)
        self.assertIn("replace go.kenn.io/agentsview => ../agentsview", ours)
        self.assertNotIn("go.work", {p.name for p in REPO_ROOT.iterdir()})

    def test_the_root_attributes_keep_our_half_lf(self) -> None:
        """The Windows leg's repair: our half keeps LF under ``core.autocrlf``, the carry keeps its own file.

        Without the root file that checkout wrote every path this repository owns with CRLF, and the
        ``gofmt``, ``test`` and ``citations`` steps failed on the bytes; the carried tree keeps its own
        ``agentsview/.gitattributes``, which governs the paths below it.
        """
        lines = (REPO_ROOT / ".gitattributes").read_text(encoding="utf-8").splitlines()
        self.assertIn("* text=auto eol=lf", lines)
        self.assertTrue((REPO_ROOT / "agentsview" / ".gitattributes").is_file())

    def test_the_declared_normalisation_records_the_bytes_this_tree_stores(self) -> None:
        """The one path upstream's attribute file rewrites must pin the bytes this tree stores.

        Upstream's blob can never be what this tree holds for that path, so a record without a stored
        digest would leave 1.4 MB verified against nothing. The case reads the file as it sits in the
        tree and requires it to be one of the two forms the record names -- the stored bytes a checkout
        writes, or upstream's pre-normalisation bytes that git normalises away -- at that form's size.
        """
        module = load_script("upstream_manifest.py")
        manifest = module.load_manifest(REPO_ROOT / MANIFEST)
        normalised = {record.path: record for record in manifest.stored_deviations}
        self.assertEqual(sorted(normalised),
                         sorted(load_script("upstream-import.py").NORMALISED))
        for path, record in normalised.items():
            self.assertNotEqual(record.stored_digest, record.digest, path)
            digest, size, _ = module.hashed_path(REPO_ROOT, manifest.tree_path(path))
            forms = {record.stored_digest: record.stored_size, record.digest: record.size}
            self.assertIn(digest, forms, f"{path} holds bytes the manifest does not name")
            self.assertEqual(forms[digest], size, path)


class CompareCheckoutCase(unittest.TestCase):
    """The comparison harness must refuse a side that is not a clean checkout of the pin.

    It attributes the dumps it compares -- and, with ``--record``, the oracle it rewrites -- to the
    pinned revision, so a checkout holding local edits would credit this tree's own work to upstream.
    The probe runs through the module's own ``run`` seam: no case here may need a host git.
    """

    def setUp(self) -> None:
        self.compare = load_script("upstream-compare.py")

    def probe(self, status_output: str):
        def run(cmd, cwd=None, env=None):
            if "rev-parse" in cmd:
                return tool_result(cmd, 0, REVISION + "\n", "")
            return tool_result(cmd, 0, status_output, "")
        return run

    def checkout(self, status_output: str) -> Path:
        base = scratch_tree("compare-base-")
        # The base holds the throw-away checkout and nothing else, so it goes with it: registered
        # here, because ``TemporaryDirectory`` removes the directory *inside* the base and the base
        # itself would otherwise be left in the temp root, one per case (measured: the shape the
        # migration's ``dir=`` argument introduced).
        self.addCleanup(shutil.rmtree, base, ignore_errors=True)
        directory = tempfile.TemporaryDirectory(prefix="compare-checkout-", dir=str(base))
        self.addCleanup(directory.cleanup)
        root = Path(directory.name)
        (root / ".git").mkdir()
        return root

    def test_a_clean_checkout_passes(self) -> None:
        with mock.patch.object(self.compare, "run", self.probe("")):
            self.compare.verify_checkout(self.checkout(""), REVISION)

    def test_a_dirty_checkout_is_refused(self) -> None:
        with mock.patch.object(self.compare, "run", self.probe(" M README.md\n")):
            with self.assertRaises(SystemExit) as raised:
                self.compare.verify_checkout(self.checkout(" M README.md\n"), REVISION)
        self.assertIn("local modifications", str(raised.exception))
        self.assertIn("README.md", str(raised.exception))

    def test_a_checkout_at_another_revision_is_refused(self) -> None:
        with mock.patch.object(self.compare, "run", self.probe("")):
            with self.assertRaises(SystemExit) as raised:
                self.compare.verify_checkout(self.checkout(""), PIN)
        self.assertIn("not the pinned", str(raised.exception))


if __name__ == "__main__":
    unittest.main()
