package ccc

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"go.kenn.io/agentsview/internal/config"
)

type SummarizeOptions struct {
	Ref             Ref
	Config          config.Config
	Reader          SourceReads
	ArchivePath     string
	Style           string
	MaxBytes        *int
	Selection       *string
	StrictSelection *bool
}

func summaryProviderSupported(provider string) bool {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case claudeCodeProvider, codexProvider:
		return true
	}
	return false
}

func SummarizeSource(ctx context.Context, opts SummarizeOptions) (SummaryArtifact, error) {
	if !summaryProviderSupported(opts.Ref.Provider) {
		return SummaryArtifact{}, fmt.Errorf(
			"%w: %s is not a source this build summarizes; summaries are performed on the characterized "+
				"source reads (%s, %s)", ErrSummaryUnsupported, opts.Ref.Provider, claudeCodeProvider,
			codexProvider)
	}
	style := opts.Style
	switch style {
	case SummaryStyleBrief, SummaryStyleEvidence, SummaryStyleDecisions:
	default:
		return SummaryArtifact{}, fmt.Errorf(
			"%w: --style names %q; the styles are %s, %s and %s (case-sensitive)",
			ErrBadSummary, style, SummaryStyleBrief, SummaryStyleEvidence, SummaryStyleDecisions)
	}
	maxBytes := summaryDefaultMaxBytes
	if opts.MaxBytes != nil {
		if *opts.MaxBytes < summaryMinMaxBytes || *opts.MaxBytes > summaryMaxMaxBytes {
			return SummaryArtifact{}, fmt.Errorf(
				"%w: --summary-max-bytes names %d; the budget is between %d and %d bytes",
				ErrBadSummary, *opts.MaxBytes, summaryMinMaxBytes, summaryMaxMaxBytes)
		}
		maxBytes = *opts.MaxBytes
	}
	strict := opts.StrictSelection != nil && *opts.StrictSelection
	if opts.Selection == nil && opts.StrictSelection != nil {
		return SummaryArtifact{}, fmt.Errorf(
			"%w: --strict-selection is the strict arm of --select and does not select anything by itself",
			ErrBadSummary)
	}
	if opts.Selection != nil {
		trimmed := strings.TrimSpace(*opts.Selection)
		if trimmed == "" {
			return SummaryArtifact{}, fmt.Errorf(
				"%w: --select is present with an empty specification", ErrBadSummary)
		}
		if _, err := parseSelectionSpec(trimmed); err != nil {
			return SummaryArtifact{}, fmt.Errorf("%w: --select cannot be read: %v", ErrBadSummary, err)
		}
	}
	cfg, reader, err := resolveContinueConfig(ContinueOptions{Config: opts.Config, Reader: opts.Reader})
	if err != nil {
		return SummaryArtifact{}, err
	}
	conversation, readFrom, _, err := readForConversion(
		ctx, reader, cfg, opts.Ref, opts.ArchivePath)
	if err != nil {
		return SummaryArtifact{}, err
	}
	if readFrom != transcriptRead {
		return SummaryArtifact{}, fmt.Errorf(
			"%w: this run read %q from %q, and a summary needs the characterized source read's own facts",
			ErrSummarySourceUnsupported, readFrom, conversation.Source.Provider)
	}
	positions := allPositions(keepAll(conversation))
	if opts.Selection != nil {
		selection, _, err := selectFrom(conversation, *opts.Selection, strict)
		if err != nil {
			if errors.Is(err, ErrBadSelection) {
				return SummaryArtifact{}, fmt.Errorf("%w: %v", ErrBadSummary, err)
			}
			return SummaryArtifact{}, err
		}
		positions, err = carriedPositions(selection.binding, &selection)
		if err != nil {
			return SummaryArtifact{}, err
		}
	}
	artifact, span, err := newSummaryArtifact(
		conversation, positions, style, SummaryOriginGenerated)
	if err != nil {
		return SummaryArtifact{}, err
	}
	boundary, err := takeSourceBoundary(reader, conversation, readFrom)
	if err != nil {
		return SummaryArtifact{}, err
	}
	if boundary.State == SourceBoundaryTaken {
		artifact.Source.BoundarySHA256 = boundary.SHA256
	}
	body, truncated := boundSummaryBody(renderSummaryBody(artifact, span), maxBytes)
	artifact.BodyMarkdown = body
	artifact.BodyBytes = len(body)
	artifact.BodySHA256 = fullSHA256(body)
	artifact.Truncated = truncated
	return artifact, nil
}
