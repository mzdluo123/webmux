package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestDiagnosticFieldsCoverConfiguration(t *testing.T) {
	fields := Fields(Config{})
	var visit func(reflect.Type, string)
	visit = func(typ reflect.Type, prefix string) {
		for i := 0; i < typ.NumField(); i++ {
			f := typ.Field(i)
			key := f.Tag.Get("toml")
			if key == "" {
				key = strings.ToLower(f.Name)
			}
			if key == "-" {
				continue
			}
			if f.Type.Kind() == reflect.Struct {
				visit(f.Type, prefix+key+".")
				continue
			}
			if _, ok := fields[prefix+key]; !ok {
				t.Errorf("new config field needs an explicit safe diagnostic projection: %s%s", prefix, key)
			}
		}
	}
	visit(reflect.TypeFor[Config](), "")
	c := Config{Token: "secret-login", Tunnel: TunnelConfig{Token: "secret-tunnel"}}
	if Fields(c)["token"].Value != true || Fields(c)["tunnel.token"].Value != true {
		t.Fatal("credentials must be booleans")
	}
}
func TestExplicitDefaultStillHasTOMLSource(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("listen = '127.0.0.1:7681'\n[tunnel]\nenabled = false\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if c.Source("listen") != "toml" || c.Source("tunnel.enabled") != "toml" || c.Source("tunnel.token") != "default" {
		t.Fatalf("sources: %v", c.Sources)
	}
	c.SetSource("listen", "cli")
	if Fields(c)["listen"].Source != "cli" || c.BaseSource("listen") != "toml" {
		t.Fatal("CLI precedence lost")
	}
}

func TestPTYBackendConfigAndDiagnostic(t *testing.T) {
	dir := t.TempDir()
	def, err := Load(filepath.Join(dir, "missing.toml"), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := def.Validate(); err != nil {
		t.Fatal(err)
	}
	if got := Fields(def)["pty_backend"]; got.Value != DefaultPTYBackend() || got.Source != "default" {
		t.Fatalf("default pty_backend field = %+v", got)
	}

	inprocPath := filepath.Join(dir, "inproc.toml")
	if err := os.WriteFile(inprocPath, []byte("pty_backend = 'inproc'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(inprocPath, true)
	if err != nil || c.Validate() != nil {
		t.Fatalf("load/validate inproc: %v", err)
	}
	if got := Fields(c)["pty_backend"]; got.Value != PTYBackendInproc || got.Source != "toml" {
		t.Fatalf("toml pty_backend field = %+v", got)
	}

	badPath := filepath.Join(dir, "bad.toml")
	if err := os.WriteFile(badPath, []byte("pty_backend = 'tmux'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	bad, err := Load(badPath, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := bad.Validate(); err == nil {
		t.Fatal("expected invalid pty_backend error")
	}
}
