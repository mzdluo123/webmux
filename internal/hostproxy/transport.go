package hostproxy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/coder/websocket"

	"github.com/rainchan/webmux/internal/contract"
)

func newLoopbackClient() *http.Client {
	return &http.Client{
		Transport:     newLoopbackTransport(),
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// newLoopbackTransport dials only verified loopback IP addresses and ignores
// environment HTTP proxy settings. Even when a host is configured with
// "localhost", DialContext verifies the resolved IP is loopback before dialing.
func newLoopbackTransport() *http.Transport {
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	return &http.Transport{
		Proxy:               nil,
		DialContext:         loopbackDialContext(dialer),
		MaxIdleConnsPerHost: 16,
		IdleConnTimeout:     30 * time.Second,
	}
}

func loopbackDialContext(dialer *net.Dialer) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		if ip := net.ParseIP(host); ip != nil {
			if !ip.IsLoopback() {
				return nil, fmt.Errorf("non-loopback target blocked")
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		}
		addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		if len(addrs) == 0 {
			return nil, fmt.Errorf("loopback host resolved to no addresses")
		}
		for _, candidate := range addrs {
			if !candidate.IP.IsLoopback() {
				return nil, fmt.Errorf("non-loopback address resolved for loopback host")
			}
		}
		var lastErr error
		for _, candidate := range addrs {
			conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(candidate.IP.String(), port))
			if dialErr == nil {
				return conn, nil
			}
			lastErr = dialErr
		}
		return nil, lastErr
	}
}

// safeWatcherError converts low-level dial/stream failures into bounded,
// client-safe messages without exposing internal loopback IP addresses or ports.
func safeWatcherError(err error) string {
	if err == nil {
		return ""
	}
	var closeErr websocket.CloseError
	if errors.As(err, &closeErr) {
		return "stream closed"
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err):
		return "connection timed out"
	case errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF):
		return "connection closed"
	}
	msg := err.Error()
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "connection refused"):
		return "connection refused"
	case strings.Contains(msg, "status code 401") || strings.Contains(msg, "401 Unauthorized"):
		return "authentication failed"
	case strings.Contains(msg, "status code 403") || strings.Contains(msg, "403 Forbidden"):
		return "origin rejected"
	default:
		return "host unreachable"
	}
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func cloneHostSummary(s contract.HostSummary) contract.HostSummary {
	if len(s.Capabilities) > 0 {
		s.Capabilities = slices.Clone(s.Capabilities)
	}
	return s
}

func hostSummaryEqual(a, b contract.HostSummary) bool {
	return a.ID == b.ID &&
		a.Name == b.Name &&
		a.Platform == b.Platform &&
		a.Distro == b.Distro &&
		a.BaseURL == b.BaseURL &&
		a.Local == b.Local &&
		a.Online == b.Online &&
		a.SessionCount == b.SessionCount &&
		a.AttentionCount == b.AttentionCount &&
		a.Error == b.Error &&
		slices.Equal(a.Capabilities, b.Capabilities)
}

func enabledFeatureIDs(caps contract.Capabilities) []string {
	var ids []string
	for _, f := range caps.Features {
		if f.Enabled && (f.Status == "" || f.Status == "ready") && f.ID != "" {
			ids = append(ids, f.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}
