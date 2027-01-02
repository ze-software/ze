# Feature status

149 declared features across 19 subsystems.

## Status terminology

- **Complete**: full declared scope is implemented.
- **Partial**: implemented and usable today, with named scope gaps.
- **Future**: planned, not shipped yet.
- **Rejected**: unsupported by design.
- **Supported**: every completion criterion holds (recorded green real-path tests, recorded third-party interop for protocols, 100% attainable mandatory RFC proof, reviewed docs, zero open release fix specs, and extra criteria).
- **Experimental**: implemented and reachable through its real entry point, without all Supported certification criteria met yet.
- **Stub-backed**: implemented, with external-dependency evidence coming only from a stub harness.

## IPsec and IKE

### IKEv2 Cryptographic Primitives

*Complete · Experimental · library · 1 tests · 2 interop*

DH groups 14 (MODP 2048), 19 (ECP 256) and 20 (ECP 384), PRF (SHA-256/384/512), integrity (HMAC-SHA-256/384/512), encryption (AES-CBC, AES-GCM-16 128/256, and AES-CCM 8/12/16 for the IKE SA only; for ESP only, NULL encryption with an integrity algorithm, `chacha20poly1305`, and legacy `3des` with `sha1`, none of which the IKE SA accepts), SKEYSEED derivation, key expansion (RFC 7296 Section 2.14).

### IKEv2 Engine

*Partial · Experimental · protocol · 16 tests · 20 interop*

Full IKE FSM for both **initiator and responder** roles (`connection-type initiate`/`respond`): IKE_SA_INIT, IKE_AUTH, CREATE_CHILD_SA, INFORMATIONAL exchanges. PSK and X.509 certificate authentication; as responder Ze also acts as the EAP authenticator (EAP-MSCHAPv2, EAP-TLS and MD5-Challenge server).

Child SA creation with traffic selectors and ESP proposals. Extended Sequence Numbers (ESN, RFC 7296 Transform Type 5 and RFC 4303 Section 3.3.3) negotiate per ESP proposal across `disabled`, `optional`, and `required` modes. Negotiation covers initial IKE_AUTH, EAP, new Child SA, and Child SA rekey exchanges.

Initiator SAr2 verification fails closed before Child SA installation. Both Linux XFRM (with `netlink-xfrm-11` for outbound zero-window ESN) and VPP (`IPSEC_API_SAD_FLAG_USE_ESN`) program and read back the negotiated ESN state. A `respond` peer bound to a `remote-access pool` is leased a virtual IP through the Configuration Payload in IKE_AUTH (RFC 7296 Section 2.19), and every Child SA of that IKE SA, a rekey included, names only that address for the peer's side.

IKE SA and Child SA rekeying (initiate and respond) with collision handling. DPD (Dead Peer Detection) via INFORMATIONAL exchange with configurable interval and timeout. `vpn ipsec backend` selects the dataplane backend. The default `kernel` programs Linux XFRM via netlink.

The `vpp` backend (under `ze_vpp`) programs VPP's IPsec SPD and SAD through the GoVPP binary API, binding its single SPD to `vpn ipsec interface`, declaring `CatchAllUnavailable: false`, and installing `PolicyRoleCatchAll` `IN`/`OUT` `DISCARD` or `BYPASS` final entries at `PriorityUnmatched` (`math.MinInt32`). The `ike` plugin declares `DataPlaneSelector` (`/vpn/ipsec/backend`, `Roots: ["vpn"]`) and `ConfigNeeds` (`vpn ipsec backend vpp` requiring `vpp`).

It enforces cross-plane consistency with `interface backend` and reconciles live, including backend switches, on config reload. An IKE SA whose first Child SA the peer refuses stays up with no Child SA (RFC 7296 Section 2.21.2), in both roles; the IKE SA initiator then asks for the Child SA through CREATE_CHILD_SA on a retry schedule, and either role creates one when the peer asks.

A site-to-site peer can add one RFC 4739 authentication round in each direction (`authentication second-round`), by pre-shared secret or X.509, in both roles; an unconfigured, missing or third round is refused with AUTHENTICATION_FAILED. An `initiate` peer accepts a reauthentication its gateway starts with a fresh IKE_SA_INIT from the established SA's address (RFC 7296 Section 2.8.3), unless it authenticates with EAP; on either connection type a re-initiated IKE SA replaces the old one only once its Child SA is installed, and one held without a Child SA answers the peer's CREATE_CHILD_SA, liveness probe and Delete.

When that reauthentication crosses Ze's own IKE SA rekey or reconnect, the successor the peer started wins in either completion order and Ze deletes its own replacement. A peer whose local address comes from an interface follows that interface's address: when it changes, as a PPPoE redial changes `ppp0`'s, the peers it served stop and the peers the new address serves start, and an interface that is deleted holds no address, so its peers wait for it to return.

The `mgmt-tunnel` and `mgmt-tunnel-ed25519` topology scenarios run Ze as initiator from a CPE behind PPPoE against strongSwan, authenticating with a P-256 and an Ed25519 certificate: the IKE SA comes up only once DNS answers, the Child SA is narrowed to `::/0` on both sides, and an IPv6 ping crosses vti0 with each direction's ESP byte counters advancing. On the Linux kernel each policy-based tunnel that names its networks has an entry that drops its traffic while the tunnel is down.

At `ze request restart` and `ze request plugin restart ike` the IPsec rules stay in the Linux kernel, without keys, or in a VPP that runs on. So the traffic of such a tunnel is dropped, or on VPP carried on, and does not leave in the clear. The next engine takes the rules over and removes what its configuration does not have before it starts a peer.

An announced stop on Linux, which `systemctl restart ze` and the upgrade of a package also are, takes every rule out. A second Ze in the same network namespace starts no tunnel while the first one uses the rules. SK crypto, key derivation, AUTH octets, and ESP key roles are parameterized by SA role.

Compile-out-able with the `ze_ike` build tag (default-on in `ZE_FEATURES`): a stripped build drops the engine, IPsec config plumbing, EAP, wire codec, and command surface and rejects a `vpn { ipsec {} }` block. Two packages stay always-on: `ike/dataplane` (the IPsec dataplane seam whose Linux kernel XFRM backend OSPF's RFC 4552 authentication also uses) and `ike/crypto` (the IKEv2 transform registry `show mtu` reads to size the IPsec tunnels the kernel holds).

**Scope gaps:**

- RFC 4301 SPD/SAD gaps and partial rows
- RFC 4303 ESP gaps
- RFC 7296 remaining gaps (2 rows in standards/rfc/short/rfc7296.md)

### IKEv2 Wire Format

*Complete · Experimental · library · 2 tests · 3 interop*

RFC 7296 wire codec for the base exchange payloads (SA, KE, Nonce, ID, AUTH, CERT, CERTREQ, Notify, Delete, Vendor, TSi/TSr, EAP, Configuration). Header encode/decode, payload chaining, encryption envelope.

### IPsec CLI and Diagnostics

*Partial · Experimental · daemon · 9 tests*

`show vpn ipsec` (with `| status`, `| summary` and `| limit peer <name>`), `clear vpn ipsec sa all`, `clear vpn ipsec sa peer <name>` (the bare form is refused), `monitor vpn ipsec` (live SA event stream). When no IKEv2 engine runs, `show vpn ipsec` and `clear vpn ipsec sa` refuse with `ipsec engine not running` and `fix: show vpn ipsec | status`. That refusal registers via `command.RegisterFailures`. `show vpn ipsec | status` and `show vpn ipsec | summary` report `engine-running: false` with zero counts. 

`show vpn ipsec dataplane sa/policy/drift` reads the state that the Linux kernel or VPP holds and compares expected Child SAs with the SAD. The noop backend reports unsupported enumeration. SA displays carry kernel byte and packet counters, with null for unavailable measurements, and `show vpn ipsec` lists a peer's leased inner address under `virtual-ip`. `show vpn ipsec` reports negotiated ESN under `child-sa.esn`. `show vpn ipsec dataplane sa` reports the installed dataplane ESN state in its `esn` column and JSON key. 

Web page at `/show/vpn/ipsec/` with SA table. While a `vpn` block is configured, health reports down when the IKE engine does not run, and degraded for a peer that is not established, for drift or for an unknown dataplane observation. Prometheus retains the belief gauges `ze_ipsec_sa_count`, `ze_ipsec_tunnel_up`, and `ze_ipsec_tunnel_degraded`. Kernel gauges `ze_ipsec_dataplane_sa_count{if_id}` and `ze_ipsec_dataplane_drift{peer}` remove their series when observation fails.

Show commands reach the shared pipe layer; `ze help command '|' json` publishes each command's operators. Address operators require declared address fields. `ze_ipsec_virtual_ip_leases{pool}` counts the virtual IP addresses live IKE SAs hold in each `remote-access pool`, and `ze doctor` warns under `ipsec-virtual-ip-pool` when one family of a pool is at least 90% held, under `ipsec-unauthenticated-input` for a peer whose handshake in progress dropped messages that failed their integrity check, under `ipsec-peer-malformed-message` for a peer whose live IKE SA received authenticated messages that do not parse, under `doctor-ipsec-tunnel-unnamed` for a policy-based peer without a `traffic-selector` (including VPP's WAN-half drop warning) or with a selector whose remote prefix covers its local prefix without a `bypass`, and under `doctor-ipsec-tunnel-same-prefix` (alongside the runtime `Warn` log) while a Linux policy-based Child SA is up with the same prefix on both sides.

**Scope gaps:**

- monitor vpn ipsec
- the web page and the Prometheus gauges have no real-path test

### IPsec Data Model

*Partial · Experimental · daemon · 9 tests*

YANG `vpn { ipsec {} }` config for site-to-site VPN: ESP groups (proposals, time `lifetime`, volume `life-bytes` and `life-packets`, PFS), IKE groups (proposals, dead-peer detection, key-exchange, close-action; `close-action` and the dead-peer-detection `action` are parsed but every value produces the same behavior, and `key-exchange ikev1` still negotiates IKEv2), site-to-site peers (X.509 and PSK auth, VTI bind, group references). A peer's `remote-address` is an IPv4 literal or a DNS name, resolved again on every connect cycle; an initiating peer requires `local-address` (an IP address literal or `auto`), `respond` peers leave it optional, and commit refuses `0.0.0.0`, `::`, or any other value (such as `any` or a name).

With `local-address auto`, the peer sends from the `vpn ipsec interface` address (its first IPv4 address), waiting while the interface has none and restarting when it changes, or, with no interface, from the source the routing table picks toward the peer. Algorithm enums match strongSwan naming.

Cross-reference validation (group names, PKI certificates, interface binding, local-id/CN match). Operator-authored Security Policy Database entries under `vpn ipsec policy`, carrying the BYPASS and DISCARD dispositions of RFC 4301 Section 4.4.1 with a selector, a direction and a total order.

Named virtual-IP pools under `vpn ipsec remote-access pool`, each a `range` and `range6` with DNS servers; a `respond` peer names one with `virtual-ip-pool`, and commit refuses a name no pool carries and two pools whose ranges overlap (RFC 3948 Section 5.1). Config diff detection for reload.

Per-proposal `esn` (`disabled`, `optional`, or `required`, default `disabled`) uses shared `typedef esn-mode` on both `esp-group/proposal` and `ike-group/proposal`, where `ike-group` stays inert on the wire (RFC 7296 Section 3.3.2). `IPsecConfig.Changed` compares resolved `ESPGroup` and `IKEGroup` definitions so proposal edits mark affected peers changed.

**Scope gaps:**

- close-action and dead-peer-detection action values all produce the same behavior
- key-exchange ikev1 still negotiates IKEv2

### IPsec EAP Authentication

*Partial · Experimental · protocol · 5 tests · 8 interop*

EAP-MSCHAPv2 (type 26), EAP-TLS (type 13) and EAP MD5-Challenge (type 4) authentication for road warrior VPN clients inside IKEv2 IKE_AUTH exchange. `authentication { mode eap-md5 }` selects type 4, and it is never a default. Its AUTH payloads come from SK_pi and SK_pr, because the method derives no MSK.

Adopting it writes one warning quoting the RFC 7296 Section 2.16 sentence against a method that establishes no shared key. MS-CHAPv2 crypto (NtPasswordHash, ChallengeResponse, MPPE key derivation), TLS handshake in EAP with fragmentation, MSK derivation feeding IKEv2 AUTH payload.

Virtual IP pool with dual-stack allocation (IPv4 + IPv6), DNS push via Configuration Payload: a `respond` peer with `virtual-ip-pool`, whatever its authentication method, sends a CFG_REQUEST in IKE_AUTH and is leased an inner address no other live peer holds (RFC 7296 Section 2.19, RFC 3948 Section 5.1), every Child SA of that IKE SA names only the lease for the peer's side, and `show vpn ipsec` lists it under `virtual-ip`. As the EAP peer, Ze negotiates the method instead of failing: a Request for an authentication type it does not run draws an RFC 3748 Section 5.3.1 legacy Nak (type 3) naming the configured method, and a Notification Request (type 2) draws a Notification Response with its message in the daemon log.

On EAP-TLS the peer sends an anonymous Network Access Identifier rather than its `local-id`, because RFC 9190 Section 2.1.8 forbids a permanent identifier in the cleartext Identity Response: the realm is kept and the username omitted (`@realm`), and an identity carrying no realm the RFC 7542 Section 2.2 grammar accepts becomes the fixed `anonymous`. On EAP-TLS 1.3 the authenticator answers a Certificate Status Request with the OCSP response configured on the certificate it presents (`pki certificate <name> ocsp-response`), which RFC 9190 Section 5.4 makes mandatory; the peer refuses a chain whose stapled status is missing, expired, about another certificate or not good once `certificate-status-request` is set, and it re-checks the authenticator's certificate against that certificate's own OCSP responder over https as soon as the Child SA gives it a network, closing the SA when the responder reports a revocation.

**Scope gaps:**

- the RFC 5216 3DES cipher-suite MUST is not met
- the RFC 5216 Section 5.3 SHOULD to retrieve missing intermediate certificates is not met (no Authority Information Access fetch; the `intermediate-certificate` list pre-configures them instead)
- RFC 3748 is Partial in the ledger with open defects in spec-ike-eap-rfc-defects

### IPsec Interop Testing

*Complete · Experimental · test-infra*

Docker-based interop test infrastructure against strongSwan as the remote IKE peer, covering Ze as initiator (PSK, EAP-MSCHAPv2, EAP-TLS, EAP method negotiation by Nak, BGP redistribute, child rekey, RFC 4739 multiple authentication, IPv6 carried inside an IPv4 Child SA on an xfrm interface once strongSwan narrows a two-family proposal to `::/0`, the RFC 4301 Section 4.4.1 SPD selection function and the xfrm interface SPD's own final DISCARD entry under `unmatched discard`, and the tunnel-source guard observed from strongSwan's side of the WAN) and as responder (PSK, EAP-MSCHAPv2, IKE-SA rekey, RFC 4739 multiple authentication) via `test/interop-ipsec/scenarios/`. The dataplane checks require Linux XFRM: a scenario waits up to 30 seconds for the ESP state on each peer and fails when none appears. Five strongSwan 6.1.0 ESN scenarios (`esn-extended-only-refused`, `esn-both-offered`, `esn-required-strongswan`, `esn-optional-fallback`, and `esn-optional-prefer-strongswan`) prove default refusal, optional fallback, ESN preference, bidirectional XFRM `flag esn`, encrypted traffic, and live `show` readback. 

The manual `./le test qemu vpn-kernel` additionally proves the kernel
facilities for AES-GCM, AES-CBC/SHA256, ChaCha20-Poly1305, 3DES/SHA1 and
NULL/SHA256 against strongSwan. It requires installed ESP states and received
tunnel traffic with module loading disabled. Native amd64/KVM and arm64/HVF
receipts cover that five-scenario subset; they are not a pass count for the
whole IPsec suite and do not promote this feature's maturity.

### IPsec MOBIKE

*Partial · Experimental · protocol · 4 interop*

RFC 4555 MOBIKE for IPv4 tunnel-mode peers, as initiator or responder: address updates, UDP 4500 source selection, COOKIE2 return-routability checks, NO_NATS_ALLOWED under the per-peer `nat-traversal` policy, and live XFRM state migration that keeps the sequence number and replay window. A peer advertises MOBIKE only when the kernel provides Linux 7.2's `XFRM_MSG_MIGRATE_STATE` API and `CONFIG_XFRM_MIGRATE`; other kernels, other backends and transport-mode peers do not.

The `mgmt-tunnel` and `mgmt-tunnel-ed25519` topology scenarios check that strongSwan holds Ze's IKE SA on UDP 4500 with no NAT on the path, which only MOBIKE's move explains (RFC 4555 Section 3.3). These two and the `mobike-initiator` and `mobike-responder` interop scenarios have no run recorded for this feature, and Ze makes no RFC 4555 conformance claim yet.

**Scope gaps:**

- IPv6 and transport-mode peers do not advertise MOBIKE
- kernels without XFRM_MSG_MIGRATE_STATE and CONFIG_XFRM_MIGRATE do not advertise it
- the RFC 4555 ledger entry is Partial

### IPsec NAT Traversal

*Partial · Experimental · protocol · 5 interop*

NAT detection via SHA-1 hash notify payloads in IKE_SA_INIT (RFC 7296 Section 2.23). Port 4500 with non-ESP marker for IKE, UDP encapsulation for ESP (RFC 3948). NAT keepalive (0xFF byte, 20s interval). XFRM SA UDP encap attribute set when NAT detected. Transport mode works across an address-translating NAT on both roles: RFC 7296 Section 2.23.1's selector substitution replaces the addresses the peer named with the addresses this node observed, so the SA the kernel programs matches the packets it really sees.

The SA records which side each translation is on, and `show vpn ipsec` reports it as `behind-nat` and `peer-behind-nat` beside `nat-detected`. A peer whose `remote-address` is a DNS name runs the same detection over the address the name resolved to on that connect cycle, and a peer with `local-address auto` (or a `respond` peer with no `local-address`) hashes over the address it sends from: the interface address under `vpn ipsec interface`, else the source the routing table picks toward the peer.

**Scope gaps:**

- RFC 3948 Section 5.1 ESP port behind NAT is an open defect
- NAT transport mode is not proven on the appliance kernel

### Path MTU diagnostic for IPsec tunnels

*Complete · Supported · daemon · 7 tests · 3 interop*

`show mtu` measures the path MTU to every IPsec peer and every GRE, GRETap, IP6GRE, IP6GRETap, VXLAN, WireGuard, IPIP, SIT, IP6Tnl, and IPIP6 tunnel endpoint plus a reference address. It uses Don't Fragment ICMP probes and padded IKE exchanges for live IPsec SAs.

It derives exact encapsulation overheads from live dataplane state and reports each `xfrm`, `tunnel`, or `wireguard` interface as oversized, tight, under-utilized, ok, down, or without a usable MTU. It also lists the `set interface... mtu` commands to apply and reports underlay clamping advice.

`show mtu host <address>` measures one path. `exhaustive` bypasses the kernel's cached estimate. The command changes nothing and runs on Linux.

### XFRM Interfaces

*Complete · Experimental · daemon · 2 tests · 1 interop*

Route-based IPsec via XFRM interfaces (`interface { xfrm <name> { if-id <N> } }`). The interface is created and deleted via netlink. To protect traffic, route it through the interface and bind an IPsec Child SA with matching policies to its interface ID.

## Management access and security

### Live Credential Revocation

*Complete · Experimental · daemon · 4 tests*

After a reload removes a local account, its web and looking-glass password and cookie, SSH password and public key, REST/gRPC username-and-password bearer credentials, and gNMI username and password stop authenticating. The revoker is identified rather than assumed.

An authentication result names the backend that produced it, and only a result the local backend granted is revoked by the local list; an empty source is not local, because reading silence as local would attach the local list's revocation to a session some other backend granted. A session a RADIUS or TACACS+ backend granted is therefore not revoked by an edit to the local users.

Open gNMI `STREAM` subscriptions and looking-glass event streams of that account end too, while an open SSH session or general web event stream survives by design, except a fleet event stream, which ends when its login is removed.

### Local Audit Trail

*Complete · Experimental · daemon · 3 tests*

Structured local audit log for config changes, daemon reload, key changes, interactive sessions, and failed authentication across SSH, web, REST, gRPC, gNMI, MCP, looking glass, CLI, and system surfaces. `show audit` filters by action, actor, surface, time range, and count. Disk-backed JSON-lines storage is used when Ze starts from a config file; stdin configs use memory-only storage.

### Login-Service Authorization

*Complete · Experimental · daemon · 20 tests · 1 interop*

Named `system authorization login-service` sets restrict which login doors an account can authenticate through before command authorization runs. Each login surface registers its own name at `init()` in `internal/component/config/loginservice` (`ssh`, `web`, `rest`, `grpc`, `mcp`, `gnmi`, `looking-glass`). Compiling out a surface removes its name from `LoginServiceValidator` validation and editor completion. Local users (`system authentication user`), TACACS+ privilege mappings (`system authentication tacacs-profile`), and RADIUS admin config (`system authentication radius`) each accept an optional `login-service` leafref (`require-instance true`).

Omitting `login-service` admits all doors, while an empty `service` list denies every checked door. Refusals return terminal `aaa.ErrAuthRejected` with the surface's normal wrong-credential response. Each refusal records an audit failure, logs the account and service, and increments `ze_aaa_login_service_refused_total{service}`. The unshadowed stored recovery account stays exempt, and `ze doctor` reports `doctor-aaa-all-accounts-excluded` when every configured account is excluded from every registered door. Reloads apply with no restart. Open SSH sessions, gRPC streams, and web SSE streams survive until close, except a fleet event stream, which ends when its login no longer holds, while web `ze-session` cookies and subsequent MCP POSTs are refused at once.

### Management Listener Exposure Guard

*Complete · Experimental · daemon · 7 tests*

One boot-time, fail-closed check refuses to start a management service that has no credential to check, on loopback too. It covers MCP, gNMI, and the API server (REST and gRPC). The insecure web listener is the exception: it may serve loopback without a login, and is refused off loopback.

The check judges resolved endpoints before they bind. Ze leaves refused endpoints down, reports them under `doctor-service-not-started` and continues serving allowed listeners. Fail-closed on classification too: a wildcard (`0.0.0.0`, `::`), an empty host, and any DNS name including `localhost` all count as non-loopback, so remote reachability cannot be smuggled past it through a name.

An unauthenticated surface that declares no resolved address is refused rather than passed by iterating zero times, which is the empty-set trap that once let an insecure web server reach `0.0.0.0:3443`. The refusal names the service, the address, and the fix, and never prints a token.

For MCP the guard mirrors the server's own precedence: an explicit `auth-mode` wins, and a secret without one selects `secret`. MCP and gNMI also require TLS off loopback: a non-loopback MCP or gNMI listener without both TLS files configured is refused even when it authenticates, with the `set environment mcp tls` or `set environment gnmi tls` command that fixes it.

The gRPC server also requires TLS off loopback, and the REST server listens on loopback only.

### Password Weakness Warning

*Complete · Experimental · daemon · 1 tests*

Every password-set path judges the plaintext before it hashes it and warns when the password is shorter than 8 characters or matches one of eight common passwords (`password`, `123456`, `12345678`, `qwerty`, `admin`, `letmein`, `root`, `changeme`, compared whole and case-insensitively). The warning is advisory: the password is hashed and set, the commit succeeds, and the exit code stays 0, so a config Ze accepted before the check existed still commits.

One policy serves `ze config set`, `ze config deactivate`, the CLI editor commit, the daemon load path, the REST/gRPC/gNMI commit path and `ze passwd`; the CLI surfaces name the leaf on stderr or in the commit status, and the daemon paths log at WARN. The reason names the rule and never the password.

### PKI Certificate Store

*Complete · Experimental · daemon · 12 tests*

YANG `pki {}` config for CA certificates and device certificates with private keys. Every certificate and key leaf takes a PEM document or base64 DER, PKCS8/SEC1/PKCS1 private key detection, `$9$` sensitive encoding for keys, chain validation, expiry checking, atomic reload. IPsec and TLS consumers read the store in memory, and it writes no file. `ServerTLSMaterial` gives a TLS listener the leaf plus every stored intermediate, so the web/API HTTPS listener (`environment.web.certificate`), the looking glass (`environment.looking-glass.certificate`) and the as112/geodns DoT/DoH listeners (`tls { certificate }`) can serve an operator certificate with its full chain. A configured name that does not resolve is an error, and no listener falls back to the self-signed certificate. Health check (degraded at 30 days, down when expired). Report bus warnings for approaching expiry. `show pki certificates`, `show pki certificate | limit name <name>`, and one command per export form: `pem`, `bundle pem` and `fingerprint`. Shared infrastructure for IPsec, TLS, and future mutual-auth features.

Ze issues its own plugin transport and unnamed managed listener certificates
from the local authority selected at startup. The normal default is a root
kept in the daemon's ZeFS store. Set `pki local-ca` to select a directory with
an existing pair, bootstrap an empty private directory, or supply an inline
PEM pair. A directory must belong to the startup account and restrict access to
that account. An inline private key is sensitive config data and is excluded
from plugin config delivery. Appliance initialisation uses its own stored root
for the appliance web leaf.

Clients that trust the CA can verify each new leaf as `ServingLeaf` renews it.
Export the running CA's public PEM with `show pki local-ca pem` and install it
in the client's `pki { ca <name> { certificate... } }` block. A named managed
certificate takes precedence for that listener. The daemon uses its startup
CA until restart. If it discovers an incomplete pair, `ze doctor` identifies
the source and tells the operator how to restore the matching half.

### RADIUS admin AAA

*Partial · Experimental · protocol · 6 tests · 5 interop*

RFC 2865 RADIUS authentication for operator/admin login (SSH, web, and `auth-mode user` on gNMI and the looking glass; MCP does not use it), distinct from the L2TP subscriber RADIUS path. PAP (User-Password hidden per §5.2), CHAP (CHAP-Password §5.3 with a 16-octet CHAP-Challenge §5.40, both generated per login from `crypto/rand`), or EAP with MD5-Challenge or MS-CHAPv2 carried in EAP-Message attributes (RFC 3579 §3.1), selected by the `auth-method` leaf and defaulting to `pap`; RFC 2865 §4.1 and RFC 3579 §3.3 Note 1 permit one credential type and never two, so exactly one is sent and the socket refuses a request carrying two, and §2.2 makes `chap` and `eap-md5` usable only against a server holding the password in cleartext while `eap-mschapv2` needs the NT hash.

Ze uses the configured tries on each server. If a temporary send failure leaves the socket ready and it accepted no bytes, Ze uses the next try after the usual wait. A local failure alone leaves server status unchanged. If a server leaves a login unanswered, Ze marks it down and checks it at once, then every 30 seconds until it answers (`show aaa servers`).

Ze maps Filter-Id (§5.11) in an Access-Accept to profiles, with a default-profile fallback. Ze rejects a login without a matching or default profile. It rejects a PAP password over 128 octets before asking a server. It also rejects an Access-Accept or EAP Access-Challenge with an invalid attribute length, such as an empty Filter-Id or State, under `doctor-radius-admin-attribute-invalid`.

These refusals and an Access-Reject stop the login. If no server answers, Ze tries the next login method. RADIUS runs as a pluggable `aaa.Authenticator` at chain priority 50 (ahead of TACACS+ 100 and local 200); local bcrypt remains the fallback. `ze doctor` probes reachability (`doctor-radius-admin-unreachable`) and names a server that answers only unsigned (`doctor-radius-admin-unsigned-response`).

Reuses the L2TP RADIUS client, so retransmit, failover, and Response-Authenticator verification behave identically. For the two EAP methods ze is the EAP PEER itself, answering with the password the operator typed rather than relaying frames, so no login transport changes: it splits one EAP packet across consecutive EAP-Message attributes at 253 octets, signs every Access-Request with a Message-Authenticator placed first (the RFC 3579 §3.2 HMAC-MD5, which draft-ietf-radext-deprecating-radius-10 §4.2 extends from EAP to PAP, CHAP and MS-CHAP as the BlastRADIUS CVE-2024-3596 defense), discards an answer that carries no Message-Authenticator before its Response Authenticator is checked unless that server row sets `require-message-authenticator false` (§4.6, counted on `ze_radius_unsigned_response_discards_total{server}`), silently DISCARDS a reply whose Message-Authenticator does not verify so a forged packet cannot stop the AAA chain, and answers each Access-Challenge with the State attribute copied byte for byte and never read (RFC 2865 §5.24).

The conversation is bounded by the peer's 20-round cap and the login time budget, neither of which a server can raise. EAP-TLS is implemented in the peer and not offered here: it needs an operator certificate and key. Admin-session accounting is not implemented.

The `radius` block accepts an optional `login-service` leafref to restrict login doors locally with no wire change. Compile-out-able with the `ze_radius` build tag (default-on in `ZE_FEATURES`); the l2tp RADIUS auth plugin is the dependent piece, generated behind `ze_l2tp && ze_radius`, so a radius-less BNG build links zero RADIUS symbols and a bng-less build keeps RADIUS system authentication.

**Scope gaps:**

- admin-session accounting is not implemented
- EAP-TLS is not offered
- RFC 3579 MUSTs are not all proven

### Service Source Access Lists

*Complete · Experimental · daemon · 46 tests*

Every client-facing service Ze runs supports `allow-from` and `deny-from` from
the shared `policy:source-access` YANG grouping: SSH, web UI, REST, gRPC, gNMI,
MCP, looking glass, Prometheus exporter, plugin hub, BMP collector, image
server, LAN DNS resolver, AS112, GeoDNS, L2TP, TFTP server, RADIUS CoA/DM, and
WireGuard. Lists accept bare host addresses, canonical CIDR prefixes, lone
`none`, and `@name` references to `policy address-group`. Longest-prefix wins
with deny resolving ties, policy updates swap atomically on reload without
rebinding sockets or dropping established sessions, remote management commits
refuse self-lockout unless confirmed, and WireGuard lists lower into the
reserved firewall table `ze_wireguard_source_access`.

### TACACS+ AAA

*Partial · Experimental · protocol · 10 tests*

RFC 8907 TACACS+ client for SSH and web login, and `auth-mode user` login on gNMI and the looking glass: PAP authentication, ordered server failover with per-server timeout, a server that does not answer marked down, skipped and checked at once, then every 30 seconds until it answers (`show aaa servers`), MD5 pseudo-pad body obfuscation (which is not encryption), priv-lvl-to-profile mapping, optional command accounting (START/STOP records for entered commands, including denied and unknown commands), and explicit-reject vs unreachable distinction so wrong-password TACACS+ replies do NOT silently fall through to local bcrypt. Runs as a pluggable `aaa.Authenticator` so local bcrypt remains the fallback when every TACACS+ server is unreachable (default).

Configurable `strict-fallback` mode denies authorization when TACACS+ infrastructure is unavailable instead of falling back to local RBAC. Each `tacacs-profile` also accepts an optional `login-service` leafref to restrict remote TACACS+ sessions by registered login door locally with no change to TACACS+ wire packets.

**Scope gaps:**

- PAP is the only authentication type

## Configuration and CLI

### Archive Pruning

*Complete · Experimental · daemon · 1 tests*

`commit-revisions` (0 to 1000, default 0) caps the config archive files kept at each `file://` archive location, pruning the oldest after each archive write; 0 keeps every file, and an HTTP archive is never pruned. Only files whose whole name matches the archive block's filename format are counted or removed.

### Backend-Aware CLI Completion

*Complete · Experimental · daemon · 1 tests*

CLI auto-completion filters options based on the active backend. Config editor mode (set/delete/edit/show) and operational command mode (show/clear/monitor) hide nodes annotated with `ze:backend` when the active backend is not in the annotation's list. Backend names are derived from the candidate tree at each config completion call, and handed to the operational command completer after each edit. Same `ze:backend` annotations used by commit-time validation, applied earlier at completion time.

### Backup and restore

*Complete · Experimental · daemon · 21 tests*

`ze data backup <file> [spare <n>]` copies every key of the live store to one new 0600 blob artifact under the write lock, so a commit is in the backup whole or not at all. `ze data restore <file> config [name <source-name>]` commits one config from a verified artifact as a new version of this device's config and leaves credentials, identity and history unchanged. `ze data restore <file> full` replaces the whole tree, moves the previous tree to `database.replaced-<stamp>`, and records a durable intent, so an interrupted restore is refused by every opener until the same command finishes it. While a daemon owns the store, `request data backup path <file>` writes a backup and `request data restore path <file> config` activates a config after a successful reload. A local full restore asks the owning daemon to stage the artifact. Its receipt confirms acceptance; recovery runs after clean daemon shutdown. `ze init --from <path-or-url> [--sha256 <hex>]` creates a store from a blob, with the digest checked before a key is written. `ze config edit --backup <artifact>` edits a config inside a backup with no daemon. A damaged store is checked and salvaged while ze runs: `ze data check` and `ze data repair --output <path>` on the host, and `show data check` and `request data repair path <file>` through the daemon, which writes the salvage on its host with its writes held for the walk; installing the salvage needs ze stopped. The store is maintained while ze runs, beside backup and restore: `ze data rm`, `ze data write` and `ze data import` on the host send their work to the daemon (`delete data key`, `update data key`, `update data config`), which removes or writes runtime state and imports a config as a new version, through the reload for its own config. Offline, `ze data import` of a config the store holds commits a new active version and keeps the previous one as rollback. 

A configuration restore includes the saved IRR prefix lists and firewall DNS
answers referenced by the selected configuration. The destination can use those
inputs while the authorities are unavailable. Ze refuses before the destination
changes if a required record is missing or invalid.

On a running daemon, a backup path or a private artifact token supplies the same
selection. Ze holds affected BGP route evaluations while the firewall switches
its rules and sets. A config-only restore still uses the normal reload.
Managed delivery carries only configuration text, so a hub refuses a restore
for a named client that requires saved filter inputs.

The authenticated [offline backup workspace](../../guides/web-interface/index.md#offline-backup-workspace)
accepts a `.zefs` upload and lists its configurations. Open a committed
configuration, edit its native text, validate and review the changes, then save
and download the complete artifact. The workspace preserves other
configurations, credentials and saved pending records. Its changes remain
inside the uploaded copy, independent of the live configuration.

### CLI Commands

*Partial · Experimental · daemon · 7 tests*

Protocol tools, config management, schema discovery, daemon control, AS topology graph, policy dry-run testing (`show policy test`). Interactive `ze cli` and live stored `ze config edit` render `cli.Model` locally over the `ze-cli` SSH subsystem (`localclient.RunLocalInteractiveSession`, `RemoteModelSession`, `RemoteCompleter`, `RemoteEditorBackend`) and fail closed naming `ze ssh` on routers lacking `ze-cli`, while `ze ssh` opens a server-hosted interactive SSH PTY and `ze cli -c` uses one-shot SSH `exec`.

Registered operational commands use verbs such as `show`, `clear`, `request`, `create`, `update` and `send`. The bare forms are gone from the command tree, not aliased, so the dispatcher answers `unknown command` for `daemon reload`, `daemon status`, `daemon quit`, `bgp summary`, `system memory`, `interface rate` and the rest; the verb-first spellings are `request reload`, `show status`, `request halt`, `show bgp peer`, `show system memory`, `show interface rate`.

Three exec verbs stay bare on purpose (`stop`, `restart`, `reboot`): the SSH exec middleware intercepts them before the dispatcher, which registers no key for them. `show interface` narrows and changes its view with pipes: `| limit name <n>`, `| limit type <t>`, `| summary`, `| errors`, `| counters` and `| extensive`; `scan` and `rate` stay subcommands.

**Scope gaps:**

- declared commands without leaves (plan/release/fixes/spec-declared-commands-without-leaves.md)

### CLI Default Output Format

*Complete · Experimental · daemon · 3 tests*

Configurable default output format via `environment { cli { format { default text; } } }`. Supported values: text (default), table, json, yaml, ndjson. Session override via `set cli format <value>` in operational mode. Explicit pipe operators (`| json`, `| table`, etc.) always win over the configured default, and over the `--format` flag of `ze cli -c`.

### CLI Session Transcript

*Complete · Experimental · daemon · 1 tests*

Transcript recording to `$XDG_DATA_HOME/ze/transcripts/`: the daemon writes it for a terminal session over `ze ssh` or plain SSH, and the client for `ze cli -c` and for `ze config edit` on a loose file. An interactive `ze cli`, and `ze config edit` on a stored configuration, run their model in the client and record no transcript.

Preserves command input and output for post-disconnect recovery, with credential tokens in commands and PEM private keys in output redacted. Enabled via `environment { cli { transcript enabled } }` config or `ze.cli.transcript` env var. A transcript write error does not fail the command.

### Commit-Time Backend Capability Check

*Complete · Experimental · daemon · 9 tests*

YANG nodes that correspond to backend-specific features carry a `ze:backend "<names>"` annotation. The config component runs one whole-tree walk over the tree as written (before any schema default is materialized) at both config doors (`LoadConfig` and `verifyTree`) and in `ze doctor` (`doctor-dataplane-mismatch`), judging each subtree against the declared `DataPlaneSelector` that governs it and any node outside every declared selector root (such as `container network`) against the primary data-plane selector (`interface backend`).

Whenever the active backend does not implement the feature, the walk rejects the config with the YANG path, the supporting backends, and the fix command -- instead of letting an Apply-time "not supported" error fire inside the backend. The gate covers `pppoe` access interfaces (refused when the build holds no session provider for the backend `interface backend` selects, so VPP access interfaces need a `ze_vpp` build; global settings without access interfaces remain valid on any backend), `interface` (under the `vpp` backend, kernel-only nodes such as `veth`, `pppoe-client`, `router-advertisement`, and every tunnel kind except `gre`, `gretap`, `ipip`, and `vxlan`), `traffic/control` (judged against `traffic control backend`), `firewall` (`ze:backend "kernel"` annotations on nodes such as `connection-mark`, `notrack`, `connection-mark-set`, `tcp-mss-clamp-to-pmtu`, and the `flowtable` list), and `container` (`container network` judged against `interface backend`).

### Config Dependency Graph

*Complete · Experimental · daemon · 1 tests*

`ze config graph` prints the dependency relationships of a configuration as a JSON graph.

### Config Rescue

*Complete · Experimental · daemon · 7 tests*

When `ze start` refuses the text of its configuration, it executes itself once
in place and runs the last configuration version that ran on this router (the
`recovery` pointer), leaving the refused text untouched. The terminal, one
error log line under `doctor-config-rescue`, `ze show doctor`, and each SSH CLI
login report the running version timestamp, the refused setting (and line when
the parser refused it), that no change made after that version is in force, and
the command to fix it, without printing any refused value. Configuration changes
are refused until a corrected configuration is accepted by reload, stored
import, rollback, restore, or hub push.

A pushed file in the boot inbox of an appliance is different, because the stored
configuration was not refused. When the boot refuses the text of that file, Ze
executes itself once as an ordinary start. It runs the stored configuration, keeps
the file as `/perm/ze/config-pushed.conf.refused` and accepts configuration changes.
The error log line and `ze show doctor` carry `doctor-config-push-not-applied`, and
not `doctor-config-rescue`.

### Config Schema Stamp

*Complete · Experimental · daemon · 1 tests*

Config files carry a schema version stamp. When a config written by a newer release fails to load at startup, recovery keeps it in history, walks the rollback versions newest first, skips those a newer release wrote, loads the first that parses, and re-stamps it with this release. No field is pruned. Downgrade recovery runs before the earlier-configuration start path (`features/config-rescue.md`), which takes over when a `ze:validate` refusal or another text refusal stops startup.

### Configuration

*Partial · Experimental · daemon · 30 tests*

YANG-modeled config with prefix limits, update groups, session resilience, duplicate list-key rejection, side-effect-free in-process plugin verifiers for static/API/CLI validation, live non-mutating `commit verify` with `VerifyOrigin` / `SessionRoute` and plugin `"risk"` warning gates, and transactional commits using active/candidate/rollback pointers.

Several operators can edit one configuration at the same time. Changes that they
save go into a shared draft, which Ze builds again from the committed configuration
at each save, so saving repeatedly is safe. A commit or a discard that would undo a
colleague's change asks first, and lists the change. The colleague is told of what a
confirmed one took.

In the terminal and web editors, `insert` moves a list entry before or after another
entry of its list. A session keeps the move as a pending change until the commit. The
REST, gRPC and gNMI interfaces have no request that moves an entry.

Two commits protect an operator who works on a remote router. `commit confirmed <seconds>`
rolls the change back unless the operator types `commit accept` in time.
`commit monitored <seconds>` watches the connection instead: Ze rolls the change back when
the SSH session of the operator no longer answers, or when a new login does not work, and keeps it when both
held until the end of the period. It needs a client of Ze (`ze cli`, `ze config edit <name>`
or `ze ssh`), so another SSH client, such as OpenSSH, and the web editor are refused. The
client logs in a second time, which a one-time password does not allow. The period must be
longer than the heartbeat interval times the loss limit, which is 3 seconds by default.
[Commit Monitored](../../guides/config-editor/index.md#commit-monitored) has the details.

Read-only commands under `show config supplied` inspect bounded caller-held
bytes through the same dump, validation, formatting, graph and comparison
producers as file inputs. They do not stage or publish configuration.

The same registered surface provides current-format conversion, diagnostic
repair plans and masked, unexpanded source-subtree display. File counterparts
confine daemon-host paths; supplied forms receive caller bytes. Environment
validation uses the registered type and recorded-range authority shared with
doctor, while list/history adapters share their inventory producers.

Detached set, activation, deactivation and complete replacement return text
through shared Editor operations without publishing into the live candidate.
Change statements and assigned values stay inside the masked input envelope;
replacement is checked by the shared transition validator, whose advisories
remain visible in serialized and preview results. Local file tools
choose their own file/stdout publication after the same editing operation.

Pending validation selects the saved draft through one local/daemon reader and
confines the actual draft path on remote calls. History declares its file
selector and shares the same revision rows with the local adapter.

Stored configuration rename preserves its complete version, pointer and saved
editor family. The local adapter shares the storage transaction and sends a
busy store's operation through its owning daemon, with a matching-name
acknowledgment. The daemon refuses active running and managed-client identities.

Stored rollback selects the existing history order and publishes a new active
version through the storage owner, retaining the previous active version.
The local adapter routes busy stores to their owning daemon and requires a
complete matching acknowledgment. The running source uses normal stage/reload
publication. Loose files retain direct offline restoration.

**Scope gaps:**

- full YANG conformance for bits
- identityref
- instance-identifier
- leafref
- deviation
- if-feature and submodules remains tracked in plan/post-release/features/spec-config-yang-*.md

### Configuration Reload

*Partial · Experimental · daemon · 20 tests*

Live reload via SIGHUP with automatic reconciliation. Reload stages edited config as a candidate version and promotes it to active only after runtime reload succeeds. Plugin-server transactions, config-provider roots, and subsystem reload roll back on failure. A reload that adds, removes, or changes an external plugin is refused until Ze restarts.

Remaining reload safety depends on component-specific journals and privileged dataplane evidence. A commit or a reload that takes an address off its interface while BGP still names it is refused, and the refusal gives the commands that let it pass ([an address that BGP still uses](../../guides/config-reload/index.md#an-address-that-bgp-still-uses)).

**Scope gaps:**

- reload safety that depends on component-specific journals
- privileged dataplane rollback evidence

### Custom Value Validators at Startup and Reload

*Complete · Experimental · daemon · 3 tests*

A YANG leaf can name a custom validator with `ze:validate`, and the named function runs on the same walk the offline `ze config validate` uses, so the offline check and the daemon cannot disagree about the same bytes. Examples include address families, community ranges, bus message names, MAC addresses, IS-IS NET / system-id / hostname, OSPF router-id and area-id, redistribute sources, IPv4 and IPv6 addresses and prefixes, set references, port specs, and internal plugin names. A `ze:validate` binding with no registered function is an integrity failure reported at schema build, so a leaf cannot silently declare a validator that does not exist.

### Deactivate / Activate

*Complete · Experimental · daemon · 3 tests*

The `inactive:` prefix preserves a leaf, container, list entry or leaf-list value in the file and skips it at apply. For positional all-leaf list entries such as `nlri`, deactivate the parent container. CLI: `ze config deactivate/activate <file> <path>`. TUI: `deactivate <path>` / `activate <path>`. Engine-level, no schema annotation required.

### Environment Variables

*Complete · Experimental · daemon · 6 tests*

Ze-native env surface: `ze.user`, `ze.pid.file`, `ze.pprof`, `ze.bgp.openwait`, `ze.bgp.announce.delay`, `ze.cli.format`. Each registered `ze.*` key also has a command-line option, and `ze.<config-path>` overrides a writable configuration node. ExaBGP-compat env keys retired 2026-04, except the bridge's `exabgp.api.*`

### Interactive Launcher

*Complete · Experimental · daemon · 1 tests*

Running `ze` with no arguments in a terminal shows a BubbleTea menu of all commands grouped by section, with type-ahead filtering, scrolling, and drill-down into YANG verb sub-commands. Non-TTY invocations fall back to static help text.

### Network instances

*Partial · Experimental · daemon · 57 tests · 2 interop*

A network instance (VRF) gives a set of interfaces a routing table of its own. Every router runs `default`, in the kernel main table (or `fib vpp table-id`, `0` by default, on VPP). On Linux with `interface backend kernel`, or on `interface backend vpp` (`ze_vpp`), `network { instance <name> { table <id>; interface [... ]; } }` adds a named one, so two networks on one router stay apart and can use the same addresses. Ze still refuses a named instance on non-Linux hosts and on kernels without VRF support when Linux VRF mirroring is active.

An instance holds connected networks, static routes (including single-hop BFD next-hop tracking and `next-table <instance>` cross-instance lookup redirection), IS-IS (Level 1 and Level 2, IPv4 and IPv6, with per-instance redistribution and `filter export`), OSPF (OSPFv2 and OSPFv3, with per-instance redistribution, `filter export`, and single-hop BFD), unicast BGP (`ipv4/unicast` and `ipv6/unicast`, with filters, AIGP, TCP-MD5, GTSM, CoPP, BFD, per-instance redistribution including `import connected` and `import kernel`, local-address lifecycle, `ZGR3` per-table graceful restart, and single-process VRF-aware BGP plugins), a default route learned from an IPv6 router or a PPPoE session, policy routing (including `then { network-instance <name>; accept; }` or `continue` on `kernel`), BFD sessions, cross-instance route leaking (`network { import {... } }` and `network { instance <name> { import {... } } }` via EventBus leaking and zero-copy Option B2 BGP-to-BGP leaking inside `bgp-rib`), and links to other instances (`interface cross-connect`: `veth` on `kernel`; dedicated `pipe` pairs per untagged port and `vlan-id` unit on `vpp`, plus VPP `bridge` domains with MAC learning and BGP/host listeners over unbridged `cross-connect` ports/VLANs when host LCP mirroring is active, while `qos-map` on `cross-connect` VLAN units, same-`cross-connect` bridge loops, and `bridge stp true` remain refused on `vpp`). Static `next-table <instance>` requires Ze's own kernel on Linux (`CONFIG_LWTUNNEL_NEXT_TABLE` in `0016-lwtunnel-next-table.patch`, gated by `kernelcap`) or VPP (`FibPath` with `SwIfIndex = ~0`), refuses self-loops and exact-same-prefix cycles at commit, and drops overlapping bounce loops cleanly at `NEXT_TABLE_MAX_DEPTH`. On `backend kernel` (and on `backend vpp` when `vpp lcp enabled true`, `vpp lcp netns` is empty, `fib kernel` is enabled, and the instance has at least one LCP-shadowed interface including unbridged `cross-connect` ports/VLANs so LCP mirrors its TAP/TUN shadows into a matching Linux `netlink.Vrf`), all seven remote management services (SSH, web, looking glass, gRPC, gNMI, MCP, and Prometheus) can listen in a named instance via `network-instance` in their `server` entries (with per-instance self-signed certificates on wildcard web/looking-glass listeners, live move and close on commit, automatic recovery when a VRF device is deleted and recreated, own-listener lockout checks, and instance-preserving listen variables), and outbound management clients (RADIUS, TACACS+, NTP, syslog, `system name-server`, `system irr`, `dns-resolver forward`, RPKI `cache-server`, and BMP sender `collector`) bind to a named instance via `network-instance` without falling back to `default` (with `vrffollow` immediate wake/teardown and `doctor-listener-instance-device` for NTP, RPKI, and BMP, `LogRing` ordered buffering and `vrffollow` wake for syslog, cross-VRF server failover for RADIUS and TACACS+, and instance-scoped `source-address listener` / `source-listener` for `dns-resolver forward`). On VPP, named-instance management listeners missing any of those four LCP/`fib kernel` prerequisites (or bound only to bridged `cross-connect` ports) are refused fail-closed with the exact fix command. External plugins and ExaBGP scripts can be pinned to a declared instance through `bus { endpoint <name> { network-instance <vrf>; external {... } } }`.

Non-unicast BGP families (`evpn`, `flowspec`, and the remaining non-unicast families) and default-only BGP plugins (`bmp`, `ls-export`, `epe`, `healthcheck`, `watchdog`) run in `default` only. Top-level `firewall { }` rules support `input-network-instance` and `output-network-instance` (`default` or named instances) as well as enslaved `input-interface`/`output-interface` (exact, wildcard, and `@interface-group`, lowered on Linux `kernel` via `meta sdifname` and positive-guard twin rules without `iifkind !=`, and compiled on `vpp` to stateless `ACL_ACTION_API_PERMIT`/`DENY` per-instance ACLs bound solely to member interfaces). Under `firewall backend vpp`, NAT44-ED (`masquerade`, `snat`, `dnat`) runs independently in `default` and named instances (`VrfID` `0` and `1000..1999`, programming `Nat44EdAddDelVrfTable`, `Nat44EdAddDelVrfRoute`, per-VRF pool ranges/DNATs, and reactive per-VRF masquerade across overlapping subnets). On Linux `kernel`, configuring any named instance auto-loads `firewall` (`network-instance -> firewall` `ConfigNeeds`) and installs reserved `table inet ze_vrf_conntrack` (`ct original zone set <tableID>` in `prerouting` and `output` raw `-300` alongside reply tuples in zone `0` and an empty `inet` `postrouting` NAT chain), isolating overlapping RFC1918 instances and preserving stateful LNS Surfprotect return paths across `policy route` (`pref 10000..19999`) -> `surfprotect` -> `next-table default`. Firewall `flowtable device`, `tproxy to-address`, `firewall irr interface` bindings, `system conntrack` on `vpp`, and default-only services (REST, `bus hub`, `as112`, `geodns`, `dns-resolver` listeners, `l2tp`, BMP receiver, DHCP, TFTP) remain `default`-only or kernel-only and are refused fail-closed when misconfigured.

With `ze_bgp`, a named instance operates as an RFC 4364 and RFC 4659 BGP/MPLS IP VPN PE. Operators set `route-distinguisher` and `route-target` (`import`, `export`, `both`, `allow-ce`) on each PE instance. The helper `ExpandRouteTargetBoth` expands ephemeral `both` entries into canonical `import` and `export` lists on load, format, and commit. Inside `bgp-rib`, Ze allocates per-`(VRF, AF)` MPLS `OpPop` labels from `100000..1048575` (`mplsfib.SourceL3VPN`). Ze installs each label synchronously with `ze-plugin:mpls-fib-apply` (`ApplyMPLSEntries`) before it originates VPNv4 or VPNv6 routes (`doctor-bgp-l3vpn-label` reports label errors).

In-memory RT export and import share the stored attributes of a route, apart from the extended communities that they change (`overrideEntryExtCommunities`), and enforce RFC 4364 Section 4.3.1 CE RT stripping or `allow-ce` (`sanitizeCEExtCommunities`). Local VRFs on one PE also perform RFC 4364 Section 4.3.6 same-PE route exchange directly without MPLS labels. Customer VRFs without `bgp` participate through `locrib.Table` or `redistevents` and `routeinstall` with loop suppression. On ingress, `sysrib` (`nhResolver.ResolveWithTransport`, `unmapNextHop`) unmaps RFC 4659 `::ffff:a.b.c.d` next hops for `[transport, vpn]` label stacking. Tests `ni-l3vpn-pe`, `vpp-ni-l3vpn-pe`, `l3vpn-pe-frr`, and `l3vpn-pe-vpp-frr` cover kernel, VPP, and FRR interop behavior.

`show network instance` lists the instances with their table ID, interfaces, and any configured L3VPN `route-distinguisher`, `route-target-import`, `route-target-export`, and `route-target-allow-ce` fields. It answers `default` on every router, with or without a `network` block, and lists there every configured interface that no instance has, except the loopback. On `backend kernel` it queries Linux `netlink`; on `backend vpp` it reads live VPP FIB tables (`ip_table_dump`) and interface table bindings (`sw_interface_get_table`) via `showOnVPP`.

Named instances support live hot-add, live parameter modification, `table` renumbering, and live deletion through `commit` or `ze signal reload` without disrupting `default`, surviving instances, or unchanged top-level `ze_*` nftables firewall tables (differential per-table apply in `firewall/nft`). Before Zone 2 tears down a deleted or renumbered instance's VRF device or VPP table, Ze validates the full candidate config, runs a repeatable instance-scoped `MethodDrain` pass (`BeginInstanceDrain`, BGP RFC 8326 `65535:0` / iBGP `LOCAL_PREF 0` + Cease `Administrative Shutdown`, OSPF `MaxLinkMetric`, IS-IS Overload, BFD `AdminDown`) without latching SDK `stopping`, closes removed-instance management listeners (`closeRemovedInstanceListeners`), and runs Phase 2 pre-teardown protocol, RIB, `sysrib`, `connected`, and FIB withdrawals (`NO_SUCH_FIB` and missing kernel VRF devices cleared idempotently) so rapid delete-and-recreate reusing the same name or `table` succeeds cleanly.

**Scope gaps:**

- Default-only BGP plugins (`bmp
- ls-export
- epe
- healthcheck
- watchdog`) and non-unicast BGP families (`evpn
- flowspec`) in named instances. L3VPN inter-AS Option A/B/C ASBR and OSPF PE-CE DN-bit. Default-only services (`REST
- bus hub
- as112
- geodns
- dns-resolver` listeners
- l2tp
- BMP receiver
- DHCP
- TFTP`) in named instances. Other outbound clients (`flow-export
- peeringdb
- rir
- update-check
- archive
- address-group
- flowtriq
- container
- mcp oauth`) and DHCP client in named instances. Firewall `flowtable device
- tproxy to-address
- and `firewall irr interface` bindings in named instances
- qos-map` on VPP `cross-connect` VLAN units
- and `stp` on VPP `bridge`.

### Persistent storage

*Complete · Experimental · daemon · 2 tests*

One live `database/` tree holds checksummed keys, credentials, runtime state, and per-config version pointers. Config history is content-addressed: each version's bytes are stored once under their SHA-256, and every read verifies the hash. One process owns writes; read-only inspection remains available. Explicit config files remain authoritative on every explicit-file start. Daemon commits update the file and history through a recoverable publication intent. ZeFS blobs remain explicit offline artifacts and appliance seeds.

### Pipe Output Limiting

*Complete · Experimental · daemon · 2 tests*

`| first N` and `| last N` pipe operators bound output to the first or last N ROWS. They act on rows, so a command whose answer has none refuses them by name rather than truncating a document; otherwise the engine cuts the answer, on every surface. Commands that declare them as overrides (e.g. RIB) get early termination in the handler: `| first N` stops the iterator at N, saving both iteration and serialization cost.

`| last N` keeps a trailing window. JSON output includes a `"pipe"` list that names, in chain order, each operator that selected rows.

### Plugin-Declared Pipe Aliases

*Complete · Experimental · daemon · 6 tests*

A pipe alias names an operator chain, so `show host | cpu` says what `show host | get cpu` says. A plugin names an alias for its own commands in the `pipes` list of its Stage 1 registration, and the engine parses the expansion once at registration. The alias leaves the registry when the plugin stops, so a stopped plugin can start again.

The pipe layer selects and re-sequences and never invents new fields, so a command that offers an alias MUST emit its aggregate fields beside its detail rows. Standard catalog operators such as `summary` cannot be declared as aliases. Instead, a plugin declares an entry with `argument` in place of `expansion` to override the operator in its own handler.

`bgp-rpki` declares a `summary` override (`argument: "none"`) on `show bgp rpki`, so `show bgp rpki | summary` skips serializing `cache-servers` and answers only its seven aggregate counters. A declared pipe operation reaches the handler in the `pipe` list of `execute-command` in the order typed, and the engine applies the rest of the chain to the answer.

`show command help "<name>"` lists the aliases and operations a command answers to in its `pipe-operations` list, with the chain each alias stands for. A declared alias resolves wherever the daemon reads the chain: `ze cli -c`, SSH sessions (`ze ssh` included), a plugin's `dispatch-command`, MCP, REST, and gRPC.

It does NOT resolve in an interactive `ze cli` or for an operational command typed in `ze config edit`, which read the chain in the client process.

### Resolution CLI and Pipes

*Complete · Experimental · daemon · 6 tests*

Offline `ze resolve` tool for DNS, Team Cymru ASN names, PeeringDB prefix counts, and IRR AS-SET expansion, plus daemon `resolve`, `show dns lookup`, and `update resolve rir` commands. Every lookup routes strictly through Ze's own DNS client (never `/etc/resolv.conf` at runtime): offline `ze resolve` reads `system name-server` from standard local `ze.conf` under `--system-name-server` > `ze.system.name-server` / `ZE_SYSTEM_NAME_SERVER` > `ze.conf`, and `ze resolve dns --server` and `ze resolve cymru --dns-server` accept IP addresses only.

No built-in external server is contacted by default: daemon `resolve irr`, `resolve peeringdb`, `resolve cymru`, `| origin`, and `update resolve rir` require explicit configuration (`system irr`, `system peeringdb`, `system asn-lookup zone`, or all five `system rir delegation-source` URLs with `source-address`), and offline `ze resolve irr`, `ze resolve peeringdb`, and `ze resolve cymru` require explicit `--server`, `--url`, and `--zone` flags. The `| resolve` (reverse DNS) and `| origin` (ASN/network lookup via configured `system asn-lookup zone`) pipe operators decorate the fields a command DECLARES to hold an IP address, and are refused by name over a command that declares none; both `| resolve` and `show dns lookup` refuse when no DNS client is registered rather than falling back to the host resolver.

`ze pipe` brings these pipe operators to offline commands: `ze show debug profile | ze pipe match reactor`, `ze show debug profile | ze pipe count`, `ze show debug profile | ze pipe resolve`; standalone input carries no declaration, so there they walk every field whose value parses as an address.

### Self-Documenting System

*Complete · Experimental · daemon · 5 tests*

Runtime introspection of plugins, env vars, RPCs, schemas, commands. Each command declares two help texts: a one-line summary every listing prints verbatim, and a long explanation only that command's own help page prints. Builtins and plugin commands take both texts from the command's YANG node.

The summary comes from `ze:help` and the explanation from `description`. No surface derives one from the other. Inside `ze cli`, Tab reaches both halves. The completion menu lists command names, and the second message line above the prompt carries the summary of the selected command.

Tab with nothing left to complete opens that command's long explanation in its own box. A command argument, an rpc or notification leaf, a config node and an enum value declare the same pair, and every surface that names the node renders both: the CLI JSON help, the site and wiki catalogs, the MCP tool schema, the web admin and config forms, the API and gRPC schemas, the published configuration reference and the completion menu.

A config node several modules declare shows every declaration's summary, joined, because nothing in the schema says which module owns the node.

## Daemon, plugins and diagnostics

### Core Diagnostics

*Complete · Experimental · daemon · 12 tests*

Built-in diagnostic commands replacing ss, dmesg, lsof, dig, nc, traceroute, mtr, ping, tcpdump, and pprof on gokrazy appliances: `show system sockets` (TCP/UDP state), `show system kernel log` (dmesg), `show system goroutines` (dump with singleflight dedup), `show tcp-check` (port probe), `show traceroute` (ICMP path trace with per-hop RTT, IPv4/IPv6), `monitor traceroute` (live mtr-style continuous trace with `| log | resolve` and `| log | origin` enrichment), `monitor ping` (continuous ICMP ping with live stats), `show capture interface` (AF_PACKET live capture with BPF filters, pcap or text output), `show system file-descriptors` (FD counts and limits), `show dns lookup/cache` (DNS resolution, cache listing, selective delete, flush, stats reset), `show system profile` (cpu/heap pprof), `show system memory` (/proc/self/status OS view). `monitor system netlink` streams kernel route/link/address change events as JSON (replaces `ip monitor`).

`show capture raw action start protocol bfd` starts a BFD-only capture. Omit `protocol` to capture all available protocols. The decoded `show capture` command offers BGP and L2TP. At startup Ze logs at debug which capabilities of the daemon set it lacks, and `show doctor` shows them as information; each configured feature that needs one reports its own impact.

See [Production Diagnostics Guide](../../guides/production-diagnostics/index.md).

### Crash Capture

*Complete · Experimental · daemon · 4 tests*

When a panic escapes recovery, Go writes its fatal output to stderr and a pending file in the crash directory. Ze harvests that file on its next start. Ze's own panic handler writes a report with up to 64 recent log entries, version, build date and uptime, and sends a summary to a configured syslog destination.

Crash dir autodetected (`/perm/ze/crash/` on gokrazy, fallback chain for other platforms). CLI: `show crashes`, `show crashes | latest`. Env vars: `ze.crash.dir`, `ze.crash.keep`. **Kernel panics are captured too**: `system crash-dump enabled true` plus an appliance built with `image.crash-dump` reserves a named memory region the kernel writes its own panic message and backtrace into, which a warm reboot does not clear.

Ze harvests the record on the next boot as a `kernel`-kind report in the same directory, under the same retention count, listed by the same `show crashes`. No Ze code runs at the moment of the fault. `show crashes` reports `configured` and `armed` separately, because a reservation is a boot argument: three `ze doctor` checks report the reservation, the record store and the crash directory.

A full memory image is a separate opt-in and is amd64-only. Prometheus: `ze_crashes_artifacts` and `ze_crashes_kernel_capture_armed`, so a fleet can alert on capture being silently unarmed.

### Daemon Drain Before Stop

*Partial · Experimental · daemon · 38 tests · 5 interop*

Daemon-wide pre-stop routing drain inserted between the hub config reload fence (`fenceCommitReloads`) and plugin teardown (`gnmiSrv.Stop()`, `apiServer.Stop()`, `eng.Stop`). Every stop entry point (`SIGTERM`, `SIGINT`, `ze signal stop`, `request shutdown`, `request halt`, and fatal plugin stops) routes through the hub before BGP sends Cease, while `request restart`, `request reboot`, and SSH `restart`/`reboot` enter the same drain with kind `restart` and cause `in-place` or `reboot`.

The plugin server sends one `ze-plugin-callback:drain` RPC in parallel through long-lived per-generation drain callers to every plugin that declared Stage-1 `drain-budget` and `OnDrain`, bounded by a 60 s daemon ceiling counted from stop start (`rpc.DrainCeilingSeconds`) while the SDK runs each handler on a dedicated per-connection drain worker so `show` commands stay responsive; once draining begins, plugin respawns are refused (`RefuseRespawns`). All protocol wait leaves default to `0` so stops stay as fast as before unless configured, and commit verification refuses any wait above the plugin's declared budget.

BGP (`bgp drain-on-shutdown <seconds>`) sets a reactor drain scope and applies RFC 8326 `GRACEFUL_SHUTDOWN` (`65535:0`, plus `LOCAL_PREF 0` toward iBGP peers) at the single wire writer (`Session.writeUpdateBody` via `drainverdict`, with near-maximum `Splitter` isolation on growth) before replaying `bgp-rib`'s `ribOut` (which retains undrained attributes `U`) through hidden `request bgp rib drain-replay` after a `DrainEventsApplied` barrier; reflected paths (RFC 4456 Section 10) and learned routes to route-server clients (RFC 7947 Section 2.2.4) stay untagged, per-peer `send-community` suppression is honoured, and on kind `restart` BGP replies immediately without tagging or Cease to preserve RFC 4724 graceful restart. OSPF (`ospf drain-on-shutdown <seconds>`, replacing `ospf max-metric router-lsa on-shutdown`) originates RFC 6987 `MaxLinkMetric` (`0xffff`) across OSPFv2 and OSPFv3 Router-LSAs and also steers injected prefixes by raising OSPFv2 stub links and OSPFv3 Router-referencing Intra-Area-Prefix-LSA prefixes to `0xffff` and Ze-injected Type-5/Type-7 externals (including defaults, never NSSA-translated foreign Type-7s) to `0xfffffe` (type 2) and `0x7fffff` (type 1) so receivers keep Ze routable as a last resort while preferring alternates; on kind `restart` with the restarter role enabled, OSPF calls `prepareRestart` (reason 1 `in-place`, reason 2 `reboot`) and waits for each queued Grace-LSA to be acknowledged (`LSDB.GraceQueued`, `LSDB.RetransmitPending`, RFC 3623 Section 2.1).

IS-IS (`isis drain-on-shutdown <seconds>`) sets the RFC 3787 overload bit in LSP 0 and raises advertised IP reachability metrics in originated LSPs to `0x7f000000` (wide TLV 135/236) and `63` (narrow TLV 128/130) on both `stop` and `restart`. Every `redistevents.RegisterProtocol` route source declares its stop-drain disposition (`drained by bgp`, `drained by ospf`, `drained by isis`, validated against Stage-1 handlers at startup; `no drain: <reason>` for `bmp`, `static`, `connected`, `kernel`, `as112`, `ipsec`, `l2tp`, and `pppoe`, which drain through BGP/OSPF/IS-IS when redistributed, and for `rsvp-te`, a recorded RFC 5817 gap, and the internal `vrf-leak`).

Direct kernel-route, label, and address installers outside `redistevents` carry explicit dispositions: `ldp` follows the IGP drain (RFC 5443 sync governs bring-up), `vrrp` already sends Priority 0 at teardown (RFC 9568 Section 6.4.3), `static` named-table direct routes drain only when redistributed, `policyroute` installs local policy rules/tables not advertised to peers, `iface/netlink` installs host/subscriber DHCPv4/PPPoE/PPP routes not advertised unless redistributed, and `gtsm` installs local hop-limit host routes. Signals follow a phase table: a signal during the config fence skips the drain, a signal during the drain aborts it cleanly into teardown (still sending BGP Cease), and a later signal forces exit 1; after `request shutdown`, the first OS signal aborts the drain.

External plugins spawn in their own process group, `ze install systemd` generates `TimeoutStopSec=90` (60 s drain ceiling plus 30 s teardown margin) and `KillMode=mixed`, and `ze doctor` flags lower stop timeouts or non-mixed kill modes under `doctor-service-stop`. Known limitations: an admitted commit reload already inside the config fence can run up to its apply budget (up to 600 s) past `TimeoutStopSec` or gokrazy's 100 s supervisor timeout; runtime maintenance drain, undrain, and per-neighbour BGP graceful shutdown knobs are deferred to `plan/post-release/features/spec-runtime-drain-and-undrain.md`; RSVP-TE RFC 5817 graceful shutdown is deferred to `plan/post-release/features/spec-rsvp-te-graceful-shutdown-rfc5817.md`; RFC 8326 Section 4.1 receiver handling and lowering Ze's own Loc-RIB `LOCAL_PREF` (owner-approved deviation on RFC 8326 Section 4) remain out of scope; and a drained OSPF type-1 external steers onto type-1 alternates only (RFC 2328 Section 16.4 step 6).

The same `ze-plugin-callback:drain` (`MethodDrain`) mechanism also serves **instance-scoped pre-teardown drains** during live configuration reloads that delete or `table`-renumber non-default network instances (`DrainInput.NetworkInstances`): `Server.BeginInstanceDrain` filters calls to instance-aware plugins, `drainWorker.admit` runs scoped drains repeatably without latching `stopping`, `default` and surviving instances remain untouched, and a whole-daemon stop preempts any active scoped drain immediately.

**Scope gaps:**

- RFC 8326 Section 4.1 receiver inbound LOCAL_PREF on received GRACEFUL_SHUTDOWN
- RFC 8326 Section 4.3 per-neighbour maintenance drain and runtime undrain (plan/post-release/features/spec-runtime-drain-and-undrain.md)
- RFC 8326 Section 4 owner-approved deviation leaving Ze's own Loc-RIB LOCAL_PREF unchanged on stop drain
- RSVP-TE RFC 5817 graceful shutdown (plan/post-release/features/spec-rsvp-te-graceful-shutdown-rfc5817.md)

### Graceful Listener Migration

*Complete · Experimental · daemon · 1 tests*

Hot reload of listener endpoints (web, LG, REST, gRPC, MCP, SSH, gNMI, Prometheus), including listeners in named network instances. Ze binds a new address before closing the old listener and keeps serving accepted connections. Disabling a service (`enabled false`), deleting its block, or removing a `server` entry closes the removed listeners live and keeps the server alive so re-enabling or rollback reopens them. A handover between services can have a brief gap.

### Granular Debug

*Complete · Experimental · daemon · 1 tests*

Verb-first debug (set/delete/show/clear, matching VyOS syslog-level config) with per-module flag/direction/scope filtering and named profiles. CLI: `ze set debug module <name>` (enable), `ze delete debug module <name>` (disable), `ze set debug module <name> flag <flag>`, `ze set debug module <name> scope direction <dir>`, `ze set debug module <name> level <level>`.

Hierarchical prefixes work (`ze set debug module bgp` covers all bgp.* subsystems). Named profiles: `ze set/delete debug profile name <name>`, `ze show debug profile`, `ze show debug profile | limit name <name>`, `ze set debug active name <name>` (apply). Stored in `debug.zefs` (separate from config).

Each plugin declares its valid flags via the debug YANG registry. Not auto-applied on reboot (safety). `show debug` (YANG-dispatched) queries live daemon state.

### Health Registry

*Partial · Experimental · daemon · 2 tests*

Aggregated component health via `show health` and `/health` HTTP endpoint (503 when any component is down). Registered components: l2tp, report-bus, ipsec, pki, bgp (session-stuck/flap/EOR), fib (sync-failure/orphan/lag), firewall (stale-table/drift audit), iface (error counters), plugins (crash/disabled), vpp (API socket probe), flow-export, configuration (Ze runs an earlier configuration).

A component with nothing to measure has no row: vpp needs its interface backend, ipsec a `vpn` block, l2tp its configuration or a running service, and configuration an earlier configuration in use. The l2tp check reports degraded when L2TP is configured and does not run, or when a listener does not program its sessions into the kernel data plane.

Each check is expected to return within 1 second by contract; the registry recovers panics but does not enforce a timeout.

**Scope gaps:**

- the registry does not enforce the 1 second limit of a check

### Host Inventory

*Complete · Experimental · daemon · 11 tests*

Structured hardware inventory for ISP fleet monitoring: CPU (vendor, topology, hybrid P/E layout, multi-node NUMA nodes and per-CPU NUMA node, SMT siblings excluding self, scaling driver, frequencies, throttle counts), physical NICs (driver, PCI IDs, multi-node NUMA node, link speed, queue counts, firmware, rings), DMI board identity, memory with ECC counters, hwmon thermal sensors and per-CPU throttle, block devices with NVMe firmware (plus the `persistent` object on appliances when `/perm` is mounted or unreadable: `device`, `disk-bytes`, `partition-bytes`, `filesystem-bytes`, `growth`, `growth-error`, and `project-quota`), and kernel release, redacted cmdline (through `redact.KernelCmdline`), microcode, and arch flags. Read-only sysfs and procfs with no daemon required. Single-socket non-SMT hosts omit empty NUMA and SMT fields (`numa-nodes`, `numa-node`, `smt-siblings`). A single `show host | cpu` / `nics` command is served by the daemon when reachable and falls back to the same in-process detection when no daemon is running, with JSON output for pipelines. The host command plugin also registers `request system storage grow` (online GPT and ext4 resize on an appliance) and the `storage-grown` pre-config doctor check (`doctor-storage-not-grown`). The daemon's host trend monitor reads kernel memory through the same detection library and is a separate feature, `show host trend` (features/host-resource-trends.md), so `show host | recursive` does not include it. 

Read-only Linux kernel audit through `show system kernel` (with `| status`, `| summary`, `| runtime`, `| provenance`, `| mitigations`, `| patches`, and `| verification` views) separates live `/proc` and `/sys` runtime facts (release, architecture, ELF GNU build-id, `/proc/config.gz` SHA-256, `redact.KernelCmdline` command line, and dynamic CPU vulnerability mitigations) from root-slot `/etc/ze/kernel-manifest.json` build provenance and running-versus-installed verification checks. Both the daemon RPC and the offline CLI fallback call `host.EvaluateShowSystemKernel`. The `host-kernel-audit` pre-config doctor check warns on malformed appliance manifests (`doctor-host-kernel-manifest-malformed`) and running-versus-manifest discrepancies (`doctor-host-kernel-discrepancy`). It stays silent on verified appliances and externally managed Linux hosts.

### Host Resource Trends

*Partial · Experimental · daemon · 3 tests*

The daemon keeps a short history of host resources and warns when a built-in rule sees one heading for exhaustion, so a slow leak is reported before the box fails. The trend monitor starts with the daemon whether or not telemetry or BGP is configured, samples each rule on its own period into hourly buckets, and judges whether the hourly floor rose for 6 consecutive hours, by at least 1% of total memory, on a line that reaches the limit within 7 days.

A rule confirms after 3 such judgments and raises one warning on the report bus, with the fix `show host trend`, and the warning clears after 3 quiet judgments. The first version has one rule, `kernel-memory`: the kernel memory that cannot be reclaimed (`SUnreclaim` in `/proc/meminfo`), against a limit of that level plus `MemAvailable`.

The operator meets it in `show warnings`, in `show doctor` (the `host-trend-monitor` check, which reports a monitor that is not running or a rule that cannot read its resource, and the `host-trend-kernel-memory` check, which reports the rule's standing warning), and in `show host trend`, which lists every rule with its state, level, limit, observed duration, growth, projected time to exhaustion and warning, each figure absent rather than zero when the rule has none. With no monitor running `show host trend` refuses and says how to restart the daemon; with no daemon reachable it says the daemon is needed.

**Scope gaps:**

- file descriptor
- conntrack and disk rules
- the kernel slab cache names
- the fill pattern
- history kept across a daemon restart
- the host-trend health row
- ze_host_trend metrics

### Memory Lock

*Complete · Experimental · daemon · 1 tests*

The `memlock` plugin locks the running ze executable's file-backed pages with `mlock2(2)` and `MLOCK_ONFAULT`, so the kernel cannot evict the daemon's own text under memory pressure and fault it back from disk. Linux only. The lock is taken in the package `init()`, before `main()`, so every ze process holds it from its first instruction.

The whole mapped size is charged against `RLIMIT_MEMLOCK`, which the generated `ze.service` unit lifts with `LimitMEMLOCK=infinity`; a limit too small for the binary makes the lock fail, and `show plugin list` reports the `memlock` row as `soft-failure` carrying the cause and the remedy. The failure is soft: the daemon serves every session correctly with an unlocked executable.

A `ze doctor` check answers the question the record cannot, before ze runs: it compares `RLIMIT_MEMLOCK` against the size of `/proc/self/exe` and warns under `doctor-memlock-rlimit-low` when the limit cannot hold the executable, staying silent for a process that holds `CAP_IPC_LOCK`.

### Modular Deployment

*Partial · Experimental · daemon · 2 tests*

Config-driven plugin loading: BGP, interfaces, and FIB load only when their config section is present or another loaded plugin needs them. For example, `static` routes with no `fib` section load the FIB writer of the configured data plane. Add or remove subsystems at runtime via config reload (SIGHUP). Required config-root autoload failures fail closed, reload diffs restart same-name plugins when their definition changes, and changed external plugin replacements are pre-started before the old handler is removed.

**Scope gaps:**

- BGP-off plugin functional coverage (plan/post-release/engineering/spec-fixit-bgp-off-plugin-functional.md)
- idempotent deferred reapply at startup (plan/release/fixes/spec-startup-deferred-reapply-idempotency.md)

### Named Service Listeners

*Partial · Experimental · daemon · 3 tests*

Each of web, SSH, MCP, looking glass, telemetry, REST, gRPC, gNMI and the plugin hub models its listen endpoints as a named YANG list. Each entry names a listener. SSH binds its entries together or releases them all. At startup, the looking glass can serve other endpoints when one has a TLS problem.

At config parse time `CollectListeners` refuses two configured endpoints that share an `ip:port` in one network instance, across services, and a dual-stack `::` endpoint beside an IPv4 endpoint on the same port, whose bind could never succeed (`dualStackPair`; a service registered with `RegisterListenerV6Only` binds `::` IPv6-only and is exempt). A plugin whose endpoints are not a `ze:listener` list, such as a container's published ports, adds them through `RegisterListenerContributor`, and an endpoint that covers a port range conflicts with any endpoint on a port inside it.

An entry that omits its address or its port is compared at the YANG default the service binds. A service whose list is empty listens on its default endpoint. `ze config validate`, a commit, a reload and `ze doctor` compare that one too (`CollectListenersWithDefaults`); a daemon start does not, and there the service that cannot bind stays down.

`ServerEndpoint.Listen` brackets an IPv6 host when joining it to its port.

**Scope gaps:**

- parse-time conflict check over a service whose server list is empty
- which listens on its default endpoint

### Netdata-compatible OS Telemetry

*Complete · Experimental · daemon · 2 tests*

Prometheus metrics from /proc and /sys (CPU, memory, network, disk, IPv4/IPv6 protocols, conntrack, PSI, cpuidle, cpufreq, ZFS, btrfs, mdstat, SCTP, IPVS, wireless, etc) named and labeled after Netdata's Prometheus exporter, so dashboards built on Netdata's metric names can read them. No test compares the names or the count against a running Netdata.

Per-collector enable/disable, interval override, and prefix are scoped under `telemetry.prometheus.netdata` so Ze-native metrics keep their `ze_*` names. The Prometheus HTTP service defaults to loopback and can require HTTP Basic Auth. The Prometheus HTTP exporter (the `/metrics` + `/health` listener, telemetry config extraction, basic-auth, and the Netdata OS collectors) is compile-out-able with the `ze_telemetry` build tag: normal and appliance builds include it, while `ze-stripped` and bare `ze_core` builds drop `internal/component/telemetry/exporter` and `internal/component/telemetry/collector` and reject the `telemetry {}` config block as unknown.

Metric COLLECTION (the always-on `internal/core/metrics` registry used by packages across Ze, plus its no-op dummy) stays linked in every build, so a no-telemetry binary still records every `ze_*` counter; it just cannot expose them over HTTP.

### Operational Report Bus

*Partial · Experimental · daemon · 5 tests*

Cross-subsystem `ze show warnings` and `ze show errors` commands with `| limit source <name>` filtering: single place to surface prefix-threshold crossings, stale route data, BGP NOTIFICATIONs sent/received, unexpected session drops, session-stuck/flap/EOR-timeout, route-count-anomaly (>50% drop), FIB sync failures/orphans/programming-lag, firewall stale-table/drift, plugin crashes, interface error counters. State-based warnings + event-based error ring, login banner reads the same source.

**Scope gaps:**

- functional coverage of most named sources
- empty-bus shutdown observation (plan/release/validation/spec-finish-report-bus.md)

### Outbound source-address

*Complete · Experimental · daemon · 32 tests*

Mandatory per-server `source-address` local-IP binding for outbound service connections: RADIUS login (IPv4 only), L2TP auth RADIUS (IPv4 only, listener-aware), TACACS+, RPKI/RTR cache, BMP collector, flow-export (UDP), managed hub TLS client, `system name-server`, LAN `service dns-resolver` forwarders (listener-aware), NTP, remote syslog/crashlog (`ze.log.source-address`), non-`file://` config archive, update-check, MCP OAuth authorization server (listener-aware), `policy address-group` URL feeds, `system irr`, `system peeringdb`, `system rir delegation-source`, `ddos flowtriq`, and `container registry` / `mirror` entries. Every configured server entry requires an explicit IP address or `auto` (and listener-bearing services also accept `listener` or mutually exclusive `source-listener <name>`).

Unspecified `0.0.0.0` and `::` sources are refused as a second spelling of `auto` (BGP `connection local ip` refuses them only with `accept false`, and `create bgp peer` requires `local-address`). On `ze start`, entries with a missing or unusable source stay in the tree closed without exiting.

Shared `source.SourceAddress`, `network.RealDialer`, and `source.DialUDP` apply the bind across TCP/TLS and UDP. LDP keeps its RFC 5036 `transport-address`. See [Outbound Source Address](../../guides/configuration-model/index.md#outbound-source-address).

### Packet Capture and Decode

*Complete · Experimental · daemon · 3 tests*

`show capture raw action start protocol bgp` records up to 4096 bytes of each BGP message in memory, and `show capture raw action dump protocol bgp format pcap` returns a base64-encoded pcap in `bgp-pcap` under `LINKTYPE_RAW` (101) with a synthetic IP and TCP header around each message, so Wireshark dissects the file as BGP. The 19-byte BGP header is rebuilt at the tap, sequence numbers advance per direction, checksums are computed, and IPv6 peers are written in their own family.

A truncated message declares its on-wire length, so a reader shows truncation rather than a malformed packet. Reading back: `ze bgp decode pcap <file>` decodes every BGP message in a capture ze wrote or tcpdump wrote, reassembling each TCP direction first; `ze bgp decode pcap -` and `ze bgp decode -` take a capture and hex lines from standard input.

A hole in the capture is reported and never read across, and a file with no BGP in it exits non-zero naming what it examined. The TCP ports are fabricated as 179 at both ends, because reading the real pair costs two mutexes on the session read path, so a ze-written capture is a readable reconstruction rather than a packet-level record.

A start that names BGP or BFD reports an error if that capture cannot start. With no protocol selected, `started` lists the captures that actually started and can be empty.

### Plugin Setup Results

*Complete · Experimental · daemon · 5 tests*

A plugin can record what its own setup achieved: `succeeded`, `soft-failure`, or `hard-failure`, with the reason an operator acts on. `show plugin list` carries that record in its `outcome` and `reason` columns, in any `ze` process with no daemon running, and lists a plugin that recorded nothing as `unknown` rather than omitting it, so a feature that is absent for an environment reason can say why.

The daemon reads the same registry once, at the first statement of `hub.run`, and refuses to start when a plugin recorded a hard failure, naming every failing plugin rather than the first. A CLI verb never reaches that gate, so the command that reports the fault keeps working on a host where the daemon will not boot.

This is not `show health`, which runs a probe now: this replays an outcome decided once, before `main()`.

### Plugins

*Partial · Experimental · daemon · 18 tests*

Every participant on the message bus (peers, groups, compiled-in plugins, and external programs) registers the messages it sends and receives, and with nothing written that registration is what runs; operators override delivery on the participant in a `bus { }` block or centrally under `bus { endpoint... }` and `bus { participant... }` using `send` (`allow`, `to`, per-message/tag filters) and `receive` (`allow`, `from`, per-message/tag filters). A group's `bus` block reaches every member it produces, dynamic members included, with item-by-item replacement.

`show event delivery` prints every edge with its origin, and `show config running | implied` shows registered defaults beside written configuration. External plugins and ExaBGP scripts can also be pinned to a declared network instance via `bus { endpoint <name> { network-instance <vrf>; external {... } } }` (refused on `internal` endpoints, because built-in routing plugins serve all configured VRFs from one process), while BGP plugin RPCs, callbacks, `DirectBridge` slots, daemon registries, and `/network/instance/*/bgp` shared YANG groupings carry optional `network-instance` scoping, which BGP sessions in named instances use.

External plugins written in Go or any other language can declare their own `-conf`, `-cmd`, and `-api` YANG modules at Stage 1: `ze start` reads declared external plugins before the full config parse, joins and publishes their modules once for the daemon's life (fixed until `ze` restarts), validates and delivers their config sections on start and commit, and exposes their commands with YANG help, completion, argument checking, pipes, shell routing, and MCP/REST/gRPC parameters; offline commands start declared external programs in query mode (`ze.plugin.mode=declare`, never their run loop) to join and validate their Stage 1 schemas and bus declarations. RIB, route server (with reactor-native RS fast path, dynamic peers, RS-client, community filtering), graceful restart, RPKI (ASPA policy enforcement), healthcheck, community filters, composable in-process `policy { statement }` rules with inline `prefix` matching, pure-data `prefix-list`, `as-path-list`, `as-path-length`, `community-match`, and `reject-asn` conditions plus in-process `set`/`del`/`increment`/`decrement` attribute operations (local-preference, MED, AIGP, origin, next-hop, AS-path prepend, standard/large/extended community add/remove, and import-only MULTI_EXIT_DISC removal per RFC 4271 Section 5.1.4), external filter plugins in any language over the versioned, batched `filter-update` contract, which sends a filter only the fields it declared, per-address-family filters (remove an AFI/SAFI from an UPDATE on import or export -- e.g. a FlowSpec route reflector that never advertises `ipv4/flow` back to edge peers via `export remove ipv4/flow` -- or tear down the session on a received family; applies to forwarded *and* originated/injected routes), ingress community hygiene on the community filter (RFC 7454 Section 11 own-Global-Administrator scrub with a function keep-list, the RFC 8195 Section 3.2 relation-to-origin tag driven by the RFC 9234 role, and the RFC 7999 propagation guard), remove-private-AS policy action, AIGP (RFC 7311), BMP (RFC 7854), interface monitoring, cross-protocol redistribute (egress; routes injected by a redistribute source replay to a BGP peer that establishes after the injection, via a re-emit-on-peer-up request), FlowSpec-to-firewall bridge.

BMP Loc-RIB and some redistribution claims remain explicitly scoped by readiness review. <!-- source: internal/plugins/redistribute/replay.go -- late-join replay-on-peer-up (ReplayRequest -> producer re-emit -> targeted inject) -->

**Scope gaps:**

- BMP Loc-RIB
- redistribution claims scoped by readiness review

### Protocol Event Capture and Replay

*Complete · Experimental · daemon · 1 tests*

Per-peer, opt-in JSONL capture of a BGP session's inbound protocol events, and a replay harness that feeds a capture back through the same read path. Capture tees the COMPLETE wire message at both read paths (standard and coalesced) before RFC 7606 enforcement and before coalescing, so a malformed UPDATE is recorded exactly as the peer sent it and a coalesced batch is recorded as the separate messages it arrived as.

Config operations applied while a capture runs are recorded with their transaction id, with secret-bearing values redacted. Off by default: the tee costs one nil comparison and no allocation per received message. Each file is capped at `capture { maximum-size }` megabytes exactly (1-1024, default 100); at the cap it rotates once to `<file>.1` or stops, per `capture { on-limit }`, so a peer uses at most twice the cap on disk.

Writer backpressure sheds events rather than blocking the read loop, counts them in `ze_bgp_capture_dropped_events_total`, and writes the gap into the stream. `ze doctor` reports a capture directory the daemon cannot write. Replay: `le test replay <file>` drives `Session.ReadAndProcess` over a stub connection and an injected clock and reports the FSM transitions, the prefixes announced and withdrawn, and any NOTIFICATION the session sent.

### Runtime Diagnostics

*Complete · Experimental · daemon · 1 tests*

Production debugging via CLI and MCP: `show l2tp observer | limit id <sid>` (per-session event ring, optionally qualified by tunnel ID and listener), `show l2tp observer` (ring summary), `show l2tp cqm | limit login <login>` (per-login echo RTT/loss buckets), `show l2tp echo | limit login <login>` (current echo state), `show l2tp reliable | limit id <tid>` (reliable transport Ns/Nr/cwnd), `show traffic control` (TC qdisc/class state), `show metrics pool` (BGP attribute pool occupancy and dedup rates), `show system subsystem list` (real plugin state). All auto-exposed as MCP tools for AI-assisted troubleshooting.

### Storage SMART Management

*Complete · Experimental · daemon · 1 tests*

YANG-modeled SMART disk health: auto-enable on detected ATA/NVMe devices, periodic health polling with three-tier temperature alerting (informational warning, rate-of-change warning, critical error) via report bus, scheduled self-tests (short daily, extended weekly with day-of-week constraint), in-progress detection (skips duplicate tests), live status via `show storage smart` (per-device health, temperature, power-on hours, error count, NVMe percent-used/available-spare, self-test schedule). Pure ioctl (no smartctl binary, gokrazy-safe).

Config reload updates intervals live. `ze doctor` verifies SMART accessibility when enabled.

### System Readiness (`ze doctor`)

*Complete · Experimental · daemon · 20 tests*

The BGP configuration checks report incomplete peers, stale prefix limits and missing policy. The daemon also reports live BGP problems such as held peers, failed listeners and suppressed routes. A held-peer finding names each affected peer and the editor command that repairs its configuration.

Offline pre-start checks: runtime platform detection (gokrazy, systemd, container, plain-linux, darwin) with capability probing (read-only root, /perm, systemd, gokrazy socket, reboot, persistent storage), config syntax, YANG validation, TLS certs (missing/expired/invalid), VPP socket, kernel modules, interface existence/state, SSH host key, listener conflicts, plugin binaries, storage integrity, dangling config references, disk space (<5% free), DNS resolver reachability, clock skew (>5 min vs NTP), VPP version (Linux), VPP hugepage reservation (Linux, global and per-NUMA-node), VPP NUMA alignment (`doctor-vpp-numa-alignment`), VPP worker SMT sibling isolation (`doctor-vpp-smt-siblings`), and VPP DPDK queue bounds (`doctor-vpp-dpdk-queues-unreadable` on unreadable kernel/unbound NICs, silent on `vfio-pci`; startup skips logged under `doctor-vpp-dpdk-queues-skipped`; `config-semantics` aligns `HostVerdict` refusals under `config-host-backend`). Platform-aware checks: gokrazy /perm writability, container read-only root, missing Ze-managed clock synchronization, platform-mismatched DNS paths, and Linux machine-id presence. Config-delivery audit: `doctor-config-root-unclaimed` names a configured subtree that commits and reaches no plugin and no hub handler, with `doctor-config-claims-unavailable` when the claim set cannot be read. Other codes added since: `doctor-tls-reference` (a `certificate` name the PKI store does not hold), `doctor-pki-ca-root-missing` and `doctor-pki-ca-root-expiry` (the local certificate authority root absent, or within 90 days of expiry), `doctor-bgp-capture-directory` (a capture directory the daemon cannot write), `doctor-iface-ra-forwarding` (a unit advertising while its device has IPv6 forwarding off), and `doctor-vpp-lcp-plugin` (`vpp.lcp` on while the running VPP loads no `linux_cp_plugin.so`; a failed probe degrades to a warning rather than an error). Kernel capability gate: a subsystem registers the kernel feature it needs, a predicate that reads the config tree, and a native probe (netlink socket or procfs, never an external binary). When the configuration uses the subsystem and the kernel lacks a required feature, `ze doctor` reports it at error severity, `ze` REFUSES to start with the same message and exit 1, `ze config validate` fails, and a reload is refused with the running configuration still serving. An optional capability with a documented fallback produces a warning describing the loss. An inconclusive or denied probe also warns and allows Ze to start. There is no operator override. Enrolled capabilities include MPLS (`CONFIG_MPLS_ROUTING`, from the kernel FIB plugin), IPsec (`CONFIG_XFRM_USER`, from the IKE engine), nftables and firewall flowtables (`CONFIG_NF_TABLES`, `CONFIG_NFT_FLOW_OFFLOAD`), traffic-control ingress policers/qdiscs/classifiers, flow sampling, interface mirroring, flow-export conntrack, and all ten conntrack helpers. Each enrolment declares its `ModuleSource` (`SourceModules`, `SourceBuiltIn`, or `SourceZeKernelOnly`). On vendor Linux kernels (releases not ending in `kernelrelease.Suffix`, `"-ze"`), `internal/component/kernelcap/loader` loads missing modules via the host's configured `modprobe` before `Refuse` runs (also reachable offline via `ze kernel module load`), while Ze's `-ze` kernel executes zero external binaries. The `kernel-module-loader` post-config doctor check reports kernel identity, distribution family, modprobe path, and per-module readiness (`loaded`, `built-in`, `loadable`, `not-shipped`) without executing any binary. An empty `vpn { ipsec { } }` block installs no Security Association, so it gates nothing, warns about no kernel module and binds no IKE listener: one predicate answers for all three. Ze WRITES `net.mpls.platform_labels` before it programs its first label, because a label space of 0 is a dead configuration ze can repair rather than report. `| json` output with stable diagnostic codes and `ze show diagnostic <code>` for remediation. Each finding may carry a `fix`, the command that repairs it, drawn on its own line after the message and carried as the `fix` key in JSON. Checks of live daemon state register in the `runtime` phase and run only in the daemon, through `show doctor`: the local `ze doctor` first asks the running daemon for its `show doctor` answer over SSH, and when no daemon answers it runs its own checks and adds a `doctor-runtime-not-checked` warning naming why and the command that gets the daemon's answer. The `recent-events` runtime check reports the report bus's recent error events and any active warnings that another check has not reported, as warning rows, so a transient problem appears in `show doctor` without making the box read not ready.

### Tech-Support Bundle (`ze request support archive`)

*Complete · Experimental · daemon · 4 tests*

`ze request support archive` collects 20 static modules covering the version, doctor findings, host and platform, configuration, crashes, disk, interfaces, routes, neighbors, environment, sysctls, runtime, kernel log, sockets, kernel modules, conntrack, file descriptors, DNS and firewall. Seven core modules collect process state such as recent logs and health checks.

A running plugin server adds the event ring, plugin state and reload history. Use `ze request support archive --list-modules` to see the available modules. Locally, `--module` and `--exclude` select modules, `--since` narrows time-based logs, and `--reason` records why you collected the archive.

By default Ze redacts secrets from the configuration. The local `--sensitive` flag includes them. The gzip-compressed tar file contains `manifest.json` and a JSON file for each successfully collected module. The manifest records collection errors. Locally Ze prints the archive path, or, with `| json` typed after the command, the manifest.

Through the daemon, the manifest gives the `archive-key` to read with `show data cat | limit key <key>`. The built-in modules do not collect SMART disk health.

### Third-Party Credits

*Complete · Experimental · daemon · 4 tests*

`ze thanks` lists every third-party work compiled into the binary that answers, with the version it carries, its licence, its copyright holder, why Ze uses it and where its source is; `ze thanks licence` prints the licence texts the binary carries as one document, narrowed to one work by its `name` pipe operation. The daemon serves both as `show thanks list` and `show thanks licence`. A module is listed when the binary's build information links it, Go itself in every binary at the Go version it was built with, and any other work when the feature carrying it is compiled in; a linked module with no record is listed as `not recorded` and the command exits non-zero.

## BGP

### AIGP (RFC 7311)

*Partial · Experimental · protocol · 1 tests*

Accumulated IGP Metric path attribute: wire encoding and decoding, receive validation, structured JSON exposure with RFC 4271 attribute flags, per-session enablement (internal sessions on, external sessions off unless configured), configured origination, next-hop-self accumulation, and best-path selection after LOCAL_PREF and before AS_PATH (RFC 7311 Section 4.1). AIGP is an attribute, not a capability, so `capability { aigp }` is refused. Next-hop-self source-cost propagation is not yet established end to end, and automatic origination is not enabled.

**Scope gaps:**

- next-hop-self source-cost propagation end to end
- automatic origination

### API Commands

*Complete · Experimental · daemon · 3 tests*

Peer management, route updates, RIB operations, event subscription

### ASN to Regional Internet Registry

*Complete · Experimental · daemon · 3 tests*

`ze resolve rir <asn>` and `show resolve rir <asn>` answer which registry holds an AS number, and that registry's whois host. Both read a delegation table the binary ships as embedded data, so the answer needs no network, no daemon and no file on disk. `update resolve rir` refreshes that table from the five registry delegation files into the managed store under `meta/rir/delegation`, and the stored copy answers whenever its generation date is later than the shipped seed's, so an upgrade carrying fresher data takes over on its own.

The refresh is all or nothing: a registry that does not answer, a file the parser refuses, and a run that read no ASN record each store nothing and leave the previous table answering. An AS number in no delegated range and a table that cannot be read stay two distinct answers on every path.

Ze contacts no registry that the configuration does not name: `update resolve rir` needs a `url` and a `source-address` for each of the five under `system/rir`, and a mirror is HTTPS or plain HTTP from the host itself. The stored table names the URLs that run read in its `Source:` lines.

`./le data asn-delegation update` rewrites the shipped table through the same fetch.

### BGP Protocol

*Partial · Experimental · protocol · 40 tests · 16 interop*

`bgp-rib` carries ordinary BGP transit between peers, and needs no `bus` block for
it. A peer whose `bus` block narrows the messages must keep those that `bgp-rib`
needs. Ze advertises the selected learned route to each destination
whose export policy accepts it. On a new session or a route refresh, Ze sends
the current exportable selection. [Ordinary transit configuration](../../guides/route-reflection/index.md#without-route-reflection)

`bgp peer <address> timer delay-open <seconds>` holds the local OPEN until the
remote OPEN arrives or the configured 1–240 second timer expires. Zero disables
the wait. Strict BFD keeps the handshake bounded while waiting for BFD Up.
Ze also holds its OPEN while an import filter still lacks the data to judge the
peer's routes, such as an IRR prefix list, whatever `delay-open` says.
An incoming connection validates its role without changing an incumbent's
learned relationship; selection publishes its retained OPEN pair before peer-up.

Ze refuses a commit that removes from every interface of its network instance an
address that a peer or a group names as its local or link-local address, or an aggregate as its next hop. The
refusal names the peer, the address, the interface or the VRRP group that had it, and
the fix.

A peer whose configured local address is on no interface waits and makes no connection.
`show bgp peer` gives the reason `address-wait`, and the peer starts by itself when the
address is there. An Established session that loses its address without a commit
continues until TCP fails or the hold time ends. Peers with `connection local ip auto`
and members of a dynamic group do not wait.
[A peer whose local address is absent](../../guides/bgp-peering/index.md#a-peer-whose-local-address-is-absent)

Ze answers a connection that it refuses with the NOTIFICATION Cease / Connection
Rejected before the close. It sends none while it stops, or when a session took the
connection and could not use it.
[What a refused neighbor reads](../../guides/bgp-peering/index.md#what-a-refused-neighbor-reads)

`bgp aggregate <prefix>` makes `bgp-rib` synthesize one IPv4 or IPv6
aggregate route while selected routes more specific than the prefix exist,
following RFC 4271 Section 9.2.2.2, install it in the Loc-RIB as a discard route, and announce
it to the peers outside the contributing ASes.
Routes whose MULTI_EXIT_DISC differs are not aggregated: the aggregate is
suppressed and a warning names the prefix. ORIGIN is the worst of the
contributors (INCOMPLETE, then EGP, then IGP). When the contributors'
NEXT_HOPs differ, `next-hop` names the local address to use, and the
aggregate is suppressed when that address is not local; without it Ze picks a local session or interface address of
the family.

The aggregate is originated from the local AS (`bgp session asn local`)
whatever contributes to it, the consistent brief aggregation of RFC 9774
Section 5.2. Its AS_PATH is empty before Ze adds the local AS for an external
peer, so one ROA for the prefix and that AS covers it. `brief-origin-as <asn>`
names another origin: the AS_PATH is then the leading AS_SEQUENCE the
contributors share, cut after the right-most instance of that AS, and the
aggregate is suppressed with a warning when that sequence does not hold it. A
configuration with no local AS and no `brief-origin-as` is refused, and so is one
that leaves `aggregator` true, its default, without a local AS and a `router-id`.
The AS_PATH never holds an AS_SET, and ATOMIC_AGGREGATE is set
when a contributor carries it or when AS numbers were left out. The
contributors' AGGREGATOR attributes are discarded, and Ze attaches its own
(local AS and router ID) unless `aggregator false`. The aggregate carries none
of the contributors' standard, extended or large communities. Unit tests cover the
synthesis, the origin AS, the discard route and the peers it is sent to. The
interop scenario `bgp-aggregate-withheld-from-contributor-frr` configures an
aggregate between two FRR routers; it is written and has not been run yet. No
functional test configures aggregation.

On this router the aggregate is a discard route (RFC 9774 Section 6.3). A packet
that a more specific route covers is forwarded by that route, and any other
packet inside the prefix is dropped while the aggregate is the selected route.
It is selected over every route BGP learned for exactly that prefix. A static,
connected or IGP route for exactly that prefix wins at the default distances, and
then forwards. `show rib` marks the discard with `forwarding-action` `blackhole`.
The NEXT_HOP peers are told is the one above, and the discard is never announced.

A more specific route does not contribute when its next hop is reachable only
through a route the discard would hide, such as the default route.

Ze does not announce the aggregate to an AS that contributed to it (RFC 9774
Section 6.2). Those are every AS in the AS_PATH of a contributing route, and the
AS of the external peer the route came from. A peer whose AS starts contributing
later has the aggregate withdrawn, and one whose AS stops contributing is sent
it. An internal peer never counts as a contributing AS. A peer with
`rib from disable` is not sent the aggregate.
A peer the aggregate is kept from is not sent a route Ze learned for exactly that
prefix either, while the aggregate exists. A peer that could not be sent the
aggregate keeps such a learned route. The aggregate is sent to it again after 30
seconds when the sending failed, and after a change of its export policy when that
peer could not take the route. The MED goes to internal peers only.
Two entries that name one prefix, such as `10.0.0.0/8` and `10.1.0.0/8`, are
refused. The more specific routes are not
suppressed for anyone.

23 address families, 15 capabilities, 15 path attributes. `bgp update-delay max-delay <seconds>` holds the first advertisement of a speaker that has just started until every configured peer has sent its End-of-RIB marker (a peer without Graceful Restart, or with the Restart State bit set, is not waited for), until an optional `establish-wait` expires, or until `max-delay` expires, so a neighbor receives one settled route set instead of an initial set followed by corrections. `show bgp update-delay` reports whether the speaker is holding and what it waits for. When `max-delay` is not written, a first start does not hold, and a start after BGP ran with Graceful Restart before holds for at most 120 seconds. `max-delay 0` never holds. After such a restart `establish-wait` does not end the hold. Each network instance has its own `update-delay` and its own hold, and one that a reload removes and adds again goes on with the rest of it. Ze does not wait for a neighbor that `shutdown` keeps down, or for one that a reload removes. For as long as an instance holds, `bgp-rib` also defers best-path selection there per address family, as RFC 4724 Section 4.1 requires of a restarting speaker: a family is selected once every configured peer has negotiated and each one that advertised Graceful Restart without the Restart State bit has sent its End-of-RIB for that family, or once the hold reaches its limit. A peer without the capability, or with the Restart State bit set, is not waited for. The whole BGP subsystem is compile-out-able with the `ze_bgp` build tag. The default feature list includes it, while bare `ze_core` builds drop `internal/component/bgp` entirely -- engine, wire codec, RIB, and every BGP plugin -- plus `flowspec-firewall`, which translates BGP-delivered flowspec routes and is meaningless without it. Both composition roots are gated (the generated `all_ze_bgp.go`, and the `package main` root, which splits into `cmd/ze/dispatch_bgp.go` for the CLI registration under `ze_core && ze_bgp` and `cmd/ze/infra_bgp.go` for the always-on seams, which needs no `ze_core`), and a `bgp {}` config block is rejected as an unknown field rather than silently ignored. A BGP-less daemon still runs OSPF, IS-IS, static routes, the FIB, and flow export. It has no MRT recording, because the MRT plugin is under the same tag. The route-action vocabulary, the BGP message-type codes, and the best-path-change event contract those consumers share live in always-on `internal/core/bgp/*` leaves, and the places always-on code used to call into the engine are inversion-of-control seams the engine fills from its own `init()`. `internal/component/config/infra` carries five of them: `ze config dump/diff/validate` resolution, BGP peer validation, missing-policy reporting, the peer summary, and the graceful-restart marker. `le chaos run` and `le perf` drive an in-process reactor and force `ze_bgp` on. Within a `ze_bgp` build the BMP monitoring plugin (RFC 7854/8671/9069) is independently compile-out-able with the `ze_bmp` build tag: it is a dependent gate. BMP imports the engine, so `all_ze_bmp.go` is generated with `//go:build ze_bgp && ze_bmp`, and a `ze_bmp`-without-`ze_bgp` build links neither BMP nor the engine.

**Scope gaps:**

- RFC 4271 MinRouteAdvertisementIntervalTimer (gap rows RFC4271-9.2.1.1-2 and RFC4271-9.2.1.1-3)
- RFC 4271 gap rows RFC4271-8.2.2-47 and RFC4271-9.2.2.2-9
- RFC 4271 rows RFC4271-5.1.6-1 RFC4271-6.2-3 RFC4271-9.2-2 and RFC4271-9.2-3 the ledger marks partial

### Dynamic peer groups

*Complete · Experimental · daemon · 6 tests · 2 interop*

A group whose `connection/remote/ip` is `dynamic` accepts a session from any address inside its `range` list and opens its own listening socket, so a configuration naming no static peer still accepts members. Each accepted connection becomes one peer that inherits the group's whole resolved settings, its families, its `bus` block and its per-peer plugin config. Overlapping ranges resolve by longest prefix match. `max-peers` bounds the group (1..100000, default 1000). 

An address belongs to a single peer or to a group, never to both. A configuration where a single peer's address is inside a group's range is refused by `ze config validate`, a commit and a reload, and `ze start` stops with the refusal. `create bgp peer` refuses an address a running group accepts.

### Egress attribute conformance (RFC 4271 Section 5)

*Complete · Experimental · protocol · 9 tests · 8 interop*

Each rule is enforced at one site and applies on every rail that writes an UPDATE (announce, forward, route server): LOCAL_PREF is never sent on an external session (5.1.5); a received MULTI_EXIT_DISC is not relayed to another neighboring AS (5.1.4), with the route-server client exempt per RFC 7947 Section 2.2.3; a selected MULTI_EXIT_DISC is preserved against raw post-selection egress removal on internal readvertisement (9.1.2.2) without synthesizing MED or overriding an explicit egress Set; no peer is sent its own address as NEXT_HOP (5.1.3); the Partial bit is set on an unrecognized transitive optional attribute (Sections 5 and 9); withdrawals are applied before announces (4.3); a relayed withdrawal creates no attribute (4.3 and 6.3); and attributes are inserted by ascending type code with MP_UNREACH first. The final session writer also clears the four unused low-order bits of every Attribute Flags octet (4.3) and drops a repeated LARGE_COMMUNITY value whichever producer added it (RFC 8092 Section 3), on the raw rail too.

### ExaBGP Compatibility

*Complete · Experimental · daemon · 8 tests*

Automatic config migration and plugin bridge, including bus-endpoint peer inspection (`show neighbor` in ExaBGP 5.0.15 API 4 profile and `peer show` in ExaBGP 6.0 API 6 JSON, scoped by canonical per-peer bus authorization with a non-secret configuration allowlist; proven end-to-end by `test/plugin/exabgp-bridge-show-neighbor.ci`). The bridge plugin and the `ze exabgp` command, which carries `ze exabgp migrate`, are compile-out-able with the `ze_exabgp` build tag (default-on in `ZE_FEATURES`), which requires `ze_bgp`: a build with `ze_exabgp` and without `ze_bgp` carries no ExaBGP code.

### IRR BGP Import Filtering

*Complete · Stub-backed · daemon · 13 tests*

`bgp-filter-irr` gives each BGP session the import prefix-list of its own IRR AS-SET and rejects received prefixes outside it. The AS-SET is the peer's, else its group's, else the one PeeringDB registers, else the prefixes registered to the AS itself. `bgp-filter-irr:AS-CUSTOMER` names one in the filter.

Two sessions of one AS can enforce two AS-SETs, and the members of a dynamic group are filtered too. A peer starts once its lists are stored, and its row in `show bgp peer` says what it waits for. It fetches nothing: the `irr` plugin fetches, schedules (`system irr refresh-interval`) and stores every list, and the filter reads the stored copies, so a restart enforces the lists it enforced before with no IRR query.

Ze contacts no built-in whois or PeeringDB server: `system irr server` and `system irr source-address` must be written when any BGP or firewall IRR filter is configured (and `system peeringdb url` and `system peeringdb source-address` when a filter resolves a bare AS number); tab completion offers the known IRRd whois servers (`whois.radb.net`, `rr.ntt.net`, `rr.arin.net`) and the PeeringDB URL (`https://www.peeringdb.com`) with comments. At startup, an absent server or source leaves every stored list enforced without contacting any external service and reports the `set` lines under `doctor-service-not-started`.

Includes status, prefix inspection and dry-run checks; `update irr` and `clear irr` refresh and remove the stored lists.

### IXP Route Server Dynamic Peers

*Partial · Experimental · protocol · 3 tests*

Route server (`bgp-rs`) supports dynamic peers for IXP deployments. Peers connect dynamically and inherit the settings of a peer group template, `rs-client true` included. Control communities on a route choose the clients that receive it. Route-server client peers (`rs-client true`) retain ingress-denied UPDATEs in `bgp-adj-rib-in` marked import-filtered on the `update-filtered` rail while omitting them from Loc-RIB, forwarding, and replay (RFC 7947 Section 2.1).

**Scope gaps:**

- Dynamic-peer journal rows of 2026-08-12 and 2026-08-13 remain open

### MRT Dump

*Complete · Experimental · daemon · 2 tests*

RFC 6396 daemon-side MRT recording with three independent streams (updates, all messages, periodic TABLE_DUMP_V2 RIB snapshots). YANG config, per-peer and direction filtering, extended timestamps, add-path aware, on-demand CLI dump, asynchronous writes that drop a record and log a warning if the queue is full, strftime file rotation.

Analysis tools: show, routes, aspath, inject, replay, convert (pcap/json), statistics, filter. The reader derives each record's AS width from the record type rather than from one file-wide guess, decodes the RFC 8050 add-path TABLE_DUMP_V2 and BGP4MP subtypes, and REPORTS what it could not decode instead of printing it as fact: a record that fails to parse renders `[unparseable: <tag>] <err>`, and every analysis subcommand ends with `warning: N malformed MRT record(s) skipped or partially decoded; results are incomplete`.

The daemon MRT plugin is a BGP plugin gated under `ze_bgp`, with no build tag of its own: every MRT stream is BGP data and its TABLE_DUMP_V2 snapshot is filled only by `bgp-rib`, so `ze-stripped` and every build without `ze_bgp` drop `internal/plugins/mrt` and its config schema, and the `internal/mrt` format library plus the shared `internal/core/bgp/msgtype` leaf drop by dead-code elimination with the engine. In a BGP build the RIB dump always finds `bgp-rib`: it is auto-loaded by the same `bgp` config root that starts BGP.

Its reactor bridges reach the engine through a plugin-registry seam so the always-on hub never imports the plugin.

### Path Identifier regeneration (RFC 7911)

*Complete · Experimental · protocol · 1 tests · 1 interop*

Ze generates its own Path Identifier for every route it re-advertises rather than relaying the one the source chose. The identifier is keyed on the ingress path, and how much of the path the key holds follows what the SOURCE framed. A source that negotiated no ADD-PATH names a path by its prefix alone, so ze holds one identifier for that source's whole session and releases it when the peer is removed.

A source that negotiated ADD-PATH names a path by (prefix, identifier), so ze holds one entry per family, received identifier and prefix, and frees it once it has relayed that pair's withdraw. Either way the same path always gets the same value, and two route-server clients that happened to pick the same identifier no longer collide at a third.

A received identifier of 0 is a value and not an absence: RFC 7911 Section 3 makes it legal, and a source that negotiated no ADD-PATH sends every path under it. The table tracks every identifier currently assigned, so a wrapped counter cannot hand a live path's identifier to a second path.

### PATHS-LIMIT (draft-abraitis-idr-addpath-paths-limit-04)

*Complete · Experimental · protocol · 5 tests · 3 interop*

Receiver-requested ADD-PATH limit per family and prefix. Ze enforces the peer's negotiated limit across batches on each destination connection, including route-server fast-path forwarding. When a better path arrives for a route already at the peer's limit, Ze asks the bgp-rib plugin's election which paths rank first, withdraws the demoted path, then announces the better one; without the RIB the first admitted paths keep their slots and a warning names the cause.

Replacements remain permitted, withdrawals free slots, and a new connection resets the count. Local `capability { add-path { limit { receive N; } } }` advertises a receive limit, with per-family overrides, and Ze enforces it on received paths: an excess path is dropped, the rest of its UPDATE installs, and each refusal is counted.

See [ADD-PATH and PATHS-LIMIT](../../guides/add-path/index.md).

### Prefix-limit counting mode

*Complete · Experimental · daemon · 4 tests*

Per-family `prefix { count offered | installed; }`, default `offered`. `offered` counts announcement events off the wire; `installed` counts the set of prefixes the family currently holds, so a peer that re-announces the same prefix does not walk toward its limit.

### RFC 1997 well-known community suppression

*Complete · Experimental · protocol · 3 tests · 1 interop*

NO_EXPORT, NO_ADVERTISE and NO_EXPORT_SUBCONFED are honored on egress automatically, for every route received from a peer: on both forward rails, and when Ze sends a long-lived stale route again. There is no configuration and no switch. The scan reads the route as the import chain left it, before the export chain runs.

An export policy that strips NO_EXPORT therefore does not permit the advertisement, but an import policy that strips it does. For a destination that the gate refuses, the announcement becomes a withdrawal, so a route already advertised is taken back. A destination that was never sent the route is sent nothing.

### RFC 7999 BLACKHOLE

*Complete · Experimental · protocol · 8 tests · 2 interop*

Per-session honoring of the BLACKHOLE community, off by default. The peer names the community it uses (`blackhole communities`, the well-known 65535:666 or its own) and the prefixes it is authorized to blackhole within (`blackhole prefixes`); RFC 7999 Section 3.3 states both conditions, so a peer with a community and no covering prefix blackholes nothing.

A honored route becomes a discard route directly: a Linux FIB blackhole, or a VPP drop on the VPP backend, with no next-hop to allocate and no static route to pre-create. The same list governs the send side, which is RFC 7999 Section 3.1's requirement that the two networks agree before the community is advertised: `send bgp <sel> blackhole` and `send bgp <sel> unicast <prefix> community 65535:666` reach only the sessions that agreed, and a session that named its own value alone is left out rather than sent the prefix untagged.

A relayed route carrying BLACKHOLE follows the same agreement: it reaches an eBGP neighbor only when that session agreed, iBGP sessions and route-server clients are not refused, and a reload that removes the agreement withdraws the route from that neighbor. The leaves are augmented at the bgp, group and peer levels.

### RFC 9774 AS_SET and AS_CONFED_SET deprecation

*Complete · Experimental · protocol · 3 tests · 1 interop*

Ze withdraws routes containing an AS_SET or AS_CONFED_SET on normal send paths, and by default withdraws them on receipt. A received UPDATE whose AS_PATH or AS4_PATH holds either segment type is treat-as-withdraw (RFC 7606), whatever the AS width, so the route is never installed and a route the peer announced earlier is withdrawn.

The one exception is a peer whose `session as-set` the operator set to `accept` (the default is `withdraw`), the operator configuration RFC 9774 Section 3 allows; `ze exabgp migrate` writes it for an ExaBGP neighbor configured `as-set accept`. On send, every UPDATE a producer hands the session (relay, API, configured static route, plugin) is checked in the one writer: when any AS_PATH or AS4_PATH occurrence holds a set, the UPDATE is written as the withdrawal of its prefixes instead, logged as a rate-limited warning naming the peer and the route count, and counted on `ze_bgp_as_set_withdrawn_total`.

Two sources are exempt from that check: the `send bgp <peer> raw` test instrument, which writes operator bytes as given, and a route that a `ze exabgp plugin` process originates, once the daemon has verified that process. A route aggregate (`bgp aggregate <prefix>`) carries no AS_SET either, and its origin AS does not change with its contributors, the consistent brief aggregation RFC 9774 Section 5.2 asks for.

By default the origin is the local AS and the AS_PATH holds none of the contributors' ASes. `brief-origin-as <asn>` names another origin, and the AS_PATH is then the contributors' common leading AS_SEQUENCE cut after the right-most instance of that AS. A configuration with no local AS and no `brief-origin-as` is refused.

The aggregate is not announced to an AS that contributed to it (Section 6.2). On this router it is a discard route while it is the selected route, so a packet it covers and no more specific route covers is dropped (Section 6.3).

### RPKI ASPA Policy Enforcement

*Complete · Stub-backed · protocol · 7 tests*

ASPA path verification (draft-ietf-sidrops-aspa-verification-28) with configurable policy enforcement: `rpki/aspa/action/invalid` supports `reject`, `log-only`, `accept`. ASPA records use the RTR v2 format from draft-ietf-sidrops-8210bis-27.

### RPKI Per-Peer Action

*Partial · Experimental · protocol · 5 tests · 2 interop*

Origin (`invalid`/`not-found`) and ASPA (`invalid`/`unknown`) validation actions are settable globally and per-peer/per-group (`peer > group > global`, resolved per leaf), while cache servers and ASPA enable stay global. `rpki { blackhole-exempt true; }` exempts a session's agreed blackhole routes from origin validation, at the peer and group levels; setting it on a session that names no blackhole community logs that it has no effect rather than passing silently.

`show bgp rpki | status` reports the effective global and per-peer resolved actions, and separates two states an operator could not otherwise see: `sessions-synced` counts the caches that have completed a sync, and `synced` is false while `running` is true when none has. The RTR client separates the RFC 8210 Section 6 Refresh Interval from the Retry Interval, so a cache that answered and a cache that failed are not polled on one timer.

A VRP change re-validates the routes already installed rather than only the ones that arrive next, per RFC 6811 Section 4, and the ASPA cache does the same for path verification.

**Scope gaps:**

- RFC 8210 gap row in standards/rfc/short/rfc8210.md
- invalid routes accepted under state policy (plan/release/fixes/spec-rpki-invalid-accepted-and-state-policy.md)

### Typed-family NLRI discard (RFC 7606 Section 5.4)

*Partial · Experimental · protocol · 10 tests · 3 interop*

Answered per family by the plugin that owns it, because Section 5.4 leaves the ruling to the family's own document. EVPN, MCAST-VPN and MUP discard an unrecognized route type. BGP-LS does not: an unrecognized NLRI type is its common case, and RFC 9552 Section 5.2 requires those to be preserved and propagated rather than treated as an error, so only that NLRI is reported unparsed and decoding continues.

MUP also answers a third verdict: a malformed route of a type it implements, such as a Type 1 Session Transformed route whose mandatory fields overrun its declared Length, is treated as withdrawn (draft-ietf-bess-mup-safi Section 3.1.3.1), so an earlier generation of that route is withdrawn and the withdrawal relayed, while one Ze cannot key is discarded. Both Direct Segment Discovery (Section 3.3.6) and Interwork Segment Discovery (Section 3.3.3) routes are checked through an UPDATE-level check registered beside MUP's recognizer: either route type announced with no Prefix-SID attribute (including when RFC 8669 Section 4 discards Prefix-SID on an EBGP peer without `accept-srv6-prefix-sid true`) is treated as withdrawn, and a DSD `MP_REACH_NLRI` next hop (Section 3.3.6) or an ISD NLRI Address field (Section 3.3.3, ignoring the `MP_REACH_NLRI` next hop) that disagrees with the IS-IS SRv6 locator originator is treated as withdrawn with `doctor-bgp-mup-locator-mismatch`, while an unresolved locator keeps the route unverified and warns with `doctor-bgp-mup-locator-unresolved`.

**Scope gaps:**

- draft-ietf-bess-mup-safi remaining MUST gaps (25 rows in standards/rfc/short/draft-ietf-bess-mup-safi.md
- including Section 3.1.3.1/3.1.4.1/3.1.5 TLV validation rules)

## BGP Monitoring Protocol (BMP)

### BMP Delivery (RFC 7854)

*Partial · Experimental · protocol · 12 tests · 3 interop*

Each collector session owns a bounded FIFO transmit queue, drained by its own goroutine off the producer's, so a slow collector never blocks the BGP path. The bound is 256 MiB of queued-but-unwritten bytes per session, sized to absorb a full Loc-RIB dump (about 1M IPv4 best paths at roughly 120 bytes of Route Monitoring each is about 120 MB).

A message that would take the queue over the bound resets the session, because RFC 7854 has no back-pressure signal. The byte bound is NOT the defense against a wedged collector: one that stops reading entirely is caught seconds earlier by the per-write deadline.

It bites for the other shape, a collector that keeps reading but steadily slower than Ze produces, where every write succeeds and the backlog is what grows. A Loc-RIB dump closes every family it owes, including one with nothing to send, only after `bgp-rib` emits `bgp-rib/replay-complete` behind the last dumped batch; if `bgp-rib` stops answering past the 30-second idle deadline, Ze resets the collector session without sending End-of-RIB.

**Scope gaps:**

- RFC 7854 obligations the ledger marks Partial

## OSPF (v2 and v3)

### OSPF

*Partial · Experimental · protocol · 16 tests · 9 interop*

Native OSPF engine with one `ospf` config root for OSPFv2 IPv4 and OSPFv3 IPv6 (`address-family ipv6`): raw protocol 89 transports, interface and neighbor state machines, LSDB flooding/aging, intra-area SPF, ABR summary origination, inter-area route calculation with area ranges, ASBR external origination and redistribution, OSPFv3 Link-LSAs and Intra-Area-Prefix-LSAs, stub / totally-stubby / NSSA areas (RFC 3101: Type 7/NSSA origination, Highest-Router-ID translator election with a `stability-interval` grace so a transient flap opens no Type 5 gap, Type 7 to Type 5 translation, §2.5 preference; Section 2.4's border-router default is originated into every directly attached NSSA with no operator gate, in BOTH address families, as a P-clear Type 7 into a regular NSSA (the OSPFv3 NSSA-LSA `0x2007`, whose P-bit rides in the prefix options) and a Type 3 at `default-cost` into a no-summary one (`::/0` as an Inter-Area-Prefix-LSA for OSPFv3), which leaves `default-originate` meaning only an internal router's P-set Type 7 default, itself conditional on a usable non-zero forwarding address and inert in a no-summary NSSA per §1.3; a border router refuses a received Type 7 default whose P-bit is clear and every Type 7 default while it suppresses summary import, and an internal router installs both), virtual links through a transit area (RFC 2328 §15 / RFC 5340 §4.2: config-validated transit-area/ABR/self rules, transit-area-SPF-computed cost, backbone Router-LSA virtual record + transit-area V-bit, §16.3 transit pass, routed transport), the RFC 5250 opaque-LSA carrier with RFC 3630/5392 Traffic Engineering and the RFC 7770 Router Information LSA (OSPFv2 Opaque type 4, OSPFv3 function code 12, informational capability bits, a consumer-neutral TLV hook), the RFC 7684 Extended Prefix/Link Opaque LSAs (Opaque type 7/8, prefix/link attribute containers with a generic sub-TLV registration hook for Segment Routing), Graceful Restart (RFC 3623 IPv4 + RFC 5187 IPv6, one shared restarter + helper control plane: the IPv4 Grace-LSA rides the opaque carrier as Opaque type 3, the IPv6 Grace-LSA is a native link-scope LS type 0x000B, non-stop forwarding via the RTPROT_ZE FIB retention, an NVS restart fact, and a family-neutral `graceful-restart` config), Segment Routing over the MPLS data plane (RFC 8665 IPv4 + RFC 8666 IPv6, one shared control plane: SRGB/SRLB label ranges, the multi-range index-to-label arithmetic, the NP/E/M push/swap/PHP truth table, node Prefix-SIDs and SRLB-allocated Adjacency-SIDs, install through the shared `mpls-fib` bus as the third producer alongside LDP and RSVP-TE; the IPv4 family rides RFC 7770/7684 opaque LSAs and the IPv6 family the RFC 8362 Extended LSAs), LFA / TI-LFA fast reroute (RFC 5286: per-neighbour SPFs and the strict loop-free / node-protecting / downstream inequalities select a pre-computed backup next-hop per primary, with a TI-LFA post-convergence Segment-Routing repair list where no directly-connected LFA exists, the §6.3 multi-area suppression rules, carried to the FIB writer through a generic carry-through field on `locrib.Path`, with a gap on Linux: the kernel route holds the primary path only, so the backup is not used on a primary link failure, while `fib-vpp` installs it; IPv4 carries SR repair labels, OSPFv3 gets base-LFA next-hop selection through the address-family seam), per-interface OSPFv2 authentication with key chains and replay protection, OSPFv3 RFC 4552 manual-keyed IPsec with per-interface `PolicyRoleOSPFCatchAll` final `DISCARD` policies beneath the protocol 89 `PROTECT` entries, ECMP, and FIB install through the shared Loc-RIB -> sysrib -> fibkernel path. `show ospf` exposes process, neighbor, interface, database (including opaque, te-database, and router-information views), route, SPF, and border-router views, and prefixing any command with `network instance <name>` (`show network instance <name> ospf...`, `show network instance <name> rib ospf`, `clear network instance <name> ospf...`, `request network instance <name> ospf graceful-restart`) operates strictly on that named network instance.

On Linux with the kernel data plane, a single VRF-aware `ospf` process serves both top-level `ospf` and any `network { instance <name> { ospf {... } } }` blocks with isolated OSPFv2/OSPFv3 engines, derived Router IDs, Loc-RIB tables, redistribution (`filter export`), single-hop BFD sessions, Graceful Restart storage keys, `vrffollow` VRF-device recovery, and `network_instance`-labeled Prometheus metrics, while refusing default-only extensions (`segment-routing`, TI-LFA, opaque consumers, TE, RI, `ldp-sync`, and OSPFv3 `ipsec`) inside named instances. The OSPF plugin is compile-out-able with the `ze_ospf` build tag: the default-on feature set includes it in normal and appliance builds, while `ze-stripped` and bare `ze_core` builds drop `internal/plugins/ospf` (engine, codec, transport, v3, cli, schema) from both composition roots and reject the `ospf {}` config block as unknown.

**Scope gaps:**

- RFC 3101 NSSA single ABR default producer and its interop scenarios (plan/post-release/features/spec-ospf-nssa-single-abr-producer.md)
- RFC 2328 and RFC 5340 obligations the ledger marks Partial

## IS-IS

### IS-IS

*Partial · Experimental · protocol · 11 tests · 7 interop*

Native IS-IS link-state IGP (ISO/IEC 10589, RFC 1195/5305/5301/5303/5308) running directly over Layer 2: L1+L2 levels, broadcast + point-to-point circuits with DIS election and pseudo-nodes, adjacency FSM, link-state database with flooding (CSNP/PSNP sync), SPF, and FIB install via the shared Loc-RIB. Authentication (RFC 5304 HMAC-MD5, RFC 5310 generic crypto / HMAC-SHA, and cleartext) is configured as named `key-chains` with `$9$`-encoded secrets: per-interface chains authenticate Hellos (IIH), per-level chains (area key L1 / domain key L2) authenticate LSPs and CSNP/PSNP; the Authentication TLV is emitted first, LSP digests zero the Authentication Value + Checksum + Remaining Lifetime before signing (Fletcher checksum computed after), purges are authenticated, key rotation is hitless via send/accept lifetimes, and every digest compare is constant-time.

Auth-failure rejections increment `ze_isis_auth_failures_total{level,interface,network_instance}`. Redistribution meshes IS-IS with other protocols in both directions through the protocol-agnostic redistribute framework: a single source `isis` exports SPF routes (`redistribute { destination bgp { import isis } }`), and an `isis` consumer imports connected/static/BGP prefixes into IS-IS LSPs as Extended IP Reachability (TLV 135, `redistribute { destination isis { import connected; import static; import bgp; } }`), while enabled and passive interface prefixes are also advertised.

TLV 135 carries no external bit (RFC 5305 sec 4), and the up/down bit is set only on a down-level leak (RFC 2966). Redistribution counters are `ze_isis_redist_injected_total{source,afi,network_instance}`, `ze_isis_redist_withdrawn_total{source,afi,network_instance}`, `ze_isis_redist_inject_failures_total{source,network_instance}`, and `ze_isis_lsp_reoriginations_total{level,network_instance}`.

Dual-stack IPv6 (RFC 5308) runs over the same instance under single-topology: per-interface `address-family ipv6-unicast` advertises NLPID 0x8E (TLV 129), carries the link-local address in the Hello (TLV 232) and non-link-local addresses in the LSP, originates IPv6 prefixes as IPv6 Reachability (TLV 236, link-local prefixes excluded per RFC 5308 sec 2), runs IPv6 route extraction over the shared SPF tree (a TLV 236 metric above MAX_V6_PATH_METRIC 0xFE000000 is ignored), and installs IPv6 routes via the same Loc-RIB path (`show rib isis | limit family ipv6/unicast`). IPv6 redistribution works both ways under the single `isis` source with an `afi=ipv6` counter label.

Non-congruent IPv4/IPv6 topologies are not supported, because RFC 5120 Multi-Topology is not implemented. On Linux with the kernel data plane, a single `isis` plugin process also serves named network instances (`network { instance <name> { isis {... } } }`), isolating engines, LSDBs, routing tables, per-instance `filter export` chains, redistribution consumers and sources, `vrffollow` device recovery, doctor checks, `show`/`clear network instance <name> isis` and `show network instance <name> rib isis` commands, and the `network_instance` label across all 31 `ze_isis_*` Prometheus series, while keeping SRv6 `locator-origin` and BGP-LS export in the default instance only.

LSDB operations: every `show isis database` row carries an `own` boolean, so an operator sees at a glance which LSPs this node originated. A received claim on one of this node's own LSP IDs, a purge included, is never overwritten: the node raises its origination sequence floor above the claimed number, re-originates, and floods, which is ISO/IEC 10589 clause 7.3.16.4 c) deferring to clause 7.3.16.1.

The dynamic hostname is refused at config time outside 7-bit ASCII, and bounded per label and in total, per RFC 5301 Section 3 and RFC 2181 Section 11, so an unencodable value fails the commit rather than the wire. Live adjacency, flooding, SPF, dual-stack, and FRR interop run as QEMU integration / interop tests.

The IS-IS plugin is compile-out-able with the `ze_isis` build tag: the default-on feature set includes it in normal and appliance builds, while `ze-stripped` and bare `ze_core` builds drop `internal/plugins/isis` (engine, codec, transport, cli, schema) from both composition roots and reject the `isis {}` config block as unknown.

**Scope gaps:**

- non-congruent IPv4 and IPv6 topologies (RFC 5120 Multi-Topology)
- SPF and LSP timers (plan/post-release/features/spec-isis-spf-lsp-timers.md)

## MPLS (LDP and RSVP-TE)

### MPLS / LDP / RSVP-TE

*Partial · Experimental · protocol · 15 tests*

Kernel MPLS forwarding: BGP labeled-unicast routes programmed into the Linux MPLS FIB (label push via netlink lwtunnel), 20-bit label / 16-deep stack validation, `net.mpls.platform_labels` + per-interface `mpls { enabled }` (`net.mpls.conf.<iface>.input`) sysctls, `ze doctor` kernel-module check, `ze_fibkernel_mpls_*` metrics, `show mpls forwarding` (reads the kernel AF_MPLS table, or MPLS table 0 of VPP under `interface backend vpp`). LDP (RFC 5036): UDP multicast discovery, TCP session FSM, label information base.

RSVP-TE (RFC 3209/2205): control plane over raw IP (protocol 46) -- PATH/RESV signaling for ingress/transit/egress, ERO-based explicit routing, per-interface bandwidth admission control with PathErr on oversubscription, soft-state refresh, PathTear teardown, and make-before-break reroute (SE style). Fast Reroute (RFC 4090): facility backup -- a tunnel `fast-reroute` request adds FAST_REROUTE/SESSION_ATTRIBUTE protection flags to PATH; a transit Point of Local Repair arms a configured `bypass`, and on a link failure redirects the LSP onto it with a 2-label stack (the bypass label over the protected label), sends a PathErr Notify (code 25/3) toward the head-end without tearing the LSP down, and the head-end re-optimizes make-before-break; node protection merges at the next-next hop using RRO label recording.

Dataplane: RSVP-TE/LDP emit push/swap/pop forwarding entries on the `mpls-fib` event bus and `fib-kernel` programs them (IP route + label for push, AF_MPLS routes for swap/pop, including the 2-label facility-backup stack), keeping `fib-kernel` the single kernel-FIB owner. ze-to-ze FRR is covered by the in-memory fabric interop. Cross-vendor RSVP-TE interop runs against freeRouter, built by `test/interop-rsvpte/Dockerfile.freertr`, in the Docker suite `./le test integration interop-rsvpte`: a Ze transit expands a loose ERO hop, forwards a strict hop and refuses an outside strict hop with PathErr 24/2, and freeRouter parses and relays the PATH, PathErr, ResvErr and ResvTear Ze originates to another Ze node. freeRouter does not enforce strict hops itself, so the strict scenarios prove it relays what Ze sends, not that it agrees on strict-hop validation.

`TestRSVPFreeRouterInterop` (freeRouter ingress, Ze egress) is a manual guest procedure in the [RSVP-TE guide](../../guides/rsvp-te/index.md) with no recorded pass. LDP and RSVP-TE are independently compile-out-able with the `ze_ldp` and `ze_rsvpte` build tags (default-on in `ZE_FEATURES`; dropped from `ze-stripped` / bare `ze_core`, with their `ldp {}` / `rsvp-te {}` config blocks rejected as unknown); the MPLS operational surface (`show mpls forwarding` and the `show mpls` command schema, `internal/component/mpls` + `internal/plugins/mpls-cmd`) is compile-out-able with `ze_mpls`, while kernel MPLS forwarding itself (`fib/kernel`) stays always-on.

**Scope gaps:**

- labels of BGP labeled-unicast routes with equal-cost paths
- a next hop several routers away
- or Ze as the next hop (plan/release/fixes/spec-bgp-labeled-unicast-labels.md)
- RSVP message validation (plan/post-release/features/spec-rsvp-message-validation.md)
- RFC 4090 one-to-one backup (plan/post-release/features/spec-mpls-9-rsvp-te-one-to-one-backup.md)
- RFC 2205 gap rows in standards/rfc/short/rfc2205.md
- interop with RSVP-TE implementations other than freeRouter

## BFD and VRRP

### BFD Liveness Detection

*Partial · Experimental · protocol · 14 tests · 12 interop*

RFC 5880 Bidirectional Forwarding Detection plugin: pinned single-hop (UDP 3784) and multi-hop (UDP 4784) sessions, profile-driven timer bundles, GTSM enforcement (IP_TTL=255 outbound / IP_RECVTTL ingress gate), multi-hop min-TTL floor, RFC 5880 §6.8.7 TX jitter (0-25%, clamped to [10%, 25%) when detect-multiplier=1), SO_BINDTODEVICE for single-hop interface and multi-VRF binding, static next-hop BFD opt-in across the default instance and named network instances, BGP peer opt-in across the default instance and named network instances with RFC 9384 Cease subcode 10 teardown, BFD strict mode (draft-ietf-idr-bgp-bfd-strict-mode: capability 74 negotiated in OPEN, the BFD session opened before the BGP FSM starts, the BGP session held in OpenSent or, with DelayOpen, Connect/Active until BFD is Up, or AdminDown on either side, the BfdHoldTimer for a negotiated hold time of zero, and FSM events 30 to 35), `show bfd` (narrowed by `| limit address <peer>`, viewed through `| status` or `| summary`) and `show bfd profile` commands, `ze_bfd_*` Prometheus metrics, RFC 5880 §6.7 Simple Password and keyed SHA1/MD5 authentication (including meticulous variants and persisted keyed sequence numbers), and single-hop RFC 5880 §6.4 Echo send, reflection and RTT measurement. Compile-out-able with the `ze_bfd` build tag (default-on in `ZE_FEATURES`): a stripped build drops the engine, session, transport, auth, command surface, and client `bfd` schema augments (`bfd/client/{bgp,ospf,static}/yang`), rejecting `bfd {}` and client `bfd` blocks at parse while naming `ze_bfd`; the nil-able client seam (`bfd/api`, with the `bfd/packet` State/Diag types) stays always-on so BGP, OSPF, and static route monitors run without BFD.

**Scope gaps:**

- RFC 5880 and RFC 5881 obligations the ledger marks Partial

### VRRP

*Partial · Experimental · protocol · 15 tests · 2 interop*

First-hop redundancy on interface units: RFC 9568 VRRPv3 for IPv4 and IPv6 (the default) with RFC 3768 VRRPv2 available per group via `version 2` (IPv4 only, kernel backend). Groups are named by the operator and carry a mandatory `vrid`, configured under the unit's family container so the group sits next to the addresses it backs: `interface { ethernet lan { mac { match 00:00:5e:00:53:01; } unit 0 { ipv4 { vrrp { group uplink { vrid 10; virtual-address [ 192.0.2.1 ]; } } } } } }`.

On the kernel backend (`interface backend kernel`), each group gets its own macvlan device carrying the RFC virtual MAC (`00:00:5e:00:01:{vrid}` for IPv4, `00:00:5e:00:02:{vrid}` for IPv6), so failover moves the L2 address and not just the L3 one, and hosts need no ARP re-resolution. Adverts run over IP protocol 112 to 224.0.0.18 / ff02::12 with GTSM TTL/hop-limit 255 enforced on transmit and receive; a Master transition emits gratuitous ARP (IPv4) and unsolicited Neighbor Advertisements (IPv6).

The address owner is detected from the unit's configured addresses and runs at priority 255 per RFC 9568 Section 5.2.4; `accept-mode`, `preempt`, `preempt-delay-seconds`, `priority` and `track` are per group. On the VPP data plane (`interface backend vpp`, compiled under `ze_vrrp && ze_vpp`), `internal/plugins/vrrp/vpp` registers into `internal/plugins/vrrp`'s backend seam and drives VPP's native `vrrp_plugin.so` for VRRPv3 on `ethernet`, `bond`, and `dummy` interfaces (including VLAN units), emitting `VrrpVrEvent` state transitions/metrics and serving live `show vrrp` / `| statistics` readback from `VrrpVrDump`, while failing closed on `veth`, `version 2`, IPv4 `checksum rfc9568` (since VPP `vrrp_adv_csum` computes RFC 5798 pseudo-header checksums and therefore requires `checksum rfc5798-compatible`), `preempt-delay-seconds > 0`, and `!ze_vpp` builds.

`accept-mode` is enforced on both data planes. On kernel, `track` names interfaces whose failure subtracts a `priority-decrement` from the advertised priority, and on VPP `VrrpVrTrackIfAddDel` programs tracked interfaces natively (requiring an address of the group's family on the tracked VPP interface per `vrrp_intf_ip_up`).

Cross-leaf and backend rules are enforced by an in-process verifier shared with `ze doctor` (`doctor-vrrp-config-invalid`, `doctor-vrrp-raw-socket`, `doctor-vpp-vrrp-plugin`), so a commit and a doctor run can never disagree. Operational surface: `show vrrp`, `show vrrp | limit name <iface>`, `show vrrp | statistics`, `clear vrrp statistics all`, plus `ze_vrrp_state{device,group,vrid,family}` and `ze_vrrp_transitions_total` for Prometheus.

RFC 3768 authentication is not implemented by design (RFC 9568 Section 9 removed it as providing no real security). Virtual-MAC ownership of the virtual IP is enforced on the kernel dataplane via private macvlans and `arp_ignore`/`arp_filter`/`rp_filter` sysctls, and in VPP natively by `vrrp_plugin.so`.

Experimental: the wire format is asserted against golden frames in QEMU, interoperability is proven against keepalived 2.3.1 (kernel), and native VPP v26.06 `vrrp_plugin.so` binary APIs, wire RFC 5798 checksums, and tracked priority failover are proven in live deployment tests (`TestVPPVRRPDeployment`). Groups start, change and stop when Ze has accepted the commit, a group follows its network card with no commit, and `ze doctor` names a group that waits (`doctor-vrrp-group-waiting`).

One commit moves a group between the kernel and VPP (`TestVRRPMovesToVPPInOneCommit`, `TestVRRPFollowsTheCardBackToLinux`). The VRRP plugin is compile-out-able with the `ze_vrrp` build tag and its VPP backend with `ze_vrrp && ze_vpp`: the default-on feature set includes them in normal and appliance builds, while `ze-stripped` and bare `ze_core` builds drop `internal/plugins/vrrp` (and `!ze_vpp` builds drop `internal/plugins/vrrp/vpp`), rejecting the `vrrp {}` block or `interface backend vpp` cleanly.

**Scope gaps:**

- owner ARP RFC defects (plan/post-release/features/spec-vrrp-owner-arp-rfc-defects.md)
- RFC 9568 obligations the ledger marks Partial

## Interfaces and forwarding (kernel)

### Connected Routes

*Complete · Experimental · daemon · 2 tests*

Redistribute directly connected interface prefixes into BGP via `redistribute { destination bgp { import connected } }`. Subscribes to interface address events; emits RouteChangeBatch on address add/remove. Reference-counted: multiple addresses on the same prefix emit one announcement, withdrawn only when the last address is removed.

IPv4 and IPv6. The prefix is also a path in the shared Loc-RIB, so `rib { distance { connected N } }` ranks it against BGP, OSPF, IS-IS and static for the same prefix, and it makes a next-hop covered only by an interface prefix resolvable. Ze still programs no kernel route for it: the protocol declares that the OS installs its entries, so a connected winner WITHDRAWS the route Ze had programmed rather than adding a second one beside the kernel's own.

### Connection Tracking Management

*Complete · Experimental · daemon*

Declarative conntrack configuration under `system { conntrack {} }`. Conntrack helpers (ALGs) assigned only when listed: each `module` (amanda, ftp, h323, irc, netbios-ns, pptp, sane, sip, snmp, tftp) gets a `ct helper` object per kernel helper and transport in a Ze-owned table shared by helpers for the same address families, assigned by destination port in prerouting and output at priority -5, in an `inet` table for a helper the kernel registers for both families and an `ip` table for an IPv4-only one; an empty list assigns nothing.

Ze's kernel builds every helper in; on a distribution kernel the module is loaded with modprobe. `show system conntrack` lists the assigned helpers. User-friendly config for table sizing (table-size, hash-size, expect-max), per-protocol timeouts (TCP, UDP, ICMP, ICMPv6, GRE, SCTP, DCCP), TCP behavior flags (be-liberal, loose, max-retrans, ignore-invalid-rst), and global flags (accounting, timestamp, checksum, log-invalid).

All sysctl values routed through the sysctl plugin for three-layer precedence. Dual-setting prevention rejects keys in `sysctl {}` that conntrack manages. On gokrazy (modules built-in), module loading is skipped gracefully. CLI: `show system conntrack`. Telemetry: configured-max gauge alongside existing per-CPU counters.

### Control-Plane Policing (CoPP)

*Complete · Experimental · daemon · 4 tests*

CoPP protects configured BGP TCP ports (default 179) with an nftables input chain. Established or related connections pass. Trusted sources bypass the limiter. New connections from configured BGP neighbors share an optional rate and burst limit, with excess traffic dropped by default or accepted when configured.

Other sources are dropped on protected TCP ports. The chain accepts traffic to other ports. Doctor check verifies the CoPP input chain is active when configured. Compile-out-able with the `ze_copp` build tag: default-on in `ZE_FEATURES`, dropped from `ze-stripped` / bare `ze_core` builds, with its config block rejected as unknown.

### FIB Dummy Backend

*Complete · Experimental · daemon · 14 tests*

`fib { dummy { } }` loads the `fib-dummy` plugin.
The plugin declares `ProgramsFIB` and `NoDataPlaneChoice` with no `DataPlane`.
Its YANG container carries no leaf.

Because `fib dummy` is the operator's FIB choice, Ze adds no data-plane writer beside it.
Ze commits it under either `interface backend kernel` or `interface backend vpp`.
Ze refuses it beside any other `ProgramsFIB` plugin (config block, bus endpoint, or `--plugin`) under `doctor-dataplane-mismatch`.

`fib-dummy` subscribes to `(system-rib, best-change)` and requests a system RIB replay at startup.
It holds each selected route in memory keyed by `(table, prefix)`, with the main table as `254`.
It counts installs, replaces, removals, and invalid changes, and writes no route to any forwarding table.

`show fib dummy` answers a table with `table`, `prefix`, `protocol`, `route-type`, `next-hop`, `interface`, `paths`, and `programmed` (`no`).
`show fib dummy | counters` answers `forwarding` (`none`), `routes-held`, `installs`, `replaces`, `removals`, `invalid-changes`, `label-entries-refused`, and `since`.

`fib-dummy` subscribes to `(mpls-fib, entry)` and requests a targeted label replay at startup.
It refuses every addressed label batch so LDP, RSVP-TE, OSPF Segment Routing, and BGP EPE never advertise unforwarded labels.
Each label source reports that refusal under `doctor-fib-mpls-no-writer`.

The plugin exports `ze_fibdummy_routes_held`, `ze_fibdummy_route_installs_total`, `ze_fibdummy_route_replaces_total`, `ze_fibdummy_route_removals_total`, and `ze_fibdummy_label_entries_refused_total`.
It registers no `PreservesForwardingState` answer, so BGP Graceful Restart leaves its Forwarding State bit clear, except for a family under `graceful-restart forwarding-state-always`.
`ze doctor` reports `doctor-fib-dummy-holds-routes` (warning with a `NeedsDataPlane` producer, info otherwise).
Runtime raises `doctor-fib-dummy-invalid-change` once for an invalid prefix and once for a route that names no table.

This contract covers routes selected by the system RIB only.
Named-table static routes, policy routing, the IPsec tunnel-source guard, and interface addresses write forwarding state by their own paths and stay untouched.
If you replace a running `fib kernel` writer whose `flush-on-stop` is `false`, its kernel routes stay installed until you commit `fib kernel flush-on-stop true` first or flush them manually.

### Firewall

*Complete · Experimental · daemon · 40 tests · 2 interop*

Packet filter and NAT via the nftables backend on Linux. The abstract model's match types are the `Match` implementations in `internal/component/firewall/model.go`: source/destination address, destination-local (in `ip`, `ip6`, and `inet` tables, kernel backend only), FIB route-type matching (`fib { lookup source-address|destination-address; type [... ]; invert...; }`, kernel backend only, with `local`/`unicast`/`broadcast`/`multicast`/`anycast` across `ip`/`ip6`/`inet` and `blackhole`/`unreachable`/`prohibit` on IPv6 only), socket-transparent (existing local `IP_TRANSPARENT` socket, kernel backend only), port ranges, protocol, input/output interface with wildcard prefix (including interfaces enslaved to named network instances, lowered post-L3MDEV on Linux via `meta sdifname` and positive-guard twin rules without `iifkind !=` so kindless NICs and `lo` match with single-increment counters), `input-network-instance` / `output-network-instance` (matching `default` or configured network instances across base and reachable regular chains), connection state, marks, DSCP, ICMP type, ICMPv6 type, TCP flags (`<flags>`, `<flags>/<mask>`, and `none/<mask>` on both `kernel` and `vpp` backends), named sets (including `external` kernel sets preserved across unrelated reloads and rollbacks with live `show firewall group` readback, kernel backend only), IPv4 TTL and IPv6 hop limit below a threshold, the TCP port and destination quoted inside an ICMP error, ARP operation and sender address, and ND target address, plus three predicates no config can write: link-layer unicast (VRRP), a route into an IPsec transform (the IKE tunnel-source guard) and the kind of the input device, such as `vrf`.

Its action and modifier types are the `Action` implementations: accept, drop, reject, jump/goto/return, SNAT/DNAT with address ranges, masquerade, redirect, tproxy (transparent interception to a local `IP_TRANSPARENT` socket on prerouting filter chains, kernel backend only), notrack, flow offload, conntrack helper assignment (built by `system conntrack module`, not by a `firewall { }` term), VRF conntrack-zone assignment (`SetCtZone`, built automatically into reserved `table inet ze_vrf_conntrack` under owner `vrf-conntrack` whenever named network instances exist on `kernel`—even without `firewall {}` or `system conntrack {}`—setting `ct original zone set <tableID>` in `prerouting` and `output` raw `-300` while keeping reply tuples in zone `0` beside an empty `inet` `postrouting` NAT chain so overlapping RFC1918 VRFs stay isolated and cross-instance `next-table` / `policy route` return flows work seamlessly), set mark/connmark/DSCP/TCP-MSS, TCP-MSS clamped to the route MTU (`tcp-mss-clamp-to-pmtu`, forward, output and postrouting chains only), add-to-group, counter, log, rate limit. The `lan-services` topology scenario proves `tcp-mss` and `masquerade` on a CPE converted from VyOS, and `road-warrior` proves masquerade of WireGuard client traffic.

NAT exclude rules emit a Return verdict to skip translation. Global-options container maps keyword toggles (all-ping, broadcast-ping, syn-cookies, source-validation, etc.) to kernel sysctls via the sysctl plugin's default layer; explicit sysctl settings always override.

IRR-based prefix-list filtering: `source-asn`, `source-as-set`, `destination-asn`, `destination-as-set` leaves in when-block resolve ASN/AS-SET references to nftables interval sets from the lists the `irr` plugin fetches and stores (`firewall-irr` plugin, which fetches nothing), so a restart programs the stored lists with no IRR query. Per-interface source validation: bind an AS-SET to a customer-facing interface via `irr { interface <name> { source-as-set <AS-SET>; } }` to drop ingress traffic with source addresses not in the IRR-resolved prefix set (BCP 38).

An IRR answer carrying no prefixes never replaces stored ones: the `irr` plugin keeps the last known good list, `show firewall irr` reports the entry as `stale` with the age of the data, `ze doctor` reports it, and `clear irr asn|as-set` is the only path that removes prefixes. A binding with no prefixes produces no table at all, so an empty answer cannot leave an interface dropping everything.

Sourced policy address groups: firewall terms reference URL- and DNS-sourced `policy address-group` definitions as `@<name>` on `source-address` and `destination-address`. The `address-group` edge plugin fetches HTTP/HTTPS prefix lists (with conditional `ETag`/`Last-Modified` revalidation, 64 MiB decompressed body cap, and 500,000 raw prefixes per family bound) and resolves DNS names through the hub resolver on per-(name, family) TTL clocks (clamped by `ttl-floor`, 64 addresses per name and family, authoritative NXDOMAIN emptying only that name while SERVFAIL/REFUSED/transport errors retain the last good answer), stores raw datasets and bounded change history in `statestore` (`meta/address-group/*`), and emits `address-group:dataset-stored`.

The firewall reads those stored datasets under a read-only grant, lowers interval sets directly (including interval-level complement for `invert yes`), follows refreshes without a commit in both internal and forked modes, refuses commits naming unpopulated sourced groups, holds back unpopulated tables on cold start or clear under `doctor-firewall-sourced-group-pending`, and exposes `show firewall applied-destinations` for container port checks. `show firewall ruleset` displays DNS provenance beside each address through the `address-group` show enricher without adding a field to the shared set model.

Component reactor wires into ze's engine lifecycle: Apply on boot and reload, rollback on failure. `ze_` prefix on all kernel tables. Every backend Apply is bounded by a deadline: 10s by default, clamped to 1s..60s (`ze.firewall.nft.netlink-timeout`, ceiling `firewall.MaxBackendDeadline`).

The bound is load-bearing rather than cosmetic, because `ApplyAll` holds one process-wide reconcile lock across `Backend.Apply`, so an unbounded kernel call would stall every firewall owner (copp, policy-routes, ddos-local, the firewall engine) and not just one. A wedged reconcile is counted, never hidden: `ze_firewall_apply_timeout_total`, and `ze_firewall_apply_duration_seconds{result}` with `ok`, `timeout`, `error` and `panic`.

### FlowSpec-to-Firewall Bridge

*Partial · Experimental · daemon · 6 tests · 1 interop*

`flowspec-firewall` plugin converts BGP FlowSpec rules into rules of a dedicated `ze_flowspec` firewall table, which is an nftables table on the kernel firewall backend.

**Scope gaps:**

- RFC 8955 and RFC 8956 predicates the ledger marks Partial

### Interfaces

*Complete · Experimental · daemon · 27 tests · 8 interop*

The PPPoE client answers access-network LCP renegotiation on the existing session.
Standalone tests cover repeated authentication, IPCP and complete result
notifications. The interface consumer reapplies changed MTU, local/peer addresses
and the default route; consumer tests cover reapplication and failure handling.
Target-kernel proof and wholesale interoperability proof remain outstanding.

The PPPoE client asks IPCP for the access network's DNS servers (RFC 1877
Primary and Secondary DNS), adopts the unicast values the access concentrator
Naks back, and keeps the session up when it Rejects them. The learned servers
become the session's resolver record, replaced when a renegotiation changes
them and withdrawn when the session ends, and `show interface pppoe-client`
reports them as `dns-servers`. The accel-ppp interop scenarios
`01-pppoe-chap-ipv4` and `pppoe-ipcp-dns-rejected-ze-client` prove both halves.

The PPPoE client's dead-peer detection and redial hold-off are configurable on
each `pppoe-client` entry: `keepalive { interval; failures }` sets how often an
LCP Echo-Request is sent (1 to 3600 seconds, default 10) and how many unanswered
requests in a row end the session (1 to 255, default 3), and
`reconnect { delay-min; delay-max }` bounds the doubling wait before the next
discovery (1 to 3600 seconds, defaults 1 and 60). `delay-max` below `delay-min`
is refused naming both leaves. A reload that changes only these leaves keeps the
running session up: the new values apply from the next session and the next
redial wait.

The PPPoE client carries IPv6 when its `ipv6 enabled` is true: it negotiates
IPv6CP beside IPCP (RFC 5072), each Configure-Request carrying one
Interface-Identifier. A valid identifier the access concentrator Naks back is
adopted for the next request, and a fresh one is chosen when the suggestion
equals the one Ze last Naked (RFC 5072 Section 4.1). Once IPv6CP opens, the
session device passes IPv6 and holds the link-local address formed from the
negotiated identifier. An access concentrator that sends an LCP Protocol-Reject
for IPv6CP, Configure-Rejects the identifier, or never answers stops IPv6CP
only: IPCP and IPv4 stay up, and a rejected identifier is logged at WARN. The
`accept-ra`, `autoconf` and `forwarding` leaves become the
`net.ipv6.conf.<name>.*` sysctls of the session device each time a session
creates it, so the client can take its default route and a SLAAC address from
the access concentrator's Router Advertisements. A `dhcpv6` block runs the
DHCPv6 client on the session device, with its DUID-LL and IAIDs built from the
source interface unless `duid` is set, and `pd { length }` asks for a delegated
prefix. A LAN unit numbers from that prefix with `ipv6 delegated-prefix
<pppoe-client> { subnet-id; interface-identifier }`: it holds the /64 at
`subnet-id` with the remaining lifetimes of the delegation, and its Router
Advertisements follow the CE rules of the IPv6 Router Advertisements feature.
Config verify refuses a `subnet-id` the delegated length cannot hold, two units
taking one id from one source, and a source that is not a `pppoe-client` whose
`dhcpv6` asks for a prefix; the editor completes the source from that same set.
`ze_pppoe_client_ipv6cp_opened{name}` and `ze_iface_delegated_prefixes_held{name}`
report the state. The accel-ppp scenarios `pppoe-ipv6cp-ze-client` and
`pppoe-ipv6cp-rejected-ze-client` prove the negotiated link-local, the RA default
route and SLAAC, and an IPv4 session that survives a rejected IPv6CP; the
`pppoe-dhcpv6-pd-ze-client` topology scenario proves the delegation reaching a
LAN host. `docs/guide/pppoe.md`, "PPPoE client IPv6", is the operator guide.

Link aggregation uses `interface bond <name>` with modes `802.3ad`,
`active-backup`, `balance-xor`, `broadcast`, and `balance-rr`. The Linux
kernel backend is implemented with raw rtnetlink readback and no `/proc` reads.
It includes config verification, Phase 2a unified release-before-enslave
ordering, and live, `ifdown`, and `noslaves` reload handling. It also registers
`doctor-iface-bond-degraded`, `doctor-bond-unavailable`, and
`doctor-bond-unknown`. Prometheus exports the state of each bond and
`ze_interface_members{about="bond"}`, its configured and its active members.

Unit tests and `test/plugin/iface-bond-member-refused.ci` cover verification,
rtnetlink decoding, Phase 2a ordering, reload classification, doctor warnings,
and gauges. Real-kernel QEMU tests on `7.3.0-ze` (`CONFIG_BONDING=y`) prove the
kernel path: `bond_integration_linux_test.go` plus
`test/plugin/iface-bond-lacp-apply.ci`,
`test/plugin/iface-bond-member-mtu-mac.ci`,
`test/plugin/iface-bond-min-links-partner-refused.ci`,
`test/plugin/iface-bond-member-move.ci`,
`test/plugin/iface-bond-reload.ci`, and
`test/plugin/iface-bond-composition.ci`. The VPP bond backend
(`backend vpp`, `ze_vpp`) is implemented with `vpp.plugins.lacp`,
`doctor-vpp-lacp`, LCP pairing on bonds, member role guards, and `OnDrain`
withdrawal on managed VPP stops. `TestVPPBondLACPDeployment` proves an `802.3ad`
bond against real VPP v26.06, and `TestVPPLinkFollowsTheCableDeployment` proves
against real VPP v26.06 that an `active-backup` bond and its VLAN keep
`admin up` while losing operational `up` (`interface/down`) when all bond members
go down, and recover (`interface/up`) when a member returns.

The VPP backend (`interface backend vpp`, `ze_vpp`) also implements named `network { instance }` tables (`ip_table_add_del` for IPv4 and IPv6, `sw_interface_set_table`, address-preserving live rebind, teardown ordering, and boot/reconnect reconciliation via `ip_table_dump` + `sw_interface_get_table`), table-scoped FIB readbacks (`default`/`254` mapped to `fib vpp table-id`, named instances to `1000..1999`), tunnel and WireGuard underlay table separation onto `fib vpp table-id` with `wireguard fwmark` refused as kernel-only (`ze:backend "kernel"`), conditional LCP Linux VRF mirroring and TAP enslavement when `vpp.lcp.enabled`, empty `vpp.lcp.netns`, and `fib kernel` hold, `BridgeSetSTP` skip on `BridgeSTPUnreported` (`stp true` refused), bridge domains with a BVI loopback, and untagged and per-VLAN `pipe` `cross-connect` pairs (`pipe_create`/`pipe_delete`/`pipe_dump`), which can join a `bridge` or, unbridged and with `vpp.lcp.enabled`, carry BGP and host listeners. Ze refuses QoS maps on their `vlan-id` units and a `bridge` that holds both ends of one pair.

Linux interface management via netlink: ethernet, dummy, veth, bridge, loopback, VLAN (with 802.1p ingress/egress QoS maps translating PCP to internal priority and back, and named class-of-service profiles via the cos plugin with interface-level inheritance and per-unit override/opt-out; dynamic per-subscriber CoS via RADIUS Filter-Id "cos:\<name\>" or vendor-specific attributes (Cisco-AVPair, Juniper ERX, Nokia, Huawei) applied on session-up with mid-session CoA changes and session-down revert; MikroTik Mikrotik-Rate-Limit VSA for shaper rate extraction), 9 tunnel kinds (GRE, GRETAP, IP6GRE, IP6GRETAP, IPIP, SIT, IP6TNL, IPIP6, VXLAN with a 24-bit VNI over UDP 4789 per RFC 7348), each carrying an outer-header TTL of 64 when the config names none, so an encapsulated packet survives a multi-hop underlay; `ttl 0` still asks the kernel to inherit the inner packet's TTL, and the default reaches kernel-backed tunnels only, because the VPP tunnel calls carry no TTL field, so a commit that names a `ttl` on a vpp-backed tunnel is refused by path rather than accepted and dropped, and WireGuard (declarative peers with `$9$`-encoded keys); DHCP (config-driven, routes, DNS, NTP discovery), NTP client (clock sync, RTC, time persistence, max-step safety cap), monitoring, migration, mirroring, per-interface offload and steering (GRO, GSO, SG, TSO, LRO, hw-tc-offload via kernel ethtool ioctl; RPS, RFS via sysfs; boolean three-state: true/false/absent), per-family reverse path filtering (`rpf-check strict|loose|disable` in ipv4/ipv6 containers, IPv4 through the `rp_filter` sysctl, plus uRPF on VPP; IPv6 through an nftables fib lookup, refused on VPP), per-interface rate tracking (1s sampler with `show interface rate`, `monitor interface rate`, web rate columns), Prometheus metrics for the traffic and the link of every configured interface, which stay and say `missing` while its card is not there. Local privileged integration covers first-apply non-adoption, reload deletion scoped to previously managed links, and rollback of created kernel links after partial apply failure; target-runner evidence is still required before production deployment claims. Every kernel route the interface layer installs (DHCP, RA, PPPoE, PPP) carries `rtm_protocol` 253, the `ze-iface` producer id, and a delete matches on that protocol, so one producer's expiry cannot remove an operator static route. A default route learned on a unit takes metric 254 by default (`route-priority`, range 0..4294966271), on an interface unit and on a `pppoe-client`. The NTP client is compile-out-able with `ze_ntp` (the `show system` NTP block reads it through the nil-safe registry seam) and the class-of-service profiles with `ze_cos`; the dynamic per-subscriber CoS handler additionally requires `ze_l2tp` (a BNG feature: no sessions, no dynamic CoS).

### IPv6 Router Advertisements

*Complete · Experimental · protocol · 4 tests · 1 interop*

Ze sends IPv6 Router Advertisements on a LAN interface unit (RFC 4861). This is the job radvd does on other systems. Hosts build addresses by stateless address autoconfiguration (SLAAC), learn a default router, and learn DNS resolvers (RFC 8106 RDNSS, up to 8 servers). The `router-advertisement` container sits in the per-unit `ipv6` container. It carries the M and O flags, the per-prefix L and A flags, four timers, a prefix list, and the resolver block. The container is Linux only and kernel backend only. A `backend vpp` tree rejects it at config verify. Config verify applies the cross-leaf rules a YANG range cannot express. `minimum-interval` is at most 0.75 x `maximum-interval`, and `preferred-lifetime` is at most `valid-lifetime`. A prefix with host bits is rejected rather than masked, and so is the link-local prefix. Two zero values are legal input. `router-lifetime 0` advertises prefixes and resolvers while Ze is not a default router. `rdnss lifetime 0` tells hosts to stop using the resolvers. The `iface-ra` plugin owns the socket and the timers. Every advertisement leaves with Hop Limit 255. The sender joins `ff02::2` for Router Solicitations and sends to `ff02::1`. Each unsolicited interval is random between the two configured bounds, and a solicited answer is rate limited. A sender that stops sends one advertisement with a Router Lifetime of 0. Counters are `ze_iface_ra_sent_total{interface}` and `ze_iface_ra_solicited_total{interface}`. `ze doctor` reports `doctor-iface-ra-forwarding` when an advertising interface has IPv6 forwarding off, on the device or in the kernel's global switch. 

A unit that names a WAN with `ipv6 delegated-prefix <wan>` is in the CE role (RFC 7084). Each advertisement it sends carries the unit's /64 from the delegation in a Prefix Information option with the L and A flags, and one Route Information option (RFC 4191) for the whole delegated prefix. Both carry the lifetimes that remain of the delegation at the moment of the send, so they never outlive it (RFC 9915 Section 6.3). A /64 whose delegation ended, or that the unit stopped numbering from, is advertised once with zero lifetimes and then dropped. The Router Lifetime follows two inputs: W, whether the routing table of the unit's network instance (the main table when it is in none) holds an IPv6 default route through a WAN device the unit names, and P, whether the unit advertises a prefix (an operator `prefix` entry, or a delegated /64 still valid). With W and P both true it is the configured `router-lifetime`; otherwise it is 0, and the PIO and RIO are still sent while the delegation holds (RFC 7084 G-4, L-4, L-3). When the Router Lifetime crosses zero in either direction, or a /64 is retired, the next advertisement leaves at once instead of at the next periodic interval, within the 3 second spacing RFC 4861 Section 6.2.6 sets (RFC 7084 G-5). A unit with no `delegated-prefix` keeps the configured Router Lifetime whatever the WAN does. A WAN name Ze cannot resolve counts as holding no default route, logged once at WARN when it starts failing and once at INFO when it resolves. The `pppoe-dhcpv6-pd-ze-client` topology scenario proves the RIO route on a dhcpcd host, the configured Router Lifetime while the session is up, and Router Lifetime 0 once the access concentrator ends the session.

### Kernel Routes

*Complete · Experimental · daemon · 1 tests*

Redistribute externally-installed kernel routes into BGP via `redistribute { destination bgp { import kernel } }`. Follows the main table on a netlink socket of its own (`MainTable` in `internal/core/routewatch/`). Only routes of the configured instance tables are imported: a route another program puts in an unowned table is ignored, and so is an IPv6 route limited to a source prefix.

Routes Ze installs itself are filtered out (the protocols `rtproto.IsZe` names: IPsec source guard 248, GTSM 249, fib-kernel 250, static 251, policy-route 252), as are RTPROT_KERNEL (2) and RTPROT_REDIRECT (1). A route of every other protocol in main or a named instance table is emitted as a RouteChangeBatch, for example DHCP (16), PPP/manual (BOOT=3) and admin static (STATIC=4) routes.

Learns the routes the kernel already holds whenever it starts. When a prefix has several routes, announces the one with the lowest metric, and withdraws the prefix when the last one goes. Checks the IPv4 routes it holds against the kernel after a link goes down or loses its address, because Linux then drops IPv4 routes without a route event.

The checks take a tenth of the time at most, however often links change. Keeps the next hop and metric last announced for each prefix; announces the current routes again when a destination or a BGP peer comes up late, and withdraws all when it stops, on shutdown or when a reload removes it.

IPv4 and IPv6.

### Kernel Tunable Management

*Complete · Experimental · daemon · 4 tests*

Sysctl plugin centralizes kernel parameter management with three-layer precedence (config > transient > default). Plugins declare required exact defaults (e.g., fib-kernel enables forwarding) or minimum numeric floor defaults (e.g., `net.core.rmem_max` via `SetFloorDefaultNow` or `"floor": true` default events), and users override via config or CLI.

Among floor claims, the highest numeric floor wins without conflict warnings, pre-existing higher kernel values are preserved rather than lowered, and withdrawing a source promotes the next highest floor (or next remaining claim) before restoring the pre-Ze original on release or clean stop. Named profiles group co-dependent tunables (dsr, router, hardened, multihomed, proxy) applied per interface unit.

User-defined profiles supported. CLI: `show sysctl`, `ze sysctl list`, `ze sysctl describe`, `set sysctl`, `ze sysctl list-profiles`, `ze sysctl describe-profile`.

### Per-protocol FIB withholding

*Complete · Experimental · daemon · 2 tests*

`rib { fib-withhold [ bgp isis ]; }` names the protocols whose selected routes ze does not write to the forwarding table. The empty default withholds no protocol. Routes a protocol declares OS-installed, such as connected prefixes, stay installed by the operating system.

It accepts a name only when a protocol registered it, and a commit that names anything else is refused with the names ze accepts. A withheld route is not a dropped route. It stays in the Loc-RIB, and `show rib` and its `| ecmp` view report it with the equal-cost paths that competed for the prefix, because both read the RIB rather than the last group written to the FIB.

It still wins the prefix on administrative distance when its distance is the lower one. `redistribute` still moves it into another protocol, and the protocol's own event stream still carries it. Only `system-rib/best-change`, the stream every FIB writer reads, drops it, and the prefix leaves the next-hop table with it, so `show rib nexthop` stops listing it under its next-hop.

A commit that changes the list sweeps the routes already programmed: ze withdraws each prefix it has programmed for a protocol the list now names, programs each prefix whose protocol the list no longer names, and rewrites the multipath group of a prefix that lost or gained a member. The sweep is what makes the change reach a converged router, which sends no further update for a prefix.

Permitting a protocol programs its prefixes the way a live change does, so a next-hop no route in the Loc-RIB covers is programmed all the same: such a gateway is on-link on an OSPF or IS-IS link whose connected route no plugin inserted, and reading it as unreachable would leave the prefix out of the forwarding table for good. The sweep still refuses a route it cannot forward: an SRv6 Service SID or an L3VPN next-hop that reaches nothing, a label stack that is too deep, or a route with no forwarding target.

The setting covers every FIB writer. They all read one publish stream, so it cannot write BGP into VPP and withhold it from the kernel. A withheld protocol is no member of an equal-cost group either, so traffic does not reach its gateway through a multipath route a permitted protocol won.

A prefix leaving the RIB is withdrawn from the FIB only where ze has an install outstanding for it, so a route ze never programmed produces no delete and no FIB sync error.

### Policy Address Groups

*Partial · Experimental · daemon · 64 tests · 3 interop*

Define named reusable lists once under `policy` and reference them as `@<name>`
from any leaf or list key carrying the matching typed typedef:

- `policy address-group <name> { cidr [... ]; url <http-or-https-url>; source-address <ip|auto>; dns [... ]; country [... ]; dynamic { family ipv4|ipv6; timeout 1..86400; size 1..65536; }; external { family ipv4|ipv6; interval true|false; size <n>; timeout <sec>; }; invert yes; }` (`policy:address-member`)
  defines IPv4 and IPv6 addresses and prefixes. Each populated group carries at
  most one source (`cidr`, `url`, `dns`, `country`, `dynamic`, or `external`).
  `url` groups require `source-address` (`<ip|auto>`, refusing `0.0.0.0` and
  `::`); at `ze start`, a `url` group missing a usable `source-address` stays
  defined without downloading its list.
  Bare hosts normalize to `/32` or `/128`, explicit `none` matches nobody, and
  empty groups act as placeholders. `invert yes` complements each family on
  `cidr`, `url`, `dns`, and `country` groups, and Ze refuses `invert yes` on
  `dynamic` and `external` groups.
  The `address-group` plugin owns live `url`, `dns`, and `country` sources
  with `system address-group` defaults, `system rir delegation-source` options,
  and chunked `statestore` persistence. It also provides
  `show`/`update`/`clear policy address-group` and Prometheus metrics.
- `policy port-group <name> { port [... ]; }` (`policy:port-member`) for
  decimal ports and inclusive ranges (`1-65535`).
- `policy interface-group <name> { interface [... ]; }` (`policy:interface-member`)
  for exact interface names of the configuration (`1-15` bytes, no `*` wildcard).
- `policy mark-group <name> { mark [... ]; }` (`policy:mark-member`) for
  unsigned 32-bit decimal or `0x` hexadecimal marks without masks (definition
  only, no firewall match reads it yet).
- `policy mac-group <name> { mac [... ]; }` (`policy:mac-member`) for
  six-octet colon-separated hexadecimal MAC addresses (definition only, no
  firewall match reads it yet).

Packet-learned `dynamic` groups run on the Linux `kernel` firewall backend and
fail verify on `vpp`. Firewall address match leaves opt into reading them with
`ze:packet-set-address-group-reader`, and `add-to-group group` targets them
through `ze:packet-set-address-group-target`. Filter terms populate them with
`add-to-group` lowered to `expr.Dynset` (`NFT_DYNSET_OP_UPDATE`) in a `_ze_dyn_`
helper chain ahead of the single-counted verdict rule. Each `dynamic` group
belongs to at most one firewall table with at least one writer term. Unrelated
reloads and filter-input restores update the table in place to keep live entries
and remaining timeouts, flushing only when `size` or `family` changes. Learned
membership does not persist across reboot or daemon shutdown, and
`show firewall group` and `show firewall ruleset` report live occupancy
(`count`) and remaining `expires`.

Externally populated `external` groups (augmented onto `policy address-group`
by `ze-firewall-conf.yang` with `ze:backend "kernel"`) create empty
table-scoped kernel sets (`pg4_`, `pg6_`) populated out-of-band over netlink.
Like `dynamic` groups, each `external` group belongs to at most one firewall
table, refuses `invert yes`, is refused by non-firewall consumers and VPP,
survives unrelated firewall
reloads and restore rollbacks in place (refusing incompatible pre-existing
out-of-band kernel sets rather than silently wiping them), and exposes live
elements via `show firewall group` and `show firewall ruleset` without
triggering drift.

Forwarding consumers — firewall terms (`source-address`, `destination-address`,
`source-port`, `destination-port`, `input-interface`, `output-interface`),
policy routes (`source-address`, `destination-address`, `source-port`,
`destination-port`), the container `port-blocked` doctor check, and WireGuard
peer `allowed-ips` — read static groups from the commit, and firewall term
address leaves additionally declare `ze:sourced-address-group-reader` so
firewall terms follow `url`, `dns`, and `country` sourced groups live without a commit
(reading `address-group`'s stored datasets and `address-group:dataset-stored`
notices in both internal and forked modes), while the container `port-blocked`
doctor check queries `show firewall applied-destinations` for sourced
destination groups. Policy routes, WireGuard `allowed-ips`, service lists,
BGP, and protocol consumers without `ze:sourced-address-group-reader` refuse
sourced groups at commit and in `ze config validate`. The firewall and
policy-routing backends build table-local kernel sets automatically using the
reserved prefixes `pg4_` (IPv4), `pg6_` (IPv6), `pgp_` (ports), `pgi_`
(interfaces), and `pgh_` (SHA-256 fallback
when the generated name would exceed 255 bytes), plus `pg4__empty`/`pg6__empty`
for address leaves resolving to nobody.

BGP, route-policy, MRT, CoPP, and looking-glass consumers read static CIDR
address groups through the same `policy:address-member` type and commit-only
resolution:

- `control-plane-protection bgp trusted-source` accepts `@group` beside literal
  prefixes and deduplicates resolved prefixes into trusted input terms.
- `bgp group <name> connection remote range` accepts `@group` through the shared
  `config.BGPRemoteRanges` reader used by BGP peer resolution, bus participants,
  GTSM, and CoPP neighbor derivation.
- `bgp [group [peer]] blackhole prefixes` resolves `@group` at each inheritance
  level before merging across RIB, RPKI, community filtering, announcement, and
  diagnostic readers.
- `policy statement <name> rule <rule> when prefix <member>` and
  `policy prefix-list <name> entry <entry> prefix <member>` expand each member
  of `@group` (including complemented prefixes from `invert yes`) against that
  key's or entry's `ge` and `le` bounds, and `when next-hop` matches any
  resolved member prefix.
- `mrt peer-filter` accepts `@group` and matches BGP peer addresses by prefix
  containment while failing closed on `none` or empty complements.
- `environment looking-glass next-hop-range <member>` accepts `@group` as a list
  key, applies the entry's `name` to each expanded range, refuses duplicate
  expanded ranges across distinct keys, and enforces the 256-entry limit on both
  written keys and expanded ranges independently.

Service and protocol consumers also read static CIDR address groups through
`policy:address-member` and commit-only resolution, with scoped startup blocks
(`anomaly/shape`, `ddos/detect`, `service/geodns`, `rsvp-te`, `vpn/ipsec`):

- `anomaly shape allowlist` resolves `@group`, bare hosts, and `none`, and
  refuses malformed entries rather than dropping them.
- `ddos detect policy rule <prefix>` expands each `@group` key into per-member
  rules carrying the entry's `action`, `match`, and `scope`, merges identical
  settings, and refuses colliding prefixes with different settings.
- `service geodns source <prefix>` expands each `@group` key to its `host-set`,
  merges identical mappings, and refuses conflicting host-sets for one prefix.
- `rsvp-te reservation-policy rule <index>` accepts `@group`, bare IPv4 hosts,
  and `none` on `sender-prefix` and `endpoint-prefix`, enforcing IPv4-only
  membership ahead of empty complements while keeping omitted leaves distinct
  from explicit nobody.
- `vpn ipsec site-to-site peer <name> authentication certificate-url-allow`
  resolves `@group`, bare hosts, and `none` for both the certificate fetcher
  and `ze doctor`.
- `vpn ipsec policy <name>` expands `local prefix` and `remote prefix` into
  flat XFRM same-family pairs up to 256 pairs per entry (`MaxSPDPolicyPairs`),
  checking family compatibility ahead of empty-complement inertness.
- `vpn ipsec site-to-site peer <name> traffic-selector <n>` expands `local
  prefix` and `remote prefix` into distinct same-family pairs up to 64 pairs
  per peer (`MaxPeerTrafficSelectorPairs`), keeps transport mode at one entry
  and one host pair, refuses an explicitly written list yielding zero pairs,
  and guards TSi/TSr wire counts (1 to 255) and buffer lengths before writing.

External plugin modules gain validation, tab completion, and host-projected
resolved prefixes on their own sections with no Go registration.

**Scope gaps:**

- Live sourced-group consumption outside firewall terms is tracked in sibling post-release specs

### Policy Routing

*Complete · Experimental · daemon · 10 tests*

Policy-based routing via nftables packet marking and kernel ip rules. Steers traffic to alternate routing tables, network instances, or next-hops based on L3/L4 match criteria (address, port, protocol, TCP flags, set references). Actions: accept (bypass), drop, table N (fwmark + ip rule), network-instance NAME (steer directly into a network instance's kernel table paired with accept or continue), next-hop (auto-managed table from 2000-2999), tcp-mss clamping.

The rules of a policy run in the order they are written, and `insert` moves one. Interface binding by name or wildcard prefix (e.g., `l2tp*`). A policy that names several interfaces matches traffic on any of them. Ze installs one nftables rule per named interface.

Config reload reconciles nftables tables, ip rules, and auto-managed routes, and a table or next hop that stays in use keeps its mark. A configuration can name up to 500 different next hops. Ze writes the route of a next hop again when its interface returns. A start with no policy removes the policy routing that an earlier Ze left after a crash.

Compile-out-able with the `ze_policyroute` build tag: default-on in `ZE_FEATURES`, dropped from `ze-stripped` / bare `ze_core` builds, with its config block rejected as unknown.

### Route Installation

*Complete · Experimental · daemon · 15 tests*

FIB pipeline: protocol RIB best-path tracking, shared Loc-RIB selection by admin distance, recursive next-hop resolution (max depth 8, IGP metric accumulation, cascade on NH change), ECMP grouping (equal-cost paths collected into nexthop groups, max 128 members), rich route programming (route type blackhole/unreachable/prohibit, metric, VRF table ID, MPLS labels, SRv6 SID), kernel backend via netlink `rtprotZE` nexthop objects/groups for ECMP (and direct routes for single-path, discard, and kernel LFA backup rewrites) with route type/metric/table/MPLS-lwtunnel/SRv6-seg6 support, VPP backend via GoVPP with multi-path/route-type/`FibPath.Preference` backup/table support while preserving kernel `RTA_PRIORITY` and VPP weight independence, per-producer netlink protocol ownership, crash recovery via stale-mark-sweep, external change monitoring. Selection and programming are separate stages: the shared Loc-RIB picks one winner for each prefix of each route table, and the system RIB decides whether to program it.

`rib { fib-withhold }` naming the winner's protocol is one of the reasons the write is declined, and the Per-protocol FIB withholding row states what withholding leaves intact. The forwarding action (`unicast`, `blackhole`, `unreachable`, `prohibit`) rides one route from the protocol RIB through sysrib into the FIB backend.

It is deliberately NOT part of arbitration: selection stays on administrative distance, then metric, then first-seen order, so a discard route never beats a forwarding one on the strength of being a discard. It IS part of the change comparison, because a prefix that turns into a discard with every other field unchanged must still reach the kernel.

A prefix and a PATH own different fields, and the split is at the type rather than at each call site: the label stack and the SRv6 SID belong to the forwarding path, so an equal-cost member promoted over an unreachable winner is programmed with its own, while the protocol, the route type, the metric and the fast-reroute alternate belong to the prefix and come from the winner whichever member takes it. Whether ze holds an install is the PRESENCE of the route, its prefix and table together, in its installed map, never the validity of the address there, because a member named by a device alone resolves to an invalid address.

The install also records the PROOF it was made under: a next-hop inside a connected covering route resolves to itself, so the address cannot say which rule programmed it, and a cascade that finds a once-proved path now unproved is the one case that withdraws. `show rib` reports it as `forwarding-action` under `attributes` of the selected row, omitted for an ordinary route, and a Linux discard route names no next-hop, device, multipath or encap.

CLI: `show rib nexthop`, `show rib | ecmp`. Local privileged integration covers FIB restart sweep and flush-on-stop preserving static and policyroute-owned routes; target-runner evidence is still required before production deployment claims.

### Route Policy

*Complete · Experimental · daemon · 30 tests · 6 interop*

One policy library supplies source import chains for connected, static, OSPF and
IS-IS routes and a central `rib` import chain for every Loc-RIB source. Rejected
paths remain hidden candidates, visible through `show rib | hidden`. A policy
reload re-judges stored producer values. Named static tables bypass these
Loc-RIB attachments.

BGP keeps peer import/export chains. Redistribution applies a destination/source
import chain before the destination's IS-IS or OSPF export chain. Each attachment
checks which fields its routes carry and which values its filters can set.

The system RIB runs internally or externally with one daemon authority and the
same forwarding worker. The external selected projection runs no policy or
cross-protocol selection. Distance updates and forwarding output require daemon
acknowledgment. The real-path tests run each case once with an internal and
once with an external system RIB, against a real kernel in a network namespace
of their own; the four `rib-import-tag` cases also cross the static
producer's placement. A recorded green run, not the list, is what counts toward
a level.

### RPF Lookup

*Complete · Experimental · daemon · 1 tests*

Reverse Path Forwarding query: longest-prefix-match against Loc-RIB for any CIDR family (IPv4/IPv6 unicast/multicast). Exposes `show rib rpf family <family> address <source-addr>` command returning matched prefix, next-hop, admin distance, and metric as JSON. Generic LPM on the sharded Loc-RIB (queries all shards, picks most specific).

### Static Routes

*Complete · Experimental · daemon · 21 tests*

Config-driven static route plugin with named routing tables (`routing { table <name> { id <n>; static {... } } }`, which auto-loads `static` without requiring a top-level `static { }` block), interface-only next-hops (PPPoE/GRE tunnels), mixed ECMP (gateway + interface-only in same group), next-hops through an interface Ze creates on demand (a `pppoe-client`), which wait as inactive members while the device is absent and join or leave the group as it comes up or goes, with no reload, ECMP (multiple active next-hops), per-next-hop weighted load balancing, BFD-tracked failover in the default table and in named network instances (next-hop removed from ECMP group on session DOWN, re-added on UP, with `doctor-static-bfd-untracked` reported when BFD refuses a session at apply), blackhole/reject, `next-table <instance>` cross-instance lookup redirection (in `default` and named network instances, refused in named routing tables, refusing self-loops and exact-same-prefix cycles at commit while dropping overlapping bounce loops at `NEXT_TABLE_MAX_DEPTH`; uses VPP `FibPath` or Linux `LWTUNNEL_ENCAP_NEXT_TABLE` gated by `kernelcap`), named-table `local { interface <name>; }` routes (`RTN_LOCAL`, `rtproto.Static`, Linux kernel data plane only), IPv4/IPv6, config reload reconciliation, and redistribute integration (`redistribute { destination bgp { import static; } }`). Named tables are resolved via the `routing-table` registry (which also owns standalone kernel fwmark `routing { rule... }` entries and `show routing rule`); non-default table routes are PBR-only (not redistributed into BGP) and are programmed directly, via netlink multipath/`RTN_LOCAL` or VPP via GoVPP.

A MAIN-table route is a Loc-RIB path instead: `rib { distance { static N } }` ranks it against BGP, OSPF and IS-IS for the same prefix, and the FIB plugin programs the winner as `RTPROT_ZE`, so one writer owns the entry. Such a route needs a FIB plugin and Ze loads one: static declares that it needs a data plane, each FIB plugin declares the data plane it programs, and the engine resolves the pair against the backend `interface { backend }` selects, so no `fib { }` block is required and an explicit one always wins.

### Traffic Control Lifecycle

*Complete · Experimental · daemon · 6 tests*

The `traffic/control` section of the config is now programmed at boot and on SIGHUP reload. The traffic component's reactor calls the selected backend's `Apply(map[string]InterfaceQoS)` in `OnConfigure` and `OnConfigApply`, with `sdk.Journal` rollback on apply failure.

Linux default backend is `kernel`; it and the `vpp` backend register through `traffic.RegisterBackend`. Live kernel qdisc and class statistics (`bytes`, `packets`, `qlen`, `backlog`, `drops`, `overlimits`, `requeues`) are read via `QdiscReader` (`show traffic control`, including unconfigured Linux hosts).

A 1-second push collector exports them on Prometheus `/metrics` as `ze_traffic_qdisc_*` and `ze_traffic_class_*` `GaugeVec`s via `metrics.RegisterPushCollector`, omitted on VPP. Local privileged integration covers kernel qdisc snapshot/restore after backend restart; target-runner and reactor-level boot/reload kernel-state evidence remain open.

### Traffic Feature Signals

*Complete · Experimental · daemon · 1 tests*

The observation feed supplies features for source addresses, destination addresses and protocol/port pairs. Source features include fan-out (distinct destinations), out/in byte ratio (exfiltration), destination-port entropy, new-peer, rare-port/proto, and coarse beaconing (interval regularity, bounded to periods of a few seconds by the 1s sampling tick).

Computed via the shared `internal/core/stats` primitives (rolling window, Shannon entropy, interval regularity). `show traffic feature` lists the source series. Each aggregation axis has bounded state and idle eviction. The judgment layer (the `anomaly` detection family) consumes these facts.

### Traffic Monitor

*Complete · Experimental · daemon · 1 tests*

Lazy consumer-refcounted aggregation service (`internal/component/trafficstat`) that subscribes to the observation feed and maintains a time-windowed ranked usage view (per-interface rates, top-N source/dest IPs, top ports with service names, protocol mix, 60s history). The aggregator is rebuilt on the shared `internal/core/stats` rolling-window primitive; severity is now a display-only CLI computation from the history facts (the neutral layer holds no verdict).

Runs only while consumers are attached. Consumed by `show traffic stat` (one-shot JSON snapshot), `monitor traffic stat` (full-screen alt-screen TUI via the generic MonitorProvider registry), and `ddos/detect` (Depth-1: pre-computed per-interface rates instead of raw counter diffing).

Includes `internal/core/portname` hardcoded port-to-service-name table with amplification-vector overlay for 7 known reflection ports.

### Traffic Usage

*Complete · Experimental · daemon · 4 tests*

eBPF TCX per-(port, protocol) and opt-in per-IP byte accounting on operator-selected interfaces, exported as Prometheus metrics and viewed via `show traffic usage [| limit name <interface>]`. IPv4 and IPv6, monitoring only (never drops or modifies traffic), Linux >= 6.6 (no-op elsewhere; needs CAP_BPF + CAP_NET_ADMIN).

The eBPF programs are assembled in pure Go (cilium/ebpf asm.Instructions) and loaded from memory: no C source, no committed.o, no clang/LLVM; hand-written assembly validated by BPF_PROG_TEST_RUN tests. Per-port accounting (ingress by dst_port, egress by src_port) is always on; `track-ip` adds per source/destination IPv4 and IPv6 (off by default to bound cardinality).

Configurable poll `interval`, `stale-timeout` (delete unseen series to bound /metrics cardinality), and per-map LRU `max-entries` (top-talker eviction). Prometheus metrics: `ze_traffic_usage_ingress_port_bytes_total`, `ze_traffic_usage_egress_port_bytes_total`, `ze_traffic_usage_ingress_bytes_total` and `ze_traffic_usage_egress_bytes_total` (track-ip only), `ze_traffic_usage_map_entries`.

A runtime `show doctor` check (`traffic-usage-attach`) reports each configured interface's attach outcome (`doctor-traffic-usage-attach-refused`, `doctor-traffic-usage-tcx-absent`, `doctor-traffic-usage-attach-unknown`, `doctor-traffic-usage-interface-missing`) when accounting cannot attach. Compile-out-able with the `ze_trafficusage` build tag: default-on in `ZE_FEATURES`, dropped from `ze-stripped` / bare `ze_core` builds, with its config block rejected as unknown.

## VPP data plane

### VPP Failure Lifecycle

*Complete · Stub-backed · daemon · 14 tests*

Manages the VPP dataplane process lifecycle across `exec` child supervision and unprivileged `systemd` (`ze-vpp@<release>.service`) hosts: automatically detects host start method (`show vpp` `start-method`), retires `vpp.external`, verifies `/run/ze-vpp/start-record` `pidfd_inode` and bundle manifest SHA-256 digests (`D-5`) without reading `/proc/<pid>/exe`, performs strict stop-before-start upgrade restarts across release units, probes `polkit` unit control cleanly even when `/etc/polkit-1/rules.d` is restricted to `root:polkitd`, monitors VPP liveness over `vpp.recovery.{alive-time,verify-time,deadline,long-read-time}` with bounded declared long reads, recovers either by same-process adoption (`vpp/adopted`) or pidfd termination and replacement (`vpp/reconnected`), withdraws VPP routes and sessions past deadline (`vpp/withdrawn` / `vpp/recovered`) until VPP returns, triggers BFD `[RFC5880-6.8.15-1]` forwarding-plane resets on replacement restarts, and exposes `doctor-vpp-recovery`, `doctor-vpp-start-method`, `doctor-vpp-port-absent`, `doctor-vpp-outside-unit`, and `doctor-vpp-not-ours` beside `ze_vpp_*` Prometheus lifecycle counters. 

When Ze is killed or crashes, VPP runs on and forwards by the routes it has, with systemd and without. A stop of Ze ends VPP, with systemd and without. A planned restart (`ze request restart`) keeps VPP running with systemd, and ends it without. The next Ze finds the VPP that runs and decides the same way on both kinds of host. A VPP that answers stays in use, with the same process. A VPP that gives no answer for `vpp.recovery.alive-time` and then `verify-time`, 30 seconds by default, is ended, and Ze starts another one. A VPP that comes from a Ze release with another VPP is replaced once. A VPP that lacks a plugin that the configured firewall needs is replaced, because Ze does not run VPP without its firewall. Each replacement stops the traffic through VPP until the new one is ready. A VPP that lacks any other enabled plugin stays in use without it, and `doctor-vpp-module-missing` warns. After a Ze that was killed or crashed, or that restarted as planned beside a VPP that runs on, IPsec on VPP (`vpn ipsec backend vpp`) comes up again by itself: the next Ze takes over the IPsec rules that VPP kept, and drops the traffic of each tunnel until that tunnel is up again. On a real VPP, IPsec and WireGuard packets went on without a loss while Ze was killed. [When Ze restarts and VPP does not](../../guides/vpp/index.md#when-ze-restarts-and-vpp-does-not) gives the details and the commands.

### VPP Firewall Backend

*Complete · Stub-backed · daemon · 8 tests*

Registered as `firewall { backend vpp }`. Filter chains translate ze Match/Action types to VPP ACL rules via GoVPP binapi (source/destination prefix, port range, protocol, ICMP type/code, TCP flags, permit/deny). Filter terms may also match `input-network-instance` on arriving hooks (`ingress`, `prerouting`, `input`, `forward`) and `output-network-instance` on leaving hooks (`output`, `postrouting`, `egress`); `expandChainACLTargets` compiles them into per-instance ACLs tagged `ze/<table>/<chain>/<inst>` (deterministically compacted within `aclTagMaxLen = 63` by `aclInstanceTag`) and binds each ACL strictly to its matching instance's VPP `SwIfIndex`es (`bindACLs`), scoping `refuseHiddenChains` per network instance (`default` and each named instance) while preserving stateless `ACL_ACTION_API_PERMIT`/`DENY` and refusing wrong-direction hooks or `limit-rate` beside `network-instance`.

A term becomes one rule for each address family it can match in its table (`tableACLRules`). A term, table or chain that VPP would apply to other packets is refused: any `connection-state`, `ct zone` (`SetCtZone`), any `system conntrack` setting (`ze:backend "kernel"`), a port without `protocol tcp` or `protocol udp`, matches of two protocols or two address families, a table of family arp, bridge or netdev, and a second differing filter chain in one direction for the same network instance.

NAT lowers IPv4 `family ip` chains to VPP NAT44-ED across the `default` instance (`VrfID 0`) and named `network-instance` VRFs (`VrfID 1000..1999`), isolating overlapping private subnets via `Nat44EdAddDelVrfTable` / `Nat44EdAddDelVrfRoute` and per-VRF pool ranges (`verifyVPPNATTree` still refuses `input-network-instance`/`output-network-instance` mismatches across instances or two source NATs within one instance). One `masquerade` or `snat` action in `postrouting` names the outside interface in `output-interface` for that instance (in named instances, `masquerade` lowers to reactive per-VRF `Nat44AddDelAddressRange{VrfID}` rather than `Nat44AddDelInterfaceAddr`).

Non-duplicate `dnat` terms in `prerouting` name that same interface in `input-interface`. Each `dnat` term matches one `/32` `destination-address`, `protocol tcp` or `udp`, and one `destination-port`, with one IPv4 target. One shared planner (`planNAT`) and a whole-tree masquerade-address check (`verifyVPPNATTree`) refuse every other NAT form at commit.

They also refuse filter chains whose hook or priority disagrees beside NAT, naming the reason and fix. The outside interface registers as `RoleFeature` (`interfaceRoleUsages`) to refuse bridge or bond conflicts and deletion while referenced. Inside VPP, ownership records (`ze-nat/outside` on protocol 255 port 65535 and `ze-nat/pool` on ports 1 to 65534) mark Ze's pool and interface bindings.

Those records enable adoption after restart, idempotent recommit, rollback, and foreign-state refusal. Interface `interface/created` and `interface/up` events reapply tables for late or recreated outside interfaces with a 30-second retry. Runtime findings report `doctor-firewall-vpp-nat-pending`, `doctor-firewall-vpp-nat-reapply` and `doctor-firewall-vpp-orphan-nat`.

Real-VPP end-to-end traffic and lifecycle behavior is proven by `./le test deployment vpp scenario firewall-nat44` (14 checks). A term with `limit-rate` limits the arriving IPv4 packets that it accepts, on every interface, and VPP drops those over the rate. It is accepted only when VPP does what the config says: a rate in bytes of whole kilobits a second, a chain with `policy drop`, no other term that accepts the same packets, and no chain of type `nat` in any table.

An apply also refuses every limit while VPP has a loopback, a tunnel, a bridged or cross-connected interface, or an interface with NAT44. Two kinds of packet pass without their limit: IPv4 behind an LLC and SNAP header, and packets that IPsec decrypted in policy mode.

The guide lists the details under "Rate limits on VPP". Expression types without a faithful VPP representation are rejected at commit via `firewall.RegisterVerifier("vpp", Verify)`: SetMark, terms with no verdict, interface matches in filter chains, connection marks, DSCP, sets, packet modification (connmark/dscp/tcp-mss), counters, log, chain traversal.

With `firewall backend vpp` active, the `firewall-acl` startup feature enables the VPP link hold (`LinkHold`): VPP links that Ze brings up wait admin-down until a marking firewall apply binds their ACLs (and any configured limits and NAT) and releases them, while waiting tunnels carry a deny-all ACL (`ze-hold/deny`, IPv4 `0.0.0.0/0` deny and IPv6 `::/0` deny) serialized with ACL binds under `aclMu`, preserved at index 0 through flushes and non-marking passes, and removed before the tunnel goes up (or swept when the firewall leaves VPP, even with no firewall plugin running). Flushing the firewall drops filtered marks while leaving already-up links untouched.

### VPP Traffic Control Backend

*Complete · Stub-backed · daemon · 4 tests*

Registered as `traffic { control { backend vpp } }`. Scope is per-class policing: HTB and TBF qdiscs translate each class to a VPP policer (CIR = Rate, and for HTB EIR = Ceil, kbps with round-up). An unfiltered single class binds to interface egress via `PolicerOutput`.

A class carrying a steering filter -- `filter protocol <n>` or `filter dscp <v>` -- is instead bound to the ingress `policer-classify` feature: the backend builds per-family (IPv4 + IPv6) classify tables whose mask/match vectors match the packet at absolute frame offsets and steers matching packets to the class policer via `HitNextIndex` (byte-for-byte VPP's own `policer-hit-next`, verified on VPP v25.10). Offsets: IPv4 protocol byte 23 / IPv6 next-header byte 20 for `filter protocol`; IPv4 TOS byte 15 (mask 0xFC) / IPv6 traffic-class bytes 14-15 (masks 0x0F/0xC0) for `filter dscp` -- `filter dscp` polices the DSCP-matched traffic (police-by-dscp), it is NOT a QoS remark.

Multi-class HTB/TBF is accepted when EVERY class carries a steering filter: per-interface, per-family the sessions are grouped by field mask into one table per distinct mask (a session per class -> its own policer), and distinct-mask tables are chained via `ClassifyAddDelTable.NextTableIndex` (real VPP v25.10 validated the multi-session steering and chain fall-through). A multi-class config with any unfiltered class, the `prio` qdisc (a scheduler VPP does not expose), `mark` filters (Linux SKB fwmark has no faithful VPP equivalent), and every other qdisc type are rejected at `OnConfigVerify` via `traffic.RegisterVerifier("vpp", Verify)`.

Per the exact-or-reject principle (`ai/rationale/exact-or-reject.md`), shipping silent-no-op features (classify sessions in a detached table, or N unfiltered policers stacked on the output feature arc producing `min(rates)` instead of per-class shaping) is banned. `Apply` returns `traffic.ErrBackendNotReady` immediately when VPP is not connected (no polling wait); the traffic component records the desired configuration, raises `doctor-traffic-pending`, and applies it automatically when VPP connects via `ReapplyBackend`.

On partial-apply error the backend undoes what this call programmed in VPP before returning. A removal that VPP refuses fails the commit, and an object VPP no longer holds counts as removed. A commit that leaves the backend empties it first; when VPP does not answer, the commit goes on and `doctor-traffic-left-behind` is reported.

A fresh backend instance scans VPP policers with the `ze/` prefix, removes undesired startup orphans, and rebinds desired policers from config. Same-process reapply also replays `PolicerOutput(apply=true)` for existing desired policers, repairing VPP-side output unbinds without requiring a Ze restart.

Protocol-filter classify tables are reclaimed by in-process reconcile (unbind + delete by tracked index); VPP classify tables have no name, so their sessions carry Ze's tag, and a new process finds and removes the tables of the previous one by it. Real-daemon traffic-control evidence covers policer apply/bind, restart preservation, startup orphan cleanup, protocol-filter and dscp-filter classify-table attachment + reconcile removal, and multi-class per-class steering (two policers bound via one table per family).

## Subscriber access (L2TP, PPPoE, RADIUS)

### L2TPv2 BNG

*Partial · Experimental · protocol · 10 tests · 11 interop*

New-session PPP policy includes `mru` (68..1500, default 1500) and the ordered
`authentication/allow` set. IPv6CP defaults enabled and requires an MRU of at
least 1280. Disable IPv6CP to configure 68 through 1279 for IPv4-only service.
MRU and authentication policy hot-apply to new sessions; established sessions
retain their policy. `show l2tp config` reports the effective values.

Native L2TP interop proves the 1492 transmit cap with omitted peer MRU and
accepted proxy MRUs of 1500 and 9000. Those IPv4 sessions authenticate,
carry traffic and release their interfaces. The refusal scenario verifies
required authentication closes before LCP opens.

The topology scenarios prove the LAC relay data path with Ze in every PPP
role: a Ze CPE dials with no Service-Name, a Ze LAC relays it (`relay ""`)
over L2TP to a Ze LNS, and the LNS checks CHAP against FreeRADIUS.
`access-up` asserts the Framed-IP-Address on the CPE, MRU 1492 and CHAP-MD5
on the LNS session, and a ping across the LAC's kernel channel bridge;
`access-pool` asserts the pool fallback, and `access-accounting` the Start,
Interim-Update and Stop records with the session's octets. Each goes red
when its producer is broken.

Each session's Start, Interim-Update and Stop records are sent by one task of
its own, on the accounting client and NAS identity the session started under,
and the session-down handler hands the Stop over without waiting for a RADIUS
server. Unit tests prove the handler returns while the session's Start or an
Interim-Update waits on a silent server, that two live sessions with the same
tunnel and session ID keep separate records, and that a Stop after the client
is replaced still reaches the session's original server, and the new server
receives none of the old session's records. The
daemon test, `test/l2tp/slow-accounting-control.ci`, ends one session
with the LAC's CDN while its Stop goes unanswered and checks that another
tunnel's HELLO is still acknowledged. It runs in the live L2TP suite.

The LNS policy for a LAC's proxy LCP (RFC 2661 Section 4.4.5) is the
`proxy-lcp` leaf: `accept`, the default, opens LCP on valid proxy LCP;
`renegotiate` ignores it and negotiates LCP with the subscriber afresh,
then authenticates with the configured method. `show l2tp session | limit id <id>`
names the outcome (`accepted`, `renegotiated`, `none`). Unit and wiring
tests prove it; the pppd interop scenario `l2tp-lns-lcp-renegotiate-pppd`
is not yet run.

As a LAC, Ze can choose the LNS from the realm of the subscriber's PPP
username, the way a wholesale access network does: an `l2tp relay-realm
<realm> { remote <name>; }` binding names a declared remote. The realm is the
text after the last `@` of the username, matched exactly once case is
ignored, so `cpe@Example.NET` matches `example.net` and `cpe@x.example.net`
does not. For a matched realm the LAC runs LCP and starts authentication with
the subscriber itself, then places an incoming call to the bound remote whose
ICCN carries the RFC 2661 Section 4.4.5 proxy AVPs: the three LCP
Configure-Requests (AVPs 26 to 28) and the proxy authentication type, name,
challenge, Identifier and response (AVPs 29 to 33), each with M=0. A PAP
password travels only hidden, so with no `shared-secret` on the remote a PAP
subscriber's proxy authentication is left out and the LNS restarts it. Once
the session is up the LAC bridges the subscriber's PPP channel to it and the
LNS carries on the PPP session. A username with no realm, or whose realm
names no binding, is authenticated locally as for any PPPoE session, and a
Service-Name `relay` that matched at discovery wins over the realm. A matched
realm whose call cannot start, and an MS-CHAPv2 subscriber of a matched
realm, are refused, never authenticated locally. `show l2tp session | limit id <id>`
on the LAC adds `relay-realm`, `relay-remote`, `proxy-lcp-sent`,
`proxy-auth-sent` and, when no proxy authentication was sent,
`proxy-auth-reason`. The `access-wholesale` topology scenario proves the relay
with a Ze LNS; the accel-ppp and xl2tpd LNS scenarios are written and not yet
run.

For RADIUS subscribers, L2TP and PPPoE alike, Ze refuses a PAP password over 128
octets and asks no server. It refuses the login when an attribute of the
Access-Accept has a length its RFC does not allow
(`doctor-radius-attribute-invalid`). It also refuses a profile that requires PPP
encryption (MS-MPPE-Encryption-Policy 2), or one it cannot read the policy of
(`doctor-radius-encryption-required`), because Ze has no MPPE. An MS-CHAPv2
refusal carries the RFC 2759 Section 6 fields, with the RADIUS server's error
code when it sent one. A CoA-Request with one change Ze cannot apply is refused
whole with a CoA-NAK.

The PPP engine's IPv6CP boundary tests negotiate at MRU 1280 with a test
address provider. Shipped subscriber service remains IPv4-only: the static
pool declines IPv6 requests. Subscriber IPv6 traffic and prefix delegation
belong to the post-release IPv6 subscriber spec under the owner's existing
release decision.

RFC 2661 L2TPv2 LNS/LAC with full BNG stack: tunnel lifecycle (SCCRQ/SCCRP/SCCCN, CHAP-MD5 challenge, HELLO keepalive, StopCCN teardown, tie-breaker), configurable dead-peer detection (`hello-retries` x `hello-interval` ACK-driven keepalive timeout, separate from the ~31s reliable-transport retransmit exhaustion, so a peer that dies without StopCCN is torn down fast while an idle-but-alive peer that only ZLB-ACKs HELLOs is not falsely dropped), reliable delivery with sliding window and congestion avoidance, PPP negotiation (LCP 10-state FSM, PAP/CHAP-MD5/MS-CHAPv2 auth, IPCP/IPv6CP address assignment, proxy LCP), kernel data plane via `l2tp_ppp` netlink sockets and PPPoL2TP sockets. Four plugins: auth-local (static users), auth-radius (RADIUS auth/acct/CoA/DM with failover, real per-subscriber traffic counters in Interim/Stop including RFC 2869 Gigawords), pool (bitmap-backed IPv4 ranges from Ze config), shaper (named `policy shaper` policies in TBF, HTB or policer mode on pppN interfaces, with CoA rate updates). Subscriber route redistribution via `redistribute { destination bgp { import l2tp; } }`: the real RouteObserver emits add/remove route-change batches, and BGP announce/withdraw plumbing is covered with a synthetic producer. CQM monitoring (100s echo RTT/loss buckets, per-login sample rings, 24h retention). Web UI at `/l2tp` with session list, detail page, uPlot CQM graph with SSE live updates, event timeline, and disconnect with audit trail. `ze_l2tp_*` Prometheus metrics (session and tunnel gauges, byte and packet totals over all sessions, and CQM echo RTT, loss ratio and bucket state over all logins). `ze_radius_*` metrics (auth/acct/interim counters, server reachability). RADIUS Access-Accept subscriber profile attributes are consumed: Framed-IP-Address bypasses pool (direct IP assignment), Framed-Pool selects a named pool, Framed-MTU lowers the subscriber's pppN IP MTU (never above what LCP agreed), Session-Timeout/Idle-Timeout enforce session lifetime, Filter-Id sets initial shaping rate at session establishment, Vendor-Specific attributes (RFC 2865 S5.26) extract CoS profiles from Cisco-AVPair/Juniper ERX/Nokia/Huawei VSAs and shaper rates from Mikrotik-Rate-Limit and WISPr-Bandwidth-Max-Up/Down (Ze "cos:" Filter-Id takes priority; unknown vendors silently ignored), Acct-Interim-Interval sets the per-session accounting interval for a deployment that left `acct-interval` unset, because RFC 2869 Section 2.1 gives a locally configured value precedence over the Access-Accept, and Framed-Route/Framed-IPv6-Route (RFC 2865 Section 5.22, RFC 3162 Section 2.5) inject per-subscriber static routes into BGP alongside the subscriber /32 or /128. Named pools are configured via YANG `named-pool` list under `l2tp > pool`. PPP auth now defaults to mandatory CHAP-MD5 with finite tunnel/session caps; no-auth requires explicit opt-in, hidden mandatory AVPs are rejected fail-closed. Every Accounting-Request of a session with an IPv4 address carries Framed-IP-Address, the address IPCP actually assigned (RFC 2866 Section 4.1; a session with no IPv4 address sends none rather than a wrong one), and, when `nas-port-id-format` is set, a NAS-Port-Id composed once per session from a `{nas-id}` / `{tunnel-id}` / `{session-id}` template (`nas-port-id-format`, RFC 2869 Section 5.17), so an LNS with no physical port still joins its accounting records. An SCCRQ whose Assigned Tunnel ID AVP carries 0 is a protocol error under RFC 2661 Section 4.4.3: Ze answers it with a StopCCN sent outside any tunnel, allocates no tunnel, and bounds the reply to one per source-address slot per second so a spoofed flood costs nothing. Docker-backed `xl2tpd` evidence covers external LAC control tunnel and incoming-call session setup. A peer-isolated Docker lab (`./le test deployment docker-l2tp-ppp`) proves full PPP LCP/IPCP, kernel pppN creation, dataplane ping, and BGP route redistribution from a live PPP session with Ze LNS, real xl2tpd/pppd LAC, and FRR in separate containers; requires host kernel PPPoL2TP support. Compile-out-able with the `ze_l2tp` build tag (default-on in `ZE_FEATURES`): a stripped build drops the whole BNG subtree (L2TP, PPPoE, subscriber management, local-auth/pool/shaper plugins) and rejects `l2tp {}` and `pppoe {}` blocks; the hub builds the subsystems through the gated `bngRegister` seam, the web session pages and diag l2tp captures answer not-in-this-build, and the cos dynamic RADIUS-CoS handler drops with it.

**Scope gaps:**

- RFC 2661 MUST gaps open in the ledger
- BGP announce and withdraw for subscriber routes are proven only with a synthetic producer
- subscriber IPv6 remains a post-release extension

### PPPoE Access

*Partial · Experimental · protocol · 10 tests · 6 interop*

RFC 2516 PPPoE access concentrator: discovery state machine (PADI/PADO/PADR/PADS/PADT), HMAC-SHA256 AC-Cookie for DoS protection, per-interface session tables with bitmap SID allocation (1-65535), per-source-MAC PADI rate limiting, Service-Name filtering, kernel PPPoE sessions via AF_PPPOX + PX_PROTO_OE, and integration with the transport-agnostic PPP Driver (same auth/pool/shaper plugins as L2TP). Subscriber authentication is per-AC: `auth-method` selects `none`, `pap`, `chap-md5` (the default) or `ms-chap-v2`, and the AC advertises it in its own LCP Configure-Request; `allow-no-auth` is the explicit opt-in that `auth-method none` requires, so an unauthenticated concentrator is never the default. The credential is verified by the same `l2tp-auth-local` or `l2tp-auth-radius` handler L2TP uses. YANG config (`pppoe {}`) with per-interface settings. CLI commands: `show pppoe`, `show pppoe session`, `show pppoe | statistics`, `show pppoe interfaces`, and `clear pppoe session` (`id`, `user`, `address`). Runs concurrently with L2TP on the same daemon. Functional tests (`test/pppoe/`, `./le test qemu pppoe`) drive a real client over a veth pair inside a per-test network namespace on ze's runtime kernel: PADI to PADO carrying AC-Name and AC-Cookie, PADR to PADS with a kernel AF_PPPOX session and a non-zero session id, a forged AC-Cookie earning no PADS, the same exchange on an 802.1Q sub-interface, and an L2TP SCCRP answered while the AC is bound. Both roles are now interop-tested in `test/interop-pppoe/`: scenario 01 runs Ze as a client against accel-ppp, and scenario 02 runs Ze as the access concentrator with pppd 2.5.1 and the rp-pppoe plugin as the client, asserting discovery, LCP, CHAP-MD5 accept and reject, IPCP address assignment from the pool, ICMP across the session, and a PADT teardown that empties Ze's session table read over its own REST API. `Partial` because PADI rate limiting and Service-Name filtering still have unit coverage only. The `access-reconnect` topology scenario redials through Ze's AC on a LAC that relays the PPPoE session to an L2TP LNS: once the LNS clears the session, the CPE's fresh discovery is answered and the CPE comes back with the new address RADIUS hands out. PPPoE ships inside the `ze_l2tp` build tag (the BNG gate); a stripped build rejects a `pppoe {}` block as unknown. 

The access concentrator can also terminate its sessions on VPP instead of
kernel PPP. `interface backend vpp` selects the VPP session provider
(`internal/component/l2tp/plugins/pppoe-vpp`), which a build carries only with
the `ze_vpp` tag. A configured VPP access interface also needs
`vpp enabled true` and `vpp lcp enabled true`, because discovery and PPP
control frames reach Ze through the Linux device paired with each VPP access
interface; a configuration without either is refused at verify, naming the
setting that fixes it. The `vpp-pppoe` deployment lab runs the staged daemon
as the access concentrator over native VPP against an independent pppd
client: `./le test deployment vpp-pppoe product` covers plain,
named-namespace, VLAN and hundred-client topologies, `product-framed` a
RADIUS Framed-Route through a session, `product-rate` initial policers and
live RADIUS CoA via `request pppoe rate`, `product-restart` Form 1 hold/adopt
and Form 2 VPP-loss drain (`doctor-pppoe-backend-lost`), and
`./le test deployment vpp scenario firewall-links-wait-pppoe` per-session
`firewall backend vpp` link-hold ordering under 1 and 100 concurrent clients.
Ze limits the rate of a subscriber on the VPP provider with one VPP policer in each direction. It
installs them before it lets the subscriber's traffic through, and keeps the
session closed when it cannot. The rate comes from RADIUS or from the
`policy shaper` that PPPoE names. A session with neither has no limit. Only
`mode policer` works on VPP: a commit refuses `tbf` and `htb`, and a CoA that
names such a policy is answered with a CoA-NAK.

Subscriber PPP policy uses the flat ordered-set leaf `pppoe authentication-allow`.
Absent or empty lists derive `[chap-md5]` for `auth-method chap-md5`,
`[ms-chap-v2]` for `ms-chap-v2`, `[chap-md5 pap]` for `pap`, and no methods
for `none`. Explicit lists must contain `auth-method` and cannot contain
`none` or accompany `auth-method none`. CHAP variants precede PAP; the
configured CHAP variant precedes the remaining variants in written order.
Startup and reload share the policy parser; reload changes only new sessions.
Configurations relying on implicit PAP fallback must explicitly include PAP.
The PPPoE MRU ceiling remains 1492.

On a LAC with an `l2tp relay-realm` binding, the PPPoE AC records each new
session's LCP exchange and, when the subscriber authenticates, asks the L2TP
subsystem to relay it by the realm of its username (the text after the last
`@`, matched exactly once case is ignored) before any auth handler sees the
credential. A matched realm is relayed: the AC has run LCP and started CHAP
or PAP per `authentication-allow`, and L2TP places an incoming call whose
ICCN carries the subscriber's LCP and authentication as proxy AVPs, then the
PPPoE channel is bridged to the L2TP session. A username with no realm, or
whose realm names no binding, is authenticated locally by the configured auth
handler; a matched realm whose call cannot start, and an MS-CHAPv2
subscriber of a matched realm, are refused with an authentication failure
and an LCP Terminate-Request, never authenticated locally. The L2TPv2 BNG
feature carries the L2TP half and the `show l2tp session` keys.

**Scope gaps:**

- PADI rate limiting and Service-Name filtering have unit coverage only

### Subscriber Session Model

*Complete · Experimental · daemon · 3 tests*

Unified subscriber session model for L2TP/PPPoE subscribers with shared session lifecycle, auth, pool, and shaper infrastructure. Show enricher registry (`internal/core/show/`) lets plugins contribute data to show commands: in-process plugins register via `show.MustRegister()` in init(); external plugins declare enrichers at registration (Stage 1) and handle `ze-plugin-callback:enrich-show` callbacks at runtime with a 2s timeout.

Web service-locator pages call `show.Enrich()` explicitly. `show subscriber | extensive` gains CoS profile data when the cos plugin is loaded.

## System services (DHCP, DNS, NTP, DDoS)

### AS112 Anycast DNS

*Partial · Experimental · protocol · 8 tests*

Authoritative sink for misdirected RFC 1918 / link-local reverse-DNS queries (RFC 7534) and the EMPTY.AS112.ARPA DNAME-redirection zone (RFC 7535). Four fixed anycast host addresses (never operator-typed), registered against the iface address-ownership registry and bound via `IP_FREEBIND`.

Shared `allow-from` and `deny-from` source access lists (`policy:source-access`, including `@group` references; loopback and the node's own four anycast addresses are always admitted so healthchecks are never blocked). BGP integration composes existing `healthcheck`/`watchdog`/`update`-block mechanisms: the anycast route announces only once a probe against a real anycast service address confirms the DNS service is healthy, with an operator-chosen community and optional AS112-origin AS_PATH override.

`show as112`, `request as112 healthcheck [target <ip>]`, `ze_as112_*` metrics. The four covering prefixes can also be BGP-originated directly through the redistribute path (`redistribute { destination bgp { import as112 } }`) with a configurable origin ASN (`asn`, default 112) and `community`, advertised per enabled family and, when `watchdog` is enabled, only while that family is serving (RFC 7534 Section 3.3).

Compile-out-able with the `ze_as112` build tag: default-on in `ZE_FEATURES`, dropped from `ze-stripped` / bare `ze_core` builds, with its config block rejected as unknown.

**Scope gaps:**

- RFC 7858 and RFC 8484 MUST gaps for DoT and DoH
- RFC 7535 is not proven
- no DNS interop

### Authoritative DNS Answer Policy

*Complete · Experimental · protocol*

One harness serves `as112` and `geodns`, so both answer a malformed or out-of-scope query the same way. A name outside every served zone gets REFUSED with the AA bit CLEAR, because RFC 1035 Section 4.1.1 gives AA one meaning and a responder that keeps it set on a Refused reply asserts an authority it does not have.

A name inside a served zone that the zone does not own gets NXDOMAIN. A name that exists with no record of the requested type gets NOERROR with an empty Answer. Both negative answers carry the zone SOA in the Authority section, which RFC 2308 Section 3 requires so a resolver can cache them.

A non-query opcode gets NOTIMP. A UDP reply is bounded to 512 octets (RFC 1035 Sections 2.3.4 and 4.2.1) or to the larger buffer the requestor advertised in an OPT record (RFC 6891 Section 6.2.3), with TC set when the answer needs truncation. An advertisement below 512 does not lower the bound.

The UDP limit does not apply to TCP, DoT or DoH.

### Autonomous Anomaly Response

*Complete · Experimental · daemon · 1 tests*

Shadow-first responder (`anomaly/shape`) that subscribes to `anomaly-detect` incidents and installs a surgical per-SOURCE firewall action (rate-limit via `firewall.MatchSourceAddress`+`Limit`, drop fallback). SHADOW is the default: it logs the would-be action and installs nothing.

In armed mode each anomalous source gets its own live nft rule with a mandatory timed AUTO-REVERT (withdraws after a TTL regardless of any clear event), a global BLAST-RADIUS cap (refuses to arm beyond N), a KILL-SWITCH (reverts all + forces shadow), and an ALLOWLIST (protected sources are never armed). One mutex guards the armed map; a per-timer generation guard makes a superseded timer a no-op.

Status via `show anomaly shape`. Separate firewall owner key isolates it from `ddos/local`. A `ze doctor` check (`doctor-anomaly-shape-armed-no-firewall`) warns when armed without a firewall, and another (`doctor-anomaly-shape-no-detector`) when armed while `anomaly detect` is not enabled.

When the firewall refuses the rule of one source, the others stay armed. Ze tries an install or a removal that the kernel did not confirm again every 10 seconds, and `ze show doctor` reports it as `doctor-anomaly-shape-rules-not-applied`. Prometheus: `ze_anomaly_shape_armed`, `ze_anomaly_shape_reverted_total`, `ze_anomaly_shape_arm_refused_total`, `ze_anomaly_shape_killswitch_total`.

### Behavioral Anomaly Detection

*Complete · Experimental · daemon · 2 tests*

Darktrace-style SECURITY anomaly detector (report-only), a domain separate from volumetric DDoS. Consumes the neutral `trafficfeature` signals and learns each entity's own pattern-of-life via a per-(entity,feature) EWMA baseline (`internal/core/stats`), scores self-deviation plus peer-group rarity (prefix cohorts), and correlates multiple weak feature deviations on one entity into a single incident (capped/discounted combine, not naive sum).

An entity is a SOURCE (an anomalous sender), a DEST (a distributed sink or a probed host) or a PORT; a port is identified by proto and port rather than by an address, and is scored by self-deviation alone because it has no cohort. A confirm/clear state machine debounces; confirmed incidents emit on the `anomaly-detect` event bus and land in a bounded recent-incident ring viewed via `show anomaly detect`.

It takes NO action (the `anomaly/shape` responder acts); scoring is bounded per-entity with idle eviction. A `ze doctor` check (`doctor-anomaly-detect-no-feature-source`) warns when the detector is enabled and `flow-export conntrack`, the one source that feeds it, is not.

Prometheus: `ze_anomaly_incidents_total`, `ze_anomaly_active`, `ze_anomaly_tracked_entities` (labeled `dimension`=source/dest/port since 2026-08-18; it was a bare gauge, so an existing query stops matching and must sum over the label). The detector's ring records confirmations only, so a separate `anomaly-observe` plugin subscribes to the same events and keeps the incident LIFECYCLE: a bounded ring (`incident-ring-size`) opened on `AnomalyDetected` and finalized with an end time on `AnomalyCleared`, or by a one-second stale sweep (`stale-incident-timeout`) when a source goes silent and the detector evicts it without a clear.

`show anomaly observe` returns that list newest-first with finalized incidents included, which is where a finished incident's duration is readable. The detector, the lifecycle store and the shape responder are all compile-out-able with the `ze_anomaly` build tag: default-on in `ZE_FEATURES`, dropped from `ze-stripped` / bare `ze_core` builds, with an `anomaly {}` block rejected as unknown.

### DHCP Server Named Ranges

*Partial · Experimental · protocol · 3 tests*

Multiple named address ranges per subnet for segmented allocation. Each range has an independent bitmap pool. Compile-out-able with the `ze_dhcpserver` build tag: default-on in `ZE_FEATURES`, dropped from `ze-stripped` / bare `ze_core` builds, with its config block rejected as unknown.

**Scope gaps:**

- several ranges per subnet are proven by unit tests only
- no interop against a real DHCP client

### DHCP Server Shared Segment

*Partial · Experimental · protocol · 5 tests · 2 interop*

Several IPv4 subnets served on one LAN segment. The subnets of one `shared-network` share a segment; a request is served from the segment its listen interface is addressed in, or the one holding the relay's `giaddr`. The server first offers the client's reservation, existing binding, or an available address it requested.

For a fresh allocation it tries the home subnet first, then the remaining subnets in the order shown in the configuration guide. Option 54 uses the configured `server-identifier` if the receiving interface holds it. Without that setting, it uses an interface address in the chosen subnet, or the interface's primary address for a relay-only subnet.

A SELECTING request naming any of the server's addresses on the segment is accepted (RFC 2131 Section 4.1).

**Scope gaps:**

- option 82 relay agent information
- its link-selection sub-option (RFC 3527) and the server identifier override (RFC 5107) are not read
- so a relayed request selects its segment by giaddr alone

### DNS Resolver

*Complete · Experimental · protocol · 5 tests*

Built-in cached DNS resolver for all components. Every Ze name lookup routes strictly through Ze's own DNS client (never `/etc/resolv.conf` at runtime) via `internal/core/network`, answering literals and `/etc/hosts` first and asking the router's servers in order for all other names, passing a query to the next server when one gives no answer or returns a response code other than NOERROR or NXDOMAIN.

No built-in DNS server is contacted by default: with no `system dns-source` written, those servers are the configured `system name-server` entries (each with an explicit `source-address`) when present, else the servers learned from DHCPv4, DHCPv6, and PPPoE leases and router advertisement RDNSS; `system dns-source` sets the classes, their mode, and the interfaces `received` reads, and `show system dns` prints the learned records and the selection. Offline CLI commands read `system name-server` from standard local `ze.conf` (located via `--config-file` / `ze.config.file`, `--config-dir` / `ze.config.dir`, or defaults) under `CLI > env > config` precedence (`--system-name-server` > `ze.system.name-server` / `ZE_SYSTEM_NAME_SERVER` > `ze.conf`), and `ze config import-host-dns [--dry-run]` provides explicit one-shot bootstrap from host `/etc/resolv.conf`.

Tab completion on `system name-server`, `service dns-resolver forward server`, and `container instance name-server` offers 40 known public DNS servers (Google, Cloudflare, Quad9, Cisco OpenDNS, AdGuard, DNS4EU) with comments describing who runs each and whether it filters, without refusing unlisted addresses. It follows every lease change and reload, fails closed with `no DNS server is configured or learned` (and raises `doctor-dns-no-server` in the daemon) when no source supplies a usable server.

Cache management: `show dns cache list/record`, `clear dns cache all/record/stats` (flush/selective delete/stats reset).

### Don't Fragment probes

*Complete · Experimental · daemon · 3 tests*

`show ping`, `resolve ping`, `show traceroute` and `resolve traceroute` take `do-not-fragment honor-cache` or `do-not-fragment bypass-cache`. The probe socket installs `IP_MTU_DISCOVER` and `IP_RECVERR`, the Linux kernel runs RFC 1191 and RFC 8201 path-MTU discovery, and the reply that a router refused carries `status: too-big`, `next-hop-mtu-reported` and `next-hop-mtu` read off the socket error queue, never parsed from ICMP by ze.

Zero or an IPv6 value below 1280 is reported as unusable. A nonzero IPv4 report below 68 is returned as 68. `bypass-cache` ignores the kernel's cached estimate so the wire answers. Without `CAP_NET_RAW`, ping runs on the unprivileged datagram ICMP socket when the daemon's group is inside `net.ipv4.ping_group_range`; `ze doctor` reports `doctor-icmp-probe` when neither socket opens and `doctor-icmp-probe-unprivileged` when only the datagram one does (traceroute needs the raw socket).

Linux only.

### Flow Export

*Partial · Experimental · protocol · 9 tests*

Interface counter and per-flow record export over UDP via sFlow v5, NetFlow v9 (RFC 3954), and IPFIX (RFC 7011). Per-collector polling interval and template refresh. Packet sampling (tc sample + psample) exported as sFlow flow samples with configurable 1-in-N rate, header truncation, and psample group.

Conntrack-based per-flow records (periodic table dumps) for NetFlow v9 and IPFIX. Optional BGP next-hop enrichment from the RIB best-change event. `show flow export`, narrowed to one collector with `show flow export | limit name <collector>`, reports per-collector datagrams-sent, bytes-sent, errors, sequence, and last-export-time.

`show flow recent`, narrowed to one destination with `show flow recent | limit dst <prefix>`, returns recent conntrack flow records (5-tuple + TCP state) from a bounded drop-oldest ring (`recent-flow-ring`, default 4096 records, allocated only when conntrack export is on) that feeds on-box DDoS characterization. Prometheus metrics: `ze_flowexport_datagrams_total`, `ze_flowexport_bytes_total`, `ze_flowexport_errors_total`, `ze_flowexport_samples_total`, `ze_flowexport_flows_total`, `ze_flowexport_flows_active`, `ze_flowexport_recent_ring_drops`.

Per-flow records cover IPv4 and IPv6 (separate templates); BGP enrichment currently fills next-hop only; sampling needs Linux with CAP_NET_ADMIN and kernel psample. Compile-out-able with the `ze_flowexport` build tag: default-on in `ZE_FEATURES`, dropped from `ze-stripped` / bare `ze_core` builds, with its config block rejected as unknown.

**Scope gaps:**

- RFC 7011 gaps (UDP transport only: no SCTP/TCP
- no DTLS/TLS
- no Options Template or variable-length IEs)
- RFC 3954 remaining exporter MUST gaps
- BGP enrichment fills next-hop only

### GeoDNS

*Partial · Experimental · protocol · 4 tests*

Authoritative DNS server that selects the answer from the client's source IP, taken from the EDNS0 client-subnet option (RFC 7871) or the connecting address. Zones, host sets, per-source selection, and a configurable SOA (contact, serial mode, refresh, retry, expire, minimum) with the serial recomputed per generation.

Optional DoT (RFC 7858) and DoH (RFC 8484), whose certificate is either a `cert-file`/`key-file` pair or a `tls { certificate <name> }` reference into the `pki {}` store; the two forms are mutually exclusive. Shares the authoritative answer handler with `as112`.

**Scope gaps:**

- RFC 7871 resolver-side ECS and DNSSEC-tailoring gaps
- RFC 7858 and RFC 8484 MUST gaps for DoT and DoH

### LAN DNS Resolver

*Partial · Experimental · protocol · 14 tests · 3 interop*

Caching LAN DNS resolver (`service dns-resolver`) for the hosts behind Ze. It answers recursive queries on the listener addresses the operator names (UDP and TCP, wildcard addresses refused), only from sources admitted by `allow-from` and `deny-from`, and resolves by forwarding, with failover, TCP retry on truncation and RFC 5452 reply matching, to the upstreams its `forward dns-source` list selects.

In that list `configured` is the ordered `forward server` list and `received` the resolvers Ze learned from DHCPv4, DHCPv6, IPCP and RA RDNSS, narrowed by `received-interface`; two sources combine `first-usable` or `merge`, and `self` and `radius` are refused. With no list written it asks `forward server` when one is set, else the learned resolvers, and it follows each lease change without rebinding its listeners or emptying its caches.

Answer and negative caches with TTL caps, trust ranking and bailiwick checks; bounds on outstanding resolutions, per-client rate and per-query work. `show dns resolver`, `clear dns resolver cache all`, its selection in `show system dns`, two `ze doctor` checks of its own and the `doctor-dns-source-*` warnings over its list, and `ze_dns_resolver_*` metrics.

It does not recurse from the root and does not validate DNSSEC.

**Scope gaps:**

- forwarding only: no recursion from the root (spec-dns-resolver-recursion)
- no DNSSEC validation (spec-dns-resolver-dnssec-validation)
- no DoT or DoH listener
- no EDNS0 Client Subnet option (RFC 7871) sent or relayed upstream

### Volumetric DDoS Detection and Mitigation

*Complete · Experimental · daemon · 21 tests*

The volumetric domain, kept separate from the behavioral anomaly detector above. `ddos-detect` runs two-stage detection over the traffic-monitor feed: separate rolling p99 baselines for peak receive packet rate and peak receive bandwidth across interfaces, attack characterization, and incident confidence scoring.

Three responders consume its incidents. `ddos-local` drops box-directed traffic on the nftables INPUT hook and can drop transit traffic on FORWARD when `forward-mitigation` is enabled. With the responder subscribed to the detector in the daemon, `ddos-flowspec` announces upstream FlowSpec rules for transit attacks.

Its critical blackhole fallback announces a destination-wide FlowSpec discard. `ddos-flowtriq` reports incidents to the Flowtriq cloud API. `ddos-observe` holds the incident lifecycle behind `show ddos | status` and `show ddos | incidents`. An upstream drop hides the attack from the router, so Ze cannot see when it ends: the announced rule normally stays until `max-mitigation-duration` ends (checked once a second, `0` means no cap, default 3600s, range 0..604800).

The leak probe does not change the announced rule. It runs only while the detector still sees the attack, and withdraws the rule when the busiest interface stays under `probe-rate` for `probe-window` evaluations. An announce is also withdrawn by a characterized exemption, and by a victim that reclassifies from remote to local.

`ddos-local` enforces its own `max-mitigation-duration` on the on-host drop rule the same way: measured from when the rule went in, or from the attempt when the kernel did not confirm it, checked once a second, `0` means no cap, default 3600s, range 0..86400.

## APIs, web and looking glass

### AI-First Design

*Complete · Experimental · daemon · 5 tests*

The installed binary describes itself to an AI agent. `ze help ai` prints the commands, plugins, address families and schemas it holds, as a page or as JSON.

`ze create agent skill` installs the `ze` skill in Claude Code, Codex, OpenCode and Pi, and a session-start hook in Claude Code and Codex, so an agent reads the guide the installed binary serves.

### gNMI

*Complete · Experimental · protocol · 5 tests*

Industry-standard gRPC Network Management Interface for YANG-modeled config. Capabilities, Get, Set (via segment-based paths preserving IP list keys), Subscribe ONCE and STREAM modes. Explicit `auth-mode` (`user` default authenticating `username`/`password` gRPC metadata via the live AAA chain with `Service: "gnmi"` and `login-service` sets, or `secret` comparing `authorization: Bearer <secret>` in constant time against `secret`), per-RPC read (`show config running`) and write (`config edit`/`set`/`delete`/`commit` via `api.AuthorizeConfigWrite`) RBAC, real-actor `config-commit` and credential-free `auth-fail` auditing under `audit.GNMI`, prompt STREAM revocation on local-user removal/`UserGeneration` change/`login-service` exclusion, refused-login rate limiting for each client, one IPv4 address or one IPv6 `/64` (`ResourceExhausted`, `ze_gnmi_login_refused_total{reason}`), a mandatory login on every listener, loopback included, mandatory TLS on non-loopback listeners, multiple `server` entries across named network instances with live listener migration and `enabled` toggle (while running auth/TLS changes still require a restart), and commit lockout protection for the accepting gNMI listener.

YANG config schema under `environment { gnmi {} }`, `show gnmi` CLI command (`listeners`, `auth-mode`, `secret-set`), Prometheus metrics (`ze_gnmi_requests_total`, `ze_gnmi_subscribe_active`, `ze_gnmi_errors_total`, `ze_gnmi_login_refused_total`, plus `ze_aaa_login_service_refused_total{service="gnmi"}`). External config commits (web, CLI, managed) notify STREAM subscribers.

Env-var gated (`ze.gnmi.enabled`, `ze.gnmi.auth-mode`, `ze.gnmi.secret`), default port 9339. The service is default-on but compile-out-able with the `ze_gnmi` build tag: normal and appliance builds include it, while `ze-stripped` and bare `ze_core` builds drop `internal/component/gnmi`, its schema, and its `show gnmi` RPC.

### Looking Glass

*Complete · Experimental · daemon · 7 tests*

Read-only BGP looking glass with HTMX web UI, birdwatcher REST API, RFC 8522 Command Set API, AS path/next-hop/trace graphs, and BMP-monitored route display. Runs on its own configurable port, separate from the web UI. Requires an explicit `auth-mode` whenever enabled (`open` for public read-only access, `secret` for constant-time `Authorization: Bearer <secret>` against `secret`, or `user` for AAA login via `/lg/login` + `ze-lg-session` cookie or HTTP Basic Auth with per-command RBAC returning HTTP 403, `resolve cymru asn-name` bare-ASN degradation, and `/lg/events` SSE revocation on local-user removal or `login-service` exclusion). Refused logins in `secret` and `user` modes are audited under `audit.LookingGlass`, rate-limited for each client, one IPv4 address or one IPv6 `/64` (HTTP 429 with `Retry-After` and `Cache-Control: no-store`), and counted in `ze_lg_login_refused_total{reason}` alongside `ze_aaa_login_service_refused_total{service="looking-glass"}`. Each `server` entry carries its own `tls` leaf, which defaults to **true**; non-loopback endpoints in `secret` or `user` mode require TLS (no plaintext fallback), while `open` mode and loopback endpoints allow plain HTTP. The `certificate` leaf names a `pki { certificate <name> }` entry, and the listener serves that leaf with every intermediate the store holds (or a self-signed certificate when unset). Changing `auth-mode` or `secret` on a running looking glass is refused pre-apply and requires restart. Pages render through templ with typed view models, not `html/template`. 

The route search, the graph and the birdwatcher prefix endpoints read a prefix with its length as a lookup of exactly that prefix, its host bits cleared, and a bare address as a lookup of every route whose prefix contains it, the most specific first for each peer. 

A third graph mode, the trace (`/lg/graph?prefix=X&mode=trace`), follows a prefix from each router of the AS, through the routers its BGP next hops name, to the exit router, and then along the AS path to the origin AS. It is built from the one RIB query for the prefix and the peer summary, states the end of every walk under the graph, matches a router by its session address, and does not draw the IGP's hops between two next hops. 

The route search reads an AS path as AS numbers separated by spaces, matched as a run anywhere in the path, with an optional leading `^` that anchors the run at the start and an optional `$` directly after the last AS number that anchors it at the end, so `65001$` lists the routes AS 65001 originates; any other pattern character is refused. 

The peers page shows, for each session, the time of its last state change and how often it dropped, and the header of a peer's page shows why it last closed. The three values are read from `show bgp peer`, follow the live stream, and render empty, never as a zero, when the engine sent none. 

Every route table has an Age column: how long ago `bgp-rib` last stored a change to the route, with the exact seconds in the cell. A route with no reading renders an empty cell, never a zero, and the birdwatcher API answers `age` with `age_available` beside it. Ages start again when the daemon restarts. 

AS names appear on looking glass pages and graphs only when `system asn-lookup zone` is configured (tab completion offers `asn.cymru.com` with a comment). Without `system asn-lookup zone`, bare AS numbers are shown with no warning and no DNS queries are sent.

### MCP Integration

*Partial · Experimental · protocol · 5 tests*

AI-assisted BGP operations through Model Context Protocol. The transport is stateless Streamable HTTP, revision 2026-07-28: per-request `_meta`, standard request headers, per-request authentication, and `server/discover`. Ze is an OAuth 2.1 resource server. Background tasks are server-directed through the `io.modelcontextprotocol/tasks` extension: the daemon reads each command's `ze:task-support` annotation and decides whether to return a task handle.

The client polls a task, and the server never pushes one. MCP Apps UI resources carry embedded panels, and Ze gates them on the `io.modelcontextprotocol/ui` extension. Cacheable results carry `ttlMs` and a `private` `cacheScope` on `server/discover`, `tools/list`, `resources/list` and `resources/read`.

Elicitation runs as a Multi Round-Trip Request. The server RETURNS `resultType: "input_required"` with an `inputRequests` map, in form mode. Ze sends this result only when the client declares form-mode support. The client then retries the original call with `inputResponses`, because the revision forbids a server to send an independent request on any stream.

Ze mints no `requestState`, so Ze holds nothing between the two requests. The service is default-on and compile-out-able with the `ze_mcp` build tag. Normal and appliance builds include it, and `ze-stripped` and bare `ze_core` builds drop `internal/component/mcp` and its schema.

An omitted MCP exposes no endpoint, and Ze rejects its `environment { mcp {} }` config block as unknown. <!-- doc-links: ignore (tools/list and the other slash names are MCP method names, not paths) -->

**Scope gaps:**

- RFC 9728 gaps (no jwks_uri
- no resource response signing keys
- no signed protected-resource metadata)

### REST/gRPC API

*Partial · Experimental · daemon · 6 tests*

Programmatic API with OpenAPI 3.1 spec, config sessions. Both transports accept multiple named listen endpoints via `environment.api-server.rest.server <name>` / `.grpc.server <name>`. REST is plaintext and therefore loopback-only; expose it remotely only behind a TLS terminator.

Both transports need a credential to check on every address, loopback included: a user or the shared token. With neither, Ze opens no listener for them. Non-loopback gRPC listeners also require TLS. gRPC refuses a remote client that reaches 10 refused logins in a minute, counting the calls still being checked, with `ResourceExhausted`; REST has no limit.

Bearer token auth, per-user auth, CORS support. Both transports share one engine for identical command output. SSE and gRPC streaming are wired to registered streaming commands such as `monitor event`, using the same authorization and accounting path as SSH monitor commands.

Completion remains future work. Each transport is independently compile-out-able: `ze_rest` gates `internal/component/api/rest` and `ze_grpc` gates `internal/component/api/grpc`, so a build can ship gRPC-without-REST or vice-versa. normal and appliance builds include both; `ze-stripped` and bare `ze_core` drop both.

With a transport compiled out its server code and its config container (`rest{}`/`grpc{}`) are absent, so that block is rejected as unknown; the shared `api-server { token }` base and the parent `internal/component/api` engine stay always-on (gNMI uses the parent).

**Scope gaps:**

- API completion

### SSH AI Assistant

*Complete · Experimental · daemon · 4 tests*

An AI assistant for a router with no internet access. In an interactive `ze cli` session (which runs `cli.Model` locally over `ze-cli`, opening `ai` streams over `ze-cli` while keeping `RegisterAIRelay` on the same `*gossh.Client`) or a `ze ssh` server-hosted PTY session, `request ai prompt` asks one question and `request ai chat` opens a conversation.

The model connection runs back through the operator's SSH session to the laptop, which holds the API key. The assistant can stage configuration edits, and the operator commits them. Default builds include the assistant. A build without `ze_ai` keeps the commands and refuses them, naming the missing tag.

### Web Interface

*Complete · Experimental · daemon · 6 tests*

HTTPS config editor with YANG-driven UI, CLI bar, and L2TP session management (CQM graph, event timeline, disconnect). Every page is a `.templ` source compiled to Go, so a renamed view-model field is a compile error rather than a blank panel. Regenerate `.templ` sources with scoped `templ generate` and verify with `./le doc check templ-output`.

The browser library is htmx 4.0.0, shared by the web UI, the Looking Glass, and the chaos dashboard. The service is default-on but compile-out-able with the `ze_web` build tag: normal and appliance builds include it, while minimal `ze_core` and `ze-stripped-build` builds drop `internal/component/web`.

Self-signed HTTPS certificates are generated by the shared `internal/core/selfcert` helper and persisted through caller-owned storage. Every response carries the security headers, and the `X-Ze-Version` build banner among them. `environment { hide-version true; }` takes that banner off the web interface and the Looking Glass together; the default sends it, and no other header changes.

Ze sends no `Server` header at all.

## Appliance and release delivery

### Appliance Host Name

*Complete · Experimental · daemon · 2 tests*

On the appliance build, Ze sets the kernel host name (what `uname -n`, syslog and the shell prompt show) from `system host` at start and on every reload that changes it, so each appliance carries its own name rather than the image's build-time `ze`. With `system host` unset, Ze leaves the existing kernel name in place.

The value is validated as an RFC 1123 host name before it is applied. A `sethostname` refusal leaves the kernel name as it was, logs one warn line naming the value, the error and the fix, and `ze doctor` reports `doctor-system-host-not-applied`; the commit is not refused.

A distro build (any build without `ze_appliance`) never calls `sethostname`: the operating system owns the name there, and `system host` changes only Ze's own identity. The booted proof is `./le test qemu appliance-hostname`.

### Docker Support

*Complete · Experimental · packaging*

Two images, one binary. `docker build -t ze:latest -f deploy/docker/Dockerfile.` builds the deployment image: a static binary on a scratch base, 119 MB, `ENTRYPOINT /ze`. `docker build -t netlab/ze:latest -f deploy/docker/Dockerfile.lab.` builds the lab image: `alpine:3.24.3` with `tini` and `iproute2`, 137 MB, because lab tools run `sh` and `ip` inside a node. Both Dockerfiles derive their build tags from `feature-gates.txt`. `ZE_TAGS` adds tags to that set. Compose support is in `deploy/docker/compose.yaml`.

### Installation

*Complete · Experimental · packaging · 13 tests*

Linux and macOS installations use a single versioned directory layout declared in `internal/core/installlayout`: a POSIX `sh` launcher script at `<prefix>/bin/ze` and one directory per release (`YY.WW.DR`: ISO week-year, ISO week, ISO weekday, release within the day) under `<prefix>/lib/ze/<release>/ze`. Several releases coexist side by side; the launcher always starts the newest valid release unless `ZE_VERSION` selects another installed release, exports `ZE_VERSION` to child processes, and intercepts `ze install release <tarball>`, `ze uninstall version <release>`, and `ze uninstall all` (refusing bare `ze uninstall`).

`ze show version list` lists installed releases, marks the running daemon's version, and reports each version's embedded VPP bundle identity (`vpp-bundle`) (`internal/plugins/local/versions.go`); the Linux downloads carry Ze's own VPP inside `ze`, which starts it from there, in memory, and writes no VPP file to the disk (`internal/component/vpp/startcommand.go`, `internal/le/build/release/vppbundle.go`, `internal/le/build/preview/vpp.go`); removing a version deletes its whole folder. `internal/core/paths` resolves `<prefix>/lib/ze/<release>/ze` and Homebrew Cellar kegs (`<brew>/Cellar/ze/<ver>/...`) to `<prefix>/etc/ze` (or `<brew>/etc/ze`) so upgrades never lose configuration.

`ze install` and `ze install local` scaffold configuration and service setup without copying binaries over `<prefix>/bin/ze`, and refuse before any change when the prefix holds no launcher or no version. `ze install systemd` manages the systemd service: requires an existing `database/` tree, creates the `ze` user/group, transfers ownership of the store and `/usr/local/lib/ze` to `ze:ze`, writes `/etc/systemd/system/ze.service` executing the launcher `<prefix>/bin/ze`, accepts `root`- or `ze`-owned version directories under the Ze home, grants the needed network capabilities, enables the unit, and can start it with `--start`.

On `.deb`/`.rpm` packages where `/usr/lib/ze` is root-owned, `PackageUnitContent` sets `UnitSpec.LoadKernelModulesPreStep` so `ze.service` runs `ExecStartPre=+/usr/bin/ze kernel module load` (and matching `ExecReload`) as a short-lived root step while keeping the daemon unprivileged, and user `ze` can write nothing under `/usr/lib/ze`; standalone `/usr/local` units omit the root pre-step so user `ze`'s writable version tree is never executed as root. `ze uninstall all` refuses while `ze.service` runs (naming `sudo systemctl stop ze.service`), removes the unit, every version directory, and the launcher, and keeps `/etc/ze` unless `--purge` is given; package installs (`<prefix>/share/ze/install-method` holding `deb`, `rpm`, or `homebrew`) refuse manual version removal with the package manager command.

`ze doctor` reports the install method (`doctor-install-method` / `doctor-install-method-unknown`), unwritable direct Ze homes (`doctor-ze-home-not-writable`), outdated launchers (`doctor-launcher-outdated`), package-managed auto-apply conflicts (`doctor-update-package-managed`), and bounded systemd effective-unit inspection across `FragmentPath` and ordered `DropInPaths` (`doctor-service-query` on bounded query failure). `ze init --automatic` provides noninteractive loopback-only package bootstrap with 32-byte CSPRNG `admin` credentials stored hashed only, `config.ReadConfig` validation, and byte-identical idempotent re-runs.

`.deb` and `.rpm` packages ship `sysusers.d`, `tmpfiles.d`, RPM `50-ze.preset` and `%license`, tagged `ze` bash/zsh/fish completions, and crash-safe POSIX `/bin/sh` maintainer scripts tracking `/var/lib/ze-package/transaction.json`, alongside `/usr/lib/systemd/system/ze-vpp@.service` companions, verified in booted Debian 12, Debian 13, Ubuntu 24.04.5, Rocky Linux 9.9, and Fedora 41 KVM VMs alongside deterministic SPDX 2.3 binary SBOMs (`WriteBinarySBOM`), `release-manifest.json`, `SHA256SUMS`, and `VerifyReleaseEnvelope`. VPP is inside `ze`: the scripts create, own and delete no `<release>/vpp` folder, and an upgrade does not wait for VPP.

A release build refuses a Linux target whose VPP bundle the committed pin (`VPPBundlePin`) does not name or match. `ze uninstall systemd` stops, disables, and removes only the service unit. `ze init --from <url>` imports a store blob over http, https or tftp; the tftp scheme is Ze's own read-only TFTP client (RFC 1350 with RFC 2347 option negotiation, RFC 2348 blksize, RFC 2349 tsize and RFC 7440 windowsize as the receiver), checked against `--sha256`.

`ze install remote` provides PXE-based bare-metal provisioning: generates ze config from CLI flags, forks `ze -` to start DHCP+PXE (dhcpserver plugin with options 43/60/66/67/77/93, BIOS/UEFI bootfile selection, iPXE chainloading via boot-script-url for automatic kernel cmdline), TFTP (RFC 1350 read-only tftpserver plugin with RFC 2347 option negotiation for UEFI PXE: RFC 2348 blksize, RFC 2349 timeout and tsize, and RFC 7440 windowsize as the sender, with `max-windowsize` and `timeout` leaves), and HTTP image server (imageserver plugin with Range support, dynamic boot.ipxe generation with ze.server/ze.image/ze.port). `--kernel` and `--initrd` stage the installer files.

Supply both iPXE images with `--ipxe-dir` or place them in the TFTP directory. Ze refuses the repository placeholders. `--ssh-password-stdin` reads the target password without putting it on the command line. `ze appliance iso` builds bootable amd64 or arm64 UEFI installer media around an existing appliance image, verifies the image checksum before ISO creation, and boots an initrd path that decompresses and writes the gzip-compressed embedded image while skipping PXE-style ZeFS download.

`ze uninstall local` removes nothing without `--purge`, and with it only the configuration directory. Bootstrap mode: when ze starts with a store but no config and no template, it discovers all interfaces, enables DHCP client on every ethernet NIC, and starts SSH for operator access.

Non-ethernet interfaces are skipped. SSH credentials come from the store (pre-provisioned by the installer). The installer initrd is a single statically-linked Go binary (`cmd/ze-installer`, packed into a pure-Go cpio with zero external binaries) running as PID 1 that either downloads the gokrazy disk image via HTTP or mounts appliance ISO media read-only, judges the target disk before any write, and either updates a finished Ze install in place (rewriting boot, both root slots, and re-targeted MBR boot code after repairing a torn primary GPT from its backup when needed, while never mounting, growing, or writing `/perm`) or writes the whole image behind an in-progress superblock completion mark and extends partition 4 to fill the disk (`gptdisk.Grow` in a five-step synced write order) and resizes its ext4 filesystem online (`ext4fs.Resize`, mounting `/perm` solely for that resize in ISO mode).

A blank disk, a lone boot partition an uninstall left and a first install that did not finish are written without a question. Unusable persistent partitions, and disks that hold another system's partitions, a filesystem, LVM, RAID or LUKS, follow `ze.reformat` (`accept`, `refuse`, or `ask`, declared in `internal/core/installarg`; ISO `--reformat` defaults to `ask` with TTY-only `[y/N]` prompting and immediate non-interactive refusal; PXE `service image-server reformat` and omitted kernel lines default to `refuse`).

Before every whole-image action under any answer, the installer refuses to overwrite `ONIE-BOOT`, `-DIAG`, unreadable non-ext MSDOS partitions, unreadable GPTs, or failed sector reads. HTTP mode injects the zefs database only after a whole-image write and reboots; ISO mode skips injection, finishes through `finishISOWrite`, and powers off so removable media can be removed before the next boot.

If either growth step fails after a whole-image write, the installer logs `doctor-storage-not-grown` with fix `request system storage grow` and finishes the install; on the booted appliance `ze doctor` reports that warning and `ze request system storage grow` grows the partition and filesystem online. Every appliance image boots Ze's own runtime kernel and no other: `ze appliance build` and `./le build gokrazy` take the kernel from the runtime kernel cache for the image's architecture, built from `deploy/kernel/runtime/runtime.config` at the same commit, so the image carries MPLS, L2TP and the rest of the `runtime.require` floor.

Each image also carries `/etc/linux-gpl-notice`, naming the exact kernel.org version, the source tarball URL and its SHA-256 taken from the build's provenance. Appliance and gokrazy images compile the in-image `ze` binary with the `ze_core` build tag (the base personality).

Positive build tags (`ze_distro`, `ze_appliance`, `ze_setup`) add feature sets on top. Finer per-feature compile-out tags (`ze_<feature>`, e.g. `ze_lg` for the looking glass, `ze_ssh` for the ssh server) include or exclude individual optional services: The default feature set in `feature-gates.txt` is included in normal and appliance builds, while `ze-stripped` omits them for a smaller, hardened binary; an omitted service is not linked and its config block is rejected as unknown.

Alternate binaries (`le test`, `le chaos run`, `le perf`, `le mrt`) each have their own tag and exclude core. Build the initrd with `ze appliance initrd`. The netboot pair behind `ze install remote` (tftpserver + imageserver) is compile-out-able with the shared `ze_pxe` build tag, and the DHCP server with `ze_dhcpserver`: default-on in `ZE_FEATURES`, dropped from `ze-stripped` / bare `ze_core` builds.

### netlab device

*Complete · Experimental · packaging · 1 tests*

Ze runs as a netlab daemon device under containerlab. `deploy/netlab/` mirrors what netlab installs: the daemon definition, the Jinja2 templates, a reference topology, and the committed render. The templates render the whole running configuration into `/etc/ze/ze.conf`.

Declared modules are bgp, ospf, isis, bfd, and routing. Ze reloads on SIGHUP, and netlab sends none, so `ze.yml` declares `initial.reload: false`. A configuration change in a running lab needs a manual signal or a node restart. `netlab validate` reads `ze cli -c "show... | json compact"` through `docker exec`.

`./le test netlab check` renders the templates with a real netlab and compares the result against the golden files. `test/plugin/netlab-lab-profile.ci` starts a daemon from one of them. `./le test netlab run` starts the reference topology with `netlab up` and `netlab initial`.

It passed on Linux: the BGP, OSPF, IS-IS and BFD adjacencies, the kernel static routes, a ping between every pair of nodes, and the cleanup. `netlab validate` is unrun, and the declared features are not proven against netlab's integration tests. No LLDP.

### Self-Update

*Complete · Experimental · daemon · 13 tests*

Platform-aware and install-method-aware update backend. On non-gokrazy hosts, `system.NewBackend` probes `<prefix>/share/ze/install-method` beside the resolved binary and selects `backend: package-managed` whenever a `deb`, `rpm`, or `homebrew` marker is present or when the marker is unknown or unreadable (fail-closed); every check, download, apply, restart, and rollback command refuses with an `*opererr.Error` naming the package upgrade path (`apt`/`dnf` from the GitHub release page, or `brew upgrade ze`) or marker repair command without touching the binary.

Direct versioned installs without a marker select `backend: ze-self-update` for passive version checking or automated self-update with OpenSSH SSHSIG signed manifest verification with an `ecdsa-sha2-nistp384` or `ssh-mldsa-87` key (`trusted-key` replaces the compiled-in release keys; current builds contain none, so an update needs a configured `trusted-key`), exact signed-size and SHA-256 verified release-archive download, re-hash before staging, safe extraction into a dot-prefixed staging directory under `<prefix>/lib/ze/`, pre-upgrade configuration validation (`defaultValidateStagedConfig` runs `<staging>/ze [--plugin <name>...] config validate --local <file|->` with `ZE_VERSION` removed, a 15-second timeout, and read-only stdin bytes for stored configs, removing staging, recording `failed-config-incompatible`, and raising redacted `doctor-update-config-incompatible` on refusal while clearing it on pass; manual `ze install release` prints `ZE_VERSION=<release> ze config validate --local <config-file>` before restart), atomic rename into `<prefix>/lib/ze/<release>/` leaving the running version untouched (VPP is inside `ze`, so an update unpacks none), restart through the `<prefix>/bin/ze` launcher, deterministic spread scheduling (FNV-1a per device+version), maintenance windows, server-side pause, and persisted update history (`update system firmware rollback` refuses with the stop / `ze uninstall version <bad>` / start commands; `.prev` in-place rename is retired). Gokrazy appliances report `backend: gokrazy-ab` through the gokrazy backend (probing `/update/features` including `ze-signed`) and keep the manual `update system firmware {check,download,apply,restart,rollback}` command family wired; unsupported operations report that system image updates are managed by gokrazy.

Minimal (no-tag) builds return an explicit `self-update unavailable in minimal build` response. `ze update serve` standalone server serves signed `.statement` and `.statement.sig` sidecars for a release archive and refuses to start without them. Config: `system { update-check { trusted-key "ecdsa-sha2-nistp384..."; auto-apply true; spread 1800; maintenance-window { start 02:00; end 06:00 }; restart { time 03:00 } } }`.

## Release evidence (RFC conformance, audits, test tooling)

### Chaos MCP

*Complete · Supported · dev-tool · 4 tests*

AI-queryable chaos test state via MCP: 6 tools (status, problems, peers, scenario, control, execute), Watchdog anomaly detector with structured PROBLEM lines, per-family convergence tracking. Every request needs a bearer token, on loopback too: the one `--mcp-token` or `ze.chaos.mcp.token` gives, or a random one the run prints at start

### Chaos MRT Recording

*Complete · Experimental · dev-tool*

`--mrt-file` flag produces standard BGP4MP_MESSAGE_AS4 and BGP4MP_STATE_CHANGE_AS4 MRT records from chaos peer events, readable by bgpdump, bgpkit-parser and `./le mrt`. Strftime filename patterns for rotation.

### Development Activity

*Complete · Experimental · dev-tool · 2 tests*

The What we have tab shows what each part of the repository holds, over every
recorded day, by part or by type of file. The Commit calendar tab covers up to
a year of commits, lines added and lines removed, for the whole project or one
part, and adds them up over that window.

### Interoperability Testing

*Complete · Experimental · test-infra*

510+ scenarios across the interop suites. The shared BGP suite exercises FRR, BIRD, GoBGP and Teraplane. The RSVP-TE suite also exchanges signaling with freeRtr. OpenBGPD, freeRtr and Rust implementations have performance-benchmark configurations.

### Performance Benchmarking

*Complete · Experimental · dev-tool*

Cross-implementation latency benchmarking with `le perf`

### Published RFC conformance ledger

*Complete · Experimental · dev-tool · 4 tests*

Every requirement this repository extracted from an RFC is published, one page per summary under `/quality/rfc-compliance/<stem>/`. Each page carries the requirement text, its level and section, the tests bound to it and the carrier that runs them, the audit verdict a reader recorded and how current it is, the recorded break each tagged unit was seen to fail under, and the extraction sign-off that decided which sentences became requirements. The disclosure is full: a gated MUST with no test, a `weak`, `wrong` or `unimplemented` verdict, a stale or shifted verdict, a tagged unit with no discrimination record, and a `no-break` record are each named under their own requirement id rather than folded into a count.

## Container workloads

### Containers

*Complete · Experimental · daemon*

Ze runs OCI container images itself, confined and supervised, through the upstream runtime library behind a patch series. What exists, in a build with `ze_container`: the `container` plugin with its full runtime config root (`container instance <name>` with `enabled`, `image`, `restart`, `log`, `stop-timeout`, `stop-signal`, `memory`, `shared-memory`, `cpu`, `process-limit`, `storage`, `entrypoint`, `argument`, `environment`, `hostname`, `capability`, `capability-drop`, `host-namespace`, `user`, `group`, `sysctl`, `device`, `tmpfs`, `volume`, `network`, `port`, and `name-server`), root-scoped image user resolution, pure-Go cgroup v2 eBPF device allowlisting, default system-call filtering, exponential-backoff restart supervision, config-reload diffing that keeps unchanged running containers undisturbed, persistent state under `meta/container/state/{name}`, V-11 privilege refusal, `request container restart name <name>` across all states, the container init role inside the `ze` binary, the plugin's doctor codes with host and runtime doctor checks (`container-cgroup`, `container-privilege`, `container-seal`, plus per-container findings), `ze_container_instance_oom_kills_total`, and the kernel requirements for a hard CPU limit (`CONFIG_CFS_BANDWIDTH`) and ext4 project-quota storage caps (`CONFIG_QUOTA`).

Container networking (`internal/plugins/container/network/`, documented in `docs/architecture/container/network.md`) provides `network NAME` bridges (`zcn-NAME` with `prefix`, `gateway`, `mtu`, and `masquerade`), `ordered-by user` instance attachments (`eth0`, `eth1`,... inside the container), persistent address and slot assignment under `meta/container/address/{network}`, IPv6 addresses installed with duplicate address detection off, `host-namespace network` (refusing `network`, `port`, and `net.*` `sysctl`), and `name-server` inheritance from the router's selected DNS servers (configured `system name-server` or learned via DHCP, PPPoE, or RA through `dnssource.Follower`, deduplicated with loopback addresses stripped; never reading host `/etc/resolv.conf`, raising `doctor-container-resolver-empty` when empty; tab completion on `container instance name-server` offers 40 known public DNS servers with comments). Downloading an image requires an explicit `container registry <host> source-address` entry (and `mirror source-address` when a mirror is written); tab completion on `container registry` offers `docker.io` with a comment. Naming an image in the configuration contacts nobody, and containers whose images are already stored keep running without a registry entry. Published ports lower into the reserved `ze_container` and `ze_container6` firewall tables using `destination-local` and join Ze's listener conflict check through `config.RegisterListenerContributor` (V-9). Kernel capabilities enrol `container-bridge`, `container-veth`, `container-tables`, `container-nat`, `container-chain-nat`, `container-masquerade`, `container-dnat`, `container-fib-ipv4`, and `container-fib-ipv6`. Eight network sibling runtime checks (orders 798–805) run under `RegisterSiblingDoctorCheck`: `container-port-blocked` (including `doctor-container-port-policy-indeterminate`), `container-network-device-conflict`, `container-network-device-state`, `container-link-attach-failed`, `container-address-overlap-learned`, `container-translation-not-applied`, `container-forwarding-disabled`, and `container-resolver-empty`.

`ze_container` is in the default daemon build and in the appliance build, and that build links the image store. All container commands answer: `request container restart name`, `request container shell name` (live interactive PTY or piped sessions on SSH, `ze cli`, and gRPC `ZeService.Session`; bounded one-shot runs returning `exit-status`/`signal`, `stdout`, `stderr`, `truncated`, `timed-out`, and `duration` on REST, MCP, web, and gRPC `Execute`), `show container session list`, `delete container session id`, `show container list` (with optional `health`, `restart-count`, `last-exit-status`, `| limit name <name>` or positional `<name>`, and `| extensive` for full detail with environment variable names only and the 11-field `health-check` object when configured), `show container log` (optional `lines` `1..10000` and `after` cursor, selected via `| limit name <name>` or positional `<name>`), `monitor container log` (streaming over SSH/CLI; one-shot sample of newest 100 rows on REST, gRPC, MCP, and web), `show container network list`, `show container interface list`, `show container image list`, `show container store` (live `caps-enforced` from `projquota.Probe`), `show container volume list`, `create container image reference`, `update container image name`, `update container image rollback name`, `delete container image digest`, `delete container image all`, `delete container volume name`, and `clear container layer name`. Container shells enter running containers under entry design A1 (`runc-03-refuse-setns.patch` rewritten and `runc-07-second-process-start.patch`): sealed runtime binary, disposable locked OS thread joining non-mount namespaces (never `m0`), non-dumpable child with `CLONE_FS` unshared joining `_ZE_CONTAINER_MNTNS_FD`, `/proc/<initPid>/mountinfo` `devpts` verification, verified PTY master handoff (`S_IFCHR`, `TCGETS`, `TIOCGPTN`), `CAP_SYS_PTRACE`/`all` refusal, `session-start`/`session-end` audit without keystrokes, and `container shell` limits (`idle-timeout` `30..86400` s default `900`, `absolute-timeout` `60..86400` s default `28800`, `session-limit` `1..16` default `4`, daemon cap `16`). The six spanning runtime doctor checks (`container-image-absent` order `806`, `container-restarting` order `807`, `container-store-orphan` order `808`, `container-session-process-survived` order `809`, `container-terminal-refused` order `810`, `container-unhealthy` order `811`) register report-bus event codes, and `metrics.go` exports `ze_container_instances`, `ze_container_instance_running`, `ze_container_instance_restarts_total`, `ze_container_instance_last_exit_status`, `ze_container_instance_healthy`, `ze_container_instance_health_checks_total`, `ze_container_shell_sessions_open`, `ze_container_shell_sessions_started_total`, `ze_container_shell_sessions_ended_total`, `ze_container_shell_bytes_in_total`, and `ze_container_shell_bytes_out_total` alongside `ze_container_instance_oom_kills_total`. Periodic report-only `health-check` probes (`command`, `interval`, `timeout`, `retries`, optional `start-period`) reuse A1 piped entry (`startPipedProcess`) with 4 KiB per-stream bounded capture, `-pgid` `SIGKILL` on timeout/cancel, `250 ms` pipe-drain grace, live reload without restart, ephemeral in-memory state, `traceCapableGrant` refusal, and zero operator shell session slots. Operator guides: `docs/guide/containers.md` and `docs/guide/container-shell.md`; operator-surface design: `docs/architecture/container/operator-surface.md`. The image store enforces ext4 project-quota caps on writable layers (`storage`, `1..1048576` MiB, default `256` MiB) and persistent volumes (`volumes/<instance>/<volume>/`, mode `0700`, default `64` MiB) using project IDs allocated from `meta/container/project-id`, exposes live `caps-enforced` and `projquota.ReadUsage` reporting in `StoreTotals`/`ListVolumes`/`InstanceStoreDetail`, registers `container-quota` (order `791`, `CONFIG_QUOTA`), `container-storage-quota` (order `792`, `doctor-container-storage-quota-{unavailable,unknown}`), and `container-storage-usage` (order `812`, `doctor-container-storage-full`), and provides `registry trust-anchor` (`ze:reference "pki-ca"` resolved lazily via `pki.ParseJSON` into isolated `*x509.CertPool`s), `store largest-image` (`1..65536` MiB, default `1024` MiB), report-bus emission/clearing for the six fetch event codes, and non-mutating read-only/unwritable store root checks. Docker and live registry interop tests (`TestRegistryInteropDistribution`, `TestRegistryInteropRedis`, `TestRegistryLivePublicPull`) remain deferred post-release (`spec-container-9-registry-interop.md`). `test/container/` holds 104 promoted `.ci` functional tests (including 22 network tests promoted in `5664588467`, verifying bridged same-network filtering on Linux `7.3.0-ze`, 8 Phase 9 image-store tests: `container-image-fetch-external-plugin.ci`, `container-image-update-rollback.ci`, `container-image-delete-in-use-refused.ci`, `container-layer-clear.ci`, `container-volume-survives-update.ci`, `container-volume-delete.ci`, `container-registry-trust-anchor-unknown-refused.ci`, and `container-registry-password-obfuscated.ci`, 16 shell tests: `container-shell-*.ci`, and 5 health-check tests: `container-health-check-*.ci`). Root integration verification in `internal/plugins/container/` includes 6 libcontainer tests (`TestPatchedLibraryRefusesAParentDeathSignal`, `TestPatchedLibraryStartsSecondProcessInContainer`, `TestContainerInitRunsFromASealedBinary`, `TestContainerInitFootprintIsBelowTheMemoryFloor`, `TestShellRunsFromASealedBinary`, and `TestNoDaemonThreadStaysInContainerNamespaces`), image store verification includes `TestFetchPublishedRedisImage`, `TestApplyOtherOwnersKept`, `TestApplyXattrFileCapabilityKept`, and `FuzzApplyLayerNeverEscapesRoot`, and the appliance boot proof is `test/appliance/appliance-container-qemu.ci` (`./le test qemu container-boot`).

## Fleet management

### Fleet Management

*Complete · Experimental · daemon · 49 tests*

Centralized configuration distribution over TLS with SHA-1 hash-chain drift detection and deterministic diff-based resync (with full-replay fallback), a hub registry of managed device sessions, configuration state, hardware inventory, component health, bounded dual-resolution metric history, hub-derived fleet alarms with same-device cause hiding and bounded episode history, fleet tasks with one result for each device, and opt-in hub-to-device operational command relay (single-device reads, state changes, help, label group reads, monitor streaming, and on-request inner-line completion).
