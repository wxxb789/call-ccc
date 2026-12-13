package ccc

import (
	"context"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"go.kenn.io/agentsview/internal/parser"
)

func TestFixturesMatchTheirGenerator(t *testing.T) {
	trees := []struct{ name, committed, generated string }{
		{"fixtures", fixtureRoot(t), "fixtures"},
		{"growth fragments", growthRoot(t), "growth"},
	}
	committed := map[string]map[string]string{}
	for _, tree := range trees {
		committed[tree.name] = hashTree(t, tree.committed)
	}
	regenerated := t.TempDir()
	cmd := exec.Command("go", "run", "./fixturegen",
		"-root", filepath.Join(regenerated, "fixtures"),
		"-growth-root", filepath.Join(regenerated, "growth"))
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("running fixturegen: %v\n%s", err, output)
	}
	for _, tree := range trees {
		generated := hashTree(t, filepath.Join(regenerated, tree.generated))
		if len(committed[tree.name]) != len(generated) {
			t.Fatalf("%s: committed %d files, generated %d", tree.name, len(committed[tree.name]), len(generated))
		}
		for path, sum := range committed[tree.name] {
			if generated[path] != sum {
				t.Errorf("%s: %s differs from fixturegen output; re-run `go run ./internal/ccc/fixturegen`", tree.name, path)
			}
		}
		if unchanged := hashTree(t, tree.committed); !maps.Equal(unchanged, committed[tree.name]) {
			t.Errorf("%s tree mutated during test", tree.name)
		}
	}
}

func TestFixtureParseReportsIdentityAndConversation(t *testing.T) {
	reader := NewSourceReader(fixtureConfig(t))
	ctx := context.Background()

	claude, err := reader.Read(ctx, claudeFixtureRef)
	if err != nil {
		t.Fatalf("reading Claude fixture: %v", err)
	}
	if claude.Source.Provider != string(parser.AgentClaude) || claude.Source.Agent != "Claude Code" ||
		claude.Source.SourceVersion != "1.0.30" || claude.Source.Project != "example_api" ||
		claude.Source.Cwd != "/home/user/code/example-api" {
		t.Errorf("Claude source = %+v", claude.Source)
	}
	wantClaude := Counts{
		Messages: 8, UserMessages: 3, AssistantMessages: 5, SystemRecords: 1,
		CompactBoundaries: 1, ToolCalls: 1, ToolResults: 1,
	}
	if got := Summarize(claude.Messages); got != wantClaude {
		t.Errorf("Claude counts = %+v, want %+v", got, wantClaude)
	}
	if claude.Fidelity.MalformedLines != 1 || claude.Fidelity.ReadFrom != "source" {
		t.Errorf("Claude fidelity = %+v", claude.Fidelity)
	}
	if !strings.Contains(claude.Messages[2].ToolCalls[0].InputJSON, "internal/retry/policy.go") {
		t.Errorf("tool input lost file path: %q", claude.Messages[2].ToolCalls[0].InputJSON)
	}
	if !claude.Messages[5].IsCompactBoundary || !claude.Messages[5].IsSystem {
		t.Errorf("compaction summary not marked as boundary: %+v", claude.Messages[5])
	}

	codex, err := reader.Read(ctx, codexFixtureRef)
	if err != nil {
		t.Fatalf("reading Codex fixture: %v", err)
	}
	if codex.Source.Provider != string(parser.AgentCodex) || codex.Source.Agent != "Codex" {
		t.Errorf("Codex identity = %+v", codex.Source)
	}
	wantCodex := Counts{
		Messages: 6, UserMessages: 2, AssistantMessages: 4, SystemRecords: 1,
		CompactBoundaries: 1, ToolCalls: 1, ToolResults: 1,
	}
	if got := Summarize(codex.Messages); got != wantCodex {
		t.Errorf("Codex counts = %+v, want %+v", got, wantCodex)
	}
	if codex.Fidelity.MalformedLines != 0 {
		t.Errorf("Codex malformed lines = %d, want 0", codex.Fidelity.MalformedLines)
	}
	codexResults := codex.Messages[1].ToolResults
	shellOutput := "internal/retry/config.go:41: maxBackoffSeconds = 30"
	if len(codexResults) != 1 || !strings.Contains(codexResults[0].ContentRaw, shellOutput) ||
		codexResults[0].ToolUseID != codex.Messages[1].ToolCalls[0].ToolUseID ||
		codexResults[0].Source != "function_call_output" || codexResults[0].ContentSize != len(shellOutput) {
		t.Fatalf("Codex tool results = %+v", codexResults)
	}

	report := reportFrom(claude)
	if report.FirstUserMessage != "Summarize the retry policy in internal/retry/policy.go." ||
		len(report.ToolNames) != 1 || report.ToolNames[0] != "Read" ||
		report.StartedAt.IsZero() || report.EndedAt.IsZero() || !report.StartedAt.Before(report.EndedAt) {
		t.Errorf("report = %+v", report)
	}
}

func TestToolingFixtureCarriesTheShapesTheWriterMustNotMisread(t *testing.T) {
	conversation, err := NewSourceReader(fixtureConfig(t)).Read(context.Background(), claudeToolingFixtureRef)
	if err != nil {
		t.Fatalf("reading tooling fixture: %v", err)
	}
	const reasoning = "Naming it from the constant rather than from memory."
	sawReasoningOnly := false
	for _, message := range conversation.Messages {
		if message.Thinking == reasoning {
			sawReasoningOnly = true
			if !message.DialogueProjected || message.Dialogue != "" {
				t.Errorf("reasoning-only projection = %q (projected %v), want empty projected",
					message.Dialogue, message.DialogueProjected)
			}
			if !strings.Contains(message.Content, reasoning) {
				t.Errorf("reasoning-only content %q missing trace", message.Content)
			}
		}
	}
	if !sawReasoningOnly {
		t.Fatalf("tooling fixture missing reasoning-only record (%d messages)", len(conversation.Messages))
	}

	rollout, err := ConvertToCodexRollout(conversation, testOptions())
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	if strings.Contains(string(rollout.Data), reasoning) {
		t.Error("conversion wrote reasoning trace as dialogue")
	}
	if loss := lossCount(t, rollout.Losses, "reasoning_text"); loss.Count != 2 {
		t.Errorf("reasoning_text = %+v, want 2", loss)
	}
	outputs := map[string]string{}
	for _, line := range decodeRollout(t, rollout.Data) {
		if payloadField(t, line, "type") == codexItemFunctionOutput {
			outputs[payloadField(t, line, "call_id")] = payloadField(t, line, "output")
		}
	}
	wantOutputs := map[string]string{
		"toolu_01Tooling00000000000000001": "package retry\n\nconst MaxAttempts = 4\n",
		"toolu_01Tooling00000000000000002": "Error: no such file or directory",
		"toolu_01Tooling00000000000000003": `"maxBackoffSeconds"`,
	}
	if !maps.Equal(outputs, wantOutputs) {
		t.Errorf("outputs = %#v, want %#v", outputs, wantOutputs)
	}
}

func TestToolingFixtureCarriesASystemRemindersToolResult(t *testing.T) {
	conversation, err := NewSourceReader(fixtureConfig(t)).Read(context.Background(), claudeToolingFixtureRef)
	if err != nil {
		t.Fatalf("reading tooling fixture: %v", err)
	}
	const callID = "toolu_01Tooling00000000000000003"
	const reminder = "the workspace state was restored"
	sawMixed := false
	for _, message := range conversation.Messages {
		if !message.IsSystem {
			continue
		}
		for _, result := range message.ToolResults {
			if result.ToolUseID == callID {
				sawMixed = true
				if !strings.Contains(message.Content, reminder) {
					t.Errorf("mixed record content %q missing reminder", message.Content)
				}
			}
		}
	}
	if !sawMixed {
		t.Fatalf("tooling fixture missing system-injected record for %s", callID)
	}

	rollout, err := ConvertToCodexRollout(conversation, testOptions())
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	if got := strings.Count(string(rollout.Data), reminder); got != 0 {
		t.Errorf("rollout contains system reminder %q %d time(s)", reminder, got)
	}
	outputs, holding := 0, 0
	for _, line := range decodeRollout(t, rollout.Data) {
		if payloadField(t, line, "type") == codexItemFunctionOutput && payloadField(t, line, "call_id") == callID {
			outputs++
			if got := payloadField(t, line, "output"); got != `"maxBackoffSeconds"` {
				t.Errorf("paired output = %q", got)
			} else {
				holding++
			}
		}
	}
	if outputs != 1 || holding != 1 {
		t.Errorf("outputs for %s = %d (holding %d), want 1", callID, outputs, holding)
	}
	if loss := lossCount(t, rollout.Losses, "system_records"); loss.Count != 1 {
		t.Errorf("system_records = %+v, want 1", loss)
	}
}

func TestSummarizeCountsEachRoleSeparately(t *testing.T) {
	messages := []Message{
		{Ordinal: 0, Role: string(parser.RoleUser), Content: "a question"},
		{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "an answer", ToolCalls: []ToolCall{
			{ToolUseID: "toolu_01Count000000000000000000", Name: "Read"},
			{ToolUseID: "toolu_01Count000000000000000001", Name: "Grep"},
		}},
		{Ordinal: 2, Role: string(parser.RoleTool), Content: "the tool's own output", ToolResults: []ToolResult{
			{ToolUseID: "toolu_01Count000000000000000000", ContentRaw: "the tool's own output"},
		}},
		{Ordinal: 3, Role: string(parser.RoleSystem), Content: "a system notice"},
		{Ordinal: 4, Role: string(parser.RoleAssistant), Content: "an injected notice", IsSystem: true},
		{Ordinal: 5, Role: string(parser.RoleAssistant), Content: "a sidechain turn", IsSidechain: true},
		{Ordinal: 6, Role: string(parser.RoleUser), Content: "a compaction summary", IsCompactBoundary: true},
		{Ordinal: 7, Role: "unrecognised", Content: "a role this core does not classify"},
	}
	want := Counts{
		Messages: 8, UserMessages: 2, AssistantMessages: 3, SystemMessages: 1, ToolMessages: 1,
		SystemRecords: 1, SidechainMessages: 1, CompactBoundaries: 1, ToolCalls: 2, ToolResults: 1,
	}
	if got := Summarize(messages); got != want {
		t.Errorf("Summarize = %+v, want %+v", got, want)
	}
}

func TestMissingPersistedToolOutputKeepsItsFidelitySignal(t *testing.T) {
	root := t.TempDir()
	sessionDir := filepath.Join(root, "example-api", "session")
	resolvedPath := filepath.Join(sessionDir, "tool-results", "resolved.txt")
	missingPath := filepath.Join(sessionDir, "tool-results", "gone.txt")
	fullOutput := "the whole log the tool wrote\n"
	mustWriteTestFile(t, resolvedPath, []byte(fullOutput))

	lines := []string{
		`{"type":"user","timestamp":"2026-01-01T00:00:00Z","uuid":"u1","message":{"content":"run it"},"cwd":"/tmp/example-api"}`,
		`{"type":"assistant","timestamp":"2026-01-01T00:00:01Z","uuid":"a1","parentUuid":"u1","message":{"content":[{"type":"tool_use","id":"toolu_1","name":"Bash","input":{"command":"make logs"}}]}}`,
		`{"type":"user","timestamp":"2026-01-01T00:00:02Z","uuid":"u2","parentUuid":"a1","message":{"content":[{"type":"tool_result","tool_use_id":"toolu_1","content":` + jsonString(t, "Full output saved to: "+resolvedPath) + `,"is_error":false}]},"toolUseResult":{"persistedOutputPath":` + jsonString(t, resolvedPath) + `}}`,
		`{"type":"assistant","timestamp":"2026-01-01T00:00:03Z","uuid":"a2","parentUuid":"u2","message":{"content":[{"type":"tool_use","id":"toolu_2","name":"Bash","input":{"command":"make logs"}}]}}`,
		`{"type":"user","timestamp":"2026-01-01T00:00:04Z","uuid":"u3","parentUuid":"a2","message":{"content":[{"type":"tool_result","tool_use_id":"toolu_2","content":` + jsonString(t, "Full output saved to: "+missingPath) + `,"is_error":false}]},"toolUseResult":{"persistedOutputPath":` + jsonString(t, missingPath) + `}}`,
	}
	sessionFile := filepath.Join(root, "example-api", "session.jsonl")
	mustWriteTestFile(t, sessionFile, []byte(strings.Join(lines, "\n")+"\n"))

	cfg := fixtureConfigForAgent(t, parser.AgentClaude, root)
	reader := NewSourceReader(cfg)
	ctx := context.Background()
	ref := Ref{Provider: "claude", ID: sessionFile}
	conversation, err := reader.Read(ctx, ref)
	if err != nil {
		t.Fatalf("reading session: %v", err)
	}
	if len(conversation.Messages) != 5 {
		t.Fatalf("parsed %d messages, want 5", len(conversation.Messages))
	}
	resolved, unresolved := conversation.Messages[2].ToolResults, conversation.Messages[4].ToolResults
	if len(resolved) != 1 || len(unresolved) != 1 {
		t.Fatalf("tool results = %+v / %+v", resolved, unresolved)
	}
	if resolved[0].PersistedOutputUnresolved || !strings.Contains(resolved[0].ContentRaw, fullOutput[:10]) {
		t.Errorf("resolved result = %+v", resolved[0])
	}
	if !unresolved[0].PersistedOutputUnresolved || !strings.Contains(unresolved[0].ContentRaw, "Full output saved to:") {
		t.Errorf("unresolved result = %+v", unresolved[0])
	}
	if conversation.Fidelity.UnresolvedToolOutputs != 1 {
		t.Errorf("fidelity unresolved = %d, want 1", conversation.Fidelity.UnresolvedToolOutputs)
	}

	inspection, err := Inspect(ctx, InspectOptions{Ref: ref, Config: cfg, Reader: reader})
	if err != nil || inspection.Source == nil {
		t.Fatalf("inspect err=%v source=%v warnings=%v", err, inspection.Source, inspection.Warnings)
	}
	if inspection.Source.Fidelity.UnresolvedToolOutputs != 1 {
		t.Errorf("inspection unresolved = %d, want 1", inspection.Source.Fidelity.UnresolvedToolOutputs)
	}
	warning := strings.Join(inspection.Warnings, "\n")
	if !strings.Contains(warning, "persisted output") || !strings.Contains(warning, "could not read") {
		t.Errorf("warnings missing persisted output notice: %v", inspection.Warnings)
	}
}

func TestFixturesCarryNoHostPathsOrSecrets(t *testing.T) {
	root := fixtureRoot(t)
	needles := []string{"sk-ant-", "ghp_", "AKIA", "Bearer ", "BEGIN PRIVATE KEY"}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		needles = append(needles, home)
	}
	if repo, err := filepath.Abs(".."); err == nil {
		needles = append(needles, repo)
	}
	files := hashTree(t, root)
	if len(files) == 0 {
		t.Fatal("no fixtures checked")
	}
	for path := range files {
		data, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			t.Fatalf("reading %s: %v", path, err)
		}
		text := string(data)
		for _, needle := range needles {
			if strings.Contains(text, needle) {
				t.Errorf("%s contains %q", path, needle)
			}
		}
		for _, match := range fixtureAbsolutePathShape.FindAllStringSubmatch(text, -1) {
			if !inventedFixturePath(match[1]) {
				t.Errorf("%s holds absolute path %q outside %v", path, match[1], inventedFixtureRoots)
			}
		}
		for _, match := range fixtureWindowsPathShape.FindAllStringSubmatch(text, -1) {
			t.Errorf("%s holds Windows path %q", path, match[1])
		}
	}
}

func TestInspectReportsASummaryTranscriptClassification(t *testing.T) {
	ctx := context.Background()
	cfg, summaryPath, ref := grokSummarySession(t)

	inspection, err := Inspect(ctx, InspectOptions{Ref: ref, Config: cfg})
	if err != nil || inspection.Source == nil {
		t.Fatalf("inspect err=%v source=%v warnings=%v", err, inspection.Source, inspection.Warnings)
	}
	src := inspection.Source
	if src.Fidelity.TranscriptFidelity != parser.TranscriptFidelitySummary ||
		src.Fidelity.SourceVersion != "grok-summary-v1" || src.Fidelity.NeedsRetry || src.Counts.Messages == 0 {
		t.Errorf("summary source = %+v (counts %+v)", src.Fidelity, src.Counts)
	}
	if !strings.Contains(strings.Join(inspection.Warnings, "\n"), "summary transcript") {
		t.Errorf("summary classification not disclosed: %v", inspection.Warnings)
	}

	archivePath := filepath.Join(t.TempDir(), "ccc", "sessions.db")
	ingestor, err := NewIngestor(cfg, archivePath)
	if err != nil {
		t.Fatalf("ingestor: %v", err)
	}
	if err := ingestor.IngestPaths(ctx, summaryPath); err != nil {
		t.Fatalf("ingest: %v", err)
	}
	archived, err := Inspect(ctx, InspectOptions{
		Ref: ref, Config: cfg, Reader: NewSourceReader(cfg), ArchivePath: archivePath,
	})
	if err != nil || archived.Archive == nil {
		t.Fatalf("inspect archive err=%v archive=%v warnings=%v", err, archived.Archive, archived.Warnings)
	}
	if archived.Archive.Status.TranscriptFidelity != parser.TranscriptFidelitySummary {
		t.Errorf("archived fidelity = %q", archived.Archive.Status.TranscriptFidelity)
	}
	if !strings.Contains(strings.Join(archived.Warnings, "\n"), "summary fallback") {
		t.Errorf("stored summary classification not disclosed: %v", archived.Warnings)
	}

	full, err := Inspect(ctx, InspectOptions{Ref: claudeFixtureRef, Config: fixtureConfig(t)})
	if err != nil || full.Source == nil {
		t.Fatalf("inspect full err=%v source=%v", err, full.Source)
	}
	if full.Source.Fidelity.TranscriptFidelity == parser.TranscriptFidelitySummary ||
		strings.Contains(strings.Join(full.Warnings, "\n"), "summary") {
		t.Errorf("transcript read misclassified as summary: fidelity=%+v warnings=%v",
			full.Source.Fidelity, full.Warnings)
	}
}
