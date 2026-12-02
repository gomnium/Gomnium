# Mailer

Outgoing email composition and submission. Import `github.com/gomnium/gomnium/mailer`.
Core needs no Database, ORM, Scheduler, Config, globals or workers. The optional
[SMTP transport](smtp/README.md) and [persistent queue](queue/README.md) are separate imports.
SMTP acceptance means the relay accepted responsibility; it does **not** establish
mailbox delivery, recipient receipt or reading.

## New and Send

```go
transport, err := smtp.New(smtp.Options{
    Host: "smtp.example.com", Port: 587, TLSMode: smtp.STARTTLS,
    Username: "application", Password: os.Getenv("SMTP_PASSWORD"),
})
if err != nil { return err }
mail, err := mailer.New(mailer.Options{
    From: "Accounts <no-reply@example.com>", Transport: transport,
})
if err != nil { return err }
err = mail.Send(ctx, mailer.Message{
    To: []string{"john@example.com"}, Subject: "Welcome!",
    Text: "Your account is ready.",
})
```

`New(Options) (*Mailer, error)` validates without I/O. `Send(context.Context,
Message) error` validates, encodes and submits synchronously. It returns nil only
when Transport.Send returns nil. Each call creates a fresh Message-ID and Date.
Applications own supplied transports and their shutdown. Built-in SMTP owns one
connection per send and closes it before returning; it has no Close method or
idle connections. Mailer never closes injected transports. Independent instances
and explicit dependency injection are supported; there is no default singleton.

| Option | Type | Default | Constraint / meaning |
| --- | --- | --- | --- |
| From | string | empty | Required on each message if absent here; individual RFC 5322 mailbox |
| Transport | Transport | none | Required; nil and typed nil rejected |
| Templates | *Templates | nil | Optional immutable compiled definitions |
| Timeout | time.Duration | 30s | One overall deadline for Send or SendTemplate, including rendering/preparation/submission |
| MessageIDDomain | string | gomnium.local | Validated ASCII DNS domain for generated Message-IDs |
| MaxMessageBytes | int | 10 MiB | Positive, at most 64 MiB; includes encoded MIME headers/bodies/attachments |
| MaxAttachmentBytes | int | 5 MiB | Positive, at most MaxMessageBytes; raw bytes per attachment |

Zero selects defaults. Negative values fail. Smaller total limits must also set
an appropriate attachment limit. Encoding has overhead: a 5 MiB attachment needs
roughly 7 MiB in MIME. Preparation holds a bounded MIME snapshot in memory and
reads caller attachment bytes without copying each input buffer. The complete
encoded snapshot is detached. Caller-owned slices, data, template values and
filesystem implementations must not be mutated concurrently with use. Independent
calls may run concurrently if the injected transport supports it.

## Operation deadlines and Message-ID

SendTemplate establishes the Mailer timeout before template selection and carries
that same deadline through subject/text/HTML rendering, attachment/MIME preparation
and transport submission. It never resets the budget after rendering or extends a
shorter caller deadline. Cancellation/deadline errors prevent subsequent stages;
rendering failures never submit a partial message. Direct Send keeps its existing
whole-operation deadline. RenderTemplate and Templates.Render are separate rendering
operations that use their supplied context; if you manually RenderTemplate then Send
or Enqueue, use an application context deadline to bound the combined operations.

Rendering checks cancellation before selection, between template stages, at output
writes and before returning the rendered message. It runs synchronously and creates
no template goroutines. Go template methods/functions can block: context cancellation
cannot forcibly interrupt arbitrary application code. Such functions must be bounded
or observe a context supplied by the application. After a blocked function returns,
an expired operation fails without starting SMTP. Transports must cooperate with
context; the built-in SMTP transport enforces socket deadlines/cancellation.

Set `Options.MessageIDDomain: "mail.example.com"` to use an application-controlled
Message-ID domain. Validation accepts dotted ASCII DNS names (punycode allowed), at
most 253 bytes with 1–63-byte LDH labels, no leading/trailing hyphens, and no IP literals,
ports, trailing dot, whitespace or header content. ASCII letters canonicalize to
lowercase. This is syntax validation, not DNS lookup or ownership verification.
UUID IDs remain unique across messages and one ID is shared by all recipients of
that message. Empty configuration retains `gomnium.local` for compatibility; no
server hostname or per-message From domain is inferred. Message has no explicit
Message-ID field; prepared/custom Delivery IDs are not rewritten by SMTP. Queue
snapshots preserve their existing Message-ID byte-for-byte across restart/retries,
including jobs created before a domain configuration change.

## Message: addresses, bodies and headers

```go
message := mailer.Message{
    From: "Jöhn Doe <john@example.com>",
    To: []string{"alice@example.com", "Bob <bob@example.com>"},
    Cc: []string{"accounts@example.com"}, Bcc: []string{"audit@example.com"},
    ReplyTo: []string{"support@example.com"},
    Subject: "Invoice — October", Text: "Your invoice is attached.",
    HTML: "<p>Your invoice is attached.</p>",
}
err := mail.Send(ctx, message)
```

Addresses are strings containing one mailbox, optionally with a display name;
comma-separated lists are not accepted as a single element. At least one To, Cc
or Bcc address is required. V1 supports ASCII envelope mailboxes and international
display names/subjects through MIME encoding; SMTPUTF8 addresses are rejected.
Headers reject control characters and invalid UTF-8. Subject is at most 4096 bytes;
addresses at most 1024 bytes each; the combined To/Cc/Bcc/ReplyTo count is at most
100. These are resource limits, not a campaign facility.

Header order and repeated addresses within each list are preserved. The envelope
contains each exact mailbox once across To, Cc and Bcc, in first-seen order.
Mailbox case is preserved and never folded. Bcc is absent from MIME headers;
its private recipients still reach the transport envelope. ReplyTo affects headers,
not recipients. From supplies both the visible sender and SMTP envelope sender.
Empty bodies are allowed. Text plus HTML creates multipart/alternative; either
can also be sent alone. Caller-provided HTML is trusted source, not sanitized HTML.

## Templates: NewTemplates, LoadTemplates and SendTemplate

```go
templates, err := mailer.NewTemplates(map[string]mailer.Template{
    "welcome.en": {
        Subject: "Welcome {{.Name}}",
        Text: "Hello {{.Name}}, open {{.URL}}",
        HTML: `<p>Hello {{.Name}}</p><a href="{{.URL}}">Continue</a>`,
    },
})
if err != nil { return err }
mail, err := mailer.New(mailer.Options{
    From: "no-reply@example.com", Transport: transport, Templates: templates,
})
if err != nil { return err }
err = mail.SendTemplate(ctx, "welcome.en",
    mailer.Message{To: []string{"john@example.com"}},
    map[string]any{"Name": "John", "URL": "https://example.com/welcome"},
)
```

`SendTemplate(ctx, name, base, data) error` replaces Subject/Text/HTML only. Base
Message retains From, recipients, ReplyTo and attachments. `RenderTemplate(ctx,
name, base, data) (Message, error)` renders without sending, for optional enqueueing.
Rendering errors prevent sending. `Templates.Render(ctx, name, base, data, max)`
also works independently. Compiled definitions are immutable and concurrent.
Names are exact application-selected identifiers; choose `welcome.de` using your
own Locale selection. Mailer neither imports Locale nor stores translations.

Subject/text use text/template; HTML uses html/template's contextual escaping.
Missing map keys, invalid definitions and execution failures return ErrTemplate
without source, variables or internal diagnostics. Struct data must have referenced
exported fields. Templates are trusted application code; only pass application-owned
values and pure methods. Never convert untrusted values to template.HTML, URL,
JS or other trusted template types. Template evaluation is not a sandbox for
untrusted Go methods; context checks happen at output writes. Definitions are
limited to 256 templates and 1 MiB of source per template; output is bounded.
Rendered subject controls are rejected during Prepare/Send. Do not include a final
newline in subject source files.

```go
//go:embed templates/*
var templateFS embed.FS

templates, err := mailer.LoadTemplates(templateFS, map[string]mailer.TemplateFiles{
    "welcome.en": {Subject: "templates/welcome.subject", Text: "templates/welcome.txt", HTML: "templates/welcome.html"},
})
```

LoadTemplates reads only explicitly named regular files, bounded to 1 MiB each.
Empty filenames mean empty source. Use embed.FS, os.Root.FS() or another trusted
fs.FS. No directory scanning, global registry or identifier-to-path interpolation
occurs. [Complete invoice example](#invoice-email-templates-pdf-and-optional-queue).

## Attachments

```go
message.Attachments = []mailer.Attachment{{
    Filename: "invoice.pdf", ContentType: "application/pdf", Data: pdfBytes,
}}
root, err := os.OpenRoot("/srv/app/invoices")
if err != nil { return err }
defer root.Close()
attachment, err := mailer.AttachmentFile(ctx, root.FS(), "invoice-123.pdf", 5<<20)
if err != nil { return err }
message.Attachments = append(message.Attachments, attachment)
```

AttachmentFile snapshots an explicit authorized relative regular file and closes
its owned file on every path. The application owns the supplied FS/root. Its
positive max is capped at 64 MiB. Missing/unreadable resources return ErrAttachment;
size overflow returns ErrLimit. A growing file cannot bypass the read bound. File
errors do not disclose paths. Paths are never opened implicitly during Send.
Applications must authorize which files may be read; fs.ValidPath alone is not a
symlink boundary. Prefer os.Root for disk confinement.

Filenames are mandatory, at most 255 bytes, with no path separators or controls;
Unicode names use MIME encoding. Normal attachments retain their relative order;
inline parts are grouped separately according to MIME related-part structure, so
there is no total order across normal and inline dispositions. ContentType defaults to application/octet-stream;
when supplied it must be a valid media type without parameters. At most 32
attachments are allowed. ContentID sets inline disposition; use a bare ASCII ID
such as `logo@example.com` and reference `cid:logo@example.com` in HTML. Multiple
attachments and inline images can coexist with alternative bodies. No caller
readers are closed because streaming readers are not part of v1's bounded API.

## Transport and API reference

```go
type Transport interface {
    Send(context.Context, mailer.Delivery) error
}
```

Implement Send directly, or use mailer.TransportFunc. Delivery contains From,
Recipients (including private Bcc), MessageID and Data (encoded MIME). Only prepared
trusted snapshots should be passed to transports. Treat bytes and slices as
read-only, honor context and do not retain them beyond Send. Implementations must
document concurrency and lifecycle; application constructors own shutdown. A
cooperative custom transport is required for timeout and queue lease guarantees.
Do not log Delivery, its envelope or SMTP credentials.

| Operation | Result |
| --- | --- |
| New(Options) | *Mailer, error; immutable configuration |
| Mailer.Send(ctx, Message) | error; immediate submission |
| Mailer.Prepare(ctx, Message) | Delivery, error; detached bounded snapshot, no network |
| NewTemplates(map[string]Template) | *Templates, error; compile trusted sources |
| LoadTemplates(fs.FS, map[string]TemplateFiles) | *Templates, error; explicit files |
| Mailer.RenderTemplate(ctx, name, base, data) | Message, error; no submission |
| Mailer.SendTemplate(ctx, name, base, data) | error; render then send |
| AttachmentFile(ctx, fs.FS, path, max) | Attachment, error; bounded snapshot |

Use errors.Is for ErrInvalid, ErrLimit, ErrTemplate, ErrAttachment and context
errors. MIME writer errors can wrap ErrLimit/context errors. Built-in SMTP returns
safe *Failure values (Kind and optional reply Code). Queue status stores only the
allowlisted category, never raw error strings. Immediate sends have no persistent
status; use the [optional queue](queue/README.md) for inspectable outgoing jobs.

## Security, testing and Gofer migration

Keep SMTP secrets in application configuration/environment or a secret store;
never log configuration structs. TLS modes are explicit and certificate checks
cannot be disabled. Plaintext requires an explicit unauthenticated trusted relay.
HTML escaping applies to dynamic template values, not arbitrary caller HTML.
Use application authorization for attachments and queue status access. Message
bodies, recipients and attachments may contain personal data. See [queue privacy
and retention](queue/README.md#privacy-retention-and-deletion).

Tests use TransportFunc and loopback SMTP fixtures; they never send external mail.
Real PostgreSQL integration requires trusted dev/CI. MIME and SMTP use MIT-licensed
`github.com/wneessen/go-mail v0.8.1`, rather than retaining legacy go-gomail. The
project license gate checks its resolved normal/integration dependency graphs.

Gofer's New(to, from, subject, body, attachments...) performed a send using global
Server configuration and assumed implicit TLS from port 587/465. Gomnium New
constructs an independent Mailer and Send accepts context. Default From and
multiple recipients remain straightforward; Text, HTML, CC/BCC, ReplyTo, compiled
templates, inline attachments and optional durable status are explicit. File
attachments are snapshotted from an authorized FS, rather than storing paths.
Nl2Br is not retained: use a text body, authored HTML, or CSS white-space rules
inside a trusted HTML template; never mark untrusted text safe to add line breaks.


## Detailed reference

- [Invoice email: templates, PDF and optional queue](#invoice-email-templates-pdf-and-optional-queue)

## Invoice email: templates, PDF and optional queue

This complete function composes an invoice from immutable embedded templates. The
application supplies its authorized PDF bytes and chooses direct **or** queued
submission. It does not send twice. The [compiled example](example_test.go) uses
the same API; executable examples use a fake transport and send no real email.

Create these files beside your application source:

`templates/invoice.subject` (no trailing newline):

```text
Invoice {{.Number}}
```

`templates/invoice.txt`:

```text
Dear {{.Name}}, invoice {{.Number}} is attached.
```

`templates/invoice.html`:

```html
<p>Dear {{.Name}}, invoice <strong>{{.Number}}</strong> is attached.</p>
```

```go
package invoices

import (
    "context"
    "database/sql"
    "embed"
    "os"

    "github.com/gomnium/gomnium/mailer"
    "github.com/gomnium/gomnium/mailer/queue"
    queueorm "github.com/gomnium/gomnium/mailer/queue/orm"
    "github.com/gomnium/gomnium/mailer/smtp"
)

//go:embed templates/*
var files embed.FS

// Send receives an application-owned pool only when queued is true.
// Construct/cache this configuration once in a real application, then inject it.
func Send(ctx context.Context, db *sql.DB, pdfBytes []byte, queued bool) error {
    templates, err := mailer.LoadTemplates(files, map[string]mailer.TemplateFiles{
        "invoice.en": {
            Subject: "templates/invoice.subject",
            Text: "templates/invoice.txt", HTML: "templates/invoice.html",
        },
    })
    if err != nil { return err }
    transport, err := smtp.New(smtp.Options{
        Host: "smtp.example.com", Port: 587, TLSMode: smtp.STARTTLS,
        Username: "application", Password: os.Getenv("SMTP_PASSWORD"),
    })
    if err != nil { return err }
    mail, err := mailer.New(mailer.Options{
        From: "Billing <billing@example.com>", Transport: transport, Templates: templates,
    })
    if err != nil { return err }
    base := mailer.Message{
        To: []string{"john@example.com"},
        Attachments: []mailer.Attachment{{
            Filename: "invoice-123.pdf", ContentType: "application/pdf", Data: pdfBytes,
        }},
    }
    values := map[string]any{"Name": "John", "Number": "INV-123"}
    if !queued { return mail.SendTemplate(ctx, "invoice.en", base, values) }
    message, err := mail.RenderTemplate(ctx, "invoice.en", base, values)
    if err != nil { return err }

    // Apply the queue's reviewed Atlas migrations in deployment before this call.
    store, err := queueorm.New(queueorm.Options{DB: db, Dialect: "postgres"})
    if err != nil { return err }
    outbox, err := queue.New(queue.Options{Mailer: mail, Store: store})
    if err != nil { return err }
    job, err := outbox.Enqueue(ctx, message, "invoice:INV-123:v1")
    if err != nil { return err }
    _ = job.ID // retain this opaque ID in authorized application state
    return nil
}
```

For the queued branch, the application separately constructs a Worker with the
same SMTP transport and store, then explicitly invokes ProcessOnce. The direct
SendTemplate branch uses one Mailer deadline for rendering and sending; the
separate RenderTemplate/Enqueue branch uses the caller context for its combined
budget. See [queue
setup and Scheduler composition](queue/README.md). Enqueue returns before SMTP
submission; direct Send waits for transport acceptance. Neither confirms actual
recipient delivery. The queued attachment/MIME snapshot survives restart and does
not change when the template or original PDF buffer changes. Queued MIME must fit
the configured encoded-MIME limit (2 MiB default, at most 32 MiB). For several
PDFs, configure MaxPayloadBytes on both queue.Options and queueorm.Options and
raise the independent Mailer/per-attachment limits as needed. Base64 and MIME
overhead count toward the bound; see the queue reference for calculations.
