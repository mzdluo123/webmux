package wsl

import (
	"slices"
	"testing"
)

func TestParseWindowsDriveMounts(t *testing.T) {
	sample := []byte(`none /mnt/wsl tmpfs rw,relatime 0 0
drivers /usr/lib/wsl/drivers 9p ro,nosuid,nodev,noatime,aname=drivers;fmask=222;dmask=222 0 0
/dev/sdd /mnt/wslg/distro ext4 ro,relatime 0 0
D:\134 /mnt/d 9p rw,noatime,aname=drvfs;path=D:\;uid=1000;gid=1000 0 0
C:\134 /mnt/c 9p rw,noatime,aname=drvfs;path=C:\;uid=1000;gid=1000 0 0
C:\134 /mnt/c 9p rw,noatime,aname=drvfs;path=C:\;uid=1000;gid=1000 0 0
E: /mnt/e drvfs rw,noatime 0 0
F:\134 /win\040drives/f 9p rw,aname=drvfs 0 0
/dev/sda1 /mnt/data ext4 rw,relatime 0 0
`)

	got := ParseWindowsDriveMounts(sample)
	want := []string{"/mnt/c", "/mnt/d", "/mnt/e", "/win drives/f"}
	if !slices.Equal(got, want) {
		t.Fatalf("ParseWindowsDriveMounts = %v, want %v", got, want)
	}
}

func TestIsPathUnderAny(t *testing.T) {
	roots := []string{"/mnt/c", "/mnt/d/"}

	cases := []struct {
		path string
		want bool
	}{
		{"/mnt/c", true},
		{"/mnt/c/Users/dev/AppData/Local/Programs/Microsoft VS Code/bin/copilot-shim/copilot", true},
		{"/mnt/d/tools/claude", true},
		{"/mnt/c/../usr/bin/copilot", false},
		{"/mnt/cache/copilot", false},
		{"/mnt/wsl/bin/copilot", false},
		{"/usr/local/bin/copilot", false},
		{"", false},
	}

	for _, tc := range cases {
		if got := IsPathUnderAny(tc.path, roots); got != tc.want {
			t.Errorf("IsPathUnderAny(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestFilterPathList(t *testing.T) {
	roots := []string{"/mnt/c", "/mnt/d"}
	in := "/usr/local/bin:/mnt/c/Users/dev/AppData/Local/Programs/Microsoft VS Code/bin/copilot-shim:/home/dev/.local/bin:/mnt/d/npm:/mnt/cache/bin"
	got := FilterPathList(in, roots)
	want := "/usr/local/bin:/home/dev/.local/bin:/mnt/cache/bin"
	if got != want {
		t.Fatalf("FilterPathList = %q, want %q", got, want)
	}
}
