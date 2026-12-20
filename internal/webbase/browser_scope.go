package webbase

import (
	"context"
	"encoding/base64"
	"net/http"
)

// BrowserScopeHeader is accepted only by the private authenticated worker.
const BrowserScopeHeader = "X-WebMux-Internal-Browser-Scope"
const BrowserExpectedHeader = "X-WebMux-Internal-Browser-Expected"

type workerBrowserScopeKey struct{}
type workerBrowserContext struct{ scope, expected string }

func ValidBrowserScope(value string) bool {
	if len(value) != base64.RawURLEncoding.EncodedLen(32) {
		return false
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(value)
	return err == nil && len(raw) == 32 && base64.RawURLEncoding.EncodeToString(raw) == value
}

// WithWorkerBrowserScope always marks a shared worker request, including a
// missing scope. The static app fails closed instead of serving a shared SPA.
func WithWorkerBrowserScope(r *http.Request, scope, expected string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), workerBrowserScopeKey{}, workerBrowserContext{scope, expected}))
}

func WorkerBrowserScope(r *http.Request) (scope, expected string, shared bool) {
	ctx, shared := r.Context().Value(workerBrowserScopeKey{}).(workerBrowserContext)
	return ctx.scope, ctx.expected, shared
}
