package ccc

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.kenn.io/agentsview/internal/parser"
)

func TestSourceBoundaryOfFileStatesTheRecordOffsets(t *testing.T) {
	splitRune := "{\"x\":\"" + strings.Repeat("x", 32<<10-7) + "é\"}\n"
	for _, tc := range []struct {
		name, content, wantClaim, wantDetail string
		recordsAreLines                      bool
		wantSize, wantRecordsEnd, wantTail   int64
	}{
		{"two complete lines", "{\"a\":1}\n{\"b\":2}\n", SourceBoundaryRecordsClaimed, "", true, 16, 16, 0},
		{"an unterminated last line", "{\"a\":1}\n{\"b\":", SourceBoundaryRecordsClaimed, "", true, 13, 8, 5},
		{"a complete record without its line feed", "{\"a\":1}\n{\"b\":2}", SourceBoundaryRecordsClaimed, "", true, 15, 8, 7},
		{"no line feed at all", "{\"a\":1}", SourceBoundaryRecordsClaimed, "", true, 7, 0, 7},
		{"an empty file", "", SourceBoundaryRecordsClaimed, "", true, 0, 0, 0},
		{"a rune the read buffer splits", splitRune, SourceBoundaryRecordsClaimed, "", true, int64(len(splitRune)), int64(len(splitRune)), 0},
		{"a source that is not declared line-recorded", "{\"a\":1}\n{\"b\":", SourceBoundaryRecordsNotClaimed, recordOffsetsNotDeclared, false, 13, 0, 0},
		{"a compressed container of the records", string([]byte{0x28, 0xB5, 0x2F, 0xFD, 0x00, 0x0A, 0x24, 0x00}) + "{\"a\":1}\n",
			SourceBoundaryRecordsNotClaimed, recordOffsetsNotText, true, 16, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "session.jsonl")
			mustWriteTestFile(t, path, []byte(tc.content))
			b, err := sourceBoundaryOfFile(path, tc.recordsAreLines)
			if err != nil {
				t.Fatalf("sourceBoundaryOfFile: %v", err)
			}
			if b.State != SourceBoundaryTaken || b.Bytes != tc.wantSize ||
				b.SHA256 != sha256Of(t, mustRead(t, path)) ||
				b.RecordOffsets != tc.wantClaim || b.RecordOffsetsDetail != tc.wantDetail ||
				b.TerminatedRecordsEndBytes != tc.wantRecordsEnd || b.UnterminatedTailBytes != tc.wantTail ||
				b.ReadBytes != 0 || b.ReadCoverage != "" || b.ReadCoverageDetail != "" {
				t.Errorf("boundary = %+v", b)
			}
		})
	}
	if _, err := sourceBoundaryOfFile(filepath.Join(t.TempDir(), "absent.jsonl"), true); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing file err = %v, want os.ErrNotExist", err)
	}
}

func TestTextStreamCarriesSplitRunes(t *testing.T) {
	for _, tc := range []struct {
		name   string
		chunks []string
		want   bool
	}{
		{"ascii", []string{"{\"a\":1}\n", "{\"b\":2}\n"}, true},
		{"a rune split across chunks", []string{"{\"a\":\"é", "\"}"}, true},
		{"a four-byte rune split across chunks", []string{"a\U0001F600", "b"}, true},
		{"a rune completed one byte at a time", []string{"a", "\xF0\x9F", "\x98", "\x80"}, true},
		{"an encoded rune error", []string{"\uFFFD"}, true},
		{"a stray continuation byte", []string{"{\"a\":1}", "\x80"}, false},
		{"a zstd frame header", []string{"\x28\xB5\x2F\xFD"}, false},
		{"a rune no chunk completes", []string{"\xE2\x82", "x"}, false},
		{"a four-byte rune cut to three bytes", []string{"\xF0\x9F\x98", "x"}, false},
		{"a file that ends inside a rune", []string{"a", "\xF0\x9F\x98"}, false},
		{"a file that ends inside a two-byte rune", []string{"é"[0:1]}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stream := textStream{valid: true}
			for _, chunk := range tc.chunks {
				stream.write([]byte(chunk))
			}
			stream.done()
			if stream.valid != tc.want {
				t.Errorf("valid = %v, want %v", stream.valid, tc.want)
			}
		})
	}
}

func TestTakeSourceBoundaryAnswersTheReadsThatHaveNoFileToMeasure(t *testing.T) {
	for _, tc := range []struct{ name, readFrom, path, want string }{
		{"an archive read", "archive", "/absent/session.jsonl", "archive row"},
		{"a container member", "source", parser.VirtualSourcePath("/containers/store.sqlite", "member-1"), "member"},
		{"a read that named no path", "source", "", "no path"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, err := takeSourceBoundary(NewSourceReader(fixtureConfig(t)),
				Conversation{Source: SourceIdentity{Provider: "claude", SourcePath: tc.path}}, tc.readFrom)
			if err != nil || b.State != SourceBoundaryNotTaken || !strings.Contains(b.Detail, tc.want) || b.SHA256 != "" || b.Bytes != 0 {
				t.Errorf("boundary=%+v err=%v", b, err)
			}
		})
	}
}

func TestTakeSourceBoundaryReportsAFileThatMovedWhileItWasRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.jsonl")
	whole := "{\"a\":1}\n{\"b\":2}\n"
	mustWriteTestFile(t, path, []byte(whole))
	b, err := takeSourceBoundary(NewSourceReader(fixtureConfig(t)),
		Conversation{Source: SourceIdentity{Provider: "claude", SourcePath: path, FileSize: 8}}, "source")
	if err != nil {
		t.Fatalf("takeSourceBoundary: %v", err)
	}
	if b.Bytes != 16 || b.SHA256 != sha256Of(t, mustRead(t, path)) || b.ReadBytes != 8 ||
		b.ReadCoverage != SourceBoundaryCoverageSizeMismatch ||
		b.RecordOffsets != SourceBoundaryRecordsClaimed || b.TerminatedRecordsEndBytes != 16 || b.UnterminatedTailBytes != 0 {
		t.Errorf("boundary = %+v", b)
	}
	for _, want := range []string{"8 byte(s)", "the file holds 16", "not established"} {
		if !strings.Contains(b.ReadCoverageDetail, want) {
			t.Errorf("detail %q missing %q", b.ReadCoverageDetail, want)
		}
	}
	warnings := boundaryWarnings(&b)
	if len(warnings) != 1 {
		t.Fatalf("warnings = %v, want 1", warnings)
	}
	for _, want := range []string{"8 byte(s) read", "16 byte(s) now", "not established", "converting again"} {
		if !strings.Contains(warnings[0], want) {
			t.Errorf("warning %q missing %q", warnings[0], want)
		}
	}
	if string(mustRead(t, path)) != whole {
		t.Error("source modified")
	}
}

func TestTakeSourceBoundaryStatesASizeMatchNotAByteIdentity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.jsonl")
	read, replacement := "{\"a\":1}\n{\"b\":2}\n", "{\"a\":1}\n{\"c\":3}\n"
	mustWriteTestFile(t, path, []byte(replacement))
	b, err := takeSourceBoundary(NewSourceReader(fixtureConfig(t)),
		Conversation{Source: SourceIdentity{Provider: "claude", SourcePath: path, FileSize: int64(len(read))}}, "source")
	if err != nil {
		t.Fatalf("takeSourceBoundary: %v", err)
	}
	if b.ReadCoverage != SourceBoundaryCoverageSizeMatch || b.ReadBytes != 16 || b.Bytes != 16 ||
		b.SHA256 != sha256Of(t, []byte(replacement)) || len(boundaryWarnings(&b)) != 0 ||
		b.ReadCoverage == "verified" || strings.Contains(b.ReadCoverageDetail, "read these bytes") {
		t.Errorf("boundary = %+v", b)
	}
	for _, want := range []string{"16 byte(s)", "the file is the size the read recorded", "not a byte-identity check", "a same-length replacement", "not ruled out"} {
		if !strings.Contains(b.ReadCoverageDetail, want) {
			t.Errorf("detail %q missing %q", b.ReadCoverageDetail, want)
		}
	}
}

func TestBoundaryWarningsNameTheUnterminatedRecordAndAMovedFile(t *testing.T) {
	for _, quiet := range []*SourceBoundary{
		nil,
		{State: SourceBoundaryNotTaken, Detail: "an archive read"},
		{State: SourceBoundaryTaken, Bytes: 1792, TerminatedRecordsEndBytes: 1792, ReadBytes: 1792, ReadCoverage: SourceBoundaryCoverageSizeMatch},
	} {
		if w := boundaryWarnings(quiet); len(w) != 0 {
			t.Errorf("unexpected warnings for %+v: %v", quiet, w)
		}
	}
	tail := boundaryWarnings(&SourceBoundary{State: SourceBoundaryTaken, Bytes: 1835, TerminatedRecordsEndBytes: 1792, UnterminatedTailBytes: 43})
	if len(tail) != 1 {
		t.Fatalf("tail warnings = %v", tail)
	}
	for _, want := range []string{"hold no line feed", "1835", "1792", "43 byte(s)", "converting again"} {
		if !strings.Contains(tail[0], want) {
			t.Errorf("tail warning %q missing %q", tail[0], want)
		}
	}
	for _, forbidden := range []string{"not part of this conversion", "unpublished"} {
		if strings.Contains(tail[0], forbidden) {
			t.Errorf("tail warning %q contains forbidden %q", tail[0], forbidden)
		}
	}
	moved := boundaryWarnings(&SourceBoundary{State: SourceBoundaryTaken, Bytes: 1835, ReadBytes: 1792, ReadCoverage: SourceBoundaryCoverageSizeMismatch, TerminatedRecordsEndBytes: 1835})
	if len(moved) != 1 {
		t.Fatalf("moved warnings = %v", moved)
	}
	for _, want := range []string{"1792 byte(s) read", "1835 byte(s) now", "not established", "converting again"} {
		if !strings.Contains(moved[0], want) {
			t.Errorf("moved warning %q missing %q", moved[0], want)
		}
	}
	both := boundaryWarnings(&SourceBoundary{State: SourceBoundaryTaken, Bytes: 1835, ReadBytes: 1792, ReadCoverage: SourceBoundaryCoverageSizeMismatch, TerminatedRecordsEndBytes: 1792, UnterminatedTailBytes: 43})
	if len(both) != 2 {
		t.Errorf("both warnings = %v, want 2", both)
	}
}

func TestSourceRecordsAreLinesAsksTheProvidersOwnDeclarations(t *testing.T) {
	reader := NewSourceReader(fixtureConfig(t))
	for _, tc := range []struct {
		provider string
		want     bool
	}{
		{"claude", true},
		{"codex", true},
		{string(parser.AgentQwenPaw), false},
		{string(parser.AgentCodeBuddy), false},
		{string(parser.AgentDeepSeekHarness), false},
		{"no-such-provider", false},
		{"", false},
	} {
		if got := sourceRecordsAreLines(reader, tc.provider); got != tc.want {
			t.Errorf("sourceRecordsAreLines(%q) = %v, want %v", tc.provider, got, tc.want)
		}
	}
	if sourceRecordsAreLines(nil, "claude") {
		t.Error("nil reader claimed line records")
	}
}
