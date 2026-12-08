#!/usr/bin/env python3
"""Regression tests for the pure readers in ``scripts/visualstudio-copilot-native-check.py`` (goal 0017).

The native check needs the Codex binary, so the gate never runs it. These cases exercise the half that
decides what it asserts: the expectations are the inherited reader's own answer for the source
conversation (``ccc/internal/ccc/readeroracle`` prints it), never a second reading of an OpenTelemetry
span in Python. The reader's treatment of the trace's shapes -- a chat step that records a tool call, the
``execute_tool`` span that ran it, and a trace whose spans hold token counts and no conversation -- is
pinned in Go beside that command (``ccc/internal/ccc/readeroracle/main_test.go``, against
``agentsview/internal/parser/visualstudio_copilot.go``). The cases here pin that the expectations are
derived from the answer those shapes produce, and that the report readers only recognise the shapes the
route writes.
"""

from __future__ import annotations

import importlib.util
import json
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
SCRIPTS = ROOT / "scripts"


def load_native_check():
    spec = importlib.util.spec_from_file_location(
        "shipped_visualstudio_copilot_native_check",
        SCRIPTS / "visualstudio-copilot-native-check.py")
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


NATIVE_CHECK = load_native_check()

PROMPTS = ["Which file holds the retry cap, and what is the cap?",
           "Run the retry tests and report the result."]
ANSWERS = ["I'll read the retry policy first.",
           "The cap is `MaxBackoffSeconds = 30`, read from `src/Retry/RetryPolicy.cs`."]
CAP_INPUT = json.dumps({"file_path": "src/Retry/RetryPolicy.cs"})
TESTS_COMMAND = "dotnet test tests/Retry.Tests --filter FullyQualifiedName~RetryPolicy"


def call(call_id: str, input_json: str) -> dict:
    """One tool call as the reader answers it: its id and the input object it built."""
    return {"tool_use_id": call_id, "name": "read_file", "input_json": input_json}


def conversation(messages: list[dict], **source) -> dict:
    """One reader answer, with the source block the checks read."""
    return {"source": {"provider": NATIVE_CHECK.SOURCE_PROVIDER, "agent": "Visual Studio Copilot",
                       "project": "visualstudio", "cwd": "", **source},
            "messages": messages, "fidelity": {"malformed_lines": 0}}


class ReaderEvidenceCheck(unittest.TestCase):
    def test_the_reads_answer_supplies_every_expectation(self) -> None:
        # The committed fixture's answer, in the read's own order: two prompts, two text-only answers, the
        # two execute_tool records with their results, and the test call's command.
        answer = conversation([
            {"ordinal": 0, "role": "user", "content": PROMPTS[0]},
            {"ordinal": 1, "role": "assistant", "content": ANSWERS[0]},
            {"ordinal": 2, "role": "assistant", "content": "[Read: get_file]\nsrc/Retry/RetryPolicy.cs",
             "tool_calls": [call("call_cap_read", CAP_INPUT)],
             "tool_results": [{"tool_use_id": "call_cap_read", "status": "completed",
                               "content_raw": "MaxAttempts = 4\nMaxBackoffSeconds = 30"}]},
            {"ordinal": 3, "role": "assistant", "content": ANSWERS[1]},
            {"ordinal": 4, "role": "user", "content": PROMPTS[1]},
            {"ordinal": 5, "role": "assistant",
             "content": "[Bash: run_command_in_terminal]\n$ " + TESTS_COMMAND,
             "tool_calls": [call("call_retry_tests", json.dumps({"command": TESTS_COMMAND}))],
             "tool_results": [{"tool_use_id": "call_retry_tests", "status": "completed",
                               "content_raw": "Passed! - Failed: 0, Passed: 2, Skipped: 0"}]},
            {"ordinal": 6, "role": "assistant",
             "content": "Both retry tests pass: the cap and the attempt limit are asserted."},
        ])
        evidence = NATIVE_CHECK.reader_evidence(answer)
        self.assertEqual(evidence["provider"], NATIVE_CHECK.SOURCE_PROVIDER)
        self.assertEqual(evidence["agent"], "Visual Studio Copilot")
        self.assertEqual(evidence["project"], "visualstudio")
        self.assertEqual(evidence["prompts"], PROMPTS)
        self.assertEqual(evidence["answers"],
                         ANSWERS + ["Both retry tests pass: the cap and the attempt limit are asserted."])
        self.assertEqual(evidence["call_ids"], ["call_cap_read", "call_retry_tests"])
        self.assertEqual(evidence["inputs"],
                         [CAP_INPUT, json.dumps({"command": TESTS_COMMAND})])
        self.assertEqual(evidence["results"],
                         ["MaxAttempts = 4\nMaxBackoffSeconds = 30",
                          "Passed! - Failed: 0, Passed: 2, Skipped: 0"])
        self.assertEqual(evidence["tool_bearing_messages"], 2)
        self.assertEqual(len(evidence["renderings"]), 2)
        self.assertEqual(evidence["malformed_lines"], 0)
        self.assertTrue(evidence["records_no_cwd"],
                        "a trace records no working directory")

    def test_a_call_bearing_record_is_not_an_answer(self) -> None:
        # The reader renders a tool span's call into Content. That text is not the model's words, so the
        # check must not expect it in the installed file and must not count it as an answer.
        answer = conversation([
            {"ordinal": 0, "role": "user", "content": "read the file"},
            {"ordinal": 1, "role": "assistant", "content": "[Read: get_file]\nsrc/Retry/RetryPolicy.cs",
             "tool_calls": [call("call_cap_read", json.dumps({"file_path": "src/Retry/RetryPolicy.cs"}))]},
        ])
        evidence = NATIVE_CHECK.reader_evidence(answer)
        self.assertEqual(evidence["answers"], [])
        self.assertEqual(evidence["renderings"], ["[Read: get_file]\nsrc/Retry/RetryPolicy.cs"])
        self.assertEqual(evidence["tool_bearing_messages"], 1)

    def test_a_call_without_a_recorded_result_keeps_the_result_list_aligned(self) -> None:
        # A call the trace recorded with no execute_tool result still occupies its place, so pairing the
        # read's results with the installed outputs cannot check another call's result.
        answer = conversation([
            {"ordinal": 0, "role": "user", "content": "run it"},
            {"ordinal": 1, "role": "assistant", "content": "[Bash: x]",
             "tool_calls": [call("c1", json.dumps({"command": "one"})),
                            call("c2", json.dumps({"command": "two"}))],
             "tool_results": [{"tool_use_id": "c2", "status": "completed", "content_raw": "two's output"}]},
        ])
        evidence = NATIVE_CHECK.reader_evidence(answer)
        self.assertEqual(evidence["call_ids"], ["c1", "c2"])
        self.assertEqual(evidence["results"], ["", "two's output"])

    def test_a_source_that_records_a_directory_is_not_the_no_cwd_fact(self) -> None:
        evidence = NATIVE_CHECK.reader_evidence(conversation([], cwd="/work/solution"))
        self.assertFalse(evidence["records_no_cwd"])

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
        self.assertEqual(evidence["inputs"], [])
        self.assertEqual(evidence["results"], [])
        self.assertEqual(evidence["renderings"], [])
        self.assertEqual(evidence["tool_bearing_messages"], 0)


class ArgumentsMatchCheck(unittest.TestCase):
    def test_the_same_object_in_another_spelling_is_the_same_arguments(self) -> None:
        # Key order and spacing are not arguments: the reader and the writer both answer canonical JSON
        # for the same object, and the check compares the parsed values.
        self.assertTrue(NATIVE_CHECK.arguments_match('{"b": "x", "a": 1}', '{"a":1,"b":"x"}'))

    def test_a_changed_or_missing_argument_does_not_match(self) -> None:
        self.assertFalse(NATIVE_CHECK.arguments_match('{"file_path": "a"}', '{"file_path": "b"}'))
        self.assertFalse(NATIVE_CHECK.arguments_match('{"file_path": "a"}',
                                                      '{"file_path": "a", "start_line": 1}'))
        self.assertFalse(NATIVE_CHECK.arguments_match('{"file_path": "a"}', '{"filename": "a"}'))

    def test_a_call_with_no_reader_input_is_the_targets_empty_object(self) -> None:
        # The Codex writer answers an empty arguments string with "{}": that is the same call, and any
        # other object is not.
        self.assertTrue(NATIVE_CHECK.arguments_match("", "{}"))
        self.assertFalse(NATIVE_CHECK.arguments_match("", '{"command": "ls"}'))

    def test_arguments_that_are_not_json_do_not_match(self) -> None:
        self.assertFalse(NATIVE_CHECK.arguments_match("{", "{}"))
        self.assertFalse(NATIVE_CHECK.arguments_match('{"file_path": "a"}', "not json"))


class RefusalCheck(unittest.TestCase):
    def refusal(self, **overrides) -> dict:
        document = {"upstream_revision": "unused", "provider": NATIVE_CHECK.SOURCE_PROVIDER,
                    "session_id": NATIVE_CHECK.USAGE_ONLY_SESSION,
                    "state": NATIVE_CHECK.NO_CONVERSATION_STATE,
                    "detail": "no transferable conversation: session not found: ... produced no session"}
        document.update(overrides)
        return document

    def test_the_shipped_refusal_is_recognised(self) -> None:
        self.assertTrue(NATIVE_CHECK.refusal_is_no_conversation(
            self.refusal(), NATIVE_CHECK.SOURCE_PROVIDER, NATIVE_CHECK.USAGE_ONLY_SESSION))

    def test_a_converted_report_is_not_a_refusal(self) -> None:
        self.assertFalse(NATIVE_CHECK.refusal_is_no_conversation(
            {"state": "converted", "provider": NATIVE_CHECK.SOURCE_PROVIDER,
             "session_id": NATIVE_CHECK.USAGE_ONLY_SESSION, "detail": ""},
            NATIVE_CHECK.SOURCE_PROVIDER, NATIVE_CHECK.USAGE_ONLY_SESSION))

    def test_a_refusal_for_another_reference_is_not_this_one(self) -> None:
        self.assertFalse(NATIVE_CHECK.refusal_is_no_conversation(
            self.refusal(session_id=NATIVE_CHECK.SOURCE_SESSION),
            NATIVE_CHECK.SOURCE_PROVIDER, NATIVE_CHECK.USAGE_ONLY_SESSION))

    def test_a_refusal_that_does_not_name_the_answer_is_not_recognised(self) -> None:
        self.assertFalse(NATIVE_CHECK.refusal_is_no_conversation(
            self.refusal(detail="session not found"),
            NATIVE_CHECK.SOURCE_PROVIDER, NATIVE_CHECK.USAGE_ONLY_SESSION))

    def test_a_document_with_a_target_session_is_not_a_refusal(self) -> None:
        self.assertFalse(NATIVE_CHECK.refusal_is_no_conversation(
            self.refusal(target_session={"provider": "codex"}),
            NATIVE_CHECK.SOURCE_PROVIDER, NATIVE_CHECK.USAGE_ONLY_SESSION))


class FixtureCheck(unittest.TestCase):
    def test_both_committed_traces_are_where_the_check_copies_them_from(self) -> None:
        conversation, usage = NATIVE_CHECK.fixture_paths(ROOT)
        self.assertTrue(conversation.is_file(), f"{conversation} is missing")
        self.assertTrue(usage.is_file(), f"{usage} is missing")
        self.assertNotEqual(conversation.name, usage.name)

    def test_the_provider_is_not_another_copilot_source(self) -> None:
        self.assertEqual(NATIVE_CHECK.SOURCE_PROVIDER, "visualstudio-copilot")
        self.assertNotIn(NATIVE_CHECK.SOURCE_PROVIDER, {"vscode-copilot", "copilot"})

    def test_both_traces_are_planted_in_one_trace_root(self) -> None:
        conversation, usage = NATIVE_CHECK.fixture_paths(ROOT)
        with tempfile.TemporaryDirectory() as scratch:
            root = Path(scratch) / NATIVE_CHECK.COPY_ROOT
            copied = NATIVE_CHECK.copy_source(conversation, usage, root)
            self.assertEqual(copied.name, conversation.name)
            self.assertTrue(copied.is_file())
            self.assertTrue((root / usage.name).is_file())
            self.assertEqual(sorted(path.name for path in root.iterdir()),
                             sorted([conversation.name, usage.name]))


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
            {"type": "response_item", "payload": {"type": "function_call_output", "call_id": "c1",
                                                  "output": "a.txt"}},
        ]
        cwd, texts, calls, outputs = NATIVE_CHECK.installed_evidence(records)
        self.assertEqual(cwd, "/work/project")
        self.assertEqual(texts, ["go"])
        self.assertEqual(calls, [("c1", "{\"command\":\"ls\"}")])
        self.assertEqual(outputs, ["a.txt"])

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
