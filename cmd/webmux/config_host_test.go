package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rainchan/webmux/internal/config"
	"github.com/rainchan/webmux/internal/contract"
)

func TestConfigHostSetAndRemove(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.toml")

	// Set creates config.toml when missing and reads token from stdin.
	var stdout, stderr bytes.Buffer
	code := configHost([]string{
		"set", "--config", cfgPath,
		"--id", "wsl",
		"--name", "WSL (Ubuntu)",
		"--url", "http://127.0.0.1:7682/",
		"--platform", "wsl",
		"--token-stdin",
	}, strings.NewReader("secret-wsl-token\r\n"), &stdout, &stderr)
	if code != contract.ExitOK || strings.TrimSpace(stdout.String()) != "changed" {
		t.Fatalf("first set: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}

	loaded, err := config.Load(cfgPath, true)
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	if len(loaded.Hosts) != 1 || loaded.Hosts[0].ID != "wsl" || loaded.Hosts[0].URL != "http://127.0.0.1:7682" || loaded.Hosts[0].Token != "secret-wsl-token" || loaded.Hosts[0].Platform != "wsl" {
		t.Fatalf("unexpected hosts: %+v", loaded.Hosts)
	}

	// Identical set is idempotent ("unchanged").
	stdout.Reset()
	stderr.Reset()
	code = configHost([]string{
		"set", "--config", cfgPath,
		"--id", "wsl",
		"--name", "WSL (Ubuntu)",
		"--url", "http://127.0.0.1:7682",
		"--platform", "wsl",
		"--token-stdin",
	}, strings.NewReader("secret-wsl-token\n"), &stdout, &stderr)
	if code != contract.ExitOK || strings.TrimSpace(stdout.String()) != "unchanged" {
		t.Fatalf("idempotent set: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}

	// Add a second host and update the first in place while preserving the second.
	stdout.Reset()
	code = configHost([]string{
		"set", "--config", cfgPath,
		"--id", "local-mac",
		"--url", "http://127.0.0.1:7683",
		"--platform", "darwin",
	}, strings.NewReader(""), &stdout, &stderr)
	if code != contract.ExitOK {
		t.Fatalf("second host set: code=%d stderr=%q", code, stderr.String())
	}
	stdout.Reset()
	code = configHost([]string{
		"set", "--config", cfgPath,
		"--id", "wsl",
		"--name", "WSL (Debian)",
		"--url", "http://127.0.0.1:7684",
		"--platform", "wsl",
		"--distro", "debian",
		"--token-stdin",
	}, strings.NewReader("rotated-token"), &stdout, &stderr)
	if code != contract.ExitOK || strings.TrimSpace(stdout.String()) != "changed" {
		t.Fatalf("update host set: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	loaded, err = config.Load(cfgPath, true)
	if err != nil {
		t.Fatalf("config.Load after update: %v", err)
	}
	if len(loaded.Hosts) != 2 || loaded.Hosts[0].URL != "http://127.0.0.1:7684" || loaded.Hosts[0].Token != "rotated-token" || loaded.Hosts[0].Distro != "debian" || loaded.Hosts[1].ID != "local-mac" {
		t.Fatalf("unexpected hosts after update: %+v", loaded.Hosts)
	}

	// Remove wsl keeps local-mac intact.
	stdout.Reset()
	code = configHost([]string{"remove", "--config", cfgPath, "--id", "wsl"}, strings.NewReader(""), &stdout, &stderr)
	if code != contract.ExitOK || strings.TrimSpace(stdout.String()) != "changed" {
		t.Fatalf("remove host: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	loaded, err = config.Load(cfgPath, true)
	if err != nil {
		t.Fatalf("config.Load after remove: %v", err)
	}
	if len(loaded.Hosts) != 1 || loaded.Hosts[0].ID != "local-mac" {
		t.Fatalf("unexpected hosts after remove: %+v", loaded.Hosts)
	}

	// Reject non-loopback URL.
	stdout.Reset()
	stderr.Reset()
	code = configHost([]string{"set", "--config", cfgPath, "--id", "bad", "--url", "http://192.168.1.5:7681"}, strings.NewReader(""), &stdout, &stderr)
	if code == contract.ExitOK {
		t.Fatal("expected non-loopback host URL to be rejected")
	}

	// Reject removing nonexistent file returns unchanged OK.
	stdout.Reset()
	code = configHost([]string{"remove", "--config", filepath.Join(t.TempDir(), "missing.toml"), "--id", "wsl"}, strings.NewReader(""), &stdout, &stderr)
	if code != contract.ExitOK || strings.TrimSpace(stdout.String()) != "unchanged" {
		t.Fatalf("remove missing file: code=%d stdout=%q", code, stdout.String())
	}

	// Reject tokens with embedded newlines or exceeding 4096 bytes.
	for _, badTok := range []string{"abc\ndef", strings.Repeat("x", maxHostTokenBytes+1)} {
		stdout.Reset()
		stderr.Reset()
		code = configHost([]string{"set", "--config", cfgPath, "--id", "wsl", "--url", "http://127.0.0.1:7682", "--token-stdin"}, strings.NewReader(badTok), &stdout, &stderr)
		if code == contract.ExitOK {
			t.Fatalf("expected invalid token (len=%d) to be rejected", len(badTok))
		}
	}

	// Preserve UTF-8 BOM and comments belonging to the next section.
	bomPath := filepath.Join(t.TempDir(), "bom.toml")
	initial := "\xef\xbb\xbflisten = \"127.0.0.1:7681\"\n\n[[hosts]]\nid = \"wsl\"\nurl = \"http://127.0.0.1:7682\"\n\n# Push section comment\n[push]\nenabled = true\n"
	if err := os.WriteFile(bomPath, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	code = configHost([]string{"set", "--config", bomPath, "--id", "wsl", "--url", "http://127.0.0.1:7685", "--platform", "wsl"}, strings.NewReader(""), &stdout, &stderr)
	if code != contract.ExitOK {
		t.Fatalf("BOM set failed: code=%d stderr=%q", code, stderr.String())
	}
	rewritten, err := os.ReadFile(bomPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(rewritten, []byte{0xef, 0xbb, 0xbf}) {
		t.Fatalf("UTF-8 BOM was not preserved")
	}
	if !strings.Contains(string(rewritten), "# Push section comment\n[push]") {
		t.Fatalf("next section comment was lost:\n%s", string(rewritten))
	}

	// Preserve EOF comments and ignore brackets inside multiline strings/arrays.
	eofPath := filepath.Join(t.TempDir(), "eof.toml")
	eofInitial := "listen = \"127.0.0.1:7681\"\nallowed_origins = [\n  \"http://127.0.0.1:5173\",\n]\n\n[[hosts]]\nid = \"wsl\"\nname = \"\"\"\n[not-a-section]\nWSL\"\"\"\nurl = \"http://127.0.0.1:7682\"\n\n# Trailing EOF comment\n"
	if err := os.WriteFile(eofPath, []byte(eofInitial), 0o600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	code = configHost([]string{"remove", "--config", eofPath, "--id", "wsl"}, strings.NewReader(""), &stdout, &stderr)
	if code != contract.ExitOK || strings.TrimSpace(stdout.String()) != "changed" {
		t.Fatalf("EOF remove failed: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	eofAfter, err := os.ReadFile(eofPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(eofAfter), "# Trailing EOF comment") {
		t.Fatalf("EOF comment was lost:\n%s", string(eofAfter))
	}

	// Reject inline hosts array cleanly.
	inlinePath := filepath.Join(t.TempDir(), "inline.toml")
	if err := os.WriteFile(inlinePath, []byte("listen = \"127.0.0.1:7681\"\nhosts = [{ id = \"wsl\", url = \"http://127.0.0.1:7682\" }]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	code = configHost([]string{"remove", "--config", inlinePath, "--id", "wsl"}, strings.NewReader(""), &stdout, &stderr)
	if code == contract.ExitOK {
		t.Fatal("expected inline hosts array removal to fail clearly")
	}
	_ = os.Remove(cfgPath)
}
