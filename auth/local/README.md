# Local Authentication

`github.com/gomnium/gomnium/auth/local` verifies application-owned credentials with [alexedwards/argon2id](https://github.com/alexedwards/argon2id). It uses the library's random salts, versioned PHC encoding, Argon2id implementation and constant-time comparison.

## New and Hash

```go
// Function body: store implements auth.CredentialStore.
p, err := local.New(local.Options{Store: store})
if err != nil { return err }
hash, err := p.Hash(ctx, password)
if err != nil { return err }
// Atomically persist hash in the application credential store, never password.
_ = hash
return nil
```

Hash accepts 15..1024 bytes without normalization, trimming or truncation. Verification permits existing shorter passwords within the byte bound, so applications can migrate old credentials deliberately. Identifier matching belongs entirely to `CredentialStore.Credential`; no email case folding is applied. Hashing parameters are copied at construction.

| Option | Type | Default | Limits |
| --- | --- | --- | --- |
| Store | `auth.CredentialStore` | required | Nonnil; unknown login returns `ErrUnknownIdentity` |
| Params | `*argon2id.Params` | 64 MiB, 3 passes, 1 lane, salt 16, key 32 | Memory 19..256 MiB, passes 2..6, lanes 1..4, salt/key 16..64 bytes |
| ConcurrentWork | int | 2 | 1..16; full capacity fails immediately with `ErrUnavailable` |

These defaults exceed the [OWASP baseline](https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html). Benchmark on deployment hardware (`go test ./auth/local -run '^$' -bench BenchmarkPassword -benchtime=3x`). Tune memory, latency and concurrency together. Limits are per provider instance: applications must reuse instances and enforce aggregate ingress/admission limits across replicas. An in-flight Argon2 computation cannot be canceled; context is checked before admission.

## Verify and NeedsRehash

`Verify(ctx, auth.Credentials)` returns a local key with issuer `local` and the internal user ID as subject. Unknown user, wrong password, disabled account and corrupt hash return the same `ErrCredentials`. Unknown/corrupt entries perform a dummy hash verification; this reduces basic timing enumeration without promising constant request latency. Store/network failures return `ErrUnavailable`.

`NeedsRehash(hash)` decodes bounded PHC data before costly work and rejects corrupt or excessive parameters. Successful verification sets `Claims.Rehash` if parameters differ. Applications can hash the submitted password after successful login, then compare-and-swap the stored hash against the old version. Do not overwrite a concurrent password change. Password changes should invalidate existing sessions through application/session-store policy; Auth does not own that persistence transaction.

No plaintext password, hash, identifier or provider error is logged. Add rate limiting, breached-password checks and bounded abuse policies before the public login handler. Avoid permanent automatic lockouts that let an attacker deny another user's access. Reset emails and password-history policies remain application work.

[Auth overview](../README.md) · [Identity and UserStore](../README.md#identity-and-userstore-1)

## Local-only orchestration

`auth.NewService(auth.Options{Store: store})` is sufficient for a service that uses Local credentials only. No OAuth transaction store is needed. The same applies to LDAP-only services. Calling Begin, BeginLink or Complete without Transactions returns ErrConfiguration, without weakening browser state/PKCE/nonce requirements.

## Optional credential revisions

When a store also implements auth.VersionedCredentialStore, Local uses its
VersionedCredential lookup and carries the opaque revision in Claims.CredentialVersion.
A version-aware UserStore.Sync atomically checks the revision before issuing a
Principal, rejecting password replacement during slow verification. Existing
CredentialStore implementations keep their behavior. Store wrappers must forward
the capability when their underlying store relies on it. PostgreSQL persistence
and compare-and-swap hash upgrades are documented in
[Persistent Local Credentials](../README.md#persistent-local-credentials).
