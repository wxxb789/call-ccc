package ccc

import (
	"go.kenn.io/agentsview/internal/parser"
)

func copilotFormatLimits() []FormatLimit {
	return []FormatLimit{
		{
			Category: "resume_interface",
			Detail: "GitHub Copilot CLI 1.0.125 resumes a session with `--resume <session-id>` (and a " +
				"non-interactive turn with `--resume <session-id> -p <prompt>`); its native loader is the " +
				"ACP interface's `session/load` request (`copilot --acp`), which replays the session's own " +
				"events and is what the load verification drives. Copilot CLI is a different product from " +
				"VS Code Copilot and Visual Studio Copilot: nothing here writes either editor's storage",
		},
		{
			Category: "session_store",
			Detail: "a session's searchable index (`session-store.db`) and its per-session SQLite `session.db` " +
				"are the harness's own derived stores. This writer creates neither: the session is the " +
				"`session-state/<id>` directory's `events.jsonl` and `workspace.yaml`, which the harness's " +
				"own list and load interfaces read (measured: a hand-written directory with no store is " +
				"listed by `copilot sessions list --json` and loaded by `session/load`)",
		},
		{
			Category: "session_lifecycle_records",
			Detail: "the writer emits no `session.shutdown`, usage, model-change or hook record: those are " +
				"facts of a runtime that ran the session, and the converted history did not run. The event " +
				"log holds the conversation's own records only; the harness's next turn appends its own " +
				"lifecycle records",
		},
		{
			Category: "message_model_attribution",
			Detail: "an assistant record carries the model the read recorded for that message as " +
				"attribution, and no provider id: the resumed turn's provider and model come from the " +
				"target home's own configuration, and the source's provider never travels (counted under " +
				"model_attribution_absent where a record recorded none)",
		},
		{
			Category: "tool_result_statuses",
			Detail: "a completion record requires a boolean `success`. A result whose read recorded no " +
				"outcome word is written as a completed execution (the source recorded no error); a " +
				"recorded success word is written as success, and a recorded error word as failure. A word " +
				"with no success or error meaning (a progress word such as `started`) is not representable, " +
				"so its call is omitted and counted rather than completed under an invented outcome",
		},
		{
			Category: "attachments_and_images",
			Detail: "the inherited readers behind the supported sources keep a message's text, not its " +
				"attachments, so a conversion cannot say whether a message carried one and claims no count " +
				"either way",
		},
		{
			Category: "compaction",
			Detail: "the Copilot CLI event log has no compaction record this writer can publish. A source " +
				"compaction boundary is omitted with the records it superseded (counted under " +
				"pre_compaction_history and compaction_boundaries), so deliberately inactive history is " +
				"not revived as active turns",
		},
		{
			Category: "replay",
			Detail: "carried tool calls and results are history: the harness does not replay them, and a " +
				"resumed turn is free to run its own tools",
		},
	}
}

func (b *copilotSessionBuilder) losses() []Loss {
	toolDetail := toolVocabularyDetail(b.toolNameOrder, b.opts.MaxToolNames, "argument JSON")
	preBoundaryDetail := "no compaction boundary was carried"
	if b.lossBoundaries > 0 {
		preBoundaryDetail = "the source recorded a compaction boundary; this target has no record that " +
			"expresses one, so the records before the last boundary are not written and the resumed " +
			"session starts at the first record the boundary left active. Reviving them as ordinary " +
			"history would present deliberately inactive records as the conversation the source resumes"
	}
	losses := []Loss{
		{
			Category: "reasoning_text", Disposition: DispositionOmitted, Count: b.lossReasoning,
			Detail: "the target records reasoning as its provider's own artifact; the source's persisted " +
				"reasoning text has no field this writer can publish",
		},
		{
			Category: "sidechain_messages", Disposition: DispositionOmitted, Count: b.lossSidechain,
			Detail: "a subagent's turn recorded in the same transcript; this session is one conversation " +
				"and writing the turn as its own would state that the main agent said it",
		},
		{
			Category: "inactive_branch_records", Disposition: DispositionOmitted, Count: b.lossInactiveBranch,
			Detail: "the source's own relations record these turns as a branch the conversation left: no " +
				"later record descends from them, so the source's own loader does not build context from " +
				"them, and a record written into this linear event log would become active history",
		},
		{
			Category: "unresolved_source_parents", Disposition: DispositionCarriedWithCaveat,
			Count: b.lossUnresolvedParents,
			Detail: "a relation the read could not place exactly, so a record's place on this line is this " +
				"conversion's reading (a parent the read does not hold, a result's descendant resolved to " +
				"its visible ancestor, or a record with an identity and no parent); each such record is " +
				"still written, and the count names that its own place is not the one the line was built " +
				"from",
		},
		{
			Category: "system_records", Disposition: DispositionOmitted, Count: b.lossSystem,
			Detail: "the target's system and developer messages are its own; a provider's bookkeeping text " +
				"is not written as either",
		},
		{
			Category: "tool_role_messages", Disposition: DispositionOmitted, Count: b.lossToolRole,
			Detail: "a record whose own role is tool has no dialogue shape here",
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
			Detail: "a user record whose text the source itself classified as not dialogue; writing it as " +
				"the user's turn would state that the user said the tool's words",
		},
		{
			Category: "unrepresentable_record_content", Disposition: DispositionOmitted,
			Count: b.lossUnrepresentable,
			Detail: "tool calls recorded on a record that has no assistant message in this format; they " +
				"are omitted rather than attributed to a role that did not write them",
		},
		{
			Category: "pre_call_tool_results", Disposition: DispositionOmitted,
			Count: b.lossPreCallResults,
			Detail: "the source read holds a result before its call. Writing the completion after the " +
				"call would present an order the source never recorded, and writing it before the call " +
				"would make it an orphan event, so the call and its outcome are both omitted",
		},
		{
			Category: "unpaired_tool_results", Disposition: DispositionOmitted, Count: b.lossUnpairedResults,
			Detail: "a recorded result whose call this conversion did not write: inventing the call would " +
				"fabricate an invocation",
		},
		{
			Category: "repeated_tool_results", Disposition: DispositionOmitted, Count: b.lossRepeatedResults,
			Detail: "the read answered one call's outcome more than once (a source result record and the " +
				"same call's attached result event); the first writable record is carried once, and a " +
				"later duplicate is not written as a second completion",
		},
		{
			Category: "unpaired_tool_calls", Disposition: DispositionOmitted, Count: b.lossUnpairedCalls,
			Detail: "a recorded call that names no id, whose result has no writable text, whose result " +
				"precedes it, or whose result recorded only a progress word is omitted: a completion " +
				"record needs an outcome in order, and this conversion will not invent one",
		},
		{
			Category: "empty_tool_results", Disposition: DispositionOmitted, Count: b.lossEmptyResults,
			Detail: "a result recorded with no output text; the call it answered is counted under " +
				"unpaired_tool_calls unless another record holds its text",
		},
		{
			Category: "whitespace_only_tool_results", Disposition: DispositionOmitted,
			Count:  b.lossWhitespaceResult,
			Detail: "output text that is only whitespace is carried as no text",
		},
		{
			Category: "unrepresentable_result_blocks", Disposition: DispositionOmitted,
			Count: b.lossResultBlocks,
			Detail: "content blocks, or a non-string JSON result shape, the target's text channel cannot " +
				"carry",
		},
		{
			Category: "unresolved_tool_outputs", Disposition: DispositionOmitted,
			Count: b.lossUnresolvedResult,
			Detail: "the source reader could not read the result's persisted output, so its placeholder is " +
				"not presented as the tool's output",
		},
		{
			Category: "tool_result_statuses", Disposition: DispositionNarrowed, Count: b.lossStatuses,
			Detail: "the read recorded an outcome word this format's boolean cannot state (a progress word " +
				"such as `started`); the call is omitted rather than completed under an invented outcome",
		},
		{
			Category: "tool_start_instants", Disposition: DispositionCarriedWithCaveat,
			Count: b.lossStartInstants,
			Detail: "the target's start record is stamped with the call record's own instant: the source " +
				"records when the call was made, not a separate instant at which execution began; the " +
				"start stays beside the call and the completion stays at its own source result",
		},
		{
			Category: "empty_tool_inputs", Disposition: DispositionCarriedWithCaveat, Count: b.lossEmptyInputs,
			Detail: "a call recorded without an input object is written without one, so its identity and " +
				"pairing survive and no input is invented",
		},
		{
			Category: "coalesced_tool_call_projections", Disposition: DispositionOmitted,
			Count:  b.lossCoalesced,
			Detail: "the source read recorded one call more than once; the target keeps one call per id",
		},
		{
			Category: "repeated_tool_ids", Disposition: DispositionCarriedWithCaveat,
			Count: b.lossRepeatedToolIDs,
			Detail: "a later call carries an id an earlier written call already holds; the first call and " +
				"its completion are written, and the later duplicate is omitted so the log holds one " +
				"completion per id",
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
			Category: "substituted_record_instants", Disposition: DispositionCarriedWithCaveat,
			Count:  b.clock.substituted,
			Detail: substitutedRecordInstantsDetail(),
		},
		{
			Category: "tool_name_vocabulary", Disposition: DispositionCarriedWithCaveat,
			Count: len(b.toolNameOrder), Detail: toolDetail,
		},
		{
			Category: "model_attribution_absent", Disposition: DispositionCarriedWithCaveat,
			Count: b.lossModels,
			Detail: "the source recorded no model on these assistant records, so the record carries no " +
				"model rather than an invented one; the resumed turn's model comes from the target " +
				"home's own configuration",
		},
		{
			Category: "pre_compaction_history", Disposition: DispositionOmitted, Count: b.lossPreBoundary,
			Detail: preBoundaryDetail,
		},
		{
			Category: "compaction_boundaries", Disposition: DispositionOmitted, Count: b.lossBoundaries,
			Detail: "the target has no compaction record; the boundary itself is omitted and counted here",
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
		"the text is not written, and this target has no plaintext reasoning block, so a trace the "+
			"record carries is omitted under reasoning_text")...)
	return losses
}
