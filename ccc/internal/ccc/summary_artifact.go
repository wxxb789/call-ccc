package ccc

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const SummarySchema = "ccc-summary/v1"

const (
	SummaryOriginGenerated    = "generated"
	SummaryOriginExternalFile = "external-file"
)

const (
	SummaryStyleBrief     = "brief"
	SummaryStyleEvidence  = "evidence"
	SummaryStyleDecisions = "decisions"
	SummaryStyleExternal  = "external"
)

const (
	SummaryDispositionSummarizedKept     = "summarized_kept"
	SummaryDispositionSummarizedReplaced = "summarized_replaced"
	SummaryDispositionRetained           = "retained"
	SummaryDispositionOmitted            = "omitted"
)

const (
	summaryLossContextAdded = "summary_context_added"
	summaryLossReplaced     = "summarized_records_replaced"
	summaryLossTruncated    = "summary_truncated"
)

type SummarySource struct {
	Provider       string       `json:"provider"`
	SessionID      string       `json:"session_id"`
	Cwd            string       `json:"cwd,omitempty"`
	ReadFrom       string       `json:"read_from"`
	BoundarySHA256 string       `json:"boundary_sha256,omitempty"`
	OrdinalSpace   OrdinalSpace `json:"ordinal_space"`
}

type SummaryCoverage struct {
	SummarizedRegions    []string `json:"summarized_regions"`
	RecordCount          int      `json:"record_count"`
	UserMessages         int      `json:"user_messages"`
	AssistantMessages    int      `json:"assistant_messages"`
	ToolCalls            int      `json:"tool_calls"`
	ToolResults          int      `json:"tool_results"`
	CompactionBoundaries int      `json:"compaction_boundaries"`
	SourceRecordsSHA256  string   `json:"source_records_sha256"`
}

type SummaryProvenance struct {
	Records []SummaryRecordRef `json:"records"`
}

type SummaryRecordRef struct {
	Ordinal                int      `json:"ordinal"`
	Position               int      `json:"position"`
	Role                   string   `json:"role"`
	DialogueSHA256         string   `json:"dialogue_sha256,omitempty"`
	ToolUseIDs             []string `json:"tool_use_ids"`
	HasUnresolvedDialogue  bool     `json:"has_unresolved_dialogue"`
	HasUnprojectedDialogue bool     `json:"has_unprojected_dialogue"`
}

type SummarySections struct {
	ToolNames         []string `json:"tool_names"`
	UndischargedCalls []string `json:"undischarged_calls"`
	ErrorResults      []string `json:"error_results"`
	Omissions         []string `json:"omissions"`
}

type SummaryArtifact struct {
	Schema       string            `json:"schema"`
	Origin       string            `json:"origin"`
	Style        string            `json:"style"`
	Source       SummarySource     `json:"source"`
	Coverage     SummaryCoverage   `json:"coverage"`
	Provenance   SummaryProvenance `json:"provenance"`
	Sections     SummarySections   `json:"sections"`
	BodyMarkdown string            `json:"body_markdown"`
	BodyBytes    int               `json:"body_bytes"`
	BodySHA256   string            `json:"body_sha256"`
	Truncated    bool              `json:"truncated"`
}

type SummaryTotals struct {
	RecordsSummarized int `json:"records_summarized"`
	RecordsReplaced   int `json:"records_replaced"`
	RecordsRetained   int `json:"records_retained"`
	SummaryBytes      int `json:"summary_bytes"`
}

type SummaryReport struct {
	Schema                 string          `json:"schema"`
	Origin                 string          `json:"origin"`
	Style                  string          `json:"style"`
	Mode                   string          `json:"mode"`
	MaxBytes               int             `json:"max_bytes"`
	KeepRecent             int             `json:"keep_recent"`
	SummarizedRegions      []string        `json:"summarized_regions"`
	ReplacedRegions        []string        `json:"replaced_regions"`
	RetainedRegions        []string        `json:"retained_regions"`
	RetainedClosureRegions []string        `json:"retained_closure_regions"`
	NotApplicable          *SelectionClass `json:"not_applicable_regions,omitempty"`
	SourceRecordsSHA256    string          `json:"source_records_sha256"`
	SummarySHA256          string          `json:"summary_sha256"`
	SummaryBytes           int             `json:"summary_bytes"`
	InputFile              string          `json:"input_file,omitempty"`
	Truncated              bool            `json:"truncated"`
	Totals                 SummaryTotals   `json:"totals"`
	Detail                 string          `json:"detail,omitempty"`
}

type summaryCall struct {
	id            string
	name          string
	ordinal       int
	keys          []string
	filePath      string
	result        *summaryResult
	resultOutside bool
}

type summaryResult struct {
	id         string
	ordinal    int
	status     string
	bytes      int
	sha256     string
	unresolved bool
}

type summarySpanRecord struct {
	ordinal  int
	role     string
	dialogue recordDialogue
	calls    []summaryCall
	boundary bool
}

type summarySpan struct {
	records      []summarySpanRecord
	coverage     SummaryCoverage
	refs         []SummaryRecordRef
	toolNames    map[string]int
	undischarged []summaryCall
	errors       []summaryResult
	omissions    []string
}

func newSummaryArtifact(
	stream Conversation, positions []int, style, origin string,
) (SummaryArtifact, summarySpan, error) {
	span, err := buildSummarySpan(stream, positions)
	if err != nil {
		return SummaryArtifact{}, summarySpan{}, err
	}
	artifact := SummaryArtifact{
		Schema: SummarySchema,
		Origin: origin,
		Style:  style,
		Source: SummarySource{
			Provider:     stream.Source.Provider,
			SessionID:    stream.Source.SessionID,
			Cwd:          stream.Source.Cwd,
			ReadFrom:     stream.Fidelity.ReadFrom,
			OrdinalSpace: ordinalSpaceOf(recordOrdinals(stream)),
		},
		Coverage: span.coverage,
		Provenance: SummaryProvenance{
			Records: emptyRefs(span.refs),
		},
		Sections: SummarySections{
			ToolNames:         sortedToolNames(span.toolNames),
			UndischargedCalls: summaryCallRefs(span.undischarged),
			ErrorResults:      summaryResultRefs(span.errors),
			Omissions:         emptyIfNil(span.omissions),
		},
	}
	artifact.Coverage.SummarizedRegions = emptyIfNil(artifact.Coverage.SummarizedRegions)
	artifact.Coverage.SourceRecordsSHA256 = summaryRecordsDigest(stream, positions)
	return artifact, span, nil
}

func buildSummarySpan(stream Conversation, positions []int) (summarySpan, error) {
	binding := keepAll(stream)
	handles := binding.recordHandles()
	positionOf := make(map[recordHandle]int, len(handles))
	bounds := make([]boundRecord, len(handles))
	for index, handle := range handles {
		bound, held := binding.record(handle)
		if !held {
			return summarySpan{}, errBindingGap
		}
		positionOf[handle] = index
		bounds[index] = bound
	}
	inSpan := make(map[int]bool, len(positions))
	for _, position := range positions {
		inSpan[position] = true
	}
	linked := make(map[callOccurrence]summaryResult)
	outside := make(map[callOccurrence]bool)
	answered := make(map[callOccurrence]bool)
	unresolvedOutputs, unpairedResults := 0, 0
	for position, bound := range bounds {
		for index, result := range bound.message.ToolResults {
			facts, held := binding.result(bound.results[index])
			if !held {
				return summarySpan{}, errBindingGap
			}
			text, _ := resultText(result)
			entry := summaryResult{
				id: result.ToolUseID, ordinal: bound.message.Ordinal,
				status: summaryResultOutcome(facts), bytes: len(text), sha256: prefix8(fullSHA256(text)),
				unresolved: result.PersistedOutputUnresolved,
			}
			if result.PersistedOutputUnresolved && inSpan[position] {
				unresolvedOutputs++
			}
			if !facts.Linked {
				if inSpan[position] {
					unpairedResults++
				}
				continue
			}
			answered[facts.Call] = true
			callPosition, placed := positionOf[facts.Call.Record]
			if !placed {
				return summarySpan{}, errBindingGap
			}
			if inSpan[callPosition] && inSpan[position] {
				linked[facts.Call] = entry
				continue
			}
			// Only a call inside the span points at its counterpart's place: a call outside it is not
			// summarized, so its result's absence from the span is not an outcome this span withholds.
			if inSpan[callPosition] && !inSpan[position] {
				outside[facts.Call] = true
			}
			if inSpan[position] && !inSpan[callPosition] {
				unpairedResults++
			}
		}
	}

	span := summarySpan{toolNames: map[string]int{}}
	ordinals := make([]int, 0, len(positions))
	projectionOutside := 0
	unresolvedDialogue, unprojectedDialogue := 0, 0
	for _, position := range positions {
		if position < 0 || position >= len(bounds) {
			return summarySpan{}, errBindingGap
		}
		bound := bounds[position]
		message := bound.message
		ordinals = append(ordinals, message.Ordinal)
		switch strings.ToLower(strings.TrimSpace(message.Role)) {
		case "user":
			span.coverage.UserMessages++
		case "assistant":
			span.coverage.AssistantMessages++
		}
		if message.IsCompactBoundary {
			span.coverage.CompactionBoundaries++
		}
		dialogue := dialogueOf(message)
		switch dialogueLossOf(dialogue) {
		case dialogueLossUnresolved:
			unresolvedDialogue++
		case dialogueLossUnprojected:
			unprojectedDialogue++
		}
		recordRef := SummaryRecordRef{
			Ordinal:                message.Ordinal,
			Position:               position,
			Role:                   message.Role,
			ToolUseIDs:             []string{},
			HasUnresolvedDialogue:  dialogue.State == dialogueUnestablished,
			HasUnprojectedDialogue: dialogueLossOf(dialogue) == dialogueLossUnprojected,
		}
		if dialogue.Text != "" {
			recordRef.DialogueSHA256 = fullSHA256(dialogue.Text)
		}
		spanRecord := summarySpanRecord{
			ordinal: message.Ordinal, role: message.Role,
			dialogue: dialogue, boundary: message.IsCompactBoundary,
		}
		for callIndex, call := range message.ToolCalls {
			unit := invocationUnit(bound, callIndex)
			if unit.Call != callIndex {
				if !inSpan[positionOf[unit.Record]] {
					projectionOutside++
				}
				continue
			}
			name := strings.TrimSpace(call.Name)
			if name == "" {
				name = "unknown_tool"
			}
			entry := summaryCall{
				id: strings.TrimSpace(call.ToolUseID), name: name,
				ordinal: message.Ordinal, filePath: strings.TrimSpace(call.FilePath),
			}
			if keys, object := topLevelJSONKeys(call.InputJSON); object {
				entry.keys = keys
			}
			if result, ok := linked[unit]; ok {
				copied := result
				entry.result = &copied
				if copied.status == "error" {
					span.errors = append(span.errors, copied)
				}
			} else if outside[unit] {
				entry.resultOutside = true
			}
			span.coverage.ToolCalls++
			span.toolNames[name]++
			if entry.result == nil && !answered[unit] {
				span.undischarged = append(span.undischarged, entry)
			}
			spanRecord.calls = append(spanRecord.calls, entry)
			if entry.id != "" {
				recordRef.ToolUseIDs = append(recordRef.ToolUseIDs, entry.id)
			}
		}
		span.coverage.ToolResults += len(message.ToolResults)
		span.refs = append(span.refs, recordRef)
		span.records = append(span.records, spanRecord)
	}
	span.coverage.RecordCount = len(positions)
	span.coverage.SummarizedRegions = spellOrdinalRuns(ordinals)
	if len(positions) == 0 {
		if len(stream.Messages) == 0 {
			span.omissions = append(span.omissions,
				"empty_session: the read returned no records, so there is no recorded dialogue, tool call, "+
					"tool result or compaction boundary to summarize")
		} else {
			span.omissions = append(span.omissions,
				"empty_span: no record of the read is in the summarized span (the named regions or the "+
					"selection left every record out, or the records it named carry nothing a target can "+
					"hold), so there is no dialogue, tool call, tool result or compaction boundary in it")
		}
	}
	if unresolvedDialogue > 0 {
		span.omissions = append(span.omissions, fmt.Sprintf(
			"unresolved_dialogue: %d record(s) in the summarized span carry text the read did not establish "+
				"as the model's own words (a persisted reasoning trace rendered into the record, or calls a "+
				"reader may have inlined there); that text is not restated, and the count is not a claim "+
				"that the record wrote none", unresolvedDialogue))
	}
	if unprojectedDialogue > 0 {
		span.omissions = append(span.omissions, fmt.Sprintf(
			"unprojected_dialogue: %d record(s) in the summarized span answer no source projection, so the "+
				"text restated for them is the reader's own Content rather than an answer the source gave",
			unprojectedDialogue))
	}
	if unresolvedOutputs > 0 {
		span.omissions = append(span.omissions, fmt.Sprintf(
			"unresolved_tool_outputs: %d recorded result(s) name a persisted side file the source parser "+
				"could not read; their placeholder text is not presented as tool output", unresolvedOutputs))
	}
	if unpairedResults > 0 {
		span.omissions = append(span.omissions, fmt.Sprintf(
			"unpaired_tool_results: %d recorded result(s) in the summarized span answer no call the read "+
				"links them to inside it; they are not restated", unpairedResults))
	}
	if len(outside) > 0 {
		span.omissions = append(span.omissions, fmt.Sprintf(
			"results_outside_span: %d recorded result(s) of summarized calls lie outside the summarized "+
				"span; their outcome is stated as unrecorded rather than restated", len(outside)))
	}
	if projectionOutside > 0 {
		span.omissions = append(span.omissions, fmt.Sprintf(
			"tool_call_projection_outside_span: %d projected call row(s) stand without their invocation's "+
				"head inside the span", projectionOutside))
	}
	return span, nil
}

func summaryResultOutcome(facts resultFacts) string {
	if !facts.Stated {
		return "unrecorded"
	}
	switch strings.ToLower(strings.TrimSpace(facts.Status)) {
	case "errored", "error", "failed", "failure":
		return "error"
	case "completed", "complete", "success", "succeeded", "ok", "done":
		return "completed"
	default:
		return "unrecorded"
	}
}

func summaryCallRefs(calls []summaryCall) []string {
	refs := make([]string, 0, len(calls))
	for _, call := range calls {
		id := call.id
		if id == "" {
			id = "<unnamed>"
		}
		refs = append(refs, fmt.Sprintf("%s@%d", id, call.ordinal))
	}
	return refs
}

func summaryResultRefs(results []summaryResult) []string {
	refs := make([]string, 0, len(results))
	for _, result := range results {
		id := result.id
		if id == "" {
			id = "<unnamed>"
		}
		refs = append(refs, fmt.Sprintf("%s@%d", id, result.ordinal))
	}
	return refs
}

func sortedToolNames(counts map[string]int) []string {
	names := make([]string, 0, len(counts))
	for name := range counts {
		names = append(names, name)
	}
	sort.Strings(names)
	return emptyIfNil(names)
}

func summaryRecordsDigest(stream Conversation, positions []int) string {
	hash := sha256.New()
	selected := make(map[int]bool, len(positions))
	for _, position := range positions {
		selected[position] = true
	}
	for position, message := range stream.Messages {
		if !selected[position] {
			continue
		}
		summaryDigestField(hash, "ordinal", fmt.Sprintf("%d", message.Ordinal))
		summaryDigestField(hash, "role", message.Role)
		summaryDigestField(hash, "content", message.Content)
		summaryDigestField(hash, "dialogue", dialogueOf(message).Text)
		summaryDigestField(hash, "thinking", message.Thinking)
		summaryDigestField(hash, "system", fmt.Sprintf("%t", message.IsSystem))
		summaryDigestField(hash, "boundary", fmt.Sprintf("%t", message.IsCompactBoundary))
		fmt.Fprintf(hash, "calls %d\n", len(message.ToolCalls))
		for _, call := range message.ToolCalls {
			summaryDigestField(hash, "call_id", call.ToolUseID)
			summaryDigestField(hash, "call_name", call.Name)
			summaryDigestField(hash, "call_input", call.InputJSON)
			summaryDigestField(hash, "call_file", call.FilePath)
		}
		fmt.Fprintf(hash, "results %d\n", len(message.ToolResults))
		for _, result := range message.ToolResults {
			summaryDigestField(hash, "result_id", result.ToolUseID)
			summaryDigestField(hash, "result_status", result.Status)
			summaryDigestField(hash, "result_content", result.ContentRaw)
			summaryDigestField(hash, "result_decoded", fmt.Sprintf("%t", result.ContentDecoded))
			summaryDigestField(hash, "result_unresolved", fmt.Sprintf("%t", result.PersistedOutputUnresolved))
		}
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func summaryDigestField(hash hashWriter, name, value string) {
	fmt.Fprintf(hash, "%s %d:", name, len(value))
	hash.Write([]byte(value))
	hash.Write([]byte{'\n'})
}

type hashWriter interface {
	Write([]byte) (int, error)
}

func fullSHA256(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func emptyIfNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func emptyRefs(refs []SummaryRecordRef) []SummaryRecordRef {
	if refs == nil {
		return []SummaryRecordRef{}
	}
	return refs
}

func summaryToken(value string) string {
	valid := summaryValidText(value)
	var out strings.Builder
	out.Grow(len(valid))
	for i := 0; i < len(valid); {
		r, size := utf8.DecodeRuneInString(valid[i:])
		if r <= ' ' || r == 0x7f || r == '[' || r == ']' || r == '=' || r == '%' || r == ':' ||
			unicode.IsSpace(r) || unicode.IsControl(r) {
			for j := i; j < i+size; j++ {
				fmt.Fprintf(&out, "%%%02X", valid[j])
			}
		} else {
			out.WriteString(valid[i : i+size])
		}
		i += size
	}
	return out.String()
}

func decodeSummaryToken(token string) (string, bool) {
	var out []byte
	for i := 0; i < len(token); {
		if token[i] != '%' {
			r, size := utf8.DecodeRuneInString(token[i:])
			if r == utf8.RuneError && size == 1 {
				return "", false
			}
			if r <= ' ' || r == 0x7f || r == '[' || r == ']' || r == '=' || r == ':' ||
				unicode.IsSpace(r) || unicode.IsControl(r) {
				return "", false
			}
			out = append(out, token[i:i+size]...)
			i += size
			continue
		}
		if i+2 >= len(token) {
			return "", false
		}
		value, err := strconv.ParseUint(token[i+1:i+3], 16, 8)
		if err != nil {
			return "", false
		}
		out = append(out, byte(value))
		i += 3
	}
	if !utf8.Valid(out) {
		return "", false
	}
	return string(out), true
}
