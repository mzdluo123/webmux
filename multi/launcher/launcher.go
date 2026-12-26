//go:build linux

package launcher

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/rainchan/webmux/internal/fleetlocal"
	"github.com/rainchan/webmux/internal/fleetpubipc"
)

const (
	socketPath = "/run/webmux-multi/launcher.sock"
	workerDir  = "/run/webmux-multi/workers"
	stateRoot  = "/var/lib/webmux-multi/sessions"
	revokeRoot = "/var/lib/webmux-multi/revoked"
)

var errDenied = errors.New("denied")

type principal struct {
	UID, GID       uint32
	Username, Home string
	Groups         []uint32
}
type config struct {
	GatewayUID, GatewayGID uint32
	MinUID                 uint32
	Worker                 string
	OIDCSuffix             string
	PasswordEnabled        bool
	OIDCEnabled            bool
	SameNameNSS            bool
	FleetListeners         bool
	Origin                 string
}
type childRequest struct {
	Q           request
	P           principal
	C           config
	Cgroup      string
	StateDir    string
	Publication bool `json:",omitempty"`
}
type managed struct {
	p                       principal
	generation, path, group string
	fleetPath               string
	publication             *fleetpubipc.Pair
	cmd                     *exec.Cmd
	done                    chan struct{}
}
type state struct {
	c           config
	base        string
	publication PublicationHandoff
	mu          sync.Mutex
	records     map[uint32]*managed
	// Per-UID interlocks serialize authorized starts, status and revocation.
	locks [64]sync.Mutex
}

func number(s string) (uint32, error) {
	n, e := strconv.ParseUint(s, 10, 32)
	if n == 4294967295 {
		return 0, errDenied
	}
	return uint32(n), e
}
func lookup(name string, floor uint32) (principal, error) {
	u, e := user.Lookup(name)
	if e != nil || !validName(u.Username) {
		return principal{}, errDenied
	}
	uid, e := number(u.Uid)
	if e != nil || uid < floor || uid == 0 {
		return principal{}, errDenied
	}
	gid, e := number(u.Gid)
	if e != nil || gid == 0 || !filepath.IsAbs(u.HomeDir) {
		return principal{}, errDenied
	}
	reverse, e := user.LookupId(u.Uid)
	if e != nil || reverse.Username != u.Username || reverse.Gid != u.Gid ||
		reverse.HomeDir != u.HomeDir {
		return principal{}, errDenied
	}
	raw, e := u.GroupIds()
	if e != nil || len(raw) > 4096 {
		return principal{}, errDenied
	}
	gs := make([]uint32, 0, len(raw))
	for _, g := range raw {
		v, e := number(g)
		if e != nil {
			return principal{}, errDenied
		}
		gs = append(gs, v)
	}
	slices.Sort(gs)
	return principal{UID: uid, GID: gid, Username: u.Username, Home: u.HomeDir, Groups: slices.Compact(gs)}, nil
}

// Local accounts require explicit same-name enrollment and matching gateway assertions.
// The NSS result (not the OIDC claim) remains authoritative for every numerical ID.
func oidcIdentity(name string, p principal, suffix string) bool {
	if suffix != "" && !strings.HasSuffix(p.Username, suffix) {
		return false
	}
	if name != p.Username {
		return false
	}
	b, e := os.ReadFile("/etc/passwd")
	if e != nil {
		return false
	}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Split(line, ":")
		if len(f) >= 3 {
			uid, e := number(f[2])
			if f[0] == name || f[0] == p.Username || (e == nil && uid == p.UID) {
				return false
			}
		}
	}
	return true
}

func acceptsOIDC(q request, p principal, c config) bool {
	if !c.SameNameNSS {
		return oidcIdentity(q.Username, p, c.OIDCSuffix)
	}
	return q.Username == p.Username && p.Username != "root" && p.UID >= c.MinUID && p.UID != 0 && p.GID != 0 &&
		c.OIDCSuffix == "" && q.ExpectedUID != nil && q.ExpectedGID != nil && *q.ExpectedUID == p.UID && *q.ExpectedGID == p.GID
}

func verifiedIdentity(q request, c config) (principal, error) {
	p, e := lookup(q.Username, c.MinUID)
	if e != nil || p.UID == c.GatewayUID {
		return principal{}, errDenied
	}
	if q.Mode == "oidc" && (!c.OIDCEnabled || !acceptsOIDC(q, p, c) ||
		(q.ExpectedUID != nil && (*q.ExpectedUID != p.UID || q.ExpectedGID == nil || *q.ExpectedGID != p.GID))) {
		return principal{}, errDenied
	}
	return p, nil
}

func protected(path string, dir bool) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return errDenied
	}
	for p := path; ; p = filepath.Dir(p) {
		fi, e := os.Lstat(p)
		if e != nil {
			return e
		}
		info, ok := fi.Sys().(*syscall.Stat_t)
		if !ok || info.Uid != 0 || fi.Mode().Perm()&0022 != 0 || fi.Mode()&os.ModeSymlink != 0 {
			return errDenied
		}
		if (p != path || dir) && !fi.IsDir() {
			return errDenied
		}
		if p == path && !dir && (!fi.Mode().IsRegular() || fi.Mode().Perm()&0100 == 0 ||
			fi.Mode()&(os.ModeSetuid|os.ModeSetgid) != 0) {
			return errDenied
		}
		if p == "/" {
			return nil
		}
	}
}

func peer(c *net.UnixConn) (uint32, error) {
	raw, e := c.SyscallConn()
	if e != nil {
		return 0, e
	}
	var cred *syscall.Ucred
	var ge error
	e = raw.Control(func(fd uintptr) { cred, ge = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED) })
	if e != nil {
		return 0, e
	}
	if ge != nil || cred == nil {
		return 0, errDenied
	}
	return cred.Uid, nil
}

func activationListener(c config) (*net.UnixListener, error) {
	if os.Getenv("LISTEN_PID") != strconv.Itoa(os.Getpid()) || os.Getenv("LISTEN_FDS") != "1" {
		return nil, errDenied
	}
	if protected(filepath.Dir(socketPath), true) != nil {
		return nil, errDenied
	}
	fi, e := os.Lstat(socketPath)
	if e != nil {
		return nil, e
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || st.Uid != 0 || st.Gid != c.GatewayGID || fi.Mode()&os.ModeSocket == 0 || fi.Mode().Perm() != 0660 {
		return nil, errDenied
	}
	f := os.NewFile(3, "launcher.listener")
	l, e := net.FileListener(f)
	_ = f.Close()
	if e != nil {
		return nil, e
	}
	u, ok := l.(*net.UnixListener)
	if !ok || u.Addr().String() != socketPath {
		_ = l.Close()
		return nil, errDenied
	}
	u.SetUnlinkOnClose(false)
	return u, nil
}

func delegatedRoot() (string, error) {
	g, e := os.ReadFile("/proc/self/cgroup")
	if e != nil {
		return "", e
	}
	if _, err := os.Stat("/sys/fs/cgroup/cgroup.controllers"); errors.Is(err, os.ErrNotExist) {
		return freezerRoot(string(g))
	}
	for _, line := range strings.Split(string(g), "\n") {
		if raw, ok := strings.CutPrefix(line, "0::"); ok && raw != "/" && filepath.IsAbs(raw) && filepath.Clean(raw) == raw {
			base := filepath.Join("/sys/fs/cgroup", raw, "workers")
			if e = os.Mkdir(base, 0755); e != nil && !errors.Is(e, os.ErrExist) {
				return "", e
			}
			if protected(base, true) != nil {
				return "", errDenied
			}
			return base, nil
		}
	}
	return "", errDenied
}

func revokedPath(uid uint32) string {
	return filepath.Join(revokeRoot, strconv.FormatUint(uint64(uid), 10))
}
func markRevoked(uid uint32, name string) error {
	path := revokedPath(uid)
	fd, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(e, os.ErrExist) {
		b, e := os.ReadFile(path)
		if e == nil && string(b) == name+"\n" {
			return nil
		}
		return errDenied
	}
	if e != nil {
		return e
	}
	defer func() { _ = fd.Close() }()
	if _, e = io.WriteString(fd, name+"\n"); e == nil {
		e = fd.Sync()
	}
	if e != nil {
		return e
	} // A partial tombstone is deliberately fail-closed until inspected.
	d, e := os.Open(revokeRoot)
	if e != nil {
		return e
	}
	defer func() { _ = d.Close() }()
	return d.Sync()
}
func clearRevoked(uid uint32, name string) error {
	p := revokedPath(uid)
	b, e := os.ReadFile(p)
	if e != nil || string(b) != name+"\n" {
		return errDenied
	}
	if e = os.Remove(p); e != nil {
		return e
	}
	d, e := os.Open(revokeRoot)
	if e != nil {
		return e
	}
	defer func() { _ = d.Close() }()
	return d.Sync()
}

func killGroup(path string) error {
	if legacyGroup(path) {
		return killFrozen(path)
	}
	return os.WriteFile(filepath.Join(path, "cgroup.kill"), []byte("1"), 0)
}

func openWorkerSocket(path string, gid uint32) (*net.UnixListener, error) {
	addr := &net.UnixAddr{Name: path, Net: "unix"}
	l, e := net.ListenUnix("unix", addr)
	if e != nil {
		return nil, e
	}
	l.SetUnlinkOnClose(false)
	if e = os.Chown(path, 0, int(gid)); e == nil {
		e = os.Chmod(path, 0660)
	}
	if e != nil {
		_ = l.Close()
		if cleanupErr := os.Remove(path); cleanupErr != nil && !errors.Is(cleanupErr, os.ErrNotExist) {
			return nil, errors.Join(e, cleanupErr)
		}
		return nil, e
	}
	return l, nil
}

func token() (string, error) {
	var v [16]byte
	if _, e := io.ReadFull(rand.Reader, v[:]); e != nil {
		return "", e
	}
	return hex.EncodeToString(v[:]), nil
}

func samePrincipal(a, b principal) bool {
	return a.UID == b.UID && a.GID == b.GID && a.Username == b.Username && a.Home == b.Home && slices.Equal(a.Groups, b.Groups)
}

func (s *state) current(uid uint32) *managed {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.records[uid]
}
func (s *state) add(m *managed) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records[m.p.UID] = m
}
func (s *state) retire(m *managed) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.records[m.p.UID] == m {
		delete(s.records, m.p.UID)
	}
}

func normalized(q request) request {
	// Internal reexec channel is allowlisted and contains no caller-supplied launch arguments.
	q.Generation = ""
	q.UID = nil
	return q
}

func (s *state) supervise(ctx context.Context, q request, p principal, fresh bool) (*managed, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	payload := childRequest{Q: normalized(q), P: p, C: s.c}
	self, e := os.Executable()
	if e != nil || protected(self, false) != nil {
		return nil, errDenied
	}
	cmd := exec.Command(self, "multi-launcher", "--supervise")
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C.UTF-8"}
	b, e := json.Marshal(&payload)
	if e != nil {
		return nil, e
	}
	defer clear(b)
	var m *managed
	var n *net.UnixListener
	var sock, cgf *os.File
	adopted := false
	if fresh {
		generation, e := token()
		if e != nil {
			return nil, e
		}
		m = &managed{p: p, generation: generation,
			path:  filepath.Join(workerDir, fmt.Sprintf("%d-%s.sock", p.UID, generation)),
			group: filepath.Join(s.base, fmt.Sprintf("%d-%s", p.UID, generation)),
			cmd:   cmd, done: make(chan struct{})}
		if e = os.Mkdir(m.group, 0755); e != nil {
			return nil, e
		}
		defer func() {
			if !adopted {
				_ = killGroup(m.group)
				_ = os.Remove(m.group)
			}
		}()
		control := "cgroup.kill"
		if legacyGroup(m.group) {
			control = "freezer.state"
		}
		if _, e = os.Stat(filepath.Join(m.group, control)); e != nil {
			return nil, e
		}
		cgf, e = os.Open(m.group)
		if e != nil {
			return nil, e
		}
		defer func() { _ = cgf.Close() }()
		n, e = openWorkerSocket(m.path, s.c.GatewayGID)
		if e != nil {
			return nil, e
		}
		defer func() { _ = n.Close() }()
		defer func() {
			if !adopted {
				_ = os.Remove(m.path)
			}
		}()
		sock, e = n.File()
		if e != nil {
			return nil, e
		}
		defer func() { _ = sock.Close() }()
		payload.Cgroup = m.group
		payload.StateDir = filepath.Join(stateRoot, fmt.Sprintf("%d-%s", p.UID, generation))
		if e = os.Mkdir(payload.StateDir, 0700); e != nil {
			return nil, e
		}
		defer func() {
			if !adopted {
				_ = os.Remove(payload.StateDir)
			}
		}()
		if e = os.Chown(payload.StateDir, int(p.UID), int(p.GID)); e != nil {
			return nil, e
		}
		clear(b)
		b, e = json.Marshal(&payload)
		if e != nil {
			return nil, e
		}
		defer clear(b)
		cmd.ExtraFiles = []*os.File{sock, cgf}
		if s.c.FleetListeners {
			if p.GID == s.c.GatewayGID || slices.Contains(p.Groups, s.c.GatewayGID) {
				return nil, errDenied
			}
			m.fleetPath, e = fleetlocal.PairPath(m.path, p.UID)
			if e != nil || protected(fleetlocal.WorkerDir, true) != nil || fleetlocal.CheckDirectory(s.c.GatewayGID) != nil {
				return nil, errDenied
			}
			private, e := openWorkerSocket(m.fleetPath, s.c.GatewayGID)
			if e != nil {
				return nil, e
			}
			defer func() { _ = private.Close() }()
			defer func() {
				if !adopted {
					_ = os.Remove(m.fleetPath)
				}
			}()
			privateFile, e := private.File()
			if e != nil {
				return nil, e
			}
			defer func() { _ = privateFile.Close() }()
			cmd.ExtraFiles = append(cmd.ExtraFiles, privateFile)
		}
		if s.publication != nil {
			if !s.c.FleetListeners {
				return nil, errDenied
			}
			m.publication, e = fleetpubipc.New(context.Background(), generation)
			if e != nil {
				return nil, e
			}
			defer func() {
				if !adopted {
					m.publication.Close()
				}
			}()
			payload.Publication = true
			clear(b)
			b, e = json.Marshal(&payload)
			if e != nil {
				return nil, e
			}
			defer clear(b)
		}
	}
	cmd.Stdin = bytes.NewReader(b)
	r, e := cmd.StdoutPipe()
	if e != nil {
		return nil, e
	}
	defer func() { _ = r.Close() }()
	var publication *fleetpubipc.Pair
	if m != nil {
		publication = m.publication
	}
	if e = startPublicationSupervisor(publication, cmd); e != nil {
		return nil, e
	}
	result := make(chan byte, 1)
	go func() { var arr [1]byte; _, _ = io.ReadFull(r, arr[:]); result <- arr[0] }()
	var v byte
	select {
	case v = <-result:
		if ctx.Err() != nil {
			v = 'C'
		}
	case <-ctx.Done():
		v = 'C'
	case <-time.After(30 * time.Second):
		v = 'B'
	}
	if v == 'Y' && publication != nil {
		e = publication.HandoffNode(func(life context.Context, gen string, fd *os.File) error {
			if ctx.Err() != nil || gen != m.generation {
				return errDenied
			}
			return s.publication(life, PublicationWorker{Name: p.Username, UID: p.UID, GID: p.GID, Generation: gen}, fd)
		})
		if e != nil || ctx.Err() != nil {
			v = 'X'
		}
	}
	if v != 'Y' {
		if publication != nil {
			publication.Close()
		}
		if m != nil {
			_ = killGroup(m.group)
		}
		// Allow bounded time for PAM to close the session after a rejected launch.
		waitRejectedChild(cmd)
		if v == 'D' {
			return nil, errDenied
		}
		_, _ = fmt.Fprintln(os.Stderr, "webmux launcher:", workerFailure(v))
		return nil, errors.New("session setup unavailable")
	}
	if m == nil {
		if err := cmd.Wait(); err != nil {
			return nil, errors.New("session setup unavailable")
		}
		return nil, nil
	}
	adopted = true
	s.add(m)
	go func() {
		_ = cmd.Wait()
		if publication != nil {
			publication.Close()
		}
		_ = killGroup(m.group)
		_ = os.Remove(m.path)
		if m.fleetPath != "" {
			_ = os.Remove(m.fleetPath)
		}
		_ = os.Remove(m.group)
		s.retire(m)
		close(m.done)
	}()
	return m, nil
}

func waitRejectedChild(cmd *exec.Cmd) {
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(750 * time.Millisecond):
		_ = cmd.Process.Kill()
		select {
		case <-done:
		case <-time.After(750 * time.Millisecond):
		}
	}
}

func workerFailure(v byte) string {
	switch v {
	case 'H':
		return "worker_home_unavailable"
	case 'R':
		return "worker_route_unavailable"
	case 'S':
		return "pam_session_setup_failed"
	case 'T':
		return "worker_readiness_timeout"
	case 'B':
		return "session_setup_timeout"
	case 'C':
		return "session_setup_aborted"
	default:
		return "worker_startup_unavailable"
	}
}

func (s *state) operate(q request) response {
	return s.operateContext(context.Background(), q)
}

func (s *state) operateContext(ctx context.Context, q request) response {
	deny := response{Error: "denied"}
	down := response{Error: "unavailable"}
	var p principal
	var e error
	var uid uint32
	if q.Op == "login" {
		if (q.Mode == "pam" && !s.c.PasswordEnabled) || (q.Mode == "oidc" && !s.c.OIDCEnabled) {
			return deny
		}
		p, e = verifiedIdentity(q, s.c)
		if e != nil {
			return deny
		}
		uid = p.UID
	} else {
		uid = *q.UID
	}
	if uid < s.c.MinUID || uid == s.c.GatewayUID {
		return deny
	}
	l := &s.locks[uid%uint32(len(s.locks))]
	l.Lock()
	defer l.Unlock()
	m := s.current(uid)
	if q.Op == "resume" {
		if m != nil {
			return down
		}
		p, e := lookup(q.Username, s.c.MinUID)
		if e != nil || p.UID != uid || p.Username != q.Username {
			return deny
		}
		if e = clearRevoked(uid, q.Username); e != nil {
			if errors.Is(e, errDenied) {
				return deny
			}
			return down
		}
		return response{OK: true}
	}
	if q.Op == "stop" {
		if m == nil {
			if q.Generation != "" {
				return deny
			}
			p, e := lookup(q.Username, s.c.MinUID)
			if e != nil || p.UID != uid || p.Username != q.Username {
				return deny
			}
		} else if m.p.Username != q.Username || (q.Generation != "" && m.generation != q.Generation) {
			return deny
		}
		if e = markRevoked(uid, q.Username); e != nil {
			if errors.Is(e, errDenied) {
				return deny
			}
			return down
		}
		if m == nil {
			return response{OK: true}
		}
		if m.publication != nil {
			m.publication.Close()
		}
		if killGroup(m.group) != nil {
			return down
		}
		select {
		case <-m.done:
			return response{OK: true}
		case <-time.After(4 * time.Second):
			return down
		}
	}
	if _, e = os.Lstat(revokedPath(uid)); !errors.Is(e, os.ErrNotExist) {
		if e != nil {
			return down
		}
		return deny
	}
	if q.Op != "login" {
		if m == nil || m.p.Username != q.Username || (q.Generation != "" && m.generation != q.Generation) {
			return deny
		}
		p, e = lookup(q.Username, s.c.MinUID)
		if e != nil || p.UID != uid || p.GID != m.p.GID || p.Username != m.p.Username {
			return deny
		}
		q.Mode = "account"
	}
	if m != nil && !samePrincipal(p, m.p) {
		if m.publication != nil {
			m.publication.Close()
		}
		_ = killGroup(m.group)
		return deny
	}
	newWorker, e := s.supervise(ctx, q, p, m == nil && q.Op == "login")
	if e != nil {
		if errors.Is(e, errDenied) {
			return deny
		}
		return down
	}
	if newWorker != nil {
		m = newWorker
	}
	if m == nil {
		return down
	}
	return response{OK: true, UID: p.UID, GID: p.GID, Username: p.Username, Socket: m.path, Generation: m.generation}
}

// Run invokes the Linux-only privileged launcher. Normal WebMux startup never calls it.
func Run(args []string, stdout, stderr io.Writer) int {
	return run(args, stdout, stderr, nil)
}

// RunWithPublication is an opt-in startup entry solely for the trusted internal
// service assembly; the stock executable does not call it. No request or
// command-line flag can supply the process-local handoff.
func RunWithPublication(args []string, stdout, stderr io.Writer, handoff PublicationHandoff) int {
	if handoff == nil {
		return 2
	}
	return run(args, stdout, stderr, handoff)
}

func run(args []string, stdout, stderr io.Writer, publication PublicationHandoff) int {
	if len(args) == 1 && args[0] == "--supervise" {
		if os.Geteuid() != 0 || !pamAvailable() {
			return 1
		}
		return sessionChild()
	}
	fs := flag.NewFlagSet("webmux multi-launcher", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		if len(args) == 1 && (args[0] == "--help" || args[0] == "-h" || args[0] == "-help") {
			fs.SetOutput(stdout)
		}
		_, _ = fmt.Fprintln(fs.Output(), "Usage: webmux multi-launcher [options]")
		fs.PrintDefaults()
	}
	var cfg config
	var g string
	var floor uint
	fs.StringVar(&g, "gateway", "webmux-gateway", "dedicated system account")
	fs.UintVar(&floor, "minimum-uid", 1000, "minimum user UID")
	fs.StringVar(&cfg.OIDCSuffix, "oidc-nss-suffix", "", "configured NSS realm suffix (for example @lab.example)")
	fs.BoolVar(&cfg.PasswordEnabled, "password", true, "enable PAM password requests")
	fs.BoolVar(&cfg.SameNameNSS, "oidc-same-name-nss", false, "accept matching local NSS accounts with pinned UID and GID")
	fs.BoolVar(&cfg.OIDCEnabled, "oidc", false, "accept trusted OIDC assertions from the gateway")
	fs.StringVar(&cfg.Origin, "origin", "", "public HTTPS origin (no path)")
	fs.BoolVar(&cfg.FleetListeners, "fleet-worker-listeners", false, "bind additional private node worker sockets")
	if e := fs.Parse(args); e != nil {
		if errors.Is(e, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 || os.Geteuid() != 0 || floor < 1 || uint64(floor) > 4294967294 || !pamAvailable() {
		_, _ = fmt.Fprintln(stderr, "launcher requires root, systemd activation, and an available Linux-PAM runtime in a PAM-enabled build")
		return 1
	}
	o, originErr := url.Parse(cfg.Origin)
	if originErr != nil || o.Scheme != "https" || o.Hostname() == "" || o.User != nil || o.Path != "" || o.RawQuery != "" || o.Fragment != "" || o.ForceQuery || o.String() != cfg.Origin || (!cfg.PasswordEnabled && !cfg.OIDCEnabled) {
		_, _ = fmt.Fprintln(stderr, "require a valid public HTTPS origin and an enabled login mode")
		return 1
	}
	if cfg.OIDCSuffix != "" && (!strings.HasPrefix(cfg.OIDCSuffix, "@") || !validName("user"+cfg.OIDCSuffix)) {
		return 1
	}
	gw, e := user.Lookup(g)
	if e != nil {
		return 1
	}
	cfg.GatewayUID, e = number(gw.Uid)
	if e != nil || cfg.GatewayUID == 0 {
		return 1
	}
	cfg.GatewayGID, e = number(gw.Gid)
	if e != nil || cfg.GatewayGID == 0 {
		return 1
	}
	cfg.MinUID = uint32(floor)
	binary, e := os.Executable()
	if e != nil {
		return 1
	}
	cfg.Worker, e = filepath.EvalSymlinks(binary)
	if e != nil || protected(cfg.Worker, false) != nil || protected(workerDir, true) != nil || protected(stateRoot, true) != nil || protected(revokeRoot, true) != nil {
		return 1
	}
	if publication != nil && !cfg.FleetListeners {
		return 2
	}
	if cfg.FleetListeners && (protected(fleetlocal.WorkerDir, true) != nil || fleetlocal.CheckDirectory(cfg.GatewayGID) != nil) {
		_, _ = fmt.Fprintln(stderr, "private worker socket directory rejected")
		return 1
	}
	l, e := activationListener(cfg)
	if e != nil {
		_, _ = fmt.Fprintln(stderr, "launcher socket activation rejected")
		return 1
	}
	defer func() { _ = l.Close() }()
	base, e := delegatedRoot()
	if e != nil {
		_, _ = fmt.Fprintln(stderr, "a delegated cgroup v2 hierarchy or cgroup v1 freezer is required")
		return 1
	}
	// Ensure socket permissions are never broadly opened at birth.
	syscall.Umask(0077)
	// PAM and NSS latency is bounded at request intake independently of client rate limiting.
	s := &state{c: cfg, base: base, publication: publication, records: make(map[uint32]*managed)}
	permit := make(chan struct{}, 8)
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM, os.Interrupt)
	defer signal.Stop(signals)
	go func() { <-signals; _ = l.Close() }()
	for {
		c, e := l.AcceptUnix()
		if e != nil {
			if errors.Is(e, net.ErrClosed) {
				return 0
			}
			continue
		}
		uid, e := peer(c)
		if e != nil || uid != cfg.GatewayUID {
			_ = c.Close()
			continue
		}
		select {
		case permit <- struct{}{}:
			go func() {
				defer func() { _ = c.Close() }()
				defer func() { <-permit }()
				_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
				q, e := readFrame(c)
				r := response{Error: "denied"}
				if e == nil {
					if q.Op == "login" {
						// The gateway keeps the request socket open until a reply.
						// Only login startup is canceled when the gateway disconnects.
						ctx, cancel := context.WithCancel(context.Background())
						defer cancel()
						_ = c.SetReadDeadline(time.Time{})
						go func() {
							var extra [1]byte
							_, _ = c.Read(extra[:])
							cancel()
						}()
						r = s.operateContext(ctx, q)
					} else {
						r = s.operate(q)
					}
				}
				_ = c.SetWriteDeadline(time.Now().Add(2 * time.Second))
				_ = json.NewEncoder(c).Encode(r)
			}()
		default:
			_ = c.SetWriteDeadline(time.Now().Add(100 * time.Millisecond))
			_ = json.NewEncoder(c).Encode(response{Error: "unavailable"})
			_ = c.Close()
		}
	}
}
