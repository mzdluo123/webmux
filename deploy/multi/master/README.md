# WebMux server selection

## Shared OIDC client

Build the Linux coordinator with `go build -o cluster ./cmd/webmux/cluster`.
Run `cluster /etc/webmux/cluster.json` as an unprivileged user. Register a
confidential authorization-code client with PKCE, scopes `openid profile`,
and an exact redirect URI for each site, for example
`https://portal.example.org/terminals/callback` and
`https://campus.example.org/tools/terminals/callback`.

```json
{
  "Listen": "127.0.0.1:18277",
  "Issuer": "https://id.example.org",
  "ClientID": "terminals",
  "SecretFile": "/etc/webmux/client.secret",
  "ResourceClaim": "resource_ids",
  "AdminClaim": "resource_admin",
  "Certificate": "/etc/webmux/controller.crt",
  "Key": "/etc/webmux/controller.key",
  "Assets": "/srv/catalog",
  "Labels": "/var/lib/webmux/labels.json",
  "Sites": [
    {"Origin":"https://portal.example.org","BasePath":"/terminals","Provider":"SSO","Profile":"/profile"},
    {"Origin":"https://campus.example.org","BasePath":"/tools/terminals","Provider":"SSO","Profile":"/tools/profile"}
  ],
  "Nodes": {
    "build": {"Address":"192.0.2.20:8443","ServerName":"build.internal.example.org","CA":"/etc/webmux/build.crt","Resource":"42"}
  }
}
```

Configure the issuer's HTTPS UserInfo endpoint to return the verified
`sub`, `preferred_username` and an array of strings under `ResourceClaim`.
For example, `"resource_ids":["42"]` grants access to the build server.
Only a boolean true in the optional `AdminClaim` enables metadata editing
for permitted nodes. An administrator still needs the resource ID.
Use a stable issuer and subject across sites. Each site has a separate
browser cookie. Direct links resume at the requested node after login.

The coordinator checks UserInfo at login and caches results for ten
seconds. Active streams check every ten seconds. A failed check closes
the affected streams. A session ends at access token expiry or after
eight hours, whichever comes first. Restarting the coordinator clears its
in-memory sessions. Background processes remain on their nodes.

For each node, configure the Linux multi-gateway with its TLS server
certificate, key, trusted proxy network, launcher and endpoints as usual.
Mount the node at each site prefix plus its slug, e.g. `/terminals/build`.
Set `password_enabled` to false and `coordinator_ca` to a PEM file that
trusts only the coordinator client certificate or its dedicated issuing CA.
In `oidc`, keep `issuer` and either `subject_bindings` or `auto_sssd`.
Omit `client_id` and `client_secret_file`. The coordinator presents its
client certificate to nodes and verifies each server against its configured
CA and name. Only the coordinator needs the client secret and private key.

Copy index.html, master.css, servers.js and the application icon into
the assets directory. Serve the three static files master.css, servers.js
and icon.svg at each site prefix. Redirect the bare mount to its trailing
slash. Forward all other paths under the prefix to the loopback listener,
including the full path, query, original Host, Origin, cookies and WebSocket
upgrade. Set X-Forwarded-For to the verified browser address, disable
response buffering and exclude callback parameters from access logs.
Keep the label directory private and writable. The coordinator samples
active requests and streams once per minute for the last hour.
