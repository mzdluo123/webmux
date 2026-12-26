package multiregistry

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

const (
	messageLimit = 512
	ioLimit      = 5 * time.Second
	heartbeat    = 20 * time.Second
)

// Enrollment uses a unique randomly generated 32-byte control credential
// per node. Store its SHA-256 digest here, never the worker credential.
type Enrollment struct {
	Worker        Worker
	ControlDigest [32]byte
}

type wire struct {
	Version int    `json:"v"`
	Kind    string `json:"kind"`
	Token   string `json:"token,omitempty"`
}

type peer struct {
	control  *Control
	queue    chan string
	awaiting map[string]time.Time
}

// Endpoint is deliberately standalone: mount only on an explicitly enabled
// worker-only route behind native TLS. It has no public or browser handler.
type Endpoint struct {
	registry      *Registry
	credentials   map[string][32]byte
	mu            sync.Mutex
	peers         map[string]*peer
	reserved      map[string]bool
	changes       chan struct{}
	presenceOwned bool
}

func NewEndpoint(enrolled []Enrollment) (*Endpoint, error) {
	if len(enrolled) == 0 || len(enrolled) > MaxWorkers {
		return nil, ErrInvalid
	}
	workers := make([]Worker, 0, len(enrolled))
	e := &Endpoint{credentials: make(map[string][32]byte), peers: make(map[string]*peer), reserved: make(map[string]bool), changes: make(chan struct{}, 1)}
	used := make(map[[32]byte]bool)
	for _, row := range enrolled {
		if row.ControlDigest == ([32]byte{}) || used[row.ControlDigest] {
			return nil, ErrInvalid
		}
		used[row.ControlDigest] = true
		workers = append(workers, row.Worker)
		e.credentials[row.Worker.ID] = row.ControlDigest
	}
	var err error
	e.registry, err = New(workers)
	if err != nil {
		return nil, err
	}
	return e, nil
}

// Changes is a coalesced dirty signal for ONE trusted event hub. That hub
// must independently filter snapshots per viewer. Never expose the raw list.
func (e *Endpoint) Changes() <-chan struct{} { return e.changes }
func (e *Endpoint) LiveWorkers() []Worker    { return e.registry.LiveWorkers() }
func (e *Endpoint) dirty() {
	select {
	case e.changes <- struct{}{}:
	default:
	}
}

// Offer queues a typed, opaque marker. This is not terminal authorization:
// the worker handler must check trusted identity and local NSS/PAM before a
// future data-plane implementation can act on any offer.
func (e *Endpoint) Offer(worker string, a Attachment) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	p := e.peers[worker]
	if p == nil {
		return ErrUnavailable
	}
	if len(p.queue) == cap(p.queue) {
		return ErrBusy
	}
	now := time.Now()
	for t, expiry := range p.awaiting {
		if !now.Before(expiry) {
			delete(p.awaiting, t)
		}
	}
	if len(p.awaiting) >= MaxPendingPerWorker {
		return ErrBusy
	}
	token, err := e.registry.Issue(p.control, a, now)
	if err != nil {
		return err
	}
	p.awaiting[token] = now.Add(AttachmentTTL)
	p.queue <- token
	return nil
}

func decodeToken(s string) ([]byte, bool) {
	if len(s) != 43 {
		return nil, false
	}
	b, err := base64.RawURLEncoding.Strict().DecodeString(s)
	return b, err == nil && len(b) == 32
}

func (e *Endpoint) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet || r.TLS == nil || r.URL.RawQuery != "" || len(r.Header.Values("Authorization")) != 1 ||
		len(r.Header.Values("X-WebMux-Worker")) != 1 || r.Header.Get("Origin") != "" {
		http.Error(w, "worker authentication required", http.StatusUnauthorized)
		return
	}
	id := r.Header.Get("X-WebMux-Worker")
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	token, valid := decodeToken(raw)
	expected, known := e.credentials[id]
	actual := sha256.Sum256(token)
	if !ok || !valid || !known || subtle.ConstantTimeCompare(actual[:], expected[:]) != 1 {
		http.Error(w, "worker authentication required", http.StatusUnauthorized)
		return
	}
	// Reserve before Upgrade: one socket per node, including handshakes.
	e.mu.Lock()
	if e.reserved[id] {
		e.mu.Unlock()
		http.Error(w, "worker connection unavailable", http.StatusConflict)
		return
	}
	e.reserved[id] = true
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		delete(e.reserved, id)
		e.mu.Unlock()
	}()
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer func() { _ = conn.CloseNow() }()
	conn.SetReadLimit(messageLimit)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	first, err := readBounded(ctx, conn, ioLimit)
	if err != nil || first != (wire{Version: 1, Kind: "register"}) {
		return
	}
	e.mu.Lock()
	generation, err := e.registry.Connect(id)
	if err != nil {
		e.mu.Unlock()
		return
	}
	p := &peer{control: generation, queue: make(chan string, MaxPendingPerWorker), awaiting: make(map[string]time.Time)}
	e.peers[id] = p
	e.dirty()
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.peers[id] == p {
			delete(e.peers, id)
			e.registry.Disconnect(generation)
			e.dirty()
		}
	}()
	if send(ctx, conn, wire{Version: 1, Kind: "registered"}) != nil {
		return
	}
	go func() {
		defer cancel()
		for {
			m, err := readBounded(ctx, conn, 0)
			if err != nil {
				return
			}
			if _, ok := decodeToken(m.Token); m.Kind != "ack" || !ok {
				return
			}
			e.mu.Lock()
			_, ok := p.awaiting[m.Token]
			delete(p.awaiting, m.Token)
			e.mu.Unlock()
			if !ok {
				return
			}
		}
	}()
	ticker := time.NewTicker(heartbeat + jitter(4*time.Second))
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case token := <-p.queue:
			e.mu.Lock()
			expiry := p.awaiting[token]
			e.mu.Unlock()
			if time.Now().Before(expiry) && send(ctx, conn, wire{Version: 1, Kind: "open_terminal_stream", Token: token}) != nil {
				return
			}
		case <-ticker.C:
			pingCtx, stop := context.WithTimeout(ctx, ioLimit)
			err := conn.Ping(pingCtx)
			stop()
			if err != nil {
				return
			}
		}
	}
}

func readBounded(ctx context.Context, c *websocket.Conn, timeout time.Duration) (wire, error) {
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	typ, reader, err := c.Reader(ctx)
	if err != nil {
		return wire{}, err
	}
	if typ != websocket.MessageText {
		return wire{}, ErrInvalid
	}
	dec := json.NewDecoder(io.LimitReader(reader, messageLimit+1))
	var m wire
	// A fixed member set; reject duplicate members as well as unknown ones.
	first, err := dec.Token()
	if err != nil || first != json.Delim('{') {
		return wire{}, ErrInvalid
	}
	seen := make(map[string]bool, 3)
	for dec.More() {
		key, err := dec.Token()
		name, ok := key.(string)
		if err != nil || !ok || seen[name] {
			return wire{}, ErrInvalid
		}
		seen[name] = true
		switch name {
		case "v":
			err = dec.Decode(&m.Version)
		case "kind":
			err = dec.Decode(&m.Kind)
		case "token":
			err = dec.Decode(&m.Token)
		default:
			return wire{}, ErrInvalid
		}
		if err != nil {
			return wire{}, ErrInvalid
		}
	}
	if last, err := dec.Token(); err != nil || last != json.Delim('}') {
		return wire{}, ErrInvalid
	}
	if _, err := dec.Token(); err != io.EOF || m.Version != 1 || m.Kind == "" {
		return wire{}, ErrInvalid
	}
	return m, nil
}

func send(ctx context.Context, c *websocket.Conn, m wire) error {
	ctx, cancel := context.WithTimeout(ctx, ioLimit)
	defer cancel()
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return c.Write(ctx, websocket.MessageText, b)
}

func jitter(max time.Duration) time.Duration {
	if max <= 0 {
		return 0
	}
	var b [2]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0
	}
	return max * time.Duration(uint16(b[0])<<8|uint16(b[1])) / 65536
}

type WorkerControl struct {
	URL        string
	ID         string
	Credential string
}

func (w WorkerControl) validate() error {
	u, err := url.Parse(w.URL)
	if err != nil || u.Scheme != "wss" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		u.Path == "" || u.Path == "/" || !identifier.MatchString(w.ID) {
		return ErrInvalid
	}
	if _, ok := decodeToken(w.Credential); !ok {
		return ErrInvalid
	}
	return nil
}

// Run is a cancellable reconnecting outbound control channel. A successful
// tryOffer only acknowledges receipt into a bounded worker-local queue; it
// MUST be nonblocking and MUST NOT be treated as access approval. A nil
// callback refuses offers.
func (w WorkerControl) Run(ctx context.Context, tryOffer func(string) bool) error {
	if err := w.validate(); err != nil {
		return err
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return w.run(ctx, client, tryOffer)
}

func (w WorkerControl) run(ctx context.Context, client *http.Client, tryOffer func(string) bool) error {
	delay := time.Second
	for ctx.Err() == nil {
		registered := false
		_ = w.onceRegistered(ctx, client, tryOffer, func() { registered = true })
		if registered {
			delay = time.Second
		}
		timer := time.NewTimer(delay + jitter(delay/2))
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
		delay = min(delay*2, 30*time.Second)
	}
	return ctx.Err()
}

func (w WorkerControl) once(ctx context.Context, client *http.Client, tryOffer func(string) bool) error {
	return w.onceRegistered(ctx, client, tryOffer, nil)
}

func (w WorkerControl) onceRegistered(ctx context.Context, client *http.Client, tryOffer func(string) bool, registered func()) error {
	dctx, stop := context.WithTimeout(ctx, ioLimit)
	header := make(http.Header)
	header.Set("Authorization", "Bearer "+w.Credential)
	header.Set("X-WebMux-Worker", w.ID)
	c, _, err := websocket.Dial(dctx, w.URL, &websocket.DialOptions{HTTPClient: client, HTTPHeader: header})
	stop()
	if err != nil {
		return err
	}
	defer func() { _ = c.CloseNow() }()
	c.SetReadLimit(messageLimit)
	if err := send(ctx, c, wire{Version: 1, Kind: "register"}); err != nil {
		return err
	}
	m, err := readBounded(ctx, c, ioLimit)
	if err != nil || m != (wire{Version: 1, Kind: "registered"}) {
		return ErrInvalid
	}
	if registered != nil {
		registered()
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		ticker := time.NewTicker(heartbeat + jitter(4*time.Second))
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				pingCtx, stop := context.WithTimeout(ctx, ioLimit)
				err := c.Ping(pingCtx)
				stop()
				if err != nil {
					cancel()
					return
				}
			}
		}
	}()
	for {
		m, err := readBounded(ctx, c, 0)
		if err != nil {
			return err
		}
		if _, ok := decodeToken(m.Token); !ok || m.Kind != "open_terminal_stream" {
			return ErrInvalid
		}
		if tryOffer != nil && tryOffer(m.Token) {
			if err := send(ctx, c, wire{Version: 1, Kind: "ack", Token: m.Token}); err != nil {
				return err
			}
		}
	}
}
