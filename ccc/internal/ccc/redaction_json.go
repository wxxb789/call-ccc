package ccc

import (
	"encoding/json"
	"sort"
	"strings"
)

// redactJSONText rewrites a JSON-encoded tool payload by walking its string leaves, so a secret the
// source escaped (`\u0020`, `\"`, `\n`) is matched on its decoded value and the emitted payload is valid
// JSON again. A non-JSON payload (raw Codex apply_patch text) is redacted as text.
func redactJSONText(
	raw string, matcher *redactionMatcher,
) (string, []redactionSpanFact, bool) {
	if raw == "" || matcher == nil {
		return raw, nil, false
	}
	if !json.Valid([]byte(raw)) {
		next, facts := matcher.redactText(raw)
		return next, facts, len(facts) > 0
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		next, facts := matcher.redactText(raw)
		return next, facts, len(facts) > 0
	}
	next, facts := redactJSONValue(value, matcher)
	if len(facts) == 0 {
		return raw, nil, false
	}
	encoded, err := json.Marshal(next)
	if err != nil {
		fallback, fallbackFacts := matcher.redactText(raw)
		return fallback, fallbackFacts, len(fallbackFacts) > 0
	}
	return string(encoded), facts, true
}

func redactJSONValue(value any, matcher *redactionMatcher) (any, []redactionSpanFact) {
	switch typed := value.(type) {
	case string:
		next, facts := matcher.redactText(typed)
		return next, facts
	case []any:
		var facts []redactionSpanFact
		for index, member := range typed {
			next, memberFacts := redactJSONValue(member, matcher)
			typed[index] = next
			facts = append(facts, memberFacts...)
		}
		return typed, facts
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		var facts []redactionSpanFact
		for _, key := range keys {
			member := typed[key]
			if matcher.secrets && redactionAssignmentKey(key) {
				if text, stringValue := member.(string); stringValue && len(text) >= 8 &&
					!redactionPlaceholder(text) {
					fact := redactionWholeFact(RedactionCategorySecrets, "secrets:assignment", text)
					typed[key] = fact.marker
					facts = append(facts, fact)
					continue
				}
			}
			next, memberFacts := redactJSONValue(member, matcher)
			typed[key] = next
			facts = append(facts, memberFacts...)
		}
		return typed, facts
	default:
		return value, nil
	}
}
