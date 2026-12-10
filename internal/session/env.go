package session

import (
	"errors"
	"fmt"
	"maps"
	"runtime"
	"slices"
	"strings"

	"github.com/rainchan/webmux/internal/contract"
)

// sessionEnv advertises the development WebMux terminal identity. Production
// callers should use sessionEnvWithVersion so TERM_PROGRAM_VERSION matches the
// running server; keeping this wrapper makes the environment helper useful to
// package tests and embedders that do not carry build metadata.
func sessionEnv(base []string, id string, agentProtocol bool, explicit map[string]string) []string {
	return sessionEnvWithVersion(base, id, agentProtocol, explicit, "dev", nil)
}

func hasExplicitEnv(explicit map[string]string, name string) bool {
	if _, ok := explicit[name]; ok {
		return true
	}
	if runtime.GOOS == "windows" {
		for k := range explicit {
			if strings.EqualFold(k, name) {
				return true
			}
		}
	}
	return false
}

// sessionEnvWithVersion constructs the child process environment. WebMux is a
// virtual terminal: host identities (including Kitty) are removed before the
// child starts, then the WebMux identity and xterm-compatible defaults are
// advertised. Explicit launch variables always win, including TERM and
// TERM_PROGRAM, so an application-specific preset can opt into a deliberate
// compatibility mode without being rewritten here.
func sessionEnvWithVersion(base []string, id string, agentProtocol bool, explicit map[string]string, version string, serverEnv []string) []string {
	env := make([]string, 0, len(base)+5+len(serverEnv)+len(explicit))
	for _, entry := range base {
		name, _, _ := strings.Cut(entry, "=")
		if contract.ServerOwnedEnv(name) {
			continue
		}
		if hasExplicitEnv(explicit, name) {
			continue
		}
		env = append(env, entry)
	}
	for _, entry := range []string{
		"TERM=xterm-256color",
		"COLORTERM=truecolor",
		"TERM_PROGRAM=webmux",
		"TERM_PROGRAM_VERSION=" + version,
		contract.SessionIDEnv + "=" + id,
	} {
		name, _, _ := strings.Cut(entry, "=")
		if !hasExplicitEnv(explicit, name) {
			env = append(env, entry)
		}
	}
	// WEBMUX_SOCKET and WEBMUX_BIN are reserved: a request cannot carry them.
	env = append(env, serverEnv...)
	if agentProtocol && !hasExplicitEnv(explicit, "WARP_CLI_AGENT_PROTOCOL_VERSION") {
		env = append(env, "WARP_CLI_AGENT_PROTOCOL_VERSION=1")
	}
	if runtime.GOOS == "windows" {
		seen := make(map[string]int, len(explicit))
		for _, name := range slices.Sorted(maps.Keys(explicit)) {
			upper := strings.ToUpper(name)
			entry := name + "=" + explicit[name]
			if idx, ok := seen[upper]; ok {
				env[idx] = entry
				continue
			}
			seen[upper] = len(env)
			env = append(env, entry)
		}
	} else {
		for _, name := range slices.Sorted(maps.Keys(explicit)) {
			env = append(env, name+"="+explicit[name])
		}
	}
	return env
}

// ValidateEnv accepts portable variable names and NUL-free values. The
// session marker cannot be overridden: process cleanup depends on it.
func ValidateEnv(env map[string]string) error {
	for name, value := range env {
		if !contract.ValidEnvName(name) {
			return fmt.Errorf("invalid environment variable name %q", name)
		}
		if contract.ReservedEnv(name) {
			return errors.New(name + " is reserved")
		}
		if strings.ContainsRune(value, 0) {
			return fmt.Errorf("environment variable %s contains a NUL byte", name)
		}
	}
	return nil
}
