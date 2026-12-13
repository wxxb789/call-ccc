#!/usr/bin/env python3
"""Core project-dir, session-bytes, invocation, and selected-arm tests for OMP native check."""

from __future__ import annotations

import argparse
import contextlib
import io
import json
import os
import re
import shlex
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path
from unittest import mock

from omp_test_helpers import (
    HEADER_VALUE,
    LOOPBACK,
    LOOPBACK_SECRET,
    NATIVE_CHECK,
    REMOTE,
    REMOTE_SECRET,
    SCRIPTS,
    TITLE_SLOT_BYTES,
    USERINFO_SECRET,
    abs_host_path,
    entry,
    load_native_check,
    outside_spelling,
    session_file,
    title_slot_line,
)


class ProjectDirCases(unittest.TestCase):
    """The directory OMP files a session under, which is the rule the installer asks."""

    #: The base directories, and the one working directory outside both, resolved the way the rule
    #: resolves a working directory (``abs_host_path``). The bases have to be the host's own spellings
    #: for the temporary and home branches to be reachable on every platform, and the outside case's
    #: expectation depends on the whole resolved path, so its own path does too.
    HOME = abs_host_path("/home/example")
    TMP = abs_host_path("/tmp")
    OUTSIDE = abs_host_path("/srv/work/project")

    #: ``(cwd, want)``, the same cases ``internal/ccc/omp_target_test.go`` pins. Only the outside row's
    #: expectation depends on the whole path: the two shortened branches strip their base, so their
    #: spellings are the same words on every host.
    CASES = (
        ("a directory under the temporary directory",
         abs_host_path("/tmp/work/project"), "-tmp-work-project"),
        ("the temporary directory itself", TMP, "-tmp"),
        ("a directory under the home directory",
         abs_host_path("/home/example/repos/call-ccc"), "-repos-call-ccc"),
        ("the home directory itself", HOME, "-"),
        ("a directory under both, where the temporary one wins",
         abs_host_path("/tmp/home-example/work"), "-tmp-home-example-work"),
        ("a directory outside both", OUTSIDE, outside_spelling(OUTSIDE)),
    )

    def test_the_three_branches(self):
        for name, cwd, want in self.CASES:
            with self.subTest(name):
                self.assertEqual(
                    NATIVE_CHECK.omp_project_dir(cwd, home=self.HOME, tmp=self.TMP), want,
                    f"omp_project_dir({cwd!r})")

    def test_the_spelling_is_not_pis_where_it_differs(self):
        # For a working directory under the home or the temporary directory the two harnesses spell it
        # differently, and OMP moves a session it finds under Pi's spelling into its own directory.
        under_home_path = abs_host_path("/home/example/repos/call-ccc")
        under_home = NATIVE_CHECK.omp_project_dir(under_home_path, home=self.HOME, tmp=self.TMP)
        self.assertEqual(under_home, "-repos-call-ccc")
        self.assertNotEqual(under_home, outside_spelling(under_home_path))
        # A path outside both is the one branch the two harnesses share, and Pi's spelling there is
        # `--<path with separators replaced>--`.
        outside = NATIVE_CHECK.omp_project_dir(self.OUTSIDE, home=self.HOME, tmp=self.TMP)
        self.assertEqual(outside, outside_spelling(self.OUTSIDE))

    def test_a_windows_shaped_path_keeps_its_drive_colon_spelled(self):
        # The harness's own spelling replaces every separator *and* a drive colon (`ompSeparatorSpelling`),
        # so the two are one rule here rather than two: a case that only replaced separators would leave
        # `C:` in the directory name.
        self.assertEqual(NATIVE_CHECK.omp_separator_spelling("C:\\work\\api"), "C--work-api")


class ScalarSpellingCases(unittest.TestCase):
    """How this run spells a value it writes into its own YAML: always a quoted scalar.

    The provider, model and role are the caller's own configuration answers, so an id spelled the way
    YAML itself types a scalar -- ``123``, ``null``, ``yes``, ``2026-11-18`` -- is ordinary, and a home
    written with one of those bare would define a number, a null, a boolean or a timestamp where the
    session binds a string. The Go twin is ``TestOMPYAMLScalarQuotesEveryValue``
    (``internal/ccc/omp_verify_env_test.go``).
    """

    #: The punctuation-free spellings YAML gives a type of its own, and the values holding a character
    #: that can change a document's own shape (punctuation, whitespace) beside the empty value.
    AMBIGUOUS = ("123", "-1", "1e3", "0x1f", "1_000", "null", "~", "true", "yes", "no", "on", ".inf",
                 "2026-11-18")
    STRUCTURAL = ("a:b", "a b", "", "provider#one")

    def test_every_value_is_a_quoted_scalar(self):
        for value in ("example-proxy",) + self.AMBIGUOUS + self.STRUCTURAL:
            with self.subTest(value):
                self.assertEqual(NATIVE_CHECK.yaml_scalar(value), json.dumps(value),
                                 "every value this run writes is a double-quoted scalar")

    def test_a_role_this_run_writes_is_read_back_as_the_same_role(self):
        # The write and the read have to agree: `configured_default_role` is what answers whether a
        # requested turn can run, and it reads the same file this run writes.
        for role in ("proxy/model", "123/123", "null/null", "yes/2026-11-18"):
            with self.subTest(role):
                with tempfile.TemporaryDirectory() as scratch:
                    home = Path(scratch)
                    (home / "config.yml").write_text(
                        f"modelRoles:\n  default: {NATIVE_CHECK.yaml_scalar(role)}\n",
                        encoding="utf-8")
                    self.assertEqual(NATIVE_CHECK.configured_default_role(home), role)


class DefaultRoleCases(unittest.TestCase):
    """The role `configured_default_role` reads out of one home's own `config.yml`.

    A caller's home is *read* to decide whether a real turn is possible, so a valid spelling this read
    misses would say the home names no model while the harness resolves one: the harness answers
    authoritatively (the report's own probe), but the reading must not be wrong about a spelling its own
    YAML writer produces. The field names are read semantically like the seeder's, so a quoted key or
    whitespace before a colon names the same field.
    """

    def role(self, text: str) -> str:
        with tempfile.TemporaryDirectory() as scratch:
            home = Path(scratch)
            (home / "config.yml").write_text(text, encoding="utf-8")
            return NATIVE_CHECK.configured_default_role(home)

    def test_the_block_mapping_is_read(self):
        self.assertEqual(self.role("modelRoles:\n  default: proxy/model\n"), "proxy/model")

    def test_the_flow_mapping_is_read(self):
        # The finding's own spelling: a home whose config.yml is one flow mapping resolves a model like
        # any other, so the read must answer it rather than fall back to "the home names none".
        self.assertEqual(self.role("modelRoles: {default: proxy/model}\n"), "proxy/model")

    def test_a_flow_mapping_beside_other_roles_and_quoting_is_read(self):
        self.assertEqual(
            self.role('modelRoles: { smol: other/small, "default": "proxy/model" }\n'),
            "proxy/model")

    def test_a_single_quoted_role_is_decoded_the_way_yaml_reads_it(self):
        # YAML's only escape inside a single-quoted scalar is a doubled quote, so `''` *is* one quote to
        # the harness's own reader; a read that kept the two characters would answer a role no home
        # defines. The double-quoted spelling beside it decodes JSON's escapes for the same reason.
        self.assertEqual(self.role("modelRoles:\n  default: 'proxy/model''s'\n"), "proxy/model's")
        self.assertEqual(self.role('modelRoles:\n  default: "proxy/model\\u0027s"\n'), "proxy/model's")

    def test_quoted_and_spaced_keys_name_the_same_fields(self):
        self.assertEqual(self.role('"modelRoles" :\n  "default" : proxy/model\n'), 'proxy/model')

    def test_a_spelling_the_reader_cannot_follow_answers_nothing(self):
        # Never a guess: an answer this read cannot make is "", and the harness's own get_state answer,
        # which the conversion probes and reports, is what decides whether a turn can run.
        self.assertEqual(self.role("modelRoles: [a, b]\n"), "")
        self.assertEqual(self.role("modelRoles: {smol: other/small}\n"), "")
        self.assertEqual(self.role('modelRoles: {default: "proxy/model}\n'), "")


class RequestedTurnCases(unittest.TestCase):
    """Whether a requested real turn can run, and what a run records when it cannot.

    `--resume-prompt` is a request for one real turn through the harness: a run that answers it with a
    verdict must have attempted the turn, and a turn that could not be attempted is a failed check, never
    a pass. The model that decides it comes from three answers, and the harness's own get_state answer --
    read out of the conversion's report, where the probe's detail names it -- outranks this run's textual
    reading of a caller's home.
    """

    def test_the_harnesss_own_answer_outranks_an_unreadable_configuration(self):
        target = {"model_provider": "proxy", "model": "model-one"}
        self.assertEqual(NATIVE_CHECK.resolved_report_model(target), "proxy/model-one")
        # The reader answered "" for this home (a spelling it could not follow): the turn must still run.
        self.assertEqual(NATIVE_CHECK.requested_turn_model("", "", target), "proxy/model-one")

    def test_a_half_answer_is_no_answer(self):
        self.assertEqual(NATIVE_CHECK.resolved_report_model({"model_provider": "proxy"}), "")
        self.assertEqual(NATIVE_CHECK.resolved_report_model({"model": "model-one"}), "")
        self.assertEqual(NATIVE_CHECK.requested_turn_model("", "", {}), "")

    def test_the_seeded_and_read_roles_are_answers_too(self):
        self.assertEqual(NATIVE_CHECK.requested_turn_model("proxy/model-one", "", {}), "proxy/model-one")
        self.assertEqual(NATIVE_CHECK.requested_turn_model("", "proxy/model-two", {}), "proxy/model-two")

    def test_an_unattempted_turn_is_a_failed_check_not_a_pass(self):
        saved = list(NATIVE_CHECK.RESULTS)
        self.addCleanup(NATIVE_CHECK.RESULTS.__setitem__, slice(None), saved)
        NATIVE_CHECK.RESULTS.clear()
        output = io.StringIO()
        with contextlib.redirect_stdout(output):
            NATIVE_CHECK.record_unavailable_requested_turn("EXPECTED")
        self.assertEqual([state for _, state, _ in NATIVE_CHECK.RESULTS], ["FAIL"],
                         "an unattempted requested turn must not be recorded as a skip a verdict ignores")
        self.assertIn("not attempted", output.getvalue())
        self.assertIn("--expect 'EXPECTED' was left unchecked", output.getvalue())
        verdict_output = io.StringIO()
        with contextlib.redirect_stdout(verdict_output):
            code = NATIVE_CHECK.verdict("")
        self.assertEqual(code, 1, "a run with an unattempted requested turn must not exit 0")
        self.assertIn("RESULT: FAIL", verdict_output.getvalue())


class SessionBytesCases(unittest.TestCase):
    """What the check makes of a written session's own bytes."""

    def test_the_assistant_pair_is_required_on_every_assistant_record(self):
        with tempfile.TemporaryDirectory() as scratch:
            directory = Path(scratch)
            complete = session_file(directory, "complete.jsonl", "".join([
                entry(type="title", title=""),
                entry(type="session", version=3, id="s", cwd="/tmp/x"),
                entry(type="message", message={"role": "user", "content": []}),
                entry(type="message", message={"role": "assistant", "model": "m", "provider": "p"}),
            ]))
            assistants, without = NATIVE_CHECK.assistant_records_without_pair(complete)
            self.assertEqual((assistants, without), (1, 0))

            for name, message in (
                ("no-provider.jsonl", {"role": "assistant", "model": "m", "provider": ""}),
                ("no-model.jsonl", {"role": "assistant", "model": "", "provider": "p"}),
                ("neither.jsonl", {"role": "assistant"}),
            ):
                path = session_file(directory, name, entry(type="message", message=message))
                assistants, without = NATIVE_CHECK.assistant_records_without_pair(path)
                self.assertEqual((assistants, without), (1, 1), name)

    def test_the_first_line_must_be_the_fixed_width_title_slot(self):
        with tempfile.TemporaryDirectory() as scratch:
            directory = Path(scratch)
            good = session_file(directory, "good.jsonl", title_slot_line('{"type":"title","title":""}'))
            width, is_title = NATIVE_CHECK.title_slot_line(good)
            self.assertEqual((width, is_title), (TITLE_SLOT_BYTES, True))

            short = session_file(directory, "short.jsonl", '{"type":"title","title":""}\n')
            width, is_title = NATIVE_CHECK.title_slot_line(short)
            self.assertTrue(is_title)
            self.assertNotEqual(width, TITLE_SLOT_BYTES, "a short line must not pass the width check")

            header_first = session_file(directory, "header-first.jsonl",
                                        entry(type="session", version=3, id="s"))
            width, is_title = NATIVE_CHECK.title_slot_line(header_first)
            self.assertFalse(is_title, "a file whose first line is not the slot must not pass")

    def test_the_model_visible_roles_walk_the_files_own_path(self):
        # The file: a header, the binding, the conversation, a compaction boundary and a message after
        # it -- plus an assistant record nothing hangs off (the branch the conversation left) and a
        # custom record after the boundary. The loader rebuilds context from the *path* it walks from the
        # file's last entry back through `parentId`, so the abandoned record is recorded history and the
        # compaction entry on the path is the boundary.
        text = "".join([
            title_slot_line('{"type":"title","title":""}'),
            entry(type="session", version=3, id="s", cwd="/tmp/x"),
            entry(type="model_change", id="bind", parentId=None, model="p/m"),
            entry(type="message", id="u1", parentId="bind", message={"role": "user"}),
            entry(type="message", id="a1", parentId="u1", message={"role": "assistant"}),
            entry(type="message", id="abandoned", parentId="u1", message={"role": "assistant"}),
            entry(type="message", id="u2", parentId="a1", message={"role": "user"}),
            entry(type="compaction", id="c1", parentId="u2", summary="earlier turns"),
            entry(type="custom", id="x1", parentId="c1", customType="session_exit"),
            entry(type="message", id="a2", parentId="x1", message={"role": "assistant"}),
        ])
        self.assertEqual(NATIVE_CHECK.omp_model_visible_roles(text), ["compactionSummary", "assistant"])

        # With no compaction on the path the roles are every message the path holds, in order.
        plain = "".join([
            entry(type="session", version=3, id="s", cwd="/tmp/x"),
            entry(type="model_change", id="bind", parentId=None, model="p/m"),
            entry(type="message", id="u1", parentId="bind", message={"role": "user"}),
            entry(type="message", id="a1", parentId="u1", message={"role": "assistant"}),
        ])
        self.assertEqual(NATIVE_CHECK.omp_model_visible_roles(plain), ["user", "assistant"])

    def test_the_binding_is_read_the_way_the_harness_reads_it(self):
        with_binding = "".join([
            entry(type="session", version=3, id="s", cwd="/tmp/x"),
            entry(type="model_change", id="bind", parentId=None, model="home-provider/home-model"),
            entry(type="message", id="a1", parentId="bind",
                  message={"role": "assistant", "model": "source-model", "provider": "source-provider"}),
        ])
        self.assertEqual(NATIVE_CHECK.session_binding(with_binding),
                         ("home-provider", "home-model"))

        # Without a binding the pair the records carry is the answer, and a `model_change` that names no
        # `<provider>/<model>` is not one: the harness cannot resolve it either.
        without_binding = "".join([
            entry(type="session", version=3, id="s", cwd="/tmp/x"),
            entry(type="message", id="a1", parentId=None,
                  message={"role": "assistant", "model": "model-one", "provider": "provider-one"}),
            entry(type="message", id="a2", parentId="a1",
                  message={"role": "assistant", "model": "model-two", "provider": "provider-two"}),
        ])
        self.assertEqual(NATIVE_CHECK.session_binding(without_binding), ("provider-two", "model-two"))

        unusable = entry(type="model_change", id="bind", parentId=None, model="no-slash")
        self.assertEqual(NATIVE_CHECK.session_binding(unusable), ("", ""))


class ReportedInvocationCases(unittest.TestCase):
    """The printed resume line, read the way a POSIX shell reads it.

    OMP's line names **two** assignments -- the data directory and the directory inside it that holds the
    session's file -- because measured on 18.18.7 the harness resolves a session from the second: naming
    the `sessions` root above it answers that no such session is installed. A line that lost the second
    one would still look like a resume line, which is why the whole word vector is compared.
    """

    HOME = "/tmp/omp check home"          # a space, so the renderer has to quote it
    WORKSPACE = "/tmp/the workspace"
    SESSION = "01a1eba9-6b83-7ef6-b318-efae1673c2db"
    PROJECT_DIR = "-tmp-the-workspace"

    def invocation(self, session_dir: str | None = None) -> str:
        home = f"{NATIVE_CHECK.OMP_HOME_ENV}='{self.HOME}'"
        tree = session_dir if session_dir is not None else (
            f"{NATIVE_CHECK.OMP_SESSION_DIR_ENV}="
            f"'{NATIVE_CHECK.omp_session_tree(self.HOME, self.PROJECT_DIR)}'")
        return f"cd '{self.WORKSPACE}' && {home} {tree} omp --resume {self.SESSION}"

    def test_the_printed_line_names_the_directory_that_holds_the_file(self):
        home = self.HOME
        tree = NATIVE_CHECK.omp_session_tree(home, self.PROJECT_DIR)
        self.assertEqual(tree, f"{home}/{NATIVE_CHECK.OMP_SESSIONS_SUBDIR}/{self.PROJECT_DIR}")
        self.assertTrue(NATIVE_CHECK.reported_invocation(
            self.invocation(), self.WORKSPACE, home, NATIVE_CHECK.OMP_HOME_ENV,
            ["omp", "--resume", self.SESSION],
            session_dir_env=NATIVE_CHECK.OMP_SESSION_DIR_ENV, session_dir=tree))

    def test_a_line_without_the_session_directory_is_not_the_invocation(self):
        home = self.HOME
        tree = NATIVE_CHECK.omp_session_tree(home, self.PROJECT_DIR)
        missing = f"cd '{self.WORKSPACE}' && {NATIVE_CHECK.OMP_HOME_ENV}='{home}' omp --resume {self.SESSION}"
        self.assertFalse(NATIVE_CHECK.reported_invocation(
            missing, self.WORKSPACE, home, NATIVE_CHECK.OMP_HOME_ENV,
            ["omp", "--resume", self.SESSION],
            session_dir_env=NATIVE_CHECK.OMP_SESSION_DIR_ENV, session_dir=tree))
        # The sessions root above the project directory is exactly what the harness answers "not found"
        # for, and it is not this invocation either.
        root = f"{home}/{NATIVE_CHECK.OMP_SESSIONS_SUBDIR}"
        self.assertFalse(NATIVE_CHECK.reported_invocation(
            self.invocation(session_dir=f"{NATIVE_CHECK.OMP_SESSION_DIR_ENV}='{root}'"),
            self.WORKSPACE, home, NATIVE_CHECK.OMP_HOME_ENV, ["omp", "--resume", self.SESSION],
            session_dir_env=NATIVE_CHECK.OMP_SESSION_DIR_ENV, session_dir=tree))

    def test_a_quoted_assignment_is_not_read_as_the_invocation(self):
        home = self.HOME
        tree = NATIVE_CHECK.omp_session_tree(home, self.PROJECT_DIR)
        # Both assignments are quoted: with only the home one quoted the line also names no sessions
        # tree, and the case could not tell the spelling rule from the missing word. This line carries
        # every word of the right invocation, so the spelling is the only thing that refuses it.
        quoted = (f"cd '{self.WORKSPACE}' && '{NATIVE_CHECK.OMP_HOME_ENV}={home}' "
                  f"'{NATIVE_CHECK.OMP_SESSION_DIR_ENV}={tree}' omp --resume {self.SESSION}")
        self.assertFalse(NATIVE_CHECK.reported_invocation(
            quoted, self.WORKSPACE, home, NATIVE_CHECK.OMP_HOME_ENV, ["omp", "--resume", self.SESSION],
            session_dir_env=NATIVE_CHECK.OMP_SESSION_DIR_ENV, session_dir=tree))

    def test_a_quoted_second_assignment_is_not_read_as_the_invocation(self):
        """The line the renderer really writes -- the home assignment first, its own value quoted -- with
        the *sessions-tree* assignment, the one the renderer writes second, spelled as a single quoted
        word. A shell reads `'NAME=value'` as the program to run, so nothing sets the tree and the harness
        resolves the session from nowhere; the words alone are the invocation's, which is why the spelling
        rule has to require every assignment the word vector carries and not only the one that leads."""
        home = self.HOME
        tree = NATIVE_CHECK.omp_session_tree(home, self.PROJECT_DIR)
        quoted = (f"cd '{self.WORKSPACE}' && {NATIVE_CHECK.OMP_HOME_ENV}='{home}' "
                  f"'{NATIVE_CHECK.OMP_SESSION_DIR_ENV}={tree}' omp --resume {self.SESSION}")
        self.assertEqual(
            shlex.split(quoted),
            ["cd", self.WORKSPACE, "&&", f"{NATIVE_CHECK.OMP_HOME_ENV}={home}",
             f"{NATIVE_CHECK.OMP_SESSION_DIR_ENV}={tree}", "omp", "--resume", self.SESSION],
            "the line's own words are not the invocation's, so the case would not be about the spelling")
        self.assertFalse(NATIVE_CHECK.reported_invocation(
            quoted, self.WORKSPACE, home, NATIVE_CHECK.OMP_HOME_ENV, ["omp", "--resume", self.SESSION],
            session_dir_env=NATIVE_CHECK.OMP_SESSION_DIR_ENV, session_dir=tree))


class VerdictCases(unittest.TestCase):
    """The verdict a run reports, without a harness, a model or a scratch tree."""

    def test_a_missing_harness_is_incomplete_rather_than_a_pass(self):
        with tempfile.TemporaryDirectory() as scratch:
            absent = str(Path(scratch) / "omp-does-not-exist")
            output = io.StringIO()
            with contextlib.redirect_stdout(output):
                code = NATIVE_CHECK.main(["--omp", absent])
            self.assertEqual(code, 2)
            printed = output.getvalue()
            self.assertIn("RESULT: INCOMPLETE", printed)
            self.assertIn("not on PATH", printed)


def selection_document(state: str = "verified", **plan_overrides) -> dict:
    """One selected conversion's report, with the plan block's members overridable per case."""
    plan = {"records": 2, "planned_emit": 1, "planned_omit": 1, "emitted": 1, "omitted": 1}
    plan.update(plan_overrides)
    return {
        "conversion": {
            "state": "converted",
            "selection": {
                "spec": "0-1",
                "ordinal_space": {"records": 2},
                "included": {"count": 1},
                "excluded": {"count": 1},
                "necessities_added": {"count": 0},
            },
            "record_dispositions": [
                {"position": 0, "planned": "emit", "disposition": "emitted", "items": 1},
                {"position": 1, "planned": "omit", "disposition": "omitted", "items": 0},
            ],
        },
        "verification": {"structure": {"state": state, "selection": plan}},
    }


class SelectedArmReportChecks(unittest.TestCase):
    """The selected arm's report checks: the selection it says it performed, one disposition row per
    record in the read's order, and the plan check the offline read-back performed against the file.

    The cases drive the shipped function in-process, one layer per defect, so a check that stopped
    reading the report -- or read another field than the one it names -- turns its own case red.
    """

    def run_checks(self, document: dict):
        before = len(NATIVE_CHECK.RESULTS)
        try:
            with contextlib.redirect_stdout(io.StringIO()):
                NATIVE_CHECK._check_selection(argparse.Namespace(selection="0-1"), document)
            return {name: state for name, state, _ in NATIVE_CHECK.RESULTS[before:]}
        finally:
            del NATIVE_CHECK.RESULTS[before:]

    def test_a_matching_report_passes_every_check(self) -> None:
        states = self.run_checks(selection_document())
        self.assertTrue(states)
        self.assertEqual({state for state in states.values()}, {"PASS"}, states)

    def test_a_mismatched_plan_check_turns_its_own_case_red(self) -> None:
        states = self.run_checks(selection_document(emitted=0))
        self.assertEqual(states.get("the offline read-back verified the selected artifact against its plan"),
                         "FAIL", states)

    def test_a_missing_selection_block_is_named(self) -> None:
        document = selection_document()
        del document["conversion"]["selection"]
        states = self.run_checks(document)
        self.assertEqual(states.get("the conversion reports the selection it performed"), "FAIL", states)

    def test_a_planned_emit_row_with_no_item_turns_its_case_red(self) -> None:
        document = selection_document()
        document["conversion"]["record_dispositions"][0]["items"] = 0
        states = self.run_checks(document)
        self.assertEqual(
            states.get("every planned-emit record was emitted with at least one target item"), "FAIL", states)

    def test_a_disposition_table_that_loses_a_record_turns_its_case_red(self) -> None:
        document = selection_document()
        document["conversion"]["record_dispositions"].pop()
        states = self.run_checks(document)
        self.assertEqual(
            states.get("the disposition table accounts for every record the read surfaced"), "FAIL", states)

    def test_a_failed_round_trip_turns_the_plan_check_its_own_case_red(self) -> None:
        states = self.run_checks(selection_document(state="not-verified"))
        self.assertEqual(
            states.get("the offline read-back verified the selected artifact against its plan"),
            "FAIL", states)


class SelectedArmNativeViewChecks(unittest.TestCase):
    """The selected arm's native expectation is the harness's own ``get_messages`` answer.

    The unflagged arm compares the loader's roles with a walk this script re-derives from the file; the
    selected arm must not, because the goal's native claim is about the harness's own view. The case
    stubs the loader's answer, asserts the markers against it in both directions, and asserts that the
    mirror comparison is not recorded at all -- a selected run that still compared roles would fail this
    last assertion rather than pass by reading the file.
    """

    SESSION = "01a1e228-bb01-7f31-9a0d-5c9e6f2d7b10"

    def setUp(self) -> None:
        self.home = Path(tempfile.mkdtemp(prefix="ccc-selected-omp-home-"))
        self.addCleanup(shutil.rmtree, self.home, ignore_errors=True)
        self.workspace = Path("workspace")
        self.messages_mode = "ok"
        self.state_message_count = 2
        self.installed = (self.home / NATIVE_CHECK.OMP_SESSIONS_SUBDIR
                          / NATIVE_CHECK.omp_project_dir(str(self.workspace))
                          / f"2026-01-01T00-00-00-000Z_{self.SESSION}.jsonl")
        self.installed.parent.mkdir(parents=True)
        self.installed.write_bytes((
            title_slot_line(json.dumps({"type": "title", "v": 1, "title": "",
                                        "updatedAt": "2026-01-01T00:00:00.000Z", "pad": ""}))
            + entry(type="session", version=3, id=self.SESSION)
            + entry(type="model_change", id="bind0001", parentId=None,
                    model="home-proxy/home-model", resolvedModelIsFallback=False)
            + entry(type="message", id="msg00001", parentId="bind0001",
                    message={"role": "assistant", "content": [{"type": "text",
                                                              "text": "the kept answer"}],
                             "model": "home-model", "provider": "home-proxy"})
        ).encode("utf-8"))

    def ask_loader(self, omp, loader_home, session_dir, cwd, session_id, timeout=90):
        copy = loader_home / NATIVE_CHECK.OMP_SESSIONS_SUBDIR / self.installed.parent.name / self.installed.name
        if session_id != self.SESSION:
            return subprocess.CompletedProcess(
                args=[], returncode=1, stdout="",
                stderr=f"Error: Session \"{session_id}\" not found.")
        state = json.dumps({"type": "response", "command": "get_state", "success": True,
                            "data": {"sessionId": self.SESSION, "messageCount": self.state_message_count,
                                     "sessionFile": str(copy)}})
        messages = json.dumps({"type": "response", "command": "get_messages", "success": True,
                               "data": {"messages": [
                                   {"role": "user", "content": "the kept prompt"},
                                   {"role": "assistant", "content": [
                                       {"type": "text", "text": "the kept answer"}]},
                               ]}})
        if self.messages_mode == "empty":
            messages = json.dumps({"type": "response", "command": "get_messages", "success": True,
                                   "data": {"messages": []}})
        elif self.messages_mode == "failed":
            messages = json.dumps({"type": "response", "command": "get_messages", "success": False})
        elif self.messages_mode == "null":
            messages = json.dumps({"type": "response", "command": "get_messages", "success": True,
                                   "data": {"messages": None}})
        return subprocess.CompletedProcess(args=[], returncode=0,
                                           stdout=state + "\n" + messages + "\n", stderr="")

    def run_loader(self, **kwargs):
        before = len(NATIVE_CHECK.RESULTS)
        try:
            with mock.patch.object(NATIVE_CHECK, "ask_omp_loader", self.ask_loader), \
                    contextlib.redirect_stdout(io.StringIO()):
                NATIVE_CHECK._check_omp_loader("omp", self.home, self.workspace, self.installed,
                                               self.SESSION, ["assistant"], named_home=True,
                                               selection=True, **kwargs)
            return {name: state for name, state, _ in NATIVE_CHECK.RESULTS[before:]}
        finally:
            del NATIVE_CHECK.RESULTS[before:]

    def test_the_markers_are_asserted_against_the_loaders_own_answer(self) -> None:
        states = self.run_loader(markers=("the kept prompt", "the kept answer"),
                                 excluded=("the excluded answer",))
        for marker in ("the kept prompt", "the kept answer"):
            self.assertEqual(
                states.get(f"the loader's own view holds the selected history: {marker!r}"), "PASS", states)
        self.assertEqual(
            states.get("the loader's own view omits the excluded history: 'the excluded answer'"),
            "PASS", states)
        self.assertNotIn("the loader's own message list is the file's model-visible history", states,
                         "the selected arm compared the loader with a mirror of the file")

    def test_an_excluded_marker_the_loader_shows_turns_its_case_red(self) -> None:
        states = self.run_loader(markers=("the kept prompt",), excluded=("the kept answer",))
        self.assertEqual(
            states.get("the loader's own view omits the excluded history: 'the kept answer'"), "FAIL", states)

    def test_an_expected_marker_the_loader_does_not_show_turns_its_case_red(self) -> None:
        states = self.run_loader(markers=("a text the loader never built",))
        self.assertEqual(
            states.get("the loader's own view holds the selected history: 'a text the loader never built'"),
            "FAIL", states)

    def test_an_empty_get_messages_answer_turns_its_own_case_red(self) -> None:
        self.messages_mode = "empty"
        states = self.run_loader(excluded=("the kept answer",))
        self.assertEqual(
            states.get("the loader's own view holds the selected history (get_messages answered)"),
            "FAIL", states)
        self.assertNotIn("the loader's own view omits the excluded history: 'the kept answer'", states)

    def test_a_failed_get_messages_answer_turns_its_own_case_red(self) -> None:
        self.messages_mode = "failed"
        states = self.run_loader(markers=("the kept prompt",), excluded=("the kept answer",))
        self.assertEqual(
            states.get("the loader's own view holds the selected history (get_messages answered)"),
            "FAIL", states)
        self.assertNotIn("the loader's own view omits the excluded history: 'the kept answer'", states)
        self.assertNotIn("the loader's own view holds the selected history: 'the kept prompt'", states)

    def test_a_null_message_list_is_a_named_failure_not_a_crash(self) -> None:
        self.messages_mode = "null"
        states = self.run_loader(excluded=("the kept answer",))
        self.assertEqual(
            states.get("the loader's own view holds the selected history (get_messages answered)"),
            "FAIL", states)

    def test_a_get_state_count_that_disagrees_with_get_messages_is_refused(self) -> None:
        self.state_message_count = 1
        states = self.run_loader(markers=("the kept prompt",))
        self.assertEqual(states.get("the harness's own loader answers about the installed session"),
                         "FAIL", states)


class AssistantProviderChecks(unittest.TestCase):
    """The selected arm's target-projection provider claims, read against the binding record alone."""

    def session(self, entries: list[dict]) -> Path:
        directory = Path(tempfile.mkdtemp(prefix="ccc-selected-provider-"))
        self.addCleanup(shutil.rmtree, directory, ignore_errors=True)
        path = directory / "session.jsonl"
        path.write_bytes("".join(json.dumps(entry) + "\n" for entry in entries).encode("utf-8"))
        return path

    def binding(self, provider: str = "home-proxy", model: str = "home-model") -> dict:
        return {"type": "model_change", "id": "bind0001", "parentId": None,
                "model": f"{provider}/{model}", "resolvedModelIsFallback": False}

    def assistant(self, provider: str, model: str = "home-model") -> dict:
        return {"type": "message", "id": "msg00001", "parentId": "bind0001",
                "message": {"role": "assistant", "content": [{"type": "text", "text": "kept"}],
                            "model": model, "provider": provider}}

    def run_checks(self, installed: Path):
        before = len(NATIVE_CHECK.RESULTS)
        try:
            with contextlib.redirect_stdout(io.StringIO()):
                NATIVE_CHECK.check_assistant_providers(installed, "claude")
            return {name: state for name, state, _ in NATIVE_CHECK.RESULTS[before:]}
        finally:
            del NATIVE_CHECK.RESULTS[before:]

    def test_the_binding_provider_passes_both_claims(self) -> None:
        states = self.run_checks(self.session([self.binding(), self.assistant("home-proxy")]))
        self.assertEqual(set(states.values()), {"PASS"}, states)
        self.assertEqual(len(states), 2)

    def test_a_stamped_provider_without_a_binding_is_refused(self) -> None:
        states = self.run_checks(self.session([self.assistant("wrong-provider")]))
        self.assertEqual(
            states.get("every assistant record's provider is the target home's own answer"), "FAIL", states)

    def test_the_sources_label_as_a_provider_is_refused(self) -> None:
        states = self.run_checks(self.session([self.binding(), self.assistant("claude")]))
        self.assertEqual(
            states.get("no assistant record carries the source's harness label as its provider"),
            "FAIL", states)

    def test_no_assistant_record_fails_both_claims_rather_than_passing_vacuously(self) -> None:
        states = self.run_checks(self.session([self.binding()]))
        for name in ("every assistant record's provider is the target home's own answer",
                     "no assistant record carries the source's harness label as its provider"):
            self.assertEqual(states.get(name), "FAIL", states)


class SelectionArgumentChecks(unittest.TestCase):
    """The selected arm's own argument surface, answered before any source is read or harness is run."""

    def run_main(self, argv: list[str]) -> int:
        with contextlib.redirect_stdout(io.StringIO()), contextlib.redirect_stderr(io.StringIO()):
            return NATIVE_CHECK.main(argv)

    def test_the_selected_arm_is_refused_for_the_other_direction(self) -> None:
        self.assertEqual(self.run_main(["--direction", "omp-to-claude", "--selection", "0-3"]), 2)

    def test_markers_without_a_selection_are_refused(self) -> None:
        self.assertEqual(self.run_main(["--marker", "a text"]), 2)

    def test_a_non_default_specification_without_markers_is_refused(self) -> None:
        self.assertEqual(self.run_main(["--selection", "0-1"]), 2)


if __name__ == "__main__":
    unittest.main()
