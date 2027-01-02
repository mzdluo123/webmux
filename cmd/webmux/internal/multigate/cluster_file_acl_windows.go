//go:build windows

package multigate

import "github.com/rainchan/webmux/cmd/webmux/internal/winnode"

func protectClusterSecretDir(dir string) error {
	return winnode.ProtectAdminDir(dir)
}

func protectClusterSecretFile(path string) error {
	return winnode.ProtectAdminFile(path)
}
