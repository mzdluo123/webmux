//go:build windows

package multigate

// OIDCOptions holds the pure-Go OIDC client configuration used by the
// cross-platform cluster coordinator on Windows.
type OIDCOptions struct {
	SameNameNSS                                                 bool
	IssuerDialAddress                                           string
	Issuer, ClientID, ClientSecret, PublicOrigin, UsernameClaim string
	BasePath                                                    string
}
