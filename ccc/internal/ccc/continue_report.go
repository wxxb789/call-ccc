package ccc

import (
	"fmt"
	"strings"
	"time"
)

const (
	structureMethodCodex       = "the inherited AgentsView Codex reader over the installed session"
	structureMethodCodexDryRun = "the inherited AgentsView Codex reader over a throw-away copy (dry run)"
	loadMethodCodex            = "the target harness's own loader (codex app-server, thread/resume)"
	resumeMethodCodex          = "one turn in the installed session through the target harness's non-interactive resume"
	structureReaderCodex       = "Codex"

	structureMethodClaude       = "the inherited AgentsView Claude reader over the installed session"
	structureMethodClaudeDryRun = "the inherited AgentsView Claude reader over a throw-away copy (dry run)"
	loadMethodClaude            = "the target harness's own loader (claude --bare --resume, with no model " +
		"credentials in its environment, plus an unknown-id control)"
	resumeMethodClaude = "one turn in the installed session through the target harness's non-interactive " +
		"resume (claude -p --resume)"
	structureReaderClaude = "Claude Code"

	structureMethodPi       = "the inherited AgentsView Pi reader over the installed session"
	structureMethodPiDryRun = "the inherited AgentsView Pi reader over a throw-away copy (dry run)"
	loadMethodPi            = "the target harness's own loader (pi --mode rpc, get_state/get_messages, with no " +
		"model variables in its environment, plus an unknown-id control)"
	resumeMethodPi = "one turn in the installed session through the target harness's non-interactive " +
		"resume (pi -p --session)"
	structureReaderPi = "Pi"

	structureMethodOMP       = "the inherited AgentsView OMP reader over the installed session"
	structureMethodOMPDryRun = "the inherited AgentsView OMP reader over a throw-away copy (dry run)"
	loadMethodOMP            = "the target harness's own loader (omp --mode rpc, get_state/get_messages, in a " +
		"scratch data directory whose provider needs no credential, plus an unknown-id control)"
	resumeMethodOMP = "one turn in the installed session through the target harness's non-interactive " +
		"resume (omp -p --resume)"
	structureReaderOMP = "Oh My Pi"

	structureMethodOpenCode       = "the inherited AgentsView OpenCode reader over the installed session"
	structureMethodOpenCodeDryRun = "the inherited AgentsView OpenCode reader over a throw-away copy (dry run)"
	loadMethodOpenCode            = "the target harness's own reader (opencode session export, with a " +
		"scratch configuration and no model turn, plus an unknown-id control)"
	resumeMethodOpenCode = "one turn in the installed session through the target harness's " +
		"non-interactive resume (opencode run --session)"
	structureReaderOpenCode = "OpenCode"

	structureMethodDSH    = "the inherited AgentsView DeepSeek Harness reader over the installed session"
	structureMethodDSHRun = "the inherited AgentsView DeepSeek Harness reader over a throw-away copy (dry run)"
	loadMethodDSH         = "the target harness's own loader (dsh --profile acp, session/resume, with no " +
		"model variables in its environment, plus an unknown-id control)"
	resumeMethodDSH = "one turn in the installed session through the target harness's ACP interface " +
		"(dsh --profile acp, session/resume then session/prompt)"
	structureReaderDSH = "DeepSeek Harness"

	structureMethodCopilot       = "the inherited AgentsView Copilot CLI reader over the installed session"
	structureMethodCopilotDryRun = "the inherited AgentsView Copilot CLI reader over a throw-away copy " +
		"(dry run)"
	loadMethodCopilot = "the target harness's own ACP loader (copilot --acp, session/load, with no " +
		"credentials in its environment, plus an unknown-id control)"
	resumeMethodCopilot = "one turn in the installed session through the target harness's " +
		"non-interactive resume (copilot --resume -p)"
	structureReaderCopilot = "GitHub Copilot CLI"
)

// FormatLimit states a permanent capability gap of the target format (carrying no per-run count).
type FormatLimit struct {
	Category string `json:"category"`
	Detail   string `json:"detail"`
}

type ConversionReport struct {
	State          string                 `json:"state"`
	Format         string                 `json:"format"`
	ReadFrom       string                 `json:"read_from"`
	DryRun         bool                   `json:"dry_run"`
	Carried        Carried                `json:"carried"`
	Losses         []Loss                 `json:"losses"`
	SourceFidelity Fidelity               `json:"source_fidelity"`
	Selection      *SelectionReport       `json:"selection,omitempty"`
	Dispositions   []SelectionDisposition `json:"record_dispositions,omitempty"`
	Compaction     *CompactionReport      `json:"compaction,omitempty"`
	Summary        *SummaryReport         `json:"summary,omitempty"`
	Redaction      *RedactionReport       `json:"redaction,omitempty"`
	Reasoning      *ReasoningReport       `json:"reasoning,omitempty"`
}

type SelectionDisposition struct {
	Position    int      `json:"position"`
	Ordinal     int      `json:"ordinal"`
	Requirement string   `json:"requirement,omitempty"`
	Planned     string   `json:"planned"`
	Disposition string   `json:"disposition"`
	PulledBy    int      `json:"pulled_by"`
	Items       int      `json:"items"`
	Lost        []string `json:"lost,omitempty"`
	Compaction  string   `json:"compaction,omitempty"`
	Summary     string   `json:"summary,omitempty"`
	Redaction   string   `json:"redaction,omitempty"`
	Reasoning   string   `json:"reasoning,omitempty"`
}

type TargetReport struct {
	Provider            string            `json:"provider"`
	Format              string            `json:"format"`
	FormatLimits        []FormatLimit     `json:"format_limits"`
	Home                string            `json:"home"`
	Binary              string            `json:"binary,omitempty"`
	BinaryFound         bool              `json:"binary_found"`
	BinaryVersion       string            `json:"binary_version,omitempty"`
	BinaryDetail        string            `json:"binary_detail,omitempty"`
	SessionID           string            `json:"session_id"`
	FileName            string            `json:"file_name,omitempty"`
	Path                string            `json:"path,omitempty"`
	Cwd                 string            `json:"cwd,omitempty"`
	StartedAt           time.Time         `json:"started_at,omitempty"`
	CLIVersion          string            `json:"cli_version"`
	CLIVersionSource    string            `json:"cli_version_source"`
	ModelProvider       string            `json:"model_provider,omitempty"`
	ProviderSource      string            `json:"model_provider_source,omitempty"`
	ProviderDetail      string            `json:"model_provider_detail,omitempty"`
	Model               string            `json:"model,omitempty"`
	ResumeArguments     []string          `json:"resume_arguments"`
	ExecResumeArguments []string          `json:"exec_resume_arguments"`
	ResumeEnvironment   map[string]string `json:"resume_environment"`
	ResumeCommand       string            `json:"resume_command"`
	ExecResumeCommand   string            `json:"exec_resume_command"`
}

type InstallationReport struct {
	State            string `json:"state"`
	Path             string `json:"path,omitempty"`
	Mechanism        string `json:"mechanism,omitempty"`
	Created          bool   `json:"created"`
	SourceCheckState string `json:"source_check_state"`
	Detail           string `json:"detail,omitempty"`
}

type VerificationReport struct {
	Structure StructureVerification `json:"structure"`
	Load      LoadVerification      `json:"load"`
	Resume    ResumeVerification    `json:"resume"`
}

type ContinueResult struct {
	Ref           Ref                `json:"ref"`
	Target        string             `json:"target"`
	Source        *SessionReport     `json:"source,omitempty"`
	Conversion    ConversionReport   `json:"conversion"`
	TargetSession TargetReport       `json:"target_session"`
	Installation  InstallationReport `json:"installation"`
	Verification  VerificationReport `json:"verification"`
	Warnings      []string           `json:"warnings,omitempty"`
}

// conversionSourceReport strips FirstUserMessage so conversion status reports never leak prompt
// text by default while `inspect` keeps its preview.
func conversionSourceReport(conversation Conversation) SessionReport {
	report := reportFrom(conversation)
	report.FirstUserMessage = ""
	return report
}

func structureWarnings(route targetRoute, structure StructureVerification) []string {
	if structure.State != VerificationStateVerified || structure.NotReadBackVerbatim == 0 {
		return nil
	}
	return []string{fmt.Sprintf("the installed session holds %d written message(s) the inherited %s "+
		"reader does not read their own text for (verification.not_read_back_verbatim): their dialogue "+
		"records are in the file, so the conversion carried them and the reader's own projection of the "+
		"file is what the read-back shows instead", structure.NotReadBackVerbatim, route.StructureReader)}
}

func hasAnswer(state, detail string) bool {
	return state == VerificationStateVerified || strings.TrimSpace(detail) != ""
}

// reportAfterFailure preserves completed conversion/installation facts and marks only unanswered
// verification checks as stopped before running.
func reportAfterFailure(
	result ContinueResult, verification VerificationReport, level string, err error,
) (ContinueResult, error) {
	reason := "the run stopped before this check ran: " + err.Error()
	if !hasAnswer(verification.Structure.State, verification.Structure.Detail) {
		verification.Structure.State = VerificationStateNotVerified
		verification.Structure.Detail = reason
	}
	if !hasAnswer(verification.Load.State, verification.Load.Detail) {
		if level == VerifyNone {
			verification.Load.Detail = "verification was not requested (--verify none)"
		} else {
			verification.Load.State = VerificationStateNotVerified
			verification.Load.Detail = reason
		}
	}
	if !hasAnswer(verification.Resume.State, verification.Resume.Detail) {
		switch {
		case level == VerifyResume:
			verification.Resume.State = VerificationStateNotVerified
			verification.Resume.Detail = reason
		case level == VerifyNone:
			verification.Resume.Detail = "verification was not requested (--verify none)"
		default:
			verification.Resume.Detail = "not requested (--verify " + level + ")"
		}
	}
	result.Verification = verification
	if result.Installation.SourceCheckState == SourceCheckNotVerified && result.Installation.Detail == "" {
		result.Installation.Detail = reason
	}
	result.Warnings = append(result.Warnings, "the run stopped after the conversion: "+err.Error())
	return result, err
}
