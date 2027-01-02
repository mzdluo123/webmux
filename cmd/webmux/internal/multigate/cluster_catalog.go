//go:build linux || windows

package multigate

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"mime"
	"net/http"
	"os"
	"path/filepath"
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

func (c *clusterState) isOnline(slug string) bool {
	return c.fleet != nil && c.fleet.IsOnline(slug)
}

func (c *clusterState) sample(ctx context.Context, n *clusterNode) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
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
	oidcAdmin, allowed := s.admin, maps.Clone(s.allowed)
	subject := s.actor.subject
	s.mu.Unlock()
	if r.Method == http.MethodGet && tail == "servers" {
		keys := []string{}
		for slug, n := range c.nodes {
			if c.nodeAllowed(subject, allowed, slug, n) {
				keys = append(keys, slug)
			}
		}
		sort.Strings(keys)
		isAdmin := oidcAdmin
		rows := []any{}
		c.catalog.Lock()
		for _, slug := range keys {
			n := c.nodes[slug]
			if c.nodeAdmin(subject, oidcAdmin, allowed, slug, n) {
				isAdmin = true
			}
			v, ok := c.labels[slug]
			if !ok {
				v.Label = strings.ToUpper(slug)
			}
			rows = append(rows, map[string]any{
				"slug":        slug,
				"online":      c.isOnline(slug),
				"mode":        n.mode,
				"label":       v.Label,
				"tags":        v.Tags,
				"description": v.Description,
				"samples":     append([]int32{}, n.samples...),
			})
		}
		c.catalog.Unlock()
		c.reply(w, http.StatusOK, map[string]any{"servers": rows, "admin": isAdmin})
		return
	}
	slug := strings.TrimPrefix(tail, "servers/")
	n := c.nodes[slug]
	if r.Method != http.MethodPut || tail != "servers/"+slug || n == nil || !c.nodeAdmin(subject, oidcAdmin, allowed, slug, n) {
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
	if next == nil {
		next = make(map[string]clusterLabel)
	}
	next[slug] = label
	if c.cfg.Labels != "" {
		if dir := filepath.Dir(c.cfg.Labels); dir != "" && dir != "." {
			if os.MkdirAll(dir, 0o700) != nil || protectClusterSecretDir(dir) != nil {
				c.reply(w, http.StatusInternalServerError, nil)
				return
			}
		}
		encoded, marshalErr := json.Marshal(next)
		tmp := c.cfg.Labels + ".tmp"
		if marshalErr != nil || os.WriteFile(tmp, encoded, 0600) != nil || protectClusterSecretFile(tmp) != nil || os.Rename(tmp, c.cfg.Labels) != nil {
			c.reply(w, http.StatusInternalServerError, nil)
			return
		}
		_ = protectClusterSecretFile(c.cfg.Labels)
	}
	c.labels = next
	c.reply(w, http.StatusOK, nil)
}
