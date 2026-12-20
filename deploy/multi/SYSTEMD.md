# Optional systemd deployment for multi-user mode

These packaging examples are separate from stock single-user WebMux. They
are not installed automatically, and do not change the standalone unit,
configuration, authentication, sockets, or state directories. The upstream
`webmux serve` process does not depend on these units or PAM.

## Units and identities

Install `webmux-multi.service` together with the separately reviewed launcher
service and socket; create the dedicated `webmux-gateway` system identity from
`webmux-multi.sysusers.conf`. Package paths are distro-specific: this example
expects one Linux executable at `/usr/bin/webmux` and a root-owned,
gateway-readable `/etc/webmux-multi/gateway.json`. The operator, not the
browser, chooses the deployment source, public HTTPS origin and login modes.
The gateway, launcher and worker run as separate processes of that executable,
using `multi-gateway`, `multi-launcher`, and `multi-worker` respectively.
Both services must agree on that exact origin, minimum permitted UID, and
whether PAM password login and/or OIDC are enabled. Set the launcher values in
the root-owned `/etc/webmux-multi/launcher.env`; do not duplicate `ExecStart=`
in a drop-in just to change login modes. For the SSO-only `gateway.example.json`
template, the corresponding launcher settings are:

```ini
WEBMUX_PUBLIC_ORIGIN=https://webmux.example.test
WEBMUX_MINIMUM_UID=1000
WEBMUX_PASSWORD_ENABLED=false
WEBMUX_OIDC_ENABLED=true
```

Set `WEBMUX_OIDC_NSS_SUFFIX` only if the launcher must enforce a qualified
NSS realm. Clear it for an approved unqualified-name deployment.

- The gateway starts as the dedicated non-root user (do not use DynamicUser,
  PrivateUsers, or combine it with the NGINX identity). It has no supplementary
  privileged capabilities. If password login is enabled, it relays the submitted
  password to PAM over the protected Unix socket; it does not read the system
  password database or start privileged children itself.
- The separate root launcher is activated only through its local Unix socket.
  There is no `PartOf=` or reverse stop dependency from launcher/worker to the
  gateway. Restarting the gateway closes browser connections and invalidates
  its browser sessions; after authentication, the same user can reconnect to
  the existing worker. Stopping the launcher itself is a different operation
  and is not promised to preserve its workers.
- The gateway-only admin socket is `/run/webmux-gateway/admin.sock`, mode
  0600 inside a 0700 directory; the server additionally checks that the
  connecting peer has kernel-reported UID 0. It is never proxied to HTTP.
- Auto SSSD identity bindings live under `/var/lib/webmux-gateway` (0700),
  separate from runtime sockets and separate from users' worker generations.
  Keep this persistent across gateway restart. The example SSSD state path is
  `/var/lib/webmux-gateway/oidc-subjects.json`.

## Before starting

Install the root-owned executable and configuration and create the service
identity before starting either unit. Apply the optional NGINX sysusers and
tmpfiles configuration only if that ingress is selected. Verify the host's
NSS accounts and the dedicated `/etc/pam.d/webmux` stack. The launcher needs
runtime libpam even in SSO-only mode, for PAM account and session checks.
Check unit syntax with `systemd-analyze verify`. Start the launcher socket and
gateway first in an isolated deployment; do not change the single-user unit.

## Choose one ingress

Direct TLS uses a configured non-privileged TCP port and operator-provided
certificate/key readable by the gateway. This unit deliberately cannot bind
privileged ports. In OIDC mode, use a root-owned systemd credential drop-in
and point `client_secret_file` in the gateway config to the resulting
credential file. For example:

```ini
[Service]
LoadCredential=oidc-client-secret:/etc/webmux-multi/credentials/oidc-client-secret
```

For a same-host NGINX ingress, use the separate optional sysusers/tmpfiles
files to create a proxy-only group and SGID directory. Have the administrator
grant only the intended NGINX worker account membership in
`webmux-gateway-proxy`, and configure its actual numeric UID as
`nginx_proxy_uid`. The effective gateway-owned directory permission bits
must be 0750 with SGID, and the gateway-created socket is mode 0660. The
gateway independently checks the NGINX worker UID over the Unix connection.
Do not add NGINX to the gateway service group or expose the admin/launcher
sockets through it. Do not treat ordinary local TCP callers as NGINX.

## Revocation and re-binding

Admin revoke is local root only: the authenticated Unix administrator path
must identify the canonical NSS account and UID, invalidate its outstanding
browser sessions, and ask the launcher to terminate only that worker
generation. Browser logout is not revocation. Disabling or renaming an account
at the external identity source is a separate lifecycle integration and
does not make the current browser SSO cookie an administrator credential.

Re-binding an OIDC subject to a changed username or a reallocated UID is a
separate, explicit local-root-administrator action. It must first revoke the
old identity and confirm its worker generation stopped, re-resolve both the
expected name and UID via the authoritative NSS/SSSD provider without
ambiguity, then update only the intended subject binding and authorize
resumption. The candidate's gateway exposes revoke only, not safe admin rebind
or resume. Do not erase the persistent binding/revocation stores, automatedly
bind by matching email, or weaken socket authorization to work around this.
Do not make this operation accessible from the browser or through NGINX.

## Check task headroom

A cgroup task limit counts threads as well as processes, including Go/cgo
threads and the workers and their terminal jobs under the launcher. Check
`TasksCurrent` and `TasksMax` with `systemctl show` for both services and the
enclosing slice. Check `pids.current`, `pids.max` and `pids.events` in each
service cgroup and constrained ancestors; the tightest ancestor can bind even
when the leaf unit has headroom. A rising `max` event count during a thread
creation failure identifies a cgroup task ceiling.

In one isolated fixture, an inherited 38-task ceiling blocked thread creation
with wider CPU affinity; the same one-core fixture passed. This illustrates
why to measure with the target CPU allocation, not a recommended affinity or
production capacity limit. Exercise concurrent PAM/SSO logins and representative
PTY jobs, and leave measured headroom. If adjustment is needed, change the
binding limit in a scoped drop-in and retest. `GOMAXPROCS` does not cap OS
threads; do not remove task limits globally.

## First isolated validation

Check systemd unit syntax at the version deployed; validate optional tmpfiles
and sysusers config with a disposable root filesystem and test actual user
and group modes there instead of running against production. Rehearse both
direct TLS and the NGINX socket route. Verify gateway stop/restart never stops
the root socket or worker; verify failed OIDC and PAM calls obey the chosen
login mode and cannot attach another account. Do not install this example in
production before the joined two-user and stock-compatibility build/test gates.
