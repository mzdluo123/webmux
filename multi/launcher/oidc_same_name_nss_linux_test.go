//go:build linux

package launcher

import "testing"

func TestAcceptsOIDCSameNameNSSRequiresMatchingAssertions(t *testing.T) {
	uid, gid := uint32(2001), uint32(2002)
	p := principal{UID: uid, GID: gid, Username: "alice"}
	c := config{MinUID: 1000, SameNameNSS: true}
	base := request{Username: p.Username, ExpectedUID: &uid, ExpectedGID: &gid}

	tests := []struct {
		name string
		q    request
		p    principal
		c    config
		want bool
	}{
		{name: "matching local account", q: base, p: p, c: c, want: true},
		{
			name: "same username with different expected UID",
			q: func() request {
				wrong := uid + 1
				q := base
				q.ExpectedUID = &wrong
				return q
			}(),
			p: p, c: c,
		},
		{
			name: "same username with different expected GID",
			q: func() request {
				wrong := gid + 1
				q := base
				q.ExpectedGID = &wrong
				return q
			}(),
			p: p, c: c,
		},
		{
			name: "missing expected UID",
			q: func() request {
				q := base
				q.ExpectedUID = nil
				return q
			}(),
			p: p, c: c,
		},
		{
			name: "missing expected GID",
			q: func() request {
				q := base
				q.ExpectedGID = nil
				return q
			}(),
			p: p, c: c,
		},
		{
			name: "different username",
			q: func() request {
				q := base
				q.Username = "bob"
				return q
			}(),
			p: p, c: c,
		},
		{
			name: "root account",
			q: func() request {
				q := base
				q.Username = "root"
				return q
			}(),
			p: principal{Username: "root", UID: 0, GID: 0}, c: c,
		},
		{
			name: "below minimum UID",
			q:    base,
			p:    principal{UID: 999, GID: gid, Username: "alice"}, c: c,
		},
		{
			name: "zero GID",
			q:    base,
			p:    principal{UID: uid, Username: "alice"}, c: c,
		},
		{
			name: "configured suffix",
			q:    base,
			p:    p,
			c:    config{MinUID: 1000, SameNameNSS: true, OIDCSuffix: "@lab.example"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := acceptsOIDC(tt.q, tt.p, tt.c); got != tt.want {
				t.Fatalf("acceptsOIDC() = %t, want %t", got, tt.want)
			}
		})
	}
}

func TestAcceptsOIDCWithoutSameNameNSSRejectsLocalAccount(t *testing.T) {
	uid, gid := uint32(0), uint32(0)
	q := request{Username: "root", ExpectedUID: &uid, ExpectedGID: &gid}
	p := principal{UID: 0, GID: 0, Username: "root"}
	if acceptsOIDC(q, p, config{MinUID: 1000}) {
		t.Fatal("local root account passed without same-name NSS enrollment")
	}
}
