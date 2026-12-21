package pathutil

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// HasPathSeparator reports whether file contains an OS path separator
// (or drive letter separator on Windows).
func HasPathSeparator(file string) bool {
	if runtime.GOOS == "windows" {
		return strings.ContainsAny(file, `/\:`)
	}
	return strings.Contains(file, "/")
}

// ResolveRelativePath resolves file relative to cwd, preserving Windows
// drive-relative and root-relative semantics.
func ResolveRelativePath(cwd, file string) (string, error) {
	if filepath.IsAbs(file) {
		return file, nil
	}
	if runtime.GOOS == "windows" {
		if vol := filepath.VolumeName(file); vol != "" {
			return filepath.Abs(file)
		}
		if strings.HasPrefix(file, `\`) || strings.HasPrefix(file, "/") {
			if vol := filepath.VolumeName(cwd); vol != "" {
				return vol + filepath.FromSlash(file), nil
			}
			return filepath.Abs(file)
		}
	}
	return filepath.Join(cwd, file), nil
}

// LookPath resolves file against PATH in env. When cwd is non-empty, relative
// paths and relative PATH entries are resolved against cwd; when cwd is empty,
// only absolute paths and absolute PATH entries are searched.
func LookPath(file, cwd string, env []string) (string, bool) {
	if HasPathSeparator(file) {
		if cwd == "" {
			if !filepath.IsAbs(file) {
				return "", false
			}
			return FindExecutable(file, env)
		}
		target, err := ResolveRelativePath(cwd, file)
		if err != nil {
			return "", false
		}
		return FindExecutable(target, env)
	}
	for _, dir := range filepath.SplitList(EnvValue(env, "PATH")) {
		if dir == "" {
			continue
		}
		if !filepath.IsAbs(dir) {
			if cwd == "" {
				continue
			}
			var err error
			dir, err = ResolveRelativePath(cwd, dir)
			if err != nil {
				continue
			}
		}
		if resolved, ok := FindExecutable(filepath.Join(dir, file), env); ok {
			return resolved, true
		}
	}
	return "", false
}

// FindExecutable resolves path to an executable file, applying PATHEXT on Windows.
func FindExecutable(path string, env []string) (string, bool) {
	if runtime.GOOS != "windows" {
		if IsExecutableFile(path) {
			return path, true
		}
		return "", false
	}
	exts := WindowsPathExts(env)
	if ext := filepath.Ext(path); ext != "" {
		for _, allowed := range exts {
			if strings.EqualFold(ext, allowed) && IsExecutableFile(path) {
				return path, true
			}
		}
	}
	for _, ext := range exts {
		if candidate := path + ext; IsExecutableFile(candidate) {
			return candidate, true
		}
	}
	return "", false
}

// WindowsPathExts parses PATHEXT from env, defaulting to .COM;.EXE;.BAT;.CMD.
func WindowsPathExts(env []string) []string {
	raw := EnvValue(env, "PATHEXT")
	if raw == "" {
		raw = ".COM;.EXE;.BAT;.CMD"
	}
	var out []string
	for e := range strings.SplitSeq(raw, ";") {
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

// IsExecutableFile reports whether path is an existing regular file with
// executable permission (on Unix) or any regular file (on Windows).
func IsExecutableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode().Perm()&0o111 != 0
}

// IsExecutableBinary checks an exact program path. Windows programs use
// the .exe suffix since regular files have no Unix execute bits.
func IsExecutableBinary(path string) bool {
	if runtime.GOOS == "windows" && !strings.EqualFold(filepath.Ext(path), ".exe") {
		return false
	}
	return IsExecutableFile(path)
}

// EnvValue returns the last value of name in env (case-insensitive on Windows).
func EnvValue(env []string, name string) string {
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
