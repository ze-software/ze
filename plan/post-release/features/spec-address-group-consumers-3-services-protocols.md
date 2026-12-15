# Spec: address-group-consumers-3-services-protocols

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | protocol |
| Priority | P3 |
| Subsystem | services |
| Release reason | Extends a post-release capability: `policy address-group` reaches the detection plugins, GeoDNS, RSVP-TE and IPsec address matches. |
| RFC gaps | - |
| Depends | `spec-policy-address-group` (closed in 8baed458a8) |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-15 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

The foundation, `spec-policy-address-group` (closed in 8baed458a8), owns
the policy registry, the shared YANG type `address-member`, the reference
walk and the member checks. This design applies the rulings in
`plan/records/ruling-policy-address-group-everywhere.md` to these matches.
The operator can define `policy { address-group branches { cidr [ 10.1.0.0/24 10.3.0.0/24 ]; } }`
once and use `@branches` in an IPsec traffic selector and a DDoS rule. The
operator edits the group when a branch joins. Neither consumer stores a
second definition.

| # | Config path | Shape | What it gains |
|---|-------------|-------|---------------|
| M8 | `anomaly shape allowlist` | leaf-list | `@group`; an entry that does not parse is refused instead of dropped |
| M9 | `ddos detect policy rule <prefix>` | list key with action, match, scope | `@group` key: one rule per member carrying the entry's leaves  |
| M10 | `service geodns source <prefix>` | list key with host-set | `@group` key: one source per member carrying the host-set  |
| M17, M18 | `rsvp-te reservation-policy rule * sender-prefix` / `endpoint-prefix` | single leaves | `@group`: the rule matches a sender in any member and an endpoint in any member |
| M19 | `vpn ipsec site-to-site peer * authentication certificate-url-allow` | leaf-list | `@group` |
| M21 | `vpn ipsec policy * local prefix` / `remote prefix` | single leaves | `@group`: project each same-family pair through the existing SPD direction, port, ICMP and forwarding rules |
| M22 | `vpn ipsec site-to-site peer * traffic-selector * local prefix` / `remote prefix` | single leaves | `@group`: one selector pair per same-family member pair, proposed in one TSi and one TSr within the peer limit |

M23 (the looking glass's next-hop ranges), proposed here by the census, is in `plan/post-release/features/spec-address-group-consumers-2-bgp-policy.md`, which already changes its reader's package. Service `allow-from`/`deny-from` (dns-resolver and as112 included) are `plan/post-release/features/spec-service-source-access-lists.md`'s.

A source in `policy` has one spelling. These consumers take the `cidr`
source, including bare hosts and the lone `none`. They read the committed
configuration and declare no live reader extension. The reference source
rejects a `dns` or `url` group there, even if a cached result exists. The
remote-group spec owns those sources. The forwarding spec owns the other
group kinds and the conversion of firewall sets. This spec introduces no
local namespace or Go registration per leaf.

A defined empty group can be held in reserve. With `address-group standby { }`
under `policy`, `allowlist [ @standby 192.0.2.7 ]` protects the host immediately.
Filling `standby` then protects its members too. The same rule applies to
the keys of one DDoS rule list or GeoDNS source list. A single prefix leaf,
such as a reservation rule's sender, has no sibling values. A second rule
with a different index does not make that leaf a mixed list.

Explicit `none` and a group holding it are valid even in a deny or discard
rule. A key may name such a group but cannot be the keyword itself. An
explicit match for nobody never becomes a wildcard. IPsec refuses a
traffic selector that would leave a peer with no pairs, because the peer
would then accept any proposal. The exact cases are in Data Flow.

Literal changes also reach hosts, malformed allowlist members, and prefixes
with host bits. At every position the foundation normalizes a bare host to
/32 or /128, and refuses a prefix with host bits with the network as the fix.
The acceptance tests cover both literal and group paths.

## Required Reading

### Architecture Docs
- [ ] `spec-policy-address-group` (closed in 8baed458a8) - the foundation
  → Constraint: one type, one resolution; unknown names are errors; the reference walk rejects a list of only empty groups and distinguishes an explicit match for nobody
- [ ] `ai/doors/system.md`, `internal/plugins/anomaly/README.md` - forked plugins, silent skips
  → Constraint: every plugin must declare `ConfigReads: policy` and consume only delivered JSON sections; `geodns`, `rsvpte` and `ike` run forked in the daemon today, while `anomaly-shape` and `ddos-detect` still bind the in-process `ze.EventBus` (`ConfigureEventBus`) until the event-bus process-boundary spec lands, so their section-delivery isolation is proven by JSON `[]sdk.ConfigSection` unit tests rather than forked daemon `.ci` runs; the DDoS detector's own comment says plugins see only their own subtree today
- [ ] `internal/plugins/rsvpte/README.md` - RSVP-TE
  → Constraint: RFC text and freeRouter judge wire changes; the reservation policy is a local admission decision on an unchanged wire
- [ ] `internal/component/ike/README.md` - IKE and IPsec
  → Constraint: strongSwan proves IPsec changes (`./le test integration interop-ipsec`); "Configured is not negotiated"
- [ ] `standards/rfc/short/rfc7296.md` - IKEv2
  → Constraint: RFC 7296 Section 3.13: a packet matches a TSi/TSr when it matches one selector of each, so a Child SA carries every combination; Section 2.9: the responder may narrow
- [ ] `docs/architecture/core-design.md`, Design decisions
  → Constraint: "Ze always starts": a service plugin's group refusal at start leaves that service off with its doctor code; IPsec, DDoS, GeoDNS and anomaly are not essential services

**Key insights:**
- `validateSelectorCombinations` already refuses a selector list whose local and remote entries are not all combined, quoting RFC 7296 Section 3.13; a group pair expanded as the full same-family cross product is exactly the set one TSi and one TSr carry.
- `SPDPolicy.validate` requires two prefixes. A traffic-selector list can be absent, but a written entry requires both sides. The meaning of omission differs.
- `docs/guide/ipsec.md`, Security Policy Database entries, describes one selector per entry. The group case departs from that cardinality while preserving the restrictions on ports.
- `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, Decisions and Facts, records the existing 64-pair bound and the lab peer's selector handling.
- `docs/architecture/config/yang-config-design.md`, Design decisions, sets the semantics of empty lists, reserved groups and `none`.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/anomaly/shape/config.go` - `ParseConfig` reads `allowlist` with `configvalue.LeafList` and keeps only entries that parse as a prefix
- [ ] `internal/plugins/ddos/detect/config.go` - `parsePolicy` turns each `rule` key into a `PolicyRule`, masking it, with action, match and scope defaults
- [ ] `internal/plugins/ddos/detect/policy.go` - `evaluate` picks the longest matching rule, deny winning a tie; `matches` tests the victim or every source
- [ ] `internal/plugins/geodns/config.go` - the `source` map becomes masked `sourceEntry` values with their host-set
- [ ] `internal/plugins/rsvpte/policy.go` - `parseReservationPolicyRule` reads one IPv4 `sender-prefix` and one `endpoint-prefix`; `parseReservationPolicyPrefix` refuses a non-IPv4 prefix
- [ ] `internal/component/ike/ipsec/config_auth_policy.go` - `parseCertificatePolicy` masks each `certificate-url-allow` prefix
- [ ] `internal/component/ike/ipsec/spd_policy.go` - `parseSPDPolicy` reads one `local` and one `remote` prefix through `net.ParseCIDR`
- [ ] `internal/component/ike/ipsec/traffic_selector.go` - `parseTrafficSelector` reads one prefix per side through `net.ParseCIDR`
- [ ] `internal/component/ike/engine/config.go` - `validateTransportOnePair` refuses more than one selector entry in transport mode; `validateSelectorCombinations` refuses an incomplete combination set (RFC 7296 Section 3.13)
- [ ] `internal/component/ike/engine/ts_narrow.go` - `policyPairs` turns each configured selector into one TSi/TSr pair

- [ ] `internal/component/ike/engine/spd_policy.go` - `spdEntryPolicies` projects one pair into the requested directions, ICMP masks and transit policies. `reconcileSPDPolicies` and `installSPDPoliciesAtStart` operate on names, then the projected entries
- [ ] `internal/component/ike/engine/spd_order.go` - `spdOrderRefusals` checks operator entries against other entries and peers
- [ ] `internal/component/ike/wire/payload_ts.go` - `PayloadTS.WriteTo` narrows the count to a byte without checking that it fits. `internal/component/ike/engine/auth.go` `buildEncryptedMessageEx` writes the body before checking the new offset against the buffer size
- [ ] `internal/component/config/service_blocks.go` - `excludeInvalidServiceBlocks` groups schema and original-tree failures, removes scoped blocks and repeats
- [ ] The five consumer `register.go` files - GeoDNS and IKE register service blocks today. The others do not. The detector and shaper read nested roots. IKE reads PKI as well as VPN
- [ ] `internal/plugins/rsvpte/yang/ze-rsvp-te-conf.yang` - both reservation prefixes have a length limit and `ze:validate "ipv4-prefix"`. Their parser masks host bits. The IPv4 literal check belongs after resolution
- [ ] `internal/plugins/geodns/yang/ze-geodns-conf.yang` - the prefix description promises masking, while the parser masks when constructing the matcher. The host-set reference is already a required-instance leafref

**Behavior to preserve:**
- Every canonical literal keeps its match. Oversized traffic-selector policies gain an explicit refusal, including literal-only lists. Preserve existing refusal words for unaffected checks
- DDoS longest-prefix evaluation with deny winning a tie; GeoDNS longest-prefix answer; RSVP-TE rule order
- The selector combination and transport-mode refusals, and their RFC quotes
- `ze config validate` and commit still refuse unknown names, malformed addresses and invalid consumer settings

**Behavior to change:**
- The leaves above take the shared type and accept `@group`; host bits refused; anomaly refuses rather than drops
- One SPD entry can install several kernel entries; one selector entry can yield several pairs

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Shared type, source, resolution | foundation, Task, `policy.Registry` and `internal/core/policygroup` | The planned shared reference source checks the complete list, including keys | Use the foundation's definition lookup over the delivered section. Never call a different process's registry or keep a consumer name map |
| Reference walk | `internal/component/config/validate_sections.go` `referenceFailures` | Walks the whole plugin map even outside `validatedSections` | Covers all consumers without adding a feature name to the section list |
| Scoped refusal | `internal/component/config/service_blocks.go` `RegisterServiceBlock`, `excludeInvalidServiceBlocks` and `tree_validators.go` `RegisterScopedTreeValidator` | Keeps a strict refusal on reload and omits the service at start | Reuse the two existing blocks and add three. Attach consumer-specific checks to the same scope |
| Delivery | `internal/component/plugin/server/startup.go` `joinConfigReads`, `internal/component/config/plugin_verify.go` `VerifyPluginConfigMapTransition` | Runtime and offline paths combine owned and read roots | Add `policy` to five registrations. Resolve from a complete candidate before verify or configure |
| Shaper | `anomaly/shape/config.go` `ParseConfig`, `match.go` `allowlisted` | Protects overlapping entities | Feed checked prefixes to the existing overlap test |
| DDoS | `ddos/detect/config.go` `parsePolicy`, `policy.go` `evaluate` | Selects by longest matching prefix and deny on ties | Expand before selection. Keep defaults and source reevaluation |
| GeoDNS | `geodns/config_tx.go` `parseGeoDNSSections`, `source.go` `buildMatcher`, `internal/core/dnsserver` `BuildMatcher` | Installs a matcher and resolver snapshot through `sdk.ConfigTx` | Build once with expanded source entries. Keep host-set leafrefs, ECS and serial handling |
| RSVP-TE | `rsvpte/policy.go` `parseReservationPolicyRule`, `reservationPolicy.allows` | Ordered permit or deny with optional IPv4 fields | Check a union per side and retain the distinction between omitted and matching nobody |
| Certificate URL | `ipsec/config_auth_policy.go` `parseCertificatePolicy`, `engine/doctor_certurl.go` `allowedByOperator`, `engine/cert_payload.go` certificate fetch | Explicit exceptions to destination restrictions | Feed the same resolved exceptions to the fetcher and doctor |
| Configuration staging | `ike/engine/config.go` `parseVPNSections`, `parseIPsecSections`, `validateIPsecSections` | Verify reads the candidate without loading PKI. Configure loads PKI | Resolve before each parse and keep verify free of side effects |
| Selector validation | `ike/ipsec/traffic_selector.go` `parseTrafficSelectors`, `ValidateTrafficSelectors`, `engine/config.go` `validateTransportOnePair`, `validateSelectorCombinations` | Keeps written order, checks ports, families, transport and complete combinations | Validate expanded selectors and keep the written entry number for refusals |
| Narrowing | `ike/engine/ts_narrow.go` `policyPairs`, `missingCombination`, `crossPairs`, `closedSubset`, `answerPairs` | Skips cross-family or disjoint-protocol combinations. Caps an answer at 64 pairs | Apply the same bound to the proposed configuration. Retain the existing narrowing and combination rules |
| Serialization | `ike/engine/ts_narrow.go` `pairsToWire`, `selectorsToWire`, `ike/wire/payload_ts.go` `PayloadTS.WriteTo` | Writes one selector count per side | Guard each side at the wire boundary and reject before writing an invalid body |
| SPD | `ike/ipsec/spd_policy.go` `SPDPolicy.validate`, `engine/spd_order.go` `spdOrderRefusals`, `engine/spd_policy.go` `spdEntryPolicies`, `reconcileSPDPolicies`, `installSPDPoliciesAtStart` | Validates and projects one prefix pair per name, with undo and startup diagnostics | Retain one name, project its pair set through the same functions and account for partial failure |
| Interop | `test/interop-ipsec/scenarios/responder-two-subnets/`, `internal/le/interoplab/ipsec/checkers.go` `checkResponderTwoSubnets` | strongSwan proposes two local selectors to Ze | Keep the literal scenario and add both group roles with traffic checks |

## Design documents

The pages are DERIVED: `./le spec design documents spec plan/post-release/features/spec-address-group-consumers-3-services-protocols.md`.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | shared policy and firewall contracts | "All firewall tables referencing a dynamic policy group" | agrees | Service and protocol readers require configured prefixes. They do not acquire the firewall packet-set capability. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | shared policy and firewall contracts | "Refresh the shared expiry of a learned address" | agrees | This consumer does not insert learned addresses. Looking up a group never refreshes a learned deadline. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "The 2026-12-13 cross-table row above is narrowed under the Linux `nf_tables` limit: restrict each `dynamic` address group to at most one firewall table, keeping Ze's 1:1 kernel table model." | agrees | Service and protocol consumers here read static `cidr` groups and refuse `dynamic` groups at commit; the single-table dynamic rule is unaffected. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads via in-place chain and rule updates; flush and recreate a dynamic set only when its own `size` or `family` changes." | agrees | None of these consumers owns dynamic firewall sets; the Decision 7 kernel spike selected flat XFRM pair projection rather than nftables sets for local IPsec SPD. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/interoplab/ipsec` | "For Codex CLI, use the in-process adapter and verified reads" | agrees | IPsec interop fixtures leave the adapter and its read checks unchanged. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "Keep existing plugin failure handling" | agrees | Group validation changes neither plugin selection nor the outcome of startup failures. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "Each plugin registers its own implied entry" | agrees | Superseded on 2026-12-14. Group resolution requires no additional plugin registration for failure handling. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/anomaly` | "Static policy groups hold values without per-entry expiry." | agrees | Protocol consumers use the same static membership as the firewall. No timer is attached to a selector. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/ike/engine` | "Ze always starts. The configuration of one service never" | agrees | A group refusal at start in DDoS, GeoDNS, anomaly, RSVP-TE or IPsec leaves that service off with its doctor code, through the scoped blocks below. Commit and reload refuse |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/ike/engine` | "The two rows of 2026-11-26 above hold for the" | agrees | None of these consumers is an essential service |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/ike/engine` | "A configuration that holds such a mismatch is refused" | agrees | Different subject; group refusals are the same at commit, reload, start and validate |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/ike/engine` | "A commit fails when it configures a feature that" | agrees | Different subject; no data-plane declaration changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/ike/engine` | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/ike/engine` | "Every data-plane selector names the plane it programs, `kernel`" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/ike/engine` | "BGP egress next-hop rewriting belongs exclusively in the export" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/ike/engine` | "Egress export chains configure next-hop rewriting through one underlying" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/ike/engine` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/ike/engine` | "Within an export chain, explicit next-hop sets (`self`, `unchanged`" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/ike/engine` | "Explicit next-hop addresses in" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/ike/engine` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/ike/engine` | "Every automatic filter-chain member Ze inserts" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/ike/engine` | "The rule of 2026-11-23 above, that a configuration which" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/ike/engine` | "When a plugin whose `mandatory` value is `yes` fails" | agrees | Superseded on 2026-12-14. Existing service blocks and startup refusals remain in force. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/ike/engine` | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/ike/engine` | "An incomplete BGP peer definition, an undecodable peer family" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/ike/engine` | "An accepted configuration commit retries every BGP neighbour whose" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/ike/engine` | "A firewall term's `source-address` and `destination-address` are leaf-lists, so" | agrees | Different consumer; `allowlist` and `certificate-url-allow` stay leaf-lists edited one member at a time |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/ike/engine` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | Different subject: the RSVP-TE reservation policy decides admission, not installation |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/ike/engine` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Same shape: group names reach the engine through the registered source only |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/ike/engine` | "A BGP prefix-list entry may name an address group" | agrees | The DDoS and GeoDNS keys follow the same expansion: each member becomes an entry carrying the written entry's other leaves |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/ddos/detect` | "Every engine operation names the message it carries or" | agrees | No engine operation is added; groups arrive as a config section |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/ddos/detect` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Different subject |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/ddos/detect` | "At boot, a plugin that only an optional dependency" | agrees | Reading `policy` loads no plugin |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/ddos/detect` | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | Different subject |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/plugins/geodns` | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | Different subject; GeoDNS's listeners are unchanged |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/plugins/geodns` | "The web and looking glass use the shared" | agrees | Different subject |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/plugins/geodns` | "A certificate that cannot be presented never stops ze from starting" | agrees | Different subject |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/plugins/geodns` | "the RFC 8522 API under `/.well-known/looking-glass/` answers on every listener" | agrees | Different subject |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/ike/engine` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | The two new IPsec scenarios declare only the IPsec kernel capability the suite already needs |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/ike/engine` | "End the historical 4.2 api-flow comparison" | agrees | Different subject |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/ike/engine` | "Repair the scoped VPN helper startup race in spec #4" | agrees | Different subject |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/ike/engine` | "An install of Ze that is not a package lives under /usr/local" | agrees | Different subject |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/ike/engine` | "The launcher runs the latest installed version" | agrees | Different subject |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/ike/engine` | "The systemd unit that ze install systemd writes runs the launcher" | agrees | Different subject |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/ike/engine` | "Old versions are kept: installing a version removes no other" | agrees | Different subject |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/ike/engine` | "The version commands take the spelling the CLI grammar requires" | agrees | Different subject |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/ike/engine` | "There is no install.sh" | agrees | Different subject |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/ike/engine` | "Ze does not require root to run" | agrees | Different subject |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/ike/engine` | "A first-release version directory holds ze alone" | agrees | Different subject |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/ike/engine` | "On vendor Linux kernels, the generated ze.service unit emits the root-privileged" | agrees | Different subject |

| `docs/architecture/config/yang-config-design.md` | Design decisions | foundation | "is Ze's one named list of addresses and prefixes" | agrees | Every address match in the consumer table takes the shared type |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group` with `interface`, `mark-group` with `mark` and `mac-group` with `mac` under `policy`" | agrees | The shared address type and forwarding group types retain the selected names. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "A nonempty group with no address of the table’s family is refused even beside usable literals or groups" | agrees | Forwarding checks each group against the table before merging alternatives. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "The longest matching prefix wins across service `allow-from` and `deny-from`" | agrees | Service lookup preserves the original prefix lengths until it selects the winner. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "Equal-length matches on both service lists deny access" | agrees | The same service decision resolves equal matches for sockets and WireGuard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "A management access change that would lock out the committing session requires a confirmed commit with automatic rollback" | agrees | The management commit guard checks its own source before publication. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "Protect the entire `policy` root against data-plane pruning at startup" | agrees | The policy owner holds boot for its full root. Definition errors retain their narrower scope. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "Investigate chained set lookups and XFRM marks before setting any expansion limit on local IPsec bypass or discard policies" | agrees | Investigated via a live Linux `7.3.0-ze` netns spike (cited Facts row): chained nftables set lookups + `XFRMA_MARK` failed exact equivalence on three independent kernel behaviors, so this spec adopts flat XFRM pair projection with a proposed 256-pair per-entry ceiling (Choice C-1). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "An address group has at most one membership source among `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | The source registry enforces exclusivity. Consumers union list members and intersect distinct conditions. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "An address group `url` accepts HTTP and HTTPS without a scheme warning" | agrees | The URL worker accepts both schemes silently and verifies HTTPS. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "Use the group-level `invert yes` modifier for the complement of membership" | agrees | The policy definition owns a single modifier applied after the source union. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | The shared check rejects inverted placeholders and nobody. Live sources guard empty results before complementing. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The 2026-12-12 row above is narrowed under the Linux `nf_tables` limit: refuse `invert yes` on `dynamic` address groups at commit, while keeping `invert yes` on `cidr`, `dns`, `url` and `country`." | agrees | Every consumer here resolves static `cidr` groups where `invert yes` is supported (including family checks ahead of `Resolution.EmptyComplements`); `dynamic` groups are refused at commit. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | foundation | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | Only an all-empty list fails. A reserved group alongside other members contributes nothing |
| `docs/architecture/config/yang-config-design.md` | Design decisions | foundation | "One keyword, `none`, may stand alone in any address list and means nobody" | agrees | The source checks literal none alone, rejects it as a key and keeps absence distinct |
| `docs/architecture/config/yang-config-design.md` | Design decisions | foundation | "whose own address list is the literal `[ none ]` is accepted and blocks nobody" | agrees | A deny rule with a literal nobody matches nothing |
| `docs/architecture/config/yang-config-design.md` | Design decisions | foundation | "a deny, drop or reject rule that names an address group holding `none` is accepted and blocks nobody" | agrees | The same holds through a group. SPD discard with nobody installs no policy |
| `docs/architecture/config/yang-config-design.md` | Design decisions | foundation | "Every named definition a config references by `@name` lives under `policy`" | agrees | Only the policy registry defines these names, including the names used by keyed lists |
| `docs/architecture/config/yang-config-design.md` | Design decisions | foundation | "An address group names each source of its members by the form of its entries" | agrees | Consumers of a snapshot use cidr. The live reader extension is absent |
| `docs/architecture/config/yang-config-design.md` | Design decisions | foundation | "A list may name a defined empty group alongside other members" | agrees | The shaper list and keyed DDoS and GeoDNS lists accept standby beside other members |
| `docs/architecture/config/yang-config-design.md` | Design decisions | foundation | "The client module MUST NOT define X's settings itself" | agrees | The policy module owns the typedef. The consumers own the matches |
| `docs/architecture/config/yang-config-design.md` | Design decisions | foundation | "it is not a firewall, it is when there is a UDP/TCP connection to look at the source IP of the packet and use it against the list" | agrees | Client access to a listening service is handled separately |
| `docs/architecture/config/yang-config-design.md` | Design decisions | foundation | "wireguard should allow this rule and merge it with the firewall if the firewall is compiled, if the firewall is not present, then it should not be provided" | agrees | No WireGuard leaf changes here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | foundation | "we should use/store the hash of the yang we pre-compiled" | agrees | No change to schema caching, BFD or editor commands |
| `docs/architecture/config/yang-config-design.md` | Design decisions | foundation | "A fresh download generates the built-in YANG cache on its first build" | agrees | No change to schema caching, BFD or editor commands |
| `docs/architecture/config/yang-config-design.md` | Design decisions | foundation | "The interactive CLI and config editor follow shell key conventions" | agrees | No change to schema caching, BFD or editor commands |
| `docs/architecture/config/yang-config-design.md` | Design decisions | foundation | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | No change to schema caching, BFD or editor commands |
| `docs/architecture/config/yang-config-design.md` | Design decisions | foundation | "Standardize all BFD clients on the BGP form" | agrees | No change to schema caching, BFD or editor commands |
| `docs/architecture/config/yang-config-design.md` | Design decisions | foundation | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | No change to schema caching, BFD or editor commands |
| `docs/architecture/config/yang-config-design.md` | Design decisions | foundation | "The adoption offer is by identity (account and origin)" | agrees | No change to schema caching, BFD or editor commands |
| `docs/architecture/config/yang-config-design.md` | Design decisions | foundation | "the one typing the same changes needs" | agrees | No change to schema caching, BFD or editor commands |
| `docs/architecture/config/yang-config-design.md` | Design decisions | foundation | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | No change to schema caching, BFD or editor commands |
| `docs/architecture/config/yang-config-design.md` | Design decisions | foundation | "The config editor's session verbs are verb first" | agrees | No change to schema caching, BFD or editor commands |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/rsvpte` | "The pipe wins: a command path names the subject and stops" | agrees | No command, selector grammar or output shape changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/rsvpte` | "Every pipe operation has a generic implementation that works on any answer" | agrees | No command, selector grammar or output shape changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/rsvpte` | "reserve storage for its restart marker before it is needed" | agrees | No command, selector grammar or output shape changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/rsvpte` | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | No command, selector grammar or output shape changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/rsvpte` | "continues to confine" | agrees | No command, selector grammar or output shape changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/rsvpte` | "are declarative through configuration editing and" | agrees | No command, selector grammar or output shape changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/rsvpte` | "they change the machine's state directly, in place of the Unix commands" | agrees | No command, selector grammar or output shape changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/rsvpte` | "Each operational subject owns one rich, logically nested data tree" | agrees | No command, selector grammar or output shape changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/rsvpte` | "are standard pipe commands across subjects" | agrees | No command, selector grammar or output shape changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/rsvpte` | "fits the terminal horizontally" | agrees | No command, selector grammar or output shape changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/rsvpte` | "Identity-keyed maps no longer exist" | agrees | No command, selector grammar or output shape changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/rsvpte` | "Carry both fields with distinct meanings on all five commands" | agrees | No command, selector grammar or output shape changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/rsvpte` | "Uniform route payload shape and pipe lookup" | agrees | No command, selector grammar or output shape changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/rsvpte` | "declares one default selector" | agrees | No command, selector grammar or output shape changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/rsvpte` | "names a view that command registers" | agrees | No command, selector grammar or output shape changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/rsvpte` | "is refused by the dispatcher with a problem, a why and a fix" | agrees | No command, selector grammar or output shape changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/rsvpte` | "the type of the key's value, and has its default key" | agrees | No command, selector grammar or output shape changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/rsvpte` | "is a registered BGP address-family name only" | agrees | No command, selector grammar or output shape changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/rsvpte` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | No command, selector grammar or output shape changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/rsvpte` | "A command may not register a view" | agrees | No command, selector grammar or output shape changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/rsvpte` | "A configured object whose name is the word of a child command" | agrees | No command, selector grammar or output shape changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/rsvpte` | "is an IP form and only an IP form" | agrees | No command, selector grammar or output shape changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/rsvpte` | "is pre-processing: it narrows the command's own data" | agrees | No command, selector grammar or output shape changes |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The BGP peers are their own subject, `show bgp peer`, singular as every command is" | agrees | No command, selector grammar or output shape changes |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`show bgp peer` answers the peer rows themselves, a list, not the overview record" | agrees | No command, selector grammar or output shape changes |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`show bgp \| summary` answers the BGP summary as the summary command of the other NOSes does" | agrees | No command, selector grammar or output shape changes |
| `docs/architecture/api/commands.md` | Design decisions | derived | "In `\| text` and `\| table`, the state cell of each peer of `show bgp \| summary` takes the Junos `State\|#Active/Received/Accepted/Damped` form" | agrees | No command, selector grammar or output shape changes |
| `standards/rfc/short/rfc7296.md` | Compliance Checklist | `internal/component/ike/engine` | "[RFC7296-2.9-1] [MUST] When the responder chooses a subset of the traffic proposed by the initiator, it narrows the Traffic Selectors to some subset of the initiator's proposal (provided the set does not become the null set). (§2.9)" | agrees | Preserve order and narrow through the existing subset selection |
| `standards/rfc/short/rfc7296.md` | Compliance Checklist | `internal/component/ike/engine` | "[RFC7296-2.9-2] [MUST] If the responder's policy allows it to accept the first selector of TSi and TSr, then the responder MUST narrow the Traffic Selectors to a subset that includes the initiator's first choices (§2.9)" | agrees | Preserve order and narrow through the existing subset selection |
| `standards/rfc/short/rfc7296.md` | Compliance Checklist | `internal/component/ike/engine` | "[RFC7296-3.13.1-1] [MUST] For protocols for which port is undefined (including protocol 0), or if all ports are allowed, this field MUST be zero. (§3.13.1)" | agrees | The existing port encoder handles every expanded pair |
| `standards/rfc/short/rfc7296.md` | Compliance Checklist | `internal/component/ike/engine` | "[RFC7296-3.13.1-2] [MUST] For protocols for which port is undefined (including protocol 0), or if all ports are allowed, this field MUST be 65535. (§3.13.1)" | agrees | The existing port encoder handles every expanded pair |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike/engine` | "Each IKEv2 TS payload has a one-octet count and carries one or more selectors (1 to 255). A packet matches one selector on each side, allowing every combination of TSi and TSr." | agrees | Check both payload counts and combination closure separately from the negotiated peer pair limit. |
| `standards/rfc/short/rfc7296.md` | Compliance Checklist | `internal/component/ike/engine` | "[RFC7296-2.23.1-1] [MUST] For transport mode, it MUST use exactly one IP address in the TSi and TSr payloads" | agrees | Preserve the single host on each side after expansion. |
| `standards/rfc/short/rfc7296.md` | Compliance Checklist | `internal/component/ike/engine` | "[RFC7296-3.13.1-3] [MUST] Systems working with [IPSECARCH] that wish to indicate "OPAQUE" ports, but not "ANY" ports, MUST set the start port to 65535 and the end port to 0. (§3.13.1)" | agrees | The codec recognizes OPAQUE on the wire. Configuration still refuses OPAQUE through `checkPortProgrammable` in `internal/component/ike/ipsec/traffic_selector.go` for every expanded pair. |
| `docs/guide/ipsec.md` | Security Policy Database entries | `internal/component/ike/ipsec` | "An entry installs one selector" | departs | A group can yield multiple same-family prefix pairs. Each projected selector retains the current port restrictions |
| `docs/guide/ipsec.md` | Security Policy Database entries | `internal/component/ike/ipsec` | "Both prefixes are required, and they must share an address family." | agrees | Require both sides and a common family for each concrete pair |
| `docs/guide/ipsec.md` | Traffic selectors and narrowing | `internal/component/ike/engine` | "When the list is absent the peer accepts whatever the remote endpoint proposes." | agrees | A list resolving to nobody must never look absent |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Decisions | `internal/component/ike/engine` | "an answer expanding past `answerPairsMax` (64) policies is refused" | agrees | Bound the configured pair set as well and never relax the answer check |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike/engine` | "In strongSwan 6.1.0 tunnel mode, charon proposes the configured selector list on each side. For an incoming list it intersects every configured selector with every supplied selector and removes duplicates. Two disjoint matching subnets can therefore survive on the same side of one Child SA." | agrees | The scenarios exercise both roles with two disjoint subnets on one side |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike/engine` | "On Linux `7.3.0-ze`, chained `nftables` set lookups (`inet` 8×9 interval sets) + `XFRMA_MARK` fails exact equivalence for local IPsec SPD policies on three independent kernel behaviors: (a) on IPv6 local OUT under `unmatched discard` (prio `0xffffffff`) or an overlapping unmarked OUT `BLOCK` (prio `500`), Linux's initial route+XFRM lookup hits `BLOCK` (`-EPERM`, `XfrmOutPolBlock+1`) before `NF_INET_LOCAL_OUT` (`type route hook output priority -150`) runs (`nft_mark_pkts=0`), so a higher-priority marked `BYPASS` (prio `100`) never runs; (b) on IPv4 local OUT under `unmatched allow`, a marked `DISCARD` (prio `100`) fails to drop the packet even though `output` marks it (`nft_mark_pkts=1`, `writeErr=nil`, `received=true`); (c) on inbound (IN) and forwarded transit (FWD/OUT), `policyroute`'s `inet ze_pr` executes full-32-bit `meta mark set 0x50001` (`Mask 0xFFFFFFFF`), clobbering the XFRM mark and causing catch-all `BLOCK` drops in both directions (`XfrmInPolBlock+1` IN, `+2` FWD). Flat XFRM pair projection passes every equivalence check (IPv4 and IPv6 local OUT+IN under `unmatched discard`, bidirectional forwarded transit, local OUT priority interleaving prio 100 bypass over prio 500 discard, ICMP type/code masks `type=8/0xffff code=0/0xffff`, partial-install rollback of 50/72 pairs in 2.34 ms with 0 errors) at measured kernel timings: 8×9 (72 pairs, 288 policies) install 3.82 ms / list 0.44 ms / remove 3.66 ms; 16×16 `invert yes` (256 pairs, 1,024 policies) install 13.94 ms / list 6.23 ms / remove 15.51 ms; 32×32 (1,024 pairs, 4,096 policies) install 60.27 ms / list 8.74 ms / remove 113.41 ms." | agrees | Chained nftables + XFRM marks is rejected on measured Linux `7.3.0-ze` evidence; this spec adopts flat XFRM pair projection with a proposed 256-pair per-entry ceiling (Choice C-1). |
| `docs/architecture/dns/geodns.md` | State snapshot | `internal/plugins/geodns` | "published as one atomic snapshot" | agrees | Publish all expanded source entries and the matcher in the same generation |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point

Write `@branches` at a match in the Task table. Every changed leaf and key
imports `ze-policy-conf` for the shared type. Remove the two RSVP-TE string
length checks and `ze:validate "ipv4-prefix"` annotations, which would reject a
`@group` name before resolution. Keep `rsvp-te` in `validatedSections`
(`internal/component/config/validate_sections.go`) so YANG range, length and
pattern validation stays active for the rest of `rsvp-te` and
`ValidatorSectionCoverage()` remains clean with zero unaccounted sections
(update the stale `validatedSections` comment alongside the YANG change). The
owner updates the descriptions and completion help with the accepted families
and examples. GeoDNS retains the separate host-set leafref.

### Transformation Path

1. At editor commit, reload, start and `ze config validate`, the foundation
   checks the whole tree. It handles host bits, unknown names, missing
   definitions, an empty consumer list and the distinction between `none`
   and an empty group. Resolve each entire key set or leaf-list together.
   Retain the contribution of each key so that an empty key beside a real
   key does not become an independent singleton refusal.
2. Each owner registers its group-dependent checks through
   `RegisterScopedTreeValidator` under its own block. Use the same pure
   expansion in the tree check and the plugin parser. Because
   `excludeInvalidServiceBlocks` (and strict `ValidateCustomSections`) runs
   `validateOriginalTreeAll` / `validateOriginalTree` BEFORE
   `validateCustomSectionsSchema` and `referenceFailures` on every pass, each
   scoped original-tree validator MUST defer any shared member or reference
   failure from `policygroup.ResolveStatic` (unknown name, host bits,
   empty-only list, malformed group definition, live source) by returning nil
   for that error rather than failing early. That deferral lets
   `referenceFailures` run, lets `excludeInvalidServiceBlocks` exclude an
   invalid `policy/address-group[*]` definition block first (preserving
   `ExcludedBlock.LeftOut` cause propagation on pass 1), and ensures the
   canonical foundation refusal is reported rather than a preemptive consumer
   error. Only when `ResolveStatic` succeeds does the scoped validator enforce
   consumer-specific invariants (DDoS/GeoDNS collisions, RSVP-TE IPv4-only
   family checks, IPsec pair budget, combination closure and SPD family
   compatibility). Never run the parser with a partially valid member set.
   A consumer refusal names the path, the contributing key or group, the
   reason and a concrete edit. For example, if two source entries assign
   different host-sets to 192.0.2.0/24, name both keys, explain that there
   is no unique answer and offer `delete service geodns source @west`.
3. Reuse the service blocks at `service/geodns` and `vpn/ipsec`. The
   remaining owners register `anomaly/shape`, `ddos/detect` and `rsvp-te`
   from their own packages. A failure at start excludes that block through
   `excludeInvalidServiceBlocks`. Never strip just the bad allowlist or
   reservation policy and run the service unrestricted. Keep unrelated
   roots and siblings. Verify that an excluded block, including one whose
   plugin has another reason to load, activates no default service. The
   hub reports the path and fix in the log and doctor under the same code.
   A strict refusal leaves the running generation intact.
4. Add `policy` to all five `ConfigReads` declarations. Keep the existing
   owned roots, the IKE `pki` read and the SDK's `WantsConfig` unchanged.
   Build the lookup over the complete candidate before decoding the owned
   section, regardless of section order. In IKE, use the same lookup from
   `parseVPNSections`, `parseIPsecSections` and the full-tree doctor callers
   of `ParseIPsecConfig`. A missing delivered root fails a named lookup.
   Reading `policy` alone never starts a plugin.
5. Verify stages an immutable expansion, apply installs it, and a transaction
   rollback restores the previous generation. Resolve again on a group-only
   edit. Compare effective values so unrelated policy edits cause no detector
   restart, listener rebind or tunnel reset. Exercise apply followed by
   another participant refusing, including the current no-op rollback
   callbacks of anomaly and DDoS. Make these restore the old configuration
   using the existing transaction stages. A deleted root must clear state.

### Matches after expansion

| Match | Nonempty members | Explicit nobody | Duplicates and omissions |
|-------|------------------|-----------------|--------------------------|
| Shaper | Protect either family on overlap | No protected source from this member | Collapse repeats |
| DDoS rule key | Carry action, match and scope through defaults on each prefix | A group holding nobody contributes no rule | Identical settings merge. Conflicts name both keys and fail. Preserve longest prefix, deny tie and default action |
| GeoDNS source key | Map each prefix to the written host-set | A group holding nobody contributes no source | Merge identical answers, refuse conflicting host-sets. Keep longest prefix |
| Reservation rule | Match any IPv4 member per side, both sides together. Check `Contribution.HasIPv4` BEFORE treating `Resolution.EmptyComplements` as nobody, so a nonempty IPv6-only value (including `cidr [ ::/0 ]; invert yes;`, where `HasIPv4 == false, HasIPv6 == true`) is refused per Decision 3 | `LiteralNone`, `NobodyGroups`, or an IPv4-represented `EmptyComplements` (`HasIPv4 == true`) means that side never matches, even on deny | An omitted side matches any address. Ordered rules and default action remain |
| Certificate exception | Add the resolved prefixes to the fetcher's exceptions | Add no exception | Preserve public defaults and require hash-and-url for a written exception list |
| Operator SPD policy | Check family compatibility (`Contribution.HasIPv4` / `Contribution.HasIPv6`) between two nonempty sides BEFORE treating `Resolution.EmptyComplements` as inert; refuse two nonempty sides with no represented family in common (e.g., IPv6-only `cidr [ ::/0 ]; invert yes;` paired with IPv4-only `10.0.0.0/24`) per Decision 3. Project every distinct same-family pair | Either side being family-neutral explicit nobody (`LiteralNone` / `NobodyGroups`), or a family-compatible `EmptyComplements` (both sides share a represented family before inversion, leaving zero concrete pairs), makes the named policy inert, even for discard | Two written sides required. No family in common fails for two nonempty sides |
| Peer traffic selector | Check family compatibility (`HasIPv4` / `HasIPv6`) between two nonempty sides before treating `EmptyComplements` as zero pairs, so disjoint families fail as family mismatch. Expand each entry to distinct same-family pairs | Contributes no pair. Refuse an explicitly configured list that contributes zero in total | Two sides required per entry. An absent list alone retains unrestricted negotiation |

For DDoS `match source`, preserve the semantics of writing each prefix
as a separate rule. At characterization, all known sources must be within
one expanded prefix. Sources split across two disjoint prefixes do not
match either rule. At fast emit a source-only rule still cannot match.

A group holding nobody beside real members adds nothing. A defined empty
group behaves the same in a mixed list, but an all-empty list is refused
before consumer expansion. A bare `none` cannot appear beside another
literal or name. In a key, a group holding `none` or a valid empty complement can
represent nobody. The explicit nobody column also governs empty complements
in all rows. Preserve provenance so a missing reference still fails.
Validate the other fields even on a dormant entry, including actions,
host-set references, protocols, port forms and explicit order.

### IPsec expansion and bounds

Keep the written name, number and match metadata on the entry. Split each
side by family, remove exact repeats and iterate local then remote members
in written order within each family. Keep IPv4 and IPv6 combinations
separate. A pair carries the entry's protocol and both ports. Reject a
nonempty entry with no common family. Preserve ICMP family checks on each
pair. Keep the first occurrence of equal effective selector pairs in the
peer's `GetListOrdered` order. Never drop a more specific prefix as redundant.

For a configured peer, stop at the first pair over `answerPairsMax` (64)
across **all** traffic-selector entries. Count distinct pairs while
iterating, before constructing a cross product or calling
`missingCombination`. A single entry with more than 64 same-family
products cannot fit. Check that by division before multiplication,
subtracting earlier families from the available budget. For multiple
entries, retain at most 64 distinct keys and stop at the first excess.
Report the peer, contributing entry and group, the 64-pair capacity, and
the exact command to remove an excess member. Never truncate a proposal.
A transport peer retains the one-written-entry limit and the one-effective-
host-pair limit. Validate all expanded members before collapsing repeats.
Keep `validateSelectorCombinations` over the complete peer, so two
independent entries never grant an unwritten cross combination. The
existing answer bounds, narrowing and rekey rules still apply. Move the
shared pair limit into the lower `ipsec` package and refer to it from
the engine so the parser needs no reverse import. Keep the SPD budget
separate. An otherwise valid literal list of 65 distinct pairs now fails
at validation because Ze cannot accept a complete answer for it.

Section 3.13 of RFC 7296 allows 1 through 255 selectors **per payload**.
This count is distinct from Ze's limit on pairs. Guard the count in
`selectorsToWire` and at serialization, including `buildEncryptedMessageEx`
and `Message.CheckedWriteTo`. Reject an invalid count before writing a
header, casting the count or emitting any bytes. The unchecked
`PayloadTS.WriteTo` must return zero without mutation for an invalid count,
and no enclosing writer may treat that as an empty valid payload. Have
`Message.WriteTo` preflight the same count before touching the header,
and propagate serialization errors to every proposal and rekey caller.
Preflight body and header sizes against remaining capacity and the
16-bit payload length before encoding the protected chain. A failed
proposal never falls through to the absent-policy branch.

For a local bypass or discard policy (Decision 7), the Linux `7.3.0-ze`
network-namespace kernel spike recorded in `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`
(`## Facts`, 2026-12-14) settled the backend choice:

1. **Chained nftables set lookups + `XFRMA_MARK` rejected:** Failed exact
   equivalence on three independent Linux `7.3.0-ze` kernel behaviors:
   (a) on IPv6 local OUT under `unmatched discard` (prio `0xffffffff`) or an
   overlapping unmarked OUT `BLOCK` (prio `500`), Linux's initial route+XFRM
   lookup hits `BLOCK` (`-EPERM`, `XfrmOutPolBlock+1`) before
   `NF_INET_LOCAL_OUT` (`type route hook output priority -150`) ever runs
   (`nft_mark_pkts=0`), so a higher-priority marked `BYPASS` (prio `100`)
   never runs; (b) on IPv4 local OUT under `unmatched allow`, a marked
   `DISCARD` (prio `100`) failed to drop the packet even though `output`
   marked it (`nft_mark_pkts=1`, `writeErr=nil`, `received=true`); and
   (c) on inbound (IN) and forwarded transit (FWD/OUT), `policyroute`'s
   `inet ze_pr` executes full-32-bit `meta mark set 0x50001` (`Mask 0xFFFFFFFF`),
   clobbering the XFRM mark and causing catch-all `BLOCK` drops in both
   directions (`XfrmInPolBlock+1` IN, `+2` FWD).
2. **Flat XFRM pair projection adopted:** Passed every equivalence check
   (IPv4 and IPv6 local OUT+IN under `unmatched discard`, bidirectional
   forwarded transit, local OUT priority interleaving prio 100 bypass over
   prio 500 discard, ICMP type/code masks `type=8/0xffff code=0/0xffff`, and
   partial-install rollback of 50/72 pairs in 2.34 ms with 0 errors) at measured
   kernel speeds of 3.82 ms install / 0.44 ms list / 3.66 ms remove for 8 × 9
   (72 pairs, 288 policies), 13.94 ms install / 6.23 ms list / 15.51 ms remove
   for 16 × 16 `invert yes` (256 pairs, 1,024 policies), and 60.27 ms install /
   8.74 ms list / 113.41 ms remove for 32 × 32 (1,024 pairs, 4,096 policies).

This spec therefore adopts **flat XFRM pair projection** with a proposed
explicit per-entry ceiling of **256 pairs** (1,024 kernel policies across
OUT/IN/FWD/gate; 13.94 ms install; covers 8 × 9 and realistic 16 × 16
`invert yes` expansions while bounding multiplicative complement blowup and
staying independent of the 64-pair negotiated peer `answerPairsMax` cap),
surfaced in Choice C-1 for Thomas to confirm 256 or pick another ceiling when
approving. Enforce the per-entry pair ceiling at verify/validation before
materializing the cross product (division before multiplication across
families, matching the peer budget check), naming the SPD entry, contributing
groups, the approved pair capacity and a concrete edit.

Keep one entry in the name map.
The original `SPDPolicy.validate` applies to each concrete pair after
checking required sides and shared settings on the written entry.
`spdEntryPolicies` projects each pair through the existing direction,
ICMP code-mask and transit logic with the same pinned forwarding answer.
Deduplicate equal physical policies by full selector and disposition,
never by prefix alone. Check conflicts across projections, other entries
and peer policies with the existing ownership and order checks. Apply
the same expansion to ICMP overlap, forwarding bypass and order checks.
Use all projected entries for change detection, install, replacement,
undo, doctor and shutdown. A change to nobody withdraws all old
projections. Keep startup install failure separate from invalid config.
On a backend failure at start, undo the written parts of the affected
named entry and report its installation failure under the existing doctor
code. At commit undo the transaction and retain divergence reporting for
a failed undo. Existing dataplane views show the actual policies.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine ↔ forked plugins | the `policy` section over `ConfigReads` | foundation |
| Ze ↔ IKE peer | TSi/TSr payloads carrying several selectors | RFC 7296 Section 3.13; existing two-subnet scenario |

### Changed-Wire Census

**Search evidence:** 2026-12-12. Search roots `internal`, `test`, `docs`,
`etc`. Terms `allowlist`, `parsePolicy`, `sourceEntry`,
`parseReservationPolicyPrefix`, `certificate-url-allow`, `parseSPDPolicy`,
`TrafficSelectors`, `ParseIPsecConfig`, `policyPairs`, `PayloadTS`,
`spdEntryPolicies` and `ConfigReads`. Positive controls include the full-tree
doctor calls, `ts_narrow.go` and the strongSwan configuration below.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Candidate sections | writer | `plugin/server/startup.go` `joinConfigReads`, `config/plugin_verify.go` `BuildPluginConfigSections`, `buildPluginConfigSectionsTransition` | Complete roots, including nested roots and deletions | Preserve JSON and deliver policy beside the owned root, including on a policy-only diff |
| Candidate sections | reader | Anomaly and DDoS `register.go` parse callbacks, `geodns/config_tx.go` `parseGeoDNSSections`, `rsvpte/register.go` `parseConfig`, IKE `config.go` `parseVPNSections` and `parseIPsecSections` | Each currently parses its owned section alone | Collect all sections before resolution |
| Full tree | writer | `internal/component/config/loader.go` `ParseTreeWithYANG` and the operator configuration | `checkIPsecInterface` takes the parsed tree from the doctor context | Preserve the complete tree including policy definitions |
| Full tree | reader | IKE `doctor.go`, `doctor_certurl.go`, `doctor_cookie.go`, `doctor_eap_tls_identity.go`, `doctor_implicit_discard.go`, `doctor_pmtu_disc.go` calls of `ParseIPsecConfig` | Doctor receives the config tree | Same group lookup over that tree |
| TSi and TSr | writer | `engine/ts_narrow.go` `policyPairs`, `pairsToWire`, `selectorsToWire`, `engine/rekey.go` fallback payloads, `engine/auth.go` `buildEncryptedMessageEx`, `wire/payload_ts.go` `PayloadTS.WriteTo`, `wire/message.go` `Message.WriteTo` and `CheckedWriteTo` | Single-byte count and independent selector lists | Keep existing encoding. Bound the lists on every send path, including creation and rekey |
| TSi and TSr | reader | `PayloadTS.ReadFrom`, `ts_narrow.go` `answerPairs`, `closedSubset`, `engine/inner_selectors.go`, strongSwan `narrow_and_check_ts` | RFC 7296 Sections 2.9 and 3.13 and the Facts row above | Keep narrowing, pair orientation, transport and rekey checks |
| Interop configuration | reader | Ze and strongSwan scenario processes, `internal/le/interoplab/ipsec/checkers.go` `checkerAdapters` | AC-9 | Check both subnets after negotiation |
| Interop configuration | writer | `test/interop-ipsec/scenarios/responder-two-subnets/ze.conf`, `swanctl.conf` | One side has two disjoint local prefixes | Preserve literal control and register two group scenarios |
| Kernel SPD | writer | `engine/spd_policy.go` `spdEntryPolicies`, `reconcileSPDPolicies`, `installSPDPoliciesAtStart`, `undoSPDInstall`, `removeReplacedSPDPolicies` | Name plus projected selectors | Apply the complete projection at every stage |
| Kernel SPD | reader | `engine/spd_order.go` `spdOrderRefusals`, `icmp_overlap.go` `refuseICMPErrorBypass`, `spd_forward_bypass.go` `spdForwardBypassRefusals`, kernel XFRM and `ike/cmd/show_dataplane.go` | Config checks and actual kernel policy reads | Expand before validation and use the existing dataplane output unchanged |
| Traffic and DNS | writer | External traffic sources, DNS clients and RSVP peers, and the AC-1 and AC-3 test traffic generators | Traffic and query inputs to the existing matchers | Keep packet and event formats unchanged |
| Traffic and DNS | reader | `shape/match.go` `allowlisted`, `detect/policy.go` `evaluate`, `geodns/source.go` `buildMatcher`, `rsvpte/policy.go` `allows` | Decisions on parsed prefixes | Event shape, DNS format and RSVP messages stay unchanged |

### Integration Points
- `registry.Registration.ConfigReads` - `policy` on five registrations
- `ipsec.SPDPolicy` - carries its member pairs; the engine retains policy names and compares complete projections by selector

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers | Yes | Groups arrive as config |
| No unintended coupling | Yes | Consumers import the core leaf only |
| No duplicated functionality | Yes | Expansion follows the prefix-list rule; one resolution |
| Zero-copy preserved where applicable | Yes | Resolution per commit; DDoS and GeoDNS lookups unchanged in shape |
| Registration over hardcoding, outbound | Yes | No list of consumer leaves |
| Registration over hardcoding, inbound | Yes | Searched the parsers above; none learns a group name list |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The lab peer supports distinct subnets on one side | strongSwan 6.1.0, `narrow_and_check_ts` and `select_`, cited Facts row | Recheck the pinned peer version | Source read at the lab tag. The two live scenarios remain implementation evidence | confirmed |
| A-2 | The existing combination check ignores cross-family combinations | `missingCombination` walks `crossPairs`, which tests family and protocol | A valid dual-stack peer would fail | Read both functions and retain `TestCrossFamilyCombinationNotMissing` | confirmed |
| A-3 | The SPD reconcile starts from the policy name and handles multiple projections | `reconcileSPDPolicies` reads `previous[name]` then `spdEntryPolicies` | An old pair might remain | Read reconcile and startup installation | confirmed |
| A-4 | Some tests depend on masking host bits | `internal/plugins/rsvpte/policy_test.go` `TestReservationPolicyMatchBoundaries` uses 192.0.2.129/25 | A changed parser could remove boundary coverage | Keep the boundary checks with a canonical prefix, add explicit host-bit refusal and obtain independent test judgment on the changed unit | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A negotiated selector set exceeds peer capacity or wraps its count | Pair 65 or selector 256 | Refuse at configuration and guard encoding. Test both limits independently |
| R-2 | An SPD pair set partly installed | a reconcile error | The set is installed and rolled back together, as one policy is today |
| R-3 | DDoS rules from two groups collide | refusal at commit | The refusal names both entries and the prefix |
| R-4 | GeoDNS answers change for a client inside two groups | wrong host-set | Longest prefix decides as today; equal prefixes with different host-sets are refused |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | An IPsec tunnel failing to negotiate; a detection allowlist narrower than meant; a DNS answer from the wrong host-set |
| How is it reverted? | One commit per consumer phase |
| Who else touches this path? | IPsec specs under `plan/post-release/features/spec-ipsec-*` that change selectors (`spec-ipsec-opaque-selector-port-mask.md`) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `anomaly shape allowlist @protected` | → | `ParseConfig` | `test/plugin/anomaly-allowlist-address-group.ci` |
| `ddos detect policy rule @partners { action allow }` | → | `parsePolicy`, `evaluate` | `test/plugin/ddos-policy-address-group.ci` |
| `service geodns source @eu { host-set eu }` | → | `parseConfig` sources | `test/plugin/geodns-source-address-group.ci` |
| `rsvp-te reservation-policy rule 10 sender-prefix @pe` | → | `parseReservationPolicyRule` | `test/plugin/rsvpte-reservation-policy-address-group.ci` |
| `certificate-url-allow [ @cert-hosts ]` | → | `parseCertificatePolicy` | `test/parse/ipsec-certificate-url-allow-group.ci` |
| `vpn ipsec policy bypass-mgmt local prefix @mgmt` | → | `parseSPDPolicy`, the SPD reconcile | `test/ipsec/spd-address-group.ci` (needs-linux) |
| `traffic-selector 1 remote prefix @branches` | → | `parseTrafficSelector`, `policyPairs` | interop `responder-address-group-subnets` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `allowlist [ @protected ]`, `protected` = 198.51.100.0/24, 2001:db8:5::/48; an anomalous source 198.51.100.9 | The responder logs the source as allowlisted and installs no shaping for it | Sources outside the group are armed against as today |
| AC-2 | `allowlist not-a-prefix` (literal) | Refused at commit naming the leaf and the value | Today it is dropped and the allowlist silently narrows |
| AC-3 | `rule @partners { action allow }` (mitigation scope), `partners` = 203.0.113.0/24; an attack toward 203.0.113.5 and one toward 198.51.100.5 | The incident toward 203.0.113.5 is recorded with its mitigation suppressed, and responders install mitigation for 198.51.100.5 only | Victims outside the group get full handling |
| AC-4 | `rule @a { action allow }` and `rule @b { action deny }` both reaching 203.0.113.0/24 | Refused naming both entries and the prefix, fix: remove it from one group | Identical settings collapse to one rule |
| AC-5 | `source @eu { host-set eu }`, `eu` = 192.0.2.0/24, 2001:db8:e::/48; a query from 192.0.2.9 and from 2001:db8:e::1 | Both answered from host-set `eu` | Other clients answered by their longest prefix |
| AC-6 | Reservation rule 10 denies `sender-prefix @pe` with 10.0.0.0/30 and 2001:db8::/64. The next rule permits | Deny 10.0.0.2 and permit 10.0.0.9. Refuse IPv6 only (including `cidr [ ::/0 ]; invert yes;`, checked via `Contribution.HasIPv4` before `EmptyComplements`) or a sole empty reference. For `cidr [ none ]`, literal `none`, or IPv4 empty complement (`cidr [ 0.0.0.0/0 ]; invert yes;`) permit both through the next rule. With the leaf omitted deny both. Repeat with `endpoint-prefix` and with both fields | Only IPv4 sessions exist here |
| AC-7 | A peer with hash-and-url enabled and a valid certificate URL. `certificate-url-allow [ @cert-hosts ]` names 10.9.0.0/24 | The fetcher permits 10.9.0.4 and refuses 10.8.0.4. Doctor uses the same exceptions. `none` permits neither private destination | Public destination checks are unchanged |
| AC-8 | Operator policy `bypass-mgmt { action bypass; direction both; local { prefix @mgmt; } remote { prefix @noc; } }`, with 192.0.2.0/28 and 2001:db8:a::/64 in mgmt, 198.51.100.0/24 in noc | OUT covers 192.0.2.0/28 to 198.51.100.0/24, IN the reverse. Verify the corresponding transit projection on Linux and no IPv6 pair. Add a second IPv4 remote member and check both pairs. A missing remote prefix, an empty noc or no common family fails and preserves both pairs. Explicit nobody on either side withdraws all projections, including on discard. Refilling reinstates them. Deletion removes them | Other named entries and the catch-all keep their previous behavior |
| AC-9 | Peer `traffic-selector 1 { local prefix @sites; remote prefix @branches }`, `sites` = 10.2.0.0/24, `branches` = 10.1.0.0/24, 10.3.0.0/24 | Ze, responder to strongSwan proposing local_ts 10.1.0.0/24,10.3.0.0/24 and remote_ts 10.2.0.0/24, establishes the Child SA carrying both pairs; traffic between 10.3.0.5 and 10.2.0.5 crosses the tunnel | Literal selector lists as today |
| AC-10 | The same as initiator | Ze proposes TSi 10.2.0.0/24 and TSr with both branch prefixes; strongSwan accepts; the Child SA carries both pairs | Literal selectors |
| AC-11 | A peer with one selector and `remote prefix @empty`, then a literal `none` or `@quarantine` holding `none` | The sole empty reference fails at the shared walk. Explicit nobody fails if it would leave the written list with no pair. The fix identifies the entry and how to set a concrete remote prefix. Beside a second usable entry the nobody entry contributes no pair | An absent selector list retains its existing meaning |
| AC-12 | Transport peer with a local host and a remote group containing two hosts | Refuse with the peer and group. One remote host succeeds. A subnet wider than a host still fails | A peer with no written list keeps its existing negotiation |
| AC-13 | Host bits on each changed key and leaf, including `sender-prefix 192.0.2.129/25`, `source 192.0.2.9/24`, `certificate-url-allow 10.9.0.4/24`, SPD and selector sides | Every refusal names the path, reason and network correction. Bare hosts become /32 or /128 as applicable | Existing valid canonical configurations |
| AC-14 | Empty `standby` beside a real prefix in M8, M9, M10 and M19. Add a member by editing only the group, then empty it again | Only the added member changes the match. Preserve the original entry, including DDoS settings and GeoDNS host-set. Reject unknown names in either state, all-empty references, mixed literal `none` and bare `none` keys. Accept groups holding `none` as keys. Conflicting GeoDNS mappings to the same prefix fail with both keys | A longer contained prefix retains precedence |
| AC-15 | For each of five blocks, a missing name, an invalid member of a referenced group and a consumer-specific failure where applicable | At start exclude only that service and report the real cause and fix through log and doctor (verifying scoped tree validators defer shared member/reference errors to `referenceFailures` so `ExcludedBlock.LeftOut` cause propagation works). Commit, validate and reload refuse the same input. Prove daemon forked-mode `.ci` delivery for `geodns`, `rsvpte` and `ike`; because `anomaly-shape` and `ddos-detect` cannot run forked in the daemon until the event-bus process-boundary spec lands, prove their serialized JSON `[]sdk.ConfigSection` delivery (both section orders, missing policy, root removal and group-only rollback after later apply failure) via unit tests | An unrelated service stays up. A policy-only file starts no consumer |
| AC-16 | Configured peers with 8 × 8, 5 × 13 and 9 × 8 pairs, two entries totaling 65 distinct pairs, 64 plus a duplicate, two families totaling 64, a literal-only excess, and an oversized product | Accept exactly the closed sets at or below 64, preserve first choice, reject past 64 before materializing the product. Reject an incomplete same-family cross product even below capacity. Disjoint families do not create holes | The responder still narrows a received proposal within its existing limit |
| AC-17 | Direct TSi and TSr writer tests at counts 0, 1, 255, 256 and a protected message too large for the remaining buffer | Decode both valid counts unchanged. Invalid inputs return a failure without writing or sending a partial message. No wrap or panic | Unrelated payload formats |
| AC-18 | Flat XFRM pair projection for local SPD policies (Decision 7 outcome): 8 × 9 (72 pairs), 16 × 16 `invert yes` (256 pairs, proposed C-1 ceiling), 257 pairs (above ceiling), overlap, ICMP masks and injected partial-install failure | Accept 72 and 256 pairs (1,024 kernel policies across OUT/IN/FWD/gate) independently of the 64-pair peer `answerPairsMax` cap; refuse 257 pairs before materializing the cross product naming the SPD entry, contributing groups, capacity and a concrete edit. Enforce conflict and ICMP checks before mutation, clean partial-install rollback, and divergence reporting on failed undo. | Preserve unrelated policies. |
| AC-19 | `address-group empty-v4 { cidr [ 0.0.0.0/0 ]; invert yes; }` and `address-group empty-v6 { cidr [ ::/0 ]; invert yes; }` in DDoS and GeoDNS keys, RSVP-TE conditions, and IPsec SPD / traffic selectors | Produce no key matches in DDoS and GeoDNS. In IPv4-only RSVP-TE, `@empty-v4` (`HasIPv4 == true`) falls through while `@empty-v6` (`HasIPv4 == false`) is refused per Decision 3. In IPsec SPD and traffic selectors, check family compatibility (`HasIPv4`/`HasIPv6`) before empty-complement inertness: pairing `@empty-v6` with an IPv4-only peer prefix is refused as family mismatch, whereas a family-compatible `@empty-v4` SPD entry withdraws its projections and a compatible peer selector contributes zero pairs (refusing a written peer list with zero total pairs). | Unrelated entries remain active. |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Encrypts traffic to every branch named in a group | config → selector pairs → TSi/TSr → strongSwan | interop `responder-address-group-subnets`, `initiator-address-group-subnets` |
| 2 | Exempts partner prefixes from DDoS mitigation by group | config → DDoS policy | `test/plugin/ddos-policy-address-group.ci` |
| 3 | Steers a region's clients by group | config → GeoDNS | `test/plugin/geodns-source-address-group.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestAllowlistGroup`, `TestAllowlistRefusesNonPrefix` (`anomaly/shape`) | AC-1, AC-2 | |
| `TestPolicyRuleGroupExpands`, `TestPolicyRuleCollisionRefused` (`ddos/detect`) | AC-3, AC-4 | |
| `TestSourceGroupExpands`, `TestSourceCollisionRefused` (`geodns`) | AC-5 | |
| `TestReservationPolicyGroup`, `TestReservationPolicyGroupNoIPv4` (`rsvpte`) | AC-6 | |
| `TestCertificateURLAllowGroup` (`ike/ipsec`) | AC-7 | |
| `TestSPDPolicyGroupPairs`, `TestSPDReconcilePairSet` (`ike/ipsec`, `ike/engine`) | AC-8 | |
| `TestTrafficSelectorGroupPairs`, `TestCrossFamilyCombinationNotMissing`, `TestTrafficSelectorEmptyGroupRefused`, `TestTransportModeGroupRefused` | AC-9 to AC-12 | |
| `TestHostBitsRefusedInServiceLeaves` | AC-13 | |

| `TestStandbyGroupBesideMember`, `TestGroupOnlyEditAndRollback`, `TestAnomalyAndDDoSJSONSectionDelivery` | AC-14 and AC-15 across the five owners (including JSON `[]sdk.ConfigSection` delivery, reversed order, missing policy, root removal and rollback for `anomaly-shape` and `ddos-detect`) | |
| `TestScopedStartGroupFailure`, `TestGroupSectionsBothOrders`, `TestScopedValidatorDefersReferenceErrors` | AC-15 including activation after exclusion and `excludeInvalidServiceBlocks` pass ordering | |
| `TestPeerPairBudget`, `TestConfiguredSelectorClosure` | AC-16 including large inputs and duplicates across entries | |
| `TestPayloadTSCount`, `TestCheckedTSMessage`, `TestProtectedTSCapacity` | AC-17, including sentinels around the output buffer | |
| `TestEmptyComplementConsumers`, `TestIPv6EmptyComplementFamilyRefusal` | AC-19 including reload from nonempty values, RSVP-TE `HasIPv4` check, and IPsec SPD/selector family-before-inertness check | |
| `TestSPDPairCeilingAndInvertExpansion`, `TestSPDGroupPartialInstall`, `TestSPDGroupUndo` | AC-18 including 8 × 9 (72 pairs), 16 × 16 `invert yes` (256 pairs), 257-pair refusal before materializing, and the backend fault fixture | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Configured transport pairs | 1 | 1 | 0 | 2 |
| Configured tunnel pairs per peer | 1-64 | 1 and 64 | 0 | 65 |
| Local SPD pairs per entry (proposed C-1) | 1-256 (independent of 64-pair peer cap) | 1, 72 (8 × 9) and 256 (16 × 16 `invert yes`) | 0 (no compatible pair when nonempty) | 257 (refused before materializing) |
| TSi and TSr count separately | 1-255 | 1 and 255 | 0 | 256 |
| Remaining buffer for a valid protected payload requiring N bytes | N or more | N and N+1 | N-1 | no upper threshold |

Check absence separately from zero. Omitted peer lists preserve negotiation
defaults and explicit nobody in SPD produces an inert entry. Test both
cases against refusal of a written but unusable peer list.

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `anomaly-allowlist-address-group`, `ddos-policy-address-group`, `geodns-source-address-group`, `rsvpte-reservation-policy-address-group` | `test/plugin/` | AC-1, AC-3, AC-5, AC-6 | |
| `ipsec-certificate-url-allow-group`, `ipsec-selector-empty-group`, `service-host-bits-refused`, `selector-group-limits` | `test/parse/` | Configuration checks in AC-7, AC-11 to AC-13, AC-16 and AC-18 | |
| `certificate-url-group-fetch` | `test/ipsec/` | AC-7 with two controlled private HTTP endpoints. Verify requests received, denied endpoint untouched and doctor output before and after the group edit | |
| `spd-address-group` | `test/ipsec/` (needs-linux) | AC-8 and AC-18, inspect kernel selectors and directions, including deletion | |
| `address-group-consumer-start`, `address-group-consumer-reload` | `test/plugin/` | AC-14 and AC-15 (daemon forked-mode `.ci` proof for `geodns`, `rsvpte` and `ike`; in-process `.ci` plus JSON section-delivery unit tests for `anomaly-shape` and `ddos-detect`). Check live decisions after fill, removal and rollback, unrelated service and doctor at scoped start, and strict failure on validate, commit and reload | |

Exercise each runtime case through the real consumer. Observe shaper
actions, detector incidents and suppression, DNS answers and reservation
decisions on both sides of each boundary. Include both equal and conflicting
overlaps, empty standby, explicit nobody and a literal-only control.
For AC-3 add a source-only rule and compare an empty source set, two
sources inside one member and two sources split between members.

### Revert-red walk

After a green run, retain the test and the grammar. For each consumer in
turn, edit its expansion to omit the added group member, rebuild the tested
binary and any forked copy, rerun the corresponding functional case and
record the missing decision, fetch or kernel selector. For validation-only
tests bypass the specific refusal and require failure at the missing
diagnostic. For start and reload disable the block registration or skip
the policy-only update and observe the wrong service status or stale
decision. Restore by editing, rebuild and rerun each case green. A build
failure or parser refusal cannot prove a runtime check.

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `responder-address-group-subnets` | `test/interop-ipsec/scenarios/` | strongSwan | AC-9: Ze as responder narrows to a selector set expanded from a group | |
| `initiator-address-group-subnets` | `test/interop-ipsec/scenarios/` | strongSwan | AC-10: Ze proposes a TSr of several selectors from a group and the Child SA carries them | |

Use the pinned strongSwan 6.1.0 peer from the cited Facts row. Inspect
the negotiated selectors on both peers. Exercise both branches in both
directions and require directional SA counters to advance for each probe.
An off-policy probe must leave those counters unchanged. Keep the literal
two-subnet scenario green. For the responder case omit the second branch
from the local response by edit. For the initiator case omit it from the
proposal. Rebuild the affected lab image and run the respective scenario
each time. Record failure at the missing negotiated subnet, restore the
edited path, rebuild and require both cases green. A handshake alone
cannot prove either case. Record discrimination evidence for RFC-tagged
tests through `./le rfc record`. RSVP-TE changes local admission only.
Its existing ResvErr encoding stays in place.

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 7296 Section 3.13 | A peer proposes every permitted same-family combination within the negotiated peer budget. Each payload encodes 1 to 255 selectors | Literal selector lists, wire OPAQUE and refusal of configured `opaque` ports, transport mode's one pair | `TestTrafficSelectorGroupPairs`, `TestPayloadTSCount`, `TestCheckedTSMessage`, `TestProtectedTSCapacity`, the two scenarios | `TestTransportModeGroupRefused`, the existing selector tests |
| RFC 7296 Section 2.9 | Narrowing of a group selector set by the responder | The existing narrowing | `responder-address-group-subnets` | the existing narrowing scenarios |

## Subsystems changed
- `internal/plugins/anomaly/shape` - `allowlist` resolves `@group`
- `internal/plugins/ddos/detect` - a policy rule keyed by a group expands per member
- `internal/plugins/geodns` - a source entry keyed by a group expands per member
- `internal/plugins/rsvpte` - a reservation-policy rule's sender and endpoint take a group
- `internal/component/ike/ipsec` - certificate-url-allow, SPD entries and traffic selectors take groups
- `internal/component/ike/engine` - reconcile all kernel projections of each pair and bound proposal size
- `internal/component/ike/wire` - refuse invalid counts before writing
- `internal/le/interoplab/ipsec` - register and check both scenarios
- `test/interop-ipsec/scenarios` - group proposals in both roles
- `test/plugin` - configured service decisions, scoped startup and reload
- `test/parse` - literal, name and expansion refusals
- `test/ipsec` - installed policies and certificate exceptions

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | the leaves and keys take the shared type |
| YANG validation constraints | Yes | the shared type |
| YANG custom validators | Yes | Scoped consumer checks after shared reference validation |
| CLI commands/flags | No | none |
| CLI grammar (keyword before value) | N-A | no command |
| Editor autocomplete | Yes | `@` offers groups |
| Functional test for new RPC/API | N-A | no RPC |
| Pipe completeness | N-A | no command |
| Env var registration | No | config only |
| Doctor check for runtime dependencies | N-A | none |
| Doctor code per problem class | Yes | Reuse `codeDoctorServiceNotStarted` in `cmd/ze/hub/service_not_started.go` for exclusion and `ipsec-spd-install` for backend installation failures |
| Prometheus counters/metrics | No | none |
| BGP family surface | N-A | none |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature? | Yes | the address-group `features/` entry |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md` |
| 3 | CLI command added/changed? | No | - |
| 4 | API/RPC added/changed? | No | - |
| 5 | Plugin added/changed? | Yes | Update the five registrations' configuration help and corresponding pages in rows 6 and 12 |
| 6 | Has a user guide page? | Yes | `docs/guide/ipsec.md`, `docs/guide/rsvp-te.md`, `docs/guide/ddos-mitigation.md`, `docs/guide/anomaly.md`. Include GeoDNS in the configuration guide |
| 7 | Wire format changed? | No | - |
| 8 | Plugin SDK/protocol changed? | No | - |
| 9 | RFC behavior changed? | No | `standards/rfc/short/rfc7296.md` records the existing Section 3.13 constraints |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/interop.md` for the two scenario checks |
| 11 | Affects daemon comparison? | No | - |
| 12 | Internal architecture changed? | Yes | `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` (pair sets), `docs/architecture/dns/geodns.md` (host bits refused and correct Config model to describe the existing host-set leafref), `docs/architecture/config/yang-config-design.md` (consumer examples) |
| 13 | Route metadata keys? | No | - |
| 14 | Prometheus counters? | No | - |
| 15 | Registered inventory changed? | No | - |
| 16 | Changed source referenced by doc anchors? | Yes | `./le spec citation anchors spec plan/post-release/features/spec-address-group-consumers-3-services-protocols.md` per phase |
| 17 | Existing docs show examples for this area? | Yes | the IPsec two-subnet example gains a group form |

## Design presentation

### What changes

A named address group can protect a new branch in the shaper, exempt it
from mitigation and include it in a tunnel through one policy edit.
A DDoS rule keeps its settings and a GeoDNS source keeps its host-set.
A reservation rule still tests IPv4. IPsec combines only prefixes of
the same family. A configured peer must have at least one usable pair.

### Before and after

1. Replace one selector per branch with
   `traffic-selector 1 { local { prefix @sites; } remote { prefix @branches; } }`.
   Two sites and three branches of one family give six pairs in one Child SA.
2. Replace one DDoS rule per partner with `rule @partners { action allow; }`.
   Keep `rule @standby { action deny; }` beside it while standby is empty.
   Edit only `policy address-group standby` when a prefix needs mitigation.
3. A typo in `allowlist [ 198.51.100.0/24 typo ]` used to disappear.
   It now fails validation. Use `allowlist [ 198.51.100.0/24 @standby ]`
   to reserve an empty group without changing the protected sources.
4. Replace `service geodns source 10.0.0.1/8`, formerly masked silently,
   with `source @office { host-set office; }` where office has
   `cidr [ 10.0.0.0/8 ]`. The old spelling now reports the corrected network.
5. On a reservation deny rule, `sender-prefix none` denies nobody.
   Omitting the leaf matches every sender. On a discard policy,
   `remote { prefix @paused; }` with `paused` holding `cidr [ none ]`
   removes the policy's kernel entries. A sole empty group fails validation.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| One selector entry per member, numbered by Ze | Stored entries the operator never wrote; the pair set lives inside the written entry |
| One Child SA per member pair | Changes the one-Child-SA-per-peer model and its narrowing; RFC 7296 3.13 lets one SA carry the set |
| Dropping traffic selectors from the work | The owner includes protocol matches. The two peer scenarios verify the selector set |
| Moving M23 here | Its reader is in a package the BGP-policy spec already changes |

### Documents departed from

`docs/guide/ipsec.md`, Security Policy Database entries, says "An entry
installs one selector" and rules out splitting it. The owner requires
groups on both sides. Previously one literal local and remote prefix
identified one pair. With `local { prefix @sites; } remote { prefix @branches; }`
one named policy may identify many same-family pairs. Each kernel selector
still carries one family and the same port constraints. Port ranges remain
refused. Amend that paragraph with the implementation.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Local IPsec SPD per-entry pair ceiling (Decision 7) | The Linux `7.3.0-ze` netns spike proved chained nftables set lookups + `XFRMA_MARK` fails exact equivalence on three independent kernel behaviors (IPv6 local OUT hits `BLOCK` before `NF_INET_LOCAL_OUT`, IPv4 local OUT marked `DISCARD` fails to drop under `unmatched allow`, and `policyroute` full-32-bit `meta mark set` clobbers the mark on IN and FWD/OUT), while flat XFRM pair projection passed every check (8 × 9 in 3.82 ms; 16 × 16 `invert yes` = 256 pairs / 1,024 policies in 13.94 ms; 32 × 32 = 1,024 pairs / 4,096 policies in 60.27 ms; rollback in 2.34 ms). Confirm **256 pairs per SPD entry** (covers 8 × 9 and realistic 16 × 16 `invert yes` expansions while staying independent of the 64-pair negotiated peer `answerPairsMax` cap) or pick another explicit ceiling. | Pending Thomas's confirmation on the proposed 256-pair ceiling when approving this spec (Decision 7 spike completed 2026-12-14). |

## Implementation Steps

1. **Phase: Wiring** (AC-14, AC-15). Start with failing service and delivery
   tests, declare `policy` reads, scoped blocks and scoped tree validators
   (deferring shared member/reference errors to `referenceFailures`), and cover
   daemon forked mode for `geodns`/`rsvpte`/`ike` plus JSON section-delivery
   unit tests for `anomaly-shape`/`ddos-detect`, strict refusals and
   transaction rollback.
2. **Phase: Detection and DNS** (AC-1 to AC-5, AC-13 to AC-15, AC-19).
   Resolve complete lists, handle `EmptyComplements`, and preserve the settings
   associated with each key.
3. **Phase: RSVP-TE** (AC-6, AC-13 to AC-15, AC-19). Update the type, remove
   the literal-only constraints (keeping `rsvp-te` in `validatedSections` and
   updating its comment), check `Contribution.HasIPv4` ahead of
   `EmptyComplements`, and preserve the boundary tests in A-4.
4. **Phase: IPsec config** (AC-7, AC-8, AC-11 to AC-16, AC-18, AC-19).
   Share the lookup with doctor. Enforce family compatibility (`HasIPv4`/`HasIPv6`)
   ahead of `EmptyComplements` inertness, enforce both the 64-pair peer cap and
   the approved per-entry local SPD pair ceiling (proposed 256, Choice C-1)
   before materializing cross products, exercise exception fetches, required
   sides and validation before any kernel or network activity.
5. **Phase: IKE engine and interop** (AC-8 to AC-10 and AC-15 to AC-19).
   Implement flat XFRM pair projection for local SPD entries, check projections
   and undo, count and size guards, empty complements, then the negotiated
   sets against the pinned lab peer in both roles.

Each phase edits the pages its change makes wrong before the next starts.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| No widening | No empty group widens a selector, an allowlist or a policy |
| RFC 7296 | Every proposal is the full same-family cross product |
| Collisions | DDoS and GeoDNS refuse conflicting settings |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Selector groups | the two interop scenarios |
| SPD groups | `test/ipsec/spd-address-group.ci` |
| Detection groups | `test/plugin/ddos-policy-address-group.ci` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Fail-open | Empty selector group refused; allowlists and policies never widen |
| Input validation | Host bits, unknown groups, family mismatch |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| A-1 broken | Back to DESIGN with the judge |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- One IKEv2 Child SA already carries a selector set; a group maps onto it with no new negotiation.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Same-family cross product | per-member SAs | RFC 7296 3.13; one SA per peer |
| Empty selector group refused | resolve to nothing | An absent peer list means any selector. A written list must produce a pair |
| RSVP-TE takes IPv4 members | refuse mixed groups | Exact: no IPv6 session exists here |
| Collisions refused | tie rules | Two settings for one prefix is ambiguous |

## Known Limitations
- These consumers read committed prefixes. They decline groups with `dns` or `url` sources because they have no live membership reader.
- A previously unbounded literal peer configuration above 64 distinct pairs now fails explicitly at validation. Local SPD entries use flat XFRM pair projection with a proposed 256-pair per-entry ceiling (1,024 kernel policies; Choice C-1), independent of the 64-pair negotiated peer cap, because chained nftables set lookups + `XFRMA_MARK` failed exact equivalence on Linux `7.3.0-ze`.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [x] Metadata table present
- [x] No code snippets
- [x] Subsystems changed names directories, not files
- [x] AC-N rows carry testable assertions

### Goal Gates (MUST pass)
- [x] AC-1..AC-19 all demonstrated, including both revert-red walks
- [x] `./le test functional plugin`, `./le test functional parse`, `./le test functional ipsec`, `./le test integration interop-ipsec` and the scoped package tests run by the main thread
- [x] Every A-N confirmed or broken

### TDD
- [x] Tests written
- [x] Tests FAIL (paste output)
- [x] Tests PASS (paste output)
- [x] Boundary tests for all numeric inputs
- [x] Functional `.ci` tests for end-to-end behavior
- [x] Interop tests for protocol features

### Closure
- [x] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [x] `/ze-review` gate clean
- [ ] **Commit A:** code + tests + docs + edited spec
- [ ] **Commit B:** `remove plan/post-release/features/spec-address-group-consumers-3-services-protocols.md` only

---

## Implementation Summary

### What Was Implemented
- **Choice C-1 recorded (approved by Thomas 2026-12-14):** Local IPsec SPD entries use flat XFRM pair projection with an explicit ceiling of **256 pairs per entry** (`ipsec.MaxSPDPolicyPairs = 256`, independent of the 64-pair negotiated peer `ipsec.MaxPeerTrafficSelectorPairs = 64` cap), verified by the Linux `7.3.0-ze` netns spike recorded in `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`.
- **Shared wiring, `ConfigReads`, and scoped startup isolation (AC-14, AC-15):**
  - Added `policy` to `ConfigReads` on `anomaly-shape`, `ddos-detect`, `geodns`, `rsvp-te`, and `ike`.
  - Registered scoped service blocks `anomaly/shape` (`internal/plugins/anomaly/shape/register.go`), `ddos/detect` (`internal/plugins/ddos/detect/register.go`), and `rsvp-te` (`internal/plugins/rsvpte/register.go`), reusing existing `service/geodns` and `vpn/ipsec`.
  - Registered scoped original-tree validators (`validateShapeTree`, `validateDetectTree`, `validateGeoDNSSources`, `validateRSVPTEReservationPolicy`, `validateIPsecConfigTree`) that defer shared `policygroup.ResolveStatic` member and reference errors to `referenceFailures` (`policy.DeferAddressValidationToReferenceWalk` / `ipsec.ErrPolicyGroupResolve`) so `excludeInvalidServiceBlocks` isolates invalid `policy/address-group[*]` definition blocks first and preserves `ExcludedBlock.LeftOut` cause propagation.
  - Wired rollback restoration on `anomaly-shape`, `ddos-detect`, `geodns`, `rsvp-te`, and `ike` transactions, plus policy-only reload recomputation and deletion cleanup.
- **Detection and DNS consumers (M8, M9, M10; AC-1 to AC-5, AC-13 to AC-15, AC-19):**
  - `anomaly shape allowlist` (`ze-anomaly-shape-conf.yang`, `internal/plugins/anomaly/shape/config.go`): uses `policy:address-member`, expands `@group` across IPv4 and IPv6 via `ParseConfigWithGroups` and `resolveAllowlist`, refuses malformed non-prefix tokens and host bits instead of silently dropping, accepts `@standby` beside populated members and lone `none`, and collapses duplicates.
  - `ddos detect policy rule <prefix>` (`ze-ddos-detect-conf.yang`, `internal/plugins/ddos/detect/config.go`, `policy.go`): uses `policy:address-member`, expands `@group` keys into per-member `PolicyRule` entries carrying `action`, `match`, and `scope` (keeping single-member semantics on `match source` and longest-prefix matching with deny winning ties), merges identical settings (`mergeExpandedRule`), refuses conflicting prefixes naming both keys (`ruleCollisionError`), accepts `@standby` beside real keys and `@group` holding `none` or empty complements, and refuses bare `none` keys.
  - `service geodns source <prefix>` (`ze-geodns-conf.yang`, `internal/plugins/geodns/source.go`, `config.go`): uses `policy:address-member`, expands `@group` keys into per-member `sourceEntry` items via `parseGeoDNSSources` and `expandGeoDNSSources`, merges identical `(prefix, host-set)` pairs, refuses conflicting host-sets naming both keys (`sourceCollisionError`), enforces non-empty `host-set` even on dormant entries, and publishes the expanded matcher atomically.
- **RSVP-TE admission policy (M17, M18; AC-6, AC-13 to AC-15, AC-19):**
  - `rsvp-te reservation-policy rule * sender-prefix` and `endpoint-prefix` (`ze-rsvp-te-conf.yang`, `internal/plugins/rsvpte/policy.go`): moved from `ze:validate "ipv4-prefix"` to `policy:address-member` while retaining `rsvp-te` in `validatedSections` (`internal/component/config/validate_sections.go`). `parseReservationPolicySide` matches any IPv4 member of `@group`, checks `Contribution.HasIPv4` before treating `Resolution.EmptyComplements` as nobody (refusing IPv6-only `cidr [ ::/0 ]; invert yes;`), keeps omitted leaves matching any address, and makes `none`, `@nobody`, or IPv4 empty complements match nobody even on `deny`.
- **IPsec consumers, wire bounds, and strongSwan interop (M19, M21, M22; AC-7 to AC-13, AC-16 to AC-19):**
  - Shared `policy_group.go` in `internal/component/ike/ipsec/` defines `MaxPeerTrafficSelectorPairs = 64`, `MaxSPDPolicyPairs = 256`, `ErrPolicyGroupResolve`, and group lookup helpers shared across `ParseIPsecConfig`, engine staging, and all six `ze doctor` callers.
  - `certificate-url-allow` (`config_auth_policy.go`, `engine/certurl.go`): expands `@group` for both live Hash-and-URL fetches and `ze doctor`, preserves `hash-and-url true` coupling, and treats `none` as zero private exceptions.
  - `vpn ipsec policy` (`spd_policy.go`, `engine/spd_policy.go`, `engine/spd_order.go`, `engine/icmp_overlap.go`, `engine/spd_forward_bypass.go`): projects distinct same-family `(local, remote)` pairs into flat kernel XFRM entries up to 256 pairs per entry (checked by division before multiplication), checks family compatibility (`HasIPv4`/`HasIPv6`) ahead of `EmptyComplements` inertness, deduplicates projected physical policies, enforces order/ICMP/forwarding checks across all projections, and rolls back partial installs cleanly.
  - `vpn ipsec site-to-site peer * traffic-selector` (`traffic_selector.go`, `engine/config.go`, `engine/ts_narrow.go`, `engine/rekey.go`, `engine/create_child.go`, `engine/initiator.go`, `engine/cp.go`, `engine/unmatched.go`): expands distinct same-family pairs up to 64 pairs per peer across all entries, preserves RFC 7296 Section 3.13 combination closure and transport-mode 1-entry/1-host-pair limits, checks family compatibility ahead of empty complements, and refuses written lists yielding zero total pairs so peers never fall back to unrestricted negotiation.
  - Wire bounds (`wire/payload_ts.go`, `wire/payload.go`, `wire/message.go`, `engine/auth.go`): `PayloadTS.Validate` and `CheckedWriteTo` guard the RFC 7296 Section 3.13 1..255 selector count per payload, `PayloadTS.WriteTo` returns 0 without mutation on invalid counts, `Message.WriteTo` and `CheckedWriteTo` preflight counts and capacity, and `writeProtectedInnerPayloads` / `buildEncryptedMessageEx` preflight header, body, and 16-bit payload lengths before writing bytes.
  - Interop (`internal/le/interoplab/ipsec/address_group_subnets.go`, `checkers.go`, `test/interop-ipsec/scenarios/responder-address-group-subnets/`, `initiator-address-group-subnets/`): added responder and initiator strongSwan 6.1.0 scenarios verifying both branch subnets in both directions plus off-policy blocking.

### Bugs Found/Fixed
- **`geodns` CLI runner stub:** `internal/plugins/geodns/register.go` had a stubbed `CLIHandler` returning `1`, preventing forked `ze plugin geodns` startup. Fixed to delegate to `cli.RunPlugin(cfg, args)`. Covered by `test/plugin/geodns-source-address-group.ci` and `test/plugin/address-group-consumer-reload.ci`.
- **`rsvp-te` reservation-policy `@rule` order key refusal:** `internal/plugins/rsvpte/policy.go` refused the config tree's `configorder.OrderKey` (`@rule`) metadata entry inside multi-rule plugin maps. Fixed to skip `configorder.OrderKey` when iterating rules. Covered by `TestReservationPolicyMultiRulePluginMapOrderKey` (`internal/plugins/rsvpte/policy_group_test.go`).
- **`ike/engine` protected payload `Critical` bit propagation:** After initially refactoring the protected payload loop in `internal/component/ike/engine/auth.go` (`writeProtectedInnerPayloads`) onto `wire.CheckedWritePayloadChain`, `TestEngineSourceNeverSetsTheCriticalField` (which requires `propagations > 0` in the engine serializer) failed. Kept and restored `gh.Critical = innerPayloads[i].Critical` inside `writeProtectedInnerPayloads` so both `TestEngineSourceNeverSetsTheCriticalField` and `TestResponsePayloadsAreNeverCritical` pass alongside `TestProtectedTSCapacity`.
- **Retired `control-plane-protection` entry in `knownUnwalkedValidatorSections`:** `internal/component/config/validate_sections.go` still listed `control-plane-protection` after `source-prefix` moved to `policy:address-member`, failing `TestEveryValidatorSectionIsWalkedOrExcused`. Removed the retired map entry and updated the `rsvp-te` comment. Covered by `internal/component/config/infra` `TestEveryValidatorSectionIsWalkedOrExcused`.
- **Pre-existing `ze-doctor-cmd.yang` `subsystem` modifier defect:** Fixed separately in commit `9d3693719e` (`doctor: declare repeatable subsystem modifier in ze-doctor-cmd.yang`) to unblock `interop-ipsec`.

### Documentation Updates
- `features/policy-address-group.md`: updated consumer coverage, capabilities, and source anchors for all 7 service/protocol paths (`internal/plugins/anomaly/shape/config.go`, `internal/plugins/ddos/detect/config.go`, `internal/plugins/geodns/source.go`, `internal/plugins/rsvpte/policy.go`, `internal/component/ike/ipsec/policy_group.go`, `spd_policy.go`, `traffic_selector.go`, `config_auth_policy.go`, `internal/component/ike/wire/payload_ts.go`, `internal/le/interoplab/ipsec/address_group_subnets.go`).
- `docs/guide/configuration.md` (isolated Spec 5 hunk): added "Service and protocol consumers" table, GeoDNS `@group` example, and source anchors.
- `docs/guide/anomaly.md`: documented `allowlist` `@group`, host-bits and malformed-entry refusal, `@standby`, and `none` with source anchors.
- `docs/guide/ddos-mitigation.md`: documented `ddos detect policy rule @group`, collision refusal, single-member `match source` semantics, `@standby`, and `none` with source anchors.
- `docs/guide/rsvp-te.md`: documented `reservation-policy` `@group`, IPv4-only checks ahead of empty complements, `none` vs omitted leaf semantics, and source anchors.
- `docs/guide/ipsec.md`: updated Hash-and-URL exceptions, departed from single-selector SPD text to document flat XFRM pair projection up to 256 pairs (`MaxSPDPolicyPairs`), updated traffic-selector group expansion and 64-pair peer ceiling (`MaxPeerTrafficSelectorPairs`), added two-subnet group example, and anchored every claim.
- `docs/architecture/dns/geodns.md`: documented `policy:address-member` source keys, host-bits refusal, collision refusal, `host-set` leafref, and scoped validator deferral with source anchors.
- `docs/architecture/ike/ipsec-7-ikev2-engine.md`: updated plugin registration documentation so `ConfigReads` lists both `pki` and `policy` (`ConfigReads: ["pki", policy.RootName]`) and notes that a config with `pki` or `policy` and no `vpn` does not start the engine.
- `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`: documented flat XFRM pair projection (256 pairs/entry, Choice C-1), 64-pair peer selector budget, and wire TS count/buffer guards (correcting `checkedWritePayloadChain` casing) with source anchors.
- `docs/architecture/config/yang-config-design.md`: documented the 7 service/protocol consumers, 5 scoped service blocks, and scoped validator error deferral with source anchors.
- `docs/architecture/testing/interop.md` (isolated Spec 5 hunk): documented `responder-address-group-subnets` and `initiator-address-group-subnets` scenarios and assertions with source anchors.
- `website/changes/fragments/address-group-consumers-3-services-protocols.md`: added operator-facing changelog fragment.
- `./le doc check all`: owed command for main thread before Commit A (alongside `./le doc check links` on the changed pages and fragment).

### Deviations from Plan
- Choice C-1 (local IPsec SPD per-entry ceiling) was confirmed by Thomas at **256 pairs per entry** (`MaxSPDPolicyPairs = 256`) on 2026-12-14; the `## Choices for Thomas` table above is left unaltered to preserve the `Design-approved` digest `665885c6a32b`.
- `internal/component/config/validate_sections.go` sits outside `## Subsystems changed` (`internal/component/config` was not listed as a separate directory), but was required by Implementation Step 3 to update the stale `rsvp-te` `validatedSections` comment and to remove retired `control-plane-protection` from `knownUnwalkedValidatorSections` after Spec 4 moved its only `ze:validate` to `policy:address-member`, keeping `TestEveryValidatorSectionIsWalkedOrExcused` green.
- `test/plugin/anomaly-allowlist-address-group.ci`, `test/plugin/ddos-policy-address-group.ci`, and `test/plugin/rsvpte-reservation-policy-address-group.ci` prove live daemon startup, config delivery, `show` inspection, and reload wiring, while their packet/incident admission decisions (allowlist suppression, victim suppression plus source-only rules with empty, same-member, and split-member sources, and RSVP-TE sender/endpoint deny/permit boundaries) are proven in Go unit tests (`TestAllowlistGroup`, `TestPolicyRuleGroupExpands`, `TestReservationPolicyGroup`). This matches existing harness boundaries documented in `test/plugin/anomaly-shape-shadow.ci` (no `.ci` `anomalyevent` injector), `test/rsvpte/rsvpte-lsp-setup.ci` (no live peer LSR in `.ci`), and `test/plugin/ddos-detect-mitigate.ci` (requires privileged eBPF `caps=net-admin,bpf` loopback flood). GeoDNS, IPsec certificate-URL fetch, IPsec SPD, and both strongSwan interop scenarios prove live runtime decisions end to end.
- Five pre-existing unit tests whose old assertions relied on silent host-bit masking, silent allowlist drop, bare-host rejection, or single-pair SPD struct reflection were updated with independent `ze-test-judge` (`36be80d0`) approval (`tmp/commit-weakening-approved-2ef88d05.md` and `tmp/commit-rfc-approved-2ef88d05.md`), and both RFC 4301 discrimination records (`RFC4301-4.4.1.2-1`, `RFC4301-4.5.3-1`) were freshly re-recorded via `./le rfc record`.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | `internal/plugins/geodns/register.go` had a stubbed `CLIHandler` returning 1, breaking forked `geodns` startup in `.ci` tests | Forked plugins must dispatch through `cli.RunPlugin(cfg, args)` | `test/plugin/geodns-source-address-group.ci` failure on first run | Wired `CLIHandler` to `cli.RunPlugin(cfg, args)` and verified both `geodns-source-address-group.ci` and `address-group-consumer-reload.ci` green |
| approach | `internal/plugins/rsvpte/policy.go` treated `configorder.OrderKey` (`@rule`) as a rule key and refused multi-rule plugin maps | Multi-rule plugin JSON maps carry `@rule` ordering metadata that must be skipped | `test/plugin/rsvpte-reservation-policy-address-group.ci` | Skipped `configorder.OrderKey` in `parseReservationPolicy` and added `TestReservationPolicyMultiRulePluginMapOrderKey` |
| approach | Initial refactor of `writeProtectedInnerPayloads` (`internal/component/ike/engine/auth.go`) delegated to `wire.CheckedWritePayloadChain`, dropping the engine's `gh.Critical = innerPayloads[i].Critical` propagation | `TestEngineSourceNeverSetsTheCriticalField` requires `propagations > 0` in the engine serializer alongside `TestResponsePayloadsAreNeverCritical` | `TestEngineSourceNeverSetsTheCriticalField` | Kept/restored `gh.Critical = innerPayloads[i].Critical` inside `writeProtectedInnerPayloads` and re-verified `internal/component/ike/engine` green |
| approach | `internal/component/config/validate_sections.go` kept retired `control-plane-protection` in `knownUnwalkedValidatorSections` | `control-plane-protection` dropped its `ze:validate` when moving to `policy:address-member` | `internal/component/config/infra` `TestEveryValidatorSectionIsWalkedOrExcused` | Removed retired map entry and verified `TestEveryValidatorSectionIsWalkedOrExcused` green |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| M8: `anomaly shape allowlist` `@group`, refuse non-prefix and host bits | Done | `internal/plugins/anomaly/shape/config.go` (`ParseConfigWithGroups`, `resolveAllowlist`, `validateShapeTree`), `yang/ze-anomaly-shape-conf.yang` | Shared `policy:address-member` resolution, refuses malformed tokens and host bits |
| M9: `ddos detect policy rule <prefix>` `@group` key expansion, collision refusal, `match source` single-member semantics | Done | `internal/plugins/ddos/detect/config.go` (`ParseConfigWithGroups`, `parsePolicyWithGroups`, `mergeExpandedRule`, `ruleCollisionError`, `validateDetectTree`), `policy.go`, `yang/ze-ddos-detect-conf.yang` | Longest-prefix matching and deny-wins ties preserved |
| M10: `service geodns source <prefix>` `@group` key expansion, collision refusal, atomic snapshot | Done | `internal/plugins/geodns/source.go` (`parseGeoDNSSources`, `expandGeoDNSSources`, `sourceCollisionError`, `validateGeoDNSSources`), `config.go`, `yang/ze-geodns-conf.yang` | Atomic snapshot and `host-set` leafref preserved |
| M17, M18: `rsvp-te reservation-policy rule * sender-prefix` / `endpoint-prefix` `@group`, IPv4-only ahead of `EmptyComplements` | Done | `internal/plugins/rsvpte/policy.go` (`parseReservationPolicy`, `parseReservationPolicyRule`, `parseReservationPolicySide`, `validateRSVPTEReservationPolicy`), `yang/ze-rsvp-te-conf.yang` | `rsvp-te` retained in `validatedSections` (`internal/component/config/validate_sections.go`) |
| M19: `vpn ipsec site-to-site peer * authentication certificate-url-allow` `@group` in fetcher and doctor | Done | `internal/component/ike/ipsec/config_auth_policy.go` (`parseCertificatePolicy`), `internal/component/ike/engine/certurl.go`, `yang/ze-ipsec-conf.yang` | Shared lookup across `ParseIPsecConfig` and all 6 doctor callers |
| M21: `vpn ipsec policy * local prefix` / `remote prefix` flat XFRM pair projection up to 256 pairs (Choice C-1) | Done | `internal/component/ike/ipsec/policy_group.go`, `spd_policy.go` (`SPDPolicy.EffectivePairs`, `parseSPDPolicy`), `internal/component/ike/engine/spd_policy.go` (`spdEntryPolicies`, `reconcileSPDPolicies`, `installSPDPoliciesAtStart`), `spd_order.go`, `icmp_overlap.go`, `spd_forward_bypass.go` | `MaxSPDPolicyPairs = 256` approved by Thomas 2026-12-14 |
| M22: `vpn ipsec site-to-site peer * traffic-selector * local prefix` / `remote prefix` up to 64 pairs, wire bounds, strongSwan interop | Done | `internal/component/ike/ipsec/traffic_selector.go` (`parseTrafficSelectors`), `internal/component/ike/engine/config.go` (`validateIPsecConfigTree`), `ts_narrow.go` (`policyPairs`, `selectorsToWire`), `auth.go` (`writeProtectedInnerPayloads`, `buildEncryptedMessageEx`), `wire/payload_ts.go` (`PayloadTS.Validate`, `CheckedWriteTo`, `WriteTo`), `wire/message.go` (`Message.WriteTo`, `CheckedWriteTo`) | `MaxPeerTrafficSelectorPairs = 64`, 1..255 wire guard, strongSwan responder & initiator scenarios |
| Scoped startup isolation & `ConfigReads: policy` on all 5 plugins | Done | `internal/plugins/anomaly/shape/register.go`, `ddos/detect/register.go`, `geodns/register.go`, `rsvpte/register.go`, `internal/component/ike/engine/register.go` | 5 `ConfigReads`, 5 scoped blocks, 5 scoped original-tree validators deferring shared errors |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestAllowlistGroup` (`internal/plugins/anomaly/shape/address_group_test.go`), `test/plugin/anomaly-allowlist-address-group.ci` | Protects `198.51.100.9` in `@protected`; outside sources armed |
| AC-2 | Done | `TestAllowlistRefusesNonPrefix` (`internal/plugins/anomaly/shape/address_group_test.go`), `TestParseConfigAllowlistSingleEntry`, `test/plugin/anomaly-allowlist-address-group.ci` | Refuses `not-a-prefix` naming `anomaly shape allowlist` and token |
| AC-3 | Done | `TestPolicyRuleGroupExpands` (`internal/plugins/ddos/detect/address_group_test.go`), `test/plugin/ddos-policy-address-group.ci` | Mitigation suppressed for `203.0.113.5`, armed for `198.51.100.5`; `match source` single-member semantics tested |
| AC-4 | Done | `TestPolicyRuleCollisionRefused` (`internal/plugins/ddos/detect/address_group_test.go`), `test/plugin/ddos-policy-address-group.ci`, `test/parse/service-host-bits-refused.ci` | Colliding `@a`/`@b` refused naming both entries and `203.0.113.0/24`; identical settings merge |
| AC-5 | Done | `TestSourceGroupExpands` and `TestSourceCollisionRefused` (`internal/plugins/geodns/source_group_test.go`), `test/plugin/geodns-source-address-group.ci` | Live UDP DNS + ECS queries for `192.0.2.9` and `2001:db8:e::1` return `eu`; outside clients return `global` |
| AC-6 | Done | `TestReservationPolicyGroup` and `TestReservationPolicyGroupNoIPv4` (`internal/plugins/rsvpte/policy_group_test.go`), `test/plugin/rsvpte-reservation-policy-address-group.ci` | IPv4 members match; IPv6-only and IPv6 empty complement refused; `none`/`@nobody`/IPv4 empty complement fall through; omitted leaf matches all |
| AC-7 | Done | `TestCertificateURLAllowGroup` (`internal/component/ike/ipsec/address_group_test.go`), `TestCertURLAllowGroupDoctorAndFetcher` (`internal/component/ike/engine/address_group_config_test.go`), `test/parse/ipsec-certificate-url-allow-group.ci`, `test/ipsec/certificate-url-group-fetch.ci` | Permits `10.9.0.4`, refuses `10.8.0.4`, doctor uses same exceptions, `none` permits neither |
| AC-8 | Done | `TestSPDPolicyGroupPairs` (`internal/component/ike/ipsec/address_group_test.go`), `TestSPDReconcilePairSet` (`internal/component/ike/engine/address_group_spd_test.go`), `test/ipsec/spd-address-group.ci` (QEMU Linux `7.3.0-ze`) | OUT/IN/transit XFRM selectors verified on live Linux kernel, plus live group add, `none` withdrawal, refill, and delete |
| AC-9 | Done | `TestTrafficSelectorGroupPairs`, `internal/le/interoplab/ipsec/address_group_subnets_test.go`, live strongSwan `responder-address-group-subnets` (recording `responder-address-group-subnets-6GMDWEAB3RH6UKJAYINR6MPQZO.jsonl`) | Ze responder establishes Child SA with both branch pairs and passes bidirectional ICMP + blocks off-policy |
| AC-10 | Done | `TestTrafficSelectorGroupPairs`, `internal/le/interoplab/ipsec/address_group_subnets_test.go`, live strongSwan `initiator-address-group-subnets` (recording `initiator-address-group-subnets-VAHC35MOMRZKBYUKMMTRTN52PR.jsonl`) | Ze initiator proposes TSi/TSr with both branch pairs; strongSwan accepts; bidirectional traffic + off-policy block verified |
| AC-11 | Done | `TestTrafficSelectorEmptyGroupRefused` (`internal/component/ike/ipsec/address_group_test.go`), `test/parse/ipsec-selector-empty-group.ci` | Sole empty group refused at walk; written list resolving to zero pairs refused; nobody entry beside usable entry contributes 0 pairs |
| AC-12 | Done | `TestTransportModeGroupRefused` (`internal/component/ike/engine/address_group_ts_test.go`), `test/parse/ipsec-selector-empty-group.ci` | Transport mode refuses 2-host group and wider subnet; accepts 1-host group |
| AC-13 | Done | `TestHostBitsRefusedInServiceLeaves` (`shape`, `detect`), `TestHostBitsRefusedInGeoDNSSource`, `TestReservationPolicyRefusesHostBits`, `TestHostBitsRefusedInIPsecLeaves`, `test/parse/service-host-bits-refused.ci` | Host bits refused with exact canonical fix across all 7 paths; bare hosts normalized to `/32` or `/128` |
| AC-14 | Done | `TestStandbyGroupBesideMember`, `TestStandbyAndEmptyComplementGeoDNSSource`, `TestGroupOnlyEditAndRollback`, `TestGeoDNSGroupOnlyEditAndRollback`, `test/plugin/address-group-consumer-reload.ci` | Standby placeholders, policy-only edits, rollback, bare `none` key refusal, GeoDNS collision refusal verified |
| AC-15 | Done | `TestScopedStartGroupFailure`, `TestScopedValidatorDefersReferenceErrors`, `TestAnomalyAndDDoSJSONSectionDelivery`, `TestGeoDNSSectionOrderAndMissingPolicy`, `TestRSVPTESectionOrderAndRollback`, `TestIKEGroupSectionsBothOrdersAndScopedStart`, `test/plugin/address-group-consumer-start.ci`, `test/plugin/address-group-consumer-reload.ci` | All 5 blocks isolate at start under `doctor-service-not-started`; forked daemon `.ci` for `geodns`/`rsvpte`/`ike` and JSON section-delivery tests for `anomaly-shape`/`ddos-detect` |
| AC-16 | Done | `TestPeerPairBudget` (`internal/component/ike/ipsec/address_group_test.go`), `TestConfiguredSelectorClosure` and `TestCrossFamilyCombinationNotMissing` (`internal/component/ike/engine/address_group_ts_test.go`), `test/parse/selector-group-limits.ci` | 8x8, dual-family 64, 64+dup accepted; 65 pairs (group and literal) and incomplete same-family closure refused before materializing |
| AC-17 | Done | `TestPayloadTSCount` and `TestCheckedTSMessage` (`internal/component/ike/wire/payload_ts_test.go`), `TestProtectedTSCapacity` (`internal/component/ike/engine/address_group_ts_test.go`) | Counts 0, 1, 255, 256 and short-buffer sentinels guarded without partial write, wrap, or panic |
| AC-18 | Done | `TestSPDPairCeilingAndInvertExpansion` (`internal/component/ike/ipsec/address_group_test.go`), `TestSPDGroupPartialInstall` and `TestSPDGroupUndo` (`internal/component/ike/engine/address_group_spd_test.go`), `test/parse/selector-group-limits.ci`, `test/ipsec/spd-address-group.ci` | 72 (8x9) and 256 (16x16 `invert yes`) pairs accepted independently of 64-pair peer cap; 257 refused before materializing; partial-install rollback and undo divergence verified |
| AC-19 | Done | `TestEmptyComplementConsumers` (`shape`, `detect`), `TestStandbyAndEmptyComplementGeoDNSSource`, `TestReservationPolicyGroupNoIPv4`, `TestIPv6EmptyComplementFamilyRefusal` (`internal/component/ike/ipsec/address_group_test.go`), `test/parse/ipsec-selector-empty-group.ci` | Empty complements produce no DDoS/GeoDNS keys; RSVP-TE checks `HasIPv4` before `EmptyComplements`; IPsec SPD/selector checks family compatibility ahead of empty-complement inertness |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestAllowlistGroup`, `TestAllowlistRefusesNonPrefix` | Done | `internal/plugins/anomaly/shape/address_group_test.go` | PASS |
| `TestPolicyRuleGroupExpands`, `TestPolicyRuleCollisionRefused` | Done | `internal/plugins/ddos/detect/address_group_test.go` | PASS |
| `TestSourceGroupExpands`, `TestSourceCollisionRefused` | Done | `internal/plugins/geodns/source_group_test.go` | PASS |
| `TestReservationPolicyGroup`, `TestReservationPolicyGroupNoIPv4`, `TestReservationPolicyMultiRulePluginMapOrderKey` | Done | `internal/plugins/rsvpte/policy_group_test.go` | PASS |
| `TestCertificateURLAllowGroup`, `TestCertURLAllowGroupDoctorAndFetcher` | Done | `internal/component/ike/ipsec/address_group_test.go`, `internal/component/ike/engine/address_group_config_test.go` | PASS |
| `TestSPDPolicyGroupPairs`, `TestSPDReconcilePairSet` | Done | `internal/component/ike/ipsec/address_group_test.go`, `internal/component/ike/engine/address_group_spd_test.go` | PASS |
| `TestTrafficSelectorGroupPairs`, `TestCrossFamilyCombinationNotMissing`, `TestTrafficSelectorEmptyGroupRefused`, `TestTransportModeGroupRefused` | Done | `internal/component/ike/ipsec/address_group_test.go`, `internal/component/ike/engine/address_group_ts_test.go` | PASS |
| `TestHostBitsRefusedInServiceLeaves`, `TestHostBitsRefusedInGeoDNSSource`, `TestReservationPolicyRefusesHostBits`, `TestHostBitsRefusedInIPsecLeaves` | Done | `anomaly/shape`, `ddos/detect`, `geodns`, `rsvpte`, `ike/ipsec` | PASS |
| `TestStandbyGroupBesideMember`, `TestGroupOnlyEditAndRollback`, `TestAnomalyAndDDoSJSONSectionDelivery` | Done | `anomaly/shape`, `ddos/detect`, `geodns`, `rsvpte`, `ike/engine` | PASS |
| `TestScopedStartGroupFailure`, `TestScopedValidatorDefersReferenceErrors`, `TestIKEGroupSectionsBothOrdersAndScopedStart`, `TestGeoDNSSectionOrderAndMissingPolicy`, `TestRSVPTESectionOrderAndRollback`, `TestAnomalyAndDDoSJSONSectionDelivery` | Done | `anomaly/shape`, `ddos/detect`, `geodns`, `rsvpte`, `ike/engine` | PASS |
| `TestPeerPairBudget`, `TestConfiguredSelectorClosure` | Done | `internal/component/ike/ipsec/address_group_test.go`, `internal/component/ike/engine/address_group_ts_test.go` | PASS |
| `TestPayloadTSCount`, `TestCheckedTSMessage`, `TestProtectedTSCapacity` | Done | `internal/component/ike/wire/payload_ts_test.go`, `internal/component/ike/engine/address_group_ts_test.go` | PASS |
| `TestEmptyComplementConsumers`, `TestIPv6EmptyComplementFamilyRefusal` | Done | `anomaly/shape`, `ddos/detect`, `geodns`, `rsvpte`, `ike/ipsec` | PASS |
| `TestSPDPairCeilingAndInvertExpansion`, `TestSPDGroupPartialInstall`, `TestSPDGroupUndo` | Done | `internal/component/ike/ipsec/address_group_test.go`, `internal/component/ike/engine/address_group_spd_test.go` | PASS |
| 4 `test/parse/*.ci` | Done | `test/parse/ipsec-certificate-url-allow-group.ci`, `ipsec-selector-empty-group.ci`, `selector-group-limits.ci`, `service-host-bits-refused.ci` | PASS (2.0s) |
| 6 `test/plugin/*.ci` | Done | `test/plugin/address-group-consumer-reload.ci`, `address-group-consumer-start.ci`, `anomaly-allowlist-address-group.ci`, `ddos-policy-address-group.ci`, `geodns-source-address-group.ci`, `rsvpte-reservation-policy-address-group.ci` | PASS (2.0s) |
| 2 `test/ipsec/*.ci` | Done | `test/ipsec/certificate-url-group-fetch.ci`, `test/ipsec/spd-address-group.ci` | PASS (3.2s; 6.9s on QEMU Linux `7.3.0-ze`) |
| 2 strongSwan 6.1.0 interop scenarios + literal control | Done | `test/interop-ipsec/scenarios/responder-address-group-subnets/`, `initiator-address-group-subnets/`, `responder-two-subnets/` | PASS on `7.3.0-ze` via `./le test integration interop-ipsec` |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/plugins/anomaly/shape/` (`config.go`, `register.go`, `yang/ze-anomaly-shape-conf.yang`, `config_allowlist_test.go`, `address_group_test.go`) | Done | M8 consumer + scoped block + tests |
| `internal/plugins/ddos/detect/` (`config.go`, `policy.go`, `register.go`, `yang/ze-ddos-detect-conf.yang`, `address_group_test.go`) | Done | M9 consumer + scoped block + tests |
| `internal/plugins/geodns/` (`config.go`, `register.go`, `source.go`, `yang/ze-geodns-conf.yang`, `source_group_test.go`) | Done | M10 consumer + `CLIHandler` fix + tests |
| `internal/plugins/rsvpte/` (`policy.go`, `register.go`, `yang/ze-rsvp-te-conf.yang`, `policy_test.go`, `policy_group_test.go`) | Done | M17/M18 consumer + scoped block + `@rule` fix + tests |
| `internal/component/config/validate_sections.go` | Done | `rsvp-te` comment update + retired `control-plane-protection` removal |
| `internal/component/ike/ipsec/` (`policy_group.go`, `config.go`, `config_auth_policy.go`, `spd_policy.go`, `traffic_selector.go`, `yang/ze-ipsec-conf.yang`, `rfc4301_*_test.go`, `yang_vocabulary_test.go`, `address_group_test.go`) | Done | M19/M21/M22 parsing, bounds, and RFC 4301 test updates |
| `internal/component/ike/engine/` (`auth.go`, `certurl.go`, `config.go`, `cp.go`, `create_child.go`, `icmp_overlap.go`, `initiator.go`, `register.go`, `rekey.go`, `spd_forward_bypass.go`, `spd_order.go`, `spd_policy.go`, `ts_narrow.go`, `unmatched.go`, `address_group_*_test.go`) | Done | Flat XFRM SPD projection, 64-pair peer selector budget, buffer/count guards, doctor + fetcher sharing |
| `internal/component/ike/wire/` (`message.go`, `payload.go`, `payload_ts.go`, `payload_ts_test.go`) | Done | RFC 7296 1..255 TS count & capacity guards |
| `internal/le/interoplab/ipsec/` (`checkers.go`, `address_group_subnets.go`, `address_group_subnets_test.go`) | Done | Interop checkers + discrimination unit tests |
| `standards/rfc/discrimination/rfc4301/` (`RFC4301-4.4.1.2-1.json`, `RFC4301-4.5.3-1.json`) | Done | Freshly re-recorded via `./le rfc record` |
| `test/interop-ipsec/scenarios/` (`responder-address-group-subnets/`, `initiator-address-group-subnets/`) | Done | strongSwan 6.1.0 scenario configs |
| `test/parse/`, `test/plugin/`, `test/ipsec/` (12 `.ci` files) | Done | All 12 promoted and passing |
| Docs & changelog (`features/policy-address-group.md`, `docs/guide/{anomaly,ddos-mitigation,ipsec,rsvp-te,configuration}.md`, `docs/architecture/{dns/geodns,ike/ipsec-7-ikev2-engine,ike/ipsec-8-ikev2-child-xfrm,config/yang-config-design,testing/interop}.md`, `website/changes/fragments/address-group-consumers-3-services-protocols.md`) | Done | Two shared docs isolated as hunk patches in `tmp/session/2026-12-14-054545/scratch/spec5-hunks/` |

### Audit Summary
- **Total items:** 27 (8 Task requirements + 19 Acceptance Criteria)
- **Done:** 27
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 0 (Choice C-1 = 256 pairs/entry confirmed by Thomas 2026-12-14; 5 legacy unit test updates approved by independent `ze-test-judge` `36be80d0`)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Shared `policy address-group` in `anomaly shape allowlist` with malformed-member refusal (M8) | Functional `.ci` + unit tests | `test/plugin/anomaly-allowlist-address-group.ci` PASS (2.0s batch); `internal/plugins/anomaly/shape` (`TestAllowlistGroup`, `TestAllowlistRefusesNonPrefix`, `TestAnomalyAndDDoSJSONSectionDelivery`, incl. `userns`) PASS |
| Shared `policy address-group` in `ddos detect policy rule <prefix>` with collision refusal and single-member `match source` semantics (M9) | Functional `.ci` + unit tests | `test/plugin/ddos-policy-address-group.ci` PASS (2.0s batch); `internal/plugins/ddos/detect` (`TestPolicyRuleGroupExpands`, `TestPolicyRuleCollisionRefused`, `TestAnomalyAndDDoSJSONSectionDelivery`) PASS |
| Shared `policy address-group` in `service geodns source <prefix>` answering live IPv4/IPv6 ECS queries from the mapped `host-set` (M10) | Functional `.ci` + revert-red walk + unit tests | `test/plugin/geodns-source-address-group.ci` PASS (655ms); revert-red (`internal/plugins/geodns/source.go` omitting IPv6 members from `@group`): RED `FAIL: cmd seq=5 (python3 probe-ecs.py $PORT): expected exit code 0, got 1; ECS 2001:db8:e::1: got A=['10.20.0.1'], want [10.10.0.1]`, restored GREEN `PASS (655ms)`; `internal/plugins/geodns` (`TestSourceGroupExpands`, `TestSourceCollisionRefused`) PASS |
| Shared `policy address-group` in `rsvp-te reservation-policy` IPv4 admission rules with IPv6-only refusal ahead of empty complements (M17, M18) | Functional `.ci` + unit tests | `test/plugin/rsvpte-reservation-policy-address-group.ci` PASS (2.0s batch); `internal/plugins/rsvpte` (`TestReservationPolicyGroup`, `TestReservationPolicyGroupNoIPv4`, `TestReservationPolicyMultiRulePluginMapOrderKey`, incl. `userns`) PASS |
| Shared `policy address-group` in IPsec `certificate-url-allow` enforced by live fetcher and `ze doctor` (M19) | Functional `.ci` + revert-red walk + unit tests | `test/ipsec/certificate-url-group-fetch.ci` (`option=needs-linux`) PASS (3.2s) and `test/parse/ipsec-certificate-url-allow-group.ci` PASS; revert-red (`internal/component/ike/ipsec/config_auth_policy.go` omitting `@group` members): RED `FAIL: LIVE-STAGES line 2 "has show vpn ipsec => \"state\":\"established\"": the answer never contained "state":"established"` (`peer-allowed` stuck in `auth-sent`), restored GREEN `PASS (3.2s)`; `TestCertificateURLAllowGroup` and `TestCertURLAllowGroupDoctorAndFetcher` PASS |
| Flat XFRM pair projection for `vpn ipsec policy` up to 256 pairs/entry with live kernel install, reload, `none` withdrawal, and rollback (M21) | QEMU Linux `.ci` + revert-red walk + unit tests | `test/ipsec/spd-address-group.ci` PASS on QEMU Linux `7.3.0-ze` (6.9s); revert-red (`internal/component/ike/ipsec/spd_policy.go` truncating `remoteV4` to `[:1]`): RED `FAIL (24.3s): LIVE-STAGES line 19 "has show vpn ipsec dataplane policy => ...\"dst\":\"203.0.113.0/24\"...": the answer never contained ...`, restored GREEN PASS (4.6s) in QEMU on Linux 7.3.0-ze; `TestSPDPolicyGroupPairs`, `TestSPDPairCeilingAndInvertExpansion`, `TestSPDReconcilePairSet`, `TestSPDGroupPartialInstall`, `TestSPDGroupUndo` PASS |
| Peer `traffic-selector` `@group` expansion in one Child SA (64-pair peer cap, 1..255 wire guard) interoperating with strongSwan 6.1.0 in both roles (M22) | Live strongSwan 6.1.0 interop + revert-red walks + unit tests | `./le test integration interop-ipsec` on Linux `7.3.0-ze`: (1) `responder-address-group-subnets`: revert-red (`internal/component/ike/ipsec/traffic_selector.go` omitting 2nd branch `10.3.0.0/24`) RED `FAIL (1m41s) in checker: scenario responder-address-group-subnets assertion 2: wait for strongswan ESP policies for both address-group selector pairs timed out before the peer became ready; last output: map[10.1.0.0/24\|10.2.0.0/24:{}]` (`CHILD_SA ze-child{1} established with ... TS 10.1.0.0/24 === 10.2.0.0/24`), restored GREEN `PASS (1m16s)` (`responder-address-group-subnets-MN6AHMVGWY2WWTLYZ7BRSGHWMZ.jsonl`); (2) `initiator-address-group-subnets`: revert-red (same break omitting `10.3.0.0/24` from Ze proposal) RED `FAIL (1m43s) in checker: scenario initiator-address-group-subnets assertion 2: wait for strongswan ESP policies for both address-group selector pairs timed out before the peer became ready; last output: map[10.1.0.0/24\|10.2.0.0/24:{}]`, restored GREEN `PASS (33s)` (`initiator-address-group-subnets-U5UJ454WUCBDKZYB4AUWZEIPS6.jsonl`); (3) control `responder-two-subnets` PASS (`responder-two-subnets-73DYXS2CF3MG6RQERAIM553FLW.jsonl`); `internal/component/ike/{wire,ipsec,engine}` (incl. 4 Linux `userns` tests) PASS |
| Scoped startup isolation, policy-only reload, rollback, ceiling guards, and host-bits refusal across all 5 service blocks | Functional `.ci` + revert-red walk + unit tests | `test/plugin/address-group-consumer-start.ci`, `test/plugin/address-group-consumer-reload.ci`, `test/parse/service-host-bits-refused.ci`, `test/parse/ipsec-selector-empty-group.ci`, `test/parse/selector-group-limits.ci` PASS; revert-red on `test/parse/selector-group-limits.ci` (`internal/component/ike/ipsec/policy_group.go` raising caps to 1024): RED `FAIL: seq 2: expected exit code 1, got 0 (configuration valid: .../stdin-peer_5x13.conf)`, restored GREEN `PASS (989ms)` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none | All in-scope M8, M9, M10, M17, M18, M19, M21, M22, scoped startup, wire-bound, and strongSwan interop items are implemented | — |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/address-group-consumers-3-services-protocols-07c24f72-a2e3-454a-bd90-05a536518ff9.md` |
| `./le spec review check` | clean |
| Rounds | 2 (Round 1 `bba62000` NEEDS-FIX -> Round 2 `a576dd9d` CLEAN) |
| Reviewer lenses used | independent `ze-read` (`/ze-review` + `/ze-review-spec`: logic, wiring, security, fail-closed, RFC 7296/4301, rollback, docs, closure) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| 1 | BLOCKER | Non-RFC revert-red walks for strongSwan interop (`responder-address-group-subnets`, `initiator-address-group-subnets`) and functional `.ci` suites (`spd-address-group`, `certificate-url-group-fetch`, `geodns-source-address-group`, `selector-group-limits`) had not been run and recorded | Spec Goal Gate / `## Goal Validation (BLOCKING)` | Main thread executed all 6 revert-red walks (rebuilt, observed RED, restored with 0 temp markers, re-verified GREEN) and recorded exact RED/GREEN outputs in `## Goal Validation (BLOCKING)` |
| 2 | ISSUE | `test/ipsec/certificate-url-group-fetch.ci` binds `127.0.0.2` and `127.0.0.3` loopback addresses without declaring `option=needs-linux` | `test/ipsec/certificate-url-group-fetch.ci` | Added `option=needs-linux` and re-verified `PASS (3.2s)` |
| 3 | ISSUE | `docs/architecture/ike/ipsec-7-ikev2-engine.md` still stated the IKE engine reads only `pki` (`ConfigReads`) rather than `pki` and `policy` | `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Updated registration paragraph to document `ConfigReads` of `pki` and `policy` and added the file to `spec5-manifest.txt` (84 clean + 2 hunk-patched = 86 files) |
| 4 | ISSUE | `internal/component/config/validate_sections.go` sits outside `## Subsystems changed` without an explicit explanation in `### Deviations from Plan` | Spec `### Deviations from Plan` | Recorded the `validate_sections.go` scope explanation (`rsvp-te` comment + retired `control-plane-protection` removal keeping `TestEveryValidatorSectionIsWalkedOrExcused` green) |
| 5 | ISSUE | Runtime decision coverage split between `.ci` wiring tests and unit tests for `anomaly-shape`, `ddos-detect`, and `rsvp-te` was not documented in `### Deviations from Plan` | Spec `### Deviations from Plan` | Documented harness boundaries (`anomaly-shape-shadow.ci`, `rsvpte-lsp-setup.ci`, `ddos-detect-mitigate.ci`) and the unit-test proof for admission/suppression decisions |
| 6 | NOTE | `### Bugs Found/Fixed` and `## Mistake Log` inverted the `gh.Critical` fix in `writeProtectedInnerPayloads` | Spec Closure (`### Bugs Found/Fixed`, `## Mistake Log`) | Corrected both entries to state that `gh.Critical = innerPayloads[i].Critical` was kept/restored in `internal/component/ike/engine/auth.go` so `TestEngineSourceNeverSetsTheCriticalField` (`propagations > 0`) and `TestResponsePayloadsAreNeverCritical` both pass |
| 7 | NOTE | `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` had wrong casing on `checkedWritePayloadChain` | `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Fixed symbol casing to `checkedWritePayloadChain` in prose and source anchor |
| 8 | NOTE | Closure TDD table listed `TestGroupSectionsBothOrders` instead of the exact per-package test names | Spec `### Tests from TDD Plan` | Updated row to name `TestIKEGroupSectionsBothOrdersAndScopedStart`, `TestGeoDNSSectionOrderAndMissingPolicy`, `TestRSVPTESectionOrderAndRollback`, and `TestAnomalyAndDDoSJSONSectionDelivery` |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/plugins/anomaly/shape/address_group_test.go` | Yes | `-rw-r--r-- 1 thomas thomas 26113 Dec 15 01:17 internal/plugins/anomaly/shape/address_group_test.go` |
| `internal/plugins/ddos/detect/address_group_test.go` | Yes | `-rw-r--r-- 1 thomas thomas 30969 Dec 15 01:17 internal/plugins/ddos/detect/address_group_test.go` |
| `internal/plugins/geodns/source_group_test.go` | Yes | `-rw-r--r-- 1 thomas thomas 28624 Dec 15 01:02 internal/plugins/geodns/source_group_test.go` |
| `internal/plugins/rsvpte/policy_group_test.go` | Yes | `-rw-r--r-- 1 thomas thomas 28444 Dec 15 02:06 internal/plugins/rsvpte/policy_group_test.go` |
| `internal/component/ike/ipsec/policy_group.go` | Yes | `-rw-r--r-- 1 thomas thomas  6307 Dec 15 03:59 internal/component/ike/ipsec/policy_group.go` |
| `internal/component/ike/ipsec/address_group_test.go` | Yes | `-rw-r--r-- 1 thomas thomas 39196 Dec 15 04:00 internal/component/ike/ipsec/address_group_test.go` |
| `internal/component/ike/engine/address_group_config_test.go` | Yes | `-rw-r--r-- 1 thomas thomas 21562 Dec 15 02:01 internal/component/ike/engine/address_group_config_test.go` |
| `internal/component/ike/engine/address_group_spd_test.go` | Yes | `-rw-r--r-- 1 thomas thomas 19450 Dec 15 01:52 internal/component/ike/engine/address_group_spd_test.go` |
| `internal/component/ike/engine/address_group_ts_test.go` | Yes | `-rw-r--r-- 1 thomas thomas 20246 Dec 15 04:00 internal/component/ike/engine/address_group_ts_test.go` |
| `internal/le/interoplab/ipsec/address_group_subnets.go` | Yes | `-rw-r--r-- 1 thomas thomas 16893 Dec 15 04:00 internal/le/interoplab/ipsec/address_group_subnets.go` |
| `internal/le/interoplab/ipsec/address_group_subnets_test.go` | Yes | `-rw-r--r-- 1 thomas thomas 10660 Dec 15 01:36 internal/le/interoplab/ipsec/address_group_subnets_test.go` |
| `test/interop-ipsec/scenarios/responder-address-group-subnets/ze.conf` | Yes | `-rw-r--r-- 1 thomas thomas  1351 Dec 15 01:32 test/interop-ipsec/scenarios/responder-address-group-subnets/ze.conf` |
| `test/interop-ipsec/scenarios/responder-address-group-subnets/swanctl.conf` | Yes | `-rw-r--r-- 1 thomas thomas   897 Dec 15 01:32 test/interop-ipsec/scenarios/responder-address-group-subnets/swanctl.conf` |
| `test/interop-ipsec/scenarios/initiator-address-group-subnets/ze.conf` | Yes | `-rw-r--r-- 1 thomas thomas  1307 Dec 15 01:32 test/interop-ipsec/scenarios/initiator-address-group-subnets/ze.conf` |
| `test/interop-ipsec/scenarios/initiator-address-group-subnets/swanctl.conf` | Yes | `-rw-r--r-- 1 thomas thomas   834 Dec 15 01:32 test/interop-ipsec/scenarios/initiator-address-group-subnets/swanctl.conf` |
| `test/parse/ipsec-certificate-url-allow-group.ci` | Yes | `-rw-r--r-- 1 thomas thomas  8945 Dec 15 01:33 test/parse/ipsec-certificate-url-allow-group.ci` |
| `test/parse/ipsec-selector-empty-group.ci` | Yes | `-rw-r--r-- 1 thomas thomas 10789 Dec 15 01:33 test/parse/ipsec-selector-empty-group.ci` |
| `test/parse/selector-group-limits.ci` | Yes | `-rw-r--r-- 1 thomas thomas 15820 Dec 15 01:35 test/parse/selector-group-limits.ci` |
| `test/parse/service-host-bits-refused.ci` | Yes | `-rw-r--r-- 1 thomas thomas 14584 Dec 15 01:33 test/parse/service-host-bits-refused.ci` |
| `test/plugin/address-group-consumer-reload.ci` | Yes | `-rw-r--r-- 1 thomas thomas 12228 Dec 15 01:38 test/plugin/address-group-consumer-reload.ci` |
| `test/plugin/address-group-consumer-start.ci` | Yes | `-rw-r--r-- 1 thomas thomas  5105 Dec 15 01:38 test/plugin/address-group-consumer-start.ci` |
| `test/plugin/anomaly-allowlist-address-group.ci` | Yes | `-rw-r--r-- 1 thomas thomas  3766 Dec 15 01:38 test/plugin/anomaly-allowlist-address-group.ci` |
| `test/plugin/ddos-policy-address-group.ci` | Yes | `-rw-r--r-- 1 thomas thomas  4984 Dec 15 01:38 test/plugin/ddos-policy-address-group.ci` |
| `test/plugin/geodns-source-address-group.ci` | Yes | `-rw-r--r-- 1 thomas thomas  7585 Dec 15 01:38 test/plugin/geodns-source-address-group.ci` |
| `test/plugin/rsvpte-reservation-policy-address-group.ci` | Yes | `-rw-r--r-- 1 thomas thomas  6348 Dec 15 01:38 test/plugin/rsvpte-reservation-policy-address-group.ci` |
| `test/ipsec/certificate-url-group-fetch.ci` | Yes | `-rw-r--r-- 1 thomas thomas 21540 Dec 15 04:32 test/ipsec/certificate-url-group-fetch.ci` |
| `test/ipsec/spd-address-group.ci` | Yes | `-rw-r--r-- 1 thomas thomas  9475 Dec 15 01:35 test/ipsec/spd-address-group.ci` |
| `website/changes/fragments/address-group-consumers-3-services-protocols.md` | Yes | `-rw-r--r-- 1 thomas thomas  5105 Dec 15 04:17 website/changes/fragments/address-group-consumers-3-services-protocols.md` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | `anomaly shape allowlist [ @protected ]` protects group members | `grep`: `internal/plugins/anomaly/shape/config.go` (`ParseConfigWithGroups`), `address_group_test.go` (`TestAllowlistGroup`); unit package + `test/plugin/anomaly-allowlist-address-group.ci` PASS |
| AC-2 | `allowlist not-a-prefix` refused naming leaf and token | `grep`: `internal/plugins/anomaly/shape/config.go` (`resolveAllowlist`), `address_group_test.go` (`TestAllowlistRefusesNonPrefix`); unit + `test/plugin/anomaly-allowlist-address-group.ci` PASS |
| AC-3 | `ddos detect policy rule @partners` suppresses mitigation for member only | `grep`: `internal/plugins/ddos/detect/config.go` (`parsePolicyWithGroups`), `address_group_test.go` (`TestPolicyRuleGroupExpands`); unit + `test/plugin/ddos-policy-address-group.ci` PASS |
| AC-4 | Conflicting DDoS group rules refused naming both keys and prefix | `grep`: `internal/plugins/ddos/detect/config.go` (`mergeExpandedRule`, `ruleCollisionError`), `address_group_test.go` (`TestPolicyRuleCollisionRefused`); unit + `test/plugin/ddos-policy-address-group.ci` PASS |
| AC-5 | `service geodns source @eu` answers IPv4 and IPv6 clients from `eu` | `grep`: `internal/plugins/geodns/source.go` (`expandGeoDNSSources`), `source_group_test.go` (`TestSourceGroupExpands`); unit + `test/plugin/geodns-source-address-group.ci` PASS |
| AC-6 | RSVP-TE reservation policy matches IPv4 members, refuses IPv6-only ahead of empty complements, handles `none` vs omitted | `grep`: `internal/plugins/rsvpte/policy.go` (`parseReservationPolicySide`), `policy_group_test.go` (`TestReservationPolicyGroup`, `TestReservationPolicyGroupNoIPv4`); unit + `test/plugin/rsvpte-reservation-policy-address-group.ci` PASS |
| AC-7 | IPsec `certificate-url-allow [ @cert-hosts ]` enforced by fetcher and doctor | `grep`: `internal/component/ike/ipsec/config_auth_policy.go` (`parseCertificatePolicy`), `ike/ipsec/address_group_test.go` (`TestCertificateURLAllowGroup`), `ike/engine/address_group_config_test.go` (`TestCertURLAllowGroupDoctorAndFetcher`); `test/parse/ipsec-certificate-url-allow-group.ci` + `test/ipsec/certificate-url-group-fetch.ci` (3.2s) PASS |
| AC-8 | IPsec SPD `@mgmt`/`@noc` projects OUT/IN/transit IPv4 pairs, withdraws on `none` and delete | `grep`: `internal/component/ike/ipsec/spd_policy.go` (`parseSPDPolicy`), `ike/engine/spd_policy.go` (`spdEntryPolicies`, `reconcileSPDPolicies`), `address_group_spd_test.go` (`TestSPDReconcilePairSet`); `test/ipsec/spd-address-group.ci` PASS on QEMU Linux `7.3.0-ze` (6.9s) |
| AC-9 | Ze responder negotiates `@sites` x `@branches` with strongSwan 6.1.0 and passes bidirectional traffic | `grep`: `internal/le/interoplab/ipsec/address_group_subnets.go` (`checkResponderAddressGroupSubnets`), `test/interop-ipsec/scenarios/responder-address-group-subnets/ze.conf`; live strongSwan PASS (`responder-address-group-subnets-6GMDWEAB3RH6UKJAYINR6MPQZO.jsonl`) |
| AC-10 | Ze initiator proposes `@sites` x `@branches` to strongSwan 6.1.0 and passes bidirectional traffic | `grep`: `internal/le/interoplab/ipsec/address_group_subnets.go` (`checkInitiatorAddressGroupSubnets`), `test/interop-ipsec/scenarios/initiator-address-group-subnets/ze.conf`; live strongSwan PASS (`initiator-address-group-subnets-VAHC35MOMRZKBYUKMMTRTN52PR.jsonl`) |
| AC-11 | Empty or all-nobody written peer traffic-selector list refused | `grep`: `internal/component/ike/ipsec/traffic_selector.go` (`parseTrafficSelectors`), `address_group_test.go` (`TestTrafficSelectorEmptyGroupRefused`); `test/parse/ipsec-selector-empty-group.ci` PASS |
| AC-12 | Transport mode refuses multi-host group and wider subnet | `grep`: `internal/component/ike/engine/address_group_ts_test.go` (`TestTransportModeGroupRefused`); `test/parse/ipsec-selector-empty-group.ci` PASS |
| AC-13 | Host bits refused with network correction; bare hosts normalized across all 7 paths | `grep`: `TestHostBitsRefusedInServiceLeaves` (`anomaly/shape`, `ddos/detect`), `TestHostBitsRefusedInGeoDNSSource` (`geodns`), `TestReservationPolicyRefusesHostBits` (`rsvpte`), `TestHostBitsRefusedInIPsecLeaves` (`ike/ipsec`); `test/parse/service-host-bits-refused.ci` PASS |
| AC-14 | Standby empty group beside member, policy-only edit and rollback, bare `none` key refusal | `grep`: `TestStandbyGroupBesideMember`, `TestGroupOnlyEditAndRollback`, `TestStandbyAndEmptyComplementGeoDNSSource`, `TestGeoDNSGroupOnlyEditAndRollback`; `test/plugin/address-group-consumer-reload.ci` PASS |
| AC-15 | Scoped start exclusion, validator deferral, forked `.ci` + JSON section-delivery proof | `grep`: `validateShapeTree` (`anomaly/shape/config.go`), `validateDetectTree` (`ddos/detect/config.go`), `validateGeoDNSSources` (`geodns/source.go`), `validateRSVPTEReservationPolicy` (`rsvpte/policy.go`), `validateIPsecConfigTree` (`ike/engine/config.go`), `TestAnomalyAndDDoSJSONSectionDelivery`; `test/plugin/address-group-consumer-start.ci` + `address-group-consumer-reload.ci` PASS |
| AC-16 | 64-pair peer selector budget and RFC 7296 Section 3.13 combination closure | `grep`: `internal/component/ike/engine/ts_narrow.go` (`answerPairsMax`), `TestPeerPairBudget` (`ike/ipsec/address_group_test.go`), `TestConfiguredSelectorClosure` (`ike/engine/address_group_ts_test.go`); `test/parse/selector-group-limits.ci` PASS |
| AC-17 | Wire TS count 1..255 and protected-message buffer guards | `grep`: `internal/component/ike/wire/payload_ts.go` (`Validate`, `CheckedWriteTo`), `message.go` (`CheckedWriteTo`), `engine/auth.go` (`writeProtectedInnerPayloads`), `TestPayloadTSCount`, `TestCheckedTSMessage`, `TestProtectedTSCapacity` PASS |
| AC-18 | Flat XFRM SPD projection up to 256 pairs/entry (Choice C-1), 257 refused before materializing, partial-install rollback | `grep`: `internal/component/ike/ipsec/spd_policy.go` (`EffectivePairs`), `TestSPDPairCeilingAndInvertExpansion` (`ike/ipsec/address_group_test.go`), `TestSPDGroupPartialInstall` and `TestSPDGroupUndo` (`ike/engine/address_group_spd_test.go`); `test/parse/selector-group-limits.ci` + `test/ipsec/spd-address-group.ci` PASS |
| AC-19 | `invert yes` empty complements across DDoS, GeoDNS, RSVP-TE (`HasIPv4` first), and IPsec (family check first) | `grep`: `TestEmptyComplementConsumers` (`anomaly/shape`, `ddos/detect`), `TestStandbyAndEmptyComplementGeoDNSSource`, `TestReservationPolicyGroupNoIPv4`, `TestIPv6EmptyComplementFamilyRefusal` (`ike/ipsec/address_group_test.go`); `test/parse/ipsec-selector-empty-group.ci` PASS |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `anomaly shape allowlist @protected` | `test/plugin/anomaly-allowlist-address-group.ci` | Read file: validates and boots live `anomaly-shape` with `allowlist [ @protected ]`, asserts `show anomaly shape` and refuses `allowlist [ not-a-prefix ]`; PASS |
| `ddos detect policy rule @partners { action allow }` | `test/plugin/ddos-policy-address-group.ci` | Read file: boots live `ddos-detect` with `rule @partners { action allow; scope mitigation; }`, asserts collision refusal (`@a`/`@b`) and identical-setting merge; PASS |
| `service geodns source @eu { host-set eu }` | `test/plugin/geodns-source-address-group.ci` | Read file: runs forked `geodns`, sends real UDP DNS queries with RFC 7871 ECS for `192.0.2.9` and `2001:db8:e::1` (`eu` -> `10.10.0.1`) vs outside (`global` -> `10.20.0.1`), and tests host-set collision refusal; PASS |
| `rsvp-te reservation-policy rule 10 sender-prefix @pe` | `test/plugin/rsvpte-reservation-policy-address-group.ci` | Read file: runs forked `rsvp-te` with `@pe`, verifies IPv6-only (`@empty-v6`, `@v6-only`) and sole `@empty` refusals, plus `none`/`@nobody`/`@empty-v4` acceptance; PASS |
| `certificate-url-allow [ @cert-hosts ]` | `test/parse/ipsec-certificate-url-allow-group.ci` (plus live `test/ipsec/certificate-url-group-fetch.ci`) | Read file: validates `@group`, `@standby`, `none`, `@nobody`, refuses missing `hash-and-url`, unknown `@missing`, host bits `10.9.0.4/24`, and sole `@empty`; live HTTP fetch verified in `certificate-url-group-fetch.ci`; PASS |
| `vpn ipsec policy bypass-mgmt local prefix @mgmt` | `test/ipsec/spd-address-group.ci` (needs-linux) | Read file: verifies kernel XFRM OUT/IN/transit selectors for `@mgmt` x `@noc`, live policy-only edits, `none` withdrawal, refill, and delete on QEMU Linux `7.3.0-ze`; PASS |
| `traffic-selector 1 remote prefix @branches` | `test/interop-ipsec/scenarios/responder-address-group-subnets/` and `initiator-address-group-subnets/` | Read `ze.conf` in both scenarios: configures `traffic-selector 1 { local { prefix @sites; } remote { prefix @branches; } }` against strongSwan 6.1.0; live `./le test integration interop-ipsec` PASS in both roles |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | Live strongSwan 6.1.0 interop runs `responder-address-group-subnets` and `initiator-address-group-subnets` negotiated both disjoint branch subnets (`10.1.0.0/24` and `10.3.0.0/24`) in one Child SA and passed bidirectional traffic |
| A-2 | confirmed | `TestCrossFamilyCombinationNotMissing` (`internal/component/ike/engine/address_group_ts_test.go`) PASS confirming dual-stack combinations do not trigger false missing-combination refusals |
| A-3 | confirmed | `TestSPDReconcilePairSet`, `TestSPDGroupPartialInstall`, `TestSPDGroupUndo` (`internal/component/ike/engine/address_group_spd_test.go`) and `test/ipsec/spd-address-group.ci` PASS confirming per-name reconciliation across multi-pair projections |
| A-4 | confirmed | Independent `ze-test-judge` (`36be80d0`) approved updating `TestReservationPolicyMatchBoundaries` (`192.0.2.129/25` -> `192.0.2.128/25`) and `TestParseReservationPolicyInvalid` (`tmp/commit-weakening-approved-2ef88d05.md`) while `TestReservationPolicyRefusesHostBits` proves host-bit refusal |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Row 1: Feature declaration (`features/policy-address-group.md`) | Updated with all 7 service/protocol consumers and source anchors to `shape`, `detect`, `geodns`, `rsvpte`, `ike/ipsec`, `ike/wire`, `interoplab/ipsec` | Yes |
| Row 2: Config syntax (`docs/guide/configuration.md`, isolated Spec 5 hunk) | Added "Service and protocol consumers" table, GeoDNS example, and anchors; verified patch applies cleanly to `HEAD` | Yes |
| Row 3 & 4: CLI commands / API RPCs (No) | `git diff HEAD -- internal/plugins/{anomaly/shape,ddos/detect,geodns,rsvpte}/yang/ internal/component/ike/ipsec/yang/ \| grep -E '^[+-].*(ze:command\|rpc )'` returned zero matches | Yes |
| Row 5 & 6: Plugin config help and user guides (`docs/guide/{anomaly,ddos-mitigation,rsvp-te,ipsec}.md`) | Updated all 4 guide pages and all 5 YANG module descriptions/help strings with source anchors | Yes |
| Row 7 & 8: Wire format / Plugin SDK (No) | `git diff --stat HEAD -- pkg/` returned zero matches; IKEv2 TS wire format unchanged (only count/capacity guards added) | Yes |
| Row 9: RFC behavior (No) | `standards/rfc/short/rfc7296.md` already records RFC 7296 Section 3.13; both RFC 4301 discrimination records re-recorded via `./le rfc record` | Yes |
| Row 10: Test infrastructure (`docs/architecture/testing/interop.md`, isolated Spec 5 hunk) | Added "Address-group traffic selectors (RFC 7296)" section with anchors; verified patch applies cleanly to `HEAD` | Yes |
| Row 11: Daemon comparison (No) | No daemon parity claim changed in `docs/comparison.md` | Yes |
| Row 12: Internal architecture (`docs/architecture/ike/ipsec-7-ikev2-engine.md`, `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, `docs/architecture/dns/geodns.md`, `docs/architecture/config/yang-config-design.md`) | Updated all 4 architecture docs (`ConfigReads: ["pki", policy.RootName]` in `ipsec-7-ikev2-engine.md`, flat XFRM 256-pair projection and `checkedWritePayloadChain` anchor in `ipsec-8-ikev2-child-xfrm.md`, GeoDNS source expansion/leafref, scoped validator deferral) with source anchors | Yes |
| Row 13, 14, 15: Route metadata / Prometheus counters / Inventory (No) | `git diff HEAD` greps for `MetaKey\|SetMeta\|route\.Meta` and `prometheus\.\|MustRegisterCounter\|NewCounter\|NewGauge` across all Spec 5 Go dirs returned zero matches | Yes |
| Row 16 & 17: Doc anchors and examples | Updated two-subnet IPsec example in `docs/guide/ipsec.md` and added source anchors across all edited doc pages; `./le doc check all` listed as owed command | Yes |
| Changelog fragment (`website/changes/fragments/address-group-consumers-3-services-protocols.md`) | Created with valid frontmatter (`spec`, `topic: IPsec`, `feature: policy-address-group`), 6 fixed headings, and zero relative path fragments | Yes |
