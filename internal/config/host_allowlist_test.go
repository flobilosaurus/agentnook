package config

import (
	"slices"
	"strings"
	"testing"
)

func TestNormalizeAllowHosts(t *testing.T) {
	got, err := NormalizeAllowHosts([]string{"GIT.Example.COM.", "git.example.com", "api2.example.com"})
	if err != nil || !slices.Equal(got, []string{"git.example.com", "api2.example.com"}) {
		t.Fatal(got, err)
	}
	for _, bad := range []string{
		"", "*", "*.example.com", "example.com:443", "https://example.com", "example.com/path",
		"example.com,other.example.com", "example..com", "example.com..", " example.com", "example.com\n",
		"127.0.0.1", "::1", "10.20.0.0/16", "K.example.com", "bad_name.com", "bad-.com", "-bad.com",
		strings.Repeat("a", 64) + ".com", strings.Repeat(strings.Repeat("a", 63)+".", 4) + "com",
	} {
		if _, err := NormalizeAllowHosts([]string{bad}); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestHostAllowlistConfigValidation(t *testing.T) {
	p := Project{Network: "ask", AllowHosts: []string{"example.com"}}
	if err := p.ValidateNetwork(); err != nil {
		t.Fatal(err)
	}
	for _, p := range []Project{
		{AllowHosts: []string{"EXAMPLE.COM"}},
		{AllowHosts: []string{"example.com", "example.com"}},
		{AllowHosts: []string{"example.com"}, AllowPrivate: []string{"127.0.0.1/32"}},
	} {
		if err := p.ValidateNetwork(); err == nil {
			t.Errorf("accepted %+v", p)
		}
	}
}
