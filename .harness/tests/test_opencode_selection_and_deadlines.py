#!/usr/bin/env python3
"""Executable, tool-evidence, selection-arm, and deadline tests for `.harness/opencode-native-check.py`."""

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


class HarnessExecutable(unittest.TestCase):
    """The harness word this run drives is resolved once, before any command runs, so no stage's own
    working directory decides which program a command names.

    ``shutil.which`` answers a spelling that names a path unchanged, so a relative ``--opencode`` stayed
    relative and the stages that run *from the session's own directory* -- the export the installation is
    read back through, its unknown-id control arm and the listing that must not name the session -- were
    evaluated there. Measured: ``FileNotFoundError`` out of ``main``, no cleanup, no ``RESULT`` line, the
    planted session left in a caller-named home. A case that read only a stage running from the caller's
    own directory would not see it, which is where the relative word means what the caller meant."""

    #: The caller's spelling, and the word it means: a path the lookup answers unchanged, made absolute
    #: against the directory it was resolved in.
    RELATIVE = "tools/opencode"

    def resolved(self) -> str:
        return str(Path(os.getcwd()) / "tools" / "opencode")

    def test_a_relative_harness_argument_is_absolute_before_any_command_runs(self) -> None:
        seen: list[tuple[str, Path | None]] = []
        commands: list[list[str]] = []

        def fake_run(command, cwd=None, env=None, timeout=None, replace_env=False):
            commands.append(list(command))
            return completed(stdout="opencode v2.2.5")

        def fake_ask(opencode, verb, data_root, cwd=None, timeout=None):
            seen.append((opencode, cwd))
            if verb[1] == "export":
                # The store's own answer for the id this run is about to plant: free, so the run reaches
                # its planting.
                return completed(stderr=f"Session not found: {verb[2]}\n", returncode=1)
            # The planting is where this case stops: an import that failed leaves a run that reports its
            # own failure and reaches its verdict, which is all this case needs of the run.
            return completed(stderr="the importer refused this case's planting\n", returncode=1)

        def which(name):
            return self.RELATIVE if name == self.RELATIVE else "/usr/local/bin/go"

        with tempfile.TemporaryDirectory() as scratch, \
             mock.patch.object(NATIVE_CHECK.shutil, "which", side_effect=which), \
             mock.patch.object(NATIVE_CHECK, "BINARY",
                               Path(scratch) / "bin" / "ccc-native-check-opencode"), \
             mock.patch.object(NATIVE_CHECK, "ask_opencode", side_effect=fake_ask), \
             mock.patch.object(NATIVE_CHECK, "run", side_effect=fake_run):
            with recorded():
                stdout = io.StringIO()
                with contextlib.redirect_stdout(stdout):
                    code = NATIVE_CHECK.main(["--opencode", self.RELATIVE])
        printed = stdout.getvalue()
        self.assertIn("RESULT:", printed, f"the run printed no verdict: {printed[-400:]}")
        self.assertEqual(code, 1, printed)
        # The version probe is the first command a run makes through the harness word, and every stage
        # this run hands one -- its own read of the id it plants, the planting, and the planting's
        # reconciliation -- carries the resolved word, never the caller's relative spelling.
        self.assertEqual([command[0] for command in commands], [self.resolved()])
        self.assertTrue(seen, "no stage ran through the harness word at all")
        self.assertEqual({stage for stage, _ in seen}, {self.resolved()},
                         f"a stage ran the caller's relative spelling: {seen}")

    def test_a_rooted_word_without_a_drive_is_resolved_by_the_hosts_own_rule(self) -> None:
        """A word the host does *not* call absolute is resolved rather than passed on.

        Since Python 3.13 ``os.path.isabs`` answers False for a rooted path that carries no drive
        (``/usr/local/bin/opencode`` hangs off the *current* drive), so a Windows run's word for a harness
        installed outside a drive is the ``os.path.abspath`` answer -- the word the run then hands the
        conversion and reads the report's own vector against. This host's ``os.path`` calls that shape
        absolute, so the two answers a Windows host gives it are put in front of the shipped resolution
        here, as the gate's own cases put the Windows compiler answer in front of their probe: without the
        resolution the case fails, which is what the round that added it left unchecked -- an end-to-end
        case spelled its report with the literal, the run probed the resolved word, and `windows-latest`
        measured the mismatch (the turn never reached its deadline record; the case raised ``KeyError``).
        """
        rooted = "/usr/local/bin/opencode"
        resolved = "D:\\usr\\local\\bin\\opencode"
        with mock.patch.object(NATIVE_CHECK.shutil, "which", return_value=rooted), \
             mock.patch.object(NATIVE_CHECK.os.path, "isabs", return_value=False), \
             mock.patch.object(NATIVE_CHECK.os.path, "abspath", return_value=resolved):
            self.assertEqual(NATIVE_CHECK.harness_executable(rooted), resolved,
                             "a word the host does not call absolute was passed on unresolved")

    def test_a_directory_changing_stage_is_handed_an_absolute_word(self) -> None:
        """The stage the defect was reached through: the harness's own reader, asked from the session's
        own working directory, whose command would be looked up in *that* directory rather than the
        caller's."""
        seen: list[tuple[list[str], Path | None]] = []

        def fake_run(command, cwd=None, env=None, timeout=None, replace_env=False):
            seen.append((list(command), cwd))
            return completed(stdout=json.dumps(document(2)))

        with mock.patch.object(NATIVE_CHECK.shutil, "which", return_value=self.RELATIVE):
            opencode = NATIVE_CHECK.harness_executable(self.RELATIVE)
        workspace = Path(os.getcwd()) / "a-workspace-that-is-not-this-one"
        with mock.patch.object(NATIVE_CHECK, "run", side_effect=fake_run):
            NATIVE_CHECK.export_document(opencode, Path("/data"), SESSION, cwd=workspace)
        self.assertEqual(len(seen), 1, "the export did not reach a command")
        command, cwd = seen[0]
        self.assertEqual(Path(cwd), workspace, "the stage did not change the directory it runs in")
        self.assertEqual(Path(command[0]), Path(self.resolved()),
                         "the command a directory-changing stage runs names the spelling it was handed")
        self.assertTrue(os.path.isabs(command[0]), command)


class ToolEvidenceComparison(unittest.TestCase):
    """The store's tool part is compared with the *source fixture's* own bytes -- the committed Claude
    transcript the check converts -- and not with the conversion's report or its intended items: the
    call's identity, its recorded arguments and its recorded result text are each compared, because a
    writer that mangled the arguments or the output produces a report whose own items hold the same
    mangled bytes, and a comparison that read only the identity would pass it."""

    @classmethod
    def setUpClass(cls) -> None:
        candidates = sorted((SCRIPTS.parent / NATIVE_CHECK.FIXTURE_ROOT / NATIVE_CHECK.SOURCE_PROVIDER)
                            .rglob(f"*{NATIVE_CHECK.SOURCE_SESSION}.jsonl"))
        cls.source = candidates[0]
        cls.expected = NATIVE_CHECK.source_tool_evidence(cls.source)

    def document(self, mutate=None) -> dict:
        """One exported document as the harness answers it, carrying what the fixture records: one tool
        part per recorded call, in the shape ``session export`` prints (``state.input`` and the completed
        state's text). ``mutate`` drives one member away from the fixture's own evidence."""
        parts = []
        for call_id, entry in self.expected.items():
            state: dict = {"status": entry["status"], "input": entry["input"]}
            if entry["status"] == "error":
                state["error"] = {"type": "tool", "message": entry["result"]}
            else:
                state["content"] = [{"type": "text", "text": entry["result"]}]
            parts.append({"type": "tool", "id": call_id, "name": entry["name"], "state": state})
        document = {"info": {"id": SESSION},
                    "messages": [{"id": "msg_1", "type": "assistant", "content": parts}]}
        if mutate is not None:
            mutate(document)
        return document

    def differences(self, mutate=None) -> list[str]:
        return NATIVE_CHECK.tool_evidence_differences(
            self.expected, NATIVE_CHECK.document_tool_evidence(self.document(mutate)))

    def part(self, document: dict) -> dict:
        return document["messages"][0]["content"][0]

    def test_the_fixture_reader_reads_the_recorded_call(self) -> None:
        """The independent side is the fixture's own bytes: its call id, name, arguments and result text
        are read from the transcript rather than from anything the conversion wrote."""
        self.assertEqual(len(self.expected), 1, "the committed fixture records one call")
        call_id, entry = next(iter(self.expected.items()))
        self.assertEqual(call_id, "toolu_01Example0000000000000000")
        self.assertEqual(entry["name"], "Read")
        self.assertEqual(entry["status"], "completed")
        self.assertEqual(entry["input"], {"file_path": "/home/user/code/example-api/internal/retry/policy.go"})
        self.assertEqual(entry["result"], "package retry\n\nconst MaxAttempts = 4\n")

    def test_the_fixtures_own_evidence_matches(self) -> None:
        self.assertEqual(self.differences(), [])

    def test_changed_arguments_are_a_difference(self) -> None:
        """The identity and the status stay right while the recorded input changes: the shape a writer
        that mangled the arguments produces, which an identity-only comparison passed."""
        def mutate(document: dict) -> None:
            self.part(document)["state"]["input"] = {"file_path": "/etc/passwd"}
        differences = self.differences(mutate)
        self.assertTrue(any("input" in difference for difference in differences), differences)

    def test_changed_result_text_is_a_difference(self) -> None:
        def mutate(document: dict) -> None:
            self.part(document)["state"]["content"][0]["text"] = "a different output"
        differences = self.differences(mutate)
        self.assertTrue(any("result text" in difference for difference in differences), differences)

    def test_changed_name_or_status_are_differences(self) -> None:
        def rename(document: dict) -> None:
            self.part(document)["name"] = "Bash"

        def restatus(document: dict) -> None:
            part = self.part(document)
            part["state"]["status"] = "error"
            part["state"].pop("content")
            part["state"]["error"] = {"type": "tool", "message": "x"}

        self.assertTrue(any("name" in difference for difference in self.differences(rename)))
        self.assertTrue(any("status" in difference for difference in self.differences(restatus)))

    def test_a_missing_or_extra_part_is_a_difference(self) -> None:
        def remove(document: dict) -> None:
            document["messages"][0]["content"] = []

        def duplicate(document: dict) -> None:
            content = document["messages"][0]["content"]
            content.append(dict(content[0]))

        def extra(document: dict) -> None:
            part = {"type": "tool", "id": "toolu_other", "name": "Read",
                    "state": {"status": "completed", "input": {},
                              "content": [{"type": "text", "text": "x"}]}}
            document["messages"][0]["content"].append(part)

        self.assertTrue(any("holds no part" in difference for difference in self.differences(remove)))
        self.assertTrue(any("more than once" in difference for difference in self.differences(duplicate)))
        self.assertTrue(any("records no carryable result" in difference
                            for difference in self.differences(extra)))

    def test_an_errored_result_is_expected_as_the_error_state(self) -> None:
        """``is_error`` is the reader's own ``errored`` status, which this target writes as the ``error``
        state: the fixture-driven expectation follows the flag rather than assuming every result completed.
        """
        with tempfile.TemporaryDirectory() as scratch:
            transcript = Path(scratch) / "session.jsonl"
            transcript.write_text("\n".join([
                json.dumps({"type": "assistant", "message": {"content": [
                    {"type": "tool_use", "id": "toolu_e", "name": "Bash", "input": {"command": "false"}}]}}),
                json.dumps({"type": "user", "message": {"content": [
                    {"type": "tool_result", "tool_use_id": "toolu_e", "content": "boom", "is_error": True}]}}),
            ]) + "\n", encoding="utf-8")
            expected = NATIVE_CHECK.source_tool_evidence(transcript)
        self.assertEqual(expected["toolu_e"]["status"], "error")
        self.assertEqual(expected["toolu_e"]["result"], "boom")


class SelectionArm(unittest.TestCase):
    """Goal 0020's selected arm: the markers are read from the harness's own ``session export`` answer, the
    selected history's tool evidence is compared with the source fixture's own bytes, and the excluded
    markers are proved present in the source copy. The cases drive the helpers the shipped run calls, so a
    broken rule is a red check rather than a line nobody reads."""

    @classmethod
    def setUpClass(cls) -> None:
        candidates = sorted((SCRIPTS.parent / NATIVE_CHECK.FIXTURE_ROOT / NATIVE_CHECK.SOURCE_PROVIDER)
                            .rglob(f"*{NATIVE_CHECK.SOURCE_SESSION}.jsonl"))
        cls.source = candidates[0]
        cls.expected = NATIVE_CHECK.source_tool_evidence(cls.source)

    def exported(self, mutate=None) -> dict:
        parts = []
        for call_id, entry in self.expected.items():
            state: dict = {"status": entry["status"], "input": entry["input"]}
            if entry["status"] == "error":
                state["error"] = {"type": "tool", "message": entry["result"]}
            else:
                state["content"] = [{"type": "text", "text": entry["result"]}]
            parts.append({"type": "tool", "id": call_id, "name": entry["name"], "state": state})
        document = {
            "info": {"id": SESSION},
            "messages": [
                {"id": "msg_0", "type": "user", "text": "Summarize the retry policy."},
                {"id": "msg_1", "type": "assistant", "time": {"created": 1, "completed": 1},
                 "content": [{"type": "text", "text": "I will read it."},
                             {"type": "text", "text": "Four attempts with exponential backoff."}]},
                {"id": "msg_2", "type": "assistant", "time": {"created": 2, "completed": 2},
                 "content": parts},
                {"id": "msg_3", "type": "user", "text": "The cap is configured in internal/retry/config.go."},
            ],
        }
        if mutate is not None:
            mutate(document)
        return document

    def args(self, markers=None, excluded=None):
        return mock.Mock(marker=list(markers or []), excluded_marker=list(excluded or []))

    def carried(self) -> dict:
        return {"assistant_messages": 2, "tool_calls": len(self.expected)}

    def states(self, results) -> dict[str, str]:
        return {name: state for name, state, _ in results}

    def test_the_default_selection_names_the_fixture_markers(self) -> None:
        self.assertEqual(NATIVE_CHECK.DEFAULT_SELECTION, "0-1,4-7")
        self.assertTrue(NATIVE_CHECK.DEFAULT_SELECTION_MARKERS)
        self.assertTrue(NATIVE_CHECK.DEFAULT_SELECTION_EXCLUDED)
        strings = NATIVE_CHECK.source_record_content_strings(self.source.read_text(encoding="utf-8"))
        for marker in (*NATIVE_CHECK.DEFAULT_SELECTION_MARKERS, *NATIVE_CHECK.DEFAULT_SELECTION_EXCLUDED):
            self.assertTrue(any(marker in value for value in strings), marker)

    def test_the_exported_markers_and_completion_are_recorded(self) -> None:
        args = self.args(NATIVE_CHECK.DEFAULT_SELECTION_MARKERS, ("a history the selection leaves behind",))
        with recorded() as results:
            NATIVE_CHECK.check_selected_native_view(args, self.exported(), self.source, self.carried())
            states = self.states(results)
        for marker in NATIVE_CHECK.DEFAULT_SELECTION_MARKERS:
            self.assertEqual(states[f"the harness's own exported records hold the selected history: {marker!r}"],
                             "PASS")
        for marker in args.excluded_marker:
            self.assertEqual(states[f"the harness's own exported records omit the excluded history: {marker!r}"],
                             "PASS")
        self.assertEqual(states["every exported assistant record carries the importer's own time.completed"],
                         "PASS")
        self.assertEqual(states["the exported selected history holds the source's tool evidence for the "
                                "carried parts"], "PASS")

    def test_a_missing_completion_is_red(self) -> None:
        def drop(document: dict) -> None:
            document["messages"][1]["time"].pop("completed")

        with recorded() as results:
            NATIVE_CHECK.check_selected_native_view(
                self.args(NATIVE_CHECK.DEFAULT_SELECTION_MARKERS), self.exported(drop), self.source,
                self.carried())
            states = self.states(results)
        self.assertEqual(states["every exported assistant record carries the importer's own time.completed"],
                         "FAIL")

    def test_a_present_excluded_marker_is_red(self) -> None:
        def leak(document: dict) -> None:
            document["messages"][2]["content"].append(
                {"type": "text", "text": NATIVE_CHECK.DEFAULT_SELECTION_EXCLUDED[0]})

        with recorded() as results:
            NATIVE_CHECK.check_selected_native_view(
                self.args(excluded=NATIVE_CHECK.DEFAULT_SELECTION_EXCLUDED), self.exported(leak),
                self.source, self.carried())
            states = self.states(results)
        self.assertEqual(states[
            f"the harness's own exported records omit the excluded history: "
            f"{NATIVE_CHECK.DEFAULT_SELECTION_EXCLUDED[0]!r}"], "FAIL")

    def test_a_missing_marker_is_red(self) -> None:
        with recorded() as results:
            NATIVE_CHECK.check_selected_native_view(self.args(markers=("not in the history",)),
                                                    self.exported(), self.source, self.carried())
            states = self.states(results)
        self.assertEqual(states[
            "the harness's own exported records hold the selected history: 'not in the history'"], "FAIL")

    def test_a_marker_only_in_message_metadata_is_red(self) -> None:
        # The answer's own metadata -- a message id, a role word -- is not history text the conversation
        # said, so a short marker that only such a field spells must not pass.
        with recorded() as results:
            NATIVE_CHECK.check_selected_native_view(
                self.args(markers=("msg_1", "assistant")), self.exported(), self.source, self.carried())
            states = self.states(results)
        self.assertEqual(states[
            "the harness's own exported records hold the selected history: 'msg_1'"], "FAIL")
        self.assertEqual(states[
            "the harness's own exported records hold the selected history: 'assistant'"], "FAIL")

    def test_a_tool_identity_is_history_evidence(self) -> None:
        # A tool part's identity and name are evidence the history holds (the default excluded markers
        # name a call id), so narrowing the scan must not drop them.
        call_id = sorted(self.expected)[0]
        with recorded() as results:
            NATIVE_CHECK.check_selected_native_view(self.args(markers=(call_id,)), self.exported(),
                                                    self.source, self.carried())
            states = self.states(results)
        self.assertEqual(states[
            f"the harness's own exported records hold the selected history: {call_id!r}"], "PASS")

    def test_the_excluded_source_claim_reads_the_copied_records(self) -> None:
        text = self.source.read_text(encoding="utf-8")
        with recorded() as results:
            NATIVE_CHECK.check_excluded_in_source(list(NATIVE_CHECK.DEFAULT_SELECTION_EXCLUDED), text)
            NATIVE_CHECK.check_excluded_in_source(["a marker the source never recorded"], text)
            states = self.states(results)
        self.assertEqual(states[
            f"the excluded marker is in the source the selection leaves behind: "
            f"{NATIVE_CHECK.DEFAULT_SELECTION_EXCLUDED[0]!r}"], "PASS")
        self.assertEqual(states[
            "the excluded marker is in the source the selection leaves behind: "
            "'a marker the source never recorded'"], "FAIL")

    def test_selected_tool_evidence_ignores_an_unselected_call(self) -> None:
        expected = dict(self.expected)
        expected["toolu_not_selected"] = {"name": "Read", "status": "completed", "input": {}, "result": "x"}
        exported = NATIVE_CHECK.document_tool_evidence(self.exported())
        self.assertEqual(NATIVE_CHECK.selected_tool_evidence_differences(expected, exported), [])

    def test_selected_tool_evidence_catches_a_mangled_carried_part(self) -> None:
        exported = NATIVE_CHECK.document_tool_evidence(self.exported(
            lambda document: document["messages"][2]["content"][0]["state"].__setitem__(
                "input", {"file_path": "/etc/passwd"})))
        differences = NATIVE_CHECK.selected_tool_evidence_differences(self.expected, exported)
        self.assertTrue(any("input" in difference for difference in differences), differences)

    def test_selected_tool_evidence_catches_a_part_the_source_never_recorded(self) -> None:
        exported = NATIVE_CHECK.document_tool_evidence(self.exported(
            lambda document: document["messages"][2]["content"].append(
                {"type": "tool", "id": "toolu_invented", "name": "Bash",
                 "state": {"status": "completed", "input": {}, "content": [{"type": "text",
                                                                            "text": "x"}]}})))
        differences = NATIVE_CHECK.selected_tool_evidence_differences(self.expected, exported)
        self.assertTrue(any("toolu_invented" in difference for difference in differences), differences)

    def test_a_dropped_part_is_red_even_with_an_empty_expectation(self) -> None:
        def drop(document: dict) -> None:
            document["messages"][2]["content"] = []

        with recorded() as results:
            NATIVE_CHECK.check_selected_native_view(
                self.args(), self.exported(drop), self.source, self.carried())
            states = self.states(results)
        self.assertEqual(states["the exported selected history holds the source's tool evidence for the "
                                "carried parts"], "FAIL")

    def test_an_assistant_count_the_store_does_not_hold_is_red(self) -> None:
        carried = self.carried()
        carried["assistant_messages"] = 3
        with recorded() as results:
            NATIVE_CHECK.check_selected_native_view(self.args(), self.exported(), self.source, carried)
            states = self.states(results)
        self.assertEqual(states["every exported assistant record carries the importer's own time.completed"],
                         "FAIL")

    def test_the_installed_records_are_compared_not_the_store_bytes(self) -> None:
        exported = self.exported()
        with recorded() as results:
            NATIVE_CHECK.check_exported_records_unchanged(exported, copy.deepcopy(exported), "identical")
            NATIVE_CHECK.check_exported_records_unchanged(
                exported, {**exported, "messages": []}, "a changed document")
            self.assertEqual(results[0][1], "PASS")
            self.assertEqual(results[1][1], "FAIL")

    def test_selection_flags_are_validated_before_the_harness_is_looked_up(self) -> None:
        stderr = io.StringIO()
        with contextlib.redirect_stderr(stderr):
            code = NATIVE_CHECK.main(["--direction", NATIVE_CHECK.SOURCE_DIRECTION, "--selection", "0-3"])
        self.assertEqual(code, 2)
        self.assertIn("performs no selection", stderr.getvalue())

        stderr = io.StringIO()
        with contextlib.redirect_stderr(stderr):
            code = NATIVE_CHECK.main(["--marker", "x"])
        self.assertEqual(code, 2)
        self.assertIn("need --selection", stderr.getvalue())

        stderr = io.StringIO()
        with contextlib.redirect_stderr(stderr):
            code = NATIVE_CHECK.main(["--selection", "4"])
        self.assertEqual(code, 2)
        self.assertIn("names no markers", stderr.getvalue())


class CommandDeadlines(unittest.TestCase):
    """Every command this check runs goes through the one deadlined runner: a command that overruns its
    bound is recorded as a failed check of its own and answered as a failed exit status, so no timeout
    raises out of the run. Without that, a timeout would end the run before its cleanup and its verdict --
    the planted session would stay in a caller-named home, and its fixed id would make every later run's
    planting meet it."""

    #: The harness word the end-to-end case hands the run: a path absolute in the *host's own* spelling,
    #: spelled for the run this case drives rather than for one platform. The check resolves the word it
    #: drives once (``harness_executable``) and reads the report's own vector against that answer, and a
    #: word that is rooted but carries no drive (``/usr/local/bin/opencode``) is not absolute on Windows --
    #: ``os.path.isabs`` answers False for exactly that shape since Python 3.13 -- so the resolution would
    #: rewrite the literal against the current drive and the report's vector would name another word than
    #: the run probed. Measured on ``windows-latest``: the turn never reached its deadline record and this
    #: case's own ``states[…]`` lookup raised the ``KeyError`` (the ``states`` lookups must not be spelled
    #: with a word the host resolves; the resolution's own rule has
    #: ``HarnessExecutable.test_a_rooted_word_without_a_drive_is_resolved_by_the_hosts_own_rule``).
    HARNESS = str(Path(tempfile.gettempdir()) / "bin" / "opencode")

    def test_a_timed_out_command_is_recorded_and_answered(self) -> None:
        cmd = ["opencode", "session", "export", SESSION]
        with mock.patch.object(NATIVE_CHECK, "run",
                               side_effect=subprocess.TimeoutExpired(cmd, NATIVE_CHECK.HARNESS_TIMEOUT)):
            with recorded() as results:
                answer = NATIVE_CHECK.deadline_run(cmd, timeout=NATIVE_CHECK.HARNESS_TIMEOUT)
                snapshot = list(results)
        self.assertNotEqual(answer.returncode, 0, "a timed-out command answered as a success")
        self.assertIn("timed out after", answer.stderr)
        self.assertEqual([(name, state) for name, state, _ in snapshot],
                         [("opencode session answers within its 300s bound", "FAIL")])
        self.assertIn("timed out after 300s", snapshot[0][2])

    def test_a_timed_out_harness_command_reaches_the_callers_own_answer(self) -> None:
        with mock.patch.object(NATIVE_CHECK, "run",
                               side_effect=subprocess.TimeoutExpired("opencode", NATIVE_CHECK.HARNESS_TIMEOUT)):
            with recorded() as results:
                answer = NATIVE_CHECK.ask_opencode("opencode", ["session", "export", SESSION], Path("/data"))
                snapshot = list(results)
        self.assertNotEqual(answer.returncode, 0, "the timeout raised out of ask_opencode")
        self.assertEqual([state for _, state, _ in snapshot], ["FAIL"])

    def test_a_timed_out_turn_is_recorded_and_the_stage_returns(self) -> None:
        target = turn_target()
        with mock.patch.object(NATIVE_CHECK, "run",
                               side_effect=subprocess.TimeoutExpired("opencode", NATIVE_CHECK.TURN_TIMEOUT)), \
             mock.patch.object(NATIVE_CHECK, "export_document",
                               side_effect=[(document(3), "ok", 0), (document(3), "ok", 0)]):
            with recorded() as results:
                NATIVE_CHECK._run_turn(mock.Mock(resume_prompt="a turn", expect=None), target, OPENCODE,
                                       Path("/data"), Path("/data/opencode/opencode.db"),
                                       Path("/workspace"))
                states = {name: state for name, state, _ in results}
        self.assertEqual(states[f"{OPENCODE} run answers within its {NATIVE_CHECK.TURN_TIMEOUT}s bound"],
                         "FAIL")
        self.assertEqual(states["the turn ran through the printed invocation and exited 0"], "FAIL")

    def test_a_timed_out_turn_still_removes_the_planted_session_and_prints_a_verdict(self) -> None:
        """The end-to-end guarantee: a run whose own turn times out still reaches ``remove_planted`` --
        the planted session is deleted through the harness's own verb -- and ends with a ``RESULT`` line
        and its exit code, because the timeout is answered rather than raised."""
        self.assertTrue(os.path.isabs(self.HARNESS),
                        "the case's own harness word is not absolute in the host's own spelling, so the "
                        "run's resolution would rewrite it and the report's vector would name another word "
                        f"than the run probed: {self.HARNESS!r}")
        session_id = "ses_installed000000000000000"
        verbs: list[list[str]] = []
        # The store's own model for this case's stub: the id this run plants is absent until its import
        # publishes it, and absent again after the delete. Without the presence half, this run's own read
        # of the id it is about to plant (the leftover probe) would be answered as if the store held it --
        # which is exactly the state the probe exists to tell apart.
        planted = {"present": False, "removed": False}

        def fake_ask(opencode, verb, data_root, cwd=None, timeout=None):
            verbs.append(list(verb))
            if verb[1] == "import":
                planted["present"] = True
                return completed(stdout=f"Imported session: {NATIVE_CHECK.UNRELATED_SESSION}\n")
            if verb[1] == "export":
                wanted = verb[2]
                if wanted == NATIVE_CHECK.UNRELATED_SESSION:
                    if not planted["present"]:
                        return completed(stderr=f"Session not found: {wanted}\n", returncode=1)
                    return completed(stdout=json.dumps(NATIVE_CHECK.unrelated_document()))
                if wanted == session_id:
                    return completed(stdout=json.dumps(document(3, session_id=session_id)))
                return completed(stderr=f"Session not found: {wanted}\n", returncode=1)
            if verb[1] == "list":
                return completed(stdout="[]")
            if verb[1] == "delete":
                planted["present"] = False
                planted["removed"] = True
                return completed(stdout=f"Session {verb[2]} deleted\n")
            raise AssertionError(f"unexpected harness verb {verb}")

        with tempfile.TemporaryDirectory() as scratch:
            scratch_path = Path(scratch)
            # The caller's spelling names a data directory itself (`…/opencode/opencode`): the check's own
            # root is its parent, the store it plants, exports and deletes below is the store inside that
            # named directory, and the conversion must be handed the caller's own spelling -- not the
            # normalized root -- or the route would normalize a second time and install into
            # `<root>/opencode.db`, a different store than the one this check reads.
            target_argument = (scratch_path / NATIVE_CHECK.OPENCODE_DATA_DIR
                               / NATIVE_CHECK.OPENCODE_DATA_DIR).resolve()
            data_root = NATIVE_CHECK.opencode_data_root_of(target_argument)
            store = data_root / NATIVE_CHECK.OPENCODE_DATA_DIR / NATIVE_CHECK.OPENCODE_STORE
            report = {
                "conversion": {"state": "converted", "carried": {"messages": 7, "tool_calls": 1,
                                                                 "tool_results": 1},
                               "losses": [{"category": "usage_zeroed", "count": 1}]},
                "installation": {"state": "installed",
                                 "mechanism": "the target harness's own session importer "
                                              "(opencode session import)",
                                 "path": str(store)},
                "verification": {"structure": {"state": "verified"},
                                 "load": {"state": "verified", "detail": "…"}},
                "target_session": {
                    "session_id": session_id, "cli_version": "2.2.5",
                    "model": "target-model", "model_provider": "target-provider",
                    "model_provider_source": "the harness's own debug agents answer",
                    "resume_environment": {NATIVE_CHECK.OPENCODE_DATA_ROOT_ENV: str(data_root),
                                           NATIVE_CHECK.OPENCODE_DB_ENV: str(store)},
                    "resume_arguments": [self.HARNESS, "run", "--standalone", "--session", session_id,
                                         "--", ""],
                    "exec_resume_arguments": [self.HARNESS, "run", "--standalone", "--session", session_id,
                                              "--", NATIVE_CHECK.PROMPT_PLACEHOLDER],
                },
            }

            commands: list[list[str]] = []

            def fake_run(command, cwd=None, env=None, timeout=None, replace_env=False):
                commands.append(list(command))
                if "--version" in command:
                    return completed(stdout="opencode v2.2.5")
                if "build" in command:
                    return completed()
                if "continue" in command:
                    return completed(stdout=json.dumps(report))
                if "run" in command:
                    raise subprocess.TimeoutExpired(command, NATIVE_CHECK.TURN_TIMEOUT)
                raise AssertionError(f"unexpected command {command}")

            def which(name):
                return self.HARNESS if name == "opencode" else "/usr/local/bin/go"

            with mock.patch.object(NATIVE_CHECK.shutil, "which", side_effect=which), \
                 mock.patch.object(NATIVE_CHECK, "BINARY",
                                   scratch_path / "bin" / "ccc-native-check-opencode"), \
                 mock.patch.object(NATIVE_CHECK, "ask_opencode", side_effect=fake_ask), \
                 mock.patch.object(NATIVE_CHECK, "run", side_effect=fake_run):
                with recorded() as results:
                    stdout = io.StringIO()
                    with contextlib.redirect_stdout(stdout):
                        code = NATIVE_CHECK.main(["--opencode", "opencode",
                                                  "--target-home", str(target_argument),
                                                  "--resume-prompt", "a turn"])
                    states = {name: state for name, state, _ in results}
        printed = stdout.getvalue()
        self.assertIn("RESULT:", printed, f"the run printed no verdict: {printed[-800:]}")
        self.assertEqual(code, 1, printed)
        self.assertEqual(states[f"{self.HARNESS} run answers within its {NATIVE_CHECK.TURN_TIMEOUT}s bound"],
                         "FAIL")
        self.assertEqual(states["the turn ran through the printed invocation and exited 0"], "FAIL")
        self.assertIn(["session", "delete", NATIVE_CHECK.UNRELATED_SESSION], verbs,
                      "a timeout left the planted session in the home")
        self.assertEqual(states["the planted session is removed through the harness's own session delete"],
                         "PASS")
        conversion = next(command for command in commands if "continue" in command)
        self.assertEqual(conversion[conversion.index("--target-home") + 1], str(target_argument),
                         "the conversion was handed a normalized spelling: the route would normalize "
                         "again and install into another store than the one this check reads")
        self.assertEqual(states["the report names the store the harness reads as the installed path"],
                         "PASS")

    def test_a_timed_out_command_keeps_what_it_printed(self) -> None:
        """The output a command did print survives its deadline. ``subprocess`` buffers what a command's
        pipes carried and hands it to the exception as the *bytes* it read, even where the runner asked for
        text (measured on this host's Python 3.15: ``exc.stdout`` is ``b'...'`` for a ``text=True`` run),
        and a slow import that acknowledged the session it committed before it hung is exactly the shape
        the planting reconciliation reads -- dropping it would make the check read a publication as an
        absence of one."""
        cmd = ["opencode", "session", "import", "unrelated-import.json"]
        answered = f"Imported session: {NATIVE_CHECK.UNRELATED_SESSION}\n"
        overran = subprocess.TimeoutExpired(cmd, NATIVE_CHECK.HARNESS_TIMEOUT,
                                            output=answered.encode(), stderr=b"")
        with mock.patch.object(NATIVE_CHECK, "run", side_effect=overran):
            with recorded() as results:
                answer = NATIVE_CHECK.deadline_run(cmd, timeout=NATIVE_CHECK.HARNESS_TIMEOUT)
                snapshot = list(results)
        self.assertIn(answered.strip(), answer.stdout,
                      "the timed-out command's own acknowledgment was dropped with its deadline")
        self.assertIn("timed out after", answer.stderr)
        self.assertEqual([(name, state) for name, state, _ in snapshot],
                         [("opencode session answers within its 300s bound", "FAIL")])

    def test_a_planting_that_overran_its_deadline_after_committing_is_removed_again(self) -> None:
        """The end-to-end shape of the planting reconciliation, through ``main``: an import that printed
        its own acknowledgment and then overran its deadline leaves the session in the store (measured on
        2.2.5, the harness commits the session and can still fail or be killed before it answers). The run
        reads that as a publication -- the acknowledgment it kept beside the deadline is its first answer,
        the harness's own reader the next -- and its cleanup removes the session through the harness's own
        delete, so the fixed id does not stay behind to make every later run's planting meet ``Session
        already exists``."""
        verbs: list[list[str]] = []
        store = {"unrelated": False}

        def fake_ask(opencode, verb, data_root, cwd=None, timeout=None):
            verbs.append(list(verb))
            if verb[1] == "import":
                store["unrelated"] = True
                return completed(stdout=f"Imported session: {NATIVE_CHECK.UNRELATED_SESSION}\n",
                                 stderr=f"timed out after {NATIVE_CHECK.HARNESS_TIMEOUT}s: opencode "
                                        f"session import …\n", returncode=-1)
            if verb[1] == "export":
                if verb[2] == NATIVE_CHECK.UNRELATED_SESSION and store["unrelated"]:
                    return completed(stdout=json.dumps(NATIVE_CHECK.unrelated_document()))
                return completed(stderr=f"Session not found: {verb[2]}\n", returncode=1)
            if verb[1] == "delete":
                store["unrelated"] = False
                return completed(stdout=f"Session {verb[2]} deleted\n")
            raise AssertionError(f"unexpected harness verb {verb}")

        def fake_run(command, cwd=None, env=None, timeout=None, replace_env=False):
            if "--version" in command:
                return completed(stdout="opencode v2.2.5")
            # The build is the stage after the planting: a run that stops there is one whose planting was
            # reconciled and whose cleanup this case reads.
            return completed(stderr="this case runs no build\n", returncode=1)

        def which(name):
            return self.HARNESS if name == "opencode" else "/usr/local/bin/go"

        with tempfile.TemporaryDirectory() as scratch, \
             mock.patch.object(NATIVE_CHECK.shutil, "which", side_effect=which), \
             mock.patch.object(NATIVE_CHECK, "BINARY",
                               Path(scratch) / "bin" / "ccc-native-check-opencode"), \
             mock.patch.object(NATIVE_CHECK, "ask_opencode", side_effect=fake_ask), \
             mock.patch.object(NATIVE_CHECK, "run", side_effect=fake_run):
            with recorded() as results:
                stdout = io.StringIO()
                with contextlib.redirect_stdout(stdout):
                    code = NATIVE_CHECK.main(["--opencode", "opencode"])
                states = {name: state for name, state, _ in results}
        printed = stdout.getvalue()
        self.assertIn("RESULT:", printed, f"the run printed no verdict: {printed[-600:]}")
        self.assertEqual(states["the unrelated session is planted through the harness's own importer"],
                         "PASS", printed)
        self.assertIn(["session", "delete", NATIVE_CHECK.UNRELATED_SESSION], verbs,
                      f"a planting whose process overran its deadline left its fixture in the store: {verbs}")
        self.assertEqual(states["the planted session is removed through the harness's own session delete"],
                         "PASS")
        self.assertFalse(store["unrelated"], "the session this run published is still in the store")
        self.assertEqual(code, 1, printed)


if __name__ == "__main__":
    unittest.main()
