package main

const (
	vscodeCopilotSessionID = "aa11bb22-cc33-4dd4-ee55-ff6677889900"
	// vscodeCopilotWorkspaceHash is the workspaceStorage directory name VS Code writes for one window.
	vscodeCopilotWorkspaceHash = "0a1b2c3d4e5f"
	vscodeCopilotProjectURI    = "file:///home/user/code/example-api"
	vscodeCopilotReadCallID    = "toolu_retry_cap"

	vscodeCopilotCapQuestion      = "Which file holds the retry cap, and what is the cap?"
	vscodeCopilotRetryFollowup    = "And how many attempts does the policy allow?"
	vscodeCopilotTestsQuestion    = "Which test covers that cap?"
	vscodeCopilotCapAnswer        = "The cap is `maxBackoffSeconds = 30`."
	vscodeCopilotRetryAnswer      = "Four attempts, and thirty seconds of backoff between them."
	vscodeCopilotTestsAnswer      = "The test asserts both limits."
	vscodeCopilotCapCommand       = "grep -n maxBackoffSeconds internal/retry/config.go"
	vscodeCopilotTestsCommand     = "grep -n maxAttempts internal/retry/policy_test.go"
	vscodeCopilotCapFile          = "/home/user/code/example-api/internal/retry/config.go"
	vscodeCopilotFirstInstantMs   = int64(1778231600000)
	vscodeCopilotRequestSpacingMs = int64(40000)
)

// vscodeCopilotWorkspaceManifest is the workspace.json VS Code writes beside chatSessions: the folder
// URI the inherited provider reads a project name out of.
func vscodeCopilotWorkspaceManifest() map[string]any {
	return map[string]any{"folder": vscodeCopilotProjectURI}
}

// vscodeCopilotSession is one sanitized VS Code chat session: three user turns, a hidden invocation that
// shares its id with the visible one the editor rendered, an inline reference between two text parts, and
// a second request that invokes a tool under the first request's own call id.
func vscodeCopilotSession() map[string]any {
	return map[string]any{
		"version":         3,
		"sessionId":       vscodeCopilotSessionID,
		"creationDate":    vscodeCopilotFirstInstantMs,
		"lastMessageDate": vscodeCopilotInstant(2 * vscodeCopilotRequestSpacingMs),
		"customTitle":     "Retry policy",
		"requests": []any{
			vscodeCopilotRequest(0, vscodeCopilotCapQuestion, []any{
				map[string]any{"value": "I'll check the retry configuration in "},
				map[string]any{
					"kind": "inlineReference",
					"inlineReference": map[string]any{
						"fsPath":   vscodeCopilotCapFile,
						"path":     vscodeCopilotCapFile,
						"external": "file://" + vscodeCopilotCapFile,
						"scheme":   "file",
					},
				},
				map[string]any{"value": " first. "},
				vscodeCopilotInvocation(true, "Ran a terminal command", "", ""),
				vscodeCopilotInvocation(false, "Ran grep for the retry cap", "Running grep for the retry cap",
					vscodeCopilotCapCommand),
				map[string]any{"value": vscodeCopilotCapAnswer},
			}, map[string]any{
				"promptTokens":  1200,
				"outputTokens":  80,
				"resolvedModel": "gpt-5.2",
			}),
			vscodeCopilotRequest(vscodeCopilotRequestSpacingMs, vscodeCopilotRetryFollowup, []any{
				map[string]any{"value": vscodeCopilotRetryAnswer},
			}, nil),
			vscodeCopilotRequest(2*vscodeCopilotRequestSpacingMs, vscodeCopilotTestsQuestion, []any{
				map[string]any{"value": "The retry tests live in "},
				vscodeCopilotInvocation(true, "Ran a terminal command", "", ""),
				vscodeCopilotInvocation(false, "Ran grep for the attempt limit", "Running grep for the attempt limit",
					vscodeCopilotTestsCommand),
				map[string]any{"value": vscodeCopilotTestsAnswer},
			}, nil),
		},
	}
}

// vscodeCopilotRequest is one request record: the editor's prompt, the response items in the order the
// editor rendered them, and the per-turn token accounting where the session recorded one.
func vscodeCopilotRequest(offset int64, text string, response []any, metadata map[string]any) map[string]any {
	request := map[string]any{
		"requestId": vscodeCopilotSessionID + "-r" + vscodeCopilotSuffix(offset),
		"message":   map[string]any{"text": text, "parts": []any{}},
		"response":  response,
		"modelId":   "copilot/gpt-5.2",
		"timestamp": vscodeCopilotInstant(offset),
	}
	if metadata != nil {
		request["result"] = map[string]any{"metadata": metadata}
	}
	return request
}

// vscodeCopilotInvocation is one serialized tool invocation. The hidden placeholder is the extension's own
// record that shares the visible invocation's call id; the visible one carries the input the reader
// answers for the call.
func vscodeCopilotInvocation(hidden bool, pastTense, invocation, command string) map[string]any {
	item := map[string]any{
		"kind":              "toolInvocationSerialized",
		"toolId":            "copilot_runInTerminal",
		"toolCallId":        vscodeCopilotReadCallID,
		"isComplete":        true,
		"pastTenseMessage":  map[string]any{"value": pastTense},
		"invocationMessage": map[string]any{"value": invocation},
	}
	if hidden {
		item["presentation"] = "hidden"
		return item
	}
	item["isConfirmed"] = map[string]any{"type": 1}
	item["presentation"] = "chat"
	item["toolSpecificData"] = map[string]any{
		"kind":     "terminal",
		"language": "sh",
		"command":  command,
	}
	return item
}

func vscodeCopilotInstant(offset int64) int64 {
	return vscodeCopilotFirstInstantMs + offset
}

func vscodeCopilotSuffix(offset int64) string {
	switch offset {
	case 0:
		return "01"
	case vscodeCopilotRequestSpacingMs:
		return "02"
	default:
		return "03"
	}
}
