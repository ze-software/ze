# MCP Remote Access

<!-- source: internal/component/mcp/yang/ze-mcp-conf.yang -- bind-remote, auth-mode, oauth, tls -->
<!-- source: internal/component/config/loader_extract.go -- MCPListenConfig.Validate -->

Ze's MCP server defaults to loopback binding (`127.0.0.1`). Two patterns make
it reachable from other machines:

1. **Tunnel-based** (recommended for dev): keep MCP on loopback, use SSH or
   WireGuard as the encrypted transport. Operator does not have to manage
   TLS certs.
2. **Native remote**: bind MCP to a non-loopback address with authentication
   and TLS. Operator-managed certificate; client-side discovery via RFC 9728.

## Option 1: Tunnel-based (loopback binding)

MCP binds `127.0.0.1` and you tunnel from your client host. A loopback listener
needs no TLS, but it needs a credential like any other: without one, Ze opens no
MCP listener. On a router with no authorization profile, a caller with the
shared secret can also run commands that change the router
([What a caller without a name can run](../overview/index.md#what-a-caller-without-a-name-can-run)).
Use `auth-mode secret-list` unless you alone use both hosts.

<!-- source: internal/component/mcp/bearer.go -- bearerAuthenticator.Authenticate, bearerListAuthenticator -->
<!-- source: cmd/ze/hub/mgmt_guard.go -- mcpMgmtListener, filterMgmtListener -->
<!-- source: internal/component/authz/register.go -- authorizeWithNilStore -->

## Starting the MCP Server

This example makes a random shared secret, saves it in a header file for `curl`,
and starts Ze with it. `bgp.conf` is your configuration file.

```bash
(
  set -e
  umask 077
  token=$(openssl rand -hex 32)
  printf 'Authorization: Bearer %s\n' "$token" > mcp.header
  ZE_MCP_SECRET="$token" ze start --mcp 8080 bgp.conf
)
```
<!-- source: cmd/ze/hub/source_access.go -- planMCPStartup -->

This listens on `127.0.0.1:8080`. Only local connections are accepted. Copy
`mcp.header` to each client host and keep it private. The `curl` examples below
read the credential from it.

## SSH Port Forwarding

SSH forwards a port on the remote machine's loopback to your local machine (or
vice versa). The traffic is encrypted inside the SSH session.

### Forward a Remote MCP Port to Your Local Machine

You have Ze running on `router.example.com` with `--mcp 8080`. You want to
reach it from your laptop.

```bash
# On your laptop:
ssh -L 8080:127.0.0.1:8080 user@router.example.com
```

This binds `127.0.0.1:8080` on your laptop. Requests to `localhost:8080` travel
through the SSH tunnel and arrive at `127.0.0.1:8080` on the router.

```bash
# Test from your laptop:
curl --silent --show-error http://localhost:8080/mcp \
  --header @mcp.header \
  -H 'Content-Type: application/json' \
  -H 'MCP-Protocol-Version: 2026-07-28' \
  -H 'Mcp-Method: tools/list' \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{
        "io.modelcontextprotocol/protocolVersion":"2026-07-28",
        "io.modelcontextprotocol/clientCapabilities":{}}}}'
```

### Let a Remote Machine Reach Your Local MCP

You have Ze running locally with `--mcp 8080`. You want a remote machine to
reach it.

```bash
# On your local machine:
ssh -R 8080:127.0.0.1:8080 user@remote.example.com
```

This binds `127.0.0.1:8080` on the remote machine. Programs there can connect
to `localhost:8080` and the traffic tunnels back to your local Ze.

**Every user and process on the remote machine can reach this port, not only your
account.** Only the credential keeps them out. Before you open a reverse tunnel,
configure [`auth-mode secret-list`](../overview/index.md#secret-list-per-identity-secrets)
with a `scope` for each identity, so that you can withdraw one without changing
the others.

> **Note:** By default, SSH remote forwards bind to `127.0.0.1` on the remote
> side. This is correct -- do not set `GatewayPorts yes` in `sshd_config`, as
> that would expose the port on all interfaces.

### Running in the Background

Add `-f -N` to run the tunnel without an interactive shell:

```bash
ssh -f -N -L 8080:127.0.0.1:8080 user@router.example.com
```

`-f` backgrounds after authentication. `-N` skips shell execution.

To make it persistent across reboots, use `autossh` or a systemd unit:

```ini
# /etc/systemd/system/ze-mcp-tunnel.service
[Unit]
Description=SSH tunnel to Ze MCP
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=/usr/bin/ssh -N -L 8080:127.0.0.1:8080 user@router.example.com
Restart=on-failure
RestartSec=10

[Install]
WantedBy=multi-user.target
```

Use key-based authentication (no passphrase, or with `ssh-agent`) for unattended
tunnels.

### Multiple MCP Servers

Forward different remote MCP ports to different local ports:

```bash
ssh -L 8081:127.0.0.1:8080 user@router-a.example.com &
ssh -L 8082:127.0.0.1:8080 user@router-b.example.com &
```

`localhost:8081` reaches router-a, `localhost:8082` reaches router-b.

## WireGuard Tunnel

WireGuard creates a persistent encrypted tunnel between two machines. Each peer
gets an IP address on the tunnel interface. Ze's MCP server still binds to
`127.0.0.1`, so you combine WireGuard with a local port forward using `socat`
or SSH.

### Setup Overview

```
[laptop wg0: 10.0.0.2] ---WireGuard--- [router wg0: 10.0.0.1]
                                           |
                                     127.0.0.1:8080 (ze --mcp 8080)
```

### Router Side (where Ze runs)

```ini
# /etc/wireguard/wg0.conf
[Interface]
Address = 10.0.0.1/24
ListenPort = 51820
PrivateKey = <router-private-key>

[Peer]
PublicKey = <laptop-public-key>
AllowedIPs = 10.0.0.2/32
```

Ze binds MCP to `127.0.0.1:8080`. The WireGuard interface alone does not expose
it -- you need a local relay.

**Option A: socat relay (lightweight)**

```bash
socat TCP-LISTEN:8080,bind=10.0.0.1,fork TCP:127.0.0.1:8080
```

This listens on the WireGuard IP (`10.0.0.1:8080`) and forwards to Ze's
loopback port. Only WireGuard peers can reach `10.0.0.1`.

**Option B: SSH over WireGuard (no relay needed)**

Skip socat entirely. From the laptop, SSH to the router's WireGuard IP and
forward the port:

```bash
ssh -L 8080:127.0.0.1:8080 user@10.0.0.1
```

This is the cleanest approach: WireGuard encrypts the outer transport, SSH
forwards the port, and Ze never leaves loopback.

### Laptop Side

```ini
# /etc/wireguard/wg0.conf
[Interface]
Address = 10.0.0.2/24
PrivateKey = <laptop-private-key>

[Peer]
PublicKey = <router-public-key>
Endpoint = router.example.com:51820
AllowedIPs = 10.0.0.1/32
PersistentKeepalive = 25
```

If using socat on the router:

```bash
curl --silent --show-error http://10.0.0.1:8080/mcp \
  --header @mcp.header \
  -H 'Content-Type: application/json' \
  -H 'MCP-Protocol-Version: 2026-07-28' \
  -H 'Mcp-Method: tools/list' \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{
        "io.modelcontextprotocol/protocolVersion":"2026-07-28",
        "io.modelcontextprotocol/clientCapabilities":{}}}}'
```

If using SSH over WireGuard:

```bash
curl --silent --show-error http://localhost:8080/mcp \
  --header @mcp.header \
  -H 'Content-Type: application/json' \
  -H 'MCP-Protocol-Version: 2026-07-28' \
  -H 'Mcp-Method: tools/list' \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{
        "io.modelcontextprotocol/protocolVersion":"2026-07-28",
        "io.modelcontextprotocol/clientCapabilities":{}}}}'
```

### Generating WireGuard Keys

```bash
wg genkey | tee privatekey | wg pubkey > publickey
```

Run on both machines. Exchange public keys. Keep private keys secret.

## Which Approach to Use

| Criteria | SSH Forwarding | WireGuard + socat | WireGuard + SSH |
|----------|---------------|-------------------|-----------------|
| Setup effort | Minimal | Moderate | Moderate |
| Persistent | With systemd/autossh | Yes | With systemd/autossh |
| Multi-service | One tunnel per port | One tunnel, many ports | One tunnel + SSH forward |
| MCP stays on loopback | Yes | No (socat binds wg0 IP) | Yes |
| Extra software | None (SSH is standard) | WireGuard + socat | WireGuard + SSH |

**Recommendation:** SSH forwarding for ad-hoc access. WireGuard + SSH for
permanent infrastructure where you already run WireGuard between sites.

## Option 2: Native remote binding

When tunnelling is impractical (many clients, unattended fleets, OAuth-managed
identities), bind MCP directly to a non-loopback address with TLS and
authentication:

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
            source-address       auto;
        }
        tls {
            cert /etc/ze/mcp.pem;
            key  /etc/ze/mcp.key;
        }
        server public {
            ip 0.0.0.0;
            port 443;
        }
    }
}
```

Issuer and audience identifiers are exact, case-sensitive strings. Configure
the issuer exactly as its RFC 8414 document reports it, including any trailing
slash, and have the authorization server issue tokens with that exact `iss`
and the configured `aud`. Neither identity is canonicalized. Both URLs must
use HTTPS, have a host and contain no userinfo or fragment; the issuer cannot
have a query. The audience may have a query, which also appears in the
protected-resource metadata URL.

The required `source-address` is the address Ze contacts the authorization
server from, and `auto` lets the operating system choose it.
Discovery and JWKS fetches require trusted HTTPS, including every redirect.
Loopback HTTP for the MCP listener behind a tunnel does not relax those
outbound requirements. See [Checking OAuth over HTTP](../overview/index.md#checking-oauth-over-http)
for an authenticated request and rejection checks.

Alternatively for smaller deployments, use `auth-mode secret-list` with
per-identity secrets:

```ze
environment {
    mcp {
        enabled true;
        bind-remote true;
        auth-mode secret-list;
        identity alice { secret <alice-random-secret>; scope [ mcp.read mcp.write ]; }
        identity bob   { secret <bob-random-secret>; scope [ mcp.read ]; }
        tls {
            cert /etc/ze/mcp.pem;
            key  /etc/ze/mcp.key;
        }
        server public {
            ip 0.0.0.0;
            port 443;
        }
    }
}
```

### Config verify rejects unsafe combinations

`ze config validate` rejects at verify time:

| Configuration | Rejection |
|---------------|-----------|
| `bind-remote true` without `auth-mode` | `bind-remote requires auth-mode secret, secret-list or oauth` |
| `auth-mode none`, which earlier versions accepted, or any other unknown value | The value is not one of `secret`, `secret-list` and `oauth` |
| Any non-loopback listener without TLS (`secret`, `secret-list`, `oauth`, or a `secret` leaf alone) | `refusing to start MCP on non-loopback listener "<addr>" without TLS`, fix `set environment mcp tls cert <cert.pem> and set environment mcp tls key <key.pem>` |
| No credential, loopback listeners included, unless `ZE_MCP_SECRET` is set in the environment of the check | `refusing to start MCP on listener "<addr>" without authentication` (`on non-loopback listener` for another address) |
| `auth-mode secret` without `secret`, unless `ZE_MCP_SECRET` is set in the environment of the check | `auth-mode=secret requires secret, in the configuration or in ZE_MCP_SECRET` |
| `auth-mode oauth` without `oauth.authorization-server` | `auth-mode=oauth requires oauth.authorization-server` |
| `auth-mode oauth` without `oauth.audience` | `auth-mode=oauth requires oauth.audience` |
| `auth-mode secret-list` without any `identity` entries | `auth-mode=secret-list requires at least one identity` |
| Issuer or audience with HTTP, userinfo, a fragment or no host | Invalid OAuth URL |
| Issuer with a query, including an empty `?` | Invalid OAuth issuer |
| Only one of `tls.cert` and `tls.key`, in any auth mode | Both TLS paths required |

The two exposure rows are the management-listener rule gNMI follows
([Remote management listener guard](../../authentication/index.md#remote-management-listener-guard)).
At `ze start`, Ze applies that rule to the addresses MCP would bind from the
config, `--mcp`, or `ze.mcp.listen`, and it counts a secret from `--mcp-secret`.
With no credential, no address is started. With a credential and no TLS, only
the loopback addresses are started. Ze keeps running in both cases. An
unparseable `ze.mcp.listen` or an inconsistent `environment mcp` block leaves
MCP down while Ze keeps running. In each case, Ze logs an error with the fix
and reports it in `ze doctor` under `doctor-service-not-started`. `ze config
validate`, commits, reloads, and live address migration (`Reconfigure`) still
refuse the configuration. A remote authenticated listener never falls back to plaintext,
and a partial TLS configuration is never ignored.

<!-- source: internal/component/config/loader_extract.go -- MCPListenConfig.Validate, MCPExposure -->
<!-- source: internal/component/config/mcp_target.go -- ValidateMCP, MCPListenConfig.SettingsRefusal, MCPListenConfig.ExposureRefusals -->
<!-- source: cmd/ze/hub/main.go -- runYANGConfig -->
<!-- source: cmd/ze/hub/source_access.go -- planMCPStartup -->
<!-- source: cmd/ze/hub/mgmt_guard.go -- filterMgmtListener, mcpMgmtListener -->
<!-- source: cmd/ze/hub/service_not_started.go -- reportServiceNotStarted, listenUnreadable, blockUnservable -->
<!-- source: cmd/ze/hub/service_mcp.go -- checkMCPMigrationExposure -->

## Security Notes

- With `bind-remote false` (default), every server entry is force-rewritten
  to `127.0.0.1` at config extraction time, even if the operator writes
  `0.0.0.0`.
- For tunnel-based deployments, use key-based SSH authentication for
  unattended tunnels. Disable password authentication on routers exposed
  to the internet.
- With WireGuard + socat, every peer in `AllowedIPs`, and every user on the
  router, can reach the socat listener. Only the credential keeps them out, so
  use `auth-mode secret-list` to give each caller its own.
- `ze start --mcp` without `--mcp-secret` adds no credential. Set `auth-mode` and
  its secret in the configuration, or set `ZE_MCP_SECRET`. Without one, Ze opens
  no MCP listener.
- Rotate WireGuard keys periodically. Revoke a peer by removing its `[Peer]`
  block and reloading (`wg syncconf wg0 <(wg-quick strip wg0)`).
- For native remote deployments, rotate the TLS cert before it expires.
  Certificate/key files are loaded at startup; replacing them requires a
  daemon restart. Authentication-mode, identity, secret, issuer, audience and
  required-scope changes also require a restart. A config reload that changes
  those settings is rejected rather than accepted without taking effect.
- Each OAuth request validates its token locally. There is no token
  introspection or immediate per-token revocation at the authorization server.
  Rejected bearer credentials do not become audit actor names.
- JWKS refresh is rate-limited to 30 s minimum interval; an unknown-kid
  spray cannot trigger a JWKS-fetch flood against the AS.
- Add `allow-from` and `deny-from` under `environment mcp` to restrict which
  client addresses may connect to a remote MCP listener at `Accept` before
  HTTP (`ze_mcp_source_refused_total`); source lists supplement authentication
  and TLS and never replace them. See
  [Service source access lists](../../source-access-lists/index.md).
<!-- source: internal/component/mcp/yang/ze-mcp-conf.yang -- uses policy:source-access -->


## Feature overview

- [MCP Integration](https://ze-software.net/release/master/features/#feature-mcp) — Connect an AI client to Ze to inspect routes and run commands.


## Main guide

- [MCP Integration guide](https://ze-software.net/release/master/guides/mcp/overview/)


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
