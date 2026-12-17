// Command webmux-tray runs WebMux on Windows (natively and/or inside WSL) from
// the Windows notification area. Build it with -ldflags "-H=windowsgui".
package main

import (
	"context"
	"fmt"
	stdlog "log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"

	"github.com/rainchan/webmux/internal/client"
	"github.com/rainchan/webmux/internal/config"
	"github.com/rainchan/webmux/internal/localclient"
	"github.com/rainchan/webmux/internal/pathutil"
	"github.com/rainchan/webmux/internal/tray"
	"github.com/rainchan/webmux/internal/tray/traysys"
	"github.com/rainchan/webmux/internal/tray/winui"
	"github.com/rainchan/webmux/internal/update"
	"github.com/rainchan/webmux/internal/wslclient"
)

var version = "dev"

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "version":
			fmt.Println(version)
			return
		case "quit":
			os.Exit(traysys.QuitCommand(os.Args[2:], stopKeepalive))
		case "firewall":
			os.Exit(traysys.FirewallCommand(os.Args[2:]))
		}
	}
	if err := run(); err != nil {
		_, _ = windows.MessageBox(0, windows.StringToUTF16Ptr("WebMux 托盘无法启动："+err.Error()), windows.StringToUTF16Ptr("WebMux"), windows.MB_OK|windows.MB_ICONERROR)
		os.Exit(1)
	}
}

func run() error {
	instance, err := traysys.AcquireInstance()
	if err != nil {
		return err
	}
	if instance == nil {
		// Another tray runs and now shows its status.
		return nil
	}

	appData, err := windows.KnownFolderPath(windows.FOLDERID_RoamingAppData, 0)
	if err != nil {
		return err
	}
	localAppData, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.Abs(exe); err != nil {
		return err
	}

	log, err := tray.OpenLog(filepath.Join(localAppData, "WebMux", "tray.log"), tray.DefaultLogLimit)
	if err != nil {
		return err
	}
	defer func() { _ = log.Close() }()
	stdlog.SetOutput(log)

	runner := tray.ExecRunner{}
	keepalive := openKeepalive(localAppData, runner)
	environ := os.Environ()
	defaultNativeExe := filepath.Join(filepath.Dir(exe), "webmux.exe")
	hasNative := isRegularFile(defaultNativeExe)
	defaultNativeLog := filepath.Join(localAppData, "WebMux", "webmux-native.log")

	newWSLService := func(s tray.Settings) *tray.WSLService {
		return &tray.WSLService{
			Runner:      runner,
			Target:      tray.TargetOf(s),
			LogFile:     s.LogFile,
			Environ:     environ,
			KeepAlive:   keepalive,
			Version:     version,
			DownloadDir: filepath.Join(localAppData, "WebMux", "downloads"),
			Digests:     tray.BuiltinDigests(),
			Logf:        log.Printf,
			Dial: func(t tray.Target) localclient.Dialer {
				return &wslclient.BridgeDialer{
					Command: func() *exec.Cmd {
						inv := t.Bridge()
						return wslclient.NewCommand(inv.Argv, inv.Env...)
					},
					Stderr: log,
				}
			},
		}
	}

	expandNativePath := func(p string) string {
		p = strings.TrimSpace(p)
		if p == "" {
			return ""
		}
		if expanded, err := pathutil.Expand(p); err == nil {
			return expanded
		}
		return p
	}

	newNativeService := func(s tray.Settings) *tray.NativeService {
		nativeExe := expandNativePath(s.NativeWebmux)
		if nativeExe == "" {
			nativeExe = defaultNativeExe
		}
		nativeLog := expandNativePath(s.NativeLogFile)
		if nativeLog == "" {
			nativeLog = defaultNativeLog
		}
		nativeConfig := expandNativePath(s.NativeConfig)
		return &tray.NativeService{
			Runner:     runner,
			Executable: nativeExe,
			Config:     nativeConfig,
			LogFile:    nativeLog,
			Logf:       log.Printf,
			Dial: func() localclient.Dialer {
				return nativeSocketDialer{configPath: nativeConfig}
			},
		}
	}

	newService := func(s tray.Settings) tray.ManagedService {
		exeAvail := hasNative || strings.TrimSpace(s.NativeWebmux) != ""
		if s.ResolveBackend(exeAvail) == tray.BackendWindows {
			return newNativeService(s)
		}
		return newWSLService(s)
	}

	winui.Run(winui.Options{
		Version:          version,
		SettingsPath:     filepath.Join(appData, "WebMux", "tray.json"),
		Log:              log,
		Runner:           runner,
		NewService:       newService,
		NewWSLService:    newWSLService,
		NativeAvailable:  hasNative,
		Reach:            winui.NewReacher(),
		Instance:         instance,
		Executable:       exe,
		Installed:        traysys.InstalledCopy(exe),
		LaunchInstaller:  traysys.LaunchInstaller,
		AutostartEnabled: traysys.AutostartEnabled,
		SetAutostart:     traysys.SetAutostart,
		InspectFirewall:  inspectFirewall,
		ApplyFirewall: func(path string, allow, clearBlocks bool) tray.FirewallApplyResult {
			return tray.FirewallApplyResult(traysys.ApplyFirewall(path, allow, clearBlocks))
		},
		AdapterCategories: adapterCategories,
		SystemTheme:       systemTheme,
		OpenURL:           traysys.OpenURL,
		OpenInNotepad:     traysys.OpenInNotepad,
		WSLPath:           traysys.WSLPath,
		UpdatesDir:        filepath.Join(localAppData, "WebMux", "updates"),
		Releases:          func(ch update.Channel) tray.ReleaseClient { return update.Client{Channel: ch} },
	})
	return nil
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

type nativeSocketDialer struct {
	configPath string
}

func (d nativeSocketDialer) DialContext(ctx context.Context) (net.Conn, error) {
	cfgPath := config.DefaultPath()
	explicit := false
	if d.configPath != "" {
		explicit = true
		if expanded, err := pathutil.Expand(d.configPath); err == nil {
			cfgPath = expanded
		} else {
			cfgPath = d.configPath
		}
	}
	located := client.Locate(cfgPath, explicit)
	if located.Socket == "" {
		return nil, localclient.ErrNotRunning
	}
	return (localclient.UnixDialer{Path: located.Socket}).DialContext(ctx)
}

func openKeepalive(localAppData string, runner tray.Runner) *tray.Keepalive {
	return &tray.Keepalive{
		Runner:   runner,
		Path:     filepath.Join(localAppData, "WebMux", "keepalive.json"),
		Identify: traysys.Identify,
		Kill:     traysys.Kill,
	}
}

func stopKeepalive() error {
	localAppData, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil {
		return err
	}
	return openKeepalive(localAppData, tray.ExecRunner{}).Stop()
}

func inspectFirewall(exe string) tray.FirewallCheck {
	st, err := traysys.InspectFirewall(exe)
	if err != nil {
		return tray.FirewallCheck{Checked: true, Err: err.Error()}
	}
	return tray.FirewallCheck{
		Checked:              true,
		RulePresent:          st.RulePresent,
		RuleValid:            st.RuleValid,
		AllowedPrivateDomain: st.AllowedPrivateDomain,
		LocalBlocks:          st.LocalBlockNames,
		ManualLocalBlock:     st.ManualLocalBlock,
		PolicyBlocked:        st.PolicyBlocked,
		DomainShielded:       st.Profiles.Domain.BlockAllInbound,
		PrivateShielded:      st.Profiles.Private.BlockAllInbound,
	}
}

func adapterCategories() map[string]tray.NetworkCategory {
	raw := traysys.AdapterCategories()
	if len(raw) == 0 {
		return nil
	}
	out := make(map[string]tray.NetworkCategory, len(raw))
	for name, cat := range raw {
		out[name] = tray.NetworkCategory(cat)
	}
	return out
}

func systemTheme() (dark bool, accentRGB uint32, hasAccent bool) {
	pref := traysys.SystemTheme()
	return pref.Dark, pref.AccentRGB, pref.HasAccent
}
