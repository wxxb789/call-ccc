package ccc

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type redactionRule struct {
	id       string
	category string
	expr     *regexp.Regexp
	group    int
	validate func(string) bool
	// widen answers the span a matched value continues into: the assignment rule's token boundary cuts a
	// forged marker prefix off from the bytes behind it.
	widen func(string, [2]int) [2]int
}

type redactionMatch struct {
	start    int
	end      int
	category string
	ruleID   string
	order    int
}

type redactionSpanFact struct {
	category         string
	ruleID           string
	originalBytes    int
	replacementBytes int
	sha256           string
	marker           string
}

type redactionMatcher struct {
	rules   []redactionRule
	secrets bool
}

// The label the three assignment arms share, so one name list decides what an assignment is.
const redactionAssignmentLabel = `(?i)\b(?:api[_-]?key|secret[_-]?key|access[_-]?token|auth[_-]?token|` +
	`private[_-]?key|client[_-]?secret|password|passwd|db_pass|token)\s*[:=]\s*`

// The stand-in shapes whose own last byte also ends an unquoted value; `$NAME` carries none of them.
const redactionBracketedStandIns = `\$\{[A-Za-z_][A-Za-z0-9_:-]*\}|\{\{[A-Za-z0-9_.-]+\}\}|<[A-Za-z0-9_.-]+>`

var secretRedactionRules = []redactionRule{
	{id: "secrets:pem_private_key", category: RedactionCategorySecrets,
		expr: regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`)},
	{id: "secrets:github_token", category: RedactionCategorySecrets,
		expr: regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9_]{36,}\b`)},
	{id: "secrets:github_pat", category: RedactionCategorySecrets,
		expr: regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{22,}\b`)},
	{id: "secrets:api_key", category: RedactionCategorySecrets,
		expr: regexp.MustCompile(`\bsk-(?:proj-|ant-[A-Za-z0-9_-]+-)?[A-Za-z0-9_-]{20,}\b`)},
	{id: "secrets:stripe_key", category: RedactionCategorySecrets,
		expr: regexp.MustCompile(`\bsk_(?:live|test)_[A-Za-z0-9]{16,}\b`)},
	{id: "secrets:aws_access_key", category: RedactionCategorySecrets,
		expr: regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`)},
	{id: "secrets:slack_token", category: RedactionCategorySecrets,
		expr: regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}\b`)},
	{id: "secrets:google_api_key", category: RedactionCategorySecrets,
		expr: regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`)},
	{id: "secrets:bearer_token", category: RedactionCategorySecrets, group: 1,
		expr: regexp.MustCompile(`(?i)\bBearer\s+([A-Za-z0-9._~+/=-]{8,})`)},
	{id: "secrets:basic_auth", category: RedactionCategorySecrets, group: 1,
		expr: regexp.MustCompile(`(?i)\bBasic\s+([A-Za-z0-9+/=]{16,})`)},
	{id: "secrets:jwt", category: RedactionCategorySecrets,
		expr: regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b`)},
	{id: "secrets:url_userinfo", category: RedactionCategorySecrets, group: 1,
		expr: regexp.MustCompile(`://[^/\s:@]+:([^/\s@]+)@`)},
	// `}` and `>` close the brace or tag a value may sit in, so an unquoted value stops at them while a
	// stand-in's own last byte is matched first and a quoted value is read to its own closing quote.
	{id: "secrets:assignment", category: RedactionCategorySecrets, group: 1,
		expr: regexp.MustCompile(redactionAssignmentLabel + `["']?` +
			`((?:` + redactionBracketedStandIns + `)[^\s"',;)\]}>]*|[^\s"',;)\]}>]{8,})`),
		validate: redactionAssignmentValue,
		widen:    redactionAssignmentSpan},
	{id: "secrets:assignment", category: RedactionCategorySecrets, group: 1,
		expr:     regexp.MustCompile(redactionAssignmentLabel + `"([^"\r\n]{8,})"`),
		validate: redactionAssignmentValue,
		widen:    redactionAssignmentSpan},
	{id: "secrets:assignment", category: RedactionCategorySecrets, group: 1,
		expr:     regexp.MustCompile(redactionAssignmentLabel + `'([^'\r\n]{8,})'`),
		validate: redactionAssignmentValue,
		widen:    redactionAssignmentSpan},
}

var piiRedactionRules = []redactionRule{
	{id: "pii:email", category: RedactionCategoryPII,
		expr: regexp.MustCompile(`\b[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}\b`)},
	{id: "pii:ssn", category: RedactionCategoryPII,
		expr: regexp.MustCompile(`\b\d{3}-\d{2}-\d{4}\b`)},
	// Both phone rules take the number's own group out of a match whose first byte is the separator
	// before it: RE2 has no look-behind, and a number that continues an identifier is not a number.
	{id: "pii:phone", category: RedactionCategoryPII,
		group: 1,
		expr: regexp.MustCompile(
			`(?:^|[^0-9A-Za-z])((?:\+1[-. ]?)?(?:\(\d{3}\)[-. ]?|\d{3}[-. ])\d{3}[-. ]\d{4}\b)`)},
	{id: "pii:phone_intl", category: RedactionCategoryPII, group: 1,
		expr: regexp.MustCompile(`(?:^|[^A-Za-z0-9])(\+\d{1,3}[ .-]\d{2,4}[ .-]\d{3,4}[ .-]\d{3,4}\b)`)},
	{id: "pii:payment_card", category: RedactionCategoryPII,
		expr:     regexp.MustCompile(`\b\d(?:[ -]?\d){12,18}\b`),
		validate: redactionCardValid},
}

func newRedactionMatcher(settings redactionSettings) *redactionMatcher {
	matcher := &redactionMatcher{}
	for _, category := range settings.categories {
		switch category {
		case RedactionCategorySecrets:
			matcher.secrets = true
			matcher.rules = append(matcher.rules, secretRedactionRules...)
		case RedactionCategoryPII:
			matcher.rules = append(matcher.rules, piiRedactionRules...)
		}
	}
	for _, pattern := range settings.patterns {
		rule := redactionRule{
			id:       "custom:" + strconv.Itoa(pattern.index),
			category: RedactionCategoryCustom,
			expr:     pattern.expr,
		}
		matcher.rules = append(matcher.rules, rule)
	}
	return matcher
}

// The matched bytes never leave this function: only a marker, its digest and its length do.
func (m *redactionMatcher) redactText(text string) (string, []redactionSpanFact) {
	if m == nil || text == "" || len(m.rules) == 0 {
		return text, nil
	}
	candidates := m.candidates(text)
	if len(candidates) == 0 {
		return text, nil
	}
	accepted := redactionAcceptedSpans(candidates, redactionMarkerRanges(text))
	if len(accepted) == 0 {
		return text, nil
	}
	var builder strings.Builder
	builder.Grow(len(text) + len(accepted)*24)
	facts := make([]redactionSpanFact, 0, len(accepted))
	written := 0
	for _, match := range accepted {
		fact := newRedactionFact(match.category, match.ruleID, text[match.start:match.end])
		builder.WriteString(text[written:match.start])
		builder.WriteString(fact.marker)
		facts = append(facts, fact)
		written = match.end
	}
	builder.WriteString(text[written:])
	return strings.ToValidUTF8(builder.String(), "\uFFFD"), facts
}

func (m *redactionMatcher) candidates(text string) []redactionMatch {
	var matches []redactionMatch
	for order, rule := range m.rules {
		for _, span := range rule.find(text) {
			matches = append(matches, redactionMatch{
				start: span[0], end: span[1], category: rule.category, ruleID: rule.id, order: order,
			})
		}
	}
	// Leftmost start wins; ties break on the longest span, then the fixed category priority, then the
	// rule's own order, so two runs over one document answer the same set.
	sort.SliceStable(matches, func(left, right int) bool {
		return redactionEarlierMatch(matches[left], matches[right])
	})
	return matches
}

func redactionEarlierMatch(a, b redactionMatch) bool {
	if a.start != b.start {
		return a.start < b.start
	}
	if a.end != b.end {
		return a.end > b.end
	}
	if priorityA, priorityB := redactionCategoryPriority(a.category),
		redactionCategoryPriority(b.category); priorityA != priorityB {
		return priorityA < priorityB
	}
	return a.order < b.order
}

func (rule redactionRule) find(text string) [][2]int {
	indexes := rule.expr.FindAllStringSubmatchIndex(text, -1)
	spans := make([][2]int, 0, len(indexes))
	for _, index := range indexes {
		start, end := index[0], index[1]
		if rule.group > 0 {
			if 2*rule.group+1 >= len(index) {
				continue
			}
			start, end = index[2*rule.group], index[2*rule.group+1]
		}
		if start < 0 || end <= start {
			continue
		}
		if rule.validate != nil && !rule.validate(text[start:end]) {
			continue
		}
		if rule.widen != nil {
			widened := rule.widen(text, [2]int{start, end})
			start, end = widened[0], widened[1]
		}
		spans = append(spans, [2]int{start, end})
	}
	return spans
}

func redactionCategoryPriority(category string) int {
	switch category {
	case RedactionCategorySecrets:
		return 0
	case RedactionCategoryPII:
		return 1
	default:
		return 2
	}
}

// One digest answers both the marker's prefix and the audit's full value, so a span is hashed once.
func newRedactionFact(category, ruleID, original string) redactionSpanFact {
	sum := sha256.Sum256([]byte(original))
	digest := hex.EncodeToString(sum[:])
	marker := "[ccc:redacted category=" + category + " sha256=" + digest[:8] + "]"
	return redactionSpanFact{
		category: category, ruleID: ruleID, originalBytes: len(original),
		replacementBytes: len(marker), sha256: digest, marker: marker,
	}
}

// A JSON member's key is the only place an assignment's name can stand once the value is decoded:
// `{"api_key": "…"}` has no key text inside the string leaf, so the walker answers this shape itself.
func redactionAssignmentKey(key string) bool {
	switch strings.ReplaceAll(strings.ToLower(key), "-", "_") {
	case "api_key", "apikey", "secret_key", "secretkey", "access_token", "accesstoken",
		"auth_token", "authtoken", "private_key", "privatekey", "client_secret", "clientsecret",
		"password", "passwd", "db_pass", "dbpass", "token":
		return true
	}
	return false
}

// The one text this build treats as already redacted: the marker newRedactionFact writes, and nothing
// else. A forged `[ccc:redacted <secret>]` in untrusted text therefore shields no bytes at all.
var redactionMarkerExpr = regexp.MustCompile(
	`\[ccc:redacted category=(?:secrets|pii|custom) sha256=[0-9a-f]{8}\]`)

func redactionMarkerRanges(text string) [][2]int {
	indexes := redactionMarkerExpr.FindAllStringIndex(text, -1)
	ranges := make([][2]int, 0, len(indexes))
	for _, index := range indexes {
		ranges = append(ranges, [2]int{index[0], index[1]})
	}
	return ranges
}

func redactionCanonicalMarker(text string) bool {
	index := redactionMarkerExpr.FindStringIndex(text)
	return index != nil && index[0] == 0 && index[1] == len(text)
}

// redactionAcceptedSpans answers the non-overlapping spans to rewrite: every candidate is first clipped
// against the text's own canonical markers, and the pieces of all candidates are then resolved together.
// Splitting per candidate before resolving let a later piece stand before an earlier accepted one and be
// dropped with bytes no other span held.
func redactionAcceptedSpans(candidates []redactionMatch, markers [][2]int) []redactionMatch {
	pieces := make([]redactionMatch, 0, len(candidates))
	for _, candidate := range candidates {
		pieces = append(pieces, redactionUnmarkedPieces(candidate, markers)...)
	}
	sort.SliceStable(pieces, func(left, right int) bool {
		return redactionEarlierMatch(pieces[left], pieces[right])
	})
	accepted := make([]redactionMatch, 0, len(pieces))
	lastEnd := 0
	for _, piece := range pieces {
		if piece.end <= lastEnd {
			continue
		}
		if piece.start < lastEnd {
			// The head is covered by a span already accepted, and the tail's bytes are still matched ones.
			piece.start = lastEnd
		}
		accepted = append(accepted, piece)
		lastEnd = piece.end
	}
	return accepted
}

// redactionUnmarkedPieces answers the ranges of one candidate the text's existing markers do not hold,
// so a match that reaches across a marker redacts the bytes on both sides instead of being dropped with
// them.
func redactionUnmarkedPieces(match redactionMatch, markers [][2]int) []redactionMatch {
	pieces := make([]redactionMatch, 0, 1)
	cursor := match.start
	for _, marker := range markers {
		if marker[1] <= cursor {
			continue
		}
		if marker[0] >= match.end {
			break
		}
		if marker[0] > cursor {
			piece := match
			piece.start = cursor
			piece.end = marker[0]
			pieces = append(pieces, piece)
		}
		if marker[1] > cursor {
			cursor = marker[1]
		}
		if cursor >= match.end {
			return pieces
		}
	}
	if cursor < match.end {
		piece := match
		piece.start = cursor
		pieces = append(pieces, piece)
	}
	return pieces
}

func redactionPlaceholder(value string) bool {
	text := strings.Trim(value, "\"'")
	if text == "" || redactionCanonicalMarker(text) {
		return true
	}
	return redactionPlaceholderName(text)
}

// A value the exemption names as a stand-in is not the secret its label claims.
func redactionAssignmentValue(value string) bool { return !redactionPlaceholder(value) }

// redactionAssignmentSpan answers the value an assignment's token match continues into: the token rule
// stops at the first space or bracket, so a forged `[ccc:redacted …]` would otherwise shield the bytes
// behind it. A value that opens with the marker this build emits is left where the marker clipping
// already accounts for every byte it holds.
func redactionAssignmentSpan(text string, span [2]int) [2]int {
	value := text[span[0]:]
	if !strings.HasPrefix(value, "[ccc:redacted") {
		return span
	}
	if match := redactionMarkerExpr.FindStringIndex(value); match != nil && match[0] == 0 {
		return span
	}
	// The terminators are the value's own end in text: a line break, a quote, or the punctuation that
	// closes a shell, prose or markup argument. Multi-byte runes are never among them.
	end := span[1]
	for end < len(text) {
		switch text[end] {
		case '\n', '\r', '"', '\'', ',', ';', ')', '}', '>':
			return [2]int{span[0], end}
		}
		end++
	}
	return [2]int{span[0], end}
}

// The stand-ins a transcript records as a secret's whole value: an environment reference, a template
// slot, or a bracketed name. `$`, `{`, `}`, `<` and `>` are password characters too, so a value that
// merely holds one of them is the value itself and not a stand-in for it.
var redactionPlaceholderExpr = regexp.MustCompile(
	`^(?:\$[A-Za-z_][A-Za-z0-9_]*|` + redactionBracketedStandIns + `)$`)

// redactionPlaceholderName answers the named stand-ins alone. The reserved marker prefix is not one: a
// value that merely starts with it can still carry the bytes the marker was written in place of.
func redactionPlaceholderName(text string) bool {
	text = strings.Trim(text, "\"'")
	if text == "" {
		return false
	}
	if redactionPlaceholderExpr.MatchString(text) {
		return true
	}
	lowered := strings.ToLower(text)
	switch lowered {
	case "password", "passwd", "secret", "changeme", "example", "placeholder", "redacted", "none",
		"null", "xxx", "your_api_key", "your-api-key", "api_key":
		return true
	}
	return strings.HasPrefix(lowered, "your_") || strings.HasPrefix(lowered, "your-")
}

func redactionCardValid(candidate string) bool {
	digits := make([]byte, 0, 19)
	for index := range candidate {
		switch {
		case candidate[index] >= '0' && candidate[index] <= '9':
			digits = append(digits, candidate[index])
		case candidate[index] == ' ' || candidate[index] == '-':
		default:
			return false
		}
	}
	if len(digits) < 13 || len(digits) > 19 {
		return false
	}
	sum, double := 0, false
	for index := len(digits) - 1; index >= 0; index-- {
		value := int(digits[index] - '0')
		if double {
			value *= 2
			if value > 9 {
				value -= 9
			}
		}
		sum += value
		double = !double
	}
	return sum%10 == 0
}
