package ccc

import (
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
// produced for that conversion -- today's direct conversion, canonicalised by keepAllCanonicalForm.
// They were recorded by running this file's probe on the base revision (docs/evidence/0009b-probe/);
// TestKeepAllConversionsMatchTheBeforeArmReceipts re-derives each conversion here and compares.
var keepAllBeforeArmReceipts = map[string]string{
	"claude/fixture-claude":        "0d10e5a66d23b4ff0064ee1ca4cb765ad24410d021a13f4ad0c56177f6f3c56c",
	"claude/fixture-codex":         "5fb6f4cc90e02efa0ecda97dc3b273b0ec7c2dbb19ea66dc59b1aecef2ad2a47",
	"claude/fixture-pi":            "bcc269612e12bc6f0ce67fe5da242bcfd829eac200c4d9453db5e072b4a3a52d",
	"claude/synthetic-branching":   "ff1a10b77a7cc95545b78e05e8240da2873e0d8fb7586b0c3806c5f8853e7fd6",
	"claude/synthetic-linear":      "fce14b62f244a7a9bc7594a7f53a556e2b08c5a9587effc1ba0f9a083f487601",
	"claude/synthetic-projected":   "778c66a4e9ac1f1c759ed710423f75f9fcb250b1d8da6b805797d7111aa5e12c",
	"codex/fixture-claude":         "550af042d954d9886df97ab515475fdc7d40ed4fd741fd94b4726f416681b2e5",
	"codex/fixture-codex":          "91163e47863473a020e311ed768595b5a56d3343e579bf64372b975d4630c88f",
	"codex/fixture-pi":             "aac3bff729af4b66d9d268cbc3565fd6369782970e0f852a975d1b16385b42be",
	"codex/synthetic-branching":    "7b852dc6ea4430d137a7fab5b9c676963e8aebfb32ea185c41e770463d4d5c62",
	"codex/synthetic-linear":       "a7b00de7537a3be051019189f8c1e1710647a8e8bb27dde32d3b8bb417ac3ab6",
	"codex/synthetic-projected":    "323de224e41b346eefcf941f8ee5c538c8463b6f5ee154dd6d4909777f39ae4b",
	"omp/fixture-claude":           "c3877897ef7a37a2131676b6e5a9c3fd628635bb6705cb7ea7e0d475a1e59dec",
	"omp/fixture-codex":            "b9c28cd0442114bfcc106283afbd0acb2f861fc10d2c7a80881fbf3c14096b25",
	"omp/fixture-pi":               "ad4a3c8a3324c51d2b8d6578376030ffe269394bbdaefc7dadfa2487d3eabb04",
	"omp/synthetic-branching":      "a5ed1f0aa18ff00fef57d1dcf284c3728e3ae4754f7c991b17f1c112bb705468",
	"omp/synthetic-linear":         "e47622b8085e9a550506c52d1b125a7e21a010249e1e2bf243270ac85f93579a",
	"omp/synthetic-projected":      "9266e237723ea600dbe2c6d7188853b03a522b2e4a4667ca6c3f791732c28abf",
	"opencode/fixture-claude":      "c7e04028f05249ba2cac62f8b58ff35eb6be070fb8009c171c6835fe34d221c5",
	"opencode/fixture-codex":       "88c440d23f535e2a10e0017917cf0f8e60d9ff3a0ba8fd5251498196a300dd58",
	"opencode/fixture-pi":          "5269d77e62f36dd511111c5138182bbd353e16664f8c5ed600bf00f6d4d413c0",
	"opencode/synthetic-branching": "db7ff648ade7c0780738f0045cad70db95831857822ddf2a67f646343d463984",
	"opencode/synthetic-linear":    "3f1f655c9d972b87c6ae4d8beb0bdaf6c40a9fd45d72f6919069bde6848c36c0",
	"opencode/synthetic-projected": "d24488dd997e655fc158adcde532b50f84094fb995b722f938e05ecc4ab52092",
	"pi/fixture-claude":            "5eccdbf01f445b86f3081e486727790d72077d807e75eccad90c3e87a30174ab",
	"pi/fixture-codex":             "6816e2113acb57bf460eb189e76a193e8ce375a82293faa2d2a756a2fca7c620",
	"pi/fixture-pi":                "44d264a481066f72f34cfb0ce936caeca3673fbdba83b37857ec82fd41ea598b",
	"pi/synthetic-branching":       "265836d86fb7fce518531654cd97ca3e1b620db1f3c7b1502e55955660eedc11",
	"pi/synthetic-linear":          "c44125c8a795b406e64f2ef4744719bc1f0bf7e806b198e1a89004936ad5a501",
	"pi/synthetic-projected":       "22fa57f27a38a3c8f8a510399694181f76adc6b19bd4ebf71cb1b67eb12989d8",
}

// keepAllIdentifierKey answers whether one JSON member's name is an identifier slot: the name, with
// `_`/`-` removed and case folded, ends with `id`. Every identifier a target writer mints or carries
// travels under such a name (id, uuid, parentUuid, parentId, sessionId, turn_id, call_id, …), which is
// all the canonicaliser needs -- it never has to know a format's vocabulary beyond that.
func keepAllIdentifierKey(name string) bool {
	normalized := strings.ToLower(strings.NewReplacer("_", "", "-", "").Replace(name))
	return strings.HasSuffix(normalized, "id")
}

// keepAllCanonicalForm answers the structural form of one route's target bytes: every minted identifier
// is replaced by a positional alias (first appearance order among identifier slots, deterministic), and
// every occurrence of a defined identifier's value -- a reference, or the same value inside a string --
// becomes its alias. Two conversions of one input therefore canonicalise alike although their fresh
// identities differ, while a changed parent edge names a different definition and turns the form
// different: a normalisation that maps two different parents to one placeholder does not.
func keepAllCanonicalForm(route string, data []byte) (string, error) {
	values, err := keepAllTargetValues(route, data)
	if err != nil {
		return "", err
	}
	aliases := map[string]string{}
	for _, value := range values {
		keepAllCollectIdentifiers(value, aliases)
	}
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

// keepAllTargetValues decodes one route's target bytes: a JSONL transcript as its lines, and the
// OpenCode import document as one document (it is one JSON object, not a line per record).
func keepAllTargetValues(route string, data []byte) ([]any, error) {
	if route == TargetOpenCode {
		var document any
		if err := json.Unmarshal(data, &document); err != nil {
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
		if err := json.Unmarshal([]byte(line), &value); err != nil {
			return nil, fmt.Errorf("line %d is not JSON: %w", lineIndex+1, err)
		}
		values = append(values, value)
	}
	return values, nil
}

func keepAllCollectIdentifiers(value any, aliases map[string]string) {
	switch typed := value.(type) {
	case []any:
		for _, member := range typed {
			keepAllCollectIdentifiers(member, aliases)
		}
	case map[string]any:
		for _, key := range sortedStringKeys(typed) {
			member := typed[key]
			if keepAllIdentifierKey(key) {
				if text, ok := member.(string); ok && text != "" {
					if _, seen := aliases[text]; !seen {
						aliases[text] = fmt.Sprintf("#%d", len(aliases)+1)
					}
				}
			}
			keepAllCollectIdentifiers(member, aliases)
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

// keepAllProbeReceipts converts every document on every route and answers its structural receipt.
func keepAllProbeReceipts(t *testing.T) map[string]string {
	t.Helper()
	documents := keepAllProbeDocuments(t)
	documentNames := sortedStringKeys(documents)
	routeNames := append([]string(nil), Targets()...)
	sort.Strings(routeNames)
	receipts := make(map[string]string, len(documentNames)*len(routeNames))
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
			digest, err := keepAllCanonicalForm(routeName, target.Data)
			if err != nil {
				t.Fatalf("canonicalising %s/%s: %v", routeName, documentName, err)
			}
			receipts[routeName+"/"+documentName] = digest
		}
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

// TestKeepAllComparatorDetectsAChangedParentEdge pins the comparator the receipts rest on: changing one
// parent edge of a synthetic Claude target turns the canonical form different, while two conversions of
// the unchanged document -- fresh identities every run -- canonicalise alike. A comparator that dropped
// or merged identifiers would pass the second arm and fail the first.
func TestKeepAllComparatorDetectsAChangedParentEdge(t *testing.T) {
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
	convert := func(conversation Conversation) (string, error) {
		transcript, err := ConvertToClaudeTranscript(conversation, ClaudeTargetOptions{
			Now: keepAllProbeAt(0),
		})
		if err != nil {
			return "", err
		}
		return keepAllCanonicalForm(TargetClaude, transcript.Data)
	}
	viaFirstParent, err := convert(source("a1"))
	if err != nil {
		t.Fatalf("converting the document whose last turn hangs off a1: %v", err)
	}
	viaSecondParent, err := convert(source("a2"))
	if err != nil {
		t.Fatalf("converting the document whose last turn hangs off a2: %v", err)
	}
	if viaFirstParent == viaSecondParent {
		t.Errorf("the canonical form is identical across a changed parent edge (%s): it cannot detect "+
			"one", viaFirstParent)
	}
	repeated, err := convert(source("a1"))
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
	documents := keepAllProbeDocuments(t)
	documentNames := sortedStringKeys(documents)
	routeNames := append([]string(nil), Targets()...)
	sort.Strings(routeNames)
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
			digest, err := keepAllCanonicalForm(routeName, target.Data)
			if err != nil {
				t.Fatalf("canonicalising %s/%s: %v", routeName, documentName, err)
			}
			fmt.Printf("PROBE-CANON %s/%s: sha256=%s bytes=%d\n",
				routeName, documentName, digest, len(target.Data))
			var rows []string
			for _, loss := range target.Losses {
				if loss.Count > 0 {
					rows = append(rows, fmt.Sprintf("%s=%d", loss.Category, loss.Count))
				}
			}
			sort.Strings(rows)
			fmt.Printf("PROBE-CARRIED %s/%s: %+v\n", routeName, documentName, target.Carried)
			fmt.Printf("PROBE-LOSS %s/%s: [%s]\n", routeName, documentName, strings.Join(rows, " "))
		}
	}
}
