//go:build linux || windows

package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
)

// singleWorkerProvider delivers authorized Fleet streams to one in-process
// HTTP worker without opening any listening TCP port or local socket.
type singleWorkerProvider struct {
	cfg   clusterNodeConfig
	conns chan net.Conn
	done  chan struct{}
	once  sync.Once
}

func (p *singleWorkerProvider) Addr() net.Addr {
	return &net.UnixAddr{Name: "webmux-fleet", Net: "unix"}
}

func (p *singleWorkerProvider) Close() error {
	p.once.Do(func() { close(p.done) })
	return nil
}

func (p *singleWorkerProvider) Accept() (net.Conn, error) {
	select {
	case <-p.done:
		return nil, net.ErrClosed
	case c := <-p.conns:
		return c, nil
	}
}

func (p *singleWorkerProvider) prepare(ctx context.Context, s multiregistry.DataSpec) (func(context.Context, *websocket.Conn) error, error) {
	if ctx.Err() != nil || s.Operation != multiregistry.WorkspaceOperation ||
		s.Worker != p.cfg.ID || s.Principal != p.cfg.Grant ||
		s.Terminal != "" || s.RunGeneration != "" || s.Offset != 0 ||
		!multiregistry.ValidSourceIP(s.SourceIP) {
		return nil, multiregistry.ErrAttachment
	}
	if s.Identity != nil {
		slog.Info("fleet workspace stream", "node", p.cfg.ID, "subject", s.Identity.Subject, "username", s.Identity.Username, "source_ip", s.SourceIP.String())
	}
	return func(ctx context.Context, ws *websocket.Conn) error {
		life, cancel := context.WithCancel(ctx)
		defer cancel()
		// net/http interrupts pending reads during WebSocket upgrades. A pipe
		// keeps those temporary deadlines local to the HTTP connection.
		worker, stream := net.Pipe()
		defer func() { _ = worker.Close(); _ = stream.Close() }()
		select {
		case <-p.done:
			return net.ErrClosed
		case <-life.Done():
			return life.Err()
		case p.conns <- worker:
		}
		tunnel := websocket.NetConn(life, ws, websocket.MessageBinary)
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, _ = io.Copy(stream, tunnel)
			_ = stream.Close()
		}()
		go func() {
			defer wg.Done()
			_, _ = io.Copy(tunnel, stream)
			_ = ws.Close(websocket.StatusNormalClosure, "")
			cancel()
		}()
		select {
		case <-p.done:
		case <-life.Done():
		}
		cancel()
		_ = stream.Close()
		_ = ws.CloseNow()
		wg.Wait()
		return life.Err()
	}, nil
}

func validateMultiUserStreamSpec(spec multiregistry.DataSpec, nodeID, grant string) bool {
	return spec.Operation == multiregistry.WorkspaceOperation &&
		spec.Worker == nodeID &&
		spec.Principal == grant &&
		spec.Terminal == "" &&
		spec.RunGeneration == "" &&
		spec.Offset == 0 &&
		spec.Identity != nil &&
		len(spec.Identity.Handle) == 43 &&
		spec.Identity.Subject != "" &&
		(spec.Identity.Username != "" || strings.HasPrefix(spec.Identity.Subject, "local:")) &&
		multiregistry.ValidSourceIP(spec.SourceIP)
}

func bridgeClusterTunnelConn(ctx context.Context, ws *websocket.Conn, serve func(context.Context, net.Conn) error) error {
	life, cancel := context.WithCancel(ctx)
	defer cancel()
	workerEnd, streamEnd := net.Pipe()
	defer func() {
		_ = workerEnd.Close()
		_ = streamEnd.Close()
	}()
	tunnel := websocket.NetConn(life, ws, websocket.MessageBinary)
	txDone := make(chan struct{})
	rxDone := make(chan struct{})
	go func() {
		defer close(rxDone)
		_, _ = io.Copy(streamEnd, tunnel)
		_ = streamEnd.Close()
	}()
	go func() {
		defer close(txDone)
		_, _ = io.Copy(tunnel, streamEnd)
		_ = ws.Close(websocket.StatusNormalClosure, "")
	}()
	serveErr := serve(life, workerEnd)
	_ = workerEnd.Close()
	select {
	case <-txDone:
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
	}
	cancel()
	_ = streamEnd.Close()
	_ = ws.CloseNow()
	<-txDone
	<-rxDone
	if serveErr != nil {
		return serveErr
	}
	return ctx.Err()
}
