// Command cluster serves an OIDC-authenticated server catalog and node proxy.
package main

import (
	"context"
	"encoding/json"
	"github.com/rainchan/webmux/cmd/webmux/internal/multigate"
	"log"
	"net/http"
	"net/netip"
	"os"
	"time"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: cluster CONFIG")
	}
	f, e := os.Open(os.Args[1])
	if e != nil {
		log.Fatal(e)
	}
	var cfg multigate.ClusterConfig
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()
	if e = dec.Decode(&cfg); e != nil {
		log.Fatal(e)
	}
	_ = f.Close()
	h, e := multigate.NewCluster(context.Background(), cfg)
	if e != nil {
		log.Fatal(e)
	}
	if cfg.Listen == "" {
		cfg.Listen = "127.0.0.1:18277"
	}
	addr, err := netip.ParseAddrPort(cfg.Listen)
	if err != nil || !addr.Addr().IsLoopback() || addr.Port() == 0 {
		log.Fatal("expected loopback listener")
	}
	srv := http.Server{Addr: cfg.Listen, Handler: h, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 90 * time.Second, MaxHeaderBytes: 65536}
	log.Fatal(srv.ListenAndServe())
}
