package main

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"go.kenn.io/agentsview/ccc/internal/ccc"
	"go.kenn.io/agentsview/internal/config"
	"go.kenn.io/agentsview/internal/stringutil"
)

// writeCarried is the footer both commands' human output ends with: the AgentsView revision this binary
// carries unmodified.
func writeCarried(out io.Writer) {
	fmt.Fprintf(out, "  carried:      AgentsView %s, unmodified (scripts/upstream-parity.py)\n", upstreamRevision)
}

func writeHuman(out io.Writer, inspection ccc.Inspection) {
	fmt.Fprintf(out, "%s:%s\n", inspection.Ref.Provider, inspection.Ref.ID)
	if inspection.Agent != "" {
		fmt.Fprintf(out, "  agent:        %s\n", inspection.Agent)
	}
	if source := inspection.Source; source != nil {
		identity := source.Identity
		fmt.Fprintf(out, "  session id:   %s\n", valueOr(identity.SessionID, "unknown"))
		fmt.Fprintf(out, "  source:       %s\n", valueOr(identity.SourcePath, identity.DisplayPath))
		if identity.Project != "" {
			fmt.Fprintf(out, "  project:      %s\n", identity.Project)
		}
		if identity.Cwd != "" {
			fmt.Fprintf(out, "  working dir:  %s\n", identity.Cwd)
		}
		if identity.GitBranch != "" {
			fmt.Fprintf(out, "  git branch:   %s\n", identity.GitBranch)
		}
		if identity.SourceVersion != "" {
			fmt.Fprintf(out, "  source version: %s\n", identity.SourceVersion)
		}
		fmt.Fprintf(out, "  conversation: %s\n", describeCounts(source.Counts))
		if len(source.ToolNames) > 0 {
			fmt.Fprintf(out, "  tools:        %s\n", strings.Join(source.ToolNames, ", "))
		}
		if !source.StartedAt.IsZero() {
			fmt.Fprintf(out, "  recorded:     %s .. %s\n",
				source.StartedAt.UTC().Format("2006-01-02T15:04:05Z"),
				source.EndedAt.UTC().Format("2006-01-02T15:04:05Z"))
		}
		if source.FirstUserMessage != "" {
			fmt.Fprintf(out, "  first prompt: %s\n", oneLine(source.FirstUserMessage))
		}
		if source.Fidelity.MalformedLines > 0 || source.Fidelity.Truncated {
			fmt.Fprintf(out, "  fidelity:     %d malformed line(s)%s\n",
				source.Fidelity.MalformedLines, truncatedSuffix(source.Fidelity.Truncated))
		}
	} else {
		fmt.Fprintf(out, "  source:       not readable here (see warnings)\n")
	}
	if archived := inspection.Archive; archived == nil {
		fmt.Fprintf(out, "  archive:      none at %s\n", valueOr(inspection.ArchivePath, "the configured data directory"))
	} else {
		fmt.Fprintf(out, "  archive:      %s [%s]\n", archived.Status.Path, archived.ContentShown)
		fmt.Fprintf(out, "  archived id:  %s\n", archived.Status.SessionID)
		fmt.Fprintf(out, "  archived:     %s\n", describeCounts(archived.Counts))
		switch {
		case archived.SameMessagesAsSource == nil:
			fmt.Fprintf(out, "  agreement:    not compared (the source was not readable)\n")
		case *archived.SameMessagesAsSource:
			fmt.Fprintf(out, "  agreement:    every archived message matches the source read\n")
		default:
			fmt.Fprintf(out, "  agreement:    the archive and the source read differ (see warnings)\n")
		}
	}
	for _, warning := range inspection.Warnings {
		fmt.Fprintf(out, "  warning:      %s\n", oneLine(warning))
	}
	writeCarried(out)
}

func writeContinuation(out io.Writer, result ccc.ContinueResult) {
	fmt.Fprintf(out, "%s:%s → %s\n", result.Ref.Provider, result.Ref.ID, result.Target)
	if source := result.Source; source != nil {
		fmt.Fprintf(out, "  source:       %s\n", valueOr(source.Identity.SourcePath, source.Identity.DisplayPath))
		// The registry's name is what tells this Copilot from the CLI's and Visual Studio's.
		if source.Identity.Agent != "" {
			fmt.Fprintf(out, "  source agent: %s\n", source.Identity.Agent)
		}
		fmt.Fprintf(out, "  read from:    %s\n", result.Conversion.ReadFrom)
		fmt.Fprintf(out, "  conversation: %s\n", describeCounts(source.Counts))
		// A read that skipped source content says so here as well as in its own loss category: the
		// conversion, the installation and a verified native load can all be true while the source
		// held records this conversation does not, and a block that never names that lets "converted"
		// read as "everything travelled".
		if source.Fidelity.MalformedLines > 0 || source.Fidelity.Truncated {
			fmt.Fprintf(out, "  fidelity:     %d malformed line(s)%s\n",
				source.Fidelity.MalformedLines, truncatedSuffix(source.Fidelity.Truncated))
		}
		writeBoundary(out, source.Boundary)
	}
	carried := result.Conversion.Carried
	fmt.Fprintf(out, "  converted:    %s, %d bytes: %d message(s), %d tool call(s), %d tool result(s), %d boundary(ies), %d turn(s)\n",
		result.Conversion.Format, carried.Bytes, carried.Messages, carried.ToolCalls, carried.ToolResults,
		carried.CompactionBoundaries, carried.Turns)
	for _, loss := range result.Conversion.Losses {
		if loss.Count == 0 {
			continue
		}
		fmt.Fprintf(out, "  %-13s %s ×%d\n", loss.Disposition+":", loss.Category, loss.Count)
	}
	writeSelection(out, result.Conversion)
	writeCompaction(out, result.Conversion)
	writeSummary(out, result.Conversion)
	writeRedaction(out, result.Conversion)
	writeReasoning(out, result.Conversion)
	// Whether this report claims a session the target harness holds, asked once: the identity lines
	// below are the resume information of an installed session, and a run that published nothing — a
	// dry run, or a run that stopped before publication — still generated an identity. Printing that
	// identity the way an installed one is printed would offer a session no harness can open.
	published := result.Installation.State == ccc.InstallationStateInstalled
	proposed := " (proposed; nothing was installed)"
	switch result.Installation.State {
	case ccc.InstallationStateInstalled:
		proposed = ""
	case ccc.InstallationStateUnresolved:
		// The run could not establish whether the session was published (the harness's own importer
		// failed after it may have committed, and its reader could not answer either). The marker says
		// exactly that rather than "nothing was installed", which is the one claim the report does not
		// have: a reader who assumes nothing was published may convert again and leave a second snapshot.
		proposed = " (proposed; installation unresolved)"
	}
	switch {
	case result.Conversion.DryRun:
		fmt.Fprintf(out, "  installation: dry run, nothing written to %s\n", result.TargetSession.Home)
	case published:
		fmt.Fprintf(out, "  installed:    %s [%s]\n", result.Installation.Path, result.Installation.Mechanism)
	case result.Installation.State == ccc.InstallationStateUnresolved:
		// The report's own third state, spelled the way the JSON spells it: the run observed neither a
		// publication nor its absence, so the line must not claim either.
		fmt.Fprintf(out, "  installed:    %s (whether the store under %s holds this session could not be "+
			"established)\n", ccc.InstallationStateUnresolved, result.TargetSession.Home)
	default:
		// The report's own state, spelled the way the JSON spells it: a run that stopped before
		// publishing answers "is it installed?" with not-installed, not with an empty path that reads
		// like an installation whose location was lost.
		fmt.Fprintf(out, "  installed:    %s (nothing was published under %s)\n",
			ccc.InstallationStateNotInstalled, result.TargetSession.Home)
	}
	fmt.Fprintf(out, "  source file:  %s\n", sourceCheckLine(result.Installation))
	fmt.Fprintf(out, "  target id:    %s%s\n", result.TargetSession.SessionID, proposed)
	if result.TargetSession.Cwd != "" {
		fmt.Fprintf(out, "  working dir:  %s\n", result.TargetSession.Cwd)
	}
	fmt.Fprintf(out, "  resume:       %s%s\n", result.TargetSession.ResumeCommand, proposed)
	fmt.Fprintf(out, "  non-interactive resume: %s%s\n", result.TargetSession.ExecResumeCommand, proposed)
	fmt.Fprintf(out, "  cli_version:  %s (%s)\n", result.TargetSession.CLIVersion, result.TargetSession.CLIVersionSource)
	fmt.Fprintf(out, "  structure:    %s (%s)\n", result.Verification.Structure.State, result.Verification.Structure.Method)
	fmt.Fprintf(out, "  native load:  %s (%s)\n", result.Verification.Load.State, result.Verification.Load.Method)
	if detail := result.Verification.Load.Detail; detail != "" {
		fmt.Fprintf(out, "                %s\n", oneLine(detail))
	}
	fmt.Fprintf(out, "  native resume: %s (%s)\n", result.Verification.Resume.State, result.Verification.Resume.Method)
	if detail := result.Verification.Resume.Detail; detail != "" {
		fmt.Fprintf(out, "                %s\n", oneLine(detail))
	}
	if answer := result.Verification.Resume.Output; answer != "" {
		// The turn's own words, bounded: it is the observable proof that the target continued from the
		// converted history rather than merely loading it.
		fmt.Fprintf(out, "  answer:       %s\n", oneLine(stringutil.SafeTruncate(answer, 400)))
	}
	for _, warning := range result.Warnings {
		fmt.Fprintf(out, "  warning:      %s\n", oneLine(warning))
	}
	writeCarried(out)
}

// sourceCheckLine is the human spelling of the installation's source check: the goal asks the run to
// show that the transcript the conversation came from is its same file afterwards, so the state and the
// detail that says how it was reached are printed rather than left to the JSON.
func sourceCheckLine(installation ccc.InstallationReport) string {
	state := sourceCheckWord(installation.SourceCheckState)
	if detail := oneLine(installation.Detail); detail != "" {
		return state + " (" + detail + ")"
	}
	return state
}

// sourceCheckWord spells the source check's state for the human block: the two states that are answers
// to the question, and "not verified" for everything else — a comparison that did not run, and a report
// this build did not write — because a check without an answer is not an answer.
func sourceCheckWord(state string) string {
	switch state {
	case ccc.SourceCheckUnchanged:
		return "unchanged"
	case ccc.SourceCheckChanged:
		return "changed while it was converted"
	default:
		return "not verified"
	}
}

// writeSelection prints a selected conversion's own block: the space the specification was written
// against, its classes, and one row for every record the selection required -- the report's per-record
// disposition table. The excluded records are counted by the classes; the JSON document carries a row
// for every record, the included and the excluded, so a caller reconciling the table with the source
// count has every row.
func writeSelection(out io.Writer, report ccc.ConversionReport) {
	selection := report.Selection
	if selection == nil {
		return
	}
	fmt.Fprintf(out, "  selection:    spec %s, ordinals %s (%d record(s), contiguous=%t), strict=%t\n",
		selection.Spec, ordinalSpaceText(selection.Space), selection.Space.Records,
		selection.Space.Contiguous, selection.Strict)
	fmt.Fprintf(out, "  selected:     %d record(s) %v; %d excluded %v; %d counterpart(s); "+
		"%d undischarged call(s) %v; %d unpaired result(s) %v\n",
		selection.Included.Count, selection.Included.Regions,
		selection.Excluded.Count, selection.Excluded.Regions,
		selection.NecessitiesAdded.Count,
		selection.CallsUndischarged.Count, selection.CallsUndischarged.Regions,
		selection.UnpairedToolResults.Count, selection.UnpairedToolResults.Regions)
	for _, row := range report.Dispositions {
		if row.Requirement == "not-required" {
			continue
		}
		pulled := ""
		if row.PulledBy >= 0 {
			pulled = fmt.Sprintf(" (pulled in by ordinal %d)", row.PulledBy)
		}
		lost := ""
		if len(row.Lost) > 0 {
			lost = " (narrowed: " + strings.Join(row.Lost, ", ") + ")"
		}
		fmt.Fprintf(out, "  record %-6d %s/%s/%s%s, %d item(s)%s\n",
			row.Ordinal, row.Requirement, row.Planned, row.Disposition, pulled, row.Items, lost)
	}
}

// writeCompaction prints a compacted conversion's own block: the policy and its effective limits, the
// protected regions with the reason each carries, and the span and byte totals.
func writeCompaction(out io.Writer, report ccc.ConversionReport) {
	compaction := report.Compaction
	if compaction == nil {
		return
	}
	eligible := strings.Join(compaction.EligibleRegions, ",")
	if eligible == "" {
		eligible = "none"
	}
	fmt.Fprintf(out, "  compaction:   policy %s, max bytes %d", compaction.Policy, compaction.MaxBytes)
	if compaction.DialogueMaxBytes > 0 && compaction.DialogueMaxBytes != compaction.MaxBytes {
		fmt.Fprintf(out, ", dialogue bytes %d", compaction.DialogueMaxBytes)
	}
	fmt.Fprintf(out, ", protect-recent %d, eligible %s, %d span(s)\n",
		compaction.ProtectRecent, eligible, len(compaction.CompactedSpans))
	protected := compaction.ProtectedRegions
	fmt.Fprintf(out, "  protected:    explicit %d %v, recent-tail %d %v, boundary %d %v, system %d %v\n",
		protected.ExplicitProtect.Count, protected.ExplicitProtect.Regions,
		protected.RecentTail.Count, protected.RecentTail.Regions,
		protected.CompactBoundary.Count, protected.CompactBoundary.Regions,
		protected.SystemRecord.Count, protected.SystemRecord.Regions)
	if notApplicable := compaction.NotApplicable; notApplicable != nil && notApplicable.Count > 0 {
		// A region the caller named that --select excluded is reported rather than revived or dropped:
		// the ordinal it names is in the source, and this run's carried stream does not hold it.
		fmt.Fprintf(out, "  not-applicable: %d record(s) %v\n",
			notApplicable.Count, notApplicable.Regions)
	}
	counts := map[string]int{}
	for _, span := range compaction.CompactedSpans {
		counts[span.Kind]++
	}
	fmt.Fprintf(out, "  compacted:    dialogue %d, tool-result %d, tool-input %d; %d -> %d bytes, %d saved\n",
		counts[ccc.CompactionSpanDialogue], counts[ccc.CompactionSpanResult],
		counts[ccc.CompactionSpanToolInput],
		compaction.Totals.OriginalBytes, compaction.Totals.CompactedBytes, compaction.Totals.BytesSaved)
	if compaction.Detail != "" {
		fmt.Fprintf(out, "                %s\n", oneLine(compaction.Detail))
	}
}

func writeSummary(out io.Writer, report ccc.ConversionReport) {
	summary := report.Summary
	if summary == nil {
		return
	}
	fmt.Fprintf(out, "  summary:      origin %s, style %s, mode %s, max bytes %d",
		summary.Origin, summary.Style, summary.Mode, summary.MaxBytes)
	if summary.Mode == ccc.SummaryModeReplace {
		fmt.Fprintf(out, ", keep recent %d", summary.KeepRecent)
	}
	fmt.Fprintf(out, "\n  summary src:  envelope %d byte(s); source sha256 %s; body sha256 %s\n",
		summary.SummaryBytes, digestPrefix(summary.SourceRecordsSHA256),
		digestPrefix(summary.SummarySHA256))
	fmt.Fprintf(out, "  summary set:  summarized %v; replaced %v; retained %v; closure %v\n",
		summary.SummarizedRegions, summary.ReplacedRegions, summary.RetainedRegions,
		summary.RetainedClosureRegions)
	if summary.NotApplicable != nil && summary.NotApplicable.Count > 0 {
		fmt.Fprintf(out, "  not-applicable: %d record(s) %v\n",
			summary.NotApplicable.Count, summary.NotApplicable.Regions)
	}
	if summary.InputFile != "" {
		fmt.Fprintf(out, "                external summary: %s\n", summary.InputFile)
	}
	if summary.Truncated {
		fmt.Fprintf(out, "                truncated at --summary-max-bytes %d\n", summary.MaxBytes)
	}
	if summary.Detail != "" {
		fmt.Fprintf(out, "                %s\n", oneLine(summary.Detail))
	}
}

// writeRedaction prints a redacted conversion's own block. It names the rules, the regions and the
// audited counts only: a report never repeats a matched byte, a custom pattern or a surrounding snippet.
func writeRedaction(out io.Writer, report ccc.ConversionReport) {
	redaction := report.Redaction
	if redaction == nil {
		return
	}
	categories := strings.Join(redaction.Categories, ",")
	if categories == "" {
		categories = "none"
	}
	fmt.Fprintf(out, "  redaction:    categories %s, custom patterns %d, eligible %v, preserved %d %v\n",
		categories, redaction.CustomPatternCount, redaction.EligibleRegions,
		redaction.PreservedRegions.Count, redaction.PreservedRegions.Regions)
	if notApplicable := redaction.NotApplicable; notApplicable != nil && notApplicable.Count > 0 {
		fmt.Fprintf(out, "  not-applicable: %d record(s) %v\n",
			notApplicable.Count, notApplicable.Regions)
	}
	counts := make([]string, 0, len(redaction.CategoryCounts))
	for _, category := range []string{
		ccc.RedactionCategorySecrets, ccc.RedactionCategoryPII, ccc.RedactionCategoryCustom,
	} {
		if count := redaction.CategoryCounts[category]; count > 0 {
			counts = append(counts, fmt.Sprintf("%s %d", category, count))
		}
	}
	if len(counts) == 0 {
		counts = append(counts, "none")
	}
	fmt.Fprintf(out, "  redacted:     %s; %d record(s), %d span(s), %d -> %d bytes\n",
		strings.Join(counts, ", "), redaction.Totals.RecordsRedacted,
		redaction.Totals.SpansRedacted, redaction.Totals.OriginalBytes,
		redaction.Totals.ReplacementBytes)
	fmt.Fprintf(out, "  redaction set: inspected %d, preserved %d, redacted %d, unchanged %d; affected %v\n",
		redaction.Totals.RecordsInspected, redaction.Totals.RecordsPreserved,
		redaction.Totals.RecordsRedacted, redaction.Totals.RecordsUnchanged,
		redaction.AffectedOrdinals)
	if redaction.Detail != "" {
		fmt.Fprintf(out, "                %s\n", oneLine(redaction.Detail))
	}
}

// writeReasoning prints a reasoning transform's own block. It names the mode, the regions and the
// audited counts only: a trace body never reaches a report or a diagnostic.
func writeReasoning(out io.Writer, report ccc.ConversionReport) {
	reasoning := report.Reasoning
	if reasoning == nil {
		return
	}
	eligible := strings.Join(reasoning.EligibleRegions, ",")
	if eligible == "" {
		eligible = "none"
	}
	budget := "unlimited"
	if reasoning.MaxBytes > 0 {
		budget = strconv.Itoa(reasoning.MaxBytes) + " bytes"
	}
	fmt.Fprintf(out, "  reasoning:    mode %s, max bytes %s, target native reasoning %t\n",
		reasoning.Mode, budget, reasoning.TargetNativeReasoning)
	fmt.Fprintf(out, "  reasoning set: eligible %s, preserved %d %v, affected %v\n",
		eligible, reasoning.PreservedRegions.Count, reasoning.PreservedRegions.Regions,
		reasoning.AffectedOrdinals)
	if notApplicable := reasoning.NotApplicable; notApplicable != nil && notApplicable.Count > 0 {
		fmt.Fprintf(out, "  not-applicable: %d record(s) %v\n",
			notApplicable.Count, notApplicable.Regions)
	}
	totals := reasoning.Totals
	fmt.Fprintf(out, "  traces:       found %d, dropped %d, preserved %d, excerpted %d, noted %d, "+
		"unchanged %d, skipped %d; omitted %d reasoning-only record(s)\n",
		totals.TracesFound, totals.TracesDropped, totals.TracesPreserved, totals.TracesExcerpted,
		totals.TracesNoted, totals.TracesUnchanged, totals.TracesSkipped,
		totals.ReasoningOnlyOmitted)
	fmt.Fprintf(out, "  reasoning bytes: %d -> %d across %d inspected record(s)\n",
		totals.OriginalBytes, totals.OutputBytes, totals.RecordsInspected)
	if reasoning.Detail != "" {
		fmt.Fprintf(out, "                %s\n", oneLine(reasoning.Detail))
	}
}

func digestPrefix(digest string) string {
	if len(digest) < 8 {
		return digest
	}
	return digest[:8]
}

func ordinalSpaceText(space ccc.OrdinalSpace) string {
	return fmt.Sprintf("%d-%d", space.Min, space.Max)
}

// writeBoundary prints where the conversion's snapshot of the source stops. It is the human half of
// `source.boundary`: a caller comparing two conversions of one growing session has to be able to see, by
// eye, which source bytes each of them read and covers, and whether either ended on a record the file was
// still writing. The digest itself is not repeated here -- on a run that reached the comparison, the
// `source file:` line below prints the same sha256 in full, taken in the same pass -- so these lines
// carry what only the boundary states.
func writeBoundary(out io.Writer, boundary *ccc.SourceBoundary) {
	if boundary == nil {
		return
	}
	if boundary.State != ccc.SourceBoundaryTaken {
		fmt.Fprintf(out, "  boundary:     not taken (%s)\n", oneLine(boundary.Detail))
		return
	}
	fmt.Fprintf(out, "  boundary:     %d byte(s) read%s\n", boundary.Bytes, coverageSuffix(boundary))
	if boundary.RecordOffsets != ccc.SourceBoundaryRecordsClaimed {
		fmt.Fprintf(out, "  records:      no line-record offsets claimed: %s\n",
			oneLine(boundary.RecordOffsetsDetail))
		return
	}
	fmt.Fprintf(out, "  records:      %s\n", recordsLine(boundary))
}

// coverageSuffix spells what the read's own snapshot of the file has to do with the bytes the boundary
// reports. The ordinary case is stated in words rather than left implicit, because the whole point of the
// boundary is that a conversion is attributed to the bytes it read -- and the words say which comparison
// was made (a size, and only a size) rather than claiming byte identity the read's own record cannot
// support; the case that must never read as the ordinary one is a file that moved while it was being read,
// whose bytes this build cannot attribute the conversation to at all. Empty where the read recorded no size
// to compare (a representation this build may not read as one file's, or none at all).
func coverageSuffix(boundary *ccc.SourceBoundary) string {
	switch boundary.ReadCoverage {
	case ccc.SourceBoundaryCoverageSizeMatch:
		return "; the file is the size the read's own snapshot recorded (a size match, not a " +
			"byte-identity check)"
	case ccc.SourceBoundaryCoverageSizeMismatch:
		return fmt.Sprintf("; the file moved while it was read: the read's own snapshot of it recorded %d "+
			"byte(s), so which of these bytes the conversion covered is not established", boundary.ReadBytes)
	default:
		return ""
	}
}

// recordsLine spells the file's own record structure: where its line-feed-terminated records end, and what
// the bytes after that are. Nothing here says whether the read carried the unterminated record -- that is the
// read's own answer, and the fidelity line above and the run's warnings are where it is stated -- so this
// line reports the bytes the file had and stops there.
func recordsLine(boundary *ccc.SourceBoundary) string {
	if boundary.UnterminatedTailBytes <= 0 {
		return fmt.Sprintf("the source's records end at a line feed at byte %d: the file ends at a record "+
			"boundary", boundary.TerminatedRecordsEndBytes)
	}
	return fmt.Sprintf("the source's records end at a line feed at byte %d: the last %d byte(s) are a record "+
		"the source had not terminated", boundary.TerminatedRecordsEndBytes, boundary.UnterminatedTailBytes)
}

func describeCounts(counts ccc.Counts) string {
	parts := []string{fmt.Sprintf("%d message(s)", counts.Messages)}
	if counts.UserMessages > 0 {
		parts = append(parts, fmt.Sprintf("%d user", counts.UserMessages))
	}
	if counts.AssistantMessages > 0 {
		parts = append(parts, fmt.Sprintf("%d assistant", counts.AssistantMessages))
	}
	if counts.ToolCalls > 0 {
		parts = append(parts, fmt.Sprintf("%d tool call(s)", counts.ToolCalls))
	}
	if counts.CompactBoundaries > 0 {
		parts = append(parts, fmt.Sprintf("%d compaction boundary(ies)", counts.CompactBoundaries))
	}
	if counts.SidechainMessages > 0 {
		parts = append(parts, fmt.Sprintf("%d sidechain", counts.SidechainMessages))
	}
	return strings.Join(parts, ", ")
}

// truncatedSuffix names the incomplete tail an inherited read reports: the source file's last record was
// still being written when the file was read, so the read stopped at the last complete one (and that
// partial record is one of the malformed lines beside it). "The writer" is deliberately not used: in this
// tree that word means the target writer, which never truncates the source, and the line would read as a
// claim about the conversion instead of about the file.
func truncatedSuffix(truncated bool) string {
	if truncated {
		return ", and the last record was still being written at read time"
	}
	return ""
}

func oneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

func valueOr(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

// defaultDataDirLabel is what the data directory resolves to when no override is given. It is a
// label for --help only; the directory itself comes from the inherited configuration.
func defaultDataDirLabel() string {
	cfg, err := config.LoadReadOnly()
	if err != nil || cfg.DataDir == "" {
		return "~/.agentsview"
	}
	return cfg.DataDir
}
