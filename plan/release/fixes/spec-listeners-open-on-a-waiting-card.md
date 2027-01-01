# Spec: listeners-open-on-a-waiting-card

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P1 |
| Subsystem | forwarding |
| Release reason | After a start, a service on an IPv6 address of the router can stay down, because it opens its socket in the second in which Linux does not let it use the address. With a card that waits for its firewall rules, it stays down for certain |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

A service opens its listener on an IPv6 address that the router holds, also when the card of that address is off, or has just gone on.

Linux refuses to open a socket on such an address until it has looked for a duplicate of it. The main session measured it on 2027-01-01, on Linux 7.4.0-ze, with TCP on a `veth`: refused while the card is off, and for 1.09 seconds after it goes on. IPv4 opens at once, and IPv6 opens at once with `IPV6_FREEBIND`. The table of the measurement is in `plan/release/fixes/spec-cards-wait-for-their-rules.md`, "A listener before its card is on".

What an operator sees today, by reading, with the REST server on the IPv6 address of `uplink`: after a start the server can be down, and the log says that the address cannot be assigned. Nothing tries again. A commit that adds the address and the server together can be refused for the same reason.

That spec settles the rule, and applies it in `vrfnet.Listen`: open the listener as today; when the kernel says that the address cannot be used, and an interface of the same network instance holds it, open it again with the option. When no interface holds it, the refusal stays, so a wrong address is still found at the commit. SSH, the web server, the looking glass, gNMI, gRPC, MCP and telemetry get it there. These services do not use `vrfnet.Listen`, by reading on 2027-01-01:

| Service | Where its socket is opened | Protocol |
|---------|----------------------------|----------|
| REST | `internal/component/api/rest/server.go` `listen`, `Reconfigure` | TCP |
| The hub for managed routers, and the acceptor of external plugins | `internal/component/plugin/ipc/tls.go` `StartListeners` | TCP |
| The BMP receiver | `internal/component/bgp/plugins/bmp/receiver.go` `bindReceiverListeners` | TCP |
| GeoDNS | `internal/core/dnsserver` `Manager`, with its `Freebind` option off (`internal/plugins/geodns/server.go` `newServerManager`) | UDP and TCP |
| BFD | `internal/component/bfd/transport/udp.go` `Start` | UDP |
| L2TP | `internal/component/l2tp/listener.go` `Start` | UDP |

The design has to settle:

- The form of the shared helper. BFD and L2TP set options of their own on the socket before the bind, and BFD binds it to a device.
- Whether the kernel treats UDP, and a socket bound to a device, as it treats TCP. Neither was measured.
- GeoDNS: the rule above, or the option without the question, as the DNS resolver and AS112 have it. The option alone accepts a wrong address in silence.
- The `ze doctor` checks that open the address of a listener themselves (`internal/component/doctor/checks_listener.go`, and the checks of BMP and GeoDNS). They must not report an address that the service can open.
- VPP. The measurement was made on the kernel alone.

`plan/release/fixes/spec-cards-wait-for-their-rules.md` needs this spec before its phase 2, in which the cards wait for their rules. The helper in `internal/core/vrfnet` is written by the spec that lands first.

## Required Reading

### Architecture Docs
- [ ] `plan/release/fixes/spec-cards-wait-for-their-rules.md` - "A listener before its card is on"
  → Decision: the option is used only for an address that an interface of the same network instance holds.
- [ ] `docs/architecture/dns/server-harness.md` - "Freebind", and "Boot binds leniently, a reload binds all or nothing"
  → Constraint: the option is off by default, and `ListenConfig` is exported so that a check opens an address as the service does.
- [ ] `docs/architecture/core-design.md` - "Design decisions"
  → Constraint: only the endpoint that cannot be served stays down, and a reload whose listener cannot be served is refused.

## Current Behavior (MANDATORY)

**Source files read:** design has not started. Each opener below was read, and nothing was run.
- [ ] `internal/component/api/rest/server.go` - `listen` opens each address once. The first failure closes the others
- [ ] `internal/component/plugin/ipc/tls.go` - `StartListeners` does the same. Its two callers are the hub for managed routers and the acceptor of external plugins
- [ ] `internal/component/bgp/plugins/bmp/receiver.go` - `bindReceiverListeners` opens the new addresses, or none of them
- [ ] `internal/plugins/geodns/server.go` - `newServerManager` leaves the `Freebind` option of the shared DNS harness off
- [ ] `internal/component/bfd/transport/udp.go` - `Start` sets its options on the socket, and the device, and then binds
- [ ] `internal/component/l2tp/listener.go` - `Start` sets `SO_REUSEPORT` and, for IPv6, `IPV6_V6ONLY`, and then binds

**Behavior to preserve:**
- An address that no interface of the instance holds is refused at a commit, and reported at a start.
- The options that BFD and L2TP set today.
- A listener on IPv4, or on every address, opens as today.

**Behavior to change:**
- A listener on an IPv6 address that the router holds opens before the kernel lets other sockets use the address.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The shared opener of listeners | `internal/core/vrfnet/vrfnet.go` `Listen` | Opens a TCP listener in a network instance | Extends: the services of the table use its rule. `plan/release/fixes/spec-cards-wait-for-their-rules.md` writes the rule for TCP |
| Bind of an address that is not there yet | `internal/core/dnsserver/freebind_linux.go` `ListenConfig` | Sets `IP_FREEBIND`, with no question | Extends: the option moves to `internal/core/vrfnet`, and both use it from there |
| Wait for an address | `internal/component/bgp/reactor/listen_wait.go` | BGP opens its listener when the kernel reports the address usable | Does not apply: it needs a worker in each service |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The address of a listener in the configuration, at a start and at a commit

### Transformation Path
1. The service reads its address and calls its opener. The opener asks the helper in `internal/core/vrfnet`. To be traced in design for each service

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Service ↔ kernel | A socket option before the bind | No |

### Integration Points
- To be named in design

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | UDP, and a socket bound to a device, are refused and accepted as TCP is | The measurement covers TCP with no device | BFD, L2TP and the UDP side of GeoDNS need another way | A test on Linux for both | unvalidated |
| A-2 | A socket that was opened with the option works as another one once the address can be used | AS112 and the DNS resolver use it in service | The listener opens and nobody reaches it | The same test, with a client that connects after the card goes on | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A wrong address is accepted in silence | A commit succeeds and the service is not reached | The helper asks first whether an interface holds the address |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A start with the REST server on an IPv6 address of a card that has just gone on | → | the opener of REST, and the helper | `test/plugin/listener-ipv6-address-not-usable-yet.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A start with each service of the table on an IPv6 address of `uplink`, whose card is off and goes on later | Each service listens, and answers when the kernel has checked the address | none: every service of the table has the fault |
| AC-2 | A commit that adds the address and the service together | The commit succeeds, and the service answers | L2TP, which opens its listeners only when Ze starts, as today |
| AC-3 | A service on an IPv6 address that no interface holds | It is refused at a commit and reported at a start, with the message of today | The DNS resolver and AS112, which accept an address that comes later, as today |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestListenersOpenOnAnAddressNotUsableYet` (Linux) | AC-1 and AC-3, one case for each opener of the table, UDP and a socket bound to a device included | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `listener-ipv6-address-not-usable-yet` | `test/plugin/listener-ipv6-address-not-usable-yet.ci` (`needs-linux`) | AC-1 and AC-2 for REST: an operator puts a service on the IPv6 address of a card and restarts the router | |

## Subsystems changed
- `internal/core/vrfnet` - the helper, for a socket with options of its own and for UDP
- `internal/core/dnsserver` - its listeners, which GeoDNS uses
- `internal/component/api/rest` - its opener
- `internal/component/plugin/ipc` - `StartListeners`
- `internal/component/bgp/plugins/bmp` - the opener of the receiver
- `internal/component/bfd/transport` - the bind of the UDP socket
- `internal/component/l2tp` - the bind of the UDP socket

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No new setting |
| Doctor check for runtime dependencies | Yes | The checks that open a listener's address use the same helper |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 12 | Internal architecture changed? | Yes | `docs/architecture/dns/server-harness.md`, and the page of each service that says how it binds. Design names them |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the failing functional test, and the measurement of `A-1`. Design writes the later phases, TCP first and then UDP

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1, AC-2 and AC-3 demonstrated
- [ ] The targeted tests pass: `./le test unit pkg path <dir>/` for each package under "Subsystems changed", and `./le test functional plugin`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (output pasted)
- [ ] Tests PASS (output pasted)
