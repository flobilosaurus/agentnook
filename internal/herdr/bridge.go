// Package herdr forwards shared agent telemetry to the host terminal.
// The guest never receives Herdr's socket or authority over a different pane.
package herdr

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/flobilosaurus/agentnook/internal/telemetry"
)

const (
	source         = "agentnook"
	commandTimeout = 3 * time.Second
)

var (
	panePattern  = regexp.MustCompile(`^[A-Za-z0-9:_-]{1,128}$`)
	agentPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
)

// Bridge owns only host-side lifecycle authority and its telemetry reader.
// The caller owns the shared telemetry launch and closes it after the bridge.
type Bridge struct {
	runID, binary, pane, agent string
	displayAgent               string
	env                        []string
	reader                     *telemetry.Reader
	sequence                   uint64
	started                    time.Time
	session                    string
	claimed, unknown           bool
	cancel                     context.CancelFunc
	done                       chan struct{}
	once                       sync.Once
	command                    func(context.Context, []string) error
	terminal                   io.Writer // Herdr Desktop consumes status on the host PTY.
	lastStatus                 string
}

// Prepare returns nil without an active telemetry launch and a host Herdr
// context, or when forwarding is opted out. No files are created.
func Prepare(launch *telemetry.Launch, agent, project string, terminal io.Writer) (*Bridge, error) {
	if launch == nil || os.Getenv("AGENTNOOK_HERDR") == "0" {
		return nil, nil
	}
	now := time.Now()
	b := &Bridge{runID: launch.RunID(), agent: agent, started: now, sequence: uint64(now.UnixMicro())}
	// Prefer the inner TUI when it is running inside a Desktop terminal.
	if os.Getenv("HERDR_ENV") == "1" {
		b.pane = os.Getenv("HERDR_PANE_ID")
		if b.pane == "" || os.Getenv("HERDR_SOCKET_PATH") == "" {
			return nil, nil
		}
		if !panePattern.MatchString(b.pane) {
			return nil, errors.New("invalid Herdr pane ID")
		}
		binary, err := exec.LookPath("herdr")
		if err != nil {
			return nil, errors.New("herdr not found on PATH")
		}
		b.binary, b.command = binary, b.exec
		b.displayAgent = projectTitle(project)
		// Do not forward credentials or profile-specific environment.
		for _, key := range []string{"HOME", "USER", "LOGNAME", "PATH", "LANG", "HERDR_ENV", "HERDR_PANE_ID", "HERDR_SOCKET_PATH"} {
			b.env = append(b.env, key+"="+os.Getenv(key))
		}
	} else if terminal != nil && os.Getenv("HC_TERMINAL_ID") != "" {
		b.terminal = terminal
	} else {
		return nil, nil
	}
	if !agentPattern.MatchString(agent) {
		return nil, errors.New("invalid Herdr agent name")
	}
	reader, err := telemetry.Open(launch.Dir())
	if err != nil {
		return nil, err
	}
	b.reader = reader
	return b, nil
}

func (b *Bridge) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	b.cancel, b.done = cancel, make(chan struct{})
	go func() {
		defer close(b.done)
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				b.poll(ctx, now)
			}
		}
	}()
}

func (b *Bridge) poll(ctx context.Context, now time.Time) {
	sample := b.reader.Poll(now)
	if ctx.Err() != nil {
		return
	}
	if sample.Advanced {
		b.session, b.unknown = sample.Report.SessionID, false
		_ = b.report(ctx, sample.State())
	} else if !sample.Fresh && now.Sub(b.started) >= telemetry.StaleAfter && !b.unknown {
		b.unknown = b.report(ctx, "unknown") == nil
	}
}

func (b *Bridge) call(ctx context.Context, action string, options ...string) error {
	b.sequence++
	args := []string{"pane", action, b.pane, "--source", source, "--agent", b.agent, "--seq", strconv.FormatUint(b.sequence, 10)}
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	return b.command(ctx, append(args, options...))
}

func (b *Bridge) report(ctx context.Context, state string) error {
	if b.terminal != nil {
		return b.reportTerminal(state)
	}
	// Even a timed-out CLI might have claimed authority; always release on exit.
	b.claimed = true
	if b.session != "" {
		options := []string{"--applies-to-source", source,
			"--token", "agentnook_run_id=" + b.runID, "--token", "agentnook_session_id=" + b.session, "--ttl-ms", "5000"}
		if b.displayAgent != "" {
			options = append(options, "--display-agent", b.displayAgent)
		}
		_ = b.call(ctx, "report-metadata", options...)
	}
	return b.call(ctx, "report-agent", "--state", state)
}

// OSC 7501 has no unknown state. Clear stale status instead of showing an
// agent as busy indefinitely. Never include guest-provided data.
func (b *Bridge) reportTerminal(state string) error {
	var payload string
	switch state {
	case "idle", "working", "blocked":
		payload = "state=" + state + ":app=" + b.agent
	default:
		state, payload = "clear", "state=clear"
	}
	if state == b.lastStatus || (state == "clear" && !b.claimed) {
		return nil
	}
	// Even an incomplete write may have published status. Retry on the next
	// heartbeat and still attempt to clear on exit.
	b.claimed, b.lastStatus = true, ""
	if _, err := io.WriteString(b.terminal, "\x1b]7501;"+payload+"\x1b\\"); err != nil {
		return err
	}
	b.claimed, b.lastStatus = state != "clear", state
	return nil
}

func (b *Bridge) exec(ctx context.Context, args []string) error {
	cmd := exec.CommandContext(ctx, b.binary, args...)
	cmd.Env = b.env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	return cmd.Run()
}

// Close releases metadata and lifecycle authority even after signal cancellation.
func (b *Bridge) Close() {
	b.once.Do(func() {
		if b.cancel != nil {
			b.cancel()
			<-b.done
		}
		if b.terminal != nil {
			_ = b.reportTerminal("clear")
		} else if b.claimed {
			_ = b.call(context.Background(), "report-metadata", "--applies-to-source", source,
				"--clear-token", "agentnook_run_id", "--clear-token", "agentnook_session_id", "--clear-display-agent")
			_ = b.call(context.Background(), "release-agent")
		}
		_ = b.reader.Close()
	})
}
