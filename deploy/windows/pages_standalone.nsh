; Standalone user (tray.json + optional native config.toml) and standalone
; global service (config.toml) wizard pages for deploy/windows/webmux.nsi.

; ---- Tray (tray.json) state & controls ----
Var TrayConfigPath
Var TrayBackend             ; auto | windows | wsl
Var TrayStartWebMux         ; ${BST_CHECKED} | ${BST_UNCHECKED}
Var TrayAutoRestart
Var TrayAutoUpdate
Var TrayUpdateChannel       ; stable | dev
Var TrayForward
Var TrayNativeWebmux
Var TrayNativeConfig
Var TrayNativeLogFile
Var TrayDistro
Var TrayWSLMode             ; auto | tray | systemd
Var TrayWSLWebmux
Var TrayWSLConfig
Var TrayWSLLogFile
Var UserEditServerCfg       ; ${BST_CHECKED} | ${BST_UNCHECKED}
Var UserServerConfigPath

Var CmbTrayBackend
Var CmbTrayChannel
Var ChkTrayStart
Var ChkTrayRestart
Var ChkTrayUpdate
Var TxtTrayForward
Var ChkUserEditServer
Var TxtTrayNativeExe
Var BtnTrayNativeExe
Var TxtTrayNativeCfg
Var BtnTrayNativeCfg
Var TxtTrayNativeLog
Var BtnTrayNativeLog
Var TxtTrayDistro
Var CmbTrayWSLMode
Var TxtTrayWSLWebmux
Var TxtTrayWSLConfig
Var TxtTrayWSLLog

; ---- Shared standalone server (config.toml) state & controls ----
Var CfgListen
Var CfgToken
Var CfgDefaultCwd
Var CfgStateDir
Var CfgPTYBackend           ; inproc | sidecar
Var CfgScrollbackBytes
Var CfgHandoffCap
Var CfgIdleSeconds
Var CfgPromptPatterns
Var CfgAllowedOrigins
Var CfgAgentProtocol
Var CfgBellAttention
Var CfgProgramStatus
Var CfgAgentPretrust
Var CfgRequireSetupCode
Var CfgMCPEnabled
Var CfgTSMode               ; off | serve | funnel
Var CfgTSPort
Var CfgTSProvider           ; auto | windows | linux
Var CfgTSCommand
Var CfgTunnelEnabled
Var CfgTunnelToken
Var CfgTunnelHostname
Var CfgTunnelCloudflared
Var CfgTunnelMirrors
Var CfgPushEnabled
Var CfgPushSubject
Var CfgPushTTL
Var CfgPushKinds
Var CfgPushIncludeTitle
Var CfgVoiceCmd
Var CfgVoiceEnv
Var CfgP2PEnabled
Var CfgP2PPortMapping
Var CfgP2PSTUN
Var CfgRelayEnabled
Var CfgRelayEndpoint
Var CfgRelayAudience
Var CfgPerfEnabled
Var CfgPerfSlowMS
Var CfgPerfSampleSec
Var CfgPerfMaxMB
Var CfgPerfRetainDays
Var CfgPerfFlightRec
Var CfgPerfSpikeMS

Var TxtCfgListen
Var TxtCfgToken
Var TxtCfgPath
Var BtnCfgPath
Var TxtCfgService
Var TxtCfgDefaultCwd
Var TxtCfgStateDir
Var CmbCfgPTY
Var TxtCfgScrollback
Var TxtCfgHandoff
Var TxtCfgIdle
Var ChkCfgFirewall
Var ChkCfgSetupCode
Var ChkCfgMCP

Var TxtCfgOrigins
Var CmbCfgTSMode
Var TxtCfgTSPort
Var CmbCfgTSProvider
Var TxtCfgTSCmd
Var ChkCfgTunnelOn
Var TxtCfgTunnelHost
Var TxtCfgTunnelToken
Var TxtCfgTunnelBin
Var BtnCfgTunnelBin
Var TxtCfgTunnelMirrors
Var ChkCfgPushOn
Var ChkCfgPushTitle
Var TxtCfgPushSubj
Var TxtCfgPushTTL
Var TxtCfgPushKinds

Var ChkCfgAgentProto
Var ChkCfgBell
Var ChkCfgProgStatus
Var ChkCfgPretrust
Var TxtCfgPrompts
Var ChkCfgP2POn
Var ChkCfgP2PMap
Var TxtCfgP2PSTUN
Var ChkCfgRelayOn
Var TxtCfgRelayEndp
Var TxtCfgRelayAud
Var TxtCfgVoiceCmd
Var TxtCfgVoiceEnv
Var ChkCfgPerfOn
Var ChkCfgPerfFlight
Var TxtCfgPerfSlow
Var TxtCfgPerfSample
Var TxtCfgPerfMaxMB
Var TxtCfgPerfRetain
Var TxtCfgPerfSpike

Function initStandaloneDefaults
  StrCpy $TrayConfigPath "${ROAMING_DIR}\tray.json"
  StrCpy $TrayBackend "auto"
  StrCpy $TrayStartWebMux ${BST_CHECKED}
  StrCpy $TrayAutoRestart ${BST_CHECKED}
  StrCpy $TrayAutoUpdate ${BST_CHECKED}
  StrCpy $TrayUpdateChannel "stable"
  StrCpy $TrayForward ""
  StrCpy $TrayNativeWebmux ""
  StrCpy $TrayNativeConfig ""
  StrCpy $TrayNativeLogFile ""
  StrCpy $TrayDistro ""
  StrCpy $TrayWSLMode "auto"
  StrCpy $TrayWSLWebmux "~/.local/bin/webmux"
  StrCpy $TrayWSLConfig ""
  StrCpy $TrayWSLLogFile "~/.local/state/webmux/webmux.log"
  StrCpy $UserEditServerCfg ${BST_UNCHECKED}
  StrCpy $UserServerConfigPath "$PROFILE\.config\webmux\config.toml"

  StrCpy $CfgListen "127.0.0.1:7681"
  StrCpy $CfgToken ""
  StrCpy $CfgDefaultCwd "~"
  StrCpy $CfgStateDir ""
  StrCpy $CfgPTYBackend "inproc"
  StrCpy $CfgScrollbackBytes "2097152"
  StrCpy $CfgHandoffCap "16000"
  StrCpy $CfgIdleSeconds "30"
  StrCpy $CfgPromptPatterns ""
  StrCpy $CfgAllowedOrigins ""
  StrCpy $CfgAgentProtocol ${BST_CHECKED}
  StrCpy $CfgBellAttention ${BST_CHECKED}
  StrCpy $CfgProgramStatus ${BST_CHECKED}
  StrCpy $CfgAgentPretrust ${BST_CHECKED}
  StrCpy $CfgRequireSetupCode ${BST_UNCHECKED}
  StrCpy $CfgMCPEnabled ${BST_UNCHECKED}
  StrCpy $CfgTSMode "off"
  StrCpy $CfgTSPort "0"
  StrCpy $CfgTSProvider "auto"
  StrCpy $CfgTSCommand ""
  StrCpy $CfgTunnelEnabled ${BST_UNCHECKED}
  StrCpy $CfgTunnelToken ""
  StrCpy $CfgTunnelHostname ""
  StrCpy $CfgTunnelCloudflared ""
  StrCpy $CfgTunnelMirrors ""
  StrCpy $CfgPushEnabled ${BST_CHECKED}
  StrCpy $CfgPushSubject "https://github.com/mzdluo123/webmux"
  StrCpy $CfgPushTTL "86400"
  StrCpy $CfgPushKinds "question,permission,error,done,notify"
  StrCpy $CfgPushIncludeTitle ${BST_CHECKED}
  StrCpy $CfgVoiceCmd ""
  StrCpy $CfgVoiceEnv ""
  StrCpy $CfgP2PEnabled ${BST_CHECKED}
  StrCpy $CfgP2PPortMapping ${BST_CHECKED}
  StrCpy $CfgP2PSTUN ""
  StrCpy $CfgRelayEnabled ${BST_UNCHECKED}
  StrCpy $CfgRelayEndpoint "https://webmux-relay.rainbit.net"
  StrCpy $CfgRelayAudience "webmux-relay-control"
  StrCpy $CfgPerfEnabled ${BST_UNCHECKED}
  StrCpy $CfgPerfSlowMS "100"
  StrCpy $CfgPerfSampleSec "10"
  StrCpy $CfgPerfMaxMB "50"
  StrCpy $CfgPerfRetainDays "7"
  StrCpy $CfgPerfFlightRec ${BST_UNCHECKED}
  StrCpy $CfgPerfSpikeMS "500"
FunctionEnd

!macro ReadINIBool INI SECTION KEY DEST
  ClearErrors
  ReadINIStr $R0 "${INI}" "${SECTION}" "${KEY}"
  ${IfNot} ${Errors}
    ${If} $R0 == "1"
    ${OrIf} $R0 == "true"
      StrCpy ${DEST} ${BST_CHECKED}
    ${ElseIf} $R0 == "0"
    ${OrIf} $R0 == "false"
      StrCpy ${DEST} ${BST_UNCHECKED}
    ${EndIf}
  ${EndIf}
!macroend

!macro WriteINIBool INI SECTION KEY SRC
  ${If} ${SRC} == ${BST_CHECKED}
    WriteINIStr "${INI}" "${SECTION}" "${KEY}" "1"
  ${Else}
    WriteINIStr "${INI}" "${SECTION}" "${KEY}" "0"
  ${EndIf}
!macroend

Function loadTrayINIFromPrev
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "Backend" $TrayBackend
  !insertmacro ReadINIBool "$PLUGINSDIR\prev.ini" "WebMux" "StartWebMux" $TrayStartWebMux
  !insertmacro ReadINIBool "$PLUGINSDIR\prev.ini" "WebMux" "AutoRestart" $TrayAutoRestart
  !insertmacro ReadINIBool "$PLUGINSDIR\prev.ini" "WebMux" "AutoUpdate" $TrayAutoUpdate
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "UpdateChannel" $TrayUpdateChannel
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "Forward" $TrayForward
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "NativeWebmux" $TrayNativeWebmux
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "NativeConfig" $TrayNativeConfig
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "NativeLogFile" $TrayNativeLogFile
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "Distro" $TrayDistro
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "WSLMode" $TrayWSLMode
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "WSLWebmux" $TrayWSLWebmux
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "WSLConfig" $TrayWSLConfig
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "WSLLogFile" $TrayWSLLogFile
  ${If} $TrayNativeConfig != ""
    StrCpy $UserServerConfigPath "$TrayNativeConfig"
  ${EndIf}
FunctionEnd

Function loadStandaloneINIFromPrev
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "Listen" $CfgListen
  ClearErrors
  ReadINIStr $R0 "$PLUGINSDIR\prev.ini" "WebMux" "Token"
  ${IfNot} ${Errors}
    StrCpy $CfgToken "$R0"
  ${EndIf}
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "DefaultCwd" $CfgDefaultCwd
  ClearErrors
  ReadINIStr $R0 "$PLUGINSDIR\prev.ini" "WebMux" "StateDir"
  ${IfNot} ${Errors}
    StrCpy $CfgStateDir "$R0"
  ${EndIf}
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "PTYBackend" $CfgPTYBackend
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "ScrollbackBytes" $CfgScrollbackBytes
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "HandoffTokenCap" $CfgHandoffCap
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "IdleAfterSeconds" $CfgIdleSeconds
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "PromptPatterns" $CfgPromptPatterns
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "AllowedOrigins" $CfgAllowedOrigins
  !insertmacro ReadINIBool "$PLUGINSDIR\prev.ini" "WebMux" "AgentProtocol" $CfgAgentProtocol
  !insertmacro ReadINIBool "$PLUGINSDIR\prev.ini" "WebMux" "BellAttention" $CfgBellAttention
  !insertmacro ReadINIBool "$PLUGINSDIR\prev.ini" "WebMux" "ProgramStatus" $CfgProgramStatus
  !insertmacro ReadINIBool "$PLUGINSDIR\prev.ini" "WebMux" "AgentPretrust" $CfgAgentPretrust
  !insertmacro ReadINIBool "$PLUGINSDIR\prev.ini" "WebMux" "RequireSetupCode" $CfgRequireSetupCode
  !insertmacro ReadINIBool "$PLUGINSDIR\prev.ini" "WebMux" "MCPEnabled" $CfgMCPEnabled
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "TailscaleMode" $CfgTSMode
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "TailscalePort" $CfgTSPort
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "TailscaleProvider" $CfgTSProvider
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "TailscaleCommand" $CfgTSCommand
  !insertmacro ReadINIBool "$PLUGINSDIR\prev.ini" "WebMux" "TunnelEnabled" $CfgTunnelEnabled
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "TunnelToken" $CfgTunnelToken
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "TunnelHostname" $CfgTunnelHostname
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "TunnelCloudflared" $CfgTunnelCloudflared
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "TunnelDownloadMirrors" $CfgTunnelMirrors
  !insertmacro ReadINIBool "$PLUGINSDIR\prev.ini" "WebMux" "PushEnabled" $CfgPushEnabled
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "PushSubject" $CfgPushSubject
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "PushTTLSeconds" $CfgPushTTL
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "PushKinds" $CfgPushKinds
  !insertmacro ReadINIBool "$PLUGINSDIR\prev.ini" "WebMux" "PushIncludeTitle" $CfgPushIncludeTitle
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "VoiceCmd" $CfgVoiceCmd
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "VoiceEnv" $CfgVoiceEnv
  !insertmacro ReadINIBool "$PLUGINSDIR\prev.ini" "WebMux" "P2PEnabled" $CfgP2PEnabled
  !insertmacro ReadINIBool "$PLUGINSDIR\prev.ini" "WebMux" "P2PPortMapping" $CfgP2PPortMapping
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "P2PSTUNServers" $CfgP2PSTUN
  !insertmacro ReadINIBool "$PLUGINSDIR\prev.ini" "WebMux" "RelayEnabled" $CfgRelayEnabled
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "RelayControlEndpoint" $CfgRelayEndpoint
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "RelayControlAudience" $CfgRelayAudience
  !insertmacro ReadINIBool "$PLUGINSDIR\prev.ini" "WebMux" "PerfEnabled" $CfgPerfEnabled
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "PerfSlowMS" $CfgPerfSlowMS
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "PerfSampleSeconds" $CfgPerfSampleSec
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "PerfMaxBytesMB" $CfgPerfMaxMB
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "PerfRetentionDays" $CfgPerfRetainDays
  !insertmacro ReadINIBool "$PLUGINSDIR\prev.ini" "WebMux" "PerfFlightRecorder" $CfgPerfFlightRec
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "PerfSpikeMS" $CfgPerfSpikeMS
FunctionEnd

Function writeTrayConfigINI
  Push "$PLUGINSDIR\tray_setup.ini"
  Call initUnicodeINI
  WriteINIStr "$PLUGINSDIR\tray_setup.ini" "WebMux" "Backend" "$TrayBackend"
  !insertmacro WriteINIBool "$PLUGINSDIR\tray_setup.ini" "WebMux" "StartWebMux" $TrayStartWebMux
  !insertmacro WriteINIBool "$PLUGINSDIR\tray_setup.ini" "WebMux" "AutoRestart" $TrayAutoRestart
  !insertmacro WriteINIBool "$PLUGINSDIR\tray_setup.ini" "WebMux" "AutoUpdate" $TrayAutoUpdate
  WriteINIStr "$PLUGINSDIR\tray_setup.ini" "WebMux" "UpdateChannel" "$TrayUpdateChannel"
  WriteINIStr "$PLUGINSDIR\tray_setup.ini" "WebMux" "Forward" "$TrayForward"
  WriteINIStr "$PLUGINSDIR\tray_setup.ini" "WebMux" "NativeWebmux" "$TrayNativeWebmux"
  WriteINIStr "$PLUGINSDIR\tray_setup.ini" "WebMux" "NativeConfig" "$TrayNativeConfig"
  WriteINIStr "$PLUGINSDIR\tray_setup.ini" "WebMux" "NativeLogFile" "$TrayNativeLogFile"
  WriteINIStr "$PLUGINSDIR\tray_setup.ini" "WebMux" "Distro" "$TrayDistro"
  WriteINIStr "$PLUGINSDIR\tray_setup.ini" "WebMux" "WSLMode" "$TrayWSLMode"
  WriteINIStr "$PLUGINSDIR\tray_setup.ini" "WebMux" "WSLWebmux" "$TrayWSLWebmux"
  WriteINIStr "$PLUGINSDIR\tray_setup.ini" "WebMux" "WSLConfig" "$TrayWSLConfig"
  WriteINIStr "$PLUGINSDIR\tray_setup.ini" "WebMux" "WSLLogFile" "$TrayWSLLogFile"
FunctionEnd

Function writeStandaloneConfigINI
  Push "$PLUGINSDIR\setup.ini"
  Call initUnicodeINI
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "Listen" "$CfgListen"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "Token" "$CfgToken"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "ServiceName" "$GlobalServiceName"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "DefaultCwd" "$CfgDefaultCwd"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "StateDir" "$CfgStateDir"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "PTYBackend" "$CfgPTYBackend"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "ScrollbackBytes" "$CfgScrollbackBytes"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "HandoffTokenCap" "$CfgHandoffCap"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "IdleAfterSeconds" "$CfgIdleSeconds"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "PromptPatterns" "$CfgPromptPatterns"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "AllowedOrigins" "$CfgAllowedOrigins"
  !insertmacro WriteINIBool "$PLUGINSDIR\setup.ini" "WebMux" "AgentProtocol" $CfgAgentProtocol
  !insertmacro WriteINIBool "$PLUGINSDIR\setup.ini" "WebMux" "BellAttention" $CfgBellAttention
  !insertmacro WriteINIBool "$PLUGINSDIR\setup.ini" "WebMux" "ProgramStatus" $CfgProgramStatus
  !insertmacro WriteINIBool "$PLUGINSDIR\setup.ini" "WebMux" "AgentPretrust" $CfgAgentPretrust
  !insertmacro WriteINIBool "$PLUGINSDIR\setup.ini" "WebMux" "RequireSetupCode" $CfgRequireSetupCode
  !insertmacro WriteINIBool "$PLUGINSDIR\setup.ini" "WebMux" "MCPEnabled" $CfgMCPEnabled
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "TailscaleMode" "$CfgTSMode"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "TailscalePort" "$CfgTSPort"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "TailscaleProvider" "$CfgTSProvider"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "TailscaleCommand" "$CfgTSCommand"
  !insertmacro WriteINIBool "$PLUGINSDIR\setup.ini" "WebMux" "TunnelEnabled" $CfgTunnelEnabled
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "TunnelToken" "$CfgTunnelToken"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "TunnelHostname" "$CfgTunnelHostname"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "TunnelCloudflared" "$CfgTunnelCloudflared"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "TunnelDownloadMirrors" "$CfgTunnelMirrors"
  !insertmacro WriteINIBool "$PLUGINSDIR\setup.ini" "WebMux" "PushEnabled" $CfgPushEnabled
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "PushSubject" "$CfgPushSubject"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "PushTTLSeconds" "$CfgPushTTL"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "PushKinds" "$CfgPushKinds"
  !insertmacro WriteINIBool "$PLUGINSDIR\setup.ini" "WebMux" "PushIncludeTitle" $CfgPushIncludeTitle
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "VoiceCmd" "$CfgVoiceCmd"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "VoiceEnv" "$CfgVoiceEnv"
  !insertmacro WriteINIBool "$PLUGINSDIR\setup.ini" "WebMux" "P2PEnabled" $CfgP2PEnabled
  !insertmacro WriteINIBool "$PLUGINSDIR\setup.ini" "WebMux" "P2PPortMapping" $CfgP2PPortMapping
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "P2PSTUNServers" "$CfgP2PSTUN"
  !insertmacro WriteINIBool "$PLUGINSDIR\setup.ini" "WebMux" "RelayEnabled" $CfgRelayEnabled
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "RelayControlEndpoint" "$CfgRelayEndpoint"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "RelayControlAudience" "$CfgRelayAudience"
  !insertmacro WriteINIBool "$PLUGINSDIR\setup.ini" "WebMux" "PerfEnabled" $CfgPerfEnabled
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "PerfSlowMS" "$CfgPerfSlowMS"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "PerfSampleSeconds" "$CfgPerfSampleSec"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "PerfMaxBytesMB" "$CfgPerfMaxMB"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "PerfRetentionDays" "$CfgPerfRetainDays"
  !insertmacro WriteINIBool "$PLUGINSDIR\setup.ini" "WebMux" "PerfFlightRecorder" $CfgPerfFlightRec
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "PerfSpikeMS" "$CfgPerfSpikeMS"
FunctionEnd

; ============================================================================
; Mode 1 Page 1: standalone-user Basic & Tray Settings
; ============================================================================
Function userBasicPage
  ${If} $InstallMode != "standalone-user"
    Abort
  ${EndIf}
  Call loadPrevConfig

  !insertmacro MUI_HEADER_TEXT "单机用户安装设置（1/2：常规与托盘）" "配置开机自启、防火墙与托盘运行策略（tray.json）。"
  nsDialogs::Create 1018
  Pop $0
  ${If} $0 == error
    Abort
  ${EndIf}

  ${NSD_CreateCheckbox} 0u 0u 148u 11u "登录 Windows 时自动启动托盘"
  Pop $AutostartBox
  ${NSD_SetState} $AutostartBox $Autostart

  ${NSD_CreateCheckbox} 152u 0u 148u 11u "添加局域网转发防火墙规则"
  Pop $FirewallBox
  ${NSD_SetState} $FirewallBox $Firewall

  ${NSD_CreateCheckbox} 0u 15u 100u 11u "启动时拉起服务端"
  Pop $ChkTrayStart
  ${NSD_SetState} $ChkTrayStart $TrayStartWebMux

  ${NSD_CreateCheckbox} 102u 15u 96u 11u "异常退出自动重启"
  Pop $ChkTrayRestart
  ${NSD_SetState} $ChkTrayRestart $TrayAutoRestart

  ${NSD_CreateCheckbox} 202u 15u 98u 11u "自动检查版本更新"
  Pop $ChkTrayUpdate
  ${NSD_SetState} $ChkTrayUpdate $TrayAutoUpdate

  ${NSD_CreateLabel} 0u 33u 48u 10u "运行后端："
  Pop $0
  ${NSD_CreateDropList} 50u 31u 102u 60u ""
  Pop $CmbTrayBackend
  ${NSD_CB_AddString} $CmbTrayBackend "auto（优先 Windows 原生）"
  ${NSD_CB_AddString} $CmbTrayBackend "windows（仅原生）"
  ${NSD_CB_AddString} $CmbTrayBackend "wsl（仅 WSL）"
  ${If} $TrayBackend == "windows"
    ${NSD_CB_SetSelectionIndex} $CmbTrayBackend 1
  ${ElseIf} $TrayBackend == "wsl"
    ${NSD_CB_SetSelectionIndex} $CmbTrayBackend 2
  ${Else}
    ${NSD_CB_SetSelectionIndex} $CmbTrayBackend 0
  ${EndIf}

  ${NSD_CreateLabel} 160u 33u 46u 10u "更新通道："
  Pop $0
  ${NSD_CreateDropList} 208u 31u 90u 60u ""
  Pop $CmbTrayChannel
  ${NSD_CB_AddString} $CmbTrayChannel "stable（稳定版）"
  ${NSD_CB_AddString} $CmbTrayChannel "dev（开发版）"
  ${If} $TrayUpdateChannel == "dev"
    ${NSD_CB_SetSelectionIndex} $CmbTrayChannel 1
  ${Else}
    ${NSD_CB_SetSelectionIndex} $CmbTrayChannel 0
  ${EndIf}

  ${NSD_CreateLabel} 0u 51u 84u 10u "转发监听 IP（可选）："
  Pop $0
  ${NSD_CreateText} 86u 49u 212u 12u "$TrayForward"
  Pop $TxtTrayForward

  ${NSD_CreateLabel} 0u 64u 100% 20u "提示：转发监听 IP 可填写本机局域网网卡 IP（多个用逗号分隔），留空则仅本机回环访问；之后也可在托盘菜单一键切换。"
  Pop $0

  ${NSD_CreateHLine} 0u 88u 100% 1u ""
  Pop $0
  ${NSD_CreateCheckbox} 0u 94u 100% 12u "同时自定义本地服务端高级设置（config.toml，可选）"
  Pop $ChkUserEditServer
  ${NSD_SetState} $ChkUserEditServer $UserEditServerCfg
  ${NSD_CreateLabel} 14u 108u -14u 24u "保持未勾选即可使用默认服务端配置并在网页「设置」中随时调整；勾选后将在下一步之后展示完整的 config.toml 配置页。"
  Pop $0

  nsDialogs::Show
FunctionEnd

Function userBasicLeave
  ${NSD_GetState} $AutostartBox $Autostart
  ${NSD_GetState} $FirewallBox $Firewall
  ${NSD_GetState} $ChkTrayStart $TrayStartWebMux
  ${NSD_GetState} $ChkTrayRestart $TrayAutoRestart
  ${NSD_GetState} $ChkTrayUpdate $TrayAutoUpdate
  ${NSD_GetText} $TxtTrayForward $TrayForward
  ${NSD_GetState} $ChkUserEditServer $UserEditServerCfg

  ${NSD_CB_GetSelectionIndex} $CmbTrayBackend $0
  ${If} $0 == 1
    StrCpy $TrayBackend "windows"
  ${ElseIf} $0 == 2
    StrCpy $TrayBackend "wsl"
  ${Else}
    StrCpy $TrayBackend "auto"
  ${EndIf}

  ${NSD_CB_GetSelectionIndex} $CmbTrayChannel $0
  ${If} $0 == 1
    StrCpy $TrayUpdateChannel "dev"
  ${Else}
    StrCpy $TrayUpdateChannel "stable"
  ${EndIf}
FunctionEnd

; ============================================================================
; Mode 1 Page 2: standalone-user Advanced Tray & WSL Paths (Skippable)
; ============================================================================
Function userTrayAdvPage
  ${If} $InstallMode != "standalone-user"
    Abort
  ${EndIf}

  !insertmacro MUI_HEADER_TEXT "单机用户安装设置（2/2：托盘与 WSL 高级选项）" "高级选项：保持默认或留空可直接点击「下一步」跳过。"
  nsDialogs::Create 1018
  Pop $0
  ${If} $0 == error
    Abort
  ${EndIf}

  ${NSD_CreateLabel} 0u 0u 100% 11u "提示：以下均为 tray.json 高级路径覆盖项，普通用户保持默认直接点击「下一步」即可跳过。"
  Pop $0

  ${NSD_CreateLabel} 0u 16u 66u 10u "原生程序路径："
  Pop $0
  ${NSD_CreateText} 68u 14u 210u 12u "$TrayNativeWebmux"
  Pop $TxtTrayNativeExe
  ${NSD_CreateButton} 280u 14u 18u 12u "..."
  Pop $BtnTrayNativeExe
  ${NSD_OnClick} $BtnTrayNativeExe onBrowseStandaloneClick

  ${NSD_CreateLabel} 0u 32u 66u 10u "原生配置文件："
  Pop $0
  ${NSD_CreateText} 68u 30u 210u 12u "$TrayNativeConfig"
  Pop $TxtTrayNativeCfg
  ${NSD_CreateButton} 280u 30u 18u 12u "..."
  Pop $BtnTrayNativeCfg
  ${NSD_OnClick} $BtnTrayNativeCfg onBrowseStandaloneClick

  ${NSD_CreateLabel} 0u 48u 66u 10u "原生日志文件："
  Pop $0
  ${NSD_CreateText} 68u 46u 210u 12u "$TrayNativeLogFile"
  Pop $TxtTrayNativeLog
  ${NSD_CreateButton} 280u 46u 18u 12u "..."
  Pop $BtnTrayNativeLog
  ${NSD_OnClick} $BtnTrayNativeLog onBrowseStandaloneClick

  ${NSD_CreateHLine} 0u 63u 100% 1u ""
  Pop $0

  ${NSD_CreateLabel} 0u 69u 66u 10u "WSL 发行版名："
  Pop $0
  ${NSD_CreateText} 68u 67u 88u 12u "$TrayDistro"
  Pop $TxtTrayDistro

  ${NSD_CreateLabel} 162u 69u 50u 10u "WSL 模式："
  Pop $0
  ${NSD_CreateDropList} 214u 67u 84u 60u ""
  Pop $CmbTrayWSLMode
  ${NSD_CB_AddString} $CmbTrayWSLMode "auto（自动）"
  ${NSD_CB_AddString} $CmbTrayWSLMode "tray（托盘拉起）"
  ${NSD_CB_AddString} $CmbTrayWSLMode "systemd（服务）"
  ${If} $TrayWSLMode == "tray"
    ${NSD_CB_SetSelectionIndex} $CmbTrayWSLMode 1
  ${ElseIf} $TrayWSLMode == "systemd"
    ${NSD_CB_SetSelectionIndex} $CmbTrayWSLMode 2
  ${Else}
    ${NSD_CB_SetSelectionIndex} $CmbTrayWSLMode 0
  ${EndIf}

  ${NSD_CreateLabel} 0u 86u 66u 10u "WSL 程序路径："
  Pop $0
  ${NSD_CreateText} 68u 84u 230u 12u "$TrayWSLWebmux"
  Pop $TxtTrayWSLWebmux

  ${NSD_CreateLabel} 0u 102u 66u 10u "WSL 配置文件："
  Pop $0
  ${NSD_CreateText} 68u 100u 230u 12u "$TrayWSLConfig"
  Pop $TxtTrayWSLConfig

  ${NSD_CreateLabel} 0u 118u 66u 10u "WSL 日志文件："
  Pop $0
  ${NSD_CreateText} 68u 116u 230u 12u "$TrayWSLLogFile"
  Pop $TxtTrayWSLLog

  nsDialogs::Show
FunctionEnd

Function userTrayAdvLeave
  ${NSD_GetText} $TxtTrayNativeExe $TrayNativeWebmux
  ${NSD_GetText} $TxtTrayNativeCfg $TrayNativeConfig
  ${NSD_GetText} $TxtTrayNativeLog $TrayNativeLogFile
  ${NSD_GetText} $TxtTrayDistro $TrayDistro
  ${NSD_GetText} $TxtTrayWSLWebmux $TrayWSLWebmux
  ${NSD_GetText} $TxtTrayWSLConfig $TrayWSLConfig
  ${NSD_GetText} $TxtTrayWSLLog $TrayWSLLogFile

  ${NSD_CB_GetSelectionIndex} $CmbTrayWSLMode $0
  ${If} $0 == 1
    StrCpy $TrayWSLMode "tray"
  ${ElseIf} $0 == 2
    StrCpy $TrayWSLMode "systemd"
  ${Else}
    StrCpy $TrayWSLMode "auto"
  ${EndIf}

  ${If} $TrayWSLWebmux == ""
    StrCpy $TrayWSLWebmux "~/.local/bin/webmux"
  ${EndIf}
  ${If} $TrayWSLLogFile == ""
    StrCpy $TrayWSLLogFile "~/.local/state/webmux/webmux.log"
  ${EndIf}
  ${If} $TrayNativeConfig != ""
    StrCpy $UserServerConfigPath "$TrayNativeConfig"
  ${Else}
    StrCpy $UserServerConfigPath "$PROFILE\.config\webmux\config.toml"
  ${EndIf}
FunctionEnd

; ============================================================================
; Standalone Server Config Page 1/3: Core & Service Settings (config.toml)
; Shown for standalone-global ALWAYS, and standalone-user when opted in.
; ============================================================================
Function shouldShowStandaloneServerPages
  ${If} $InstallMode == "standalone-global"
    Push "1"
    Return
  ${EndIf}
  ${If} $InstallMode == "standalone-user"
  ${AndIf} $UserEditServerCfg == ${BST_CHECKED}
    Push "1"
    Return
  ${EndIf}
  Push "0"
FunctionEnd

Function standaloneCorePage
  Call shouldShowStandaloneServerPages
  Pop $0
  ${If} $0 != "1"
    Abort
  ${EndIf}
  Call loadPrevConfig

  ${If} $InstallMode == "standalone-global"
    !insertmacro MUI_HEADER_TEXT "单机全局服务设置（1/3：服务与核心参数）" "设置 Windows 系统服务、监听地址与终端基础参数（config.toml）。"
  ${Else}
    !insertmacro MUI_HEADER_TEXT "本地服务端配置（1/3：核心参数）" "配置 config.toml 核心参数；不确定时保持默认点击「下一步」。"
  ${EndIf}

  nsDialogs::Create 1018
  Pop $0
  ${If} $0 == error
    Abort
  ${EndIf}

  ${NSD_CreateLabel} 0u 2u 48u 10u "监听地址："
  Pop $0
  ${NSD_CreateText} 50u 0u 96u 12u "$CfgListen"
  Pop $TxtCfgListen

  ${NSD_CreateLabel} 150u 2u 48u 10u "固定 Token："
  Pop $0
  ${NSD_CreateText} 200u 0u 98u 12u "$CfgToken"
  Pop $TxtCfgToken

  ${NSD_CreateLabel} 0u 18u 48u 10u "配置文件："
  Pop $0
  ${If} $InstallMode == "standalone-global"
    ${NSD_CreateText} 50u 16u 228u 12u "$GlobalConfigPath"
  ${Else}
    ${NSD_CreateText} 50u 16u 228u 12u "$UserServerConfigPath"
  ${EndIf}
  Pop $TxtCfgPath
  ${NSD_CreateButton} 280u 16u 18u 12u "..."
  Pop $BtnCfgPath
  ${NSD_OnClick} $BtnCfgPath onBrowseStandaloneClick

  ${NSD_CreateLabel} 0u 34u 48u 10u "默认目录："
  Pop $0
  ${NSD_CreateText} 50u 32u 96u 12u "$CfgDefaultCwd"
  Pop $TxtCfgDefaultCwd

  ${NSD_CreateLabel} 150u 34u 48u 10u "状态目录："
  Pop $0
  ${NSD_CreateText} 200u 32u 98u 12u "$CfgStateDir"
  Pop $TxtCfgStateDir

  ${NSD_CreateLabel} 0u 50u 48u 10u "PTY 后端："
  Pop $0
  ${NSD_CreateDropList} 50u 48u 96u 60u ""
  Pop $CmbCfgPTY
  ${NSD_CB_AddString} $CmbCfgPTY "inproc（进程内）"
  ${NSD_CB_AddString} $CmbCfgPTY "sidecar（独立子进程）"
  ${If} $CfgPTYBackend == "sidecar"
    ${NSD_CB_SetSelectionIndex} $CmbCfgPTY 1
  ${Else}
    ${NSD_CB_SetSelectionIndex} $CmbCfgPTY 0
  ${EndIf}

  ${NSD_CreateLabel} 150u 50u 48u 10u "回滚字节："
  Pop $0
  ${NSD_CreateText} 200u 48u 98u 12u "$CfgScrollbackBytes"
  Pop $TxtCfgScrollback

  ${NSD_CreateLabel} 0u 66u 48u 10u "上下文上限："
  Pop $0
  ${NSD_CreateText} 50u 64u 96u 12u "$CfgHandoffCap"
  Pop $TxtCfgHandoff

  ${NSD_CreateLabel} 150u 66u 48u 10u "空闲秒数："
  Pop $0
  ${NSD_CreateText} 200u 64u 98u 12u "$CfgIdleSeconds"
  Pop $TxtCfgIdle

  ${If} $InstallMode == "standalone-global"
    ${NSD_CreateLabel} 0u 82u 48u 10u "服务名称："
    Pop $0
    ${NSD_CreateText} 50u 80u 96u 12u "$GlobalServiceName"
    Pop $TxtCfgService

    ${NSD_CreateCheckbox} 150u 81u 148u 11u "放行局域网 Windows 防火墙"
    Pop $ChkCfgFirewall
    ${NSD_SetState} $ChkCfgFirewall $GlobalFirewall
  ${EndIf}

  ${NSD_CreateCheckbox} 0u 98u 148u 11u "强制首次配对码 (require_setup_code)"
  Pop $ChkCfgSetupCode
  ${NSD_SetState} $ChkCfgSetupCode $CfgRequireSetupCode

  ${NSD_CreateCheckbox} 150u 98u 148u 11u "启用 /mcp 接口（需填固定 Token）"
  Pop $ChkCfgMCP
  ${NSD_SetState} $ChkCfgMCP $CfgMCPEnabled

  ${NSD_CreateLabel} 0u 114u 100% 22u "提示：固定 Token 与状态目录留空时自动使用安全默认值；后两页为公网隧道、推送、P2P 与性能高级项，可直接跳过。"
  Pop $0

  nsDialogs::Show
FunctionEnd

Function standaloneCoreLeave
  ${NSD_GetText} $TxtCfgListen $CfgListen
  ${NSD_GetText} $TxtCfgToken $CfgToken
  ${NSD_GetText} $TxtCfgDefaultCwd $CfgDefaultCwd
  ${NSD_GetText} $TxtCfgStateDir $CfgStateDir
  ${NSD_GetText} $TxtCfgScrollback $CfgScrollbackBytes
  ${NSD_GetText} $TxtCfgHandoff $CfgHandoffCap
  ${NSD_GetText} $TxtCfgIdle $CfgIdleSeconds
  ${NSD_GetState} $ChkCfgSetupCode $CfgRequireSetupCode
  ${NSD_GetState} $ChkCfgMCP $CfgMCPEnabled

  ${NSD_CB_GetSelectionIndex} $CmbCfgPTY $0
  ${If} $0 == 1
    StrCpy $CfgPTYBackend "sidecar"
  ${Else}
    StrCpy $CfgPTYBackend "inproc"
  ${EndIf}

  ${If} $InstallMode == "standalone-global"
    ${NSD_GetText} $TxtCfgPath $GlobalConfigPath
    ${NSD_GetText} $TxtCfgService $GlobalServiceName
    ${NSD_GetState} $ChkCfgFirewall $GlobalFirewall
    ${If} $GlobalConfigPath == ""
      MessageBox MB_OK|MB_ICONEXCLAMATION "请填写配置文件路径。"
      Abort
    ${EndIf}
    ${If} $GlobalServiceName == ""
      MessageBox MB_OK|MB_ICONEXCLAMATION "请填写 Windows 服务名称。"
      Abort
    ${EndIf}
  ${Else}
    ${NSD_GetText} $TxtCfgPath $UserServerConfigPath
    ${If} $UserServerConfigPath == ""
      MessageBox MB_OK|MB_ICONEXCLAMATION "请填写配置文件路径。"
      Abort
    ${EndIf}
  ${EndIf}

  ${If} $CfgListen == ""
    MessageBox MB_OK|MB_ICONEXCLAMATION "请填写监听地址（例如 127.0.0.1:7681）。"
    Abort
  ${EndIf}
  ${If} $CfgMCPEnabled == ${BST_CHECKED}
  ${AndIf} $CfgToken == ""
    MessageBox MB_OK|MB_ICONEXCLAMATION "启用 /mcp 接口时必须填写非空固定 Token。"
    Abort
  ${EndIf}
FunctionEnd

; ============================================================================
; Standalone Server Config Page 2/3: Remote Access & Web Push (Skippable)
; ============================================================================
Function standaloneAccessAdvPage
  Call shouldShowStandaloneServerPages
  Pop $0
  ${If} $0 != "1"
    Abort
  ${EndIf}

  !insertmacro MUI_HEADER_TEXT "服务端高级设置（2/3：远程访问与 Web Push）" "高级选项：保持默认可直接点击「下一步」跳过（安装后也可在网页设置中配置）。"
  nsDialogs::Create 1018
  Pop $0
  ${If} $0 == error
    Abort
  ${EndIf}

  ${NSD_CreateLabel} 0u 0u 100% 10u "提示：本页为公网/跨域/Tailscale/Cloudflare 隧道与推送高级项，无需配置可直接下一步跳过。"
  Pop $0

  ${NSD_CreateLabel} 0u 14u 56u 10u "允许跨域源："
  Pop $0
  ${NSD_CreateText} 58u 12u 240u 12u "$CfgAllowedOrigins"
  Pop $TxtCfgOrigins

  ${NSD_CreateLabel} 0u 29u 56u 10u "Tailscale："
  Pop $0
  ${NSD_CreateDropList} 58u 27u 58u 60u ""
  Pop $CmbCfgTSMode
  ${NSD_CB_AddString} $CmbCfgTSMode "off"
  ${NSD_CB_AddString} $CmbCfgTSMode "serve"
  ${NSD_CB_AddString} $CmbCfgTSMode "funnel"
  ${If} $CfgTSMode == "serve"
    ${NSD_CB_SetSelectionIndex} $CmbCfgTSMode 1
  ${ElseIf} $CfgTSMode == "funnel"
    ${NSD_CB_SetSelectionIndex} $CmbCfgTSMode 2
  ${Else}
    ${NSD_CB_SetSelectionIndex} $CmbCfgTSMode 0
  ${EndIf}

  ${NSD_CreateLabel} 120u 29u 24u 10u "端口："
  Pop $0
  ${NSD_CreateText} 145u 27u 34u 12u "$CfgTSPort"
  Pop $TxtCfgTSPort

  ${NSD_CreateDropList} 183u 27u 50u 60u ""
  Pop $CmbCfgTSProvider
  ${NSD_CB_AddString} $CmbCfgTSProvider "auto"
  ${NSD_CB_AddString} $CmbCfgTSProvider "windows"
  ${NSD_CB_AddString} $CmbCfgTSProvider "linux"
  ${If} $CfgTSProvider == "windows"
    ${NSD_CB_SetSelectionIndex} $CmbCfgTSProvider 1
  ${ElseIf} $CfgTSProvider == "linux"
    ${NSD_CB_SetSelectionIndex} $CmbCfgTSProvider 2
  ${Else}
    ${NSD_CB_SetSelectionIndex} $CmbCfgTSProvider 0
  ${EndIf}

  ${NSD_CreateText} 236u 27u 62u 12u "$CfgTSCommand"
  Pop $TxtCfgTSCmd

  ${NSD_CreateCheckbox} 0u 43u 86u 11u "启用 CF Tunnel"
  Pop $ChkCfgTunnelOn
  ${NSD_SetState} $ChkCfgTunnelOn $CfgTunnelEnabled

  ${NSD_CreateLabel} 88u 44u 26u 10u "域名："
  Pop $0
  ${NSD_CreateText} 115u 42u 82u 12u "$CfgTunnelHostname"
  Pop $TxtCfgTunnelHost

  ${NSD_CreateLabel} 200u 44u 26u 10u "凭据："
  Pop $0
  ${NSD_CreateText} 227u 42u 71u 12u "$CfgTunnelToken"
  Pop $TxtCfgTunnelToken

  ${NSD_CreateLabel} 0u 59u 56u 10u "cloudflared："
  Pop $0
  ${NSD_CreateText} 58u 57u 100u 12u "$CfgTunnelCloudflared"
  Pop $TxtCfgTunnelBin
  ${NSD_CreateButton} 160u 57u 16u 12u ".."
  Pop $BtnCfgTunnelBin
  ${NSD_OnClick} $BtnCfgTunnelBin onBrowseStandaloneClick

  ${NSD_CreateLabel} 180u 59u 38u 10u "下载镜像："
  Pop $0
  ${NSD_CreateText} 220u 57u 78u 12u "$CfgTunnelMirrors"
  Pop $TxtCfgTunnelMirrors

  ${NSD_CreateHLine} 0u 73u 100% 1u ""
  Pop $0

  ${NSD_CreateCheckbox} 0u 78u 92u 11u "启用 Web Push"
  Pop $ChkCfgPushOn
  ${NSD_SetState} $ChkCfgPushOn $CfgPushEnabled

  ${NSD_CreateCheckbox} 96u 78u 104u 11u "推送通知附带会话标题"
  Pop $ChkCfgPushTitle
  ${NSD_SetState} $ChkCfgPushTitle $CfgPushIncludeTitle

  ${NSD_CreateLabel} 204u 79u 38u 10u "TTL(秒)："
  Pop $0
  ${NSD_CreateText} 244u 77u 54u 12u "$CfgPushTTL"
  Pop $TxtCfgPushTTL

  ${NSD_CreateLabel} 0u 95u 56u 10u "Push Subject:"
  Pop $0
  ${NSD_CreateText} 58u 93u 240u 12u "$CfgPushSubject"
  Pop $TxtCfgPushSubj

  ${NSD_CreateLabel} 0u 111u 56u 10u "推送事件："
  Pop $0
  ${NSD_CreateText} 58u 109u 240u 12u "$CfgPushKinds"
  Pop $TxtCfgPushKinds

  nsDialogs::Show
FunctionEnd

Function standaloneAccessAdvLeave
  ${NSD_GetText} $TxtCfgOrigins $CfgAllowedOrigins
  ${NSD_GetText} $TxtCfgTSPort $CfgTSPort
  ${NSD_GetText} $TxtCfgTSCmd $CfgTSCommand
  ${NSD_GetState} $ChkCfgTunnelOn $CfgTunnelEnabled
  ${NSD_GetText} $TxtCfgTunnelHost $CfgTunnelHostname
  ${NSD_GetText} $TxtCfgTunnelToken $CfgTunnelToken
  ${NSD_GetText} $TxtCfgTunnelBin $CfgTunnelCloudflared
  ${NSD_GetText} $TxtCfgTunnelMirrors $CfgTunnelMirrors
  ${NSD_GetState} $ChkCfgPushOn $CfgPushEnabled
  ${NSD_GetState} $ChkCfgPushTitle $CfgPushIncludeTitle
  ${NSD_GetText} $TxtCfgPushTTL $CfgPushTTL
  ${NSD_GetText} $TxtCfgPushSubj $CfgPushSubject
  ${NSD_GetText} $TxtCfgPushKinds $CfgPushKinds

  ${NSD_CB_GetSelectionIndex} $CmbCfgTSMode $0
  ${If} $0 == 1
    StrCpy $CfgTSMode "serve"
  ${ElseIf} $0 == 2
    StrCpy $CfgTSMode "funnel"
  ${Else}
    StrCpy $CfgTSMode "off"
  ${EndIf}

  ${NSD_CB_GetSelectionIndex} $CmbCfgTSProvider $0
  ${If} $0 == 1
    StrCpy $CfgTSProvider "windows"
  ${ElseIf} $0 == 2
    StrCpy $CfgTSProvider "linux"
  ${Else}
    StrCpy $CfgTSProvider "auto"
  ${EndIf}

  ${If} $CfgTunnelEnabled == ${BST_CHECKED}
  ${AndIf} $CfgTunnelToken != ""
  ${AndIf} $CfgTunnelHostname == ""
    MessageBox MB_OK|MB_ICONEXCLAMATION "填写 Cloudflare Tunnel 凭据（Named Tunnel）时需同时填写域名。"
    Abort
  ${EndIf}
FunctionEnd

; ============================================================================
; Standalone Server Config Page 3/3: Protocol, P2P, Relay, Voice & Perf (Skippable)
; ============================================================================
Function standaloneRuntimeAdvPage
  Call shouldShowStandaloneServerPages
  Pop $0
  ${If} $0 != "1"
    Abort
  ${EndIf}

  !insertmacro MUI_HEADER_TEXT "服务端高级设置（3/3：终端协议、P2P、中继与诊断）" "高级选项：保持默认可直接点击「下一步」跳过并进入安装位置选择。"
  nsDialogs::Create 1018
  Pop $0
  ${If} $0 == error
    Abort
  ${EndIf}

  ${NSD_CreateLabel} 0u 0u 100% 10u "提示：本页覆盖终端协议、WebRTC P2P、Relay、语音识别与性能诊断高级项，可直接下一步跳过。"
  Pop $0

  ${NSD_CreateCheckbox} 0u 13u 72u 11u "Agent 协议"
  Pop $ChkCfgAgentProto
  ${NSD_SetState} $ChkCfgAgentProto $CfgAgentProtocol

  ${NSD_CreateCheckbox} 74u 13u 70u 11u "响铃提醒"
  Pop $ChkCfgBell
  ${NSD_SetState} $ChkCfgBell $CfgBellAttention

  ${NSD_CreateCheckbox} 146u 13u 76u 11u "OSC 7501 状态"
  Pop $ChkCfgProgStatus
  ${NSD_SetState} $ChkCfgProgStatus $CfgProgramStatus

  ${NSD_CreateCheckbox} 224u 13u 74u 11u "本地预信任"
  Pop $ChkCfgPretrust
  ${NSD_SetState} $ChkCfgPretrust $CfgAgentPretrust

  ${NSD_CreateLabel} 0u 28u 54u 10u "提示符正则："
  Pop $0
  ${NSD_CreateText} 56u 26u 242u 12u "$CfgPromptPatterns"
  Pop $TxtCfgPrompts

  ${NSD_CreateCheckbox} 0u 42u 72u 11u "启用 P2P"
  Pop $ChkCfgP2POn
  ${NSD_SetState} $ChkCfgP2POn $CfgP2PEnabled

  ${NSD_CreateCheckbox} 74u 42u 74u 11u "UPnP 映射"
  Pop $ChkCfgP2PMap
  ${NSD_SetState} $ChkCfgP2PMap $CfgP2PPortMapping

  ${NSD_CreateLabel} 150u 43u 30u 10u "STUN:"
  Pop $0
  ${NSD_CreateText} 182u 41u 116u 12u "$CfgP2PSTUN"
  Pop $TxtCfgP2PSTUN

  ${NSD_CreateCheckbox} 0u 57u 62u 11u "启用 Relay"
  Pop $ChkCfgRelayOn
  ${NSD_SetState} $ChkCfgRelayOn $CfgRelayEnabled

  ${NSD_CreateText} 64u 56u 136u 12u "$CfgRelayEndpoint"
  Pop $TxtCfgRelayEndp

  ${NSD_CreateLabel} 204u 58u 24u 10u "Aud:"
  Pop $0
  ${NSD_CreateText} 228u 56u 70u 12u "$CfgRelayAudience"
  Pop $TxtCfgRelayAud

  ${NSD_CreateLabel} 0u 73u 54u 10u "语音命令："
  Pop $0
  ${NSD_CreateText} 56u 71u 118u 12u "$CfgVoiceCmd"
  Pop $TxtCfgVoiceCmd

  ${NSD_CreateLabel} 178u 73u 42u 10u "语音环境："
  Pop $0
  ${NSD_CreateText} 222u 71u 76u 12u "$CfgVoiceEnv"
  Pop $TxtCfgVoiceEnv

  ${NSD_CreateHLine} 0u 87u 100% 1u ""
  Pop $0

  ${NSD_CreateCheckbox} 0u 92u 88u 11u "启用性能采样 [perf]"
  Pop $ChkCfgPerfOn
  ${NSD_SetState} $ChkCfgPerfOn $CfgPerfEnabled

  ${NSD_CreateCheckbox} 92u 92u 96u 11u "启用 FlightRecorder"
  Pop $ChkCfgPerfFlight
  ${NSD_SetState} $ChkCfgPerfFlight $CfgPerfFlightRec

  ${NSD_CreateLabel} 192u 93u 52u 10u "尖峰阈值ms:"
  Pop $0
  ${NSD_CreateText} 246u 91u 52u 12u "$CfgPerfSpikeMS"
  Pop $TxtCfgPerfSpike

  ${NSD_CreateLabel} 0u 109u 42u 10u "慢操作ms:"
  Pop $0
  ${NSD_CreateText} 44u 107u 34u 12u "$CfgPerfSlowMS"
  Pop $TxtCfgPerfSlow

  ${NSD_CreateLabel} 82u 109u 38u 10u "采样(秒):"
  Pop $0
  ${NSD_CreateText} 122u 107u 30u 12u "$CfgPerfSampleSec"
  Pop $TxtCfgPerfSample

  ${NSD_CreateLabel} 156u 109u 38u 10u "上限MB:"
  Pop $0
  ${NSD_CreateText} 196u 107u 30u 12u "$CfgPerfMaxMB"
  Pop $TxtCfgPerfMaxMB

  ${NSD_CreateLabel} 230u 109u 38u 10u "保留(天):"
  Pop $0
  ${NSD_CreateText} 270u 107u 28u 12u "$CfgPerfRetainDays"
  Pop $TxtCfgPerfRetain

  nsDialogs::Show
FunctionEnd

Function standaloneRuntimeAdvLeave
  ${NSD_GetState} $ChkCfgAgentProto $CfgAgentProtocol
  ${NSD_GetState} $ChkCfgBell $CfgBellAttention
  ${NSD_GetState} $ChkCfgProgStatus $CfgProgramStatus
  ${NSD_GetState} $ChkCfgPretrust $CfgAgentPretrust
  ${NSD_GetText} $TxtCfgPrompts $CfgPromptPatterns
  ${NSD_GetState} $ChkCfgP2POn $CfgP2PEnabled
  ${NSD_GetState} $ChkCfgP2PMap $CfgP2PPortMapping
  ${NSD_GetText} $TxtCfgP2PSTUN $CfgP2PSTUN
  ${NSD_GetState} $ChkCfgRelayOn $CfgRelayEnabled
  ${NSD_GetText} $TxtCfgRelayEndp $CfgRelayEndpoint
  ${NSD_GetText} $TxtCfgRelayAud $CfgRelayAudience
  ${NSD_GetText} $TxtCfgVoiceCmd $CfgVoiceCmd
  ${NSD_GetText} $TxtCfgVoiceEnv $CfgVoiceEnv
  ${NSD_GetState} $ChkCfgPerfOn $CfgPerfEnabled
  ${NSD_GetState} $ChkCfgPerfFlight $CfgPerfFlightRec
  ${NSD_GetText} $TxtCfgPerfSpike $CfgPerfSpikeMS
  ${NSD_GetText} $TxtCfgPerfSlow $CfgPerfSlowMS
  ${NSD_GetText} $TxtCfgPerfSample $CfgPerfSampleSec
  ${NSD_GetText} $TxtCfgPerfMaxMB $CfgPerfMaxMB
  ${NSD_GetText} $TxtCfgPerfRetain $CfgPerfRetainDays
FunctionEnd

Function onBrowseStandaloneClick
  Pop $0
  ${If} $0 == $BtnTrayNativeExe
    ${NSD_GetText} $TxtTrayNativeExe $1
    nsDialogs::SelectFileDialog open "$1" "可执行文件 (*.exe)|*.exe|所有文件 (*.*)|*.*"
    Pop $2
    ${If} $2 != ""
      ${NSD_SetText} $TxtTrayNativeExe "$2"
    ${EndIf}
  ${ElseIf} $0 == $BtnTrayNativeCfg
    ${NSD_GetText} $TxtTrayNativeCfg $1
    nsDialogs::SelectFileDialog save "$1" "TOML 配置文件 (*.toml)|*.toml|所有文件 (*.*)|*.*"
    Pop $2
    ${If} $2 != ""
      ${NSD_SetText} $TxtTrayNativeCfg "$2"
    ${EndIf}
  ${ElseIf} $0 == $BtnTrayNativeLog
    ${NSD_GetText} $TxtTrayNativeLog $1
    nsDialogs::SelectFileDialog save "$1" "日志文件 (*.log)|*.log|所有文件 (*.*)|*.*"
    Pop $2
    ${If} $2 != ""
      ${NSD_SetText} $TxtTrayNativeLog "$2"
    ${EndIf}
  ${ElseIf} $0 == $BtnCfgPath
    ${NSD_GetText} $TxtCfgPath $1
    nsDialogs::SelectFileDialog save "$1" "TOML 配置文件 (*.toml)|*.toml|所有文件 (*.*)|*.*"
    Pop $2
    ${If} $2 != ""
      ${NSD_SetText} $TxtCfgPath "$2"
    ${EndIf}
  ${ElseIf} $0 == $BtnCfgTunnelBin
    ${NSD_GetText} $TxtCfgTunnelBin $1
    nsDialogs::SelectFileDialog open "$1" "cloudflared 可执行文件 (*.exe)|*.exe|所有文件 (*.*)|*.*"
    Pop $2
    ${If} $2 != ""
      ${NSD_SetText} $TxtCfgTunnelBin "$2"
    ${EndIf}
  ${EndIf}
FunctionEnd
