package herdr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// SpawnOptions are chosen by the host, never by the guest.
type SpawnOptions struct {
	Project, DataRoot, Nook, Smolvm string
	ValidatePath                    func(string) error
}

type Spawner struct {
	options                 SpawnOptions
	git, checkout, common   string
	mainCheckout            string // Native TUI creation requires the main checkout.
	base                    string
	tui, app, core, pane    string
	appHome, home, terminal string
	coreEnv                 []string
	runtimeEnv              []string
	run                     func(context.Context, string, []string, ...string) ([]byte, error)
}

var commitPattern = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

func PrepareSpawner(options SpawnOptions) (*Spawner, error) {
	s := &Spawner{options: options, run: output}
	// Desktop can launch from a different host HOME than the parent's shell.
	// Keep the runtime/catalog context, without copying credentials or args.
	for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "SMOLVM_DATA_DIR"} {
		if value, ok := os.LookupEnv(key); ok {
			s.runtimeEnv = append(s.runtimeEnv, "export "+key+"="+shellWord(value))
		} else {
			s.runtimeEnv = append(s.runtimeEnv, "unset "+key)
		}
	}
	var err error
	if s.git, err = exec.LookPath("git"); err != nil {
		return nil, errors.New("spawn requires Git on the host")
	}
	if os.Getenv("HERDR_ENV") == "1" {
		s.pane = os.Getenv("HERDR_PANE_ID")
		if !panePattern.MatchString(s.pane) || os.Getenv("HERDR_SOCKET_PATH") == "" {
			return nil, errors.New("spawn requires an active Herdr TUI pane")
		}
		if s.tui, err = exec.LookPath("herdr"); err != nil {
			return nil, errors.New("spawn requires herdr on the host PATH")
		}
	} else {
		s.terminal = os.Getenv("HC_TERMINAL_ID")
		socket := os.Getenv("HC_TERMINAL_SOCKET")
		if socket == "" {
			socket = os.Getenv("HC_SOCKET")
		}
		if !panePattern.MatchString(s.terminal) || socket == "" {
			return nil, errors.New("--allow-spawn requires a terminal in Herdr Desktop or Herdr TUI")
		}
		if s.app, err = exec.LookPath("herdr-app"); err != nil {
			return nil, errors.New("spawn requires herdr-app on the host PATH")
		}
		if s.core, err = exec.LookPath("herdr-core"); err != nil {
			return nil, errors.New("spawn requires herdr-core on the host PATH")
		}
		account, err := user.Current()
		if err != nil || !filepath.IsAbs(account.HomeDir) {
			return nil, errors.New("could not find the Herdr user's home directory")
		}
		s.home = account.HomeDir
		s.appHome = os.Getenv("HERDR_APP_HOME")
		if s.appHome == "" {
			s.appHome = filepath.Join(s.home, ".config", "herdr-app")
		}
		s.coreEnv = append(os.Environ(), "HC_SOCKET="+socket)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := s.checkTerminal(ctx); err != nil {
		return nil, err
	}
	s.checkout, err = s.gitPath(ctx, options.Project, "--show-toplevel")
	if err != nil {
		return nil, errors.New("spawn requires a Git checkout on the host")
	}
	s.common, err = s.gitPath(ctx, s.checkout, "--git-common-dir")
	if err != nil {
		return nil, errors.New("could not resolve the shared Git directory")
	}
	gitDir, err := s.gitPath(ctx, s.checkout, "--absolute-git-dir")
	if err != nil {
		return nil, errors.New("could not resolve checkout Git metadata")
	}
	// Never trust Git data writable through the managed agent profile.
	for _, path := range []string{s.checkout, s.common, gitDir} {
		if err := options.ValidatePath(path); err != nil {
			return nil, err
		}
	}
	if s.tui != "" {
		list, err := s.gitRead(ctx, s.checkout, "worktree", "list", "--porcelain", "-z")
		main, rest, ok := strings.Cut(list, "\x00") // Git lists the main checkout first.
		if err != nil || !ok || !strings.HasPrefix(main, "worktree ") || strings.HasPrefix(rest, "bare\x00") {
			return nil, errors.New("Herdr TUI spawn requires a main Git checkout on the host")
		}
		s.mainCheckout, err = filepath.EvalSymlinks(strings.TrimPrefix(main, "worktree "))
		if err != nil || !filepath.IsAbs(s.mainCheckout) || strings.ContainsAny(s.mainCheckout, "\x00\r\n") {
			return nil, errors.New("could not resolve the main Git checkout")
		}
		if err := options.ValidatePath(s.mainCheckout); err != nil {
			return nil, err
		}
	}
	s.base, err = s.gitRead(ctx, s.checkout, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil || !commitPattern.MatchString(s.base) {
		return nil, errors.New("spawn requires a committed HEAD")
	}
	return s, nil
}

func output(ctx context.Context, binary string, env []string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Env = env
	cmd.WaitDelay = time.Second
	return cmd.Output()
}

func (s *Spawner) gitRead(ctx context.Context, checkout string, args ...string) (string, error) {
	env := slices.DeleteFunc(os.Environ(), func(entry string) bool { return strings.HasPrefix(entry, "GIT_") })
	env = append(env, "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "GIT_NO_LAZY_FETCH=1", "GIT_NO_REPLACE_OBJECTS=1")
	out, err := s.run(ctx, s.git, env, append([]string{"-c", "core.fsmonitor=false", "-C", checkout}, args...)...)
	return strings.TrimSuffix(string(out), "\n"), err
}

func (s *Spawner) gitPath(ctx context.Context, checkout, arg string) (string, error) {
	path, err := s.gitRead(ctx, checkout, "rev-parse", "--path-format=absolute", arg)
	if err != nil || !filepath.IsAbs(path) || strings.ContainsAny(path, "\x00\r\n") {
		return "", errors.New("invalid Git path")
	}
	return filepath.EvalSymlinks(path)
}

func (s *Spawner) desktop(ctx context.Context, args ...string) ([]byte, error) {
	env := append(os.Environ(), "HERDR_APP_HOME="+s.appHome)
	return s.run(ctx, s.app, env, args...)
}

func (s *Spawner) checkTerminal(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	if s.tui != "" {
		if _, err := s.run(ctx, s.tui, nil, "pane", "get", s.pane); err != nil {
			return errors.New("Herdr TUI is not responding for this pane")
		}
		return nil
	}
	var layout struct {
		Spaces []struct {
			Machine string
			Tabs    []struct{ Terminals []struct{ Terminal string } }
		}
	}
	data, err := s.desktop(ctx, "ls")
	if err != nil || json.Unmarshal(data, &layout) != nil {
		return errors.New("Herdr Desktop is not responding")
	}
	for _, space := range layout.Spaces {
		if space.Machine != "" {
			continue
		}
		for _, tab := range space.Tabs {
			for _, terminal := range tab.Terminals {
				if terminal.Terminal == s.terminal {
					if _, err := s.run(ctx, s.core, s.coreEnv, "server", "status", "--json"); err != nil {
						return errors.New("herdr-core is not responding for this terminal")
					}
					return nil
				}
			}
		}
	}
	return errors.New("parent terminal is not in a local Herdr Desktop space")
}

// Launch creates a fresh worktree, then hands off an interactive nook command.
// A partial failure never deletes the worktree or its branch.
func (s *Spawner) Launch(ctx context.Context, branch string, childArgs []string, input []byte) error {
	ctx, cancel := context.WithTimeout(ctx, 110*time.Second)
	defer cancel()
	if err := s.checkTerminal(ctx); err != nil {
		return err
	}
	if _, err := s.gitRead(ctx, s.checkout, "check-ref-format", "--branch", branch); err != nil {
		return errors.New("invalid Git branch name")
	}
	var exit *exec.ExitError
	if _, err := s.gitRead(ctx, s.checkout, "show-ref", "--verify", "--quiet", "refs/heads/"+branch); err == nil {
		return errors.New("branch already exists; choose a fresh branch")
	} else if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		return errors.New("could not check whether the branch exists")
	}
	createCtx, stop := context.WithTimeout(ctx, 85*time.Second)
	defer stop()
	var checkout, pane string
	var err error
	if s.tui != "" {
		checkout, pane, err = s.createTUI(createCtx, branch)
	} else {
		checkout, err = s.createDesktop(createCtx, branch)
	}
	if err != nil {
		return err
	}
	if err := s.verifyCheckout(ctx, checkout, branch); err != nil {
		return fmt.Errorf("worktree created, child not launched: %w", err)
	}
	if err := s.launchInteractive(ctx, checkout, pane, childArgs, input); err != nil {
		return fmt.Errorf("worktree kept; could not confirm interactive launch: %w", err)
	}
	return nil
}

func (s *Spawner) createTUI(ctx context.Context, branch string) (string, string, error) {
	out, err := s.run(ctx, s.tui, nil, "worktree", "create", "--cwd", s.mainCheckout,
		"--branch", branch, "--base", s.base, "--no-focus")
	if err != nil {
		return "", "", errors.New("Herdr TUI worktree creation failed; check the Herdr workspace list")
	}
	var result struct {
		Result struct {
			Type     string
			Worktree struct {
				Path, Branch string
				Linked       bool `json:"is_linked_worktree"`
			}
			Pane struct {
				ID string `json:"pane_id"`
			} `json:"root_pane"`
		}
	}
	if json.Unmarshal(out, &result) != nil || result.Result.Type != "worktree_created" ||
		!result.Result.Worktree.Linked || result.Result.Worktree.Branch != branch || !panePattern.MatchString(result.Result.Pane.ID) {
		return "", "", errors.New("unexpected Herdr TUI worktree response; check the Herdr workspace list")
	}
	return result.Result.Worktree.Path, result.Result.Pane.ID, nil
}

func desktopWorktreeRoot(appHome, home string) (string, error) {
	path := filepath.Join(home, ".herdr", "worktrees")
	data, err := os.ReadFile(filepath.Join(appHome, "settings.json"))
	if err == nil {
		var settings struct {
			Worktrees struct{ Directory json.RawMessage }
		}
		if err = json.Unmarshal(data, &settings); err != nil {
			return "", errors.New("invalid Herdr Desktop settings.json")
		}
		if directory := settings.Worktrees.Directory; directory != nil && string(directory) != "null" {
			if json.Unmarshal(directory, &path) != nil || strings.TrimSpace(path) == "" {
				return "", errors.New("invalid Herdr Desktop worktrees.directory")
			}
		}
	} else if !os.IsNotExist(err) {
		return "", errors.New("could not read Herdr Desktop settings.json")
	}
	path = strings.ReplaceAll(path, `\`, "/")
	if path == "~" {
		path = home
	} else if strings.HasPrefix(path, "~/") {
		path = filepath.Join(home, path[2:])
	}
	if !filepath.IsAbs(path) || strings.ContainsAny(path, "\x00\r\n") {
		return "", errors.New("Herdr Desktop worktrees.directory must be absolute or start with ~/")
	}
	return filepath.Clean(path), nil
}

func (s *Spawner) createDesktop(ctx context.Context, branch string) (string, error) {
	root, err := desktopWorktreeRoot(s.appHome, s.home)
	if err != nil {
		return "", err
	}
	repo := filepath.Base(s.common)
	if repo == ".git" || repo == ".bare" {
		repo = filepath.Base(filepath.Dir(s.common))
	}
	// In the allowed ASCII branch alphabet, only slash needs replacement.
	name := strings.Trim(strings.ReplaceAll(branch, "/", "-"), "-")
	checkout, err := futurePath(filepath.Join(root, repo, name))
	if err != nil {
		return "", errors.New("could not resolve the Herdr worktree destination")
	}
	if err := s.options.ValidatePath(checkout); err != nil {
		return "", errors.New("Herdr worktree destination overlaps protected storage or is not mountable")
	}
	if _, err := os.Lstat(checkout); !os.IsNotExist(err) {
		return "", errors.New("Herdr worktree destination already exists or is inaccessible")
	}
	_, err = s.run(ctx, s.core, s.coreEnv, "exec", "--cwd", s.checkout, "--timeout", "80", "--",
		s.git, "-c", "core.hooksPath="+os.DevNull, "-c", "core.fsmonitor=false", "-c", "submodule.recurse=false",
		"worktree", "add", "--no-track", "-b", branch, "--", checkout, s.base)
	if err != nil {
		return "", errors.New("Herdr Core could not create the worktree; check the Git worktree list")
	}
	return checkout, nil
}

// Resolve existing ancestors too, without following a dangling symlink.
func futurePath(path string) (string, error) {
	if _, err := os.Lstat(path); err == nil || !os.IsNotExist(err) {
		return filepath.EvalSymlinks(path)
	}
	parent := filepath.Dir(path)
	if parent == path {
		return "", errors.New("unresolvable worktree path")
	}
	parent, err := futurePath(parent)
	if err != nil {
		return "", err
	}
	return filepath.Join(parent, filepath.Base(path)), nil
}

func (s *Spawner) verifyCheckout(ctx context.Context, checkout, branch string) error {
	if !filepath.IsAbs(checkout) {
		return errors.New("Herdr returned a relative checkout path")
	}
	path, err := filepath.EvalSymlinks(checkout)
	if err != nil || path == s.checkout || s.options.ValidatePath(path) != nil {
		return errors.New("invalid child checkout path")
	}
	common, err := s.gitPath(ctx, path, "--git-common-dir")
	if err != nil || common != s.common {
		return errors.New("the child checkout does not belong to the source repository")
	}
	ref, err := s.gitRead(ctx, path, "symbolic-ref", "-q", "HEAD")
	if err != nil || ref != "refs/heads/"+branch {
		return errors.New("the child checkout is not on the requested branch")
	}
	head, err := s.gitRead(ctx, path, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil || head != s.base {
		return errors.New("the child checkout has an unexpected base commit")
	}
	return nil
}

func shellWord(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'" }

func (s *Spawner) launchInteractive(ctx context.Context, checkout, pane string, args []string, input []byte) error {
	// Herdr TUI's pane.run submits a line to the interactive shell. Submit only
	// a fixed command with a short, generated ASCII path. The guest task stays
	// in the private launcher file, not in PTY input or Herdr's command parser.
	dir, err := os.MkdirTemp("/tmp", "nook-child-")
	if err != nil {
		return errors.New("could not prepare the child launcher")
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var inputDone <-chan error
	words := []string{s.options.Nook}
	if len(input) > 0 {
		socket, done, closeInput, err := launchInput(ctx, s.options.DataRoot, dir, input)
		if err != nil {
			return err
		}
		defer closeInput()
		inputDone = done
		words = append(words, "--spawn-input", socket)
	}
	script := filepath.Join(dir, "launch")
	words = append(words, args...)
	for i := range words {
		words[i] = shellWord(words[i])
	}
	text := `if [ ! -t 0 ] || [ ! -t 1 ]; then echo 'nook: child needs a terminal' >&2; exit 1; fi` + "\n" +
		"cd " + shellWord(checkout) + " || exit 1\n" +
		"export AGENTNOOK_HOME=" + shellWord(s.options.DataRoot) + "\n" + strings.Join(s.runtimeEnv, "\n") + "\n" +
		"export PATH=" + shellWord(filepath.Dir(s.options.Smolvm)) + `:"$PATH"` + "\n" +
		`/bin/rm -f -- "$0" || exit 1` + "\nexec " + strings.Join(words, " ") + "\n"
	if err := os.WriteFile(script, []byte(text), 0o600); err != nil {
		return errors.New("could not write the child launcher")
	}
	if s.tui != "" {
		if _, err := s.run(ctx, s.tui, nil, "pane", "run", pane, "/bin/sh "+script); err != nil {
			return errors.New("Herdr TUI did not accept the launch command")
		}
	} else {
		params, _ := json.Marshal(struct {
			Folder  string   `json:"folder"`
			Machine string   `json:"machine"`
			Argv    []string `json:"argv"`
			Focus   bool     `json:"focus"`
		}{Folder: checkout, Argv: []string{"/bin/sh", script}})
		out, err := s.desktop(ctx, "do", "space.new", string(params))
		var result struct{ Space string }
		if err != nil || json.Unmarshal(out, &result) != nil || result.Space == "" {
			return errors.New("Herdr Desktop did not confirm the new space")
		}
	}
	// A queued command is not yet a running child. The script acknowledges
	// only after checking stdin/stdout are a PTY and entering the checkout.
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		if _, err := os.Stat(script); os.IsNotExist(err) {
			if inputDone != nil {
				select {
				case err := <-inputDone:
					if err != nil {
						return errors.New("could not hand inherited grants to child")
					}
				case <-ctx.Done():
					return errors.New("child did not receive inherited grants")
				}
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return errors.New("the child launcher did not start in a terminal; open the worktree in Herdr")
		case <-ticker.C:
		}
	}
}
