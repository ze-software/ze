# Spec: iface-ipv6-expired-source-and-p2p-return

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Two RFC requirements the Linux kernel does not meet and Ze adds nothing for. Meeting them needs a design first, because a wrong rule cuts legitimate traffic, and a missing RFC feature may wait until after the first release (`ai/META-DECISIONS.md`, Goal and scope). Until then the rows are published as gaps |
| RFC gaps | RFC4862-5.5.4-7, RFC7084-4.1-2, RFC7084-4.1-1 |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-21 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Refuse two kinds of IPv6 packet that Linux sends and an RFC forbids, on the
interfaces Ze configures through the kernel backend.

| Row | The RFC | What Linux does |
|-----|---------|-----------------|
| RFC4862-5.5.4-7 | Section 5.5.4: "An invalid address MUST NOT be used as a source address in outgoing communications" | A socket bound to an autoconfigured address while it was valid goes on sending from it after the valid lifetime has passed and the kernel has removed the address |
| RFC7084-4.1-2 | Section 4.1: "In particular, point-to-point links MUST be handled as described in Section 3.1 of [RFC4443]." RFC 4443 Section 3.1: "In such a case, the packet MUST NOT be forwarded back onto the arrival link." | A packet that arrives on a point-to-point link for another address of the subnet of that link is forwarded back onto it, and draws no Destination Unreachable with code 3 |

RFC7084-4.1-1 ("MUST implement ICMPv6 according to [RFC4443]") asks for all of
RFC 4443, so it is a gap for as long as the second row is.

No design is chosen. This skeleton records the facts, the mechanisms Ze already
has and the questions a design has to answer.

### Facts established on 2026-12-21

Observed on Ze's kernel, 7.3.0-ze. The kernel source was read in Linux 7.3.4,
the stable update of the 7.3 Ze ships, not at 7.3 itself.

| # | Fact | Source |
|---|------|--------|
| F-1 | After the valid lifetime, a datagram written to a socket bound before the expiry leaves from the expired address, and the write reports no error | Observed. Demonstrated by `TestRFC4862ExpiredAddressAsSource` |
| F-2 | A new socket cannot bind to the expired address, and the kernel does not choose it for a new flow | Asserted by `TestRFC4862ExpiredAddress` |
| F-3 | `udpv6_sendmsg` (`net/ipv6/udp.c`) takes the bound source with no check that it is still local. `ip6_dst_lookup_tail` (`net/ipv6/ip6_output.c`) selects a source only when none is set. `ipv6_del_addr` (`net/ipv6/addrconf.c`) touches no socket | `docs/architecture/linux-limitations.md`, LL-IPV6-BOUND-SOURCE-OUTLIVES-ADDRESS |
| F-4 | A packet injected on a TUN link for another address of its /64 came back on the link, with no Destination Unreachable | Observed. Demonstrated by `TestRFC7084PointToPointLinkReturnsNothing` |
| F-5 | `ip6_forward` (`net/ipv6/ip6_output.c`) treats a packet that leaves by its arrival device only as a reason to send a Redirect, then forwards it. It never asks whether the link is point-to-point | `docs/architecture/linux-limitations.md`, LL-IPV6-POINT-TO-POINT-RETURN |
| F-6 | No sysctl was found for either behavior | The kernel source above |
| F-7 | An nftables address-type `fib` lookup works on IPv6 in the output and forward hooks of Ze's kernel. The `socket` match is refused in the forward hook | `docs/architecture/firewall/table-ownership-and-shutdown-flush.md`, Facts, the rows on `lowerDestinationLocalMatch` and on `tproxy` |
| F-8 | Ze's kernel builds in the IPv6 reject and the IPv6 `fib` expressions (`CONFIG_NFT_REJECT_IPV6`, `CONFIG_NFT_FIB_IPV6`), and cannot destroy another process's socket on request (`CONFIG_INET_DIAG_DESTROY` is not set) | `deploy/kernel/runtime/runtime.require`; `/boot/config-7.3.0-ze` |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - registration, process boundary and compile tags
  → Constraint: a feature registers itself, and a plugin can run in another process
- [ ] `docs/features/interfaces.md`, "Reverse-path check" - the nearest existing feature
  → Constraint: each apply hands the backend the complete set, so a check that left the configuration is removed
- [ ] `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` - who may write an nftables table, and how it is removed
  → Constraint: Rule 2, a table name carries the `ze_` prefix. Rule 2b, its producer reserves the name
- [ ] `docs/architecture/iface/management.md` - the backend seam and where address lifetimes come from
  → Constraint: the kernel, not Ze, forms and expires autoconfigured addresses
- [ ] `docs/architecture/linux-limitations.md` - the two entries named above
  → Constraint: both are `unverified` until their functions are read at tag `v7.3`

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc4862.md` and `standards/rfc/full/rfc4862.txt`, Section 5.5.4
  → Constraint: the ban covers every outgoing communication, a socket bound earlier included
- [ ] `standards/rfc/short/rfc7084.md` and `standards/rfc/full/rfc7084.txt`, Section 4.1
  → Constraint: the row is met only by what RFC 4443 Section 3.1 describes
- [ ] `standards/rfc/full/rfc4443.txt`, Section 3.1 (no summary exists)
  → Constraint: the case excludes "one of the receiving router's own addresses", and its Destination Unreachable carries code 3

**Key insights:**
- Nftables rules look able to meet both rows on the kernel as it is. A-1 and A-2 say what is still unproven.
- The difficulty is what the rules must let through, not how to write them.

## Current Behavior (MANDATORY)

**Source files read:** (skeleton; design re-reads each one before any decision)
- [ ] `internal/component/iface/config_sysctl.go` - writes the autoconf, accept-ra and forwarding settings under which the kernel forms addresses and forwards
- [ ] `internal/plugins/iface/netlink/manage_linux.go` - installs addresses, routes and MTUs, and no rule on what leaves or returns
- [ ] `internal/plugins/iface/netlink/rpf_linux.go` - writes the IPv6 reverse-path table, which judges packets received and never those the router itself sends
- [ ] `internal/plugins/iface/netlink/register_tables.go` - reserves that table's name

**Behavior to preserve:**
- Duplicate Address Detection, Router Solicitation, MLD and DHCPv6 on every interface
- The IPv6 reverse-path check and its table
- Traffic between a point-to-point link and every other interface, and traffic to the router's own address on that link

**Behavior to change:**
- A packet the router itself sends from an address it no longer holds does not leave
- A packet from a point-to-point link for another address of the subnet of that link is refused with a Destination Unreachable, code 3

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| IPv6 reverse-path check | `internal/plugins/iface/netlink/rpf_linux.go` `ReplaceIPv6RPF`; `internal/component/iface/rpf6.go` `desiredIPv6RPF` | Builds one nftables table, `ip6 ze_iface_rpf`, from the complete set the configuration asks for. It drops received packets by a `fib` lookup on the source and exempts `fe80::/10` and `::` | candidate to extend: same owner, same backend seam and the same expression. Design decides whether the new rules share its table or get one beside it |
| Table name reservation | `internal/component/firewall/reservation.go` `MustReserveTableNames`, called from `internal/plugins/iface/netlink/register_tables.go` | Refuses an operator table, or another owner's, under a reserved name | extends if a new table is written: its name is reserved the same way |
| Firewall table registry | `internal/component/firewall/registry.go` `RegisterTables`, `ApplyAll` | Verifies, reconciles and flushes the tables of every registered producer | alternative to the direct write above. Design compares the two: the registry brings the shutdown flush, and the direct write needs no firewall engine |
| Reject action | `internal/plugins/firewall/nft/lower_linux.go` `lowerReject` | Lowers an operator's reject action for the kernel firewall backend | to be judged at design: the point-to-point rule needs a reject with one fixed ICMPv6 code |
| Address-type and socket matches | `internal/plugins/firewall/nft/lower_linux.go` `lowerFIBTypeMatch`; the `socket-transparent` match of the firewall model | Match by address type, and match a packet of a transparent socket | to be judged at design: the pattern for "source is local" and for exempting transparent sockets |
| Carried kernel patches | `deploy/kernel/runtime/patches/`; `docs/architecture/appliance/kernel-profiles.md` | Change the kernel Ze ships where it does not do what a feature needs | alternative to both rules (C-6). A patch reaches only the kernel Ze ships, never a distribution's |
| Interface sysctl settings | `internal/component/iface/config_sysctl.go` `applySysctl` | Writes the per-device kernel settings | does not apply: no setting was found that decides either behavior (F-6) |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The interface configuration, on every apply. Whether an operator setting takes part is C-1.

### Transformation Path
The path below is that of the reverse-path check, the candidate to extend. C-6 can replace it.

1. The interface component derives which rules are due from the applied configuration, as `desiredIPv6RPF` does for the reverse-path check.
2. The kernel backend programs them whole, in one netlink batch.
3. The kernel refuses the packets.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Interface component to backend | A `Backend` method taking the complete set, or the firewall table registry (C-6) | No |
| Backend to kernel | nftables over netlink | No |

### Changed-Wire Census

**Search evidence:** skeleton, completed at design. The only bytes known to change are on the network.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| ICMPv6 Destination Unreachable, code 3 | writer | The Linux nftables reject, on a rule Ze installs | F-4 shows none is sent in this case today | new message in the RFC 4443 Section 3.1 format |
| ICMPv6 Destination Unreachable, code 3 | reader | The node at the far end of the point-to-point link, outside this repository | RFC 4443 Section 3.1 | none: the message is a standard one |

### Integration Points
- `iface.Backend` - the seam `ReplaceIPv6RPF` uses
- The VPP backend - it carries no address lifetime (`internal/plugins/iface/vpp/ifacevpp.go` `AddAddress`). What it does with a returned packet is unread

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | decided at design with C-6 |
| No duplicated functionality (extends existing, does not recreate) | No | decided at design: the reverse-path table is the mechanism to extend |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | An address-type `fib` lookup on the source stops answering "local" once the address has expired | The lookup itself works in the output hook (F-7). Its answer for an expired address was not observed | The first rule needs another expression | An integration test on Ze's kernel before the design is presented | unvalidated |
| A-2 | A reject in the forward hook sends code 3 back onto a point-to-point link | nftables semantics, from memory | The rule drops in silence and the row stays unmet | `TestRFC7084PointToPointLinkReturnsNothing` | unvalidated |
| A-3 | The kernel functions of F-3 and F-5 read the same at tag `v7.3` as in the 7.3.4 source | Both behaviors were observed on 7.3.0-ze | The register entries quote the wrong lines | Read the functions at `v7.3` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | The source rule drops a packet that may carry a source the router does not hold: `::`, a transparent socket, a freebind socket | A new address never leaves Duplicate Address Detection, or a transparent proxy goes silent | One acceptance criterion and one test per exemption (AC-3, AC-4) |
| R-2 | A tunnel, IPsec or VRRP packet the router originates reaches the output hook with a source the lookup calls foreign | An existing integration or interop test goes red with the rule in place | List every originator at design, and run their tests with the rule |
| R-3 | The point-to-point rule cuts traffic that two peers of one WireGuard interface relay through Ze | Two peers of one subnet stop reaching each other | C-3 decides it before any rule is written |
| R-4 | The output rule costs time on every packet the router sends | A drop in the measured rate of locally sent traffic | Measure before and after |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Traffic the router itself sends over IPv6, routing sessions included, or relayed traffic on a point-to-point link |
| How is it reverted? | A single commit revert. A table left in the kernel has to be removed as well |
| Who else touches this path? | The reverse-path check, and every producer of an output or forward chain in the firewall registry |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| An applied interface configuration with IPv6 autoconfiguration | → | the rule on the source of locally sent packets | `TestRFC4862ExpiredAddressAsSource` (exists as a gap test) |
| An applied interface configuration that numbers a point-to-point link and forwards IPv6 | → | the rule on packets returned to their arrival link | `TestRFC7084PointToPointLinkReturnsNothing` (exists as a gap test) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A UDP socket is bound to an autoconfigured address, and the valid lifetime of the address then passes | The socket's datagrams stop leaving, and a datagram from an address the interface still holds leaves as before. `TestRFC4862ExpiredAddressAsSource` passes as a positive test of RFC4862-5.5.4-7 | Packets from every address the router holds, a deprecated one included: RFC 4862 Section 5.5.4 bans only the invalid address |
| AC-2 | A packet arrives on a point-to-point link of a kind C-2 selects, for another address of the subnet of that link | The sender receives a Destination Unreachable with code 3 and the packet does not return. `TestRFC7084PointToPointLinkReturnsNothing` passes as a positive test of RFC7084-4.1-2 | A packet for the router's own address on the link, and a packet between the link and another interface: RFC 4443 Section 3.1 excludes the first and does not describe the second |
| AC-3 | An interface comes up with the rules in place | Duplicate Address Detection, Router Solicitation, MLD and DHCPv6 complete as they do without the rules | Packets from `::`, which the protocols that send them require |
| AC-4 | A transparent or freebind socket sends from an address the router does not hold | The packet is treated as C-4 decides, and a test shows it | What C-4 names, with its reason |
| AC-5 | Two peers of one WireGuard interface, numbered in one subnet, exchange traffic through Ze | The traffic is treated as C-3 decides, and a test shows it | What C-3 names, with its reason |
| AC-6 | AC-1 and AC-2 hold | RFC4862-5.5.4-7 and RFC7084-4.1-2 lose their `{gap}` annotation. RFC7084-4.1-1 loses the reason its own names, and is re-judged against the rest of RFC 4443 before it is called met. The two register entries say what the kernel does and what Ze adds | A gap on RFC7084-4.1-1 that names another unmet requirement of RFC 4443, if that judgment finds one |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Runs Ze as a customer edge router whose provider renumbers the prefix | Router Advertisement -> kernel lifetime expiry -> rule on locally sent packets | `TestRFC4862ExpiredAddressAsSource` |
| 2 | Numbers a point-to-point uplink with a /64 and receives a scan of that prefix | uplink -> forward rule -> Destination Unreachable, code 3 | `TestRFC7084PointToPointLinkReturnsNothing` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestRFC4862ExpiredAddressAsSource` | AC-1, on Ze's kernel. Retagged `positive` when the rule lands | gap test exists |
| `TestRFC7084PointToPointLinkReturnsNothing` | AC-2, on Ze's kernel. Retagged `positive` when the rule lands | gap test exists |
| `TestIPv6SourceRuleKeepsNeighborDiscovery` | AC-3 | planned |
| `TestIPv6SourceRuleTransparentSocket` | AC-4 | planned |
| `TestPointToPointRuleWireGuardPeers` | AC-5 | planned |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| none known | N/A | N/A | N/A | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `iface-ipv6-refusals` | `test/plugin/iface-ipv6-refusals.ci` | An operator applies the interfaces and finds the rules in the kernel, then removes the interfaces and finds them gone | planned |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `pppoe-dhcpv6-pd-ze-client` | the topology lab (`docs/architecture/testing/interop.md`) | accel-ppp | The existing customer edge scenario still passes with both rules in place | exists, to be run |

## Subsystems changed

- `internal/component/iface` - derives which rules the configuration asks for
- `internal/plugins/iface/netlink` - programs them, and reserves a table name if a new table is used

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | open | C-1: none if the rules are always on |
| Doctor check for runtime dependencies | open | a kernel or a process that cannot program nftables, as the reverse-path check already meets |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 6 | Has a user guide page? | Yes | `docs/features/interfaces.md` |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc4862.md`, `standards/rfc/short/rfc7084.md` |
| 11 | Adds, completes or removes something a comparison with other router software lists? | Yes | `website/compare/nos.md`, "IPv6 customer edge router" |
| 12 | Internal architecture changed? | Yes | `docs/architecture/linux-limitations.md`, and `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` if a table is added |

## Design presentation

Not written: this is a skeleton. The design phase fills the subsections below.

### What changes

To be written at design.

### Before and after

To be written at design.

### Alternatives set aside

None is set aside yet. The ones found so far:

| Alternative | What is known against it |
|-------------|--------------------------|
| Destroy the sockets bound to an address when the kernel reports it removed | It leaves a window between the expiry and the close, and Ze's kernel is built without the option that destroys a socket on request (F-8) |
| An unreachable route for the subnet of the point-to-point link | It would replace the on-link route that carries the link's own traffic |
| /127 or /128 addressing on point-to-point links | It is the operator's configuration, so it does not make Ze meet the row for a link numbered with a shorter prefix |

### Documents departed from

To be written at design.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Are the rules always on? | (a) always on, since the RFC requires the behavior by default; (b) on by default, with a setting that turns each off | |
| C-2 | Which interface kinds count as point-to-point? | (a) every device the kernel flags as point-to-point; (b) a list by kind: PPPoE, L2TP, IP tunnels, XFRM, WireGuard, each decided alone | |
| C-3 | May two peers of one WireGuard interface relay through Ze? The kernel flags the device point-to-point, but it has several far ends | (a) leave WireGuard out of the rule; (b) refuse, as on any other point-to-point link; (c) follow a setting | |
| C-4 | Which sources that the router does not hold may still leave? | `::` has to pass. Transparent sockets and freebind sockets each need a yes or a no | |
| C-5 | Does the source rule cover every locally sent IPv6 packet, or only addresses the kernel formed and expired? | (a) every packet, simpler and wider; (b) only expired addresses, which needs a list Ze keeps | |
| C-6 | Where is each behavior enforced? | (a) the interface backend, beside the reverse-path table; (b) the firewall table registry; (c) a patch to the kernel Ze ships, which leaves other kernels as they are | |

## Implementation Steps

Ordered at design.

1. **Phase: Wiring (MANDATORY FIRST)** -- the entry point C-6 selects, with both gap tests still demonstrating the gaps
2. **Phase: Source rule** -- AC-1, AC-3, AC-4
3. **Phase: Point-to-point rule** -- AC-2, AC-5
4. **Phase: Records** -- AC-6: the annotations, the retagged tests and their proof records

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Known Limitations

- IPv4 is outside this spec: the rows are IPv6 requirements.
- VPP is outside this spec: it is not supported in the first release (`ai/META-DECISIONS.md`, Goal and scope).

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] Every choice above answered, and Design documents and Design presentation written
- [ ] No code snippets
- [ ] AC-N rows carry testable assertions
- [ ] A-1, A-2 and A-3 validated

### Goal Gates (MUST pass)
- [ ] AC-1..AC-6 all demonstrated
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/component/iface/ run 'TestRFC4862|TestRFC7084'`, the package tests of each subsystem changed, and the scenarios named above

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/features/spec-iface-ipv6-expired-source-and-p2p-return.md`
