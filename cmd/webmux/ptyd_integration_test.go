//go:build linux || darwin

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/localclient"
	"github.com/rainchan/webmux/internal/ptyproto"
	"github.com/rainchan/webmux/internal/runtime"
)

var (
	ptydBinOnce sync.Once
	ptydBinPath string
	ptydBinErr  error
)

func buildWebmuxBinary(t *testing.T) string {
	t.Helper()
	ptydBinOnce.Do(func() {
		dir, err := os.MkdirTemp("", "webmux-ptyd-bin-*")
		if err != nil {
			ptydBinErr = err
			return
		}
		out := filepath.Join(dir, "webmux")
		cmd := exec.Command("go", "build", "-o", out, ".")
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			ptydBinErr = fmt.Errorf("go build webmux: %w", err)
			return
		}
		ptydBinPath = out
	})
	if ptydBinErr != nil {
		t.Fatalf("build webmux binary: %v", ptydBinErr)
	}
	return ptydBinPath
}

func cleanTestEnv(home, tmpDir string) []string {
	env := make([]string, 0, len(os.Environ())+4)
	for _, kv := range os.Environ() {
		name, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		switch name {
		case contract.SessionIDEnv, contract.SocketEnv, contract.BinEnv,
			"WEBMUX_LAUNCHER", "INVOCATION_ID", "XPC_SERVICE_NAME",
			"HOME", "TMPDIR", "XDG_RUNTIME_DIR":
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "HOME="+home, "TMPDIR="+tmpDir)
	return env
}

func pickFreeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

type isolatedServer struct {
	t        *testing.T
	bin      string
	root     string
	stateDir string
	cfgPath  string
	workDir  string
	addr     string
	token    string
	env      []string

	cmd     *exec.Cmd
	exited  chan error
	logsMu  sync.Mutex
	logsBuf bytes.Buffer
}

func newIsolatedServer(t *testing.T, extraTOML string) *isolatedServer {
	t.Helper()
	bin := buildWebmuxBinary(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("eval temp dir: %v", err)
	}
	stateDir := filepath.Join(root, "state")
	workDir := filepath.Join(root, "work")
	home := filepath.Join(root, "home")
	tmpDir := filepath.Join(root, "tmp")
	for _, d := range []string{stateDir, workDir, home, tmpDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	addr := pickFreeAddr(t)
	token := strings.Repeat("t", 48)
	cfgPath := filepath.Join(root, "config.toml")
	cfg := fmt.Sprintf("listen = %q\ntoken = %q\ndefault_cwd = %q\nstate_dir = %q\n%s\n",
		addr, token, workDir, stateDir, extraTOML)
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	srv := &isolatedServer{
		t:        t,
		bin:      bin,
		root:     root,
		stateDir: stateDir,
		cfgPath:  cfgPath,
		workDir:  workDir,
		addr:     addr,
		token:    token,
		env:      cleanTestEnv(home, tmpDir),
	}
	t.Cleanup(func() {
		srv.cleanupAll()
	})
	return srv
}

func (s *isolatedServer) start(extraArgs ...string) {
	s.t.Helper()
	args := append([]string{"serve", "--config", s.cfgPath}, extraArgs...)
	cmd := exec.Command(s.bin, args...)
	cmd.Env = s.env
	stderr, err := cmd.StderrPipe()
	if err != nil {
		s.t.Fatalf("stderr pipe: %v", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		s.t.Fatalf("stdout pipe: %v", err)
	}
	if err := cmd.Start(); err != nil {
		s.t.Fatalf("start webmux: %v", err)
	}
	s.cmd = cmd
	s.exited = make(chan error, 1)
	go func() {
		_, _ = io.Copy(io.Discard, stdout)
	}()
	listenCh := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(stderr)
		for sc.Scan() {
			line := sc.Text()
			s.logsMu.Lock()
			s.logsBuf.WriteString(line + "\n")
			s.logsMu.Unlock()
			if strings.Contains(line, "webmux listening") {
				for _, field := range strings.Fields(line) {
					if strings.HasPrefix(field, "address=") {
						select {
						case listenCh <- strings.TrimPrefix(field, "address="):
						default:
						}
					}
				}
			}
		}
	}()
	go func() { s.exited <- cmd.Wait() }()

	select {
	case gotAddr := <-listenCh:
		s.addr = gotAddr
	case err := <-s.exited:
		s.t.Fatalf("webmux exited early: %v\nlogs:\n%s", err, s.logs())
	case <-time.After(15 * time.Second):
		s.t.Fatalf("timed out waiting for webmux listening\nlogs:\n%s", s.logs())
	}
}

func (s *isolatedServer) logs() string {
	s.logsMu.Lock()
	defer s.logsMu.Unlock()
	return s.logsBuf.String()
}

func (s *isolatedServer) stopSignal(sig syscall.Signal) {
	s.t.Helper()
	if s.cmd == nil || s.cmd.Process == nil {
		return
	}
	_ = s.cmd.Process.Signal(sig)
	select {
	case <-s.exited:
	case <-time.After(10 * time.Second):
		_ = s.cmd.Process.Kill()
		<-s.exited
		s.t.Fatalf("webmux did not exit on signal %v\nlogs:\n%s", sig, s.logs())
	}
	s.cmd = nil
}

func (s *isolatedServer) runCLI(args ...string) (string, string, int) {
	cmd := exec.Command(s.bin, args...)
	cmd.Env = s.env
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	code := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			code = 1
		}
	}
	return outBuf.String(), errBuf.String(), code
}

func (s *isolatedServer) cleanupAll() {
	if s.cmd != nil && s.cmd.Process != nil {
		_, _, _ = s.runCLI("stop", "--config", s.cfgPath, "--kill-sessions", "--timeout", "5s")
		select {
		case <-s.exited:
		case <-time.After(3 * time.Second):
			_ = s.cmd.Process.Kill()
			<-s.exited
		}
		s.cmd = nil
	} else {
		_, _, _ = s.runCLI("stop", "--config", s.cfgPath, "--kill-sessions", "--timeout", "5s")
	}
	if ptyDir, err := runtime.PTYDir(s.stateDir, func(k string) string {
		for _, kv := range s.env {
			if strings.HasPrefix(kv, k+"=") {
				return strings.TrimPrefix(kv, k+"=")
			}
		}
		return ""
	}); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		ptyproto.CleanupAll(ctx, ptyDir)
		cancel()
	}
}

func (s *isolatedServer) apiDo(method, path string, body any) (int, []byte) {
	s.t.Helper()
	var rdr io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			s.t.Fatalf("marshal body: %v", err)
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, "http://"+s.addr+path, rdr)
	if err != nil {
		s.t.Fatalf("new req: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	req.Header.Set("Origin", "http://"+s.addr)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		s.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, data
}

func (s *isolatedServer) createSession(cmd []string, name string) contract.SessionInfo {
	s.t.Helper()
	code, body := s.apiDo(http.MethodPost, "/api/sessions", map[string]any{
		"cmd":  cmd,
		"cwd":  s.workDir,
		"name": name,
	})
	if code != http.StatusCreated {
		s.t.Fatalf("create session status %d: %s", code, string(body))
	}
	var res contract.CreateSessionResult
	if err := json.Unmarshal(body, &res); err != nil {
		s.t.Fatalf("decode create result: %v (%s)", err, string(body))
	}
	return res.Session
}

func (s *isolatedServer) getSession(id string) contract.SessionInfo {
	s.t.Helper()
	code, body := s.apiDo(http.MethodGet, "/api/sessions/"+id, nil)
	if code != http.StatusOK {
		s.t.Fatalf("get session %s status %d: %s", id, code, string(body))
	}
	var info contract.SessionInfo
	if err := json.Unmarshal(body, &info); err != nil {
		s.t.Fatalf("decode session: %v", err)
	}
	return info
}

func (s *isolatedServer) getBuffer(id string) string {
	s.t.Helper()
	code, body := s.apiDo(http.MethodGet, "/api/sessions/"+id+"/buffer", nil)
	if code != http.StatusOK {
		s.t.Fatalf("get buffer %s status %d: %s", id, code, string(body))
	}
	return string(body)
}

func (s *isolatedServer) waitBuffer(id, needle string, timeout time.Duration) {
	s.t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if strings.Contains(s.getBuffer(id), needle) {
			return
		}
		time.Sleep(40 * time.Millisecond)
	}
	s.t.Fatalf("timed out waiting for %q in session %s buffer; got %q", needle, id, s.getBuffer(id))
}

func (s *isolatedServer) uploadArtifact(id, filename, content string) string {
	s.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile("file", filename)
	if err != nil {
		s.t.Fatalf("CreateFormFile: %v", err)
	}
	_, _ = part.Write([]byte(content))
	_ = mw.Close()
	req, err := http.NewRequest(http.MethodPost, "http://"+s.addr+"/api/sessions/"+id+"/upload", &buf)
	if err != nil {
		s.t.Fatalf("new upload req: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	req.Header.Set("Origin", "http://"+s.addr)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		s.t.Fatalf("upload: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusCreated {
		s.t.Fatalf("upload status %d: %s", resp.StatusCode, string(raw))
	}
	var out struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		s.t.Fatalf("decode upload resp: %v (%s)", err, string(raw))
	}
	return out.Path
}

type wsPosition struct {
	Generation string `json:"generation"`
	Mode       string `json:"mode"`
	Start      uint64 `json:"start"`
	End        uint64 `json:"end"`
	Truncated  bool   `json:"truncated"`
}

type wsControl struct {
	Controller *struct {
		ClientID string `json:"clientId"`
	} `json:"controller"`
}

func (s *isolatedServer) dialTerminalWS(path string) (*websocket.Conn, wsPosition, wsControl, []byte) {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	hdr := http.Header{}
	hdr.Set("Authorization", "Bearer "+s.token)
	hdr.Set("Origin", "http://"+s.addr)
	conn, resp, err := websocket.Dial(ctx, "ws://"+s.addr+path, &websocket.DialOptions{
		HTTPHeader:   hdr,
		Subprotocols: []string{localclient.WSProtocol},
	})
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		s.t.Fatalf("dial ws %s: %v", path, err)
	}
	var pos wsPosition
	var ctrl wsControl
	var gotPos, gotCtrl, gotState bool
	var data []byte
	for !gotPos || !gotCtrl || !gotState {
		_, frame, err := conn.Read(ctx)
		if err != nil {
			_ = conn.CloseNow()
			s.t.Fatalf("read initial ws frame: %v", err)
		}
		if len(frame) == 0 {
			continue
		}
		switch frame[0] {
		case 0, 1:
			data = append(data, frame[1:]...)
		case 2:
			gotState = true
		case 4:
			_ = json.Unmarshal(frame[1:], &pos)
			gotPos = true
		case 6:
			_ = json.Unmarshal(frame[1:], &ctrl)
			gotCtrl = true
		}
	}
	return conn, pos, ctrl, data
}

func TestPTYSidecarSIGTERMAndTightRestart(t *testing.T) {
	srv := newIsolatedServer(t, "")
	srv.start()

	info := srv.createSession([]string{"/bin/sh", "-c", "printf 'PRE_RESTART\\n'; sleep 0.4; printf 'DURING_RESTART\\n'; exec cat"}, "PersistMe")
	srv.waitBuffer(info.ID, "PRE_RESTART", 5*time.Second)
	uploadPath := srv.uploadArtifact(info.ID, "note.txt", "kept-across-restart")

	conn1, pos1, ctrl1, _ := srv.dialTerminalWS("/ws/s/" + info.ID + "?client=ctrl-main-01&label=Main")
	if ctrl1.Controller == nil || ctrl1.Controller.ClientID != "ctrl-main-01" {
		t.Fatalf("initial controller = %+v, want ctrl-main-01", ctrl1.Controller)
	}
	defer func() { _ = conn1.CloseNow() }()

	// SIGTERM and immediately start the new server on the same fixed port.
	srv.stopSignal(syscall.SIGTERM)
	srv.start()

	after := srv.getSession(info.ID)
	if after.Status != contract.SessionStatusRunning {
		t.Fatalf("status after restart = %q, want running", after.Status)
	}
	if after.Title != "PersistMe" {
		t.Fatalf("title after restart = %q, want PersistMe", after.Title)
	}
	if after.Generation != info.Generation {
		t.Fatalf("generation changed: %q -> %q", info.Generation, after.Generation)
	}
	if _, err := os.Stat(uploadPath); err != nil {
		t.Fatalf("artifact upload missing after restart: %v", err)
	}

	// Wait briefly for DURING_RESTART output and reconnect with Resume params -> must get mode=append.
	srv.waitBuffer(info.ID, "DURING_RESTART", 5*time.Second)
	q := fmt.Sprintf("/ws/s/%s?client=ctrl-main-01&label=Main&generation=%s&offset=%d", info.ID, pos1.Generation, pos1.End)
	conn2, pos2, ctrl2, delta := srv.dialTerminalWS(q)
	defer func() { _ = conn2.CloseNow() }()
	if pos2.Mode != "append" {
		t.Fatalf("resume mode = %q, want append (pos1=%+v pos2=%+v)", pos2.Mode, pos1, pos2)
	}
	if !bytes.Contains(delta, []byte("DURING_RESTART")) {
		t.Fatalf("append delta missing DURING_RESTART; got %q", string(delta))
	}
	if ctrl2.Controller == nil || ctrl2.Controller.ClientID != "ctrl-main-01" {
		t.Fatalf("controller after restart = %+v, want ctrl-main-01", ctrl2.Controller)
	}
}

func TestPTYSidecarSIGKILLCrashAndOfflineExit(t *testing.T) {
	srv := newIsolatedServer(t, "")
	srv.start()

	alive := srv.createSession([]string{"/bin/sh", "-c", "printf 'STILL_ALIVE\\n'; exec cat"}, "Alive")
	exiting := srv.createSession([]string{"/bin/sh", "-c", "printf 'EXIT_SOON\\n'; sleep 0.6; exit 42"}, "Exiting")
	srv.waitBuffer(alive.ID, "STILL_ALIVE", 5*time.Second)
	srv.waitBuffer(exiting.ID, "EXIT_SOON", 5*time.Second)

	// Hard crash via SIGKILL.
	srv.stopSignal(syscall.SIGKILL)
	time.Sleep(900 * time.Millisecond)
	srv.start()

	aliveAfter := srv.getSession(alive.ID)
	if aliveAfter.Status != contract.SessionStatusRunning {
		t.Fatalf("alive session status after SIGKILL restart = %q, want running", aliveAfter.Status)
	}
	exitAfter := srv.getSession(exiting.ID)
	if exitAfter.Status != contract.SessionStatusExited || exitAfter.ExitCode == nil || *exitAfter.ExitCode != 42 {
		t.Fatalf("offline exited session = status:%q exitCode:%v, want exited/42", exitAfter.Status, exitAfter.ExitCode)
	}
	if !strings.Contains(srv.getBuffer(exiting.ID), "EXIT_SOON") {
		t.Fatalf("offline exited session lost output buffer")
	}
}

func TestPTYSidecarWrapAroundSideChannelAndSubmitDedupe(t *testing.T) {
	srv := newIsolatedServer(t, "")
	srv.start()

	// Emit OSC 2 title, then > 2.2 MiB of noise to wrap the 2 MiB ring buffer, then cat.
	script := `printf '\033]2;WrappedTitle\007'; dd if=/dev/zero bs=65536 count=36 2>/dev/null | tr '\0' 'A'; printf '\nWRAP_DONE\n'; exec cat`
	info := srv.createSession([]string{"/bin/sh", "-c", script}, "")
	srv.waitBuffer(info.ID, "WRAP_DONE", 10*time.Second)

	// Wait for title side-channel sync.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if srv.getSession(info.ID).Title == "WrappedTitle" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if got := srv.getSession(info.ID).Title; got != "WrappedTitle" {
		t.Fatalf("title before restart = %q, want WrappedTitle", got)
	}

	// Send one client submission via WebSocket frame 0x03 before restart.
	conn1, _, _, _ := srv.dialTerminalWS("/ws/s/" + info.ID + "?client=ctrl-sub-01")
	hdrJSON, _ := json.Marshal(contract.SubmissionHeader{
		ID:         "dedupe-sub-01",
		Generation: info.Generation,
		BodyBytes:  len("DEDUPE_ONCE"),
	})
	subFrame := append([]byte{3}, hdrJSON...)
	subFrame = append(subFrame, '\n')
	subFrame = append(subFrame, []byte("DEDUPE_ONCE\n")...)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	if err := conn1.Write(ctx, websocket.MessageBinary, subFrame); err != nil {
		cancel()
		t.Fatalf("write submit frame: %v", err)
	}
	cancel()
	srv.waitBuffer(info.ID, "DEDUPE_ONCE", 5*time.Second)
	_ = conn1.CloseNow()

	// Wait briefly for side-channel sync timer (150ms) then restart.
	time.Sleep(250 * time.Millisecond)
	srv.stopSignal(syscall.SIGTERM)
	srv.start()

	after := srv.getSession(info.ID)
	if after.Title != "WrappedTitle" {
		t.Fatalf("title after >2MiB wrap + restart = %q, want WrappedTitle", after.Title)
	}

	// Re-send the exact same submission ID after restart: must dedupe without echoing a second time.
	beforeCount := strings.Count(srv.getBuffer(info.ID), "DEDUPE_ONCE")
	conn2, _, _, _ := srv.dialTerminalWS("/ws/s/" + info.ID + "?client=ctrl-sub-01")
	defer func() { _ = conn2.CloseNow() }()
	ctx2, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
	if err := conn2.Write(ctx2, websocket.MessageBinary, subFrame); err != nil {
		cancel2()
		t.Fatalf("write duplicate submit frame: %v", err)
	}
	// Read until we see submission status frame 0x05 with written.
	gotStatus := false
	for !gotStatus {
		_, f, err := conn2.Read(ctx2)
		if err != nil {
			cancel2()
			t.Fatalf("read dedupe submit ack: %v", err)
		}
		if len(f) > 1 && f[0] == 5 && strings.Contains(string(f[1:]), "dedupe-sub-01") {
			gotStatus = true
		}
	}
	cancel2()
	time.Sleep(150 * time.Millisecond)
	afterCount := strings.Count(srv.getBuffer(info.ID), "DEDUPE_ONCE")
	if afterCount != beforeCount {
		t.Fatalf("duplicate submission wrote again across restart: count %d -> %d", beforeCount, afterCount)
	}
}

func TestPTYSidecarObserverGraceAndSecurityBoundaries(t *testing.T) {
	srv := newIsolatedServer(t, "")
	srv.start()

	outFile := filepath.Join(srv.root, "sec-result.txt")
	orphanOut := filepath.Join(srv.root, "orphan-result.txt")
	goTrigger := filepath.Join(srv.root, "go-sec")

	// Session 1 spawns an adopted orphan child; both wait for goTrigger after restart
	// and attempt to read /local/v1/token over WEBMUX_SOCKET (must get 403).
	pyProbe := `import os, socket, sys
sock = os.environ.get("WEBMUX_SOCKET", "")
out = sys.argv[1]
s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
s.connect(sock)
s.sendall(b"GET /local/v1/token HTTP/1.1\r\nHost: webmux\r\nConnection: close\r\n\r\n")
data = s.recv(4096).decode("utf-8", "replace")
s.close()
open(out, "w").write(data.splitlines()[0] if data else "EMPTY")
`
	probeScript := filepath.Join(srv.root, "probe_token.py")
	if err := os.WriteFile(probeScript, []byte(pyProbe), 0o600); err != nil {
		t.Fatal(err)
	}

	s1Cmd := fmt.Sprintf(
		`(sh -c 'while [ ! -e %q ]; do sleep 0.05; done; python3 %q %q' &) ; printf 'S1_READY\n'; while [ ! -e %q ]; do sleep 0.05; done; python3 %q %q; exec sleep 30`,
		goTrigger, probeScript, orphanOut, goTrigger, probeScript, outFile,
	)
	s1 := srv.createSession([]string{"/bin/sh", "-c", s1Cmd}, "Sec1")
	srv.waitBuffer(s1.ID, "S1_READY", 5*time.Second)

	// Session 2 will try to dial Session 1's ptyd socket directly (must be rejected!).
	crossOut := filepath.Join(srv.root, "cross-ptyd.txt")
	ptyDir, err := runtime.PTYDir(srv.stateDir, func(k string) string {
		for _, kv := range srv.env {
			if strings.HasPrefix(kv, k+"=") {
				return strings.TrimPrefix(kv, k+"=")
			}
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	s1Sock, _ := runtime.PTYSocketPath(ptyDir, s1.ID)
	pyCross := `import socket, struct, sys
s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
s.settimeout(2.0)
s.connect(sys.argv[1])
payload = b'{"version":1,"role":"controller","masterPid":1}'
header = struct.pack(">BBHI", 1, 1, 0, len(payload))
try:
    s.sendall(header + payload)
    resp = s.recv(128)
    status = "REJECTED" if len(resp) == 0 else "ACCEPTED:" + repr(resp)
except (ConnectionResetError, BrokenPipeError):
    status = "REJECTED"
open(sys.argv[2], "w").write(status)
`
	crossScript := filepath.Join(srv.root, "probe_cross.py")
	if err := os.WriteFile(crossScript, []byte(pyCross), 0o600); err != nil {
		t.Fatal(err)
	}
	s2 := srv.createSession([]string{"/bin/sh", "-c", fmt.Sprintf("printf 'S2_READY\\n'; while [ ! -e %q ]; do sleep 0.05; done; python3 %q %q %q; exec sleep 30", goTrigger, crossScript, s1Sock, crossOut)}, "Sec2")
	srv.waitBuffer(s2.ID, "S2_READY", 5*time.Second)

	// ctrl-main-A takes control of s1 before restart.
	connA, _, _, _ := srv.dialTerminalWS("/ws/s/" + s1.ID + "?client=ctrl-main-A&label=A")
	defer func() { _ = connA.CloseNow() }()

	srv.stopSignal(syscall.SIGTERM)
	srv.start()

	// Observer B reconnects FIRST: must stay observer and REST resize without take must return 409.
	connObs, _, ctrlObs, _ := srv.dialTerminalWS("/ws/s/" + s1.ID + "?client=obs-peer-B&label=B")
	defer func() { _ = connObs.CloseNow() }()
	if ctrlObs.Controller == nil || ctrlObs.Controller.ClientID != "ctrl-main-A" {
		t.Fatalf("observer stole control during grace: %+v", ctrlObs.Controller)
	}
	resizeCode, resizeBody := srv.apiDo(http.MethodPost, "/api/sessions/"+s1.ID+"/resize", map[string]any{
		"cols": 100, "rows": 30, "take": false,
	})
	if resizeCode != http.StatusConflict {
		t.Fatalf("resize without take during grace = %d (%s), want 409", resizeCode, string(resizeBody))
	}

	// Trigger the post-restart security probes inside s1, its orphan, and s2.
	if err := os.WriteFile(goTrigger, []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	waitFile := func(path string) string {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if data, err := os.ReadFile(path); err == nil && len(data) > 0 {
				return string(data)
			}
			time.Sleep(40 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", path)
		return ""
	}
	if line := waitFile(outFile); !strings.Contains(line, "403") {
		t.Fatalf("session-internal /local/v1/token after restart = %q, want 403", line)
	}
	if line := waitFile(orphanOut); !strings.Contains(line, "403") {
		t.Fatalf("orphan /local/v1/token after restart = %q, want 403", line)
	}
	if res := waitFile(crossOut); res != "REJECTED" {
		t.Fatalf("cross-session dial to peer ptyd socket = %q, want REJECTED", res)
	}
}

func TestPTYSidecarDegradedInstancePreservesPrimaryArtifacts(t *testing.T) {
	primary := newIsolatedServer(t, "")
	primary.start()

	info := primary.createSession([]string{"/bin/sh", "-c", "printf 'PRIMARY_OK\\n'; exec sleep 30"}, "Primary")
	primary.waitBuffer(info.ID, "PRIMARY_OK", 5*time.Second)
	uploadPath := primary.uploadArtifact(info.ID, "keep.txt", "primary-data")

	// Start a second degraded instance sharing the same state_dir on an ephemeral port.
	degraded := &isolatedServer{
		t:        t,
		bin:      primary.bin,
		root:     primary.root,
		stateDir: primary.stateDir,
		cfgPath:  primary.cfgPath,
		workDir:  primary.workDir,
		token:    primary.token,
		env:      primary.env,
	}
	degraded.start("--listen", "127.0.0.1:0")
	degraded.stopSignal(syscall.SIGTERM)

	// Primary's artifact must NOT have been swept by the degraded instance.
	data, err := os.ReadFile(uploadPath)
	if err != nil || string(data) != "primary-data" {
		t.Fatalf("primary artifact lost after degraded instance start: err=%v data=%q", err, string(data))
	}
}

func TestPTYSidecarStopKillSessionsAndInprocFallback(t *testing.T) {
	srv := newIsolatedServer(t, "")
	srv.start()

	info := srv.createSession([]string{"/bin/sh", "-c", "printf 'STOP_TEST\\n'; exec sleep 60"}, "StopTest")
	srv.waitBuffer(info.ID, "STOP_TEST", 5*time.Second)

	ptyDir, err := runtime.PTYDir(srv.stateDir, func(k string) string {
		for _, kv := range srv.env {
			if strings.HasPrefix(kv, k+"=") {
				return strings.TrimPrefix(kv, k+"=")
			}
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	sockPath, _ := runtime.PTYSocketPath(ptyDir, info.ID)

	// Default `webmux stop` preserves sidecar sessions and reports preservedSessions=1.
	stdout, stderr, code := srv.runCLI("stop", "--config", srv.cfgPath, "--json")
	if code != 0 {
		t.Fatalf("webmux stop failed (%d): %s %s", code, stdout, stderr)
	}
	var stopRes contract.StopV1
	if err := json.Unmarshal([]byte(stdout), &stopRes); err != nil {
		t.Fatalf("decode stop json: %v (%s)", err, stdout)
	}
	if stopRes.Result != contract.StopStopped || stopRes.PreservedSessions != 1 {
		t.Fatalf("stop result = %+v, want stopped with preservedSessions=1", stopRes)
	}
	<-srv.exited
	srv.cmd = nil
	if _, err := os.Stat(sockPath); err != nil {
		t.Fatalf("expected sidecar socket preserved after default stop: %v", err)
	}

	// Offline `webmux stop --kill-sessions` cleans up surviving sidecars.
	stdout, stderr, code = srv.runCLI("stop", "--config", srv.cfgPath, "--kill-sessions", "--json")
	if code != 0 {
		t.Fatalf("offline stop --kill-sessions failed (%d): %s %s", code, stdout, stderr)
	}
	var offRes contract.StopV1
	if err := json.Unmarshal([]byte(stdout), &offRes); err != nil {
		t.Fatalf("decode offline stop json: %v", err)
	}
	if offRes.Result != contract.StopStopped {
		t.Fatalf("offline stop --kill-sessions result = %+v, want stopped", offRes)
	}
	if _, err := os.Stat(sockPath); !os.IsNotExist(err) {
		t.Fatalf("expected sidecar socket removed after offline --kill-sessions, err=%v", err)
	}

	// Online `webmux stop --kill-sessions` stops server and kills sidecars together.
	srv.start()
	info2 := srv.createSession([]string{"/bin/sh", "-c", "printf 'ONLINE_KILL\\n'; exec sleep 60"}, "OnlineKill")
	srv.waitBuffer(info2.ID, "ONLINE_KILL", 5*time.Second)
	sock2, _ := runtime.PTYSocketPath(ptyDir, info2.ID)
	stdout, stderr, code = srv.runCLI("stop", "--config", srv.cfgPath, "--kill-sessions", "--json")
	if code != 0 {
		t.Fatalf("online stop --kill-sessions failed (%d): %s %s", code, stdout, stderr)
	}
	<-srv.exited
	srv.cmd = nil
	if _, err := os.Stat(sock2); !os.IsNotExist(err) {
		t.Fatalf("expected sidecar socket removed after online --kill-sessions, err=%v", err)
	}

	// inproc fallback creates no sidecar sockets and ends sessions on SIGTERM.
	inproc := newIsolatedServer(t, `pty_backend = "inproc"`)
	inproc.start()
	inprocInfo := inproc.createSession([]string{"/bin/sh", "-c", "printf 'INPROC_OK\\n'; exec sleep 60"}, "Inproc")
	inproc.waitBuffer(inprocInfo.ID, "INPROC_OK", 5*time.Second)
	inprocPTYDir, _ := runtime.PTYDir(inproc.stateDir, func(string) string { return "" })
	if entries, err := os.ReadDir(inprocPTYDir); err == nil && len(entries) > 0 {
		t.Fatalf("expected no ptyd sockets under inproc backend, found %d entries", len(entries))
	}
	inproc.stopSignal(syscall.SIGTERM)
	inproc.start()
	code2, _ := inproc.apiDo(http.MethodGet, "/api/sessions/"+inprocInfo.ID, nil)
	if code2 != http.StatusNotFound {
		t.Fatalf("inproc session unexpectedly survived restart: HTTP %d", code2)
	}
}

func TestPTYSidecarTenSessionRSSAndThroughputBaseline(t *testing.T) {
	srv := newIsolatedServer(t, "")
	srv.start()

	ids := make([]string, 0, 10)
	for i := range 10 {
		info := srv.createSession([]string{"/bin/sh", "-c", fmt.Sprintf("printf 'SESS_%d\\n'; exec cat", i)}, fmt.Sprintf("S%d", i))
		ids = append(ids, info.ID)
	}
	for i, id := range ids {
		srv.waitBuffer(id, fmt.Sprintf("SESS_%d", i), 5*time.Second)
	}

	// Measure per-sidecar VmRSS on Linux.
	if goruntime.GOOS == "linux" {
		ptyDir, err := runtime.PTYDir(srv.stateDir, func(k string) string {
			for _, kv := range srv.env {
				if strings.HasPrefix(kv, k+"=") {
					return strings.TrimPrefix(kv, k+"=")
				}
			}
			return ""
		})
		if err != nil {
			t.Fatal(err)
		}
		var totalKB int64
		var count int64
		for _, id := range ids {
			_, pidPath := runtime.PTYSocketPath(ptyDir, id)
			pid, _, err := ptyproto.ReadPIDFile(pidPath)
			if err != nil {
				t.Fatalf("ReadPIDFile(%s): %v", id, err)
			}
			rssKB := readLinuxVmRSSKB(pid)
			if rssKB <= 0 {
				t.Fatalf("invalid VmRSS for ptyd pid %d", pid)
			}
			totalKB += rssKB
			count++
		}
		avgMB := float64(totalKB) / float64(count) / 1024.0
		t.Logf("10-session ptyd RSS baseline: avg=%.2f MiB total=%.2f MiB", avgMB, float64(totalKB)/1024.0)
		if avgMB > 32.0 {
			t.Fatalf("ptyd average RSS %.2f MiB exceeded 32 MiB budget", avgMB)
		}
	}

	// Stream 4 MiB through a sidecar session and check throughput without stalling.
	start := time.Now()
	blast := srv.createSession([]string{"/bin/sh", "-c", "dd if=/dev/zero bs=65536 count=64 2>/dev/null | tr '\\0' 'X'; printf '\\nBLAST_END\\n'; exec sleep 5"}, "Blast")
	srv.waitBuffer(blast.ID, "BLAST_END", 10*time.Second)
	elapsed := time.Since(start)
	mbPerSec := 4.0 / elapsed.Seconds()
	t.Logf("ptyd 4 MiB output baseline: elapsed=%v throughput=%.2f MiB/s", elapsed, mbPerSec)
	_ = binary.BigEndian // ensure package import consistency if needed
}

func readLinuxVmRSSKB(pid int) int64 {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				v, _ := strconv.ParseInt(fields[1], 10, 64)
				return v
			}
		}
	}
	return 0
}
