package cli

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestTCPPortBindingsAreLaunchOnly(t *testing.T) {
	f := setup(t)
	flags := []string{"--port", "01455:01455", "--port=8080:80"}
	want := []string{"--port", "1455:1455", "--port", "8080:80"}
	assertPlan := func(plan []string) {
		t.Helper()
		i := slices.Index(plan, "--port")
		if i < 0 || i+len(want) > slices.Index(plan, "--") || !slices.Equal(plan[i:i+len(want)], want) ||
			!slices.Contains(plan, "--block-private") || !slices.Contains(plan, "--mediated-egress") {
			t.Fatal("unexpected launch plan", plan)
		}
	}
	f.run(t, 0, append([]string{"--network", "ask"}, flags...)...)
	assertPlan(f.argv)
	if !strings.Contains(f.errOut.String(), "Inbound TCP: host loopback port 1455 -> guest port 1455") {
		t.Fatal(f.errOut.String())
	}
	configFile := filepath.Join(f.data, "config.toml")
	before := readEnvTestFile(t, configFile)
	if bytes.Contains(before, []byte("1455")) || bytes.Contains(before, []byte("8080")) {
		t.Fatal("ports persisted in config")
	}
	if bytes.Contains(readEnvTestFile(t, filepath.Join(f.root, "smolvm.log")), []byte("--port")) {
		t.Fatal("port passed to image build")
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
	f.run(t, 0, "--", "--port", "agent-only")
	if index := slices.Index(f.argv, "--"); index < 0 || slices.Contains(f.argv[:index], "--port") ||
		!slices.Equal(f.argv[len(f.argv)-2:], []string{"--port", "agent-only"}) {
		t.Fatal("port reused on launch or consumed as agent argument", f.argv)
	}
}

func TestTCPPortBindingsRejectInvalidArgumentsBeforeSetup(t *testing.T) {
	f := setup(t)
	for _, tc := range []struct {
		bindings []string
		want     string
	}{
		{[]string{""}, "expected HOST:GUEST"},
		{[]string{"1455"}, "expected HOST:GUEST"},
		{[]string{"0.0.0.0:1455:1455"}, "host port"},
		{[]string{"1455:1455/udp"}, "guest port"},
		{[]string{"1024-1025:80-81"}, "host port"},
		{[]string{"1023:80"}, "host port"},
		{[]string{"0:80"}, "host port"},
		{[]string{"65536:80"}, "host port"},
		{[]string{"8080:0"}, "guest port"},
		{[]string{"8080:65536"}, "guest port"},
		{[]string{"8080:80", "08080:81"}, "host port 8080 is declared more than once"},
	} {
		var args []string
		for _, binding := range tc.bindings {
			args = append(args, "--port", binding)
		}
		f.run(t, 2, args...)
		if !strings.Contains(f.errOut.String(), tc.want) {
			t.Fatal(f.errOut.String())
		}
		assertNoData(t, f)
	}
	if f.agentPrompt.calls != 0 || f.prompt.calls != 0 || f.resolves != 0 {
		t.Fatal("invalid port reached setup")
	}
}
