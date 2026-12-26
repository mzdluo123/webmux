# WebMux server selection

Serve index.html, master.css, servers.js and web/public/icon.svg at a
trailing-slash path such as /terminals/. Proxy /terminals/api/ to the
loopback catalog service, stripping that prefix. Do not publish Python
sources or configuration. Run master.py with Python 3.10+, iproute2,
WEBMUX_CATALOG pointing at the configuration file and STATE_DIRECTORY
pointing at a private writable directory.

Configure origin, mount, port and public (provider, login, profile).
The provider adapter uses api.host, api.port, api.cookie, api.admin_role,
api.profile and api.resources. Replace provider.py for other SSO APIs.
It returns administrator status and the set of authorized node slugs.
Each nodes entry maps a slug to ip, port, ca and tls_name. Use an IPv4
address per upstream and a trusted PEM file for its TLS certificate.

Mount each gateway at a child path such as /terminals/node-a/. Register
that URL plus __webmux/callback as the exact OIDC callback. Give each
node a separate client and enforce resource grants at sign-in. Forward
only WebMux cookies over verified TLS and preserve Host, Origin, upgrade
headers and the mount path. Direct links use the same authorization.

Administrators can edit names, tags and descriptions. Display metadata
persists across restarts. Every minute the catalog verifies upstream TLS
and counts established IPv4 TCP connections to each endpoint. The last
60 samples are held in memory. One user may have multiple connections.
