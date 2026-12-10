//go:build windows

package procpeek

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	statusStillActive = 259
	maxLongPathUTF16  = 32768
)

// State describes a process entry in a Windows process snapshot.
type State struct {
	PPID  int
	State byte
	SID   int
	Start uint64
	Timer bool
}

// Table maps PID to its sampled State.
type Table map[int]State

// Snapshot indexes parent-child relationships from one Table.
type Snapshot struct {
	table    Table
	children map[int][]int
}

func filetimeTicks(ft windows.Filetime) uint64 {
	return uint64(ft.HighDateTime)<<32 | uint64(ft.LowDateTime)
}

func openLiveProcess(pid int) (windows.Handle, bool) {
	if pid <= 0 {
		return 0, false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, uint32(pid))
	if err == nil {
		r, waitErr := windows.WaitForSingleObject(h, 0)
		if waitErr == nil && r == uint32(windows.WAIT_TIMEOUT) {
			return h, true
		}
		_ = windows.CloseHandle(h)
		return 0, false
	}
	h, err = windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return 0, false
	}
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil || code != statusStillActive {
		_ = windows.CloseHandle(h)
		return 0, false
	}
	return h, true
}

func processStartTicks(pid int) uint64 {
	h, ok := openLiveProcess(pid)
	if !ok {
		return 0
	}
	defer func() { _ = windows.CloseHandle(h) }()
	var creation, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &creation, &exit, &kernel, &user); err != nil {
		return 0
	}
	return filetimeTicks(creation)
}

// Processes captures the live process table via Toolhelp32. Creation
// timestamps are queried lazily during parent-child traversal so polling does
// not open every unrelated process handle on the host.
func Processes() Table {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer func() { _ = windows.CloseHandle(snap) }()

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snap, &entry); err != nil {
		return nil
	}
	table := make(Table)
	for {
		pid := int(entry.ProcessID)
		if pid > 0 {
			table[pid] = State{
				PPID: int(entry.ParentProcessID),
			}
		}
		if err := windows.Process32Next(snap, &entry); err != nil {
			break
		}
	}
	return table
}

// NewSnapshot indexes t by parent PID for Children and Tree traversal,
// discarding parent->child links where pre-populated creation timestamps show
// the child predates its recorded PPID (Windows PID reuse).
func NewSnapshot(t Table) Snapshot {
	children := make(map[int][]int, len(t))
	for pid, st := range t {
		if st.PPID <= 0 || st.PPID == pid {
			continue
		}
		if parent, ok := t[st.PPID]; ok && parent.Start > 0 && st.Start > 0 && st.Start < parent.Start {
			continue
		}
		children[st.PPID] = append(children[st.PPID], pid)
	}
	return Snapshot{table: t, children: children}
}

func (s Snapshot) startTicks(pid int, cache map[int]uint64) uint64 {
	if st, ok := s.table[pid]; ok && st.Start > 0 {
		return st.Start
	}
	if cached, ok := cache[pid]; ok {
		return cached
	}
	ticks := processStartTicks(pid)
	cache[pid] = ticks
	return ticks
}

func (s Snapshot) validChildren(parent int, cache map[int]uint64) []int {
	raw := s.children[parent]
	if len(raw) == 0 {
		return nil
	}
	parentStart := s.startTicks(parent, cache)
	out := make([]int, 0, len(raw))
	for _, child := range raw {
		if parentStart > 0 {
			childStart := s.startTicks(child, cache)
			if childStart > 0 && childStart < parentStart {
				continue
			}
		}
		out = append(out, child)
	}
	return out
}

// Children returns the direct child PIDs of pid, filtering out PID-reused links.
func (s Snapshot) Children(pid int) []int {
	return s.validChildren(pid, make(map[int]uint64))
}

// Tree returns pid and all of its descendant PIDs, each once.
func (s Snapshot) Tree(pid int) []int {
	if pid <= 0 {
		return nil
	}
	if _, ok := s.table[pid]; !ok {
		return nil
	}
	starts := make(map[int]uint64)
	seen := map[int]bool{pid: true}
	queue := []int{pid}
	for i := 0; i < len(queue); i++ {
		cur := queue[i]
		for _, child := range s.validChildren(cur, starts) {
			if !seen[child] {
				seen[child] = true
				queue = append(queue, child)
			}
		}
	}
	return queue
}

func (Snapshot) ForegroundBlocked(int) bool { return false }
func (Snapshot) AwaitingInput(int) bool     { return false }

func queryImagePath(h windows.Handle) (string, bool) {
	for n := 260; n <= maxLongPathUTF16; n *= 2 {
		buf := make([]uint16, n)
		size := uint32(len(buf))
		err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size)
		if err == nil && size > 0 {
			return windows.UTF16ToString(buf[:size]), true
		}
		if !errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) {
			return "", false
		}
	}
	return "", false
}

func queryProcessImageAndStart(pid int) (exe string, startNS int64, hasStart bool, ok bool) {
	h, live := openLiveProcess(pid)
	if !live {
		return "", 0, false, false
	}
	defer func() { _ = windows.CloseHandle(h) }()
	full, ok := queryImagePath(h)
	if !ok {
		return "", 0, false, false
	}
	exe = filepath.Base(full)
	var creation, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &creation, &exit, &kernel, &user); err != nil {
		return exe, 0, false, true
	}
	return exe, creation.Nanoseconds(), true, true
}

// RootProcess returns the executable base name of pid (and working directory
// when querying the current process).
func RootProcess(pid int) (exe, cwd string) {
	exe, _, _, ok := queryProcessImageAndStart(pid)
	if !ok {
		return "", ""
	}
	if pid == os.Getpid() {
		cwd, _ = os.Getwd()
	}
	return exe, cwd
}

func processFacts(pid int) (ProcessFacts, bool) {
	exe, startNS, hasStart, ok := queryProcessImageAndStart(pid)
	if !ok || !hasStart || startNS <= 0 || exe == "" {
		return ProcessFacts{}, false
	}
	cwd := ""
	if pid == os.Getpid() {
		cwd, _ = os.Getwd()
	}
	return ProcessFacts{
		PID:        pid,
		Executable: exe,
		Cwd:        cwd,
		Start:      strconv.FormatInt(startNS, 10),
		Domain:     "windows",
	}, true
}

// RunChildren returns the executable base names of pid's direct children.
func RunChildren(pid int) []string {
	snapshot := NewSnapshot(Processes())
	var names []string
	for _, child := range snapshot.Children(pid) {
		if exe, _ := RootProcess(child); exe != "" {
			names = append(names, exe)
		}
	}
	return names
}

// RunOpenFiles is not populated on Windows; adapters fall back to session APIs.
func RunOpenFiles(int) []string { return nil }

// ProcessTree returns pid and its descendant processes, each once.
func ProcessTree(pid int) []int {
	return NewSnapshot(Processes()).Tree(pid)
}

func SessionMarked(int, []byte) bool { return false }
