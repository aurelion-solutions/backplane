<!--
SPDX-FileCopyrightText: 2026 Michael Abramovich

SPDX-License-Identifier: BUSL-1.1
-->

# inventory/mfa_factors

A human's second-factor credentials — today one TOTP authenticator per
user. Persistence only (model + repository, no routes): the
[`auth_mfa`](../../engines/auth_mfa/) engine owns the TOTP / status rules
behind a narrow port.

## Table `mfa_factors`

| Column | Notes |
|---|---|
| `id` | uuid pk |
| `tenant_id`, `subject_id` | tenant + the directory user (no Principal FK — reconciliation boundary) |
| `type` | `totp` today |
| `secret_sealed` | **AES-256-GCM ciphertext** of the TOTP shared secret — never plaintext, never a hash (a hash can't regenerate codes). Sealing key from the secret manager, never beside the row |
| `status` | `pending` (enrolled, not yet proven) → `active` (a code confirmed possession) |
| `created_at`, `confirmed_at`, `last_used_at` | lifecycle / audit |

Unique on `(tenant_id, subject_id, type)` — one factor of a type per user.
`Upsert` re-enrols by replacing with a fresh `pending` row (re-enrol resets
until a code confirms). Migration `20260608130000_mfa_factors` (no seed —
factors are created by enrolling).

## Why sealed, not hashed

A password is verified by hashing the input and comparing (one-way). A TOTP
code is verified by **recomputing** it from the shared secret, so the
secret must be recoverable. It is therefore encrypted at rest
([`core/crypto`](../../core/crypto/)), not hashed — the one place in the
auth domain where a secret is decryptable, and the reason the sealing key is
kept in the secret manager.
