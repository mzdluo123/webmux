package traysys

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
)

const (
	installerCRCOffset      = 512
	installerCRCTrailerSize = 12
)

var (
	installerCRCMagic     = [8]byte{'W', 'M', 'C', 'R', 'C', '3', '2', 0x01}
	ErrMissingCRCTrailer  = errors.New("installer is missing deferred CRC32 trailer")
	ErrInstallerTruncated = errors.New("installer file is truncated")
	ErrInstallerCorrupted = errors.New("installer CRC32 mismatch")
)

// StampInstallerCRC computes the IEEE CRC-32 of bytes [512..payloadEnd) of path
// and writes or replaces the 12-byte WMCRC32\x01 trailer at the end of the file.
func StampInstallerCRC(path string) (uint32, error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return 0, err
	}
	defer func() { _ = f.Close() }()

	st, err := f.Stat()
	if err != nil {
		return 0, err
	}
	payloadEnd := st.Size()
	if payloadEnd < installerCRCOffset+28 {
		return 0, ErrInstallerTruncated
	}
	if payloadEnd >= installerCRCOffset+28+installerCRCTrailerSize {
		var tail [installerCRCTrailerSize]byte
		if _, err := f.ReadAt(tail[:], payloadEnd-installerCRCTrailerSize); err == nil &&
			bytes.Equal(tail[:8], installerCRCMagic[:]) {
			payloadEnd -= installerCRCTrailerSize
		}
	}

	sum, err := computeRangeCRC32(f, installerCRCOffset, payloadEnd-installerCRCOffset)
	if err != nil {
		return 0, err
	}
	var trailer [installerCRCTrailerSize]byte
	copy(trailer[:8], installerCRCMagic[:])
	binary.LittleEndian.PutUint32(trailer[8:], sum)
	if _, err := f.WriteAt(trailer[:], payloadEnd); err != nil {
		return 0, err
	}
	if err := f.Truncate(payloadEnd + installerCRCTrailerSize); err != nil {
		return 0, err
	}
	return sum, f.Sync()
}

// VerifyInstallerCRC checks the deferred IEEE CRC-32 trailer stamped by StampInstallerCRC.
func VerifyInstallerCRC(path string) (uint32, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer func() { _ = f.Close() }()

	st, err := f.Stat()
	if err != nil {
		return 0, err
	}
	size := st.Size()
	if size < installerCRCOffset+28+installerCRCTrailerSize {
		return 0, ErrInstallerTruncated
	}
	var tail [installerCRCTrailerSize]byte
	if _, err := f.ReadAt(tail[:], size-installerCRCTrailerSize); err != nil {
		return 0, err
	}
	if !bytes.Equal(tail[:8], installerCRCMagic[:]) {
		return 0, ErrMissingCRCTrailer
	}
	want := binary.LittleEndian.Uint32(tail[8:])
	payloadLen := size - installerCRCTrailerSize - installerCRCOffset
	got, err := computeRangeCRC32(f, installerCRCOffset, payloadLen)
	if err != nil {
		return 0, err
	}
	if got != want {
		return 0, fmt.Errorf("%w: got 0x%08x, want 0x%08x", ErrInstallerCorrupted, got, want)
	}
	return got, nil
}

func computeRangeCRC32(r io.ReaderAt, offset, length int64) (uint32, error) {
	h := crc32.NewIEEE()
	sr := io.NewSectionReader(r, offset, length)
	buf := make([]byte, 256<<10)
	if _, err := io.CopyBuffer(h, sr, buf); err != nil {
		return 0, err
	}
	return h.Sum32(), nil
}

// VerifyCRCCommand implements `webmux-tray verify-crc <installer.exe>`.
func VerifyCRCCommand(args []string) int {
	if len(args) != 1 || args[0] == "" {
		return 2
	}
	if _, err := VerifyInstallerCRC(args[0]); err != nil {
		return 1
	}
	return 0
}
