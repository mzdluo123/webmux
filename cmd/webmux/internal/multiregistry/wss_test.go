package multiregistry

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func enrolled(t *testing.T) (*Endpoint, string) {
	t.Helper()
	raw := bytes.Repeat([]byte{42}, 32)
	token := base64.RawURLEncoding.EncodeToString(raw)
	e, err := NewEndpoint([]Enrollment{{Worker: Worker{ID: "node-one", Label: "Node One"}, ControlDigest: sha256.Sum256(raw)}})
	if err != nil {
		t.Fatal(err)
	}
	return e, token
}

func waitDirty(t *testing.T, e *Endpoint) {
	t.Helper()
	select {
	case <-e.Changes():
	case <-time.After(5 * time.Second):
		t.Fatal("no dirty signal")
	}
}

func TestWSSPrivateLifecycle(t *testing.T) {
	e, key := enrolled(t)
	server := httptest.NewTLSServer(e)
	defer server.Close()
	w := WorkerControl{URL: "wss" + strings.TrimPrefix(server.URL, "https") + "/worker", ID: "node-one", Credential: key}
	if err := w.validate(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	challenge := make(chan string, 1)
	finished := make(chan error, 1)
	go func() {
		finished <- w.once(ctx, server.Client(), func(token string) bool {
			select {
			case challenge <- token:
				return true
			default:
				return false
			}
		})
	}()
	waitDirty(t, e)
	if nodes := e.LiveWorkers(); len(nodes) != 1 || nodes[0].ID != "node-one" {
		t.Fatal(nodes)
	}
	if err := e.Offer("node-one", Attachment{Session: "s", Request: "req"}); err != nil {
		t.Fatal(err)
	}
	select {
	case tkn := <-challenge:
		if len(tkn) != 43 {
			t.Fatal("invalid token")
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	cancel()
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("worker reader leaked")
	}
	waitDirty(t, e)
	if len(e.LiveWorkers()) != 0 {
		t.Fatal("disconnected node retained")
	}
	if err := e.Offer("node-one", Attachment{Session: "s", Request: "req"}); err != ErrUnavailable {
		t.Fatal(err)
	}
}

func TestWSSFailClosed(t *testing.T) {
	e, key := enrolled(t)
	for _, test := range []struct {
		name, id, key string
		tls           bool
	}{
		{"plain", "node-one", key, false},
		{"bad-id", "node-two", key, true},
		{"bad-secret", "node-one", strings.Repeat("A", 43), true},
	} {
		t.Run(test.name, func(t *testing.T) {
			scheme := "http"
			if test.tls {
				scheme = "https"
			}
			req := httptest.NewRequest("GET", scheme+"://fleet.test/worker", nil)
			req.Header.Set("Authorization", "Bearer "+test.key)
			req.Header.Set("X-WebMux-Worker", test.id)
			res := httptest.NewRecorder()
			e.ServeHTTP(res, req)
			if res.Code != http.StatusUnauthorized {
				t.Fatal(res.Code)
			}
		})
	}
	if len(e.LiveWorkers()) != 0 {
		t.Fatal("unauthenticated enrollment")
	}
	server := httptest.NewTLSServer(e)
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// Normal verified HTTPS must reject this synthetic server's untrusted CA.
	w := WorkerControl{URL: "wss" + strings.TrimPrefix(server.URL, "https") + "/worker", ID: "node-one", Credential: key}
	if err := w.once(ctx, http.DefaultClient, nil); err == nil {
		t.Fatal("untrusted certificate accepted")
	}
	header := make(http.Header)
	header.Set("Authorization", "Bearer "+key)
	header.Set("X-WebMux-Worker", "node-one")
	c, _, err := websocket.Dial(ctx, w.URL, &websocket.DialOptions{HTTPClient: server.Client(), HTTPHeader: header})
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	if err := c.Write(ctx, websocket.MessageText, []byte(`{"v":1,"kind":"register","kind":"register"}`)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Read(ctx); err == nil {
		t.Fatal("duplicate member accepted")
	}
	if ctx.Err() != nil {
		t.Fatal("invalid register was not promptly rejected")
	}
	if len(e.LiveWorkers()) != 0 {
		t.Fatal("invalid register published")
	}
}
