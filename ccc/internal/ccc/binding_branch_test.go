package ccc

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"go.kenn.io/agentsview/internal/parser"
)

var _ interface {
	recordHandles() []recordHandle
	occurrenceIdentity(recordHandle) (string, bool)
	onSourceLine(recordHandle) (bool, bool)
	result(resultHandle) (resultFacts, bool)
} = sourceBinding{}

const (
	craftedClaudeSession      = "11111111-2222-4333-8444-555555555555"
	craftedClaudeEnvelopeUUID = "uuuuuuuu-0000-4000-8000-000000000001"
	craftedClaudeToolCallUUID = "uuuuuuuu-0000-4000-8000-000000000004"
)

func craftedClaudeLine(line string) string { return line + "\n" }

func craftedClaudeEnvelopeEntry() string {
	return craftedClaudeLine(`{"cwd":"/work/project","message":{"content":"<ide_opened_file>The user opened /work/project/README.md.</ide_opened_file>\nExplain this file."},"sessionId":"` +
		craftedClaudeSession + `","timestamp":"2026-05-05T10:00:00.000Z","type":"user","version":"1.0.30","uuid":"` +
		craftedClaudeEnvelopeUUID + `","parentUuid":""}`)
}

func craftedClaudeAnswerEntry() string {
	return craftedClaudeLine(`{"message":{"content":[{"text":"The README describes the service.","type":"text"}],"model":"claude-sonnet-4-5"},"timestamp":"2026-05-05T10:00:03.000Z","type":"assistant","uuid":"uuuuuuuu-0000-4000-8000-000000000002","parentUuid":"` +
		craftedClaudeEnvelopeUUID + `"}`)
}

func craftedClaudeToolCallEntry() string {
	return craftedClaudeLine(`{"message":{"content":[{"text":"Running the check.","type":"text"},{"type":"tool_use","id":"toolu_01SeamCrafted00000000000001","name":"Bash","input":{"command":"true"}}],"model":"claude-sonnet-4-5"},"timestamp":"2026-05-05T10:00:05.000Z","type":"assistant","uuid":"` +
		craftedClaudeToolCallUUID + `","parentUuid":"uuuuuuuu-0000-4000-8000-000000000002"}`)
}

func craftedClaudeToolResultEntry() string {
	return craftedClaudeLine(`{"message":{"content":[{"type":"tool_result","tool_use_id":"toolu_01SeamCrafted00000000000001","is_error":true,"content":"boom"}]},"timestamp":"2026-05-05T10:00:06.000Z","type":"user","uuid":"uuuuuuuu-0000-4000-8000-000000000005","parentUuid":"` +
		craftedClaudeToolCallUUID + `"}`)
}

func craftedClaudeHookAttachmentEntry() string {
	return craftedClaudeLine(`{"type":"attachment","attachment":{"type":"hook_success","content":"the hook finished"},"sessionId":"` +
		craftedClaudeSession + `","timestamp":"2026-05-05T10:00:04.000Z","uuid":"uuuuuuuu-0000-4000-8000-000000000003","parentUuid":"uuuuuuuu-0000-4000-8000-00000000dead"}`)
}

func craftedClaudeDerivedCollisionEntry() string {
	return craftedClaudeLine(`{"message":{"content":[{"text":"The README describes the service.","type":"text"}],"model":"claude-sonnet-4-5"},"timestamp":"2026-05-05T10:00:03.000Z","type":"assistant","uuid":"` +
		craftedClaudeEnvelopeUUID + `:ide-context","parentUuid":"` + craftedClaudeEnvelopeUUID + `"}`)
}

func craftedClaudeHiddenRootEntry() string {
	return craftedClaudeHiddenRootEntryAt(craftedClaudeSession, "2026-05-05T09:59:59.000Z")
}

func craftedClaudeHiddenRootEntryAt(session, stamp string) string {
	return craftedClaudeLine(`{"isMeta":true,"message":{"content":"a hidden notice"},"sessionId":"` +
		session + `","timestamp":"` + stamp + `","type":"user","version":"1.0.30","uuid":"uuuuuuuu-0000-4000-8000-000000000000","parentUuid":""}`)
}

func readCraftedClaude(t *testing.T, id string, files map[string]string) Conversation {
	t.Helper()
	root := t.TempDir()
	for rel, content := range files {
		mustWriteTestFile(t, filepath.Join(root, filepath.FromSlash(rel)), []byte(content))
	}
	cfg := fixtureConfig(t)
	cfg.AgentDirs[parser.AgentClaude] = []string{root}
	conv, err := NewSourceReader(cfg).Read(context.Background(), Ref{Provider: "claude", ID: id})
	if err != nil {
		t.Fatalf("reading claude:%s: %v", id, err)
	}
	return conv
}

func craftedClaudeDagFiles() map[string]string {
	return map[string]string{
		"-work-project/" + craftedClaudeSession + ".jsonl": craftedClaudeEnvelopeEntry() + craftedClaudeAnswerEntry(),
	}
}

func boundRecordByUUID(t *testing.T, binding sourceBinding, uuid string) boundRecord {
	t.Helper()
	for _, r := range binding.records {
		if r.message.SourceUUID == uuid {
			return r
		}
	}
	t.Fatalf("binding has no record with uuid %q", uuid)
	return boundRecord{}
}

func boundResultByID(t *testing.T, binding sourceBinding, id string) (boundRecord, resultHandle) {
	t.Helper()
	for _, r := range binding.records {
		for i, res := range r.message.ToolResults {
			if res.ToolUseID == id {
				return r, r.results[i]
			}
		}
	}
	t.Fatalf("binding has no result with id %q", id)
	return boundRecord{}, resultHandle{}
}

func boundRecordByHandle(t *testing.T, binding sourceBinding, id recordHandle) boundRecord {
	t.Helper()
	for _, r := range binding.records {
		if r.id == id {
			return r
		}
	}
	t.Fatalf("binding has no record for handle %+v", id)
	return boundRecord{}
}

func occurrenceOfCall(t *testing.T, binding sourceBinding, id string) callOccurrence {
	t.Helper()
	found, count := callOccurrence{}, 0
	for _, r := range binding.records {
		for i, call := range r.message.ToolCalls {
			if call.ToolUseID == id {
				found, count = callOccurrence{Record: r.id, Call: i}, count+1
			}
		}
	}
	if count == 0 {
		t.Fatalf("no call with id %q", id)
	}
	return found
}

func TestBindingEstablishesTheResolvedLineAndLeavesTheSynthesizedRowUnestablished(t *testing.T) {
	conv := readCraftedClaude(t, craftedClaudeSession, craftedClaudeDagFiles())
	if conv.Branch == nil || !conv.Branch.Resolved || conv.Branch.Joined || len(conv.Messages) != 3 {
		t.Fatalf("unexpected DAG read: branch=%+v msgs=%d", conv.Branch, len(conv.Messages))
	}
	b := keepAll(conv)
	hidden, prompt, answer := b.records[0], b.records[1], b.records[2]
	if !hidden.message.IsSystem {
		t.Fatalf("synthesized row not system: %+v", hidden.message)
	}
	if _, ok := b.occurrenceIdentity(hidden.id); ok {
		t.Error("synthesized row identity established")
	}
	if _, ok := b.onSourceLine(hidden.id); ok {
		t.Error("synthesized row membership established")
	}
	if id, ok := b.occurrenceIdentity(prompt.id); !ok || id != craftedClaudeEnvelopeUUID {
		t.Errorf("prompt identity = (%q, %v)", id, ok)
	}
	if onLine, ok := b.onSourceLine(prompt.id); !ok || !onLine {
		t.Errorf("prompt membership = (%v, %v)", onLine, ok)
	}
	if onLine, ok := b.onSourceLine(answer.id); !ok || !onLine {
		t.Errorf("answer membership = (%v, %v)", onLine, ok)
	}
}

func TestBindingLeavesAFallbackReadsMembershipUnestablished(t *testing.T) {
	dag := readCraftedClaude(t, craftedClaudeSession, craftedClaudeDagFiles())
	fallback := readCraftedClaude(t, craftedClaudeSession, map[string]string{
		"-work-project/" + craftedClaudeSession + ".jsonl": craftedClaudeHiddenRootEntry() + craftedClaudeEnvelopeEntry() + craftedClaudeAnswerEntry(),
	})
	if fallback.Branch == nil || fallback.Branch.Resolved || !reflect.DeepEqual(dag.Messages, fallback.Messages) {
		t.Fatalf("fallback read shape mismatch: branch=%+v", fallback.Branch)
	}
	b := keepAll(fallback)
	for i, rec := range b.records {
		if _, ok := b.onSourceLine(rec.id); ok {
			t.Errorf("fallback record %d membership established", i)
		}
	}
}

func TestBindingDoesNotCarryFactsAcrossReads(t *testing.T) {
	dag := readCraftedClaude(t, craftedClaudeSession, craftedClaudeDagFiles())
	fallback := readCraftedClaude(t, craftedClaudeSession, map[string]string{
		"-work-project/" + craftedClaudeSession + ".jsonl": craftedClaudeHiddenRootEntry() + craftedClaudeEnvelopeEntry() + craftedClaudeAnswerEntry(),
	})
	if !reflect.DeepEqual(dag.Messages, fallback.Messages) {
		t.Fatal("arms differ")
	}
	dagFacts, fbFacts := keepAll(dag), keepAll(fallback)
	if onLine, ok := dagFacts.onSourceLine(dagFacts.records[1].id); !ok || !onLine {
		t.Fatal("DAG prompt not established")
	}
	if _, held := fbFacts.record(dagFacts.records[1].id); held {
		t.Error("fallback binding answered DAG handle")
	}
	for i, rec := range fbFacts.records {
		if _, held := dagFacts.record(rec.id); held {
			t.Errorf("DAG binding answered fallback record %d", i)
		}
		if _, ok := fbFacts.onSourceLine(rec.id); ok {
			t.Errorf("fallback established record %d", i)
		}
	}
	if id, ok := dagFacts.occurrenceIdentity(fbFacts.records[1].id); ok {
		t.Errorf("DAG binding answered fallback prompt identity %q", id)
	}
}

func TestBindingLeavesADeferredAttachmentsMembershipUnestablished(t *testing.T) {
	conv := readCraftedClaude(t, craftedClaudeSession, map[string]string{
		"-work-project/" + craftedClaudeSession + ".jsonl": craftedClaudeEnvelopeEntry() + craftedClaudeAnswerEntry() + craftedClaudeHookAttachmentEntry(),
	})
	if conv.Branch == nil || !conv.Branch.Resolved || conv.Branch.Joined {
		t.Fatalf("branch = %+v", conv.Branch)
	}
	b := keepAll(conv)
	const hookUUID = "uuuuuuuu-0000-4000-8000-000000000003"
	boundHook := boundRecordByUUID(t, b, hookUUID)
	if boundHook.message.SourceSubtype != "hook_success" {
		t.Fatalf("hook row subtype = %q", boundHook.message.SourceSubtype)
	}
	if id, ok := b.occurrenceIdentity(boundHook.id); !ok || id != hookUUID {
		t.Errorf("hook identity = (%q, %v)", id, ok)
	}
	if _, ok := b.onSourceLine(boundHook.id); ok {
		t.Error("hook membership established")
	}
	if onLine, ok := b.onSourceLine(b.records[1].id); !ok || !onLine {
		t.Errorf("prompt membership = (%v, %v)", onLine, ok)
	}
}

func TestBindingDoesNotExtendAHeadsVerdictToJoinedTranscripts(t *testing.T) {
	const head = "agent-joined-0001"
	headLines := craftedClaudeEnvelopeEntry() + craftedClaudeAnswerEntry()
	companionLines := craftedClaudeHiddenRootEntryAt(head, "2026-05-05T10:01:00.000Z") +
		craftedClaudeLine(`{"cwd":"/work/project","message":{"content":"A follow-up run."},"sessionId":"`+head+`","timestamp":"2026-05-05T10:01:00.000Z","type":"user","version":"1.0.30","uuid":"uuuuuuuu-0000-4000-8000-000000000003","parentUuid":""}`) +
		craftedClaudeLine(`{"message":{"content":[{"text":"Continuing where the last run stopped.","type":"text"}],"model":"claude-sonnet-4-5"},"timestamp":"2026-05-05T10:01:03.000Z","type":"assistant","uuid":"uuuuuuuu-0000-4000-8000-000000000004","parentUuid":"uuuuuuuu-0000-4000-8000-000000000003"}`)
	headOnly := readCraftedClaude(t, head, map[string]string{"-work-project/aaa-parent/subagents/" + head + ".jsonl": headLines})
	joined := readCraftedClaude(t, head, map[string]string{
		"-work-project/aaa-parent/subagents/" + head + ".jsonl": headLines,
		"-work-project/bbb-parent/subagents/" + head + ".jsonl": companionLines,
	})
	if joined.Branch == nil || !joined.Branch.Resolved || !joined.Branch.Joined || len(joined.Messages) <= len(headOnly.Messages) {
		t.Fatalf("joined read mismatch: branch=%+v", joined.Branch)
	}
	b := keepAll(joined)
	for i, rec := range b.records {
		if _, ok := b.onSourceLine(rec.id); ok {
			t.Errorf("joined record %d membership established", i)
		}
	}
	control := keepAll(headOnly)
	if onLine, ok := control.onSourceLine(control.records[1].id); !ok || !onLine {
		t.Errorf("control prompt membership = (%v, %v)", onLine, ok)
	}
}

func TestBindingCarriesNoIdentityOriginForSynthesizedRows(t *testing.T) {
	envelopeText := "<ide_opened_file>The user opened /work/project/README.md.</ide_opened_file>"
	standalone := func(uuid string) string {
		return craftedClaudeLine(`{"cwd":"/work/project","message":{"content":"` + envelopeText + `"},"sessionId":"` +
			craftedClaudeSession + `","timestamp":"2026-05-05T10:00:00.000Z","type":"user","version":"1.0.30","uuid":"` + uuid + `","parentUuid":""}`)
	}
	dag := readCraftedClaude(t, craftedClaudeSession, craftedClaudeDagFiles())
	plain := readCraftedClaude(t, craftedClaudeSession, map[string]string{"-work-project/" + craftedClaudeSession + ".jsonl": standalone("uuuuuuuu-0000-4000-8000-00000000000b")})
	matching := readCraftedClaude(t, craftedClaudeSession, map[string]string{"-work-project/" + craftedClaudeSession + ".jsonl": standalone(craftedClaudeEnvelopeUUID + ":ide-context")})

	dagB, plainB, matchingB := keepAll(dag), keepAll(plain), keepAll(matching)
	if !reflect.DeepEqual(dagB.records[0].message, matching.Messages[0]) {
		t.Fatal("derived and standalone matching rows differ")
	}
	for name, arm := range map[string]struct {
		b sourceBinding
		r boundRecord
	}{
		"derived":  {dagB, dagB.records[0]},
		"plain":    {plainB, plainB.records[0]},
		"matching": {matchingB, matchingB.records[0]},
	} {
		if !arm.r.message.IsSystem {
			t.Errorf("%s not system", name)
		}
		if _, ok := arm.b.occurrenceIdentity(arm.r.id); ok {
			t.Errorf("%s identity established", name)
		}
		if _, ok := arm.b.onSourceLine(arm.r.id); ok {
			t.Errorf("%s membership established", name)
		}
	}
	if id, ok := dagB.occurrenceIdentity(dagB.records[1].id); !ok || id != craftedClaudeEnvelopeUUID {
		t.Errorf("prompt identity = (%q, %v)", id, ok)
	}
}

func TestBindingRequiresAnUnambiguousOccurrence(t *testing.T) {
	t.Run("a recorded uuid colliding with a derived envelope value", func(t *testing.T) {
		conv := readCraftedClaude(t, craftedClaudeSession, map[string]string{
			"-work-project/" + craftedClaudeSession + ".jsonl": craftedClaudeEnvelopeEntry() + craftedClaudeDerivedCollisionEntry(),
		})
		b := keepAll(conv)
		if len(b.records) != 3 || b.records[0].message.SourceUUID != b.records[2].message.SourceUUID {
			t.Fatalf("expected colliding uuids in 3 records")
		}
		for _, row := range []boundRecord{b.records[0], b.records[2]} {
			if _, ok := b.occurrenceIdentity(row.id); ok {
				t.Errorf("colliding row identity established")
			}
			if _, ok := b.onSourceLine(row.id); ok {
				t.Errorf("colliding row membership established")
			}
		}
		if id, ok := b.occurrenceIdentity(b.records[1].id); !ok || id != craftedClaudeEnvelopeUUID {
			t.Errorf("prompt identity = (%q, %v)", id, ok)
		}
	})

	t.Run("call-bearing rows sharing one uuid", func(t *testing.T) {
		const sharedUUID = "cccccccc-0000-4000-8000-00000000000a"
		callEntry := func(id, stamp string) string {
			return craftedClaudeLine(`{"message":{"content":[{"type":"text","text":"running it"},{"type":"tool_use","id":"` + id + `","name":"Bash","input":{"command":"true"}}],"model":"claude-sonnet-4-5"},"timestamp":"2026-05-05T10:00:0` + stamp + `.000Z","type":"assistant","uuid":"` + sharedUUID + `","parentUuid":""}`)
		}
		resultsEntry := craftedClaudeLine(`{"message":{"content":[{"type":"tool_result","tool_use_id":"toolu_shared_1","content":"one"},{"type":"tool_result","tool_use_id":"toolu_shared_2","content":"two"}]},"timestamp":"2026-05-05T10:00:05.000Z","type":"user","uuid":"dddddddd-0000-4000-8000-00000000000b","parentUuid":""}`)
		conv := readCraftedClaude(t, craftedClaudeSession, map[string]string{
			"-work-project/" + craftedClaudeSession + ".jsonl": callEntry("toolu_shared_1", "1") + callEntry("toolu_shared_2", "2") + resultsEntry,
		})
		if conv.Branch == nil || conv.Branch.Resolved {
			t.Fatalf("branch = %+v, want fallback", conv.Branch)
		}
		b := keepAll(conv)
		for _, id := range []string{"toolu_shared_1", "toolu_shared_2"} {
			_, rh := boundResultByID(t, b, id)
			facts, held := b.result(rh)
			want := occurrenceOfCall(t, b, id)
			if !held || !facts.Linked || facts.Call != want {
				t.Errorf("%s facts=%+v held=%v want=%+v", id, facts, held, want)
			}
			carrier := boundRecordByHandle(t, b, want.Record)
			if carrier.message.SourceUUID != sharedUUID {
				t.Fatalf("carrier uuid = %q", carrier.message.SourceUUID)
			}
			if _, ok := b.occurrenceIdentity(carrier.id); ok {
				t.Errorf("shared-uuid carrier identity established")
			}
		}
	})
}

func TestBindingEstablishesARecordedCompactionBoundary(t *testing.T) {
	const session = "22222222-3333-4444-8555-666666666666"
	content := craftedClaudeLine(`{"type":"user","uuid":"u1","parentUuid":"","timestamp":"2026-05-05T10:00:00.000Z","message":{"content":"hello"}}`) +
		craftedClaudeLine(`{"type":"user","isCompactSummary":true,"uuid":"u2","parentUuid":"u1","timestamp":"2026-05-05T10:00:01.000Z","isSidechain":false,"message":{"role":"user","content":[{"type":"text","text":"DAG compact summary"}]}}`) +
		craftedClaudeLine(`{"type":"user","uuid":"u3","parentUuid":"u2","timestamp":"2026-05-05T10:00:02.000Z","message":{"content":"after compact"}}`)
	conv := readCraftedClaude(t, session, map[string]string{"-work-project/" + session + ".jsonl": content})
	if conv.Branch == nil || !conv.Branch.Resolved || conv.Branch.Joined || len(conv.Messages) != 3 {
		t.Fatalf("branch=%+v msgs=%d", conv.Branch, len(conv.Messages))
	}
	b := keepAll(conv)
	if id, ok := b.occurrenceIdentity(b.records[1].id); !ok || id != "u2" {
		t.Errorf("boundary identity = (%q, %v)", id, ok)
	}
	if onLine, ok := b.onSourceLine(b.records[1].id); !ok || !onLine {
		t.Errorf("boundary membership = (%v, %v)", onLine, ok)
	}
}

func TestBindingAnswersTheRecordsTheReadSurfacedNotTheSourcesEntryInventory(t *testing.T) {
	sibling := craftedClaudeLine(`{"message":{"content":[{"text":"the retried answer","type":"text"}],"model":"claude-sonnet-4-5"},"timestamp":"2026-05-05T10:00:03.000Z","type":"assistant","uuid":"uuuuuuuu-0000-4000-8000-00000000d001","parentUuid":"` + craftedClaudeEnvelopeUUID + `"}`)
	superseded := craftedClaudeLine(`{"message":{"content":[{"text":"the first attempt","type":"text"}],"model":"claude-sonnet-4-5"},"timestamp":"2026-05-05T10:00:02.000Z","type":"assistant","uuid":"uuuuuuuu-0000-4000-8000-00000000d001","parentUuid":"` + craftedClaudeEnvelopeUUID + `"}`)
	pruned := readCraftedClaude(t, craftedClaudeSession, map[string]string{"-work-project/" + craftedClaudeSession + ".jsonl": craftedClaudeEnvelopeEntry() + superseded + sibling})
	alone := readCraftedClaude(t, craftedClaudeSession, map[string]string{"-work-project/" + craftedClaudeSession + ".jsonl": craftedClaudeEnvelopeEntry() + sibling})
	if !reflect.DeepEqual(pruned.Messages, alone.Messages) {
		t.Fatal("pruned and siblingless messages differ")
	}
	pb, ab := keepAll(pruned), keepAll(alone)
	s1, s2 := pb.records[len(pb.records)-1], ab.records[len(ab.records)-1]
	id1, ok1 := pb.occurrenceIdentity(s1.id)
	id2, ok2 := ab.occurrenceIdentity(s2.id)
	if !ok1 || !ok2 || id1 != id2 {
		t.Errorf("identities differ: (%q,%v) vs (%q,%v)", id1, ok1, id2, ok2)
	}
	if onLine, known := pb.onSourceLine(s1.id); !known || !onLine {
		t.Errorf("survivor membership = (%v, %v)", onLine, known)
	}
}
