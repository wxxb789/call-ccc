package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"go.kenn.io/agentsview/ccc/internal/ccc"
	"go.kenn.io/agentsview/internal/config"
	"go.kenn.io/agentsview/internal/parser"
)

const (
	oracleSessionID = "aa11bb22-cc33-4dd4-ee55-ff6677889900"
	oracleWorkspace = "0a1b2c3d4e5f"
)

// readFixture reads the committed chat session through the same reader the command prints.
func readFixture(t *testing.T) ccc.Conversation {
	t.Helper()
	return readAt(t, filepath.Join("..", "testdata", "fixtures", "vscode-copilot"))
}

func readAt(t *testing.T, root string) ccc.Conversation {
	t.Helper()
	cfg, err := config.Default()
	if err != nil {
		t.Fatalf("building the default configuration: %v", err)
	}
	cfg.AgentDirs = map[parser.AgentType][]string{parser.AgentVSCodeCopilot: {root}}
	cfg.DisabledAgents = nil
	conversation, err := read(context.Background(), cfg, ccc.Ref{Provider: "vscode-copilot", ID: oracleSessionID})
	if err != nil {
		t.Fatalf("reading the vscode-copilot session: %v", err)
	}
	return conversation
}

// plant writes one chat-session document under a throw-away editor storage root and reads it back.
func plant(t *testing.T, document string) ccc.Conversation {
	t.Helper()
	root := t.TempDir()
	workspace := filepath.Join(root, "workspaceStorage", oracleWorkspace)
	chatDir := filepath.Join(workspace, "chatSessions")
	if err := os.MkdirAll(chatDir, 0o755); err != nil {
		t.Fatalf("creating the chatSessions directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "workspace.json"),
		[]byte(`{"folder":"file:///work/example-api"}`), 0o644); err != nil {
		t.Fatalf("writing the workspace manifest: %v", err)
	}
	if err := os.WriteFile(filepath.Join(chatDir, oracleSessionID+".json"), []byte(document), 0o644); err != nil {
		t.Fatalf("writing the chat-session document: %v", err)
	}
	return readAt(t, root)
}

// facts splits a read into the four lists the native check derives: prompts, plain answers, call ids in
// the read's order, and each call's recorded command.
func facts(t *testing.T, conversation ccc.Conversation) (prompts, answers, callIDs, commands []string) {
	t.Helper()
	for _, message := range conversation.Messages {
		switch {
		case message.Role == "user":
			prompts = append(prompts, message.Content)
		case len(message.ToolCalls) > 0:
			for _, call := range message.ToolCalls {
				callIDs = append(callIDs, call.ToolUseID)
				commands = append(commands, inputCommand(t, call.InputJSON))
			}
		case message.Role == "assistant":
			answers = append(answers, message.Content)
		}
	}
	return prompts, answers, callIDs, commands
}

func inputCommand(t *testing.T, input string) string {
	t.Helper()
	var value map[string]any
	if err := json.Unmarshal([]byte(input), &value); err != nil {
		t.Fatalf("the reader's input %q is not one JSON object: %v", input, err)
	}
	command, _ := value["command"].(string)
	return command
}

// TestReaderOracleAnswersTheCommittedFixture pins the oracle's answer for the fixture the native check
// copies: three prompts, one plain answer, and the reader's two calls under the document's own id, with
// the hidden invocation the reader deduplicates beside the visible one.
func TestReaderOracleAnswersTheCommittedFixture(t *testing.T) {
	conversation := readFixture(t)
	if conversation.Source.Cwd != "" {
		t.Errorf("the read records cwd %q, want the chat-session document's own none",
			conversation.Source.Cwd)
	}
	prompts, answers, callIDs, commands := facts(t, conversation)
	if want := []string{
		"Which file holds the retry cap, and what is the cap?",
		"And how many attempts does the policy allow?",
		"Which test covers that cap?",
	}; !slices.Equal(prompts, want) {
		t.Errorf("prompts = %q, want %q", prompts, want)
	}
	if want := []string{"Four attempts, and thirty seconds of backoff between them."}; !slices.Equal(answers, want) {
		t.Errorf("plain answers = %q, want %q", answers, want)
	}
	if want := []string{"toolu_retry_cap", "toolu_retry_cap"}; !slices.Equal(callIDs, want) {
		t.Errorf("call ids = %q, want %q", callIDs, want)
	}
	if want := []string{
		"grep -n maxBackoffSeconds internal/retry/config.go",
		"grep -n maxAttempts internal/retry/policy_test.go",
	}; !slices.Equal(commands, want) {
		t.Errorf("commands = %q, want %q", commands, want)
	}
}

// TestReaderOracleWritesTheDocumentTheNativeCheckParses pins the wire shape: the native check reads
// source.cwd, messages[].role/content/tool_calls[], and fidelity.malformed_lines out of this document,
// so a renamed field here would leave the check without the expectation it compares against.
func TestReaderOracleWritesTheDocumentTheNativeCheckParses(t *testing.T) {
	var buffer bytes.Buffer
	if err := writeDocument(&buffer, readFixture(t)); err != nil {
		t.Fatalf("writing the reader's document: %v", err)
	}
	var document struct {
		Source struct {
			Provider  string `json:"provider"`
			SessionID string `json:"session_id"`
			Cwd       string `json:"cwd"`
		} `json:"source"`
		Messages []struct {
			Role      string `json:"role"`
			Content   string `json:"content"`
			ToolCalls []struct {
				ToolUseID string `json:"tool_use_id"`
				InputJSON string `json:"input_json"`
			} `json:"tool_calls"`
		} `json:"messages"`
		Fidelity struct {
			MalformedLines int `json:"malformed_lines"`
		} `json:"fidelity"`
	}
	if err := json.Unmarshal(buffer.Bytes(), &document); err != nil {
		t.Fatalf("the written document is not one JSON object: %v", err)
	}
	if document.Source.Provider != "vscode-copilot" || document.Source.Cwd != "" {
		t.Errorf("source = %+v, want the editor's provider and no recorded cwd", document.Source)
	}
	if document.Fidelity.MalformedLines != 0 {
		t.Errorf("malformed_lines = %d, want the document read in full", document.Fidelity.MalformedLines)
	}
	if len(document.Messages) != 6 {
		t.Fatalf("the document holds %d message(s), want the fixture's six", len(document.Messages))
	}
	if document.Messages[3].Role != "assistant" ||
		document.Messages[3].Content != "Four attempts, and thirty seconds of backoff between them." {
		t.Errorf("message 3 = %+v, want the fixture's plain answer", document.Messages[3])
	}
	for _, index := range []int{1, 5} {
		calls := document.Messages[index].ToolCalls
		if len(calls) != 1 || calls[0].ToolUseID != "toolu_retry_cap" {
			t.Errorf("message %d's calls = %+v, want the document's own id once", index, calls)
		}
	}
}

// TestReaderOracleKeepsAHiddenInvocationWithNoVisibleSibling pins the carried reader's retention rule
// (agentsview/internal/parser/vscode_copilot.go): an invocation is dropped only when it is hidden *and*
// a visible invocation shares its id. A harness that dropped every hidden invocation would expect no
// call for this shape and could not judge the conversion it verifies.
func TestReaderOracleKeepsAHiddenInvocationWithNoVisibleSibling(t *testing.T) {
	conversation := plant(t, `{"version":3,"sessionId":"`+oracleSessionID+`","requests":[`+
		`{"message":{"text":"which file?"},"requestId":"r1","response":[`+
		`{"kind":"toolInvocationSerialized","toolId":"copilot_runInTerminal","toolCallId":"toolu_hidden",`+
		`"presentation":"hidden","toolSpecificData":{"kind":"terminal","command":"ls"}}]}]}`)
	_, _, callIDs, commands := facts(t, conversation)
	if want := []string{"toolu_hidden"}; !slices.Equal(callIDs, want) {
		t.Errorf("call ids = %q, want the hidden invocation retained as %q", callIDs, want)
	}
	if want := []string{"ls"}; !slices.Equal(commands, want) {
		t.Errorf("commands = %q, want %q", commands, want)
	}
}

// TestReaderOracleDeduplicatesVisibleInvocationsSharingAnID pins the reader's other half
// (agentsview/internal/parser/vscode_copilot.go): visible invocations are deduplicated by nonempty id,
// and the first one is kept. A harness that retained every visible duplicate would expect two calls for
// this shape.
func TestReaderOracleDeduplicatesVisibleInvocationsSharingAnID(t *testing.T) {
	conversation := plant(t, `{"version":3,"sessionId":"`+oracleSessionID+`","requests":[`+
		`{"message":{"text":"which file?"},"requestId":"r1","response":[`+
		`{"kind":"toolInvocationSerialized","toolId":"copilot_runInTerminal","toolCallId":"toolu_dup",`+
		`"presentation":"chat","toolSpecificData":{"kind":"terminal","command":"first"}},`+
		`{"kind":"toolInvocationSerialized","toolId":"copilot_runInTerminal","toolCallId":"toolu_dup",`+
		`"presentation":"chat","toolSpecificData":{"kind":"terminal","command":"second"}}]}]}`)
	_, _, callIDs, commands := facts(t, conversation)
	if want := []string{"toolu_dup"}; !slices.Equal(callIDs, want) {
		t.Errorf("call ids = %q, want the duplicate visible invocation deduplicated to %q", callIDs, want)
	}
	if want := []string{"first"}; !slices.Equal(commands, want) {
		t.Errorf("commands = %q, want the first invocation's own %q", commands, want)
	}
}

// TestReaderOracleJoinsAPlainResponsesTextParts pins the reader's answer for a markdown response split
// into parts: the parts are joined and trimmed, so an expectation that took one part alone would assert
// a fragment of the answer.
func TestReaderOracleJoinsAPlainResponsesTextParts(t *testing.T) {
	conversation := plant(t, `{"version":3,"sessionId":"`+oracleSessionID+`","requests":[`+
		`{"message":{"text":"and then?"},"requestId":"r1","response":[`+
		`{"value":"Four attempts, "},{"value":"and thirty seconds between them."}]}]}`)
	if len(conversation.Messages) != 2 {
		t.Fatalf("the read holds %d message(s), want the prompt and its answer", len(conversation.Messages))
	}
	if got, want := conversation.Messages[1].Content,
		"Four attempts, and thirty seconds between them."; got != want {
		t.Errorf("the answer = %q, want the response's parts joined as %q", got, want)
	}
	if calls := conversation.Messages[1].ToolCalls; len(calls) != 0 {
		t.Errorf("the answer carries %d call(s), want none", len(calls))
	}
}

const (
	visualStudioOracleSessionID = "7f3a9c21-5d64-4e18-9b07-2c6d8a4f1e35"
	visualStudioOracleEmptyID   = "2b8d4f60-3c17-4a95-8e21-6f0b9d5c7a43"
)

// readVisualStudio reads the committed Visual Studio Copilot trace through the same reader the command
// prints, with the provider pointed at the committed fixtures.
func readVisualStudio(t *testing.T, session string) (ccc.Conversation, error) {
	t.Helper()
	cfg, err := config.Default()
	if err != nil {
		t.Fatalf("building the default configuration: %v", err)
	}
	cfg.AgentDirs = map[parser.AgentType][]string{
		parser.AgentVSCopilot: {filepath.Join("..", "testdata", "fixtures", "visualstudio-copilot")},
	}
	cfg.DisabledAgents = nil
	return read(context.Background(), cfg, ccc.Ref{Provider: "visualstudio-copilot", ID: session})
}

// TestReaderOracleAnswersTheVisualStudioTrace pins the oracle's answer for goal 0017's transferable
// trace: two prompts, the four plain answers the chat spans recorded, and the two execute_tool calls with
// their arguments, all under the trace provider's own identity and no working directory.
func TestReaderOracleAnswersTheVisualStudioTrace(t *testing.T) {
	conversation, err := readVisualStudio(t, visualStudioOracleSessionID)
	if err != nil {
		t.Fatalf("reading the visualstudio-copilot trace: %v", err)
	}
	if conversation.Source.Provider != "visualstudio-copilot" ||
		conversation.Source.Agent != "Visual Studio Copilot" ||
		conversation.Source.Project != "visualstudio" {
		t.Errorf("source = %+v, want the trace provider's own identity", conversation.Source)
	}
	if conversation.Source.Cwd != "" {
		t.Errorf("the read records cwd %q, want the trace's own none", conversation.Source.Cwd)
	}
	prompts, answers, callIDs, commands := facts(t, conversation)
	if want := []string{
		"Which file holds the retry cap, and what is the cap?",
		"Run the retry tests and report the result.",
	}; !slices.Equal(prompts, want) {
		t.Errorf("prompts = %q, want %q", prompts, want)
	}
	if want := []string{
		"I'll read the retry policy first.",
		"The cap is `MaxBackoffSeconds = 30`, read from `src/Retry/RetryPolicy.cs`.",
		"Running the retry tests.",
		"Both retry tests pass: the cap and the attempt limit are asserted.",
	}; !slices.Equal(answers, want) {
		t.Errorf("plain answers = %q, want %q", answers, want)
	}
	if want := []string{"call_cap_read", "call_retry_tests"}; !slices.Equal(callIDs, want) {
		t.Errorf("call ids = %q, want %q", callIDs, want)
	}
	if want := []string{"",
		"dotnet test tests/Retry.Tests --filter FullyQualifiedName~RetryPolicy"}; !slices.Equal(commands, want) {
		t.Errorf("commands = %q, want the file read's none and the test run's own", commands)
	}
}

// TestReaderOracleWritesTheVisualStudioSourceIdentity pins the wire fields the native check reads for
// this source: the provider, the registry display name and the trace's project, so a renamed field here
// would leave the check asserting against a zero value rather than the reader's answer.
func TestReaderOracleWritesTheVisualStudioSourceIdentity(t *testing.T) {
	conversation, err := readVisualStudio(t, visualStudioOracleSessionID)
	if err != nil {
		t.Fatalf("reading the visualstudio-copilot trace: %v", err)
	}
	var buffer bytes.Buffer
	if err := writeDocument(&buffer, conversation); err != nil {
		t.Fatalf("writing the reader's document: %v", err)
	}
	var document struct {
		Source struct {
			Provider string `json:"provider"`
			Agent    string `json:"agent"`
			Project  string `json:"project"`
			Cwd      string `json:"cwd"`
		} `json:"source"`
		Messages []struct {
			Role      string `json:"role"`
			ToolCalls []struct {
				ToolUseID string `json:"tool_use_id"`
				InputJSON string `json:"input_json"`
			} `json:"tool_calls"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(buffer.Bytes(), &document); err != nil {
		t.Fatalf("the written document is not one JSON object: %v", err)
	}
	if document.Source.Provider != "visualstudio-copilot" ||
		document.Source.Agent != "Visual Studio Copilot" ||
		document.Source.Project != "visualstudio" || document.Source.Cwd != "" {
		t.Errorf("source = %+v, want the trace provider's own identity and no recorded cwd", document.Source)
	}
	if len(document.Messages) != 8 {
		t.Fatalf("the document holds %d message(s), want the trace's eight", len(document.Messages))
	}
	if calls := document.Messages[2].ToolCalls; len(calls) != 1 || calls[0].ToolUseID != "call_cap_read" {
		t.Errorf("message 2's calls = %+v, want the trace's own read call", calls)
	}
}

// TestReaderOracleRefusesAUsageOnlyTrace pins the contrasting answer the native check asserts: the
// provider resolves the trace and answers that it holds no conversation, so a check that expected a
// session would be asserting against an answer the reader never gave.
func TestReaderOracleRefusesAUsageOnlyTrace(t *testing.T) {
	_, err := readVisualStudio(t, visualStudioOracleEmptyID)
	if !errors.Is(err, ccc.ErrNoTransferableConversation) {
		t.Fatalf("reading the usage-only trace = %v, want ErrNoTransferableConversation", err)
	}
}
