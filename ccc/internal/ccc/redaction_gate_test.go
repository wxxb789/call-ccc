package ccc

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

func redactionGateOptions(mutate func(*ContinueOptions)) ContinueOptions {
	options := ContinueOptions{Ref: Ref{Provider: claudeCodeProvider, ID: "gate"}, Target: TargetCodex}
	if mutate != nil {
		mutate(&options)
	}
	return options
}

func TestRedactionCategoriesAreRefusedCaseSensitivelyAndWithoutDuplicates(t *testing.T) {
	cases := []struct {
		name  string
		value string
	}{
		{"empty", ""},
		{"case", "Secrets"},
		{"duplicate", "secrets,secrets"},
		{"all-with-pii", "all,pii"},
		{"all-with-secrets", "secrets,all"},
		{"empty-segment", "secrets,"},
		{"whitespace-token", "secrets, pii"},
		{"unknown", "credentials"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			err := CheckRedactionRequest(redactionGateOptions(func(options *ContinueOptions) {
				options.Redact = new(test.value)
			}))
			if !errors.Is(err, ErrBadRedaction) {
				t.Fatalf("error = %v, want ErrBadRedaction", err)
			}
			if !IsRedactionRefusal(err) {
				t.Error("the refusal is not classified as a usage error")
			}
		})
	}
	valid := []string{"secrets", "pii", "all", "secrets,pii", "pii,secrets"}
	for _, value := range valid {
		if err := CheckRedactionRequest(redactionGateOptions(func(options *ContinueOptions) {
			options.Redact = new(value)
		})); err != nil {
			t.Errorf("%q: %v", value, err)
		}
	}
}

func TestRedactionPatternsAreRefusedBeforeAnyRead(t *testing.T) {
	many := make([]string, 17)
	for index := range many {
		many[index] = "a" + strings.Repeat("b", index+1)
	}
	cases := []struct {
		name     string
		patterns []string
	}{
		{"empty", []string{""}},
		{"invalid", []string{"[unclosed"}},
		{"empty-matching-star", []string{".*"}},
		{"empty-matching-zero", []string{"a*"}},
		{"empty-matching-anchor", []string{"^"}},
		{"empty-matching-alternation", []string{"foo|"}},
		{"oversized", []string{strings.Repeat("a", redactionMaxPatternBytes+1)}},
		{"too-many", many},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			reader := &summaryFakeReader{conversation: redactionTestConversation()}
			options := redactionGateOptions(func(options *ContinueOptions) {
				options.RedactPatterns = test.patterns
				options.Reader = reader
				options.TargetHome = t.TempDir()
			})
			if _, err := Continue(context.Background(), options); !errors.Is(err, ErrBadRedaction) {
				t.Fatalf("error = %v, want ErrBadRedaction", err)
			}
			if reader.calls != 0 {
				t.Errorf("the refused request opened %d source read(s)", reader.calls)
			}
		})
	}
}

func TestRedactionPatternRefusalNeverEchoesTheExpression(t *testing.T) {
	pattern := "sk-" + strings.Repeat("z", 24) + "[unclosed"
	err := CheckRedactionRequest(redactionGateOptions(func(options *ContinueOptions) {
		options.RedactPatterns = []string{pattern}
	}))
	if !errors.Is(err, ErrBadRedaction) {
		t.Fatalf("error = %v, want ErrBadRedaction", err)
	}
	if strings.Contains(err.Error(), pattern) || strings.Contains(err.Error(), "zzzz") {
		t.Errorf("the refusal echoed the caller's raw pattern: %v", err)
	}
	region := "sk-" + strings.Repeat("q", 24)
	err = CheckRedactionRequest(redactionGateOptions(func(options *ContinueOptions) {
		options.Redact = new(RedactionCategorySecrets)
		options.RedactRegions = &region
	}))
	if !errors.Is(err, ErrBadRedaction) {
		t.Fatalf("region error = %v, want ErrBadRedaction", err)
	}
	if strings.Contains(err.Error(), region) || strings.Contains(err.Error(), "qqqq") {
		t.Errorf("the region refusal echoed the caller's raw specification: %v", err)
	}
}

func TestRedactionDependentFlagsAndOverlappingRegionsAreRefused(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*ContinueOptions)
	}{
		{"regions-without-a-request", func(options *ContinueOptions) {
			options.RedactRegions = new("0-1")
		}},
		{"preserve-without-a-request", func(options *ContinueOptions) {
			options.RedactPreserve = new("0")
		}},
		{"empty-regions", func(options *ContinueOptions) {
			options.Redact = new(RedactionCategorySecrets)
			options.RedactRegions = new("")
		}},
		{"malformed-regions", func(options *ContinueOptions) {
			options.Redact = new(RedactionCategorySecrets)
			options.RedactRegions = new("1-0")
		}},
		{"overlapping-regions", func(options *ContinueOptions) {
			options.Redact = new(RedactionCategorySecrets)
			options.RedactRegions = new("0-2,2")
		}},
		{"regions-preserve-overlap", func(options *ContinueOptions) {
			options.Redact = new(RedactionCategorySecrets)
			options.RedactRegions = new("0-2")
			options.RedactPreserve = new("2")
		}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			err := CheckRedactionRequest(redactionGateOptions(test.mutate))
			if !errors.Is(err, ErrBadRedaction) {
				t.Fatalf("error = %v, want ErrBadRedaction", err)
			}
		})
	}
}

func TestRedactionPairIsAnsweredBeforeDependentGrammarAndPatterns(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*ContinueOptions)
	}{
		{"dependent-grammar", func(options *ContinueOptions) {
			options.RedactRegions = new("not-an-ordinal")
		}},
		{"invalid-pattern", func(options *ContinueOptions) {
			options.RedactPatterns = []string{"["}
		}},
		{"unknown-category", func(options *ContinueOptions) {
			options.Redact = new("unknown")
		}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			options := ContinueOptions{Ref: Ref{Provider: "pi", ID: "gate"}, Target: TargetCodex}
			test.mutate(&options)
			if err := CheckRedactionRequest(options); !errors.Is(err, ErrRedactionUnsupported) {
				t.Fatalf("error = %v, want ErrRedactionUnsupported before the flags' own grammar", err)
			}
		})
	}
}

func TestRedactionEmptySessionNamesItsEmptyOrdinalSpace(t *testing.T) {
	empty := Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, SessionID: "empty-redaction"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
	}
	reader := &summaryFakeReader{conversation: empty}
	home := t.TempDir()
	_, err := Continue(context.Background(), ContinueOptions{
		Ref: Ref{Provider: claudeCodeProvider, ID: "empty-redaction"}, Target: TargetCodex,
		Redact:        new(RedactionCategorySecrets),
		RedactRegions: new("0"),
		Reader:        reader,
		Config:        fixtureConfig(t),
		TargetHome:    home,
		TargetBinary:  missingTargetBinary,
		Verify:        VerifyNone,
	})
	if !errors.Is(err, ErrBadRedaction) {
		t.Fatalf("error = %v, want ErrBadRedaction", err)
	}
	if reader.calls != 1 {
		t.Errorf("reads = %d, want the refusal answered after the read", reader.calls)
	}
	entries, walkErr := os.ReadDir(home)
	if walkErr == nil && len(entries) != 0 {
		t.Error("the refused run wrote target files")
	}
}

func TestRedactionRefusalClassificationExcludesPostReadRefusals(t *testing.T) {
	if !IsRedactionRefusal(ErrBadRedaction) || !IsRedactionRefusal(ErrRedactionUnsupported) {
		t.Error("the pre-read sentinels are not classified as redaction refusals")
	}
	for _, err := range []error{ErrRedactionSourceUnsupported, ErrStrictSelection, ErrUnrepresentableOrder} {
		if IsRedactionRefusal(err) {
			t.Errorf("%v was classified as a usage error", err)
		}
	}
}
