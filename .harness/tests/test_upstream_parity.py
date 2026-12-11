#!/usr/bin/env python3
"""Core parity, gitless, and stored-deviation tests for `.harness/upstream-parity.py`."""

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


class ParityCase(ParityTreeCase, unittest.TestCase):
    """Cases that assert the shipped check's verdicts."""

    def test_a_clean_tree_passes(self) -> None:
        self.assert_clean(*self.tree.run_parity())

    def test_the_pin_source_spelling_is_posix_on_every_platform(self) -> None:
        """A tree path this check names is spelled with forward slashes, whatever the host spells.

        The check prints the pin constant's own path (``reported by …``) and names it in every
        message about it; the manifest's record paths, the layout's lines and the docs all spell tree
        paths POSIX-form, and the migration that gave the line its layout prefix spelled it with a
        host ``str()`` instead -- ``cmd\\ccc\\pin.go`` on Windows alone, in the one job nobody can
        re-run on demand. On *this* host a ``str()`` and an ``as_posix()`` agree, so the shipped
        helper is driven with the path *values* a Windows host hands it (there both operands are
        Windows-flavoured): the same simulation the gate's suite runs for its own walk, and the one
        that makes the difference visible here rather than only in the Windows lane.
        """
        parity = self.tree.parity
        manifests = self.tree.manifest_module
        for header, want in (("", "cmd/ccc/pin.go"),
                             ("layout agentsview/ ccc\n", "ccc/cmd/ccc/pin.go")):
            with self.subTest(layout=want):
                manifest = manifests.parse_manifest(f"pin {PIN}\n{header}")
                self.assertEqual(parity.pin_source_path(manifest), want, header)
                with mock.patch.multiple(parity, Path=PureWindowsPath,
                                         PIN_SOURCE=PureWindowsPath("cmd", "ccc", "pin.go")):
                    self.assertEqual(parity.pin_source_path(manifest), want, header)

    def test_a_modified_carried_file_is_named(self) -> None:
        self.tree.break_carried("src/a.txt", b"alpha changed\n")
        code, output = self.tree.run_parity()
        self.assert_failed(code, output, "src/a.txt")
        self.assertIn("differ from the pinned revision", output)

    def test_a_byte_appended_to_a_carried_file_is_caught(self) -> None:
        self.tree.break_carried("docs/note.md", b"note\n\n")
        self.assert_failed(*self.tree.run_parity(), "docs/note.md")

    def test_a_missing_carried_file_is_named(self) -> None:
        (self.tree.root / "docs/note.md").unlink()
        self.assert_failed(*self.tree.run_parity(), "absent")

    def test_a_carried_file_that_became_a_directory_is_a_failure(self) -> None:
        path = self.tree.root / "docs/note.md"
        path.unlink()
        path.mkdir()
        self.assert_failed(*self.tree.run_parity(), "changed file type")

    def test_a_symlink_record_hashes_the_link_target(self) -> None:
        """git stores a link as its target text, so the same bytes in a file are the same object.

        Every shape this host can hold a link in is run: the file form the seam declares the link for,
        and the host's own real symlink where it can create one, so the rule holds on a host that
        cannot -- and neither shape is what the *file* cases below put at such a path, which is a file
        the run must refuse.
        """
        target = b"a.txt"
        self.tree.add_link_record("src/link", target)
        for name, patches in self.tree.link_shape_runs("src/link", target):
            with self.subTest(shape=name):
                code, output = self.tree.run_parity(**patches)
                self.assert_clean(code, output)
                self.assertIn("symlinks hashed by their link target: 1", output)
                self.assertNotIn("carried link(s) held as a file", output)

    def test_a_link_held_as_a_file_is_a_shape_failure_where_symlinks_are_created(self) -> None:
        """The link's bytes are also a file's bytes, so only the shape can tell the two apart.

        A regular file holding the link's target text is exactly what a checkout that does not create
        symlinks has, and it is *not* what a symlink-enabled checkout has: there the pin's link is a
        link, and this replacement keeps the recorded blob (its bytes are the target text), can keep
        the pinned ``120000`` mode in git's index while a ``skip-worktree`` flag silences
        ``git status`` -- the case below pins that through the git branch -- so a check that accepted
        any file here would certify a carried path whose working-tree type had changed.
        """
        self.tree.write_bytes("src/link", b"a.txt")
        self.tree.add_link_record("src/link", b"a.txt")
        code, output = self.tree.run_parity(git_config_bool=lambda root, key: (True, True))
        self.assert_failed(code, output, "changed file type")
        self.assertIn("src/link", output)

    def test_a_link_held_as_a_file_passes_where_the_checkout_stores_links_that_way(self) -> None:
        """``core.symlinks=false`` is git saying the file form *is* this checkout's representation.

        The allowance has to stay where it applies -- Git for Windows and a checkout made with
        ``core.symlinks=false`` hold exactly this file -- and the run says the shape it accepted instead
        of accepting it silently. The control for the case above: without this, a check that refused
        every file at a link record would pass the shape rule for the wrong reason.
        """
        self.tree.write_bytes("src/link", b"a.txt")
        self.tree.add_link_record("src/link", b"a.txt")
        code, output = self.tree.run_parity(git_config_bool=lambda root, key: (False, True))
        self.assert_clean(code, output)
        self.assertIn("carried link(s) held as a file with the link's target text: 1", output)

    def test_the_platform_answer_decides_a_link_file_form_when_git_cannot_be_asked(self) -> None:
        """With no git at all, the platform decides -- and only a platform that cannot link says yes.

        A tree git cannot enumerate still has the shape rule answered from the working tree, so this is
        where a checkout that cannot create symlinks (and cannot say so through git, having none) is
        read as holding the link's target in a file, while a host whose checkouts do create links reads
        the same file as the wrong shape.
        """
        self.tree.write_bytes("src/link", b"a.txt")
        self.tree.add_link_record("src/link", b"a.txt")
        code, output = self.tree.run_parity(
            symlinks_unavailable=lambda: True, **self.tree.gitless_answers())
        # The shape rule passed (the verdict is the missing file list, not a failed comparison); the
        # disclosure of the shape that was accepted belongs to the git-backed run above, because an
        # INCOMPLETE verdict prints what was *not* checked instead of the run's own summary lines.
        self.assert_incomplete(code, output)
        code, output = self.tree.run_parity(
            symlinks_unavailable=lambda: False, **self.tree.gitless_answers())
        self.assert_failed(code, output, "changed file type")

    def test_a_symlink_configuration_query_that_cannot_answer_fails_the_run(self) -> None:
        """A probe that could not answer must not read as the platform default: that would decide a rule."""
        self.tree.write_bytes("src/link", b"a.txt")
        self.tree.add_link_record("src/link", b"a.txt")
        code, output = self.tree.run_parity(git_config_bool=lambda root, key: (None, False))
        self.assert_failed(code, output, "could not ask git whether this checkout creates symlinks")

    def test_the_platform_answer_a_link_file_form_is_read_from(self) -> None:
        """Both answers of the platform probe, without depending on the host the case runs on.

        The probe is what decides a link's file form when git cannot be asked, and it has two answers:
        a checkout that cannot create symlinks holds the target text in a file, and one that can does
        not. Asserting the answer the *host* gives would pin only one of them, so the platform name is
        answered by the case instead.
        """
        parity = self.tree.parity
        with mock.patch.object(parity, "platform_name", lambda: "nt"):
            self.assertTrue(parity.symlinks_unavailable())
        with mock.patch.object(parity, "platform_name", lambda: "posix"):
            self.assertFalse(parity.symlinks_unavailable())

    def test_a_link_target_in_the_platforms_own_spelling_is_matched(self) -> None:
        """A platform that re-spells a link's target is compared in that spelling, and says so.

        Git for Windows cannot create a link whose target holds ``/``: ``mingw_create_symlink``
        rewrites every separator to ``\\``, so the link this checkout created for the pin's
        ``../../.agents/skills/x`` reads back as ``..\\..\\.agents\\skills\\x`` -- the same
        destination, hashing to no blob the manifest holds. Reading that as drift would fail a correct
        checkout on that platform alone; the fold is the whole allowance, and the run names the links
        it needed it for. Both link shapes this host can hold are run, so a host whose checkouts cannot
        create a symlink tests the fold too -- and a *file* at this path is a different rule, whose own
        cases below pin that the fold is not applied to it.
        """
        pinned, respelled = b"../../.agents/skills/x", b"..\\..\\.agents\\skills\\x"
        self.tree.add_link_record("src/link", pinned)
        for name, patches in self.tree.link_shape_runs("src/link", respelled):
            with self.subTest(shape=name):
                code, output = self.tree.run_parity(platform_name=lambda: "nt", **patches)
                self.assert_clean(code, output)
                self.assertIn("matched in this platform's own spelling: 1", output)

    def test_a_respelled_link_git_reports_changed_is_not_a_second_failure(self) -> None:
        """git on such a host spells that link the same way, so its own comparison decides nothing new.

        ``git status`` compares a symlink by its target's bytes, and on this platform the target the
        checkout *created* is the pin's target in that spelling: git therefore reports a checkout the
        pin itself produces there as differing from its index, and failing on that would fail a correct
        tree for the platform's spelling a second time. The link's content is still verified -- against
        the pin, in that spelling -- and its index entry is still required to be the pinned mode and
        blob, so the rule below is what keeps this narrow: every other path reported as changed is a
        failure, as the case that follows asserts.
        """
        pinned, respelled = b"../../.agents/skills/x", b"..\\..\\.agents\\skills\\x"
        self.tree.add_link_record("src/link", pinned)
        for name, patches in self.tree.link_shape_runs("src/link", respelled):
            with self.subTest(shape=name):
                code, output = self.tree.run_parity(
                    platform_name=lambda: "nt", git_modified=lambda root: {"src/link"}, **patches)
                self.assert_clean(code, output)
                self.assertIn("matched in this platform's own spelling: 1", output)

    def test_a_carried_file_git_reports_changed_is_still_a_failure_on_that_platform(self) -> None:
        """The control for the case above: the exemption is the respelled link's, not the platform's.

        The file's bytes are the pin's, so only git's own answer claims a difference -- which is a
        failure for every path but a link whose target was verified in the platform's spelling.
        """
        code, output = self.tree.run_parity(
            platform_name=lambda: "nt", git_modified=lambda root: {"src/a.txt"})
        self.assert_failed(code, output, "differ from what git stores for them")
        self.assertIn("src/a.txt", output)

    def test_a_link_target_that_platform_does_not_respell_is_drift(self) -> None:
        """The control: the very same target text is drift where the platform writes ``/``.

        A POSIX link whose target holds a backslash names a file with a backslash in its name, not a
        path -- so folding there would accept a target the pin never had. The allowance is asked of
        the platform for exactly this reason.
        """
        pinned, respelled = b"../../.agents/skills/x", b"..\\..\\.agents\\skills\\x"
        self.tree.add_link_record("src/link", pinned)
        for name, patches in self.tree.link_shape_runs("src/link", respelled):
            with self.subTest(shape=name):
                code, output = self.tree.run_parity(platform_name=lambda: "posix", **patches)
                self.assert_failed(code, output, "differ from the pinned revision")
                self.assertIn("src/link", output)

    def test_a_link_target_that_changed_more_than_its_separators_is_drift(self) -> None:
        """Folding separators is the whole allowance: another destination is still drift.

        The link below is the platform's own spelling of a *different* path -- one component changed --
        which is what a link repointed by hand looks like on that platform, so it must fail there as
        well as anywhere else.
        """
        pinned, elsewhere = b"../../.agents/skills/x", b"..\\..\\.agents\\skills\\other"
        self.tree.add_link_record("src/link", pinned)
        for name, patches in self.tree.link_shape_runs("src/link", elsewhere):
            with self.subTest(shape=name):
                code, output = self.tree.run_parity(platform_name=lambda: "nt", **patches)
                self.assert_failed(code, output, "differ from the pinned revision")
                self.assertIn("src/link", output)

    def test_a_file_holding_a_links_respelled_target_is_not_the_link_where_the_host_can_tell(
        self,
    ) -> None:
        """A regular file at a link record is the wrong type on that platform too.

        Its bytes are the target text the platform would store -- folded and all -- which is what a
        check that folded the *shape* question away with the spelling would accept: a checkout that
        creates links creates one here, so a file at this path is a carried path whose working-tree
        type changed.
        """
        self.tree.add_link_record("src/link", b"../../.agents/skills/x")
        self.tree.write_bytes("src/link", b"..\\..\\.agents\\skills\\x")
        code, output = self.tree.run_parity(
            platform_name=lambda: "nt", git_config_bool=lambda root, key: (True, True))
        self.assert_failed(code, output, "changed file type")
        self.assertIn("src/link", output)

    def test_a_file_holding_a_links_respelled_target_is_drift_where_links_are_written_as_files(
        self,
    ) -> None:
        """The file form is compared byte for byte: git writes the pin's bytes into it, not a spelling.

        ``write_file_entry`` copies the blob's contents into the file, so a backslash in a file at a
        ``120000`` record is the file's own content and not a separator this platform spelled for the
        pin's target -- folding it there would accept a link record whose stored bytes changed.
        """
        self.tree.add_link_record("src/link", b"../../.agents/skills/x")
        self.tree.write_bytes("src/link", b"..\\..\\.agents\\skills\\x")
        code, output = self.tree.run_parity(
            platform_name=lambda: "nt", git_config_bool=lambda root, key: (False, True))
        self.assert_failed(code, output, "differ from the pinned revision")
        self.assertIn("src/link", output)

    def test_the_platform_answer_a_links_target_spelling_is_read_from(self) -> None:
        """Both answers of the separator seam, on either host, as the shipped check asks it."""
        parity = self.tree.parity
        with mock.patch.object(parity, "platform_name", lambda: "nt"):
            self.assertTrue(parity.separators_respelled())
        with mock.patch.object(parity, "platform_name", lambda: "posix"):
            self.assertFalse(parity.separators_respelled())

    def test_a_symlink_record_whose_path_is_a_directory_is_a_failure(self) -> None:
        """A link's bytes are its target text, so a third shape at the path is not the pin's link."""
        self.tree.carried["src/link"] = ("120000", b"a.txt")
        (self.tree.root / "src/link").mkdir()
        self.tree.write_manifest()
        code, output = self.tree.run_parity()
        self.assert_failed(code, output, "changed file type")
        self.assertIn("src/link", output)

    def test_an_unowned_extra_file_is_named(self) -> None:
        code, output = self.tree.run_parity(
            tree_files=lambda root: (["src/a.txt", "src/b.sh", "docs/note.md", "stray/thing.txt"], []))
        self.assert_failed(code, output, "stray/thing.txt")
        self.assertIn("neither carried nor project-owned", output)

    def test_an_owned_addition_is_allowed(self) -> None:
        self.tree.write_bytes("project/notes.md", b"ours\n")
        code, output = self.tree.run_parity(
            tree_files=lambda root: (["src/a.txt", "src/b.sh", "docs/note.md", "project/notes.md"], []))
        self.assert_clean(code, output)

    def test_an_untracked_but_present_file_is_checked_too(self) -> None:
        """A tree that has not been committed yet still has to explain every file it would add."""
        code, output = self.tree.run_parity(
            tree_files=lambda root: (["src/a.txt", "src/b.sh", "docs/note.md"], ["scratch.go"]))
        self.assert_failed(code, output, "scratch.go")

    def test_an_index_blob_that_differs_from_the_pin_is_a_failure(self) -> None:
        """What git stores is what a clone receives, so that is what is compared."""
        index = {
            "src/a.txt": ("100644", "0" * 40),
            "src/b.sh": ("100755", blob_sha1(self.tree.carried["src/b.sh"][1])),
            "docs/note.md": ("100644", blob_sha1(self.tree.carried["docs/note.md"][1])),
        }
        code, output = self.tree.run_parity(git_index=lambda root: index, git_modified=lambda root: set())
        self.assert_failed(code, output, "src/a.txt")
        self.assertIn("differ from the pinned revision", output)

    def test_an_index_mode_that_differs_from_the_pin_is_a_failure(self) -> None:
        index = {
            "src/a.txt": ("100755", blob_sha1(self.tree.carried["src/a.txt"][1])),
            "src/b.sh": ("100755", blob_sha1(self.tree.carried["src/b.sh"][1])),
            "docs/note.md": ("100644", blob_sha1(self.tree.carried["docs/note.md"][1])),
        }
        code, output = self.tree.run_parity(git_index=lambda root: index, git_modified=lambda root: set())
        self.assert_failed(code, output, "src/a.txt")
        self.assertIn("changed mode", output)

    def test_a_worktree_that_differs_from_the_index_is_a_failure(self) -> None:
        """Staged-but-cleaned files are not dirty; a working tree git would report as modified is."""
        index = {
            path: (mode, blob_sha1(data)) for path, (mode, data) in self.tree.carried.items()
        }
        code, output = self.tree.run_parity(
            git_index=lambda root: index, git_modified=lambda root: {"docs/note.md"})
        self.assert_failed(code, output, "differ from what git stores")
        self.assertIn("docs/note.md", output)

    def test_a_tree_git_cannot_enumerate_is_incomplete_not_a_pass(self) -> None:
        """A file list nobody could produce is not verification, so the run is INCOMPLETE.

        Both rules that need the list -- an unrecorded file inside the carried tree, and a carried
        path the ignore rules would skip -- pass silently without it. The gate's parity step is
        required and rejects any non-zero outcome, so this verdict can never be quoted as agreement
        with the pin; the script used to exit zero here and the gate used to print a bare PASS.
        """
        code, output = self.tree.run_parity(**self.tree.gitless_answers())
        self.assert_incomplete(code, output)
        self.assertIn("did not run", output)
        self.assertIn("unexplained", output)
        self.assertIn("ignore rules", output)

    def test_an_unanswerable_ignore_probe_fails_instead_of_passing(self) -> None:
        """``ignored_paths`` returning None means "could not ask", which must not read as "fine"."""
        code, output = self.tree.run_parity(ignored_paths=lambda root, paths: None)
        self.assert_failed(code, output, "could not ask git which carried paths are ignored")

    def test_an_index_probe_that_cannot_answer_fails_instead_of_passing(self) -> None:
        """The same rule for the index: a query that failed is not "nothing to verify".

        ``git ls-files -s`` failing while the ordinary file list succeeded used to be read as "this tree
        has no index" -- which skipped both what a fresh clone receives and ``git status``, and still
        reached a verdict. The rule is not conditional on which probe failed: an answer the check needs
        and did not get fails the run, and the message names the query.
        """
        code, output = self.tree.run_parity(git_index=lambda root: None)
        self.assert_failed(code, output, "could not read git's index")
        self.assertIn("git ls-files -s", output)

    def test_an_untracked_probe_that_cannot_answer_fails_instead_of_passing(self) -> None:
        """A failed untracked-file query is not an empty list: that is the answer that looks like a pass.

        ``git ls-files --others --exclude-standard`` refusing used to become ``[]`` here, so every file
        git would add was silently reported as nothing to add and the run passed. The caller now refuses
        the answer by name.
        """
        code, output = self.tree.run_parity(
            tree_files=lambda root: (self.tree.git_known_paths(), None))
        self.assert_failed(code, output, "could not ask git which untracked paths")

    def test_an_ignored_carried_path_fails(self) -> None:
        code, output = self.tree.run_parity(
            ignored_paths=lambda root, paths: ["docs/note.md"])
        self.assert_failed(code, output, "docs/note.md")
        self.assertIn("ignore rules", output)

    def test_a_stale_deviation_fails(self) -> None:
        """A declared deviation whose file holds upstream's own bytes is a declaration out of date.

        The clean tree's ``README.md`` differs from the recorded upstream bytes, which is what a
        declaration means; restoring those bytes has to fail, or the checker would wave through a
        project-owned file that quietly became upstream's copy.
        """
        code, output = self.tree.run_parity()
        self.assert_clean(code, output)
        # Restoring upstream's own bytes at a declared-deviation path has to fail: the file would be
        # carried, not deviated, and the manifest would be lying about which of the two it is.
        self.tree.write_bytes("README.md", self.tree.deviations["README.md"][1])
        code, output = self.tree.run_parity()
        self.assert_failed(code, output, "holds upstream's own bytes")

    def test_a_generated_input_that_changed_fails(self) -> None:
        self.tree.write_bytes(SNAPSHOT, b"different snapshot")
        self.assert_failed(*self.tree.run_parity(), "generated input")

    def test_a_generated_input_is_cross_checked_against_the_carried_tool(self) -> None:
        self.tree.write(TOOL, self.tree.tool_source("0" * 64))
        code, output = self.tree.run_parity()
        self.assert_failed(code, output, "pins")
        self.tree.write(TOOL, "package main\n\n// no constant here\n")
        self.assert_failed(*self.tree.run_parity(), "no longer carries")

    def test_the_docs_must_record_the_pin(self) -> None:
        self.tree.write("docs/upstream.md", "# Upstream\n\nNo revision recorded.\n")
        self.assert_failed(*self.tree.run_parity(), "docs/upstream.md does not record")

    def test_the_cli_must_report_the_pinned_revision(self) -> None:
        self.tree.write("cmd/ccc/pin.go", f'package main\n\nconst upstreamRevision = "{"f" * 40}"\n')
        code, output = self.tree.run_parity()
        self.assert_failed(code, output, "cmd/ccc/pin.go reports")
        (self.tree.root / "cmd/ccc/pin.go").unlink()
        self.assert_failed(*self.tree.run_parity(), "is missing")

    def test_the_executable_bit_is_checked_where_the_platform_has_it(self) -> None:
        """A carried 100755 file that is not executable is a difference, where mode bits exist.

        Windows reports no POSIX mode bits at all, so the same rule answers there by declining to
        check (asserted by the case below) instead of failing every executable file in the tree.
        """
        if os.name == "nt":
            self.assertEqual(self.tree.parity.executable_bit_supported(), False)
            return
        os.chmod(self.tree.root / "src/b.sh", 0o644)
        code, output = self.tree.run_parity(executable_bit_supported=lambda: True)
        self.assert_failed(code, output, "executable bit")

    def test_the_owner_executable_bit_is_the_one_compared_with_the_record(self) -> None:
        """Git's executable mode *is* the owner's execute bit, so ``0655`` is ``100644`` to git.

        A carried ``100755`` file chmod'ed to ``0655`` keeps the group and other execute bits: a
        predicate that asked whether *any* execute bit was set still answers "executable", and with
        ``core.filemode=false`` the pinned index blob, ``git status`` and the recorded bytes all agree
        with the modified tree -- the modification git would record is exactly the owner bit that was
        cleared. The comparison therefore asks for ``S_IXUSR``, the bit git's own mode is derived from.
        """
        if os.name == "nt":
            self.assertEqual(self.tree.parity.executable_bit_supported(), False)
            return
        path = self.tree.root / "src/b.sh"
        os.chmod(path, 0o655)
        self.assertNotEqual(path.stat().st_mode & 0o111, 0, "the case needs the other bits left set")
        code, output = self.tree.run_parity(executable_bit_supported=lambda: True)
        self.assert_failed(code, output, "src/b.sh")
        self.assertIn("changed mode", output)
        self.assertIn("owner-executable bit", output)

    def test_a_platform_without_mode_bits_discloses_them(self) -> None:
        code, output = self.tree.run_parity(executable_bit_supported=lambda: False)
        self.assert_clean(code, output)
        self.assertIn("owner-executable bits not verified", output)

    def test_a_malformed_manifest_fails_with_a_message(self) -> None:
        self.tree.write(MANIFEST, "pin " + PIN + "\nfile\t100644\tdeadbeef\tnot-a-number\tx\n")
        code, output = self.tree.run_parity()
        self.assertEqual(code, 1, output)
        self.assertIn("malformed", output)

    def test_an_unknown_record_kind_is_rejected_by_the_parser(self) -> None:
        with self.assertRaises(self.tree.manifest_module.ManifestError):
            self.tree.manifest_module.parse_manifest("unknown\ta\tb\t1\tc\n")

    def test_the_manifest_round_trips(self) -> None:
        text = (self.tree.root / MANIFEST).read_text(encoding="utf-8")
        parsed = self.tree.manifest_module.parse_manifest(text)
        again = self.tree.manifest_module.parse_manifest(parsed.render())
        self.assertEqual(parsed.header, again.header)
        self.assertEqual([r.line for r in parsed.records], [r.line for r in again.records])
        self.assertTrue(again.is_owned("project/anything.md"))
        self.assertFalse(again.is_owned("src/a.txt"))

    def test_git_object_names_match_gits_own(self) -> None:
        module = self.tree.manifest_module
        self.assertEqual(module.blob_sha1(b""), "e69de29bb2d1d6434b8b29ae775ad8c2e48c5391")
        self.assertEqual(module.blob_sha1(b"hello\n"), "ce013625030ba8dba906f756967f9e9ca394464a")


class GitlessCase(ParityTreeCase, unittest.TestCase):
    """The branch a tree without git takes: the answers that need no file list, then INCOMPLETE.

    Every case here passes ``gitless_answers()`` -- no file list, no index, no status -- because that is
    the one state a tree git cannot enumerate has. What the branch claims is that real drift is still
    *reported as a failure* with its offenders before the run says it could not verify the rest, so a
    tree nobody could enumerate is never read as a tree that holds the pin.
    """

    def test_a_tree_git_cannot_enumerate_still_fails_on_drift_it_can_see(self) -> None:
        """Drift the bytes can answer is a FAIL, not hidden behind the INCOMPLETE verdict."""
        self.tree.break_carried("src/a.txt", b"alpha changed\n")
        code, output = self.tree.run_parity(**self.tree.gitless_answers())
        self.assert_failed(code, output, "src/a.txt")
        self.assertIn("differ from the pinned revision", output)

    def test_stored_bytes_are_verified_against_the_files_own_bytes_without_git(self) -> None:
        """The declared normalisation is answered by the file where there is no index to read.

        The record's stored bytes are what a checkout writes, so the tree's own copy must hash to them;
        the same declaration is answered through the index in ``GitBranchCase``. A copy that holds
        neither the stored bytes nor upstream's own is a failure here too.
        """
        self.tree.add_stored_deviation("README.md", StoredDeviationCase.upstream,
                                       StoredDeviationCase.stored)
        code, output = self.tree.run_parity(**self.tree.gitless_answers())
        self.assert_incomplete(code, output)
        self.tree.write_bytes("README.md", b"locally rewritten\n")
        self.assert_failed(*self.tree.run_parity(**self.tree.gitless_answers()),
                           "neither the bytes this tree stores")

    def test_a_recorded_path_that_is_absent_fails_without_git(self) -> None:
        """The other answer the same rule gives where there is no index: the record is not honoured."""
        self.tree.add_stored_deviation("README.md", StoredDeviationCase.upstream,
                                       StoredDeviationCase.stored)
        self.tree.remove("README.md")
        self.assert_failed(*self.tree.run_parity(**self.tree.gitless_answers()),
                           "the manifest records the bytes this tree stores")

    def test_a_generated_input_that_changed_fails_without_git(self) -> None:
        """The input's hash and its cross-check against the pinned tool need no file list either."""
        self.tree.write_bytes(SNAPSHOT, b"different snapshot")
        self.assert_failed(*self.tree.run_parity(**self.tree.gitless_answers()), "generated input")


class StoredDeviationCase(ParityTreeCase, unittest.TestCase):
    """Cases for a declared deviation this tree carries anyway, with the bytes it stores pinned.

    Such a record is the only carried path whose bytes can never equal upstream's blob (upstream's own
    attribute file rewrites its line endings), so the manifest has to pin the stored digest for the
    checker to verify anything at all. Only its *bytes* are allowed to differ: the rules that need no
    byte comparison treat it as the carried path it is -- the ignore rule here, and the index-backed
    presence, working-tree and mode rules in ``GitBranchCase``.
    """

    upstream = b"upstream\r\nreadme\n"
    stored = b"upstream\nreadme\n"

    def test_the_stored_bytes_are_verified_against_the_record(self) -> None:
        """The bytes this tree stores are checked, and the answer names the path it verified.

        The scaffolding here is a scripted checkout (``index_state``), so this is the index-backed
        answer; the same rule where git cannot answer at all -- verified against the file's own bytes
        -- is pinned in ``GitlessCase``.
        """
        self.tree.add_stored_deviation("README.md", self.upstream, self.stored)
        code, output = self.tree.run_parity()
        self.assert_clean(code, output)
        self.assertIn("declared stored bytes verified: README.md", output)

    def test_a_working_tree_copy_holding_upstreams_bytes_is_disclosed_not_failed(self) -> None:
        """A copy of a worktree the importer wrote holds upstream's bytes; git normalises them away."""
        self.tree.add_stored_deviation("README.md", self.upstream, self.stored)
        self.tree.write_bytes("README.md", self.upstream)
        code, output = self.tree.run_parity()
        self.assert_clean(code, output)
        self.assertIn("working tree still holds upstream's pre-normalisation bytes for: README.md",
                      output)

    def test_stored_bytes_that_drifted_fail(self) -> None:
        self.tree.add_stored_deviation("README.md", self.upstream, self.stored)
        self.tree.write_bytes("README.md", b"locally rewritten\n")
        self.assert_failed(*self.tree.run_parity(), "neither the bytes this tree stores")

    def test_a_recorded_path_that_is_absent_fails(self) -> None:
        """The record pins bytes this tree stores; a checkout that lost the file is not carrying them.

        With git available the index still holds those bytes (which is what a fresh clone would
        receive) and the working tree holds no file -- the git-backed answer this run reports. The
        git-less branch reports the same rule by its record, pinned in ``GitlessCase``.
        """
        self.tree.add_stored_deviation("README.md", self.upstream, self.stored)
        self.tree.remove("README.md")
        self.assert_failed(*self.tree.run_parity(), "holds no file at it")

    def test_a_record_whose_stored_bytes_are_upstreams_own_fails(self) -> None:
        """A declaration whose stored byte *is* upstream's blob declares nothing: it is carried."""
        self.tree.deviations["README.md"] = ("100644", self.upstream, self.upstream)
        self.tree.write_bytes("README.md", self.upstream)
        self.tree.write_manifest()
        self.assert_failed(*self.tree.run_parity(), "carried, not deviated")

    def test_an_ignored_carried_deviation_fails(self) -> None:
        """The normalised path is a carried path, so the ignore rule is asked about it too.

        The answer here is a filter over the paths the check asks about, so this case fails when the
        stored-byte deviation is left out of that list -- which is exactly how an ignore rule that
        would keep the file out of a fresh clone used to pass.
        """
        self.tree.add_stored_deviation("README.md", self.upstream, self.stored)
        code, output = self.tree.run_parity(
            ignored_paths=lambda root, paths: [path for path in paths if path == "README.md"])
        self.assert_failed(code, output, "README.md")
        self.assertIn("ignore rules", output)

    def test_a_stored_deviation_whose_executable_bit_changed_fails(self) -> None:
        """The bytes it stores are verified, but the copy this tree ships is checked for its mode too.

        A declared normalisation is a carried path for every rule but the byte comparison, and the
        bytes cannot answer this: the file holds exactly the declared digest while its mode has been
        changed, and no git-backed answer has to disagree for that to be a difference (a checkout with
        ``core.filemode=false`` never records one). The case below reaches the same rule through the
        git-backed branch, where the index mode and a clean status would both pass it.
        """
        if os.name == "nt":
            self.assertEqual(self.tree.parity.executable_bit_supported(), False)
            return
        self.tree.add_stored_deviation("README.md", self.upstream, self.stored)
        path = self.tree.root / "README.md"
        path.chmod(path.stat().st_mode | 0o111)
        code, output = self.tree.run_parity(executable_bit_supported=lambda: True)
        self.assert_failed(code, output, "README.md")
        self.assertIn("changed mode", output)
        self.assertIn("executable bit", output)

    def test_a_platform_without_mode_bits_discloses_a_stored_deviations_mode_too(self) -> None:
        """The disclosure covers every carried path, not only the ones ``check_files`` iterates.

        The tree carries three files and one stored deviation; a run that only counted the files would
        report three here, and the deviated path's own bit would be silently unchecked rather than
        disclosed as unverifiable.
        """
        self.tree.add_stored_deviation("README.md", self.upstream, self.stored)
        code, output = self.tree.run_parity(executable_bit_supported=lambda: False)
        self.assert_clean(code, output)
        expected = len(self.tree.carried) + len(self.tree.deviations)
        self.assertIn(f"owner-executable bits not verified for {expected} file(s)", output)


if __name__ == "__main__":
    unittest.main()
