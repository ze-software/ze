---
journal: escape-hatch-scoped-wider-than-its-justification 2026-12-22
topic: Security
found-by: review
---

## Before

A Ze that ran the MCP server, the REST or gRPC API, or gNMI on a loopback
address could serve callers that had not logged in. MCP and gNMI had an
`auth-mode none`. MCP also used it when neither `auth-mode` nor a secret was set.
REST and gRPC started with no user and no token configured.

On REST, gRPC and gNMI, such a caller could read the router's state and running
configuration, and could change nothing. MCP had no such limit. On a router with
no authorization profile defined or named, and no TACACS+ command authorization,
the caller could run commands that change the router. On any other router, MCP
refused every command from a caller with no name.

## After

MCP, REST, gRPC and gNMI give no access to a caller that did not log in, on
loopback too, reads included. `auth-mode none` is gone from MCP and gNMI, and
`ze config validate` refuses it. MCP, REST and gRPC do not start without a
credential: the rest of Ze keeps running, and the log names the setting to add.
A commit on a running router that would leave one of them without a credential is
refused.

Before an upgrade, set `environment mcp auth-mode secret` with
`environment mcp secret`, or `environment api-server token`, and give the value
to each client. `ze start --mcp` takes `--mcp-token`.

Seven MCP environment variables that Ze listed and never read are gone:
`ze.mcp.auth-mode`, `ze.mcp.bind-remote`, `ze.mcp.oauth.authorization-server`,
`ze.mcp.oauth.audience`, `ze.mcp.oauth.required-scopes`, `ze.mcp.tls.cert` and
`ze.mcp.tls.key`. Set these in the configuration.

## Corrects

none

## Exposure

Exposed: a router with MCP or gNMI in `auth-mode none`, even with a secret
configured beside it; with MCP enabled and neither `auth-mode` nor a secret; or
with REST or gRPC enabled and neither a user nor a token. Any local process, and
anyone with a tunnel that ended on the router, could read its state. Through MCP
they could also change it, when the router had no authorization profile and no
TACACS+ command authorization.

Not exposed: gNMI in its default `auth-mode user`, a service that checked a
credential, and a router that ran none of the four. Ze already refused a listener
without a login on any address outside loopback.

## Upstream

none

## Asked by

none
