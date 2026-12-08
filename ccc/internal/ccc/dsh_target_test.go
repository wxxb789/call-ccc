package ccc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
)

// TestDSHSessionWritesTheGenerationZeroLog pins the writer's physical and logical shape: the harness's
// own header generation, the directory DSH derives from the working directory, contiguous sequence
// numbers, surface metadata only on the three message kinds, and a balanced turn/step envelope.
func TestDSHSessionWritesTheGenerationZeroLog(t *testing.T) {
	conversation := readFixtureConversation(t, claudeToolingFixtureRef)
	session, err := ConvertToDSHSession(conversation, DSHTargetOptions{})
	if err != nil {
		t.Fatalf("converting the fixture: %v", err)
	}
	if session.FileName != "session.jsonl.zstd" {
		t.Errorf("file name = %q, want the harness's own artifact name", session.FileName)
	}
	wantDirectory := DSHProjectDir(conversation.Source.Cwd) + "/" + dshEncodeSegment(session.SessionID)
	if session.Directory != wantDirectory {
		t.Errorf("directory = %q, want %q", session.Directory, wantDirectory)
	}
	decoded, err := dshReadLogBytes(session.Data)
	if err != nil {
		t.Fatalf("decoding the converted log: %v", err)
	}
	if decoded.Header.Type != "session" || decoded.Header.Version != 0 {
		t.Errorf("header = %+v, want a version-0 session header", decoded.Header)
	}
	if decoded.Header.ID != session.SessionID || decoded.Header.Cwd != session.Cwd {
		t.Errorf("header identity = %+v, want id %q and cwd %q", decoded.Header, session.SessionID, session.Cwd)
	}
	if decoded.Header.DelegationDepth != 0 {
		t.Errorf("delegationDepth = %d, want 0 for a top-level session", decoded.Header.DelegationDepth)
	}
	if len(decoded.Events) == 0 {
		t.Fatal("the converted log holds no events")
	}

	type envelope struct {
		Turn int `json:"turn"`
		Step int `json:"step"`
	}
	openTurn, openStep, nextTurn, nextStep := 0, 0, 1, 1
	surfaceKinds := map[string]bool{"user/message": true, "assistant/message": true, "tool/result": true}
	wroteAssistant := false
	for index, event := range decoded.Events {
		if event.Seq != int64(index) {
			t.Fatalf("event %d carries seq %d, want %d: sequences are contiguous from 0", index, event.Seq, index)
		}
		if surfaceKinds[event.Type] != (event.SurfaceOp == "append") {
			t.Errorf("event %d (%s) carries surfaceOp %q", index, event.Type, event.SurfaceOp)
		}
		data, _ := json.Marshal(event.Data)
		var step envelope
		_ = json.Unmarshal(data, &step)
		switch event.Type {
		case "turn/start":
			if openTurn != 0 || step.Turn != nextTurn {
				t.Fatalf("turn/start %d while turn %d is open (next %d)", step.Turn, openTurn, nextTurn)
			}
			openTurn = step.Turn
			nextStep = 1
			wroteAssistant = false
		case "turn/end":
			if openTurn != step.Turn || openStep != 0 {
				t.Fatalf("turn/end %d while turn %d/step %d is open", step.Turn, openTurn, openStep)
			}
			openTurn = 0
			nextTurn++
		case "step/start":
			wroteAssistant = false
			if openTurn != step.Turn || openStep != 0 || step.Step != nextStep {
				t.Fatalf("step/start %d/%d while turn %d/step %d is open (next step %d)",
					step.Turn, step.Step, openTurn, openStep, nextStep)
			}
			openStep = step.Step
		case "step/end":
			if openTurn != step.Turn || openStep != step.Step {
				t.Fatalf("step/end %d/%d while turn %d/step %d is open",
					step.Turn, step.Step, openTurn, openStep)
			}
			openStep = 0
			nextStep++
		case "assistant/message":
			if openTurn == 0 || openStep == 0 {
				t.Fatalf("assistant/message outside an open turn/step")
			}
			if wroteAssistant {
				t.Fatalf("two assistant messages in one step: a step is one model call")
			}
			wroteAssistant = true
		}
	}
	if openTurn != 0 || openStep != 0 {
		t.Errorf("the log ends with turn %d/step %d open", openTurn, openStep)
	}
	for _, event := range decoded.Events {
		if event.Type == "request/header" {
			t.Error("the converted log records a request/header: that belongs to the source's requests")
		}
	}
}

// TestDSHSessionCarriesDialogueAndToolPairsInOneStep pins the semantics a resumed harness reads: the
// prompt, the assistant's own text, and a call and its result in the step that made it.
func TestDSHSessionCarriesDialogueAndToolPairsInOneStep(t *testing.T) {
	conversation := readFixtureConversation(t, claudeToolingFixtureRef)
	session, err := ConvertToDSHSession(conversation, DSHTargetOptions{})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	decoded, err := dshReadLogBytes(session.Data)
	if err != nil {
		t.Fatalf("decoding: %v", err)
	}
	var callStep, resultStep dshTurnStep
	var callID, resultID, userText, assistantText string
	for _, event := range decoded.Events {
		switch event.Type {
		case "user/message":
			message := event.Data.(map[string]any)
			for _, block := range message["content"].([]any) {
				if text, ok := block.(map[string]any)["text"].(string); ok {
					userText += text
				}
			}
		case "assistant/message":
			message := event.Data.(map[string]any)
			body := message["message"].(map[string]any)
			if source, ok := body["source"].(map[string]any); ok {
				if provider, _ := source["provider"].(string); provider == "" {
					t.Error("an assistant message carries no provider")
				}
				if model, _ := source["model"].(string); model == "" {
					t.Error("an assistant message carries no model")
				}
			}
			for _, block := range body["content"].([]any) {
				entry := block.(map[string]any)
				switch entry["type"] {
				case "text":
					assistantText += entry["text"].(string)
				case "tool-call":
					callID = entry["id"].(string)
				}
			}
		case "tool/call":
			call := event.Data.(map[string]any)
			callID = call["callId"].(string)
			callStep = dshTurnStep{Turn: int(call["turn"].(float64)), Step: int(call["step"].(float64))}
			if name, _ := call["name"].(string); name == "" {
				t.Error("a tool call carries no name")
			}
		case "tool/result":
			result := event.Data.(map[string]any)
			resultStep = dshTurnStep{Turn: int(result["turn"].(float64)), Step: int(result["step"].(float64))}
			body := result["message"].(map[string]any)
			source := body["source"].(map[string]any)
			resultID = source["callId"].(string)
		}
	}
	if !strings.Contains(userText, "retry policy") {
		t.Errorf("user text = %q, want the source's prompt", userText)
	}
	if !strings.Contains(assistantText, "retry") && !strings.Contains(assistantText, "attempt") {
		t.Errorf("assistant text = %q, want the source's answer", assistantText)
	}
	if callID == "" || callID != resultID {
		t.Errorf("call id %q and result call id %q do not pair", callID, resultID)
	}
	if callStep != resultStep || callStep.Turn == 0 {
		t.Errorf("call stands at %+v and result at %+v, want one open step", callStep, resultStep)
	}
	if session.Carried.ToolCalls == 0 || session.Carried.ToolCalls != session.Carried.ToolResults {
		t.Errorf("carried = %+v, want every written call paired with one result", session.Carried)
	}
}

// TestDSHSessionRefusesASourceWithoutAWorkingDirectory pins the loader requirement: DSH files a session
// under a directory spelled from its working directory, so a source without one cannot be installed
// where any loader would find it.
func TestDSHSessionRefusesASourceWithoutAWorkingDirectory(t *testing.T) {
	conversation := Conversation{
		Source:   SourceIdentity{Provider: "claude", SessionID: "no-cwd"},
		Messages: []Message{{Ordinal: 0, Role: "user", Content: "hi", Dialogue: "hi", DialogueProjected: true}},
	}
	if _, err := ConvertToDSHSession(conversation, DSHTargetOptions{}); err != ErrNoTargetCwd {
		t.Fatalf("error = %v, want ErrNoTargetCwd", err)
	}
}

// TestDSHSessionRefusesARelativeWorkingDirectory pins the harness header's own absolute-path rule.
func TestDSHSessionRefusesARelativeWorkingDirectory(t *testing.T) {
	conversation := Conversation{
		Source: SourceIdentity{Provider: "claude", SessionID: "relative", Cwd: "repo"},
		Messages: []Message{{Ordinal: 0, Role: "user", Content: "hi", Dialogue: "hi",
			DialogueProjected: true}},
	}
	if _, err := ConvertToDSHSession(conversation, DSHTargetOptions{}); err == nil ||
		!strings.Contains(err.Error(), "relative working directory") {
		t.Fatalf("error = %v, want the relative-working-directory refusal", err)
	}
}

// TestDSHSessionOmitsInactiveBranches pins the linear-target rule: the source's own relations place the
// abandoned turn off the line the conversation reached, and a flat DSH log must not revive it.
func TestDSHSessionOmitsInactiveBranches(t *testing.T) {
	at := time.Date(2026, 5, 4, 9, 0, 0, 0, time.UTC)
	conversation := Conversation{
		Source: SourceIdentity{Provider: "claude", SessionID: "branched", Cwd: "/work/project"},
		Messages: []Message{
			{Ordinal: 0, Role: "user", Content: "start", Dialogue: "start", DialogueProjected: true,
				SourceUUID: "a", Timestamp: at},
			{Ordinal: 1, Role: "assistant", Content: "kept answer", Dialogue: "kept answer",
				DialogueProjected: true, SourceUUID: "b", SourceParentUUID: "a", Timestamp: at.Add(time.Second)},
			{Ordinal: 2, Role: "assistant", Content: "abandoned answer", Dialogue: "abandoned answer",
				DialogueProjected: true, SourceUUID: "c", SourceParentUUID: "a", Timestamp: at.Add(2 * time.Second)},
			{Ordinal: 3, Role: "user", Content: "continues", Dialogue: "continues",
				DialogueProjected: true, SourceUUID: "d", SourceParentUUID: "b", Timestamp: at.Add(3 * time.Second)},
		},
	}
	session, err := ConvertToDSHSession(conversation, DSHTargetOptions{})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	plain, err := dshDecompressLog(session.Data)
	if err != nil {
		t.Fatalf("decompressing: %v", err)
	}
	if strings.Contains(string(plain), "abandoned answer") {
		t.Error("the converted log revives a record the source's relations placed off the active line")
	}
	if !strings.Contains(string(plain), "kept answer") {
		t.Error("the converted log does not hold the active line's answer")
	}
	requireLoss(t, session.Losses, "inactive_branch_records", 1)
}

// TestDSHSessionKeepsResultsRecordedOnTheirCallRecord pins the same-record shape: a source that folds a
// call's result into the call's own message still gets both halves in one step.
func TestDSHSessionKeepsResultsRecordedOnTheirCallRecord(t *testing.T) {
	at := time.Date(2026, 5, 4, 9, 0, 0, 0, time.UTC)
	conversation := Conversation{
		Source: SourceIdentity{Provider: "codex", SessionID: "same-record", Cwd: "/work/project"},
		Messages: []Message{{
			Ordinal: 0, Role: "assistant", Content: "", Model: "example-model", Timestamp: at,
			ToolCalls:   []ToolCall{{ToolUseID: "call-1", Name: "bash", InputJSON: `{"command":"pwd"}`}},
			ToolResults: []ToolResult{{ToolUseID: "call-1", ContentRaw: "/work/project", ContentDecoded: true}},
		}},
	}
	session, err := ConvertToDSHSession(conversation, DSHTargetOptions{})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	var calls, results int
	decoded, err := dshReadLogBytes(session.Data)
	if err != nil {
		t.Fatalf("decoding: %v", err)
	}
	for _, event := range decoded.Events {
		switch event.Type {
		case "tool/call":
			calls++
		case "tool/result":
			results++
		}
	}
	if calls != 1 || results != 1 {
		t.Fatalf("tool events = %d call(s), %d result(s), want the folded record's pair", calls, results)
	}
	requireLoss(t, session.Losses, "unpaired_tool_calls", 0)
}

// TestDSHSessionOmitsCallsWhoseResultCannotReachTheirStep pins the pairing window: a call whose result
// only arrives after another model output is not written, because the step it opened has closed.
func TestDSHSessionOmitsCallsWhoseResultCannotReachTheirStep(t *testing.T) {
	at := time.Date(2026, 5, 4, 9, 0, 0, 0, time.UTC)
	conversation := Conversation{
		Source: SourceIdentity{Provider: "claude", SessionID: "delayed-result", Cwd: "/work/project"},
		Messages: []Message{
			{Ordinal: 0, Role: "user", Content: "run it", Dialogue: "run it", DialogueProjected: true,
				Timestamp: at},
			{Ordinal: 1, Role: "assistant", Content: "", Model: "example-model",
				ToolCalls: []ToolCall{{ToolUseID: "call-1", Name: "bash", InputJSON: `{"command":"go test"}`}},
				Timestamp: at.Add(time.Second)},
			{Ordinal: 2, Role: "assistant", Content: "meanwhile", Dialogue: "meanwhile",
				DialogueProjected: true, Timestamp: at.Add(2 * time.Second)},
			{Ordinal: 3, Role: "user", Content: "done", ToolResults: []ToolResult{{ToolUseID: "call-1",
				ContentRaw: "ok", ContentDecoded: true}}, Timestamp: at.Add(3 * time.Second)},
		},
	}
	session, err := ConvertToDSHSession(conversation, DSHTargetOptions{})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	decoded, err := dshReadLogBytes(session.Data)
	if err != nil {
		t.Fatalf("decoding: %v", err)
	}
	for _, event := range decoded.Events {
		if event.Type == "tool/call" {
			t.Fatal("the log opens a tool call whose result cannot reach the step that made it")
		}
	}
	requireLoss(t, session.Losses, "unpaired_tool_calls", 1)
	requireLoss(t, session.Losses, "unpaired_tool_results", 1)
}

// TestDSHSessionOmitsIdlessCallsRatherThanMintingOne pins the identity rule: a call recorded without an
// id is omitted, because a generated id cannot be paired with a recorded result and an unanswered call
// must not be written.
func TestDSHSessionOmitsIdlessCallsRatherThanMintingOne(t *testing.T) {
	at := time.Date(2026, 5, 4, 9, 0, 0, 0, time.UTC)
	conversation := Conversation{
		Source: SourceIdentity{Provider: "claude", SessionID: "idless", Cwd: "/work/project"},
		Messages: []Message{
			{Ordinal: 0, Role: "assistant", Content: "", Model: "example-model",
				ToolCalls: []ToolCall{{Name: "bash", InputJSON: `{"command":"pwd"}`}}, Timestamp: at},
			{Ordinal: 1, Role: "user", Content: "", ToolResults: []ToolResult{{ContentRaw: "/work/project", ContentDecoded: true}},
				Timestamp: at.Add(time.Second)},
		},
	}
	session, err := ConvertToDSHSession(conversation, DSHTargetOptions{})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	decoded, err := dshReadLogBytes(session.Data)
	if err != nil {
		t.Fatalf("decoding: %v", err)
	}
	for _, event := range decoded.Events {
		if event.Type == "tool/call" || event.Type == "tool/result" {
			t.Fatalf("the log holds a %s for a call the source recorded without an id", event.Type)
		}
	}
	requireLoss(t, session.Losses, "unpaired_tool_calls", 1)
	requireLoss(t, session.Losses, "unpaired_tool_results", 1)
}

// TestDSHSessionKeepsTheHeaderInItsOwnFrame pins the physical layout the harness's reader requires: a
// first frame holding exactly the header line, then a second frame holding the events.
func TestDSHSessionKeepsTheHeaderInItsOwnFrame(t *testing.T) {
	conversation := readFixtureConversation(t, claudeToolingFixtureRef)
	session, err := ConvertToDSHSession(conversation, DSHTargetOptions{})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	magic := []byte{0x28, 0xb5, 0x2f, 0xfd}
	first := bytes.Index(session.Data, magic)
	if first < 0 {
		t.Fatal("the converted log holds no Zstandard frame")
	}
	second := bytes.Index(session.Data[first+1:], magic)
	if second < 0 {
		t.Fatal("the converted log holds one frame; the header and events are not separated")
	}
	second += first + 1
	frames := [][]byte{session.Data[first:second], session.Data[second:]}
	var plain []string
	for index, frame := range frames {
		reader, err := zstd.NewReader(bytes.NewReader(frame))
		if err != nil {
			t.Fatalf("opening frame %d: %v", index, err)
		}
		decoded, err := io.ReadAll(reader)
		reader.Close()
		if err != nil {
			t.Fatalf("decoding frame %d: %v", index, err)
		}
		plain = append(plain, string(decoded))
	}
	lines := strings.Split(strings.TrimSuffix(plain[0], "\n"), "\n")
	if len(lines) != 1 || !strings.HasPrefix(lines[0], `{"type":"session"`) {
		t.Fatalf("the first frame holds %q, want only the session header line", plain[0])
	}
	if !strings.Contains(plain[1], `"type":"turn/start"`) {
		t.Fatalf("the second frame holds no events: %q", plain[1])
	}
}

// TestDSHSessionDoesNotRevivePreCompactionHistory pins the boundary rule: this writer cannot synthesize
// DSH's surface replacement, so records before the boundary are left out and counted rather than
// written as active history.
func TestDSHSessionDoesNotRevivePreCompactionHistory(t *testing.T) {
	at := time.Date(2026, 5, 4, 9, 0, 0, 0, time.UTC)
	conversation := Conversation{
		Source: SourceIdentity{Provider: "claude", SessionID: "compacted", Cwd: "/work/project"},
		Messages: []Message{
			{Ordinal: 0, Role: "user", Content: "before boundary", Dialogue: "before boundary",
				DialogueProjected: true, Timestamp: at},
			{Ordinal: 1, Role: "assistant", Content: "old answer", Dialogue: "old answer",
				DialogueProjected: true, Timestamp: at.Add(time.Second)},
			{Ordinal: 2, Role: "assistant", Content: "summary of the old turns", IsCompactBoundary: true,
				Timestamp: at.Add(2 * time.Second)},
			{Ordinal: 3, Role: "user", Content: "after boundary", Dialogue: "after boundary",
				DialogueProjected: true, Timestamp: at.Add(3 * time.Second)},
			{Ordinal: 4, Role: "assistant", Content: "new answer", Dialogue: "new answer",
				DialogueProjected: true, Timestamp: at.Add(4 * time.Second)},
		},
	}
	session, err := ConvertToDSHSession(conversation, DSHTargetOptions{})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	decoded, err := dshReadLogBytes(session.Data)
	if err != nil {
		t.Fatalf("decoding: %v", err)
	}
	encoded, _ := json.Marshal(decoded.Events)
	for _, text := range []string{"before boundary", "old answer", "summary of the old turns"} {
		if strings.Contains(string(encoded), text) {
			t.Errorf("the converted log holds %q, a record before the compaction boundary", text)
		}
	}
	for _, text := range []string{"after boundary", "new answer"} {
		if !strings.Contains(string(encoded), text) {
			t.Errorf("the converted log does not hold %q, a record after the boundary", text)
		}
	}
	requireLoss(t, session.Losses, "pre_compaction_history", 2)
	requireLoss(t, session.Losses, "compaction_boundaries", 1)
}

// TestDSHSessionOmitsACallWithNoWritableResult pins the pairing rule: a recorded call whose result this
// format cannot write is omitted, so the resumed provider never sees a call no result answers.
func TestDSHSessionOmitsACallWithNoWritableResult(t *testing.T) {
	at := time.Date(2026, 5, 4, 9, 0, 0, 0, time.UTC)
	conversation := Conversation{
		Source: SourceIdentity{Provider: "codex", SessionID: "dangling", Cwd: "/work/project"},
		Messages: []Message{
			{Ordinal: 0, Role: "user", Content: "run it", Dialogue: "run it", DialogueProjected: true, Timestamp: at},
			{Ordinal: 1, Role: "assistant", Content: "", Model: "example-model",
				ToolCalls: []ToolCall{{ToolUseID: "call-1", Name: "bash", InputJSON: `{"command":"go test"}`}},
				Timestamp: at.Add(time.Second)},
		},
	}
	session, err := ConvertToDSHSession(conversation, DSHTargetOptions{})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	decoded, err := dshReadLogBytes(session.Data)
	if err != nil {
		t.Fatalf("decoding: %v", err)
	}
	for _, event := range decoded.Events {
		if event.Type == "tool/call" || event.Type == "assistant/message" {
			t.Errorf("the converted log holds a %s for a call with no writable result", event.Type)
		}
	}
	requireLoss(t, session.Losses, "unpaired_tool_calls", 1)
}

// TestDSHStructureReadBackVerifiesTheInstalledLog pins the structural check and that it can fail: the
// installed file is read through the inherited DeepSeek Harness reader, and a document whose items name
// text the file does not hold is not verified.
func TestDSHStructureReadBackVerifiesTheInstalledLog(t *testing.T) {
	conversation := readFixtureConversation(t, claudeFixtureRef)
	session, err := ConvertToDSHSession(conversation, DSHTargetOptions{})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	home := t.TempDir()
	if _, _, err := InstallDSHSession(session, home); err != nil {
		t.Fatalf("installing: %v", err)
	}
	structure, err := VerifyDSHSessionStructure(context.Background(), filepath.Join(home, "sessions"), session,
		fixtureConfig(t))
	if err != nil {
		t.Fatalf("verifying: %v", err)
	}
	if structure.State != VerificationStateVerified {
		t.Fatalf("structure = %+v, want a verified read-back", structure)
	}
	if structure.ReadBack.ToolCalls != session.Carried.ToolCalls ||
		structure.ReadBack.ToolResults != session.Carried.ToolResults {
		t.Errorf("read-back = %+v, want the written calls and results", structure.ReadBack)
	}

	tampered := session
	tampered.Items = append([]TargetItem(nil), session.Items...)
	for index := range tampered.Items {
		if tampered.Items[index].Kind == ItemAssistant && tampered.Items[index].Text != "" {
			tampered.Items[index].Text += " (not in the file)"
			break
		}
	}
	refused, err := VerifyDSHSessionStructure(context.Background(), filepath.Join(home, "sessions"), tampered,
		fixtureConfig(t))
	if err != nil {
		t.Fatalf("verifying the tampered document: %v", err)
	}
	if refused.State == VerificationStateVerified {
		t.Error("a document whose text the installed log does not hold verified")
	}
}

// TestDSHInstallNeverReplacesASession pins the non-destructive rule.
func TestDSHInstallNeverReplacesASession(t *testing.T) {
	conversation := readFixtureConversation(t, claudeFixtureRef)
	session, err := ConvertToDSHSession(conversation, DSHTargetOptions{})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	home := t.TempDir()
	first, _, err := InstallDSHSession(session, home)
	if err != nil {
		t.Fatalf("first install: %v", err)
	}
	before, err := os.ReadFile(first)
	if err != nil {
		t.Fatalf("reading the installed log: %v", err)
	}
	if _, _, err := InstallDSHSession(session, home); err == nil {
		t.Fatal("a second install of the same session id succeeded")
	} else if !errors.Is(err, ErrTargetExists) {
		t.Errorf("second install error = %v, want ErrTargetExists", err)
	}
	after, err := os.ReadFile(first)
	if err != nil {
		t.Fatalf("re-reading the installed log: %v", err)
	}
	if string(before) != string(after) {
		t.Error("the refused install changed the existing session")
	}
}

// TestDSHInstallRefusesAPlaintextRoot pins the encoding rule: the harness's zstd backend rejects a
// sessions root that already holds a plaintext log, so the writer must refuse such a home before it
// publishes anything rather than make the existing sessions unreadable.
func TestDSHInstallRefusesAPlaintextRoot(t *testing.T) {
	conversation := readFixtureConversation(t, claudeFixtureRef)
	session, err := ConvertToDSHSession(conversation, DSHTargetOptions{})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	home := t.TempDir()
	project := filepath.Join(home, "sessions", DSHProjectDir(conversation.Source.Cwd), "existing")
	if err := os.MkdirAll(project, 0o700); err != nil {
		t.Fatalf("creating the plaintext session directory: %v", err)
	}
	existing := filepath.Join(project, "session.jsonl")
	if err := os.WriteFile(existing, []byte("{}\n"), 0o600); err != nil {
		t.Fatalf("writing the plaintext session: %v", err)
	}
	if _, _, err := InstallDSHSession(session, home); err == nil {
		t.Fatal("installing a zstd session into a plaintext root succeeded")
	} else if !strings.Contains(err.Error(), "plaintext") {
		t.Errorf("error = %v, want the encoding conflict named", err)
	}
	if _, err := os.Stat(filepath.Join(home, "sessions", filepath.FromSlash(session.Directory),
		session.FileName)); !os.IsNotExist(err) {
		t.Errorf("the refused install published a file (stat error %v)", err)
	}
	data, err := os.ReadFile(existing)
	if err != nil || string(data) != "{}\n" {
		t.Errorf("the refused install changed the existing plaintext session (%q, %v)", data, err)
	}
}

// TestDSHProjectDirMatchesTheHarnessSpelling pins the directory rule on paths the hosts and the source
// sessions actually produce, including a Windows drive, a non-BMP code unit, and the 251-byte bound.
func TestDSHProjectDirMatchesTheHarnessSpelling(t *testing.T) {
	long := strings.Repeat("a", 260)
	for _, testCase := range []struct{ cwd, want string }{
		{"/home/user/code/example-api", "--home-user-code-example-api--"},
		{`Q:\work\project`, "--Q-work-project--"},
		{"/", "--root--"},
		{"", "--root--"},
		{"/a//b", "--a-b--"},
		{"/tmp/~tilde", "--tmp-~007Etilde--"},
		{"/tmp/\U0001F600", "--tmp-~D83D~DE00--"},
		{"/" + long, "--" + long[:251] + "--"},
	} {
		if got := DSHProjectDir(testCase.cwd); got != testCase.want {
			t.Errorf("DSHProjectDir(%q) = %q, want %q", testCase.cwd, got, testCase.want)
		}
	}
	if got := dshEncodeSegment(".."); got != "~002E~002E" {
		t.Errorf("dshEncodeSegment(%q) = %q", "..", got)
	}
	if got := dshEncodeSegment("a/b c"); got != "a~002Fb~0020c" {
		t.Errorf("dshEncodeSegment(%q) = %q", "a/b c", got)
	}
}

// dshFixtureProject is the project directory both committed DeepSeek Harness fixtures are filed
// under: the harness's spelling of their recorded working directory.
const dshFixtureProject = "--home-user-code-example-api--"

func requireLoss(t *testing.T, losses []Loss, category string, want int) {
	t.Helper()
	for _, loss := range losses {
		if loss.Category == category {
			if loss.Count != want {
				t.Errorf("loss %s = %d, want %d", category, loss.Count, want)
			}
			return
		}
	}
	t.Errorf("the report carries no %s row", category)
}
