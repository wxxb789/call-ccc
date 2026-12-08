package ccc

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"go.kenn.io/agentsview/internal/parser"
)

const (
	SourceCheckUnchanged   = "unchanged"
	SourceCheckChanged     = "changed"
	SourceCheckNotVerified = "not-verified"
)

const (
	SourceBoundaryTaken    = "taken"
	SourceBoundaryNotTaken = "not-taken"
)

const (
	SourceBoundaryCoverageSizeMatch    = "size-match"
	SourceBoundaryCoverageSizeMismatch = "size-mismatch"
)

const (
	SourceBoundaryRecordsClaimed    = "claimed"
	SourceBoundaryRecordsNotClaimed = "not-claimed"
)

const (
	recordOffsetsNotDeclared = "the provider's own declarations do not make this source a transcript of " +
		"appended line records"
	recordOffsetsNotText = "the file's own bytes are not a transcript of text lines (a compressed or " +
		"otherwise binary container of the records, or a sequence that does not decode as text), so no byte " +
		"offset into them is a record boundary"
)

// SourceBoundary records the source file's bytes, SHA-256 digest, read-size coverage, and (for
// declared line-record text transcripts) line-feed record offsets at the conversion snapshot.
type SourceBoundary struct {
	State                     string `json:"state"`
	Detail                    string `json:"detail,omitempty"`
	Path                      string `json:"path,omitempty"`
	Bytes                     int64  `json:"bytes,omitempty"`
	SHA256                    string `json:"sha256,omitempty"`
	ReadBytes                 int64  `json:"read_bytes,omitempty"`
	ReadCoverage              string `json:"read_coverage,omitempty"`
	ReadCoverageDetail        string `json:"read_coverage_detail,omitempty"`
	RecordOffsets             string `json:"record_offsets"`
	RecordOffsetsDetail       string `json:"record_offsets_detail,omitempty"`
	TerminatedRecordsEndBytes int64  `json:"terminated_records_end_bytes,omitempty"`
	UnterminatedTailBytes     int64  `json:"unterminated_tail_bytes,omitempty"`
}

type sourceFile struct {
	path   string
	reason string
}

// sourceFileOf resolves the file backing a source read, returning a reason instead of a path for
// multi-session containers (`<container>#<member>`) whose bytes hold every member.
func sourceFileOf(conversation Conversation) sourceFile {
	path := sourceFilePath(conversation)
	if container, member, ok := parser.ParseVirtualSourcePath(path); ok {
		return sourceFile{reason: fmt.Sprintf(
			"the source read resolved member %s inside the container %s, and no file holds this "+
				"member's own bytes to compare", member, container)}
	}
	return sourceFile{path: path}
}

// takeSourceBoundary measures the source file once after the read and before writing, producing
// both the snapshot boundary and the SHA-256 digest reused by sourceCheckAfter.
func takeSourceBoundary(reader SourceReads, conversation Conversation, readFrom string) (SourceBoundary, error) {
	if readFrom != transcriptRead {
		return SourceBoundary{
			State:  SourceBoundaryNotTaken,
			Detail: "the conversion read an archive row, so no source file was open at all",
		}, nil
	}
	file := sourceFileOf(conversation)
	if file.reason != "" {
		return SourceBoundary{State: SourceBoundaryNotTaken, Detail: file.reason}, nil
	}
	if strings.TrimSpace(file.path) == "" {
		return SourceBoundary{
			State:  SourceBoundaryNotTaken,
			Detail: "the source read reported no path, so no file holds this conversation's bytes",
		}, nil
	}
	declared := sourceRecordsAreLines(reader, conversation.Source.Provider)
	boundary, err := sourceBoundaryOfFile(file.path, declared)
	if err != nil {
		return SourceBoundary{}, fmt.Errorf("reading the source session's own bytes: %w", err)
	}
	if declared {
		// Only line-record providers report a single-file FileSize; composite-layout providers do not.
		fillReadCoverage(&boundary, conversation.Source.FileSize)
	}
	return boundary, nil
}

func fillReadCoverage(boundary *SourceBoundary, readBytes int64) {
	if readBytes <= 0 {
		return
	}
	boundary.ReadBytes = readBytes
	if readBytes == boundary.Bytes {
		boundary.ReadCoverage = SourceBoundaryCoverageSizeMatch
		boundary.ReadCoverageDetail = fmt.Sprintf(
			"the read's own snapshot of this file is %d byte(s) and the file holds %d: the file is the size "+
				"the read recorded, which is a size match and not a byte-identity check -- the read's own "+
				"record holds no digest of the bytes it opened, so a same-length replacement of the file "+
				"after it is not ruled out", readBytes, boundary.Bytes)
		return
	}
	boundary.ReadCoverage = SourceBoundaryCoverageSizeMismatch
	boundary.ReadCoverageDetail = fmt.Sprintf(
		"the read's own snapshot of this file is %d byte(s) while the file holds %d: the file moved while "+
			"it was being read, so which of these bytes the conversion covered is not established",
		readBytes, boundary.Bytes)
}

// sourceRecordsAreLines checks the provider's IncrementalAppend capability (never
// MalformedLineCount, which whole-file JSON providers also set).
func sourceRecordsAreLines(reader SourceReads, provider string) bool {
	concrete, ok := resetReader(reader).(*SourceReader)
	if !ok {
		return false
	}
	_, factory, err := concrete.resolveFactory(provider)
	if err != nil {
		return false
	}
	return factory.Capabilities().Source.IncrementalAppend == parser.CapabilitySupported
}

func sourceBoundaryOfFile(path string, recordsAreLines bool) (SourceBoundary, error) {
	file, err := os.Open(path)
	if err != nil {
		return SourceBoundary{}, err
	}
	defer file.Close()
	hasher := sha256.New()
	buffer := make([]byte, 32<<10)
	var size, recordsEnd int64
	text := textStream{valid: true}
	for {
		read, err := file.Read(buffer)
		if read > 0 {
			chunk := buffer[:read]
			_, _ = hasher.Write(chunk)
			if recordsAreLines {
				if last := bytes.LastIndexByte(chunk, '\n'); last >= 0 {
					recordsEnd = size + int64(last) + 1
				}
				text.write(chunk)
			}
			size += int64(read)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return SourceBoundary{}, err
		}
	}
	if recordsAreLines {
		text.done()
	}
	boundary := SourceBoundary{
		State:  SourceBoundaryTaken,
		Detail: "the conversation's own source file, read after the session and before anything was written",
		Path:   path,
		Bytes:  size,
		SHA256: hex.EncodeToString(hasher.Sum(nil)),
	}
	switch {
	case !recordsAreLines:
		boundary.RecordOffsets = SourceBoundaryRecordsNotClaimed
		boundary.RecordOffsetsDetail = recordOffsetsNotDeclared
	case !text.valid:
		boundary.RecordOffsets = SourceBoundaryRecordsNotClaimed
		boundary.RecordOffsetsDetail = recordOffsetsNotText
	default:
		boundary.RecordOffsets = SourceBoundaryRecordsClaimed
		boundary.TerminatedRecordsEndBytes = recordsEnd
		boundary.UnterminatedTailBytes = size - recordsEnd
	}
	return boundary, nil
}

// textStream validates UTF-8 incrementally across fixed-size read chunks without copying, so
// binary/compressed containers (e.g. zstd rollouts) fail the text gate for record offsets.
type textStream struct {
	valid bool
	tail  [utf8.UTFMax - 1]byte
	tailN int
}

func (s *textStream) write(chunk []byte) {
	if !s.valid || len(chunk) == 0 {
		return
	}
	if s.tailN > 0 {
		need := runeLen(s.tail[0]) - s.tailN
		if need > len(chunk) {
			s.tailN += copy(s.tail[s.tailN:], chunk)
			return
		}
		var head [utf8.UTFMax]byte
		n := copy(head[:], s.tail[:s.tailN])
		n += copy(head[n:], chunk[:need])
		if _, size := utf8.DecodeRune(head[:n]); size <= 1 {
			s.valid = false
			return
		}
		s.tailN = 0
		chunk = chunk[need:]
	}
	head, tail := splitTrailingRune(chunk)
	if !utf8.Valid(head) {
		s.valid = false
		return
	}
	s.tailN = copy(s.tail[:], tail)
}

func (s *textStream) done() {
	if s.tailN > 0 {
		s.valid = false
		s.tailN = 0
	}
}

func splitTrailingRune(chunk []byte) (head, tail []byte) {
	for back := 1; back <= utf8.UTFMax-1 && back <= len(chunk); back++ {
		lead := chunk[len(chunk)-back]
		if lead < utf8.RuneSelf {
			return chunk, nil
		}
		if lead&0xC0 == 0xC0 {
			if runeLen(lead) > back {
				return chunk[:len(chunk)-back], chunk[len(chunk)-back:]
			}
			return chunk, nil
		}
	}
	return chunk, nil
}

// runeLen returns the expected UTF-8 sequence length for a leading byte; invalid leading bytes
// (0xC0-0xC1, 0xF5-0xFF) are intentionally carried and rejected by utf8.DecodeRune in write().
func runeLen(lead byte) int {
	switch {
	case lead >= 0xF0:
		return 4
	case lead >= 0xE0:
		return 3
	default:
		return 2
	}
}

func boundaryWarnings(boundary *SourceBoundary) []string {
	if boundary == nil || boundary.State != SourceBoundaryTaken {
		return nil
	}
	var warnings []string
	if boundary.ReadCoverage == SourceBoundaryCoverageSizeMismatch {
		warnings = append(warnings, fmt.Sprintf(
			"the source file is not the size the read's own snapshot recorded for it (%d byte(s) read, %d "+
				"byte(s) now): the file moved while it was being read, so which of its bytes this conversion "+
				"covers is not established -- converting again reads the file it holds now",
			boundary.ReadBytes, boundary.Bytes))
	}
	if boundary.UnterminatedTailBytes > 0 {
		warnings = append(warnings, fmt.Sprintf(
			"the source file's last %d byte(s) hold no line feed: its bytes end at byte %d while its last "+
				"line-feed-terminated record ends at byte %d, so the source may still be writing that record. "+
				"Whether this conversion carries it is the read's own answer -- the read's fidelity and the "+
				"conversion's own counts say what it read -- and converting again once the source has been "+
				"written reads the file again",
			boundary.UnterminatedTailBytes, boundary.Bytes, boundary.TerminatedRecordsEndBytes))
	}
	return warnings
}

func sourceFilePath(conversation Conversation) string {
	path := conversation.Source.SourcePath
	if strings.TrimSpace(path) == "" {
		path = conversation.Source.DisplayPath
	}
	return path
}

// sourceCheckAfter re-hashes the source file after conversion to verify source immutability.
func sourceCheckAfter(conversation Conversation, readFrom, before string) (string, string, error) {
	if readFrom != transcriptRead {
		return SourceCheckNotVerified, "the conversion read an archive row, so no source file was open at all", nil
	}
	file := sourceFileOf(conversation)
	if file.reason != "" {
		return SourceCheckNotVerified, file.reason, nil
	}
	path := file.path
	if strings.TrimSpace(path) == "" {
		return "", "", errors.New("the source read reported no path, so its digest could not be compared")
	}
	if strings.TrimSpace(before) == "" {
		return "", "", errors.New("the source digest before the conversion was not taken")
	}
	after, err := fileDigest(path)
	if err != nil {
		return "", "", fmt.Errorf("re-reading the source session: %w", err)
	}
	if after != before {
		return SourceCheckChanged, fmt.Sprintf(
			"the source session changed while it was converted (sha256 %s before, %s after)", before, after), nil
	}
	return SourceCheckUnchanged, fmt.Sprintf("sha256 %s, taken before and after the conversion", after), nil
}

func sourceChangedWarnings(state string) []string {
	if state != SourceCheckChanged {
		return nil
	}
	return []string{"the source session changed while it was converted: the file no longer holds the " +
		"bytes the conversion read"}
}

func fileDigest(path string) (string, error) {
	boundary, err := sourceBoundaryOfFile(path, false)
	if err != nil {
		return "", err
	}
	return boundary.SHA256, nil
}
