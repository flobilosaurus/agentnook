package spawn

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/flobilosaurus/agentnook/internal/agents"
)

func TestBrokerAcceptsOneRequestAndCleansUp(t *testing.T) {
	calls := make(chan Request, 2)
	b, err := Start(nil, func(_ context.Context, r Request) error {
		calls <- r
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	send := func(data string) response {
		t.Helper()
		conn, err := net.Dial("unix", b.listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		if _, err := conn.Write([]byte(data + "\n")); err != nil {
			t.Fatal(err)
		}
		var res response
		if err := json.NewDecoder(conn).Decode(&res); err != nil {
			t.Fatal(err)
		}
		return res
	}
	for _, data := range []string{
		`{"branch":"feat/one","path":"/tmp/evil"}`,
		`{"branch":"-b"}`,
		`{"branch":"feat/one","task":"\u001b[0m"}`,
		`{"branch":"feat/one"}{"branch":"feat/two"}`,
		`{"branch":"feat/one","task":"` + strings.Repeat("a", maxTask+1) + `"}`,
	} {
		if res := send(data); res.Error == "" {
			t.Fatalf("accepted %q", data)
		}
	}
	if res := send(`{"branch":"feat/one","task":"line one\nline two"}`); res.Error != "" || res.Branch != "feat/one" {
		t.Fatal(res)
	}
	if res := send(`{"branch":"feat/two"}`); !strings.Contains(res.Error, "already requested") {
		t.Fatal(res)
	}
	if len(calls) != 1 || <-calls != (Request{Branch: "feat/one", Task: "line one\nline two"}) {
		t.Fatal("unexpected requests delivered")
	}
	b.Close()
	if _, err := os.Stat(b.dir); !os.IsNotExist(err) {
		t.Fatalf("broker directory persisted: %v", err)
	}
}

func TestBrokerMountsNativeToolReadOnly(t *testing.T) {
	tool := &agents.SpawnToolPlan{PluginDir: "/etc/example/plugins/nook", Files: map[string][]byte{"nested/tool.js": []byte("test asset")}}
	b, err := Start(tool, func(context.Context, Request) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	plugin := filepath.Join(b.dir, "client", "tool")
	args := b.Args([]string{"machine", "run", "--", "agent"})
	if !slices.Contains(args[:slices.Index(args, "--")], plugin+":"+tool.PluginDir+":ro") {
		t.Fatal(args)
	}
	got, err := os.ReadFile(filepath.Join(plugin, "nested", "tool.js"))
	if err != nil || string(got) != "test asset" {
		t.Fatalf("spawn tool asset = %q, %v", got, err)
	}
}

func TestBrokerMountsOnlyClientAndSocket(t *testing.T) {
	b, err := Start(nil, func(context.Context, Request) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	original := []string{"machine", "run", "--block-private", "--", "mise-exec", "agent", "--task", "--"}
	args := b.Args(original)
	workload := slices.Index(args, "--")
	if !slices.Equal(args[3:workload], []string{
		"--mount-socket", filepath.Join(b.dir, "sock") + ":" + guestSocket,
		"--volume", filepath.Join(b.dir, "client") + ":" + guestDir + ":ro",
	}) || !slices.Equal(args[workload+5:], original[4:]) {
		t.Fatal(args)
	}
	if info, err := os.Stat(filepath.Join(b.dir, "client", "nook-spawn")); err != nil || info.Mode().Perm()&0o100 == 0 {
		t.Fatalf("client not executable: %v %v", info, err)
	}
}
