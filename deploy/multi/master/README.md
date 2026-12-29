# WebMux unified cluster coordinator

`cmd/webmux/cluster` serves an OIDC-authenticated server catalog and unified
node proxy for both `single-user` and `multi-user` nodes. Every node initiates
an outbound WSS tunnel to the coordinator (`/__webmux/fleet/control` and
`/__webmux/fleet/data`), so nodes work behind NAT without opening any inbound
listening port and the coordinator never dials nodes.

For full Chinese deployment instructions (including OpenWrt `procd` and
`webmux fleet-coordinator`), see [cluster deployment](../../../docs/deployment/fleet.md).

## Build and run the coordinator

Build the Linux coordinator with `go build -o cluster ./cmd/webmux/cluster`.
Run `cluster /etc/webmux/cluster.json` as a dedicated unprivileged user.
Register a confidential OIDC authorization-code client with PKCE, scopes
`openid profile`, and an exact redirect URI for each site, for example
`https://portal.example.org/webmux/callback` and
`https://campus.example.org/lab/webmux/callback`.

```json
{
  "Listen": "127.0.0.1:18277",
  "ListenTLS": false,
  "TunnelListen": "0.0.0.0:18463",
  "TunnelOrigin": "https://tunnel.example.org:18463",
  "TrustedProxies": ["127.0.0.1/32"],
  "Issuer": "https://id.example.org",
  "ClientID": "webmux-cluster",
  "SecretFile": "/etc/webmux/client.secret",
  "ResourceClaim": "resource_ids",
  "AdminClaim": "resource_admin",
  "Certificate": "/etc/webmux/tunnel.crt",
  "Key": "/etc/webmux/tunnel.key",
  "Assets": "/srv/catalog",
  "Labels": "/var/lib/webmux/labels.json",
  "Sites": [
    {
      "Origin": "https://portal.example.org",
      "BasePath": "/webmux",
      "Provider": "SSO",
      "Profile": "/profile"
    },
    {
      "Origin": "https://campus.example.org",
      "BasePath": "/lab/webmux",
      "Provider": "SSO",
      "Profile": "/lab/profile"
    }
  ],
  "Nodes": {
    "router": {
      "Mode": "single-user",
      "Resource": "node-router",
      "Grant": "operators",
      "CredentialSHA256": "<64-char-hex-sha256>"
    },
    "build": {
      "Mode": "multi-user",
      "Resource": "node-build",
      "ClientCA": "/etc/webmux/nodes-ca.pem",
      "ClientDNSName": "build"
    }
  },
  "Rules": [
    {
      "Subject": "<static-oidc-sub>",
      "Node": "router",
      "Admin": true
    }
  ]
}
```

## Listeners and node authentication

- **`Listen` / `ListenTLS`**: Serves browser requests on loopback HTTP behind
  Nginx (default `127.0.0.1:18277`), or terminates browser HTTPS directly when
  `ListenTLS` is `true` (using `Certificate` and `Key`).
- **`TunnelListen` / `TunnelOrigin`**: Dedicated TLS listener (e.g.
  `0.0.0.0:18463`, using `Certificate` and `Key`) accepting outbound Node ->
  Coordinator WSS tunnels on `/__webmux/fleet/control` and
  `/__webmux/fleet/data`. Set optional `TunnelOrigin` when nodes reach the
  tunnel listener under a dedicated hostname or port.
- **`TrustedProxies`**: Explicit CIDR list of trusted reverse-proxy peers
  allowed to supply `X-Forwarded-For`.
- **`Nodes.<slug>`**: Mounted at `<BasePath>/<slug>/` across every configured
  site. Each entry specifies `Mode` (`"single-user"` or `"multi-user"`),
  optional `Resource` and `Grant`, and one or both node authentication methods:
  - **mTLS (recommended for production)**: Pin a leaf certificate via
    `ClientCertSHA256` (64-char lowercase hex SHA-256 of the DER certificate)
    or trust a node CA via `ClientCA` with optional `ClientDNSName` (defaults
    to the node slug).
  - **Bearer shared credential**: Set `CredentialSHA256` (64-char lowercase
    hex SHA-256 of the raw 32-byte credential).
  - **Combined auth & `AuthMode`**: Both mTLS and Bearer can be configured on
    the same node. `AuthMode` defaults to `"any"` (accepts Bearer on a non-mTLS
    ingress or mTLS on an mTLS ingress); set `"AuthMode": "all"` to require both
    simultaneously.

## User identity and authorization

The coordinator supports two authorization modes that work independently or
together:

- **Dynamic OIDC UserInfo claims**: Configure the issuer's HTTPS UserInfo
  endpoint to return verified `sub`, `preferred_username`, an array of resource
  strings under `ResourceClaim` (e.g. `"resource_ids": ["node-build"]`), and an
  optional boolean `AdminClaim` (`true` allows editing metadata for permitted
  nodes). The coordinator checks UserInfo at login and refreshes every 10
  seconds; active streams are closed immediately when authorization is revoked.
- **Static subject rules**: Configure `Rules` entries (`Subject`, `Node`,
  optional `Admin`) directly in `ClusterConfig` when dynamic UserInfo resource
  claims are omitted or when static operator access is needed alongside dynamic
  claims.

Use a stable issuer and subject across sites. Each site maintains an
independent browser cookie. Direct links resume at `<BasePath>/<slug>/` after
login. A session ends at access-token expiry or after eight hours, whichever
comes first. Restarting the coordinator clears in-memory sessions while
terminals and background processes stay running on their nodes.

## Connecting nodes (`webmux fleet-node`)

Every node runs `webmux fleet-node --config /path/to/node.json` and connects
outbound to the coordinator over WSS. Both `single-user` and `multi-user` nodes
support either a single `controller_origin` or a `controllers` array (1–8
endpoints) with `controller_strategy`:

- `"failover"` (default): ordered primary/standby switching with **automatic
  failback** — while connected to a lower-priority standby endpoint, the node
  probes higher-priority endpoints every 30s (with anti-flapping backoff on
  registration failure) and switches back once a higher-priority endpoint
  recovers.
- `"all"`: active-active connections across multiple coordinators.

Each endpoint in `controllers` sets its own `controller_origin`, `base_path`,
optional `dial_address`, and independent authentication (`credential_file` for
Bearer and/or `tls_cert` + `tls_key` + optional `ca_file`/`server_name` for
mTLS). For example, a primary ingress without mTLS can use Bearer while a
failover tunnel ingress uses mTLS (with default `AuthMode: "any"` on the
coordinator):

```json
{
  "version": 1,
  "mode": "multi-user",
  "node_id": "build",
  "controller_strategy": "failover",
  "controllers": [
    {
      "controller_origin": "https://primary.example.org",
      "base_path": "/webmux",
      "credential_file": "/etc/webmux-multi/node.credential"
    },
    {
      "controller_origin": "https://backup-tunnel.example.org:18463",
      "base_path": "/webmux",
      "dial_address": "198.51.100.20:18463",
      "tls_cert": "/etc/webmux-multi/build.crt",
      "tls_key": "/etc/webmux-multi/build.key",
      "ca_file": "/etc/webmux-multi/tunnel-ca.pem"
    }
  ],
  "launcher_socket": "/run/webmux-multi/launcher.sock",
  "worker_dir": "/run/webmux-multi/workers",
  "min_uid": 1000,
  "oidc": {
    "issuer": "https://id.example.org",
    "auto_sssd": {
      "state_file": "/var/lib/webmux-multi/sssd-bindings.json",
      "unqualified_names": false,
      "qualified_domain": "example.org",
      "same_name_nss": true
    }
  }
}
```

- **`mode: "single-user"`**: Runs under the chosen service account (such as
  `root` on OpenWrt or a dedicated account) with an in-process worker. Requires
  no PAM, NSS, Launcher, or systemd; supports OpenWrt `procd` and optional
  `shell` and `state_dir`.
- **`mode: "multi-user"`**: Runs as unprivileged `webmux-gateway` (refuses
  root) with no listening TCP port, resolves coordinator-verified OIDC
  identities via `auto_sssd` or `subject_bindings`, and delegates per-user
  workers to local `multi-launcher` (`launcher_socket`, `worker_dir`, optional
  `admin_socket`, `min_uid`).

## Static assets, reverse proxy, and labels

Copy `index.html`, `master.css`, `servers.js`, and the application icon into
`Assets`. Serve `master.css`, `servers.js`, and `icon.svg` at each site prefix,
redirect the bare mount to its trailing slash, and proxy all other paths under
the prefix to `Listen` while preserving the full path, query string, original
`Host`, `Origin`, cookies, and WebSocket upgrade headers. Set `X-Forwarded-For`
to the verified browser address, disable response buffering, and exclude
callback parameters from access logs. Keep the `Labels` parent directory
private and writable by the coordinator account; the coordinator atomically
persists label updates and samples active streams once per minute over the last
hour.
