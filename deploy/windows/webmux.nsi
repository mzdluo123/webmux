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
;   TRAY      absolute path of the tray for ARCH
;   SERVER    absolute path of the Linux server for ARCH
;   WINSERVER optional absolute path of the Windows native server for ARCH
;             (installed as $INSTDIR\webmux.exe)
;   ICON      absolute path of the installer icon
;   OUTFILE   absolute output path
;
; Exit codes:
;   0 - installation or uninstallation succeeded
;   2 - wrong Windows architecture, deferred CRC32 verification failure, or
;       error before modifying existing running binaries
;   4 - failure after stopping an existing running tray (backup restored and
;       previous tray restarted)
;
; Integrity check (deferred CRC32):
;   `CRCCheck off` skips NSIS's upfront C-stub scan so wizard launch and UAC
;   re-execution (/NCRC /ELEVATED=1) open instantaneously. `!finalize` stamps a
;   12-byte IEEE CRC-32 trailer (`WMCRC32\x01` + uint32) via `./cmd/internal/nsiscrc`,
;   and `Section "-WebMux"` verifies it right when formal installation starts
;   (unless `/NCRC` was explicitly supplied by the user).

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

; Defer CRC32 verification to formal installation (InstFiles) so UI launch and
; UAC elevation incur zero upfront hashing delay. makensis sets CWD to the
; script directory (deploy/windows) while executing !finalize.
CRCCheck off
!ifdef NSIS_WIN32_MAKENSIS
  !finalize 'cmd.exe /d /s /c "set "GOOS=" & set "GOARCH=" & go -C ../.. run ./cmd/internal/nsiscrc "%1""' = 0
!else
  !finalize 'env -u GOOS -u GOARCH go -C ../.. run ./cmd/internal/nsiscrc "%1"' = 0
!endif

SetCompressor /SOLID lzma
; The Windows and Linux servers embed the same fonts and web app, about 90 MB
; apart in the solid stream. 128 MB covers the distance and keeps the installer
; below the 100 MiB download limit of trays up to 0.24.0.
SetCompressorDictSize 128
RequestExecutionLevel user
AllowSkipFiles off

; Render all wizard dialogs, headers, and custom controls in Microsoft YaHei.
SetFont "Microsoft YaHei" 9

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
!define RUN_KEY "Software\Microsoft\Windows\CurrentVersion\Run"
!define STARTUP_APPROVED_KEY "Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run"
!define RUN_VALUE "WebMuxTray"
!define NOTIFY_ICON_KEY "Control Panel\NotifyIconSettings"
!define MUICACHE_KEY "Software\Classes\Local Settings\Software\Microsoft\Windows\Shell\MuiCache"
!define PCA_STORE_KEY "Software\Microsoft\Windows NT\CurrentVersion\AppCompatFlags\Compatibility Assistant\Store"
!define COMPAT_LAYERS_KEY "Software\Microsoft\Windows NT\CurrentVersion\AppCompatFlags\Layers"
!define LOCALAPPDATA_GUID "{F1B32785-6FBA-4FCF-9D55-7B8E7F157091}"
!define LOCAL_DIR "$LOCALAPPDATA\WebMux"
!define CACHE_DIR "${LOCAL_DIR}\downloads"
!define CACHE_FILE "webmux-${VERSION}-linux-${ARCH}"
!define UPDATES_DIR "${LOCAL_DIR}\updates"
!define KEEPALIVE_FILE "${LOCAL_DIR}\keepalive.json"
!define ROAMING_DIR "$APPDATA\WebMux"
!define SERVER_FW_RULE "WebMux server"

!searchparse "-${VERSION}-" "-" VERSION_NUMBER "-"

!if "${ARCH}" == "amd64"
  !define OTHER_ARCH "arm64"
!else if "${ARCH}" == "arm64"
  !define OTHER_ARCH "amd64"
!else
  !error "ARCH must be amd64 or arm64"
!endif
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
Var SkipCRCCheck        ; 1 when user explicitly passed /NCRC
Var ModeSpecified       ; 1 when /MODE= was passed on command line
Var PrevUserLoc
Var PrevMachineLoc
Var PrevMachineMode
Var PrevMachineConfig
Var PrevMachineService
Var PrevMachineFw
Var PrevConfigLoaded
Var FinishText

; ---- Mode selection page controls ----
Var ModeRadioUser
Var ModeRadioGlobal
Var ModeRadioNode
Var ModeRadioCtrl

; ---- standalone-user & standalone-global core flags ----
Var Autostart
Var AutostartBox
Var Firewall
Var FirewallBox
Var FirewallOld
Var TrayClosed
Var TrayBackup
Var ServerBackup
Var GlobalConfigPath
Var GlobalServiceName
Var GlobalFirewall

; ---- Uninstaller state & controls ----
Var Purge
Var PurgeBox
Var UnfinishText
Var UnInstallScope      ; user | machine
Var UnInstallMode
Var UnServiceName
Var UnConfigPath

; Read optional INI string without overwriting destination when empty.
!macro ReadINIIfPresent INI SECTION KEY DEST
  ClearErrors
  ReadINIStr $R0 "${INI}" "${SECTION}" "${KEY}"
  ${IfNot} ${Errors}
  ${AndIf} $R0 != ""
    StrCpy ${DEST} $R0
  ${EndIf}
!macroend

; Create an empty UTF-16LE BOM INI file so WriteINIStr preserves non-ASCII paths.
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

!include "pages_standalone.nsh"
!include "pages_cluster.nsh"

!define MUI_ICON "${ICON}"
!define MUI_UNICON "${ICON}"
!define MUI_ABORTWARNING

; All mode & configuration pages run BEFORE directory selection (MUI_PAGE_DIRECTORY).
Page custom modePage modePageLeave
Page custom userBasicPage userBasicLeave
Page custom userTrayAdvPage userTrayAdvLeave
Page custom standaloneCorePage standaloneCoreLeave
Page custom standaloneAccessAdvPage standaloneAccessAdvLeave
Page custom standaloneRuntimeAdvPage standaloneRuntimeAdvLeave
Page custom clusterNodeBasicPage clusterNodeBasicLeave
Page custom clusterNodeAuthPage clusterNodeAuthLeave
Page custom clusterNodeAdvPage clusterNodeAdvLeave
Page custom clusterCtrlBasicPage clusterCtrlBasicLeave
Page custom clusterCtrlAuthPage clusterCtrlAuthLeave
Page custom clusterCtrlAdvPage clusterCtrlAdvLeave
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_TEXT "$FinishText"
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
UninstPage custom un.optionsPage un.optionsLeave
!insertmacro MUI_UNPAGE_INSTFILES
!define MUI_FINISHPAGE_TEXT "$UnfinishText"
!insertmacro MUI_UNPAGE_FINISH
!insertmacro MUI_LANGUAGE "SimpChinese"
SetFont /LANG=${LANG_SIMPCHINESE} "Microsoft YaHei" 9

; Load existing configuration values via `webmux.exe win-setup read-config`
; during an interactive upgrade so wizard fields default to current settings.
Function loadPrevConfig
!ifdef WINSERVER
  ${If} $InstallMode == "standalone-user"
    StrCpy $9 "standalone-user:$UserEditServerCfg"
  ${Else}
    StrCpy $9 "$InstallMode"
  ${EndIf}
  ${If} $PrevConfigLoaded == $9
    Return
  ${EndIf}
  StrCpy $PrevConfigLoaded "$9"

  InitPluginsDir
  ${IfNot} ${FileExists} "$PLUGINSDIR\webmux.exe"
    File "/oname=$PLUGINSDIR\webmux.exe" "${WINSERVER}"
  ${EndIf}

  ${If} $InstallMode == "standalone-user"
    ${If} ${FileExists} "$TrayConfigPath"
      Delete "$PLUGINSDIR\prev.ini"
      ClearErrors
      nsExec::ExecToStack '"$PLUGINSDIR\webmux.exe" win-setup read-config --mode tray --config "$TrayConfigPath" --ini "$PLUGINSDIR\prev.ini"'
      Pop $2
      Pop $3
      ${If} $2 == 0
      ${AndIf} ${FileExists} "$PLUGINSDIR\prev.ini"
        Call loadTrayINIFromPrev
      ${EndIf}
      Delete "$PLUGINSDIR\prev.ini"
    ${EndIf}
    ${If} $UserEditServerCfg == ${BST_CHECKED}
    ${AndIf} ${FileExists} "$UserServerConfigPath"
      Delete "$PLUGINSDIR\prev.ini"
      ClearErrors
      nsExec::ExecToStack '"$PLUGINSDIR\webmux.exe" win-setup read-config --mode standalone-user --config "$UserServerConfigPath" --ini "$PLUGINSDIR\prev.ini"'
      Pop $2
      Pop $3
      ${If} $2 == 0
      ${AndIf} ${FileExists} "$PLUGINSDIR\prev.ini"
        Call loadStandaloneINIFromPrev
      ${EndIf}
      Delete "$PLUGINSDIR\prev.ini"
    ${EndIf}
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
  ${If} $1 == ""
  ${OrIfNot} ${FileExists} "$1"
    Return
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
    Call loadStandaloneINIFromPrev
  ${ElseIf} $InstallMode == "cluster-node"
    Call loadClusterNodeINIFromPrev
  ${ElseIf} $InstallMode == "cluster-controller"
    Call loadClusterCtrlINIFromPrev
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

  SetShellVarContext all
  StrCpy $ProgramDataDir "$APPDATA"
  SetShellVarContext current

  UserInfo::GetAccountType
  Pop $IsAdmin

  StrCpy $InstallMode "standalone-user"
  StrCpy $ElevatedLaunch "0"
  StrCpy $SkipCRCCheck "0"
  StrCpy $ModeSpecified "0"
  StrCpy $PrevConfigLoaded ""
  StrCpy $Autostart ${BST_CHECKED}
  StrCpy $Firewall ${BST_CHECKED}
  StrCpy $GlobalFirewall ${BST_CHECKED}
  StrCpy $TrayClosed 0
  StrCpy $TrayBackup 0
  StrCpy $ServerBackup 0
  StrCpy $FinishText ""
  StrCpy $GlobalConfigPath "$ProgramDataDir\WebMux\config.toml"
  StrCpy $GlobalServiceName "WebMux"

  Call initStandaloneDefaults
  Call initClusterDefaults

  ; Inspect prior installations in HKLM (64-bit view) and HKCU.
  SetRegView 64
  ReadRegStr $PrevMachineLoc HKLM "${UNINST_KEY}" "InstallLocation"
  ReadRegStr $PrevMachineMode HKLM "${UNINST_KEY}" "InstallMode"
  ReadRegStr $PrevMachineConfig HKLM "${UNINST_KEY}" "ConfigPath"
  ReadRegStr $PrevMachineService HKLM "${UNINST_KEY}" "ServiceName"
  ReadRegStr $PrevMachineFw HKLM "${UNINST_KEY}" "FirewallRule"
  SetRegView lastused

  ReadRegStr $PrevUserLoc HKCU "${UNINST_KEY}" "InstallLocation"
  ReadRegStr $FirewallOld HKCU "${UNINST_KEY}" "FirewallRule"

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

  ; Parse optional command-line flags: /ELEVATED=1, /USER_NCRC=1, /NCRC,
  ; /MODE=..., /CONFIG=..., /SERVICE=..., /SKIPCONFIG=1.
  ${GetParameters} $0
  ClearErrors
  ${GetOptions} $0 "/ELEVATED=" $1
  ${IfNot} ${Errors}
  ${AndIf} $1 == "1"
    StrCpy $ElevatedLaunch "1"
  ${EndIf}

  ClearErrors
  ${GetOptions} $0 "/USER_NCRC=" $1
  ${IfNot} ${Errors}
  ${AndIf} $1 == "1"
    StrCpy $SkipCRCCheck "1"
  ${EndIf}

  ${If} $ElevatedLaunch != "1"
    ClearErrors
    ${GetOptions} "$CMDLINE" "/NCRC" $1
    ${IfNot} ${Errors}
      StrCpy $SkipCRCCheck "1"
    ${EndIf}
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

  ${If} ${Silent}
    ${If} $ModeSpecified == "0"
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
  ${NSD_CreateLabel} 14u 71u -14u 16u "配置 node.json（默认多用户模式）并注册为 Windows 服务，以出站 WSS 隧道接入集群控制器。"
  Pop $0

  ${NSD_CreateAdditionalRadioButton} 0u 89u 100% 11u "集群安装 — 安装集群控制器（Coordinator）"
  Pop $ModeRadioCtrl
  ${NSD_CreateLabel} 14u 100u -14u 16u "配置 cluster.json 并注册为 Windows 服务，提供多节点隧道调度与统一 Web 入口（可选接入 OIDC）。"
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
  ; Pass /NCRC so the elevated child process opens immediately without any
  ; upfront CRC delay; CRC32 is verified once when entering InstFiles.
  UserInfo::GetAccountType
  Pop $IsAdmin
  ${If} $IsAdmin != "Admin"
    StrCpy $R9 ""
    ${If} $SkipCRCCheck == "1"
      StrCpy $R9 " /USER_NCRC=1"
    ${EndIf}
    ClearErrors
    ExecShell "runas" "$EXEPATH" '/NCRC /MODE=$InstallMode /ELEVATED=1$R9'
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
      StrCpy $8 "/NCRC "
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
        ExecShell "runas" "$EXEPATH" '$8_?=$INSTDIR'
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
    ${NSD_CreateLabel} 12u 14u -12u 48u "未勾选时保留服务配置文件（$UnConfigPath）及证书、凭据与状态目录，便于以后重新安装时沿用配置。$\r$\n$\r$\n勾选后会递归删除 $ProgramDataDir\WebMux 下的所有文件。"
    Pop $0
  ${Else}
    ${NSD_CreateCheckbox} 0u 0u 100% 12u "同时删除个人配置与本地日志（%APPDATA%\WebMux、%LOCALAPPDATA%\WebMux）"
    Pop $PurgeBox
    ${NSD_SetState} $PurgeBox $Purge
    ${NSD_CreateLabel} 12u 14u -12u 48u "未勾选时保留托盘设置（tray.json）与本地日志（tray.log、webmux-native.log），便于以后重新安装时沿用配置。$\r$\n$\r$\n卸载操作均保留 WSL 发行版内的 webmux 及其配置。"
    Pop $0
  ${EndIf}
  nsDialogs::Show
FunctionEnd

Function un.optionsLeave
  ${NSD_GetState} $PurgeBox $Purge
FunctionEnd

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
; Install Section (Deferred CRC32 check + Force-Unlock + File & Config Write)
; ============================================================================
Section "-WebMux"
  InitPluginsDir
  File "/oname=$PLUGINSDIR\webmux-tray.exe" "${TRAY}"

  ; 1. Deferred CRC32 check: runs once at formal installation start before any
  ; running process is closed or any target file is modified.
  ${If} $SkipCRCCheck != "1"
    DetailPrint "正在校验安装包完整性 (CRC32)…"
    ClearErrors
    nsExec::ExecToStack '"$PLUGINSDIR\webmux-tray.exe" verify-crc "$EXEPATH"'
    Pop $0
    Pop $1
    ${If} $0 != 0
      IfSilent +2
      MessageBox MB_OK|MB_ICONSTOP "安装包完整性校验 (CRC32) 失败，安装包可能已损坏或下载不完整。$\r$\n$\r$\n请重新下载安装包，或在确认文件无误时使用 /NCRC 参数跳过校验。"
      SetErrorLevel 2
      Abort "安装包 CRC32 校验失败"
    ${EndIf}
  ${EndIf}

  ${If} $InstallMode == "standalone-user"
    ; ---- Mode 1: Per-user standalone tray + native server + pre-seeded WSL ----
    SetShellVarContext current

    ; Check whether an existing installed tray was running so .onInstFailed can
    ; restore and restart it if a later disk write fails.
    ClearErrors
    ExecWait '"$PLUGINSDIR\webmux-tray.exe" quit --kill-path "$INSTDIR\webmux-tray.exe"' $0
    ${If} $0 == 0
      StrCpy $TrayClosed 1
    ${EndIf}
    !ifdef WINSERVER
      ${If} ${FileExists} "$INSTDIR\webmux.exe"
        ClearErrors
        nsExec::ExecToStack '"$INSTDIR\webmux.exe" stop --timeout 3s'
        Pop $0
        Pop $1
      ${EndIf}
    !endif
    ; Forcefully terminate any remaining/foreign running tray, running binaries
    ; in $INSTDIR, and external processes holding file locks on $INSTDIR.
    DetailPrint "正在关闭运行中的 WebMux 及占用目标目录的进程…"
    ClearErrors
    nsExec::ExecToStack '"$PLUGINSDIR\webmux-tray.exe" unlock-dir "$INSTDIR"'
    Pop $0
    Pop $1
    ClearErrors

    SetOutPath "$INSTDIR"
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
      Delete "$INSTDIR\webmux.exe.old"
      ${If} ${FileExists} "$INSTDIR\webmux.exe.old"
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
    CreateShortcut "$SMPROGRAMS\WebMux.lnk" "$INSTDIR\webmux-tray.exe"

    ; Persist interactive tray.json and optional native config.toml settings.
!ifdef WINSERVER
    ${IfNot} ${Silent}
      DetailPrint "写入托盘配置文件 $TrayConfigPath…"
      Call writeTrayConfigINI
      ClearErrors
      nsExec::ExecToStack '"$INSTDIR\webmux.exe" win-setup write-config --mode tray --ini "$PLUGINSDIR\tray_setup.ini" --out "$TrayConfigPath"'
      Pop $0
      Pop $1
      Delete "$PLUGINSDIR\tray_setup.ini"
      ${If} $0 != 0
        Abort "写入托盘配置失败（代码 $0）：$1"
      ${EndIf}

      ${If} $UserEditServerCfg == ${BST_CHECKED}
        DetailPrint "写入本地服务端配置文件 $UserServerConfigPath…"
        Call writeStandaloneConfigINI
        ClearErrors
        nsExec::ExecToStack '"$INSTDIR\webmux.exe" win-setup write-config --mode standalone-user --ini "$PLUGINSDIR\setup.ini" --out "$UserServerConfigPath"'
        Pop $0
        Pop $1
        Delete "$PLUGINSDIR\setup.ini"
        ${If} $0 != 0
          Abort "写入本地服务端配置失败（代码 $0）：$1"
        ${EndIf}
      ${EndIf}
    ${EndIf}
!endif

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

    StrCpy $R3 "$PrevMachineService"
    ${If} $R3 == ""
      StrCpy $R3 "$R1"
    ${EndIf}

    ${If} ${FileExists} "$INSTDIR\webmux.exe"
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
        nsExec::ExecToStack '"$INSTDIR\webmux.exe" stop --timeout 3s'
        Pop $0
        Pop $1
      ${EndIf}
      ClearErrors
    ${EndIf}

    ; Forcefully terminate remaining running services/workers and external file
    ; lockers holding handles inside $INSTDIR.
    DetailPrint "正在解除安装目录占用…"
    nsExec::ExecToStack '"$PLUGINSDIR\webmux-tray.exe" unlock-dir --service "$R3" --service "$R1" "$INSTDIR"'
    Pop $0
    Pop $1
    ClearErrors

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
        Abort "无法写入安装目录 $INSTDIR（webmux.exe 仍被占用）"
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

    ${GetParent} "$R2" $R4
    ${If} $R4 != ""
      CreateDirectory "$R4"
    ${EndIf}

    ${If} $InstallMode == "standalone-global"
      ${IfNot} ${Silent}
      ${OrIfNot} ${FileExists} "$R2"
        DetailPrint "写入单机全局配置文件 $R2…"
        Call writeStandaloneConfigINI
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

      StrCpy $FinishText "WebMux 单机全局服务（$R1）已安装并启动。$\r$\n$\r$\n配置文件：$R2$\r$\n监听地址：$CfgListen"
    ${ElseIf} $InstallMode == "cluster-node"
      ${If} $SkipClusterConfig != ${BST_CHECKED}
        DetailPrint "写入集群节点配置文件 $R2…"
        Call writeClusterNodeConfigINI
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
        Call writeClusterCtrlConfigINI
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
    SetOutPath "$PROFILE"
    Exec '"$INSTDIR\webmux-tray.exe"'
  ${EndIf}
SectionEnd

; ============================================================================
; Uninstall Section
; ============================================================================
Section "Uninstall"
  SetOutPath "$TEMP"
  InitPluginsDir
  File "/oname=$PLUGINSDIR\webmux-tray.exe" "${TRAY}"

  ${If} $UnInstallScope == "machine"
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
        nsExec::ExecToStack '"$INSTDIR\webmux.exe" stop --timeout 3s'
        Pop $0
        Pop $1
      ${EndIf}
      ClearErrors
    ${EndIf}

    nsExec::ExecToStack '"$PLUGINSDIR\webmux-tray.exe" unlock-dir --service "$UnServiceName" "$INSTDIR"'
    Pop $0
    Pop $1
    ClearErrors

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
    ; ---- Per-user standalone uninstall ----
    ${If} ${FileExists} "$INSTDIR\webmux.exe"
      ClearErrors
      nsExec::ExecToStack '"$INSTDIR\webmux.exe" stop --timeout 3s'
      Pop $0
      Pop $1
      ClearErrors
    ${EndIf}

    nsExec::ExecToStack '"$PLUGINSDIR\webmux-tray.exe" unlock-dir --stop-keepalive "$INSTDIR"'
    Pop $0
    Pop $1
    ClearErrors

    ; Check the current and recorded paths, including rules added at runtime.
    ReadRegStr $1 HKCU "${UNINST_KEY}" "FirewallRule"
    StrCpy $2 0
    ClearErrors
    ExecWait '"$PLUGINSDIR\webmux-tray.exe" firewall remove "$INSTDIR\webmux-tray.exe"' $0
    ${If} ${Errors}
    ${OrIf} $0 != 0
      ${If} $1 != ""
        StrCpy $2 1
      ${EndIf}
    ${EndIf}
    ClearErrors
    ${If} $1 != ""
    ${AndIf} $1 != "$INSTDIR\webmux-tray.exe"
    ${AndIf} $0 != 3
      ExecWait '"$PLUGINSDIR\webmux-tray.exe" firewall remove "$1"' $0
      ${If} ${Errors}
      ${OrIf} $0 != 0
        StrCpy $2 1
      ${EndIf}
      ClearErrors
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
