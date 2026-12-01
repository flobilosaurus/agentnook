package e2e

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func (f realVMFixture) testPiNoWorkspace(t *testing.T) {
	t.Helper()
	const hostFile = ".agentnook-host-only"
	const guestFile = ".agentnook-guest-only"
	if err := os.WriteFile(filepath.Join(f.workspace, hostFile), []byte("host"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	for i := range 2 {
		args := []string{"--", "--offline", "--no-session"}
		if i == 0 {
			args = append([]string{"--agent", "pi", "--profile", "smoke", "--no-workspace"}, args...)
		}
		pi := startTestTerminal(t, f.command(ctx, args...))
		pi.expect(t, 90*time.Second, `Pi can explain its own features`)
		if i == 0 {
			watch := startTestTerminal(t, f.command(ctx, "watch"))
			watch.expect(t, 15*time.Second, `guest-only \(no project mount\)`)
			watch.send(t, "q")
			watch.wait(t)
		}
		pi.send(t, `!test "$PWD" = /workspace && test ! -e `+hostFile+` && test ! -e `+guestFile+` && touch `+guestFile+` && printf 'workspace=<%s>\n' guest-only`+"\r")
		pi.expect(t, 15*time.Second, `workspace=<guest-only>`)
		pi.send(t, "/quit\r")
		pi.wait(t)
		if _, err := os.Stat(filepath.Join(f.workspace, guestFile)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("guest write reached host project", err)
		}
	}
}
