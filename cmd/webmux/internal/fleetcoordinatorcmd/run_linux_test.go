//go:build linux

package fleetcoordinatorcmd

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCoordinatorConfigRequiresExplicitCanonicalListen(t *testing.T) {
	const valid = `{"enabled":true,"listen":"127.0.0.1:9443","cert_file":"/etc/test.crt","key_file":"/etc/test.key","client_secret_file":"/etc/oidc","nodes":[{}],"rules":[{}]}`
	if _, addr, e := parseSettings([]byte(valid)); e != nil || addr.String() != "127.0.0.1:9443" {
		t.Fatal("configured listener rejected")
	}
	for _, bad := range []string{
		strings.Replace(valid, "true", "false", 1), strings.Replace(valid, "127.0.0.1:9443", "localhost:9443", 1),
		strings.Replace(valid, "127.0.0.1:9443", "127.0.0.1:0", 1), strings.Replace(valid, "/etc/test.key", "relative.key", 1),
		strings.Replace(valid, `"nodes":[{}]`, `"nodes":[]`, 1), strings.Replace(valid, `"rules":[{}]`, `"rules":[]`, 1),
		strings.TrimSuffix(valid, "}") + `,"forward":true}`,
	} {
		if _, _, e := parseSettings([]byte(bad)); e == nil {
			t.Fatalf("accepted unconfigured input: %s", bad)
		}
	}
	if code := Run(context.Background(), nil, io.Discard, nil); code != 2 {
		t.Fatalf("implicit startup code %d", code)
	}
}

func TestCoordinatorTLSListenerShutdown(t *testing.T) {
	fixture := httptest.NewTLSServer(http.NotFoundHandler())
	cert := fixture.TLS.Certificates[0]
	trust := fixture.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	fixture.Close()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- serveTLS(ctx, l, cert, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.TLS == nil || r.TLS.Version != tls.VersionTLS13 || r.URL.Path != "/lab/" {
				t.Error("configured TLS/prefix contract not honored")
			}
			w.WriteHeader(http.StatusNoContent)
		}))
	}()
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: trust, MinVersion: tls.VersionTLS13}}, Timeout: 2 * time.Second}
	res, err := client.Get("https://" + l.Addr().String() + "/lab/")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("TLS reply %d", res.StatusCode)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("listener did not close on shutdown")
	}
}
