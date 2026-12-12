package config

import (
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// HostConfig declares an additional local WebMux instance aggregated under
// /hosts/<id>/*. Targets are restricted to loopback HTTP(S) endpoints to stay
// within the single-machine trust boundary and prevent SSRF.
type HostConfig struct {
	ID       string `toml:"id"`
	Name     string `toml:"name"`
	URL      string `toml:"url"`
	Token    string `toml:"token"`
	Platform string `toml:"platform"`
	Distro   string `toml:"distro,omitempty"`
}

const (
	// LocalHostID identifies the primary instance hosting the aggregator.
	LocalHostID  = "local"
	maxHostName  = 64
	maxHostCount = 32
)

var (
	hostIDPattern     = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	hostDistroPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)
)

func validateHosts(hosts []HostConfig) error {
	if len(hosts) > maxHostCount {
		return fmt.Errorf("hosts: at most %d hosts are supported", maxHostCount)
	}
	seen := make(map[string]bool, len(hosts))
	for i := range hosts {
		h := &hosts[i]
		h.ID = strings.TrimSpace(h.ID)
		if !hostIDPattern.MatchString(h.ID) {
			return fmt.Errorf("hosts[%d].id %q must be 1-64 ASCII letters, digits, '_' or '-'", i, h.ID)
		}
		if strings.EqualFold(h.ID, LocalHostID) {
			return fmt.Errorf("hosts[%d].id %q is reserved for the local host", i, h.ID)
		}
		lowerID := strings.ToLower(h.ID)
		if seen[lowerID] {
			return fmt.Errorf("hosts[%d].id %q is listed twice", i, h.ID)
		}
		seen[lowerID] = true

		h.Name = strings.TrimSpace(h.Name)
		if h.Name == "" {
			h.Name = h.ID
		}
		if utf8.RuneCountInString(h.Name) > maxHostName {
			return fmt.Errorf("hosts[%d].name must be at most %d characters", i, maxHostName)
		}

		normalizedURL, err := validateLoopbackHostURL(h.URL)
		if err != nil {
			return fmt.Errorf("hosts[%d].url: %w", i, err)
		}
		h.URL = normalizedURL

		h.Platform = strings.ToLower(strings.TrimSpace(h.Platform))
		switch h.Platform {
		case "", "linux", "darwin", "windows", "wsl":
		default:
			return fmt.Errorf("hosts[%d].platform %q must be linux, darwin, windows or wsl", i, h.Platform)
		}

		h.Distro = strings.ToLower(strings.TrimSpace(h.Distro))
		if h.Distro != "" && !hostDistroPattern.MatchString(h.Distro) {
			return fmt.Errorf("hosts[%d].distro %q must be 1-32 lowercase ASCII letters, digits, '_' or '-'", i, h.Distro)
		}
	}
	return nil
}

func validateLoopbackHostURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("url is required")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid url: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("%q must use http:// or https://", raw)
	}
	if u.User != nil {
		return "", fmt.Errorf("%q must not contain userinfo; use hosts[].token instead", raw)
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("%q must not contain query or fragment", raw)
	}
	if u.Path != "" && u.Path != "/" {
		return "", fmt.Errorf("%q must not contain a path", raw)
	}
	host := u.Hostname()
	if host == "" {
		return "", fmt.Errorf("%q must specify a loopback host", raw)
	}
	if !isLoopbackHost(host) {
		return "", fmt.Errorf("%q must target a loopback address (127.0.0.1, ::1 or localhost)", raw)
	}
	if strings.HasSuffix(u.Host, ":") {
		return "", fmt.Errorf("%q has an empty port", raw)
	}
	if p := u.Port(); p != "" {
		portNum, convErr := strconv.Atoi(p)
		if convErr != nil || portNum < 1 || portNum > 65535 {
			return "", fmt.Errorf("%q has an invalid port", raw)
		}
	}
	return u.Scheme + "://" + u.Host, nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func diagnosticHosts(hosts []HostConfig) []string {
	ids := make([]string, 0, len(hosts))
	for _, h := range hosts {
		ids = append(ids, h.ID)
	}
	return ids
}
