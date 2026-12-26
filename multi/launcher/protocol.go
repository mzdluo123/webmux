//go:build linux

package launcher

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/netip"
	"strings"
	"unicode"
	"unicode/utf8"
)

const frameMax = 8192

type request struct {
	V           int     `json:"v"`
	Op          string  `json:"op"`
	Mode        string  `json:"mode,omitempty"`
	Username    string  `json:"username"`
	Password    *string `json:"password,omitempty"`
	RemoteAddr  string  `json:"remote_addr,omitempty"`
	UID         *uint32 `json:"uid,omitempty"`
	Generation  string  `json:"generation,omitempty"`
	ExpectedUID *uint32 `json:"expected_uid,omitempty"`
	ExpectedGID *uint32 `json:"expected_gid,omitempty"`
}
type response struct {
	OK         bool   `json:"ok"`
	Error      string `json:"error,omitempty"`
	UID        uint32 `json:"uid,omitempty"`
	GID        uint32 `json:"gid,omitempty"`
	Username   string `json:"username,omitempty"`
	Socket     string `json:"worker_socket,omitempty"`
	Generation string `json:"generation,omitempty"`
}

var errMalformed = errors.New("invalid launcher request")

func readFrame(rd io.Reader) (request, error) {
	var q request
	br := bufio.NewReaderSize(rd, frameMax)
	line, err := br.ReadSlice('\n')
	if err != nil || len(line) > frameMax || br.Buffered() != 0 || !utf8.Valid(line) {
		return q, errMalformed
	}
	defer clear(line)
	d := json.NewDecoder(bytes.NewReader(line))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return q, errMalformed
	}
	found := make(map[string]bool, 8)
	for d.More() {
		t, err := d.Token()
		name, ok := t.(string)
		if err != nil || !ok || found[name] {
			return q, errMalformed
		}
		found[name] = true
		var dest any
		switch name {
		case "v":
			dest = &q.V
		case "op":
			dest = &q.Op
		case "mode":
			dest = &q.Mode
		case "username":
			dest = &q.Username
		case "password":
			dest = &q.Password
		case "remote_addr":
			dest = &q.RemoteAddr
		case "uid":
			dest = &q.UID
		case "generation":
			dest = &q.Generation
		case "expected_uid":
			dest = &q.ExpectedUID
		case "expected_gid":
			dest = &q.ExpectedGID
		default:
			return q, errMalformed
		}
		if d.Decode(dest) != nil || (name == "password" && q.Password == nil) ||
			(name == "uid" && q.UID == nil) ||
			(name == "expected_uid" && q.ExpectedUID == nil) ||
			(name == "expected_gid" && q.ExpectedGID == nil) {
			return q, errMalformed
		}
	}
	if t, err := d.Token(); err != nil || t != json.Delim('}') {
		return q, errMalformed
	}
	if _, err := d.Token(); err != io.EOF || q.V != 1 || !validName(q.Username) {
		return q, errMalformed
	}
	if q.RemoteAddr != "" {
		ip, err := netip.ParseAddr(q.RemoteAddr)
		if err != nil || ip.Zone() != "" {
			return q, errMalformed
		}
		q.RemoteAddr = ip.String()
	}
	switch q.Op {
	case "login":
		if (q.ExpectedUID == nil) != (q.ExpectedGID == nil) ||
			(q.ExpectedUID != nil && (q.Mode != "oidc" || *q.ExpectedUID == 0 || *q.ExpectedGID == 0)) {
			return q, errMalformed
		}
		if q.UID != nil || q.Generation != "" ||
			(q.Mode == "oidc" && q.Password != nil) ||
			(q.Mode == "pam" && (q.Password == nil || len(*q.Password) == 0 ||
				len(*q.Password) > 1024 || strings.ContainsRune(*q.Password, 0))) ||
			(q.Mode != "pam" && q.Mode != "oidc") {
			return q, errMalformed
		}
	case "status", "stop", "resume":
		if q.UID == nil || *q.UID == 0 || q.Mode != "" || q.Password != nil || q.ExpectedUID != nil || q.ExpectedGID != nil ||
			(q.Op == "status" && !validGeneration(q.Generation)) ||
			(q.Op == "stop" && q.Generation != "" && !validGeneration(q.Generation)) ||
			(q.Op == "resume" && (q.Generation != "" || q.RemoteAddr != "")) {
			return q, errMalformed
		}
	default:
		return q, errMalformed
	}
	return q, nil
}

func validName(v string) bool {
	if v == "" || len(v) > 256 || !utf8.ValidString(v) ||
		strings.HasPrefix(v, "-") || strings.HasPrefix(v, ".") {
		return false
	}
	for _, r := range v {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) &&
			!strings.ContainsRune("_.@-", r) {
			return false
		}
	}
	return true
}

func validGeneration(s string) bool {
	if len(s) != 32 || strings.ToLower(s) != s {
		return false
	}
	_, e := hex.DecodeString(s)
	return e == nil
}
