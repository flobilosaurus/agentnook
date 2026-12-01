package cli

import (
	"context"
	"os"
	"strconv"

	"github.com/flobilosaurus/agentnook/internal/agents"
	"github.com/flobilosaurus/agentnook/internal/config"
	"github.com/flobilosaurus/agentnook/internal/herdr"
	"github.com/flobilosaurus/agentnook/internal/paths"
	"github.com/flobilosaurus/agentnook/internal/spawn"
)

func prepareSpawn(p paths.Paths, project, smolvm string, adapter agents.Agent, image string, selection config.Project, tool *agents.SpawnToolPlan) (*spawn.Broker, error) {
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
		return spawner.Launch(ctx, request.Branch, childArgs(adapter, image, selection, request.Task))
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
