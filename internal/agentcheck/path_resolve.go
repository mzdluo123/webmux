package agentcheck

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func lookPathInEnv(file string, env []string) string {
	if strings.ContainsRune(file, filepath.Separator) || (runtime.GOOS == "windows" && strings.ContainsAny(file, `/\:`)) {
		if filepath.IsAbs(file) {
			if resolved, ok := findExecutableFile(file, env); ok {
				return resolved
			}
		}
		return ""
	}
	pathVal := envLookup(env, "PATH")
	for _, dir := range filepath.SplitList(pathVal) {
		if dir == "" || !filepath.IsAbs(dir) {
			continue
		}
		candidate := filepath.Join(dir, file)
		if resolved, ok := findExecutableFile(candidate, env); ok {
			return resolved
		}
	}
	return ""
}

func findExecutableFile(path string, env []string) (string, bool) {
	if runtime.GOOS != "windows" {
		if isExecutableFile(path) {
			return path, true
		}
		return "", false
	}
	exts := windowsPathExts(env)
	if ext := filepath.Ext(path); ext != "" {
		for _, allowed := range exts {
			if strings.EqualFold(ext, allowed) && isExecutableFile(path) {
				return path, true
			}
		}
	}
	for _, ext := range exts {
		if candidate := path + ext; isExecutableFile(candidate) {
			return candidate, true
		}
	}
	return "", false
}

func windowsPathExts(env []string) []string {
	raw := envLookup(env, "PATHEXT")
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

func envLookup(env []string, key string) string {
	val := ""
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok && (k == key || (runtime.GOOS == "windows" && strings.EqualFold(k, key))) {
			val = v
		}
	}
	return val
}

func setEnvVar(env []string, key, value string) []string {
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, kv := range env {
		if k, _, ok := strings.Cut(kv, "="); ok && (k == key || (runtime.GOOS == "windows" && strings.EqualFold(k, key))) {
			if !replaced {
				out = append(out, key+"="+value)
				replaced = true
			}
			continue
		}
		out = append(out, kv)
	}
	if !replaced {
		out = append(out, key+"="+value)
	}
	return out
}

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode().Perm()&0o111 != 0
}
