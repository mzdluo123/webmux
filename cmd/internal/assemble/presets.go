package assemble

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/rainchan/webmux/internal/agentprofile"
	"github.com/rainchan/webmux/internal/agentprofile/agents"
	"github.com/rainchan/webmux/internal/launch"
)

// DefaultShellCmd returns the login-shell argv for shell. On Unix an empty
// shell falls back to /bin/sh -l -i; on Windows it prefers pwsh.exe, then
// powershell.exe, then %COMSPEC% / cmd.exe.
func DefaultShellCmd(shell string) []string {
	login := strings.TrimSpace(shell)
	if runtime.GOOS == "windows" {
		// Ignore POSIX-style $SHELL inherited from Git Bash/MSYS2/WSL interop.
		if login == "" || strings.HasPrefix(login, "/") {
			return []string{defaultWindowsShell()}
		}
		base := strings.TrimSuffix(strings.ToLower(filepath.Base(login)), ".exe")
		if base == "bash" || base == "zsh" || base == "sh" {
			return []string{login, "-l", "-i"}
		}
		return []string{login}
	}
	if login == "" {
		login = "/bin/sh"
	}
	return []string{login, "-l", "-i"}
}

func defaultWindowsShell() string {
	for _, candidate := range []string{"pwsh.exe", "powershell.exe"} {
		if path, err := exec.LookPath(candidate); err == nil {
			return path
		}
	}
	if comspec := strings.TrimSpace(os.Getenv("COMSPEC")); comspec != "" {
		return comspec
	}
	return "cmd.exe"
}

// LaunchPresets converts built-in CLI descriptions into launch inputs. Only
// launch-enabled assembly calls this; core-only startup needs no agent tools.
// An empty shell keeps the historical /bin/sh login and bash startup wrapper
// on Unix, and direct Windows shell/program invocation on Windows.
func LaunchPresets(shell string) []launch.Input {
	templates := agents.LaunchTemplates()
	out := make([]launch.Input, 0, len(templates)+1)
	out = append(out, launch.Input{Name: "Shell", Icon: "terminal", Cmd: DefaultShellCmd(shell)})
	startup := agentprofile.DefaultShell(shell)
	for _, p := range templates {
		out = append(out, launch.Input{
			Name:   p.Name,
			Icon:   p.Icon,
			Cmd:    agentprofile.StartupArgv(startup, p.Argv[0], p.Argv[1:]...),
			Env:    p.Env,
			Hybrid: p.Hybrid,
		})
	}
	return out
}
