//go:build linux

package launcher

import (
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"syscall"
	"time"

	"github.com/rainchan/webmux/internal/fleetlocal"
	"github.com/rainchan/webmux/internal/fleetpubipc"
)

func reply(b byte) { _, _ = os.Stdout.Write([]byte{b}) }
func sessionChild() int {
	// This internal command is not setuid; it can never turn an ordinary invocation into root.
	if os.Geteuid() != 0 {
		return 1
	}
	var t childRequest
	d := json.NewDecoder(io.LimitReader(os.Stdin, 16384))
	d.DisallowUnknownFields()
	if d.Decode(&t) != nil || t.P.UID == 0 || protected(t.C.Worker, false) != nil {
		return 1
	}
	var fleetFile *os.File
	if t.C.FleetListeners && t.Cgroup != "" {
		// Validate and mark both inherited listeners before calling PAM or NSS.
		// Status/account-only checks intentionally have no listener descriptors.
		ordinary := filepath.Join(fleetlocal.OrdinaryDir, filepath.Base(t.StateDir)+".sock")
		fleet, err := fleetlocal.PairPath(ordinary, t.P.UID)
		if err != nil || protected(fleetlocal.WorkerDir, true) != nil ||
			fleetlocal.CheckDirectory(t.C.GatewayGID) != nil ||
			fleetlocal.CheckSocketPath(fleet, t.C.GatewayGID) != nil ||
			fleetlocal.ProtectListener(3, ordinary) != nil ||
			fleetlocal.ProtectListener(fleetlocal.WorkerFD, fleet) != nil {
			reply('X')
			return 1
		}
		fleetFile = os.NewFile(fleetlocal.WorkerFD, "fleet.worker.listener")
		if fleetFile == nil {
			reply('X')
			return 1
		}
		defer func() { _ = fleetFile.Close() }()
	}
	var publication *os.File
	if t.Publication {
		if fleetFile == nil {
			reply('X')
			return 1
		}
		// Seal FD6 before NSS/PAM can invoke children. Only exec.Cmd's exact
		// ExtraFiles entry forwards it again to the dropped worker.
		var err error
		publication, err = fleetpubipc.AdoptWorker()
		if err != nil {
			reply('X')
			return 1
		}
		defer func() { _ = publication.Close() }()
	}
	check := func() (principal, bool) {
		p, e := lookup(t.Q.Username, t.C.MinUID)
		if e != nil || !samePrincipal(p, t.P) ||
			(fleetFile != nil && (p.GID == t.C.GatewayGID || slices.Contains(p.Groups, t.C.GatewayGID))) ||
			(t.Q.Mode == "oidc" && !oidcIdentity(t.Q.Username, p, t.C.OIDCSuffix)) {
			return principal{}, false
		}
		return p, true
	}
	p, ok := check()
	if !ok {
		reply('D')
		return 1
	}
	h, e := startPAM(p.Username, t.Q.RemoteAddr, t.Q.Mode, t.Q.Password)
	t.Q.Password = nil // Do not retain a live password reference in the session supervisor.
	if e != nil {
		reply('D')
		return 1
	}
	defer h.close()
	if h.username() != p.Username {
		reply('D')
		return 1
	}
	p, ok = check()
	if !ok {
		reply('D')
		return 1
	}
	if t.Cgroup == "" {
		reply('Y')
		return 0
	}
	if protected(t.Cgroup, true) != nil || filepath.Dir(t.StateDir) != stateRoot {
		return 1
	}
	state, e := os.Lstat(t.StateDir)
	if e != nil || !state.IsDir() || state.Mode().Perm() != 0700 {
		return 1
	}
	st, good := state.Sys().(*syscall.Stat_t)
	if !good || st.Uid != p.UID || st.Gid != p.GID {
		return 1
	}
	// Root session subprocess applies supplementary groups before establishing PAM credentials.
	// ExecCmd applies the same authoritative group set and then GID/UID to the worker atomically.
	gs := make([]int, len(p.Groups))
	for i, n := range p.Groups {
		gs[i] = int(n)
	}
	if syscall.Setgroups(gs) != nil || h.open() != nil {
		reply('S')
		return 1
	}
	if h.username() != p.Username {
		reply('D')
		return 1
	}
	p, ok = check()
	if !ok {
		reply('D')
		return 1
	}
	socket := os.NewFile(3, "worker.listener")
	grp := os.NewFile(4, "worker.cgroup")
	if socket == nil || grp == nil {
		return 1
	}
	defer func() { _ = socket.Close() }()
	defer func() { _ = grp.Close() }()
	stat, e := grp.Stat()
	if e != nil || !stat.IsDir() {
		return 1
	}
	kind, e := syscall.GetsockoptInt(3, syscall.SOL_SOCKET, syscall.SO_TYPE)
	if e != nil || kind != syscall.SOCK_STREAM {
		return 1
	}
	addr, e := syscall.Getsockname(3)
	if e != nil {
		return 1
	}
	if _, unix := addr.(*syscall.SockaddrUnix); !unix {
		return 1
	}
	readyReader, readyWriter, e := os.Pipe()
	if e != nil {
		reply('X')
		return 1
	}
	defer func() { _ = readyReader.Close() }()
	defer func() { _ = readyWriter.Close() }()
	cmd := exec.Command(t.C.Worker, "multi-worker", "--listen-fd", "3", "--ready-fd", "4",
		"--gateway-uid", strconv.FormatUint(uint64(t.C.GatewayUID), 10),
		"--origin", t.C.Origin, "--state-dir", t.StateDir)
	cmd.Dir = "/"
	cmd.Env = []string{"PATH=/usr/local/bin:/usr/bin:/bin", "LANG=C.UTF-8", "HOME=" + p.Home,
		"USER=" + p.Username, "LOGNAME=" + p.Username}
	cmd.ExtraFiles = []*os.File{socket, readyWriter}
	if fleetFile != nil {
		cmd.Args = append(cmd.Args, "--fleet-listen-fd", strconv.Itoa(fleetlocal.WorkerFD),
			"--fleet-gateway-gid", strconv.FormatUint(uint64(t.C.GatewayGID), 10))
		cmd.ExtraFiles = append(cmd.ExtraFiles, fleetFile)
	}
	if publication != nil {
		cmd.Args = append(cmd.Args, "--fleet-publication-fd", strconv.Itoa(fleetpubipc.ChildFD))
		cmd.ExtraFiles = append(cmd.ExtraFiles, publication)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: p.UID, Gid: p.GID, Groups: p.Groups},
		UseCgroupFD: true, CgroupFD: int(grp.Fd()), Setsid: true}
	// PAM/NSS native modules may have opened descriptors outside Go. Any non-stdio
	// descriptor becomes close-on-exec; os/exec keeps the listener and ready writer.
	if !markExternalFDs() || cmd.Start() != nil {
		reply('X')
		return 1
	}
	_ = socket.Close()
	_ = grp.Close()
	_ = readyWriter.Close()
	if fleetFile != nil {
		_ = fleetFile.Close()
	}
	if publication != nil {
		_ = publication.Close()
	}
	status := workerReadiness(readyReader, 8*time.Second)
	if status != 'Y' {
		// The broker also revokes this generation if it was not adopted.
		if killGroup(t.Cgroup) != nil {
			_ = cmd.Process.Kill()
		}
		reply(status)
		_ = cmd.Wait()
		return 1
	}
	reply('Y')
	_ = os.Stdout.Close()
	if cmd.Wait() != nil {
		return 1
	}
	return 0
}

// workerReadiness accepts only the fixed categories of this private startup
// protocol; the worker cannot authenticate users or return diagnostics here.
func workerReadiness(r *os.File, wait time.Duration) byte {
	if wait <= 0 || r.SetReadDeadline(time.Now().Add(wait)) != nil {
		return 'X'
	}
	var result [1]byte
	if _, err := io.ReadFull(r, result[:]); err != nil {
		if os.IsTimeout(err) {
			return 'T'
		}
		return 'X'
	}
	switch result[0] {
	case 'Y', 'H', 'R':
		return result[0]
	default:
		return 'X'
	}
}
