# Active Directory / LDAP

`github.com/gomnium/gomnium/auth/ldap` uses [go-ldap](https://github.com/go-ldap/ldap) for protected search and bind. LDAP password authentication is not Kerberos, Windows Integrated Authentication or desktop single sign-on.

## New and Verify

```go
p, err := ldap.New(ldap.Options{
    URL: "ldaps://dc.company.example:636", Directory: "company-ad",
    BaseDN: "ou=People,dc=company,dc=example",
    BindDN: "cn=auth-reader,ou=Services,dc=company,dc=example",
    BindPassword: bindPassword, ActiveDirectory: true,
})
```

This function body is compile-checked. Authenticate using `service.Authenticate(ctx, p, auth.Credentials{Identifier: login, Password: password})`. The restricted service account locates the user; a separate secure bind verifies the submitted password. An authenticated base-object re-read must return the same immutable identifier, preventing a DN reassignment during login from authenticating the old account. Directory ACLs must permit the authenticated user to read its identity/profile attributes. Empty passwords are always rejected. There is no plaintext fallback.

| Field | Type | Default | Meaning / validation |
| --- | --- | --- | --- |
| URL | string | required | `ldaps://host[:636]` or `ldap://host[:389]` with mandatory StartTLS; no path/query/userinfo |
| Directory | string | required | Exact stable namespace, at most 512 bytes; never change casually |
| BaseDN | string | required | Restricted valid search DN |
| BindDN, BindPassword | string | required | Least-privilege search account; nonempty |
| Filter | string | `(uid={login})` | Exactly one `{login}` placeholder; AD default `(sAMAccountName={login})` |
| ActiveDirectory | bool | false | Require objectGUID and enabled `userAccountControl` |
| IdentityAttribute | string | `entryUUID` / `objectGUID` | Stable directory attribute, never mail/username; AD requires objectGUID |
| Groups | bool | false | Read direct `memberOf`, bounded and fail closed on ranged/truncated data |
| TLS | *tls.Config | system trust, TLS >=1.2 | Roots copied; hostname enforced; insecure/custom verification callbacks rejected |
| Timeout | time.Duration | 5 seconds | 1ms..30 seconds, whole operation context deadline |

The filter is trusted operator configuration compiled during construction; user input is escaped with `ldap.EscapeFilter`. Search uses no alias dereferencing, a two-entry limit to detect ambiguity and a server time limit. Referrals and nonunique/missing results fail. Connections are per attempt and closed on every outcome; context cancellation closes active work. Constructors perform no directory connection.

## Stable identity and groups

AD uses the exact 16-byte objectGUID mapped to canonical UUID text with AD byte order, scoped to Directory. Generic directories use an explicitly trustworthy immutable entryUUID or configured equivalent. Deletion/recreation yields a new identity, even when username/email are reused. Never automatically relink that new identity.

AD disabled flags are rejected; locked, expired and other directory-enforced credential states must be enforced by the server's bind policy. User-bind invalid credentials become generic `ErrCredentials`; operational/service failures become `ErrUnavailable`, without server text or bind details.

Groups are direct directory-reported DNs, not application roles. Nested membership, paging, recursive resolution and continuous synchronization are deferred. Missing memberOf means an empty direct list, not proof that no nested memberships exist. More than 128 groups fails identity validation; AD ranged responses fail rather than presenting partial groups as complete. Enforce role mapping in application RBAC with a deliberate directory policy.

Unit tests use fake directory operations and local real TLS handshakes, without AD access or Docker. Live directory interoperability remains deployment validation, not a claim made by these tests.

[Auth overview](../README.md) · [Security](../README.md#auth-security-and-deployment-review)

A directory-only service may use `auth.NewService(auth.Options{Store: store})`; browser transaction storage is optional until browser authorization is used. TLS, escaped filters, authenticated stable-ID re-read and directory-scoped identity behavior are unchanged.
