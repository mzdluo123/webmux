//go:build windows

package traysys

import (
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	cchRmSessionKey  = 32
	cchRmMaxAppName  = 255
	cchRmMaxSvcName  = 63
	rmForceShutdown  = 0x1
	errorMoreData    = windows.ERROR_MORE_DATA
	serviceQueryConf = windows.SERVICE_QUERY_CONFIG
)

var (
	modRstrtmgr             = windows.NewLazySystemDLL("rstrtmgr.dll")
	procRmStartSession      = modRstrtmgr.NewProc("RmStartSession")
	procRmRegisterResources = modRstrtmgr.NewProc("RmRegisterResources")
	procRmGetList           = modRstrtmgr.NewProc("RmGetList")
	procRmShutdown          = modRstrtmgr.NewProc("RmShutdown")
	procRmEndSession        = modRstrtmgr.NewProc("RmEndSession")
)

type rmUniqueProcess struct {
	ProcessID        uint32
	ProcessStartTime windows.Filetime
}

type rmProcessInfo struct {
	Process          rmUniqueProcess
	AppName          [cchRmMaxAppName + 1]uint16
	ServiceShortName [cchRmMaxSvcName + 1]uint16
	ApplicationType  uint32
	AppStatus        uint32
	TSSessionID      uint32
	Restartable      int32
}

// UnlockDirOptions configures `webmux-tray unlock-dir`.
type UnlockDirOptions struct {
	Dir           string
	Services      []string
	ExcludePID    uint32
	StopKeepalive bool
}

type stringListFlag []string

func (s *stringListFlag) String() string { return strings.Join(*s, ",") }
func (s *stringListFlag) Set(v string) error {
	if v = strings.TrimSpace(v); v != "" {
		*s = append(*s, v)
	}
	return nil
}

// ParseUnlockDir parses flags and target directory for `webmux-tray unlock-dir`.
func ParseUnlockDir(args []string) (UnlockDirOptions, error) {
	var opts UnlockDirOptions
	var svcs stringListFlag
	var exclude uint
	fs := flag.NewFlagSet("unlock-dir", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Var(&svcs, "service", "")
	fs.UintVar(&exclude, "exclude-pid", 0, "")
	fs.BoolVar(&opts.StopKeepalive, "stop-keepalive", false, "")
	if err := fs.Parse(args); err != nil {
		return UnlockDirOptions{}, err
	}
	if fs.NArg() != 1 || strings.TrimSpace(fs.Arg(0)) == "" {
		return UnlockDirOptions{}, errors.New("unlock-dir requires exact target directory")
	}
	absDir, err := filepath.Abs(fs.Arg(0))
	if err != nil {
		return UnlockDirOptions{}, err
	}
	opts.Dir = absDir
	opts.Services = svcs
	opts.ExcludePID = uint32(exclude)
	return opts, nil
}

// UnlockDirCommand runs `webmux-tray unlock-dir` and returns exit code 0 on success.
func UnlockDirCommand(args []string, stopKeepalive func() error) int {
	opts, err := ParseUnlockDir(args)
	if err != nil {
		return 2
	}
	if err := UnlockInstallDir(opts, stopKeepalive); err != nil {
		return 1
	}
	return 0
}

// UnlockInstallDir gracefully signals running WebMux trays/services, then
// forcefully terminates remaining processes running inside opts.Dir, any
// unresponsive user tray holding the tray instance mutex, and any external
// processes locking target files inside opts.Dir via Windows Restart Manager.
func UnlockInstallDir(opts UnlockDirOptions, stopKeepalive func() error) error {
	selfPID := windows.GetCurrentProcessId()
	parentPID := uint32(os.Getppid())
	isProtectedPID := func(pid uint32) bool {
		return pid == 0 || pid == selfPID || pid == parentPID || (opts.ExcludePID != 0 && pid == opts.ExcludePID)
	}

	// 1. Signal user tray to quit gracefully, then force-terminate any remaining
	// user tray holding Local\WebMuxTray-<SID> (even if started from another path).
	if sid, err := userSID(); err == nil {
		mName := instanceName(sid)
		if mutexExists(mName) {
			signal(quitName(sid))
			deadline := time.Now().Add(1500 * time.Millisecond)
			for mutexExists(mName) && time.Now().Before(deadline) {
				time.Sleep(80 * time.Millisecond)
			}
			if mutexExists(mName) {
				killMatchingProcesses(isProtectedPID, func(img string) bool {
					base := strings.ToLower(filepath.Base(img))
					return base == "webmux-tray.exe" ||
						(strings.HasPrefix(base, "webmux-") && strings.Contains(base, "tray") && strings.HasSuffix(base, ".exe"))
				})
				deadline = time.Now().Add(1500 * time.Millisecond)
				for mutexExists(mName) && time.Now().Before(deadline) {
					time.Sleep(80 * time.Millisecond)
				}
			}
		}
	}

	if opts.StopKeepalive && stopKeepalive != nil {
		_ = stopKeepalive()
	}

	// 2. Stop known or requested Windows services whose binary resides in opts.Dir.
	stopServicesInDir(opts.Dir, opts.Services, isProtectedPID)

	// 3. Terminate any process whose executable image lives under opts.Dir.
	killMatchingProcesses(isProtectedPID, func(img string) bool {
		return pathWithinDir(img, opts.Dir)
	})

	// 4. Use Windows Restart Manager (rstrtmgr.dll) to detect and forcefully close
	// any external process holding file handles/locks on target files in opts.Dir.
	targets := collectTargetFiles(opts.Dir)
	if len(targets) > 0 {
		forceUnlockWithRestartManager(targets, isProtectedPID)
		clearReadOnlyAttributes(targets)
		waitForWritableTargets(targets, 3*time.Second)
	}
	return nil
}

func pathWithinDir(candidate, dir string) bool {
	if SamePath(filepath.Dir(candidate), dir) {
		return true
	}
	cleanCand := strings.ToLower(strings.TrimRight(filepath.Clean(candidate), `\`))
	cleanDir := strings.ToLower(strings.TrimRight(filepath.Clean(dir), `\`)) + `\`
	return strings.HasPrefix(cleanCand, cleanDir)
}

func collectTargetFiles(dir string) []string {
	seen := make(map[string]struct{})
	var out []string
	add := func(p string) {
		if _, err := os.Lstat(p); err != nil {
			return
		}
		key := strings.ToLower(filepath.Clean(p))
		if _, ok := seen[key]; !ok {
			seen[key] = struct{}{}
			out = append(out, p)
		}
	}
	for _, name := range []string{
		"webmux-tray.exe",
		"webmux-tray.exe.old",
		"webmux.exe",
		"webmux.exe.old",
		"uninstall.exe",
	} {
		add(filepath.Join(dir, name))
	}
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				add(filepath.Join(dir, e.Name()))
			}
		}
	}
	return out
}

func killMatchingProcesses(isProtected func(uint32) bool, matchImage func(string) bool) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return
	}
	defer func() { _ = windows.CloseHandle(snap) }()

	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	var waitHandles []windows.Handle
	for err := windows.Process32First(snap, &entry); err == nil; err = windows.Process32Next(snap, &entry) {
		pid := entry.ProcessID
		if isProtected(pid) {
			continue
		}
		qh, openErr := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
		if openErr != nil {
			continue
		}
		var buf [windows.MAX_PATH * 4]uint16
		n := uint32(len(buf))
		qErr := windows.QueryFullProcessImageName(qh, 0, &buf[0], &n)
		_ = windows.CloseHandle(qh)
		if qErr != nil || !matchImage(windows.UTF16ToString(buf[:n])) {
			continue
		}
		if th, tErr := terminateAndOpenWait(pid); tErr == nil && th != 0 {
			waitHandles = append(waitHandles, th)
		}
	}
	waitAndCloseHandles(waitHandles, 2*time.Second)
}

func terminateAndOpenWait(pid uint32) (windows.Handle, error) {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, pid)
	if err != nil {
		if th, tErr := windows.OpenProcess(windows.PROCESS_TERMINATE, false, pid); tErr == nil {
			_ = windows.TerminateProcess(th, 1)
			_ = windows.CloseHandle(th)
		}
		return 0, err
	}
	_ = windows.TerminateProcess(h, 1)
	return h, nil
}

func waitAndCloseHandles(handles []windows.Handle, timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for _, h := range handles {
		rem := time.Until(deadline)
		if rem < 0 {
			rem = 0
		}
		_, _ = windows.WaitForSingleObject(h, uint32(rem.Milliseconds()))
		_ = windows.CloseHandle(h)
	}
}

func forceUnlockWithRestartManager(files []string, isProtected func(uint32) bool) {
	if modRstrtmgr.Load() != nil {
		return
	}
	var session uint32
	var sessionKey [cchRmSessionKey + 1]uint16
	r1, _, _ := procRmStartSession.Call(
		uintptr(unsafe.Pointer(&session)),
		0,
		uintptr(unsafe.Pointer(&sessionKey[0])),
	)
	if r1 != 0 {
		return
	}
	defer func() { _, _, _ = procRmEndSession.Call(uintptr(session)) }()

	ptrs := make([]*uint16, 0, len(files))
	for _, f := range files {
		if p, err := windows.UTF16PtrFromString(f); err == nil {
			ptrs = append(ptrs, p)
		}
	}
	if len(ptrs) == 0 {
		return
	}
	r1, _, _ = procRmRegisterResources.Call(
		uintptr(session),
		uintptr(len(ptrs)),
		uintptr(unsafe.Pointer(&ptrs[0])),
		0, 0, 0, 0,
	)
	if r1 != 0 {
		return
	}

	var needed, count, reasons uint32
	var infos []rmProcessInfo
	for range 4 {
		var infoPtr uintptr
		if len(infos) > 0 {
			infoPtr = uintptr(unsafe.Pointer(&infos[0]))
		}
		count = uint32(len(infos))
		r1, _, _ = procRmGetList.Call(
			uintptr(session),
			uintptr(unsafe.Pointer(&needed)),
			uintptr(unsafe.Pointer(&count)),
			infoPtr,
			uintptr(unsafe.Pointer(&reasons)),
		)
		if r1 == 0 {
			infos = infos[:count]
			break
		}
		if windows.Errno(r1) != errorMoreData || needed == 0 {
			return
		}
		infos = make([]rmProcessInfo, needed+4)
	}
	if len(infos) == 0 {
		return
	}

	var waitHandles []windows.Handle
	allSafeForRmShutdown := true
	for i := range infos {
		pid := infos[i].Process.ProcessID
		if isProtected(pid) {
			allSafeForRmShutdown = false
			continue
		}
		if th, err := terminateAndOpenWait(pid); err == nil && th != 0 {
			waitHandles = append(waitHandles, th)
		}
	}
	if allSafeForRmShutdown {
		_, _, _ = procRmShutdown.Call(uintptr(session), rmForceShutdown, 0)
	}
	waitAndCloseHandles(waitHandles, 2*time.Second)
}

func stopServicesInDir(dir string, extra []string, isProtected func(uint32) bool) {
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return
	}
	defer func() { _ = windows.CloseServiceHandle(scm) }()

	explicit := make(map[string]bool, len(extra))
	candidates := []string{"WebMux", "WebMuxNode", "WebMuxController"}
	for _, s := range extra {
		if s = strings.TrimSpace(s); s != "" {
			explicit[strings.ToLower(s)] = true
			candidates = append(candidates, s)
		}
	}
	seen := make(map[string]bool, len(candidates))
	for _, name := range candidates {
		lower := strings.ToLower(name)
		if seen[lower] {
			continue
		}
		seen[lower] = true
		sh, openErr := windows.OpenService(scm, utf16Ptr(name), windows.SERVICE_QUERY_STATUS|windows.SERVICE_STOP|serviceQueryConf)
		if openErr != nil {
			continue
		}
		var st windows.SERVICE_STATUS_PROCESS
		var bytesNeeded uint32
		qErr := windows.QueryServiceStatusEx(sh, windows.SC_STATUS_PROCESS_INFO, (*byte)(unsafe.Pointer(&st)), uint32(unsafe.Sizeof(st)), &bytesNeeded)
		if qErr == nil && st.CurrentState != windows.SERVICE_STOPPED {
			if explicit[lower] || servicePointsToDir(sh, dir) {
				var dummy windows.SERVICE_STATUS
				_ = windows.ControlService(sh, windows.SERVICE_CONTROL_STOP, &dummy)
				deadline := time.Now().Add(4 * time.Second)
				for time.Now().Before(deadline) {
					if windows.QueryServiceStatusEx(sh, windows.SC_STATUS_PROCESS_INFO, (*byte)(unsafe.Pointer(&st)), uint32(unsafe.Sizeof(st)), &bytesNeeded) != nil ||
						st.CurrentState == windows.SERVICE_STOPPED {
						break
					}
					time.Sleep(100 * time.Millisecond)
				}
				if st.CurrentState != windows.SERVICE_STOPPED && !isProtected(st.ProcessId) {
					if th, tErr := terminateAndOpenWait(st.ProcessId); tErr == nil && th != 0 {
						waitAndCloseHandles([]windows.Handle{th}, time.Second)
					}
				}
			}
		}
		_ = windows.CloseServiceHandle(sh)
	}
}

func servicePointsToDir(sh windows.Handle, dir string) bool {
	var needed uint32
	_ = windows.QueryServiceConfig(sh, nil, 0, &needed)
	if needed == 0 || needed > 64<<10 {
		return false
	}
	buf := make([]byte, needed)
	cfg := (*windows.QUERY_SERVICE_CONFIG)(unsafe.Pointer(&buf[0]))
	if windows.QueryServiceConfig(sh, cfg, needed, &needed) != nil || cfg.BinaryPathName == nil {
		return false
	}
	cmdLine := strings.TrimSpace(windows.UTF16PtrToString(cfg.BinaryPathName))
	var exe string
	if strings.HasPrefix(cmdLine, `"`) {
		if end := strings.IndexByte(cmdLine[1:], '"'); end >= 0 {
			exe = cmdLine[1 : 1+end]
		}
	} else if sp := strings.IndexByte(cmdLine, ' '); sp >= 0 {
		exe = cmdLine[:sp]
	} else {
		exe = cmdLine
	}
	return exe != "" && pathWithinDir(exe, dir)
}

func clearReadOnlyAttributes(files []string) {
	for _, f := range files {
		p, err := windows.UTF16PtrFromString(f)
		if err != nil {
			continue
		}
		attrs, err := windows.GetFileAttributes(p)
		if err == nil && attrs&windows.FILE_ATTRIBUTE_READONLY != 0 {
			_ = windows.SetFileAttributes(p, attrs&^windows.FILE_ATTRIBUTE_READONLY)
		}
	}
}

func waitForWritableTargets(files []string, timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for _, f := range files {
		p, err := windows.UTF16PtrFromString(f)
		if err != nil {
			continue
		}
		for {
			h, openErr := windows.CreateFile(
				p,
				windows.GENERIC_WRITE|windows.DELETE,
				windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
				nil,
				windows.OPEN_EXISTING,
				windows.FILE_ATTRIBUTE_NORMAL,
				0,
			)
			if openErr == nil {
				_ = windows.CloseHandle(h)
				break
			}
			if errors.Is(openErr, windows.ERROR_FILE_NOT_FOUND) || !time.Now().Before(deadline) {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
}
