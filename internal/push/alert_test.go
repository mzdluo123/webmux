package push

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rainchan/webmux/internal/attentionkind"
	"github.com/rainchan/webmux/internal/config"
	"github.com/rainchan/webmux/internal/session"
)

func info(id string, kind attentionkind.Kind, source session.AttentionSource, since time.Time) session.Info {
	i := session.Info{ID: id, Title: "t-" + id, Status: session.StatusRunning}
	if kind != "" {
		i.Status = session.StatusWaiting
		i.Attention = &session.Attention{Kind: kind, Source: source, Since: since}
	}
	return i
}

func updated(i session.Info) session.Event     { return session.Event{Type: "updated", Session: &i} }
func snapshot(i ...session.Info) session.Event { return session.Event{Type: "snapshot", Sessions: i} }

func TestTracker(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	t1, t2 := t0.Add(time.Second), t0.Add(2*time.Second)
	const agent, terminal = session.SourceAgent, session.SourceTerminal
	type step struct {
		event session.Event
		want  []string // "<session>:<kind>"
	}
	for _, row := range []struct {
		name  string
		kinds []string
		steps []step
	}{
		{name: "initial snapshot is only a baseline", steps: []step{
			{snapshot(info("aaaaaaaa", attentionkind.Question, agent, t0)), nil},
			{updated(info("aaaaaaaa", attentionkind.Question, agent, t0)), nil},
		}},
		{name: "new question alerts once", steps: []step{
			{snapshot(), nil},
			{session.Event{Type: "created", Session: new(info("aaaaaaaa", "", "", time.Time{}))}, nil},
			{updated(info("aaaaaaaa", attentionkind.Question, agent, t0)), []string{"aaaaaaaa:question"}},
			{updated(info("aaaaaaaa", attentionkind.Question, agent, t0)), nil},
			{updated(info("aaaaaaaa", attentionkind.Question, terminal, t0)), nil},
		}},
		{name: "cleared then raised again", steps: []step{
			{snapshot(info("aaaaaaaa", attentionkind.Question, agent, t0)), nil},
			{updated(info("aaaaaaaa", "", "", time.Time{})), nil},
			{updated(info("aaaaaaaa", attentionkind.Question, agent, t1)), []string{"aaaaaaaa:question"}},
		}},
		{name: "done upgrades to permission", steps: []step{
			{snapshot(), nil},
			{updated(info("aaaaaaaa", attentionkind.Done, agent, t0)), []string{"aaaaaaaa:done"}},
			{updated(info("aaaaaaaa", attentionkind.Permission, agent, t1)), []string{"aaaaaaaa:permission"}},
		}},
		{name: "default kinds skip bell", kinds: config.DefaultPushKinds(), steps: []step{
			{snapshot(), nil},
			{updated(info("aaaaaaaa", attentionkind.Bell, terminal, t0)), nil},
			{updated(info("aaaaaaaa", attentionkind.Notify, terminal, t1)), []string{"aaaaaaaa:notify"}},
		}},
		{name: "unlisted kind then listed upgrade", kinds: []string{"question", "permission"}, steps: []step{
			{snapshot(), nil},
			{updated(info("aaaaaaaa", attentionkind.Done, agent, t0)), nil},
			{updated(info("aaaaaaaa", attentionkind.Permission, agent, t1)), []string{"aaaaaaaa:permission"}},
		}},
		{name: "heuristic waiting and exit never alert", steps: []step{
			{snapshot(), nil},
			{updated(session.Info{ID: "aaaaaaaa", Status: session.StatusWaiting}), nil},
			{updated(session.Info{ID: "aaaaaaaa", Status: session.StatusExited, ExitCode: new(1)}), nil},
		}},
		{name: "resubscribe snapshot catches up once", steps: []step{
			{snapshot(info("aaaaaaaa", attentionkind.Question, agent, t0), info("bbbbbbbb", "", "", time.Time{}), info("cccccccc", attentionkind.Done, agent, t0)), nil},
			{snapshot(info("aaaaaaaa", attentionkind.Question, agent, t0), info("bbbbbbbb", attentionkind.Error, agent, t2)), []string{"bbbbbbbb:error"}},
			{snapshot(info("aaaaaaaa", attentionkind.Question, agent, t0), info("bbbbbbbb", attentionkind.Error, agent, t2)), nil},
			// cccccccc vanished from the snapshot, so a reused ID starts fresh.
			{updated(info("cccccccc", attentionkind.Done, agent, t0)), []string{"cccccccc:done"}},
		}},
		{name: "removed session forgets its key", steps: []step{
			{snapshot(), nil},
			{updated(info("aaaaaaaa", attentionkind.Error, agent, t0)), []string{"aaaaaaaa:error"}},
			{session.Event{Type: "removed", ID: "aaaaaaaa"}, nil},
			{updated(info("aaaaaaaa", attentionkind.Error, agent, t0)), []string{"aaaaaaaa:error"}},
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			kinds := row.kinds
			if kinds == nil {
				kinds = []string{"question", "permission", "error", "done", "notify", "bell"}
			}
			tracker := NewTracker(kinds)
			for i, s := range row.steps {
				var got []string
				for _, a := range tracker.Observe(s.event) {
					got = append(got, a.SessionID+":"+string(a.Kind))
				}
				if strings.Join(got, ",") != strings.Join(s.want, ",") {
					t.Fatalf("step %d (%s): alerts %v, want %v", i, s.event.Type, got, s.want)
				}
			}
		})
	}
}

func TestPayload(t *testing.T) {
	since := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	alert := Alert{SessionID: "abcdefgh", Kind: attentionkind.Permission, Source: session.SourceAgent, Since: since, Title: "deploy"}
	var got struct {
		WebPush      int `json:"web_push"`
		Notification struct {
			Title, Body, Navigate, Tag string
		} `json:"notification"`
		WebMux struct {
			V         int    `json:"v"`
			SessionID string `json:"sessionId"`
			Kind      string `json:"kind"`
			Source    string `json:"source"`
			Since     time.Time
		} `json:"webmux"`
	}
	raw, err := payload(alert, "https://term.example.com", &config.PushConfig{IncludeTitle: true})
	if err != nil || json.Unmarshal(raw, &got) != nil {
		t.Fatalf("payload %s: %v", raw, err)
	}
	n := got.Notification
	if got.WebPush != 8030 || n.Title != "deploy" || n.Body != "等待授权 · Agent 请求执行工具操作" || n.Navigate != "https://term.example.com/s/abcdefgh" || n.Tag != "webmux-abcdefgh" {
		t.Fatalf("notification %+v", got)
	}
	if got.WebMux.V != 1 || got.WebMux.SessionID != "abcdefgh" || got.WebMux.Kind != "permission" || got.WebMux.Source != "agent" || !got.WebMux.Since.Equal(since) {
		t.Fatalf("webmux %+v", got.WebMux)
	}

	for _, row := range []struct {
		name, title string
		include     bool
		want        string
	}{
		{"hidden", "deploy", false, "WebMux"},
		{"empty", "  ", true, "WebMux"},
		{"control characters", "a\x1b[31mb\x07\nc", true, "a[31mbc"},
		{"truncated", strings.Repeat("长", 100), true, strings.Repeat("长", 80)},
	} {
		raw, err := payload(Alert{SessionID: "abcdefgh", Kind: attentionkind.Done, Title: row.title}, "http://127.0.0.1:7681", &config.PushConfig{IncludeTitle: row.include})
		if err != nil || json.Unmarshal(raw, &got) != nil {
			t.Fatalf("%s: %v", row.name, err)
		}
		if got.Notification.Title != row.want {
			t.Errorf("%s: title %q, want %q", row.name, got.Notification.Title, row.want)
		}
		if row.name == "hidden" && strings.Contains(string(raw), "deploy") {
			t.Errorf("hidden title leaked: %s", raw)
		}
	}
}

// An alert built from a notify signal carries none of the OSC body, cwd or
// command: those never enter Alert.
func TestPayloadOmitsTerminalContent(t *testing.T) {
	i := info("abcdefgh", attentionkind.Notify, session.SourceTerminal, time.Now())
	i.Cwd, i.Cmd, i.Preview = "/home/u/secret", []string{"make deploy"}, "构建失败: /home/u/secret"
	tracker := NewTracker(config.DefaultPushKinds())
	tracker.Observe(snapshot())
	alerts := tracker.Observe(updated(i))
	if len(alerts) != 1 {
		t.Fatalf("alerts %v", alerts)
	}
	raw, err := payload(alerts[0], "https://term.example.com", &config.PushConfig{IncludeTitle: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"secret", "make deploy", "构建失败"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("payload leaks %q: %s", secret, raw)
		}
	}
}

// A script's message becomes the body, under the same setting as the title.
func TestPayloadUsesTheScriptMessage(t *testing.T) {
	i := info("abcdefgh", attentionkind.Done, session.SourceCLI, time.Now())
	i.Attention.Message = "release 构建完成"
	tracker := NewTracker(config.DefaultPushKinds())
	tracker.Observe(snapshot())
	alerts := tracker.Observe(updated(i))
	if len(alerts) != 1 {
		t.Fatalf("alerts %v", alerts)
	}
	alerts[0].Title = "Build"
	for _, tc := range []struct {
		cfg         config.PushConfig
		title, body string
	}{
		{config.PushConfig{IncludeTitle: true}, "Build", i.Attention.Message},
		{config.PushConfig{}, fallbackTitle, kindBodies[attentionkind.Done]},
		{config.PushConfig{IncludeTitle: true, IncludeMessage: new(false)}, "Build", kindBodies[attentionkind.Done]},
		{config.PushConfig{IncludeMessage: new(true)}, fallbackTitle, i.Attention.Message},
	} {
		raw, err := payload(alerts[0], "https://term.example.com", &tc.cfg)
		if err != nil {
			t.Fatal(err)
		}
		var n struct {
			Notification notification `json:"notification"`
		}
		if json.Unmarshal(raw, &n) != nil {
			t.Fatal(string(raw))
		}
		if n.Notification.Title != tc.title || n.Notification.Body != tc.body {
			t.Errorf("notification %q / %q, want %q / %q", n.Notification.Title, n.Notification.Body, tc.title, tc.body)
		}
	}
}

func TestKindBodiesAreActionable(t *testing.T) {
	for _, kind := range []attentionkind.Kind{
		attentionkind.Question,
		attentionkind.Permission,
		attentionkind.Error,
		attentionkind.Done,
		attentionkind.Notify,
		attentionkind.Bell,
	} {
		body, ok := kindBodies[kind]
		if !ok {
			t.Errorf("%s: missing body", kind)
			continue
		}
		label, _, found := strings.Cut(body, " · ")
		if !found || label == "" || strings.TrimSpace(label) != label {
			t.Errorf("%s: body %q must start with a short label and “ · ”", kind, body)
		}
	}
}

func TestPayloadWithHostID(t *testing.T) {
	a := Alert{
		HostID:    "wsl",
		HostName:  "WSL Ubuntu",
		SessionID: "abcd2345",
		Kind:      attentionkind.Question,
		Source:    session.SourceAgent,
		Since:     time.Unix(1700000000, 0).UTC(),
		Title:     "agent task",
	}
	raw, err := payload(a, "https://term.example.com", &config.PushConfig{IncludeTitle: true})
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Notification struct{ Title, Navigate, Tag string }
		WebMux       struct {
			HostID    string `json:"hostId"`
			SessionID string `json:"sessionId"`
		}
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Notification.Navigate != "https://term.example.com/h/wsl/s/abcd2345" {
		t.Fatalf("navigate = %q", got.Notification.Navigate)
	}
	if got.Notification.Tag != "webmux-wsl-abcd2345" {
		t.Fatalf("tag = %q", got.Notification.Tag)
	}
	if got.Notification.Title != "WSL Ubuntu · agent task" {
		t.Fatalf("title = %q", got.Notification.Title)
	}
	if got.WebMux.HostID != "wsl" || got.WebMux.SessionID != "abcd2345" {
		t.Fatalf("webmux meta = %+v", got.WebMux)
	}

	rawHidden, err := payload(a, "https://term.example.com", &config.PushConfig{})
	if err != nil {
		t.Fatal(err)
	}
	var hidden struct {
		Notification struct{ Title string }
	}
	if err := json.Unmarshal(rawHidden, &hidden); err != nil {
		t.Fatal(err)
	}
	if hidden.Notification.Title != fallbackTitle {
		t.Fatalf("includeTitle=false leaked host/session title: %q", hidden.Notification.Title)
	}
}

func TestTestPayload(t *testing.T) {
	raw, err := testPayload("https://term.example.com")
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Notification struct{ Title, Body, Tag string }
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Notification.Title != testTitle || got.Notification.Body != testBody || got.Notification.Tag != "webmux-test" {
		t.Fatalf("test notification %+v", got.Notification)
	}
}

// The service worker cannot import Go constants, so its unparseable-payload
// fallback duplicates the server's. Fail here when the two drift apart.
func TestServiceWorkerFallback(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "web", "public", "sw.js"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(raw)
	for _, want := range []string{
		`title: "` + fallbackTitle + `"`,
		`body: "` + fallbackBody + `"`,
	} {
		if !strings.Contains(source, want) {
			t.Errorf("web/public/sw.js does not contain %s", want)
		}
	}
}

func TestCacheExpiringPayload(t *testing.T) {
	expires := time.Date(2026, 2, 1, 12, 5, 0, 0, time.UTC)
	a := Alert{
		HostID:            "gpu-1",
		HostName:          "GPU Box",
		SessionID:         "abcd2345",
		Kind:              CacheExpiringKind,
		Source:            session.SourceAgent,
		Since:             expires,
		Title:             "claude refactor",
		Message:           "secret prompt text must never leak",
		WarnBeforeSeconds: 60,
	}
	if got := urgency(a.Kind); got != "normal" {
		t.Fatalf("urgency = %q, want normal", got)
	}
	raw, err := payload(a, "https://term.example.com", &config.PushConfig{IncludeTitle: true})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "secret prompt") {
		t.Fatalf("cache alert leaked message: %s", raw)
	}
	var got struct {
		WebPush      int `json:"web_push"`
		Notification struct{ Title, Body, Navigate, Tag string }
		WebMux       struct {
			V         int       `json:"v"`
			HostID    string    `json:"hostId"`
			SessionID string    `json:"sessionId"`
			Kind      string    `json:"kind"`
			Since     time.Time `json:"since"`
		}
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.WebPush != 8030 ||
		got.Notification.Title != "GPU Box · claude refactor" ||
		!strings.Contains(got.Notification.Body, "2026-02-01 12:05:00 UTC") || strings.Contains(got.Notification.Body, "秒后") ||
		got.Notification.Navigate != "https://term.example.com/h/gpu-1/s/abcd2345" ||
		got.Notification.Tag != "webmux-cache-gpu-1-abcd2345" {
		t.Fatalf("notification = %+v", got.Notification)
	}
	if got.WebMux.V != 1 || got.WebMux.HostID != "gpu-1" || got.WebMux.SessionID != "abcd2345" || got.WebMux.Kind != "cache_expiring" || !got.WebMux.Since.Equal(expires) {
		t.Fatalf("webmux = %+v", got.WebMux)
	}

	localRaw, err := payload(Alert{SessionID: "abcd2345", Kind: CacheExpiringKind, Source: session.SourceAgent, Since: expires, Title: "local"}, "https://term.example.com", &config.PushConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(localRaw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Notification.Title != fallbackTitle || got.Notification.Tag != "webmux-cache-abcd2345" || got.Notification.Navigate != "https://term.example.com/s/abcd2345" {
		t.Fatalf("local cache alert = %+v", got.Notification)
	}
}
