package ccc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
)

const copilotTestVersion = "1.0.125"

func copilotConvertFixture(t *testing.T) CopilotSession {
	t.Helper()
	conversation := readFixtureConversation(t, claudeToolingFixtureRef)
	session, err := ConvertToCopilotSession(conversation, CopilotTargetOptions{
		CLIVersion: copilotTestVersion, Now: time.Date(2026, 5, 5, 11, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("converting the tooling fixture: %v", err)
	}
	return session
}

// TestCopilotSessionWritesTheNativeSessionShape pins the physical and logical shape: the session
// directory under the harness's own root, a start record, each record naming the one before it, a
// start and completion for every carried call, and no lifecycle record for a runtime that never ran
// the session. TestCopilotSessionEmitsCompletionsAtTheirResults pins their relative order.
func TestCopilotSessionWritesTheNativeSessionShape(t *testing.T) {
	session := copilotConvertFixture(t)
	if session.FileName != copilotEventsFileName {
		t.Errorf("file name = %q, want the harness's own artifact name", session.FileName)
	}
	if session.Directory != session.SessionID {
		t.Errorf("directory = %q, want the session id %q", session.Directory, session.SessionID)
	}
	if !bytes.HasSuffix(session.Data, []byte("\n")) {
		t.Error("the log does not end at a line feed")
	}
	records := copilotDecodedRecords(session.Data)
	if len(records) == 0 {
		t.Fatal("the converted log holds no records")
	}
	if records[0].Type != copilotSessionStartRecord || records[0].ParentID != nil {
		t.Fatalf("first record = %+v, want a session.start root", records[0])
	}
	var start copilotSessionStart
	if err := json.Unmarshal(records[0].Data, &start); err != nil {
		t.Fatalf("parsing the start record: %v", err)
	}
	if start.SessionID != session.SessionID || start.Version != copilotRecordVersion ||
		start.Producer != copilotProducer || start.CopilotVersion != copilotTestVersion {
		t.Errorf("start record = %+v, want the session's own identity and version", start)
	}
	if start.Context.Cwd != session.Cwd {
		t.Errorf("start cwd = %q, want %q", start.Context.Cwd, session.Cwd)
	}
	previous := records[0].ID
	for index := 1; index < len(records); index++ {
		if records[index].ParentID == nil || *records[index].ParentID != previous {
			t.Fatalf("record %d's parent = %v, want the record before it %q",
				index, records[index].ParentID, previous)
		}
		previous = records[index].ID
	}
	kinds := map[string]int{}
	for _, record := range records {
		kinds[record.Type]++
		if record.Type == "session.shutdown" || record.Type == "session.usage_record" {
			t.Errorf("the log holds a %s record, which belongs to a runtime that ran the session",
				record.Type)
		}
	}
	if kinds[copilotToolStartRecord] != kinds[copilotToolExecutionDone] {
		t.Errorf("the log holds %d start(s) and %d completion(s), want one of each per call",
			kinds[copilotToolStartRecord], kinds[copilotToolExecutionDone])
	}
	ordered := []string{copilotAssistantMessageRecord, copilotToolStartRecord, copilotToolExecutionDone}
	cursor := 0
	for _, record := range records {
		if cursor < len(ordered) && record.Type == ordered[cursor] {
			cursor++
		}
	}
	if cursor != len(ordered) {
		t.Errorf("the log's record order does not hold a call, its start and its completion in that order")
	}
}

// TestCopilotSessionCarriesDialogueAndToolPairs pins the semantics a resumed harness reads: the
// prompts, the assistant's own text, and each call with its recorded completion, including one failed
// execution's boolean.
func TestCopilotSessionCarriesDialogueAndToolPairs(t *testing.T) {
	session := copilotConvertFixture(t)
	var users, assistants []string
	var calls, completions []string
	for _, record := range copilotDecodedRecords(session.Data) {
		switch record.Type {
		case copilotUserMessageRecord:
			var body copilotUserMessage
			if err := json.Unmarshal(record.Data, &body); err != nil {
				t.Fatalf("parsing a user record: %v", err)
			}
			users = append(users, body.Content)
		case copilotAssistantMessageRecord:
			var body copilotAssistantMessage
			if err := json.Unmarshal(record.Data, &body); err != nil {
				t.Fatalf("parsing an assistant record: %v", err)
			}
			if body.Content != "" {
				assistants = append(assistants, body.Content)
			}
			for _, request := range body.ToolRequests {
				calls = append(calls, request.ToolCallID+"\x00"+request.Name+"\x00"+string(request.Arguments))
			}
		case copilotToolExecutionDone:
			var body copilotToolExecutionComplete
			if err := json.Unmarshal(record.Data, &body); err != nil {
				t.Fatalf("parsing a completion record: %v", err)
			}
			completions = append(completions, body.ToolCallID+"\x00"+body.Result.Content)
			if !body.Success && body.ToolCallID == "toolu_01Tooling00000000000000002" {
				if body.Result.Content != "Error: no such file or directory" {
					t.Errorf("the failed call's output = %q, want the recorded error", body.Result.Content)
				}
			}
		}
	}
	wantUsers := []string{
		"Check the retry policy and tell me the attempt limit.",
		"Then name the file that holds the cap.",
		"<system-reminder>the workspace state was restored</system-reminder>",
	}
	if strings.Join(users, "|") != strings.Join(wantUsers, "|") {
		t.Errorf("user records = %q, want the fixture's own prompts", users)
	}
	if strings.Join(assistants, "|") != "I will read the policy file first.|The attempt limit is four.|"+
		"internal/retry/config.go, as maxBackoffSeconds." {
		t.Errorf("assistant texts = %q", assistants)
	}
	if len(calls) != 3 || len(completions) != 3 {
		t.Fatalf("calls = %d, completions = %d, want the fixture's three of each", len(calls), len(completions))
	}
	if !strings.Contains(calls[0], `{"file_path":"/home/user/code/tooling/internal/retry/policy.go"}`) {
		t.Errorf("the first call's arguments = %q, want the source's own input JSON", calls[0])
	}
	if session.Carried.ToolCalls != 3 || session.Carried.ToolResults != 3 ||
		session.Carried.UserMessages != 3 || session.Carried.AssistantMessages != 6 {
		t.Errorf("carried = %+v", session.Carried)
	}
}

// TestCopilotSessionOmitsACallWithNoTerminalOutcome pins the boolean rule: a result that recorded only
// a progress word cannot become either success or failure, so its call is omitted rather than
// completed under an invented outcome.
func TestCopilotSessionOmitsACallWithNoTerminalOutcome(t *testing.T) {
	conversation := testConversation(
		Message{Ordinal: 0, Role: "user", Content: "go", Dialogue: "go", DialogueProjected: true},
		Message{
			Ordinal: 1, Role: "assistant", Dialogue: "working", DialogueProjected: true,
			ToolCalls: []ToolCall{{ToolUseID: "call_1", Name: "shell", InputJSON: `{"command":"ls"}`}},
		},
		Message{
			Ordinal: 2, Role: "user",
			ToolResults: []ToolResult{{ToolUseID: "call_1", Status: "started", ContentRaw: "partial"}},
		},
	)
	session, err := ConvertToCopilotSession(conversation, CopilotTargetOptions{Now: time.Unix(0, 0)})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	if session.Carried.ToolCalls != 0 {
		t.Errorf("carried %d call(s), want none without a terminal outcome", session.Carried.ToolCalls)
	}
	if loss := lossCount(t, session.Losses, "tool_result_statuses"); loss.Count != 1 {
		t.Errorf("tool_result_statuses = %+v, want the progress word counted", loss)
	}
	if loss := lossCount(t, session.Losses, "unpaired_tool_calls"); loss.Count != 1 {
		t.Errorf("unpaired_tool_calls = %+v, want the call counted", loss)
	}
}

// TestCopilotSessionOmitsIdlessCallsAndOrphanResults pins the pairing key rule: this format's events
// pair by id, so a call with no recorded id and a result naming no written call are counted, never
// given identifiers this build invented.
func TestCopilotSessionOmitsIdlessCallsAndOrphanResults(t *testing.T) {
	conversation := testConversation(
		Message{Ordinal: 0, Role: "user", Content: "go", Dialogue: "go", DialogueProjected: true},
		Message{
			Ordinal: 1, Role: "assistant", Dialogue: "call", DialogueProjected: true,
			ToolCalls: []ToolCall{{Name: "shell", InputJSON: `{"command":"ls"}`}},
		},
		Message{
			Ordinal: 2, Role: "user",
			ToolResults: []ToolResult{{ToolUseID: "call_never_written", ContentRaw: "out"}},
		},
	)
	session, err := ConvertToCopilotSession(conversation, CopilotTargetOptions{Now: time.Unix(0, 0)})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	if session.Carried.ToolCalls != 0 || session.Carried.ToolResults != 0 {
		t.Errorf("carried calls/results = %d/%d, want none", session.Carried.ToolCalls,
			session.Carried.ToolResults)
	}
	if loss := lossCount(t, session.Losses, "unpaired_tool_results"); loss.Count != 1 {
		t.Errorf("unpaired_tool_results = %+v, want the orphan counted", loss)
	}
	if loss := lossCount(t, session.Losses, "unpaired_tool_calls"); loss.Count != 1 {
		t.Errorf("unpaired_tool_calls = %+v, want the id-less call counted", loss)
	}
}

// TestCopilotSessionDoesNotRevivePreCompactionHistory pins the boundary rule: the records the source's
// last boundary superseded are not written, and the boundary itself is counted rather than invented.
func TestCopilotSessionDoesNotRevivePreCompactionHistory(t *testing.T) {
	conversation := testConversation(
		Message{Ordinal: 0, Role: "user", Content: "before", Dialogue: "before", DialogueProjected: true},
		Message{Ordinal: 1, Role: "assistant", Content: "summary", IsCompactBoundary: true},
		Message{Ordinal: 2, Role: "user", Content: "after", Dialogue: "after", DialogueProjected: true},
	)
	session, err := ConvertToCopilotSession(conversation, CopilotTargetOptions{Now: time.Unix(0, 0)})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	if strings.Contains(string(session.Data), "before") {
		t.Error("the log revived a record the source's boundary superseded")
	}
	if !strings.Contains(string(session.Data), "after") {
		t.Error("the log does not hold the record the boundary left active")
	}
	if loss := lossCount(t, session.Losses, "pre_compaction_history"); loss.Count != 1 {
		t.Errorf("pre_compaction_history = %+v, want one record", loss)
	}
	if loss := lossCount(t, session.Losses, "compaction_boundaries"); loss.Count != 1 {
		t.Errorf("compaction_boundaries = %+v, want the boundary counted", loss)
	}
}

// TestCopilotSessionOmitsInactiveBranches pins the linear-log rule: a record the source's own parent
// relations place off the line is not written into a log where it would become active history.
func TestCopilotSessionOmitsInactiveBranches(t *testing.T) {
	conversation := testConversation(
		Message{Ordinal: 0, Role: "user", Content: "start", Dialogue: "start", DialogueProjected: true,
			SourceUUID: "u0"},
		Message{Ordinal: 1, Role: "assistant", Content: "left", Dialogue: "left",
			DialogueProjected: true, SourceUUID: "b1", SourceParentUUID: "u0"},
		Message{Ordinal: 2, Role: "assistant", Content: "on the line", Dialogue: "on the line",
			DialogueProjected: true, SourceUUID: "a1", SourceParentUUID: "u0"},
	)
	session, err := ConvertToCopilotSession(conversation, CopilotTargetOptions{Now: time.Unix(0, 0)})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	if strings.Contains(string(session.Data), "left") {
		t.Error("the log holds an abandoned branch's record")
	}
	if !strings.Contains(string(session.Data), "on the line") {
		t.Error("the log does not hold the active line's record")
	}
	if loss := lossCount(t, session.Losses, "inactive_branch_records"); loss.Count != 1 {
		t.Errorf("inactive_branch_records = %+v, want one record", loss)
	}
}

// TestCopilotSessionRefusesASourceWithoutAWorkingDirectory pins the one input the target's loader
// checks: a session records a working directory, so a source that recorded none is refused before a
// file exists.
func TestCopilotSessionRefusesASourceWithoutAWorkingDirectory(t *testing.T) {
	conversation := testConversation(
		Message{Ordinal: 0, Role: "user", Content: "go", Dialogue: "go", DialogueProjected: true},
	)
	conversation.Source.Cwd = ""
	if _, err := ConvertToCopilotSession(conversation, CopilotTargetOptions{}); !errors.Is(err, ErrNoTargetCwd) {
		t.Fatalf("conversion error = %v, want ErrNoTargetCwd", err)
	}
}

// TestCopilotInstallNeverReplacesASession pins the non-destructive install: the directory is created
// exclusively, both files are published, and a second conversion refuses the taken identity.
func TestCopilotInstallNeverReplacesASession(t *testing.T) {
	session := copilotConvertFixture(t)
	home := t.TempDir()
	path, mechanism, err := InstallCopilotSession(session, home)
	if err != nil {
		t.Fatalf("installing: %v", err)
	}
	if mechanism != "exclusive-session-directory" {
		t.Errorf("mechanism = %q", mechanism)
	}
	wantPath := filepath.Join(home, copilotSessionStateSubdir, session.SessionID, copilotEventsFileName)
	if path != wantPath {
		t.Errorf("path = %q, want %q", path, wantPath)
	}
	for _, name := range []string{copilotEventsFileName, copilotWorkspaceFileName} {
		info, err := os.Stat(filepath.Join(home, copilotSessionStateSubdir, session.SessionID, name))
		if err != nil || info.Size() == 0 {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, _, err := InstallCopilotSession(session, home); !errors.Is(err, ErrTargetExists) {
		t.Errorf("second install error = %v, want ErrTargetExists", err)
	}
	if _, err := os.Stat(filepath.Join(home, "session-store.db")); !os.IsNotExist(err) {
		t.Errorf("the install created a derived session-store.db: %v", err)
	}
}

// TestCopilotStructureReadBackVerifiesTheInstalledFile pins the structural check: the unchanged
// inherited reader reads the installed log back and finds every written item; a tampered log is
// refused.
func TestCopilotStructureReadBackVerifiesTheInstalledFile(t *testing.T) {
	session := copilotConvertFixture(t)
	home := t.TempDir()
	path, _, err := InstallCopilotSession(session, home)
	if err != nil {
		t.Fatalf("installing: %v", err)
	}
	verification, err := VerifyCopilotSessionStructure(context.Background(), home, session, fixtureConfig(t))
	if err != nil {
		t.Fatalf("verifying the installed log: %v", err)
	}
	if verification.State != VerificationStateVerified {
		t.Fatalf("structure = %+v, want verified", verification)
	}
	if verification.ReadBack.ToolCalls != session.Carried.ToolCalls ||
		verification.ReadBack.ToolResults < session.Carried.ToolResults {
		t.Errorf("read-back counts = %+v, want the document's calls/results", verification.ReadBack)
	}
	tampered := bytes.Replace(session.Data, []byte("The attempt limit is four."),
		[]byte("The attempt limit is five."), 1)
	if err := os.WriteFile(path, tampered, 0o600); err != nil {
		t.Fatalf("tampering with the installed log: %v", err)
	}
	verification, err = VerifyCopilotSessionStructure(context.Background(), home, session, fixtureConfig(t))
	if err != nil {
		t.Fatalf("verifying the tampered log: %v", err)
	}
	if verification.State == VerificationStateVerified {
		t.Fatal("a tampered log verified")
	}
	if !strings.Contains(verification.Detail, "does not hold the evidence") {
		t.Errorf("detail = %q, want the missing evidence named", verification.Detail)
	}
}

// TestCopilotWorkspaceNamesTheSessionAndDirectory pins the metadata the harness lists a session from.
func TestCopilotWorkspaceNamesTheSessionAndDirectory(t *testing.T) {
	session := copilotConvertFixture(t)
	var document map[string]string
	if err := yaml.Unmarshal(session.Workspace, &document); err != nil {
		t.Fatalf("workspace.yaml does not parse: %v\n%s", err, session.Workspace)
	}
	for name, want := range map[string]string{
		"id": session.SessionID, "cwd": session.Cwd, "client_name": "ccc",
	} {
		if document[name] != want {
			t.Errorf("workspace.yaml %s = %q, want %q", name, document[name], want)
		}
	}
	if document["created_at"] == "" || document["created_at"] == "0001-01-01T00:00:00.000Z" {
		t.Errorf("workspace.yaml created_at = %q, want the session's own instant", document["created_at"])
	}
}

// TestCopilotSessionDoesNotPairAResultThatPrecedesItsCall pins the order rule: the source read holds a
// result before its call, and writing that outcome after the call would present an order the source
// never recorded. The call and the outcome are both omitted and counted separately.
func TestCopilotSessionDoesNotPairAResultThatPrecedesItsCall(t *testing.T) {
	conversation := testConversation(
		Message{Ordinal: 0, Role: "user", Content: "go", Dialogue: "go", DialogueProjected: true},
		Message{Ordinal: 1, Role: "user",
			ToolResults: []ToolResult{{ToolUseID: "call_early", ContentRaw: "too early",
				Status: "completed"}}},
		Message{Ordinal: 2, Role: "assistant", Dialogue: "call", DialogueProjected: true,
			ToolCalls: []ToolCall{{ToolUseID: "call_early", Name: "shell",
				InputJSON: `{"command":"ls"}`}}},
	)
	session, err := ConvertToCopilotSession(conversation, CopilotTargetOptions{Now: time.Unix(0, 0)})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	if session.Carried.ToolCalls != 0 || session.Carried.ToolResults != 0 {
		t.Errorf("carried calls/results = %d/%d, want none: the outcome precedes its call",
			session.Carried.ToolCalls, session.Carried.ToolResults)
	}
	if loss := lossCount(t, session.Losses, "pre_call_tool_results"); loss.Count != 1 {
		t.Errorf("pre_call_tool_results = %+v, want the early outcome counted", loss)
	}
	if loss := lossCount(t, session.Losses, "unpaired_tool_calls"); loss.Count != 1 {
		t.Errorf("unpaired_tool_calls = %+v, want the call omitted with its outcome", loss)
	}
	for _, record := range copilotDecodedRecords(session.Data) {
		if record.Type == copilotToolStartRecord || record.Type == copilotToolExecutionDone {
			t.Errorf("the log holds a %s record for an outcome recorded before its call", record.Type)
		}
	}
	if strings.Contains(string(session.Data), "call_early") {
		t.Error("the log names a call whose only outcome precedes it")
	}
}

// TestCopilotSessionCountsANonStringResultAsUnrepresentable pins the loss for a JSON result the text
// channel cannot carry: it is not an empty result, and the blocks row has to say so.
func TestCopilotSessionCountsANonStringResultAsUnrepresentable(t *testing.T) {
	for content, wantBlocks := range map[string]int{
		`{"files":["a.go"]}`: 1, `["one","two"]`: 2, `42`: 1,
	} {
		conversation := testConversation(
			Message{Ordinal: 0, Role: "user", Content: "go", Dialogue: "go", DialogueProjected: true},
			Message{Ordinal: 1, Role: "assistant", Dialogue: "call", DialogueProjected: true,
				ToolCalls: []ToolCall{{ToolUseID: "call_json", Name: "ls", InputJSON: `{}`}}},
			Message{Ordinal: 2, Role: "user",
				ToolResults: []ToolResult{{ToolUseID: "call_json", ContentRaw: content,
					Status: "completed"}}},
		)
		session, err := ConvertToCopilotSession(conversation, CopilotTargetOptions{Now: time.Unix(0, 0)})
		if err != nil {
			t.Fatalf("converting %s: %v", content, err)
		}
		if loss := lossCount(t, session.Losses, "unrepresentable_result_blocks"); loss.Count != wantBlocks {
			t.Errorf("%s: unrepresentable_result_blocks = %+v, want %d block(s) counted",
				content, loss, wantBlocks)
		}
		if loss := lossCount(t, session.Losses, "empty_tool_results"); loss.Count != 1 {
			t.Errorf("%s: empty_tool_results = %+v, want the result counted as carrying no text",
				content, loss)
		}
	}
}

// TestCopilotWorkspaceQuotesEveryScalar pins the metadata document: an id, client name or directory
// holding a colon, hash, quote or newline stays one YAML scalar, and the instants are real.
func TestCopilotWorkspaceQuotesEveryScalar(t *testing.T) {
	encoded, err := copilotWorkspaceBytes(copilotWorkspace{
		ID:             "id: with # punctuation\nand a newline",
		Cwd:            "C:\\work #1: folder\nnext",
		ClientName:     `client "quoted"`,
		LastClientName: "ccc: last",
		CreatedAt:      time.Date(2026, 5, 5, 10, 0, 0, 0, time.UTC),
		UpdatedAt:      time.Date(2026, 5, 5, 10, 0, 1, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("rendering workspace.yaml: %v", err)
	}
	var document map[string]string
	if err := yaml.Unmarshal(encoded, &document); err != nil {
		t.Fatalf("the rendered workspace.yaml does not parse: %v\n%s", err, encoded)
	}
	want := map[string]string{
		"id":               "id: with # punctuation\nand a newline",
		"cwd":              "C:\\work #1: folder\nnext",
		"client_name":      `client "quoted"`,
		"last_client_name": "ccc: last",
		"created_at":       "2026-05-05T10:00:00.000Z",
		"updated_at":       "2026-05-05T10:00:01.000Z",
	}
	for name, value := range want {
		if document[name] != value {
			t.Errorf("%s = %q, want %q", name, document[name], value)
		}
	}
}

// TestCopilotSessionEmitsCompletionsAtTheirResults pins the ordering contract: parallel calls keep
// their starts at the calling record, but each completion is written where its own source result was,
// including a result that arrives before an earlier call's and dialogue between a call and its answer.
func TestCopilotSessionEmitsCompletionsAtTheirResults(t *testing.T) {
	conversation := testConversation(
		Message{Ordinal: 0, Role: "user", Content: "run both", Dialogue: "run both",
			DialogueProjected: true, Timestamp: time.Unix(0, 0)},
		Message{Ordinal: 1, Role: "assistant", Content: "calling", Dialogue: "calling",
			DialogueProjected: true, Timestamp: time.Unix(1, 0),
			ToolCalls: []ToolCall{
				{ToolUseID: "call_a", Name: "shell", InputJSON: `{"command":"a"}`},
				{ToolUseID: "call_b", Name: "shell", InputJSON: `{"command":"b"}`},
			}},
		Message{Ordinal: 2, Role: "user", Content: "between", Dialogue: "between",
			DialogueProjected: true, Timestamp: time.Unix(2, 0)},
		Message{Ordinal: 3, Role: "user", Timestamp: time.Unix(3, 0),
			ToolResults: []ToolResult{{ToolUseID: "call_b", ContentRaw: "B first",
				Status: "completed", Timestamp: time.Unix(3, 0)}}},
		Message{Ordinal: 4, Role: "user", Timestamp: time.Unix(4, 0),
			ToolResults: []ToolResult{{ToolUseID: "call_a", ContentRaw: "A second",
				Status: "completed", Timestamp: time.Unix(4, 0)}}},
	)
	session, err := ConvertToCopilotSession(conversation, CopilotTargetOptions{Now: time.Unix(0, 0)})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	if session.Carried.ToolCalls != 2 || session.Carried.ToolResults != 2 {
		t.Fatalf("carried calls/results = %d/%d, want two each", session.Carried.ToolCalls,
			session.Carried.ToolResults)
	}
	records := copilotDecodedRecords(session.Data)
	type step struct {
		kind string
		id   string
	}
	steps := make([]step, 0, len(records))
	for _, record := range records {
		switch record.Type {
		case copilotToolStartRecord, copilotToolExecutionDone:
			var body struct {
				ToolCallID string `json:"toolCallId"`
			}
			if err := json.Unmarshal(record.Data, &body); err != nil {
				t.Fatalf("parsing a tool record: %v", err)
			}
			steps = append(steps, step{kind: record.Type, id: body.ToolCallID})
		case copilotUserMessageRecord:
			var body copilotUserMessage
			if err := json.Unmarshal(record.Data, &body); err != nil {
				t.Fatalf("parsing a user record: %v", err)
			}
			steps = append(steps, step{kind: record.Type, id: body.Content})
		}
	}
	want := []step{
		{kind: copilotUserMessageRecord, id: "run both"},
		{kind: copilotToolStartRecord, id: "call_a"},
		{kind: copilotToolStartRecord, id: "call_b"},
		{kind: copilotUserMessageRecord, id: "between"},
		{kind: copilotToolExecutionDone, id: "call_b"},
		{kind: copilotToolExecutionDone, id: "call_a"},
	}
	if len(steps) != len(want) {
		t.Fatalf("steps = %+v, want %+v", steps, want)
	}
	for index := range want {
		if steps[index] != want[index] {
			t.Errorf("step %d = %+v, want %+v", index, steps[index], want[index])
		}
	}
	if loss := lossCount(t, session.Losses, "pre_call_tool_results"); loss.Count != 0 {
		t.Errorf("pre_call_tool_results = %+v, want no ordering loss for results after their calls", loss)
	}
}
