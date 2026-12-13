package ccc

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
)

func TestBindingRefusesReconstructedOccurrenceTokens(t *testing.T) {
	b := keepAll(readFixtureConversation(t, claudeToolingFixtureRef))
	carrier, minted := boundResultByID(t, b, "toolu_01Tooling00000000000000002")
	if _, held := b.record(carrier.id); !held {
		t.Fatal("minted record handle not held")
	}
	if facts, held := b.result(minted); !held || !facts.Linked || !facts.Stated || facts.Status != "errored" {
		t.Fatalf("minted result handle = %+v (held %v)", facts, held)
	}
	badRecords := []recordHandle{
		{occurrence: &recordOccurrence{index: carrier.id.index}, index: carrier.id.index},
		{},
		{occurrence: carrier.id.occurrence, index: ^uint32(0)},
		{occurrence: carrier.id.occurrence, index: uint32(len(b.records))},
	}
	for i, h := range badRecords {
		if _, held := b.record(h); held {
			t.Errorf("bad record handle %d answered held", i)
		}
		if _, ok := b.occurrenceIdentity(h); ok {
			t.Errorf("bad record handle %d established identity", i)
		}
		if _, ok := b.onSourceLine(h); ok {
			t.Errorf("bad record handle %d established membership", i)
		}
	}
	badResults := []resultHandle{
		{occurrence: &resultOccurrence{index: minted.index}, index: minted.index},
		{},
		{occurrence: minted.occurrence, index: ^uint32(0)},
		{occurrence: minted.occurrence, index: uint32(len(b.results))},
	}
	for i, h := range badResults {
		if _, held := b.result(h); held {
			t.Errorf("bad result handle %d answered held", i)
		}
	}
}

func TestBindingCarriesLinkedCallOccurrencesAndRecordedStatuses(t *testing.T) {
	b := keepAll(readFixtureConversation(t, claudeToolingFixtureRef))
	for _, tc := range []struct {
		id, status string
		stated     bool
	}{
		{"toolu_01Tooling00000000000000002", "errored", true},
		{"toolu_01Tooling00000000000000001", "", false},
	} {
		_, rh := boundResultByID(t, b, tc.id)
		facts, held := b.result(rh)
		if !held || !facts.Linked || facts.Call != occurrenceOfCall(t, b, tc.id) ||
			facts.Stated != tc.stated || facts.Status != tc.status {
			t.Errorf("%s facts=%+v held=%v", tc.id, facts, held)
		}
	}

	pair := func() []Message {
		return []Message{
			{Ordinal: 0, Role: "assistant", SourceUUID: "a1", ToolCalls: []ToolCall{{ToolUseID: "toolu_x", Name: "Read"}}},
			{Ordinal: 1, Role: "user", SourceUUID: "r2", ToolResults: []ToolResult{{ToolUseID: "toolu_x", Status: "errored", ContentRaw: "boom"}}},
		}
	}
	bind := func(provider string, msgs []Message) sourceBinding {
		return keepAll(Conversation{Source: SourceIdentity{Provider: provider}, Fidelity: Fidelity{ReadFrom: transcriptRead}, Messages: msgs})
	}
	linkOf := func(sb sourceBinding) resultFacts {
		facts, held := sb.result(sb.records[1].results[0])
		if !held {
			t.Fatal("result handle not held")
		}
		return facts
	}

	baseline := pair()
	readBound := bind(claudeCodeProvider, baseline)
	witness := linkOf(readBound)
	if !witness.Linked || witness.Call != (callOccurrence{Record: readBound.records[0].id, Call: 0}) || !witness.Stated || witness.Status != "errored" {
		t.Fatalf("baseline witness = %+v", witness)
	}
	baseline[1].ToolResults[0].Status, baseline[1].ToolResults[0].ContentRaw = "completed", "a replacement"
	if linkOf(readBound) != witness || readBound.records[1].message.ToolResults[0].Status != "errored" {
		t.Error("snapshot mutated with caller slice")
	}
	if _, held := bind(claudeCodeProvider, baseline).result(readBound.records[1].results[0]); held {
		t.Error("second read answered first read's result handle")
	}

	// Negative arms: missing ID, duplicated ID (even after later cut), unknown ID, padded ID, empty status.
	for _, tc := range []struct {
		name   string
		mutate func([]Message)
	}{
		{"empty id", func(m []Message) { m[1].ToolResults[0].ToolUseID = "" }},
		{"duplicated call id", func(m []Message) {
			m[0].ToolCalls = append(m[0].ToolCalls, ToolCall{ToolUseID: "toolu_x", Name: "Grep"})
		}},
		{"unknown id", func(m []Message) { m[1].ToolResults[0].ToolUseID = "toolu_elsewhere" }},
		{"padded call id", func(m []Message) { m[0].ToolCalls[0].ToolUseID = " toolu_x " }},
	} {
		m := pair()
		tc.mutate(m)
		sb := bind(claudeCodeProvider, m)
		if facts := linkOf(sb); facts.Linked {
			t.Errorf("%s unexpectedly linked: %+v", tc.name, facts)
		}
		if tc.name == "duplicated call id" {
			m[0].ToolCalls = m[0].ToolCalls[:1]
			if facts := linkOf(sb); facts.Linked {
				t.Errorf("post-cut duplicated id linked: %+v", facts)
			}
		}
	}
	unstated := pair()
	unstated[1].ToolResults[0].Status = ""
	if facts := linkOf(bind(claudeCodeProvider, unstated)); facts.Stated {
		t.Errorf("empty status stated: %+v", facts)
	}

	otherDialect := bind("pi", pair())
	if len(otherDialect.records) != 2 || otherDialect.characterized {
		t.Fatalf("otherDialect records=%d characterized=%v", len(otherDialect.records), otherDialect.characterized)
	}
	if _, ok := otherDialect.occurrenceIdentity(otherDialect.records[0].id); ok {
		t.Error("uncharacterized dialect established identity")
	}
	if _, ok := otherDialect.onSourceLine(otherDialect.records[0].id); ok {
		t.Error("uncharacterized dialect established membership")
	}
	if f, held := otherDialect.result(otherDialect.records[1].results[0]); !held || f.Linked || f.Stated {
		t.Errorf("uncharacterized dialect result = (%+v, %v)", f, held)
	}
	if _, held := otherDialect.result(resultHandle{}); held {
		t.Error("uncharacterized dialect answered zero handle")
	}
}

func TestBindingWithholdsAnArchiveReadsFacts(t *testing.T) {
	source := readFixtureConversation(t, claudeToolingFixtureRef)
	sourceFacts := keepAll(source)
	_, handle := boundResultByID(t, sourceFacts, "toolu_01Tooling00000000000000002")
	if facts, held := sourceFacts.result(handle); !sourceFacts.characterized || !held || !facts.Linked || !facts.Stated {
		t.Fatalf("source arm not established: %+v", facts)
	}
	assertUnestablished := func(name string, b sourceBinding) {
		t.Helper()
		if b.characterized {
			t.Errorf("%s is characterized", name)
		}
		for i, rec := range b.records {
			if _, ok := b.occurrenceIdentity(rec.id); ok {
				t.Errorf("%s record %d identity established", name, i)
			}
			if _, ok := b.onSourceLine(rec.id); ok {
				t.Errorf("%s record %d membership established", name, i)
			}
			for _, rh := range rec.results {
				if f, held := b.result(rh); !held || f.Linked || f.Stated {
					t.Errorf("%s record %d result established: %+v", name, i, f)
				}
			}
		}
	}
	relabeled := source
	relabeled.Fidelity.ReadFrom = "archive"
	assertUnestablished("archive-labelled", keepAll(relabeled))

	sourcePath := fixturePath(t, filepath.Join("claude", "-home-user-code-tooling", claudeToolingFixtureRef.ID+".jsonl"))
	cfg := archiveFixtureCopy(t, fixtureConfig(t), sourcePath, filepath.Join("-home-user-code-tooling", claudeToolingFixtureRef.ID+".jsonl"))
	ctx := context.Background()
	archive, err := OpenArchive(ctx, cfg.DBPath)
	if err != nil {
		t.Fatalf("OpenArchive: %v", err)
	}
	defer archive.Close()
	archived, err := archive.Read(ctx, claudeToolingFixtureRef)
	if err != nil || archived.Fidelity.ReadFrom != "archive" {
		t.Fatalf("archive.Read err=%v readFrom=%q", err, archived.Fidelity.ReadFrom)
	}
	hasUUID := false
	for _, m := range archived.Messages {
		if m.SourceUUID != "" {
			hasUUID = true
		}
	}
	if !hasUUID {
		t.Fatal("archived read has no UUIDs")
	}
	assertUnestablished("archive projection", keepAll(archived))
}

func TestBindingBindsFactsToSourceOccurrencesWithoutAPositionalCache(t *testing.T) {
	conv := readCraftedClaude(t, craftedClaudeSession, craftedClaudeDagFiles())
	b := keepAll(conv)
	seen := map[recordHandle]struct{}{}
	for i, rec := range b.records {
		if _, dup := seen[rec.id]; dup || !reflect.DeepEqual(rec.message, conv.Messages[i]) {
			t.Fatalf("bound record %d mismatch or duplicate", i)
		}
		seen[rec.id] = struct{}{}
	}
	prompt := b.records[1]
	mutated := conv
	mutated.Messages = append([]Message(nil), conv.Messages...)
	mutated.Messages[1].SourceUUID, mutated.Messages[1].Content = "", "an edited record"
	mutated.Messages[0], mutated.Messages[2] = mutated.Messages[2], mutated.Messages[0]
	if id, ok := b.occurrenceIdentity(prompt.id); !ok || id != craftedClaudeEnvelopeUUID {
		t.Errorf("prompt identity changed after mutation: (%q, %v)", id, ok)
	}
	if onLine, ok := b.onSourceLine(prompt.id); !ok || !onLine || !reflect.DeepEqual(b.records[1].message, conv.Messages[1]) {
		t.Error("snapshot or membership changed after mutation")
	}
	truncated := conv
	truncated.Messages = append([]Message(nil), conv.Messages[:1]...)
	for i, rec := range b.records {
		if _, held := b.record(rec.id); !held {
			t.Errorf("truncated record %d lost", i)
		}
	}
	if _, err := ConvertToCodexRollout(truncated, CodexTargetOptions{Now: keepAllProbeAt(0)}); err != nil {
		t.Fatalf("ConvertToCodexRollout(truncated): %v", err)
	}

	t.Run("a result occurrence is the record the read held", func(t *testing.T) {
		const session = "33333333-4444-4555-8666-777777777777"
		content := craftedClaudeLine(`{"cwd":"/work/project","message":{"content":"run it"},"sessionId":"`+session+`","timestamp":"2026-05-05T10:00:00.000Z","type":"user","version":"1.0.30","uuid":"e1111111-0000-4000-8000-000000000001","parentUuid":""}`) +
			craftedClaudeLine(`{"message":{"content":[{"type":"text","text":"running"},{"type":"tool_use","id":"toolu_occurrence","name":"Bash","input":{"command":"true"}}],"model":"claude-sonnet-4-5"},"timestamp":"2026-05-05T10:00:01.000Z","type":"assistant","uuid":"e1111111-0000-4000-8000-000000000002","parentUuid":"e1111111-0000-4000-8000-000000000001"}`) +
			craftedClaudeLine(`{"message":{"content":[{"type":"tool_result","tool_use_id":"toolu_occurrence","is_error":true,"content":"boom"}]},"timestamp":"2026-05-05T10:00:02.000Z","type":"user","uuid":"e1111111-0000-4000-8000-000000000003","parentUuid":"e1111111-0000-4000-8000-000000000002"}`)
		tooled := readCraftedClaude(t, session, map[string]string{"-work-project/" + session + ".jsonl": content})
		tb := keepAll(tooled)
		_, rh := boundResultByID(t, tb, "toolu_occurrence")
		if f, held := tb.result(rh); !held || !f.Linked || !f.Stated || f.Status != "errored" {
			t.Fatalf("result facts = %+v (held %v)", f, held)
		}
		carrier := boundRecordByUUID(t, tb, "e1111111-0000-4000-8000-000000000003")
		edited := carrier.message
		edited.ToolResults = append([]ToolResult(nil), edited.ToolResults...)
		edited.ToolResults[0].Status = "completed"
		other := keepAll(Conversation{
			Source: SourceIdentity{Provider: claudeCodeProvider}, Fidelity: Fidelity{ReadFrom: transcriptRead},
			Messages: append(append([]Message(nil), tooled.Messages[:len(tooled.Messages)-1]...), edited),
		})
		if _, held := other.result(rh); held {
			t.Error("other read answered first read's result handle")
		}
		kept := keepAll(Conversation{
			Source: SourceIdentity{Provider: claudeCodeProvider}, Fidelity: Fidelity{ReadFrom: transcriptRead},
			Messages: append([]Message(nil), tooled.Messages...),
		})
		_, kh := boundResultByID(t, kept, "toolu_occurrence")
		if f, held := kept.result(kh); !held || !f.Linked || f.Status != "errored" {
			t.Errorf("kept result = %+v (held %v)", f, held)
		}

		returned, held := tb.record(carrier.id)
		if !held {
			t.Fatal("carrier not held")
		}
		mintedRH := returned.results[0]
		returned.id.occurrence.index++
		returned.results[0].occurrence.index += 100
		returned.message.ToolResults[0] = ToolResult{ToolUseID: "toolu_replaced", Status: "completed"}
		returned.results[0] = resultHandle{}
		again, held := tb.record(carrier.id)
		if !held || !reflect.DeepEqual(again.message, tooled.Messages[carrier.id.index]) ||
			len(again.results) != 1 || again.results[0] != mintedRH {
			t.Fatalf("consumer mutation affected binding: held=%v again=%+v", held, again)
		}
		tb.records[carrier.id.index].message.ToolResults[0] = ToolResult{ToolUseID: "toolu_replaced", Status: "completed"}
		if !reflect.DeepEqual(tb.snapshot().Messages[carrier.id.index].ToolResults, tooled.Messages[carrier.id.index].ToolResults) {
			t.Error("slot mutation leaked into snapshot()")
		}
		copied := tb.snapshot()
		copied.Messages[carrier.id.index].ToolResults[0] = ToolResult{ToolUseID: "toolu_replaced", Status: "completed"}
		if !reflect.DeepEqual(tb.snapshot().Messages[carrier.id.index].ToolResults, tooled.Messages[carrier.id.index].ToolResults) {
			t.Error("snapshot copy mutation leaked into next snapshot()")
		}
		if f, held := tb.result(rh); !held || !f.Linked || f.Status != "errored" {
			t.Errorf("result handle mutated: %+v", f)
		}
	})
}

func TestBindingHandsOutDetachedCallUnits(t *testing.T) {
	const callID = "call_detached_units"
	conv := testConversation(Message{
		Ordinal: 0, Role: "assistant", Content: "patch", Dialogue: "patch", DialogueProjected: true,
		ToolCalls: []ToolCall{
			{ToolUseID: callID, Name: "apply_patch", InputJSON: `{"patch":"a.go b.go"}`},
			{ToolUseID: callID, Name: "apply_patch", InputJSON: `{"patch":"a.go b.go"}`},
		},
		ToolResults: []ToolResult{{ToolUseID: callID, ContentRaw: "done", ContentSize: 4}},
	})
	conv.Source.Provider, conv.Fidelity = codexProvider, Fidelity{ReadFrom: transcriptRead}
	b := keepAll(conv)
	held, ok := b.record(b.records[0].id)
	if !ok || len(held.callUnits) != 2 || held.callUnits[0] != held.callUnits[1] {
		t.Fatalf("callUnits = %+v (ok=%v)", held.callUnits, ok)
	}
	held.callUnits[0], held.callUnits[1] = callOccurrence{Call: 99}, callOccurrence{Call: 98}
	if again, ok := b.record(b.records[0].id); !ok || again.callUnits[0].Call != 0 || again.callUnits[1].Call != 0 {
		t.Errorf("callUnits mutated: %+v", again.callUnits)
	}
}
