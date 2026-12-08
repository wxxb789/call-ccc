package main

import (
	"fmt"
	"strings"

	"go.kenn.io/agentsview/internal/testjsonl"
)

const (
	piSessionID    = "01a1c335-7098-71c2-a91b-b5295c0464f5"
	piSessionCwd   = "/home/user/code/example-api"
	piSessionStamp = "2026-05-04T09:15:00.000Z"

	piHistorySessionID    = "01a1c336-4b02-78d3-9e15-6c7a2f0b8d41"
	piHistorySessionCwd   = "/home/user/code/history"
	piHistorySessionStamp = "2026-05-05T11:00:00.000Z"

	// Shared conversation text recorded in both Pi and OMP history fixtures so family comparisons
	// cannot drift into separate conversations.
	historyTowerQuestion = "How tall is the tower in the plaza?"
	historyTowerAnswer   = "The tower in the plaza is 42 metres tall."
	historySummary       = "The user is working through the plaza measurements and settled on the tower height."
	historyRetryQuestion = "And the retry cap?"
	historyRetryAnswer   = "Thirty seconds, in internal/retry/config.go."
	historyBranchAnswer  = "I should not have answered with only the height."

	piBranchSwitchSessionID = "01a1c337-6d1e-7f84-9b2c-4e5f6a7b8c90"
	piBranchSwitchCwd       = "/home/user/code/archive"
	piBranchSwitchStamp     = "2026-05-07T08:30:00.000Z"

	piGrowthUserID          = "a1b2c3d4"
	piGrowthAssistantID     = "e5f60718"
	piGrowthStamp           = "2026-05-04T09:16:20.000Z"
	piGrowthAssistantStamp  = "2026-05-04T09:16:24.000Z"
	piSessionLastEntryID    = "1d4e7a90"
	piGrowthMillis          = 1794938180000
	piGrowthAssistantMillis = 1794938184000

	piFixtureProvider = "example-proxy"
	piFixtureModel    = "example-model-2"

	ompSessionID    = "01a1c338-9e4f-7c21-8f3d-2b6a05e1d7a4"
	ompSessionCwd   = "/home/user/code/example-api"
	ompSessionStamp = "2026-05-04T09:15:00.000Z"

	ompHistorySessionID    = "01a1c339-1d7a-7b02-9c44-5e8f2a3b6d10"
	ompHistorySessionCwd   = "/home/user/code/history"
	ompHistorySessionStamp = "2026-05-05T11:00:00.000Z"

	ompBranchSessionID    = "01a1c33a-6b2e-7a91-8d17-4c0f93e5b28a"
	ompBranchSessionCwd   = "/home/user/code/archive"
	ompBranchSessionStamp = "2026-05-07T08:30:00.000Z"

	ompGrowthUserID          = "f1e2d3c4"
	ompGrowthAssistantID     = "0a9b8c7d"
	ompGrowthStamp           = "2026-05-04T09:16:20.000Z"
	ompGrowthAssistantStamp  = "2026-05-04T09:16:24.000Z"
	ompGrowthMillis          = 1794938180000
	ompGrowthAssistantMillis = 1794938184000
	ompSessionLastMessageID  = "3f2e1d0c"

	ompFixtureProvider    = "example-proxy"
	ompFixtureModel       = "example-model-2"
	ompFixtureRuntime     = "18.18.7"
	ompTitleSlotLineBytes = 256
)

func piGrowthTurn() string {
	return testjsonl.JoinJSONL(
		marshal(piEntryMap(piGrowthUserID, piSessionLastEntryID, piGrowthStamp, map[string]any{
			"message": piMessageMap("user", growthQuestion, piGrowthMillis),
		})),
		marshal(piEntryMap(piGrowthAssistantID, piGrowthUserID, piGrowthAssistantStamp, map[string]any{
			"message": piAssistantMap(growthAnswer, piGrowthAssistantMillis),
		})),
	)
}

func piSession() string {
	return testjsonl.JoinJSONL(
		marshal(map[string]any{
			"type": "session", "version": 3, "id": piSessionID,
			"timestamp": piSessionStamp, "cwd": piSessionCwd,
		}),
		marshal(map[string]any{
			"type": "model_change", "id": "9e7a5bd5", "parentId": nil,
			"timestamp": "2026-05-04T09:15:00.100Z",
			"provider":  piFixtureProvider, "modelId": piFixtureModel,
		}),
		marshal(map[string]any{
			"type": "thinking_level_change", "id": "74b241b5", "parentId": "9e7a5bd5",
			"timestamp": "2026-05-04T09:15:00.200Z", "thinkingLevel": "low",
		}),
		marshal(piEntryMap("52fd5d0f", "74b241b5", "2026-05-04T09:15:01.000Z", map[string]any{
			"message": piMessageMap("user", "Where is the retry cap configured?", 1794938101000),
		})),
		marshal(piEntryMap("b3c4d5e6", "52fd5d0f", "2026-05-04T09:15:04.000Z", map[string]any{
			"message": piToolCallMap([]map[string]any{{
				"type": "text", "text": "I will look for the retry configuration.",
			}, {
				"type": "toolCall", "id": "call_01Example000000000000000000", "name": "grep",
				"arguments": map[string]any{"pattern": "maxBackoffSeconds"},
			}}, 1794938104000, "toolUse"),
		})),
		marshal(piEntryMap("c7d8e9fa", "b3c4d5e6", "2026-05-04T09:15:06.000Z", map[string]any{
			"message": map[string]any{
				"role":       "toolResult",
				"toolCallId": "call_01Example000000000000000000",
				"toolName":   "grep",
				"content": []map[string]any{{
					"type": "text", "text": "internal/retry/config.go:41: maxBackoffSeconds = 30",
				}},
				"isError":   false,
				"timestamp": 1794938106000,
			},
		})),
		marshal(piEntryMap("2a3b4c5d", "c7d8e9fa", "2026-05-04T09:15:07.000Z", map[string]any{
			"message": piAssistantMap("It is set in internal/retry/config.go.", 1794938107000),
		})),
		marshal(piEntryMap("1d4e7a90", "2a3b4c5d", "2026-05-04T09:15:09.000Z", map[string]any{
			"message": piAssistantMap("The cap is 30 seconds of backoff between attempts.", 1794938109000),
		})),
	)
}

func piHistorySession() string {
	summarizedID := "aa11bb22"
	abandonedID := "cc33dd44"
	summaryID := "ee55ff66"
	keptID := "0011aa22"
	answerID := "3344bb55"
	headers := []string{
		marshal(map[string]any{
			"type": "session", "version": 3, "id": piHistorySessionID,
			"timestamp": piHistorySessionStamp, "cwd": piHistorySessionCwd,
		}),
		marshal(map[string]any{
			"type": "model_change", "id": "7f8e9d0c", "parentId": nil,
			"timestamp": "2026-05-05T11:00:00.100Z",
			"provider":  piFixtureProvider, "modelId": piFixtureModel,
		}),
		marshal(piEntryMap(summarizedID, "7f8e9d0c", "2026-05-05T11:00:01.000Z", map[string]any{
			"message": piMessageMap("user", historyTowerQuestion, 1795026001000),
		})),
		marshal(piEntryMap(abandonedID, summarizedID, "2026-05-05T11:00:04.000Z", map[string]any{
			"message": piAssistantMap(historyTowerAnswer, 1795026004000),
		})),
	}
	entries := []string{
		marshal(map[string]any{
			"type": "compaction", "id": summaryID, "parentId": abandonedID,
			"timestamp":        "2026-05-05T11:01:00.000Z",
			"summary":          historySummary,
			"firstKeptEntryId": summaryID, "tokensBefore": 2048,
		}),
		marshal(piEntryMap(keptID, summaryID, "2026-05-05T11:02:00.000Z", map[string]any{
			"message": piMessageMap("user", historyRetryQuestion, 1795026120000),
		})),
		marshal(piEntryMap(answerID, keptID, "2026-05-05T11:02:03.000Z", map[string]any{
			"message": piAssistantMap(historyRetryAnswer, 1795026123000),
		})),
		marshal(piEntryMap("5566cc77", abandonedID, "2026-05-05T11:03:00.000Z", map[string]any{
			"message": piAssistantMap(historyBranchAnswer, 1795026180000),
		})),
	}
	return testjsonl.JoinJSONL(append(headers, entries...)...)
}

func piBranchSwitchSession() string {
	const (
		modelID     = "8a1b2c3d"
		promptID    = "9b2c3d4e"
		answerID    = "ac3d4e5f"
		continuedID = "bd4e5f60"
		secondID    = "ce5f6071"
		secondAnsID = "df607182"
		summaryID   = "e0718293"
	)
	return testjsonl.JoinJSONL(
		marshal(map[string]any{
			"type": "session", "version": 3, "id": piBranchSwitchSessionID,
			"timestamp": piBranchSwitchStamp, "cwd": piBranchSwitchCwd,
		}),
		marshal(map[string]any{
			"type": "model_change", "id": modelID, "parentId": nil,
			"timestamp": "2026-05-07T08:30:00.100Z",
			"provider":  piFixtureProvider, "modelId": piFixtureModel,
		}),
		marshal(piEntryMap(promptID, modelID, "2026-05-07T08:30:01.000Z", map[string]any{
			"message": piMessageMap("user", "How long does the archive writer wait for its lock?", 1795499401000),
		})),
		marshal(piEntryMap(answerID, promptID, "2026-05-07T08:30:04.000Z", map[string]any{
			"message": piAssistantMap("The archive writer waits up to thirty seconds for its lock.", 1795499404000),
		})),
		marshal(piEntryMap(continuedID, answerID, "2026-05-07T08:30:06.000Z", map[string]any{
			"message": piAssistantMap("It is set in internal/archive/writer.go.", 1795499406000),
		})),
		marshal(piEntryMap(secondID, answerID, "2026-05-07T08:31:10.000Z", map[string]any{
			"message": piMessageMap("user", "And does the reader take the same lock?", 1795499470000),
		})),
		marshal(piEntryMap(secondAnsID, secondID, "2026-05-07T08:31:13.000Z", map[string]any{
			"message": piAssistantMap("The reader takes the same lock, in internal/archive/reader.go.", 1795499473000),
		})),
		marshal(map[string]any{
			"type": "branch_summary", "id": summaryID, "parentId": continuedID,
			"timestamp": "2026-05-07T08:32:00.000Z", "fromId": secondAnsID,
			"summary": "The user asked whether the archive reader takes the same lock as the writer.",
		}),
	)
}

func piToolCallMap(content []map[string]any, timestamp int64, stopReason string) map[string]any {
	message := piAssistantMap("", timestamp)
	message["content"] = content
	message["stopReason"] = stopReason
	return message
}

func piEntryMap(id, parentID, timestamp string, rest map[string]any) map[string]any {
	entry := map[string]any{
		"type":      "message",
		"id":        id,
		"parentId":  parentID,
		"timestamp": timestamp,
	}
	for name, value := range rest {
		entry[name] = value
	}
	return entry
}

func piMessageMap(role string, content any, timestamp int64) map[string]any {
	return map[string]any{"role": role, "content": content, "timestamp": timestamp}
}

// Pi's loader reads message.usage.input on every assistant message and fails when usage is absent.
func piAssistantMap(text string, timestamp int64) map[string]any {
	return map[string]any{
		"role":       "assistant",
		"content":    []map[string]any{{"type": "text", "text": text}},
		"api":        "openai-completions",
		"provider":   piFixtureProvider,
		"model":      piFixtureModel,
		"stopReason": "stop",
		"timestamp":  timestamp,
		"usage": map[string]any{
			"input":       412,
			"output":      38,
			"cacheRead":   0,
			"cacheWrite":  0,
			"reasoning":   0,
			"totalTokens": 450,
			"cost": map[string]any{
				"input": 0.0000412, "output": 0.0000038, "cacheRead": 0.0,
				"cacheWrite": 0.0, "total": 0.000045, "totalFromProvider": false,
			},
		},
	}
}

func ompTitleSlot(updatedAt string) string {
	withoutPad := fmt.Sprintf(`{"type":"title","v":1,"title":"","updatedAt":%q,"pad":""}`, updatedAt)
	return fmt.Sprintf(`{"type":"title","v":1,"title":"","updatedAt":%q,"pad":%q}`,
		updatedAt, strings.Repeat(" ", ompTitleSlotLineBytes-1-len(withoutPad)))
}

func ompEntryMap(id, parentID, timestamp string, rest map[string]any) map[string]any {
	entry := map[string]any{
		"type":      "message",
		"id":        id,
		"parentId":  parentID,
		"timestamp": timestamp,
		"runtime":   map[string]any{"version": ompFixtureRuntime},
	}
	for name, value := range rest {
		entry[name] = value
	}
	return entry
}

func ompCustomRecord(id, parentID, timestamp, customType string, data map[string]any) map[string]any {
	return map[string]any{
		"type":       "custom",
		"customType": customType,
		"data":       data,
		"id":         id,
		"parentId":   parentID,
		"timestamp":  timestamp,
		"runtime":    map[string]any{"version": ompFixtureRuntime},
	}
}

func ompAssistantMessage(content []map[string]any, timestamp int64, stopReason string) map[string]any {
	return map[string]any{
		"role":       "assistant",
		"api":        "openai-completions",
		"provider":   ompFixtureProvider,
		"model":      ompFixtureModel,
		"content":    content,
		"stopReason": stopReason,
		"timestamp":  timestamp,
		"usage": map[string]any{
			"input":       412,
			"output":      38,
			"cacheRead":   0,
			"cacheWrite":  0,
			"reasoning":   0,
			"totalTokens": 450,
			"cost": map[string]any{
				"input": 0.0000412, "output": 0.0000038, "cacheRead": 0.0,
				"cacheWrite": 0.0, "total": 0.000045, "totalFromProvider": false,
			},
		},
	}
}

func ompToolCallBlock(id, name string, arguments map[string]any, streamIndex int) map[string]any {
	return map[string]any{
		"type":        "toolCall",
		"id":          id,
		"name":        name,
		"arguments":   arguments,
		"streamIndex": streamIndex,
	}
}

func ompSession() string {
	return testjsonl.JoinJSONL(
		ompTitleSlot(ompSessionStamp),
		marshal(map[string]any{
			"type": "session", "version": 3, "id": ompSessionID,
			"timestamp": ompSessionStamp, "cwd": ompSessionCwd,
		}),
		marshal(map[string]any{
			"type": "model_change", "id": "9e7a5bd5", "parentId": nil,
			"timestamp": "2026-05-04T09:15:00.100Z", "runtime": map[string]any{"version": ompFixtureRuntime},
			"model": ompFixtureProvider + "/" + ompFixtureModel, "resolvedModelIsFallback": false,
		}),
		marshal(map[string]any{
			"type": "thinking_level_change", "id": "74b241b5", "parentId": "9e7a5bd5",
			"timestamp": "2026-05-04T09:15:00.200Z", "runtime": map[string]any{"version": ompFixtureRuntime},
			"thinkingLevel": "low", "configured": nil,
		}),
		marshal(ompCustomRecord("0a1b2c3d", "74b241b5", "2026-05-04T09:15:00.300Z", "date-cwd-reminder",
			map[string]any{
				"conversation": "user:1794938101000:user",
				"turn":         "user:1794938101000:user",
				"reminder":     "Today: 2026-05-04; current working directory: '/home/user/code/example-api'.",
				"placement":    "prefix",
			})),
		marshal(ompEntryMap("52fd5d0f", "0a1b2c3d", "2026-05-04T09:15:01.000Z", map[string]any{
			"message": map[string]any{
				"role": "user", "content": "Where is the retry cap configured?", "timestamp": 1794938101000,
			},
		})),
		marshal(ompEntryMap("b3c4d5e6", "52fd5d0f", "2026-05-04T09:15:04.000Z", map[string]any{
			"message": ompAssistantMessage([]map[string]any{
				{"type": "text", "text": "I will look for the retry configuration."},
				ompToolCallBlock("call_01Example000000000000000000", "grep",
					map[string]any{"pattern": "maxBackoffSeconds"}, 1),
			}, 1794938104000, "toolUse"),
		})),
		marshal(ompEntryMap("c7d8e9fa", "b3c4d5e6", "2026-05-04T09:15:06.000Z", map[string]any{
			"message": map[string]any{
				"role":       "toolResult",
				"toolCallId": "call_01Example000000000000000000",
				"toolName":   "grep",
				"content": []map[string]any{{
					"type": "text", "text": "internal/retry/config.go:41: maxBackoffSeconds = 30",
				}},
				"isError":   false,
				"timestamp": 1794938106000,
			},
		})),
		marshal(ompEntryMap("2a3b4c5d", "c7d8e9fa", "2026-05-04T09:15:07.000Z", map[string]any{
			"message": ompAssistantMessage([]map[string]any{
				{"type": "text", "text": "It is set in internal/retry/config.go."},
			}, 1794938107000, "stop"),
		})),
		marshal(ompEntryMap("3f2e1d0c", "2a3b4c5d", "2026-05-04T09:15:09.000Z", map[string]any{
			"message": ompAssistantMessage([]map[string]any{
				{"type": "text", "text": "The cap is 30 seconds of backoff between attempts."},
			}, 1794938109000, "stop"),
		})),
		marshal(ompCustomRecord("7c6b5a49", "3f2e1d0c", "2026-05-04T09:15:10.000Z", "session_exit",
			map[string]any{"reason": "dispose", "kind": "normal", "recordedAt": "2026-05-04T09:15:10.000Z"})),
	)
}

func ompHistorySession() string {
	const (
		summarizedID = "aa11bb22"
		abandonedID  = "cc33dd44"
		summaryID    = "ee55ff66"
		keptID       = "0011aa22"
		answerID     = "3344bb55"
		exitID       = "7766ee55"
	)
	return testjsonl.JoinJSONL(
		ompTitleSlot(ompHistorySessionStamp),
		marshal(map[string]any{
			"type": "session", "version": 3, "id": ompHistorySessionID,
			"timestamp": ompHistorySessionStamp, "cwd": ompHistorySessionCwd,
		}),
		marshal(map[string]any{
			"type": "model_change", "id": "7f8e9d0c", "parentId": nil,
			"timestamp": "2026-05-05T11:00:00.100Z", "runtime": map[string]any{"version": ompFixtureRuntime},
			"model": ompFixtureProvider + "/" + ompFixtureModel, "resolvedModelIsFallback": false,
		}),
		marshal(ompEntryMap(summarizedID, "7f8e9d0c", "2026-05-05T11:00:01.000Z", map[string]any{
			"message": map[string]any{
				"role": "user", "content": historyTowerQuestion, "timestamp": 1795026001000,
			},
		})),
		marshal(ompEntryMap(abandonedID, summarizedID, "2026-05-05T11:00:04.000Z", map[string]any{
			"message": ompAssistantMessage([]map[string]any{
				{"type": "text", "text": historyTowerAnswer},
			}, 1795026004000, "stop"),
		})),
		marshal(map[string]any{
			"type": "compaction", "id": summaryID, "parentId": abandonedID,
			"timestamp": "2026-05-05T11:01:00.000Z", "runtime": map[string]any{"version": ompFixtureRuntime},
			"summary":          historySummary,
			"firstKeptEntryId": summaryID, "systemMessage": nil, "tokensBefore": 2048,
		}),
		marshal(ompEntryMap(keptID, summaryID, "2026-05-05T11:02:00.000Z", map[string]any{
			"message": map[string]any{"role": "user", "content": historyRetryQuestion, "timestamp": 1795026120000},
		})),
		marshal(ompEntryMap(answerID, keptID, "2026-05-05T11:02:03.000Z", map[string]any{
			"message": ompAssistantMessage([]map[string]any{
				{"type": "text", "text": historyRetryAnswer},
			}, 1795026123000, "stop"),
		})),
		marshal(ompEntryMap("5566cc77", abandonedID, "2026-05-05T11:03:00.000Z", map[string]any{
			"message": ompAssistantMessage([]map[string]any{
				{"type": "text", "text": historyBranchAnswer},
			}, 1795026180000, "stop"),
		})),
		marshal(ompCustomRecord(exitID, "5566cc77", "2026-05-05T11:03:01.000Z", "session_exit",
			map[string]any{"reason": "dispose", "kind": "normal", "recordedAt": "2026-05-05T11:03:01.000Z"})),
	)
}

func ompBranchSession() string {
	const (
		modelID     = "8a1b2c3d"
		promptID    = "9b2c3d4e"
		answerID    = "ac3d4e5f"
		continuedID = "bd4e5f60"
		secondID    = "ce5f6071"
		secondAnsID = "df607182"
		summaryID   = "e0718293"
	)
	return testjsonl.JoinJSONL(
		ompTitleSlot(ompBranchSessionStamp),
		marshal(map[string]any{
			"type": "session", "version": 3, "id": ompBranchSessionID,
			"timestamp": ompBranchSessionStamp, "cwd": ompBranchSessionCwd,
		}),
		marshal(map[string]any{
			"type": "model_change", "id": modelID, "parentId": nil,
			"timestamp": "2026-05-07T08:30:00.100Z", "runtime": map[string]any{"version": ompFixtureRuntime},
			"model": ompFixtureProvider + "/" + ompFixtureModel, "resolvedModelIsFallback": false,
		}),
		marshal(ompEntryMap(promptID, modelID, "2026-05-07T08:30:01.000Z", map[string]any{
			"message": map[string]any{
				"role": "user", "content": "How long does the archive writer wait for its lock?",
				"timestamp": 1795499401000,
			},
		})),
		marshal(ompEntryMap(answerID, promptID, "2026-05-07T08:30:04.000Z", map[string]any{
			"message": ompAssistantMessage([]map[string]any{
				{"type": "text", "text": "The archive writer waits up to thirty seconds for its lock."},
			}, 1795499404000, "stop"),
		})),
		marshal(ompEntryMap(continuedID, answerID, "2026-05-07T08:30:06.000Z", map[string]any{
			"message": ompAssistantMessage([]map[string]any{
				{"type": "text", "text": "It is set in internal/archive/writer.go."},
			}, 1795499406000, "stop"),
		})),
		marshal(ompEntryMap(secondID, answerID, "2026-05-07T08:31:10.000Z", map[string]any{
			"message": map[string]any{
				"role": "user", "content": "And does the reader take the same lock?",
				"timestamp": 1795499470000,
			},
		})),
		marshal(ompEntryMap(secondAnsID, secondID, "2026-05-07T08:31:13.000Z", map[string]any{
			"message": ompAssistantMessage([]map[string]any{
				{"type": "text", "text": "The reader takes the same lock, in internal/archive/reader.go."},
			}, 1795499473000, "stop"),
		})),
		marshal(map[string]any{
			"type": "branch_summary", "id": summaryID, "parentId": continuedID,
			"timestamp": "2026-05-07T08:32:00.000Z", "runtime": map[string]any{"version": ompFixtureRuntime},
			"fromId":  secondAnsID,
			"summary": "The user asked whether the archive reader takes the same lock as the writer.",
		}),
	)
}

func ompGrowthTurn() string {
	return testjsonl.JoinJSONL(
		marshal(ompEntryMap(ompGrowthUserID, ompSessionLastMessageID, ompGrowthStamp, map[string]any{
			"message": map[string]any{"role": "user", "content": growthQuestion, "timestamp": ompGrowthMillis},
		})),
		marshal(ompEntryMap(ompGrowthAssistantID, ompGrowthUserID, ompGrowthAssistantStamp, map[string]any{
			"message": ompAssistantMessage([]map[string]any{
				{"type": "text", "text": growthAnswer},
			}, ompGrowthAssistantMillis, "stop"),
		})),
	)
}
