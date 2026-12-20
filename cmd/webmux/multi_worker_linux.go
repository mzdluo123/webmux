//go:build linux

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/fleetlocal"
	"github.com/rainchan/webmux/internal/fleetpubipc"
)

const (
	multiWorkerTerminalLimit   = 16
	multiWorkerScrollbackBytes = 2 * 1024 * 1024
)

var errWorkerHome = errors.New("NSS home directory is unavailable")

func multiWorkerDispatch(args []string, stderr io.Writer) (int, bool) {
	if len(args) == 0 || args[0] != "multi-worker" {
		return 0, false
	}
	if err := runMultiWorker(args[1:], stderr); err != nil {
		_, _ = fmt.Fprintln(stderr, "webmux multi-worker:", err)
		return 1, true
	}
	return contract.ExitOK, true
}

func runMultiWorker(args []string, stderr io.Writer) error {
	if os.Getuid() == 0 || os.Geteuid() == 0 || os.Getuid() != os.Geteuid() ||
		os.Getgid() == 0 || os.Getgid() != os.Getegid() {
		return errors.New("worker requires a fully dropped non-root identity")
	}
	flags := flag.NewFlagSet("webmux multi-worker", flag.ContinueOnError)
	flags.SetOutput(stderr)
	fd := flags.Int("listen-fd", -1, "inherited Unix stream listener descriptor (3)")
	readyFD := flags.Int("ready-fd", -1, "inherited private readiness pipe descriptor (4)")
	publicationFD := flags.String("fleet-publication-fd", "", "private inherited broker publication capability (6)")
	fleetFD := flags.Int("fleet-listen-fd", -1, "optional separately inherited node worker socket (5)")
	fleetGID := flags.String("fleet-gateway-gid", "", "group of the opted-in root-bound node worker socket")
	uid := flags.String("gateway-uid", "", "non-root gateway uid")
	origin := flags.String("origin", "", "exact browser HTTPS origin")
	stateDir := flags.String("state-dir", "", "absolute user-owned worker state directory")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if err := checkWorkerFDNumbers(*fd, *readyFD); err != nil {
		return err
	}
	ready, err := openWorkerReady(*readyFD)
	if err != nil {
		return err
	}
	defer func() { _ = ready.report('R') }()
	parsedUID, err := strconv.ParseUint(*uid, 10, 32)
	if err != nil || parsedUID == 0 || parsedUID == uint64(os.Geteuid()) ||
		strconv.FormatUint(parsedUID, 10) != *uid || flags.NArg() != 0 {
		return errors.New("missing or invalid inherited listener/gateway identity")
	}
	publicURL, err := url.Parse(*origin)
	if err != nil || publicURL.Scheme != "https" || publicURL.Hostname() == "" ||
		publicURL.User != nil || publicURL.Path != "" || publicURL.RawPath != "" ||
		strings.ContainsAny(*origin, "?#") || publicURL.String() != *origin {
		return errors.New("an exact HTTPS origin is required")
	}
	if err := checkWorkerStateDir(*stateDir, uint32(os.Geteuid())); err != nil {
		return err
	}
	listener, err := workerFileListener(*fd, uint32(parsedUID))
	if err != nil {
		return err
	}
	defer func() { _ = listener.Close() }()

	var private *net.UnixListener
	hasFleetFD, hasFleetGID, hasPublicationFD := false, false, false
	flags.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "fleet-publication-fd":
			hasPublicationFD = true
		case "fleet-listen-fd":
			hasFleetFD = true
		case "fleet-gateway-gid":
			hasFleetGID = true
		}
	})
	if hasFleetFD || hasFleetGID {
		gid, e := strconv.ParseUint(*fleetGID, 10, 32)
		if !hasFleetFD || !hasFleetGID || *fleetFD != fleetlocal.WorkerFD || e != nil ||
			gid == 0 || gid == uint64(^uint32(0)) || strconv.FormatUint(gid, 10) != *fleetGID {
			return errors.New("invalid private worker listener configuration")
		}
		groups, e := os.Getgroups()
		if e != nil || int(gid) == os.Getegid() || slices.Contains(groups, int(gid)) {
			return errors.New("worker belongs to the private gateway group")
		}
		fleet, e := fleetlocal.PairPath(listener.Addr().String(), uint32(os.Geteuid()))
		if e != nil || fleetlocal.ProtectListener(*fleetFD, fleet) != nil ||
			fleetlocal.CheckDirectory(uint32(gid)) != nil || fleetlocal.CheckSocketPath(fleet, uint32(gid)) != nil {
			return errors.New("invalid inherited node worker listener")
		}
		wrapped, e := workerFileListener(*fleetFD, uint32(parsedUID))
		if e != nil {
			return e
		}
		private = wrapped.UnixListener
		defer func() { _ = private.Close() }()
	}

	var publication *fleetpubipc.Emitter
	var publicationFile *os.File
	if hasPublicationFD {
		if private == nil || *publicationFD != strconv.Itoa(fleetpubipc.ChildFD) {
			return errors.New("invalid inherited publication capability")
		}
		// Seal before configureWorkerShell executes getent; never expose this
		// descriptor to PTYs regardless of whether node selection is used.
		publicationFile, err = fleetpubipc.AdoptWorker()
		if err != nil {
			return err
		}
		defer func() {
			if publicationFile != nil {
				_ = publicationFile.Close()
			}
		}()
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if publicationFile != nil {
		name := filepath.Base(private.Addr().String())
		prefix := strconv.FormatUint(uint64(os.Geteuid()), 10) + "-"
		generation, first := strings.CutPrefix(name, prefix)
		generation, last := strings.CutSuffix(generation, ".sock")
		if !first || !last {
			return errors.New("invalid publication generation")
		}
		adopted := publicationFile
		publicationFile = nil // NewWorkerEmitter consumes it even on failure.
		publication, err = fleetpubipc.NewWorkerEmitter(ctx, adopted, generation)
		if err != nil {
			return err
		}
		defer publication.Close()
	}
	if err := configureWorkerShell(ctx); err != nil {
		if errors.Is(err, errWorkerHome) {
			_ = ready.report('H')
		}
		return err
	}
	return serveMultiWorker(ctx, &workerReadyListener{Listener: listener, ready: ready}, publicURL, *stateDir, private, uint32(parsedUID), publication)
}

// configureWorkerShell asks libc NSS through its system CLI after dropping
// privileges. Never trust a caller SHELL or silently turn nologin into bash.
func configureWorkerShell(parent context.Context) error {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	uid := uint32(os.Geteuid())
	cmd := exec.CommandContext(ctx, "/usr/bin/getent", "passwd", strconv.FormatUint(uint64(uid), 10))
	// A fixed binary and environment: don't pass in frontend settings, agent
	// session environment or credentials.
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C"}
	output, err := cmd.StdoutPipe()
	if err != nil {
		return errors.New("cannot start NSS account lookup")
	}
	if err := cmd.Start(); err != nil {
		return errors.New("cannot execute system getent")
	}
	data, readErr := io.ReadAll(io.LimitReader(output, 8193))
	if len(data) > 8192 || readErr != nil {
		_ = cmd.Process.Kill()
	}
	if cmd.Wait() != nil || readErr != nil || len(data) > 8192 {
		return errors.New("cannot resolve worker identity through NSS")
	}
	home := os.Getenv("HOME")
	shell, err := parseWorkerPasswd(string(data), os.Getenv("USER"), home, uid, uint32(os.Getegid()))
	if err != nil {
		return err
	}
	if err := checkWorkerHome(home); err != nil {
		return err
	}
	if stat, err := os.Stat(shell); err != nil || !stat.Mode().IsRegular() || stat.Mode().Perm()&0111 == 0 {
		return errors.New("configured login shell is unavailable")
	}
	return os.Setenv("SHELL", shell)
}

func parseWorkerPasswd(output, name, home string, uid, gid uint32) (string, error) {
	line, ok := strings.CutSuffix(output, "\n")
	if !ok || strings.ContainsAny(line, "\r\n\x00") || name == "" || home == "" {
		return "", errors.New("invalid NSS passwd record")
	}
	p := strings.Split(line, ":")
	if len(p) != 7 || p[0] != name || p[2] != strconv.FormatUint(uint64(uid), 10) ||
		p[3] != strconv.FormatUint(uint64(gid), 10) || p[5] != home {
		return "", errors.New("NSS identity does not match running worker")
	}
	shell := p[6]
	base := filepath.Base(shell)
	if !filepath.IsAbs(shell) || filepath.Clean(shell) != shell || base == "nologin" || base == "false" {
		return "", errors.New("account does not have a supported login shell")
	}
	return shell, nil
}

// PAM may create the NSS home during the login session, before this
// process is started. Validate after privilege drop / NSS identity binding.
// No temporary or root home is synthesized on failure.
func checkWorkerFDNumbers(listener, ready int) error {
	if listener != 3 || ready != 4 {
		return errors.New("missing or invalid private listener/readiness descriptors")
	}
	return nil
}

type workerReadySignal struct {
	fd   int
	once sync.Once
	err  error
}

func openWorkerReady(fd int) (*workerReadySignal, error) {
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil || st.Mode&syscall.S_IFMT != syscall.S_IFIFO {
		return nil, errors.New("readiness descriptor is not a pipe")
	}
	// The supervisor inherited the write end only. Do not pass it to NSS,
	// shells, or any children, even when initialization fails.
	mode, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_GETFL, 0)
	if errno != 0 || mode&syscall.O_ACCMODE != syscall.O_WRONLY {
		return nil, errors.New("readiness descriptor is not write-only")
	}
	if _, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_SETFD, syscall.FD_CLOEXEC); errno != 0 {
		return nil, errors.New("cannot protect readiness descriptor from inheritance")
	}
	if err := syscall.SetNonblock(fd, true); err != nil {
		return nil, errors.New("cannot bound readiness notification")
	}
	return &workerReadySignal{fd: fd}, nil
}

func (ready *workerReadySignal) report(code byte) error {
	ready.once.Do(func() {
		n, err := syscall.Write(ready.fd, []byte{code})
		if err == nil && n != 1 {
			err = io.ErrShortWrite
		}
		ready.err = errors.Join(err, syscall.Close(ready.fd))
	})
	return ready.err
}

type workerReadyListener struct {
	net.Listener
	ready *workerReadySignal
}

func (ln *workerReadyListener) Accept() (net.Conn, error) {
	// net/http has installed its handler and entered the accept loop.
	// Close the supervisor pipe before accepting even the first request.
	if err := ln.ready.report('Y'); err != nil {
		return nil, fmt.Errorf("report worker readiness: %w", err)
	}
	return ln.Listener.Accept()
}

func checkWorkerHome(home string) error {
	if !filepath.IsAbs(home) || filepath.Clean(home) != home || home == "/" ||
		home == "/root" || strings.HasPrefix(home, "/root/") {
		return errWorkerHome
	}
	st, err := os.Stat(home)
	// Linux access(2) uses real UID/GID and the supplementary group list.
	// runMultiWorker requires the real and effective IDs to match.
	const readAndSearch = 4 | 1
	if err != nil || !st.IsDir() || syscall.Access(home, readAndSearch) != nil {
		return errWorkerHome
	}
	return nil
}

func checkWorkerStateDir(dir string, uid uint32) error {
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir || dir == "/" {
		return errors.New("invalid worker state directory")
	}
	stat, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("worker state directory: %w", err)
	}
	owner, ok := stat.Sys().(*syscall.Stat_t)
	if !ok || owner.Uid != uid || !stat.IsDir() || stat.Mode().Perm() != 0700 {
		return errors.New("worker state directory must belong to worker and be mode 0700")
	}
	return nil
}

type workerPeerListener struct {
	*net.UnixListener
	gatewayUID uint32
}

func workerFileListener(fd int, gatewayUID uint32) (*workerPeerListener, error) {
	domain, err := syscall.GetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_DOMAIN)
	if err != nil || domain != syscall.AF_UNIX {
		return nil, errors.New("inherited descriptor is not a Unix socket")
	}
	sockType, err := syscall.GetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_TYPE)
	if err != nil || sockType != syscall.SOCK_STREAM {
		return nil, errors.New("inherited descriptor is not a Unix stream")
	}
	accepting, err := syscall.GetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_ACCEPTCONN)
	if err != nil || accepting != 1 {
		return nil, errors.New("inherited descriptor is not listening")
	}
	f := os.NewFile(uintptr(fd), "webmux-worker-listener")
	if f == nil {
		return nil, errors.New("invalid listener descriptor")
	}
	defer func() { _ = f.Close() }()
	listener, err := net.FileListener(f)
	if err != nil {
		return nil, fmt.Errorf("open inherited listener: %w", err)
	}
	unix, ok := listener.(*net.UnixListener)
	if !ok || !filepath.IsAbs(listener.Addr().String()) {
		_ = listener.Close()
		return nil, errors.New("expected a named filesystem Unix listener")
	}
	unix.SetUnlinkOnClose(false)
	return &workerPeerListener{UnixListener: unix, gatewayUID: gatewayUID}, nil
}

func (ln *workerPeerListener) Accept() (net.Conn, error) {
	for {
		conn, err := ln.AcceptUnix()
		if err != nil {
			return nil, err
		}
		raw, err := conn.SyscallConn()
		if err == nil {
			var peer *syscall.Ucred
			var getErr error
			err = raw.Control(func(fd uintptr) {
				peer, getErr = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
			})
			if err == nil && getErr == nil && peer != nil && peer.Pid > 0 && peer.Uid == ln.gatewayUID {
				return conn, nil
			}
		}
		_ = conn.Close()
	}
}
