package featureapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/rainchan/webmux/internal/agentprofile"
	"github.com/rainchan/webmux/internal/agentquota"
	"github.com/rainchan/webmux/internal/config"
	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/transport"
)

type quotaStubAgent struct{}

func (quotaStubAgent) Profile() *agentprofile.Profile {
	return &agentprofile.Profile{Name: "stub", Title: "Stub Agent", Icon: "codex"}
}
func (quotaStubAgent) Identify(agentprofile.Signals) (agentprofile.Identity, bool) {
	return agentprofile.Identity{}, false
}
func (quotaStubAgent) InterruptKeys() [][]byte { return nil }
func (quotaStubAgent) ProbeQuota(context.Context, agentprofile.QuotaEnv) agentprofile.QuotaSnapshot {
	used := 40.0
	rem := 60.0
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	reset := now.Add(2 * time.Hour)
	return agentprofile.QuotaSnapshot{
		Mode:      agentprofile.QuotaModeExactQuota,
		Status:    agentprofile.QuotaStatusAvailable,
		SampledAt: &now,
		Windows: []agentprofile.QuotaWindow{{
			ID:               "5h",
			WindowMinutes:    300,
			UsedPercent:      &used,
			RemainingPercent: &rem,
			ResetsAt:         &reset,
		}},
	}
}

func TestAgentQuotasEndpoint(t *testing.T) {
	reg := agentprofile.NewRegistry(quotaStubAgent{})
	svc := agentquota.New(agentquota.Options{Agents: reg})
	srv := Bind(Deps{
		Config:      config.Config{Features: config.FeatureConfig{Enabled: []string{"launch"}}},
		AgentQuotas: svc,
	})
	mux := http.NewServeMux()
	for _, c := range srv.Contributions() {
		for _, r := range c.Routes {
			if r.Exposure == transport.All || r.Exposure == transport.TCP {
				mux.Handle(r.Pattern, r.Handler)
			}
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/api/agent-quotas", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/agent-quotas = %d %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	var report contract.AgentQuotaReport
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Agents) != 1 || report.Agents[0].ID != "stub" || report.Agents[0].Title != "Stub Agent" || report.Agents[0].Icon != "codex" || report.Agents[0].Status != contract.AgentQuotaStatusAvailable {
		t.Fatalf("unexpected report: %+v", report)
	}

	// Invalid refresh param returns 400.
	bad := httptest.NewRequest(http.MethodGet, "/api/agent-quotas?refresh=yes", nil)
	badRec := httptest.NewRecorder()
	mux.ServeHTTP(badRec, bad)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("GET invalid refresh = %d, want 400", badRec.Code)
	}

	// Unknown query param returns 400.
	unk := httptest.NewRequest(http.MethodGet, "/api/agent-quotas?foo=1", nil)
	unkRec := httptest.NewRecorder()
	mux.ServeHTTP(unkRec, unk)
	if unkRec.Code != http.StatusBadRequest {
		t.Fatalf("GET unknown query = %d, want 400", unkRec.Code)
	}
}
