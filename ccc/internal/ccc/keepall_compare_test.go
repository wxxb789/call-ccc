package ccc

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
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

// keepAllIdentifierKey answers whether one JSON member's name is an identifier slot: the name, with
// `_`/`-` removed and case folded, ends with `id`. Every identifier a target writer mints or carries
// travels under such a name (id, uuid, parentUuid, parentId, sessionId, turn_id, call_id, …), which is
// all the canonicaliser needs -- it never has to know a format's vocabulary beyond that.
func keepAllIdentifierKey(name string) bool {
	normalized := strings.ToLower(strings.NewReplacer("_", "", "-", "").Replace(name))
	return strings.HasSuffix(normalized, "id")
}

// keepAllReferenceKey answers whether one identifier slot names a parent edge rather than an identity
// of its own: a `parent…` slot (parentUuid, parentId, parent_id) points at a record defined elsewhere.
// A reference value that differs between the two runs is no proof of a fresh mint: two conversions that
// each wrote a *different dangling* parent would otherwise canonicalise alike, hiding exactly the
// parent-edge change the comparison exists to catch. A reference is therefore never minted as an alias
// of its own; it is rewritten only by matching an alias a definition elsewhere minted.
func keepAllReferenceKey(name string) bool {
	normalized := strings.ToLower(strings.NewReplacer("_", "", "-", "").Replace(name))
	return strings.HasPrefix(normalized, "parent")
}

// keepAllCanonicalForm answers the structural form of one route's target bytes against a second
// conversion of the same input: a string in an identifier slot that defines an identity
// (keepAllIdentifierKey, not keepAllReferenceKey) and differs between the two runs is an identifier the
// writer minted fresh (a turn identity, a session id, …) and is replaced, at every occurrence as a
// whole string, by a positional alias assigned in first-appearance order. Every value
// the two runs agree on -- the probe's fixed provider/model names, the source's own recorded ids, a
// parent edge naming a stable record -- stays verbatim, so changing one changes the form; a differing
// value in a parent-reference slot mints nothing and travels verbatim unless it references a minted
// definition, and a dangling reference that differed between two runs is therefore a form difference
// rather than an alias. The comparison normalises only writer-minted values, one-to-one, never a value
// the arms are supposed to agree on. An alias is reserved out of the preserved values' namespace
// (keepAllReserveAliases), so a preserved string that merely spells an alias is not rewritten into one.
func keepAllCanonicalForm(route string, data, rerun []byte) (string, error) {
	values, err := keepAllTargetValues(route, data)
	if err != nil {
		return "", err
	}
	again, err := keepAllTargetValues(route, rerun)
	if err != nil {
		return "", fmt.Errorf("canonicalising %s: the rerun: %w", route, err)
	}
	aliases := map[string]string{}
	keepAllCollectMintedIdentifiers(values, again, aliases)
	keepAllReserveAliases(values, aliases)
	for index, value := range values {
		values[index] = keepAllRewriteIdentifiers(value, aliases)
	}
	canonical, err := json.Marshal(values)
	if err != nil {
		return "", fmt.Errorf("canonicalising %s: %w", route, err)
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}

// keepAllCollectMintedIdentifiers walks the two conversions of one input in parallel -- array by
// index, object by sorted key -- and records, in first-appearance order, every identifier the writer
// minted: a non-empty string in an identifier slot that defines one (keepAllIdentifierKey and not
// keepAllReferenceKey) and differs between the runs. A position whose counterpart the rerun does not
// hold (a structural difference between two runs of one input) is read conservatively as differing,
// which turns the two arms' forms apart rather than hiding the difference. A differing value in a
// reference slot mints nothing: it is a parent edge, and whether it references a minted definition is
// decided by the alias lookup at rewrite time, never by the value's own difference.
func keepAllCollectMintedIdentifiers(values, again []any, aliases map[string]string) {
	for index, value := range values {
		var counterpart any
		if index < len(again) {
			counterpart = again[index]
		}
		keepAllCollectMintedValue(value, counterpart, aliases)
	}
}

func keepAllCollectMintedValue(value, counterpart any, aliases map[string]string) {
	switch typed := value.(type) {
	case []any:
		mirrored, _ := counterpart.([]any)
		for index, member := range typed {
			var mirror any
			if index < len(mirrored) {
				mirror = mirrored[index]
			}
			keepAllCollectMintedValue(member, mirror, aliases)
		}
	case map[string]any:
		mirrored, _ := counterpart.(map[string]any)
		for _, key := range sortedStringKeys(typed) {
			member := typed[key]
			if keepAllIdentifierKey(key) && !keepAllReferenceKey(key) {
				if text, ok := member.(string); ok && text != "" {
					if other, ok := mirrored[key].(string); !ok || other != text {
						if _, seen := aliases[text]; !seen {
							aliases[text] = fmt.Sprintf("#%d", len(aliases)+1)
						}
					}
				}
			}
			keepAllCollectMintedValue(member, mirrored[key], aliases)
		}
	}
}

// keepAllReserveAliases moves every alias out of the namespace of the values the two runs are
// canonicalised against: the first run's non-empty strings that are not themselves minted identifiers
// stay verbatim, so an alias equal to one of them would rewrite a value the comparison must preserve --
// a dangling reference spelled "#1" and a reference to each run's own minted root would then
// canonicalise alike. A colliding candidate is extended with the alias marker until no preserved value
// and no earlier alias holds it; that terminates because the preserved set is finite and extending keeps
// the candidates pairwise distinct.
func keepAllReserveAliases(values []any, aliases map[string]string) {
	preserved := map[string]struct{}{}
	keepAllCollectPreservedStrings(values, aliases, preserved)
	used := make(map[string]struct{}, len(aliases))
	for _, minted := range sortedStringKeys(aliases) {
		candidate := aliases[minted]
		for {
			_, kept := preserved[candidate]
			_, taken := used[candidate]
			if !kept && !taken {
				break
			}
			candidate = "#" + candidate
		}
		aliases[minted] = candidate
		used[candidate] = struct{}{}
	}
}

// keepAllCollectPreservedStrings collects every string of the canonicalised run that stays verbatim: a
// string that is not a minted identifier's own text is preserved, wherever it stands, because
// keepAllRewriteIdentifiers rewrites every whole-string occurrence of an alias -- not only the
// identifier slots.
func keepAllCollectPreservedStrings(value any, aliases map[string]string, preserved map[string]struct{}) {
	switch typed := value.(type) {
	case []any:
		for _, member := range typed {
			keepAllCollectPreservedStrings(member, aliases, preserved)
		}
	case map[string]any:
		for _, member := range typed {
			keepAllCollectPreservedStrings(member, aliases, preserved)
		}
	case string:
		if _, minted := aliases[typed]; !minted {
			preserved[typed] = struct{}{}
		}
	}
}

func keepAllRewriteIdentifiers(value any, aliases map[string]string) any {
	switch typed := value.(type) {
	case []any:
		for index, member := range typed {
			typed[index] = keepAllRewriteIdentifiers(member, aliases)
		}
		return typed
	case map[string]any:
		for key, member := range typed {
			typed[key] = keepAllRewriteIdentifiers(member, aliases)
		}
		return typed
	case string:
		if alias, ok := aliases[typed]; ok {
			return alias
		}
		return typed
	default:
		return value
	}
}

// keepAllTargetValues decodes one route's target bytes: a JSONL transcript as its lines, and the
// OpenCode import document as one document (it is one JSON object, not a line per record). Numbers are
// decoded as their own literals (json.Decoder.UseNumber): decoding into float64 would round two
// distinct large integers of equal byte length onto one value, and a changed raw tool argument would
// then canonicalise -- and digest -- as unchanged.
func keepAllTargetValues(route string, data []byte) ([]any, error) {
	decode := func(value any, input []byte) error {
		decoder := json.NewDecoder(bytes.NewReader(input))
		decoder.UseNumber()
		return decoder.Decode(value)
	}
	if route == TargetOpenCode {
		var document any
		if err := decode(&document, data); err != nil {
			return nil, fmt.Errorf("the OpenCode document is not JSON: %w", err)
		}
		return []any{document}, nil
	}
	var values []any
	for lineIndex, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var value any
		if err := decode(&value, []byte(line)); err != nil {
			return nil, fmt.Errorf("line %d is not JSON: %w", lineIndex+1, err)
		}
		values = append(values, value)
	}
	return values, nil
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

// keepAllProbeConvert runs one document through one route's conversion entry. On this tree that is the
// keep-all pass plus the writer (the binding is what route.Convert receives); on the before worktree the
// same call -- with the pass's argument substituted out of the copied probe, as the evidence records --
// is today's direct conversion.
func keepAllProbeConvert(route targetRoute, conversation Conversation) (convertedTarget, error) {
	return route.Convert(conversation, keepAll(conversation), targetConvertInput{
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
// on: a changed parent edge, a changed dangling parent (stable within a pair of runs and differing
// between them), a changed stable value -- the probe's fixed provider name, which travels under an
// identifier-ish key -- and a one-digit change in a large integer tool argument each turn the canonical
// form different, while two conversions of one unchanged document, fresh minted identities in each,
// canonicalise alike. A comparator that aliased every value under an identifier key, that minted
// aliases from parent references as if they were definitions, or that decoded numbers as float64 would
// keep one of the change arms equal and fail its check.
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
	viaFirstGhost, err := keepAllCanonicalForm(TargetClaude,
		[]byte(`{"type":"message","id":"mint-a","parentId":"ghost-one"}`+"\n"),
		[]byte(`{"type":"message","id":"mint-b","parentId":"ghost-one"}`+"\n"))
	if err != nil {
		t.Fatalf("canonicalising the dangling ghost-one reference: %v", err)
	}
	viaSecondGhost, err := keepAllCanonicalForm(TargetClaude,
		[]byte(`{"type":"message","id":"mint-a","parentId":"ghost-two"}`+"\n"),
		[]byte(`{"type":"message","id":"mint-b","parentId":"ghost-two"}`+"\n"))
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
	firstDifferingGhost, err := keepAllCanonicalForm(TargetClaude,
		[]byte(`{"type":"message","id":"mint-a","parentId":"ghost-one"}`+"\n"),
		[]byte(`{"type":"message","id":"mint-b","parentId":"ghost-one-rerun"}`+"\n"))
	if err != nil {
		t.Fatalf("canonicalising the first differing dangling reference: %v", err)
	}
	secondDifferingGhost, err := keepAllCanonicalForm(TargetClaude,
		[]byte(`{"type":"message","id":"mint-a","parentId":"ghost-two"}`+"\n"),
		[]byte(`{"type":"message","id":"mint-b","parentId":"ghost-two-rerun"}`+"\n"))
	if err != nil {
		t.Fatalf("canonicalising the second differing dangling reference: %v", err)
	}
	if firstDifferingGhost == secondDifferingGhost {
		t.Errorf("the canonical form is identical across two conversions that each wrote a different "+
			"dangling parent (%s): a parent reference differs and must not be aliased as if minted",
			firstDifferingGhost)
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
	danglingAlias, err := keepAllCanonicalForm(TargetClaude,
		[]byte(`{"type":"message","id":"mint-root-a","parentId":""}`+"\n"+
			`{"type":"message","id":"mint-child-a","parentId":"#1"}`+"\n"),
		[]byte(`{"type":"message","id":"mint-root-b","parentId":""}`+"\n"+
			`{"type":"message","id":"mint-child-b","parentId":"#1"}`+"\n"))
	if err != nil {
		t.Fatalf("canonicalising the alias-spelled dangling reference: %v", err)
	}
	realEdge, err := keepAllCanonicalForm(TargetClaude,
		[]byte(`{"type":"message","id":"mint-root-a","parentId":""}`+"\n"+
			`{"type":"message","id":"mint-child-a","parentId":"mint-root-a"}`+"\n"),
		[]byte(`{"type":"message","id":"mint-root-b","parentId":""}`+"\n"+
			`{"type":"message","id":"mint-child-b","parentId":"mint-root-b"}`+"\n"))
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
