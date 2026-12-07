package ccc

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"go.kenn.io/agentsview/internal/parser"
)

// The binding's own tests (0009b's T2-T6, T9). The crafted transcripts drive the *inherited* reader,
// which is the document a conversion really receives: a hand-built Conversation would not exercise the
// reader's own projection (the IDE-envelope split, the DAG/linear verdict, the sub-agent join).
//
// The two active-line arms are two inputs whose projected message graph is the same while the reader's
// verdict differs -- one root whose parents all resolve (a DAG walk), and the same transcript with a
// second, hidden isMeta root (which forces parseLinear; agentsview/internal/parser/claude.go's root
// count). A binding that re-read the projected graph alone could not answer them differently, which is
// what the pair pins.

// The seam's shape is part of the contract: every query is keyed by a handle keepAll minted, never by a
// Message or ToolResult value and never by a digest of one, and the handle set itself is the surface's
// own enumerated answer (recordHandles), not a value a consumer reaches behind it. This assertion is the
// compile-time half of that rule -- a mutation that puts a value-keyed method back under one of these
// names cannot compile.
var _ interface {
	recordHandles() []recordHandle
	occurrenceIdentity(recordHandle) (string, bool)
	onSourceLine(recordHandle) (bool, bool)
	result(resultHandle) (resultFacts, bool)
} = sourceBinding{}

const craftedClaudeSession = "11111111-2222-4333-8444-555555555555"

// craftedClaudeEnvelopeUUID is the root entry's own uuid; the reader derives "<it>:ide-context" for the
// hidden envelope row it splits out.
const craftedClaudeEnvelopeUUID = "uuuuuuuu-0000-4000-8000-000000000001"

func craftedClaudeLine(line string) string {
	return line + "\n"
}

// craftedClaudeEnvelopeEntry is the root entry: an IDE envelope followed by the real prompt, so the
// reader splits it into a derived hidden row plus the prompt under the entry's own identity.
func craftedClaudeEnvelopeEntry() string {
	return craftedClaudeLine(`{"cwd":"/work/project","message":{"content":"<ide_opened_file>The user opened /work/project/README.md.</ide_opened_file>\nExplain this file."},"sessionId":"` +
		craftedClaudeSession + `","timestamp":"2026-05-05T10:00:00.000Z","type":"user","version":"1.0.30","uuid":"` +
		craftedClaudeEnvelopeUUID + `","parentUuid":""}`)
}

func craftedClaudeAnswerEntry() string {
	return craftedClaudeLine(`{"message":{"content":[{"text":"The README describes the service.","type":"text"}],"model":"claude-sonnet-4-5"},"timestamp":"2026-05-05T10:00:03.000Z","type":"assistant","uuid":"uuuuuuuu-0000-4000-8000-000000000002","parentUuid":"` +
		craftedClaudeEnvelopeUUID + `"}`)
}

// craftedClaudeToolCallUUID is the tool-call entry's own uuid: the call occurrence the crafted result's
// recorded id names. craftedClaudeToolCallEntry and craftedClaudeToolResultEntry extend the crafted DAG
// with that recorded call and its errored result, so a test walking the seam's handle set has a result
// occurrence whose recorded link and status the read establishes.
const craftedClaudeToolCallUUID = "uuuuuuuu-0000-4000-8000-000000000004"

func craftedClaudeToolCallEntry() string {
	return craftedClaudeLine(`{"message":{"content":[{"text":"Running the check.","type":"text"},{"type":"tool_use","id":"toolu_01SeamCrafted00000000000001","name":"Bash","input":{"command":"true"}}],"model":"claude-sonnet-4-5"},"timestamp":"2026-05-05T10:00:05.000Z","type":"assistant","uuid":"` +
		craftedClaudeToolCallUUID + `","parentUuid":"uuuuuuuu-0000-4000-8000-000000000002"}`)
}

func craftedClaudeToolResultEntry() string {
	return craftedClaudeLine(`{"message":{"content":[{"type":"tool_result","tool_use_id":"toolu_01SeamCrafted00000000000001","is_error":true,"content":"boom"}]},"timestamp":"2026-05-05T10:00:06.000Z","type":"user","uuid":"uuuuuuuu-0000-4000-8000-000000000005","parentUuid":"` +
		craftedClaudeToolCallUUID + `"}`)
}

// craftedClaudeHookAttachmentEntry is a deferred hook_success attachment with its own recorded uuid and
// an unknown parent: the reader keeps attachment records out of its branch walk and splices the row in
// after it by timestamp, routing a hook whose parent does not resolve to the main result by default
// (agentsview/internal/parser/claude.go's attachment pass), without changing the walk's verdict.
func craftedClaudeHookAttachmentEntry() string {
	return craftedClaudeLine(`{"type":"attachment","attachment":{"type":"hook_success","content":"the hook finished"},"sessionId":"` +
		craftedClaudeSession + `","timestamp":"2026-05-05T10:00:04.000Z","uuid":"uuuuuuuu-0000-4000-8000-000000000003","parentUuid":"uuuuuuuu-0000-4000-8000-00000000dead"}`)
}

// craftedClaudeDerivedCollisionEntry is a real assistant entry whose recorded uuid spells exactly the
// value the reader derives for the hidden row it splits out of the mixed envelope entry. The native DAG
// holds two distinct entries -- the derived value is minted after branch selection -- so only the
// binding's own uniqueness rule can keep either occurrence from being established.
func craftedClaudeDerivedCollisionEntry() string {
	return craftedClaudeLine(`{"message":{"content":[{"text":"The README describes the service.","type":"text"}],"model":"claude-sonnet-4-5"},"timestamp":"2026-05-05T10:00:03.000Z","type":"assistant","uuid":"` +
		craftedClaudeEnvelopeUUID + `:ide-context","parentUuid":"` + craftedClaudeEnvelopeUUID + `"}`)
}

// craftedClaudeHiddenRootEntry is a second root the reader counts and then drops: isMeta entries
// participate in the root count but produce no message, so adding it forces parseLinear while leaving
// the projected message graph unchanged.
func craftedClaudeHiddenRootEntry() string {
	return craftedClaudeHiddenRootEntryAt(craftedClaudeSession, "2026-05-05T09:59:59.000Z")
}

// craftedClaudeHiddenRootEntryAt is the hidden root at a chosen instant: the join guard orders members by
// their own recorded start, and an entry's timestamp counts toward it whether or not it yields a message.
func craftedClaudeHiddenRootEntryAt(session, stamp string) string {
	return craftedClaudeLine(`{"isMeta":true,"message":{"content":"a hidden notice"},"sessionId":"` +
		session + `","timestamp":"` + stamp + `","type":"user","version":"1.0.30","uuid":"uuuuuuuu-0000-4000-8000-000000000000","parentUuid":""}`)
}

// readCraftedClaude writes the given transcripts under a throw-away Claude source root and reads one
// session id back through the inherited reader.
func readCraftedClaude(t *testing.T, id string, files map[string]string) Conversation {
	t.Helper()
	root := t.TempDir()
	for relative, content := range files {
		path := filepath.Join(root, filepath.FromSlash(relative))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatalf("creating %s: %v", filepath.Dir(path), err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("writing %s: %v", path, err)
		}
	}
	cfg := fixtureConfig(t)
	cfg.AgentDirs[parser.AgentClaude] = []string{root}
	conversation, err := NewSourceReader(cfg).Read(context.Background(), Ref{Provider: "claude", ID: id})
	if err != nil {
		t.Fatalf("reading claude:%s from the crafted root: %v", id, err)
	}
	return conversation
}

func craftedClaudeDagFiles() map[string]string {
	return map[string]string{
		"-work-project/" + craftedClaudeSession + ".jsonl": craftedClaudeEnvelopeEntry() + craftedClaudeAnswerEntry(),
	}
}

// boundRecordByUUID answers the bound record occurrence naming a recorded uuid; the tests use it to
// reach a handle by the read's own answer, never by a value-keyed lookup in the binding.
func boundRecordByUUID(t *testing.T, binding sourceBinding, uuid string) boundRecord {
	t.Helper()
	for _, record := range binding.records {
		if record.message.SourceUUID == uuid {
			return record
		}
	}
	t.Fatalf("the binding holds no record naming uuid %q: %+v", uuid, binding.records)
	return boundRecord{}
}

// boundResultByID answers the bound record and result handle naming a recorded tool-use id.
func boundResultByID(t *testing.T, binding sourceBinding, id string) (boundRecord, resultHandle) {
	t.Helper()
	for _, record := range binding.records {
		for index, result := range record.message.ToolResults {
			if result.ToolUseID == id {
				return record, record.results[index]
			}
		}
	}
	t.Fatalf("the binding holds no result naming id %q: %+v", id, binding.records)
	return boundRecord{}, resultHandle{}
}

// TestBindingEstablishesTheResolvedLineAndLeavesTheSynthesizedRowUnestablished is T2: on a resolvable
// DAG read, the real prompt's identity and membership are established, and the reader-synthesized
// envelope row -- whose identity the read derived -- is unestablished in both.
func TestBindingEstablishesTheResolvedLineAndLeavesTheSynthesizedRowUnestablished(t *testing.T) {
	conversation := readCraftedClaude(t, craftedClaudeSession, craftedClaudeDagFiles())
	if conversation.Branch == nil || !conversation.Branch.Resolved || conversation.Branch.Joined {
		t.Fatalf("the crafted DAG read's branch answer = %+v, want resolved and not joined", conversation.Branch)
	}
	if len(conversation.Messages) != 3 {
		t.Fatalf("the read produced %d message(s), want 3 (hidden envelope row, prompt, answer)", len(conversation.Messages))
	}
	binding := keepAll(conversation)
	if len(binding.records) != 3 {
		t.Fatalf("the binding holds %d record(s), want the read's 3", len(binding.records))
	}
	hidden, prompt, answer := binding.records[0], binding.records[1], binding.records[2]
	if !hidden.message.IsSystem {
		t.Fatalf("the synthesized envelope row is not marked system-injected: %+v", hidden.message)
	}
	if id, established := binding.occurrenceIdentity(hidden.id); established {
		t.Errorf("the synthesized row's identity is established as %q, want unestablished", id)
	}
	if _, established := binding.onSourceLine(hidden.id); established {
		t.Errorf("the synthesized row's membership is established, want unestablished")
	}
	if id, established := binding.occurrenceIdentity(prompt.id); !established || id != craftedClaudeEnvelopeUUID {
		t.Errorf("the prompt's identity = %q (established %v), want the entry's own uuid %q", id, established, craftedClaudeEnvelopeUUID)
	}
	if onLine, established := binding.onSourceLine(prompt.id); !established || !onLine {
		t.Errorf("the prompt's membership = (%v established %v), want it established on the selected line", onLine, established)
	}
	if onLine, established := binding.onSourceLine(answer.id); !established || !onLine {
		t.Errorf("the answer's membership = (%v established %v), want it established on the selected line", onLine, established)
	}
}

// TestBindingLeavesAFallbackReadsMembershipUnestablished is T3: the same projected message graph, read
// through parseLinear because a hidden second root does not resolve the branch, leaves every record's
// membership unestablished -- while the graph itself is byte-for-byte the DAG arm's.
func TestBindingLeavesAFallbackReadsMembershipUnestablished(t *testing.T) {
	dag := readCraftedClaude(t, craftedClaudeSession, craftedClaudeDagFiles())
	fallback := readCraftedClaude(t, craftedClaudeSession, map[string]string{
		"-work-project/" + craftedClaudeSession + ".jsonl": craftedClaudeHiddenRootEntry() + craftedClaudeEnvelopeEntry() + craftedClaudeAnswerEntry(),
	})
	if fallback.Branch == nil || fallback.Branch.Resolved {
		t.Fatalf("the fallback read's branch answer = %+v, want the reader's own fallback verdict", fallback.Branch)
	}
	if len(fallback.Messages) != len(dag.Messages) {
		t.Fatalf("the fallback read produced %d message(s), the DAG arm %d: the projected graphs differ", len(fallback.Messages), len(dag.Messages))
	}
	for index := range dag.Messages {
		if !reflect.DeepEqual(dag.Messages[index], fallback.Messages[index]) {
			t.Fatalf("message %d differs between the arms (DAG %+v, fallback %+v): the pair would not "+
				"discriminate a binding that re-reads the projected graph", index, dag.Messages[index], fallback.Messages[index])
		}
	}
	binding := keepAll(fallback)
	for index, record := range binding.records {
		if _, established := binding.onSourceLine(record.id); established {
			t.Errorf("record %d of a fallback read has an established membership, want unestablished", index)
		}
	}
}

// TestBindingDoesNotCarryFactsAcrossReads pins the seam against the cross-read inheritance the review
// round measured: the DAG and fallback reads project message values that are asserted equal, so a lookup
// keyed by a value -- or by a position in a shared slice -- would answer one read's record with the
// other's established facts. Every fact is bound to a handle minted inside one read's own pass, and a
// handle the DAG binding never minted is not answered by it, however equal the records are.
func TestBindingDoesNotCarryFactsAcrossReads(t *testing.T) {
	dag := readCraftedClaude(t, craftedClaudeSession, craftedClaudeDagFiles())
	fallback := readCraftedClaude(t, craftedClaudeSession, map[string]string{
		"-work-project/" + craftedClaudeSession + ".jsonl": craftedClaudeHiddenRootEntry() + craftedClaudeEnvelopeEntry() + craftedClaudeAnswerEntry(),
	})
	if len(dag.Messages) != len(fallback.Messages) {
		t.Fatalf("the arms' projected graphs differ in length (%d, %d)", len(dag.Messages), len(fallback.Messages))
	}
	for index := range dag.Messages {
		if !reflect.DeepEqual(dag.Messages[index], fallback.Messages[index]) {
			t.Fatalf("message %d differs between the arms: %+v vs %+v", index, dag.Messages[index], fallback.Messages[index])
		}
	}
	dagFacts := keepAll(dag)
	fallbackFacts := keepAll(fallback)
	if len(fallbackFacts.records) != len(dagFacts.records) {
		t.Fatalf("the two bindings hold %d and %d record(s)", len(dagFacts.records), len(fallbackFacts.records))
	}
	if onLine, established := dagFacts.onSourceLine(dagFacts.records[1].id); !established || !onLine {
		t.Fatalf("the DAG arm's prompt is not established before the cross-read lookup: (%v, %v)", onLine, established)
	}
	if _, held := fallbackFacts.record(dagFacts.records[1].id); held {
		t.Errorf("the fallback binding answers the DAG read's prompt handle: a handle names an occurrence " +
			"of the read that minted it")
	}
	for index, record := range fallbackFacts.records {
		if _, held := dagFacts.record(record.id); held {
			t.Errorf("the DAG binding answers the fallback read's record %d (%+v): a handle names an "+
				"occurrence of the read that minted it", index, record.message.SourceUUID)
		}
		if _, established := fallbackFacts.onSourceLine(record.id); established {
			t.Errorf("the fallback binding establishes record %d's membership", index)
		}
	}
	if id, established := dagFacts.occurrenceIdentity(fallbackFacts.records[1].id); established {
		t.Errorf("the DAG binding answers the fallback prompt's identity as %q", id)
	}
}

// TestBindingRefusesReconstructedOccurrenceTokens pins the handle types against reconstruction: a query
// answers only the occurrence token this binding's own snapshot slot holds, so a same-package consumer
// that constructs the strongest reconstruction for the minted slot -- a fresh token carrying the minted
// slot's own index, the shape a value-carrying handle made representable -- is answered not-held beside
// the minted token that answers, for records and results alike, and the zero handles answer nothing.
func TestBindingRefusesReconstructedOccurrenceTokens(t *testing.T) {
	conversation := readFixtureConversation(t, claudeToolingFixtureRef)
	binding := keepAll(conversation)
	carrier, minted := boundResultByID(t, binding, "toolu_01Tooling00000000000000002")
	if _, held := binding.record(carrier.id); !held {
		t.Fatalf("the carrier's minted record handle does not answer before the reconstruction")
	}
	if facts, held := binding.result(minted); !held || !facts.Linked || !facts.Stated || facts.Status != "errored" {
		t.Fatalf("the minted result handle does not answer before the reconstruction: %+v (held %v)", facts, held)
	}
	reconstructedRecord := recordHandle{
		occurrence: &recordOccurrence{index: carrier.id.index},
		index:      carrier.id.index,
	}
	if record, held := binding.record(reconstructedRecord); held {
		t.Errorf("the binding answered a reconstructed record token for the minted slot %d: %+v",
			reconstructedRecord.index, record)
	}
	if id, established := binding.occurrenceIdentity(reconstructedRecord); established {
		t.Errorf("a reconstructed record token established the identity %q", id)
	}
	if _, established := binding.onSourceLine(reconstructedRecord); established {
		t.Errorf("a reconstructed record token established a membership")
	}
	reconstructedResult := resultHandle{
		occurrence: &resultOccurrence{index: minted.index},
		index:      minted.index,
	}
	if facts, held := binding.result(reconstructedResult); held {
		t.Errorf("the binding answered a reconstructed result token for the minted slot %d: %+v",
			reconstructedResult.index, facts)
	}
	if _, held := binding.record(recordHandle{}); held {
		t.Errorf("the binding answered the zero record handle")
	}
	if _, held := binding.result(resultHandle{}); held {
		t.Errorf("the binding answered the zero result handle")
	}
	outOfRangeRecord := carrier.id
	outOfRangeRecord.index = ^uint32(0)
	if record, held := binding.record(outOfRangeRecord); held {
		t.Errorf("the binding answered a record handle naming slot %d: %+v", outOfRangeRecord.index, record)
	}
	outOfRangeResult := minted
	outOfRangeResult.index = ^uint32(0)
	if facts, held := binding.result(outOfRangeResult); held {
		t.Errorf("the binding answered a result handle naming slot %d: %+v", outOfRangeResult.index, facts)
	}
	pastEndRecord := carrier.id
	pastEndRecord.index = uint32(len(binding.records))
	if _, held := binding.record(pastEndRecord); held {
		t.Errorf("the binding answered a record handle naming the first slot past the snapshot")
	}
	pastEndResult := minted
	pastEndResult.index = uint32(len(binding.results))
	if _, held := binding.result(pastEndResult); held {
		t.Errorf("the binding answered a result handle naming the first slot past the snapshot")
	}
}

// TestBindingLeavesADeferredAttachmentsMembershipUnestablished is T2c: an attachment record the reader
// splices into a result after its branch walk -- a hook_success row whose parent does not resolve, which
// the reader routes to the main result by default -- keeps the identity its record records, but the
// walk is no verdict on where it stands, so its membership is unestablished. The prompt on the resolved
// line stays established, so the arm pins the row's class rather than a blanket retreat.
func TestBindingLeavesADeferredAttachmentsMembershipUnestablished(t *testing.T) {
	conversation := readCraftedClaude(t, craftedClaudeSession, map[string]string{
		"-work-project/" + craftedClaudeSession + ".jsonl": craftedClaudeEnvelopeEntry() +
			craftedClaudeAnswerEntry() + craftedClaudeHookAttachmentEntry(),
	})
	if conversation.Branch == nil || !conversation.Branch.Resolved || conversation.Branch.Joined {
		t.Fatalf("the crafted read's branch answer = %+v, want resolved and not joined", conversation.Branch)
	}
	hook, found := Message{}, false
	for _, message := range conversation.Messages {
		if message.SourceSubtype == "hook_success" {
			hook, found = message, true
		}
	}
	if !found {
		t.Fatalf("the read holds no hook_success row: %+v", conversation.Messages)
	}
	if hook.SourceUUID != "uuuuuuuu-0000-4000-8000-000000000003" {
		t.Fatalf("the hook row's recorded identity = %q, want the attachment's own uuid", hook.SourceUUID)
	}
	binding := keepAll(conversation)
	boundHook := boundRecordByUUID(t, binding, hook.SourceUUID)
	if id, established := binding.occurrenceIdentity(boundHook.id); !established || id != hook.SourceUUID {
		t.Errorf("the hook row's identity = (%q, %v), want its recorded uuid established", id, established)
	}
	if _, established := binding.onSourceLine(boundHook.id); established {
		t.Errorf("the hook row's membership is established, want unestablished (the reader spliced the " +
			"row in by timestamp after its branch walk and routed its unresolved parent to the main " +
			"result by default)")
	}
	if onLine, established := binding.onSourceLine(binding.records[1].id); !established || !onLine {
		t.Errorf("the prompt's membership = (%v, %v), want established", onLine, established)
	}
}

// TestBindingDoesNotExtendAHeadsVerdictToJoinedTranscripts is T4: when the reader joins a DAG-parsed
// head with a linear-parsed companion, the head's verdict is recorded but is no verdict for the joined
// records, so no member's membership is established. Without the companion the same head establishes
// its line, which is the pair's control arm.
func TestBindingDoesNotExtendAHeadsVerdictToJoinedTranscripts(t *testing.T) {
	const head = "agent-joined-0001"
	headLines := craftedClaudeEnvelopeEntry() + craftedClaudeAnswerEntry()
	companionLines := craftedClaudeHiddenRootEntryAt(head, "2026-05-05T10:01:00.000Z") +
		craftedClaudeLine(`{"cwd":"/work/project","message":{"content":"A follow-up run."},"sessionId":"`+head+`","timestamp":"2026-05-05T10:01:00.000Z","type":"user","version":"1.0.30","uuid":"uuuuuuuu-0000-4000-8000-000000000003","parentUuid":""}`) +
		craftedClaudeLine(`{"message":{"content":[{"text":"Continuing where the last run stopped.","type":"text"}],"model":"claude-sonnet-4-5"},"timestamp":"2026-05-05T10:01:03.000Z","type":"assistant","uuid":"uuuuuuuu-0000-4000-8000-000000000004","parentUuid":"uuuuuuuu-0000-4000-8000-000000000003"}`)
	headOnly := readCraftedClaude(t, head, map[string]string{
		"-work-project/aaa-parent/subagents/" + head + ".jsonl": headLines,
	})
	joined := readCraftedClaude(t, head, map[string]string{
		"-work-project/aaa-parent/subagents/" + head + ".jsonl": headLines,
		"-work-project/bbb-parent/subagents/" + head + ".jsonl": companionLines,
	})
	if joined.Branch == nil || !joined.Branch.Resolved || !joined.Branch.Joined {
		t.Fatalf("the joined read's branch answer = %+v, want the head's resolved verdict marked joined", joined.Branch)
	}
	if len(joined.Messages) <= len(headOnly.Messages) {
		t.Fatalf("the joined read holds no companion messages: %d message(s)", len(joined.Messages))
	}
	binding := keepAll(joined)
	for index, record := range binding.records {
		if _, established := binding.onSourceLine(record.id); established {
			t.Errorf("joined record %d has an established membership, want unestablished (the head's "+
				"verdict is no per-member verdict)", index)
		}
	}
	if headOnly.Branch == nil || !headOnly.Branch.Resolved || headOnly.Branch.Joined {
		t.Fatalf("the unjoined head's branch answer = %+v, want resolved and not joined", headOnly.Branch)
	}
	control := keepAll(headOnly)
	if onLine, established := control.onSourceLine(control.records[1].id); !established || !onLine {
		t.Errorf("the unjoined head's prompt membership = (%v established %v), want established", onLine, established)
	}
}

// TestBindingCarriesNoIdentityOriginForSynthesizedRows is T5: the derived IDE-envelope row and the two
// indistinguishable envelope rows -- one whose recorded uuid is the entry's own, one whose recorded uuid
// is spelled exactly like the derived value -- are all unestablished as to identity and membership. No
// suffix or shape heuristic can answer them differently, and each arm would catch one that tried.
func TestBindingCarriesNoIdentityOriginForSynthesizedRows(t *testing.T) {
	envelopeText := "<ide_opened_file>The user opened /work/project/README.md.</ide_opened_file>"
	standalone := func(uuid string) string {
		return craftedClaudeLine(`{"cwd":"/work/project","message":{"content":"` + envelopeText + `"},"sessionId":"` +
			craftedClaudeSession + `","timestamp":"2026-05-05T10:00:00.000Z","type":"user","version":"1.0.30","uuid":"` +
			uuid + `","parentUuid":""}`)
	}
	dag := readCraftedClaude(t, craftedClaudeSession, craftedClaudeDagFiles())
	plain := readCraftedClaude(t, craftedClaudeSession, map[string]string{
		"-work-project/" + craftedClaudeSession + ".jsonl": standalone("uuuuuuuu-0000-4000-8000-00000000000b"),
	})
	matching := readCraftedClaude(t, craftedClaudeSession, map[string]string{
		"-work-project/" + craftedClaudeSession + ".jsonl": standalone(craftedClaudeEnvelopeUUID + ":ide-context"),
	})
	if len(plain.Messages) != 1 || len(matching.Messages) != 1 {
		t.Fatalf("the standalone arms produced %d and %d message(s), want one each",
			len(plain.Messages), len(matching.Messages))
	}
	dagBinding := keepAll(dag)
	derived := dagBinding.records[0]
	if !reflect.DeepEqual(derived.message, matching.Messages[0]) {
		t.Fatalf("the pair is not indistinguishable: the derived row and the standalone row spelled "+
			"like its uuid differ:\nthe derived row: %+v\nthe recorded arm: %+v", derived.message, matching.Messages[0])
	}
	plainBinding := keepAll(plain)
	matchingBinding := keepAll(matching)
	for name, arm := range map[string]struct {
		binding sourceBinding
		row     boundRecord
	}{
		"the derived envelope row":                             {binding: dagBinding, row: derived},
		"a standalone envelope with its own uuid":              {binding: plainBinding, row: plainBinding.records[0]},
		"a standalone envelope spelled like the derived value": {binding: matchingBinding, row: matchingBinding.records[0]},
	} {
		if !arm.row.message.IsSystem {
			t.Errorf("%s is not marked system-injected: %+v", name, arm.row.message)
			continue
		}
		if id, established := arm.binding.occurrenceIdentity(arm.row.id); established {
			t.Errorf("%s: identity established as %q, want unestablished", name, id)
		}
		if _, established := arm.binding.onSourceLine(arm.row.id); established {
			t.Errorf("%s: membership established, want unestablished", name)
		}
	}
	if id, established := dagBinding.occurrenceIdentity(dagBinding.records[1].id); !established || id != craftedClaudeEnvelopeUUID {
		t.Errorf("the prompt beside the derived row lost its established identity (%q, %v)", id, established)
	}
}

// TestBindingRequiresAnUnambiguousOccurrence is T5b: a recorded uuid establishes a fact only where the
// read holds exactly one record naming it, and a call occurrence is named by the record's own handle --
// so a colliding uuid leaves both rows' identities and memberships unestablished while the exact call
// occurrence a recorded id belongs to stays answerable (0009c's handoff, Q-0009b-05). Two arms: a derived
// envelope value that a real child also records (the reader mints the derived value after branch
// selection, so the native DAG holds no duplicate), and a fallback read whose two call-bearing rows share
// one uuid.
func TestBindingRequiresAnUnambiguousOccurrence(t *testing.T) {
	t.Run("a recorded uuid colliding with a derived envelope value", func(t *testing.T) {
		conversation := readCraftedClaude(t, craftedClaudeSession, map[string]string{
			"-work-project/" + craftedClaudeSession + ".jsonl": craftedClaudeEnvelopeEntry() + craftedClaudeDerivedCollisionEntry(),
		})
		if conversation.Branch == nil || !conversation.Branch.Resolved || conversation.Branch.Joined {
			t.Fatalf("the crafted read's branch answer = %+v, want a resolvable unjoined DAG", conversation.Branch)
		}
		if len(conversation.Messages) != 3 {
			t.Fatalf("the read produced %d message(s), want 3 (hidden envelope row, prompt, colliding child)", len(conversation.Messages))
		}
		binding := keepAll(conversation)
		if len(binding.records) != 3 {
			t.Fatalf("the binding holds %d record(s), want 3", len(binding.records))
		}
		hidden, child := binding.records[0], binding.records[2]
		if child.message.SourceUUID != hidden.message.SourceUUID {
			t.Fatalf("the arm is not the collision it pins: the child's uuid is %q, the hidden row's %q",
				child.message.SourceUUID, hidden.message.SourceUUID)
		}
		for name, row := range map[string]boundRecord{
			"the synthesized envelope row":          hidden,
			"the real child naming the value twice": child,
		} {
			if id, established := binding.occurrenceIdentity(row.id); established {
				t.Errorf("%s: identity established as %q, want unestablished (two records name it)", name, id)
			}
			if _, established := binding.onSourceLine(row.id); established {
				t.Errorf("%s: membership established, want unestablished", name)
			}
		}
		if id, established := binding.occurrenceIdentity(binding.records[1].id); !established || id != craftedClaudeEnvelopeUUID {
			t.Errorf("the prompt's identity = (%q, %v), want its unique recorded uuid established", id, established)
		}
	})

	t.Run("call-bearing rows sharing one uuid", func(t *testing.T) {
		const sharedUUID = "cccccccc-0000-4000-8000-00000000000a"
		callEntry := func(id, stamp string) string {
			return craftedClaudeLine(`{"message":{"content":[{"type":"text","text":"running it"},{"type":"tool_use","id":"` + id + `","name":"Bash","input":{"command":"true"}}],"model":"claude-sonnet-4-5"},"timestamp":"2026-05-05T10:00:0` + stamp + `.000Z","type":"assistant","uuid":"` + sharedUUID + `","parentUuid":""}`)
		}
		resultsEntry := craftedClaudeLine(`{"message":{"content":[` +
			`{"type":"tool_result","tool_use_id":"toolu_shared_1","content":"one"},` +
			`{"type":"tool_result","tool_use_id":"toolu_shared_2","content":"two"}]},"timestamp":"2026-05-05T10:00:05.000Z","type":"user","uuid":"dddddddd-0000-4000-8000-00000000000b","parentUuid":""}`)
		conversation := readCraftedClaude(t, craftedClaudeSession, map[string]string{
			"-work-project/" + craftedClaudeSession + ".jsonl": callEntry("toolu_shared_1", "1") + callEntry("toolu_shared_2", "2") + resultsEntry,
		})
		if conversation.Branch == nil || conversation.Branch.Resolved {
			t.Fatalf("the crafted read's branch answer = %+v, want the reader's own fallback verdict", conversation.Branch)
		}
		binding := keepAll(conversation)
		for index, record := range binding.records {
			if record.message.SourceUUID == sharedUUID {
				if _, established := binding.occurrenceIdentity(record.id); established {
					t.Errorf("record %d: a call-bearing row's identity is established although two records name it", index)
				}
			}
		}
		for _, id := range []string{"toolu_shared_1", "toolu_shared_2"} {
			_, handle := boundResultByID(t, binding, id)
			facts, held := binding.result(handle)
			if !held {
				t.Fatalf("the result %q is not held by its own read's binding", id)
			}
			want := occurrenceOfCall(t, binding, id)
			if !facts.Linked || facts.Call != want {
				t.Errorf("the result %q links to %+v (linked %v), want the exact call occurrence %+v: the "+
					"carriers' shared uuid makes an identity ambiguous, not the call occurrence the read "+
					"recorded the id on", id, facts.Call, facts.Linked, want)
			}
			carrier := boundRecordByHandle(t, binding, want.Record)
			if carrier.message.SourceUUID != sharedUUID {
				t.Fatalf("the arm is not the shape it pins: the carrier's uuid is %q, want %q",
					carrier.message.SourceUUID, sharedUUID)
			}
			if _, established := binding.occurrenceIdentity(carrier.id); established {
				t.Errorf("the carrier of %q has an established identity although two records name its uuid", id)
			}
		}
	})
}

// TestBindingEstablishesARecordedCompactionBoundary is T2b: a compaction boundary is a real entry the
// reader records -- its uuid, its parent, and its place on the resolved line -- so the binding answers
// its identity and membership established, while the IDE-envelope rows (whose identity the reader
// repackages) stay unestablished. A blanket rejection of every system row fails this arm; dropping the
// envelope exclusion fails T5.
func TestBindingEstablishesARecordedCompactionBoundary(t *testing.T) {
	const session = "22222222-3333-4444-8555-666666666666"
	line := func(entry string) string { return entry + "\n" }
	content := line(`{"type":"user","uuid":"u1","parentUuid":"","timestamp":"2026-05-05T10:00:00.000Z","message":{"content":"hello"}}`) +
		line(`{"type":"user","isCompactSummary":true,"uuid":"u2","parentUuid":"u1","timestamp":"2026-05-05T10:00:01.000Z","isSidechain":false,"message":{"role":"user","content":[{"type":"text","text":"DAG compact summary"}]}}`) +
		line(`{"type":"user","uuid":"u3","parentUuid":"u2","timestamp":"2026-05-05T10:00:02.000Z","message":{"content":"after compact"}}`)
	conversation := readCraftedClaude(t, session, map[string]string{
		"-work-project/" + session + ".jsonl": content,
	})
	if conversation.Branch == nil || !conversation.Branch.Resolved || conversation.Branch.Joined {
		t.Fatalf("the crafted boundary read's branch answer = %+v, want resolved and not joined", conversation.Branch)
	}
	if len(conversation.Messages) != 3 {
		t.Fatalf("the read produced %d message(s), want 3 (prompt, boundary, follow-up)", len(conversation.Messages))
	}
	boundary := conversation.Messages[1]
	if !boundary.IsSystem || !boundary.IsCompactBoundary ||
		boundary.SourceUUID != "u2" || boundary.SourceParentUUID != "u1" {
		t.Fatalf("the boundary row = %+v, want the recorded u2 entry under u1", boundary)
	}
	binding := keepAll(conversation)
	boundBoundary := binding.records[1]
	if id, established := binding.occurrenceIdentity(boundBoundary.id); !established || id != "u2" {
		t.Errorf("the boundary's identity = (%q, %v), want %q established", id, established, "u2")
	}
	if onLine, established := binding.onSourceLine(boundBoundary.id); !established || !onLine {
		t.Errorf("the boundary's membership = (%v, %v), want established on the selected line", onLine, established)
	}
}

// TestBindingCarriesLinkedCallOccurrencesAndRecordedStatuses is T6, positive arm first: over an
// inherited Claude read, the exact call occurrence a result belongs to is carried, and an explicit
// `errored` status is preserved. The negative arms then show that removing, duplicating or
// un-recording an id or a status never yields an established link or a stated outcome -- the removal
// arm as a cut after the read, on the same binding, because the read's own ambiguity is permanent.
func TestBindingCarriesLinkedCallOccurrencesAndRecordedStatuses(t *testing.T) {
	conversation := readFixtureConversation(t, claudeToolingFixtureRef)
	binding := keepAll(conversation)
	erroredID, cleanID := "toolu_01Tooling00000000000000002", "toolu_01Tooling00000000000000001"
	_, erroredHandle := boundResultByID(t, binding, erroredID)
	facts, held := binding.result(erroredHandle)
	if !held {
		t.Fatalf("the errored result's occurrence is not held by its own read's binding")
	}
	if !facts.Linked {
		t.Fatalf("the errored result's call link is unestablished")
	}
	if want := occurrenceOfCall(t, binding, erroredID); facts.Call != want {
		t.Errorf("the errored result links to %+v, want the exact call occurrence %+v", facts.Call, want)
	}
	if !facts.Stated || facts.Status != "errored" {
		t.Errorf("the errored result's lifecycle = (%q stated %v), want the recorded word %q", facts.Status, facts.Stated, "errored")
	}
	_, cleanHandle := boundResultByID(t, binding, cleanID)
	cleanFacts, held := binding.result(cleanHandle)
	if !held {
		t.Fatalf("the clean result's occurrence is not held by its own read's binding")
	}
	if !cleanFacts.Linked {
		t.Fatalf("the clean result's call link is unestablished")
	}
	if want := occurrenceOfCall(t, binding, cleanID); cleanFacts.Call != want {
		t.Errorf("the clean result links to %+v, want %+v", cleanFacts.Call, want)
	}
	if cleanFacts.Stated {
		t.Errorf("the clean result's empty status field is stated as %q, want unestablished (nothing recorded)", cleanFacts.Status)
	}

	pair := func() []Message {
		return []Message{
			{Ordinal: 0, Role: "assistant", SourceUUID: "a1",
				ToolCalls: []ToolCall{{ToolUseID: "toolu_x", Name: "Read"}}},
			{Ordinal: 1, Role: "user", SourceUUID: "r2",
				ToolResults: []ToolResult{{ToolUseID: "toolu_x", Status: "errored", ContentRaw: "boom"}}},
		}
	}
	read := func(messages []Message) sourceBinding {
		return keepAll(Conversation{
			Source:   SourceIdentity{Provider: claudeCodeProvider},
			Fidelity: Fidelity{ReadFrom: transcriptRead},
			Messages: messages,
		})
	}
	linkOf := func(b sourceBinding) resultFacts {
		if len(b.records) != 2 || len(b.records[1].results) != 1 {
			t.Fatalf("the pair's binding holds %d record(s) and unexpected result handles: %+v", len(b.records), b.records)
		}
		facts, held := b.result(b.records[1].results[0])
		if !held {
			t.Fatalf("the pair's own result occurrence is not held by its binding")
		}
		return facts
	}
	baseline := pair()
	baselineBound := read(baseline)
	if facts := linkOf(baselineBound); !facts.Linked ||
		facts.Call != (callOccurrence{Record: baselineBound.records[0].id, Call: 0}) {
		t.Fatalf("the baseline pair's link = %+v, want the call on the carrier's own handle at index 0", facts)
	}
	// The read's answers are frozen once: a status word a caller writes into the document afterwards is
	// no longer the occurrence the read held, and the handle still answers the read's own stored facts,
	// while a second read of the mutated document minted its own handles.
	readBound := read(baseline)
	witness := linkOf(readBound)
	if !witness.Linked || !witness.Stated || witness.Status != "errored" {
		t.Fatalf("the read's own result occurrence = %+v, want it linked and its status stated before the mutations", witness)
	}
	frozenStatus := readBound.records[1].message.ToolResults[0].Status
	baseline[1].ToolResults[0].Status = "completed"
	baseline[1].ToolResults[0].ContentRaw = "a replacement"
	if facts := linkOf(readBound); facts != witness {
		t.Errorf("a document mutated after the read moved the answer behind its handle: %+v, want %+v", facts, witness)
	}
	if got := readBound.records[1].message.ToolResults[0].Status; got != frozenStatus {
		t.Errorf("the bound snapshot's own record moved with the document: status %q, want %q", got, frozenStatus)
	}
	second := read(baseline)
	if _, held := second.result(readBound.records[1].results[0]); held {
		t.Errorf("a second read's binding answered the first read's result handle")
	}
	withoutID := pair()
	withoutID[1].ToolResults[0].ToolUseID = ""
	if facts := linkOf(read(withoutID)); facts.Linked {
		t.Errorf("a result with no recorded id linked to %+v, want unestablished", facts.Call)
	}
	duplicated := pair()
	duplicated[0].ToolCalls = append(duplicated[0].ToolCalls, ToolCall{ToolUseID: "toolu_x", Name: "Grep"})
	if facts := linkOf(read(duplicated)); facts.Linked {
		t.Errorf("a result whose id two calls share linked to %+v, want unestablished", facts.Call)
	}
	ambiguousBinding := read(duplicated)
	if facts := linkOf(ambiguousBinding); facts.Linked {
		t.Fatalf("the duplicated pair's link = %+v, want unestablished before the cut", facts)
	}
	cut := []Message{duplicated[0], duplicated[1]}
	cut[0].ToolCalls = cut[0].ToolCalls[:1]
	if facts := linkOf(ambiguousBinding); facts.Linked {
		t.Errorf("after the cut removed one of the two same-id calls the binding links to %+v, want "+
			"unestablished (the read's own ambiguity is permanent)", facts.Call)
	}
	unknown := pair()
	unknown[1].ToolResults[0].ToolUseID = "toolu_elsewhere"
	if facts := linkOf(read(unknown)); facts.Linked {
		t.Errorf("a result naming no carried call linked to %+v, want unestablished", facts.Call)
	}
	unstated := pair()
	unstated[1].ToolResults[0].Status = ""
	if facts := linkOf(read(unstated)); facts.Stated {
		t.Errorf("a result with no recorded status states %q, want unestablished", facts.Status)
	}
	// The ids are the read's own spelling: a padded call id and an unpadded result id are two values,
	// and trimming one into the other would manufacture a pairing the transcript did not record.
	padded := pair()
	padded[0].ToolCalls[0].ToolUseID = " toolu_x "
	if facts := linkOf(read(padded)); facts.Linked {
		t.Errorf("a padded call id linked to %+v, want unestablished (the read's spelling is exact)", facts.Call)
	}
	otherDialect := keepAll(Conversation{
		Source:   SourceIdentity{Provider: "pi"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: pair(),
	})
	// The provenance is this read's own, so only the provider guard can keep this dialect's facts
	// unestablished: dropping the guard turns the assertions below red.
	if len(otherDialect.records) != 2 {
		t.Errorf("a provider dialect this increment does not characterize kept %d record(s), want the "+
			"read's 2 (the pass keeps every record)", len(otherDialect.records))
	}
	if otherDialect.characterized {
		t.Errorf("a provider dialect this increment does not characterize is characterized")
	}
	if id, established := otherDialect.occurrenceIdentity(otherDialect.records[0].id); established {
		t.Errorf("a provider dialect this increment does not characterize established the identity %q", id)
	}
	if _, established := otherDialect.onSourceLine(otherDialect.records[0].id); established {
		t.Errorf("a provider dialect this increment does not characterize established a membership")
	}
	uncharacterizedFacts, held := otherDialect.result(otherDialect.records[1].results[0])
	if !held {
		t.Errorf("the uncharacterized read's own result occurrence is not held by its binding")
	}
	if uncharacterizedFacts.Linked || uncharacterizedFacts.Stated {
		t.Errorf("a provider dialect this increment does not characterize established result facts: %+v",
			uncharacterizedFacts)
	}
	if _, held := otherDialect.result(resultHandle{}); held {
		t.Errorf("an uncharacterized dialect's binding answered the zero handle, want nothing held")
	}
}

// TestBindingWithholdsAnArchiveReadsFacts is D2's provenance boundary: the one read this increment
// characterizes is the carried reader's own read of the source's bytes (Fidelity.ReadFrom "source"), and
// an archive read is the inherited projection of stored rows -- its pairing and carrier removal can move
// a fact the direct read withheld, so it establishes nothing here. Two arms: the same document with its
// provenance relabelled to the archive, and a real archive projection of the same session, whose stored
// rows hold the identifiers the source read establishes.
func TestBindingWithholdsAnArchiveReadsFacts(t *testing.T) {
	source := readFixtureConversation(t, claudeToolingFixtureRef)
	sourceFacts := keepAll(source)
	if !sourceFacts.characterized {
		t.Fatalf("the source read of the tooling fixture is not characterized")
	}
	_, handle := boundResultByID(t, sourceFacts, "toolu_01Tooling00000000000000002")
	facts, held := sourceFacts.result(handle)
	if !held || !facts.Linked || !facts.Stated || facts.Status != "errored" {
		t.Fatalf("the source arm does not establish the facts the archive arms must withhold: %+v (held %v)",
			facts, held)
	}
	assertUnestablished := func(name string, binding sourceBinding) {
		t.Helper()
		if binding.characterized {
			t.Errorf("%s is characterized as the carried reader's own transcript read", name)
		}
		for index, record := range binding.records {
			if id, established := binding.occurrenceIdentity(record.id); established {
				t.Errorf("%s: record %d has an established identity %q", name, index, id)
			}
			if _, established := binding.onSourceLine(record.id); established {
				t.Errorf("%s: record %d has an established membership", name, index)
			}
			for _, resultHandle := range record.results {
				if resultFacts, held := binding.result(resultHandle); !held || resultFacts.Linked || resultFacts.Stated {
					t.Errorf("%s: record %d states result facts %+v (held %v), want unestablished",
						name, index, resultFacts, held)
				}
			}
		}
	}

	relabeled := source
	relabeled.Fidelity.ReadFrom = "archive"
	assertUnestablished("the archive-labelled transcript", keepAll(relabeled))

	cfg := fixtureConfig(t)
	sourcePath := fixturePath(t, filepath.Join("claude", "-home-user-code-tooling",
		claudeToolingFixtureRef.ID+".jsonl"))
	cfg = archiveFixtureCopy(t, cfg, sourcePath,
		filepath.Join("-home-user-code-tooling", claudeToolingFixtureRef.ID+".jsonl"))
	ctx := context.Background()
	archive, err := OpenArchive(ctx, cfg.DBPath)
	if err != nil {
		t.Fatalf("opening the archive: %v", err)
	}
	defer archive.Close()
	archived, err := archive.Read(ctx, claudeToolingFixtureRef)
	if err != nil {
		t.Fatalf("reading the archived tooling session: %v", err)
	}
	if archived.Fidelity.ReadFrom != "archive" {
		t.Fatalf("the archive read's provenance = %q, want the archive", archived.Fidelity.ReadFrom)
	}
	// The projection holds identities like the source read's; the gate, not an empty document, is what
	// withholds the facts. An arm over an archive the gate's own absence would not change would not pin
	// anything.
	identities := 0
	for _, message := range archived.Messages {
		if message.SourceUUID != "" {
			identities++
		}
	}
	if identities == 0 {
		t.Fatalf("the archived read names no record identity, so the arm cannot show what the gate withholds")
	}
	assertUnestablished("the inherited archive projection", keepAll(archived))
}

// TestBindingBindsFactsToSourceOccurrencesWithoutAPositionalCache is T9: facts are bound to the
// occurrences the read established -- each under a handle minted over the frozen snapshot -- and never
// to a position in a mutable document, so a document mutated, reordered or truncated after the read
// cannot panic a query or a writer, cannot move an answered fact, cannot mint a handle for a record the
// read never surfaced, and cannot be moved by a write through a token a consumer was handed.
func TestBindingBindsFactsToSourceOccurrencesWithoutAPositionalCache(t *testing.T) {
	conversation := readCraftedClaude(t, craftedClaudeSession, craftedClaudeDagFiles())
	binding := keepAll(conversation)
	if len(binding.records) != len(conversation.Messages) {
		t.Fatalf("the binding holds %d record(s), the read surfaced %d", len(binding.records), len(conversation.Messages))
	}
	seen := map[recordHandle]struct{}{}
	for index, record := range binding.records {
		if _, duplicate := seen[record.id]; duplicate {
			t.Fatalf("two bound records share the handle %+v", record.id)
		}
		seen[record.id] = struct{}{}
		if !reflect.DeepEqual(record.message, conversation.Messages[index]) {
			t.Errorf("bound record %d is not the read's own record:\n%+v\nwant\n%+v", index, record.message, conversation.Messages[index])
		}
	}
	prompt := binding.records[1]
	if id, established := binding.occurrenceIdentity(prompt.id); !established || id != craftedClaudeEnvelopeUUID {
		t.Fatalf("the prompt's identity = (%q, %v) before the mutation, want established", id, established)
	}

	mutated := conversation
	mutated.Messages = append([]Message(nil), conversation.Messages...)
	mutated.Messages[1].SourceUUID = ""
	mutated.Messages[1].Content = "an edited record"
	mutated.Messages[0], mutated.Messages[2] = mutated.Messages[2], mutated.Messages[0]
	if id, established := binding.occurrenceIdentity(prompt.id); !established || id != craftedClaudeEnvelopeUUID {
		t.Errorf("after the document was edited and reordered the prompt's handle answers (%q, %v), "+
			"want the read's own frozen answer", id, established)
	}
	if onLine, established := binding.onSourceLine(prompt.id); !established || !onLine {
		t.Errorf("after the document was edited and reordered the prompt's membership = (%v, %v), "+
			"want the read's own frozen answer", onLine, established)
	}
	if !reflect.DeepEqual(binding.records[1].message, conversation.Messages[1]) {
		t.Errorf("the snapshot's own record moved with the edited document:\n%+v\nwant\n%+v",
			binding.records[1].message, conversation.Messages[1])
	}
	truncated := conversation
	truncated.Messages = append([]Message(nil), conversation.Messages[:1]...)
	for index, record := range binding.records {
		if _, held := binding.record(record.id); !held {
			t.Errorf("truncating the document dropped bound record %d from its own snapshot", index)
		}
	}
	if _, err := ConvertToCodexRollout(truncated, CodexTargetOptions{Now: keepAllProbeAt(0)}); err != nil {
		t.Fatalf("converting the mutated document: %v", err)
	}

	t.Run("a result occurrence is the record the read held", func(t *testing.T) {
		const session = "33333333-4444-4555-8666-777777777777"
		content := craftedClaudeLine(`{"cwd":"/work/project","message":{"content":"run it"},"sessionId":"`+session+`","timestamp":"2026-05-05T10:00:00.000Z","type":"user","version":"1.0.30","uuid":"e1111111-0000-4000-8000-000000000001","parentUuid":""}`) +
			craftedClaudeLine(`{"message":{"content":[{"type":"text","text":"running"},{"type":"tool_use","id":"toolu_occurrence","name":"Bash","input":{"command":"true"}}],"model":"claude-sonnet-4-5"},"timestamp":"2026-05-05T10:00:01.000Z","type":"assistant","uuid":"e1111111-0000-4000-8000-000000000002","parentUuid":"e1111111-0000-4000-8000-000000000001"}`) +
			craftedClaudeLine(`{"message":{"content":[{"type":"tool_result","tool_use_id":"toolu_occurrence","is_error":true,"content":"boom"}]},"timestamp":"2026-05-05T10:00:02.000Z","type":"user","uuid":"e1111111-0000-4000-8000-000000000003","parentUuid":"e1111111-0000-4000-8000-000000000002"}`)
		tooled := readCraftedClaude(t, session, map[string]string{
			"-work-project/" + session + ".jsonl": content,
		})
		toolBinding := keepAll(tooled)
		_, resultHandleOf := boundResultByID(t, toolBinding, "toolu_occurrence")
		facts, held := toolBinding.result(resultHandleOf)
		if !held || !facts.Linked || !facts.Stated || facts.Status != "errored" {
			t.Fatalf("the read's own result occurrence = %+v (held %v), want it linked with its recorded status", facts, held)
		}
		carrier := boundRecordByUUID(t, toolBinding, "e1111111-0000-4000-8000-000000000003")
		editedRecord := carrier.message
		editedRecord.ToolResults = append([]ToolResult(nil), editedRecord.ToolResults...)
		editedRecord.ToolResults[0].Status = "completed"
		editedMessages := append([]Message(nil), tooled.Messages[:len(tooled.Messages)-1]...)
		editedMessages = append(editedMessages, editedRecord)
		otherRead := keepAll(Conversation{
			Source:   SourceIdentity{Provider: claudeCodeProvider},
			Fidelity: Fidelity{ReadFrom: transcriptRead},
			Messages: editedMessages,
		})
		if _, held := otherRead.result(resultHandleOf); held {
			t.Errorf("a read of an edited document answered the first read's result handle")
		}
		keptRead := keepAll(Conversation{
			Source:   SourceIdentity{Provider: claudeCodeProvider},
			Fidelity: Fidelity{ReadFrom: transcriptRead},
			Messages: append([]Message(nil), tooled.Messages...),
		})
		_, keptHandle := boundResultByID(t, keptRead, "toolu_occurrence")
		if facts, held := keptRead.result(keptHandle); !held || !facts.Linked || facts.Status != "errored" {
			t.Errorf("the kept result occurrence = %+v (held %v) after a cut, want the read's established answer", facts, held)
		}

		returned, held := toolBinding.record(carrier.id)
		if !held {
			t.Fatalf("the binding did not answer the carrier's own handle")
		}
		mintedResultHandle := returned.results[0]
		// A consumer handed a returned record holds its occurrence tokens by pointer; writing through one
		// -- the mutation value-cloning cannot express -- must move nothing the binding reads, so every
		// handle it minted keeps answering.
		returned.id.occurrence.index++
		returned.results[0].occurrence.index += 100
		returned.message.ToolResults[0] = ToolResult{ToolUseID: "toolu_replaced", Status: "completed"}
		returned.results[0] = resultHandle{}
		again, held := toolBinding.record(carrier.id)
		if !held {
			t.Fatalf("the binding stopped answering the carrier's handle after a consumer wrote through the " +
				"tokens it returned")
		}
		if !reflect.DeepEqual(again.message, tooled.Messages[carrier.id.index]) {
			t.Errorf("a consumer replacing a result on the record it was returned moved the snapshot's own "+
				"record:\n%+v\nwant\n%+v", again.message, tooled.Messages[carrier.id.index])
		}
		if len(again.results) != 1 || again.results[0] != mintedResultHandle {
			t.Errorf("a consumer replacing a result handle on the record it was returned moved the snapshot's "+
				"own handles: %+v", again.results)
		}
		if facts, held := toolBinding.result(resultHandleOf); !held || !facts.Linked || facts.Status != "errored" {
			t.Errorf("the read's result handle answers %+v (held %v) after a consumer wrote through the "+
				"tokens it was returned, want the read's own frozen answer", facts, held)
		}

		// The binding's own record slots share nothing with the frozen document another answer reads
		// from: replacing one slot's tool result -- the write a route could reach if it named the
		// concrete binding instead of the boundSource surface it is handed -- leaves the next snapshot()
		// and the read's facts for that occurrence exactly as the read returned them. Under a bound
		// record sharing its tool-result slice with the document, the snapshot would carry the
		// replacement while result() still answered the read's link and status: the incoherence this
		// arm catches.
		toolBinding.records[carrier.id.index].message.ToolResults[0] = ToolResult{ToolUseID: "toolu_replaced", Status: "completed"}
		frozen := toolBinding.snapshot()
		if !reflect.DeepEqual(frozen.Messages[carrier.id.index].ToolResults, tooled.Messages[carrier.id.index].ToolResults) {
			t.Errorf("a write into the binding's own record slot moved the snapshot's document:\n%+v\nwant\n%+v",
				frozen.Messages[carrier.id.index].ToolResults, tooled.Messages[carrier.id.index].ToolResults)
		}
		if facts, held := toolBinding.result(resultHandleOf); !held || !facts.Linked || facts.Status != "errored" {
			t.Errorf("the read's result occurrence = %+v (held %v) after a write into the binding's record slot, "+
				"want the read's own link and status", facts, held)
		}

		// Every answer crossing the boundary is detached: a write through a returned snapshot copy moves
		// nothing the next call answers.
		copied := toolBinding.snapshot()
		copied.Messages[carrier.id.index].ToolResults[0] = ToolResult{ToolUseID: "toolu_replaced", Status: "completed"}
		fresh := toolBinding.snapshot()
		if !reflect.DeepEqual(fresh.Messages[carrier.id.index].ToolResults, tooled.Messages[carrier.id.index].ToolResults) {
			t.Errorf("a write through a returned snapshot copy moved the next snapshot:\n%+v\nwant\n%+v",
				fresh.Messages[carrier.id.index].ToolResults, tooled.Messages[carrier.id.index].ToolResults)
		}
	})
}

// TestBindingAnswersTheRecordsTheReadSurfacedNotTheSourcesEntryInventory pins D2's scope boundary: the
// read's branch walk can supersede a same-uuid retry sibling before the keep-all pass sees anything, and
// nothing this side of the read separates that input from one whose transcript never held the sibling --
// the two reads are asserted identical here -- so a file-level uniqueness answer is a declared limit
// (docs/goals/archive/0009b-source-binding.md): the binding's identity rule counts the records the
// read surfaced, and the answer a source's own entry inventory could give arrives by the carried
// reader exposing it upstream, never by a transcript heuristic here. The arms are replaced together
// when that read lands: the pruned arm must then answer unestablished while this one keeps its
// identity.
func TestBindingAnswersTheRecordsTheReadSurfacedNotTheSourcesEntryInventory(t *testing.T) {
	sibling := craftedClaudeLine(`{"message":{"content":[{"text":"the retried answer","type":"text"}],"model":"claude-sonnet-4-5"},"timestamp":"2026-05-05T10:00:03.000Z","type":"assistant","uuid":"uuuuuuuu-0000-4000-8000-00000000d001","parentUuid":"` + craftedClaudeEnvelopeUUID + `"}`)
	superseded := craftedClaudeLine(`{"message":{"content":[{"text":"the first attempt","type":"text"}],"model":"claude-sonnet-4-5"},"timestamp":"2026-05-05T10:00:02.000Z","type":"assistant","uuid":"uuuuuuuu-0000-4000-8000-00000000d001","parentUuid":"` + craftedClaudeEnvelopeUUID + `"}`)
	pruned := readCraftedClaude(t, craftedClaudeSession, map[string]string{
		"-work-project/" + craftedClaudeSession + ".jsonl": craftedClaudeEnvelopeEntry() + superseded + sibling,
	})
	alone := readCraftedClaude(t, craftedClaudeSession, map[string]string{
		"-work-project/" + craftedClaudeSession + ".jsonl": craftedClaudeEnvelopeEntry() + sibling,
	})
	if !reflect.DeepEqual(pruned.Messages, alone.Messages) {
		t.Fatalf("the pruned read and the siblingless read are not identical:\nthe pruned arm: %+v\nthe "+
			"siblingless arm: %+v", pruned.Messages, alone.Messages)
	}
	prunedFacts := keepAll(pruned)
	aloneFacts := keepAll(alone)
	if len(prunedFacts.records) == 0 || len(aloneFacts.records) == 0 {
		t.Fatalf("a read's binding holds no records: pruned %d, siblingless %d",
			len(prunedFacts.records), len(aloneFacts.records))
	}
	survivor := prunedFacts.records[len(prunedFacts.records)-1]
	siblingless := aloneFacts.records[len(aloneFacts.records)-1]
	identity, established := prunedFacts.occurrenceIdentity(survivor.id)
	aloneIdentity, aloneEstablished := aloneFacts.occurrenceIdentity(siblingless.id)
	if !established || !aloneEstablished || identity != aloneIdentity {
		t.Errorf("the two identical reads answered differently (pruned %q established %v, siblingless "+
			"%q established %v): no ccc-side rule can separate them, so a one-sided answer is a "+
			"transcript heuristic rather than a read fact", identity, established, aloneIdentity, aloneEstablished)
	}
	if onLine, known := prunedFacts.onSourceLine(survivor.id); !known || !onLine {
		t.Errorf("the survivor's membership = (%v, %v), want the resolved walk's established answer "+
			"over the records the read surfaced", onLine, known)
	}
}

func boundRecordByHandle(t *testing.T, binding sourceBinding, id recordHandle) boundRecord {
	t.Helper()
	for _, record := range binding.records {
		if record.id == id {
			return record
		}
	}
	t.Fatalf("the binding holds no record under handle %+v", id)
	return boundRecord{}
}

func occurrenceOfCall(t *testing.T, binding sourceBinding, id string) callOccurrence {
	t.Helper()
	found, count := callOccurrence{}, 0
	for _, record := range binding.records {
		for callIndex, call := range record.message.ToolCalls {
			if call.ToolUseID == id {
				found, count = callOccurrence{Record: record.id, Call: callIndex}, count+1
			}
		}
	}
	if count == 0 {
		t.Fatalf("no call carries id %q", id)
	}
	return found
}

// TestBindingHandsOutDetachedCallUnits pins the accessor's detachment for the Codex characterization's
// own field: a consumer that edits the call-unit slice it was handed cannot move the snapshot's answer.
func TestBindingHandsOutDetachedCallUnits(t *testing.T) {
	const callID = "call_detached_units"
	conversation := testConversation(
		Message{Ordinal: 0, Role: "assistant", Content: "patch", Dialogue: "patch",
			DialogueProjected: true,
			ToolCalls: []ToolCall{
				{ToolUseID: callID, Name: "apply_patch", InputJSON: `{"patch":"a.go b.go"}`},
				{ToolUseID: callID, Name: "apply_patch", InputJSON: `{"patch":"a.go b.go"}`},
			},
			ToolResults: []ToolResult{{ToolUseID: callID, ContentRaw: "done", ContentSize: 4}}},
	)
	conversation.Source.Provider = codexProvider
	conversation.Fidelity = Fidelity{ReadFrom: transcriptRead}
	binding := keepAll(conversation)
	held, ok := binding.record(binding.records[0].id)
	if !ok || len(held.callUnits) != 2 || held.callUnits[0] != held.callUnits[1] {
		t.Fatalf("the record's call units = %+v (held %v), want the read's two rows on one unit",
			held.callUnits, ok)
	}
	held.callUnits[0] = callOccurrence{Call: 99}
	held.callUnits[1] = callOccurrence{Call: 98}
	again, ok := binding.record(binding.records[0].id)
	if !ok {
		t.Fatal("the record is no longer held")
	}
	if again.callUnits[0].Call != 0 || again.callUnits[1].Call != 0 {
		t.Errorf("the snapshot's call units moved with the consumer's slice: %+v", again.callUnits)
	}
}
