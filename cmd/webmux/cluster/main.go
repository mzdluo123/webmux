//go:build linux || windows

// Command cluster serves an OIDC-authenticated server catalog and outbound-tunnel node proxy.
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"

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
	cfg, err := multigate.DecodeClusterConfig(f)
	_ = f.Close()
	if err != nil {
		log.Fatal(err)
	}

	cfg.Frontend = http.HandlerFunc(api.ServeFrontend)
	cfg.FrontendVersion = api.SetFrontendVersion

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := multigate.ServeCluster(ctx, cfg); err != nil && ctx.Err() == nil {
		log.Fatal(err)
	}
}
