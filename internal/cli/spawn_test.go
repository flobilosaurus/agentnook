package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/flobilosaurus/agentnook/internal/agents/registry"
	"github.com/flobilosaurus/agentnook/internal/config"
)

func TestSpawnOptInIsRunScoped(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("requires Git")
	}
	f := setup(t)
	t.Setenv("PATH", os.Getenv("PATH")+string(os.PathListSeparator)+filepath.Dir(git))
	for _, args := range [][]string{{"init", "-q"}, {"-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "core.hooksPath=" + os.DevNull, "commit", "-qm", "base", "--allow-empty"}} {
		if out, err := exec.Command(git, args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	f.run(t, 0, "--agent", "pi", "--profile", "work")
	t.Setenv("HERDR_ENV", "")
	t.Setenv("HC_TERMINAL_ID", "")
	f.run(t, 1, "--allow-spawn")
	if !strings.Contains(f.errOut.String(), "requires a terminal in Herdr") || f.runs != 1 {
		t.Fatalf("started without Herdr: %s", f.errOut.String())
	}
	f.run(t, 2, "--no-workspace", "--allow-spawn")
	f.run(t, 2, "--mount", ".:/extra", "--allow-spawn")
	f.run(t, 0, "--allow-spawn", "--dry-run")
	if !strings.Contains(f.out.String(), f.project+":/workspace:ro") || strings.Contains(f.out.String(), "--mount-socket") || f.runs != 1 {
		t.Fatalf("dry run opened broker or misrepresented mount: %s", f.out.String())
	}
	t.Setenv("HERDR_ENV", "1")
	t.Setenv("HERDR_PANE_ID", "w1:p1")
	t.Setenv("HERDR_SOCKET_PATH", "/fake/socket")
	if err := os.WriteFile(filepath.Join(f.root, "bin", "herdr"), []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	f.run(t, 0, "--allow-spawn")
	if !slices.Contains(f.argv, f.project+":/workspace:ro") || len(launchFlagValues(f.argv, "--mount-socket")) != 1 ||
		!slices.Contains(f.argv, "/run/agentnook-spawn/tool/spawn.ts") {
		t.Fatal(f.argv)
	}
	f.run(t, 0)
	if !slices.Contains(f.argv, f.project+":/workspace") || slices.Contains(f.argv, "--mount-socket") ||
		slices.Contains(f.argv, "/run/agentnook-spawn/tool/spawn.ts") {
		t.Fatal(f.argv)
	}
}

func TestChildSettingsAndPromptAreConstrained(t *testing.T) {
	for _, adapter := range registry.All() {
		t.Run(adapter.Spec().Name, func(t *testing.T) {
			task := "--print\n@file\n$(echo shell)"
			selection := config.Project{Profile: "existing", VM: config.Defaults(), Network: "ask",
				EnvNames: []string{"SECRET"}, AllowHosts: []string{"api.example.com"},
				Mounts: []config.Mount{{Host: "/one", Guest: "/secret"}}, AllowPrivate: []string{"10.0.0.0/8"}}
			args := childArgs(adapter, "child-image", selection, task)
			sep := slices.Index(args, "--")
			if sep < 0 || !slices.Equal(args[sep+1:], adapter.PromptArgs(task)) || len(args) != sep+2 ||
				!strings.Contains(args[sep+1], task) || strings.HasPrefix(args[sep+1], task) {
				t.Fatal(args)
			}
			flags := args[:sep]
			for _, required := range []string{"--workspace", "--clear-env", "--clear-mounts", "--clear-allow-private", "api.example.com", "ask", "existing", "child-image"} {
				if !slices.Contains(flags, required) {
					t.Fatalf("missing %s: %v", required, args)
				}
			}
			for _, forbidden := range []string{"--allow-spawn", "--env", "--mount", "--credential", "--allow-private", "10.0.0.0/8", "SECRET"} {
				if slices.Contains(flags, forbidden) {
					t.Fatalf("unexpected %s: %v", forbidden, args)
				}
			}
		})
	}
}
