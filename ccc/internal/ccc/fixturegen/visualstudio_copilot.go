package main

import (
	"sort"
	"strconv"
	"strings"
)

// The two Visual Studio Copilot trace fixtures: one conversation whose spans record prompts, responses
// and tool evidence, and one trace whose spans record token usage only. Both are OpenTelemetry JSONL
// exports named the way Visual Studio names them, so the inherited provider discovers them from one
// trace root without reading a second format.
const (
	vsCopilotSessionID          = "7f3a9c21-5d64-4e18-9b07-2c6d8a4f1e35"
	vsCopilotUsageOnlySessionID = "2b8d4f60-3c17-4a95-8e21-6f0b9d5c7a43"
	vsCopilotTraceFile          = "20261209T081500_5f2c8a1e_VSGitHubCopilot_traces.jsonl"
	vsCopilotUsageTraceFile     = "20261209T083000_9d4e7b02_VSGitHubCopilot_traces.jsonl"

	vsCopilotTraceID      = "4b1c0f2a9d3e4f5061728394a5b6c7d8"
	vsCopilotFirstInstant = int64(1781000000000000000)
	vsCopilotStepNanos    = int64(1000000000)
	vsCopilotModel        = "gpt-5.2"

	vsCopilotCapQuestion   = "Which file holds the retry cap, and what is the cap?"
	vsCopilotReadLead      = "I'll read the retry policy first."
	vsCopilotCapAnswer     = "The cap is `MaxBackoffSeconds = 30`, read from `src/Retry/RetryPolicy.cs`."
	vsCopilotTestsRequest  = "Run the retry tests and report the result."
	vsCopilotTestsLead     = "Running the retry tests."
	vsCopilotTestsAnswer   = "Both retry tests pass: the cap and the attempt limit are asserted."
	vsCopilotCapToolCallID = "call_cap_read"
	vsCopilotTestCallID    = "call_retry_tests"
	vsCopilotCapFile       = "src/Retry/RetryPolicy.cs"
	vsCopilotTestsCommand  = "dotnet test tests/Retry.Tests --filter FullyQualifiedName~RetryPolicy"
	vsCopilotCapResult     = "MaxAttempts = 4\nMaxBackoffSeconds = 30"
	vsCopilotTestsResult   = "Passed! - Failed: 0, Passed: 2, Skipped: 0"
)

// vsCopilotConversationTrace is the transferable trace: two user turns of one agent conversation. Each
// turn is a pair of chat spans (the call-producing step and the step that answers once the tool ran),
// and each recorded tool call is answered by the execute_tool span that ran it. Every prompt, answer and
// tool argument here is the only place those strings occur; the tests read them back from this file.
func vsCopilotConversationTrace() string {
	return strings.Join([]string{
		vsCopilotSpanLine(vsCopilotSessionID, 0, 1, "a100000000000000", "invoke_agent GitHub Copilot",
			map[string]any{
				"gen_ai.agent.name":       stringAttr("GitHub Copilot"),
				"gen_ai.request.model":    stringAttr(vsCopilotModel),
				"copilot_chat.mode":       stringAttr("Agent"),
				"copilot_chat.turn_count": stringAttr("2"),
			}),
		vsCopilotSpanLine(vsCopilotSessionID, 2, 3, "a100000000000001", "chat "+vsCopilotModel,
			vsCopilotChatAttrs("root-0001", vsCopilotPrompt(vsCopilotCapQuestion),
				vsCopilotChatOutput(vsCopilotReadLead, map[string]any{
					"type": "tool_call", "id": vsCopilotCapToolCallID, "name": "get_file",
					"arguments": map[string]any{"filename": vsCopilotCapFile},
				}), 1200, 48)),
		vsCopilotSpanLine(vsCopilotSessionID, 3, 4, "a100000000000002", "execute_tool get_file",
			vsCopilotToolAttrs("root-0001", "get_file", vsCopilotCapToolCallID,
				map[string]any{"filename": vsCopilotCapFile}, map[string]any{"content": vsCopilotCapResult})),
		vsCopilotSpanLine(vsCopilotSessionID, 4, 5, "a100000000000003", "chat "+vsCopilotModel,
			vsCopilotChatAttrs("root-0001", vsCopilotPrompt(vsCopilotCapQuestion),
				vsCopilotChatOutput(vsCopilotCapAnswer), 1450, 32)),
		vsCopilotSpanLine(vsCopilotSessionID, 6, 7, "a100000000000004", "chat "+vsCopilotModel,
			vsCopilotChatAttrs("root-0002", vsCopilotPrompt(vsCopilotTestsRequest),
				vsCopilotChatOutput(vsCopilotTestsLead, map[string]any{
					"type": "tool_call", "id": vsCopilotTestCallID, "name": "run_command_in_terminal",
					"arguments": map[string]any{"command": vsCopilotTestsCommand},
				}), 980, 24)),
		vsCopilotSpanLine(vsCopilotSessionID, 7, 9, "a100000000000005", "execute_tool run_command_in_terminal",
			vsCopilotToolAttrs("root-0002", "run_command_in_terminal", vsCopilotTestCallID,
				map[string]any{"command": vsCopilotTestsCommand},
				map[string]any{"exit_code": 0, "output": vsCopilotTestsResult})),
		vsCopilotSpanLine(vsCopilotSessionID, 10, 11, "a100000000000006", "chat "+vsCopilotModel,
			vsCopilotChatAttrs("root-0002", vsCopilotPrompt(vsCopilotTestsRequest),
				vsCopilotChatOutput(vsCopilotTestsAnswer), 1320, 28)),
	}, "\n") + "\n"
}

// vsCopilotUsageOnlyTrace is the contrasting trace: span records of one conversation that hold token
// counts and a model id and no prompt, response or tool evidence at all. Its spans are neither chat
// spans nor tool executions nor agent turns, so the inherited reader builds no message from them and a
// conversion has nothing to transfer.
func vsCopilotUsageOnlyTrace() string {
	return strings.Join([]string{
		vsCopilotSpanLine(vsCopilotUsageOnlySessionID, 0, 1, "b200000000000001", "github.copilot.usage",
			map[string]any{
				"gen_ai.operation.name":      stringAttr("usage"),
				"gen_ai.request.model":       stringAttr(vsCopilotModel),
				"gen_ai.usage.input_tokens":  intAttr(8450),
				"gen_ai.usage.output_tokens": intAttr(0),
			}),
		vsCopilotSpanLine(vsCopilotUsageOnlySessionID, 2, 3, "b200000000000002", "github.copilot.session.usage",
			map[string]any{
				"gen_ai.operation.name":      stringAttr("usage"),
				"gen_ai.request.model":       stringAttr(vsCopilotModel),
				"gen_ai.usage.input_tokens":  intAttr(120),
				"gen_ai.usage.output_tokens": intAttr(64),
			}),
	}, "\n") + "\n"
}

func vsCopilotChatAttrs(rootRequestID, prompt, output string, inputTokens, outputTokens int64) map[string]any {
	return map[string]any{
		"gen_ai.operation.name":        stringAttr("chat"),
		"gen_ai.request.model":         stringAttr(vsCopilotModel),
		"gen_ai.response.model":        stringAttr(vsCopilotModel),
		"copilot_chat.root_request_id": stringAttr(rootRequestID),
		"gen_ai.input.messages":        stringAttr(prompt),
		"gen_ai.output.messages":       stringAttr(output),
		"gen_ai.usage.input_tokens":    intAttr(inputTokens),
		"gen_ai.usage.output_tokens":   intAttr(outputTokens),
	}
}

func vsCopilotToolAttrs(
	rootRequestID, toolName, callID string, arguments, result map[string]any,
) map[string]any {
	return map[string]any{
		"gen_ai.operation.name":        stringAttr("execute_tool"),
		"gen_ai.tool.name":             stringAttr(toolName),
		"gen_ai.tool.call.id":          stringAttr(callID),
		"gen_ai.tool.call.arguments":   stringAttr(string(mustMarshal(arguments))),
		"gen_ai.tool.call.result":      stringAttr(string(mustMarshal(result))),
		"copilot_chat.root_request_id": stringAttr(rootRequestID),
	}
}

func vsCopilotSpanLine(
	conversationID string, step, endStep int64, spanID, name string, attrs map[string]any,
) string {
	attributes := []any{map[string]any{
		"key": "gen_ai.conversation.id", "value": stringAttr(conversationID),
	}}
	keys := make([]string, 0, len(attrs))
	for key := range attrs {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		attributes = append(attributes, map[string]any{"key": key, "value": attrs[key]})
	}
	span := map[string]any{
		"traceId":           vsCopilotTraceID,
		"spanId":            spanID,
		"name":              name,
		"startTimeUnixNano": strconv.FormatInt(vsCopilotFirstInstant+step*vsCopilotStepNanos, 10),
		"endTimeUnixNano":   strconv.FormatInt(vsCopilotFirstInstant+endStep*vsCopilotStepNanos, 10),
		"attributes":        attributes,
	}
	return string(mustMarshal(map[string]any{"resourceSpans": []any{map[string]any{
		"scopeSpans": []any{map[string]any{"spans": []any{span}}},
	}}}))
}

func stringAttr(value string) map[string]any {
	return map[string]any{"stringValue": value}
}

func intAttr(value int64) map[string]any {
	return map[string]any{"intValue": strconv.FormatInt(value, 10)}
}

func vsCopilotPrompt(text string) string {
	return string(mustMarshal([]any{map[string]any{
		"role": "user", "parts": []any{map[string]any{"type": "text", "content": text}},
	}}))
}

func vsCopilotChatOutput(text string, parts ...any) string {
	all := append([]any{map[string]any{"type": "text", "content": text}}, parts...)
	return string(mustMarshal([]any{map[string]any{"role": "assistant", "parts": all}}))
}
