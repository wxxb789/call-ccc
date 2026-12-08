#!/usr/bin/env python3
"""Regression tests for the pure readers in ``scripts/vscode-copilot-native-check.py`` (goal 0016).

The native check needs the Codex binary, so the gate never runs it. These cases exercise the half that
decides what it asserts: the expectations are read out of the committed chat-session document rather than
out of a conversion's own report, and the report readers only recognise the shapes the route writes. Each
reading is driven through the shipped file's own bytes, so a check that stops reading its subject fails
here instead of passing vacuously.
"""

from __future__ import annotations

import importlib.util
import json
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
SCRIPTS = ROOT / "scripts"
FIXTURE = (ROOT / "ccc" / "internal" / "ccc" / "testdata" / "fixtures" / "vscode-copilot"
           / "workspaceStorage" / "0a1b2c3d4e5f" / "chatSessions")


def load_native_check():
    spec = importlib.util.spec_from_file_location(
        "shipped_vscode_copilot_native_check", SCRIPTS / "vscode-copilot-native-check.py")
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


NATIVE_CHECK = load_native_check()


def fixture_document() -> dict:
    path = FIXTURE / f"{NATIVE_CHECK.SOURCE_SESSION}.json"
    return json.loads(path.read_text(encoding="utf-8"))


class FixtureEvidenceCheck(unittest.TestCase):
    def test_the_expectations_are_the_documents_own_bytes(self) -> None:
        # The constants the check searches for are the document's own, so a fixture that moves fails the
        # native check's first reading instead of quietly comparing a conversion with itself.
        document = fixture_document()
        self.assertEqual(document["sessionId"], NATIVE_CHECK.SOURCE_SESSION)
        evidence = NATIVE_CHECK.fixture_evidence(document)
        self.assertEqual(len(evidence["prompts"]), 3)
        self.assertEqual(evidence["hidden_invocations"], 2)
        self.assertEqual(evidence["call_ids"], ["toolu_retry_cap", "toolu_retry_cap"])
        self.assertEqual(evidence["commands"],
                         ["grep -n maxBackoffSeconds internal/retry/config.go",
                          "grep -n maxAttempts internal/retry/policy_test.go"])
        self.assertEqual(evidence["answers"], ["Four attempts, and thirty seconds of backoff between them."])
        self.assertTrue(evidence["records_no_cwd"],
                        "the fixture is a chat session: it must not record a working directory")

    def test_an_empty_session_answers_no_evidence(self) -> None:
        # The reading has to have a subject: a document with no requests yields nothing, and the case above
        # is only meaningful while a real document yields something.
        evidence = NATIVE_CHECK.fixture_evidence({"version": 3, "sessionId": "x", "requests": []})
        self.assertEqual(evidence["prompts"], [])
        self.assertEqual(evidence["call_ids"], [])
        self.assertEqual(evidence["answers"], [])

    def test_a_plain_answer_is_all_of_its_text_parts(self) -> None:
        # The carried reader joins a response's plain text parts and trims the result, so the expectation
        # must be the whole answer: taking the last part alone would assert a fragment.
        document = {"requests": [{"message": {"text": "and then?"}, "response": [
            {"kind": "", "value": "Four attempts, "},
            {"kind": "textEditGroup"},
            {"kind": None, "value": "and thirty seconds between them."},
        ]}]}
        evidence = NATIVE_CHECK.fixture_evidence(document)
        self.assertEqual(evidence["answers"], ["Four attempts, and thirty seconds between them."])

    def test_a_response_with_blank_text_parts_answers_nothing(self) -> None:
        document = {"requests": [{"message": {"text": "and then?"}, "response": [
            {"kind": "", "value": " "},
        ]}]}
        self.assertEqual(NATIVE_CHECK.fixture_evidence(document)["answers"], [])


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
