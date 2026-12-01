// Package spawn exposes a single, bounded worktree request to one VM run.
package spawn

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/flobilosaurus/agentnook/internal/agents"
)

const (
	guestDir    = agents.SpawnDir
	guestSocket = "/run/agentnook-spawn.sock"
	maxFrame    = 16 << 10
	maxTask     = 2048
)

var branchPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,95}$`)

//go:embed nook-spawn.cjs
var client []byte

type Request struct {
	Branch string `json:"branch"`
	Task   string `json:"task,omitempty"`
}

func (r Request) valid() bool {
	return branchPattern.MatchString(r.Branch) && len(r.Task) <= maxTask && utf8.ValidString(r.Task) &&
		!strings.ContainsFunc(r.Task, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' })
}

type response struct {
	Branch string `json:"branch,omitempty"`
	Error  string `json:"error,omitempty"`
}

type Broker struct {
	dir       string
	pluginDir string
	listener  *net.UnixListener
	cancel    context.CancelFunc
	done      chan struct{}
}

func Start(tool *agents.SpawnToolPlan, handle func(context.Context, Request) error) (*Broker, error) {
	// Use a short path even when TMPDIR exceeds the Unix socket path limit.
	dir, err := os.MkdirTemp("/tmp", "nook-spawn-")
	if err != nil {
		return nil, err
	}
	ready := false
	defer func() {
		if !ready {
			_ = os.RemoveAll(dir)
		}
	}()
	clientDir := filepath.Join(dir, "client")
	if err := os.Mkdir(clientDir, 0o700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(clientDir, "nook-spawn"), client, 0o755); err != nil {
		return nil, err
	}
	var pluginDir string
	if tool != nil {
		pluginDir = tool.PluginDir
		if pluginDir != "" && (!path.IsAbs(pluginDir) || path.Clean(pluginDir) != pluginDir || strings.ContainsAny(pluginDir, ":\x00\r\n") || len(tool.Files) == 0) {
			return nil, errors.New("invalid spawn tool plugin mount")
		}
		for name, data := range tool.Files {
			if !filepath.IsLocal(name) || name == "." || filepath.Clean(name) != name {
				return nil, errors.New("invalid spawn tool asset path")
			}
			file := filepath.Join(clientDir, "tool", name)
			if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
				return nil, err
			}
			if err := os.WriteFile(file, data, 0o600); err != nil {
				return nil, err
			}
		}
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, "sock"), Net: "unix"})
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	b := &Broker{dir: dir, pluginDir: pluginDir, listener: listener, cancel: cancel, done: make(chan struct{})}
	ready = true
	go b.serve(ctx, handle)
	return b, nil
}

func (b *Broker) Args(args []string) []string {
	i := slices.Index(args, "--")
	if i < 0 {
		return args
	}
	clientDir := filepath.Join(b.dir, "client")
	mounts := []string{"--mount-socket", b.listener.Addr().String() + ":" + guestSocket, "--volume", clientDir + ":" + guestDir + ":ro"}
	if b.pluginDir != "" {
		mounts = append(mounts, "--volume", filepath.Join(clientDir, "tool")+":"+b.pluginDir+":ro")
	}
	args = slices.Insert(slices.Clone(args), i, mounts...)
	i += len(mounts)
	return slices.Insert(args, i+1, "/bin/sh", "-c", `export PATH="/run/agentnook-spawn:$PATH"; exec "$@"`, "nook-spawn-path")
}

func (b *Broker) Close() {
	b.cancel()
	_ = b.listener.Close()
	<-b.done
	_ = os.RemoveAll(b.dir)
}

func (b *Broker) serve(ctx context.Context, handle func(context.Context, Request) error) {
	defer close(b.done)
	used := false
	for {
		conn, err := b.listener.AcceptUnix()
		if err != nil {
			return
		}
		func() {
			defer conn.Close()
			stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
			defer stop()
			_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
			r, err := readRequest(conn)
			res := response{}
			switch {
			case err != nil:
				res.Error = err.Error()
			case used:
				res.Error = "this nook run already requested a child"
			case ctx.Err() != nil:
				return
			default:
				// An error can leave a worktree behind. Never retry a mutation automatically.
				used = true
				if err := handle(ctx, r); err != nil {
					res.Error = err.Error()
				} else {
					res.Branch = r.Branch
				}
			}
			_ = conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
			_ = json.NewEncoder(conn).Encode(res)
		}()
	}
}

func readRequest(r io.Reader) (Request, error) {
	var req Request
	line, err := bufio.NewReaderSize(r, maxFrame).ReadSlice('\n')
	if err != nil || !utf8.Valid(line) {
		return req, errors.New("invalid spawn request frame")
	}
	d := json.NewDecoder(bytes.NewReader(line))
	d.DisallowUnknownFields()
	if err := d.Decode(&req); err != nil || !req.valid() || d.Decode(new(any)) != io.EOF {
		return req, errors.New("expected a branch name (up to 96 ASCII characters) and optional task (up to 2048 bytes)")
	}
	return req, nil
}
