package e2e

import (
	"slices"
	"strings"
	"testing"
)

func TestHostAllowlistThroughLauncherProcess(t *testing.T) {
	s := newSandbox(t)
	_, stderr, code := s.run(t, s.project, "", 0, "--agent", "pi", "--profile", "work",
		"--agent-version", "1.8.2", "--allow-host", "API.EXAMPLE.COM.")
	if code != 0 {
		t.Fatal(code, stderr)
	}
	for i := 0; i < 2; i++ {
		args := s.argv(t)
		if value(args, "--allow-host-pattern") != "api.example.com" ||
			!slices.Contains(args, "--block-private") {
			t.Fatal(args)
		}
		_, stderr, code = s.run(t, s.project, "", 0)
		if code != 0 || !strings.Contains(stderr, "Outbound host allowlist: api.example.com") {
			t.Fatal(code, stderr)
		}
	}
	_, stderr, code = s.run(t, s.project, "", 0, "--clear-allow-hosts")
	if code != 0 || slices.Contains(s.argv(t), "--allow-host-pattern") {
		t.Fatal(code, stderr)
	}
}
