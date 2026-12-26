# WebMux automatic SSSD binding

Exactly one OIDC mapping mode can be active, either explicit subject_bindings or
auto_sssd. In automatic mode all user-created account/name fields at the identity
provider must be immutable or administrator-managed and originate from the same
directory; the provider realm and client access policy are trusted, not arbitrary
onboarding websites.

Replace the subject_bindings array in gateway.example.json with:

    "auto_sssd": {
      "state_file": "/var/lib/webmux-gateway/oidc-subjects.json",
      "unqualified_names": true
    }

For qualified names set "qualified_domain": "lab.example.test" and omit or
disable unqualified_names. The username claim must already use the selected
qualified or unqualified format. Neither mode adds or removes a suffix. If
existing PAM account policy rejects literal @, deliberately configure a single
authoritative unqualified SSSD deployment (e.g. verified preferred_username
claim matching NSS), or keep pinned mapping with an explicit operator-approved
Linux username. Do not silently rewrite claims to get around PAM policy.

By default the gateway calls the host's GNU getent for the sss service and normal NSS. The
answers must agree, including a reverse numeric UID lookup. Any files-service
conflict by name or numeric UID denies, even if the local and directory names
are different. The UID/GID from NSS are assertions for the privilege helper,
which independently resolves again and must deny mismatch before worker startup.
The gateway does not connect to LDAP or have LDAP credentials.

Pre-create the gateway-owned systemd StateDirectory (mode 0700 and not nginx
accessible). Binding file is created atomically mode 0600 and exclusively locked
by one `webmux multi-gateway` process. Existing identity records are never automatically
rebound on rename, UID/GID change or a different issuer subject. Loss of this
file requires explicit review before re-enabling automatic enrollment; preserve
it for normal updates. An account recycled with a distinct subject stays denied
until administrator reconciliation, not automatic reuse.

