# Linux WebMux launcher candidate (not installed or endorsed for production)

Independent opt-in proposal pinned for integration review to upstream mzdluo123/webmux
commit `b3ee5973e0b3346586cc5115acccacbcfdd00c70`. This directory unconditionally leaves
legacy `webmux serve` and its configuration undisturbed. It is **not** a full gateway or
worker implementation. Install and activate only after the worker/SSO code and acceptance
checks below exist.

## Contract

* The only inbound privileged interface is the systemd-activated pathname Unix socket
  `/run/webmux-multi/launcher.sock`. Its path is root-owned, group-owned by the dedicated
  gateway account and mode 0660; every accepted connection also requires its kernel UID
  to equal the configured non-root gateway account. No HTTP and no TCP.
* Protocol v1 is a single newline-terminated JSON object of at most 8192 bytes; the server
  responds with one JSON line and closes. Login fields `v:1`, `op:"login"`, `mode:"pam"|"oidc"`,
  `username`, optional numeric `remote_addr`, and only in PAM mode `password`. OIDC can optionally carry paired `expected_uid` and `expected_gid` as gateway-derived consistency checks; NSS still supplies the credentials and mismatches fail closed. The gateway
  must derive remote address from a documented trusted edge, never blindly trust an HTTP
  header. OIDC is a trusted assertion from an already authenticated dedicated gateway, not
  a browser handoff or an authorization for arbitrary callers.
* Successful login/status returns `ok:true,uid,gid,username,generation,worker_socket`.
  The gateway must bind all of username, numeric UID and generation to its own server-side
  session; it should reject any returned socket path not exactly
  `/run/webmux-multi/workers/<uid>-<generation>.sock`, and verify the expected local
  peer. A generation is lowercase hexadecimal, 32 characters. Status takes exact
  username, UID and generation. Stop takes exact username/UID plus optional generation;
  stop deliberately still works for active workers after NSS no longer resolves the old identity. Stop is administrative, never ordinary logout: a durable root-owned revocation marker is created before termination and denies raced or future logins for that UID. Admin-only `resume` requires exact UID and canonical current NSS username, no active worker, and a matching marker; only this operation clears it. The gateway must enforce the admin policy before exposing either operation. Failed
  calls return only `denied` or `unavailable`, never credentials or per-PAM-module status.
* Worker launch is a fixed executable and arguments `webmux multi-worker --listen-fd 3 --gateway-uid UID --origin HTTPS_ORIGIN --state-dir DIR`. Launch-only flags and origin come from operator config, never a network request.
  The inherited listening FD is created by root in a root-protected directory and connected
  only by the gateway. The worker **must itself** enforce kernel peer UID (fed by
  `WEBMUX_MULTI_GATEWAY_UID`), attach to its own dedicated local HTTP handler, and leave
  its legacy same-UID control socket separate. Neither browser identity headers nor a pathname
  from a request substitutes for kernel identity. The worker **must** refuse any TCP listeners
  or opt-in relay in this mode until independently audited.
* Login success means worker exec succeeded, not that application readiness is confirmed.
  Gateway must check its protected socket is serving expected worker HTTP before completing
  login, with a bounded timer. Local Unix worker connections must be reused/terminated
  with generation ownership, not with global HTTP authorization fallback.
* Launcher and gateway systemd units must not be tied with `PartOf=webmux-gateway.service`;
  restarting a gateway must not terminate supervised user sessions. A launcher restart,
  unlike expected gateway restart, may terminate its managed workers. The production service
  uses cgroup v2 delegation with `cgroup.kill` and clone into cgroup. On legacy hosts it requires a writable cgroup v1 freezer hierarchy, pidfds and /proc/self/fd. The isolated PAM child joins the generation before starting the worker and returns to its original freezer group immediately afterwards. Cleanup freezes the group and signals its members through verified pidfds. No
  process-group or arbitrary `kill(pid)` fallback is provided. On stop only the generation's
  cgroup is killed; validate that the chosen PAM session modules and the worker never move
  terminal descendants outside that cgroup. Keep session cleanup and root supervisor in the
  broker service tree separately from the worker subgroup.

## Identity and deployment

Build with the upstream toolchain on Linux, a C compiler and Linux-PAM development
headers: run `make build-multi` from the repository root. Install the single resulting
`bin/webmux` executable as `/usr/bin/webmux`; use its `multi-launcher` subcommand.
Do not enable the opt-in units with a stock build that lacks multi-user launcher support. Use standalone unit files shown here; create a
dedicated non-login `webmux-gateway` service account and group through your packaging,
and configure an audited host-specific `/etc/pam.d/webmux` before activation. Set the HTTPS origin in a root-owned `/etc/webmux-multi/launcher.env` as `WEBMUX_PUBLIC_ORIGIN=https://webmux.example.org`. Per-generation worker state is separate from legacy state below `/var/lib/webmux-multi/sessions`; each generation directory is 0700 for its user. Old generation directories are not reattached or deleted automatically. Set a reviewed data retention policy for long-running deployments.

Do not blindly include sshd/common-auth where it enables a shared username lockout or
an interactive second password challenge. No PAM challenge response retry here: the PAM
conversation handles one secret response only and no informational data is sent to the UI.
PAM authentication is skipped for validated OIDC asserted by the gateway; PAM
**account checks** and **session setup** are not. PAM stack authentication should continue
to honor normal directory/offline status policy. Include the host-approved account/access and shell policy so shell-disabled service accounts cannot acquire a terminal. PAM `PAM_USER` and exact NSS identity
including UID/GID/home/groups are checked again before exec. Production builds use cgo
native passwd/group NSS integration, not a pure Go `/etc/passwd` reader. Configure
SSSD and, if used, fully qualified usernames/suffix; the OIDC resolver deliberately
rejects any local `/etc/passwd` name/UID shadow. A SSO username mapping must be canonical and
comes from the configured identity source; no client-supplied numeric identity is accepted.
Set `WEBMUX_OIDC_ENABLED=true` in the root-owned launcher environment file to
enable OIDC, and `WEBMUX_PASSWORD_ENABLED=false` for SSO-only **in addition to**
disabling the gateway password endpoint. No fallback to local passwords if SSO is down. The detached PAM helper deadline is
30 seconds to allow ordered NSS and backend authentication/account checks; caller budget
must leave time for this plus worker readiness, and no retry may bypass failure.

### MoePAM compatibility boundary

The unchanged Lab Resource Manager MoePAM plugin requires the service label `webmux`
in its host config and canonical **unqualified** NSS names acceptable to its exact
getent checks. Configure an explicit unambiguous identity mapping; never auto-strip a
realm. Its stock module reads one host config from the established absolute path. Do not
change the shared SSH config to make a test pass. Use a separate WebMux host/resource in
isolated fixtures; same-host coexistence with a launcher-private mount/config view is
a separate compatibility check. Its central service applies its own resource-scoped,
per-username throttling; separate WebMux resource identity prevents sharing that resource
budget with SSH but does not remove the upstream limit. WebMux itself does not freeze
or rate-limit accounts by username.

## Not verified / required before release

* A nonprivileged C bridge syntax/link and conversation/FD fixture passed against official Linux-PAM headers and local libpam. The explicit hook-order mock passed password/account/session failures, OIDC skipping password authentication, and cleanup. Run these fixtures on a host with standard development dependencies using `sh testdata/check-pam-bridge.sh` from the launcher source directory. This fixture tests the PAM bridge, not the linked `webmux` executable or live systemd units. Actual Linux-PAM `pam_start_confdir` accepted the synthetic fixture, but even bare permit-only policies returned `PAM_SYSTEM_ERR` in the current sandbox; successful PAM login, NSS/SSSD, Go build, actual user drop and cgroups are not claimed.
* On isolated Linux VM, exercise PAM allowed/denied/expired/locked, OIDC managed name,
  mismatch and local shadow, denied gateway/root/system UID cases and no username lockout
  shared with sshd. Test identity including group sets and lookup failure.
* Verify supported host systemd/kernel cgroups v2 and that PTY sidecars survive gateway
  restart and remain scoped for administrative revoke, and unrelated user workloads and
  legacy WebMux are untouched. Active WS revocation and policy checks are gateway/control
  responsibilities; do not claim they are implemented by launcher alone.
* Test wrong generation and stale-session dial race, protected socket permissions and peer
  credentials, expected worker readiness, timeout, cgroup cleanup, no secret logging.
