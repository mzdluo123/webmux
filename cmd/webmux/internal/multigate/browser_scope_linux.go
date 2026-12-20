//go:build linux

package multigate

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"net/http"
)

type oidcBrowserActor interface {
	finishForBrowser(http.ResponseWriter, *http.Request) (User, verifiedActor, error)
}

func finishBrowserActor(o OIDC, w http.ResponseWriter, r *http.Request) (User, verifiedActor, error) {
	if source, ok := o.(oidcBrowserActor); ok {
		return source.finishForBrowser(w, r)
	}
	u, err := o.Finish(w, r)
	return u, verifiedActor{}, err
}

// Storage scope labels are not accepted by any authentication or authorization
// endpoint. For a verified OIDC identity the scope lasts for this deployment's
// gateway and that managed worker incarnation. PAM has no such stable subject
// here, so use fresh randomness even if a login resolves to the same UID/name.
func encodeBrowserScope(value []byte) string { return base64.RawURLEncoding.EncodeToString(value) }

func (g *Gateway) browserScope(actor verifiedActor, u User, generation string) (string, bool) {
	if actor.issuer == "" || actor.subject == "" {
		var opaque [32]byte
		if _, err := rand.Read(opaque[:]); err != nil {
			return "", false
		}
		return encodeBrowserScope(opaque[:]), true
	}
	if generation == "" {
		return "", false
	}
	h := hmac.New(sha256.New, g.browserScopeKey[:])
	data := []byte("webmux/browser-storage/v1")
	for _, field := range []string{g.gateOrigin.String(), string(g.base), actor.issuer, actor.subject, u.Name, generation} {
		data = binary.AppendUvarint(data, uint64(len(field)))
		data = append(data, field...)
	}
	if _, err := h.Write(data); err != nil {
		return "", false
	}
	return encodeBrowserScope(h.Sum(nil)), true
}
