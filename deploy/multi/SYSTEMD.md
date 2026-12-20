# Optional systemd deployment for multi-user mode

These packaging examples are separate from stock single-user WebMux. They
are not installed automatically, and do not change the standalone unit,
configuration, authentication, sockets, or state directories. The upstream
`webmux serve` process does not depend on these units or PAM.

## Units and identities

Install `webmux-multi.service` together with the separately reviewed launcher
service and socket; create the dedicated `webmux-gateway` system identity from
`webmux-multi.sysusers.conf`. Package paths are distro-specific: this example
expects the gateway binary at `/usr/bin/webmux-multi` and a root-owned,
gateway-readable `/etc/webmux-multi/gateway.json`. The operator, not the
browser, chooses the deployment source, public HTTPS origin and login modes.
Both components must agree on that exact origin, minimum permitted UID, and
whether PAM password login and/or OIDC are enabled. Do not activate both until
the launcher unit carries matching mode settings.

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

## First isolated validation

Check systemd unit syntax at the version deployed; validate optional tmpfiles
and sysusers config with a disposable root filesystem and test actual user
and group modes there instead of running against production. Rehearse both
direct TLS and the NGINX socket route. Verify gateway stop/restart never stops
the root socket or worker; verify failed OIDC and PAM calls obey the chosen
login mode and cannot attach another account. Do not install this example in
production before the joined two-user and stock-compatibility build/test gates.
