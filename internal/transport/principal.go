package transport

import (
	"context"

	"github.com/rainchan/webmux/internal/auth"
)

type principalContextKey struct{}

// WithPrincipal marks a request after the HTTP layer has authenticated it.
// The private key prevents callers from manufacturing an authenticated
// principal through a context collision.
func WithPrincipal(ctx context.Context, p auth.Principal) context.Context {
	return context.WithValue(ctx, principalContextKey{}, p)
}

// PrincipalFrom returns the authenticated principal carried by ctx.
func PrincipalFrom(ctx context.Context) (auth.Principal, bool) {
	p, ok := ctx.Value(principalContextKey{}).(auth.Principal)
	return p, ok
}
