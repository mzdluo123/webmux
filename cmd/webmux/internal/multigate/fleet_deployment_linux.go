//go:build linux

package multigate

import (
	"context"
	"net/http"
	"sort"
	"strings"

	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
)

// FleetEnrollment is administrator configuration. It contains no OS user
// claim, path or credential. The target's node inventory owns account mapping.
type FleetEnrollment struct {
	Issuer, Subject            string
	Node, Terminal, Run, Grant string
	Attach, Select, Workspace  bool
}

type fleetEnrollmentKey struct {
	issuer, subject, node, terminal string
}

type fleetEnrollmentTable struct {
	rows          map[fleetEnrollmentKey]FleetEnrollment
	nodes         map[[2]string][]string
	selectEnabled bool
}

func buildFleetEnrollmentTable(c FleetCoordinatorConfig, rows []FleetEnrollment) (fleetEnrollmentTable, error) {
	if !c.Enabled || c.Binding != nil || c.Visibility != nil || c.Selection != nil || len(rows) == 0 || len(rows) > 4096 {
		return fleetEnrollmentTable{}, multiregistry.ErrInvalid
	}
	out := fleetEnrollmentTable{rows: make(map[fleetEnrollmentKey]FleetEnrollment, len(rows)), nodes: make(map[[2]string][]string)}
	nodeSet := make(map[string]bool, len(c.Enrollments))
	for _, e := range c.Enrollments {
		nodeSet[e.Worker.ID] = true
	}
	perActor := make(map[[2]string]map[string]bool)
	for _, e := range rows {
		if e.Workspace && (!fleetBrowserNode.MatchString(e.Node) || !c.BrowserAttach || e.Attach || e.Select || e.Terminal != "" || e.Run != "") {
			return fleetEnrollmentTable{}, multiregistry.ErrInvalid
		}
		if !nodeSet[e.Node] || e.Issuer != c.OIDC.Issuer || !fleetConfigText(e.Subject, 255) ||
			!safeNodeRef(e.Node) || (!e.Workspace && (!safeNodeRef(e.Terminal) || !safeNodeRef(e.Run))) || !safeNodeRef(e.Grant) ||
			(!e.Attach && !e.Select && !e.Workspace) {
			return fleetEnrollmentTable{}, multiregistry.ErrInvalid
		}
		k := fleetEnrollmentKey{e.Issuer, e.Subject, e.Node, e.Terminal}
		if _, dup := out.rows[k]; dup {
			return fleetEnrollmentTable{}, multiregistry.ErrInvalid
		}
		out.rows[k] = e
		out.selectEnabled = out.selectEnabled || e.Select
		a := [2]string{e.Issuer, e.Subject}
		set := perActor[a]
		if set == nil {
			set = make(map[string]bool)
			perActor[a] = set
		}
		set[e.Node] = true
	}
	for a, set := range perActor {
		nodes := make([]string, 0, len(set))
		for node := range set {
			nodes = append(nodes, node)
		}
		sort.Strings(nodes)
		out.nodes[a] = nodes
	}
	return out, nil
}

func (p fleetEnrollmentTable) policy(selection bool) CoordinatorBindingPolicy {
	return func(ctx context.Context, issuer, subject string, want multiregistry.AttachmentRequest) (multiregistry.TerminalBinding, error) {
		e, ok := p.rows[fleetEnrollmentKey{issuer, subject, want.Node, want.Terminal}]
		if ctx.Err() != nil || !ok || (selection && !e.Select) || (!selection && !e.Attach) {
			return multiregistry.TerminalBinding{}, multiregistry.ErrAttachment
		}
		return multiregistry.TerminalBinding{Worker: e.Node, Principal: e.Grant, Terminal: e.Terminal, RunGeneration: e.Run}, nil
	}
}

// NewConfiguredFleetCoordinator is the explicit TLS coordinator's entry
// constructor. Only authenticated exact operator rules can select. Policy
// changes are implemented by restarting this coordinator and canceling old
// sessions; target local grants can still revoke independently at runtime.
func NewConfiguredFleetCoordinator(service context.Context, c FleetCoordinatorConfig, rows []FleetEnrollment) (*FleetCoordinator, error) {
	p, err := buildFleetEnrollmentTable(c, rows)
	if err != nil {
		return nil, err
	}
	c.Binding = p.policy(false)
	if p.selectEnabled {
		c.Selection = p.policy(true)
	}
	c.Visibility = func(ctx context.Context, issuer, subject string) ([]string, context.Context, error) {
		nodes := p.nodes[[2]string{issuer, subject}]
		if len(nodes) == 0 || ctx.Err() != nil || service == nil || service.Err() != nil {
			return nil, nil, multiregistry.ErrAttachment
		}
		return append([]string(nil), nodes...), service, nil
	}
	f, err := NewFleetCoordinator(service, c)
	if err != nil {
		return nil, err
	}
	if c.BrowserAttach {
		f.assignments = fleetOwnAssignments(rows)
		f.workspaceRules = p.rows
		if len(f.assignments) == 0 {
			return nil, multiregistry.ErrInvalid
		}
	}
	return f, nil
}

// FleetCoordinatorBrowser contains only optional exact routes. Browser
// handlers perform their own cookie/session and per-operation checks.
type FleetCoordinatorBrowser struct{ Page, Presence, Attach, Assignments, TerminalAssets, Frontend http.Handler }

// DeploymentHandler is a dedicated coordinator TLS mux, not installed by
// stock or standalone multi-user mode. It never binds a listening socket.
// Browser route handlers receive the canonical external prefix stripped once.
func (f *FleetCoordinator) DeploymentHandler(browser FleetCoordinatorBrowser) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if f == nil || f.sessions == nil || f.service.Err() != nil || r.TLS == nil || r.Host != f.host ||
			r.URL.RawPath != "" || r.URL.Opaque != "" || r.URL.IsAbs() {
			http.NotFound(w, r)
			return
		}
		base := f.sessions.base
		p := r.URL.Path
		switch p {
		case base.URL("/__webmux/fleet/control"), base.URL("/__webmux/fleet/data"):
			f.ServeNative(w, r)
			return
		case base.URL(coordinatorMount + "/oidc"), base.URL(coordinatorMount + "/callback"), base.URL(coordinatorMount + "/logout"):
			base.Handler(http.HandlerFunc(f.Auth)).ServeHTTP(w, r)
			return
		case base.URL(coordinatorSelectionRoute):
			f.ServeSelection(w, r)
			return
		}
		if browser.Frontend != nil && strings.HasPrefix(p, base.URL("/nodes/")) {
			f.serveWorkspace(w, r, browser.Frontend)
			return
		}
		var h http.Handler
		switch {
		case p == base.URL("/") && r.Method == http.MethodGet:
			h = browser.Page
		case p == base.URL(coordinatorMount+"/presence") && r.Method == http.MethodPost:
			h = browser.Presence
		case strings.HasPrefix(p, base.URL(fleetTerminalAssetsRoute)) && r.Method == http.MethodGet:
			h = browser.TerminalAssets
		case p == base.URL(FleetAssignmentsRoute) && r.Method == http.MethodPost:
			h = browser.Assignments
		case p == base.URL(FleetAttachRoute) && r.Method == http.MethodGet:
			h = browser.Attach
		}
		if h == nil {
			http.NotFound(w, r)
			return
		}
		base.Handler(h).ServeHTTP(w, r)
	})
}
