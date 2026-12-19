# MCP Integration

<!-- source: internal/component/mcp/tools.go -- MCP tool dispatch primitives -->
<!-- source: internal/plugins/help/help_ai.go -- ze help ai output -->

Ze includes an MCP (Model Context Protocol) server that lets AI assistants
control BGP operations. The server runs inside the daemon and wraps the
same command dispatcher used by the CLI and web interface.

## Starting the MCP Server

**CLI flag:**
```bash
ze start --mcp 9718
ze --mcp 9718 config.conf
```

**Config file:**
```ze
environment {
    mcp {
        enabled true;
        server main {
            ip 127.0.0.1;
            port 9718;
        }
    }
}
```

A server entry that omits `port` binds 8080, the default the YANG declares. A
server entry that omits `ip` binds 127.0.0.1. An `mcp` block with no `server`
entry at all binds 127.0.0.1:8080.

**Environment variable:**
```bash
export ze_mcp_listen=127.0.0.1:9718
# or simply:
export ze_mcp_enabled=true  # defaults to 127.0.0.1:8080
```

Precedence: CLI > environment variable > config file.

The MCP server defaults to loopback. `bind-remote true` enables a configured
non-loopback address, with authentication required. See
[remote-access.md](../remote-access/index.md) for native TLS and tunnel deployments.

`environment mcp` also accepts `allow-from` and `deny-from` from
`policy:source-access` to filter client connections at `Accept` before HTTP
(`ze_mcp_source_refused_total`), including when started via environment
variables. Source access lists never relax authentication or TLS rules. See
[Service source access lists](https://github.com/ze-software/ze/blob/main/docs/guide/source-access-lists.md).
<!-- source: internal/component/mcp/yang/ze-mcp-conf.yang -- uses policy:source-access -->
<!-- source: internal/component/mcp/metrics.go -- CountSourceRefusal -->

## Authentication

<!-- source: internal/component/mcp/auth.go -- AuthMode enum + Identity -->
<!-- source: internal/component/mcp/bearer.go -- secret / secret-list strategies -->
<!-- source: internal/component/mcp/oauth.go -- OAuth 2.1 resource-server strategy -->

MCP supports four authentication modes selected by `environment.mcp.auth-mode`:

| Mode | Use case | Config |
|------|----------|--------|
| `none` | Loopback dev / tunnel-only deployments | No extra leaves |
| `secret` | Single shared secret, one trusted caller | `secret` leaf (+ TLS on non-loopback) |
| `secret-list` | Per-identity secrets, many callers, per-identity scopes | `identity[]` list (+ TLS on non-loopback) |
| `oauth` | OAuth 2.1 resource server, external AS manages identities | `oauth` container (+ TLS on non-loopback) |

Identity is established per request: every POST presents its own credential and
every POST is checked. There is no session identifier that can serve as a second
credential. OAuth tokens are validated locally, so revocation at the
authorization server is not an immediate per-token revocation mechanism in Ze.

<!-- source: internal/component/mcp/streamable.go -- authenticate, called from handlePOST -->

`auth-mode none` is not a bypass. It is an authenticator that accepts every
caller as an anonymous identity, so even an unauthenticated deployment runs the
same uniform code path.

<!-- source: internal/component/mcp/bearer.go -- noneAuthenticator.Authenticate -->

### secret (single shared secret)

```ze
environment {
    mcp {
        enabled true;
        auth-mode secret;
        secret my-shared-secret;
        server main { ip 127.0.0.1; port 9718; }
    }
}
```

Env var `ze.mcp.secret` and CLI flag `--mcp-token` supply the same shared
secret. Clients send it in the RFC 6750 header `Authorization: Bearer <secret>`.
The `secret` leaf is `ze:sensitive` -- masked in `show config` output. A
`secret` leaf set without an explicit `auth-mode` infers `secret`.

### secret-list (per-identity secrets)

```ze
environment {
    mcp {
        enabled true;
        auth-mode secret-list;
        identity alice { secret alice-secret; scope [ mcp.read mcp.write ]; }
        identity bob   { secret bob-secret;   scope [ mcp.read ]; }
        server main { ip 127.0.0.1; port 9718; }
    }
}
```

Each identity's secret is compared constant-time. The matching entry's name and
scopes become the authenticated identity for that one request. When an identity
declares one or more `scope` entries, Ze enforces them on requests with `"method": "tools/call"` before
running any command or starting a background task: `mcp.read` authorizes
read-only tools and commands, `mcp.write` authorizes mutating tools and
commands, and `mcp.admin` authorizes both. A call lacking the required scope
returns HTTP `403` with `WWW-Authenticate: Bearer ... error="insufficient_scope"`.
An identity with no `scope` entries imposes no scope restriction. The
`oauth required-scopes` list applies in `oauth` mode only, and it never gates a
secret-list identity. Changing an identity, its secret or its scopes requires a
daemon restart.

Ze decides the scope from the command the call runs. For a generated tool that
is the tool's command with its `action`, its parameters, its free-text
`arguments` and its `pipe` list. An `arguments` value that turns a read-only
command into a mutating one, a `| save`, or a command Ze does not recognize
needs `mcp.write`.

### oauth (OAuth 2.1 resource server)

```ze
environment {
    mcp {
        enabled true;
        bind-remote true;
        auth-mode oauth;
        oauth {
            authorization-server https://auth.example/;
            audience             https://mcp.example/mcp;
            required-scopes      [ mcp.admin ];
        }
        tls {
            cert /etc/ze/mcp.pem;
            key  /etc/ze/mcp.key;
        }
        server main { ip 0.0.0.0; port 443; }
    }
}
```

Tokens are validated locally: RS256 / RS384 / RS512 / ES256 / ES384 signatures
are verified against JWKS fetched from the authorization server's RFC 8414
metadata document. HS* (HMAC) and `alg: none` are always rejected.
`iss` and `aud` match the configured identifiers exactly, including case,
ports, path escaping, query, and trailing slash. Ze does not normalize
Unicode or URL spellings. The `exp` / `nbf` checks allow 60 s leeway, and
the token must carry every required scope.

<!-- source: internal/component/mcp/jwt.go -- audClaim.Matches, verifyJWT -->

Discovery uses HTTPS for both the authorization-server metadata and `jwks_uri`,
including every redirect. Certificates are checked against the system trust
store. The metadata response must be a `200 application/json` object with an
`issuer` exactly equal to `authorization-server`. If discovery or key loading
fails, the MCP listener does not start. A JWKS that includes encryption keys
must label every key with `use`, and Ze uses only signing keys to verify tokens.

<!-- source: internal/component/mcp/as_metadata.go -- fetchASMetadata, oauthHTTPClient -->
<!-- source: internal/component/mcp/jwks.go -- parseJWKSDocument -->
<!-- source: cmd/ze/hub/service_mcp.go -- startMCPServer -->

The JWKS cache expires after 15 minutes. A request with a known key still
triggers refresh after expiry, and a failed refresh cannot authorize a token
with expired keys. Refresh attempts are limited to one per 30 seconds, and
concurrent misses wait for the active refresh.

<!-- source: internal/component/mcp/jwks.go -- LookupJWK, fetchIfAllowed -->

Ze reads the plain JSON `issuer` and `jwks_uri` fields. It does not consume
signed metadata, use token introspection, or act as an authorization server.
The discovery suffix is fixed at `/.well-known/oauth-authorization-server`,
inserted before the issuer's path. An OpenID Connect-only server that publishes
only the older appended discovery path cannot be used with this configuration.

<!-- source: internal/component/mcp/as_metadata.go -- fetchASMetadata, asMetadataURL -->

`ze config validate` and config reloads refuse inconsistent MCP configurations
(`secret`, `secret-list`, or `oauth` without TLS on a remote bind, `oauth`
without `authorization-server`, or `bind-remote` without authentication). At
`ze start`, an unparseable `ze.mcp.listen` or an inconsistent `environment mcp`
block leaves only MCP down while Ze and its other services keep running. A
non-loopback listener without authentication or TLS leaves only the breaching
address down, whatever supplied its address
([Remote management listener guard](../../authentication/index.md#remote-management-listener-guard)).
In each case, Ze logs an error with the fix and reports it in `ze doctor` under
`doctor-service-not-started`. See [`ai/rules/protocol.md`](https://github.com/ze-software/ze/blob/main/ai/rules/protocol.md)
for the exact-or-reject contract.

<!-- source: cmd/ze/hub/main.go -- runYANGConfig -->
<!-- source: cmd/ze/hub/source_access.go -- planMCPStartup -->
<!-- source: cmd/ze/hub/mgmt_guard.go -- filterMgmtListener, mcpMgmtListener -->
<!-- source: cmd/ze/hub/service_not_started.go -- reportServiceNotStarted, listenUnreadable, blockUnservable -->

RFC 9728 metadata: when `auth-mode oauth`, the server publishes a document
listing the authorization server(s) and supported scopes. Its path is the
well-known suffix inserted between the host and the path of the resource
identifier (`audience`): an audience of
`https://mcp.example/mcp` publishes at
`https://mcp.example/.well-known/oauth-protected-resource/mcp`, and
`https://mcp.example/` at `https://mcp.example/.well-known/oauth-protected-resource`.
Only the slash that ends the host is dropped, so `https://mcp.example/mcp/`
keeps its trailing slash and publishes at
`https://mcp.example/.well-known/oauth-protected-resource/mcp/`.
The 401 challenge names that URL in `resource_metadata`, so clients discover
the AS through it. Set `audience` to the URL clients use for the MCP endpoint:
a client checks the `resource` field against its own URL (RFC 9728 Section 3.3).

The resource identifier must use HTTPS and contain no fragment. If it includes
a query, the metadata URL retains that query. Escaped path segments remain
distinct: `/tenant%2Fadmin` does not become `/tenant/admin`. The published
`resource` value keeps the configured spelling and never comes from the request
Host header. Ze publishes plain JSON metadata and does not advertise resource
response-signing keys or algorithms.

<!-- source: internal/component/mcp/streamable_auth.go -- resourceOriginAndPath -->
<!-- source: internal/component/mcp/streamable.go -- ServeHTTP -->
<!-- source: internal/component/mcp/oauth.go -- writeResourceMetadata -->

### Constant-time comparison

Shared secrets (both `secret` and `secret-list`) use `subtle.ConstantTimeCompare`
so response timing does not reveal which entry matched (or whether any did).
The `secret-list` scan visits every entry regardless of early match.

### Configuration reload

MCP listen addresses can migrate on a configuration reload. Authentication,
OAuth discovery settings and TLS material are fixed when the listener starts.
A reload that changes them, even a secret rotation within the same auth mode,
is rejected with a restart-required error before listener migration. Changing
the `enabled` leaf on a running listener also requires a restart.

A secret supplied by a flag or environment variable keeps its startup
precedence over the config-file secret. Removing the entire MCP block leaves
the existing listener and its credentials in place.

<!-- source: cmd/ze/hub/mgmt_auth_reload.go -- mcpAuthReloader, mcpFixedSettings -->
<!-- source: cmd/ze/hub/service_mcp.go -- mcpServerHandle.Reconfigure -->

### Checking OAuth over HTTP

With the OAuth example above running and its certificate trusted, a conformant
request without credentials must return HTTP 401 and a `WWW-Authenticate`
challenge containing the configured metadata URL:

```bash
curl --silent --show-error --include https://mcp.example/mcp \
  -H 'Content-Type: application/json' \
  -H 'MCP-Protocol-Version: 2026-07-28' \
  -H 'Mcp-Method: tools/list' \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{
        "io.modelcontextprotocol/protocolVersion":"2026-07-28",
        "io.modelcontextprotocol/clientCapabilities":{}}}}'
curl --silent --show-error --include \
  https://mcp.example/.well-known/oauth-protected-resource/mcp
```

The metadata GET must return HTTP 200 with `application/json`, the exact
configured audience in `resource`, and the configured issuer in
`authorization_servers`. It requires no token. Adding a different query to
the metadata URL must return HTTP 404.

For an authenticated check, the authorization server must issue a signed token
with the exact issuer and audience, an unexpired `exp`, a subject, and every
configured required scope. Repeat the POST with
`--header @/path/to/private-authorization-header`, where the mode-0600 file
contains `Authorization: Bearer <token>`. Keeping the credential in that file
avoids placing it in the shell history or process arguments. The response must
be HTTP 200 with a `tools` result. A token expired beyond the 60-second clock
leeway, a signature from an unknown key or a different audience must return
HTTP 401 without echoing token bytes
in the response or audit actor.

For key rotation, publish the replacement signing key before issuing tokens
that name its `kid`; an unknown key can trigger a fetch once the 30-second
minimum interval has elapsed. To check expiry failure, remove a previously
accepted key and make the JWKS endpoint unavailable. Once the 15-minute cache
lifetime ends, even a still-unexpired token using that key must receive HTTP
401. Restoring a valid JWKS permits a later rate-limited refresh to recover.

## Protocol

<!-- source: internal/component/mcp/streamable.go -- ProtocolVersion, Endpoint, ServeHTTP, handlePOST -->
<!-- source: internal/component/mcp/meta.go -- parseRequestMeta and the reserved _meta keys -->
<!-- source: internal/component/mcp/headers.go -- validateStandardHeaders -->

The MCP server speaks JSON-RPC 2.0 over HTTP at protocol revision
`2026-07-28`, and accepts no other revision. Each message is its own HTTP POST
to `/mcp`. The profile is stateless: there is no `initialize` handshake, no
session, no `Mcp-Session-Id`, no GET stream, and no server-initiated request.

A typical exchange is:

1. (Optional) `server/discover` to learn the supported versions and capabilities
2. `tools/list` to discover available tools <!-- doc-links: ignore (JSON-RPC method name, not a path) -->
3. `tools/call` with a tool name and arguments <!-- doc-links: ignore (JSON-RPC method name, not a path) -->

Every POST carries three standard headers plus a `_meta` block **inside
`params`**:

| Header | Required | Must equal |
|--------|----------|------------|
| `MCP-Protocol-Version` | Always | `params._meta["io.modelcontextprotocol/protocolVersion"]` |
| `Mcp-Method` | Always | the body's `method` |
| `Mcp-Name` | `tools/call`, `resources/read`, `prompts/get` | `params.name` (`tools/call`, `prompts/get`) or `params.uri` (`resources/read`) | <!-- doc-links: ignore (JSON-RPC method name, not a path) -->

| `params._meta` key | Required | Purpose |
|--------------------|----------|---------|
| `io.modelcontextprotocol/protocolVersion` | Yes | The revision this request speaks |
| `io.modelcontextprotocol/clientCapabilities` | Yes | What the client supports. Send `{}` for none |
| `io.modelcontextprotocol/clientInfo` | No | Client name and version, for logs and display only |

A minimal conformant request:

```bash
curl -s http://127.0.0.1:9718/mcp \
  -H 'Content-Type: application/json' \
  -H 'MCP-Protocol-Version: 2026-07-28' \
  -H 'Mcp-Method: tools/list' \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{
        "io.modelcontextprotocol/protocolVersion":"2026-07-28",
        "io.modelcontextprotocol/clientCapabilities":{}}}}'
```

Capabilities are declared per request, not once per session. A client declares
task support with the `io.modelcontextprotocol/tasks` identifier under
`clientCapabilities.extensions`, and only there. The bare `tasks` member that
MCP 2025-11-25 used is no longer accepted. That spelling opted into a model
where the client asked for each task individually.

The declaration does two things. It gates the three `tasks/*` methods, which are
refused with `-32021` without it. And it governs whether the server can return a
task handle at all. A client that has not declared the extension still gets its
answer, synchronously, as an ordinary `resultType: "complete"` result. That is
the only gate. `resources/list` and `resources/read` are served to everyone,
because `resources` is a *server* capability and a conformant client has no way
to declare it.

<!-- source: internal/component/mcp/meta.go -- parseClientCapabilities -->
<!-- source: internal/component/mcp/streamable_tools.go -- callTool, failMissingTasksCapability -->

Every successful result carries `resultType: "complete"` and
`_meta["io.modelcontextprotocol/serverInfo"]`.

<!-- source: internal/component/mcp/streamable_tools.go -- ok, resultMeta -->

### Errors

<!-- source: internal/component/mcp/streamable_tools.go -- rpc* codes, failUnsupportedVersion, failMissingTasksCapability -->
<!-- source: internal/component/mcp/streamable.go -- httpStatusForDispatch -->

| Code | HTTP | When |
|------|------|------|
| `-32020` | 400 | A required header is missing, or disagrees with the body |
| `-32021` | 400 | The request needs a capability its `_meta` did not declare. `data.requiredCapabilities` names it |
| `-32022` | 400 | The declared version is not one this server implements. `data.supported` lists what is |
| `-32602` | 400 | A required `params._meta` field is missing or malformed |
| `-32601` | 404 | Unknown method. The 404 lets a client tell a modern server from a legacy one that does not host the endpoint |
| n/a | 405 | GET or DELETE to `/mcp` |

Only `-32601` and `-32021` carry a mandated HTTP status at dispatch time, plus
the three pre-dispatch rejections above (`-32020`, `-32022`, and a malformed
`_meta`) which are all 400. Every other JSON-RPC error, including a `-32602` for
an unknown tool or a bad `taskId`, rides a 200 as JSON-RPC intends.

A legacy client that POSTs `initialize` receives a `-32020`, which names the
protocol version this server does speak. Header validation runs before dispatch,
and the legacy request carries none of the required headers.

<!-- source: internal/component/mcp/headers.go -- initializeEraError -->

### server/discover

<!-- source: internal/component/mcp/discover.go -- serverDiscover, serverCapabilities, instructions -->

`server/discover` is the one call a client can make to learn what the server
speaks, before it commits to anything else. It returns `supportedVersions`,
`capabilities`, and an `instructions` string, with `serverInfo` in the result's
`_meta`.

`capabilities.extensions` names two extensions, each with an empty settings
object: `io.modelcontextprotocol/ui`, the MCP Apps extension, and
`io.modelcontextprotocol/tasks`, the Tasks extension. Advertising the second is
not bookkeeping. A client is entitled to reject a `resultType` it does not
recognize, and it recognizes `task` only because this map says the extension is
supported.

### Result caching

<!-- source: internal/component/mcp/caching.go -- cacheTTLByMethod, cacheScopePrivate -->

Four methods return caching hints, so a client can hold a result instead of
re-fetching it every turn:

| Method | `ttlMs` | `cacheScope` |
|--------|---------|--------------|
| `resources/read` (`ze://` URIs) | `5000` (5 s) | `private` |
| `tools/list` | `60000` (60 s) | `private` | <!-- doc-links: ignore (JSON-RPC method name, not a path) -->
| `server/discover` | `60000` (60 s) | `private` |
| `resources/list` | `3600000` (1 h) | `private` |
| `resources/read` (`ui://` URIs) | `3600000` (1 h) | `private` |

`tools/call` and the three `tasks/*` methods (`tasks/get`, `tasks/update`, <!-- doc-links: ignore (JSON-RPC method name, not a path) -->
`tasks/cancel`) carry no hints. Their results are not cacheable.

There is nothing to configure. The two lifetimes match how the underlying data
changes. Ze rebuilds the tool list from the command registry on every call, and
the UI assets are compiled into the binary. `cacheScope` is always `private`,
which tells shared gateways and caching proxies never to serve one caller's
response to another.

#### Known limitation: a reload takes up to 60 seconds to reach clients

Ze has no push invalidation for the tool list, so `ttlMs` is the only signal a
client gets. **For up to 60 seconds after a config reload, a client can still
offer a command that the reload removed.**

That window is a supported mode, not a defect. The protocol explicitly allows a
server to provide `ttlMs` without a promise of change notifications. The client
then relies on TTL freshness alone.

The window is also self-correcting. A call to a command that no longer exists
returns an error. The protocol names such an error as a reason to re-fetch
early. The stale entry is therefore usually gone after one failed call, not
after the full minute.

If you need a removed command to disappear from a client immediately, restart
the client's MCP connection after the reload.

## Tools

<!-- source: internal/component/mcp/tools.go -- auto-generated tools from command registry -->

All MCP tools are **auto-generated** from the YANG command registry at
`tools/list` time. Each command group (e.g. `rib`, `show config`, `metrics`) <!-- doc-links: ignore (JSON-RPC method name, not a path) -->
becomes a tool with an `action` enum listing its subcommands. When a new
YANG command is registered, it appears as an MCP tool automatically without
code changes.

Run `tools/list` against a live daemon to see the current tool inventory. <!-- doc-links: ignore (JSON-RPC method name, not a path) -->

When Ze cannot build one tool's definition, `tools/list` does not return the <!-- doc-links: ignore (JSON-RPC method name, not a path) -->
list without it. It answers JSON-RPC error `-32603` (internal error). The
message names the tool, says why its input schema cannot be written as JSON,
and asks you to report the message to the Ze developers. Your client then sees
no tool at all, not an incomplete list that looks complete. No command Ze
registers causes this today. If you see it, report the full message at
<https://github.com/ze-software/ze/issues>.

<!-- source: internal/component/mcp/streamable_tools.go -- allTools -->
<!-- source: internal/component/mcp/tools.go -- generateTools, buildToolDef -->

Which agent clients have been checked against this tool list, and what they
report it costs in context, is on the
[MCP client verification](https://github.com/ze-software/ze/blob/main/docs/contributing/mcp-client-verification.md) page.

The commands the local `ze` command answers on the router are tools too:
`show env list`, `show config validation <file>`, `request support archive`,
and `show doctor`, the daemon form of `ze doctor`, among them. The daemon runs
each through the same handler as `ze <verb>`, so the tool answers what the
command prints on the router. A file argument is read only from the
configuration directories, and stdin cannot be named
([commands](../../../architecture/api/commands/index.md), "Served by the daemon too").

<!-- source: internal/component/plugin/server/local_bridge.go -- loadLocalData -->
<!-- source: cmd/ze/hub/command_meta.go -- buildCommandMeta -->
<!-- source: internal/component/command/caller_path.go -- CallerPath -->

Two handcrafted tools (`ze_execute`, `ze_reference`) provide escape-hatch and
discovery capabilities alongside the generated tools.

<!-- source: internal/component/mcp/tools.go -- handcraftedTools, toolHandlers -->

Command results keep completed data even when evaluation fails. The first text
item contains that data, followed by warning text and the failure explanation.
The result still sets `isError` to `true`. A failure without completed data
keeps its error-only result. Generated tools and `ze_execute` use the same
progress and warning behavior.

<!-- source: internal/component/mcp/tools.go -- failedAnswerResult, run, toolHandlers -->

Successful command warnings keep the original data in the first text item.
The second item contains `Warning: ` and the original diagnostic lines. When
the command reports a warning without diagnostic lines, the second item is
`Warning`. A warning does not set `isError` or add original warning diagnostics.

<!-- source: internal/component/mcp/tools.go -- answerResult -->

### ze_execute

Run any command the CLI supports. Use `ze_reference` to discover available commands.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `command` | string | Conditional: yes, unless the request declared **form-mode** elicitation | Full command string |

The published `inputSchema` says the same thing, and says it per request. The
`required` array names `command` for a client that declared no form-mode
elicitation. The array is absent for a client that did declare it.

A generated tool's typed parameters carry the two texts their YANG leaf
declares: the property's `title` is the leaf's `ze:help` summary and its
`description` is the leaf's `description` explanation. A text the leaf does not
declare writes no key, and neither is derived from the other.

Every generated tool also takes an optional `pipe` argument: an ordered list
of pipe operations applied to the answer, each `{"name": ..., "args": [...]}`.
`{"pipe": [{"name": "limit", "args": ["protocol", "bgp"]}, {"name": "received"}, {"name": "count"}]}` on
`ze_show_rib` answers what `ze_execute` answers for
`show rib bgp | received | count`. A name that is not one of the command's
pipe operations is refused with the valid list.
<!-- source: internal/component/mcp/tools.go -- generatedCommand -->

Ze cannot advertise a single answer here, because the two clients get different
behaviour. A schema-validating host would otherwise refuse to make the very call
that reaches the prompt.

<!-- source: internal/component/mcp/mrtr.go -- gateExecuteCommandRequired -->
<!-- source: internal/component/mcp/streamable_tools.go -- allTools -->

So a call that omits `command` is not always an error. When the request declared
**form-mode** elicitation, Ze answers with the Multi Round-Trip interim result
and asks for one:

```json
{
  "resultType": "input_required",
  "inputRequests": {
    "ze_execute_command": {
      "method": "elicitation/create",
      "params": { "mode": "form", "message": "Which ze command should be run? ..." }
    }
  }
}
```

The client then retries the same `tools/call`, under a new id, with <!-- doc-links: ignore (JSON-RPC method name, not a path) -->
`params.inputResponses` carrying the answer. A client that declared no
elicitation capability is never prompted. The same is true of a client that
declared `url` mode only, which Ze does not implement. Both get a tool error
naming the missing argument. See [MCP Elicitation](../elicitation/index.md).

<!-- source: internal/component/mcp/tools.go -- ze_execute handler -->
<!-- source: internal/component/mcp/mrtr.go -- askForCommand, resolveExecuteCommand -->

### ze_reference

No parameters. Returns the full machine-readable reference for this daemon
(CLI commands, daemon API endpoints with dispatch keys, plugins, address
families, config services) as JSON. It is the reference `ze help ai` answers
(`ze help ai '|' json` prints it under the `command-reference` key), assembled
by one function in `internal/component/aihelp` so the CLI and MCP never diverge.
Every top-level key is present on every binary: a list the binary has nothing
for, such as `families` on a build whose plugins handle no address family, is
`[]`, never a missing key.
An MCP client sees this tool in `tools/list` on connect, so it can discover the <!-- doc-links: ignore (JSON-RPC method name, not a path) -->
instance's capabilities without out-of-band documentation.

<!-- source: internal/component/mcp/tools.go -- ze_reference handcrafted tool -->
<!-- source: internal/component/aihelp/aihelp.go -- Build assembles the reference -->

## AI Help Reference

`ze help ai` answers a machine-readable reference built from the running
binary. All data comes from the plugin registry, YANG schemas, and RPC
registrations, so it is never out of date. The answer is data: `| json`
prints it, and the Markdown page the plain command prints is its text
drawing, drawn from the answer alone, so the daemon form
(`show command reference`) prints the same page. A section word narrows the
reference to the fields its part of the page draws.

| Command | Content |
|---------|---------|
| `ze help ai` | Summary with counts and quick start |
| `ze help ai '\|' json` | The whole reference as JSON, under `command-reference`: commands, RPCs, notifications, dispatch keys, plugins, families, builtin families, services. An RPC carries its one-line summary under `short-help` and its long explanation under `description`, and omits `description` when the module declares no `description`. Its `input` and `output` leaves, and a notification's `leaves`, carry the same two keys from the leaf's own `ze:help` and `description`. `modeled`, `builtin` and `read-only` mark an RPC a YANG module declares, one a builtin handler serves, and one whose dispatch key a read-only operator runs. A plugin carries its `rfcs`, and a service its leaves with type, default and summary, and its `env-vars` |
| `ze help ai cli` | CLI subcommands (ze bgp, ze config, ...) |
| `ze help ai api` | Daemon API commands with parameters (YANG RPCs) |
| `ze help ai mcp` | MCP tools with parameters and examples |
| `ze help ai dispatch` | Dispatch keys for daemon commands |
| `ze help ai all` | Everything |

A section's `| json` carries its section names under `sections` and only the
keys of the fields that section draws; the whole reference carries every key. A flag is refused by name, with the command's help as the fix.

## Agent Tooling

Offline commands for agent-driven config validation and repair:

| Command | Purpose |
|---------|---------|
| `ze cli -c "show config validation <file> \| json"` | Structured diagnostics with stable codes |
| `ze show diagnostic <code> [\| json]` | Explain a diagnostic code |
| `ze config fix --plan <file>` | Plan-only repair candidates |
| `ze show skills`, `ze cli -c "show skills \| json"` | List bundled agent skills |
| `ze cli -c "show skill [full] \| limit name <name>"` | Load version-matched skill content |
| `ze show agent context` | The Ze version, whether the daemon answers, and the guide to read |
| `ze create agent skill`, `ze show agent skill`, `ze delete agent skill [agent <name\|all>]` | Install, report and remove the `ze` stub skill in the caller's agent harnesses |

These commands do not require a running daemon. Agents use them to validate
and fix config before committing.

To set Claude Code or Codex up with the `ze` skill and its session-start hook,
step by step, see [Use Ze with an AI agent](../../ai-agent/index.md).

An agent connected over MCP may run on a machine with no `ze` binary, so the
three agent skill commands answer it differently through the daemon. They
read and write nothing on the daemon's host, and answer the files to place
(create, show) or remove (delete) in the agent's own home: per harness, the
default path relative to the home directory (`~/.claude/skills/ze/SKILL.md`,
`~/.agents/skills/ze/SKILL.md`), the state `not-inspected` and, for create
and show, the stub's content. That stub tells the agent to ask the Ze system
it is connected to for `show skill | limit name ze` over the connection it already uses,
and the answer holds no session-start hook, which would need a local `ze`.
<!-- source: internal/plugins/skills/agent_skill.go -- remoteAnswer, stubText, agentPlan -->

## Testing

<!-- source: internal/test/cli/cmd_mcp.go -- MCP test client -->
<!-- source: test/plugin/mcp-announce.ci -- MCP functional test -->

`le test mcp` is an MCP client for functional tests. It reads commands from
stdin and sends them to the MCP endpoint.

```bash
# Start daemon with MCP
ze --mcp 8080 config.conf &

# Send commands
echo 'wait-established
send bgp * update text origin igp next-hop 1.1.1.1 nlri add 10.0.0.0/24' | le test mcp --port 8080
```

Every message it sends is its own POST to `/mcp`, with the required headers and
`_meta` block. There is no handshake to complete and no session to create.

Flags:

| Flag | Purpose |
|------|---------|
| `--port <port>` | MCP server port (required) |
| `--token <token>` | Bearer token, sent on every request |
| `--timeout <duration>` | Connection timeout (default 10s) |
| `--tasks` | Declare the `io.modelcontextprotocol/tasks` extension in every request's `_meta.clientCapabilities` |

<!-- source: internal/test/cli/cmd_mcp.go — cmdMcp flag set -->

There is no `--resources` flag. `resources` is a `ServerCapabilities` member,
not one of the five `ClientCapabilities` members. A conformant client therefore
never declares `resources`, and the server serves resources to every caller.

<!-- source: internal/component/mcp/resources.go — resourcesList, resourcesRead -->


Special stdin directives:

| Directive | Description |
|-----------|-------------|
| `# comment` | Ignored |
| `<command>` | Run via `ze_execute` |
| `@tool_name {json}` | Call a specific MCP tool with JSON arguments |
| `wait <duration>` | Pause (for example, `wait 2s`) |
| `wait-established` | Poll until a BGP peer is Established |
| `wait-peers` | Poll until at least one peer exists |
| `wait-tool <name>` | Poll `tools/list` until the named tool appears | <!-- doc-links: ignore (JSON-RPC method name, not a path) -->
| `task-call <tool> [<json>]` | Ordinary `tools/call` the server must answer with `resultType: "task"`. Prints the taskId. There is no client-side opt-in: the server decides from `ze:task-support` | <!-- doc-links: ignore (JSON-RPC method name, not a path) -->
| `call-sync <tool> [<json>]` | Ordinary `tools/call` the server must answer synchronously (`resultType: "complete"`, no taskId). Prints the result text | <!-- doc-links: ignore (JSON-RPC method name, not a path) -->
| `task-get <id>` | Get task status |
| `task-result <id>` | Print the result a terminal task carries. Reads it off `tasks/get`, since `tasks/result` no longer exists |
| `task-update <id> [<json>]` | Call `tasks/update` with optional `inputResponses`. Requires an empty acknowledgement |
| `task-cancel <id>` | Cancel a task. Requires an empty acknowledgement |
| `task-wait <id> <state>` | Poll until task reaches state |

<!-- source: internal/test/cli/cmd_mcp.go -- taskDirective -->

Deliberately-malformed requests, for conformance tests. Each `probe-*` directive
queues one deviation. The next `probe` applies every queued deviation, prints
one result line, then clears the queue. A `probe` with nothing queued sends a
fully conformant request, which is how a test asserts the success shape.

| Directive | Description |
|-----------|-------------|
| `probe-header <name> <value\|->` | Set a request header verbatim, with no sentinel encoding. `-` omits it |
| `probe-meta <key> <value\|->` | Set a `params._meta` field. `-` omits it. The short keys `protocolVersion`, `clientInfo` and `clientCapabilities` expand to their `io.modelcontextprotocol/` names |
| `probe-method <verb>` | HTTP verb for the next probe (default POST), for asserting the 405 on GET and DELETE |
| `probe-body <json\|->` | Send this exact request body. `-` sends an empty body |
| `probe <method> [<json params>]` | Send one request and print `probe status=<http> code=<jsonrpc\|ok\|none> [data=<json>] [result=<json>] message=<text>` |

`MCP-Protocol-Version` is derived from the `_meta` protocolVersion value.
`probe-meta protocolVersion 2025-06-18` therefore sends a consistent pair, which
tests version rejection (`-32022`). `probe-header MCP-Protocol-Version
2025-06-18` sends a header/body mismatch, which tests `-32020`.

`$LAST` substitutes the most recent directive output (for example, the taskId
from `task-call`). `task-update` and `task-cancel` deliberately do not update
it. Both return an empty acknowledgement rather than an identifier, so `$LAST`
keeps naming the taskId that `task-call` produced.

<!-- source: internal/test/cli/cmd_mcp.go -- taskDirective -->

Example using typed tools:

```
wait-established
@ze_announce {"family":"ipv4/unicast","origin":"igp","next-hop":"1.1.1.1","prefixes":["10.0.0.0/24"]}
@ze_peers {}
```
