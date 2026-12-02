package cli

import (
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/flobilosaurus/agentnook/internal/agents/registry"
	"github.com/flobilosaurus/agentnook/internal/config"
	"github.com/flobilosaurus/agentnook/internal/vm"
)

func TestSpawnOptInIsRunScoped(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("requires Git")
	}
	f := setup(t)
	t.Setenv("PATH", os.Getenv("PATH")+string(os.PathListSeparator)+filepath.Dir(git))
	for _, args := range [][]string{{"init", "-q"}, {"-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "core.hooksPath=" + os.DevNull, "commit", "-qm", "base", "--allow-empty"}} {
		if out, err := exec.Command(git, args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	f.run(t, 0, "--agent", "pi", "--profile", "work")
	t.Setenv("HERDR_ENV", "")
	t.Setenv("HC_TERMINAL_ID", "")
	f.run(t, 1, "--allow-spawn")
	if !strings.Contains(f.errOut.String(), "requires a terminal in Herdr") || f.runs != 1 {
		t.Fatalf("started without Herdr: %s", f.errOut.String())
	}
	f.run(t, 2, "--no-workspace", "--allow-spawn")
	f.run(t, 2, "--mount", ".:/extra", "--allow-spawn")
	f.run(t, 2, "--spawn-inherit", "env")
	if !strings.Contains(f.errOut.String(), "--spawn-inherit requires --allow-spawn") {
		t.Fatal(f.errOut.String())
	}
	f.run(t, 2, "--allow-spawn", "--spawn-inherit", "private")
	f.run(t, 2, "--allow-spawn", "--spawn-inherit", "mounts", "--mount", ".:/extra")
	f.run(t, 0, "--allow-spawn", "--spawn-inherit", "env", "--spawn-inherit=mounts", "--spawn-inherit", "credentials", "--dry-run")
	if !strings.Contains(f.out.String(), f.project+":/workspace:ro") || strings.Contains(f.out.String(), "--mount-socket") || f.runs != 1 {
		t.Fatalf("dry run opened broker or misrepresented mount: %s", f.out.String())
	}
	t.Setenv("HERDR_ENV", "1")
	t.Setenv("HERDR_PANE_ID", "w1:p1")
	t.Setenv("HERDR_SOCKET_PATH", "/fake/socket")
	if err := os.WriteFile(filepath.Join(f.root, "bin", "herdr"), []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	f.run(t, 0, "--allow-spawn")
	if !slices.Contains(f.argv, f.project+":/workspace:ro") || len(launchFlagValues(f.argv, "--mount-socket")) != 1 ||
		!slices.Contains(f.argv, "/run/agentnook-spawn/tool/spawn.ts") {
		t.Fatal(f.argv)
	}
	f.run(t, 0)
	if !slices.Contains(f.argv, f.project+":/workspace") || slices.Contains(f.argv, "--mount-socket") ||
		slices.Contains(f.argv, "/run/agentnook-spawn/tool/spawn.ts") {
		t.Fatal(f.argv)
	}
}

func TestCaptureSelectedSpawnGrants(t *testing.T) {
	t.Setenv("NOOK_TEST_API_KEY", "synthetic key")
	t.Setenv("NOOK_TEST_ENV", "")
	t.Setenv("NOOK_TEST_UNRELATED", "never inherited")
	mount := config.Mount{Host: "/home/project", Guest: "/extra", ReadOnly: true}
	for _, category := range []string{"none", "credentials", "env", "mounts"} {
		t.Run(category, func(t *testing.T) {
			var inherit spawnInheritance
			if category != "none" {
				if err := inherit.add(category); err != nil {
					t.Fatal(err)
				}
			}
			input, err := inherit.capture([]string{"NOOK_TEST_ENV"}, []config.Mount{mount}, []string{testBinding})
			if err != nil {
				t.Fatal(err)
			}
			var grants spawnGrants
			if category == "none" {
				if len(input) != 0 {
					t.Fatal("sent grants without opt-in")
				}
				return
			}
			if err := json.Unmarshal(input, &grants); err != nil {
				t.Fatal(err)
			}
			if (len(grants.CredentialSpecs) != 0) != (category == "credentials") ||
				(len(grants.EnvNames) != 0) != (category == "env") || (len(grants.Mounts) != 0) != (category == "mounts") {
				t.Fatal("wrong grant categories")
			}
			switch category {
			case "credentials":
				if len(grants.Values) != 1 || string(grants.Values["NOOK_TEST_API_KEY"]) != "synthetic key" {
					t.Fatal("wrong credential values")
				}
			case "env":
				if value, ok := grants.Values["NOOK_TEST_ENV"]; len(grants.Values) != 1 || !ok || len(value) != 0 {
					t.Fatal("empty env value not preserved")
				}
			case "mounts":
				if len(grants.Values) != 0 || !slices.Equal(grants.Mounts, []config.Mount{mount}) {
					t.Fatal("wrong mounts")
				}
			}
		})
	}
}

func TestChildLaunchUsesInheritedGrantsWithoutSaving(t *testing.T) {
	f := setup(t)
	t.Setenv("NOOK_TEST_ENV", "inherited env")
	t.Setenv("NOOK_TEST_API_KEY", "inherited credential")
	t.Setenv("NOOK_TEST_OLD_ENV", "stale")
	t.Setenv("NOOK_TEST_OLD_KEY", "stale credential")
	f.run(t, 0, "--env", "NOOK_TEST_OLD_ENV", "--mount", ".:/stale",
		"--credential", "stale=NOOK_TEST_OLD_KEY@stale.example.com")
	mount := config.Mount{Host: filepath.Join(f.root, "extra with spaces"), Guest: "/extra", ReadOnly: true}
	if err := os.Mkdir(mount.Host, 0o700); err != nil {
		t.Fatal(err)
	}
	inherit := spawnInheritance{credentials: true, env: true, mounts: true}
	input, err := inherit.capture([]string{"NOOK_TEST_ENV"}, []config.Mount{mount}, []string{testBinding})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("NOOK_TEST_ENV", "different in Herdr")
	t.Setenv("NOOK_TEST_API_KEY", "")
	socketDir, err := os.MkdirTemp("/tmp", "nook-test-input-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(socketDir)
	socket := filepath.Join(socketDir, "sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	done := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err == nil {
			_, err = conn.Write(input)
			_ = conn.Close()
		}
		done <- err
	}()
	baseRunner := f.app.Runner
	var hostValues map[string][]byte
	f.app.Runner = func(bin string, args []string, io vm.IO) int {
		hostValues = io.HostValues
		return baseRunner(bin, args, io)
	}
	f.run(t, 0, "--spawn-input", socket, "--workspace", "--agent", "pi", "--profile", "work",
		"--clear-env", "--clear-mounts", "--clear-credentials", "--clear-allow-private")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if len(hostValues) != 2 || string(hostValues["NOOK_TEST_ENV"]) != "inherited env" ||
		string(hostValues["NOOK_TEST_API_KEY"]) != "inherited credential" {
		t.Fatal("child did not receive parent's host values")
	}
	for flag, want := range map[string]string{"--credential": testBinding, "--secret-env": "NOOK_TEST_ENV=NOOK_TEST_ENV", "--volume": mount.Host + ":/extra:ro"} {
		if !slices.Contains(launchFlagValues(f.argv, flag), want) {
			t.Fatalf("missing %s %s", flag, want)
		}
	}
	log := strings.Join(f.argv, "\n") + f.errOut.String() + f.out.String()
	for _, forbidden := range []string{"inherited env", "inherited credential", "NOOK_TEST_OLD_ENV", "NOOK_TEST_OLD_KEY", ":/stale"} {
		if strings.Contains(log, forbidden) {
			t.Fatal("child launch leaked values or used stale grants")
		}
	}
	if selected := f.load(t).Projects[f.project].Agents["pi"]; len(selected.EnvNames) != 0 || len(selected.Mounts) != 0 || len(selected.CredentialSpecs) != 0 {
		t.Fatal("child saved inherited grants")
	}
	f.run(t, 0)
	if slices.Contains(f.argv, "--credential") || slices.Contains(f.argv, "--secret-env") || slices.Contains(f.argv, mount.Host+":/extra:ro") {
		t.Fatal("normal launch reused inherited grants")
	}
}

func TestChildSettingsAndPromptAreConstrained(t *testing.T) {
	for _, adapter := range registry.All() {
		t.Run(adapter.Spec().Name, func(t *testing.T) {
			task := "--print\n@file\n$(echo shell)"
			selection := config.Project{Profile: "existing", VM: config.Defaults(), Network: "ask",
				EnvNames: []string{"SECRET"}, CredentialSpecs: []string{testBinding}, AllowHosts: []string{"api.example.com"},
				Mounts: []config.Mount{{Host: "/one", Guest: "/secret"}}, AllowPrivate: []string{"10.0.0.0/8"}}
			args := childArgs(adapter, "child-image", selection, task)
			sep := slices.Index(args, "--")
			if sep < 0 || !slices.Equal(args[sep+1:], adapter.PromptArgs(task)) || len(args) != sep+2 ||
				!strings.Contains(args[sep+1], task) || strings.HasPrefix(args[sep+1], task) {
				t.Fatal(args)
			}
			flags := args[:sep]
			for _, required := range []string{"--workspace", "--clear-env", "--clear-mounts", "--clear-credentials", "--clear-allow-private", "api.example.com", "ask", "existing", "child-image"} {
				if !slices.Contains(flags, required) {
					t.Fatalf("missing %s: %v", required, args)
				}
			}
			for _, forbidden := range []string{"--allow-spawn", "--env", "--mount", "--credential", testBinding, "--allow-private", "10.0.0.0/8", "SECRET"} {
				if slices.Contains(flags, forbidden) {
					t.Fatalf("unexpected %s: %v", forbidden, args)
				}
			}
		})
	}
}
