package agentcheck

import (
	"runtime"
	"strings"

	"github.com/rainchan/webmux/internal/pathutil"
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
