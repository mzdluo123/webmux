//go:build linux

package multigate

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
)

type FleetCoordinatorConfig struct {
	Enabled       bool
	OIDC          CoordinatorOptions
	Enrollments   []multiregistry.Enrollment
	Binding       CoordinatorBindingPolicy
	Visibility    CoordinatorPresencePolicy
	Selection     CoordinatorBindingPolicy
	BrowserAttach bool
}

// FleetCoordinator has no launcher, worker credential, or terminal creation
// interface. Startup supplies handlers only; it does not bind or mount routes.
type FleetCoordinator struct {
	service     context.Context
	host        string
	native      *multiregistry.PrivateFleet
	sessions    *CoordinatorSessions
	presence    *multiregistry.PresenceHub
	binding     CoordinatorBindingPolicy
	visibility  CoordinatorPresencePolicy
	selection   CoordinatorBindingPolicy
	assignments map[[2]string][]fleetAssignment
}

func NewFleetCoordinator(service context.Context, c FleetCoordinatorConfig) (*FleetCoordinator, error) {
	if !c.Enabled || service == nil || service.Err() != nil || c.Binding == nil || c.Visibility == nil || len(c.Enrollments) == 0 {
		return nil, multiregistry.ErrInvalid
	}
	origin, err := fleetHTTPS(c.OIDC.Origin, true)
	if err != nil {
		return nil, err
	}
	if _, err := fleetHTTPS(c.OIDC.Issuer, false); err != nil || !fleetConfigText(c.OIDC.ClientID, 255) || !fleetConfigText(c.OIDC.ClientSecret, 4096) {
		return nil, multiregistry.ErrInvalid
	}
	native, err := multiregistry.NewPrivateFleet(c.OIDC.BasePath, c.Enrollments)
	if err != nil {
		return nil, err
	}
	sessions, err := NewCoordinatorSessions(service, c.OIDC)
	if err != nil {
		return nil, err
	}
	presence, err := native.StartPresenceHub(service)
	if err != nil {
		return nil, err
	}
	return &FleetCoordinator{service: service, host: origin.Host, native: native, sessions: sessions, presence: presence, binding: c.Binding, visibility: c.Visibility, selection: c.Selection}, nil
}

func fleetHTTPS(raw string, origin bool) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Opaque != "" ||
		u.ForceQuery || u.RawQuery != "" || u.Fragment != "" || u.RawFragment != "" || strings.ContainsAny(raw, "\\#") ||
		(origin && (u.Path != "" || u.RawPath != "")) {
		return nil, multiregistry.ErrInvalid
	}
	return u, nil
}

func fleetConfigText(v string, limit int) bool {
	if len(v) == 0 || len(v) > limit || strings.TrimSpace(v) != v {
		return false
	}
	return !strings.ContainsFunc(v, func(r rune) bool { return r <= 32 || r == 127 })
}

func (f *FleetCoordinator) ServeNative(w http.ResponseWriter, r *http.Request) {
	if f == nil || f.service.Err() != nil || r.TLS == nil || r.Host != f.host {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	stop := context.AfterFunc(f.service, cancel)
	defer stop()
	defer cancel()
	f.native.ServeHTTP(w, r.WithContext(ctx))
}

func (f *FleetCoordinator) Auth(w http.ResponseWriter, r *http.Request) {
	if f == nil || r.TLS == nil {
		http.NotFound(w, r)
		return
	}
	f.sessions.AuthHandler(w, r)
}

func (f *FleetCoordinator) Attach(r *http.Request, request multiregistry.AttachmentRequest) (*multiregistry.DataConn, error) {
	if f == nil || r == nil || r.TLS == nil || f.service.Err() != nil {
		return nil, multiregistry.ErrAttachment
	}
	return f.sessions.Attach(r, f.native, request, f.binding)
}

func (f *FleetCoordinator) SubscribePresence(r *http.Request) (<-chan []multiregistry.FleetPresence, error) {
	if f == nil || r == nil || r.TLS == nil || f.service.Err() != nil {
		return nil, multiregistry.ErrAttachment
	}
	return f.sessions.SubscribePresence(r, f.presence, f.visibility)
}

type FleetNodeConfig struct {
	Enabled                              bool
	Origin, BasePath, NodeID, Credential string
	WorkerDir, LauncherSocket            string
	GatewayGID                           uint32
	Policy                               LocalTerminalPolicy
}

type FleetNode struct {
	control multiregistry.WorkerControl
	dataURL string
	prepare multiregistry.PrepareData
}

// NewFleetNode validates before any outbound connection and makes only an
// existing-terminal attachment path. The caller owns the service context.
func NewFleetNode(c FleetNodeConfig) (*FleetNode, error) {
	if !c.Enabled || c.LauncherSocket != "/run/webmux-multi/launcher.sock" {
		return nil, multiregistry.ErrInvalid
	}
	control, data, err := multiregistry.PrivateNodeEndpoints(c.Origin, c.BasePath, c.NodeID, c.Credential)
	if err != nil {
		return nil, err
	}
	lookup, err := NewNodeBrokerLookup(c.NodeID, c.WorkerDir, LocalLauncher{Socket: c.LauncherSocket}, c.Policy)
	if err != nil {
		return nil, err
	}
	prepare, err := NewNodeAttachmentPreparer(lookup, c.GatewayGID)
	if err != nil {
		return nil, err
	}
	return &FleetNode{control: control, dataURL: data, prepare: prepare}, nil
}

func (n *FleetNode) Run(ctx context.Context) error {
	if n == nil || n.prepare == nil || ctx == nil || ctx.Err() != nil {
		return multiregistry.ErrInvalid
	}
	return n.control.RunData(ctx, n.dataURL, n.prepare)
}
