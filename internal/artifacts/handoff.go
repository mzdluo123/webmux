package artifacts

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// HandoffDir names the subdirectory where handoff history images are stored
// under a target session's temporary artifacts folder.
const HandoffDir = "handoff"

// WriteHandoffImage atomically writes a frozen handoff PNG under the target
// session's temporary artifacts folder (handoff/) with 0600 permissions.
// Its lifecycle is bound to the target session's artifacts folder.
func (s *Service) WriteHandoffImage(id, name string, data []byte) (string, error) {
	if name == "" || filepath.Base(name) != name || strings.HasPrefix(name, ".") || strings.ContainsAny(name, `/\`) {
		return "", ErrInvalid
	}
	if len(data) == 0 || int64(len(data)) > maxReadUploadBytes {
		return "", ErrInvalid
	}
	dir, err := s.ensure(id, HandoffDir, false)
	if err != nil {
		return "", err
	}
	return writeImage(dir, name, data, sha256.Sum256(data))
}

// StoreReplayImage restores an inline image to the session's uploads. The
// ordinal keeps repeated images distinct within the same message.
func (s *Service) StoreReplayImage(id string, data []byte, ordinal int) (string, error) {
	if len(data) == 0 || int64(len(data)) > maxReadUploadBytes || ordinal < 0 {
		return "", ErrInvalid
	}
	dir, err := s.EnsureUploads(id)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return writeImage(dir, fmt.Sprintf("replay-%x-%d", sum, ordinal), data, sum)
}

func writeImage(dir, name string, data []byte, sum [sha256.Size]byte) (string, error) {
	digest := hex.EncodeToString(sum[:])
	target := filepath.Join(dir, name)
	matches := func(path string) bool {
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(data)) {
			return false
		}
		file, err := os.OpenInRoot(filepath.Dir(path), filepath.Base(path))
		if err != nil {
			return false
		}
		defer func() { _ = file.Close() }()
		hash := sha256.New()
		n, err := io.Copy(hash, io.LimitReader(file, int64(len(data))+1))
		return err == nil && n == int64(len(data)) && hex.EncodeToString(hash.Sum(nil)) == digest
	}
	if _, err := os.Lstat(target); err == nil {
		if matches(target) {
			return target, nil
		}
		return "", ErrInvalid
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", ErrUnavailable
	}
	output, err := os.CreateTemp(dir, ".handoff-")
	if err != nil {
		return "", ErrUnavailable
	}
	defer func() { _ = os.Remove(output.Name()) }()
	defer func() { _ = output.Close() }()
	if _, err := output.Write(data); err != nil {
		return "", ErrUnavailable
	}
	if err := output.Sync(); err != nil {
		return "", ErrUnavailable
	}
	if err := os.Link(output.Name(), target); err != nil {
		if !matches(target) {
			return "", ErrUnavailable
		}
	}
	folder, err := os.Open(dir)
	if err != nil {
		return "", ErrUnavailable
	}
	syncErr := folder.Sync()
	closeErr := folder.Close()
	if syncErr != nil || closeErr != nil {
		return "", ErrUnavailable
	}
	return target, nil
}
