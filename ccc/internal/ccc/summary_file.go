package ccc

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

type summaryExternal struct {
	body      string
	style     string
	inputFile string
}

func loadSummaryFile(path string, maxBytes int, read Conversation) (summaryExternal, error) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return summaryExternal{}, fmt.Errorf("%w: --summary-file names no path", ErrSummaryInputInvalid)
	}
	info, err := os.Stat(trimmed)
	if err != nil {
		return summaryExternal{}, fmt.Errorf("%w: %v", ErrSummaryInputInvalid, err)
	}
	if info.IsDir() {
		return summaryExternal{}, fmt.Errorf("%w: %s is a directory", ErrSummaryInputInvalid, trimmed)
	}
	file, err := os.Open(trimmed)
	if err != nil {
		return summaryExternal{}, fmt.Errorf("%w: %v", ErrSummaryInputInvalid, err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, int64(maxBytes)+1))
	if err != nil {
		return summaryExternal{}, fmt.Errorf("%w: reading %s: %v", ErrSummaryInputInvalid, trimmed, err)
	}
	if len(data) > maxBytes {
		return summaryExternal{}, fmt.Errorf(
			"%w: %s holds %d byte(s), above --summary-max-bytes %d",
			ErrSummaryInputInvalid, trimmed, len(data), maxBytes)
	}
	if len(data) == 0 || strings.TrimSpace(string(data)) == "" {
		return summaryExternal{}, fmt.Errorf(
			"%w: %s is empty or whitespace-only; a summary file has to carry text", ErrSummaryInputInvalid, trimmed)
	}
	if !utf8.Valid(data) {
		return summaryExternal{}, fmt.Errorf("%w: %s is not valid UTF-8", ErrSummaryInputInvalid, trimmed)
	}
	external := summaryExternal{body: string(data), style: SummaryStyleExternal, inputFile: filepath.Base(trimmed)}
	if !summaryFileClaimsArtifact(trimmed, data) {
		return external, nil
	}
	var artifact SummaryArtifact
	if err := json.Unmarshal(data, &artifact); err != nil {
		return summaryExternal{}, fmt.Errorf(
			"%w: %s claims a %s artifact but is not valid JSON: %v",
			ErrSummaryInputInvalid, trimmed, SummarySchema, err)
	}
	if artifact.Schema != SummarySchema {
		return summaryExternal{}, fmt.Errorf(
			"%w: %s states schema %q, and a JSON summary artifact names %q",
			ErrSummaryInputInvalid, trimmed, artifact.Schema, SummarySchema)
	}
	if err := summaryArtifactSourceMatches(artifact, read); err != nil {
		return summaryExternal{}, err
	}
	if artifact.BodyMarkdown == "" || strings.TrimSpace(artifact.BodyMarkdown) == "" {
		return summaryExternal{}, fmt.Errorf(
			"%w: %s holds a %s artifact whose body is empty", ErrSummaryInputInvalid, trimmed, SummarySchema)
	}
	if !utf8.ValidString(artifact.BodyMarkdown) {
		return summaryExternal{}, fmt.Errorf(
			"%w: %s holds a %s artifact whose body is not valid UTF-8",
			ErrSummaryInputInvalid, trimmed, SummarySchema)
	}
	if len(artifact.BodyMarkdown) > maxBytes {
		return summaryExternal{}, fmt.Errorf(
			"%w: %s holds a %d-byte summary body, above --summary-max-bytes %d",
			ErrSummaryInputInvalid, trimmed, len(artifact.BodyMarkdown), maxBytes)
	}
	switch artifact.Style {
	case SummaryStyleBrief, SummaryStyleEvidence, SummaryStyleDecisions, SummaryStyleExternal:
		external.style = artifact.Style
	}
	external.body = artifact.BodyMarkdown
	return external, nil
}

func summaryFileClaimsArtifact(path string, data []byte) bool {
	if strings.EqualFold(filepath.Ext(path), ".json") {
		return true
	}
	return strings.HasPrefix(strings.TrimSpace(string(data)), "{")
}

func summaryArtifactSourceMatches(artifact SummaryArtifact, read Conversation) error {
	provider := strings.TrimSpace(artifact.Source.Provider)
	session := strings.TrimSpace(artifact.Source.SessionID)
	if provider == "" || session == "" {
		return fmt.Errorf(
			"%w: the summary artifact names no source provider or session", ErrSummaryInputInvalid)
	}
	if !strings.EqualFold(provider, strings.TrimSpace(read.Source.Provider)) ||
		session != strings.TrimSpace(read.Source.SessionID) {
		return fmt.Errorf(
			"%w: the summary artifact describes %s:%s, and this run converts %s:%s",
			ErrSummaryInputInvalid, provider, session,
			read.Source.Provider, read.Source.SessionID)
	}
	return nil
}
