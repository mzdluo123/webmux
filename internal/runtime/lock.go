package runtime

import (
	"errors"
	"net"
	"path/filepath"

	"github.com/rainchan/webmux/internal/statefile"
)

// ErrLocked means another live instance owns the runtime directory.
var ErrLocked = errors.New("状态目录已被另一实例使用")

// Lock is the exclusive server.lock held for a server's whole lifetime.
type Lock struct{ store *statefile.Handle[Record] }

// AcquireLock never blocks; a held lock yields ErrLocked.
func AcquireLock(dir string) (*Lock, error) {
	h, _, err := statefile.OpenRuntime[Record](dir, validateRecord)
	if err != nil && !statefile.IsKind(err, statefile.Missing) {
		h.Close()
		if statefile.IsKind(err, statefile.Locked) {
			return nil, ErrLocked
		}
		return nil, err
	}
	return &Lock{store: h}, nil
}

func (l *Lock) Release() {
	if l != nil {
		l.store.Close()
	}
}

func (l *Lock) Write(r Record) error { r.V = RecordVersion; return l.store.Commit(r) }

func (l *Lock) Remove(pid int) error {
	r, err := Read(filepath.Dir(l.store.Path()))
	if err == nil && r.PID != pid {
		return nil
	}
	return l.store.Remove()
}

// ErrNoSocketPath means neither the default nor the fallback path fits.
var ErrNoSocketPath = errors.New("no usable local API socket path")

// PeerConn is an accepted connection from a process of the server's user.
type PeerConn struct {
	net.Conn
	PID            int
	Identity       Identity
	IdentityFailed bool
}
