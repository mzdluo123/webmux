//go:build linux

package multigate

import (
	"context"
	"io"
	"mime"
	"net/http"

	wireprotocol "github.com/mzdluo123/webmux/protocol/relay"
	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
)

const coordinatorSelectionRoute = coordinatorMount + "/select-existing"

// ServeSelection is only mounted by an explicitly enabled TLS coordinator.
// Both a verified OIDC actor and separately configured selection policy are
// required. Browser JSON can choose a target but cannot supply its authority.
func (f *FleetCoordinator) ServeSelection(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	deny := func() { http.NotFound(w, r) }
	if f == nil || r == nil || f.selection == nil || f.sessions == nil || f.service.Err() != nil ||
		r.TLS == nil || r.Host != f.host || r.Method != http.MethodPost ||
		r.URL.Path != f.sessions.base.URL(coordinatorSelectionRoute) ||
		r.URL.RawPath != "" || r.URL.RawQuery != "" || r.URL.ForceQuery || !f.sessions.sameOrigin(r) {
		deny()
		return
	}
	id, actor := f.sessions.session(r)
	if actor.lifetime == nil || !multiregistry.ValidSourceIP(actor.sourceIP) ||
		requestClientAddr(r, f.sessions.trustedProxies) != actor.sourceIP {
		deny()
		return
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" || r.Body == nil {
		deny()
		return
	}
	const cap = 512
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, cap))
	var request struct {
		Node     string `json:"node"`
		Terminal string `json:"terminal"`
	}
	if err != nil || wireprotocol.Decode(body, &request, cap) != nil || !safeNodeRef(request.Node) || !safeNodeRef(request.Terminal) {
		deny()
		return
	}
	desired := multiregistry.AttachmentRequest{Node: request.Node, Terminal: request.Terminal}
	binding, err := f.selection(r.Context(), actor.actor.issuer, actor.actor.subject, desired)
	if err != nil || actor.lifetime.Err() != nil {
		deny()
		return
	}
	if err := f.native.SelectExisting(r.Context(), desired, selectionAccess(id, actor, binding)); err != nil {
		deny()
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func selectionAccess(id string, actor coordinatorSession, binding multiregistry.TerminalBinding) multiregistry.ResolveAuthenticatedAccess {
	return func(context.Context, multiregistry.AttachmentRequest) (multiregistry.ExistingAccess, error) {
		if actor.lifetime.Err() != nil {
			return multiregistry.ExistingAccess{}, multiregistry.ErrAttachment
		}
		return multiregistry.ExistingAccess{Session: id, Lifetime: actor.lifetime, Binding: binding, SourceIP: actor.sourceIP}, nil
	}
}
