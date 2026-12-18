# Spec: Composite Source-Destination Pair Groups and Externally-Managed Bypass Sets

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin \| config |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | New post-release capability (Child 3 of `spec-tproxy-intercept-0-umbrella.md`) adding concatenated `(source, destination)` interval sets (`ipv4_addr . ipv4_addr` / IPv6) and externally-populated bypass sets without breaking Ze's `policy` address-group architecture or atomic in-place firewall reloads |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Updated | 2026-12-18 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Transparent-proxy firewall deployments often need two set patterns beyond Ze's current single-key `policy address-group` sets:

1. **Concatenated source-destination interval pairs:** `set bypass_pairs { type ipv4_addr . ipv4_addr; flags interval; }` matched in one lookup via `ip saddr . ip daddr @bypass_pairs counter accept`, so operators can bypass interception for specific `(source CIDR, destination CIDR)` pairs (for example a specific client subnet talking to a specific destination subnet) without writing a separate firewall term per pair.
2. **Externally-managed bypass sets:** Optional source, destination, or pair sets that a third-party control plane populates out-of-band. On config reload, Ze creates each set empty ONLY if absent and NEVER flushes or repopulates its elements.

Two standing Ze design rulings directly govern how these fit into Ze:

- **`plan/records/ruling-policy-address-group-everywhere.md` (2026-12-11):** Every operator-named address/value list lives under the top-level `policy` root (NOT under table-local `firewall table <t> set <name>`, which `spec-address-group-consumers-1-forwarding` (closed) removed). Composite `(source, destination)` pair sets must therefore live under `policy` (e.g. `policy address-pair-group <name>`), referenced from firewall match terms via a dedicated `source-destination-group` leaf with `ze:reference`.
- **In-place atomic reload (`docs/architecture/firewall/table-ownership-and-shutdown-flush.md`, Decision of 2026-12-14, implemented in closed `spec-firewall-dynamic-address-group`):** Unrelated firewall reloads update chains, rules, and non-dynamic sets **in place inside one atomic netlink batch** (never via `DelTable`), preserving live kernel sets across reloads. Externally-managed sets extend that exact in-place preservation mechanism — or, alternatively, Ze can own the dynamic set and expose a runtime RPC/API so the external system mutates Ze instead of writing directly to nftables (recorded in Choices for Thomas).

In addition, Linux requires `CONFIG_NFT_SET_PIPAPO=y` to back concatenated interval sets (`flags interval` on `ipv4_addr . ipv4_addr` or `ipv6_addr . ipv6_addr`), which is currently absent from `deploy/kernel/runtime/kernel.config`.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - Platform registration and component ownership boundaries
  → Decision: Operator-named address groups belong to `internal/component/policy`; firewall lowers referenced groups into nftables sets in `internal/plugins/firewall/nft`.
- [ ] `plan/records/ruling-policy-address-group-everywhere.md` - Standing ruling on `policy` ownership of named address groups
  → Constraint: Do NOT introduce table-local `firewall table <t> set` definitions; define pair groups under `policy` and reference them from `firewall`.
- [ ] `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` - In-place atomic reload and live-set preservation
  → Decision: Unrelated reloads update rules/chains/static sets in place without deleting the table, preserving live sets.
  → Constraint: Externally-managed sets must never be flushed, deleted, or overwritten by a firewall reload while still referenced.
- [ ] `docs/architecture/firewall/fw-6-firewall-vpp.md` - VPP firewall verifier boundary
  → Constraint: VPP verifier explicitly refuses composite pair-group matches and externally-managed sets until VPP implements them.
- [ ] `docs/architecture/config/yang-config-design.md` - `ze:reference` sources and `policy` root conventions
- [ ] `docs/architecture/doctor-and-health-checks.md` - Runtime capability probes and doctor code registration
- [ ] `features/policy-address-group.md` - Current `policy address-group` conventions (bare host normalization, host-bits refusal with repair command, empty placeholder semantics)

**Key insights:**
- Vendored `github.com/google/nftables` v0.3.0 (`vendor/github.com/google/nftables/set.go`) already implements `ConcatSetType(types ...SetDatatype)`, `Set.Concatenation`, `Set.Interval`, and `SetElement.KeyEnd` for concatenated interval elements (`(srcStart||dstStart) .. (srcEnd||dstEnd)`).
- Linux kernel nftables uses the PIPAPO set backend (`CONFIG_NFT_SET_PIPAPO=y`) for concatenated interval sets. Without it, `NFT_MSG_NEWSET` with `NFT_SET_CONCAT | NFT_SET_INTERVAL` fails with `EOPNOTSUPP`.
- For IPv4 pair concatenation, each rule match loads `ip saddr` into register 1 (4 bytes) and `ip daddr` into register 2 (4 bytes), preceded by `meta nfproto ipv4` in `family inet`, followed by `expr.Lookup{SourceRegister: 1, SetName: ..., SetID: ...}`. IPv6 uses 16 + 16 bytes across contiguous registers with `meta nfproto ipv6`.
- For externally-managed sets, in-place reload (`applyTableInPlace`) guarantees Ze does NOT run `DelTable` during reload, so an nftables set whose elements Ze does not manage survives reloads atomically — provided Ze creates it only when absent (`GetSets` check) and emits no `FlushSet` or `SetAddElements` for it.
- Just like `policy address-group`, prefixes with host bits set in `address-pair-group` entries must be refused with the exact canonical replacement command, and bare hosts normalize to `/32` or `/128`.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/policy/README.md` - Confirms `policy` owns `address-group` validation and reference sources.
- [ ] `features/policy-address-group.md` - Documents current `policy address-group` normalization and validation rules.
- [ ] `internal/component/firewall/model.go` - Supports single-field `MatchSet` (`SetIPv4`, `SetIPv6`, ports, marks) with single-key `FlagsInterval` sets only; no composite `src . dst` key type and no `External` set preservation mode.
- [ ] `internal/component/firewall/validate.go` - Validates set types against match fields (`validateSetFieldMatch`); has no pair-set type or pair match field.
- [ ] `internal/plugins/firewall/nft/lower_linux.go` - Lowers single-register `expr.Lookup` against single-key sets.
- [ ] `internal/plugins/firewall/nft/backend_linux.go` - Commits nftables tables and sets via `google/nftables` (including `applyTableInPlace` for dynamic sets).
- [ ] `vendor/github.com/google/nftables/set.go` - Provides `ConcatSetType`, `Set.Concatenation`, `Set.Interval`, `SetElement.KeyEnd`.
- [ ] `internal/component/firewall/policy_group.go` - Consumes `policy address-group` definitions in firewall tables.
- [ ] `deploy/kernel/runtime/kernel.config` - Currently lacks `CONFIG_NFT_SET_PIPAPO=y`.

**Behavior to preserve:**
- All existing single-key `policy address-group` definitions, IPv4/IPv6 interval coalescing, host-projection behavior, and firewall set lookups remain unchanged.
- Existing dynamic address groups keep their exact persistence and in-place reload contract.

**Behavior to change:**
- Add composite `(source, destination)` interval pair groups under `policy` and matching support in `firewall` (`source-destination-group`).
- Add externally-managed set support (or Ze runtime set-mutation API, per Thomas's choice C-2) extending in-place atomic reload.
- Enable `CONFIG_NFT_SET_PIPAPO=y` in `deploy/kernel/runtime/kernel.config` and add a `kernelcap` probe + doctor code.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| `policy address-group` | `internal/component/policy`, `plan/records/ruling-policy-address-group-everywhere.md` | Owns operator-named IPv4/IPv6 address/prefix lists referenced via `ze:reference` | Extends: adds `policy address-pair-group` beside `address-group` under the same `policy` root and `ze:reference` pattern |
| Firewall dynamic/live set in-place reload | `internal/plugins/firewall/nft/backend_linux.go` (`applyTableInPlace`), `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Updates chains, rules, and static sets in place inside one atomic netlink batch without deleting live sets | Extends: preserves externally-managed sets across reloads using the same in-place batch path |
| `google/nftables` concatenated interval sets | `vendor/github.com/google/nftables/set.go` (`ConcatSetType`, `Set.Concatenation`, `SetElement.KeyEnd`) | Serializes `NFT_SET_CONCAT \| NFT_SET_INTERVAL` sets and concatenated range elements | Uses directly in `internal/plugins/firewall/nft` |
| Firewall kernel capability probing | `internal/plugins/firewall/nft/kernelcap_linux.go` | Probes netfilter kernel features and registers doctor diagnostics | Extends: adds PIPAPO concatenated-interval set probe and doctor code |
| VPP firewall verifier | `internal/plugins/firewall/vpp/verify.go` | Refuses unsupported firewall matches on VPP | Extends: refuses pair-group and external-set matches on VPP with operator fixes |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `plan/records/ruling-policy-address-group-everywhere.md` | Decision | `internal/component/policy` | "Every operator-named address list lives under policy, not table-local firewall sets" | agrees | Places `(source, destination)` pair groups under `policy` and references them from `firewall` |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/firewall/nft` | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads via in-place chain and rule updates" | agrees | Preserves externally-managed sets through the same in-place atomic reload path |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/firewall/vpp` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | Refuses pair-group and externally-managed set matches in `internal/plugins/firewall/vpp/verify.go` |
| `docs/architecture/doctor-and-health-checks.md` | Kernel capabilities: one enrolment, three callers | `internal/plugins/firewall/nft` | "Every runtime kernel dependency registers a doctor check and diagnostic code with a fix" | agrees | Registers `doctor-firewall-concat-interval-unsupported` for missing `nft_set_pipapo` |

## Data Flow (MANDATORY)

### Entry Point
- **Composite pair groups:** `policy { address-pair-group <name> { family ipv4|ipv6; entry <id> { source <cidr>; destination <cidr>; } } }` referenced in firewall terms via `match { source-destination-group <name>; }` (exact naming confirmed in Choices for Thomas).
- **Externally-managed sets (Option A — drop-in nftables compatibility):** A `managed external` (with optional `kernel-name <name>`) attribute on a `policy address-group` / `policy address-pair-group` declaration (marking the set as externally populated with zero static elements permitted in config) so a firewall term matches it with the exact same `source-address @<name>` / `destination-address @<name>` / `source-destination-group <name>` syntax, while Linux nftables creates the named set empty only if absent and preserves its elements across every reload. (Option B — Ze-owned dynamic set mutated via Ze runtime RPC — is captured in Choices for Thomas.)

### Transformation Path
1. `internal/component/policy` parses and validates `address-pair-group` entries: every entry's `source` and `destination` prefixes must match the declared family (`ipv4` or `ipv6`), bare hosts normalize to `/32` or `/128`, prefixes with host bits set are refused with the canonical fix, and if `managed external` is set, inline `entry`/`cidr` elements are refused so ownership is never split between config and an external writer.
2. `policy` registers a `ze:reference` source (`policy-address-pair-group`) so editor completion and commit validation resolve group names cleanly and refuse deleting a referenced group.
3. `internal/component/firewall` resolves referenced pair groups (and external-set declarations) into typed `Set` and `MatchSetPair` model objects:
   - `SetIPv4Pair` (`ipv4_addr . ipv4_addr`, `FlagsInterval: true`) and `SetIPv6Pair` (`ipv6_addr . ipv6_addr`, `FlagsInterval: true`).
   - `SetOwnership`: `Owned` (Ze reconciles elements on every reload) vs `External` (Ze creates empty if absent, never flushes or writes elements, never fails reload if externally populated).
4. `internal/component/firewall/validate.go` verifies family consistency (`SetIPv4Pair` in `family ip` or `family inet`; `SetIPv6Pair` in `family ip6` or `family inet`), refuses `External` sets with inline static elements, and verifies all referenced group names exist.
5. `internal/plugins/firewall/nft/lower_linux.go` and `backend_linux.go`:
   - Creates concatenated interval sets using `nftables.ConcatSetType(nftables.TypeIPAddr, nftables.TypeIPAddr)` (or `TypeIP6Addr`), `Concatenation: true`, `Interval: true`.
   - For `Owned` pair sets, encodes each `(srcCIDR, dstCIDR)` pair as `SetElement{Key: concat(srcStart, dstStart), KeyEnd: concat(srcEnd, dstEnd)}` (big-endian start/end byte slices, handling `0.0.0.0/0` / `::/0` cleanly without overflow).
   - For `External` sets, queries existing sets in the table via `GetSets`: if absent, adds `AddSet` with empty elements in the atomic batch; if already present with matching key type/flags, emits neither `DelSet` nor `FlushSet` nor `SetAddElements` (if already present with an incompatible key type/flags, refuses the reload with an `opererr` naming the mismatch).
   - Lowers `MatchSetPair` by emitting `meta nfproto ipv4` (or `ipv6`) when inside `family inet`, loading `ip saddr` into Reg 1 and `ip daddr` into Reg 2 (for IPv4: 4+4 bytes; for IPv6: 16 bytes + 16 bytes across contiguous 32-bit registers — verified against kernel nftables register numbering), and emitting `expr.Lookup{SourceRegister: 1, SetName: ...}`.
6. On VPP (`internal/plugins/firewall/vpp/verify.go`): refuses `MatchSetPair` and `External` sets with an `opererr` message and fix.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `internal/component/policy` ↔ `internal/component/firewall` | `ze:reference` source + config projection / `ConfigReads` | No |
| `internal/component/firewall` ↔ `internal/plugins/firewall/nft` | Abstract `Set` (`SetIPv4Pair`/`SetIPv6Pair`, `Ownership`) and `MatchSetPair` | No |
| `internal/plugins/firewall/nft` ↔ Linux kernel netfilter | Netlink `NFT_MSG_NEWSET` (PIPAPO), `NFT_MSG_NEWSETELEM`, `NFT_MSG_NEWRULE` | No |

### Changed-Wire Census

**Search evidence:** Searched `internal/component/policy/`, `internal/component/firewall/`, `internal/plugins/firewall/nft/`, and `vendor/github.com/google/nftables/set.go` for `ConcatSetType`, `Concatenation`, `KeyEnd`, `address-group`, and `FlushSet`. Positive controls: `policy/yang/ze-policy-conf.yang` (`list address-group`) and `internal/plugins/firewall/nft/backend_linux.go` (set programming). No BGP or plugin IPC wire changes; changes are additive YANG nodes and standard Linux netfilter netlink concatenated-interval set messages.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Linux netlink `NFT_MSG_NEWSET` / `NFT_MSG_NEWSETELEM` (concat interval) | writer | `internal/plugins/firewall/nft/backend_linux.go`, `lower_linux.go` via `vendor/github.com/google/nftables/set.go` (`ConcatSetType`, `KeyEnd`) | `google/nftables` v0.3.0 already implements concat interval set marshaling | Add pair-set lowering and external-set existence-only path; single-key sets unchanged |
| Linux netlink `NFT_MSG_NEWSET` / `NFT_MSG_NEWSETELEM` (concat interval) | reader | Linux kernel `net/netfilter/nft_set_pipapo.c` (outside repo) | Enabled via `CONFIG_NFT_SET_PIPAPO=y` | Preserved; enabled in `deploy/kernel/runtime/kernel.config` |
| External bypass set in Linux nftables (Option A) | writer | Third-party bypass manager writing elements into externally-managed nftables sets (outside repo) | External netlink set writer | Preserved without flush across Ze reloads (or replaced by Ze runtime RPC if Thomas picks Option B) |
| External bypass set in Linux nftables (Option A) | reader | `internal/plugins/firewall/nft/backend_linux.go` (`GetSets`, `applyTableInPlace`) and Linux kernel `nf_tables` `expr.Lookup` | `GetSets` inspects metadata; kernel matches packets against externally-populated elements | Inspects type/flags on reload without flushing elements |

### Integration Points
- `internal/component/policy` - Add `address-pair-group` YANG list, validation, and `ze:reference` source; add optional `managed external` declaration (if Option A is chosen).
- `internal/component/firewall` - Add `SetIPv4Pair`/`SetIPv6Pair`, `SetOwnership`, `MatchSetPair`, and validation.
- `internal/plugins/firewall/nft` - Implement PIPAPO concatenated-interval set creation/element encoding, `MatchSetPair` register loading + lookup, external-set create-if-absent/preserve-on-reload logic, and `kernelcap` PIPAPO probe + doctor code.
- `internal/plugins/firewall/vpp` - Refuse pair groups and external sets explicitly.
- `deploy/kernel/runtime/kernel.config` - Enable `CONFIG_NFT_SET_PIPAPO=y`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | `policy` owns group definition -> `firewall` validates -> `nft` lowers to PIPAPO sets |
| No unintended coupling (components stay isolated) | Yes | Uses `policy` `ze:reference` and `ConfigReads` just like `address-group`; no circular imports |
| No duplicated functionality (extends existing, does not recreate) | Yes | Extends `policy` address groups and `applyTableInPlace` atomic reload |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Control-plane compilation only |
| Registration over hardcoding, outbound | Yes | Registers `ze:reference` source and doctor code from owning packages |
| Registration over hardcoding, inbound | Yes | No core parser learns pair-group names |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | `applyTableInPlace` in `internal/plugins/firewall/nft/backend_linux.go` generalizes cleanly to preserve externally-managed sets across unrelated reloads without issuing `DelTable`. | `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` and `internal/plugins/firewall/nft/backend_linux.go` | A reload touching another rule would flush externally-managed bypass sets | Netns test populating an external set via `nftables`, committing an unrelated firewall edit, and asserting the external elements remain intact | unvalidated |
| A-2 | Vendored `google/nftables` v0.3.0 encodes `SetElement{Key, KeyEnd}` with `NFT_SET_CONCAT \| NFT_SET_INTERVAL` in the exact byte layout Linux `nft_set_pipapo` expects for both IPv4 (`8` bytes) and IPv6 (`32` bytes), including `0.0.0.0/0` and `::/0`. | `vendor/github.com/google/nftables/set.go` (`ConcatSetType`, `KeyEnd`) | Kernel rejects `SetAddElements` with `EINVAL` or matches wrong prefixes | Netns integration test creating IPv4 and IPv6 concatenated interval sets and matching packets against them | unvalidated |
| A-3 | IPv6 `ip6 saddr . ip6 daddr` lookup fits in nftables registers (`NFT_REG32_00..NFT_REG32_07`, 32 bytes total) using `google/nftables` register constants. | Linux nftables register ABI (16 x 32-bit registers) | Register overlap corrupts IPv6 destination address bytes | Unit test asserting register indices + real IPv6 netns packet-match test | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Kernel lacks `CONFIG_NFT_SET_PIPAPO` | `NFT_MSG_NEWSET` returns `EOPNOTSUPP` | Enable `CONFIG_NFT_SET_PIPAPO=y` in `deploy/kernel/runtime/kernel.config` and probe in `kernelcap_linux.go` with `doctor-firewall-concat-interval-unsupported` |
| R-2 | Third-party system pre-creates an externally-managed set with a mismatched key type or missing `flags interval` | Rule referencing the set fails at kernel commit | Inspect existing set metadata via `GetSets` during verify/apply and fail with a clear `opererr` naming the actual vs expected set type/flags |
| R-3 | Shutdown flush deletes an externally-managed set while the third-party manager is still running | External writer gets `ENOENT` while Ze is stopped or restarting | Document and decide shutdown behavior explicitly (leave externally-owned sets untouched or flush only Ze-owned sets; confirm in C-2) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Pair-bypass rules fail to match (causing bypassed traffic to be intercepted) or a firewall reload flushes externally-managed bypass elements. Existing single-key `address-group` sets are unaffected. |
| How is it reverted? | Single commit revert removes `address-pair-group`, `MatchSetPair`, external-set mode, and `CONFIG_NFT_SET_PIPAPO=y`. |
| Who else touches this path? | `internal/component/policy`, `internal/component/firewall`, `internal/plugins/firewall/nft`, and `internal/plugins/firewall/vpp`. |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `policy address-pair-group` + firewall `source-destination-group` in config | → | `policy` parser → `firewall.ParseTables` → `nft` PIPAPO set + concat `expr.Lookup` | `TestFirewallAddressPairGroupConfigToNetlink` |
| Externally-managed bypass group + unrelated firewall reload | → | `nft` create-if-absent + in-place reload preserving kernel set elements | `TestFirewallExternalSetSurvivesReload` |
| `ze doctor` on host missing `nft_set_pipapo` | → | `nft.checkKernelConcatInterval` | `TestFirewallDoctorReportsMissingPIPAPO` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Config defines `policy address-pair-group bypass-pairs` with IPv4 `(source CIDR, destination CIDR)` entries (e.g. `192.0.2.0/24` -> `198.51.100.0/24`) and a firewall term matching `source-destination-group bypass-pairs` with `accept`. | Config validates, creates a Linux nftables `ipv4_addr . ipv4_addr` `flags interval` set with all pairs, and lowers `ip saddr . ip daddr @...` lookup; matching traffic hits the accept counter and non-matching `(src, dst)` pairs fall through. | None — both hit and miss cases verified in netns. |
| AC-2 | Same as AC-1 for IPv6 (`ipv6_addr . ipv6_addr`, `flags interval`) inside a `family inet` and `family ip6` table. | IPv6 pair set commits cleanly with `meta nfproto ipv6` guard in `inet` and matches exact `(src6, dst6)` pairs without corrupting register slices. | None — IPv6 register layout verified by unit and netns tests. |
| AC-3 | Config declares an externally-managed source, destination, or pair set (Option A) and a third-party writer inserts elements into that kernel nftables set. | On initial start, Ze creates the set empty if absent; on subsequent firewall reloads (adding/removing/editing rules in the same table), Ze leaves every externally-populated element intact with zero flush/recreation gap. | None — element survival verified directly via `GetSetElements` before and after reload. |
| AC-4 | Invalid inputs: mixed IPv4/IPv6 in one pair entry, prefix with host bits set, referencing an unknown pair group, attaching static elements to an external set, or configuring pair groups / external sets under VPP. | Commit fails at Verify with an `opererr` naming the offending group/term and exact fix; live ruleset is untouched. | None — all invalid cases fail closed. |
| AC-5 | Appliance kernel config `deploy/kernel/runtime/kernel.config` checked for PIPAPO support, and `ze doctor` run when `nft_set_pipapo` is unavailable. | `kernel.config` enables `CONFIG_NFT_SET_PIPAPO=y`; missing kernel support reports `doctor-firewall-concat-interval-unsupported` with a fix. | None. |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Configures `policy address-pair-group` bypass entries and attaches them to a prerouting intercept chain | `policy` -> `firewall` -> `nft` PIPAPO set + concat lookup -> packet bypasses TPROXY | `test/plugin/firewall-pair-and-external-sets.ci` |
| 2 | Configures externally-managed bypass sets populated by an external daemon, then edits and commits an intercept rule in Ze | In-place atomic reload updates rules without touching externally-populated bypass elements | `TestFirewallExternalSetSurvivesReload` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestParseAndValidateAddressPairGroup` | Valid IPv4/IPv6 pair groups, bare-host normalization, host-bits refusal, family mismatch rejection, external-with-inline-elements rejection | |
| `TestEncodeConcatIntervalPairElements` | Exact big-endian `(srcStart||dstStart)..(srcEnd||dstEnd)` encoding for IPv4, IPv6, host `/32`/`/128`, and `0.0.0.0/0` / `::/0` | |
| `TestLowerMatchSetPairRegisters` | Verifies `meta nfproto` guard (in `inet`), payload loads into contiguous registers, and `expr.Lookup` | |
| `TestFirewallVPPRefusesPairAndExternalSets` | VPP verifier rejects pair-group and external-set terms | |
| `TestFirewallDoctorReportsMissingPIPAPO` | Doctor check and diagnostic code registration | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| IPv4 prefix length in pair | `0..32` | `0`, `32` | N/A | `33` |
| IPv6 prefix length in pair | `0..128` | `0`, `128` | N/A | `129` |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `firewall-pair-and-external-sets` | `test/plugin/firewall-pair-and-external-sets.ci` | Commits IPv4/IPv6 `address-pair-group` and external bypass sets, checks `show firewall ruleset`, verifies validation refusals | |
| `TestFirewallPairAndExternalSetsNetns` | `internal/plugins/firewall/nft/pair_set_linux_test.go` | Real Linux netns proof of PIPAPO concatenated interval matching and external set preservation across unrelated reloads | |

### Interop Tests (Scope: protocol)
N-A — local Linux netfilter set datapath feature.

## Subsystems changed
- `internal/component/policy` - Add `address-pair-group` YANG list, validation, and `ze:reference` source (plus optional `managed external` metadata if Option A is chosen)
- `internal/component/firewall` - Add `SetIPv4Pair`/`SetIPv6Pair`, `SetOwnership`, `MatchSetPair`, parser, and validator
- `internal/plugins/firewall` - Implement PIPAPO set lowering, concat `expr.Lookup`, external-set create-if-absent + preserve-on-reload (`nft/`), `kernelcap` PIPAPO probe + doctor code (`nft/`), and VPP verifier refusal (`vpp/`)
- `deploy/kernel` - Enable `CONFIG_NFT_SET_PIPAPO=y` in `runtime/kernel.config`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/component/policy/yang/ze-policy-conf.yang` (`address-pair-group`) and `internal/component/firewall/yang/ze-firewall-conf.yang` (`source-destination-group`) |
| YANG validation constraints | Yes | `zt:prefix-ipv4` / `zt:prefix-ipv6` / `zt:prefix`, `enumeration` for family |
| YANG custom validators | Yes | `ze:reference` source `policy-address-pair-group` and cross-leaf family / host-bits / external-element checks |
| CLI commands/flags | No | Configured via config editor; displayed via existing `show firewall ruleset` (unless Option B runtime RPC is chosen in C-2) |
| CLI grammar (keyword before value) | N-A | No new CLI verb under Option A (applies if Option B adds `request policy address-group` RPC) |
| Editor autocomplete | Yes | `ze:reference` provides live completion of configured `address-pair-group` names |
| Functional test for new RPC/API | Yes | `test/plugin/firewall-pair-and-external-sets.ci` |
| Pipe completeness | N-A | Uses existing `show firewall ruleset` handler |
| Env var registration | N-A | No `environment/` leaf added |
| Doctor check for runtime dependencies | Yes | `internal/plugins/firewall/nft/kernelcap_linux.go` probes PIPAPO concat-interval set support |
| Doctor code per problem class | Yes | `doctor-firewall-concat-interval-unsupported` |
| Prometheus counters/metrics | No | Existing per-term nftables counters cover pair-group and external-set terms |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not a BGP feature |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/policy-address-group.md` and firewall maturity record |
| 2 | Config syntax changed? | Yes | `docs/guide/firewall.md`, `docs/guide/configuration.md` |
| 3 | CLI command added/changed? | No | None under Option A (`Yes` if Option B adds runtime set-mutation commands) |
| 4 | API/RPC added/changed? | No | None under Option A (`Yes` if Option B adds runtime set-mutation RPCs) |
| 5 | Plugin added/changed? | No | Existing `policy` and `firewall` plugins extended |
| 6 | Has a user guide page? | Yes | `docs/guide/firewall.md` |
| 7 | Wire format changed? | No | Standard Linux netfilter netlink ABI only |
| 8 | Plugin SDK/protocol changed? | No | No SDK change |
| 9 | RFC behavior implemented, changed, or newly proven? | N-A | Not an RFC protocol feature |
| 10 | Test infrastructure changed? | No | Uses existing `.ci` and netns harnesses |
| 11 | Affects daemon comparison? | No | Unaffected |
| 12 | Internal architecture changed? | Yes | `docs/architecture/firewall/README.md`, `docs/architecture/firewall/table-ownership-and-shutdown-flush.md`, `docs/architecture/firewall/fw-6-firewall-vpp.md` |
| 13 | Route metadata keys added/changed? | N-A | Not a route feature |
| 14 | Prometheus counters added/changed? | No | No new metrics |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | No new plugin registered |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Run `./le spec citation anchors` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Update `docs/guide/firewall.md` examples for `address-pair-group` and externally-managed sets |

## Design presentation

### What changes

Operators can define `(source CIDR, destination CIDR)` interval pair groups under `policy` and match them in one nftables PIPAPO lookup inside `firewall`, plus declare externally-managed bypass sets that Ze creates empty if absent and preserves across firewall reloads without flushing their elements.

### Before and after

1. **Matching `(source, destination)` bypass pairs:** Before, Ze had only single-key `policy address-group` sets, forcing operators to expand N pairs into N separate firewall terms. After, `policy address-pair-group bypass-pairs` lowers to one `ipv4_addr . ipv4_addr` `flags interval` PIPAPO set matched in a single `source-destination-group bypass-pairs` term.
2. **Third-party externally-managed bypass sets:** Before, Ze owned every nftables set's elements and flushed/recreated static sets on reload. After, externally-managed sets are created empty if absent and left untouched across reloads using Ze's atomic in-place reload path (`applyTableInPlace`).

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Add table-local `firewall table <t> set <name>` | Directly violates standing ruling `plan/records/ruling-policy-address-group-everywhere.md` |
| Expand `(source, destination)` pairs into N separate firewall rules | Breaks `O(1)` set lookup scaling, prevents dynamic external updates of pair bypasses, and bloats ruleset display/counters |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | YANG name for composite `(source, destination)` groups under `policy` | (a) Recommended: `policy address-pair-group <name>` (cleanly separated from single-address `address-group` consumers like BGP/ACLs); (b) `pair` entries inside `policy address-group` | |
| C-2 | Integration model for third-party externally-managed bypass sets | (a) `external` nftables sets (create empty if absent, never flush on reload, third party keeps writing directly to nftables); (b) Ze-owned dynamic set mutated through Ze's REST/gRPC/CLI API instead of direct nftables writes (cleaner on gokrazy appliance where third-party processes should talk to Ze API rather than raw netlink); (c) Support both (a) for migration and (b) as the recommended steady state | |
| C-3 | Kernel nftables set naming for `external` sets (if Option A is kept) | (a) Recommended: explicit `kernel-name <name>` leaf with table-scoped uniqueness validation; (b) derive kernel set name directly from the `policy` group name | |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- add `address-pair-group` YANG, `ze:reference` source, firewall `MatchSetPair` / `SetOwnership` stubs, and failing wiring tests
   - Tests: `TestFirewallAddressPairGroupConfigToNetlink`, `TestFirewallExternalSetSurvivesReload`, `TestFirewallDoctorReportsMissingPIPAPO`
   - Verify: tests compile and fail because lowering and preservation are stubs
2. **Phase: `policy address-pair-group` and Firewall Validation** -- implement YANG parsing, `ze:reference` completion/validation, and family/ownership validation in `policy` and `firewall`
   - Tests: `TestParseAndValidateAddressPairGroup`, `TestFirewallVPPRefusesPairAndExternalSets`
   - Verify: unit tests pass and VPP refuses cleanly
3. **Phase: Linux PIPAPO Lowering and External-Set Preservation** -- implement `ConcatSetType` + `KeyEnd` encoding, IPv4/IPv6 register loading + `expr.Lookup`, create-if-absent + preserve-on-reload logic, `CONFIG_NFT_SET_PIPAPO=y`, and `kernelcap` probe + doctor code
   - Tests: `TestEncodeConcatIntervalPairElements`, `TestLowerMatchSetPairRegisters`, `TestFirewallDoctorReportsMissingPIPAPO`
   - Verify: unit tests pass
4. **Phase: Real Netns and Functional Proofs** -- run real Linux netns PIPAPO packet-matching test, external-set reload-preservation test, and `.ci` functional test
   - Tests: `TestFirewallPairAndExternalSetsNetns`, `test/plugin/firewall-pair-and-external-sets.ci`
   - Verify: IPv4/IPv6 pairs match accurately and externally-populated elements survive unrelated firewall commits

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-5 has an implementation and test proof |
| Feature completeness | Pair groups live under `policy` and work in both `family ip`/`ip6` and `family inet` |
| Correctness | Big-endian interval bounds handle `0.0.0.0/0` and `::/0` cleanly; IPv6 32-byte concat register layout verified against kernel; external sets never flushed on reload |
| Naming | Follows `policy` naming conventions and kebab-case YANG leaves |
| Data flow | No table-local firewall set definitions; `policy` owns group definitions and `firewall` consumes them |
| Operator errors and doctor codes | Every refusal is an `opererr` with a fix; `doctor-firewall-concat-interval-unsupported` registered via `diagnostic.Register` |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| `policy address-pair-group` schema + validation | `./le test unit pkg path ./internal/component/policy` |
| Firewall pair-set model + validator | `./le test unit pkg path ./internal/component/firewall` |
| Linux PIPAPO lowering + external-set preservation + doctor check | `./le test unit pkg path ./internal/plugins/firewall/nft` |
| VPP verifier refusal | `./le test unit pkg path ./internal/plugins/firewall/vpp` |
| Appliance kernel config updated | `grep CONFIG_NFT_SET_PIPAPO deploy/kernel/runtime/kernel.config` |
| Functional test | `./le test plugin firewall-pair-and-external-sets` |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Input validation | Reject mismatched IPv4/IPv6 in pair entries, host bits set, invalid CIDRs, and nftables name characters violating `ValidateName` |
| Reload safety | Verify an unrelated firewall commit cannot drop or empty externally-populated bypass entries (fail-safe preservation) |
| Type confusion on pre-existing sets | Verify mismatch between pre-existing kernel set key type/flags and configured type fails closed at Verify/Apply |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Place composite pairs under `policy address-pair-group` | Table-local `firewall table <t> set` | Respects `plan/records/ruling-policy-address-group-everywhere.md` and keeps all operator-named address sets under one root |
| Build external-set preservation on `applyTableInPlace` atomic reload | Separate unmanaged nftables table | Avoids splitting a single chain across tables and reuses the exact in-place batch mechanism already used for dynamic address groups |

## Known Limitations

- Does not implement a general-purpose N-tuple arbitrary nftables set language (only `(source, destination)` IPv4/IPv6 pairs).
- VPP support for concatenated pair sets is deferred to VPP firewall work.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-5 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (N-A: local netfilter datapath feature)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/features/spec-tproxy-intercept-3-composite-and-external-sets.md` only, in the same `./le commit create` script
