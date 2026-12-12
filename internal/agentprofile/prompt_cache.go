package agentprofile

import "time"

// PromptCacheTTLProvider is an optional Agent interface that declares the
// default prompt cache lifetime for a given model ID. A zero or negative
// duration means prompt cache countdowns are unsupported for that model.
type PromptCacheTTLProvider interface {
	PromptCacheTTL(model string) time.Duration
}

// PromptCacheTTL returns a's declared prompt cache TTL for model, or 0 when
// the adapter does not declare a fixed cache window.
func PromptCacheTTL(a Agent, model string) time.Duration {
	if a == nil {
		return 0
	}
	p, ok := a.(PromptCacheTTLProvider)
	if !ok {
		return 0
	}
	ttl := p.PromptCacheTTL(model)
	if ttl <= 0 {
		return 0
	}
	return ttl
}
