package ccc

import (
	"go.kenn.io/agentsview/internal/parser"
)

const claudeUnestablishedOutcome = "the text is not written, this count is not a claim that the record " +
	"wrote none, and a trace the record carries is omitted with it -- counted under reasoning_text " +
	"above, because this target has no plaintext-trace shape: it records reasoning as its provider's " +
	"own signed artifact"

func (b *claudeTranscriptBuilder) losses() []Loss {
	names := b.toolNameOrder
	toolDetail := toolVocabularyDetail(names, b.opts.MaxToolNames, "input objects")
	preBoundaryDetail := "no compaction boundary was carried"
	if b.sawBoundary {
		preBoundaryDetail = preBoundaryHistoryDetail()
	}
	unreadableLinesDetail := malformedLinesLossDetail(b.sourceFidelity)
	summaryTranscriptDetail := summaryTranscriptLossDetail(b.sourceFidelity)
	needsRetryDetail := needsRetryLossDetail(b.sourceFidelity)
	statusDetail := "no carried result recorded a status the target has no field for"
	if b.lossStatuses > 0 {
		statusDetail = "the target's tool_result block has a boolean error field; a result whose " +
			"recorded status says the call failed is written with it, and any other status is not " +
			"written at all -- the output text travels as it was recorded, and the status word itself " +
			"is named here rather than translated into a meaning it may not have. Only results that " +
			"were written are counted"
	}
	modelDetail := "the source recorded no model on any message"
	if b.lossModels > 0 {
		modelDetail = "the target's message record states which model produced the words, and the " +
			"source's model did not run this session: writing the source's model there would attribute " +
			"the conversation to it. The target keeps choosing its own model, and the target's own " +
			"loader warns when a transcript names a model it cannot restore"
	}
	coalescedDetail := "the source read recorded no call more than once"
	if b.lossCoalescedProjections > 0 {
		coalescedDetail = "the source read recorded these calls once for every file they touched: the " +
			"inherited Codex reader projects one apply_patch into one call per file it names, every " +
			"projection sharing the call's id and its input, so the archive's file-keyed views can " +
			"group by path. The target's tool_use block carries one id and one input, and its reader " +
			"keeps one block per id, so the call is written as the single call those projections are " +
			"projections of, and a call whose recorded id repeats with some other input is answered the " +
			"same way. The call and its input travel -- the patch's own text names every file it " +
			"touched -- and what has no field in the target is the per-file attribution of a second " +
			"projection, which is what this count names"
	}
	losses := []Loss{
		{
			Category:    "reasoning_text",
			Disposition: DispositionOmitted,
			Count:       b.lossReasoning,
			Detail: "the target records reasoning as its provider's own signed artifact; writing the " +
				"source's plaintext reasoning in its place would present it as a target-native trace",
		},
		{
			Category:    "sidechain_messages",
			Disposition: DispositionOmitted,
			Count:       b.lossSidechain,
			Detail: "a sidechain message is a subagent's turn recorded in the same transcript; the " +
				"target's loader drops records flagged as sidechains from the model-visible history " +
				"(measured), so a written record would be evidence in the file that no read of it shows",
		},
		{
			Category:    "system_records",
			Disposition: DispositionOmitted,
			Count:       b.lossSystemRecords,
			Detail: "the target's system records are its own; a provider's bookkeeping text does not " +
				"belong in them. Only the record's own text is omitted; a tool call or result recorded " +
				"on the same record is written as the tool evidence it is",
		},
		{
			Category:    "tool_role_messages",
			Disposition: DispositionOmitted,
			Count:       b.lossToolRoleMessages,
			Detail: "a message the source recorded with the tool role is the tool's own output, and the " +
				"target's tool_result block is where a tool's words belong: the text is carried only " +
				"there, paired with the call it belongs to, and never as a user or assistant message",
		},
		{
			Category:    "unclassified_role_messages",
			Disposition: DispositionOmitted,
			Count:       b.lossUnclassifiedRoles,
			Detail: "a record whose role this build does not classify has no message in the target to go " +
				"to; writing it as a user or assistant message would state a role the source never recorded",
		},
		{
			Category:    "empty_user_messages",
			Disposition: DispositionOmitted,
			Count:       b.lossEmptyUserMessages,
			Detail: "a user record with neither dialogue text nor tool evidence carries nothing the " +
				"target can show, so no record is written for it",
		},
		{
			Category:    "empty_assistant_messages",
			Disposition: DispositionOmitted,
			Count:       b.lossEmptyAssistantMessages,
			Detail: "an assistant record with neither dialogue text nor tool evidence carries nothing " +
				"the target can show, so no record is written for it. The inherited reader produces " +
				"that shape for a usage-only row",
		},
		{
			Category:    "non_dialogue_content",
			Disposition: DispositionOmitted,
			Count:       b.lossNonDialogueText,
			Detail: "the source itself classified these records as carrying no dialogue, and their " +
				"content is not dialogue it rendered either (a tool result the provider recorded with " +
				"a user role): the target has no message that would not state the user said those words",
		},
	}
	losses = append(losses, dialogueLossRows(b.lossUnresolvedDialogue, b.lossUnprojectedDialogue,
		claudeUnestablishedOutcome)...)
	losses = append(losses, []Loss{
		{
			Category:    "whitespace_only_dialogue",
			Disposition: DispositionOmitted,
			Count:       b.lossWhitespaceDialogue,
			Detail: "the source recorded dialogue text that holds nothing but whitespace; the inherited " +
				"reader carries a text block whose text is only whitespace as no text and drops a record " +
				"left with no text and no tool result, so a written record would be in the file but " +
				"absent from every read of it and the round-trip check would report evidence the file " +
				"holds as missing. The text is not written, and any tool evidence the same record " +
				"carries still is",
		},
		{
			Category:    "unpaired_tool_results",
			Disposition: DispositionOmitted,
			Count:       b.lossUnpairedResults,
			Detail: "a tool result whose call this conversion did not carry has no pair in the target, " +
				"and fabricating the call would state a tool invocation the source never recorded",
		},
		{
			Category:    "empty_tool_results",
			Disposition: DispositionOmitted,
			Count:       b.lossEmptyResults,
			Detail: "the target's tool_result block carries text; a result this read holds no text for " +
				"is not written, because an empty string would read as an empty tool output. A content " +
				"field can hold no text at all, or hold only blocks this target has no field for " +
				"(counted as unrepresentable_result_blocks); output that holds only whitespace is " +
				"counted under its own category (whitespace_only_tool_results)",
		},
		{
			Category:    "whitespace_only_tool_results",
			Disposition: DispositionOmitted,
			Count:       b.lossWhitespaceResults,
			Detail: "the source recorded output text that holds nothing but whitespace; the inherited " +
				"reader's block parser reads that as no text, so a written block would be in the file " +
				"but absent from every read of it. The output is not written, and it is named here " +
				"rather than reported as a result that recorded no text",
		},
		{
			Category:    "unrepresentable_result_blocks",
			Disposition: DispositionOmitted,
			Count:       b.lossResultBlocks,
			Detail: "the target's tool_result block carries text, and the reader's text channel carries " +
				"a block's own text (or result text) and nothing else: a block the source recorded with " +
				"other content (an image payload, a block type this build does not read) is not written. " +
				"The count is of blocks, not of results, and a block whose text was carried is not counted",
		},
		{
			Category:    "unresolved_tool_outputs",
			Disposition: DispositionCarriedWithCaveat,
			Count:       b.lossUnresolved,
			Detail: "the source's own parse said these results are the placeholder naming a side file it " +
				"could not read, not the tool's output; that text is what was carried, and only results " +
				"that were written are counted here",
		},
		{
			Category:    "tool_result_statuses",
			Disposition: DispositionCarriedWithCaveat,
			Count:       b.lossStatuses,
			Detail:      statusDetail,
		},
		{
			Category:    "empty_tool_inputs",
			Disposition: DispositionCarriedWithCaveat,
			Count:       b.lossEmptyInputs,
			Detail: "the source recorded no input object for these calls (or recorded one that is not a " +
				"JSON object); the target's tool_use block carries an input object, so an empty object " +
				"was written",
		},
		{
			Category:    "generated_call_ids",
			Disposition: DispositionCarriedWithCaveat,
			Count:       b.lossGeneratedIDs,
			Detail: "the source recorded no tool-use id for these calls or results; the target pairs a " +
				"call and its result by id, so one was generated from the message's own position",
		},
		{
			Category:    "coalesced_tool_call_projections",
			Disposition: DispositionCarriedWithCaveat,
			Count:       b.lossCoalescedProjections,
			Detail:      coalescedDetail,
		},
		{
			Category:    "subagent_session_links",
			Disposition: DispositionOmitted,
			Count:       b.lossSubagentLinks,
			Detail: "the source recorded which session these carried calls spawned (the inherited " +
				"Codex parser sets a spawn_agent call's child session id, and the archive read carries " +
				"the same column). The target's tool_use block carries an id, a name and an input, so " +
				"there is no field for a child session: the call itself is written, and what is omitted " +
				"is the attribution of the session it spawned. The child session is neither read nor " +
				"converted -- a conversion's unit is the selected session -- and the count is of the " +
				"calls this conversion wrote, so a projection coalesced into another call is not " +
				"counted twice",
		},
		{
			Category:    "tool_result_sources",
			Disposition: DispositionOmitted,
			Count:       b.lossResultSources,
			Detail: "the read names which native record carried each result's text (a result block " +
				"inside a message, a `function_call_output`, a wait call's own output event, a " +
				"subagent notification: internal/parser's readers answer this per shape). The " +
				"target's tool_result block carries the text and no such label -- its own read " +
				"answers the analogous question for its own shapes -- so the source's label is " +
				"omitted, counted per result this conversion wrote that recorded one",
		},
		{
			Category:    "result_completion_fallbacks",
			Disposition: DispositionCarriedWithCaveat,
			Count:       b.lossResultFallbacks,
			Detail: "a tool_result block carries the result's text, and the record carrying it states " +
				"the instant of the message the result travelled on. Where the read holds no instant " +
				"of the result's own record -- a provider-recorded event with no timestamp, or the " +
				"archive's derived summary, which is stored on the call's own row and has no record " +
				"of its own -- that containing record's instant is written, an instant the read " +
				"answered for that record rather than one this build invented; only results this " +
				"conversion wrote are counted here",
		},
		{
			Category:    "result_record_instants",
			Disposition: DispositionOmitted,
			Count:       b.lossResultInstants,
			Detail: "the source recorded the instant the result itself was recorded on (a result " +
				"event's own envelope instant, which may be later than the record that carried its " +
				"call, and which the archive read answers from the stored event's own column). A " +
				"Claude Code tool_result block carries an id, its content and an error flag and no " +
				"instant of its own, so the record carrying it states the containing message's " +
				"instant instead: the result's own recorded instant is not what the file holds. " +
				"Counted per result this conversion wrote and only where the read answered one",
		},
		{
			Category:    "substituted_record_instants",
			Disposition: DispositionCarriedWithCaveat,
			Count:       b.clock.substituted,
			Detail:      substitutedRecordInstantsDetail(),
		},
		{
			Category:    "tool_name_vocabulary",
			Disposition: DispositionCarriedWithCaveat,
			Count:       len(names),
			Detail:      toolDetail,
		},
		{
			Category:    "message_model_attribution",
			Disposition: DispositionOmitted,
			Count:       b.lossModels,
			Detail:      modelDetail,
		},
		{
			Category:    "unresolved_source_parents",
			Disposition: DispositionCarriedWithCaveat,
			Count:       b.tree.unresolved,
			Detail:      unresolvedSourceParentsDetail(),
		},
		{
			Category:    "pre_compaction_history",
			Disposition: DispositionCarriedWithCaveat,
			Count:       b.lossPreBoundary,
			Detail:      preBoundaryDetail,
		},
		{
			Category:    "empty_compaction_summary",
			Disposition: DispositionOmitted,
			Count:       b.lossEmptySummary,
			Detail: "the source recorded a compaction boundary whose summary holds no text (the " +
				"inherited Codex reader trims a compacted record's summary, so a summary of whitespace " +
				"alone arrives the same way). The boundary pair is still written, because the marker " +
				"and the summary record are what make the target apply the boundary; the summary record " +
				"holds the empty text rather than an invented summary, and no summary text travels",
		},
		{
			Category:    "malformed_source_lines",
			Disposition: DispositionOmitted,
			Count:       b.sourceFidelity.MalformedLines,
			Detail:      unreadableLinesDetail,
		},
		{
			Category:    "summary_transcript",
			Disposition: DispositionCarriedWithCaveat,
			Count:       flagCount(b.sourceFidelity.TranscriptFidelity == parser.TranscriptFidelitySummary),
			Detail:      summaryTranscriptDetail,
		},
		{
			Category:    "source_needs_retry",
			Disposition: DispositionCarriedWithCaveat,
			Count:       flagCount(b.sourceFidelity.NeedsRetry),
			Detail:      needsRetryDetail,
		},
	}...)
	return append(losses, b.selectionLosses()...)
}

func (b *claudeTranscriptBuilder) selectionLosses() []Loss {
	if !b.selected {
		return nil
	}
	return []Loss{
		{
			Category:    "inactive_branch_records",
			Disposition: DispositionOmitted,
			Count:       b.lossInactiveBranch,
			Detail: "the read established these delivered records off the source's own selected line: " +
				"they stand on a branch the source's conversation left. Writing them into this target " +
				"would chain them onto the entry the source's relation resolves to -- where that entry " +
				"is a compaction boundary's synthesized summary record, the abandoned branch would be " +
				"re-parented onto the boundary and read as post-compaction history. The selected " +
				"conversion omits them instead, counts them here and names this category in each " +
				"record's disposition row; the branch is still in the source session, whose own " +
				"conversation can be converted on demand",
		},
	}
}

func claudeFormatLimits() []FormatLimit {
	return []FormatLimit{
		{
			Category: "session_metadata_record",
			Detail: "a Codex rollout opens with a session_meta record (originator, cli version, source " +
				"kind, git provenance); a Claude Code transcript has no session-level record at all, so " +
				"those fields have no record to travel in. The conversation's own messages are unaffected",
		},
		{
			Category: "turn_boundaries",
			Detail: "Codex records a turn_context record at each turn boundary; the Claude Code " +
				"transcript has no turn record, so a converted session records no turn boundaries in " +
				"the target's vocabulary (the target groups its own turns when it resumes)",
		},
		{
			Category: "model_provider_binding",
			Detail: "the Claude Code transcript records no model provider, so a converted session is " +
				"bound to none: a resumed turn uses whatever model and provider the caller's " +
				"configuration selects, and no configuration change can make the target refuse it",
		},
		{
			Category: "attachments_and_images",
			Detail: "the source read carries no attachment or image bytes, so this conversion has none " +
				"to write and reports no count for them: a per-run \"0 omitted\" would be a claim the " +
				"read cannot support",
		},
		{
			Category: "tool_vocabulary",
			Detail: "tool names travel verbatim as recorded evidence; the target's own tool set is " +
				"unaffected by them, and a resumed turn reads them as history rather than replaying them",
		},
	}
}
