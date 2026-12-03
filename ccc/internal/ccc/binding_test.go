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
	hidden, prompt, answer := conversation.Messages[0], conversation.Messages[1], conversation.Messages[2]
	if !hidden.IsSystem {
		t.Fatalf("the synthesized envelope row is not marked system-injected: %+v", hidden)
	}
	if id, established := binding.occurrenceIdentity(hidden); established {
		t.Errorf("the synthesized row's identity is established as %q, want unestablished", id)
	}
	if _, established := binding.onSourceLine(hidden); established {
		t.Errorf("the synthesized row's membership is established, want unestablished")
	}
	if id, established := binding.occurrenceIdentity(prompt); !established || id != craftedClaudeEnvelopeUUID {
		t.Errorf("the prompt's identity = %q (established %v), want the entry's own uuid %q", id, established, craftedClaudeEnvelopeUUID)
	}
	if onLine, established := binding.onSourceLine(prompt); !established || !onLine {
		t.Errorf("the prompt's membership = (%v established %v), want it established on the selected line", onLine, established)
	}
	if onLine, established := binding.onSourceLine(answer); !established || !onLine {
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
	for index, message := range fallback.Messages {
		if _, established := binding.onSourceLine(message); established {
			t.Errorf("message %d of a fallback read has an established membership, want unestablished", index)
		}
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
	if id, established := binding.occurrenceIdentity(hook); !established || id != hook.SourceUUID {
		t.Errorf("the hook row's identity = (%q, %v), want its recorded uuid established", id, established)
	}
	if _, established := binding.onSourceLine(hook); established {
		t.Errorf("the hook row's membership is established, want unestablished (the reader spliced the " +
			"row in by timestamp after its branch walk and routed its unresolved parent to the main " +
			"result by default)")
	}
	if onLine, established := binding.onSourceLine(conversation.Messages[1]); !established || !onLine {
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
	for index, message := range joined.Messages {
		if _, established := binding.onSourceLine(message); established {
			t.Errorf("joined message %d has an established membership, want unestablished (the head's "+
				"verdict is no per-member verdict)", index)
		}
	}
	if headOnly.Branch == nil || !headOnly.Branch.Resolved || headOnly.Branch.Joined {
		t.Fatalf("the unjoined head's branch answer = %+v, want resolved and not joined", headOnly.Branch)
	}
	control := keepAll(headOnly)
	if onLine, established := control.onSourceLine(headOnly.Messages[1]); !established || !onLine {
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
	derived := dag.Messages[0]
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
	if matching.Messages[0].SourceUUID != derived.SourceUUID {
		t.Fatalf("the pair is not indistinguishable: the derived row's uuid is %q, the recorded one %q",
			derived.SourceUUID, matching.Messages[0].SourceUUID)
	}
	for name, arm := range map[string]struct {
		binding sourceBinding
		row     Message
	}{
		"the derived envelope row":                             {binding: keepAll(dag), row: derived},
		"a standalone envelope with its own uuid":              {binding: keepAll(plain), row: plain.Messages[0]},
		"a standalone envelope spelled like the derived value": {binding: keepAll(matching), row: matching.Messages[0]},
	} {
		if !arm.row.IsSystem {
			t.Errorf("%s is not marked system-injected: %+v", name, arm.row)
			continue
		}
		if id, established := arm.binding.occurrenceIdentity(arm.row); established {
			t.Errorf("%s: identity established as %q, want unestablished", name, id)
		}
		if _, established := arm.binding.onSourceLine(arm.row); established {
			t.Errorf("%s: membership established, want unestablished", name)
		}
	}
	if id, established := keepAll(dag).occurrenceIdentity(dag.Messages[1]); !established || id != craftedClaudeEnvelopeUUID {
		t.Errorf("the prompt beside the derived row lost its established identity (%q, %v)", id, established)
	}
}

// TestBindingRequiresAnUnambiguousOccurrence is T5b: a recorded uuid establishes a fact only where the
// read holds exactly one record naming it, and a call occurrence only where its containing record's
// identity is that unambiguous recorded one. Two arms: a derived envelope value that a real child also
// records (the reader mints the derived value after branch selection, so the native DAG holds no
// duplicate), and a fallback read whose two call-bearing rows share one uuid.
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
		hidden, prompt, child := conversation.Messages[0], conversation.Messages[1], conversation.Messages[2]
		if child.SourceUUID != hidden.SourceUUID {
			t.Fatalf("the arm is not the collision it pins: the child's uuid is %q, the hidden row's %q",
				child.SourceUUID, hidden.SourceUUID)
		}
		binding := keepAll(conversation)
		for name, row := range map[string]Message{
			"the synthesized envelope row":          hidden,
			"the real child naming the value twice": child,
		} {
			if id, established := binding.occurrenceIdentity(row); established {
				t.Errorf("%s: identity established as %q, want unestablished (two records name it)", name, id)
			}
			if _, established := binding.onSourceLine(row); established {
				t.Errorf("%s: membership established, want unestablished", name)
			}
		}
		if id, established := binding.occurrenceIdentity(prompt); !established || id != craftedClaudeEnvelopeUUID {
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
		for _, message := range conversation.Messages {
			if message.SourceUUID == sharedUUID {
				if _, established := binding.occurrenceIdentity(message); established {
					t.Errorf("a call-bearing row's identity is established although two records name it")
				}
			}
		}
		for _, id := range []string{"toolu_shared_1", "toolu_shared_2"} {
			message, result := resultOccurrence(t, conversation.Messages, id)
			facts := binding.resolveResult(message, result)
			if facts.Linked {
				t.Errorf("the result %q linked to %+v, want unestablished: its call rides a uuid two rows share", id, facts.Call)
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
	if id, established := binding.occurrenceIdentity(boundary); !established || id != "u2" {
		t.Errorf("the boundary's identity = (%q, %v), want %q established", id, established, "u2")
	}
	if onLine, established := binding.onSourceLine(boundary); !established || !onLine {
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
	erroredRecord, errored := resultOccurrence(t, conversation.Messages, erroredID)
	facts := binding.resolveResult(erroredRecord, errored)
	if !facts.Linked {
		t.Fatalf("the errored result's call link is unestablished")
	}
	if want := occurrenceOfCall(t, conversation.Messages, erroredID); facts.Call != want {
		t.Errorf("the errored result links to %+v, want the exact call occurrence %+v", facts.Call, want)
	}
	if !facts.Stated || facts.Status != "errored" {
		t.Errorf("the errored result's lifecycle = (%q stated %v), want the recorded word %q", facts.Status, facts.Stated, "errored")
	}
	cleanRecord, clean := resultOccurrence(t, conversation.Messages, cleanID)
	cleanFacts := binding.resolveResult(cleanRecord, clean)
	if !cleanFacts.Linked {
		t.Fatalf("the clean result's call link is unestablished")
	}
	if want := occurrenceOfCall(t, conversation.Messages, cleanID); cleanFacts.Call != want {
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
	link := func(messages []Message, result ToolResult) resultFacts {
		return keepAll(Conversation{Source: SourceIdentity{Provider: claudeCodeProvider}, Messages: messages}).
			resolveResult(messages[1], result)
	}
	baseline := pair()
	if facts := link(baseline, baseline[1].ToolResults[0]); !facts.Linked || facts.Call != (callOccurrence{MessageID: "a1", Call: 0}) {
		t.Fatalf("the baseline pair's link = %+v, want the call at {a1 0}", facts)
	}
	// The read's answers are materialised once: a status word a caller writes into the read's own
	// result value afterwards, and a replacement result occurrence with the same recorded id, are not
	// the occurrence the read held, so neither inherits the read's lifecycle or link.
	readBound := keepAll(Conversation{Source: SourceIdentity{Provider: claudeCodeProvider}, Messages: baseline})
	witness := readBound.resolveResult(baseline[1], baseline[1].ToolResults[0])
	if !witness.Linked || !witness.Stated || witness.Status != "errored" {
		t.Fatalf("the read's own result occurrence = %+v, want it linked and its status stated before the mutations", witness)
	}
	upgraded := baseline[1].ToolResults[0]
	upgraded.Status = "completed"
	if facts := readBound.resolveResult(baseline[1], upgraded); facts.Stated {
		t.Errorf("a status word the read never held is answered as stated: %+v", facts)
	}
	replacement := ToolResult{ToolUseID: "toolu_x", ContentRaw: "a replacement", Status: "completed"}
	if facts := readBound.resolveResult(baseline[1], replacement); facts.Linked || facts.Stated {
		t.Errorf("a replacement result occurrence the read never held answered %+v, want unestablished", facts)
	}
	withoutID := pair()
	withoutID[1].ToolResults[0].ToolUseID = ""
	if facts := link(withoutID, withoutID[1].ToolResults[0]); facts.Linked {
		t.Errorf("a result with no recorded id linked to %+v, want unestablished", facts.Call)
	}
	duplicated := pair()
	duplicated[0].ToolCalls = append(duplicated[0].ToolCalls, ToolCall{ToolUseID: "toolu_x", Name: "Grep"})
	if facts := link(duplicated, duplicated[1].ToolResults[0]); facts.Linked {
		t.Errorf("a result whose id two calls share linked to %+v, want unestablished", facts.Call)
	}
	ambiguousBinding := keepAll(Conversation{Source: SourceIdentity{Provider: claudeCodeProvider}, Messages: duplicated})
	if facts := ambiguousBinding.resolveResult(duplicated[1], duplicated[1].ToolResults[0]); facts.Linked {
		t.Fatalf("the duplicated pair's link = %+v, want unestablished before the cut", facts)
	}
	cut := []Message{duplicated[0], duplicated[1]}
	cut[0].ToolCalls = cut[0].ToolCalls[:1]
	if facts := ambiguousBinding.resolveResult(cut[1], cut[1].ToolResults[0]); facts.Linked {
		t.Errorf("after the cut removed one of the two same-id calls the binding links to %+v, want "+
			"unestablished (the read's own ambiguity is permanent)", facts.Call)
	}
	unknown := pair()
	unknown[1].ToolResults[0].ToolUseID = "toolu_elsewhere"
	if facts := link(unknown, unknown[1].ToolResults[0]); facts.Linked {
		t.Errorf("a result naming no carried call linked to %+v, want unestablished", facts.Call)
	}
	unstated := pair()
	unstated[1].ToolResults[0].Status = ""
	if facts := link(unstated, unstated[1].ToolResults[0]); facts.Stated {
		t.Errorf("a result with no recorded status states %q, want unestablished", facts.Status)
	}
	otherDialect := pair()
	otherBinding := keepAll(Conversation{Source: SourceIdentity{Provider: "pi"}, Messages: otherDialect})
	if facts := otherBinding.resolveResult(otherDialect[1], otherDialect[1].ToolResults[0]); facts.Linked || facts.Stated {
		t.Errorf("a provider dialect this increment does not characterize answered %+v, want unestablished", facts)
	}
}

// TestBindingBindsFactsToSourceOccurrencesWithoutAPositionalCache is T9: facts are bound to the
// occurrences the read established and never to a position in the document's slice, so a replacement
// row a caller adds -- a fresh uuid, a repeated uuid, an equal-valued result in a different record --
// is answered unestablished, never with a read record's answer, and a document mutated or truncated
// after the read cannot panic a query or a writer.
func TestBindingBindsFactsToSourceOccurrencesWithoutAPositionalCache(t *testing.T) {
	conversation := readCraftedClaude(t, craftedClaudeSession, craftedClaudeDagFiles())
	binding := keepAll(conversation)
	prompt := conversation.Messages[1]
	if id, established := binding.occurrenceIdentity(prompt); !established || id != craftedClaudeEnvelopeUUID {
		t.Fatalf("the prompt's identity = (%q, %v) before the mutation, want established", id, established)
	}
	replacement := Message{Ordinal: 9, Role: "assistant", SourceUUID: "uuuuuuuu-0000-4000-8000-0000000000ff"}
	if id, established := binding.occurrenceIdentity(replacement); established {
		t.Errorf("a replacement row the read never held has an established identity %q", id)
	}
	if _, established := binding.onSourceLine(replacement); established {
		t.Errorf("a replacement row the read never held has an established membership")
	}
	repeatedIdentity := Message{Ordinal: 9, Role: "assistant", Content: "a replacement row",
		SourceUUID: craftedClaudeEnvelopeUUID}
	if id, established := binding.occurrenceIdentity(repeatedIdentity); established {
		t.Errorf("a replacement row repeating the prompt's recorded uuid has an established identity %q", id)
	}
	if _, established := binding.onSourceLine(repeatedIdentity); established {
		t.Errorf("a replacement row repeating the prompt's recorded uuid has an established membership")
	}
	mutated := conversation
	mutated.Messages = append([]Message(nil), conversation.Messages...)
	mutated.Messages[1].SourceUUID = ""
	if id, established := binding.occurrenceIdentity(mutated.Messages[1]); established {
		t.Errorf("after the identity was cleared the binding answers %q (established), want unestablished", id)
	}
	if _, established := binding.onSourceLine(mutated.Messages[1]); established {
		t.Errorf("after the identity was cleared the binding still establishes the membership")
	}
	truncated := conversation
	truncated.Messages = append([]Message(nil), conversation.Messages[:1]...)
	for index, message := range truncated.Messages {
		if _, established := binding.onSourceLine(message); established {
			t.Errorf("truncated message %d's membership is established, want unestablished", index)
		}
	}
	kept := conversation
	kept.Messages = append([]Message(nil), conversation.Messages[:2]...)
	if onLine, established := binding.onSourceLine(kept.Messages[1]); !established || !onLine {
		t.Errorf("the kept prompt's membership = (%v, %v) after the document was truncated, want the "+
			"read's established answer", onLine, established)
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
		carrier, result := resultOccurrence(t, tooled.Messages, "toolu_occurrence")
		facts := toolBinding.resolveResult(carrier, result)
		if !facts.Linked || !facts.Stated || facts.Status != "errored" {
			t.Fatalf("the read's own result occurrence = %+v, want it linked with its recorded status", facts)
		}
		otherRecord := Message{Ordinal: 9, Role: "user", ToolResults: []ToolResult{result}}
		if facts := toolBinding.resolveResult(otherRecord, result); facts.Linked || facts.Stated {
			t.Errorf("an equal-valued result in another record answered %+v, want unestablished", facts)
		}
		repeatedRecord := Message{Ordinal: 9, Role: "user", SourceUUID: carrier.SourceUUID,
			ToolResults: []ToolResult{result}}
		if facts := toolBinding.resolveResult(repeatedRecord, result); facts.Linked || facts.Stated {
			t.Errorf("a replacement record repeating the carrier's uuid answered %+v, want unestablished", facts)
		}
		edited := result
		edited.Status = "completed"
		if facts := toolBinding.resolveResult(carrier, edited); facts.Linked || facts.Stated {
			t.Errorf("an edited result value answered %+v, want unestablished", facts)
		}
		cutMessages := append([]Message(nil), tooled.Messages...)
		keptCarrier, keptResult := resultOccurrence(t, cutMessages, "toolu_occurrence")
		if facts := toolBinding.resolveResult(keptCarrier, keptResult); !facts.Linked || facts.Status != "errored" {
			t.Errorf("the kept result occurrence = %+v after a cut, want the read's established answer", facts)
		}
	})
}

// TestBindingAnswersTheRecordsTheReadSurfacedNotTheSourcesEntryInventory pins D2's scope boundary: the
// read's branch walk can supersede a same-uuid retry sibling before the keep-all pass sees anything, and
// nothing this side of the read separates that input from one whose transcript never held the sibling --
// the two reads are asserted identical here -- so a file-level uniqueness answer is a declared limit
// (docs/goals/0009b-source-binding.md): the binding's identity rule counts the records the read
// surfaced, and the answer a source's own entry inventory could give arrives by the carried reader
// exposing it upstream, never by a transcript heuristic here. The arms are replaced together when that
// read lands: the pruned arm must then answer unestablished while this one keeps its identity.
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
	survivor := pruned.Messages[len(pruned.Messages)-1]
	siblingless := alone.Messages[len(alone.Messages)-1]
	prunedFacts := keepAll(pruned)
	aloneFacts := keepAll(alone)
	identity, established := prunedFacts.occurrenceIdentity(survivor)
	aloneIdentity, aloneEstablished := aloneFacts.occurrenceIdentity(siblingless)
	if !established || !aloneEstablished || identity != aloneIdentity {
		t.Errorf("the two identical reads answered differently (pruned %q established %v, siblingless "+
			"%q established %v): no ccc-side rule can separate them, so a one-sided answer is a "+
			"transcript heuristic rather than a read fact", identity, established, aloneIdentity, aloneEstablished)
	}
	if onLine, known := prunedFacts.onSourceLine(survivor); !known || !onLine {
		t.Errorf("the survivor's membership = (%v, %v), want the resolved walk's established answer "+
			"over the records the read surfaced", onLine, known)
	}
}

func occurrenceOfCall(t *testing.T, messages []Message, id string) callOccurrence {
	t.Helper()
	found, count := callOccurrence{}, 0
	for _, message := range messages {
		for callIndex, call := range message.ToolCalls {
			if call.ToolUseID == id {
				found, count = callOccurrence{MessageID: message.SourceUUID, Call: callIndex}, count+1
			}
		}
	}
	if count == 0 {
		t.Fatalf("no call carries id %q", id)
	}
	if found.MessageID == "" {
		t.Fatalf("the call carrying id %q travels on a message with no recorded identity", id)
	}
	return found
}

func resultOccurrence(t *testing.T, messages []Message, id string) (Message, ToolResult) {
	t.Helper()
	for _, message := range messages {
		for _, result := range message.ToolResults {
			if result.ToolUseID == id {
				return message, result
			}
		}
	}
	t.Fatalf("no result carries id %q", id)
	return Message{}, ToolResult{}
}
