package rules

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteFileIdempotent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "AGENTS.md")
	if err := WriteFile(path, TargetAgents); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), beginMarker) {
		t.Fatal("missing begin")
	}
	if err := WriteFile(path, TargetAgents); err != nil {
		t.Fatal(err)
	}
	data2, _ := os.ReadFile(path)
	if strings.Count(string(data2), beginMarker) != 1 {
		t.Fatal("duplicate block")
	}
}

func TestGeneratedRulesReplaceLegacyBlock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "AGENTS.md")
	prefix := "# Repository instructions  \r\n\r\n\r\n"
	suffix := "\r\n## Local verification  \r\n\r\nRun the local verifier.\r\n"
	legacy := prefix + beginMarker + "\nRun kc get NAME and ask for an allowlist change.\n" + endMarker + suffix
	if err := os.WriteFile(path, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}

	checkedIn, err := os.ReadFile("../../.cursor/rules/keycli.mdc")
	if err != nil {
		t.Fatal(err)
	}
	expected := strings.TrimSpace(string(checkedIn))
	for _, target := range []Target{TargetCursor, TargetClaude, TargetCodex, TargetAgents} {
		if Block(target) != expected {
			t.Errorf("%s instructions differ from the checked-in project block", target)
		}
	}
	if err := WriteFile(path, TargetAgents); err != nil {
		t.Fatal(err)
	}
	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	want := prefix + expected + suffix
	if string(current) != want {
		t.Fatalf("regeneration did not replace only the marked block\ngot:  %q\nwant: %q", current, want)
	}
}
