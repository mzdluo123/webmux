//go:build linux

package multigate

import (
	"encoding/json"
	"net/http"
	"sort"

	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
)

const FleetAssignmentsRoute = coordinatorMount + "/assignments"

type fleetAssignment struct {
	Node      string `json:"node"`
	Terminal  string `json:"terminal"`
	Workspace bool   `json:"workspace,omitempty"`
	Select    bool   `json:"canSelect"`
}

// fleetOwnAssignments is configuration projection, not terminal discovery or a
// proof that a live owner still has this run. Those checks remain in select and attach.
func fleetOwnAssignments(rows []FleetEnrollment) map[[2]string][]fleetAssignment {
	own := make(map[[2]string][]fleetAssignment)
	for _, e := range rows {
		if !e.Attach && !e.Workspace {
			continue
		}
		key := [2]string{e.Issuer, e.Subject}
		own[key] = append(own[key], fleetAssignment{Node: e.Node, Terminal: e.Terminal, Select: e.Select, Workspace: e.Workspace})
	}
	for _, entries := range own {
		sort.Slice(entries, func(i, j int) bool {
			a, b := entries[i], entries[j]
			if a.Node != b.Node {
				return a.Node < b.Node
			}
			return a.Terminal < b.Terminal
		})
	}
	return own
}

func (f *FleetCoordinator) HasBrowserAssignments() bool {
	return f != nil && len(f.assignments) != 0
}

func (f *FleetCoordinator) ServeBrowserAssignments(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if !f.HasBrowserAssignments() || r == nil || f.sessions == nil || f.service.Err() != nil ||
		r.TLS == nil || r.Host != f.host || r.Method != http.MethodPost || r.URL.Path != FleetAssignmentsRoute ||
		r.URL.RawPath != "" || r.URL.RawQuery != "" || r.URL.ForceQuery || r.ContentLength != 0 ||
		len(r.TransferEncoding) != 0 || !f.sessions.sameOrigin(r) {
		http.NotFound(w, r)
		return
	}
	_, actor := f.sessions.session(r)
	if actor.lifetime == nil || actor.lifetime.Err() != nil || !multiregistry.ValidSourceIP(actor.sourceIP) ||
		requestClientAddr(r, f.sessions.trustedProxies) != actor.sourceIP {
		http.NotFound(w, r)
		return
	}
	entries := f.assignments[[2]string{actor.actor.issuer, actor.actor.subject}]
	if entries == nil {
		entries = []fleetAssignment{}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(entries)
}
