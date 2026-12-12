package ccc

import (
	"strings"

	"go.kenn.io/agentsview/internal/parser"
)

func codexFormatLimits() []FormatLimit {
	return []FormatLimit{
		{
			Category: "attachments",
			Detail: "a message's own attachments and images are not in the source read at all: the " +
				"inherited reader keeps a message's text, so a conversion cannot say whether a " +
				"message had one and claims no count either way. A tool result is the exception: its " +
				"content field is read as the provider recorded it, and a block the target's " +
				"text-only output has no field for is reported by count " +
				"(unrepresentable_result_blocks)",
		},
		{
			Category: "provider_and_model",
			Detail: "the source's provider and model binding cannot travel: the written session records " +
				"the target's own configured model provider, which is what its loader checks, and no " +
				"model, so the target keeps choosing the model it resumes with",
		},
		{
			Category: "session_cwd",
			Detail: "a Codex rollout always records a session working directory, and the target's loader " +
				"reads a metadata record without one as no session metadata (measured on 0.174.0). A " +
				"source that recorded none -- a VS Code chat session records a workspace name, not a " +
				"directory -- is written with the directory the conversion ran from, and the " +
				"conversion's own session_cwd row says that value is the conversion's observation " +
				"rather than the source's",
		},
		{
			Category: "paginated_thread_store",
			Detail: "only the target's portable rollout is written; its paginated thread store is the " +
				"target harness's own, and it migrates the session on its own",
		},
		{
			Category: "replay",
			Detail: "carried tool calls and results are history: the target does not replay them, and a " +
				"resumed turn is free to run its own tools",
		},
	}
}

const codexUnestablishedOutcome = "the text is not written, this count is not a claim that the record " +
	"wrote none, and a trace the record carries is omitted with it -- counted under reasoning_text " +
	"above, because this target has no plaintext-trace shape: it records reasoning as its provider's " +
	"own encrypted artifact"

func (b *codexRolloutBuilder) losses() []Loss {
	names := b.toolNameOrder
	toolDetail := toolVocabularyDetail(names, b.opts.MaxToolNames, "arguments")
	emptyResultsDetail := "every carried tool result had recorded output text"
	if b.lossEmptyResults > 0 {
		emptyResultsDetail = "the target's function_call_output carries output text only; a result " +
			"this read holds no text for is not written, because an empty string would read as an " +
			"empty tool output. A content field can hold no text at all, or hold only blocks this " +
			"target has no field for (counted above as unrepresentable_result_blocks); output that " +
			"holds only whitespace is counted under its own category (whitespace_only_tool_results)"
	}
	preBoundaryDetail := "no compaction boundary was carried"
	if b.sawBoundary {
		preBoundaryDetail = "the turns before a compaction boundary stay in the file and are counted " +
			"here: the target applies the boundary to its model-visible history, so those turns are " +
			"recorded history the target does not continue from"
	}
	unreadableLinesDetail := malformedLinesLossDetail(b.sourceFidelity)
	summaryTranscriptDetail := summaryTranscriptLossDetail(b.sourceFidelity)
	needsRetryDetail := needsRetryLossDetail(b.sourceFidelity)
	if b.sourceFidelity.NeedsRetry {
		needsRetryDetail += ". A Codex fork whose parent page cannot be read keeps the copied parent " +
			"messages until that parent resolves"
	}
	losses := []Loss{
		{
			Category:    "reasoning_text",
			Disposition: DispositionOmitted,
			Count:       b.lossReasoning,
			Detail: "the target records reasoning as its provider's own encrypted artifact; writing the " +
				"source's plaintext reasoning in its place would present it as a target-native trace",
		},
		{
			Category:    "sidechain_messages",
			Disposition: DispositionOmitted,
			Count:       b.lossSidechain,
			Detail: "a sidechain message is a subagent's turn recorded in the same transcript; the " +
				"target has no subagent attribution for a flat message, so carrying it as an ordinary " +
				"turn would state that the conversation's own agent said it",
		},
		{
			Category:    "system_records",
			Disposition: DispositionOmitted,
			Count:       b.lossSystemRecords,
			Detail: "the target has no system role: its developer channel carries the target's own " +
				"instructions, and a provider's bookkeeping text does not belong there. Only the " +
				"record's own text is omitted; a tool call or result recorded on the same record is " +
				"written as the tool evidence it is",
		},
		{
			Category:    "tool_role_messages",
			Disposition: DispositionOmitted,
			Count:       b.lossToolRoleMessages,
			Detail: "a message the source recorded with the tool role is the tool's own output, and the " +
				"target's function_call_output is where a tool's words belong: the text is carried only " +
				"there, paired with the call it belongs to, and never as a user or agent message, which " +
				"would state that the conversation's own user or agent said the tool's words",
		},
		{
			Category:    "unclassified_role_messages",
			Disposition: DispositionOmitted,
			Count:       b.lossUnclassifiedRoles,
			Detail: "a record whose role this build does not classify has no message in the target to go " +
				"to; writing it as a user or agent message would state a role the source never recorded",
		},
		{
			Category:    "empty_user_messages",
			Disposition: DispositionOmitted,
			Count:       b.lossEmptyUserMessages,
			Detail: "a user record with neither dialogue text nor tool evidence carries nothing the " +
				"target can show, so no message is written for it",
		},
		{
			Category:    "non_dialogue_content",
			Disposition: DispositionOmitted,
			Count:       b.lossNonDialogueText,
			Detail: "the source itself classified these records as carrying no dialogue, and their " +
				"content is not dialogue it rendered either (a tool result the provider recorded with " +
				"a user role): the target has no message that would not state the user said those " +
				"words, so the text is not written",
		},
	}
	losses = append(losses, dialogueLossRows(b.lossUnresolvedDialogue, b.lossUnprojectedDialogue,
		codexUnestablishedOutcome)...)
	return append(losses, []Loss{
		{
			Category:    "whitespace_only_dialogue",
			Disposition: DispositionOmitted,
			Count:       b.lossWhitespaceDialogue,
			Detail: "the source recorded dialogue text that holds nothing but whitespace; the inherited " +
				"Codex reader reads a message whose text is blank after trimming as no message at all, " +
				"so a written record would be in the file but absent from every read of it and the " +
				"round-trip check would report evidence the file holds as missing. The text is not " +
				"written, and any tool evidence the same record carries still is",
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
			Detail:      emptyResultsDetail,
		},
		{
			Category:    "whitespace_only_tool_results",
			Disposition: DispositionOmitted,
			Count:       b.lossWhitespaceResults,
			Detail: "the source recorded output text that holds nothing but whitespace; the inherited " +
				"Codex reader trims a function_call_output's text and reads an output that is only " +
				"whitespace as no result at all, so a written record would be in the file but absent " +
				"from every read of it and the round-trip check would report evidence the file holds " +
				"as missing. The output is not written, and it is named here rather than reported as a " +
				"result that recorded no text",
		},
		{
			Category:    "unrepresentable_result_blocks",
			Disposition: DispositionOmitted,
			Count:       b.lossResultBlocks,
			Detail: "the target's function_call_output carries text only, and the reader's text " +
				"channel carries a block's own text (or result text) and nothing else: a block the " +
				"source recorded with other content (an image payload, a block type this build does " +
				"not read) is not written. The count is of blocks, not of results, and a block whose " +
				"text was carried is not counted",
		},
		{
			Category:    "unresolved_tool_outputs",
			Disposition: DispositionCarriedWithCaveat,
			Count:       b.lossUnresolved,
			Detail: "the source's own parse said these results are the placeholder naming a side file " +
				"it could not read, not the tool's output; that text is what was carried, and only " +
				"results that were written are counted here",
		},
		{
			Category:    "tool_result_outcomes",
			Disposition: DispositionCarriedWithCaveat,
			Count:       b.lossOutcomes,
			Detail: "the target's function_call_output has no outcome field; the result's recorded " +
				"output text is carried as it was, and its recorded status is not. Only results that " +
				"were written are counted here",
		},
		{
			Category:    "empty_tool_inputs",
			Disposition: DispositionCarriedWithCaveat,
			Count:       b.lossEmptyInputs,
			Detail: "the source recorded no input object for these calls; the target's call record needs " +
				"an arguments string, so an empty object was written",
		},
		{
			Category:    "generated_call_ids",
			Disposition: DispositionCarriedWithCaveat,
			Count:       b.lossGeneratedIDs,
			Detail: "the source recorded no tool-use id for these calls or results; the target pairs a " +
				"call and its output by id, so one was generated from the message's own position",
		},
		{
			Category:    "repeated_tool_ids",
			Disposition: DispositionCarriedWithCaveat,
			Count:       b.lossRepeatedToolIDs,
			Detail: "the read answered one tool-use id more than once. Each is written as the " +
				"separate call its own record holds, under the id the source recorded, so the target " +
				"holds multiple calls with that id; a result that names only the id cannot say which " +
				"of them it answers. Nothing is merged into one call and no id is rewritten",
		},
		{
			Category:    "subagent_session_links",
			Disposition: DispositionOmitted,
			Count:       b.lossSubagentLinks,
			Detail: "the source recorded which session these carried calls spawned (the inherited " +
				"Codex parser sets a spawn_agent call's child session id, and the archive read carries " +
				"the same column). The target's log holds that attribution in a spawn-completion event " +
				"of its own (`collab_agent_spawn_end`, whose payload carries the call's id and the " +
				"child's thread id, which the inherited reader turns into this link), and this " +
				"conversion writes no such record: the call itself is written with its id, name and " +
				"arguments, and what is omitted is the attribution of the session it spawned. The " +
				"child session is neither read nor converted -- a conversion's unit is the selected " +
				"session -- and the count is of the calls this conversion wrote",
		},
		{
			Category:    "tool_result_sources",
			Disposition: DispositionOmitted,
			Count:       b.lossResultSources,
			Detail: "the read names which native record carried each result's text (a result block " +
				"inside a message, a `function_call_output`, a wait call's own output event, a " +
				"subagent notification: internal/parser's readers answer this per shape). The " +
				"target's function_call_output carries the text and no such label -- its own read " +
				"answers the analogous question for its own shapes -- so the source's label is " +
				"omitted, counted per result this conversion wrote that recorded one",
		},
		{
			Category:    "result_completion_fallbacks",
			Disposition: DispositionCarriedWithCaveat,
			Count:       b.lossResultFallbacks,
			Detail: "a function_call_output carries the result's text, and its envelope is stamped " +
				"with the instant of the record the result travelled on. Where the read holds no " +
				"instant of the result's own record -- a provider-recorded event with no timestamp, " +
				"or the archive's derived summary, which is stored on the call's own row and has no " +
				"record of its own -- that containing record's instant is written, an instant the " +
				"read answered for that record rather than one this build invented; only results " +
				"this conversion wrote are counted here",
		},
		{
			Category:    "result_record_instants",
			Disposition: DispositionOmitted,
			Count:       b.lossResultInstants,
			Detail: "the source recorded the instant the result itself was recorded on (a result " +
				"event's own envelope instant, which may be later than the record that carried its " +
				"call, and which the archive read answers from the stored event's own column). A " +
				"function_call_output states its call, its text and the envelope's own timestamp, " +
				"and this conversion stamps that envelope with the containing record's instant, not " +
				"with the result's own: the result's own recorded instant is not what the file " +
				"holds. Counted per result this conversion wrote and only where the read answered " +
				"one",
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
			Category:    "provider_binding",
			Disposition: DispositionCarriedWithCaveat,
			Count:       providerBindingCount(b.opts.Provider),
			Detail: "the session records the target's own configured model provider, which is what its " +
				"loader checks when the session is resumed; the value is a binding to the target's " +
				"configuration, not a claim that a target model produced the conversation, and changing " +
				"that configuration later makes the target refuse to resume it",
		},
		{
			Category:    "session_cwd",
			Disposition: DispositionCarriedWithCaveat,
			Count:       flagCount(b.cwdSubstituted),
			Detail: "the source recorded no working directory, and a Codex rollout's session metadata " +
				"always records one: Codex 0.174.0's own reader treats a metadata record without it as " +
				"no session metadata at all, so a rollout that omits it cannot be loaded or resumed " +
				"(measured). The directory written is the one this conversion ran from -- a directory " +
				"this build observed, not a fact the source records -- so a resumed turn starts where " +
				"the conversion was asked to run rather than where the source's session was held",
		},
		{
			Category:    "inactive_branch_records",
			Disposition: DispositionOmitted,
			Count:       b.lossInactiveBranch,
			Detail: "the source's own relations record these turns as a branch the conversation left: " +
				"no later record descends from them, so the source's own loader does not build context " +
				"from them. This target's log is one sequence of records with no parent relation to hang " +
				"a record off, and a response item written into it becomes part of the conversation a " +
				"resumed turn reads, so the branch cannot travel here as recorded history without being " +
				"revived as an active turn; it is omitted instead. The branch is still in the source " +
				"session, and its own conversation can be converted on demand like any other history",
		},
		{
			Category:    "unresolved_source_parents",
			Disposition: DispositionCarriedWithCaveat,
			Count:       b.lossUnresolvedParents,
			Detail: "a relation the read could not place exactly, so a record's place on this line is " +
				"this conversion's reading: the record named the message that made a call while a " +
				"result of that call stands between them in the file (the inherited Pi reader resolves " +
				"a result's descendants to their visible ancestor, so the read answers both relations " +
				"the same way, and the file's own reading -- call → result → what follows -- is what " +
				"keeps the result on this line); the record carried an identity but no parent, and is " +
				"not the conversation's first; or the record named a parent this read does not hold. " +
				"Each of those records is still written; what the count names is that the source's own " +
				"place for it is not the one this line was built from. A record the read answered no " +
				"identity for is never counted: the read's own order is all there is to follow, and " +
				"following it invents nothing",
		},
		{
			Category:    "pre_compaction_history",
			Disposition: DispositionCarriedWithCaveat,
			Count:       b.lossPreBoundary,
			Detail:      preBoundaryDetail,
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
}

func providerBindingCount(provider string) int {
	if strings.TrimSpace(provider) == "" {
		return 0
	}
	return 1
}
