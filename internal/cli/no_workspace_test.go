package cli

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestNoWorkspaceIsSavedPerProjectAndAgent(t *testing.T) {
	f := setup(t)
	f.run(t, 0, "--agent", "pi", "--profile", "work", "--no-workspace")
	f.run(t, 0, "--agent", "claude", "--profile", "work")
	if !slices.Contains(f.argv, f.project+":/workspace") {
		t.Fatal("guest-only mode leaked to another agent", f.argv)
	}
	other, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(other)
	f.run(t, 0, "--agent", "pi", "--profile", "work")
	if !slices.Contains(f.argv, other+":/workspace") {
		t.Fatal("guest-only mode leaked to another project", f.argv)
	}
}

func TestNoWorkspaceCanStartAboveDataHome(t *testing.T) {
	f := setup(t)
	t.Chdir(f.root)
	f.run(t, 0, "--agent", "pi", "--profile", "work", "--no-workspace")
	if !slices.Contains(f.argv, "agentnook.no-workspace-project="+f.root) || slices.Contains(f.argv, f.root+":/workspace") {
		t.Fatal("working directory exposed", f.argv)
	}
	f.run(t, 1, "--workspace")
	if !strings.Contains(f.errOut.String(), "must not overlap") || !f.load(t).Projects[f.root].Agents["pi"].NoWorkspace || f.runs != 1 {
		t.Fatal(f.errOut.String(), f.runs)
	}
}
