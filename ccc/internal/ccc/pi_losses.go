package ccc

import (
	"go.kenn.io/agentsview/internal/parser"
)

func piModelDetail(family string) string {
	if family == piFamilyOMP {
		return "OMP's message record states which model and which provider produced the words, and its own " +
			"request builder reads both on every assistant record of the session it resumes: a record " +
			"without a provider (or without a model) makes the next turn fail while it builds its request " +
			"(measured on 18.18.7, `undefined is not an object (evaluating 'e.length')`, by dropping the " +
			"member from one record of an otherwise loadable session). The model travels verbatim where " +
			"the source's own message recorded one -- the record states that recorded model -- while the " +
			"provider is the *target home's* own configured endpoint, asked of the harness: the inherited " +
			"read answers no endpoint attribution for a message, and the source's own provider label is a " +
			"name the target home need not define, so the field states the endpoint this session runs " +
			"under rather than one that served the words. A record whose model the read did not answer " +
			"carries the harness's own configured model id for the same measured reason. What the source's " +
			"conversation is, and which model wrote each turn the read answered, is unchanged by it"
	}
	return "Pi's message record states which model and which provider produced the words. The " +
		"model travels verbatim -- it is what the source's own message recorded, and the target's own " +
		"totals then count the turn under the model that wrote it. The provider does not: the " +
		"inherited read answers no endpoint attribution for a message (the Pi reader projects a " +
		"message's model and not its provider), and the read's session-level provider names the " +
		"*harness* that wrote the words -- `claude`, `codex`, `pi` -- which is not an endpoint the " +
		"target's own configuration defines, so no provider is written rather than that label. A Pi " +
		"session binds no provider to itself, so nothing is refused when the resumed session runs " +
		"under another model"
}

const piFamilyUnestablishedOutcome = "the text is not written, this count is not a claim that the " +
	"record wrote none, and the record's own reasoning still travels as the `thinking` block it was " +
	"recorded in where the record's role is the assistant's -- the role this format writes the block " +
	"on alone -- while a trace on a record of another role has no shape here and is counted as omitted " +
	"(non_assistant_reasoning)"

func (b *piSessionBuilder) losses() []Loss {
	toolDetail := toolVocabularyDetail(b.toolNameOrder, b.opts.MaxToolNames, "argument objects")
	preBoundaryDetail := "no compaction boundary was carried"
	if b.sawBoundary {
		preBoundaryDetail = preBoundaryHistoryDetail()
	}
	// Select by modelAttributionCount (not lossModels alone): OMP can supply target fallback models
	// on every record while lossModels is zero.
	modelDetail := "the source recorded no model on any message"
	if b.modelAttributionCount() > 0 {
		modelDetail = piModelDetail(b.shape.Name)
	}
	losses := append([]Loss{
		{
			Category:    "reasoning_text",
			Disposition: DispositionCarriedWithCaveat,
			Count:       b.lossReasoning,
			Detail: "Pi persists a reasoning trace as a `thinking` content block of the assistant " +
				"message that produced it, and that block is the shape the source's own trace is " +
				"written into: the trace travels as the source recorded it, with no signature forged " +
				"for it. A trace recorded on a record of another role has no such block; that " +
				"omission is counted separately (non_assistant_reasoning). A resumed turn reads the " +
				"trace it reads as history rather than replaying it",
		},
		{
			Category:    "non_assistant_reasoning",
			Disposition: DispositionOmitted,
			Count:       b.lossNonAssistantReasoning,
			Detail: "Pi writes a reasoning trace as a `thinking` block of the assistant message that " +
				"produced it and of no other role, so a trace recorded on a record whose role is not " +
				"the assistant's -- a user prompt carrying one, or a record of a role this format " +
				"has no message for -- has no shape here and is omitted. The record's own text is " +
				"governed by its own category; this count names the trace alone",
		},
		{
			Category:    "sidechain_messages",
			Disposition: DispositionOmitted,
			Count:       b.lossSidechain,
			Detail: "a sidechain message is a subagent's turn recorded in the same session file; Pi's own " +
				"loader keeps such records out of the session's context, so a written entry would be " +
				"evidence in the file that no read of it shows. A conversion's unit is the selected " +
				"session",
		},
		{
			Category:    "system_records",
			Disposition: DispositionOmitted,
			Count:       b.lossSystemRecords,
			Detail: "Pi's system entries carry its own prompt and tool loadout; a provider's bookkeeping " +
				"text does not belong in them. Only the record's own text is omitted; a tool call or " +
				"result recorded on the same record is written as the tool evidence it is",
		},
		{
			Category:    "tool_role_messages",
			Disposition: DispositionOmitted,
			Count:       b.lossToolRoles,
			Detail: "a message the source recorded with the tool role is the tool's own output, and Pi's " +
				"toolResult entry is where a tool's words belong: the text is carried there, in a result " +
				"paired with the call it belongs to",
		},
		{
			Category:    "synthesized_tool_call_messages",
			Disposition: DispositionCarriedWithCaveat,
			Count:       b.lossCarriedCallEntries,
			Detail: "these entries are this conversion's: the source recorded the calls on a record " +
				"this conversion writes no message entry of its own for -- a provider's system " +
				"record, a role the format has no message for, a user record whose calls its text " +
				"entry cannot hold, or an assistant record whose dialogue is whitespace alone -- and " +
				"Pi records a call as a block of the assistant message that made it, so the calls are " +
				"written in an entry of their own. The entry carries the recorded call blocks and " +
				"their results and no dialogue",
		},
		{
			Category:    "unclassified_role_messages",
			Disposition: DispositionOmitted,
			Count:       b.lossUnclassified,
			Detail: "a record whose role this build does not classify has no entry in the target to go " +
				"to; writing it as a user or assistant message would state a role the source never recorded",
		},
		{
			Category:    "empty_user_messages",
			Disposition: DispositionOmitted,
			Count:       b.lossEmptyUser,
			Detail: "a user record with neither dialogue text nor tool evidence carries nothing the " +
				"target can show, so no entry is written for it",
		},
		{
			Category:    "empty_assistant_messages",
			Disposition: DispositionOmitted,
			Count:       b.lossEmptyAssistant,
			Detail: "an assistant record with neither dialogue, a reasoning trace nor tool evidence " +
				"carries nothing the target can show, so no entry is written for it (the inherited " +
				"reader produces that shape for a usage-only row)",
		},
		{
			Category:    "non_dialogue_content",
			Disposition: DispositionOmitted,
			Count:       b.lossNonDialogue,
			Detail: "the source itself classified these records as carrying no dialogue, and their " +
				"content is a rendering this writer must not put in the user's mouth",
		},
	}, dialogueLossRows(b.lossUnresolvedDialogue, b.lossUnprojectedDialogue,
		piFamilyUnestablishedOutcome)...)
	return append(append(losses, []Loss{
		{
			Category:    "whitespace_only_dialogue",
			Disposition: DispositionOmitted,
			Count:       b.lossWhitespace,
			Detail: "the source recorded dialogue text that holds nothing but whitespace; the inherited " +
				"Pi reader drops a record left with no text and no tool evidence, so a written entry " +
				"would be in the file but absent from every read of it",
		},
		{
			Category:    "unpaired_tool_results",
			Disposition: DispositionOmitted,
			Count:       b.lossUnpaired,
			Detail: "a tool result whose call this conversion did not carry has no pair in the target, " +
				"and fabricating the call would state a tool invocation the source never recorded",
		},
		{
			Category:    "empty_tool_results",
			Disposition: DispositionOmitted,
			Count:       b.lossEmptyResults,
			Detail: "Pi's tool result carries content blocks; a result this read holds no text for is not " +
				"written, because an empty block would read as an empty tool output",
		},
		{
			Category:    "whitespace_only_tool_results",
			Disposition: DispositionOmitted,
			Count:       b.lossWhitespaceRes,
			Detail: "the source recorded output text that holds nothing but whitespace; the inherited " +
				"reader's block parser reads that as no text, so a written block would be in the file " +
				"but absent from every read of it",
		},
		{
			Category:    "unrepresentable_result_blocks",
			Disposition: DispositionOmitted,
			Count:       b.lossResultBlocks,
			Detail: "the reader's text channel carries a block's own text and nothing else: a block the " +
				"source recorded with other content (an image payload, a block type this build does not " +
				"read) is not written. The count is of blocks, not of results",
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
			Category:    "unrecorded_token_usage",
			Disposition: DispositionCarriedWithCaveat,
			Count:       b.lossUnrecordedUsage,
			Detail: "Pi's own loader reads a usage object on every assistant message it loads and " +
				"stops with `undefined is not an object (evaluating 'message.usage.input')` on one " +
				"without it (measured), so each converted assistant entry carries a usage object whose " +
				"counts are zero. A zero count is not a claim that the words cost nothing: the source's " +
				"provider billed the source's session, whose totals are recorded there and nowhere in " +
				"this document, and this build declines to attribute them, or a computed guess, to a " +
				"session that did not spend them. What it costs is stated with the count: the target " +
				"builds its own estimate of the inherited context from these numbers, so a long carried " +
				"history reads to Pi as a cheaper context than it is until the first resumed turn " +
				"reports its own usage",
		},
		{
			Category:    "tool_result_statuses",
			Disposition: DispositionCarriedWithCaveat,
			Count:       b.lossStatuses,
			Detail: "Pi's tool result carries a boolean error flag; a result whose recorded status says " +
				"the call failed is written with it, and any other status is not written at all -- the " +
				"output text travels as recorded. Only results that were written are counted",
		},
		{
			Category:    "empty_tool_inputs",
			Disposition: DispositionCarriedWithCaveat,
			Count:       b.lossEmptyInputs,
			Detail: "the source recorded no argument object for these calls (or recorded one that is not " +
				"a JSON object); Pi's toolCall block carries an arguments object, so an empty object was " +
				"written",
		},
		{
			Category:    "generated_call_ids",
			Disposition: DispositionCarriedWithCaveat,
			Count:       b.lossGeneratedIDs,
			Detail: "the source recorded no tool-use id for these calls or results; Pi pairs a call and " +
				"its result by id, so one was generated from the message's own position",
		},
		{
			Category:    "coalesced_tool_call_projections",
			Disposition: DispositionCarriedWithCaveat,
			Count:       b.lossCoalesced,
			Detail: "the source read recorded these calls once for every file they touched (the inherited " +
				"Codex reader projects one apply_patch into one call per file, every projection sharing " +
				"the call's id and input); Pi's block carries one id and one input, so the call is " +
				"written once and what has no field is the per-file attribution of a second projection",
		},
		{
			Category:    "subagent_session_links",
			Disposition: DispositionOmitted,
			Count:       b.lossSubagentLinks,
			Detail: "the source recorded which session these calls spawned; Pi's toolCall block has no " +
				"field for a child session, and the child session is neither read nor converted -- a " +
				"conversion's unit is the selected session",
		},
		{
			Category:    "tool_result_sources",
			Disposition: DispositionOmitted,
			Count:       b.lossResultSources,
			Detail: "the read names which native record carried each result's text (a result block " +
				"inside a message, a `function_call_output`, a wait call's own output event, a " +
				"subagent notification: internal/parser's readers answer this per shape). The " +
				"target's toolResult entry carries the text and no such label -- its own read " +
				"answers the analogous question for its own shapes -- so the source's label is " +
				"omitted, counted per result this conversion wrote that recorded one",
		},
		{
			Category:    "result_completion_fallbacks",
			Disposition: DispositionCarriedWithCaveat,
			Count:       b.lossResultFallbacks,
			Detail: "a toolResult message entry carries the result's text, and its own timestamp is " +
				"stamped with the instant of the record the result travelled on. Where the read " +
				"holds no instant of the result's own record -- a provider-recorded event with no " +
				"timestamp, or the archive's derived summary, which is stored on the call's own row " +
				"and has no record of its own -- that containing record's instant is written, an " +
				"instant the read answered for that record rather than one this build invented; " +
				"only results this conversion wrote are counted here",
		},
		{
			Category:    "result_record_instants",
			Disposition: DispositionOmitted,
			Count:       b.lossResultInstants,
			Detail: "the source recorded the instant the result itself was recorded on (a result " +
				"event's own envelope instant, which may be later than the record that carried its " +
				"call, and which the archive read answers from the stored event's own column). A " +
				"toolResult entry carries its own timestamp and this conversion stamps it with the " +
				"containing record's instant, not with the result's own: the result's own recorded " +
				"instant is not what the file holds. Counted per result this conversion wrote and " +
				"only where the read answered one",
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
			Count:       len(b.toolNameOrder),
			Detail:      toolDetail,
		},
		{
			Category:    "message_model_attribution",
			Disposition: DispositionCarriedWithCaveat,
			Count:       b.modelAttributionCount(),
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
			Detail: "the source recorded a compaction boundary whose summary holds no text. The " +
				"compaction entry is still written, because that entry is what makes the target rebuild " +
				"its model-visible history at the boundary; its summary holds the empty text rather than " +
				"an invented summary",
		},
		{
			Category:    "malformed_source_lines",
			Disposition: DispositionOmitted,
			Count:       b.sourceFidelity.MalformedLines,
			Detail:      malformedLinesLossDetail(b.sourceFidelity),
		},
		{
			Category:    "summary_transcript",
			Disposition: DispositionCarriedWithCaveat,
			Count:       flagCount(b.sourceFidelity.TranscriptFidelity == parser.TranscriptFidelitySummary),
			Detail:      summaryTranscriptLossDetail(b.sourceFidelity),
		},
		{
			Category:    "source_needs_retry",
			Disposition: DispositionCarriedWithCaveat,
			Count:       flagCount(b.sourceFidelity.NeedsRetry),
			Detail:      needsRetryLossDetail(b.sourceFidelity),
		},
	}...), append(b.familyLosses(), b.selectionLosses()...)...)
}

func (b *piSessionBuilder) selectionLosses() []Loss {
	if !b.selected {
		return nil
	}
	harness := "Pi's"
	if b.shape.Name == piFamilyOMP {
		harness = "OMP's"
	}
	losses := []Loss{
		{
			Category:    "compaction_record_tool_evidence",
			Disposition: DispositionOmitted,
			Count:       b.lossCompactionCalls + b.lossCompactionResults,
			Detail: "the source recorded this tool evidence on a compaction boundary record. " +
				harness + " compaction entry carries the boundary's summary and has no field for a call or a " +
				"result, and writing the evidence as an entry after the boundary would present it as " +
				"work the session did after compaction -- a turn the source never recorded. A selected " +
				"conversion therefore counts the boundary's calls and the results its closure held on " +
				"the boundary here, and the record's disposition row names this category, so the " +
				"evidence is accounted for rather than vanishing: an unflagged conversion of the same " +
				"record leaves the same evidence out without this count",
		},
	}
	if b.lossInactiveBranch > 0 {
		losses = append(losses, Loss{
			Category:    "inactive_branch_records",
			Disposition: DispositionOmitted,
			Count:       b.lossInactiveBranch,
			Detail: "the read established these records off the source's own selected line: they stand " +
				"on a branch the source's conversation left, so the summary omitted them rather than " +
				"summarizing or carrying an abandoned branch",
		})
	}
	return losses
}

func (b *piSessionBuilder) modelAttributionCount() int {
	return b.lossModels + b.lossModelFallbacks
}

func (b *piSessionBuilder) familyLosses() []Loss {
	if b.shape.Name != piFamilyOMP {
		return nil
	}
	return []Loss{
		{
			Category:    "target_model_binding",
			Disposition: DispositionCarriedWithCaveat,
			Count:       b.lossSessionBinding,
			Detail:      b.shape.sessionBindingDetail,
		},
		{
			Category:    "title_slot_written",
			Disposition: DispositionCarriedWithCaveat,
			Count:       b.lossTitleSlot,
			Detail: "the target's own session format opens with a fixed-width title slot the harness " +
				"rewrites in place when it titles a session. It is written with an empty title -- OMP's " +
				"own initial state, and a title is the harness's own to generate -- and it is the one " +
				"line of the file that is not an entry of the conversation's tree. Pi's files have no " +
				"such line, which is why it is named here rather than assumed",
		},
	}
}

func piFormatLimits(shape piFamilyShape) []FormatLimit {
	limits := []FormatLimit{
		{
			Category: "session_metadata_record",
			Detail: shape.sessionPhrase() + " header carries the session's identity, its " +
				"start time and its working " +
				"directory and nothing else, so a source's own session-level fields (a Codex " +
				"session_meta's originator, cli version and source kind; a Claude transcript's version " +
				"field) have no field to travel in. The conversation's own messages are unaffected",
		},
	}
	// Pi binds no provider; OMP binds one (reported as `session_model_binding` in ompFormatLimits).
	if shape.Name != piFamilyOMP {
		limits = append(limits, FormatLimit{
			Category: "model_provider_binding",
			Detail: "a Pi session binds no model provider to itself: a resumed turn uses whatever model " +
				"and provider the caller's Pi configuration selects, whatever the records name. A " +
				"converted session records no provider (the source read answers none -- see " +
				"message_model_attribution) and therefore cannot be refused for recording the wrong one",
		})
	}
	return append(limits,
		FormatLimit{
			Category: "turn_boundaries",
			Detail: "Codex records a turn_context record at each turn boundary; " + shape.sessionPhrase() +
				" has no turn " +
				"record, so a converted session records no turn boundaries in the target's vocabulary " +
				"(the target groups its own turns when it resumes)",
		},
		FormatLimit{
			Category: "attachments_and_images",
			Detail: "the source read carries no attachment or image bytes, so this conversion has none " +
				"to write and reports no count for them: a per-run \"0 omitted\" would be a claim the " +
				"read cannot support",
		},
		FormatLimit{
			Category: "tool_vocabulary",
			Detail: "tool names travel verbatim as recorded evidence; the target's own tool set is " +
				"unaffected by them, and a resumed turn reads them as history rather than replaying them",
		},
	)
}

func (s piFamilyShape) sessionPhrase() string {
	if s.Name == piFamilyOMP {
		return "an Oh My Pi session"
	}
	return "a Pi session"
}
