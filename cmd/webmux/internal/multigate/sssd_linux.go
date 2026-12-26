//go:build linux

package multigate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
)

const maxSubjectBindings = 4096
const maxSubjectState = 2 << 20

type SSSDOptions struct {
	SameNameNSS bool
	Issuer      string
	StateFile   string
	// AllowUnqualified requires a dedicated, unambiguous SSSD default domain.
	// In qualified mode the signed claim must already have the configured suffix.
	AllowUnqualified bool
	Domain           string
	MinimumUID       uint32
}
type sssdEntry struct {
	Issuer   string `json:"iss"`
	Subject  string `json:"sub"`
	Identity User   `json:"identity"`
}
type SSSDResolver struct {
	opts   SSSDOptions
	mu     sync.Mutex
	lock   *os.File
	items  []sssdEntry
	lookup func(context.Context, string, string) (User, bool, error)
}

func OpenSSSDResolver(o SSSDOptions) (*SSSDResolver, error) {
	if !secureURL(o.Issuer) || !filepath.IsAbs(o.StateFile) || filepath.Clean(o.StateFile) != o.StateFile || o.StateFile == "/" ||
		o.AllowUnqualified == (o.Domain != "") || o.Domain != "" && (!validUser(o.Domain) || strings.Contains(o.Domain, "@")) {
		return nil, errors.New("invalid automatic SSSD identity namespace")
	}
	if o.MinimumUID == 0 {
		o.MinimumUID = 1000
	}
	parent, e := os.Lstat(filepath.Dir(o.StateFile))
	if e != nil || !parent.IsDir() || parent.Mode().Perm() != 0700 || !ownedBySelf(parent) {
		return nil, errors.New("SSSD binding store requires a private gateway-owned directory")
	}
	l, e := openPrivate(o.StateFile+".lock", syscall.O_RDWR|syscall.O_CREAT)
	if e != nil {
		return nil, e
	}
	if syscall.Flock(int(l.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		_ = l.Close()
		return nil, errors.New("SSSD binding store is already in use")
	}
	r := &SSSDResolver{opts: o, lock: l, lookup: lookupSSSD}
	if e = r.load(); e != nil {
		_ = l.Close()
		return nil, e
	}
	return r, nil
}
func (r *SSSDResolver) Close() error { return r.lock.Close() }
func ownedBySelf(i os.FileInfo) bool {
	v, ok := i.Sys().(*syscall.Stat_t)
	return ok && v.Uid == uint32(os.Geteuid())
}
func openPrivate(path string, flags int) (*os.File, error) {
	fd, e := syscall.Open(path, flags|syscall.O_CLOEXEC|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0600)
	if e != nil {
		return nil, e
	}
	f := os.NewFile(uintptr(fd), path)
	i, e := f.Stat()
	if e != nil || !i.Mode().IsRegular() || i.Mode().Perm() != 0600 || !ownedBySelf(i) {
		_ = f.Close()
		return nil, errors.New("invalid gateway identity state ownership")
	}
	return f, nil
}
func (r *SSSDResolver) load() error {
	f, e := openPrivate(r.opts.StateFile, syscall.O_RDONLY)
	if errors.Is(e, syscall.ENOENT) {
		return nil
	}
	if e != nil {
		return e
	}
	defer func() { _ = f.Close() }()
	b, e := io.ReadAll(io.LimitReader(f, maxSubjectState+1))
	if e != nil || len(b) > maxSubjectState || json.Unmarshal(b, &r.items) != nil || len(r.items) > maxSubjectBindings {
		return errors.New("invalid gateway identity binding state")
	}
	subs, names, uids := map[string]bool{}, map[string]bool{}, map[uint32]bool{}
	for _, x := range r.items {
		if x.Issuer != r.opts.Issuer || !validSubject(x.Subject) || !r.acceptName(x.Identity.Name) || x.Identity.UID < r.opts.MinimumUID || x.Identity.GID == 0 || subs[x.Subject] || names[x.Identity.Name] || uids[x.Identity.UID] {
			return errors.New("conflicting binding state; explicit administrator review required")
		}
		subs[x.Subject] = true
		names[x.Identity.Name] = true
		uids[x.Identity.UID] = true
	}
	return nil
}
func validSubject(x string) bool {
	return x != "" && len(x) <= 255 && strings.TrimSpace(x) == x && strings.IndexFunc(x, unicode.IsControl) < 0
}
func (r *SSSDResolver) acceptName(n string) bool {
	if !validUser(n) {
		return false
	}
	if r.opts.AllowUnqualified {
		return !strings.Contains(n, "@")
	}
	local, domain, ok := strings.Cut(n, "@")
	return ok && local != "" && domain == r.opts.Domain && local != "root"
}
func lookupSSSD(ctx context.Context, service, name string) (User, bool, error) {
	args := []string{"--", "passwd", name}
	if service != "" {
		args = append([]string{"--service=" + service}, args...)
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/getent", args...)
	// No inherited credential or configuration environment reaches NSS lookup.
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C", "LC_ALL=C"}
	var out bytes.Buffer
	cmd.Stdout = &limitedOutput{b: &out, left: 4096}
	e := cmd.Run()
	if e != nil {
		var exit *exec.ExitError
		if errors.As(e, &exit) && exit.ExitCode() == 2 && ctx.Err() == nil {
			return User{}, false, nil
		}
		return User{}, false, errors.New("host NSS lookup failed")
	}
	line := strings.TrimSuffix(out.String(), "\n")
	fields := strings.Split(line, ":")
	if len(fields) != 7 || strings.ContainsAny(line, "\r\n") {
		return User{}, false, errors.New("unexpected NSS entry")
	}
	uid, e := strconv.ParseUint(fields[2], 10, 32)
	if e != nil {
		return User{}, false, e
	}
	gid, e := strconv.ParseUint(fields[3], 10, 32)
	if e != nil {
		return User{}, false, e
	}
	return User{UID: uint32(uid), GID: uint32(gid), Name: fields[0]}, true, nil
}

type limitedOutput struct {
	b    *bytes.Buffer
	left int
}

func (w *limitedOutput) Write(p []byte) (int, error) {
	if len(p) > w.left {
		return 0, errors.New("NSS response exceeds maximum size")
	}
	w.left -= len(p)
	return w.b.Write(p)
}
func (r *SSSDResolver) ResolveVerified(ctx context.Context, issuer, sub, claim string) (User, error) {
	denied := errors.New("issuer subject cannot be uniquely mapped through SSSD")
	if issuer != r.opts.Issuer || !validSubject(sub) || !r.acceptName(claim) {
		return User{}, denied
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	service := "sss"
	if r.opts.SameNameNSS {
		service = ""
	}
	s, ok, e := r.lookup(ctx, service, claim)
	if e != nil || !ok || s.Name != claim || s.UID < r.opts.MinimumUID || s.GID == 0 {
		return User{}, denied
	}
	n, ok, e := r.lookup(ctx, "", claim)
	if e != nil || !ok || n != s {
		return User{}, denied
	}
	if entry, local, e := r.lookup(ctx, "files", claim); e != nil || local && (!r.opts.SameNameNSS || entry != s) {
		return User{}, denied
	}
	key := strconv.FormatUint(uint64(s.UID), 10)
	if entry, local, e := r.lookup(ctx, "files", key); e != nil || local && (!r.opts.SameNameNSS || entry != s) {
		return User{}, denied
	}
	if back, ok, e := r.lookup(ctx, "", key); e != nil || !ok || back != s {
		return User{}, denied
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.items {
		if x.Subject == sub {
			if s != x.Identity {
				return User{}, denied
			}
			return s, nil
		}
		if x.Identity.Name == s.Name || x.Identity.UID == s.UID {
			return User{}, denied
		}
	}
	if len(r.items) >= maxSubjectBindings {
		return User{}, denied
	}
	next := append(append([]sssdEntry(nil), r.items...), sssdEntry{issuer, sub, s})
	if e := r.persist(next); e != nil {
		return User{}, denied
	}
	r.items = next
	return s, nil
}
func (r *SSSDResolver) persist(next []sssdEntry) error {
	parent := filepath.Dir(r.opts.StateFile)
	f, e := os.CreateTemp(parent, ".sssd-binding-")
	if e != nil {
		return e
	}
	tmp := f.Name()
	defer func() { _ = os.Remove(tmp) }()
	if e = json.NewEncoder(f).Encode(next); e != nil {
		_ = f.Close()
		return e
	}
	if e = f.Sync(); e != nil {
		_ = f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	if e = os.Rename(tmp, r.opts.StateFile); e != nil {
		return e
	}
	d, e := os.Open(parent)
	if e != nil {
		return e
	}
	defer func() { _ = d.Close() }()
	return d.Sync()
}
