package session

import (
	"encoding/json"
	"net"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

// parseOSC7 accepts the file URL shape used by shell integrations. Only the
// path and host are retained; credentials, ports, queries and fragments are
// rejected so a report cannot smuggle a different location into the UI.
func parseOSC7(raw string) (path, host string, ok bool) {
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "file") || u.Opaque != "" ||
		u.User != nil || u.Port() != "" || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
		return "", "", false
	}
	path, host = u.Path, u.Hostname()
	if len(path) > maxCwdPath || len(host) > maxCwdHost || !strings.HasPrefix(path, "/") {
		return "", "", false
	}
	if !utf8.ValidString(path) || !utf8.ValidString(host) || containsControl(path) || containsControl(host) {
		return "", "", false
	}
	return path, host, true
}

func containsControl(s string) bool {
	for _, r := range s {
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
			return true
		}
	}
	return false
}

// reportedHostIsLocal treats loopback names and the service host's own name as
// local. A host with a domain only matches a local hostname with the same
// domain; a bare name may match the local short name.
func reportedHostIsLocal(host, hostname string) bool {
	h := normalizeHost(host)
	if h == "" || h == "localhost" || h == "localhost.localdomain" || h == "ip6-localhost" {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback()
	}
	local := normalizeHost(hostname)
	if local == "" {
		return false
	}
	if h == local {
		return true
	}
	if !strings.Contains(h, ".") {
		return h == shortHost(local)
	}
	if !strings.Contains(local, ".") {
		return shortHost(h) == local
	}
	return false
}

func normalizeHost(host string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
}

func shortHost(host string) string {
	if i := strings.IndexByte(host, '.'); i > 0 {
		return host[:i]
	}
	return host
}

// programReport is a valid OSC 7501 report. childID is the first segment of
// a child record's id and empty for the root record; app is the root
// record's app when it is a valid identity name.
type programReport struct {
	state, kind, app, childID string
}

// parseProgramReport parses an OSC 7501 report body. Reports with an unknown
// state or a malformed id are rejected; a valid id makes the report a child
// record, which never changes the root. Besides state and kind only the
// root's app and the child's first id segment are kept, as identity fields;
// msg, title and every other value are never retained.
func parseProgramReport(body string) (report programReport, ok bool) {
	var app, id string
	hasID := false
	for pair := range strings.SplitSeq(body, ":") {
		key, value, found := strings.Cut(pair, "=")
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if !found || !programStatusKey(key) {
			continue
		}
		switch key {
		case "state":
			report.state = value
		case "kind":
			report.kind = value
		case "app":
			app = value
		case "id":
			id, hasID = value, true
		}
	}
	switch report.state {
	case "idle", "working", "done", "blocked", "error", "clear":
	default:
		return programReport{}, false
	}
	if hasID {
		first, valid := programIDFirstSegment(id)
		if !valid {
			return programReport{}, false
		}
		return programReport{state: report.state, childID: first}, true
	}
	// kind means something only for blocked; keeping it elsewhere would make
	// an unchanged report look like a new one.
	switch report.kind {
	case "permission", "question", "auth":
		if report.state != "blocked" {
			report.kind = ""
		}
	default:
		report.kind = ""
	}
	report.app, _ = identityValue(app, maxIdentityName)
	return report, true
}

// programIDFirstSegment validates an OSC 7501 id, slash-separated segments of
// [A-Za-z0-9_.+-]{1,64}, at most 8 deep and 128 bytes, and returns its first
// segment.
func programIDFirstSegment(id string) (string, bool) {
	if len(id) > maxProgramID {
		return "", false
	}
	var first string
	count := 0
	for segment := range strings.SplitSeq(id, "/") {
		count++
		if count > maxProgramIDSegments || segment == "" || len(segment) > maxProgramIDSegment {
			return "", false
		}
		for i := range len(segment) {
			if !programIDByte(segment[i]) {
				return "", false
			}
		}
		if count == 1 {
			first = segment
		}
	}
	return first, count > 0
}

func programIDByte(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	}
	return c == '_' || c == '.' || c == '+' || c == '-'
}

// identityValue accepts a non-empty identity field of at most limit bytes
// made only of printable characters.
func identityValue(value string, limit int) (string, bool) {
	if value == "" || len(value) > limit || !utf8.ValidString(value) {
		return "", false
	}
	for _, r := range value {
		if !unicode.IsPrint(r) {
			return "", false
		}
	}
	return value, true
}

// identityString decodes an identity field of a Warp event. A field of
// another JSON type, or an invalid value, is ignored without voiding the event.
func identityString(raw json.RawMessage, limit int) string {
	var value string
	if len(raw) == 0 || json.Unmarshal(raw, &value) != nil {
		return ""
	}
	value, _ = identityValue(value, limit)
	return value
}

func programStatusKey(key string) bool {
	if key == "" || len(key) > 16 {
		return false
	}
	for i := 0; i < len(key); i++ {
		if key[i] < 'a' || key[i] > 'z' {
			return false
		}
	}
	return true
}

// numericSubcommandBytes reports ConEmu-style OSC 9 subcommands such as 9;4 progress.
func numericSubcommandBytes(text []byte) bool {
	digits := 0
	for digits < len(text) && text[digits] >= '0' && text[digits] <= '9' {
		digits++
	}
	return digits > 0 && digits < len(text) && text[digits] == ';'
}

// agentEvent accepts only a JSON object with an integer v >= 1 and a string
// event. Besides event only the bounded identity fields agent,
// plugin_version, session_id and cwd are kept; every other field is ignored
// and never retained.
func agentEvent(body string) (event string, identity Identity, ok bool) {
	var envelope struct {
		V             *int64          `json:"v"`
		Event         *string         `json:"event"`
		Agent         json.RawMessage `json:"agent"`
		PluginVersion json.RawMessage `json:"plugin_version"`
		SessionID     json.RawMessage `json:"session_id"`
		Cwd           json.RawMessage `json:"cwd"`
	}
	if !strings.HasPrefix(strings.TrimSpace(body), "{") {
		return "", Identity{}, false
	}
	if err := json.Unmarshal([]byte(body), &envelope); err != nil {
		return "", Identity{}, false
	}
	if envelope.V == nil || *envelope.V < 1 || envelope.Event == nil {
		return "", Identity{}, false
	}
	identity = Identity{
		WarpAgent:         identityString(envelope.Agent, maxIdentityName),
		WarpPluginVersion: identityString(envelope.PluginVersion, maxIdentityName),
		WarpSessionID:     identityString(envelope.SessionID, maxIdentityName),
		WarpCwd:           identityString(envelope.Cwd, maxIdentityCwd),
	}
	return *envelope.Event, identity, true
}
