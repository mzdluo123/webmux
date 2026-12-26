//go:build linux

package multigate

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestLazyOIDCBackoffAndRecovery(t *testing.T) {
	now := time.Unix(1000, 0)
	attempts := 0
	expected := User{UID: 1001, GID: 2001, Name: "alice"}
	o := &lazyOIDC{now: func() time.Time { return now }, discover: func() (OIDC, error) {
		attempts++
		if attempts <= 6 {
			return nil, errors.New("fixture provider unavailable")
		}
		return fakeOIDC{expected}, nil
	}}
	req := httptest.NewRequest(http.MethodGet, fixtureOrigin+mount+"/oidc", nil)
	if _, err := o.Finish(httptest.NewRecorder(), req); !errors.Is(err, errOIDCUnavailable) || attempts != 0 {
		t.Fatal("callback without a ready provider must not start discovery")
	}
	for _, seconds := range []int{2, 4, 8, 16, 30, 30} {
		w := httptest.NewRecorder()
		o.Begin(w, req)
		if w.Code != http.StatusServiceUnavailable || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("unavailable OIDC status %d", w.Code)
		}
		before := attempts
		now = now.Add(time.Duration(seconds)*time.Second - time.Nanosecond)
		o.Begin(httptest.NewRecorder(), req)
		if attempts != before {
			t.Fatal("discovery retried before its backoff")
		}
		now = now.Add(time.Nanosecond)
	}
	o.Begin(httptest.NewRecorder(), req)
	if u, err := o.Finish(httptest.NewRecorder(), req); u != expected || err != nil || attempts != 7 {
		t.Fatalf("recovery failed: attempts=%d user=%v error=%v", attempts, u, err)
	}
	o.Begin(httptest.NewRecorder(), req)
	if attempts != 7 {
		t.Fatal("rediscovered an already ready provider")
	}
}

func TestLazyOIDCConcurrentStartDoesNotWait(t *testing.T) {
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	o := &lazyOIDC{now: time.Now, discover: func() (OIDC, error) {
		close(started)
		<-release
		return nil, errors.New("fixture provider unavailable")
	}}
	req := httptest.NewRequest(http.MethodGet, fixtureOrigin+mount+"/oidc", nil)
	defer func() {
		close(release)
		<-done
	}()
	go func() {
		defer close(done)
		o.Begin(httptest.NewRecorder(), req)
	}()
	<-started
	reply := make(chan int, 1)
	go func() {
		w := httptest.NewRecorder()
		o.Begin(w, req)
		reply <- w.Code
	}()
	select {
	case code := <-reply:
		if code != http.StatusServiceUnavailable {
			t.Fatalf("concurrent request status %d", code)
		}
	case <-time.After(time.Second):
		t.Fatal("concurrent request waited for provider discovery")
	}
}

func TestOIDCOutageDoesNotChangeConfiguredPasswordMode(t *testing.T) {
	for _, password := range []bool{false, true} {
		name := "only-SSO"
		want := http.StatusNotFound
		if password {
			name = "mixed"
			want = http.StatusSeeOther
		}
		t.Run(name, func(t *testing.T) {
			g, _ := gatewayFixture(t, password)
			now, attempts := time.Unix(1000, 0), 0
			g.opt.OIDC = &lazyOIDC{now: func() time.Time { return now }, discover: func() (OIDC, error) {
				attempts++
				if attempts == 1 {
					return nil, errors.New("fixture provider unavailable")
				}
				return fakeOIDC{}, nil
			}}
			const addr = "192.0.2.1:4321"
			for _, status := range []int{http.StatusServiceUnavailable, http.StatusFound} {
				sso := request(g, http.MethodGet, mount+"/oidc", "", "", addr, nil)
				if sso.Code != status {
					t.Fatalf("OIDC availability status %d; want %d", sso.Code, status)
				}
				login := request(g, http.MethodPost, mount+"/password", "username=alice&password=fixture", fixtureOrigin, addr, nil)
				if login.Code != want {
					t.Fatalf("password mode changed: status %d; want %d", login.Code, want)
				}
				now = now.Add(discoveryMinBackoff)
			}
		})
	}
}

func TestLazyOIDCRejectsInvalidLocalConfig(t *testing.T) {
	if _, err := NewLazyOIDC(context.Background(), OIDCOptions{}); err == nil {
		t.Fatal("bad local configuration must fail before serving")
	}
}
