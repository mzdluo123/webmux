package multigate

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"maps"
	"mime"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

type clusterLabel struct {
	Label       string `json:"label"`
	Tags        string `json:"tags"`
	Description string `json:"description"`
}

func (c *clusterState) sample(ctx context.Context, n *clusterNode, cfg *tls.Config, addr string) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		probe, cancel := context.WithTimeout(ctx, 4*time.Second)
		dial := tls.Dialer{Config: cfg}
		conn, e := dial.DialContext(probe, "tcp", addr)
		if e == nil {
			_ = conn.Close()
		}
		cancel()
		n.online.Store(e == nil)
		c.catalog.Lock()
		n.samples = append(n.samples, n.active.Load())
		if len(n.samples) > 60 {
			n.samples = n.samples[1:]
		}
		c.catalog.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
func (c *clusterSite) reply(w http.ResponseWriter, status int, data map[string]any) {
	if data == nil {
		data = map[string]any{}
	}
	data["provider"] = c.provider
	data["profile"] = c.profile
	data["login"] = c.login.base.URL("/")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
func (c *clusterSite) list(w http.ResponseWriter, r *http.Request, s *clusterLogin, tail string) {
	s.mu.Lock()
	admin, allowed := s.admin, s.allowed
	s.mu.Unlock()
	if r.Method == "GET" && tail == "servers" {
		keys := []string{}
		for slug, n := range c.nodes {
			if allowed[n.resource] {
				keys = append(keys, slug)
			}
		}
		sort.Strings(keys)
		rows := []any{}
		c.catalog.Lock()
		for _, slug := range keys {
			n := c.nodes[slug]
			v, ok := c.labels[slug]
			if !ok {
				v.Label = strings.ToUpper(slug)
			}
			rows = append(rows, map[string]any{"slug": slug, "online": n.online.Load(), "label": v.Label, "tags": v.Tags, "description": v.Description, "samples": append([]int32{}, n.samples...)})
		}
		c.catalog.Unlock()
		c.reply(w, http.StatusOK, map[string]any{"servers": rows, "admin": admin})
		return
	}
	slug := strings.TrimPrefix(tail, "servers/")
	n := c.nodes[slug]
	if !admin || r.Method != "PUT" || tail != "servers/"+slug || n == nil || !allowed[n.resource] {
		c.reply(w, http.StatusForbidden, nil)
		return
	}
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	var label clusterLabel
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
	if media != "application/json" || err != nil || json.Unmarshal(b, &label) != nil || strings.TrimSpace(label.Label) == "" || utf8.RuneCountInString(label.Label) > 48 || utf8.RuneCountInString(label.Tags) > 96 || utf8.RuneCountInString(label.Description) > 240 {
		c.reply(w, http.StatusBadRequest, nil)
		return
	}
	c.catalog.Lock()
	defer c.catalog.Unlock()
	next := maps.Clone(c.labels)
	next[slug] = label
	b, _ = json.Marshal(next)
	tmp := c.cfg.Labels + ".tmp"
	if os.WriteFile(tmp, b, 0600) != nil || os.Rename(tmp, c.cfg.Labels) != nil {
		c.reply(w, http.StatusInternalServerError, nil)
		return
	}
	c.labels = next
	c.reply(w, http.StatusOK, nil)
}
