package ccc

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// redactionLongProse is longer than every compaction policy's threshold, so the record carrying it is
// the span the composed pipeline (redact, then compact) must keep accountable end to end.
var redactionLongProse = strings.Repeat("the live branch keeps its own long account of the fixture. ", 6)

// redactionShapeConversation is one session that carries every record shape the summary's delivery rule
// answers: an abandoned branch, a system row, a sidechain turn, a reasoning-only row, whitespace-only
// dialogue, an unresolved dialogue, an empty compaction boundary and a parentless walk.
func redactionShapeConversation() Conversation {
	return Conversation{
		Source: SourceIdentity{Provider: claudeCodeProvider, SessionID: "redaction-shapes",
			Cwd: "/home/user/code/redaction"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "user", DialogueProjected: true, Dialogue: "start the work"},
			{Ordinal: 1, Role: "assistant", SourceUUID: "shape-a", DialogueProjected: true,
				Dialogue: "reading the fixtures"},
			{Ordinal: 2, Role: "assistant", SourceUUID: "shape-b", SourceParentUUID: "shape-a",
				DialogueProjected: true,
				Dialogue:          "the abandoned branch names redaction.fixture@example.invalid"},
			{Ordinal: 3, Role: "assistant", SourceUUID: "shape-c", SourceParentUUID: "shape-a",
				DialogueProjected: true,
				Dialogue: redactionLongProse +
					"the live branch names redaction.fixture@example.invalid too"},
			{Ordinal: 4, Role: "assistant", SourceUUID: "shape-d", SourceParentUUID: "shape-c",
				DialogueProjected: true, Dialogue: "the live branch continues"},
			{Ordinal: 5, Role: "system", IsSystem: true, Content: "system note: nothing sensitive"},
			{Ordinal: 6, Role: "assistant", IsSidechain: true, Content: "a subagent turn"},
			{Ordinal: 7, Role: "assistant", Thinking: "a persisted trace"},
			{Ordinal: 8, Role: "assistant", DialogueProjected: true, Dialogue: "   "},
			{Ordinal: 9, Role: "assistant", Thinking: "rendered trace",
				Content: "[Thinking]\nrendered trace\n[/Thinking]", ContentRendersThinking: true},
			{Ordinal: 10, Role: "user", IsSystem: true, IsCompactBoundary: true},
			{Ordinal: 11, Role: "assistant", SourceUUID: "shape-e", SourceParentUUID: "shape-d",
				DialogueProjected: true, Dialogue: "closing note"},
			{Ordinal: 12, Role: "assistant", SourceUUID: "shape-f", SourceParentUUID: "shape-e",
				ToolCalls: []ToolCall{{ToolUseID: "shape-call-1", Name: "Read",
					InputJSON: `{"file_path":"/home/user/code/redaction/shot.png"}`}}},
			{Ordinal: 13, Role: "user", SourceParentUUID: "shape-f", DialogueProjected: true,
				Dialogue: "here is the screenshot",
				ToolResults: []ToolResult{{
					ToolUseID: "shape-call-1", Status: "completed", ContentRaw: redactionBlockPayload,
				}}},
			{Ordinal: 14, Role: "user", DialogueProjected: true, Dialogue: "the orphaned output follows",
				ToolResults: []ToolResult{{
					ToolUseID: "shape-orphan-call", Status: "completed",
					ContentDecoded: true, ContentRaw: "orphan output text",
				}}},
		},
	}
}

// redactionBlockPayload is the reader's answer for one result that holds text beside a block no target
// reads as text.
const redactionBlockPayload = `[{"type":"text","text":"the screenshot names ` +
	`redaction.fixture@example.invalid"},` +
	`{"type":"image","source":{"media_type":"image/png","data":"iVBORw0KGgoAAAANSUhEUg"}}]`

// redactionTreeConversation is the same rule's answer for a tree target: every record a tree holds hangs
// off the line its loader walks to the last entry, and the shapes no target holds are leaves of it.
func redactionTreeConversation() Conversation {
	return Conversation{
		Source: SourceIdentity{Provider: claudeCodeProvider, SessionID: "redaction-tree",
			Cwd: "/home/user/code/redaction"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "user", DialogueProjected: true, Dialogue: "start the work"},
			{Ordinal: 1, Role: "assistant", SourceUUID: "tree-a", DialogueProjected: true,
				Dialogue: "reading the fixtures"},
			{Ordinal: 2, Role: "system", IsSystem: true, Content: "system note: nothing sensitive"},
			{Ordinal: 3, Role: "assistant", IsSidechain: true, Content: "a subagent turn"},
			{Ordinal: 4, Role: "assistant", DialogueProjected: true, Dialogue: "   "},
			{Ordinal: 5, Role: "assistant", SourceUUID: "tree-b", SourceParentUUID: "tree-a",
				Thinking: "rendered trace", Content: "[Thinking]\nrendered trace\n[/Thinking]",
				ContentRendersThinking: true},
			{Ordinal: 6, Role: "assistant", SourceUUID: "tree-c", SourceParentUUID: "tree-b",
				DialogueProjected: true,
				Dialogue:          "the live line names redaction.fixture@example.invalid"},
			{Ordinal: 7, Role: "assistant", SourceUUID: "tree-d", SourceParentUUID: "tree-c",
				Thinking: "a persisted trace"},
		},
	}
}

// runSyntheticRedactionRoute runs one conversion over a conversation this test built, so the engine's own
// selection path is exercised without a committed fixture for the shape.
func runSyntheticRedactionRoute(
	t *testing.T, target string, conversation Conversation, mutate func(*ContinueOptions),
) redactionRouteRun {
	t.Helper()
	// A characterized read names the file it read; the conversion measures that file's digest before and
	// after installing, so the synthetic document stands behind bytes this test owns.
	sourcePath := filepath.Join(t.TempDir(), "synthetic-transcript.jsonl")
	bytesOnDisk := []byte("{\"synthetic\":true}\n")
	if err := os.WriteFile(sourcePath, bytesOnDisk, 0o600); err != nil {
		t.Fatal(err)
	}
	conversation.Source.SourcePath = sourcePath
	conversation.Source.FileSize = int64(len(bytesOnDisk))
	options := ContinueOptions{
		Ref:          Ref{Provider: conversation.Source.Provider, ID: conversation.Source.SessionID},
		Target:       target,
		Config:       fixtureConfig(t),
		Reader:       fixedCoreReads{conversation: conversation},
		TargetHome:   t.TempDir(),
		TargetBinary: missingTargetBinary,
		Verify:       VerifyNone,
	}
	if mutate != nil {
		mutate(&options)
	}
	result, err := Continue(context.Background(), options)
	if err != nil {
		t.Fatalf("%s: continuing: %v", target, err)
	}
	if result.Installation.State != InstallationStateInstalled {
		t.Fatalf("%s: installation = %+v", target, result.Installation)
	}
	data, err := os.ReadFile(result.TargetSession.Path)
	if err != nil {
		t.Fatalf("%s: reading the installed session: %v", target, err)
	}
	return redactionRouteRun{result: result, bytes: data}
}

// redactionLossParity answers where the redacted run's omissions differ from the unflagged run's: every
// category the unflagged conversion reports keeps its own count, and a category only a selected lowering
// states may appear at zero.
func redactionLossParity(baseline, redacted []Loss) []string {
	want := make(map[string]string, len(baseline))
	for _, loss := range baseline {
		want[loss.Category] = loss.Disposition + "×" + strconv.Itoa(loss.Count)
	}
	var problems []string
	for _, loss := range redacted {
		if strings.HasPrefix(loss.Category, "redacted_") {
			continue
		}
		held, known := want[loss.Category]
		delete(want, loss.Category)
		if !known {
			if loss.Count != 0 {
				problems = append(problems, loss.Category+"="+strconv.Itoa(loss.Count)+", want none")
			}
			continue
		}
		if got := loss.Disposition + "×" + strconv.Itoa(loss.Count); got != held {
			problems = append(problems, loss.Category+"="+got+", want "+held)
		}
	}
	for category, held := range want {
		problems = append(problems, category+" missing, want "+held)
	}
	sort.Strings(problems)
	return problems
}

func lossRowCount(losses []Loss, category string) (int, bool) {
	for _, loss := range losses {
		if loss.Category == category {
			return loss.Count, loss.Disposition == DispositionNarrowed
		}
	}
	return 0, false
}

// The compact token is assembled here so the committed file holds no JWT-shaped literal of its own; the
// pieces are the base64url segments the rule matches, joined by the dots every token states.
var (
	redactionJWTSignature = "c2lnbmF0dXJlLXZhbHVl"
	redactionJWT          = "eyJhbGciOiJIUzI1NiJ9" + "." + "eyJzdWIiOiIxMjM0NTY3ODkw" + "." +
		redactionJWTSignature
)

// TestRedactionImplicitRunCarriesTheShapesUnflaggedConversionAccepts is the implicit-selection arm: with no
// --select, the flags must succeed on every shape an unflagged conversion lowers and report the same
// omissions that conversion reports, instead of handing a writer the unreduced read.
func TestRedactionImplicitRunCarriesTheShapesUnflaggedConversionAccepts(t *testing.T) {
	stubOpenCodeImporter(t)
	// A linear target lowers the read's own line, so its shape holds an abandoned branch; a tree target
	// holds the branch a source recorded, so its shape carries the shapes no writer holds as leaves.
	cases := []struct {
		name         string
		target       string
		conversation func() Conversation
		mutate       func(*ContinueOptions)
	}{
		{name: "codex", target: TargetCodex, conversation: redactionShapeConversation},
		{name: "codex-with-compaction", target: TargetCodex, conversation: redactionShapeConversation,
			mutate: func(options *ContinueOptions) {
				options.Compact = new(CompactionPolicyLight)
			}},
		{name: "opencode", target: TargetOpenCode, conversation: redactionShapeConversation},
		{name: "pi", target: TargetPi, conversation: redactionTreeConversation},
		{name: "omp", target: TargetOMP, conversation: redactionTreeConversation},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			conversation := test.conversation()
			baseline := runSyntheticRedactionRoute(t, test.target, conversation, test.mutate)
			if baseline.result.Conversion.Redaction != nil {
				t.Fatal("the unflagged run reported a redaction block")
			}
			redacted := runSyntheticRedactionRoute(t, test.target, conversation,
				func(options *ContinueOptions) {
					if test.mutate != nil {
						test.mutate(options)
					}
					options.Redact = new(RedactionCategoryPII)
				})
			report := redacted.result.Conversion.Redaction
			if report == nil || len(report.RedactedSpans) == 0 {
				t.Fatalf("the implicit run reported %+v", report)
			}
			if redacted.result.Conversion.Selection != nil {
				t.Error("an implicit redaction reported a selection block")
			}
			if problems := redactionLossParity(baseline.result.Conversion.Losses,
				redacted.result.Conversion.Losses); len(problems) > 0 {
				t.Errorf("the redacted run's omissions differ from the unflagged run's: %s",
					strings.Join(problems, "; "))
			}
			if bytes.Contains(redacted.bytes, []byte("redaction.fixture@example.invalid")) {
				t.Error("the installed artifact still holds the redacted value")
			}
			if !bytes.Contains(redacted.bytes, []byte("[ccc:redacted category=pii")) {
				t.Error("the installed artifact carries no redaction marker")
			}
			for _, row := range redacted.result.Conversion.Dispositions {
				if row.Requirement != "" {
					t.Errorf("row %d requirement = %q, want none: no --select named it", row.Position,
						row.Requirement)
				}
			}
		})
	}
}

// TestRedactionImplicitCompactionKeepsTheUnflaggedOmissions pins the composition's second half: when
// --redact and --compact dense compose and compaction really rewrites a record, the re-bound selection
// must still state every omission class the unflagged conversion reports for the same session.
func TestRedactionImplicitCompactionKeepsTheUnflaggedOmissions(t *testing.T) {
	conversation := redactionShapeConversation()
	baseline := runSyntheticRedactionRoute(t, TargetCodex, conversation, nil)
	if !bytes.Contains(baseline.bytes, []byte("redaction.fixture@example.invalid")) {
		t.Fatal("the unflagged artifact holds no fixture value, so the shape proves nothing")
	}
	dense := CompactionPolicyDense
	redacted := runSyntheticRedactionRoute(t, TargetCodex, conversation,
		func(options *ContinueOptions) {
			options.Redact = new(RedactionCategoryPII)
			options.Compact = &dense
		})
	report := redacted.result.Conversion.Redaction
	if report == nil || len(report.RedactedSpans) == 0 {
		t.Fatalf("the composed run reported %+v", report)
	}
	if redacted.result.Conversion.Selection != nil {
		t.Error("an implicit redaction reported a selection block")
	}
	compaction := redacted.result.Conversion.Compaction
	if compaction == nil || len(compaction.CompactedSpans) == 0 ||
		compaction.Totals.RecordsCompacted == 0 {
		t.Fatalf("the composed run compacted nothing: %+v", compaction)
	}
	countOf := func(losses []Loss, category string) (int, bool) {
		for _, loss := range losses {
			if loss.Category == category {
				return loss.Count, true
			}
		}
		return 0, false
	}
	for _, category := range []string{
		"inactive_branch_records", "system_records", "sidechain_messages", "unpaired_tool_results",
	} {
		want, wantRow := countOf(baseline.result.Conversion.Losses, category)
		got, gotRow := countOf(redacted.result.Conversion.Losses, category)
		if !wantRow || !gotRow {
			t.Errorf("%s: unflagged row %v, redacted row %v, want both", category, wantRow, gotRow)
			continue
		}
		if want == 0 {
			t.Errorf("%s = 0 in the unflagged run, so the shape states no such record", category)
		}
		if got != want {
			t.Errorf("%s: redacted run reported %d, unflagged run reported %d", category, got, want)
		}
	}
	for _, category := range []string{"unresolved_source_parents", "whitespace_only_dialogue",
		"empty_user_messages"} {
		want, _ := countOf(baseline.result.Conversion.Losses, category)
		if got, held := countOf(redacted.result.Conversion.Losses, category); held && got != want {
			t.Errorf("%s: redacted run reported %d, unflagged run reported %d", category, got, want)
		}
	}
	withoutCompaction := func(losses []Loss) []Loss {
		kept := make([]Loss, 0, len(losses))
		for _, loss := range losses {
			if strings.HasPrefix(loss.Category, "compacted_") {
				continue
			}
			kept = append(kept, loss)
		}
		return kept
	}
	if problems := redactionLossParity(withoutCompaction(baseline.result.Conversion.Losses),
		withoutCompaction(redacted.result.Conversion.Losses)); len(problems) > 0 {
		t.Errorf("the composed run's omissions differ from the unflagged run's: %s",
			strings.Join(problems, "; "))
	}
	if bytes.Contains(redacted.bytes, []byte("redaction.fixture@example.invalid")) {
		t.Error("the installed artifact still holds the redacted value")
	}
	if !bytes.Contains(redacted.bytes, []byte("[ccc:compacted policy=dense")) {
		t.Error("the installed artifact carries no compaction marker")
	}
}

// TestRedactionImplicitRunOmitsWithheldRecords pins the delivery rule's other half: a record no target
// holds is not scanned, because none of its bytes reach the target the audit accounts for.
func TestRedactionImplicitRunOmitsWithheldRecords(t *testing.T) {
	conversation := Conversation{
		Source: SourceIdentity{Provider: claudeCodeProvider, SessionID: "redaction-withheld",
			Cwd: "/home/user/code/redaction"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "assistant", SourceUUID: "held-a", DialogueProjected: true,
				Dialogue: "opening the work"},
			{Ordinal: 1, Role: "system", IsSystem: true,
				Content: "the system row names redaction.fixture@example.invalid"},
			{Ordinal: 2, Role: "assistant", SourceUUID: "held-b", SourceParentUUID: "held-a",
				DialogueProjected: true,
				Dialogue:          "the live line names redaction.fixture@example.invalid"},
		},
	}
	run := runSyntheticRedactionRoute(t, TargetCodex, conversation, func(options *ContinueOptions) {
		options.Redact = new(RedactionCategoryPII)
	})
	report := run.result.Conversion.Redaction
	if report == nil || len(report.RedactedSpans) == 0 {
		t.Fatalf("the run reported %+v", report)
	}
	for _, span := range report.RedactedSpans {
		if span.Ordinal == 1 {
			t.Errorf("the withheld system row was scanned: %+v", span)
		}
	}
	for _, row := range run.result.Conversion.Dispositions {
		if row.Position == 1 && row.Redaction != RedactionDispositionOmitted {
			t.Errorf("the withheld row = %q, want omitted", row.Redaction)
		}
	}
	if bytes.Contains(run.bytes, []byte("redaction.fixture@example.invalid")) {
		t.Error("the installed artifact carries the withheld row's text")
	}
}

// TestRedactionRedactsMixedTextAndImageToolResult pins the payload the reader answers as content blocks:
// the text a tool wrote is scanned in place and the block no target reads as text keeps its bytes.
func TestRedactionRedactsMixedTextAndImageToolResult(t *testing.T) {
	const image = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
	content := `[{"type":"text","text":"the screenshot names redaction.fixture@example.invalid"},` +
		`{"type":"image","source":{"media_type":"image/png","data":"` + image + `"}}]`
	conversation := Conversation{
		Source: SourceIdentity{Provider: claudeCodeProvider, SessionID: "mixed-blocks",
			Cwd: "/home/user/code/redaction"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "assistant", DialogueProjected: true, Dialogue: "reading the screenshot",
				ToolCalls: []ToolCall{{ToolUseID: "call_1", Name: "Read",
					InputJSON: `{"file_path":"/tmp/shot.png"}`}}},
			{Ordinal: 1, Role: "user", ToolResults: []ToolResult{{
				ToolUseID: "call_1", Status: "completed", ContentRaw: content, ContentSize: len(content),
			}}},
		},
	}
	run := mustRedactionRun(t, conversation, testRedactionOptions(RedactionCategoryPII))
	run.finalize(nil, false)
	result := run.outcome.conversation.Messages[1].ToolResults[0]
	if result.PersistedOutputUnresolved {
		t.Fatal("the fixture result was marked unresolved")
	}
	if !json.Valid([]byte(result.ContentRaw)) {
		t.Fatalf("the redacted payload is not valid JSON: %s", result.ContentRaw)
	}
	if strings.Contains(result.ContentRaw, "redaction.fixture@example.invalid") {
		t.Errorf("the redacted payload still holds the address: %s", result.ContentRaw)
	}
	if !strings.Contains(result.ContentRaw, image) {
		t.Errorf("the image block lost its bytes: %s", result.ContentRaw)
	}
	if text, blocks := resultText(result); strings.Contains(text, "redaction.fixture") || blocks != 1 {
		t.Errorf("the decoded text = %q with %d non-text block(s), want the redacted text and one image",
			text, blocks)
	}
	if len(run.report.RedactedSpans) != 1 ||
		run.report.RedactedSpans[0].Kind != RedactionSpanToolResult {
		t.Errorf("spans = %+v, want one tool_result span", run.report.RedactedSpans)
	}
}

// TestRedactionBlockTextKeysAreCaseInsensitiveAndWalkedAsJSON pins the two shapes the block walk missed:
// a member the writer reads as the block's text whatever its key's case, and a text block whose own
// value is a JSON document holding an assignment.
func TestRedactionBlockTextKeysAreCaseInsensitiveAndWalkedAsJSON(t *testing.T) {
	const image = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
	const assigned = "abcdefgh12345678"
	content := `[{"type":"text","Text":"the address is redaction.fixture@example.invalid"},` +
		`{"type":"RESULT","result":"{\"api_key\":\"` + assigned + `\"}"},` +
		`{"type":"image","source":{"media_type":"image/png","data":"` + image + `"}}]`
	conversation := Conversation{
		Source: SourceIdentity{Provider: claudeCodeProvider, SessionID: "case-block-keys",
			Cwd: "/home/user/code/redaction"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "assistant", DialogueProjected: true, Dialogue: "reading the payload",
				ToolCalls: []ToolCall{{ToolUseID: "call_1", Name: "Read",
					InputJSON: `{"file_path":"/tmp/payload.claude.json"}`}}},
			{Ordinal: 1, Role: "user", ToolResults: []ToolResult{{
				ToolUseID: "call_1", Status: "completed", ContentRaw: content, ContentSize: len(content),
			}}},
		},
	}
	run := mustRedactionRun(t, conversation,
		testRedactionOptions(RedactionCategorySecrets+","+RedactionCategoryPII))
	run.finalize(nil, false)
	result := run.outcome.conversation.Messages[1].ToolResults[0]
	if !json.Valid([]byte(result.ContentRaw)) {
		t.Fatalf("the redacted payload is not valid JSON: %s", result.ContentRaw)
	}
	for _, absent := range []string{"redaction.fixture@example.invalid", assigned} {
		if strings.Contains(result.ContentRaw, absent) {
			t.Errorf("the redacted payload still holds %q: %s", absent, result.ContentRaw)
		}
	}
	if !strings.Contains(result.ContentRaw, image) {
		t.Errorf("the image block lost its bytes: %s", result.ContentRaw)
	}
	if !strings.Contains(result.ContentRaw, "[ccc:redacted category=pii") ||
		!strings.Contains(result.ContentRaw, "[ccc:redacted category=secrets") {
		t.Errorf("the payload carries no marker for both blocks: %s", result.ContentRaw)
	}
	if text, blocks := resultText(result); blocks != 1 || strings.Contains(text, "redaction.fixture") {
		t.Errorf("the decoded text = %q with %d non-text block(s), want the redacted text and one image",
			text, blocks)
	}
	if len(run.report.RedactedSpans) != 2 {
		t.Errorf("spans = %+v, want one per text member", run.report.RedactedSpans)
	}
}

// TestRedactionRefusesAForgeMarkerPrefix pins the marker authority: only the exact text this build emits
// shields bytes, so a forged prefix in untrusted text hides nothing.
func TestRedactionRefusesAForgeMarkerPrefix(t *testing.T) {
	matcher := mustRedactionMatcher(t, testRedactionOptions(RedactionCategorySecrets))
	secret := "s" + "k-proj-" + strings.Repeat("A", 24)
	forged := "[ccc:redacted " + secret + "]"
	next, facts := matcher.redactText(forged)
	if len(facts) == 0 {
		t.Fatalf("%q answered no redaction", forged)
	}
	if strings.Contains(next, secret) {
		t.Errorf("the forged prefix shielded the secret: %q", next)
	}
	if facts[0].ruleID != "secrets:api_key" {
		t.Errorf("rule = %q, want the key's own rule", facts[0].ruleID)
	}
	digest := redactionShortDigest("x")
	kept := "[ccc:redacted category=secrets sha256=" + digest + "] " + secret
	next, facts = matcher.redactText(kept)
	if len(facts) != 1 || !strings.HasPrefix(next, "[ccc:redacted category=secrets sha256="+digest+"]") {
		t.Errorf("next = %q, facts = %+v, want the canonical marker kept and one span", next, facts)
	}
	if strings.Contains(next, secret) {
		t.Errorf("the trailing secret survived: %q", next)
	}
}

// TestRedactionAssignmentForgedMarkerValueIsRedactedWholly pins the assignment's own placeholder rule:
// only the whole marker this build emits is already redacted, so a value that merely opens with the
// reserved prefix is rewritten with every byte behind it rather than shielding them.
func TestRedactionAssignmentForgedMarkerValueIsRedactedWholly(t *testing.T) {
	matcher := mustRedactionMatcher(t, testRedactionOptions(RedactionCategorySecrets))
	cases := []struct {
		name       string
		text       string
		valueBytes int
		absent     []string
	}{
		{"unquoted-remainder", "api_key=[ccc:redacted fake]REAL_SECRET", 30,
			[]string{"fake]REAL_SECRET", "REAL_SECRET"}},
		{"quoted-token-value", `token="[ccc:redacted nope"`, 18, []string{"nope"}},
		{"quoted-password-value", `password="[ccc:redacted fake]"`, 19, []string{"fake"}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			next, facts := matcher.redactText(test.text)
			if len(facts) != 1 || facts[0].ruleID != "secrets:assignment" {
				t.Fatalf("%q answered %+v, want the assignment rule", test.text, facts)
			}
			if facts[0].originalBytes != test.valueBytes {
				t.Errorf("original_bytes = %d, want the whole value's %d bytes",
					facts[0].originalBytes, test.valueBytes)
			}
			for _, absent := range test.absent {
				if strings.Contains(next, absent) {
					t.Errorf("the rewritten value still holds %q: %q", absent, next)
				}
			}
		})
	}
	kept := "[ccc:redacted category=secrets sha256=" + redactionShortDigest("kept") + "]"
	if next, facts := matcher.redactText("password=" + kept); len(facts) != 0 || next != "password="+kept {
		t.Errorf("the canonical marker value answered %+v over %q, want it left as already redacted",
			facts, next)
	}
	suffixed := `my_token="abcabcabcabcabcabc"`
	if next, facts := matcher.redactText(suffixed); len(facts) != 0 || next != suffixed {
		t.Errorf("a suffixed assignment name answered %+v over %q, want no match", facts, next)
	}
}

// TestRedactionAssignmentKeepsTheTextsDelimiters pins the value's own end in the text around it: a
// closing brace, tag or quote is not part of the secret, and a whole stand-in stays exempt inside one.
func TestRedactionAssignmentKeepsTheTextsDelimiters(t *testing.T) {
	matcher := mustRedactionMatcher(t, testRedactionOptions(RedactionCategorySecrets))
	cases := []struct {
		name           string
		text           string
		value          string
		prefix, suffix string
	}{
		{"braced-value", "{api_key=secret123}", "secret123", "{api_key=[ccc:redacted ", "}"},
		{"tagged-value", "<env api_key=secret123>", "secret123", "<env api_key=[ccc:redacted ", ">"},
		{"double-quoted-value", `api_key="a{b}c<d>123456"`, "a{b}c<d>123456",
			`api_key="[ccc:redacted `, `"`},
		{"single-quoted-value", `token='a{b}c<d>123456'`, "a{b}c<d>123456",
			`token='[ccc:redacted `, `'`},
		{"stand-in-with-a-tail", "api_key=${API_KEY}tail-secret", "${API_KEY}tail-secret",
			"api_key=[ccc:redacted ", "]"},
		{"forged-prefix-in-a-brace", "{api_key=[ccc:redacted fake]tail-secret}",
			"[ccc:redacted fake]tail-secret", "{api_key=[ccc:redacted ", "}"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			next, facts := matcher.redactText(test.text)
			if len(facts) != 1 || facts[0].ruleID != "secrets:assignment" {
				t.Fatalf("%q answered %+v, want the one assignment span", test.text, facts)
			}
			if facts[0].originalBytes != len(test.value) {
				t.Errorf("original_bytes = %d, want the value's %d bytes",
					facts[0].originalBytes, len(test.value))
			}
			if !strings.HasPrefix(next, test.prefix) || !strings.HasSuffix(next, test.suffix) {
				t.Errorf("%q became %q, want the delimiter around the value kept", test.text, next)
			}
			if strings.Contains(next, test.value) {
				t.Errorf("the value survived: %q", next)
			}
		})
	}
	for _, text := range []string{"{api_key=${API_KEY}}", "<env api_key=<YOUR_TOKEN>>"} {
		if next, facts := matcher.redactText(text); len(facts) != 0 || next != text {
			t.Errorf("%q is a whole stand-in, want it and its delimiter kept: %q (%d fact(s))",
				text, next, len(facts))
		}
	}
}

// TestRedactionResolvesOverlapsAcrossACanonicalMarker pins the global resolution: a candidate that opens
// before a marker and another that opens inside the first must both keep the bytes no accepted span holds.
func TestRedactionResolvesOverlapsAcrossACanonicalMarker(t *testing.T) {
	matcher := mustRedactionMatcher(t,
		testRedactionOptions("", `alpha.*?omega`, `ega-bravo-charlie`))
	marker := "[ccc:redacted category=custom sha256=" + redactionShortDigest("m") + "]"
	text := "alpha" + marker + "omega-bravo-charlie"
	next, facts := matcher.redactText(text)
	if strings.Contains(next, "bravo-charlie") {
		t.Fatalf("the second candidate's tail survived: %q", next)
	}
	if len(facts) != 3 {
		t.Fatalf("facts = %+v over %q, want the marker's two sides and the clipped tail", facts, next)
	}
	if !strings.Contains(next, marker) {
		t.Errorf("the canonical marker was rewritten: %q", next)
	}
}

// TestRedactionZeroMatchWarnsAndImplicitRowsCarryNoRequirement pins the two reporting conventions: a run
// whose rules matched nothing says so in the warnings, and no row claims a requirement no --select named.
func TestRedactionZeroMatchWarnsAndImplicitRowsCarryNoRequirement(t *testing.T) {
	run := runSyntheticRedactionRoute(t, TargetCodex, redactionShapeConversation(),
		func(options *ContinueOptions) {
			options.RedactPatterns = []string{`NO-SUCH-VALUE-[0-9]{4}`}
		})
	report := run.result.Conversion.Redaction
	if report == nil || report.Totals.SpansRedacted != 0 {
		t.Fatalf("the zero-match run reported %+v", report)
	}
	warned := false
	for _, warning := range run.result.Warnings {
		if strings.Contains(warning, "no span matched the active redaction rules") {
			warned = true
		}
	}
	if !warned {
		t.Errorf("warnings = %v, want the zero-match note", run.result.Warnings)
	}
	for _, row := range run.result.Conversion.Dispositions {
		if row.Requirement != "" {
			t.Errorf("row %d requirement = %q, want none", row.Position, row.Requirement)
		}
	}
}

// TestRedactionJSONAssignmentValuesNameTheTokenTheyHold pins the assignment walk: a value a higher
// specificity rule names keeps that rule's identity, a value whose marker prefix shields a trailing
// secret is still redacted, and an object's own keys are scanned.
func TestRedactionJSONAssignmentValuesNameTheTokenTheyHold(t *testing.T) {
	matcher := mustRedactionMatcher(t, testRedactionOptions(RedactionCategorySecrets))
	token := "gh" + "p_" + strings.Repeat("a", 40)
	cases := []struct {
		name   string
		raw    string
		ruleID string
		absent string
	}{
		{"github-token", `{"api_key":"` + token + `"}`, "secrets:github_token", token},
		{"jwt", `{"access_token":"` + redactionJWT + `"}`, "secrets:jwt", redactionJWTSignature},
		{"marker-then-secret",
			`{"api_key":"[ccc:redacted category=secrets sha256=deadbeef] abcdefghijklmnop"}`,
			"secrets:assignment", "abcdefghijklmnop"},
		{"numeric-value", `{"api_key":4111111111111111}`, "secrets:assignment", "4111111111111111"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			next, facts, err := redactJSONText(test.raw, matcher)
			if err != nil {
				t.Fatalf("redacting %s: %v", test.raw, err)
			}
			if len(facts) == 0 || facts[0].ruleID != test.ruleID {
				t.Fatalf("facts = %+v, want the %s rule", facts, test.ruleID)
			}
			if !json.Valid([]byte(next)) {
				t.Fatalf("the redacted payload is not valid JSON: %s", next)
			}
			if strings.Contains(next, test.absent) {
				t.Errorf("the payload still holds %q: %s", test.absent, next)
			}
		})
	}
	keyed := `{"` + token + `":"value","count":1}`
	next, facts, err := redactJSONText(keyed, matcher)
	if err != nil {
		t.Fatalf("redacting a secret-bearing key: %v", err)
	}
	if len(facts) != 1 || !json.Valid([]byte(next)) || strings.Contains(next, token) {
		t.Fatalf("next = %s, facts = %+v, want the key redacted and the document valid", next, facts)
	}
	var decoded map[string]json.RawMessage
	if err := json.Unmarshal([]byte(next), &decoded); err != nil {
		t.Fatalf("decoding the redacted object: %v", err)
	}
	if string(decoded["count"]) != "1" {
		t.Errorf("count = %s, want the untouched number", decoded["count"])
	}
}

// TestRedactionJSONAssignmentPartialMatchRedactsTheWholeValue pins the assignment's own rule against the
// partial match: a rule that named only part of the value left the bytes around its marker standing, and
// the key still stated them as this value.
func TestRedactionJSONAssignmentPartialMatchRedactsTheWholeValue(t *testing.T) {
	token := "gh" + "p_" + strings.Repeat("c", 40)
	cases := []struct {
		name     string
		raw      string
		literal  string
		category string
		absent   []string
	}{
		{"pii-before-assignment", `{"api_key":"user@example.com:SUPER_SECRET_VALUE"}`,
			"user@example.com:SUPER_SECRET_VALUE", RedactionCategorySecrets + "," + RedactionCategoryPII,
			[]string{"SUPER_SECRET_VALUE", "user@example.com"}},
		{"token-key-trailing-bytes", `{"token":"` + token + ` trailing_secret"}`, token + " trailing_secret",
			RedactionCategorySecrets, []string{"trailing_secret", token}},
		{"prefix-before-token", `{"api_key":"prefix ` + token + ` trailing_secret"}`,
			"prefix " + token + " trailing_secret", RedactionCategorySecrets,
			[]string{"trailing_secret", token, "prefix "}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			matcher := mustRedactionMatcher(t, testRedactionOptions(test.category))
			next, facts, err := redactJSONText(test.raw, matcher)
			if err != nil {
				t.Fatalf("redacting %s: %v", test.raw, err)
			}
			if len(facts) != 1 || facts[0].ruleID != "secrets:assignment" {
				t.Fatalf("facts = %+v, want the one assignment span the key states", facts)
			}
			if facts[0].originalBytes != len(test.literal) {
				t.Errorf("original_bytes = %d, want the whole value's %d bytes",
					facts[0].originalBytes, len(test.literal))
			}
			if !json.Valid([]byte(next)) {
				t.Fatalf("the redacted payload is not valid JSON: %s", next)
			}
			for _, absent := range test.absent {
				if strings.Contains(next, absent) {
					t.Errorf("the payload still holds %q: %s", absent, next)
				}
			}
			var decoded map[string]json.RawMessage
			if err := json.Unmarshal([]byte(next), &decoded); err != nil {
				t.Fatalf("decoding the redacted object: %v", err)
			}
			for _, value := range decoded {
				var text string
				if err := json.Unmarshal(value, &text); err != nil {
					t.Fatalf("decoding the redacted member: %v", err)
				}
				if !redactionCanonicalMarker(text) {
					t.Errorf("the member = %q, want the one canonical marker", text)
				}
			}
		})
	}
}

// TestRedactionRedactsEveryProjectionRowOfOneInvocation pins the Codex multi-file apply_patch unit: the
// audit counts one invocation while every projected call row carries the rewritten input.
func TestRedactionRedactsEveryProjectionRowOfOneInvocation(t *testing.T) {
	patch := readFixtureConversation(t, codexPatchFixtureRef)
	pattern := `\*\*\* Update File: internal/retry/config\.go`
	run := mustRedactionRun(t, patch, ContinueOptions{Target: TargetClaude,
		RedactPatterns: []string{pattern}})
	run.finalize(nil, false)
	if len(run.report.RedactedSpans) != 1 {
		t.Fatalf("spans = %+v, want the coalesced unit counted once", run.report.RedactedSpans)
	}
	rows := 0
	for _, message := range run.outcome.conversation.Messages {
		for _, call := range message.ToolCalls {
			rows++
			if !strings.Contains(call.InputJSON, "[ccc:redacted category=custom") {
				t.Errorf("the projection row at ordinal %d kept its unredacted input", message.Ordinal)
			}
		}
	}
	if rows != 2 {
		t.Fatalf("the fixture read %d call row(s), want the reader's two-row projection", rows)
	}
	if count, narrowed := lossRowCount(run.losses, redactionLossToolInputs); !narrowed || count != 1 {
		t.Errorf("tool-input loss = %d narrowed=%v, want the one invocation", count, narrowed)
	}
}

// TestRedactionLossesCountTwoIdLessCallsOnOneRecord pins the occurrence key: two calls with no recorded id
// are two rewritten bodies, not one.
func TestRedactionLossesCountTwoIdLessCallsOnOneRecord(t *testing.T) {
	token := "gh" + "p_" + strings.Repeat("b", 40)
	conversation := Conversation{
		Source: SourceIdentity{Provider: claudeCodeProvider, SessionID: "id-less-calls",
			Cwd: "/home/user/code/redaction"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "assistant", DialogueProjected: true, Dialogue: "two anonymous calls",
				ToolCalls: []ToolCall{
					{Name: "Bash", InputJSON: `{"command":"curl -H 'Authorization: Bearer ` + token + `'"}`},
					{Name: "Bash", InputJSON: `{"command":"echo ` + token + `"}`},
				}},
		},
	}
	run := mustRedactionRun(t, conversation, testRedactionOptions(RedactionCategorySecrets))
	run.finalize(nil, false)
	if count, narrowed := lossRowCount(run.losses, redactionLossToolInputs); !narrowed || count != 2 {
		t.Errorf("tool-input loss = %d narrowed=%v, want the two id-less calls", count, narrowed)
	}
	if len(run.report.RedactedSpans) != 2 {
		t.Errorf("spans = %+v, want one span per call", run.report.RedactedSpans)
	}
}

// TestRedactionRedactsAToolCallsFilePath closes the summary's own path: a decisions summary prints the
// recorded path, so the path is scanned wherever the call is.
func TestRedactionRedactsAToolCallsFilePath(t *testing.T) {
	path := "/home/user/private/redaction.fixture@example.invalid/notes.md"
	conversation := Conversation{
		Source: SourceIdentity{Provider: claudeCodeProvider, SessionID: "file-path",
			Cwd: "/home/user/code/redaction"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "assistant", DialogueProjected: true, Dialogue: "opening the notes",
				ToolCalls: []ToolCall{{ToolUseID: "call_1", Name: "Read", FilePath: path,
					InputJSON: `{"file_path":"` + path + `"}`}}},
			{Ordinal: 1, Role: "user", ToolResults: []ToolResult{{ToolUseID: "call_1", Status: "completed",
				ContentDecoded: true, ContentRaw: "the notes"}}},
			{Ordinal: 2, Role: "assistant", DialogueProjected: true, Dialogue: "closing"},
		},
	}
	style := SummaryStyleDecisions
	run := runSyntheticRedactionRoute(t, TargetCodex, conversation, func(options *ContinueOptions) {
		options.Redact = new(RedactionCategoryPII)
		options.Summary = &style
	})
	report := run.result.Conversion.Redaction
	if report == nil || len(report.RedactedSpans) == 0 {
		t.Fatalf("the run reported %+v", report)
	}
	kinds := map[string]int{}
	for _, span := range report.RedactedSpans {
		kinds[span.Kind]++
	}
	if kinds[RedactionSpanToolInput] == 0 {
		t.Errorf("spans = %+v, want the call's path audited as its input", report.RedactedSpans)
	}
	if run.result.Conversion.Summary == nil {
		t.Fatal("the run reported no summary block")
	}
	if bytes.Contains(run.bytes, []byte("redaction.fixture@example.invalid")) {
		t.Errorf("the installed artifact leaked the path's address:\n%s", run.bytes)
	}
	if !bytes.Contains(run.bytes, []byte("[ccc:summary schema=")) {
		t.Error("the artifact carries no summary envelope")
	}
}

// TestRedactionPhoneRulesRequireAWholeNumber pins the two tightened phone rules: a leading identifier is
// not a country code, and an unmatched parenthesis is not a number.
func TestRedactionPhoneRulesRequireAWholeNumber(t *testing.T) {
	matcher := mustRedactionMatcher(t, testRedactionOptions(RedactionCategoryPII))
	cases := []struct {
		name     string
		text     string
		redacted bool
		rule     string
	}{
		{"paren-number", "call (202) 555-0147 now", true, "pii:phone"},
		{"bare-number", "call 202-555-0147 now", true, "pii:phone"},
		{"mismatched-paren", "x(123-456-7890 and more", true, "pii:phone"},
		{"identifier-prefix", "deadbeef+44 20 7946 0958", false, ""},
		{"intl-number", "call +44 20 7946 0958 now", true, "pii:phone_intl"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			next, facts := matcher.redactText(test.text)
			if !test.redacted {
				if len(facts) != 0 || next != test.text {
					t.Fatalf("%q was redacted to %q (%d fact(s))", test.text, next, len(facts))
				}
				return
			}
			if len(facts) == 0 || facts[0].ruleID != test.rule {
				t.Fatalf("%q answered %+v, want the %s rule", test.text, facts, test.rule)
			}
			if strings.HasPrefix(test.text, "call ") && !strings.HasPrefix(next, "call ") {
				t.Errorf("redaction moved the surrounding prose: %q", next)
			}
			if test.name == "mismatched-paren" && !strings.HasPrefix(next, "x(") {
				t.Errorf("the unmatched parenthesis was consumed as part of the number: %q", next)
			}
		})
	}
}

// TestRedactionPreserveNamesAUnitExcludedBySelect pins the not-applicable class: a preserved ordinal the
// selection left behind is reported, never revived.
func TestRedactionPreserveNamesAUnitExcludedBySelect(t *testing.T) {
	selection, preserve := "0-3", "4"
	run := runRedactionRoute(t, t.TempDir(), redactionRouteCase{
		name: "claude-to-codex", ref: claudeRedactionFixtureRef, target: TargetCodex,
		source: "claude/-home-user-code-redaction/" + claudeRedactionFixtureRef.ID + ".jsonl",
	}, redactionRouteOptions(func(options *ContinueOptions) {
		options.Selection = &selection
		options.RedactPreserve = &preserve
	}))
	report := run.result.Conversion.Redaction
	if report == nil || report.NotApplicable == nil {
		t.Fatalf("the run reported %+v", report)
	}
	if report.NotApplicable.Count != 1 || report.NotApplicable.Regions[0] != "4" {
		t.Errorf("not_applicable = %+v, want the selected-out ordinal 4", report.NotApplicable)
	}
}

// TestRedactionRedactsAnImportedSummaryFile covers both imported shapes: a ccc-summary artifact and the
// Markdown envelope its own exporter writes carry the active rules like any other summary body.
func TestRedactionRedactsAnImportedSummaryFile(t *testing.T) {
	const secret = "abcabcabcabcabcabc"
	read := readFixtureConversation(t, claudeRedactionFixtureRef)
	cases := []struct {
		name     string
		envelope bool
		write    func(t *testing.T, artifact SummaryArtifact) string
	}{
		{name: "json-artifact", write: func(t *testing.T, artifact SummaryArtifact) string {
			encoded, err := json.Marshal(artifact)
			if err != nil {
				t.Fatalf("encoding the artifact: %v", err)
			}
			path := filepath.Join(t.TempDir(), "handoff.json")
			if err := os.WriteFile(path, encoded, 0o600); err != nil {
				t.Fatal(err)
			}
			return path
		}},
		{name: "markdown-envelope", envelope: true,
			write: func(t *testing.T, artifact SummaryArtifact) string {
				path := filepath.Join(t.TempDir(), "handoff.md")
				if err := os.WriteFile(path, []byte(artifact.Envelope()), 0o600); err != nil {
					t.Fatal(err)
				}
				return path
			}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			positions := identityPositions(len(read.Messages))
			artifact, _, err := newSummaryArtifact(read, positions, SummaryStyleBrief,
				SummaryOriginGenerated)
			if err != nil {
				t.Fatalf("building the artifact: %v", err)
			}
			body := "## Handoff\n\n- the fixture key is api_key = \"" + secret + "\"\n"
			artifact.BodyMarkdown = body
			artifact.BodyBytes = len(body)
			artifact.BodySHA256 = fullSHA256(body)
			path := test.write(t, artifact)
			run := runSyntheticRedactionRoute(t, TargetCodex, read, func(options *ContinueOptions) {
				options.Redact = new(RedactionCategorySecrets)
				options.SummaryFile = &path
			})
			report := run.result.Conversion.Redaction
			if report == nil || report.Totals.SpansRedacted == 0 {
				t.Fatalf("the imported summary answered %+v", report)
			}
			bodySpans := 0
			for _, redactedSpan := range report.RedactedSpans {
				if redactedSpan.Kind == RedactionSpanSummaryBody {
					bodySpans++
				}
			}
			if bodySpans == 0 {
				t.Error("no summary-body span was audited")
			}
			if bytes.Contains(run.bytes, []byte(secret)) {
				t.Errorf("the installed artifact leaked the imported body:\n%s", run.bytes)
			}
			if count, narrowed := lossRowCount(run.result.Conversion.Losses,
				redactionLossSummary); !narrowed || count != 1 {
				t.Errorf("summary-body loss = %d narrowed=%v", count, narrowed)
			}
			if test.envelope && !bytes.Contains(run.bytes, []byte("[/ccc:summary]")) {
				t.Error("the imported envelope was not re-emitted")
			}
		})
	}
}

func TestRedactionJSONNumbersAndScalarResultsAreScanned(t *testing.T) {
	const card = "4111111111111111"
	conversation := Conversation{
		Source: SourceIdentity{Provider: claudeCodeProvider, SessionID: "scalar-card-result",
			Cwd: "/home/user/code/redaction"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "assistant", DialogueProjected: true, Dialogue: "reading the card",
				ToolCalls: []ToolCall{{ToolUseID: "call_card", Name: "Read",
					InputJSON: `{"file_path":"/tmp/card.txt"}`}}},
			{Ordinal: 1, Role: "user", ToolResults: []ToolResult{{
				ToolUseID: "call_card", Status: "completed",
				ContentRaw: card, ContentDecoded: true, ContentSize: len(card),
			}}},
		},
	}
	run := runSyntheticRedactionRoute(t, TargetCodex, conversation, func(options *ContinueOptions) {
		options.Redact = new(RedactionCategoryPII)
	})
	report := run.result.Conversion.Redaction
	if report == nil || report.Totals.SpansRedacted != 1 {
		t.Fatalf("the scalar tool result reported %+v, want one span", report)
	}
	if report.RedactedSpans[0].Kind != RedactionSpanToolResult ||
		report.RedactedSpans[0].RuleID != "pii:payment_card" {
		t.Errorf("span = %+v, want a pii:payment_card tool_result span", report.RedactedSpans[0])
	}
	if bytes.Contains(run.bytes, []byte(card)) {
		t.Errorf("the installed artifact leaked the lone card number:\n%s", run.bytes)
	}
	if !bytes.Contains(run.bytes, []byte("[ccc:redacted category=pii")) {
		t.Error("the installed artifact carries no pii redaction marker")
	}

	matcher := mustRedactionMatcher(t, testRedactionOptions(RedactionCategoryPII))
	cases := []struct {
		name string
		raw  string
	}{
		{"object-number", `{"card":` + card + `,"count":2}`},
		{"array-number", `[` + card + `,2]`},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			next, facts, err := redactJSONText(test.raw, matcher)
			if err != nil {
				t.Fatalf("redacting %s: %v", test.raw, err)
			}
			if len(facts) != 1 || facts[0].ruleID != "pii:payment_card" {
				t.Fatalf("facts = %+v over %q, want one pii:payment_card span", facts, next)
			}
			if !json.Valid([]byte(next)) {
				t.Fatalf("the redacted payload is not valid JSON: %s", next)
			}
			if strings.Contains(next, card) {
				t.Errorf("the redacted payload leaked the card number: %s", next)
			}
			if !strings.Contains(next, "[ccc:redacted category=pii") {
				t.Errorf("the redacted payload carries no pii marker: %s", next)
			}
			if !strings.Contains(next, "2") {
				t.Errorf("redaction moved the untouched number: %s", next)
			}
		})
	}
}

func TestRedactionJSONTopLevelStringEscapesAreDecodedAndRedacted(t *testing.T) {
	matcher := mustRedactionMatcher(t, testRedactionOptions(RedactionCategorySecrets))
	secret := "s" + "k-" + strings.Repeat("A", 24)
	raw := `"\u0073\u006b-` + strings.Repeat("A", 24) + `"`
	next, facts, err := redactJSONText(raw, matcher)
	if err != nil {
		t.Fatalf("redacting %s: %v", raw, err)
	}
	if len(facts) != 1 || facts[0].ruleID != "secrets:api_key" {
		t.Fatalf("facts = %+v over %q, want one secrets:api_key span", facts, next)
	}
	if !json.Valid([]byte(next)) {
		t.Fatalf("the redacted JSON string is not valid JSON: %s", next)
	}
	var decoded string
	if err := json.Unmarshal([]byte(next), &decoded); err != nil {
		t.Fatalf("unmarshaling redacted JSON string %s: %v", next, err)
	}
	if strings.Contains(next, secret) || strings.Contains(next, `\u0073`) ||
		strings.Contains(decoded, secret) || strings.Contains(decoded, strings.Repeat("A", 24)) {
		t.Errorf("the redacted JSON string leaked the secret: raw=%s decoded=%q", next, decoded)
	}
	if !redactionCanonicalMarker(decoded) {
		t.Errorf("decoded JSON string = %q, want a canonical redaction marker", decoded)
	}
	if unchanged := `"\u0068ello"`; func() bool {
		got, noFacts, noErr := redactJSONText(unchanged, matcher)
		return noErr != nil || got != unchanged || len(noFacts) != 0
	}() {
		t.Error("a benign top-level JSON string without matches did not stay byte-identical")
	}
}

func TestRedactionJSONDuplicateKeysAreNeverShadowed(t *testing.T) {
	matcher := mustRedactionMatcher(t, testRedactionOptions(RedactionCategorySecrets))
	secretAPIKey := "s" + "k-proj-" + "REAL_SECRET_1234567890"
	nestedSecret := "REAL_SECRET_XYZ123"
	assignedSecret := "abcdefgh" + "123456789"
	cases := []struct {
		name   string
		raw    string
		secret string
		kept   string
		key    string
		nested bool
		ruleID string
	}{
		{"top-level-duplicate",
			`{"api_key":"` + secretAPIKey + `","api_key":"placeholder"}`,
			secretAPIKey, "placeholder", "api_key", false, "secrets:api_key"},
		{"nested-duplicate",
			`{"outer":{"token":"` + nestedSecret + `","token":"changeme"}}`,
			nestedSecret, "changeme", "token", true, "secrets:assignment"},
		{"top-level-assignment-duplicate",
			`{"api_key":"` + assignedSecret + `","api_key":"placeholder"}`,
			assignedSecret, "placeholder", "api_key", false, "secrets:assignment"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			next, facts, err := redactJSONText(test.raw, matcher)
			if err != nil {
				t.Fatalf("redacting %s: %v", test.raw, err)
			}
			if len(facts) != 1 || facts[0].ruleID != test.ruleID {
				t.Fatalf("facts = %+v over %q, want one %s span", facts, next, test.ruleID)
			}
			if !json.Valid([]byte(next)) {
				t.Fatalf("the redacted payload is not valid JSON: %s", next)
			}
			if strings.Contains(next, test.secret) {
				t.Errorf("the shadowed secret survived: %s", next)
			}
			if !strings.Contains(next, "[ccc:redacted category=secrets") {
				t.Errorf("the redacted payload carries no marker: %s", next)
			}
			if !strings.Contains(next, test.kept) {
				t.Errorf("the later benign member was lost: %s", next)
			}
			decoded, err := decodeOrderedJSON(next)
			if err != nil {
				t.Fatalf("decoding ordered output %s: %v", next, err)
			}
			obj, ok := decoded.(redactionJSONObject)
			if !ok {
				t.Fatalf("decoded output = %T, want redactionJSONObject", decoded)
			}
			if test.nested {
				if len(obj.members) != 1 || obj.members[0].key != "outer" {
					t.Fatalf("outer members = %+v, want one outer key", obj.members)
				}
				obj, ok = obj.members[0].value.(redactionJSONObject)
				if !ok {
					t.Fatalf("outer value = %T, want redactionJSONObject", obj.members[0].value)
				}
			}
			if len(obj.members) != 2 {
				t.Fatalf("member count = %d, want 2: %+v", len(obj.members), obj.members)
			}
			if obj.members[0].key != test.key || obj.members[1].key != test.key {
				t.Fatalf("member keys = [%q, %q], want [%q, %q]",
					obj.members[0].key, obj.members[1].key, test.key, test.key)
			}
			firstValue, _ := obj.members[0].value.(string)
			secondValue, _ := obj.members[1].value.(string)
			if !redactionCanonicalMarker(firstValue) || secondValue != test.kept {
				t.Errorf("member values = [%q, %q], want [canonical marker, %q]",
					firstValue, secondValue, test.kept)
			}
		})
	}

	t.Run("mixed-result-blocks-duplicate-text-and-result", func(t *testing.T) {
		const image = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
		raw := `[{"type":"text","text":"` + secretAPIKey + `","text":"benign text",` +
			`"result":"{\"api_key\":\"` + assignedSecret + `\"}","result":"benign result"},` +
			`{"type":"image","source":{"media_type":"image/png","data":"` + image + `"}}]`
		next, facts, err := redactResultBlocks(raw, matcher)
		if err != nil {
			t.Fatalf("redacting mixed blocks: %v", err)
		}
		if len(facts) != 2 {
			t.Fatalf("facts = %+v over %q, want two spans", facts, next)
		}
		if !json.Valid([]byte(next)) {
			t.Fatalf("redacted blocks are not valid JSON: %s", next)
		}
		for _, absent := range []string{secretAPIKey, assignedSecret} {
			if strings.Contains(next, absent) {
				t.Errorf("shadowed block secret %q survived: %s", absent, next)
			}
		}
		if !strings.Contains(next, image) {
			t.Errorf("image block lost its bytes: %s", next)
		}
		decoded, err := decodeOrderedJSON(next)
		if err != nil {
			t.Fatalf("decoding ordered blocks: %v", err)
		}
		blocks, ok := decoded.([]any)
		if !ok || len(blocks) != 2 {
			t.Fatalf("blocks = %+v, want 2 blocks", decoded)
		}
		firstBlock, ok := blocks[0].(redactionJSONObject)
		if !ok || len(firstBlock.members) != 5 {
			t.Fatalf("first block members = %+v, want 5 ordered members", blocks[0])
		}
		wantKeys := []string{"type", "text", "text", "result", "result"}
		for i, wantKey := range wantKeys {
			if firstBlock.members[i].key != wantKey {
				t.Fatalf("member[%d].key = %q, want %q", i, firstBlock.members[i].key, wantKey)
			}
		}
		if v, _ := firstBlock.members[1].value.(string); !redactionCanonicalMarker(v) {
			t.Errorf("first text member = %q, want canonical marker", v)
		}
		if v, _ := firstBlock.members[2].value.(string); v != "benign text" {
			t.Errorf("second text member = %q, want %q", v, "benign text")
		}
		if v, _ := firstBlock.members[3].value.(string); !strings.Contains(v, "[ccc:redacted category=secrets") ||
			strings.Contains(v, assignedSecret) {
			t.Errorf("first result member = %q, want redacted JSON object", v)
		}
		if v, _ := firstBlock.members[4].value.(string); v != "benign result" {
			t.Errorf("second result member = %q, want %q", v, "benign result")
		}
	})

	rawInput := `{"api_key":"` + secretAPIKey + `","api_key":"placeholder"}`
	conversation := Conversation{
		Source: SourceIdentity{Provider: claudeCodeProvider, SessionID: "dup-key-tool-input",
			Cwd: "/home/user/code/redaction"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "assistant", DialogueProjected: true, Dialogue: "calling with duplicate keys",
				ToolCalls: []ToolCall{{ToolUseID: "call_dup", Name: "Bash", InputJSON: rawInput}}},
			{Ordinal: 1, Role: "user", ToolResults: []ToolResult{{
				ToolUseID: "call_dup", Status: "completed",
				ContentRaw: "ok", ContentDecoded: true, ContentSize: 2,
			}}},
		},
	}
	run := runSyntheticRedactionRoute(t, TargetCodex, conversation, func(options *ContinueOptions) {
		options.Redact = new(RedactionCategorySecrets)
	})
	report := run.result.Conversion.Redaction
	if report == nil || report.Totals.SpansRedacted != 1 {
		t.Fatalf("the duplicate-key tool input reported %+v, want one span", report)
	}
	if bytes.Contains(run.bytes, []byte(secretAPIKey)) {
		t.Errorf("the installed artifact leaked the shadowed tool input secret:\n%s", run.bytes)
	}
}
