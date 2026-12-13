package ccc

import (
	"strings"
	"testing"

	"go.kenn.io/agentsview/internal/parser"
)

func TestCodexRolloutKeepsAnActiveResultAcrossAnInterveningBranch(t *testing.T) {
	baseMsgs := []Message{
		{Ordinal: 0, Role: string(parser.RoleUser), Content: "start", Dialogue: "start", SourceUUID: "u1"},
		{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "[grep: maxBackoff]", DialogueProjected: true, SourceUUID: "c2", SourceParentUUID: "u1",
			ToolCalls: []ToolCall{{ToolUseID: "toolu_1", Name: "grep", InputJSON: `{"pattern":"maxBackoff"}`}}},
		{Ordinal: 2, Role: string(parser.RoleUser), SourceUUID: "r3", SourceParentUUID: "c2",
			ToolResults: []ToolResult{{ToolUseID: "toolu_1", ContentRaw: `"internal/retry/config.go:41"`, ContentSize: 28}}},
		{Ordinal: 3, Role: string(parser.RoleAssistant), Content: "left turn", Dialogue: "left turn", SourceUUID: "b4", SourceParentUUID: "u1"},
		{Ordinal: 4, Role: string(parser.RoleAssistant), Content: "after the result", Dialogue: "after the result", SourceUUID: "d5", SourceParentUUID: "c2"},
	}

	piConv := testConversation(baseMsgs...)
	piConv.Source.Provider = string(parser.AgentPi)
	rollout := convertCodexForTest(t, piConv)
	unresolved := lossCount(t, rollout.Losses, "unresolved_source_parents")
	if lossCount(t, rollout.Losses, "inactive_branch_records").Count != 1 ||
		unresolved.Count != 1 || unresolved.Disposition != DispositionCarriedWithCaveat ||
		!strings.Contains(unresolved.Detail, "visible ancestor") || !strings.Contains(unresolved.Detail, "does not hold") ||
		!strings.Contains(string(rollout.Data), "internal/retry/config.go:41") ||
		strings.Contains(string(rollout.Data), "left turn") || rollout.Carried.ToolResults != 1 {
		t.Errorf("pi intervening branch failed: unresolved=%+v carried=%+v", unresolved, rollout.Carried)
	}

	exact := testConversation(baseMsgs...)
	exact.Source.Provider = "claude"
	rollout = convertCodexForTest(t, exact)
	if lossCount(t, rollout.Losses, "inactive_branch_records").Count != 2 ||
		lossCount(t, rollout.Losses, "unresolved_source_parents").Count != 0 ||
		strings.Contains(string(rollout.Data), "internal/retry/config.go:41") {
		t.Errorf("claude exact branch failed")
	}

	adjacent := testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "start", Dialogue: "start", SourceUUID: "u1"},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "[grep: maxBackoff]", DialogueProjected: true, SourceUUID: "c2", SourceParentUUID: "u1",
			ToolCalls: []ToolCall{{ToolUseID: "toolu_1", Name: "grep", InputJSON: `{"pattern":"maxBackoff"}`}}},
		Message{Ordinal: 2, Role: string(parser.RoleUser), Content: "SIBLING-DIALOGUE", Dialogue: "SIBLING-DIALOGUE", SourceUUID: "r3", SourceParentUUID: "c2",
			ToolResults: []ToolResult{{ToolUseID: "toolu_1", ContentRaw: `"internal/retry/config.go:41"`, ContentSize: 28}}},
		Message{Ordinal: 3, Role: string(parser.RoleAssistant), Content: "after the result", Dialogue: "after the result", SourceUUID: "d4", SourceParentUUID: "c2"},
	)
	rollout = convertCodexForTest(t, adjacent)
	if lossCount(t, rollout.Losses, "inactive_branch_records").Count != 1 ||
		lossCount(t, rollout.Losses, "unresolved_source_parents").Count != 0 ||
		strings.Contains(string(rollout.Data), "SIBLING-DIALOGUE") ||
		strings.Contains(string(rollout.Data), "internal/retry/config.go:41") {
		t.Errorf("exact adjacent branch failed")
	}

	projAdj := testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "start", Dialogue: "start", SourceUUID: "u1"},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "[grep: maxBackoff]", DialogueProjected: true, SourceUUID: "c2", SourceParentUUID: "u1",
			ToolCalls: []ToolCall{{ToolUseID: "toolu_1", Name: "grep", InputJSON: `{"pattern":"maxBackoff"}`}}},
		Message{Ordinal: 2, Role: string(parser.RoleUser), SourceUUID: "r3", SourceParentUUID: "c2",
			ToolResults: []ToolResult{{ToolUseID: "toolu_1", ContentRaw: `"internal/retry/config.go:41"`, ContentSize: 28}}},
		Message{Ordinal: 3, Role: string(parser.RoleAssistant), Content: "after the result", Dialogue: "after the result", SourceUUID: "d4", SourceParentUUID: "c2"},
	)
	projAdj.Source.Provider = string(parser.AgentPi)
	rollout = convertCodexForTest(t, projAdj)
	if !strings.Contains(string(rollout.Data), "internal/retry/config.go:41") ||
		lossCount(t, rollout.Losses, "inactive_branch_records").Count != 0 ||
		lossCount(t, rollout.Losses, "unresolved_source_parents").Count != 1 {
		t.Errorf("projected adjacent branch failed")
	}
}

func TestCodexRolloutOmitsAFoldedOutcomeOnAnAbandonedBranch(t *testing.T) {
	conv := testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "start", Dialogue: "start", SourceUUID: "u1"},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "[grep: maxBackoff]", DialogueProjected: true, SourceUUID: "c2", SourceParentUUID: "u1",
			ToolCalls:   []ToolCall{{ToolUseID: "toolu_1", Name: "grep", InputJSON: `{"pattern":"maxBackoff"}`}},
			ToolResults: []ToolResult{{ToolUseID: "toolu_1", ContentRaw: `"internal/retry/config.go:41"`, ContentSize: 28, ContentDecoded: true}}},
		Message{Ordinal: 2, Role: string(parser.RoleAssistant), Content: "after the branch", Dialogue: "after the branch", SourceUUID: "d3", SourceParentUUID: "u1"},
	)
	conv.Source.Provider = string(parser.AgentPi)
	rollout := convertCodexForTest(t, conv)
	data := string(rollout.Data)
	if lossCount(t, rollout.Losses, "inactive_branch_records").Count != 1 ||
		lossCount(t, rollout.Losses, "unresolved_source_parents").Count != 0 ||
		strings.Contains(data, "[grep: maxBackoff]") || strings.Contains(data, "internal/retry/config.go:41") ||
		!strings.Contains(data, "start") || !strings.Contains(data, "after the branch") {
		t.Errorf("folded abandoned outcome check failed")
	}
}

func TestCodexRolloutCountsThePlacesItsWalkCouldNotAnswer(t *testing.T) {
	conv := testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "start", Dialogue: "start", SourceUUID: "u1"},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "one", Dialogue: "one", SourceUUID: "a2", SourceParentUUID: "u1"},
		Message{Ordinal: 2, Role: string(parser.RoleAssistant), Content: "two", Dialogue: "two", SourceUUID: "a3"},
		Message{Ordinal: 3, Role: string(parser.RoleAssistant), Content: "three", Dialogue: "three", SourceUUID: "a4", SourceParentUUID: "gone"},
	)
	rollout := convertCodexForTest(t, conv)
	loss := lossCount(t, rollout.Losses, "unresolved_source_parents")
	if loss.Count != 2 || loss.Disposition != DispositionCarriedWithCaveat ||
		!strings.Contains(loss.Detail, "not the conversation's first") || !strings.Contains(loss.Detail, "does not hold") ||
		lossCount(t, rollout.Losses, "inactive_branch_records").Count != 0 {
		t.Errorf("unresolved_source_parents = %+v", loss)
	}
	for _, text := range []string{"start", "one", "two", "three"} {
		if !strings.Contains(string(rollout.Data), text) {
			t.Errorf("missing %q", text)
		}
	}

	plain := testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "start", Dialogue: "start"},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "one", Dialogue: "one"},
	)
	if loss := lossCount(t, convertCodexForTest(t, plain).Losses, "unresolved_source_parents"); loss.Count != 0 {
		t.Errorf("identity-less unresolved_source_parents = %+v", loss)
	}
}
