//go:build linux

package multigate

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
	"github.com/rainchan/webmux/internal/contract"
)

const FleetAttachRoute = coordinatorMount + "/attach"
const fleetAttachProtocol = "webmux-fleet-attach-v1"
const fleetAttachPacket = 1024
const fleetBrowserIO = 5 * time.Second

const (
	browserOutput   byte = 1
	browserSnapshot byte = 2
	browserPosition byte = 3
	browserExit     byte = 4
	browserInput    byte = 17
	browserResize   byte = 18
)

var fleetBrowserNode = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
var fleetBrowserTerminal = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)
var fleetBrowserResume = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

type fleetBrowserHello struct {
	node, terminal, resume string
	offset                 uint64
}

func parseFleetBrowserHello(data []byte) (fleetBrowserHello, bool) {
	var zero fleetBrowserHello
	if len(data) == 0 || len(data) > fleetAttachPacket {
		return zero, false
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if t, e := dec.Token(); e != nil || t != json.Delim('{') {
		return zero, false
	}
	fields := make(map[string]string, 4)
	for dec.More() {
		k, e := dec.Token()
		key, ok := k.(string)
		if e != nil || !ok || (key != "node" && key != "terminal" && key != "offset" && key != "resume") {
			return zero, false
		}
		if _, duplicate := fields[key]; duplicate {
			return zero, false
		}
		t, e := dec.Token()
		s, ok := t.(string)
		if e != nil || !ok {
			return zero, false
		}
		fields[key] = s
	}
	if t, e := dec.Token(); e != nil || t != json.Delim('}') {
		return zero, false
	}
	if _, e := dec.Token(); e != io.EOF {
		return zero, false
	}
	n, e := strconv.ParseUint(fields["offset"], 10, 64)
	resume, present := fields["resume"]
	if e != nil || strconv.FormatUint(n, 10) != fields["offset"] || !fleetBrowserNode.MatchString(fields["node"]) ||
		!fleetBrowserTerminal.MatchString(fields["terminal"]) || (present && !fleetBrowserResume.MatchString(resume)) || (!present && n != 0) {
		return zero, false
	}
	return fleetBrowserHello{node: fields["node"], terminal: fields["terminal"], offset: n, resume: resume}, true
}

// The proof is only continuity of an already authorized run; it never grants
// access. Key is the current 32-byte HttpOnly session ID, not a new credential.
func fleetResumeTag(id string, s coordinatorSession, b multiregistry.TerminalBinding) string {
	secret, e := base64.RawURLEncoding.Strict().DecodeString(id)
	if e != nil || len(secret) != 32 {
		return ""
	}
	mac := hmac.New(sha256.New, secret)
	for _, v := range []string{"webmux/fleet/browser-resume/v1", s.actor.issuer, s.actor.subject, s.sourceIP.String(),
		strconv.FormatInt(s.expires.UnixNano(), 10), b.Worker, b.Principal, b.Terminal, b.RunGeneration} {
		_, _ = fmt.Fprintf(mac, "%d:%s", len(v), v)
	}
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

type fleetBrowserLimit struct {
	mu       sync.Mutex
	total    int
	sessions map[string]int
}

func (l *fleetBrowserLimit) acquire(id string) (func(), bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.total >= 64 || l.sessions[id] >= 2 {
		return nil, false
	}
	l.total++
	l.sessions[id]++
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.total--
		l.sessions[id]--
		if l.sessions[id] == 0 {
			delete(l.sessions, id)
		}
	}, true
}

// BrowserAttachment is a dedicated optional WebSocket for an existing target.
// It is not installed by default and must never select/launch a new terminal.
func (f *FleetCoordinator) BrowserAttachment() http.Handler {
	limit := &fleetBrowserLimit{sessions: make(map[string]int)}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if f == nil || f.sessions == nil || f.binding == nil || f.native == nil || f.service.Err() != nil || r.TLS == nil || r.Host != f.host ||
			r.URL.Path != FleetAttachRoute || r.URL.RawQuery != "" || r.URL.ForceQuery || r.Method != http.MethodGet || r.ContentLength != 0 ||
			len(r.TransferEncoding) != 0 || !f.sessions.sameOrigin(r) {
			http.NotFound(w, r)
			return
		}
		id, s := f.sessions.session(r)
		if s.lifetime == nil || s.lifetime.Err() != nil || !multiregistry.ValidSourceIP(s.sourceIP) ||
			requestClientAddr(r, f.sessions.trustedProxies) != s.sourceIP {
			http.Error(w, "attachment unavailable", http.StatusForbidden)
			return
		}
		proto := r.Header.Values("Sec-WebSocket-Protocol")
		if len(proto) != 1 || proto[0] != fleetAttachProtocol {
			http.Error(w, "attachment unavailable", http.StatusBadRequest)
			return
		}
		release, ok := limit.acquire(id)
		if !ok {
			http.Error(w, "attachment unavailable", http.StatusTooManyRequests)
			return
		}
		defer release()
		browser, e := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{fleetAttachProtocol}, CompressionMode: websocket.CompressionDisabled})
		if e != nil {
			return
		}
		defer func() { _ = browser.CloseNow() }()
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		stop := context.AfterFunc(s.lifetime, cancel)
		defer stop()
		browser.SetReadLimit(fleetAttachPacket)
		read, doneRead := context.WithTimeout(ctx, fleetBrowserIO)
		mt, buf, e := browser.Read(read)
		doneRead()
		if e != nil || mt != websocket.MessageText {
			return
		}
		hello, ok := parseFleetBrowserHello(buf)
		if !ok {
			return
		}
		desired := multiregistry.AttachmentRequest{Node: hello.node, Terminal: hello.terminal, Offset: hello.offset}
		var generation, tag string
		data, e := f.sessions.Attach(r.WithContext(ctx), f.native, desired, func(check context.Context, issuer, subject string, rq multiregistry.AttachmentRequest) (multiregistry.TerminalBinding, error) {
			binding, err := f.binding(check, issuer, subject, rq)
			if err != nil || check.Err() != nil || s.lifetime.Err() != nil || binding.Worker != desired.Node || binding.Terminal != desired.Terminal {
				return multiregistry.TerminalBinding{}, multiregistry.ErrAttachment
			}
			generation, tag = binding.RunGeneration, fleetResumeTag(id, s, binding)
			if generation == "" || tag == "" || (hello.resume != "" && !hmac.Equal([]byte(hello.resume), []byte(tag))) {
				return multiregistry.TerminalBinding{}, multiregistry.ErrAttachment
			}
			return binding, nil
		})
		if e != nil || data == nil {
			return
		}
		defer data.Close()
		browser.SetReadLimit(nodeInputLimit)
		ready, _ := json.Marshal(struct {
			Resume string `json:"resume"`
		}{tag})
		write, doneWrite := context.WithTimeout(ctx, fleetBrowserIO)
		e = browser.Write(write, websocket.MessageText, ready)
		doneWrite()
		if e != nil {
			return
		}
		relayFleetBrowser(ctx, browser, data.WS, generation, hello.offset)
	})
}

type fleetBrowserPosition struct {
	Start     string `json:"start"`
	End       string `json:"end"`
	Mode      string `json:"mode"`
	Truncated bool   `json:"truncated"`
}

func relayFleetBrowser(ctx context.Context, browser fleetBrowserHeartbeatWire, node nodeTerminalWire, generation string, offset uint64) {
	life, cancel := context.WithCancel(ctx)
	defer cancel()
	var owners sync.WaitGroup
	first := make(chan struct{}, 1)
	var once sync.Once
	finished := func() { once.Do(func() { first <- struct{}{} }) }
	var ready atomic.Bool
	owners.Go(func() {
		defer finished()
		serveFleetBrowserHeartbeat(life, browser, fleetBrowserHeartbeatInterval)
	})
	owners.Go(func() {
		defer finished()
		for {
			kind, p, e := browser.Read(life)
			if e != nil || kind != websocket.MessageBinary || len(p) < 2 || len(p) > nodeInputLimit {
				return
			}
			switch p[0] {
			case browserInput:
				p[0] = contract.FrameInput
			case browserResize:
				p[0] = contract.FrameResize
			default:
				return
			}
			if !ready.Load() {
				continue
			}
			p, e = nodeInputFrame(p)
			if e != nil || nodeFrameSend(life, node, p, fleetBrowserIO) != nil {
				return
			}
		}
	})
	owners.Go(func() {
		defer finished()
		state := nodeReplayEnvelope{run: generation, offset: offset}
		for {
			kind, p, e := node.Read(life)
			if e != nil || kind != websocket.MessageBinary || state.validate(p) != nil {
				return
			}
			switch p[0] {
			case contract.FramePosition:
				v := state.position
				js, e := json.Marshal(fleetBrowserPosition{strconv.FormatUint(v.Start, 10), strconv.FormatUint(v.End, 10), v.Mode, v.Truncated})
				if e != nil {
					return
				}
				p = contract.Frame(browserPosition, js)
			case contract.FrameOutput:
				p[0] = browserOutput
			case contract.FrameSnapshot:
				p[0] = browserSnapshot
			case contract.FrameControl, contract.FrameState:
				// Do not expose worker metadata through the browser data channel.
				continue
			case contract.FrameExit:
				p = contract.Frame(browserExit, []byte("{}"))
			}
			if nodeFrameSend(life, browser, p, fleetBrowserIO) != nil {
				return
			}
			if state.position != nil && !state.snapshot && state.appendRemaining == 0 {
				ready.Store(true)
			}
			if p[0] == browserExit {
				return
			}
		}
	})
	<-first
	cancel()
	_ = browser.CloseNow()
	_ = node.CloseNow()
	owners.Wait()
}
