package ccc

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestDSHFixturesReadThroughTheInheritedProvider pins the source direction: the unchanged AgentsView
// DeepSeek Harness reader answers both committed generations, with the session identity, the working
// directory, the dialogue, the model and the tool evidence a continuation needs.
func TestDSHFixturesReadThroughTheInheritedProvider(t *testing.T) {
	conversation := readFixtureConversation(t, dshFixtureRef)
	if conversation.Source.Provider != "deepseek-harness" || conversation.Source.Agent != "DeepSeek Harness" {
		t.Errorf("source = %+v, want the inherited DeepSeek Harness identity", conversation.Source)
	}
	if conversation.Source.Cwd != "/home/user/code/example-api" {
		t.Errorf("cwd = %q, want the path the fixture's header records", conversation.Source.Cwd)
	}
	summary := Summarize(conversation.Messages)
	if summary.AssistantMessages != 3 || summary.ToolCalls != 1 || summary.ToolResults != 1 {
		t.Errorf("summary = %+v, want three assistant messages, one call and its result", summary)
	}
	var callText, resultTextValue string
	for _, message := range conversation.Messages {
		if message.Model != "" && message.Model != "example-model-2" {
			t.Errorf("model = %q, want the fixture's recorded model", message.Model)
		}
		for _, call := range message.ToolCalls {
			callText = call.Name + " " + call.InputJSON
			if call.ToolUseID != "call-1" {
				t.Errorf("call id = %q, want call-1", call.ToolUseID)
			}
		}
		for _, recorded := range message.ToolResults {
			text, _ := resultText(recorded)
			resultTextValue = text
		}
	}
	if !strings.Contains(callText, "read") || !strings.Contains(callText, "internal/retry/policy.go") {
		t.Errorf("call = %q, want the recorded read call and its input", callText)
	}
	if !strings.Contains(resultTextValue, "MaxAttempts = 4") {
		t.Errorf("result = %q, want the recorded tool output", resultTextValue)
	}

	versionFour := readFixtureConversation(t, dshV4FixtureRef)
	if versionFour.Source.Cwd != "/home/user/code/example-api" {
		t.Errorf("version-4 cwd = %q", versionFour.Source.Cwd)
	}
	var systemText, answer string
	for _, message := range versionFour.Messages {
		if message.IsSystem && message.Role == "system" {
			systemText = message.Content
		}
		if message.Role == "assistant" {
			answer = message.Content
		}
	}
	if !strings.Contains(systemText, "helpful software engineer") {
		t.Errorf("system text = %q, want the generation-4 system message", systemText)
	}
	if answer != "answer" {
		t.Errorf("assistant text = %q, want the generation-4 answer", answer)
	}
}

// TestDSHConversationConvertsToANativeCodexSession is goal 0014's source direction: a DeepSeek Harness
// session read through the unchanged inherited provider becomes a new Codex rollout that Codex's own
// reader reads back, while the fixture's bytes do not move.
func TestDSHConversationConvertsToANativeCodexSession(t *testing.T) {
	sourcePath := fixturePath(t, filepath.Join("dsh", dshFixtureProject, dshFixtureRef.ID, "session.jsonl"))
	before, err := os.ReadFile(sourcePath)
	if err != nil {
		t.Fatalf("reading the fixture: %v", err)
	}
	conversation := readFixtureConversation(t, dshFixtureRef)
	rollout, err := ConvertToCodexRollout(conversation, CodexTargetOptions{CLIVersion: CodexFormatVersion})
	if err != nil {
		t.Fatalf("converting to Codex: %v", err)
	}
	encoded := string(rollout.Data)
	for _, want := range []string{
		"Summarize the retry policy",
		"I will read the retry policy first.",
		"read",
		"internal/retry/policy.go",
		"MaxAttempts = 4",
		"The attempt limit is four.",
	} {
		if !strings.Contains(encoded, want) {
			t.Errorf("the Codex rollout does not carry %q", want)
		}
	}
	home := t.TempDir()
	if _, _, err := InstallCodexRollout(rollout, home); err != nil {
		t.Fatalf("installing the Codex rollout: %v", err)
	}
	structure, err := VerifyCodexRolloutStructure(context.Background(),
		codexRoute().StructureRoot(home), rollout, fixtureConfig(t))
	if err != nil {
		t.Fatalf("verifying the Codex rollout: %v", err)
	}
	if structure.State != VerificationStateVerified {
		t.Fatalf("structure = %+v, want the inherited Codex reader to read the rollout back", structure)
	}
	after, err := os.ReadFile(sourcePath)
	if err != nil {
		t.Fatalf("re-reading the fixture: %v", err)
	}
	if string(before) != string(after) {
		t.Error("the conversion altered the DeepSeek Harness source")
	}
}

// TestDSHGenerationFourSourceDoesNotChangeTheWrittenGeneration pins the family rule: the reader accepts
// a generation-4 source, and the target writer still writes its own documented generation 0. The
// generation-4-only events are not copied into the new log.
func TestDSHGenerationFourSourceDoesNotChangeTheWrittenGeneration(t *testing.T) {
	conversation := readFixtureConversation(t, dshV4FixtureRef)
	versionFourPath := fixturePath(t, filepath.Join("dsh", dshFixtureProject, dshV4FixtureRef.ID, "session.v4.jsonl"))
	raw, err := os.ReadFile(versionFourPath)
	if err != nil {
		t.Fatalf("reading the generation-4 fixture: %v", err)
	}
	var header struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal([]byte(strings.SplitN(string(raw), "\n", 2)[0]), &header); err != nil {
		t.Fatalf("reading the generation-4 header: %v", err)
	}
	if header.Version != 4 {
		t.Fatalf("fixture header version = %d, want generation 4", header.Version)
	}
	session, err := ConvertToDSHSession(conversation, DSHTargetOptions{})
	if err != nil {
		t.Fatalf("converting the generation-4 read: %v", err)
	}
	if session.FileName != "session.jsonl.zstd" {
		t.Errorf("file name = %q, want the generation-0 artifact name", session.FileName)
	}
	decoded, err := dshReadLogBytes(session.Data)
	if err != nil {
		t.Fatalf("decoding the converted log: %v", err)
	}
	if decoded.Header.Version != 0 {
		t.Errorf("written header version = %d, want 0", decoded.Header.Version)
	}
	// Only generation-0 vocabulary this writer emits may appear; a generation-4 event copied through
	// would conflate the families.
	allowed := map[string]bool{
		"turn/start": true, "turn/end": true, "step/start": true, "step/end": true,
		"user/message": true, "assistant/message": true, "tool/call": true, "tool/result": true,
	}
	for _, event := range decoded.Events {
		if !allowed[event.Type] {
			t.Errorf("the converted log holds %q, which the generation-0 writer does not emit", event.Type)
		}
	}
	// The generation-4 system message is not conversation here; it is counted, not written as a turn.
	var systemCount int
	for _, loss := range session.Losses {
		if loss.Category == "system_records" {
			systemCount = loss.Count
		}
	}
	if systemCount != 1 {
		t.Errorf("system_records loss = %d, want the generation-4 system message counted", systemCount)
	}
}
