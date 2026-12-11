package ptycore

import "bytes"

const (
	// ProgramStatusReply answers the OSC 7501 capability query.
	ProgramStatusReply = "\x1b]7501;?:states=idle,working,done,blocked,error:kinds=permission,question,auth\x1b\\"
	// PrimaryAttrsReply is the baseline DA1 reply matching xterm.js.
	PrimaryAttrsReply = "\x1b[?1;2c"

	maxProbePayload = 64
)

var (
	ProgramStatusReplyBytes = []byte(ProgramStatusReply)
	PrimaryAttrsReplyBytes  = []byte(PrimaryAttrsReply)
	osc7501Probe            = []byte("7501;?")
)

// ProbeScanner detects OSC 7501;? capability probes and CSI c / CSI 0 c DA1
// queries across arbitrary read chunk boundaries while ignoring bytes inside
// DCS, SOS, PM and APC strings.
type ProbeScanner struct {
	state    byte
	buf      []byte
	overflow bool
}

const (
	probeGround byte = iota
	probeEscape
	probeOSC
	probeOSCEscape
	probeString
	probeStringEscape
	probeCSI
	probeCSIZero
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

// Feed scans p and invokes onProgramStatusProbe and onPrimaryAttrs in stream order.
func (s *ProbeScanner) Feed(p []byte, onProgramStatusProbe, onPrimaryAttrs func()) {
	for i := 0; i < len(p); {
		switch s.state {
		case probeGround:
			idx := bytes.IndexByte(p[i:], 27)
			if idx < 0 {
				return
			}
			i += idx + 1
			s.state = probeEscape
		case probeEscape:
			b := p[i]
			i++
			switch b {
			case '[':
				s.state = probeCSI
			case ']':
				s.state = probeOSC
				s.buf = s.buf[:0]
				s.overflow = false
			case 'P', 'X', '^', '_':
				s.state = probeString
			case 27:
			default:
				s.state = probeGround
			}
		case probeCSI, probeCSIZero:
			b := p[i]
			i++
			switch {
			case b == 'c':
				s.state = probeGround
				if onPrimaryAttrs != nil {
					onPrimaryAttrs()
				}
			case b == '0' && s.state == probeCSI:
				s.state = probeCSIZero
			case b == 27:
				s.state = probeEscape
			default:
				s.state = probeGround
			}
		case probeOSC:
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
				s.finish(onProgramStatusProbe)
			} else {
				s.state = probeOSCEscape
			}
		case probeOSCEscape:
			b := p[i]
			i++
			if b == '\\' {
				s.finish(onProgramStatusProbe)
			} else {
				s.append(27)
				s.append(b)
				s.state = probeOSC
			}
		case probeString:
			idx := bytes.IndexByte(p[i:], 27)
			if idx < 0 {
				return
			}
			i += idx + 1
			s.state = probeStringEscape
		case probeStringEscape:
			b := p[i]
			i++
			switch b {
			case '\\':
				s.state = probeGround
			case 27:
			default:
				s.state = probeString
			}
		}
	}
}

func (s *ProbeScanner) append(b byte) {
	if len(s.buf) < maxProbePayload {
		s.buf = append(s.buf, b)
	} else {
		s.overflow = true
	}
}

func (s *ProbeScanner) appendBytes(p []byte) {
	if s.overflow {
		return
	}
	rem := maxProbePayload - len(s.buf)
	if len(p) <= rem {
		s.buf = append(s.buf, p...)
		return
	}
	if rem > 0 {
		s.buf = append(s.buf, p[:rem]...)
	}
	s.overflow = true
}

func (s *ProbeScanner) finish(onProgramStatusProbe func()) {
	s.state = probeGround
	if !s.overflow && bytes.Equal(s.buf, osc7501Probe) && onProgramStatusProbe != nil {
		onProgramStatusProbe()
	}
}
