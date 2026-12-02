package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"strconv"
	"time"

	"github.com/flobilosaurus/agentnook/internal/agents"
	"github.com/flobilosaurus/agentnook/internal/config"
	"github.com/flobilosaurus/agentnook/internal/herdr"
	"github.com/flobilosaurus/agentnook/internal/paths"
	"github.com/flobilosaurus/agentnook/internal/spawn"
	"github.com/flobilosaurus/agentnook/internal/vm"
)

const maxSpawnInput = 8 << 20

type spawnInheritance struct{ credentials, env, mounts bool }

func (s *spawnInheritance) add(category string) error {
	switch category {
	case "credentials":
		s.credentials = true
	case "env":
		s.env = true
	case "mounts":
		s.mounts = true
	default:
		return errors.New("expected credentials, env, or mounts")
	}
	return nil
}

// spawnGrants is sent only to the host launcher, not to the guest spawn broker client.
type spawnGrants struct {
	CredentialSpecs []string
	EnvNames        []string
	Mounts          []config.Mount
	Values          map[string][]byte // Preserve host values that are not UTF-8.
}

func (s spawnInheritance) capture(envNames []string, mounts []config.Mount, credentialSpecs []string) ([]byte, error) {
	var grants spawnGrants
	var credentialNames []string
	if s.credentials {
		grants.CredentialSpecs = credentialSpecs
		var err error
		credentialNames, err = vm.CredentialEnvNames(credentialSpecs)
		if err != nil {
			return nil, err
		}
	}
	if s.env {
		grants.EnvNames = envNames
	}
	if s.mounts {
		grants.Mounts = mounts
	}
	if len(grants.EnvNames)+len(grants.CredentialSpecs)+len(grants.Mounts) == 0 {
		return nil, nil
	}
	grants.Values = make(map[string][]byte)
	for _, names := range [][]string{grants.EnvNames, credentialNames} {
		for _, name := range names {
			if value, ok := os.LookupEnv(name); ok {
				grants.Values[name] = []byte(value)
			}
		}
	}
	input, err := json.Marshal(grants)
	if len(input) > maxSpawnInput {
		return nil, errors.New("inherited grants exceed host handoff size limit")
	}
	return input, err
}

func readSpawnGrants(socket string) (spawnGrants, error) {
	var grants spawnGrants
	unavailable := errors.New("cannot read inherited spawn grants")
	conn, err := net.DialTimeout("unix", socket, 5*time.Second)
	if err != nil {
		return grants, unavailable
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	data, err := io.ReadAll(io.LimitReader(conn, maxSpawnInput+1))
	if err != nil || len(data) > maxSpawnInput || json.Unmarshal(data, &grants) != nil {
		return spawnGrants{}, unavailable
	}
	return grants, nil
}

func prepareSpawn(p paths.Paths, project, smolvm string, adapter agents.Agent, image string, selection config.Project, tool *agents.SpawnToolPlan, input []byte) (*spawn.Broker, error) {
	nook, err := os.Executable()
	if err != nil {
		return nil, err
	}
	spawner, err := herdr.PrepareSpawner(herdr.SpawnOptions{
		Project: project, DataRoot: p.Root, Nook: nook, Smolvm: smolvm, ValidatePath: p.ValidateProject,
	})
	if err != nil {
		return nil, err
	}
	return spawn.Start(tool, func(ctx context.Context, request spawn.Request) error {
		return spawner.Launch(ctx, request.Branch, childArgs(adapter, image, selection, request.Task), input)
	})
}

// Clear saved settings as well as avoiding parent forwards; a path previously
// used by nook must not silently gain host access when recreated as a worktree.
func childArgs(adapter agents.Agent, image string, selection config.Project, task string) []string {
	network := selection.Network
	if network == "" {
		network = "full"
	}
	args := []string{"--workspace", "--agent", adapter.Spec().Name, "--profile", selection.Profile, "--image", image,
		"--cpus", strconv.Itoa(selection.VM.CPUs), "--mem", strconv.Itoa(selection.VM.Memory), "--storage", strconv.Itoa(selection.VM.Storage),
		"--clear-mounts", "--clear-env", "--clear-allow-private", "--network", network}
	if len(selection.AllowHosts) == 0 {
		args = append(args, "--clear-allow-hosts")
	}
	for _, host := range selection.AllowHosts {
		args = append(args, "--allow-host", host)
	}
	if task != "" {
		args = append(append(args, "--"), adapter.PromptArgs(task)...)
	}
	return args
}
