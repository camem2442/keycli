package rules

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const beginMarker = "<!-- kc-rules-begin -->"
const endMarker = "<!-- kc-rules-end -->"

// Target selects agent-specific wording.
type Target string

const (
	TargetCursor Target = "cursor"
	TargetClaude Target = "claude"
	TargetCodex  Target = "codex"
	TargetAgents Target = "agents"
)

// DefaultPath returns the conventional rules file for a target in dir.
func DefaultPath(dir string, t Target) string {
	switch t {
	case TargetCursor:
		return filepath.Join(dir, ".cursor", "rules", "keycli.mdc")
	case TargetClaude:
		return filepath.Join(dir, "CLAUDE.md")
	case TargetCodex:
		return filepath.Join(dir, "AGENTS.md")
	case TargetAgents:
		return filepath.Join(dir, "AGENTS.md")
	default:
		return filepath.Join(dir, "AGENTS.md")
	}
}

// Block returns the instruction text (stable, no secrets).
func Block(_ Target) string {
	return beginMarker + `
## KeyCLI credentials

1. Use the existing approved authentication route for the target. For a command that needs credential environment variables, inject only the required names with ` + "`" + `kc exec --require --only NAME -- COMMAND...` + "`" + `. For HTTPS Git, use the configured credential helper.
2. Check authentication using value-free status or diagnostics. Keep credential values out of stdout, command arguments, chat, logs, and commits.
3. KeyCLI pre-launch diagnostics can indicate a missing credential (exit 2), sandbox block (exit 3), locked storage (exit 4), or policy denial (exit 5). A child process can return the same codes through ` + "`" + `kc exec` + "`" + `. Check value-free diagnostics or child start status before deciding which failed. For a child failure, use the command’s own diagnostics. Use ` + "`" + `kc policy check NAME` + "`" + ` to investigate a KeyCLI policy denial without retrieving the value. A diagnostic suggesting an allowlist change does not authorize it. Keep existing access and policy boundaries in force.
4. Recover through the original credential owner or an already authorized route. If recovery is unavailable, hold the dependent command and continue independent work. Ask for a user decision only when the requested operation requires new access or an action reserved for the user.
5. For browser login on an approved site, use ` + "`" + `kc login --site HOST --cdp ws://127.0.0.1:PORT/devtools/page/ID --json` + "`" + `. Hand off ` + "`" + `needs_user` + "`" + ` and ` + "`" + `needs_approval` + "`" + ` through the existing user flow. Keep passwords and one-time codes out of agent output.

Docs: [KeyCLI command contract](https://github.com/camem2442/keycli/blob/main/docs/contracts/cli.md) and [agent guide](https://github.com/camem2442/keycli/blob/main/docs/guides/agents.md).
` + endMarker
}

// WriteFile inserts or updates the block in path (idempotent).
func WriteFile(path string, t Target) error {
	block := Block(t)
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	content := string(data)
	if strings.Contains(content, beginMarker) && strings.Contains(content, endMarker) {
		before, marked, ok := strings.Cut(content, beginMarker)
		if !ok {
			return fmt.Errorf("malformed kc rules block")
		}
		_, after, ok := strings.Cut(marked, endMarker)
		if !ok {
			return fmt.Errorf("malformed kc rules block")
		}
		content = before + block + after
	} else {
		if len(content) > 0 && !strings.HasSuffix(content, "\n") {
			content += "\n"
		}
		content += "\n" + block + "\n"
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o644)
}
