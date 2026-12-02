package herdr

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/creack/pty"
)

func TestSpawnerCreatesWorktreeAndStartsAnInteractiveChild(t *testing.T) {
	for _, backend := range []string{"desktop", "tui"} {
		t.Run(backend, func(t *testing.T) {
			git, err := exec.LookPath("git")
			if err != nil {
				t.Skip("requires Git")
			}
			dir := t.TempDir()
			dir, err = filepath.EvalSymlinks(dir)
			if err != nil {
				t.Fatal(err)
			}
			project := filepath.Join(dir, "source repo")
			gitAt := func(args ...string) string {
				t.Helper()
				out, err := exec.Command(git, append([]string{"-C", project}, args...)...).CombinedOutput()
				if err != nil {
					t.Fatalf("git %v: %v: %s", args, err, out)
				}
				return strings.TrimSpace(string(out))
			}
			if err := os.Mkdir(project, 0o700); err != nil {
				t.Fatal(err)
			}
			gitAt("init", "-q")
			gitAt("-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "core.hooksPath="+os.DevNull, "commit", "-q", "--allow-empty", "-m", "base")
			base := gitAt("rev-parse", "HEAD")
			branch := "feat/child"
			checkout := filepath.Join(dir, ".herdr", "worktrees", "source repo", "feat-child")
			marker, capture := filepath.Join(dir, "must-not-execute"), filepath.Join(dir, "args")
			task := "two lines\n' ; touch " + marker + " ; # $(touch " + marker + ")"
			nook, data := filepath.Join(dir, "nook's bin"), filepath.Join(dir, strings.Repeat("data", 35))
			if err := os.Mkdir(data, 0o700); err != nil {
				t.Fatal(err)
			}
			const input = "secret with 'quotes' and\nnewlines"
			script := "#!/bin/sh\nprintf '%s\\0' \"$(pwd -P)\" \"$AGENTNOOK_HOME\" \"$@\" > " + shellWord(capture) + "\n"
			if err := os.WriteFile(nook, []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
			s := &Spawner{options: SpawnOptions{Nook: nook, DataRoot: data, Smolvm: "/test/bin/smolvm", ValidatePath: func(path string) error {
				if path != checkout {
					return errors.New("unexpected checkout path")
				}
				return nil
			}}, git: git, checkout: project, mainCheckout: project, common: filepath.Join(project, ".git"), base: base,
				home: dir, appHome: filepath.Join(dir, "herdr-app"), terminal: "t1", pane: "parent-pane"}
			if backend == "tui" {
				s.tui = "herdr"
			} else {
				s.app, s.core = "herdr-app", "herdr-core"
			}
			var interactive bool
			var args []string
			start := func(ctx context.Context, argv ...string) ([]byte, error) {
				t.Helper()
				if script, err := os.ReadFile(argv[1]); err != nil || strings.Contains(string(script), input) {
					t.Fatal("secret in launcher or launcher unreadable", err)
				}
				cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
				ptyFile, err := pty.Start(cmd)
				if err != nil {
					t.Fatal(err)
				}
				defer ptyFile.Close()
				if err := cmd.Wait(); err != nil {
					t.Fatal(err)
				}
				got, err := os.ReadFile(capture)
				args = strings.Split(string(got), "\x00")
				if err != nil || len(args) != 8 || !slices.Equal(args[:3], []string{checkout, data, "--spawn-input"}) ||
					!slices.Equal(args[4:], []string{"--workspace", "--", task, ""}) {
					t.Fatalf("wrong launch: %q, %v", got, err)
				}
				conn, err := (&net.Dialer{}).DialContext(ctx, "unix", args[3])
				if err != nil {
					t.Fatal(err)
				}
				defer conn.Close()
				if deadline, ok := ctx.Deadline(); ok {
					_ = conn.SetReadDeadline(deadline)
				}
				if payload, err := io.ReadAll(conn); err != nil || string(payload) != input {
					t.Fatal("wrong input", err)
				}
				interactive = true
				return []byte(`{"space":"sp1"}`), nil
			}
			s.run = func(ctx context.Context, bin string, env []string, args ...string) ([]byte, error) {
				switch bin {
				case git:
					return output(ctx, bin, env, args...)
				case "herdr":
					switch {
					case slices.Equal(args, []string{"pane", "get", "parent-pane"}):
						return nil, nil
					case slices.Equal(args, []string{"worktree", "create", "--cwd", project, "--branch", branch, "--base", base, "--no-focus"}):
						gitAt("worktree", "add", "-b", branch, "--", checkout, base)
						return json.Marshal(map[string]any{"result": map[string]any{"type": "worktree_created", "worktree": map[string]any{"path": checkout, "branch": branch, "is_linked_worktree": true}, "root_pane": map[string]string{"pane_id": "new-pane"}}})
					case len(args) == 4 && slices.Equal(args[:3], []string{"pane", "run", "new-pane"}):
						if !strings.HasPrefix(args[3], "/bin/sh /tmp/nook-child-") || strings.Contains(args[3], task) {
							t.Fatal(args)
						}
						return start(ctx, strings.Fields(args[3])...)
					}
				case "herdr-app":
					if slices.Equal(args, []string{"ls"}) {
						return []byte(`{"spaces":[{"tabs":[{"terminals":[{"terminal":"t1"}]}]}]}`), nil
					}
					if len(args) == 3 && slices.Equal(args[:2], []string{"do", "space.new"}) {
						var params struct {
							Folder, Machine string
							Argv            []string
							Focus           bool
						}
						if json.Unmarshal([]byte(args[2]), &params) != nil || params.Machine != "" || params.Focus || params.Folder != checkout || len(params.Argv) != 2 || params.Argv[0] != "/bin/sh" || strings.Contains(args[2], task) {
							t.Fatal(args)
						}
						return start(ctx, params.Argv...)
					}
				case "herdr-core":
					if slices.Equal(args, []string{"server", "status", "--json"}) {
						return nil, nil
					}
					if len(args) > 7 && slices.Equal(args[:7], []string{"exec", "--cwd", project, "--timeout", "80", "--", git}) {
						return output(ctx, git, nil, append([]string{"-C", project}, args[7:]...)...)
					}
				}
				t.Fatalf("unexpected %s %q", bin, args)
				return nil, nil
			}
			if err := s.Launch(context.Background(), branch, []string{"--workspace", "--", task}, []byte(input)); err != nil {
				t.Fatal(err)
			}
			if !interactive {
				t.Fatal("no interactive launch")
			}
			if _, err := os.Lstat(args[3]); !os.IsNotExist(err) {
				t.Fatal("spawn socket still reachable", err)
			}
			if entries, err := os.ReadDir(data); err != nil || len(entries) != 0 {
				t.Fatal("spawn input was not cleaned up", err)
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatalf("task executed as host shell code: %v", err)
			}
			if err := s.Launch(context.Background(), branch, nil, nil); err == nil || !strings.Contains(err.Error(), "already exists") {
				t.Fatalf("duplicate branch: %v", err)
			}
		})
	}
}

func TestDesktopWorktreeRoot(t *testing.T) {
	home, app := t.TempDir(), t.TempDir()
	if got, err := desktopWorktreeRoot(app, home); err != nil || got != filepath.Join(home, ".herdr", "worktrees") {
		t.Fatalf("default: %q, %v", got, err)
	}
	for _, tc := range []struct{ config, want string }{
		{`{"worktrees":{"directory":"~/Custom Paths"}}`, filepath.Join(home, "Custom Paths")},
		{`{"worktrees":{"directory":"/custom"}}`, "/custom"},
		{`{"worktrees":{"directory":"relative"}}`, ""},
		{`{"worktrees":{"directory":3}}`, ""},
	} {
		if err := os.WriteFile(filepath.Join(app, "settings.json"), []byte(tc.config), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := desktopWorktreeRoot(app, home)
		if got != tc.want || (err != nil) != (tc.want == "") {
			t.Fatalf("%s: %q, %v", tc.config, got, err)
		}
	}
}
