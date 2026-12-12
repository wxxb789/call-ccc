package ccc

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.kenn.io/agentsview/internal/config"
	"go.kenn.io/agentsview/internal/parser"
)

const (
	copilotSourceSessionID = "0cb916db-26aa-40f2-86b5-1ba81b225fd2"
	copilotSourceProject   = "example_api"
	copilotSourceCallRetry = "call_retry_policy"
	copilotSourceCallCap   = "call_backoff_cap"
	copilotSourceCallMiss  = "call_missing_file"

	copilotSourceFirstPrompt = "Check the retry policy and tell me the attempt limit."
	copilotSourceSecond      = "Which file holds the backoff cap?"
	copilotSourceThird       = "Does the absent.go file exist?"
	copilotSourceFirstAnswer = "The attempt limit is four."
	copilotSourceCapAnswer   = "The cap is `maxBackoffSeconds = 30` in internal/retry/config.go."
	copilotSourceMissAnswer  = "That file does not exist."
	copilotSourceRetryOutput = "{\"content\":\"package retry\\n\\nconst MaxAttempts = 4\\n\"}"
)

var copilotSourceRef = Ref{Provider: "copilot", ID: copilotSourceSessionID}

func copilotSourceConfig(t *testing.T, root string) config.Config {
	t.Helper()
	cfg := fixtureConfig(t)
	if root != "" {
		cfg.AgentDirs[parser.AgentCopilot] = []string{root}
	}
	return cfg
}

func readCopilotSourceFixture(t *testing.T, cfg config.Config) Conversation {
	t.Helper()
	conversation, err := NewSourceReader(cfg).Read(context.Background(), copilotSourceRef)
	if err != nil {
		t.Fatalf("reading the Copilot CLI fixture: %v", err)
	}
	return conversation
}

// TestCopilotSourceReadAnswersItsOwnProviderAndRecords pins the source half: the session is resolved by
// the inherited AgentsView provider from its own session-state root, the provider is the CLI's own
// (`copilot`, display name `Copilot`), and the conversation is the read's own answer -- including the
// working directory the reader does not record (it derives the project instead).
func TestCopilotSourceReadAnswersItsOwnProviderAndRecords(t *testing.T) {
	conversation := readCopilotSourceFixture(t, copilotSourceConfig(t, ""))
	if conversation.Source.Provider != "copilot" {
		t.Errorf("provider = %q, want copilot", conversation.Source.Provider)
	}
	if conversation.Source.Agent != "Copilot" {
		t.Errorf("agent = %q, want the registry's display name", conversation.Source.Agent)
	}
	if conversation.Source.SessionID != "copilot:"+copilotSourceSessionID {
		t.Errorf("session id = %q", conversation.Source.SessionID)
	}
	if conversation.Source.Project != copilotSourceProject {
		t.Errorf("project = %q, want the start record's cwd-derived %q", conversation.Source.Project,
			copilotSourceProject)
	}
	if conversation.Source.Cwd != "" {
		t.Errorf("working directory = %q, want none: this provider derives a project and records no cwd",
			conversation.Source.Cwd)
	}
	if conversation.Fidelity.ReadFrom != transcriptRead {
		t.Errorf("read_from = %q, want %q", conversation.Fidelity.ReadFrom, transcriptRead)
	}
	wantPath := fixturePath(t, filepath.Join("copilot", "session-state", copilotSourceSessionID,
		copilotEventsFileName))
	if conversation.Source.SourcePath != wantPath {
		t.Errorf("source path = %q, want %q", conversation.Source.SourcePath, wantPath)
	}
	wantCounts := Counts{Messages: 12, UserMessages: 6, AssistantMessages: 6, ToolCalls: 3,
		ToolResults: 9}
	if got := Summarize(conversation.Messages); got != wantCounts {
		t.Errorf("counts = %+v, want %+v", got, wantCounts)
	}
	if conversation.Messages[0].Content != copilotSourceFirstPrompt {
		t.Errorf("first prompt = %q", conversation.Messages[0].Content)
	}
	callIDs := map[string]bool{}
	outputs := map[string]string{}
	statuses := map[string]string{}
	for _, message := range conversation.Messages {
		for _, call := range message.ToolCalls {
			callIDs[call.ToolUseID] = true
			if call.Name != "view" {
				t.Errorf("call %q names tool %q, want the fixture's view", call.ToolUseID, call.Name)
			}
		}
		for _, result := range message.ToolResults {
			if strings.TrimSpace(result.ToolUseID) == "" {
				continue
			}
			if result.ContentRaw != "" && result.ContentDecoded {
				outputs[result.ToolUseID] = result.ContentRaw
				statuses[result.ToolUseID] = result.Status
			}
		}
	}
	for _, id := range []string{copilotSourceCallRetry, copilotSourceCallCap, copilotSourceCallMiss} {
		if !callIDs[id] {
			t.Errorf("the read does not answer the call %q", id)
		}
	}
	if outputs[copilotSourceCallRetry] != copilotSourceRetryOutput {
		t.Errorf("the retry call's output = %q", outputs[copilotSourceCallRetry])
	}
	if statuses[copilotSourceCallMiss] != "errored" {
		t.Errorf("the missing-file result's status = %q, want errored", statuses[copilotSourceCallMiss])
	}
}

// TestCopilotSourceResolvesByItsOwnPath pins discovery through the provider's own path reference.
func TestCopilotSourceResolvesByItsOwnPath(t *testing.T) {
	cfg := copilotSourceConfig(t, "")
	if !slices.Contains(NewSourceReader(cfg).Providers(), "copilot") {
		t.Fatalf("the reader's providers do not name the CLI: %v", NewSourceReader(cfg).Providers())
	}
	byID := readCopilotSourceFixture(t, cfg)
	path := fixturePath(t, filepath.Join("copilot", "session-state", copilotSourceSessionID,
		copilotEventsFileName))
	byPath, err := NewSourceReader(cfg).Read(context.Background(), Ref{Provider: "copilot", ID: path})
	if err != nil {
		t.Fatalf("reading by the event log's own path: %v", err)
	}
	if byPath.Source.SessionID != byID.Source.SessionID {
		t.Errorf("the path names %q, want %q", byPath.Source.SessionID, byID.Source.SessionID)
	}
	if got, want := Summarize(byPath.Messages), Summarize(byID.Messages); got != want {
		t.Errorf("the path's counts = %+v, want %+v", got, want)
	}
}

// TestCopilotSourceContinuesIntoCodexWithItsOwnEvidence pins the source direction without the harness:
// the session converts into a Codex rollout whose own records hold the prompts, the assistant answers
// and each call with its recorded output, the directory the rollout records is the caller's (the read
// records none), and every omission is counted.
func TestCopilotSourceContinuesIntoCodexWithItsOwnEvidence(t *testing.T) {
	workingDir := t.TempDir()
	fixtureRootDir := filepath.Join(fixtureRoot(t), "copilot")
	before := hashTree(t, fixtureRootDir)
	home := t.TempDir()
	result, err := Continue(context.Background(), ContinueOptions{
		Ref:          copilotSourceRef,
		Target:       TargetCodex,
		Config:       copilotSourceConfig(t, ""),
		TargetHome:   home,
		TargetBinary: missingTargetBinary,
		WorkingDir:   workingDir,
	})
	if err != nil {
		t.Fatalf("continuing %s into codex: %v", copilotSourceRef.ID, err)
	}
	if result.Conversion.State != ConversionStateConverted ||
		result.Installation.State != InstallationStateInstalled {
		t.Fatalf("conversion/installation = %+v/%+v", result.Conversion, result.Installation)
	}
	wantCarried := Carried{Messages: 6, UserMessages: 3, AssistantMessages: 3, ToolCalls: 3,
		ToolResults: 3, Turns: 3}
	carried := result.Conversion.Carried
	carried.Bytes = 0
	if carried != wantCarried {
		t.Errorf("carried = %+v, want %+v", result.Conversion.Carried, wantCarried)
	}
	if result.TargetSession.Cwd != workingDir {
		t.Errorf("target cwd = %q, want the caller's directory", result.TargetSession.Cwd)
	}
	if loss := lossCount(t, result.Conversion.Losses, "session_cwd"); loss.Count != 1 ||
		loss.Disposition != DispositionCarriedWithCaveat {
		t.Errorf("session_cwd = %+v, want the conversion's own directory reported", loss)
	}
	if loss := lossCount(t, result.Conversion.Losses, "unresolved_dialogue"); loss.Count != 3 {
		t.Errorf("unresolved_dialogue = %+v, want the three call-bearing answers omitted", loss)
	}
	if loss := lossCount(t, result.Conversion.Losses, "unprojected_dialogue"); loss.Count != 6 {
		t.Errorf("unprojected_dialogue = %+v, want the three plain answers and three result echoes "+
			"carried with a caveat", loss)
	}
	if loss := lossCount(t, result.Conversion.Losses, "empty_tool_results"); loss.Count != 6 {
		t.Errorf("empty_tool_results = %+v, want the start events and pairing echoes counted", loss)
	}
	if result.Verification.Structure.State != VerificationStateVerified {
		t.Fatalf("structure = %+v, want the installed rollout read back", result.Verification.Structure)
	}
	records := installedRecords(t, result.TargetSession.Path)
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
		case "function_call_output":
			output, _ := payload["output"].(string)
			texts = append(texts, output)
		}
	}
	for _, want := range []string{copilotSourceFirstPrompt, copilotSourceSecond, copilotSourceThird,
		copilotSourceFirstAnswer, copilotSourceCapAnswer, copilotSourceMissAnswer,
		copilotSourceRetryOutput} {
		if !slices.Contains(texts, want) {
			t.Errorf("the installed rollout does not hold %q: %v", want, texts)
		}
	}
	if len(callIDs) != 3 {
		t.Fatalf("the installed rollout holds %d call(s), want three: %v", len(callIDs), callIDs)
	}
	for offset, want := range []string{"internal/retry/policy.go", "internal/retry/config.go",
		"internal/retry/absent.go"} {
		if !strings.Contains(arguments[offset], want) {
			t.Errorf("call %d's arguments = %q, want the source's own input naming %q", offset,
				arguments[offset], want)
		}
	}
	after := hashTree(t, fixtureRootDir)
	for path, digest := range before {
		if after[path] != digest {
			t.Errorf("the source's %s moved: %s -> %s", path, digest, after[path])
		}
	}
}

// TestCopilotSourceRefusesWithoutADirectoryToRecord pins the Codex route's one extra input: the read
// records no working directory, so a conversion given none refuses before a file exists.
func TestCopilotSourceRefusesWithoutADirectoryToRecord(t *testing.T) {
	home := t.TempDir()
	result, err := Continue(context.Background(), ContinueOptions{
		Ref:          copilotSourceRef,
		Target:       TargetCodex,
		Config:       copilotSourceConfig(t, ""),
		TargetHome:   home,
		TargetBinary: missingTargetBinary,
	})
	if !errors.Is(err, ErrNoTargetCwd) {
		t.Fatalf("conversion error = %v, want ErrNoTargetCwd", err)
	}
	if result.Conversion.State == ConversionStateConverted {
		t.Error("the refused run reports a conversion")
	}
	if entries, _ := os.ReadDir(home); len(entries) != 0 {
		t.Errorf("the refused run wrote %d entr(y/ies) under the target home", len(entries))
	}
}
