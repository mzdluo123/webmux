; Cluster Node (node.json) and Cluster Controller (cluster.json) wizard pages
; for deploy/windows/webmux.nsi.

; ---- cluster shared skip state ----
Var SkipClusterConfig

; ---- cluster-node state & controls ----
Var NodeRunMode             ; multi-user (default) | single-user
Var NodeID
Var NodeServiceName
Var NodeConfigPath
Var NodeControllerOrigin
Var NodeBasePath
Var NodeDialAddress
Var NodeServerName
Var NodeAuthMode            ; mtls | bearer | both
Var NodeTLSCert
Var NodeTLSKey
Var NodeCAFile
Var NodeCredFile
Var NodeFailoverOrigin
Var NodeFailoverBasePath
Var NodeFailoverDial
Var NodeFailoverServerName
Var NodeFailoverCAFile
Var NodeFailoverAuth        ; none | mtls | bearer
Var NodeFailoverAuthPath    ; bearer credential_file or mtls tls_cert
Var NodeFailoverTLSKey      ; mtls tls_key
Var NodeStrategy            ; failover | all
Var NodeGrant
Var NodeWorkerOrigin
Var NodeWorkerDir
Var NodeStateDir
Var NodeShell

Var ChkNodeSkip
Var RadioNodeMulti
Var RadioNodeSingle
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

Var TxtNodeGrant
Var TxtNodeServerName
Var TxtNodeWorkerOrigin
Var TxtNodeWorkerDir
Var BtnNodeWorkerDir
Var TxtNodeStateDir
Var TxtNodeShell
Var TxtNodeFailDial
Var TxtNodeFailSNI
Var TxtNodeFailCA
Var BtnNodeFailCA

; ---- cluster-controller state & controls ----
Var CtrlListen
Var CtrlListenTLS
Var CtrlTunnelListen
Var CtrlTunnelOrigin
Var CtrlTrustedProxies
Var CtrlTunnelCert
Var CtrlTunnelKey
Var CtrlConfigPath
Var CtrlServiceName
Var CtrlSiteOrigin
Var CtrlSiteBasePath
Var CtrlSiteProfile
Var CtrlSiteProvider
Var CtrlOIDCEnabled
Var CtrlOIDCIssuer
Var CtrlIssuerDial
Var CtrlOIDCClientID
Var CtrlOIDCSecretFile
Var CtrlResourceClaim
Var CtrlAdminClaim
Var CtrlStaticSubject
Var CtrlRuleAdmin
Var CtrlInitNodeSlug
Var CtrlInitNodePlatform    ; windows | linux
Var CtrlInitNodeMode        ; multi-user (default) | single-user
Var CtrlInitNodeGrant
Var CtrlInitNodeAuth        ; mtls | bearer | both
Var CtrlInitNodeAuthMode    ; any | all
Var CtrlInitNodeCertOrCA
Var CtrlInitNodeCredSHA
Var CtrlInitNodeDNSName
Var CtrlInitNodeResource
Var CtrlAssetsDir
Var CtrlLabelsFile
Var CtrlVaultKeyFile

Var ChkCtrlSkip
Var TxtCtrlListen
Var ChkCtrlListenTLS
Var TxtCtrlTunnelListen
Var TxtCtrlSiteOrigin
Var TxtCtrlSiteBase
Var TxtCtrlTunnelCert
Var BtnCtrlTunnelCert
Var TxtCtrlTunnelKey
Var BtnCtrlTunnelKey
Var TxtCtrlConfig
Var BtnCtrlConfig
Var TxtCtrlService

Var TxtCtrlNodeSlug
Var CmbCtrlNodePlat
Var CmbCtrlNodeMode
Var CmbCtrlNodeAuth
Var CmbCtrlNodeAuthMode
Var TxtCtrlNodeGrant
Var TxtCtrlNodeCertVal
Var BtnCtrlNodeCertVal
Var TxtCtrlNodeCredVal
Var ChkCtrlOIDC
Var TxtCtrlIssuer
Var TxtCtrlClientID
Var TxtCtrlSecretFile
Var BtnCtrlSecretFile
Var TxtCtrlResClaim
Var TxtCtrlAdminClaim
Var TxtCtrlStaticSub
Var TxtCtrlNodeRes

Var TxtCtrlTunnelOrigin
Var TxtCtrlProxies
Var TxtCtrlSiteProfile
Var TxtCtrlSiteProvider
Var TxtCtrlIssuerDial
Var TxtCtrlNodeDNS
Var ChkCtrlRuleAdmin
Var TxtCtrlAssets
Var TxtCtrlLabels
Var BtnCtrlLabels
Var TxtCtrlVaultKey
Var BtnCtrlVaultKey

Function initClusterDefaults
  StrCpy $SkipClusterConfig ${BST_UNCHECKED}

  StrCpy $NodeRunMode "multi-user"
  StrCpy $NodeID ""
  StrCpy $NodeServiceName "WebMuxNode"
  StrCpy $NodeConfigPath "$ProgramDataDir\WebMux\node.json"
  StrCpy $NodeControllerOrigin ""
  StrCpy $NodeBasePath "/webmux"
  StrCpy $NodeDialAddress ""
  StrCpy $NodeServerName ""
  StrCpy $NodeAuthMode "mtls"
  StrCpy $NodeTLSCert ""
  StrCpy $NodeTLSKey ""
  StrCpy $NodeCAFile ""
  StrCpy $NodeCredFile ""
  StrCpy $NodeFailoverOrigin ""
  StrCpy $NodeFailoverBasePath "/webmux"
  StrCpy $NodeFailoverDial ""
  StrCpy $NodeFailoverServerName ""
  StrCpy $NodeFailoverCAFile ""
  StrCpy $NodeFailoverAuth "none"
  StrCpy $NodeFailoverAuthPath ""
  StrCpy $NodeFailoverTLSKey ""
  StrCpy $NodeStrategy "failover"
  StrCpy $NodeGrant "workspace"
  StrCpy $NodeWorkerOrigin ""
  StrCpy $NodeWorkerDir ""
  StrCpy $NodeStateDir ""
  StrCpy $NodeShell ""

  StrCpy $CtrlListen "127.0.0.1:18277"
  StrCpy $CtrlListenTLS ${BST_UNCHECKED}
  StrCpy $CtrlTunnelListen "0.0.0.0:18463"
  StrCpy $CtrlTunnelOrigin ""
  StrCpy $CtrlTrustedProxies ""
  StrCpy $CtrlTunnelCert ""
  StrCpy $CtrlTunnelKey ""
  StrCpy $CtrlConfigPath "$ProgramDataDir\WebMux\cluster.json"
  StrCpy $CtrlServiceName "WebMuxController"
  StrCpy $CtrlSiteOrigin ""
  StrCpy $CtrlSiteBasePath "/webmux"
  StrCpy $CtrlSiteProfile ""
  StrCpy $CtrlSiteProvider ""
  StrCpy $CtrlOIDCEnabled ${BST_UNCHECKED}
  StrCpy $CtrlOIDCIssuer ""
  StrCpy $CtrlIssuerDial ""
  StrCpy $CtrlOIDCClientID ""
  StrCpy $CtrlOIDCSecretFile ""
  StrCpy $CtrlResourceClaim "resource_ids"
  StrCpy $CtrlAdminClaim ""
  StrCpy $CtrlStaticSubject ""
  StrCpy $CtrlRuleAdmin ${BST_CHECKED}
  StrCpy $CtrlInitNodeSlug ""
  StrCpy $CtrlInitNodePlatform "windows"
  StrCpy $CtrlInitNodeMode "multi-user"
  StrCpy $CtrlInitNodeGrant "workspace"
  StrCpy $CtrlInitNodeAuth "mtls"
  StrCpy $CtrlInitNodeAuthMode "any"
  StrCpy $CtrlInitNodeCertOrCA ""
  StrCpy $CtrlInitNodeCredSHA ""
  StrCpy $CtrlInitNodeDNSName ""
  StrCpy $CtrlInitNodeResource ""
  StrCpy $CtrlAssetsDir ""
  StrCpy $CtrlLabelsFile ""
  StrCpy $CtrlVaultKeyFile ""
FunctionEnd

Function loadClusterNodeINIFromPrev
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "NodeMode" $NodeRunMode
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "NodeID" $NodeID
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "ControllerOrigin" $NodeControllerOrigin
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "BasePath" $NodeBasePath
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "DialAddress" $NodeDialAddress
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "ServerName" $NodeServerName
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "AuthType" $NodeAuthMode
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "TLSCert" $NodeTLSCert
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "TLSKey" $NodeTLSKey
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "CAFile" $NodeCAFile
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "CredentialFile" $NodeCredFile
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "FailoverOrigin" $NodeFailoverOrigin
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "FailoverBasePath" $NodeFailoverBasePath
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "FailoverDialAddress" $NodeFailoverDial
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "FailoverServerName" $NodeFailoverServerName
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "FailoverCAFile" $NodeFailoverCAFile
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "FailoverAuthType" $NodeFailoverAuth
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "FailoverTLSCert" $NodeFailoverAuthPath
  ${If} $NodeFailoverAuth == "bearer"
    !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "FailoverCredentialFile" $NodeFailoverAuthPath
  ${EndIf}
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "FailoverTLSKey" $NodeFailoverTLSKey
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "ControllerStrategy" $NodeStrategy
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "Grant" $NodeGrant
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "WorkerOrigin" $NodeWorkerOrigin
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "WorkerDir" $NodeWorkerDir
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "StateDir" $NodeStateDir
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "Shell" $NodeShell
FunctionEnd

Function loadClusterCtrlINIFromPrev
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "Listen" $CtrlListen
  !insertmacro ReadINIBool "$PLUGINSDIR\prev.ini" "WebMux" "ListenTLS" $CtrlListenTLS
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "TunnelListen" $CtrlTunnelListen
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "TunnelOrigin" $CtrlTunnelOrigin
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "TrustedProxies" $CtrlTrustedProxies
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "CertFile" $CtrlTunnelCert
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "KeyFile" $CtrlTunnelKey
  !insertmacro ReadINIBool "$PLUGINSDIR\prev.ini" "WebMux" "OIDCEnabled" $CtrlOIDCEnabled
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "Issuer" $CtrlOIDCIssuer
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "IssuerDialAddress" $CtrlIssuerDial
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "ClientID" $CtrlOIDCClientID
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "SecretFile" $CtrlOIDCSecretFile
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "SiteOrigin" $CtrlSiteOrigin
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "SiteBasePath" $CtrlSiteBasePath
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "SiteProfile" $CtrlSiteProfile
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "SiteProvider" $CtrlSiteProvider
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
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "AdminClaim" $CtrlAdminClaim
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "RuleSubject" $CtrlStaticSubject
  !insertmacro ReadINIBool "$PLUGINSDIR\prev.ini" "WebMux" "RuleAdmin" $CtrlRuleAdmin
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "InitNodeSlug" $CtrlInitNodeSlug
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "InitNodePlatform" $CtrlInitNodePlatform
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "InitNodeMode" $CtrlInitNodeMode
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "InitNodeGrant" $CtrlInitNodeGrant
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "InitNodeAuthType" $CtrlInitNodeAuth
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "InitNodeAuthMode" $CtrlInitNodeAuthMode
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "InitNodeCertSHA256" $CtrlInitNodeCertOrCA
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "InitNodeCA" $CtrlInitNodeCertOrCA
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "InitNodeCredSHA256" $CtrlInitNodeCredSHA
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "InitNodeDNSName" $CtrlInitNodeDNSName
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "InitNodeResource" $CtrlInitNodeResource
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "AssetsDir" $CtrlAssetsDir
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "LabelsFile" $CtrlLabelsFile
  !insertmacro ReadINIIfPresent "$PLUGINSDIR\prev.ini" "WebMux" "VaultKeyFile" $CtrlVaultKeyFile
FunctionEnd

Function writeClusterNodeConfigINI
  Push "$PLUGINSDIR\setup.ini"
  Call initUnicodeINI
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "NodeMode" "$NodeRunMode"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "NodeID" "$NodeID"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "ControllerOrigin" "$NodeControllerOrigin"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "BasePath" "$NodeBasePath"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "DialAddress" "$NodeDialAddress"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "ServerName" "$NodeServerName"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "AuthType" "$NodeAuthMode"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "TLSCert" "$NodeTLSCert"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "TLSKey" "$NodeTLSKey"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "CAFile" "$NodeCAFile"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "CredentialFile" "$NodeCredFile"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "FailoverOrigin" "$NodeFailoverOrigin"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "FailoverBasePath" "$NodeFailoverBasePath"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "FailoverDialAddress" "$NodeFailoverDial"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "FailoverServerName" "$NodeFailoverServerName"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "FailoverCAFile" "$NodeFailoverCAFile"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "FailoverAuthType" "$NodeFailoverAuth"
  ${If} $NodeFailoverAuth == "mtls"
    WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "FailoverTLSCert" "$NodeFailoverAuthPath"
    WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "FailoverTLSKey" "$NodeFailoverTLSKey"
  ${ElseIf} $NodeFailoverAuth == "bearer"
    WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "FailoverCredentialFile" "$NodeFailoverAuthPath"
  ${EndIf}
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "ControllerStrategy" "$NodeStrategy"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "Grant" "$NodeGrant"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "WorkerOrigin" "$NodeWorkerOrigin"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "WorkerDir" "$NodeWorkerDir"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "StateDir" "$NodeStateDir"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "Shell" "$NodeShell"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "ServiceName" "$NodeServiceName"
FunctionEnd

Function writeClusterCtrlConfigINI
  Push "$PLUGINSDIR\setup.ini"
  Call initUnicodeINI
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "Listen" "$CtrlListen"
  !insertmacro WriteINIBool "$PLUGINSDIR\setup.ini" "WebMux" "ListenTLS" $CtrlListenTLS
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "TunnelListen" "$CtrlTunnelListen"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "TunnelOrigin" "$CtrlTunnelOrigin"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "TrustedProxies" "$CtrlTrustedProxies"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "CertFile" "$CtrlTunnelCert"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "KeyFile" "$CtrlTunnelKey"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "SiteOrigin" "$CtrlSiteOrigin"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "SiteBasePath" "$CtrlSiteBasePath"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "SiteProfile" "$CtrlSiteProfile"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "SiteProvider" "$CtrlSiteProvider"
  !insertmacro WriteINIBool "$PLUGINSDIR\setup.ini" "WebMux" "OIDCEnabled" $CtrlOIDCEnabled
  ${If} $CtrlOIDCEnabled == ${BST_CHECKED}
    WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "Issuer" "$CtrlOIDCIssuer"
    WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "IssuerDialAddress" "$CtrlIssuerDial"
    WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "ClientID" "$CtrlOIDCClientID"
    WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "SecretFile" "$CtrlOIDCSecretFile"
    ${If} $CtrlResourceClaim != ""
    ${AndIf} $CtrlStaticSubject == ""
      WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "AuthPolicy" "resource_claim"
    ${ElseIf} $CtrlResourceClaim == ""
    ${AndIf} $CtrlStaticSubject != ""
      WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "AuthPolicy" "static_rule"
    ${EndIf}
    WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "ResourceClaim" "$CtrlResourceClaim"
    WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "AdminClaim" "$CtrlAdminClaim"
    WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "RuleSubject" "$CtrlStaticSubject"
    !insertmacro WriteINIBool "$PLUGINSDIR\setup.ini" "WebMux" "RuleAdmin" $CtrlRuleAdmin
  ${EndIf}
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "InitNodeSlug" "$CtrlInitNodeSlug"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "InitNodePlatform" "$CtrlInitNodePlatform"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "InitNodeMode" "$CtrlInitNodeMode"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "InitNodeGrant" "$CtrlInitNodeGrant"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "InitNodeAuthType" "$CtrlInitNodeAuth"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "InitNodeAuthMode" "$CtrlInitNodeAuthMode"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "InitNodeDNSName" "$CtrlInitNodeDNSName"
  ${If} $CtrlInitNodeAuth == "bearer"
    WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "InitNodeCredSHA256" "$CtrlInitNodeCredSHA"
  ${Else}
    StrLen $0 "$CtrlInitNodeCertOrCA"
    ${If} $0 == 64
    ${AndIfNot} ${FileExists} "$CtrlInitNodeCertOrCA"
      WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "InitNodeCertSHA256" "$CtrlInitNodeCertOrCA"
    ${Else}
      WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "InitNodeCA" "$CtrlInitNodeCertOrCA"
    ${EndIf}
    ${If} $CtrlInitNodeAuth == "both"
      WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "InitNodeCredSHA256" "$CtrlInitNodeCredSHA"
    ${EndIf}
  ${EndIf}
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "InitNodeResource" "$CtrlInitNodeResource"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "AssetsDir" "$CtrlAssetsDir"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "LabelsFile" "$CtrlLabelsFile"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "VaultKeyFile" "$CtrlVaultKeyFile"
  WriteINIStr "$PLUGINSDIR\setup.ini" "WebMux" "ServiceName" "$CtrlServiceName"
FunctionEnd

; ============================================================================
; Mode 3 Page 1/3: cluster-node Basic Configuration (Default: multi-user)
; ============================================================================
Function applyNodeSkipState
  ${NSD_GetState} $ChkNodeSkip $0
  ${If} $0 == ${BST_CHECKED}
    StrCpy $1 0
  ${Else}
    StrCpy $1 1
  ${EndIf}
  EnableWindow $RadioNodeMulti $1
  EnableWindow $RadioNodeSingle $1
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

  !insertmacro MUI_HEADER_TEXT "集群节点配置（1/3：基本设置）" "选择运行模式（默认多用户）、节点标识与主控制器入口。"
  nsDialogs::Create 1018
  Pop $0
  ${If} $0 == error
    Abort
  ${EndIf}

  ${NSD_CreateCheckbox} 0u 0u 100% 11u "跳过配置（仅安装程序与服务骨架，稍后手动编辑 node.json）"
  Pop $ChkNodeSkip
  ${NSD_SetState} $ChkNodeSkip $SkipClusterConfig
  ${NSD_OnClick} $ChkNodeSkip onNodeSkipClick

  ${NSD_CreateLabel} 0u 16u 48u 10u "运行模式："
  Pop $0
  ${NSD_CreateFirstRadioButton} 50u 14u 134u 11u "多用户（默认，Windows 账号隔离）"
  Pop $RadioNodeMulti
  ${NSD_CreateAdditionalRadioButton} 186u 14u 112u 11u "单用户（LOCAL SYSTEM）"
  Pop $RadioNodeSingle
  ${If} $NodeRunMode == "single-user"
    ${NSD_Check} $RadioNodeSingle
  ${Else}
    ${NSD_Check} $RadioNodeMulti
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
  ${NSD_OnClick} $BtnNodeConfig onBrowseClusterClick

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

  ${NSD_CreateLabel} 0u 97u 100% 38u "说明：主控地址示例 https://tunnel.example.org:18463，基础路径如 /webmux；直连地址（host:port）可留空。$\r$\n多用户模式在进入节点时验证 Windows 本地/域账号并按用户隔离终端（无论主控是否启用 OIDC 均适用）。"
  Pop $0

  Call applyNodeSkipState
  nsDialogs::Show
FunctionEnd

Function clusterNodeBasicLeave
  ${NSD_GetState} $ChkNodeSkip $SkipClusterConfig
  ${NSD_GetState} $RadioNodeSingle $0
  ${If} $0 == ${BST_CHECKED}
    StrCpy $NodeRunMode "single-user"
  ${Else}
    StrCpy $NodeRunMode "multi-user"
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
; Mode 3 Page 2/3: cluster-node Authentication & Failover
; ============================================================================
Function applyNodeAuthState
  ${NSD_GetState} $RadioNodeAuthBearer $0
  ${NSD_GetState} $RadioNodeAuthBoth $1
  ${If} $0 == ${BST_CHECKED}
    EnableWindow $TxtNodeTLSCert 0
    EnableWindow $BtnNodeTLSCert 0
    EnableWindow $TxtNodeTLSKey 0
    EnableWindow $BtnNodeTLSKey 0
    EnableWindow $TxtNodeCredFile 1
    EnableWindow $BtnNodeCredFile 1
  ${ElseIf} $1 == ${BST_CHECKED}
    EnableWindow $TxtNodeTLSCert 1
    EnableWindow $BtnNodeTLSCert 1
    EnableWindow $TxtNodeTLSKey 1
    EnableWindow $BtnNodeTLSKey 1
    EnableWindow $TxtNodeCredFile 1
    EnableWindow $BtnNodeCredFile 1
  ${Else}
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
    EnableWindow $TxtNodeFailPath 1
    EnableWindow $BtnNodeFailPath 1
    EnableWindow $TxtNodeFailKey 1
    EnableWindow $BtnNodeFailKey 1
  ${ElseIf} $0 == 2
    EnableWindow $TxtNodeFailPath 1
    EnableWindow $BtnNodeFailPath 1
    EnableWindow $TxtNodeFailKey 0
    EnableWindow $BtnNodeFailKey 0
  ${Else}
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

  !insertmacro MUI_HEADER_TEXT "集群节点配置（2/3：认证与容灾）" "配置主控端认证凭据及可选的备用控制器。"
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
  ${NSD_OnClick} $BtnNodeTLSCert onBrowseClusterClick

  ${NSD_CreateLabel} 152u 16u 42u 10u "客户端私钥："
  Pop $0
  ${NSD_CreateText} 196u 14u 84u 12u "$NodeTLSKey"
  Pop $TxtNodeTLSKey
  ${NSD_CreateButton} 282u 14u 16u 12u ".."
  Pop $BtnNodeTLSKey
  ${NSD_OnClick} $BtnNodeTLSKey onBrowseClusterClick

  ${NSD_CreateLabel} 0u 31u 46u 10u "CA 证书(选)："
  Pop $0
  ${NSD_CreateText} 48u 29u 82u 12u "$NodeCAFile"
  Pop $TxtNodeCAFile
  ${NSD_CreateButton} 132u 29u 16u 12u ".."
  Pop $BtnNodeCAFile
  ${NSD_OnClick} $BtnNodeCAFile onBrowseClusterClick

  ${NSD_CreateLabel} 152u 31u 42u 10u "凭据文件："
  Pop $0
  ${NSD_CreateText} 196u 29u 84u 12u "$NodeCredFile"
  Pop $TxtNodeCredFile
  ${NSD_CreateButton} 282u 29u 16u 12u ".."
  Pop $BtnNodeCredFile
  ${NSD_OnClick} $BtnNodeCredFile onBrowseClusterClick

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
  ${NSD_OnClick} $BtnNodeFailPath onBrowseClusterClick

  ${NSD_CreateLabel} 0u 112u 46u 10u "备控私钥："
  Pop $0
  ${NSD_CreateText} 48u 110u 232u 12u "$NodeFailoverTLSKey"
  Pop $TxtNodeFailKey
  ${NSD_CreateButton} 282u 110u 16u 12u ".."
  Pop $BtnNodeFailKey
  ${NSD_OnClick} $BtnNodeFailKey onBrowseClusterClick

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
      MessageBox MB_OK|MB_ICONEXCLAMATION "启用 mTLS 认证时需同时填写客户端证书与私钥路径。"
      Abort
    ${EndIf}
  ${EndIf}
  ${If} $NodeAuthMode == "bearer"
  ${OrIf} $NodeAuthMode == "both"
    ${If} $NodeCredFile == ""
      MessageBox MB_OK|MB_ICONEXCLAMATION "启用 Bearer 认证时需填写共享凭据文件路径。"
      Abort
    ${EndIf}
  ${EndIf}
  ${If} $NodeFailoverOrigin != ""
    ${If} $NodeFailoverAuth == "mtls"
      ${If} $NodeFailoverAuthPath == ""
      ${OrIf} $NodeFailoverTLSKey == ""
        MessageBox MB_OK|MB_ICONEXCLAMATION "备用控制器选择 mTLS 认证时需填写证书与私钥路径。"
        Abort
      ${EndIf}
    ${ElseIf} $NodeFailoverAuth == "bearer"
      ${If} $NodeFailoverAuthPath == ""
        MessageBox MB_OK|MB_ICONEXCLAMATION "备用控制器选择 Bearer 认证时需填写凭据文件路径。"
        Abort
      ${EndIf}
    ${EndIf}
  ${EndIf}
FunctionEnd

; ============================================================================
; Mode 3 Page 3/3: cluster-node Advanced Runtime & TLS Options (Skippable)
; ============================================================================
Function clusterNodeAdvPage
  ${If} $InstallMode != "cluster-node"
  ${OrIf} $SkipClusterConfig == ${BST_CHECKED}
    Abort
  ${EndIf}

  !insertmacro MUI_HEADER_TEXT "集群节点配置（3/3：运行时与 TLS 高级项）" "高级选项：保持默认或留空可直接点击「下一步」跳过。"
  nsDialogs::Create 1018
  Pop $0
  ${If} $0 == error
    Abort
  ${EndIf}

  ${NSD_CreateLabel} 0u 0u 100% 10u "提示：本页覆盖 node.json 其余高级参数，保持默认或留空可直接下一步跳过。"
  Pop $0

  ${NSD_CreateLabel} 0u 15u 56u 10u "权限 Grant："
  Pop $0
  ${NSD_CreateText} 58u 13u 82u 12u "$NodeGrant"
  Pop $TxtNodeGrant

  ${NSD_CreateLabel} 146u 15u 56u 10u "主控 TLS SNI:"
  Pop $0
  ${NSD_CreateText} 204u 13u 94u 12u "$NodeServerName"
  Pop $TxtNodeServerName

  ${NSD_CreateLabel} 0u 31u 56u 10u "工作端 Origin:"
  Pop $0
  ${NSD_CreateText} 58u 29u 240u 12u "$NodeWorkerOrigin"
  Pop $TxtNodeWorkerOrigin

  ${NSD_CreateLabel} 0u 47u 56u 10u "多用户目录："
  Pop $0
  ${NSD_CreateText} 58u 45u 222u 12u "$NodeWorkerDir"
  Pop $TxtNodeWorkerDir
  ${NSD_CreateButton} 282u 45u 16u 12u ".."
  Pop $BtnNodeWorkerDir
  ${NSD_OnClick} $BtnNodeWorkerDir onBrowseClusterClick

  ${NSD_CreateLabel} 0u 63u 56u 10u "单用户状态："
  Pop $0
  ${NSD_CreateText} 58u 61u 112u 12u "$NodeStateDir"
  Pop $TxtNodeStateDir

  ${NSD_CreateLabel} 174u 63u 48u 10u "单用户Shell:"
  Pop $0
  ${NSD_CreateText} 224u 61u 74u 12u "$NodeShell"
  Pop $TxtNodeShell

  ${NSD_CreateHLine} 0u 77u 100% 1u ""
  Pop $0

  ${NSD_CreateLabel} 0u 83u 56u 10u "备控直连地址:"
  Pop $0
  ${NSD_CreateText} 58u 81u 90u 12u "$NodeFailoverDial"
  Pop $TxtNodeFailDial

  ${NSD_CreateLabel} 152u 83u 52u 10u "备控 TLS SNI:"
  Pop $0
  ${NSD_CreateText} 206u 81u 92u 12u "$NodeFailoverServerName"
  Pop $TxtNodeFailSNI

  ${NSD_CreateLabel} 0u 99u 56u 10u "备控 CA 证书:"
  Pop $0
  ${NSD_CreateText} 58u 97u 222u 12u "$NodeFailoverCAFile"
  Pop $TxtNodeFailCA
  ${NSD_CreateButton} 282u 97u 16u 12u ".."
  Pop $BtnNodeFailCA
  ${NSD_OnClick} $BtnNodeFailCA onBrowseClusterClick

  ${If} $NodeRunMode == "single-user"
    EnableWindow $TxtNodeWorkerDir 0
    EnableWindow $BtnNodeWorkerDir 0
  ${Else}
    EnableWindow $TxtNodeStateDir 0
    EnableWindow $TxtNodeShell 0
  ${EndIf}

  ${NSD_CreateLabel} 0u 115u 100% 22u "说明：多用户目录默认 %ProgramData%\WebMux\workers；工作端 Origin 留空时默认采用主控地址。"
  Pop $0

  nsDialogs::Show
FunctionEnd

Function clusterNodeAdvLeave
  ${NSD_GetText} $TxtNodeGrant $NodeGrant
  ${NSD_GetText} $TxtNodeServerName $NodeServerName
  ${NSD_GetText} $TxtNodeWorkerOrigin $NodeWorkerOrigin
  ${NSD_GetText} $TxtNodeWorkerDir $NodeWorkerDir
  ${NSD_GetText} $TxtNodeStateDir $NodeStateDir
  ${NSD_GetText} $TxtNodeShell $NodeShell
  ${NSD_GetText} $TxtNodeFailDial $NodeFailoverDial
  ${NSD_GetText} $TxtNodeFailSNI $NodeFailoverServerName
  ${NSD_GetText} $TxtNodeFailCA $NodeFailoverCAFile
  ${If} $NodeGrant == ""
    StrCpy $NodeGrant "workspace"
  ${EndIf}
FunctionEnd

; ============================================================================
; Mode 4 Page 1/3: cluster-controller Listeners, TLS & Site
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
  EnableWindow $TxtCtrlSiteOrigin $1
  EnableWindow $TxtCtrlSiteBase $1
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

  !insertmacro MUI_HEADER_TEXT "集群控制器配置（1/3：监听、证书与站点）" "配置控制器监听地址、外部访问站点、TLS 证书与服务名。"
  nsDialogs::Create 1018
  Pop $0
  ${If} $0 == error
    Abort
  ${EndIf}

  ${NSD_CreateCheckbox} 0u 0u 100% 11u "跳过配置（仅安装程序，稍后手动编辑 cluster.json）"
  Pop $ChkCtrlSkip
  ${NSD_SetState} $ChkCtrlSkip $SkipClusterConfig
  ${NSD_OnClick} $ChkCtrlSkip onCtrlSkipClick

  ${NSD_CreateLabel} 0u 16u 56u 10u "管理监听地址："
  Pop $0
  ${NSD_CreateText} 58u 14u 122u 12u "$CtrlListen"
  Pop $TxtCtrlListen
  ${NSD_CreateCheckbox} 186u 14u 112u 12u "直出 HTTPS (ListenTLS)"
  Pop $ChkCtrlListenTLS
  ${NSD_SetState} $ChkCtrlListenTLS $CtrlListenTLS

  ${NSD_CreateLabel} 0u 32u 56u 10u "隧道 TLS 监听："
  Pop $0
  ${NSD_CreateText} 58u 30u 92u 12u "$CtrlTunnelListen"
  Pop $TxtCtrlTunnelListen

  ${NSD_CreateLabel} 154u 32u 44u 10u "基础路径："
  Pop $0
  ${NSD_CreateText} 200u 30u 98u 12u "$CtrlSiteBasePath"
  Pop $TxtCtrlSiteBase

  ${NSD_CreateLabel} 0u 48u 56u 10u "站点 Origin："
  Pop $0
  ${NSD_CreateText} 58u 46u 240u 12u "$CtrlSiteOrigin"
  Pop $TxtCtrlSiteOrigin

  ${NSD_CreateLabel} 0u 64u 56u 10u "TLS 证书文件："
  Pop $0
  ${NSD_CreateText} 58u 62u 220u 12u "$CtrlTunnelCert"
  Pop $TxtCtrlTunnelCert
  ${NSD_CreateButton} 280u 62u 18u 12u "..."
  Pop $BtnCtrlTunnelCert
  ${NSD_OnClick} $BtnCtrlTunnelCert onBrowseClusterClick

  ${NSD_CreateLabel} 0u 80u 56u 10u "TLS 私钥文件："
  Pop $0
  ${NSD_CreateText} 58u 78u 220u 12u "$CtrlTunnelKey"
  Pop $TxtCtrlTunnelKey
  ${NSD_CreateButton} 280u 78u 18u 12u "..."
  Pop $BtnCtrlTunnelKey
  ${NSD_OnClick} $BtnCtrlTunnelKey onBrowseClusterClick

  ${NSD_CreateLabel} 0u 96u 56u 10u "配置文件路径："
  Pop $0
  ${NSD_CreateText} 58u 94u 134u 12u "$CtrlConfigPath"
  Pop $TxtCtrlConfig
  ${NSD_CreateButton} 194u 94u 16u 12u ".."
  Pop $BtnCtrlConfig
  ${NSD_OnClick} $BtnCtrlConfig onBrowseClusterClick

  ${NSD_CreateLabel} 214u 96u 24u 10u "服务:"
  Pop $0
  ${NSD_CreateText} 238u 94u 60u 12u "$CtrlServiceName"
  Pop $TxtCtrlService

  ${NSD_CreateLabel} 0u 112u 100% 24u "提示：站点 Origin 填浏览器访问的 HTTPS 地址（如 https://mux.example.org）；若勾选直出 HTTPS，隧道端口可留空复用管理端口。"
  Pop $0

  Call applyCtrlSkipState
  nsDialogs::Show
FunctionEnd

Function clusterCtrlBasicLeave
  ${NSD_GetState} $ChkCtrlSkip $SkipClusterConfig
  ${NSD_GetText} $TxtCtrlListen $CtrlListen
  ${NSD_GetState} $ChkCtrlListenTLS $CtrlListenTLS
  ${NSD_GetText} $TxtCtrlTunnelListen $CtrlTunnelListen
  ${NSD_GetText} $TxtCtrlSiteBase $CtrlSiteBasePath
  ${NSD_GetText} $TxtCtrlSiteOrigin $CtrlSiteOrigin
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
    MessageBox MB_OK|MB_ICONEXCLAMATION "未启用直出 HTTPS 时需填写隧道 TLS 监听地址（例如 0.0.0.0:18463）。"
    Abort
  ${EndIf}
  ${If} $CtrlSiteOrigin == ""
    MessageBox MB_OK|MB_ICONEXCLAMATION "请填写站点 Origin（例如 https://webmux.example.org）。"
    Abort
  ${EndIf}
  ${If} $CtrlTunnelCert == ""
  ${OrIf} $CtrlTunnelKey == ""
    MessageBox MB_OK|MB_ICONEXCLAMATION "请填写 TLS 证书与私钥文件路径。"
    Abort
  ${EndIf}
  ${If} $CtrlConfigPath == ""
  ${OrIf} $CtrlServiceName == ""
    MessageBox MB_OK|MB_ICONEXCLAMATION "请填写 cluster.json 路径与 Windows 服务名称。"
    Abort
  ${EndIf}
FunctionEnd

; ============================================================================
; Mode 4 Page 2/3: cluster-controller Node Enrollment & Optional OIDC
; ============================================================================
Function applyCtrlNodeAndOIDCState
  ${NSD_CB_GetSelectionIndex} $CmbCtrlNodeAuth $0
  ${If} $0 == 1
    ; bearer
    EnableWindow $TxtCtrlNodeCertVal 0
    EnableWindow $BtnCtrlNodeCertVal 0
    EnableWindow $TxtCtrlNodeCredVal 1
  ${ElseIf} $0 == 2
    ; both
    EnableWindow $TxtCtrlNodeCertVal 1
    EnableWindow $BtnCtrlNodeCertVal 1
    EnableWindow $TxtCtrlNodeCredVal 1
  ${Else}
    ; mtls
    EnableWindow $TxtCtrlNodeCertVal 1
    EnableWindow $BtnCtrlNodeCertVal 1
    EnableWindow $TxtCtrlNodeCredVal 0
  ${EndIf}

  ${NSD_GetState} $ChkCtrlOIDC $0
  ${If} $0 == ${BST_CHECKED}
    StrCpy $1 1
  ${Else}
    StrCpy $1 0
  ${EndIf}
  EnableWindow $TxtCtrlIssuer $1
  EnableWindow $TxtCtrlClientID $1
  EnableWindow $TxtCtrlSecretFile $1
  EnableWindow $BtnCtrlSecretFile $1
  EnableWindow $TxtCtrlResClaim $1
  EnableWindow $TxtCtrlAdminClaim $1
  EnableWindow $TxtCtrlStaticSub $1
  EnableWindow $TxtCtrlNodeRes $1
FunctionEnd

Function onCtrlAuthToggle
  Pop $0
  Call applyCtrlNodeAndOIDCState
FunctionEnd

Function clusterCtrlAuthPage
  ${If} $InstallMode != "cluster-controller"
  ${OrIf} $SkipClusterConfig == ${BST_CHECKED}
    Abort
  ${EndIf}

  !insertmacro MUI_HEADER_TEXT "集群控制器配置（2/3：初始节点与可选 OIDC）" "登记首个集群节点（默认多用户），并按需启用可选的 OIDC 单点登录。"
  nsDialogs::Create 1018
  Pop $0
  ${If} $0 == error
    Abort
  ${EndIf}

  ${NSD_CreateLabel} 0u 2u 42u 10u "节点 Slug:"
  Pop $0
  ${NSD_CreateText} 44u 0u 64u 12u "$CtrlInitNodeSlug"
  Pop $TxtCtrlNodeSlug

  ${NSD_CreateLabel} 112u 2u 22u 10u "平台:"
  Pop $0
  ${NSD_CreateDropList} 135u 0u 54u 60u ""
  Pop $CmbCtrlNodePlat
  ${NSD_CB_AddString} $CmbCtrlNodePlat "windows"
  ${NSD_CB_AddString} $CmbCtrlNodePlat "linux"
  ${If} $CtrlInitNodePlatform == "linux"
    ${NSD_CB_SetSelectionIndex} $CmbCtrlNodePlat 1
  ${Else}
    ${NSD_CB_SetSelectionIndex} $CmbCtrlNodePlat 0
  ${EndIf}

  ${NSD_CreateLabel} 193u 2u 22u 10u "模式:"
  Pop $0
  ${NSD_CreateDropList} 216u 0u 82u 60u ""
  Pop $CmbCtrlNodeMode
  ${NSD_CB_AddString} $CmbCtrlNodeMode "multi-user"
  ${NSD_CB_AddString} $CmbCtrlNodeMode "single-user"
  ${If} $CtrlInitNodeMode == "single-user"
    ${NSD_CB_SetSelectionIndex} $CmbCtrlNodeMode 1
  ${Else}
    ${NSD_CB_SetSelectionIndex} $CmbCtrlNodeMode 0
  ${EndIf}

  ${NSD_CreateLabel} 0u 17u 42u 10u "节点认证:"
  Pop $0
  ${NSD_CreateDropList} 44u 15u 58u 60u ""
  Pop $CmbCtrlNodeAuth
  ${NSD_CB_AddString} $CmbCtrlNodeAuth "mtls"
  ${NSD_CB_AddString} $CmbCtrlNodeAuth "bearer"
  ${NSD_CB_AddString} $CmbCtrlNodeAuth "both"
  ${If} $CtrlInitNodeAuth == "bearer"
    ${NSD_CB_SetSelectionIndex} $CmbCtrlNodeAuth 1
  ${ElseIf} $CtrlInitNodeAuth == "both"
    ${NSD_CB_SetSelectionIndex} $CmbCtrlNodeAuth 2
  ${Else}
    ${NSD_CB_SetSelectionIndex} $CmbCtrlNodeAuth 0
  ${EndIf}
  ${NSD_OnChange} $CmbCtrlNodeAuth onCtrlAuthToggle

  ${NSD_CreateLabel} 106u 17u 38u 10u "校验策略:"
  Pop $0
  ${NSD_CreateDropList} 145u 15u 46u 60u ""
  Pop $CmbCtrlNodeAuthMode
  ${NSD_CB_AddString} $CmbCtrlNodeAuthMode "any"
  ${NSD_CB_AddString} $CmbCtrlNodeAuthMode "all"
  ${If} $CtrlInitNodeAuthMode == "all"
    ${NSD_CB_SetSelectionIndex} $CmbCtrlNodeAuthMode 1
  ${Else}
    ${NSD_CB_SetSelectionIndex} $CmbCtrlNodeAuthMode 0
  ${EndIf}

  ${NSD_CreateLabel} 195u 17u 28u 10u "Grant:"
  Pop $0
  ${NSD_CreateText} 224u 15u 74u 12u "$CtrlInitNodeGrant"
  Pop $TxtCtrlNodeGrant

  ${NSD_CreateLabel} 0u 32u 42u 10u "证书/CA："
  Pop $0
  ${NSD_CreateText} 44u 30u 100u 12u "$CtrlInitNodeCertOrCA"
  Pop $TxtCtrlNodeCertVal
  ${NSD_CreateButton} 146u 30u 16u 12u ".."
  Pop $BtnCtrlNodeCertVal
  ${NSD_OnClick} $BtnCtrlNodeCertVal onBrowseClusterClick

  ${NSD_CreateLabel} 166u 32u 46u 10u "凭据SHA256:"
  Pop $0
  ${NSD_CreateText} 214u 30u 84u 12u "$CtrlInitNodeCredSHA"
  Pop $TxtCtrlNodeCredVal

  ${NSD_CreateHLine} 0u 45u 100% 1u ""
  Pop $0

  ${NSD_CreateCheckbox} 0u 49u 100% 11u "启用 OIDC 单点登录（可选；未勾选时直接进入节点并由各节点验证账号凭据）"
  Pop $ChkCtrlOIDC
  ${NSD_SetState} $ChkCtrlOIDC $CtrlOIDCEnabled
  ${NSD_OnClick} $ChkCtrlOIDC onCtrlAuthToggle

  ${NSD_CreateLabel} 0u 64u 44u 10u "Issuer:"
  Pop $0
  ${NSD_CreateText} 46u 62u 136u 12u "$CtrlOIDCIssuer"
  Pop $TxtCtrlIssuer

  ${NSD_CreateLabel} 186u 64u 36u 10u "ClientID:"
  Pop $0
  ${NSD_CreateText} 224u 62u 74u 12u "$CtrlOIDCClientID"
  Pop $TxtCtrlClientID

  ${NSD_CreateLabel} 0u 79u 44u 10u "Secret文件:"
  Pop $0
  ${NSD_CreateText} 46u 77u 234u 12u "$CtrlOIDCSecretFile"
  Pop $TxtCtrlSecretFile
  ${NSD_CreateButton} 282u 77u 16u 12u ".."
  Pop $BtnCtrlSecretFile
  ${NSD_OnClick} $BtnCtrlSecretFile onBrowseClusterClick

  ${NSD_CreateLabel} 0u 94u 44u 10u "资源Claim:"
  Pop $0
  ${NSD_CreateText} 46u 92u 92u 12u "$CtrlResourceClaim"
  Pop $TxtCtrlResClaim

  ${NSD_CreateLabel} 142u 94u 48u 10u "管理Claim:"
  Pop $0
  ${NSD_CreateText} 192u 92u 106u 12u "$CtrlAdminClaim"
  Pop $TxtCtrlAdminClaim

  ${NSD_CreateLabel} 0u 109u 44u 10u "静态 Sub:"
  Pop $0
  ${NSD_CreateText} 46u 107u 92u 12u "$CtrlStaticSubject"
  Pop $TxtCtrlStaticSub

  ${NSD_CreateLabel} 142u 109u 48u 10u "节点资源ID:"
  Pop $0
  ${NSD_CreateText} 192u 107u 106u 12u "$CtrlInitNodeResource"
  Pop $TxtCtrlNodeRes

  ${NSD_CreateLabel} 0u 123u 100% 12u "提示：证书/CA 可填 64 位客户端证书 SHA-256 或 CA PEM 路径；Bearer 填 64 位凭据 SHA-256。"
  Pop $0

  Call applyCtrlNodeAndOIDCState
  nsDialogs::Show
FunctionEnd

Function clusterCtrlAuthLeave
  ${NSD_GetText} $TxtCtrlNodeSlug $CtrlInitNodeSlug
  ${NSD_GetText} $TxtCtrlNodeGrant $CtrlInitNodeGrant
  ${NSD_GetText} $TxtCtrlNodeCertVal $CtrlInitNodeCertOrCA
  ${NSD_GetText} $TxtCtrlNodeCredVal $CtrlInitNodeCredSHA
  ${NSD_GetState} $ChkCtrlOIDC $CtrlOIDCEnabled
  ${NSD_GetText} $TxtCtrlIssuer $CtrlOIDCIssuer
  ${NSD_GetText} $TxtCtrlClientID $CtrlOIDCClientID
  ${NSD_GetText} $TxtCtrlSecretFile $CtrlOIDCSecretFile
  ${NSD_GetText} $TxtCtrlResClaim $CtrlResourceClaim
  ${NSD_GetText} $TxtCtrlAdminClaim $CtrlAdminClaim
  ${NSD_GetText} $TxtCtrlStaticSub $CtrlStaticSubject
  ${NSD_GetText} $TxtCtrlNodeRes $CtrlInitNodeResource

  ${If} $CtrlInitNodeGrant == ""
    StrCpy $CtrlInitNodeGrant "workspace"
  ${EndIf}

  ${NSD_CB_GetSelectionIndex} $CmbCtrlNodePlat $0
  ${If} $0 == 1
    StrCpy $CtrlInitNodePlatform "linux"
  ${Else}
    StrCpy $CtrlInitNodePlatform "windows"
  ${EndIf}

  ${NSD_CB_GetSelectionIndex} $CmbCtrlNodeMode $0
  ${If} $0 == 1
    StrCpy $CtrlInitNodeMode "single-user"
  ${Else}
    StrCpy $CtrlInitNodeMode "multi-user"
  ${EndIf}

  ${NSD_CB_GetSelectionIndex} $CmbCtrlNodeAuth $0
  ${If} $0 == 1
    StrCpy $CtrlInitNodeAuth "bearer"
  ${ElseIf} $0 == 2
    StrCpy $CtrlInitNodeAuth "both"
  ${Else}
    StrCpy $CtrlInitNodeAuth "mtls"
  ${EndIf}

  ${NSD_CB_GetSelectionIndex} $CmbCtrlNodeAuthMode $0
  ${If} $0 == 1
    StrCpy $CtrlInitNodeAuthMode "all"
  ${Else}
    StrCpy $CtrlInitNodeAuthMode "any"
  ${EndIf}

  ${If} $CtrlInitNodeSlug == ""
  ${AndIfNot} ${FileExists} "$CtrlConfigPath"
    MessageBox MB_OK|MB_ICONEXCLAMATION "首次生成 cluster.json 需至少登记一个初始节点（或在上一页勾选「跳过配置」稍后手动编辑）。"
    Abort
  ${EndIf}
  ${If} $CtrlInitNodeSlug != ""
    ${If} $CtrlInitNodeAuth == "mtls"
    ${OrIf} $CtrlInitNodeAuth == "both"
      ${If} $CtrlInitNodeCertOrCA == ""
        MessageBox MB_OK|MB_ICONEXCLAMATION "节点启用 mTLS 时请填写 64 位证书 SHA-256 或 CA PEM 文件路径。"
        Abort
      ${EndIf}
    ${EndIf}
    ${If} $CtrlInitNodeAuth == "bearer"
    ${OrIf} $CtrlInitNodeAuth == "both"
      ${If} $CtrlInitNodeCredSHA == ""
        MessageBox MB_OK|MB_ICONEXCLAMATION "节点启用 Bearer 时请填写 64 位凭据 SHA-256。"
        Abort
      ${EndIf}
    ${EndIf}
  ${EndIf}

  ${If} $CtrlOIDCEnabled == ${BST_CHECKED}
    ${If} $CtrlOIDCIssuer == ""
    ${OrIf} $CtrlOIDCClientID == ""
    ${OrIf} $CtrlOIDCSecretFile == ""
      MessageBox MB_OK|MB_ICONEXCLAMATION "启用 OIDC 时请完整填写 Issuer、Client ID 与 Secret 文件路径（或取消勾选 OIDC）。"
      Abort
    ${EndIf}
    ${If} $CtrlResourceClaim == ""
    ${AndIf} $CtrlStaticSubject == ""
      MessageBox MB_OK|MB_ICONEXCLAMATION "启用 OIDC 时请至少填写资源 Claim 或静态 Sub 之一。"
      Abort
    ${EndIf}
  ${EndIf}
FunctionEnd

; ============================================================================
; Mode 4 Page 3/3: cluster-controller Advanced Proxies & Storage (Skippable)
; ============================================================================
Function clusterCtrlAdvPage
  ${If} $InstallMode != "cluster-controller"
  ${OrIf} $SkipClusterConfig == ${BST_CHECKED}
    Abort
  ${EndIf}

  !insertmacro MUI_HEADER_TEXT "集群控制器配置（3/3：反代、外观与存储高级项）" "高级选项：保持默认或留空可直接点击「下一步」跳过。"
  nsDialogs::Create 1018
  Pop $0
  ${If} $0 == error
    Abort
  ${EndIf}

  ${NSD_CreateLabel} 0u 0u 100% 10u "提示：本页覆盖 cluster.json 其余高级参数，保持默认或留空可直接下一步跳过。"
  Pop $0

  ${NSD_CreateLabel} 0u 15u 60u 10u "隧道公网Origin:"
  Pop $0
  ${NSD_CreateText} 62u 13u 236u 12u "$CtrlTunnelOrigin"
  Pop $TxtCtrlTunnelOrigin

  ${NSD_CreateLabel} 0u 31u 60u 10u "可信反代CIDR:"
  Pop $0
  ${NSD_CreateText} 62u 29u 236u 12u "$CtrlTrustedProxies"
  Pop $TxtCtrlProxies

  ${NSD_CreateLabel} 0u 47u 60u 10u "个人资料链接："
  Pop $0
  ${NSD_CreateText} 62u 45u 96u 12u "$CtrlSiteProfile"
  Pop $TxtCtrlSiteProfile

  ${NSD_CreateLabel} 162u 47u 52u 10u "登录提供商名:"
  Pop $0
  ${NSD_CreateText} 216u 45u 82u 12u "$CtrlSiteProvider"
  Pop $TxtCtrlSiteProvider

  ${NSD_CreateLabel} 0u 63u 60u 10u "OIDC直连地址:"
  Pop $0
  ${NSD_CreateText} 62u 61u 86u 12u "$CtrlIssuerDial"
  Pop $TxtCtrlIssuerDial

  ${NSD_CreateLabel} 152u 63u 54u 10u "节点证书域名:"
  Pop $0
  ${NSD_CreateText} 208u 61u 90u 12u "$CtrlInitNodeDNSName"
  Pop $TxtCtrlNodeDNS

  ${NSD_CreateCheckbox} 0u 77u 148u 11u "静态规则授予节点管理权 (RuleAdmin)"
  Pop $ChkCtrlRuleAdmin
  ${NSD_SetState} $ChkCtrlRuleAdmin $CtrlRuleAdmin

  ${NSD_CreateLabel} 152u 78u 54u 10u "静态资源目录:"
  Pop $0
  ${NSD_CreateText} 208u 76u 90u 12u "$CtrlAssetsDir"
  Pop $TxtCtrlAssets

  ${NSD_CreateLabel} 0u 94u 60u 10u "备注存储文件："
  Pop $0
  ${NSD_CreateText} 62u 92u 218u 12u "$CtrlLabelsFile"
  Pop $TxtCtrlLabels
  ${NSD_CreateButton} 282u 92u 16u 12u ".."
  Pop $BtnCtrlLabels
  ${NSD_OnClick} $BtnCtrlLabels onBrowseClusterClick

  ${NSD_CreateLabel} 0u 110u 60u 10u "保险库密钥文件:"
  Pop $0
  ${NSD_CreateText} 62u 108u 218u 12u "$CtrlVaultKeyFile"
  Pop $TxtCtrlVaultKey
  ${NSD_CreateButton} 282u 108u 16u 12u ".."
  Pop $BtnCtrlVaultKey
  ${NSD_OnClick} $BtnCtrlVaultKey onBrowseClusterClick

  ${If} $CtrlOIDCEnabled != ${BST_CHECKED}
    EnableWindow $TxtCtrlIssuerDial 0
    EnableWindow $ChkCtrlRuleAdmin 0
  ${EndIf}

  nsDialogs::Show
FunctionEnd

Function clusterCtrlAdvLeave
  ${NSD_GetText} $TxtCtrlTunnelOrigin $CtrlTunnelOrigin
  ${NSD_GetText} $TxtCtrlProxies $CtrlTrustedProxies
  ${NSD_GetText} $TxtCtrlSiteProfile $CtrlSiteProfile
  ${NSD_GetText} $TxtCtrlSiteProvider $CtrlSiteProvider
  ${NSD_GetText} $TxtCtrlIssuerDial $CtrlIssuerDial
  ${NSD_GetText} $TxtCtrlNodeDNS $CtrlInitNodeDNSName
  ${NSD_GetState} $ChkCtrlRuleAdmin $CtrlRuleAdmin
  ${NSD_GetText} $TxtCtrlAssets $CtrlAssetsDir
  ${NSD_GetText} $TxtCtrlLabels $CtrlLabelsFile
  ${NSD_GetText} $TxtCtrlVaultKey $CtrlVaultKeyFile
FunctionEnd

Function onBrowseClusterClick
  Pop $0
  ${If} $0 == $BtnNodeConfig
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
  ${ElseIf} $0 == $BtnNodeWorkerDir
    ${NSD_GetText} $TxtNodeWorkerDir $1
    nsDialogs::SelectFolderDialog "选择多用户 Worker 运行目录" "$1"
    Pop $2
    ${If} $2 != "error"
    ${AndIf} $2 != ""
      ${NSD_SetText} $TxtNodeWorkerDir "$2"
    ${EndIf}
  ${ElseIf} $0 == $BtnNodeFailCA
    ${NSD_GetText} $TxtNodeFailCA $1
    nsDialogs::SelectFileDialog open "$1" "CA 证书 (*.pem;*.crt)|*.pem;*.crt|所有文件 (*.*)|*.*"
    Pop $2
    ${If} $2 != ""
      ${NSD_SetText} $TxtNodeFailCA "$2"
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
  ${ElseIf} $0 == $BtnCtrlNodeCertVal
    ${NSD_GetText} $TxtCtrlNodeCertVal $1
    nsDialogs::SelectFileDialog open "$1" "CA 证书 (*.pem;*.crt)|*.pem;*.crt|所有文件 (*.*)|*.*"
    Pop $2
    ${If} $2 != ""
      ${NSD_SetText} $TxtCtrlNodeCertVal "$2"
    ${EndIf}
  ${ElseIf} $0 == $BtnCtrlLabels
    ${NSD_GetText} $TxtCtrlLabels $1
    nsDialogs::SelectFileDialog save "$1" "JSON 文件 (*.json)|*.json|所有文件 (*.*)|*.*"
    Pop $2
    ${If} $2 != ""
      ${NSD_SetText} $TxtCtrlLabels "$2"
    ${EndIf}
  ${ElseIf} $0 == $BtnCtrlVaultKey
    ${NSD_GetText} $TxtCtrlVaultKey $1
    nsDialogs::SelectFileDialog save "$1" "密钥文件 (*.key)|*.key|所有文件 (*.*)|*.*"
    Pop $2
    ${If} $2 != ""
      ${NSD_SetText} $TxtCtrlVaultKey "$2"
    ${EndIf}
  ${EndIf}
FunctionEnd
