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

See [server selection](master/README.md) for the optional catalog.

## Fleet coordinator browser terminal

The separate Linux `webmux fleet-coordinator --config /absolute/path.json`
configuration defaults to a status page; neither stock single-user nor the
standalone multi-user gateway serves the fleet terminal UI or assets. Set
`browser_attach: true` only on a dedicated coordinator with the application
bundle built and with explicitly enrolled `rules` that allow `attach`.

The list shows only the signed-in identity's configured node and terminal
assignments. Online status does not prove the terminal is running. A click
checks the current node grant and running terminal generation before exposing
any terminal bytes. If the rule permits `select`, that explicit operation may
publish an existing run; it cannot create a new terminal. Browser reconnect
rechecks the same run and never resends user input or republishes automatically.
Disconnecting closes the browser stream, not the local terminal.

Use the same configured `base_path` for coordinator, node, and the exact OIDC
callback `<origin><base_path>/__webmux/coordinator/callback`. Keep TLS and the
verified source address through any approved ingress. The xterm.js assets and
licenses are bundled locally; there is no CDN or separate JS build at runtime.
