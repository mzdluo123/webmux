//go:build linux

package multigate

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestSSSDSameNameNSSAllowsOnlyMatchingLocalEntries(t *testing.T) {
	const issuer = "https://id.example.test"
	want := User{UID: 2001, GID: 2002, Name: "alice"}

	tests := []struct {
		name      string
		localName User
		nameFound bool
		localUID  User
		uidFound  bool
		wantOK    bool
	}{
		{
			name:      "matching local account",
			localName: want,
			nameFound: true,
			localUID:  want,
			uidFound:  true,
			wantOK:    true,
		},
		{
			name:      "same local name with different identity",
			localName: User{UID: 2003, GID: 2002, Name: "alice"},
			nameFound: true,
		},
		{
			name:     "different local name with same UID",
			localUID: User{UID: 2001, GID: 2002, Name: "local-alice"},
			uidFound: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Chmod(dir, 0700); err != nil {
				t.Fatal(err)
			}
			r, err := OpenSSSDResolver(SSSDOptions{
				SameNameNSS:      true,
				Issuer:           issuer,
				StateFile:        filepath.Join(dir, "identities.json"),
				AllowUnqualified: true,
				MinimumUID:       1000,
			})
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()

			var firstLookupService string
			lookups := 0
			r.lookup = func(_ context.Context, service, key string) (User, bool, error) {
				if lookups == 0 {
					firstLookupService = service
				}
				lookups++
				switch {
				case service == "" && (key == "alice" || key == "2001"):
					return want, true, nil
				case service == "files" && key == "alice":
					return tt.localName, tt.nameFound, nil
				case service == "files" && key == "2001":
					return tt.localUID, tt.uidFound, nil
				default:
					return User{}, false, nil
				}
			}

			got, err := r.ResolveVerified(context.Background(), issuer, "subject-1", "alice")
			if (err == nil) != tt.wantOK {
				t.Fatalf("ResolveVerified error = %v, want success %t", err, tt.wantOK)
			}
			if tt.wantOK && got != want {
				t.Fatalf("ResolveVerified = %#v, want %#v", got, want)
			}
			if firstLookupService != "" {
				t.Fatalf("first NSS lookup service = %q, want default NSS", firstLookupService)
			}
		})
	}
}
