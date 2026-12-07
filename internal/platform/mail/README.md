# mail

Transactional-email delivery through pluggable backends, in the same
shape as `platform/siem`, `platform/storage`, `platform/secretmanagers`,
`platform/llm` — interface + factory + one file per backend.

This is the transport behind one-time emails: magic-link sign-in, OTP,
password-reset, invites. It is *not* a marketing / campaign tool.

## Interface

```go
type Sender interface {
    Send(ctx context.Context, msg Message) error
}

type Message struct {
    From    Address   // sender; SMTP fills a configured default if empty
    To      []Address
    Subject string
    Text    string    // plain-text body
    HTML    string    // optional; with Text → multipart/alternative
}
```

`Message.Validate()` rejects a message with no recipient, no sender, or
an empty body (`ErrInvalidMessage`). Every backend validates before
touching a transport.

Consumers depend only on `Sender` — e.g. the magic-link delivery adapter
holds a `mail.Sender` and never learns which provider is behind it.

## Providers

| Name | File | Status |
|---|---|---|
| `file` | `file.go` | wired — dev outbox, one `.eml` file per message |
| `smtp` | `smtp.go` | wired — plain SMTP via the standard library |
| `resend` | `resend.go` | stub |
| `postmark` | `postmark.go` | stub |
| `ses` | `ses.go` | stub |
| `sendgrid` | `sendgrid.go` | stub |
| `mailgun` | `mailgun.go` | stub |

Stubs embed `Stub{}` — every method returns `ErrNotImplemented`. The
operator can still name a stub in config; boot fails fast with
`ErrNotImplemented` instead of "unknown provider".

### `file` — the dev backend

Instead of talking to a mail server it writes each message as a
self-contained RFC 5322 `.eml` file into a local outbox directory
(`../infra/local/.mail` by default, i.e. `<monorepo>/infra/local/.mail`).
Open one in any mail client (`open <monorepo>/infra/local/.mail/*.eml`) to
see the rendered email, or grep it for the magic link / OTP. Filenames
sort chronologically (`<UTC timestamp>-<id>.eml`). Nothing is delivered —
do not use in production.

### `smtp` — the universal real backend

The vendor-neutral transport: any server (Postfix, a corporate relay, or
a hosted provider's SMTP endpoint) speaks it. PLAIN auth over STARTTLS
when a username is configured; unauthenticated relay otherwise. The MIME
body is built by `message.go` (single-part for text- or HTML-only,
`multipart/alternative` for both).

The hosted APIs (Resend, Postmark, SES, SendGrid, Mailgun) are stubs
until a real client is ready to use one — at which point the SMTP
endpoints those vendors also expose work through the `smtp` provider in
the meantime.

## Factory

`Factory` is a name → `Constructor` registry. Backends register their
implementation once; the active profile's `Config` is supplied at `Get`
time (same shape as `platform/llm`'s `Get(name, Config)`):

```go
mf := mail.NewFactory()
mail.RegisterFile(mf)
mail.RegisterSMTP(mf)
mail.RegisterResend(mf)
// …

// composition root resolves the active profile from config, then:
sender, err := mf.Get(profile.Backend, mail.Config{
    From:       mail.Address{Name: "Glyph", Email: "no-reply@glyph.example"},
    OutboxDir:  profile.OutboxDir,                  // "file"
    SMTP:       mail.SMTPConfig{Host: "…", Port: 587, Username: "…", Password: secret},
    APIKey:     profile.APIKey,                      // hosted-API backends
})
```

`Config` is one struct carrying every backend's coordinates; each
constructor reads only the fields it needs. Safe for concurrent use.

The selecting config (`core/config.Mail`) mirrors LLM: a set of named
**profiles** plus the active one, so an operator defines several mail
setups and flips between them by name (or the `AURELION_MAIL_PROVIDER`
env override) with no code change.

## What this package does NOT do

- Templates. The caller renders subject + bodies; a `Message` is opaque
  content.
- Retries / queueing. Delivery is one synchronous `Send`. Durable retry
  belongs to the worker that calls it, not the transport.
- Bounce / open / click tracking. That is a hosted-provider concern,
  surfaced (if ever) through that provider's own API, not this contract.
- Marketing sends. Wrong tool — this is one-message transactional only.
