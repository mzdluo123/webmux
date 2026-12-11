package tray

import (
	"sync"

	"github.com/rainchan/webmux/internal/localclient"
)

// localClientHolder manages lazy creation and retirement of one local API client.
type localClientHolder struct {
	mu     sync.Mutex
	closed bool
	client *localclient.Client
}

func (h *localClientHolder) get(dial func() localclient.Dialer) *localclient.Client {
	h.mu.Lock()
	if h.client != nil {
		c := h.client
		h.mu.Unlock()
		return c
	}
	closed := h.closed
	h.mu.Unlock()
	c := localclient.New(dial())
	if closed {
		c.Retire()
		return c
	}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		c.Retire()
		return c
	}
	if h.client != nil {
		existing := h.client
		h.mu.Unlock()
		c.Retire()
		return existing
	}
	h.client = c
	h.mu.Unlock()
	return c
}

func (h *localClientHolder) reset() {
	h.mu.Lock()
	c := h.client
	h.mu.Unlock()
	if c != nil {
		c.Close()
	}
}

func (h *localClientHolder) close() {
	h.mu.Lock()
	h.closed = true
	c := h.client
	h.mu.Unlock()
	if c != nil {
		c.Retire()
	}
}
