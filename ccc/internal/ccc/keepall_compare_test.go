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
	"claude/fixture-claude":        "e476bb6e0543243b249c2184ab11c7e3fdae92876ef333983f98cbd847ae3e08",
	"claude/fixture-codex":         "b49e1c27a6aacca4ed48e3540f9910ee80c0beb88a0d755239806fffa23ac28a",
	"claude/fixture-pi":            "3e70fd3fec3c61d381117d22865d75f09f35b48d058547b76d201caa37fa3506",
	"claude/synthetic-branching":   "03f261731938ea635c16952ed0f5343bc39cd29559b50387ba9b2390ce3a1513",
	"claude/synthetic-linear":      "71f12223b3bccac3d22881fc2821f7f77a5312170336e969ed66ac3cb1b88257",
	"claude/synthetic-projected":   "9accf51b3f3d11b97bda034d35f85d44862a08d3e6261e24031ece3b6ba1ecb2",
	"codex/fixture-claude":         "dded3fe0402b52609643f8f0c60ed8a42f2eb27e9029b0c7810cfbf4ae900a15",
	"codex/fixture-codex":          "b4ce4357da671d5690512b2f1fcb34cc2e726a19ae8f05988b27a5e3f12e0d15",
	"codex/fixture-pi":             "cceb7260365658b8b568c39142c5691abffa8dec3719d39ab7939657c8407fb2",
	"codex/synthetic-branching":    "bc117d24478a71031f80beef1d030a8696f9201c08ae4ca7d04e9eb2490c5831",
	"codex/synthetic-linear":       "3b7d9f4bfee1aad5a853fdf90350192fd2244a46ca70a765bffdafe13ec5cb90",
	"codex/synthetic-projected":    "36c451ef522903c71811efc88c17fb7a822cff94b30a83f97a786e4654ca7c2b",
	"omp/fixture-claude":           "3df5cd21f201dbb08c64cacc725243802f14accca1d510c31b299047252ea808",
	"omp/fixture-codex":            "ac70e2cc531166902dfdbfb443448219f09a1b9645b1bb778a19b85b70855096",
	"omp/fixture-pi":               "f89a34450704406b34275a7a37b3ad688cd7886114fbf9e0da6341bfa88d1525",
	"omp/synthetic-branching":      "45af6e8306ddf3e5ff1a4667736102c303e41da19bbb25e1642052da9f7bdc38",
	"omp/synthetic-linear":         "2f4a73b8e4dde7f603095b53817ee6ef59bd9b62afc22c86ce8ac8a4876b160c",
	"omp/synthetic-projected":      "54da564a77891d7921c7defb7fcd32ad4fb00b505e6ba10ea87e7c835c4e83e5",
	"opencode/fixture-claude":      "e3be6b6fc1208ebb92d141b8d3b6f8203fb65ce133bff05ad8f617cdeaa7f7be",
	"opencode/fixture-codex":       "90d9d3e33802e5fdcdc6ecf79a83558b55f0b2f48a2f9ac99b177be573c744bb",
	"opencode/fixture-pi":          "ab6a2866a3f79bb5c04b5616266c12b9c1f768cf1c76ae864b4dd9cae25bfee5",
	"opencode/synthetic-branching": "9f99bc5c78ae2726eb52133c50df3c19d2c9708124876c455f050b6d3996c9d4",
	"opencode/synthetic-linear":    "5e7ab30d4c0ec382553309dad1ad13a2a46d80ec992ab6f6cd5be8a8b40644da",
	"opencode/synthetic-projected": "703b1ec4d039c43433ec172e57d525c2c1369267e192917e61c56c864ba74e43",
	"pi/fixture-claude":            "5bd2b3c9c32d537a02e2501b3ca7d917106d0cde4435fbb6c11329384854cd78",
	"pi/fixture-codex":             "e2e89977a0cc03d392ad2002de443b7a1047200aa500c13a0e279874c0a89ee3",
	"pi/fixture-pi":                "4ffc05df54e2afdc840b759d7780431f5e330becada44e7814a4c540d6081904",
	"pi/synthetic-branching":       "080673f19fd7631ac03889a93b381a172bea7aaa522b7c50cb8a9254c23bc842",
	"pi/synthetic-linear":          "448a3a59054b29bf8283c9b8f204d076bf52e80bee73759693080472beb04500",
	"pi/synthetic-projected":       "39535fb8ae2b4c1776b8ef497183c6bcb4e748f4aadaba24fdd2221fdd4cd37a",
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

// keepAllJSONPattern is one schema slot: the path to the member, the identity kind the slot defines or
// references, plus -- where a member name alone does not say what the slot is because two record kinds
// share it -- the member whose recorded value selects this pattern. A Codex `payload.call_id` defines,
// on a function_call record, the call the writer minted or carried, and references it on a
// function_call_output record; the record's own `payload.type` selects which. A pattern whose kindPath
// is nil holds on every record.
type keepAllJSONPattern struct {
	path keepAllJSONPath
	// identity names what values in this slot are: a definition slot mints values of this kind, and a
	// reference slot names a value such a definition minted. The correspondence is keyed by
	// (identity, value), so a reference resolves only through a definition of its own kind -- a
	// dangling parent whose spelling happens to equal the run's own session id is not the session it
	// names, and stays a difference.
	identity string
	// kindPath and kindValue are the record's own member (a chain of members from the record's root)
	// whose recorded value selects this pattern, and the value that selects it.
	kindPath  keepAllJSONPath
	kindValue string
}

// keepAllSchema is one route's explicit table of the slots its writer mints identities in
// (definitions) and the slots that reference such an identity (references), as paths relative to one
// record -- or, for the OpenCode import document, to the whole document. A definition slot whose value
// differs between two conversions of one input is an identifier the writer minted fresh and is
// canonicalised one-to-one; a reference slot is rewritten only where its value names a minted
// definition of the reference's own identity kind and never mints itself, so a changed or dangling edge
// stays a difference. The table is the comparator's whole knowledge of a format's vocabulary: a value
// that merely looks like an id but stands outside these paths, or a reference value no definition of
// its kind minted, is compared byte for byte.
type keepAllSchema struct {
	definitions []keepAllJSONPattern
	references  []keepAllJSONPattern
}

func keepAllSchemas() map[string]keepAllSchema {
	// The Pi-family writers share one entry, block and message vocabulary (pi_wire.go's piEntry,
	// piContentBlock and piMessage marshalling, which OMP writes too). The header line's own `id` names
	// the session, not a tree entry (piSessionHeader), so it takes the session identity kind: a
	// `parentId` spelled like the header id is dangling and must never resolve through it.
	piFamily := keepAllSchema{
		definitions: []keepAllJSONPattern{
			{path: keepAllJSONPath{keepAllMember("id")}, identity: "session",
				kindPath: keepAllJSONPath{keepAllMember("type")}, kindValue: piEntrySession},
			{path: keepAllJSONPath{keepAllMember("id")}, identity: "entry"},
			{path: keepAllJSONPath{keepAllMember("message"), keepAllMember("content"), keepAllElement, keepAllMember("id")}, identity: "call"},
		},
		references: []keepAllJSONPattern{
			{path: keepAllJSONPath{keepAllMember("parentId")}, identity: "entry"},
			{path: keepAllJSONPath{keepAllMember("firstKeptEntryId")}, identity: "entry"},
			{path: keepAllJSONPath{keepAllMember("message"), keepAllMember("toolCallId")}, identity: "call"},
		},
	}
	// A Codex rollout's pairing key is defined by the call record and only referenced by its output
	// record (codexFunctionCallPayload and codexFunctionCallOutputPayload share `call_id`).
	codexCallID := keepAllJSONPath{keepAllMember("payload"), keepAllMember("call_id")}
	codexPayloadType := keepAllJSONPath{keepAllMember("payload"), keepAllMember("type")}
	return map[string]keepAllSchema{
		TargetClaude: {
			definitions: []keepAllJSONPattern{
				{path: keepAllJSONPath{keepAllMember("sessionId")}, identity: "session"},
				{path: keepAllJSONPath{keepAllMember("uuid")}, identity: "record"},
				{path: keepAllJSONPath{keepAllMember("message"), keepAllMember("id")}, identity: "message"},
				{path: keepAllJSONPath{keepAllMember("message"), keepAllMember("content"), keepAllElement, keepAllMember("id")}, identity: "call"},
			},
			references: []keepAllJSONPattern{
				{path: keepAllJSONPath{keepAllMember("parentUuid")}, identity: "record"},
				{path: keepAllJSONPath{keepAllMember("message"), keepAllMember("content"), keepAllElement, keepAllMember("tool_use_id")}, identity: "call"},
			},
		},
		TargetCodex: {
			definitions: []keepAllJSONPattern{
				{path: keepAllJSONPath{keepAllMember("payload"), keepAllMember("id")}, identity: "session"},
				{path: keepAllJSONPath{keepAllMember("payload"), keepAllMember("turn_id")}, identity: "turn"},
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
				{path: keepAllJSONPath{keepAllMember("info"), keepAllMember("id")}, identity: "session"},
				{path: keepAllJSONPath{keepAllMember("messages"), keepAllElement, keepAllMember("id")}, identity: "message"},
				{path: keepAllJSONPath{keepAllMember("messages"), keepAllElement, keepAllMember("content"), keepAllElement, keepAllMember("id")}, identity: "part"},
			},
		},
		// A DeepSeek Harness log mints the session id, one message id per user/assistant/tool record,
		// and (only where the source recorded none) a call id. The call id is written both on the
		// assistant block that requests the call and on the log-only `tool/call` event, so it is a
		// definition in two slots of one kind; a `tool/result` only references it.
		TargetDSH: {
			definitions: []keepAllJSONPattern{
				{path: keepAllJSONPath{keepAllMember("id")}, identity: "session",
					kindPath: keepAllJSONPath{keepAllMember("type")}, kindValue: "session"},
				{path: keepAllJSONPath{keepAllMember("data"), keepAllMember("id")}, identity: "message"},
				{path: keepAllJSONPath{keepAllMember("data"), keepAllMember("message"), keepAllMember("id")}, identity: "message"},
				{path: keepAllJSONPath{keepAllMember("data"), keepAllMember("callId")}, identity: "call"},
				{path: keepAllJSONPath{keepAllMember("data"), keepAllMember("message"), keepAllMember("content"), keepAllElement, keepAllMember("id")}, identity: "call"},
			},
			references: []keepAllJSONPattern{
				{path: keepAllJSONPath{keepAllMember("data"), keepAllMember("message"), keepAllMember("source"), keepAllMember("callId")}, identity: "call"},
				{path: keepAllJSONPath{keepAllMember("data"), keepAllMember("message"), keepAllMember("content"), keepAllElement, keepAllMember("toolCallId")}, identity: "call"},
			},
		},
		// A Copilot CLI event mints its own record id and the session id (on the start record), and each
		// assistant record mints its message id; `parentId` references the record before it. A call id
		// is written where the source recorded one and only referenced by its completion, so this
		// writer never mints one.
		TargetCopilot: {
			definitions: []keepAllJSONPattern{
				{path: keepAllJSONPath{keepAllMember("data"), keepAllMember("sessionId")}, identity: "session",
					kindPath: keepAllJSONPath{keepAllMember("type")}, kindValue: copilotSessionStartRecord},
				{path: keepAllJSONPath{keepAllMember("id")}, identity: "record"},
				{path: keepAllJSONPath{keepAllMember("data"), keepAllMember("messageId")}, identity: "message"},
				{path: keepAllJSONPath{keepAllMember("data"), keepAllMember("toolRequests"), keepAllElement,
					keepAllMember("toolCallId")}, identity: "call"},
			},
			references: []keepAllJSONPattern{
				{path: keepAllJSONPath{keepAllMember("parentId")}, identity: "record"},
				{path: keepAllJSONPath{keepAllMember("data"), keepAllMember("toolCallId")}, identity: "call"},
			},
		},
	}
}

// keepAllSchemaForRecord answers the schema whose kind-scoped patterns hold for one decoded record (or,
// for the OpenCode import document, the document itself): a pattern with no kind always holds, a
// pattern whose kindPath the record's own value satisfies holds, and a pattern whose kind the record
// does not state is dropped. Dropping is the conservative direction: a member the record cannot be
// shown to define is never minted, so a difference in it can never be canonicalised away.
func keepAllSchemaForRecord(schema keepAllSchema, root any) keepAllSchema {
	keep := func(patterns []keepAllJSONPattern) []keepAllJSONPattern {
		var kept []keepAllJSONPattern
		for _, pattern := range patterns {
			if pattern.kindPath == nil || keepAllKindValue(root, pattern.kindPath) == pattern.kindValue {
				kept = append(kept, pattern)
			}
		}
		return kept
	}
	return keepAllSchema{definitions: keep(schema.definitions), references: keep(schema.references)}
}

// keepAllKindValue answers the string one decoded record holds at one kind path -- a chain of members
// from the record's root -- or "" where no such string is there.
func keepAllKindValue(root any, path keepAllJSONPath) string {
	current := root
	for _, step := range path {
		if step.index {
			return ""
		}
		object, ok := current.(map[string]any)
		if !ok {
			return ""
		}
		current = object[step.key]
	}
	text, _ := current.(string)
	return text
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

func keepAllMatchesAny(path []keepAllJSONStep, patterns []keepAllJSONPattern) bool {
	for _, pattern := range patterns {
		if keepAllPathMatches(path, pattern.path) {
			return true
		}
	}
	return false
}

// keepAllPatternMatching answers the first pattern in declaration order whose path matches, and whether
// one was found: the pattern carries the identity kind a slot defines or references, which keys the
// correspondence.
func keepAllPatternMatching(path []keepAllJSONStep, patterns []keepAllJSONPattern) (keepAllJSONPattern, bool) {
	for _, pattern := range patterns {
		if keepAllPathMatches(path, pattern.path) {
			return pattern, true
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

// keepAllAliases is the canonicaliser's one-to-one map between the two runs' minted values: the alias
// each pair of fresh identities is rewritten to, and the run-owned value each alias was minted from. The
// map is keyed by (identity kind, value), so a reference resolves only through a definition of its own
// kind: a dangling parent spelled like the run's own session id is not the session it appears to name. A
// correspondence that is not one-to-one -- one run's value paired with two of the other's, or the other
// way round -- is a conflict: canonicalising it would map two distinct identities onto one alias, so a
// changed edge between them would certify as unchanged, and the comparison refuses instead.
type keepAllAliases struct {
	pairs     []keepAllAliasPair
	first     map[keepAllAliasKey]int
	second    map[keepAllAliasKey]int
	conflicts []string
}

// keepAllAliasKey names one run's side of a correspondence: the identity kind the value was minted as,
// and the value itself.
type keepAllAliasKey struct {
	identity string
	value    string
}

type keepAllAliasPair struct {
	first  string
	second string
	alias  string
}

func newKeepAllAliases() *keepAllAliases {
	return &keepAllAliases{first: map[keepAllAliasKey]int{}, second: map[keepAllAliasKey]int{}}
}

// register binds one minted value from each run to one alias, reusing the pair (or the run's own value)
// an earlier occurrence registered: a value repeated across records of one kind is one identity, and a
// value only one run holds is still minted, so its absence on the other side stays a difference rather
// than becoming an equality. A correspondence that would give either side more than one partner is
// recorded as a conflict, and err refuses the comparison: two distinct first-run values paired with one
// second-run value (or the reverse) must not collapse onto one alias.
func (a *keepAllAliases) register(identity, first, second string, hasSecond bool) {
	firstKey := keepAllAliasKey{identity: identity, value: first}
	firstIndex, firstSeen := a.first[firstKey]
	if !hasSecond {
		if !firstSeen {
			a.first[firstKey] = len(a.pairs)
			a.pairs = append(a.pairs, keepAllAliasPair{first: first})
		}
		return
	}
	secondKey := keepAllAliasKey{identity: identity, value: second}
	secondIndex, secondSeen := a.second[secondKey]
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
		a.second[secondKey] = firstIndex
	case secondSeen:
		if bound := a.pairs[secondIndex].first; bound != "" && bound != first {
			a.conflict(first, second)
			return
		}
		a.pairs[secondIndex].first = first
		a.first[firstKey] = secondIndex
	default:
		index := len(a.pairs)
		a.pairs = append(a.pairs, keepAllAliasPair{first: first, second: second})
		a.first[firstKey] = index
		a.second[secondKey] = index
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
// record -- stays verbatim, so changing one changes the form. Every byte outside the replaced literals
// is kept as the run wrote it: whitespace, member order and every value the schema does not name travel
// verbatim, so a change there is a form difference too. Both runs are canonicalised under the same
// one-to-one correspondence and must agree byte for byte: a reference that differs between the two runs
// of one conversion is not a minted identity but a nondeterministic conversion, refused rather than
// digested as the first run's alone.
func keepAllCanonicalForm(route string, data, rerun []byte) (string, error) {
	schema, known := keepAllSchemas()[route]
	if !known {
		return "", fmt.Errorf("no identifier schema is declared for route %q", route)
	}
	// A DeepSeek Harness log is a Zstandard container: the comparison's byte-preserving rewrite runs
	// over the decompressed lines, and the digest therefore covers the logical log rather than the
	// container's framing. The writer's own tests pin the frames (header alone in the first frame).
	if route == TargetDSH {
		plain, err := dshDecompressLog(data)
		if err != nil {
			return "", fmt.Errorf("decompressing %s: %w", route, err)
		}
		plainRerun, err := dshDecompressLog(rerun)
		if err != nil {
			return "", fmt.Errorf("decompressing %s: the rerun: %w", route, err)
		}
		data, rerun = plain, plainRerun
	}
	values, err := keepAllDecodedValues(route, data)
	if err != nil {
		return "", err
	}
	again, err := keepAllDecodedValues(route, rerun)
	if err != nil {
		return "", fmt.Errorf("canonicalising %s: the rerun: %w", route, err)
	}
	aliases := newKeepAllAliases()
	keepAllCollectMintedIdentifiers(values, again, schema, aliases)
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
		return "", fmt.Errorf("canonicalising %s: the rerun: %w", route, err)
	}
	if !bytes.Equal(canonical, rerunCanonical) {
		return "", fmt.Errorf("canonicalising %s: the two runs' bytes differ outside the minted identifiers", route)
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}

// keepAllCollectMintedIdentifiers walks the two conversions of one input in parallel -- array by
// index, object by sorted key -- and registers, in first-appearance order, every value standing in one
// of the route schema's definition slots that differs between the runs: that is an identifier the
// writer minted fresh, under the identity kind its own slot declares. A slot whose counterpart the
// rerun does not hold is read conservatively as differing, which turns the two arms' forms apart rather
// than hiding the difference. A value in a reference slot is never registered here: whether it names a
// minted definition of the reference's own kind is decided by the alias lookup at rewrite time, never by
// the value's own difference.
func keepAllCollectMintedIdentifiers(values, again []any, schema keepAllSchema, aliases *keepAllAliases) {
	for index, value := range values {
		var counterpart any
		if index < len(again) {
			counterpart = again[index]
		}
		keepAllCollectMintedValue(value, counterpart, nil, keepAllSchemaForRecord(schema, value), aliases)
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
			if definition, matched := keepAllPatternMatching(child, schema.definitions); matched {
				if text, ok := member.(string); ok && text != "" {
					other, isText := mirrored[key].(string)
					if !isText || other == "" || other != text {
						aliases.register(definition.identity, text, other, isText && other != "")
					}
				}
			}
			keepAllCollectMintedValue(member, mirrored[key], child, schema, aliases)
		}
	}
}

// keepAllReplacement is one identifier literal's byte span and the alias that replaces it.
type keepAllReplacement struct {
	start int
	end   int
	alias string
}

// keepAllRewriteIdentifierBytes answers one run's bytes with every schema-slot string literal whose
// decoded value the correspondence minted for this run's side replaced by that identifier's alias, and
// every other byte preserved: the byte-preserving half of the canonical form, so whitespace, member
// order and the complement of the schema's spans travel into the receipt verbatim. `roots` is the same
// run's decoded record list (keepAllTargetValues' answer for these bytes), one per top-level value, so
// each record's kind-scoped patterns are resolved exactly as the collect pass resolved them. `rerun`
// selects the side of the correspondence (the target run's own minted values or the rerun's); the
// framing and the values were validated by keepAllTargetValues before this walk, which only locates
// literals.
func keepAllRewriteIdentifierBytes(data []byte, roots []any, schema keepAllSchema, aliases *keepAllAliases, rerun bool) ([]byte, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var spans []keepAllReplacement
	for index := 0; ; index++ {
		before := decoder.InputOffset()
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		var root any
		if index < len(roots) {
			root = roots[index]
		}
		if err := keepAllWalkValue(decoder, data, before, token, nil, keepAllSchemaForRecord(schema, root), aliases, rerun, &spans); err != nil {
			return nil, err
		}
	}
	return keepAllSpliceAliases(data, spans), nil
}

// keepAllWalkValue walks one JSON value -- `token` is its first token, read at `before` -- recording
// every string literal standing at a schema slot the correspondence minted for this run.
func keepAllWalkValue(decoder *json.Decoder, data []byte, before int64, token json.Token, path []keepAllJSONStep, schema keepAllSchema, aliases *keepAllAliases, rerun bool, spans *[]keepAllReplacement) error {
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
					return fmt.Errorf("an object key is not a string")
				}
				member := keepAllChild(path, keepAllMember(name))
				valueStart := decoder.InputOffset()
				value, err := decoder.Token()
				if err != nil {
					return err
				}
				if err := keepAllWalkValue(decoder, data, valueStart, value, member, schema, aliases, rerun, spans); err != nil {
					return err
				}
			}
			_, err := decoder.Token()
			return err
		case '[':
			for decoder.More() {
				valueStart := decoder.InputOffset()
				value, err := decoder.Token()
				if err != nil {
					return err
				}
				if err := keepAllWalkValue(decoder, data, valueStart, value, keepAllChild(path, keepAllElement), schema, aliases, rerun, spans); err != nil {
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
			return fmt.Errorf("the string token %q has no opening quote in its own bytes", typed)
		}
		*spans = append(*spans, keepAllReplacement{start: int(before) + offset, end: int(after), alias: alias})
		return nil
	default:
		return nil
	}
}

// keepAllSpliceAliases answers data with every recorded literal span replaced by its alias, every other
// byte kept as the run wrote it.
func keepAllSpliceAliases(data []byte, spans []keepAllReplacement) []byte {
	output := make([]byte, 0, len(data))
	cursor := 0
	for _, span := range spans {
		output = append(output, data[cursor:span.start]...)
		output = append(output, '"')
		output = append(output, span.alias...)
		output = append(output, '"')
		cursor = span.end
	}
	return append(output, data[cursor:]...)
}

// keepAllAliasedValue answers the alias one decoded string value's literal is replaced by, where the
// route schema names the string's slot and the value is one the correspondence minted for this run's
// side: `rerun` selects the rerun's own minted values, so each run's references to its own minted
// identities are rewritten under the one correspondence. The lookup is keyed by the matched pattern's
// identity kind beside the value, so a definition of another kind -- or a value neither run minted --
// travels verbatim.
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
	index, minted := indexed[keepAllAliasKey{identity: pattern.identity, value: text}]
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
// own literals (json.Decoder.UseNumber) because the record may carry a literal outside float64's range --
// a legitimate tool argument the byte pass preserves verbatim -- and refusing it as malformed framing
// would refuse a record the writer wrote.
func keepAllTargetValues(route string, data []byte) ([]any, error) {
	if route == TargetDSH {
		plain, err := dshDecompressLog(data)
		if err != nil {
			return nil, fmt.Errorf("the DeepSeek Harness log is not a readable Zstandard container: %w", err)
		}
		return keepAllDecodedValues(route, plain)
	}
	return keepAllDecodedValues(route, data)
}

// keepAllDecodedValues decodes bytes that are already in the route's logical form: the canonical form
// walk decompresses a DSH container once and then works on its plaintext lines.
func keepAllDecodedValues(route string, data []byte) ([]any, error) {
	if route == TargetOpenCode {
		document, err := keepAllDecodeObject(data)
		if err != nil {
			return nil, fmt.Errorf("the OpenCode document is not one JSON object: %w", err)
		}
		return []any{document}, nil
	}
	return keepAllDecodeTranscriptLines(data)
}

// keepAllDecodeTranscriptLines decodes one line-terminated JSONL transcript.
func keepAllDecodeTranscriptLines(data []byte) ([]any, error) {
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
		if routesAddedAfterTheBeforeArm[route] {
			continue
		}
		digest, err := keepAllCanonicalForm(route, run.target.Data, run.rerun.Data)
		if err != nil {
			t.Fatalf("canonicalising %s: %v", label, err)
		}
		receipts[label] = digest
	}
	return receipts
}

// routesAddedAfterTheBeforeArm names routes whose writer did not exist when the 0009b before arm was
// recorded. They have no before-arm receipt -- a receipt this build wrote today would not be a before
// arm -- and their own conversion is pinned by their route tests and by the schema-coverage check
// below, which walks every probe document on every current route.
var routesAddedAfterTheBeforeArm = map[string]bool{TargetDSH: true, TargetCopilot: true}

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
		route, _, _ := strings.Cut(label, "/")
		if routesAddedAfterTheBeforeArm[route] {
			if _, recorded := keepAllBeforeArmReceipts[label]; recorded {
				t.Errorf("%s: a before-arm receipt exists for a route added after the arm", label)
			}
			continue
		}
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
// identifier both runs agree on, a Codex function_call_output whose call_id differs between the runs
// (the member defines the call on the function_call record and only references it on the output, so an
// output value no definition backs must never mint an alias), a changed value in an identifier-looking
// member outside the route's schema, a one-digit change in a large integer tool argument, and a literal
// outside float64's range each turn the canonical form different or refuse it, while two conversions of
// one unchanged document, fresh minted identities in each, canonicalise alike. A comparator that
// aliased every identifier-looking member regardless of the schema, that minted aliases from references
// as if they were definitions, that minted values the runs agree on, that digested only the first run,
// or that re-marshalled the decoded records instead of preserving their bytes would keep one of the
// change arms equal, refuse one it must not, or accept one it must refuse -- and fail its check.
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
	// A parent reference that differs between the two runs of one conversion must not mint an alias of
	// its own: the two runs' bytes then disagree outside the minted identifiers and the comparison
	// refuses, rather than certifying a changed edge as unchanged. (Under that aliasing both runs would
	// agree and a receipt would be emitted -- the mutation this arm catches.)
	for name, pair := range map[string][2]string{
		"a differing dangling parent": {
			`{"type":"message","uuid":"mint-a","parentUuid":"ghost-one"}`,
			`{"type":"message","uuid":"mint-b","parentUuid":"ghost-one-rerun"}`,
		},
		"a differing dangling parent on the other spelling": {
			`{"type":"message","uuid":"mint-a","parentUuid":"ghost-two"}`,
			`{"type":"message","uuid":"mint-b","parentUuid":"ghost-two-rerun"}`,
		},
	} {
		if digest, err := claudeRecordForm(pair[0], pair[1]); err == nil {
			t.Errorf("%s canonicalised as %s although the runs' parent references differ: a reference "+
				"the correspondence did not mint must not be aliased as if minted", name, digest)
		}
	}
	// A reference resolves only through a definition of its own identity kind: a dangling parent whose
	// spelling happens to equal the run's own session id must not be rewritten through the sessionId
	// alias. Under one value-keyed correspondence both runs' parents canonicalise to the session's
	// alias and the changed dangling parent certifies as unchanged -- the mutation this arm catches.
	if digest, err := claudeRecordForm(
		`{"sessionId":"session-one","uuid":"root","parentUuid":"session-one"}`,
		`{"sessionId":"session-two","uuid":"root","parentUuid":"session-two"}`); err == nil {
		t.Errorf("a dangling parent spelled like the run's own session id canonicalised as %s: a "+
			"reference must not resolve through a definition of another identity kind", digest)
	}
	// The same cross-kind rule on the Pi family's own vocabulary: the header line names the session
	// (pi_wire.go's piSessionHeader), not a tree entry, so a `parentId` spelled like each run's own
	// header id is a dangling reference. Under a schema that classifies every top-level `id` -- header
	// included -- as an entry definition, both runs' dangling parents canonicalise through the header
	// pair onto one alias and the changed reference certifies as unchanged -- the mutation this arm
	// catches for both routes the family writes. The controls come first, so the refusal below is about
	// the cross-kind spelling and not about parent references in general.
	piRecords := func(headerID, entryID, parentID string) []byte {
		return []byte(`{"type":"session","version":3,"id":"` + headerID + `","timestamp":"2026-05-05T10:00:00.000Z","cwd":"/work/project"}` + "\n" +
			`{"type":"message","id":"` + entryID + `","parentId":"` + parentID + `","timestamp":"2026-05-05T10:00:01.000Z","message":{"role":"user","content":[{"type":"text","text":"start"}],"timestamp":1750000000000}}` + "\n")
	}
	for _, route := range []string{TargetPi, TargetOMP} {
		if _, err := keepAllCanonicalForm(route, piRecords("session-one", "entry-one", "entry-one"),
			piRecords("session-two", "entry-two", "entry-two")); err != nil {
			t.Fatalf("%s: canonicalising the pair whose parent names each run's own minted tree entry: %v", route, err)
		}
		if _, err := keepAllCanonicalForm(route, piRecords("session-one", "entry-one", "carried-entry"),
			piRecords("session-two", "entry-two", "carried-entry")); err != nil {
			t.Fatalf("%s: canonicalising the pair whose parent names a recorded entry both runs agree on: %v", route, err)
		}
		if digest, err := keepAllCanonicalForm(route, piRecords("session-one", "entry-one", "session-one"),
			piRecords("session-two", "entry-two", "session-two")); err == nil {
			t.Errorf("%s: a dangling parent spelled like each run's own session header id canonicalised as "+
				"%s: a reference must not resolve through a definition of another identity kind", route, digest)
		}
	}
	// Both runs' references participate: the rerun supplies the minted correspondence and is
	// canonicalised under it too, so a rerun whose child hangs off a different minted parent than the
	// target's is refused instead of digested as the target's own form. The corresponding pair is the
	// control the wrong pairs are read against.
	targetLines := `{"type":"message","uuid":"mint-a","parentUuid":""}` + "\n" +
		`{"type":"message","uuid":"mint-b","parentUuid":""}` + "\n" +
		`{"type":"message","uuid":"mint-child","parentUuid":"mint-a"}`
	correspondingRerun := `{"type":"message","uuid":"rerun-a","parentUuid":""}` + "\n" +
		`{"type":"message","uuid":"rerun-b","parentUuid":""}` + "\n" +
		`{"type":"message","uuid":"rerun-child","parentUuid":"rerun-a"}`
	if _, err := claudeRecordForm(targetLines, correspondingRerun); err != nil {
		t.Fatalf("canonicalising the pair whose minted parent edges correspond: %v", err)
	}
	for name, pair := range map[string][2]string{
		"the rerun's child hangs off the other minted parent": {targetLines,
			`{"type":"message","uuid":"rerun-a","parentUuid":""}` + "\n" +
				`{"type":"message","uuid":"rerun-b","parentUuid":""}` + "\n" +
				`{"type":"message","uuid":"rerun-child","parentUuid":"rerun-b"}`},
		"the target's child hangs off the other minted parent": {
			`{"type":"message","uuid":"mint-a","parentUuid":""}` + "\n" +
				`{"type":"message","uuid":"mint-b","parentUuid":""}` + "\n" +
				`{"type":"message","uuid":"mint-child","parentUuid":"mint-b"}`,
			correspondingRerun},
	} {
		if digest, err := claudeRecordForm(pair[0], pair[1]); err == nil {
			t.Errorf("%s canonicalised as %s although the runs' minted parent edges differ: the rerun's "+
				"reference must not be dropped from the comparison", name, digest)
		}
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
	// A Codex rollout shares one member name between a call's definition and its output's reference:
	// the function_call record's `call_id` is the call the writer minted or carried, and the
	// function_call_output record's `call_id` names it, selected by each record's own `payload.type`.
	// Under a schema that reads the output as a second definition, a *dangling* output reference that
	// differs between the two runs registers as a minted pair -- both spellings then canonicalise to
	// one alias and a changed reference certifies as unchanged. The controls come first: an output
	// naming each run's own minted call canonicalises, and an output naming the same recorded call in
	// both runs does too, so the refusal below is about the difference and not about output references
	// in general.
	codexRecords := func(records ...string) []byte { return []byte(strings.Join(records, "\n") + "\n") }
	codexCall := func(callID string) string {
		return `{"timestamp":"2026-05-05T10:00:00Z","type":"response_item","payload":` +
			`{"type":"function_call","name":"Bash","arguments":"{}","call_id":"` + callID + `"}}`
	}
	codexOutput := func(callID string) string {
		return `{"timestamp":"2026-05-05T10:00:01Z","type":"response_item","payload":` +
			`{"type":"function_call_output","call_id":"` + callID + `","output":"ok"}}`
	}
	codexForm := func(first, rerun []byte) (string, error) {
		return keepAllCanonicalForm(TargetCodex, first, rerun)
	}
	if _, err := codexForm(
		codexRecords(codexCall("call_ccc_a"), codexOutput("call_ccc_a")),
		codexRecords(codexCall("call_ccc_b"), codexOutput("call_ccc_b")),
	); err != nil {
		t.Fatalf("canonicalising the Codex pair whose output references each run's own minted call: %v", err)
	}
	stableReference := codexRecords(codexCall("call_recorded"), codexOutput("call_recorded"))
	if _, err := codexForm(stableReference, stableReference); err != nil {
		t.Fatalf("canonicalising the Codex pair whose output references a recorded call both runs agree on: %v", err)
	}
	if digest, err := codexForm(
		codexRecords(codexCall("call_recorded"), codexOutput("ghost-one")),
		codexRecords(codexCall("call_recorded"), codexOutput("ghost-two")),
	); err == nil {
		t.Errorf("a Codex pair whose output references differ canonicalised as %s: a "+
			"function_call_output's call_id references the call's own definition and must never mint an "+
			"alias for its own value", digest)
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
	// schema -- mints nothing, exactly like any other unlisted value: two conversions whose unlisted
	// member differs stay different and two runs whose unlisted member differs are refused, never
	// canonicalised onto one alias.
	firstUnlisted, err := claudeRecordForm(
		`{"type":"message","providerID":"probe-provider"}`,
		`{"type":"message","providerID":"probe-provider"}`)
	if err != nil {
		t.Fatalf("canonicalising the first unlisted identifier-looking value: %v", err)
	}
	secondUnlisted, err := claudeRecordForm(
		`{"type":"message","providerID":"other-provider"}`,
		`{"type":"message","providerID":"other-provider"}`)
	if err != nil {
		t.Fatalf("canonicalising the second unlisted identifier-looking value: %v", err)
	}
	if firstUnlisted == secondUnlisted {
		t.Errorf("the canonical form is identical across two unlisted identifier-looking values (%s): "+
			"a value outside the route's schema must stay verbatim", firstUnlisted)
	}
	if digest, err := claudeRecordForm(
		`{"type":"message","providerID":"probe-provider"}`,
		`{"type":"message","providerID":"probe-provider-rerun"}`); err == nil {
		t.Errorf("an unlisted identifier-looking member whose two runs differ canonicalised as %s: a "+
			"value outside the route's schema must never be aliased as if minted", digest)
	}
	// The bytes outside the schema's identifier spans travel verbatim: a raw tool argument's number, a
	// record's whitespace, its member order, and a fixed-width title slot's trailing bytes each stay
	// what the writer wrote, so two conversions differing only there stay different -- a form that
	// re-marshalled the decoded records would round the large integer, erase the whitespace and the
	// padding, and sort the members onto one digest. A literal outside float64's range is a legitimate
	// tool argument too: the decoded pass must accept it (UseNumber) rather than refuse the record the
	// writer wrote.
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
			"a number literal must stay the writer's own bytes, never a float64", firstOffset)
	}
	firstHuge, err := offsetForm("1e999")
	if err != nil {
		t.Fatalf("canonicalising an out-of-float64-range number literal: %v", err)
	}
	secondHuge, err := offsetForm("1e998")
	if err != nil {
		t.Fatalf("canonicalising the second out-of-range literal: %v", err)
	}
	if firstHuge == secondHuge {
		t.Errorf("the canonical form is identical across two distinct out-of-range number literals (%s): "+
			"a literal outside float64's range must stay verbatim", firstHuge)
	}
	spaced, err := claudeRecordForm(
		`{"type": "message", "uuid": "stable"}`,
		`{"type": "message", "uuid": "stable"}`)
	if err != nil {
		t.Fatalf("canonicalising the spaced record: %v", err)
	}
	compact, err := claudeRecordForm(
		`{"type":"message","uuid":"stable"}`,
		`{"type":"message","uuid":"stable"}`)
	if err != nil {
		t.Fatalf("canonicalising the compact record: %v", err)
	}
	if spaced == compact {
		t.Errorf("the canonical form is identical across two records differing in whitespace (%s): the "+
			"writer's own bytes outside the identifier spans must be preserved", spaced)
	}
	ordered, err := claudeRecordForm(
		`{"type":"message","uuid":"stable","extra":"one"}`,
		`{"type":"message","uuid":"stable","extra":"one"}`)
	if err != nil {
		t.Fatalf("canonicalising the ordered record: %v", err)
	}
	swapped, err := claudeRecordForm(
		`{"type":"message","extra":"one","uuid":"stable"}`,
		`{"type":"message","extra":"one","uuid":"stable"}`)
	if err != nil {
		t.Fatalf("canonicalising the member-swapped record: %v", err)
	}
	if ordered == swapped {
		t.Errorf("the canonical form is identical across two records differing in member order (%s): "+
			"the writer's own bytes outside the identifier spans must be preserved", ordered)
	}
	ompRecordForm := func(record string) (string, error) {
		return keepAllCanonicalForm(TargetOMP, []byte(record+"\n"), []byte(record+"\n"))
	}
	titleRecord := `{"type":"title","v":1,"title":"","updatedAt":"2026-05-05T10:00:00.000Z","pad":""}`
	padded, err := ompRecordForm(titleRecord)
	if err != nil {
		t.Fatalf("canonicalising the OMP title record: %v", err)
	}
	repadded, err := ompRecordForm(titleRecord + " ")
	if err != nil {
		t.Fatalf("canonicalising the OMP title record with a byte added to the slot: %v", err)
	}
	if padded == repadded {
		t.Errorf("the canonical form is identical across two OMP title records whose fixed-width slots "+
			"differ by one byte (%s): the slot's bytes outside the identifier spans must be preserved",
			padded)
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
// second unread, a skipped blank line or an unterminated final record would be canonicalised rather than
// refused, and decoding `null` into a map succeeds with a nil map: each is a framing difference the
// comparison must refuse or see.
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
		// A blank line standing where a record belongs, and a final record no line feed terminates, are
		// malformed framing the comparison refuses *as such*: the digest would see the extra or missing
		// bytes anyway, so only a missing refusal turns these red.
		for name, data := range map[string][]byte{
			"a blank line between two terminated records": []byte(`{"type":"message","id":"a","parentId":""}` +
				"\n\n" + `{"type":"message","id":"b","parentId":"a"}` + "\n"),
			"a final record no line feed terminates": []byte(`{"type":"message","id":"a","parentId":""}` +
				"\n" + `{"type":"message","id":"b","parentId":"a"}` + " "),
		} {
			if digest, err := keepAllCanonicalForm(route, data, data); err == nil {
				t.Errorf("%s: %s canonicalised as %s, want a refusal", route, name, digest)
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
			keepAllCollectDifferingPaths(value, mirror, nil, &uncovered, keepAllSchemaForRecord(schema, value))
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
