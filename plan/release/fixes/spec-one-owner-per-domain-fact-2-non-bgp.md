# Spec: one-owner-per-domain-fact-2-non-bgp

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P1 |
| Subsystem | forwarding |
| Release reason | Shipped firewall, interface, traffic, VRRP, web and kernel-capability paths answer one domain question from two copies that can disagree: traffic-usage labels name seven protocols where the canonical table names more, two packages declare the rp_filter words, VRRP writes sysctls outside the owner that holds their ranges and conflict rules, and a web review shows a count from a different producer than its body. These are defects in implemented capabilities |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-07 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Split on 2026-12-07 (4f7ffdb161) from the umbrella spec `one-owner-per-domain-fact`, which held BGP fixes, non-BGP fixes and tooling under one root cause. This child owns the non-BGP domain facts: the non-BGP surfaces of umbrella AC-7 and AC-10, the non-BGP rows the umbrella owned outside an AC, and the record of the umbrella's landed criteria (AC-8, AC-9, and the landed non-BGP parts of AC-7 and AC-10). The BGP facts are `plan/release/fixes/spec-one-owner-per-domain-fact-1-bgp.md`; the fact-owner analyzer and the other tooling rows are `plan/post-release/engineering/spec-one-owner-per-domain-fact-tooling.md`.

**Root cause.** A domain fact (which IP protocol number has which name, which words select rp_filter, how a sysctl is written, what signal says a web commit succeeded, what count a pending-change review shows, which rules docker-default grants) has no single owner. Each path that needs it writes its own copy, and a correction lands only on the copy its author was looking at.

**Goal.** Every fact below is read from its one owner; every copy is deleted and its callers moved to the owner (no-layering, no wrapper).

**Items** (their evidence is under Current Behavior):

1. IP protocol names (umbrella AC-7): `trafficusage` `protoName` is deleted and its caller reads `firewall.ProtocolName`.
2. rp_filter words (umbrella AC-7): one declaration of `disable`/`strict`/`loose` serves the firewall global option and the iface unit leaf.
3. VRRP sysctls (umbrella row outside an AC): VRRP writes `rp_filter`, `arp_ignore`, `arp_filter` and its globals through `internal/core/sysctl`, which owns the declared ranges and the `proxy_arp` conflict rules.
4. Web commit audit (umbrella AC-10): the terminal and the CLI bar commit audit on one direct success signal, as the discards do. At HEAD both halves call `terminalAuditSucceeded`, so the design proves the signal and closes the row, or finds what still differs.
5. Web `ChangeCount` beside `/config/diff` (umbrella AC-10): the count and the body of one review come from one producer.
6. docker-default AppArmor copy (umbrella row outside an AC): `dockerDefaultHead` carries the template's daemon-profile signal rule and is tested against the template.
7. Web rollback and the geodns TTL bound (umbrella AC-10): the umbrella named these pairs but found no owned row for them on 2026-12-07; the design locates both halves at HEAD and records them, or records with evidence that no second half exists.
8. The chaos settings (taken on 2026-12-30): `environment chaos seed` and `rate` are declared in the hub's module (`internal/component/hub/yang/ze-hub-conf.yang`), while the `ze.bgp.chaos.*` keys they fill belong to BGP. The module of the owner declares them, so a build without BGP does not offer them.
9. The environment plumbing table (taken on 2026-12-30): `envPlumbingTable` (`internal/component/config/apply_env.go`) is a central list in the config package that names the settings and keys of other features. Each feature registers its own pair of leaf and key. `plan/release/fixes/spec-reactor-tuning-leaves-reach-no-reader.md`, `plan/release/fixes/spec-yang-single-source-of-truth.md` and `plan/release/fixes/spec-gnu-option-syntax-across-every-program.md` change rows of that table, so the design takes the table as they leave it.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` and the doors `./le spec design documents` derives once Subsystems changed is declared
- [ ] `docs/architecture/traffic/traffic-usage.md` - protocol names from `firewall.ProtocolName`
- [ ] `ai/rules/principles.md` - "Every fact MUST be declared once"
- [ ] `ai/rules/no-layering.md` - delete the copy, do not wrap it

## Current Behavior (MANDATORY)

**Source files read (2026-12-07, at the working tree over `ba94733247`):**
- [ ] `internal/plugins/trafficusage/metrics.go` - `protoName` is a seven-entry switch (icmp, tcp, udp, gre, esp, ah, icmpv6) rendering every other number as decimal digits
- [ ] `internal/component/firewall/protocol.go` - `ProtocolName(num) (string, bool)`, the owner, answering from the canonical IANA table with a found flag; `ProtocolNames` lists it
- [ ] `internal/component/firewall/config.go` - `sourceValidationValues` maps `disable`/`strict`/`loose` to `0`/`1`/`2` for `net.ipv4.conf.all.rp_filter` (gated by `TestParsedNamesMatchTheModel`)
- [ ] `internal/component/iface/config.go` - `parseRPFMode` switches on the same three words (gated by `TestRPFModesMatchTheModel`): the second declaration
- [ ] `internal/plugins/vrrp/dataplane_linux.go` - writes under `procNetRoot = "/proc/sys/net"` itself: `globalDataplaneSysctls` sets `all.rp_filter=0` and `icmp_errors_use_inbound_ifaddr=1`; `reassertDataplaneSysctls` and the per-device recipes write `arp_ignore` (journal 2026-10-13: VRRP writes 8 where `internal/core/sysctl` declares 0..2) and `arp_filter`
- [ ] `internal/component/web/cli_terminal.go` - `terminalAuditSucceeded` answers commit and rollback from `result.auditSuccess` and discard from `result.discarded`
- [ ] `internal/component/web/cli.go` - the CLI bar's `dispatchCLICommand` takes the audit recorder and calls `terminalAuditSucceeded` too, so the two halves the audit row names now share one predicate; where `auditSuccess` is set was not read, and the row stays open until a test proves `commit confirmed` audits on both surfaces
- [ ] `internal/component/web/editor.go` - `Diff` reads `us.editor.PendingReview(nil)`; `ChangeCount` reads the session's pending changes separately; whether its dirty-with-nothing-pending fallback of `1` survives is re-read at design
- [ ] `internal/component/kernelcap/apparmor.go` - `dockerDefaultHead` grants `signal (receive)` from `unconfined`, `runc` and `crun` and `signal (send,receive)` within the profile, but no rule naming a confined docker daemon's profile, which the template's `signal (receive) peer=<daemon profile>` grants
- [ ] `internal/component/cli/key_refusal.go` - `InEntryKeyLeafRefusal`, shared by the editor and the web `applyWebSet` (83df428503): umbrella AC-8 is landed
- [ ] `internal/component/firewall/validate.go` - family arp refuses every IP-header match, literal or set (`ipHeaderMatchLeaf`, 6da2c99b2c): the firewall ARP literal pair is landed
- [ ] `internal/component/ike/engine/fsm.go` - `handleAuthResponse` and `handleEAPResponse` open the SK payload through `openProtected`, which drops a payload that fails decryption and keeps the SA (9019fe4d21): the IKE SK-failure pair is landed
- [ ] `internal/component/l2tp/plugins/authradius/coa.go` - `addFilterID` reads `traffic.ParseFilterIDRate` (0cc6cb1b22), the function the shaper reads at session-up (`internal/component/l2tp/plugins/shaper/shaper.go`, since 2be6e0b199): the RADIUS rate pair is landed
- OSPF, IS-IS and LDP declare `NeedsDataPlane` and name no FIB writer in `Dependencies` (`spec-fib-depth` Phase 13, 01250d9b63): umbrella AC-9 is landed

**Behavior to preserve:** every answer an owner already gives where it is correct (`firewall.ProtocolName`, `traffic.ParseFilterIDRate`, `InEntryKeyLeafRefusal`).

**Behavior to change:** every copy answers what the owner answers, because it is deleted and its caller calls the owner.

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Config (firewall global options, iface unit leaves, VRRP groups), traffic-usage metrics, the web terminal and CLI bar, the kernel-capability probe.

### Transformation Path
1. Each fact is declared once in its domain package (`internal/component/firewall`, `internal/core/sysctl`, `internal/component/web`, `internal/component/kernelcap`).
2. Every other path calls that owner.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| VRRP plugin and the sysctl owner | The registered sysctl path, not a direct procfs write | No |

### Integration Points
- `firewall.ProtocolName`, `internal/core/sysctl`, the web audit recorder, `EditorManager`.

## Risks & Assumptions

| ID | Item | Mitigation |
|----|------|------------|
| A-1 | Each owned fact has one correct answer the copies should share | per-fact source read during design |
| R-1 | Routing VRRP's `arp_ignore=8` through `internal/core/sysctl` is refused by its declared 0..2 range | the design corrects the declared range from the kernel's documented values before moving the writer |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Traffic-usage metric for protocol 132 (SCTP) | → | `firewall.ProtocolName` | named at design |
| `commit confirmed` from the web terminal and from the CLI bar | → | one audit success signal | named at design |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | IP protocol names; rp_filter words (non-BGP part of umbrella AC-7) | Each answered by one owner; traffic-usage labels every protocol the canonical table names; every rail accepts what config accepts |
| AC-2 | A VRRP group starts and stops | Every sysctl it sets is written and restored through `internal/core/sysctl`; no procfs write remains in the VRRP plugin |
| AC-3 | Web commit audit; web `ChangeCount` and `/config/diff`; web rollback; geodns TTL bound (non-BGP part of umbrella AC-10) | Both halves of each pair call one owner and give one answer; a pair with no second half at HEAD is recorded so with evidence |
| AC-4 | A confined docker daemon signals a container under `ze-kernel-probe` | Allowed, as docker-default allows it; a test compares `dockerDefaultHead` with the template |
| AC-5 | Each owned row's representative reproduction (non-BGP part of umbrella AC-11) | No longer reproduces; the row is closed with its test name |
| AC-6 | `set <list> <key-leaf> <v>` from SSH, web terminal, CLI bar and session write-through (umbrella AC-8) | Done: 83df428503; `TestInEntryKeyLeafRefusal`, `TestWebTerminalKeyLeafFormStoresKeyedEntry`; journal `parser-refuses-a-form-its-producer-emits.md` 2026-10-13 and `guard-added-to-one-half-of-a-pair.md` 2026-10-13 read `fixed:` |
| AC-7 | OSPF, IS-IS or LDP with `interface backend vpp` (umbrella AC-9) | Done: `spec-fib-depth` Phase 13, 01250d9b63; `TestNoRegistrationDependsOnAFIBWriter`, `TestLDPRegistrationNeedsDataPlane`, `TestOSPFRegistrationNeedsDataPlane`, `TestISISRegistrationNeedsDataPlane`, `TestRSVPTERegistrationNeedsDataPlane` |
| AC-8 | Firewall family arp literal address match (umbrella AC-10) | Done: 6da2c99b2c; `TestValidateARPFamilyRefusesIPHeaderMatches`, `test/parse/firewall-arp-ip-header-match-rejected.ci` |
| AC-9 | IKE SK decrypt failure on a half-open initiator (umbrella AC-10) | Done: 9019fe4d21; `TestInitiatorAuthSurvivesUnprotectedIKEAuthResponse`, `TestInitiatorEAPSurvivesUnprotectedIKEAuthResponse`; journal guard row 2026-10-11 (IKE) marked `fixed:` on 2026-12-07 |
| AC-10 | RADIUS Filter-Id rate forms at Access-Accept and at CoA (umbrella AC-7) | Done: 2be6e0b199 and 0cc6cb1b22, both read `traffic.ParseFilterIDRate`; `TestFilterIDRateReachesBothDirections`; journal helper row 2026-09-06 (RADIUS) marked `fixed:` on 2026-12-07 |
| AC-11 | A build without BGP reads a config that holds `environment chaos` (item 8) | The block is refused as unknown, because the module that declares it belongs to BGP. A build with BGP accepts the block and sets the same keys as today |
| AC-12 | A feature carries an `environment` leaf into its env key (item 9) | The feature registers the pair itself, with no edit in `internal/component/config`, and a pair whose key nobody registered is refused by a test, not by the first `env.Set` of a daemon |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates |
|------|------|-----------|
| named at design, one red-first test per open item | the owner's package | AC-1 to AC-4 |

### Functional Tests
| Test | Validates |
|------|-----------|
| named at design | AC-3 |

## Subsystems changed

Declared when this spec moves to `design`, one bullet per narrowest directory, from the producers under Current Behavior; the doors and design pages it owes are derived from that list then.

### Documentation Update Checklist (BLOCKING)
- [ ] `docs/architecture/traffic/traffic-usage.md` - protocol names from `firewall.ProtocolName`

## Implementation Steps

1. Design: re-verify each open item at HEAD, declare Subsystems changed, locate the web rollback and geodns TTL pairs.
2. One commit per fact: move every caller to the owner, delete the copy, add its red-first test (AC-1 to AC-4).
3. Re-run every owned row's reproduction and close the row with its test name (AC-5).

## Work Not Done

| Item | Owner |
|------|-------|
| iface resolver `onLinkEvent` keeps the old drop shape (guard row 2026-08-18) | `plan/release/fixes/spec-network-services-1-iface-dataplane-defects.md`, whose AC-2 makes `onLinkEvent` lossless and non-blocking on the monitor loop |
| Hub TLS rotation, hub CR handling, the policy-route protocol leaf (umbrella AC-10) | `plan/release/fixes/spec-daemon-runtime-one-off-defects.md`, `plan/release/fixes/spec-daemon-runtime-one-off-defects-4-hub-runtime.md`, `plan/post-release/features/spec-network-services-2-firewall-policyroute-defects.md` |
| The VPP ARP/ND verifier pair (umbrella AC-10) | `spec-firewall-vpp-apply-before-connect` (AC-2) |
| The bounded govpp channel (umbrella AC-6) | none: done in 7ad23a4c0d, `(*Connector).NewChannel` in `internal/component/vpp/conn.go`, held by `TestEveryVPPChannelHasReplyDeadline` |
| The fact-owner analyzer shape for a procfs sysctl write outside `internal/core/sysctl` (umbrella AC-1) | `plan/post-release/engineering/spec-one-owner-per-domain-fact-tooling.md` |

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `helper-bypassed-by-an-open-coded-copy.md` | 2026-08-22 | `protoName` fourth IP-protocol name table |
| `helper-bypassed-by-an-open-coded-copy.md` | 2026-09-14 | rp_filter word set declared in two packages |
| `helper-bypassed-by-an-open-coded-copy.md` | 2026-10-13 | VRRP writes procfs sysctls bypassing `internal/core/sysctl` |
| `helper-bypassed-by-an-open-coded-copy.md` | 2026-10-10 | `dockerDefaultHead` AppArmor copy omits the signal rule |
| `guard-added-to-one-half-of-a-pair.md` | 2026-10-11 | web commit audits on output text, discard on a success signal |
| `guard-added-to-one-half-of-a-pair.md` | 2026-08-22 | web `ChangeCount` and `/config/diff` body from two producers |

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1..AC-5, AC-11 and AC-12 demonstrated; AC-6 to AC-10 recorded done
- [ ] Every owned row's reproduction no longer reproduces
- [ ] Targeted tests pass: `./le test unit` over the changed packages, and the functional tests named at design

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional `.ci` tests for end-to-end behavior
