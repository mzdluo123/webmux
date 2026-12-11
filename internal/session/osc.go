package session

import (
	"bytes"
	"strings"
)

const (
	maxSignalPayload = 4096
	maxTitlePayload  = 512
	maxCwdPath       = 4096
	maxCwdHost       = 255
	warpAgentTitle   = "warp://cli-agent"
	// Identity field bounds: IDs and names, and directories.
	maxIdentityName = 128
	maxIdentityCwd  = 4096
	// OSC 7501 id bounds: segments, their length, and the whole id.
	maxProgramIDSegments = 8
	maxProgramIDSegment  = 64
	maxProgramID         = 128
)

// SignalHandler receives terminal side-channel signals. Nil fields are ignored.
// Notification text and event bodies are deliberately not passed on: only
// their presence and the structured event name may influence session state.
type SignalHandler struct {
	Title  func(string)
	Bell   func()
	Notify func()
	Event  func(string)
	Cwd    func(path, host string)
	// ProgramStatus receives an OSC 7501 root record's state and kind; kind
	// is empty unless it is permission, question or auth. Probe receives the
	// OSC 7501 capability query. Prompt receives OSC 133;A and Reset a full
	// reset (RIS); both may end a program's records.
	ProgramStatus func(state, kind string)
	Probe         func()
	Prompt        func()
	Reset         func()
	// Identity receives bounded, printable identity fields of a valid Warp
	// cli-agent event or OSC 7501 report; only the signal fields that report
	// carried are set. It runs alongside, never instead of, the handlers
	// above, and the fields must not influence attention or status.
	Identity     func(Identity)
	primaryAttrs func()
}

// OSCScanner is incremental and bounded, including across split ST terminators.
// Besides OSC titles and notifications it tracks DCS/SOS/PM/APC strings so a
// BEL inside them is not mistaken for a bare bell.
type OSCScanner struct {
	state    byte
	buf      []byte
	overflow bool
}

const (
	scanGround byte = iota
	scanEscape
	scanOSC
	scanOSCEscape
	scanString
	scanStringEscape
	scanCSI
	scanCSIZero
)

var (
	osc0Prefix         = []byte("0;")
	osc2Prefix         = []byte("2;")
	osc7Prefix         = []byte("7;")
	osc9Prefix         = []byte("9;")
	osc7501Probe       = []byte("7501;?")
	osc7501Prefix      = []byte("7501;")
	osc133Prompt       = []byte("133;A")
	osc133PromptPrefix = []byte("133;A;")
	osc777NotifyPrefix = []byte("777;notify;")
)

func indexByteEither(p []byte, a, b byte) int {
	ia := bytes.IndexByte(p, a)
	if ia >= 0 {
		if ib := bytes.IndexByte(p[:ia], b); ib >= 0 {
			return ib
		}
		return ia
	}
	return bytes.IndexByte(p, b)
}

func (s *OSCScanner) Feed(p []byte, h *SignalHandler) {
	for i := 0; i < len(p); {
		switch s.state {
		case scanGround:
			rest := p[i:]
			idx := indexByteEither(rest, 27, 7)
			if idx < 0 {
				return
			}
			b := rest[idx]
			i += idx + 1
			if b == 27 {
				s.state = scanEscape
			} else if h.Bell != nil {
				h.Bell()
			}
		case scanEscape:
			b := p[i]
			i++
			switch b {
			case '[':
				s.state = scanCSI
			case ']':
				s.state = scanOSC
				s.buf = s.buf[:0]
				s.overflow = false
			case 'P', 'X', '^', '_':
				s.state = scanString
			case 'c':
				s.state = scanGround
				if h.Reset != nil {
					h.Reset()
				}
			case 27:
			case 7:
				s.state = scanGround
				if h.Bell != nil {
					h.Bell()
				}
			default:
				s.state = scanGround
			}
		case scanCSI, scanCSIZero:
			b := p[i]
			i++
			switch {
			case b == 'c':
				s.state = scanGround
				if h.primaryAttrs != nil {
					h.primaryAttrs()
				}
			case b == '0' && s.state == scanCSI:
				s.state = scanCSIZero
			case b == 27:
				s.state = scanEscape
			case b == 7:
				s.state = scanGround
				if h.Bell != nil {
					h.Bell()
				}
			default:
				s.state = scanGround
			}
		case scanOSC:
			rest := p[i:]
			idx := indexByteEither(rest, 27, 7)
			if idx < 0 {
				s.appendBytes(rest)
				return
			}
			if idx > 0 {
				s.appendBytes(rest[:idx])
			}
			b := rest[idx]
			i += idx + 1
			if b == 7 {
				s.finish(h)
			} else {
				s.state = scanOSCEscape
			}
		case scanOSCEscape:
			b := p[i]
			i++
			if b == '\\' {
				s.finish(h)
			} else {
				s.append(27)
				s.append(b)
				s.state = scanOSC
			}
		case scanString:
			idx := bytes.IndexByte(p[i:], 27)
			if idx < 0 {
				return
			}
			i += idx + 1
			s.state = scanStringEscape
		case scanStringEscape:
			b := p[i]
			i++
			switch b {
			case '\\':
				s.state = scanGround
			case 27:
			default:
				s.state = scanString
			}
		}
	}
}
func (s *OSCScanner) append(b byte) {
	if len(s.buf) < maxSignalPayload {
		s.buf = append(s.buf, b)
	} else {
		s.overflow = true
	}
}
func (s *OSCScanner) appendBytes(p []byte) {
	if s.overflow {
		return
	}
	rem := maxSignalPayload - len(s.buf)
	if len(p) <= rem {
		s.buf = append(s.buf, p...)
		return
	}
	if rem > 0 {
		s.buf = append(s.buf, p[:rem]...)
	}
	s.overflow = true
}
func (s *OSCScanner) finish(h *SignalHandler) {
	s.state = scanGround
	if s.overflow {
		return
	}
	buf := s.buf
	switch {
	case bytes.HasPrefix(buf, osc0Prefix) || bytes.HasPrefix(buf, osc2Prefix):
		if len(buf) <= maxTitlePayload && h.Title != nil {
			h.Title(string(bytes.TrimSpace(buf[2:])))
		}
	case bytes.HasPrefix(buf, osc7Prefix):
		if h.Cwd != nil {
			if path, host, ok := parseOSC7(string(buf[2:])); ok {
				h.Cwd(path, host)
			}
		}
	case bytes.HasPrefix(buf, osc9Prefix):
		if h.Notify != nil && !numericSubcommandBytes(buf[2:]) {
			h.Notify()
		}
	case bytes.Equal(buf, osc7501Probe):
		if h.Probe != nil {
			h.Probe()
		}
	case bytes.HasPrefix(buf, osc7501Prefix):
		report, ok := parseProgramReport(string(buf[len(osc7501Prefix):]))
		if !ok {
			return
		}
		if report.childID != "" {
			// A child record never changes the root record.
			if h.Identity != nil {
				h.Identity(Identity{ProgramChildID: report.childID})
			}
			return
		}
		if h.ProgramStatus != nil {
			h.ProgramStatus(report.state, report.kind)
		}
		if report.app != "" && h.Identity != nil {
			h.Identity(Identity{ProgramApp: report.app})
		}
	case bytes.Equal(buf, osc133Prompt) || bytes.HasPrefix(buf, osc133PromptPrefix):
		if h.Prompt != nil {
			h.Prompt()
		}
	case bytes.HasPrefix(buf, osc777NotifyPrefix):
		title, body, _ := strings.Cut(string(buf[len(osc777NotifyPrefix):]), ";")
		if title != warpAgentTitle {
			if h.Notify != nil {
				h.Notify()
			}
			return
		}
		event, identity, ok := agentEvent(body)
		if !ok {
			return
		}
		if identity != (Identity{}) && h.Identity != nil {
			h.Identity(identity)
		}
		if h.Event != nil {
			h.Event(event)
		}
	}
}
