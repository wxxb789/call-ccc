package ccc

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.kenn.io/agentsview/internal/parser"
)

func dialogueRecordText(line string) (string, bool) {
	var record struct {
		Type    string `json:"type"`
		Payload struct {
			Type    string `json:"type"`
			Role    string `json:"role"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"payload"`
	}
	if err := json.Unmarshal([]byte(line), &record); err != nil {
		return "", false
	}
	if record.Type != "response_item" || record.Payload.Type != "message" ||
		(record.Payload.Role != "user" && record.Payload.Role != "assistant") {
		return "", false
	}
	for _, block := range record.Payload.Content {
		if block.Text != "" {
			return block.Text, true
		}
	}
	return "", false
}

func swapFirstCodexDialogueRecords(t *testing.T, path string) (string, string) {
	t.Helper()
	installed, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading installed session: %v", err)
	}
	lines := strings.Split(strings.TrimSuffix(string(installed), "\n"), "\n")
	var indices []int
	var texts []string
	for i, line := range lines {
		if !json.Valid([]byte(line)) {
			t.Fatalf("invalid JSON line: %s", line)
		}
		if text, ok := dialogueRecordText(line); ok {
			indices = append(indices, i)
			texts = append(texts, text)
		}
	}
	if len(indices) < 2 {
		t.Fatalf("only %d dialogue record(s)", len(indices))
	}
	lines[indices[0]], lines[indices[1]] = lines[indices[1]], lines[indices[0]]
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatalf("writing mutated session: %v", err)
	}
	held := map[string]bool{}
	for _, line := range lines {
		if text, ok := dialogueRecordText(line); ok {
			held[text] = true
		}
	}
	for _, text := range texts[:2] {
		if !held[text] {
			t.Fatalf("mutated file lost %q", text)
		}
	}
	return texts[0], texts[1]
}

func TestStructureVerificationNamesWhatTheFileDoesNotHold(t *testing.T) {
	cfg := fixtureConfig(t)
	rollout, _, sessions := installCodexRolloutForTest(t, readFixtureConversation(t, claudeFixtureRef),
		"01a1e000-2222-7000-8000-000000000001")
	if v, err := VerifyCodexRolloutStructure(t.Context(), sessions, rollout, cfg); err != nil || v.State != VerificationStateVerified {
		t.Fatalf("unchanged rollout verify: err=%v state=%+v", err, v)
	}
	missing := "a message the file does not hold"
	overstated := rollout
	overstated.Items = append(append([]TargetItem(nil), rollout.Items...), TargetItem{Kind: ItemAssistant, Text: missing})
	v, err := VerifyCodexRolloutStructure(t.Context(), sessions, overstated, cfg)
	if err != nil || v.State == VerificationStateVerified ||
		!strings.Contains(v.Detail, "dialogue") || strings.Contains(v.Detail, missing) ||
		!strings.Contains(v.Detail, describeText(missing)) {
		t.Fatalf("overstated verify: err=%v state=%+v", err, v)
	}
}

func TestStructureVerificationReadsTheInstalledPathItWasGiven(t *testing.T) {
	ctx := context.Background()
	cfg := fixtureConfig(t)
	const sessionID = "01a1e000-2222-7000-8000-000000000006"
	rollout, installed, sessions := installCodexRolloutForTest(t, readFixtureConversation(t, claudeFixtureRef), sessionID)

	const marker = "a decoy session another agent wrote"
	replaced := ""
	for _, item := range rollout.Items {
		if item.Kind == ItemAssistant && strings.TrimSpace(item.Text) != "" && bytes.Contains(rollout.Data, []byte(item.Text)) {
			replaced = item.Text
			break
		}
	}
	if replaced == "" {
		t.Fatal("no replaceable assistant text found")
	}
	decoyBytes := bytes.ReplaceAll(rollout.Data, []byte(replaced), []byte(marker))
	decoy := filepath.Join(sessions, "2001", "01", "01", "rollout-2001-01-01T00-00-00-"+sessionID+".jsonl")
	if err := os.MkdirAll(filepath.Dir(decoy), 0o700); err != nil {
		t.Fatalf("mkdir decoy: %v", err)
	}
	if err := os.WriteFile(decoy, decoyBytes, 0o600); err != nil {
		t.Fatalf("write decoy: %v", err)
	}

	premise := cfg
	premise.AgentDirs = map[parser.AgentType][]string{parser.AgentCodex: {sessions}}
	premise.DisabledAgents = nil
	byID, err := NewSourceReader(premise).Read(ctx, Ref{Provider: string(parser.AgentCodex), ID: sessionID})
	if err != nil {
		t.Fatalf("reading decoy by id: %v", err)
	}
	decoyRead := false
	for _, m := range byID.Messages {
		if strings.Contains(m.Content, marker) || strings.Contains(m.Dialogue, marker) {
			decoyRead = true
		}
	}
	if !decoyRead {
		t.Fatal("premise failed: id lookup did not return decoy")
	}
	v, err := VerifyCodexRolloutStructure(ctx, sessions, rollout, cfg)
	if err != nil || v.TargetPath != installed || v.State != VerificationStateVerified {
		t.Fatalf("verify: err=%v path=%q want %q state=%+v", err, v.TargetPath, installed, v)
	}
}

func TestStructureVerificationAsksTheFileForTheMessageRecord(t *testing.T) {
	cfg := fixtureConfig(t)
	rollout, path, sessions := installCodexRolloutForTest(t, readFixtureConversation(t, claudeFixtureRef),
		"01a1e000-2222-7000-8000-000000000002")
	if v, err := VerifyCodexRolloutStructure(t.Context(), sessions, rollout, cfg); err != nil || v.State != VerificationStateVerified {
		t.Fatalf("unchanged verify: err=%v state=%+v", err, v)
	}
	dropped := ""
	for _, item := range rollout.Items {
		if item.Kind == ItemUser {
			dropped = item.Text
			break
		}
	}
	installed, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read installed: %v", err)
	}
	lines := strings.Split(strings.TrimSuffix(string(installed), "\n"), "\n")
	var mutated []string
	removed := false
	for _, line := range lines {
		if !removed {
			if text, ok := dialogueRecordText(line); ok && text == dropped {
				removed = true
				continue
			}
		}
		mutated = append(mutated, line)
	}
	if !removed || !strings.Contains(strings.Join(mutated, "\n"), dropped) {
		t.Fatalf("mutation premise failed: removed=%v", removed)
	}
	if err := os.WriteFile(path, []byte(strings.Join(mutated, "\n")+"\n"), 0o600); err != nil {
		t.Fatalf("write mutated: %v", err)
	}
	v, err := VerifyCodexRolloutStructure(t.Context(), sessions, rollout, cfg)
	if err != nil || v.State == VerificationStateVerified ||
		!strings.Contains(v.Detail, "dialogue") ||
		!strings.Contains(v.Detail, describeText(dropped)) ||
		strings.Contains(v.Detail, dropped) {
		t.Fatalf("mutated verify: err=%v state=%+v", err, v)
	}
}

func TestStructureVerificationReportsDialogueRecordsOutOfOrder(t *testing.T) {
	cfg := fixtureConfig(t)
	const (
		first  = "# AGENTS.md\nThe retry policy lives in internal/retry/policy.go."
		second = "# AGENTS.md\nThe retry budget is a constant in internal/retry/budget.go."
		answer = "I read both notes."
	)
	cases := []struct {
		name            string
		conv            func() Conversation
		sessionID       string
		wantNotVerbatim int
	}{
		{
			name: "a document whose prompts the reader projects away",
			conv: func() Conversation {
				return testConversation(
					Message{Ordinal: 0, Role: string(parser.RoleUser), Content: first, Dialogue: first},
					Message{Ordinal: 1, Role: string(parser.RoleUser), Content: second, Dialogue: second},
					Message{Ordinal: 2, Role: string(parser.RoleAssistant), Content: answer, Dialogue: answer},
				)
			},
			sessionID:       "01a1e000-2222-7000-8000-000000000004",
			wantNotVerbatim: 2,
		},
		{
			name:      "a fixture whose first two records are swapped",
			conv:      func() Conversation { return readFixtureConversation(t, claudeFixtureRef) },
			sessionID: "01a1e000-2222-7000-8000-000000000003",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rollout, path, sessions := installCodexRolloutForTest(t, tc.conv(), tc.sessionID)
			v, err := VerifyCodexRolloutStructure(t.Context(), sessions, rollout, cfg)
			if err != nil || v.State != VerificationStateVerified || v.NotReadBackVerbatim != tc.wantNotVerbatim {
				t.Fatalf("initial verify: err=%v state=%+v", err, v)
			}
			swappedFirst, _ := swapFirstCodexDialogueRecords(t, path)
			v, err = VerifyCodexRolloutStructure(t.Context(), sessions, rollout, cfg)
			if err != nil || v.State == VerificationStateVerified ||
				!strings.Contains(v.Detail, "out of order") ||
				!strings.Contains(v.Detail, describeText(swappedFirst)) ||
				strings.Contains(v.Detail, swappedFirst) {
				t.Fatalf("swapped verify: err=%v state=%+v", err, v)
			}
		})
	}
}

func TestStructureVerificationCountsAnOmittedEnvelopeBesideItsOwnTextOnce(t *testing.T) {
	cfg := fixtureConfig(t)
	for _, tc := range []struct {
		name    string
		prompts []string
		shown   int
	}{
		{"the omitted prompt is followed by one turn carrying its text", []string{"# AGENTS.md\nhello", "hello"}, 1},
		{"the omitted prompt is followed by two turns carrying the same text", []string{"# AGENTS.md\nhello", "hello", "hello"}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			msgs := make([]Message, 0, len(tc.prompts)+1)
			for i, p := range tc.prompts {
				msgs = append(msgs, Message{Ordinal: i, Role: string(parser.RoleUser), Content: p, Dialogue: p})
			}
			msgs = append(msgs, Message{Ordinal: len(msgs), Role: string(parser.RoleAssistant), Content: "I read the policy.", Dialogue: "I read the policy."})
			rollout, _, sessions := installCodexRolloutForTest(t, testConversation(msgs...), "01a1e000-2222-7000-8000-000000000005")
			written := 0
			for _, item := range rollout.Items {
				if item.Kind == ItemUser {
					written++
				}
			}
			if written != len(tc.prompts) {
				t.Fatalf("wrote %d user items, want %d", written, len(tc.prompts))
			}
			v, err := VerifyCodexRolloutStructure(t.Context(), sessions, rollout, cfg)
			if err != nil || v.ReadBack.UserMessages != tc.shown || v.State != VerificationStateVerified ||
				v.NotReadBackVerbatim != 1 || !strings.Contains(v.Detail, "1 written message(s)") {
				t.Fatalf("verify: err=%v state=%+v", err, v)
			}
		})
	}
}

func TestContinueOmitsOutputTheInheritedReaderCannotReadBack(t *testing.T) {
	cfg, _ := claudeBashTranscript(t, "\n", false)
	result := continueCodex(t, ContinueOptions{Ref: claudeFixtureRef, Config: cfg, Verify: VerifyNone})
	if result.Conversion.Carried.ToolResults != 0 ||
		lossCount(t, result.Conversion.Losses, "whitespace_only_tool_results").Count != 1 ||
		lossCount(t, result.Conversion.Losses, "whitespace_only_tool_results").Disposition != DispositionOmitted ||
		lossCount(t, result.Conversion.Losses, "empty_tool_results").Count != 0 {
		t.Errorf("unexpected losses/carried: carried=%+v losses=%+v", result.Conversion.Carried, result.Conversion.Losses)
	}
	installed, err := os.ReadFile(result.Installation.Path)
	if err != nil {
		t.Fatalf("read installed: %v", err)
	}
	if strings.Contains(string(installed), codexItemFunctionOutput) ||
		result.Verification.Structure.State != VerificationStateVerified ||
		result.Verification.Structure.ReadBack.ToolResults != 0 {
		t.Errorf("installed=%s struct=%+v", installed, result.Verification.Structure)
	}
	for _, w := range result.Warnings {
		if strings.Contains(w, "was not shown to hold every piece of evidence") {
			t.Errorf("unexpected missing-evidence warning: %q", w)
		}
	}
}

func TestContinueOmitsDialogueTheInheritedReaderReadsAsNothing(t *testing.T) {
	cfg, _ := writeClaudeTranscript(t, claudeTranscriptShape{resultOutput: "PASS\n", blankDialogue: true})
	result := continueCodex(t, ContinueOptions{Ref: claudeFixtureRef, Config: cfg, Verify: VerifyNone})
	loss := lossCount(t, result.Conversion.Losses, "whitespace_only_dialogue")
	if loss.Count != 1 || loss.Disposition != DispositionOmitted ||
		result.Conversion.Carried.Messages != 1 ||
		result.Conversion.Carried.ToolCalls != 1 || result.Conversion.Carried.ToolResults != 1 ||
		result.Verification.Structure.State != VerificationStateVerified {
		t.Errorf("loss=%+v carried=%+v struct=%+v", loss, result.Conversion.Carried, result.Verification.Structure)
	}
}

func TestContinueRoundTripsACompactionSummaryTheReaderTrims(t *testing.T) {
	cfg, _ := writeClaudeTranscript(t, claudeTranscriptShape{resultOutput: "PASS\n", compactSummary: "Summary of the work so far.\n"})
	result := continueCodex(t, ContinueOptions{Ref: claudeFixtureRef, Config: cfg, Verify: VerifyNone})
	if result.Conversion.Carried.CompactionBoundaries != 1 || result.Verification.Structure.State != VerificationStateVerified {
		t.Fatalf("carried=%+v struct=%+v", result.Conversion.Carried, result.Verification.Structure)
	}
	installed, err := os.ReadFile(result.Installation.Path)
	if err != nil || !strings.Contains(string(installed), `Summary of the work so far.\n`) {
		t.Errorf("summary not preserved verbatim: err=%v", err)
	}
}

func TestCodexRoundTripFoldsAnEmptyArgumentObjectAsNoArguments(t *testing.T) {
	conv := testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Ask", Dialogue: "Ask"},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "[Read: /x]",
			ToolCalls: []ToolCall{{ToolUseID: "toolu_1", Name: "Read"}}},
		Message{Ordinal: 2, Role: string(parser.RoleUser),
			ToolResults: []ToolResult{{ToolUseID: "toolu_1", ContentRaw: "the read's output"}}},
	)
	rollout, _, sessions := installCodexRolloutForTest(t, conv, "")
	if loss := lossCount(t, rollout.Losses, "empty_tool_inputs"); loss.Count != 1 {
		t.Fatalf("empty_tool_inputs = %+v, want 1", loss)
	}
	if v, err := VerifyCodexRolloutStructure(t.Context(), sessions, rollout, fixtureConfig(t)); err != nil || v.State != VerificationStateVerified {
		t.Fatalf("verify: err=%v state=%+v", err, v)
	}
}
