package ccc

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestContinueFromPiKeepsACompactedAndBranchedHistoryCoherent(t *testing.T) {
	conv := readFixtureConversation(t, piHistoryFixtureRef)
	boundaries := 0
	for _, msg := range conv.Messages {
		if msg.IsCompactBoundary {
			boundaries++
			if strings.TrimSpace(msg.Content) == "" {
				t.Error("boundary carries no summary text")
			}
		}
	}
	if boundaries != 1 {
		t.Fatalf("source boundaries = %d, want 1", boundaries)
	}

	result, err := Continue(context.Background(), ContinueOptions{
		Ref: piHistoryFixtureRef, Target: TargetClaude, Config: fixtureConfig(t),
		TargetHome: t.TempDir(), TargetBinary: missingTargetBinary,
	})
	if err != nil {
		t.Fatalf("continuing history fixture: %v", err)
	}
	if result.Conversion.Carried.CompactionBoundaries != 1 ||
		lossCount(t, result.Conversion.Losses, "pre_compaction_history").Count == 0 ||
		result.Verification.Structure.State != VerificationStateVerified ||
		result.Verification.Structure.ReadBack.CompactionBoundaries != 1 {
		t.Fatalf("unexpected history result: conv=%+v struct=%+v", result.Conversion, result.Verification.Structure)
	}

	fixtureBytes, err := os.ReadFile(fixturePath(t, filepath.Join("pi", piHistoryFixtureRef.ID+".jsonl")))
	if err != nil {
		t.Fatalf("reading fixture: %v", err)
	}
	var prompts, fixtureTexts []string
	for _, line := range strings.Split(strings.TrimSpace(string(fixtureBytes)), "\n") {
		var d struct {
			Type    string `json:"type"`
			Message struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if err := json.Unmarshal([]byte(line), &d); err != nil {
			t.Fatalf("decoding fixture line: %v", err)
		}
		if d.Type != "message" {
			continue
		}
		if text := transcriptContentText(d.Message.Content); strings.TrimSpace(text) != "" {
			fixtureTexts = append(fixtureTexts, text)
			if d.Message.Role == "user" {
				prompts = append(prompts, text)
			}
		}
	}
	sourceWalk := transcriptWalkTexts(t, fixtureBytes)
	if len(prompts) != 2 || len(sourceWalk) != 3 {
		t.Fatalf("prompts=%d sourceWalk=%q", len(prompts), sourceWalk)
	}
	var abandoned []string
	for _, text := range fixtureTexts {
		if !slices.Contains(sourceWalk, text) {
			abandoned = append(abandoned, text)
		}
	}
	if len(abandoned) == 0 {
		t.Fatal("fixture holds no abandoned branch")
	}

	installedBytes, err := os.ReadFile(result.TargetSession.Path)
	if err != nil {
		t.Fatalf("reading installed transcript: %v", err)
	}
	targetWalk := transcriptWalkTexts(t, installedBytes)
	if !slices.Equal(targetWalk, sourceWalk) {
		t.Errorf("target walk = %q, want %q", targetWalk, sourceWalk)
	}
	promptsSeen := map[string]int{}
	for _, line := range strings.Split(strings.TrimSpace(string(installedBytes)), "\n") {
		var d struct {
			Type             string `json:"type"`
			IsCompactSummary bool   `json:"isCompactSummary"`
			Message          struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if err := json.Unmarshal([]byte(line), &d); err != nil {
			t.Fatalf("decoding installed line: %v", err)
		}
		if d.Type == "user" && !d.IsCompactSummary && isPlainTextContent(d.Message.Content) {
			promptsSeen[transcriptContentText(d.Message.Content)]++
		}
	}
	for _, text := range abandoned {
		if slices.Contains(targetWalk, text) || !strings.Contains(string(installedBytes), text) {
			t.Errorf("abandoned text %q onWalk=%v inFile=%v", text, slices.Contains(targetWalk, text), strings.Contains(string(installedBytes), text))
		}
	}
	if len(promptsSeen) != len(prompts) {
		t.Errorf("distinct prompts = %v, want %v", promptsSeen, prompts)
	}
	for _, p := range prompts {
		if promptsSeen[p] != 1 {
			t.Errorf("prompt %q seen %d times, want 1", p, promptsSeen[p])
		}
	}
}

func TestContinueFromTheArchiveKeepsAPiSessionsBranch(t *testing.T) {
	fixtureBytes, err := os.ReadFile(fixturePath(t, filepath.Join("pi", piHistoryFixtureRef.ID+".jsonl")))
	if err != nil {
		t.Fatalf("reading fixture: %v", err)
	}
	sourceWalk := transcriptWalkTexts(t, fixtureBytes)
	cfg, ref, archivePath := archiveAndRemovePiSource(t, piHistoryFixtureRef.ID,
		filepath.Join("-home-user-code-history", piHistoryFixtureRef.ID+".jsonl"), fixtureBytes)

	result, err := Continue(context.Background(), ContinueOptions{
		Ref: ref, Target: TargetPi, Config: cfg,
		TargetHome: t.TempDir(), TargetBinary: missingTargetBinary, ArchivePath: archivePath,
	})
	if err != nil || result.Conversion.ReadFrom != "archive" {
		t.Fatalf("archive continue: err=%v readFrom=%q", err, result.Conversion.ReadFrom)
	}
	installed, err := os.ReadFile(result.TargetSession.Path)
	if err != nil {
		t.Fatalf("reading installed: %v", err)
	}
	if got := transcriptWalkTexts(t, installed); !slices.Equal(got, sourceWalk) {
		t.Errorf("archive-backed walk = %q, want %q", got, sourceWalk)
	}
	warnings := strings.Join(result.Warnings, "\n")
	if !strings.Contains(warnings, "conversation's leaf was not established") ||
		!strings.Contains(warnings, "rather than from a source file of its own") {
		t.Errorf("warnings missing leaf disclosure: %v", result.Warnings)
	}
	if loss := lossCount(t, result.Conversion.Losses, "unresolved_source_parents"); loss.Count != 0 {
		t.Errorf("unresolved_source_parents = %d, want 0", loss.Count)
	}
}

func TestContinueFromTheArchiveKeepsAFoldedOutcomeOffAnAbandonedBranch(t *testing.T) {
	const sessionID = "01a1d100-2222-7333-8444-555566667777"
	source := []byte(strings.Join([]string{
		`{"cwd":"/home/user/code-history","id":"` + sessionID + `","timestamp":"2026-05-05T12:00:00.000Z","type":"session","version":3}`,
		`{"id":"u1","message":{"content":"start the build check","role":"user","timestamp":1795028401000},"parentId":null,"timestamp":"2026-05-05T12:00:01.000Z","type":"message"}`,
		`{"id":"a1","message":{"content":[{"type":"text","text":"running the check"},{"type":"toolCall","id":"call_1","name":"grep","arguments":{"pattern":"maxBackoff"}}],"role":"assistant","timestamp":1795028402000},"parentId":"u1","timestamp":"2026-05-05T12:00:02.000Z","type":"message"}`,
		`{"id":"r1","message":{"content":[{"type":"text","text":"internal/retry/config.go:41"}],"role":"toolResult","timestamp":1795028403000,"toolCallId":"call_1"},"parentId":"a1","timestamp":"2026-05-05T12:00:03.000Z","type":"message"}`,
		`{"id":"b1","message":{"content":[{"type":"text","text":"the cap is 30 seconds"}],"role":"assistant","timestamp":1795028404000},"parentId":"u1","timestamp":"2026-05-05T12:00:04.000Z","type":"message"}`,
	}, "\n") + "\n")
	sourceWalk := transcriptWalkTexts(t, source)
	if !slices.Equal(sourceWalk, []string{"start the build check", "the cap is 30 seconds"}) {
		t.Fatalf("source walk = %q", sourceWalk)
	}
	cfg, ref, archivePath := archiveAndRemovePiSource(t, sessionID, filepath.Join("-home-user-code-history", sessionID+".jsonl"), source)

	result, err := Continue(context.Background(), ContinueOptions{
		Ref: ref, Target: TargetPi, Config: cfg,
		TargetHome: t.TempDir(), TargetBinary: missingTargetBinary, ArchivePath: archivePath,
	})
	if err != nil || result.Conversion.ReadFrom != "archive" {
		t.Fatalf("err=%v readFrom=%q", err, result.Conversion.ReadFrom)
	}
	installed, err := os.ReadFile(result.TargetSession.Path)
	if err != nil {
		t.Fatalf("reading installed: %v", err)
	}
	if got := transcriptWalkTexts(t, installed); !slices.Equal(got, sourceWalk) {
		t.Errorf("walk = %q, want %q", got, sourceWalk)
	}
	if !strings.Contains(string(installed), "internal/retry/config.go:41") {
		t.Error("abandoned call outcome missing from converted file")
	}
	if loss := lossCount(t, result.Conversion.Losses, "unresolved_source_parents"); loss.Count != 0 {
		t.Errorf("unresolved_source_parents = %d, want 0", loss.Count)
	}
}

func TestContinueFromPiIntoCodexOmitsAnAbandonedBranch(t *testing.T) {
	fixtureBytes, err := os.ReadFile(fixturePath(t, filepath.Join("pi", piHistoryFixtureRef.ID+".jsonl")))
	if err != nil {
		t.Fatalf("reading fixture: %v", err)
	}
	sourceWalk := transcriptWalkTexts(t, fixtureBytes)
	result := continueCodex(t, ContinueOptions{Ref: piHistoryFixtureRef, Config: fixtureConfig(t)})
	omitted := lossCount(t, result.Conversion.Losses, "inactive_branch_records")
	if result.Installation.SourceCheckState != SourceCheckUnchanged ||
		omitted.Count != 3 || omitted.Disposition != DispositionOmitted ||
		result.Conversion.Carried.CompactionBoundaries != 0 ||
		result.Verification.Structure.State != VerificationStateVerified {
		t.Fatalf("unexpected codex branch result: omitted=%+v carried=%+v struct=%+v",
			omitted, result.Conversion.Carried, result.Verification.Structure)
	}
	if rb := result.Verification.Structure.ReadBack; rb.Messages != 3 || rb.UserMessages != 1 || rb.AssistantMessages != 2 {
		t.Errorf("read-back = %+v", rb)
	}
	installedBytes, err := os.ReadFile(result.TargetSession.Path)
	if err != nil {
		t.Fatalf("reading installed: %v", err)
	}
	if strings.Contains(string(installedBytes), `"compacted"`) {
		t.Error("off-line compaction record emitted into codex rollout")
	}
	for _, text := range sourceWalk {
		if !strings.Contains(string(installedBytes), text) {
			t.Errorf("active turn %q missing", text)
		}
	}
	for _, abandoned := range []string{"And the retry cap?", "Thirty seconds, in internal/retry/config.go."} {
		if strings.Contains(string(installedBytes), abandoned) {
			t.Errorf("abandoned turn %q present in linear rollout", abandoned)
		}
	}
}

func TestPiHistoryFixtureBranchIsNotOnTheActivePath(t *testing.T) {
	data, err := os.ReadFile(fixturePath(t, filepath.Join("pi", piHistoryFixtureRef.ID+".jsonl")))
	if err != nil {
		t.Fatalf("reading fixture: %v", err)
	}
	type entry struct {
		Type     string  `json:"type"`
		ID       string  `json:"id"`
		ParentID *string `json:"parentId"`
		Message  struct {
			Role string `json:"role"`
		} `json:"message"`
	}
	var entries []entry
	byID := map[string]entry{}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var d entry
		if err := json.Unmarshal([]byte(line), &d); err != nil {
			t.Fatalf("decoding fixture line: %v", err)
		}
		if d.Type != "session" {
			entries = append(entries, d)
			byID[d.ID] = d
		}
	}
	onPath := map[string]bool{}
	for cursor := entries[len(entries)-1].ID; cursor != ""; {
		onPath[cursor] = true
		if byID[cursor].ParentID == nil {
			break
		}
		cursor = *byID[cursor].ParentID
	}
	var offPath []string
	offMsgs, offUsers := 0, 0
	for _, item := range entries {
		if onPath[item.ID] {
			continue
		}
		offPath = append(offPath, item.ID)
		if item.Type == "message" {
			offMsgs++
			if item.Message.Role == "user" {
				offUsers++
			}
		}
	}
	if len(offPath) == 0 || offMsgs == 0 || offUsers == 0 {
		t.Fatalf("offPath=%d offMsgs=%d offUsers=%d, want all > 0", len(offPath), offMsgs, offUsers)
	}
	for _, id := range offPath {
		reaches := false
		for cursor, steps := id, 0; cursor != "" && steps < len(entries); steps++ {
			if onPath[cursor] {
				reaches = true
				break
			}
			item, ok := byID[cursor]
			if !ok || item.ParentID == nil {
				break
			}
			cursor = *item.ParentID
		}
		if !reaches {
			t.Errorf("off-path entry %s never reaches active path", id)
		}
	}
}

func TestPiBranchSwitchFixtureEndsOffTheReadsLastRecord(t *testing.T) {
	data, err := os.ReadFile(fixturePath(t, filepath.Join("pi", piBranchSwitchFixtureRef.ID+".jsonl")))
	if err != nil {
		t.Fatalf("reading fixture: %v", err)
	}
	var last struct {
		Type     string  `json:"type"`
		ID       string  `json:"id"`
		ParentID *string `json:"parentId"`
		FromID   string  `json:"fromId"`
		Summary  string  `json:"summary"`
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &last); err != nil {
		t.Fatalf("decoding last line: %v", err)
	}
	if last.Type != "branch_summary" || last.Summary == "" || last.FromID == "" || last.ParentID == nil {
		t.Fatalf("unexpected last entry: %+v", last)
	}
	conv := readFixtureConversation(t, piBranchSwitchFixtureRef)
	lastRead := conv.Messages[len(conv.Messages)-1]
	if lastRead.SourceUUID != last.FromID || lastRead.SourceUUID == *last.ParentID {
		t.Fatalf("lastRead=%s fromId=%s parentId=%s", lastRead.SourceUUID, last.FromID, *last.ParentID)
	}
	held := false
	for _, m := range conv.Messages {
		if m.SourceUUID == *last.ParentID {
			held = true
		}
	}
	if !held {
		t.Errorf("read does not hold continued entry %s", *last.ParentID)
	}
}

func TestContinueIntoPiKeepsABranchedSourcesOwnConversation(t *testing.T) {
	fixture, err := os.ReadFile(fixturePath(t, filepath.Join("pi", piHistoryFixtureRef.ID+".jsonl")))
	if err != nil {
		t.Fatalf("reading fixture: %v", err)
	}
	result, err := Continue(context.Background(), ContinueOptions{
		Ref: piHistoryFixtureRef, Target: TargetPi, Config: fixtureConfig(t),
		TargetHome: t.TempDir(), TargetBinary: missingTargetBinary,
	})
	if err != nil {
		t.Fatalf("continuing history fixture into Pi: %v", err)
	}
	installed, err := os.ReadFile(result.TargetSession.Path)
	if err != nil {
		t.Fatalf("reading installed: %v", err)
	}
	sourceWalk := piModelVisibleRoles(fixture)
	targetWalk := piModelVisibleRoles(installed)
	if !slices.Equal(sourceWalk, []string{"user", "assistant", "assistant"}) || !slices.Equal(targetWalk, sourceWalk) {
		t.Fatalf("sourceWalk=%v targetWalk=%v", sourceWalk, targetWalk)
	}
	lines := decodePiSession(t, installed)
	texts := piEntryTexts(t, lines)
	onPath := piWalkIDs(t, lines)
	walkTexts := map[string]bool{}
	for id := range onPath {
		walkTexts[texts[id]] = true
	}
	for _, abandoned := range []string{"And the retry cap?", "Thirty seconds, in internal/retry/config.go."} {
		if !strings.Contains(string(installed), abandoned) || walkTexts[abandoned] {
			t.Errorf("abandoned %q inFile=%v onWalk=%v", abandoned, strings.Contains(string(installed), abandoned), walkTexts[abandoned])
		}
	}
	if !walkTexts["I should not have answered with only the height."] {
		t.Error("source's last turn missing from walk")
	}
	compactions := 0
	for _, line := range lines {
		if line.Type == "compaction" {
			compactions++
			if onPath[line.ID] {
				t.Error("off-path compaction placed on active walk")
			}
		}
	}
	if compactions != 1 {
		t.Errorf("compactions = %d, want 1", compactions)
	}
}
