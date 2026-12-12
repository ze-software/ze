# Spec: firewall dnssec membership validation

| Field | Value |
|-------|-------|
| Status | blocked |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Moved to post-release by owner decision on 2026-10-26 ("DNSSEC is not urgent at all"). Until it lands, firewall membership sourced from DNS trusts the upstream resolver's DNSSEC verdict, and no release claim may say Ze validates signatures locally. |
| Scope | protocol |
| Depends | `plan/post-release/features/spec-firewall-remote-group.md`, `plan/post-release/features/spec-dns-resolver-dnssec-validation.md` |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-12 |

## Task

WP-DNSSEC owns the admission of DNS answers into a policy group.
For `policy { address-group partners { dns [ api.partner.example ]; } }`
and `source-address @partners`, the shared resolver must validate before
the address-group owner publishes any replacement. This obligation follows
the DNS source when the old firewall domain plugin is removed. It applies
equally to every referring table, to a manual update and to a scheduled one.

The owner paused DNSSEC implementation on 2026-10-26. This revision defines
the boundary for the future validator. The shared validator design owns
trust anchors, proof construction, rollover and protocol coverage. The
release continues to describe upstream trust only.
Require the shared validator to identify the effective policy with every
answer. The owner and firewall must agree on that identity before a
cached or newly resolved group can be used, including after rollover.

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|---|---|---|---|
| AC-27 | Controlled DNSSEC answers consumed by a firewall DNS source: a valid signed answer and an otherwise equivalent answer with an invalid signature, both returned upstream as NOERROR | Ze validates the signature locally using the designed trust-anchor policy. Only the valid answer may replace accepted membership; a bogus answer follows the source-failure path and cannot install its addresses. The proof must distinguish local validation from reliance on upstream SERVFAIL. This criterion stays paused pending the owner reopening DNS work | A previous accepted answer for the same source and validation policy survives to avoid dropping valid coverage on failure. Unsigned delegations remain allowed by owner decision. |

-> Decision (owner, 2026-10-26): unsigned DNS answers MUST stay accepted for firewall membership. A closed deployment whose resolver sits on a trusted management VLAN relies on DNS without DNSSEC, and the operator accepts that risk. Local validation, when it lands, applies only when the operator selects it through `system dns dnssec-validation`; `off` stays the default, and no mode may refuse an unsigned answer from a zone that is not signed. The unsigned-answer half of the paused design is therefore settled; trust-anchor policy is not.

## Required Reading

- [ ] `plan/proposals/spec-fixit-dns-rfc1035-conformance.md` - the parent record and its Historical planning record
- [ ] `docs/architecture/firewall/firewall-domain-group.md` - the domain-group design whose DNS-sourced membership this validation guards
- [ ] `plan/post-release/features/spec-dns-resolver-dnssec-validation.md` - designs the shared DNSSEC validator this spec would consume (moved there from `spec-lan-dns-resolver` on 2026-10-27)

## Current Behavior

- [ ] `internal/component/resolve/dns/resolver.go` - `dnssecDecision` trusts the upstream resolver's SERVFAIL; no signature is validated locally
- [ ] `internal/component/firewall/plugins/domain/domain.go` - installs DNS-sourced membership from the resolver's answer

Rechecked both producers. `dnssecDecision` checks the upstream response
code. `resolveAtEpoch` retains the previous answer on an error and schedules
another attempt. Remote-group moves the second behavior to the policy group
owner before this work starts.

## Existing Mechanisms

| Mechanism | Where | Current behavior | Change |
|---|---|---|---|
| Stub decision | `internal/component/resolve/dns/resolver.go` `dnssecDecision` | Responds to SERVFAIL according to the selected mode | For opt-in local checking, ask the shared validator before returning usable records. |
| Membership refresh | `internal/component/firewall/plugins/domain/domain.go` `resolveAtEpoch`, moved by remote-group | Keeps last accepted data on resolver failure | Preserve the failure path in the new owner. |
| Resolver binding | `cmd/ze/hub/main_system.go` `newResolvers`, `registerPluginDNSResolver` | Construction selects the mode. The watcher changes servers only. The plugin binding retains that resolver. | Require an atomic policy and resolver snapshot in the shared validator prerequisite. |
| Resolver delivery | `pkg/plugin/rpc/types.go` `ResolveDNSOutput`, `pkg/plugin/sdk/sdk_engine.go` `ResolveDNS`, `internal/component/plugin/server/dispatch_resolve.go` `opResolveDNS` | Records, TTL and status do not identify the validation policy. | Require the shared validator to supply a verdict and effective revision on both transports. |
| Stored membership | Remote-group steps 8–14 | Source identity guards the pointer, dataset and applied generation | Extend the shared DNS identity with the effective policy revision. |
| Shared validator | `spec-dns-resolver-dnssec-validation.md`, Task | Planned under `internal/core/dnssec` | Reuse the result. The membership plugin never implements validation. |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy and firewall contracts | "is Ze's one named list of addresses and prefixes" | agrees | Uses the shared address-group type and reference walk for DNS. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group` with `interface`, `mark-group` with `mark` and `mac-group` with `mac` under `policy`" | agrees | The shared address type and forwarding group types retain the selected names. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "A nonempty group with no address of the table’s family is refused even beside usable literals or groups" | agrees | Forwarding checks each group against the table before merging alternatives. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "The longest matching prefix wins across service `allow-from` and `deny-from`" | agrees | Service lookup preserves the original prefix lengths until it selects the winner. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "Equal-length matches on both service lists deny access" | agrees | The same service decision resolves equal matches for sockets and WireGuard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "A management access change that would lock out the committing session requires a confirmed commit with automatic rollback" | agrees | The management commit guard checks its own source before publication. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "Protect the entire `policy` root against data-plane pruning at startup" | agrees | The policy owner holds boot for its full root. Definition errors retain their narrower scope. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "Investigate chained set lookups and XFRM marks before setting any expansion limit on local IPsec bypass or discard policies" | agrees | The protocol consumer must compare enforcement paths before proposing a local bound. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "An address group has at most one membership source among `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | The source registry enforces exclusivity. Consumers union list members and intersect distinct conditions. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "An address group `url` accepts HTTP and HTTPS without a scheme warning" | agrees | The URL worker accepts both schemes silently and verifies HTTPS. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "Use the group-level `invert yes` modifier for the complement of membership" | agrees | The policy definition owns a single modifier applied after the source union. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | The shared check rejects inverted placeholders and nobody. Live sources guard empty results before complementing. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy and firewall contracts | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | A list of only empty definitions is still refused. A configured source is a definition even before it yields an address. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy and firewall contracts | "One keyword, `none`, may stand alone in any address list and means nobody" | agrees | The keyword remains a standalone literal. Source failure never synthesizes it. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy and firewall contracts | "whose own address list is the literal `[ none ]` is accepted and blocks nobody" | agrees | Literal nobody on a blocking rule is still valid. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy and firewall contracts | "a deny, drop or reject rule that names an address group holding `none` is accepted and blocks nobody" | agrees | A group with explicit nobody is valid on a blocking rule and contributes no addresses. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy and firewall contracts | "Every named definition a config references by `@name` lives under `policy`" | agrees | The definition belongs to policy. The firewall builds a set per referring table and family. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy and firewall contracts | "An address group names each source of its members by the form of its entries" | agrees | The owner checks the `dns` entries. Literal `cidr` and `url` inputs are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy and firewall contracts | "A list may name a defined empty group alongside other members" | agrees | An empty placeholder alongside an address remains valid. An unknown name still fails. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | The firewall retains its existing backend selection. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "by one verdict that is the same at each" | agrees | Configuration checks agree at validate, commit, reload and start. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | The firewall verifier decides backend support. No YANG backend annotation is added. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "Every data-plane selector names the plane it programs" | agrees | No new data plane selector. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No BGP export step changes. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "Egress export chains configure next-hop rewriting through one underlying" | agrees | No change to export policy compilation. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "are BGP engine steps compiled into" | agrees | No change to automatic BGP filters. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "use standard last-write-wins folding" | agrees | No next-hop assignment. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "Explicit next-hop addresses in" | agrees | No change to next-hop rewriting. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | No change to forwarded routes. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "Every automatic filter-chain member Ze inserts" | agrees | No new export step. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "Ze always starts. The configuration of one service never makes" | agrees | A refresh failure keeps the last accepted data and reports the source failure. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "is superseded for the start: ze starts, that feature stays off" | agrees | No optional service acquires a kernel-only configuration. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "The essential services, which are the interfaces, the firewall, the FIB" | agrees | Invalid firewall rules fail the start. Waiting for a missing input follows the remote-group cold-start rule. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "ze keeps only the management plane running" | agrees | No plugin mandatory default changes. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "reaches the peers without the reactor lock" | agrees | No change to peer iteration. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "An incomplete BGP peer definition, an undecodable peer family" | agrees | No peer definition is changed. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "An accepted configuration commit retries every BGP neighbour" | agrees | No BGP retry behavior changes. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "This was chosen over comma text such as the port leaves use" | agrees | Group references remain members of the shared leaf-list. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "Table-0 MPLS ingress pushes flow through" | agrees | No MPLS changes. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "may name them with no definition" | agrees | The owner registers its source. No source-specific lookup is added to the config engine. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "A BGP prefix-list entry may name an address group" | agrees | No change to prefix bounds. A prefix-list cannot follow this live source. |
| `docs/architecture/firewall/firewall-domain-group.md` | Design decisions | shared policy and firewall contracts | "Replace `firewall domain-group` with an address group" | agrees | The DNS source belongs to the policy group owner. No table-local DNS definition is introduced. |

## Data Flow

1. Block implementation on a shared validator contract. The hub publishes
   one immutable snapshot of mode, trust-anchor set digest and validation
   settings, with a stable revision derived from those values and a separate
   monotonic activation number. It supplies the candidate snapshot to owner
   and firewall during verify and the effective snapshot at start and apply
   via the same configuration delivery in process and forked. Both subscribe
   to policy-only changes, including anchor rollover without a config edit.
   On missing delivery fail the operation. Never guess the active mode.
2. Pin each query and resolver cache entry to that snapshot. Both direct
   and SDK resolution return the verdict, revision and activation together
   with records, TTL and status from the same lookup. Check these against
   the pending request and active view before admitting the reply and again
   before publication. Discard late replies, including across rollback.
   With validation enabled, refuse a legacy reply lacking evidence.
   The shared validator prerequisite owns the hub, SDK and RPC changes.
3. Off preserves upstream behavior. In permissive mode a bogus result
   warns and returns a non-authoritative failure to the owner. Strict mode
   returns an error. Neither can erase or supply membership. Pending C-1,
   handle indeterminate results as failures when checking is enabled.
   Accept secure and proven unsigned data. A validated negative response
   or a legitimate negative from an unsigned zone counts as recorded empty
   under the remote completeness rule. Apply inversion only after admission. A complete empty union still matches nobody, including under `invert yes`. Timeout, missing evidence and
   validation failure never count as a negative. On failure retain only
   previously accepted data under the same revision, report and retry.
4. Include the revision in each stored name/family answer, dataset pointer
   and candidate DNS source identity alongside the sorted names. Check it
   at verify, start, every notice and restore, even if the bytes are
   unchanged. Treat a missing revision as unchecked and reusable only when
   off. Stage a changed policy and fresh answers under separate keys before
   activation. A preliminary update against that candidate can populate
   them. Verify performs no network I/O. Refuse a live switch without
   matching enforceable inputs, keeping the old policy and tables active.
   At cold start hold affected tables back under the remote missing-data
   rule. Refuse a restore lacking consistent staged inputs.
5. Serialize activation, including automatic rollover, with the remote
   restore barrier. Switch the resolver snapshot, pointers and dependent
   firewall view together. On failure restore the pinned previous snapshot,
   pointers and rules under a fresh activation number. An invalidated
   trust anchor cannot be reused after revocation. If the previous policy
   is no longer valid, withdraw affected tables, report the missing input
   and retry under the new revision. Never relabel unchecked data.

### Changed-Wire Census

**Search evidence:** Searched `internal/component/resolve/dns` for
`dnssecDecision` and the domain plugin for `resolveAtEpoch`. The former
uses the response code and the latter already handles resolution errors.
The existing resolver binding and RPC carriers above expose no validation revision. Their extension is a prerequisite.

| Wire | Role (writer / reader) | Carrier | Source evidence | Migration or preservation disposition |
|---|---|---|---|---|
| Effective validation snapshot | writer | hub resolver binding and config delivery | AC-27 | Deliver candidate and active revision plus activation to both consumers. |
| Effective validation snapshot | reader | address-group owner and firewall on verify, start, restore and policy change | AC-27 | Enforce the candidate identity even without a group diff. |
| DNS answer evidence | writer | shared resolver and `opResolveDNS` | AC-27 | Return evidence pinned to the same lookup. |
| DNS answer evidence | reader | direct lookup and SDK `ResolveDNS` in the group owner | AC-27 | Missing evidence fails when enabled. |
| Answer validation revision | writer | Resolver cache and address-group owner snapshot | AC-27 | Persist the active policy identity with accepted data. |
| Answer validation revision | reader | Refresh, restart and restore paths | AC-27 | Missing revision is unchecked. Require fresh validation when selected. |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|---|---|---|---|
| Two controlled NOERROR answers with different signature validity | → | shared validator, resolver error, owner refresh | `test/plugin/address-group-dnssec-membership.ci` |

## TDD Test Plan

- `TestDNSMembershipVerdict` checks secure, unsigned and bogus outcomes for
  A and AAAA, both AD values and validation off. Keep the upstream response
  code identical for the valid and invalid signatures.
- `TestMembershipValidationRevision` checks a restored unchecked snapshot
  after enabling validation, policy-only reload, rollover, revocation,
  late replies, failed activation and rollback. Test both transports,
  all modes, absent metadata, authenticated negative and missing results,
  unchanged bytes under new settings, and a cold start with stale data.
- The functional test verifies the addresses actually selected in two
  tables, including a bogus refresh after an accepted one. Assert that the
  invalid answer would change the match with validation off. Check retry,
  diagnostics and the missing-input path without previous data.

## Subsystems changed
- `internal/component/resolve/dns` - gate delivery on the shared verdict.
- `internal/plugins/addressgroup` - protect the DNS membership path after migration.

## Design presentation

### What changes

The local verdict protects DNS-fed policy groups when validation is enabled.
The setting stays off by default.

### Before and after

1. Today an upstream NOERROR can supply an invalid signed answer. With
   `system { dns { dnssec-validation strict; } }`, a bogus refresh for
   `@partners` retains its previous accepted addresses.
2. A proven unsigned zone still supplies addresses. Changing validation
   policy requires checking old cached data before reuse.

### Alternatives set aside

Trusting the upstream response code cannot distinguish the two NOERROR
answers. A private firewall validator would duplicate the resolver.

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|---|---|---|
| C-1 | Trust anchors and indeterminate answers | Adopt the shared validator's trust policy and refuse unproven data for membership when checking is enabled, or allow indeterminate answers with a warning | open with the shared validator design |

## Implementation Steps

After the DNS pause is lifted and the validator contract is approved,
wire the controlled answers, integrate the shared decision, then exercise
refresh, restore and restart. Keep the release claim limited to upstream
trust until the local proof passes.

## Checklist

- [ ] Run scoped resolver and address-group tests and the controlled NOERROR test.
- [ ] Update `docs/guide/firewall.md` and `docs/architecture/resolve.md` with the opt-in behavior and failure report.

## Implementation Ownership

| Scope | Current owner |
|---|---|
| Owner decision on zone-transfer applicability, WP-4/AC-11..14 if selected, aggregate enrollment AC-23..25; no permission to start. | `plan/proposals/spec-fixit-dns-rfc1035-conformance.md` |
| WP-DNSSEC / AC-27 only; trust-anchor policy remains open, unsigned behavior is settled. | `plan/post-release/features/spec-firewall-dnssec-membership-validation.md` |
| Existing-behavior AC-1..10 excluding void5/7, AC-15..22, published claims AC-26, weak proof AC-28. | `plan/post-release/features/spec-dns-existing-support-proof.md` |

## Files to Modify

- `internal/component/resolve/dns/resolver.go` - the resolver boundary for locally validating signed answers consumed by the firewall DNS source.
- `internal/plugins/addressgroup/` - the migrated DNS-source result boundary that admits membership or retains the last good answer on source failure.

These are conditional ownership paths for WP-DNSSEC / AC-27 only, if the
owner reopens DNS work and resolves applicability, and trust-anchor policy. Status remains blocked; this list neither authorizes
implementation nor claims those design decisions or validation are complete.
DNS server transport, zone transfer and RFC 1035 enrollment files belong to
the other owners, not this repair.

## Work Not Done

| Scope | Current owner |
|---|---|
| Owner decision on zone-transfer applicability, WP-4/AC-11..14 if selected, aggregate enrollment AC-23..25; no permission to start. | `plan/proposals/spec-fixit-dns-rfc1035-conformance.md` |
| Existing-behavior AC-1..10 excluding void5/7, AC-15..22, published claims AC-26, weak proof AC-28. | `plan/post-release/features/spec-dns-existing-support-proof.md` |

## Provenance and retained evidence

Split from `plan/proposals/spec-fixit-dns-rfc1035-conformance.md` during the approved release-organization migration. The complete original planning record, requirements, decisions, risks, implementation narrative and evidence are retained under Historical planning record in `plan/proposals/spec-fixit-dns-rfc1035-conformance.md`. This child claims no new test result or completion. Moved from `plan/release/fixes/` to `plan/post-release/features/` on 2026-10-26 by owner decision.
