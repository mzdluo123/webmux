//go:build linux

package multigate

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestSSSDBindingDurableAndRejectsCollision(t *testing.T) {
	d := t.TempDir()
	if err := os.Chmod(d, 0700); err != nil {
		t.Fatal(err)
	}
	o := SSSDOptions{Issuer: "https://id.example.test", StateFile: filepath.Join(d, "identities.json"), AllowUnqualified: true, MinimumUID: 1000}
	alice := User{UID: 1001, GID: 2001, Name: "alice"}
	configure := func(r *SSSDResolver) {
		r.lookup = func(_ context.Context, kind, name string) (User, bool, error) {
			if (name != "alice" && name != "1001") || kind == "files" {
				return User{}, false, nil
			}
			return alice, true, nil
		}
	}
	r, e := OpenSSSDResolver(o)
	if e != nil {
		t.Fatal(e)
	}
	configure(r)
	if who, e := r.ResolveVerified(context.Background(), o.Issuer, "first", "alice"); e != nil || who != alice {
		t.Fatal("first trusted binding did not resolve", e)
	}
	if e := r.Close(); e != nil {
		t.Fatal(e)
	}
	r, e = OpenSSSDResolver(o)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	configure(r)
	if who, e := r.ResolveVerified(context.Background(), o.Issuer, "first", "alice"); e != nil || who != alice {
		t.Fatal("binding did not survive restart", e)
	}
	if _, e := r.ResolveVerified(context.Background(), o.Issuer, "second", "alice"); e == nil {
		t.Fatal("an unrelated subject reached old UID")
	}
	alice.GID++
	if _, e := r.ResolveVerified(context.Background(), o.Issuer, "first", "alice"); e == nil {
		t.Fatal("changed identity silently rebound")
	}
}
func TestSSSDAutomaticRefusesLocalCollision(t *testing.T) {
	d := t.TempDir()
	if err := os.Chmod(d, 0700); err != nil {
		t.Fatal(err)
	}
	o := SSSDOptions{Issuer: "https://id.example.test", StateFile: filepath.Join(d, "identities.json"), AllowUnqualified: true}
	r, e := OpenSSSDResolver(o)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	r.lookup = func(_ context.Context, _, name string) (User, bool, error) {
		return User{UID: 2001, GID: 2001, Name: name}, true, nil
	}
	if _, e := r.ResolveVerified(context.Background(), o.Issuer, "legitimate", "alice"); e == nil {
		t.Fatal("local collision passed")
	}
	if _, e := r.ResolveVerified(context.Background(), o.Issuer, "legitimate", "alice@lab.example"); e == nil {
		t.Fatal("silently stripped domain suffix")
	}
}

func TestSSSDRefusesDifferentLocalNameWithSameUID(t *testing.T) {
	d := t.TempDir()
	if err := os.Chmod(d, 0700); err != nil {
		t.Fatal(err)
	}
	o := SSSDOptions{Issuer: "https://id.example.test", StateFile: filepath.Join(d, "identities.json"), AllowUnqualified: true}
	r, e := OpenSSSDResolver(o)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	r.lookup = func(_ context.Context, service, key string) (User, bool, error) {
		if service == "files" && key == "alice" {
			return User{}, false, nil
		}
		if service == "files" && key == "2001" {
			return User{UID: 2001, GID: 2001, Name: "different-local-user"}, true, nil
		}
		return User{UID: 2001, GID: 2001, Name: "alice"}, true, nil
	}
	if _, e := r.ResolveVerified(context.Background(), o.Issuer, "legitimate", "alice"); e == nil {
		t.Fatal("local numeric UID collision passed")
	}
}
