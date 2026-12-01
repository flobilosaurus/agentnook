package vm

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func gitTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=Test", "-c", "user.email=test@example.com"}, args...)...)
	c.Env = append(gitEnv(), "GIT_ALLOW_PROTOCOL=file")
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestCloneUploadFailureStopsLaunchAndRemovesBundle(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("Git required")
	}
	project := t.TempDir()
	gitTest(t, project, "init", "-q")
	gitTest(t, project, "commit", "--allow-empty", "-qm", "base")
	dir := t.TempDir()
	binary, log := filepath.Join(dir, "smolvm"), filepath.Join(dir, "calls")
	t.Setenv("VM_TEST_LOG", log)
	t.Setenv("TMPDIR", dir)
	script := `#!/bin/sh
printf '%s\n' "$2" >> "$VM_TEST_LOG"
if [ "$2" = cp ]; then
    test -s "$5" || exit 8
    printf '%s' "$5" > "$VM_TEST_LOG.bundle"
    exit 7
fi
`
	if err := os.WriteFile(binary, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	plan := []string{"machine", "run", CloneProjectFlag, project, "--volume", "/workspace", "--from", "/image.smolmachine", "--", "agent"}
	if code := Launch(binary, plan, IO{Err: &out}); code != 7 {
		t.Fatal(code, out.String())
	}
	calls, err := os.ReadFile(log)
	if err != nil || !slices.Equal(strings.Fields(string(calls)), []string{"create", "start", "cp", "delete"}) {
		t.Fatal(string(calls), err)
	}
	bundle, err := os.ReadFile(log + ".bundle")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(string(bundle)); !os.IsNotExist(err) {
		t.Fatal("temporary bundle leaked", err)
	}
}

func TestCloneBundleContainsOnlyCommittedHEADHistory(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("Git required")
	}
	project := t.TempDir()
	gitTest(t, project, "init", "-q")
	if err := CheckClone(project); err == nil {
		t.Fatal("unborn checkout accepted")
	}
	tracked := filepath.Join(project, "tracked")
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(tracked, "original")
	gitTest(t, project, "add", "tracked")
	gitTest(t, project, "commit", "-qm", "base")
	base := gitTest(t, project, "rev-parse", "HEAD")
	gitTest(t, project, "remote", "add", "origin", "https://example.test/host-only")
	gitTest(t, project, "commit", "--allow-empty", "-qm", "not reachable from selected HEAD")
	excluded := gitTest(t, project, "rev-parse", "HEAD")
	linked := filepath.Join(t.TempDir(), "linked checkout")
	gitTest(t, project, "worktree", "add", "--detach", linked, base)
	gitTest(t, linked, "commit", "--allow-empty", "-qm", "selected HEAD")
	head := gitTest(t, linked, "rev-parse", "HEAD")
	write(filepath.Join(linked, "tracked"), "staged")
	gitTest(t, linked, "add", "tracked")
	write(filepath.Join(linked, "tracked"), "dirty")
	write(filepath.Join(linked, "untracked"), "untracked")
	sub := filepath.Join(linked, "subdirectory")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_DIR", filepath.Join(project, ".git")) // Must not redirect selection.
	if err := CheckClone(sub); err != nil {
		t.Fatal(err)
	}
	s := NewSession()
	defer s.Close()
	var out bytes.Buffer
	bundle := filepath.Join(t.TempDir(), "head.bundle")
	if got := bundleClone(s, sub, bundle, IO{Err: &out}); got != 0 {
		t.Fatal(got, out.String())
	}
	if got := gitTest(t, project, "bundle", "list-heads", bundle); got != head+" HEAD" {
		t.Fatal(got)
	}
	dst := t.TempDir()
	gitTest(t, dst, "clone", "--no-checkout", "--no-tags", "--template=", "--", bundle, dst)
	if got := gitTest(t, dst, "show", "HEAD:tracked"); got != "original" {
		t.Fatal(got)
	}
	if got := gitTest(t, dst, "rev-list", "HEAD"); got != head+"\n"+base {
		t.Fatal(got)
	}
	check := exec.Command("git", "-C", dst, "cat-file", "-e", excluded)
	check.Env = gitEnv()
	if check.Run() == nil {
		t.Fatal("bundle leaked another branch's commit")
	}
}
