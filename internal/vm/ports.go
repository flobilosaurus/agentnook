package vm

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// TCPPortBindings validates and canonicalizes smolvm's single-port TCP mappings.
func TCPPortBindings(values []string) ([]string, error) {
	var bindings []string
	seen := make(map[uint64]bool)
	for _, value := range values {
		host, guest, ok := strings.Cut(value, ":")
		if !ok {
			return nil, errors.New("--port: expected HOST:GUEST (TCP port numbers)")
		}
		h, err := strconv.ParseUint(host, 10, 16)
		if err != nil || h < 1024 {
			// smolvm may bind privileged host ports on wildcard before filtering.
			return nil, errors.New("--port: host port must be a number from 1024 to 65535")
		}
		g, err := strconv.ParseUint(guest, 10, 16)
		if err != nil || g == 0 {
			return nil, errors.New("--port: guest port must be a number from 1 to 65535")
		}
		if seen[h] {
			return nil, fmt.Errorf("--port: host port %d is declared more than once", h)
		}
		seen[h] = true
		bindings = append(bindings, fmt.Sprintf("%d:%d", h, g))
	}
	return bindings, nil
}
