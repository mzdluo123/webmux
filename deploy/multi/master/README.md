# Lab server selection

Serve `index.html` at `/webmux/` and `servers.js` at `/webmux/servers.js` on the
Lab origin. Redirect `/webmux` to the trailing-slash URL. The browser reads
the current user's paginated `/api/v1/me/resources` catalog. Each deployed
server has a separate application URL of the form `/webmux/<node>/` with a
lowercase DNS label. Users return to this list from the terminal sidebar.

## Register a node

1. In Lab, create an OIDC application and register exactly
   `https://<lab-host>/webmux/<node>/__webmux/callback`. Set the application
   URL to `https://<lab-host>/webmux/<node>/`. Link its application ID to the
   existing server ID in `terminal_resource_links(application_id, server_id)`.
   The Lab provider checks the linked server grant at login. Use a distinct
   client and secret per node.
2. Install the [gateway and launcher](../SYSTEMD.md) on the node. Set
   `origin` to the Lab HTTPS origin and `base_path` to `/webmux/<node>`.
   Disable passwords in both services. Use the corresponding OIDC client,
   issuer and `preferred_username`. Set a minimum UID and configure the
   webmux PAM account and session policies for the host.
3. To include local accounts, set `oidc.auto_sssd.same_name_nss` and
   `unqualified_names` to true and pass `--oidc-same-name-nss` to the
   launcher. Use this only with administrator-controlled usernames. An
   approved user gains the matching local account's existing privileges.
   The gateway pins issuer, subject, name, UID and GID on first use. Preserve
   its state directory. Root and UID or GID mismatches are rejected.
4. Route the node prefix unchanged through the master reverse proxy over
   verified TLS. Forward the original host, verified source IP, Origin and
   WebSocket upgrade headers. Forward only this mount's WebMux cookies.
   Keep portal cookies and authorization headers on the master. Serve
   immutable assets from the same release as the node.
5. Check the server list with an authorized and an unassigned account.
   Confirm the callback returns to the selected mount, open a terminal,
   reconnect and verify that another account cannot see the session.
