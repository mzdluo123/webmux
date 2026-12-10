//go:build windows

package agentcheck

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/rainchan/webmux/internal/procpeek"
	"golang.org/x/sys/windows"
)

func terminateProcessTree(pid int) error {
	pids := procpeek.ProcessTree(pid)
	for i := len(pids) - 1; i >= 0; i-- {
		if pids[i] <= 0 || pids[i] == pid {
			continue
		}
		h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pids[i]))
		if err != nil {
			continue
		}
		_ = windows.TerminateProcess(h, 1)
		_ = windows.CloseHandle(h)
	}
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return err
	}
	defer func() { _ = windows.CloseHandle(h) }()
	return windows.TerminateProcess(h, 1)
}

func resolveComspec(env []string) (string, error) {
	for _, candidate := range []string{envLookup(env, "COMSPEC"), os.Getenv("COMSPEC")} {
		if candidate != "" && filepath.IsAbs(candidate) {
			return candidate, nil
		}
	}
	sysDir, err := windows.GetSystemDirectory()
	if err != nil || sysDir == "" {
		return "", errors.New("cannot resolve system cmd.exe")
	}
	return filepath.Join(sysDir, "cmd.exe"), nil
}

func configureCommand(cmd *exec.Cmd) {
	cmd.WaitDelay = 200 * time.Millisecond
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_NO_WINDOW,
	}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		if err := terminateProcessTree(cmd.Process.Pid); err != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
}

func configureVersionCommand(cmd *exec.Cmd, binary string, env []string) error {
	configureCommand(cmd)
	ext := filepath.Ext(binary)
	if !strings.EqualFold(ext, ".bat") && !strings.EqualFold(ext, ".cmd") {
		return nil
	}
	if strings.ContainsAny(binary, "\"%!\r\n\x00") || strings.HasSuffix(binary, `\`) {
		return errors.New("unsafe batch path")
	}
	comspec, err := resolveComspec(env)
	if err != nil {
		return err
	}
	cmd.Path = comspec
	cmd.SysProcAttr.CmdLine = windows.EscapeArg(comspec) + ` /d /v:off /s /c ""` + binary + `" --version"`
	return nil
}
