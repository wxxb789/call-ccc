#!/usr/bin/env python3
"""Core regression tests for `.harness/opencode-native-check.py` (invocation, env, resume, planted)."""

from __future__ import annotations

import contextlib
import copy
import io
import json
import os
import shlex
import subprocess
import tempfile
import unittest
from pathlib import Path, PureWindowsPath
from unittest import mock

from opencode_test_helpers import (
    ANSWER,
    NATIVE_CHECK,
    NATIVE_COMMON,
    OPENCODE,
    PATH_FLAVOURS,
    SCRIPTS,
    SESSION,
    TURN_OUTPUT_MARKER,
    UNKNOWN,
    codex_invocation,
    completed,
    conversion_report_of,
    document,
    invocation,
    load_native_check,
    recorded,
    rollout_records_of,
    turn_target,
    vector_check,
)


class HarnessInvocationSpelling(unittest.TestCase):
    """``--standalone`` stands after the subcommand: the spelling the route's own invocation uses."""

    def test_the_flag_stands_after_the_subcommand(self) -> None:
        self.assertEqual(
            NATIVE_CHECK.opencode_arguments(["run", "--session", SESSION, "--", "hello"]),
            ["run", "--standalone", "--session", SESSION, "--", "hello"])
        self.assertEqual(NATIVE_CHECK.opencode_arguments(["session", "export", SESSION]),
                         ["session", "--standalone", "export", SESSION])
        self.assertEqual(NATIVE_CHECK.opencode_arguments(["debug", "agents"]),
                         ["debug", "--standalone", "agents"])

    def test_the_turn_does_not_carry_the_flag_past_the_terminator(self) -> None:
        """The defect this rule exists for, driven through the turn the resume stage runs: the turn is
        the report's own exec-form vector with the prompt substituted for its placeholder, the flag stands
        on the subcommand's own side of the ``--`` terminator, and the vector named the session this
        check's own reader resolved."""
        calls: list[list[str]] = []

        def fake_run(command, cwd=None, env=None, timeout=None, replace_env=False):
            calls.append(list(command))
            return completed(stdout=ANSWER)

        args = mock.Mock(resume_prompt="say hello", expect=None)
        target = turn_target()
        with mock.patch.object(NATIVE_CHECK, "run", side_effect=fake_run), \
             mock.patch.object(NATIVE_CHECK, "export_document",
                               side_effect=[(document(3), "ok", 0),
                                            (document(6, answer=ANSWER), "ok", 0)]):
            with recorded():
                NATIVE_CHECK._run_turn(args, target, OPENCODE, Path("/data"),
                                       Path("/data/opencode/opencode.db"), Path("/workspace"))
        self.assertEqual(len(calls), 1)
        turn = calls[0]
        self.assertEqual(turn, [OPENCODE, "run", "--standalone", "--session", SESSION, "--", "say hello"],
                         "the turn is not the reported invocation with the prompt substituted")
        self.assertLess(turn.index("--standalone"), turn.index("--"),
                        f"the flag is on the prompt's side of the terminator: {turn}")
        self.assertLess(turn.index("--standalone"), turn.index("--session"))

    def test_a_turn_whose_reported_invocation_is_not_this_turns_never_runs(self) -> None:
        """A report whose exec vector names another session is not this conversion's turn: the check
        records the failure and runs nothing, instead of running a corrected command of its own."""
        calls: list[list[str]] = []

        def fake_run(command, cwd=None, env=None, timeout=None, replace_env=False):
            calls.append(list(command))
            return completed(stdout=ANSWER)

        target = turn_target(session_id=UNKNOWN)
        target["session_id"] = SESSION
        with mock.patch.object(NATIVE_CHECK, "run", side_effect=fake_run):
            with recorded() as results:
                NATIVE_CHECK._run_turn(mock.Mock(resume_prompt="a turn", expect=None), target, OPENCODE,
                                       Path("/data"), Path("/data/opencode/opencode.db"),
                                       Path("/workspace"))
                states = {name: state for name, state, _ in results}
        self.assertEqual(calls, [], "a turn ran although the reported invocation named another session")
        self.assertEqual(states["the turn ran through the printed invocation and exited 0"], "FAIL")


class HarnessEnvironment(unittest.TestCase):
    """Every harness command this check runs gets the check's own complete environment: the data root
    named and (for the setup commands) the database override removed, so an inherited ``OPENCODE_DB``
    cannot send the command to a store this run did not choose -- and the Go side, which genuinely removes
    the name there, and the setup the check's own commands run against are then the same store. The resume
    turn is the exception, and only in shape: it runs the environment the *report* names, which pins the
    store's own database file (a printed line can set a variable but not remove one), so this check's
    case asserts the reported pin reaches the child over the caller's inherited value. What these cases
    read is the environment that reaches ``subprocess.run``, not the dictionary the check built: the
    pre-fix shape merged that dictionary onto this process's own environment, which restores the removed
    name.

    Each case drives both path flavours (``PATH_FLAVOURS``) and compares against ``str`` of the object the
    check was handed: the check writes that object's own spelling, and a spelled-out ``/data`` holds only
    on a host where a path written with a leading slash spells back the same -- not on Windows, where
    ``str(Path("/data"))`` is ``\\data``, the answer the ``windows-latest`` job gave this pair."""

    #: The data root and store handed to the check, as text: each case spells them with the path flavour it
    #: drives the check with, so no separator is hard-coded for one host.
    DATA_ROOT = "/data"
    STORE = "/data/opencode/opencode.db"

    def test_one_harness_command_removes_an_inherited_database_override(self) -> None:
        for flavour in PATH_FLAVOURS:
            with self.subTest(flavour=flavour.__name__):
                data_root = flavour(self.DATA_ROOT)
                captured: dict = {}

                def fake_subprocess_run(command, **kwargs):
                    captured["command"] = list(command)
                    captured["env"] = dict(kwargs.get("env") or {})
                    return completed(stdout="{}")

                with mock.patch.dict(os.environ, {"OPENCODE_DB": "/tmp/caller-elsewhere.db"}), \
                     mock.patch.object(NATIVE_COMMON.subprocess, "run", side_effect=fake_subprocess_run):
                    NATIVE_CHECK.ask_opencode("opencode", ["session", "export", SESSION], data_root)
                    # The removal is the child's: this process still carries the caller's own value.
                    self.assertEqual(os.environ.get("OPENCODE_DB"), "/tmp/caller-elsewhere.db")
                self.assertIn("env", captured, "no harness command reached subprocess.run")
                environment = captured["env"]
                self.assertNotIn("OPENCODE_DB", environment,
                                 "an inherited database override reached the harness command")
                self.assertEqual(environment.get(NATIVE_CHECK.OPENCODE_DATA_ROOT_ENV), str(data_root),
                                 "the check's own data root did not reach the harness command")

    def test_the_resume_turn_runs_the_reported_store_over_an_inherited_override(self) -> None:
        for flavour in PATH_FLAVOURS:
            with self.subTest(flavour=flavour.__name__):
                data_root, store = flavour(self.DATA_ROOT), flavour(self.STORE)
                captured: list[dict[str, str]] = []

                def fake_subprocess_run(command, **kwargs):
                    captured.append(dict(kwargs.get("env") or {}))
                    return completed(stdout="{}")

                target = turn_target(flavour)
                with mock.patch.dict(os.environ, {"OPENCODE_DB": "/tmp/caller-elsewhere.db"}), \
                     mock.patch.object(NATIVE_COMMON.subprocess, "run", side_effect=fake_subprocess_run), \
                     mock.patch.object(NATIVE_CHECK, "export_document",
                                       side_effect=[(document(3), "ok", 0),
                                                    (document(6, answer=ANSWER), "ok", 0)]):
                    with recorded():
                        NATIVE_CHECK._run_turn(mock.Mock(resume_prompt="a turn", expect=ANSWER),
                                               target, OPENCODE, data_root, store, flavour("/workspace"))
                    # The override is the child's to drop: this process still carries the caller's own value.
                    self.assertEqual(os.environ.get("OPENCODE_DB"), "/tmp/caller-elsewhere.db")
                self.assertEqual(len(captured), 1, "the turn did not reach subprocess.run")
                environment = captured[0]
                self.assertEqual(environment.get(NATIVE_CHECK.OPENCODE_DB_ENV), str(store),
                                 "the turn did not run the store the report pinned")
                self.assertEqual(environment.get(NATIVE_CHECK.OPENCODE_DATA_ROOT_ENV), str(data_root))


class PrintedInvocation(unittest.TestCase):
    """The printed line is read the way a POSIX shell reads it: the ``cd``, the data root, the store's own
    database pinned beside it, then the arguments -- and the reported ``resume_environment`` is the same
    pair. A line that names the root but not the store is another invocation: a caller's inherited
    ``OPENCODE_DB`` would decide which store it reads, and ``run --session <id>`` *creates* a session for
    an id the store does not hold (measured), so the pasted line could run in empty history under the
    converted identity instead of refusing it.

    Each case builds its line with ``invocation`` -- the quoting ``renderInvocation`` itself applies -- and
    drives every path flavour in ``PATH_FLAVOURS``, so the Windows spelling is exercised on this host too:
    the hand-spelling without that quoting read back as the invocation only where ``str(Path(...))`` holds
    no backslash, which is the ``windows-latest`` job's answer and not this one's."""

    #: The paths the report's own two halves name, as text: each case spells them with its path flavour, so
    #: no separator or drive letter is hard-coded for one host.
    DATA_ROOT = "/data"
    STORE = "/data/opencode/opencode.db"
    WORKSPACE = "/workspace"

    def target(self, flavour=Path, environment: dict | None = None) -> dict:
        # The report's own two halves: each argument vector the report prints begins with the program
        # word, and each command is that vector beside the environment assignments the renderer sorts.
        target = turn_target(flavour)
        if environment is not None:
            target["resume_environment"] = environment
        for field, arguments_field in (("resume_command", "resume_arguments"),
                                       ("exec_resume_command", "exec_resume_arguments")):
            target[field] = invocation(flavour(self.WORKSPACE), target["resume_environment"],
                                       target[arguments_field])
        return target

    def check(self, target: dict, flavour=Path) -> dict[str, str]:
        with recorded() as records:
            NATIVE_CHECK._check_invocation(target, OPENCODE, flavour(self.WORKSPACE),
                                           flavour(self.DATA_ROOT), flavour(self.STORE))
            return {name: state for name, state, _ in records}

    def test_a_line_pinning_the_store_reads_as_the_invocation(self) -> None:
        for flavour in PATH_FLAVOURS:
            with self.subTest(flavour=flavour.__name__):
                states = self.check(self.target(flavour), flavour)
                self.assertEqual(
                    states["the report names the environment the printed invocation sets"], "PASS")
                self.assertEqual(
                    states["the printed resume_command reads as a POSIX shell line naming the session"],
                    "PASS")
                self.assertEqual(
                    states["the printed exec_resume_command reads as a POSIX shell line naming the session"],
                    "PASS")
                self.assertEqual(states[vector_check("resume_arguments", "the empty prompt")], "PASS")
                self.assertEqual(
                    states[vector_check("exec_resume_arguments", f"the {NATIVE_CHECK.PROMPT_PLACEHOLDER!r} placeholder")],
                    "PASS")

    def test_a_line_naming_only_the_root_is_not_the_invocation(self) -> None:
        for flavour in PATH_FLAVOURS:
            with self.subTest(flavour=flavour.__name__):
                environment = {NATIVE_CHECK.OPENCODE_DATA_ROOT_ENV: str(flavour(self.DATA_ROOT))}
                states = self.check(self.target(flavour, environment=environment), flavour)
                self.assertEqual(
                    states["the report names the environment the printed invocation sets"], "FAIL")
                self.assertEqual(
                    states["the printed resume_command reads as a POSIX shell line naming the session"],
                    "FAIL")

    def test_a_quoted_second_assignment_is_not_the_invocation(self) -> None:
        """The line's words are the invocation's to the last one, and the assignment the renderer writes
        *second* is spelled as one quoted word: a shell reads `'XDG_DATA_HOME=/data'` as the *program* to
        run, so the data root is never set and the harness opens the caller's own -- while the word vector,
        which throws the quoting away, reads back as the invocation. The spelling rule therefore requires
        every assignment the vector carries, and not only the one the line opens with (which is
        ``OPENCODE_DB`` here, the renderer's sorted names putting the database first)."""
        for flavour in PATH_FLAVOURS:
            with self.subTest(flavour=flavour.__name__):
                target = self.target(flavour)
                environment = target["resume_environment"]
                for field, arguments_field in (("resume_command", "resume_arguments"),
                                               ("exec_resume_command", "exec_resume_arguments")):
                    target[field] = invocation(flavour(self.WORKSPACE), environment,
                                               target[arguments_field],
                                               whole_quoted=NATIVE_CHECK.OPENCODE_DATA_ROOT_ENV)
                self.assertEqual(
                    NATIVE_COMMON.shell_words(target["resume_command"]),
                    [NATIVE_COMMON.CD_WORD, str(flavour(self.WORKSPACE)), NATIVE_COMMON.OPERATOR_WORD,
                     *[f"{name}={environment[name]}" for name in sorted(environment)],
                     *target["resume_arguments"]],
                    "the line's own words are not the invocation's, so the case would not be about the "
                    "spelling")
                states = self.check(target, flavour)
                self.assertEqual(
                    states["the printed resume_command reads as a POSIX shell line naming the session"],
                    "FAIL")
                self.assertEqual(
                    states["the printed exec_resume_command reads as a POSIX shell line naming the session"],
                    "FAIL")

    def test_a_pair_agreeing_with_itself_but_naming_another_session_is_not_this_turn(self) -> None:
        """The rule the review round's fifth finding is about: the line checks compare each rendered
        command with the report's own vector, so a consistently wrong pair -- another session, no
        ``--standalone``, the wrong prompt word -- can agree with itself. The vectors are read against this
        check's own harness and this conversion's session, so those pairs fail on the vector's own record
        while the line records still pass."""
        cases = (
            ("another session", lambda target: target.update({
                "resume_arguments": [OPENCODE, "run", "--standalone", "--session", UNKNOWN, "--", ""],
                "exec_resume_arguments": [OPENCODE, "run", "--standalone", "--session", UNKNOWN, "--",
                                          NATIVE_CHECK.PROMPT_PLACEHOLDER]})),
            ("no --standalone", lambda target: target.update({
                "resume_arguments": [OPENCODE, "run", "--session", SESSION, "--", ""],
                "exec_resume_arguments": [OPENCODE, "run", "--session", SESSION, "--",
                                          NATIVE_CHECK.PROMPT_PLACEHOLDER]})),
            ("the wrong prompt word", lambda target: target.update({
                "resume_arguments": [OPENCODE, "run", "--standalone", "--session", SESSION, "--", "hello"],
                "exec_resume_arguments": [OPENCODE, "run", "--standalone", "--session", SESSION, "--",
                                          "hello"]})),
        )
        for name, mutate in cases:
            with self.subTest(case=name):
                target = self.target(Path)
                mutate(target)
                for field, arguments_field in (("resume_command", "resume_arguments"),
                                               ("exec_resume_command", "exec_resume_arguments")):
                    target[field] = invocation(Path(self.WORKSPACE), target["resume_environment"],
                                               target[arguments_field])
                states = self.check(target, Path)
                # The line and the vector agree word for word; what fails is the vector's own reading.
                self.assertEqual(
                    states["the printed exec_resume_command reads as a POSIX shell line naming the session"],
                    "PASS")
                self.assertEqual(states[vector_check("exec_resume_arguments",
                                                     f"the {NATIVE_CHECK.PROMPT_PLACEHOLDER!r} placeholder")],
                                 "FAIL")


class ResumeStage(unittest.TestCase):
    """One real turn is a resumed session only when the harness's own reader reads the store differently
    afterwards, and the answer printed is the harness's own."""

    def drive(self, before: dict, after: dict, stdout: str = ANSWER,
              expect: str | None = ANSWER) -> list[tuple[str, str, str]]:
        args = mock.Mock(resume_prompt="a turn", expect=expect)
        target = turn_target()
        with mock.patch.object(NATIVE_CHECK, "run", return_value=completed(stdout=stdout)), \
             mock.patch.object(NATIVE_CHECK, "export_document",
                               side_effect=[(before, "ok", 0), (after, "ok", 0)]):
            with recorded() as results:
                NATIVE_CHECK._run_turn(args, target, OPENCODE, Path("/data"),
                                       Path("/data/opencode/opencode.db"), Path("/workspace"))
                return list(results)

    def test_a_grown_session_is_a_resumed_session(self) -> None:
        results = self.drive(document(3), document(6, answer=ANSWER))
        states = {name: state for name, state, _ in results}
        self.assertEqual(states["the turn ran through the printed invocation and exited 0"], "PASS")
        self.assertEqual(states["the turn grew the installed session, through the harness's own reader"],
                         "PASS")
        self.assertEqual(states["the session's own records were not rewritten by the turn"], "PASS")
        self.assertEqual(states["the turn's own answer is in the session the harness reads"], "PASS")
        self.assertIn(f"the turn's answer contains '{ANSWER}'", states)

    def test_a_turn_without_expected_text_is_verified_by_its_own_answer(self) -> None:
        """``--expect`` is optional: without it the needle is the harness's own printed answer, so a turn
        that answered and appended its records is a resumed session rather than a failure for a flag the
        caller did not pass."""
        results = self.drive(document(3), document(6, answer=ANSWER), expect=None)
        states = {name: state for name, state, _ in results}
        self.assertEqual(states["the turn ran through the printed invocation and exited 0"], "PASS")
        self.assertEqual(states["the turn's own answer is in the session the harness reads"], "PASS")
        self.assertNotIn(f"the turn's answer contains '{ANSWER}'", states,
                         "a run without --expect recorded an expected-substring check")

    def test_a_turn_whose_answer_is_not_in_the_session_is_not_a_resumed_session(self) -> None:
        results = self.drive(document(3), document(6, answer="some other words"), expect=None)
        states = {name: state for name, state, _ in results}
        self.assertEqual(states["the turn ran through the printed invocation and exited 0"], "PASS")
        self.assertEqual(states["the turn's own answer is in the session the harness reads"], "FAIL",
                         "the printed answer was not compared with the appended assistant evidence")

    def test_a_turn_that_left_the_store_reading_the_same_is_not_a_resumed_session(self) -> None:
        results = self.drive(document(3), document(3))
        states = {name: state for name, state, _ in results}
        self.assertEqual(states["the turn ran through the printed invocation and exited 0"], "PASS")
        self.assertEqual(states["the turn grew the installed session, through the harness's own reader"],
                         "FAIL")
        self.assertEqual(states["the turn's own answer is in the session the harness reads"], "FAIL")

    def test_the_answer_is_printed_under_the_marker(self) -> None:
        stdout = io.StringIO()
        with contextlib.redirect_stdout(stdout):
            self.drive(document(3), document(6))
        printed = stdout.getvalue()
        self.assertIn(TURN_OUTPUT_MARKER, printed)
        marker_line, _, block = printed.partition(TURN_OUTPUT_MARKER)
        self.assertIn(ANSWER, block, f"the answer is not printed under the marker: {printed!r}")

    def test_a_session_rewritten_by_the_turn_is_reported(self) -> None:
        """The turn's own records are appended; a harness that rewrote the conversation it was resumed
        from is the case the prefix rule is about."""
        before = document(3)
        after = document(6, answer=ANSWER)
        after["messages"][0] = {"id": "msg_0", "type": "user", "text": "edited"}
        results = self.drive(before, after)
        states = {name: state for name, state, _ in results}
        self.assertEqual(states["the session's own records were not rewritten by the turn"], "FAIL")
        self.assertEqual(states["the turn grew the installed session, through the harness's own reader"],
                         "PASS")


class HarnessAnswers(unittest.TestCase):
    """What the harness's own answers mean: a refusal names its id, a failed listing is not an empty one,
    and a document the harness did not parse is no document."""

    def test_the_harnesss_own_lines_are_read_whole(self) -> None:
        """The readings mirror the route's own installer (``openCodeImportAnswer`` and
        ``openCodeRefusalNamesSession``): the words after the harness's marker must be this id and nothing
        else. A diagnostic that merely mentions the id -- measured: a timed-out command's recorded stderr
        echoes its own command line, which names the session it was asked about -- is not the harness's
        answer about it, and reading it as one would call a store free that nobody showed to be."""
        wanted = NATIVE_CHECK.UNRELATED_SESSION
        self.assertTrue(NATIVE_CHECK.harness_line_names(
            f"Session not found: {wanted}\n", NATIVE_CHECK.SESSION_NOT_FOUND, wanted))
        self.assertTrue(NATIVE_CHECK.harness_line_names(
            f"  Imported session: {wanted}  \n", NATIVE_CHECK.IMPORT_ACKNOWLEDGMENT, wanted))
        self.assertFalse(NATIVE_CHECK.harness_line_names(
            f"timed out after 300s: opencode session export {wanted}\n",
            NATIVE_CHECK.SESSION_NOT_FOUND, wanted))
        self.assertFalse(NATIVE_CHECK.harness_line_names(
            f"Session not found: {wanted}/sibling\n", NATIVE_CHECK.SESSION_NOT_FOUND, wanted))
        self.assertFalse(NATIVE_CHECK.harness_line_names(
            f"Session not found: {NATIVE_CHECK.UNKNOWN_SESSION}\n", NATIVE_CHECK.SESSION_NOT_FOUND, wanted))

    def test_export_answers_the_document_and_the_refusal(self) -> None:
        answered = completed(stdout=json.dumps(document(2)))
        with mock.patch.object(NATIVE_CHECK, "ask_opencode", return_value=answered):
            exported, words, status = NATIVE_CHECK.export_document("opencode", Path("/data"), SESSION)
        self.assertEqual((exported or {}).get("info", {}).get("id"), SESSION)
        self.assertEqual(status, 0)
        self.assertEqual(json.loads(words)["info"]["id"], SESSION)

        refused = completed(stderr=f"Session not found: {UNKNOWN}\n", returncode=1)
        with mock.patch.object(NATIVE_CHECK, "ask_opencode", return_value=refused):
            exported, words, status = NATIVE_CHECK.export_document("opencode", Path("/data"), UNKNOWN)
        self.assertIsNone(exported)
        self.assertEqual(status, 1)
        self.assertIn(UNKNOWN, words)

    def test_an_unparsed_answer_is_no_document(self) -> None:
        with mock.patch.object(NATIVE_CHECK, "ask_opencode",
                               return_value=completed(stdout="not a document")):
            exported, _, status = NATIVE_CHECK.export_document("opencode", Path("/data"), SESSION)
        self.assertIsNone(exported, f"exit {status} with an unparsed answer reported a document")

    def test_a_failed_listing_is_not_an_empty_one(self) -> None:
        with mock.patch.object(NATIVE_CHECK, "ask_opencode",
                               return_value=completed(stderr="boom", returncode=1)):
            listing, words = NATIVE_CHECK.session_list("opencode", Path("/data"), Path("/workspace"))
        self.assertIsNone(listing, f"a failed listing reported {listing!r}")
        self.assertIn("boom", words)

        with mock.patch.object(NATIVE_CHECK, "ask_opencode", return_value=completed(stdout="[]")):
            listing, _ = NATIVE_CHECK.session_list("opencode", Path("/data"), Path("/workspace"))
        self.assertEqual(listing, [])

    def test_a_listing_that_is_not_an_array_is_no_listing(self) -> None:
        with mock.patch.object(NATIVE_CHECK, "ask_opencode",
                               return_value=completed(stdout=json.dumps({"sessions": []}))):
            listing, _ = NATIVE_CHECK.session_list("opencode", Path("/data"), Path("/workspace"))
        self.assertIsNone(listing)


class PlantedSession(unittest.TestCase):
    """The planted session is written through the harness's own importer and removed through its own
    delete, and both are recorded as checks."""

    def test_the_planted_document_carries_the_members_the_importer_requires(self) -> None:
        planted = NATIVE_CHECK.unrelated_document()
        self.assertEqual(sorted(planted["info"]),
                         ["cost", "id", "location", "projectID", "time", "tokens"])
        self.assertEqual(sorted(planted["info"]["tokens"]), ["cache", "input", "output", "reasoning"])
        self.assertEqual(sorted(planted["info"]["tokens"]["cache"]), ["read", "write"])
        self.assertIn("updated", planted["info"]["time"])
        self.assertEqual(planted["info"]["location"]["directory"],
                         str(NATIVE_CHECK.UNRELATED_DIRECTORY))
        message = planted["messages"][0]
        self.assertEqual(sorted(message), ["files", "id", "text", "time", "type"])
        self.assertEqual(message["type"], "user",
                         "an assistant message would need the members this check does not plant")

    def test_an_already_exists_answer_is_not_a_planting(self) -> None:
        """The harness answers ``Session already exists`` on stderr with exit 0: a run that read only the
        exit status would report a planting it did not make."""
        answered = completed(stderr="Session already exists\n")
        with tempfile.TemporaryDirectory() as scratch, \
             mock.patch.object(NATIVE_CHECK, "ask_opencode", return_value=answered):
            planted, detail = NATIVE_CHECK.plant_unrelated("opencode", Path("/data"), Path(scratch))
        self.assertFalse(planted, detail)

    def test_a_planting_names_the_id_the_harness_answered(self) -> None:
        answered = completed(stdout=f"Imported session: {NATIVE_CHECK.UNRELATED_SESSION}\n")
        with tempfile.TemporaryDirectory() as scratch, \
             mock.patch.object(NATIVE_CHECK, "ask_opencode", return_value=answered):
            planted, detail = NATIVE_CHECK.plant_unrelated("opencode", Path("/data"), Path(scratch))
        self.assertTrue(planted, detail)

    def test_an_import_that_failed_after_committing_is_reconciled_as_a_publication(self) -> None:
        """The window the route's own installer reconciles, in this check's own planting: measured on
        2.2.5 the harness commits the session and can still fail or be killed before it answers, so a run
        that read only the exit status would leave its own fixture in a caller-named store -- where its
        fixed id makes every later run's planting meet ``Session already exists``. The acknowledgment the
        timed-out import printed is its first answer; the harness's own reader is the next."""
        deadline = completed(stdout=f"Imported session: {NATIVE_CHECK.UNRELATED_SESSION}\n",
                             stderr=f"timed out after {NATIVE_CHECK.HARNESS_TIMEOUT}s: opencode session "
                                    f"import …\n", returncode=-1)
        document = completed(stdout=json.dumps(NATIVE_CHECK.unrelated_document()))
        with tempfile.TemporaryDirectory() as scratch, \
             mock.patch.object(NATIVE_CHECK, "ask_opencode", side_effect=[deadline, document]):
            published, detail = NATIVE_CHECK.plant_unrelated("opencode", Path("/data"), Path(scratch))
        self.assertTrue(published, detail)
        self.assertIn(NATIVE_CHECK.UNRELATED_SESSION, detail)
        self.assertIn("reader", detail, "the reconciliation does not say which answer decided it")

    def test_an_import_that_failed_without_its_reader_confirming_is_unresolved(self) -> None:
        """An acknowledgment the harness's own reader does not confirm is neither: the run must not call
        it published (its cleanup would delete a session it cannot show is its own) and must not call the
        store empty either."""
        answered = completed(stdout=f"Imported session: {NATIVE_CHECK.UNRELATED_SESSION}\n", returncode=1)
        refused = completed(stderr=f"Session not found: {NATIVE_CHECK.UNRELATED_SESSION}\n", returncode=1)
        with tempfile.TemporaryDirectory() as scratch, \
             mock.patch.object(NATIVE_CHECK, "ask_opencode", side_effect=[answered, refused]):
            published, detail = NATIVE_CHECK.plant_unrelated("opencode", Path("/data"), Path(scratch))
        self.assertFalse(published, detail)
        self.assertIn("unresolved", detail)

    def test_an_import_with_no_answer_at_all_is_not_a_publication(self) -> None:
        answered = completed(stderr="the importer refused this planting\n", returncode=1)
        refused = completed(stderr=f"Session not found: {NATIVE_CHECK.UNRELATED_SESSION}\n", returncode=1)
        with tempfile.TemporaryDirectory() as scratch, \
             mock.patch.object(NATIVE_CHECK, "ask_opencode", side_effect=[answered, refused]):
            published, detail = NATIVE_CHECK.plant_unrelated("opencode", Path("/data"), Path(scratch))
        self.assertFalse(published)
        self.assertIn("refused", detail)

    def test_a_store_holding_this_checks_own_leftover_has_it_removed_before_planting(self) -> None:
        """An id planted by an earlier run whose cleanup never ran would block this one (``Session already
        exists``). A store holding *this check's own fixture* under it -- recognised by the document its
        own reader answers, which nothing else writes -- has it removed through the harness's own delete,
        and only then is the id free to plant."""
        verbs: list[list[str]] = []
        present = {"session": True}

        def fake_ask(opencode, verb, data_root, cwd=None, timeout=None):
            verbs.append(list(verb))
            if verb[1] == "export":
                if present["session"]:
                    return completed(stdout=json.dumps(NATIVE_CHECK.unrelated_document()))
                return completed(stderr=f"Session not found: {verb[2]}\n", returncode=1)
            if verb[1] == "delete":
                present["session"] = False
                return completed(stdout=f"Session {verb[2]} deleted\n")
            raise AssertionError(f"unexpected harness verb {verb}")

        with mock.patch.object(NATIVE_CHECK, "ask_opencode", side_effect=fake_ask):
            with recorded() as results:
                free = NATIVE_CHECK.clear_own_unrelated_leftover("opencode", Path("/data"))
                states = [(name, state) for name, state, _ in results]
        self.assertTrue(free)
        self.assertIn(["session", "delete", NATIVE_CHECK.UNRELATED_SESSION], verbs)
        self.assertEqual(states, [
            ("an earlier run's own unrelated fixture is removed before this run plants", "PASS"),
        ])

    def test_a_foreign_session_under_that_id_is_left_alone(self) -> None:
        """The id is fabricated, but a store is the caller's: a session under it whose own document is not
        this check's fixture is never deleted, and the run says so instead."""
        foreign = NATIVE_CHECK.unrelated_document()
        foreign["messages"][0]["text"] = "a session this check did not write"
        verbs: list[list[str]] = []

        def fake_ask(opencode, verb, data_root, cwd=None, timeout=None):
            verbs.append(list(verb))
            if verb[1] == "export":
                return completed(stdout=json.dumps(foreign))
            raise AssertionError(f"unexpected harness verb {verb}")

        with mock.patch.object(NATIVE_CHECK, "ask_opencode", side_effect=fake_ask):
            with recorded() as results:
                free = NATIVE_CHECK.clear_own_unrelated_leftover("opencode", Path("/data"))
                states = [(name, state) for name, state, _ in results]
        self.assertFalse(free)
        self.assertEqual(verbs, [["session", "export", NATIVE_CHECK.UNRELATED_SESSION]])
        self.assertEqual(states, [("the id this run plants is free in the store", "FAIL")])

    def test_a_leftover_the_importer_rewrote_is_still_recognised(self) -> None:
        """The store's own export of this check's fixture is not byte-identical to the planted document:
        the harness's importer recomputes ``info.projectID`` from the session's directory and rewrites
        ``info.time.updated`` with the import's own instant (measured on 2.2.5). Those two members are
        normalized on both sides, so the leftover is still recognised and removed -- a comparison that
        demanded the planted bytes would leave this check's own fixture blocking every later run."""
        verbs: list[list[str]] = []
        present = {"session": True}
        rewritten = NATIVE_CHECK.unrelated_document()
        rewritten["info"]["projectID"] = "470c8549ef01a2a9d3c85b22965766cefc874134"
        rewritten["info"]["time"]["updated"] = 1794990087265

        def fake_ask(opencode, verb, data_root, cwd=None, timeout=None):
            verbs.append(list(verb))
            if verb[1] == "export":
                if present["session"]:
                    return completed(stdout=json.dumps(rewritten))
                return completed(stderr=f"Session not found: {verb[2]}\n", returncode=1)
            if verb[1] == "delete":
                present["session"] = False
                return completed(stdout=f"Session {verb[2]} deleted\n")
            raise AssertionError(f"unexpected harness verb {verb}")

        with mock.patch.object(NATIVE_CHECK, "ask_opencode", side_effect=fake_ask):
            with recorded() as results:
                free = NATIVE_CHECK.clear_own_unrelated_leftover("opencode", Path("/data"))
                states = [(name, state) for name, state, _ in results]
        self.assertTrue(free)
        self.assertIn(["session", "delete", NATIVE_CHECK.UNRELATED_SESSION], verbs)
        self.assertEqual(states, [
            ("an earlier run's own unrelated fixture is removed before this run plants", "PASS"),
        ])

    def test_a_leftover_a_caller_continued_is_left_alone(self) -> None:
        """A leftover that has received the caller's own history since -- a turn appended by a run in that
        session -- holds records this check never wrote. Recognising the fixture by any single member of it
        would delete that history with it, so the recognition is the whole document, and the continued
        session is left exactly as found: no delete is attempted."""
        continued = NATIVE_CHECK.unrelated_document()
        continued["messages"].append({
            "id": "msg_continued_0000000000000",
            "type": "assistant",
            "time": {"created": 1760000001000, "completed": 1760000002000},
            "agent": "build",
            "model": {"id": "m", "providerID": "p"},
            "content": [{"type": "text", "text": "the caller's own turn"}],
        })
        verbs: list[list[str]] = []

        def fake_ask(opencode, verb, data_root, cwd=None, timeout=None):
            verbs.append(list(verb))
            if verb[1] == "export":
                return completed(stdout=json.dumps(continued))
            raise AssertionError(f"unexpected harness verb {verb}")

        with mock.patch.object(NATIVE_CHECK, "ask_opencode", side_effect=fake_ask):
            with recorded() as results:
                free = NATIVE_CHECK.clear_own_unrelated_leftover("opencode", Path("/data"))
                states = [(name, state) for name, state, _ in results]
        self.assertFalse(free)
        self.assertEqual(verbs, [["session", "export", NATIVE_CHECK.UNRELATED_SESSION]])
        self.assertEqual(states, [("the id this run plants is free in the store", "FAIL")])

    def test_a_leftover_whose_recorded_record_changed_is_left_alone(self) -> None:
        """A leftover whose recorded message was rewritten -- its ``files`` member moved, say -- is not the
        document this check planted, and the id and the original text alone must not authorise deleting
        it."""
        modified = NATIVE_CHECK.unrelated_document()
        modified["messages"][0]["files"] = ["/tmp/a-file-the-fixture-never-recorded"]
        verbs: list[list[str]] = []

        def fake_ask(opencode, verb, data_root, cwd=None, timeout=None):
            verbs.append(list(verb))
            if verb[1] == "export":
                return completed(stdout=json.dumps(modified))
            raise AssertionError(f"unexpected harness verb {verb}")

        with mock.patch.object(NATIVE_CHECK, "ask_opencode", side_effect=fake_ask):
            with recorded() as results:
                free = NATIVE_CHECK.clear_own_unrelated_leftover("opencode", Path("/data"))
                states = [(name, state) for name, state, _ in results]
        self.assertFalse(free)
        self.assertEqual(verbs, [["session", "export", NATIVE_CHECK.UNRELATED_SESSION]])
        self.assertEqual(states, [("the id this run plants is free in the store", "FAIL")])

    def test_a_store_holding_nothing_under_that_id_is_free(self) -> None:
        refused = completed(stderr=f"Session not found: {NATIVE_CHECK.UNRELATED_SESSION}\n", returncode=1)
        with mock.patch.object(NATIVE_CHECK, "ask_opencode", return_value=refused):
            with recorded() as results:
                free = NATIVE_CHECK.clear_own_unrelated_leftover("opencode", Path("/data"))
                states = [(name, state) for name, state, _ in results]
        self.assertTrue(free)
        self.assertEqual(states, [("the id this run plants is free in the store", "PASS")])

    def test_a_store_that_could_not_answer_is_not_free(self) -> None:
        """A probe that could not answer is not the store's own refusal: the id is not shown to be free,
        so the run plants nothing into it -- which is also what keeps the reconciliation from calling a
        session this run never published its own and deleting it."""
        overran = completed(stderr=f"timed out after {NATIVE_CHECK.HARNESS_TIMEOUT}s: opencode session "
                                   f"export {NATIVE_CHECK.UNRELATED_SESSION}\n", returncode=-1)
        with mock.patch.object(NATIVE_CHECK, "ask_opencode", return_value=overran):
            with recorded() as results:
                free = NATIVE_CHECK.clear_own_unrelated_leftover("opencode", Path("/data"))
                states = [(name, state) for name, state, _ in results]
        self.assertFalse(free)
        self.assertEqual(states, [("the id this run plants is free in the store", "FAIL")])

    def test_a_leftover_the_reader_still_holds_is_not_read_as_removed(self) -> None:
        """The removal is checked, not assumed: a delete that answered and a store that still holds the
        session is a leftover that is still there, so the id is not free and this run plants nothing --
        otherwise the import would meet ``Session already exists`` and the report would say the id was
        cleared."""
        def fake_ask(opencode, verb, data_root, cwd=None, timeout=None):
            if verb[1] == "delete":
                return completed(stdout=f"Session {verb[2]} deleted\n")
            return completed(stdout=json.dumps(NATIVE_CHECK.unrelated_document()))

        with mock.patch.object(NATIVE_CHECK, "ask_opencode", side_effect=fake_ask):
            with recorded() as results:
                free = NATIVE_CHECK.clear_own_unrelated_leftover("opencode", Path("/data"))
                states = [(name, state) for name, state, _ in results]
        self.assertFalse(free)
        self.assertEqual(states, [
            ("an earlier run's own unrelated fixture is removed before this run plants", "FAIL"),
        ])

    def test_nothing_is_recorded_when_nothing_was_published(self) -> None:
        with recorded() as results:
            NATIVE_CHECK.remove_planted("opencode", Path("/data"), published=False)
            self.assertEqual(list(results), [])

    def test_the_removal_is_recorded_and_its_absence_is_not_a_pass(self) -> None:
        deleted = completed(stdout=f"Session {NATIVE_CHECK.UNRELATED_SESSION} deleted\n")
        refused = completed(stderr=f"Session not found: {NATIVE_CHECK.UNRELATED_SESSION}\n", returncode=1)
        with mock.patch.object(NATIVE_CHECK, "ask_opencode", side_effect=[deleted, refused]):
            with recorded() as results:
                NATIVE_CHECK.remove_planted("opencode", Path("/data"), published=True)
                states = [(name, state) for name, state, _ in results]
        self.assertEqual(states, [
            ("the planted session is removed through the harness's own session delete", "PASS"),
            ("the removed session no longer resolves", "PASS"),
        ])

    def test_a_delete_that_answered_not_found_is_reported(self) -> None:
        refused = completed(stderr=f"Session not found: {NATIVE_CHECK.UNRELATED_SESSION}\n", returncode=1)
        with mock.patch.object(NATIVE_CHECK, "ask_opencode", side_effect=[refused, refused]):
            with recorded() as results:
                NATIVE_CHECK.remove_planted("opencode", Path("/data"), published=True)
                states = {name: state for name, state, _ in results}
        self.assertEqual(states["the planted session is removed through the harness's own session delete"],
                         "FAIL")


class DataRootRule(unittest.TestCase):
    """A target root whose own name is ``opencode`` is the data directory itself: the harness's own rule
    (mirrored from ``internal/ccc/opencode_install.go``'s ``openCodeDataRoot``) makes its parent the
    environment root, so the check's harness commands, the conversion's ``--target-home`` and the store
    this run reads are one directory -- not ``<argument>/opencode`` beside ``<argument>``."""

    def test_a_directory_named_opencode_is_the_data_directory_itself(self) -> None:
        for flavour in PATH_FLAVOURS:
            with self.subTest(flavour=flavour.__name__):
                named = flavour("/data") / NATIVE_CHECK.OPENCODE_DATA_DIR
                self.assertEqual(NATIVE_CHECK.opencode_data_root_of(named), flavour("/data"),
                                 "a named data directory did not resolve to its parent root")
                self.assertEqual(NATIVE_CHECK.opencode_data_root_of(flavour("/data")), flavour("/data"),
                                 "a named root was rewritten")

    def test_the_store_either_spelling_computes_is_the_same_file(self) -> None:
        for flavour in PATH_FLAVOURS:
            with self.subTest(flavour=flavour.__name__):
                named_directory = flavour("/data") / NATIVE_CHECK.OPENCODE_DATA_DIR
                root = NATIVE_CHECK.opencode_data_root_of(named_directory)
                store = root / NATIVE_CHECK.OPENCODE_DATA_DIR / NATIVE_CHECK.OPENCODE_STORE
                self.assertEqual(store, named_directory / NATIVE_CHECK.OPENCODE_STORE)

    def test_the_conversion_is_given_the_callers_own_spelling(self) -> None:
        """The route applies the same rule once to the ``--target-home`` it is handed, so the conversion
        must be handed the caller's own spelling: this check's already-normalized root, when it itself
        names a data directory, would be normalized a second time by the route and resolve to another
        store than the one this check plants, converts and reads."""
        for flavour in PATH_FLAVOURS:
            with self.subTest(flavour=flavour.__name__):
                named = (flavour("/data") / NATIVE_CHECK.OPENCODE_DATA_DIR
                         / NATIVE_CHECK.OPENCODE_DATA_DIR)
                home = NATIVE_CHECK.conversion_target_home(named, flavour("/scratch"))
                self.assertEqual(home, named, "the conversion was handed a normalized spelling")
                self.assertEqual(NATIVE_CHECK.opencode_data_root_of(home),
                                 flavour("/data") / NATIVE_CHECK.OPENCODE_DATA_DIR,
                                 "the two sides resolved different roots")
                self.assertEqual(NATIVE_CHECK.opencode_data_root_of(home) / NATIVE_CHECK.OPENCODE_DATA_DIR
                                 / NATIVE_CHECK.OPENCODE_STORE,
                                 named / NATIVE_CHECK.OPENCODE_STORE,
                                 "the two sides resolved different stores")
                self.assertEqual(NATIVE_CHECK.conversion_target_home(None, flavour("/scratch")),
                                 flavour("/scratch"),
                                 "a run with no named home did not hand the conversion its own root")


class ModelBinding(unittest.TestCase):
    """The offline half accepts a home that resolves no model -- the report's own ``model_provider_detail``
    is its statement of that answer -- while a requested turn needs a usable binding, exactly as the
    fourth measured case has it: a primary agent with ``model: null`` is a home the importer, the reader
    and the load level all work under, and an offline run must not end FAIL for it."""

    VERSION = "the report names the harness's own version"
    MODEL = "the report names the model a turn would run under, or says why the harness resolved none"

    def states(self, target: dict, turn_requested: bool = False) -> dict[str, str]:
        with recorded() as results:
            NATIVE_CHECK.record_model_binding(target, turn_requested)
            return {name: state for name, state, _ in results}

    def test_an_offline_run_accepts_the_harnesss_own_no_model_answer(self) -> None:
        target = {
            "cli_version": "2.2.5", "cli_version_source": "probe",
            "model_provider_source": "the harness's own debug agents answer",
            "model_provider_detail": "the harness's own agent listing names `build` as its primary agent "
                                     "and resolves no model for it, so this home names no model a new "
                                     "session of it would run under",
        }
        states = self.states(target)
        self.assertEqual(states[self.VERSION], "PASS")
        self.assertEqual(states[self.MODEL], "PASS")

    def test_an_offline_absence_without_the_harnesss_words_is_not_accepted(self) -> None:
        """A report that names no model and no reason has lost the answer it was supposed to carry."""
        states = self.states({"cli_version": "2.2.5"})
        self.assertEqual(states[self.MODEL], "FAIL")

    def test_a_requested_turn_needs_a_usable_binding(self) -> None:
        target = {"cli_version": "2.2.5",
                  "model_provider_detail": "… resolves no model for it"}
        self.assertEqual(self.states(target, turn_requested=True)[self.MODEL], "FAIL")

    def test_a_named_binding_passes_the_offline_and_the_turn_arm(self) -> None:
        target = {"cli_version": "2.2.5", "model": "target-model", "model_provider": "target-provider",
                  "model_provider_source": "the harness's own debug agents answer"}
        for turn_requested in (False, True):
            with self.subTest(turn_requested=turn_requested):
                self.assertEqual(self.states(target, turn_requested)[self.MODEL], "PASS")

    def test_a_missing_version_is_recorded_apart_from_the_model(self) -> None:
        states = self.states({"model": "m", "model_provider": "p"})
        self.assertEqual(states[self.VERSION], "FAIL")
        self.assertEqual(states[self.MODEL], "PASS")


class MissingHarness(unittest.TestCase):
    """A host with no harness is an INCOMPLETE run: this route's installation is that harness's own
    importer, so the run has nothing to verify and must not claim a pass."""

    def test_a_missing_harness_is_incomplete_and_runs_no_check(self) -> None:
        def which(name):
            return "/usr/bin/go" if name == "go" else None

        with mock.patch.object(NATIVE_CHECK.shutil, "which", side_effect=which):
            with recorded() as results:
                stdout = io.StringIO()
                with contextlib.redirect_stdout(stdout):
                    code = NATIVE_CHECK.main(["--opencode", "opencode"])
                recorded_states = list(results)
        printed = stdout.getvalue()
        self.assertEqual(code, 2, printed)
        self.assertIn("RESULT: INCOMPLETE", printed)
        self.assertIn("0 check(s) ran", printed)
        self.assertIn("opencode", printed)
        self.assertEqual(recorded_states, [])

    def test_a_missing_go_toolchain_is_reported_without_a_verdict(self) -> None:
        def which(name):
            return None if name == "go" else "/usr/local/bin/opencode"

        with mock.patch.object(NATIVE_CHECK.shutil, "which", side_effect=which), \
             contextlib.redirect_stderr(io.StringIO()) as stderr:
            code = NATIVE_CHECK.main(["--opencode", "opencode"])
        self.assertEqual(code, 2)
        self.assertIn("go is not on PATH", stderr.getvalue())


if __name__ == "__main__":
    unittest.main()
