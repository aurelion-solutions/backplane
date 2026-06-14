<!--
SPDX-FileCopyrightText: 2026 Michael Abramovich

SPDX-License-Identifier: BUSL-1.1
-->

# core/crypto

The platform's symmetric envelope for secrets that must be **recoverable at
rest** — values a hash cannot protect because the system needs the plaintext
back later (a TOTP shared secret, an upstream connector's API key).

Passwords do **not** belong here. Those are one-way (bcrypt, see
[`auth_password`](../../engines/auth_password/)) and never decrypted. If you can
hash it, hash it — reach for `crypto` only when you genuinely have to read the
value back.

## What lives here

| File | Role |
|---|---|
| `crypto.go` | `Cipher` (`Seal` / `Open`), `NewCipher(key)`, `NewEphemeralKey()`. |
| `crypto_test.go` | Round-trip, wrong-key / tamper / truncation rejection, nonce uniqueness. |

## Scheme

AES-256-GCM, a fresh random 96-bit nonce per message. The wire form is
`base64( nonce ‖ ciphertext+tag )` — the nonce is prepended, so one opaque
string carries everything `Open` needs. GCM is authenticated: a tampered or
truncated blob fails to open rather than returning garbage.

```go
c, _ := crypto.NewCipher(key)       // key MUST be exactly 32 bytes
blob, _ := c.Seal("totp-secret")    // → base64 string, safe to store in PG
plain, err := c.Open(blob)          // → "totp-secret", or ErrDecrypt
```

## The key

A 32-byte secret supplied at boot from the secret manager — **never** stored
beside the ciphertext, never in git. `NewEphemeralKey()` is a dev-only
fallback when none is configured: it returns a random key, so anything sealed
with it is unreadable after a restart. That's the point — it surfaces a
missing key as data loss in dev instead of a silent insecure default in prod.

## Error discipline

Every open failure — wrong key, tampered ciphertext, truncated blob, bad
base64 — collapses to the single `ErrDecrypt`. Deliberately indistinct: a
caller (and an attacker) learns "it didn't open", never *why*, so the type is
no decryption oracle.

`Cipher` holds an immutable AEAD and is safe for concurrent use.
