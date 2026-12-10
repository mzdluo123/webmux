package session

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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

func resolveRelativePath(cwd, file string) (string, error) {
	if filepath.IsAbs(file) {
		return file, nil
	}
	if runtime.GOOS == "windows" {
		// Drive-relative paths like "C:foo.exe" cannot be safely joined with
		// cwd; resolve via filepath.Abs.
		if vol := filepath.VolumeName(file); vol != "" {
			return filepath.Abs(file)
		}
		// Root-relative paths like "\Windows\System32\cmd.exe" anchor to cwd's
		// volume (or the current drive if cwd has no volume).
		if strings.HasPrefix(file, `\`) || strings.HasPrefix(file, "/") {
			if vol := filepath.VolumeName(cwd); vol != "" {
				return vol + filepath.FromSlash(file), nil
			}
			return filepath.Abs(file)
		}
	}
	return filepath.Join(cwd, file), nil
}

// lookPath resolves file against PATH in env, relative directories and
// paths against cwd, like exec.Command run in cwd would but with the
// child's PATH rather than the server's. Empty PATH entries are skipped.
func lookPath(file, cwd string, env []string) (string, error) {
	if hasPathSeparator(file) {
		target, err := resolveRelativePath(cwd, file)
		if err != nil {
			return "", fmt.Errorf("%w: %s", ErrNoExecutable, file)
		}
		if resolved, ok := findExecutable(target, env); ok {
			return resolved, nil
		}
		return "", fmt.Errorf("%w: %s", ErrNoExecutable, file)
	}
	for _, dir := range filepath.SplitList(envValue(env, "PATH")) {
		if dir == "" {
			continue
		}
		if !filepath.IsAbs(dir) {
			var err error
			dir, err = resolveRelativePath(cwd, dir)
			if err != nil {
				continue
			}
		}
		if resolved, ok := findExecutable(filepath.Join(dir, file), env); ok {
			return resolved, nil
		}
	}
	return "", fmt.Errorf("%w: %s", ErrNoExecutable, file)
}

func hasPathSeparator(file string) bool {
	if runtime.GOOS == "windows" {
		return strings.ContainsAny(file, `/\:`)
	}
	return strings.Contains(file, "/")
}

func findExecutable(path string, env []string) (string, bool) {
	if runtime.GOOS != "windows" {
		if executable(path) {
			return path, true
		}
		return "", false
	}
	exts := windowsPathExts(env)
	if ext := filepath.Ext(path); ext != "" {
		for _, allowed := range exts {
			if strings.EqualFold(ext, allowed) && regularFile(path) {
				return path, true
			}
		}
	}
	for _, ext := range exts {
		if candidate := path + ext; regularFile(candidate) {
			return candidate, true
		}
	}
	return "", false
}

func windowsPathExts(env []string) []string {
	raw := envValue(env, "PATHEXT")
	if raw == "" {
		raw = ".COM;.EXE;.BAT;.CMD"
	}
	var out []string
	for _, e := range strings.Split(raw, ";") {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		if !strings.HasPrefix(e, ".") {
			e = "." + e
		}
		out = append(out, e)
	}
	if len(out) == 0 {
		return []string{".COM", ".EXE", ".BAT", ".CMD"}
	}
	return out
}

func regularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func executable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}

// envValue is the last value of name in env, as the child would see it.
func envValue(env []string, name string) string {
	value := ""
	for _, entry := range env {
		k, v, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if k == name || (runtime.GOOS == "windows" && strings.EqualFold(k, name)) {
			value = v
		}
	}
	return value
}
