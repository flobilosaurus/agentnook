package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCloneSelectionAndDryRun(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("Git required")
	}
	f := setup(t)
	t.Setenv("PATH", os.Getenv("PATH")+string(os.PathListSeparator)+filepath.Dir(git))
	f.run(t, 2, "--clone", "--agent", "pi", "--profile", "work")
	assertNoData(t, f)
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command(git, args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	runGit("init", "-q")
	runGit("-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-qm", "first")
	f.run(t, 0, "--agent", "pi", "--profile", "work", "--mount", ".:/extra:ro")
	f.run(t, 0, "--clone", "--dry-run")
	if !strings.Contains(f.out.String(), "--clone-project") || strings.Contains(f.out.String(), f.project+":/") ||
		f.load(t).Projects[f.project].Agents["pi"].CloneWorkspace {
		t.Fatal("wrong dry run or dirty state", f.out.String())
	}
	for i := range 2 {
		if i == 0 {
			f.run(t, 0, "--clone")
		} else {
			f.run(t, 0)
		}
		if !slices.Equal(launchFlagValues(f.argv, "--clone-project"), []string{f.project}) ||
			slices.Contains(f.argv, f.project+":/workspace") || slices.Contains(f.argv, f.project+":/extra:ro") {
			t.Fatal("wrong launch plan", f.argv)
		}
	}
	f.run(t, 2, "--clone", "--workspace")
	f.run(t, 2, "--clone", "--no-workspace")
	f.run(t, 2, "--mount", ".:/extra:ro")
	f.run(t, 0, "--no-workspace")
	if p := f.load(t).Projects[f.project].Agents["pi"]; p.CloneWorkspace || !p.NoWorkspace {
		t.Fatal(p)
	}
	f.run(t, 0, "--workspace")
	if p := f.load(t).Projects[f.project].Agents["pi"]; p.CloneWorkspace || p.NoWorkspace || !slices.Contains(f.argv, f.project+":/extra:ro") {
		t.Fatal(p, f.argv)
	}
}
