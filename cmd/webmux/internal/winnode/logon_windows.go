//go:build windows

package winnode

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	logon32LogonInteractive = 2
	logon32ProviderDefault  = 0
	profileInfoNoUI         = 0x00000001
	workerReadyTimeout      = 10 * time.Second
	workerReadyPollInterval = 50 * time.Millisecond
)

var (
	advapi32DLL           = windows.NewLazySystemDLL("advapi32.dll")
	procLogonUserW        = advapi32DLL.NewProc("LogonUserW")
	userenvDLL            = windows.NewLazySystemDLL("userenv.dll")
	procLoadUserProfileW  = userenvDLL.NewProc("LoadUserProfileW")
	procUnloadUserProfile = userenvDLL.NewProc("UnloadUserProfile")
)

type profileInfoW struct {
	Size        uint32
	Flags       uint32
	UserName    *uint16
	ProfilePath *uint16
	DefaultPath *uint16
	ServerName  *uint16
	PolicyPath  *uint16
	Profile     windows.Handle
}

type managedWorker struct {
	handle        WinWorkerHandle
	process       windows.Handle
	token         windows.Token
	profileHandle windows.Handle
	sockPath      string
}

func (w *managedWorker) alive() bool {
	if w == nil || w.process == 0 {
		return false
	}
	res, err := windows.WaitForSingleObject(w.process, 0)
	return err == nil && res == uint32(windows.WAIT_TIMEOUT)
}

func (w *managedWorker) stopAndCleanup() {
	if w == nil {
		return
	}
	if w.process != 0 {
		if w.alive() {
			_ = windows.TerminateProcess(w.process, 0)
			_, _ = windows.WaitForSingleObject(w.process, 5000)
		}
		_ = windows.CloseHandle(w.process)
		w.process = 0
	}
	if w.profileHandle != 0 && w.token != 0 {
		_, _, _ = procUnloadUserProfile.Call(uintptr(w.token), uintptr(w.profileHandle))
		w.profileHandle = 0
	}
	if w.token != 0 {
		_ = w.token.Close()
		w.token = 0
	}
	if w.sockPath != "" {
		_ = os.Remove(w.sockPath)
	}
}

// OSWinLauncher authenticates Windows local/domain accounts via LogonUserW and
// spawns isolated per-user multi-worker processes via CreateProcessAsUserW.
type OSWinLauncher struct {
	WorkerDir    string
	ExePath      string
	WorkerOrigin string

	mu       sync.Mutex
	workers  map[string]*managedWorker
	starting map[string]chan struct{}
	closed   bool
}

// NewOSWinLauncher constructs a Windows user worker launcher.
func NewOSWinLauncher(workerDir, exePath, workerOrigin string) (*OSWinLauncher, error) {
	if workerDir == "" || !filepath.IsAbs(workerDir) {
		return nil, errors.New("worker directory must be an absolute path")
	}
	if exePath == "" {
		exe, err := os.Executable()
		if err != nil {
			return nil, fmt.Errorf("resolve executable path: %w", err)
		}
		exePath = exe
	}
	if workerOrigin == "" {
		return nil, errors.New("worker origin is required")
	}
	if err := os.MkdirAll(workerDir, 0700); err != nil {
		return nil, fmt.Errorf("create worker directory: %w", err)
	}
	return &OSWinLauncher{
		WorkerDir:    filepath.Clean(workerDir),
		ExePath:      filepath.Clean(exePath),
		WorkerOrigin: workerOrigin,
		workers:      make(map[string]*managedWorker),
		starting:     make(map[string]chan struct{}),
	}, nil
}

// AuthenticateAndEnsureWorker validates Windows credentials via LogonUserW and
// returns a running per-user worker handle, spawning one if needed.
func (l *OSWinLauncher) AuthenticateAndEnsureWorker(ctx context.Context, domain, username, password []byte) (WinWorkerHandle, error) {
	defer clear(password)

	if len(username) == 0 || len(password) == 0 {
		return WinWorkerHandle{}, errors.New("username and password are required")
	}
	if bytes.IndexByte(domain, 0) >= 0 || bytes.IndexByte(username, 0) >= 0 || bytes.IndexByte(password, 0) >= 0 {
		return WinWorkerHandle{}, errors.New("credentials contain invalid NUL byte")
	}

	domainStr := strings.TrimSpace(string(domain))
	userStr := strings.TrimSpace(string(username))
	if userStr == "" {
		return WinWorkerHandle{}, errors.New("username is required")
	}
	if domainStr == "" {
		if idx := strings.IndexByte(userStr, '\\'); idx > 0 {
			domainStr = userStr[:idx]
			userStr = userStr[idx+1:]
		} else if !strings.Contains(userStr, "@") {
			domainStr = "."
		}
	}
	if userStr == "" {
		return WinWorkerHandle{}, errors.New("username is required")
	}

	pwUTF16 := encodeUTF16Z(password)
	defer clear(pwUTF16)

	token, err := logonUserW(userStr, domainStr, pwUTF16)
	if err != nil {
		return WinWorkerHandle{}, errors.New("windows authentication failed")
	}
	tokenOwned := true
	defer func() {
		if tokenOwned && token != 0 {
			_ = token.Close()
		}
	}()

	tu, err := token.GetTokenUser()
	if err != nil || tu == nil || tu.User.Sid == nil {
		return WinWorkerHandle{}, errors.New("cannot resolve windows user SID")
	}
	sid := tu.User.Sid.String()
	parsedSID, err := windows.StringToSid(sid)
	if err != nil || parsedSID.String() != sid {
		return WinWorkerHandle{}, errors.New("invalid windows user SID")
	}

	userInfo := WinUserInfo{
		SID:      sid,
		Domain:   domainStr,
		Username: userStr,
	}

	for {
		l.mu.Lock()
		if l.closed {
			l.mu.Unlock()
			return WinWorkerHandle{}, errors.New("launcher is closed")
		}
		if existing, ok := l.workers[sid]; ok {
			if existing.alive() {
				handle := existing.handle
				l.mu.Unlock()
				return handle, nil
			}
			delete(l.workers, sid)
			go existing.stopAndCleanup()
		}
		if waitCh, busy := l.starting[sid]; busy {
			l.mu.Unlock()
			select {
			case <-waitCh:
				continue
			case <-ctx.Done():
				return WinWorkerHandle{}, ctx.Err()
			}
		}
		waitCh := make(chan struct{})
		l.starting[sid] = waitCh
		l.mu.Unlock()

		worker, spawnErr := l.spawnWorker(ctx, token, userInfo)
		l.mu.Lock()
		delete(l.starting, sid)
		close(waitCh)
		if spawnErr != nil {
			l.mu.Unlock()
			return WinWorkerHandle{}, spawnErr
		}
		if l.closed {
			l.mu.Unlock()
			worker.stopAndCleanup()
			return WinWorkerHandle{}, errors.New("launcher is closed")
		}
		l.workers[sid] = worker
		l.mu.Unlock()
		return worker.handle, nil
	}
}

func (l *OSWinLauncher) spawnWorker(ctx context.Context, logonToken windows.Token, user WinUserInfo) (*managedWorker, error) {
	var primaryToken windows.Token
	if err := windows.DuplicateTokenEx(
		logonToken,
		windows.MAXIMUM_ALLOWED,
		nil,
		windows.SecurityImpersonation,
		windows.TokenPrimary,
		&primaryToken,
	); err != nil {
		return nil, fmt.Errorf("duplicate primary token: %w", err)
	}
	mw := &managedWorker{token: primaryToken}
	ok := false
	defer func() {
		if !ok {
			mw.stopAndCleanup()
		}
	}()

	var rawGen [8]byte
	if _, err := rand.Read(rawGen[:]); err != nil {
		return nil, fmt.Errorf("generate worker generation: %w", err)
	}
	gen := hex.EncodeToString(rawGen[:])

	userDir := filepath.Join(l.WorkerDir, user.SID)
	stateDir := filepath.Join(userDir, "state")
	if err := os.MkdirAll(stateDir, 0700); err != nil {
		return nil, fmt.Errorf("create per-user worker directory: %w", err)
	}
	if err := applyWorkerDirDACL(userDir, user.SID); err != nil {
		return nil, fmt.Errorf("protect worker directory ACL: %w", err)
	}
	if err := applyWorkerDirDACL(stateDir, user.SID); err != nil {
		return nil, fmt.Errorf("protect worker state directory ACL: %w", err)
	}

	sockPath := filepath.Join(userDir, "w-"+gen+".sock")
	mw.sockPath = sockPath

	userUTF16, err := windows.UTF16PtrFromString(user.Username)
	if err != nil {
		return nil, fmt.Errorf("encode profile username: %w", err)
	}
	pi := profileInfoW{
		Size:     uint32(unsafe.Sizeof(profileInfoW{})),
		Flags:    profileInfoNoUI,
		UserName: userUTF16,
	}
	if r1, _, callErr := procLoadUserProfileW.Call(uintptr(primaryToken), uintptr(unsafe.Pointer(&pi))); r1 == 0 {
		return nil, fmt.Errorf("load user profile: %w", callErr)
	}
	mw.profileHandle = pi.Profile

	var envBlock *uint16
	if err := windows.CreateEnvironmentBlock(&envBlock, primaryToken, false); err != nil {
		return nil, fmt.Errorf("create user environment block: %w", err)
	}
	defer func() { _ = windows.DestroyEnvironmentBlock(envBlock) }()

	workDir, err := primaryToken.GetUserProfileDirectory()
	if err != nil || workDir == "" {
		workDir = stateDir
	}

	appPtr, err := windows.UTF16PtrFromString(l.ExePath)
	if err != nil {
		return nil, err
	}
	cmdLine := windows.ComposeCommandLine([]string{
		l.ExePath,
		"multi-worker",
		"--socket", sockPath,
		"--state-dir", stateDir,
		"--origin", l.WorkerOrigin,
	})
	cmdPtr, err := windows.UTF16PtrFromString(cmdLine)
	if err != nil {
		return nil, err
	}
	dirPtr, err := windows.UTF16PtrFromString(workDir)
	if err != nil {
		return nil, err
	}

	var si windows.StartupInfo
	si.Cb = uint32(unsafe.Sizeof(si))
	var procInfo windows.ProcessInformation
	flags := uint32(windows.CREATE_NO_WINDOW | windows.CREATE_UNICODE_ENVIRONMENT | windows.CREATE_NEW_PROCESS_GROUP)
	if err := windows.CreateProcessAsUser(
		primaryToken,
		appPtr,
		cmdPtr,
		nil,
		nil,
		false,
		flags,
		envBlock,
		dirPtr,
		&si,
		&procInfo,
	); err != nil {
		return nil, fmt.Errorf("create user worker process: %w", err)
	}
	_ = windows.CloseHandle(procInfo.Thread)
	mw.process = procInfo.Process

	if err := waitForWorkerSocket(ctx, sockPath, mw); err != nil {
		return nil, err
	}

	mw.handle = WinWorkerHandle{
		User:       user,
		SocketPath: sockPath,
		Generation: gen,
	}
	ok = true
	return mw, nil
}

// VerifyWorker confirms the worker for sid and generation is still running.
func (l *OSWinLauncher) VerifyWorker(_ context.Context, sid, generation string) (WinWorkerHandle, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	w, ok := l.workers[sid]
	if !ok || w.handle.Generation != generation {
		return WinWorkerHandle{}, false
	}
	if !w.alive() {
		delete(l.workers, sid)
		go w.stopAndCleanup()
		return WinWorkerHandle{}, false
	}
	return w.handle, true
}

// StopWorker terminates and cleans up the worker process for a given Windows SID.
func (l *OSWinLauncher) StopWorker(_ context.Context, sid string) error {
	l.mu.Lock()
	w := l.workers[sid]
	delete(l.workers, sid)
	l.mu.Unlock()
	if w != nil {
		w.stopAndCleanup()
	}
	return nil
}

// Shutdown stops all running per-user workers and unloads their profiles.
func (l *OSWinLauncher) Shutdown(_ context.Context) error {
	l.mu.Lock()
	l.closed = true
	workers := make([]*managedWorker, 0, len(l.workers))
	for sid, w := range l.workers {
		workers = append(workers, w)
		delete(l.workers, sid)
	}
	l.mu.Unlock()
	for _, w := range workers {
		w.stopAndCleanup()
	}
	return nil
}

func logonUserW(username, domain string, passwordUTF16 []uint16) (windows.Token, error) {
	userPtr, err := windows.UTF16PtrFromString(username)
	if err != nil {
		return 0, err
	}
	var domainPtr *uint16
	if domain != "" {
		domainPtr, err = windows.UTF16PtrFromString(domain)
		if err != nil {
			return 0, err
		}
	}
	var token windows.Token
	r1, _, callErr := procLogonUserW.Call(
		uintptr(unsafe.Pointer(userPtr)),
		uintptr(unsafe.Pointer(domainPtr)),
		uintptr(unsafe.Pointer(&passwordUTF16[0])),
		uintptr(logon32LogonInteractive),
		uintptr(logon32ProviderDefault),
		uintptr(unsafe.Pointer(&token)),
	)
	if r1 == 0 {
		return 0, callErr
	}
	return token, nil
}

func encodeUTF16Z(b []byte) []uint16 {
	runes := []rune(string(b))
	defer clear(runes)
	out := utf16.Encode(runes)
	return append(out, 0)
}

func applyWorkerDirDACL(dir, userSID string) error {
	// Protected DACL granting full access only to LOCAL SYSTEM (SY) and target user SID.
	sddl := "D:P(A;OICI;GA;;;SY)(A;OICI;GA;;;" + userSID + ")"
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(
		dir,
		windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil,
		nil,
		dacl,
		nil,
	)
}

func waitForWorkerSocket(ctx context.Context, sockPath string, mw *managedWorker) error {
	deadline := time.Now().Add(workerReadyTimeout)
	for {
		if !mw.alive() {
			return errors.New("worker process exited before socket became ready")
		}
		conn, err := net.DialTimeout("unix", sockPath, 200*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for worker socket: %w", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(workerReadyPollInterval):
		}
	}
}
