package ccc

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func compactionCheckOptions(mutate func(*ContinueOptions)) ContinueOptions {
	policy := CompactionPolicyLight
	options := ContinueOptions{
		Ref:        Ref{Provider: claudeCodeProvider, ID: "compaction-gate"},
		Target:     TargetCodex,
		Compact:    &policy,
		TargetHome: "/tmp/compaction-gate",
	}
	if mutate != nil {
		mutate(&options)
	}
	return options
}

// TestCompactionRequestMatrixRefusesBeforeAnyRead pins D2's core half: the dependent flags, the policy
// vocabulary, the ordinals' grammar and the numeric bounds are all answered by the request gate, and
// every refusal is in the usage-error class.
func TestCompactionRequestMatrixRefusesBeforeAnyRead(t *testing.T) {
	empty, zero, small := "", 0, compactionMinMaxBytes-1
	negative := -1
	arms := []struct {
		name   string
		mutate func(*ContinueOptions)
		want   []string
	}{
		{
			name: "regions-without-compact",
			mutate: func(options *ContinueOptions) {
				spec := "0-2"
				options.Compact, options.CompactRegions = nil, &spec
			},
			want: []string{"--compact-regions", "--compact"},
		},
		{
			name: "protect-without-compact",
			mutate: func(options *ContinueOptions) {
				spec := "0"
				options.Compact, options.Protect = nil, &spec
			},
			want: []string{"--protect", "--compact"},
		},
		{
			name: "protect-recent-without-compact",
			mutate: func(options *ContinueOptions) {
				options.Compact, options.ProtectRecent = nil, &zero
			},
			want: []string{"--protect-recent", "--compact"},
		},
		{
			name: "max-bytes-without-compact",
			mutate: func(options *ContinueOptions) {
				options.Compact, options.CompactMaxBytes = nil, &small
			},
			want: []string{"--compact-max-bytes", "--compact"},
		},
		{
			name:   "unknown-policy",
			mutate: func(options *ContinueOptions) { *options.Compact = "Light" },
			want:   []string{"--compact", "light", "dense"},
		},
		{
			name:   "padded-policy",
			mutate: func(options *ContinueOptions) { *options.Compact = " light " },
			want:   []string{"--compact", `" light "`, "case-sensitive"},
		},
		{
			name:   "empty-policy",
			mutate: func(options *ContinueOptions) { *options.Compact = empty },
			want:   []string{"--compact"},
		},
		{
			name: "empty-regions",
			mutate: func(options *ContinueOptions) {
				spec := ""
				options.CompactRegions = &spec
			},
			want: []string{"--compact-regions", "empty specification"},
		},
		{
			name: "malformed-regions",
			mutate: func(options *ContinueOptions) {
				spec := "3-1"
				options.CompactRegions = &spec
			},
			want: []string{"--compact-regions", "backwards"},
		},
		{
			name: "empty-protect",
			mutate: func(options *ContinueOptions) {
				spec := " "
				options.Protect = &spec
			},
			want: []string{"--protect", "empty specification"},
		},
		{
			name: "overlapping-specifications",
			mutate: func(options *ContinueOptions) {
				regions, guard := "0-2", "2-4"
				options.CompactRegions, options.Protect = &regions, &guard
			},
			want: []string{"--compact-regions", "--protect", `"0-2"`, `"2-4"`, "common ordinal"},
		},
		{
			name: "negative-protect-recent",
			mutate: func(options *ContinueOptions) {
				options.ProtectRecent = &negative
			},
			want: []string{"--protect-recent", "-1"},
		},
		{
			name: "small-max-bytes",
			mutate: func(options *ContinueOptions) {
				options.CompactMaxBytes = &small
			},
			want: []string{"--compact-max-bytes", "63", "64"},
		},
	}
	for _, arm := range arms {
		t.Run(arm.name, func(t *testing.T) {
			err := CheckCompactionRequest(compactionCheckOptions(arm.mutate))
			if !errors.Is(err, ErrBadCompaction) {
				t.Fatalf("error = %v, want ErrBadCompaction", err)
			}
			if !IsCompactionRefusal(err) {
				t.Error("a request refusal was not classified as a usage error")
			}
			for _, want := range arm.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("refusal = %q, want it to name %q", err, want)
				}
			}
		})
	}
}

// TestCompactionAcceptsAWellFormedRequestOnEverySeamPair is the control: the same well-formed request
// passes the gate on each of the five characterized pairs, and a pair without a lowering is refused by
// name as an unsupported pair rather than as a malformed request.
func TestCompactionAcceptsAWellFormedRequestOnEverySeamPair(t *testing.T) {
	valid := func(options *ContinueOptions) {
		regions, guard := "0-2", "3"
		recent, maxBytes := 1, compactionMinMaxBytes
		options.CompactRegions, options.Protect = &regions, &guard
		options.ProtectRecent, options.CompactMaxBytes = &recent, &maxBytes
	}
	for _, pair := range []struct{ source, target string }{
		{claudeCodeProvider, TargetCodex},
		{claudeCodeProvider, TargetPi},
		{claudeCodeProvider, TargetOMP},
		{claudeCodeProvider, TargetOpenCode},
		{codexProvider, TargetClaude},
	} {
		t.Run(pair.source+"-to-"+pair.target, func(t *testing.T) {
			options := compactionCheckOptions(valid)
			options.Ref.Provider, options.Target = pair.source, pair.target
			if err := CheckCompactionRequest(options); err != nil {
				t.Fatalf("a well-formed request was refused: %v", err)
			}
		})
	}
	for _, pair := range []struct{ source, target string }{
		{claudeCodeProvider, TargetDSH},
		{claudeCodeProvider, TargetClaude},
		{codexProvider, TargetCodex},
		{codexProvider, TargetPi},
	} {
		t.Run("refused-"+pair.source+"-to-"+pair.target, func(t *testing.T) {
			options := compactionCheckOptions(nil)
			options.Ref.Provider, options.Target = pair.source, pair.target
			err := CheckCompactionRequest(options)
			if !errors.Is(err, ErrCompactionUnsupported) {
				t.Fatalf("error = %v, want ErrCompactionUnsupported", err)
			}
			if !IsCompactionRefusal(err) {
				t.Error("a pair refusal was not classified as a usage error")
			}
			if strings.Contains(err.Error(), "cannot be honoured") {
				t.Errorf("the pair refusal reads as a malformed request: %v", err)
			}
		})
	}
	if err := CheckCompactionRequest(ContinueOptions{}); err != nil {
		t.Errorf("an invocation without compaction flags was refused: %v", err)
	}
}

// TestCompactionPairIsAnsweredBeforeTheDependentFlag pins the gate order: a pair that performs no
// compaction refuses a dependent flag as that pair's own refusal, exactly as the selection gate answers
// its dependent flag, rather than as a malformed request.
func TestCompactionPairIsAnsweredBeforeTheDependentFlag(t *testing.T) {
	protect := "0"
	options := compactionCheckOptions(func(options *ContinueOptions) {
		options.Compact, options.Protect, options.Target = nil, &protect, TargetDSH
	})
	err := CheckCompactionRequest(options)
	if !errors.Is(err, ErrCompactionUnsupported) {
		t.Fatalf("error = %v, want ErrCompactionUnsupported", err)
	}
	if errors.Is(err, ErrBadCompaction) {
		t.Error("the pair's refusal was answered as a malformed request")
	}
	if !strings.Contains(err.Error(), "--protect") {
		t.Errorf("refusal = %q, want it to name the supplied flag", err)
	}
}

// TestCompactionRefusesOrdinalsOutsideTheReadsOwnSpace pins the post-read half of D2: a specification is
// written against the ordinal values the read supplied, so a value below or above that space is refused
// naming the space rather than read as a position in the read.
func TestCompactionRefusesOrdinalsOutsideTheReadsOwnSpace(t *testing.T) {
	conversation := Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, SessionID: "shelley"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 3, Role: "user", Dialogue: "one", DialogueProjected: true},
			{Ordinal: 4, Role: "assistant", Dialogue: "two", DialogueProjected: true},
			{Ordinal: 6, Role: "user", Dialogue: "three", DialogueProjected: true},
		},
	}
	for _, spec := range []string{"0", "7", "0-3"} {
		options := compactionOptions(CompactionPolicyLight, func(options *ContinueOptions) {
			options.CompactRegions = &spec
		})
		_, err := runCompaction(conversation, nil, options)
		if !errors.Is(err, ErrBadCompaction) {
			t.Fatalf("--compact-regions %q: error = %v, want ErrBadCompaction", spec, err)
		}
		if !strings.Contains(err.Error(), "3-4,6") {
			t.Errorf("--compact-regions %q: refusal does not spell the read's space: %v", spec, err)
		}
	}
	valid := "4-6"
	if _, err := runCompaction(conversation, nil, compactionOptions(CompactionPolicyLight,
		func(options *ContinueOptions) { options.CompactRegions = &valid })); err != nil {
		t.Errorf("a specification inside the read's space was refused: %v", err)
	}
}

// TestCompactionReportsOrdinalsTheSelectionExcluded pins the composition rule: the selection runs first,
// the compaction acts only on the carried stream, and an ordinal the selection excluded is reported as
// not applicable and never revived into the target document.
func TestCompactionReportsOrdinalsTheSelectionExcluded(t *testing.T) {
	conversation := Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, SessionID: "selection"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "user", Content: "keep me\n\n\n\nplease   ", Dialogue: "keep me\n\n\n\nplease   ",
				DialogueProjected: true},
			{Ordinal: 1, Role: "assistant", Content: "also kept\n\n\n\nthis   ", Dialogue: "also kept\n\n\n\nthis   ",
				DialogueProjected: true},
			{Ordinal: 2, Role: "user", Content: "excluded one", Dialogue: "excluded one",
				DialogueProjected: true},
			{Ordinal: 3, Role: "assistant", Content: "excluded two", Dialogue: "excluded two",
				DialogueProjected: true},
		},
	}
	selection, _, err := selectFrom(conversation, "0-1", false)
	if err != nil {
		t.Fatalf("selecting: %v", err)
	}
	regions := "0-3"
	run, err := runCompaction(conversation, &selection, compactionOptions(CompactionPolicyLight,
		func(options *ContinueOptions) {
			options.CompactRegions = &regions
			options.ProtectRecent = new(int)
		}))
	if err != nil {
		t.Fatalf("compacting a selection: %v", err)
	}
	if run.selection == nil {
		t.Fatal("a changed selection produced no compacted selection")
	}
	if run.outcome.report.NotApplicable == nil || run.outcome.report.NotApplicable.Count != 2 ||
		!reflect.DeepEqual(run.outcome.report.NotApplicable.Regions, []string{"2-3"}) {
		t.Errorf("not-applicable class = %+v, want records 2-3", run.outcome.report.NotApplicable)
	}
	rows := run.outcome.dispositions
	if rows[0].Compaction != CompactionDispositionCompacted || rows[1].Compaction != CompactionDispositionCompacted {
		t.Errorf("the carried records were not compacted: %q/%q", rows[0].Compaction, rows[1].Compaction)
	}
	if rows[2].Compaction != CompactionDispositionOmitted || rows[3].Compaction != CompactionDispositionOmitted {
		t.Errorf("the excluded records were not reported as omitted: %q/%q",
			rows[2].Compaction, rows[3].Compaction)
	}
	if got, want := conversationJSON(t, Conversation{Messages: run.outcome.conversation.Messages[2:]}),
		conversationJSON(t, Conversation{Messages: conversation.Messages[2:]}); got != want {
		t.Error("compaction changed a record the selection excluded")
	}
	var carried []int
	for _, record := range run.selection.records {
		carried = append(carried, record.message.Ordinal)
	}
	if !reflect.DeepEqual(carried, []int{0, 1}) {
		t.Errorf("the compacted selection carries %v, want the selection's own 0-1", carried)
	}
	if len(run.outcome.report.EligibleRegions) != 1 || run.outcome.report.EligibleRegions[0] != "0-1" {
		t.Errorf("eligible regions = %v, want only the carried records", run.outcome.report.EligibleRegions)
	}
}

// TestCompactionRefusesAStreamTheSeamCannotLower pins the split case: a compaction that must lower a
// closed selection on a document with a result recorded before its call is refused by the seam's own
// answer, before anything is written.
func TestCompactionRefusesAStreamTheSeamCannotLower(t *testing.T) {
	conversation := Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, SessionID: "split"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "user", Content: "output first",
				ToolResults: []ToolResult{{ToolUseID: "call_late", ContentRaw: "result", ContentDecoded: true}}},
			{Ordinal: 1, Role: "assistant", Dialogue: "I will call.\n\n\n\nnow   ",
				DialogueProjected: true,
				ToolCalls:         []ToolCall{{ToolUseID: "call_late", Name: "Read", InputJSON: `{}`}}},
		},
	}
	_, err := runCompaction(conversation, nil, compactionOptions(CompactionPolicyLight,
		func(options *ContinueOptions) { options.ProtectRecent = new(int) }))
	if !errors.Is(err, ErrUnrepresentableOrder) {
		t.Fatalf("error = %v, want ErrUnrepresentableOrder", err)
	}
	if IsCompactionRefusal(err) {
		t.Error("a read-dependent refusal was classified as a usage error")
	}
}
