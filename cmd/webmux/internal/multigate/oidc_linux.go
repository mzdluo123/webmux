//go:build linux

package multigate

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/rainchan/webmux/internal/webbase"
)

type SubjectResolver interface {
	// ResolveVerified receives verified credentials only. It must reject conflicting
	// mappings and return the intended canonical Linux account. It does not grant root.
	ResolveVerified(context.Context, string, string, string) (User, error)
}

type OIDCOptions struct {
	SameNameNSS                                                 bool
	IssuerDialAddress                                           string
	Issuer, ClientID, ClientSecret, PublicOrigin, UsernameClaim string
	BasePath                                                    string
	Resolver                                                    SubjectResolver
}

func NewOIDC(ctx context.Context, o OIDCOptions) (*OIDCClient, error) {
	if o.Resolver == nil {
		return nil, errors.New("invalid OIDC configuration")
	}
	if err := validateOIDCOptions(o); err != nil {
		return nil, err
	}
	base, _ := webbase.Parse(o.BasePath)
	return newOIDCClient(ctx, o, base, base.URL(mount+"/callback"), oidcCookie)
}

func (o *OIDCClient) Finish(w http.ResponseWriter, r *http.Request) (User, error) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	actor, err := o.finishVerified(w, r.WithContext(ctx))
	if err != nil {
		return User{}, err
	}
	if o.opts.Resolver == nil || !validUser(actor.username) {
		return User{}, errors.New("OIDC login denied")
	}
	return o.opts.Resolver.ResolveVerified(ctx, actor.issuer, actor.subject, actor.username)
}
