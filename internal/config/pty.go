package config

import "runtime"

const (
	PTYBackendSidecar = "sidecar"
	PTYBackendInproc  = "inproc"
	// MaxScrollbackBytes keeps any full snapshot within the 16 MiB ptyproto
	// frame limit with room for frame headers.
	MaxScrollbackBytes = (16 << 20) - 64
)

// DefaultPTYBackend returns the default PTY hosting backend for the current OS:
// sidecar on Unix, inproc on native Windows.
func DefaultPTYBackend() string {
	if runtime.GOOS == "windows" {
		return PTYBackendInproc
	}
	return PTYBackendSidecar
}

// EffectivePTYBackend returns the backend the running build actually uses.
// Native Windows always runs inproc regardless of TOML configuration.
func (c Config) EffectivePTYBackend() string {
	if runtime.GOOS == "windows" {
		return PTYBackendInproc
	}
	if c.PTYBackend == "" {
		return DefaultPTYBackend()
	}
	return c.PTYBackend
}
