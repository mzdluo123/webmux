package historysource

import (
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// FileIdentity distinguishes replaced native stores without depending on paths
// or modification times. A rename preserves identity; a replacement does not.
func FileIdentity(info os.FileInfo) string { return fileIdentity(info) }

// PathIdentity returns the stable on-disk file identity for path (volume/file
// index on Windows, device/inode on Unix). A rename preserves identity; a
// replacement within NTFS's tunneling window does not.
func PathIdentity(path string, info os.FileInfo) string { return pathIdentity(path, info) }

// SQLiteFileURL builds a canonical file: URL for opening a local SQLite
// database read-only across Unix and Windows paths.
func SQLiteFileURL(path string) (url.URL, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return url.URL{}, err
	}
	return sqliteFileURL(abs, runtime.GOOS == "windows")
}

func sqliteFileURL(abs string, isWindows bool) (url.URL, error) {
	if !isWindows {
		return url.URL{Scheme: "file", Path: abs}, nil
	}
	p := abs
	if strings.HasPrefix(p, `\\?\UNC\`) || strings.HasPrefix(p, `\\?\unc\`) {
		return url.URL{}, ErrUnavailable
	}
	if strings.HasPrefix(p, `\\?\`) {
		rest := p[4:]
		if len(rest) >= 2 && rest[1] == ':' {
			p = rest
		} else {
			return url.URL{}, ErrUnavailable
		}
	}
	if strings.HasPrefix(p, `\\`) {
		return url.URL{}, ErrUnavailable
	}
	uriPath := strings.ReplaceAll(p, `\`, `/`)
	if !strings.HasPrefix(uriPath, "/") {
		uriPath = "/" + uriPath
	}
	return url.URL{Scheme: "file", Path: uriPath}, nil
}
