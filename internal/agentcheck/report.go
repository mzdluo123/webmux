package agentcheck

import (
	"slices"
	"time"

	"github.com/rainchan/webmux/internal/agentcatalog"
	"github.com/rainchan/webmux/internal/agentprofile"
)

// UpdateStatus describes the version check state of one tool or connector.
type UpdateStatus string

const (
	StatusNotInstalled      UpdateStatus = "not_installed"
	StatusUnchecked         UpdateStatus = "unchecked"
	StatusUpToDate          UpdateStatus = "up_to_date"
	StatusUpdateAvailable   UpdateStatus = "update_available"
	StatusSourceUnavailable UpdateStatus = "source_unavailable"
	StatusCheckFailed       UpdateStatus = "check_failed"
)

// ConnectorStatus reports the local installation and upstream update state of
// an external ACP connector binary.
type ConnectorStatus struct {
	Executable       string
	Title            string
	Installed        bool
	Path             string
	InstalledVersion string
	LatestVersion    string
	VerifiedVersion  string
	BelowVerified    bool
	UpdateStatus     UpdateStatus
	CheckError       string
	InstallCommand   string
	UpgradeCommand   string
	DocsURL          string
}

// ToolStatus reports the local installation and upstream update state of one
// built-in CLI agent tool.
type ToolStatus struct {
	ID               string
	Title            string
	Icon             string
	Kind             agentcatalog.Kind
	Installed        bool
	Executable       string
	Executables      []string
	Path             string
	InstalledVersion string
	LatestVersion    string
	VerifiedVersion  string
	BelowVerified    bool
	UpdateStatus     UpdateStatus
	CheckError       string
	InstallCommand   string
	UpgradeCommand   string
	DocsURL          string
	Connector        *ConnectorStatus
}

// Report is a point-in-time snapshot of all cataloged CLI agent tools.
type Report struct {
	CheckedAt       time.Time
	RemoteCheckedAt *time.Time
	Shell           string
	Tools           []ToolStatus
}

func (s *Service) buildReport(snap localSnapshot) Report {
	now := s.now()
	s.mu.Lock()
	remote := make(map[agentprofile.UpstreamSource]remoteEntry, len(s.remoteCached))
	for k, v := range s.remoteCached {
		if now.Sub(v.checkedAt) < s.remoteTTL {
			remote[k] = v
		}
	}
	var remoteCheckedAt *time.Time
	if s.remoteCheckedAt != nil && now.Sub(*s.remoteCheckedAt) < s.remoteTTL {
		ts := *s.remoteCheckedAt
		remoteCheckedAt = &ts
	}
	s.mu.Unlock()

	tools := make([]ToolStatus, 0, len(snap.tools))
	for _, lt := range snap.tools {
		e := lt.entry
		status, latest, checkErr := evaluateStatus(lt.installed, lt.installedVersion, e.Distribution.Upstream, remote)
		var conn *ConnectorStatus
		if lt.connector != nil {
			lc := lt.connector
			ce := lc.entry
			cStatus, cLatest, cErr := evaluateStatus(lc.installed, lc.installedVersion, ce.Distribution.Upstream, remote)
			conn = &ConnectorStatus{
				Executable:       ce.Executable,
				Title:            ce.Title,
				Installed:        lc.installed,
				Path:             lc.path,
				InstalledVersion: lc.installedVersion,
				LatestVersion:    cLatest,
				VerifiedVersion:  ce.VerifiedVersion,
				BelowVerified:    lc.belowVerified,
				UpdateStatus:     cStatus,
				CheckError:       cErr,
				InstallCommand:   ce.Distribution.InstallCommand,
				UpgradeCommand:   ce.Distribution.UpgradeCommand,
				DocsURL:          ce.Distribution.DocsURL,
			}
		}
		tools = append(tools, ToolStatus{
			ID:               e.ID,
			Title:            e.Title,
			Icon:             e.Icon,
			Kind:             e.Kind,
			Installed:        lt.installed,
			Executable:       lt.executable,
			Executables:      slices.Clone(e.Executables),
			Path:             lt.path,
			InstalledVersion: lt.installedVersion,
			LatestVersion:    latest,
			VerifiedVersion:  e.VerifiedVersion,
			BelowVerified:    lt.belowVerified,
			UpdateStatus:     status,
			CheckError:       checkErr,
			InstallCommand:   e.Distribution.InstallCommand,
			UpgradeCommand:   e.Distribution.UpgradeCommand,
			DocsURL:          e.Distribution.DocsURL,
			Connector:        conn,
		})
	}
	return Report{
		CheckedAt:       snap.checkedAt,
		RemoteCheckedAt: remoteCheckedAt,
		Shell:           snap.shell,
		Tools:           tools,
	}
}

func evaluateStatus(installed bool, installedVer string, upstream agentprofile.UpstreamSource, remote map[agentprofile.UpstreamSource]remoteEntry) (status UpdateStatus, latest, checkErr string) {
	if !installed {
		return StatusNotInstalled, "", ""
	}
	if upstream.Kind == agentprofile.UpstreamNone || upstream.Package == "" {
		return StatusSourceUnavailable, "", ""
	}
	rec, ok := remote[upstream]
	if !ok {
		return StatusUnchecked, "", ""
	}
	if rec.err != "" {
		return StatusCheckFailed, "", rec.err
	}
	latest = rec.version
	order, valid := agentprofile.CompareVersions(installedVer, latest)
	if !valid {
		return StatusCheckFailed, latest, "无法解析本地版本号"
	}
	if order < 0 {
		return StatusUpdateAvailable, latest, ""
	}
	return StatusUpToDate, latest, ""
}
