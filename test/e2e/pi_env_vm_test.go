package e2e

import (
	"context"
	"regexp"
	"testing"
	"time"
)

func (f realVMFixture) testPiCredentialPlaceholder(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := f.command(ctx, "--agent", "pi", "--profile", "smoke", "--network", "full",
		"--credential", "smoke=AGENTNOOK_E2E_CREDENTIAL@api.example.com", "--", "--offline", "--no-session")
	cmd.Env = append(cmd.Env, "AGENTNOOK_E2E_CREDENTIAL=test-only-host-value")
	pi := startTestTerminal(t, cmd)
	pi.expect(t, 90*time.Second, `Pi can explain its own features`)
	pi.send(t, `!test -s /run/smol/credentials/ca.pem && printf 'credential=<%s>\n' "$AGENTNOOK_E2E_CREDENTIAL"`+"\r")
	pi.expect(t, 20*time.Second, `credential=<SMOL_PLACEHOLDER_SMOKE_[0-9A-Fa-f]+>`)
	pi.send(t, "/quit\r")
	pi.wait(t)
}

func (f realVMFixture) testPiHostAllowlist(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := f.command(ctx, "--agent", "pi", "--profile", "smoke", "--allow-host", "example.com",
		"--credential", "smoke=AGENTNOOK_E2E_CREDENTIAL@example.com", "--", "--offline", "--no-session")
	cmd.Env = append(cmd.Env, "AGENTNOOK_E2E_CREDENTIAL=test-only-host-value")
	pi := startTestTerminal(t, cmd)
	pi.expect(t, 90*time.Second, `Pi can explain its own features`)
	pi.send(t, `!curl -q -fsS --noproxy '*' --max-time 15 -o /dev/null https://example.com; allowed=$?; curl -q -fsS --noproxy '*' --max-time 15 -o /dev/null https://www.example.com; denied=$?; printf 'allowlist=<%d:%d>\n' "$allowed" "$denied"`+"\r")
	pi.expect(t, 40*time.Second, `allowlist=<0:6>`)
	pi.send(t, `!printf 'credential=<%s>\n' "$AGENTNOOK_E2E_CREDENTIAL"`+"\r")
	pi.expect(t, 20*time.Second, `credential=<SMOL_PLACEHOLDER_SMOKE_[0-9A-Fa-f]+>`)
	pi.send(t, "/quit\r")
	pi.wait(t)
}

func (f realVMFixture) testPiCredentialSubstitution(t *testing.T) {
	t.Helper()
	probe := f.prepareCredentialProbe(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	pi := startTestTerminal(t, probe.command(ctx, f, "pi", "--offline", "--no-session"))
	pi.expect(t, 90*time.Second, `Pi can explain its own features`)
	pi.send(t, "!"+probe.shellCommand()+"\r")
	pi.expect(t, 50*time.Second, `credential-probe=<done>`)
	pi.send(t, "/quit\r")
	pi.wait(t)
	probe.check(t, pi.text())
}

func (f realVMFixture) testPiEnvironmentForwarding(t *testing.T) {
	testEnvironmentLaunches(t, func(t *testing.T, ctx context.Context, flags []string, want string) {
		if len(flags) > 0 {
			// The fresh workspace needs an explicit selection on its first launch.
			flags = append([]string{"--agent", "pi", "--profile", "smoke"}, flags...)
		}
		cmd := f.command(ctx, append(flags, "--", "--offline", "--no-session")...)
		cmd.Env = append(cmd.Env, exampleEnv+"="+want)
		pi := startTestTerminal(t, cmd)
		pi.expect(t, 90*time.Second, `Pi can explain its own features`)

		// The expected value is not in the echoed input. Delimit it to check the full value.
		pi.send(t, `!printf 'nook-env=<%s>\n' "$`+exampleEnv+`"`+"\r")
		pi.expect(t, 20*time.Second, regexp.QuoteMeta("nook-env=<"+want+">"))
		pi.send(t, "/quit\r")
		pi.wait(t)
	})
}
