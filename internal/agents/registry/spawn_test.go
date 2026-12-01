package registry

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/flobilosaurus/agentnook/internal/agents"
)

func TestNativeSpawnPlans(t *testing.T) {
	for _, tc := range []struct {
		name, version, file, plugin string
		args, diagnostic            []string
	}{
		{"pi", "1.4.0", "spawn.ts", "", []string{"--extension", agents.SpawnToolDir + "/spawn.ts"}, []string{"--no-extensions"}},
		{"opencode", "2.3.2", "index.mjs", "/etc/opencode/plugins/agentnook-spawn", nil, []string{"debug", "agents"}},
		{"claude", "2.1.323", "hooks/spawn.js", "", []string{"--plugin-dir", agents.SpawnToolDir}, []string{"--print"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testAgent(t, tc.name)
			plan := a.SpawnTool(tc.version, true, nil)
			if plan == nil || len(plan.Files[tc.file]) == 0 || !slices.Equal(plan.Args, tc.args) || plan.PluginDir != tc.plugin {
				t.Fatalf("bad spawn plan: %+v", plan)
			}
			if tc.plugin != "" && !slices.Contains(a.ReservedPaths(), tc.plugin) {
				t.Fatal("plugin mount can be shadowed")
			}
			if a.SpawnTool(tc.version, false, nil) != nil || a.SpawnTool(tc.version, true, tc.diagnostic) != nil {
				t.Fatal("native tool injected outside interactive agent")
			}
		})
	}
	if testAgent(t, "claude").SpawnTool("2.1.286", true, nil) != nil {
		t.Fatal("native mod injected into old Claude Code")
	}
}

func TestNativeSpawnHandlers(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("requires Node to test OpenCode and Claude handlers")
	}
	write := func(name string, bytes []byte) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, bytes, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	opencode := testAgent(t, "opencode").SpawnTool("2.3.2", true, nil)
	claude := testAgent(t, "claude").SpawnTool("2.1.323", true, nil)
	cmd := exec.Command(node, "spawn_test.mjs", write("open.mjs", opencode.Files["index.mjs"]), write("mod.mjs", claude.Files["hooks/spawn.js"]))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("native spawn JS: %v\n%s", err, out)
	}
}
