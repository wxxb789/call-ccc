package ccc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"go.kenn.io/agentsview/internal/config"
)

const (
	VerifyNone   = "none"
	VerifyLoad   = "load"
	VerifyResume = "resume"
)

const (
	ConversionStateConverted      = "converted"
	InstallationStateInstalled    = "installed"
	InstallationStateNotInstalled = "not-installed"
	InstallationStateUnresolved   = "unresolved"
)

// ErrInstallationUnresolved reports an out-of-process installation (e.g. OpenCode importer) whose
// outcome could not be observed as either installed or absent.
var ErrInstallationUnresolved = errors.New("the installation's outcome could not be established")

// ErrUnsupportedTarget reports a target harness this build has no writer for.
var ErrUnsupportedTarget = errors.New("unsupported target harness")

func CheckVerifyOptions(verify, resumePrompt string) error {
	level := strings.ToLower(strings.TrimSpace(verify))
	switch level {
	case "", VerifyNone, VerifyLoad, VerifyResume:
	default:
		return fmt.Errorf("unknown verification level %q (none, load, resume)", verify)
	}
	if level == VerifyResume && strings.TrimSpace(resumePrompt) == "" {
		return errors.New(
			"a resume verification runs one turn in the installed session, so it needs --resume-prompt: " +
				"call/ccc does not write a prompt of its own into the session")
	}
	return nil
}

// SourceReads abstracts session reading so callers/tests can inject an observing reader (e.g. to
// assert zero reader calls on selection-gate refusal).
type SourceReads interface {
	Read(ctx context.Context, ref Ref) (Conversation, error)
}

// ContinueOptions configures one conversion: source, target, selection, installation, and verification.
type ContinueOptions struct {
	Ref             Ref
	Target          string
	Config          config.Config
	Reader          SourceReads
	ArchivePath     string
	Selection       *string
	StrictSelection *bool
	// Redact names built-in categories ("secrets", "pii", "all"); RedactPatterns supplies custom RE2
	// expressions. RedactRegions and RedactPreserve name ordinals and require one of the two. Every
	// field is nil or empty on an unflagged run, which stays byte-identical to its accepted baseline.
	Redact         *string
	RedactPatterns []string
	RedactRegions  *string
	RedactPreserve *string
	// Reasoning enables the persisted reasoning-trace transform ("drop", "preserve", "excerpt" or
	// "note"); the other three fields are its settings and require it. A nil Reasoning is the
	// transform's absence, and an unflagged run stays byte-identical to its accepted baseline.
	Reasoning         *string
	ReasoningRegions  *string
	ReasoningPreserve *string
	ReasoningMaxBytes *int
	// Compact enables deterministic selective compaction with the named policy ("light" or "dense");
	// the other four fields are its settings and require it. A nil Compact is the transform's absence,
	// and an unflagged run is byte-identical to the accepted baselines.
	Compact         *string
	CompactRegions  *string
	Protect         *string
	ProtectRecent   *int
	CompactMaxBytes *int
	// Summary enables an explicit, deterministic handoff summary; SummaryFile supplies one instead.
	// A nil Summary and SummaryFile leave every conversion byte-identical to its accepted baseline.
	Summary           *string
	SummaryFile       *string
	SummaryMode       *string
	SummaryRegions    *string
	SummaryKeepRecent *int
	SummaryMaxBytes   *int
	TargetHome        string
	TargetBinary      string
	// WorkingDir is the directory this run executes from. A target whose format records a session
	// working directory the source never recorded writes this one and reports it (session_cwd); the
	// CLI fills it from the process directory.
	WorkingDir   string
	DryRun       bool
	Verify       string
	ResumePrompt string
	Timeout      time.Duration
	Now          time.Time
	MaxToolNames int
	Stderr       io.Writer
}

// Continue converts a source session into a new native session of the target harness, installs it,
// and reports conversion, installation, and verification as three separate states.
func Continue(ctx context.Context, opts ContinueOptions) (ContinueResult, error) {
	target := strings.ToLower(strings.TrimSpace(opts.Target))
	if target == "" {
		return ContinueResult{}, fmt.Errorf("%w: choose one (%s)", ErrUnsupportedTarget, strings.Join(Targets(), ", "))
	}
	route, err := targetRouteFor(target)
	if err != nil {
		return ContinueResult{}, err
	}
	// Check selection gate before verify options so unsupported selection pairs are never masked by
	// a missing resume prompt (Q-0009b-06).
	if err := CheckSelectionRequest(opts); err != nil {
		return ContinueResult{}, err
	}
	if err := CheckRedactionRequest(opts); err != nil {
		return ContinueResult{}, err
	}
	if err := CheckReasoningRequest(opts); err != nil {
		return ContinueResult{}, err
	}
	if err := CheckCompactionRequest(opts); err != nil {
		return ContinueResult{}, err
	}
	if err := CheckSummaryRequest(opts); err != nil {
		return ContinueResult{}, err
	}
	if err := CheckVerifyOptions(opts.Verify, opts.ResumePrompt); err != nil {
		return ContinueResult{}, err
	}
	level := strings.ToLower(strings.TrimSpace(opts.Verify))
	if level == "" {
		level = VerifyLoad
	}
	return continueWith(ctx, opts, route, level)
}

func convertWithBinding(route targetRoute, conversation Conversation, in targetConvertInput) (convertedTarget, error) {
	return route.Convert(keepAll(conversation), in)
}

func selectRequested(conversation Conversation, opts ContinueOptions) (*closedSelection, *SelectionReport, error) {
	if !selectionRequested(opts) {
		return nil, nil, nil
	}
	if !characterizedRead(conversation) {
		return nil, nil, fmt.Errorf("%w: the selection closure is established for the characterized source "+
			"reads (the Claude Code transcript and the Codex rollout), and this run read %q from %q",
			ErrSelectionSourceUnsupported,
			conversation.Fidelity.ReadFrom, conversation.Source.Provider)
	}
	strict := opts.StrictSelection != nil && *opts.StrictSelection
	selection, report, err := selectFrom(conversation, *opts.Selection, strict)
	if err != nil {
		return nil, nil, err
	}
	return &selection, &report, nil
}

func continueWith(ctx context.Context, opts ContinueOptions, route targetRoute, level string) (ContinueResult, error) {
	result := ContinueResult{Ref: opts.Ref, Target: route.Name}

	home, homeMissing, err := resolveAndCheckHome(route, opts.TargetHome)
	if err != nil {
		return ContinueResult{}, err
	}

	probe := route.Probe(ctx, opts.TargetBinary)
	cfg, reader, err := resolveContinueConfig(opts)
	if err != nil {
		return ContinueResult{}, err
	}
	conversation, readFrom, readWarnings, err := readForConversion(ctx, reader, cfg, opts.Ref, opts.ArchivePath)
	if err != nil {
		return ContinueResult{}, err
	}
	result.Source = new(conversionSourceReport(conversation))
	result.Warnings = append(result.Warnings, readWarnings...)
	result.Warnings = append(result.Warnings, fidelityWarnings(conversation.Fidelity)...)

	boundary, err := takeSourceBoundary(reader, conversation, readFrom)
	if err != nil {
		return ContinueResult{}, err
	}
	if result.Source != nil {
		result.Source.Boundary = &boundary
	}
	sourceDigest := boundary.SHA256
	result.Warnings = append(result.Warnings, boundaryWarnings(&boundary)...)

	leaf, err := piSourceLeafCheck(conversation, readFrom, boundary)
	if err != nil {
		return ContinueResult{}, err
	}
	if leaf.Warning != "" {
		result.Warnings = append(result.Warnings, leaf.Warning)
	}

	selection, selectionReport, err := selectRequested(conversation, opts)
	if err != nil {
		return ContinueResult{}, err
	}
	redaction, err := runRedaction(conversation, selection, opts)
	if err != nil {
		return ContinueResult{}, err
	}
	stream := conversation
	streamSelection := selection
	if redaction != nil && redaction.selection != nil {
		stream = redaction.outcome.conversation
		streamSelection = redaction.selection
	}
	reasoning, err := runReasoning(stream, streamSelection, opts)
	if err != nil {
		return ContinueResult{}, err
	}
	if reasoning != nil {
		stream = reasoning.outcome.conversation
		if reasoning.selection != nil {
			streamSelection = reasoning.selection
		}
	}
	compaction, err := runCompaction(stream, streamSelection, opts)
	if err != nil {
		return ContinueResult{}, err
	}
	summaryStream := stream
	summarySelection := streamSelection
	if compaction != nil {
		summaryStream = compaction.outcome.conversation
		if compaction.selection != nil {
			summarySelection = compaction.selection
		}
	}
	boundarySHA := ""
	if boundary.State == SourceBoundaryTaken {
		boundarySHA = boundary.SHA256
	}
	summary, err := runSummary(conversation, summaryStream, summarySelection, boundarySHA, opts)
	if err != nil {
		return ContinueResult{}, err
	}
	if redaction != nil {
		var summarySpans []RedactionSpan
		if summary != nil {
			summarySpans = summary.redactionSpans
		}
		// The same condition the writer's switch below reads: only the ordinary identity lowering is
		// byte-identical to an unflagged conversion.
		identityFallback := summary == nil && (compaction == nil || compaction.selection == nil) &&
			streamSelection == nil
		redaction.finalize(summarySpans, identityFallback)
	}

	facts := route.Facts(ctx, targetFactsInput{
		Home:        home,
		DryRun:      opts.DryRun,
		Probe:       probe,
		SourceCwd:   conversation.Source.Cwd,
		FallbackCwd: opts.WorkingDir,
		Timeout:     opts.Timeout,
		Stderr:      opts.Stderr,
	})
	if strings.TrimSpace(facts.CLIVersion) == "" {
		facts.CLIVersion = route.PinVersion
	}
	if strings.TrimSpace(facts.CLIVersionSource) == "" {
		facts.CLIVersionSource = "writer-pin"
	}

	convertInput := targetConvertInput{
		CLIVersion:     facts.CLIVersion,
		Provider:       facts.ModelProvider,
		Model:          facts.Model,
		ModelVariant:   facts.ModelVariant,
		Agent:          facts.Agent,
		ProviderDetail: facts.ProviderDetail,
		FallbackCwd:    opts.WorkingDir,
		Now:            opts.Now,
		MaxToolNames:   opts.MaxToolNames,
	}
	var session convertedTarget
	switch {
	case summary != nil:
		session, err = route.ConvertSelected(*summary.selection, convertInput)
	case compaction != nil && compaction.selection != nil:
		// The writer lowers the closed selection re-bound over the compacted document: its pairing answers
		// are what make the compacted text accountable.
		session, err = route.ConvertSelected(*compaction.selection, convertInput)
	case streamSelection != nil:
		session, err = route.ConvertSelected(*streamSelection, convertInput)
	default:
		// A requested compaction that changed nothing leaves the conversion byte-identical: the
		// ordinary identity path runs, and only the audit and its disposition rows are added.
		session, err = convertWithBinding(route, stream, convertInput)
	}
	if err != nil {
		return ContinueResult{}, err
	}
	losses := append(session.Losses, leaf.Losses...)
	dispositions := session.Dispositions
	var compactionReport *CompactionReport
	if compaction != nil {
		report := &compaction.outcome.report
		compactionReport = report
		losses = append(losses, compaction.outcome.compactionLosses()...)
		dispositions = compaction.outcome.dispositionsWithCompaction(session.Dispositions, compaction.implicit)
		if compaction.outcome.spans == 0 {
			result.Warnings = append(result.Warnings, "compaction: "+report.Detail)
		}
	}
	var summaryReport *SummaryReport
	if summary != nil {
		report := summary.report
		summaryReport = &report
		losses = append(losses, summary.losses...)
		dispositions = summaryDispositionRows(session.Dispositions, summary, conversation, compaction,
			opts.Selection != nil)
	}
	var redactionReport *RedactionReport
	if redaction != nil {
		redactionReport = &redaction.report
		losses = append(losses, redaction.losses...)
		dispositions = redaction.dispositionsWithRedaction(dispositions)
		if redaction.report.Totals.SpansRedacted == 0 {
			result.Warnings = append(result.Warnings, "redaction: "+redaction.report.Detail)
		}
	}
	var reasoningReport *ReasoningReport
	if reasoning != nil {
		report := reasoning.report
		reasoningReport = &report
		losses = append(losses, reasoning.losses...)
		dispositions = reasoning.dispositionsWithReasoning(dispositions)
		// Detail is set exactly when the run modified no trace, so it is the warning's whole text.
		if report.Detail != "" {
			result.Warnings = append(result.Warnings, "reasoning: "+report.Detail)
		}
	}
	result.Conversion = ConversionReport{
		State:          ConversionStateConverted,
		Format:         route.Format,
		ReadFrom:       readFrom,
		DryRun:         opts.DryRun,
		Carried:        session.Carried,
		Losses:         losses,
		SourceFidelity: conversation.Fidelity,
		Selection:      selectionReport,
		Dispositions:   dispositions,
		Compaction:     compactionReport,
		Summary:        summaryReport,
		Redaction:      redactionReport,
		Reasoning:      reasoningReport,
	}

	resumeName := strings.TrimSpace(opts.TargetBinary)
	if resumeName == "" {
		resumeName = route.BinaryDefault
	}
	invocation := route.Invocation(session, targetInvocationInput{Binary: resumeName, Probe: probe, Home: home})
	if route.Notices != nil {
		result.Warnings = append(result.Warnings, route.Notices(session)...)
	}
	fields := route.Fields(session, facts)
	result.TargetSession = TargetReport{
		Provider:            route.Name,
		Format:              route.Format,
		FormatLimits:        route.FormatLimits,
		Home:                home,
		Binary:              probe.Binary,
		BinaryFound:         probe.Found,
		BinaryVersion:       probe.Version,
		BinaryDetail:        probe.Detail,
		SessionID:           session.ID,
		FileName:            session.FileName,
		Cwd:                 session.Cwd,
		StartedAt:           session.StartedAt,
		CLIVersion:          fields.CLIVersion,
		CLIVersionSource:    fields.CLIVersionSource,
		ModelProvider:       fields.ModelProvider,
		ProviderSource:      fields.ProviderSource,
		ProviderDetail:      fields.ProviderDetail,
		Model:               fields.Model,
		ResumeArguments:     invocation.Arguments,
		ExecResumeArguments: invocation.ExecArguments,
		ResumeEnvironment:   invocation.Environment,
		ResumeCommand:       renderInvocation(invocation.Arguments, invocation.Environment, invocation.WorkingDir),
		ExecResumeCommand:   renderInvocation(invocation.ExecArguments, invocation.Environment, invocation.WorkingDir),
	}
	verification := VerificationReport{
		Structure: StructureVerification{State: VerificationStateNotVerified, Method: route.StructureMethod},
		Load:      LoadVerification{State: VerificationStateNotRequested, Method: route.LoadMethod},
		Resume:    ResumeVerification{State: VerificationStateNotRequested, Method: route.ResumeMethod},
	}
	result.Installation = InstallationReport{
		State:            InstallationStateNotInstalled,
		SourceCheckState: SourceCheckNotVerified,
	}

	if opts.DryRun {
		verification.Structure.Method = route.StructureMethodDryRun
		scratch, err := os.MkdirTemp("", "ccc-dry-run-")
		if err != nil {
			return reportAfterFailure(result, verification, level, fmt.Errorf("creating a scratch directory: %w", err))
		}
		defer os.RemoveAll(scratch)
		if _, _, err := route.Install(ctx, session, targetInstallInput{
			Home:    scratch,
			Binary:  probe.Binary,
			Timeout: opts.Timeout,
			Stderr:  opts.Stderr,
		}); err != nil {
			return reportAfterFailure(result, verification, level, fmt.Errorf("verifying the conversion: %w", err))
		}
		structure, err := route.ReadBack(ctx, route.StructureRoot(scratch), session, cfg)
		if err != nil {
			return reportAfterFailure(result, verification, level, err)
		}
		structure.Method = route.StructureMethodDryRun
		structure.TargetPath = ""
		verification.Structure = structure
		switch level {
		case VerifyNone:
			verification.Load.Detail = "verification was not requested (--verify none)"
			verification.Resume.Detail = "verification was not requested (--verify none)"
		default:
			verification.Load.State = VerificationStateNotVerified
			verification.Load.Detail = "a dry run installs nothing, so the target harness has nothing to load"
			if level == VerifyResume {
				verification.Resume.State = VerificationStateNotVerified
				verification.Resume.Detail = "a dry run installs nothing, so no turn can continue from it"
			} else {
				verification.Resume.Detail = "not requested (--verify " + level + ")"
			}
		}
		result.Verification = verification
		result.Warnings = append(result.Warnings, structureWarnings(route, structure)...)
		sourceState, sourceDetail, err := sourceCheckAfter(conversation, readFrom, sourceDigest)
		if err != nil {
			return reportAfterFailure(result, verification, level, err)
		}
		result.Installation.SourceCheckState = sourceState
		result.Installation.Detail = sourceDetail
		result.Warnings = append(result.Warnings, sourceChangedWarnings(sourceState)...)
		result.Warnings = append(result.Warnings, route.DryRunWarnings(facts, probe)...)
		if homeMissing {
			result.Warnings = append(result.Warnings, fmt.Sprintf(
				"the target data directory %s does not exist and a dry run did not create it; an installed "+
					"run would", home))
		}
		return result, nil
	}

	if homeMissing {
		if err := os.MkdirAll(home, 0o700); err != nil {
			return reportAfterFailure(result, verification, level, fmt.Errorf("creating %s: %w", home, err))
		}
	}
	path, mechanism, err := route.Install(ctx, session, targetInstallInput{
		Home:    home,
		Binary:  probe.Binary,
		Timeout: opts.Timeout,
		Stderr:  opts.Stderr,
	})
	if path != "" {
		result.TargetSession.Path = path
		result.Installation = InstallationReport{
			State:            InstallationStateInstalled,
			Path:             path,
			Mechanism:        mechanism,
			Created:          true,
			SourceCheckState: SourceCheckNotVerified,
		}
	}
	if err != nil {
		if errors.Is(err, ErrInstallationUnresolved) && path == "" {
			result.Installation.State = InstallationStateUnresolved
		}
		return reportAfterFailure(result, verification, level, err)
	}
	sourceState, sourceDetail, err := sourceCheckAfter(conversation, readFrom, sourceDigest)
	if err != nil {
		return reportAfterFailure(result, verification, level, err)
	}
	result.Installation.SourceCheckState = sourceState
	result.Installation.Detail = sourceDetail
	result.Warnings = append(result.Warnings, sourceChangedWarnings(sourceState)...)

	verificationInput := targetVerificationInput{
		Home:      home,
		Binary:    probe.Binary,
		SessionID: session.ID,
		Cwd:       session.Cwd,
		Path:      path,
		Directory: session.Directory,
		FileName:  session.FileName,
		Data:      session.Data,
		Timeout:   opts.Timeout,
		Stderr:    opts.Stderr,
	}
	structure, err := route.ReadBack(ctx, route.StructureRoot(home), session, cfg)
	if err != nil {
		return reportAfterFailure(result, verification, level, err)
	}
	verification.Structure = structure
	switch level {
	case VerifyNone:
		verification.Load.Detail = "verification was not requested (--verify none)"
		verification.Resume.Detail = "verification was not requested (--verify none)"
	default:
		if !probe.Found {
			verification.Load.State = VerificationStateNotVerified
			verification.Load.Detail = fmt.Sprintf(
				"%s is not on PATH, so the installed session's native load could not be verified%s",
				resumeName, probeDetailSuffix(probe))
			if level == VerifyResume {
				verification.Resume.State = VerificationStateNotVerified
				verification.Resume.Detail = verification.Load.Detail
			} else {
				verification.Resume.Detail = "not requested (--verify " + level + ")"
			}
			result.Warnings = append(result.Warnings, fmt.Sprintf(
				"the target harness was not found on PATH: the conversation is converted and installed at %s, "+
					"and its native load is unverified", path))
			break
		}
		verification.Load = route.Load(ctx, verificationInput)
		verification.Load.BinaryVersion = probe.Version
		if level == VerifyResume {
			resumeInput := verificationInput
			resumeInput.Prompt = opts.ResumePrompt
			verification.Resume = route.Resume(ctx, resumeInput)
		} else {
			verification.Resume.Detail = "not requested (--verify " + level + ")"
		}
	}
	result.Verification = verification
	result.Warnings = append(result.Warnings, structureWarnings(route, structure)...)
	if verification.Structure.State != VerificationStateVerified {
		result.Warnings = append(result.Warnings, "the installed session was not shown to hold every piece of "+
			"evidence the conversion wrote: "+verification.Structure.Detail)
	}
	return result, nil
}

func resolveAndCheckHome(route targetRoute, targetHome string) (string, bool, error) {
	home, explicitHome, err := route.ResolveHome(targetHome)
	if err != nil {
		return "", false, err
	}
	info, err := os.Stat(home)
	if err != nil {
		if !explicitHome {
			return "", false, fmt.Errorf(
				"%w at %s: pass --target-home (or set %s) to say where that harness keeps its sessions",
				ErrTargetHomeMissing, home, route.HomeEnv)
		}
		return home, true, nil
	}
	if !info.IsDir() {
		return "", false, fmt.Errorf("%w: %s is not a directory", ErrTargetHomeMissing, home)
	}
	return home, false, nil
}

func resolveContinueConfig(opts ContinueOptions) (config.Config, SourceReads, error) {
	cfg := opts.Config
	reader := resetReader(opts.Reader)
	switch {
	case cfg.AgentDirs == nil && reader != nil:
		if concrete, ok := reader.(*SourceReader); ok {
			cfg = concrete.cfg
			break
		}
		fallthrough
	case cfg.AgentDirs == nil:
		loaded, err := config.LoadReadOnly()
		if err != nil {
			return config.Config{}, nil, fmt.Errorf("reading the AgentsView configuration: %w", err)
		}
		cfg = loaded
	}
	if reader == nil {
		reader = NewSourceReader(cfg)
	}
	return cfg, reader, nil
}

// resetReader normalizes a typed-nil *SourceReader inside a SourceReads interface to nil.
func resetReader(reader SourceReads) SourceReads {
	if concrete, ok := reader.(*SourceReader); ok && concrete == nil {
		return nil
	}
	return reader
}

func readForConversion(
	ctx context.Context, reader SourceReads, cfg config.Config, ref Ref, archivePath string,
) (Conversation, string, []string, error) {
	conversation, err := reader.Read(ctx, ref)
	if err == nil {
		readFrom := conversation.Fidelity.ReadFrom
		switch readFrom {
		case transcriptRead, archiveRead:
			return conversation, readFrom, nil, nil
		}
		return Conversation{}, "", nil, fmt.Errorf(
			"the read answered a conversation whose fidelity states its provenance is %q, which this "+
				"build cannot report: a conversion reports %q (a read of the source's own bytes) or %q "+
				"(an archive projection), and presents no other provenance as one of them",
			conversation.Fidelity.ReadFrom, transcriptRead, archiveRead)
	}
	switch {
	// ErrProviderFailed covers both parse-outcome errors and I/O-level fingerprint/parse failures,
	// leaving archive fallback reachable for unreadable source files.
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrNoLocalSource), errors.Is(err, ErrProviderFailed),
		errors.Is(err, ErrPartialSource), errors.Is(err, ErrSourceDisabled):
	default:
		return Conversation{}, "", nil, err
	}
	if strings.TrimSpace(archivePath) == "" {
		return Conversation{}, "", nil, err
	}
	archive, openErr := openArchive(ctx, archivePath, cfg.AgentDirs)
	if openErr != nil {
		if errors.Is(openErr, ErrNoArchive) {
			return Conversation{}, "", nil, err
		}
		return Conversation{}, "", nil, openErr
	}
	defer archive.Close()
	archived, readErr := archive.Read(ctx, ref)
	if readErr != nil {
		// Return non-absence archive errors (ambiguous candidates, truncated lookup, query failure)
		// directly so they are not masked by the source side's ErrNotFound.
		if !errors.Is(readErr, ErrNotFound) {
			return Conversation{}, "", nil, readErr
		}
		return Conversation{}, "", nil, err
	}
	warning := fmt.Sprintf(
		"the source session was read from the archive at %s, not from its own file (%v); an archive read "+
			"is a projection, and the reported fidelity says what it could not show", archivePath, err)
	return archived, archiveRead, []string{warning}, nil
}

const resumePromptPlaceholder = "<prompt>"

// promptTerminator separates target CLI flags from the caller's prompt so a prompt starting with
// `-` (e.g. `--help`) is not parsed as an option.
const promptTerminator = "--"

const shellUnsafeCharacters = " \t\n\r'\"\\$`&|;<>()*?[]{}!~#="

func renderResumeCommand(arguments []string, environment map[string]string) string {
	names := make([]string, 0, len(environment))
	for name := range environment {
		names = append(names, name)
	}
	sort.Strings(names)
	words := make([]string, 0, len(names)+len(arguments))
	for _, name := range names {
		words = append(words, name+"="+shellQuote(environment[name]))
	}
	for _, argument := range arguments {
		words = append(words, shellQuote(argument))
	}
	return strings.Join(words, " ")
}

func renderInvocation(arguments []string, environment map[string]string, workingDir string) string {
	command := renderResumeCommand(arguments, environment)
	if strings.TrimSpace(workingDir) == "" {
		return command
	}
	return "cd " + shellQuote(workingDir) + " && " + command
}

func shellQuote(word string) string {
	if word != "" && !strings.ContainsAny(word, shellUnsafeCharacters) {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}

func probeDetailSuffix(probe harnessProbe) string {
	if strings.TrimSpace(probe.Detail) == "" {
		return ""
	}
	return " (" + probe.Detail + ")"
}
