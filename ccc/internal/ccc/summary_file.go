package ccc

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

type summaryExternal struct {
	body      string
	style     string
	inputFile string
}

// summaryFileContainerMaxBytes bounds the bytes this reader takes off disk before it knows what the file
// is. It is not the summary budget: a `ccc-summary/v1` artifact carries one provenance entry per
// summarized record, so a brief summary of a long session is a small body inside a large container.
// --summary-max-bytes bounds the body (exactly as generation bounds the rendered body), and this bounds
// the container so a hostile file cannot exhaust memory.
const summaryFileContainerMaxBytes = 16 << 20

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
	data, err := io.ReadAll(io.LimitReader(file, int64(summaryFileContainerMaxBytes)+1))
	if err != nil {
		return summaryExternal{}, fmt.Errorf("%w: reading %s: %v", ErrSummaryInputInvalid, trimmed, err)
	}
	if len(data) > summaryFileContainerMaxBytes {
		return summaryExternal{}, fmt.Errorf(
			"%w: %s holds %d byte(s), above the %d-byte container a --summary-file read accepts; "+
				"--summary-max-bytes bounds the summary body, never the artifact's provenance",
			ErrSummaryInputInvalid, trimmed, summaryFileSize(info, len(data)),
			summaryFileContainerMaxBytes)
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
		if unwrapped, claimed, err := parseSummaryMarkdownEnvelope(trimmed, string(data), maxBytes, read); claimed {
			if err != nil {
				return summaryExternal{}, err
			}
			unwrapped.inputFile = external.inputFile
			return unwrapped, nil
		}
		if len(data) > maxBytes {
			if info.Mode().IsRegular() {
				return summaryExternal{}, fmt.Errorf(
					"%w: %s holds %d byte(s), above --summary-max-bytes %d",
					ErrSummaryInputInvalid, trimmed, summaryFileSize(info, len(data)), maxBytes)
			}
			return summaryExternal{}, fmt.Errorf(
				"%w: %s exceeds --summary-max-bytes %d", ErrSummaryInputInvalid, trimmed, maxBytes)
		}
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
	switch artifact.Origin {
	case SummaryOriginGenerated, SummaryOriginExternalFile:
	default:
		return summaryExternal{}, fmt.Errorf(
			"%w: %s holds a %s artifact whose origin %q is neither %q nor %q",
			ErrSummaryInputInvalid, trimmed, SummarySchema, artifact.Origin,
			SummaryOriginGenerated, SummaryOriginExternalFile)
	}
	switch artifact.Style {
	case SummaryStyleBrief, SummaryStyleEvidence, SummaryStyleDecisions, SummaryStyleExternal:
	default:
		return summaryExternal{}, fmt.Errorf(
			"%w: %s holds a %s artifact whose style %q is not one of %s, %s, %s or %s",
			ErrSummaryInputInvalid, trimmed, SummarySchema, artifact.Style,
			SummaryStyleBrief, SummaryStyleEvidence, SummaryStyleDecisions, SummaryStyleExternal)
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
	if artifact.BodyBytes != len(artifact.BodyMarkdown) {
		return summaryExternal{}, fmt.Errorf(
			"%w: %s holds a %s artifact whose body_bytes %d does not match its %d-byte body",
			ErrSummaryInputInvalid, trimmed, SummarySchema, artifact.BodyBytes,
			len(artifact.BodyMarkdown))
	}
	if digest := fullSHA256(artifact.BodyMarkdown); !strings.EqualFold(artifact.BodySHA256, digest) {
		return summaryExternal{}, fmt.Errorf(
			"%w: %s holds a %s artifact whose body_sha256 %q does not match its body",
			ErrSummaryInputInvalid, trimmed, SummarySchema, artifact.BodySHA256)
	}
	external.style = artifact.Style
	external.body = artifact.BodyMarkdown
	return external, nil
}

func summaryFileSize(info os.FileInfo, read int) int64 {
	held := int64(read)
	if info.Mode().IsRegular() && info.Size() > held {
		held = info.Size()
	}
	return held
}

func summaryFileClaimsArtifact(path string, data []byte) bool {
	if strings.EqualFold(filepath.Ext(path), ".json") {
		return true
	}
	text := strings.TrimSpace(string(data))
	if !strings.HasPrefix(text, "{") {
		return false
	}
	if strings.Contains(text, SummarySchema) {
		return true
	}
	var object map[string]json.RawMessage
	return json.Unmarshal([]byte(text), &object) == nil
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

// parseSummaryMarkdownEnvelope unwraps `ccc summarize --format markdown` output so `--summary-max-bytes`
// bounds only the inner body and re-import does not nest a second `[ccc:summary ...]` block.
func parseSummaryMarkdownEnvelope(
	path, text string, maxBytes int, read Conversation,
) (summaryExternal, bool, error) {
	trimmed := strings.TrimRight(text, "\r\n")
	if !strings.HasPrefix(trimmed, "[ccc:summary ") {
		return summaryExternal{}, false, nil
	}
	// Once the file opens with the reserved `[ccc:summary ` prefix, fail closed rather than
	// silently re-wrapping a broken envelope as plain text.
	firstNewline := strings.IndexByte(trimmed, '\n')
	if firstNewline < 0 {
		return summaryExternal{}, true, fmt.Errorf(
			"%w: %s claims a summary envelope with no body or closing [/ccc:summary] marker",
			ErrSummaryInputInvalid, path)
	}
	header := strings.TrimSuffix(trimmed[:firstNewline], "\r")
	if !strings.HasSuffix(header, "]") {
		return summaryExternal{}, true, fmt.Errorf(
			"%w: %s claims a summary envelope whose opening header is missing ']'",
			ErrSummaryInputInvalid, path)
	}
	rest := trimmed[firstNewline+1:]
	const closing = "\n[/ccc:summary]"
	if !strings.HasSuffix(rest, closing) {
		return summaryExternal{}, true, fmt.Errorf(
			"%w: %s claims a summary envelope without a closing [/ccc:summary] marker",
			ErrSummaryInputInvalid, path)
	}
	body := rest[:len(rest)-len(closing)]
	if strings.HasSuffix(trimmed[:firstNewline], "\r") {
		body = strings.TrimSuffix(body, "\r")
	}
	fields := map[string]string{}
	headerBody := header[len("[ccc:summary ") : len(header)-1]
	// Scan header tokens lazily so a pathological all-space header fails on the first empty token
	// without allocating an O(N) slice.
	for remaining := headerBody; ; {
		space := strings.IndexByte(remaining, ' ')
		token := remaining
		if space >= 0 {
			token = remaining[:space]
		}
		if token == "" {
			return summaryExternal{}, true, fmt.Errorf(
				"%w: %s holds a summary envelope with malformed header spacing",
				ErrSummaryInputInvalid, path)
		}
		key, value, ok := strings.Cut(token, "=")
		if !ok || key == "" || value == "" {
			return summaryExternal{}, true, fmt.Errorf(
				"%w: %s holds a summary envelope with malformed header field %q",
				ErrSummaryInputInvalid, path, token)
		}
		if !summaryHeaderTokenValid(key) || !summaryHeaderTokenValid(value) {
			return summaryExternal{}, true, fmt.Errorf(
				"%w: %s holds a summary envelope with malformed header field %q",
				ErrSummaryInputInvalid, path, token)
		}
		switch key {
		case "schema", "origin", "style", "source", "ordinals", "source_sha256", "summary_sha256":
		default:
			return summaryExternal{}, true, fmt.Errorf(
				"%w: %s holds a summary envelope with unknown header field %q",
				ErrSummaryInputInvalid, path, key)
		}
		if _, duplicate := fields[key]; duplicate {
			return summaryExternal{}, true, fmt.Errorf(
				"%w: %s holds a summary envelope with duplicate %q field",
				ErrSummaryInputInvalid, path, key)
		}
		fields[key] = value
		if space < 0 {
			break
		}
		remaining = remaining[space+1:]
	}
	if fields["schema"] != SummarySchema {
		return summaryExternal{}, true, fmt.Errorf(
			"%w: %s holds a summary envelope whose schema %q is not %q",
			ErrSummaryInputInvalid, path, fields["schema"], SummarySchema)
	}
	switch fields["origin"] {
	case SummaryOriginGenerated, SummaryOriginExternalFile:
	default:
		return summaryExternal{}, true, fmt.Errorf(
			"%w: %s holds a %s envelope whose origin %q is neither %q nor %q",
			ErrSummaryInputInvalid, path, SummarySchema, fields["origin"],
			SummaryOriginGenerated, SummaryOriginExternalFile)
	}
	style := fields["style"]
	switch style {
	case SummaryStyleBrief, SummaryStyleEvidence, SummaryStyleDecisions, SummaryStyleExternal:
	default:
		return summaryExternal{}, true, fmt.Errorf(
			"%w: %s holds a %s envelope whose style %q is not one of %s, %s, %s or %s",
			ErrSummaryInputInvalid, path, SummarySchema, style,
			SummaryStyleBrief, SummaryStyleEvidence, SummaryStyleDecisions, SummaryStyleExternal)
	}
	if err := summaryEnvelopeSourceMatches(path, fields["source"], read); err != nil {
		return summaryExternal{}, true, err
	}
	if body == "" || strings.TrimSpace(body) == "" {
		return summaryExternal{}, true, fmt.Errorf(
			"%w: %s holds a %s envelope whose body is empty",
			ErrSummaryInputInvalid, path, SummarySchema)
	}
	if len(body) > maxBytes {
		return summaryExternal{}, true, fmt.Errorf(
			"%w: %s holds a %d-byte summary body, above --summary-max-bytes %d",
			ErrSummaryInputInvalid, path, len(body), maxBytes)
	}
	wantSHA := fields["summary_sha256"]
	if wantSHA == "" {
		return summaryExternal{}, true, fmt.Errorf(
			"%w: %s holds a %s envelope with no summary_sha256",
			ErrSummaryInputInvalid, path, SummarySchema)
	}
	if got := prefix8(fullSHA256(body)); !strings.EqualFold(wantSHA, got) {
		return summaryExternal{}, true, fmt.Errorf(
			"%w: %s holds a %s envelope whose summary_sha256 %q does not match its body (%q)",
			ErrSummaryInputInvalid, path, SummarySchema, wantSHA, got)
	}
	return summaryExternal{body: body, style: style}, true, nil
}

func summaryEnvelopeSourceMatches(path, source string, read Conversation) error {
	rawProvider, rawSession, ok := strings.Cut(source, ":")
	if !ok || rawProvider == "" || rawSession == "" {
		return fmt.Errorf(
			"%w: %s holds a %s envelope that names no source provider or session",
			ErrSummaryInputInvalid, path, SummarySchema)
	}
	provider, ok := decodeSummaryToken(rawProvider)
	if !ok || provider == "" {
		return fmt.Errorf(
			"%w: %s holds a %s envelope with malformed source provider token %q",
			ErrSummaryInputInvalid, path, SummarySchema, rawProvider)
	}
	session, ok := decodeSummaryToken(rawSession)
	if !ok || session == "" {
		return fmt.Errorf(
			"%w: %s holds a %s envelope with malformed source session token %q",
			ErrSummaryInputInvalid, path, SummarySchema, rawSession)
	}
	wantProvider := summaryValidText(read.Source.Provider)
	wantSession := summaryValidText(read.Source.SessionID)
	if !strings.EqualFold(provider, wantProvider) || session != wantSession {
		return fmt.Errorf(
			"%w: the summary envelope describes %s:%s, and this run converts %s:%s",
			ErrSummaryInputInvalid, provider, session,
			read.Source.Provider, read.Source.SessionID)
	}
	return nil
}

func summaryHeaderTokenValid(value string) bool {
	for _, r := range value {
		if r <= ' ' || r == 0x7f || r == '[' || r == ']' || r == '=' ||
			unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	return true
}
