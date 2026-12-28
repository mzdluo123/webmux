package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/rainchan/webmux/internal/agentprofile/agents"
	"github.com/rainchan/webmux/internal/config"
	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/launch"
	"github.com/rainchan/webmux/internal/session"
)

type launchHarness struct {
	t       *testing.T
	handler http.Handler
	manager *session.Manager
	store   *launch.Service
	cwd     string
}

func newLaunchHarness(t *testing.T, store *launch.Service) *launchHarness {
	t.Helper()

	cwd := t.TempDir()
	m := session.NewManager(session.Options{DefaultCwd: cwd})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
		defer cancel()
		m.Shutdown(ctx)
	})
	c := config.Config{Token: "secret", DefaultCwd: cwd}
	return &launchHarness{t: t, handler: New(testDeps(t, testServices{Config: c, Manager: m, Launch: store})), manager: m, store: store, cwd: cwd}
}

func openLaunchStore(t *testing.T) *launch.Service {
	t.Helper()
	s := launch.Open(t.TempDir(), agents.Default())
	t.Cleanup(s.Close)
	return s
}

func (h *launchHarness) do(method, path, body string) *httptest.ResponseRecorder {
	h.t.Helper()
	r := httptest.NewRequest(method, "http://webmux.example"+path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer secret")
	w := httptest.NewRecorder()
	h.handler.ServeHTTP(w, r)
	return w
}

func (h *launchHarness) expect(method, path, body string, status int) []byte {
	h.t.Helper()
	w := h.do(method, path, body)
	if w.Code != status {
		h.t.Fatalf("%s %s %s: status %d want %d: %s", method, path, body, w.Code, status, w.Body.String())
	}
	if status >= 400 {
		var response map[string]string
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || response["error"] == "" {
			h.t.Fatalf("error body %q: %v", w.Body.String(), err)
		}
	}
	return w.Body.Bytes()
}

func (h *launchHarness) create(body string) contract.LaunchConfig {
	h.t.Helper()
	var c contract.LaunchConfig
	if err := json.Unmarshal(h.expect("POST", "/api/launch-configs", body, 201), &c); err != nil {
		h.t.Fatal(err)
	}
	return c
}

func TestLaunchConfigCRUD(t *testing.T) {
	h := newLaunchHarness(t, openLaunchStore(t))
	if got := string(h.expect("GET", "/api/launch-configs", "", 200)); strings.TrimSpace(got) != "[]" {
		t.Fatalf("empty list %q", got)
	}
	a := h.create(`{"name":" Claude 恢复 ","icon":"claudecode","cmd":["claude","--resume",""],"env":{"API_KEY":"secret-value","B":"other-secret"},"preview":{"lines":24,"skip":3}}`)
	if len(a.ID) != 8 || a.Name != "Claude 恢复" || !reflect.DeepEqual(a.Cmd, []string{"claude", "--resume", ""}) || a.Env["API_KEY"] != "secret-value" {
		t.Fatalf("created %+v", a)
	}
	if a.Preview == nil || a.Preview.Lines != 24 || a.Preview.Skip != 3 {
		t.Fatalf("created preview %+v", a.Preview)
	}
	b := h.create(`{"name":"shell","cmd":["bash"]}`)
	if a.Icon != "claudecode" || b.Icon != "" {
		t.Fatalf("created icons %q %q", a.Icon, b.Icon)
	}
	raw := h.expect("GET", "/api/launch-configs", "", 200)
	if strings.Contains(string(raw), "secret-value") || strings.Contains(string(raw), "other-secret") || strings.Contains(string(raw), `"env"`) {
		t.Fatalf("list leaks env values: %s", raw)
	}
	var list []map[string]any
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0]["id"] != a.ID || list[1]["id"] != b.ID {
		t.Fatalf("list order %s", raw)
	}
	if list[0]["icon"] != "claudecode" {
		t.Fatalf("list lacks icon: %s", raw)
	}
	if !reflect.DeepEqual(list[0]["envNames"], []any{"API_KEY", "B"}) || !reflect.DeepEqual(list[1]["envNames"], []any{}) {
		t.Fatalf("envNames %s", raw)
	}
	if !reflect.DeepEqual(list[0]["preview"], map[string]any{"lines": float64(24), "skip": float64(3)}) || list[1]["preview"] != nil {
		t.Fatalf("preview %s", raw)
	}
	for _, field := range []string{"createdAt", "updatedAt"} {
		value, _ := list[0][field].(string)
		if parsed, err := time.Parse(time.RFC3339Nano, value); err != nil || !strings.HasSuffix(value, "Z") || parsed.IsZero() {
			t.Fatalf("%s %q: %v", field, value, err)
		}
	}
	raw = h.expect("GET", "/api/launch-configs/"+a.ID, "", 200)
	if !strings.Contains(string(raw), "secret-value") {
		t.Fatalf("single config lacks env: %s", raw)
	}
	raw = h.expect("GET", "/api/launch-configs/"+b.ID, "", 200)
	if !strings.Contains(string(raw), `"env":{}`) {
		t.Fatalf("empty env must be {}: %s", raw)
	}
	var updated contract.LaunchConfig
	if err := json.Unmarshal(h.expect("PUT", "/api/launch-configs/"+a.ID, `{"name":"Claude","cmd":["claude"]}`, 200), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.ID != a.ID || !updated.CreatedAt.Equal(a.CreatedAt) || updated.UpdatedAt.Before(a.UpdatedAt) || len(updated.Env) != 0 || updated.Name != "Claude" || updated.Preview != nil {
		t.Fatalf("whole update %+v", updated)
	}
	if updated.Icon != "" {
		t.Fatalf("whole update did not clear icon: %q", updated.Icon)
	}
	if err := json.Unmarshal(h.expect("PUT", "/api/launch-configs/"+a.ID, `{"name":"Claude","icon":"codex","cmd":["claude"],"preview":{"lines":12,"skip":0}}`, 200), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Icon != "codex" || updated.Preview == nil || updated.Preview.Lines != 12 || updated.Preview.Skip != 0 {
		t.Fatalf("updated icon/preview %q %+v", updated.Icon, updated.Preview)
	}
	h.expect("POST", "/api/launch-configs", `{"name":"Claude ","cmd":["x"]}`, 409)
	h.expect("PUT", "/api/launch-configs/"+b.ID, `{"name":"Claude","cmd":["x"]}`, 409)
	for _, body := range []string{
		`{"name":"","cmd":["x"]}`,
		`{"name":"x"}`,
		`{"name":"x","cmd":[]}`,
		`{"name":"x","cmd":[""]}`,
		`{"name":"x","cmd":["x"],"env":{"WEBMUX_SESSION_ID":"forged"}}`,
		`{"name":"x","cmd":["x"],"env":{"1BAD":"v"}}`,
		`{"name":"x","cmd":["x"],"preview":{"lines":0,"skip":0}}`,
		`{"name":"x","cmd":["x"],"preview":{"lines":10,"skip":51}}`,
		`{"name":"x","cmd":["x"],"id":"abcdefgh"}`,
		`{"name":"x","cmd":["x"],"icon":"https://example.com/icon.svg"}`,
		`{"name":"x","cmd":["x"]}{}`,
		`not json`,
	} {
		h.expect("POST", "/api/launch-configs", body, 400)
		h.expect("PUT", "/api/launch-configs/"+b.ID, body, 400)
	}
	h.expect("GET", "/api/launch-configs/zzzzzzzz", "", 404)
	h.expect("PUT", "/api/launch-configs/zzzzzzzz", `{"name":"y","cmd":["y"]}`, 404)
	h.expect("DELETE", "/api/launch-configs/zzzzzzzz", "", 404)
	h.expect("DELETE", "/api/launch-configs/"+a.ID, "", 204)
	h.expect("GET", "/api/launch-configs/"+a.ID, "", 404)
	if err := json.Unmarshal(h.expect("GET", "/api/launch-configs", "", 200), &list); err != nil || len(list) != 1 || list[0]["id"] != b.ID {
		t.Fatalf("after delete %v %v", list, err)
	}
}

func TestLaunchConfigPresets(t *testing.T) {
	store := openLaunchStore(t)
	if err := store.Seed([]launch.Input{
		{Name: "Shell", Icon: "terminal", Cmd: []string{"/bin/zsh", "-l", "-i"}},
		{Name: "omp", Icon: "pi", Cmd: []string{"omp", "--auto-approve"}, Env: map[string]string{"PI_FORCE_IMAGE_PROTOCOL": "kitty"}, Hybrid: true},
	}); err != nil {
		t.Fatal(err)
	}
	h := newLaunchHarness(t, store)
	var presets []contract.LaunchPreset
	if err := json.Unmarshal(h.expect("GET", "/api/launch-configs/presets", "", 200), &presets); err != nil {
		t.Fatal(err)
	}
	if len(presets) != 2 || presets[0].Name != "Shell" || !reflect.DeepEqual(presets[0].Cmd, []string{"/bin/zsh", "-l", "-i"}) {
		t.Fatalf("presets = %+v", presets)
	}
	var current []contract.LaunchConfigSummary
	if err := json.Unmarshal(h.expect("GET", "/api/launch-configs", "", 200), &current); err != nil {
		t.Fatal(err)
	}
	for _, c := range current {
		if c.Name == "Shell" {
			continue
		}
		h.expect("DELETE", "/api/launch-configs/"+c.ID, "", 204)
	}
	var afterOne []contract.LaunchConfigSummary
	if err := json.Unmarshal(h.expect("POST", "/api/launch-configs/presets", `{"name":"omp"}`, 200), &afterOne); err != nil {
		t.Fatal(err)
	}
	if len(afterOne) != 2 || afterOne[0].Name != "Shell" || afterOne[1].Name != "omp" || !afterOne[1].Chat || !reflect.DeepEqual(afterOne[1].EnvNames, []string{"PI_FORCE_IMAGE_PROTOCOL"}) {
		t.Fatalf("after restore omp = %+v", afterOne)
	}
	h.expect("POST", "/api/launch-configs/presets", `{"name":"Shell"}`, 409)
	h.expect("POST", "/api/launch-configs/presets", `{"name":"unknown"}`, 404)
	h.expect("POST", "/api/launch-configs/presets", `{"unknown":1}`, 400)

	var afterAll []contract.LaunchConfigSummary
	if err := json.Unmarshal(h.expect("POST", "/api/launch-configs/presets", `{}`, 200), &afterAll); err != nil {
		t.Fatal(err)
	}
	if len(afterAll) != 2 || afterAll[0].ID != current[0].ID {
		t.Fatalf("after restore all = %+v", afterAll)
	}
}

func TestTernLaunchConfig(t *testing.T) {
	h := newLaunchHarness(t, openLaunchStore(t))
	const base = "/api/launch-configs"
	for _, body := range []string{
		`{"name":"omp","cmd":["omp"],"ternChat":true}`,
		`{"name":"other","cmd":["opencode"],"chat":true,"ternChat":true}`,
		`{"name":"print","cmd":["omp","-p","x"],"chat":true,"ternChat":true}`,
	} {
		if got := h.expect("POST", base, body, 400); !strings.Contains(string(got), "增强聊天仅适用于开启混合模式的 omp 配置") {
			t.Fatalf("wrong rejection: %s", got)
		}
	}
	c := h.create(`{"name":"omp","cmd":["omp"],"chat":true,"ternChat":true}`)
	if !c.Chat || !c.TernChat {
		t.Fatalf("created %+v", c)
	}
	path := base + "/" + c.ID
	h.expect("PUT", path, `{"name":"renamed","cmd":["omp"],"chat":true}`, 200)
	h.expect("PUT", path, `{"name":"other","cmd":["opencode"],"chat":true}`, 400)
	var list []contract.LaunchConfigSummary
	if err := json.Unmarshal(h.expect("GET", base, "", 200), &list); err != nil || len(list) != 1 || list[0].Name != "renamed" || !list[0].TernChat {
		t.Fatalf("after edit: %+v %v", list, err)
	}
	if got := h.expect("POST", path+"/options", `{}`, 200); strings.TrimSpace(string(got)) != "[]" {
		t.Fatalf("unexpected ACP options: %s", got)
	}
	h.expect("PUT", path, `{"name":"renamed","cmd":["omp"],"chat":true,"ternChat":false}`, 200)
	var updated contract.LaunchConfig
	if err := json.Unmarshal(h.expect("GET", path, "", 200), &updated); err != nil || !updated.Chat || updated.TernChat {
		t.Fatalf("after disabling: %+v %v", updated, err)
	}
}

func TestTernLaunchSessionViewsAndPrompt(t *testing.T) {
	h := newHybridAPI(t, nil)
	agent := filepath.Join(t.TempDir(), "omp")
	if err := os.WriteFile(agent, []byte("#!/bin/sh\nprintf 'args:%s:%s:%s\\n' \"$#\" \"$1\" \"$2\"\nexec cat\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg, err := h.store.Create(launch.Input{Name: "Enhanced", Cmd: []string{agent}, Hybrid: true, TernChat: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, fields := range []string{`"view":"chat","agentConfig":{"model":"other"}`, `"view":"terminal","permissionMode":"auto"`} {
		body := h.expect(`{"configId":"`+cfg.ID+`",`+fields+`}`, 400)
		var failure contract.CreateSessionFailure
		if err := json.Unmarshal(body, &failure); err != nil || failure.Step != contract.CreateStepPrecheck || !strings.Contains(failure.Error, "增强聊天由 omp 管理模型与权限") {
			t.Fatalf("override rejection: %s %v", body, err)
		}
	}
	if len(h.manager.List()) != 0 {
		t.Fatal("invalid overrides started a process")
	}
	staging, err := h.folders.EnsureStaging()
	if err != nil {
		t.Fatal(err)
	}
	for _, view := range []contract.SessionView{"", contract.ViewChat, contract.ViewTerminal} {
		staged := filepath.Join(staging, "example.txt")
		if err := os.WriteFile(staged, []byte("sample"), 0o600); err != nil {
			t.Fatal(err)
		}
		req := contract.CreateSessionRequest{
			ClientRequestID: chatRID(), ConfigID: &cfg.ID, View: view, Prompt: "inspect file",
			Attachments: []contract.ChatAttachment{{Path: staged}},
		}
		body, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		var result contract.CreateSessionResult
		if err := json.Unmarshal(h.expect(string(body), 201), &result); err != nil {
			t.Fatal(err)
		}
		want := view
		if want == "" {
			want = contract.ViewChat
		}
		info := result.Session
		if info.View != want || !info.TernChat || result.InitialInput != nil || !reflect.DeepEqual(info.Cmd, cfg.Cmd) {
			t.Fatalf("view %q: %+v", view, result)
		}
		// The staged file is gone on retry. Re-adopting it or starting a new
		// process would either fail or give us a different session.
		var retry contract.CreateSessionResult
		if err := json.Unmarshal(h.expect(string(body), 201), &retry); err != nil || retry.Session.ID != info.ID {
			t.Fatalf("retry: %+v %v", retry, err)
		}
		uploads, err := h.folders.EnsureUploads(info.ID)
		if err != nil {
			t.Fatal(err)
		}
		adopted := filepath.Join(uploads, "example.txt")
		if data, err := os.ReadFile(adopted); err != nil || string(data) != "sample" {
			t.Fatalf("adopted file: %q %v", data, err)
		}
		item, err := h.manager.Get(info.ID)
		if err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for !strings.Contains(string(item.Buffer()), adopted) && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		got := strings.ReplaceAll(string(item.Buffer()), "\r\n", "\n")
		if !strings.Contains(got, "args:2:--:inspect file\n\n附件路径：\n"+adopted) || strings.Count(got, req.Prompt) != 1 {
			t.Fatalf("view %q: initial command %q", view, got)
		}
	}
}

// A terminal start that fails removes its session after the prompt named the
// adopted files; the same staged attachment must still work on a retry.
func TestFailedTerminalStartKeepsStagedAttachment(t *testing.T) {
	h := newHybridAPI(t, nil)
	agent := filepath.Join(t.TempDir(), "omp")
	cfg, err := h.store.Create(launch.Input{Name: "omp", Cmd: []string{agent}, Hybrid: true})
	if err != nil {
		t.Fatal(err)
	}
	staging, err := h.folders.EnsureStaging()
	if err != nil {
		t.Fatal(err)
	}
	staged := filepath.Join(staging, "example.txt")
	if err := os.WriteFile(staged, []byte("sample"), 0o600); err != nil {
		t.Fatal(err)
	}
	create := func(status int) []byte {
		body, err := json.Marshal(contract.CreateSessionRequest{
			ConfigID: &cfg.ID, View: contract.ViewTerminal, Prompt: "inspect file",
			Attachments: []contract.ChatAttachment{{Path: staged}},
		})
		if err != nil {
			t.Fatal(err)
		}
		return h.expect(string(body), status)
	}
	var failure contract.CreateSessionFailure
	if err := json.Unmarshal(create(400), &failure); err != nil || failure.Step != contract.CreateStepSession || failure.SessionID != "" {
		t.Fatalf("failed start: %+v %v", failure, err)
	}
	if err := os.WriteFile(agent, []byte("#!/bin/sh\nexec cat\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	var result contract.CreateSessionResult
	if err := json.Unmarshal(create(201), &result); err != nil {
		t.Fatal(err)
	}
	uploads, err := h.folders.EnsureUploads(result.Session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(uploads, "example.txt")); err != nil || string(data) != "sample" {
		t.Fatalf("adopted file: %q %v", data, err)
	}
	if _, err := os.Lstat(staged); !os.IsNotExist(err) {
		t.Fatalf("staged file after success: %v", err)
	}
}

func TestTernPromptFallsBackToTerminalInput(t *testing.T) {
	h := newHybridAPI(t, nil)
	agent := filepath.Join(t.TempDir(), "omp")
	// omp treats --help as an option even after --. The adapter must type
	// this prompt after startup rather than passing it on argv or via ACP.
	const script = `#!/bin/sh
printf 'argc:%s\n' "$#"
read -r line
printf 'submitted:%s\n' "$line"
exec cat
`
	if err := os.WriteFile(agent, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg, err := h.store.Create(launch.Input{Name: "Enhanced", Cmd: []string{agent}, Hybrid: true, TernChat: true})
	if err != nil {
		t.Fatal(err)
	}
	var result contract.CreateSessionResult
	if err := json.Unmarshal(h.expect(`{"configId":"`+cfg.ID+`","view":"chat","prompt":"--help"}`, 201), &result); err != nil {
		t.Fatal(err)
	}
	item, err := h.manager.Get(result.Session.ID)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(string(item.Buffer()), "submitted:--help") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	got := string(item.Buffer())
	if !strings.Contains(got, "argc:0") || !strings.Contains(got, "submitted:--help") || result.InitialInput != nil {
		t.Fatalf("initial terminal input: %q, receipt: %+v", got, result.InitialInput)
	}
}

func TestLaunchConfigHybrid(t *testing.T) {
	h := newLaunchHarness(t, openLaunchStore(t))
	var created struct {
		ID          string               `json:"id"`
		Chat        bool                 `json:"chat"`
		ChatSupport contract.ChatSupport `json:"chatSupport"`
	}
	titles := agents.Default().Titles()
	if err := json.Unmarshal(h.expect("POST", "/api/launch-configs", `{"name":"omp","cmd":["omp"],"chat":true}`, 201), &created); err != nil {
		t.Fatal(err)
	}
	if !created.Chat || !reflect.DeepEqual(created.ChatSupport, contract.ChatSupport{Supported: true, Agent: "omp", SupportedAgents: titles}) {
		t.Fatalf("created %+v", created)
	}
	h.expect("POST", "/api/launch-configs", `{"name":"Gemini","cmd":["gemini"],"chat":true}`, 400)
	h.expect("PUT", "/api/launch-configs/"+created.ID, `{"name":"omp","cmd":["omp","-p","x"],"chat":true}`, 400)
	h.expect("PUT", "/api/launch-configs/"+created.ID, `{"name":"omp","cmd":["omp"],"chat":true,"chatSupport":{"supported":true}}`, 400)
	if got, _ := h.store.Get(created.ID); !got.Hybrid || len(got.Cmd) != 1 {
		t.Fatalf("rejected updates changed the config: %+v", got)
	}

	for _, row := range []struct {
		body string
		want contract.ChatSupport
	}{
		{`{"cmd":["opencode"]}`, contract.ChatSupport{Supported: true, Agent: "opencode", SupportedAgents: titles}},
		{`{"cmd":["agy","--dangerously-skip-permissions"]}`, contract.ChatSupport{Supported: true, Agent: "agy", SupportedAgents: titles}},
		{`{"cmd":["opencode","/home/u/proj"]}`, contract.ChatSupport{Reason: "directory_arg", SupportedAgents: titles}},
		{`{"cmd":["/bin/bash","-l"]}`, contract.ChatSupport{Reason: "unknown_agent", SupportedAgents: titles}},
		{`{"cmd":[]}`, contract.ChatSupport{Reason: "unknown_agent", SupportedAgents: titles}},
	} {
		var got contract.ChatSupport
		if err := json.Unmarshal(h.expect("POST", "/api/launch-configs/chat-support", row.body, 200), &got); err != nil || !reflect.DeepEqual(got, row.want) {
			t.Fatalf("hybrid-support %s = %+v, %v", row.body, got, err)
		}
	}
	var claude contract.ChatSupport
	raw := h.expect("POST", "/api/launch-configs/chat-support", `{"cmd":["claude"]}`, 200)
	if err := json.Unmarshal(raw, &claude); err != nil || !claude.Supported || claude.Agent != "claudecode" ||
		claude.Connector == nil || claude.Connector.Executable != "claude-agent-acp" ||
		claude.Connector.InstallCommand != "npm install -g @agentclientprotocol/claude-agent-acp" {
		t.Fatalf("Claude hybrid support = %+v, %v", claude, err)
	}
	h.expect("POST", "/api/launch-configs/chat-support", `{"cmd":["omp"],"x":1}`, 400)
	if list, _ := h.store.List(); len(list) != 1 {
		t.Fatalf("support query created a config: %+v", list)
	}
}

func TestLaunchConfigAuthAndOrigin(t *testing.T) {
	h := newLaunchHarness(t, openLaunchStore(t))
	for _, row := range []struct {
		method, path, body, authorization, origin string
		want                                      int
	}{
		{"GET", "/api/launch-configs", "", "", "", 401},
		{"GET", "/api/launch-configs", "", "Bearer wrong", "", 401},
		{"GET", "/api/launch-configs/presets", "", "", "", 401},
		{"POST", "/api/launch-configs/presets", `{}`, "", "", 401},
		{"POST", "/api/launch-configs/presets", `{}`, "Bearer secret", "https://evil.example", 403},
		{"POST", "/api/launch-configs", `{"name":"x","cmd":["x"]}`, "", "", 401},
		{"POST", "/api/launch-configs/chat-support", `{"cmd":["omp"]}`, "", "", 401},
		{"POST", "/api/launch-configs", `{"name":"x","cmd":["x"]}`, "Bearer secret", "https://evil.example", 403},
		{"GET", "/api/launch-configs", "", "Bearer secret", "https://evil.example", 403},
		{"GET", "/api/launch-configs", "", "Bearer secret", "http://webmux.example", 200},
	} {
		r := httptest.NewRequest(row.method, "http://webmux.example"+row.path, strings.NewReader(row.body))
		r.Header.Set("Authorization", row.authorization)
		r.Header.Set("Origin", row.origin)
		w := httptest.NewRecorder()
		h.handler.ServeHTTP(w, r)
		if w.Code != row.want {
			t.Fatalf("%+v: status %d", row, w.Code)
		}
	}
	if list, _ := h.store.List(); len(list) != 0 {
		t.Fatalf("rejected request created a config: %+v", list)
	}
}

func TestLaunchConfigUnavailable(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "launch-configs.json")
	corrupt := []byte(`{"v":1,"configs":[`)
	if err := os.WriteFile(path, corrupt, 0600); err != nil {
		t.Fatal(err)
	}
	corruptStore := launch.Open(dir, agents.Default())
	t.Cleanup(corruptStore.Close)
	lockDir := t.TempDir()
	owner := launch.Open(lockDir, agents.Default())
	t.Cleanup(owner.Close)
	locked := launch.Open(lockDir, agents.Default())
	t.Cleanup(locked.Close)
	for name, row := range map[string]struct {
		store *launch.Service
		want  string
	}{
		"corrupt": {corruptStore, path},
		"locked":  {locked, filepath.Join(lockDir, "launch-configs.json")},
		"nil":     {nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			h := newLaunchHarness(t, row.store)
			for _, req := range [][2]string{
				{"GET", "/api/launch-configs"},
				{"GET", "/api/launch-configs/presets"},
				{"POST", "/api/launch-configs/presets"},
				{"GET", "/api/launch-configs/abcdefgh"},
				{"POST", "/api/launch-configs"},
				{"PUT", "/api/launch-configs/abcdefgh"},
				{"DELETE", "/api/launch-configs/abcdefgh"},
			} {
				body := ""
				switch {
				case req[1] == "/api/launch-configs/presets" && req[0] == "POST":
					body = `{"name":"Shell"}`
				case req[0] == "POST" || req[0] == "PUT":
					body = `{"name":"x","cmd":["x"]}`
				}
				raw := h.expect(req[0], req[1], body, 503)
				if !strings.Contains(string(raw), "启动配置不可用") || (row.want != "" && !strings.Contains(string(raw), row.want)) {
					t.Fatalf("%v: %s", req, raw)
				}
			}
			h.expect("POST", "/api/sessions", `{"configId":"abcdefgh","cwd":"/definitely/missing"}`, 503)
			h.expect("POST", "/api/sessions", `{"cmd":["/bin/echo","fixed"]}`, 201)
		})
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != string(corrupt) {
		t.Fatalf("corrupt file changed: %q %v", got, err)
	}
}

func TestLaunchConfigSaveFailureReturns500(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	dir := t.TempDir()
	store := launch.Open(dir, agents.Default())
	t.Cleanup(store.Close)
	h := newLaunchHarness(t, store)
	a := h.create(`{"name":"a","cmd":["a"]}`)
	if err := os.Chmod(dir, 0500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0700) })
	h.expect("POST", "/api/launch-configs", `{"name":"b","cmd":["b"],"env":{"K":"secret-value"}}`, 500)
	h.expect("PUT", "/api/launch-configs/"+a.ID, `{"name":"renamed","cmd":["a"]}`, 500)
	h.expect("DELETE", "/api/launch-configs/"+a.ID, "", 500)
	var list []launch.Summary
	if err := json.Unmarshal(h.expect("GET", "/api/launch-configs", "", 200), &list); err != nil || len(list) != 1 || list[0].Name != "a" {
		t.Fatalf("rollback %+v %v", list, err)
	}
}

// waitExit waits for the session to exit and returns its PTY output.
func waitExit(t *testing.T, item *session.Session) string {
	t.Helper()
	select {
	case <-item.Done():
	case <-time.After(5 * time.Second):
		t.Fatalf("session did not exit: %q", item.Buffer())
	}
	return string(item.Buffer())
}

func TestSessionAgentArgs(t *testing.T) {
	h := newLaunchHarness(t, openLaunchStore(t))
	agent := filepath.Join(t.TempDir(), "omp")
	if err := os.WriteFile(agent, []byte("#!/bin/sh\nprintf '<%s>' \"$PROFILE_NAME\" \"$#\" \"$@\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]any{"name": "agent", "cmd": []string{agent}, "env": map[string]string{"PROFILE_NAME": "demo"}})
	if err != nil {
		t.Fatal(err)
	}
	cfg := h.create(string(body))
	shell := h.create(`{"name":"shell","cmd":["/bin/sh"]}`)
	for _, bad := range []string{
		`{"configArgs":["--resume"]}`,
		`{"cmd":["/bin/sh"],"configArgs":["-l"]}`,
		`{"configId":"` + shell.ID + `","configArgs":["--resume"]}`,
		`{"configId":"` + cfg.ID + `","configArgs":["\u0000"]}`,
	} {
		h.expect("POST", "/api/sessions", bad, 400)
	}
	for _, tc := range []struct{ extra, want string }{
		{`,"configArgs":["--model","two words","","$HOME"]`, "<demo><4><--model><two words><><$HOME>"},
		{"", "<demo><0>"},
	} {
		raw := h.expect("POST", "/api/sessions", `{"configId":"`+cfg.ID+`"`+tc.extra+`}`, 201)
		var info contract.SessionInfo
		if err := json.Unmarshal(sessionOf(t, raw), &info); err != nil {
			t.Fatal(err)
		}
		item, err := h.manager.Get(info.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got := waitExit(t, item); !strings.Contains(got, tc.want) {
			t.Fatalf("PTY output %q, want %q", got, tc.want)
		}
	}
}

func TestSessionFromLaunchConfig(t *testing.T) {
	h := newLaunchHarness(t, openLaunchStore(t))
	script := `printf '<%s><%s><%s><%s>' "$FOO" "$#" "$1" "$2"`
	body, _ := json.Marshal(map[string]any{"name": "env test", "cmd": []string{"/bin/sh", "-c", script, "sh", "", "two words"}, "env": map[string]string{"FOO": "from config"}})
	cfg := h.create(string(body))
	var info contract.SessionInfo
	raw := h.expect("POST", "/api/sessions", `{"configId":"`+cfg.ID+`","cwd":"`+h.cwd+`","env":{},"cmd":[],"name":"From config"}`, 201)
	if err := json.Unmarshal(sessionOf(t, raw), &info); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(info.Cmd, cfg.Cmd) || info.Title != "From config" || info.Cwd != h.cwd {
		t.Fatalf("session info %+v", info)
	}
	var fields map[string]any
	if err := json.Unmarshal(sessionOf(t, raw), &fields); err != nil {
		t.Fatal(err)
	}
	if _, ok := fields["env"]; ok {
		t.Fatalf("session info carries env: %s", raw)
	}
	if got, ok := fields["configId"]; !ok || got != cfg.ID {
		t.Fatalf("session info configId %v: %s", got, raw)
	}
	item, err := h.manager.Get(info.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := waitExit(t, item); !strings.Contains(got, "<from config><2><><two words>") {
		t.Fatalf("PTY output %q", got)
	}
}

func TestSessionFromLaunchConfigOutlivesConfig(t *testing.T) {
	h := newLaunchHarness(t, openLaunchStore(t))
	body, _ := json.Marshal(map[string]any{"name": "reader", "cmd": []string{"/bin/sh", "-c", `read line; printf 'got=%s:%s' "$line" "$FOO"`}, "env": map[string]string{"FOO": "kept"}})
	cfg := h.create(string(body))
	var info contract.SessionInfo
	if err := json.Unmarshal(sessionOf(h.t, h.expect("POST", "/api/sessions", `{"configId":"`+cfg.ID+`"}`, 201)), &info); err != nil {
		t.Fatal(err)
	}
	h.expect("DELETE", "/api/launch-configs/"+cfg.ID, "", 204)
	item, err := h.manager.Get(info.ID)
	if err != nil {
		t.Fatal(err)
	}
	if item.Info().ExitCode != nil {
		t.Fatal("session exited after the config was deleted")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := item.WriteContext(ctx, []byte("hello\n")); err != nil {
		t.Fatal(err)
	}
	if got := waitExit(t, item); !strings.Contains(got, "got=hello:kept") {
		t.Fatalf("PTY output %q", got)
	}
}

func TestSessionConfigIDValidation(t *testing.T) {
	h := newLaunchHarness(t, openLaunchStore(t))
	cfg := h.create(`{"name":"echo","cmd":["/bin/echo","hi"]}`)
	missing := filepath.Join(h.cwd, "missing")
	ref := `"configId":"` + cfg.ID + `","cwd":"` + missing + `"`
	for _, body := range []string{
		`{"configId":"","cwd":"` + missing + `"}`,
		`{` + ref + `,"cmd":["/bin/echo"]}`,
		`{` + ref + `,"env":{"FOO":"x"}}`,
		`{` + ref + `,"launchConfig":"x"}`,
	} {
		raw := h.expect("POST", "/api/sessions", body, 400)
		if strings.Contains(string(raw), "directory") {
			t.Fatalf("%s reached directory checks: %s", body, raw)
		}
	}
	h.expect("POST", "/api/sessions", `{"configId":"zzzzzzzz","cwd":"`+missing+`"}`, 404)
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("directory touched: %v", err)
	}
	if got := h.manager.List(); len(got) != 0 {
		t.Fatalf("rejected requests created sessions: %v", got)
	}
	// env: null and env: {} are not conflicts; the cwd error comes after.
	h.expect("POST", "/api/sessions", `{`+ref+`,"env":null}`, 400)
	h.expect("POST", "/api/sessions", `{"configId":"`+cfg.ID+`","env":null,"cmd":null}`, 201)
	// Direct commands retain their explicit environment.
	h.expect("POST", "/api/sessions", `{"cmd":["/bin/echo","fixed"]}`, 201)
	var info contract.SessionInfo
	if err := json.Unmarshal(sessionOf(h.t, h.expect("POST", "/api/sessions", `{"cmd":["/bin/sh","-c","printf '<%s>' \"$BAR\""],"env":{"BAR":"direct"}}`, 201)), &info); err != nil {
		t.Fatal(err)
	}
	item, err := h.manager.Get(info.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := waitExit(t, item); !strings.Contains(got, "<direct>") {
		t.Fatalf("direct env output %q", got)
	}
	h.expect("POST", "/api/sessions", `{"cmd":["/bin/echo"],"env":{"WEBMUX_SESSION_ID":"forged"}}`, 400)
}
