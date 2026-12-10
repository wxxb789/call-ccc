package ccc

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// The walker re-encodes a payload this build itself built from decoded JSON values, so a marshal failure
// is a defect here and not a shape of the caller's. Falling back to raw-text rewriting would publish
// bytes the target's own decoder cannot read.
var errRedactionJSON = errors.New("the redacted JSON payload cannot be rewritten")

// A JSON payload is walked leaf by leaf, so a secret the source escaped (`\u0020`, `\"`, `\n`) matches on
// its decoded value and the payload stays valid JSON. A raw non-JSON payload is redacted as text.
func redactJSONText(raw string, matcher *redactionMatcher) (string, []redactionSpanFact, error) {
	if raw == "" {
		return raw, nil, nil
	}
	if !json.Valid([]byte(raw)) {
		next, facts := matcher.redactText(raw)
		return next, facts, nil
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		next, facts := matcher.redactText(raw)
		return next, facts, nil
	}
	next, facts, err := redactJSONValue(value, matcher)
	if err != nil {
		return "", nil, err
	}
	if len(facts) == 0 {
		return raw, nil, nil
	}
	encoded, err := json.Marshal(next)
	if err != nil {
		// The message names the encoding failure, never the payload's own bytes.
		return "", nil, fmt.Errorf("%w: %v", errRedactionJSON, err)
	}
	return string(encoded), facts, nil
}

func redactJSONValue(value any, matcher *redactionMatcher) (any, []redactionSpanFact, error) {
	switch typed := value.(type) {
	case string:
		next, facts := matcher.redactText(typed)
		return next, facts, nil
	case []any:
		var facts []redactionSpanFact
		for index, member := range typed {
			next, memberFacts, err := redactJSONValue(member, matcher)
			if err != nil {
				return nil, nil, err
			}
			typed[index] = next
			facts = append(facts, memberFacts...)
		}
		return typed, facts, nil
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		next := make(map[string]any, len(typed))
		var facts []redactionSpanFact
		for _, key := range keys {
			name, nameFacts := matcher.redactText(key)
			facts = append(facts, nameFacts...)
			if _, taken := next[name]; taken {
				// Two distinct members can only answer one name when the rules rewrite each of them to the
				// same digest prefix; dropping either would publish an object the source did not record.
				return nil, nil, fmt.Errorf(
					"%w: two members of one object would answer the name %q", errRedactionJSON, name)
			}
			member, memberFacts, err := redactJSONMember(key, typed[key], matcher)
			if err != nil {
				return nil, nil, err
			}
			next[name] = member
			facts = append(facts, memberFacts...)
		}
		return next, facts, nil
	default:
		return value, nil, nil
	}
}

// redactJSONMember answers one member's value: the value's own rules run first, so a jwt or a github token
// under an assignment's key is named as what it is; a value those rules leave whole is the assignment's.
func redactJSONMember(
	key string, member any, matcher *redactionMatcher,
) (any, []redactionSpanFact, error) {
	if !matcher.secrets || !redactionAssignmentKey(key) {
		return redactJSONValue(member, matcher)
	}
	literal, scalar := redactionJSONLiteral(member)
	if !scalar || !redactionAssignmentCandidate(literal) {
		return redactJSONValue(member, matcher)
	}
	next, facts := matcher.redactText(literal)
	// A rule that named only part of the value leaves the bytes around its marker standing, and the key
	// still states them as this value: only a whole canonical marker is the value's own answer.
	if len(facts) > 0 && redactionCanonicalMarker(next) {
		return next, facts, nil
	}
	fact := newRedactionFact(RedactionCategorySecrets, "secrets:assignment", literal)
	return fact.marker, []redactionSpanFact{fact}, nil
}

// redactionJSONLiteral answers a scalar member's own text: the string itself, or the JSON spelling of a
// number or boolean, so an assignment's value is scanned whatever type it was recorded as.
func redactionJSONLiteral(member any) (string, bool) {
	switch typed := member.(type) {
	case string:
		return typed, true
	case json.Number:
		return typed.String(), true
	case bool:
		return strconv.FormatBool(typed), true
	}
	return "", false
}

// redactionAssignmentCandidate is the minimality rule for an assignment's value: the named stand-ins and a
// whole canonical marker are left alone, everything else of the rule's own length is the secret it names.
func redactionAssignmentCandidate(literal string) bool {
	return len(literal) >= 8 && !redactionCanonicalMarker(literal) && !redactionPlaceholderName(literal)
}

// A result the reader answered as content blocks holds text beside blocks no target reads as text (an
// image, a document). Only the members a block states as its own text are scanned, so the text is
// redacted in place and every other block stays the bytes the tool returned.
func redactResultBlocks(raw string, matcher *redactionMatcher) (string, []redactionSpanFact, error) {
	var blocks []map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &blocks); err != nil || blocks == nil {
		return raw, nil, nil
	}
	var facts []redactionSpanFact
	changed := false
	for _, block := range blocks {
		names := make([]string, 0, len(block))
		for name := range block {
			// Case is not what makes a member the block's text: the writer reads the key that way, and a
			// case variant would otherwise carry its bytes past every rule.
			if strings.EqualFold(name, "text") || strings.EqualFold(name, "result") {
				names = append(names, name)
			}
		}
		sort.Strings(names)
		for _, name := range names {
			var text string
			if err := json.Unmarshal(block[name], &text); err != nil {
				continue
			}
			next, pieceFacts, err := redactJSONText(text, matcher)
			if err != nil {
				return "", nil, err
			}
			if len(pieceFacts) == 0 {
				continue
			}
			encoded, err := json.Marshal(next)
			if err != nil {
				return "", nil, fmt.Errorf("%w: %v", errRedactionJSON, err)
			}
			block[name] = encoded
			facts = append(facts, pieceFacts...)
			changed = true
		}
	}
	if !changed {
		return raw, nil, nil
	}
	encoded, err := json.Marshal(blocks)
	if err != nil {
		return "", nil, fmt.Errorf("%w: %v", errRedactionJSON, err)
	}
	return string(encoded), facts, nil
}
