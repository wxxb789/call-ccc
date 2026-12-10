package main

import (
	"path"
	"strings"

	"go.kenn.io/agentsview/internal/testjsonl"
)

const (
	claudeSessionID = "9f2c1d47-9c3a-4f8f-9a4a-7b1e5c2d6f10"
	claudeProject   = "-home-user-code-example-api"
	claudeVersion   = "1.0.30"

	claudeToolingSessionID = "b6d93f07-2f5c-4a11-8e0d-3c7a91d4b2ef"
	claudeToolingProject   = "-home-user-code-tooling"
	claudeToolingCwd       = "/home/user/code/tooling"

	claudeCompactionSessionID = "d7c3a5f1-8e24-4b69-a0d5-6f1c2b3e4a58"
	claudeCompactionProject   = "-home-user-code-compaction"
	claudeCompactionCwd       = "/home/user/code/compaction"

	claudeRedactionSessionID = "1e5a7c90-2b4d-4f61-8a3e-7c9d0b1f2a46"
	claudeRedactionProject   = "-home-user-code-redaction"
	claudeRedactionCwd       = "/home/user/code/redaction"
	claudeRedactionCallID    = "toolu_01Redaction0000000000000001"
	claudeRedactionMarker    = "CCC-CUSTOM-7f3a9c"

	claudeReasoningSessionID = "3d7f2a91-5c4e-4b16-9f82-6a1d0e4c7b53"
	claudeReasoningProject   = "-home-user-code-reasoning"
	claudeReasoningCwd       = "/home/user/code/reasoning"

	claudeGrowthUserUUID      = "bbbbbbbb-0000-4000-8000-000000000011"
	claudeGrowthAssistantUUID = "bbbbbbbb-0000-4000-8000-000000000012"

	truncatedLine    = `{"type":"assistant","timestamp":"2026-05-04T09:18:00.000Z","message":{"content":[{"type":"text","text":"Reading the ret`
	claudeGrowthTail = `{"type":"assistant","timestamp":"2026-05-04T09:20:04.000Z","message":{"content":[{"type":"text","text":"The retry budget is 120 sec`

	codexSessionID      = "0c8e5f21-3d6a-4b7c-9f10-2ab4cd6ef812"
	codexRollout        = "rollout-2026-05-04T09-15-00-" + codexSessionID
	codexCwd            = "/home/user/code/example-api"
	codexPatchSessionID = "5b2d7c14-6e8a-4f31-b0c5-9d7e21a4c8fe"
	codexPatchRollout   = "rollout-2026-05-06T10-30-00-" + codexPatchSessionID
	codexPatchCwd       = "/home/user/code/patchwork"
	codexPatchCallID    = "call_02Example000000000000000000"
	codexPatchBody      = "*** Begin Patch\n" +
		"*** Update File: internal/retry/config.go\n" +
		"*** Update File: internal/retry/policy.go\n" +
		"*** End Patch"

	codexCompactionSessionID = "7e4d0a92-3c58-4f17-9b64-1d2ea8c05b3f"
	codexCompactionRollout   = "rollout-2026-05-08T08-45-00-" + codexCompactionSessionID
	codexCompactionCwd       = "/home/user/code/compaction"
	codexCompactionCallID    = "call_03Compaction00000000000000"

	codexGrowthTail = `{"payload":{"content":[{"text":"Which file holds the retry budget?","type":"input_text"}],"role":"user"},"timestamp":"2026-05-04T09:16:20.000Z","type":"response_item`

	codexRedactionSessionID = "3f8b1d24-6a9c-4e07-b52d-8c1f70a9e3d6"
	codexRedactionRollout   = "rollout-2026-05-09T09-00-00-" + codexRedactionSessionID
	codexRedactionCwd       = "/home/user/code/redaction"
	codexRedactionCallID    = "call_04Redaction00000000000000"

	codexReasoningSessionID = "8a5c1e34-7b2d-4f90-a6c3-51e8d0b72f46"
	codexReasoningRollout   = "rollout-2026-05-10T09-30-00-" + codexReasoningSessionID
	codexReasoningCwd       = "/home/user/code/reasoning"
)

func claudeCwd() string { return "/home/user/code/example-api" }

func claudeSession() string {
	toolCall := []map[string]any{{
		"type": "tool_use",
		"id":   "toolu_01Example0000000000000000",
		"name": "Read",
		"input": map[string]any{
			// path.Join (not filepath.Join) keeps wire paths POSIX on every host OS.
			"file_path": path.Join(claudeCwd(), "internal/retry/policy.go"),
		},
	}}
	builder := testjsonl.NewSessionBuilder().
		AddRaw(claudeVersionedUser(
			"Summarize the retry policy in internal/retry/policy.go.", "2026-05-04T09:15:00.000Z")).
		AddClaudeAssistantWithUUID(
			"2026-05-04T09:15:04.000Z",
			"I will read the retry policy first.",
			"aaaaaaaa-0000-4000-8000-000000000001",
			"",
		).
		AddRaw(claudeToolUse(toolCall, "2026-05-04T09:15:06.000Z", "")).
		AddRaw(testjsonl.ClaudeToolResultUserJSON(
			"toolu_01Example0000000000000000",
			"package retry\n\nconst MaxAttempts = 4\n",
			"2026-05-04T09:15:06.500Z",
		)).
		AddClaudeAssistantWithUUID(
			"2026-05-04T09:15:09.000Z",
			"Four attempts with exponential backoff, capped at 30s between attempts.",
			"aaaaaaaa-0000-4000-8000-000000000002",
			"aaaaaaaa-0000-4000-8000-000000000001",
		).
		AddClaudeMetaUser(
			"2026-05-04T09:16:00.000Z",
			"Summary: the retry policy caps attempts at four and backs off exponentially.",
			false, true,
		).
		AddClaudeUserWithSessionID(
			"2026-05-04T09:16:30.000Z",
			"Now check where the backoff cap is configured.",
			claudeSessionID,
			claudeCwd(),
		).
		AddClaudeAssistantUsage(
			"2026-05-04T09:16:36.000Z",
			"The cap is configured in internal/retry/config.go as maxBackoffSeconds.",
			testjsonl.ClaudeAssistantUsage{
				MessageID:    "msg_01Example000000000000000001",
				RequestID:    "req_01Example000000000000000001",
				Model:        "claude-sonnet-4-5",
				InputTokens:  4210,
				OutputTokens: 96,
			},
		).
		AddRaw(truncatedLine)
	return builder.String()
}

func claudeToolingSession() string {
	readCall := []map[string]any{{
		"type": "tool_use",
		"id":   "toolu_01Tooling00000000000000001",
		"name": "Read",
		"input": map[string]any{
			"file_path": path.Join(claudeToolingCwd, "internal/retry/policy.go"),
		},
	}}
	bashCall := []map[string]any{{
		"type": "tool_use",
		"id":   "toolu_01Tooling00000000000000002",
		"name": "Bash",
		"input": map[string]any{
			"command":     "grep -rn maxBackoffSeconds internal/retry",
			"description": "find where the backoff cap is configured",
		},
	}}
	jsonCall := []map[string]any{{
		"type": "tool_use",
		"id":   "toolu_01Tooling00000000000000003",
		"name": "Bash",
		"input": map[string]any{
			"command":     "python3 -c 'import json; print(json.dumps(\"maxBackoffSeconds\"))'",
			"description": "confirm the constant's name as JSON",
		},
	}}
	builder := testjsonl.NewSessionBuilder().
		AddRaw(claudeToolingUser(
			"Check the retry policy and tell me the attempt limit.", "2026-05-05T10:00:00.000Z")).
		AddRaw(claudeThinkingAssistant(
			"2026-05-05T10:00:03.000Z",
			"Reading the policy before answering.",
			"I will read the policy file first.",
			"bbbbbbbb-0000-4000-8000-000000000001",
		)).
		AddRaw(claudeToolUse(readCall, "2026-05-05T10:00:05.000Z", "bbbbbbbb-0000-4000-8000-000000000002")).
		AddRaw(testjsonl.ClaudeToolResultUserJSON(
			"toolu_01Tooling00000000000000001",
			"package retry\n\nconst MaxAttempts = 4\n",
			"2026-05-05T10:00:05.500Z",
		)).
		AddRaw(testjsonl.ClaudeAssistantJSON(
			[]map[string]any{{"type": "text", "text": "The attempt limit is four."}},
			"2026-05-05T10:00:07.000Z",
		)).
		AddRaw(claudeToolUse(bashCall, "2026-05-05T10:00:08.000Z", "bbbbbbbb-0000-4000-8000-000000000003")).
		AddRaw(claudeErrorToolResult(
			"toolu_01Tooling00000000000000002",
			"Error: no such file or directory",
			"2026-05-05T10:00:08.500Z",
		)).
		AddRaw(claudeSidechain(
			"2026-05-05T10:00:09.000Z",
			"The backoff cap is a constant in internal/retry/config.go.",
		)).
		AddRaw(claudeReasoningOnlyAssistant(
			"2026-05-05T10:00:09.500Z",
			"Naming it from the constant rather than from memory.",
			"bbbbbbbb-0000-4000-8000-000000000005",
		)).
		AddRaw(claudeSystemRecord("2026-05-05T10:00:10.000Z")).
		AddRaw(claudeToolingUser(
			"Then name the file that holds the cap.", "2026-05-05T10:00:12.000Z")).
		AddRaw(claudeToolUse(jsonCall, "2026-05-05T10:00:12.500Z", "bbbbbbbb-0000-4000-8000-000000000006")).
		AddRaw(claudeSystemReminderToolResult(
			"toolu_01Tooling00000000000000003",
			`"maxBackoffSeconds"`,
			"2026-05-05T10:00:12.750Z",
			"bbbbbbbb-0000-4000-8000-000000000007",
			"bbbbbbbb-0000-4000-8000-000000000006",
		)).
		AddRaw(testjsonl.ClaudeAssistantJSON(
			[]map[string]any{{"type": "text", "text": "internal/retry/config.go, as maxBackoffSeconds."}},
			"2026-05-05T10:00:13.000Z",
		))
	return builder.String()
}

func claudeGrowthTurn() string {
	builder := testjsonl.NewSessionBuilder().
		AddClaudeUserWithUUID(
			"2026-05-04T09:20:00.000Z",
			growthQuestion,
			claudeGrowthUserUUID,
			"",
			claudeCwd(),
		).
		AddClaudeAssistantWithUUID(
			"2026-05-04T09:20:04.000Z",
			growthAnswer,
			claudeGrowthAssistantUUID,
			claudeGrowthUserUUID,
		)
	return builder.String()
}

func claudeCompactionSession() string {
	readCall := []map[string]any{{
		"type": "tool_use",
		"id":   "toolu_01Compaction00000000000001",
		"name": "Read",
		"input": map[string]any{
			"file_path": path.Join(claudeCompactionCwd, "internal/retry/policy.go"),
			"limit":     400,
			"offset":    0,
			"notes": strings.Repeat(
				"read the policy and the budget before answering. ", 6),
		},
	}}
	builder := testjsonl.NewSessionBuilder().
		AddClaudeUserWithSessionID(
			"2026-05-07T10:00:00.000Z",
			"Summarize the retry policy for the 重试预算 🚀, then read internal/retry/policy.go.",
			claudeCompactionSessionID,
			claudeCompactionCwd,
		).
		AddClaudeAssistantWithUUID(
			"2026-05-07T10:00:03.000Z",
			"I will read the policy and the budget first.",
			"cccccccc-0000-4000-8000-000000000001",
			"",
		).
		AddRaw(claudeToolUse(readCall, "2026-05-07T10:00:05.000Z", "cccccccc-0000-4000-8000-000000000002")).
		AddRaw(claudeCompactionToolResult(
			"toolu_01Compaction00000000000001",
			claudeCompactionOutput(),
			"2026-05-07T10:00:05.500Z",
			"cccccccc-0000-4000-8000-000000000003",
			"cccccccc-0000-4000-8000-000000000002",
		)).
		AddClaudeAssistantWithUUID(
			"2026-05-07T10:00:09.000Z",
			claudeCompactionAnswer(),
			"cccccccc-0000-4000-8000-000000000004",
			"cccccccc-0000-4000-8000-000000000003",
		).
		AddClaudeMetaUser(
			"2026-05-07T10:05:00.000Z",
			"Summary: the retry policy allows four attempts and holds a 120-second budget per session.",
			false,
			true,
		).
		AddClaudeUserWithSessionID(
			"2026-05-07T10:06:00.000Z",
			"Now name the file that holds the attempt limit.",
			claudeCompactionSessionID,
			claudeCompactionCwd,
		).
		AddClaudeAssistantWithUUID(
			"2026-05-07T10:06:04.000Z",
			"internal/retry/policy.go.",
			"cccccccc-0000-4000-8000-000000000006",
			"",
		)
	return builder.String()
}

func claudeCompactionToolResult(toolUseID, content, timestamp, uuid, parentUUID string) string {
	return marshal(map[string]any{
		"type":       "user",
		"timestamp":  timestamp,
		"uuid":       uuid,
		"parentUuid": parentUUID,
		"message": map[string]any{
			"content": []map[string]any{{
				"type":        "tool_result",
				"tool_use_id": toolUseID,
				"content":     content,
				"is_error":    true,
			}},
		},
	})
}

func claudeRedactionSession() string {
	toolCall := []map[string]any{{
		"type": "tool_use",
		"id":   claudeRedactionCallID,
		"name": "Read",
		"input": map[string]any{
			"file_path": path.Join(claudeRedactionCwd, ".env"),
			"notes": "api_key = \"abcabcabcabcabcabc\" and " +
				"https://fixture-user:hunter2hunter2@example.invalid/api",
		},
	}}
	builder := testjsonl.NewSessionBuilder().
		AddClaudeUserWithSessionID(
			"2026-05-09T09:00:00.000Z",
			"Check the redaction fixture: password = \"abcabcabcabcabcabc\" and the contact "+
				"redaction.fixture@example.invalid; 重试预算 🚀 stays beside them.",
			claudeRedactionSessionID,
			claudeRedactionCwd,
		).
		AddClaudeAssistantWithUUID(
			"2026-05-09T09:00:04.000Z",
			"The fixture also records card 4111 1111 1111 1111 and phone +1 202 555 0147 for the "+
				"redaction test.",
			"dddddddd-0000-4000-8000-000000000001",
			"",
		).
		AddRaw(claudeToolUse(toolCall, "2026-05-09T09:00:06.000Z", "dddddddd-0000-4000-8000-000000000002")).
		AddRaw(claudeRedactionToolResult(
			claudeRedactionCallID,
			`{"status":"ok","contact":"redaction.fixture@example.invalid","marker":"`+
				claudeRedactionMarker+`"}`,
			"2026-05-09T09:00:06.500Z",
			"dddddddd-0000-4000-8000-000000000003",
			"dddddddd-0000-4000-8000-000000000002",
		)).
		AddClaudeAssistantWithUUID(
			"2026-05-09T09:00:09.000Z",
			"The fixture values were recorded; cleanup is complete.",
			"dddddddd-0000-4000-8000-000000000004",
			"dddddddd-0000-4000-8000-000000000003",
		)
	return builder.String()
}

func claudeRedactionToolResult(toolUseID, content, timestamp, uuid, parentUUID string) string {
	return marshal(map[string]any{
		"type":       "user",
		"timestamp":  timestamp,
		"uuid":       uuid,
		"parentUuid": parentUUID,
		"message": map[string]any{
			"content": []map[string]any{{
				"type":        "tool_result",
				"tool_use_id": toolUseID,
				"content":     content,
				"is_error":    true,
			}},
		},
	})
}

func claudeReasoningSession() string {
	longTrace := strings.Repeat("重试预算🚀", 120)
	builder := testjsonl.NewSessionBuilder().
		AddClaudeUserWithSessionID(
			"2026-05-10T09:00:00.000Z",
			"Check the persisted reasoning fixture for the 重试预算 🚀 case.",
			claudeReasoningSessionID,
			claudeReasoningCwd,
		).
		AddRaw(claudeThinkingAssistant(
			"2026-05-10T09:00:04.000Z",
			"Reading the fixture's own bytes before answering; 推理痕迹 🚀 stays in view. "+
				`api_key = "abcabcabcabcabcabc"`,
			"I will read the persisted trace first.",
			"eeeeeeee-0000-4000-8000-000000000001",
		)).
		AddRaw(claudeReasoningOnlyAssistant(
			"2026-05-10T09:00:06.000Z",
			"The trace exists only as persisted reasoning text. 推理痕迹 🌟",
			"eeeeeeee-0000-4000-8000-000000000002",
		)).
		AddRaw(claudeUserWithThinking(
			"2026-05-10T09:00:08.000Z",
			`A user row's trace is not assistant reasoning: password = "abcabcabcabcabcabc".`,
			"Here is the recorded output.",
			"eeeeeeee-0000-4000-8000-000000000003",
			"eeeeeeee-0000-4000-8000-000000000002",
		)).
		AddRaw(claudeThinkingAssistant(
			"2026-05-10T09:00:10.000Z",
			longTrace,
			"The fixture is complete.",
			"eeeeeeee-0000-4000-8000-000000000004",
		))
	return builder.String()
}

func claudeUserWithThinking(timestamp, thinking, text, uuid, parentUUID string) string {
	return marshal(map[string]any{
		"type":       "user",
		"timestamp":  timestamp,
		"uuid":       uuid,
		"parentUuid": parentUUID,
		"message": map[string]any{
			"content": []map[string]any{
				{"type": "thinking", "thinking": thinking, "signature": "sig-user-trace"},
				{"type": "text", "text": text},
			},
		},
	})
}

func claudeCompactionOutput() string {
	lines := []string{
		"package retry",
		"",
		"const MaxAttempts = 4",
		"const MaxBackoffSeconds = 30",
		"",
	}
	for index := 0; index < 20; index++ {
		lines = append(lines, "// 第 N 次尝试：指数退避，上限 30 秒。   ")
	}
	for index := 0; index < 4; index++ {
		lines = append(lines, "attempt limit reached; backing off exponentially   ")
	}
	lines = append(lines,
		"",
		"// 🚀 retry budget: 120 seconds per session",
		"const SessionBudgetSeconds = 120",
		"",
	)
	return strings.Join(lines, "\n")
}

func claudeCompactionAnswer() string {
	return "The retry policy allows four attempts. 每次会话的重试预算为 120 秒，退避间隔上限 30 秒。   \n\n\n\n" +
		"Read internal/retry/policy.go for the attempt limit and internal/retry/budget.go for the " +
		"per-session budget; exponential backoff starts at one second and doubles each attempt. 🚀"
}

func claudeToolingUser(text, timestamp string) string {
	return marshal(map[string]any{
		"type":      "user",
		"timestamp": timestamp,
		"version":   claudeVersion,
		"sessionId": claudeToolingSessionID,
		"cwd":       claudeToolingCwd,
		"message":   map[string]any{"content": text},
	})
}

func claudeThinkingAssistant(timestamp, thinking, text, uuid string) string {
	return marshal(map[string]any{
		"type":      "assistant",
		"timestamp": timestamp,
		"uuid":      uuid,
		"message": map[string]any{
			"model": "claude-sonnet-4-5",
			"content": []map[string]any{
				{"type": "thinking", "thinking": thinking, "signature": "sig-tooling"},
				{"type": "text", "text": text},
			},
		},
	})
}

func claudeReasoningOnlyAssistant(timestamp, thinking, uuid string) string {
	return marshal(map[string]any{
		"type":      "assistant",
		"timestamp": timestamp,
		"uuid":      uuid,
		"message": map[string]any{
			"model": "claude-sonnet-4-5",
			"content": []map[string]any{
				{"type": "thinking", "thinking": thinking, "signature": "sig-reasoning-only"},
			},
		},
	})
}

func claudeErrorToolResult(toolUseID, resultContent, timestamp string) string {
	return marshal(map[string]any{
		"type":      "user",
		"timestamp": timestamp,
		"message": map[string]any{
			"content": []map[string]any{{
				"type":        "tool_result",
				"tool_use_id": toolUseID,
				"content":     resultContent,
				"is_error":    true,
			}},
		},
	})
}

func claudeSystemReminderToolResult(toolUseID, resultContent, timestamp, uuid, parentUUID string) string {
	return marshal(map[string]any{
		"type":       "user",
		"timestamp":  timestamp,
		"uuid":       uuid,
		"parentUuid": parentUUID,
		"message": map[string]any{
			"content": []map[string]any{
				{"type": "text", "text": "<system-reminder>the workspace state was restored</system-reminder>"},
				{"type": "tool_result", "tool_use_id": toolUseID, "content": resultContent, "is_error": false},
			},
		},
	})
}

func claudeSidechain(timestamp, text string) string {
	return marshal(map[string]any{
		"type":        "assistant",
		"timestamp":   timestamp,
		"isSidechain": true,
		"uuid":        "bbbbbbbb-0000-4000-8000-000000000004",
		"message": map[string]any{
			"model":   "claude-sonnet-4-5",
			"content": []map[string]any{{"type": "text", "text": text}},
		},
	})
}

func claudeSystemRecord(timestamp string) string {
	return marshal(map[string]any{
		"type":      "system",
		"subtype":   "hook_result",
		"timestamp": timestamp,
		"content":   "Hook completed.",
	})
}

func claudeToolUse(content any, timestamp, uuid string) string {
	line := map[string]any{
		"type":      "assistant",
		"timestamp": timestamp,
		"version":   claudeVersion,
		"message": map[string]any{
			"content": content,
			"model":   "claude-sonnet-4-5",
		},
	}
	if uuid != "" {
		line["uuid"] = uuid
	}
	return marshal(line)
}

func claudeVersionedUser(text, timestamp string) string {
	return marshal(map[string]any{
		"type":      "user",
		"timestamp": timestamp,
		"version":   claudeVersion,
		"sessionId": claudeSessionID,
		"cwd":       claudeCwd(),
		"message":   map[string]any{"content": text},
	})
}

func codexSession() string {
	return testjsonl.JoinJSONL(
		testjsonl.CodexSessionMetaJSON(codexSessionID, codexCwd, "codex_cli_rs", "2026-05-04T09:15:00.000Z"),
		testjsonl.CodexTurnContextJSON("gpt-5.2-codex", "2026-05-04T09:15:01.000Z"),
		testjsonl.CodexMsgJSON("user", "Where is the retry cap configured?", "2026-05-04T09:15:02.000Z"),
		testjsonl.CodexFunctionCallWithCallIDJSON(
			"shell",
			"call_01Example000000000000000000",
			map[string]any{"command": "grep -rn maxBackoffSeconds internal/retry"},
			"2026-05-04T09:15:05.000Z",
		),
		testjsonl.CodexFunctionCallOutputJSON(
			"call_01Example000000000000000000",
			"internal/retry/config.go:41: maxBackoffSeconds = 30",
			"2026-05-04T09:15:06.000Z",
		),
		testjsonl.CodexMsgJSON("assistant", "It is set in internal/retry/config.go.", "2026-05-04T09:15:07.000Z"),
		testjsonl.CodexTokenCountJSON("2026-05-04T09:15:08.000Z", 3820, 74, 1024),
		codexCompacted(),
		testjsonl.CodexMsgJSON("user", "And the attempt limit?", "2026-05-04T09:16:10.000Z"),
		testjsonl.CodexMsgJSON("assistant", "Four attempts, in internal/retry/policy.go.", "2026-05-04T09:16:12.000Z"),
	)
}

func codexPatchSession() string {
	return testjsonl.JoinJSONL(
		testjsonl.CodexSessionMetaJSON(codexPatchSessionID, codexPatchCwd, "codex_cli_rs", "2026-05-06T10:30:00.000Z"),
		testjsonl.CodexTurnContextJSON("gpt-5.2-codex", "2026-05-06T10:30:01.000Z"),
		testjsonl.CodexMsgJSON("user", "Raise the retry cap and the attempt limit in one patch.", "2026-05-06T10:30:02.000Z"),
		testjsonl.CodexFunctionCallWithCallIDJSON(
			"apply_patch",
			codexPatchCallID,
			map[string]any{"patch": codexPatchBody},
			"2026-05-06T10:30:05.000Z",
		),
		testjsonl.CodexFunctionCallOutputJSON(
			codexPatchCallID,
			"Success. Updated the following files:\nM internal/retry/config.go\nM internal/retry/policy.go",
			"2026-05-06T10:30:06.000Z",
		),
		testjsonl.CodexMsgJSON("assistant", "Both caps are patched.", "2026-05-06T10:30:07.000Z"),
	)
}

func codexRedactionSession() string {
	return testjsonl.JoinJSONL(
		testjsonl.CodexSessionMetaJSON(codexRedactionSessionID, codexRedactionCwd, "codex_cli_rs",
			"2026-05-09T09:00:00.000Z"),
		testjsonl.CodexTurnContextJSON("gpt-5.2-codex", "2026-05-09T09:00:01.000Z"),
		testjsonl.CodexMsgJSON("user",
			"Check the redaction fixture: contact redaction.fixture@example.invalid, card "+
				"4111 1111 1111 1111, phone +1 202 555 0147, endpoint "+
				"https://fixture-user:hunter2hunter2@example.invalid/api.",
			"2026-05-09T09:00:02.000Z"),
		testjsonl.CodexFunctionCallWithCallIDJSON(
			"shell", codexRedactionCallID,
			map[string]any{"command": "cat /home/user/code/redaction/.env"},
			"2026-05-09T09:00:05.000Z",
		),
		testjsonl.CodexFunctionCallOutputJSON(
			codexRedactionCallID,
			`{"status":"ok","api_key":"abcabcabcabcabcabc","marker":"`+claudeRedactionMarker+`"}`,
			"2026-05-09T09:00:06.000Z",
		),
		testjsonl.CodexMsgJSON("assistant", "The fixture status is recorded.",
			"2026-05-09T09:00:07.000Z"),
	)
}

func codexReasoningItem(timestamp, thinking string) string {
	return marshal(map[string]any{
		"timestamp": timestamp,
		"type":      "response_item",
		"payload": map[string]any{
			"type": "reasoning",
			"summary": []map[string]any{{
				"type": "summary_text",
				"text": thinking,
			}},
		},
	})
}

func codexReasoningSession() string {
	return testjsonl.JoinJSONL(
		testjsonl.CodexSessionMetaJSON(codexReasoningSessionID, codexReasoningCwd, "codex_cli_rs",
			"2026-05-10T09:30:00.000Z"),
		testjsonl.CodexTurnContextJSON("gpt-5.2-codex", "2026-05-10T09:30:01.000Z"),
		testjsonl.CodexMsgJSON("user", "Check the persisted reasoning fixture for the 重试预算 🚀 case.",
			"2026-05-10T09:30:02.000Z"),
		codexReasoningItem("2026-05-10T09:30:03.000Z",
			"Reading the rollout before answering; 推理痕迹 🚀 stays in view. "+
				`api_key = "abcabcabcabcabcabc"`),
		testjsonl.CodexMsgJSON("assistant", "I will read the persisted trace first.",
			"2026-05-10T09:30:04.000Z"),
		codexReasoningItem("2026-05-10T09:30:05.000Z",
			"The trace exists only as persisted reasoning text. 推理痕迹 🌟"),
		testjsonl.CodexMsgJSON("assistant", "The fixture is complete.", "2026-05-10T09:30:06.000Z"),
	)
}

func codexCompacted() string {
	return marshal(map[string]any{
		"type":      "compacted",
		"timestamp": "2026-05-04T09:16:00.000Z",
		"payload": map[string]any{
			"message": "Compacted: the retry cap question was answered from internal/retry/config.go.",
		},
	})
}

func codexCompactionSession() string {
	return testjsonl.JoinJSONL(
		testjsonl.CodexSessionMetaJSON(codexCompactionSessionID, codexCompactionCwd, "codex_cli_rs",
			"2026-05-08T08:45:00.000Z"),
		testjsonl.CodexTurnContextJSON("gpt-5.2-codex", "2026-05-08T08:45:01.000Z"),
		testjsonl.CodexMsgJSON("user", "Summarize the retry policy for the 重试预算 🚀.",
			"2026-05-08T08:45:02.000Z"),
		testjsonl.CodexFunctionCallWithCallIDJSON(
			"shell",
			codexCompactionCallID,
			map[string]any{"command": codexCompactionCommand()},
			"2026-05-08T08:45:05.000Z",
		),
		testjsonl.CodexFunctionCallOutputJSON(
			codexCompactionCallID,
			claudeCompactionOutput(),
			"2026-05-08T08:45:06.000Z",
		),
		testjsonl.CodexMsgJSON("assistant", claudeCompactionAnswer(), "2026-05-08T08:45:09.000Z"),
		marshal(map[string]any{
			"type":      "compacted",
			"timestamp": "2026-05-08T08:50:00.000Z",
			"payload": map[string]any{
				"message": "Compacted: the retry budget is 120 seconds per session.",
			},
		}),
		testjsonl.CodexMsgJSON("user", "And the attempt limit?", "2026-05-08T08:52:00.000Z"),
		testjsonl.CodexMsgJSON("assistant", "Four attempts, in internal/retry/policy.go.",
			"2026-05-08T08:52:04.000Z"),
	)
}

func codexCompactionCommand() string {
	return "grep -n '重试预算\\|SessionBudgetSeconds\\|MaxAttempts\\|MaxBackoffSeconds' " +
		"internal/retry/policy.go internal/retry/budget.go internal/retry/config.go " +
		strings.Repeat("--include='*.go' ", 8)
}

func codexGrowthTurn() string {
	return testjsonl.JoinJSONL(
		testjsonl.CodexMsgJSON("user", growthQuestion, "2026-05-04T09:16:20.000Z"),
		testjsonl.CodexMsgJSON("assistant", growthAnswer, "2026-05-04T09:16:24.000Z"),
	)
}

// codexGrowthReasoning is the one shape a Codex rollout records that has no dialogue: a reasoning item
// whose readable summary the inherited reader keeps as a thinking row with an explicitly empty dialogue
// projection. It is grown onto the 2026-05-08 rollout, so its instant follows that file's last record.
func codexGrowthReasoning() string {
	return testjsonl.JoinJSONL(marshal(map[string]any{
		"timestamp": "2026-05-08T08:52:08.000Z",
		"type":      "response_item",
		"payload": map[string]any{
			"type": "reasoning",
			"summary": []map[string]any{{
				"type": "summary_text",
				"text": "The budget constant is the one to cite.",
			}},
		},
	}))
}
