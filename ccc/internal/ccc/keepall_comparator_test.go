package ccc

import (
	"strings"
	"testing"
)

func TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities(t *testing.T) {
	source := func(parent string) Conversation {
		return Conversation{
			Source: SourceIdentity{Provider: "claude", SessionID: "probe-source", Cwd: "/work/project", FileModified: keepAllProbeAt(0)},
			Messages: []Message{
				{Ordinal: 0, Role: "user", Content: "start", Dialogue: "start", DialogueProjected: true, SourceUUID: "u0", Timestamp: keepAllProbeAt(0)},
				{Ordinal: 1, Role: "assistant", Content: "first", Dialogue: "first", DialogueProjected: true, SourceUUID: "a1", SourceParentUUID: "u0", Timestamp: keepAllProbeAt(1)},
				{Ordinal: 2, Role: "assistant", Content: "second", Dialogue: "second", DialogueProjected: true, SourceUUID: "a2", SourceParentUUID: "u0", Timestamp: keepAllProbeAt(2)},
				{Ordinal: 3, Role: "assistant", Content: "the last word", Dialogue: "the last word", DialogueProjected: true, SourceUUID: "a3", SourceParentUUID: parent, Timestamp: keepAllProbeAt(3)},
			},
		}
	}
	mustForm := func(name, route string, first, rerun []byte) string {
		t.Helper()
		digest, err := keepAllCanonicalForm(route, first, rerun)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return digest
	}
	claudeForm := func(conv Conversation) string {
		t.Helper()
		first, err := ConvertToClaudeTranscript(conv, ClaudeTargetOptions{Now: keepAllProbeAt(0)})
		if err != nil {
			t.Fatalf("claude first: %v", err)
		}
		second, err := ConvertToClaudeTranscript(conv, ClaudeTargetOptions{Now: keepAllProbeAt(0)})
		if err != nil {
			t.Fatalf("claude second: %v", err)
		}
		return mustForm("claude", TargetClaude, first.Data, second.Data)
	}
	openCodeForm := func(provider string) string {
		t.Helper()
		opts := OpenCodeTargetOptions{
			CLIVersion: "probe", Provider: provider, Model: "probe-model",
			Agent: "probe-agent", ProviderDetail: "probe", Now: keepAllProbeAt(0),
		}
		first, err := ConvertToOpenCodeSession(source(""), opts)
		if err != nil {
			t.Fatalf("opencode first: %v", err)
		}
		second, err := ConvertToOpenCodeSession(source(""), opts)
		if err != nil {
			t.Fatalf("opencode second: %v", err)
		}
		return mustForm("opencode", TargetOpenCode, first.Data, second.Data)
	}
	claudeRec := func(first, rerun string) (string, error) {
		return keepAllCanonicalForm(TargetClaude, []byte(first+"\n"), []byte(rerun+"\n"))
	}

	viaA1 := claudeForm(source("a1"))
	if viaA2 := claudeForm(source("a2")); viaA1 == viaA2 {
		t.Errorf("canonical form identical across changed parent edge (%s)", viaA1)
	}
	if repeated := claudeForm(source("a1")); repeated != viaA1 {
		t.Errorf("repeated conversion canonicalised differently (%s vs %s)", viaA1, repeated)
	}
	if openCodeForm("probe-provider") == openCodeForm("other-provider") {
		t.Error("canonical form identical across changed OpenCode provider")
	}

	// Pairs of valid inputs that must produce distinct canonical digests.
	distinctPairs := []struct {
		name, route    string
		aFirst, aRerun string
		bFirst, bRerun string
	}{
		{
			"dangling parent ref", TargetClaude,
			`{"type":"message","uuid":"mint-a","parentUuid":"ghost-one"}`, `{"type":"message","uuid":"mint-b","parentUuid":"ghost-one"}`,
			`{"type":"message","uuid":"mint-a","parentUuid":"ghost-two"}`, `{"type":"message","uuid":"mint-b","parentUuid":"ghost-two"}`,
		},
		{
			"recorded identifier", TargetClaude,
			`{"type":"message","uuid":"recorded-one"}`, `{"type":"message","uuid":"recorded-one"}`,
			`{"type":"message","uuid":"recorded-two"}`, `{"type":"message","uuid":"recorded-two"}`,
		},
		{
			"unlisted id-looking field", TargetClaude,
			`{"type":"message","providerID":"probe-provider"}`, `{"type":"message","providerID":"probe-provider"}`,
			`{"type":"message","providerID":"other-provider"}`, `{"type":"message","providerID":"other-provider"}`,
		},
		{
			"large integer tool argument", TargetClaude,
			`{"type":"message","tool_input":{"offset":9007199254740992}}`, `{"type":"message","tool_input":{"offset":9007199254740992}}`,
			`{"type":"message","tool_input":{"offset":9007199254740993}}`, `{"type":"message","tool_input":{"offset":9007199254740993}}`,
		},
		{
			"out-of-float64 literal", TargetClaude,
			`{"type":"message","tool_input":{"offset":1e999}}`, `{"type":"message","tool_input":{"offset":1e999}}`,
			`{"type":"message","tool_input":{"offset":1e998}}`, `{"type":"message","tool_input":{"offset":1e998}}`,
		},
		{
			"whitespace", TargetClaude,
			`{"type": "message", "uuid": "stable"}`, `{"type": "message", "uuid": "stable"}`,
			`{"type":"message","uuid":"stable"}`, `{"type":"message","uuid":"stable"}`,
		},
		{
			"member order", TargetClaude,
			`{"type":"message","uuid":"stable","extra":"one"}`, `{"type":"message","uuid":"stable","extra":"one"}`,
			`{"type":"message","extra":"one","uuid":"stable"}`, `{"type":"message","extra":"one","uuid":"stable"}`,
		},
		{
			"OMP title slot padding", TargetOMP,
			`{"type":"title","v":1,"title":"","updatedAt":"2026-05-05T10:00:00.000Z","pad":""}`,
			`{"type":"title","v":1,"title":"","updatedAt":"2026-05-05T10:00:00.000Z","pad":""}`,
			`{"type":"title","v":1,"title":"","updatedAt":"2026-05-05T10:00:00.000Z","pad":""} `,
			`{"type":"title","v":1,"title":"","updatedAt":"2026-05-05T10:00:00.000Z","pad":""} `,
		},
		{
			"alias collision vs real parent edge", TargetClaude,
			`{"type":"message","uuid":"mint-root-a","parentUuid":""}` + "\n" + `{"type":"message","uuid":"mint-child-a","parentUuid":"#1"}`,
			`{"type":"message","uuid":"mint-root-b","parentUuid":""}` + "\n" + `{"type":"message","uuid":"mint-child-b","parentUuid":"#1"}`,
			`{"type":"message","uuid":"mint-root-a","parentUuid":""}` + "\n" + `{"type":"message","uuid":"mint-child-a","parentUuid":"mint-root-a"}`,
			`{"type":"message","uuid":"mint-root-b","parentUuid":""}` + "\n" + `{"type":"message","uuid":"mint-child-b","parentUuid":"mint-root-b"}`,
		},
	}
	for _, tc := range distinctPairs {
		da := mustForm(tc.name+" a", tc.route, []byte(tc.aFirst+"\n"), []byte(tc.aRerun+"\n"))
		db := mustForm(tc.name+" b", tc.route, []byte(tc.bFirst+"\n"), []byte(tc.bRerun+"\n"))
		if da == db {
			t.Errorf("%s: canonical forms collided (%s)", tc.name, da)
		}
	}

	// Controls that must canonicalise cleanly.
	targetLines := `{"type":"message","uuid":"mint-a","parentUuid":""}` + "\n" +
		`{"type":"message","uuid":"mint-b","parentUuid":""}` + "\n" +
		`{"type":"message","uuid":"mint-child","parentUuid":"mint-a"}`
	correspondingRerun := `{"type":"message","uuid":"rerun-a","parentUuid":""}` + "\n" +
		`{"type":"message","uuid":"rerun-b","parentUuid":""}` + "\n" +
		`{"type":"message","uuid":"rerun-child","parentUuid":"rerun-a"}`
	if _, err := claudeRec(targetLines, correspondingRerun); err != nil {
		t.Fatalf("corresponding minted parent edges failed: %v", err)
	}

	piRecords := func(headerID, entryID, parentID string) []byte {
		return []byte(`{"type":"session","version":3,"id":"` + headerID + `","timestamp":"2026-05-05T10:00:00.000Z","cwd":"/work/project"}` + "\n" +
			`{"type":"message","id":"` + entryID + `","parentId":"` + parentID + `","timestamp":"2026-05-05T10:00:01.000Z","message":{"role":"user","content":[{"type":"text","text":"start"}],"timestamp":1750000000000}}` + "\n")
	}
	for _, route := range []string{TargetPi, TargetOMP} {
		mustForm(route+" minted parent", route, piRecords("session-one", "entry-one", "entry-one"), piRecords("session-two", "entry-two", "entry-two"))
		mustForm(route+" carried parent", route, piRecords("session-one", "entry-one", "carried-entry"), piRecords("session-two", "entry-two", "carried-entry"))
		if digest, err := keepAllCanonicalForm(route, piRecords("session-one", "entry-one", "session-one"), piRecords("session-two", "entry-two", "session-two")); err == nil {
			t.Errorf("%s: cross-kind session->parent ref canonicalised as %s", route, digest)
		}
	}

	codexRecords := func(records ...string) []byte { return []byte(strings.Join(records, "\n") + "\n") }
	codexCall := func(id string) string {
		return `{"timestamp":"2026-05-05T10:00:00Z","type":"response_item","payload":{"type":"function_call","name":"Bash","arguments":"{}","call_id":"` + id + `"}}`
	}
	codexOut := func(id string) string {
		return `{"timestamp":"2026-05-05T10:00:01Z","type":"response_item","payload":{"type":"function_call_output","call_id":"` + id + `","output":"ok"}}`
	}
	mustForm("codex minted call", TargetCodex,
		codexRecords(codexCall("call_ccc_a"), codexOut("call_ccc_a")),
		codexRecords(codexCall("call_ccc_b"), codexOut("call_ccc_b")))
	stableCodex := codexRecords(codexCall("call_recorded"), codexOut("call_recorded"))
	mustForm("codex recorded call", TargetCodex, stableCodex, stableCodex)

	// Pairs that must be refused.
	collapsedRerun := `{"type":"message","uuid":"rerun-x","parentUuid":""}` + "\n" +
		`{"type":"message","uuid":"rerun-x","parentUuid":""}` + "\n" +
		`{"type":"message","uuid":"rerun-child","parentUuid":"rerun-x"}`
	refusals := []struct {
		name, route  string
		first, rerun []byte
	}{
		{
			"differing dangling parent 1", TargetClaude,
			[]byte(`{"type":"message","uuid":"mint-a","parentUuid":"ghost-one"}` + "\n"),
			[]byte(`{"type":"message","uuid":"mint-b","parentUuid":"ghost-one-rerun"}` + "\n"),
		},
		{
			"differing dangling parent 2", TargetClaude,
			[]byte(`{"type":"message","uuid":"mint-a","parentUuid":"ghost-two"}` + "\n"),
			[]byte(`{"type":"message","uuid":"mint-b","parentUuid":"ghost-two-rerun"}` + "\n"),
		},
		{
			"cross-kind sessionId->parentUuid", TargetClaude,
			[]byte(`{"sessionId":"session-one","uuid":"root","parentUuid":"session-one"}` + "\n"),
			[]byte(`{"sessionId":"session-two","uuid":"root","parentUuid":"session-two"}` + "\n"),
		},
		{
			"rerun child disagrees on minted parent", TargetClaude,
			[]byte(targetLines + "\n"),
			[]byte(`{"type":"message","uuid":"rerun-a","parentUuid":""}` + "\n" +
				`{"type":"message","uuid":"rerun-b","parentUuid":""}` + "\n" +
				`{"type":"message","uuid":"rerun-child","parentUuid":"rerun-b"}` + "\n"),
		},
		{
			"target child disagrees on minted parent", TargetClaude,
			[]byte(`{"type":"message","uuid":"mint-a","parentUuid":""}` + "\n" +
				`{"type":"message","uuid":"mint-b","parentUuid":""}` + "\n" +
				`{"type":"message","uuid":"mint-child","parentUuid":"mint-b"}` + "\n"),
			[]byte(correspondingRerun + "\n"),
		},
		{
			"non-bijective correspondence (mint-a)", TargetClaude,
			[]byte(targetLines + "\n"),
			[]byte(collapsedRerun + "\n"),
		},
		{
			"non-bijective correspondence (mint-b)", TargetClaude,
			[]byte(`{"type":"message","uuid":"mint-a","parentUuid":""}` + "\n" +
				`{"type":"message","uuid":"mint-b","parentUuid":""}` + "\n" +
				`{"type":"message","uuid":"mint-child","parentUuid":"mint-b"}` + "\n"),
			[]byte(collapsedRerun + "\n"),
		},
		{
			"codex differing dangling output call_id", TargetCodex,
			codexRecords(codexCall("call_recorded"), codexOut("ghost-one")),
			codexRecords(codexCall("call_recorded"), codexOut("ghost-two")),
		},
		{
			"differing unlisted id-looking field", TargetClaude,
			[]byte(`{"type":"message","providerID":"probe-provider"}` + "\n"),
			[]byte(`{"type":"message","providerID":"probe-provider-rerun"}` + "\n"),
		},
	}
	for _, tc := range refusals {
		if digest, err := keepAllCanonicalForm(tc.route, tc.first, tc.rerun); err == nil {
			t.Errorf("%s: canonicalised as %s, want refusal", tc.name, digest)
		}
	}
}

func TestKeepAllCanonicalisationRefusesMalformedFraming(t *testing.T) {
	malformed := []struct {
		name string
		data []byte
	}{
		{"trailing object", []byte(`{"type":"message","id":"a","parentId":""} {}` + "\n")},
		{"array record", []byte(`[1,2]` + "\n")},
		{"trailing non-JSON", []byte(`{"type":"message","id":"a"} not-json` + "\n")},
		{"null record", []byte(`null` + "\n")},
	}
	for _, route := range Targets() {
		for _, tc := range malformed {
			if digest, err := keepAllCanonicalForm(route, tc.data, tc.data); err == nil {
				t.Errorf("%s: %s canonicalised as %s, want refusal", route, tc.name, digest)
			}
		}
	}

	record := []byte(`{"type":"message","id":"a","parentId":""}` + "\n")
	clean, err := keepAllCanonicalForm(TargetPi, record, record)
	if err != nil {
		t.Fatalf("clean Pi record: %v", err)
	}
	trailing := append(append([]byte(nil), record[:len(record)-1]...), []byte(" {}\n")...)
	if digest, err := keepAllCanonicalForm(TargetPi, trailing, trailing); err == nil && digest == clean {
		t.Errorf("trailing object left Pi digest unchanged (%s)", digest)
	}

	cleanLines := []byte(`{"type":"message","id":"a","parentId":""}` + "\n" + `{"type":"message","id":"b","parentId":"a"}` + "\n")
	reframed := map[string][]byte{
		"final LF dropped":      []byte(`{"type":"message","id":"a","parentId":""}` + "\n" + `{"type":"message","id":"b","parentId":"a"}`),
		"final LF -> space":     []byte(`{"type":"message","id":"a","parentId":""}` + "\n" + `{"type":"message","id":"b","parentId":"a"}` + " "),
		"blank line in middle":  []byte(`{"type":"message","id":"a","parentId":""}` + "\n\n" + `{"type":"message","id":"b","parentId":"a"}`),
		"trailing blank line":   []byte(`{"type":"message","id":"a","parentId":""}` + "\n" + `{"type":"message","id":"b","parentId":"a"}` + "\n\n"),
		"blank line terminated": []byte(`{"type":"message","id":"a","parentId":""}` + "\n\n" + `{"type":"message","id":"b","parentId":"a"}` + "\n"),
	}
	for _, route := range []string{TargetClaude, TargetCodex, TargetPi, TargetOMP} {
		cleanDigest, err := keepAllCanonicalForm(route, cleanLines, cleanLines)
		if err != nil {
			t.Fatalf("%s clean: %v", route, err)
		}
		for name, data := range reframed {
			if digest, err := keepAllCanonicalForm(route, data, data); err == nil {
				t.Errorf("%s: %s canonicalised as %s (clean=%s), want refusal", route, name, digest, cleanDigest)
			}
		}
	}
}
