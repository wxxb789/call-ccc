package ccc

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// The walker re-encodes a payload this build itself built from decoded JSON values, so a marshal failure
// is a defect here and not a shape of the caller's. Falling back to raw-text rewriting would publish
// bytes the target's own decoder cannot read.
var errRedactionJSON = errors.New("the redacted JSON payload cannot be rewritten")

// A JSON payload is walked leaf by leaf, so a secret the source escaped (`\u0020`, `\"`, `\n`) matches on
// its decoded value and the payload stays valid JSON. Bare numeric/boolean/null scalars and non-JSON text
// run through the text rules directly.
func redactJSONText(raw string, matcher *redactionMatcher) (string, []redactionSpanFact, error) {
	if raw == "" {
		return raw, nil, nil
	}
	if !isWalkableJSON(raw) {
		next, facts := matcher.redactText(raw)
		return next, facts, nil
	}
	value, err := decodeOrderedJSON(raw)
	if err != nil {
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
	encoded, err := encodeOrderedJSON(next)
	if err != nil {
		// The message names the encoding failure, never the payload's own bytes.
		return "", nil, fmt.Errorf("%w: %v", errRedactionJSON, err)
	}
	return string(encoded), facts, nil
}

// isWalkableJSON admits JSON objects, arrays, and quoted string literals so `\uXXXX` / `\"` escapes are
// decoded before scanning, while leaving lone numbers (e.g. a bare card number) on the raw text path.
func isWalkableJSON(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || (trimmed[0] != '{' && trimmed[0] != '[' && trimmed[0] != '"') {
		return false
	}
	return json.Valid([]byte(raw))
}

func isStructuredJSON(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || (trimmed[0] != '{' && trimmed[0] != '[') {
		return false
	}
	return json.Valid([]byte(raw))
}

// redactionJSONMember and redactionJSONObject keep every member in source order so a later duplicate key
// cannot shadow an earlier secret before redaction inspects it.
type redactionJSONMember struct {
	key   string
	value any
}

type redactionJSONObject struct {
	members []redactionJSONMember
}

func decodeOrderedJSON(raw string) (any, error) {
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	value, err := decodeOrderedJSONValue(decoder)
	if err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, errRedactionJSON
	}
	return value, nil
}

func decodeOrderedJSONValue(decoder *json.Decoder) (any, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return token, nil
	}
	switch delim {
	case '{':
		var members []redactionJSONMember
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			key, ok := keyToken.(string)
			if !ok {
				return nil, errRedactionJSON
			}
			memberValue, err := decodeOrderedJSONValue(decoder)
			if err != nil {
				return nil, err
			}
			members = append(members, redactionJSONMember{key: key, value: memberValue})
		}
		if _, err := decoder.Token(); err != nil {
			return nil, err
		}
		return redactionJSONObject{members: members}, nil
	case '[':
		var items []any
		for decoder.More() {
			item, err := decodeOrderedJSONValue(decoder)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		}
		if _, err := decoder.Token(); err != nil {
			return nil, err
		}
		return items, nil
	default:
		return nil, errRedactionJSON
	}
}

func encodeOrderedJSON(value any) ([]byte, error) {
	var buffer bytes.Buffer
	if err := writeOrderedJSON(&buffer, value); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func writeOrderedJSON(buffer *bytes.Buffer, value any) error {
	switch typed := value.(type) {
	case redactionJSONObject:
		buffer.WriteByte('{')
		for index, member := range typed.members {
			if index > 0 {
				buffer.WriteByte(',')
			}
			keyBytes, err := json.Marshal(member.key)
			if err != nil {
				return err
			}
			buffer.Write(keyBytes)
			buffer.WriteByte(':')
			if err := writeOrderedJSON(buffer, member.value); err != nil {
				return err
			}
		}
		buffer.WriteByte('}')
		return nil
	case []any:
		buffer.WriteByte('[')
		for index, item := range typed {
			if index > 0 {
				buffer.WriteByte(',')
			}
			if err := writeOrderedJSON(buffer, item); err != nil {
				return err
			}
		}
		buffer.WriteByte(']')
		return nil
	default:
		encoded, err := json.Marshal(typed)
		if err != nil {
			return err
		}
		buffer.Write(encoded)
		return nil
	}
}

func redactJSONValue(value any, matcher *redactionMatcher) (any, []redactionSpanFact, error) {
	switch typed := value.(type) {
	case string:
		next, facts := matcher.redactText(typed)
		return next, facts, nil
	case json.Number:
		// A numeric leaf can carry a card number or custom-pattern span; rewrite to the marker string
		// when matched so valid JSON is kept and the digits never survive.
		next, facts := matcher.redactText(typed.String())
		if len(facts) == 0 {
			return typed, nil, nil
		}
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
	case redactionJSONObject:
		next := make([]redactionJSONMember, len(typed.members))
		var facts []redactionSpanFact
		for index, member := range typed.members {
			name, nameFacts := matcher.redactText(member.key)
			facts = append(facts, nameFacts...)
			value, memberFacts, err := redactJSONMember(member.key, member.value, matcher)
			if err != nil {
				return nil, nil, err
			}
			next[index] = redactionJSONMember{key: name, value: value}
			facts = append(facts, memberFacts...)
		}
		return redactionJSONObject{members: next}, facts, nil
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
	if !isStructuredJSON(raw) {
		return raw, nil, nil
	}
	value, err := decodeOrderedJSON(raw)
	if err != nil {
		return raw, nil, nil
	}
	blocks, ok := value.([]any)
	if !ok {
		return raw, nil, nil
	}
	var facts []redactionSpanFact
	changed := false
	for blockIndex, item := range blocks {
		block, ok := item.(redactionJSONObject)
		if !ok {
			continue
		}
		for memberIndex, member := range block.members {
			// Case is not what makes a member the block's text: the writer reads the key that way, and a
			// case variant would otherwise carry its bytes past every rule.
			if !strings.EqualFold(member.key, "text") && !strings.EqualFold(member.key, "result") {
				continue
			}
			text, ok := member.value.(string)
			if !ok {
				continue
			}
			next, pieceFacts, err := redactJSONText(text, matcher)
			if err != nil {
				return "", nil, err
			}
			if len(pieceFacts) == 0 {
				continue
			}
			block.members[memberIndex].value = next
			facts = append(facts, pieceFacts...)
			changed = true
		}
		blocks[blockIndex] = block
	}
	if !changed {
		return raw, nil, nil
	}
	encoded, err := encodeOrderedJSON(blocks)
	if err != nil {
		return "", nil, fmt.Errorf("%w: %v", errRedactionJSON, err)
	}
	return string(encoded), facts, nil
}
