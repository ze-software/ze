# OpenConfig gNMI Authentication and Encryption

## Meta

| Field | Value |
|-------|-------|
| Spec | gNMI Authentication and Encryption |
| Title | gNMI Authentication and Encryption |
| Author | OpenConfig (Alex Bogdanov, Josh George, Carl Lebsack, Chris Morrow, Anees Shaikh, Rob Shakir) |
| Date | July 26, 2019 |
| Version | 0.1.1 |
| Status | Industry specification (OpenConfig reference, `rpc/gnmi/gnmi-authentication.md`) |
| Authoritative URL | https://github.com/openconfig/reference/blob/master/rpc/gnmi/gnmi-authentication.md |
| Source revision | Version 0.1.1, July 26, 2019 |
| Licence | Apache-2.0 (`standards/rfc/full/openconfig-reference.LICENSE`) |
| Relation | Companion of the gNMI specification (`rpc/gnmi/gnmi-specification.md`); not an IETF document |
| Enrolment | enrolled |
| Enrolment reason | The authentication and encryption contract a gNMI target obeys, and Ze's gNMI server (internal/component/gnmi) is a gNMI target. The text has no numbered sections and states its obligations in lowercase prose and imperative requirement bullets, so every row anchors to `x` and the sign-off is a prose walk. Every MUST-level row is classified. Server TLS material (OPENCONFIG-GNMI-AUTHENTICATION-x-2), the single gNMI service (x-6), gRPC authentication (x-8), TLS 1.2 on the channel (x-9, x-10), no clear-text fallback (x-12), stream-level rather than per-message authentication (x-21) and telemetry on an authenticated channel (x-22) are met on the default configuration with tagged tests in `internal/component/gnmi/openconfig_gnmi_authentication_transport_test.go`. The username and password and AAA rows (x-4, x-5, x-17, x-18, x-19, x-20, x-23) are implemented in default `auth-mode user` with tagged tests in `internal/component/gnmi/openconfig_gnmi_authentication_auth_test.go`; the mutual TLS client certificate and bundle rows (the client certificate half of x-3, and x-13, x-14, x-15, x-16) remain gaps owned by plan/post-release/features/spec-mgmt-mtls-client-certificate.md. |
| Implementation | ze |
| Implementation reason | Ze's own Go implements the target: internal/component/gnmi/server.go Serve builds the gRPC server, its interceptors and its transport credentials, internal/component/gnmi/auth.go implements username/password AAA login and read authorization, internal/component/gnmi/set.go enforces write authorization and real-actor commit auditing, and internal/component/gnmi/tls.go loadTLSCredentials loads the certificate and key; each row names its producer. |
| Support | management |
| Support area | gNMI target authentication and transport encryption |
| Use cases | - |
| Optional use cases | - |

**Purpose:** States what a gNMI target owes its clients for security: a TLS
channel that never falls back to clear text, certificate validation on both
sides against an operator-installed bundle, username and password credentials
carried in gRPC metadata and checked through the device's AAA, and
read-only versus read-write authorization of Get, Subscribe and Set.

**Scope:** The target (network device) side only. The document defines no
wire format of its own: it relies on gRPC, TLS 1.2 and gRPC metadata. It has
no numbered sections, so its headings are named below and every requirement
id carries the `x` anchor.

## Who implements it

| Role | Ze code | Mechanism |
|------|---------|-----------|
| gNMI target | `internal/component/gnmi/server.go` `Serve` | One `grpc.Server` with the gNMI service registered; `grpc.Creds` from `loadTLSCredentials` when the config names TLS material; `authUnaryInterceptor` and `authStreamInterceptor` always installed inside the panic boundary |
| TLS material | `internal/component/gnmi/tls.go` `loadTLSCredentials` | Reads the PEM certificate and key named by `environment gnmi tls cert` and `key` once at start; `tls.Config{Certificates, MinVersion: tls.VersionTLS12}`, no `ClientAuth`, no `ClientCAs` |
| Credential check | `internal/component/gnmi/auth.go` `checkAuth`, `checkUserAuth`, `checkSecretAuth`, `extractUserMetadata` | In default `auth-mode user`, reads single non-empty lowercase `username` and `password` gRPC metadata and authenticates through the live AAA chain (`Service: "gnmi"`), enforcing `login-service` sets, per-IP refused-login rate limiting (`ResourceExhausted`), and `auth-fail` audit logging without password bytes. In `auth-mode secret`, compares `authorization: Bearer <secret>` in constant time (SHA-256). In `auth-mode none` (loopback only), attaches read-only `ReservedSharedAPIUsername` |
| Exposure guard | `internal/component/gnmi/server.go` `checkGNMIListenAddr`, `internal/component/config/loader_extract.go` `GNMIExposure` | Every non-loopback listener requires an authenticating mode (`user` or `secret` with non-empty `secret`) and both TLS files, or it does not start |
| Read guard | `internal/component/gnmi/auth.go` `authorizeConfigRead`, `internal/component/gnmi/get.go` `Get`, `internal/component/gnmi/subscribe.go` `Subscribe` | Authorizes `show config running` (`isReadOnly: true`) through the caller's AAA `Authorizer` before reading the config tree; `handleSubscribeStream` re-checks local user existence/`UserGeneration` and `login-service` sets and closes revoked STREAM subscriptions with `Unauthenticated` |
| Write guard | `internal/component/gnmi/set.go` `Set`, `internal/component/api/config_auth.go` `AuthorizeConfigWrite` | Authorizes every required `plugin.ConfigAuth*` operation (`config edit`, `config set`, `config delete`, `config commit`) through the caller's `Authorizer` before opening a config session, refuses read-only callers (`auth-mode none` or denied profiles) with `PermissionDenied`, and audits committed sets under `caller.Username` |

## Configuration assessed

| Setting | Default | Effect |
|---------|---------|--------|
| `environment gnmi server <name> ip` | `0.0.0.0` | Non-loopback, so the default listener requires an authenticating mode (`user` default or `secret`) and TLS |
| `environment gnmi server <name> port` | `9339` | |
| `environment gnmi auth-mode` | `user` | Authenticates every RPC with `username`/`password` gRPC metadata through the live AAA chain (`Service: "gnmi"`). `secret` uses `authorization: Bearer <secret>`; `none` is loopback-only read-only |
| `environment gnmi tls cert`, `key` | unset | Unset on a non-loopback listener refuses the listener; named, the listener serves TLS 1.2 or later, or nothing |
| `environment gnmi secret` | unset | Shared secret used only when `auth-mode` is `secret`; forbidden when `auth-mode` is `user` or `none` |

The default configuration (a `0.0.0.0` listener with default `auth-mode user`)
therefore requires TLS and AAA username/password authentication, or does not
start. A listener the operator binds to loopback (`127.0.0.0/8`, `::1`) may
omit TLS and may select `auth-mode none` (read-only): that is Thomas's decision
D-5 in `docs/architecture/api/architecture.md` (`## Design decisions`, 2026-11-24,
commit `0969ff2894`), a deliberate divergence from the Encryption section that
an operator selects by binding loopback, and it stays available. The rows below
are assessed on the default configuration (`auth-mode user` with TLS).

## Requirements by heading

| Heading | What it asks of the target | Ze today |
|---------|----------------------------|----------|
| Background | Secure bidirectional gRPC, with authorization and accounting of every management operation | TLS 1.2+ on the default listener; AAA username/password login (`auth-mode user`); per-RPC read/write authorization; `auth-fail` and real-actor `config-commit` audit entries under `audit.GNMI` |
| Requirements on the network device | Install a PEM certificate and key; validate certificates on both sides; accept username and password; authorize through AAA; one gRPC service; use gRPC authentication | Server PEM certificate and key yes; no client certificate validation (mTLS gap); username/password metadata accepted in default `auth-mode user`; per-RPC authorization via live AAA chain; one gRPC service; gRPC credentials and unary/stream interceptors |
| Encryption | TLS 1.2, encrypted before use, fail rather than fall back, validate the client against an installed bundle, rotate the key and bundle | TLS 1.2 minimum, no fallback; no client validation and no bundle; key and certificate read once, so rotation takes a restart |
| Credentials and Authentication | Username and password in the metadata of each RPC; Read-Write permission for configuration changes; AAA decides | `username` and `password` metadata checked on every unary RPC and stream open via the live AAA chain (`Service: "gnmi"`); `Set` authorizes `config edit`/`set`/`delete`/`commit` through `api.AuthorizeConfigWrite` before opening a session |
| Telemetry Authentication | No per-message authentication; telemetry only on the authenticated encrypted stream; `Subscribe` carries username and password; Get and Subscribe allowed for Read-Only users | `authStreamInterceptor` authenticates `Subscribe` once at stream open from `username`/`password` metadata (no per-message re-auth); `Get` and `Subscribe` authorize `show config running` (`isReadOnly: true`) so both Read-Only and Read-Write users succeed; open local STREAM subscriptions terminate promptly on user removal or `login-service` exclusion |

## Pitfalls

- **Interop**: this document names no metadata key: it says only that the
  credentials (username/password) travel in the metadata. Ze reads lowercase
  `username` and `password` metadata keys in default `auth-mode user`, matching
  what gnmic 0.49.1 sends for `--username` and `--password` when no
  `auth-scheme` is set (`TestGnmicInterop`). Clients configured for
  `auth-mode secret` send `authorization: Bearer <secret>` (`gnmic --token`).
- **Security**: without client certificate validation, transport authentication
  is server-only TLS plus per-RPC credentials; the document expects the client
  to be validated against an installed bundle (x-3 client half, x-13 to x-15).
- **Operations**: the certificate and key are read when gNMI starts, so a
  rotated file takes effect only after a restart of ze (x-16).

## Compliance Checklist

- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-1] [MUST] Network devices managed by the gRPC Network Management Interface ([gNMI](https://github.com/openconfig/reference/blob/master/rpc/gnmi/gnmi-specification.md)) must support secure bidirectional communication over a [gRPC](http://www.grpc.io/) channel, along with standard authorization and accounting of all management operations. {rollup: OPENCONFIG-GNMI-AUTHENTICATION-x-9, OPENCONFIG-GNMI-AUTHENTICATION-x-10, OPENCONFIG-GNMI-AUTHENTICATION-x-12, OPENCONFIG-GNMI-AUTHENTICATION-x-18, OPENCONFIG-GNMI-AUTHENTICATION-x-19; the Background sentence states the aim the Encryption and Credentials rows make concrete, so it asserts nothing of its own}
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-2] [MUST] Allow installation of an X.509 PEM certificate and private key to enable server authentication for the TLS connection.
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-3] [MUST] Verify that certificates are valid on both sides and authenticate either with the gRPC-contained user and password, or the CN in the client certificate. {gap: internal/component/gnmi/auth.go checkUserAuth authenticates with gRPC metadata username and password, but internal/component/gnmi/tls.go loadTLSCredentials builds a server-only tls.Config with no ClientAuth and no ClientCAs so Ze does not verify client certificates or authenticate by client certificate CN; plan/post-release/features/spec-mgmt-mtls-client-certificate.md}
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-4] [MUST] Accept username / password credentials for authentication operations.
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-5] [MUST] Accept username to authorize operations against the device's standard AAA (generally, TACACS) mechanisms.
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-6] [MUST] Use a single gRPC endpoint service for all operations (with separate RPCs supporting configuration and telemetry operations). {single-polarity: positive; internal/component/gnmi/server.go::Server.Serve registers exactly one gRPC service (gnmi.gNMI) via gpb.RegisterGNMIServer exposing Capabilities, Get, Set, and Subscribe on one endpoint, and no client input can select a second gRPC service to test negatively}
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-8] [MUST] Leverage [gRPC authentication](http://www.grpc.io/docs/guides/auth.html) support.
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-9] [MUST] All communication between gRPC client and server must be encrypted by TLS (TLS 1.2).
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-10] [MUST] The gRPC channel must be in an encrypted state before it is considered usable.
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-12] [MUST NOT] Fallback to unencrypted communication is prohibited.
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-13] [MUST] The network element will perform certificate based validation of the connecting network management system to ensure the endpoint is an authorized entity. {gap: internal/component/gnmi/tls.go loadTLSCredentials sets no ClientAuth, so the handshake never asks for a client certificate; plan/post-release/features/spec-mgmt-mtls-client-certificate.md}
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-14] [MUST] The target must provide a means for the operator to install a certificate bundle on the network element {gap: internal/component/gnmi/yang/ze-gnmi-conf.yang holds a server certificate and key and no CA bundle leaf; plan/post-release/features/spec-mgmt-mtls-client-certificate.md}
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-15] [MUST] the target must use the supplied bundle to validate incoming connections to the network element. {gap: no bundle exists, and internal/component/gnmi/tls.go loadTLSCredentials sets no ClientCAs to validate an incoming connection against; plan/post-release/features/spec-mgmt-mtls-client-certificate.md}
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-16] [MUST] The target must support a process to periodically rotate the keyfile/certificate bundle. {gap: internal/component/gnmi/server.go Serve reads the certificate and key once through loadTLSCredentials, so a rotated file takes effect only after a restart of ze, and there is no client bundle to rotate; plan/post-release/features/spec-mgmt-mtls-client-certificate.md, which rotates the listener TLS material the way docs/architecture/pki/tls-listeners.md describes}
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-17] [MUST] Configuration operations carried over the encrypted connection will carry credentials (username/password) in the metadata of each gRPC message.
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-18] [MUST] Configuration changes require a user with Read-Write permission.
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-19] [MUST] The target will use these credentials to authorize the configuration operation using currently available AAA methods on the network element.
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-20] [MUST] The network element uses the local AAA configuration to determine where and what type of AAA request to issue.
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-21] [MUST NOT] Each telemetry message will not be authenticated with a username/password, as this is redundant and will not be a performant solution. {single-polarity: positive; internal/component/gnmi/auth.go::Server.authStreamInterceptor authenticates a Subscribe stream once at stream open and internal/component/gnmi/subscribe.go::Server.handleSubscribeStream delivers every telemetry Notification without calling Authenticator.Authenticate per message, so no client input triggers per-message username/password authentication to test negatively}
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-22] [MUST] Each telemetry message will only be carried over the encrypted gRPC streaming channel which was previously authenticated.
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-23] [MUST] Telemetry <code><em>Subscribe()</em></code> RPCs require a username/password credential inside the metadata.
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-11] [SHOULD] If the client and server are unable to negotiate an encrypted channel, the channel establishment should fail with an error.
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-24] [SHOULD] The Subscribe and Get RPCs do not make configuration changes to a device and thus should be allowed for users with Read-Only or Read-Write permissions.
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-7] [MAY] Each client (e.g., telemetry collector or configuration system) may open a separate channel with its own authentication credentials.
