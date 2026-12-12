package wsl

import "testing"

func TestParseOSRelease(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    string
	}{
		{
			name:    "debian",
			content: "PRETTY_NAME=\"Debian GNU/Linux 12 (bookworm)\"\nID=debian\n",
			want:    "debian",
		},
		{
			name:    "ubuntu",
			content: "NAME=\"Ubuntu\"\nID=ubuntu\nID_LIKE=debian\n",
			want:    "ubuntu",
		},
		{
			name:    "opensuse tumbleweed",
			content: "ID=\"opensuse-tumbleweed\"\nID_LIKE=\"opensuse suse\"\n",
			want:    "opensuse",
		},
		{
			name:    "derivative falls back to id_like",
			content: "ID=pop\nID_LIKE=\"ubuntu debian\"\n",
			want:    "ubuntu",
		},
		{
			name:    "arch linux",
			content: "ID=arch\n",
			want:    "arch",
		},
		{
			name:    "unknown custom distro slug",
			content: "ID=void\n",
			want:    "void",
		},
		{
			name:    "empty",
			content: "# comment only\n",
			want:    "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ParseOSRelease(tc.content); got != tc.want {
				t.Fatalf("ParseOSRelease() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestInferDistroFromName(t *testing.T) {
	cases := []struct {
		name string
		want string
	}{
		{"WSL (Debian)", "debian"},
		{"WSL (Ubuntu-24.04)", "ubuntu"},
		{"WSL (FedoraLinux-42)", "fedora"},
		{"WSL (openSUSE-Tumbleweed)", "opensuse"},
		{"WSL (kali-linux)", "kali"},
		{"WSL (Alpine)", "alpine"},
		{"WSL (Arch)", "arch"},
		{"WSL (NixOS)", "nixos"},
		{"WSL (OracleLinux_9_1)", "redhat"},
		{"WSL (search-box)", ""},
		{"WSL", ""},
	}
	for _, tc := range cases {
		if got := InferDistroFromName(tc.name); got != tc.want {
			t.Fatalf("InferDistroFromName(%q) = %q, want %q", tc.name, got, tc.want)
		}
	}
}
