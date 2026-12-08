package main

import (
	"strings"
)

const (
	openCodeSessionID      = "ses_0008opencodefixture00000001"
	openCodeCwd            = "/home/user/code/example-api"
	openCodeProject        = "0000open0000000000000000000000example000000"
	openCodeModel          = "example-model"
	openCodeProvider       = "example-proxy"
	openCodeStart          = int64(1778231700000)
	openCodeQuestion       = "Which file holds the retry cap, and what is the cap?"
	openCodeToolResult     = "Read file /home/user/code/example-api/internal/retry/config.go, lines 38-42\n38: // policy.go\n40: const maxAttempts = 4\n41: const maxBackoffSeconds = 30\n42: "
	openCodeAnswer         = "The cap is `maxBackoffSeconds = 30` in internal/retry/config.go."
	openCodeFollowup       = "And how many attempts does the policy allow?"
	openCodeFollowupAnswer = "Four attempts, and thirty seconds of backoff between them."

	dshSessionID    = "01a1c340-9b1e-7c42-8f6a-3d2e5c7b9a10"
	dshSessionCwd   = "/home/user/code/example-api"
	dshProject      = "--home-user-code-example-api--"
	dshFixtureModel = "example-model-2"
	dshFixtureOrg   = "example-proxy"

	dshV4SessionID  = "watch-id"
	dshV4SessionCwd = "/home/user/code/example-api"
	dshV4Project    = "--home-user-code-example-api--"
)

// OpenCode 2.2.5 omits time on text parts (the importer drops it) and stores tool state.input as
// compact JSON without whitespace.
func openCodeSession() map[string]any {
	const (
		userID          = "msg_0008opencodefixture0000a01"
		toolCallID      = "call_0008opencodefixture000b01"
		toolMessageID   = "msg_0008opencodefixture0000a02"
		answerMessageID = "msg_0008opencodefixture0000a03"
		followupID      = "msg_0008opencodefixture0000a04"
		followupAnswer  = "msg_0008opencodefixture0000a05"
		idleID          = "msg_0008opencodefixture0000a06"
	)
	return map[string]any{
		"info": map[string]any{
			"id":        openCodeSessionID,
			"projectID": openCodeProject,
			"cost":      0.00182073,
			"tokens": map[string]any{
				"input": 15349, "output": 58, "reasoning": 15,
				"cache": map[string]any{"read": 15296, "write": 0},
			},
			"outcome": "succeeded",
			"time": map[string]any{
				"created": openCodeStart, "updated": openCodeStart + 12000,
				"busy": openCodeStart + 200, "idle": openCodeStart + 12200,
			},
			"title":    "Retry cap in internal/retry/config.go",
			"location": map[string]any{"directory": openCodeCwd},
		},
		"messages": []any{
			map[string]any{
				"id":    userID,
				"time":  map[string]any{"created": openCodeStart + 240},
				"text":  openCodeQuestion,
				"files": []any{},
				"type":  "user",
			},
			map[string]any{
				"id":    toolMessageID,
				"time":  map[string]any{"created": openCodeStart + 260, "streamed": openCodeStart + 900, "completed": openCodeStart + 1000},
				"type":  "assistant",
				"agent": "build",
				"model": map[string]any{"id": openCodeModel, "providerID": openCodeProvider, "variant": "max"},
				"content": []any{
					map[string]any{
						"type":     "tool",
						"id":       toolCallID,
						"name":     "read",
						"executed": false,
						"time": map[string]any{
							"created": openCodeStart + 700, "ran": openCodeStart + 850, "completed": openCodeStart + 900,
						},
						"state": map[string]any{
							"status": "completed",
							"input": map[string]any{
								"path": openCodeCwd + "/internal/retry/config.go",
							},
							"content":  []any{map[string]any{"type": "text", "text": openCodeToolResult}},
							"metadata": map[string]any{"truncated": false},
						},
					},
				},
			},
			map[string]any{
				"id":    answerMessageID,
				"time":  map[string]any{"created": openCodeStart + 1100, "streamed": openCodeStart + 1500, "completed": openCodeStart + 1600},
				"type":  "assistant",
				"agent": "build",
				"model": map[string]any{"id": openCodeModel, "providerID": openCodeProvider, "variant": "max"},
				"content": []any{
					map[string]any{
						"type":   "reasoning",
						"text":   "The grep hit is maxBackoffSeconds = 30 in internal/retry/config.go.",
						"native": map[string]any{"reasoningField": "reasoning_content"},
						"time":   map[string]any{"created": openCodeStart + 1200, "completed": openCodeStart + 1400},
					},
					map[string]any{"type": "text", "text": openCodeAnswer},
				},
			},
			map[string]any{
				"id":    followupID,
				"time":  map[string]any{"created": openCodeStart + 10000},
				"text":  openCodeFollowup,
				"files": []any{},
				"type":  "user",
			},
			map[string]any{
				"id":    followupAnswer,
				"time":  map[string]any{"created": openCodeStart + 10200, "streamed": openCodeStart + 11100, "completed": openCodeStart + 11200},
				"type":  "assistant",
				"agent": "build",
				"model": map[string]any{"id": openCodeModel, "providerID": openCodeProvider, "variant": "max"},
				"content": []any{
					map[string]any{"type": "text", "text": openCodeFollowupAnswer},
				},
			},
			map[string]any{
				"id":      idleID,
				"time":    map[string]any{"created": openCodeStart + 12000},
				"type":    "idle",
				"outcome": "succeeded",
			},
		},
	}
}

func dshEvent(kind string, seq int64, at int64, data map[string]any, surface bool) map[string]any {
	event := map[string]any{"type": kind, "seq": seq, "time": at, "data": data}
	if surface {
		event["surfaceOp"] = "append"
	}
	return event
}

func dshSession() string {
	assistant := func(id string, blocks []any) map[string]any {
		return map[string]any{
			"id": id, "role": "assistant",
			"source":  map[string]any{"kind": "model", "provider": dshFixtureOrg, "model": dshFixtureModel},
			"content": blocks,
		}
	}
	lines := []any{
		map[string]any{
			"type": "session", "version": 0, "id": dshSessionID, "createdAt": 1794938100000,
			"cwd": dshSessionCwd, "delegationDepth": 0,
		},
		dshEvent("turn/start", 0, 1794938100010, map[string]any{"turn": 1}, false),
		dshEvent("step/start", 1, 1794938100011, map[string]any{"turn": 1, "step": 1}, false),
		dshEvent("user/message", 2, 1794938100012, map[string]any{
			"id": "u1", "role": "user", "source": map[string]any{"kind": "user"},
			"content": []any{map[string]any{"type": "text", "text": "Summarize the retry policy in internal/retry/policy.go."}},
		}, true),
		dshEvent("assistant/message", 3, 1794938100020, map[string]any{
			"turn": 1, "step": 1,
			"message": assistant("a1", []any{map[string]any{"type": "text", "text": "I will read the retry policy first."}}),
		}, true),
		dshEvent("step/end", 4, 1794938100021, map[string]any{"turn": 1, "step": 1}, false),
		dshEvent("step/start", 5, 1794938100022, map[string]any{"turn": 1, "step": 2}, false),
		dshEvent("assistant/message", 6, 1794938100023, map[string]any{
			"turn": 1, "step": 2,
			"message": assistant("a2", []any{map[string]any{
				"type": "tool-call", "id": "call-1", "name": "read",
				"arguments": `{"file_path":"/home/user/code/example-api/internal/retry/policy.go"}`,
			}}),
		}, true),
		dshEvent("tool/call", 7, 1794938100024, map[string]any{
			"turn": 1, "step": 2, "callId": "call-1", "name": "read",
			"arguments": `{"file_path":"/home/user/code/example-api/internal/retry/policy.go"}`,
		}, false),
		dshEvent("tool/result", 8, 1794938100025, map[string]any{
			"turn": 1, "step": 2,
			"message": map[string]any{
				"id": "tr1", "role": "user",
				"source": map[string]any{"kind": "tool", "callId": "call-1"},
				"content": []any{map[string]any{
					"type": "tool-result", "toolCallId": "call-1",
					"content": []any{map[string]any{"type": "text", "text": "package retry\n\nconst MaxAttempts = 4\n"}},
				}},
			},
		}, true),
		dshEvent("assistant/message", 9, 1794938100030, map[string]any{
			"turn": 1, "step": 2,
			"message": assistant("a3", []any{map[string]any{"type": "text", "text": "The attempt limit is four."}}),
		}, true),
		dshEvent("step/end", 10, 1794938100031, map[string]any{"turn": 1, "step": 2}, false),
		dshEvent("turn/end", 11, 1794938100032, map[string]any{
			"turn": 1, "reason": map[string]any{"kind": "completed"},
		}, false),
	}
	encoded := make([]string, 0, len(lines))
	for _, line := range lines {
		encoded = append(encoded, string(mustMarshal(line)))
	}
	return strings.Join(encoded, "\n") + "\n"
}

func dshVersionFourSession() string {
	lines := []any{
		map[string]any{
			"type": "session", "version": 4, "id": dshV4SessionID, "createdAt": 1794938110000,
			"cwd": dshV4SessionCwd, "isSeeded": false, "delegationDepth": 0, "agentPreset": "minimal",
		},
		map[string]any{
			"type": "model/selection", "seq": 0, "time": 1794938110010,
			"data": map[string]any{"provider": dshFixtureOrg, "model": dshFixtureModel, "reasoningEffort": "high"},
		},
		dshEvent("turn/start", 1, 1794938110011, map[string]any{"turn": 1}, false),
		dshEvent("step/start", 2, 1794938110012, map[string]any{"turn": 1, "step": 1}, false),
		dshEvent("system/message", 3, 1794938110013, map[string]any{
			"turn": 1, "step": 1,
			"message": map[string]any{
				"id": "sys-1", "role": "system", "source": map[string]any{"kind": "system-prompt"},
				"content": []any{map[string]any{"type": "text", "text": "You are a helpful software engineer assistant."}},
			},
		}, true),
		dshEvent("user/message", 4, 1794938110014, map[string]any{
			"id": "u1", "role": "user", "source": map[string]any{"kind": "user"},
			"content": []any{map[string]any{"type": "text", "text": "hello"}},
		}, true),
		dshEvent("request/header", 5, 1794938110015, map[string]any{
			"reason": "initial",
			"header": map[string]any{
				"config": map[string]any{"provider": dshFixtureOrg, "model": dshFixtureModel},
			},
		}, false),
		dshEvent("assistant/message", 6, 1794938110016, map[string]any{
			"turn": 1, "step": 1,
			"message": map[string]any{
				"id": "a1", "role": "assistant",
				"source": map[string]any{"kind": "model", "provider": dshFixtureOrg, "model": dshFixtureModel},
				"content": []any{
					map[string]any{"type": "reasoning", "text": "think"},
					map[string]any{"type": "text", "text": "answer"},
				},
			},
		}, true),
		dshEvent("tool/call", 7, 1794938110018, map[string]any{
			"turn": 1, "step": 1, "callId": "call-1", "name": "bash", "arguments": "{}",
		}, false),
		dshEvent("tool/result", 8, 1794938110019, map[string]any{
			"turn": 1, "step": 1,
			"message": map[string]any{
				"id": "tr1", "role": "tool",
				"source":     map[string]any{"kind": "tool", "callId": "call-1"},
				"content":    []any{map[string]any{"type": "text", "text": "output"}},
				"toolCallId": "call-1",
				"isError":    false,
			},
		}, true),
		dshEvent("step/end", 9, 1794938110020, map[string]any{"turn": 1, "step": 1}, false),
		dshEvent("turn/end", 10, 1794938110021, map[string]any{
			"turn": 1, "reason": map[string]any{"kind": "completed"},
		}, false),
		dshEvent("session/title", 11, 1794938110022, map[string]any{
			"title": "Hello", "messageSeqs": []any{4}, "source": map[string]any{"kind": "fallback"},
		}, false),
	}
	encoded := make([]string, 0, len(lines))
	for _, line := range lines {
		encoded = append(encoded, string(mustMarshal(line)))
	}
	return strings.Join(encoded, "\n") + "\n"
}
