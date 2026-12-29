# Existing fleet terminal browser acceptance

<!-- site: exclude -->

Fleet terminal attachment is an explicit Linux coordinator option, disabled by
default. This matrix is for a disposable setup and is not a recommendation to
open a public test endpoint or configure a real identity provider for tests.

## Fixtures and permission boundaries

- Build with the repository frontend lockfile, which provides xterm.js and Fit,
  then build the Go binary with `webmux_pam`. Run a separate non-root coordinator,
  Linux systemd socket-activated node broker, and two independent synthetic OIDC
  subjects. Use loopback-only infrastructure inside a disposable network
  namespace without a default route; provide a TEST-NET global-unicast
  fixture address for the source-address policy. Do not spoof X-Forwarded-For.
- Give only subject A a configured attach rule for an already existing terminal
  and exact current run, with a node grant pinned to its canonical NSS account and
  UID/GID. For positive selection, also permit the separate operator selection.
  Subject B gets no matching tuple. Do not add an attach rule based on a browser
  supplied account, path, UID, role, run, or credential.
- Use ordinary password login through the disposable PAM gateway; create a
  synthetic terminal using its existing authenticated `POST /api/sessions` API.
  Use the returned terminal and generation to write the test-only coordinator
  rule. Attach cannot create a terminal. Keep the private node data path and
  node socket permission checks in force.
- Test the bare origin and a multi-segment `base_path` independently. Keep the
  exact prefix in the OIDC callback, coordinator, and node config. Turn off
  `browser_attach` in a separate control to confirm no catalogue, terminal
  assets, or attach route is mounted. The standalone stock `webmux serve` page
  should remain unchanged with and without the bundled opt-in assets.
- The limited container's ordinary systemd service task ceiling may be smaller
  than the container limit. Inspect `pids.events` before diagnosing repeated fork
  failures; set only an appropriate disposable service budget if necessary.

## Browser and lifecycle matrix

- **Signed-in A, root and nested:** A sees only its configured assignment. Node
  status is distinct from verifying a live run. An explicit selection succeeds; a
  real browser opens xterm and receives the existing PTY's synthetic UID marker.
- **ANSI and keyboard:** Chromium computes distinct ANSI foreground color. Key input
  reaches the owned runtime; the fixture emits the requested echo. Resize uses the
  existing socket and mobile content does not overflow horizontally.
- **Healthy disconnect/reconnect:** The browser closes its connection without
  stopping the PTY, reconnects only to the same run at the last acknowledged output
  offset, receives the same continuity proof, and sends no prior input again. New
  typing reaches that same PTY.
- **Replay resets:** A reset snapshot replaces old display. The replay offset is not
  advanced until the renderer acknowledges the bytes. A socket can reconnect only if
  its old render boundary was confirmed; otherwise the user explicitly opens a fresh
  pane with a clean renderer.
- **Render backpressure:** Use a deterministic paused renderer; the bounded queue
  closes the socket, discards an unacknowledged cursor, and resolves cleanup. The
  same applies after the 5-second render deadline without queue growth. No poll or
  retry sends a command.
- **B and borrowed proof:** A separately authenticated B sees no assignment, gets
  404 on selection, and receives no data on the same WSS target even if supplied A's
  fixture-only continuation.
- **Logout, privilege changes, service restart:** A closed/invalid browser session
  cannot resume. Coordinator restart requires fresh OIDC verification; revoke or
  missing generation must reject attachment rather than starting a shell.
- **Ordinary single-user:** Exact unmodified baseline and candidate produce
  identical stock console HTML and screenshot for the same test browser, and no
  separate coordinator asset route is introduced in stock mode.

## Recorded synthetic screenshots

These checksums refer to the Linux opt-in Chromium acceptance of WebMux
`1a70d1d` with synthetic data, prior to the subsequent rendered-output
acknowledgement hardening. Images are not stored in the repository.

| View           | Dimensions | SHA-256                                                            |
| -------------- | ---------- | ------------------------------------------------------------------ |
| Root desktop   | 1440×900   | `cf870415d3011b9819cb119589d6d29266ee180affbfaa318b5f920f73c99860` |
| Root mobile    | 390×844    | `0332589d19a3d80bdac4b2829819093e97e9e3451d5f989e68e257e769194c0c` |
| Nested desktop | 1440×900   | `266621602d6136f62e46be638728d58218f684eb700558554def2134c6fb439b` |
| Nested mobile  | 390×844    | `b57cadaa7030dc6309e4f6d3d482ce91d56e71651ad2e8881a1df6bb4abf0f62` |
