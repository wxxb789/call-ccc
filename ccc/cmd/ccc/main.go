// Command ccc inspects an existing agent session through the AgentsView source-side implementation
// this repository carries unmodified.
//
// It is a thin shell over go.kenn.io/agentsview/ccc/internal/ccc: argument handling and presentation
// only, so the same capability is available to a caller that embeds the core (and to the parity
// oracle, which calls it directly).
//
//	ccc inspect <provider>:<session-id-or-path> [--json] [--data-dir DIR]
//	ccc help
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"go.kenn.io/agentsview/ccc/internal/ccc"
	"go.kenn.io/agentsview/internal/config"
	"go.kenn.io/agentsview/internal/stringutil"
)

const usage = `ccc — continue one agent session in another, through AgentsView's own reader

usage:
  ccc continue <provider>:<session-id-or-path> --to codex|claude|pi|omp|opencode|dsh [options]
  ccc inspect <provider>:<session-id-or-path> [--json] [--data-dir DIR]
  ccc help

  <provider> is the provider identifier AgentsView uses for the agent that wrote the session
  (for example claude, codex), or a stored agent label such a provider writes when it has no
  identifier of its own (freebuff, which the Codebuff provider records). The identifier after it is
  the provider's own session id, or the path to the session's source file -- absolute, or relative to
  one of that provider's configured source roots. An id may carry a host (host~<id>): that is a
  session synced from another machine, which has no source file here, so only an archive can answer
  it. A provider's own root is what its discovery reads: the environment variable that names it
  (CLAUDE_PROJECTS_DIR, CODEX_SESSIONS_DIR, PI_DIR, OPENCODE_DIR, …), else the same key in the
  AgentsView configuration (claude_project_dirs, codex_sessions_dirs, pi_dirs, opencode_dirs, …),
  else that provider's default directory. An OpenCode session is a row inside that harness's own store
  (<root>/opencode.db), which only the harness writes: an OpenCode source is read from the store as it
  stands, and the OpenCode target's installation is that harness's own importer.

  vscode-copilot names a VS Code chat session (workspaceStorage/<hash>/chatSessions/<uuid>.json, or the
  JSONL operation log the editor grows beside it, and the globalStorage windows), read by the inherited
  AgentsView provider. It is a different source from the GitHub Copilot CLI (copilot) and Visual Studio
  Copilot (visualstudio-copilot). VS Code is a source only: this build writes no chat session back into
  the editor, so the target is always another harness.

  visualstudio-copilot names a Visual Studio Copilot conversation recorded as OpenTelemetry spans: a
  *_VSGitHubCopilot_traces.jsonl file under the provider's trace directory, read by the inherited
  AgentsView provider. The conversation is what the spans record -- gen_ai.input.messages and
  gen_ai.output.messages, and each execute_tool span's own call and result. A trace that records only
  usage or telemetry (token counts and a model id, no prompt or response) holds no transferable
  conversation, and a run says so instead of presenting the counts as history. It is a different source
  from VS Code Copilot (vscode-copilot) and the GitHub Copilot CLI (copilot). Visual Studio is a source
  only: this build writes no Visual Studio-native session.

  continue reads that session through the inherited AgentsView reader, writes it as a NEW native
  session of the target harness, installs it where that harness keeps its sessions, and reports the
  target's own session id and resume command. It never changes the source session and never replaces
  an existing target session. The common invocations are:
      ccc continue claude:9f2c1d47-9c3a-4f8f-9a4a-7b1e5c2d6f10 --to codex   # Claude Code → Codex
      ccc continue codex:0c8e5f21-6f24-4a57-9d59-0d1a51b4c8e3 --to claude  # Codex → Claude Code
      ccc continue pi:01a1c335-7098-71c2-a91b-b5295c0464f5 --to claude      # Pi → Claude Code
      ccc continue claude:9f2c1d47-9c3a-4f8f-9a4a-7b1e5c2d6f10 --to pi      # Claude Code → Pi
      ccc continue omp:01a1eb89-363f-7049-85cc-33c574dc5183 --to claude    # Oh My Pi → Claude Code
      ccc continue claude:9f2c1d47-9c3a-4f8f-9a4a-7b1e5c2d6f10 --to omp     # Claude Code → Oh My Pi
      ccc continue claude:9f2c1d47-9c3a-4f8f-9a4a-7b1e5c2d6f10 --to opencode # Claude Code → OpenCode
      ccc continue opencode:ses_5f2a1c47d9e34b6a8f0c1d2e3b4a5c6d --to codex # OpenCode → Codex (its store)
      ccc continue deepseek-harness:01a1c340-9b1e-7c42-8f6a-3d2e5c7b9a10 --to codex # DeepSeek Harness → Codex
      ccc continue claude:9f2c1d47-9c3a-4f8f-9a4a-7b1e5c2d6f10 --to dsh  # Claude Code → DeepSeek Harness
      ccc continue vscode-copilot:aa11bb22-cc33-4dd4-ee55-ff6677889900 --to codex # VS Code Copilot → Codex
      ccc continue visualstudio-copilot:7f3a9c21-5d64-4e18-9b07-2c6d8a4f1e35 --to codex # Visual Studio Copilot → Codex
  and the result says which command resumes it (for Codex: CODEX_HOME=<dir> codex resume <session-id>;
  for Claude Code: cd <dir> && CLAUDE_CONFIG_DIR=<dir> claude --resume <session-id>; for Pi:
  cd <dir> && PI_CODING_AGENT_DIR=<dir> pi --session <session-id>; for Oh My Pi:
  cd <dir> && PI_CODING_AGENT_DIR=<dir> omp --resume <session-id>; for OpenCode:
  cd <dir> && XDG_DATA_HOME=<data root> opencode run --standalone --session <session-id>; for DeepSeek
  Harness: cd <dir> && DSH_HOME=<dir> dsh --profile acp — Claude Code
  and Pi find a session through the directory they are run from, while Oh My Pi resolves an id from any
  directory and refuses one whose recorded directory it cannot find, and OpenCode resolves an id from
  any directory but refuses one whose recorded directory it cannot find), naming the data directory the
  session was installed into as well as the session itself. A Pi resume command names no provider and no model: a Pi session
  binds none for itself, and a provider label the source recorded is a source-side name the target home
  need not define. An Oh My Pi command names neither either, for the same reason -- but the session it
  was installed as records the *target home's* own model, asked of that harness, because its loader
  restores a session's model when it opens one and refuses a session recording a model the home cannot
  resolve. DeepSeek Harness has no resume flag in the profiles it ships: its native resume is the ACP
  interface its printed command starts (session/resume, then session/prompt), and the report's format
  limits say so.
  A Codex rollout records a session working directory, and Codex's own loader reads a metadata record
  without one as no session metadata at all. A source that recorded none (a VS Code chat session records
  a workspace name, not a directory; a Visual Studio Copilot trace records no directory) is written with
  this command's own working directory, and the conversion reports it (session_cwd) as the conversion's
  observation rather than the source's.

  A conversion is a snapshot of the source at one moment: it reads the source as it is and writes a new
  session, so converting the same source again after it has grown writes another new session -- never a
  merge into one that an agent may already have continued, and never a rewrite of the source. The result
  names the boundary each snapshot covers (the source file's sha256 and size, whether the file is still the
  size the read's own snapshot recorded -- a size match, which is what a size can show -- and, for a source
  whose records are the lines a harness appends, where its last line-feed-terminated record ends), so two
  continuations of one growing session can be told apart and the newer one chosen. A file that ends without
  a line feed holds a record the source may still be writing: the 'records:' line and the run's warnings
  state those bytes, and leave what the read made of them to the read's own fidelity, so nothing the read
  did not read is presented as history. A source whose own bytes are a compressed container of the records
  -- Codex reads its compressed rollouts -- is reported by its bytes and digest with no record offset claimed
  for them, because no offset into such a file is a record boundary.

  inspect reports the session's identity, agent, source and conversation shape. It reads the
  source session through the provider's own reader and, when an archive is present, says what the
  archive holds for the same session. It never writes: the source session and any archive are read
  only.

continuation options:
  --to NAME          target harness to write (codex, claude, pi, omp, opencode, dsh)
  --json             write the result as one JSON object on stdout (diagnostics stay on stderr)
  --dry-run          convert and verify without writing anything into the target's data directory
  --select SPEC      carry only the records an ordinal specification names (claude:… --to codex,
                     claude:… --to pi, claude:… --to omp, claude:… --to opencode and
                     codex:… --to claude: the five routes with a selection lowering, from goals 0009d,
                     0018, 0019, 0020 and 0021). SPEC names the ordinal values the read supplied, as
                     regions like 0-5,9,12-. A recorded tool call and the result that answers it cross
                     together;
                     the report states the space, every carried and excluded record and each record's
                     disposition. A record the route cannot carry truthfully refuses the whole
                     selection before installation. The flag is refused by name on every other pair.
  --strict-selection the strict arm of --select: a specification that splits a recorded call from its
                     recorded result is refused by name instead of the counterpart being carried. It
                     needs --select and is refused on the same pairs as --select.
  --compact POLICY   compact eligible carried records deterministically: light (noise reduction) or
                     dense (structural condensation). The transform is offline, deterministic and
                     strictly opt-in; each changed value carries a [ccc:compacted …] provenance marker
                     (a condensed tool-call argument is a [_ccc_compacted …] JSON object) and is
                     audited in the report. Accepted on the same five pairs as --select.
  --compact-regions SPEC  ordinal regions eligible for compaction (the --select grammar: 0-5,9,12-);
                     omitted means every carried, non-protected record. Needs --compact.
  --protect SPEC     ordinal regions preserved verbatim. Needs --compact.
  --protect-recent N protect the last N carried records verbatim (default 2; 0 disables). Needs
                     --compact.
  --compact-max-bytes N  byte threshold for deterministic output truncation (at least 64; overrides
                     the policy's default). Needs --compact.
  --target-home DIR  that harness's data directory (codex: $CODEX_HOME, else ~/.codex; claude:
                     $CLAUDE_CONFIG_DIR, else ~/.claude; pi: $PI_CODING_AGENT_DIR, else ~/.pi/agent;
                     omp: $PI_CODING_AGENT_DIR, else ~/.omp/agent; opencode: $XDG_DATA_HOME/opencode,
                     else ~/.local/share/opencode; dsh: $DSH_HOME, else ~/.dsh), and a directory whose
                     base name is not opencode is
                     read as the XDG data root whose opencode directory holds the harness's sessions
  --target-binary P  that harness's executable (default: codex, claude, pi, omp, opencode or dsh, on PATH). The Claude Code
                     resume commands name the path the probe found for it -- the program this run asked
                     and verified -- else the spelling given here, where a spelling that names a path is
                     resolved against this directory, because that invocation runs from the session's
                     own working directory and a shell there would search its own PATH for a bare name.
                     A Pi or Oh My Pi command names the path the probe found for the same reason (each
                     changes into the session's working directory too). The Codex commands keep the
                     spelling given here (or codex): that invocation stays in the caller's own directory,
                     so a bare name is the caller's own PATH lookup. An OpenCode command names the path
                     the probe found too, for the same reason as Pi's and Oh My Pi's -- and because that
                     target's installation is the harness's own importer, so the run cannot report an
                     installation without the program itself. A DeepSeek Harness command names the
                     probed path too: it starts that program in the session's own working directory.
  --data-dir DIR     read the AgentsView archive in DIR (%s/sessions.db) when the source file itself
                     cannot answer the reference
  --verify LEVEL     none, load (default) or resume: load asks the target harness's own loader to
                     open the installed session offline (Codex: its app server; Claude Code: the
                     harness with --bare and no model credentials in its environment, plus an
                     unknown-id control; Pi: the harness in its own RPC mode, asked for the session
                     state and messages, plus an unknown-id control; Oh My Pi: the harness in its own
                     RPC mode with --resume, asked for the session state and messages, plus an
                     unknown-id control; OpenCode: its own reader, the 'session export' command, with a
                     scratch configuration and no model turn, plus an unknown-id control; DeepSeek
                     Harness: its ACP profile's session/resume request against a throw-away copy, with
                     no model variables in its environment and an unknown-id control); resume runs
                     one real turn in it and needs --resume-prompt
  --resume-prompt T  the turn --verify resume runs; call/ccc never writes a prompt of its own into a
                     session

inspection options:
  --json             write the inspection as one JSON object on stdout (diagnostics stay on stderr)
  --data-dir DIR     read the archive in DIR (%s/sessions.db) instead of the configured data directory

exit codes:
  0  the session was found and reported, the conversion was written and the verification that was
     asked for either passed or could not run: the target harness is not installed, or a dry run
     installed nothing for it to load
  1  nothing was found, the reference was ambiguous, the conversion or installation failed, or a
     requested verification ran and failed
  2  the command line could not be understood
`

const (
	exitOK      = 0
	exitFailure = 1
	exitUsage   = 2
)

// inspectUsage is the one-line usage `ccc inspect` prints for `-h`, for a usage error and for a
// missing operand: the flag package's help request and a malformed command line get the same text,
// and only the stream and the exit code tell them apart.
const inspectUsage = "usage: ccc inspect <provider>:<session-id-or-path> [--json] [--data-dir DIR]\n"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintf(stderr, usage, defaultDataDirLabel(), defaultDataDirLabel())
		return exitUsage
	}
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Fprintf(stdout, usage, defaultDataDirLabel(), defaultDataDirLabel())
		return exitOK
	case "inspect":
		return runInspect(args[1:], stdout, stderr)
	case "continue":
		return runContinue(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "ccc: unknown command %q\n\n", args[0])
		fmt.Fprintf(stderr, usage, defaultDataDirLabel(), defaultDataDirLabel())
		return exitUsage
	}
}

func runInspect(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("inspect", flag.ContinueOnError)
	asJSON := flags.Bool("json", false, "write the inspection as JSON")
	dataDir := flags.String("data-dir", "", "data directory whose sessions.db is consulted")
	operands, code, handled := parseCommandLine(flags, inspectUsage, args, stdout, stderr)
	if handled {
		return code
	}
	if len(operands) != 1 {
		fmt.Fprint(stderr, inspectUsage)
		return exitUsage
	}
	ref, err := parseRef(operands[0])
	if err != nil {
		fmt.Fprintf(stderr, "ccc: %v\n", err)
		return exitUsage
	}

	cfg, err := readConfiguration(*dataDir)
	if err != nil {
		fmt.Fprintf(stderr, "ccc: %v\n", err)
		return exitFailure
	}

	reader := ccc.NewSourceReader(cfg)
	inspection, err := ccc.Inspect(context.Background(), ccc.InspectOptions{
		Ref:         ref,
		Config:      cfg,
		Reader:      reader,
		ArchivePath: cfg.DBPath,
	})
	if err != nil {
		var ambiguous *ccc.AmbiguousError
		if errors.As(err, &ambiguous) {
			fmt.Fprintf(stderr, "ccc: %v\n", err)
			fmt.Fprintf(stderr, "ccc: pass one of those session ids instead of a guess\n")
			return exitFailure
		}
		fmt.Fprintf(stderr, "ccc: %v\n", err)
		return exitFailure
	}
	if inspection.Source == nil && inspection.Archive == nil {
		// Neither side answered the reference. The inspection's warnings say why -- a provider that
		// failed operationally, a session recorded on another machine, an archive that is not there --
		// and dropping them would report a provider failure as an absent session. They go to stderr
		// with the failure they explain; stdout carries a result, and there is none.
		for _, warning := range inspection.Warnings {
			fmt.Fprintf(stderr, "ccc: %s\n", oneLine(warning))
		}
		fmt.Fprintf(stderr, "ccc: no session found for %s:%s (providers: %s)\n",
			ref.Provider, ref.ID, strings.Join(reader.Providers(), ", "))
		return exitFailure
	}

	if *asJSON {
		if !writeJSONDocument(stdout, stderr, inspectDocument{
			UpstreamRevision: upstreamRevision,
			Inspection:       inspection,
		}, "inspection") {
			return exitFailure
		}
		return exitOK
	}
	writeHuman(stdout, inspection)
	return exitOK
}

// inspectDocument is the JSON document `inspect --json` writes: the inspection the core produced,
// plus the carried AgentsView revision this binary was built from. The embedded struct keeps the
// core's fields at the top level, so a consumer reads `source`, `archive` and `warnings` directly.
type inspectDocument struct {
	UpstreamRevision string `json:"upstream_revision"`
	ccc.Inspection
}

// parseCommandLine fills a command's flag set from args and answers its operands.
//
// The flag package writes both its errors and a requested help text to one stream. They are not the
// same thing to a caller -- a usage request is not a command line that could not be understood -- so
// its output is buffered here and routed once the parse has answered. handled is false when the command
// line was answered while parsing (the help text printed to stdout for a request, or the flag error to
// stderr) and the caller returns exitCode; otherwise the operands are splitFlags' answer, and the flag
// set holds what was parsed.
func parseCommandLine(
	flags *flag.FlagSet, usage string, args []string, stdout, stderr io.Writer,
) (operands []string, exitCode int, handled bool) {
	var flagOutput bytes.Buffer
	flags.SetOutput(&flagOutput)
	flags.Usage = func() {
		fmt.Fprint(flags.Output(), usage)
	}
	flagArgs, operands, err := splitFlags(args)
	if err != nil {
		fmt.Fprintf(stderr, "ccc: %v\n", err)
		return nil, exitUsage, true
	}
	if err := flags.Parse(flagArgs); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(stdout, flagOutput.String())
			return nil, exitOK, true
		}
		fmt.Fprint(stderr, flagOutput.String())
		return nil, exitUsage, true
	}
	return operands, exitOK, false
}

// readConfiguration answers the inherited configuration, with the command's --data-dir override
// applied: an override points both the data directory and the archive path at it.
func readConfiguration(dataDir string) (config.Config, error) {
	cfg, err := config.LoadReadOnly()
	if err != nil {
		return config.Config{}, fmt.Errorf("reading the AgentsView configuration: %w", err)
	}
	if dataDir != "" {
		cfg.DataDir = dataDir
		cfg.DBPath = filepath.Join(dataDir, "sessions.db")
	}
	return cfg, nil
}

// writeJSONDocument writes one command's result: one indented JSON object on stdout, with a write
// failure reported on stderr, because the result that failed to write is not a result.
func writeJSONDocument(stdout, stderr io.Writer, document any, what string) bool {
	encoder := json.NewEncoder(stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(document); err != nil {
		fmt.Fprintf(stderr, "ccc: writing the %s: %v\n", what, err)
		return false
	}
	return true
}

// writeCarried is the footer both commands' human output ends with: the AgentsView revision this binary
// carries unmodified.
func writeCarried(out io.Writer) {
	fmt.Fprintf(out, "  carried:      AgentsView %s, unmodified (scripts/upstream-parity.py)\n", upstreamRevision)
}

// splitFlags separates options from operands wherever they appear.
//
// Go's flag package stops at the first operand, so `ccc inspect claude:<id> --json` would treat
// `--json` as an operand; an inspection is read by people and agents who write the reference first.
// A value-taking option keeps consuming the next argument, `--` ends the options, and everything
// else is an operand.
func splitFlags(args []string) (optionArgs, operands []string, err error) {
	for index := 0; index < len(args); index++ {
		arg := args[index]
		switch {
		case arg == "--":
			return optionArgs, append(operands, args[index+1:]...), nil
		case arg == "-" || !strings.HasPrefix(arg, "-"):
			operands = append(operands, arg)
		default:
			name := strings.TrimLeft(arg, "-")
			if strings.Contains(name, "=") || name == "h" || name == "help" {
				optionArgs = append(optionArgs, arg)
				continue
			}
			if takesValue(name) {
				if index+1 >= len(args) {
					return nil, nil, fmt.Errorf("--%s needs a value", name)
				}
				optionArgs = append(optionArgs, arg, args[index+1])
				index++
				continue
			}
			optionArgs = append(optionArgs, arg)
		}
	}
	return optionArgs, operands, nil
}

// takesValue answers which options consume the following argument. The list is explicit so that a
// misspelled option is refused by the flag set instead of swallowing the reference.
func takesValue(name string) bool {
	switch name {
	case "data-dir", "to", "select", "compact", "compact-regions", "protect", "protect-recent",
		"compact-max-bytes", "target-home", "target-binary", "verify", "resume-prompt":
		return true
	default:
		return false
	}
}

// parseRef splits a `<provider>:<id-or-path>` reference. The provider is required: guessing one from
// an id or a path would silently pick a reader for the wrong format. What counts as a provider name is
// the core's answer (ccc.KnownProvider), not a registry lookup here: a stored agent label such as
// `freebuff` -- the identity the Codebuff provider records and the archive reports for its free-tier
// sessions -- is one a caller may write, and refusing it here would leave the CLI unable to name the
// session an archive hands back.
func parseRef(operand string) (ccc.Ref, error) {
	provider, id, found := strings.Cut(operand, ":")
	if !found || provider == "" || id == "" {
		return ccc.Ref{}, fmt.Errorf(
			"reference %q is not <provider>:<session-id-or-path> (for example claude:9f2c1d47-...)", operand)
	}
	if !ccc.KnownProvider(provider) {
		return ccc.Ref{}, fmt.Errorf("unknown provider %q", provider)
	}
	return ccc.Ref{Provider: provider, ID: id}, nil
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

// continueUsage is the usage `ccc continue` prints for `-h`, for a usage error and for a missing
// operand.
const continueUsage = "usage: ccc continue <provider>:<session-id-or-path> --to codex|claude|pi|omp|opencode|dsh [--json] [--dry-run]\n" +
	"                         [--select SPEC] [--strict-selection]\n" +
	"                         [--compact light|dense] [--compact-regions SPEC] [--protect SPEC]\n" +
	"                         [--protect-recent N] [--compact-max-bytes N]\n" +
	"                         [--target-home DIR] [--target-binary PATH] [--data-dir DIR]\n" +
	"                         [--verify none|load|resume] [--resume-prompt TEXT]\n" +
	"                         (--select and --strict-selection are performed on the pairs with a lowering,\n" +
	"                         claude:… --to codex (goal 0009d), claude:… --to pi (goal 0018),\n" +
	"                         claude:… --to omp (goal 0019), claude:… --to opencode (goal 0020) and\n" +
	"                         codex:… --to claude (goal 0021), and are refused by name on every other\n" +
	"                         pair;\n" +
	"                         --strict-selection needs\n" +
	"                         --select;\n" +
	"                         --compact, --compact-regions, --protect, --protect-recent and\n" +
	"                         --compact-max-bytes are performed on the same five pairs and are refused\n" +
	"                         by name on every other pair)\n"

func runContinue(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("continue", flag.ContinueOnError)
	asJSON := flags.Bool("json", false, "write the result as JSON")
	dryRun := flags.Bool("dry-run", false, "convert without installing")
	target := flags.String("to", "", "target harness to write (codex, claude, pi, omp, opencode, dsh)")
	selectFlag := flags.String("select", "", "ordinal regions a selection will name (claude → codex/pi/omp/opencode, codex → claude)")
	strictSelection := flags.Bool("strict-selection", false, "the strict arm of a selection")
	compactFlag := flags.String("compact", "", "compact eligible records deterministically: light or dense")
	compactRegions := flags.String("compact-regions", "", "ordinal regions eligible for compaction")
	protect := flags.String("protect", "", "ordinal regions preserved verbatim")
	protectRecent := flags.Int("protect-recent", 0, "protect the last N carried records (default 2)")
	compactMaxBytes := flags.Int("compact-max-bytes", 0, "byte threshold for deterministic truncation (>= 64)")
	targetHome := flags.String("target-home", "", "the target harness's data directory")
	targetBinary := flags.String("target-binary", "", "the target harness's executable")
	dataDir := flags.String("data-dir", "", "data directory whose sessions.db is consulted")
	verify := flags.String("verify", ccc.VerifyLoad, "verification level: none, load or resume")
	resumePrompt := flags.String("resume-prompt", "", "the turn a resume verification runs")
	operands, code, handled := parseCommandLine(flags, continueUsage, args, stdout, stderr)
	if handled {
		return code
	}
	if len(operands) != 1 {
		fmt.Fprint(stderr, continueUsage)
		return exitUsage
	}
	// The flags' presence is tracked separately from their values, so an empty or false spelling is
	// answered as the flag's presence rather than read as its absence.
	selectionSupplied, strictSupplied := false, false
	compactSupplied, compactRegionsSupplied, protectSupplied := false, false, false
	protectRecentSupplied, compactMaxBytesSupplied := false, false
	flags.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "select":
			selectionSupplied = true
		case "strict-selection":
			strictSupplied = true
		case "compact":
			compactSupplied = true
		case "compact-regions":
			compactRegionsSupplied = true
		case "protect":
			protectSupplied = true
		case "protect-recent":
			protectRecentSupplied = true
		case "compact-max-bytes":
			compactMaxBytesSupplied = true
		}
	})
	if strings.TrimSpace(*target) == "" {
		fmt.Fprint(stderr, continueUsage)
		fmt.Fprintf(stderr, "ccc: --to names the target harness (%s)\n", strings.Join(ccc.Targets(), ", "))
		return exitUsage
	}
	if !writesTarget(strings.TrimSpace(*target)) {
		fmt.Fprintf(stderr, "ccc: this build writes %s, not %q\n", strings.Join(ccc.Targets(), ", "), *target)
		return exitUsage
	}
	ref, err := parseRef(operands[0])
	if err != nil {
		fmt.Fprintf(stderr, "ccc: %v\n", err)
		return exitUsage
	}

	options := ccc.ContinueOptions{
		Ref:          ref,
		Target:       *target,
		TargetHome:   *targetHome,
		TargetBinary: *targetBinary,
		WorkingDir:   processWorkingDir(),
		DryRun:       *dryRun,
		Verify:       *verify,
		ResumePrompt: *resumePrompt,
		Stderr:       stderr,
	}
	if selectionSupplied {
		options.Selection = selectFlag
	}
	if strictSupplied {
		options.StrictSelection = strictSelection
	}
	if compactSupplied {
		options.Compact = compactFlag
	}
	if compactRegionsSupplied {
		options.CompactRegions = compactRegions
	}
	if protectSupplied {
		options.Protect = protect
	}
	if protectRecentSupplied {
		options.ProtectRecent = protectRecent
	}
	if compactMaxBytesSupplied {
		options.CompactMaxBytes = compactMaxBytes
	}
	// The selection request is answered before the configuration is loaded and before the verification
	// options: a configuration that cannot be read, or a missing resume prompt, must not mask a selection
	// this build will not run (Q-0009b-06). The core asks the same question again, identically, before it
	// resolves a home or opens anything.
	if err := ccc.CheckSelectionRequest(options); err != nil {
		fmt.Fprintf(stderr, "ccc: %v\n", err)
		if ccc.IsSelectionRefusal(err) {
			return exitUsage
		}
		return exitFailure
	}
	if err := ccc.CheckCompactionRequest(options); err != nil {
		fmt.Fprintf(stderr, "ccc: %v\n", err)
		if ccc.IsCompactionRefusal(err) {
			return exitUsage
		}
		return exitFailure
	}
	// The core owns the wording of a refused verification request, so a caller driving the CLI and one
	// embedding the core get the same sentence for the same mistake; the level itself is passed on as
	// it was written (the core normalizes it when it resolves the level).
	if err := ccc.CheckVerifyOptions(*verify, *resumePrompt); err != nil {
		fmt.Fprintf(stderr, "ccc: %v\n", err)
		return exitUsage
	}

	cfg, err := readConfiguration(*dataDir)
	if err != nil {
		fmt.Fprintf(stderr, "ccc: %v\n", err)
		return exitFailure
	}
	options.Config, options.Reader, options.ArchivePath = cfg, newContinueReader(cfg), cfg.DBPath

	result, err := continueRun(context.Background(), options)
	if err != nil {
		// A run that failed after the conversion is not a run without an answer: the report it came back
		// with carries what completed — once the session is published, the identity it can be resumed by
		// — so it is written before the failure is named, and the run still fails. A failure before that
		// point has no report, and the error is the whole answer.
		if result.Conversion.State == ccc.ConversionStateConverted {
			if !writeContinueReport(stdout, stderr, result, *asJSON) {
				return exitFailure
			}
			writeWarnings(stderr, result.Warnings)
		} else if errors.Is(err, ccc.ErrNoTransferableConversation) && *asJSON {
			// A source that holds no conversation is an answer, not an absence: a JSON caller reads
			// the state from a document instead of scraping the stderr line below. The else keeps
			// stdout to one document even when a conversion above was reported.
			if !writeJSONDocument(stdout, stderr, continueRefusal{
				UpstreamRevision: upstreamRevision,
				Provider:         ref.Provider,
				SessionID:        ref.ID,
				State:            noTransferableConversationState,
				Detail:           err.Error(),
			}, "refusal") {
				return exitFailure
			}
		}
		fmt.Fprintf(stderr, "ccc: %v\n", err)
		if ccc.IsSelectionRefusal(err) || ccc.IsCompactionRefusal(err) {
			return exitUsage
		}
		return exitFailure
	}

	if !writeContinueReport(stdout, stderr, result, *asJSON) {
		return exitFailure
	}

	if code := continuationExit(result); code != exitOK {
		writeWarnings(stderr, result.Warnings)
		return code
	}
	return exitOK
}

// writesTarget answers whether --to named a target this build writes, case-insensitively. It asks the
// core's own list rather than repeating it, so the CLI cannot accept a target the engine refuses.
func writesTarget(target string) bool {
	for _, name := range ccc.Targets() {
		if strings.EqualFold(target, name) {
			return true
		}
	}
	return false
}

// continueRun is ccc.Continue, named so the CLI's own rule for a failure that still carries a report can
// be exercised on its own: the seam is the test's, the rule is the CLI's (a failure that comes back
// beside a report still writes the report, and still fails the run), and the default is the real
// conversion.
var continueRun = ccc.Continue

// processWorkingDir is the directory this command runs from: a target format that records a session
// working directory the source never recorded records this one. It is a seam so a case can pin the
// directory instead of depending on where the test binary happens to run.
var processWorkingDir = func() string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	return dir
}

// newContinueReader builds the reader a continue run reads sources through. It is a package-level seam
// so a case can observe that a refused command line opens no source (the selection refusal's
// zero-reader-call assertion); the default is the real reader.
var newContinueReader = func(cfg config.Config) ccc.SourceReads { return ccc.NewSourceReader(cfg) }

// writeContinueReport writes one conversion report in the shape the caller asked for, and answers whether
// it was written.
func writeContinueReport(stdout, stderr io.Writer, result ccc.ContinueResult, asJSON bool) bool {
	if !asJSON {
		writeContinuation(stdout, result)
		return true
	}
	return writeJSONDocument(stdout, stderr, continueDocument{
		UpstreamRevision: upstreamRevision,
		ContinueResult:   result,
	}, "result")
}

// writeWarnings names a report's warnings on stderr: a caller reading only the exit code, or only the
// human block's head, must not have to infer them.
func writeWarnings(stderr io.Writer, warnings []string) {
	for _, warning := range warnings {
		fmt.Fprintf(stderr, "ccc: %s\n", oneLine(warning))
	}
}

// continuationExit decides the run's exit code from the three states. A verification that could not run
// because the target harness is not installed — or because a dry run installed nothing — is reported,
// not failed: the conversation really was converted. A verification the caller asked for that ran and
// did not pass is a failure, because the caller asked precisely that question.
func continuationExit(result ccc.ContinueResult) int {
	if result.Conversion.State != ccc.ConversionStateConverted ||
		result.Verification.Structure.State != ccc.VerificationStateVerified {
		return exitFailure
	}
	if result.Conversion.DryRun {
		// A dry run installs nothing, so the levels that could not run are reported not verified with
		// the dry-run reason; the conversion and its structural check are what this run asked for.
		return exitOK
	}
	if result.Installation.State != ccc.InstallationStateInstalled {
		return exitFailure
	}
	if !result.TargetSession.BinaryFound {
		return exitOK
	}
	if result.Verification.Load.State == ccc.VerificationStateNotVerified {
		return exitFailure
	}
	if result.Verification.Resume.State == ccc.VerificationStateNotVerified {
		return exitFailure
	}
	return exitOK
}

// continueDocument is the JSON document `ccc continue --json` writes.
type continueDocument struct {
	UpstreamRevision string `json:"upstream_revision"`
	ccc.ContinueResult
}

// noTransferableConversationState is the stable `continue --json` state for a source that holds no
// conversation to transfer.
const noTransferableConversationState = "no-transferable-conversation"

// continueRefusal is the JSON answer for a run refused before a conversion.
type continueRefusal struct {
	UpstreamRevision string `json:"upstream_revision"`
	Provider         string `json:"provider"`
	SessionID        string `json:"session_id"`
	State            string `json:"state"`
	Detail           string `json:"detail"`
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
	counts := map[string]int{}
	for _, span := range compaction.CompactedSpans {
		counts[span.Kind]++
	}
	fmt.Fprintf(out, "  compacted:    dialogue %d, tool-result %d, tool-input %d; %d -> %d bytes, %d saved\n",
		counts["dialogue"], counts["tool_result"], counts["tool_call_input"],
		compaction.Totals.OriginalBytes, compaction.Totals.CompactedBytes, compaction.Totals.BytesSaved)
	if compaction.Detail != "" {
		fmt.Fprintf(out, "                %s\n", oneLine(compaction.Detail))
	}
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
