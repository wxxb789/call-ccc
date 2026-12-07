package ccc

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func oracleGenEnv() []string {
	env := make([]string, 0, len(os.Environ())+2)
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if name == "GOFLAGS" || name == "GOWORK" {
			continue
		}
		env = append(env, entry)
	}
	return append(env, "GOFLAGS=-mod=mod", "GOWORK=off")
}

func runOracleGen(t *testing.T, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("go", append([]string{"run", "./oraclegen"}, args...)...)
	cmd.Env = oracleGenEnv()
	output, err := cmd.CombinedOutput()
	return string(output), err
}

func treeDifferences(want, got map[string]string) []string {
	var differences []string
	for _, name := range slices.Sorted(maps.Keys(want)) {
		if sum, ok := got[name]; !ok {
			differences = append(differences, name+" (missing)")
		} else if sum != want[name] {
			differences = append(differences, name+" (sha256 "+sum+", want "+want[name]+")")
		}
	}
	for _, name := range slices.Sorted(maps.Keys(got)) {
		if _, ok := want[name]; !ok {
			differences = append(differences, name+" (unexpected)")
		}
	}
	return differences
}

func TestOracleGenReproducesTheFrozenTree(t *testing.T) {
	committed := hashTree(t, filepath.Join("testdata", "oracle"))
	regenerated := t.TempDir()
	if output, err := runOracleGen(t, "-root", regenerated); err != nil {
		t.Fatalf("oraclegen did not write a baseline: %v\n%s", err, output)
	}
	if differences := treeDifferences(committed, hashTree(t, regenerated)); len(differences) > 0 {
		t.Errorf("the frozen oracle is not what oraclegen writes:\n%s", strings.Join(differences, "\n"))
	}
	if !maps.Equal(committed, hashTree(t, filepath.Join("testdata", "oracle"))) {
		t.Errorf("the committed oracle tree changed during the test: it is read-only for goal 0009")
	}
}

func TestOracleGenRefusesToOverwriteTheBaseline(t *testing.T) {
	root := t.TempDir()
	if output, err := runOracleGen(t, "-root", root); err != nil {
		t.Fatalf("oraclegen did not write a baseline: %v\n%s", err, output)
	}
	before := hashTree(t, root)
	output, err := runOracleGen(t, "-root", root)
	if err == nil {
		t.Fatalf("a second run into the same root succeeded:\n%s", output)
	}
	if !strings.Contains(output, "refusing to overwrite the existing baseline") ||
		!strings.Contains(output, filepath.Join(root, "artifact.jsonl")) {
		t.Errorf("the refusal does not name the existing baseline:\n%s", output)
	}
	if differences := treeDifferences(before, hashTree(t, root)); len(differences) > 0 {
		t.Errorf("the refused run moved bytes in the baseline root:\n%s", strings.Join(differences, "\n"))
	}
}

func TestOracleGenRequiresAnExplicitRoot(t *testing.T) {
	output, err := runOracleGen(t)
	if err == nil {
		t.Fatalf("oraclegen ran without -root:\n%s", output)
	}
	if !strings.Contains(output, "-root is required") {
		t.Errorf("the refusal does not name the missing input:\n%s", output)
	}
}
