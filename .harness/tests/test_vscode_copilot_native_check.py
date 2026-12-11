#!/usr/bin/env python3
"""Regression tests for the pure readers in ``.harness/vscode-copilot-native-check.py`` (goal 0016).

The native check needs the Codex binary, so the gate never runs it. These cases exercise the half that
decides what it asserts: the expectations are the inherited reader's own answer for the source session
(``ccc/internal/ccc/readeroracle`` prints it), never a second reading of the editor's format in Python.
The reader's treatment of the three shapes the check must survive -- a hidden invocation with no visible
sibling, a duplicate visible invocation sharing one nonempty ``toolCallId``, and a response split into
text parts -- is pinned in Go beside that command
(``ccc/internal/ccc/readeroracle/main_test.go``, against
``agentsview/internal/parser/vscode_copilot.go``). The cases here pin that the expectations are derived
from the answer those shapes produce, and that the report readers only recognise the shapes the route
writes.
"""

from __future__ import annotations

import importlib.util
import json
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
SCRIPTS = ROOT / ".harness"


def load_native_check():
    spec = importlib.util.spec_from_file_location(
        "shipped_vscode_copilot_native_check", SCRIPTS / "vscode-copilot-native-check.py")
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


NATIVE_CHECK = load_native_check()

PROMPTS = ["Which file holds the retry cap, and what is the cap?",
           "And how many attempts does the policy allow?",
           "Which test covers that cap?"]
CAP_COMMAND = "grep -n maxBackoffSeconds internal/retry/config.go"
TESTS_COMMAND = "grep -n maxAttempts internal/retry/policy_test.go"


def call(call_id: str, command: str = "") -> dict:
    """One tool call as the reader answers it: its id, and the input object it built."""
    input_json = json.dumps({"command": command}) if command else "{}"
    return {"tool_use_id": call_id, "name": "copilot_runInTerminal", "input_json": input_json}


def conversation(messages: list[dict], **source) -> dict:
    """One reader answer, with the source block the checks read and the fidelity they refuse."""
    return {"source": {"provider": NATIVE_CHECK.SOURCE_PROVIDER, "cwd": "", **source},
            "messages": messages, "fidelity": {"malformed_lines": 0}}


class ReaderEvidenceCheck(unittest.TestCase):
    def test_the_reads_answer_supplies_every_expectation(self) -> None:
        # The committed fixture's answer: three prompts, the second request's plain answer, and the first
        # and third requests' calls, which share one call id across two records.
        answer = conversation([
            {"ordinal": 0, "role": "user", "content": PROMPTS[0]},
            {"ordinal": 1, "role": "assistant", "content": "[Bash: copilot_runInTerminal]",
             "tool_calls": [call("toolu_retry_cap", CAP_COMMAND)]},
            {"ordinal": 2, "role": "user", "content": PROMPTS[1]},
            {"ordinal": 3, "role": "assistant",
             "content": "Four attempts, and thirty seconds of backoff between them."},
            {"ordinal": 4, "role": "user", "content": PROMPTS[2]},
            {"ordinal": 5, "role": "assistant", "content": "[Bash: copilot_runInTerminal]",
             "tool_calls": [call("toolu_retry_cap", TESTS_COMMAND)]},
        ], project="example-api")
        evidence = NATIVE_CHECK.reader_evidence(answer)
        self.assertEqual(evidence["prompts"], PROMPTS)
        self.assertEqual(evidence["answers"],
                         ["Four attempts, and thirty seconds of backoff between them."])
        self.assertEqual(evidence["call_ids"], ["toolu_retry_cap", "toolu_retry_cap"])
        self.assertEqual(evidence["commands"], [CAP_COMMAND, TESTS_COMMAND])
        self.assertEqual(evidence["tool_bearing_messages"], 2)
        self.assertEqual(evidence["repeated_tool_ids"], 1)
        self.assertEqual(evidence["malformed_lines"], 0)
        self.assertTrue(evidence["records_no_cwd"],
                        "the chat-session document records no working directory")

    def test_a_hidden_invocation_with_no_visible_sibling_is_an_expected_call(self) -> None:
        # The document holds one invocation whose presentation is "hidden" and no visible invocation
        # under its id. The carried reader keeps it (its hidden-drop test needs a visible sibling), so
        # the answer holds the call and the check must expect it -- dropping every hidden invocation
        # would expect no call and judge the conversion against a source it never read.
        answer = conversation([
            {"ordinal": 0, "role": "user", "content": "which file?"},
            {"ordinal": 1, "role": "assistant", "content": "[Bash: copilot_runInTerminal]",
             "tool_calls": [call("toolu_hidden", "ls")]},
        ])
        evidence = NATIVE_CHECK.reader_evidence(answer)
        self.assertEqual(evidence["call_ids"], ["toolu_hidden"])
        self.assertEqual(evidence["commands"], ["ls"])
        self.assertEqual(evidence["tool_bearing_messages"], 1)
        self.assertEqual(evidence["repeated_tool_ids"], 0)

    def test_a_duplicate_visible_invocation_is_one_call_in_the_read(self) -> None:
        # The document holds two visible invocations sharing one nonempty toolCallId. The carried reader
        # deduplicates them by that id and keeps the first, so the answer holds one call; reading the
        # document here would expect two and make the check disagree with the reader it verifies.
        answer = conversation([
            {"ordinal": 0, "role": "user", "content": "which file?"},
            {"ordinal": 1, "role": "assistant", "content": "[Bash: copilot_runInTerminal]",
             "tool_calls": [call("toolu_dup", "first")]},
        ])
        evidence = NATIVE_CHECK.reader_evidence(answer)
        self.assertEqual(evidence["call_ids"], ["toolu_dup"])
        self.assertEqual(evidence["commands"], ["first"])
        self.assertEqual(evidence["repeated_tool_ids"], 0)

    def test_a_multi_part_plain_response_is_the_whole_answer_in_the_read(self) -> None:
        # The document's response is several markdown parts; the carried reader joins and trims them, so
        # the answer is the whole text and an expectation taken from one part alone would assert a
        # fragment.
        answer = conversation([
            {"ordinal": 0, "role": "user", "content": "and then?"},
            {"ordinal": 1, "role": "assistant",
             "content": "Four attempts, and thirty seconds between them."},
        ])
        self.assertEqual(NATIVE_CHECK.reader_evidence(answer)["answers"],
                         ["Four attempts, and thirty seconds between them."])

    def test_an_input_object_without_a_command_keeps_the_command_list_aligned(self) -> None:
        # A call whose reader input records a message rather than a command still occupies its place in
        # the list: pairing commands with calls by position would otherwise check the wrong argument.
        answer = conversation([
            {"ordinal": 0, "role": "user", "content": "which file?"},
            {"ordinal": 1, "role": "assistant", "content": "[Bash: copilot_runInTerminal]",
             "tool_calls": [call("toolu_one", CAP_COMMAND),
                            {"tool_use_id": "toolu_two", "name": "copilot_runInTerminal",
                             "input_json": json.dumps({"message": "listed the directory"})}]},
        ])
        self.assertEqual(NATIVE_CHECK.reader_evidence(answer)["commands"], [CAP_COMMAND, ""])

    def test_a_source_that_records_a_directory_is_not_the_no_cwd_fact(self) -> None:
        answer = conversation([], cwd="/work/example-api")
        self.assertFalse(NATIVE_CHECK.reader_evidence(answer)["records_no_cwd"])

    def test_a_read_that_lost_lines_is_not_an_expectation(self) -> None:
        answer = conversation([])
        answer["fidelity"]["malformed_lines"] = 2
        self.assertEqual(NATIVE_CHECK.reader_evidence(answer)["malformed_lines"], 2)

    def test_an_empty_answer_supplies_nothing(self) -> None:
        # The reading has to have a subject: an answer with no messages yields nothing, and the cases
        # above are only meaningful while a real answer yields something.
        evidence = NATIVE_CHECK.reader_evidence({})
        self.assertEqual(evidence["prompts"], [])
        self.assertEqual(evidence["answers"], [])
        self.assertEqual(evidence["call_ids"], [])
        self.assertEqual(evidence["commands"], [])
        self.assertEqual(evidence["tool_bearing_messages"], 0)

    def test_an_input_that_is_not_one_json_object_records_no_command(self) -> None:
        self.assertEqual(NATIVE_CHECK.argument_command("not json"), "")
        self.assertEqual(NATIVE_CHECK.argument_command("null"), "")
        self.assertEqual(NATIVE_CHECK.argument_command(json.dumps({"message": "no command"})), "")


class FixtureCheck(unittest.TestCase):
    def test_the_committed_fixture_is_where_the_check_copies_it_from(self) -> None:
        document, manifest = NATIVE_CHECK.fixture_paths(ROOT)
        self.assertTrue(document.is_file(), f"{document} is missing")
        self.assertTrue(manifest.is_file(), f"{manifest} is missing")
        self.assertEqual(document.stem, NATIVE_CHECK.SOURCE_SESSION)


class ReportReaderCheck(unittest.TestCase):
    def test_loss_rows_names_each_category(self) -> None:
        document = {"conversion": {"losses": [
            {"category": "session_cwd", "disposition": "carried-with-caveat", "count": 1},
            {"category": "unresolved_dialogue", "disposition": "omitted", "count": 2},
        ]}}
        rows = NATIVE_CHECK.loss_rows(document)
        self.assertEqual(set(rows), {"session_cwd", "unresolved_dialogue"})
        self.assertEqual(rows["unresolved_dialogue"]["count"], 2)
        self.assertEqual(NATIVE_CHECK.loss_rows({}), {})

    def test_installed_evidence_reads_the_written_records(self) -> None:
        records = [
            {"type": "session_meta", "payload": {"id": "thread", "cwd": "/work/project"}},
            {"type": "response_item", "payload": {"type": "message", "role": "user",
                                                  "content": [{"type": "input_text", "text": "go"}]}},
            {"type": "response_item", "payload": {"type": "function_call", "name": "Bash",
                                                  "arguments": "{\"command\":\"ls\"}", "call_id": "c1"}},
        ]
        cwd, texts, calls = NATIVE_CHECK.installed_evidence(records)
        self.assertEqual(cwd, "/work/project")
        self.assertEqual(texts, ["go"])
        self.assertEqual(calls, [("c1", "{\"command\":\"ls\"}")])

    def test_installed_records_refuses_a_line_that_is_not_an_object(self) -> None:
        with tempfile.TemporaryDirectory() as scratch:
            path = Path(scratch) / "rollout.jsonl"
            path.write_text('{"type": "session_meta", "payload": {}}\nnull\n', encoding="utf-8")
            with self.assertRaises(ValueError) as raised:
                NATIVE_CHECK.installed_records(path)
            self.assertIn("line 2", str(raised.exception))


class InvocationCheck(unittest.TestCase):
    def test_a_quoted_home_is_the_same_invocation(self) -> None:
        home = Path("codex home")
        command = "CODEX_HOME='codex home' codex resume 01a255c2-7c0c-725d-bbdf-e9d6dd8e2dc2"
        self.assertTrue(NATIVE_CHECK.reported_invocation(
            command, "codex", "01a255c2-7c0c-725d-bbdf-e9d6dd8e2dc2", home))

    def test_an_unquoted_home_or_a_different_subject_is_refused(self) -> None:
        home = Path("codex home")
        thread = "01a255c2-7c0c-725d-bbdf-e9d6dd8e2dc2"
        self.assertFalse(NATIVE_CHECK.reported_invocation(
            f"CODEX_HOME=codex home codex resume {thread}", "codex", thread, home))
        self.assertFalse(NATIVE_CHECK.reported_invocation(
            "CODEX_HOME='codex home' codex resume other", "codex", thread, home))

    def test_same_file_answers_only_for_one_file(self) -> None:
        with tempfile.TemporaryDirectory() as scratch:
            path = Path(scratch) / "a.jsonl"
            path.write_text("{}\n", encoding="utf-8")
            self.assertTrue(NATIVE_CHECK.same_file(path, path))
            self.assertFalse(NATIVE_CHECK.same_file(path, path.with_name("b.jsonl")))


if __name__ == "__main__":
    unittest.main()
