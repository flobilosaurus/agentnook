package vm

import (
	"context"
	"errors"
	"io"
	"net/url"
	"os/exec"
	"regexp"
	"strings"
	"time"
	"unicode"
)

type cloneRemote struct{ fetch, push string }

// Read raw config, not git remote get-url: host insteadOf rewrites can inject
// credentials or select a transport helper that isn't available in the guest.
func readCloneRemote(project string, log io.Writer) cloneRemote {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	read := func(key string) (string, bool) {
		cmd := exec.CommandContext(ctx, "git", "-C", project, "config", "--null", "--get-all", key)
		cmd.Env = gitEnv()
		out, err := cmd.Output()
		if err != nil {
			var exit *exec.ExitError
			return "", len(out) == 0 && errors.As(err, &exit) && exit.ExitCode() == 1
		}
		value, ok := strings.CutSuffix(string(out), "\x00")
		return value, ok && safeCloneRemoteURL(value)
	}
	fetch, okFetch := read("remote.origin.url")
	push, okPush := read("remote.origin.pushurl")
	if !okFetch || !okPush || (fetch == "" && push != "") {
		// Never fall back to pushing to the fetch URL when an explicit push URL
		// exists but cannot be copied. Don't print any rejected URL.
		io.WriteString(log, "nook: origin not copied; use one credential-free HTTPS or SSH URL for fetch and at most one for push\n")
		return cloneRemote{}
	}
	return cloneRemote{fetch: fetch, push: push}
}

var scpCloneURL = regexp.MustCompile(`^([A-Za-z0-9_][A-Za-z0-9_.-]*@)?[A-Za-z0-9][A-Za-z0-9._-]*:[A-Za-z0-9_./~][A-Za-z0-9_./~+@=-]*$`)
var sshUsername = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)

func safeCloneRemoteURL(raw string) bool {
	if raw == "" || strings.ContainsAny(raw, "\\?#") || strings.IndexFunc(raw, func(r rune) bool {
		return unicode.IsControl(r) || unicode.IsSpace(r)
	}) >= 0 {
		return false
	}
	if !strings.Contains(raw, "://") && scpCloneURL.MatchString(raw) {
		return true
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || strings.HasPrefix(u.Hostname(), "-") ||
		u.Path == "" || strings.IndexFunc(u.Path, unicode.IsControl) >= 0 {
		return false
	}
	switch u.Scheme {
	case "https":
		return u.User == nil
	case "ssh":
		if u.User == nil {
			return true
		}
		_, hasPassword := u.User.Password()
		return !hasPassword && sshUsername.MatchString(u.User.Username())
	default:
		return false
	}
}
