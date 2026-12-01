package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestNoWorkspaceThroughLauncherProcess(t *testing.T) {
	s := newSandbox(t)
	project, err := filepath.EvalSymlinks(s.project)
	if err != nil {
		t.Fatal(err)
	}
	extra := filepath.Join(project, "extra")
	if err := os.Mkdir(extra, 0o700); err != nil {
		t.Fatal(err)
	}
	run := func(action string, code int, args ...string) (string, string) {
		t.Helper()
		out, stderr, got := s.run(t, s.project, action, 0, args...)
		if got != code {
			t.Fatalf("exit %d want %d: %s", got, code, stderr)
		}
		return out, stderr
	}
	checkGuestOnly := func() {
		t.Helper()
		args := s.argv(t)
		if value(args, "--volume") != "/workspace" || slices.Contains(args, project+":/workspace") ||
			slices.Contains(args, extra+":/extra:ro") || profileMount(args) == "" || value(args, "--workdir") != "/workspace" {
			t.Fatal("incorrect guest-only launch", args)
		}
	}
	run("login", 0, "--agent", "pi", "--profile", "work", "--agent-version", "1.8.2", "--mount", "extra:/extra:ro")
	out, stderr := run("read", 0, "--no-workspace")
	checkGuestOnly()
	if !strings.Contains(out, "fake-provider") || !strings.Contains(stderr, "Workspace: guest-only") {
		t.Fatal(out, stderr)
	}
	run("", 0)
	checkGuestOnly()
	run("", 2, "--mount", "extra:/extra")
	run("", 2, "--no-workspace", "--workspace")
	plan, _ := run("", 0, "--workspace", "--dry-run")
	if !strings.Contains(plan, extra+":/extra:ro") {
		t.Fatal("dry run doesn't show restored shares", plan)
	}
	run("", 0)
	checkGuestOnly()
	run("", 0, "--workspace")
	if args := s.argv(t); !slices.Contains(args, project+":/workspace") || !slices.Contains(args, extra+":/extra:ro") {
		t.Fatal("workspace or extra share not restored", args)
	}
	run("", 0)
	if !slices.Contains(s.argv(t), project+":/workspace") {
		t.Fatal("direct workspace not persisted")
	}
}
