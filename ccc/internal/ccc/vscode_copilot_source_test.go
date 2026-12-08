package ccc

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.kenn.io/agentsview/internal/config"
	"go.kenn.io/agentsview/internal/parser"
)

// The committed VS Code Copilot fixture, as the source direction reads it: three user turns of one
// workspace conversation, the first and third of which invoke a terminal tool. The first request holds a
// hidden invocation that shares its id with the visible one the editor rendered, and the third invokes a
// tool under the first request's own call id.
const (
	vscodeCopilotSourceSessionID = "aa11bb22-cc33-4dd4-ee55-ff6677889900"
	vscodeCopilotSourceWorkspace = "0a1b2c3d4e5f"
	vscodeCopilotSourceCallID    = "toolu_retry_cap"

	vscodeCopilotSourceCapQuestion   = "Which file holds the retry cap, and what is the cap?"
	vscodeCopilotSourceRetryFollowup = "And how many attempts does the policy allow?"
	vscodeCopilotSourceTestsQuestion = "Which test covers that cap?"
	vscodeCopilotSourceCapAnswer     = "The cap is `maxBackoffSeconds = 30`."
	vscodeCopilotSourceRetryAnswer   = "Four attempts, and thirty seconds of backoff between them."
	vscodeCopilotSourceTestsAnswer   = "The test asserts both limits."
	vscodeCopilotSourceCapCommand    = "grep -n maxBackoffSeconds internal/retry/config.go"
	vscodeCopilotSourceTestsCommand  = "grep -n maxAttempts internal/retry/policy_test.go"
	vscodeCopilotSourceCapFile       = "/home/user/code/example-api/internal/retry/config.go"
	vscodeCopilotSourceProject       = "example-api"
)

// vscodeCopilotSourceRef is the fixture as a reference: the provider's own identifier and the session id
// the document records.
var vscodeCopilotSourceRef = Ref{Provider: "vscode-copilot", ID: vscodeCopilotSourceSessionID}

// vscodeCopilotSourceConfig points the inherited providers at the committed fixtures (the VS Code one
// included) and the archive at a throw-away directory; a case that plants its own root overrides the
// provider's entry.
func vscodeCopilotSourceConfig(t *testing.T, root string) config.Config {
	t.Helper()
	cfg := fixtureConfig(t)
	if root == "" {
		return cfg
	}
	dirs := make(map[parser.AgentType][]string, len(cfg.AgentDirs)+1)
	for agent, roots := range cfg.AgentDirs {
		dirs[agent] = roots
	}
	dirs[parser.AgentVSCodeCopilot] = []string{root}
	cfg.AgentDirs = dirs
	return cfg
}

func readVSCodeCopilotSourceFixture(t *testing.T, cfg config.Config) Conversation {
	t.Helper()
	conversation, err := NewSourceReader(cfg).Read(context.Background(), vscodeCopilotSourceRef)
	if err != nil {
		t.Fatalf("reading the VS Code Copilot fixture: %v", err)
	}
	return conversation
}

// vscodeCopilotSourceDocument reads the committed document's own bytes: a case compares a read or a
// conversion with *these* bytes rather than with its own expectations of what the editor wrote.
func vscodeCopilotSourceDocument(t *testing.T) map[string]any {
	t.Helper()
	path := fixturePath(t, filepath.Join("vscode-copilot", "workspaceStorage", vscodeCopilotSourceWorkspace,
		"chatSessions", vscodeCopilotSourceSessionID+".json"))
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading the VS Code Copilot fixture %s: %v", path, err)
	}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.UseNumber()
	var document map[string]any
	if err := decoder.Decode(&document); err != nil {
		t.Fatalf("parsing the VS Code Copilot fixture %s: %v", path, err)
	}
	return document
}

// TestVSCodeCopilotSourceReadAnswersItsOwnProviderAndRecords pins the source half of goal 0016's route:
// the session is resolved by the inherited AgentsView provider from a configured root, the provider is
// the editor's own (`vscode-copilot`, display name `VSCode Copilot`, never the Copilot CLI's `copilot`),
// and the conversation is the read's own answer for the document -- including what the read does not
// establish: no record answers a dialogue projection, and the software's chat-session document records no
// working directory at all.
func TestVSCodeCopilotSourceReadAnswersItsOwnProviderAndRecords(t *testing.T) {
	conversation := readVSCodeCopilotSourceFixture(t, vscodeCopilotSourceConfig(t, ""))

	if conversation.Source.Provider != "vscode-copilot" {
		t.Errorf("provider = %q, want vscode-copilot", conversation.Source.Provider)
	}
	if conversation.Source.Agent != "VSCode Copilot" {
		t.Errorf("agent = %q, want the registry's own display name", conversation.Source.Agent)
	}
	if conversation.Source.SessionID != "vscode-copilot:"+vscodeCopilotSourceSessionID {
		t.Errorf("session id = %q", conversation.Source.SessionID)
	}
	if conversation.Source.Project != vscodeCopilotSourceProject {
		t.Errorf("project = %q, want the workspace manifest's own folder name %q",
			conversation.Source.Project, vscodeCopilotSourceProject)
	}
	if conversation.Source.Cwd != "" {
		t.Errorf("working directory = %q, want none: a chat-session document records a workspace, "+
			"not a directory", conversation.Source.Cwd)
	}
	wantPath := fixturePath(t, filepath.Join("vscode-copilot", "workspaceStorage",
		vscodeCopilotSourceWorkspace, "chatSessions", vscodeCopilotSourceSessionID+".json"))
	if conversation.Source.SourcePath != wantPath {
		t.Errorf("source path = %q, want the session document %q", conversation.Source.SourcePath, wantPath)
	}
	if conversation.Fidelity.ReadFrom != transcriptRead {
		t.Errorf("read_from = %q, want %q: this read is the provider's, not the archive's",
			conversation.Fidelity.ReadFrom, transcriptRead)
	}

	wantCounts := Counts{Messages: 6, UserMessages: 3, AssistantMessages: 3, ToolCalls: 2}
	if got := Summarize(conversation.Messages); got != wantCounts {
		t.Errorf("counts = %+v, want %+v", got, wantCounts)
	}
	for index, message := range conversation.Messages {
		if message.DialogueProjected || message.Dialogue != "" {
			t.Errorf("message %d answers a dialogue projection (%+v); this reader answers none",
				index, message)
		}
		if message.Thinking != "" {
			t.Errorf("message %d records a reasoning trace (%q); this reader records none", index,
				message.Thinking)
		}
	}

	questions := []string{vscodeCopilotSourceCapQuestion, vscodeCopilotSourceRetryFollowup,
		vscodeCopilotSourceTestsQuestion}
	for offset, want := range questions {
		if got := conversation.Messages[2*offset].Content; got != want {
			t.Errorf("user record %d = %q, want the document's own prompt %q", offset, got, want)
		}
	}
	if got := conversation.Messages[3].Content; got != vscodeCopilotSourceRetryAnswer {
		t.Errorf("the plain answer's text = %q, want the document's own words %q", got,
			vscodeCopilotSourceRetryAnswer)
	}

	// The hidden invocation shares its call id with the visible one, and the read answers one call: the
	// visible invocation the editor rendered. Two records carry the same id -- the second request invokes
	// a tool under the first request's own id -- and both travel as the separate calls they are.
	callSites := []struct {
		message int
		command string
	}{
		{1, vscodeCopilotSourceCapCommand},
		{5, vscodeCopilotSourceTestsCommand},
	}
	for _, site := range callSites {
		message := conversation.Messages[site.message]
		if len(message.ToolCalls) != 1 {
			t.Fatalf("record %d answers %d call(s), want the shared id's one visible invocation: %+v",
				site.message, len(message.ToolCalls), message.ToolCalls)
		}
		call := message.ToolCalls[0]
		if call.ToolUseID != vscodeCopilotSourceCallID || call.Name != "copilot_runInTerminal" {
			t.Errorf("record %d's call = %+v, want the document's own id and tool", site.message, call)
		}
		var input map[string]string
		if err := json.Unmarshal([]byte(call.InputJSON), &input); err != nil {
			t.Fatalf("parsing the recorded input of record %d: %v (%q)", site.message, err,
				call.InputJSON)
		}
		if input["command"] != site.command {
			t.Errorf("record %d's recorded command = %q, want the document's own %q", site.message,
				input["command"], site.command)
		}
	}

	// The mixed text/tool reference: the inline reference the editor rendered between two text parts is
	// part of the record's Content, which is why this conversion does not present that Content as the
	// model's words (dialogueOf answers unestablished for a record carrying calls).
	if !strings.Contains(conversation.Messages[1].Content, vscodeCopilotSourceCapFile) {
		t.Errorf("the first answer's Content does not hold the inline reference %q: %q",
			vscodeCopilotSourceCapFile, conversation.Messages[1].Content)
	}
}

// containsAll reports whether every needle occurs in text; it exists so the rendering assertion above
// reads as one statement about the reader's Content rather than three.
func containsAll(text string, needles ...string) bool {
	for _, needle := range needles {
		if !strings.Contains(text, needle) {
			return false
		}
	}
	return true
}

// TestVSCodeCopilotSourceResolvesByItsOwnPath pins the discovery half: the provider is one this reader's
// configuration names, and a caller holding only the document the editor wrote resolves the same session
// through the provider's own find path rather than through a path this build parsed itself.
func TestVSCodeCopilotSourceResolvesByItsOwnPath(t *testing.T) {
	cfg := vscodeCopilotSourceConfig(t, "")
	if !slices.Contains(NewSourceReader(cfg).Providers(), "vscode-copilot") {
		t.Fatalf("the reader's provider list does not name the editor's provider: %v",
			NewSourceReader(cfg).Providers())
	}
	byID := readVSCodeCopilotSourceFixture(t, cfg)
	path := fixturePath(t, filepath.Join("vscode-copilot", "workspaceStorage",
		vscodeCopilotSourceWorkspace, "chatSessions", vscodeCopilotSourceSessionID+".json"))
	byPath, err := NewSourceReader(cfg).Read(context.Background(), Ref{
		Provider: "vscode-copilot", ID: path})
	if err != nil {
		t.Fatalf("reading by the document's own path: %v", err)
	}
	if byPath.Source.SessionID != byID.Source.SessionID {
		t.Errorf("the path names %q, want the document's own %q", byPath.Source.SessionID,
			byID.Source.SessionID)
	}
	if got, want := Summarize(byPath.Messages), Summarize(byID.Messages); got != want {
		t.Errorf("the path's conversation counts = %+v, want the id's own %+v", got, want)
	}
}

// TestVSCodeCopilotSourceJSONLOperationLogReadsTheSameConversation pins the growing form of the same
// source: VS Code records a live session as an operation log (a snapshot, then property sets and array
// pushes), and the inherited provider reconstructs it. The log here grows the first request's response
// array in two pushes, which is the shape a still-growing session takes, and the read must answer the
// same conversation as the committed document.
func TestVSCodeCopilotSourceJSONLOperationLogReadsTheSameConversation(t *testing.T) {
	document := vscodeCopilotSourceDocument(t)
	root := t.TempDir()
	chatDir := filepath.Join(root, "workspaceStorage", vscodeCopilotSourceWorkspace, "chatSessions")
	if err := os.MkdirAll(chatDir, 0o755); err != nil {
		t.Fatalf("creating the chatSessions directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "workspaceStorage", vscodeCopilotSourceWorkspace,
		"workspace.json"), []byte(`{"folder":"file:///home/user/code/example-api"}`), 0o644); err != nil {
		t.Fatalf("writing the workspace manifest: %v", err)
	}
	requests, ok := document["requests"].([]any)
	if !ok || len(requests) != 3 {
		t.Fatalf("the committed document holds %d request(s), want three", len(requests))
	}
	snapshot := make(map[string]any, len(document))
	for key, value := range document {
		snapshot[key] = value
	}
	snapshot["requests"] = []any{}

	first := requests[0].(map[string]any)
	firstResponse := first["response"].([]any)
	firstWithoutResponse := make(map[string]any, len(first))
	for key, value := range first {
		firstWithoutResponse[key] = value
	}
	firstWithoutResponse["response"] = []any{}

	ops := []map[string]any{
		{"kind": 0, "v": snapshot},
		{"kind": 1, "k": []any{"lastMessageDate"}, "v": document["lastMessageDate"]},
		{"kind": 2, "k": []any{"requests"}, "v": []any{firstWithoutResponse}},
		{"kind": 2, "k": []any{"requests", 0, "response"}, "v": firstResponse[:3]},
		{"kind": 2, "k": []any{"requests", 0, "response"}, "v": firstResponse[3:]},
		{"kind": 2, "k": []any{"requests"}, "v": requests[1:]},
	}
	var log strings.Builder
	for _, op := range ops {
		encoded, err := json.Marshal(op)
		if err != nil {
			t.Fatalf("encoding an operation: %v", err)
		}
		log.Write(encoded)
		log.WriteString("\n")
	}
	logPath := filepath.Join(chatDir, vscodeCopilotSourceSessionID+".jsonl")
	if err := os.WriteFile(logPath, []byte(log.String()), 0o644); err != nil {
		t.Fatalf("writing the operation log: %v", err)
	}

	fromLog := readVSCodeCopilotSourceFixture(t, vscodeCopilotSourceConfig(t, root))
	fromDocument := readVSCodeCopilotSourceFixture(t, vscodeCopilotSourceConfig(t, ""))

	if fromLog.Source.SourcePath != logPath {
		t.Errorf("the read resolved %q, want the operation log %q", fromLog.Source.SourcePath, logPath)
	}
	if got, want := Summarize(fromLog.Messages), Summarize(fromDocument.Messages); got != want {
		t.Errorf("the reconstructed counts = %+v, want the document's own %+v", got, want)
	}
	if len(fromLog.Messages) != len(fromDocument.Messages) {
		t.Fatalf("the reconstructed log answers %d message(s), want the document's %d",
			len(fromLog.Messages), len(fromDocument.Messages))
	}
	for index := range fromDocument.Messages {
		want, got := fromDocument.Messages[index], fromLog.Messages[index]
		if got.Role != want.Role || got.Content != want.Content || got.Ordinal != want.Ordinal {
			t.Errorf("record %d = (%s, %q), want the document's own (%s, %q)", index, got.Role,
				got.Content, want.Role, want.Content)
		}
		if len(got.ToolCalls) != len(want.ToolCalls) {
			t.Fatalf("record %d carries %d call(s), want %d", index, len(got.ToolCalls),
				len(want.ToolCalls))
		}
		for call := range want.ToolCalls {
			if got.ToolCalls[call] != want.ToolCalls[call] {
				t.Errorf("record %d's call %d = %+v, want %+v", index, call,
					got.ToolCalls[call], want.ToolCalls[call])
			}
		}
	}
}

// TestVSCodeCopilotSourceContinuesIntoCodexWithItsOwnEvidence pins the goal's own clause end to end
// without the harness: the session converts into a Codex rollout, the installed file's own records hold
// the prompts, the plain answer and both calls in the read's order, the directory the conversion recorded
// is the caller's own, and every omission is counted. It reads the *installed file* for the written
// values and the *committed document* for the expected ones.
func TestVSCodeCopilotSourceContinuesIntoCodexWithItsOwnEvidence(t *testing.T) {
	workingDir := t.TempDir()
	cfg := vscodeCopilotSourceConfig(t, "")
	fixtureRootDir := filepath.Join(fixtureRoot(t), "vscode-copilot")
	before := hashTree(t, fixtureRootDir)

	home := t.TempDir()
	result, err := Continue(context.Background(), ContinueOptions{
		Ref:          vscodeCopilotSourceRef,
		Target:       TargetCodex,
		Config:       cfg,
		TargetHome:   home,
		TargetBinary: missingTargetBinary,
		WorkingDir:   workingDir,
	})
	if err != nil {
		t.Fatalf("continuing %s into codex: %v", vscodeCopilotSourceRef.ID, err)
	}
	if result.Conversion.State != ConversionStateConverted {
		t.Fatalf("conversion = %+v, want the conversation converted", result.Conversion)
	}
	wantCarried := Carried{Messages: 4, UserMessages: 3, AssistantMessages: 1, ToolCalls: 2, Turns: 3}
	carried := result.Conversion.Carried
	carried.Bytes = 0
	if carried != wantCarried {
		t.Errorf("carried = %+v, want %+v", result.Conversion.Carried, wantCarried)
	}
	if result.Conversion.Carried.Bytes <= 0 {
		t.Error("the conversion reports no bytes")
	}

	// The two assistant records that carry calls lose their text: the reader renders the calls into
	// Content, so which bytes the model wrote is not established and the conversion writes the calls
	// only. Every text it does write is the reader's Content rather than a source projection.
	unresolved := lossCount(t, result.Conversion.Losses, "unresolved_dialogue")
	if unresolved.Disposition != DispositionOmitted || unresolved.Count != 2 {
		t.Errorf("unresolved_dialogue = %+v, want the two tool-bearing answers omitted", unresolved)
	}
	unprojected := lossCount(t, result.Conversion.Losses, "unprojected_dialogue")
	if unprojected.Disposition != DispositionCarriedWithCaveat ||
		unprojected.Count != result.Conversion.Carried.Messages {
		t.Errorf("unprojected_dialogue = %+v, want every carried message (%d)", unprojected,
			result.Conversion.Carried.Messages)
	}
	repeated := lossCount(t, result.Conversion.Losses, "repeated_tool_ids")
	if repeated.Disposition != DispositionCarriedWithCaveat || repeated.Count != 1 {
		t.Errorf("repeated_tool_ids = %+v, want the second request's reuse of the first's id", repeated)
	}
	cwd := lossCount(t, result.Conversion.Losses, "session_cwd")
	if cwd.Disposition != DispositionCarriedWithCaveat || cwd.Count != 1 {
		t.Errorf("session_cwd = %+v, want the directory the conversion recorded reported as its own",
			cwd)
	}
	if result.TargetSession.Cwd != workingDir {
		t.Errorf("target cwd = %q, want the caller's directory %q", result.TargetSession.Cwd, workingDir)
	}
	if result.Verification.Structure.State != VerificationStateVerified {
		t.Fatalf("structure = %+v, want the installed session read back as written",
			result.Verification.Structure)
	}
	if result.Verification.Structure.ReadBack.ToolCalls != 2 ||
		result.Verification.Structure.ReadBack.UserMessages != 3 {
		t.Errorf("read-back = %+v, want the two calls and three prompts carried",
			result.Verification.Structure.ReadBack)
	}

	records := installedRecords(t, result.TargetSession.Path)
	if len(records) == 0 || records[0]["type"] != "session_meta" {
		t.Fatalf("the installed rollout does not start with session metadata: %v", records)
	}
	meta, _ := records[0]["payload"].(map[string]any)
	if meta["cwd"] != workingDir {
		t.Errorf("session_meta.cwd = %v, want the caller's directory %q", meta["cwd"], workingDir)
	}

	var texts, callIDs, arguments []string
	for _, record := range records {
		payload, ok := record["payload"].(map[string]any)
		if !ok {
			continue
		}
		switch payload["type"] {
		case "message":
			collectTexts(&texts, payload["content"])
		case "function_call":
			callID, _ := payload["call_id"].(string)
			callIDs = append(callIDs, callID)
			input, _ := payload["arguments"].(string)
			arguments = append(arguments, input)
		}
	}
	for _, want := range []string{vscodeCopilotSourceCapQuestion, vscodeCopilotSourceRetryFollowup,
		vscodeCopilotSourceTestsQuestion, vscodeCopilotSourceRetryAnswer} {
		if !slices.Contains(texts, want) {
			t.Errorf("the installed file does not hold %q: %v", want, texts)
		}
	}
	if slices.Contains(texts, vscodeCopilotSourceCapAnswer) ||
		slices.Contains(texts, vscodeCopilotSourceTestsAnswer) {
		t.Errorf("the installed file presents the reader's rendering as the model's words: %v", texts)
	}
	if len(callIDs) != 2 || callIDs[0] != vscodeCopilotSourceCallID || callIDs[1] != callIDs[0] {
		t.Errorf("the installed file's call ids = %v, want the document's own id twice", callIDs)
	}
	for offset, want := range []string{vscodeCopilotSourceCapCommand, vscodeCopilotSourceTestsCommand} {
		if offset >= len(arguments) || !containsAll(arguments[offset], want) {
			t.Errorf("call %d's written arguments = %v, want the document's own command %q", offset,
				arguments, want)
		}
	}

	after := hashTree(t, fixtureRootDir)
	if len(after) != len(before) {
		t.Fatalf("the source tree holds %d file(s) after the conversion, want %d: %v", len(after),
			len(before), after)
	}
	for path, digest := range before {
		if after[path] != digest {
			t.Errorf("the source's %s moved: %s -> %s", path, digest, after[path])
		}
	}
}

// TestVSCodeCopilotSourceRefusesWithoutADirectoryToRecord pins the one input the route needs beyond the
// source: a Codex rollout's metadata always records a working directory, so a conversion of a source that
// records none and was given no caller directory refuses before a file exists.
func TestVSCodeCopilotSourceRefusesWithoutADirectoryToRecord(t *testing.T) {
	home := t.TempDir()
	result, err := Continue(context.Background(), ContinueOptions{
		Ref:          vscodeCopilotSourceRef,
		Target:       TargetCodex,
		Config:       vscodeCopilotSourceConfig(t, ""),
		TargetHome:   home,
		TargetBinary: missingTargetBinary,
	})
	if !errors.Is(err, ErrNoTargetCwd) {
		t.Fatalf("error = %v, want ErrNoTargetCwd", err)
	}
	if result.Conversion.State == ConversionStateConverted {
		t.Errorf("conversion = %+v, want no conversion reported", result.Conversion)
	}
	entries, readErr := os.ReadDir(filepath.Join(home, "sessions"))
	if readErr == nil && len(entries) != 0 {
		t.Errorf("the target home holds %d session entr(y/ies) after a refused conversion", len(entries))
	}
}
