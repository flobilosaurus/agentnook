package herdr

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
)

// launchInput transfers selected grants without exposing values in argv, shell
// source or files. The socket lives under AGENTNOOK_HOME, which agentnook
// forbids as a workspace or extra mount; the short alias fits Unix sun_path.
func launchInput(ctx context.Context, root, launcherDir string, input []byte) (string, <-chan error, func(), error) {
	unavailable := errors.New("could not prepare host-only spawn input")
	dir, err := os.MkdirTemp(root, ".spawn-input-")
	if err != nil {
		return "", nil, nil, unavailable
	}
	alias := filepath.Join(launcherDir, "input")
	if err := os.Symlink(dir, alias); err != nil {
		_ = os.RemoveAll(dir)
		return "", nil, nil, unavailable
	}
	socket := filepath.Join(alias, "sock")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	if err != nil {
		_ = os.RemoveAll(dir)
		return "", nil, nil, unavailable
	}
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(ctx, func() { _ = listener.Close() })
	cleanup := func() {
		cancel()
		stop()
		_ = listener.Close()
		_ = os.RemoveAll(dir)
	}
	done := make(chan error, 1)
	go func() {
		conn, err := listener.AcceptUnix()
		_ = listener.Close() // One child; unlink the endpoint before sending.
		if err == nil {
			stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
			_, err = conn.Write(input)
			stop()
			_ = conn.Close()
		}
		done <- err
	}()
	return socket, done, cleanup, nil
}
