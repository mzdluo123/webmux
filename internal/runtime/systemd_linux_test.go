//go:build linux

package runtime

import "testing"

func TestParseSystemdServiceCgroupIgnoresUserManager(t *testing.T) {
	cases := []struct {
		name string
		body string
		want bool
	}{
		{
			name: "user desktop scope under user@.service",
			body: "0::/user.slice/user-1000.slice/user@1000.service/app.slice/vte-spawn-123.scope\n",
			want: false,
		},
		{
			name: "user manager service itself",
			body: "0::/user.slice/user-1000.slice/user@1000.service\n",
			want: false,
		},
		{
			name: "webmux user service",
			body: "0::/user.slice/user-1000.slice/user@1000.service/app.slice/webmux.service\n",
			want: true,
		},
		{
			name: "system service",
			body: "0::/system.slice/webmux.service\n",
			want: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseSystemdServiceCgroup(tc.body); got != tc.want {
				t.Fatalf("parseSystemdServiceCgroup(%q) = %v, want %v", tc.body, got, tc.want)
			}
		})
	}
}
