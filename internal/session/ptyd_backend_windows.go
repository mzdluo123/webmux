//go:build windows

package session

import (
	"context"
	"errors"

	"github.com/rainchan/webmux/internal/ptyproto"
)

type ptydBackend struct {
	runBackend
}

func (*ptydBackend) startStream(uint64) error {
	return errors.New("pty sidecar unsupported on native windows")
}

func spawnSidecar(_ ptyproto.LaunchSpec, _, _ string) (*ptydBackend, ptyproto.WelcomeResp, error) {
	return nil, ptyproto.WelcomeResp{}, errors.New("pty sidecar unsupported on native windows")
}

func attachSidecar(_ context.Context, _, _ string, _ bool) (*ptydBackend, ptyproto.WelcomeResp, error) {
	return nil, ptyproto.WelcomeResp{}, errors.New("pty sidecar unsupported on native windows")
}

func (m *Manager) ReattachAll(_ context.Context) int { return 0 }
