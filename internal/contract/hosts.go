package contract

import "regexp"

var hostIDRegex = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ValidHostID reports whether id matches the cross-stack host identifier format
// shared by Go routes, storage namespaces, and the service worker.
func ValidHostID(id string) bool {
	return hostIDRegex.MatchString(id)
}

// HostSummary describes one host served or aggregated by the primary WebMux
// entry point. Credentials and internal upstream URLs never appear here.
type HostSummary struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Platform       string   `json:"platform"`
	Distro         string   `json:"distro,omitempty"`
	BaseURL        string   `json:"baseUrl"`
	Local          bool     `json:"local"`
	Online         bool     `json:"online"`
	SessionCount   int      `json:"sessionCount"`
	AttentionCount int      `json:"attentionCount"`
	Capabilities   []string `json:"capabilities,omitempty"`
	Error          string   `json:"error,omitempty"`
}

// HostListResponse is the response body of GET /api/hosts.
type HostListResponse struct {
	LocalID string        `json:"localId"`
	Hosts   []HostSummary `json:"hosts"`
}

// HostStreamEvent is one JSON message sent over GET /ws/hosts.
type HostStreamEvent struct {
	Type  string        `json:"type"`
	Hosts []HostSummary `json:"hosts,omitempty"`
	Host  *HostSummary  `json:"host,omitempty"`
}
