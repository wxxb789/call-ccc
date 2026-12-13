package ccc

import (
	"strings"
	"testing"

	"go.kenn.io/agentsview/internal/config"
)

func TestCompareMessagesNamesEveryDifference(t *testing.T) {
	const (
		toolUseID      = "toolu_01Compared000000000000001"
		otherToolUseID = "toolu_01Compared000000000000002"
	)
	clone := func(msgs []Message) []Message {
		out := append([]Message(nil), msgs...)
		for i := range out {
			out[i].ToolCalls = append([]ToolCall(nil), out[i].ToolCalls...)
			out[i].ToolResults = append([]ToolResult(nil), out[i].ToolResults...)
		}
		return out
	}
	base := []Message{
		{Ordinal: 0, Role: "user", Content: "summarize the retry policy"},
		{Ordinal: 1, Role: "assistant", Content: "I will read it first.",
			ToolCalls: []ToolCall{{ToolUseID: toolUseID, Name: "Read"}}},
	}
	resultOnly := Message{Ordinal: 2, Role: "user",
		ToolResults: []ToolResult{{ToolUseID: toolUseID, Source: "tool_result", ContentSize: 37}}}
	foldedPass := Message{Ordinal: 2, Role: "user",
		ToolResults: []ToolResult{{ToolUseID: toolUseID, Source: "tool_result", ContentRaw: `"PASS"`, ContentSize: 4}}}

	cases := []struct {
		name         string
		source       func() []Message
		archived     func() []Message
		wantSame     bool
		wantFolded   int
		wantWarnings []string
	}{
		{
			name:   "a message only the archive has",
			source: func() []Message { return clone(base) },
			archived: func() []Message {
				return append(clone(base), Message{Ordinal: 2, Role: "assistant", Content: "a row the source lost"})
			},
			wantWarnings: []string{"archive message #2 is not in the source read"},
		},
		{
			name:   "a message both reads have but disagree about",
			source: func() []Message { return clone(base) },
			archived: func() []Message {
				m := clone(base)
				m[0].Content = "summarize the retry policy, briefly"
				return m
			},
			wantWarnings: []string{"archive message #0 differs from the source"},
		},
		{
			name:         "a text message only the source has",
			source:       func() []Message { return append(clone(base), Message{Ordinal: 2, Role: "assistant", Content: "later"}) },
			archived:     func() []Message { return clone(base) },
			wantWarnings: []string{"source message #2 is not in the archive"},
		},
		{
			name:   "a result row the archive folded onto its call",
			source: func() []Message { return append(clone(base), resultOnly) },
			archived: func() []Message {
				m := clone(base)
				m[1].ToolResults = []ToolResult{{ToolUseID: toolUseID, Source: "tool_result", ContentSize: 37}}
				return m
			},
			wantSame: true, wantFolded: 1,
		},
		{
			name:         "a result row the archive never received",
			source:       func() []Message { return append(clone(base), resultOnly) },
			archived:     func() []Message { return clone(base) },
			wantWarnings: []string{toolUseID},
		},
		{
			name: "an attached result the archive never received",
			source: func() []Message {
				m := clone(base)
				m[1].ToolResults = []ToolResult{{ToolUseID: toolUseID, Source: "function_call_output", ContentRaw: "30\n", ContentSize: 3}}
				return m
			},
			archived:     func() []Message { return clone(base) },
			wantWarnings: []string{"archive message #1 does not hold the tool result", toolUseID},
		},
		{
			name: "an attached result the archive holds on the same row",
			source: func() []Message {
				m := clone(base)
				m[1].ToolResults = []ToolResult{{ToolUseID: toolUseID, Source: "function_call_output", ContentSize: 3}}
				return m
			},
			archived: func() []Message {
				m := clone(base)
				m[1].ToolResults = []ToolResult{{ToolUseID: toolUseID, Source: "tool_result", ContentSize: 3}}
				return m
			},
			wantSame: true,
		},
		{
			name: "an attached result both reads show and disagree about",
			source: func() []Message {
				m := clone(base)
				m[1].ToolResults = []ToolResult{{ToolUseID: toolUseID, Source: "function_call_output", ContentRaw: "30\n", ContentSize: 3}}
				return m
			},
			archived: func() []Message {
				m := clone(base)
				m[1].ToolResults = []ToolResult{{ToolUseID: toolUseID, Source: "function_call_output", ContentRaw: "31\n", ContentSize: 3}}
				return m
			},
			wantWarnings: []string{"different body for tool result", toolUseID},
		},
		{
			name: "a body only the archive shows is not a difference",
			source: func() []Message {
				m := clone(base)
				m[1].ToolResults = []ToolResult{{ToolUseID: toolUseID, Source: "function_call_output", ContentSize: 3}}
				return m
			},
			archived: func() []Message {
				m := clone(base)
				m[1].ToolResults = []ToolResult{{ToolUseID: toolUseID, Source: "function_call_output", ContentRaw: "30\n", ContentSize: 3}}
				return m
			},
			wantSame: true,
		},
		{
			name: "two archived bodies under one key, one of them the source's",
			source: func() []Message {
				m := clone(base)
				m[1].ToolResults = []ToolResult{{ToolUseID: toolUseID, Source: "function_call_output", ContentRaw: "30\n", ContentSize: 3}}
				return m
			},
			archived: func() []Message {
				m := clone(base)
				m[1].ToolResults = []ToolResult{
					{ToolUseID: toolUseID, Source: "tool_result", ContentRaw: "30\n", ContentSize: 3},
					{ToolUseID: toolUseID, Source: "tool_result", ContentRaw: "31\n", ContentSize: 3},
				}
				return m
			},
			wantSame: true,
		},
		{
			name: "an attached result the archive stores in the decoded spelling",
			source: func() []Message {
				m := clone(base)
				m[1].ToolResults = []ToolResult{{ToolUseID: toolUseID, Source: "function_call_output", ContentRaw: `"30\n"`, ContentSize: 3}}
				return m
			},
			archived: func() []Message {
				m := clone(base)
				m[1].ToolResults = []ToolResult{{ToolUseID: toolUseID, Source: "tool_result", ContentRaw: "30\n", ContentSize: 3}}
				return m
			},
			wantSame: true,
		},
		{
			name: "a summarized call body on a row both reads have is not compared",
			source: func() []Message {
				m := clone(base)
				m[1].ToolResults = []ToolResult{{ToolUseID: toolUseID, Source: "function_call_output", ContentRaw: "30\n", ContentSize: 3}}
				return m
			},
			archived: func() []Message {
				m := clone(base)
				m[1].ToolCalls = []ToolCall{{ToolUseID: toolUseID, Name: "Read", ResultContent: "agent-1:\n30\n\nagent-2:\n40\n", ResultContentSize: 3}}
				return m
			},
			wantSame: true,
		},
		{
			name:   "a folded result whose body the two reads disagree about",
			source: func() []Message { return append(clone(base), foldedPass) },
			archived: func() []Message {
				m := clone(base)
				m[1].ToolCalls = []ToolCall{{ToolUseID: toolUseID, Name: "Read", ResultContent: "FAIL", ResultContentSize: 4}}
				return m
			},
			wantFolded: 1, wantWarnings: []string{"different body", toolUseID},
		},
		{
			name:   "a folded result whose archive body is an event on the call",
			source: func() []Message { return append(clone(base), foldedPass) },
			archived: func() []Message {
				m := clone(base)
				m[1].ToolResults = []ToolResult{{ToolUseID: toolUseID, Source: "tool_result", ContentRaw: "FAIL", ContentSize: 4}}
				return m
			},
			wantFolded: 1, wantWarnings: []string{toolUseID},
		},
		{
			name:   "a folded result whose body the archive narrowed away",
			source: func() []Message { return append(clone(base), foldedPass) },
			archived: func() []Message {
				m := clone(base)
				m[1].ToolCalls = []ToolCall{{ToolUseID: toolUseID, Name: "Read", ResultContentSize: 4}}
				return m
			},
			wantSame: true, wantFolded: 1,
		},
		{
			name: "an attached result whose outcome only the archive records",
			source: func() []Message {
				m := clone(base)
				m[1].ToolResults = []ToolResult{{ToolUseID: toolUseID, Source: "function_call_output", ContentRaw: "30\n", ContentSize: 3}}
				return m
			},
			archived: func() []Message {
				m := clone(base)
				m[1].ToolResults = []ToolResult{{ToolUseID: toolUseID, Source: "function_call_output", Status: "errored", ContentRaw: "30\n", ContentSize: 3}}
				return m
			},
			wantWarnings: []string{"records a different outcome", toolUseID, "errored", "no status"},
		},
		{
			name: "an attached result whose outcome only the source records",
			source: func() []Message {
				m := clone(base)
				m[1].ToolResults = []ToolResult{{ToolUseID: toolUseID, Source: "function_call_output", Status: "errored", ContentRaw: "30\n", ContentSize: 3}}
				return m
			},
			archived: func() []Message {
				m := clone(base)
				m[1].ToolResults = []ToolResult{{ToolUseID: toolUseID, Source: "function_call_output", ContentRaw: "30\n", ContentSize: 3}}
				return m
			},
			wantWarnings: []string{"records a different outcome", "errored", "no status"},
		},
		{
			name: "an attached result both reads record as errored",
			source: func() []Message {
				m := clone(base)
				m[1].ToolResults = []ToolResult{{ToolUseID: toolUseID, Source: "function_call_output", Status: "errored", ContentRaw: "30\n", ContentSize: 3}}
				return m
			},
			archived: func() []Message {
				m := clone(base)
				m[1].ToolResults = []ToolResult{{ToolUseID: toolUseID, Source: "function_call_output", Status: "errored", ContentRaw: "30\n", ContentSize: 3}}
				return m
			},
			wantSame: true,
		},
		{
			name: "an extra archived outcome under one key",
			source: func() []Message {
				m := clone(base)
				m[1].ToolResults = []ToolResult{{ToolUseID: toolUseID, Source: "function_call_output", Status: "errored", ContentRaw: "30\n", ContentSize: 3}}
				return m
			},
			archived: func() []Message {
				m := clone(base)
				m[1].ToolResults = []ToolResult{
					{ToolUseID: toolUseID, Source: "tool_result", Status: "errored", ContentRaw: "30\n", ContentSize: 3},
					{ToolUseID: toolUseID, Source: "tool_result", ContentRaw: "31\n", ContentSize: 3},
				}
				return m
			},
			wantWarnings: []string{"records a different outcome"},
		},
		{
			name: "a result the archive holds only on its call row has no outcome to compare",
			source: func() []Message {
				m := clone(base)
				m[1].ToolResults = []ToolResult{{ToolUseID: toolUseID, Source: "function_call_output", Status: "errored", ContentRaw: "30\n", ContentSize: 3}}
				return m
			},
			archived: func() []Message {
				m := clone(base)
				m[1].ToolCalls = []ToolCall{{ToolUseID: toolUseID, Name: "Read", ResultContent: "30\n", ResultContentSize: 3}}
				return m
			},
			wantSame: true,
		},
		{
			name:   "a folded result whose outcome the two reads disagree about",
			source: func() []Message { return append(clone(base), foldedPass) },
			archived: func() []Message {
				m := clone(base)
				m[1].ToolResults = []ToolResult{{ToolUseID: toolUseID, Source: "tool_result", Status: "errored", ContentRaw: "PASS", ContentSize: 4}}
				return m
			},
			wantFolded: 1, wantWarnings: []string{"records a different outcome for tool result", toolUseID, "of source message #2"},
		},
		{
			name:   "a tool call only the archive holds",
			source: func() []Message { return clone(base) },
			archived: func() []Message {
				m := clone(base)
				m[1].ToolCalls = []ToolCall{{ToolUseID: toolUseID, Name: "Read"}, {ToolUseID: otherToolUseID, Name: "Bash"}}
				return m
			},
			wantWarnings: []string{"the archive holds a tool call the source read does not", otherToolUseID},
		},
		{
			name:   "a tool call the two reads name differently",
			source: func() []Message { return clone(base) },
			archived: func() []Message {
				m := clone(base)
				m[1].ToolCalls = []ToolCall{{ToolUseID: toolUseID, Name: "Bash"}}
				return m
			},
			wantWarnings: []string{`named "Bash" in the archive and "Read" in the source`},
		},
		{
			name: "a call whose retained input the two reads disagree about",
			source: func() []Message {
				m := clone(base)
				m[1].ToolCalls = []ToolCall{{ToolUseID: toolUseID, Name: "Edit", InputJSON: `{"file_path":"/work/project/retry.go","old_string":"cap = 3","new_string":"cap = 5"}`}}
				return m
			},
			archived: func() []Message {
				m := clone(base)
				m[1].ToolCalls = []ToolCall{{ToolUseID: toolUseID, Name: "Edit", InputJSON: `{"file_path":"/work/project/retry.go","old_string":"cap = 3","new_string":"cap = 9"}`}}
				return m
			},
			wantWarnings: []string{"carries a different input in the archive than in the source", toolUseID},
		},
		{
			name: "a call whose input only the archive retains",
			source: func() []Message {
				m := clone(base)
				m[1].ToolCalls = []ToolCall{{ToolUseID: toolUseID, Name: "Read"}}
				return m
			},
			archived: func() []Message {
				m := clone(base)
				m[1].ToolCalls = []ToolCall{{ToolUseID: toolUseID, Name: "Read", InputJSON: `{"file_path":"/work/project/retry.go"}`}}
				return m
			},
			wantSame: true,
		},
		{
			name:   "a result the archive holds and the source read does not",
			source: func() []Message { return clone(base) },
			archived: func() []Message {
				m := clone(base)
				m[1].ToolResults = []ToolResult{{ToolUseID: toolUseID, Source: "function_call_output", ContentRaw: "30\n", ContentSize: 3}}
				return m
			},
			wantWarnings: []string{"holds the tool result(s) the source read does not", toolUseID},
		},
		{
			name:   "a result the archive folded and the source has no row for",
			source: func() []Message { return clone(base) },
			archived: func() []Message {
				m := clone(base)
				m[1].ToolResults = []ToolResult{{ToolUseID: toolUseID, Source: "tool_result", ContentRaw: "PASS", ContentSize: 4}}
				return m
			},
			wantWarnings: []string{toolUseID},
		},
		{
			name:   "an archived result the source holds on a folded row",
			source: func() []Message { return append(clone(base), foldedPass) },
			archived: func() []Message {
				m := clone(base)
				m[1].ToolResults = []ToolResult{{ToolUseID: toolUseID, Source: "tool_result", ContentRaw: "PASS", ContentSize: 4}}
				return m
			},
			wantSame: true, wantFolded: 1,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			same, folded, warnings := compareMessages(tc.source(), tc.archived())
			if same != tc.wantSame || folded != tc.wantFolded {
				t.Errorf("same=%v folded=%d, want same=%v folded=%d (warnings=%v)",
					same, folded, tc.wantSame, tc.wantFolded, warnings)
			}
			if len(tc.wantWarnings) == 0 {
				if len(warnings) != 0 {
					t.Errorf("unexpected warnings: %v", warnings)
				}
				return
			}
			if len(warnings) != 1 {
				t.Fatalf("warnings = %v, want 1 warning", warnings)
			}
			for _, needle := range tc.wantWarnings {
				if !strings.Contains(warnings[0], needle) {
					t.Errorf("warning %q does not contain %q", warnings[0], needle)
				}
			}
		})
	}
}

func assertArchiveComparison(
	t *testing.T, ref Ref, cfg config.Config, archivePath string,
	wantSame bool, wantFolded int, mustContain, mustNotContain []string,
) {
	t.Helper()
	inspection := inspectForTest(t, InspectOptions{Ref: ref, Config: cfg, ArchivePath: archivePath})
	if inspection.Source == nil || inspection.Archive == nil {
		t.Fatalf("source=%v archive=%v warnings=%v, want both",
			inspection.Source != nil, inspection.Archive != nil, inspection.Warnings)
	}
	archived := inspection.Archive
	if archived.SameMessagesAsSource == nil || *archived.SameMessagesAsSource != wantSame {
		t.Errorf("same_messages_as_source = %v, want %v (warnings: %v)",
			archived.SameMessagesAsSource, wantSame, archived.Warnings)
	}
	if archived.FoldedToolResults != wantFolded {
		t.Errorf("folded tool results = %d, want %d", archived.FoldedToolResults, wantFolded)
	}
	warnings := strings.Join(inspection.Warnings, "\n")
	for _, needle := range mustContain {
		if !strings.Contains(warnings, needle) {
			t.Errorf("warnings missing %q: %v", needle, inspection.Warnings)
		}
	}
	for _, needle := range mustNotContain {
		if strings.Contains(warnings, needle) {
			t.Errorf("warnings unexpectedly contain %q: %v", needle, inspection.Warnings)
		}
	}
}

func TestInspectDoesNotCallAStaleArchiveFolded(t *testing.T) {
	cfgStale, staleFile := claudeTranscript(t, false)
	cfgFull, _ := claudeTranscript(t, true)
	_, archivePath := ingestFile(t, cfgStale, staleFile)
	assertArchiveComparison(t, claudeFixtureRef, cfgFull, archivePath, false, 0,
		[]string{"the archive does not hold"}, []string{"folded into their tool call"})
}

func TestInspectReportsADifferentFoldedResultBody(t *testing.T) {
	archiveCfg, archiveFile := claudeBashTranscript(t, "PASS\n", false)
	changedCfg, changedFile := claudeBashTranscript(t, "FAIL\n", false)
	if archiveFile == changedFile {
		t.Fatal("the two transcripts are the same file")
	}
	_, archivePath := ingestFile(t, archiveCfg, archiveFile)

	t.Run("unchanged transcript", func(t *testing.T) {
		assertArchiveComparison(t, claudeFixtureRef, archiveCfg, archivePath, true, 1, nil, []string{"different body"})
	})
	t.Run("changed outcome", func(t *testing.T) {
		assertArchiveComparison(t, claudeFixtureRef, changedCfg, archivePath, false, 1, []string{"different body", "toolu_01Folded"}, nil)
	})
}

func TestInspectReportsADifferentFoldedResultOutcome(t *testing.T) {
	erroredCfg, erroredFile := claudeBashTranscript(t, "PASS\n", true)
	successCfg, successFile := claudeBashTranscript(t, "PASS\n", false)
	if erroredFile == successFile {
		t.Fatal("the two transcripts are the same file")
	}
	_, archivePath := ingestFile(t, erroredCfg, erroredFile)

	t.Run("the transcript the archive was written from", func(t *testing.T) {
		assertArchiveComparison(t, claudeFixtureRef, erroredCfg, archivePath, true, 1, nil, []string{"different outcome"})
	})
	t.Run("the same output recorded as a success", func(t *testing.T) {
		assertArchiveComparison(t, claudeFixtureRef, successCfg, archivePath, false, 1, []string{"records a different outcome", "errored"}, nil)
	})
}

func TestInspectDoesNotCallAStaleArchiveCompleteAfterACallOutcomeArrived(t *testing.T) {
	cfgStale, staleFile := codexTranscript(t, false)
	cfgFull, fullFile := codexTranscript(t, true)
	_, archivePath := ingestFile(t, cfgStale, staleFile)
	assertArchiveComparison(t, codexFixtureRef, cfgFull, archivePath, false, 0,
		[]string{"does not hold the tool result", codexStaleCallID}, nil)

	_, fullArchivePath := ingestFile(t, cfgFull, fullFile)
	assertArchiveComparison(t, codexFixtureRef, cfgFull, fullArchivePath, true, 0, nil, nil)
}

func TestInspectDoesNotCallAFresherArchiveAgreement(t *testing.T) {
	cfgFull, fullFile := codexTranscript(t, true)
	cfgStale, staleFile := codexTranscript(t, false)
	if staleFile == fullFile {
		t.Fatal("the two transcripts are the same file")
	}
	_, archivePath := ingestFile(t, cfgFull, fullFile)
	assertArchiveComparison(t, codexFixtureRef, cfgStale, archivePath, false, 0,
		[]string{"holds the tool result(s) the source read does not", codexStaleCallID}, nil)
	assertArchiveComparison(t, codexFixtureRef, cfgFull, archivePath, true, 0, nil, nil)
}

func TestInspectReportsADifferentToolCallInput(t *testing.T) {
	firstCfg, firstFile := claudeEditTranscript(t, "cap = 5")
	secondCfg, secondFile := claudeEditTranscript(t, "cap = 9")
	if firstFile == secondFile {
		t.Fatal("the two transcripts are the same file")
	}
	firstRead, err := NewSourceReader(firstCfg).Read(t.Context(), claudeFixtureRef)
	if err != nil {
		t.Fatalf("reading first transcript: %v", err)
	}
	secondRead, err := NewSourceReader(secondCfg).Read(t.Context(), claudeFixtureRef)
	if err != nil {
		t.Fatalf("reading second transcript: %v", err)
	}
	if len(firstRead.Messages) != len(secondRead.Messages) {
		t.Fatalf("message counts differ: %d vs %d", len(firstRead.Messages), len(secondRead.Messages))
	}
	for i := range firstRead.Messages {
		if firstRead.Messages[i].Content != secondRead.Messages[i].Content {
			t.Fatalf("message #%d text differs (%q vs %q)", i, firstRead.Messages[i].Content, secondRead.Messages[i].Content)
		}
	}
	if !strings.Contains(firstRead.Messages[1].Content, "[Edit: /work/project/retry.go]") || inputsMatch(firstRead, secondRead) {
		t.Fatalf("premise failed: content=%q inputsMatch=%v", firstRead.Messages[1].Content, inputsMatch(firstRead, secondRead))
	}

	_, archivePath := ingestFile(t, firstCfg, firstFile)
	assertArchiveComparison(t, claudeFixtureRef, secondCfg, archivePath, false, 0,
		[]string{"carries a different input in the archive than in the source", claudeEditCallID}, nil)
	assertArchiveComparison(t, claudeFixtureRef, firstCfg, archivePath, true, 0, nil, nil)
}
