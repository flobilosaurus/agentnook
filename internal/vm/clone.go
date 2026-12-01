package vm

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// CloneProjectFlag is a host-only launch-plan entry, stripped before smolvm.
const CloneProjectFlag = "--clone-project"
const CloneProjectLabel = "agentnook.clone-project"

func gitEnv() []string {
	var env []string
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "GIT_") {
			env = append(env, entry)
		}
	}
	return append(env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1", "GIT_NO_REPLACE_OBJECTS=1", "GIT_ALLOW_PROTOCOL=")
}

// CheckClone validates the source without creating a bundle or contacting a remote.
func CheckClone(project string) error {
	if !validCloneProject(project) {
		return errors.New("--clone requires a clean absolute project path without control characters")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	git, err := exec.LookPath("git")
	if err != nil {
		return errors.New("--clone requires Git on the host")
	}
	read := func(args ...string) string {
		cmd := exec.CommandContext(ctx, git, append([]string{"-C", project, "rev-parse"}, args...)...)
		cmd.Env = gitEnv()
		out, err := cmd.Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
	if read("--is-inside-work-tree") != "true" || read("--verify", "HEAD^{commit}") == "" {
		return errors.New("--clone requires a Git checkout with a committed HEAD")
	}
	if read("--is-shallow-repository") != "false" {
		return errors.New("--clone requires a non-shallow Git checkout; fetch the full history first")
	}
	return nil
}

// Bundle only HEAD, not other branches, reflogs, index, config, or working files.
// Starting from HEAD works for detached checkouts and linked worktrees too.
func bundleClone(session *Session, project, dest string, streams IO) int {
	return session.run("git", []string{"-C", project, "bundle", "create", dest, "HEAD"}, streams, gitEnv())
}

const checkoutBundle = `
bundle=$1
trap 'rm -f -- "$bundle"' EXIT
export GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null GIT_TERMINAL_PROMPT=0
git -c core.hooksPath=/dev/null clone --quiet --no-checkout --no-tags --template= -- "$bundle" /workspace
git -C /workspace remote remove origin
git -C /workspace -c core.hooksPath=/dev/null checkout --quiet --detach HEAD
if [ -n "$2" ]; then
  git -C /workspace remote add -- origin "$2"
  if [ -n "$3" ]; then
    git -C /workspace remote set-url --push -- origin "$3"
  fi
fi
`

func seedClone(session *Session, binary, name, bundle, guestBundle string, remote cloneRemote, streams IO) int {
	if code := session.Run(binary, []string{"machine", "cp", "--mode", "0600", bundle, name + ":" + guestBundle}, streams); code != 0 {
		fmt.Fprintln(streams.Err, "nook: could not copy the Git bundle into the VM")
		return code
	}
	if code := session.Run(binary, []string{"machine", "exec", "--name", name, "--stream",
		"--workdir", "/", "--user", "root", "--", "/bin/sh", "-eu", "-c", checkoutBundle, "agentnook-clone", guestBundle, remote.fetch, remote.push}, streams); code != 0 {
		fmt.Fprintln(streams.Err, "nook: could not check out the Git bundle inside the VM")
		return code
	}
	return 0
}

func validCloneProject(project string) bool {
	return filepath.IsAbs(project) && filepath.Clean(project) == project && !strings.ContainsAny(project, "\x00\r\n")
}
