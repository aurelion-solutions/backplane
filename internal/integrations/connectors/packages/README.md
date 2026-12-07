# connectors/packages

Keeps the files connectors ask the backplane for, and hands one to the
connector that asks.

Some connectors install software on the machines they reach: an agent,
a scanner. They do not carry those files; the backplane does. A
**package** is one such file, known by the SHA-256 of its content. What
a file is for — which system, which architecture — is its caller's to
know: nothing here reads a name or a content.

## How a connector gets one

```
connector                         backplane
   │  fetch {sha256, instance}  ──►  results exchange
   │                                 is it registered? signed? fresh?
   │  ◄── package part 1 of N        packages exchange,
   │  ◄── package part 2 of N        key <connector>.<instance>
   │  ◄── …
   checks the hash of the whole
```

- The task that needs a file names it in its input by hash and size.
  Whoever sends the task reads the list here and puts it there.
- The parts go to the one instance that asked. It opens a queue of its
  own before it asks; a part nobody waits for is dropped.
- A package that is not kept is answered with one message, part 0 of 0,
  so the connector says so at once instead of waiting.
- A fetch is answered now or not at all. If the database or the broker
  is away, the connector waits its minute and reports that the package
  did not come.

## What is kept

| Table | Row |
|---|---|
| `connector_packages` | One per file: `sha256`, the name it came with, its size, the content, when it was added. |

The same content added twice is kept once, under its first name. A file
is 64 MiB at most (`MaxBytes`); a part carries one mebibyte
(`PartBytes`).

## Trust

`Service.Answer` answers a fetch only when:

- its sender is a registered connector and it is signed with that
  connector's registered key;
- it was sent within five minutes (`wire.MaxSkew`).

Anything else is `ErrFetchRefused` and nothing is sent. Every part is
signed with the backplane's key, and the connector checks the hash of
the whole against the one it asked for.

## HTTP

| Method | Path | |
|---|---|---|
| `POST` | `/api/v0/connector-packages` | multipart form, part `file` → `201` |
| `GET` | `/api/v0/connector-packages` | what is kept, newest first, no content |
| `DELETE` | `/api/v0/connector-packages/:sha256` | `204` |
