package ccc

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"
)

func compactionLongText() string {
	lines := make([]string, 0, 40)
	for index := 0; index < 20; index++ {
		lines = append(lines, "internal/retry/policy.go: const MaxAttempts = 4   ")
	}
	lines = append(lines,
		"重试预算：每次会话 120 秒 🚀",
		"attempt limit reached; backing off exponentially   ",
		"attempt limit reached; backing off exponentially   ",
		"attempt limit reached; backing off exponentially   ",
		"attempt limit reached; backing off exponentially   ",
	)
	return strings.Join(lines, "\n")
}

func compactionConversation() Conversation {
	input := `{"file_path":"/home/user/code/example-api/internal/retry/policy.go",` +
		`"limit":200,"notes":"` + strings.Repeat("read the whole policy before answering. ", 8) + `"}`
	return Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, SessionID: "compaction-session"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "user", Dialogue: "Summarize the retry policy.\n\n\n\nWith detail.   ",
				DialogueProjected: true},
			{Ordinal: 1, Role: "assistant", Dialogue: "I will read the policy first.\n\n\n\nThen answer."},
			{Ordinal: 2, Role: "assistant", Dialogue: "", DialogueProjected: true,
				ToolCalls: []ToolCall{{ToolUseID: "call_1", Name: "Read", InputJSON: input}}},
			{Ordinal: 3, Role: "user", Content: "", ContentRendersThinking: false,
				ToolResults: []ToolResult{{
					ToolUseID: "call_1", Status: "completed", ContentRaw: compactionLongText(),
					ContentDecoded: true, ContentSize: len(compactionLongText()),
				}}},
			{Ordinal: 4, Role: "assistant", Dialogue: compactionLongText(), DialogueProjected: true},
		},
	}
}

func compactionOptions(policy string, mutate func(*ContinueOptions)) ContinueOptions {
	options := ContinueOptions{Compact: &policy}
	if mutate != nil {
		mutate(&options)
	}
	return options
}

func mustCompactionRun(t *testing.T, conversation Conversation, options ContinueOptions) *compactionRun {
	t.Helper()
	run, err := runCompaction(conversation, nil, options)
	if err != nil {
		t.Fatalf("compacting: %v", err)
	}
	if run == nil {
		t.Fatal("the run answered no compaction outcome")
	}
	return run
}

func conversationJSON(t *testing.T, conversation Conversation) string {
	t.Helper()
	encoded, err := json.Marshal(conversation)
	if err != nil {
		t.Fatalf("encoding the conversation: %v", err)
	}
	return string(encoded)
}

func spanKinds(spans []CompactionSpan) map[string]int {
	counts := map[string]int{}
	for _, span := range spans {
		counts[span.Kind]++
	}
	return counts
}

// An empty collection is pinned to the array the goal's edge cases name, not to a null a caller cannot
// iterate.
func compactionFieldJSON(t *testing.T, report CompactionReport, field string) string {
	t.Helper()
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("encoding the audit: %v", err)
	}
	var document map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &document); err != nil {
		t.Fatalf("decoding the audit: %v", err)
	}
	return string(document[field])
}

// TestCompactionPoliciesAreDeterministicAndDistinct pins D1's core: two runs over one document and one
// request produce byte-identical documents and audits, light and dense answer different documents, and
// neither loses a record, a call, a result or any pairing identity.
func TestCompactionPoliciesAreDeterministicAndDistinct(t *testing.T) {
	conversation := compactionConversation()
	light := mustCompactionRun(t, conversation, compactionOptions(CompactionPolicyLight, nil))
	dense := mustCompactionRun(t, conversation, compactionOptions(CompactionPolicyDense, nil))
	for _, run := range []*compactionRun{light, dense} {
		if run.outcome.spans == 0 {
			t.Fatalf("policy %s compacted nothing", run.outcome.report.Policy)
		}
		if got := len(run.outcome.conversation.Messages); got != len(conversation.Messages) {
			t.Fatalf("policy %s kept %d of %d records", run.outcome.report.Policy, got,
				len(conversation.Messages))
		}
		again := mustCompactionRun(t, conversation, compactionOptions(run.outcome.report.Policy, nil))
		if got, want := conversationJSON(t, again.outcome.conversation),
			conversationJSON(t, run.outcome.conversation); got != want {
			t.Errorf("policy %s is not deterministic: the document moved between runs", run.outcome.report.Policy)
		}
		first, err := json.Marshal(run.outcome.report.CompactedSpans)
		if err != nil {
			t.Fatalf("encoding the spans: %v", err)
		}
		second, err := json.Marshal(again.outcome.report.CompactedSpans)
		if err != nil {
			t.Fatalf("encoding the spans: %v", err)
		}
		if !bytes.Equal(first, second) {
			t.Errorf("policy %s is not deterministic: the audit moved between runs", run.outcome.report.Policy)
		}
		for index, message := range run.outcome.conversation.Messages {
			if !utf8.ValidString(dialogueOf(message).Text) {
				t.Errorf("policy %s produced invalid UTF-8 dialogue at position %d", run.outcome.report.Policy, index)
			}
			for resultIndex, result := range message.ToolResults {
				text, _ := resultText(result)
				if !utf8.ValidString(text) {
					t.Errorf("policy %s produced invalid UTF-8 result at %d/%d",
						run.outcome.report.Policy, index, resultIndex)
				}
			}
		}
	}
	if got, want := conversationJSON(t, light.outcome.conversation),
		conversationJSON(t, dense.outcome.conversation); got == want {
		t.Error("light and dense answered the same document")
	}
	for _, position := range []int{0, 1, 2, 3, 4} {
		before := conversation.Messages[position]
		after := dense.outcome.conversation.Messages[position]
		if len(after.ToolCalls) != len(before.ToolCalls) || len(after.ToolResults) != len(before.ToolResults) {
			t.Fatalf("position %d lost a call or result", position)
		}
		for index := range before.ToolCalls {
			if after.ToolCalls[index].ToolUseID != before.ToolCalls[index].ToolUseID ||
				after.ToolCalls[index].Name != before.ToolCalls[index].Name {
				t.Errorf("position %d call %d lost its identity", position, index)
			}
		}
		for index := range before.ToolResults {
			if after.ToolResults[index].ToolUseID != before.ToolResults[index].ToolUseID ||
				after.ToolResults[index].Status != before.ToolResults[index].Status {
				t.Errorf("position %d result %d lost its pairing or status", position, index)
			}
		}
	}
}

// TestCompactionProtectsNamedAndStructuralRegionsVerbatim pins the four protected reasons: the named
// ordinal, the recent tail, the source's own compaction boundary and a system-flagged record all keep
// their bytes, and the audit names each reason's regions.
func TestCompactionProtectsNamedAndStructuralRegionsVerbatim(t *testing.T) {
	conversation := compactionConversation()
	conversation.Messages[1].IsSystem = true
	conversation.Messages[4].IsCompactBoundary = true
	run := mustCompactionRun(t, conversation, compactionOptions(CompactionPolicyDense,
		func(options *ContinueOptions) {
			protect := "0"
			options.Protect = &protect
			recent := 1
			options.ProtectRecent = &recent
		}))
	for _, position := range []int{0, 1, 4} {
		if got, want := conversationJSON(t, Conversation{Messages: []Message{run.outcome.conversation.Messages[position]}}),
			conversationJSON(t, Conversation{Messages: []Message{conversation.Messages[position]}}); got != want {
			t.Errorf("protected record at position %d moved", position)
		}
	}
	rows := run.outcome.dispositions
	if rows[0].Compaction != CompactionDispositionProtected ||
		rows[1].Compaction != CompactionDispositionProtected ||
		rows[4].Compaction != CompactionDispositionProtected {
		t.Errorf("dispositions = %q/%q/%q, want protected/protected/protected",
			rows[0].Compaction, rows[1].Compaction, rows[4].Compaction)
	}
	if rows[2].Compaction != CompactionDispositionCompacted ||
		rows[3].Compaction != CompactionDispositionCompacted {
		t.Errorf("the eligible records were not compacted: %q/%q", rows[2].Compaction, rows[3].Compaction)
	}
	protected := run.outcome.report.ProtectedRegions
	if protected.ExplicitProtect.Count != 1 || !reflect.DeepEqual(protected.ExplicitProtect.Regions, []string{"0"}) {
		t.Errorf("explicit protection = %+v, want one record at 0", protected.ExplicitProtect)
	}
	if protected.RecentTail.Count != 1 || !reflect.DeepEqual(protected.RecentTail.Regions, []string{"4"}) {
		t.Errorf("recent-tail protection = %+v, want one record at 4", protected.RecentTail)
	}
	if protected.CompactBoundary.Count != 1 ||
		!reflect.DeepEqual(protected.CompactBoundary.Regions, []string{"4"}) {
		t.Errorf("boundary protection = %+v, want one record at 4", protected.CompactBoundary)
	}
	if protected.SystemRecord.Count != 1 || !reflect.DeepEqual(protected.SystemRecord.Regions, []string{"1"}) {
		t.Errorf("system protection = %+v, want one record at 1", protected.SystemRecord)
	}
	if run.outcome.report.Totals.RecordsProtected != 3 {
		t.Errorf("protected records = %d, want 3", run.outcome.report.Totals.RecordsProtected)
	}
}

// TestCompactionDefaultRecentTailProtectsTheTrailingExchange pins the default: two carried records are
// protected when --protect-recent is omitted, and an explicit 0 disables the guard.
func TestCompactionDefaultRecentTailProtectsTheTrailingExchange(t *testing.T) {
	conversation := compactionConversation()
	run := mustCompactionRun(t, conversation, compactionOptions(CompactionPolicyLight, nil))
	protected := run.outcome.report.ProtectedRegions.RecentTail
	if protected.Count != 2 || !reflect.DeepEqual(protected.Regions, []string{"3-4"}) {
		t.Errorf("default recent tail = %+v, want records 3-4", protected)
	}
	zero := mustCompactionRun(t, conversation, compactionOptions(CompactionPolicyLight,
		func(options *ContinueOptions) { options.ProtectRecent = new(int) }))
	if zero.outcome.report.ProtectedRegions.RecentTail.Count != 0 {
		t.Errorf("an explicit --protect-recent 0 protected %d records",
			zero.outcome.report.ProtectedRegions.RecentTail.Count)
	}
	if zero.outcome.report.ProtectRecent != 0 {
		t.Errorf("reported protect-recent = %d, want 0", zero.outcome.report.ProtectRecent)
	}
}

// TestCompactionProtectRecentBeyondTheStreamProtectsEveryRecord pins what a tail count larger than the
// carried stream answers -- every record protected, no span -- and that the count is data rather than a
// buffer size: the transform must not reserve a slot per requested record, because N is unbounded.
func TestCompactionProtectRecentBeyondTheStreamProtectsEveryRecord(t *testing.T) {
	conversation := compactionConversation()
	huge := 1 << 21
	options := compactionOptions(CompactionPolicyDense, func(options *ContinueOptions) {
		options.ProtectRecent = &huge
	})
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	run := mustCompactionRun(t, conversation, options)
	runtime.ReadMemStats(&after)
	if run.outcome.spans != 0 || run.selection != nil {
		t.Fatalf("a tail beyond the stream answered %d span(s) and selection=%t",
			run.outcome.spans, run.selection != nil)
	}
	if got, want := run.outcome.report.ProtectedRegions.RecentTail.Count, len(conversation.Messages); got != want {
		t.Errorf("recent-tail class holds %d record(s), want every carried record (%d)", got, want)
	}
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > 4<<20 {
		t.Errorf("a tail count of %d allocated %d byte(s) for a %d-record document: the count is a "+
			"threshold, not a capacity hint", huge, allocated, len(conversation.Messages))
	}
}

// TestCompactionLeavesBelowThresholdRecordsUntouched pins the below-threshold case: a clean short
// document answers no span, no marker, no byte change, and a detail saying why.
func TestCompactionLeavesBelowThresholdRecordsUntouched(t *testing.T) {
	conversation := Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, SessionID: "clean"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "user", Dialogue: "Where is the retry cap?", DialogueProjected: true},
			{Ordinal: 1, Role: "assistant", Dialogue: "In internal/retry/config.go.",
				DialogueProjected: true},
		},
	}
	run := mustCompactionRun(t, conversation, compactionOptions(CompactionPolicyLight,
		func(options *ContinueOptions) { options.ProtectRecent = new(int) }))
	if run.outcome.spans != 0 {
		t.Fatalf("a clean document answered %d span(s): %+v", run.outcome.spans,
			run.outcome.report.CompactedSpans)
	}
	if got, want := conversationJSON(t, run.outcome.conversation), conversationJSON(t, conversation); got != want {
		t.Error("a below-threshold conversion changed the document")
	}
	if run.outcome.report.Totals.RecordsUnchanged != 2 || run.outcome.report.Totals.RecordsCompacted != 0 {
		t.Errorf("totals = %+v, want two unchanged and none compacted", run.outcome.report.Totals)
	}
	if run.outcome.report.Totals.BytesSaved != 0 {
		t.Errorf("bytes saved = %d, want 0", run.outcome.report.Totals.BytesSaved)
	}
	if run.outcome.report.Detail == "" {
		t.Error("a zero-span report carries no detail")
	}
	if strings.Contains(conversationJSON(t, run.outcome.conversation), "[ccc:compacted") {
		t.Error("a below-threshold document was given a provenance marker")
	}
	if run.selection != nil {
		t.Error("a zero-span compaction selected the document instead of leaving the identity path")
	}
}

// TestCompactionOfAnAllProtectedStreamIsANoOp pins the all-protected case: nothing changes, nothing is
// selected, and the audit reports the empty span set with zero byte totals.
func TestCompactionOfAnAllProtectedStreamIsANoOp(t *testing.T) {
	conversation := compactionConversation()
	run := mustCompactionRun(t, conversation, compactionOptions(CompactionPolicyDense,
		func(options *ContinueOptions) {
			protect := "0-"
			options.Protect = &protect
		}))
	if run.outcome.spans != 0 || run.selection != nil {
		t.Fatalf("an all-protected stream answered %d span(s) and selection=%t",
			run.outcome.spans, run.selection != nil)
	}
	if got, want := conversationJSON(t, run.outcome.conversation), conversationJSON(t, conversation); got != want {
		t.Error("an all-protected conversion changed the document")
	}
	if run.outcome.report.Totals.BytesSaved != 0 || len(run.outcome.report.CompactedSpans) != 0 {
		t.Errorf("an all-protected run reported %+v", run.outcome.report.Totals)
	}
	if got := compactionFieldJSON(t, run.outcome.report, "compacted_spans"); got != "[]" {
		t.Errorf("compacted_spans reads %s, want the goal's empty array", got)
	}
	if got := compactionFieldJSON(t, run.outcome.report, "eligible_regions"); got != "[]" {
		t.Errorf("eligible_regions reads %s, want the goal's empty array", got)
	}
	if losses := run.outcome.compactionLosses(); len(losses) != 0 {
		t.Errorf("a zero-span run reported %d compaction loss row(s): %+v", len(losses), losses)
	}
	rows := run.outcome.dispositionsWithCompaction(nil, true)
	if len(rows) != len(conversation.Messages) {
		t.Fatalf("the zero-span table holds %d row(s) for %d record(s)", len(rows), len(conversation.Messages))
	}
	for _, row := range rows {
		if row.Planned != compactionPlanKept || row.Disposition != compactionDispositionKept {
			t.Errorf("row %d planned/disposition = %q/%q, want the identity pass's %q/%q",
				row.Position, row.Planned, row.Disposition, compactionPlanKept, compactionDispositionKept)
		}
	}
	if run.outcome.report.ProtectedRegions.ExplicitProtect.Count != len(conversation.Messages) {
		t.Errorf("explicit class = %+v, want every record",
			run.outcome.report.ProtectedRegions.ExplicitProtect)
	}
}

// TestCompactionTruncationNeverSplitsAUTF8Rune pins the multi-byte boundary case on CJK and emoji text:
// both policies' excerpts are valid UTF-8 prefixes/suffixes of the source text, never a partial rune.
func TestCompactionTruncationNeverSplitsAUTF8Rune(t *testing.T) {
	conversation := compactionConversation()
	for _, policy := range []string{CompactionPolicyLight, CompactionPolicyDense} {
		run := mustCompactionRun(t, conversation, compactionOptions(policy,
			func(options *ContinueOptions) { options.CompactMaxBytes = new(int); *options.CompactMaxBytes = 64 }))
		if run.outcome.spans == 0 {
			t.Fatalf("policy %s answered no span at a 64-byte threshold", policy)
		}
		for _, span := range run.outcome.report.CompactedSpans {
			message := run.outcome.conversation.Messages[span.Position]
			var text string
			switch span.Kind {
			case CompactionSpanDialogue:
				text = dialogueOf(message).Text
			case CompactionSpanResult:
				for _, result := range message.ToolResults {
					if result.ToolUseID == span.ToolUseID {
						text, _ = resultText(result)
					}
				}
			case CompactionSpanToolInput:
				for _, call := range message.ToolCalls {
					if call.ToolUseID == span.ToolUseID {
						text = call.InputJSON
					}
				}
			}
			if !utf8.ValidString(text) {
				t.Fatalf("policy %s produced invalid UTF-8 for a %s span", policy, span.Kind)
			}
			if span.Kind == CompactionSpanToolInput {
				continue
			}
			head, rest, hasMarker := strings.Cut(text, "\n[ccc:compacted")
			if !hasMarker {
				t.Fatalf("policy %s wrote a %s span without a marker: %q", policy, span.Kind, text)
			}
			var original string
			switch span.Kind {
			case CompactionSpanDialogue:
				original = conversation.Messages[span.Position].Dialogue
			case CompactionSpanResult:
				original = compactionLongText()
			}
			if utf8.RuneCountInString(head) == 0 && len(original) > 0 {
				t.Errorf("policy %s wrote an empty excerpt", policy)
			}
			if strings.ContainsRune(head, utf8.RuneError) {
				t.Errorf("policy %s wrote a replacement rune into the excerpt", policy)
			}
			normalized := normalizeCompactionText(original)
			if !strings.HasPrefix(normalized, head) {
				t.Errorf("policy %s wrote a %s excerpt that is not the source's own leading bytes: %q",
					policy, span.Kind, head)
			}
			if policy == CompactionPolicyLight {
				markerEnd := strings.LastIndex(rest, "]")
				if markerEnd < 0 {
					t.Fatalf("policy light wrote an unterminated marker: %q", text)
				}
				tail := strings.TrimPrefix(rest[markerEnd+1:], "\n")
				if !strings.HasSuffix(normalized, tail) {
					t.Errorf("policy light wrote a tail that is not the source's own trailing bytes: %q", tail)
				}
			}
		}
	}
}

// TestCompactionSanitizesArbitrarySourceBytesToValidUTF8 pins D1's validity guarantee against a raw tool
// output holding invalid byte sequences: every compacted value is valid UTF-8, and a span's provenance
// still measures the source's own bytes rather than the sanitized text.
func TestCompactionSanitizesArbitrarySourceBytesToValidUTF8(t *testing.T) {
	broken := strings.Repeat("attempt failed: \xff\xfe", 60)
	if utf8.ValidString(broken) {
		t.Fatal("the fixture is valid UTF-8, so it pins nothing")
	}
	dialogue := broken + "   "
	conversation := Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, SessionID: "invalid-utf8"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "assistant", Dialogue: dialogue, DialogueProjected: true,
				ToolCalls: []ToolCall{{ToolUseID: "call_bytes", Name: "Read", InputJSON: `{"file":"a.go"}`}}},
			{Ordinal: 1, Role: "user", ToolResults: []ToolResult{{ToolUseID: "call_bytes", Status: "completed",
				ContentRaw: broken, ContentDecoded: true, ContentSize: len(broken)}}},
		},
	}
	for _, policy := range []string{CompactionPolicyLight, CompactionPolicyDense} {
		run := mustCompactionRun(t, conversation, compactionOptions(policy,
			func(options *ContinueOptions) {
				zero := 0
				options.ProtectRecent = &zero
			}))
		if run.outcome.spans == 0 {
			t.Fatalf("policy %s compacted nothing over invalid source bytes", policy)
		}
		for _, span := range run.outcome.report.CompactedSpans {
			original := broken
			if span.Kind == CompactionSpanDialogue {
				original = dialogue
			}
			if span.OriginalBytes != len(original) {
				t.Errorf("policy %s %s span reports %d original byte(s), want the source's %d",
					policy, span.Kind, span.OriginalBytes, len(original))
			}
		}
		for _, message := range run.outcome.conversation.Messages {
			if !utf8.ValidString(dialogueOf(message).Text) {
				t.Errorf("policy %s left invalid UTF-8 in a record's dialogue", policy)
			}
			for _, result := range message.ToolResults {
				text, _ := resultText(result)
				if !utf8.ValidString(text) {
					t.Errorf("policy %s left invalid UTF-8 in a tool result", policy)
				}
			}
		}
	}
}

// TestCompactionExcerptBudgetCannotOverflowOrPanic pins the excerpt's budget arithmetic at the signed
// range's edge: a threshold near MaxInt answers a 70/30 budget without the product that overflowed into
// a negative slice bound, and every budget below it is byte-identical to the goal's 70%.
func TestCompactionExcerptBudgetCannotOverflowOrPanic(t *testing.T) {
	text := compactionLongText()
	for _, limit := range []int{math.MaxInt, math.MaxInt/70 + 1, math.MaxInt / 2, 1 << 40} {
		for _, headTail := range []bool{false, true} {
			excerpt := compactionExcerpt(text, text, limit, CompactionPolicyLight, headTail)
			if !utf8.ValidString(excerpt) {
				t.Fatalf("limit %d headTail %t produced invalid UTF-8", limit, headTail)
			}
			if !strings.Contains(excerpt, "[ccc:compacted") {
				t.Fatalf("limit %d headTail %t answered no marker: %q", limit, headTail, excerpt)
			}
		}
	}
	for limit := 1; limit <= 4096; limit++ {
		if got, want := compactionHeadBudget(limit), limit*70/100; got != want {
			t.Fatalf("limit %d head budget = %d, want the goal's %d", limit, got, want)
		}
	}
	for _, limit := range []int{0, -1, -4096} {
		if got := utf8Prefix(text, limit); got != "" {
			t.Errorf("utf8Prefix with budget %d answered %d byte(s), want nothing", limit, len(got))
		}
		if got := utf8Suffix(text, limit); got != "" {
			t.Errorf("utf8Suffix with budget %d answered %d byte(s), want nothing", limit, len(got))
		}
	}
}

// TestCompactionCountsOneCodexApplyPatchProjectionAsOneToolInputSpan pins the invocation-unit rule on the
// Codex read's per-file projection: several call rows sharing one id are one invocation, the writer
// coalesces the group to its head, and only the head's argument object is a compacted value.
func TestCompactionCountsOneCodexApplyPatchProjectionAsOneToolInputSpan(t *testing.T) {
	const callID = "call_patch_projection"
	input := `{"patch":"` + strings.Repeat("*** Update File: internal/retry/policy.go\\n", 12) + `"}`
	conversation := Conversation{
		Source:   SourceIdentity{Provider: codexProvider, SessionID: "projected-patch"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "assistant", Dialogue: "patching", DialogueProjected: true,
				ToolCalls: []ToolCall{
					{ToolUseID: callID, Name: "apply_patch", InputJSON: input},
					{ToolUseID: callID, Name: "apply_patch", InputJSON: input},
				},
				ToolResults: []ToolResult{{ToolUseID: callID, Status: "completed",
					ContentRaw: "patch applied", ContentDecoded: true}}},
		},
	}
	run := mustCompactionRun(t, conversation, compactionOptions(CompactionPolicyDense,
		func(options *ContinueOptions) {
			zero := 0
			options.ProtectRecent = &zero
		}))
	spans := run.outcome.report.CompactedSpans
	if len(spans) != 1 || spans[0].Kind != CompactionSpanToolInput {
		t.Fatalf("spans = %+v, want the invocation's one tool-input span", spans)
	}
	if run.outcome.counts[CompactionSpanToolInput] != 1 ||
		run.outcome.report.Totals.RecordsCompacted != 1 {
		t.Errorf("counts = %v, totals = %+v, want one compacted input on one record",
			run.outcome.counts, run.outcome.report.Totals)
	}
	if run.outcome.report.Totals.OriginalBytes != spans[0].OriginalBytes ||
		run.outcome.report.Totals.CompactedBytes != spans[0].CompactedBytes {
		t.Errorf("totals = %+v, want the one span's own bytes %+v", run.outcome.report.Totals, spans[0])
	}
	for _, loss := range run.outcome.compactionLosses() {
		if loss.Category == compactionLossToolInputs && loss.Count != 1 {
			t.Errorf("%s counts %d, want the one invocation", loss.Category, loss.Count)
		}
	}
	compacted := run.outcome.conversation.Messages[0]
	if len(compacted.ToolCalls) != 2 || compacted.ToolCalls[0].ToolUseID != callID ||
		compacted.ToolCalls[1].ToolUseID != callID {
		t.Fatalf("the projection's own rows did not survive: %+v", compacted.ToolCalls)
	}
	if !strings.Contains(compacted.ToolCalls[0].InputJSON, "_ccc_compacted") {
		t.Errorf("the invocation's head kept its large argument object: %q",
			compacted.ToolCalls[0].InputJSON)
	}
}

// TestCompactionCondensesALargeToolInputToValidJSON pins dense's tool-input rule: a large argument
// object is replaced by a valid JSON object naming the compaction, the call's identity survives, a
// smaller object is untouched, and light never rewrites arguments.
func TestCompactionCondensesALargeToolInputToValidJSON(t *testing.T) {
	conversation := compactionConversation()
	dense := mustCompactionRun(t, conversation, compactionOptions(CompactionPolicyDense,
		func(options *ContinueOptions) { options.ProtectRecent = new(int) }))
	message := dense.outcome.conversation.Messages[2]
	if len(message.ToolCalls) != 1 {
		t.Fatalf("the call count moved: %d", len(message.ToolCalls))
	}
	call := message.ToolCalls[0]
	if call.ToolUseID != "call_1" || call.Name != "Read" {
		t.Errorf("the call identity moved: %+v", call)
	}
	var object map[string]any
	if err := json.Unmarshal([]byte(call.InputJSON), &object); err != nil {
		t.Fatalf("the condensed argument is not valid JSON: %v (%q)", err, call.InputJSON)
	}
	if object["_ccc_compacted"] != true || object["policy"] != CompactionPolicyDense ||
		object["tool"] != "Read" {
		t.Errorf("the condensed object does not name the compaction: %v", object)
	}
	if _, ok := object["file_path"]; ok {
		t.Error("the condensed object forged a tool argument the source recorded")
	}
	keys, ok := object["keys"].([]any)
	if !ok || len(keys) != 3 || keys[0] != "file_path" || keys[1] != "limit" || keys[2] != "notes" {
		t.Errorf("keys = %v, want the sorted top-level keys", object["keys"])
	}
	if object["sha256"] == "" || object["orig_bytes"] == nil {
		t.Errorf("the condensed object carries no provenance: %v", object)
	}
	light := mustCompactionRun(t, conversation, compactionOptions(CompactionPolicyLight,
		func(options *ContinueOptions) { options.ProtectRecent = new(int) }))
	if got := light.outcome.conversation.Messages[2].ToolCalls[0].InputJSON; got != conversation.Messages[2].ToolCalls[0].InputJSON {
		t.Error("light rewrote a tool call's arguments")
	}
	short := Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, SessionID: "short-input"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "assistant", Dialogue: "Reading the glob.", DialogueProjected: true,
				ToolCalls: []ToolCall{{ToolUseID: "call_small", Name: "Glob",
					InputJSON: `{"pattern":"*.go"}`}}},
			{Ordinal: 1, Role: "user", ToolResults: []ToolResult{{ToolUseID: "call_small",
				Status: "completed", ContentRaw: "internal/retry/policy.go", ContentDecoded: true}}},
		},
	}
	small := mustCompactionRun(t, short, compactionOptions(CompactionPolicyDense,
		func(options *ContinueOptions) { options.ProtectRecent = new(int) }))
	if small.outcome.spans != 0 {
		t.Errorf("a below-threshold input answered %d span(s): %+v", small.outcome.spans,
			small.outcome.report.CompactedSpans)
	}
	if got, want := small.outcome.conversation.Messages[0].ToolCalls[0].InputJSON,
		short.Messages[0].ToolCalls[0].InputJSON; got != want {
		t.Errorf("dense rewrote a below-threshold argument object: %q, want %q", got, want)
	}
}

// TestCompactionToolInputProvenanceMeasuresTheBoundInputVerbatim pins the provenance of an argument text
// whose own bytes end in whitespace (a Codex apply_patch): the span, the condensed object and the byte
// totals describe the bound call.InputJSON, not a trimmed value no source holds.
func TestCompactionToolInputProvenanceMeasuresTheBoundInputVerbatim(t *testing.T) {
	raw := "*** Begin Patch\n" +
		strings.Repeat("*** Update File: internal/retry/policy.go\n", 10) +
		"*** End Patch\n"
	conversation := Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, SessionID: "compaction-provenance"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "assistant",
				ToolCalls: []ToolCall{{ToolUseID: "call_patch", Name: "apply_patch", InputJSON: raw}}},
			{Ordinal: 1, Role: "user",
				ToolResults: []ToolResult{{ToolUseID: "call_patch", Status: "completed",
					ContentRaw: "Applied.", ContentDecoded: true, ContentSize: len("Applied.")}}},
		},
	}
	run := mustCompactionRun(t, conversation, compactionOptions(CompactionPolicyDense,
		func(options *ContinueOptions) { options.ProtectRecent = new(int) }))
	report := run.outcome.report
	if len(report.CompactedSpans) != 1 {
		t.Fatalf("the run answered %d span(s): %+v", len(report.CompactedSpans), report.CompactedSpans)
	}
	sum := sha256.Sum256([]byte(raw))
	if span := report.CompactedSpans[0]; span.Kind != CompactionSpanToolInput ||
		span.OriginalBytes != len(raw) || span.OriginalSHA256 != hex.EncodeToString(sum[:]) {
		t.Errorf("the span does not describe the bound input: %+v, want %d bytes ending %q",
			span, len(raw), raw[len(raw)-1:])
	}
	condensed := run.outcome.conversation.Messages[0].ToolCalls[0].InputJSON
	var object map[string]any
	if err := json.Unmarshal([]byte(condensed), &object); err != nil {
		t.Fatalf("the condensed argument is not valid JSON: %v (%q)", err, condensed)
	}
	if object["_ccc_compacted"] != true || object["orig_bytes"] != float64(len(raw)) ||
		object["sha256"] != hex.EncodeToString(sum[:])[:8] {
		t.Errorf("the condensed provenance measures other bytes: %v, want orig_bytes=%d sha256=%s",
			object, len(raw), hex.EncodeToString(sum[:])[:8])
	}
	if report.Totals.OriginalBytes != len(raw) || report.Totals.BytesSaved != len(raw)-len(condensed) {
		t.Errorf("totals = %+v, want %d byte(s) saved from %d", report.Totals,
			len(raw)-len(condensed), len(raw))
	}
}

// TestCompactionReportReconcilesSpansTotalsAndDispositions pins the audit arithmetic: every source
// record has one row, the totals are the spans' sums, and the loss rows count the same kinds.
func TestCompactionReportReconcilesSpansTotalsAndDispositions(t *testing.T) {
	conversation := compactionConversation()
	run := mustCompactionRun(t, conversation, compactionOptions(CompactionPolicyDense,
		func(options *ContinueOptions) { options.ProtectRecent = new(int) }))
	report := run.outcome.report
	if len(run.outcome.dispositions) != len(conversation.Messages) {
		t.Fatalf("the disposition table holds %d row(s) for %d record(s)",
			len(run.outcome.dispositions), len(conversation.Messages))
	}
	originalBytes, compactedBytes := 0, 0
	for _, span := range report.CompactedSpans {
		originalBytes += span.OriginalBytes
		compactedBytes += span.CompactedBytes
		if span.OriginalSHA256 == "" || len(span.OriginalSHA256) != 64 {
			t.Errorf("span at ordinal %d carries no full digest: %q", span.Ordinal, span.OriginalSHA256)
		}
		if span.CompactedBytes == 0 {
			t.Errorf("span at ordinal %d compacted to nothing", span.Ordinal)
		}
	}
	if report.Totals.OriginalBytes != originalBytes || report.Totals.CompactedBytes != compactedBytes ||
		report.Totals.BytesSaved != originalBytes-compactedBytes {
		t.Errorf("totals = %+v, want the spans' own sums (%d -> %d)", report.Totals, originalBytes, compactedBytes)
	}
	if report.Totals.RecordsInspected != len(conversation.Messages) ||
		report.Totals.RecordsCompacted+report.Totals.RecordsProtected+report.Totals.RecordsUnchanged !=
			report.Totals.RecordsInspected {
		t.Errorf("record totals do not reconcile: %+v", report.Totals)
	}
	losses := map[string]int{}
	for _, loss := range run.outcome.compactionLosses() {
		losses[loss.Category] = loss.Count
		if loss.Disposition != DispositionNarrowed {
			t.Errorf("loss %s disposition = %q, want %q", loss.Category, loss.Disposition, DispositionNarrowed)
		}
	}
	kinds := spanKinds(report.CompactedSpans)
	if losses[compactionLossDialogue] != kinds[CompactionSpanDialogue] ||
		losses[compactionLossResults] != kinds[CompactionSpanResult] ||
		losses[compactionLossToolInputs] != kinds[CompactionSpanToolInput] {
		t.Errorf("losses = %v do not match the span kinds %v", losses, kinds)
	}
	compactedRows := 0
	for _, row := range run.outcome.dispositions {
		if row.Compaction == CompactionDispositionCompacted {
			compactedRows++
		}
	}
	if compactedRows != report.Totals.RecordsCompacted {
		t.Errorf("%d compacted disposition row(s) for %d compacted record(s)",
			compactedRows, report.Totals.RecordsCompacted)
	}
}

// TestCompactionEmptySessionIsANoOpOrARefusedOrdinalSpec pins the empty-session edge: without ordinal
// flags it is a valid no-op, and with one it is refused because the read's space is empty.
func TestCompactionEmptySessionIsANoOpOrARefusedOrdinalSpec(t *testing.T) {
	empty := Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, SessionID: "empty"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
	}
	run := mustCompactionRun(t, empty, compactionOptions(CompactionPolicyLight, nil))
	if run.outcome.spans != 0 || run.outcome.report.Totals.BytesSaved != 0 ||
		len(run.outcome.report.CompactedSpans) != 0 {
		t.Errorf("an empty session reported %+v", run.outcome.report)
	}
	if got := compactionFieldJSON(t, run.outcome.report, "compacted_spans"); got != "[]" {
		t.Errorf("compacted_spans reads %s, want the goal's empty array", got)
	}
	if got := compactionFieldJSON(t, run.outcome.report, "eligible_regions"); got != "[]" {
		t.Errorf("eligible_regions reads %s, want the goal's empty array", got)
	}
	if got := compactionFieldJSON(t, run.outcome.report, "protected_regions"); strings.Contains(got, "null") {
		t.Errorf("a protected class serialised as null: %s", got)
	}
	if losses := run.outcome.compactionLosses(); len(losses) != 0 {
		t.Errorf("an empty session reported %d compaction loss row(s): %+v", len(losses), losses)
	}
	for _, flag := range []string{"regions", "protect"} {
		t.Run(flag, func(t *testing.T) {
			options := compactionOptions(CompactionPolicyLight, func(options *ContinueOptions) {
				spec := "0"
				if flag == "regions" {
					options.CompactRegions = &spec
				} else {
					options.Protect = &spec
				}
			})
			_, err := runCompaction(empty, nil, options)
			if !errors.Is(err, ErrBadCompaction) {
				t.Fatalf("error = %v, want ErrBadCompaction", err)
			}
			if !strings.Contains(err.Error(), "empty") {
				t.Errorf("the refusal does not name the empty space: %v", err)
			}
		})
	}
}

// TestCompactionRefusesAnUncharacterizedRead pins the post-read gate: an archive projection is refused
// by name, after the read, and is not classified as a usage error.
func TestCompactionRefusesAnUncharacterizedRead(t *testing.T) {
	archived := compactionConversation()
	archived.Fidelity.ReadFrom = archiveRead
	_, err := runCompaction(archived, nil, compactionOptions(CompactionPolicyLight, nil))
	if !errors.Is(err, ErrCompactionSourceUnsupported) {
		t.Fatalf("error = %v, want ErrCompactionSourceUnsupported", err)
	}
	if IsCompactionRefusal(err) {
		t.Error("a read-dependent refusal was classified as a usage error")
	}
	if !strings.Contains(err.Error(), archiveRead) {
		t.Errorf("the refusal does not name the read: %v", err)
	}
}
