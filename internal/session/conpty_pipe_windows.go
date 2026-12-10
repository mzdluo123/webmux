//go:build windows

package session

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// windowsEnvSortKey returns the environment variable name used for
// case-insensitive sorting in a Windows environment block, preserving
// Windows per-drive hidden variables like "=C:=C:\dir".
func windowsEnvSortKey(entry string) (string, bool) {
	if entry == "" {
		return "", false
	}
	if entry[0] == '=' {
		idx := strings.IndexByte(entry[1:], '=')
		if idx <= 0 {
			return "", false
		}
		return strings.ToUpper(entry[:idx+1]), true
	}
	k, _, ok := strings.Cut(entry, "=")
	if !ok || k == "" {
		return "", false
	}
	return strings.ToUpper(k), true
}

func encodeWindowsEnvBlock(env []string) ([]uint16, error) {
	type keyed struct {
		key   string
		entry string
	}
	dedup := make(map[string]int, len(env))
	items := make([]keyed, 0, len(env))
	for _, entry := range env {
		if strings.ContainsRune(entry, 0) {
			return nil, syscall.EINVAL
		}
		key, ok := windowsEnvSortKey(entry)
		if !ok {
			continue
		}
		if idx, exists := dedup[key]; exists {
			items[idx].entry = entry
			continue
		}
		dedup[key] = len(items)
		items = append(items, keyed{key: key, entry: entry})
	}
	if len(items) == 0 {
		return []uint16{0, 0}, nil
	}
	slices.SortStableFunc(items, func(a, b keyed) int {
		return strings.Compare(a.key, b.key)
	})
	var buf []uint16
	for _, item := range items {
		buf = append(buf, utf16.Encode([]rune(item.entry))...)
		buf = append(buf, 0)
	}
	buf = append(buf, 0)
	return buf, nil
}

// buildBatchCommandLine constructs a %COMSPEC% /d /v:off /s /c "..." command
// line for .bat/.cmd scripts, preventing cmd.exe quote-stripping failures on
// spaced paths and rejecting characters that cannot be safely neutralized in
// batch argument parsing (CVE-2024-24576).
func buildBatchCommandLine(comspec, script string, args []string) (string, error) {
	if strings.ContainsAny(script, "\"%!\r\n\x00") || strings.HasSuffix(script, `\`) {
		return "", fmt.Errorf("%w: unsafe character in batch script path", ErrInvalid)
	}
	var b strings.Builder
	b.WriteString(windows.EscapeArg(comspec))
	b.WriteString(` /d /v:off /s /c "`)
	b.WriteByte('"')
	b.WriteString(script)
	b.WriteByte('"')
	for _, arg := range args {
		if strings.ContainsAny(arg, "\"%!\r\n\x00") {
			return "", fmt.Errorf("%w: unsafe character in batch argument", ErrInvalid)
		}
		b.WriteByte(' ')
		if arg == "" || strings.ContainsAny(arg, " \t&|<>^();,=") {
			if strings.HasSuffix(arg, `\`) {
				return "", fmt.Errorf("%w: unsafe trailing backslash in batch argument", ErrInvalid)
			}
			b.WriteByte('"')
			b.WriteString(arg)
			b.WriteByte('"')
		} else {
			b.WriteString(arg)
		}
	}
	b.WriteByte('"')
	return b.String(), nil
}

// createConPTYInputPipe creates a single-instance named pipe with a protected
// user-only DACL: the write end is overlapped for CancelIoEx deadlines while
// the read end is synchronous for CreatePseudoConsole.
func createConPTYInputPipe() (inRead, inWrite windows.Handle, err error) {
	var rnd [16]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return 0, 0, err
	}
	pipeName := fmt.Sprintf(`\\.\pipe\webmux-conpty-in-%d-%s`, os.Getpid(), hex.EncodeToString(rnd[:]))
	namePtr, err := windows.UTF16PtrFromString(pipeName)
	if err != nil {
		return 0, 0, err
	}
	sd, err := buildPipeSD()
	if err != nil {
		return 0, 0, err
	}
	var pinner runtime.Pinner
	defer pinner.Unpin()
	pinner.Pin(sd)
	sa := &windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: sd,
	}
	openMode := uint32(windows.PIPE_ACCESS_OUTBOUND | windows.FILE_FLAG_OVERLAPPED | windows.FILE_FLAG_FIRST_PIPE_INSTANCE)
	pipeMode := uint32(windows.PIPE_TYPE_BYTE | windows.PIPE_WAIT | windows.PIPE_REJECT_REMOTE_CLIENTS)
	inWrite, err = windows.CreateNamedPipe(namePtr, openMode, pipeMode, 1, 64*1024, 64*1024, 0, sa)
	if err != nil {
		return 0, 0, err
	}
	inRead, err = windows.CreateFile(namePtr, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		_ = windows.CloseHandle(inWrite)
		return 0, 0, err
	}
	return inRead, inWrite, nil
}

func buildPipeSD() (*windows.SECURITY_DESCRIPTOR, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	systemSID, err := windows.CreateWellKnownSid(windows.WinLocalSystemSid)
	if err != nil {
		return nil, err
	}
	var pinner runtime.Pinner
	defer pinner.Unpin()
	pinner.Pin(user.User.Sid)
	pinner.Pin(systemSID)

	entries := []windows.EXPLICIT_ACCESS{
		{
			AccessPermissions: windows.GENERIC_ALL,
			AccessMode:        windows.GRANT_ACCESS,
			Inheritance:       windows.NO_INHERITANCE,
			Trustee: windows.TRUSTEE{
				TrusteeForm:  windows.TRUSTEE_IS_SID,
				TrusteeType:  windows.TRUSTEE_IS_USER,
				TrusteeValue: windows.TrusteeValueFromSID(user.User.Sid),
			},
		},
		{
			AccessPermissions: windows.GENERIC_ALL,
			AccessMode:        windows.GRANT_ACCESS,
			Inheritance:       windows.NO_INHERITANCE,
			Trustee: windows.TRUSTEE{
				TrusteeForm:  windows.TRUSTEE_IS_SID,
				TrusteeType:  windows.TRUSTEE_IS_WELL_KNOWN_GROUP,
				TrusteeValue: windows.TrusteeValueFromSID(systemSID),
			},
		},
	}
	acl, err := windows.ACLFromEntries(entries, nil)
	if err != nil {
		return nil, err
	}
	absSD, err := windows.NewSecurityDescriptor()
	if err != nil {
		return nil, err
	}
	pinner.Pin(acl)
	if err := absSD.SetDACL(acl, true, false); err != nil {
		return nil, err
	}
	if err := absSD.SetControl(windows.SE_DACL_PROTECTED, windows.SE_DACL_PROTECTED); err != nil {
		return nil, err
	}
	return absSD.ToSelfRelative()
}
