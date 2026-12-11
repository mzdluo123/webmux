package session

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/rainchan/webmux/internal/pathutil"
)

// ErrNoExecutable: a sidecar's or LookPath's executable is not in the
// session's PATH, or not an executable file.
var ErrNoExecutable = errors.New("executable not found")

// LookPath finds name the way a sidecar's argv[0] is found: a name with a
// slash relative to the session's directory, any other in the PATH of the
// session's launch environment (the launch config's PATH, else the
// server's).
func (s *Session) LookPath(name string) (string, error) {
	return lookPath(name, s.info.Cwd, s.childEnv(nil))
}

// Getenv returns variable name of the session's launch environment: the
// launch config's value, else the server's.
func (s *Session) Getenv(name string) string {
	if v, ok := s.options.env[name]; ok {
		return v
	}
	if runtime.GOOS == "windows" {
		for k, v := range s.options.env {
			if strings.EqualFold(k, name) {
				return v
			}
		}
	}
	return os.Getenv(name)
}

// lookPath resolves file against PATH in env, relative directories and
// paths against cwd, like exec.Command run in cwd would but with the
// child's PATH rather than the server's. Empty PATH entries are skipped.
func lookPath(file, cwd string, env []string) (string, error) {
	resolved, ok := pathutil.LookPath(file, cwd, env)
	if !ok {
		return "", fmt.Errorf("%w: %s", ErrNoExecutable, file)
	}
	return resolved, nil
}
