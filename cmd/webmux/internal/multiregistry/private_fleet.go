package multiregistry

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"github.com/rainchan/webmux/internal/webbase"
)

const controlRoute = "/__webmux/fleet/control"
const nodeDataRoute = "/__webmux/fleet/data"

// PrivateFleet owns only the opt-in, worker-authenticated native TLS endpoint.
// It never installs a browser handler, reverse proxy, shell, or default listener.
type PrivateFleet struct {
	prefix  webbase.Prefix
	control *Endpoint
	data    *DataEndpoint
	handler http.Handler
}

func NewPrivateFleet(basePath string, enrollments []Enrollment) (*PrivateFleet, error) {
	prefix, err := webbase.Parse(basePath)
	if err != nil {
		return nil, ErrInvalid
	}
	control, err := NewEndpoint(enrollments)
	if err != nil {
		return nil, err
	}
	data, err := NewDataEndpoint(control)
	if err != nil {
		return nil, err
	}
	fleet := &PrivateFleet{prefix: prefix, control: control, data: data}
	fleet.handler = prefix.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.URL.RawQuery != "" || r.URL.RawPath != "" {
			http.NotFound(w, r)
			return
		}
		switch r.URL.Path {
		case controlRoute:
			control.ServeHTTP(w, r)
		case nodeDataRoute:
			data.ServeHTTP(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	return fleet, nil
}

func (f *PrivateFleet) ServeHTTP(w http.ResponseWriter, r *http.Request) { f.handler.ServeHTTP(w, r) }

func (f *PrivateFleet) IsOnline(id string) bool {
	return f != nil && f.control != nil && f.control.IsOnline(id)
}

// RunPrivateNode opens outbound WSS only. The caller must provide the local
// broker's existing-owner resolver; this function will not start terminals.
func RunPrivateNode(ctx context.Context, publicOrigin, basePath, id, credential string, owner NativeLookup) error {
	if owner == nil {
		return ErrInvalid
	}
	control, data, err := PrivateNodeEndpoints(publicOrigin, basePath, id, credential)
	if err != nil {
		return err
	}
	return control.RunData(ctx, data, PrepareNativeData(owner))
}

// PrivateNodeEndpoints independently validates the fixed outbound WSS pair
// before the node connects. Callers never accept paths from offer contents.
func PrivateNodeEndpoints(publicOrigin, basePath, id, credential string) (WorkerControl, string, error) {
	return PrivateNodeEndpointsWithOptions(publicOrigin, basePath, id, credential, nil, "")
}

// PrivateNodeEndpointsWithOptions independently validates the fixed outbound
// WSS pair with optional client TLS configuration and dial address override.
func PrivateNodeEndpointsWithOptions(publicOrigin, basePath, id, credential string, tlsCfg *tls.Config, dialAddr string) (WorkerControl, string, error) {
	origin, err := url.Parse(publicOrigin)
	if err != nil || origin.Scheme != "https" || origin.Hostname() == "" || origin.User != nil || origin.Path != "" || origin.RawPath != "" || origin.RawQuery != "" || origin.ForceQuery || origin.Fragment != "" || origin.RawFragment != "" || origin.Opaque != "" || strings.ContainsAny(publicOrigin, "\\#") {
		return WorkerControl{}, "", ErrInvalid
	}
	prefix, err := webbase.Parse(basePath)
	if err != nil {
		return WorkerControl{}, "", ErrInvalid
	}
	origin.Scheme = "wss"
	control := *origin
	control.Path = prefix.URL(controlRoute)
	data := *origin
	data.Path = prefix.URL(nodeDataRoute)
	var clonedTLS *tls.Config
	if tlsCfg != nil {
		clonedTLS = tlsCfg.Clone()
	}
	worker := WorkerControl{
		URL:         control.String(),
		ID:          id,
		Credential:  credential,
		TLSConfig:   clonedTLS,
		DialAddress: dialAddr,
	}
	if err := worker.validate(); err != nil {
		return WorkerControl{}, "", err
	}
	return worker, data.String(), nil
}

// ExistingAccess must be returned by a trusted gateway adapter after verifying
// its current authenticated session and target-specific authorization. Session
// and binding are deliberately absent from the caller-selected AttachmentRequest.
type ExistingAccess struct {
	Session  string
	Lifetime context.Context
	Binding  TerminalBinding
	SourceIP netip.Addr // Derived by the verified coordinator, never by AttachmentRequest.
	Identity *DataIdentity
}

type AttachmentRequest struct {
	Node, Terminal string
	Offset         uint64
}
type ResolveAuthenticatedAccess func(context.Context, AttachmentRequest) (ExistingAccess, error)

// OpenWorkspace opens one HTTP connection under an explicit workspace grant.
func (f *PrivateFleet) OpenWorkspace(ctx context.Context, access ExistingAccess) (*DataConn, error) {
	if f == nil || access.Binding.Terminal != "" || access.Binding.RunGeneration != "" {
		return nil, ErrAttachment
	}
	return f.openData(ctx, access, WorkspaceOperation, 0)
}

// AttachExisting is private Go composition, not an HTTP route. The caller owns
// HTTP origin, CSRF, session validation and the stream; cancellation releases it.
func (f *PrivateFleet) AttachExisting(ctx context.Context, desired AttachmentRequest, resolve ResolveAuthenticatedAccess) (*DataConn, error) {
	return f.openExisting(ctx, desired, resolve, "")
}

// SelectExisting has no relay: success is only the exact target node's
// affirmative publication reply. Its authority must differ from attach rights.
func (f *PrivateFleet) SelectExisting(ctx context.Context, desired AttachmentRequest, resolve ResolveAuthenticatedAccess) error {
	if desired.Offset != 0 {
		return ErrAttachment
	}
	reply, err := f.openExisting(ctx, desired, resolve, selectExistingOperation)
	if err != nil {
		return err
	}
	reply.Close()
	return nil
}

func (f *PrivateFleet) openExisting(ctx context.Context, desired AttachmentRequest, resolve ResolveAuthenticatedAccess, operation string) (*DataConn, error) {
	if f == nil || resolve == nil || !identifier.MatchString(desired.Node) || !cleanRef(desired.Terminal) || ctx.Err() != nil {
		return nil, ErrAttachment
	}
	access, err := resolve(ctx, desired)
	if err != nil || access.Binding.Worker != desired.Node || access.Binding.Terminal != desired.Terminal {
		return nil, ErrAttachment
	}
	return f.openData(ctx, access, operation, desired.Offset)
}

func (f *PrivateFleet) openData(ctx context.Context, access ExistingAccess, operation string, offset uint64) (*DataConn, error) {
	if access.Lifetime == nil || access.Lifetime.Err() != nil || !cleanRef(access.Session) || !ValidSourceIP(access.SourceIP) {
		return nil, ErrAttachment
	}
	bound, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(access.Lifetime, cancel)
	var identity *DataIdentity
	if access.Identity != nil {
		cp := *access.Identity
		identity = &cp
	}
	reply, err := f.data.Open(bound, access.Session, DataSpec{
		Operation:     operation,
		Worker:        access.Binding.Worker,
		Principal:     access.Binding.Principal,
		Terminal:      access.Binding.Terminal,
		RunGeneration: access.Binding.RunGeneration,
		Offset:        offset,
		SourceIP:      access.SourceIP,
		Identity:      identity,
	})
	if err != nil {
		stop()
		cancel()
		return nil, err
	}
	context.AfterFunc(bound, func() { stop(); reply.Close() })
	return reply, nil
}
