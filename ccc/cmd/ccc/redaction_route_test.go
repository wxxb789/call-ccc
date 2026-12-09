package main

import (
	"encoding/json"
	"strings"
	"testing"

	"go.kenn.io/agentsview/ccc/internal/ccc"
)

const (
	redactionSessionID = "1e5a7c90-2b4d-4f61-8a3e-7c9d0b1f2a46"
	redactionPattern   = `CCC-CUSTOM-[0-9a-f]{6}`
)

func redactionPair(source, target string) bool {
	switch target {
	case ccc.TargetCodex, ccc.TargetPi, ccc.TargetOMP, ccc.TargetOpenCode:
		return source == "claude"
	case ccc.TargetClaude:
		return source == "codex"
	}
	return false
}

// TestRedactionFlagsAreRefusedOutsideTheSeamPairsBeforeTheSourceIsOpened pins the pair gate for all four
// flags: the usage exit code, a diagnostic naming the flag, no read and no file written.
func TestRedactionFlagsAreRefusedOutsideTheSeamPairsBeforeTheSourceIsOpened(t *testing.T) {
	continueEnvironment(t)
	reads := selectionTestReader(t)
	arms := []struct {
		name string
		args []string
		want string
	}{
		{name: "redact", args: []string{"--redact", "secrets"}, want: "--redact"},
		{name: "redact-empty", args: []string{"--redact", ""}, want: "--redact"},
		{name: "pattern", args: []string{"--redact-pattern", "token-[a-z]+"}, want: "--redact-pattern"},
		{name: "regions", args: []string{"--redact", "pii", "--redact-regions", "0"}, want: "--redact-regions"},
		{name: "preserve", args: []string{"--redact", "pii", "--redact-preserve", "0"}, want: "--redact-preserve"},
		{name: "dependent-without-request", args: []string{"--redact-preserve", "0"}, want: "--redact-preserve"},
	}
	for _, source := range acceptedSources(t) {
		for _, target := range ccc.Targets() {
			if redactionPair(source, target) {
				continue
			}
			for _, arm := range arms {
				t.Run(source+"-to-"+target+"-"+arm.name, func(t *testing.T) {
					targetHome := t.TempDir()
					args := append([]string{"continue", source + ":redaction-refusal-test", "--to", target,
						"--target-home", targetHome, "--target-binary", missingTargetBinary}, arm.args...)
					reads.calls = 0
					code, stdout, stderr := runCLI(t, args...)
					if code != exitUsage {
						t.Errorf("exit %d, want %d (stdout %q, stderr %q)", code, exitUsage, stdout, stderr)
					}
					if !strings.Contains(stderr, arm.want) {
						t.Errorf("stderr = %q, want it to name %s", stderr, arm.want)
					}
					if !strings.Contains(stderr, "redaction is not performed on this pair") {
						t.Errorf("stderr = %q, want the pair's own refusal first", stderr)
					}
					if stdout != "" {
						t.Errorf("a refused run wrote a report: %q", stdout)
					}
					if reads.calls != 0 {
						t.Errorf("the refused run read the source %d time(s)", reads.calls)
					}
					if files := targetTreeFiles(t, targetHome); len(files) != 0 {
						t.Errorf("a refused run wrote %d file(s) under the target home: %v", len(files), files)
					}
				})
			}
		}
	}
}

// TestTheSeamPairsRefuseABadRedactionRequestBeforeTheSourceIsOpened pins the request's own grammar on the
// pairs that accept it.
func TestTheSeamPairsRefuseABadRedactionRequestBeforeTheSourceIsOpened(t *testing.T) {
	continueEnvironment(t)
	reads := selectionTestReader(t)
	arms := []struct {
		name string
		args []string
		want []string
	}{
		{name: "empty-category", args: []string{"--redact", ""}, want: []string{"--redact", "empty"}},
		{name: "case", args: []string{"--redact", "Secrets"}, want: []string{"--redact", "case-sensitive"}},
		{name: "duplicate", args: []string{"--redact", "secrets,secrets"}, want: []string{"--redact", "twice"}},
		{name: "all-redundant", args: []string{"--redact", "all,pii"}, want: []string{"--redact", "all"}},
		{name: "empty-segment", args: []string{"--redact", "secrets,"}, want: []string{"--redact", "empty"}},
		{name: "empty-pattern", args: []string{"--redact-pattern", ""}, want: []string{"--redact-pattern", "empty"}},
		{name: "invalid-pattern", args: []string{"--redact-pattern", "[unclosed"}, want: []string{"--redact-pattern", "RE2"}},
		{name: "zero-width-pattern", args: []string{"--redact-pattern", "a*"}, want: []string{"--redact-pattern", "empty string"}},
		{name: "dependent-regions", args: []string{"--redact-regions", "0"}, want: []string{"--redact-regions", "requires"}},
		{name: "overlap", args: []string{"--redact", "pii", "--redact-regions", "0-2", "--redact-preserve", "2"},
			want: []string{"common ordinal"}},
	}
	for _, arm := range arms {
		for _, pair := range selectionPairCases() {
			t.Run(arm.name+"-"+pair.target, func(t *testing.T) {
				targetHome := t.TempDir()
				args := append([]string{"continue", pair.source + ":redaction-refusal-test", "--to", pair.target,
					"--target-home", targetHome, "--target-binary", missingTargetBinary}, arm.args...)
				reads.calls = 0
				code, stdout, stderr := runCLI(t, args...)
				if code != exitUsage {
					t.Errorf("exit %d, want %d (stdout %q, stderr %q)", code, exitUsage, stdout, stderr)
				}
				for _, want := range arm.want {
					if !strings.Contains(stderr, want) {
						t.Errorf("stderr = %q, want it to name %q", stderr, want)
					}
				}
				if arm.name == "invalid-pattern" && strings.Contains(stderr, "unclosed") {
					t.Errorf("the refusal echoed the caller's raw pattern: %q", stderr)
				}
				if stdout != "" {
					t.Errorf("a refused run wrote a report: %q", stdout)
				}
				if reads.calls != 0 {
					t.Errorf("the refused run read the source %d time(s)", reads.calls)
				}
				if files := targetTreeFiles(t, targetHome); len(files) != 0 {
					t.Errorf("a refused run wrote %d file(s) under the target home: %v", len(files), files)
				}
			})
		}
	}
}

// TestContinueReportsARedactionWithNoPlaintext covers both output surfaces: the human block names the
// rules, regions and counts, and neither surface holds a fixture value or the raw custom pattern.
func TestContinueReportsARedactionWithNoPlaintext(t *testing.T) {
	continueEnvironment(t)
	needles := []string{
		"abcabcabcabcabcabc", "hunter2hunter2", "redaction.fixture@example.invalid",
		"4111 1111 1111 1111", "202 555 0147", "CCC-CUSTOM-7f3a9c", redactionPattern,
	}
	common := []string{"continue", "claude:" + redactionSessionID, "--to", ccc.TargetCodex,
		"--target-binary", missingTargetBinary, "--verify", "none",
		"--redact", "secrets,pii", "--redact-pattern", redactionPattern}
	humanHome := t.TempDir()
	humanArgs := append(append([]string{}, common...), "--target-home", humanHome)
	code, stdout, stderr := runCLI(t, humanArgs...)
	if code != exitOK {
		t.Fatalf("exit %d (stdout %q, stderr %q)", code, stdout, stderr)
	}
	for _, want := range []string{"redaction:", "categories pii,secrets,custom", "custom patterns 1",
		"secrets", "redacted:"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("human report lacks %q:\n%s", want, stdout)
		}
	}
	for _, needle := range needles {
		if strings.Contains(stdout, needle) || strings.Contains(stderr, needle) {
			t.Errorf("the human run leaked %q (stdout %q, stderr %q)", needle, stdout, stderr)
		}
	}

	jsonHome := t.TempDir()
	jsonArgs := append(append([]string{}, common...), "--target-home", jsonHome, "--json")
	code, stdout, stderr = runCLI(t, jsonArgs...)
	if code != exitOK {
		t.Fatalf("json exit %d (stdout %q, stderr %q)", code, stdout, stderr)
	}
	for _, needle := range needles {
		if strings.Contains(stdout, needle) || strings.Contains(stderr, needle) {
			t.Errorf("the JSON run leaked %q", needle)
		}
	}
	var document struct {
		Conversion struct {
			Redaction map[string]json.RawMessage `json:"redaction"`
		} `json:"conversion"`
	}
	if err := json.Unmarshal([]byte(stdout), &document); err != nil {
		t.Fatalf("decoding the JSON report: %v", err)
	}
	report := document.Conversion.Redaction
	if len(report) == 0 {
		t.Fatal("the JSON report carries no conversion.redaction block")
	}
	for _, field := range []string{"categories", "custom_pattern_sha256", "eligible_regions",
		"redacted_spans", "affected_ordinals"} {
		if string(report[field]) == "null" || string(report[field]) == "" {
			t.Errorf("%s = %s, want an array", field, report[field])
		}
	}
	if string(report["category_counts"]) == "null" {
		t.Error("category_counts = null, want an object")
	}
	var spans []struct {
		Ordinal          int    `json:"ordinal"`
		Position         int    `json:"position"`
		Kind             string `json:"kind"`
		Category         string `json:"category"`
		RuleID           string `json:"rule_id"`
		OriginalBytes    int    `json:"original_bytes"`
		ReplacementBytes int    `json:"replacement_bytes"`
		RedactedSHA256   string `json:"redacted_sha256"`
		Marker           string `json:"marker"`
	}
	if err := json.Unmarshal(report["redacted_spans"], &spans); err != nil {
		t.Fatalf("decoding the spans: %v", err)
	}
	if len(spans) == 0 {
		t.Fatal("the JSON report carries no span")
	}
	for _, span := range spans {
		if span.OriginalBytes <= 0 || span.ReplacementBytes != len(span.Marker) ||
			len(span.RedactedSHA256) != 64 || !strings.HasPrefix(span.Marker, "[ccc:redacted category=") {
			t.Errorf("span does not carry its own audit: %+v", span)
		}
	}
}

func TestRedactionFlagsAreNamedByTheHelpSurface(t *testing.T) {
	code, stdout, stderr := runCLI(t, "continue", "-h")
	if code != exitOK {
		t.Fatalf("exit %d (stderr %q)", code, stderr)
	}
	for _, want := range []string{"--redact CATEGORIES", "--redact-pattern REGEX",
		"--redact-regions SPEC", "--redact-preserve SPEC"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("continue help lacks %q", want)
		}
	}
}
