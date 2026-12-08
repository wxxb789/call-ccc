package ccc

import (
	"fmt"
	"strings"

	"go.kenn.io/agentsview/internal/parser"
)

func openCodeFormatLimits() []FormatLimit {
	return []FormatLimit{
		{
			Category: "session_container",
			Detail: "the harness keeps its sessions inside one SQLite database, not one file per session: " +
				"an installed session is a row in `<data directory>/opencode.db`, and the conversion " +
				"reports that store and the session's own id inside it. The document this conversion " +
				"writes is the harness's own import document, not a file the harness reads by path",
		},
		{
			Category: "session_title_and_outcome",
			Detail: "a session's title, the finish reason of a turn and the idle/outcome marker the " +
				"harness records when a session stops are the harness's own to make: the source read " +
				"holds none of them in the conversation document, and the importer accepts their absence",
		},
		{
			Category: "provider_and_model",
			Detail: "the endpoint label every assistant record states is the target home's own configured " +
				"provider (asked of the harness), not the source's, which the read does not hold; the " +
				"session's own model binding is the target home's answer too, so the source's provider " +
				"is never recorded as the target's",
		},
		{
			Category: "reasoning_native_payload",
			Detail: "a persisted reasoning trace travels as the `reasoning` part's own text; the part's " +
				"`native` member is the harness's record of what the provider actually returned and is " +
				"not written, because the source read holds no such payload",
		},
		{
			Category: "attachments_and_images",
			Detail: "the source read carries no attachment or image bytes, so this conversion has none to " +
				"write and reports no count for them: a per-run \"0 omitted\" would be a claim the read " +
				"cannot support. A tool result's own content field is the exception: it is read as the " +
				"provider recorded it, and a block the target's text channel has no field for is " +
				"reported by count (unrepresentable_result_blocks)",
		},
		{
			Category: "tool_vocabulary",
			Detail: "tool names travel verbatim as recorded evidence; the target's own tool set is " +
				"unaffected by them, and a resumed turn reads them as history rather than replaying them",
		},
		{
			Category: "usage",
			Detail: "the harness requires a usage block on the document's session info and this build " +
				"writes zeros in it: the conversation document carries no usage, and a count this build " +
				"computed would be attributed to a session that did not spend it (see the usage_zeroed " +
				"caveat for the same fact per run)",
		},
	}
}

const openCodeUnestablishedOutcome = "no text part is written for it, this count is not a claim that " +
	"the record wrote none, and the record's own reasoning still travels as the assistant message's " +
	"reasoning part where the record's role is the assistant's -- the role the harness holds that part " +
	"on alone -- while a trace on a record of another role has no shape here and is counted as omitted " +
	"(non_assistant_reasoning)"

func (c *openCodeConverter) losses() []Loss {
	toolDetail := toolVocabularyDetail(c.toolNameOrder, c.opts.MaxToolNames, "argument objects")
	preBoundaryDetail := "no compaction boundary was carried"
	if c.sawBoundary {
		preBoundaryDetail = preBoundaryHistoryDetail()
	}
	bindingDetail := openCodeBindingDetail(c.opts.ProviderDetail)
	modelDetail := "the source recorded no model on any message"
	if c.lossMessageModels > 0 {
		modelDetail = openCodeModelDetail(c.lossModelFromTarget, c.lossModelUnnamed,
			strings.TrimSpace(c.opts.Provider) != "")
	}
	modelIDDetail := openCodeModelIDDetail(c.lossModelFromTarget, c.lossModelUnnamed)
	unreadableLinesDetail := malformedLinesLossDetail(c.conv.Fidelity)
	summaryTranscriptDetail := summaryTranscriptLossDetail(c.conv.Fidelity)
	needsRetryDetail := needsRetryLossDetail(c.conv.Fidelity)
	losses := []Loss{
		{
			Category:    "reasoning_text",
			Disposition: DispositionCarriedWithCaveat,
			Count:       c.lossReasoning,
			Detail: "OpenCode persists a reasoning trace as a `reasoning` part of the assistant message " +
				"that produced it, and that part is the shape the source's own trace is written into: " +
				"the trace travels as the source recorded it, with no provider-native payload forged " +
				"for it. A trace recorded on a record of another role has no such part; that " +
				"omission is counted separately (non_assistant_reasoning). A resumed turn reads the " +
				"trace it reads as history rather than replaying it",
		},
		{
			Category:    "non_assistant_reasoning",
			Disposition: DispositionOmitted,
			Count:       c.lossNonAssistantReasoning,
			Detail: "the harness writes a reasoning trace as a `reasoning` part of the assistant " +
				"message that produced it and of no other role, so a trace recorded on a record whose " +
				"role is not the assistant's -- a user prompt carrying one, or a record of a role " +
				"this format has no message for -- has no shape here and is omitted. The record's " +
				"own text is governed by its own category; this count names the trace alone",
		},
		{
			Category:    "sidechain_messages",
			Disposition: DispositionOmitted,
			Count:       c.lossSidechain,
			Detail: "a sidechain message is a subagent's turn recorded in the same transcript; the agent " +
				"member an assistant message carries names an agent of the target home, so carrying a " +
				"subagent's turn as an ordinary message would state that the conversation's own agent " +
				"said it. A conversion's unit is the selected session",
		},
		{
			Category:    "system_records",
			Disposition: DispositionOmitted,
			Count:       c.lossSystemRecords,
			Detail: "a record the provider flagged as system-injected carries its own bookkeeping text, " +
				"not the conversation; only the record's own text is omitted, and a tool call or result " +
				"recorded on the same record is still written (in a message of this conversion's own " +
				"making, counted as synthesized_tool_call_messages)",
		},
		{
			Category:    "tool_role_messages",
			Disposition: DispositionOmitted,
			Count:       c.lossToolRoles,
			Detail: "a message the source recorded with the tool role is the tool's own output, and a " +
				"tool part is where a tool's words belong: the text is carried there, paired with the " +
				"call it answers, and never as a user or assistant message, which would state that the " +
				"conversation's own user or agent said the tool's words",
		},
		{
			Category:    "synthesized_tool_call_messages",
			Disposition: DispositionCarriedWithCaveat,
			Count:       c.lossSyntheticCalls,
			Detail: "these messages are this conversion's: a tool part can only live inside an assistant " +
				"message, and the source recorded these calls and results on a record this conversion " +
				"writes no message of its own for (a system record, a role the format has no message " +
				"for, or a user record whose dialogue the format cannot hold). The message carries the " +
				"recorded calls and their results and no dialogue",
		},
		{
			Category:    "unclassified_role_messages",
			Disposition: DispositionOmitted,
			Count:       c.lossUnclassified,
			Detail: "a record whose role this build does not classify has no message in the target to go " +
				"to; writing it as a user or assistant message would state a role the source never recorded",
		},
		{
			Category:    "empty_user_messages",
			Disposition: DispositionOmitted,
			Count:       c.lossEmptyUser,
			Detail: "a user record with neither dialogue text nor tool evidence carries nothing the " +
				"target can show, so no message is written for it",
		},
		{
			Category:    "empty_assistant_messages",
			Disposition: DispositionOmitted,
			Count:       c.lossEmptyAssistant,
			Detail: "an assistant record with neither dialogue, a reasoning trace nor tool evidence " +
				"carries nothing the target can show, so no message is written for it (the inherited " +
				"reader produces that shape for a usage-only row)",
		},
		{
			Category:    "non_dialogue_content",
			Disposition: DispositionOmitted,
			Count:       c.lossNonDialogue,
			Detail: "the source itself classified these records as carrying no dialogue, and their " +
				"content is not dialogue it rendered either (a tool result the provider recorded with a " +
				"user role): the target has no message that would not state the user said those words, " +
				"so the text is not written",
		},
	}
	losses = append(losses, dialogueLossRows(c.lossUnresolvedDialogue, c.lossUnprojectedDialogue,
		openCodeUnestablishedOutcome)...)
	return append(append(losses, []Loss{
		{
			Category:    "whitespace_only_dialogue",
			Disposition: DispositionOmitted,
			Count:       c.lossWhitespace,
			Detail: "the source recorded dialogue text that holds nothing but whitespace; a written text " +
				"part would be evidence the source never recorded as spoken, and the inherited reader " +
				"reads a message left with no text and no tool evidence as no message at all. The text " +
				"is not written, and any tool evidence the same record carries still is",
		},
		{
			Category:    "unpaired_tool_calls",
			Disposition: DispositionOmitted,
			Count:       c.lossUnpairedCalls,
			Detail: "the source recorded these calls with no outcome: either no result at all, or only " +
				"progress events whose text says the call is still working (the events themselves are " +
				"counted as nonterminal_tool_events). The harness's importer accepts only a completed or " +
				"failed tool state (measured: `pending` and `running` are refused), so a call that has not " +
				"finished has no shape here and is left out. Writing it with an invented error or an empty " +
				"output would fabricate an outcome",
		},
		{
			Category:    "unpaired_tool_results",
			Disposition: DispositionOmitted,
			Count:       c.lossUnpairedResults,
			Detail: "a tool result whose call this conversion did not carry has no pair in the target, " +
				"and fabricating the call would state a tool invocation the source never recorded",
		},
		{
			Category:    "repeated_tool_results",
			Disposition: DispositionOmitted,
			Count:       c.lossRepeatedResults,
			Detail: "the source recorded more than one outcome for one call; the harness's tool part holds " +
				"one state per call, so the first recorded outcome is the one carried and the extra " +
				"outcomes are named here rather than merged into a state the source never recorded",
		},
		{
			Category:    "nonterminal_tool_events",
			Disposition: DispositionOmitted,
			Count:       c.lossNonterminal,
			Detail: "the read records a call's progress as events of its own beside the call's outcome " +
				"(the shape the inherited termination rule reads: a Codex subagent's `running` " +
				"notification streams in while its call is still executing, and the RooCode/Kilo chunk " +
				"readers record streamed chunks the same way). The harness's tool states are `completed` " +
				"and `error`, so a progress event's text is not written: doing so would state an outcome " +
				"the source had not recorded when it wrote those words. The terminal result the same call " +
				"recorded is what the part carries, and a call whose read holds only progress has no " +
				"outcome here (counted as unpaired_tool_calls)",
		},
		{
			Category:    "empty_tool_results",
			Disposition: DispositionOmitted,
			Count:       c.lossEmptyResults,
			Detail: "the importer refuses a completed tool state whose content holds no text (measured), " +
				"and this read holds no text for these results: the call is left out and counted rather " +
				"than written with an invented output. A content field can hold no text at all, or hold " +
				"only blocks this target has no field for (counted above as unrepresentable_result_blocks)",
		},
		{
			Category:    "whitespace_only_tool_results",
			Disposition: DispositionOmitted,
			Count:       c.lossWhitespaceRes,
			Detail: "the source recorded output text that holds nothing but whitespace; the importer " +
				"refuses a completed tool state whose content holds no text after its own validation, so " +
				"the output is not written and is named here rather than reported as a result that " +
				"recorded no text",
		},
		{
			Category:    "unrepresentable_result_blocks",
			Disposition: DispositionOmitted,
			Count:       c.lossResultBlocks,
			Detail: "a tool part's content carries a block's own text and nothing else: a block the source " +
				"recorded with other content (an image payload, a block type this build does not read) is " +
				"not written. The count is of blocks, not of results, and a block whose text was carried " +
				"is not counted",
		},
		{
			Category:    "tool_result_sources",
			Disposition: DispositionOmitted,
			Count:       c.lossResultSources,
			Detail: "the read names which native record carried each result's text (a result block " +
				"inside a message, a `function_call_output`, a wait call's own output event, a " +
				"subagent notification: internal/parser's readers answer this per shape). The " +
				"harness's tool state carries the text and no such label -- its own read answers " +
				"the analogous question for its own shapes -- so the source's label is omitted, " +
				"counted per result whose part this conversion wrote and that recorded one",
		},
		{
			Category:    "unresolved_tool_outputs",
			Disposition: DispositionCarriedWithCaveat,
			Count:       c.lossUnresolved,
			Detail: "the source's own parse said these results are the placeholder naming a side file it " +
				"could not read, not the tool's output; that text is what was carried, and only results " +
				"that were written are counted here",
		},
		{
			Category:    "tool_result_statuses",
			Disposition: DispositionOmitted,
			Count:       c.lossStatuses,
			Detail: "the harness's own tool states are `completed` and `error`; a result whose recorded " +
				"status says the call failed is written as an `error` state whose message is the recorded " +
				"output text. A result whose recorded status word is a third meaning -- the `cancelled` " +
				"outcome the inherited Vibe and Amp readers preserve, a provider's own word -- has no " +
				"truthful state here: writing it under `completed` would state a success the source did " +
				"not record, and the word is not a failure either, so no part is written for that call " +
				"and the result is counted here rather than carried under an outcome it does not name",
		},
		{
			Category:    "empty_tool_inputs",
			Disposition: DispositionCarriedWithCaveat,
			Count:       c.lossEmptyInputs,
			Detail: "the source recorded no argument object for these calls (or recorded one that is not " +
				"a JSON object); the harness's tool state carries an `input` member that must exist, so " +
				"an empty object was written",
		},
		{
			Category:    "generated_call_ids",
			Disposition: DispositionCarriedWithCaveat,
			Count:       c.lossGeneratedIDs,
			Detail: "the source recorded no tool-use id for these calls or results; the target pairs a " +
				"tool part with the call its state belongs to, so one was generated from the message's " +
				"own position",
		},
		{
			Category:    "coalesced_tool_call_projections",
			Disposition: DispositionCarriedWithCaveat,
			Count:       c.lossCoalesced,
			Detail: "the source read recorded these calls once for every file they touched (the " +
				"inherited Codex reader projects one apply_patch into one call per file, every " +
				"projection sharing the call's id and its input); OpenCode's tool part carries one id " +
				"and one input, so the call is written once and what has no field is the per-file " +
				"attribution of a second projection",
		},
		{
			Category:    "subagent_session_links",
			Disposition: DispositionOmitted,
			Count:       c.lossSubagentLinks,
			Detail: "the source recorded which session these carried calls spawned (the inherited " +
				"Codex parser sets a spawn_agent call's child session id, and the archive read carries " +
				"the same column). The harness's tool part carries an id, a name, an input and a state, " +
				"so there is no field for a child session: the call itself is written, and what is " +
				"omitted is the attribution of the session it spawned. The child session is neither " +
				"read nor converted -- a conversion's unit is the selected session -- and the count is " +
				"of the calls this conversion wrote: a call no part was written for is not counted as " +
				"a carried link",
		},
		{
			Category:    "result_completion_fallbacks",
			Disposition: DispositionCarriedWithCaveat,
			Count:       c.lossResultCompletionFallbacks,
			Detail: "a tool part's `completed` member is the instant of the record the carried result " +
				"was recorded on, which a source read answers for a result event of its own " +
				"(`timestamp` on the interchange document's result) and an archive read answers from " +
				"the stored event's own column. Where the read holds no instant of the result's own " +
				"record -- a provider-recorded event with no timestamp, or the archive's derived " +
				"summary, which is stored on the call's own row -- the instant of the record that " +
				"carried the result is written (for a folded event, the call's own record), so the " +
				"part states the call's instant twice rather than one this build invented; only parts " +
				"that were written are counted here, and a fallback instant that itself precedes the " +
				"call's own record is raised to it and counted beside this row " +
				"(result_completion_adjustments)",
		},
		{
			Category:    "result_completion_adjustments",
			Disposition: DispositionCarriedWithCaveat,
			Count:       c.lossResultCompletionAdjustments,
			Detail: "the document's message order is the read's own, and a tool part may not end " +
				"before it starts: where the instant the read answered for the carried result " +
				"precedes the part's own `created` -- an out-of-order source, whose result record " +
				"stands before the record that carried the call -- `completed` is raised to the " +
				"part's `created`, the call's own recorded start, and the read's answer is not what " +
				"the document holds. The instant written is a recorded one (the call's start), never " +
				"one this build invented, and this row counts each written part that took the " +
				"raise; a result whose record holds no instant at all is the other read, counted " +
				"as result_completion_fallbacks",
		},
		{
			Category:    "substituted_record_instants",
			Disposition: DispositionCarriedWithCaveat,
			Count:       c.lossSubstitutedRecordInstants,
			Detail: "the read recorded an instant for each of these messages, and the document does " +
				"not hold it: the document's message order is the read's own, and a message whose " +
				"recorded instant precedes the previous written message's instant is written at that " +
				"instant instead -- an instant the read recorded for a message, never one this build " +
				"invented. A tool part's `created` member is the message's own written instant, so " +
				"the parts inside such a message start at the substituted instant, and a call→result " +
				"span the source recorded is shortened by the substitution wherever the call's own " +
				"record was one of these. The count is per written message -- the substitution is the " +
				"message's own, and a message released (one that turned out to carry nothing) " +
				"releases it -- and the record's own instant is in the source session alone",
		},
		{
			Category:    "tool_name_vocabulary",
			Disposition: DispositionCarriedWithCaveat,
			Count:       len(c.toolNameOrder),
			Detail:      toolDetail,
		},
		{
			Category:    "message_model_attribution",
			Disposition: DispositionCarriedWithCaveat,
			Count:       c.lossMessageModels,
			Detail:      modelDetail,
		},
		{
			Category:    "target_model_binding",
			Disposition: DispositionCarriedWithCaveat,
			Count:       flagCount(c.sessionModel() != nil),
			Detail:      bindingDetail,
		},
		{
			Category:    "target_agent",
			Disposition: DispositionCarriedWithCaveat,
			Count:       c.lossGeneratedAgent,
			Detail: "the harness's assistant records name the agent that produced them, and the source " +
				"read holds no agent; every converted assistant message names the target home's own " +
				"primary agent, asked of the harness (" + openCodeDefaultAgent + " is its built-in " +
				"default, written when it could not be asked). Naming the source's agent would name an " +
				"agent the target home need not define",
		},
		{
			Category:    "usage_zeroed",
			Disposition: DispositionCarriedWithCaveat,
			Count:       flagCount(len(c.document.Messages) > 0),
			Detail: "the harness requires a usage block on the document's session info, and the " +
				"conversation document carries no usage, so the block's counts are zero. A zero count is " +
				"not a claim that the words cost nothing: the source's provider billed the source's " +
				"session, whose totals are recorded there and nowhere in this document, and this build " +
				"declines to attribute them, or a computed guess, to a session that did not spend them",
		},
		{
			Category:    "target_model_id_attribution",
			Disposition: DispositionCarriedWithCaveat,
			Count:       c.lossModelFromTarget + c.lossModelUnnamed,
			Detail:      modelIDDetail,
		},
		{
			Category:    "compaction_reason",
			Disposition: DispositionCarriedWithCaveat,
			Count:       c.lossCompactionReason,
			Detail: "a compaction message's `reason` member is one of the harness's own words and the " +
				"source read answers none: `" + openCodeCompactionReason + "` is written, which describes " +
				"the harness's own vocabulary rather than a reason the source recorded. The boundary " +
				"itself and its summary are the source's own evidence",
		},
		{
			Category:    "empty_compaction_summary",
			Disposition: DispositionCarriedWithCaveat,
			Count:       c.lossEmptySummaries,
			Detail: "the source recorded a compaction boundary whose summary holds no text; the harness's " +
				"compaction message carries the summary it was given, and an empty one still marks the " +
				"boundary, so it is written empty rather than invented",
		},
		{
			Category:    "assistant_completion_instant",
			Disposition: DispositionCarriedWithCaveat,
			Count:       c.lossCompletion,
			Detail: "the harness's importer requires every assistant message's own `time.completed`, and " +
				"a message whose `time` carries `created` alone is accepted and then dropped without an " +
				"error (measured on 2.2.5: no row, no `session export` entry -- the structural read-back " +
				"is what shows it). The source's read answers one instant per record rather than a span, " +
				"so the record's own instant is written as its completion: the message reads as a " +
				"zero-length turn instead of a duration nobody recorded",
		},
		{
			Category:    "inactive_branch_records",
			Disposition: DispositionOmitted,
			Count:       c.lossInactiveBranch,
			Detail: "the source's own relations record these turns as a branch the conversation left: no " +
				"later record descends from them, so the source's own loader does not build context from " +
				"them. This target's message list has no parent relation to hang a message off, and a " +
				"message written into it becomes part of the conversation a resumed turn reads, so the " +
				"branch cannot travel here as recorded history without being revived as an active turn; " +
				"it is omitted instead. The branch is still in the source session, and its own " +
				"conversation can be converted on demand like any other history",
		},
		{
			Category:    "unresolved_source_parents",
			Disposition: DispositionCarriedWithCaveat,
			Count:       c.lossUnresolvedParent,
			Detail:      unresolvedSourceParentsDetail(),
		},
		{
			Category:    "pre_compaction_history",
			Disposition: DispositionCarriedWithCaveat,
			Count:       c.lossPreBoundary,
			Detail:      preBoundaryDetail,
		},
		{
			Category:    "malformed_source_lines",
			Disposition: DispositionOmitted,
			Count:       c.conv.Fidelity.MalformedLines,
			Detail:      unreadableLinesDetail,
		},
		{
			Category:    "summary_transcript",
			Disposition: DispositionCarriedWithCaveat,
			Count:       flagCount(c.conv.Fidelity.TranscriptFidelity == parser.TranscriptFidelitySummary),
			Detail:      summaryTranscriptDetail,
		},
		{
			Category:    "source_not_current",
			Disposition: DispositionCarriedWithCaveat,
			Count:       flagCount(c.conv.Fidelity.NeedsRetry),
			Detail:      needsRetryDetail,
		},
	}...), c.selectionLosses()...)
}

func (c *openCodeConverter) selectionLosses() []Loss {
	if !c.selected {
		return nil
	}
	return []Loss{
		{
			Category:    "compaction_record_tool_evidence",
			Disposition: DispositionOmitted,
			Count:       c.lossCompactionCalls + c.lossCompactionResults,
			Detail: "the source recorded this tool evidence on a compaction boundary record. OpenCode's " +
				"compaction message carries the boundary's summary and has no field for a call or a " +
				"result, and writing the evidence as a message after the boundary would present it as " +
				"work the session did after compaction -- a turn the source never recorded. A selected " +
				"conversion therefore counts the boundary's calls and the results its closure held on " +
				"the boundary here, and the record's disposition row names this category, so the " +
				"evidence is accounted for rather than vanishing: an unflagged conversion of the same " +
				"record leaves the same evidence out without this count",
		},
	}
}

func openCodeBindingDetail(detail string) string {
	sentence := "the session's own model binding is the target home's own answer, asked of the harness " +
		"(`opencode debug agents`); a session without a binding resumes under whatever model that home's " +
		"configuration selects"
	if strings.TrimSpace(detail) == "" {
		return sentence
	}
	return sentence + ". The harness's own answer: " + detail
}

func openCodeModelDetail(fromTarget, unnamed int, asked bool) string {
	label := "the target home's own configured provider"
	if !asked {
		label = "the empty string, because the harness was not asked"
	}
	id := "the source's own model id where the read answered one, and the target home's own configured " +
		"id where the read answered none"
	switch {
	case fromTarget > 0 && unnamed > 0:
		id = fmt.Sprintf("the source's own model id where the read answered one, the target home's own "+
			"configured id on %d record(s) the read answered none for, and the empty id on %d record(s) "+
			"neither the read nor the harness answered a model for", fromTarget, unnamed)
	case unnamed > 0:
		id = "the source's own model id where the read answered one, and the empty id where neither the " +
			"read nor the harness answered a model; no model this run cannot name is written"
	}
	return "the harness's model reference carries both a model id and a provider, and the read answers " +
		"the source's model but no endpoint. A converted assistant message's endpoint label is " + label +
		", and its model id is " + id + ": the member records who said the words and which endpoint this " +
		"build could name, not which endpoint served the source's turn. The member itself is required and " +
		"its values need not be: measured on 2.2.5, the importer keeps an empty id as written and refuses " +
		"a document whose assistant message carries no model at all"
}

func openCodeModelIDDetail(fromTarget, unnamed int) string {
	written := "the target home's own configured model id was written"
	switch {
	case fromTarget > 0 && unnamed > 0:
		written = fmt.Sprintf("the target home's own configured model id was written on %d of them, and "+
			"the id is left empty on %d, which is what the member records where no model was answered at all",
			fromTarget, unnamed)
	case unnamed > 0:
		written = "no model was answered for them, so the id is left empty rather than filled with a " +
			"value this run cannot support"
	}
	return "the source read answered no model for these assistant records, and the harness's model " +
		"reference must be present on every one: " + written + ". The session's own binding (above) is " +
		"what a resumed turn runs under, so this member is the record's provenance rather than the model " +
		"that produced the words"
}
