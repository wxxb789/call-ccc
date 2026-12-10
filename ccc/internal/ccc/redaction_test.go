package ccc

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

func testRedactionOptions(categories string, patterns ...string) ContinueOptions {
	options := ContinueOptions{Target: TargetCodex}
	if categories != "" {
		options.Redact = new(categories)
	}
	if len(patterns) > 0 {
		options.RedactPatterns = patterns
	}
	return options
}

func mustRedactionMatcher(t *testing.T, options ContinueOptions) *redactionMatcher {
	t.Helper()
	settings, err := newRedactionSettings(options)
	if err != nil {
		t.Fatalf("building the redaction settings: %v", err)
	}
	return newRedactionMatcher(settings)
}

var redactionMarkerShape = regexp.MustCompile(`\[ccc:redacted category=(secrets|pii|custom) sha256=([0-9a-f]{8})\]`)

func TestRedactionBuiltinRulesReplaceHighSignalSpansWithoutFalsePositives(t *testing.T) {
	githubToken := "gh" + "p_" + strings.Repeat("a", 40)
	apiKey := "s" + "k-" + strings.Repeat("b", 24)
	awsKey := "AK" + "IA" + strings.Repeat("C", 16)
	pem := "-----BEGIN RSA " + "PRIVATE KEY-----\nMIIEfixture\n-----END RSA PRIVATE KEY-----"
	cases := []struct {
		name     string
		options  ContinueOptions
		text     string
		redacted bool
		rule     string
	}{
		{"github", testRedactionOptions(RedactionCategorySecrets), "token " + githubToken + " end", true, "secrets:github_token"},
		{"github-pat", testRedactionOptions(RedactionCategorySecrets), "github_pat_" + strings.Repeat("d", 30), true, "secrets:github_pat"},
		{"api-key", testRedactionOptions(RedactionCategorySecrets), "key " + apiKey + " end", true, "secrets:api_key"},
		{"stripe", testRedactionOptions(RedactionCategorySecrets), "s" + "k_live_" + strings.Repeat("e", 20), true, "secrets:stripe_key"},
		{"aws", testRedactionOptions(RedactionCategorySecrets), "id " + awsKey + " end", true, "secrets:aws_access_key"},
		{"slack", testRedactionOptions(RedactionCategorySecrets), "xoxb-" + strings.Repeat("1", 12), true, "secrets:slack_token"},
		{"google", testRedactionOptions(RedactionCategorySecrets), "AI" + "za" + strings.Repeat("f", 35), true, "secrets:google_api_key"},
		{"bearer-header", testRedactionOptions(RedactionCategorySecrets),
			"Authorization: Bearer abcdefgh12345678", true, "secrets:bearer_token"},
		{"bearer-prefix-kept", testRedactionOptions(RedactionCategorySecrets),
			"Authorization: Bearer abcdefgh12345678 okay", true, "secrets:bearer_token"},
		{"basic", testRedactionOptions(RedactionCategorySecrets),
			"Authorization: Basic " + strings.Repeat("Q", 20), true, "secrets:basic_auth"},
		{"jwt", testRedactionOptions(RedactionCategorySecrets),
			"eyJhbGciOiJ" + ".eyJzdWIiOiJ" + ".c2lnbmF0dXJl", true, "secrets:jwt"},
		{"url-userinfo", testRedactionOptions(RedactionCategorySecrets),
			"https://svc:hunter2hunter2@example.invalid/v1", true, "secrets:url_userinfo"},
		{"assignment", testRedactionOptions(RedactionCategorySecrets),
			`api_key = "abcabcabcabcabcabc"`, true, "secrets:assignment"},
		{"pem", testRedactionOptions(RedactionCategorySecrets), "before\n" + pem + "\nafter", true, "secrets:pem_private_key"},
		{"email", testRedactionOptions(RedactionCategoryPII), "mail redaction.fixture@example.invalid now", true, "pii:email"},
		{"ssn", testRedactionOptions(RedactionCategoryPII), "ssn 123-45-6789 now", true, "pii:ssn"},
		{"phone", testRedactionOptions(RedactionCategoryPII), "call 202-555-0147 now", true, "pii:phone"},
		{"phone-intl", testRedactionOptions(RedactionCategoryPII), "call +44 20 7946 0958 now", true, "pii:phone_intl"},
		{"card", testRedactionOptions(RedactionCategoryPII), "card 4111 1111 1111 1111 now", true, "pii:payment_card"},

		{"uuid-sha", testRedactionOptions(RedactionCategorySecrets + "," + RedactionCategoryPII),
			"9f2c1d47-9c3a-4f8f-9a4a-7b1e5c2d6f10", false, ""},
		{"timestamp", testRedactionOptions(RedactionCategorySecrets + "," + RedactionCategoryPII),
			"2026-12-10T09:15:00Z", false, ""},
		{"localhost-port", testRedactionOptions(RedactionCategorySecrets + "," + RedactionCategoryPII),
			"http://localhost:8080/health", false, ""},
		{"non-luhn-card", testRedactionOptions(RedactionCategoryPII), "card 4111 1111 1111 1112", false, ""},
		{"bare-sixteen-digits", testRedactionOptions(RedactionCategoryPII), "id 1234567890123456", false, ""},
		{"short-assignment", testRedactionOptions(RedactionCategorySecrets), `api_key = "short"`, false, ""},
		{"placeholder-assignment", testRedactionOptions(RedactionCategorySecrets), `api_key = "<redacted>"`, false, ""},
		{"placeholder-password", testRedactionOptions(RedactionCategorySecrets), `password = "password"`, false, ""},
		{"basic-prose", testRedactionOptions(RedactionCategorySecrets), "Basic authentication guide", false, ""},
		{"address-without-tld", testRedactionOptions(RedactionCategoryPII), "octocat@github", false, ""},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			matcher := mustRedactionMatcher(t, test.options)
			next, facts := matcher.redactText(test.text)
			if !test.redacted {
				if next != test.text || len(facts) != 0 {
					t.Fatalf("%q was redacted to %q (%d fact(s)), want no match", test.text, next, len(facts))
				}
				return
			}
			if len(facts) == 0 {
				t.Fatalf("%q answered no redaction", test.text)
			}
			if facts[0].ruleID != test.rule {
				t.Errorf("rule = %q, want %q", facts[0].ruleID, test.rule)
			}
			if strings.Contains(next, test.text) {
				t.Errorf("the redacted text still holds the source's bytes: %q", next)
			}
			for _, fact := range facts {
				if !redactionMarkerShape.MatchString(fact.marker) {
					t.Errorf("marker %q does not have the contract's shape", fact.marker)
				}
			}
		})
	}
}

// TestRedactionPlaceholderExemptionIsWholeValueOnly pins the exemption's boundary: `$`, `{`, `}`, `<`
// and `>` are password characters, so only a value that is itself one stand-in is left alone.
func TestRedactionPlaceholderExemptionIsWholeValueOnly(t *testing.T) {
	for _, value := range []string{"$API_KEY", "${API_KEY}", "${API_KEY:-fallback}", "{{API_KEY}}",
		"<YOUR_TOKEN>", "<redacted>", "your_api_key_here", "changeme", "placeholder", "xxx"} {
		if !redactionPlaceholderName(value) {
			t.Errorf("%q is a whole stand-in, want the exemption", value)
		}
	}
	for _, value := range []string{"v3ry$ecret123", "a{b}c<d>123456", "abc$defgh", "pa{ss}word123",
		"<not-a-placeholder", "s3cret1234"} {
		if redactionPlaceholderName(value) {
			t.Errorf("%q holds a stand-in's punctuation but is not one", value)
		}
	}
	matcher := mustRedactionMatcher(t, testRedactionOptions(RedactionCategorySecrets))
	for _, text := range []string{`password="v3ry$ecret123"`, `api_key="a{b}c<d>123456"`} {
		next, facts := matcher.redactText(text)
		if len(facts) != 1 || facts[0].ruleID != "secrets:assignment" {
			t.Errorf("%q answered %+v, want the labeled value's own span", text, facts)
		}
		for _, absent := range []string{"v3ry$ecret123", "a{b}c<d>123456"} {
			if strings.Contains(next, absent) {
				t.Errorf("the labeled value survived: %q", next)
			}
		}
	}
	for _, text := range []string{`password="$API_KEY"`, `password="${API_KEY}"`,
		`password="{{API_KEY}}"`, `password="<YOUR_TOKEN>"`, `api_key = "<redacted>"`} {
		if next, facts := matcher.redactText(text); len(facts) != 0 || next != text {
			t.Errorf("%q is a stand-in, want it left whole: %q (%d fact(s))", text, next, len(facts))
		}
	}
	for _, raw := range []string{`{"password":"v3ry$ecret123"}`, `{"api_key":"a{b}c<d>123456"}`} {
		next, facts, err := redactJSONText(raw, matcher)
		if err != nil {
			t.Fatalf("redacting %s: %v", raw, err)
		}
		if len(facts) != 1 || facts[0].ruleID != "secrets:assignment" || !json.Valid([]byte(next)) {
			t.Errorf("%s answered %+v over %q, want one assignment span in valid JSON", raw, facts, next)
		}
		for _, absent := range []string{"v3ry$ecret123", "a{b}c<d>123456"} {
			if strings.Contains(next, absent) {
				t.Errorf("the JSON value survived: %q", next)
			}
		}
	}
	for _, raw := range []string{`{"api_key":"<YOUR_TOKEN>"}`, `{"password":"${API_KEY}"}`,
		`{"token":"{{API_KEY}}"}`} {
		if next, facts, err := redactJSONText(raw, matcher); err != nil || next != raw || len(facts) != 0 {
			t.Errorf("%s is a stand-in, want it left whole: %q (%d fact(s), %v)", raw, next, len(facts), err)
		}
	}
}

func TestRedactionMarkersKeepThePrefixAndHashTheMatchedBytes(t *testing.T) {
	matcher := mustRedactionMatcher(t, testRedactionOptions(RedactionCategorySecrets))
	text := "Authorization: Bearer abcdefgh12345678 done"
	next, facts := matcher.redactText(text)
	if !strings.HasPrefix(next, "Authorization: Bearer [ccc:redacted ") {
		t.Errorf("redaction moved the header's legible prefix: %q", next)
	}
	if strings.Contains(next, "abcdefgh12345678") {
		t.Error("the bearer credential survived")
	}
	sum := sha256.Sum256([]byte("abcdefgh12345678"))
	if want := hex.EncodeToString(sum[:])[:8]; facts[0].sha256[:8] != want ||
		!strings.Contains(facts[0].marker, "sha256="+want+"]") {
		t.Errorf("fact = %+v, want the matched bytes' digest %s", facts[0], want)
	}
	if facts[0].originalBytes != len("abcdefgh12345678") {
		t.Errorf("original_bytes = %d", facts[0].originalBytes)
	}
}

func TestRedactionResolutionIsLeftmostLongestAndNeverDoubleRedacts(t *testing.T) {
	matcher := mustRedactionMatcher(t, testRedactionOptions("", "a{3}", "a{5}"))
	next, facts := matcher.redactText("xaaaaay")
	if len(facts) != 1 || facts[0].ruleID != "custom:2" {
		t.Fatalf("facts = %+v, want the longer overlapping custom rule", facts)
	}
	if want := "[ccc:redacted category=custom sha256=" + redactionShortDigest("aaaaa") + "]"; next != "x"+want+"y" {
		t.Errorf("next = %q, want the marker of the five-byte span", next)
	}
	existing := "[ccc:redacted category=pii sha256=deadbeef] redaction.fixture@example.invalid"
	mixed := mustRedactionMatcher(t, testRedactionOptions(RedactionCategoryPII))
	mixedNext, mixedFacts := mixed.redactText(existing)
	if len(mixedFacts) != 1 || !strings.HasPrefix(mixedNext, "[ccc:redacted category=pii sha256=deadbeef] ") {
		t.Errorf("next = %q, facts = %+v, want the existing marker untouched and one email redacted",
			mixedNext, mixedFacts)
	}
	if strings.Contains(mixedNext, "redaction.fixture@example.invalid") {
		t.Error("the email in the surrounding prose survived")
	}
}

func redactionShortDigest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])[:8]
}

func TestRedactionRedactsTheBytesAMatchHoldsOutsideAnExistingMarker(t *testing.T) {
	matcher := mustRedactionMatcher(t, testRedactionOptions(RedactionCategorySecrets))
	existing := "[ccc:redacted category=pii sha256=deadbeef]"
	begin := "-----BEGIN RSA " + "PRIVATE KEY-----"
	end := "-----END RSA " + "PRIVATE KEY-----"
	text := begin + "\nfirst key line\n" + existing + "\nsecond key line\n" + end
	next, facts := matcher.redactText(text)
	if len(facts) != 2 {
		t.Fatalf("facts = %+v, want the two unmarked pieces of the one block", facts)
	}
	for _, fact := range facts {
		if fact.ruleID != "secrets:pem_private_key" {
			t.Errorf("rule = %q, want the block's own rule on both pieces", fact.ruleID)
		}
	}
	if !strings.Contains(next, existing) {
		t.Errorf("an emitted marker was rewritten: %q", next)
	}
	if strings.Contains(next, "first key line") || strings.Contains(next, "second key line") {
		t.Errorf("the block's own bytes survived beside the marker: %q", next)
	}
	if !strings.HasPrefix(next, "[ccc:redacted category=secrets sha256=") {
		t.Errorf("the block's opening bytes were not replaced: %q", next)
	}
}

// TestRedactionPiecesPastOneMarkerStartAtTheCursor pins the second clip: one match spanning two markers
// leaves each marker byte-identical, so its digest names the unmarked bytes it replaced and no other.
func TestRedactionPiecesPastOneMarkerStartAtTheCursor(t *testing.T) {
	matcher := mustRedactionMatcher(t, testRedactionOptions("", `(?s)alpha.*omega`))
	first := "[ccc:redacted category=secrets sha256=" + redactionShortDigest("one") + "]"
	second := "[ccc:redacted category=pii sha256=" + redactionShortDigest("two") + "]"
	text := "alpha" + first + "-middle-" + second + "omega"
	next, facts := matcher.redactText(text)
	if len(facts) != 3 {
		t.Fatalf("facts = %+v over %q, want one piece per unmarked segment", facts, next)
	}
	custom := func(value string) string {
		return "[ccc:redacted category=custom sha256=" + redactionShortDigest(value) + "]"
	}
	if want := custom("alpha") + first + custom("-middle-") + second + custom("omega"); next != want {
		t.Errorf("next = %q, want %q", next, want)
	}
}

func TestRedactionIsDeterministicAcrossMatchersAndRuns(t *testing.T) {
	options := testRedactionOptions(RedactionCategorySecrets+","+RedactionCategoryPII, "CCC-CUSTOM-[0-9a-f]{6}")
	first := mustRedactionMatcher(t, options)
	second := mustRedactionMatcher(t, options)
	text := "mail redaction.fixture@example.invalid, key api_key = \"abcabcabcabcabcabc\", tag CCC-CUSTOM-7f3a9c"
	firstText, firstFacts := first.redactText(text)
	secondText, secondFacts := second.redactText(text)
	if firstText != secondText {
		t.Fatalf("two matchers answered different text:\n%s\n%s", firstText, secondText)
	}
	firstJSON, _ := json.Marshal(firstFacts)
	secondJSON, _ := json.Marshal(secondFacts)
	if string(firstJSON) != string(secondJSON) {
		t.Errorf("two matchers answered different facts:\n%s\n%s", firstJSON, secondJSON)
	}
	again, againFacts := first.redactText(text)
	if again != firstText || len(againFacts) != len(firstFacts) {
		t.Error("a repeated run over one matcher answered a different result")
	}
}

func TestRedactionJSONToolPayloadsStayValidAndCatchEscapedSecrets(t *testing.T) {
	matcher := mustRedactionMatcher(t, testRedactionOptions(RedactionCategorySecrets+","+RedactionCategoryPII,
		"CCC-CUSTOM-[0-9a-f]{6}"))
	raw := `{"endpoint":"https:\/\/svc:hunter2hunter2@example.invalid\/v1",` +
		`"note":"api\u005fkey = \"abcabcabcabcabcabc\"",` +
		`"nested":["redaction.fixture@example.invalid","CCC-CUSTOM-7f3a9c"],"credentials":{"api_key":"abcabcabcabcabcabc"},"count":2}`
	next, facts, err := redactJSONText(raw, matcher)
	if err != nil {
		t.Fatalf("redacting the payload: %v", err)
	}
	if len(facts) == 0 {
		t.Fatal("the escaped payload answered no redaction")
	}
	if !json.Valid([]byte(next)) {
		t.Fatalf("the redacted payload is not valid JSON: %s", next)
	}
	for _, needle := range []string{"hunter2hunter2", "abcabcabcabcabcabc", "redaction.fixture", "CCC-CUSTOM-7f3a9c"} {
		if strings.Contains(next, needle) {
			t.Errorf("the redacted payload still holds %q: %s", needle, next)
		}
	}
	var decoded struct {
		Endpoint    string            `json:"endpoint"`
		Note        string            `json:"note"`
		Nested      []string          `json:"nested"`
		Credentials map[string]string `json:"credentials"`
		Count       int               `json:"count"`
	}
	if err := json.Unmarshal([]byte(next), &decoded); err != nil {
		t.Fatalf("decoding the redacted payload: %v", err)
	}
	if decoded.Count != 2 {
		t.Errorf("redaction moved a number: %d", decoded.Count)
	}
	for _, value := range append([]string{decoded.Endpoint, decoded.Note, decoded.Credentials["api_key"]}, decoded.Nested...) {
		if !strings.Contains(value, "[ccc:redacted ") {
			t.Errorf("decoded value %q holds no marker", value)
		}
	}
	if !strings.Contains(decoded.Endpoint, "https://") {
		t.Errorf("redaction obscured the URL's own scheme: %q", decoded.Endpoint)
	}
}

func TestRedactionJSONLeavesAPayloadWithoutMatchesByteIdentical(t *testing.T) {
	matcher := mustRedactionMatcher(t, testRedactionOptions(RedactionCategorySecrets))
	raw := `{"file_path":"/home/user/code/redaction/.env","limit":400}`
	next, facts, err := redactJSONText(raw, matcher)
	if err != nil {
		t.Fatalf("redacting the payload: %v", err)
	}
	if next != raw || len(facts) != 0 {
		t.Errorf("a payload without matches changed: %q -> %q", raw, next)
	}
	short := `{"password":"hunter2"}`
	if next, facts, err := redactJSONText(short, matcher); err != nil || next != short || len(facts) != 0 {
		t.Errorf("a short assignment value was redacted: %q (%d fact(s))", next, len(facts))
	}
}

func TestRedactionCustomPatternsAreStandaloneAndAuditedByIndex(t *testing.T) {
	options := ContinueOptions{Target: TargetCodex,
		RedactPatterns: []string{`ONE-[0-9]{2}`, `TWO-[a-z]{3}`}}
	settings, err := newRedactionSettings(options)
	if err != nil {
		t.Fatalf("building the settings: %v", err)
	}
	if len(settings.categories) != 0 || len(settings.patterns) != 2 {
		t.Fatalf("settings = %+v, want two standalone custom patterns", settings)
	}
	matcher := newRedactionMatcher(settings)
	next, facts := matcher.redactText("ONE-42 TWO-abc ONE-99")
	if len(facts) != 3 {
		t.Fatalf("facts = %+v, want three custom matches", facts)
	}
	want := []string{"custom:1", "custom:2", "custom:1"}
	for index, fact := range facts {
		if fact.ruleID != want[index] || fact.category != RedactionCategoryCustom {
			t.Errorf("fact %d = %+v, want rule %s", index, fact, want[index])
		}
	}
	if strings.Contains(next, "ONE-42") || strings.Contains(next, "TWO-abc") {
		t.Errorf("a custom match survived: %q", next)
	}
	conversation := redactionTestConversation()
	run := mustRedactionRun(t, conversation, options)
	run.finalize(nil, false)
	if run.report.CustomPatternCount != 2 ||
		len(run.report.CustomPatternSHA256) != 2 ||
		len(run.report.Categories) != 1 || run.report.Categories[0] != RedactionCategoryCustom {
		t.Errorf("report = %+v, want two custom digests and the custom category", run.report)
	}
}

func TestRedactionMultiByteContextSurvivesWithoutSplittingARune(t *testing.T) {
	matcher := mustRedactionMatcher(t, testRedactionOptions(RedactionCategoryPII))
	text := "前🚀redaction.fixture@example.invalid🚀後"
	next, facts := matcher.redactText(text)
	if len(facts) != 1 {
		t.Fatalf("facts = %+v", facts)
	}
	if !utf8.ValidString(next) {
		t.Fatalf("the redacted text is not valid UTF-8: %q", next)
	}
	if !strings.HasPrefix(next, "前🚀[ccc:redacted ") || !strings.HasSuffix(next, "]🚀後") {
		t.Errorf("the multi-byte context moved: %q", next)
	}
}

func redactionTestConversation() Conversation {
	return Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, SessionID: "redaction-fixture"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "user", DialogueProjected: true,
				Dialogue: "Check the redaction fixture: password = \"abcabcabcabcabcabc\" and the contact " +
					"redaction.fixture@example.invalid; 重试预算 🚀 stays beside them."},
			{Ordinal: 1, Role: "assistant", DialogueProjected: true,
				Dialogue: "The fixture also records card 4111 1111 1111 1111 and phone +1 202 555 0147."},
			{Ordinal: 2, Role: "assistant", DialogueProjected: true,
				ToolCalls: []ToolCall{{
					ToolUseID: "call_1", Name: "Read",
					InputJSON: `{"endpoint":"https://svc:hunter2hunter2@example.invalid/v1",` +
						`"marker":"CCC-CUSTOM-7f3a9c"}`,
				}}},
			{Ordinal: 3, Role: "user", ToolResults: []ToolResult{{
				ToolUseID: "call_1", Status: "completed", ContentDecoded: true,
				ContentRaw:  `{"contact":"redaction.fixture@example.invalid","marker":"CCC-CUSTOM-7f3a9c"}`,
				ContentSize: len(`{"contact":"redaction.fixture@example.invalid","marker":"CCC-CUSTOM-7f3a9c"}`),
			}}},
			{Ordinal: 4, Role: "assistant", DialogueProjected: true, Dialogue: "cleanup is complete"},
		},
	}
}

func mustRedactionRun(t *testing.T, conversation Conversation, options ContinueOptions) *redactionRun {
	t.Helper()
	run, err := runRedaction(conversation, nil, options)
	if err != nil {
		t.Fatalf("redacting: %v", err)
	}
	if run == nil {
		t.Fatal("the run answered no redaction outcome")
	}
	return run
}

func reportJSON(t *testing.T, report RedactionReport) string {
	t.Helper()
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("encoding the redaction report: %v", err)
	}
	return string(encoded)
}

func TestRedactionReportReconcilesSpansTotalsAndDispositions(t *testing.T) {
	conversation := redactionTestConversation()
	options := testRedactionOptions(RedactionCategorySecrets+","+RedactionCategoryPII,
		"CCC-CUSTOM-[0-9a-f]{6}")
	run := mustRedactionRun(t, conversation, options)
	run.finalize(nil, false)
	report := run.report
	if report.Totals.SpansRedacted != len(report.RedactedSpans) || len(report.RedactedSpans) == 0 {
		t.Fatalf("spans total = %d, rows = %d", report.Totals.SpansRedacted, len(report.RedactedSpans))
	}
	var original, replacement int
	for _, span := range report.RedactedSpans {
		original += span.OriginalBytes
		replacement += span.ReplacementBytes
		if span.OriginalBytes <= 0 || span.ReplacementBytes != len(span.Marker) {
			t.Errorf("span %+v does not reconcile", span)
		}
		if len(span.RedactedSHA256) != 64 || !strings.HasPrefix(span.Marker, "[ccc:redacted category=") {
			t.Errorf("span %+v holds no full digest or marker", span)
		}
	}
	if report.Totals.OriginalBytes != original || report.Totals.ReplacementBytes != replacement {
		t.Errorf("totals = %+v, spans = %d/%d", report.Totals, original, replacement)
	}
	inspected := len(conversation.Messages)
	if report.Totals.RecordsInspected != inspected ||
		report.Totals.RecordsRedacted+report.Totals.RecordsPreserved+report.Totals.RecordsUnchanged != inspected {
		t.Errorf("totals = %+v, want %d inspected and reconciled classes", report.Totals, inspected)
	}
	if len(run.outcome.dispositions) != inspected {
		t.Fatalf("disposition rows = %d, want %d", len(run.outcome.dispositions), inspected)
	}
	redactedRows := 0
	for _, row := range run.outcome.dispositions {
		switch row.Redaction {
		case RedactionDispositionRedacted:
			redactedRows++
		case RedactionDispositionUnchanged:
		default:
			t.Errorf("row %d = %q", row.Position, row.Redaction)
		}
	}
	if redactedRows != report.Totals.RecordsRedacted {
		t.Errorf("redacted rows = %d, total = %d", redactedRows, report.Totals.RecordsRedacted)
	}
	counts := map[string]int{}
	for _, span := range report.RedactedSpans {
		counts[span.Category]++
	}
	if len(report.CategoryCounts) != len(counts) {
		t.Errorf("category counts = %v, want %v", report.CategoryCounts, counts)
	}
	for category, count := range counts {
		if report.CategoryCounts[category] != count {
			t.Errorf("category %s = %d, want %d", category, report.CategoryCounts[category], count)
		}
	}
	if len(report.AffectedOrdinals) != 1 || report.AffectedOrdinals[0] != "0-3" {
		t.Errorf("affected ordinals = %v, want the canonical run 0-3", report.AffectedOrdinals)
	}
	if len(report.Categories) != 3 {
		t.Errorf("categories = %v, want two built-ins and custom", report.Categories)
	}
	encoded := reportJSON(t, report)
	for _, secret := range []string{"redaction.fixture", "abcabcabcabcabcabc", "hunter2hunter2",
		"4111 1111", "202 555 0147", "CCC-CUSTOM-7f3a9c", "CCC-CUSTOM-["} {
		if strings.Contains(encoded, secret) {
			t.Errorf("the redaction report leaks %q", secret)
		}
	}
}

func TestRedactionLossesCountTheBodiesTheRewriteReached(t *testing.T) {
	run := mustRedactionRun(t, redactionTestConversation(),
		testRedactionOptions(RedactionCategorySecrets+","+RedactionCategoryPII,
			"CCC-CUSTOM-[0-9a-f]{6}"))
	run.finalize(nil, false)
	want := map[string]int{
		redactionLossDialogue:   2,
		redactionLossResults:    1,
		redactionLossToolInputs: 1,
	}
	if len(run.losses) != len(want) {
		t.Fatalf("losses = %+v, want one narrowed row per kind", run.losses)
	}
	for _, loss := range run.losses {
		if loss.Disposition != DispositionNarrowed {
			t.Errorf("%s = %q", loss.Category, loss.Disposition)
		}
		if count, held := want[loss.Category]; !held || loss.Count != count {
			t.Errorf("%s = %d, want %d (a row counts the bodies a rewrite reached, not its spans)",
				loss.Category, loss.Count, count)
		}
	}
	if run.report.Totals.SpansRedacted != 8 {
		t.Errorf("spans = %d, want the eight matched spans behind the four bodies",
			run.report.Totals.SpansRedacted)
	}
}

func TestRedactionReportSerializesEmptyCollectionsAsArrays(t *testing.T) {
	empty := Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, SessionID: "empty"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
	}
	run := mustRedactionRun(t, empty, testRedactionOptions(RedactionCategorySecrets))
	run.finalize(nil, true)
	encoded := reportJSON(t, run.report)
	var document map[string]json.RawMessage
	if err := json.Unmarshal([]byte(encoded), &document); err != nil {
		t.Fatalf("decoding the report: %v", err)
	}
	for _, field := range []string{"custom_pattern_sha256", "eligible_regions",
		"redacted_spans", "affected_ordinals"} {
		if string(document[field]) != "[]" {
			t.Errorf("%s = %s, want []", field, document[field])
		}
	}
	if string(document["categories"]) != `["secrets"]` {
		t.Errorf("categories = %s, want the active categories as an array", document["categories"])
	}
	if string(document["category_counts"]) != "{}" {
		t.Errorf("category_counts = %s, want {}", document["category_counts"])
	}
	var preserved SelectionClass
	if err := json.Unmarshal(document["preserved_regions"], &preserved); err != nil {
		t.Fatalf("decoding preserved_regions: %v", err)
	}
	if preserved.Regions == nil || len(preserved.Regions) != 0 {
		t.Errorf("preserved_regions.regions = %v, want []", preserved.Regions)
	}
	if run.report.Totals.SpansRedacted != 0 || run.report.Detail == "" {
		t.Errorf("empty run totals = %+v, detail = %q", run.report.Totals, run.report.Detail)
	}
	if !strings.Contains(run.report.Detail, "ordinary identity lowering") {
		t.Errorf("identity detail = %q", run.report.Detail)
	}
	run.finalize(nil, false)
	if run.report.Detail == "" || strings.Contains(run.report.Detail, "identity lowering") {
		t.Errorf("a zero-match run with another transform claimed the identity lowering: %q",
			run.report.Detail)
	}
	if len(run.losses) != 0 {
		t.Errorf("a zero-span run reported %d loss row(s)", len(run.losses))
	}
}

func TestRedactionPreserveAndRegionClassesReconcile(t *testing.T) {
	conversation := redactionTestConversation()
	preserve := "0"
	run := mustRedactionRun(t, conversation,
		ContinueOptions{Target: TargetCodex,
			Redact:         new(RedactionCategorySecrets + "," + RedactionCategoryPII),
			RedactPreserve: &preserve})
	run.finalize(nil, false)
	if run.report.PreservedRegions.Count != 1 ||
		run.report.PreservedRegions.Regions[0] != "0" {
		t.Errorf("preserved = %+v", run.report.PreservedRegions)
	}
	if strings.Contains(run.outcome.conversation.Messages[0].Dialogue, "[ccc:redacted ") {
		t.Error("a preserved record was redacted")
	}
	for _, row := range run.outcome.dispositions {
		if row.Position == 0 && row.Redaction != RedactionDispositionPreserved {
			t.Errorf("preserved row = %q", row.Redaction)
		}
		if row.Position == 1 && row.Redaction != RedactionDispositionRedacted {
			t.Errorf("row 1 = %q", row.Redaction)
		}
	}
}

func TestRedactionRefusesAnUncharacterizedRead(t *testing.T) {
	conversation := redactionTestConversation()
	conversation.Fidelity.ReadFrom = archiveRead
	_, err := runRedaction(conversation, nil, testRedactionOptions(RedactionCategorySecrets))
	if !errors.Is(err, ErrRedactionSourceUnsupported) {
		t.Fatalf("error = %v, want ErrRedactionSourceUnsupported", err)
	}
	if IsRedactionRefusal(err) {
		t.Error("a read-dependent refusal was classified as a usage error")
	}
}
