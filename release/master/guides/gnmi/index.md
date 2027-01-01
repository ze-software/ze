# gNMI Guide

Ze includes a gNMI (gRPC Network Management Interface) server that exposes YANG-modeled configuration over the industry-standard gNMI protocol. This allows management by tools like gnmic, Ansible, and network controllers that speak gNMI.

Default feature-tag lists include `ze_gnmi`. A custom minimal build that needs
gNMI must include `-tags "ze_core ze_gnmi"`.
<!-- source: feature-gates.txt -- ze_gnmi -->
<!-- source: internal/le/repo/featuretags/daemontags.go -- DaemonTags -->
<!-- source: cmd/ze/hub/gnmi_infra.go -- gnmiBuild -->
<!-- source: internal/component/plugin/all/all_ze_gnmi.go -- gated gNMI imports -->

## Enabling gNMI

gNMI is disabled by default. Enable it via environment variables or YANG config.

### Per-user AAA authentication (default `auth-mode user`)

When `auth-mode` is omitted, gNMI defaults to `auth-mode user` and authenticates each RPC against Ze's live AAA chain (local users, TACACS+, RADIUS) using `username` and `password` gRPC metadata:

Environment variables:

    ze.gnmi.enabled=true
    ze.gnmi.listen=0.0.0.0:9339
    ze.gnmi.auth-mode=user
    ze.gnmi.tls.cert=/path/to/cert.pem
    ze.gnmi.tls.key=/path/to/key.pem

YANG config (in ze.conf):

```ze
environment {
    gnmi {
        enabled true;
        auth-mode user;
        tls {
            cert /path/to/cert.pem;
            key /path/to/key.pem;
        }
        server default {
            ip 0.0.0.0;
            port 9339;
        }
    }
}
```

### Shared-secret authentication (`auth-mode secret`)

For automation that uses a single shared secret instead of named AAA accounts, set `auth-mode secret` and `secret` (no `token` alias exists):

Environment variables:

    ze.gnmi.enabled=true
    ze.gnmi.listen=0.0.0.0:9339
    ze.gnmi.auth-mode=secret
    ze.gnmi.secret=your-shared-secret
    ze.gnmi.tls.cert=/path/to/cert.pem
    ze.gnmi.tls.key=/path/to/key.pem

YANG config (in ze.conf):

```ze
environment {
    gnmi {
        enabled true;
        auth-mode secret;
        secret your-shared-secret;
        tls {
            cert /path/to/cert.pem;
            key /path/to/key.pem;
        }
        server default {
            ip 0.0.0.0;
            port 9339;
        }
    }
}
```

### Loopback without TLS

A listener on loopback (`127.0.0.1` or `::1`) can omit TLS. It still needs a login:

```ze
environment {
    gnmi {
        enabled true;
        auth-mode secret;
        secret your-shared-secret;
        server local {
            ip 127.0.0.1;
            port 9339;
        }
    }
}
```
<!-- source: internal/component/config/loader_extract.go -- GNMIExposure -->

## Authentication and Authorization

gNMI gives no access to a caller that did not log in, on loopback too, reads included. Earlier versions had `auth-mode none`. Ze now refuses a configuration that uses it, as it refuses any unknown value.

In `user` mode, gNMI opens even when Ze has no local user, because the login server may be a remote RADIUS or TACACS+ server. Until a login succeeds, it refuses every call.
<!-- source: internal/component/config/loader_extract.go -- GNMIListenConfig.ModeRefusals, GNMIAuthModeAuthenticates -->

gNMI supports two `auth-mode` values (`environment gnmi auth-mode` / `ze.gnmi.auth-mode`):

| Mode | Credentials | Identity & RBAC | Allowed Listeners |
|------|-------------|-----------------|-------------------|
| `user` (default) | Single non-empty lowercase `username` and `password` gRPC metadata | Authenticated through Ze's live AAA chain (`Service: "gnmi"`), enforcing `system authorization login-service` sets and the caller's authorization profile per RPC | Any address with TLS; loopback may omit TLS |
| `secret` | `authorization: Bearer <secret>` gRPC metadata compared in constant time (SHA-256 + `subtle.ConstantTimeCompare`) against `environment gnmi secret` (`ze.gnmi.secret`) | Shared `api` identity (`ReadOnly=false`), checked against the shared authorizer | Any address with TLS; loopback may omit TLS |

`secret` must be non-empty when `auth-mode` is `secret`, and must be unset when `auth-mode` is `user`. Invalid combinations are refused by `ze config validate`, commit, and reload (`config-gnmi-invalid`), and leave gNMI unstarted at `ze start` (`doctor-service-not-started`) while the rest of Ze runs.

### Per-RPC RBAC and Commit Auditing

- `Capabilities`: accessible to any authenticated caller.
- `Get` and `Subscribe` (`ONCE` and `STREAM`): require `show config running` (`isReadOnly: true`) under the caller's authorization profile before reading the running config tree; unauthorized callers receive `PermissionDenied`.
- `Set`: checks every required write permission (`config edit`, `config set` for updates/replaces, `config delete` for deletes, and `config commit`) via shared `api.AuthorizeConfigWrite` before opening a config session. Denied writes return `PermissionDenied` with running configuration unchanged.
- Audit log: every failed authentication records an `auth-fail` entry under the `gnmi` surface (naming the attempted username in `user` mode and empty in `secret` mode, never logging password or secret bytes). Committed `Set` operations record `config-commit` under `gnmi` with the real authenticated username in `user` mode (or `api` in `secret` mode), never a hardcoded `"gnmi"` actor.

### STREAM Subscription Revocation

Open `Subscribe` `STREAM` subscriptions for local users are re-checked continuously against the live local user set and `login-service` policy. If a local user is removed, its credentials or profiles change (`UserGeneration` changes), or its `login-service` set excludes `gnmi` (unless it is the exempt local recovery account), the stream ends promptly with `Unauthenticated` without delivering post-reload updates. Remote AAA streams never consult the local user list and are re-checked only when they carry a `login-service` set.

### Refused-Login Rate Limiting

In `user` and `secret` modes, gNMI enforces a refused-login limit of 10 per minute for each client: one IPv4 address, or one IPv6 `/64` prefix. A login still being checked counts until its check ends. Past the limit, attempts from that client are rejected before invoking the AAA chain with gRPC `ResourceExhausted`, and counted in `ze_gnmi_login_refused_total{reason="limit"}`. Successful logins do not consume failure budget.

A request that Ze refuses before it checks a credential does not count, such as one that carries no credential. A wrong password or secret counts, and so does an `authorization` value that is not `Bearer <secret>`.

Ze logs the refusals at the limit with the code `doctor-login-limited`, at most one line a minute for each client. They have no audit entry. See [refused-login rate limiting](../authentication/index.md#refused-login-rate-limiting).
<!-- source: internal/component/gnmi/auth.go -- checkUserAuth, checkSecretAuth -->
<!-- source: internal/core/authlimit/report.go -- Limiter.LogRefusal -->

### Reload Behavior

A running gNMI server keeps its boot `auth-mode`, `secret`, and `tls cert`/`key` until `ze` restarts. A reload that attempts to change any of these on a running gNMI server is refused before applying any changes, naming the changed leaf and the restart remedy.

Adding, changing, or deleting `server` entries (including moving a listener into or out of a named `network-instance`) and toggling config-driven `environment gnmi enabled` apply live without restarting `ze`. Disabling gNMI or removing a `server` entry closes those sockets immediately while keeping the server alive so re-enabling or rolling back reopens them. Each `server` entry is opened in its declared `network-instance` (defaulting to `default`), so two instances can bind the same IP and port at once. Live user, profile, `login-service`, and `allow-from`/`deny-from` source access list edits also apply on reload without restarting gNMI.

### Source Access Lists and Session Lockout

`environment gnmi` accepts `allow-from` and `deny-from` from `policy:source-access` to gate client connections at `Accept` before HTTP/2 framing (`ze_gnmi_source_refused_total`). Source access lists never relax authentication or TLS requirements on non-loopback listeners. A `Set` commit that would remove, disable, or move the gNMI listener accepting the session (or lock out the committing client's address) is refused before applying, directing the operator to apply the change with `commit confirmed` from an SSH or web session, or to add a keeping listener first. See [Service source access lists](../source-access-lists/index.md).
<!-- source: internal/component/gnmi/yang/ze-gnmi-conf.yang -- uses policy:source-access -->
<!-- source: internal/component/gnmi/metrics.go -- initGNMIMetrics, sourceRefusedTotal -->
<!-- source: internal/component/gnmi/server.go -- checkGNMIListenAddrs, Serve, Reconfigure, ServerStatus -->
<!-- source: internal/component/gnmi/auth.go -- checkAuth, checkUserAuth, checkSecretAuth, authorizeConfigRead, streamCallerAllowed, recordAuthFailure -->
<!-- source: internal/component/gnmi/set.go -- Set authorization and real-actor audit recording -->
<!-- source: internal/component/gnmi/get.go -- Get read authorization -->
<!-- source: internal/component/gnmi/subscribe.go -- Subscribe read authorization and STREAM revocation -->
<!-- source: cmd/ze/hub/mgmt_auth_reload.go -- checkGNMIAuthReload -->
<!-- source: cmd/ze/hub/mgmt_guard.go -- filterMgmtListener -->
<!-- source: cmd/ze/hub/gnmi_infra.go -- gnmiMgmtListener -->
<!-- source: internal/component/config/cli/cmd_validate.go -- ValidateContent -->

## TLS

TLS is **required** on every non-loopback gNMI listener. Both the boot-time management-listener guard and `Server.Serve` refuse to start a non-loopback listener without both an authenticating mode (`user` or `secret`) and TLS credentials (`cert` and `key`), so credentials and configuration never cross the network in clear text. At `ze start`, gNMI is not started and the refusal is reported in the log and `ze doctor` under `doctor-service-not-started`, while the rest of Ze keeps running. `ze config validate` and offline `ze doctor` still report `config-gnmi-invalid`. Loopback listeners (`127.0.0.1` or `::1`) can run without TLS.
<!-- source: cmd/ze/hub/main.go -- runYANGConfig, gnmiAllowed -->
<!-- source: cmd/ze/hub/mgmt_guard.go -- filterMgmtListener -->
<!-- source: cmd/ze/hub/gnmi_infra.go -- gnmiMgmtListener -->
<!-- source: internal/component/config/cli/cmd_validate.go -- ValidateContent -->

To enable TLS on the gNMI gRPC transport:

    ze.gnmi.tls.cert=/path/to/cert.pem
    ze.gnmi.tls.key=/path/to/key.pem

Or in YANG config:

```ze
environment {
    gnmi {
        tls {
            cert /path/to/cert.pem;
            key /path/to/key.pem;
        }
    }
}
```

TLS certificates are loaded once at startup. Certificate rotation requires restarting the gNMI server.

Naming either file asks for TLS, and gNMI then serves TLS or nothing. It never
falls back to clear text. When only one of the two files is set, when a file
cannot be read, or when the certificate and key are not a valid pair, gNMI
does not start: nothing listens on its port, and Ze logs an error naming the
file, why, and the fix. The rest of the daemon keeps running. Restore the file
or correct `environment gnmi tls cert` / `key` (or `ze.gnmi.tls.cert` /
`ze.gnmi.tls.key`), then restart ze: `sudo systemctl restart ze` only when ze runs under ze.service, otherwise `ze signal stop`, then a start the way ze was started. A reload does not restart
gNMI.

The error carries the code `doctor-gnmi-tls-material`, and `ze doctor` reports
the same cause before the daemon starts: its `gnmi-tls-material` check loads
the pair gNMI would serve, environment overrides included, and names the file,
why, and the fix. It also reports a certificate that is expired or not yet
valid as an error, and one within 30 days of expiry as a warning. It reports nothing when gNMI does not
start or names no TLS file. `ze show diagnostic doctor-gnmi-tls-material`
explains the code.
<!-- source: internal/component/gnmi/doctor.go -- checkGNMITLSMaterial, gnmiTLSDoctorCheck -->
<!-- source: internal/component/config/loader_extract.go -- GNMIStarts, GNMITLSPaths -->

## Supported RPCs

| RPC | Description |
|-----|-------------|
| Capabilities | Returns supported YANG models, encodings (JSON and JSON_IETF), and gNMI version |
| Get | Reads config state from the running tree by path |
| Set | Applies config modifications atomically (update, replace, delete) |
| Subscribe ONCE | Snapshot of current config for requested paths |
| Subscribe STREAM | Continuous change notifications (from gNMI Set and external commits) |

### Sensitive values

A leaf the YANG model marks `ze:sensitive` (a BGP MD5 password, a TACACS+ or
RADIUS shared key, the gNMI shared secret) never reaches a client in clear. Get,
Subscribe ONCE and the STREAM notification that echoes a Set all carry it in
its reversible `$9$` form, the form `ze config fmt` and the CLI write to the
config file. A value the config file already holds in `$9$` form is answered
with that same text. The echo goes to every subscriber, so the key one client sent
is never shown to another.

A leaf marked `ze:config-template` holds the text of a configuration, which can
hold secrets. The answer keeps the `$9$` text in it and shows
`/* SECRET-DATA */` in place of a password hash or a clear secret. A Set that
sends this placeholder back is refused, with the line that holds it. No shipped
module has such a leaf yet.

Set accepts a sensitive value either in clear or in the `$9$` form a Get
returned. A `$9$` value is decoded to the key the daemon uses, and the config
keeps the `$9$` text exactly as written, so a value read with Get and sent
back with Set leaves the config file unchanged.
<!-- source: internal/component/gnmi/get.go -- Get -->
<!-- source: internal/component/gnmi/subscribe.go -- handleSubscribeOnce -->
<!-- source: internal/component/gnmi/set.go -- publishedUpdate -->
<!-- source: internal/component/cli/editor_commands.go -- decodeSecretValue, keepStoredSecret -->
<!-- source: internal/component/config/secret_text.go -- EncodeSecrets, SecretValueAtPath, DecodeSecretText -->

### When Set is refused

An update the session refuses (a path the schema does not hold, a list key
outside its type) ends the Set with status `InvalidArgument`, and nothing it
carried is applied. A refused key's message is the refusal Ze prints on every
surface, unchanged, so its last line is the fix. A session refusal that carries
no fix of its own is answered with the path, the cause, and a fix that says to
send the Set again with a path and a value the schema accepts.

A value the schema refuses (outside an enumeration, a range, a length or a
format) is refused when the Set commits: the status is `Aborted`, the message
starts `commit: config validation failed:`, and each refusal follows as its own
block, ending with the `set` command from the root that fixes it. The shape of
each block is
[Value refusals](https://github.com/ze-software/ze/blob/main/docs/architecture/config/yang-config-design.md#value-refusals).

`Set` commits its recorded delta through the shared API config session manager
rather than writing a whole candidate snapshot. If another commit lands on
disjoint paths while `Set` runs, Ze merges the delta onto the latest committed
configuration and validates (and checks for management lockout on) the merged
candidate inside commit serialization so both commits survive. If another
commit changed or removed any overlapping path while `Set` ran, Ze refuses the
commit with status `Aborted`, returns a 3-part operator error naming the
conflicting paths and directing the client to read the current configuration
with gNMI `Get` and retry `Set`, leaves the prior committed configuration
intact, and automatically discards the ephemeral session. Setting
`ze-commit-force=true` metadata applies only to non-lockout plugin `"risk"`
warnings and never bypasses stale conflicts.
<!-- source: internal/component/gnmi/set.go -- Server.Set, applyUpdate, updateRefusal, discardSession -->
<!-- source: internal/component/api/config_session.go -- ConfigSessionManager.Commit, ConfigConflictError -->
<!-- source: internal/component/cli/editor_delta.go -- StageDeltaCandidate, CommitDelta -->
<!-- source: internal/component/config/cli/cmd_validate.go -- ValidateContent -->

### When a call meets an internal defect

Every call and every Subscribe stream runs behind a panic boundary, outside the
authentication check. If a Ze defect is reached while one is served, only that call or
stream ends, with status `Internal` and a message that says so and names the
`ze show crashes` command that finds its crash record. A Set that ends this way
discards its uncommitted edits, so nothing it changed is applied. The listener
and every other call and stream keep running. The panic is logged, crash
recorded, and counted in `ze_task_panics_total{component="gnmi",task="rpc"}`
and `ze_gnmi_errors_total{code="Internal"}`
([monitoring](../monitoring/index.md)).
<!-- source: internal/component/gnmi/panic_guard.go -- containUnaryPanic, containStreamPanic, endRPCAfterPanic -->
<!-- source: internal/component/gnmi/server.go -- Serve -->
<!-- source: internal/component/gnmi/set.go -- Set -->

## CLI Status

Check gNMI server status from the SSH CLI when `ze_gnmi` is compiled in:

    show gnmi

Returns JSON with: `enabled`, `listeners` (each entry carrying `name`, `address`, `network-instance`, and `state`: `listening` or `waiting`), `auth-mode`, `secret-set`, `tls-configured`, and `subscribers`.
<!-- source: internal/component/gnmi/show.go -- handleShowGNMI -->
<!-- source: internal/component/gnmi/server.go -- ServerStatus -->
<!-- source: internal/component/plugin/all/all_ze_gnmi.go -- gated gNMI RPC import -->

## Prometheus Metrics

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `ze_gnmi_requests_total` | counter | `rpc` | Total gNMI RPC requests |
| `ze_gnmi_subscribe_active` | gauge | -- | Active Subscribe STREAM connections |
| `ze_gnmi_errors_total` | counter | `rpc`, `code` | gNMI RPC errors by gRPC status code |
| `ze_gnmi_login_refused_total` | counter | `reason` | Total gNMI login attempts refused (`credential` or `limit`) |

Login-service exclusions on gNMI are also counted centrally in `ze_aaa_login_service_refused_total{service="gnmi"}`.
<!-- source: internal/component/gnmi/metrics.go -- initGNMIMetrics -->

## Usage with gnmic

### With `auth-mode user` (default)

Get the running config over TLS with username and password:

    gnmic -a 192.0.2.1:9339 --tls-ca /path/to/ca.pem -u alice -p your-password get --path /bgp/router-id

Commit a configuration change (requires read-write authorization; audited under `alice`):

    gnmic -a 192.0.2.1:9339 --tls-ca /path/to/ca.pem -u alice -p your-password set --update-path /bgp/router-id --update-value 192.0.2.1

Subscribe to config changes:

    gnmic -a 192.0.2.1:9339 --tls-ca /path/to/ca.pem -u alice -p your-password subscribe --path / --mode stream

### With `auth-mode secret`

Get the full config tree with a shared secret:

    gnmic -a 192.0.2.1:9339 --tls-ca /path/to/ca.pem --token your-shared-secret get --path /

Subscribe to config changes:

    gnmic -a 192.0.2.1:9339 --tls-ca /path/to/ca.pem --token your-shared-secret subscribe --path / --mode stream

## Limitations

- Subscribe POLL mode is not implemented
- Telemetry SAMPLE mode (periodic counter streaming) is not supported
- gNMI path target field (multi-target) is not supported
- TLS certificates are loaded at startup only; no hot rotation
- External config commits (web/CLI) send a generic config-changed notification, not per-path diffs


## Related tasks

- [Limit login services](https://ze-software.net/release/master/guides/authentication/#login-service-authorization) — Select which services a user can access.
- [Restrict clients](https://ze-software.net/release/master/guides/source-access-lists/) — Allow or deny connections by source address.
- [Collect metrics](https://ze-software.net/release/master/guides/monitoring/#prometheus-metrics) — Configure a Prometheus scrape.


## Feature overview

- [gNMI](https://ze-software.net/release/master/features/#feature-gnmi) — Read, change and follow the router configuration with a gNMI client.


## Implementation evidence

- [gNMI](https://ze-software.net/release/master/reference/feature-status/#feature-gnmi) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
