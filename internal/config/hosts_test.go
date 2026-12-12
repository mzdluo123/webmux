package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHostsValidationAndDiagnostics(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	raw := `
listen = "127.0.0.1:7681"
token = "primary-secret"

[[hosts]]
id = "wsl"
name = "WSL Ubuntu"
url = "http://127.0.0.1:7682/"
token = "downstream-secret"
platform = "WSL"
distro = "Ubuntu"

[[hosts]]
id = "mac-local"
url = "http://[::1]:7683"
`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path, true)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if len(cfg.Hosts) != 2 {
		t.Fatalf("expected 2 hosts, got %d", len(cfg.Hosts))
	}
	if cfg.Hosts[0].URL != "http://127.0.0.1:7682" {
		t.Fatalf("trailing slash not normalized: %q", cfg.Hosts[0].URL)
	}
	if cfg.Hosts[0].Platform != "wsl" {
		t.Fatalf("platform not lowercased: %q", cfg.Hosts[0].Platform)
	}
	if cfg.Hosts[0].Distro != "ubuntu" {
		t.Fatalf("distro not lowercased: %q", cfg.Hosts[0].Distro)
	}
	if cfg.Hosts[1].Name != "mac-local" {
		t.Fatalf("empty name should default to id, got %q", cfg.Hosts[1].Name)
	}

	fields := Fields(cfg)
	hostsField, ok := fields["hosts"]
	if !ok {
		t.Fatal("missing diagnostic field hosts")
	}
	ids, ok := hostsField.Value.([]string)
	if !ok || len(ids) != 2 || ids[0] != "wsl" || ids[1] != "mac-local" {
		t.Fatalf("unexpected diagnostic hosts field: %#v", hostsField)
	}
	for _, id := range ids {
		if strings.Contains(id, "downstream-secret") || strings.Contains(id, "7682") {
			t.Fatalf("diagnostic hosts leaked secret or url: %q", id)
		}
	}
}

func TestHostsValidationRejectsUnsafeAndInvalidEntries(t *testing.T) {
	cases := []struct {
		name  string
		hosts []HostConfig
		want  string
	}{
		{
			name:  "non-loopback IPv4 rejected (SSRF)",
			hosts: []HostConfig{{ID: "lan", URL: "http://192.168.1.10:7681"}},
			want:  "loopback",
		},
		{
			name:  "remote hostname rejected (SSRF)",
			hosts: []HostConfig{{ID: "cloud", URL: "https://example.com"}},
			want:  "loopback",
		},
		{
			name:  "userinfo rejected",
			hosts: []HostConfig{{ID: "wsl", URL: "http://user:pass@127.0.0.1:7682"}},
			want:  "userinfo",
		},
		{
			name:  "path rejected",
			hosts: []HostConfig{{ID: "wsl", URL: "http://127.0.0.1:7682/prefix"}},
			want:  "path",
		},
		{
			name:  "query rejected",
			hosts: []HostConfig{{ID: "wsl", URL: "http://127.0.0.1:7682?a=1"}},
			want:  "query",
		},
		{
			name:  "reserved local id rejected",
			hosts: []HostConfig{{ID: "Local", URL: "http://127.0.0.1:7682"}},
			want:  "reserved",
		},
		{
			name: "duplicate id rejected case-insensitively",
			hosts: []HostConfig{
				{ID: "wsl", URL: "http://127.0.0.1:7682"},
				{ID: "WSL", URL: "http://127.0.0.1:7683"},
			},
			want: "listed twice",
		},
		{
			name:  "invalid id characters rejected",
			hosts: []HostConfig{{ID: "bad/id", URL: "http://127.0.0.1:7682"}},
			want:  "ASCII letters",
		},
		{
			name:  "invalid platform rejected",
			hosts: []HostConfig{{ID: "wsl", URL: "http://127.0.0.1:7682", Platform: "freebsd"}},
			want:  "platform",
		},
		{
			name:  "invalid distro rejected",
			hosts: []HostConfig{{ID: "wsl", URL: "http://127.0.0.1:7682", Platform: "wsl", Distro: "bad/distro"}},
			want:  "distro",
		},
		{
			name:  "invalid scheme rejected",
			hosts: []HostConfig{{ID: "wsl", URL: "file:///etc/passwd"}},
			want:  "http:// or https://",
		},
		{
			name:  "empty trailing port rejected",
			hosts: []HostConfig{{ID: "wsl", URL: "http://127.0.0.1:"}},
			want:  "empty port",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateHosts(tc.hosts)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
		})
	}
}
