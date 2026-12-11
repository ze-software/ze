# Spec: address-group-consumers-3-services-protocols

| Field | Value |
|-------|-------|
| Status | design |
| Scope | protocol |
| Priority | P3 |
| Subsystem | services |
| Release reason | Extends a post-release capability: `policy address-group` reaches the detection plugins, GeoDNS, RSVP-TE and IPsec address matches. |
| RFC gaps | - |
| Depends | `plan/post-release/features/spec-policy-address-group.md` |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-11 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

<!-- DESIGN and WRITE (up to, not including, the judge) by a ze-work agent of
     session 90d63be0, 2026-12-11. Next: the main session runs ze-design-judge,
     then presents the design. Status stays `design` until Thomas approved. -->

## Task

Thomas ruled on 2026-12-11 (voice-transcribed, `plan/records/ruling-policy-address-group-everywhere.md`): "Yes, using a policy statement is a good idea, but it means that we should effectively use it in BGP as well the specification make sure that we are going to reference it from all protocols and other section of the code". The confirmed reading: every config leaf where an operator writes addresses or prefixes to match accepts `@name` of a `policy address-group`. The foundation (`plan/post-release/features/spec-policy-address-group.md`) owns the group, the shared type, the member rule and the resolution. This spec makes these consumers use them:

| # | Config path | Shape | What it gains |
|---|-------------|-------|---------------|
| M8 | `anomaly shape allowlist` | leaf-list | `@group`; an entry that does not parse is refused instead of dropped |
| M9 | `ddos detect policy rule <prefix>` | list key with action, match, scope | `@group` key: one rule per member carrying the entry's leaves (D-2) |
| M10 | `service geodns source <prefix>` | list key with host-set | `@group` key: one source per member carrying the host-set (D-2) |
| M17, M18 | `rsvp-te reservation-policy rule * sender-prefix` / `endpoint-prefix` | single leaves | `@group`: the rule matches a sender in any member and an endpoint in any member |
| M19 | `vpn ipsec site-to-site peer * authentication certificate-url-allow` | leaf-list | `@group` |
| M21 | `vpn ipsec policy * local prefix` / `remote prefix` | single leaves | `@group`: one kernel SPD entry per same-family member pair (D-5) |
| M22 | `vpn ipsec site-to-site peer * traffic-selector * local prefix` / `remote prefix` | single leaves | `@group`: one selector pair per same-family member pair, proposed in one TSi and one TSr (D-5) |

M23 (the looking glass's next-hop ranges), proposed here by the census, is in `plan/post-release/features/spec-address-group-consumers-2-bgp-policy.md`, which already changes its reader's package. Service `allow-from`/`deny-from` (dns-resolver and as112 included) are `plan/post-release/features/spec-service-source-access-lists.md`'s.

Behavior that changes for literals too: these leaves masked host bits (`ddos` and `geodns` keys, `certificate-url-allow`) or parsed them with `net.ParseCIDR`, which masks (`SPD` and selector prefixes); the shared type refuses them with the member rule's fix. Anomaly's `allowlist` drops an entry it cannot parse; it is refused instead.

## Required Reading

### Architecture Docs
- [ ] `plan/post-release/features/spec-policy-address-group.md` - the foundation
  → Constraint: one type, one resolution; unknown names are errors; an empty group's meaning is each consumer's rule
- [ ] `ai/doors/system.md`, `ai/doors/system-plugins.md` - forked plugins, silent skips
  → Constraint: the anomaly, DDoS, GeoDNS and RSVP-TE plugins can run forked: each must declare `ConfigReads: policy`; the DDoS detector's own comment says plugins see only their own subtree today
- [ ] `ai/doors/routing-protocols.md` - RSVP-TE
  → Constraint: RFC text and freeRouter judge wire changes; the reservation policy is a local admission decision on an unchanged wire
- [ ] `ai/doors/access-security.md` - IKE and IPsec
  → Constraint: strongSwan proves IPsec changes (`./le test integration interop-ipsec`); "Configured is not negotiated"
- [ ] `standards/rfc/short/rfc7296.md` - IKEv2
  → Constraint: RFC 7296 Section 3.13: a packet matches a TSi/TSr when it matches one selector of each, so a Child SA carries every combination; Section 2.9: the responder may narrow
- [ ] `docs/architecture/core-design.md`, Design decisions
  → Constraint: "Ze always starts": a service plugin's group refusal at start leaves that service off with its doctor code; IPsec, DDoS, GeoDNS and anomaly are not essential services

**Key insights:**
- `validateSelectorCombinations` already refuses a selector list whose local and remote entries are not all combined, quoting RFC 7296 Section 3.13; a group pair expanded as the full same-family cross product is exactly the set one TSi and one TSr carry.
- An empty traffic-selector list means "accept any selector", so a selector naming an empty group must be refused, never resolve to nothing.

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

**Behavior to preserve:**
- Every literal accepted today with no host bits keeps its meaning and refusal words
- DDoS longest-prefix evaluation with deny winning a tie; GeoDNS longest-prefix answer; RSVP-TE rule order
- The selector combination and transport-mode refusals, and their RFC quotes
- `ze config validate` and commit refuse what they refuse today

**Behavior to change:**
- The leaves above take the shared type and accept `@group`; host bits refused; anomaly refuses rather than drops
- One SPD entry can install several kernel entries; one selector entry can yield several pairs

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Shared type, source, resolution | the foundation spec | `@group` judgment and per-family prefixes | Extends nothing; every consumer calls them |
| Selector pairs and the combination rule | `ike/engine/ts_narrow.go` `policyPairs`; `engine/config.go` `validateSelectorCombinations` | One pair per entry; an incomplete cross product refused | Extends: a group entry yields its same-family cross product; a cross-family combination is a combination no packet matches, never a missing one |
| SPD install and reconcile | `ike/engine` `reconcileSPDPolicies`, `installSPDPoliciesAtStart`; `ipsec/types.go` `Policies` keyed by name | One kernel entry per named policy | Extends: a named policy owns several kernel entries, installed, reconciled and removed together |
| DDoS policy | `ddos/detect/policy.go` `evaluate` | Longest prefix wins | Extends: expanded rules join the same evaluation |
| `ConfigReads` | `registry.Registration.ConfigReads` | Delivers read roots | Extends: anomaly, DDoS, GeoDNS, RSVP-TE and the IKE engine read `policy` |
| Interop scenario `responder-two-subnets` | `test/interop-ipsec/scenarios/responder-two-subnets/` | strongSwan proposes two local selectors to Ze | Extends: the new scenarios copy its shape with a group |

## Design documents

The pages are DERIVED: `./le spec design documents spec plan/post-release/features/spec-address-group-consumers-3-services-protocols.md` (run 2026-12-11).

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/core-design.md` | Design decisions | `internal/component/ike/engine` | "Ze always starts. The configuration of one service never" | agrees | A group refusal at start in DDoS, GeoDNS, anomaly, RSVP-TE or IPsec leaves that service off with its doctor code, as its other config refusals do; commit and reload refuse |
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
| `docs/architecture/core-design.md` | Design decisions | `internal/component/ike/engine` | "When a plugin whose `mandatory` value is `yes` fails" | agrees | Different subject |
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

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Config: a group under `policy`; a consumer leaf or key holding `@<name>`

### Transformation Path
1. Commit and validate: the reference walk judges each leaf of the shared type; each plugin's verifier resolves its groups and refuses what its rules below refuse.
2. Delivery: anomaly, DDoS, GeoDNS, RSVP-TE and the IKE engine add `policy` to `ConfigReads`.
3. Resolution per consumer, through the core leaf:

| Consumer | Mixed families | Empty group | Same prefix twice |
|----------|----------------|-------------|-------------------|
| anomaly `allowlist` | both protected | protects nothing more | one |
| DDoS `rule @g` | both | no rule; the default action decides | two entries reaching one prefix with different action, match or scope are refused naming both; identical ones are one rule |
| GeoDNS `source @g` | both | no source; the longest other prefix answers | two entries reaching one prefix with different host-sets are refused; identical are one |
| RSVP-TE `sender-prefix`/`endpoint-prefix @g` | IPv4 members only: RSVP-TE here carries IPv4 sessions, so the IPv6 members can never match; a group with no IPv4 member is refused | the rule matches no reservation; later rules and the default decide | one |
| `certificate-url-allow` | both | permits nothing beyond the fetcher's defaults | one |
| SPD `local`/`remote @g` | one kernel entry per same-family pair; an entry with no same-family pair is refused (it can match no packet) | installs no kernel entry for that side's pairs; the entry is listed with no pair | one entry per distinct pair |
| traffic selector `local`/`remote @g` | one pair per same-family member pair, all proposed in one TSi and one TSr; a cross-family combination matches no packet and is not a missing combination | refused: an empty selector list means any selector, so resolving to nothing would widen the peer | one pair per distinct pair; transport mode with more than one pair is refused by the existing rule, naming the group |

4. SPD: a named policy owns its pair set in the engine; reconcile installs, replaces and removes the set together; `show vpn ipsec` lists the policy with its pairs.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine ↔ forked plugins | the `policy` section over `ConfigReads` | foundation |
| Ze ↔ IKE peer | TSi/TSr payloads carrying several selectors | RFC 7296 Section 3.13; existing two-subnet scenario |

### Changed-Wire Census

**Search evidence:** scope `internal`, `test`, `docs` (2026-12-11). Terms: `allowlist`, `parsePolicy(`, `sourceEntry`, `parseReservationPolicyPrefix`, `certificate-url-allow`, `parseSPDPolicy`, `parseTrafficSelector`, `TrafficSelectors`, `policyPairs`. Positive control: `ts_narrow.go` `policyPairs` (reader of configured selectors, found). Readers of `TrafficSelectors`: `engine/config.go`, `engine/icmp_overlap.go`, `engine/inner_selectors.go`, `engine/spd_order.go`, `engine/ts_narrow.go`; they read expanded pairs unchanged. The TSi/TSr payload format is unchanged; its selector count grows.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| IKEv2 TSi/TSr payloads with one selector per group member | writer | `ike/engine/ts_narrow.go` (proposal and answer from `policyPairs`) | read | Changed in count only; format preserved |
| IKEv2 TSi/TSr payloads with one selector per group member | reader | strongSwan in `test/interop-ipsec/scenarios/responder-address-group-subnets` and `initiator-address-group-subnets`; Ze's narrowing (`ts_narrow.go`) | scenario shape of `responder-two-subnets` | Proven by the new scenarios |
| Kernel SPD entries for one named policy | writer | `ike/engine` SPD reconcile | grep | Changed: several entries per policy |
| Kernel SPD entries for one named policy | reader | the kernel XFRM; `show vpn ipsec` | grep | Preserved per entry |
| Config leaves of M8 to M22 holding `@group` | writer | the operator; the `.ci` files below | YANG | New |
| Config leaves of M8 to M22 holding `@group` | reader | the parsers in Current Behavior | read | Changed |

### Integration Points
- `registry.Registration.ConfigReads` - `policy` on five registrations
- `ipsec.SPDPolicy` - carries its member pairs; the engine's reconcile keys each kernel entry by policy and pair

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
| A-1 | strongSwan at the lab version accepts and narrows a TSr of two selectors from Ze, and proposes two local selectors Ze narrows | `responder-two-subnets` already has strongSwan propose two | The initiator scenario cannot pass; read strongSwan's selector handling at the lab version before writing its checks (`ai/rules/interop-and-goal-validation.md`) | read strongSwan source at the lab version; the scenario | unvalidated |
| A-2 | `missingCombination` today counts a cross-family combination as missing | `validateSelectorCombinations` read; `missingCombination` not read | Nothing to change there; AC-9 still proves it | `TestCrossFamilyCombinationNotMissing` | unvalidated |
| A-3 | The SPD reconcile keys installed entries by policy name | `Policies map[string]SPDPolicy` | The key change is smaller | read `reconcileSPDPolicies` | unvalidated |
| A-4 | No repository config writes host bits in these leaves | not searched | Each found is converted | grep of `test/`, `docs/`, `etc/` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A large group in a selector proposes a payload a peer refuses | `TS_UNACCEPTABLE` from the peer | The proposal is what the operator wrote; the log names the selector count |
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
| AC-6 | `reservation-policy rule 10 { sender-prefix @pe; action deny }`, `pe` = 10.0.0.0/30, 2001:db8::/64; a RESV whose sender is 10.0.0.2 | Denied by rule 10; a sender 10.0.0.9 falls through to the next rule; a group holding only 2001:db8::/64 is refused (no IPv4 member); with `pe` emptied, rule 10 matches no sender and 10.0.0.2 is decided by the next rule, unlike a rule with no `sender-prefix`, which matches every sender (`allows` reads an absent prefix as any) | IPv6 members of a mixed group: RSVP-TE carries no IPv6 session here |
| AC-7 | `certificate-url-allow [ @cert-hosts ]`, `cert-hosts` = 10.9.0.0/24 | A certificate URL resolving to 10.9.0.4 is fetched; one resolving to 10.8.0.4 is refused by the fetcher's defaults | The fetcher's public defaults |
| AC-8 | SPD `bypass-mgmt { action bypass; local prefix @mgmt; remote prefix @noc }`, `mgmt` = 192.0.2.0/28, 2001:db8:a::/64, `noc` = 198.51.100.0/24 | The kernel holds the bypass entry 192.0.2.0/28 to 198.51.100.0/24 in each configured direction, and no IPv6 entry (no IPv6 remote member); deleting the policy removes it; with `noc` emptied the policy installs no kernel entry at all, unlike a policy with no `remote prefix`, which covers every remote address (a nil prefix is any) | An entry with literal prefixes installs one kernel entry as today |
| AC-9 | Peer `traffic-selector 1 { local prefix @sites; remote prefix @branches }`, `sites` = 10.2.0.0/24, `branches` = 10.1.0.0/24, 10.3.0.0/24 | Ze, responder to strongSwan proposing local_ts 10.1.0.0/24,10.3.0.0/24 and remote_ts 10.2.0.0/24, establishes the Child SA carrying both pairs; traffic between 10.3.0.5 and 10.2.0.5 crosses the tunnel | Literal selector lists as today |
| AC-10 | The same as initiator | Ze proposes TSi 10.2.0.0/24 and TSr with both branch prefixes; strongSwan accepts; the Child SA carries both pairs | Literal selectors |
| AC-11 | `traffic-selector 1 remote prefix @empty` | Refused: the selector would resolve to no pair and widen the peer to any selector; fix names adding a member or deleting the entry | A selector with members |
| AC-12 | Transport-mode peer with `remote prefix @branches` holding two members | Refused by the existing one-pair rule, naming the group | One-member group in transport mode |
| AC-13 | `rule 203.0.113.7/24`, `source 192.0.2.9/24`, `certificate-url-allow 10.9.0.4/24`, SPD `local prefix 192.0.2.1/28` | Each refused with the member rule's fix | Canonical prefixes and bare hosts |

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

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Selector pairs of a transport-mode peer | 1-1 | 1 | 0 | 2 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `anomaly-allowlist-address-group`, `ddos-policy-address-group`, `geodns-source-address-group`, `rsvpte-reservation-policy-address-group` | `test/plugin/` | AC-1, AC-3, AC-5, AC-6 | |
| `ipsec-certificate-url-allow-group`, `ipsec-selector-empty-group`, `service-host-bits-refused` | `test/parse/` | AC-7, AC-11, AC-13 | |
| `spd-address-group` | `test/ipsec/` (needs-linux) | AC-8 | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `responder-address-group-subnets` | `test/interop-ipsec/scenarios/` | strongSwan | AC-9: Ze as responder narrows to a selector set expanded from a group | |
| `initiator-address-group-subnets` | `test/interop-ipsec/scenarios/` | strongSwan | AC-10: Ze proposes a TSr of several selectors from a group and the Child SA carries them | |

Each is proven red with the expansion reverted and the image rebuilt, then green (`ai/rules/interop-and-goal-validation.md`). RSVP-TE is N-A: the reservation policy is a local admission decision whose ResvErr wire behavior is unchanged; `rsvpte-reservation-policy-address-group.ci` proves the decision.

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 7296 Section 3.13 | A peer with group selectors proposes every same-family combination in one TSi and one TSr | Literal selector lists, `opaque` ports, transport mode's one pair | `TestTrafficSelectorGroupPairs`, the two scenarios | `TestTransportModeGroupRefused`, the existing selector tests |
| RFC 7296 Section 2.9 | Narrowing of a group selector set by the responder | The existing narrowing | `responder-address-group-subnets` | the existing narrowing scenarios |

## Subsystems changed
- `internal/plugins/anomaly/shape` - `allowlist` resolves `@group`
- `internal/plugins/ddos/detect` - a policy rule keyed by a group expands per member
- `internal/plugins/geodns` - a source entry keyed by a group expands per member
- `internal/plugins/rsvpte` - a reservation-policy rule's sender and endpoint take a group
- `internal/component/ike/ipsec` - certificate-url-allow, SPD entries and traffic selectors take groups
- `internal/component/ike/engine` - an SPD entry naming groups is installed and reconciled as one kernel entry per member pair

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | the leaves and keys take the shared type |
| YANG validation constraints | Yes | the shared type |
| YANG custom validators | No | the reference source judges |
| CLI commands/flags | No | none |
| CLI grammar (keyword before value) | N-A | no command |
| Editor autocomplete | Yes | `@` offers groups |
| Functional test for new RPC/API | N-A | no RPC |
| Pipe completeness | N-A | no command |
| Env var registration | No | config only |
| Doctor check for runtime dependencies | N-A | none |
| Doctor code per problem class | No | refusals at commit; each plugin's start-time code unchanged |
| Prometheus counters/metrics | No | none |
| BGP family surface | N-A | none |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature? | Yes | the address-group `features/` entry |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md` |
| 3 | CLI command added/changed? | No | - |
| 4 | API/RPC added/changed? | No | - |
| 5 | Plugin added/changed? | No | - |
| 6 | Has a user guide page? | Yes | `docs/guide/ipsec.md`, `docs/guide/rsvp-te.md`, the DDoS, anomaly and GeoDNS guides |
| 7 | Wire format changed? | No | - |
| 8 | Plugin SDK/protocol changed? | No | - |
| 9 | RFC behavior changed? | Yes | `standards/rfc/short/rfc7296.md` notes group selectors under 3.13 |
| 10 | Test infrastructure changed? | No | - |
| 11 | Affects daemon comparison? | No | - |
| 12 | Internal architecture changed? | Yes | `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` (pair sets), `docs/architecture/dns/geodns.md` (host bits refused) |
| 13 | Route metadata keys? | No | - |
| 14 | Prometheus counters? | No | - |
| 15 | Registered inventory changed? | No | - |
| 16 | Changed source referenced by doc anchors? | Yes | `./le spec citation anchors spec plan/post-release/features/spec-address-group-consumers-3-services-protocols.md` per phase |
| 17 | Existing docs show examples for this area? | Yes | the IPsec two-subnet example gains a group form |

## Design presentation

### What changes

The detection plugins, GeoDNS, RSVP-TE's reservation policy and IPsec accept `@name` of an address group wherever they match addresses. A keyed list entry naming a group (a DDoS rule, a GeoDNS source) stands for one entry per member with the same settings. An IPsec SPD entry or traffic selector naming groups covers every same-family pair of their members, which is exactly what one IKEv2 Child SA proposes, so a tunnel to all branches is one selector line. A selector naming an empty group is refused, because a peer with no selector accepts any.

### Before and after

1. Before: three `traffic-selector` entries, one per branch. After: `traffic-selector 1 { local { prefix @sites; } remote { prefix @branches; } }`.
2. Before: one DDoS `rule` per partner prefix. After: `rule @partners { action allow; }`.
3. Before: `allowlist [ 198.51.100.0/24 typo ]` keeps one prefix and drops the typo silently. After: the typo is refused; `allowlist @protected` names the group.
4. Before: `service geodns source 10.0.0.1/8` stored as 10.0.0.0/8. After: refused with the fix naming 10.0.0.0/8.
5. After: `remote prefix @empty` in a selector: refused, naming the widening.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| One selector entry per member, numbered by Ze | Stored entries the operator never wrote; the pair set lives inside the written entry |
| One Child SA per member pair | Changes the one-Child-SA-per-peer model and its narrowing; RFC 7296 3.13 lets one SA carry the set |
| Dropping traffic selectors from the work | Thomas's ruling covers every protocol; D-5 keeps them with an interop proof |
| Moving M23 here | Its reader is in a package the BGP-policy spec already changes |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| - | none: the ruling, RFC 7296 and exactness answer each question here | - | - |

## Implementation Steps

1. **Phase: Wiring** - `ConfigReads: policy` on the five registrations; the wiring tests written failing.
2. **Phase: detection and DNS** (AC-1 to AC-5).
3. **Phase: RSVP-TE** (AC-6).
4. **Phase: IPsec config** - certificate-url-allow, SPD pairs, selector pairs, refusals (AC-7, AC-8, AC-11 to AC-13).
5. **Phase: IKE engine and interop** - pair-set reconcile, cross-family combination, the two scenarios; strongSwan's selector code read at the lab version first (AC-9, AC-10).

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
| Empty selector group refused | resolve to nothing | An empty list means any selector |
| RSVP-TE takes IPv4 members | refuse mixed groups | Exact: no IPv6 session exists here |
| Collisions refused | tie rules | Two settings for one prefix is ambiguous |

## Known Limitations
- A URL-fed group (`spec-firewall-remote-group.md`) is refused by these consumers until that spec's seam carries refreshed members.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present
- [ ] No code snippets
- [ ] Subsystems changed names directories, not files
- [ ] AC-N rows carry testable assertions

### Goal Gates (MUST pass)
- [ ] AC-1..AC-13 all demonstrated
- [ ] `./le test functional plugin`, `./le test functional parse`, `./le test functional ipsec`, `./le test integration interop-ipsec` and the scoped package tests run by the main thread
- [ ] Every A-N confirmed or broken

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean
- [ ] **Commit A:** code + tests + docs + edited spec
- [ ] **Commit B:** `remove plan/post-release/features/spec-address-group-consumers-3-services-protocols.md` only
