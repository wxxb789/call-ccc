#!/usr/bin/env python3
"""Source-direction turn, invocation, and end-to-end run tests for `.harness/opencode-native-check.py`."""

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
    CODEX_RESUME_ARGUMENTS,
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


class SourceTurnVector(unittest.TestCase):
    """The report's two argument vectors are read against what this check knows on its own: the harness it
    probed and the session it converted. The exec form (``read_codex_turn_vector``) is the words one real
    turn runs; the interactive form (``read_codex_resume_vector``) is the line printed beside it. Both are
    read on *every* run -- ``record_codex_invocation`` asks for both, so a load-only run, which runs no
    turn, cannot accept a consistently rendered pair naming another program (finding 2 of the round's
    review)."""

    def target(self, **overrides) -> dict:
        target = {"session_id": "01a1f342-0000-7000-8000-000000000001",
                  "resume_arguments": ["/bin/codex", "resume",
                                       "01a1f342-0000-7000-8000-000000000001"],
                  "exec_resume_arguments": ["/bin/codex", "exec", "resume",
                                            "01a1f342-0000-7000-8000-000000000001",
                                            NATIVE_CHECK.PROMPT_PLACEHOLDER]}
        target.update(overrides)
        return target

    def test_the_vector_is_read_against_this_runs_harness_and_session(self) -> None:
        identity, problem = NATIVE_CHECK.read_codex_turn_vector(self.target(), "/bin/codex")
        self.assertEqual(problem, "")
        self.assertEqual(identity, ["exec", "resume", "01a1f342-0000-7000-8000-000000000001"])

    def test_a_vector_naming_another_program_session_or_shape_is_refused(self) -> None:
        cases = {
            "another program": self.target(exec_resume_arguments=["/bin/other", "exec", "resume",
                                                                  "01a1f342-0000-7000-8000-000000000001",
                                                                  NATIVE_CHECK.PROMPT_PLACEHOLDER]),
            "another session": self.target(exec_resume_arguments=["/bin/codex", "exec", "resume",
                                                                  "01a1f342-0000-7000-8000-000000000002",
                                                                  NATIVE_CHECK.PROMPT_PLACEHOLDER]),
            "no placeholder": self.target(exec_resume_arguments=["/bin/codex", "exec", "resume",
                                                                 "01a1f342-0000-7000-8000-000000000001",
                                                                 "a prompt spelled here"]),
            "another subcommand": self.target(exec_resume_arguments=["/bin/codex", "resume",
                                                                     "01a1f342-0000-7000-8000-000000000001"]),
            "no vector": self.target(exec_resume_arguments=[]),
        }
        for label, target in cases.items():
            with self.subTest(case=label):
                identity, problem = NATIVE_CHECK.read_codex_turn_vector(target, "/bin/codex")
                self.assertEqual(identity, [])
                self.assertTrue(problem, f"{label} was accepted")

    def test_the_interactive_vector_is_read_against_this_runs_harness_and_session(self) -> None:
        words, problem = NATIVE_CHECK.read_codex_resume_vector(self.target(), "/bin/codex")
        self.assertEqual(problem, "")
        self.assertEqual(words, ["/bin/codex", "resume", "01a1f342-0000-7000-8000-000000000001"])

    def test_an_interactive_vector_naming_another_program_session_or_shape_is_refused(self) -> None:
        cases = {
            "another program": self.target(resume_arguments=["/bin/other", "resume",
                                                             "01a1f342-0000-7000-8000-000000000001"]),
            "another session": self.target(resume_arguments=["/bin/codex", "resume",
                                                             "01a1f342-0000-7000-8000-000000000002"]),
            "an extra word": self.target(resume_arguments=["/bin/codex", "resume",
                                                           "01a1f342-0000-7000-8000-000000000001",
                                                           "--last"]),
            "the exec subcommand": self.target(resume_arguments=["/bin/codex", "exec", "resume",
                                                                 "01a1f342-0000-7000-8000-000000000001"]),
            "no vector": self.target(resume_arguments=[]),
        }
        for label, target in cases.items():
            with self.subTest(case=label):
                words, problem = NATIVE_CHECK.read_codex_resume_vector(target, "/bin/codex")
                self.assertEqual(words, [])
                self.assertTrue(problem, f"{label} was accepted")

    def test_the_invocation_record_reads_both_vectors_without_a_turn(self) -> None:
        """The finding-2 rule: the run that asks for no turn reads the vectors here, so a pair that agrees
        with its own rendered lines but names another program is a failed check rather than a passed one.
        The lines' own reading still passes -- they are exactly the words the report's vectors carry --
        which is what makes the vectors' own reading the rule that catches this shape."""
        home = Path("/tmp/home")

        def report_of(program: str) -> dict:
            target = self.target(resume_arguments=[program, "resume",
                                                   "01a1f342-0000-7000-8000-000000000001"],
                                 exec_resume_arguments=[program, "exec", "resume",
                                                        "01a1f342-0000-7000-8000-000000000001",
                                                        NATIVE_CHECK.PROMPT_PLACEHOLDER])
            target["resume_environment"] = {NATIVE_CHECK.CODEX_HOME_ENV: str(home)}
            target["resume_command"] = codex_invocation(home, target["resume_arguments"])
            target["exec_resume_command"] = codex_invocation(home, target["exec_resume_arguments"])
            return target

        with recorded() as results:
            NATIVE_CHECK.record_codex_invocation(report_of("/bin/codex"), "/bin/codex", home)
            self.assertEqual({name: state for name, state, _ in results},
                             {"the printed resume lines name this run's own home and session": "PASS"})
        with recorded() as results:
            NATIVE_CHECK.record_codex_invocation(report_of("/bin/other"), "/bin/codex", home)
            recorded_states = {name: (state, detail) for name, state, detail in results}
        state, detail = recorded_states["the printed resume lines name this run's own home and session"]
        self.assertEqual(state, "FAIL", "a pair naming another program was accepted without a turn")
        self.assertIn("'/bin/other'", detail)


class SourceInvocationReading(unittest.TestCase):
    """The printed Codex line is read the way a shell reads it: the assignment first and unquoted, then the
    words -- a quoted assignment is the *program* to a shell, so nothing sets the variable and the pasted
    command resumes the caller's own home.

    Each case drives both path flavours (``PATH_FLAVOURS``) and builds its line with ``codex_invocation``,
    the quoting the renderer itself applies, so the Windows spelling is exercised on this host too: a
    hand-spelled ``CODEX_HOME=/home/x`` beside ``Path('/home/x')`` reads back as the invocation only where
    ``str(Path(...))`` holds no backslash, which is the ``windows-latest`` job's answer and not this
    one's."""

    #: The home the line resumes, as text: each case spells it with the flavour it drives, so no separator
    #: or drive letter is hard-coded for one host.
    HOME = "/home/x"

    def test_the_right_line_is_read_as_the_invocation(self) -> None:
        for flavour in PATH_FLAVOURS:
            with self.subTest(flavour=flavour.__name__):
                home = flavour(self.HOME)
                line = codex_invocation(home, CODEX_RESUME_ARGUMENTS)
                self.assertEqual(NATIVE_CHECK.shell_words(line),
                                 [f"{NATIVE_CHECK.CODEX_HOME_ENV}={home}", *CODEX_RESUME_ARGUMENTS],
                                 "the case's own line is not the invocation's words")
                self.assertTrue(NATIVE_CHECK.reads_as_a_codex_invocation(
                    line, home, CODEX_RESUME_ARGUMENTS), line)

    def test_a_quoted_or_shell_acting_line_is_not_the_invocation(self) -> None:
        for flavour in PATH_FLAVOURS:
            with self.subTest(flavour=flavour.__name__):
                home = flavour(self.HOME)
                # The whole assignment as one single-quoted word, its value spelled bare inside the quotes
                # (a shell reads backslashes literally there, so this is a spelling of the *value*, not a
                # second quoting of it): a shell reads the word as the *program* to run, which is why the
                # word reading below is asserted -- it reads back exactly as the invocation's words do.
                quoted = (f"'{NATIVE_CHECK.CODEX_HOME_ENV}={home}' "
                          + " ".join(shlex.quote(word) for word in CODEX_RESUME_ARGUMENTS))
                refusals = {
                    # A shell reads a quoted assignment as the *program* to run: nothing sets the
                    # variable, whatever the words read back as (which is why the reading is asserted
                    # first). The renderer never emits this spelling; it is the defect the rule is about.
                    "a quoted assignment": (
                        quoted, [f"{NATIVE_CHECK.CODEX_HOME_ENV}={home}", *CODEX_RESUME_ARGUMENTS]),
                    # `;` ends the assignment and starts another command, so the variable keeps only the
                    # part before it and a program of the rest is run.
                    "an unquoted separator": (
                        f"{NATIVE_CHECK.CODEX_HOME_ENV}={home};" + " ".join(CODEX_RESUME_ARGUMENTS), None),
                    # Another home is another store, however the line is spelled.
                    "another home": (codex_invocation(flavour("/home/y"), CODEX_RESUME_ARGUMENTS), None),
                }
                for label, (line, words) in refusals.items():
                    with self.subTest(case=label):
                        if words is not None:
                            self.assertEqual(NATIVE_CHECK.shell_words(line), words, line)
                        self.assertFalse(NATIVE_CHECK.reads_as_a_codex_invocation(
                            line, home, CODEX_RESUME_ARGUMENTS), line)


class SourceTurn(unittest.TestCase):
    """One real turn, run through the report's own vector, recorded as what the harness answered."""

    def setUp(self) -> None:
        self.scratch = tempfile.TemporaryDirectory()
        self.addCleanup(self.scratch.cleanup)
        self.rollout = Path(self.scratch.name) / "rollout.jsonl"
        self.before = [{"type": "session_meta", "payload": {"id": "x"}},
                       {"type": "response_item", "payload": {"type": "message", "role": "user",
                                                             "content": [{"text": "a prompt"}]}}]
        self.rollout.write_text("\n".join(json.dumps(record) for record in self.before) + "\n",
                                encoding="utf-8")
        self.target = {"session_id": "01a1f342-0000-7000-8000-000000000001",
                       "cwd": self.scratch.name,
                       "exec_resume_arguments": ["/bin/codex", "exec", "resume",
                                                 "01a1f342-0000-7000-8000-000000000001",
                                                 NATIVE_CHECK.PROMPT_PLACEHOLDER]}

    def turn(self, answer: str, *, exit_code: int = 0, grow: bool = True) -> None:
        """Drive one turn in-process: the stub harness appends the records a real turn appends (the prompt
        and its answer) and answers with the words the check prints."""
        def fake_deadline(cmd, cwd=None, env=None, timeout=None, replace_env=False):
            if grow:
                with self.rollout.open("a", encoding="utf-8") as handle:
                    handle.write(json.dumps({"type": "response_item",
                                             "payload": {"type": "message", "role": "user",
                                                         "content": [{"text": "a turn"}]}}) + "\n")
                    handle.write(json.dumps({"type": "response_item",
                                             "payload": {"type": "message", "role": "assistant",
                                                         "content": [{"text": answer}]}}) + "\n")
            return completed(stdout=(answer + "\n") if answer else "",
                             stderr="the harness's own diagnostics\n", returncode=exit_code)
        args = mock.Mock(resume_prompt="a turn", expect=("TURN-OK" if answer == "TURN-OK" else None))
        with recorded() as results, \
             mock.patch.object(NATIVE_CHECK, "deadline_run", side_effect=fake_deadline):
            stdout = io.StringIO()
            with contextlib.redirect_stdout(stdout):
                NATIVE_CHECK.run_source_turn(args, self.target, "/bin/codex", Path("/home/x"), self.rollout,
                                             self.before)
            # Read inside the context: the recorded() helper restores the shared list when it leaves.
            self.results = {name: (state, detail) for name, state, detail in results}
            self.states = [state for _, state, _ in results]
        self.printed = stdout.getvalue()

    def test_a_turn_that_answered_is_a_pass_with_the_growth_read(self) -> None:
        self.turn("TURN-OK")
        state, detail = self.results["a real turn continues from the installed session"]
        self.assertEqual(state, "PASS", detail)
        appended, appended_detail = self.results["the turn was appended to the installed session"]
        self.assertEqual(appended, "PASS", appended_detail)
        self.assertIn("2 record(s) before the turn, 4 after", appended_detail)
        self.assertIn("the records the conversion wrote are unchanged", appended_detail)
        self.assertIn(NATIVE_CHECK.TURN_OUTPUT_MARKER, self.printed)
        self.assertIn("TURN-OK", self.printed)

    def test_a_refused_turn_is_a_failed_check_and_never_a_skip(self) -> None:
        """Measured on this host: a Codex turn in a scratch home answers 401 (its credential is the
        caller's own store, and this build never copies one). The harness's own words are printed and the
        check fails -- a requested turn is never a pass and never a skip the verdict ignores."""
        self.turn("", exit_code=1, grow=True)
        state, detail = self.results["a real turn continues from the installed session"]
        self.assertEqual(state, "FAIL", detail)
        self.assertIn("exit 1", detail)
        self.assertIn("the harness's own diagnostics", self.printed)

    def test_a_turn_that_left_the_rollout_the_same_is_not_a_turn(self) -> None:
        self.turn("TURN-OK", grow=False)
        state, _ = self.results["a real turn continues from the installed session"]
        self.assertEqual(state, "FAIL")
        self.assertNotIn("SKIP", self.states,
                         "a requested turn may never be a skip the verdict ignores")

    def test_a_vector_that_is_not_this_turns_runs_nothing(self) -> None:
        self.target["exec_resume_arguments"] = ["/bin/other", "exec", "resume",
                                                "01a1f342-0000-7000-8000-000000000001",
                                                NATIVE_CHECK.PROMPT_PLACEHOLDER]
        called: list[list[str]] = []
        args = mock.Mock(resume_prompt="a turn", expect=None)
        with recorded() as results, \
             mock.patch.object(NATIVE_CHECK, "deadline_run", side_effect=lambda *a, **k: called.append(a) or
                               completed()):
            with contextlib.redirect_stdout(io.StringIO()):
                NATIVE_CHECK.run_source_turn(args, self.target, "/bin/codex", Path("/home/x"), self.rollout,
                                             self.before)
            states = [state for _, state, _ in results]
        self.assertEqual(called, [], "a turn ran on a vector that was not this run's")
        self.assertEqual(states, ["FAIL"])


class SourceDirectionRun(unittest.TestCase):
    """The whole direction driven in-process: the harness's own importer, the CLI conversion, the target's
    loader and the turn are all stubbed, so *the flow itself* is exercised without either harness -- which
    level the conversion is asked for, which commands run in which order, and whether every check the run
    promises is reached.

    ``drive`` returns everything each case asserts on: the exit code, the recorded states, the recorded
    detail lines, the printed output, the commands the run issued and the harness verbs it asked for.
    ``source`` is the document the CLI is pointed at (``--source``): the committed fixture by default, a
    case's own document when it drives a shape the fixture does not hold."""

    def drive(self, document: dict, *, document_path: Path | None = None, reported_codex: str = "/usr/bin/codex",
              probed_codex: str = "/usr/bin/codex", resume_prompt: str | None = "a turn",
              expect: str = "TURN-OK",
              ) -> tuple[int, dict[str, str], dict[str, str], str, list[list[str]], list[list[str]]]:
        """Drive one source-direction run against the stubbed harnesses. ``reported_codex`` and
        ``probed_codex`` are the program word the report's own vectors carry and the harness this check
        probed: they differ for the case about a report naming another program."""
        root = Path(__file__).resolve().parents[2]
        session_id = document["info"]["id"]
        with tempfile.TemporaryDirectory() as scratch_dir:
            scratch = Path(scratch_dir)
            rollout = scratch / "codex-home" / "sessions" / "2026" / "05" / "08" / "rollout-x.jsonl"
            rollout.parent.mkdir(parents=True)
            rollout.write_text("\n".join(json.dumps(record) for record in rollout_records_of(document))
                               + "\n", encoding="utf-8")
            codex_home = scratch / "codex-home"
            conversion = conversion_report_of(document, rollout, codex_home, reported_codex)
            commands: list[list[str]] = []
            verbs: list[list[str]] = []
            store = {"holds": False}

            def fake_ask(opencode, verb, data_root, cwd=None, timeout=None):
                verbs.append(list(verb))
                if verb[1] == "import":
                    store["holds"] = True
                    return completed(stdout=f"Imported session: {session_id}\n")
                if verb[1] == "export":
                    if store["holds"] and verb[2] == session_id:
                        return completed(stdout=json.dumps(document))
                    return completed(stderr=f"Session not found: {verb[2]}\n", returncode=1)
                if verb[1] == "delete":
                    store["holds"] = False
                    return completed(stdout=f"Session {session_id} deleted\n")
                return completed()

            def fake_deadline(cmd, cwd=None, env=None, timeout=None, replace_env=False):
                commands.append(list(cmd))
                if cmd[-1] == "--version":
                    return completed(stdout=cmd[0] + " 9.9.9\n")
                if cmd[0].endswith("opencode") and cmd[1] == "session":
                    return fake_ask(cmd[0], cmd[1:], Path("/data"), cwd=cwd)
                if len(cmd) > 1 and cmd[1] == "build":
                    return completed(stdout="built\n")
                if len(cmd) > 1 and cmd[1] == "continue":
                    return completed(stdout=json.dumps(conversion))
                if len(cmd) > 1 and cmd[1] == "exec":
                    # A real turn appends the prompt it was given and the answer it produced.
                    with rollout.open("a", encoding="utf-8") as handle:
                        handle.write(json.dumps({"type": "response_item",
                                                 "payload": {"type": "message", "role": "user",
                                                             "content": [{"text": resume_prompt}]}})
                                     + "\n")
                        handle.write(json.dumps({"type": "response_item",
                                                 "payload": {"type": "message", "role": "assistant",
                                                             "content": [{"text": "TURN-OK"}]}}) + "\n")
                    return completed(stdout="TURN-OK\n")
                return completed(stdout="\n")

            args = mock.Mock(direction=NATIVE_CHECK.SOURCE_DIRECTION,
                             source=str(document_path) if document_path else None,
                             target_home=None, resume_prompt=resume_prompt, expect=expect,
                             keep=False, json=False)
            with mock.patch.object(NATIVE_CHECK, "BINARY",
                                   scratch / "bin" / "ccc-native-check-opencode"), \
                 mock.patch.object(NATIVE_CHECK, "ask_opencode", side_effect=fake_ask), \
                 mock.patch.object(NATIVE_CHECK, "deadline_run", side_effect=fake_deadline):
                with recorded() as results:
                    stdout = io.StringIO()
                    with contextlib.redirect_stdout(stdout):
                        code = NATIVE_CHECK.run_source_direction(args, root, "go", "/usr/bin/opencode",
                                                                 probed_codex, scratch)
                    states = {name: state for name, state, _ in results}
                    details = {name: detail for name, _, detail in results}
            printed = stdout.getvalue()
        return code, states, details, printed, commands, verbs

    def test_an_opencode_source_converts_through_the_flow_and_asks_for_the_load_level(self) -> None:
        root = Path(__file__).resolve().parents[2]
        document = json.loads((root / NATIVE_CHECK.FIXTURE_ROOT
                               / NATIVE_CHECK.OPENCODE_SOURCE_FIXTURE).read_text(encoding="utf-8"))
        session_id = document["info"]["id"]
        code, states, _, printed, commands, verbs = self.drive(document)

        converted = [command for command in commands if len(command) > 1 and command[1] == "continue"]
        self.assertEqual(len(converted), 1, f"the flow ran {len(converted)} conversions: {commands}")
        self.assertIn("--verify", converted[0])
        self.assertEqual(converted[0][converted[0].index("--verify") + 1], "load",
                         "the conversion must run no turn: the one this check runs is its own")
        self.assertNotIn("--resume-prompt", converted[0])
        self.assertIn(["session", "delete", session_id], verbs,
                      "the run did not remove the session it planted")
        self.assertEqual([state for state in states.values() if state == "FAIL"], [],
                         f"a check failed: {printed[-800:]}")
        self.assertEqual(code, 0, printed[-800:])
        self.assertIn("a real turn continues from the installed session", states)
        self.assertIn(NATIVE_CHECK.TURN_OUTPUT_MARKER, printed)

    def test_a_document_with_a_mixed_record_converts_without_a_false_difference(self) -> None:
        """Finding 1 of the round's review, driven through the flow: an assistant record carrying a text
        part beside a completed tool part is a shape a caller's own ``--source`` document may hold (the
        committed fixture does not). Its text is not established for the read, so a conversion writes the
        call and its result and no message for the text -- and the run has to report that as the conversion
        it is, not as a difference the conversion cannot avoid. The rollout here is what the measured
        writer writes (``rollout_records_of``), so a run that went back to expecting the document's own
        reading for the installed rollout is a failed check, in this case."""
        root = Path(__file__).resolve().parents[2]
        fixture = json.loads((root / NATIVE_CHECK.FIXTURE_ROOT
                              / NATIVE_CHECK.OPENCODE_SOURCE_FIXTURE).read_text(encoding="utf-8"))
        mixed = {"id": "msg_mixed0000000000000000000001", "type": "assistant", "agent": "build",
                 "model": {"id": "example-model", "providerID": "example-proxy"},
                 "time": {"created": 1778231710500, "completed": 1778231710800},
                 "content": [
                     {"type": "text", "text": "Let me check the policy file too."},
                     {"type": "tool", "id": "call_mixed0000000000000000000001", "name": "read",
                      "state": {"status": "completed",
                                "input": {"path": "/home/user/code/example-api/internal/retry/policy.go"},
                                "content": [{"type": "text", "text": "40: const maxAttempts = 4"}]}}]}
        document = {**fixture, "messages": [*(fixture["messages"][:5]), mixed]}
        with tempfile.TemporaryDirectory() as directory:
            document_path = Path(directory) / "mixed-document.json"
            document_path.write_text(json.dumps(document), encoding="utf-8")
            code, states, _, printed, _, _ = self.drive(document, document_path=document_path)

        difference = [name for name, state in states.items() if state == "FAIL"]
        self.assertEqual(difference, [], f"a check failed on a correctly disclosed conversion: {printed[-800:]}")
        self.assertEqual(code, 0, printed[-800:])
        self.assertEqual(
            states["the installed rollout holds what a conversion writes of the fixture's own prompts, "
                   "tool call, result text and texts"], "PASS")

    def test_a_whitespace_only_assistant_record_converts_without_a_false_difference(self) -> None:
        """The r2 round's whitespace finding, driven through the flow: a caller's ``--source`` document may
        hold an assistant record whose text is only whitespace. The reader's own filter drops it, and where
        token usage keeps it the writer's whitespace rule still writes no message -- so the run must expect
        no message for it and report the conversion as the conversion it is. The fabricated rollout here is
        the measured writer's own rule (``rollout_records_of``: no message for the blank record), which is
        what the pre-fix expectation (truthy on any non-empty rendering) would have reported as a missing
        assistant text."""
        root = Path(__file__).resolve().parents[2]
        fixture = json.loads((root / NATIVE_CHECK.FIXTURE_ROOT
                              / NATIVE_CHECK.OPENCODE_SOURCE_FIXTURE).read_text(encoding="utf-8"))
        blank = {"id": "msg_blank00000000000000000000001", "type": "assistant", "agent": "build",
                 "model": {"id": "example-model", "providerID": "example-proxy"},
                 "time": {"created": 1778231710900, "completed": 1778231711000},
                 "content": [{"type": "text", "text": "   "}]}
        document = {**fixture, "messages": [*fixture["messages"], blank]}
        records = rollout_records_of(document)
        self.assertNotIn("   ", [block.get("text") for record in records
                                 for block in (record.get("payload") or {}).get("content") or []
                                 if isinstance(block, dict)],
                         "the fabricated rollout holds a message the writer writes none of")
        with tempfile.TemporaryDirectory() as directory:
            document_path = Path(directory) / "blank-document.json"
            document_path.write_text(json.dumps(document), encoding="utf-8")
            code, states, _, printed, _, _ = self.drive(document, document_path=document_path)

        difference = [name for name, state in states.items() if state == "FAIL"]
        self.assertEqual(difference, [], f"a check failed on a correctly disclosed conversion: {printed[-800:]}")
        self.assertEqual(code, 0, printed[-800:])
        self.assertEqual(
            states["the installed rollout holds what a conversion writes of the fixture's own prompts, "
                   "tool call, result text and texts"], "PASS")

    def test_a_load_only_run_reads_the_printed_vectors_and_fails_on_another_program(self) -> None:
        """Finding 2 of the round's review, driven through the flow: with no ``--resume-prompt`` no turn
        runs, so the report's argument vectors are read by ``record_codex_invocation`` alone -- the
        printed-line checks compare each rendered line with the report's own vector, and a consistently
        wrong pair (another program here) agrees with itself. The run must report that as a failed check and
        end FAIL, not PASS."""
        root = Path(__file__).resolve().parents[2]
        document = json.loads((root / NATIVE_CHECK.FIXTURE_ROOT
                              / NATIVE_CHECK.OPENCODE_SOURCE_FIXTURE).read_text(encoding="utf-8"))
        code, states, details, printed, _, _ = self.drive(document, reported_codex="/usr/bin/other-program",
                                                         resume_prompt=None, expect=None)

        self.assertEqual(
            states["the printed resume lines name this run's own home and session"], "FAIL",
            f"a load-only run accepted vectors naming another program: {printed[-800:]}")
        self.assertIn("'/usr/bin/other-program'",
                      details["the printed resume lines name this run's own home and session"])
        self.assertEqual(code, 1, printed[-800:])
        self.assertIn("a real turn was requested (--resume-prompt)", states)


if __name__ == "__main__":
    unittest.main()
