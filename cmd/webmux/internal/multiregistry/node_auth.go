package multiregistry

import (
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Enrollment configures per-node authentication for the outbound WSS control
// and data transport. Each node must configure at least one credential: a
// unique 32-byte Bearer token digest, a pinned client certificate SHA-256
// digest, or a client CA pool (optionally paired with ClientDNSName).
// When both Bearer and mTLS are configured, RequireAllAuth=false (default)
// accepts either method (while rejecting any invalid presented credential);
// RequireAllAuth=true requires both methods to succeed.
type Enrollment struct {
	Worker           Worker
	ControlDigest    [32]byte
	ClientCertSHA256 [32]byte
	ClientCA         *x509.CertPool
	ClientDNSName    string // optional; defaults to Worker.ID when ClientCA != nil
	RequireAllAuth   bool
}

type workerAuth struct {
	controlDigest    [32]byte
	clientCertSHA256 [32]byte
	clientCA         *x509.CertPool
	clientDNSName    string
	requireAllAuth   bool
}

func validateEnrollments(enrolled []Enrollment) ([]Worker, map[string]workerAuth, error) {
	if len(enrolled) == 0 || len(enrolled) > MaxWorkers {
		return nil, nil, ErrInvalid
	}
	workers := make([]Worker, 0, len(enrolled))
	auth := make(map[string]workerAuth, len(enrolled))
	usedDigest := make(map[[32]byte]bool)
	usedCert := make(map[[32]byte]bool)
	var zero [32]byte
	for _, row := range enrolled {
		if row.ControlDigest == zero && row.ClientCertSHA256 == zero && row.ClientCA == nil {
			return nil, nil, ErrInvalid
		}
		if row.ControlDigest != zero {
			if usedDigest[row.ControlDigest] {
				return nil, nil, ErrInvalid
			}
			usedDigest[row.ControlDigest] = true
		}
		if row.ClientCertSHA256 != zero {
			if usedCert[row.ClientCertSHA256] {
				return nil, nil, ErrInvalid
			}
			usedCert[row.ClientCertSHA256] = true
		}
		if row.ClientDNSName != "" && (len(row.ClientDNSName) > 253 || !utf8.ValidString(row.ClientDNSName) ||
			strings.TrimSpace(row.ClientDNSName) != row.ClientDNSName || strings.IndexFunc(row.ClientDNSName, unicode.IsControl) != -1) {
			return nil, nil, ErrInvalid
		}
		workers = append(workers, row.Worker)
		auth[row.Worker.ID] = workerAuth{
			controlDigest:    row.ControlDigest,
			clientCertSHA256: row.ClientCertSHA256,
			clientCA:         row.ClientCA,
			clientDNSName:    row.ClientDNSName,
			requireAllAuth:   row.RequireAllAuth,
		}
	}
	return workers, auth, nil
}

func decodeToken(s string) ([]byte, bool) {
	if len(s) != 43 {
		return nil, false
	}
	b, err := base64.RawURLEncoding.Strict().DecodeString(s)
	return b, err == nil && len(b) == 32
}

func allowsClientAuth(usages []x509.ExtKeyUsage) bool {
	if len(usages) == 0 {
		return true
	}
	for _, u := range usages {
		if u == x509.ExtKeyUsageClientAuth || u == x509.ExtKeyUsageAny {
			return true
		}
	}
	return false
}

func (e *Endpoint) authenticate(r *http.Request) (string, bool) {
	if r.Method != http.MethodGet || r.TLS == nil || r.URL.RawQuery != "" || r.URL.RawPath != "" || r.URL.ForceQuery ||
		len(r.Header.Values("Origin")) != 0 || len(r.Header.Values("X-WebMux-Worker")) != 1 {
		return "", false
	}
	id := r.Header.Get("X-WebMux-Worker")
	policy, known := e.auth[id]
	if !known {
		return "", false
	}
	var zero [32]byte
	hasBearer := policy.controlDigest != zero
	hasMTLS := policy.clientCertSHA256 != zero || policy.clientCA != nil

	bearerOK := false
	authVals := r.Header.Values("Authorization")
	if len(authVals) > 0 {
		if !hasBearer || len(authVals) != 1 {
			return "", false
		}
		raw, ok := strings.CutPrefix(authVals[0], "Bearer ")
		token, valid := decodeToken(raw)
		actual := sha256.Sum256(token)
		if !ok || !valid || subtle.ConstantTimeCompare(actual[:], policy.controlDigest[:]) != 1 {
			return "", false
		}
		bearerOK = true
	}

	mtlsOK := false
	if len(r.TLS.PeerCertificates) > 0 && hasMTLS {
		if !verifyPeerCert(id, policy, r.TLS.PeerCertificates, time.Now()) {
			return "", false
		}
		mtlsOK = true
	}

	if policy.requireAllAuth || !hasBearer || !hasMTLS {
		if (hasBearer && !bearerOK) || (hasMTLS && !mtlsOK) {
			return "", false
		}
	} else if !bearerOK && !mtlsOK {
		return "", false
	}
	if !bearerOK && !mtlsOK {
		return "", false
	}
	return id, true
}

func verifyPeerCert(id string, policy workerAuth, peers []*x509.Certificate, now time.Time) bool {
	leaf := peers[0]
	if now.Before(leaf.NotBefore) || now.After(leaf.NotAfter) {
		return false
	}
	var zero [32]byte
	if policy.clientCertSHA256 != zero {
		sum := sha256.Sum256(leaf.Raw)
		if subtle.ConstantTimeCompare(sum[:], policy.clientCertSHA256[:]) != 1 || !allowsClientAuth(leaf.ExtKeyUsage) {
			return false
		}
	}
	if policy.clientCA != nil {
		var inter *x509.CertPool
		if len(peers) > 1 {
			inter = x509.NewCertPool()
			for _, cert := range peers[1:] {
				inter.AddCert(cert)
			}
		}
		if _, err := leaf.Verify(x509.VerifyOptions{
			Roots:         policy.clientCA,
			Intermediates: inter,
			CurrentTime:   now,
			KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		}); err != nil {
			return false
		}
		want := policy.clientDNSName
		if want == "" {
			want = id
		}
		if len(leaf.DNSNames) > 0 || len(leaf.IPAddresses) > 0 {
			if leaf.VerifyHostname(want) != nil {
				return false
			}
		} else if leaf.Subject.CommonName != want {
			return false
		}
	}
	return true
}
