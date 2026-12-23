# Spec: service-listener-one-off-defects

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P1 |
| Subsystem | mgmt-security |
| Release reason | Shipped listeners depart from RFC 9325, which Ze claims for MCP and DNS over TLS. The gNMI listener lets a client that did not log in make Ze hold up to 16 MB for each request. BFD can bind its socket to another VLAN than the one configured. A login is accepted on a RADIUS answer that RFC 2865 says to reject or discard. The BMP receiver, and a looking glass in `open` mode, answer without a login on every address of the router when the configuration names no address |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-23 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Seven defects found on 2026-12-23. Six are in how Ze opens a service socket, what
it accepts on that socket before a login, and what it tells the operator when it
refuses. The other, number 6, is in what Ze accepts from a RADIUS server that
answers a login. In most of them one listener has a guard that another listener lacks.
Each was read at the code and none was run, so each needs a red test first.

1. **TLS rules.** Ze's TLS listeners set the lowest version, the certificate and
   the key-exchange groups. They set no cipher suites and no application protocol
   (ALPN). `NewTLSConfig` (`internal/core/selfcert/selfcert.go`) serves the web
   and the DNS listeners. `loadMCPTLSConfig` (`cmd/ze/hub/service_mcp.go`) serves
   MCP. The looking glass, gNMI, the gRPC API, the plugin hub and the fleet
   listener build their own. RFC 9325 (`standards/rfc/full/rfc9325.txt`):
   - Section 4.2: a suite that uses CBC "SHOULD NOT be used unless the
     encrypt_then_mac extension [RFC7366] is also successfully negotiated". Go's
     TLS 1.2 defaults accept ECDHE with AES-CBC.
   - Section 3.8: TLS implementations MUST support ALPN.
   - Section 3.1.1: an implementation of TLS 1.3 "MUST prefer to negotiate TLS
     1.3 over earlier versions of TLS". No test checks it.
2. **Claims wider than their proof.** `AssertBCP195`
   (`internal/test/tlsprobe/bcp195.go`) checks none of those three rules. Two
   tests that use it say in their names that the listener negotiates only BCP 195
   suites. The verdict of RFC9728-7.1-2 is `weak` for this reason. RFC7858-8-1
   rests on the same assertion and needs a new judgment.
3. **gNMI metadata.** `Serve` (`internal/component/gnmi/server.go`) sets no limit
   on the metadata of a request. The gRPC API
   (`internal/component/api/grpc/server.go`) sets 16 KiB, because a client sends
   metadata before Ze checks its credential. grpc-go accepts 16 MB when no limit
   is set.
4. **Device name longer than 15 bytes.** Linux cuts such a name in
   `SO_BINDTODEVICE` and reports no error. BFD
   (`internal/component/bfd/transport/udp_linux.go`) does not check the length, so
   a session on `enp129s0f0np0.1000` can bind `enp129s0f0np0.1`. The TFTP, DHCP
   and image servers refuse the name. The DHCP server's reload then gives the fix
   "name an interface that exists", and `ze doctor` says that the interface is not
   found. Neither gives the length as the cause.
5. **One refusal reported twice.** `ze config validate` refuses an enabled DNS
   resolver with no permitted address twice: `validateResolverAccess` and
   `verifyResolverConfig` (`internal/plugins/dnsresolver/`) both ask
   `requireAddress`. The plugin verifiers of the DNS resolver and the TFTP server
   also parse again a list member that the reference walk already refused. The
   DHCP server splits the two checks.
6. **RADIUS attribute with no value.** Ze accepts a login when the
   Access-Accept holds an empty Chargeable-User-Identity (type 89).
   `attributeLengths` (`internal/component/radius/attribute_length.go`) gives a
   length to every other attribute type that Ze declares, and marks this one
   `unknown`, because `standards/rfc/full` has no text of RFC 4372. RFC 2865
   Section 5 says that an Access-Accept with an attribute of an invalid length
   "MUST either be treated as an Access-Reject or else silently discarded". The
   verdict of RFC2865-5-6 is `weak` for this reason.
7. **Every address by default, with no login.** `ai/META-DECISIONS.md`, "Code and
   dependencies", says that a service that answers without a login names every
   interface it listens on, and that Ze refuses a configuration that leaves such
   a setting out. The TFTP, DHCP and image servers do this with
   `listen-interface`. Two services do not:
   - The BMP receiver never asks for a login. A `server` entry with no `ip`
     listens on `0.0.0.0` (`ze-bmp-conf.yang`). An empty `server` list opens
     nothing.
   - The looking glass asks for no login in `open` mode. A `server` entry with no
     `ip` listens on `0.0.0.0` (`ze-lg-conf.yang`), and so does an enabled
     looking glass with an empty `server` list.

   The fix is a refusal that names what to set. Prometheus needs no change: its
   default is `127.0.0.1`. `ze update serve` has no configuration to refuse, but
   it listens on every address (`:8080`) when the command names none, so it is an
   open question under `## Known Limitations`.

Existing specs checked first:

- No spec owns defect 7. `plan/release/fixes/spec-yang-defaults-applied-once.md`
  changes where Ze reads the default address of these two services, and keeps
  the default. The two specs must agree on the order they land.
- `plan/post-release/features/spec-crypto-policy.md` lets an operator select the
  algorithms. This spec corrects the defaults and adds no setting.
- `plan/release/fixes/spec-pki-certificate-issuance-rfc5280.md` owns the
  certificates Ze issues, not the TLS session.
- `plan/release/fixes/spec-network-services-one-off-defects.md` owns when a
  listener binds, not the length of a device name.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/pki/tls-listeners.md` - the certificate of each TLS listener
  → Constraint: a reload that cannot serve its TLS configuration is refused, and one bad endpoint never stops the others at start
- [ ] `docs/architecture/dns/secure-transports.md` - "TLS policy is BCP 195" says that Go's default suites are enough
  → Constraint: this section is wrong for ECDHE with AES-CBC and changes with AC-1
- [ ] `docs/architecture/api/architecture.md` - the decisions that gRPC and gNMI give nothing to a caller that did not log in
- [ ] `docs/architecture/bfd.md` - the device a BFD socket binds
- [ ] `docs/architecture/dns/lan-resolver.md` - the source lists of the DNS resolver
- [ ] `docs/architecture/provisioning/image-server.md` - an enabled image server names the interfaces it listens on
  → Constraint: a list of permitted sources does not replace the interface
- [ ] `docs/architecture/web-interface.md` - the looking glass is a public service that needs neither TLS nor a login in `open` mode
  → Constraint: AC-11 asks for a named place to listen, and adds no TLS or login to `open` mode

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc9728.md` - RFC9728-7.1-2: follow BCP 195
- [ ] `standards/rfc/short/rfc7858.md` - RFC7858-8-1: follow BCP 195
- [ ] `standards/rfc/short/rfc2865.md` - RFC2865-5-6: an answer with an attribute of an invalid length is a reject or is discarded

**Key insights:**
- One listener has the guard and its sibling does not. The first design step is
  to list every listener for each guard.

## Current Behavior (MANDATORY)

**Source files read:** on 2026-12-23
- [ ] `internal/core/selfcert/selfcert.go` - `NewTLSConfig` sets the certificate, TLS 1.2 as the minimum and the key-exchange groups
- [ ] `cmd/ze/hub/service_mcp.go` - `loadMCPTLSConfig` sets the same three from two files
- [ ] `internal/test/tlsprobe/bcp195.go` - `AssertBCP195` offers one ECDHE AES-GCM suite and a table of forbidden suites; the table holds no ECDHE suite with AES-CBC
- [ ] `internal/component/gnmi/server.go` - `Serve` gives grpc-go the interceptors and the TLS credentials only
- [ ] `internal/component/api/grpc/server.go` - gives grpc-go `MaxHeaderListSize` of 16 KiB
- [ ] `internal/component/bfd/transport/udp_linux.go` - gives the device name to `SO_BINDTODEVICE` with no length check, for IPv4 and for IPv6
- [ ] `internal/component/iface/listen_device.go` - `ListenDevice` and `LongListenDevice` refuse a name longer than 15 bytes; `listenLengthError` gives the cause and the fix
- [ ] `internal/component/iface/doctor_linux.go` - reports "ethernet interface not found" for every device missing from sysfs
- [ ] `internal/plugins/dhcpserver/register.go` - `listenInterface` refuses the long name, and `bindListenersWithIssues` adds the fix for an absent interface
- [ ] `internal/plugins/dhcpserver/doctor.go` - `dhcpNotFound` gives no cause
- [ ] `internal/plugins/dnsresolver/source_access.go` - `validateResolverAccess` asks `requireAddress`
- [ ] `internal/plugins/dnsresolver/register.go` - `verifyResolverConfig` runs the whole parse, which asks it again
- [ ] `internal/component/radius/attribute_length.go` - `InvalidAttributeLength` judges each attribute of an answer by its row in `attributeLengths`; `Allows` accepts any length for the one row marked `unknown`, Chargeable-User-Identity
- [ ] `internal/component/bgp/plugins/bmp/yang/ze-bmp-conf.yang`, `internal/component/lg/yang/ze-lg-conf.yang` - each refines the `ip` of a `server` entry to the default `0.0.0.0`
- [ ] `internal/component/bgp/plugins/bmp/receiver.go` - `wantedListeners` completes an entry with no `ip` from that default
- [ ] `internal/component/config/loader_extract.go` - `extractLGServerList` does the same, and gives an empty list the default endpoint
- [ ] `internal/plugins/imageserver/listen_interface.go` - `errNoListenInterface` and `validateImageServerTree` refuse an enabled server that names no interface

**Behavior to preserve:**
- A TLS 1.2 client with an ECDHE AEAD suite, and a TLS 1.3 client, still connect.
- A device name of 15 bytes still binds.
- The reload of the daemon refuses every configuration it refuses today.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Shared server TLS configuration | `internal/core/selfcert/selfcert.go` (`NewTLSConfig`, `DefaultCurvePreferences`) | Serves the web and the DNS listeners | Candidate to extend. Design decides which listeners share it |
| TLS probe | `internal/test/tlsprobe/bcp195.go` (`AssertBCP195`, `Offer`) | Offers suites that Go's client cannot offer | Extends: a probe for each of the three rules |
| Metadata limit | `internal/component/api/grpc/server.go` (`headerOctetsMax`) | Limits the metadata of a gRPC API call | Extends to gNMI |
| Device name for a listener | `internal/component/iface/listen_device.go` (`ListenDevice`, `LongListenDevice`) | Refuses a device name Linux would cut | Extends to BFD, the DHCP reload message and the doctor checks |
| RADIUS attribute lengths | `internal/component/radius/attribute_length.go` (`attributeLengths`, `InvalidAttributeLength`) | Refuses an answer whose attribute has a length its RFC does not allow, for the operator login and the subscriber login | Extends: the row of Chargeable-User-Identity gets its length |
| Refusal of a server that names no interface | `errNoListenInterface` in `internal/plugins/tftpserver`, `internal/plugins/dhcpserver` and `internal/plugins/imageserver` | Refuses the configuration with the command that fixes it. A start leaves out only that service | Extends to the BMP receiver and the looking glass. Design decides what they name |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- AC-1 to AC-5: a TCP connection from a client that did not log in.
- AC-6 to AC-8, AC-10 and AC-11: a configuration, through `ze config validate`, a reload, the start or `ze doctor`.
- AC-9: an Access-Accept from a configured RADIUS server.

### Transformation Path
1. A client's TLS handshake is answered from the listener's TLS configuration, before any login.
2. grpc-go reads the metadata of a gNMI request, then Ze's interceptor checks the credential.
3. Ze resolves an interface name to a device name, then gives it to the socket.
4. The tree validators and the plugin verifiers each read the configuration, and `ze config validate` prints the errors of both.
5. Ze checks the length of each attribute in a RADIUS answer, then accepts or refuses the login.
6. Ze completes a `server` entry that names no `ip` from the default in the YANG module, then opens the socket on that address.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Client ↔ Ze | TLS handshake, gRPC metadata | No |
| Ze ↔ Linux | `SO_BINDTODEVICE` | No |
| RADIUS server ↔ Ze | Access-Accept attributes | No |

### Integration Points
- The mechanisms under `## Existing Mechanisms`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No duplicated functionality (extends existing, does not recreate) | No | Owed at design |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Go accepts ECDHE with AES-CBC in TLS 1.2 when `CipherSuites` is not set | The Go 1.27.5 source: `crypto/tls/cipher_suites.go` lists the four suites as secure and `defaults.go` disables others | AC-1 has no defect to fix | A probe of a running listener | unvalidated |
| A-2 | grpc-go accepts 16 MB of metadata when no limit is set | The comment beside `headerOctetsMax` in the gRPC API, and the vendored grpc-go | AC-5 has no defect to fix | A request to a running gNMI listener | unvalidated |
| A-3 | RFC 4372 Section 2.2 gives Chargeable-User-Identity a Length of at least 3, so at least 1 octet of value | The note of the RFC2865-5-6 verdict, whose auditor read the RFC online | The limit in AC-9 changes to the number the RFC gives | The full text of RFC 4372, added to `standards/rfc/full` before the code | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A client in the field offers only the suites AC-1 refuses | Its handshake fails after an upgrade | The release note names the suites |
| R-2 | A client offers an ALPN name the listener does not know, and Go refuses the handshake | A client that worked before gets "no application protocol" | Design lists the names each kind of client sends |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A TLS client connects to the MCP listener | → | `loadMCPTLSConfig` | `TestRFC9728MCPListenerNegotiatesOnlyBCP195Suites`, extended |
| A TLS client connects to the DNS over TLS listener | → | `NewTLSConfig` | `TestRFC7858DoTNegotiatesOnlyBCP195Suites`, extended |
| A gNMI client sends a request | → | `Serve` | `TestGNMIRefusesOversizedMetadata` |
| A configuration with a BFD session | → | the BFD UDP transport | `TestBFDRefusesLongDeviceName` |
| `ze config validate` | → | the DNS resolver's two checks | `test/parse/dns-resolver-access-refused-once.ci` |
| A RADIUS server answers an operator login | → | `InvalidAttributeLength` | `TestEmptyChargeableUserIdentityRejectsTheLogin` |
| A RADIUS server answers a subscriber login | → | `InvalidAttributeLength` | `TestEmptyChargeableUserIdentityRefusesTheLogin` |
| `ze config validate` | → | the refusal of the BMP receiver | `test/parse/bmp-receiver-names-no-address.ci` |
| `ze config validate` | → | the refusal of the looking glass | `test/parse/lg-open-names-no-address.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A TLS 1.2 client offers each TLS listener only ECDHE suites with AES-CBC | The handshake fails with an alert. The same client with an ECDHE AEAD suite connects | Design decides for a listener that must serve an older client |
| AC-2 | A client offers ALPN to each TLS listener | The listener selects the protocol it serves | A client that offers no ALPN still connects, unless design decides otherwise |
| AC-3 | A client offers TLS 1.3 and TLS 1.2 to each TLS listener | The session uses TLS 1.3 | A client that offers only TLS 1.2 gets TLS 1.2 |
| AC-4 | `AssertBCP195`, the tests that call it, and the verdicts of RFC9728-7.1-2 and RFC7858-8-1 | The assertion checks the rules of AC-1 to AC-3, each with a red run, and both requirements are judged again | None |
| AC-5 | A gNMI client that did not log in sends more metadata than the limit | gNMI refuses the request at the limit of the gRPC API. A login with a long token still works | None |
| AC-6 | A BFD session names an interface whose device name is longer than 15 bytes | Ze opens no BFD socket on another device. The refusal gives the device, the limit and the fix | None |
| AC-7 | The DHCP server's reload and `ze doctor` meet such a name | Each message gives the length as the cause, with a fix that ends it | An interface that is absent for another reason keeps its message |
| AC-8 | `ze config validate` reads a DNS resolver with no permitted address, and a DNS resolver or a TFTP server with a bad list member | Each fault gives one error with its fix | Two different faults in one list give two errors |
| AC-9 | An Access-Accept with an empty Chargeable-User-Identity, for an operator login and for a subscriber login | Ze refuses the login and names the attribute and the fix, as for every other attribute of a wrong length. The implementer first adds the full text of RFC 4372 and checks the length there. RFC2865-5-6 is judged again | A value of 1 octet or more is accepted. A type that `dict.go` does not declare is still ignored, because RFC 2865 Section 5 lets a client ignore an unknown type |
| AC-10 | An enabled BMP receiver has a `server` entry that does not name where it listens | `ze config validate`, a commit and a reload refuse it, and the refusal gives the entry and the command that fixes it. A start leaves out only the BMP receiver and reports it | A receiver that is not enabled. An empty `server` list, which opens nothing. An entry that names where it listens, on several addresses or interfaces |
| AC-11 | An enabled looking glass in `open` mode has a `server` entry that does not name where it listens, or has no `server` entry | The same as AC-10, for the looking glass. A looking glass that an environment variable starts follows the same rule | A looking glass that is not enabled. An entry that names where it listens, over HTTP or HTTPS. Design decides for `secret` and `user` mode, which ask for a login |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestRFC9728MCPListenerNegotiatesOnlyBCP195Suites`, `TestRFC7858DoTNegotiatesOnlyBCP195Suites` (existing, extended) | AC-1 to AC-4 for the two listeners Ze claims BCP 195 for | |
| `TestEveryTLSListenerFollowsTheSharedPolicy` | AC-1 to AC-3 for the other TLS listeners | |
| `TestGNMIRefusesOversizedMetadata` | AC-5 | |
| `TestBFDRefusesLongDeviceName` | AC-6, on Linux, with a 15-byte name as the control | |
| `TestDHCPReloadNamesTheLongDeviceName`, `TestDoctorNamesTheLongDeviceName` | AC-7 | |
| `TestEmptyChargeableUserIdentityRejectsTheLogin`, `TestEmptyChargeableUserIdentityRefusesTheLogin` | AC-9 for the operator login and the subscriber login, tagged RFC2865-5-6, with a value of 1 octet as the control | |

`TestAttributeOfAnUnknownLengthIsNotJudged`
(`internal/component/radius/rfc2865_attribute_length_test.go`) asserts that Ze
accepts an empty Chargeable-User-Identity. AC-9 changes that assertion, so the
change goes to the independent test judge (`ze-test-judge`) first. Its other half,
a type that Ze does not declare, stays.

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Device name, in bytes | 1-15 | 15 | 0 | 16 |
| gNMI metadata, in bytes | 0-16384 | 16384 | N/A | 16385 |
| Chargeable-User-Identity value, in octets (A-3) | 1-253 | 253 | 0 | N/A: the Length octet cannot give more |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `dns-resolver-access-refused-once` | `test/parse/dns-resolver-access-refused-once.ci` | AC-8: the operator reads one error for one fault | |
| `bmp-receiver-names-no-address` | `test/parse/bmp-receiver-names-no-address.ci` | AC-10: the operator enables the BMP receiver, does not say where it listens, and reads what to set | |
| `lg-open-names-no-address` | `test/parse/lg-open-names-no-address.ci` | AC-11: the same for a looking glass in `open` mode, with an entry and with an empty list | |
| `start-leaves-out-listener-with-no-address` | `test/ui/start-leaves-out-listener-with-no-address.ci` | AC-10, AC-11: Ze starts without the two services and reports each with its fix | |

## Subsystems changed

- `internal/core/selfcert` - the shared TLS configuration (AC-1 to AC-3)
- `cmd/ze/hub` - the TLS configuration of MCP (AC-1 to AC-3)
- `internal/test/tlsprobe` - the probes (AC-4)
- `internal/component/gnmi` - the metadata limit (AC-5)
- `internal/component/bfd/transport` - the device name check (AC-6)
- `internal/component/iface` - the doctor message (AC-7)
- `internal/plugins/dhcpserver` - the reload and doctor messages (AC-7)
- `internal/plugins/dnsresolver` - one check for each refusal (AC-8)
- `internal/component/radius` - the length of Chargeable-User-Identity (AC-9)
- `internal/component/l2tp/plugins/authradius` - the test of the subscriber login (AC-9)
- `internal/component/bgp/plugins/bmp` - the refusal and the YANG default (AC-10)
- `internal/component/lg` - the refusal and the YANG default (AC-11)
- `internal/component/config` - the default endpoint of an empty looking-glass list, and `ze.looking-glass.listen` (AC-11)

Design adds the directory of each other TLS listener that changes, and the TFTP
server if AC-8 changes its verifier.

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- write the wiring tests and see each one red at HEAD. A row that is not red leaves this spec with its evidence.
2. **Phase: TLS** -- AC-1 to AC-4, then judge the two requirements again.
3. **Phase: gNMI, device names and messages** -- AC-5 to AC-8.
4. **Phase: RADIUS** -- AC-9: add the text of RFC 4372, then the length, then judge RFC2865-5-6 again.
5. **Phase: named listeners** -- AC-10 and AC-11, with the pages that state the old default.

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1 to AC-11 all demonstrated
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output): `./le test unit pkg path <dir>/` for each directory under `## Subsystems changed`, and `./le test functional parse`
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `library-default-left-in-place.md` | 2026-12-23 | AC-1 to AC-4: TLS listeners keep Go's TLS 1.2 suites and set no ALPN |
| `guard-added-to-one-half-of-a-pair.md` | 2026-12-23 | AC-5: gNMI has no metadata limit |
| `guard-added-to-one-half-of-a-pair.md` | 2026-12-23 | AC-6: BFD binds a device name longer than 15 bytes with no check |
| `guard-added-to-one-half-of-a-pair.md` | 2026-12-23 | AC-7: DHCP server reload and `ze doctor` do not give the length as the cause |
| `guard-added-to-one-half-of-a-pair.md` | 2026-12-23 | AC-8: `ze config validate` reports one source-list refusal twice |

## Known Limitations

- The design is not written. The choice of cipher suites, the ALPN name of each
  listener and the listeners that share one configuration are open.
- AC-10 and AC-11: design decides whether an address, an interface or either
  says where a service listens, and whether a written `0.0.0.0` or `::` is
  enough. It starts from `listen-interface` of the TFTP, DHCP and image servers.
- `ze update serve` and the daemon command `update serve start` answer without a
  login, on every address when the command names none
  (`updateServeListenDefault`, `internal/plugins/update-cmd/cmd/serve.go`).
  Design decides whether the rule of defect 7 covers a command.
- `standards/rfc/short/` has no summary of RFC 9325. Design decides whether this
  work needs one.
