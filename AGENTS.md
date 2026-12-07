# AGENTS.md

## Open issues

### Connector commands are neither signed nor sealed

Registration is closed: a connector is registered by a person, and
`internal/integrations/connectors` acts only on heartbeats signed with
the keys derived from that registration (`wire/`). The command path is
not: `rpc_client.go` still sends plain request/reply messages, so
whoever holds RabbitMQ credentials can send a connector a command or
answer one.

Fix to apply before commands carry secrets: send every command as a
signed task and take every answer as a signed result (`wire.Sign` /
`wire.Read`), with the target — address and credentials — sealed for the
one connector it goes to (`wire.SealTarget`).

### The HTTP API has no authentication

`POST /api/v0/connector-instances` hands out a registration string to
whoever can reach the API, like every other route under `/api/v0`.
"Registered by a person" holds only as far as the network in front of
the backplane does.
