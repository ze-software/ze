# Connect an MCP client to Ze

Start a local Model Context Protocol (MCP) server and read the command
reference from the running Ze daemon. The first request uses a read-only
identity and needs no BGP peer.<a id="mcp-integration"></a>
<!-- source: internal/component/mcp/streamable_tools.go -- checkHandcraftedScope -->
<!-- source: internal/component/mcp/tools.go -- toolHandlers -->

## Before you start

For an overview, see [How Ze exposes commands through MCP](../../../features/mcp-integration/index.md).

- Use a lab host with `ze`, `openssl`, and `curl`. The Ze binary must include
  `ze_mcp`. Use an empty private directory, a free TCP port 9718 and an
  account that can start Ze and create its configuration store.
- Start with no MCP environment overrides. If a local user named
  `mcp-reader` exists, its [login services](../../authentication/index.md#login-service-authorization)
  must permit `mcp`.
- An AI client must support Streamable HTTP revision `2026-07-28`.
  Clients that require `initialize`, a persistent GET stream or a stdio
  server cannot connect. You can use `curl` to try the protocol directly.
<!-- source: feature-gates.txt -- ze_mcp -->
<!-- source: cmd/ze/ze_core_start.go -- cmdStart, openExplicitStore -->
<!-- source: cmd/ze/hub/aaa_lifecycle.go -- checkAcceptedLocalLoginService -->
<!-- source: internal/component/mcp/streamable.go -- ProtocolVersion, ServeHTTP, authenticate -->
<!-- source: internal/component/mcp/headers.go -- initializeEraError -->

## Starting the MCP Server

In the first terminal, generate a private token. Save it in the lab
configuration and in a header file for `curl`. Keep both files private.
The server listens on `127.0.0.1` and runs in the foreground.

```ze-mcp-shell
(
  set -e
  umask 077
  token=$(openssl rand -hex 32)
  printf 'Authorization: Bearer %s\n' "$token" > mcp.header
  cat > mcp.conf <<EOF
environment {
    mcp {
        enabled true
        auth-mode secret-list
        identity mcp-reader {
            secret "$token"
            scope [ mcp.read ]
        }
        server main {
            ip 127.0.0.1
            port 9718
        }
    }
}
EOF
  ze start ./mcp.conf
)
```
<!-- source: internal/component/mcp/yang/ze-mcp-conf.yang -- environment mcp, identity, scope, server -->
<!-- source: internal/component/config/loader_extract.go -- extractMCPBlock, extractMCPIdentities -->
<!-- source: cmd/ze/ze_core_start.go -- cmdStart -->

## Read the command reference

Wait for `MCP server listening on http://127.0.0.1:9718/` in the first
terminal. In a second terminal, open the same directory. Send one HTTP POST to
`/mcp`. The header file supplies the credential. The `Mcp-Name` header
and `params.name` both name the read-only tool `ze_reference`.

```bash
curl --silent --show-error --include http://127.0.0.1:9718/mcp \
  --header @mcp.header \
  -H 'Content-Type: application/json' \
  -H 'MCP-Protocol-Version: 2026-07-28' \
  -H 'Mcp-Method: tools/call' \
  -H 'Mcp-Name: ze_reference' \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{
        "name":"ze_reference","arguments":{},"_meta":{
        "io.modelcontextprotocol/protocolVersion":"2026-07-28",
        "io.modelcontextprotocol/clientCapabilities":{}}}}'
```
<!-- source: cmd/ze/hub/service_mcp.go -- startMCPServer -->
<!-- source: internal/component/mcp/headers.go -- validateStandardHeaders, mcpNameSource -->
<!-- source: internal/component/mcp/meta.go -- parseRequestMeta -->
<!-- source: internal/component/mcp/bearer.go -- bearerListAuthenticator.Authenticate -->

**Expected result.** Look for HTTP 200, `id: 1` and `result.resultType`
set to `complete`. The first item, `result.content[0].text`, is a JSON
string. Parse that string to read `commands`, `plugins` and `families`.
If the response has an `error` or `result.isError` is true, the call failed.
<!-- source: internal/component/mcp/streamable_tools.go -- ok, fail -->
<!-- source: internal/component/mcp/tools.go -- toolHandlers, TextResult, ErrResult -->
<!-- source: internal/component/aihelp/aihelp.go -- Build, Reference -->

To use an AI client, select Streamable HTTP and set its URL to
`http://127.0.0.1:9718/mcp`. Supply the bearer token from `mcp.header`
through the client's credential settings. Ask the client to call
`ze_reference` and list the address families. When you finish, stop the
lab daemon with Ctrl+C in the first terminal and discard the lab credentials.
<!-- source: internal/component/mcp/streamable.go -- Endpoint, handlePOST -->
<!-- source: internal/component/mcp/tools.go -- toolHandlers -->
<!-- source: cmd/ze/hub/main.go -- runYANGConfig, waitLoop -->

## Troubleshoot the connection

| Symptom | What to do |
|---------|------------|
| Connection refused | Check the address and port. Read the startup log for a bind or TLS failure. Run `ze doctor` and look for `doctor-service-not-started`. Ze can keep running when MCP is down. |
| HTTP 400 and `-32020` | Match the method, name and protocol version in the headers and body. If the client starts with `initialize`, use a client that supports the [current protocol](#protocol). |
| HTTP 400 and `-32602` | Put both required fields under `params._meta`. Remove any unsolicited `requestState`. |
| HTTP 401 | Check the bearer token and the named user's `mcp` login permission. For OAuth, check the issuer, audience and expiry. A missing required OAuth scope also returns 401 with `insufficient_scope`. |
| HTTP 403 with `insufficient_scope` | Check the identity's [scopes](#secret-list-per-identity-secrets) for `secret-list`. A write-only identity cannot call `ze_reference`. |
| HTTP 429 | This client sent 10 refused secrets in a minute, or sent so many requests at once that some found no free place within 2 seconds, which happens with the right secret too. Wait for the seconds in `Retry-After`, then send the right secret. If the secret was right, send fewer requests at once. The log names the client under `doctor-login-limited`, at most once a minute. See [refused-login rate limiting](../../authentication/index.md#refused-login-rate-limiting). |
| HTTP 405 | Send a POST. Opening the endpoint in a browser sends a GET. |
| HTTP 200 but the command failed | Read the JSON-RPC `error` and the tool's text items. After a reload, refresh the [tool list](#tools) before choosing a command. |
<!-- source: cmd/ze/hub/service_mcp.go -- startMCPServer -->
<!-- source: cmd/ze/hub/service_not_started.go -- reportServiceNotStarted -->
<!-- source: internal/component/mcp/streamable.go -- ServeHTTP, handlePOST, authenticate, httpStatusForDispatch -->
<!-- source: internal/component/mcp/streamable_tools.go -- scopeDeniedError, checkHandcraftedScope -->
<!-- source: internal/component/mcp/oauth.go -- oauthAuthenticator.mapVerifyError -->
<!-- source: internal/component/mcp/tools.go -- failedAnswerResult -->

## Listener settings

The lab uses an explicit file. For an existing installation, choose one
way to start the listener. Keep the authentication settings in your
configuration. A port flag alone supplies no credential, and Ze opens no MCP
listener without one, on `127.0.0.1` either. Each setting below therefore needs
[authentication](#authentication) in the configuration, or a shared secret from
`ZE_MCP_SECRET` or `--mcp-secret`.
<!-- source: cmd/ze/hub/source_access.go -- planMCPStartup -->
<!-- source: cmd/ze/hub/mgmt_guard.go -- mcpMgmtListener, filterMgmtListener -->

| Setting | Effect |
|---------|--------|
| `ze start --mcp 9718` | Start from the stored configuration after `ze init` and configuration. Bind `127.0.0.1:9718`. |
| `ze --mcp 9718 config.conf` | Start from a file with the same loopback address. |
| `ZE_MCP_LISTEN=127.0.0.1:9718` | Set the listen address in the environment. |
| `ZE_MCP_ENABLED=true` | Request the default `127.0.0.1:8080`. |
| `enabled true` in `environment mcp` | Use the configured servers. The defaults are `127.0.0.1` for a missing IP and `8080` for a missing port. Omitting all server entries uses both defaults. |
<!-- source: cmd/ze/ze_core_start.go -- cmdStart -->
<!-- source: cmd/ze/ze_core_dispatch.go -- zeParseGlobalFlags, zeDispatch -->
<!-- source: cmd/ze/hub/source_access.go -- planMCPStartup -->
<!-- source: internal/core/env/env.go -- Get -->
<!-- source: internal/component/config/loader_extract.go -- ExtractMCPConfig, extractMCPBlock -->

Flags take precedence over environment variables, which take precedence
over the file. A flag or environment variable can start the listener even
if the file omits `enabled true`. Ze still reads the block's authentication
and source access settings.
<!-- source: cmd/ze/hub/source_access.go -- planMCPStartup -->
<!-- source: internal/component/config/loader_extract.go -- ExtractMCPSettings -->

For a remote client, use [a tunnel or native TLS](../remote-access/index.md).
To use a configured address outside loopback, set `bind-remote true`.
Every non-loopback listener requires authentication and TLS, including
a listener started from `ZE_MCP_LISTEN`. Set both `tls cert` and `tls key`.
<!-- source: internal/component/config/loader_extract.go -- extractMCPBlock, MCPExposure -->
<!-- source: cmd/ze/hub/mgmt_guard.go -- mcpMgmtListener, filterMgmtListener -->
<!-- source: cmd/ze/hub/service_mcp.go -- checkMCPMigrationExposure -->

Use `allow-from` or `deny-from` to restrict client addresses before HTTP.
The counter `ze_mcp_source_refused_total` records refusals. These
[service source access lists](../../source-access-lists/index.md) leave the
authentication and TLS requirements in place.
<!-- source: internal/component/mcp/yang/ze-mcp-conf.yang -- uses policy:source-access -->
<!-- source: internal/component/mcp/metrics.go -- CountSourceRefusal -->
<!-- source: cmd/ze/hub/service_mcp.go -- startMCPServer -->

## Authentication

Ze checks the credential on every POST. Choose `auth-mode` under
`environment mcp`. For named identities that match local accounts, Ze
also checks the account's `mcp` login permission.
<!-- source: internal/component/mcp/streamable.go -- handlePOST, authenticate -->
<!-- source: cmd/ze/hub/aaa_lifecycle.go -- checkAcceptedLocalLoginService -->

| Mode | Who can use it |
|------|----------------|
| `secret` | Callers share a bearer secret and have no name. See [What a caller without a name can run](#what-a-caller-without-a-name-can-run). |
| `secret-list` | Each named identity has a distinct bearer secret and optional tool scopes. |
| `oauth` | The authorization server issues signed tokens. Ze checks them locally as an OAuth 2.1 resource server. Revocation at the issuer does not immediately revoke a token in Ze. |

No mode answers a caller that sends no credential, on loopback either. Earlier
versions had `auth-mode none`. Ze now refuses a configuration that uses it as
it refuses any unknown value: choose one of the modes above.
<!-- source: internal/component/mcp/auth.go -- AuthMode, Identity -->
<!-- source: internal/component/mcp/bearer.go -- bearerAuthenticator, bearerListAuthenticator -->
<!-- source: internal/component/mcp/oauth.go -- oauthAuthenticator.Authenticate -->
<!-- source: internal/component/mcp/yang/ze-mcp-conf.yang -- leaf auth-mode -->

### What a caller without a name can run

`secret` gives Ze no user name to authorize. What the caller can run
then depends on whether the router uses
[authorization](../../authorization/index.md#fail-closed-behaviour):

| Configuration | What `secret` callers can run |
|---------------|-------------------------------|
| No profile is defined under `system authorization`, and no user, `tacacs-profile` or RADIUS `default-profile` names one | Every command except the explicit-grant ones, **commands that change the router included** |
| A profile is defined or named, built-in profiles included | Nothing: Ze refuses every command |
| `system authentication tacacs authorization true` | Nothing: a command with no user name is refused |

A router that has only the account from `ze init`, or whose users have no
`profile`, is in the first row. This mode has no read-only restriction. To
limit callers, use `secret-list` with a `scope` for each identity.
<!-- source: internal/component/mcp/bearer.go -- bearerAuthenticator.Authenticate -->
<!-- source: internal/component/config/infra/authz.go -- extractAuthzConfig, namedProfiles -->
<!-- source: internal/component/authz/register.go -- authorizeWithNilStore -->
<!-- source: internal/component/tacacs/authorizer.go -- tacacsAuthorizer.authorize -->

`secret-list` and `oauth` callers have a name. Once authorization is in use, Ze
judges them as the local user of that name. Create a `system authentication
user` with the same name and a `profile`, or every command is refused. Scopes
only narrow what the profile allows.
<!-- source: internal/component/authz/authz.go -- Store.authorizeDetail -->

### secret (single shared secret)

For a single trusted caller, use the following block with a new secret.
Clients send `Authorization: Bearer <secret>` on every POST.

```ze
environment {
    mcp {
        enabled true
        auth-mode secret
        secret replace-with-a-private-secret
    }
}
```
<!-- source: internal/component/mcp/bearer.go -- bearerAuthenticator.Authenticate -->
<!-- source: internal/component/mcp/yang/ze-mcp-conf.yang -- secret -->

The `secret` leaf is sensitive and masked in `show config`. A secret
without an explicit mode selects `secret`. With neither setting, and no
secret from outside the file, Ze opens no MCP listener. The flag `--mcp-secret`
and `ZE_MCP_SECRET` (the shell spelling of `ze.mcp.secret`) override the file's
shared secret. A secret in a flag can appear in process arguments.

A daemon started with `--mcp-secret` counts that secret when it judges a commit, so
the configuration needs no secret of its own. A check that runs outside the
daemon cannot see the flag. It refuses an enabled MCP block that has no
credential, unless `ZE_MCP_SECRET` is set in the environment you run it in.
`ze doctor` runs outside the daemon when no daemon answers it. `ze config
validate` does so for every configuration, except one with an external plugin
that a running daemon judges. An editor that works on a file outside the daemon
refuses the commit for the same reason.
<!-- source: internal/component/cli/validator.go -- ConfigValidator.credentialErrors -->
<!-- source: internal/component/doctor/local_route.go -- answerLocalWith -->
<!-- source: internal/component/config/cli/validate_route.go -- judgeConfigWithContext -->
<!-- source: internal/component/config/mcp_target.go -- MCPListenConfig.ExposureRefusals, MCPListenConfig.ForTarget, SetDaemonMCPSecret -->
<!-- source: cmd/ze/hub/source_access.go -- planMCPStartup -->
<!-- source: internal/component/config/loader_extract.go -- extractMCPBlock -->
<!-- source: internal/component/mcp/streamable.go -- NewStreamable -->
<!-- source: internal/component/mcp/yang/ze-mcp-conf.yang -- ze:sensitive -->

### secret-list (per-identity secrets)

Use the [lab configuration](#starting-the-mcp-server) as a template. Add
one `identity` block for each caller and use a different secret for each.
**An empty or omitted scope list imposes no tool scope restriction.**
Give a reader `scope [ mcp.read ]` explicitly.
<!-- source: internal/component/config/loader_extract.go -- MCPListenConfig.Validate, extractMCPIdentities -->
<!-- source: internal/component/mcp/streamable_tools.go -- enforcesIdentityScopes -->

| Scope | Permits |
|-------|---------|
| `mcp.read` | Read-only commands, `ze_reference` and the read-only diagnostics resource |
| `mcp.write` | Commands that change state and calls to provider tools. Add `mcp.read` separately to read results with another command. |
| `mcp.admin` | Both classes, including tools with no specific scope rule |
<!-- source: internal/component/mcp/streamable_tools.go -- identityHasToolScope, checkHandcraftedScope, checkProviderScope -->
<!-- source: internal/component/mcp/resources.go -- readDiagnosticsResource -->

Ze checks the complete command before it runs or starts a task. The
check includes the action, typed parameters, free-text arguments and
pipe operations. An unknown command or a pipe that uses `save` needs
`mcp.write`. A refusal returns HTTP 403 with `insufficient_scope`.
OAuth `required-scopes` apply only in OAuth mode.
<!-- source: internal/component/mcp/streamable_tools.go -- callTool, resolveToolCall, checkCommandScope, isCommandReadOnly -->

### oauth (OAuth 2.1 resource server)

Use the URL that clients call as the audience. Replace the issuer,
audience and TLS paths below. Give the Ze account read access to the
private key and remove all group and other permissions on it. The required
`source-address` is the address Ze contacts the authorization server from,
and `auto` lets the operating system choose it.

```ze
environment {
    mcp {
        enabled true
        bind-remote true
        auth-mode oauth
        oauth {
            authorization-server https://auth.example/
            audience             https://mcp.example/mcp
            required-scopes      [ mcp.admin ]
            source-address       auto
        }
        tls {
            cert /etc/ze/mcp.pem
            key  /etc/ze/mcp.key
        }
        server main {
            ip 0.0.0.0
            port 443
        }
    }
}
```
<!-- source: internal/component/mcp/yang/ze-mcp-conf.yang -- oauth, tls, server -->
<!-- source: cmd/ze/hub/service_mcp.go -- loadMCPTLSConfig -->

Ze validates RS256, RS384, RS512, ES256 and ES384 signatures locally.
It uses the key set (JWKS) named by the authorization server's RFC 8414
metadata. HS* (HMAC) and `alg: none` are always rejected.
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
block leaves only MCP down while Ze and its other services keep running. With
no credential to check, Ze opens no MCP address, loopback included. With a
credential and no TLS, it leaves only the non-loopback addresses down, whatever
supplied them
([Remote management listener guard](../../authentication/index.md#remote-management-listener-guard)).
In each case, Ze logs an error with the fix and reports it in `ze doctor` under
`doctor-service-not-started`. See [`ai/rules/protocol.md`](https://github.com/ze-software/ze/blob/main/ai/rules/protocol.md)
for the exact-or-reject contract.

<!-- source: cmd/ze/hub/main.go -- runYANGConfig -->
<!-- source: cmd/ze/hub/source_access.go -- planMCPStartup -->
<!-- source: cmd/ze/hub/mgmt_guard.go -- filterMgmtListener, mcpMgmtListener -->
<!-- source: cmd/ze/hub/service_not_started.go -- reportServiceNotStarted, listenUnreadable, blockUnservable -->

In `auth-mode oauth`, Ze publishes RFC 9728 metadata
that lists the authorization server and supported scopes. Its path is the
well-known suffix inserted between the host and the path of the resource
identifier (`audience`). An audience of
`https://mcp.example/mcp` publishes at
`https://mcp.example/.well-known/oauth-protected-resource/mcp`, and
`https://mcp.example/` at `https://mcp.example/.well-known/oauth-protected-resource`.
Only the slash that ends the host is dropped, so `https://mcp.example/mcp/`
keeps its trailing slash and publishes at
`https://mcp.example/.well-known/oauth-protected-resource/mcp/`.
The 401 challenge names that URL in `resource_metadata`, so clients discover
the authorization server through it. A client checks the `resource` field against its own URL (RFC 9728 Section 3.3).
<!-- source: internal/component/mcp/streamable_auth.go -- resourceMetadataURL, resourceOriginAndPath -->

The resource identifier must use HTTPS and contain no fragment. If it includes
a query, the metadata URL retains that query. Escaped path segments remain
distinct. For example, `/tenant%2Fadmin` does not become `/tenant/admin`. The published
`resource` value keeps the configured spelling and never comes from the request
Host header. Ze publishes plain JSON metadata and does not advertise resource
response-signing keys or algorithms.

<!-- source: internal/component/mcp/streamable_auth.go -- resourceOriginAndPath -->
<!-- source: internal/component/mcp/streamable.go -- ServeHTTP -->
<!-- source: internal/component/mcp/oauth.go -- writeResourceMetadata -->

### Constant-time comparison

Ze compares fixed-length SHA-256 digests with `subtle.ConstantTimeCompare`
in both secret modes. It reads the entire secret list even after a match.
<!-- source: internal/component/mcp/bearer.go -- hashToken, bearerAuthenticator.Authenticate, bearerListAuthenticator.Authenticate -->

### Configuration reload

MCP listen addresses, `allow-from`, `deny-from` and the `enabled` leaf apply
live on a configuration reload. One address does not: the server entry that
`oauth source-listener` names, because the running handler keeps the source
address it took from that entry. Authentication, OAuth discovery settings and TLS material remain fixed
when the listener starts: a reload that changes them, even a secret rotation
within the same auth mode, is rejected with a restart-required error before
listener migration.
<!-- source: cmd/ze/hub/mgmt_auth_reload.go -- mcpAuthReloader -->

While MCP runs, a reload also refuses an enabled `environment mcp` block that
names a non-loopback address without TLS, as `ze config validate` and a commit
do. This holds even when `--mcp` or `ze.mcp.listen` supplies the address MCP
binds: those outrank the block, so its address would not open. A revert to a
configuration Ze already ran is not refused.
<!-- source: cmd/ze/hub/mgmt_auth_reload.go -- (*listenerMigrator).checkMCPWrittenExposure -->

Setting `enabled false` or removing the `environment mcp` block closes the open
MCP listeners (unless `--mcp`, `ze.mcp.listen`, or `ze.mcp.enabled` keeps MCP
active) while retaining the fixed boot credentials so re-enabling or rolling
back reopens the listeners cleanly. A secret supplied by a flag or environment
variable keeps its startup precedence over the config-file secret.

<!-- source: cmd/ze/hub/mgmt_auth_reload.go -- mcpAuthReloader, mcpFixedSettings -->
<!-- source: cmd/ze/hub/listener_migrate.go -- (*listenerMigrator).buildChanges -->
<!-- source: cmd/ze/hub/service_mcp.go -- mcpServerHandle.Reconfigure -->

### Checking OAuth over HTTP

With the OAuth example above running and its certificate trusted, a conformant
request without credentials must return HTTP 401 and a `WWW-Authenticate`
challenge containing the configured metadata URL.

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
<!-- source: internal/component/mcp/streamable.go -- handlePOST, handleResourceMetadata -->

The metadata GET must return HTTP 200 with `application/json`, the exact
configured audience in `resource`, and the configured issuer in
`authorization_servers`. It requires no token. Adding a different query to
the metadata URL must return HTTP 404.
<!-- source: internal/component/mcp/oauth.go -- writeResourceMetadata -->
<!-- source: internal/component/mcp/streamable.go -- ServeHTTP -->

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
<!-- source: internal/component/mcp/jwt.go -- verifyJWT -->
<!-- source: internal/component/mcp/oauth.go -- mapVerifyError -->
<!-- source: internal/component/mcp/audit.go -- recordMCPAuthFailure -->

Test key rotation only in a lab you control. Publish the replacement
signing key before issuing tokens that name its `kid`. An unknown key can trigger a fetch once the 30-second
minimum interval has elapsed. To check expiry failure, remove a previously
accepted key and make the JWKS endpoint unavailable. Once the 15-minute cache
lifetime ends, even a still-unexpired token using that key must receive HTTP
401. Restoring a valid JWKS permits a later rate-limited refresh to recover.
<!-- source: internal/component/mcp/jwks.go -- LookupJWK, fetchIfAllowed -->

## Protocol

Ze speaks JSON-RPC 2.0 over Streamable HTTP revision `2026-07-28`.
Every message is a separate POST to `/mcp`. There is no handshake,
`Mcp-Session-Id`, GET stream or server-initiated request. A client can
start with `server/discover`, then list tools and call one. It can also
call a known tool directly.
<!-- source: internal/component/mcp/streamable.go -- ProtocolVersion, Endpoint, ServeHTTP, handlePOST -->
<!-- source: internal/component/mcp/streamable_tools.go -- dispatchMethod -->

### Request headers

| Header | Required | Must equal |
|--------|----------|------------|
| `MCP-Protocol-Version` | Always | `params._meta["io.modelcontextprotocol/protocolVersion"]` |
| `Mcp-Method` | Always | the body's `method` |
| `Mcp-Name` | `tools/call`, `resources/read`, `prompts/get` | `params.name` (`tools/call`, `prompts/get`) or `params.uri` (`resources/read`) | <!-- doc-links: ignore (JSON-RPC method name, not a path) -->

<!-- source: internal/component/mcp/headers.go -- validateStandardHeaders, mcpNameSource -->

| `params._meta` key | Required | Purpose |
|--------------------|----------|---------|
| `io.modelcontextprotocol/protocolVersion` | Yes | The revision this request speaks |
| `io.modelcontextprotocol/clientCapabilities` | Yes | What the client supports. Send `{}` for none |
| `io.modelcontextprotocol/clientInfo` | No | Client name and version, for logs and display only |

<!-- source: internal/component/mcp/meta.go -- parseRequestMeta -->

To list the tools on the lab listener, supply the same header file.

```bash
curl --silent --show-error --include --header @mcp.header http://127.0.0.1:9718/mcp \
  -H 'Content-Type: application/json' \
  -H 'MCP-Protocol-Version: 2026-07-28' \
  -H 'Mcp-Method: tools/list' \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{
        "io.modelcontextprotocol/protocolVersion":"2026-07-28",
        "io.modelcontextprotocol/clientCapabilities":{}}}}'
```
<!-- source: internal/component/mcp/streamable_tools.go -- dispatchMethod, allTools -->

Declare capabilities on each request. To support [background tasks](../tasks/index.md),
add `io.modelcontextprotocol/tasks` under `clientCapabilities.extensions`.
A bare `tasks` field does not enable the extension. Without the extension
Ze runs the tool synchronously and refuses task methods with `-32021`.
With it, Ze can return a task handle when the tool requires background
execution.
<!-- source: internal/component/mcp/meta.go -- parseClientCapabilities -->
<!-- source: internal/component/mcp/streamable_tools.go -- callTool, failMissingTasksCapability -->

Every successful response includes `_meta["io.modelcontextprotocol/serverInfo"]`
in the result. A finished result has `resultType: "complete"`. A task
handle has `resultType: "task"`. A form request has
`resultType: "input_required"`.
<!-- source: internal/component/mcp/streamable_tools.go -- ok, resultMeta, createTask -->
<!-- source: internal/component/mcp/mrtr.go -- newInputRequiredResult -->

### Errors

| Code | HTTP | When |
|------|------|------|
| `-32020` | 400 | A required header is missing, or disagrees with the body |
| `-32021` | 400 | The request needs a capability its `_meta` did not declare. `data.requiredCapabilities` names it |
| `-32022` | 400 | The declared version is not one this server implements. `data.supported` lists what is |
| `-32602` | 400 | A required `params._meta` field is missing or malformed, or `requestState` was supplied |
| `-32601` | 404 | Unknown method. Read the JSON-RPC error to distinguish it from a missing endpoint |
| n/a | 405 | GET or DELETE to `/mcp` |

<!-- source: internal/component/mcp/streamable_tools.go -- failUnsupportedVersion, failMissingTasksCapability -->
<!-- source: internal/component/mcp/streamable.go -- handlePOST, httpStatusForDispatch -->

At dispatch, unknown methods return 404 and missing task capabilities
return 400. Other JSON-RPC errors during dispatch, such as `-32602` for
an unknown tool or bad `taskId`, use HTTP 200. An earlier client's
`initialize` request without the required headers fails before dispatch
with `-32020` and the supported revision.
<!-- source: internal/component/mcp/headers.go -- initializeEraError -->
<!-- source: internal/component/mcp/streamable.go -- httpStatusForDispatch -->

### server/discover

A client can send `server/discover` to read `supportedVersions`,
`capabilities` and `instructions`. The `capabilities.extensions` map
advertises `io.modelcontextprotocol/ui` for MCP Apps and
`io.modelcontextprotocol/tasks` for task handles. Both settings objects
are empty.
<!-- source: internal/component/mcp/discover.go -- serverDiscover, serverCapabilities, instructions -->

### Resources and MCP Apps

Use `resources/list` to find URIs and `resources/read` to read one.
Set `Mcp-Name` to the value of `params.uri`. These methods need no
client capability declaration beyond the required `clientCapabilities`
object. When the daemon supplies command dispatch, `ze://diagnostics` returns
the live JSON answer to `show system diagnostics` after the same scope check.
An unknown `ze://` URI returns `resource not found`.
<!-- source: internal/component/mcp/resources.go -- resourcesList, resourcesRead, readDiagnosticsResource -->
<!-- source: internal/component/mcp/headers.go -- mcpNameSource -->

For an embedded file, use the exact `ui://` URI from the list. Ze rejects
unclean paths and paths deeper than eight segments with `invalid uri`.
An absent file returns `resource not found`. To display a panel in a
sandbox, declare the UI extension with support for HTML. For groups
annotated with `ze:ui-resource`, `_meta.ui.resourceUri` then points to
the panel. Other clients receive the tools without the panel metadata.
<!-- source: internal/component/mcp/resources.go -- validateResourceURI, readResource -->
<!-- source: internal/component/mcp/apps.go -- clientSupportsUIApps, gateUIMeta -->
<!-- source: internal/component/mcp/tools.go -- groupUIResource -->

### Result caching

Keep each cached result private to the caller. Ze supplies these
lifetimes automatically.

| Method | `ttlMs` | `cacheScope` |
|--------|---------|--------------|
| `resources/read` (`ze://` URIs) | `5000` (5 s) | `private` |
| `tools/list` | `60000` (60 s) | `private` | <!-- doc-links: ignore (JSON-RPC method name, not a path) -->
| `server/discover` | `60000` (60 s) | `private` |
| `resources/list` | `3600000` (1 h) | `private` |
| `resources/read` (`ui://` URIs) | `3600000` (1 h) | `private` |
<!-- source: internal/component/mcp/caching.go -- cacheTTLByMethod, cacheScopePrivate, ttlLiveStateMs -->

`tools/call` and the three `tasks/*` methods (`tasks/get`, `tasks/update`, <!-- doc-links: ignore (JSON-RPC method name, not a path) -->
`tasks/cancel`) carry no hints. Do not cache these results.
A task's `ttlMs` tells the client how long the handle remains available.
<!-- source: internal/component/mcp/caching.go -- stampCacheHints -->
<!-- source: internal/component/mcp/streamable_tools.go -- createTask -->

#### Refresh the tool list after a reload

Ze has no push invalidation for the tool list, so `ttlMs` is the only signal a
client gets. **For up to 60 seconds after a config reload, a client can still
offer a command that the reload removed.**<a id="known-limitation-a-reload-takes-up-to-60-seconds-to-reach-clients"></a>
<!-- source: internal/component/mcp/caching.go -- ttlRegistryDerivedMs -->

If a call fails after a reload, request the tool list again. A fresh
request reads the current registry.
<!-- source: internal/component/mcp/streamable_tools.go -- allTools -->
<!-- source: internal/component/mcp/caching.go -- ttlRegistryDerivedMs -->

## Tools

Call `tools/list` on the daemon to get the current names and input schemas. <!-- doc-links: ignore (MCP method name) -->
Ze lists `ze_execute` and `ze_reference` first, then builds tools from
registered commands. A command marked `ze:hidden` on its node or an
ancestor stays out of the list. Interactive views and streaming commands
can lack a one-shot MCP form.
<!-- source: internal/component/mcp/streamable_tools.go -- allTools -->
<!-- source: cmd/ze/hub/command_meta.go -- buildCommandMeta -->
<!-- source: internal/component/command/surface.go -- AnswerSurface, answerOfflineRoot, answerView -->

A tool can expose subcommands in an `action` enum and a peer selector
where supported. Use the typed parameters in the returned schema.
A property's `title` comes from the YANG leaf's `ze:help` and its
`description` comes from the leaf's description. Missing text stays
absent. Groups without typed parameters accept an `arguments` string.
<!-- source: internal/component/mcp/tools.go -- toolName, groupCommands, buildToolDef, addYANGParams -->

Every generated tool accepts an ordered `pipe` list. If the daemon lists
`ze_show_rib` with this schema, pass these arguments to count received
BGP routes. The equivalent command is `show rib bgp | received | count`.
An unsupported operation returns the valid operations.

```json
{
  "pipe": [
    {"name": "limit", "args": ["protocol", "bgp"]},
    {"name": "received"},
    {"name": "count"}
  ]
}
```
<!-- source: internal/component/mcp/tools.go -- generatedCommand -->
<!-- source: test/plugin/mcp-derived-tool-pipe-list.ci -- ze_show_rib and equivalent command -->

If Ze cannot build one tool's schema, the list request returns `-32603`
instead of a partial list. Report the full schema error at
<https://github.com/ze-software/ze/issues>. If the message says
`command metadata unavailable`, run `ze doctor` to inspect plugin registration.
See [MCP client verification](https://github.com/ze-software/ze/blob/main/docs/contributing/mcp-client-verification.md)
for the tool list size reported by specific clients.
<!-- source: internal/component/mcp/streamable_tools.go -- allTools, checkCommandScope -->
<!-- source: internal/component/mcp/tools.go -- generateTools, buildToolDef -->

### ze_execute

Set `arguments.command` to a command the daemon supports. Use the
[read request](#read-the-command-reference) with `Mcp-Name: ze_execute`.
Set `params.name` to `ze_execute` and `params.arguments` to an object
such as `{"command":"show bgp peer"}`. Keep the `_meta` block in `params`.
<!-- source: internal/component/mcp/headers.go -- validateStandardHeaders -->
<!-- source: internal/component/mcp/tools.go -- toolHandlers -->

The daemon can serve local commands such as `show env list`,
`show config validation <file>`, `request support archive` and
`show doctor` (the daemon form of `ze doctor`). Configuration file
arguments refer to the daemon's configuration directories. A client
cannot use stdin for those files. See [daemon commands](../../../architecture/api/commands/index.md).
<!-- source: internal/component/plugin/dispatch/local_bridge.go -- loadLocalData -->
<!-- source: cmd/ze/hub/command_meta.go -- buildCommandMeta -->
<!-- source: internal/component/command/caller_path.go -- CallerPath -->

The input schema requires `command` unless the client declares form-mode
[elicitation](../elicitation/index.md). With form support, an omitted command
returns `resultType: "input_required"`. The `inputRequests` map holds an
`elicitation/create` request under `ze_execute_command`. Retry the original
call with a new ID and `params.inputResponses`. Ze stores no prompt state.
Omit `requestState`. A client that supports only URL mode receives the
missing-argument error.
<!-- source: internal/component/mcp/mrtr.go -- gateExecuteCommandRequired, askForCommand, resolveExecuteCommand, rejectUnsolicitedRequestState -->
<!-- source: internal/component/mcp/streamable_tools.go -- allTools -->

### ze_reference

Call this tool without arguments. It returns the binary's command
reference as JSON inside a text item. Parse it to inspect commands, RPC
dispatch keys, plugins, families and configuration services. Empty lists
are `[]`. Notification schemas describe available fields and do not create
an event subscription.
<!-- source: internal/component/mcp/tools.go -- toolHandlers, TextResult -->
<!-- source: internal/component/aihelp/aihelp.go -- Build, orEmpty -->
<!-- source: internal/component/mcp/streamable_tools.go -- dispatchMethod -->

### Read a command result

For generated commands and `ze_execute`, read the text items in order.
If a command succeeds with a warning, the first item holds the data.
The second holds `Warning` and any diagnostic text. A warning alone
does not set `isError`.
<!-- source: internal/component/mcp/tools.go -- answerResult -->

If `isError` is true, keep any completed data in the first item. Read
the remaining items for warnings and the failure. If there is no data,
Ze returns only the error.
<!-- source: internal/component/mcp/tools.go -- failedAnswerResult, run, toolHandlers -->

## Announce and withdraw a lab route

**Use an isolated BGP lab.** These commands change the routes sent to a
peer. The lab reader cannot run them. This example assumes a peer named
`peer1`, an IPv4 unicast session, the
BGP RIB, an unused lab prefix `198.51.100.0/24` and a reachable lab next
hop `192.0.2.1`. Substitute your lab's values.
<!-- source: internal/component/mcp/streamable_tools.go -- checkExecuteToolScope, checkCommandScope -->
<!-- source: internal/component/bgp/plugins/cmd/update/update_text.go -- ParseUpdateText -->
<!-- source: internal/plugins/help/help_ai.go -- printPeerSelectors, printRIBPipeline -->

Use a separate identity with permission to run the commands. This
example grants both scopes so the client can verify its changes. Merge
the MCP settings into your lab router's configuration, replace the secret
and restart Ze. Connect the client to the lab listener with the new token.
If the router uses authorization, also create a user named `route-lab` with a
`profile` that allows these commands.

```ze
environment {
    mcp {
        enabled true
        auth-mode secret-list
        identity route-lab {
            secret replace-with-a-new-lab-secret
            scope [ mcp.read mcp.write ]
        }
        server main {
            ip 127.0.0.1
            port 9718
        }
    }
}
```
<!-- source: internal/component/mcp/yang/ze-mcp-conf.yang -- identity, scope -->
<!-- source: internal/component/mcp/streamable_tools.go -- checkCommandScope -->
<!-- source: cmd/ze/hub/mgmt_auth_reload.go -- mcpAuthReloader -->

Use the current tool list and `ze_reference` to confirm command support.
Send each line as the `command` argument of a separate `ze_execute` call.
First confirm that `peer1` is Established and the prefix is absent from
its advertised routes.

```text
show bgp peer
show rib bgp | limit peer peer1 | limit family ipv4/unicast | advertised
```
<!-- source: internal/plugins/help/help_ai.go -- printRecipes, printRIBPipeline -->

Announce to that peer only. Check the advertised routes again and look
for the test prefix. Check the receiving peer separately to confirm receipt.

```text
send bgp peer1 update text origin igp next-hop 192.0.2.1 nlri add 198.51.100.0/24
show rib bgp | limit peer peer1 | limit family ipv4/unicast | advertised
```
<!-- source: internal/plugins/help/help_ai.go -- printUpdateSyntax, printPeerSelectors, printRIBPipeline -->
<!-- source: test/plugin/mcp-announce.ci -- ze_execute announcement and peer receipt -->

Withdraw the same prefix and confirm it disappears from the advertised
routes. Check that the peer received the withdrawal.

```text
send bgp peer1 update text nlri del 198.51.100.0/24
show rib bgp | limit peer peer1 | limit family ipv4/unicast | advertised
```
<!-- source: internal/component/bgp/plugins/cmd/update/update_text.go -- ParseUpdateText -->
<!-- source: test/plugin/ipv4-announce-withdraw.ci -- nlri add and del -->

## AI Help Reference

Read the same reference locally with `ze help ai` or through the daemon
with `show command reference`. The listings come from registrations and
schemas. The recipes are authored examples. For live tool names, use
the [tool list](#tools).
<!-- source: internal/plugins/help/help_ai.go -- aiHelpAnswer, drawReferencePage, drawSummary, printRecipes -->
<!-- source: internal/component/aihelp/aihelp.go -- Build -->

| Command | Content |
|---------|---------|
| `ze help ai` | Summary with counts and quick start |
| `ze help ai '\|' json` | The full reference as JSON under `command-reference` |
| `ze help ai cli` | CLI subcommands (ze bgp, ze config, ...) |
| `ze help ai api` | Daemon API commands with parameters (YANG RPCs) |
| `ze help ai mcp` | MCP tools with parameters and examples |
| `ze help ai dispatch` | Dispatch keys for daemon commands |
| `ze help ai all` | Full listings, examples and guidance |
<!-- source: internal/plugins/help/help_ai.go -- aiHelpAnswer, drawReferencePage, drawSummary -->
<!-- source: internal/component/aihelp/aihelp.go -- Reference, RPC, Leaf, Plugin, Service -->

The JSON reference includes commands, RPCs, notifications, dispatch keys,
plugins, families, built-in families and services. The following fields
describe the entries.

| Entry | Fields |
|-------|--------|
| RPC | `short-help` gives the summary. `description` is present when the module supplies an explanation. |
| RPC flags | `modeled` marks a YANG declaration, `builtin` a built-in handler, and `read-only` a dispatch key available to a read-only operator. |
| RPC `input` and `output`, notification `leaves` | Each leaf supplies its own `short-help` and `description` where declared. |
| Plugin | `rfcs` lists the RFCs the plugin declares. |
| Service | `leaves` gives the type, default and summary of each setting. `env-vars` lists environment variables. |
<!-- source: internal/component/aihelp/aihelp.go -- Build, Reference, RPC, Leaf, Plugin, Service -->

A section's `| json` output lists section names under `sections` and
includes only the fields for that section. Ze refuses flags by name and
shows the command's usage.
<!-- source: internal/plugins/help/help_ai.go -- answerAIHelp, selectSections, narrowReference -->

## Agent Tooling

At a local shell, use these commands to inspect a configuration or
prepare an agent without a running daemon.

| Command | Purpose |
|---------|---------|
| `ze show config validation router.conf '\|' json` | Structured diagnostics with stable codes |
| `ze show diagnostic <code> '\|' json` | Explain a diagnostic code |
| `ze config fix --plan <file>` | Plan-only repair candidates |
| `ze show skills`, `ze show skills '\|' json` | List bundled agent skills |
| `ze show skill '\|' limit name ze '\|' recursive` | Read the expanded skill bundled with this binary |
| `ze show agent context` | The Ze version, whether the daemon answers, and the guide to read |
| `ze create agent skill`, `ze show agent skill`, `ze delete agent skill [agent <name\|all>]` | Install, report and remove the `ze` stub skill in the caller's agent harnesses |
<!-- source: internal/component/config/cli/register.go -- show config validation -->
<!-- source: internal/component/config/cli/cmd_fix.go -- cmdFix -->
<!-- source: internal/plugins/explain/register.go -- cmdShowDiagnostic -->
<!-- source: internal/plugins/skills/register.go -- local command registration -->
<!-- source: internal/plugins/skills/yang/ze-skills-cmd.yang -- show skill, show agent context, agent skill -->

To set Claude Code or Codex up with the `ze` skill and its session-start hook,
step by step, see [Use Ze with an AI agent](../../ai-agent/index.md).

An agent connected over MCP can run on a machine with no `ze` binary, so the
three agent skill commands answer it differently through the daemon. They
leave the daemon's host unchanged and list the files to place
(create, show) or remove (delete) in the agent's own home. Each entry gives the
default path relative to the home directory (`~/.claude/skills/ze/SKILL.md`,
`~/.agents/skills/ze/SKILL.md`), the state `not-inspected` and, for create
and show, the stub's content. That stub tells the agent to ask the Ze system
for `show skill | limit name ze` over the existing connection. The answer
omits the session-start hook, which needs a local `ze`.
<!-- source: internal/plugins/skills/agent_skill.go -- remoteAnswer, stubText, agentPlan -->

## Testing

The functional test client `le test mcp` reads one directive per line.
Each request is a separate POST. Pass the server's bearer token with
`--token`. Use a disposable test secret because it appears in the process
arguments.
<!-- source: internal/test/cli/cmd_mcp.go -- CmdMcp, directive -->

A test daemon can use the following loopback listener. **On a router with
no authorization profile, any caller with this secret can run commands that
change the router.** Use another secret on a host you share.

```ze
environment {
    mcp {
        enabled true
        auth-mode secret
        secret mcp-secret-token
        server main {
            ip 127.0.0.1
            port 9718
        }
    }
}
```
<!-- source: internal/component/mcp/yang/ze-mcp-conf.yang -- auth-mode, secret, server -->
<!-- source: internal/component/mcp/bearer.go -- bearerAuthenticator.Authenticate -->

With that test daemon running, wait for the reference tool and read it.

```bash
printf '%s\n' 'wait-tool ze_reference' '@ze_reference {}' | le test mcp --port 9718 --token mcp-secret-token
```
<!-- source: internal/test/cli/cmd_mcp.go -- CmdMcp, directive -->
<!-- source: internal/test/cli/cmd_mcp_calls.go -- waitTool, callTool -->

### Client options

| Flag | Purpose |
|------|---------|
| `--port <port>` | MCP server port (required) |
| `--token <token>` | Bearer token, sent on every request |
| `--timeout <duration>` | Connection timeout (default 10s) |
| `--tasks` | Declare the `io.modelcontextprotocol/tasks` extension in every request's `_meta.clientCapabilities` |
| `--elicit <modes>` | Declare `form`, `url`, `form,url` or `empty` (an empty object allows forms) |
<!-- source: internal/test/cli/cmd_mcp.go -- CmdMcp -->

Resources are a server capability. There is no `--resources` flag.
<!-- source: internal/component/mcp/resources.go -- resourcesList, resourcesRead -->

### Test directives

| Directive | Description |
|-----------|-------------|
| `# comment` | Ignored |
| `<command>` | Run through `ze_execute` |
| `@tool_name {json}` | Call a specific MCP tool with JSON arguments |
| `wait <duration>` | Pause (for example, `wait 2s`) |
| `wait-established` | Poll until a BGP peer is Established |
| `wait-peers` | Poll until at least one peer exists |
| `wait-tool <name>` | Poll `tools/list` until the named tool appears | <!-- doc-links: ignore (JSON-RPC method name, not a path) -->
| `task-call <tool> [<json>]` | Ordinary `tools/call` the server must answer with `resultType: "task"`. Prints the taskId. There is no client-side opt-in. The server decides from `ze:task-support` | <!-- doc-links: ignore (JSON-RPC method name, not a path) -->
| `call-sync <tool> [<json>]` | Ordinary `tools/call` the server must answer synchronously (`resultType: "complete"`, no taskId). Prints the result text | <!-- doc-links: ignore (JSON-RPC method name, not a path) -->
| `task-get <id>` | Get task status |
| `task-result <id>` | Print the result a terminal task carries. Reads it off `tasks/get`, since `tasks/result` no longer exists |
| `task-update <id> [<json>]` | Call `tasks/update` with optional `inputResponses`. Requires an empty acknowledgment |
| `task-cancel <id>` | Cancel a task. Requires an empty acknowledgment |
| `task-wait <id> <state>` | Poll until task reaches state |
| `tools-size` | Report the tool count, total bytes, largest tool and schema limits |
| `tools-order-stable [<calls>]` | Compare the complete tool list across requests (default three) |
<!-- source: internal/test/cli/cmd_mcp.go -- directive, taskDirective, sizeDirective, orderDirective -->

`tools-size` prints one violation per tool and limit. Look for a schema
over 13,312 bytes, depth over ten, an `enum` without a sibling `type`, or
`oneOf`, `allOf` or `anyOf`. The directive can exit successfully with
violations. The structural limits test rejects any violation line.
<!-- source: internal/test/cli/cmd_mcp_calls.go -- measureToolsSize, toolSchemaBytesMax, toolSchemaDepthMax -->
<!-- source: test/plugin/mcp-tools-list-structural-limits.ci -- tools-size violations -->

`$LAST` substitutes the most recent directive output (for example, the taskId
from `task-call`). `task-update` and `task-cancel` deliberately do not update
it. Both return an empty acknowledgment, so `$LAST` still names the
taskId from `task-call`.

<!-- source: internal/test/cli/cmd_mcp.go -- taskDirective -->

### Protocol probes

Each `probe-*` directive queues one change for the next `probe`. It sends
the request, prints one result line and clears the queue. With no queued
changes, `probe` sends a conformant request.
<!-- source: internal/test/cli/cmd_mcp.go -- probeDirective, probe -->

| Directive | Description |
|-----------|-------------|
| `probe-header <name> <value\|->` | Set a request header verbatim, with no sentinel encoding. `-` omits it |
| `probe-meta <key> <value\|->` | Set a `params._meta` field. `-` omits it. The short keys `protocolVersion`, `clientInfo` and `clientCapabilities` expand to their `io.modelcontextprotocol/` names |
| `probe-method <verb>` | HTTP verb for the next probe (default POST), for asserting the 405 on GET and DELETE |
| `probe-body <json\|->` | Send this exact request body. `-` sends an empty body |
| `probe <method> [<json params>]` | Send one request and print `probe status=<http> code=<jsonrpc\|ok\|none> [data=<json>] [result=<json>] message=<text>` |

<!-- source: internal/test/cli/cmd_mcp.go -- probeDirective, queueMeta, formatProbeResult -->

`MCP-Protocol-Version` is derived from the `_meta` protocolVersion value.
`probe-meta protocolVersion 2025-06-18` therefore sends a consistent pair, which
tests version rejection (`-32022`). `probe-header MCP-Protocol-Version 2025-06-18` sends a header/body mismatch, which tests `-32020`.
<!-- source: internal/test/cli/cmd_mcp.go -- probeDirective, probe -->


## Related tasks

- [Remote access](https://ze-software.net/release/master/guides/mcp/remote-access/) — Set up TLS or an SSH tunnel for a remote client.
- [Discover commands](https://ze-software.net/release/master/guides/mcp/overview/#tools) — List tools generated from the live command registry.
- [Background tasks](https://ze-software.net/release/master/guides/mcp/tasks/) — Track a long-running tool call and retrieve its result.
- [Request missing input](https://ze-software.net/release/master/guides/mcp/elicitation/) — Handle a form request and retry the tool call.
- [How MCP works in Ze](https://ze-software.net/release/master/features/mcp-integration/) — Explore tool discovery, client compatibility and embedded panels.


## Feature overview

- [MCP Integration](https://ze-software.net/release/master/features/#feature-mcp) — Connect an AI client to Ze to inspect routes and run commands.


## Implementation evidence

- [MCP Integration](https://ze-software.net/release/master/reference/feature-status/#feature-mcp-integration) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
