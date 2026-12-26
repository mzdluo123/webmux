//go:build linux

package multiregistry

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/coder/websocket"
	"github.com/rainchan/webmux/internal/session"
)

const privateWorkerRoute = "/__webmux/node-attach"
const privateWorkerHost = "webmux-node-worker.internal"
const privateAttachLimit = 16

type privateWorkerPeer struct{}
type workerPins struct {
	uid, gid         uint32
	name, generation string
}

func workerGeneration(v string) bool {
	if len(v) != 32 || strings.ToLower(v) != v {
		return false
	}
	_, e := hex.DecodeString(v)
	return e == nil
}
func workerPathPins(socket, name string, uid, gid uint32) (workerPins, error) {
	if uid == 0 || gid == 0 || name == "" || !filepath.IsAbs(socket) || filepath.Clean(socket) != socket {
		return workerPins{}, ErrInvalid
	}
	prefix := strconv.FormatUint(uint64(uid), 10) + "-"
	base := filepath.Base(socket)
	generation, ok := strings.CutPrefix(base, prefix)
	generation, suffix := strings.CutSuffix(generation, ".sock")
	if !ok || !suffix || !workerGeneration(generation) {
		return workerPins{}, ErrInvalid
	}
	return workerPins{uid: uid, gid: gid, name: name, generation: generation}, nil
}

// ServePrivateWorker is an explicit private gateway-only integration point.
// The caller must pass its already-created, inherited root-owned Unix
// listener. It does not bind a socket, mount a public route, or start PTYs.
func ServePrivateWorker(ctx context.Context, listener *net.UnixListener, gatewayUID uint32, canonicalName string, m *session.Manager) error {
	return servePrivateWorker(ctx, listener, gatewayUID, canonicalName, m, nil)
}

func servePrivateWorker(ctx context.Context, listener *net.UnixListener, gatewayUID uint32, canonicalName string, m *session.Manager, selection WorkerSelection) error {
	if ctx == nil || listener == nil || m == nil || gatewayUID == 0 || os.Getuid() != os.Geteuid() || os.Getgid() != os.Getegid() || uint32(os.Geteuid()) == gatewayUID {
		return ErrInvalid
	}
	name := listener.Addr().String()
	uid, gid := uint32(os.Geteuid()), uint32(os.Getegid())
	pins, e := workerPathPins(name, canonicalName, uid, gid)
	if e != nil {
		return e
	}
	target, e := user.LookupId(strconv.FormatUint(uint64(uid), 10))
	if e != nil || target.Username != canonicalName || target.Uid != strconv.FormatUint(uint64(uid), 10) || target.Gid != strconv.FormatUint(uint64(gid), 10) {
		return ErrAttachment
	}
	info, e := os.Lstat(name)
	if e != nil || info.Mode()&os.ModeSocket == 0 {
		return ErrAttachment
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != 0 || info.Mode().Perm()&0007 != 0 {
		return ErrAttachment
	}
	srv := privateWorkerServer(ctx, gatewayUID, pins, m, selection)
	cancel := context.AfterFunc(ctx, func() { _ = srv.Close() })
	defer cancel()
	e = srv.Serve(listener)
	if errors.Is(e, http.ErrServerClosed) && ctx.Err() != nil {
		return nil
	}
	return e
}

func privateAttachServer(ctx context.Context, gatewayUID uint32, pins workerPins, m *session.Manager) *http.Server {
	return privateWorkerServer(ctx, gatewayUID, pins, m, nil)
}

func privateWorkerServer(ctx context.Context, gatewayUID uint32, pins workerPins, m *session.Manager, selection WorkerSelection) *http.Server {
	sessions := make(chan struct{}, privateAttachLimit)
	selectionSlots := make(chan struct{}, 1)
	return &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if selection != nil && r.URL.Path == PrivateWorkerSelectionPath {
				privateWorkerSelection(w, r, pins.generation, m.Get, selection, selectionSlots)
				return
			}
			privateAttachWorker(w, r, pins, m, sessions)
		}),
		ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 5 * time.Second, MaxHeaderBytes: 8 << 10,
		BaseContext: func(net.Listener) context.Context { return ctx },
		ConnContext: func(c context.Context, conn net.Conn) context.Context {
			u, ok := conn.(*net.UnixConn)
			if !ok {
				return c
			}
			raw, e := u.SyscallConn()
			if e != nil {
				return c
			}
			var k *syscall.Ucred
			var x error
			if raw.Control(func(fd uintptr) { k, x = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED) }) != nil || x != nil || k == nil || k.Pid <= 0 || k.Uid != gatewayUID {
				return c
			}
			return context.WithValue(c, privateWorkerPeer{}, true)
		},
	}
}

func privateAttachWorker(w http.ResponseWriter, r *http.Request, pins workerPins, m *session.Manager, capacity chan struct{}) {
	w.Header().Set("Cache-Control", "no-store")
	empty := func() { http.NotFound(w, r) }
	vetted, _ := r.Context().Value(privateWorkerPeer{}).(bool)
	if !vetted || r.Method != http.MethodGet || r.Host != privateWorkerHost || r.URL.Path != privateWorkerRoute || r.URL.RawPath != "" || len(r.URL.RawQuery) > 1024 || r.Body != http.NoBody || r.ContentLength != 0 || len(r.Header.Values("Origin")) != 0 || len(r.Header.Values("Cookie")) != 0 || len(r.Header.Values("Authorization")) != 0 {
		empty()
		return
	}
	q, e := urlParseWorker(r.URL.RawQuery)
	if e != nil || q.uid != pins.uid || q.gid != pins.gid || q.name != pins.name || q.generation != pins.generation {
		empty()
		return
	}
	select {
	case capacity <- struct{}{}:
		defer func() { <-capacity }()
	default:
		http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
		return
	}
	terminal, err := m.Get(q.terminal)
	if err != nil {
		empty()
		return
	}
	cursor, err := terminal.ReadOutput(nil, 1)
	// Do not silently reset an impossible future cursor. A valid old cursor
	// may nevertheless have fallen off the native ring, whose explicit
	// truncated/reset framing is preserved by AttachClientForRun.
	if err != nil || cursor.Generation != q.run || q.offset > cursor.End {
		empty()
		return
	}
	binding := TerminalBinding{Worker: "local-worker", Principal: pins.name, Terminal: q.terminal, RunGeneration: q.run}
	// Once connected, the same worker's own manager and AttachClientForRun
	// atomically agree on the requested run. Never call stock WS fallback.
	resume, e := NewNativeTerminalResume(binding)
	if e != nil {
		empty()
		return
	}
	attach, e := resume.Attach(r.Context(), binding, q.offset, func(_ context.Context, b TerminalBinding) (*session.Manager, error) {
		if b != binding {
			return nil, ErrAttachment
		}
		return m, nil
	})
	if e != nil {
		empty()
		return
	}
	defer attach.Close()
	ws, e := websocket.Accept(w, r, nil)
	if e != nil {
		return
	}
	defer func() { _ = ws.CloseNow() }()
	ws.SetReadLimit(4097)
	_ = nativeData(r.Context(), ws, attach)
}

type nativeWorkerQuery struct {
	uid, gid                        uint32
	name, generation, terminal, run string
	offset                          uint64
}

func urlParseWorker(raw string) (nativeWorkerQuery, error) {
	fields, e := url.ParseQuery(raw)
	required := []string{"uid", "gid", "name", "worker", "terminal", "run", "offset"}
	if e != nil || len(fields) != len(required) {
		return nativeWorkerQuery{}, ErrInvalid
	}
	for _, key := range required {
		if len(fields[key]) != 1 || fields[key][0] == "" {
			return nativeWorkerQuery{}, ErrInvalid
		}
	}
	u, ue := strconv.ParseUint(fields.Get("uid"), 10, 32)
	g, ge := strconv.ParseUint(fields.Get("gid"), 10, 32)
	o, oe := strconv.ParseUint(fields.Get("offset"), 10, 64)
	if ue != nil || ge != nil || oe != nil || u == 0 || g == 0 || fmt.Sprint(u) != fields.Get("uid") || fmt.Sprint(g) != fields.Get("gid") || strconv.FormatUint(o, 10) != fields.Get("offset") || !cleanRef(fields.Get("name")) || !workerGeneration(fields.Get("worker")) || !cleanRef(fields.Get("terminal")) || !cleanRef(fields.Get("run")) {
		return nativeWorkerQuery{}, ErrInvalid
	}
	return nativeWorkerQuery{uint32(u), uint32(g), fields.Get("name"), fields.Get("worker"), fields.Get("terminal"), fields.Get("run"), o}, nil
}
