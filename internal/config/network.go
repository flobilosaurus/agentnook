package config

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
)

// NormalizePrivateCIDRs canonicalizes CLI input without interpreting names or
// ambiguous IPv4-mapped IPv6 ranges. No guest-controlled DNS enters this policy.
func NormalizePrivateCIDRs(values []string) ([]string, error) {
	var result []string
	for _, value := range values {
		prefix, err := netip.ParsePrefix(value)
		if err != nil || prefix.Addr().Is4In6() {
			return nil, fmt.Errorf("invalid private-network CIDR %q: use an IPv4 or IPv6 prefix, for example 10.20.0.0/16", value)
		}
		canonical := prefix.Masked().String()
		if !slices.Contains(result, canonical) {
			result = append(result, canonical)
		}
	}
	return result, nil
}

// NormalizeAllowHosts accepts exact ASCII DNS names, not IPs, ports, or wildcards.
func NormalizeAllowHosts(values []string) ([]string, error) {
	var result []string
	for _, value := range values {
		host := strings.TrimSuffix(value, ".")
		if !validAllowHost(host) {
			return nil, fmt.Errorf("invalid allowlisted host %q: use an exact ASCII DNS hostname, for example api.openai.com", value)
		}
		host = strings.ToLower(host)
		if !slices.Contains(result, host) {
			result = append(result, host)
		}
	}
	return result, nil
}

func validAllowHost(host string) bool {
	if len(host) > 253 {
		return false
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return false
	}
	for label := range strings.SplitSeq(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := range len(label) {
			b := label[i]
			if !(b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '-') {
				return false
			}
		}
	}
	return true
}

// ValidateNetwork rejects combinations that could widen the selected egress policy.
func (p Project) ValidateNetwork() error {
	if err := ValidateNetwork(p.Network); err != nil {
		return err
	}
	normalized, err := NormalizePrivateCIDRs(p.AllowPrivate)
	if err != nil {
		return err
	}
	if !slices.Equal(normalized, p.AllowPrivate) {
		return errors.New("private-network exceptions must be canonical CIDRs without duplicates")
	}
	if p.Network == "ask" && len(p.AllowPrivate) > 0 {
		return errors.New("private-network exceptions cannot be combined with --network ask: smolvm static allows bypass approvals; use --network full or --clear-allow-private")
	}
	hosts, err := NormalizeAllowHosts(p.AllowHosts)
	if err != nil {
		return err
	}
	if !slices.Equal(hosts, p.AllowHosts) {
		return errors.New("allowlisted hosts must be canonical DNS names without duplicates")
	}
	if len(hosts) > 0 && len(p.AllowPrivate) > 0 {
		return errors.New("--allow-host cannot be combined with --allow-private; use --clear-allow-private or --clear-allow-hosts")
	}
	return nil
}
