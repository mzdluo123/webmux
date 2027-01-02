//go:build linux || windows

package multigate

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"time"
)

// ValidateClusterListenConfig normalizes and validates Listen, ListenTLS, and
// TunnelListen addresses on a ClusterConfig before opening listeners.
func ValidateClusterListenConfig(cfg *ClusterConfig) error {
	if cfg == nil {
		return errors.New("cluster config is nil")
	}
	if cfg.TunnelListen == "" && !cfg.ListenTLS {
		return errors.New("cluster config requires TunnelListen or ListenTLS: true for outbound node WSS tunnels")
	}
	if cfg.Listen == "" {
		cfg.Listen = "127.0.0.1:18277"
	}
	addr, err := netip.ParseAddrPort(cfg.Listen)
	if err != nil || addr.Port() == 0 {
		return errors.New("invalid Listen address")
	}
	if !cfg.ListenTLS && !addr.Addr().IsLoopback() {
		return errors.New("expected loopback listener when ListenTLS is false")
	}
	if cfg.TunnelListen != "" {
		taddr, parseErr := netip.ParseAddrPort(cfg.TunnelListen)
		if parseErr != nil || taddr.Port() == 0 {
			return errors.New("invalid TunnelListen address")
		}
	}
	return nil
}

// DecodeClusterConfig strictly decodes a ClusterConfig JSON stream and validates
// its listen and tunnel addresses.
func DecodeClusterConfig(r io.Reader) (ClusterConfig, error) {
	var cfg ClusterConfig
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return ClusterConfig{}, err
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return ClusterConfig{}, errors.New("unexpected trailing data in cluster config")
	}
	if err := ValidateClusterListenConfig(&cfg); err != nil {
		return ClusterConfig{}, err
	}
	return cfg, nil
}

// ServeCluster builds a ClusterServer and runs its main HTTP/HTTPS listener and
// optional dedicated TLS tunnel listener until ctx is canceled or a listener fails.
func ServeCluster(ctx context.Context, cfg ClusterConfig) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ValidateClusterListenConfig(&cfg); err != nil {
		return err
	}
	cluster, err := NewClusterServer(ctx, cfg)
	if err != nil {
		return err
	}

	var (
		servers []*http.Server
		wg      sync.WaitGroup
	)
	errCh := make(chan error, 2)
	startServer := func(srv *http.Server, ln net.Listener) {
		servers = append(servers, srv)
		wg.Add(1)
		go func() {
			defer wg.Done()
			serveErr := srv.Serve(ln)
			if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
				errCh <- serveErr
				return
			}
			errCh <- nil
		}()
	}

	if cfg.TunnelListen != "" {
		tl, listenErr := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.TunnelListen)
		if listenErr != nil {
			return listenErr
		}
		tunnelSrv := &http.Server{
			Addr:              cfg.TunnelListen,
			Handler:           cluster.Tunnel,
			ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout:       90 * time.Second,
			MaxHeaderBytes:    65536,
			BaseContext:       func(net.Listener) context.Context { return ctx },
		}
		startServer(tunnelSrv, tls.NewListener(tl, cluster.TunnelTLS))
	}

	bl, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.Listen)
	if err != nil {
		for _, srv := range servers {
			_ = srv.Close()
		}
		wg.Wait()
		return err
	}
	browserHandler := cluster.Browser
	if cfg.ListenTLS {
		browserHandler = cluster.Combined
	}
	mainSrv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           browserHandler,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    65536,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	if cfg.ListenTLS {
		bl = tls.NewListener(bl, cluster.TunnelTLS)
	}
	startServer(mainSrv, bl)
	slog.Info("fleet cluster controller listening", "listen", cfg.Listen, "tunnel_listen", cfg.TunnelListen, "listen_tls", cfg.ListenTLS)

	var runErr error
	select {
	case <-ctx.Done():
	case serveErr := <-errCh:
		runErr = serveErr
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, srv := range servers {
		if shutErr := srv.Shutdown(shutdownCtx); shutErr != nil {
			_ = srv.Close()
		}
	}
	wg.Wait()
	return runErr
}
