Opt-in Linux cluster node; this is an alternative to the existing local
broker socket unit, not an additional instance on the same path. Stop the
stock broker fully before activating the alternative, and do not enable both
socket units simultaneously. Nothing in this folder is installed by default.

Requires existing dedicated webmux-gateway UID/GID, existing approved PAM
service, worker paths and delegated cgroups. Set up protected node-workers
and workers dirs using the existing fleet broker prerequisites. Create a
trusted root-owned config directory with no writable non-root ancestors.
node.json, node.credential (one canonical base64url secret), and grants.json
must each be a regular single-link root:webmux-gateway 0640 file. It is a
read-only group projection; ordinary root-only inventory remains 0600.
No arbitrary path is accepted for broker socket or worker directories.
Review inventory before restarting node; no public reload route or polling.

Only outbound WSS goes to the controller. Local broker LISTEN_FDS comes
from systemd and remains a filesystem Unix socket. The node command and
private helper do not create TCP listeners. Operator selection and controller
configuration are separate; merely starting this service does not create,
select or grant a terminal. No production installation is authorized here.
