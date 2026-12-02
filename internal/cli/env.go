package cli

import (
	"fmt"

	"github.com/flobilosaurus/agentnook/internal/config"
)

func checkedEnvNames(names []string, lookup func(string) (string, bool)) ([]string, error) {
	normalized, err := config.NormalizeEnvNames(names)
	if err != nil {
		return nil, fmt.Errorf("--env: %w", err)
	}
	for _, name := range normalized {
		if _, ok := lookup(name); !ok {
			return nil, fmt.Errorf("--env: %s is not exported on the host", name)
		}
	}
	return normalized, nil
}

// envForwardArgs builds references, never copying values into the launch plan.
func envForwardArgs(names []string) []string {
	var args []string
	for _, name := range names {
		args = append(args, "--secret-env", name+"="+name)
	}
	return args
}
