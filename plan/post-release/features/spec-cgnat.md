# Spec: cgnat

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Adopted by Thomas on 2026-12-29 as post-release work. No first-release component depends on it. |
| RFC gaps | - |
| Depends | spec-nat44-customer-napt |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-29 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Thomas adopted this spec on 29 December 2026, as post-release work that waits for
`spec-nat44-customer-napt` (C-1 and C-2). Status stays `skeleton` until C-3 to C-5
are answered and design starts. This revision replaces the design of 10 June 2026,
which put carrier-grade NAT on VPP's NAT44-ED module.

**Clean room.** The author read the source of Teraplane, osvbng and VyOS. This
page records behaviour in the author's own words. The session that implements it
MUST NOT have read that source and MUST NOT open it.

## Task

An internet provider with too few public IPv4 addresses puts many customers
behind each one. It must also answer a legal or abuse request: "who used this
public address and port at this time?"

Ze cannot do this today. A firewall `snat` term can name one address and port
range, so an operator would write one term for each customer. Nothing records
which customer held which ports.

The goal, on the Linux kernel dataplane:

1. Each customer gets a **block**: one public address and one range of ports.
2. **Fixed blocks** follow from the customer's inside address by arithmetic. They need no log of each allocation.
3. **Session blocks** are given when a PPPoE or L2TP customer logs in, and returned after logout. Each one is logged once when given and once when returned.
4. One command answers "who had this address and port", and one answers "which ports does this customer have".
5. A pool that is too small is refused at commit, with the arithmetic in the message.

Out of scope: NAT64, DS-Lite, MAP-T, IPv6 translation, the VPP dataplane, and
copying sessions to a second router (`plan/post-release/features/spec-conntrack-sync.md`).

### What the operator writes

A sketch for discussion. The YANG names are decided at design.

    cgnat {
        pool residential {
            address 203.0.113.0/28;
            port-range 1024-65535;
        }
        group fibre {
            inside 100.64.0.0/22;
            pool residential;
            allocation fixed;
            ports-per-subscriber 1008;
        }
        log {
            collector 192.0.2.50 port 4739;
        }
    }

The arithmetic: 64,512 ports for each address, divided by 1,008, is 64 customers
for each address. Sixteen addresses serve 1,024 customers, which is exactly the
size of `100.64.0.0/22`. With `100.64.0.0/21` the commit is refused, because
2,048 customers do not fit in 1,024 blocks.

### How the parts connect

    config commit                          PPPoE / L2TP login and logout
         |                                              |
         v                                              v
    +-----------+   fixed blocks   +-----------------------------+
    | planner   |----------------->| block table (one owner)     |
    | (checks   |                  | inside address -> block     |
    |  the fit) |                  +-----------------------------+
    +-----------+                     |            |           |
                                      v            v           v
                              nftables map    block log     commands
                              in the kernel   IPFIX and    "who had this
                              (every packet)  local file    port?"

Ze decides and records. The kernel translates every packet. No packet waits for Ze.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/firewall/README.md` - component and backend boundary, table owners
  → Constraint: every dataplane change goes through `firewall.Backend`; a table producer imports no backend
  → Constraint: an apply ends as applied, queued or lost, and the producer handles all three
- [ ] `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` - Rules 1a, 2 and 3
  → Decision: the producer owns its own `ze_` table and applies it with one `ApplyTables` call (Rule 1a)
- [ ] `docs/architecture/flowexport/README.md` - IPFIX collectors, encoder registry
  → Constraint: flow export is the plugin `internal/plugins/flowexport`, not a component
- [ ] `plan/post-release/features/spec-nat44-customer-napt.md` - mapping behaviour, timers, hairpin
  → Constraint: mainline Linux does not give endpoint-independent mapping. That spec proposes a patch to Ze's own kernel (its Q1). This spec uses the result and does not design it again

### RFC Texts (read in full text on 2026-12-29; no summary is enrolled except RFC 4787 and RFC 5382)
- [ ] RFC 6888 - requirements for carrier-grade NAT
  → Constraint: REQ-1, the NAT "MUST fulfill that transport protocol's behavioral requirements": RFC 4787 for UDP, RFC 5382 for TCP, RFC 5508 for ICMP
  → Constraint: REQ-2 "A CGN MUST have a default "IP address pooling" behavior of "Paired"": one customer keeps one public address for every protocol
  → Constraint: REQ-3, the pool "MUST be configurable with contiguous or non-contiguous external IPv4 address ranges"
  → Constraint: REQ-4 "A CGN MUST support limiting the number of external ports", and 4a makes the limit configurable. The block size is that limit
  → Constraint: REQ-5 (SHOULD) limits the state memory of each customer, such as its number of sessions
  → Constraint: REQ-6 "It MUST be possible to administratively turn off translation for specific destination addresses and/or ports."
  → Constraint: REQ-8 (SHOULD) keeps a returned port unused for 120 seconds. Exception b covers blocks that stay constant across state loss, so fixed blocks may be reused at once. The time and the number of waiting ports MUST be configurable
  → Constraint: REQ-9 "A CGN MUST implement a protocol giving subscribers explicit control over NAT mappings." The protocol SHOULD be PCP (RFC 6887). See C-4
  → Constraint: REQ-11, with no port left the NAT MUST drop the packet and "MUST NOT delete existing mappings in order to "make room" for the new one"
  → Constraint: REQ-12 (SHOULD NOT) do not log destination addresses or ports
  → Constraint: REQ-13, REQ-14 and REQ-15 (SHOULD) ask for good port use, a small log and ports that are hard to guess. The RFC says that these compete
- [ ] RFC 7422 - fixed port ranges
  → Constraint: "The CGN SHOULD provide a method for administrators to test both mapping functions": both lookups of goal 4
  → Constraint: ports SHOULD be chosen at random inside the block, and system ports SHOULD stay out of it
- [ ] RFC 7857 - updates to RFC 4787, RFC 5382 and RFC 5508
  → Constraint: Section 3 says a NAT MAY share one external port between flows to different destinations. It does not remove the endpoint-independent mapping requirement
  → Constraint: Section 4, a customer whose address ran out of ports SHOULD have new sessions dropped, not moved to another address
  → Constraint: Section 5, mappings SHOULD be separate for each protocol
- [ ] RFC 8158 - IPFIX records for NAT events
  → Constraint: `natEvent` is Information Element 230. Value 16 is "Port block allocation", 17 is "Port block de-allocation", 3 and 12 are address and port exhaustion, and 13 is "Quota Exceeded"
  → Constraint: `portRangeStart` is 361 and `portRangeEnd` is 362. Section 4.6.10 says both "MUST be specified", although its Table 21 marks the second one as not mandatory. Ze sends both
  → Constraint: Section 5.2, exhaustion events SHOULD be rate-limited

**Key insights:**
- The kernel already translates a source to an address and a port range. What is missing is the plan, the map, the log and the commands
- One nftables map does the work of one rule for each customer. VyOS ships this form (`src/conf_mode/nat_cgnat.py`, `generate_port_rules`)
- NAT44-ED cannot give this spec its block log: listing its sessions afterwards does not show who held a block
- Block allocation can ship before endpoint-independent mapping, but Ze MUST NOT claim RFC 6888 until REQ-1 and REQ-9 hold

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/firewall/model.go` - `SNAT` holds one address range and one port range. `Table` holds chains, sets, flowtables and helpers. There is no map from an address to an address and port range
- [ ] `internal/plugins/firewall/nft/lower_linux.go` - `lowerNAT` loads fixed values into registers and refuses every NAT flag. No path loads the values from a map
- [ ] `vendor/github.com/google/nftables/set.go`, `expr/nat.go` - the library knows maps (`IsMap`, `DataType`), concatenated keys, and separate registers for the lowest and highest address and port
- [ ] `internal/component/l2tp/subscriber/events/events.go` - `SessionIPAssignedPayload` carries the session and its address, and `SessionDownPayload` ends it. PPPoE publishes the same events (`internal/component/l2tp/pppoe/subsystem.go`)
- [ ] `internal/plugins/flowexport/` - IPFIX, NetFlow v9 and sFlow encoders over UDP. No field for NAT events
- [ ] `deploy/kernel/runtime/kernel.config` - `NF_NAT`, `NFT_NAT` and `NFT_CT` are built in. The file does not name `NFT_CONNLIMIT`, which a session limit for each customer needs

**Behavior to preserve:**
- Every existing `snat`, `dnat`, `masquerade` and `exclude` term keeps its meaning
- A router with no `cgnat` block gets no new table, socket or file

**Behavior to change:**
- A new `cgnat` configuration block, its table, its block log and its commands

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Firewall table owners | `internal/component/firewall/registry.go`, `ApplyTables` | Lets a producer own a table beside the operator's tables | extends: `cgnat` is one more owner |
| Source NAT lowering | `internal/plugins/firewall/nft/lower_linux.go`, `lowerNAT` | Translates to one fixed address and port range | extends: the values can also come from a map |
| Sets | `internal/component/firewall/model.go`, `Set` | Holds values to match | extends: a map also holds a result |
| Customer NAT | `plan/post-release/features/spec-nat44-customer-napt.md` | Designs mapping, hairpin and timers for one public address | extends: this spec adds the pool and the blocks |
| Subscriber events | `internal/component/l2tp/subscriber/events/events.go` | Announces the address of a session and its end | extends: one more reader |
| IPFIX export | `internal/plugins/flowexport/ipfix/` | Sends traffic records | extends: one more template |
| VPP NAT44-ED | `internal/plugins/firewall/vpp/nat_linux.go` | Translates on VPP | does not apply: it gives no port blocks, and VPP is outside the first release. The `vpp` backend refuses a `cgnat` block at commit |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The `cgnat` block at commit
- The subscriber events for session blocks
- The two lookup commands

### Transformation Path
1. The parser builds pools and groups. Each address counts once.
2. The planner computes the blocks and refuses a pool that is too small.
3. The block table takes the fixed plan as a whole. It adds and removes session blocks one at a time.
4. The producer writes the map into its own table through `ApplyTables`.
5. The block log records each change. For fixed blocks it records the whole plan at each commit that changes it.
6. A lookup reads the block table for now, and the block log for an earlier time.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config to planner | parsed tree to Go types | No |
| Producer to firewall component | `ApplyTables` | No |
| Firewall to kernel | nftables map, one netlink batch | No |
| Subscriber events to block table | typed bus events | No |
| Block log to flow export | to decide at design: flow export is a separate plugin | No |

### Integration Points
- `ApplyTables` (`internal/component/firewall/registry.go`)
- `SessionIPAssigned` and `SessionDown` (`internal/component/l2tp/subscriber/events/`)
- The IPFIX encoder registry (`internal/plugins/flowexport/encoder_registry.go`)

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | One nftables map can return an address and a port range on Ze's kernel | VyOS generates this form; not run on Ze's kernel | One rule for each customer, or a verdict map | QEMU test on the runtime kernel | unvalidated |
| A-2 | The vendored nftables library can write such a map | `set.go` has maps and concatenation; a range as the map's result was not tried | A change to the library | Unit test that reads the map back | unvalidated |
| A-3 | With every port of a block in use, the kernel drops the new flow and never leaves the block | Expected from the port range given to the NAT; not tested | A packet with a port of another customer, which makes the log false | QEMU test that fills a block | unvalidated |
| A-4 | Changing one element of the map leaves the existing flows alone | A flow keeps the translation that conntrack holds | Live sessions break at each login | QEMU test with a running flow | unvalidated |
| A-5 | A map with 100,000 customers loads in acceptable time | None | Load in parts, or refuse the size | Measurement on the runtime kernel | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | The log names the wrong customer | Lookup and capture disagree | The end-to-end test compares every logged block with captured packets |
| R-2 | A customer sends traffic before its block exists | Untranslated inside addresses on the uplink | The table drops an inside source with no block, and counts it |
| R-3 | A returned block reaches a new customer while old flows live | Two customers on one port | Remove the old customer's flows, then wait 120 seconds (REQ-8) |
| R-4 | An IPFIX record is lost over UDP | The collector has an end with no start | Send live blocks again at an interval, and keep a local record |
| R-5 | A customer at its limit floods the log | Refusals grow with the packet rate | One refusal record for each customer in each second. Refusals never take the room of block records |
| R-6 | Packets for an unused pool address loop between Ze and its upstream | TTL exceeded messages | Ze drops them by default |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Customers lose internet access, or a legal request names the wrong person |
| How is it reverted? | Remove the `cgnat` block. The block log stays |
| Who else touches this path? | Every owner of a firewall table, `spec-nat44-customer-napt`, flow export, and the L2TP and PPPoE address pool |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `cgnat` block at commit | → | planner, then `ApplyTables` | `cgnat-fixed-block.ci` |
| PPPoE login | → | block table, then the map | `cgnat-session-block.ci` |
| Lookup command | → | block table and block log | `cgnat-lookup.ci` |
| Block change | → | IPFIX port block record | `cgnat-ipfix-block.ci` |

## Acceptance Criteria

Fixed blocks and the plan:

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | The example above | The commit succeeds. Every inside address has one public address and 1,008 ports, and no two blocks overlap | None: an overlap makes the log false |
| AC-2 | The same with inside `100.64.0.0/21` | Refused at commit. The message gives 2,048 customers, 1,024 blocks and the missing number of addresses | A pool with spare blocks is accepted |
| AC-3 | TCP, UDP and ICMP echo from one inside address | All leave from the same public address, with a port or ICMP identifier inside the block (REQ-2) | None |
| AC-4 | A customer uses every port of its block | A further flow is dropped and counted. Existing flows continue (REQ-11) | A flow that shares a port toward another destination, as RFC 7857 Section 3 permits |
| AC-5 | A protocol with no ports, such as GRE, from an inside address | Dropped and counted under its own reason | Destinations listed as untranslated (AC-7) |
| AC-6 | An inside source that has no block | Dropped and counted, never sent out with its inside address | Destinations listed as untranslated (AC-7) |
| AC-7 | A destination listed as untranslated | The packet leaves with its inside address (REQ-6) | Other destinations are translated |
| AC-8 | A commit that adds an address to the pool | Every customer whose block did not change keeps its sessions | Sessions of a customer whose block moved end, and the commit warns how many customers move |
| AC-9 | Packets to a pool address with no matching flow | Dropped, and never sent back upstream | Traffic for a service that the operator put on that address |

Session blocks:

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-10 | A PPPoE or L2TP customer logs in | The customer has a block before its first packet is forwarded | None |
| AC-11 | The pool is full at login | The configured choice applies, and the refusal is logged and counted | Customers that hold a block keep it |
| AC-12 | Logout | The customer's flows are removed. The block returns after a waiting time, 120 seconds by default (REQ-8) | A new login of the same customer may take the same block at once |
| AC-13 | Ze restarts with customers online | Live customers keep their blocks, or their sessions end and the log says so | None |

Log and lookup:

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-14 | Public address, port and no time | Names the inside address, the subscriber when known, and the block | "No customer has this port" when the block is free |
| AC-15 | The same with a time in the past | Answers from the plan or block that was valid then, also after the pool changed | "No record" outside the kept time, never the current holder |
| AC-16 | An inside address | Shows the public address and block | - |
| AC-17 | A block is given, then returned | Two IPFIX records, `natEvent` 16 and 17, each with both ends of the range and the time. No record for each flow and no destination address (REQ-12) | Repeated records of live blocks |
| AC-18 | A collector is unreachable for one interval | Live blocks appear in the next repetition. The local record has every change | Records that UDP lost |
| AC-19 | One customer sends new flows at its limit without pause | At most one refusal record in a second for that customer. Block records of others all arrive | The refusal counter counts every refusal |
| AC-20 | Refusals for different causes | A separate counter for a full block, a full pool, a session limit and an unsupported protocol | - |

Checks at commit. VyOS task T9473 (October 2026) fixed seven defects of this
kind, so Ze owes each check from the start:

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-21 | A port range given as one port, a service name or a reversed range | Refused, and a reversed range has its own message naming both ends (`c4796091f`) | A numeric range inside 1024-65535 |
| AC-22 | A prefix with host bits set, such as `100.64.0.1/29` | Refused, naming the value (`cf084ddad`) | An address range |
| AC-23 | A group with no pool | Refused as a missing pool (`d058eea82`) | - |
| AC-24 | One public address twice in a pool, or in two pools whose port ranges overlap | Refused, naming both. The arithmetic counts each address once | Two pools that share an address with separate port ranges |
| AC-25 | One inside address in two groups | Refused, naming both groups (`036bed6e0`) | - |
| AC-26 | A public range that overlaps an inside range | Refused (`a95094379`) | - |
| AC-27 | A block of one port | The lookup shows a range of one port (`898938ecf`) | - |
| AC-28 | A `cgnat` block with the `vpp` firewall backend | Refused, naming the backend and the fix | The `kernel` backend |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Puts 1,024 customers behind 16 addresses | commit, planner, map, kernel | `cgnat-fixed-block.ci` |
| 2 | Answers an abuse request for last week | lookup, block log | `cgnat-lookup-past.ci` |
| 3 | Connects PPPoE customers with session blocks | event, block table, map, log | `cgnat-session-block.ci` |
| 4 | Adds public addresses during the day | commit, new plan, unchanged blocks kept | `cgnat-pool-grow.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestPlanGivesEachAddressOneBlock` | AC-1, with every address of the example | |
| `TestPlanRefusesASmallPool` | AC-2 and the numbers in the message | |
| `TestPlanLookupsAreInverse` | AC-14 and AC-16: each lookup undoes the other for every block | |
| `TestBlockWaitsBeforeReuse` | AC-12 | |
| `TestRefusalsNeverDisplaceBlockRecords` | AC-19 | |
| `TestVerifyRefuses...` | AC-21 to AC-28, one test for each | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| ports for each subscriber | 1-64512 | 64512 | 0 | 64513 |
| port range start | 1024-65535 | 65535 | 1023 | 65536 |
| waiting time before reuse, seconds | 0-86400 | 86400 | N/A | 86401 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `cgnat-fixed-block` | `test/firewall/cgnat-fixed-block.ci` | Two customers leave from their own blocks | |
| `cgnat-pool-grow` | `test/firewall/cgnat-pool-grow.ci` | A running flow survives a larger pool | |
| `cgnat-lookup` | `test/firewall/cgnat-lookup.ci` | A lookup in both directions | |
| `cgnat-lookup-past` | `test/firewall/cgnat-lookup-past.ci` | A lookup before and after a pool change | |
| `cgnat-session-block` | `test/firewall/cgnat-session-block.ci` | Login, traffic, logout, waiting time | |
| `cgnat-ipfix-block` | `test/firewall/cgnat-ipfix-block.ci` | The collector reads both block records | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `ipfix-nat-block` | the flow export interop suite | a third-party IPFIX collector | It decodes the RFC 8158 port block records | |

### Load and failure tests
| Test | What it proves |
|------|----------------|
| Customers log in and out for a long run, at a full pool | No block is lost or given twice. At the end every block is free |
| Every logged block compared with captured packets | R-1: the log is true |
| Ze stops during a wave of logins | AC-13 |

A check that walks the block table and compares it with the kernel map belongs
to the feature, not only to the tests: `show` and the doctor both use it.

## Subsystems changed
- `internal/plugins/cgnat` - new plugin: configuration, planner, block table, block log, commands
- `internal/component/firewall` - a map with an address and port range as its result
- `internal/plugins/firewall/nft` - lowering and reading back that map
- `internal/plugins/flowexport/ipfix` - the port block record
- `deploy/kernel/runtime` - the option for a session limit, if C-3 needs it

## Design presentation

### What changes

An operator names a pool, the customers and the number of ports for each one. Ze
gives every customer a block of ports, refuses a pool that is too small, and
answers who held a port at a given time.

### Before and after

1. Before: one `snat` term for each customer, and no record. After: one `cgnat` group for all of them.
2. Before: an abuse request needs flow records of every connection. After: one lookup with an address, a port and a time.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| VPP NAT44-ED (the design of June 2026) | It allocates ports one flow at a time and gives no blocks, so it cannot give the log. VPP is also outside the first release |
| A NAT in Go, as Teraplane has | Teraplane forwards every packet in Go, in its own packet engine. Ze's packets are forwarded by the kernel, so a Go session table would never see them |
| A log record for each connection | RFC 6888 REQ-14 asks for a small log, and REQ-12 asks for no destinations |
| Blocks that grow with traffic | The kernel does not tell Ze that a block is nearly full. It can follow once session blocks work |

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Adopt this proposal | (a) recommended: adopt as a post-release feature; (b) leave it as a proposal | (a), Thomas, 2026-12-29 |
| C-2 | Ship before endpoint-independent mapping exists | (a) recommended: wait for the kernel patch of `spec-nat44-customer-napt`, because RFC 6888 REQ-1 is a MUST; (b) ship blocks first and state on every page that some games and calls will fail | (a), Thomas, 2026-12-29 |
| C-3 | A limit on sessions for each customer | (a) recommended: include it, since the port limit alone does not bound memory; (b) later | |
| C-4 | Port Control Protocol (RFC 6888 REQ-9, a MUST) | (a) recommended: a separate spec, and no claim of RFC 6888 until it lands; (b) in this spec | |
| C-5 | How long the local block record is kept | (a) recommended: the operator sets it, with no default that deletes silently; (b) a fixed time | |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the `cgnat` block, the plugin and the failing wiring tests
2. **Phase: Kernel proof** -- A-1 to A-5 on Ze's runtime kernel, before any other code. A wrong assumption returns to design
3. **Phase: Fixed blocks** -- planner, map, commit checks: AC-1 to AC-9 and AC-21 to AC-28
4. **Phase: Lookup and log** -- AC-14 to AC-20
5. **Phase: Session blocks** -- AC-10 to AC-13

## Known Limitations
- IPv4 only
- No session copy to a second router. Two routers with the same fixed plan give a customer the same block, so the log stays right, but its connections restart
- RFC 6888 is not fully met until C-2 and C-4 are done

## Design history
| Date | Change |
|------|--------|
| 2026-06-10 | First version, on VPP NAT44-ED |
| 2026-11-08 | Commit checks added from VyOS task T9473 |
| 2026-12-29 | Adopted by Thomas. Moved to the Linux kernel with port blocks, after reading how Teraplane, osvbng and VyOS do it and the text of RFC 6888, 7422, 7857 and 8158. The old version gave wrong meanings for RFC 6888 REQ-2, REQ-3, REQ-8, REQ-9 and REQ-13, and said that RFC 7857 removes the endpoint-independent mapping requirement |
