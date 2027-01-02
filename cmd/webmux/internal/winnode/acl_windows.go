//go:build windows

package winnode

import (
	"errors"
	"strings"

	"golang.org/x/sys/windows"
)

const (
	sidLocalSystem    = "S-1-5-18"
	sidAdministrators = "S-1-5-32-544"
	sidEveryone       = "S-1-1-0"
	sidBuiltinUsers   = "S-1-5-32-545"
)

// ProtectAdminDir applies a protected NTFS DACL granting full access to
// LOCAL SYSTEM, BUILTIN\Administrators, and the current process user SID.
func ProtectAdminDir(dir string) error {
	return applyProtectedSDDL(dir, buildAdminSDDL(true, ""))
}

// ProtectAdminFile applies a protected NTFS DACL to a single file granting full
// access to LOCAL SYSTEM, BUILTIN\Administrators, and the current process user SID.
func ProtectAdminFile(path string) error {
	return applyProtectedSDDL(path, buildAdminSDDL(false, ""))
}

// ProtectWorkerRootDir applies a protected NTFS DACL to the multi-user parent
// workers directory: full access for LOCAL SYSTEM, BUILTIN\Administrators, and
// the service owner, plus non-inherited traverse-only access (SYNCHRONIZE |
// FILE_TRAVERSE, without directory listing) for Authenticated Users so spawned
// per-user workers can traverse into their own SID directory even when
// SeChangeNotifyPrivilege is disabled by Group Policy.
func ProtectWorkerRootDir(dir string) error {
	sddl := buildAdminSDDL(true, "(A;;0x100020;;;AU)")
	return applyProtectedSDDL(dir, sddl)
}

// ProtectUserDir applies a protected NTFS DACL to a per-user worker directory,
// granting full access to LOCAL SYSTEM, BUILTIN\Administrators, and userSID.
func ProtectUserDir(dir, userSID string) error {
	if strings.TrimSpace(userSID) == "" {
		return errors.New("user SID is required")
	}
	sddl := "D:P(A;OICI;GA;;;SY)(A;OICI;GA;;;BA)"
	if userSID != sidLocalSystem && userSID != sidAdministrators {
		sddl += "(A;OICI;GA;;;" + userSID + ")"
	}
	return applyProtectedSDDL(dir, sddl)
}

// HasProtectedDACL reports whether path has SE_DACL_PROTECTED enabled and its
// string SDDL grants no ACEs to Everyone (WD) or BUILTIN\Users (BU).
func HasProtectedDACL(path string) (bool, error) {
	sd, err := windows.GetNamedSecurityInfo(
		path,
		windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION,
	)
	if err != nil {
		return false, err
	}
	ctrl, _, err := sd.Control()
	if err != nil {
		return false, err
	}
	if ctrl&windows.SE_DACL_PROTECTED == 0 {
		return false, nil
	}
	sddl := sd.String()
	for _, broad := range []string{";;;WD)", ";;;BU)", ";;;" + sidEveryone + ")", ";;;" + sidBuiltinUsers + ")"} {
		if strings.Contains(sddl, broad) {
			return false, nil
		}
	}
	return true, nil
}

func buildAdminSDDL(inherit bool, extraACE string) string {
	flags := ""
	if inherit {
		flags = "OICI"
	}
	sddl := "D:P(A;" + flags + ";GA;;;SY)(A;" + flags + ";GA;;;BA)"
	if cur := currentProcessUserSID(); cur != "" && cur != sidLocalSystem && cur != sidAdministrators {
		sddl += "(A;" + flags + ";GA;;;" + cur + ")"
	}
	return sddl + extraACE
}

func applyProtectedSDDL(path, sddl string) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("target path is empty")
	}
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(
		path,
		windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil,
		nil,
		dacl,
		nil,
	)
}

func currentProcessUserSID() string {
	tok, err := windows.OpenCurrentProcessToken()
	if err != nil {
		return ""
	}
	defer func() { _ = tok.Close() }()
	tu, err := tok.GetTokenUser()
	if err != nil || tu == nil || tu.User.Sid == nil {
		return ""
	}
	return tu.User.Sid.String()
}

// resolveSIDUserInfo resolves a verified Windows SID into canonical SAM account
// and domain names suitable for LoadUserProfileW and audit display, falling
// back to input credentials when local/DC account translation is unavailable.
func resolveSIDUserInfo(sidObj *windows.SID, fallbackDomain, fallbackUser string) (WinUserInfo, string, error) {
	if sidObj == nil {
		return WinUserInfo{}, "", errors.New("nil windows user SID")
	}
	sid := sidObj.String()
	parsedSID, err := windows.StringToSid(sid)
	if err != nil || parsedSID.String() != sid {
		return WinUserInfo{}, "", errors.New("invalid windows user SID")
	}
	if account, domain, _, lookupErr := sidObj.LookupAccount(""); lookupErr == nil && strings.TrimSpace(account) != "" {
		return WinUserInfo{
			SID:      sid,
			Domain:   domain,
			Username: account,
		}, account, nil
	}
	profileUser := fallbackUser
	if at := strings.IndexByte(profileUser, '@'); at > 0 {
		profileUser = profileUser[:at]
	}
	return WinUserInfo{
		SID:      sid,
		Domain:   fallbackDomain,
		Username: fallbackUser,
	}, profileUser, nil
}
