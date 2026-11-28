package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const testBinding = "api=NOOK_TEST_API_KEY@api.example.com"

func TestCredentialBindingsAreLaunchOnly(t *testing.T) {
	f := setup(t)
	const key = "test-only-host-key"
	t.Setenv("NOOK_TEST_API_KEY", key)
	t.Setenv("NOOK_TEST_REFRESH", "test-only-refresh")
	second := "oauth=NOOK_TEST_REFRESH@auth.example.com,*.auth.example.com:body:set-header=X-Api-Key"
	flags := []string{"--credential", testBinding, "--credential=" + second}
	assertPlan := func(plan []string) {
		t.Helper()
		i := slices.Index(plan, "--credential")
		if i < 0 || i+4 > len(plan) || !slices.Equal(plan[i:i+4], []string{"--credential", testBinding, "--credential", second}) ||
			!slices.Contains(plan, "--block-private") || slices.Contains(plan, "--mediated-egress") || slices.Contains(plan, "--secret-env") {
			t.Fatal("unexpected credential plan", plan)
		}
		if strings.Contains(strings.Join(plan, "\n")+f.errOut.String()+f.out.String(), "test-only-") {
			t.Fatal("secret value leaked")
		}
	}
	f.run(t, 0, flags...)
	assertPlan(f.argv)
	configFile := filepath.Join(f.data, "config.toml")
	before := readEnvTestFile(t, configFile)
	if bytes.Contains(before, []byte("NOOK_TEST_")) || bytes.Contains(before, []byte("test-only-")) {
		t.Fatal("credential persisted in config")
	}
	if bytes.Contains(readEnvTestFile(t, filepath.Join(f.root, "smolvm.log")), []byte("--credential")) {
		t.Fatal("credential binding passed to image build")
	}
	f.run(t, 0, append([]string{"--dry-run"}, flags...)...)
	var plan []string
	if err := json.Unmarshal(f.out.Bytes(), &plan); err != nil {
		t.Fatal(err)
	}
	assertPlan(plan)
	if f.runs != 1 || !bytes.Equal(before, readEnvTestFile(t, configFile)) {
		t.Fatal("dry run launched or saved changes")
	}
	f.run(t, 0)
	if slices.Contains(f.argv, "--credential") {
		t.Fatal("credential reused on subsequent launch")
	}
}

func TestCredentialRejectsInvalidArgumentsBeforeSetup(t *testing.T) {
	f := setup(t)
	t.Setenv("NOOK_TEST_API_KEY", "dummy")
	t.Setenv("NOOK_TEST_ABSENT", "")
	if err := os.Unsetenv("NOOK_TEST_ABSENT"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--credential=api=do-not-echo!@api.example.com"}, "expected NAME=ENV_VAR@HOST"},
		{[]string{"--credential=api=NOOK_TEST_API_KEY@https://do-not-echo.example"}, "expected NAME=ENV_VAR@HOST"},
		{[]string{"--credential", testBinding + ":do-not-echo"}, "expected NAME=ENV_VAR@HOST"},
		{[]string{"--credential", testBinding, "--credential", testBinding}, "declared more than once"},
		{[]string{"--credential", testBinding, "--credential", "other=NOOK_TEST_API_KEY@api.example.com"}, "bound more than once"},
		{[]string{"--dry-run", "--credential=api=NOOK_TEST_ABSENT@api.example.com"}, "export a non-empty NOOK_TEST_ABSENT"},
		{[]string{"--credential", testBinding, "--network", "ask"}, "requires --network full"},
	} {
		f.run(t, 2, tc.args...)
		if output := f.errOut.String(); !strings.Contains(output, tc.want) || strings.Contains(output, "do-not-echo") {
			t.Fatal(output)
		}
		assertNoData(t, f)
	}
	if f.agentPrompt.calls != 0 || f.prompt.calls != 0 || f.resolves != 0 {
		t.Fatal("invalid credential reached setup")
	}
}

func TestCredentialConflictsWithEffectiveLaunchSettings(t *testing.T) {
	f := setup(t)
	t.Setenv("NOOK_TEST_API_KEY", "dummy")
	f.run(t, 0, "--network", "ask", "--env", "NOOK_TEST_API_KEY")
	configFile := filepath.Join(f.data, "config.toml")
	before := readEnvTestFile(t, configFile)
	f.run(t, 2, "--credential", testBinding)
	if !strings.Contains(f.errOut.String(), "requires --network full") {
		t.Fatal(f.errOut.String())
	}
	for _, extra := range [][]string{nil, {"--env", "NOOK_TEST_API_KEY"}} {
		f.run(t, 2, append([]string{"--network", "full", "--credential", testBinding}, extra...)...)
		if !strings.Contains(f.errOut.String(), "also forwarded by --env") {
			t.Fatal(f.errOut.String())
		}
	}
	if f.runs != 1 || !bytes.Equal(before, readEnvTestFile(t, configFile)) {
		t.Fatal("conflict launched or changed config")
	}
	f.run(t, 0, "--network", "full", "--clear-env", "--credential", testBinding)
	if !slices.Contains(f.argv, "--credential") || slices.Contains(f.argv, "--secret-env") || slices.Contains(f.argv, "--mediated-egress") {
		t.Fatal("explicit resolution did not enable credential-only launch", f.argv)
	}
}
