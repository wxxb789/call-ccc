package main

import (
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
)

const summarizeUsage = "usage: ccc summarize <provider>:<session-id-or-path> [--style brief|evidence|decisions]\n" +
	"                    [--format markdown|json] [--json] [--output PATH]\n" +
	"                    [--select SPEC] [--strict-selection] [--summary-max-bytes N] [--data-dir DIR]\n"

func runSummarize(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("summarize", flag.ContinueOnError)
	style := flags.String("style", ccc.SummaryStyleBrief, "summary style: brief (default), evidence or decisions")
	format := flags.String("format", "", "output format: markdown (default) or json")
	asJSON := flags.Bool("json", false, "write the summary artifact as JSON")
	output := flags.String("output", "", "write the artifact to PATH exclusively")
	selectFlag := flags.String("select", "", "ordinal regions the summary covers")
	strictSelection := flags.Bool("strict-selection", false, "the strict arm of --select")
	maxBytes := flags.Int("summary-max-bytes", 0, "summary body byte budget (256..65536)")
	dataDir := flags.String("data-dir", "", "data directory whose sessions.db is consulted")
	operands, code, handled := parseCommandLine(flags, summarizeUsage, args, stdout, stderr)
	if handled {
		return code
	}
	if len(operands) != 1 {
		fmt.Fprint(stderr, summarizeUsage)
		return exitUsage
	}
	formatSupplied, selectSupplied := false, false
	strictSupplied, maxBytesSupplied := false, false
	outputSupplied := false
	flags.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "format":
			formatSupplied = true
		case "select":
			selectSupplied = true
		case "strict-selection":
			strictSupplied = true
		case "summary-max-bytes":
			maxBytesSupplied = true
		case "output":
			outputSupplied = true
		}
	})
	ref, err := parseRef(operands[0])
	if err != nil {
		fmt.Fprintf(stderr, "ccc: %v\n", err)
		return exitUsage
	}
	options := ccc.SummarizeOptions{Ref: ref, Style: *style}
	if selectSupplied {
		options.Selection = selectFlag
	}
	if strictSupplied {
		options.StrictSelection = strictSelection
	}
	if maxBytesSupplied {
		options.MaxBytes = maxBytes
	}
	if err := ccc.CheckSummarizeRequest(options); err != nil {
		fmt.Fprintf(stderr, "ccc: %v\n", err)
		return exitUsage
	}
	if outputSupplied && strings.TrimSpace(*output) == "" {
		fmt.Fprintf(stderr, "ccc: %v: --output names no path; supply the file to write\n", ccc.ErrBadSummary)
		return exitUsage
	}
	asJSONOutput := *asJSON
	if formatSupplied {
		switch *format {
		case "json":
			asJSONOutput = true
		case "markdown":
			if *asJSON {
				fmt.Fprintf(stderr, "ccc: %v: --format markdown and --json name two output formats\n",
					ccc.ErrBadSummary)
				return exitUsage
			}
			asJSONOutput = false
		default:
			fmt.Fprintf(stderr, "ccc: %v: --format names %q; the formats are markdown and json (case-sensitive)\n",
				ccc.ErrBadSummary, *format)
			return exitUsage
		}
	}
	cfg, err := readConfiguration(*dataDir)
	if err != nil {
		fmt.Fprintf(stderr, "ccc: %v\n", err)
		return exitFailure
	}
	options.Config = cfg
	options.Reader = newSummarizeReader(cfg)
	options.ArchivePath = cfg.DBPath
	artifact, err := ccc.SummarizeSource(context.Background(), options)
	if err != nil {
		fmt.Fprintf(stderr, "ccc: %v\n", err)
		if ccc.IsSummaryRefusal(err) {
			return exitUsage
		}
		return exitFailure
	}
	document, err := summarizeDocument(artifact, asJSONOutput)
	if err != nil {
		fmt.Fprintf(stderr, "ccc: %v\n", err)
		return exitFailure
	}
	if !outputSupplied {
		if _, err := stdout.Write(document); err != nil {
			fmt.Fprintf(stderr, "ccc: writing the summary: %v\n", err)
			return exitFailure
		}
		return exitOK
	}
	if err := writeSummaryExclusive(*output, document); err != nil {
		fmt.Fprintf(stderr, "ccc: %v\n", err)
		return exitFailure
	}
	fmt.Fprintf(stderr, "ccc: wrote %s\n", *output)
	return exitOK
}

var newSummarizeReader = func(cfg config.Config) ccc.SourceReads { return ccc.NewSourceReader(cfg) }

func summarizeDocument(artifact ccc.SummaryArtifact, asJSON bool) ([]byte, error) {
	if !asJSON {
		return []byte(artifact.Envelope() + "\n"), nil
	}
	document, err := json.MarshalIndent(artifact, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encoding the summary artifact: %w", err)
	}
	return append(document, '\n'), nil
}

func writeSummaryExclusive(path string, document []byte) error {
	directory := filepath.Dir(path)
	temp, err := os.CreateTemp(directory, ".ccc-summary-*")
	if err != nil {
		return fmt.Errorf("writing the summary: %w", err)
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if _, err := temp.Write(document); err != nil {
		temp.Close()
		return fmt.Errorf("writing the summary: %w", err)
	}
	if err := temp.Chmod(0o600); err != nil {
		temp.Close()
		return fmt.Errorf("setting the summary's permissions: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("writing the summary: %w", err)
	}
	if err := linkSummaryFile(tempName, path); err == nil {
		return nil
	} else if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%w: %s", ccc.ErrTargetExists, path)
	}
	// A filesystem that does not support hard links (a FAT volume, some network shares) answers EPERM or
	// ENOTSUP; the exclusive create carries the same no-overwrite rule, at the cost of the link's atomic
	// publish.
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("%w: %s", ccc.ErrTargetExists, path)
		}
		return fmt.Errorf("writing the summary: %w", err)
	}
	if _, err := file.Write(document); err != nil {
		file.Close()
		os.Remove(path)
		return fmt.Errorf("writing the summary: %w", err)
	}
	if err := file.Close(); err != nil {
		os.Remove(path)
		return fmt.Errorf("writing the summary: %w", err)
	}
	return nil
}

var linkSummaryFile = os.Link
