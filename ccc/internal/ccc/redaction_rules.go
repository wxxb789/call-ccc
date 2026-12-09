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
	{id: "secrets:assignment", category: RedactionCategorySecrets, group: 1,
		expr: regexp.MustCompile(`(?i)\b(?:api[_-]?key|secret[_-]?key|access[_-]?token|auth[_-]?token|` +
			`private[_-]?key|client[_-]?secret|password|passwd|db_pass)\s*[:=]\s*["']?([^\s"',;)\]}>]{8,})`),
		validate: func(value string) bool { return !redactionPlaceholder(value) }},
}

var piiRedactionRules = []redactionRule{
	{id: "pii:email", category: RedactionCategoryPII,
		expr: regexp.MustCompile(`\b[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}\b`)},
	{id: "pii:ssn", category: RedactionCategoryPII,
		expr: regexp.MustCompile(`\b\d{3}-\d{2}-\d{4}\b`)},
	{id: "pii:phone", category: RedactionCategoryPII,
		expr: regexp.MustCompile(`\b(?:\+1[-. ]?)?\(?\d{3}\)?[-. ]\d{3}[-. ]\d{4}\b`)},
	{id: "pii:phone_intl", category: RedactionCategoryPII,
		expr: regexp.MustCompile(`\+\d{1,3}[ .-]\d{2,4}[ .-]\d{3,4}[ .-]\d{3,4}\b`)},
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

// redactText replaces every accepted match in one string and answers the facts an audit row needs. It
// never includes the matched bytes in what it returns.
func (m *redactionMatcher) redactText(text string) (string, []redactionSpanFact) {
	if m == nil || text == "" || len(m.rules) == 0 {
		return text, nil
	}
	candidates := m.candidates(text)
	if len(candidates) == 0 {
		return text, nil
	}
	markers := redactionMarkerRanges(text)
	accepted := make([]redactionMatch, 0, len(candidates))
	lastEnd := 0
	for _, candidate := range candidates {
		if candidate.start < lastEnd {
			continue
		}
		if redactionOverlapsMarker(candidate, markers) {
			continue
		}
		accepted = append(accepted, candidate)
		lastEnd = candidate.end
	}
	if len(accepted) == 0 {
		return text, nil
	}
	var builder strings.Builder
	builder.Grow(len(text) + len(accepted)*24)
	facts := make([]redactionSpanFact, 0, len(accepted))
	written := 0
	for _, match := range accepted {
		builder.WriteString(text[written:match.start])
		marker := redactionMarker(match.category, text[match.start:match.end])
		builder.WriteString(marker)
		sum := sha256.Sum256([]byte(text[match.start:match.end]))
		facts = append(facts, redactionSpanFact{
			category:         match.category,
			ruleID:           match.ruleID,
			originalBytes:    match.end - match.start,
			replacementBytes: len(marker),
			sha256:           hex.EncodeToString(sum[:]),
			marker:           marker,
		})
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
		a, b := matches[left], matches[right]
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
	})
	return matches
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

func redactionMarker(category, original string) string {
	sum := sha256.Sum256([]byte(original))
	return "[ccc:redacted category=" + category + " sha256=" + hex.EncodeToString(sum[:])[:8] + "]"
}

func redactionWholeFact(category, ruleID, text string) redactionSpanFact {
	marker := redactionMarker(category, text)
	sum := sha256.Sum256([]byte(text))
	return redactionSpanFact{
		category: category, ruleID: ruleID, originalBytes: len(text),
		replacementBytes: len(marker), sha256: hex.EncodeToString(sum[:]), marker: marker,
	}
}

// A JSON member's key is the only place an assignment's name can stand once the value is decoded:
// `{"api_key": "…"}` has no key text inside the string leaf, so the walker answers this shape itself.
func redactionAssignmentKey(key string) bool {
	switch strings.ReplaceAll(strings.ToLower(key), "-", "_") {
	case "api_key", "apikey", "secret_key", "secretkey", "access_token", "accesstoken",
		"auth_token", "authtoken", "private_key", "privatekey", "client_secret", "clientsecret",
		"password", "passwd", "db_pass", "dbpass":
		return true
	}
	return false
}

func redactionMarkerRanges(text string) [][2]int {
	const prefix = "[ccc:redacted "
	var ranges [][2]int
	for offset := 0; offset < len(text); {
		start := strings.Index(text[offset:], prefix)
		if start < 0 {
			break
		}
		start += offset
		end := strings.IndexByte(text[start:], ']')
		if end < 0 {
			break
		}
		end += start + 1
		ranges = append(ranges, [2]int{start, end})
		offset = end
	}
	return ranges
}

func redactionOverlapsMarker(match redactionMatch, markers [][2]int) bool {
	for _, marker := range markers {
		if match.start < marker[1] && marker[0] < match.end {
			return true
		}
	}
	return false
}

func redactionPlaceholder(value string) bool {
	text := strings.Trim(value, "\"'")
	if text == "" || strings.HasPrefix(text, "[ccc:redacted ") {
		return true
	}
	if strings.ContainsAny(text, "<>${}") {
		return true
	}
	switch strings.ToLower(text) {
	case "password", "passwd", "secret", "changeme", "example", "redacted", "none", "null",
		"your_api_key", "your-api-key", "api_key":
		return true
	}
	return false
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
