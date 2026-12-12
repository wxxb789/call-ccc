#!/usr/bin/env python3
"""Regression tests for the pure comparison in ``.harness/copilot-native-check.py`` (goal 0015).

The native check itself needs the Copilot CLI and Codex binaries, so the gate never runs it. These cases
pin the parts that decide its verdict: what the writer's own event log says the harness must replay, what
an ACP replay answered, and how the two differ.
"""

from __future__ import annotations

import importlib.util
import json
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
SCRIPTS = ROOT / ".harness"


def load_native_check():
    spec = importlib.util.spec_from_file_location(
        "shipped_copilot_native_check", SCRIPTS / "copilot-native-check.py")
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


NATIVE_CHECK = load_native_check()

EVENTS = "\n".join(json.dumps(value) for value in [
    {"type": "user.message", "data": {"content": "Read the policy."}},
    {"type": "assistant.message", "data": {"content": "", "toolRequests": [
        {"toolCallId": "call_1", "name": "view", "arguments": {"path": "policy.go"}}]}},
    {"type": "tool.execution_start", "data": {"toolCallId": "call_1", "toolName": "view"}},
    {"type": "tool.execution_complete", "data": {"toolCallId": "call_1", "success": True,
                                                 "result": {"content": "MaxAttempts = 4"}}},
    {"type": "assistant.message", "data": {"content": "The limit is four.", "toolRequests": []}},
]) + "\n"


def updates(overrides: dict | None = None) -> list[dict]:
    replay = [
        {"sessionUpdate": "user_message_chunk", "content": {"type": "text", "text": "Read the policy."}},
        {"sessionUpdate": "tool_call", "toolCallId": "call_1"},
        {"sessionUpdate": "tool_call_update", "toolCallId": "call_1", "status": "completed",
         "rawOutput": {"content": "MaxAttempts = 4"}},
        {"sessionUpdate": "agent_message_chunk",
         "content": {"type": "text", "text": "The limit is four."}},
    ]
    for index, value in (overrides or {}).items():
        replay[int(index)] = value
    return replay


class ExpectationsCheck(unittest.TestCase):
    def test_the_log_supplies_its_own_expectations(self) -> None:
        expected = NATIVE_CHECK.written_expectations(EVENTS)
        self.assertEqual(expected["users"], ["Read the policy."])
        self.assertEqual(expected["assistants"], ["The limit is four."])
        self.assertEqual(expected["calls"], {"call_1": "view"})
        self.assertEqual(expected["completions"],
                         {"call_1": {"success": True, "content": "MaxAttempts = 4"}})

    def test_a_matching_replay_has_no_problems(self) -> None:
        self.assertEqual(
            NATIVE_CHECK.replay_problems(NATIVE_CHECK.written_expectations(EVENTS),
                                         NATIVE_CHECK.replayed_items(updates())),
            [])

    def test_a_missing_call_is_named(self) -> None:
        replay = NATIVE_CHECK.replayed_items(
            [value for value in updates() if value.get("sessionUpdate") != "tool_call"])
        problems = NATIVE_CHECK.replay_problems(NATIVE_CHECK.written_expectations(EVENTS), replay)
        self.assertTrue(any("no tool_call" in problem for problem in problems), problems)

    def test_a_misstated_outcome_is_named(self) -> None:
        replay = NATIVE_CHECK.replayed_items(updates(
            {"2": {"sessionUpdate": "tool_call_update", "toolCallId": "call_1",
                   "status": "failed"}}))
        problems = NATIVE_CHECK.replay_problems(NATIVE_CHECK.written_expectations(EVENTS), replay)
        self.assertTrue(any("'failed'" in problem for problem in problems), problems)

    def test_a_misstated_output_is_named(self) -> None:
        replay = NATIVE_CHECK.replayed_items(updates(
            {"2": {"sessionUpdate": "tool_call_update", "toolCallId": "call_1",
                   "status": "completed", "rawOutput": {"content": "five"}}}))
        problems = NATIVE_CHECK.replay_problems(NATIVE_CHECK.written_expectations(EVENTS), replay)
        self.assertTrue(any("wrote output" in problem for problem in problems), problems)

    def test_missing_dialogue_is_named(self) -> None:
        replay = NATIVE_CHECK.replayed_items(
            [value for value in updates() if value.get("sessionUpdate") != "user_message_chunk"])
        problems = NATIVE_CHECK.replay_problems(NATIVE_CHECK.written_expectations(EVENTS), replay)
        self.assertTrue(any(problem.startswith("users:") for problem in problems), problems)

    def test_a_failed_call_is_replayed_as_failed(self) -> None:
        events = EVENTS.replace('"success": true', '"success": false')
        expected = NATIVE_CHECK.written_expectations(events)
        replay = NATIVE_CHECK.replayed_items(updates(
            {"2": {"sessionUpdate": "tool_call_update", "toolCallId": "call_1",
                   "status": "failed", "rawOutput": {"content": "MaxAttempts = 4"}}}))
        self.assertEqual(NATIVE_CHECK.replay_problems(expected, replay), [])

    def test_a_status_only_failed_replay_counts_the_omitted_output(self) -> None:
        events = EVENTS.replace('"success": true', '"success": false')
        expected = NATIVE_CHECK.written_expectations(events)
        replay = NATIVE_CHECK.replayed_items(updates(
            {"2": {"sessionUpdate": "tool_call_update", "toolCallId": "call_1",
                   "status": "failed"}}))
        self.assertEqual(NATIVE_CHECK.replay_problems(expected, replay), [])
        self.assertEqual(replay["failed_outputs_omitted"], 1)

    def test_a_failed_calls_output_is_compared_like_a_successful_one(self) -> None:
        events = EVENTS.replace('"success": true', '"success": false')
        expected = NATIVE_CHECK.written_expectations(events)
        replay = NATIVE_CHECK.replayed_items(updates(
            {"2": {"sessionUpdate": "tool_call_update", "toolCallId": "call_1",
                   "status": "failed", "rawOutput": {"content": "a different failure"}}}))
        problems = NATIVE_CHECK.replay_problems(expected, replay)
        self.assertTrue(any("wrote output" in problem for problem in problems), problems)


class CredentialCheck(unittest.TestCase):
    def test_every_known_credential_name_is_denied_case_insensitively(self) -> None:
        environment = {
            "PATH": "/usr/bin",
            "GH_TOKEN": "x", "github_token": "x", "GitHub_Enterprise_Token": "x",
            "OPENAI_API_KEY": "x", "anthropic_auth_token": "x",
            "GOOGLE_APPLICATION_CREDENTIALS": "x", "AWS_SECRET_ACCESS_KEY": "x",
        }
        scrubbed = NATIVE_CHECK.scrubbed_environment(environment)
        self.assertEqual(scrubbed, {"PATH": "/usr/bin"})

    def test_the_deny_list_names_every_credential_go_denies(self) -> None:
        for name in ("GH_TOKEN", "GITHUB_TOKEN", "COPILOT_GITHUB_TOKEN", "COPILOT_ALLOW_ALL",
                     "OPENAI_API_KEY", "OPENAI_BASE_URL", "ANTHROPIC_API_KEY",
                     "ANTHROPIC_BASE_URL", "AZURE_OPENAI_API_KEY", "GOOGLE_API_KEY",
                     "GEMINI_API_KEY", "COPILOT_PROVIDERS_CONFIG"):
            self.assertIn(name, NATIVE_CHECK.CREDENTIAL_ENV_DENIED)


class WorkspaceCheck(unittest.TestCase):
    def test_a_quoted_directory_is_read_back(self) -> None:
        text = 'id: s\ncwd: "C:/work dir #1"\nclient_name: ccc\n'
        self.assertEqual(NATIVE_CHECK.workspace_cwd(text), "C:/work dir #1")

    def test_an_unquoted_directory_is_read_back(self) -> None:
        self.assertEqual(NATIVE_CHECK.workspace_cwd("cwd: /home/user/project\n"),
                         "/home/user/project")

    def test_a_missing_directory_is_empty(self) -> None:
        self.assertEqual(NATIVE_CHECK.workspace_cwd("id: s\n"), "")

    def test_the_printed_turn_command_names_the_session_and_prompt(self) -> None:
        words = NATIVE_CHECK.copilot_invocation("copilot", "session-id", "ask")
        self.assertEqual(words[:5], ["copilot", "--resume", "session-id", "-p", "ask"])
        self.assertIn("--output-format", words)
        self.assertIn("json", words)


if __name__ == "__main__":
    unittest.main()
