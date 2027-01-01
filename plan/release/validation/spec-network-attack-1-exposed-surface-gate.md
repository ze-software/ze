# Spec: network-attack-1-exposed-surface-gate

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | tooling |
| Priority | P2 |
| Subsystem | evidence |
| Release reason | The attacks before the first release need a complete target list, and a listener added later must not escape them. |
| RFC gaps | - |
| Depends | - |
| Phase | 3/3 |
| Handoff | - |
| Updated | 2027-01-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**List every place where Ze reads network input before it knows who sent it,
and refuse a new one that has no attack.** Child of
`plan/release/validation/spec-network-attack-0-umbrella.md`.

"Before it knows who sent it" includes:

- a service before login: web, REST, gRPC, gNMI, MCP, SSH, looking glass, metrics;
- a protocol before its peer is authenticated: IKE before IKE_AUTH completes, LDP discovery and session setup, BGP before OPEN is accepted, L2TP, PPPoE discovery and PPP before authentication;
- a protocol with no authentication, or with authentication turned off: DHCP, router advertisements, DNS, TFTP, NTP, VRRP, OSPF, IS-IS, BFD, RSVP-TE;
- replies to requests that Ze sent: RADIUS, TACACS+, DNS, NTP, DHCP client, IRR and HTTP fetches.

Each entry states:

| Field | Content |
|-------|---------|
| Entry point | The function that reads the bytes |
| Transport | UDP, TCP, raw IP, Ethernet, and the port or protocol number |
| Default | Listens in the default setup, or only when configured |
| Trust gate | The check after which the sender is authenticated, or none |
| State kept | What one unauthenticated message can make Ze store, and its limit |
| Work done | Which goroutine handles it, and what else waits for that goroutine |
| Limit | The timeout, size, rate and connection limits that apply |
| Attack | The fuzz target and the campaign of child 4 |

The "Work done" field finds freezes by reading. For example, the comments in
`internal/component/ike/engine/cert_payload.go` say that a half-open handshake
runs on the one dispatch goroutine, so a slow step there delays every IKE peer.

## Required Reading

### Architecture Docs
- [ ] `ai/patterns/registration.md` - how listeners and services register
  → Constraint: derive the list from registrations and source, not from memory
- [ ] `docs/architecture/security/07-exposed-network-services-and-tls.md` - the exposed services known today

**Key insights:**
- Many raw-socket readers are plugin code with no common registration, so registrations alone do not give a complete list.

## Current Behavior (MANDATORY)

**Source files read:** (2026-12-31, by search; read each reader in full at design)
- [ ] `internal/plugins/ldp/register.go` `readDiscoveryLoop` and `internal/plugins/ldp/session.go` - UDP discovery and the TCP session reader
- [ ] `internal/plugins/dhcpserver/register.go` `dhcpServe` - one read loop for each listener
- [ ] `internal/component/ike/engine/apply.go` - `dispatchInbound` and `dispatchNATTInbound`, one goroutine for each transport
- [ ] `internal/component/web/server.go` - header and idle timeouts are set; no whole-request read timeout is set
- [ ] `internal/component/api/rest/server.go` - header, read, write and idle timeouts are set

**Behavior to preserve:** all runtime behavior. This spec adds a check and a list.

**Behavior to change:** a change that adds an unauthenticated reader without an entry is refused.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Listener conflict check | `internal/component/config/listener.go`, `internal/component/doctor/checks_listener.go` | Knows the configured listeners | Extends: one source for the entries it covers |
| Fuzz discovery | `internal/le/test/fuzz/discover.go` | Finds each native fuzz target | Extends: the check resolves each named target through it |
| Release surface inventory | `plan/release/validation/spec-release-audit-1-surface-inventory.md` | Lists user-visible surfaces for the audit | Does not replace it: this list is narrower and stays checked |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Ze's Go source for a Linux build with every feature compiled in.

### Transformation Path
1. Find each call that opens a socket for input or reads from one.
2. Compare each result with the declared entries.
3. Refuse a reader with no entry, an entry with no reader, and an entry whose named attack does not exist.

### Changed-Wire Census

No wire changes. The check reads Go source and prints an answer. It opens no socket, writes no file, and changes no message, configuration or stored format. Its answer types (`Finding` and the list, `internal/le/arch/exposedsurface/report.go`) are new, and nothing in the repository decodes them.

**Search evidence:** Searched `internal/`, `cmd/`, `pkg/`, `test/`, `docs/` and `plan/` for `exposedsurface`, `exposed-surface` and `EachShippedFile`. Positive controls found: the registration in `internal/le/register.go`, the stage in `internal/le/verify/engine/stages.go`, which reads the exit code, and the shared file walk in `internal/le/arch/nameresolution/nameresolution.go`.

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Source analysis can find every socket reader | Sockets are opened through `net`, `x/net` and `x/sys/unix` | The check also compares sockets that a running lab daemon holds | Compare the list with the open sockets of a daemon with every service on | partly wrong: a plain `Read` on a connection Ze dials is not found, and `docs/architecture/module-tiers.md` says so |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | The check flags tests, tools and outgoing connections | Many exemptions | Limit it to packages linked into `ze`; an exemption states its reason |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `./le` check run by the commit and CI gates | → | the comparison of readers and entries | `TestExposedSurfaceRefusesUndeclaredReader` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | The current tree | The check passes and prints each entry with every field filled | Readers in test-only packages: they do not ship |
| AC-2 | A new UDP reader in a plugin, with no entry | The check fails, names the file and function, and gives the command that adds an entry | None |
| AC-3 | An entry whose fuzz target was renamed | The check fails and names the entry and the missing target | None |
| AC-4 | A lab daemon with every service enabled | Each socket it reads from matches an entry | Sockets that the kernel or VPP owns, named as such |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestExposedSurfacePassesTheTree` | AC-1 | pass |
| `TestExposedSurfaceRefusesUndeclaredReader` | AC-2 | pass |
| `TestExposedSurfaceRefusesMissingAttack` | AC-3 | pass |
| `TestExposedSurfaceMatchesLiveSockets` | AC-4, in the Linux lab | open: needs the lab of child 2 |

## Subsystems changed
- `internal/le` - the check; design chooses the package beside the existing source checks
- `docs/architecture/security` - the exposed-services page points to the generated list

## Design presentation

### Choices for Thomas

None. The list is internal, and the check follows the existing `./le` checks.

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** - the `./le` entry point and a failing test for an undeclared reader.
2. **Phase: Inventory** - read each reader in full and fill its entry. Send a suspected freeze or missing limit to child 4 at once.
3. **Phase: Live comparison** - compare the list with the sockets of a running daemon.
