//go:build windows

package session

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/rainchan/webmux/internal/pathutil"
	"golang.org/x/sys/windows"
)

func resolveWindowsComspec(env []string) (string, error) {
	for _, candidate := range []string{pathutil.EnvValue(env, "COMSPEC"), os.Getenv("COMSPEC")} {
		if candidate != "" && filepath.IsAbs(candidate) {
			return candidate, nil
		}
	}
	sysDir, err := windows.GetSystemDirectory()
	if err != nil || sysDir == "" {
		return "", fmt.Errorf("%w: cannot resolve system cmd.exe", ErrInvalid)
	}
	return filepath.Join(sysDir, "cmd.exe"), nil
}

func prepareSidecarCommand(path string, argv, env []string, protocolOnFD3 bool) (*exec.Cmd, error) {
	if protocolOnFD3 {
		return nil, fmt.Errorf("%w: fd3 protocol sidecar is unsupported on Windows", ErrInvalid)
	}
	attr := sidecarAttr()
	ext := filepath.Ext(path)
	if strings.EqualFold(ext, ".bat") || strings.EqualFold(ext, ".cmd") {
		comspec, err := resolveWindowsComspec(env)
		if err != nil {
			return nil, err
		}
		cmdLine, err := buildBatchCommandLine(comspec, path, argv[1:])
		if err != nil {
			return nil, err
		}
		cmd := exec.Command(comspec)
		attr.CmdLine = cmdLine
		cmd.SysProcAttr = attr
		return cmd, nil
	}
	cmd := exec.Command(path, argv[1:]...)
	cmd.Args[0] = argv[0]
	cmd.SysProcAttr = attr
	return cmd, nil
}
