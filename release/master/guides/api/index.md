# REST and gRPC API

Ze exposes a programmatic API over REST (HTTP/JSON) and gRPC. Both transports
share one engine -- they produce identical command output and support the same
commands.

<!-- source: internal/component/api/engine.go -- APIEngine -->
<!-- source: internal/component/api/rest/server.go -- RESTServer -->
<!-- source: internal/component/api/grpc/server.go -- GRPCServer -->

## Quick Start

Enable REST in your config, with a token. Without a token or a user, Ze opens no
API listener, on `127.0.0.1` either. Replace the token with your own secret.

```ze
environment {
    api-server {
        token "api-secret-token";
        rest {
            enabled true;
            server main { ip 127.0.0.1; port 8081; }
        }
    }
}
```
<!-- source: cmd/ze/hub/mgmt_guard.go -- filterAPIConfig -->

REST uses plaintext HTTP and only binds loopback addresses. Use authenticated
gRPC with TLS for management from a non-loopback address.

If you put a TLS reverse proxy in front of REST, set a limit on refused logins
for each client in the proxy, because REST has none. Behind a proxy on another
host, all gRPC clients share the limit of the proxy's address, so refused logins
from one of them can lock out the others until the minute ends.

gRPC checks the credential of every call. When 10 calls of one client are being
checked already, the next one waits up to 2 seconds, and at most 64 wait. Ze
answers the others `ResourceExhausted` with the time to wait, a correct
credential included. A client should limit how many calls it starts at once and
wait that long before it tries again. See
[refused-login rate limiting](../authentication/index.md#refused-login-rate-limiting).
<!-- source: internal/component/api/rest/server.go -- NewRESTServer loopback check -->
<!-- source: internal/component/api/grpc/server.go -- GRPCServer.checkAuth, grpcRateLimitRefusal -->

Or via environment variable:

```
ze.api-server.rest.enabled=true
ze.api-server.rest.listen=127.0.0.1:8081
ze.api-server.token=api-secret-token
```

Query the API:

```
curl http://localhost:8081/api/v1/commands \
    -H "Authorization: Bearer api-secret-token"
curl -X POST http://localhost:8081/api/v1/execute \
    -H "Authorization: Bearer api-secret-token" \
    -H "Content-Type: application/json" \
    -d '{"command":"show bgp peer"}'
```
<!-- source: internal/component/bgp/plugins/cmd/peer/yang/ze-peer-cmd.yang -- module ze-peer-cmd -->

If Ze has a user, from `ze init` or from the config, the token is not accepted.
Send `Authorization: Bearer username:password` instead.

The interactive docs are at `http://localhost:8081/api/v1/docs`. They need the
same header, so a browser that does not send it gets HTTP 401.
<!-- source: internal/component/api/rest/auth.go -- RESTServer.withAuth -->

## Authentication

Ze gives no access to a caller that did not log in, on loopback too, reads
included. REST answers such a request with HTTP 401, and gRPC with
`Unauthenticated`. Ze selects one of two API authentication modes:

| Mode | User or token source | Client credentials |
|------|----------------------|--------------------|
| Per-user | A zefs user or a `system.authentication.user` entry | `Authorization: Bearer username:password` |
| Single token | `ze.api-server.token` or YANG `api-server { token "secret"; }` | `Authorization: Bearer <secret>` |

With no user and no token, Ze opens neither API and reports how to add a
credential under `doctor-service-not-started`.
<!-- source: internal/component/api/types.go -- RequireCredential, CredentialFix -->

Per-user mode has precedence. If at least one user exists, the shared token does
not act as a fallback for a failed per-user login.
<!-- source: cmd/ze/hub/main.go -- runYANGConfig API auth mode -->
<!-- source: internal/component/api/rest/auth.go -- RESTServer.withAuth -->
<!-- source: internal/component/api/grpc/server.go -- GRPCServer.checkAuth -->

The per-user source merges managed-store users with `system.authentication.user`
entries from the running config. A config user replaces a stored user with the
same name. Only stored users that survive this merge keep the recovery
profile. A successful login carries its authorization view with the
authenticated request. Concurrent requests with the same username cannot
replace each other's resolved profiles.
<!-- source: cmd/ze/hub/main_servers.go -- liveLocalUsers, mergeAuthUsers, usersFromStore -->
<!-- source: cmd/ze/hub/api.go -- buildAPIAuthentication -->
<!-- source: internal/component/aaa/login_profiles.go -- WithProfileAuthorizer, AuthorizerForResult -->

At boot, Ze reads the merged user source once after it populates the config
provider. Ze refuses startup before management listeners bind if that read
fails. An `environment.ssh` block is not required for API users or no-BGP AAA.
<!-- source: cmd/ze/hub/main.go -- runYANGConfig boot user resolution and no-BGP AAA installation -->

Each request uses the current accepted authentication generation. A successful
reload publishes one generation that adds, changes, or removes API users and
authorization policy atomically. The generation includes profile definitions
and user-profile assignments. A failed reload keeps the prior credentials and
policy. The zefs user list stays the boot snapshot.
<!-- source: cmd/ze/hub/api.go -- buildAPIAuthentication -->
<!-- source: cmd/ze/hub/mgmt_auth_reload.go -- apiAuthReloader -->
<!-- source: cmd/ze/hub/aaa_lifecycle.go -- acceptedLocalIdentity, publishAcceptedLocalIdentity -->
<!-- source: cmd/ze/hub/main_reload.go -- runReloadContext -->

Per-user requests keep the authenticated username and the authorizer from that
authentication result. Single-token requests use a reserved server-injected
identity, which has write authority.
<!-- source: internal/component/aaa/reserved.go -- ReservedSharedAPIUsername -->
<!-- source: internal/component/authz/authz.go -- Store.Authorize, Store.AuthorizeWithProfiles -->
<!-- source: internal/component/api/rest/auth.go -- RESTServer.withAuth, RESTServer.callerIdentity -->
<!-- source: internal/component/api/grpc/server.go -- GRPCServer.checkAuth -->

### Startup output and remedies

Ze writes one of these exact lines when an API server is configured with a
credential:

```
API auth mode: per-user (1 users)
```

```
API auth mode: single-token (shared bearer)
```

The per-user count includes surviving zefs users and config users. To leave
single-token mode, add a config user or run `ze init`. With no credential, Ze
prints a refusal for each address instead. When systemd runs Ze, the fix is:

```
fix: set environment api-server token <token>, or start ze with ZE_API_SERVER_TOKEN=<token>, or create a user with ze init, then restart ze: sudo systemctl restart ze
```

When you started Ze yourself, the end of the line tells you to run
`ze signal stop` and start Ze again the same way.
<!-- source: cmd/ze/hub/main.go -- runYANGConfig API auth mode output -->
<!-- source: cmd/ze/hub/mgmt_guard.go -- reportMgmtRefusals, withRestart -->
<!-- source: internal/core/privilege/membership.go -- ThenRestart, RestartRemedy -->

You learn of a missing credential before a restart. A running daemon refuses a
commit that enables REST or gRPC with no token and no user. `ze config validate`
and `ze doctor` report the same problem as `config-api-credential`. Outside the
daemon they give a warning, because they cannot see a user that `ze init`
stored. A commit in an editor that runs outside the daemon gives no warning
([every check and its answer](../authentication/index.md#remote-management-listener-guard)).
<!-- source: internal/component/config/api_credential.go -- ValidateAPICredential -->
<!-- source: internal/component/cli/validator.go -- ConfigValidator.credentialErrors -->

### Source access lists

Both `environment api-server rest` and `environment api-server grpc` accept
`allow-from` and `deny-from` from `policy:source-access` to filter clients at
`Accept` before HTTP or HTTP/2 framing (`ze_rest_source_refused_total`,
`ze_grpc_source_refused_total`). Source access lists do not replace token or
per-user authentication, and a plain commit over REST or gRPC that would
exclude the committing client's address is refused. See
[Service source access lists](../source-access-lists/index.md).
<!-- source: internal/component/api/rest/yang/ze-rest-conf.yang -- uses policy:source-access -->
<!-- source: internal/component/api/grpc/yang/ze-grpc-conf.yang -- uses policy:source-access -->
<!-- source: internal/core/sourceaccess/commit_guard.go -- CheckCommitLockout -->

## REST Endpoints

### Command execution

| Method | Path | Description |
|--------|------|-------------|
| `GET` | `/api/v1/commands` | List all commands with metadata |
| `GET` | `/api/v1/commands/{path}` | Describe one command, its words separated by slashes (e.g., `/api/v1/commands/show/bgp/peer`) |
| `POST` | `/api/v1/execute` | Execute any command |
| `GET` | `/api/v1/execute/stream?command=...` | Stream a registered streaming command, for example `monitor event`, as Server-Sent Events. It uses the same handler registry, authorization, and accounting path as SSH monitor commands. |
| `GET` | `/api/v1/complete?partial=...` | Tab completion (future) |

A command whose node, or an ancestor, carries `ze:hidden` is absent from
`/api/v1/commands`, as it is from completion, from help, and from the MCP tool
list, a plugin's command as any other. `buildCommandMeta` reads that flag
through the command registry, which reads it from the node, and it is the one
source those surfaces read, so the flag has one meaning everywhere.
<!-- source: cmd/ze/hub/command_meta.go -- buildCommandMeta: the Hidden skip -->

Each command in the list, and the object that `/api/v1/commands/{path}`
returns, carries the keys `name`, `short-help`, `description`, `read-only`
and `params`. Each entry in `params` carries `name`, `type`, `short-help`,
`description`, `required`, `anchor` and `flag`: `anchor` names the command-path
keyword the value follows, and `flag` is `true` when the keyword alone supplies
the argument. Empty `short-help`, `description`, `params` and `anchor` values,
and a `false` `flag`, are omitted. `read-only` and `required` are always sent.

```json
{
  "name": "show rib",
  "short-help": "Show routes",
  "read-only": true,
  "params": [{"name": "family", "type": "string", "required": false}]
}
```
<!-- source: internal/component/api/types.go -- CommandMeta, ParamMeta json tags -->
<!-- source: cmd/ze/hub/command_meta.go -- anchoredParams -->

POST `/api/v1/execute` body:
```json
{
  "command": "show rib",
  "params": {"family": "ipv4/unicast"}
}
```

The optional `pipe` list applies pipe operations to the answer, in order, as
if typed after the command. This body answers what
`show rib bgp | received | count` answers:
```json
{
  "command": "show rib",
  "pipe": [{"name": "limit", "args": ["protocol", "bgp"]}, {"name": "received"}, {"name": "count"}]
}
```
Each element holds a `name` and an optional `args` array, one word per
element (`{"name": "match", "args": ["link down"]}` matches the two words as
one). A name that is not one of the command's pipe operations is refused, and
the refusal lists the valid ones; `show command help "<command>"` lists them
too. An element key other than `name` and `args` is refused.
<!-- source: internal/component/command/pipe_list.go -- WritePipeList -->
<!-- source: internal/component/bgp/plugins/cmd/rib/yang/ze-rib-cmd.yang -- module ze-rib-cmd -->

Response:
```json
{
  "status": "done",
  "data": { ... }
}
```

A command that fails answers `"status": "error"` with the reason in `error`.
When it completed a part of its work, or warned about it, the same answer holds
that part in `data` and the warnings in `warnings`. gRPC `CommandResponse` has
the same fields. Read `status` first: `data` beside an error is not a complete
answer.
<!-- source: internal/component/api/engine.go -- APIEngine.Execute -->
<!-- test: internal/component/api/engine_test.go -- TestEngineExecuteFailureKeepsItsAnswer -->

### Convenience routes

Each convenience route maps to the generic Execute endpoint internally. A
peer name that holds a pipe or a quote is sent quoted, so it stays one
selector value.

| Method | Path | Maps to |
|--------|------|---------|
| `GET` | `/api/v1/peers` | `show bgp peer` |
| `GET` | `/api/v1/peers/{name}` | `show bgp peer \| limit name {name}` (configured name) or `show bgp peer \| limit ip {address}` (remote IP address) |
| `DELETE` | `/api/v1/peers/{name}` | `request peer {name} teardown` |
| `POST` | `/api/v1/peers/{name}/refresh/{family}` | `request peer {name} refresh family {family}` |
| `GET` | `/api/v1/rib/{family}` | `show rib \| limit protocol bgp \| limit family {family} \| sent-received` |
| `GET` | `/api/v1/rib/{family}/best` | `show rib \| limit protocol bgp \| limit family {family} \| best` |
| `GET` | `/api/v1/system/version` | `show version` |
| `GET` | `/api/v1/system/status` | `show status` |
| `POST` | `/api/v1/system/reload` | `request reload` |
<!-- source: internal/component/api/rest/server.go -- RESTServer.handlePeerRefresh -->
<!-- source: internal/component/bgp/plugins/route_refresh/yang/ze-refresh-cmd.yang -- module ze-refresh-cmd; internal/component/bgp/plugins/route_refresh/handler/refresh.go -- handleRefreshMarker -->

A ROUTE-REFRESH asks the peer to re-send exactly one address family, so the
refresh route ends with it: `POST /api/v1/peers/edge1/refresh/ipv4/unicast`.
The slash of the family may also be sent escaped (`ipv4%2Funicast`). A family
this router does not know is refused with `400` before anything is sent, and
the refusal lists the families it knows. Its fix offers `ipv4/unicast`, or the
first family in name order in a build without it. A peer segment that is
empty (`/api/v1/peers/%2Frefresh/ipv4/unicast`) or holds whitespace is
refused with `400` before anything is sent: the refusal names
`GET /api/v1/peers`, which lists the configured peer names, and its fix is
`POST /api/v1/peers/{name}/refresh/<family>` with the family asked, or with
the family the unknown-family refusal offers when the family asked is not one
this router knows. A family the router knows and the session with the peer does
not carry is refused too, with nothing sent.
`POST /api/v1/peers/{name}/refresh`
with no family is not a route and answers `404`, whose fix is the refresh
route for the same peer with a family ([A path that is not a
route](#a-path-that-is-not-a-route)).
<!-- source: internal/component/api/rest/server.go -- RESTServer.handlePeerRefresh, refreshFamilyError, refreshPeerError -->
<!-- source: internal/core/family/registry.go -- SuggestedFamilyName -->

### Config editing

| Method | Path | Description |
|--------|------|-------------|
| `GET` | `/api/v1/config/running` | The configuration the daemon applied, from memory (`show config running`). After a refused reload it still answers the config in force, not the file. Secret values are replaced with a placeholder |
| `POST` | `/api/v1/config/sessions` | Start a candidate session, returns `{"session-id": "..."}` |
| `PUT` | `/api/v1/config/sessions/{id}` | Set a value: `{"path":["bgp","router-id"],"value":"10.0.0.1"}` |
| `DELETE` | `/api/v1/config/sessions/{id}/{path}` | Delete a config path, one URL segment per word (`%2F` keeps `/` inside a key) |
| `GET` | `/api/v1/config/sessions/{id}/diff` | Preview pending changes |
| `POST` | `/api/v1/config/sessions/{id}/verify` | Run the checks of the commit without applying or closing the session, on what a commit would publish now: a stale overlap returns the same `409 Conflict` as the commit, and a lockout is refused too. The live verify-only checks follow. Returns `{"valid": true, "warnings": [...]}` |
| `POST` | `/api/v1/config/sessions/{id}/commit` | Commit the session's recorded delta (auto-merging disjoint concurrent changes onto the latest committed configuration, or returning HTTP `409 Conflict` with a masked `conflicts` array on stale overlap); accepts optional JSON body `{"force": bool}` strictly to override non-lockout plugin `"risk"` warnings — `force: true` never bypasses stale conflicts (empty body remains valid; client IP headers are ignored). Setting `confirmed: true` is refused with HTTP 400 because REST config sessions do not open an automatic rollback window; use `commit confirmed <seconds>` over SSH or the web editor for confirmed commits and direct ACL/VRF lockout changes |
| `DELETE` | `/api/v1/config/sessions/{id}` | Discard session |

Sessions are owned by the authenticated user. Another user cannot access a
session they did not create (returns 403 Forbidden). Idle sessions expire
after 30 minutes.

While a `commit confirmed` window is open, a session commit is refused for
every user with the window's refusal naming its owner and the seconds left,
and the session stays open for a retry once the window is accepted or
aborted (`config-editor.md`, "Commit Confirmed").

Session commits apply one at a time in arrival order, and each session commits
its recorded delta against the configuration that was committed when the
session opened rather than a whole candidate snapshot. If another commit landed
on disjoint keys or sections while this session was open, Ze merges the
session's delta onto the latest committed configuration inside commit
serialization, validates the merged candidate, runs the management commit
lockout guard against the merged result, and applies it as its own revision in
config history so both commits survive and both answer
`{"status":"committed"}`.

If another commit changed or removed any key or section this session also
edited, REST refuses the commit with HTTP `409 Conflict`, keeps the committed
configuration intact, and leaves the session open so the client can inspect
(`GET /api/v1/config/sessions/{id}/diff`) or discard
(`DELETE /api/v1/config/sessions/{id}`) it. The JSON response carries
`status: "error"`, a 3-part operator `error` naming the conflicting paths and
recovery steps, and a `conflicts` array where each element names `path`,
`type` (`"stale"`), `previous-value`, `committed-value`, and `your-value`
(with secret leaves masked fail-closed):

```json
{
  "status": "error",
  "error": "configuration commit conflict on bgp peer peer1 description\nthe committed configuration changed since this REST session started, so applying the session delta would overwrite another commit\nfix: discard this session (DELETE /api/v1/config/sessions/{id}), read GET /api/v1/config/running, open a new session (POST /api/v1/config/sessions), and reapply your change",
  "conflicts": [
    {
      "path": "bgp peer peer1 description",
      "type": "stale",
      "previous-value": "merged-from-b",
      "committed-value": "winner-from-c",
      "your-value": "stale-from-d"
    }
  ]
}
```

Passing `{"force": true}` never bypasses stale conflicts on REST, gRPC, or
gNMI — it applies only to non-lockout plugin `"risk"` warnings when no stale
conflict exists. Uncommitted SSH or web drafts never block API commits, while
interactive SSH and web sessions still detect stale conflicts against API
commits at `commit now`, show the difference, and prompt the operator for
confirmation.

<!-- source: internal/component/api/config_session.go -- ConfigSessionManager, ConfigConflictError, ConfigConflictItem -->
<!-- source: internal/component/cli/editor_delta.go -- StageDeltaCandidate, CommitDelta, ClearCandidate -->
<!-- source: internal/component/api/rest/server.go -- RESTServer.handleConfigCommit, writeSessionError, configConflictResponse -->

REST and gRPC name a configuration path as a list of words, one element per
level or list key, so keys that hold dots (such as `192.0.2.53`) stay intact:

- REST `PUT` expects `path` as a JSON array of non-empty strings. Sending a
  dotted string is refused with HTTP 400 and a `fix` showing the word-list body.
- REST `DELETE` splits the raw escaped URL into words before percent-decoding
  each word so `%2F` stays inside one key. A trailing slash (`/system/` or `/`
  alone) is refused with HTTP 400 and never discards the session. Go's
  `ServeMux` cleans internal empty words (`/system//name-server`, `/system//`)
  and answers `307 Temporary Redirect` before the handler runs.
- gRPC `ConfigSetRequest.path` and `ConfigDeleteRequest.path` are
  `repeated string` under field number `2`. Empty words and a single dotted
  word are refused with `InvalidArgument` and the word-list fix.

A set whose last word is a list or a plain (non-presence) container is refused
on every interface (HTTP 400 on REST, `InvalidArgument` on gRPC and gNMI) with
the candidate unchanged.

A session refuses a new list key that its YANG type does not accept before
changing the candidate. The answer lists the accepted keys with their help
and ends with the complete corrected `set` command, including the setting
and value after the key. For example, setting
`["ospf","redistribute","bogus","nssa-propagate"]` to `true` proposes
`fix: set ospf redistribute <connected|static|kernel|bgp|isis> nssa-propagate true`.
REST answers HTTP 400, and gRPC answers `InvalidArgument`. gNMI `Set` uses the
same editor and answers `InvalidArgument` with the same refusal. A commit
that refuses a value leaves the running configuration unchanged; the refusal
follows [Value refusals](https://github.com/ze-software/ze/blob/main/docs/architecture/config/yang-config-design.md#value-refusals).
<!-- source: internal/component/cli/editor_commands.go -- SetValue, refuseUnknownSetting -->
<!-- source: internal/component/api/config_session.go -- Set, Delete, SetSegments, DeleteSegments -->

### A path that is not a route

A path under `/api/v1/commands/`, under `POST /api/v1/peers/`, or under
`GET` or `POST /api/v1/config/sessions/` that no route serves answers `404`
with an operator error: the first line names the method and the path asked,
the second names the route served under that prefix, and the last line is the
served route closest to what was asked.

| Asked | Fix line |
|-------|----------|
| `POST /api/v1/peers/edge1/refresh` | `fix: POST /api/v1/peers/edge1/refresh/ipv4/unicast` |
| `GET /api/v1/commands/show/nothing` | `fix: GET /api/v1/commands?prefix=show` |
| `GET /api/v1/commands/nonexistent/cmd` | `fix: GET /api/v1/commands` |
| `GET /api/v1/config/sessions/abc/dif` | `fix: GET /api/v1/config/sessions/abc/diff` |
| `POST /api/v1/config/sessions/abc/comit` | `fix: POST /api/v1/config/sessions/abc/commit` |

A fix keeps the peer name and the session id that were asked, and writes the
published placeholder (`{name}`, `{id}`) when the path named none. A path
outside these prefixes gets the HTTP server's own `404 page not found`.
<!-- source: internal/component/api/rest/server.go -- commandNotFound, peerRouteNotFound, configSessionRouteNotFound -->

### Documentation

| Path | Description |
|------|-------------|
| `/api/v1/openapi.json` | OpenAPI 3.1 specification (auto-generated from YANG) |
| `/api/v1/docs` | Interactive Swagger UI (assets vendored, offline-capable) |
| `/api/v1/docs/swagger-ui.LICENSE`, `/api/v1/docs/swagger-ui.NOTICE` | swagger-ui's licence and notice, as plain text |
| `/api/v1/docs/swagger-ui-bundle.js.LICENSE.txt` | The licence banners of the libraries in the bundle, which the bundle's first line points at |

Every documentation path, the licence files included, sits behind the same
authentication as the API it describes.
<!-- source: internal/component/api/rest/server.go -- the documentation routes, licenceHandler -->

The OpenAPI spec is generated lazily on first request so it captures all
plugin commands registered during startup.

Every path the document publishes is a route the server answers. A command
has no path of its own: every command runs through `POST /api/v1/execute`, so
the document publishes each command as a schema under `components.schemas`,
keyed by its camel-case name (`show rib` is `showRib`). That schema is
the request body that runs the command: `command` fixed to the command's
name, its parameters under `params`, and the optional `pipe` list.

Each command schema carries the two help texts the command declares. The
`title` is the one-line summary from the YANG `ze:help` statement, and
the `description` is the long explanation from the YANG `description`. A command that
declares no explanation carries no `description` key. Each parameter property
under the schema's `params` carries the same pair from its YANG leaf:
`title` is the leaf's `ze:help` and `description` is the leaf's `description`,
and a text the leaf does not declare writes no key. The gRPC `CommandInfo` and
`ParamInfo` messages carry both texts as `short_help` and `description`.
<!-- source: internal/component/api/rest/server.go -- registerRoutes documentation handlers use withAuth -->

## gRPC Services

Proto definitions: `api/proto/ze.proto`, package `ze.api.v1`.

Enable gRPC:

```ze
environment {
    api-server {
        token "api-secret-token";
        grpc {
            enabled true;
            server main { ip 127.0.0.1; port 50051; }
        }
    }
}
```

Every gRPC listener needs a credential. Loopback gRPC can run plaintext for
local tooling. A non-loopback listener must also configure TLS with both
`tls-cert` and `tls-key`.
<!-- source: internal/component/api/grpc/server.go -- NewGRPCServer, checkGRPCListenAddr -->
<!-- source: internal/component/api/types.go -- RequireCredential -->

### ZeService

Generic command execution and discovery.

| RPC | Type | Purpose |
|-----|------|---------|
| `Execute` | unary | Run a command and get the result. For interactive commands such as `request container shell name`, runs a bounded non-terminal invocation (`timeout` `1..600` s default `30` s, `1 MiB` per output stream) returning `exit-status`/`signal`, `stdout`, `stderr`, `truncated`, `timed-out`, and `duration` |
| `Stream` | server-stream | Stream a registered streaming command, for example `monitor event`, over a gRPC server stream. It uses the same handler registry, authorization, and accounting path as SSH monitor commands. |
| `Session` | bidirectional stream | Run a live interactive command session (for example `request container shell name`). First client frame MUST be `SessionClientMessage.open` (`command`, optional `params`, optional `terminal`); server sends `SessionOpened` (`session-id`, `idle-timeout-seconds`, `absolute-timeout-seconds`), zero or more `SessionOutput` (`pty`, `stdout`, or `stderr`), and a final `SessionExit` (`exit-status`/`signal`, `reason`, optional `error`). Subsequent client frames send `input`, `resize`, `signal`, or `close` |
| `ListCommands` | unary | Enumerate all commands |
| `DescribeCommand` | unary | Metadata for one command |
| `Complete` | unary | Tab completion (future) |

`CommandResponse.data` is JSON-encoded bytes for identical content with REST.

<!-- source: api/proto/ze.proto -- rpc Execute, rpc Session, SessionClientMessage, SessionServerMessage, SessionOpened, SessionOutput, SessionExit -->
<!-- source: internal/component/api/grpc/server.go -- zeServiceImpl.Session, handleSessionClientMessage -->
<!-- source: internal/component/plugin/dispatch/interactive_bounded.go -- InteractiveBoundedResult, dispatchInteractiveBounded -->

`DescribeCommand` answers a path that no command has with `NOT_FOUND`. Its
message is an operator error, as REST's `404` for the same path: the path
asked, why, and the `ListCommands` call that lists the commands, filtered on
the first word asked when a command starts with it.

```
no command is registered at "bgp nothing"
ze.api.v1.ZeService/DescribeCommand describes one command this router registers, its path being the command's words separated by spaces; the commands that start with "bgp" are listed by the fix
fix: ze.api.v1.ZeService/ListCommands {"prefix":"bgp"}
```

The fix is the method and the JSON request as `grpcurl` takes them:
`grpcurl -plaintext -H "authorization: Bearer api-secret-token" -d '{"prefix":"bgp"}' localhost:50051 ze.api.v1.ZeService/ListCommands`.
When no command starts with the first word, or the path holds no word, the
fix is the unfiltered `ze.api.v1.ZeService/ListCommands {}`.
<!-- source: internal/component/api/grpc/server.go -- zeServiceImpl.commandNotFound; internal/component/api/engine.go -- APIEngine.CommandNotFound -->

### ZeConfigService

Typed config session management (same semantics as REST config sessions).

| RPC | Purpose |
|-----|---------|
| `GetRunningConfig` | The configuration the daemon applied, as one JSON object (`show config running`). A daemon with no running configuration yet answers `UNAVAILABLE` |
| `EnterSession` | Start a candidate session |
| `SetConfig` / `DeleteConfig` | Modify the candidate; `path` is `repeated string` (one word per element, keeping keys with dots intact) |
| `DiffSession` | Preview pending changes |
| `VerifySession` | Run the checks of `CommitSession` without applying or closing the session, on what a commit would publish now: a stale overlap returns the same `ABORTED`, and a lockout is refused too. The live verify-only checks follow. Returns `VerifyResponse` (`valid`, `warnings`) |
| `CommitSession` | Commit the session's recorded delta (auto-merging disjoint concurrent changes onto the latest committed configuration, or returning `ABORTED` with a 3-part operator error naming the conflicting paths and recovery steps while keeping the session open on stale overlap); optional `force` plumbs into `CommitOrigin` strictly to override non-lockout plugin `"risk"` warnings (peer socket address only) and never bypasses stale conflicts. `confirmed = true` is refused with `INVALID_ARGUMENT` because gRPC config sessions do not open an automatic rollback window; use `commit confirmed <seconds>` over SSH or the web editor instead |
| `DiscardSession` | Throw away changes |
<!-- source: internal/component/api/grpc/server.go -- zeConfigServiceImpl.CommitSession, sessionStatusError -->
<!-- source: internal/component/api/config_session.go -- ConfigSessionManager, ConfigConflictError -->

### gRPC authentication

Pass the same `Bearer username:password` or `Bearer <token>` as REST, via
the `authorization` metadata key:

```python
metadata = [('authorization', 'Bearer alice:password123')]
stub.Execute(CommandRequest(command='show bgp peer'), metadata=metadata)
```

The metadata of one call can hold up to 16 KiB in all. A call with more is
refused before Ze reads its credential.
<!-- source: internal/component/api/grpc/server.go -- NewGRPCServer -->

`CommandRequest` carries the same optional pipe list as REST execute, as
`repeated PipeOperation pipe`, each with a `name` and `repeated string args`;
`Execute` and `Stream` both apply it:

```python
stub.Execute(CommandRequest(command='show rib',
    pipe=[PipeOperation(name='limit', args=['protocol', 'bgp']), PipeOperation(name='received'), PipeOperation(name='count')]), metadata=metadata)
```
<!-- source: api/proto/ze.proto -- CommandRequest, PipeOperation -->

### gRPC reflection

Reflection is enabled by default, and it needs the credential too. Discover the
schema with `grpcurl` on a plaintext loopback listener:

```
grpcurl -plaintext -H "authorization: Bearer api-secret-token" \
    localhost:50051 list
grpcurl -plaintext -H "authorization: Bearer api-secret-token" \
    localhost:50051 describe ze.api.v1.ZeService
grpcurl -plaintext -d '{"command":"show bgp peer"}' \
    -H "authorization: Bearer api-secret-token" \
    localhost:50051 ze.api.v1.ZeService/Execute
```
<!-- source: internal/component/api/grpc/server.go -- NewGRPCServer, GRPCServer.authStreamInterceptor -->
<!-- source: internal/component/bgp/plugins/cmd/peer/yang/ze-peer-cmd.yang -- module ze-peer-cmd -->

### TLS

Configure TLS via YANG before binding gRPC outside loopback:

```ze
environment {
    api-server {
        token "api-secret-token";
        grpc {
            enabled true;
            tls-cert "/etc/ze/server.pem";
            tls-key "/etc/ze/server.key";
            server main { ip 0.0.0.0; port 50051; }
        }
    }
}
```

Both fields must be set together, and the minimum TLS version is 1.2. At
`ze start`, an authenticated non-loopback gRPC listener without TLS leaves only
gRPC down and reported under `doctor-service-not-started`, while REST and Ze
keep running. Reloads still refuse that configuration.
<!-- source: internal/component/api/grpc/server.go -- NewGRPCServer -->
<!-- source: cmd/ze/hub/main.go -- runYANGConfig, grpcBuild -->

## CORS

For browser-based clients, set an allowed origin:

```ze
environment {
    api-server {
        token "api-secret-token";
        rest {
            enabled true;
            cors-origin "https://dashboard.example.com";
        }
    }
}
```

Preflight `OPTIONS` requests are handled automatically.

## Environment Variables

| Variable | Default | Description |
|----------|---------|-------------|
| `ze.api-server.rest.enabled` | false | Enable REST API server |
| `ze.api-server.rest.listen` | `127.0.0.1:8081` | REST listen address. REST accepts a loopback address only, for example `127.0.0.1:8081` or `[::1]:8081` |
| `ze.api-server.grpc.enabled` | false | Enable gRPC API server |
| `ze.api-server.grpc.listen` | `127.0.0.1:50051` | gRPC listen address. Every address needs a credential, and a non-loopback one also needs TLS |
| `ze.api-server.token` | (empty) | Single bearer token (if per-user auth not wanted). Used only when the config sets no `api-server token` |

Precedence: env > YANG config, except for the token, where the config wins.

<!-- source: cmd/ze/hub/main.go -- runYANGConfig API block -->
<!-- source: internal/component/config/environment.go -- env var registrations -->

## Startup and Reload Behavior

Ze always starts even when an API transport cannot be served. Only the failing
transport or breaching address stays down, while the other transport and Ze
keep running. Ze logs an error with the fix and reports it in `ze doctor` under
`doctor-service-not-started`.

| Startup problem | What `ze start` does |
|-----------------|----------------------|
| `ze.api-server.rest.listen` or `ze.api-server.grpc.listen` does not parse | That transport is not started, and the other transport still serves |
| The REST or gRPC server cannot be built (for example, a non-loopback REST address or a non-loopback gRPC address without TLS) | That transport is not started, and the other transport still serves |
| There is no user and no token | No REST or gRPC address is started, loopback included. Other services keep running |
| A registered `rest` or `grpc` block fails schema or reference validation | `LoadConfigForStart` drops only that block in memory while leaving the stored file untouched |

A reload carrying any of these problems is refused as a whole, and every
running listener keeps what it serves. That includes a reload that would remove
the last credential of a running REST or gRPC server.
<!-- source: cmd/ze/hub/api_infra.go -- planAPIListeners, resolveAPIListeners -->
<!-- source: cmd/ze/hub/mgmt_guard.go -- filterMgmtListener, filterAPIConfig -->
<!-- source: cmd/ze/hub/main.go -- runYANGConfig, restBuild, grpcBuild -->
<!-- source: cmd/ze/hub/service_not_started.go -- reportServiceNotStarted, buildFailed, listenUnreadable -->
<!-- source: internal/component/config/loader.go -- LoadConfigForStart -->

## Input Validation

Both transports validate command input against shell injection:

- URL path segments (peer name, RIB family) reject whitespace and control chars
- Execute `params` map keys and values reject whitespace
- Each `pipe` list name must be one of the command's pipe operations, and
  each argument word is written quoted when it holds a space, a pipe or a
  quote, so no element opens a stage of its own
- Config session IDs must match the hex format from `EnterSession`

These checks prevent command tokenizer confusion when user input flows into
dispatcher command strings.

<!-- source: internal/component/api/rest/server.go -- validatePathSegment, validateSessionID -->

## Differences Between Transports

The transports are functionally equivalent. Pick based on client needs:

| Feature | REST | gRPC |
|---------|------|------|
| Discovery | OpenAPI 3.1 + Swagger UI | gRPC reflection + grpcurl |
| Streaming | Server-Sent Events at `/api/v1/execute/stream` with per-event pipe chains | Server-stream `Stream` RPC with per-event pipe chains |
| Browser support | Yes (with CORS) | Needs grpc-web proxy |
| Tooling | curl, any HTTP client | grpcurl, any gRPC client |
| Overhead | JSON | Protobuf (smaller wire format) |
| TLS | via reverse proxy today | built-in |
| Refused-login limit | None, [set one on the proxy](../authentication/index.md#refused-login-rate-limiting) | 10 per minute for each client |
<!-- source: internal/component/api/rest/server.go -- RESTServer.handleStream -->
<!-- source: internal/component/api/grpc/server.go -- zeServiceImpl.Stream -->
<!-- source: internal/component/api/engine.go -- APIEngine.Stream -->


## Related tasks

- [Inject routes](https://ze-software.net/release/master/guides/route-injection/) — Send UPDATE commands to a running router.
- [Subscribe with gNMI](https://ze-software.net/release/master/guides/gnmi/) — Request a stream of changes to a modelled path.
- [Bind a listener](https://ze-software.net/release/master/guides/configuration-model/#named-listeners) — Choose the addresses and ports Ze listens on.
- [Restrict clients](https://ze-software.net/release/master/guides/source-access-lists/) — Allow or deny connections by source address.


## Feature overview

- [Management APIs](https://ze-software.net/release/master/features/#feature-programmable) — Automate configuration and operational queries from an external client.


## Implementation evidence

- [REST/gRPC API](https://ze-software.net/release/master/reference/feature-status/#feature-rest-grpc-api) — Check support, known limits and tests.
- [API Commands](https://ze-software.net/release/master/reference/feature-status/#feature-api-commands) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
