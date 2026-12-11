//go:build linux

package procpeek

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"maps"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
)

// ListeningPortsSupported reports whether Info.ListeningPorts is detected on
// this platform.
const ListeningPortsSupported = true

// tcpListen is the LISTEN state in /proc/net/tcp{,6}.
const tcpListen = "0A"

// PortScanner maps listening sockets to session process trees. It keeps the
// previous scan: unchanged LISTEN sockets and process trees cannot hold
// different ports, so their descriptors are not read again.
type PortScanner struct {
	listen map[uint64]int
	trees  map[int][]int
	found  map[int][]ListeningPort
}

// Scan returns the listening sockets of each root's process tree, root
// first, keyed by root PID.
func (p *PortScanner) Scan(snapshot Snapshot, roots []int) map[int][]ListeningPort {
	listen := make(map[uint64]int)
	for _, name := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		// tcp6 is absent when IPv6 is disabled.
		if data, err := os.ReadFile(name); err == nil {
			parseProcNetTCP(data, listen)
		}
	}
	trees := make(map[int][]int, len(roots))
	for _, root := range roots {
		trees[root] = snapshot.Tree(root)
	}
	if p.found != nil && maps.Equal(listen, p.listen) && maps.EqualFunc(trees, p.trees, slices.Equal[[]int]) {
		return p.found
	}
	found := make(map[int][]ListeningPort, len(trees))
	if len(listen) > 0 {
		for root, pids := range trees {
			found[root] = socketPorts(pids, listen)
		}
	}
	p.listen, p.trees, p.found = listen, trees, found
	return found
}

// socketPorts lists the sockets in listen that pids hold, in pids order.
func socketPorts(pids []int, listen map[uint64]int) []ListeningPort {
	var ports []ListeningPort
	for _, pid := range pids {
		dir := "/proc/" + strconv.Itoa(pid) + "/fd/"
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		process, named := "", false
		for _, entry := range entries {
			link, err := os.Readlink(dir + entry.Name())
			if err != nil {
				continue
			}
			inode, ok := strings.CutPrefix(link, "socket:[")
			if !ok {
				continue
			}
			number, err := strconv.ParseUint(strings.TrimSuffix(inode, "]"), 10, 64)
			if err != nil {
				continue
			}
			port, ok := listen[number]
			if !ok {
				continue
			}
			if !named {
				process, _ = RootProcess(pid)
				named = true
			}
			ports = append(ports, ListeningPort{Port: port, Process: process})
		}
	}
	return ports
}

// parseProcNetTCP adds the inode and port of every LISTEN socket on a
// loopback or wildcard address in a /proc/net/tcp or tcp6 table to listen.
func parseProcNetTCP(data []byte, listen map[uint64]int) {
	for len(data) > 0 {
		var line []byte
		if nl := bytes.IndexByte(data, '\n'); nl >= 0 {
			line = data[:nl]
			data = data[nl+1:]
		} else {
			line = data
			data = nil
		}
		// sl local_address rem_address st tx:rx tr:when retrnsmt uid timeout inode
		var localAddr, inodeTok []byte
		i := 0
		n := len(line)
		isListen := false
		for field := 0; field <= 9; field++ {
			for i < n && isASCIISpace(line[i]) {
				i++
			}
			if i >= n {
				isListen = false
				break
			}
			start := i
			for i < n && !isASCIISpace(line[i]) {
				i++
			}
			tok := line[start:i]
			switch field {
			case 1:
				localAddr = tok
			case 3:
				if len(tok) != len(tcpListen) || tok[0] != tcpListen[0] || tok[1] != tcpListen[1] {
					isListen = false
					field = 10 // stop scanning non-LISTEN lines immediately
					break
				}
				isListen = true
			case 9:
				inodeTok = tok
			}
		}
		if !isListen || len(inodeTok) == 0 {
			continue
		}
		host, portHex, ok := bytes.Cut(localAddr, []byte{':'})
		if !ok {
			continue
		}
		addr, ok := procNetAddr(host)
		if !ok || !localListener(addr) {
			continue
		}
		port, ok := parseHexUint16Bytes(portHex)
		if !ok || port == 0 {
			continue
		}
		inode, ok := parseUint64Bytes(inodeTok)
		if !ok || inode == 0 {
			continue
		}
		listen[inode] = int(port)
	}
}

func parseHexUint16Bytes(b []byte) (uint16, bool) {
	if len(b) == 0 || len(b) > 4 {
		return 0, false
	}
	var v uint16
	for _, c := range b {
		var d uint16
		switch {
		case c >= '0' && c <= '9':
			d = uint16(c - '0')
		case c >= 'a' && c <= 'f':
			d = uint16(c - 'a' + 10)
		case c >= 'A' && c <= 'F':
			d = uint16(c - 'A' + 10)
		default:
			return 0, false
		}
		v = (v << 4) | d
	}
	return v, true
}

// procNetAddr decodes a /proc/net address: the kernel prints each 32-bit
// word of the network-order address as a host-order hex number.
func procNetAddr(s []byte) (netip.Addr, bool) {
	if len(s) != 8 && len(s) != 32 {
		return netip.Addr{}, false
	}
	var raw [16]byte
	n, err := hex.Decode(raw[:], s)
	if err != nil || (n != 4 && n != 16) {
		return netip.Addr{}, false
	}
	for i := 0; i < n; i += 4 {
		binary.NativeEndian.PutUint32(raw[i:], binary.BigEndian.Uint32(raw[i:]))
	}
	if n == 4 {
		return netip.AddrFrom4([4]byte(raw[:4])), true
	}
	return netip.AddrFrom16(raw), true
}
