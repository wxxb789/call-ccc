package main

import (
	"strconv"
	"strings"
)

const (
	copilotSessionID = "0cb916db-26aa-40f2-86b5-1ba81b225fd2"
	copilotProject   = "/home/user/code/example-api"

	copilotPolicyCall   = "call_retry_policy"
	copilotBackoffCall  = "call_backoff_cap"
	copilotMissingCall  = "call_missing_file"
	copilotPolicyPath   = "/home/user/code/example-api/internal/retry/policy.go"
	copilotConfigPath   = "/home/user/code/example-api/internal/retry/config.go"
	copilotMissingPath  = "/home/user/code/example-api/internal/retry/absent.go"
	copilotModel        = "gpt-6.2-sol"
	copilotFirstInstant = "2026-05-05T10:00:00.000Z"
)

// copilotSession is one sanitized native Copilot CLI event log: three prompts, each answered by a tool
// call and its recorded completion (one completed, one completed, one errored), and the assistant's own
// text. The records are the shapes 1.0.125 writes, written through the same canonical encoder as every
// other fixture line; each record names the one before it, as the harness's own chain does.
func copilotSession() string {
	records := []map[string]any{
		copilotRecord("session.start", copilotFirstInstant, map[string]any{
			"sessionId": copilotSessionID, "version": 1, "producer": "copilot-agent",
			"copilotVersion": "1.0.125", "startTime": copilotFirstInstant,
			"context":         map[string]any{"cwd": copilotProject, "branch": "main"},
			"remoteSteerable": false, "alreadyInUse": false,
		}),
		copilotRecord("user.message", copilotInstant(1), map[string]any{
			"content": "Check the retry policy and tell me the attempt limit.",
		}),
		copilotAssistantCall(2, copilotPolicyCall, "view", copilotPolicyPath),
		copilotToolStart(3, copilotPolicyCall, "view", copilotPolicyPath),
		copilotToolDone(5, copilotPolicyCall, true, "package retry\n\nconst MaxAttempts = 4\n"),
		copilotAssistantText(6, "The attempt limit is four."),
		copilotRecord("user.message", copilotInstant(7), map[string]any{
			"content": "Which file holds the backoff cap?",
		}),
		copilotAssistantCall(8, copilotBackoffCall, "view", copilotConfigPath),
		copilotToolStart(9, copilotBackoffCall, "view", copilotConfigPath),
		copilotToolDone(11, copilotBackoffCall, true, "maxBackoffSeconds = 30"),
		copilotAssistantText(12, "The cap is `maxBackoffSeconds = 30` in internal/retry/config.go."),
		copilotRecord("user.message", copilotInstant(13), map[string]any{
			"content": "Does the absent.go file exist?",
		}),
		copilotAssistantCall(14, copilotMissingCall, "view", copilotMissingPath),
		copilotToolStart(15, copilotMissingCall, "view", copilotMissingPath),
		copilotToolDone(17, copilotMissingCall, false, "Error: no such file or directory"),
		copilotAssistantText(18, "That file does not exist."),
		copilotRecord("session.shutdown", copilotInstant(19), map[string]any{
			"shutdownType": "routine", "sessionStartTime": 1777975200000,
			"totalPremiumRequests": 0, "totalNanoAiu": 0, "totalApiDurationMs": 0,
			"codeChanges": map[string]any{
				"linesAdded": 0, "linesRemoved": 0, "filesModified": []any{},
			},
			"modelMetrics": map[string]any{},
		}),
	}
	for index := range records {
		if index == 0 {
			records[index]["parentId"] = nil
			continue
		}
		records[index]["parentId"] = records[index-1]["id"]
	}
	var builder strings.Builder
	for _, record := range records {
		builder.WriteString(string(mustMarshal(record)))
		builder.WriteString("\n")
	}
	return builder.String()
}

func copilotWorkspace() string {
	return "id: " + copilotSessionID + "\n" +
		"cwd: " + strconv.Quote(copilotProject) + "\n" +
		"client_name: copilot-cli\n" +
		"last_client_name: copilot-cli\n" +
		"name: Retry policy fixture\n" +
		"user_named: false\n" +
		"summary_count: 0\n" +
		"fork_count: 0\n" +
		"created_at: " + copilotFirstInstant + "\n" +
		"updated_at: " + copilotInstant(19) + "\n"
}

func copilotRecord(kind, timestamp string, data map[string]any) map[string]any {
	return map[string]any{
		"type": kind, "data": data, "id": copilotID(kind, timestamp), "timestamp": timestamp,
	}
}

func copilotAssistantCall(seconds int, callID, name, path string) map[string]any {
	return copilotRecord("assistant.message", copilotInstant(seconds), map[string]any{
		"messageId": copilotID("message", copilotInstant(seconds)),
		"model":     copilotModel, "providerId": "copilot", "content": "",
		"toolRequests": []any{map[string]any{
			"toolCallId": callID, "name": name, "type": "function",
			"arguments": map[string]any{"path": path},
		}},
	})
}

func copilotAssistantText(seconds int, text string) map[string]any {
	return copilotRecord("assistant.message", copilotInstant(seconds), map[string]any{
		"messageId": copilotID("message", copilotInstant(seconds)),
		"model":     copilotModel, "providerId": "copilot", "content": text,
		"toolRequests": []any{},
	})
}

func copilotToolStart(seconds int, callID, name, path string) map[string]any {
	return copilotRecord("tool.execution_start", copilotInstant(seconds), map[string]any{
		"toolCallId": callID, "toolName": name,
		"arguments": map[string]any{"path": path},
	})
}

func copilotToolDone(seconds int, callID string, success bool, content string) map[string]any {
	return copilotRecord("tool.execution_complete", copilotInstant(seconds), map[string]any{
		"toolCallId": callID, "success": success,
		"result": map[string]any{"content": content},
	})
}

func copilotInstant(second int) string {
	return "2026-05-05T10:00:" + twoDigits(second) + ".000Z"
}

func twoDigits(value int) string {
	if value < 10 {
		return "0" + strconv.Itoa(value)
	}
	return strconv.Itoa(value)
}

// copilotID is a deterministic record identity: the fixtures pin a sanitized shape, so no random UUID
// may enter a committed byte.
func copilotID(kind, timestamp string) string {
	seed := kind + timestamp
	digest := fnvOffset
	for index := range len(seed) {
		digest ^= uint32(seed[index])
		digest *= fnvPrime
	}
	hex := strconv.FormatUint(uint64(digest), 16)
	for len(hex) < 8 {
		hex = "0" + hex
	}
	return hex[:8] + "-0000-4000-8000-" + hex[:8] + hex[:4]
}

const (
	fnvOffset uint32 = 2166136261
	fnvPrime  uint32 = 16777619
)
