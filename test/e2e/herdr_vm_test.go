package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Use real smolvm guests and isolated Herdr servers. The native clients read
// these same status records; this test does not inspect pixels or notifications.
func TestRealHerdrVM(t *testing.T) {
	if os.Getenv("AGENTNOOK_HERDR_SMOKE") != "1" {
		t.Skip("run mise run test:herdr to test real Herdr integrations")
	}
	for _, binary := range []string{"herdr", "herdr-core", "smolvm"} {
		if _, err := exec.LookPath(binary); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("AGENTNOOK_VM_SMOKE", "1")
	for _, agent := range []struct{ name, version, quit string }{
		{"pi", "1.4.0", "/quit"},
		{"opencode", "2.3.2", ""},
		{"claude", "2.1.323", "/exit"},
	} {
		t.Run(agent.name, func(t *testing.T) {
			fixture, _ := realVMSmoke(t, agent.name, agent.version)
			if agent.name == "claude" {
				// Skip onboarding only in the disposable profile and test project.
				dir := filepath.Join(fixture.data, "profiles", "smoke", "claude", ".claude")
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				writeHerdrFixture(t, filepath.Join(dir, "settings.json"), `{"theme":"dark"}`)
				writeHerdrFixture(t, filepath.Join(dir, ".claude.json"), `{"hasCompletedOnboarding":true,"projects":{"/workspace":{"hasTrustDialogAccepted":true}}}`)
			}
			for _, backend := range []string{"tui", "desktop"} {
				t.Run(backend, func(t *testing.T) {
					f := fixture.withWorkspace(t, backend)
					args := []string{"--agent", agent.name, "--profile", "smoke"}
					if agent.name != "pi" {
						f = f.withHerdrTitleProbe(t, agent.name)
						args = append(args, "--env", "PATH")
					}
					switch agent.name {
					case "pi":
						writeHerdrFixture(t, filepath.Join(f.workspace, "probe.ts"), piHerdrProbe)
						args = append(args, "--", "--offline", "--no-session", "--extension", "/workspace/probe.ts")
					case "claude":
						// Enter the TUI without signing in or contacting an API provider.
						f.env = append(slices.Clone(f.env), "ANTHROPIC_AUTH_TOKEN=test-only", "ANTHROPIC_BASE_URL=http://127.0.0.1:1", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1")
						args = append(args, "--env", "ANTHROPIC_AUTH_TOKEN", "--env", "ANTHROPIC_BASE_URL", "--env", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC", "--", "--strict-mcp-config")
					}
					s := startHerdrSession(t, f, backend, args)
					s.expectStatus(t, agent.name, "idle")
					if agent.name != "pi" {
						writeHerdrFixture(t, filepath.Join(f.workspace, "title-probe-go"), "")
					}
					s.expectProjectTitle(t, agent.name)
					if agent.name == "pi" {
						for _, state := range []string{"working", "blocked", "idle"} {
							s.send(t, "/nook-probe-"+state)
							s.expectStatus(t, agent.name, state)
						}
					}
					if agent.quit != "" {
						s.send(t, agent.quit)
					} else {
						s.keys(t, "ctrl+c", "ctrl+c")
					}
					s.expectExit(t)
					s.expectStatus(t, agent.name, "") // The wrapper and pane are still alive.
				})
			}
		})
	}
}

const piHerdrProbe = `export default function (pi) {
  for (const state of ["working", "blocked", "idle"]) {
    pi.registerCommand("nook-probe-" + state, {
      handler: async () => {
        pi.events.emit("herdr:busy", { active: state === "working" });
        pi.events.emit("herdr:blocked", { active: state === "blocked" });
      },
    });
  }
}`

// OpenCode and Claude don't put their working directory in the startup title.
// Run the real agent with a test-only guest shim that emits a deterministic
// session title on the same terminal after startup. Pi needs no shim.
func (f realVMFixture) withHerdrTitleProbe(t *testing.T, agent string) realVMFixture {
	t.Helper()
	bin := filepath.Join(f.workspace, "title-probe-bin")
	if err := os.Mkdir(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	writeHerdrFixture(t, filepath.Join(bin, agent), `#!/bin/sh
set -eu
agent_pid=$$
(
    while kill -0 "$agent_pid" 2>/dev/null; do
        if [ -f /workspace/title-probe-go ]; then
            test "$PWD" = /workspace
            printf '\033]2;nook-title-probe - %s\007' "${PWD##*/}"
            exit 0
        fi
        sleep 0.1
    done
) &
export PATH=${PATH#*:}
exec "${0##*/}" "$@"
`)
	f.env = append(slices.Clone(f.env), "PATH=/workspace/title-probe-bin:"+os.Getenv("PATH")+":/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin")
	return f
}

func writeHerdrFixture(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o700); err != nil {
		t.Fatal(err)
	}
}

type herdrSession struct {
	binary, id, workspace, runtime string
	prefix, env                    []string
	desktop                        bool
}

func startHerdrSession(t *testing.T, f realVMFixture, backend string, args []string) herdrSession {
	t.Helper()
	// Use a short, unique runtime path (macOS Unix sockets are limited to 103
	// bytes). Never connect to the Herdr instance that launched the test.
	runtime, err := os.MkdirTemp(filepath.Dir(f.workspace), backend+"-")
	if err != nil {
		t.Fatal(err)
	}
	env := slices.DeleteFunc(slices.Clone(f.env), func(entry string) bool {
		return strings.HasPrefix(entry, "HERDR_") || strings.HasPrefix(entry, "HC_")
	})
	env = append(env, "AGENTNOOK_HERDR=1", "TMPDIR="+runtime, "XDG_RUNTIME_DIR="+runtime)
	wrapper := filepath.Join(runtime, "launch.sh")
	// Keep the terminal alive after nook returns, so natural terminal exit or
	// the root interactive shell cannot hide a missing Desktop clear report.
	command := append([]string{"/bin/sh", "-c", `printf '%s\n' "$$" > "$0"; exec "$@"`, filepath.Join(runtime, "nook-pid"), launcher}, args...)
	for i, arg := range command {
		command[i] = quoteHerdrArg(arg)
	}
	writeHerdrFixture(t, wrapper, "#!/bin/sh\n"+strings.Join(command, " ")+"\nprintf '%s\\n' \"$?\" > "+quoteHerdrArg(filepath.Join(runtime, "nook-exit"))+"\nread -r unused\n")

	s := herdrSession{workspace: f.workspace, runtime: runtime, desktop: backend == "desktop"}
	if s.desktop {
		s.binary, s.env = "herdr-core", append(env, "HC_SOCKET="+filepath.Join(runtime, "core.sock"))
		t.Cleanup(func() { s.cleanup(t, "server", "stop") })
		s.run(t, "server", "start", "--json")
		var started struct{ Address string }
		s.decode(t, &started, "run", "--bg", "--json", "--no-parent", "--no-notify", "--", wrapper)
		s.id = started.Address
	} else {
		config := filepath.Join(runtime, "config.toml")
		writeHerdrFixture(t, config, "onboarding = false\n[terminal]\ndefault_shell = \"/bin/sh\"\nshell_mode = \"non_login\"\n[worktrees]\ndirectory = "+strconv.Quote(filepath.Join(runtime, "worktrees"))+"\n")
		s.binary, s.prefix, s.env = "herdr", []string{"--session", "nook-e2e"}, append(env, "HERDR_CONFIG_PATH="+config)
		log, err := os.Create(filepath.Join(runtime, "server.log"))
		if err != nil {
			t.Fatal(err)
		}
		server := s.command(context.Background(), "server")
		server.Stdout, server.Stderr = log, log
		err = server.Start()
		_ = log.Close()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = s.output("server", "stop")
			done := make(chan error, 1)
			go func() { done <- server.Wait() }()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				_ = server.Process.Kill()
				<-done
				t.Error("isolated Herdr server did not stop")
			}
		})
		s.await(t, "Herdr server readiness", 10*time.Second, func() (bool, string) {
			out, err := s.output("pane", "list")
			return err == nil, fmt.Sprintf("%v: %s", err, out)
		})
		var created struct {
			Result struct {
				Pane struct {
					ID string `json:"pane_id"`
				} `json:"root_pane"`
			} `json:"result"`
		}
		s.decode(t, &created, "workspace", "create", "--cwd", f.workspace)
		s.id = created.Result.Pane.ID
	}
	if s.id == "" {
		t.Fatal("Herdr did not return a terminal ID")
	}
	t.Cleanup(func() {
		if t.Failed() {
			var out []byte
			if s.desktop {
				out, _ = s.output("read", "--lines", "40", s.id)
			} else {
				out, _ = s.output("pane", "read", "--raw", "--format", "text", "--lines", "40", s.id)
			}
			t.Logf("Herdr terminal %s:\n%s", s.id, strings.TrimSpace(string(out)))
		}
		s.stopAgent(t)
	})
	if !s.desktop {
		s.run(t, "pane", "run", s.id, quoteHerdrArg(wrapper))
	}
	return s
}

func quoteHerdrArg(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

func (s herdrSession) stopAgent(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(s.runtime, "nook-exit")); err == nil {
		return
	}
	data, _ := os.ReadFile(filepath.Join(s.runtime, "nook-pid"))
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid < 2 {
		return // The launch did not reach the wrapper.
	}
	// Give nook a chance to delete its VM before stopping the terminal server.
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil && err != syscall.ESRCH {
		t.Errorf("stop nook: %v", err)
		return
	}
	s.await(t, "nook cleanup", 30*time.Second, func() (bool, string) {
		_, err := os.Stat(filepath.Join(s.runtime, "nook-exit"))
		return err == nil, fmt.Sprint(err)
	})
}

func (s herdrSession) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, s.binary, append(slices.Clone(s.prefix), args...)...)
	cmd.Dir, cmd.Env = s.workspace, s.env
	return cmd
}

func (s herdrSession) output(args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	return s.command(ctx, args...).CombinedOutput()
}

func (s herdrSession) cleanup(t *testing.T, args ...string) {
	t.Helper()
	if out, err := s.output(args...); err != nil {
		t.Errorf("%s %v: %v\n%s", s.binary, args, err, out)
	}
}

func (s herdrSession) run(t *testing.T, args ...string) []byte {
	t.Helper()
	out, err := s.output(args...)
	if err != nil {
		t.Fatalf("%s %v: %v\n%s", s.binary, args, err, out)
	}
	return out
}

func (s herdrSession) decode(t *testing.T, dst any, args ...string) {
	t.Helper()
	out := s.run(t, args...)
	if err := json.Unmarshal(out, dst); err != nil {
		t.Fatalf("%s %v: %v\n%s", s.binary, args, err, out)
	}
}

func (s herdrSession) await(t *testing.T, label string, timeout time.Duration, probe func() (bool, string)) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		ok, last := probe()
		if ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: timed out after %s; last observation: %s", label, timeout, last)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func (s herdrSession) expectStatus(t *testing.T, agent, want string) {
	t.Helper()
	s.await(t, fmt.Sprintf("Herdr status %q", want), 90*time.Second, func() (bool, string) {
		if want != "" {
			if out, err := os.ReadFile(filepath.Join(s.runtime, "nook-exit")); err == nil && len(out) > 0 {
				t.Fatalf("nook exited with code %s before reporting %s", strings.TrimSpace(string(out)), want)
			}
		}
		if s.desktop {
			var info struct {
				State  string
				Status *struct{ App, State string }
			}
			s.decode(t, &info, "get", s.id, "--json")
			if want == "" {
				return info.State == "live" && info.Status == nil, fmt.Sprintf("terminal=%s status=%+v", info.State, info.Status)
			}
			return info.Status != nil && info.Status.App == agent && info.Status.State == want, fmt.Sprintf("terminal=%s status=%+v", info.State, info.Status)
		}
		var info struct {
			Result struct {
				Pane struct {
					Agent        string
					State        string `json:"agent_status"`
					DisplayAgent string `json:"display_agent"`
					Tokens       map[string]string
				}
			}
		}
		s.decode(t, &info, "pane", "get", s.id)
		pane := info.Result.Pane
		run, session := pane.Tokens["agentnook_run_id"], pane.Tokens["agentnook_session_id"]
		if want == "" {
			return pane.Agent == "" && pane.State == "unknown" && pane.DisplayAgent == "" && run == "" && session == "", fmt.Sprintf("%+v", pane)
		}
		return pane.Agent == agent && pane.State == want && pane.DisplayAgent == "[nook] "+filepath.Base(s.workspace) &&
			run != "" && session != "", fmt.Sprintf("%+v", pane)
	})
}

func (s herdrSession) expectProjectTitle(t *testing.T, agent string) {
	t.Helper()
	want := "[nook] " + filepath.Base(s.workspace)
	if agent != "pi" {
		want += " - nook-title-probe"
	}
	s.await(t, "Herdr terminal title "+want, 10*time.Second, func() (bool, string) {
		var title string
		if s.desktop {
			var info struct{ Title string }
			s.decode(t, &info, "get", s.id, "--json")
			title = info.Title
		} else {
			var info struct {
				Result struct {
					Pane struct {
						TerminalTitle string `json:"terminal_title"`
					}
				}
			}
			s.decode(t, &info, "pane", "get", s.id)
			title = info.Result.Pane.TerminalTitle
		}
		return title == want, title
	})
}

func (s herdrSession) expectExit(t *testing.T) {
	t.Helper()
	s.await(t, "nook exit", 40*time.Second, func() (bool, string) {
		out, err := os.ReadFile(filepath.Join(s.runtime, "nook-exit"))
		if code := strings.TrimSpace(string(out)); code != "" {
			if code != "0" {
				t.Fatalf("nook exited with code %s", code)
			}
			return true, code
		}
		return false, fmt.Sprint(err)
	})
}

func (s herdrSession) send(t *testing.T, text string) {
	t.Helper()
	if s.desktop {
		s.run(t, "send", "--force", s.id, text)
	} else {
		s.run(t, "pane", "send-text", s.id, text)
		s.keys(t, "enter")
	}
}

func (s herdrSession) keys(t *testing.T, keys ...string) {
	t.Helper()
	if s.desktop {
		s.run(t, append([]string{"keys", s.id}, keys...)...)
	} else {
		s.run(t, append([]string{"pane", "send-keys", s.id}, keys...)...)
	}
}
