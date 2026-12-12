package featureapi

import (
	"net/http"

	wire "github.com/rainchan/webmux/internal/featurewire"
	"github.com/rainchan/webmux/internal/transport"
)

func (s *Server) agentQuotaRoutes(mux transport.Registrar) {
	if s.AgentQuotas == nil {
		return
	}
	mux.HandleFunc("GET /api/agent-quotas", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		refresh, err := parseRefreshQuery(r)
		if err != nil {
			agentToolsFailure(w, err)
			return
		}
		report, err := s.AgentQuotas.Inspect(r.Context(), refresh)
		if err != nil {
			agentToolsFailure(w, err)
			return
		}
		reply(w, http.StatusOK, wire.AgentQuotaReport(report))
	})
}
