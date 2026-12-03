package ccc

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"testing"
	"time"
)

// This file is the keep-all byte-identity probe's own machinery (docs/evidence/0009b-probe/): the
// structural comparator the receipts rest on, the documents the probe converts, and the gate tests that
// pin the comparator's sensitivity and re-derive the conversions against the before arm's receipts.
//
// The probe runs on two trees: the before worktree (a detached checkout of the increment's base, where
// route.Convert takes no binding and the conversion is today's direct one) and this tree (where the
// keep-all pass runs first). The probe source is this file itself, copied into the before worktree with
// one substitution recorded in the evidence; TestZZProbe0009b prints the receipts it compares.

// keepAllBeforeArmReceipts holds, per "<route>/<document>", the structural digest the *before* arm
// produced for that conversion -- today's direct conversion, canonicalised by keepAllCanonicalForm,
// which normalises only the identifiers two conversions of the input mint fresh. They were recorded by
// running this file's probe on the base revision (docs/evidence/0009b-probe/);
// TestKeepAllConversionsMatchTheBeforeArmReceipts re-derives each conversion here and compares.
var keepAllBeforeArmReceipts = map[string]string{
	"claude/fixture-claude":        "c46e7440309504ae39796064bc88c6f7fd805583d376e5ad57faac6ddf1bf2bd",
	"claude/fixture-codex":         "babe56d4ff5e1e3644478b043c18137c9f18fbcce46740bba1e3ad3a7580bc40",
	"claude/fixture-pi":            "15c588c241ff4354dd53bede4ba2b22bd8db5f3951bb22e864e57cda253174b9",
	"claude/synthetic-branching":   "ff1a10b77a7cc95545b78e05e8240da2873e0d8fb7586b0c3806c5f8853e7fd6",
	"claude/synthetic-linear":      "5d9cadf800ae83fc515e8ddf19796b2c4fe75bd721e85213fdd5c1c6ef40d1b3",
	"claude/synthetic-projected":   "73ebce120d675d84a2bb411a45f5034a4c1492c8b338922b981105d3675f6fa4",
	"codex/fixture-claude":         "ed9b5e278b1ac28e4715e0ea48222696b36cdaedc15f8f56e2f5253c6e26e8da",
	"codex/fixture-codex":          "764d9f8eabecd9deeb4a05a5775066d552e4a9b02e0295cbf44415ab6c31159e",
	"codex/fixture-pi":             "00a5f3bdf9107f073e8eeca2d5d830e6133c47a22247f04f772913908fbed2e1",
	"codex/synthetic-branching":    "7b852dc6ea4430d137a7fab5b9c676963e8aebfb32ea185c41e770463d4d5c62",
	"codex/synthetic-linear":       "0477f7c135551b882c765e2913e54405d6ded1e13a9bc74084cc086d06761d6d",
	"codex/synthetic-projected":    "86514285ba12621568d54e02715aedbedf247b2b671eef81a98ccc4ae88ebb01",
	"omp/fixture-claude":           "cca8b36050ff40a9b175e66abcc2a6dd9be1fb83724f0530ff9ae103fc96951a",
	"omp/fixture-codex":            "beac609203c5f23a043bd9f001fda3822d3efe849e19ccc508164ea44cf0f651",
	"omp/fixture-pi":               "155b88565e7f820b3675baf31715d9340c5c3dd0ff1db580f89ab9d7a28fac48",
	"omp/synthetic-branching":      "a5ed1f0aa18ff00fef57d1dcf284c3728e3ae4754f7c991b17f1c112bb705468",
	"omp/synthetic-linear":         "9c55fc24aef8b0f6c729e79d86bf3c9c841a2851836d4f13837dbc3b7962531a",
	"omp/synthetic-projected":      "8f8833d6e2a05080196b119dc843bf13b89d80b9126267a6c5d29b0497847255",
	"opencode/fixture-claude":      "42f4bd10d326225c3083c40b2c4f20821f62c46f547631ef4be170cf08d2688d",
	"opencode/fixture-codex":       "805c6a248bf2613a6991c6ad959abf2786da69fba2ddb7bda28b3a3d539da77e",
	"opencode/fixture-pi":          "f86d469c2fe226ecc995699a844f865a9f79737baaebec6d860f7e78eb9050e0",
	"opencode/synthetic-branching": "a17663eb7e8d9cfb631ae2461c1b468b7c7060c8226b39e117bed601c14d3561",
	"opencode/synthetic-linear":    "c3eaeea2fbd660251c2676aa6bb952daa7e95889ae8609366c6a8304e12d9716",
	"opencode/synthetic-projected": "a47bfc8d86fc0d22604246401effbcde7e43431e7fc9efe3f63eeb7058e4e0a9",
	"pi/fixture-claude":            "616ae5d27ebf83825aa8a28e0783cfeb0499efe0d6ed1d0bd14016ba98497c27",
	"pi/fixture-codex":             "a8509b7fd4ea66922e50e23a4903363720e576607cb658ac1978e975c4c59262",
	"pi/fixture-pi":                "1961ca91b4ab753b788415a4d7a0500a4461ee149e557bbb1ed500aca013ddb9",
	"pi/synthetic-branching":       "265836d86fb7fce518531654cd97ca3e1b620db1f3c7b1502e55955660eedc11",
	"pi/synthetic-linear":          "0c378b6d1cc4c4518d7410be38d76d53f2e48b82ad336c1222b70f788c5273d1",
	"pi/synthetic-projected":       "b407008a6e14eb4891892a6c73e9a610a71b59a4f785613408bf140b5a76aeb3",
}

// keepAllJSONStep is one step of a path through a decoded target value: an object member, or an array
// element.
type keepAllJSONStep struct {
	key   string
	index bool
}

func keepAllMember(key string) keepAllJSONStep { return keepAllJSONStep{key: key} }

var keepAllElement = keepAllJSONStep{index: true}

// keepAllJSONPath is one path pattern: concrete member names and array-element wildcards, matched
// against a decoded value from its record's own root.
type keepAllJSONPath []keepAllJSONStep

// keepAllSchema is one route's explicit table of the slots its writer mints identities in
// (definitions) and the slots that reference such an identity (references), as paths relative to one
// record -- or, for the OpenCode import document, to the whole document. A definition slot whose value
// differs between two conversions of one input is an identifier the writer minted fresh and is
// canonicalised one-to-one; a reference slot is rewritten only where its value names a minted
// definition and never mints itself, so a changed or dangling edge stays a difference. The table is the
// comparator's whole knowledge of a format's vocabulary: a value that merely looks like an id but stands
// outside these paths is compared byte for byte.
type keepAllSchema struct {
	definitions []keepAllJSONPath
	references  []keepAllJSONPath
}

func keepAllSchemas() map[string]keepAllSchema {
	// The Pi-family writers share one entry, block and message vocabulary (pi_target.go's piEntry,
	// piContentBlock and piMessage marshalling, which OMP writes too).
	piFamily := keepAllSchema{
		definitions: []keepAllJSONPath{
			{keepAllMember("id")},
			{keepAllMember("message"), keepAllMember("content"), keepAllElement, keepAllMember("id")},
		},
		references: []keepAllJSONPath{
			{keepAllMember("parentId")},
			{keepAllMember("firstKeptEntryId")},
			{keepAllMember("message"), keepAllMember("toolCallId")},
		},
	}
	return map[string]keepAllSchema{
		TargetClaude: {
			definitions: []keepAllJSONPath{
				{keepAllMember("sessionId")},
				{keepAllMember("uuid")},
				{keepAllMember("message"), keepAllMember("id")},
				{keepAllMember("message"), keepAllMember("content"), keepAllElement, keepAllMember("id")},
			},
			references: []keepAllJSONPath{
				{keepAllMember("parentUuid")},
				{keepAllMember("message"), keepAllMember("content"), keepAllElement, keepAllMember("tool_use_id")},
			},
		},
		// A Codex rollout's pairing key defines the call it names on both the call record and its output
		// record (codexFunctionCallPayload and codexFunctionCallOutputPayload share `call_id`).
		TargetCodex: {
			definitions: []keepAllJSONPath{
				{keepAllMember("payload"), keepAllMember("id")},
				{keepAllMember("payload"), keepAllMember("turn_id")},
				{keepAllMember("payload"), keepAllMember("call_id")},
			},
		},
		TargetPi:  piFamily,
		TargetOMP: piFamily,
		TargetOpenCode: {
			definitions: []keepAllJSONPath{
				{keepAllMember("info"), keepAllMember("id")},
				{keepAllMember("messages"), keepAllElement, keepAllMember("id")},
				{keepAllMember("messages"), keepAllElement, keepAllMember("content"), keepAllElement, keepAllMember("id")},
			},
		},
	}
}

func keepAllPathMatches(path []keepAllJSONStep, pattern keepAllJSONPath) bool {
	if len(path) != len(pattern) {
		return false
	}
	for index, step := range pattern {
		if step.index {
			if !path[index].index {
				return false
			}
			continue
		}
		if path[index].index || path[index].key != step.key {
			return false
		}
	}
	return true
}

func keepAllMatchesAny(path []keepAllJSONStep, patterns []keepAllJSONPath) bool {
	for _, pattern := range patterns {
		if keepAllPathMatches(path, pattern) {
			return true
		}
	}
	return false
}

func keepAllChild(path []keepAllJSONStep, step keepAllJSONStep) []keepAllJSONStep {
	child := make([]keepAllJSONStep, len(path)+1)
	copy(child, path)
	child[len(path)] = step
	return child
}

// keepAllAliases is the canonicaliser's one-to-one map between the two runs' minted values: the alias
// each pair of fresh identities is rewritten to, and the run-owned value each alias was minted from. A
// correspondence that is not one-to-one -- one run's value paired with two of the other's, or the other
// way round -- is a conflict: canonicalising it would map two distinct identities onto one alias, so a
// changed edge between them would certify as unchanged, and the comparison refuses instead.
type keepAllAliases struct {
	pairs     []keepAllAliasPair
	first     map[string]int
	second    map[string]int
	conflicts []string
}

type keepAllAliasPair struct {
	first  string
	second string
	alias  string
}

func newKeepAllAliases() *keepAllAliases {
	return &keepAllAliases{first: map[string]int{}, second: map[string]int{}}
}

// register binds one minted value from each run to one alias, reusing the pair (or the run's own value)
// an earlier occurrence registered: a value repeated across records is one identity, and a value only
// one run holds is still minted, so its absence on the other side stays a difference rather than
// becoming an equality. A correspondence that would give either side more than one partner is recorded
// as a conflict, and err refuses the comparison: two distinct first-run values paired with one second-run
// value (or the reverse) must not collapse onto one alias.
func (a *keepAllAliases) register(first, second string, hasSecond bool) {
	firstIndex, firstSeen := a.first[first]
	if !hasSecond {
		if !firstSeen {
			a.first[first] = len(a.pairs)
			a.pairs = append(a.pairs, keepAllAliasPair{first: first})
		}
		return
	}
	secondIndex, secondSeen := a.second[second]
	switch {
	case firstSeen && secondSeen:
		if firstIndex != secondIndex {
			a.conflict(first, second)
		}
	case firstSeen:
		if bound := a.pairs[firstIndex].second; bound != "" && bound != second {
			a.conflict(first, second)
			return
		}
		a.pairs[firstIndex].second = second
		a.second[second] = firstIndex
	case secondSeen:
		if bound := a.pairs[secondIndex].first; bound != "" && bound != first {
			a.conflict(first, second)
			return
		}
		a.pairs[secondIndex].first = first
		a.first[first] = secondIndex
	default:
		index := len(a.pairs)
		a.pairs = append(a.pairs, keepAllAliasPair{first: first, second: second})
		a.first[first] = index
		a.second[second] = index
	}
}

func (a *keepAllAliases) conflict(first, second string) {
	a.conflicts = append(a.conflicts, fmt.Sprintf("first %q <-> second %q", first, second))
}

// err answers why the two runs' minted identifiers cannot be canonicalised as one-to-one pairs, or nil
// where every correspondence is consistent.
func (a *keepAllAliases) err() error {
	if len(a.conflicts) == 0 {
		return nil
	}
	return fmt.Errorf("the runs' minted identifiers do not correspond one-to-one: %s",
		strings.Join(a.conflicts, "; "))
}

// keepAllAssignAliases numbers the pairs in deterministic first-appearance order, past every string
// either run keeps verbatim, so a preserved value that merely spells an alias is never rewritten into
// one -- a dangling reference spelled "#1" and a reference to each run's own minted root must stay
// different forms.
func keepAllAssignAliases(values, again []any, aliases *keepAllAliases) {
	preserved := map[string]struct{}{}
	keepAllCollectStrings(values, preserved)
	keepAllCollectStrings(again, preserved)
	used := map[string]struct{}{}
	for index := range aliases.pairs {
		candidate := fmt.Sprintf("#%d", index+1)
		for {
			_, kept := preserved[candidate]
			_, taken := used[candidate]
			if !kept && !taken {
				break
			}
			candidate = "#" + candidate
		}
		aliases.pairs[index].alias = candidate
		used[candidate] = struct{}{}
	}
}

// keepAllCollectStrings gathers every string of one decoded run: the namespace aliases must stay out
// of, because any of them may travel verbatim in the canonical output.
func keepAllCollectStrings(value any, out map[string]struct{}) {
	switch typed := value.(type) {
	case []any:
		for _, member := range typed {
			keepAllCollectStrings(member, out)
		}
	case map[string]any:
		for _, member := range typed {
			keepAllCollectStrings(member, out)
		}
	case string:
		out[typed] = struct{}{}
	}
}

// keepAllCanonicalForm answers the structural form of one route's target bytes against a second
// conversion of the same input: a string standing in one of the route schema's definition slots that
// differs between the two runs is an identifier the writer minted fresh (a turn identity, a session id,
// …) and is replaced, at every occurrence the schema names -- definition or reference -- by a positional
// alias assigned in deterministic first-appearance order. Every value the two runs agree on -- the
// probe's fixed provider/model names, the source's own recorded ids, a parent edge naming a stable
// record -- stays verbatim, so changing one changes the form; a differing value in a reference slot
// mints nothing and travels verbatim unless it names a minted definition, and a dangling reference that
// differed between two runs is therefore a form difference rather than an alias. The comparison
// normalises only writer-minted values, one-to-one, and only where the schema says an identifier may
// stand: a value outside those paths is compared byte for byte.
func keepAllCanonicalForm(route string, data, rerun []byte) (string, error) {
	schema, known := keepAllSchemas()[route]
	if !known {
		return "", fmt.Errorf("no identifier schema is declared for route %q", route)
	}
	values, err := keepAllTargetValues(route, data)
	if err != nil {
		return "", err
	}
	again, err := keepAllTargetValues(route, rerun)
	if err != nil {
		return "", fmt.Errorf("canonicalising %s: the rerun: %w", route, err)
	}
	aliases := newKeepAllAliases()
	keepAllCollectMintedIdentifiers(values, again, schema, aliases)
	if err := aliases.err(); err != nil {
		return "", fmt.Errorf("canonicalising %s: %w", route, err)
	}
	keepAllAssignAliases(values, again, aliases)
	for index, value := range values {
		values[index] = keepAllRewriteIdentifiers(value, nil, schema, aliases)
	}
	canonical, err := json.Marshal(values)
	if err != nil {
		return "", fmt.Errorf("canonicalising %s: %w", route, err)
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}

// keepAllCollectMintedIdentifiers walks the two conversions of one input in parallel -- array by
// index, object by sorted key -- and registers, in first-appearance order, every value standing in one
// of the route schema's definition slots that differs between the runs: that is an identifier the
// writer minted fresh. A slot whose counterpart the rerun does not hold is read conservatively as
// differing, which turns the two arms' forms apart rather than hiding the difference. A value in a
// reference slot is never registered here: whether it names a minted definition is decided by the alias
// lookup at rewrite time, never by the value's own difference.
func keepAllCollectMintedIdentifiers(values, again []any, schema keepAllSchema, aliases *keepAllAliases) {
	for index, value := range values {
		var counterpart any
		if index < len(again) {
			counterpart = again[index]
		}
		keepAllCollectMintedValue(value, counterpart, nil, schema, aliases)
	}
}

func keepAllCollectMintedValue(value, counterpart any, path []keepAllJSONStep, schema keepAllSchema, aliases *keepAllAliases) {
	switch typed := value.(type) {
	case []any:
		mirrored, _ := counterpart.([]any)
		for index, member := range typed {
			var mirror any
			if index < len(mirrored) {
				mirror = mirrored[index]
			}
			keepAllCollectMintedValue(member, mirror, keepAllChild(path, keepAllElement), schema, aliases)
		}
	case map[string]any:
		mirrored, _ := counterpart.(map[string]any)
		for _, key := range sortedStringKeys(typed) {
			member := typed[key]
			child := keepAllChild(path, keepAllMember(key))
			if keepAllMatchesAny(child, schema.definitions) {
				if text, ok := member.(string); ok && text != "" {
					other, isText := mirrored[key].(string)
					if !isText || other == "" || other != text {
						aliases.register(text, other, isText && other != "")
					}
				}
			}
			keepAllCollectMintedValue(member, mirrored[key], child, schema, aliases)
		}
	}
}

// keepAllRewriteIdentifiers answers one run's canonicalised value: at a slot the route schema names --
// definition or reference -- a string the alias table minted is replaced by its alias, and every value
// outside those slots, and every unminted value inside them, travels verbatim.
func keepAllRewriteIdentifiers(value any, path []keepAllJSONStep, schema keepAllSchema, aliases *keepAllAliases) any {
	switch typed := value.(type) {
	case []any:
		for index, member := range typed {
			typed[index] = keepAllRewriteIdentifiers(member, keepAllChild(path, keepAllElement), schema, aliases)
		}
		return typed
	case map[string]any:
		for key, member := range typed {
			child := keepAllChild(path, keepAllMember(key))
			if alias, aliased := keepAllAliasedValue(member, child, schema, aliases); aliased {
				typed[key] = alias
				continue
			}
			typed[key] = keepAllRewriteIdentifiers(member, child, schema, aliases)
		}
		return typed
	default:
		return value
	}
}

func keepAllAliasedValue(member any, path []keepAllJSONStep, schema keepAllSchema, aliases *keepAllAliases) (string, bool) {
	text, ok := member.(string)
	if !ok || text == "" {
		return "", false
	}
	if !keepAllMatchesAny(path, schema.definitions) && !keepAllMatchesAny(path, schema.references) {
		return "", false
	}
	index, minted := aliases.first[text]
	if !minted {
		return "", false
	}
	return aliases.pairs[index].alias, true
}

// keepAllTargetValues decodes one route's target bytes: a JSONL transcript as its line-feed-terminated
// record lines, and the OpenCode import document as one document (it is one object, not a line per
// record). The framing is validated before anything is canonicalised: every transcript line must hold
// exactly one JSON object, the transcript must end at a line feed (each record line is terminated, and a
// final record without one is a different file), and no line may be blank -- so moving a line feed to
// create a blank line, or dropping the last one, is a framing difference rather than the same digest.
// The document, and every record, must decode as one non-null JSON object; a second value after it is
// refused rather than canonicalised as if only the first value were there. Numbers are decoded as their
// own literals (json.Decoder.UseNumber): decoding into float64 would round two distinct large integers of
// equal byte length onto one value, and a changed raw tool argument would then canonicalise -- and
// digest -- as unchanged.
func keepAllTargetValues(route string, data []byte) ([]any, error) {
	if route == TargetOpenCode {
		document, err := keepAllDecodeObject(data)
		if err != nil {
			return nil, fmt.Errorf("the OpenCode document is not one JSON object: %w", err)
		}
		return []any{document}, nil
	}
	if !bytes.HasSuffix(data, []byte("\n")) {
		return nil, fmt.Errorf("the transcript does not end at a line feed: its last record is unterminated")
	}
	var values []any
	for lineIndex, line := range strings.Split(string(data[:len(data)-1]), "\n") {
		if strings.TrimSpace(line) == "" {
			return nil, fmt.Errorf("line %d is blank", lineIndex+1)
		}
		record, err := keepAllDecodeObject([]byte(line))
		if err != nil {
			return nil, fmt.Errorf("line %d is not one JSON object: %w", lineIndex+1, err)
		}
		values = append(values, record)
	}
	return values, nil
}

// keepAllDecodeObject decodes one record's bytes as exactly one non-null JSON object with nothing but
// whitespace after it.
func keepAllDecodeObject(input []byte) (map[string]any, error) {
	decoder := json.NewDecoder(bytes.NewReader(input))
	decoder.UseNumber()
	var record map[string]any
	if err := decoder.Decode(&record); err != nil {
		return nil, err
	}
	if record == nil {
		return nil, fmt.Errorf("the value is not a JSON object")
	}
	var trailing any
	switch err := decoder.Decode(&trailing); {
	case err == io.EOF:
		return record, nil
	case err == nil:
		return nil, fmt.Errorf("a second JSON value follows the record")
	default:
		return nil, fmt.Errorf("bytes follow the record and are not JSON: %w", err)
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

// keepAllProbeAt pins every instant the probe's conversions use, so no receipt depends on the wall clock.
func keepAllProbeAt(second int) time.Time {
	return time.Date(2026, 5, 5, 10, 0, second, 0, time.UTC)
}

// keepAllProbeDocuments is the fixed set of documents the probe converts on every route: three
// hand-built shapes (a linear conversation with an id-bearing call/result and a folded summary; a
// branching one with an abandoned branch and a compaction boundary; a Pi-shaped one with a projected
// tool-result chain and an ID-less call/result) plus the three committed fixtures read through the
// inherited reader, which is the document a conversion really receives.
func keepAllProbeDocuments(t *testing.T) map[string]Conversation {
	t.Helper()
	text := func(ordinal int, role, content, uuid, parent string, second int) Message {
		return Message{
			Ordinal: ordinal, Role: role, Content: content, Dialogue: content,
			DialogueProjected: true, SourceUUID: uuid, SourceParentUUID: parent,
			Timestamp: keepAllProbeAt(second),
		}
	}
	synthetic := func(provider string) Conversation {
		return Conversation{
			Source: SourceIdentity{Provider: provider, SessionID: "probe-source", Cwd: "/work/project",
				FileModified: keepAllProbeAt(0)},
		}
	}
	linear := synthetic("claude")
	linear.Messages = []Message{
		text(0, "user", "start the build", "u1", "", 0),
		{
			Ordinal: 1, Role: "assistant", Dialogue: "running it", DialogueProjected: true,
			SourceUUID: "a2", SourceParentUUID: "u1", Timestamp: keepAllProbeAt(1),
			ToolCalls: []ToolCall{{ToolUseID: "toolu_a", Name: "Bash", InputJSON: `{"command":"true"}`}},
		},
		{
			Ordinal: 2, Role: "user", SourceUUID: "r3", SourceParentUUID: "a2",
			Timestamp:   keepAllProbeAt(2),
			ToolResults: []ToolResult{{ToolUseID: "toolu_a", ContentRaw: "ok"}},
		},
		{
			Ordinal: 3, Role: "assistant", Dialogue: "one more call", DialogueProjected: true,
			SourceUUID: "a4", SourceParentUUID: "a2", Timestamp: keepAllProbeAt(3),
			ToolCalls: []ToolCall{{Name: "Read", InputJSON: `{"path":"/tmp/x"}`,
				ResultContent: "from the archive"}},
		},
		text(4, "assistant", "done", "a5", "a4", 4),
	}
	branching := synthetic("claude")
	branching.Messages = []Message{
		text(0, "user", "start", "u0", "", 0),
		text(1, "assistant", "on the line", "a1", "u0", 1),
		text(2, "assistant", "left branch", "b2", "u0", 2),
		text(3, "assistant", "the last word", "a3", "a1", 3),
		{
			Ordinal: 4, Role: "assistant", Content: "the summary", IsCompactBoundary: true,
			IsSystem: true, SourceUUID: "c4", SourceParentUUID: "a3", Timestamp: keepAllProbeAt(4),
		},
	}
	projected := synthetic("pi")
	projected.Messages = []Message{
		{
			Ordinal: 0, Role: "assistant", Dialogue: "call", DialogueProjected: true,
			SourceUUID: "a", Timestamp: keepAllProbeAt(0),
			ToolCalls: []ToolCall{{ToolUseID: "toolu_b", Name: "Bash", InputJSON: `{"command":"ls"}`}},
		},
		{
			Ordinal: 1, Role: "user", SourceUUID: "r", SourceParentUUID: "a", Timestamp: keepAllProbeAt(1),
			ToolResults: []ToolResult{{ToolUseID: "toolu_b", ContentRaw: "out"}},
		},
		text(2, "assistant", "after the result", "c", "a", 2),
		{
			Ordinal: 3, Role: "assistant", Dialogue: "id-less call", DialogueProjected: true,
			SourceUUID: "d", SourceParentUUID: "c", Timestamp: keepAllProbeAt(3),
			ToolCalls: []ToolCall{{Name: "Grep"}},
		},
		{
			Ordinal: 4, Role: "user", SourceUUID: "e", SourceParentUUID: "d", Timestamp: keepAllProbeAt(4),
			ToolResults: []ToolResult{{ContentRaw: "id-less output"}},
		},
	}
	return map[string]Conversation{
		"synthetic-linear":    linear,
		"synthetic-branching": branching,
		"synthetic-projected": projected,
		"fixture-claude":      readFixtureConversation(t, claudeFixtureRef),
		"fixture-pi":          readFixtureConversation(t, piFixtureRef),
		"fixture-codex":       readFixtureConversation(t, codexFixtureRef),
	}
}

// keepAllProbeConvert runs one document through the production route boundary: the keep-all pass plus
// the writer, which is what convertWithBinding is. On the before worktree the same call with the
// boundary substituted for the base's direct conversion (as the evidence records) is today's
// conversion.
func keepAllProbeConvert(route targetRoute, conversation Conversation) (convertedTarget, error) {
	return convertWithBinding(route, conversation, targetConvertInput{
		CLIVersion:     "probe",
		Provider:       "probe-provider",
		Model:          "probe-model",
		Agent:          "probe-agent",
		ProviderDetail: "probe",
		Now:            keepAllProbeAt(0),
	})
}

// keepAllProbeRun holds one probe conversion and its rerun: the rerun is how the comparator tells the
// identifiers the writer mints fresh (they differ between the two) from the values the conversion is
// supposed to hold stable.
type keepAllProbeRun struct {
	target convertedTarget
	rerun  convertedTarget
}

// keepAllProbeTargets converts every probe document on every route, twice, keyed "<route>/<document>".
func keepAllProbeTargets(t *testing.T) map[string]keepAllProbeRun {
	t.Helper()
	documents := keepAllProbeDocuments(t)
	documentNames := sortedStringKeys(documents)
	routeNames := append([]string(nil), Targets()...)
	sort.Strings(routeNames)
	runs := make(map[string]keepAllProbeRun, len(documentNames)*len(routeNames))
	for _, documentName := range documentNames {
		for _, routeName := range routeNames {
			route, err := targetRouteFor(routeName)
			if err != nil {
				t.Fatalf("resolving the %s route: %v", routeName, err)
			}
			target, err := keepAllProbeConvert(route, documents[documentName])
			if err != nil {
				t.Fatalf("converting %s/%s: %v", routeName, documentName, err)
			}
			rerun, err := keepAllProbeConvert(route, documents[documentName])
			if err != nil {
				t.Fatalf("converting %s/%s a second time: %v", routeName, documentName, err)
			}
			runs[routeName+"/"+documentName] = keepAllProbeRun{target: target, rerun: rerun}
		}
	}
	return runs
}

// keepAllProbeReceipts answers every probe conversion's structural receipt.
func keepAllProbeReceipts(t *testing.T) map[string]string {
	t.Helper()
	runs := keepAllProbeTargets(t)
	receipts := make(map[string]string, len(runs))
	for label, run := range runs {
		route, _, ok := strings.Cut(label, "/")
		if !ok {
			t.Fatalf("probe label %q names no route", label)
		}
		digest, err := keepAllCanonicalForm(route, run.target.Data, run.rerun.Data)
		if err != nil {
			t.Fatalf("canonicalising %s: %v", label, err)
		}
		receipts[label] = digest
	}
	return receipts
}

// TestKeepAllConversionsMatchTheBeforeArmReceipts is D1's gate-runnable half: every route's conversion
// of every probe document still canonicalises to exactly what the before arm -- today's direct
// conversion, recorded in docs/evidence/0009b-probe/ -- produced. The before arm's own receipt lines
// are the cross-revision evidence; this test re-derives the comparison on every gate run.
func TestKeepAllConversionsMatchTheBeforeArmReceipts(t *testing.T) {
	if len(keepAllBeforeArmReceipts) == 0 {
		t.Fatal("no before-arm receipts are committed; regenerate docs/evidence/0009b-probe/")
	}
	converted := keepAllProbeReceipts(t)
	for label, want := range converted {
		recorded, ok := keepAllBeforeArmReceipts[label]
		if !ok {
			t.Errorf("%s: no before-arm receipt names it; regenerate docs/evidence/0009b-probe/", label)
			continue
		}
		if want != recorded {
			t.Errorf("%s: canonical sha256 %s, the before arm's receipt says %s", label, want, recorded)
		}
	}
	for label := range keepAllBeforeArmReceipts {
		if _, ok := converted[label]; !ok {
			t.Errorf("%s: a before-arm receipt names a conversion the probe no longer makes", label)
		}
	}
}

// TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities pins the comparator the receipts rest
// on: a changed parent edge, a changed dangling reference (stable within a pair of runs and differing
// between them), a reference that differs between the two runs of one conversion, a changed recorded
// identifier both runs agree on, a changed value in an identifier-looking member outside the route's
// schema, and a one-digit change in a large integer tool argument each turn the canonical form
// different, while two conversions of one unchanged document, fresh minted identities in each,
// canonicalise alike. A comparator that aliased every identifier-looking member regardless of the
// schema, that minted aliases from references as if they were definitions, that minted values the runs
// agree on, or that decoded numbers as float64 would keep one of the change arms equal and fail its
// check.
func TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities(t *testing.T) {
	source := func(parent string) Conversation {
		return Conversation{
			Source: SourceIdentity{Provider: "claude", SessionID: "probe-source", Cwd: "/work/project",
				FileModified: keepAllProbeAt(0)},
			Messages: []Message{
				{Ordinal: 0, Role: "user", Content: "start", Dialogue: "start", DialogueProjected: true,
					SourceUUID: "u0", Timestamp: keepAllProbeAt(0)},
				{Ordinal: 1, Role: "assistant", Content: "first", Dialogue: "first",
					DialogueProjected: true, SourceUUID: "a1", SourceParentUUID: "u0",
					Timestamp: keepAllProbeAt(1)},
				{Ordinal: 2, Role: "assistant", Content: "second", Dialogue: "second",
					DialogueProjected: true, SourceUUID: "a2", SourceParentUUID: "u0",
					Timestamp: keepAllProbeAt(2)},
				{Ordinal: 3, Role: "assistant", Content: "the last word", Dialogue: "the last word",
					DialogueProjected: true, SourceUUID: "a3", SourceParentUUID: parent,
					Timestamp: keepAllProbeAt(3)},
			},
		}
	}
	claudeForm := func(conversation Conversation) (string, error) {
		first, err := ConvertToClaudeTranscript(conversation, ClaudeTargetOptions{Now: keepAllProbeAt(0)})
		if err != nil {
			return "", err
		}
		second, err := ConvertToClaudeTranscript(conversation, ClaudeTargetOptions{Now: keepAllProbeAt(0)})
		if err != nil {
			return "", err
		}
		return keepAllCanonicalForm(TargetClaude, first.Data, second.Data)
	}
	openCodeForm := func(provider string) (string, error) {
		options := OpenCodeTargetOptions{
			CLIVersion: "probe", Provider: provider, Model: "probe-model", Agent: "probe-agent",
			ProviderDetail: "probe", Now: keepAllProbeAt(0),
		}
		first, err := ConvertToOpenCodeSession(source(""), options)
		if err != nil {
			return "", err
		}
		second, err := ConvertToOpenCodeSession(source(""), options)
		if err != nil {
			return "", err
		}
		return keepAllCanonicalForm(TargetOpenCode, first.Data, second.Data)
	}
	viaFirstParent, err := claudeForm(source("a1"))
	if err != nil {
		t.Fatalf("converting the document whose last turn hangs off a1: %v", err)
	}
	viaSecondParent, err := claudeForm(source("a2"))
	if err != nil {
		t.Fatalf("converting the document whose last turn hangs off a2: %v", err)
	}
	if viaFirstParent == viaSecondParent {
		t.Errorf("the canonical form is identical across a changed parent edge (%s): it cannot detect "+
			"one", viaFirstParent)
	}
	claudeRecordForm := func(first, rerun string) (string, error) {
		return keepAllCanonicalForm(TargetClaude, []byte(first+"\n"), []byte(rerun+"\n"))
	}
	viaFirstGhost, err := claudeRecordForm(
		`{"type":"message","uuid":"mint-a","parentUuid":"ghost-one"}`,
		`{"type":"message","uuid":"mint-b","parentUuid":"ghost-one"}`)
	if err != nil {
		t.Fatalf("canonicalising the dangling ghost-one reference: %v", err)
	}
	viaSecondGhost, err := claudeRecordForm(
		`{"type":"message","uuid":"mint-a","parentUuid":"ghost-two"}`,
		`{"type":"message","uuid":"mint-b","parentUuid":"ghost-two"}`)
	if err != nil {
		t.Fatalf("canonicalising the dangling ghost-two reference: %v", err)
	}
	if viaFirstGhost == viaSecondGhost {
		t.Errorf("the canonical form is identical across a changed dangling reference (%s): a value no "+
			"definition backs must stay verbatim", viaFirstGhost)
	}
	// A parent reference that differs between the two runs of one conversion is a form difference too:
	// it must not mint an alias of its own, or two conversions that each wrote a different dangling
	// parent -- and two that assigned a minted edge to a fresh value -- would canonicalise alike and
	// the comparison would certify a changed edge as unchanged.
	firstDifferingGhost, err := claudeRecordForm(
		`{"type":"message","uuid":"mint-a","parentUuid":"ghost-one"}`,
		`{"type":"message","uuid":"mint-b","parentUuid":"ghost-one-rerun"}`)
	if err != nil {
		t.Fatalf("canonicalising the first differing dangling reference: %v", err)
	}
	secondDifferingGhost, err := claudeRecordForm(
		`{"type":"message","uuid":"mint-a","parentUuid":"ghost-two"}`,
		`{"type":"message","uuid":"mint-b","parentUuid":"ghost-two-rerun"}`)
	if err != nil {
		t.Fatalf("canonicalising the second differing dangling reference: %v", err)
	}
	if firstDifferingGhost == secondDifferingGhost {
		t.Errorf("the canonical form is identical across two conversions that each wrote a different "+
			"dangling parent (%s): a parent reference differs and must not be aliased as if minted",
			firstDifferingGhost)
	}
	// A correspondence must be one-to-one on both sides: if the first run's mint-a and mint-b both pair
	// with the same rerun value, collapsing the two onto one alias maps a child hanging off mint-a and
	// one hanging off mint-b to the same bytes, and a changed parent edge would certify as unchanged.
	// The inconsistent correspondence is refused instead of canonicalised.
	collapsedRerun := `{"type":"message","uuid":"rerun-x","parentUuid":""}` + "\n" +
		`{"type":"message","uuid":"rerun-x","parentUuid":""}` + "\n" +
		`{"type":"message","uuid":"rerun-child","parentUuid":"rerun-x"}`
	for name, body := range map[string]string{
		"a child hanging off mint-a": `{"type":"message","uuid":"mint-a","parentUuid":""}` + "\n" +
			`{"type":"message","uuid":"mint-b","parentUuid":""}` + "\n" +
			`{"type":"message","uuid":"mint-child","parentUuid":"mint-a"}`,
		"a child hanging off mint-b": `{"type":"message","uuid":"mint-a","parentUuid":""}` + "\n" +
			`{"type":"message","uuid":"mint-b","parentUuid":""}` + "\n" +
			`{"type":"message","uuid":"mint-child","parentUuid":"mint-b"}`,
	} {
		if digest, err := claudeRecordForm(body, collapsedRerun); err == nil {
			t.Errorf("%s canonicalised as %s although two distinct first-run identifiers pair with one "+
				"rerun identifier: the correspondence is not one-to-one and must be refused", name, digest)
		}
	}
	// A recorded identifier the two runs of a pair agree on is a value the arms must keep verbatim:
	// minting every definition slot unconditionally would map both recorded spellings to one alias and
	// certify a changed recorded id as unchanged.
	recordedForm := func(uuid string) (string, error) {
		return claudeRecordForm(
			`{"type":"message","uuid":"`+uuid+`"}`,
			`{"type":"message","uuid":"`+uuid+`"}`)
	}
	firstRecorded, err := recordedForm("recorded-one")
	if err != nil {
		t.Fatalf("canonicalising the first recorded identifier: %v", err)
	}
	secondRecorded, err := recordedForm("recorded-two")
	if err != nil {
		t.Fatalf("canonicalising the second recorded identifier: %v", err)
	}
	if firstRecorded == secondRecorded {
		t.Errorf("the canonical form is identical across two unchanged-but-different recorded "+
			"identifiers (%s): only values the two runs disagree on are minted", firstRecorded)
	}
	// A value that merely looks like an identifier -- an `…ID` member standing outside the route's
	// schema -- is compared byte for byte, exactly like any other stable value: even a differing value
	// in such a member mints nothing, so two conversions whose unlisted member differs stay different.
	unlistedForm := func(first, rerun string) (string, error) {
		return claudeRecordForm(
			`{"type":"message","providerID":"`+first+`"}`,
			`{"type":"message","providerID":"`+rerun+`"}`)
	}
	firstUnlisted, err := unlistedForm("probe-provider", "probe-provider-rerun")
	if err != nil {
		t.Fatalf("canonicalising the first unlisted identifier-looking value: %v", err)
	}
	secondUnlisted, err := unlistedForm("other-provider", "other-provider-rerun")
	if err != nil {
		t.Fatalf("canonicalising the second unlisted identifier-looking value: %v", err)
	}
	if firstUnlisted == secondUnlisted {
		t.Errorf("the canonical form is identical across two unlisted identifier-looking values (%s): "+
			"a value outside the route's schema must stay verbatim", firstUnlisted)
	}
	// A raw tool argument's large integer is a value like any other: decoded as a float64,
	// 9007199254740992 and 9007199254740993 round to one value and a one-digit change in the argument
	// would preserve the digest.
	offsetForm := func(literal string) (string, error) {
		return keepAllCanonicalForm(TargetClaude,
			[]byte(`{"type":"message","tool_input":{"offset":`+literal+`}}`+"\n"),
			[]byte(`{"type":"message","tool_input":{"offset":`+literal+`}}`+"\n"))
	}
	firstOffset, err := offsetForm("9007199254740992")
	if err != nil {
		t.Fatalf("canonicalising the first large integer argument: %v", err)
	}
	secondOffset, err := offsetForm("9007199254740993")
	if err != nil {
		t.Fatalf("canonicalising the second large integer argument: %v", err)
	}
	if firstOffset == secondOffset {
		t.Errorf("the canonical form is identical across two distinct large integer arguments (%s): "+
			"numbers must stay their own literals, not float64", firstOffset)
	}
	// A preserved value spelled like the alias namespace must stay verbatim too: an alias that overlaps
	// it rewrites it, and a dangling reference to "#1" then canonicalises exactly like a reference to
	// each run's actual minted root -- the same bytes for a graph without the edge and one with it.
	danglingAlias, err := claudeRecordForm(
		`{"type":"message","uuid":"mint-root-a","parentUuid":""}`+"\n"+
			`{"type":"message","uuid":"mint-child-a","parentUuid":"#1"}`,
		`{"type":"message","uuid":"mint-root-b","parentUuid":""}`+"\n"+
			`{"type":"message","uuid":"mint-child-b","parentUuid":"#1"}`)
	if err != nil {
		t.Fatalf("canonicalising the alias-spelled dangling reference: %v", err)
	}
	realEdge, err := claudeRecordForm(
		`{"type":"message","uuid":"mint-root-a","parentUuid":""}`+"\n"+
			`{"type":"message","uuid":"mint-child-a","parentUuid":"mint-root-a"}`,
		`{"type":"message","uuid":"mint-root-b","parentUuid":""}`+"\n"+
			`{"type":"message","uuid":"mint-child-b","parentUuid":"mint-root-b"}`)
	if err != nil {
		t.Fatalf("canonicalising the reference to each run's minted root: %v", err)
	}
	if danglingAlias == realEdge {
		t.Errorf("the canonical form is identical across a dangling reference and a real parent edge "+
			"(%s): an alias must not collide with a preserved value", danglingAlias)
	}
	viaFirstProvider, err := openCodeForm("probe-provider")
	if err != nil {
		t.Fatalf("converting with the probe provider: %v", err)
	}
	viaSecondProvider, err := openCodeForm("other-provider")
	if err != nil {
		t.Fatalf("converting with another provider: %v", err)
	}
	if viaFirstProvider == viaSecondProvider {
		t.Errorf("the canonical form is identical across a changed stable value (%s): a same-length "+
			"provider name must stay verbatim", viaFirstProvider)
	}
	repeated, err := claudeForm(source("a1"))
	if err != nil {
		t.Fatalf("converting the a1 document again: %v", err)
	}
	if repeated != viaFirstParent {
		t.Errorf("two conversions of one document canonicalise differently (%s and %s): the comparator "+
			"leaks a minted identity", viaFirstParent, repeated)
	}
}

// TestKeepAllCanonicalisationRefusesMalformedFraming pins the decoder the receipts rest on: exactly one
// non-null JSON object per line -- or, for the OpenCode import document, one non-null object in the whole
// document -- with nothing but whitespace after it, every record line terminated by a line feed and no
// blank line standing in for a missing record. A single Decode would accept the first value and leave a
// second unread, a skipped blank line or an unterminated final record would leave the digest of the
// clean transcript unchanged, and decoding `null` into a map succeeds with a nil map: each is a framing
// difference the comparison must see.
func TestKeepAllCanonicalisationRefusesMalformedFraming(t *testing.T) {
	record := []byte(`{"type":"message","id":"a","parentId":""}` + "\n")
	malformed := []struct {
		name string
		data []byte
	}{
		{"a second object follows the record on its line", []byte(`{"type":"message","id":"a","parentId":""} {}` + "\n")},
		{"a record that is not an object", []byte(`[1,2]` + "\n")},
		{"bytes after the record are not JSON", []byte(`{"type":"message","id":"a"} not-json` + "\n")},
		{"a record spelled null", []byte(`null` + "\n")},
	}
	for _, route := range Targets() {
		for _, tc := range malformed {
			if digest, err := keepAllCanonicalForm(route, tc.data, tc.data); err == nil {
				t.Errorf("%s: %s canonicalised as %s, want a refusal", route, tc.name, digest)
			}
		}
	}
	clean, err := keepAllCanonicalForm(TargetPi, record, record)
	if err != nil {
		t.Fatalf("canonicalising the clean Pi record: %v", err)
	}
	trailing := append(append([]byte(nil), record[:len(record)-1]...), []byte(" {}\n")...)
	if digest, err := keepAllCanonicalForm(TargetPi, trailing, trailing); err == nil && digest == clean {
		t.Errorf("appending an object to a Pi record left its canonical digest unchanged (%s)", digest)
	}

	// A transcript's framing is part of what the receipt covers: the same two decoded records with the
	// final line feed dropped, replaced by a space, moved into a blank line between them, or followed by
	// a trailing blank line are not the clean transcript, and none may canonicalise to its digest.
	cleanLines := []byte(`{"type":"message","id":"a","parentId":""}` + "\n" +
		`{"type":"message","id":"b","parentId":"a"}` + "\n")
	reframed := map[string][]byte{
		"the final line feed dropped": []byte(`{"type":"message","id":"a","parentId":""}` + "\n" +
			`{"type":"message","id":"b","parentId":"a"}`),
		"the final line feed replaced by a space": []byte(`{"type":"message","id":"a","parentId":""}` +
			"\n" + `{"type":"message","id":"b","parentId":"a"}` + " "),
		"the final line feed moved into a blank line between the records": []byte(
			`{"type":"message","id":"a","parentId":""}` + "\n\n" +
				`{"type":"message","id":"b","parentId":"a"}`),
		"a trailing blank line after the last record": []byte(`{"type":"message","id":"a","parentId":""}` +
			"\n" + `{"type":"message","id":"b","parentId":"a"}` + "\n\n"),
	}
	for _, route := range []string{TargetClaude, TargetCodex, TargetPi, TargetOMP} {
		cleanDigest, err := keepAllCanonicalForm(route, cleanLines, cleanLines)
		if err != nil {
			t.Fatalf("%s: canonicalising the clean two-record transcript: %v", route, err)
		}
		for name, data := range reframed {
			digest, err := keepAllCanonicalForm(route, data, data)
			if err == nil && digest == cleanDigest {
				t.Errorf("%s: %s left the canonical digest of the clean transcript unchanged (%s)",
					route, name, digest)
			}
		}
	}
}

// keepAllCollectDifferingPaths walks two conversions of one input in parallel and records every leaf
// path whose value differs, for the schema-coverage check's failure message.
func keepAllCollectDifferingPaths(value, counterpart any, path []keepAllJSONStep, uncovered *[]string, schema keepAllSchema) {
	switch typed := value.(type) {
	case []any:
		mirrored, _ := counterpart.([]any)
		for index, member := range typed {
			var mirror any
			if index < len(mirrored) {
				mirror = mirrored[index]
			}
			keepAllCollectDifferingPaths(member, mirror, keepAllChild(path, keepAllElement), uncovered, schema)
		}
	case map[string]any:
		mirrored, _ := counterpart.(map[string]any)
		for _, key := range sortedStringKeys(typed) {
			keepAllCollectDifferingPaths(typed[key], mirrored[key], keepAllChild(path, keepAllMember(key)), uncovered, schema)
		}
	case string:
		other, isText := counterpart.(string)
		if !isText || other != typed {
			if !keepAllMatchesAny(path, schema.definitions) && !keepAllMatchesAny(path, schema.references) {
				*uncovered = append(*uncovered, keepAllPathString(path)+" ("+typed+")")
			}
		}
	}
}

func keepAllPathString(path []keepAllJSONStep) string {
	var builder strings.Builder
	for _, step := range path {
		if step.index {
			builder.WriteString("[]")
			continue
		}
		builder.WriteString(".")
		builder.WriteString(step.key)
	}
	if builder.Len() == 0 {
		return "."
	}
	return builder.String()
}

// TestKeepAllSchemasCoverEveryMintedValueInTheProbe pins the explicit schema tables against the probe's
// own conversions: every leaf that differs between two conversions of one input must stand in a slot
// the route's schema names -- a definition or a reference -- so no identity a writer mints can travel
// outside the table, where a comparison could neither normalise it between two runs of one input nor
// keep it a difference between two inputs. A writer that starts minting in a new place fails here until
// the route's table names it.
func TestKeepAllSchemasCoverEveryMintedValueInTheProbe(t *testing.T) {
	for label, run := range keepAllProbeTargets(t) {
		route, _, ok := strings.Cut(label, "/")
		if !ok {
			t.Fatalf("probe label %q names no route", label)
		}
		schema, known := keepAllSchemas()[route]
		if !known {
			t.Fatalf("%s: no identifier schema is declared for the route", label)
		}
		values, err := keepAllTargetValues(route, run.target.Data)
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		again, err := keepAllTargetValues(route, run.rerun.Data)
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		var uncovered []string
		for index, value := range values {
			var mirror any
			if index < len(again) {
				mirror = again[index]
			}
			keepAllCollectDifferingPaths(value, mirror, nil, &uncovered, schema)
		}
		if len(uncovered) > 0 {
			sort.Strings(uncovered)
			t.Errorf("%s: %d differing path(s) stand outside the route's schema: %s",
				label, len(uncovered), strings.Join(uncovered, ", "))
		}
	}
}

// TestZZProbe0009b prints the receipts the cross-revision comparison uses. It is skipped unless
// CCC_0009B_PROBE is set: the probe is evidence machinery, run by hand on the before worktree and this
// tree (docs/evidence/0009b-probe/), not part of the gate's own claims.
func TestZZProbe0009b(t *testing.T) {
	if os.Getenv("CCC_0009B_PROBE") == "" {
		t.Skip("set CCC_0009B_PROBE=1 to print the keep-all receipts (docs/evidence/0009b-probe)")
	}
	runs := keepAllProbeTargets(t)
	for _, label := range sortedStringKeys(runs) {
		route, _, ok := strings.Cut(label, "/")
		if !ok {
			t.Fatalf("probe label %q names no route", label)
		}
		run := runs[label]
		digest, err := keepAllCanonicalForm(route, run.target.Data, run.rerun.Data)
		if err != nil {
			t.Fatalf("canonicalising %s: %v", label, err)
		}
		fmt.Printf("PROBE-CANON %s: sha256=%s bytes=%d\n", label, digest, len(run.target.Data))
		var rows []string
		for _, loss := range run.target.Losses {
			if loss.Count > 0 {
				rows = append(rows, fmt.Sprintf("%s=%d", loss.Category, loss.Count))
			}
		}
		sort.Strings(rows)
		fmt.Printf("PROBE-CARRIED %s: %+v\n", label, run.target.Carried)
		fmt.Printf("PROBE-LOSS %s: [%s]\n", label, strings.Join(rows, " "))
	}
}
