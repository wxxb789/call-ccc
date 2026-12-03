package ccc

import (
	"strings"
	"sync/atomic"

	"go.kenn.io/agentsview/internal/parser"
)

// claudeCodeProvider is the provider label of the one source whose record semantics this increment
// characterizes (a Claude Code transcript), taken from the inherited registry so the label cannot drift
// from the parser's own name for it.
const claudeCodeProvider = string(parser.AgentClaude)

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
// occurrences it holds: opaque handles minted once per surfaced occurrence inside keepAll, answered only
// by the binding that minted them. A caller-constructed copy of a record, a replaced record, a duplicated
// equal-valued record, a reordered slice and a hash of any of them are not the bound object, so
// value-cloning is unrepresentable by type rather than detectable by comparison.
type recordHandle struct {
	binding uint64
	index   uint32
}

type resultHandle struct {
	binding uint64
	index   uint32
}

// callOccurrence names one recorded call occurrence by the identity the read recorded for the message the
// call travels on and the call's index in that message's own ToolCalls.
type callOccurrence struct {
	MessageID string
	Call      int
}

// resultFacts is what the read established about one recorded result occurrence.
type resultFacts struct {
	// Call is the call occurrence the result's own recorded id names, and Linked says the read
	// established that answer: the id is non-empty, spelled exactly as the call records it, and exactly
	// one call occurrence in the read carries it on a record whose identity the read attributed. An id
	// the read answered none for, one several calls share, one no carried call names, and one whose only
	// carrier is a record the read did not attribute leave it unestablished -- the read states no other
	// link, and none is inferred.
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
}

// sourceBinding is the read->target seam's bound source representation: what the read itself established
// about one document's cross-record facts, frozen by the keep-all pass (keepAll) as an immutable snapshot
// of the records the read surfaced. Every query takes a handle this snapshot minted; nothing maps a
// Message or ToolResult value, or a digest of one, to facts. It answers only for the one source this
// increment characterizes and only where the read states the fact; everything else is unestablished,
// permanently, and no per-dialect inference may be added here (docs/goals/0009b-source-binding.md, the
// root AGENTS.md's established-only rule).
type sourceBinding struct {
	binding       uint64
	characterized bool
	records       []boundRecord
	results       []resultFacts
}

var bindingSerials atomic.Uint64

// keepAll is the pass every conversion runs between the read and its target writer: it keeps every
// record, freezes the document as the read returned it, and materialises the read's own answers under
// handles minted here. It changes nothing else: an unflagged conversion's bytes are the writer's own, and
// the writer's line lowering (route_shared.go's unflaggedLoweredLine) is not consulted here.
func keepAll(conversation Conversation) sourceBinding {
	binding := sourceBinding{
		binding:       bindingSerials.Add(1),
		characterized: strings.EqualFold(strings.TrimSpace(conversation.Source.Provider), claudeCodeProvider),
	}
	if !binding.characterized {
		return binding
	}
	named := make(map[string]int, len(conversation.Messages))
	for _, message := range conversation.Messages {
		if message.SourceUUID != "" {
			named[message.SourceUUID]++
		}
	}
	attributed := make(map[string]struct{}, len(conversation.Messages))
	for _, message := range conversation.Messages {
		identity, attribute := attributedIdentity(message)
		if !attribute || named[identity] != 1 {
			continue
		}
		attributed[identity] = struct{}{}
	}
	branch := conversation.Branch
	membershipEstablished := branch != nil && branch.Resolved && !branch.Joined
	callCounts := make(map[string]int)
	places := make(map[string]callOccurrence)
	for _, message := range conversation.Messages {
		_, attributable := attributed[message.SourceUUID]
		for callIndex, call := range message.ToolCalls {
			if call.ToolUseID == "" {
				continue
			}
			callCounts[call.ToolUseID]++
			if attributable {
				places[call.ToolUseID] = callOccurrence{MessageID: message.SourceUUID, Call: callIndex}
			}
		}
	}
	binding.records = make([]boundRecord, 0, len(conversation.Messages))
	for _, message := range conversation.Messages {
		record := boundRecord{
			id:      recordHandle{binding: binding.binding, index: uint32(len(binding.records))},
			message: frozenRecord(message),
		}
		if identity, attribute := attributedIdentity(message); attribute && named[identity] == 1 {
			record.facts.Identity, record.facts.Attributed = identity, true
		}
		if record.facts.Attributed && membershipEstablished && !claudeDeferredAttachment(message) {
			record.facts.OnLine, record.facts.OnLineKnown = true, true
		}
		for _, result := range message.ToolResults {
			record.results = append(record.results, resultHandle{
				binding: binding.binding,
				index:   uint32(len(binding.results)),
			})
			answer := resultFacts{Status: result.Status, Stated: result.Status != ""}
			if callCounts[result.ToolUseID] == 1 {
				if place, placeable := places[result.ToolUseID]; placeable {
					answer.Call, answer.Linked = place, true
				}
			}
			binding.results = append(binding.results, answer)
		}
		binding.records = append(binding.records, record)
	}
	return binding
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

// record answers the bound record occurrence one handle names, where this binding minted it: a handle
// from another read, an index the snapshot does not hold, and the zero handle all answer not-held.
func (b sourceBinding) record(id recordHandle) (boundRecord, bool) {
	if id.binding != b.binding || int(id.index) >= len(b.records) {
		return boundRecord{}, false
	}
	return b.records[id.index], true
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
// binding minted it. The occurrence is the result the read held at this handle's position of the record
// it held: an equal value in another record, a value the record no longer carries, and a result the read
// never held all answer unestablished rather than inheriting the read's answers.
func (b sourceBinding) result(id resultHandle) (resultFacts, bool) {
	if id.binding != b.binding || int(id.index) >= len(b.results) {
		return resultFacts{}, false
	}
	return b.results[id.index], true
}
