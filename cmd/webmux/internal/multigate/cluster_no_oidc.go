//go:build linux || windows

package multigate

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"github.com/rainchan/webmux/internal/webbase"
)

const noOIDCSessionTTL = 30 * 24 * time.Hour

func hasClusterOIDC(c ClusterConfig) bool {
	return c.Issuer != "" || c.ClientID != "" || c.SecretFile != ""
}

func (c *clusterSite) siteBase() webbase.Prefix {
	if c.login != nil {
		return c.login.base
	}
	return c.base
}

func (c *clusterSite) sitePublicOrigin() string {
	if c.login != nil {
		return c.login.opts.PublicOrigin
	}
	return c.publicOrigin
}

func (c *clusterSite) vaultScope() string {
	if c.cfg.Issuer != "" {
		return c.cfg.Issuer
	}
	return "cluster:" + c.sitePublicOrigin()
}

func noOIDCSubject(token string) string {
	sum := sha256.Sum256([]byte(token))
	return "local:" + hex.EncodeToString(sum[:16])
}

func validNoOIDCCookie(raw string) bool {
	if len(raw) != 43 {
		return false
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil || len(b) != 32 {
		return false
	}
	var zero [32]byte
	return string(b) != string(zero[:])
}

func (c *clusterSite) resolveNoOIDCSession(w http.ResponseWriter, r *http.Request, allowMint bool) *clusterLogin {
	base := c.siteBase()
	now := time.Now()
	var cookieKey string
	if cookie, err := r.Cookie(base.Cookie(clusterCookie, "", 0).Name); err == nil && validNoOIDCCookie(cookie.Value) {
		cookieKey = cookie.Value
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if cookieKey != "" {
		if existing := c.sessions[cookieKey]; existing != nil {
			existing.mu.Lock()
			alive := existing.expires.After(now)
			existing.mu.Unlock()
			if alive {
				return existing
			}
			delete(c.sessions, cookieKey)
		}
		c.evictExpiredSessionsLocked(now)
		if len(c.sessions) >= 4096 {
			return nil
		}
		rehydrated := &clusterLogin{
			actor:   verifiedActor{subject: noOIDCSubject(cookieKey)},
			expires: now.Add(noOIDCSessionTTL),
			handles: make(map[string]string),
		}
		c.sessions[cookieKey] = rehydrated
		return rehydrated
	}

	if !allowMint {
		return nil
	}
	c.evictExpiredSessionsLocked(now)
	key, err := newOpaque()
	if err != nil || len(c.sessions) >= 4096 {
		return nil
	}
	created := &clusterLogin{
		actor:   verifiedActor{subject: noOIDCSubject(key)},
		expires: now.Add(noOIDCSessionTTL),
		handles: make(map[string]string),
	}
	c.sessions[key] = created
	http.SetCookie(w, base.Cookie(clusterCookie, key, int(noOIDCSessionTTL.Seconds())))
	return created
}

func (c *clusterSite) evictExpiredSessionsLocked(now time.Time) {
	for id, other := range c.sessions {
		if !other.mu.TryLock() {
			continue
		}
		if !other.expires.After(now) {
			delete(c.sessions, id)
		}
		other.mu.Unlock()
	}
}

func (c *clusterSite) siteNodeAllowed(s *clusterLogin, slug string, n *clusterNode) bool {
	if n == nil {
		return false
	}
	if c.login != nil {
		return c.nodeAllowed(s.actor.subject, s.allowed, slug, n)
	}
	if len(c.rules) == 0 {
		return true
	}
	_, ok := c.ruleFor("*", slug)
	return ok
}

func (c *clusterSite) siteNodeAdmin(subject string, oidcAdmin bool, allowed map[string]bool, slug string, n *clusterNode) bool {
	if n == nil {
		return false
	}
	if c.login != nil {
		return c.nodeAdmin(subject, oidcAdmin, allowed, slug, n)
	}
	if len(c.rules) == 0 {
		return true
	}
	rule, ok := c.ruleFor("*", slug)
	return ok && rule.Admin
}

func (c *clusterSite) isLinuxPAMClusterNode(node *clusterNode) bool {
	return c.login == nil && node != nil && node.platform == "linux" && node.mode == clusterModeMultiUser
}

func isLinuxPAMClusterAuthRoute(subPath string) bool {
	return subPath == mount+"/login" || subPath == mount+"/login.css" || subPath == mount+"/login.js" ||
		subPath == mount+"/password" || subPath == mount+"/logout"
}

type linuxPAMStatusWriter struct {
	http.ResponseWriter
	status int
}

func (w *linuxPAMStatusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *linuxPAMStatusWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(p)
}

func (w *linuxPAMStatusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *linuxPAMStatusWriter) UnlockedTransition(subPath, method string) (unlocked, changed bool) {
	if w.status == http.StatusUnauthorized || w.status == http.StatusPreconditionRequired {
		return false, true
	}
	if subPath == mount+"/logout" && method == http.MethodPost {
		return false, true
	}
	if subPath == mount+"/password" && method == http.MethodPost && w.status == http.StatusSeeOther {
		return true, true
	}
	if strings.HasPrefix(subPath, "/api/") && w.status >= http.StatusOK && w.status < http.StatusMultipleChoices {
		return true, true
	}
	return false, false
}
