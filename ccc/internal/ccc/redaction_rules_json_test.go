package ccc

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestRedactionRedactsMixedTextAndImageToolResult(t *testing.T) {
	content := `[{"type":"text","text":"the screenshot names redaction.fixture@example.invalid"},` +
		`{"type":"image","source":{"media_type":"image/png","data":"` + redactionSampleImage + `"}}]`
	conv := redactionSyntheticConv("mixed-blocks",
		Message{Ordinal: 0, Role: "assistant", DialogueProjected: true, Dialogue: "reading the screenshot",
			ToolCalls: []ToolCall{{ToolUseID: "call_1", Name: "Read", InputJSON: `{"file_path":"/tmp/shot.png"}`}}},
		Message{Ordinal: 1, Role: "user", ToolResults: []ToolResult{{
			ToolUseID: "call_1", Status: "completed", ContentRaw: content, ContentSize: len(content),
		}}},
	)
	run := mustRedactionRun(t, conv, testRedactionOptions(RedactionCategoryPII))
	run.finalize(nil, false)
	result := run.outcome.conversation.Messages[1].ToolResults[0]
	if result.PersistedOutputUnresolved || !json.Valid([]byte(result.ContentRaw)) ||
		strings.Contains(result.ContentRaw, "redaction.fixture@example.invalid") ||
		!strings.Contains(result.ContentRaw, redactionSampleImage) {
		t.Fatalf("unexpected redacted result: %+v", result)
	}
	if text, blocks := resultText(result); strings.Contains(text, "redaction.fixture") || blocks != 1 {
		t.Errorf("decoded text=%q blocks=%d", text, blocks)
	}
	if len(run.report.RedactedSpans) != 1 || run.report.RedactedSpans[0].Kind != RedactionSpanToolResult {
		t.Errorf("spans = %+v", run.report.RedactedSpans)
	}
}

func TestRedactionBlockTextKeysAreCaseInsensitiveAndWalkedAsJSON(t *testing.T) {
	const assigned = "abcdefgh12345678"
	content := `[{"type":"text","Text":"the address is redaction.fixture@example.invalid"},` +
		`{"type":"RESULT","result":"{\"api_key\":\"` + assigned + `\"}"},` +
		`{"type":"image","source":{"media_type":"image/png","data":"` + redactionSampleImage + `"}}]`
	conv := redactionSyntheticConv("case-block-keys",
		Message{Ordinal: 0, Role: "assistant", DialogueProjected: true, Dialogue: "reading the payload",
			ToolCalls: []ToolCall{{ToolUseID: "call_1", Name: "Read", InputJSON: `{"file_path":"/tmp/payload.claude.json"}`}}},
		Message{Ordinal: 1, Role: "user", ToolResults: []ToolResult{{
			ToolUseID: "call_1", Status: "completed", ContentRaw: content, ContentSize: len(content),
		}}},
	)
	run := mustRedactionRun(t, conv, testRedactionOptions(RedactionCategorySecrets+","+RedactionCategoryPII))
	run.finalize(nil, false)
	result := run.outcome.conversation.Messages[1].ToolResults[0]
	if !json.Valid([]byte(result.ContentRaw)) ||
		strings.Contains(result.ContentRaw, "redaction.fixture@example.invalid") ||
		strings.Contains(result.ContentRaw, assigned) ||
		!strings.Contains(result.ContentRaw, redactionSampleImage) ||
		!strings.Contains(result.ContentRaw, "[ccc:redacted category=pii") ||
		!strings.Contains(result.ContentRaw, "[ccc:redacted category=secrets") {
		t.Fatalf("unexpected payload: %s", result.ContentRaw)
	}
	if text, blocks := resultText(result); blocks != 1 || strings.Contains(text, "redaction.fixture") {
		t.Errorf("decoded text=%q blocks=%d", text, blocks)
	}
	if len(run.report.RedactedSpans) != 2 {
		t.Errorf("spans = %+v, want 2", run.report.RedactedSpans)
	}
}

func TestRedactionRefusesAForgeMarkerPrefix(t *testing.T) {
	matcher := mustRedactionMatcher(t, testRedactionOptions(RedactionCategorySecrets))
	secret := "s" + "k-proj-" + strings.Repeat("A", 24)
	next, facts := matcher.redactText("[ccc:redacted " + secret + "]")
	if len(facts) == 0 || facts[0].ruleID != "secrets:api_key" || strings.Contains(next, secret) {
		t.Fatalf("forged prefix result: next=%q facts=%+v", next, facts)
	}
	digest := redactionShortDigest("x")
	prefix := "[ccc:redacted category=secrets sha256=" + digest + "]"
	next, facts = matcher.redactText(prefix + " " + secret)
	if len(facts) != 1 || !strings.HasPrefix(next, prefix) || strings.Contains(next, secret) {
		t.Errorf("canonical+secret result: next=%q facts=%+v", next, facts)
	}
}

func TestRedactionAssignmentForgedMarkerValueIsRedactedWholly(t *testing.T) {
	matcher := mustRedactionMatcher(t, testRedactionOptions(RedactionCategorySecrets))
	for _, tc := range []struct {
		name       string
		text       string
		valueBytes int
		absent     []string
	}{
		{"unquoted-remainder", "api_key=[ccc:redacted fake]REAL_SECRET", 30, []string{"fake]REAL_SECRET", "REAL_SECRET"}},
		{"quoted-token-value", `token="[ccc:redacted nope"`, 18, []string{"nope"}},
		{"quoted-password-value", `password="[ccc:redacted fake]"`, 19, []string{"fake"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next, facts := matcher.redactText(tc.text)
			if len(facts) != 1 || facts[0].ruleID != "secrets:assignment" || facts[0].originalBytes != tc.valueBytes {
				t.Fatalf("%q -> %+v (want %d bytes)", tc.text, facts, tc.valueBytes)
			}
			for _, absent := range tc.absent {
				if strings.Contains(next, absent) {
					t.Errorf("still contains %q: %q", absent, next)
				}
			}
		})
	}
	kept := "[ccc:redacted category=secrets sha256=" + redactionShortDigest("kept") + "]"
	if next, facts := matcher.redactText("password=" + kept); len(facts) != 0 || next != "password="+kept {
		t.Errorf("canonical marker altered: %q %+v", next, facts)
	}
	suffixed := `my_token="abcabcabcabcabcabc"`
	if next, facts := matcher.redactText(suffixed); len(facts) != 0 || next != suffixed {
		t.Errorf("suffixed name matched: %q %+v", next, facts)
	}
}

func TestRedactionAssignmentKeepsTheTextsDelimiters(t *testing.T) {
	matcher := mustRedactionMatcher(t, testRedactionOptions(RedactionCategorySecrets))
	for _, tc := range []struct {
		name, text, value, prefix, suffix string
	}{
		{"braced-value", "{api_key=secret123}", "secret123", "{api_key=[ccc:redacted ", "}"},
		{"tagged-value", "<env api_key=secret123>", "secret123", "<env api_key=[ccc:redacted ", ">"},
		{"double-quoted-value", `api_key="a{b}c<d>123456"`, "a{b}c<d>123456", `api_key="[ccc:redacted `, `"`},
		{"single-quoted-value", `token='a{b}c<d>123456'`, "a{b}c<d>123456", `token='[ccc:redacted `, `'`},
		{"stand-in-with-a-tail", "api_key=${API_KEY}tail-secret", "${API_KEY}tail-secret", "api_key=[ccc:redacted ", "]"},
		{"forged-prefix-in-a-brace", "{api_key=[ccc:redacted fake]tail-secret}", "[ccc:redacted fake]tail-secret", "{api_key=[ccc:redacted ", "}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next, facts := matcher.redactText(tc.text)
			if len(facts) != 1 || facts[0].ruleID != "secrets:assignment" || facts[0].originalBytes != len(tc.value) ||
				!strings.HasPrefix(next, tc.prefix) || !strings.HasSuffix(next, tc.suffix) || strings.Contains(next, tc.value) {
				t.Errorf("%q -> %q (facts=%+v)", tc.text, next, facts)
			}
		})
	}
	for _, text := range []string{"{api_key=${API_KEY}}", "<env api_key=<YOUR_TOKEN>>"} {
		if next, facts := matcher.redactText(text); len(facts) != 0 || next != text {
			t.Errorf("stand-in %q modified: %q (%d)", text, next, len(facts))
		}
	}
}

func TestRedactionResolvesOverlapsAcrossACanonicalMarker(t *testing.T) {
	matcher := mustRedactionMatcher(t, testRedactionOptions("", `alpha.*?omega`, `ega-bravo-charlie`))
	marker := "[ccc:redacted category=custom sha256=" + redactionShortDigest("m") + "]"
	next, facts := matcher.redactText("alpha" + marker + "omega-bravo-charlie")
	if strings.Contains(next, "bravo-charlie") || len(facts) != 3 || !strings.Contains(next, marker) {
		t.Fatalf("overlap result: next=%q facts=%+v", next, facts)
	}
}

func TestRedactionJSONAssignmentValuesNameTheTokenTheyHold(t *testing.T) {
	matcher := mustRedactionMatcher(t, testRedactionOptions(RedactionCategorySecrets))
	token := "gh" + "p_" + strings.Repeat("a", 40)
	for _, tc := range []struct{ name, raw, ruleID, absent string }{
		{"github-token", `{"api_key":"` + token + `"}`, "secrets:github_token", token},
		{"jwt", `{"access_token":"` + redactionJWT + `"}`, "secrets:jwt", redactionJWTSignature},
		{"marker-then-secret", `{"api_key":"[ccc:redacted category=secrets sha256=deadbeef] abcdefghijklmnop"}`, "secrets:assignment", "abcdefghijklmnop"},
		{"numeric-value", `{"api_key":4111111111111111}`, "secrets:assignment", "4111111111111111"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next, facts, err := redactJSONText(tc.raw, matcher)
			if err != nil || len(facts) == 0 || facts[0].ruleID != tc.ruleID || !json.Valid([]byte(next)) || strings.Contains(next, tc.absent) {
				t.Fatalf("redactJSONText(%s) = %q facts=%+v err=%v", tc.raw, next, facts, err)
			}
		})
	}
	next, facts, err := redactJSONText(`{"`+token+`":"value","count":1}`, matcher)
	if err != nil || len(facts) != 1 || !json.Valid([]byte(next)) || strings.Contains(next, token) {
		t.Fatalf("key redaction failed: next=%s facts=%+v err=%v", next, facts, err)
	}
	var decoded map[string]json.RawMessage
	if err := json.Unmarshal([]byte(next), &decoded); err != nil || string(decoded["count"]) != "1" {
		t.Errorf("decoded = %v err=%v", decoded, err)
	}
}

func TestRedactionJSONAssignmentPartialMatchRedactsTheWholeValue(t *testing.T) {
	token := "gh" + "p_" + strings.Repeat("c", 40)
	for _, tc := range []struct {
		name, raw, literal, category string
		absent                       []string
	}{
		{"pii-before-assignment", `{"api_key":"user@example.com:SUPER_SECRET_VALUE"}`, "user@example.com:SUPER_SECRET_VALUE",
			RedactionCategorySecrets + "," + RedactionCategoryPII, []string{"SUPER_SECRET_VALUE", "user@example.com"}},
		{"token-key-trailing-bytes", `{"token":"` + token + ` trailing_secret"}`, token + " trailing_secret",
			RedactionCategorySecrets, []string{"trailing_secret", token}},
		{"prefix-before-token", `{"api_key":"prefix ` + token + ` trailing_secret"}`, "prefix " + token + " trailing_secret",
			RedactionCategorySecrets, []string{"trailing_secret", token, "prefix "}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			matcher := mustRedactionMatcher(t, testRedactionOptions(tc.category))
			next, facts, err := redactJSONText(tc.raw, matcher)
			if err != nil || len(facts) != 1 || facts[0].ruleID != "secrets:assignment" ||
				facts[0].originalBytes != len(tc.literal) || !json.Valid([]byte(next)) {
				t.Fatalf("redactJSONText = %q facts=%+v err=%v", next, facts, err)
			}
			for _, absent := range tc.absent {
				if strings.Contains(next, absent) {
					t.Errorf("leaked %q in %s", absent, next)
				}
			}
			var decoded map[string]json.RawMessage
			if err := json.Unmarshal([]byte(next), &decoded); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			for _, val := range decoded {
				var text string
				if err := json.Unmarshal(val, &text); err != nil || !redactionCanonicalMarker(text) {
					t.Errorf("member = %q (err=%v), want canonical marker", text, err)
				}
			}
		})
	}
}

func TestRedactionPhoneRulesRequireAWholeNumber(t *testing.T) {
	matcher := mustRedactionMatcher(t, testRedactionOptions(RedactionCategoryPII))
	for _, tc := range []struct {
		name, text string
		redacted   bool
		rule       string
	}{
		{"paren-number", "call (202) 555-0147 now", true, "pii:phone"},
		{"bare-number", "call 202-555-0147 now", true, "pii:phone"},
		{"mismatched-paren", "x(123-456-7890 and more", true, "pii:phone"},
		{"identifier-prefix", "deadbeef+44 20 7946 0958", false, ""},
		{"intl-number", "call +44 20 7946 0958 now", true, "pii:phone_intl"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next, facts := matcher.redactText(tc.text)
			if !tc.redacted {
				if len(facts) != 0 || next != tc.text {
					t.Fatalf("unexpected redaction: %q %+v", next, facts)
				}
				return
			}
			if len(facts) == 0 || facts[0].ruleID != tc.rule {
				t.Fatalf("%q -> %+v, want %s", tc.text, facts, tc.rule)
			}
			if strings.HasPrefix(tc.text, "call ") && !strings.HasPrefix(next, "call ") {
				t.Errorf("moved surrounding prose: %q", next)
			}
			if tc.name == "mismatched-paren" && !strings.HasPrefix(next, "x(") {
				t.Errorf("consumed unmatched paren: %q", next)
			}
		})
	}
}

func TestRedactionJSONNumbersAndScalarResultsAreScanned(t *testing.T) {
	const card = "4111111111111111"
	conv := redactionSyntheticConv("scalar-card-result",
		Message{Ordinal: 0, Role: "assistant", DialogueProjected: true, Dialogue: "reading the card",
			ToolCalls: []ToolCall{{ToolUseID: "call_card", Name: "Read", InputJSON: `{"file_path":"/tmp/card.txt"}`}}},
		Message{Ordinal: 1, Role: "user", ToolResults: []ToolResult{{
			ToolUseID: "call_card", Status: "completed", ContentRaw: card, ContentDecoded: true, ContentSize: len(card),
		}}},
	)
	run := runSyntheticRedactionRoute(t, TargetCodex, conv, func(o *ContinueOptions) { o.Redact = new(RedactionCategoryPII) })
	report := run.result.Conversion.Redaction
	if report == nil || report.Totals.SpansRedacted != 1 ||
		report.RedactedSpans[0].Kind != RedactionSpanToolResult || report.RedactedSpans[0].RuleID != "pii:payment_card" ||
		bytes.Contains(run.bytes, []byte(card)) || !bytes.Contains(run.bytes, []byte("[ccc:redacted category=pii")) {
		t.Fatalf("scalar card redaction failed: report=%+v", report)
	}

	matcher := mustRedactionMatcher(t, testRedactionOptions(RedactionCategoryPII))
	for _, tc := range []struct{ name, raw string }{
		{"object-number", `{"card":` + card + `,"count":2}`},
		{"array-number", `[` + card + `,2]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next, facts, err := redactJSONText(tc.raw, matcher)
			if err != nil || len(facts) != 1 || facts[0].ruleID != "pii:payment_card" ||
				!json.Valid([]byte(next)) || strings.Contains(next, card) ||
				!strings.Contains(next, "[ccc:redacted category=pii") || !strings.Contains(next, "2") {
				t.Fatalf("redactJSONText(%s) = %q facts=%+v err=%v", tc.raw, next, facts, err)
			}
		})
	}
}

func TestRedactionJSONTopLevelStringEscapesAreDecodedAndRedacted(t *testing.T) {
	matcher := mustRedactionMatcher(t, testRedactionOptions(RedactionCategorySecrets))
	secret := "s" + "k-" + strings.Repeat("A", 24)
	next, facts, err := redactJSONText(`"\u0073\u006b-`+strings.Repeat("A", 24)+`"`, matcher)
	if err != nil || len(facts) != 1 || facts[0].ruleID != "secrets:api_key" || !json.Valid([]byte(next)) {
		t.Fatalf("redactJSONText escaped string = %q facts=%+v err=%v", next, facts, err)
	}
	var decoded string
	if err := json.Unmarshal([]byte(next), &decoded); err != nil ||
		strings.Contains(next, secret) || strings.Contains(next, `\u0073`) ||
		strings.Contains(decoded, secret) || !redactionCanonicalMarker(decoded) {
		t.Errorf("decoded=%q raw=%s err=%v", decoded, next, err)
	}
	if got, noFacts, err := redactJSONText(`"\u0068ello"`, matcher); err != nil || got != `"\u0068ello"` || len(noFacts) != 0 {
		t.Errorf("benign escaped string changed: %q %+v %v", got, noFacts, err)
	}
}

func TestRedactionJSONDuplicateKeysAreNeverShadowed(t *testing.T) {
	matcher := mustRedactionMatcher(t, testRedactionOptions(RedactionCategorySecrets))
	secretAPIKey := "s" + "k-proj-REAL_SECRET_1234567890"
	nestedSecret := "REAL_SECRET_XYZ123"
	assignedSecret := "abcdefgh" + "123456789"
	for _, tc := range []struct {
		name, raw, secret, kept, key string
		nested                       bool
		ruleID                       string
	}{
		{"top-level-duplicate", `{"api_key":"` + secretAPIKey + `","api_key":"placeholder"}`, secretAPIKey, "placeholder", "api_key", false, "secrets:api_key"},
		{"nested-duplicate", `{"outer":{"token":"` + nestedSecret + `","token":"changeme"}}`, nestedSecret, "changeme", "token", true, "secrets:assignment"},
		{"top-level-assignment-duplicate", `{"api_key":"` + assignedSecret + `","api_key":"placeholder"}`, assignedSecret, "placeholder", "api_key", false, "secrets:assignment"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next, facts, err := redactJSONText(tc.raw, matcher)
			if err != nil || len(facts) != 1 || facts[0].ruleID != tc.ruleID || !json.Valid([]byte(next)) ||
				strings.Contains(next, tc.secret) || !strings.Contains(next, "[ccc:redacted category=secrets") || !strings.Contains(next, tc.kept) {
				t.Fatalf("redactJSONText = %q facts=%+v err=%v", next, facts, err)
			}
			decoded, err := decodeOrderedJSON(next)
			if err != nil {
				t.Fatalf("decodeOrderedJSON: %v", err)
			}
			obj, ok := decoded.(redactionJSONObject)
			if !ok {
				t.Fatalf("decoded = %T", decoded)
			}
			if tc.nested {
				if len(obj.members) != 1 || obj.members[0].key != "outer" {
					t.Fatalf("outer = %+v", obj.members)
				}
				obj, ok = obj.members[0].value.(redactionJSONObject)
				if !ok {
					t.Fatalf("inner = %T", obj.members[0].value)
				}
			}
			if len(obj.members) != 2 || obj.members[0].key != tc.key || obj.members[1].key != tc.key {
				t.Fatalf("members = %+v", obj.members)
			}
			v0, _ := obj.members[0].value.(string)
			v1, _ := obj.members[1].value.(string)
			if !redactionCanonicalMarker(v0) || v1 != tc.kept {
				t.Errorf("values = [%q, %q], want [marker, %q]", v0, v1, tc.kept)
			}
		})
	}

	t.Run("mixed-result-blocks-duplicate-text-and-result", func(t *testing.T) {
		raw := `[{"type":"text","text":"` + secretAPIKey + `","text":"benign text","result":"{\"api_key\":\"` + assignedSecret + `\"}","result":"benign result"},` +
			`{"type":"image","source":{"media_type":"image/png","data":"` + redactionSampleImage + `"}}]`
		next, facts, err := redactResultBlocks(raw, matcher)
		if err != nil || len(facts) != 2 || !json.Valid([]byte(next)) ||
			strings.Contains(next, secretAPIKey) || strings.Contains(next, assignedSecret) || !strings.Contains(next, redactionSampleImage) {
			t.Fatalf("redactResultBlocks = %q facts=%+v err=%v", next, facts, err)
		}
		decoded, err := decodeOrderedJSON(next)
		if err != nil {
			t.Fatalf("decodeOrderedJSON: %v", err)
		}
		blocks, ok := decoded.([]any)
		if !ok || len(blocks) != 2 {
			t.Fatalf("blocks = %+v", decoded)
		}
		first, ok := blocks[0].(redactionJSONObject)
		if !ok || len(first.members) != 5 {
			t.Fatalf("first block = %+v", blocks[0])
		}
		for i, wantKey := range []string{"type", "text", "text", "result", "result"} {
			if first.members[i].key != wantKey {
				t.Fatalf("member[%d].key = %q, want %q", i, first.members[i].key, wantKey)
			}
		}
		v1, _ := first.members[1].value.(string)
		v2, _ := first.members[2].value.(string)
		v3, _ := first.members[3].value.(string)
		v4, _ := first.members[4].value.(string)
		if !redactionCanonicalMarker(v1) || v2 != "benign text" ||
			!strings.Contains(v3, "[ccc:redacted category=secrets") || strings.Contains(v3, assignedSecret) ||
			v4 != "benign result" {
			t.Errorf("member values = [%q, %q, %q, %q]", v1, v2, v3, v4)
		}
	})

	conv := redactionSyntheticConv("dup-key-tool-input",
		Message{Ordinal: 0, Role: "assistant", DialogueProjected: true, Dialogue: "calling with duplicate keys",
			ToolCalls: []ToolCall{{ToolUseID: "call_dup", Name: "Bash", InputJSON: `{"api_key":"` + secretAPIKey + `","api_key":"placeholder"}`}}},
		Message{Ordinal: 1, Role: "user", ToolResults: []ToolResult{{ToolUseID: "call_dup", Status: "completed", ContentRaw: "ok", ContentDecoded: true, ContentSize: 2}}},
	)
	run := runSyntheticRedactionRoute(t, TargetCodex, conv, func(o *ContinueOptions) { o.Redact = new(RedactionCategorySecrets) })
	if run.result.Conversion.Redaction == nil || run.result.Conversion.Redaction.Totals.SpansRedacted != 1 || bytes.Contains(run.bytes, []byte(secretAPIKey)) {
		t.Fatalf("dup-key tool input failed: report=%+v", run.result.Conversion.Redaction)
	}
}
