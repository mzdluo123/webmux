//go:build windows

package update

import (
	"context"
	"errors"
	"io"
	"time"
)

// DownloadTimeout bounds the network part of Apply.
const DownloadTimeout = 30 * time.Minute

// ErrBusy means another apply holds the update lock.
var ErrBusy = errors.New("已有更新在进行")

// ChannelFile is unused on Windows; updates are managed by the Windows installer.
const ChannelFile = ""

// ApplyOptions configures one `webmux update apply` run.
type ApplyOptions struct {
	Current  string
	Exe      string
	GOARCH   string
	Euid     int
	LockPath string
	CacheDir string
	Client   Client
	Run      Runner
	Locks    LockFiles
	Out      io.Writer
}

// ReadChannel defaults to stable on Windows.
func ReadChannel(_ string) (Channel, error) {
	return ChannelStable, nil
}

// WriteChannel reports that channel switching via `webmux update` is Unix-only.
func WriteChannel(_ string, _ Channel) error {
	return errors.New("Windows 上请通过安装程序或托盘管理更新")
}

// Apply reports that package-manager self-update is Unix-only; Windows uses the installer.
func Apply(_ context.Context, _ ApplyOptions) error {
	return errors.New("Windows 上请通过安装程序或托盘更新 WebMux")
}
