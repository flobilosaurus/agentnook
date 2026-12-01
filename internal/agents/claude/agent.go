// Package claude owns the Claude Code adapter, hooks and guest supervisor.
package claude

import (
	_ "embed"
	"encoding/json"
	"fmt"

	"github.com/flobilosaurus/agentnook/internal/agents"
)

type Adapter struct{}

var _ agents.Agent = Adapter{}

func (Adapter) Spec() agents.Spec {
	return agents.Spec{Name: "claude", Label: "Claude Code", Package: "@anthropic-ai/claude-code"}
}
func (Adapter) ValidateVersion(version string) error { return agents.ValidateVersion(version) }
func (a Adapter) InstallScript() string              { return agents.InstallScript(a.Spec(), "") }
func (Adapter) Environment() []string {
	return []string{"CLAUDE_CONFIG_DIR=/root/.claude", "DISABLE_AUTOUPDATER=1"}
}
func (a Adapter) Command(pass []string) []string { return agents.Command(a.Spec().Name, pass) }
func (Adapter) PromptArgs(task string) []string  { return []string{agents.TaskPrompt(task)} }
func (Adapter) ReservedPaths() []string          { return nil }

//go:embed supervisor.mjs
var supervisor []byte

//go:embed hook.mjs
var hook []byte

func interactive(tty bool, pass []string, extraFlags ...string) bool {
	flags := []string{"-p", "--print", "--init-only", "--json-schema", "--output-format", "--input-format"}
	return agents.Interactive(tty, pass, append(flags, extraFlags...),
		[]string{"auth", "doctor", "install", "update", "upgrade", "mcp", "plugin", "agents", "setup-token"})
}

//go:embed spawn.js
var spawnMod []byte

func (Adapter) SpawnTool(version string, tty bool, pass []string) *agents.SpawnToolPlan {
	// Native mods require Claude Code >= 2.1.287. Older images still get the CLI.
	var major, minor, patch int
	if !interactive(tty, pass) || agents.ValidateVersion(version) != nil {
		return nil
	}
	if _, err := fmt.Sscanf(version, "%d.%d.%d", &major, &minor, &patch); err != nil {
		return nil
	}
	if major < 2 || major == 2 && (minor < 1 || minor == 1 && patch < 287) {
		return nil
	}
	return &agents.SpawnToolPlan{
		Files: map[string][]byte{
			".claude-plugin/plugin.json": []byte(`{"name":"agentnook-spawn","version":"1.0.0","description":"Start a child Nook in a Herdr worktree"}`),
			"hooks/hooks.json":           []byte(`{"modules":["./spawn.js"]}`),
			"hooks/spawn.js":             spawnMod,
		},
		Args: []string{"--plugin-dir", agents.SpawnToolDir},
	}
}

func (Adapter) Telemetry(tty bool, pass []string) *agents.TelemetryPlan {
	if !interactive(tty, pass, "--settings") {
		return nil
	}
	hooks := make(map[string]any)
	for _, event := range []string{"SessionStart", "SessionEnd", "UserPromptSubmit", "PreToolUse", "PostToolUse", "PostToolUseFailure", "PermissionRequest", "PermissionDenied", "Stop", "StopFailure", "Notification", "Elicitation", "ElicitationResult"} {
		hooks[event] = []any{map[string]any{"hooks": []any{map[string]any{"type": "command", "command": "node " + agents.TelemetryDir + "/claude-hook.mjs", "timeout": 2}}}}
	}
	settings, _ := json.Marshal(map[string]any{"hooks": hooks})
	return &agents.TelemetryPlan{
		Directories: []string{"events"},
		Files:       map[string][]byte{"claude.mjs": supervisor, "claude-hook.mjs": hook, "report.mjs": agents.ReportSource(), "claude-settings.json": settings},
		Command:     []string{"node", agents.TelemetryDir + "/claude.mjs"},
	}
}
