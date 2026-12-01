package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const piSpawnProbe = `import registerSpawn from "/run/agentnook-spawn/tool/spawn.ts";
export default function (pi) {
  // Use the real handler and exec API without a model or provider credentials.
  let tool;
  registerSpawn({ registerTool(t) { tool = t; }, exec: (...args) => pi.exec(...args) });
  pi.registerCommand("nook-probe-spawn", {
    handler: async (_args, ctx) => {
      try {
        if (!pi.getActiveTools().includes(tool.name)) throw new Error("nook_spawn is not an active tool");
        if ((await pi.exec("touch", ["/workspace/parent-write"])).code === 0) throw new Error("writable parent checkout");
        const result = await tool.execute("spawn-probe", { branch: "feat/spawn-child" });
        ctx.ui.notify(result.content[0].text, "info");
      } catch (error) {
        ctx.ui.notify("spawn probe failed: " + error.message, "error");
      }
    },
  });
}`

// A real parent VM requests a native TUI worktree and a second interactive
// agent. No production terminals, profiles, model credentials or repos used.
func TestRealHerdrSpawn(t *testing.T) {
	if os.Getenv("AGENTNOOK_HERDR_SPAWN_SMOKE") != "1" {
		t.Skip("set AGENTNOOK_HERDR_SPAWN_SMOKE=1 to test worktree spawn with real Herdr and smolvm")
	}
	t.Setenv("AGENTNOOK_VM_SMOKE", "1")
	fixture, _ := realVMSmoke(t, "pi", "1.4.0")
	for _, workspace := range []string{"workspace", "clone"} {
		t.Run(workspace, func(t *testing.T) {
			f := fixture.withWorkspace(t, workspace)
			git := func(args ...string) string {
				t.Helper()
				cmd := exec.Command("git", args...)
				cmd.Dir, cmd.Env = f.workspace, f.env
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("git %v: %v: %s", args, err, out)
				}
				return strings.TrimSpace(string(out))
			}
			git("init", "-q")
			identity := []string{"-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "core.hooksPath=" + os.DevNull}
			git(append(identity, "commit", "-q", "--allow-empty", "-m", "base")...)
			if workspace == "clone" {
				linked := filepath.Join(filepath.Dir(f.workspace), "linked-source")
				git(append(identity, "worktree", "add", "-q", "-b", "source-branch", "--", linked)...)
				f.workspace = linked
				git(append(identity, "commit", "-q", "--allow-empty", "-m", "linked base")...)
			}
			base := git("rev-parse", "HEAD")
			args := []string{"--agent", "pi", "--profile", "smoke", "--" + workspace, "--allow-spawn", "--", "--offline", "--no-session"}
			if workspace == "workspace" {
				writeHerdrFixture(t, filepath.Join(f.workspace, "spawn-probe.ts"), piSpawnProbe)
				args = append(args, "--extension", "/workspace/spawn-probe.ts")
			}
			parent := startHerdrSession(t, f, "tui", args)
			parent.expectStatus(t, "pi", "idle")
			if workspace == "workspace" {
				parent.send(t, "/nook-probe-spawn")
			} else {
				parent.send(t, "!touch /workspace/parent-write && nook-spawn feat/spawn-child")
			}
			parent.await(t, "spawn acknowledgment", 60*time.Second, func() (bool, string) {
				out, err := parent.output("pane", "read", "--source", "recent-unwrapped", "--format", "text", "--lines", "40", parent.id)
				if err == nil && (strings.Contains(string(out), "nook-spawn:") || strings.Contains(string(out), "spawn probe failed:")) {
					t.Fatalf("spawn failed:\n%s", out)
				}
				return err == nil && strings.Contains(string(out), "Interactive nook requested in Herdr"), fmt.Sprintf("%v: %s", err, out)
			})
			if _, err := os.Stat(filepath.Join(f.workspace, "parent-write")); !os.IsNotExist(err) {
				t.Fatalf("parent unexpectedly wrote to the host checkout: %v", err)
			}
			checkout := filepath.Join(parent.runtime, "worktrees", workspace, "feat-spawn-child")
			checkout, err := filepath.EvalSymlinks(checkout)
			if err != nil {
				t.Fatal(err)
			}
			if got := git("-C", checkout, "symbolic-ref", "--short", "HEAD"); got != "feat/spawn-child" {
				t.Fatalf("wrong worktree branch %q", got)
			}
			if got := git("-C", checkout, "rev-parse", "HEAD"); got != base {
				t.Fatalf("child base %q, want %q", got, base)
			}
			var panes struct {
				Result struct {
					Panes []struct {
						ID  string `json:"pane_id"`
						CWD string
					}
				}
			}
			parent.decode(t, &panes, "pane", "list")
			child := parent
			child.id, child.workspace = "", checkout
			for _, pane := range panes.Result.Panes {
				if cwd, err := filepath.EvalSymlinks(pane.CWD); err == nil && cwd == checkout {
					child.id = pane.ID
				}
			}
			if child.id == "" {
				out, _ := json.Marshal(panes)
				t.Fatalf("child pane missing: %s", out)
			}
			t.Cleanup(func() {
				if t.Failed() {
					out, _ := child.output("pane", "read", "--source", "recent-unwrapped", "--format", "text", "--lines", "40", child.id)
					t.Logf("child pane: %s", out)
					_, _ = child.output("pane", "send-keys", child.id, "ctrl+c", "ctrl+c")
				}
			})
			child.expectStatus(t, "pi", "idle")
			child.send(t, "!test ! -S /run/agentnook-spawn.sock && touch /workspace/child-write")
			child.await(t, "child write in host worktree", 10*time.Second, func() (bool, string) {
				_, err := os.Stat(filepath.Join(checkout, "child-write"))
				return err == nil, fmt.Sprint(err)
			})
			child.send(t, "/quit")
			child.expectStatus(t, "pi", "")
			parent.send(t, "/quit")
			parent.expectExit(t)
		})
	}
}
