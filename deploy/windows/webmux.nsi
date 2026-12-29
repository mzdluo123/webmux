; WebMux Windows installer supporting four deployment modes:
;   1. standalone-user    - per-user tray + native server + pre-seeded WSL server
;                           (HKCU, no UAC; default for fresh & silent /S installs)
;   2. standalone-global  - machine-wide Windows service for all users (HKLM, UAC)
;   3. cluster-node       - NAT-tolerant cluster node Windows service (HKLM, UAC)
;   4. cluster-controller - cluster coordinator Windows service (HKLM, UAC)
;
; Built by `make installer`; every input comes from -D:
;   VERSION   release version, x.y.z or x.y.z-dev.n
;   ARCH      amd64 | arm64 (Windows and pre-seeded Linux server)
;   TRAY      absolute path of the tray for ARCH (webmux-tray-windows-<ARCH>.exe,
;             webmux-<VERSION>-tray-windows-<ARCH>.exe for a development version)
;   SERVER    absolute path of the Linux server for ARCH (webmux-linux-<ARCH>,
;             webmux-<VERSION>-linux-<ARCH> for a development version)
;   WINSERVER optional absolute path of the Windows native server for ARCH
;             (installed as $INSTDIR\webmux.exe)
;   ICON      absolute path of the installer icon
;   OUTFILE   absolute output path
;
; Exit codes: 0 done, 2 wrong Windows architecture or a failure while no
; tray had been closed (none ran, or it had not been closed yet), 3 a
; running tray could not be closed (nothing was written), 4 a failure after
; the installed tray was closed (that tray was started again).
;
; Silent mode (/S) over an existing per-user install keeps its directory and
; the login item as they are; internal/tray updates itself this way. Silent
; uninstall (/S) keeps settings and logs; `/S /PURGE` also removes
; %APPDATA%\WebMux and %LOCALAPPDATA%\WebMux (or %ProgramData%\WebMux for
; machine-wide installs).
;
; The installer itself declares `RequestExecutionLevel user`, so per-user and
; silent installs never prompt for UAC. When a user selects a machine-wide or
; cluster mode interactively without Administrator rights, the wizard elevates
; seamlessly via `ExecShell "runas"` with `/MODE=<mode> /ELEVATED=1`.

!ifndef VERSION | ARCH | TRAY | SERVER | ICON | OUTFILE
  !error "VERSION, ARCH, TRAY, SERVER, ICON and OUTFILE must be defined with -D"
!endif

Unicode true
ManifestDPIAware true
ManifestSupportedOS all
!ifdef NSIS_PACKEDVERSION
  !if ${NSIS_PACKEDVERSION} >= 0x0300a000
    ManifestDPIAwareness PerMonitorV2
  !endif
!endif

SetCompressor /SOLID lzma
; The Windows and Linux servers embed the same fonts and web app, about 90 MB
; apart in the solid stream. The default 8 MB window stores both copies;
; 128 MB covers the distance and keeps the installer below the 100 MiB
; download limit of trays up to 0.24.0 (checked by `make installer`).
SetCompressorDictSize 128
RequestExecutionLevel user
; A file that cannot be written fails the install instead of being skipped,
; so .onInstFailed can restart the tray.
AllowSkipFiles off

!include "MUI2.nsh"
!include "LogicLib.nsh"
!include "x64.nsh"
!include "FileFunc.nsh"
!include "nsDialogs.nsh"

!insertmacro GetParameters
!insertmacro GetOptions
!insertmacro GetParent
!insertmacro un.GetParameters
!insertmacro un.GetOptions

!define UNINST_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\WebMux"
; Same value name and quoting as internal/tray/traysys/autostart.go, so the
; tray's "登录时自动启动" check box recognises the entry.
!define RUN_KEY "Software\Microsoft\Windows\CurrentVersion\Run"
!define STARTUP_APPROVED_KEY "Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run"
!define RUN_VALUE "WebMuxTray"
!define NOTIFY_ICON_KEY "Control Panel\NotifyIconSettings"
!define MUICACHE_KEY "Software\Classes\Local Settings\Software\Microsoft\Windows\Shell\MuiCache"
!define PCA_STORE_KEY "Software\Microsoft\Windows NT\CurrentVersion\AppCompatFlags\Compatibility Assistant\Store"
!define COMPAT_LAYERS_KEY "Software\Microsoft\Windows NT\CurrentVersion\AppCompatFlags\Layers"
; FOLDERID_LocalAppData GUID used by Windows 11 NotifyIconSettings ExecutablePath.
!define LOCALAPPDATA_GUID "{F1B32785-6FBA-4FCF-9D55-7B8E7F157091}"
!define LOCAL_DIR "$LOCALAPPDATA\WebMux"
; Same name as Installer.Install in internal/tray/install.go.
!define CACHE_DIR "${LOCAL_DIR}\downloads"
!define CACHE_FILE "webmux-${VERSION}-linux-${ARCH}"
!define UPDATES_DIR "${LOCAL_DIR}\updates"
!define KEEPALIVE_FILE "${LOCAL_DIR}\keepalive.json"
!define ROAMING_DIR "$APPDATA\WebMux"
!define SERVER_FW_RULE "WebMux server"

; The version resource takes four numbers: the part of VERSION before "-".
!searchparse "-${VERSION}-" "-" VERSION_NUMBER "-"

!if "${ARCH}" == "amd64"
  !define OTHER_ARCH "arm64"
!else if "${ARCH}" == "arm64"
  !define OTHER_ARCH "amd64"
!else
  !error "ARCH must be amd64 or arm64"
!endif
; Same file names as the Makefile's release artifacts.
!if "${VERSION_NUMBER}" == "${VERSION}"
  !define OTHER_SETUP "webmux-setup-windows-${OTHER_ARCH}.exe"
!else
  !define OTHER_SETUP "webmux-${VERSION}-setup-windows-${OTHER_ARCH}.exe"
!endif

Name "WebMux"
OutFile "${OUTFILE}"
InstallDir "$LOCALAPPDATA\Programs\WebMux"
InstallDirRegKey HKCU "${UNINST_KEY}" "InstallLocation"
BrandingText "WebMux ${VERSION}"

VIProductVersion "${VERSION_NUMBER}.0"
VIFileVersion "${VERSION_NUMBER}.0"
VIAddVersionKey /LANG=2052 "ProductName" "WebMux"
VIAddVersionKey /LANG=2052 "ProductVersion" "${VERSION}"
VIAddVersionKey /LANG=2052 "FileVersion" "${VERSION}"
VIAddVersionKey /LANG=2052 "FileDescription" "WebMux 安装程序（${ARCH}）"
VIAddVersionKey /LANG=2052 "LegalCopyright" "WebMux contributors"

; ---- Core install & privilege state ----
Var ProgramDataDir
Var IsAdmin
Var InstallMode         ; standalone-user | standalone-global | cluster-node | cluster-controller
Var ElevatedLaunch      ; 1 when re-launched via runas with /ELEVATED=1
Var ModeSpecified       ; 1 when /MODE= was passed on command line
Var PrevUserLoc
Var PrevMachineLoc
Var PrevMachineMode
Var PrevMachineConfig
Var PrevMachineService
Var PrevMachineFw
Var PrevConfigLoaded    ; mode whose existing config was already loaded via win-setup
Var FinishText

; ---- Mode selection page controls ----
Var ModeRadioUser
Var ModeRadioGlobal
Var ModeRadioNode
Var ModeRadioCtrl

; ---- standalone-user state & controls ----
; ${BST_CHECKED} writes the login item. Silent installs keep the default;
; a silent update leaves the item as it is.
Var Autostart
Var AutostartBox
; ${BST_CHECKED} keeps a firewall rule for the installed tray: the first
; interactive install defaults to it, a later one to the recorded choice.
; Silent installs never touch the rule.
Var Firewall
Var FirewallBox
; The tray path whose rule an earlier install added (FirewallRule), or "".
Var FirewallOld
; 1 once a running installed tray has been closed.
Var TrayClosed
; 1 while webmux-tray.exe.old holds the installed tray, until the install
; succeeds.
Var TrayBackup
; 1 while webmux.exe.old holds the installed Windows native server, until the
; install succeeds.
Var ServerBackup

; ---- standalone-global state & controls ----
Var GlobalListen
Var GlobalConfigPath
Var GlobalServiceName
Var GlobalFirewall
Var TxtGlobalListen
Var TxtGlobalConfig
Var BtnGlobalConfig
Var TxtGlobalService
Var ChkGlobalFirewall

; ---- cluster shared skip state ----
Var SkipClusterConfig

; ---- cluster-node state & controls ----
Var NodeRunMode             ; single-user | multi-user
Var NodeID
Var NodeServiceName
Var NodeConfigPath
Var NodeControllerOrigin
Var NodeBasePath
Var NodeDialAddress
Var NodeAuthMode            ; mtls | bearer | both
Var NodeTLSCert
Var NodeTLSKey
Var NodeCAFile
Var NodeCredFile
Var NodeFailoverOrigin
Var NodeFailoverBasePath
Var NodeFailoverAuth        ; none | mtls | bearer
Var NodeFailoverAuthPath    ; bearer credential_file or mtls tls_cert
Var NodeFailoverTLSKey      ; mtls tls_key
Var NodeStrategy            ; failover | all

Var ChkNodeSkip
Var RadioNodeSingle
Var RadioNodeMulti
Var TxtNodeID
Var TxtNodeService
Var TxtNodeConfig
Var BtnNodeConfig
Var TxtNodeOrigin
Var TxtNodeBasePath
Var TxtNodeDial

Var RadioNodeAuthMTLS
Var RadioNodeAuthBearer
Var RadioNodeAuthBoth
Var TxtNodeTLSCert
Var BtnNodeTLSCert
Var TxtNodeTLSKey
Var BtnNodeTLSKey
Var TxtNodeCAFile
Var BtnNodeCAFile
Var TxtNodeCredFile
Var BtnNodeCredFile
Var TxtNodeFailOrigin
Var TxtNodeFailBase
Var CmbNodeFailAuth
Var CmbNodeStrategy
Var TxtNodeFailPath
Var BtnNodeFailPath
Var TxtNodeFailKey
Var BtnNodeFailKey

; ---- cluster-controller state & controls ----
Var CtrlListen
Var CtrlListenTLS           ; ${BST_CHECKED} | ${BST_UNCHECKED}
Var CtrlTunnelListen
Var CtrlTunnelCert
Var CtrlTunnelKey
Var CtrlConfigPath
Var CtrlServiceName
Var CtrlOIDCIssuer
Var CtrlOIDCClientID
Var CtrlOIDCSecretFile
Var CtrlSiteOrigin
Var CtrlSiteBasePath
Var CtrlResourceClaim
Var CtrlStaticSubject
Var CtrlInitNodeSlug
Var CtrlInitNodePlatform    ; windows | linux
Var CtrlInitNodeMode        ; single-user | multi-user
Var CtrlInitNodeAuth        ; mtls | bearer
Var CtrlInitNodeAuthValue
Var CtrlInitNodeResource

Var ChkCtrlSkip
Var TxtCtrlListen
Var ChkCtrlListenTLS
Var TxtCtrlTunnelListen
Var TxtCtrlTunnelCert
Var BtnCtrlTunnelCert
Var TxtCtrlTunnelKey
Var BtnCtrlTunnelKey
Var TxtCtrlConfig
Var BtnCtrlConfig
Var TxtCtrlService

Var TxtCtrlIssuer
Var TxtCtrlClientID
Var TxtCtrlSecretFile
Var BtnCtrlSecretFile
Var TxtCtrlSiteOrigin
Var TxtCtrlSiteBase
Var TxtCtrlResClaim
Var TxtCtrlStaticSub
Var TxtCtrlNodeSlug
Var CmbCtrlNodePlat
Var CmbCtrlNodeMode
Var CmbCtrlNodeAuth
Var TxtCtrlNodeRes
Var TxtCtrlNodeAuthVal
Var BtnCtrlNodeAuthVal

; ---- Uninstaller state & controls ----
; ${BST_CHECKED} removes personal or machine config/data dirs during uninstall.
; Defaults to unchecked; `/PURGE` enables it silently.
Var Purge
Var PurgeBox
Var UnfinishText
Var UnInstallScope          ; user | machine
Var UnInstallMode           ; standalone-user | standalone-global | cluster-node | cluster-controller
Var UnServiceName
Var UnConfigPath

!define MUI_ICON "${ICON}"
!define MUI_UNICON "${ICON}"
!define MUI_ABORTWARNING

Page custom modePage modePageLeave
!insertmacro MUI_PAGE_DIRECTORY
Page custom optionsPage optionsLeave
Page custom globalServicePage globalServiceLeave
Page custom clusterNodeBasicPage clusterNodeBasicLeave
Page custom clusterNodeAuthPage clusterNodeAuthLeave
Page custom clusterCtrlBasicPage clusterCtrlBasicLeave
Page custom clusterCtrlAuthPage clusterCtrlAuthLeave
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_TEXT "$FinishText"
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
UninstPage custom un.optionsPage un.optionsLeave
!insertmacro MUI_UNPAGE_INSTFILES
!define MUI_FINISHPAGE_TEXT "$UnfinishText"
!insertmacro MUI_UNPAGE_FINISH
!insertmacro MUI_LANGUAGE "SimpChinese"

; CloseTray asks the tray started from $INSTDIR (and any tray of this user)
; to quit as with "仅退出托盘". `quit` kills an unresponsive tray only when
; it runs from $INSTDIR; a tray elsewhere is the user's to close. EXTRA_ARGS
; lets uninstall also pass `--stop-keepalive`. It returns with $0 = 0 when a
; running tray was closed and 3 when none ran (a tray that predates exit
; code 3 also reports none as 0).
!macro CloseTray UN EXE EXTRA_ARGS
  Function ${UN}closeTray
    retry:
      ClearErrors
      ExecWait '"${EXE}" quit --kill-path "$INSTDIR\webmux-tray.exe"${EXTRA_ARGS}' $0
      ${If} ${Errors}
        StrCpy $0 3 ; no tray executable to ask: nothing of ours can run
      ${ElseIf} "${EXTRA_ARGS}" != ""
      ${AndIf} $0 == 2
        ; Fallback when $INSTDIR\webmux-tray.exe was replaced by an older build.
        ClearErrors
        ExecWait '"${EXE}" quit --kill-path "$INSTDIR\webmux-tray.exe"' $0
        ${If} ${Errors}
          StrCpy $0 3
        ${EndIf}
      ${EndIf}
      ${If} $0 == 0
      ${OrIf} $0 == 3
        Return
      ${EndIf}
      IfSilent fail
      MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "另一个 WebMux 托盘仍在运行，无法自动关闭（可能是旧版本或其他位置的托盘）。$\r$\n$\r$\n请在通知区域右键 WebMux 图标，选择“退出 → 仅退出托盘”，然后点击“重试”。" IDRETRY retry
    fail:
      SetErrorLevel 3
      Quit
  FunctionEnd
!macroend
!insertmacro CloseTray "" "$PLUGINSDIR\webmux-tray.exe" ""
!insertmacro CloseTray "un." "$INSTDIR\webmux-tray.exe" " --stop-keepalive"

; Read optional INI string without overwriting the destination when empty.
!macro ReadINIIfPresent INI SECTION KEY DEST
  ClearErrors
  ReadINIStr $R0 "${INI}" "${SECTION}" "${KEY}"
  ${IfNot} ${Errors}
  ${AndIf} $R0 != ""
    StrCpy ${DEST} $R0
  ${EndIf}
!macroend

; Create an empty UTF-16LE BOM INI file so WriteINIStr preserves non-ASCII
; Windows file paths without ANSI fallback loss.
Function initUnicodeINI
  Exch $R0
  Push $R1
  Delete "$R0"
  FileOpen $R1 "$R0" w
  ${If} $R1 != ""
    FileWriteByte $R1 "255"
    FileWriteByte $R1 "254"
    FileClose $R1
  ${EndIf}
  Pop $R1
  Pop $R0
FunctionEnd

; Load existing configuration values via `webmux.exe win-setup read-config`
; during an interactive upgrade so wizard fields default to current settings.
Function loadPrevConfig
!ifdef WINSERVER
  ${If} $PrevConfigLoaded == $InstallMode
    Return
  ${EndIf}
  StrCpy $0 ""
  StrCpy $1 ""
  ${If} $InstallMode == "standalone-global"
    StrCpy $0 "standalone"
    StrCpy $1 "$GlobalConfigPath"
  ${ElseIf} $InstallMode == "cluster-node"
    StrCpy $0 "node"
    StrCpy $1 "$NodeConfigPath"
  ${ElseIf} $InstallMode == "cluster-controller"
    StrCpy $0 "controller"
    StrCpy $1 "$CtrlConfigPath"
  ${Else}
    Return
  ${EndIf}
  StrCpy $PrevConfigLoaded "$InstallMode"
  ${If} $1 == ""
  ${OrIfNot} ${FileExists} "$1"
    Return
  ${EndIf}

  InitPluginsDir
  ${IfNot} ${FileExists} "$PLUGINSDIR\webmux.exe"
    File "/oname=$PLUGINSDIR\webmux.exe" "${WINSERVER}"
  ${EndIf}
  Delete "$PLUGINSDIR\prev.ini"
  ClearErrors
  nsExec::ExecToStack '"$PLUGINSDIR\webmux.exe" win-setup read-config --mode $0 --config "$1" --ini "$PLUGINSDIR\prev.ini"'
  Pop $2
  Pop $3
  ${If} $2 != 0
  ${OrIfNot} ${FileExists} "$PLUGINSDIR\prev.ini"
    Return
  ${EndIf}

  ${If} $InstallMode == "standalone-global"
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "Listen" $GlobalListen
  ${ElseIf} $InstallMode == "cluster-node"
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "NodeMode" $NodeRunMode
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "NodeID" $NodeID
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "ControllerOrigin" $NodeControllerOrigin
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "BasePath" $NodeBasePath
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "DialAddress" $NodeDialAddress
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "AuthType" $NodeAuthMode
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "TLSCert" $NodeTLSCert
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "TLSKey" $NodeTLSKey
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "CAFile" $NodeCAFile
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "CredentialFile" $NodeCredFile
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "FailoverOrigin" $NodeFailoverOrigin
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "FailoverBasePath" $NodeFailoverBasePath
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "FailoverAuthType" $NodeFailoverAuth
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "FailoverTLSCert" $NodeFailoverAuthPath
    ${If} $NodeFailoverAuth == "bearer"
      !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "FailoverCredentialFile" $NodeFailoverAuthPath
    ${EndIf}
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "FailoverTLSKey" $NodeFailoverTLSKey
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "ControllerStrategy" $NodeStrategy
  ${ElseIf} $InstallMode == "cluster-controller"
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "Listen" $CtrlListen
    ClearErrors
    ReadINIStr $R0 "$PLUGINSDIR\prev.ini" "WebMux" "ListenTLS"
    ${IfNot} ${Errors}
      ${If} $R0 == "1"
      ${OrIf} $R0 == "true"
        StrCpy $CtrlListenTLS ${BST_CHECKED}
      ${ElseIf} $R0 == "0"
      ${OrIf} $R0 == "false"
        StrCpy $CtrlListenTLS ${BST_UNCHECKED}
      ${EndIf}
    ${EndIf}
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "TunnelListen" $CtrlTunnelListen
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "CertFile" $CtrlTunnelCert
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "KeyFile" $CtrlTunnelKey
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "Issuer" $CtrlOIDCIssuer
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "ClientID" $CtrlOIDCClientID
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "SecretFile" $CtrlOIDCSecretFile
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "SiteOrigin" $CtrlSiteOrigin
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "SiteBasePath" $CtrlSiteBasePath
    ClearErrors
    ReadINIStr $R0 "$PLUGINSDIR\prev.ini" "WebMux" "AuthPolicy"
    ${IfNot} ${Errors}
      ${If} $R0 == "static_rule"
        StrCpy $CtrlResourceClaim ""
      ${ElseIf} $R0 == "resource_claim"
        StrCpy $CtrlStaticSubject ""
      ${EndIf}
    ${EndIf}
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "ResourceClaim" $CtrlResourceClaim
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "RuleSubject" $CtrlStaticSubject
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "InitNodeSlug" $CtrlInitNodeSlug
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "InitNodePlatform" $CtrlInitNodePlatform
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "InitNodeMode" $CtrlInitNodeMode
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "InitNodeAuthType" $CtrlInitNodeAuth
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "InitNodeCertSHA256" $CtrlInitNodeAuthValue
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "InitNodeCA" $CtrlInitNodeAuthValue
    ${If} $CtrlInitNodeAuth == "bearer"
      !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "InitNodeCredSHA256" $CtrlInitNodeAuthValue
    ${EndIf}
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "InitNodeResource" $CtrlInitNodeResource
  ${EndIf}
  Delete "$PLUGINSDIR\prev.ini"
!endif
FunctionEnd

Function .onInit
  !if "${ARCH}" == "amd64"
    ${IfNot} ${IsNativeAMD64}
  !else
    ${IfNot} ${IsNativeARM64}
  !endif
    IfSilent +2
    MessageBox MB_OK|MB_ICONSTOP "此安装包适用于 ${ARCH} 版 Windows，当前设备请改用 ${OTHER_SETUP}。"
    SetErrorLevel 2
    Quit
  ${EndIf}

  ; Resolve %ProgramData% once while keeping per-user context as default.
  SetShellVarContext all
  StrCpy $ProgramDataDir "$APPDATA"
  SetShellVarContext current

  UserInfo::GetAccountType
  Pop $IsAdmin

  ; Defaults across all four deployment modes.
  StrCpy $InstallMode "standalone-user"
  StrCpy $ElevatedLaunch "0"
  StrCpy $ModeSpecified "0"
  StrCpy $PrevConfigLoaded ""
  StrCpy $Autostart ${BST_CHECKED}
  StrCpy $Firewall ${BST_CHECKED}
  StrCpy $GlobalFirewall ${BST_CHECKED}
  StrCpy $SkipClusterConfig ${BST_UNCHECKED}
  StrCpy $TrayClosed 0
  StrCpy $TrayBackup 0
  StrCpy $ServerBackup 0
  StrCpy $FinishText ""

  StrCpy $GlobalListen "127.0.0.1:7681"
  StrCpy $GlobalConfigPath "$ProgramDataDir\WebMux\config.toml"
  StrCpy $GlobalServiceName "WebMux"

  StrCpy $NodeRunMode "single-user"
  StrCpy $NodeID ""
  StrCpy $NodeServiceName "WebMuxNode"
  StrCpy $NodeConfigPath "$ProgramDataDir\WebMux\node.json"
  StrCpy $NodeControllerOrigin ""
  StrCpy $NodeBasePath "/webmux"
  StrCpy $NodeDialAddress ""
  StrCpy $NodeAuthMode "mtls"
  StrCpy $NodeTLSCert ""
  StrCpy $NodeTLSKey ""
  StrCpy $NodeCAFile ""
  StrCpy $NodeCredFile ""
  StrCpy $NodeFailoverOrigin ""
  StrCpy $NodeFailoverBasePath "/webmux"
  StrCpy $NodeFailoverAuth "none"
  StrCpy $NodeFailoverAuthPath ""
  StrCpy $NodeFailoverTLSKey ""
  StrCpy $NodeStrategy "failover"

  StrCpy $CtrlListen "127.0.0.1:18277"
  StrCpy $CtrlListenTLS ${BST_UNCHECKED}
  StrCpy $CtrlTunnelListen "0.0.0.0:18463"
  StrCpy $CtrlTunnelCert ""
  StrCpy $CtrlTunnelKey ""
  StrCpy $CtrlConfigPath "$ProgramDataDir\WebMux\cluster.json"
  StrCpy $CtrlServiceName "WebMuxController"
  StrCpy $CtrlOIDCIssuer ""
  StrCpy $CtrlOIDCClientID ""
  StrCpy $CtrlOIDCSecretFile ""
  StrCpy $CtrlSiteOrigin ""
  StrCpy $CtrlSiteBasePath "/webmux"
  StrCpy $CtrlResourceClaim "resource_ids"
  StrCpy $CtrlStaticSubject ""
  StrCpy $CtrlInitNodeSlug ""
  StrCpy $CtrlInitNodePlatform "windows"
  StrCpy $CtrlInitNodeMode "single-user"
  StrCpy $CtrlInitNodeAuth "mtls"
  StrCpy $CtrlInitNodeAuthValue ""
  StrCpy $CtrlInitNodeResource ""

  ; Inspect prior installations in both HKLM (64-bit view) and HKCU.
  SetRegView 64
  ReadRegStr $PrevMachineLoc HKLM "${UNINST_KEY}" "InstallLocation"
  ReadRegStr $PrevMachineMode HKLM "${UNINST_KEY}" "InstallMode"
  ReadRegStr $PrevMachineConfig HKLM "${UNINST_KEY}" "ConfigPath"
  ReadRegStr $PrevMachineService HKLM "${UNINST_KEY}" "ServiceName"
  ReadRegStr $PrevMachineFw HKLM "${UNINST_KEY}" "FirewallRule"
  SetRegView lastused

  ReadRegStr $PrevUserLoc HKCU "${UNINST_KEY}" "InstallLocation"
  ReadRegStr $FirewallOld HKCU "${UNINST_KEY}" "FirewallRule"

  ; Apply recorded machine config path and service name if present.
  ${If} $PrevMachineMode == "standalone-global"
    ${If} $PrevMachineConfig != ""
      StrCpy $GlobalConfigPath "$PrevMachineConfig"
    ${EndIf}
    ${If} $PrevMachineService != ""
      StrCpy $GlobalServiceName "$PrevMachineService"
    ${EndIf}
  ${ElseIf} $PrevMachineMode == "cluster-node"
    ${If} $PrevMachineConfig != ""
      StrCpy $NodeConfigPath "$PrevMachineConfig"
    ${EndIf}
    ${If} $PrevMachineService != ""
      StrCpy $NodeServiceName "$PrevMachineService"
    ${EndIf}
  ${ElseIf} $PrevMachineMode == "cluster-controller"
    ${If} $PrevMachineConfig != ""
      StrCpy $CtrlConfigPath "$PrevMachineConfig"
    ${EndIf}
    ${If} $PrevMachineService != ""
      StrCpy $CtrlServiceName "$PrevMachineService"
    ${EndIf}
  ${EndIf}

  ; Parse optional command-line parameters: /MODE=..., /ELEVATED=1,
  ; /CONFIG=..., /SERVICE=..., /SKIPCONFIG=1.
  ${GetParameters} $0
  ClearErrors
  ${GetOptions} $0 "/ELEVATED=" $1
  ${IfNot} ${Errors}
  ${AndIf} $1 == "1"
    StrCpy $ElevatedLaunch "1"
  ${EndIf}

  ClearErrors
  ${GetOptions} $0 "/MODE=" $1
  ${IfNot} ${Errors}
    ${If} $1 == "standalone-user"
    ${OrIf} $1 == "standalone-global"
    ${OrIf} $1 == "cluster-node"
    ${OrIf} $1 == "cluster-controller"
      StrCpy $InstallMode "$1"
      StrCpy $ModeSpecified "1"
    ${EndIf}
  ${EndIf}

  ClearErrors
  ${GetOptions} $0 "/SKIPCONFIG=" $1
  ${IfNot} ${Errors}
  ${AndIf} $1 == "1"
    StrCpy $SkipClusterConfig ${BST_CHECKED}
  ${EndIf}

  ; Preserve firewall defaults for upgrades and silent mode.
  ${If} ${Silent}
    StrCpy $Firewall ${BST_UNCHECKED}
    StrCpy $GlobalFirewall ${BST_UNCHECKED}
  ${Else}
    ${If} $PrevUserLoc != ""
    ${AndIf} $FirewallOld == ""
      StrCpy $Firewall ${BST_UNCHECKED}
    ${EndIf}
    ${If} $PrevMachineLoc != ""
    ${AndIf} $PrevMachineMode == "standalone-global"
    ${AndIf} $PrevMachineFw == ""
      StrCpy $GlobalFirewall ${BST_UNCHECKED}
    ${EndIf}
  ${EndIf}

  ; Mode & directory resolution.
  ${If} ${Silent}
    ${If} $ModeSpecified == "0"
      ; A silent update over an existing per-user install (the tray's
      ; self-update) stays in its directory, whatever /D says, and neither
      ; re-adds a login item the user removed nor changes one that exists.
      ${If} $PrevUserLoc != ""
        StrCpy $InstallMode "standalone-user"
        StrCpy $INSTDIR "$PrevUserLoc"
        StrCpy $Autostart ${BST_UNCHECKED}
      ${ElseIf} $PrevMachineLoc != ""
      ${AndIf} $IsAdmin == "Admin"
        ${If} $PrevMachineMode != ""
          StrCpy $InstallMode "$PrevMachineMode"
        ${Else}
          StrCpy $InstallMode "standalone-global"
        ${EndIf}
        SetShellVarContext all
        StrCpy $INSTDIR "$PrevMachineLoc"
        ; Silent upgrade of an existing machine/cluster install preserves
        ; its existing configuration file without rewriting defaults.
        StrCpy $SkipClusterConfig ${BST_CHECKED}
      ${EndIf}
    ${ElseIf} $InstallMode != "standalone-user"
      SetShellVarContext all
      ${If} $PrevMachineLoc != ""
        StrCpy $INSTDIR "$PrevMachineLoc"
      ${Else}
        StrCpy $INSTDIR "$PROGRAMFILES64\WebMux"
      ${EndIf}
    ${EndIf}
  ${Else}
    ${If} $ModeSpecified == "0"
      ; Pre-select existing mode on interactive upgrade.
      ${If} $PrevMachineLoc != ""
      ${AndIf} $PrevUserLoc == ""
        ${If} $PrevMachineMode != ""
          StrCpy $InstallMode "$PrevMachineMode"
        ${Else}
          StrCpy $InstallMode "standalone-global"
        ${EndIf}
      ${ElseIf} $PrevMachineLoc != ""
      ${AndIf} $IsAdmin == "Admin"
        ${If} $PrevMachineMode != ""
          StrCpy $InstallMode "$PrevMachineMode"
        ${Else}
          StrCpy $InstallMode "standalone-global"
        ${EndIf}
      ${EndIf}
    ${EndIf}

    ${If} $InstallMode != "standalone-user"
    ${AndIf} $IsAdmin == "Admin"
      SetShellVarContext all
      ${If} $PrevMachineLoc != ""
        StrCpy $INSTDIR "$PrevMachineLoc"
      ${Else}
        StrCpy $INSTDIR "$PROGRAMFILES64\WebMux"
      ${EndIf}
    ${EndIf}
  ${EndIf}

  ; Apply explicit /CONFIG= and /SERVICE= overrides after mode is determined.
  ClearErrors
  ${GetOptions} $0 "/CONFIG=" $1
  ${IfNot} ${Errors}
  ${AndIf} $1 != ""
    ${If} $InstallMode == "standalone-global"
      StrCpy $GlobalConfigPath "$1"
    ${ElseIf} $InstallMode == "cluster-node"
      StrCpy $NodeConfigPath "$1"
    ${ElseIf} $InstallMode == "cluster-controller"
      StrCpy $CtrlConfigPath "$1"
    ${EndIf}
  ${EndIf}

  ClearErrors
  ${GetOptions} $0 "/SERVICE=" $1
  ${IfNot} ${Errors}
  ${AndIf} $1 != ""
    ${If} $InstallMode == "standalone-global"
      StrCpy $GlobalServiceName "$1"
    ${ElseIf} $InstallMode == "cluster-node"
      StrCpy $NodeServiceName "$1"
    ${ElseIf} $InstallMode == "cluster-controller"
      StrCpy $CtrlServiceName "$1"
    ${EndIf}
  ${EndIf}
FunctionEnd

; A failed write may have left webmux-tray.exe incomplete, so the tray
; comes back from its backup. Any failure after the running tray was
; closed starts it again, so the user keeps a tray; the exit code tells the
; caller the update failed.
Function .onInstFailed
  ${If} $ServerBackup == 1
    Delete "$INSTDIR\webmux.exe"
    Rename "$INSTDIR\webmux.exe.old" "$INSTDIR\webmux.exe"
  ${EndIf}
  ${If} $TrayBackup == 1
    Delete "$INSTDIR\webmux-tray.exe"
    Rename "$INSTDIR\webmux-tray.exe.old" "$INSTDIR\webmux-tray.exe"
  ${EndIf}
  ${If} $TrayClosed == 1
    ${If} ${FileExists} "$INSTDIR\webmux-tray.exe"
      SetOutPath "$PROFILE"
      Exec '"$INSTDIR\webmux-tray.exe"'
    ${EndIf}
    SetErrorLevel 4
  ${EndIf}
FunctionEnd

; ============================================================================
; Custom Page 1: Install Mode Selection (skipped in /S and after /ELEVATED=1)
; ============================================================================
Function modePage
  ${If} $ElevatedLaunch == "1"
    Abort
  ${EndIf}

  !insertmacro MUI_HEADER_TEXT "选择安装模式" "选择单机或集群部署角色。"
  nsDialogs::Create 1018
  Pop $0
  ${If} $0 == error
    Abort
  ${EndIf}

  ${NSD_CreateFirstRadioButton} 0u 2u 100% 11u "单机普通安装（仅为当前用户）"
  Pop $ModeRadioUser
  ${NSD_CreateLabel} 14u 13u -14u 16u "安装到用户目录并运行托盘与本地服务，无需管理员权限，支持托盘自动更新与 WSL 联动。"
  Pop $0

  ${NSD_CreateAdditionalRadioButton} 0u 31u 100% 11u "单机全局安装（所有用户，安装为 Windows 服务）"
  Pop $ModeRadioGlobal
  ${NSD_CreateLabel} 14u 42u -14u 16u "安装到 Program Files 并注册为系统服务，开机自启，供本机所有用户使用。"
  Pop $0

  ${NSD_CreateAdditionalRadioButton} 0u 60u 100% 11u "集群安装 — 安装为集群从节点（Node）"
  Pop $ModeRadioNode
  ${NSD_CreateLabel} 14u 71u -14u 16u "配置 node.json 并注册为 Windows 服务，以出站 WSS 隧道接入 WebMux 集群控制器。"
  Pop $0

  ${NSD_CreateAdditionalRadioButton} 0u 89u 100% 11u "集群安装 — 安装集群控制器（Coordinator）"
  Pop $ModeRadioCtrl
  ${NSD_CreateLabel} 14u 100u -14u 16u "配置 cluster.json 并注册为 Windows 服务，提供统一 OIDC 入口与多节点隧道调度。"
  Pop $0

  ${NSD_CreateHLine} 0u 118u 100% 1u ""
  Pop $0
  ${NSD_CreateLabel} 0u 122u 100% 16u "提示：后三种模式（单机全局安装与集群安装）需要管理员（UAC）确认，并将安装 Windows 系统服务。"
  Pop $0

  ${If} $InstallMode == "standalone-global"
    ${NSD_Check} $ModeRadioGlobal
  ${ElseIf} $InstallMode == "cluster-node"
    ${NSD_Check} $ModeRadioNode
  ${ElseIf} $InstallMode == "cluster-controller"
    ${NSD_Check} $ModeRadioCtrl
  ${Else}
    ${NSD_Check} $ModeRadioUser
  ${EndIf}

  nsDialogs::Show
FunctionEnd

Function modePageLeave
  ${NSD_GetState} $ModeRadioGlobal $0
  ${NSD_GetState} $ModeRadioNode $1
  ${NSD_GetState} $ModeRadioCtrl $2
  ${If} $0 == ${BST_CHECKED}
    StrCpy $InstallMode "standalone-global"
  ${ElseIf} $1 == ${BST_CHECKED}
    StrCpy $InstallMode "cluster-node"
  ${ElseIf} $2 == ${BST_CHECKED}
    StrCpy $InstallMode "cluster-controller"
  ${Else}
    StrCpy $InstallMode "standalone-user"
  ${EndIf}

  ${If} $InstallMode == "standalone-user"
    SetShellVarContext current
    ${If} $PrevUserLoc != ""
      StrCpy $INSTDIR "$PrevUserLoc"
    ${Else}
      StrCpy $INSTDIR "$LOCALAPPDATA\Programs\WebMux"
    ${EndIf}
    Return
  ${EndIf}

  ; Machine-wide and cluster modes require Administrator privileges.
  UserInfo::GetAccountType
  Pop $IsAdmin
  ${If} $IsAdmin != "Admin"
    ClearErrors
    ExecShell "runas" "$EXEPATH" '/MODE=$InstallMode /ELEVATED=1'
    ${IfNot} ${Errors}
      Quit
    ${EndIf}
    MessageBox MB_OK|MB_ICONEXCLAMATION "单机全局安装与集群安装需要管理员权限。请允许管理员确认，或改选「单机普通安装（仅为当前用户）」。"
    Abort
  ${EndIf}

  SetShellVarContext all
  ${If} $PrevMachineLoc != ""
    StrCpy $INSTDIR "$PrevMachineLoc"
  ${Else}
    StrCpy $INSTDIR "$PROGRAMFILES64\WebMux"
  ${EndIf}
FunctionEnd

; ============================================================================
; Shared File-Browse Dispatcher for Custom Configuration Pages
; ============================================================================
Function onBrowseFileClick
  Pop $0
  ${If} $0 == $BtnGlobalConfig
    ${NSD_GetText} $TxtGlobalConfig $1
    nsDialogs::SelectFileDialog save "$1" "TOML 配置文件 (*.toml)|*.toml|所有文件 (*.*)|*.*"
    Pop $2
    ${If} $2 != ""
      ${NSD_SetText} $TxtGlobalConfig "$2"
    ${EndIf}
  ${ElseIf} $0 == $BtnNodeConfig
    ${NSD_GetText} $TxtNodeConfig $1
    nsDialogs::SelectFileDialog save "$1" "JSON 配置文件 (*.json)|*.json|所有文件 (*.*)|*.*"
    Pop $2
    ${If} $2 != ""
      ${NSD_SetText} $TxtNodeConfig "$2"
    ${EndIf}
  ${ElseIf} $0 == $BtnNodeTLSCert
    ${NSD_GetText} $TxtNodeTLSCert $1
    nsDialogs::SelectFileDialog open "$1" "PEM 证书 (*.pem;*.crt;*.cer)|*.pem;*.crt;*.cer|所有文件 (*.*)|*.*"
    Pop $2
    ${If} $2 != ""
      ${NSD_SetText} $TxtNodeTLSCert "$2"
    ${EndIf}
  ${ElseIf} $0 == $BtnNodeTLSKey
    ${NSD_GetText} $TxtNodeTLSKey $1
    nsDialogs::SelectFileDialog open "$1" "PEM 私钥 (*.key;*.pem)|*.key;*.pem|所有文件 (*.*)|*.*"
    Pop $2
    ${If} $2 != ""
      ${NSD_SetText} $TxtNodeTLSKey "$2"
    ${EndIf}
  ${ElseIf} $0 == $BtnNodeCAFile
    ${NSD_GetText} $TxtNodeCAFile $1
    nsDialogs::SelectFileDialog open "$1" "CA 证书 (*.pem;*.crt)|*.pem;*.crt|所有文件 (*.*)|*.*"
    Pop $2
    ${If} $2 != ""
      ${NSD_SetText} $TxtNodeCAFile "$2"
    ${EndIf}
  ${ElseIf} $0 == $BtnNodeCredFile
    ${NSD_GetText} $TxtNodeCredFile $1
    nsDialogs::SelectFileDialog open "$1" "凭据文件 (*.*)|*.*"
    Pop $2
    ${If} $2 != ""
      ${NSD_SetText} $TxtNodeCredFile "$2"
    ${EndIf}
  ${ElseIf} $0 == $BtnNodeFailPath
    ${NSD_GetText} $TxtNodeFailPath $1
    nsDialogs::SelectFileDialog open "$1" "证书或凭据文件 (*.*)|*.*"
    Pop $2
    ${If} $2 != ""
      ${NSD_SetText} $TxtNodeFailPath "$2"
    ${EndIf}
  ${ElseIf} $0 == $BtnNodeFailKey
    ${NSD_GetText} $TxtNodeFailKey $1
    nsDialogs::SelectFileDialog open "$1" "PEM 私钥 (*.key;*.pem)|*.key;*.pem|所有文件 (*.*)|*.*"
    Pop $2
    ${If} $2 != ""
      ${NSD_SetText} $TxtNodeFailKey "$2"
    ${EndIf}
  ${ElseIf} $0 == $BtnCtrlTunnelCert
    ${NSD_GetText} $TxtCtrlTunnelCert $1
    nsDialogs::SelectFileDialog open "$1" "PEM 证书 (*.pem;*.crt;*.cer)|*.pem;*.crt;*.cer|所有文件 (*.*)|*.*"
    Pop $2
    ${If} $2 != ""
      ${NSD_SetText} $TxtCtrlTunnelCert "$2"
    ${EndIf}
  ${ElseIf} $0 == $BtnCtrlTunnelKey
    ${NSD_GetText} $TxtCtrlTunnelKey $1
    nsDialogs::SelectFileDialog open "$1" "PEM 私钥 (*.key;*.pem)|*.key;*.pem|所有文件 (*.*)|*.*"
    Pop $2
    ${If} $2 != ""
      ${NSD_SetText} $TxtCtrlTunnelKey "$2"
    ${EndIf}
  ${ElseIf} $0 == $BtnCtrlConfig
    ${NSD_GetText} $TxtCtrlConfig $1
    nsDialogs::SelectFileDialog save "$1" "JSON 配置文件 (*.json)|*.json|所有文件 (*.*)|*.*"
    Pop $2
    ${If} $2 != ""
      ${NSD_SetText} $TxtCtrlConfig "$2"
    ${EndIf}
  ${ElseIf} $0 == $BtnCtrlSecretFile
    ${NSD_GetText} $TxtCtrlSecretFile $1
    nsDialogs::SelectFileDialog open "$1" "密钥文件 (*.*)|*.*"
    Pop $2
    ${If} $2 != ""
      ${NSD_SetText} $TxtCtrlSecretFile "$2"
    ${EndIf}
  ${ElseIf} $0 == $BtnCtrlNodeAuthVal
    ${NSD_GetText} $TxtCtrlNodeAuthVal $1
    nsDialogs::SelectFileDialog open "$1" "CA 证书 (*.pem;*.crt)|*.pem;*.crt|所有文件 (*.*)|*.*"
    Pop $2
    ${If} $2 != ""
      ${NSD_SetText} $TxtCtrlNodeAuthVal "$2"
    ${EndIf}
  ${EndIf}
FunctionEnd

; ============================================================================
; Custom Page 2: standalone-user Options (original optionsPage)
; ============================================================================
Function optionsPage
  ${If} $InstallMode != "standalone-user"
    Abort
  ${EndIf}

  !insertmacro MUI_HEADER_TEXT "安装选项" "选择开机启动与防火墙设置。"
  nsDialogs::Create 1018
  Pop $0
  ${If} $0 == error
    Abort
  ${EndIf}
  ${NSD_CreateCheckbox} 0u 0u 100% 12u "开机后自动启动 WebMux（登录 Windows 时启动托盘）"
  Pop $AutostartBox
  ${NSD_SetState} $AutostartBox $Autostart
  ${NSD_CreateLabel} 12u 14u -12u 24u "托盘启动后会按托盘设置启动 Windows 原生或 WSL 中的 WebMux。以后可在托盘菜单的“登录时自动启动”中更改。"
  Pop $0
  ${NSD_CreateCheckbox} 0u 44u 100% 12u "允许其他设备通过托盘转发访问 WebMux（添加 Windows 防火墙规则）"
  Pop $FirewallBox
  ${NSD_SetState} $FirewallBox $Firewall
  ${NSD_CreateLabel} 12u 58u -12u 36u "只放行专用网络与域网络上对托盘的入站连接，不放行公用网络。安装时会弹出一次管理员确认；取消勾选后仍可在托盘开启“允许局域网访问”时再放行。"
  Pop $0
  nsDialogs::Show
FunctionEnd

Function optionsLeave
  ${NSD_GetState} $AutostartBox $Autostart
  ${NSD_GetState} $FirewallBox $Firewall
FunctionEnd

; ============================================================================
; Custom Page 3: standalone-global Service Configuration
; ============================================================================
Function globalServicePage
  ${If} $InstallMode != "standalone-global"
    Abort
  ${EndIf}
  Call loadPrevConfig

  !insertmacro MUI_HEADER_TEXT "单机全局服务配置" "设置 Windows 系统服务的监听地址、配置文件与防火墙。"
  nsDialogs::Create 1018
  Pop $0
  ${If} $0 == error
    Abort
  ${EndIf}

  ${NSD_CreateLabel} 0u 6u 62u 10u "监听地址："
  Pop $0
  ${NSD_CreateText} 64u 4u 234u 12u "$GlobalListen"
  Pop $TxtGlobalListen

  ${NSD_CreateLabel} 0u 24u 62u 10u "配置文件路径："
  Pop $0
  ${NSD_CreateText} 64u 22u 212u 12u "$GlobalConfigPath"
  Pop $TxtGlobalConfig
  ${NSD_CreateButton} 278u 22u 20u 12u "..."
  Pop $BtnGlobalConfig
  ${NSD_OnClick} $BtnGlobalConfig onBrowseFileClick

  ${NSD_CreateLabel} 0u 42u 62u 10u "服务名称："
  Pop $0
  ${NSD_CreateText} 64u 40u 120u 12u "$GlobalServiceName"
  Pop $TxtGlobalService

  ${NSD_CreateCheckbox} 0u 62u 100% 12u "允许局域网设备访问 WebMux（添加 Windows 防火墙规则）"
  Pop $ChkGlobalFirewall
  ${NSD_SetState} $ChkGlobalFirewall $GlobalFirewall
  ${NSD_CreateLabel} 12u 76u -12u 28u "仅放行专用网络与域网络上对 webmux.exe 的 TCP 入站连接。服务默认以 LOCAL SYSTEM 运行并设为开机自动启动。"
  Pop $0

  ${NSD_CreateLabel} 0u 110u 100% 24u "若目标配置文件已存在，安装程序会保留原有自定义字段，仅更新此处修改的监听地址。"
  Pop $0

  nsDialogs::Show
FunctionEnd

Function globalServiceLeave
  ${NSD_GetText} $TxtGlobalListen $GlobalListen
  ${NSD_GetText} $TxtGlobalConfig $GlobalConfigPath
  ${NSD_GetText} $TxtGlobalService $GlobalServiceName
  ${NSD_GetState} $ChkGlobalFirewall $GlobalFirewall

  ${If} $GlobalListen == ""
    MessageBox MB_OK|MB_ICONEXCLAMATION "请填写监听地址（例如 127.0.0.1:7681）。"
    Abort
  ${EndIf}
  ${If} $GlobalConfigPath == ""
    MessageBox MB_OK|MB_ICONEXCLAMATION "请填写配置文件路径。"
    Abort
  ${EndIf}
  ${If} $GlobalServiceName == ""
    MessageBox MB_OK|MB_ICONEXCLAMATION "请填写 Windows 服务名称。"
    Abort
  ${EndIf}
FunctionEnd

; ============================================================================
; Custom Page 4: cluster-node Basic Configuration (Page 1 of 2)
; ============================================================================
Function applyNodeSkipState
  ${NSD_GetState} $ChkNodeSkip $0
  ${If} $0 == ${BST_CHECKED}
    StrCpy $1 0
  ${Else}
    StrCpy $1 1
  ${EndIf}
  EnableWindow $RadioNodeSingle $1
  EnableWindow $RadioNodeMulti $1
  EnableWindow $TxtNodeID $1
  EnableWindow $TxtNodeService $1
  EnableWindow $TxtNodeConfig $1
  EnableWindow $BtnNodeConfig $1
  EnableWindow $TxtNodeOrigin $1
  EnableWindow $TxtNodeBasePath $1
  EnableWindow $TxtNodeDial $1
FunctionEnd

Function onNodeSkipClick
  Pop $0
  Call applyNodeSkipState
FunctionEnd

Function clusterNodeBasicPage
  ${If} $InstallMode != "cluster-node"
    Abort
  ${EndIf}
  Call loadPrevConfig

  !insertmacro MUI_HEADER_TEXT "集群节点配置（1/2：基本设置）" "选择运行模式、节点标识与主控制器入口。"
  nsDialogs::Create 1018
  Pop $0
  ${If} $0 == error
    Abort
  ${EndIf}

  ${NSD_CreateCheckbox} 0u 0u 100% 11u "跳过配置（仅安装程序与服务骨架，稍后手动编辑配置文件）"
  Pop $ChkNodeSkip
  ${NSD_SetState} $ChkNodeSkip $SkipClusterConfig
  ${NSD_OnClick} $ChkNodeSkip onNodeSkipClick

  ${NSD_CreateLabel} 0u 16u 48u 10u "运行模式："
  Pop $0
  ${NSD_CreateFirstRadioButton} 50u 14u 118u 11u "单用户（LOCAL SYSTEM）"
  Pop $RadioNodeSingle
  ${NSD_CreateAdditionalRadioButton} 170u 14u 128u 11u "多用户（OIDC+Windows凭据）"
  Pop $RadioNodeMulti
  ${If} $NodeRunMode == "multi-user"
    ${NSD_Check} $RadioNodeMulti
  ${Else}
    ${NSD_Check} $RadioNodeSingle
  ${EndIf}

  ${NSD_CreateLabel} 0u 31u 48u 10u "节点 ID："
  Pop $0
  ${NSD_CreateText} 50u 29u 98u 12u "$NodeID"
  Pop $TxtNodeID
  ${NSD_CreateLabel} 154u 31u 42u 10u "服务名称："
  Pop $0
  ${NSD_CreateText} 198u 29u 100u 12u "$NodeServiceName"
  Pop $TxtNodeService

  ${NSD_CreateLabel} 0u 47u 48u 10u "配置文件："
  Pop $0
  ${NSD_CreateText} 50u 45u 226u 12u "$NodeConfigPath"
  Pop $TxtNodeConfig
  ${NSD_CreateButton} 278u 45u 20u 12u "..."
  Pop $BtnNodeConfig
  ${NSD_OnClick} $BtnNodeConfig onBrowseFileClick

  ${NSD_CreateLabel} 0u 64u 48u 10u "主控地址："
  Pop $0
  ${NSD_CreateText} 50u 62u 248u 12u "$NodeControllerOrigin"
  Pop $TxtNodeOrigin

  ${NSD_CreateLabel} 0u 81u 48u 10u "基础路径："
  Pop $0
  ${NSD_CreateText} 50u 79u 88u 12u "$NodeBasePath"
  Pop $TxtNodeBasePath
  ${NSD_CreateLabel} 144u 81u 52u 10u "直连地址(选)："
  Pop $0
  ${NSD_CreateText} 198u 79u 100u 12u "$NodeDialAddress"
  Pop $TxtNodeDial

  ${NSD_CreateLabel} 0u 97u 100% 38u "说明：主控地址示例 https://tunnel.example.org:18463，基础路径如 /webmux 或 /lab/webmux；直连地址（host:port）用于绕过 DNS/CDN 直连，可留空。$\r$\n单用户模式免本地密码；多用户模式按 Windows 账号隔离运行终端。"
  Pop $0

  Call applyNodeSkipState
  nsDialogs::Show
FunctionEnd

Function clusterNodeBasicLeave
  ${NSD_GetState} $ChkNodeSkip $SkipClusterConfig
  ${NSD_GetState} $RadioNodeMulti $0
  ${If} $0 == ${BST_CHECKED}
    StrCpy $NodeRunMode "multi-user"
  ${Else}
    StrCpy $NodeRunMode "single-user"
  ${EndIf}
  ${NSD_GetText} $TxtNodeID $NodeID
  ${NSD_GetText} $TxtNodeService $NodeServiceName
  ${NSD_GetText} $TxtNodeConfig $NodeConfigPath
  ${NSD_GetText} $TxtNodeOrigin $NodeControllerOrigin
  ${NSD_GetText} $TxtNodeBasePath $NodeBasePath
  ${NSD_GetText} $TxtNodeDial $NodeDialAddress

  ${If} $SkipClusterConfig == ${BST_CHECKED}
    Return
  ${EndIf}
  ${If} $NodeID == ""
    MessageBox MB_OK|MB_ICONEXCLAMATION "请填写节点 ID（需与主控端登记的节点标识一致）。"
    Abort
  ${EndIf}
  ${If} $NodeServiceName == ""
    MessageBox MB_OK|MB_ICONEXCLAMATION "请填写 Windows 服务名称。"
    Abort
  ${EndIf}
  ${If} $NodeConfigPath == ""
    MessageBox MB_OK|MB_ICONEXCLAMATION "请填写 node.json 配置文件路径。"
    Abort
  ${EndIf}
  ${If} $NodeControllerOrigin == ""
    MessageBox MB_OK|MB_ICONEXCLAMATION "请填写主控地址（例如 https://tunnel.example.org:18463）。"
    Abort
  ${EndIf}
FunctionEnd

; ============================================================================
; Custom Page 5: cluster-node Authentication & Failover (Page 2 of 2)
; ============================================================================
Function applyNodeAuthState
  ${NSD_GetState} $RadioNodeAuthBearer $0
  ${NSD_GetState} $RadioNodeAuthBoth $1
  ${If} $0 == ${BST_CHECKED}
    ; bearer only
    EnableWindow $TxtNodeTLSCert 0
    EnableWindow $BtnNodeTLSCert 0
    EnableWindow $TxtNodeTLSKey 0
    EnableWindow $BtnNodeTLSKey 0
    EnableWindow $TxtNodeCredFile 1
    EnableWindow $BtnNodeCredFile 1
  ${ElseIf} $1 == ${BST_CHECKED}
    ; both
    EnableWindow $TxtNodeTLSCert 1
    EnableWindow $BtnNodeTLSCert 1
    EnableWindow $TxtNodeTLSKey 1
    EnableWindow $BtnNodeTLSKey 1
    EnableWindow $TxtNodeCredFile 1
    EnableWindow $BtnNodeCredFile 1
  ${Else}
    ; mtls only
    EnableWindow $TxtNodeTLSCert 1
    EnableWindow $BtnNodeTLSCert 1
    EnableWindow $TxtNodeTLSKey 1
    EnableWindow $BtnNodeTLSKey 1
    EnableWindow $TxtNodeCredFile 0
    EnableWindow $BtnNodeCredFile 0
  ${EndIf}
FunctionEnd

Function onNodeAuthClick
  Pop $0
  Call applyNodeAuthState
FunctionEnd

Function applyNodeFailAuthState
  ${NSD_CB_GetSelectionIndex} $CmbNodeFailAuth $0
  ${If} $0 == 1
    ; mtls
    EnableWindow $TxtNodeFailPath 1
    EnableWindow $BtnNodeFailPath 1
    EnableWindow $TxtNodeFailKey 1
    EnableWindow $BtnNodeFailKey 1
  ${ElseIf} $0 == 2
    ; bearer
    EnableWindow $TxtNodeFailPath 1
    EnableWindow $BtnNodeFailPath 1
    EnableWindow $TxtNodeFailKey 0
    EnableWindow $BtnNodeFailKey 0
  ${Else}
    ; none
    EnableWindow $TxtNodeFailPath 0
    EnableWindow $BtnNodeFailPath 0
    EnableWindow $TxtNodeFailKey 0
    EnableWindow $BtnNodeFailKey 0
  ${EndIf}
FunctionEnd

Function onNodeFailAuthChange
  Pop $0
  Call applyNodeFailAuthState
FunctionEnd

Function clusterNodeAuthPage
  ${If} $InstallMode != "cluster-node"
  ${OrIf} $SkipClusterConfig == ${BST_CHECKED}
    Abort
  ${EndIf}

  !insertmacro MUI_HEADER_TEXT "集群节点配置（2/2：认证与容灾）" "配置主控端认证凭据及可选的备用控制器。"
  nsDialogs::Create 1018
  Pop $0
  ${If} $0 == error
    Abort
  ${EndIf}

  ${NSD_CreateLabel} 0u 2u 46u 10u "主控认证："
  Pop $0
  ${NSD_CreateFirstRadioButton} 48u 0u 92u 11u "mTLS 证书（推荐）"
  Pop $RadioNodeAuthMTLS
  ${NSD_CreateAdditionalRadioButton} 142u 0u 76u 11u "Bearer 凭据"
  Pop $RadioNodeAuthBearer
  ${NSD_CreateAdditionalRadioButton} 220u 0u 78u 11u "两者同时启用"
  Pop $RadioNodeAuthBoth
  ${NSD_OnClick} $RadioNodeAuthMTLS onNodeAuthClick
  ${NSD_OnClick} $RadioNodeAuthBearer onNodeAuthClick
  ${NSD_OnClick} $RadioNodeAuthBoth onNodeAuthClick
  ${If} $NodeAuthMode == "bearer"
    ${NSD_Check} $RadioNodeAuthBearer
  ${ElseIf} $NodeAuthMode == "both"
    ${NSD_Check} $RadioNodeAuthBoth
  ${Else}
    ${NSD_Check} $RadioNodeAuthMTLS
  ${EndIf}

  ${NSD_CreateLabel} 0u 16u 46u 10u "客户端证书："
  Pop $0
  ${NSD_CreateText} 48u 14u 82u 12u "$NodeTLSCert"
  Pop $TxtNodeTLSCert
  ${NSD_CreateButton} 132u 14u 16u 12u ".."
  Pop $BtnNodeTLSCert
  ${NSD_OnClick} $BtnNodeTLSCert onBrowseFileClick

  ${NSD_CreateLabel} 152u 16u 42u 10u "客户端私钥："
  Pop $0
  ${NSD_CreateText} 196u 14u 84u 12u "$NodeTLSKey"
  Pop $TxtNodeTLSKey
  ${NSD_CreateButton} 282u 14u 16u 12u ".."
  Pop $BtnNodeTLSKey
  ${NSD_OnClick} $BtnNodeTLSKey onBrowseFileClick

  ${NSD_CreateLabel} 0u 31u 46u 10u "CA 证书(选)："
  Pop $0
  ${NSD_CreateText} 48u 29u 82u 12u "$NodeCAFile"
  Pop $TxtNodeCAFile
  ${NSD_CreateButton} 132u 29u 16u 12u ".."
  Pop $BtnNodeCAFile
  ${NSD_OnClick} $BtnNodeCAFile onBrowseFileClick

  ${NSD_CreateLabel} 152u 31u 42u 10u "凭据文件："
  Pop $0
  ${NSD_CreateText} 196u 29u 84u 12u "$NodeCredFile"
  Pop $TxtNodeCredFile
  ${NSD_CreateButton} 282u 29u 16u 12u ".."
  Pop $BtnNodeCredFile
  ${NSD_OnClick} $BtnNodeCredFile onBrowseFileClick

  ${NSD_CreateHLine} 0u 45u 100% 1u ""
  Pop $0
  ${NSD_CreateLabel} 0u 49u 100% 10u "备用控制器（可选，备控地址留空则仅连接主控制器）："
  Pop $0

  ${NSD_CreateLabel} 0u 64u 46u 10u "备控地址："
  Pop $0
  ${NSD_CreateText} 48u 62u 144u 12u "$NodeFailoverOrigin"
  Pop $TxtNodeFailOrigin
  ${NSD_CreateLabel} 196u 64u 36u 10u "基础路径："
  Pop $0
  ${NSD_CreateText} 234u 62u 64u 12u "$NodeFailoverBasePath"
  Pop $TxtNodeFailBase

  ${NSD_CreateLabel} 0u 80u 46u 10u "备控认证："
  Pop $0
  ${NSD_CreateDropList} 48u 78u 74u 60u ""
  Pop $CmbNodeFailAuth
  ${NSD_CB_AddString} $CmbNodeFailAuth "无 (none)"
  ${NSD_CB_AddString} $CmbNodeFailAuth "mTLS 证书"
  ${NSD_CB_AddString} $CmbNodeFailAuth "Bearer 凭据"
  ${If} $NodeFailoverAuth == "mtls"
    ${NSD_CB_SetSelectionIndex} $CmbNodeFailAuth 1
  ${ElseIf} $NodeFailoverAuth == "bearer"
    ${NSD_CB_SetSelectionIndex} $CmbNodeFailAuth 2
  ${Else}
    ${NSD_CB_SetSelectionIndex} $CmbNodeFailAuth 0
  ${EndIf}
  ${NSD_OnChange} $CmbNodeFailAuth onNodeFailAuthChange

  ${NSD_CreateLabel} 128u 80u 42u 10u "调度策略："
  Pop $0
  ${NSD_CreateDropList} 172u 78u 126u 60u ""
  Pop $CmbNodeStrategy
  ${NSD_CB_AddString} $CmbNodeStrategy "failover（主备自动回切）"
  ${NSD_CB_AddString} $CmbNodeStrategy "all（多活同时连接）"
  ${If} $NodeStrategy == "all"
    ${NSD_CB_SetSelectionIndex} $CmbNodeStrategy 1
  ${Else}
    ${NSD_CB_SetSelectionIndex} $CmbNodeStrategy 0
  ${EndIf}

  ${NSD_CreateLabel} 0u 96u 46u 10u "备控凭据/证："
  Pop $0
  ${NSD_CreateText} 48u 94u 232u 12u "$NodeFailoverAuthPath"
  Pop $TxtNodeFailPath
  ${NSD_CreateButton} 282u 94u 16u 12u ".."
  Pop $BtnNodeFailPath
  ${NSD_OnClick} $BtnNodeFailPath onBrowseFileClick

  ${NSD_CreateLabel} 0u 112u 46u 10u "备控私钥："
  Pop $0
  ${NSD_CreateText} 48u 110u 232u 12u "$NodeFailoverTLSKey"
  Pop $TxtNodeFailKey
  ${NSD_CreateButton} 282u 110u 16u 12u ".."
  Pop $BtnNodeFailKey
  ${NSD_OnClick} $BtnNodeFailKey onBrowseFileClick

  ${NSD_CreateLabel} 0u 125u 100% 12u "提示：备控选 Bearer 时填写凭据文件路径；选 mTLS 时填写证书与私钥路径。"
  Pop $0

  Call applyNodeAuthState
  Call applyNodeFailAuthState
  nsDialogs::Show
FunctionEnd

Function clusterNodeAuthLeave
  ${NSD_GetState} $RadioNodeAuthBearer $0
  ${NSD_GetState} $RadioNodeAuthBoth $1
  ${If} $0 == ${BST_CHECKED}
    StrCpy $NodeAuthMode "bearer"
  ${ElseIf} $1 == ${BST_CHECKED}
    StrCpy $NodeAuthMode "both"
  ${Else}
    StrCpy $NodeAuthMode "mtls"
  ${EndIf}

  ${NSD_GetText} $TxtNodeTLSCert $NodeTLSCert
  ${NSD_GetText} $TxtNodeTLSKey $NodeTLSKey
  ${NSD_GetText} $TxtNodeCAFile $NodeCAFile
  ${NSD_GetText} $TxtNodeCredFile $NodeCredFile
  ${NSD_GetText} $TxtNodeFailOrigin $NodeFailoverOrigin
  ${NSD_GetText} $TxtNodeFailBase $NodeFailoverBasePath
  ${NSD_GetText} $TxtNodeFailPath $NodeFailoverAuthPath
  ${NSD_GetText} $TxtNodeFailKey $NodeFailoverTLSKey

  ${NSD_CB_GetSelectionIndex} $CmbNodeFailAuth $0
  ${If} $0 == 1
    StrCpy $NodeFailoverAuth "mtls"
  ${ElseIf} $0 == 2
    StrCpy $NodeFailoverAuth "bearer"
  ${Else}
    StrCpy $NodeFailoverAuth "none"
  ${EndIf}

  ${NSD_CB_GetSelectionIndex} $CmbNodeStrategy $0
  ${If} $0 == 1
    StrCpy $NodeStrategy "all"
  ${Else}
    StrCpy $NodeStrategy "failover"
  ${EndIf}

  ${If} $NodeAuthMode == "mtls"
  ${OrIf} $NodeAuthMode == "both"
    ${If} $NodeTLSCert == ""
    ${OrIf} $NodeTLSKey == ""
      MessageBox MB_OK|MB_ICONEXCLAMATION "启用 mTLS 认证时必须同时填写客户端证书与私钥路径。"
      Abort
    ${EndIf}
  ${EndIf}
  ${If} $NodeAuthMode == "bearer"
  ${OrIf} $NodeAuthMode == "both"
    ${If} $NodeCredFile == ""
      MessageBox MB_OK|MB_ICONEXCLAMATION "启用 Bearer 认证时必须填写共享凭据文件路径。"
      Abort
    ${EndIf}
  ${EndIf}
  ${If} $NodeFailoverOrigin != ""
    ${If} $NodeFailoverAuth == "mtls"
      ${If} $NodeFailoverAuthPath == ""
      ${OrIf} $NodeFailoverTLSKey == ""
        MessageBox MB_OK|MB_ICONEXCLAMATION "备用控制器选择 mTLS 认证时必须填写证书与私钥路径。"
        Abort
      ${EndIf}
    ${ElseIf} $NodeFailoverAuth == "bearer"
      ${If} $NodeFailoverAuthPath == ""
        MessageBox MB_OK|MB_ICONEXCLAMATION "备用控制器选择 Bearer 认证时必须填写凭据文件路径。"
        Abort
      ${EndIf}
    ${EndIf}
  ${EndIf}
FunctionEnd

; ============================================================================
; Custom Page 6: cluster-controller Basic Configuration (Page 1 of 2)
; ============================================================================
Function applyCtrlSkipState
  ${NSD_GetState} $ChkCtrlSkip $0
  ${If} $0 == ${BST_CHECKED}
    StrCpy $1 0
  ${Else}
    StrCpy $1 1
  ${EndIf}
  EnableWindow $TxtCtrlListen $1
  EnableWindow $ChkCtrlListenTLS $1
  EnableWindow $TxtCtrlTunnelListen $1
  EnableWindow $TxtCtrlTunnelCert $1
  EnableWindow $BtnCtrlTunnelCert $1
  EnableWindow $TxtCtrlTunnelKey $1
  EnableWindow $BtnCtrlTunnelKey $1
  EnableWindow $TxtCtrlConfig $1
  EnableWindow $BtnCtrlConfig $1
  EnableWindow $TxtCtrlService $1
FunctionEnd

Function onCtrlSkipClick
  Pop $0
  Call applyCtrlSkipState
FunctionEnd

Function clusterCtrlBasicPage
  ${If} $InstallMode != "cluster-controller"
    Abort
  ${EndIf}
  Call loadPrevConfig

  !insertmacro MUI_HEADER_TEXT "集群控制器配置（1/2：监听与证书）" "配置控制器监听地址、隧道 TLS 证书与服务名称。"
  nsDialogs::Create 1018
  Pop $0
  ${If} $0 == error
    Abort
  ${EndIf}

  ${NSD_CreateCheckbox} 0u 0u 100% 11u "跳过配置（仅安装程序，稍后手动编辑配置文件）"
  Pop $ChkCtrlSkip
  ${NSD_SetState} $ChkCtrlSkip $SkipClusterConfig
  ${NSD_OnClick} $ChkCtrlSkip onCtrlSkipClick

  ${NSD_CreateLabel} 0u 17u 56u 10u "管理监听地址："
  Pop $0
  ${NSD_CreateText} 58u 15u 122u 12u "$CtrlListen"
  Pop $TxtCtrlListen
  ${NSD_CreateCheckbox} 186u 15u 112u 12u "直出 HTTPS (ListenTLS)"
  Pop $ChkCtrlListenTLS
  ${NSD_SetState} $ChkCtrlListenTLS $CtrlListenTLS

  ${NSD_CreateLabel} 0u 33u 56u 10u "隧道 TLS 监听："
  Pop $0
  ${NSD_CreateText} 58u 31u 240u 12u "$CtrlTunnelListen"
  Pop $TxtCtrlTunnelListen

  ${NSD_CreateLabel} 0u 49u 56u 10u "TLS 证书文件："
  Pop $0
  ${NSD_CreateText} 58u 47u 220u 12u "$CtrlTunnelCert"
  Pop $TxtCtrlTunnelCert
  ${NSD_CreateButton} 280u 47u 18u 12u "..."
  Pop $BtnCtrlTunnelCert
  ${NSD_OnClick} $BtnCtrlTunnelCert onBrowseFileClick

  ${NSD_CreateLabel} 0u 65u 56u 10u "TLS 私钥文件："
  Pop $0
  ${NSD_CreateText} 58u 63u 220u 12u "$CtrlTunnelKey"
  Pop $TxtCtrlTunnelKey
  ${NSD_CreateButton} 280u 63u 18u 12u "..."
  Pop $BtnCtrlTunnelKey
  ${NSD_OnClick} $BtnCtrlTunnelKey onBrowseFileClick

  ${NSD_CreateLabel} 0u 81u 56u 10u "配置文件路径："
  Pop $0
  ${NSD_CreateText} 58u 79u 220u 12u "$CtrlConfigPath"
  Pop $TxtCtrlConfig
  ${NSD_CreateButton} 280u 79u 18u 12u "..."
  Pop $BtnCtrlConfig
  ${NSD_OnClick} $BtnCtrlConfig onBrowseFileClick

  ${NSD_CreateLabel} 0u 97u 56u 10u "服务名称："
  Pop $0
  ${NSD_CreateText} 58u 95u 122u 12u "$CtrlServiceName"
  Pop $TxtCtrlService

  ${NSD_CreateLabel} 0u 112u 100% 24u "提示：管理端口默认 127.0.0.1:18277（供反代转发），勾选直出 HTTPS 时直接提供 TLS；隧道端口默认 0.0.0.0:18463 接受从节点出站 WSS 连接。"
  Pop $0

  Call applyCtrlSkipState
  nsDialogs::Show
FunctionEnd

Function clusterCtrlBasicLeave
  ${NSD_GetState} $ChkCtrlSkip $SkipClusterConfig
  ${NSD_GetText} $TxtCtrlListen $CtrlListen
  ${NSD_GetState} $ChkCtrlListenTLS $CtrlListenTLS
  ${NSD_GetText} $TxtCtrlTunnelListen $CtrlTunnelListen
  ${NSD_GetText} $TxtCtrlTunnelCert $CtrlTunnelCert
  ${NSD_GetText} $TxtCtrlTunnelKey $CtrlTunnelKey
  ${NSD_GetText} $TxtCtrlConfig $CtrlConfigPath
  ${NSD_GetText} $TxtCtrlService $CtrlServiceName

  ${If} $SkipClusterConfig == ${BST_CHECKED}
    Return
  ${EndIf}
  ${If} $CtrlListen == ""
    MessageBox MB_OK|MB_ICONEXCLAMATION "请填写管理监听地址（例如 127.0.0.1:18277）。"
    Abort
  ${EndIf}
  ${If} $CtrlTunnelListen == ""
  ${AndIf} $CtrlListenTLS != ${BST_CHECKED}
    MessageBox MB_OK|MB_ICONEXCLAMATION "未启用直出 HTTPS 时必须填写隧道 TLS 监听地址（例如 0.0.0.0:18463）。"
    Abort
  ${EndIf}
  ${If} $CtrlTunnelCert == ""
  ${OrIf} $CtrlTunnelKey == ""
    MessageBox MB_OK|MB_ICONEXCLAMATION "请填写 TLS 证书与私钥文件路径。"
    Abort
  ${EndIf}
  ${If} $CtrlConfigPath == ""
    MessageBox MB_OK|MB_ICONEXCLAMATION "请填写 cluster.json 配置文件路径。"
    Abort
  ${EndIf}
  ${If} $CtrlServiceName == ""
    MessageBox MB_OK|MB_ICONEXCLAMATION "请填写 Windows 服务名称。"
    Abort
  ${EndIf}
FunctionEnd

; ============================================================================
; Custom Page 7: cluster-controller OIDC & Initial Node (Page 2 of 2)
; ============================================================================
Function clusterCtrlAuthPage
  ${If} $InstallMode != "cluster-controller"
  ${OrIf} $SkipClusterConfig == ${BST_CHECKED}
    Abort
  ${EndIf}

  !insertmacro MUI_HEADER_TEXT "集群控制器配置（2/2：OIDC 与初始节点）" "配置 OIDC 认证授权及可选的首个集群节点。"
  nsDialogs::Create 1018
  Pop $0
  ${If} $0 == error
    Abort
  ${EndIf}

  ${NSD_CreateLabel} 0u 2u 48u 10u "OIDC Issuer:"
  Pop $0
  ${NSD_CreateText} 50u 0u 134u 12u "$CtrlOIDCIssuer"
  Pop $TxtCtrlIssuer
  ${NSD_CreateLabel} 188u 2u 34u 10u "Client ID:"
  Pop $0
  ${NSD_CreateText} 224u 0u 74u 12u "$CtrlOIDCClientID"
  Pop $TxtCtrlClientID

  ${NSD_CreateLabel} 0u 17u 48u 10u "Secret 文件："
  Pop $0
  ${NSD_CreateText} 50u 15u 230u 12u "$CtrlOIDCSecretFile"
  Pop $TxtCtrlSecretFile
  ${NSD_CreateButton} 282u 15u 16u 12u ".."
  Pop $BtnCtrlSecretFile
  ${NSD_OnClick} $BtnCtrlSecretFile onBrowseFileClick

  ${NSD_CreateLabel} 0u 32u 48u 10u "站点 Origin："
  Pop $0
  ${NSD_CreateText} 50u 30u 150u 12u "$CtrlSiteOrigin"
  Pop $TxtCtrlSiteOrigin
  ${NSD_CreateLabel} 204u 32u 34u 10u "基础路径："
  Pop $0
  ${NSD_CreateText} 240u 30u 58u 12u "$CtrlSiteBasePath"
  Pop $TxtCtrlSiteBase

  ${NSD_CreateLabel} 0u 47u 48u 10u "资源 Claim："
  Pop $0
  ${NSD_CreateText} 50u 45u 92u 12u "$CtrlResourceClaim"
  Pop $TxtCtrlResClaim
  ${NSD_CreateLabel} 146u 47u 50u 10u "静态 Subject："
  Pop $0
  ${NSD_CreateText} 198u 45u 100u 12u "$CtrlStaticSubject"
  Pop $TxtCtrlStaticSub

  ${NSD_CreateHLine} 0u 61u 100% 1u ""
  Pop $0
  ${NSD_CreateLabel} 0u 65u 100% 10u "初始节点登记（可选，节点 Slug 留空则跳过）："
  Pop $0

  ${NSD_CreateLabel} 0u 80u 44u 10u "节点 Slug："
  Pop $0
  ${NSD_CreateText} 46u 78u 72u 12u "$CtrlInitNodeSlug"
  Pop $TxtCtrlNodeSlug

  ${NSD_CreateLabel} 122u 80u 22u 10u "平台："
  Pop $0
  ${NSD_CreateDropList} 146u 78u 54u 60u ""
  Pop $CmbCtrlNodePlat
  ${NSD_CB_AddString} $CmbCtrlNodePlat "windows"
  ${NSD_CB_AddString} $CmbCtrlNodePlat "linux"
  ${If} $CtrlInitNodePlatform == "linux"
    ${NSD_CB_SetSelectionIndex} $CmbCtrlNodePlat 1
  ${Else}
    ${NSD_CB_SetSelectionIndex} $CmbCtrlNodePlat 0
  ${EndIf}

  ${NSD_CreateLabel} 204u 80u 22u 10u "模式："
  Pop $0
  ${NSD_CreateDropList} 228u 78u 70u 60u ""
  Pop $CmbCtrlNodeMode
  ${NSD_CB_AddString} $CmbCtrlNodeMode "single-user"
  ${NSD_CB_AddString} $CmbCtrlNodeMode "multi-user"
  ${If} $CtrlInitNodeMode == "multi-user"
    ${NSD_CB_SetSelectionIndex} $CmbCtrlNodeMode 1
  ${Else}
    ${NSD_CB_SetSelectionIndex} $CmbCtrlNodeMode 0
  ${EndIf}

  ${NSD_CreateLabel} 0u 96u 44u 10u "节点认证："
  Pop $0
  ${NSD_CreateDropList} 46u 94u 62u 60u ""
  Pop $CmbCtrlNodeAuth
  ${NSD_CB_AddString} $CmbCtrlNodeAuth "mtls"
  ${NSD_CB_AddString} $CmbCtrlNodeAuth "bearer"
  ${If} $CtrlInitNodeAuth == "bearer"
    ${NSD_CB_SetSelectionIndex} $CmbCtrlNodeAuth 1
  ${Else}
    ${NSD_CB_SetSelectionIndex} $CmbCtrlNodeAuth 0
  ${EndIf}

  ${NSD_CreateLabel} 112u 96u 48u 10u "资源 ID(选)："
  Pop $0
  ${NSD_CreateText} 162u 94u 136u 12u "$CtrlInitNodeResource"
  Pop $TxtCtrlNodeRes

  ${NSD_CreateLabel} 0u 112u 44u 10u "凭据/证书："
  Pop $0
  ${NSD_CreateText} 46u 110u 234u 12u "$CtrlInitNodeAuthValue"
  Pop $TxtCtrlNodeAuthVal
  ${NSD_CreateButton} 282u 110u 16u 12u ".."
  Pop $BtnCtrlNodeAuthVal
  ${NSD_OnClick} $BtnCtrlNodeAuthVal onBrowseFileClick

  ${NSD_CreateLabel} 0u 125u 100% 12u "提示：mTLS 可填 64 位证书 SHA-256 或 CA PEM 文件路径；Bearer 填 64 位凭据 SHA-256。"
  Pop $0

  nsDialogs::Show
FunctionEnd

Function clusterCtrlAuthLeave
  ${NSD_GetText} $TxtCtrlIssuer $CtrlOIDCIssuer
  ${NSD_GetText} $TxtCtrlClientID $CtrlOIDCClientID
  ${NSD_GetText} $TxtCtrlSecretFile $CtrlOIDCSecretFile
  ${NSD_GetText} $TxtCtrlSiteOrigin $CtrlSiteOrigin
  ${NSD_GetText} $TxtCtrlSiteBase $CtrlSiteBasePath
  ${NSD_GetText} $TxtCtrlResClaim $CtrlResourceClaim
  ${NSD_GetText} $TxtCtrlStaticSub $CtrlStaticSubject
  ${NSD_GetText} $TxtCtrlNodeSlug $CtrlInitNodeSlug
  ${NSD_GetText} $TxtCtrlNodeRes $CtrlInitNodeResource
  ${NSD_GetText} $TxtCtrlNodeAuthVal $CtrlInitNodeAuthValue

  ${NSD_CB_GetSelectionIndex} $CmbCtrlNodePlat $0
  ${If} $0 == 1
    StrCpy $CtrlInitNodePlatform "linux"
  ${Else}
    StrCpy $CtrlInitNodePlatform "windows"
  ${EndIf}

  ${NSD_CB_GetSelectionIndex} $CmbCtrlNodeMode $0
  ${If} $0 == 1
    StrCpy $CtrlInitNodeMode "multi-user"
  ${Else}
    StrCpy $CtrlInitNodeMode "single-user"
  ${EndIf}

  ${NSD_CB_GetSelectionIndex} $CmbCtrlNodeAuth $0
  ${If} $0 == 1
    StrCpy $CtrlInitNodeAuth "bearer"
  ${Else}
    StrCpy $CtrlInitNodeAuth "mtls"
  ${EndIf}

  ${If} $CtrlOIDCIssuer == ""
  ${OrIf} $CtrlOIDCClientID == ""
  ${OrIf} $CtrlOIDCSecretFile == ""
    MessageBox MB_OK|MB_ICONEXCLAMATION "请完整填写 OIDC Issuer、Client ID 与 Secret 文件路径。"
    Abort
  ${EndIf}
  ${If} $CtrlSiteOrigin == ""
    MessageBox MB_OK|MB_ICONEXCLAMATION "请填写站点 Origin（例如 https://webmux.example.org）。"
    Abort
  ${EndIf}
  ${If} $CtrlResourceClaim == ""
  ${AndIf} $CtrlStaticSubject == ""
    MessageBox MB_OK|MB_ICONEXCLAMATION "请至少填写资源 Claim 或静态 Subject 之一用于用户授权。"
    Abort
  ${EndIf}
  ${If} $CtrlInitNodeSlug == ""
  ${AndIfNot} ${FileExists} "$CtrlConfigPath"
    MessageBox MB_OK|MB_ICONEXCLAMATION "首次生成 cluster.json 需至少登记一个初始节点（或在上一页勾选“跳过配置”稍后手动编辑）。"
    Abort
  ${EndIf}
  ${If} $CtrlInitNodeSlug != ""
  ${AndIf} $CtrlInitNodeAuthValue == ""
    MessageBox MB_OK|MB_ICONEXCLAMATION "登记初始节点时请填写凭据/证书（mTLS 证书 SHA-256、CA PEM 路径或 Bearer 凭据 SHA-256）。"
    Abort
  ${EndIf}
FunctionEnd

; ============================================================================
; Uninstaller Init & Custom Options Page
; ============================================================================
Function un.onInit
  StrCpy $Purge ${BST_UNCHECKED}
  StrCpy $UnInstallScope "user"
  StrCpy $UnInstallMode "standalone-user"
  StrCpy $UnServiceName ""
  StrCpy $UnConfigPath ""

  SetShellVarContext all
  StrCpy $ProgramDataDir "$APPDATA"
  SetShellVarContext current

  ${un.GetParameters} $0
  ClearErrors
  ${un.GetOptions} $0 "/PURGE" $1
  ${IfNot} ${Errors}
    StrCpy $Purge ${BST_CHECKED}
  ${EndIf}

  ; Determine whether this uninstaller belongs to a machine-wide (HKLM) install.
  SetRegView 64
  ReadRegStr $1 HKLM "${UNINST_KEY}" "InstallLocation"
  ReadRegStr $2 HKLM "${UNINST_KEY}" "InstallScope"
  ReadRegStr $3 HKLM "${UNINST_KEY}" "InstallMode"
  ReadRegStr $4 HKLM "${UNINST_KEY}" "ServiceName"
  ReadRegStr $5 HKLM "${UNINST_KEY}" "ConfigPath"
  SetRegView lastused

  ReadRegStr $6 HKCU "${UNINST_KEY}" "InstallLocation"

  ${If} $1 != ""
    ${If} $1 == $INSTDIR
      StrCpy $UnInstallScope "machine"
    ${ElseIf} $6 == ""
    ${AndIf} $2 == "machine"
      StrCpy $UnInstallScope "machine"
    ${EndIf}
  ${EndIf}

  ${If} $UnInstallScope == "machine"
    ${If} $3 != ""
      StrCpy $UnInstallMode "$3"
    ${Else}
      StrCpy $UnInstallMode "standalone-global"
    ${EndIf}
    StrCpy $UnServiceName "$4"
    StrCpy $UnConfigPath "$5"

    UserInfo::GetAccountType
    Pop $7
    ${If} $7 != "Admin"
      StrCpy $8 ""
      ${If} ${Silent}
        StrCpy $8 "$8/S "
      ${EndIf}
      ${If} $Purge == ${BST_CHECKED}
        StrCpy $8 "$8/PURGE "
      ${EndIf}
      ClearErrors
      ${If} ${FileExists} "$INSTDIR\uninstall.exe"
        ExecShell "runas" "$INSTDIR\uninstall.exe" '$8'
      ${Else}
        ExecShell "runas" "$EXEPATH" '$8 _?=$INSTDIR'
      ${EndIf}
      ${IfNot} ${Errors}
        Quit
      ${EndIf}
      IfSilent +2
      MessageBox MB_OK|MB_ICONSTOP "卸载系统级 WebMux 服务需要管理员权限。"
      SetErrorLevel 2
      Quit
    ${EndIf}
    SetShellVarContext all
  ${EndIf}
FunctionEnd

; "卸载选项": whether to remove personal or machine settings and logs.
Function un.optionsPage
  ${If} $UnInstallScope == "machine"
    !insertmacro MUI_HEADER_TEXT "卸载选项" "选择是否一并清除系统配置与数据目录。"
  ${Else}
    !insertmacro MUI_HEADER_TEXT "卸载选项" "选择是否一并清除个人配置与本地日志。"
  ${EndIf}

  nsDialogs::Create 1018
  Pop $0
  ${If} $0 == error
    Abort
  ${EndIf}

  ${If} $UnInstallScope == "machine"
    ${NSD_CreateCheckbox} 0u 0u 100% 12u "同时删除系统配置与数据目录（$ProgramDataDir\WebMux）"
    Pop $PurgeBox
    ${NSD_SetState} $PurgeBox $Purge
    ${NSD_CreateLabel} 12u 14u -12u 48u "不勾选时保留服务配置文件（$UnConfigPath）及证书、凭据与状态目录，便于以后重新安装时沿用配置。$\r$\n$\r$\n勾选后会递归删除 $ProgramDataDir\WebMux 下的所有文件。"
    Pop $0
  ${Else}
    ${NSD_CreateCheckbox} 0u 0u 100% 12u "同时删除个人配置与本地日志（%APPDATA%\WebMux、%LOCALAPPDATA%\WebMux）"
    Pop $PurgeBox
    ${NSD_SetState} $PurgeBox $Purge
    ${NSD_CreateLabel} 12u 14u -12u 48u "不勾选时保留托盘设置（tray.json）与本地日志（tray.log、webmux-native.log），便于以后重新安装时沿用配置。$\r$\n$\r$\n无论是否勾选，卸载都不会停止或删除 WSL 发行版内的 webmux 及其配置。"
    Pop $0
  ${EndIf}
  nsDialogs::Show
FunctionEnd

Function un.optionsLeave
  ${NSD_GetState} $PurgeBox $Purge
FunctionEnd

; Removes Windows Shell, tray-icon history and compatibility cache entries
; referencing this installation's executables without touching other copies.
Function un.cleanShellTraces
  DeleteRegValue HKCU "${MUICACHE_KEY}" "$INSTDIR\webmux-tray.exe.FriendlyAppName"
  DeleteRegValue HKCU "${MUICACHE_KEY}" "$INSTDIR\webmux-tray.exe.ApplicationCompany"
  DeleteRegValue HKCU "${MUICACHE_KEY}" "$INSTDIR\webmux.exe.FriendlyAppName"
  DeleteRegValue HKCU "${MUICACHE_KEY}" "$INSTDIR\webmux.exe.ApplicationCompany"
  DeleteRegValue HKCU "${MUICACHE_KEY}" "$INSTDIR\uninstall.exe.FriendlyAppName"
  DeleteRegValue HKCU "${MUICACHE_KEY}" "$INSTDIR\uninstall.exe.ApplicationCompany"
  DeleteRegValue HKCU "${PCA_STORE_KEY}" "$INSTDIR\webmux-tray.exe"
  DeleteRegValue HKCU "${PCA_STORE_KEY}" "$INSTDIR\webmux.exe"
  DeleteRegValue HKCU "${PCA_STORE_KEY}" "$INSTDIR\uninstall.exe"
  DeleteRegValue HKCU "${COMPAT_LAYERS_KEY}" "$INSTDIR\webmux-tray.exe"
  DeleteRegValue HKCU "${COMPAT_LAYERS_KEY}" "$INSTDIR\webmux.exe"
  DeleteRegValue HKCU "${COMPAT_LAYERS_KEY}" "$INSTDIR\uninstall.exe"

  StrCpy $3 "$INSTDIR\webmux-tray.exe"
  StrLen $4 "$LOCALAPPDATA\"
  StrCpy $5 "$INSTDIR\webmux-tray.exe" $4
  ${If} $5 == "$LOCALAPPDATA\"
    StrCpy $3 "$INSTDIR\webmux-tray.exe" "" $4
    StrCpy $3 "${LOCALAPPDATA_GUID}\$3"
  ${EndIf}
  StrCpy $0 0
  ${Do}
    EnumRegKey $1 HKCU "${NOTIFY_ICON_KEY}" $0
    ${If} $1 == ""
      ${ExitDo}
    ${EndIf}
    ReadRegStr $2 HKCU "${NOTIFY_ICON_KEY}\$1" "ExecutablePath"
    ${If} $2 == "$INSTDIR\webmux-tray.exe"
    ${OrIf} $2 == $3
      DeleteRegKey HKCU "${NOTIFY_ICON_KEY}\$1"
    ${Else}
      IntOp $0 $0 + 1
    ${EndIf}
  ${Loop}
FunctionEnd

; ============================================================================
; Install Section
; ============================================================================
Section "-WebMux"
  ${If} $InstallMode == "standalone-user"
    ; ---- Mode 1: Per-user standalone tray + native server + pre-seeded WSL ----
    SetShellVarContext current
    ; Close the running tray with the new executable: an installed older
    ; tray may not know `quit` yet.
    InitPluginsDir
    File "/oname=$PLUGINSDIR\webmux-tray.exe" "${TRAY}"
    Call closeTray
    ; From here on a failure restores the backup and, when a tray was closed,
    ; restarts it (.onInstFailed): File aborts by itself (AllowSkipFiles
    ; off), other writes are checked through the error flag below.
    ${If} $0 == 0
      StrCpy $TrayClosed 1
    ${EndIf}
    ClearErrors

    SetOutPath "$INSTDIR"
    ; File overwrites in place, so the installed tray moves aside first and
    ; stays until the install succeeds. A backup an interrupted update left
    ; behind is the last complete tray when webmux-tray.exe is missing.
    ${If} ${FileExists} "$INSTDIR\webmux-tray.exe"
      Delete "$INSTDIR\webmux-tray.exe.old"
      Rename "$INSTDIR\webmux-tray.exe" "$INSTDIR\webmux-tray.exe.old"
      ${If} ${Errors}
        Abort "无法写入安装目录 $INSTDIR"
      ${EndIf}
      StrCpy $TrayBackup 1
    ${ElseIf} ${FileExists} "$INSTDIR\webmux-tray.exe.old"
      StrCpy $TrayBackup 1
    ${EndIf}
    File "/oname=webmux-tray.exe" "${TRAY}"
!ifdef WINSERVER
    ${If} ${FileExists} "$INSTDIR\webmux.exe"
      ClearErrors
      nsExec::ExecToStack '"$INSTDIR\webmux.exe" stop --timeout 5s'
      Pop $0
      Pop $1
      ClearErrors
      Delete "$INSTDIR\webmux.exe.old"
      ${If} ${FileExists} "$INSTDIR\webmux.exe.old"
        ; A prior process with a custom config may still hold webmux.exe.old open.
        Rename "$INSTDIR\webmux.exe.old" "$INSTDIR\webmux.exe.old.$HWNDPARENT"
        Delete /REBOOTOK "$INSTDIR\webmux.exe.old.$HWNDPARENT"
      ${EndIf}
      ClearErrors
      Rename "$INSTDIR\webmux.exe" "$INSTDIR\webmux.exe.old"
      ${If} ${Errors}
        Abort "无法写入安装目录 $INSTDIR"
      ${EndIf}
      StrCpy $ServerBackup 1
    ${ElseIf} ${FileExists} "$INSTDIR\webmux.exe.old"
      StrCpy $ServerBackup 1
    ${EndIf}
    File "/oname=webmux.exe" "${WINSERVER}"
!endif
    WriteUninstaller "$INSTDIR\uninstall.exe"
    ${If} ${Errors}
      Abort "无法写入安装目录 $INSTDIR"
    ${EndIf}
    ; The shortcut and removing the old server are best effort.
    CreateShortcut "$SMPROGRAMS\WebMux.lnk" "$INSTDIR\webmux-tray.exe"

    ; Replace the server an earlier version pre-seeded.
    ReadRegStr $1 HKCU "${UNINST_KEY}" "PreseededServer"
    ${If} $1 != ""
    ${AndIf} $1 != "${CACHE_DIR}\${CACHE_FILE}"
      Delete "$1"
    ${EndIf}
    ClearErrors
    CreateDirectory "${CACHE_DIR}"
    File "/oname=${CACHE_DIR}\${CACHE_FILE}" "${SERVER}"

    WriteRegStr HKCU "${UNINST_KEY}" "DisplayName" "WebMux"
    WriteRegStr HKCU "${UNINST_KEY}" "DisplayVersion" "${VERSION}"
    WriteRegStr HKCU "${UNINST_KEY}" "Publisher" "WebMux"
    WriteRegStr HKCU "${UNINST_KEY}" "DisplayIcon" "$INSTDIR\webmux-tray.exe"
    WriteRegStr HKCU "${UNINST_KEY}" "InstallLocation" "$INSTDIR"
    WriteRegStr HKCU "${UNINST_KEY}" "InstallScope" "user"
    WriteRegStr HKCU "${UNINST_KEY}" "InstallMode" "standalone-user"
    WriteRegStr HKCU "${UNINST_KEY}" "UninstallString" '"$INSTDIR\uninstall.exe"'
    WriteRegStr HKCU "${UNINST_KEY}" "QuietUninstallString" '"$INSTDIR\uninstall.exe" /S'
    WriteRegStr HKCU "${UNINST_KEY}" "PreseededServer" "${CACHE_DIR}\${CACHE_FILE}"
    WriteRegDWORD HKCU "${UNINST_KEY}" "NoModify" 1
    WriteRegDWORD HKCU "${UNINST_KEY}" "NoRepair" 1
    ${If} ${Errors}
      Abort "无法写入下载缓存或注册表"
    ${EndIf}
    StrCpy $TrayBackup 0
    StrCpy $ServerBackup 0
    Delete "$INSTDIR\webmux-tray.exe.old"
    Delete "$INSTDIR\webmux.exe.old"
    ${If} ${FileExists} "$INSTDIR\webmux.exe.old"
      Delete /REBOOTOK "$INSTDIR\webmux.exe.old"
    ${EndIf}
    ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
    WriteRegDWORD HKCU "${UNINST_KEY}" "EstimatedSize" $0

    ${If} $Autostart == ${BST_CHECKED}
      WriteRegStr HKCU "${RUN_KEY}" "${RUN_VALUE}" '"$INSTDIR\webmux-tray.exe"'
    ${EndIf}

    ; Optional and after the install is complete: a declined or failed
    ; prompt only explains how to add the rule later. FirewallRule records
    ; the tray path, so a rule for an earlier directory is removed too.
    ${If} $Firewall == ${BST_CHECKED}
      DetailPrint "添加 Windows 防火墙规则（需要管理员确认）…"
      ClearErrors
      ExecWait '"$INSTDIR\webmux-tray.exe" firewall allow' $0
      ${If} ${Errors}
        StrCpy $0 1
      ${EndIf}
      ClearErrors
      ${If} $0 == 0
        WriteRegStr HKCU "${UNINST_KEY}" "FirewallRule" "$INSTDIR\webmux-tray.exe"
        ${If} $FirewallOld != ""
        ${AndIf} $FirewallOld != "$INSTDIR\webmux-tray.exe"
          ExecWait '"$INSTDIR\webmux-tray.exe" firewall remove "$FirewallOld"' $0
          ClearErrors
        ${EndIf}
      ${ElseIf} $0 == 3
        MessageBox MB_OK|MB_ICONINFORMATION "已跳过 Windows 防火墙规则，其他设备暂时无法通过托盘转发访问。$\r$\n$\r$\n之后可在托盘开启“允许局域网访问”时放行，或在命令行运行：$\r$\n$\"$INSTDIR\webmux-tray.exe$\" firewall allow" /SD IDOK
      ${Else}
        MessageBox MB_OK|MB_ICONEXCLAMATION "未能添加 Windows 防火墙规则（代码 $0）。托盘已安装，本机使用不受影响。$\r$\n$\r$\n之后可在托盘菜单重试，或在命令行运行：$\r$\n$\"$INSTDIR\webmux-tray.exe$\" firewall allow" /SD IDOK
      ${EndIf}
    ${ElseIfNot} ${Silent}
    ${AndIf} $FirewallOld != ""
      ; Unchecked on an interactive reinstall: withdraw the earlier rule.
      DetailPrint "删除 Windows 防火墙规则（需要管理员确认）…"
      ClearErrors
      ExecWait '"$INSTDIR\webmux-tray.exe" firewall remove "$FirewallOld"' $0
      ${If} ${Errors}
        StrCpy $0 1
      ${EndIf}
      ClearErrors
      ${If} $0 == 0
        DeleteRegValue HKCU "${UNINST_KEY}" "FirewallRule"
      ${Else}
        MessageBox MB_OK|MB_ICONINFORMATION "未删除之前添加的 Windows 防火墙规则（代码 $0）。$\r$\n$\r$\n需要时可在命令行运行：$\r$\n$\"$INSTDIR\webmux-tray.exe$\" firewall remove" /SD IDOK
      ${EndIf}
    ${EndIf}

    StrCpy $FinishText "WebMux 托盘已安装并启动。$\r$\n$\r$\n安装包支持 Windows 原生服务端（无需 WSL 即可使用），并内置 ${ARCH} 版 Linux 服务端，检测到 WSL 时可自动协同聚合或按需安装。"
  ${Else}
    ; ---- Modes 2-4: Machine-wide Windows Service (standalone-global / cluster) ----
    UserInfo::GetAccountType
    Pop $IsAdmin
    ${If} $IsAdmin != "Admin"
      IfSilent +2
      MessageBox MB_OK|MB_ICONSTOP "单机全局安装与集群安装需要管理员权限。"
      SetErrorLevel 2
      Abort "需要管理员权限"
    ${EndIf}

    SetShellVarContext all
    InitPluginsDir

    ; Determine active service name and config path.
    ${If} $InstallMode == "standalone-global"
      StrCpy $R1 "$GlobalServiceName"
      StrCpy $R2 "$GlobalConfigPath"
    ${ElseIf} $InstallMode == "cluster-node"
      StrCpy $R1 "$NodeServiceName"
      StrCpy $R2 "$NodeConfigPath"
    ${Else}
      StrCpy $R1 "$CtrlServiceName"
      StrCpy $R2 "$CtrlConfigPath"
    ${EndIf}

    ; Stop any existing Windows service cleanly before replacing webmux.exe.
    ${If} ${FileExists} "$INSTDIR\webmux.exe"
      StrCpy $R3 "$PrevMachineService"
      ${If} $R3 == ""
        StrCpy $R3 "$R1"
      ${EndIf}
      DetailPrint "正在停止现有 WebMux 服务（$R3）…"
      ClearErrors
      ${If} $PrevMachineMode == "cluster-node"
      ${OrIf} $InstallMode == "cluster-node"
        nsExec::ExecToStack '"$INSTDIR\webmux.exe" fleet-node service stop --name "$R3"'
        Pop $0
        Pop $1
      ${EndIf}
      ${If} $PrevMachineMode == "cluster-controller"
      ${OrIf} $InstallMode == "cluster-controller"
        nsExec::ExecToStack '"$INSTDIR\webmux.exe" fleet-controller service stop --name "$R3"'
        Pop $0
        Pop $1
      ${EndIf}
      ${If} $PrevMachineMode == "standalone-global"
      ${OrIf} $InstallMode == "standalone-global"
        nsExec::ExecToStack '"$INSTDIR\webmux.exe" service stop --name "$R3"'
        Pop $0
        Pop $1
        nsExec::ExecToStack '"$INSTDIR\webmux.exe" stop --timeout 5s'
        Pop $0
        Pop $1
      ${EndIf}
      ClearErrors
    ${EndIf}

    SetOutPath "$INSTDIR"
!ifdef WINSERVER
    ${If} ${FileExists} "$INSTDIR\webmux.exe"
      Delete "$INSTDIR\webmux.exe.old"
      ${If} ${FileExists} "$INSTDIR\webmux.exe.old"
        Rename "$INSTDIR\webmux.exe.old" "$INSTDIR\webmux.exe.old.$HWNDPARENT"
        Delete /REBOOTOK "$INSTDIR\webmux.exe.old.$HWNDPARENT"
      ${EndIf}
      ClearErrors
      Rename "$INSTDIR\webmux.exe" "$INSTDIR\webmux.exe.old"
      ${If} ${Errors}
        Abort "无法写入安装目录 $INSTDIR（webmux.exe 可能仍被占用）"
      ${EndIf}
      StrCpy $ServerBackup 1
    ${ElseIf} ${FileExists} "$INSTDIR\webmux.exe.old"
      StrCpy $ServerBackup 1
    ${EndIf}
    File "/oname=webmux.exe" "${WINSERVER}"
!else
    Abort "此安装包未包含 Windows 原生服务端（WINSERVER），无法执行全局或集群安装。"
!endif

    ${If} $InstallMode == "standalone-global"
      ${If} ${FileExists} "$INSTDIR\webmux-tray.exe"
        Delete "$INSTDIR\webmux-tray.exe.old"
        Rename "$INSTDIR\webmux-tray.exe" "$INSTDIR\webmux-tray.exe.old"
        ${IfNot} ${Errors}
          StrCpy $TrayBackup 1
        ${EndIf}
        ClearErrors
      ${EndIf}
      File "/oname=webmux-tray.exe" "${TRAY}"
    ${EndIf}

    WriteUninstaller "$INSTDIR\uninstall.exe"
    ${If} ${Errors}
      Abort "无法写入安装目录 $INSTDIR"
    ${EndIf}

    ; Ensure configuration parent directory exists.
    ${GetParent} "$R2" $R4
    ${If} $R4 != ""
      CreateDirectory "$R4"
    ${EndIf}

    ; Write configuration via `webmux.exe win-setup write-config` unless skipped.
    ${If} $InstallMode == "standalone-global"
      ${IfNot} ${Silent}
      ${OrIfNot} ${FileExists} "$R2"
        DetailPrint "写入单机全局配置文件 $R2…"
        Push "$PLUGINSDIR\setup.ini"
        Call initUnicodeINI
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "Listen" "$GlobalListen"
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "ServiceName" "$R1"
        ClearErrors
        nsExec::ExecToStack '"$INSTDIR\webmux.exe" win-setup write-config --mode standalone --ini "$PLUGINSDIR\setup.ini" --out "$R2"'
        Pop $0
        Pop $1
        Delete "$PLUGINSDIR\setup.ini"
        ${If} $0 != 0
          Abort "写入配置文件失败（代码 $0）：$1"
        ${EndIf}
      ${EndIf}

      DetailPrint "注册并启动 Windows 服务 $R1…"
      ClearErrors
      nsExec::ExecToStack '"$INSTDIR\webmux.exe" service install --name "$R1" --config "$R2" --start'
      Pop $0
      Pop $1
      ${If} $0 != 0
        ; Fallback when an older binary installs without --start.
        ClearErrors
        nsExec::ExecToStack '"$INSTDIR\webmux.exe" service install --name "$R1" --config "$R2"'
        Pop $0
        Pop $1
        ${If} $0 == 0
          nsExec::ExecToStack '"$INSTDIR\webmux.exe" service start --name "$R1"'
          Pop $0
          Pop $1
        ${EndIf}
      ${EndIf}
      ${If} $0 != 0
        MessageBox MB_OK|MB_ICONEXCLAMATION "服务注册或启动返回代码 $0：$1$\r$\n$\r$\n安装已完成，可稍后以管理员身份运行：$\r$\n$\"$INSTDIR\webmux.exe$\" service install --name $\"$R1$\" --config $\"$R2$\" --start" /SD IDOK
      ${EndIf}

      ; Manage machine-wide firewall rule for webmux.exe (already elevated).
      ${If} $GlobalFirewall == ${BST_CHECKED}
        DetailPrint "配置 Windows 防火墙规则…"
        nsExec::ExecToStack 'netsh advfirewall firewall delete rule name="${SERVER_FW_RULE}" program="$INSTDIR\webmux.exe"'
        Pop $0
        Pop $1
        nsExec::ExecToStack 'netsh advfirewall firewall add rule name="${SERVER_FW_RULE}" dir=in action=allow program="$INSTDIR\webmux.exe" enable=yes profile=private,domain protocol=tcp'
        Pop $0
        Pop $1
        ${If} $0 == 0
          SetRegView 64
          WriteRegStr HKLM "${UNINST_KEY}" "FirewallRule" "$INSTDIR\webmux.exe"
          SetRegView lastused
          ${If} $PrevMachineFw != ""
          ${AndIf} $PrevMachineFw != "$INSTDIR\webmux.exe"
            nsExec::ExecToStack 'netsh advfirewall firewall delete rule name="${SERVER_FW_RULE}" program="$PrevMachineFw"'
            Pop $0
            Pop $1
          ${EndIf}
        ${EndIf}
      ${ElseIfNot} ${Silent}
      ${AndIf} $PrevMachineFw != ""
        DetailPrint "删除原有 Windows 防火墙规则…"
        nsExec::ExecToStack 'netsh advfirewall firewall delete rule name="${SERVER_FW_RULE}" program="$PrevMachineFw"'
        Pop $0
        Pop $1
        SetRegView 64
        DeleteRegValue HKLM "${UNINST_KEY}" "FirewallRule"
        SetRegView lastused
      ${EndIf}

      StrCpy $FinishText "WebMux 单机全局服务（$R1）已安装并启动。$\r$\n$\r$\n配置文件：$R2$\r$\n监听地址：$GlobalListen"
    ${ElseIf} $InstallMode == "cluster-node"
      ${If} $SkipClusterConfig != ${BST_CHECKED}
        DetailPrint "写入集群节点配置文件 $R2…"
        Push "$PLUGINSDIR\setup.ini"
        Call initUnicodeINI
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "NodeMode" "$NodeRunMode"
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "NodeID" "$NodeID"
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "ControllerOrigin" "$NodeControllerOrigin"
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "BasePath" "$NodeBasePath"
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "DialAddress" "$NodeDialAddress"
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "AuthType" "$NodeAuthMode"
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "TLSCert" "$NodeTLSCert"
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "TLSKey" "$NodeTLSKey"
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "CAFile" "$NodeCAFile"
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "CredentialFile" "$NodeCredFile"
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "FailoverOrigin" "$NodeFailoverOrigin"
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "FailoverBasePath" "$NodeFailoverBasePath"
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "FailoverAuthType" "$NodeFailoverAuth"
        ${If} $NodeFailoverAuth == "mtls"
          WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "FailoverTLSCert" "$NodeFailoverAuthPath"
          WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "FailoverTLSKey" "$NodeFailoverTLSKey"
        ${ElseIf} $NodeFailoverAuth == "bearer"
          WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "FailoverCredentialFile" "$NodeFailoverAuthPath"
        ${EndIf}
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "ControllerStrategy" "$NodeStrategy"
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "ServiceName" "$R1"
        ClearErrors
        nsExec::ExecToStack '"$INSTDIR\webmux.exe" win-setup write-config --mode node --ini "$PLUGINSDIR\setup.ini" --out "$R2"'
        Pop $0
        Pop $1
        Delete "$PLUGINSDIR\setup.ini"
        ${If} $0 != 0
          Abort "写入节点配置失败（代码 $0）：$1"
        ${EndIf}
      ${EndIf}

      ${If} $SkipClusterConfig != ${BST_CHECKED}
      ${OrIf} ${FileExists} "$R2"
        DetailPrint "注册并启动集群节点服务 $R1…"
        ClearErrors
        nsExec::ExecToStack '"$INSTDIR\webmux.exe" fleet-node service install --name "$R1" --config "$R2" --start'
        Pop $0
        Pop $1
        ${If} $0 != 0
          MessageBox MB_OK|MB_ICONEXCLAMATION "集群节点服务注册或启动返回代码 $0：$1$\r$\n$\r$\n请检查配置文件 $R2 与证书权限后，以管理员身份运行：$\r$\n$\"$INSTDIR\webmux.exe$\" fleet-node service install --name $\"$R1$\" --config $\"$R2$\" --start" /SD IDOK
        ${EndIf}
        StrCpy $FinishText "WebMux 集群节点服务（$R1）已安装并启动。$\r$\n$\r$\n配置文件：$R2$\r$\n可在服务管理器或命令行使用 webmux.exe fleet-node service status --name $R1 查看状态。"
      ${Else}
        StrCpy $FinishText "WebMux 集群节点程序已安装至 $INSTDIR。$\r$\n$\r$\n已跳过初始配置。请手动创建 $R2 后，以管理员身份运行：$\r$\n$\"$INSTDIR\webmux.exe$\" fleet-node service install --name $\"$R1$\" --config $\"$R2$\" --start"
      ${EndIf}
    ${Else}
      ; cluster-controller
      ${If} $SkipClusterConfig != ${BST_CHECKED}
        DetailPrint "写入集群控制器配置文件 $R2…"
        Push "$PLUGINSDIR\setup.ini"
        Call initUnicodeINI
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "Listen" "$CtrlListen"
        ${If} $CtrlListenTLS == ${BST_CHECKED}
          WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "ListenTLS" "1"
        ${Else}
          WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "ListenTLS" "0"
        ${EndIf}
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "TunnelListen" "$CtrlTunnelListen"
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "CertFile" "$CtrlTunnelCert"
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "KeyFile" "$CtrlTunnelKey"
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "Issuer" "$CtrlOIDCIssuer"
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "ClientID" "$CtrlOIDCClientID"
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "SecretFile" "$CtrlOIDCSecretFile"
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "SiteOrigin" "$CtrlSiteOrigin"
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "SiteBasePath" "$CtrlSiteBasePath"
        ${If} $CtrlResourceClaim != ""
        ${AndIf} $CtrlStaticSubject == ""
          WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "AuthPolicy" "resource_claim"
        ${ElseIf} $CtrlResourceClaim == ""
        ${AndIf} $CtrlStaticSubject != ""
          WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "AuthPolicy" "static_rule"
        ${EndIf}
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "ResourceClaim" "$CtrlResourceClaim"
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "RuleSubject" "$CtrlStaticSubject"
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "InitNodeSlug" "$CtrlInitNodeSlug"
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "InitNodePlatform" "$CtrlInitNodePlatform"
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "InitNodeMode" "$CtrlInitNodeMode"
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "InitNodeAuthType" "$CtrlInitNodeAuth"
        ${If} $CtrlInitNodeAuth == "bearer"
          WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "InitNodeCredSHA256" "$CtrlInitNodeAuthValue"
        ${Else}
          ; Treat an existing file path (or non-64-char value) as a ClientCA
          ; PEM path, and a 64-character value as a leaf ClientCertSHA256.
          StrLen $0 "$CtrlInitNodeAuthValue"
          ${If} $0 == 64
          ${AndIfNot} ${FileExists} "$CtrlInitNodeAuthValue"
            WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "InitNodeCertSHA256" "$CtrlInitNodeAuthValue"
          ${Else}
            WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "InitNodeCA" "$CtrlInitNodeAuthValue"
          ${EndIf}
        ${EndIf}
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "InitNodeResource" "$CtrlInitNodeResource"
        WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "ServiceName" "$R1"
        ClearErrors
        nsExec::ExecToStack '"$INSTDIR\webmux.exe" win-setup write-config --mode controller --ini "$PLUGINSDIR\setup.ini" --out "$R2"'
        Pop $0
        Pop $1
        Delete "$PLUGINSDIR\setup.ini"
        ${If} $0 != 0
          Abort "写入控制器配置失败（代码 $0）：$1"
        ${EndIf}
      ${EndIf}

      ${If} $SkipClusterConfig != ${BST_CHECKED}
      ${OrIf} ${FileExists} "$R2"
        DetailPrint "注册并启动集群控制器服务 $R1…"
        ClearErrors
        nsExec::ExecToStack '"$INSTDIR\webmux.exe" fleet-controller service install --name "$R1" --config "$R2" --start'
        Pop $0
        Pop $1
        ${If} $0 != 0
          MessageBox MB_OK|MB_ICONEXCLAMATION "集群控制器服务注册或启动返回代码 $0：$1$\r$\n$\r$\n请检查配置文件 $R2 与证书权限后，以管理员身份运行：$\r$\n$\"$INSTDIR\webmux.exe$\" fleet-controller service install --name $\"$R1$\" --config $\"$R2$\" --start" /SD IDOK
        ${EndIf}
        StrCpy $FinishText "WebMux 集群控制器服务（$R1）已安装并启动。$\r$\n$\r$\n配置文件：$R2$\r$\n管理监听：$CtrlListen"
      ${Else}
        StrCpy $FinishText "WebMux 集群控制器程序已安装至 $INSTDIR。$\r$\n$\r$\n已跳过初始配置。请手动创建 $R2 后，以管理员身份运行：$\r$\n$\"$INSTDIR\webmux.exe$\" fleet-controller service install --name $\"$R1$\" --config $\"$R2$\" --start"
      ${EndIf}
    ${EndIf}

    ; Record HKLM uninstall metadata in the 64-bit registry view.
    ClearErrors
    SetRegView 64
    WriteRegStr HKLM "${UNINST_KEY}" "DisplayName" "WebMux"
    WriteRegStr HKLM "${UNINST_KEY}" "DisplayVersion" "${VERSION}"
    WriteRegStr HKLM "${UNINST_KEY}" "Publisher" "WebMux"
    WriteRegStr HKLM "${UNINST_KEY}" "DisplayIcon" "$INSTDIR\uninstall.exe"
    WriteRegStr HKLM "${UNINST_KEY}" "InstallLocation" "$INSTDIR"
    WriteRegStr HKLM "${UNINST_KEY}" "InstallScope" "machine"
    WriteRegStr HKLM "${UNINST_KEY}" "InstallMode" "$InstallMode"
    WriteRegStr HKLM "${UNINST_KEY}" "ConfigPath" "$R2"
    WriteRegStr HKLM "${UNINST_KEY}" "ServiceName" "$R1"
    WriteRegStr HKLM "${UNINST_KEY}" "UninstallString" '"$INSTDIR\uninstall.exe"'
    WriteRegStr HKLM "${UNINST_KEY}" "QuietUninstallString" '"$INSTDIR\uninstall.exe" /S'
    WriteRegDWORD HKLM "${UNINST_KEY}" "NoModify" 1
    WriteRegDWORD HKLM "${UNINST_KEY}" "NoRepair" 1
    ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
    WriteRegDWORD HKLM "${UNINST_KEY}" "EstimatedSize" $0
    SetRegView lastused
    ${If} ${Errors}
      Abort "无法写入系统注册表"
    ${EndIf}

    StrCpy $TrayBackup 0
    StrCpy $ServerBackup 0
    Delete "$INSTDIR\webmux-tray.exe.old"
    Delete "$INSTDIR\webmux.exe.old"
    ${If} ${FileExists} "$INSTDIR\webmux.exe.old"
      Delete /REBOOTOK "$INSTDIR\webmux.exe.old"
    ${EndIf}
  ${EndIf}
SectionEnd

Section "-Start tray"
  ${If} $InstallMode == "standalone-user"
    ; The working directory must not be $INSTDIR, or the running tray would
    ; keep it from being removed.
    SetOutPath "$PROFILE"
    Exec '"$INSTDIR\webmux-tray.exe"'
  ${EndIf}
SectionEnd

; ============================================================================
; Uninstall Section
; ============================================================================
Section "Uninstall"
  ; Release any working-directory lock on $INSTDIR inherited from Explorer or
  ; third-party uninstallers so RMDir "$INSTDIR" succeeds.
  SetOutPath "$TEMP"

  ${If} $UnInstallScope == "machine"
    ; ---- Machine-wide Service Uninstall (standalone-global / cluster) ----
    ${If} ${FileExists} "$INSTDIR\webmux.exe"
      ${If} $UnInstallMode == "cluster-node"
        ${If} $UnServiceName == ""
          StrCpy $UnServiceName "WebMuxNode"
        ${EndIf}
        DetailPrint "正在停止并卸载集群节点服务 $UnServiceName…"
        nsExec::ExecToStack '"$INSTDIR\webmux.exe" fleet-node service stop --name "$UnServiceName"'
        Pop $0
        Pop $1
        nsExec::ExecToStack '"$INSTDIR\webmux.exe" fleet-node service uninstall --name "$UnServiceName"'
        Pop $0
        Pop $1
      ${ElseIf} $UnInstallMode == "cluster-controller"
        ${If} $UnServiceName == ""
          StrCpy $UnServiceName "WebMuxController"
        ${EndIf}
        DetailPrint "正在停止并卸载集群控制器服务 $UnServiceName…"
        nsExec::ExecToStack '"$INSTDIR\webmux.exe" fleet-controller service stop --name "$UnServiceName"'
        Pop $0
        Pop $1
        nsExec::ExecToStack '"$INSTDIR\webmux.exe" fleet-controller service uninstall --name "$UnServiceName"'
        Pop $0
        Pop $1
      ${Else}
        ${If} $UnServiceName == ""
          StrCpy $UnServiceName "WebMux"
        ${EndIf}
        DetailPrint "正在停止并卸载单机全局服务 $UnServiceName…"
        nsExec::ExecToStack '"$INSTDIR\webmux.exe" service stop --name "$UnServiceName"'
        Pop $0
        Pop $1
        nsExec::ExecToStack '"$INSTDIR\webmux.exe" service uninstall --name "$UnServiceName"'
        Pop $0
        Pop $1
        nsExec::ExecToStack '"$INSTDIR\webmux.exe" stop --timeout 5s'
        Pop $0
        Pop $1
      ${EndIf}
      ClearErrors
    ${EndIf}

    SetRegView 64
    ReadRegStr $1 HKLM "${UNINST_KEY}" "FirewallRule"
    SetRegView lastused
    ${If} $1 != ""
      nsExec::ExecToStack 'netsh advfirewall firewall delete rule name="${SERVER_FW_RULE}" program="$1"'
      Pop $0
      Pop $1
      ClearErrors
    ${EndIf}

    Delete "$INSTDIR\webmux-tray.exe"
    ${If} ${FileExists} "$INSTDIR\webmux-tray.exe"
      Delete /REBOOTOK "$INSTDIR\webmux-tray.exe"
    ${EndIf}
    Delete "$INSTDIR\webmux-tray.exe.old"
    Delete "$INSTDIR\webmux.exe"
    ${If} ${FileExists} "$INSTDIR\webmux.exe"
      Delete /REBOOTOK "$INSTDIR\webmux.exe"
    ${EndIf}
    Delete "$INSTDIR\webmux.exe.old"
    Delete "$INSTDIR\webmux.exe.old.*"
    ${If} ${FileExists} "$INSTDIR\webmux.exe.old"
      Delete /REBOOTOK "$INSTDIR\webmux.exe.old"
    ${EndIf}
    Delete "$INSTDIR\uninstall.exe"
    RMDir "$INSTDIR"
    ${If} ${FileExists} "$INSTDIR\*.*"
      RMDir /REBOOTOK "$INSTDIR"
    ${EndIf}

    ${If} $Purge == ${BST_CHECKED}
      RMDir /r "$ProgramDataDir\WebMux"
      StrCpy $UnfinishText "WebMux 系统服务（$UnServiceName）与程序已卸载，并已删除系统配置与数据目录（$ProgramDataDir\WebMux）。"
    ${Else}
      RMDir "$ProgramDataDir\WebMux"
      StrCpy $UnfinishText "WebMux 系统服务（$UnServiceName）与程序已卸载。$\r$\n$\r$\n系统配置与数据目录（$ProgramDataDir\WebMux）已保留，重新安装时可自动读取并沿用配置。"
    ${EndIf}

    SetRegView 64
    DeleteRegKey HKLM "${UNINST_KEY}"
    SetRegView lastused
  ${Else}
    ; ---- Per-user standalone uninstall (exact existing behavior) ----
    Call un.closeTray
    ${If} ${FileExists} "$INSTDIR\webmux.exe"
      ClearErrors
      nsExec::ExecToStack '"$INSTDIR\webmux.exe" stop --timeout 5s'
      Pop $0
      Pop $1
      ClearErrors
    ${EndIf}

    ; Check the current and recorded paths, including rules added at runtime.
    ReadRegStr $1 HKCU "${UNINST_KEY}" "FirewallRule"
    StrCpy $2 0
    ${If} ${FileExists} "$INSTDIR\webmux-tray.exe"
      ClearErrors
      ExecWait '"$INSTDIR\webmux-tray.exe" firewall remove' $0
      ${If} ${Errors}
      ${OrIf} $0 != 0
        StrCpy $2 1
      ${EndIf}
      ClearErrors
      ${If} $1 != ""
      ${AndIf} $1 != "$INSTDIR\webmux-tray.exe"
      ${AndIf} $0 != 3
        ExecWait '"$INSTDIR\webmux-tray.exe" firewall remove "$1"' $0
        ${If} ${Errors}
        ${OrIf} $0 != 0
          StrCpy $2 1
        ${EndIf}
        ClearErrors
      ${EndIf}
    ${ElseIf} $1 != ""
      StrCpy $2 1
    ${EndIf}
    ${If} $2 != 0
      MessageBox MB_OK|MB_ICONINFORMATION "未删除 WebMux 添加的 Windows 防火墙规则。$\r$\n$\r$\n可在“高级安全 Windows Defender 防火墙”的入站规则中删除以“WebMux tray forwarding”开头的规则。" /SD IDOK
    ${EndIf}

    ReadRegStr $1 HKCU "${RUN_KEY}" "${RUN_VALUE}"
    ${If} $1 == '"$INSTDIR\webmux-tray.exe"'
    ${OrIf} $1 == "$INSTDIR\webmux-tray.exe"
      DeleteRegValue HKCU "${RUN_KEY}" "${RUN_VALUE}"
      DeleteRegValue HKCU "${STARTUP_APPROVED_KEY}" "${RUN_VALUE}"
    ${ElseIf} $1 == ""
      DeleteRegValue HKCU "${STARTUP_APPROVED_KEY}" "${RUN_VALUE}"
    ${EndIf}

    Call un.cleanShellTraces
    SetRegView 64
    Call un.cleanShellTraces
    SetRegView lastused

    ReadRegStr $1 HKCU "${UNINST_KEY}" "PreseededServer"
    ${If} $1 != ""
      Delete "$1"
    ${EndIf}
    RMDir /r "${CACHE_DIR}"
    RMDir /r "${UPDATES_DIR}"
    Delete "${KEEPALIVE_FILE}"
    Delete "$TEMP\webmux-journal-*.log"

    ${If} $Purge == ${BST_CHECKED}
      RMDir /r "${ROAMING_DIR}"
      RMDir /r "${LOCAL_DIR}"
      StrCpy $UnfinishText "WebMux 已卸载，已删除本地托盘设置（%APPDATA%\WebMux）与本地日志（%LOCALAPPDATA%\WebMux）。$\r$\n$\r$\nWSL 发行版中的 webmux 与配置未自动删除。若 WSL 侧 WebMux 正在运行，可按需在发行版终端执行：$\r$\nwebmux stop$\r$\nrm -rf ~/.local/bin/webmux ~/.config/webmux ~/.local/state/webmux"
    ${Else}
      RMDir "${ROAMING_DIR}"
      RMDir "${LOCAL_DIR}"
      StrCpy $UnfinishText "WebMux 已卸载。$\r$\n$\r$\n以下内容已保留：托盘设置（%APPDATA%\WebMux）、本地日志（%LOCALAPPDATA%\WebMux）和 WSL 中的 webmux。$\r$\n$\r$\n如果 WSL 侧 WebMux 正在运行，需要停止时请在 WSL 中执行 webmux stop。"
    ${EndIf}

    Delete "$SMPROGRAMS\WebMux.lnk"
    Delete "$INSTDIR\webmux-tray.exe"
    ${If} ${FileExists} "$INSTDIR\webmux-tray.exe"
      Delete /REBOOTOK "$INSTDIR\webmux-tray.exe"
    ${EndIf}
    Delete "$INSTDIR\webmux-tray.exe.old"
    Delete "$INSTDIR\webmux.exe"
    ${If} ${FileExists} "$INSTDIR\webmux.exe"
      Delete /REBOOTOK "$INSTDIR\webmux.exe"
    ${EndIf}
    Delete "$INSTDIR\webmux.exe.old"
    Delete "$INSTDIR\webmux.exe.old.*"
    ${If} ${FileExists} "$INSTDIR\webmux.exe.old"
      Delete /REBOOTOK "$INSTDIR\webmux.exe.old"
    ${EndIf}
    Delete "$INSTDIR\uninstall.exe"
    RMDir "$INSTDIR"
    ${If} ${FileExists} "$INSTDIR\*.*"
      RMDir /REBOOTOK "$INSTDIR"
    ${EndIf}
    DeleteRegKey HKCU "${UNINST_KEY}"
  ${EndIf}
SectionEnd
