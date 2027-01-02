//go:build linux || windows

// Command cluster serves an OIDC-authenticated server catalog and outbound-tunnel node proxy.
package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/rainchan/webmux/cmd/webmux/internal/multigate"
	"github.com/rainchan/webmux/internal/api"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: cluster CONFIG")
	}
	f, err := os.Open(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	var cfg multigate.ClusterConfig
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()
	if err = dec.Decode(&cfg); err != nil {
		_ = f.Close()
		log.Fatal(err)
	}
	_ = f.Close()

	if cfg.TunnelListen == "" && !cfg.ListenTLS {
		log.Fatal("cluster config requires TunnelListen or ListenTLS: true for outbound node WSS tunnels")
	}
	if cfg.Listen == "" {
		cfg.Listen = "127.0.0.1:18277"
	}
	addr, err := netip.ParseAddrPort(cfg.Listen)
	if err != nil || addr.Port() == 0 {
		log.Fatal("invalid Listen address")
	}
	if !cfg.ListenTLS && !addr.Addr().IsLoopback() {
		log.Fatal("expected loopback listener when ListenTLS is false")
	}
	if cfg.TunnelListen != "" {
		taddr, parseErr := netip.ParseAddrPort(cfg.TunnelListen)
		if parseErr != nil || taddr.Port() == 0 {
			log.Fatal("invalid TunnelListen address")
		}
	}

	cfg.Frontend = http.HandlerFunc(api.ServeFrontend)
	cfg.FrontendVersion = api.SetFrontendVersion

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cluster, err := multigate.NewClusterServer(ctx, cfg)
	if err != nil {
		log.Fatal(err)
	}

	var servers []*http.Server
	errCh := make(chan error, 2)
	startServer := func(srv *http.Server, ln net.Listener) {
		servers = append(servers, srv)
		go func() {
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
			log.Fatal(listenErr)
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
		log.Fatal(err)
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

	select {
	case <-ctx.Done():
	case serveErr := <-errCh:
		if serveErr != nil {
			stop()
			for _, srv := range servers {
				_ = srv.Close()
			}
			log.Fatal(serveErr)
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, srv := range servers {
		_ = srv.Shutdown(shutdownCtx)
	}
}
