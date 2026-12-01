package e2e

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

//go:embed testdata/credential-probe.cjs
var credentialProbeSource []byte

const (
	guestCredentialProbe = "/workspace/.agentnook-credential-probe.cjs"
	credentialTestHost   = "httpbin.org"
)

type credentialProbe struct {
	url, auth, report string
}

func (f realVMFixture) prepareCredentialProbe(t *testing.T) credentialProbe {
	t.Helper()
	if os.Getenv("AGENTNOOK_VM_CREDENTIAL_SMOKE") != "1" {
		t.Skip("set AGENTNOOK_VM_CREDENTIAL_SMOKE=1 to use the public HTTPS test endpoint")
	}
	if err := os.WriteFile(filepath.Join(f.workspace, filepath.Base(guestCredentialProbe)), credentialProbeSource, 0o600); err != nil {
		t.Fatal(err)
	}
	// The public HTTPS endpoint validates Basic Auth and returns a status. Use
	// synthetic inputs only; the encoded header value stays on the host.
	user, password := "agentnook-"+rand.Text(), "synthetic-vm-probe"
	return credentialProbe{
		url:    "https://" + credentialTestHost + "/basic-auth/" + user + "/" + password,
		auth:   base64.StdEncoding.EncodeToString([]byte(user + ":" + password)),
		report: filepath.Join(f.workspace, ".agentnook-credential-result.json"),
	}
}

func (p credentialProbe) shellCommand() string { return "node " + guestCredentialProbe + " " + p.url }

func (p credentialProbe) command(ctx context.Context, f realVMFixture, agent string, agentArgs ...string) *exec.Cmd {
	cmd := f.command(ctx, append([]string{"--agent", agent, "--profile", "smoke", "--network", "full",
		"--allow-host", credentialTestHost, "--credential", "smoke=AGENTNOOK_E2E_CREDENTIAL@" + credentialTestHost, "--"}, agentArgs...)...)
	cmd.Env = append(cmd.Env, "AGENTNOOK_E2E_CREDENTIAL="+p.auth)
	return cmd
}

func (p credentialProbe) run(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("agent launch: %v\n%s", err, output)
	}
	p.check(t, string(output))
}

func (p credentialProbe) check(t *testing.T, output string) {
	t.Helper()
	if strings.Contains(output, p.auth) {
		t.Fatal("the encoded dummy credential appeared in agent output")
	}
	data, err := os.ReadFile(p.report)
	if err != nil {
		t.Fatalf("credential probe did not produce a report: %v\n%s", err, output)
	}
	var got struct{ Anonymous, Authenticated int }
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.Anonymous != 401 || got.Authenticated != 200 {
		t.Fatalf("expected HTTP 401 and 200, got %d and %d\n%s", got.Anonymous, got.Authenticated, output)
	}
}
