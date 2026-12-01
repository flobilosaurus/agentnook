package egress

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"testing"
)

func TestBrokerAutomaticallyApprovesOnlyHostResolvedIPs(t *testing.T) {
	root := t.TempDir()
	hosts := []string{"listed.example", "private.example", "missing.example"}
	lookup := func(_ context.Context, network, name string) ([]netip.Addr, error) {
		if network != "ip" {
			t.Errorf("unexpected lookup network %q", network)
		}
		switch name {
		case "listed.example.":
			return []netip.Addr{netip.MustParseAddr("203.0.113.8"), netip.MustParseAddr("2001:db8::8")}, nil
		case "private.example.":
			return []netip.Addr{
				netip.MustParseAddr("::ffff:127.0.0.1"), netip.MustParseAddr("10.10.1.1"),
				netip.MustParseAddr("169.254.169.254"), netip.MustParseAddr("100.96.0.1"),
				netip.MustParseAddr("fd00:ec2::254"),
			}, nil
		case "missing.example.":
			return nil, errors.New("DNS unavailable")
		default:
			t.Errorf("unexpected lookup %q", name)
			return nil, errors.New("unexpected lookup")
		}
	}
	b, err := start(root, Info{Project: "/project", Profile: "work", Agent: "test-agent"}, hosts, lookup)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if got := b.UnresolvedHosts(); !slices.Equal(got, hosts[1:]) {
		t.Fatal(got)
	}
	for _, addr := range []string{"203.0.113.8:443", "[::ffff:203.0.113.8]:22", "[2001:db8::8]:8080"} {
		verdict(t, connectFlow(t, b, 1, addr, nil), 0)
	}
	if got := b.snapshot().Requests; len(got) != 0 {
		t.Fatal(got)
	}
	for _, tc := range []struct {
		addr string
		data []byte
	}{
		{"203.0.113.9:443", hello("listed.example")},
		{"203.0.113.9:80", []byte("GET / HTTP/1.1\r\nHost: listed.example\r\n\r\n")},
		{"127.0.0.1:443", hello("private.example")},
		{"10.10.1.1:443", nil},
		{"169.254.169.254:80", nil},
		{"100.96.0.1:443", nil},
		{"[fd00:ec2::254]:443", nil},
		{"203.0.113.10:443", hello("missing.example")},
	} {
		c := connectFlow(t, b, 1, tc.addr, tc.data)
		entry := waitEntries(t, root, 1)[0]
		if entry.Request.Target != tc.addr {
			t.Fatal(entry)
		}
		if err := Decide(entry, "deny"); err != nil {
			t.Fatal(err)
		}
		verdict(t, c, 1)
	}
}
