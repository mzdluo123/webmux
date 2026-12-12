package wsl

import (
	"os"
	"regexp"
	"runtime"
	"strings"
)

var distroSlugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// Distro returns the normalized Linux/WSL distribution identifier for the
// current host (such as "debian", "ubuntu", "arch", "fedora", "alpine",
// "opensuse", "kali", "nixos", or "redhat"), or "" on non-Linux hosts or when
// it cannot be determined.
func Distro() string {
	if runtime.GOOS != "linux" {
		return ""
	}
	for _, path := range []string{"/etc/os-release", "/usr/lib/os-release"} {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if distro := ParseOSRelease(string(data)); distro != "" {
			return distro
		}
	}
	return InferDistroFromName(os.Getenv("WSL_DISTRO_NAME"))
}

// ParseOSRelease extracts a normalized distribution identifier from the contents
// of an /etc/os-release file, preferring ID and falling back to ID_LIKE for
// known derivative families.
func ParseOSRelease(content string) string {
	var rawID, rawLike string
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		v = strings.Trim(v, `"'`)
		switch strings.TrimSpace(k) {
		case "ID":
			rawID = v
		case "ID_LIKE":
			rawLike = v
		}
	}
	if canonical := canonicalDistro(rawID); canonical != "" {
		return canonical
	}
	for _, token := range strings.Fields(rawLike) {
		if canonical := canonicalDistro(token); canonical != "" {
			return canonical
		}
	}
	return NormalizeDistro(rawID)
}

// InferDistroFromName derives a canonical distribution identifier from a WSL
// distro or host display name such as "WSL (Debian)", "Ubuntu-24.04",
// "FedoraLinux-42", "openSUSE-Tumbleweed", or "kali-linux".
func InferDistroFromName(name string) string {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return ""
	}
	lower := strings.ToLower(trimmed)
	if start := strings.IndexByte(lower, '('); start >= 0 {
		if end := strings.IndexByte(lower[start+1:], ')'); end > 0 {
			if found := matchDistroSubstring(lower[start+1 : start+1+end]); found != "" {
				return found
			}
		}
	}
	return matchDistroSubstring(lower)
}

// NormalizeDistro trims and validates an explicit distribution slug.
func NormalizeDistro(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	if canonical := canonicalDistro(s); canonical != "" {
		return canonical
	}
	if distroSlugPattern.MatchString(s) {
		return s
	}
	return ""
}

func canonicalDistro(token string) string {
	s := strings.ToLower(strings.TrimSpace(token))
	switch {
	case s == "debian":
		return "debian"
	case s == "ubuntu":
		return "ubuntu"
	case s == "arch" || s == "archlinux":
		return "arch"
	case s == "fedora":
		return "fedora"
	case s == "alpine":
		return "alpine"
	case s == "kali":
		return "kali"
	case s == "nixos":
		return "nixos"
	case s == "opensuse" || s == "suse" || s == "sles" || s == "sled" || strings.HasPrefix(s, "opensuse-"):
		return "opensuse"
	case s == "rhel" || s == "redhat" || s == "centos" || s == "rocky" || s == "almalinux" || s == "ol" || s == "oracle":
		return "redhat"
	default:
		return ""
	}
}

func matchDistroSubstring(lower string) string {
	patterns := []struct {
		needle string
		distro string
	}{
		{"ubuntu", "ubuntu"},
		{"debian", "debian"},
		{"kali", "kali"},
		{"opensuse", "opensuse"},
		{"suse", "opensuse"},
		{"sles", "opensuse"},
		{"fedoralinux", "fedora"},
		{"fedora", "fedora"},
		{"alpine", "alpine"},
		{"nixos", "nixos"},
		{"archlinux", "arch"},
		{"arch", "arch"},
		{"redhat", "redhat"},
		{"red hat", "redhat"},
		{"rhel", "redhat"},
		{"centos", "redhat"},
		{"rocky", "redhat"},
		{"alma", "redhat"},
		{"oraclelinux", "redhat"},
		{"oracle", "redhat"},
	}
	for _, p := range patterns {
		if containsWordLike(lower, p.needle) {
			return p.distro
		}
	}
	return ""
}

func containsWordLike(s, needle string) bool {
	if strings.Contains(needle, " ") {
		return strings.Contains(s, needle)
	}
	idx := 0
	for {
		pos := strings.Index(s[idx:], needle)
		if pos < 0 {
			return false
		}
		start := idx + pos
		end := start + len(needle)
		leftOK := start == 0 || !isASCIIAlpha(s[start-1])
		rightOK := end == len(s) || !isASCIIAlpha(s[end])
		if leftOK && rightOK {
			return true
		}
		idx = start + 1
	}
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}
