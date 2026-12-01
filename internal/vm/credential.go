package vm

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/flobilosaurus/agentnook/internal/config"
)

var (
	credentialName   = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)
	credentialHost   = regexp.MustCompile(`^(\*\.)?[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*$`)
	credentialHeader = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_`|~-]+$")
)

// CredentialEnvNames validates the CLI shape before any raw argument reaches
// smolvm (which can echo invalid specs). smolvm owns credential policy validation.
func CredentialEnvNames(specs []string) ([]string, error) {
	var envNames []string
	bindings, variables := map[string]bool{}, map[string]bool{}
	invalid := errors.New("--credential: expected NAME=ENV_VAR@HOST[,HOST...][:body][:set-header=HEADER], not a secret value")
	for _, spec := range specs {
		name, rest, hasName := strings.Cut(spec, "=")
		variable, targets, hasTarget := strings.Cut(rest, "@")
		if !hasName || !hasTarget || !credentialName.MatchString(name) {
			return nil, invalid
		}
		if _, err := config.NormalizeEnvNames([]string{variable}); err != nil {
			return nil, invalid
		}
		hosts, modifiers, more := strings.Cut(targets, ":")
		for host := range strings.SplitSeq(hosts, ",") {
			if !credentialHost.MatchString(strings.TrimSpace(host)) {
				return nil, invalid
			}
		}
		body, header := false, false
		for more {
			var option string
			option, modifiers, more = strings.Cut(modifiers, ":")
			value, setsHeader := strings.CutPrefix(option, "set-header=")
			switch {
			case option == "body" && !body:
				body = true
			case setsHeader && !header && credentialHeader.MatchString(value):
				header = true
			default:
				return nil, invalid
			}
		}
		if bindings[name] {
			return nil, fmt.Errorf("--credential: binding %s is declared more than once", name)
		}
		if variables[variable] {
			return nil, fmt.Errorf("--credential: %s is bound more than once", variable)
		}
		bindings[name], variables[variable] = true, true
		envNames = append(envNames, variable)
	}
	return envNames, nil
}

// ValidateCredentialHosts checks already validated bindings before saving a launch
// selection. Credentials must not silently add hosts to the network allowlist.
func ValidateCredentialHosts(specs, allowHosts []string) error {
	if len(allowHosts) == 0 {
		return nil
	}
	for _, spec := range specs {
		_, targets, _ := strings.Cut(spec, "@")
		hosts, _, _ := strings.Cut(targets, ":")
		for host := range strings.SplitSeq(hosts, ",") {
			host = strings.ToLower(strings.TrimSpace(host))
			if !slices.Contains(allowHosts, host) {
				return fmt.Errorf("--credential host %q must be listed explicitly with --allow-host; wildcard bindings are not supported with this allowlist", host)
			}
		}
	}
	return nil
}
