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
| Enrolment reason | The authentication and encryption contract a gNMI target obeys, and Ze's gNMI server (internal/component/gnmi) is a gNMI target. The text has no numbered sections and states its obligations in lowercase prose and imperative requirement bullets, so every row anchors to `x` and the sign-off is a prose walk. Every MUST-level row is classified. Server TLS material (OPENCONFIG-GNMI-AUTHENTICATION-x-2), the single gNMI service (x-6), gRPC authentication (x-8), TLS 1.2 on the channel (x-9, x-10), no clear-text fallback (x-12), stream-level rather than per-message authentication (x-21) and telemetry on an authenticated channel (x-22) are met on the default configuration and carry no tagged test yet. The username and password and AAA rows (x-3, x-4, x-5, x-17, x-18, x-19, x-20, x-23) are gaps owned by plan/release/fixes/spec-login-identity-for-looking-glass-and-gnmi.md; the client certificate and bundle rows (x-13, x-14, x-15, x-16) are gaps owned by plan/post-release/features/spec-mgmt-mtls-client-certificate.md. |
| Implementation | ze |
| Implementation reason | Ze's own Go implements the target: internal/component/gnmi/server.go Serve builds the gRPC server, its interceptors and its transport credentials, and internal/component/gnmi/tls.go loadTLSCredentials loads the certificate and key; each row names its producer. |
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
| gNMI target | `internal/component/gnmi/server.go` `Serve` | One `grpc.Server` with the gNMI service registered; `grpc.Creds` from `loadTLSCredentials` when the config names TLS material; `authUnaryInterceptor` and `authStreamInterceptor` when a token is set |
| TLS material | `internal/component/gnmi/tls.go` `loadTLSCredentials` | Reads the PEM certificate and key named by `environment gnmi tls cert` and `key` once at start; `tls.Config{Certificates, MinVersion: tls.VersionTLS12}`, no `ClientAuth`, no `ClientCAs` |
| Credential check | `internal/component/gnmi/server.go` `checkAuth` | Reads the `authorization` metadata and compares `Bearer <token>` with the one configured token (sha256, constant time). No username, no password, no AAA call |
| Exposure guard | `internal/component/gnmi/server.go` `checkGNMIListenAddr`, `internal/component/config/loader_extract.go` `GNMIExposure` | A non-loopback listener needs a token and both TLS files, or it does not start |
| Write guard | `internal/component/gnmi/set.go` `Set` | A server with no token refuses `Set` with `PermissionDenied` |

## Configuration assessed

| Setting | Default | Effect |
|---------|---------|--------|
| `environment gnmi server <name> ip` | `0.0.0.0` | Non-loopback, so the default listener owes a token and TLS |
| `environment gnmi server <name> port` | `9339` | |
| `environment gnmi tls cert`, `key` | unset | Unset on a non-loopback listener refuses the listener; named, the listener serves TLS 1.2 or later, or nothing |
| `environment gnmi token` | unset | Unset on a non-loopback listener refuses the listener; unset on loopback leaves the server read-only |

The default configuration (a `0.0.0.0` listener) therefore serves TLS or does
not start. A listener the operator binds to loopback (`127.0.0.0/8`, `::1`)
may omit TLS and the token: that is Thomas's decision D-5 in
`plan/release/fixes/spec-login-identity-for-looking-glass-and-gnmi.md`
(commit `0969ff2894`), a deliberate divergence from the Encryption section that
an operator selects by binding loopback, and it stays available. The rows
below are assessed on the default configuration.

## Requirements by heading

| Heading | What it asks of the target | Ze today |
|---------|----------------------------|----------|
| Background | Secure bidirectional gRPC, with authorization and accounting of every management operation | TLS on the default listener; one shared token; commits audited under the constant user `gnmi` |
| Requirements on the network device | Install a PEM certificate and key; validate certificates on both sides; accept username and password; authorize through AAA; one gRPC service; use gRPC authentication | Certificate and key yes; no client certificate; token only; no AAA; one service; gRPC credentials and interceptors |
| Encryption | TLS 1.2, encrypted before use, fail rather than fall back, validate the client against an installed bundle, rotate the key and bundle | TLS 1.2 minimum, no fallback; no client validation and no bundle; key and certificate read once, so rotation takes a restart |
| Credentials and Authentication | Username and password in the metadata of each RPC; Read-Write permission for configuration changes; AAA decides | Bearer token only; any token holder may `Set` |
| Telemetry Authentication | No per-message authentication; telemetry only on the authenticated encrypted stream; `Subscribe` carries username and password; Get and Subscribe allowed for Read-Only users | The stream is checked once by `authStreamInterceptor`; token, not username and password |

## Pitfalls

- **Interop**: this document names no metadata key: it says only that the
  credentials (username/password) travel in the metadata. The keys `username`
  and `password` are what gnmic 0.49.1 sends for `--username` and `--password`
  when no `auth-scheme` is set (`docs/architecture/api/architecture.md`,
  "Facts", which records the source read and that the wire is not yet
  observed). Ze reads only `authorization: Bearer <token>`, so a client that
  follows this document cannot log in today (x-4, x-17, x-23).
- **Security**: without client certificate validation, any holder of the
  shared token reaches the target over TLS; the document expects the client
  to be validated against an installed bundle (x-13 to x-15).
- **Operations**: the certificate and key are read when gNMI starts, so a
  rotated file takes effect only after a restart of ze (x-16).

## Compliance Checklist

- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-1] [MUST] Network devices managed by the gRPC Network Management Interface ([gNMI](https://github.com/openconfig/reference/blob/master/rpc/gnmi/gnmi-specification.md)) must support secure bidirectional communication over a [gRPC](http://www.grpc.io/) channel, along with standard authorization and accounting of all management operations. {rollup: OPENCONFIG-GNMI-AUTHENTICATION-x-9, OPENCONFIG-GNMI-AUTHENTICATION-x-10, OPENCONFIG-GNMI-AUTHENTICATION-x-12, OPENCONFIG-GNMI-AUTHENTICATION-x-18, OPENCONFIG-GNMI-AUTHENTICATION-x-19; the Background sentence states the aim the Encryption and Credentials rows make concrete, so it asserts nothing of its own}
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-2] [MUST] Allow installation of an X.509 PEM certificate and private key to enable server authentication for the TLS connection.
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-3] [MUST] Verify that certificates are valid on both sides and authenticate either with the gRPC-contained user and password, or the CN in the client certificate. {gap: internal/component/gnmi/tls.go loadTLSCredentials builds a server-only tls.Config with no ClientAuth and no ClientCAs, and internal/component/gnmi/server.go checkAuth accepts only a shared bearer token, so neither a user and password nor a client certificate CN authenticates; plan/release/fixes/spec-login-identity-for-looking-glass-and-gnmi.md owns user and password, plan/post-release/features/spec-mgmt-mtls-client-certificate.md owns the client certificate}
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-4] [MUST] Accept username / password credentials for authentication operations. {gap: internal/component/gnmi/server.go checkAuth reads only the authorization metadata as Bearer token and never reads username or password; plan/release/fixes/spec-login-identity-for-looking-glass-and-gnmi.md}
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-5] [MUST] Accept username to authorize operations against the device's standard AAA (generally, TACACS) mechanisms. {gap: no gNMI request reaches the AAA chain: checkAuth in internal/component/gnmi/server.go compares one token and the caller carries no username; plan/release/fixes/spec-login-identity-for-looking-glass-and-gnmi.md}
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-6] [MUST] Use a single gRPC endpoint service for all operations (with separate RPCs supporting configuration and telemetry operations).
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-8] [MUST] Leverage [gRPC authentication](http://www.grpc.io/docs/guides/auth.html) support.
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-9] [MUST] All communication between gRPC client and server must be encrypted by TLS (TLS 1.2).
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-10] [MUST] The gRPC channel must be in an encrypted state before it is considered usable.
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-12] [MUST NOT] Fallback to unencrypted communication is prohibited.
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-13] [MUST] The network element will perform certificate based validation of the connecting network management system to ensure the endpoint is an authorized entity. {gap: internal/component/gnmi/tls.go loadTLSCredentials sets no ClientAuth, so the handshake never asks for a client certificate; plan/post-release/features/spec-mgmt-mtls-client-certificate.md}
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-14] [MUST] The target must provide a means for the operator to install a certificate bundle on the network element {gap: internal/component/gnmi/yang/ze-gnmi-conf.yang holds a server certificate and key and no CA bundle leaf; plan/post-release/features/spec-mgmt-mtls-client-certificate.md}
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-15] [MUST] the target must use the supplied bundle to validate incoming connections to the network element. {gap: no bundle exists, and internal/component/gnmi/tls.go loadTLSCredentials sets no ClientCAs to validate an incoming connection against; plan/post-release/features/spec-mgmt-mtls-client-certificate.md}
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-16] [MUST] The target must support a process to periodically rotate the keyfile/certificate bundle. {gap: internal/component/gnmi/server.go Serve reads the certificate and key once through loadTLSCredentials, so a rotated file takes effect only after a restart of ze, and there is no client bundle to rotate; plan/post-release/features/spec-mgmt-mtls-client-certificate.md, which rotates the listener TLS material the way docs/architecture/pki/tls-listeners.md describes}
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-17] [MUST] Configuration operations carried over the encrypted connection will carry credentials (username/password) in the metadata of each gRPC message. {gap: internal/component/gnmi/server.go checkAuth reads no username or password metadata, only authorization as Bearer token; plan/release/fixes/spec-login-identity-for-looking-glass-and-gnmi.md}
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-18] [MUST] Configuration changes require a user with Read-Write permission. {gap: internal/component/gnmi/set.go Set admits any holder of the shared token and refuses only a tokenless server, with no per-user write permission; plan/release/fixes/spec-login-identity-for-looking-glass-and-gnmi.md adds api.AuthorizeConfigWrite}
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-19] [MUST] The target will use these credentials to authorize the configuration operation using currently available AAA methods on the network element. {gap: no gNMI operation is authorized through AAA: the caller carries no credentials beyond the shared token; plan/release/fixes/spec-login-identity-for-looking-glass-and-gnmi.md}
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-20] [MUST] The network element uses the local AAA configuration to determine where and what type of AAA request to issue. {gap: gNMI issues no AAA request, so the AAA configuration decides nothing for it; plan/release/fixes/spec-login-identity-for-looking-glass-and-gnmi.md routes gNMI logins through the live AAA chain with Service gnmi}
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-21] [MUST NOT] Each telemetry message will not be authenticated with a username/password, as this is redundant and will not be a performant solution.
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-22] [MUST] Each telemetry message will only be carried over the encrypted gRPC streaming channel which was previously authenticated.
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-23] [MUST] Telemetry <code><em>Subscribe()</em></code> RPCs require a username/password credential inside the metadata. {gap: internal/component/gnmi/server.go authStreamInterceptor checks the shared bearer token, never a username and password; plan/release/fixes/spec-login-identity-for-looking-glass-and-gnmi.md}
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-11] [SHOULD] If the client and server are unable to negotiate an encrypted channel, the channel establishment should fail with an error.
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-24] [SHOULD] The Subscribe and Get RPCs do not make configuration changes to a device and thus should be allowed for users with Read-Only or Read-Write permissions.
- [ ] [OPENCONFIG-GNMI-AUTHENTICATION-x-7] [MAY] Each client (e.g., telemetry collector or configuration system) may open a separate channel with its own authentication credentials.
