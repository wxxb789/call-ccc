package ccc

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// compactionOutcome is one plan applied to one read: the compacted document, its audit, the per-record
// disposition rows, and the span counts the conversion losses reuse.
type compactionOutcome struct {
	conversation Conversation
	report       CompactionReport
	dispositions []SelectionDisposition
	spans        int
	counts       map[string]int
}

// apply runs the plan: every carried position that is neither protected nor outside the eligible set is
// compacted by policy, and every other record is copied unchanged. It never drops a record, a call or a
// result, so the closed selection's units survive by construction.
func (plan *compactionPlan) apply() (compactionOutcome, error) {
	outcome := compactionOutcome{
		conversation: frozenConversation(plan.read),
		counts:       map[string]int{},
	}
	carried := make(map[int]bool, len(plan.carried))
	for _, position := range plan.carried {
		carried[position] = true
	}
	rows := make([]SelectionDisposition, len(plan.read.Messages))
	reasonOrdinals := map[string][]int{}
	protected, compacted := 0, 0
	var spans []CompactionSpan
	for position, message := range plan.read.Messages {
		row := SelectionDisposition{Position: position, Ordinal: message.Ordinal, PulledBy: -1}
		switch protection := plan.protected[position]; {
		case !carried[position]:
			row.Compaction = CompactionDispositionOmitted
		case protection.protected():
			row.Compaction = CompactionDispositionProtected
			protected++
			for name, guarded := range map[string]bool{
				"explicit_protect": protection.explicit,
				"recent_tail":      protection.recentTail,
				"compact_boundary": protection.boundary,
				"system_record":    protection.system,
			} {
				if guarded {
					reasonOrdinals[name] = append(reasonOrdinals[name], message.Ordinal)
				}
			}
		case plan.eligible[position]:
			record, recordSpans, err := plan.compactRecord(position, message)
			if err != nil {
				return compactionOutcome{}, err
			}
			if len(recordSpans) == 0 {
				row.Compaction = CompactionDispositionUnchanged
				break
			}
			outcome.conversation.Messages[position] = record
			spans = append(spans, recordSpans...)
			row.Compaction = CompactionDispositionCompacted
			compacted++
			for _, span := range recordSpans {
				outcome.counts[span.Kind]++
			}
		default:
			row.Compaction = CompactionDispositionUnchanged
		}
		rows[position] = row
	}
	totals := CompactionTotals{
		RecordsInspected: len(plan.carried),
		RecordsProtected: protected,
		RecordsCompacted: compacted,
	}
	totals.RecordsUnchanged = totals.RecordsInspected - totals.RecordsProtected - totals.RecordsCompacted
	for _, span := range spans {
		totals.OriginalBytes += span.OriginalBytes
		totals.CompactedBytes += span.CompactedBytes
	}
	totals.BytesSaved = totals.OriginalBytes - totals.CompactedBytes

	report := CompactionReport{
		Policy:           plan.settings.policy,
		MaxBytes:         plan.settings.maxBytes,
		DialogueMaxBytes: plan.settings.dialogueBytes,
		ProtectRecent:    plan.settings.protectRecent,
		EligibleRegions:  spellOrdinalRuns(plan.eligibleOrdinals()),
		ProtectedRegions: CompactionProtected{
			ExplicitProtect: compactionClass(reasonOrdinals["explicit_protect"]),
			RecentTail:      compactionClass(reasonOrdinals["recent_tail"]),
			CompactBoundary: compactionClass(reasonOrdinals["compact_boundary"]),
			SystemRecord:    compactionClass(reasonOrdinals["system_record"]),
		},
		CompactedSpans: spans,
		Totals:         totals,
	}
	if len(plan.notApplicable) > 0 {
		notApplicable := compactionClass(plan.notApplicable)
		report.NotApplicable = &notApplicable
	}
	if len(spans) == 0 {
		report.Detail = fmt.Sprintf(
			"no carried record required compaction under the %s policy: every carried record was "+
				"protected, outside the named regions, or already within the policy's thresholds",
			plan.settings.policy)
	}
	outcome.report = report
	outcome.dispositions = rows
	outcome.spans = len(spans)
	return outcome, nil
}

// eligibleOrdinals answers the ordinal values of the eligible carried records, in the read's order.
func (plan *compactionPlan) eligibleOrdinals() []int {
	var ordinals []int
	for _, position := range plan.carried {
		if plan.eligible[position] {
			ordinals = append(ordinals, plan.read.Messages[position].Ordinal)
		}
	}
	return ordinals
}

// compactRecord is one eligible record's lowering: the dialogue text, the tool-call inputs (dense only)
// and the linked tool-result bodies. Tool-call identity, pairing fields, statuses and order are copied,
// never synthesized.
func (plan *compactionPlan) compactRecord(
	position int, message Message,
) (Message, []CompactionSpan, error) {
	compacted := frozenRecord(message)
	var spans []CompactionSpan
	if text, writable := compactionDialogueText(compacted); writable {
		if next, action, changed := plan.compactDialogue(text); changed {
			applyCompactionDialogue(&compacted, next)
			spans = append(spans, newCompactionSpan(
				message.Ordinal, position, compactionSpanDialogue, "", text, next, action))
		}
	}
	if plan.settings.policy == CompactionPolicyDense {
		for index := range compacted.ToolCalls {
			call := &compacted.ToolCalls[index]
			input := strings.TrimSpace(call.InputJSON)
			if len(input) <= plan.settings.maxBytes {
				continue
			}
			next := condensedToolInput(*call, input, plan.settings.policy)
			spans = append(spans, newCompactionSpan(message.Ordinal, position,
				compactionSpanToolInput, call.ToolUseID, input, next, compactionActionCondensedJSON))
			call.InputJSON = next
		}
	}
	bound, held := plan.binding.record(plan.handles[position])
	if !held {
		return Message{}, nil, errBindingGap
	}
	for index := range compacted.ToolResults {
		result := &compacted.ToolResults[index]
		if result.PersistedOutputUnresolved {
			// The content is the placeholder naming a side file, not the tool's output; rewriting it
			// would present text the tool never produced.
			continue
		}
		facts, held := plan.binding.result(bound.results[index])
		if !held {
			return Message{}, nil, errBindingGap
		}
		if !facts.Linked {
			continue
		}
		text, blocks := resultText(*result)
		if blocks > 0 || text == "" || strings.TrimSpace(text) == "" {
			continue
		}
		next, action, changed := plan.compactToolResult(text)
		if !changed {
			continue
		}
		spans = append(spans, newCompactionSpan(message.Ordinal, position,
			compactionSpanResult, result.ToolUseID, text, next, action))
		result.ContentRaw = next
		result.ContentDecoded = true
		result.ContentSize = len(next)
	}
	return compacted, spans, nil
}

// compactionDialogueText answers the text a record contributes as dialogue and whether the transform may
// rewrite it: dialogueOf's own answer, never a reading of Content beside a projection, and never a
// whitespace-only value (which the target writers report with their own category).
func compactionDialogueText(message Message) (string, bool) {
	text := dialogueOf(message).Text
	return text, text != "" && strings.TrimSpace(text) != ""
}

// applyCompactionDialogue writes compacted text back through the field dialogueOf reads, so every target
// writer and every structural check sees the same answer.
func applyCompactionDialogue(message *Message, text string) {
	if strings.TrimSpace(message.Dialogue) != "" || message.DialogueProjected {
		message.Dialogue = text
		return
	}
	message.Content = text
}

// compactDialogue applies the policy to one dialogue value. Under light the value is normalized and, only
// when the caller set an explicit threshold, bounded; under dense it is normalized and then condensed to
// its leading bytes past the policy's threshold.
func (plan *compactionPlan) compactDialogue(text string) (string, string, bool) {
	candidate, action := normalizeCompactionText(text), ""
	if candidate != text && strings.TrimSpace(candidate) != "" {
		action = compactionActionNormalized
	} else {
		candidate = text
	}
	if plan.settings.dialogueBytes > 0 && len(candidate) > plan.settings.dialogueBytes {
		headTail := plan.settings.policy == CompactionPolicyLight
		return compactionExcerpt(candidate, text, plan.settings.dialogueBytes, plan.settings.policy, headTail),
			compactionActionExcerpted, true
	}
	if action == "" {
		return "", "", false
	}
	return appendCompactionMarker(candidate, compactionMarker(plan.settings.policy, text)), action, true
}

// compactToolResult applies the policy to one linked result's decoded output.
func (plan *compactionPlan) compactToolResult(text string) (string, string, bool) {
	candidate, action := normalizeCompactionText(text), ""
	if candidate != text && strings.TrimSpace(candidate) != "" {
		action = compactionActionNormalized
	} else {
		candidate = text
	}
	if len(candidate) > plan.settings.maxBytes {
		headTail := plan.settings.policy == CompactionPolicyLight
		return compactionExcerpt(candidate, text, plan.settings.maxBytes, plan.settings.policy, headTail),
			compactionActionExcerpted, true
	}
	if action == "" {
		return "", "", false
	}
	return appendCompactionMarker(candidate, compactionMarker(plan.settings.policy, text)), action, true
}

// compactionMarker is the deterministic provenance marker every compacted text value carries.
func compactionMarker(policy, original string) string {
	sum := sha256.Sum256([]byte(original))
	return fmt.Sprintf("[ccc:compacted policy=%s orig_bytes=%d sha256=%s]",
		policy, len(original), hex.EncodeToString(sum[:])[:8])
}

func appendCompactionMarker(text, marker string) string {
	if strings.HasSuffix(text, "\n") {
		return text + marker
	}
	return text + "\n" + marker
}

// compactionExcerpt bounds a value to the policy's byte limit, snapping both cuts to rune boundaries.
// Light keeps a head and a tail (70/30 of the budget) around the marker; dense keeps a leading excerpt.
func compactionExcerpt(text, original string, limit int, policy string, headTail bool) string {
	marker := compactionMarker(policy, original)
	if !headTail {
		return utf8Prefix(text, limit) + "\n" + marker
	}
	headBudget := limit * 70 / 100
	tailBudget := limit - headBudget
	return utf8Prefix(text, headBudget) + "\n" + marker + "\n" + utf8Suffix(text, tailBudget)
}

// normalizeCompactionText collapses blank-line runs to one blank line, trims trailing horizontal
// whitespace, and folds a run of four or more identical non-empty lines into its first line plus a count.
func normalizeCompactionText(text string) string {
	lines := strings.Split(text, "\n")
	for index := range lines {
		lines[index] = strings.TrimRight(lines[index], " \t\r")
	}
	lines = strings.Split(collapseCompactionNewlines(strings.Join(lines, "\n")), "\n")
	out := make([]string, 0, len(lines))
	for index := 0; index < len(lines); {
		line := lines[index]
		if line == "" {
			out = append(out, line)
			index++
			continue
		}
		end := index
		for end+1 < len(lines) && lines[end+1] == line {
			end++
		}
		if run := end - index + 1; run >= 4 {
			out = append(out, line, fmt.Sprintf("[ccc:repeated count=%d]", run))
		} else {
			out = append(out, lines[index:end+1]...)
		}
		index = end + 1
	}
	return strings.Join(out, "\n")
}

// collapseCompactionNewlines rewrites every run of three or more line feeds as two.
func collapseCompactionNewlines(text string) string {
	var out strings.Builder
	out.Grow(len(text))
	run := 0
	flush := func() {
		if run >= 3 {
			out.WriteString("\n\n")
		} else {
			for written := 0; written < run; written++ {
				out.WriteByte('\n')
			}
		}
		run = 0
	}
	for index := 0; index < len(text); index++ {
		if text[index] == '\n' {
			run++
			continue
		}
		if run > 0 {
			flush()
		}
		out.WriteByte(text[index])
	}
	if run > 0 {
		flush()
	}
	return out.String()
}

// utf8Prefix answers the longest prefix of text at or below limit bytes that ends on a rune boundary.
func utf8Prefix(text string, limit int) string {
	if limit >= len(text) {
		return text
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut]
}

// utf8Suffix answers the longest suffix of text at or below limit bytes that starts on a rune boundary.
func utf8Suffix(text string, limit int) string {
	if limit >= len(text) {
		return text
	}
	start := len(text) - limit
	for start < len(text) && !utf8.RuneStart(text[start]) {
		start++
	}
	return text[start:]
}

// condensedToolInput is dense's replacement for a large tool-call argument object: valid JSON that names
// the compaction instead of forging an argument the source never recorded.
func condensedToolInput(call ToolCall, original, policy string) string {
	sum := sha256.Sum256([]byte(original))
	var out strings.Builder
	out.WriteString(`{"_ccc_compacted":true,"policy":`)
	out.WriteString(jsonStringLiteral(policy))
	out.WriteString(`,"tool":`)
	out.WriteString(jsonStringLiteral(call.Name))
	out.WriteString(`,"orig_bytes":`)
	out.WriteString(strconv.Itoa(len(original)))
	out.WriteString(`,"sha256":`)
	out.WriteString(jsonStringLiteral(hex.EncodeToString(sum[:])[:8]))
	if keys, object := topLevelJSONKeys(original); object {
		encoded, err := json.Marshal(keys)
		if err == nil {
			out.WriteString(`,"keys":`)
			out.Write(encoded)
		}
	}
	out.WriteString("}")
	return out.String()
}

func jsonStringLiteral(text string) string {
	encoded, err := json.Marshal(text)
	if err != nil {
		return `""`
	}
	return string(encoded)
}

// topLevelJSONKeys answers an argument object's own sorted top-level keys; a non-object answers false.
func topLevelJSONKeys(raw string) ([]string, bool) {
	var object map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &object); err != nil || object == nil {
		return nil, false
	}
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys, true
}

func newCompactionSpan(
	ordinal, position int, kind, toolUseID, original, compacted, action string,
) CompactionSpan {
	sum := sha256.Sum256([]byte(original))
	return CompactionSpan{
		Ordinal:        ordinal,
		Position:       position,
		Kind:           kind,
		ToolUseID:      toolUseID,
		OriginalBytes:  len(original),
		CompactedBytes: len(compacted),
		OriginalSHA256: hex.EncodeToString(sum[:]),
		Action:         action,
	}
}

// compactionClass spells one protected reason's class in the selection report's own shape.
func compactionClass(ordinals []int) SelectionClass {
	return SelectionClass{Count: len(ordinals), Regions: spellOrdinalRuns(ordinals)}
}

// compactionLosses are the conversion-loss rows a compacted run adds: the modified values counted by
// kind, with the existing `narrowed` disposition.
func (outcome *compactionOutcome) compactionLosses() []Loss {
	return []Loss{
		{
			Category: compactionLossDialogue, Disposition: DispositionNarrowed,
			Count: outcome.counts[compactionSpanDialogue],
			Detail: "these dialogue values are deterministic excerpts or normalized text under the " +
				"requested policy, not the source's own bytes; each carries a [ccc:compacted …] marker " +
				"and each is audited in conversion.compaction",
		},
		{
			Category: compactionLossResults, Disposition: DispositionNarrowed,
			Count: outcome.counts[compactionSpanResult],
			Detail: "these linked tool results are deterministic excerpts or normalized text under the " +
				"requested policy, not the tool's full recorded output; each carries a [ccc:compacted …] " +
				"marker and each is audited in conversion.compaction",
		},
		{
			Category: compactionLossToolInputs, Disposition: DispositionNarrowed,
			Count: outcome.counts[compactionSpanToolInput],
			Detail: "these tool-call argument objects were replaced by a [_ccc_compacted …] JSON object " +
				"naming the compaction; the target therefore carries no forged arguments, and the " +
				"source's own arguments remain only in the source session",
		},
	}
}

// dispositionsWithCompaction answers the per-record table a compacted run reports: the writer's own rows
// where the closed-selection pipeline ran, else this transform's rows. Every source record gets exactly
// one row carrying its compaction disposition.
func (outcome *compactionOutcome) dispositionsWithCompaction(
	writerRows []SelectionDisposition, implicit bool,
) []SelectionDisposition {
	compaction := make(map[int]string, len(outcome.dispositions))
	for _, row := range outcome.dispositions {
		compaction[row.Position] = row.Compaction
	}
	if len(writerRows) == 0 {
		return outcome.dispositions
	}
	rows := make([]SelectionDisposition, len(writerRows))
	copy(rows, writerRows)
	for index := range rows {
		rows[index].Compaction = compaction[rows[index].Position]
		if implicit {
			// No specification named these records; the writer's plan columns stand, and the
			// selection vocabulary does not apply.
			rows[index].Requirement = ""
		}
	}
	return rows
}
