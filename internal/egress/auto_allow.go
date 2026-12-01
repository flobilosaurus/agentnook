package egress

import (
	"context"
	"net"
	"net/netip"
	"sync"
	"time"
)

const hostResolutionTimeout = 3 * time.Second

type hostLookup func(context.Context, string, string) ([]netip.Addr, error)

var carrierGradeNAT = netip.MustParsePrefix("100.64.0.0/10")

// resolveAutoAllow takes one host-side DNS snapshot per launch. The broker
// authorizes only the destination IP attested by smolvm, never guest SNI or
// HTTP Host. smolvm still enforces the private-network floor before dialing.
func resolveAutoAllow(hosts []string, lookup hostLookup) (map[netip.Addr]bool, []string) {
	if len(hosts) == 0 {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), hostResolutionTimeout)
	defer cancel()
	results := make([][]netip.Addr, len(hosts))
	jobs := make(chan int, len(hosts))
	for i := range hosts {
		jobs <- i
	}
	close(jobs)
	var workers sync.WaitGroup
	for range min(len(hosts), 8) {
		workers.Go(func() {
			for i := range jobs {
				if ctx.Err() != nil {
					return
				}
				// Canonical exact names; don't let DNS search domains expand them.
				if addrs, err := lookup(ctx, "ip", hosts[i]+"."); err == nil {
					results[i] = addrs
				}
			}
		})
	}
	workers.Wait()

	allowed := make(map[netip.Addr]bool)
	var unresolved []string
	for i, addrs := range results {
		public := false
		for _, addr := range addrs {
			addr = addr.Unmap()
			if !addr.IsGlobalUnicast() || addr.IsPrivate() || carrierGradeNAT.Contains(addr) {
				continue
			}
			allowed[addr] = true
			public = true
		}
		if !public {
			unresolved = append(unresolved, hosts[i])
		}
	}
	return allowed, unresolved
}

func (b *Broker) UnresolvedHosts() []string {
	return append([]string(nil), b.unresolvedHosts...)
}

func Start(root string, info Info, allowHosts ...string) (*Broker, error) {
	return start(root, info, allowHosts, net.DefaultResolver.LookupNetIP)
}
