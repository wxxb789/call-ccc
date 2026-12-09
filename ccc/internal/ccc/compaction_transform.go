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
	rows := make([]SelectionDisposition, len(plan.read.Messages))
	var explicit, recentTail, boundary, system []int
	protected, compacted := 0, 0
	var spans []CompactionSpan
	for position, message := range plan.read.Messages {
		row := SelectionDisposition{
			Position: position, Ordinal: message.Ordinal, PulledBy: -1,
			Planned: compactionPlanKept, Disposition: compactionDispositionKept,
		}
		switch protection := plan.protected[position]; {
		case !plan.carried[position]:
			row.Compaction = CompactionDispositionOmitted
			row.Planned, row.Disposition = planName(planOmit), "omitted"
		case protection.protected():
			row.Compaction = CompactionDispositionProtected
			protected++
			if protection.explicit {
				explicit = append(explicit, message.Ordinal)
			}
			if protection.recentTail {
				recentTail = append(recentTail, message.Ordinal)
			}
			if protection.boundary {
				boundary = append(boundary, message.Ordinal)
			}
			if protection.system {
				system = append(system, message.Ordinal)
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

	// The goal's zero-span edges state compacted_spans as an empty array; a nil slice would serialise
	// as null, which a caller iterating the audit reads as "no answer" rather than "no span".
	if spans == nil {
		spans = []CompactionSpan{}
	}
	eligible := spellOrdinalRuns(plan.eligibleOrdinals())
	if eligible == nil {
		eligible = []string{}
	}
	report := CompactionReport{
		Policy:           plan.settings.policy,
		MaxBytes:         plan.settings.maxBytes,
		DialogueMaxBytes: plan.settings.dialogueBytes,
		ProtectRecent:    plan.settings.protectRecent,
		EligibleRegions:  eligible,
		ProtectedRegions: CompactionProtected{
			ExplicitProtect: compactionClass(explicit),
			RecentTail:      compactionClass(recentTail),
			CompactBoundary: compactionClass(boundary),
			SystemRecord:    compactionClass(system),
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
	for position, message := range plan.read.Messages {
		if plan.eligible[position] {
			ordinals = append(ordinals, message.Ordinal)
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
		if next, action, changed := plan.compactText(text, plan.settings.dialogueBytes); changed {
			applyCompactionDialogue(&compacted, next)
			spans = append(spans, newCompactionSpan(
				message.Ordinal, position, CompactionSpanDialogue, "", text, next, action))
		}
	}
	bound, held := plan.binding.record(plan.handles[position])
	if !held {
		return Message{}, nil, errBindingGap
	}
	if plan.settings.policy == CompactionPolicyDense {
		for index := range compacted.ToolCalls {
			if invocationUnit(bound, index).Call != index {
				// A later row of one invocation the read projected across several (a Codex multi-file
				// apply_patch): the writer coalesces the group to its head, so only the head's input
				// crosses and only the head's input is a compacted value.
				continue
			}
			call := &compacted.ToolCalls[index]
			input := strings.TrimSpace(call.InputJSON)
			if len(input) <= plan.settings.maxBytes {
				continue
			}
			next := condensedToolInput(*call, input, plan.settings.policy)
			spans = append(spans, newCompactionSpan(message.Ordinal, position,
				CompactionSpanToolInput, call.ToolUseID, input, next, compactionActionCondensedJSON))
			call.InputJSON = next
		}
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
		next, action, changed := plan.compactText(text, plan.settings.maxBytes)
		if !changed {
			continue
		}
		spans = append(spans, newCompactionSpan(message.Ordinal, position,
			CompactionSpanResult, result.ToolUseID, text, next, action))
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

// compactText applies the policy to one text value: it is normalized first and, past limit bytes, excerpted
// (light keeps a head and a tail, dense a leading excerpt). limit 0 means the value is never bounded.
func (plan *compactionPlan) compactText(text string, limit int) (string, string, bool) {
	candidate, action := normalizeCompactionText(text), ""
	if candidate != text && strings.TrimSpace(candidate) != "" {
		action = compactionActionNormalized
	} else {
		candidate = text
	}
	if limit > 0 && len(candidate) > limit {
		headTail := plan.settings.policy == CompactionPolicyLight
		return compactionExcerpt(candidate, text, limit, plan.settings.policy, headTail),
			compactionActionExcerpted, true
	}
	if action == "" {
		return "", "", false
	}
	return appendCompactionMarker(compactionValidText(candidate),
		compactionMarker(plan.settings.policy, text)), action, true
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
	text = compactionValidText(text)
	if !headTail {
		return utf8Prefix(text, limit) + "\n" + marker
	}
	headBudget := compactionHeadBudget(limit)
	tailBudget := limit - headBudget
	return utf8Prefix(text, headBudget) + "\n" + marker + "\n" + utf8Suffix(text, tailBudget)
}

// compactionHeadBudget answers 70% of one excerpt budget without the product limit*70 the signed range
// cannot hold near MaxInt, where the negative budget it answered reached a slice expression as a panic.
func compactionHeadBudget(limit int) int {
	return limit/10*7 + limit%10*7/10
}

// compactionValidText answers text a compacted document may hold: a raw tool output is arbitrary bytes,
// and the audit's own guarantee is valid UTF-8 whatever the source held.
func compactionValidText(text string) string {
	return strings.ToValidUTF8(text, "\uFFFD")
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
	if limit <= 0 {
		return ""
	}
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
	if limit <= 0 {
		return ""
	}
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
	regions := spellOrdinalRuns(ordinals)
	if regions == nil {
		// Every collection in this audit is the array the goal's edges name, never a null a caller
		// iterating it reads as "no answer".
		regions = []string{}
	}
	return SelectionClass{Count: len(ordinals), Regions: regions}
}

// compactionLosses are the conversion-loss rows a compacted run adds: the modified values counted by
// kind, with the existing `narrowed` disposition.
func (outcome *compactionOutcome) compactionLosses() []Loss {
	if outcome.spans == 0 {
		// The goal's zero-span edge reports no compaction loss: nothing was rewritten, and three
		// zero-count rows would claim a measured compaction the audit's empty span set contradicts.
		return nil
	}
	return []Loss{
		{
			Category: compactionLossDialogue, Disposition: DispositionNarrowed,
			Count: outcome.counts[CompactionSpanDialogue],
			Detail: "these dialogue values are deterministic excerpts or normalized text under the " +
				"requested policy, not the source's own bytes; each carries a [ccc:compacted …] marker " +
				"and each is audited in conversion.compaction",
		},
		{
			Category: compactionLossResults, Disposition: DispositionNarrowed,
			Count: outcome.counts[CompactionSpanResult],
			Detail: "these linked tool results are deterministic excerpts or normalized text under the " +
				"requested policy, not the tool's full recorded output; each carries a [ccc:compacted …] " +
				"marker and each is audited in conversion.compaction",
		},
		{
			Category: compactionLossToolInputs, Disposition: DispositionNarrowed,
			Count: outcome.counts[CompactionSpanToolInput],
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
	if len(writerRows) == 0 {
		return outcome.dispositions
	}
	compaction := make(map[int]string, len(outcome.dispositions))
	for _, row := range outcome.dispositions {
		compaction[row.Position] = row.Compaction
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
