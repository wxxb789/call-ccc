package ccc

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"go.kenn.io/agentsview/internal/parser"
)

func TestCodexRolloutRecordShape(t *testing.T) {
	conv := testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Check the retry policy.", Dialogue: "Check the retry policy.", Timestamp: time.Date(2026, 5, 5, 10, 0, 0, 0, time.UTC)},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "I will read it.", Dialogue: "I will read it.", Timestamp: time.Date(2026, 5, 5, 10, 0, 1, 0, time.UTC)},
		Message{Ordinal: 2, Role: string(parser.RoleAssistant), Content: "[Read: /work/project/policy.go]", Timestamp: time.Date(2026, 5, 5, 10, 0, 2, 0, time.UTC),
			ToolCalls: []ToolCall{{ToolUseID: "toolu_1", Name: "Read", InputJSON: `{"file_path":"/work/project/policy.go"}`}}},
		Message{Ordinal: 3, Role: string(parser.RoleUser), Timestamp: time.Date(2026, 5, 5, 10, 0, 3, 0, time.UTC),
			ToolResults: []ToolResult{{ToolUseID: "toolu_1", ContentRaw: `"const MaxAttempts = 4\n"`, ContentSize: 22}}},
	)
	rollout := convertCodexForTest(t, conv)
	if rollout.SessionID != testOptions().SessionID || rollout.CLIVersion != CodexFormatVersion ||
		rollout.FileName != "rollout-2026-05-05T10-00-00-"+rollout.SessionID+".jsonl" || rollout.Directory != "2026/05/05" {
		t.Fatalf("unexpected rollout metadata: %+v", rollout)
	}
	lines := decodeRollout(t, rollout.Data)
	types := make([]string, len(lines))
	for i, l := range lines {
		types[i] = l.Type
	}
	wantTypes := []string{"session_meta", "turn_context", "response_item", "event_msg", "event_msg", "response_item", "response_item", "response_item"}
	if strings.Join(types, ",") != strings.Join(wantTypes, ",") {
		t.Errorf("types = %v, want %v", types, wantTypes)
	}
	for field, want := range map[string]string{
		"id": rollout.SessionID, "cwd": "/work/project", "originator": codexOriginator,
		"source": codexSourceCLI, "thread_source": codexThreadSourceUser, "cli_version": CodexFormatVersion,
	} {
		if got := payloadField(t, lines[0], field); got != want {
			t.Errorf("session_meta.%s = %q, want %q", field, got, want)
		}
	}
	var meta map[string]any
	if err := json.Unmarshal(lines[0].Payload, &meta); err != nil {
		t.Fatalf("unmarshal meta: %v", err)
	}
	git, _ := meta["git"].(map[string]any)
	if git["branch"] != "main" || git["repository_url"] != "https://example.invalid/project.git" || git["commit_hash"] != nil || meta["model_provider"] != nil {
		t.Errorf("unexpected meta git/provider: %+v", meta)
	}
	if payloadField(t, lines[6], "name") != "Read" ||
		payloadField(t, lines[6], "arguments") != `{"file_path":"/work/project/policy.go"}` ||
		payloadField(t, lines[7], "output") != "const MaxAttempts = 4\n" ||
		payloadField(t, lines[7], "call_id") != "toolu_1" {
		t.Errorf("unexpected call/output payloads")
	}
}

func TestCodexRolloutRecordsTheWorkingDirectoryItIsGiven(t *testing.T) {
	makeConv := func(cwd string) Conversation {
		c := testConversation(Message{Ordinal: 0, Role: string(parser.RoleUser), Dialogue: "Check the retry policy.", DialogueProjected: true})
		c.Source.Cwd = cwd
		return c
	}
	for _, tc := range []struct {
		name        string
		cwd         string
		fallbackCwd string
		wantCwd     string
		wantLoss    int
		wantErr     error
	}{
		{"the source's own directory", "/work/project", "", "/work/project", 0, nil},
		{"a recorded directory verbatim", " /work/padded ", "", " /work/padded ", 0, nil},
		{"the caller's directory", "", "/work/elsewhere", "/work/elsewhere", 1, nil},
		{"neither", "", "", "", 0, ErrNoTargetCwd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := testOptions()
			opts.FallbackCwd = tc.fallbackCwd
			rollout, err := ConvertToCodexRollout(makeConv(tc.cwd), opts)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("converting: %v", err)
			}
			if got := payloadField(t, decodeRollout(t, rollout.Data)[0], "cwd"); got != tc.wantCwd || rollout.Cwd != tc.wantCwd {
				t.Errorf("cwd = %q / %q, want %q", got, rollout.Cwd, tc.wantCwd)
			}
			loss := lossCount(t, rollout.Losses, "session_cwd")
			if loss.Count != tc.wantLoss || (tc.wantLoss > 0 && loss.Disposition != DispositionCarriedWithCaveat) {
				t.Errorf("session_cwd = %+v, want %d", loss, tc.wantLoss)
			}
		})
	}
}

func TestCodexRolloutKeepsTheDialogueProjection(t *testing.T) {
	conv := testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Ask", Dialogue: "Ask"},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "[Read: /x]\nAnd now the answer.", Dialogue: "And now the answer.",
			ToolCalls: []ToolCall{{ToolUseID: "toolu_1", Name: "Read", InputJSON: `{"file_path":"/x"}`}}},
		Message{Ordinal: 2, Role: string(parser.RoleAssistant), Content: "[Bash: list files]",
			ToolCalls: []ToolCall{{ToolUseID: "toolu_2", Name: "Bash", InputJSON: `{"command":"ls"}`}}},
	)
	rollout := convertCodexForTest(t, conv)
	var texts []string
	for _, item := range rollout.Items {
		if item.Kind == ItemUser || item.Kind == ItemAssistant {
			texts = append(texts, item.Text)
		}
	}
	if len(texts) != 2 || texts[0] != "Ask" || texts[1] != "And now the answer." || rollout.Carried.ToolCalls != 2 {
		t.Errorf("texts=%q calls=%d", texts, rollout.Carried.ToolCalls)
	}
}

func TestCodexRolloutCarriesACompactionBoundaryAndKeepsTheHistoryBeforeIt(t *testing.T) {
	conv := testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Old question", Dialogue: "Old question"},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "Old answer", Dialogue: "Old answer"},
		Message{Ordinal: 2, Role: string(parser.RoleAssistant), Content: "Summary of the old turns", IsSystem: true, IsCompactBoundary: true},
		Message{Ordinal: 3, Role: string(parser.RoleUser), Content: "New question", Dialogue: "New question"},
	)
	rollout := convertCodexForTest(t, conv)
	foundBoundary := false
	for _, l := range decodeRollout(t, rollout.Data) {
		if l.Type == codexRecordCompacted {
			foundBoundary = true
			if got := payloadField(t, l, "message"); got != "Summary of the old turns" {
				t.Errorf("compacted message = %q", got)
			}
		}
	}
	pre := lossCount(t, rollout.Losses, "pre_compaction_history")
	if !foundBoundary || rollout.Carried.CompactionBoundaries != 1 || rollout.Carried.Messages != 3 ||
		pre.Count != 2 || pre.Disposition != DispositionCarriedWithCaveat || !strings.Contains(string(rollout.Data), "Old question") {
		t.Errorf("compaction boundary check failed: boundary=%v carried=%+v pre=%+v", foundBoundary, rollout.Carried, pre)
	}
}

func TestCodexRolloutDoesNotApplyASidechainCompactionBoundary(t *testing.T) {
	conv := testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Main question", Dialogue: "Main question"},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "SUBAGENT-SUMMARY", IsSidechain: true, IsCompactBoundary: true, IsSystem: true},
		Message{Ordinal: 2, Role: string(parser.RoleUser), Content: "Follow-up", Dialogue: "Follow-up"},
	)
	rollout := convertCodexForTest(t, conv)
	for _, l := range decodeRollout(t, rollout.Data) {
		if l.Type == codexRecordCompacted {
			t.Fatalf("wrote compacted record for sidechain summary: %s", l.Payload)
		}
	}
	if strings.Contains(string(rollout.Data), "SUBAGENT-SUMMARY") ||
		rollout.Carried.CompactionBoundaries != 0 || rollout.Carried.Messages != 2 ||
		lossCount(t, rollout.Losses, "sidechain_messages").Count != 1 ||
		lossCount(t, rollout.Losses, "sidechain_messages").Disposition != DispositionOmitted ||
		lossCount(t, rollout.Losses, "pre_compaction_history").Count != 0 {
		t.Errorf("sidechain compaction boundary mishandled")
	}
}

func TestCodexRolloutWritesASystemRecordsToolEvidenceWithoutItsText(t *testing.T) {
	conv := testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Run it", Dialogue: "Run it"},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "[Bash: ls]", ToolCalls: []ToolCall{{ToolUseID: "toolu_1", Name: "Bash", InputJSON: `{"command":"ls"}`}}},
		Message{Ordinal: 2, Role: string(parser.RoleUser), IsSystem: true, Content: "<system-reminder>remember the workspace state</system-reminder>",
			ToolResults: []ToolResult{{ToolUseID: "toolu_1", ContentRaw: "the tool's output"}}},
		Message{Ordinal: 3, Role: string(parser.RoleUser), IsSystem: true, Content: "<system-reminder>a notice with nothing to carry</system-reminder>"},
	)
	rollout := convertCodexForTest(t, conv)
	data := string(rollout.Data)
	for _, absent := range []string{"remember the workspace state", "a notice with nothing to carry"} {
		if strings.Contains(data, absent) {
			t.Errorf("system text %q leaked", absent)
		}
	}
	outs := rolloutOutputs(t, rollout.Data)
	if strings.Count(data, "the tool's output") != 1 || len(outs) != 1 || outs[0] != [2]string{"toolu_1", "the tool's output"} ||
		rollout.Carried.ToolCalls != 1 || rollout.Carried.ToolResults != 1 || rollout.Carried.Messages != 1 ||
		lossCount(t, rollout.Losses, "system_records").Count != 2 || lossCount(t, rollout.Losses, "system_records").Disposition != DispositionOmitted {
		t.Errorf("outs=%v carried=%+v", outs, rollout.Carried)
	}
}

func TestCodexRolloutReportsEveryCategoryItKnows(t *testing.T) {
	conv := testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Ask", Dialogue: "Ask"},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "Thinking only", Thinking: "Private reasoning"},
		Message{Ordinal: 2, Role: string(parser.RoleAssistant), Content: "Subagent said this", Dialogue: "Subagent said this", IsSidechain: true},
		Message{Ordinal: 3, Role: string(parser.RoleSystem), Content: "System notice"},
		Message{Ordinal: 4, Role: string(parser.RoleAssistant), Content: "Call with reasoning", Dialogue: "Call with reasoning", Thinking: "More reasoning", ToolCalls: []ToolCall{{ToolUseID: "toolu_1", Name: "Read"}}},
		Message{Ordinal: 5, Role: string(parser.RoleUser), ToolResults: []ToolResult{{ToolUseID: "toolu_orphan", ContentRaw: "no call for this"}}},
		Message{Ordinal: 6, Role: string(parser.RoleAssistant), Content: "Errored result next", Dialogue: "Errored result next", ToolCalls: []ToolCall{{ToolUseID: "toolu_2", Name: "Bash", InputJSON: `{"command":"ls"}`}}},
		Message{Ordinal: 7, Role: string(parser.RoleUser), ToolResults: []ToolResult{{ToolUseID: "toolu_2", Status: "errored", ContentRaw: `"Error: missing"`}}},
		Message{Ordinal: 8, Role: string(parser.RoleAssistant), Content: "Unresolved next", Dialogue: "Unresolved next", ToolCalls: []ToolCall{{ToolUseID: "toolu_3", Name: "Read", InputJSON: `{"file_path":"/y"}`}}},
		Message{Ordinal: 9, Role: string(parser.RoleUser), ToolResults: []ToolResult{{ToolUseID: "toolu_3", ContentRaw: "placeholder for a side file", PersistedOutputUnresolved: true}}},
		Message{Ordinal: 10, Role: string(parser.RoleTool), Content: "the tool's own output", ToolResults: []ToolResult{{ToolUseID: "toolu_gone", ContentRaw: "the tool's own output"}}},
		Message{Ordinal: 11, Role: "unrecognised", Content: "a role this build does not classify"},
		Message{Ordinal: 12, Role: string(parser.RoleUser)},
	)
	rollout := convertCodexForTest(t, conv)
	for category, want := range map[string]struct {
		count       int
		disposition string
	}{
		"reasoning_text": {2, DispositionOmitted}, "unresolved_dialogue": {0, DispositionOmitted},
		"unprojected_dialogue": {1, DispositionCarriedWithCaveat}, "sidechain_messages": {1, DispositionOmitted},
		"system_records": {1, DispositionOmitted}, "tool_role_messages": {1, DispositionOmitted},
		"unclassified_role_messages": {1, DispositionOmitted}, "empty_user_messages": {1, DispositionOmitted},
		"whitespace_only_dialogue": {0, DispositionOmitted}, "non_dialogue_content": {0, DispositionOmitted},
		"unpaired_tool_results": {2, DispositionOmitted}, "empty_tool_results": {0, DispositionOmitted},
		"whitespace_only_tool_results": {0, DispositionOmitted}, "unrepresentable_result_blocks": {0, DispositionOmitted},
		"unresolved_tool_outputs": {1, DispositionCarriedWithCaveat}, "tool_result_outcomes": {1, DispositionCarriedWithCaveat},
		"empty_tool_inputs": {1, DispositionCarriedWithCaveat}, "generated_call_ids": {0, DispositionCarriedWithCaveat},
		"tool_result_sources": {0, DispositionOmitted}, "result_completion_fallbacks": {2, DispositionCarriedWithCaveat},
		"result_record_instants": {0, DispositionOmitted}, "substituted_record_instants": {0, DispositionCarriedWithCaveat},
		"tool_name_vocabulary": {2, DispositionCarriedWithCaveat}, "provider_binding": {0, DispositionCarriedWithCaveat},
		"inactive_branch_records": {0, DispositionOmitted}, "unresolved_source_parents": {0, DispositionCarriedWithCaveat},
		"pre_compaction_history": {0, DispositionCarriedWithCaveat}, "malformed_source_lines": {0, DispositionOmitted},
		"summary_transcript": {0, DispositionCarriedWithCaveat}, "source_needs_retry": {0, DispositionCarriedWithCaveat},
	} {
		loss := lossCount(t, rollout.Losses, category)
		if loss.Count != want.count || loss.Disposition != want.disposition || strings.TrimSpace(loss.Detail) == "" {
			t.Errorf("%s = %+v, want %+v with non-empty detail", category, loss, want)
		}
	}
	if !strings.Contains(lossCount(t, rollout.Losses, "tool_name_vocabulary").Detail, "Read") {
		t.Error("tool_name_vocabulary missing Read")
	}
	for _, absent := range []string{"Private reasoning", "Subagent said this", "System notice", "no call for this", "the tool's own output", "a role this build does not classify"} {
		if strings.Contains(string(rollout.Data), absent) {
			t.Errorf("omitted %q leaked into rollout", absent)
		}
	}
}

func TestCodexRolloutRecordsTheProviderBindingItIsGiven(t *testing.T) {
	opts := testOptions()
	opts.Provider = "target-provider"
	rollout := convertCodexForTest(t, testConversation(Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Ask", Dialogue: "Ask"}), opts)
	lines := decodeRollout(t, rollout.Data)
	var meta map[string]any
	if err := json.Unmarshal(lines[0].Payload, &meta); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if meta["model_provider"] != "target-provider" ||
		lossCount(t, rollout.Losses, "provider_binding").Count != 1 ||
		payloadField(t, lines[0], "cli_version") != CodexFormatVersion {
		t.Errorf("provider binding mismatch: meta=%+v", meta)
	}
}

func TestCodexRolloutGeneratesAFreshIdentity(t *testing.T) {
	conv := testConversation(Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Ask", Dialogue: "Ask"})
	first := convertCodexForTest(t, conv, CodexTargetOptions{})
	second := convertCodexForTest(t, conv, CodexTargetOptions{})
	if first.SessionID == second.SessionID || first.SessionID == conv.Source.SessionID {
		t.Fatalf("ids not fresh: %q vs %q", first.SessionID, second.SessionID)
	}
	for _, r := range []CodexRollout{first, second} {
		parsed, err := uuid.Parse(r.SessionID)
		if err != nil || parsed.Version() != 7 {
			t.Errorf("session id %q not UUIDv7 (err=%v)", r.SessionID, err)
		}
	}
}

func TestCodexRolloutKeepsAReasoningOnlyRecordOutOfTheDialogue(t *testing.T) {
	conv := testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Ask", Dialogue: "Ask", DialogueProjected: true},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "[Thinking]\nPrivate reasoning\n[/Thinking]", DialogueProjected: true, Thinking: "Private reasoning"},
	)
	rollout := convertCodexForTest(t, conv)
	if rollout.Carried.Messages != 1 || rollout.Carried.AssistantMessages != 0 ||
		lossCount(t, rollout.Losses, "reasoning_text").Count != 1 ||
		lossCount(t, rollout.Losses, "reasoning_text").Disposition != DispositionOmitted ||
		strings.Contains(string(rollout.Data), "Private reasoning") {
		t.Errorf("reasoning-only record mishandled")
	}

	unclassified := testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Ask", Dialogue: "Ask", DialogueProjected: true},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "Spoken text"},
	)
	if !strings.Contains(string(convertCodexForTest(t, unclassified).Data), "Spoken text") {
		t.Error("unclassified record lost text")
	}

	nonDialogue := testConversation(Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "the tool's own output", DialogueProjected: true})
	rollout = convertCodexForTest(t, nonDialogue)
	if strings.Contains(string(rollout.Data), "the tool's own output") ||
		lossCount(t, rollout.Losses, "non_dialogue_content").Count != 1 ||
		lossCount(t, rollout.Losses, "empty_user_messages").Count != 0 {
		t.Errorf("non-dialogue record mishandled")
	}
}

func TestCodexRolloutKeepsALiteralThinkingBlockThroughAnInheritedReader(t *testing.T) {
	const literal = "[Thinking]\nDocumentation example\n[/Thinking]"
	for _, tc := range []struct{ name, trace string }{
		{"the trace holds none of the block's words", "private trace"},
		{"the trace holds the block's words exactly", "Documentation example"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "session_20260613_123456_00000000-0000-4000-8000-000000000001")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatalf("mkdir: %v", err)
			}
			transcript := strings.Join([]string{
				`{"role":"user","content":"Ask about the docs.","message_id":"m1"}`,
				`{"role":"assistant","content":"[Thinking]\nDocumentation example\n[/Thinking]","reasoning_content":"` + tc.trace + `","message_id":"m2","model":"vibe-model"}`,
			}, "\n") + "\n"
			p := filepath.Join(dir, "messages.jsonl")
			if err := os.WriteFile(p, []byte(transcript), 0o600); err != nil {
				t.Fatalf("write: %v", err)
			}
			cfg := fixtureConfig(t)
			cfg.AgentDirs[parser.AgentVibe] = []string{root}
			conv, err := NewSourceReader(cfg).Read(context.Background(), Ref{Provider: "vibe", ID: p})
			if err != nil || len(conv.Messages) != 2 || conv.Messages[1].Role != string(parser.RoleAssistant) {
				t.Fatalf("vibe read err=%v msgs=%d", err, len(conv.Messages))
			}
			if d := dialogueOf(conv.Messages[1]); d.Text != literal || d.State != dialogueFromContent {
				t.Errorf("dialogueOf = (%q, %v), want (%q, fromContent)", d.Text, d.State, literal)
			}
			opts := testOptions()
			opts.FallbackCwd = "/work/project"
			rollout := convertCodexForTest(t, conv, opts)
			if !strings.Contains(string(rollout.Data), "Documentation example") || lossCount(t, rollout.Losses, "reasoning_text").Count != 1 {
				t.Errorf("literal thinking block mishandled")
			}
		})
	}
}

func TestCodexRolloutReportsTheSourceLinesItsReadCouldNotProduce(t *testing.T) {
	partial := testConversation(Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Ask", Dialogue: "Ask"})
	partial.Fidelity = Fidelity{ReadFrom: "source", MalformedLines: 2, Truncated: true}
	rollout := convertCodexForTest(t, partial)
	loss := lossCount(t, rollout.Losses, "malformed_source_lines")
	if loss.Count != 2 || loss.Disposition != DispositionOmitted || !strings.Contains(loss.Detail, "truncated") {
		t.Errorf("partial malformed_source_lines = %+v", loss)
	}

	complete := testConversation(Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Ask", Dialogue: "Ask"})
	loss = lossCount(t, convertCodexForTest(t, complete).Losses, "malformed_source_lines")
	if loss.Count != 0 || !strings.Contains(loss.Detail, "readable") {
		t.Errorf("complete malformed_source_lines = %+v", loss)
	}
}

func TestCodexRolloutStampsRecordsInOneOrderedRun(t *testing.T) {
	conv := testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Later", Dialogue: "Later", Timestamp: time.Date(2026, 5, 5, 10, 0, 10, 0, time.UTC)},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "Earlier", Dialogue: "Earlier", Timestamp: time.Date(2026, 5, 5, 9, 0, 0, 0, time.UTC)},
	)
	rollout := convertCodexForTest(t, conv)
	lines := decodeRollout(t, rollout.Data)
	var prev time.Time
	stamped := 0
	for i, l := range lines {
		stamp, err := time.Parse(time.RFC3339Nano, l.Timestamp)
		if err != nil || stamp.Before(prev) {
			t.Fatalf("line %d timestamp %q invalid or earlier than %s", i+1, l.Timestamp, prev)
		}
		prev = stamp
		if strings.Contains(string(l.Payload), "Earlier") {
			stamped++
			if l.Timestamp != "2026-05-05T10:00:10Z" {
				t.Errorf("out-of-order %s stamped %s, want 2026-05-05T10:00:10Z", l.Type, l.Timestamp)
			}
		}
	}
	loss := lossCount(t, rollout.Losses, "substituted_record_instants")
	if stamped == 0 || loss.Count != stamped || loss.Disposition != DispositionCarriedWithCaveat ||
		!strings.Contains(loss.Detail, "never one this build invented") {
		t.Errorf("stamped=%d loss=%+v", stamped, loss)
	}

	ordered := testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Ask", Dialogue: "Ask", Timestamp: time.Date(2026, 5, 5, 10, 0, 10, 0, time.UTC)},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "Answer", Dialogue: "Answer", Timestamp: time.Date(2026, 5, 5, 10, 0, 11, 0, time.UTC)},
	)
	if loss := lossCount(t, convertCodexForTest(t, ordered).Losses, "substituted_record_instants"); loss.Count != 0 {
		t.Errorf("ordered substituted_record_instants = %+v", loss)
	}
}

func TestCodexRolloutWritesTheTargetsOwnViewRecordForEachMessage(t *testing.T) {
	conv := testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Ask", Dialogue: "Ask"},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "Answer", Dialogue: "Answer"},
	)
	rollout := convertCodexForTest(t, conv)
	type record struct {
		Type    string `json:"type"`
		Payload struct {
			Type    string `json:"type"`
			Role    string `json:"role"`
			Message string `json:"message"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"payload"`
	}
	var parsed []record
	for _, line := range strings.Split(strings.TrimSpace(string(rollout.Data)), "\n") {
		var one record
		if err := json.Unmarshal([]byte(line), &one); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		parsed = append(parsed, one)
	}
	for _, item := range rollout.Items {
		if item.Kind != ItemUser && item.Kind != ItemAssistant {
			continue
		}
		role, blockType, eventType := "user", "input_text", "user_message"
		if item.Kind == ItemAssistant {
			role, blockType, eventType = "assistant", "output_text", "agent_message"
		}
		models, events := 0, 0
		for _, one := range parsed {
			if one.Type == "response_item" && one.Payload.Type == "message" && one.Payload.Role == role {
				for _, b := range one.Payload.Content {
					if b.Type == blockType && b.Text == item.Text {
						models++
					}
				}
			}
			if one.Type == "event_msg" && one.Payload.Type == eventType && one.Payload.Message == item.Text {
				events++
			}
		}
		if models != 1 || events != 1 {
			t.Errorf("%s %q: models=%d events=%d, want 1/1", role, item.Text, models, events)
		}
	}
}
