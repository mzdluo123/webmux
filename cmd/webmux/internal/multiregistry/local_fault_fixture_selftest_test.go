package multiregistry

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLocalFaultProxyOpaqueTLS(t *testing.T) {
	var handled struct {
		sync.Mutex
		count int
	}
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		handled.Lock()
		handled.count++
		handled.Unlock()
		_, _ = io.WriteString(w, "hello")
	}))
	defer target.Close()
	addr := netip.MustParseAddrPort(strings.TrimPrefix(target.URL, "https://"))
	p := newLocalFaultProxy(t, addr)
	defer p.Close()
	client := target.Client()
	ping := func() error {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+p.Addr(), nil)
		if err != nil {
			return err
		}
		res, err := client.Do(req)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		_, err = io.Copy(io.Discard, res.Body)
		return err
	}
	if err := ping(); err != nil {
		t.Fatal(err)
	}
	p.Set(faultBlackhole)
	if err := ping(); err == nil {
		t.Fatal("blackhole passed application payload")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := p.Await(ctx, func(o faultObservation) bool { return o.DroppedToBackend > 0 }); err != nil {
		t.Fatal(err)
	}
	p.Set(faultReject)
	if err := ping(); err == nil {
		t.Fatal("reject passed")
	}
	p.Set(faultForward)
	if err := ping(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 8; i++ {
		p.Set(faultReject)
		if err := ping(); err == nil {
			t.Fatal("flap: reject passed", i)
		}
		p.Set(faultForward)
		if err := ping(); err != nil {
			t.Fatal("flap: fresh TLS failed", i, err)
		}
	}
	handled.Lock()
	defer handled.Unlock()
	if handled.count != 10 {
		t.Fatal(handled.count)
	}
}

func TestLocalFaultProxyLoopbackAndAsymmetric(t *testing.T) {
	for _, addr := range []string{"0.0.0.0:80", "192.0.2.42:80", "127.0.0.1:0", "[::]:80"} {
		if p, err := startLocalFaultProxy(netip.MustParseAddrPort(addr)); err == nil {
			p.Close()
			t.Fatal(addr)
		}
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	seen := make(chan string, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		var b [1]byte
		if _, err = io.ReadFull(c, b[:]); err == nil {
			seen <- string(b[:])
			_, _ = c.Write([]byte("b"))
		}
	}()
	p := newLocalFaultProxy(t, netip.MustParseAddrPort(l.Addr().String()))
	defer p.Close()
	p.Set(faultDropToClient)
	c, err := net.DialTimeout("tcp", p.Addr(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Write([]byte("a")); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	select {
	case got := <-seen:
		if got != "a" {
			t.Fatal(got)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := p.Await(ctx, func(o faultObservation) bool { return o.DroppedToClient == 1 }); err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	var b [1]byte
	_, err = c.Read(b[:])
	if timeout, ok := err.(net.Error); !ok || !timeout.Timeout() {
		t.Fatalf("blackhole emitted a FIN or data: %v", err)
	}
}
