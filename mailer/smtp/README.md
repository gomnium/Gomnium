# SMTP transport

Import `github.com/gomnium/gomnium/mailer/smtp`. New validates without network I/O;
Transport.Send opens an independent connection, submits one prepared message and
closes it. It supports concurrent sends and has no idle pool or Close method.

```go
transport, err := smtp.New(smtp.Options{
    Host: "smtp.example.com", Port: 587, TLSMode: smtp.STARTTLS,
    Username: "application", Password: os.Getenv("SMTP_PASSWORD"),
    ConnectTimeout: 10*time.Second, SendTimeout: 30*time.Second,
})
```

| Option | Default | Meaning |
| --- | --- | --- |
| Host | required | DNS name or IP, without URL scheme, port or whitespace |
| Port | 587 | 1–65535; never selects TLS mode |
| TLSMode | STARTTLS | STARTTLS (required extension), ImplicitTLS, or explicit Plaintext |
| Username / Password | empty | Both supplied or both absent; credentials only inside verified TLS |
| AuthMechanism | AuthPlain | Explicit AuthPlain (PLAIN) or AuthLogin (LOGIN); server must advertise the selected mechanism |
| TLSConfig | nil | Optional custom trusted roots/client certificates; cloned; hostname must match Host |
| ConnectTimeout | 10s | Positive dial timeout |
| SendTimeout | 30s | Positive overall Send timeout including dial, negotiation and DATA |

Zero durations select defaults. STARTTLS never downgrades when the extension is
absent. ImplicitTLS performs TLS before reading the greeting (commonly port 465).
STARTTLS negotiates after the greeting (commonly port 587). Plaintext is only for
explicit trusted unauthenticated relays; supplying credentials with it fails New.
Neither mode is inferred from a port. TLS requires at least TLS 1.2, trusted
certificates and hostname verification; insecure verification options and
mismatched ServerName fail construction. Treat supplied roots, certificate keys
and callback state as immutable for concurrent use.

PLAIN remains the default. For a relay that advertises LOGIN, explicitly set
`AuthMechanism: smtp.AuthLogin`. Both use the existing pinned go-mail SMTP
implementation; no new dependency or authentication framework was added. LOGIN
improves compatibility with username/password relays advertising only LOGIN.
The selected mechanism must be advertised by the server, matching case-insensitively;
there is no automatic fallback, authentication downgrade or mechanism probing with
credentials. TLS verification completes before AUTH or challenge responses, even
for localhost. Missing capabilities or 5xx auth rejection produce safe authentication
failures; 4xx failures remain transient. Context/socket deadlines cover the full
challenge exchange. Neither mechanism is encrypted on its own; verified TLS is
mandatory. OAuth/token/provider-specific authentication remains outside v1, and
LOGIN does not make password authentication available on providers that disable it.

Populate these ordinary Options from an application Config struct. For example,
decode `Host`, `Port`, `TLSMode`, timeouts and limits through Gomnium Config, then
pass the validated values to smtp.New and mailer.New. Core imports no Config.
Do not print the struct, the password or raw secret-source failures. Constructor
errors are generic. Default From and size limits belong in mailer.Options.

Each operation respects the earliest context or configured absolute deadline.
Cancellation closes the socket even during SMTP reads/TLS negotiation. A partial
recipient rejection prevents DATA submission entirely; no message is submitted
only to the accepted subset. A network failure during/following DATA is uncertain:
the server may have accepted the message even if its final reply was lost.
The successful final DATA reply is the acceptance boundary. Socket closure after
that cannot turn acceptance into a failed send.

Failures expose safe categories and optional SMTP codes, never raw server replies,
host diagnostics, passwords or message contents. SMTP 4xx replies are transient;
5xx replies are permanent. Authentication rejection is terminal (temporary 4xx replies retry); certificate/TLS
policy errors are security failures. Other connection errors are transient until
DATA starts, and uncertain afterward. Context errors are preserved before DATA;
after DATA starts uncertainty takes precedence. Applications may errors.As into
*mailer.Failure; [the worker](../queue/README.md) uses these categories.

Acceptance is not mailbox delivery. V1 has no bounce handling, delivery webhooks,
read receipts, provider integrations, SMTP server, DKIM management or tracking.
