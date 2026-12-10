package ccc

import (
	"encoding/json"
	"sort"
	"strings"
)

// A JSON payload is walked leaf by leaf, so a secret the source escaped (`\u0020`, `\"`, `\n`) matches on
// its decoded value and the payload stays valid JSON. A raw non-JSON payload is redacted as text.
func redactJSONText(raw string, matcher *redactionMatcher) (string, []redactionSpanFact) {
	if raw == "" {
		return raw, nil
	}
	if !json.Valid([]byte(raw)) {
		return matcher.redactText(raw)
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return matcher.redactText(raw)
	}
	next, facts := redactJSONValue(value, matcher)
	if len(facts) == 0 {
		return raw, nil
	}
	encoded, err := json.Marshal(next)
	if err != nil {
		return matcher.redactText(raw)
	}
	return string(encoded), facts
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
					fact := newRedactionFact(RedactionCategorySecrets, "secrets:assignment", text)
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
