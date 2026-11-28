package e2e

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestRealClaudeVM(t *testing.T) {
	fixture, _ := realVMSmoke(t, "claude", "2.1.323")
	t.Run("EnvironmentForwarding", func(t *testing.T) {
		const settings = `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"printf '%s' \"$` + exampleEnv + `\" > /workspace/` + envProbeFile + `"}]}]}}`
		// Trigger startup hooks without signing in or sending a model request.
		fixture.testEnvironmentProbe(t, "--init-only", "--strict-mcp-config", "--settings", settings)
	})
	t.Run("CredentialSubstitution", func(t *testing.T) {
		f := fixture.withWorkspace(t, "credential-https")
		probe := f.prepareCredentialProbe(t)
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		settings := fmt.Sprintf(`{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":%q,"timeout":50}]}]}}`, probe.shellCommand())
		probe.run(t, probe.command(ctx, f, "claude", "--init-only", "--strict-mcp-config", "--settings", settings))
	})
}
