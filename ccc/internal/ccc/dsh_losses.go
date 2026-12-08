package ccc

import (
	"go.kenn.io/agentsview/internal/parser"
)

func dshFormatLimits() []FormatLimit {
	return []FormatLimit{
		{
			Category: "resume_interface",
			Detail: "DSH 0.1.2-alpha.4 exposes native resume through its ACP stdio profile " +
				"(`dsh --profile acp`, then the `session/resume` request); no shipped profile accepts a " +
				"resume flag, so the printed command starts the server that owns the session and an ACP " +
				"client sends the session id. The load and resume verifications drive exactly that " +
				"protocol",
		},
		{
			Category: "request_header_context",
			Detail: "a DSH log records each request's header (system prompt, tool schemas and sampling " +
				"configuration) in its own `request/header` events. Those belong to the requests the " +
				"source harness made and cannot travel; the resumed turn appends the target home's own " +
				"header",
		},
		{
			Category: "message_model_attribution",
			Detail: "an assistant record's source names the route and model that produced that message, " +
				"as the read answered them; it is not a binding the harness restores. The resumed " +
				"turn's model comes from the target home's configuration, and a source message that " +
				"recorded no model is written with the placeholder `unrecorded` (counted under " +
				"model_attribution_absent)",
		},
		{
			Category: "replay",
			Detail: "carried tool calls and results are history: the harness does not replay them, and " +
				"a resumed turn is free to run its own tools",
		},
	}
}

func (b *dshSessionBuilder) losses() []Loss {
	toolDetail := toolVocabularyDetail(b.toolNameOrder, b.opts.MaxToolNames, "argument strings")
	preBoundaryDetail := "no compaction boundary was carried"
	if b.lossBoundaries > 0 {
		preBoundaryDetail = "the source recorded a compaction boundary, which DSH expresses by replacing " +
			"ranges of its own surface; this writer does not synthesize that replacement, so records " +
			"before the last boundary are not written and the resumed session starts at the first " +
			"record the boundary left active. Reviving them as ordinary history would present " +
			"deliberately inactive records as the conversation the source resumes"
	}
	losses := []Loss{
		{
			Category: "reasoning_text", Disposition: DispositionOmitted, Count: b.lossReasoning,
			Detail: "the target records reasoning as its provider's own trace; writing the source's " +
				"persisted reasoning as a DSH reasoning block would present it as the target provider's " +
				"own artifact",
		},
		{
			Category: "sidechain_messages", Disposition: DispositionOmitted, Count: b.lossSidechain,
			Detail: "a subagent's turn recorded in the same transcript; the target has no subagent " +
				"attribution for a flat message, and writing it as the conversation's own turn would " +
				"state that the main agent said it",
		},
		{
			Category: "inactive_branch_records", Disposition: DispositionOmitted, Count: b.lossInactiveBranch,
			Detail: "the source's own relations record these turns as a branch the conversation left: " +
				"no later record descends from them, so the source's own loader does not build context " +
				"from them. This target's log is one linear sequence with no parent relation, and a " +
				"record written into it becomes part of the conversation a resumed turn reads, so the " +
				"branch is omitted rather than revived as active history; it remains in the source " +
				"session and can be converted on demand like any other history",
		},
		{
			Category: "unresolved_source_parents", Disposition: DispositionCarriedWithCaveat,
			Count: b.lossUnresolvedParents,
			Detail: "a relation the read could not place exactly, so a record's place on this line is " +
				"this conversion's reading (a parent the read does not hold, a result's descendant " +
				"resolved to its visible ancestor, or a record with an identity and no parent); each " +
				"such record is still written, and the count names that its own place is not the one " +
				"this line was built from",
		},
		{
			Category: "system_records", Disposition: DispositionOmitted, Count: b.lossSystem,
			Detail: "the target's system and developer messages are its own; a provider's bookkeeping " +
				"text is not written as either. Tool evidence on such a record travels as the tool " +
				"events it is",
		},
		{
			Category: "tool_role_messages", Disposition: DispositionOmitted, Count: b.lossToolRole,
			Detail: "a record whose own role is tool has no dialogue shape here; its results are " +
				"written as the tool-result events they are",
		},
		{
			Category: "unclassified_role_messages", Disposition: DispositionOmitted, Count: b.lossUnclassified,
			Detail: "the source wrote a role this format has no message for",
		},
		{
			Category: "empty_user_messages", Disposition: DispositionOmitted, Count: b.lossEmptyUser,
			Detail: "a user record with no dialogue and no tool evidence has no message to write",
		},
		{
			Category: "empty_assistant_messages", Disposition: DispositionOmitted, Count: b.lossEmptyAssistant,
			Detail: "an assistant record with no dialogue and no writable tool call has no message",
		},
		{
			Category: "whitespace_only_dialogue", Disposition: DispositionOmitted, Count: b.lossWhitespace,
			Detail: "text that is only whitespace reads as no message to the target's own reader",
		},
		{
			Category: "non_dialogue_content", Disposition: DispositionOmitted, Count: b.lossNonDialogue,
			Detail: "a user record whose text the source itself classified as not dialogue; writing it " +
				"as the user's turn would state that the user said the tool's words",
		},
		{
			Category: "unrepresentable_record_content", Disposition: DispositionOmitted,
			Count: b.lossUnrepresentable,
			Detail: "tool calls or dialogue recorded on a record that has no assistant message in this " +
				"format; they are omitted rather than attributed to a role that did not write them",
		},
		{
			Category: "unpaired_tool_results", Disposition: DispositionOmitted, Count: b.lossUnpairedResults,
			Detail: "a result with no call pending in the open step: DSH records a result inside the " +
				"step that made the call, and inventing the call would fabricate an invocation",
		},
		{
			Category: "unpaired_tool_calls", Disposition: DispositionOmitted, Count: b.lossUnpairedCalls,
			Detail: "a recorded call whose result has no writable text (or no result) is omitted: " +
				"writing it would open a tool call the resumed provider sees unanswered, and writing a " +
				"result would fabricate an output",
		},
		{
			Category: "empty_tool_results", Disposition: DispositionOmitted, Count: b.lossEmptyResults,
			Detail: "a result recorded with no output text; the call it answered is counted under " +
				"unpaired_tool_calls",
		},
		{
			Category: "whitespace_only_tool_results", Disposition: DispositionOmitted,
			Count:  b.lossWhitespaceResult,
			Detail: "output text that is only whitespace is carried as no text",
		},
		{
			Category: "unrepresentable_result_blocks", Disposition: DispositionOmitted,
			Count:  b.lossResultBlocks,
			Detail: "content blocks in a result the target's text channel cannot carry",
		},
		{
			Category: "unresolved_tool_outputs", Disposition: DispositionOmitted,
			Count: b.lossUnresolvedResult,
			Detail: "the source reader could not read the result's persisted output, so its placeholder " +
				"is not presented as the tool's output",
		},
		{
			Category: "tool_result_statuses", Disposition: DispositionOmitted, Count: b.lossStatuses,
			Detail: "DSH's tool-result block has an error flag and no status word; a status with no " +
				"error meaning is omitted while the output text travels",
		},
		{
			Category: "empty_tool_inputs", Disposition: DispositionCarriedWithCaveat, Count: b.lossEmptyInputs,
			Detail: "a call recorded without an input object is written with an empty object so its " +
				"identity and pairing survive",
		},
		{
			Category: "coalesced_tool_call_projections", Disposition: DispositionOmitted,
			Count: b.lossCoalesced,
			Detail: "the source read recorded one call more than once (a projected multi-file call); " +
				"the target keeps one call per id",
		},
		{
			Category: "subagent_session_links", Disposition: DispositionOmitted, Count: b.lossSubagentLinks,
			Detail: "the target's call record has no field for a child session id",
		},
		{
			Category: "tool_result_sources", Disposition: DispositionOmitted, Count: b.lossResultSources,
			Detail: "the read's label for the native record that carried a result's text has no field here",
		},
		{
			Category: "result_record_instants", Disposition: DispositionOmitted, Count: b.lossResultInstants,
			Detail: "a result's own recorded instant is not what the log holds: the tool-result event is " +
				"stamped with the containing record's instant, and the two are counted apart",
		},
		{
			Category: "result_completion_fallbacks", Disposition: DispositionCarriedWithCaveat,
			Count: b.lossResultFallbacks,
			Detail: "a result record carried no instant of its own, so the containing record's instant " +
				"is what the log stamps on it",
		},
		{
			Category: "substituted_record_instants", Disposition: DispositionCarriedWithCaveat, Count: b.clock.substituted,
			Detail: substitutedRecordInstantsDetail(),
		},
		{
			Category: "tool_name_vocabulary", Disposition: DispositionCarriedWithCaveat,
			Count: len(b.toolNameOrder), Detail: toolDetail,
		},
		{
			Category: "model_attribution_absent", Disposition: DispositionCarriedWithCaveat,
			Count: b.lossModels,
			Detail: "the source recorded no model on these assistant records; DSH's message source " +
				"requires one, so the placeholder " + dshUnrecordedModel + " is written and this count " +
				"names it. It is not a model id and no turn runs under it: the resumed turn's model " +
				"comes from the target home's own configuration",
		},
		{
			Category: "pre_compaction_history", Disposition: DispositionOmitted, Count: b.lossPreBoundary,
			Detail: preBoundaryDetail,
		},
		{
			Category: "compaction_boundaries", Disposition: DispositionOmitted, Count: b.lossBoundaries,
			Detail: "DSH records compaction as a surface replacement plus its own compaction events; " +
				"this writer does not synthesize that pair, so the boundary record itself is omitted " +
				"and counted here",
		},
		{
			Category: "empty_compaction_summary", Disposition: DispositionOmitted, Count: b.lossEmptySummary,
			Detail: "the omitted boundary carried no summary text",
		},
		{
			Category: "malformed_source_lines", Disposition: DispositionOmitted,
			Count:  b.sourceFidelity.MalformedLines,
			Detail: malformedLinesLossDetail(b.sourceFidelity),
		},
		{
			Category: "summary_transcript", Disposition: DispositionCarriedWithCaveat,
			Count:  flagCount(b.sourceFidelity.TranscriptFidelity == parser.TranscriptFidelitySummary),
			Detail: summaryTranscriptLossDetail(b.sourceFidelity),
		},
		{
			Category: "source_needs_retry", Disposition: DispositionCarriedWithCaveat,
			Count:  flagCount(b.sourceFidelity.NeedsRetry),
			Detail: needsRetryLossDetail(b.sourceFidelity),
		},
	}
	losses = append(losses, dialogueLossRows(b.lossUnresolved, b.lossUnprojected,
		"the text is not written, this count is not a claim that the record wrote none, and this "+
			"target's reasoning block is its provider's own artifact, so a trace the record carries is "+
			"omitted with it (reasoning_text)")...)
	return losses
}
