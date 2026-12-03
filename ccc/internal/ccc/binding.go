package ccc

import (
	"crypto/sha256"
	"encoding/json"
	"strings"

	"go.kenn.io/agentsview/internal/parser"
)

// claudeCodeProvider is the provider label of the one source whose record semantics this increment
// characterizes (a Claude Code transcript), taken from the inherited registry so the label cannot drift
// from the parser's own name for it.
const claudeCodeProvider = string(parser.AgentClaude)

// claudeEnvelopeSubtypes are the source_subtype values the carried Claude reader gives the rows it
// builds from an IDE-context envelope (agentsview/internal/parser/claude.go): the standalone shape
// (classifyClaudeSystemMessage) and the row it splits out of a mixed entry
// (claudeIDEEnvelopeMessage), whose SourceUUID the reader derives from the entry's own. A row carrying
// one of them has no identity this binding attributes to a source record: whether the recorded uuid it
// shows is the reader's derived value or an entry's own cannot be told from the row, and no shape or
// suffix heuristic may change that. An upstream update that adds another envelope tag names it here
// (docs/upstream.md's update procedure).
var claudeEnvelopeSubtypes = map[string]struct{}{
	"ide_opened_file": {},
	"ide_selection":   {},
}

// callOccurrence names one recorded call occurrence by the identity the read recorded for the message
// the call travels on and the call's index in that message's own ToolCalls. A position in the
// document's message slice is deliberately not part of the name: a document may be reduced after the
// read, and an offset into a mutable slice would then name whatever record moved into that place.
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
	// carrier is a record the read did not attribute (a row a caller added, a row the read repackaged,
	// a record two rows' identity names) leave it unestablished -- the read states no other link, and
	// none is inferred.
	Call   callOccurrence
	Linked bool
	// Status is the word the result's own status field states where the read held this result
	// occurrence, and Stated says it states one. A result value the read never held -- a replacement, a
	// field edited after the read -- states nothing, and an unrecorded status is not outcome evidence:
	// it is never read as completion.
	Status string
	Stated bool
}

// recordFacts is what the read established about one record occurrence: the identity the read
// attributed to it, whether the read selected it on the source's own line, and its recorded results'
// answers by their index in the record's own ToolResults. `Attributed` and `OnLineKnown` say the read
// stated the fact; the zero value is "the read stated neither".
type recordFacts struct {
	Identity    string
	Attributed  bool
	OnLine      bool
	OnLineKnown bool
	Results     []resultFacts
}

// sourceBinding is the read->target seam's bound source representation: what the read itself established
// about one document's cross-record facts, materialised once per conversion by the keep-all pass
// (keepAll) over the document the read returned. It answers only for the one source this increment
// characterizes and only where the read states the fact; everything else is unestablished, permanently,
// and no per-dialect inference may be added here (docs/goals/0009b-source-binding.md, the root
// AGENTS.md's established-only rule).
//
// Every fact is bound to the record occurrence the read held -- stored under that record's own carried
// value (recordFingerprint), never under a position in the document's message slice and never under a
// repeatable value alone -- so a query answers only where the caller still holds the record the read
// held: a cut that keeps the record verbatim keeps the answers, while a replacement that repeats the
// record's uuid, an edited field, and a different document all answer unestablished rather than
// inheriting them (D2c). It is the writers' seam, handed to each route's conversion entry; nothing else
// reads it.
//
// The identity answers are scoped to the records the read surfaced: a uuid names an occurrence only
// where exactly one of them names it. Whether the source's own lines hold further records naming it is
// not something the read states -- its branch walk, chunk merges and lineage trims drop records before
// this pass sees any -- and answering that would take a change to the carried reader, so it is a
// declared limit (docs/goals/0009b-source-binding.md) rather than a heuristic here.
type sourceBinding struct {
	characterized bool
	// records holds the read's own answers per record occurrence, keyed by the record's carried value
	// (recordFingerprint). A record whose value cannot be canonicalised (a timestamp outside JSON's
	// representable range) is not stored and answers unestablished, as does any record the read never
	// surfaced.
	records map[[sha256.Size]byte]recordFacts
}

// keepAll is the pass every conversion runs between the read and its target writer. As this increment
// defines it, it keeps every record and materialises the binding -- the read's own answers, which the
// route's conversion entry receives beside the document. It changes nothing else: an unflagged
// conversion's bytes are the writer's own, and the writer's line lowering (route_shared.go's
// unflaggedLoweredLine) is not consulted here.
func keepAll(conversation Conversation) sourceBinding {
	binding := sourceBinding{
		characterized: strings.EqualFold(strings.TrimSpace(conversation.Source.Provider), claudeCodeProvider),
	}
	if !binding.characterized {
		return binding
	}
	// How many records the read surfaced under each identity: a uuid is a record occurrence's name only
	// where exactly one surfaced record names it.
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
	binding.records = make(map[[sha256.Size]byte]recordFacts, len(conversation.Messages))
	for _, message := range conversation.Messages {
		fingerprint, canonical := recordFingerprint(message)
		if !canonical {
			continue
		}
		facts := recordFacts{Results: make([]resultFacts, len(message.ToolResults))}
		if identity, attribute := attributedIdentity(message); attribute && named[identity] == 1 {
			facts.Identity, facts.Attributed = identity, true
		}
		if facts.Attributed && membershipEstablished && !claudeDeferredAttachment(message) {
			facts.OnLine, facts.OnLineKnown = true, true
		}
		for index, result := range message.ToolResults {
			answer := resultFacts{Status: result.Status, Stated: result.Status != ""}
			if callCounts[result.ToolUseID] == 1 {
				if place, placeable := places[result.ToolUseID]; placeable {
					answer.Call, answer.Linked = place, true
				}
			}
			facts.Results[index] = answer
		}
		binding.records[fingerprint] = facts
	}
	return binding
}

// attributedIdentity answers the occurrence identity one record names, and whether the read attributes
// it to the source's own record: the record carries a recorded uuid and is not one of the IDE-context
// envelope rows the reader repackages (a row whose derived uuid the read does not mark, so neither it
// nor a standalone envelope whose recorded uuid spells the derived value can be told apart). Whether the
// read surfaced that uuid exactly once is keepAll's question, not this one.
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
// keeps the record's own identity, but the walk is no verdict on where it stands -- the reader routes it
// to a result by its attachment parent chain and defaults an unresolved parent to the main result -- so
// its membership is never established by the branch verdict. The reader's own predicate names the row
// kinds whose record can carry an identity (a queued command's row carries none).
func claudeDeferredAttachment(message Message) bool {
	return parser.IsClaudeHookSubtype(message.SourceSubtype)
}

// recordFingerprint answers the digest of one record's carried value: what "the occurrence the read
// held" means for this binding's queries. A record the read surfaced -- kept verbatim through any
// reduction -- shares its fingerprint; a replacement that repeats some of its fields, an edited record
// and a record the read never surfaced do not. A record whose own value JSON cannot represent (a
// timestamp whose year is outside its range) has no fingerprint and therefore no bound fact.
func recordFingerprint(message Message) ([sha256.Size]byte, bool) {
	encoded, err := json.Marshal(message)
	if err != nil {
		return [sha256.Size]byte{}, false
	}
	return sha256.Sum256(encoded), true
}

// recordAnswers answers the read's stored facts for one record occurrence, and whether the read held
// that occurrence at all: the queried record's own carried value must be one keepAll materialised facts
// for.
func (b sourceBinding) recordAnswers(message Message) (recordFacts, bool) {
	if b.records == nil {
		return recordFacts{}, false
	}
	fingerprint, canonical := recordFingerprint(message)
	if !canonical {
		return recordFacts{}, false
	}
	facts, held := b.records[fingerprint]
	return facts, held
}

// occurrenceIdentity answers the occurrence identity one record names, and whether the read attributed
// it to the source's own record. A record the read never surfaced as this value -- a replacement, an
// edited record, a record the read repackaged, one with no recorded uuid, one whose uuid two surfaced
// records name -- stays unestablished.
func (b sourceBinding) occurrenceIdentity(message Message) (string, bool) {
	facts, held := b.recordAnswers(message)
	if !held || !facts.Attributed {
		return "", false
	}
	return facts.Identity, true
}

// onSourceLine answers whether one record stands on the source's own selected line, and whether the
// read established that answer at all. Membership is established only for a record the read attributed
// and selected under its branch verdict -- never for a replacement row, a record a fallback ordered, a
// joined member, or an attachment the reader spliced into a result after the walk.
func (b sourceBinding) onSourceLine(message Message) (bool, bool) {
	facts, held := b.recordAnswers(message)
	if !held || !facts.OnLineKnown {
		return false, false
	}
	return facts.OnLine, true
}

// resolveResult answers what the read established about one recorded result occurrence: the call
// occurrence its own recorded id names (where exactly one attributable call in the read carries that id)
// and the lifecycle state its own status field stated where the read held this occurrence. The
// occurrence is the result the read held at this index of the record it held -- an equal value in
// another record, a value the record no longer carries, and a result the read never held all answer
// unestablished rather than inheriting the read's answers.
func (b sourceBinding) resolveResult(message Message, result ToolResult) resultFacts {
	facts, held := b.recordAnswers(message)
	if !held {
		return resultFacts{}
	}
	for index, candidate := range message.ToolResults {
		if candidate != result {
			continue
		}
		if index < len(facts.Results) {
			return facts.Results[index]
		}
	}
	return resultFacts{}
}
