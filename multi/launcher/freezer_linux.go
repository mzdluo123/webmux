//go:build linux

package launcher

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const freezerMount = "/sys/fs/cgroup/freezer"

func legacyGroup(path string) bool {
	return strings.HasPrefix(path, freezerMount+"/") && filepath.Clean(path) == path
}

func freezerPath(groups string) (string, error) {
	for _, line := range strings.Split(groups, "\n") {
		fields := strings.SplitN(line, ":", 3)
		if len(fields) == 3 && slices.Contains(strings.Split(fields[1], ","), "freezer") && filepath.IsAbs(fields[2]) && filepath.Clean(fields[2]) == fields[2] {
			return filepath.Join(freezerMount, fields[2]), nil
		}
	}
	return "", errDenied
}

func freezerRoot(groups string) (string, error) {
	parent, err := freezerPath(groups)
	if err != nil || protected(parent, true) != nil {
		return "", errDenied
	}
	var st unix.Statfs_t
	if unix.Statfs(parent, &st) != nil || st.Type != unix.CGROUP_SUPER_MAGIC {
		return "", errDenied
	}
	fd, err := unix.PidfdOpen(os.Getpid(), 0)
	if err != nil {
		return "", err
	}
	defer func() { _ = unix.Close(fd) }()
	if err = unix.PidfdSendSignal(fd, 0, nil, 0); err != nil {
		return "", err
	}
	base := filepath.Join(parent, "webmux-workers")
	if err = os.Mkdir(base, 0755); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	if protected(base, true) != nil {
		return "", errDenied
	}
	return base, nil
}

func control(path, file, value string) error {
	f, err := os.OpenFile(filepath.Join(path, file), os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	_, err = f.WriteString(value)
	return errors.Join(err, f.Close())
}

// Only the per-login PAM subprocess moves. The worker inherits membership
// before any unprivileged code can run, including a concurrent fork.
func startWorker(cmd *exec.Cmd, path string, group *os.File) error {
	if !legacyGroup(path) {
		return cmd.Start()
	}
	data, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return err
	}
	parent, err := freezerPath(string(data))
	if err != nil || filepath.Dir(path) != filepath.Join(parent, "webmux-workers") {
		return errDenied
	}
	a, err := group.Stat()
	if err != nil {
		return err
	}
	b, err := os.Stat(path)
	if err != nil || !os.SameFile(a, b) {
		return errDenied
	}
	cmd.SysProcAttr.UseCgroupFD = false
	cmd.SysProcAttr.CgroupFD = 0
	if err = control(path, "cgroup.procs", "0"); err != nil {
		return err
	}
	started := cmd.Start()
	if err = control(parent, "cgroup.procs", "0"); err != nil {
		if started == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
		return err
	}
	return started
}

func killFrozen(path string) (result error) {
	if filepath.Base(filepath.Dir(path)) != "webmux-workers" || protected(path, true) != nil {
		return errDenied
	}
	if err := control(path, "freezer.state", "FROZEN"); err != nil {
		return err
	}
	defer func() {
		if err := control(path, "freezer.state", "THAWED"); err != nil {
			result = errors.Join(result, err)
		}
	}()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(filepath.Join(path, "freezer.state"))
		if err != nil {
			return err
		}
		if strings.TrimSpace(string(data)) == "FROZEN" {
			procs, err := os.ReadFile(filepath.Join(path, "cgroup.procs"))
			if err != nil {
				return err
			}
			if len(strings.Fields(string(procs))) == 0 {
				return nil
			}
			for _, s := range strings.Fields(string(procs)) {
				pid, err := strconv.Atoi(s)
				if err != nil || pid <= 1 || pid == os.Getpid() {
					return errDenied
				}
				if err = signalFrozen(path, pid); err != nil {
					return err
				}
			}
			// Frozen tasks may need to resume before the kernel can reap them.
			if err = control(path, "freezer.state", "THAWED"); err != nil {
				return err
			}
			for time.Now().Before(deadline) {
				remaining, err := os.ReadFile(filepath.Join(path, "cgroup.procs"))
				if err != nil {
					return err
				}
				if len(strings.Fields(string(remaining))) == 0 {
					return nil
				}
				time.Sleep(10 * time.Millisecond)
			}
			return os.ErrDeadlineExceeded
		}
		time.Sleep(10 * time.Millisecond)
	}
	return os.ErrDeadlineExceeded
}

func signalFrozen(path string, pid int) error {
	fd, err := unix.PidfdOpen(pid, 0)
	if errors.Is(err, unix.ESRCH) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(fd) }()
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cgroup")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	actual, err := freezerPath(string(data))
	if err != nil || actual != path {
		return errDenied
	}
	err = unix.PidfdSendSignal(fd, unix.SIGKILL, nil, 0)
	if errors.Is(err, unix.ESRCH) {
		return nil
	}
	return err
}
