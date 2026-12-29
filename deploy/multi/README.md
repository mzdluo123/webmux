# WebMux Linux gateway draft

Multi-user mode is opt-in and Linux-only. It uses the same executable for the
unprivileged gateway, socket-activated launcher and per-user workers. Default
single-user execution and configuration are unchanged.

## Contract

- Network gateway runs as a dedicated unprivileged service account; HTTPS public
  origin exact match. Password submissions go only to the launcher, via its
  launcher-only Unix protocol. Launcher reader must be bounded (one versioned
  JSON request/response per local connection). Unix client verifies root peer
  before transmitting anything. Gateway never accepts UID from a browser.
- Login returns canonical username/GID/UID and an opaque, independent 32-character
  lowercase hex worker generation; gateway compares exact peer-verified path
  /run/webmux-multi/workers/<uid>-<generation>.sock so stale sessions do not reach a
  later worker at a reused Unix address. For SSO expected_uid/expected_gid are
  assertions from server-side mapping, never sources of authority: backend resolves
  NSS first, refuses mismatch before starting any process. Verify these fields and the durable revoke policy with the joined gateway and launcher.
- OIDC uses a vetted library, HTTPS discovery, no ambient proxy or token-request
  redirect, single-use server state bound to a browser cookie, PKCE and nonce,
  verified issuer/audience/subject, and a service-supplied SubjectResolver. The
  resolver must pin issuer+sub to one allowed Linux identity, avoid local/SSSD name
  collisions, and delegate final identity and supplementary groups to launcher
  NSS. UserInfo fallback not needed for current Task6 profile claims. No LDAP
  access from this component. No production trust roots changed.
- f1: browser handshake secure HttpOnly cookie; do not inject signed token in URL
  or frontend. Native API /api/auth/status and /api/auth/logout are handled by
  gateway, other /api/auth/* and /local/* categorically denied. Legacy WebSocket
  token offers stripped, literal webmux can remain. Worker must require gateway
  peer and curated browser-route allowlist independently; composed route policy
  is mandatory, default not permissive. Do not expose direct worker addresses.
- Only-SSO disables both PAM form and password API. Rate limiter uses derived client IP,
  max 16 concurrent PAM attempts. Direct TCP ignores XFF unless its immediate peer is
  an explicitly trusted external address/network. A local NGINX uses the isolated
  Unix listener; the kernel peer UID is checked before XFF is accepted. One header,
  max 16 strict IP literals, scan right-to-left until nearest untrusted hop; reject
  missing, malformed, ambiguous or all-trusted chains. Never infer root/local identity
  from any HTTP header. Raw headers are never passed to worker. No username lockouts.
- Cookie-session storage is bounded, opaque, memory-only. Gateway restart means
  browser logs in again and launcher reuses same enrolled user's worker. Closing
  the browser or signing out cancels only that cookie session's streams. Hard
  revoke cancels all matching gateway sessions, closes hijacked WebSockets and
  asks launcher to stop the exact current worker scope. The command exposes one root-peer
  only private administrative Unix socket for a bounded revoke operation. Preventing new
  worker startup after administrative revoke across gateway restart requires durable
  launcher-side deny/account enforcement. Never kill by user UID alone. External SSSD/IdP
  policy changes still require the administration event to reach this revoke socket;
  the gateway does not claim instantaneous changes from an unintegrated directory feed.
- Host-level privilege release, persistence and PAM behavior are launcher/worker
  acceptance, not proved by the gateway tests. Real acceptance on isolated host
  needs two real UIDs, root alias rejection, SSSD groups/SSO conflict or rename,
  cookie/WS isolation, real upstream reconnect, denial after account disable,
  supervisor crash/restart, browser session/worker caps and denial of cross-user
  file, terminal replay, debug, update and relay surfaces.
- The gateway Go tests use fake-launcher fixtures on real unprivileged Unix
  sockets. They do not replace joined acceptance on a Linux host.

## Build the opt-in executable

On a native Linux build host, use the Go, Node and pnpm versions specified in
`go.mod`, `.nvmrc` and `web/package.json`, plus a C compiler and Linux-PAM
headers. `make build-multi` builds the frontend and one executable, `bin/webmux`.
Use `make build-multi-binary` only if the embedded frontend has already been
built from the same revision. Build against a C runtime compatible with the
target host; the stock distribution build remains unchanged.

## Command and local reverse proxy

Use `webmux multi-gateway -config /etc/webmux-multi/gateway.json` under the
dedicated non-root systemd account. See [SYSTEMD.md](SYSTEMD.md) and gateway.example.json,
using placeholders only. Keep the gateway admin runtime directory mode 0700 (no NGINX
access); NGINX proxy runtime directory mode 0750, gateway-owned, with a dedicated group
that grants NGINX traversal and connection to the 0660 socket. nginx_proxy_uid is the
real worker effective UID, not the root master or gateway UID. Substitute matching
real deployment UIDs and paths. Direct TLS deployments omit nginx_proxy_socket and
nginx_proxy_uid and configure listen, tls_cert, and tls_key. The two modes cannot be mixed.
Trusted external CIDRs are optional and must describe real isolated proxy peers; local
reverse proxies must use authenticated Unix transport. Do not include user-facing CIDRs.
Before using an existing site origin, clear old PWA/service-worker state or use a dedicated
new multi-user origin. Stock service-worker script requests are suppressed in this mode.
Build on a distribution compatible with the target: the multi-user build uses
cgo with the host's C runtime. Stock release archives, DEB/RPM packages and
Windows/WSL artifacts retain their existing build and install paths. Do not
assume this native build runs on Alpine or older glibc; verify the target first.
The reference Linux opt-in build was checked against glibc 2.34; this is not a
guarantee for binaries built on other distributions.
Job/PTY persistence remains independently owned by launcher; ordinary signout only
invalidates that gateway session.

## Serving several URLs from one gateway

Keep the existing gateway settings and add the other public URLs to the same
JSON file. This example shows the routing fields for a node called `build`.

```json
{
  "origin": "https://terminal.example.org",
  "base_path": "/webmux/build",
  "endpoints": [
    {"origin": "https://campus.example.org", "base_path": "/lab/webmux/build"}
  ]
}
```

The top-level origin is the launcher's `WEBMUX_PUBLIC_ORIGIN`. If the file
contains only an endpoints list, the first entry supplies that origin.
Each HTTPS authority and normalized path must be unique. The longest matching
path wins at a segment boundary. Existing single-origin files work unchanged.

Forward the original Host (including any non-default port), path, Origin and
WebSocket upgrade headers to one listener. For standalone OIDC, register each complete URL with
`/__webmux/callback` appended at the OIDC provider. The gateway keeps browser
sessions and OIDC transactions separate per endpoint. One administrator socket
controls revocation across all endpoints. They share login limits, identity
bindings and workers. Restarting the gateway requires a new browser login
while the launcher keeps existing terminals running.

See [server selection and unified cluster coordinator](master/README.md) for the
multi-machine cluster catalog and tunnel coordinator.

## Unified NAT-friendly cluster nodes (`fleet-node`)

Multi-machine cluster deployments use one unified, NAT-friendly outbound
architecture shared by both `single-user` and `multi-user` nodes. Both node
modes run `webmux fleet-node --config /path/to/node.json`, establish outbound
WSS connections to the coordinator (`/__webmux/fleet/control` and
`/__webmux/fleet/data`), require zero inbound listening ports, and work cleanly
behind NAT. The coordinator never dials nodes before or after the control
channel is established.

- **Node authentication (both modes)**: Every node supports **mTLS** client
  certificate authentication (`tls_cert` + `tls_key`, optional `ca_file`,
  `server_name`, `dial_address`; verified on the coordinator via pinned
  `ClientCertSHA256`/`client_cert_sha256` or `ClientCA`/`client_ca` with
  optional `ClientDNSName`/`client_dns_name` defaulting to the node slug)
  and/or **Bearer** 32-byte Base64URL shared credential (`node.credential` or
  `credential_file`, verified via `CredentialSHA256`/`credential_sha256`).
  mTLS is recommended for production clusters. When both are configured on a
  node, coordinator `AuthMode`/`auth_mode` defaults to `"any"` (allowing Bearer
  on a non-mTLS ingress or mTLS on an mTLS ingress) and can be set to `"all"`
  to require both simultaneously. Nodes also support a `controllers` array
  (1–8 endpoints) with `controller_strategy` (`"failover"` default for ordered
  primary/standby switching with automatic 30s failback probing and
  anti-flapping backoff, or `"all"` for active-active) where each endpoint
  configures its own origin, path, optional `dial_address`, and auth method.
- **`mode: "multi-user"`**: Runs as unprivileged `webmux-gateway` (refuses
  root) with no listening TCP port, resolves coordinator-verified OIDC
  identities via `auto_sssd` or `subject_bindings`, and delegates per-user
  workers to local `multi-launcher` (`launcher_socket`, `worker_dir`, optional
  `admin_socket`, `min_uid`).
- **`mode: "single-user"`**: Runs as the configured service account (e.g.
  `root` on OpenWrt or a dedicated account) with an in-process worker; requires
  no PAM, NSS, Launcher, or systemd (supports OpenWrt `procd`) and accepts
  optional `shell` and `state_dir`. See [cluster deployment](../../docs/deployment/fleet.md).
- **Coordinators and user authorization**:
  - `cmd/webmux/cluster` (recommended for multi-site `<base_path>/<slug>/`
    mounts; see [master/README.md](master/README.md)) terminates browser traffic
    on `Listen` (loopback HTTP behind Nginx, or HTTPS when `ListenTLS: true`)
    and node WSS tunnels on `TunnelListen`. It supports dynamic OIDC UserInfo
    `ResourceClaim`/`AdminClaim` (refreshed every 10 seconds, cutting active
    streams on revocation) and/or static `Rules` (`Subject`, `Node`, optional
    `Admin`).
  - `webmux fleet-coordinator --config /absolute/path.json` provides a
    single-site TLS coordinator with static `rules`, mTLS (`client_cert_sha256`,
    `client_ca`, `client_dns_name`) and/or Bearer (`credential_sha256`) node
    authentication, and optional `browser_attach: true` for workspaces or
    per-terminal `attach`/`select` rules.

For `webmux fleet-coordinator` per-terminal `attach` rules, the list shows only
the signed-in identity's configured node and terminal assignments. Online
status does not prove a terminal is running. A click checks the current node
grant and running terminal generation before exposing terminal bytes. When a
rule permits `select`, that explicit action publishes an existing run without
creating a new terminal. Browser reconnect rechecks the same run without
resending user input or republishing automatically. Disconnecting closes the
browser stream while leaving the local terminal running.

Use the same configured `base_path` on coordinator, node, and the exact OIDC
callback (`<origin><base_path>/callback` for `cmd/webmux/cluster`, or
`<origin><base_path>/__webmux/coordinator/callback` for
`webmux fleet-coordinator`). Keep TLS and the verified source address through
any approved ingress. The xterm.js assets and licenses are bundled locally with
no CDN or separate JS build at runtime.
