package ccc

import (
	"fmt"
	"strings"
)

const summaryExcerptBytes = 480

func (artifact SummaryArtifact) Envelope() string {
	ordinals := "none"
	if len(artifact.Coverage.SummarizedRegions) > 0 {
		ordinals = strings.Join(artifact.Coverage.SummarizedRegions, ",")
	}
	// The envelope is the machine-read line: its `key=value` fields and `[…]` groups take one token, so
	// the source is spelled as one here and kept byte-raw in the artifact's own JSON.
	source := summaryToken(artifact.Source.Provider) + ":" + summaryToken(artifact.Source.SessionID)
	return fmt.Sprintf(
		"[ccc:summary schema=%s origin=%s style=%s source=%s ordinals=%s source_sha256=%s summary_sha256=%s]\n%s\n[/ccc:summary]",
		artifact.Schema, artifact.Origin, artifact.Style, source, ordinals,
		prefix8(artifact.Coverage.SourceRecordsSHA256), prefix8(artifact.BodySHA256),
		artifact.BodyMarkdown)
}

func renderSummaryBody(artifact SummaryArtifact, span summarySpan) string {
	var out strings.Builder
	switch artifact.Style {
	case SummaryStyleEvidence:
		renderSummaryHeader(&out, artifact, "evidence")
		renderSummaryOpening(&out, span)
		renderSummaryTools(&out, span)
		renderSummaryLatest(&out, span)
		renderSummaryEvidence(&out, span)
	case SummaryStyleDecisions:
		renderSummaryHeader(&out, artifact, "decisions")
		renderSummaryDecisions(&out, span)
	default:
		renderSummaryHeader(&out, artifact, "brief")
		renderSummaryOpening(&out, span)
		renderSummaryTools(&out, span)
		renderSummaryLatest(&out, span)
	}
	renderSummaryDisclosure(&out, span)
	body := strings.TrimRight(out.String(), "\n") + "\n"
	return summaryValidText(body)
}

func renderSummaryHeader(out *strings.Builder, artifact SummaryArtifact, style string) {
	fmt.Fprintf(out, "# Conversation summary (%s)\n\n", style)
	fmt.Fprintf(out, "- source: %s:%s\n", artifact.Source.Provider, artifact.Source.SessionID)
	if artifact.Source.Cwd != "" {
		fmt.Fprintf(out, "- cwd: %s\n", summaryOneLine(artifact.Source.Cwd))
	}
	if artifact.Source.BoundarySHA256 != "" {
		fmt.Fprintf(out, "- source boundary sha256: %s\n", artifact.Source.BoundarySHA256)
	}
	coverage := artifact.Coverage
	fmt.Fprintf(out, "- records: %d (%d user, %d assistant, %d tool call(s), %d tool result(s), "+
		"%d compaction boundary(ies))\n",
		coverage.RecordCount, coverage.UserMessages, coverage.AssistantMessages,
		coverage.ToolCalls, coverage.ToolResults, coverage.CompactionBoundaries)
	ordinals := strings.Join(coverage.SummarizedRegions, ",")
	if ordinals == "" {
		ordinals = "none"
	}
	fmt.Fprintf(out, "- ordinals: %s\n", ordinals)
	fmt.Fprintf(out, "- source_records_sha256: %s\n", coverage.SourceRecordsSHA256)
	if coverage.RecordCount == 0 {
		if artifact.Source.OrdinalSpace.Records == 0 {
			fmt.Fprintf(out, "- empty session: the read returned no records\n")
		} else {
			fmt.Fprintf(out, "- empty span: no record of the read is in this summary\n")
		}
	}
	out.WriteString("\n")
}

func renderSummaryOpening(out *strings.Builder, span summarySpan) {
	out.WriteString("## Opening user intent\n\n")
	for _, record := range span.records {
		if !strings.EqualFold(strings.TrimSpace(record.role), "user") ||
			record.dialogue.State == dialogueUnestablished || record.dialogue.Text == "" {
			continue
		}
		fmt.Fprintf(out, "- ordinal %d: %s\n\n", record.ordinal, summaryExcerpt(record.dialogue.Text))
		return
	}
	out.WriteString("- none recorded in the summarized span\n\n")
}

func renderSummaryTools(out *strings.Builder, span summarySpan) {
	out.WriteString("## Tools observed\n\n")
	if len(span.toolNames) == 0 {
		out.WriteString("- none recorded in the summarized span\n\n")
		return
	}
	for _, name := range sortedToolNames(span.toolNames) {
		fmt.Fprintf(out, "- %s ×%d\n", name, span.toolNames[name])
	}
	out.WriteString("\n")
}

func renderSummaryLatest(out *strings.Builder, span summarySpan) {
	out.WriteString("## Latest carried exchange\n\n")
	user, userOK := lastSummaryDialogue(span, "user")
	assistant, assistantOK := lastSummaryDialogue(span, "assistant")
	if userOK {
		fmt.Fprintf(out, "- ordinal %d (user): %s\n", user.ordinal, summaryExcerpt(user.dialogue.Text))
	} else {
		out.WriteString("- no carried user prompt in the summarized span\n")
	}
	if assistantOK {
		fmt.Fprintf(out, "- ordinal %d (assistant): %s\n",
			assistant.ordinal, summaryExcerpt(assistant.dialogue.Text))
	} else {
		out.WriteString("- no carried assistant dialogue in the summarized span\n")
	}
	out.WriteString("\n")
}

func renderSummaryEvidence(out *strings.Builder, span summarySpan) {
	out.WriteString("## Turn index\n\n")
	if len(span.records) == 0 {
		out.WriteString("- none recorded in the summarized span\n\n")
		return
	}
	for _, record := range span.records {
		fmt.Fprintf(out, "### ordinal %d · %s\n\n", record.ordinal, record.role)
		if record.boundary {
			out.WriteString("- compaction boundary: pre-boundary history is not expanded\n")
		}
		switch record.dialogue.State {
		case dialogueUnestablished:
			out.WriteString("- dialogue: unresolved (not restated)\n")
		default:
			if record.dialogue.Text == "" {
				out.WriteString("- dialogue: none recorded\n")
			} else {
				fmt.Fprintf(out, "- dialogue: %s\n", summaryExcerpt(record.dialogue.Text))
			}
		}
		for _, call := range record.calls {
			line := fmt.Sprintf("- call %s %s", summaryID(call.id), call.name)
			if len(call.keys) > 0 {
				line += " keys=" + strings.Join(call.keys, ",")
			}
			out.WriteString(line + "\n")
			switch {
			case call.result != nil && call.result.unresolved:
				fmt.Fprintf(out, "  - result: unrecorded (persisted output unresolved)\n")
			case call.result != nil:
				fmt.Fprintf(out, "  - result: %s bytes=%d sha256=%s\n",
					call.result.status, call.result.bytes, call.result.sha256)
			case call.resultOutside:
				fmt.Fprintf(out, "  - result: unrecorded (recorded outside the summarized span)\n")
			default:
				fmt.Fprintf(out, "  - result: unrecorded\n")
			}
		}
		out.WriteString("\n")
	}
}

func renderSummaryDecisions(out *strings.Builder, span summarySpan) {
	out.WriteString("## Requests / prompts\n\n")
	requests := 0
	for _, record := range span.records {
		if !strings.EqualFold(strings.TrimSpace(record.role), "user") ||
			record.dialogue.State == dialogueUnestablished || record.dialogue.Text == "" {
			continue
		}
		requests++
		fmt.Fprintf(out, "- ordinal %d: %s\n", record.ordinal, summaryExcerpt(record.dialogue.Text))
	}
	if requests == 0 {
		out.WriteString("- none recorded in the summarized span\n")
	}
	out.WriteString("\n## Recorded actions\n\n")
	actions := 0
	for _, record := range span.records {
		for _, call := range record.calls {
			actions++
			line := fmt.Sprintf("- ordinal %d · %s", record.ordinal, call.name)
			switch {
			case call.filePath != "":
				line += " · " + call.filePath
			case call.keys != nil:
				line += " · keys=" + strings.Join(call.keys, ",")
			}
			if outcome := summaryCallOutcome(call); outcome != "" {
				line += " · " + outcome
			}
			out.WriteString(line + "\n")
		}
	}
	if actions == 0 {
		out.WriteString("- none recorded in the summarized span\n")
	}
	out.WriteString("\n## Final recorded state\n\n")
	assistant, ok := lastSummaryDialogue(span, "assistant")
	if ok {
		fmt.Fprintf(out, "- latest assistant dialogue at ordinal %d: %s\n",
			assistant.ordinal, summaryExcerpt(assistant.dialogue.Text))
	} else {
		out.WriteString("- no carried assistant dialogue in the summarized span\n")
	}
	for _, call := range span.undischarged {
		fmt.Fprintf(out, "- undischarged call %s at ordinal %d\n", summaryID(call.id), call.ordinal)
	}
	for _, result := range span.errors {
		fmt.Fprintf(out, "- error result %s at ordinal %d\n", summaryID(result.id), result.ordinal)
	}
	out.WriteString("\n")
}

func renderSummaryDisclosure(out *strings.Builder, span summarySpan) {
	if len(span.omissions) == 0 {
		return
	}
	out.WriteString("## Disclosure\n\n")
	for _, omission := range span.omissions {
		fmt.Fprintf(out, "- %s\n", omission)
	}
	out.WriteString("\n")
}

func summaryCallOutcome(call summaryCall) string {
	switch {
	case call.result != nil && call.result.unresolved:
		return "result=unrecorded (persisted output unresolved)"
	case call.result != nil && call.result.status == "error":
		return "result=error"
	case call.result != nil:
		return "result=" + call.result.status
	case call.resultOutside:
		return "result=unrecorded (recorded outside the summarized span)"
	default:
		return "result=unrecorded"
	}
}

func lastSummaryDialogue(span summarySpan, role string) (summarySpanRecord, bool) {
	for index := len(span.records) - 1; index >= 0; index-- {
		record := span.records[index]
		if strings.EqualFold(strings.TrimSpace(record.role), role) &&
			record.dialogue.State != dialogueUnestablished && record.dialogue.Text != "" {
			return record, true
		}
	}
	return summarySpanRecord{}, false
}

func summaryID(id string) string {
	if strings.TrimSpace(id) == "" {
		return "<unnamed>"
	}
	return id
}

func summaryExcerpt(text string) string {
	text = summaryOneLine(summaryValidText(text))
	if len(text) <= summaryExcerptBytes {
		return text
	}
	return utf8Prefix(text, summaryExcerptBytes) + "…"
}

func boundSummaryBody(body string, limit int) (string, bool) {
	body = summaryValidText(body)
	if len(body) <= limit {
		return body, false
	}
	notice := fmt.Sprintf("\n[ccc:summary truncated: body bounded at %d bytes]\n", limit)
	budget := limit - len(notice)
	if budget < 0 {
		budget, notice = limit, ""
	}
	return utf8Prefix(body, budget) + notice, true
}

func summaryValidText(text string) string {
	return strings.ToValidUTF8(text, "\uFFFD")
}

func prefix8(digest string) string {
	if len(digest) < 8 {
		return digest
	}
	return digest[:8]
}

func summaryOneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}
