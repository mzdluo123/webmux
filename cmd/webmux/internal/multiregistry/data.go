package multiregistry

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/coder/websocket"
	wireprotocol "github.com/mzdluo123/webmux/protocol/relay"
)

const dataLimit = 64 << 10
const dataHelloLimit = 2048

// TerminalOutputFrameLimit is the stock multi-worker's bounded 2 MiB replay
// plus its type byte. It is only used for node-to-coordinator terminal data.
const TerminalOutputFrameLimit = (2 << 20) + 1

// Bound memory and in-flight handshakes independently of the offer queue.
// Reservation occurs after node authentication, not on public requests.
const activeWorkerDataLimit = 64

const WorkspaceOperation = "workspace-v1"

const selectExistingOperation = "select-existing"

// DataIdentity carries optional coordinator-verified user identity on
// WorkspaceOperation data streams for multi-user cluster nodes.
type DataIdentity struct {
	Handle   string `json:"handle,omitempty"`
	Subject  string `json:"subject,omitempty"`
	Username string `json:"username,omitempty"`
}

func (id DataIdentity) valid() bool {
	if len(id.Handle) != 43 || !cleanRef(id.Handle) || strings.IndexFunc(id.Handle, func(r rune) bool { return r <= 32 || r == 127 }) != -1 {
		return false
	}
	if len(id.Subject) == 0 || len(id.Subject) > 255 || !utf8.ValidString(id.Subject) ||
		strings.IndexFunc(id.Subject, func(r rune) bool { return r <= 32 || r == 127 || unicode.IsControl(r) }) != -1 {
		return false
	}
	if id.Username == "" {
		return strings.HasPrefix(id.Subject, "local:") && len(id.Subject) > len("local:")
	}
	if len(id.Username) > 128 || strings.HasPrefix(id.Username, "-") || id.Username == "root" {
		return false
	}
	for _, c := range id.Username {
		letter := c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
		digit := c >= '0' && c <= '9'
		if !letter && !digit && !strings.ContainsRune("_.@-", c) {
			return false
		}
	}
	return true
}

type DataSpec struct {
	Operation     string        `json:"operation,omitempty"`
	Worker        string        `json:"worker"`
	Principal     string        `json:"principal"`
	Terminal      string        `json:"terminal"`
	RunGeneration string        `json:"run_generation"`
	Offset        uint64        `json:"offset"`
	SourceIP      netip.Addr    `json:"source_ip"`
	Identity      *DataIdentity `json:"identity,omitempty"`
}

// ValidSourceIP recognizes only a canonical numeric remote source. Provenance
// belongs to the admitted coordinator session and authenticated data stream.
func ValidSourceIP(source netip.Addr) bool {
	return source.IsValid() && source.Zone() == "" && source == source.Unmap() && source.IsGlobalUnicast()
}

func (s DataSpec) valid() bool {
	if !identifier.MatchString(s.Worker) || !cleanRef(s.Principal) || !ValidSourceIP(s.SourceIP) {
		return false
	}
	if s.Identity != nil {
		if s.Operation != WorkspaceOperation || !s.Identity.valid() {
			return false
		}
	}
	if s.Operation == WorkspaceOperation {
		return s.Terminal == "" && s.RunGeneration == "" && s.Offset == 0
	}
	return (s.Operation == "" || s.Operation == selectExistingOperation && s.Offset == 0) && cleanRef(s.Terminal) && cleanRef(s.RunGeneration)
}

type claimData struct {
	Version int    `json:"v"`
	Token   string `json:"token"`
}

type dataReply struct {
	Version int  `json:"v"`
	Ready   bool `json:"ready"`
}

type dataSlot struct {
	browserSession string
	spec           DataSpec
	ctx            context.Context
	ready          chan *DataConn
}

type DataEndpoint struct {
	control *Endpoint
	mu      sync.Mutex
	wait    map[string]*dataSlot
	active  int
	byNode  map[string]int
}

func NewDataEndpoint(control *Endpoint) (*DataEndpoint, error) {
	if control == nil {
		return nil, ErrInvalid
	}
	return &DataEndpoint{control: control, wait: make(map[string]*dataSlot), byNode: make(map[string]int)}, nil
}

func (d *DataEndpoint) reserveWorkerData(node string) (func(), bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.active >= activeWorkerDataLimit || d.byNode[node] >= MaxPendingPerWorker {
		return nil, false
	}
	d.active++
	d.byNode[node]++
	var once sync.Once
	return func() {
		once.Do(func() {
			d.mu.Lock()
			defer d.mu.Unlock()
			d.active--
			d.byNode[node]--
			if d.byNode[node] == 0 {
				delete(d.byNode, node)
			}
		})
	}, true
}

type DataConn struct {
	WS   *websocket.Conn
	done chan struct{}
	once sync.Once
}

func (c *DataConn) Close() {
	c.once.Do(func() { close(c.done); _ = c.WS.CloseNow() })
}

// Open is an internal API. The caller must authenticate the current browser
// session and validate its permitted worker/terminal before calling it.
func (d *DataEndpoint) Open(ctx context.Context, browserSession string, s DataSpec) (*DataConn, error) {
	if ctx.Err() != nil || !cleanRef(browserSession) || !s.valid() {
		return nil, ErrInvalid
	}
	var random [32]byte
	if _, err := rand.Read(random[:]); err != nil {
		return nil, ErrUnavailable
	}
	ref := base64.RawURLEncoding.EncodeToString(random[:])
	slot := &dataSlot{browserSession: browserSession, spec: s, ctx: ctx, ready: make(chan *DataConn)}
	d.mu.Lock()
	if len(d.wait) >= MaxPending {
		d.mu.Unlock()
		return nil, ErrBusy
	}
	d.wait[ref] = slot
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		delete(d.wait, ref)
		d.mu.Unlock()
	}()
	if err := d.control.Offer(s.Worker, Attachment{Session: browserSession, Request: ref}); err != nil {
		return nil, err
	}
	timer := time.NewTimer(AttachmentTTL)
	defer timer.Stop()
	select {
	case c := <-slot.ready:
		if c == nil {
			return nil, ErrAttachment
		}
		return c, nil
	case <-ctx.Done():
		return nil, ErrUnavailable
	case <-timer.C:
		return nil, ErrUnavailable
	}
}

// ServeHTTP is worker-only. Mount it on a distinct configured TLS route.
func (d *DataEndpoint) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	id, ok := d.control.authenticate(r)
	if !ok {
		http.Error(w, "worker authentication required", http.StatusUnauthorized)
		return
	}
	p := d.control.registry.Lookup(id)
	if p == nil {
		http.Error(w, "worker unavailable", http.StatusConflict)
		return
	}
	release, ok := d.reserveWorkerData(id)
	if !ok {
		http.Error(w, "worker data busy", http.StatusServiceUnavailable)
		return
	}
	defer release()

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		return
	}
	c := &DataConn{WS: conn, done: make(chan struct{})}
	defer c.Close()
	conn.SetReadLimit(dataHelloLimit)
	ctx, cancel := context.WithTimeout(r.Context(), ioLimit)
	defer cancel()
	var claim claimData
	if readData(ctx, conn, &claim) != nil || claim.Version != 1 {
		return
	}
	if _, ok := decodeToken(claim.Token); !ok {
		return
	}
	a, err := d.control.registry.Claim(p, claim.Token, time.Now())
	if err != nil {
		return
	}
	d.mu.Lock()
	slot := d.wait[a.Request]
	d.mu.Unlock()
	if slot == nil || slot.ctx.Err() != nil || slot.browserSession != a.Session || slot.spec.Worker != id {
		return
	}
	delivered := false
	defer func() {
		if delivered {
			return
		}
		select {
		case slot.ready <- nil:
		case <-slot.ctx.Done():
		case <-time.After(time.Second):
		}
	}()
	if slot.spec.Operation == selectExistingOperation {
		stop := context.AfterFunc(slot.ctx, cancel)
		defer stop()
	}
	if writeData(ctx, conn, slot.spec) != nil {
		return
	}
	var ready dataReply
	if readData(ctx, conn, &ready) != nil || ready != (dataReply{Version: 1, Ready: true}) {
		return
	}
	conn.SetReadLimit(TerminalOutputFrameLimit)
	cancel()
	select {
	case slot.ready <- c:
		delivered = true
	case <-slot.ctx.Done():
		return
	case <-r.Context().Done():
		return
	case <-time.After(ioLimit):
		return
	}
	select {
	case <-slot.ctx.Done():
	case <-r.Context().Done():
	case <-c.done:
	}
}

// PrepareData must independently validate the local canonical user, resource
// authorization and exact worker terminal generation. It may never launch a
// replacement shell during reattach. Closing handle must detach only.
type PrepareData func(context.Context, DataSpec) (func(context.Context, *websocket.Conn) error, error)

// RunData consumes bounded offers through this worker's existing control socket.
// Each accepted offer gets one distinct outbound data socket; no data or user
// keystrokes are cached here or resubmitted by a transport retry.
func (w WorkerControl) RunData(ctx context.Context, dataURL string, prepare PrepareData) error {
	return w.runAuthenticatedData(ctx, dataURL, prepare, nil)
}

// RunDataWithSelection is private opt-in node composition; stock data mode
// rejects a distinct select operation and never substitutes a terminal attach.
func (w WorkerControl) RunDataWithSelection(ctx context.Context, dataURL string, prepare PrepareData, selectExisting func(context.Context, DataSpec) error) error {
	if selectExisting == nil {
		return ErrInvalid
	}
	return w.runAuthenticatedData(ctx, dataURL, prepare, selectExisting)
}

func (w WorkerControl) validateDataURL(dataURL string) error {
	if err := w.validate(); err != nil {
		return err
	}
	c, dataErr := url.Parse(w.URL)
	d, err := url.Parse(dataURL)
	if dataErr != nil || err != nil || d.Scheme != c.Scheme || !strings.EqualFold(d.Host, c.Host) ||
		d.Path == "" || d.Path == c.Path || path.Clean(d.Path) != d.Path || path.Clean(c.Path) != c.Path || path.Dir(d.Path) != path.Dir(c.Path) ||
		c.RawPath != "" || c.ForceQuery || d.RawPath != "" || d.RawQuery != "" || d.ForceQuery || d.User != nil || d.Fragment != "" {
		return ErrInvalid
	}
	return nil
}

func (w WorkerControl) runAuthenticatedData(ctx context.Context, dataURL string, prepare PrepareData, selectExisting func(context.Context, DataSpec) error) error {
	if prepare == nil {
		return ErrInvalid
	}
	if err := w.validateDataURL(dataURL); err != nil {
		return err
	}
	client, closeIdle := w.httpClient()
	defer closeIdle()
	return w.runDataMode(ctx, client, dataURL, prepare, selectExisting)
}

func (w WorkerControl) runData(ctx context.Context, client *http.Client, dataURL string, prepare PrepareData) error {
	return w.runDataMode(ctx, client, dataURL, prepare, nil)
}

func (w WorkerControl) runDataMode(ctx context.Context, client *http.Client, dataURL string, prepare PrepareData, selectExisting func(context.Context, DataSpec) error) error {
	active := make(chan struct{}, MaxPendingPerWorker)
	return w.run(ctx, client, func(token string) bool {
		select {
		case active <- struct{}{}:
		default:
			return false
		}
		go func() { defer func() { <-active }(); w.dataOne(ctx, client, dataURL, token, prepare, selectExisting) }()
		return true
	})
}

func (w WorkerControl) dataOne(ctx context.Context, client *http.Client, url, token string, prepare PrepareData, selectExisting func(context.Context, DataSpec) error) {
	hs, cancel := context.WithTimeout(ctx, ioLimit)
	defer cancel()
	headers := http.Header{}
	headers.Set("X-WebMux-Worker", w.ID)
	if w.Credential != "" {
		headers.Set("Authorization", "Bearer "+w.Credential)
	}
	conn, _, err := websocket.Dial(hs, url, &websocket.DialOptions{HTTPClient: client, HTTPHeader: headers, CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		return
	}
	defer func() { _ = conn.CloseNow() }()
	conn.SetReadLimit(dataHelloLimit)
	if writeData(hs, conn, claimData{Version: 1, Token: token}) != nil {
		return
	}
	var spec DataSpec
	if readData(hs, conn, &spec) != nil || !spec.valid() || spec.Worker != w.ID {
		return
	}
	if spec.Operation == selectExistingOperation {
		if selectExisting == nil {
			return
		}
		selection := conn.CloseRead(hs)
		if selectExisting(selection, spec) != nil || selection.Err() != nil {
			return
		}
		if writeData(selection, conn, dataReply{Version: 1, Ready: true}) != nil {
			return
		}
		<-selection.Done()
		return
	}
	health, stop := context.WithCancel(ctx)
	defer stop()
	serve, err := prepare(health, spec)
	if err != nil || serve == nil || hs.Err() != nil {
		return
	}
	if writeData(hs, conn, dataReply{Version: 1, Ready: true}) != nil {
		return
	}
	conn.SetReadLimit(dataLimit)
	cancel()
	go keepDataAlive(health, conn, stop)
	_ = serve(health, conn)
}

func readData(ctx context.Context, conn *websocket.Conn, dst any) error {
	kind, b, err := conn.Read(ctx)
	if err != nil || kind != websocket.MessageText || len(b) > dataHelloLimit {
		return ErrInvalid
	}
	return wireprotocol.Decode(b, dst, dataHelloLimit)
}
func writeData(ctx context.Context, conn *websocket.Conn, value any) error {
	b, err := json.Marshal(value)
	if err != nil || len(b) > dataHelloLimit {
		return ErrInvalid
	}
	return conn.Write(ctx, websocket.MessageText, b)
}

func keepDataAlive(ctx context.Context, conn *websocket.Conn, stop context.CancelFunc) {
	ticker := time.NewTicker(heartbeat)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			ping, cancel := context.WithTimeout(ctx, ioLimit)
			err := conn.Ping(ping)
			cancel()
			if err != nil {
				stop()
				_ = conn.CloseNow()
				return
			}
		}
	}
}
