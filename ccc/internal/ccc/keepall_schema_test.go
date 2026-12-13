package ccc

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
)

type keepAllJSONStep struct {
	key   string
	index bool
}

type keepAllJSONPath []keepAllJSONStep

func keepAllPath(parts ...string) keepAllJSONPath {
	path := make(keepAllJSONPath, len(parts))
	for i, part := range parts {
		if part == "[]" {
			path[i] = keepAllJSONStep{index: true}
		} else {
			path[i] = keepAllJSONStep{key: part}
		}
	}
	return path
}

type keepAllJSONPattern struct {
	path      keepAllJSONPath
	identity  string
	kindPath  keepAllJSONPath
	kindValue string
}

type keepAllSchema struct {
	definitions []keepAllJSONPattern
	references  []keepAllJSONPattern
}

func keepAllSchemas() map[string]keepAllSchema {
	piFamily := keepAllSchema{
		definitions: []keepAllJSONPattern{
			{path: keepAllPath("id"), identity: "session", kindPath: keepAllPath("type"), kindValue: piEntrySession},
			{path: keepAllPath("id"), identity: "entry"},
			{path: keepAllPath("message", "content", "[]", "id"), identity: "call"},
		},
		references: []keepAllJSONPattern{
			{path: keepAllPath("parentId"), identity: "entry"},
			{path: keepAllPath("firstKeptEntryId"), identity: "entry"},
			{path: keepAllPath("message", "toolCallId"), identity: "call"},
		},
	}
	codexCallID := keepAllPath("payload", "call_id")
	codexPayloadType := keepAllPath("payload", "type")
	return map[string]keepAllSchema{
		TargetClaude: {
			definitions: []keepAllJSONPattern{
				{path: keepAllPath("sessionId"), identity: "session"},
				{path: keepAllPath("uuid"), identity: "record"},
				{path: keepAllPath("message", "id"), identity: "message"},
				{path: keepAllPath("message", "content", "[]", "id"), identity: "call"},
			},
			references: []keepAllJSONPattern{
				{path: keepAllPath("parentUuid"), identity: "record"},
				{path: keepAllPath("message", "content", "[]", "tool_use_id"), identity: "call"},
			},
		},
		TargetCodex: {
			definitions: []keepAllJSONPattern{
				{path: keepAllPath("payload", "id"), identity: "session"},
				{path: keepAllPath("payload", "turn_id"), identity: "turn"},
				{path: codexCallID, identity: "call", kindPath: codexPayloadType, kindValue: codexItemFunctionCall},
			},
			references: []keepAllJSONPattern{
				{path: codexCallID, identity: "call", kindPath: codexPayloadType, kindValue: codexItemFunctionOutput},
			},
		},
		TargetPi:  piFamily,
		TargetOMP: piFamily,
		TargetOpenCode: {
			definitions: []keepAllJSONPattern{
				{path: keepAllPath("info", "id"), identity: "session"},
				{path: keepAllPath("messages", "[]", "id"), identity: "message"},
				{path: keepAllPath("messages", "[]", "content", "[]", "id"), identity: "part"},
			},
		},
		TargetDSH: {
			definitions: []keepAllJSONPattern{
				{path: keepAllPath("id"), identity: "session", kindPath: keepAllPath("type"), kindValue: "session"},
				{path: keepAllPath("data", "id"), identity: "message"},
				{path: keepAllPath("data", "message", "id"), identity: "message"},
				{path: keepAllPath("data", "callId"), identity: "call"},
				{path: keepAllPath("data", "message", "content", "[]", "id"), identity: "call"},
			},
			references: []keepAllJSONPattern{
				{path: keepAllPath("data", "message", "source", "callId"), identity: "call"},
				{path: keepAllPath("data", "message", "content", "[]", "toolCallId"), identity: "call"},
			},
		},
		TargetCopilot: {
			definitions: []keepAllJSONPattern{
				{path: keepAllPath("data", "sessionId"), identity: "session", kindPath: keepAllPath("type"), kindValue: copilotSessionStartRecord},
				{path: keepAllPath("id"), identity: "record"},
				{path: keepAllPath("data", "messageId"), identity: "message"},
				{path: keepAllPath("data", "toolRequests", "[]", "toolCallId"), identity: "call"},
			},
			references: []keepAllJSONPattern{
				{path: keepAllPath("parentId"), identity: "record"},
				{path: keepAllPath("data", "toolCallId"), identity: "call"},
			},
		},
	}
}

func keepAllSchemaForRecord(schema keepAllSchema, root any) keepAllSchema {
	keep := func(patterns []keepAllJSONPattern) []keepAllJSONPattern {
		var kept []keepAllJSONPattern
		for _, p := range patterns {
			if p.kindPath == nil || keepAllKindValue(root, p.kindPath) == p.kindValue {
				kept = append(kept, p)
			}
		}
		return kept
	}
	return keepAllSchema{definitions: keep(schema.definitions), references: keep(schema.references)}
}

func keepAllKindValue(root any, path keepAllJSONPath) string {
	cur := root
	for _, step := range path {
		if step.index {
			return ""
		}
		obj, ok := cur.(map[string]any)
		if !ok {
			return ""
		}
		cur = obj[step.key]
	}
	text, _ := cur.(string)
	return text
}

func keepAllPathMatches(path []keepAllJSONStep, pattern keepAllJSONPath) bool {
	if len(path) != len(pattern) {
		return false
	}
	for i, step := range pattern {
		if step.index != path[i].index || (!step.index && path[i].key != step.key) {
			return false
		}
	}
	return true
}

func keepAllPatternMatching(path []keepAllJSONStep, patterns []keepAllJSONPattern) (keepAllJSONPattern, bool) {
	for _, p := range patterns {
		if keepAllPathMatches(path, p.path) {
			return p, true
		}
	}
	return keepAllJSONPattern{}, false
}

func keepAllChild(path []keepAllJSONStep, step keepAllJSONStep) []keepAllJSONStep {
	child := make([]keepAllJSONStep, len(path)+1)
	copy(child, path)
	child[len(path)] = step
	return child
}

type keepAllAliasKey struct {
	identity string
	value    string
}

type keepAllAliasPair struct {
	first, second, alias string
}

type keepAllAliases struct {
	pairs     []keepAllAliasPair
	first     map[keepAllAliasKey]int
	second    map[keepAllAliasKey]int
	conflicts []string
}

func newKeepAllAliases() *keepAllAliases {
	return &keepAllAliases{first: map[keepAllAliasKey]int{}, second: map[keepAllAliasKey]int{}}
}

func (a *keepAllAliases) register(identity, first, second string, hasSecond bool) {
	fk := keepAllAliasKey{identity: identity, value: first}
	fi, fSeen := a.first[fk]
	if !hasSecond {
		if !fSeen {
			a.first[fk] = len(a.pairs)
			a.pairs = append(a.pairs, keepAllAliasPair{first: first})
		}
		return
	}
	sk := keepAllAliasKey{identity: identity, value: second}
	si, sSeen := a.second[sk]
	switch {
	case fSeen && sSeen:
		if fi != si {
			a.conflicts = append(a.conflicts, fmt.Sprintf("first %q <-> second %q", first, second))
		}
	case fSeen:
		if bound := a.pairs[fi].second; bound != "" && bound != second {
			a.conflicts = append(a.conflicts, fmt.Sprintf("first %q <-> second %q", first, second))
			return
		}
		a.pairs[fi].second = second
		a.second[sk] = fi
	case sSeen:
		if bound := a.pairs[si].first; bound != "" && bound != first {
			a.conflicts = append(a.conflicts, fmt.Sprintf("first %q <-> second %q", first, second))
			return
		}
		a.pairs[si].first = first
		a.first[fk] = si
	default:
		idx := len(a.pairs)
		a.pairs = append(a.pairs, keepAllAliasPair{first: first, second: second})
		a.first[fk] = idx
		a.second[sk] = idx
	}
}

func (a *keepAllAliases) err() error {
	if len(a.conflicts) == 0 {
		return nil
	}
	return fmt.Errorf("minted identifiers do not correspond one-to-one: %s", strings.Join(a.conflicts, "; "))
}

func keepAllAssignAliases(values, again []any, aliases *keepAllAliases) {
	preserved := map[string]struct{}{}
	keepAllCollectStrings(values, preserved)
	keepAllCollectStrings(again, preserved)
	used := map[string]struct{}{}
	for i := range aliases.pairs {
		candidate := fmt.Sprintf("#%d", i+1)
		for {
			if _, kept := preserved[candidate]; !kept {
				if _, taken := used[candidate]; !taken {
					break
				}
			}
			candidate = "#" + candidate
		}
		aliases.pairs[i].alias = candidate
		used[candidate] = struct{}{}
	}
}

func keepAllCollectStrings(value any, out map[string]struct{}) {
	switch typed := value.(type) {
	case []any:
		for _, m := range typed {
			keepAllCollectStrings(m, out)
		}
	case map[string]any:
		for _, m := range typed {
			keepAllCollectStrings(m, out)
		}
	case string:
		out[typed] = struct{}{}
	}
}

func keepAllCanonicalForm(route string, data, rerun []byte) (string, error) {
	schema, known := keepAllSchemas()[route]
	if !known {
		return "", fmt.Errorf("no identifier schema for route %q", route)
	}
	if route == TargetDSH {
		plain, err := dshDecompressLog(data)
		if err != nil {
			return "", fmt.Errorf("decompressing %s: %w", route, err)
		}
		plainRerun, err := dshDecompressLog(rerun)
		if err != nil {
			return "", fmt.Errorf("decompressing %s rerun: %w", route, err)
		}
		data, rerun = plain, plainRerun
	}
	values, err := keepAllDecodedValues(route, data)
	if err != nil {
		return "", err
	}
	again, err := keepAllDecodedValues(route, rerun)
	if err != nil {
		return "", fmt.Errorf("canonicalising %s rerun: %w", route, err)
	}
	aliases := newKeepAllAliases()
	for i, val := range values {
		var mirror any
		if i < len(again) {
			mirror = again[i]
		}
		keepAllWalkParallel(val, mirror, nil, keepAllSchemaForRecord(schema, val),
			func(path []keepAllJSONStep, sc keepAllSchema, v, m any) {
				if def, ok := keepAllPatternMatching(path, sc.definitions); ok {
					if text, isStr := v.(string); isStr && text != "" {
						other, otherStr := m.(string)
						if !otherStr || other == "" || other != text {
							aliases.register(def.identity, text, other, otherStr && other != "")
						}
					}
				}
			})
	}
	if err := aliases.err(); err != nil {
		return "", fmt.Errorf("canonicalising %s: %w", route, err)
	}
	keepAllAssignAliases(values, again, aliases)
	canonical, err := keepAllRewriteIdentifierBytes(data, values, schema, aliases, false)
	if err != nil {
		return "", fmt.Errorf("canonicalising %s: %w", route, err)
	}
	rerunCanonical, err := keepAllRewriteIdentifierBytes(rerun, again, schema, aliases, true)
	if err != nil {
		return "", fmt.Errorf("canonicalising %s rerun: %w", route, err)
	}
	if !bytes.Equal(canonical, rerunCanonical) {
		return "", fmt.Errorf("canonicalising %s: runs differ outside minted identifiers", route)
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}

func keepAllWalkParallel(
	value, counterpart any,
	path []keepAllJSONStep,
	schema keepAllSchema,
	visit func(path []keepAllJSONStep, schema keepAllSchema, v, mirror any),
) {
	visit(path, schema, value, counterpart)
	switch typed := value.(type) {
	case []any:
		mirrored, _ := counterpart.([]any)
		for i, member := range typed {
			var mirror any
			if i < len(mirrored) {
				mirror = mirrored[i]
			}
			keepAllWalkParallel(member, mirror, keepAllChild(path, keepAllJSONStep{index: true}), schema, visit)
		}
	case map[string]any:
		mirrored, _ := counterpart.(map[string]any)
		for _, key := range sortedStringKeys(typed) {
			keepAllWalkParallel(typed[key], mirrored[key], keepAllChild(path, keepAllJSONStep{key: key}), schema, visit)
		}
	}
}

type keepAllReplacement struct {
	start, end int
	alias      string
}

func keepAllRewriteIdentifierBytes(data []byte, roots []any, schema keepAllSchema, aliases *keepAllAliases, rerun bool) ([]byte, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var spans []keepAllReplacement
	for i := 0; ; i++ {
		before := decoder.InputOffset()
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		var root any
		if i < len(roots) {
			root = roots[i]
		}
		if err := keepAllWalkValue(decoder, data, before, token, nil, keepAllSchemaForRecord(schema, root), aliases, rerun, &spans); err != nil {
			return nil, err
		}
	}
	output := make([]byte, 0, len(data))
	cursor := 0
	for _, span := range spans {
		output = append(output, data[cursor:span.start]...)
		output = append(output, '"')
		output = append(output, span.alias...)
		output = append(output, '"')
		cursor = span.end
	}
	return append(output, data[cursor:]...), nil
}

func keepAllWalkValue(
	decoder *json.Decoder, data []byte, before int64, token json.Token,
	path []keepAllJSONStep, schema keepAllSchema, aliases *keepAllAliases, rerun bool,
	spans *[]keepAllReplacement,
) error {
	switch typed := token.(type) {
	case json.Delim:
		switch typed {
		case '{':
			for decoder.More() {
				key, err := decoder.Token()
				if err != nil {
					return err
				}
				name, ok := key.(string)
				if !ok {
					return fmt.Errorf("object key is not a string")
				}
				start := decoder.InputOffset()
				val, err := decoder.Token()
				if err != nil {
					return err
				}
				if err := keepAllWalkValue(decoder, data, start, val, keepAllChild(path, keepAllJSONStep{key: name}), schema, aliases, rerun, spans); err != nil {
					return err
				}
			}
			_, err := decoder.Token()
			return err
		case '[':
			for decoder.More() {
				start := decoder.InputOffset()
				val, err := decoder.Token()
				if err != nil {
					return err
				}
				if err := keepAllWalkValue(decoder, data, start, val, keepAllChild(path, keepAllJSONStep{index: true}), schema, aliases, rerun, spans); err != nil {
					return err
				}
			}
			_, err := decoder.Token()
			return err
		default:
			return fmt.Errorf("unexpected delimiter %q", typed)
		}
	case string:
		alias, aliased := keepAllAliasedValue(typed, path, schema, aliases, rerun)
		if !aliased {
			return nil
		}
		after := decoder.InputOffset()
		offset := bytes.IndexByte(data[before:after], '"')
		if offset < 0 {
			return fmt.Errorf("string token %q has no opening quote", typed)
		}
		*spans = append(*spans, keepAllReplacement{start: int(before) + offset, end: int(after), alias: alias})
		return nil
	default:
		return nil
	}
}

func keepAllAliasedValue(text string, path []keepAllJSONStep, schema keepAllSchema, aliases *keepAllAliases, rerun bool) (string, bool) {
	if text == "" {
		return "", false
	}
	pattern, matched := keepAllPatternMatching(path, schema.definitions)
	if !matched {
		pattern, matched = keepAllPatternMatching(path, schema.references)
	}
	if !matched {
		return "", false
	}
	indexed := aliases.first
	if rerun {
		indexed = aliases.second
	}
	idx, minted := indexed[keepAllAliasKey{identity: pattern.identity, value: text}]
	if !minted {
		return "", false
	}
	return aliases.pairs[idx].alias, true
}

func keepAllTargetValues(route string, data []byte) ([]any, error) {
	if route == TargetDSH {
		plain, err := dshDecompressLog(data)
		if err != nil {
			return nil, fmt.Errorf("DSH log is not readable Zstandard: %w", err)
		}
		return keepAllDecodedValues(route, plain)
	}
	return keepAllDecodedValues(route, data)
}

func keepAllDecodedValues(route string, data []byte) ([]any, error) {
	if route == TargetOpenCode {
		doc, err := keepAllDecodeObject(data)
		if err != nil {
			return nil, fmt.Errorf("OpenCode document is not one JSON object: %w", err)
		}
		return []any{doc}, nil
	}
	if !bytes.HasSuffix(data, []byte("\n")) {
		return nil, fmt.Errorf("transcript missing trailing newline")
	}
	var values []any
	for i, line := range strings.Split(string(data[:len(data)-1]), "\n") {
		if strings.TrimSpace(line) == "" {
			return nil, fmt.Errorf("line %d is blank", i+1)
		}
		rec, err := keepAllDecodeObject([]byte(line))
		if err != nil {
			return nil, fmt.Errorf("line %d is not one JSON object: %w", i+1, err)
		}
		values = append(values, rec)
	}
	return values, nil
}

func keepAllDecodeObject(input []byte) (map[string]any, error) {
	decoder := json.NewDecoder(bytes.NewReader(input))
	decoder.UseNumber()
	var record map[string]any
	if err := decoder.Decode(&record); err != nil {
		return nil, err
	}
	if record == nil {
		return nil, fmt.Errorf("value is not a JSON object")
	}
	var trailing any
	switch err := decoder.Decode(&trailing); {
	case err == io.EOF:
		return record, nil
	case err == nil:
		return nil, fmt.Errorf("second JSON value follows record")
	default:
		return nil, fmt.Errorf("non-JSON bytes follow record: %w", err)
	}
}

func sortedStringKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func keepAllPathString(path []keepAllJSONStep) string {
	var b strings.Builder
	for _, step := range path {
		if step.index {
			b.WriteString("[]")
		} else {
			b.WriteByte('.')
			b.WriteString(step.key)
		}
	}
	if b.Len() == 0 {
		return "."
	}
	return b.String()
}
