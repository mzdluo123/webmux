//go:build linux

package procpeek

import (
	"bytes"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
)

var sleepCommandBytes = []byte("sleep")

// Processes reads the process table once per probe, not once per session.
// Commands may include spaces or ')'.
func Processes() Table {
	dir, err := os.Open("/proc")
	if err != nil {
		return nil
	}
	defer func() { _ = dir.Close() }()
	names, err := dir.Readdirnames(-1)
	if err != nil {
		return nil
	}
	table := make(Table, len(names))
	var buf [1024]byte
	for _, name := range names {
		pid, ok := parsePositiveIntString(name)
		if !ok {
			continue
		}
		data, ok := readProcStatFile(name, buf[:])
		if !ok {
			continue
		}
		if state, _, ok := parseProcStat(data); ok {
			table[pid] = state
		}
	}
	return table
}

func readProcStatFile(pidName string, buf []byte) ([]byte, bool) {
	f, err := os.Open("/proc/" + pidName + "/stat")
	if err != nil {
		return nil, false
	}
	n := 0
	for n < len(buf) {
		r, readErr := f.Read(buf[n:])
		n += r
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = f.Close()
			return nil, false
		}
	}
	_ = f.Close()
	if n == len(buf) {
		data, err := os.ReadFile("/proc/" + pidName + "/stat")
		if err != nil {
			return nil, false
		}
		return data, true
	}
	return buf[:n], n > 0
}

// parseProcStat extracts state, ppid, sid, starttime and sleep-command status
// from /proc/<pid>/stat without heap allocations.
func parseProcStat(data []byte) (State, []byte, bool) {
	end := bytes.LastIndexByte(data, ')')
	if end < 0 {
		return State{}, nil, false
	}
	var state State
	var startRaw []byte
	rest := data[end+1:]
	i := 0
	n := len(rest)
	for field := 0; field <= 19; field++ {
		for i < n && isASCIISpace(rest[i]) {
			i++
		}
		if i >= n {
			return State{}, nil, false
		}
		start := i
		for i < n && !isASCIISpace(rest[i]) {
			i++
		}
		tok := rest[start:i]
		switch field {
		case 0:
			if len(tok) != 1 {
				return State{}, nil, false
			}
			state.State = tok[0]
		case 1:
			ppid, ok := parseSignedIntBytes(tok)
			if !ok {
				return State{}, nil, false
			}
			state.PPID = ppid
		case 3:
			sid, ok := parseSignedIntBytes(tok)
			if !ok {
				return State{}, nil, false
			}
			state.SID = sid
		case 19:
			v, ok := parseUint64Bytes(tok)
			if !ok {
				return State{}, nil, false
			}
			state.Start = v
			startRaw = tok
		}
	}
	if open := bytes.IndexByte(data[:end], '('); open >= 0 && bytes.Equal(data[open+1:end], sleepCommandBytes) {
		state.Timer = true
	}
	return state, startRaw, true
}

func isASCIISpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\v' || b == '\f'
}

func parsePositiveIntString(s string) (int, bool) {
	if len(s) == 0 || s[0] < '0' || s[0] > '9' {
		return 0, false
	}
	v := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		d := int(c - '0')
		if v > (math.MaxInt-d)/10 {
			return 0, false
		}
		v = v*10 + d
	}
	return v, true
}

func parseSignedIntBytes(b []byte) (int, bool) {
	if len(b) == 0 {
		return 0, false
	}
	neg := false
	i := 0
	if b[0] == '-' {
		neg = true
		i = 1
		if len(b) == 1 {
			return 0, false
		}
	}
	maxVal := uint64(math.MaxInt)
	if neg {
		maxVal++
	}
	var u uint64
	for ; i < len(b); i++ {
		c := b[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		d := uint64(c - '0')
		if u > (maxVal-d)/10 {
			return 0, false
		}
		u = u*10 + d
	}
	if neg {
		if u == uint64(math.MaxInt)+1 {
			return math.MinInt, true
		}
		return -int(u), true
	}
	return int(u), true
}

func parseUint64Bytes(b []byte) (uint64, bool) {
	if len(b) == 0 {
		return 0, false
	}
	var v uint64
	for _, c := range b {
		if c < '0' || c > '9' {
			return 0, false
		}
		d := uint64(c - '0')
		if v > (^uint64(0)-d)/10 {
			return 0, false
		}
		v = v*10 + d
	}
	return v, true
}

func enrichTimer(pid int, state State) State {
	if state.Timer || state.State != 'S' {
		return state
	}
	name, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "wchan"))
	if err == nil && timerWait(string(name)) {
		state.Timer = true
	}
	return state
}

// SessionMarked reports whether pid's environment contains the exact entry.
func SessionMarked(pid int, marker []byte) bool {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/environ")
	if err != nil {
		return false
	}
	for len(data) > 0 {
		value, rest, _ := bytes.Cut(data, []byte{0})
		if bytes.Equal(value, marker) {
			return true
		}
		data = rest
	}
	return false
}
