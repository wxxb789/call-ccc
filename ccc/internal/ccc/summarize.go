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

// CheckSummarizeRequest answers the standalone command's request before any configuration is read: the
// provider the build summarizes, then the flag grammar, then the ordinal specification. The caller runs
// this before --format (so an unsupported provider is never masked by a format complaint) and before
// --data-dir resolution.
func CheckSummarizeRequest(opts SummarizeOptions) error {
	if !summaryProviderSupported(opts.Ref.Provider) {
		return fmt.Errorf(
			"%w: %s is not a source this build summarizes; summaries are performed on the characterized "+
				"source reads (%s, %s)", ErrSummaryUnsupported, opts.Ref.Provider, claudeCodeProvider,
			codexProvider)
	}
	if _, err := summaryStyleFlag("--style", opts.Style); err != nil {
		return err
	}
	if opts.MaxBytes != nil {
		if _, err := summaryByteBudget(*opts.MaxBytes); err != nil {
			return err
		}
	}
	if opts.Selection == nil && opts.StrictSelection != nil {
		return fmt.Errorf(
			"%w: --strict-selection is the strict arm of --select and does not select anything by itself",
			ErrBadSummary)
	}
	if opts.Selection != nil {
		trimmed := strings.TrimSpace(*opts.Selection)
		if trimmed == "" {
			return fmt.Errorf(
				"%w: --select is present with an empty specification", ErrBadSummary)
		}
		if _, err := parseSelectionSpec(trimmed); err != nil {
			return fmt.Errorf("%w: --select cannot be read: %v", ErrBadSummary, err)
		}
	}
	return nil
}

func SummarizeSource(ctx context.Context, opts SummarizeOptions) (SummaryArtifact, error) {
	if err := CheckSummarizeRequest(opts); err != nil {
		return SummaryArtifact{}, err
	}
	style := opts.Style
	maxBytes := summaryDefaultMaxBytes
	if opts.MaxBytes != nil {
		maxBytes = *opts.MaxBytes
	}
	strict := opts.StrictSelection != nil && *opts.StrictSelection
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
	binding := boundSource(keepAll(conversation))
	positions := allPositions(binding)
	if opts.Selection != nil {
		selection, _, err := selectFrom(conversation, *opts.Selection, strict)
		if err != nil {
			if errors.Is(err, ErrBadSelection) {
				return SummaryArtifact{}, fmt.Errorf("%w: %v", ErrBadSummary, err)
			}
			return SummaryArtifact{}, err
		}
		binding = selection.binding
		positions, err = carriedPositions(selection.binding, &selection)
		if err != nil {
			return SummaryArtifact{}, err
		}
	} else {
		if positions, _, err = summaryLinePositions(binding, positions); err != nil {
			return SummaryArtifact{}, err
		}
	}
	// ccc summarize answers the source on its own: no target's delivery rule applies, so a reasoning-only
	// record is summarized like every other record the read carries.
	positions, _, err = summaryDeliverablePositions(binding, binding.recordHandles(), positions,
		summaryDelivery{})
	if err != nil {
		return SummaryArtifact{}, err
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
