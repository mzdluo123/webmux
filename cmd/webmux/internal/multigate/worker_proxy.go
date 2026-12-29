//go:build linux || windows

package multigate

import (
	"context"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"github.com/rainchan/webmux/internal/webbase"
)

// WorkerProvider opens an authorized connection to a local or Fleet worker.
type WorkerProvider func(context.Context) (net.Conn, error)

func proxyWorker(w http.ResponseWriter, r *http.Request, host string, base webbase.Prefix, version func(http.Header), dial WorkerProvider) {
	if r.Method == http.MethodPost && (r.URL.Path == "/api/uploads" || strings.HasSuffix(r.URL.Path, "/upload")) {
		controller := http.NewResponseController(w)
		_ = controller.SetReadDeadline(time.Now().Add(5 * time.Minute))
		defer func() { _ = controller.SetReadDeadline(time.Time{}) }()
	}
	headerTimeout := 10 * time.Second
	if strings.HasSuffix(r.URL.Path, "/code/archive") {
		headerTimeout = 5 * time.Minute
	}
	tr := &http.Transport{DialContext: func(c context.Context, _, _ string) (net.Conn, error) { return dial(c) }, DisableKeepAlives: true, ResponseHeaderTimeout: headerTimeout}
	defer tr.CloseIdleConnections()
	p := httputil.ReverseProxy{
		Transport: tr,
		Rewrite: func(q *httputil.ProxyRequest) {
			q.SetURL(&url.URL{Scheme: "http", Host: host})
			proto := false
			for _, line := range q.Out.Header.Values("Sec-WebSocket-Protocol") {
				for _, value := range strings.Split(line, ",") {
					if strings.TrimSpace(value) == "webmux" {
						proto = true
					}
				}
			}
			for k := range q.Out.Header {
				low := strings.ToLower(k)
				if low == "cookie" || low == "authorization" || low == "sec-websocket-protocol" || strings.HasPrefix(low, "x-webmux-") || strings.HasPrefix(low, "x-forwarded-") || strings.HasPrefix(low, "x-auth-") {
					q.Out.Header.Del(k)
				}
			}
			if len(q.Out.Header.Values("Origin")) > 0 {
				q.Out.Header.Set("Origin", "https://"+host)
			}
			if base != "" {
				q.Out.Header.Set(webbase.WorkerHeader, string(base))
			}
			if proto {
				q.Out.Header.Set("Sec-WebSocket-Protocol", "webmux")
			}
		},
		ModifyResponse: func(res *http.Response) error {
			if version != nil {
				version(res.Header)
			}
			res.Header.Del("Set-Cookie")
			res.Header.Del("Clear-Site-Data")
			res.Header.Del("Service-Worker-Allowed")
			for name := range res.Header {
				if strings.HasPrefix(strings.ToLower(name), "x-accel-") {
					res.Header.Del(name)
				}
			}
			res.Header.Set("Cache-Control", "no-store")
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "worker unavailable", http.StatusServiceUnavailable)
		},
	}
	p.ServeHTTP(w, r)
}
