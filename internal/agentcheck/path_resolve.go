package agentcheck

import (
	"runtime"
	"strings"

	"github.com/rainchan/webmux/internal/pathutil"
	"github.com/rainchan/webmux/internal/wsl"
)

func lookPathInEnv(file string, env []string) string {
	resolved, _ := pathutil.LookPath(file, "", env)
	return resolved
}

func envLookup(env []string, key string) string {
	return pathutil.EnvValue(env, key)
}

func isExecutableFile(path string) bool {
	return pathutil.IsExecutableFile(path)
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

func filterEnvPATH(env, excludedRoots []string) []string {
	if len(excludedRoots) == 0 {
		return env
	}
	rawPath := envLookup(env, "PATH")
	if rawPath == "" {
		return env
	}
	filtered := wsl.FilterPathList(rawPath, excludedRoots)
	if filtered == rawPath {
		return env
	}
	return setEnvVar(env, "PATH", filtered)
}
