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
				Dialogue:          "the live branch names redaction.fixture@example.invalid too"},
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
