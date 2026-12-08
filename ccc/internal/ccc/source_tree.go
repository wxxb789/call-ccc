package ccc

import (
	"errors"
	"fmt"
	"strings"
)

// projectedParentProviders lists agents whose carried AgentsView reader projects descendants of a
// tool result onto the calling message (internal/parser/provider.go's Pi/Tau factories). Non-listed
// providers have exact parent answers (e.g. Claude's parentUuid).
var projectedParentProviders = map[string]bool{
	"pi":          true,
	"tau":         true,
	"omp":         true,
	"omo":         true,
	"stepcode":    true,
	"prime-agent": true,
	"direct-api":  true,
}

func projectedParentProvider(provider string) bool {
	return projectedParentProviders[strings.ToLower(strings.TrimSpace(provider))]
}

// toolResultCarrierRecord returns the source record ID a descendant of this message's tool result
// would name under a projected-parent reader: the message itself when folded onto a call-bearing
// message, else the result message's parent.
func toolResultCarrierRecord(message Message) string {
	if len(message.ToolCalls) > 0 {
		return strings.TrimSpace(message.SourceUUID)
	}
	return strings.TrimSpace(message.SourceParentUUID)
}

type sourceRecordOrigin struct {
	sourceID          string
	sourceParent      string
	parentID          *string
	toolResultCarrier string
}

// sourceTree maps source parent relations onto target tree entries so tree-backed target loaders
// walk the source's active branch while preserving inactive branches off-path.
type sourceTree struct {
	// truncatedPrefix suppresses unresolved-parent counting when a selected conversion omits the
	// stream's leading records and the first retained record points into that omitted prefix.
	truncatedPrefix      bool
	sourceRecordParents  map[string]string
	writtenEntryID       map[string]string
	omittedAncestorEntry map[string]string
	toolResultEntry      map[string]string
	projectedParents     bool
	preambleEntryID      *string
	lastEntryID          *string
	lastOrigin           sourceRecordOrigin
	pending              sourceRecordOrigin
	unresolved           int
}

func newSourceTree(provider string) sourceTree {
	return sourceTree{
		sourceRecordParents:  map[string]string{},
		writtenEntryID:       map[string]string{},
		omittedAncestorEntry: map[string]string{},
		toolResultEntry:      map[string]string{},
		projectedParents:     projectedParentProvider(provider),
	}
}

func (t *sourceTree) startRecord(id, parent string) {
	id = strings.TrimSpace(id)
	parent = strings.TrimSpace(parent)
	if id != "" {
		t.sourceRecordParents[id] = parent
	}
	if id != "" && parent == "" && t.lastEntryID != nil {
		t.unresolved++
	}
	t.pending = sourceRecordOrigin{sourceID: id, sourceParent: parent, parentID: t.parentFor(parent)}
}

// endRecord preserves the resolved parent of an omitted record under omittedAncestorEntry so a
// descendant naming it inherits any tool-result projection resolution rather than re-walking raw
// parents.
func (t *sourceTree) endRecord() {
	if t.pending.sourceID != "" && t.pending.parentID != nil {
		t.omittedAncestorEntry[t.pending.sourceID] = *t.pending.parentID
	}
	t.pending = sourceRecordOrigin{}
}

func (t *sourceTree) markToolResult(carrierRecord string) {
	t.pending.toolResultCarrier = strings.TrimSpace(carrierRecord)
}

func (t *sourceTree) entryParent() *string {
	if t.pending.parentID != nil {
		return t.pending.parentID
	}
	return t.priorEntry()
}

func (t *sourceTree) preamble(entryID string) {
	id := strings.TrimSpace(entryID)
	if id == "" {
		return
	}
	t.preambleEntryID = &id
}

func (t *sourceTree) priorEntry() *string {
	if t.lastEntryID != nil {
		return t.lastEntryID
	}
	return t.preambleEntryID
}

func (t *sourceTree) wrote(id string) {
	t.lastEntryID = &id
	if t.pending.sourceID != "" {
		t.writtenEntryID[t.pending.sourceID] = id
	}
	if t.projectedParents && t.pending.toolResultCarrier != "" {
		t.toolResultEntry[t.pending.toolResultCarrier] = id
	}
	t.lastOrigin = t.pending
	t.pending.parentID = nil
	t.pending.toolResultCarrier = ""
}

func (t *sourceTree) parentFor(parent string) *string {
	parent = strings.TrimSpace(parent)
	if parent == "" {
		return t.priorEntry()
	}
	if id, ok := t.toolResultEntry[parent]; ok {
		t.unresolved++
		return &id
	}
	if id, ok := t.writtenAncestor(parent); ok {
		return &id
	}
	if _, held := t.sourceRecordParents[parent]; held && t.lastEntryID == nil && t.truncatedPrefix {
		return t.priorEntry()
	}
	t.unresolved++
	return t.priorEntry()
}

func (t *sourceTree) writtenAncestor(sourceID string) (string, bool) {
	for steps := 0; sourceID != "" && steps <= len(t.sourceRecordParents); steps++ {
		if id, ok := t.writtenEntryID[sourceID]; ok {
			return id, true
		}
		if id, ok := t.omittedAncestorEntry[sourceID]; ok {
			return id, true
		}
		next, ok := t.sourceRecordParents[sourceID]
		if !ok {
			return "", false
		}
		sourceID = next
	}
	return "", false
}

// unflaggedLoweredLine is the legacy unflagged writer line-walk kept separate from binding.go's
// established source truth (0009b D1/D2b). Only unflagged writers and selectedLeafRefusal read it.
type unflaggedLoweredLine struct {
	inactive   []bool
	unresolved int
}

func loweredLine(messages []Message, provider string) unflaggedLoweredLine {
	line := unflaggedLoweredLine{inactive: make([]bool, len(messages))}
	if len(messages) == 0 {
		return line
	}
	byIdentity := make(map[string]int, len(messages))
	for index, message := range messages {
		if id := strings.TrimSpace(message.SourceUUID); id != "" {
			if _, seen := byIdentity[id]; !seen {
				byIdentity[id] = index
			}
		}
	}
	onLine := make([]bool, len(messages))
	for cursor := len(messages) - 1; cursor >= 0; {
		if onLine[cursor] {
			break
		}
		onLine[cursor] = true
		next, counted := sourceLineParent(messages, byIdentity, cursor,
			projectedParentProvider(provider))
		if counted {
			line.unresolved++
		}
		if next >= cursor {
			break
		}
		cursor = next
	}
	for index, message := range messages {
		line.inactive[index] = strings.TrimSpace(message.SourceUUID) != "" && !onLine[index]
	}
	return line
}

func sourceLineParent(messages []Message, byIdentity map[string]int, index int, projected bool) (int, bool) {
	parent := strings.TrimSpace(messages[index].SourceParentUUID)
	previous := index - 1
	if parent == "" {
		return previous, strings.TrimSpace(messages[index].SourceUUID) != "" && index > 0
	}
	if projected {
		if at, ok := sourceToolResultBefore(messages, index, parent); ok {
			return at, true
		}
	}
	if at, ok := byIdentity[parent]; ok && at < index {
		return at, false
	}
	return previous, true
}

func sourceToolResultBefore(messages []Message, index int, parent string) (int, bool) {
	for at := index - 1; at >= 0; at-- {
		if len(messages[at].ToolResults) > 0 && toolResultCarrierRecord(messages[at]) == parent {
			return at, true
		}
	}
	return 0, false
}

func unresolvedSourceParentsDetail() string {
	return "a relation the read could not place exactly: the source named a record this read does not " +
		"hold (a record with no identity of its own, or a parent outside the read); recorded no parent " +
		"for a record that is not the conversation's first; or named the message that made a call where " +
		"a result of that call stands between the two records in the file -- the read answers such a " +
		"record as hanging off the call (a result's descendants resolve to their visible ancestor), so " +
		"a record the source placed directly under the call and one it placed under the call's result " +
		"read as the same answer and which of the two it named is not answerable: the entry is chained " +
		"through the result, the reading the source's own file order holds (call → result → what " +
		"follows). These entries follow the entry before them, or the call's own tool result, which is " +
		"a relation this conversion invented. The entries and their order are unaffected; what the " +
		"count names is that the source's own place in the tree is not the one written"
}

// ErrUnrepresentableLeaf reports a source whose selected leaf cannot be placed as the target's
// last written entry without reviving an inactive branch.
var ErrUnrepresentableLeaf = errors.New(
	"the source's own loader selects a leaf this conversion cannot write as the target's")

func selectedLeafRefusal(messages []Message, lastWrittenSourceID, provider string) error {
	lastWrittenSourceID = strings.TrimSpace(lastWrittenSourceID)
	if lastWrittenSourceID == "" || len(messages) == 0 {
		return nil
	}
	line := loweredLine(messages, provider)
	for index, message := range messages {
		if strings.TrimSpace(message.SourceUUID) != lastWrittenSourceID {
			continue
		}
		if line.inactive[index] {
			return fmt.Errorf("%w: %s, the record its last entry stands for, is off the line the read's "+
				"last record answers, so a resumed session would continue a branch the source's "+
				"conversation left", ErrUnrepresentableLeaf, lastWrittenSourceID)
		}
		return nil
	}
	return nil
}

func preBoundaryHistoryDetail() string {
	return "the entries before a compaction boundary stay in the file, which is what the source's own " +
		"compaction leaves behind. Where the source recorded the boundary on its own line, the target " +
		"rebuilds its model-visible history from the boundary's summary (measured: a resumed turn could " +
		"not answer from the pre-boundary turns), so those turns are recorded history the target does " +
		"not continue from; where the source recorded it off that line, the boundary stands off the " +
		"target's walk beside the branch it belongs to, as the source's own file holds it, and the turns " +
		"on the line remain the target's history. The count names how many turns were carried before the " +
		"boundary"
}
