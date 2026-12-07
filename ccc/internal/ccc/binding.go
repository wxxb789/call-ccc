package ccc

import (
	"strings"

	"go.kenn.io/agentsview/internal/parser"
)

// claudeCodeProvider is the provider label of the one source whose record semantics this increment
// characterizes (a Claude Code transcript), taken from the inherited registry so the label cannot drift
// from the parser's own name for it.
const claudeCodeProvider = string(parser.AgentClaude)

// codexProvider is the provider label of the Codex rollout, the second source whose record semantics a
// route increment characterizes (goal 0021). It is taken from the same registry for the same reason.
const codexProvider = string(parser.AgentCodex)

// transcriptRead is the provenance a document states when a carried reader produced it from the source's
// own bytes (conversation.go's Fidelity.ReadFrom): the provenance every characterized read states. An archive
// read is the inherited projection of stored rows, not that read, and a document stating none is not
// shown to be one, so neither establishes any fact here.
const transcriptRead = "source"

// archiveRead is the provenance an archive projection states (archive.go's Fidelity.ReadFrom): rows the
// inherited projection stored, never the source's own bytes.
const archiveRead = "archive"

// claudeEnvelopeSubtypes are the source_subtype values the carried Claude reader gives the rows it
// builds from an IDE-context envelope (agentsview/internal/parser/claude.go's classifyClaudeSystemMessage
// and claudeIDEEnvelopeMessage, whose SourceUUID the reader derives from the entry's own): whether the
// uuid such a row shows is the reader's derived value or an entry's own cannot be told from the row, so
// no occurrence identity is attributed to it. An upstream update that adds another envelope tag names it
// here (docs/upstream.md's update procedure).
var claudeEnvelopeSubtypes = map[string]struct{}{
	"ide_opened_file": {},
	"ide_selection":   {},
}

// recordHandle and resultHandle are the bound snapshot's own unforgeable names for the record and result
// occurrences it holds: an opaque occurrence token, minted once per surfaced occurrence inside keepAll
// and answered only where the very token is the one this binding's own snapshot slot holds -- pointer
// identity, never a field value -- so a consumer constructing a token for an occurrence it was not
// handed, and a token minted by another read's pass, are both not the bound object: value-cloning is
// unrepresentable by type rather than detectable by comparison. The slot a query reads is the handle's
// own copied index, never anything behind the token: a consumer handed a handle can write through the
// token's pointer -- the mutation value-cloning cannot express -- and every handle the snapshot minted
// keeps answering, because nothing the binding stores is read through a pointer a consumer can reach.
// No process-global name exists to reconstruct an accepted token; the only tokens are the ones keepAll
// allocates for its own snapshot.
type recordHandle struct {
	occurrence *recordOccurrence
	index      uint32
}

type resultHandle struct {
	occurrence *resultOccurrence
	index      uint32
}

// recordOccurrence and resultOccurrence are the minted tokens: keepAll allocates exactly one per
// surfaced record and per surfaced result, and the token records the snapshot slot it was minted for
// (the handle carries the copy a query reads).
type recordOccurrence struct {
	index uint32
}

type resultOccurrence struct {
	index uint32
}

// callOccurrence names one recorded call occurrence by the record occurrence the call travels on -- the
// handle this pass minted for it -- and the call's index in that record's own ToolCalls. The handle, not
// the record's identity, is what names the carrier: a record whose identity the read did not attribute
// (no recorded uuid, a uuid two rows share) is still a surfaced occurrence, and a call the read recorded
// on it is still this call.
type callOccurrence struct {
	Record recordHandle
	Call   int
}

// resultFacts is what the read established about one recorded result occurrence.
//
// The Call/Linked pair is the seam's sourceResultPairs relation under this tree's shape (the superseded
// attempt named it so): the pairing is resolved here, over the whole read, before any selection reduces
// the document, and every consumer -- the closure's units, its undischarged count and the writers --
// reads this one answer instead of re-pairing the reduced stream.
type resultFacts struct {
	// Call is the call occurrence the read pairs the result with, and Linked says the read established
	// that answer. For a Claude Code transcript the id must be non-empty, spelled exactly as the call
	// records it, and exactly one call occurrence in the read must carry it. For a Codex rollout the read
	// folds an output onto the call's own record, so a call on that record carrying the id answers first
	// (its invocation unit where the reader projected one multi-file apply_patch into one row per file);
	// only a result recorded elsewhere falls back to an id exactly one call unit carries. An id the read
	// answered none for, one several units share and one no unit names leave it unestablished -- the read
	// states no other link, and none is inferred.
	Call   callOccurrence
	Linked bool
	// Status is the word the result's own status field states where the read held this result
	// occurrence, and Stated says it states one. A result value the read never held -- a replacement, a
	// field edited after the read -- states nothing, and an unrecorded status is not outcome evidence:
	// it is never read as completion.
	Status string
	Stated bool
}

// recordFacts is what the read established about one record occurrence: the identity the read attributed
// to it and whether it stands on the source's own selected line. The zero value is "the read stated
// neither".
type recordFacts struct {
	Identity    string
	Attributed  bool
	OnLine      bool
	OnLineKnown bool
}

// boundRecord is one record occurrence of the bound snapshot: the handle keepAll minted for it, the
// record's own value frozen as the read returned it, the read's answers for it, and one handle per
// surfaced result, aligned with the record's own ToolResults.
type boundRecord struct {
	id      recordHandle
	message Message
	facts   recordFacts
	results []resultHandle
	// callUnits names, for every recorded call in the record's own ToolCalls order, the call occurrence
	// that stands for its invocation: the call itself, or -- on the Codex dialect -- the first row of the
	// group the reader projected one multi-file call into. It is nil where the read is not characterized
	// and on a dialect with no projection, and every consumer then reads each row as its own unit.
	callUnits []callOccurrence
}

// boundResult is one result occurrence of the bound snapshot: the token keepAll minted for it, kept so
// a query can tell this occurrence from a token it did not mint, and the read's answers for it.
type boundResult struct {
	occurrence *resultOccurrence
	facts      resultFacts
}

// sourceBinding is the read->target seam's bound source representation: what the read itself established
// about one document's cross-record facts, frozen by the keep-all pass (keepAll) as an immutable snapshot
// of the records the read surfaced -- and the frozen document those records are, which is the whole input
// of every production conversion (convertWithBinding hands route.Convert this binding and nothing else).
// Every query takes a handle this snapshot minted; nothing maps a Message or ToolResult value, or a
// digest of one, to facts. It answers facts only for the sources the route increments characterize (the
// Claude Code transcript and, from goal 0021, the Codex rollout) and only where the read states the fact;
// everything else is unestablished, permanently, and no per-dialect inference may be added here
// (docs/goals/archive/0009b-source-binding.md, the root AGENTS.md's established-only rule).
type sourceBinding struct {
	characterized bool
	// document is the read's conversation as the read returned it, with every message frozen: what
	// snapshot() answers from, and the record the bound records were minted over.
	document Conversation
	records  []boundRecord
	results  []boundResult
}

// boundSource is the surface a production conversion's writer receives: the keep-all pass's answers for
// one read, and nothing else. recordHandles is the entry a consumer with no handle yet has -- the
// snapshot's own ordered handle set, from which every occurrence the other queries answer is reachable
// (a record's attached results through record's own bound record) -- so no query ever needs the concrete
// binding's backing state. Every method answers a value detached from that state -- a fresh handle slice,
// a fresh copy of the frozen document, a fresh copy of one bound record, a value-type fact -- and every
// occurrence is named by an opaque handle keepAll minted, so a writer can neither reach the backing
// state nor move an answer another query gives. A route's conversion entry names this type, never the
// concrete binding: the backing state is reached only by naming it explicitly, which the boundary
// exists to prevent.
type boundSource interface {
	recordHandles() []recordHandle
	snapshot() Conversation
	record(id recordHandle) (boundRecord, bool)
	occurrenceIdentity(id recordHandle) (string, bool)
	onSourceLine(id recordHandle) (bool, bool)
	result(id resultHandle) (resultFacts, bool)
}

// keepAll is the pass every conversion runs between the read and its target writer: it keeps every
// record, freezes the document as the read returned it, and materialises the read's own answers under
// handles minted here. It changes nothing else: an unflagged conversion's bytes are the writer's own, and
// the writer's line lowering (route_shared.go's unflaggedLoweredLine) is not consulted here.
func keepAll(conversation Conversation) sourceBinding {
	binding := sourceBinding{
		document:      frozenConversation(conversation),
		characterized: characterizedRead(conversation),
	}
	binding.records = make([]boundRecord, 0, len(binding.document.Messages))
	for index, message := range binding.document.Messages {
		token := &recordOccurrence{index: uint32(index)}
		record := boundRecord{
			id:      recordHandle{occurrence: token, index: token.index},
			message: frozenRecord(message),
		}
		for range message.ToolResults {
			resultToken := &resultOccurrence{index: uint32(len(binding.results))}
			record.results = append(record.results, resultHandle{occurrence: resultToken, index: resultToken.index})
			binding.results = append(binding.results, boundResult{occurrence: resultToken})
		}
		binding.records = append(binding.records, record)
	}
	if !binding.characterized {
		return binding
	}
	codex := strings.EqualFold(strings.TrimSpace(binding.document.Source.Provider), codexProvider)
	claudeDialect := !codex
	named := make(map[string]int, len(binding.document.Messages))
	for _, message := range binding.document.Messages {
		if message.SourceUUID != "" {
			named[message.SourceUUID]++
		}
	}
	branch := binding.document.Branch
	membershipEstablished := branch != nil && branch.Resolved && !branch.Joined
	callCounts := make(map[string]int)
	places := make(map[string]callOccurrence)
	for index := range binding.records {
		record := binding.records[index]
		units := make([]callOccurrence, len(record.message.ToolCalls))
		firstOnRecord := make(map[string]int, len(record.message.ToolCalls))
		for callIndex, call := range record.message.ToolCalls {
			self := callOccurrence{Record: record.id, Call: callIndex}
			units[callIndex] = self
			// The id is compared exactly as the read spells it: a Claude transcript's pairing is its own
			// recorded answer, and no trim may make two spellings one call.
			id := call.ToolUseID
			if id == "" {
				continue
			}
			if codex {
				if at, seen := firstOnRecord[id]; seen {
					units[callIndex] = units[at]
					continue
				}
				firstOnRecord[id] = callIndex
			}
			callCounts[id]++
			if _, seen := places[id]; !seen {
				places[id] = self
			}
		}
		if codex {
			binding.records[index].callUnits = units
		}
	}
	for index := range binding.records {
		message := binding.records[index].message
		if claudeDialect {
			if identity, attribute := attributedIdentity(message); attribute && named[identity] == 1 {
				binding.records[index].facts.Identity, binding.records[index].facts.Attributed = identity, true
			}
			if binding.records[index].facts.Attributed && membershipEstablished && !claudeDeferredAttachment(message) {
				binding.records[index].facts.OnLine, binding.records[index].facts.OnLineKnown = true, true
			}
		}
		for resultIndex, result := range message.ToolResults {
			answer := resultFacts{Status: result.Status, Stated: result.Status != ""}
			id := result.ToolUseID
			switch {
			case id == "":
			case codex:
				// The read folds an output onto the call's own record; where that record carries the id,
				// that invocation is the pair the read recorded, whatever another record also carries.
				if place, local := recordCallUnit(message, binding.records[index].callUnits, id); local {
					answer.Call, answer.Linked = place, true
				} else if callCounts[id] == 1 {
					if place, placeable := places[id]; placeable {
						answer.Call, answer.Linked = place, true
					}
				}
			case callCounts[id] == 1:
				if place, placeable := places[id]; placeable {
					answer.Call, answer.Linked = place, true
				}
			}
			binding.results[binding.records[index].results[resultIndex].index].facts = answer
		}
	}
	return binding
}

// recordCallUnit answers the invocation unit one record holds under a call id: the first recorded call
// carrying it, which the writer also treats as the call the projection group is. It answers false where
// this record records no call with that id.
func recordCallUnit(message Message, units []callOccurrence, id string) (callOccurrence, bool) {
	for index, call := range message.ToolCalls {
		if call.ToolUseID != id {
			continue
		}
		if index < len(units) {
			return units[index], true
		}
		return callOccurrence{}, false
	}
	return callOccurrence{}, false
}

// characterizedRead reports whether one document is a read this build's binding establishes facts for:
// a source the route increments characterize (the Claude Code transcript from goal 0009b, the Codex
// rollout from goal 0021), read from its own transcript rather than from an archive projection. Both the
// keep-all pass and the selection acceptance ask this one question, so the two cannot drift.
func characterizedRead(conversation Conversation) bool {
	if conversation.Fidelity.ReadFrom != transcriptRead {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(conversation.Source.Provider)) {
	case claudeCodeProvider, codexProvider:
		return true
	}
	return false
}

// attributedIdentity answers the occurrence identity one record names, and whether the read attributes
// it to the source's own record: the record carries a recorded uuid and is not one of the IDE-context
// envelope rows the reader repackages. Whether the read surfaced that uuid exactly once is keepAll's
// question, not this one.
func attributedIdentity(message Message) (string, bool) {
	if message.SourceUUID == "" {
		return "", false
	}
	if _, envelope := claudeEnvelopeSubtypes[message.SourceSubtype]; envelope {
		return "", false
	}
	return message.SourceUUID, true
}

// claudeDeferredAttachment reports whether the reader built this row from a deferred attachment it
// splices into a result after its branch walk (agentsview/internal/parser's attachment pass): the row
// keeps the record's own identity, but the walk is no verdict on where it stands, so its membership is
// never established by the branch verdict. The reader's own predicate names the row kinds whose record
// can carry an identity (a queued command's row carries none).
func claudeDeferredAttachment(message Message) bool {
	return parser.IsClaudeHookSubtype(message.SourceSubtype)
}

// frozenRecord answers one record as the read returned it, with its own slices copied so a document
// mutated after the read cannot move the snapshot under a handle.
func frozenRecord(message Message) Message {
	message.ToolCalls = append([]ToolCall(nil), message.ToolCalls...)
	message.ToolResults = append([]ToolResult(nil), message.ToolResults...)
	return message
}

// frozenConversation answers a copy of one document detached from the caller's own: the messages slice
// and each record's own slices copied, and the read's branch verdict copied by value, so nothing a caller
// does to its own document after the pass can move what this copy says.
func frozenConversation(conversation Conversation) Conversation {
	frozen := conversation
	frozen.Messages = make([]Message, len(conversation.Messages))
	for index, message := range conversation.Messages {
		frozen.Messages[index] = frozenRecord(message)
	}
	if conversation.Branch != nil {
		branch := *conversation.Branch
		frozen.Branch = &branch
	}
	return frozen
}

// recordHandles answers the minted record handles in the snapshot's own order -- one per surfaced
// record, first to last -- as a fresh slice, so a consumer editing what it was handed moves neither the
// order nor any handle the snapshot minted. It answers no fact by itself: each handle's facts and its
// attached results' handles are read through this binding's own queries.
func (b sourceBinding) recordHandles() []recordHandle {
	handles := make([]recordHandle, len(b.records))
	for index := range b.records {
		handles[index] = b.records[index].id
	}
	return handles
}

// snapshot answers the frozen document the keep-all pass holds: the whole input a production conversion's
// writer lowers from (convertWithBinding hands route.Convert this binding, and nothing else names the
// read's document). Every call returns the messages detached from the snapshot's own, so a consumer
// editing what it was handed cannot move the snapshot under another handle.
func (b sourceBinding) snapshot() Conversation {
	return frozenConversation(b.document)
}

// record answers the bound record occurrence one handle names, where this binding minted it: a token the
// binding did not mint -- one constructed for an occurrence it was not handed, one from another read, an
// index the snapshot does not hold and the zero handle -- answers not-held, checked by pointer identity
// against the token the snapshot's own slot holds. The slot is the handle's own index and the identity
// check compares token pointers only, so a write through a token a consumer was handed cannot move which
// slot the handle names or what the check reads. The record is detached from the snapshot -- its
// message's own slices and its result handles copied -- so no consumer can edit the snapshot through what
// it was handed.
func (b sourceBinding) record(id recordHandle) (boundRecord, bool) {
	// uint64 keeps a 32-bit build from narrowing an out-of-range index past the check.
	if id.occurrence == nil || uint64(id.index) >= uint64(len(b.records)) {
		return boundRecord{}, false
	}
	record := b.records[id.index]
	if record.id.occurrence != id.occurrence {
		return boundRecord{}, false
	}
	record.message = frozenRecord(record.message)
	record.results = append([]resultHandle(nil), record.results...)
	record.callUnits = append([]callOccurrence(nil), record.callUnits...)
	return record, true
}

// occurrenceIdentity answers the occurrence identity the read attributed to one bound record occurrence.
func (b sourceBinding) occurrenceIdentity(id recordHandle) (string, bool) {
	record, held := b.record(id)
	if !held || !record.facts.Attributed {
		return "", false
	}
	return record.facts.Identity, true
}

// onSourceLine answers whether one bound record occurrence stands on the source's own selected line, and
// whether the read established that answer at all. Membership is established only for a record the read
// attributed and selected under its branch verdict -- never for a record a fallback ordered, a joined
// member, or an attachment the reader spliced into a result after the walk.
func (b sourceBinding) onSourceLine(id recordHandle) (bool, bool) {
	record, held := b.record(id)
	if !held || !record.facts.OnLineKnown {
		return false, false
	}
	return record.facts.OnLine, true
}

// result answers what the read established about the result occurrence one handle names, where this
// binding minted it: a token the binding did not mint answers not-held, checked by pointer identity
// against the token the snapshot's own result slot holds, with the slot read from the handle's own
// index so a write through the token moves nothing. The occurrence is the result the read held at that
// slot: an equal value in another record, a value the record no longer carries, and a result the read
// never held all answer unestablished rather than inheriting the read's answers.
func (b sourceBinding) result(id resultHandle) (resultFacts, bool) {
	// uint64 keeps a 32-bit build from narrowing an out-of-range index past the check.
	if id.occurrence == nil || uint64(id.index) >= uint64(len(b.results)) {
		return resultFacts{}, false
	}
	stored := b.results[id.index]
	if stored.occurrence != id.occurrence {
		return resultFacts{}, false
	}
	return stored.facts, true
}
