package e2e

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRealOpenCodeVM(t *testing.T) {
	fixture, _ := realVMSmoke(t, "opencode", "2.3.2")
	t.Run("EnvironmentForwarding", func(t *testing.T) {
		const source = `import { writeFileSync } from "node:fs";
export default {
  id: "agentnook.env-probe",
  setup(ctx) {
    writeFileSync(ctx.location.directory + "/` + envProbeFile + `", process.env.` + exampleEnv + ` ?? "<unset>");
  },
};`
		fixture.writeOpenCodeProbePlugin(t, "env-probe", source)
		// Listing agents initializes the workspace plugin without a model request.
		fixture.testEnvironmentProbe(t, "debug", "agents", "--standalone")
	})
	t.Run("CredentialSubstitution", func(t *testing.T) {
		f := fixture.withWorkspace(t, "credential-https")
		probe := f.prepareCredentialProbe(t)
		f.writeOpenCodeProbePlugin(t, "credential-probe", fmt.Sprintf(`import { execFileSync } from "node:child_process";
export default {
  id: "agentnook.credential-probe",
  setup() {
    execFileSync("node", [%q, %q], { stdio: "inherit" });
  },
};`, guestCredentialProbe, probe.url))
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		probe.run(t, probe.command(ctx, f, "opencode", "debug", "agents", "--standalone"))
	})
}

func (f realVMFixture) writeOpenCodeProbePlugin(t *testing.T, name, source string) {
	t.Helper()
	plugin := filepath.Join(f.workspace, ".opencode", "plugins", name)
	if err := os.MkdirAll(plugin, 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := fmt.Sprintf(`{"name":"agentnook-%s","type":"module","exports":"./index.mjs"}`, name)
	for name, contents := range map[string]string{"package.json": manifest, "index.mjs": source} {
		if err := os.WriteFile(filepath.Join(plugin, name), []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
