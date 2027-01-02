package multiregistry

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/coder/websocket"
)

const (
	messageLimit = 512
	ioLimit      = 5 * time.Second
	heartbeat    = 20 * time.Second
)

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
	auth          map[string]workerAuth
	mu            sync.Mutex
	peers         map[string]*peer
	reserved      map[string]bool
	changes       chan struct{}
	presenceOwned bool
}

func NewEndpoint(enrolled []Enrollment) (*Endpoint, error) {
	workers, auth, err := validateEnrollments(enrolled)
	if err != nil {
		return nil, err
	}
	reg, err := New(workers)
	if err != nil {
		return nil, err
	}
	return &Endpoint{
		registry: reg,
		auth:     auth,
		peers:    make(map[string]*peer),
		reserved: make(map[string]bool),
		changes:  make(chan struct{}, 1),
	}, nil
}

// Changes is a coalesced dirty signal for ONE trusted event hub. That hub
// must independently filter snapshots per viewer. Never expose the raw list.
func (e *Endpoint) Changes() <-chan struct{} { return e.changes }
func (e *Endpoint) LiveWorkers() []Worker    { return e.registry.LiveWorkers() }
func (e *Endpoint) IsOnline(id string) bool {
	if e == nil || e.registry == nil {
		return false
	}
	return e.registry.Lookup(id) != nil
}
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

func (e *Endpoint) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	id, ok := e.authenticate(r)
	if !ok {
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
	URL         string
	ID          string
	Credential  string
	TLSConfig   *tls.Config
	DialAddress string
}

func (w WorkerControl) validate() error {
	u, err := url.Parse(w.URL)
	if err != nil || u.Scheme != "wss" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		u.Path == "" || u.Path == "/" || !identifier.MatchString(w.ID) {
		return ErrInvalid
	}
	hasCred := w.Credential != ""
	if hasCred {
		if _, ok := decodeToken(w.Credential); !ok {
			return ErrInvalid
		}
	}
	hasCert := w.TLSConfig != nil && (len(w.TLSConfig.Certificates) > 0 || w.TLSConfig.GetClientCertificate != nil)
	if !hasCred && !hasCert {
		return ErrInvalid
	}
	if w.DialAddress != "" {
		host, port, err := net.SplitHostPort(w.DialAddress)
		if err != nil || host == "" || port == "" {
			return ErrInvalid
		}
	}
	return nil
}

func (w WorkerControl) httpClient() (*http.Client, func()) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	var tlsCfg *tls.Config
	if w.TLSConfig != nil {
		tlsCfg = w.TLSConfig.Clone()
	} else {
		tlsCfg = &tls.Config{}
	}
	if tlsCfg.MinVersion < tls.VersionTLS12 {
		tlsCfg.MinVersion = tls.VersionTLS12
	}
	if w.DialAddress != "" {
		if tlsCfg.ServerName == "" {
			if u, err := url.Parse(w.URL); err == nil && u.Hostname() != "" {
				tlsCfg.ServerName = u.Hostname()
			}
		}
		dialer := &net.Dialer{
			Timeout:   30 * time.Second,
			KeepAlive: 30 * time.Second,
		}
		addr := w.DialAddress
		transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, addr)
		}
	}
	transport.TLSClientConfig = tlsCfg
	client := &http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return client, transport.CloseIdleConnections
}

// Run is a cancellable reconnecting outbound control channel. A successful
// tryOffer only acknowledges receipt into a bounded worker-local queue; it
// MUST be nonblocking and MUST NOT be treated as access approval. A nil
// callback refuses offers.
func (w WorkerControl) Run(ctx context.Context, tryOffer func(string) bool) error {
	if err := w.validate(); err != nil {
		return err
	}
	client, closeIdle := w.httpClient()
	defer closeIdle()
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
	if w.Credential != "" {
		header.Set("Authorization", "Bearer "+w.Credential)
	}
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
