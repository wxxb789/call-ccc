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

// The committed Visual Studio Copilot trace fixtures, as the source direction reads them. The first
// records one conversation: two user turns, each a call-producing chat step, the execute_tool span that
// ran the call, and the chat step that answered once the tool returned. The second records the same
// provider's token usage for one conversation and no prompt, response or tool at all.
const (
	visualStudioCopilotSessionID          = "7f3a9c21-5d64-4e18-9b07-2c6d8a4f1e35"
	visualStudioCopilotUsageOnlySessionID = "2b8d4f60-3c17-4a95-8e21-6f0b9d5c7a43"
	visualStudioCopilotTraceFile          = "20261209T081500_5f2c8a1e_VSGitHubCopilot_traces.jsonl"
	visualStudioCopilotUsageTraceFile     = "20261209T083000_9d4e7b02_VSGitHubCopilot_traces.jsonl"

	visualStudioCopilotCapQuestion  = "Which file holds the retry cap, and what is the cap?"
	visualStudioCopilotReadLead     = "I'll read the retry policy first."
	visualStudioCopilotCapAnswer    = "The cap is `MaxBackoffSeconds = 30`, read from `src/Retry/RetryPolicy.cs`."
	visualStudioCopilotTestsRequest = "Run the retry tests and report the result."
	visualStudioCopilotTestsLead    = "Running the retry tests."
	visualStudioCopilotTestsAnswer  = "Both retry tests pass: the cap and the attempt limit are asserted."
	visualStudioCopilotCapCallID    = "call_cap_read"
	visualStudioCopilotTestsCallID  = "call_retry_tests"
	visualStudioCopilotCapFile      = "src/Retry/RetryPolicy.cs"
	visualStudioCopilotTestsCommand = "dotnet test tests/Retry.Tests --filter FullyQualifiedName~RetryPolicy"
	visualStudioCopilotCapResult    = "MaxBackoffSeconds = 30"
	visualStudioCopilotTestsResult  = "Passed! - Failed: 0, Passed: 2, Skipped: 0"
	visualStudioCopilotProject      = "visualstudio"
)

var visualStudioCopilotSourceRef = Ref{Provider: "visualstudio-copilot", ID: visualStudioCopilotSessionID}

var visualStudioCopilotUsageOnlyRef = Ref{Provider: "visualstudio-copilot", ID: visualStudioCopilotUsageOnlySessionID}

func visualStudioCopilotSourceConfig(t *testing.T, root string) config.Config {
	t.Helper()
	cfg := fixtureConfig(t)
	if root != "" {
		cfg.AgentDirs[parser.AgentVSCopilot] = []string{root}
	}
	return cfg
}

func readVisualStudioCopilotSourceFixture(t *testing.T, cfg config.Config, ref Ref) Conversation {
	t.Helper()
	conversation, err := NewSourceReader(cfg).Read(context.Background(), ref)
	if err != nil {
		t.Fatalf("reading %s:%s: %v", ref.Provider, ref.ID, err)
	}
	return conversation
}

func visualStudioCopilotTracePath(t *testing.T, name string) string {
	t.Helper()
	return fixturePath(t, filepath.Join("visualstudio-copilot", name))
}

// visualStudioCopilotSpanAttributes decodes the committed trace's own lines into one attribute map per
// span, string values only. It is how a case asks whether the read's text is in the file, without
// deciding any of the provider's own semantics: the reader is still the only thing that builds a
// conversation.
func visualStudioCopilotSpanAttributes(t *testing.T, path string) []map[string]string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading the trace %s: %v", path, err)
	}
	var spans []map[string]string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var document map[string]any
		decoder := json.NewDecoder(strings.NewReader(line))
		decoder.UseNumber()
		if err := decoder.Decode(&document); err != nil {
			t.Fatalf("parsing a trace line of %s: %v", path, err)
		}
		for _, resource := range document["resourceSpans"].([]any) {
			for _, scope := range resource.(map[string]any)["scopeSpans"].([]any) {
				for _, raw := range scope.(map[string]any)["spans"].([]any) {
					attrs := map[string]string{}
					for _, attribute := range raw.(map[string]any)["attributes"].([]any) {
						entry := attribute.(map[string]any)
						for _, value := range entry["value"].(map[string]any) {
							if text, ok := value.(string); ok {
								attrs[entry["key"].(string)] = text
							}
						}
					}
					spans = append(spans, attrs)
				}
			}
		}
	}
	return spans
}

// TestVisualStudioCopilotSourceReadAnswersItsOwnProviderAndRecords pins goal 0017's source half: the
// session is resolved by the inherited AgentsView provider from a configured trace root, its identity is
// Visual Studio Copilot's own, and the conversation is the read's own answer for the trace -- both user
// prompts, every recorded plain answer, and both calls with the result each execute_tool span recorded.
// A trace records no working directory, so the read records none.
func TestVisualStudioCopilotSourceReadAnswersItsOwnProviderAndRecords(t *testing.T) {
	conversation := readVisualStudioCopilotSourceFixture(t, visualStudioCopilotSourceConfig(t, ""),
		visualStudioCopilotSourceRef)

	if conversation.Source.Provider != "visualstudio-copilot" {
		t.Errorf("provider = %q, want visualstudio-copilot", conversation.Source.Provider)
	}
	if conversation.Source.Agent != "Visual Studio Copilot" {
		t.Errorf("agent = %q, want the registry's own display name", conversation.Source.Agent)
	}
	if conversation.Source.SessionID != "visualstudio-copilot:"+visualStudioCopilotSessionID {
		t.Errorf("session id = %q", conversation.Source.SessionID)
	}
	if conversation.Source.Project != visualStudioCopilotProject {
		t.Errorf("project = %q, want the provider's own project hint %q",
			conversation.Source.Project, visualStudioCopilotProject)
	}
	if conversation.Source.Cwd != "" {
		t.Errorf("working directory = %q, want none: a trace records no directory", conversation.Source.Cwd)
	}
	if !strings.HasSuffix(conversation.Source.SourcePath, "#"+visualStudioCopilotSessionID) {
		t.Errorf("source path = %q, want the conversation's virtual member path", conversation.Source.SourcePath)
	}
	if conversation.Fidelity.ReadFrom != transcriptRead {
		t.Errorf("read_from = %q, want %q", conversation.Fidelity.ReadFrom, transcriptRead)
	}

	wantCounts := Counts{Messages: 8, UserMessages: 2, AssistantMessages: 6, ToolCalls: 2, ToolResults: 2}
	if got := Summarize(conversation.Messages); got != wantCounts {
		t.Errorf("counts = %+v, want %+v", got, wantCounts)
	}
	for index, message := range conversation.Messages {
		if message.DialogueProjected || message.Dialogue != "" {
			t.Errorf("message %d answers a dialogue projection (%+v); this reader answers none", index, message)
		}
		if message.Thinking != "" {
			t.Errorf("message %d records a reasoning trace (%q); this reader records none", index, message.Thinking)
		}
	}

	if got := conversation.Messages[0].Content; got != visualStudioCopilotCapQuestion {
		t.Errorf("the first prompt = %q, want the span's own %q", got, visualStudioCopilotCapQuestion)
	}
	if got := conversation.Messages[4].Content; got != visualStudioCopilotTestsRequest {
		t.Errorf("the second prompt = %q, want the span's own %q", got, visualStudioCopilotTestsRequest)
	}
	wantAnswers := map[int]string{
		1: visualStudioCopilotReadLead,
		3: visualStudioCopilotCapAnswer,
		5: visualStudioCopilotTestsLead,
		7: visualStudioCopilotTestsAnswer,
	}
	for index, want := range wantAnswers {
		if got := conversation.Messages[index].Content; got != want {
			t.Errorf("record %d = %q, want the span's own words %q", index, got, want)
		}
	}

	wantCalls := []struct {
		message int
		callID  string
		tool    string
		command string
	}{
		{2, visualStudioCopilotCapCallID, "get_file", visualStudioCopilotCapFile},
		{6, visualStudioCopilotTestsCallID, "run_command_in_terminal", visualStudioCopilotTestsCommand},
	}
	for _, site := range wantCalls {
		message := conversation.Messages[site.message]
		if len(message.ToolCalls) != 1 {
			t.Fatalf("record %d answers %d call(s), want one: %+v", site.message, len(message.ToolCalls),
				message.ToolCalls)
		}
		call := message.ToolCalls[0]
		if call.ToolUseID != site.callID || call.Name != site.tool {
			t.Errorf("record %d's call = %+v, want the span's own id and tool", site.message, call)
		}
		if !strings.Contains(call.InputJSON, site.command) {
			t.Errorf("record %d's input = %q, want the span's own %q", site.message, call.InputJSON,
				site.command)
		}
		if len(message.ToolResults) != 1 {
			t.Fatalf("record %d answers %d result(s), want the execute_tool span's one", site.message,
				len(message.ToolResults))
		}
		result := message.ToolResults[0]
		if result.ToolUseID != site.callID || result.Status != "completed" ||
			result.Source != "visualstudio-copilot" {
			t.Errorf("record %d's result = %+v, want the span's call id and completed status",
				site.message, result)
		}
	}
	if got := conversation.Messages[2].ToolResults[0].ContentRaw; !strings.Contains(got,
		visualStudioCopilotCapResult) {
		t.Errorf("the file read's result = %q, want the span's own %q", got, visualStudioCopilotCapResult)
	}
	if got := conversation.Messages[6].ToolResults[0].ContentRaw; got != visualStudioCopilotTestsResult {
		t.Errorf("the test run's result = %q, want the span's own %q", got, visualStudioCopilotTestsResult)
	}
}

// TestVisualStudioCopilotSourceRecordsOnlyObservedSpanEvidence pins the goal's traceability clause
// against the committed trace's own bytes: every text-only record the read answers is in a span's
// recorded prompt or response, every call is a span's own call id and argument, and every result holds
// the text the execute_tool span recorded. No record's text is a summary of span metadata or a count.
func TestVisualStudioCopilotSourceRecordsOnlyObservedSpanEvidence(t *testing.T) {
	conversation := readVisualStudioCopilotSourceFixture(t, visualStudioCopilotSourceConfig(t, ""),
		visualStudioCopilotSourceRef)
	spans := visualStudioCopilotSpanAttributes(t, visualStudioCopilotTracePath(t, visualStudioCopilotTraceFile))
	if len(spans) == 0 {
		t.Fatal("the committed trace holds no span")
	}

	var recordedText []string
	byCallID := map[string]map[string]string{}
	for _, attrs := range spans {
		for _, key := range []string{"gen_ai.input.messages", "gen_ai.output.messages"} {
			if attrs[key] != "" {
				recordedText = append(recordedText, attrs[key])
			}
		}
		if attrs["gen_ai.tool.call.id"] != "" {
			byCallID[attrs["gen_ai.tool.call.id"]] = attrs
		}
	}
	if len(recordedText) == 0 {
		t.Fatal("the committed trace records no prompt or response message")
	}
	if len(byCallID) != 2 {
		t.Fatalf("the committed trace records %d tool call(s), want the two the read answers", len(byCallID))
	}

	textRecords := 0
	for index, message := range conversation.Messages {
		if len(message.ToolCalls) > 0 {
			continue
		}
		textRecords++
		traced := false
		for _, recorded := range recordedText {
			if strings.Contains(recorded, message.Content) {
				traced = true
				break
			}
		}
		if !traced {
			t.Errorf("record %d's text %q is in no span's recorded prompt or response", index,
				message.Content)
		}
	}
	if textRecords != 6 {
		t.Errorf("the read answers %d text-only record(s), want the trace's six", textRecords)
	}

	for _, message := range conversation.Messages {
		for _, call := range message.ToolCalls {
			attrs, ok := byCallID[call.ToolUseID]
			if !ok {
				t.Errorf("call %q answers no span's recorded call id", call.ToolUseID)
				continue
			}
			if attrs["gen_ai.tool.name"] != call.Name {
				t.Errorf("call %q reads tool %q, want the span's own %q", call.ToolUseID, call.Name,
					attrs["gen_ai.tool.name"])
			}
			arguments := attrs["gen_ai.tool.call.arguments"]
			value := ""
			for _, candidate := range []string{visualStudioCopilotCapFile, visualStudioCopilotTestsCommand} {
				if strings.Contains(arguments, candidate) {
					value = candidate
				}
			}
			if value == "" || !strings.Contains(call.InputJSON, value) {
				t.Errorf("call %q's input = %q, want the span's own argument %q", call.ToolUseID,
					call.InputJSON, arguments)
			}
			for _, result := range message.ToolResults {
				if result.ToolUseID == call.ToolUseID &&
					!recordedJSONHolds(attrs["gen_ai.tool.call.result"], result.ContentRaw) {
					t.Errorf("call %q's result %q is not the span's recorded result %q", call.ToolUseID,
						result.ContentRaw, attrs["gen_ai.tool.call.result"])
				}
			}
		}
	}
}

// recordedJSONHolds reports whether one string value of a recorded JSON document is text: a result
// attribute is JSON, so a comparison against its escaped bytes would fail on a newline rather than on a
// value the span did not record.
func recordedJSONHolds(raw, text string) bool {
	var decoded any
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return strings.Contains(raw, text)
	}
	var values []string
	var walk func(any)
	walk = func(value any) {
		switch typed := value.(type) {
		case string:
			values = append(values, typed)
		case []any:
			for _, item := range typed {
				walk(item)
			}
		case map[string]any:
			for _, item := range typed {
				walk(item)
			}
		}
	}
	walk(decoded)
	for _, value := range values {
		if strings.Contains(value, text) {
			return true
		}
	}
	return false
}

// TestVisualStudioCopilotKeepsTheThreeCopilotSourcesDistinct pins the goal's identity clause: the trace
// provider is Visual Studio Copilot's own, consistently different from VS Code Copilot and the GitHub
// Copilot CLI in provider id, display name and session identity, and this build writes none of the three
// as a target.
func TestVisualStudioCopilotKeepsTheThreeCopilotSourcesDistinct(t *testing.T) {
	reader := NewSourceReader(visualStudioCopilotSourceConfig(t, ""))
	providers := []struct{ id, label string }{
		{"visualstudio-copilot", "Visual Studio Copilot"},
		{"vscode-copilot", "VSCode Copilot"},
		{"copilot", "Copilot"},
	}
	seen := map[string]string{}
	for _, provider := range providers {
		label, ok := reader.AgentLabel(provider.id)
		if !ok || label != provider.label {
			t.Errorf("agent label of %q = (%q, %v), want %q", provider.id, label, ok, provider.label)
		}
		if other, duplicate := seen[label]; duplicate {
			t.Errorf("providers %q and %q share the display name %q", other, provider.id, label)
		}
		seen[label] = provider.id
	}
	for _, target := range Targets() {
		if target == "visualstudio-copilot" || target == "vscode-copilot" || target == "copilot" {
			t.Errorf("this build lists %q as a target it writes", target)
		}
	}
	_, err := Continue(context.Background(), ContinueOptions{
		Ref:        visualStudioCopilotSourceRef,
		Target:     "visualstudio-copilot",
		Config:     visualStudioCopilotSourceConfig(t, ""),
		TargetHome: t.TempDir(),
	})
	if !errors.Is(err, ErrUnsupportedTarget) {
		t.Fatalf("--to visualstudio-copilot = %v, want ErrUnsupportedTarget", err)
	}
	if !strings.Contains(err.Error(), "visualstudio-copilot") {
		t.Errorf("the refusal %q does not name the target that was asked for", err)
	}
}

// TestVisualStudioCopilotSourceResolvesByItsOwnTracePath pins the discovery half: a caller holding only
// the trace file the extension wrote resolves the same conversation through the provider's own path
// handling, and a trace that records no conversation answers the transferable-conversation refusal by
// its path too.
func TestVisualStudioCopilotSourceResolvesByItsOwnTracePath(t *testing.T) {
	cfg := visualStudioCopilotSourceConfig(t, "")
	want := readVisualStudioCopilotSourceFixture(t, cfg, visualStudioCopilotSourceRef)
	byPath, err := NewSourceReader(cfg).Read(context.Background(), Ref{
		Provider: "visualstudio-copilot", ID: visualStudioCopilotTracePath(t, visualStudioCopilotTraceFile)})
	if err != nil {
		t.Fatalf("reading by the trace's own path: %v", err)
	}
	if byPath.Source.SessionID != want.Source.SessionID {
		t.Errorf("the path names %q, want the trace's own %q", byPath.Source.SessionID,
			want.Source.SessionID)
	}
	if got, wantCounts := Summarize(byPath.Messages), Summarize(want.Messages); got != wantCounts {
		t.Errorf("the path's conversation counts = %+v, want the id's own %+v", got, wantCounts)
	}

	_, err = NewSourceReader(cfg).Read(context.Background(), Ref{
		Provider: "visualstudio-copilot",
		ID:       visualStudioCopilotTracePath(t, visualStudioCopilotUsageTraceFile)})
	if !errors.Is(err, ErrNoTransferableConversation) || !errors.Is(err, ErrNotFound) {
		t.Fatalf("the usage-only trace by its path = %v, want the transferable-conversation refusal", err)
	}
}

// TestVisualStudioCopilotSourceContinuesIntoCodexWithItsOwnEvidence pins the goal's end-to-end clause
// without the harness: the trace's conversation converts into a Codex rollout, the installed file's own
// records hold every recorded prompt, plain answer, call and result in the read's order, the directory
// the conversion recorded is the caller's own, and every omission is counted. It reads the installed
// file for the written values and the committed trace for the expected ones.
func TestVisualStudioCopilotSourceContinuesIntoCodexWithItsOwnEvidence(t *testing.T) {
	workingDir := t.TempDir()
	cfg := visualStudioCopilotSourceConfig(t, "")
	fixtureRootDir := filepath.Join(fixtureRoot(t), "visualstudio-copilot")
	before := hashTree(t, fixtureRootDir)

	home := t.TempDir()
	result, err := Continue(context.Background(), ContinueOptions{
		Ref:          visualStudioCopilotSourceRef,
		Target:       TargetCodex,
		Config:       cfg,
		TargetHome:   home,
		TargetBinary: missingTargetBinary,
		WorkingDir:   workingDir,
	})
	if err != nil {
		t.Fatalf("continuing %s into codex: %v", visualStudioCopilotSourceRef.ID, err)
	}
	if result.Conversion.State != ConversionStateConverted {
		t.Fatalf("conversion = %+v, want the conversation converted", result.Conversion)
	}
	wantCarried := Carried{Messages: 6, UserMessages: 2, AssistantMessages: 4, ToolCalls: 2,
		ToolResults: 2, Turns: 2}
	carried := result.Conversion.Carried
	carried.Bytes = 0
	if carried != wantCarried {
		t.Errorf("carried = %+v, want %+v", result.Conversion.Carried, wantCarried)
	}
	if result.Conversion.Carried.Bytes <= 0 {
		t.Error("the conversion reports no bytes")
	}

	// The reader renders a tool span's call into Content, so which bytes the model wrote is not
	// established there and the conversion writes the call and its result only.
	unresolved := lossCount(t, result.Conversion.Losses, "unresolved_dialogue")
	if unresolved.Disposition != DispositionOmitted || unresolved.Count != 2 {
		t.Errorf("unresolved_dialogue = %+v, want the two tool-bearing records omitted", unresolved)
	}
	unprojected := lossCount(t, result.Conversion.Losses, "unprojected_dialogue")
	if unprojected.Disposition != DispositionCarriedWithCaveat ||
		unprojected.Count != result.Conversion.Carried.Messages {
		t.Errorf("unprojected_dialogue = %+v, want every carried message (%d)", unprojected,
			result.Conversion.Carried.Messages)
	}
	cwd := lossCount(t, result.Conversion.Losses, "session_cwd")
	if cwd.Disposition != DispositionCarriedWithCaveat || cwd.Count != 1 {
		t.Errorf("session_cwd = %+v, want the directory the conversion recorded reported as its own", cwd)
	}
	if result.TargetSession.Cwd != workingDir {
		t.Errorf("target cwd = %q, want the caller's directory %q", result.TargetSession.Cwd, workingDir)
	}

	// The source is one member of a trace file that holds every conversation's spans: no file holds this
	// member's own bytes, so the boundary is disclosed as not taken and the source check cannot compare
	// a digest.
	if result.Source == nil || result.Source.Boundary == nil {
		t.Fatalf("the report holds no source boundary: %+v", result.Source)
	}
	if result.Source.Boundary.State != SourceBoundaryNotTaken ||
		!strings.Contains(result.Source.Boundary.Detail, visualStudioCopilotSessionID) ||
		!strings.Contains(result.Source.Boundary.Detail, "container") {
		t.Errorf("boundary = %+v, want the container-member boundary not taken", result.Source.Boundary)
	}
	if result.Installation.SourceCheckState != SourceCheckNotVerified {
		t.Errorf("source check = %q, want %q: the trace holds every member's bytes",
			result.Installation.SourceCheckState, SourceCheckNotVerified)
	}

	if result.Verification.Structure.State != VerificationStateVerified {
		t.Fatalf("structure = %+v, want the installed session read back as written",
			result.Verification.Structure)
	}
	if readBack := result.Verification.Structure.ReadBack; readBack.ToolCalls != 2 ||
		readBack.UserMessages != 2 || readBack.ToolResults != 2 {
		t.Errorf("read-back = %+v, want the two prompts, two calls and two results carried", readBack)
	}

	records := installedRecords(t, result.TargetSession.Path)
	if len(records) == 0 || records[0]["type"] != "session_meta" {
		t.Fatalf("the installed rollout does not start with session metadata: %v", records)
	}
	meta, _ := records[0]["payload"].(map[string]any)
	if meta["cwd"] != workingDir {
		t.Errorf("session_meta.cwd = %v, want the caller's directory %q", meta["cwd"], workingDir)
	}

	var texts, callIDs, arguments, outputs []string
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
		case "function_call_output":
			output, _ := payload["output"].(string)
			outputs = append(outputs, output)
		}
	}
	for _, want := range []string{
		visualStudioCopilotCapQuestion, visualStudioCopilotReadLead, visualStudioCopilotCapAnswer,
		visualStudioCopilotTestsRequest, visualStudioCopilotTestsLead, visualStudioCopilotTestsAnswer,
	} {
		if !slices.Contains(texts, want) {
			t.Errorf("the installed file does not hold %q: %v", want, texts)
		}
	}
	for _, rendering := range []string{"[Read: get_file]", "[Bash: run_command_in_terminal]"} {
		if slices.Contains(texts, rendering) || strings.Contains(strings.Join(texts, "\n"), rendering) {
			t.Errorf("the installed file presents the reader's call rendering %q as the model's words: %v",
				rendering, texts)
		}
	}
	if want := []string{visualStudioCopilotCapCallID, visualStudioCopilotTestsCallID}; !slices.Equal(callIDs, want) {
		t.Errorf("the installed file's call ids = %v, want the spans' own %v", callIDs, want)
	}
	for offset, want := range []string{visualStudioCopilotCapFile, visualStudioCopilotTestsCommand} {
		if offset >= len(arguments) || !strings.Contains(arguments[offset], want) {
			t.Errorf("call %d's written arguments = %v, want the span's own %q", offset, arguments, want)
		}
	}
	if len(outputs) != 2 {
		t.Fatalf("the installed file holds %d tool output(s), want two: %v", len(outputs), outputs)
	}
	for offset, want := range []string{visualStudioCopilotCapResult, visualStudioCopilotTestsResult} {
		if !strings.Contains(outputs[offset], want) {
			t.Errorf("output %d = %q, want the span's recorded %q", offset, outputs[offset], want)
		}
	}

	after := hashTree(t, fixtureRootDir)
	if len(after) != len(before) {
		t.Fatalf("the trace tree holds %d file(s) after the conversion, want %d: %v", len(after),
			len(before), after)
	}
	for path, digest := range before {
		if after[path] != digest {
			t.Errorf("the trace's %s moved: %s -> %s", path, digest, after[path])
		}
	}
}

// TestVisualStudioCopilotSourceRefusesATraceWithNoConversation pins the goal's contrasting case: a trace
// whose spans record token usage and a model id and no prompt, response or tool yields a refusal that
// names it -- through the reader and through a conversion -- and the conversion writes no target session
// rather than inventing turns from the counts.
func TestVisualStudioCopilotSourceRefusesATraceWithNoConversation(t *testing.T) {
	cfg := visualStudioCopilotSourceConfig(t, "")
	_, err := NewSourceReader(cfg).Read(context.Background(), visualStudioCopilotUsageOnlyRef)
	if !errors.Is(err, ErrNoTransferableConversation) {
		t.Fatalf("reading the usage-only trace = %v, want ErrNoTransferableConversation", err)
	}
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("the refusal does not travel with ErrNotFound, so an archive holding the session "+
			"could not answer it: %v", err)
	}
	spans := visualStudioCopilotSpanAttributes(t,
		visualStudioCopilotTracePath(t, visualStudioCopilotUsageTraceFile))
	if len(spans) == 0 {
		t.Fatal("the usage-only trace holds no span")
	}
	for _, message := range []string{"gen_ai.input.messages", "gen_ai.output.messages",
		"gen_ai.tool.name", "gen_ai.tool.call.id"} {
		for _, attrs := range spans {
			if attrs[message] != "" {
				t.Errorf("the usage-only trace records %s (%q), so it is not the contrast it claims",
					message, attrs[message])
			}
		}
	}

	inspection, err := Inspect(context.Background(), InspectOptions{
		Ref:         visualStudioCopilotUsageOnlyRef,
		Config:      cfg,
		ArchivePath: filepath.Join(t.TempDir(), "sessions.db"),
	})
	if err != nil {
		t.Fatalf("inspecting the usage-only trace: %v", err)
	}
	if inspection.Source != nil {
		t.Errorf("the inspection answers a source session for a trace with no conversation: %+v",
			inspection.Source)
	}
	if !slices.ContainsFunc(inspection.Warnings, func(warning string) bool {
		return strings.Contains(warning, "no transferable conversation")
	}) {
		t.Errorf("the inspection's warnings do not name the no-conversation answer: %v", inspection.Warnings)
	}

	home := t.TempDir()
	result, err := Continue(context.Background(), ContinueOptions{
		Ref:          visualStudioCopilotUsageOnlyRef,
		Target:       TargetCodex,
		Config:       cfg,
		TargetHome:   home,
		TargetBinary: missingTargetBinary,
		WorkingDir:   t.TempDir(),
	})
	if !errors.Is(err, ErrNoTransferableConversation) {
		t.Fatalf("continuing the usage-only trace = %v, want ErrNoTransferableConversation", err)
	}
	if result.Conversion.State == ConversionStateConverted {
		t.Errorf("conversion = %+v, want no conversion reported", result.Conversion)
	}
	entries, readErr := os.ReadDir(filepath.Join(home, "sessions"))
	if readErr == nil && len(entries) != 0 {
		t.Errorf("the target home holds %d session entr(y/ies) after a refused conversion", len(entries))
	}
}

// TestVisualStudioCopilotSourceRefusesWithoutADirectoryToRecord pins the one input the Codex route needs
// beyond the source: a rollout's metadata always records a working directory, so a conversion of a trace
// that records none and was given no caller directory refuses before a file exists.
func TestVisualStudioCopilotSourceRefusesWithoutADirectoryToRecord(t *testing.T) {
	home := t.TempDir()
	result, err := Continue(context.Background(), ContinueOptions{
		Ref:          visualStudioCopilotSourceRef,
		Target:       TargetCodex,
		Config:       visualStudioCopilotSourceConfig(t, ""),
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
