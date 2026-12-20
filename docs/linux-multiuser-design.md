# Linux multi-user mode (draft)
 
This proposal is Linux-only and explicitly opt-in. The existing single-user CLI, configuration, login, state directory, local transport, and session behavior remain unchanged.
 
- Run the network gateway under a dedicated non-root service identity. A separate socket-activated launcher accepts only authenticated local gateway peers. Launch the fixed worker under the resolved Linux UID, primary GID and supplementary groups. The gateway must not supply numeric credentials or arbitrary commands.
- Support PAM username/password and OIDC, with a hard SSO-only option. Resolve directory accounts through the host NSS configuration (for example SSSD); do not connect directly to LDAP. Reject UID 0 by default. Rate-limit login by verified source address and bound concurrent PAM work; do not lock accounts by username.
- Keep each worker and its terminal state scoped to one Linux identity over a dedicated protected local listener. Browser logout does not stop terminal jobs. Explicit administrator revocation closes browser connections and stops only that user's WebMux-managed sessions. Separate external IdP revocation semantics from immediate local revocation.
- Ship optional systemd system units. A gateway restart must not stop ordinary worker or PTY sessions.
 
Before enabling multi-user deployment: verify two-account isolation (files, Git, terminal, and WebSocket), stale identity handling, strict SSO-only behavior, local revocation, worker survival across gateway restart, and existing single-user configuration and session compatibility. Implementation and end-to-end testing are in progress.