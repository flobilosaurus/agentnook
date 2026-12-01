package vm

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"
)

func TestSafeCloneRemoteURL(t *testing.T) {
	for _, raw := range []string{
		"https://github.com/org/repo.git", "https://git.example.test:8443/org/repo.git",
		"git@github.com:org/repo.git", "ssh://git@git.example.test:2222/org/repo.git",
		"ssh://[2001:db8::1]/org/repo.git",
	} {
		if !safeCloneRemoteURL(raw) {
			t.Errorf("rejected %q", raw)
		}
	}
	for _, raw := range []string{
		"", "/home/user/repo", "../repo", "file:///home/user/repo", "http://example.test/a",
		"git://example.test/a", "ext::danger", "https://token@example.test/a",
		"https://user:token@example.test/a", "ssh://git:token@example.test/a",
		"https://example.test/a?token=secret", "https://example.test/a#secret",
		"https://example.test/a%0Ab", "https://example.test/a\x00https://example.test/b",
		"-oProxyCommand@foo:bar", "ssh://git@-example.test/a",
	} {
		if safeCloneRemoteURL(raw) {
			t.Errorf("accepted %q", raw)
		}
	}
}

func TestReadCloneRemoteNeverCopiesRewritesOrUnsafePushURL(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("Git required")
	}
	project := t.TempDir()
	gitTest(t, project, "init", "-q")
	var log bytes.Buffer
	if got := readCloneRemote(project, &log); got != (cloneRemote{}) || log.Len() > 0 {
		t.Fatal(got, log.String())
	}
	const fetch = "https://example.test/org/repo.git"
	const push = "git@example.test:org/repo.git"
	gitTest(t, project, "remote", "add", "origin", fetch)
	gitTest(t, project, "remote", "set-url", "--push", "origin", push)
	gitTest(t, project, "config", "url.https://hidden-token@example.test/.insteadOf", "https://example.test/")
	if got := readCloneRemote(project, &log); got != (cloneRemote{fetch: fetch, push: push}) || log.Len() > 0 {
		t.Fatal(got, log.String())
	}
	gitTest(t, project, "config", "--add", "remote.origin.pushurl", "https://example.test/other.git")
	if got := readCloneRemote(project, &log); got != (cloneRemote{}) || !strings.Contains(log.String(), "not copied") {
		t.Fatal(got, log.String())
	}
	log.Reset()
	gitTest(t, project, "config", "--replace-all", "remote.origin.pushurl", "https://secret-token@example.test/a")
	if got := readCloneRemote(project, &log); got != (cloneRemote{}) || !strings.Contains(log.String(), "not copied") || strings.Contains(log.String(), "secret-token") {
		t.Fatal("invalid origin was copied or exposed in warning")
	}
}
