package e2e

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func (f realVMFixture) testPiCloneWorkspace(t *testing.T) {
	t.Helper()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", f.workspace, "-c", "user.name=Test", "-c", "user.email=test@example.com"}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(f.workspace, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q")
	write("tracked", "committed")
	git("add", "tracked")
	git("commit", "-qm", "first")
	git("commit", "--allow-empty", "-qm", "second")
	head := git("rev-parse", "HEAD")
	git("remote", "add", "origin", "https://example.test/org/repo.git")
	git("remote", "set-url", "--push", "origin", "git@example.test:org/repo.git")
	git("remote", "add", "other", "https://example.test/do-not-copy.git")
	write("tracked", "dirty")
	write("host-only", "untracked")

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	for i := range 2 {
		args := []string{"--", "--offline", "--no-session"}
		if i == 0 {
			args = append([]string{"--agent", "pi", "--profile", "smoke", "--clone"}, args...)
		}
		pi := startTestTerminal(t, f.command(ctx, args...))
		pi.expect(t, 90*time.Second, `Pi can explain its own features`)
		if i == 0 {
			watch := startTestTerminal(t, f.command(ctx, "watch"))
			watch.expect(t, 15*time.Second, `isolated Git checkout`)
			watch.send(t, "q")
			watch.wait(t)
		}
		pi.send(t, `!test "$PWD" = /workspace && test "$(cat tracked)" = committed && test ! -e host-only && test ! -e guest-only && test "$(git remote)" = origin && test "$(git remote get-url origin)" = https://example.test/org/repo.git && test "$(git remote get-url --push origin)" = git@example.test:org/repo.git && test "$(git rev-list --count HEAD)" = 2 && touch guest-only && git rev-parse HEAD`+"\r")
		pi.expect(t, 15*time.Second, head)
		pi.send(t, "/quit\r")
		pi.wait(t)
	}
	if got, err := os.ReadFile(filepath.Join(f.workspace, "tracked")); err != nil || string(got) != "dirty" {
		t.Fatalf("clone changed host working tree: %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(f.workspace, "guest-only")); !os.IsNotExist(err) {
		t.Fatal("guest write reached host", err)
	}
}
