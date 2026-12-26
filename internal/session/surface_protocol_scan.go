package session

import (
	"bytes"
	"strings"
)

const (
	tspPrefix       = "\x1b_tsp;"
	tspAPCLimit     = 262144
	tspMessageLimit = 4 << 20
)

type surfaceScanner struct {
	prefix   int
	outer    byte
	escape   bool
	args     []byte
	apc      []byte
	overflow bool
	chunk    surfaceChunk
}

type surfaceChunk struct {
	mime    string
	verb    byte
	id      string
	body    []byte
	dropped bool
}

// feed holds only a possible TSP prefix across reads of ordinary grid output.
// In particular, it never scans for an APC inside a different control string.
func (h *surfaceHost) feed(p []byte, grid func([]byte), reply func([]byte), publish func([]surfaceMessage)) {
	s := &h.scan
	start := 0
	for i := 0; i < len(p); i++ {
		b := p[i]
		switch {
		case s.outer == 't':
			start = i + 1
			if b == 7 || (s.escape && b == '\\') {
				if s.overflow {
					s.chunk = surfaceChunk{}
					h.failure(reply, "APC too long")
				} else {
					h.command(s.apc, reply, publish)
				}
				s.outer, s.escape, s.overflow = 0, false, false
				s.apc = s.apc[:0]
				continue
			}
			if s.escape {
				s.payload(27)
			}
			s.escape = b == 27
			if !s.escape {
				s.payload(b)
			}
		case s.outer == '[':
			if b == 27 {
				s.outer = 0
				i--
			} else if b >= 0x40 && b <= 0x7e {
				s.outer = 0
				if h.negotiated && (b == 'h' || b == 'l' || b == 'J') {
					grid(p[start : i+1])
					start = i + 1
					h.screenControl(string(s.args), b, reply, publish)
				}
			} else if len(s.args) < 64 {
				s.args = append(s.args, b)
			}
		case s.outer != 0:
			if (s.escape && b == '\\') || (b == 7 && s.outer == ']') {
				if s.outer == ']' && (bytes.Equal(s.args, osc133Prompt) || bytes.HasPrefix(s.args, osc133PromptPrefix)) {
					grid(p[start : i+1])
					start = i + 1
					h.prompt(publish)
				}
				s.outer, s.escape = 0, false
			} else {
				if s.outer == ']' && b != 27 && len(s.args) < len(osc133PromptPrefix) {
					s.args = append(s.args, b)
				}
				s.escape = b == 27
			}
		case s.prefix > 0:
			if b == tspPrefix[s.prefix] {
				s.prefix++
				if s.prefix == len(tspPrefix) {
					if i+1-len(tspPrefix) > start {
						grid(p[start : i+1-len(tspPrefix)])
					}
					s.prefix, s.outer = 0, 't'
					start = i + 1
				}
				continue
			}
			// A prefix begun in the previous read is not in p.
			if s.prefix > i {
				grid([]byte(tspPrefix[:s.prefix-i]))
			}
			prefix := s.prefix
			s.prefix = 0
			if prefix > 1 {
				s.outer, s.escape = '_', b == 27
				continue
			}
			switch b {
			case '[', ']', 'P', 'X', '^':
				s.outer, s.args = b, s.args[:0]
			case 27:
				s.prefix = 1
			case 'c':
				grid(p[start : i+1])
				start = i + 1
				h.reset(publish)
			}
		default:
			n := bytes.IndexByte(p[i:], 27)
			if n < 0 {
				i = len(p)
				continue
			}
			i += n
			s.prefix = 1
		}
	}
	if end := len(p) - s.prefix; end > start {
		grid(p[start:end])
	}
}

func (s *surfaceScanner) payload(b byte) {
	if len(s.apc) == tspAPCLimit-(len(tspPrefix)-2) {
		s.overflow = true
		return
	}
	s.apc = append(s.apc, b)
}

func surfaceParameter(segment []byte) (string, string, bool) {
	key, value, found := bytes.Cut(segment, []byte{'='})
	if !found || len(key) == 0 {
		return "", "", false
	}
	for _, b := range key {
		valid := b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '-' || b == '_'
		if !valid {
			return "", "", false
		}
	}
	for _, b := range value {
		if b < '!' || b > '~' {
			return "", "", false
		}
	}
	return string(key), string(value), true
}

func (h *surfaceHost) command(p []byte, reply func([]byte), publish func([]surfaceMessage)) {
	var verb byte
	var id, mime string
	var more bool
	if len(p) >= 2 && p[1] == ';' {
		verb, p = p[0], p[2:]
		for {
			segment, rest, found := bytes.Cut(p, []byte{';'})
			if !found {
				break
			}
			key, value, ok := surfaceParameter(segment)
			if !ok {
				break
			}
			switch key {
			case "mime":
				mime = value
			case "c":
				id = value
			case "m":
				more = value == "1"
			}
			p = rest
		}
	}
	c := &h.scan.chunk
	if c.id != "" && (id != c.id || verb != c.verb) {
		if !c.dropped {
			h.failure(reply, "chunked message interrupted")
		}
		*c = surfaceChunk{}
	}
	if !strings.ContainsRune("qofxsb", rune(verb)) {
		return
	}
	if more && id == "" {
		h.failure(reply, "missing chunk id")
		return
	}
	if more || c.id != "" {
		limit := tspMessageLimit
		if verb == 'b' {
			limit = surfaceBlobEncodedLimit
		}
		if !c.dropped && len(c.body)+len(p) > limit {
			h.failure(reply, "chunked message too long")
			c.body, c.dropped = nil, true
		}
		if !c.dropped {
			c.body = append(c.body, p...)
		}
		if more {
			if c.id == "" {
				c.mime = mime
			}
			c.verb, c.id = verb, id
			return
		}
		p, mime = c.body, c.mime
		dropped := c.dropped
		*c = surfaceChunk{}
		if dropped {
			return
		}
	}
	if verb == 'b' {
		if h.negotiated {
			h.addBlob(p, mime, reply, publish)
		}
		return
	}
	h.message(verb, p, reply, publish)
}
