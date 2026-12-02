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

Environment variables:

    ze.gnmi.enabled=true
    ze.gnmi.listen=0.0.0.0:9339
    ze.gnmi.token=your-secret-token
    ze.gnmi.tls.cert=/path/to/cert.pem
    ze.gnmi.tls.key=/path/to/key.pem

YANG config (in ze.conf):

    environment {
        gnmi {
            enabled true;
            token your-secret-token;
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

## Authentication

When `ze.gnmi.token` is set, every gNMI request must include a `Bearer` token in the `authorization` gRPC metadata header. The token is compared using constant-time comparison (SHA-256 hash with `subtle.ConstantTimeCompare`) to prevent timing attacks.

When no token is configured, gNMI can bind only to a literal loopback address (`127.0.0.1` or `::1`) and runs in read-only mode. `Capabilities`, `Get`, and `Subscribe` succeed, while `Set` is refused with `PermissionDenied` (matching REST and gRPC read-only loopback enforcement). At `ze start`, a non-loopback listener without a token leaves gNMI unstarted and reported in the log and `ze doctor` under `doctor-service-not-started`, while the rest of Ze keeps running. `ze config validate` and offline `ze doctor` still report `config-gnmi-invalid`.

Failed bearer token checks record `auth-fail` audit entries (without logging any rejected token bytes) and committed `Set` operations record `config-commit` audit entries under the `gnmi` audit surface.
<!-- source: internal/component/gnmi/server.go -- checkGNMIListenAddr, checkAuth, recordAuthFailure -->
<!-- source: internal/component/gnmi/set.go -- Set read-only refusal and audit recording -->
<!-- source: cmd/ze/hub/mgmt_guard.go -- filterMgmtListener -->
<!-- source: cmd/ze/hub/gnmi_infra.go -- gnmiMgmtListener -->
<!-- source: internal/component/config/cli/cmd_validate.go -- ValidateContent -->

## TLS

TLS is **required** on every non-loopback gNMI listener. Both the boot-time management-listener guard and `Server.Serve` refuse to start a non-loopback listener without both a token and TLS credentials, so credentials and configuration never cross the network in clear text. At `ze start`, gNMI is not started and the refusal is reported in the log and `ze doctor` under `doctor-service-not-started`, while the rest of Ze keeps running. `ze config validate` and offline `ze doctor` still report `config-gnmi-invalid`. Loopback listeners (`127.0.0.1` or `::1`) can run without TLS.
<!-- source: cmd/ze/hub/main.go -- runYANGConfig, gnmiAllowed -->
<!-- source: cmd/ze/hub/mgmt_guard.go -- filterMgmtListener -->
<!-- source: cmd/ze/hub/gnmi_infra.go -- gnmiMgmtListener -->
<!-- source: internal/component/config/cli/cmd_validate.go -- ValidateContent -->

To enable TLS on the gNMI gRPC transport:

    ze.gnmi.tls.cert=/path/to/cert.pem
    ze.gnmi.tls.key=/path/to/key.pem

Or in YANG config:

    environment {
        gnmi {
            tls {
                cert /path/to/cert.pem;
                key /path/to/key.pem;
            }
        }
    }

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
RADIUS shared key, the gNMI token) never reaches a client in clear. Get,
Subscribe ONCE and the STREAM notification that echoes a Set all carry it in
its reversible `$9$` form, the form `ze config fmt` and the CLI write to the
config file. A value the config file already holds in `$9$` form is answered
with that same text. The echo goes to every subscriber, so the key one client sent
is never shown to another.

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
<!-- source: internal/component/gnmi/set.go -- Set, applyUpdate, updateRefusal -->
<!-- source: internal/component/config/cli/cmd_validate.go -- ValidateContent -->

### When a call meets an internal defect

Every call and every Subscribe stream runs behind a panic boundary, outside the
token check. If a Ze defect is reached while one is served, only that call or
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

Returns JSON with: enabled, listen address, token configured, TLS configured, and active subscriber count.
<!-- source: internal/component/gnmi/show.go -- handleShowGNMI -->
<!-- source: internal/component/plugin/all/all_ze_gnmi.go -- gated gNMI RPC import -->

## Prometheus Metrics

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `ze_gnmi_requests_total` | counter | rpc | Total gNMI RPC requests |
| `ze_gnmi_subscribe_active` | gauge | -- | Active Subscribe STREAM connections |
| `ze_gnmi_errors_total` | counter | rpc, code | gNMI RPC errors by gRPC status code |

## Usage with gnmic

Example using gnmic to get the full config tree:

    gnmic -a 192.0.2.1:9339 --token your-secret-token get --path /

Example to subscribe to config changes:

    gnmic -a 192.0.2.1:9339 --token your-secret-token subscribe --path / --mode stream

## Limitations

- Subscribe POLL mode is not implemented
- Telemetry SAMPLE mode (periodic counter streaming) is not supported
- gNMI path target field (multi-target) is not supported
- TLS certificates are loaded at startup only; no hot rotation
- External config commits (web/CLI) send a generic config-changed notification, not per-path diffs
