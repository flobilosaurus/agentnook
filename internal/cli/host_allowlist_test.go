package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/flobilosaurus/agentnook/internal/vm"
)

func launchFlagValues(args []string, flag string) []string {
	var values []string
	for i := 0; i+1 < len(args) && args[i] != "--"; i++ {
		if args[i] == flag {
			values = append(values, args[i+1])
			i++
		}
	}
	return values
}

func TestHostAllowlistPersistsPerProjectAndAgent(t *testing.T) {
	f := setup(t)
	t.Setenv("API_KEY", "synthetic-host-value")
	f.run(t, 0, "--agent", "pi", "--profile", "work",
		"--allow-host", "API.EXAMPLE.COM.", "--allow-host", "git.example.com", "--allow-host", "api.example.com",
		"--credential", "api=API_KEY@api.example.com")
	want := []string{"api.example.com", "git.example.com"}
	saved := func() []string { return f.load(t).Projects[f.project].Agents["pi"].AllowHosts }
	check := func(want []string) {
		t.Helper()
		if got := launchFlagValues(f.argv, "--allow-host-pattern"); !slices.Equal(got, want) ||
			!slices.Contains(f.argv, "--block-private") {
			t.Fatal(f.argv)
		}
		if got := saved(); !slices.Equal(got, want) {
			t.Fatal("saved list", got)
		}
	}
	check(want)
	if !slices.Equal(launchFlagValues(f.argv, "--credential"), []string{"api=API_KEY@api.example.com"}) {
		t.Fatal(f.argv)
	}
	f.run(t, 0, "--agent", "claude", "--profile", "work")
	if len(launchFlagValues(f.argv, "--allow-host-pattern")) > 0 {
		t.Fatal("list leaked to another agent", f.argv)
	}
	t.Chdir(t.TempDir())
	f.run(t, 0, "--agent", "pi", "--profile", "work")
	if len(launchFlagValues(f.argv, "--allow-host-pattern")) > 0 {
		t.Fatal("list leaked to another project", f.argv)
	}
	t.Chdir(f.project)
	f.run(t, 0, "--agent", "pi")
	check(want)
	if !slices.Equal(launchFlagValues(f.argv, "--credential"), []string{"api=API_KEY@api.example.com"}) {
		t.Fatal("credential was not reused", f.argv)
	}
	f.run(t, 0, "--allow-host", "new.example.com", "--clear-credentials")
	check([]string{"new.example.com"})
	f.run(t, 0, "--clear-allow-hosts")
	check(nil)
}

func TestHostAllowlistRejectsConflictsWithoutSaving(t *testing.T) {
	f := setup(t)
	t.Setenv("API_KEY", "synthetic-host-value")
	f.run(t, 0, "--agent", "pi", "--profile", "work", "--allow-host", "api.example.com")
	file := filepath.Join(f.data, "config.toml")
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	runs := f.runs
	for _, args := range [][]string{
		{"--network", "ask", "--credential", "api=API_KEY@api.example.com"},
		{"--allow-private", "10.0.0.0/8"},
		{"--allow-host", "https://example.com"},
		{"--allow-host", "example.com", "--clear-allow-hosts"},
		{"--credential", "api=API_KEY@other.example.com"},
		{"--credential", "api=API_KEY@*.example.com"},
		{"--credential", "api=API_KEY@api.example.com,other.example.com:body"},
	} {
		f.run(t, 2, args...)
		after, err := os.ReadFile(file)
		if err != nil || string(before) != string(after) || f.runs != runs {
			t.Fatal("invalid launch changed state", args, err)
		}
	}
	f.run(t, 0, "--network", "ask", "--clear-allow-hosts")
	if !slices.Contains(f.argv, "--mediated-egress") || len(launchFlagValues(f.argv, "--allow-host-pattern")) > 0 {
		t.Fatal(f.argv)
	}
}

func TestAskReusesSavedHostAllowlistWithoutStaticDNSFilter(t *testing.T) {
	f := setup(t)
	f.run(t, 0, "--agent", "pi", "--profile", "work", "--allow-host", "localhost")
	want := []string{"localhost"}
	f.app.Runner = func(_ string, args []string, io vm.IO) int {
		f.runs++
		if io.Mediation == nil || !slices.Equal(io.Mediation.AllowHosts, want) ||
			!slices.Equal(launchFlagValues(args, "--broker-allow-host"), want) ||
			!slices.Contains(args, "--block-private") || slices.Contains(args, "--allow-host-pattern") {
			t.Fatal("wrong broker policy", args)
		}
		return 0
	}
	f.run(t, 0, "--network", "ask")
	f.run(t, 0)
	p := f.load(t).Projects[f.project].Agents["pi"]
	if p.Network != "ask" || !slices.Equal(p.AllowHosts, want) {
		t.Fatal(p)
	}
	want = nil
	f.run(t, 0, "--clear-allow-hosts")
}

func TestHostAllowlistDryRun(t *testing.T) {
	f := setup(t)
	f.run(t, 0, "--agent", "pi", "--profile", "work", "--allow-host", "existing.example.com")
	buildLog, err := os.ReadFile(os.Getenv("AGENTNOOK_TEST_SMOLVM_LOG"))
	if err != nil || strings.Contains(string(buildLog), "--allow-host-pattern") {
		t.Fatal("launch policy applied to image build", err)
	}
	t.Setenv("PATH", "")
	t.Setenv("API_KEY", "synthetic-host-value")
	f.run(t, 0, "--dry-run", "--allow-host", "API.EXAMPLE.COM.", "--credential", "api=API_KEY@api.example.com", "--", "--allow-host", "agent-arg")
	var args []string
	if err := json.Unmarshal(f.out.Bytes(), &args); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(launchFlagValues(args, "--allow-host-pattern"), []string{"api.example.com"}) ||
		!slices.Equal(args[len(args)-2:], []string{"--allow-host", "agent-arg"}) ||
		strings.Contains(f.out.String(), "synthetic-host-value") {
		t.Fatal("unexpected dry run", args)
	}
	f.run(t, 0, "--network", "ask", "--dry-run")
	if err := json.Unmarshal(f.out.Bytes(), &args); err != nil ||
		!slices.Equal(launchFlagValues(args, "--broker-allow-host"), []string{"existing.example.com"}) ||
		slices.Contains(args, "--allow-host-pattern") {
		t.Fatal(args, err)
	}
	if got := f.load(t).Projects[f.project].Agents["pi"].AllowHosts; !slices.Equal(got, []string{"existing.example.com"}) || f.runs != 1 {
		t.Fatal("dry run changed state", got, f.runs)
	}
}
