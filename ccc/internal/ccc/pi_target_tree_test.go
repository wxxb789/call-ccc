package ccc

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"go.kenn.io/agentsview/internal/parser"
)

func TestPiSessionWritesTheSourcesOwnRelations(t *testing.T) {
	conv := piConv("pi",
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "start", Dialogue: "start",
			SourceUUID: "s1", Timestamp: piTestTime(0)},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "answer", Dialogue: "answer",
			SourceUUID: "s2", SourceParentUUID: "s1", Timestamp: piTestTime(1)},
		Message{Ordinal: 2, Role: string(parser.RoleAssistant), Content: "[grep: maxBackoff]",
			DialogueProjected: true, SourceUUID: "s3", SourceParentUUID: "s2", Timestamp: piTestTime(2),
			ToolCalls: []ToolCall{{ToolUseID: "toolu_1", Name: "grep", InputJSON: `{"pattern":"maxBackoff"}`}}},
		Message{Ordinal: 3, Role: string(parser.RoleUser), SourceUUID: "s4", SourceParentUUID: "s3", Timestamp: piTestTime(3),
			ToolResults: []ToolResult{{ToolUseID: "toolu_1", ContentRaw: `"internal/retry/config.go:41"`, ContentSize: 28}}},
		Message{Ordinal: 4, Role: string(parser.RoleAssistant), Content: "after the result",
			Dialogue: "after the result", SourceUUID: "s5", SourceParentUUID: "s3", Timestamp: piTestTime(4)},
		Message{Ordinal: 5, Role: string(parser.RoleAssistant), Content: "left turn", Dialogue: "left turn",
			SourceUUID: "s6", SourceParentUUID: "s2", Timestamp: piTestTime(5)},
		Message{Ordinal: 6, Role: string(parser.RoleAssistant), SourceUUID: "s7", SourceParentUUID: "s5", Timestamp: piTestTime(6)},
		Message{Ordinal: 7, Role: string(parser.RoleAssistant), Content: "after the omitted record",
			Dialogue: "after the omitted record", SourceUUID: "s8", SourceParentUUID: "s7", Timestamp: piTestTime(7)},
		Message{Ordinal: 8, Role: string(parser.RoleAssistant), Content: "parent outside the read",
			Dialogue: "parent outside the read", SourceUUID: "s9", SourceParentUUID: "gone", Timestamp: piTestTime(8)},
	)
	tree := parsePiTree(t, conv)

	for child, wantParent := range map[string]string{
		"start":                    "",
		"answer":                   "start",
		"left turn":                "answer",
		"after the omitted record": "after the result",
		"parent outside the read":  "after the omitted record",
	} {
		if got := tree.parentTextOf(t, child); got != wantParent {
			t.Errorf("parent(%q) = %q, want %q", child, got, wantParent)
		}
	}

	var resultID, resultParentID string
	for _, line := range tree.lines[1:] {
		if line.Type == "message" && strings.Contains(string(line.Message), `"role":"toolResult"`) {
			resultID = line.ID
			if line.ParentID == nil {
				t.Fatal("toolResult has nil parent")
			}
			resultParentID = *line.ParentID
		}
	}
	if resultID == "" {
		t.Fatalf("no toolResult entry:\n%s", tree.session.Data)
	}
	callBlocks := 0
	for _, line := range tree.lines[1:] {
		if line.ID != resultParentID {
			continue
		}
		var msg struct {
			Content []struct{ Type, ID string } `json:"content"`
		}
		if err := json.Unmarshal(line.Message, &msg); err != nil {
			t.Fatalf("decoding toolResult parent: %v", err)
		}
		for _, b := range msg.Content {
			if b.Type == "toolCall" && b.ID == "toolu_1" {
				callBlocks++
			}
		}
	}
	if callBlocks != 1 {
		t.Errorf("toolResult parent toolu_1 blocks = %d, want 1", callBlocks)
	}
	if got := tree.parentIDOf(t, "after the result"); got != resultID {
		t.Errorf("parent('after the result') = %q, want resultID %q", got, resultID)
	}
	if loss := lossCount(t, tree.session.Losses, "unresolved_source_parents"); loss.Count != 2 {
		t.Errorf("unresolved_source_parents = %d, want 2", loss.Count)
	}
	tree.requireOnPath(t, true, "start", "answer", "after the result", "after the omitted record", "parent outside the read")
	tree.requireOnPath(t, false, "left turn")
	if !tree.onPath[resultID] || !tree.onPath[resultParentID] {
		t.Errorf("call/result pair (%s, %s) not on walk", resultParentID, resultID)
	}
	if !strings.Contains(string(tree.session.Data), "left turn") {
		t.Error("abandoned turn dropped from file")
	}
	if got, want := strings.Join(piModelVisibleRoles(tree.session.Data), ","), "user,assistant,assistant,toolResult,assistant,assistant,assistant"; got != want {
		t.Errorf("model-visible roles = %s, want %s", got, want)
	}
}

func TestPiSessionCountsAnIdentifiedRecordTheReadLeftParentless(t *testing.T) {
	tree := parsePiTree(t, piConv("pi",
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "start", Dialogue: "start", SourceUUID: "s1", Timestamp: piTestTime(0)},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "one", Dialogue: "one", SourceUUID: "s2", SourceParentUUID: "s1", Timestamp: piTestTime(1)},
		Message{Ordinal: 2, Role: string(parser.RoleAssistant), Content: "two", Dialogue: "two", SourceUUID: "s3", Timestamp: piTestTime(2)},
	))
	if loss := lossCount(t, tree.session.Losses, "unresolved_source_parents"); loss.Count != 1 {
		t.Errorf("unresolved_source_parents = %d, want 1", loss.Count)
	}
	if got := tree.parentTextOf(t, "two"); got != "one" {
		t.Errorf("parent('two') = %q, want 'one'", got)
	}

	plain := parsePiTree(t, piConv("pi",
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "start", Dialogue: "start", Timestamp: piTestTime(0)},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "one", Dialogue: "one", Timestamp: piTestTime(1)},
		Message{Ordinal: 2, Role: string(parser.RoleAssistant), Content: "two", Dialogue: "two", Timestamp: piTestTime(2)},
	))
	if loss := lossCount(t, plain.session.Losses, "unresolved_source_parents"); loss.Count != 0 {
		t.Errorf("identity-less unresolved_source_parents = %d, want 0", loss.Count)
	}
}

func TestPiSessionChainsPastAMixedRecordToItsResult(t *testing.T) {
	tree := parsePiTree(t, piConv("claude",
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "run the tests", Dialogue: "run the tests",
			SourceUUID: "u1", Timestamp: piTestTime(0)},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "running them", Dialogue: "running them",
			SourceUUID: "a1", SourceParentUUID: "u1", Timestamp: piTestTime(1),
			ToolCalls: []ToolCall{{ToolUseID: "toolu_1", Name: "bash", InputJSON: `{"command":"go test"}`}}},
		Message{Ordinal: 2, Role: string(parser.RoleUser), Dialogue: "the output:", DialogueProjected: true,
			Content: "the output:", SourceUUID: "u2", SourceParentUUID: "a1", Timestamp: piTestTime(2),
			ToolResults: []ToolResult{{ToolUseID: "toolu_1", ContentRaw: `"ok"`, ContentSize: 4}}},
		Message{Ordinal: 3, Role: string(parser.RoleAssistant), Content: "all green", Dialogue: "all green",
			SourceUUID: "a2", SourceParentUUID: "u2", Timestamp: piTestTime(3)},
	))
	if got := tree.parentTextOf(t, "all green"); got != "ok" {
		t.Errorf("parent('all green') = %q, want 'ok'", got)
	}
	tree.requireOnPath(t, true, "ok")
	if got := strings.Join(piModelVisibleRoles(tree.session.Data), ","); got != "user,assistant,user,toolResult,assistant" {
		t.Errorf("roles = %s", got)
	}
}

func TestPiSessionChainsPastAnOmittedRecordToItsResolvedPlace(t *testing.T) {
	tree := parsePiTree(t, piConv("pi",
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "start", Dialogue: "start", SourceUUID: "u1", Timestamp: piTestTime(0)},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "[grep: maxBackoff]", DialogueProjected: true,
			SourceUUID: "c2", SourceParentUUID: "u1", Timestamp: piTestTime(1),
			ToolCalls: []ToolCall{{ToolUseID: "toolu_1", Name: "grep", InputJSON: `{"pattern":"maxBackoff"}`}}},
		Message{Ordinal: 2, Role: string(parser.RoleUser), SourceUUID: "r3", SourceParentUUID: "c2", Timestamp: piTestTime(2),
			ToolResults: []ToolResult{{ToolUseID: "toolu_1", ContentRaw: `"internal/retry/config.go:41"`, ContentSize: 28}}},
		Message{Ordinal: 3, Role: string(parser.RoleAssistant), SourceUUID: "e4", SourceParentUUID: "c2", Timestamp: piTestTime(3)},
		Message{Ordinal: 4, Role: string(parser.RoleAssistant), Content: "after the omitted record",
			Dialogue: "after the omitted record", SourceUUID: "a5", SourceParentUUID: "e4", Timestamp: piTestTime(4)},
	))
	if loss := lossCount(t, tree.session.Losses, "empty_assistant_messages"); loss.Count != 1 {
		t.Fatalf("empty_assistant_messages = %+v, want 1", loss)
	}
	if got := tree.parentTextOf(t, "after the omitted record"); got != "internal/retry/config.go:41" {
		t.Errorf("parent('after the omitted record') = %q", got)
	}
	tree.requireOnPath(t, true, "start", "internal/retry/config.go:41", "after the omitted record")
	if loss := lossCount(t, tree.session.Losses, "unresolved_source_parents"); loss.Count != 1 {
		t.Errorf("unresolved_source_parents = %+v, want 1", loss)
	}
	if got := strings.Join(piModelVisibleRoles(tree.session.Data), ","); got != "user,assistant,toolResult,assistant" {
		t.Errorf("roles = %s", got)
	}
}

func TestSourceTreeEndRecordKeepsThePlaceAndDropsTheWalk(t *testing.T) {
	tree := newSourceTree("pi")
	tree.startRecord("s0", "")
	tree.wrote("entry-0")
	tree.endRecord()
	tree.startRecord("s1", "absent")
	tree.endRecord()
	if id, ok := tree.writtenAncestor("s1"); !ok || id != "entry-0" {
		t.Errorf("writtenAncestor(s1) = (%q, %v), want (entry-0, true)", id, ok)
	}
	tree.wrote("stray")
	if tree.lastOrigin.sourceID != "" {
		t.Errorf("stray write recorded sourceID %q, want empty", tree.lastOrigin.sourceID)
	}
}

func TestPiSessionChainsPastAnOmittedRecordWithNoResolvedPlace(t *testing.T) {
	tree := parsePiTree(t, piConv("pi",
		Message{Ordinal: 0, Role: string(parser.RoleAssistant), SourceUUID: "e1", SourceParentUUID: "p3", Timestamp: piTestTime(0)},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "the recorded parent",
			Dialogue: "the recorded parent", SourceUUID: "p3", Timestamp: piTestTime(1)},
		Message{Ordinal: 2, Role: string(parser.RoleUser), Content: "middle", Dialogue: "middle",
			SourceUUID: "m2", SourceParentUUID: "p3", Timestamp: piTestTime(2)},
		Message{Ordinal: 3, Role: string(parser.RoleAssistant), Content: "after the omitted record",
			Dialogue: "after the omitted record", SourceUUID: "a4", SourceParentUUID: "e1", Timestamp: piTestTime(3)},
	))
	if loss := lossCount(t, tree.session.Losses, "empty_assistant_messages"); loss.Count != 1 {
		t.Fatalf("empty_assistant_messages = %+v, want 1", loss)
	}
	if got := tree.parentTextOf(t, "after the omitted record"); got != "the recorded parent" {
		t.Errorf("parent = %q, want 'the recorded parent'", got)
	}
	tree.requireOnPath(t, true, "the recorded parent", "after the omitted record")
	tree.requireOnPath(t, false, "middle")
	if loss := lossCount(t, tree.session.Losses, "unresolved_source_parents"); loss.Count != 1 {
		t.Errorf("unresolved_source_parents = %+v, want 1", loss)
	}
}

func TestPiSessionEndsAWalkThroughARecordedCycle(t *testing.T) {
	conv := piConv("pi",
		Message{Ordinal: 0, Role: string(parser.RoleAssistant), SourceUUID: "x1", SourceParentUUID: "x1", Timestamp: piTestTime(0)},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), SourceUUID: "y2", SourceParentUUID: "z3", Timestamp: piTestTime(1)},
		Message{Ordinal: 2, Role: string(parser.RoleAssistant), SourceUUID: "z3", SourceParentUUID: "y2", Timestamp: piTestTime(2)},
		Message{Ordinal: 3, Role: string(parser.RoleUser), Content: "middle", Dialogue: "middle", SourceUUID: "w4", Timestamp: piTestTime(3)},
		Message{Ordinal: 4, Role: string(parser.RoleAssistant), Content: "after the loop",
			Dialogue: "after the loop", SourceUUID: "a5", SourceParentUUID: "y2", Timestamp: piTestTime(4)},
	)
	type answer struct {
		session PiSession
		err     error
	}
	done := make(chan answer, 1)
	go func() {
		s, err := ConvertToPiSession(conv, PiTargetOptions{})
		done <- answer{s, err}
	}()
	var got answer
	select {
	case got = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("conversion hung on parent cycle")
	}
	if got.err != nil {
		t.Fatalf("converting: %v", got.err)
	}
	if loss := lossCount(t, got.session.Losses, "empty_assistant_messages"); loss.Count != 3 {
		t.Fatalf("empty_assistant_messages = %+v, want 3", loss)
	}
	tree := inspectPiSession(t, got.session)
	if parent := tree.parentTextOf(t, "after the loop"); parent != "middle" {
		t.Errorf("parent('after the loop') = %q, want 'middle'", parent)
	}
	if loss := lossCount(t, got.session.Losses, "unresolved_source_parents"); loss.Count != 4 {
		t.Errorf("unresolved_source_parents = %+v, want 4", loss)
	}
}

func TestPiSessionChainsThroughAToolResultAcrossAnInterveningBranch(t *testing.T) {
	base := piConv("pi",
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "start", Dialogue: "start", SourceUUID: "u1", Timestamp: piTestTime(0)},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "[grep: maxBackoff]", DialogueProjected: true,
			SourceUUID: "c2", SourceParentUUID: "u1", Timestamp: piTestTime(1),
			ToolCalls: []ToolCall{{ToolUseID: "toolu_1", Name: "grep", InputJSON: `{"pattern":"maxBackoff"}`}}},
		Message{Ordinal: 2, Role: string(parser.RoleUser), SourceUUID: "r3", SourceParentUUID: "c2", Timestamp: piTestTime(2),
			ToolResults: []ToolResult{{ToolUseID: "toolu_1", ContentRaw: `"internal/retry/config.go:41"`, ContentSize: 28}}},
		Message{Ordinal: 3, Role: string(parser.RoleAssistant), Content: "left turn", Dialogue: "left turn",
			SourceUUID: "b4", SourceParentUUID: "u1", Timestamp: piTestTime(3)},
		Message{Ordinal: 4, Role: string(parser.RoleAssistant), Content: "after the result",
			Dialogue: "after the result", SourceUUID: "d5", SourceParentUUID: "c2", Timestamp: piTestTime(4)},
	)
	tree := parsePiTree(t, base)
	if got := tree.parentTextOf(t, "after the result"); got != "internal/retry/config.go:41" {
		t.Errorf("projected parent = %q, want result text", got)
	}
	tree.requireOnPath(t, true, "start", "internal/retry/config.go:41", "after the result")
	tree.requireOnPath(t, false, "left turn")
	if !strings.Contains(string(tree.session.Data), "left turn") {
		t.Error("abandoned turn missing from file")
	}
	loss := lossCount(t, tree.session.Losses, "unresolved_source_parents")
	if loss.Count != 1 || !strings.Contains(loss.Detail, "visible ancestor") || !strings.Contains(loss.Detail, "tool result") {
		t.Errorf("unresolved_source_parents = %+v", loss)
	}

	exact := base
	exact.Source.Provider = "claude"
	exactTree := parsePiTree(t, exact)
	if got := exactTree.parentTextOf(t, "after the result"); got != "" {
		t.Errorf("exact read parent = %q, want empty (call entry)", got)
	}
	if loss := lossCount(t, exactTree.session.Losses, "unresolved_source_parents"); loss.Count != 0 {
		t.Errorf("exact read unresolved_source_parents = %+v, want 0", loss)
	}

	adjacent := func(provider string, siblingDialogue string) Conversation {
		return piConv(provider,
			Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "start", Dialogue: "start", SourceUUID: "u1", Timestamp: piTestTime(0)},
			Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "[grep: maxBackoff]", DialogueProjected: true,
				SourceUUID: "c2", SourceParentUUID: "u1", Timestamp: piTestTime(1),
				ToolCalls: []ToolCall{{ToolUseID: "toolu_1", Name: "grep", InputJSON: `{"pattern":"maxBackoff"}`}}},
			Message{Ordinal: 2, Role: string(parser.RoleUser), Content: siblingDialogue, Dialogue: siblingDialogue,
				SourceUUID: "r3", SourceParentUUID: "c2", Timestamp: piTestTime(2),
				ToolResults: []ToolResult{{ToolUseID: "toolu_1", ContentRaw: `"internal/retry/config.go:41"`, ContentSize: 28}}},
			Message{Ordinal: 3, Role: string(parser.RoleAssistant), Content: "after the result",
				Dialogue: "after the result", SourceUUID: "d4", SourceParentUUID: "c2", Timestamp: piTestTime(3)},
		)
	}
	claudeAdj := parsePiTree(t, adjacent("claude", "SIBLING-DIALOGUE"))
	if got := claudeAdj.parentTextOf(t, "after the result"); got != "" {
		t.Errorf("claude adjacent parent = %q, want empty", got)
	}
	for _, text := range []string{"SIBLING-DIALOGUE", "internal/retry/config.go:41"} {
		if !strings.Contains(string(claudeAdj.session.Data), text) {
			t.Errorf("sibling %q missing from file", text)
		}
	}
	claudeAdj.requireOnPath(t, false, "SIBLING-DIALOGUE", "internal/retry/config.go:41")
	claudeAdj.requireOnPath(t, true, "start", "after the result")
	if loss := lossCount(t, claudeAdj.session.Losses, "unresolved_source_parents"); loss.Count != 0 {
		t.Errorf("claude adjacent unresolved_source_parents = %+v, want 0", loss)
	}

	piAdj := parsePiTree(t, adjacent("pi", ""))
	if got := piAdj.parentTextOf(t, "after the result"); got != "internal/retry/config.go:41" {
		t.Errorf("pi adjacent parent = %q, want result", got)
	}
	piAdj.requireOnPath(t, true, "internal/retry/config.go:41", "after the result")
	if loss := lossCount(t, piAdj.session.Losses, "unresolved_source_parents"); loss.Count != 1 {
		t.Errorf("pi adjacent unresolved_source_parents = %+v, want 1", loss)
	}
}

func TestPiSessionKeepsAFoldedOutcomeOffAnAbandonedBranch(t *testing.T) {
	for _, tc := range []struct {
		name            string
		outcomeAsResult bool
	}{
		{"the outcome as the call's message's own results", true},
		{"the outcome as the call's summary", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			call := ToolCall{ToolUseID: "toolu_1", Name: "grep", InputJSON: `{"pattern":"maxBackoff"}`}
			if !tc.outcomeAsResult {
				call.ResultContent = `"internal/retry/config.go:41"`
				call.ResultContentSize = 28
			}
			callMsg := Message{
				Ordinal: 1, Role: string(parser.RoleAssistant), Content: "[grep: maxBackoff]", DialogueProjected: true,
				SourceUUID: "c2", SourceParentUUID: "u1", Timestamp: piTestTime(1), ToolCalls: []ToolCall{call},
			}
			if tc.outcomeAsResult {
				callMsg.ToolResults = []ToolResult{{ToolUseID: "toolu_1",
					ContentRaw: `"internal/retry/config.go:41"`, ContentSize: 28, ContentDecoded: true}}
			}
			conv := piConv("pi",
				Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "start", Dialogue: "start", SourceUUID: "u1", Timestamp: piTestTime(0)},
				callMsg,
				Message{Ordinal: 2, Role: string(parser.RoleAssistant), Content: "after", Dialogue: "after",
					SourceUUID: "d3", SourceParentUUID: "u1", Timestamp: piTestTime(2)},
			)
			conv.Fidelity.ReadFrom = "archive"

			tree := parsePiTree(t, conv)
			if got := tree.parentTextOf(t, "after"); got != "start" {
				t.Errorf("parent('after') = %q, want 'start'", got)
			}
			if !strings.Contains(string(tree.session.Data), "internal/retry/config.go:41") {
				t.Error("abandoned outcome dropped from file")
			}
			tree.requireOnPath(t, false, "internal/retry/config.go:41", "[grep: maxBackoff]")
			tree.requireOnPath(t, true, "start", "after")
			if loss := lossCount(t, tree.session.Losses, "unresolved_source_parents"); loss.Count != 0 {
				t.Errorf("unresolved_source_parents = %+v, want 0", loss)
			}
		})
	}
}

func TestPiSessionRefusesASelectedLeafOffTheLine(t *testing.T) {
	base := func(leaf Message) Conversation {
		return piConv("pi",
			Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "start", Dialogue: "start", SourceUUID: "u1", Timestamp: piTestTime(0)},
			Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "answer", Dialogue: "answer", SourceUUID: "a2", SourceParentUUID: "u1", Timestamp: piTestTime(1)},
			Message{Ordinal: 2, Role: string(parser.RoleAssistant), Content: "left turn", Dialogue: "left turn", SourceUUID: "b3", SourceParentUUID: "a2", Timestamp: piTestTime(2)},
			leaf,
		)
	}
	empty := Message{Ordinal: 3, Role: string(parser.RoleAssistant), SourceUUID: "e4", SourceParentUUID: "u1", Timestamp: piTestTime(3)}
	_, err := ConvertToPiSession(base(empty), PiTargetOptions{})
	if !errors.Is(err, ErrUnrepresentableLeaf) || !strings.Contains(err.Error(), "b3") {
		t.Fatalf("err = %v, want ErrUnrepresentableLeaf naming b3", err)
	}

	spoken := empty
	spoken.Content, spoken.Dialogue = "the last word", "the last word"
	tree := parsePiTree(t, base(spoken))
	leafID := tree.ids["the last word"]
	if leafID == "" || tree.lines[len(tree.lines)-1].ID != leafID {
		t.Errorf("last entry = %q, want leaf %q", tree.lines[len(tree.lines)-1].ID, leafID)
	}
	tree.requireOnPath(t, true, "the last word")
	tree.requireOnPath(t, false, "left turn")

	unnamed := spoken
	unnamed.SourceUUID, unnamed.SourceParentUUID = "", ""
	unnamedTree := parsePiTree(t, base(unnamed))
	if text := unnamedTree.texts[unnamedTree.lines[len(unnamedTree.lines)-1].ID]; text != "the last word" {
		t.Errorf("last entry text = %q, want 'the last word'", text)
	}
}
