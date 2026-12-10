//go:build windows

package tunnel

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const fakeCloudflaredGo = `package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	dir := os.Getenv("FAKE_DIR")
	_ = os.WriteFile(filepath.Join(dir, "argv"), []byte(strings.Join(os.Args[1:], "\n")+"\n"), 0o600)
	tok, ok := os.LookupEnv("TUNNEL_TOKEN")
	if !ok {
		tok = "unset"
	}
	_ = os.WriteFile(filepath.Join(dir, "token"), []byte(tok), 0o600)
	switch os.Getenv("FAKE_MODE") {
	case "quick":
		fmt.Fprintln(os.Stderr, "INF |  https://abc-def.trycloudflare.com                    |")
		fmt.Fprintln(os.Stderr, "INF Registered tunnel connection connIndex=0 location=lax")
	case "named":
		fmt.Fprintln(os.Stderr, "INF Registered tunnel connection connIndex=0")
	case "fail":
		fmt.Fprintln(os.Stderr, "ERR invalid tunnel token")
		os.Exit(3)
	}
	time.Sleep(time.Minute)
}
`

func buildFakeCloudflaredWindows(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "main.go")
	bin := filepath.Join(dir, "cloudflared.exe")
	if err := os.WriteFile(src, []byte(fakeCloudflaredGo), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "build", "-o", bin, src)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fake cloudflared: %v\n%s", err, out)
	}
	return bin
}

func TestWindowsQuickNamedAndClose(t *testing.T) {
	bin := buildFakeCloudflaredWindows(t)

	t.Run("quick", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("FAKE_DIR", dir)
		t.Setenv("FAKE_MODE", "quick")
		t.Setenv("tunnel_token", "inherited-mixed-case")
		tun, err := Start(context.Background(), Options{Binary: bin, Local: "http://127.0.0.1:7681"})
		if err != nil {
			t.Fatal(err)
		}
		defer tun.Close()
		select {
		case origin := <-tun.Ready():
			if origin != "https://abc-def.trycloudflare.com" {
				t.Fatalf("origin %q", origin)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("not ready")
		}
		argv, err := os.ReadFile(filepath.Join(dir, "argv"))
		if err != nil {
			t.Fatal(err)
		}
		want := "tunnel\n--no-autoupdate\n--config\n" + os.DevNull + "\n--url\nhttp://127.0.0.1:7681\n"
		if string(argv) != want {
			t.Fatalf("argv %q, want %q", argv, want)
		}
		tok, err := os.ReadFile(filepath.Join(dir, "token"))
		if err != nil || string(tok) != "unset" {
			t.Fatalf("token %q %v", tok, err)
		}
		tun.Close()
		if err := tun.Err(); err != nil {
			t.Fatalf("Close err: %v", err)
		}
	})

	t.Run("named", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("FAKE_DIR", dir)
		t.Setenv("FAKE_MODE", "named")
		tun, err := Start(context.Background(), Options{Binary: bin, Token: "named-secret", Hostname: "term.example.com"})
		if err != nil {
			t.Fatal(err)
		}
		defer tun.Close()
		select {
		case origin := <-tun.Ready():
			if origin != "https://term.example.com" {
				t.Fatalf("origin %q", origin)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("not ready")
		}
		argv, _ := os.ReadFile(filepath.Join(dir, "argv"))
		if strings.Contains(string(argv), "named-secret") {
			t.Fatalf("credential leaked into argv: %q", argv)
		}
		tok, _ := os.ReadFile(filepath.Join(dir, "token"))
		if string(tok) != "named-secret" {
			t.Fatalf("token %q", tok)
		}
	})

	t.Run("fail", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("FAKE_DIR", dir)
		t.Setenv("FAKE_MODE", "fail")
		tun, err := Start(context.Background(), Options{Binary: bin, Local: "http://127.0.0.1:7681"})
		if err != nil {
			t.Fatal(err)
		}
		defer tun.Close()
		select {
		case <-tun.Done():
		case <-time.After(10 * time.Second):
			t.Fatal("process did not exit")
		}
		if err := tun.Err(); err == nil || !strings.Contains(err.Error(), "exit status 3") {
			t.Fatalf("exit err %v", err)
		}
	})
}
