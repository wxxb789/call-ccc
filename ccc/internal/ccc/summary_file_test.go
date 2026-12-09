package ccc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSummaryExternalArtifactRefusesATamperedOrUnknownRecord(t *testing.T) {
	read := summaryTestConversation()
	base, span, err := newSummaryArtifact(read, []int{0, 1, 2, 3, 4}, SummaryStyleBrief, SummaryOriginGenerated)
	if err != nil {
		t.Fatalf("building the artifact: %v", err)
	}
	base.BodyMarkdown = renderSummaryBody(base, span)
	base.BodyBytes = len(base.BodyMarkdown)
	base.BodySHA256 = fullSHA256(base.BodyMarkdown)
	cases := []struct {
		name   string
		mutate func(*SummaryArtifact)
		want   string
	}{
		{name: "tampered-sha", mutate: func(a *SummaryArtifact) { a.BodySHA256 = strings.Repeat("0", 64) },
			want: "body_sha256"},
		{name: "wrong-bytes", mutate: func(a *SummaryArtifact) { a.BodyBytes++ }, want: "body_bytes"},
		{name: "missing-bytes", mutate: func(a *SummaryArtifact) { a.BodyBytes = 0 }, want: "body_bytes"},
		{name: "unknown-style", mutate: func(a *SummaryArtifact) { a.Style = "verbose" }, want: "style"},
		{name: "empty-style", mutate: func(a *SummaryArtifact) { a.Style = "" }, want: "style"},
		{name: "unknown-origin", mutate: func(a *SummaryArtifact) { a.Origin = "handwritten" }, want: "origin"},
		{name: "empty-origin", mutate: func(a *SummaryArtifact) { a.Origin = "" }, want: "origin"},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			artifact := base
			item.mutate(&artifact)
			encoded, err := json.Marshal(artifact)
			if err != nil {
				t.Fatalf("encoding the artifact: %v", err)
			}
			path := filepath.Join(t.TempDir(), item.name+".json")
			if err := os.WriteFile(path, encoded, 0o600); err != nil {
				t.Fatal(err)
			}
			_, err = runSummary(read, read, nil, "", ContinueOptions{
				Ref: Ref{Provider: "claude", ID: "summary-session"}, Target: TargetCodex,
				SummaryFile: &path,
			})
			if !errors.Is(err, ErrSummaryInputInvalid) {
				t.Fatalf("error = %v, want ErrSummaryInputInvalid", err)
			}
			if !strings.Contains(err.Error(), item.want) {
				t.Errorf("error = %v, want it to name %q", err, item.want)
			}
		})
	}
}

func TestSummaryExternalPlainTextMayStartWithABrace(t *testing.T) {
	read := summaryTestConversation()
	directory := t.TempDir()
	prose := "{retry policy}: four attempts, no more.\n"
	path := filepath.Join(directory, "handoff.md")
	if err := os.WriteFile(path, []byte(prose), 0o600); err != nil {
		t.Fatal(err)
	}
	run, err := runSummary(read, read, nil, "", ContinueOptions{
		Ref: Ref{Provider: "claude", ID: "summary-session"}, Target: TargetCodex, SummaryFile: &path,
	})
	if err != nil {
		t.Fatalf("carrying a plain-text summary that starts with a brace: %v", err)
	}
	if run.artifact.Origin != SummaryOriginExternalFile || run.artifact.Style != SummaryStyleExternal {
		t.Errorf("plain-text provenance = origin %q style %q", run.artifact.Origin, run.artifact.Style)
	}
	if run.artifact.BodyMarkdown != prose || run.report.InputFile != "handoff.md" {
		t.Errorf("plain-text body = %q, input = %q", run.artifact.BodyMarkdown, run.report.InputFile)
	}
	object := filepath.Join(directory, "claims.md")
	if err := os.WriteFile(object, []byte(`{"note":"handoff"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = runSummary(read, read, nil, "", ContinueOptions{
		Ref: Ref{Provider: "claude", ID: "summary-session"}, Target: TargetCodex, SummaryFile: &object,
	})
	if !errors.Is(err, ErrSummaryInputInvalid) || !strings.Contains(err.Error(), "schema") {
		t.Errorf("a JSON object that is not a summary artifact error = %v, want the schema refusal", err)
	}
}

func TestSummaryOversizedFileNamesItsOwnSize(t *testing.T) {
	read := summaryTestConversation()
	path := filepath.Join(t.TempDir(), "large.md")
	if err := os.WriteFile(path, []byte(strings.Repeat("a", 300)), 0o600); err != nil {
		t.Fatal(err)
	}
	max := summaryMinMaxBytes
	_, err := runSummary(read, read, nil, "", ContinueOptions{
		Ref: Ref{Provider: "claude", ID: "summary-session"}, Target: TargetCodex,
		SummaryFile: &path, SummaryMaxBytes: &max,
	})
	if !errors.Is(err, ErrSummaryInputInvalid) {
		t.Fatalf("error = %v, want ErrSummaryInputInvalid", err)
	}
	if !strings.Contains(err.Error(), "300 byte(s)") {
		t.Errorf("error = %v, want the file's own 300 bytes reported", err)
	}
	if strings.Contains(err.Error(), "257 byte(s)") {
		t.Errorf("error = %v, want the read's bounded length not reported as the file's size", err)
	}
}

func TestSummaryKeepsRawSourceIdentityAndSpellsItInTheEnvelope(t *testing.T) {
	read := summaryTestConversation()
	read.Source.SessionID = "weird id=x[1]"
	artifact, _, err := newSummaryArtifact(read, []int{0}, SummaryStyleBrief, SummaryOriginGenerated)
	if err != nil {
		t.Fatalf("building the artifact: %v", err)
	}
	artifact.BodyMarkdown = "the handoff\n"
	artifact.BodyBytes = len(artifact.BodyMarkdown)
	artifact.BodySHA256 = fullSHA256(artifact.BodyMarkdown)
	if artifact.Source.SessionID != read.Source.SessionID {
		t.Errorf("artifact session = %q, want the read's own %q",
			artifact.Source.SessionID, read.Source.SessionID)
	}
	envelope := artifact.Envelope()
	firstLine, _, _ := strings.Cut(envelope, "\n")
	if !strings.Contains(firstLine, "source=claude:weird%20id%3Dx%5B1%5D") {
		t.Errorf("envelope = %q, want the source token percent-encoded losslessly", firstLine)
	}
	encoded, err := json.Marshal(artifact)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "artifact.json")
	if err := os.WriteFile(path, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadSummaryFile(path, summaryDefaultMaxBytes, read)
	if err != nil {
		t.Fatalf("loading the artifact it just wrote: %v", err)
	}
	if loaded.body != artifact.BodyMarkdown || loaded.style != SummaryStyleBrief {
		t.Errorf("loaded body/style = %q/%q, want the artifact's own", loaded.body, loaded.style)
	}
}

func summaryLongSession(records int) Conversation {
	messages := make([]Message, 0, records)
	previous := ""
	for index := 0; index < records; index++ {
		role := "user"
		if index%2 == 1 {
			role = "assistant"
		}
		message := Message{
			Ordinal: index, Role: role, DialogueProjected: true,
			Dialogue:   fmt.Sprintf("turn %d of the long session", index),
			SourceUUID: fmt.Sprintf("m%04d", index),
		}
		if previous != "" {
			message.SourceParentUUID = previous
		}
		previous = message.SourceUUID
		messages = append(messages, message)
	}
	return Conversation{
		Source:   SourceIdentity{Provider: "claude", SessionID: "long-session", Cwd: "/work/example"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: messages,
	}
}

// TestSummaryArtifactContainerOutgrowsTheBodyBudget pins the two bounds apart: a `ccc-summary/v1`
// artifact states one provenance entry per summarized record, so a brief summary of a long session is a
// small body inside a container far above --summary-max-bytes. Reading that container at the body's
// budget would refuse the very artifact `ccc summarize --json` just wrote, even at the largest budget.
func TestSummaryArtifactContainerOutgrowsTheBodyBudget(t *testing.T) {
	read := summaryLongSession(1200)
	ceiling := summaryMaxMaxBytes
	artifact, err := SummarizeSource(context.Background(), SummarizeOptions{
		Ref:    Ref{Provider: read.Source.Provider, ID: read.Source.SessionID},
		Reader: &summaryFakeReader{conversation: read},
		Style:  SummaryStyleBrief, MaxBytes: &ceiling,
	})
	if err != nil {
		t.Fatalf("summarizing the long session: %v", err)
	}
	encoded, err := json.Marshal(artifact)
	if err != nil {
		t.Fatalf("encoding the artifact: %v", err)
	}
	if len(encoded) <= summaryMaxMaxBytes {
		t.Fatalf("the artifact is %d bytes, not above the %d-byte body budget: the case proves nothing",
			len(encoded), summaryMaxMaxBytes)
	}
	if artifact.BodyBytes > ceiling {
		t.Fatalf("the artifact's body is %d bytes, above the %d-byte budget", artifact.BodyBytes, ceiling)
	}
	directory := t.TempDir()
	path := filepath.Join(directory, "artifact.json")
	if err := os.WriteFile(path, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	run, err := runSummary(read, read, nil, "", ContinueOptions{
		Ref: Ref{Provider: read.Source.Provider, ID: read.Source.SessionID}, Target: TargetCodex,
		SummaryFile: &path, SummaryMaxBytes: &ceiling,
	})
	if err != nil {
		t.Fatalf("carrying a %d-byte artifact whose %d-byte body fits the budget: %v",
			len(encoded), artifact.BodyBytes, err)
	}
	if run.artifact.Origin != SummaryOriginExternalFile ||
		run.artifact.BodyMarkdown != artifact.BodyMarkdown ||
		run.report.InputFile != filepath.Base(path) {
		t.Errorf("carried artifact = origin %q, body %d bytes, input %q",
			run.artifact.Origin, len(run.artifact.BodyMarkdown), run.report.InputFile)
	}

	oversized := artifact
	oversized.BodyMarkdown = strings.Repeat("a", ceiling+1)
	oversized.BodyBytes = len(oversized.BodyMarkdown)
	oversized.BodySHA256 = fullSHA256(oversized.BodyMarkdown)
	overBody, err := json.Marshal(oversized)
	if err != nil {
		t.Fatalf("encoding the oversized body: %v", err)
	}
	overPath := filepath.Join(directory, "over-body.json")
	if err := os.WriteFile(overPath, overBody, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = runSummary(read, read, nil, "", ContinueOptions{
		Ref: Ref{Provider: read.Source.Provider, ID: read.Source.SessionID}, Target: TargetCodex,
		SummaryFile: &overPath, SummaryMaxBytes: &ceiling,
	})
	if !errors.Is(err, ErrSummaryInputInvalid) ||
		!strings.Contains(err.Error(), "--summary-max-bytes") {
		t.Errorf("an artifact holding a %d-byte body error = %v, want the budget refusal",
			len(oversized.BodyMarkdown), err)
	}

	huge := filepath.Join(directory, "huge.json")
	file, err := os.Create(huge)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(int64(summaryFileContainerMaxBytes) + 1); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	_, err = runSummary(read, read, nil, "", ContinueOptions{
		Ref: Ref{Provider: read.Source.Provider, ID: read.Source.SessionID}, Target: TargetCodex,
		SummaryFile: &huge, SummaryMaxBytes: &ceiling,
	})
	if !errors.Is(err, ErrSummaryInputInvalid) ||
		!strings.Contains(err.Error(), fmt.Sprintf("%d-byte container", summaryFileContainerMaxBytes)) {
		t.Errorf("a container above the safety cap error = %v, want the container refusal", err)
	}
}

func TestSummaryMarkdownEnvelopeRoundTripsAtMaxBudgetWithoutDoubleWrapping(t *testing.T) {
	read := summaryLongSession(1200)
	ceiling := summaryMaxMaxBytes
	artifact, err := SummarizeSource(context.Background(), SummarizeOptions{
		Ref:    Ref{Provider: read.Source.Provider, ID: read.Source.SessionID},
		Reader: &summaryFakeReader{conversation: read},
		Style:  SummaryStyleEvidence, MaxBytes: &ceiling,
	})
	if err != nil {
		t.Fatalf("summarizing the long session: %v", err)
	}
	if !artifact.Truncated || artifact.BodyBytes > ceiling {
		t.Fatalf("artifact truncated=%v body=%d, want a body right at the %d-byte budget",
			artifact.Truncated, artifact.BodyBytes, ceiling)
	}
	exported := artifact.Envelope() + "\n"
	if len(exported) <= ceiling {
		t.Fatalf("exported markdown is %d bytes, not above %d: the case proves nothing",
			len(exported), ceiling)
	}
	directory := t.TempDir()
	exportedPath := filepath.Join(directory, "summary.md")
	if err := os.WriteFile(exportedPath, []byte(exported), 0o600); err != nil {
		t.Fatal(err)
	}
	run, err := runSummary(read, read, nil, "", ContinueOptions{
		Ref: Ref{Provider: read.Source.Provider, ID: read.Source.SessionID}, Target: TargetCodex,
		SummaryFile: &exportedPath, SummaryMaxBytes: &ceiling,
	})
	if err != nil {
		t.Fatalf("re-importing a %d-byte markdown export whose %d-byte body fits the budget: %v",
			len(exported), artifact.BodyBytes, err)
	}
	if run.artifact.Origin != SummaryOriginExternalFile || run.artifact.Style != SummaryStyleEvidence {
		t.Errorf("round-tripped provenance = origin %q style %q", run.artifact.Origin, run.artifact.Style)
	}
	if run.artifact.BodyMarkdown != artifact.BodyMarkdown {
		t.Errorf("round-tripped body length = %d, want exact %d-byte exported body",
			len(run.artifact.BodyMarkdown), len(artifact.BodyMarkdown))
	}
	emitted := run.artifact.Envelope()
	if count := strings.Count(emitted, "[ccc:summary schema="); count != 1 {
		t.Errorf("emitted envelope opened [ccc:summary schema= %d time(s), want 1 (no double wrapping)", count)
	}
	if count := strings.Count(emitted, "[/ccc:summary]"); count != 1 {
		t.Errorf("emitted envelope closed [/ccc:summary] %d time(s), want 1", count)
	}

	plainOver := filepath.Join(directory, "plain-over.md")
	if err := os.WriteFile(plainOver, []byte(strings.Repeat("x", ceiling+1)), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = runSummary(read, read, nil, "", ContinueOptions{
		Ref: Ref{Provider: read.Source.Provider, ID: read.Source.SessionID}, Target: TargetCodex,
		SummaryFile: &plainOver, SummaryMaxBytes: &ceiling,
	})
	if !errors.Is(err, ErrSummaryInputInvalid) ||
		!strings.Contains(err.Error(), "--summary-max-bytes") {
		t.Errorf("plain text above max budget error = %v, want ErrSummaryInputInvalid naming --summary-max-bytes", err)
	}

	cases := []struct {
		name    string
		content string
		want    string
	}{
		{
			name:    "tampered-sha",
			content: strings.Replace(exported, "summary_sha256="+prefix8(artifact.BodySHA256), "summary_sha256=00000000", 1),
			want:    "summary_sha256",
		},
		{
			name:    "mismatched-source",
			content: strings.Replace(exported, "source=claude:long-session", "source=claude:other-session", 1),
			want:    "does not match the source session",
		},
		{
			name: "body-over-budget",
			content: func() string {
				over := artifact
				over.BodyMarkdown = strings.Repeat("b", ceiling+1)
				over.BodyBytes = len(over.BodyMarkdown)
				over.BodySHA256 = fullSHA256(over.BodyMarkdown)
				return over.Envelope() + "\n"
			}(),
			want: "--summary-max-bytes",
		},
		{
			name:    "unknown-style",
			content: strings.Replace(exported, "style=evidence", "style=verbose", 1),
			want:    "style",
		},
		{
			name:    "empty-summary-sha256",
			content: strings.Replace(exported, "summary_sha256="+prefix8(artifact.BodySHA256), "summary_sha256=", 1),
			want:    "malformed header field",
		},
		{
			name:    "missing-closing-bracket",
			content: strings.Replace(exported, "]\n", "\n", 1),
			want:    "missing ']'",
		},
		{
			name:    "missing-closing-marker",
			content: strings.TrimSuffix(exported, "\n[/ccc:summary]\n"),
			want:    "closing [/ccc:summary]",
		},
		{
			name:    "bare-header-token",
			content: strings.Replace(exported, "origin=generated", "origin", 1),
			want:    "malformed header field",
		},
		{
			name:    "single-line-header-claim",
			content: "[ccc:summary schema=ccc-summary/v1]\n",
			want:    "closing [/ccc:summary]",
		},
		{
			name:    "tab-in-header-field",
			content: strings.Replace(exported, "ordinals=0-1199", "ordinals=0\tBROKEN", 1),
			want:    "malformed header field",
		},
		{
			name:    "control-in-header-field",
			content: strings.Replace(exported, "ordinals=0-1199", "ordinals=0\x001", 1),
			want:    "malformed header field",
		},
		{
			name:    "cr-in-header-field",
			content: strings.Replace(exported, "ordinals=0-1199", "ordinals=0\r1", 1),
			want:    "malformed header field",
		},
		{
			name:    "nbsp-in-header-field",
			content: strings.Replace(exported, "ordinals=0-1199", "ordinals=0\u00a01", 1),
			want:    "malformed header field",
		},
		{
			name:    "bracket-in-header-field",
			content: strings.Replace(exported, "ordinals=0-1199", "ordinals=0]1", 1),
			want:    "malformed header field",
		},
		{
			name:    "extra-equals-in-header-field",
			content: strings.Replace(exported, "ordinals=0-1199", "ordinals=0=1", 1),
			want:    "malformed header field",
		},
		{
			name:    "unknown-header-field",
			content: strings.Replace(exported, "ordinals=0-1199", "ordinals=0-1199 extra=1", 1),
			want:    "unknown header field",
		},
		{
			name:    "consecutive-spaces-in-header",
			content: strings.Replace(exported, "origin=generated ", "origin=generated  ", 1),
			want:    "malformed header spacing",
		},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			badPath := filepath.Join(directory, item.name+".md")
			if err := os.WriteFile(badPath, []byte(item.content), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := runSummary(read, read, nil, "", ContinueOptions{
				Ref: Ref{Provider: read.Source.Provider, ID: read.Source.SessionID}, Target: TargetCodex,
				SummaryFile: &badPath, SummaryMaxBytes: &ceiling,
			})
			if !errors.Is(err, ErrSummaryInputInvalid) || !strings.Contains(err.Error(), item.want) {
				t.Errorf("%s error = %v, want ErrSummaryInputInvalid naming %q", item.name, err, item.want)
			}
		})
	}
}

func TestSummaryMarkdownEnvelopeSourceTokenIsLosslessAndReversible(t *testing.T) {
	directory := t.TempDir()

	t.Run("space-vs-underscore-does-not-collide", func(t *testing.T) {
		sourceRead := summaryTestConversation()
		sourceRead.Source.SessionID = "topic one"
		artifact, _, err := newSummaryArtifact(sourceRead, []int{0}, SummaryStyleBrief, SummaryOriginGenerated)
		if err != nil {
			t.Fatalf("building artifact: %v", err)
		}
		artifact.BodyMarkdown = "handoff body\n"
		artifact.BodyBytes = len(artifact.BodyMarkdown)
		artifact.BodySHA256 = fullSHA256(artifact.BodyMarkdown)

		path := filepath.Join(directory, "topic-one.md")
		if err := os.WriteFile(path, []byte(artifact.Envelope()+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		targetRead := summaryTestConversation()
		targetRead.Source.SessionID = "topic_one"
		_, err = loadSummaryFile(path, summaryDefaultMaxBytes, targetRead)
		if !errors.Is(err, ErrSummaryInputInvalid) {
			t.Fatalf("importing 'topic one' summary into 'topic_one' error = %v, want ErrSummaryInputInvalid", err)
		}
		if !strings.Contains(err.Error(), "does not match the source session") {
			t.Errorf("error = %v, want source session mismatch named", err)
		}
	})

	roundTripIDs := []struct {
		name      string
		sessionID string
	}{
		{name: "trailing-space", sessionID: "session-42 "},
		{name: "leading-space", sessionID: " session-42"},
		{name: "nbsp", sessionID: "session\u00a042"},
		{name: "specials-and-percent", sessionID: "a:b=c[1]%20 d"},
		{name: "normal-ascii", sessionID: "abc-123_def.45/6"},
	}
	for _, tc := range roundTripIDs {
		t.Run("roundtrip-"+tc.name, func(t *testing.T) {
			read := summaryTestConversation()
			read.Source.SessionID = tc.sessionID
			artifact, _, err := newSummaryArtifact(read, []int{0}, SummaryStyleBrief, SummaryOriginGenerated)
			if err != nil {
				t.Fatalf("building artifact: %v", err)
			}
			artifact.BodyMarkdown = "round-trip body\n"
			artifact.BodyBytes = len(artifact.BodyMarkdown)
			artifact.BodySHA256 = fullSHA256(artifact.BodyMarkdown)

			envelope := artifact.Envelope() + "\n"
			if tc.name == "normal-ascii" && !strings.Contains(envelope, "source=claude:abc-123_def.45/6 ") {
				t.Errorf("normal ASCII ID was unexpectedly escaped in %q", envelope)
			}
			path := filepath.Join(directory, tc.name+".md")
			if err := os.WriteFile(path, []byte(envelope), 0o600); err != nil {
				t.Fatal(err)
			}
			loaded, err := loadSummaryFile(path, summaryDefaultMaxBytes, read)
			if err != nil {
				t.Fatalf("round-tripping %q through loadSummaryFile: %v", tc.sessionID, err)
			}
			if loaded.body != artifact.BodyMarkdown || loaded.style != SummaryStyleBrief {
				t.Errorf("loaded = (%q, %q), want (%q, %q)", loaded.body, loaded.style, artifact.BodyMarkdown, SummaryStyleBrief)
			}
		})
	}
}

func TestSummaryMarkdownEnvelopeAllSpaceHeaderFailsWithoutLargeAllocation(t *testing.T) {
	read := summaryTestConversation()
	// A 1 MiB all-space header would allocate ~16 MiB under strings.Split before inspecting a token.
	allSpace := "[ccc:summary " + strings.Repeat(" ", 1<<20) + "]\nbody\n[/ccc:summary]\n"
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, claimed, err := parseSummaryMarkdownEnvelope("spaces.md", allSpace, summaryDefaultMaxBytes, read)
	runtime.ReadMemStats(&after)
	if !claimed || !errors.Is(err, ErrSummaryInputInvalid) ||
		!strings.Contains(err.Error(), "malformed header spacing") {
		t.Fatalf("all-space header = (claimed=%v, err=%v), want malformed header spacing", claimed, err)
	}
	if delta := after.TotalAlloc - before.TotalAlloc; delta > 64<<10 {
		t.Errorf("all-space header allocated %d bytes, want O(1) lazy scan", delta)
	}
}

func TestSummaryFileErrorsBoundUntrustedFields(t *testing.T) {
	read := summaryTestConversation()
	bigText := strings.Repeat("a", 1<<20)
	bigNUL := strings.Repeat("\x00", 1<<20)
	envelopeCases := []struct {
		name    string
		content string
		want    string
	}{
		{
			name:    "malformed-token-with-nul",
			content: "[ccc:summary " + bigNUL + "]\nbody\n[/ccc:summary]\n",
			want:    "malformed header field at index 0",
		},
		{
			name:    "malformed-value-with-nul",
			content: "[ccc:summary schema=" + bigNUL + "]\nbody\n[/ccc:summary]\n",
			want:    "malformed header field at index 0",
		},
		{
			name:    "unknown-key",
			content: "[ccc:summary " + bigText + "=1]\nbody\n[/ccc:summary]\n",
			want:    "unknown header field at index 0",
		},
		{
			name:    "unknown-schema",
			content: "[ccc:summary schema=" + bigText + " origin=generated style=brief source=claude:summary-session summary_sha256=00000000]\nbody\n[/ccc:summary]\n",
			want:    "schema is not",
		},
		{
			name:    "unknown-origin",
			content: "[ccc:summary schema=ccc-summary/v1 origin=" + bigText + " style=brief source=claude:summary-session summary_sha256=00000000]\nbody\n[/ccc:summary]\n",
			want:    "origin is neither",
		},
		{
			name:    "unknown-style",
			content: "[ccc:summary schema=ccc-summary/v1 origin=generated style=" + bigText + " source=claude:summary-session summary_sha256=00000000]\nbody\n[/ccc:summary]\n",
			want:    "style is not one of",
		},
		{
			name:    "malformed-source-provider",
			content: "[ccc:summary schema=ccc-summary/v1 origin=generated style=brief source=" + bigText + "%ZZ:summary-session summary_sha256=00000000]\nbody\n[/ccc:summary]\n",
			want:    "malformed source provider token",
		},
		{
			name:    "malformed-source-session",
			content: "[ccc:summary schema=ccc-summary/v1 origin=generated style=brief source=claude:" + bigText + "%ZZ summary_sha256=00000000]\nbody\n[/ccc:summary]\n",
			want:    "malformed source session token",
		},
		{
			name:    "mismatched-source",
			content: "[ccc:summary schema=ccc-summary/v1 origin=generated style=brief source=claude:" + bigText + " summary_sha256=00000000]\nbody\n[/ccc:summary]\n",
			want:    "does not match the source session",
		},
		{
			name:    "mismatched-summary-sha256",
			content: "[ccc:summary schema=ccc-summary/v1 origin=generated style=brief source=claude:summary-session summary_sha256=" + bigText + "]\nbody\n[/ccc:summary]\n",
			want:    "summary_sha256 does not match",
		},
	}
	for _, tc := range envelopeCases {
		t.Run("envelope/"+tc.name, func(t *testing.T) {
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			_, claimed, err := parseSummaryMarkdownEnvelope("bad.md", tc.content, summaryDefaultMaxBytes, read)
			runtime.ReadMemStats(&after)
			if !claimed || !errors.Is(err, ErrSummaryInputInvalid) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("parseSummaryMarkdownEnvelope = (claimed=%v, err=%v), want %q", claimed, err, tc.want)
			}
			if len(err.Error()) >= 256 {
				t.Errorf("error length = %d, want < 256 bytes", len(err.Error()))
			}
			// Malformed-header paths must not allocate proportionally to the 1 MiB token.
			if strings.HasPrefix(tc.name, "malformed-token") ||
				strings.HasPrefix(tc.name, "malformed-value") ||
				tc.name == "unknown-key" {
				if delta := after.TotalAlloc - before.TotalAlloc; delta > 64<<10 {
					t.Errorf("allocated %d bytes for 1 MiB header token, want O(1)", delta)
				}
			}
		})
	}

	directory := t.TempDir()
	artifact, _, err := newSummaryArtifact(read, []int{0}, SummaryStyleBrief, SummaryOriginGenerated)
	if err != nil {
		t.Fatalf("building artifact: %v", err)
	}
	artifact.BodyMarkdown = "handoff body\n"
	artifact.BodyBytes = len(artifact.BodyMarkdown)
	artifact.BodySHA256 = fullSHA256(artifact.BodyMarkdown)
	artifactCases := []struct {
		name   string
		mutate func(*SummaryArtifact)
		want   string
	}{
		{name: "schema", mutate: func(a *SummaryArtifact) { a.Schema = bigText }, want: "schema"},
		{name: "origin", mutate: func(a *SummaryArtifact) { a.Origin = bigText }, want: "origin"},
		{name: "style", mutate: func(a *SummaryArtifact) { a.Style = bigText }, want: "style"},
		{name: "source", mutate: func(a *SummaryArtifact) { a.Source.SessionID = bigText }, want: "does not match the source session"},
		{name: "body-sha256", mutate: func(a *SummaryArtifact) { a.BodySHA256 = bigText }, want: "body_sha256"},
	}
	for _, tc := range artifactCases {
		t.Run("artifact/"+tc.name, func(t *testing.T) {
			bad := artifact
			tc.mutate(&bad)
			encoded, err := json.Marshal(bad)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(directory, tc.name+".json")
			if err := os.WriteFile(path, encoded, 0o600); err != nil {
				t.Fatal(err)
			}
			_, err = loadSummaryFile(path, summaryDefaultMaxBytes, read)
			if !errors.Is(err, ErrSummaryInputInvalid) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("loadSummaryFile error = %v, want %q", err, tc.want)
			}
			if len(err.Error()) >= 256+len(path) {
				t.Errorf("error length = %d (path %d), want O(1) bounded message", len(err.Error()), len(path))
			}
		})
	}

	t.Run("artifact/huge-body-bytes-literal", func(t *testing.T) {
		hugeDigits := strings.Repeat("9", 1<<20)
		raw := fmt.Sprintf(`{"schema":%q,"body_bytes":%s}`, SummarySchema, hugeDigits)
		path := filepath.Join(directory, "huge-body-bytes.json")
		if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := loadSummaryFile(path, summaryDefaultMaxBytes, read)
		if !errors.Is(err, ErrSummaryInputInvalid) || !strings.Contains(err.Error(), "is not valid JSON") {
			t.Fatalf("loadSummaryFile error = %v, want invalid JSON error", err)
		}
		if len(err.Error()) >= 256+len(path) {
			t.Errorf("error length = %d (path %d), want O(1) bounded message", len(err.Error()), len(path))
		}
	})

	t.Run("artifact/huge-read-session-id-mismatch", func(t *testing.T) {
		hugeRead := read
		hugeRead.Source.SessionID = bigText
		encoded, err := json.Marshal(artifact)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(directory, "huge-read-session.json")
		if err := os.WriteFile(path, encoded, 0o600); err != nil {
			t.Fatal(err)
		}
		_, err = loadSummaryFile(path, summaryDefaultMaxBytes, hugeRead)
		if !errors.Is(err, ErrSummaryInputInvalid) || !strings.Contains(err.Error(), "does not match the source session") {
			t.Fatalf("loadSummaryFile error = %v, want source session mismatch", err)
		}
		if len(err.Error()) >= 256 {
			t.Errorf("error length = %d, want < 256 bytes", len(err.Error()))
		}
	})

	t.Run("envelope/huge-read-session-id-mismatch", func(t *testing.T) {
		hugeRead := read
		hugeRead.Source.SessionID = bigText
		content := artifact.Envelope() + "\n"
		_, claimed, err := parseSummaryMarkdownEnvelope("mismatch.md", content, summaryDefaultMaxBytes, hugeRead)
		if !claimed || !errors.Is(err, ErrSummaryInputInvalid) || !strings.Contains(err.Error(), "does not match the source session") {
			t.Fatalf("parseSummaryMarkdownEnvelope = (claimed=%v, err=%v), want source session mismatch", claimed, err)
		}
		if len(err.Error()) >= 256 {
			t.Errorf("error length = %d, want < 256 bytes", len(err.Error()))
		}
	})
}
