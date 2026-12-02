package herdr

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/parser"
	"golang.org/x/sys/unix"
)

const maxTitleBytes = 4096

func projectTitle(project string) string {
	name := filepath.Base(project)
	if !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl) {
		return ""
	}
	return "[nook] " + name
}

// ProjectTitles marks guest terminal titles with the host project label.
// It keeps the original escape bytes and leaves other output alone.
// The caller must flush after the VM's last write. A nil result needs no wrapper.
func ProjectTitles(out io.Writer, project string) *titleWriter {
	title := projectTitle(project)
	if out == nil || title == "" {
		return nil
	}
	return &titleWriter{out: out, title: title, parser: ansi.NewParser(16, 64)}
}

type titleWriter struct {
	out     io.Writer
	title   string
	parser  *ansi.Parser
	pending []byte
}

// SetInitialTitle covers agents that do not set a title on startup.
func (w *titleWriter) SetInitialTitle() error {
	return w.write([]byte("\x1b]2;" + w.title + "\x1b\\"))
}

func (w *titleWriter) Write(p []byte) (int, error) {
	out := make([]byte, 0, len(p))
	for _, b := range p {
		previous := w.parser.State
		w.parser.Advance(nil, b, true) // More bytes may arrive in a subsequent Write.
		if len(w.pending) == 0 {
			if b == ansi.ESC && previous == parser.GroundState && w.parser.State == parser.EscapeState {
				w.pending = append(w.pending, b)
			} else {
				out = append(out, b)
			}
			continue
		}
		w.pending = append(w.pending, b)
		n := len(w.pending)
		end := 0
		keep := false
		switch n {
		case 2:
			keep = b == ']'
		case 3:
			keep = b == '0' || b == '2'
		case 4:
			keep = b == ';'
		default:
			switch {
			case previous == parser.OscStringState && b == ansi.BEL:
				end = 1
			case previous == parser.EscapeState && b == '\\' && w.pending[n-2] == ansi.ESC:
				end = 2
			default:
				keep = w.parser.State == parser.OscStringState || (previous == parser.OscStringState && b == ansi.ESC)
			}
		}
		switch {
		case end != 0:
			out = append(out, w.pending[:4]...)
			out = append(out, w.translate(string(w.pending[4:n-end]))...)
			out = append(out, w.pending[n-end:]...)
		case keep && n < maxTitleBytes:
			continue
		default:
			out = append(out, w.pending...)
		}
		w.pending = w.pending[:0]
	}
	if err := w.write(out); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (w *titleWriter) translate(title string) string {
	title = strings.TrimSpace(title)
	switch {
	case title == "" || title == "workspace" || title == "/workspace":
		return w.title
	case strings.HasPrefix(title, "/workspace/"):
		return w.title + strings.TrimPrefix(title, "/workspace")
	case title == w.title || strings.HasPrefix(title, w.title+" - ") || strings.HasPrefix(title, w.title+"/"):
		return title
	}
	title = strings.TrimSuffix(title, " - workspace")
	// Pi's icon identifies the agent; keep only its optional session name.
	if title == "π" {
		return w.title
	}
	return w.title + " - " + strings.TrimPrefix(title, "π - ")
}

func (w *titleWriter) Flush() error {
	err := w.write(w.pending)
	w.pending = w.pending[:0]
	return err
}

func (w *titleWriter) write(p []byte) error {
	for len(p) > 0 {
		n, err := w.out.Write(p)
		p = p[n:]
		if err == nil && len(p) != 0 {
			return io.ErrShortWrite
		}
		f, ok := w.out.(*os.File)
		if !ok || !errors.Is(err, unix.EAGAIN) {
			return err
		}
		// smolvm enables O_NONBLOCK on stdin, which can share its open
		// terminal with stdout. Wait for space rather than breaking the relay.
		fds := []unix.PollFd{{Fd: int32(f.Fd()), Events: unix.POLLOUT}}
		for {
			if _, err := unix.Poll(fds, -1); err == unix.EINTR {
				continue
			} else if err != nil {
				return err
			}
			break
		}
	}
	return nil
}
