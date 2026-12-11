//go:build linux || darwin

package ptyd

import (
	"net"
	"os"
	"path/filepath"

	"github.com/rainchan/webmux/internal/procpeek"
	"github.com/rainchan/webmux/internal/ptyproto"
	"github.com/rainchan/webmux/internal/runtime"
)

func (d *Daemon) authorizePeer(conn net.Conn) (int, runtime.Identity, bool) {
	unixConn, ok := conn.(*net.UnixConn)
	if !ok {
		return 0, runtime.Identity{}, false
	}
	uid, peerPID, err := runtime.PeerCred(unixConn)
	if err != nil || uid != os.Geteuid() || peerPID <= 0 {
		return 0, runtime.Identity{}, false
	}
	if !d.opts.AllowSamePID && peerPID == os.Getpid() {
		return 0, runtime.Identity{}, false
	}
	peerID, err := runtime.ProcessIdentity(peerPID)
	if err != nil {
		return 0, runtime.Identity{}, false
	}
	table := procpeek.Processes()
	// Populate leaders from all live Sidecar PIDs in the same PTY runtime
	// directory plus this daemon's child PID so processes inside sibling
	// sessions cannot take over this ptyd even without WEBMUX_SESSION_ID.
	leaders := map[int]string{d.childPID: d.spec.ID}
	knownIDs := map[string]bool{d.spec.ID: true}
	if dir := filepath.Dir(d.spec.SocketPath); dir != "" {
		sidecars := ptyproto.LiveSidecarPIDs(dir)
		if d.opts.AllowSamePID {
			delete(sidecars, os.Getpid())
		}
		for pid, sid := range sidecars {
			leaders[pid] = sid
			knownIDs[sid] = true
		}
	}
	if !d.opts.AllowSessionMarker {
		if _, blocked := procpeek.CheckPeerSessionMarker(table, peerPID, func(id string) bool {
			return knownIDs[id]
		}); blocked {
			return 0, runtime.Identity{}, false
		}
	}
	if _, inside := procpeek.TreeOwner(table, peerPID, os.Getpid(), leaders); inside {
		return 0, runtime.Identity{}, false
	}
	return peerPID, peerID, true
}
