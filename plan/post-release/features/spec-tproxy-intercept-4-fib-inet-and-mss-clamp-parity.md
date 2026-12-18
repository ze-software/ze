# Spec: Inet FIB Destination-Type Negation and TCP MSS Clamp Parity

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin \| config |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | New post-release capability (Child 4 of `spec-tproxy-intercept-0-umbrella.md`) adding default transit marking (`fib daddr type != { local, broadcast, multicast } meta mark set 0x10` in `family inet`) and MSS clamp rule parity (`tcp flags syn / syn,rst` + clamped-only counters) |
| RFC gaps | - |
| Depends | `plan/post-release/features/spec-firewall-fib-type-match.md` |
| Phase | - |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Updated | 2026-12-18 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Two rules commonly paired with transparent-proxy prerouting chains are close to existing Ze firewall features but have small, concrete gaps:

1. **Default transit mark via `inet` FIB destination-type negation:** A prerouting filter chain in `family inet` places `fib daddr type != { local, broadcast, multicast } meta mark set 0x10` at the top so transit traffic leaving the interface is steered to a transit VRF or named routing table while traffic addressed to the router itself (`local`, `broadcast`, `multicast`) is untouched, and downstream `tproxy` rules override the mark to `0x1`.
   - Today, `internal/component/firewall/validate.go` explicitly refuses `MatchDestinationLocal` in `family inet` because `deploy/kernel/runtime/kernel.config` enables `CONFIG_NFT_FIB_IPV4=y` and `CONFIG_NFT_FIB_IPV6=y` without `CONFIG_NFT_FIB_INET=y`.
   - Existing skeleton `plan/post-release/features/spec-firewall-fib-type-match.md` covers general FIB route-type matching (`unicast`, `local`, `broadcast`, `multicast`, `blackhole`, `unreachable`, `prohibit`, `anycast`), but does not yet enable `CONFIG_NFT_FIB_INET=y`, lift the `FamilyInet` refusal, or specify multi-value negated matching (`!= { local, broadcast, multicast }`).
2. **TCP MSS clamp parity (`tcp flags syn / syn,rst` and clamped-only counters):** Clamping MSS per interface or per rule uses `tcp flags syn / syn,rst tcp option maxseg size <N+1>-65535 counter tcp option maxseg size set <N>`.
   - Ze's `tcp-mss-set <N>` ALREADY protects against raising a smaller MSS (Linux's `nft_exthdr_tcp_set_eval` / Ze's lowering already avoids raising MSS below the ceiling), so traffic correctness is already safe.
   - However, two parity gaps remain:
     a. `ParseTCPFlags` in `internal/component/firewall` parses bare flag lists (`syn`, `ack`, etc.) and does not yet expose `flags/mask` syntax (e.g. `syn/syn,rst`) in config — even though the underlying Go struct `MatchTCPFlags` ALREADY carries separate `Flags` and `Mask` fields. Without masked flags, a bare exact `syn` match skips ECN-capable SYNs (`SYN+ECE+CWR`).
     b. Because Ze places the anonymous `counter` after matches and before actions, a term with only `tcp-flags` + `tcp-mss-set <N>` counts EVERY SYN rather than only SYNs whose MSS exceeded `<N>`. Adding an optional `tcp-mss-above <N>` (or `tcp-mss-range`) match leaf lets the anonymous counter count only actually-clamped segments.

This spec closes both gaps cleanly on top of `spec-firewall-fib-type-match.md`.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - Platform component boundaries and backend separation
- [ ] `docs/architecture/firewall/README.md` - Abstract firewall model, match lowering, and validation contract
  → Constraint: All new match fields validate family/protocol preconditions in `internal/component/firewall/validate.go` before netlink commit.
- [ ] `docs/architecture/firewall/fw-6-firewall-vpp.md` - VPP firewall verifier boundary
  → Constraint: Refuse `MatchFIBDestType` (including negated multi-type) and `MatchTCPMSSAbove` in `internal/plugins/firewall/vpp/verify.go`, not via YANG `ze:backend`.
- [ ] `docs/architecture/doctor-and-health-checks.md` - Kernel capability probe and doctor code registration
- [ ] `plan/post-release/features/spec-firewall-fib-type-match.md` - Existing FIB route-type match spec this spec extends
- [ ] `docs/architecture/appliance/README.md` - Appliance kernel configuration ownership

**Key insights:**
- `vendor/github.com/google/nftables/expr/fib.go` already supports `expr.Fib{ResultADDRTYPE: true, FlagDADDR: true, Register: 1}`. In Linux, `CONFIG_NFT_FIB_INET=y` registers the `inet` family FIB ops (`nft_fib_inet.c`) so `expr.Fib` works directly in `family inet` tables without splitting IPv4 and IPv6 into separate tables.
- Negated multi-type matching (`fib daddr type != { local, broadcast, multicast }`) lowers cleanly via `expr.Fib{ResultADDRTYPE: true, FlagDADDR: true, Register: 1}` followed by either an anonymous lookup set `{ RTN_LOCAL, RTN_BROADCAST, RTN_MULTICAST }` with `expr.Lookup{Invert: true}` or chained `expr.Cmp{Op: expr.CmpOpNeq}` expressions (3 comparisons for 3 types — no anonymous set needed, zero extra set allocation). Comparing both options: chained `CmpOpNeq` works identically on every kernel without needing an anonymous set ID, while matching the exact semantics of `!= { local, broadcast, multicast }`.
- `MatchTCPFlags` in `internal/component/firewall/model.go` already separates `Flags uint8` and `Mask uint8`; exposing `syn/syn,rst` syntax in `ParseTCPFlags` and YANG pattern requires zero new lowering infrastructure in `lowerTCPFlagsMatch`.
- `tcp option maxseg size` is already read/written in `internal/plugins/firewall/nft/lower_linux.go` (`ActionTCPMSS` via `expr.Exthdr{Type: 2, Offset: 2, Len: 2, Op: expr.ExthdrOpTcpopt}`); adding `MatchTCPMSSAbove{Value uint16}` reuses the exact same `expr.Exthdr` read followed by `expr.Cmp{Op: expr.CmpOpGt, Data: bigEndian(Value)}` (with `meta l4proto tcp` dependency in `inet`).

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/firewall/model.go` - Defines `MatchDestinationLocal`, `MatchTCPFlags{Flags, Mask}`, and `ActionTCPMSS`.
- [ ] `internal/component/firewall/validate.go` - Explicitly rejects `MatchDestinationLocal` when `tbl.Family == FamilyInet` with a comment explaining that Ze's kernel config lacks `CONFIG_NFT_FIB_INET`.
- [ ] `internal/component/firewall/config.go` - Parses `tcp-flags`, `destination-local`, and `tcp-mss-set`.
- [ ] `internal/plugins/firewall/nft/lower_linux.go` - Lowers `MatchDestinationLocal` via `expr.Fib`, `MatchTCPFlags` using `Flags` and `Mask`, and `ActionTCPMSS` via `expr.Exthdr`.
- [ ] `internal/plugins/firewall/nft/kernelcap_linux.go` - Probes Linux nftables capabilities and registers doctor codes.
- [ ] `internal/plugins/firewall/vpp/verify.go` - Refuses unsupported matches on VPP.
- [ ] `vendor/github.com/google/nftables/expr/fib.go` - Provides `expr.Fib` expression marshaling.
- [ ] `plan/post-release/features/spec-firewall-fib-type-match.md` - Skeleton spec for FIB route-type matching.
- [ ] `deploy/kernel/runtime/kernel.config` - Enables `CONFIG_NFT_FIB_IPV4=y` and `CONFIG_NFT_FIB_IPV6=y`, omits `CONFIG_NFT_FIB_INET=y`.

**Behavior to preserve:**
- Existing `destination-local` behavior in `family ip` and `family ip6` tables remains unchanged.
- Existing `tcp-flags` bare flag lists (without `/mask`) keep their exact existing semantics.
- Existing `tcp-mss-set` clamping behavior (including never raising a smaller MSS) remains unchanged.

**Behavior to change:**
- Enable `CONFIG_NFT_FIB_INET=y` in `deploy/kernel/runtime/kernel.config`, add a `kernelcap` probe + doctor code, and lift the `FamilyInet` refusal on `MatchDestinationLocal` and FIB destination-type matching.
- Add multi-value negated FIB destination-type matching (building on `spec-firewall-fib-type-match.md`) so `fib daddr type != { local, broadcast, multicast }` can be expressed directly in `family inet`.
- Extend `tcp-flags` parsing to accept `flags/mask` syntax (e.g. `syn/syn,rst`) alongside existing bare flag lists.
- Add optional `tcp-mss-above <N>` match leaf (`MatchTCPMSSAbove`) so MSS clamp terms can gate and count only clamped SYNs.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| FIB destination-type matching | `internal/component/firewall/model.go` (`MatchDestinationLocal`), `lower_linux.go` (`expr.Fib`), `plan/post-release/features/spec-firewall-fib-type-match.md` | Lowers `fib daddr type == local` in `ip`/`ip6` only; refuses `inet` | Extends: enables `CONFIG_NFT_FIB_INET=y`, lifts `inet` refusal, and adds multi-value negated destination-type matching |
| Masked TCP flag matching | `internal/component/firewall/model.go` (`MatchTCPFlags{Flags, Mask}`), `lower_linux.go` | Struct and nftables lowering already support `Mask`, but parser only exposes bare flags | Extends: exposes `flags/mask` syntax in `ParseTCPFlags` and YANG |
| TCP MSS option expression | `internal/plugins/firewall/nft/lower_linux.go` (`ActionTCPMSS`, `expr.Exthdr`) | Clamps TCP MSS option via `ExthdrOpTcpopt` | Extends: adds `MatchTCPMSSAbove` reading the same TCP maxseg option with `CmpOpGt` ahead of the counter |
| Kernel capability probing | `internal/plugins/firewall/nft/kernelcap_linux.go` | Probes kernel nftables features and registers doctor codes | Extends: adds `nft_fib_inet` probe and `doctor-firewall-fib-inet-unsupported` |
| VPP firewall verifier | `internal/plugins/firewall/vpp/verify.go` | Refuses unsupported firewall matches on VPP | Extends: refuses negated FIB destination-type match and `MatchTCPMSSAbove` on VPP |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/firewall/README.md` | Component vs. backend-plugin boundary | `internal/component/firewall` | "Ze splits the firewall along dependency direction so neither the firewall engine nor any table producer imports a dataplane backend directly" | agrees | Exposes semantic `destination-route-type-not` (or `negate`), masked `tcp-flags`, and `tcp-mss-above` |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/firewall/vpp` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | Refuses new Linux-only matches in `internal/plugins/firewall/vpp/verify.go` |
| `docs/architecture/doctor-and-health-checks.md` | Kernel capabilities: one enrolment, three callers | `internal/plugins/firewall/nft` | "Every runtime kernel dependency registers a doctor check and diagnostic code with a fix" | agrees | Registers `doctor-firewall-fib-inet-unsupported` for missing `CONFIG_NFT_FIB_INET` |

## Data Flow (MANDATORY)

### Entry Point
- `firewall table <t> chain <c> term <n> match`:
  - `destination-route-type-not [ local broadcast multicast ]` (or `destination-route-type { negate true; types [ local broadcast multicast ]; }` aligned with `spec-firewall-fib-type-match.md` — see Choices for Thomas) in `family ip`, `family ip6`, or `family inet`.
  - `tcp-flags "syn/syn,rst"` (masked TCP flags syntax).
  - `tcp-mss-above <1..65534>` (matches TCP segments carrying a `maxseg` option strictly greater than `<N>`).

### Transformation Path
1. **FIB `inet` and multi-type negation:**
   - `internal/component/firewall/validate.go` permits `MatchDestinationLocal` and `MatchFIBDestType` in `FamilyIP`, `FamilyIP6`, and `FamilyInet` (refusing `arp`, `bridge`, `netdev`), and refuses empty type lists or simultaneous positive and negated FIB destination-type matches in the same term.
   - `internal/plugins/firewall/nft/lower_linux.go` lowers `MatchFIBDestType` using `expr.Fib{ResultADDRTYPE: true, FlagDADDR: true, Register: 1}` followed by:
     - For positive match of 1 type: `expr.Cmp{Op: CmpOpEq, Register: 1, Data: []byte{rtn}}`.
     - For negated match of K types (e.g. `{ local, broadcast, multicast }`): K sequential `expr.Cmp{Op: CmpOpNeq, Register: 1, Data: []byte{rtn_i}}` expressions (logical AND of `!=` equals `not in set`, with zero anonymous set overhead).
     - For positive match of K > 1 types: anonymous set lookup `{ rtn_1, ..., rtn_k }` (as specified in `spec-firewall-fib-type-match.md`).
2. **Masked TCP flags:**
   - `ParseTCPFlags` accepts `<value-flags>/<mask-flags>` (for example `syn/syn,rst`, `syn,ack/syn,ack,rst`, or `none/syn,rst`), parsing both sides with the existing flag name table and refusing masks that do not cover every bit set in `<value-flags>` (`(flags & ^mask) != 0`, which can never match any packet).
   - Existing `lowerTCPFlagsMatch` already lowers `Bitwise(Mask) + Cmp(Flags)`.
3. **TCP MSS above guard (`tcp-mss-above`):**
   - `validate.go` requires `family ip`, `family ip6`, or `family inet` and `protocol tcp` (or auto-emits `meta l4proto tcp` dependency consistent with `tcp-flags`), and validates `1..65534` (since `65535` has no value strictly above it).
   - `lower_linux.go` emits `meta l4proto tcp` (if not already emitted), `expr.Exthdr{DestRegister: 1, Type: 2, Offset: 2, Len: 2, Op: expr.ExthdrOpTcpopt}`, and `expr.Cmp{Op: expr.CmpOpGt, Register: 1, Data: bigEndianUint16(Value)}`. Because matches emit before the anonymous `counter`, the term counter increments ONLY when the TCP SYN's MSS exceeds `Value`.
4. **Kernel config & capability probe:**
   - `deploy/kernel/runtime/kernel.config` enables `CONFIG_NFT_FIB_INET=y`.
   - `internal/plugins/firewall/nft/kernelcap_linux.go` probes `nft_fib_inet` support and registers `doctor-firewall-fib-inet-unsupported`.
5. **VPP verifier:**
   - `internal/plugins/firewall/vpp/verify.go` refuses `MatchFIBDestType` and `MatchTCPMSSAbove` with `opererr` fixes.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config YANG ↔ `internal/component/firewall` | Config tree parsed and validated in `ParseTables` / `ValidateTable` | No |
| `internal/component/firewall` ↔ `internal/plugins/firewall/nft` | Lowered to `expr.Fib`, `expr.Bitwise`, `expr.Exthdr`, `expr.Cmp` | No |
| `internal/plugins/firewall/nft` ↔ Linux kernel netfilter | Netlink `NFT_MSG_NEWRULE` batch (`nft_fib_inet`, `nft_exthdr`) | No |

### Changed-Wire Census

**Search evidence:** Searched `internal/component/firewall/` and `internal/plugins/firewall/` for `MatchDestinationLocal`, `MatchTCPFlags`, `ParseTCPFlags`, `ActionTCPMSS`, `expr.Fib`, and `ExthdrOpTcpopt`. Positive controls: `validate.go` (`MatchDestinationLocal` `FamilyInet` check) and `lower_linux.go` (`lowerTCPFlagsMatch`, `ActionTCPMSS`). No BGP or IPC wire formats change; only additive YANG leaves and standard Linux netfilter expressions.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Linux netlink `NFTA_EXPR_DATA` (`fib` in `inet`, `exthdr` tcpopt maxseg read) | writer | `internal/plugins/firewall/nft/lower_linux.go` via `vendor/github.com/google/nftables/expr` (`expr.Fib`, `expr.Exthdr`) | `expr.Fib` already used for `ip`/`ip6`; `ExthdrOpTcpopt` already used for `ActionTCPMSS` | Enable `inet` lowering, multi-type `CmpOpNeq`, and read-side `ExthdrOpTcpopt` |
| Linux netlink `NFTA_EXPR_DATA` (`fib` in `inet`, `exthdr` tcpopt maxseg read) | reader | Linux kernel `net/netfilter/nft_fib_inet.c`, `net/netfilter/nft_exthdr.c` (outside repo) | Enabled via `CONFIG_NFT_FIB_INET=y` (and existing `CONFIG_NFT_EXTHDR`) | Preserved; `CONFIG_NFT_FIB_INET=y` added to `deploy/kernel/runtime/kernel.config` |

### Integration Points
- `internal/component/firewall/yang/ze-firewall-conf.yang` - Add negated FIB destination-type leaf/container (aligned with `spec-firewall-fib-type-match.md`), update `tcp-flags` pattern for optional `/mask`, and add `tcp-mss-above`.
- `internal/component/firewall/validate.go` - Lift `FamilyInet` restriction on `MatchDestinationLocal` / FIB type matches; validate masked flags and `tcp-mss-above`.
- `internal/plugins/firewall/nft/lower_linux.go` - Lower multi-type negated `expr.Fib` and `MatchTCPMSSAbove`.
- `internal/plugins/firewall/nft/kernelcap_linux.go` - Probe `nft_fib_inet` and register `doctor-firewall-fib-inet-unsupported`.
- `internal/plugins/firewall/vpp/verify.go` - Refuse new Linux-only matches on VPP.
- `deploy/kernel/runtime/kernel.config` - Enable `CONFIG_NFT_FIB_INET=y`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | YANG -> `firewall` model & validator -> `nft` lowering / `vpp` refusal |
| No unintended coupling (components stay isolated) | Yes | Self-contained in firewall component, firewall plugin, and appliance kernel config |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `MatchTCPFlags.Mask`, `expr.Fib`, and `expr.Exthdr` |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Control-plane lowering only |
| Registration over hardcoding, outbound | Yes | Uses existing firewall YANG and doctor registration |
| Registration over hardcoding, inbound | Yes | No core switch learns new firewall match leaves |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Linux `nft_fib_inet` supports `expr.Fib{ResultADDRTYPE: true, FlagDADDR: true}` in `family inet` prerouting filter chains for both IPv4 and IPv6 packets when `CONFIG_NFT_FIB_INET=y`. | Linux `net/netfilter/nft_fib_inet.c` | Kernel rejects `fib daddr type` in `family inet` | Real netns test installing `fib daddr type != { local, broadcast, multicast }` in `family inet` and sending both local and transit packets | unvalidated |
| A-2 | In Linux `nft_exthdr`, reading `tcp option maxseg size` on a TCP packet that has NO MSS option evaluates to `NFT_BREAK` (non-match), so `tcp-mss-above` naturally skips optionless packets without false matches. | Linux `net/netfilter/nft_exthdr.c` (`nft_exthdr_tcp_eval`) | Packets without an MSS option could match erroneously | Netns test with SYN carrying MSS 1460, SYN carrying MSS 1200, and ACK without MSS option | unvalidated |
| A-3 | Existing `lowerTCPFlagsMatch` already emits `expr.Bitwise` with `MatchTCPFlags.Mask` before `expr.Cmp` with `MatchTCPFlags.Flags`. | `internal/component/firewall/model.go` (`MatchTCPFlags{Flags, Mask}`) | Masked flags would ignore the mask | Unit test inspecting lowered `Bitwise` mask and `Cmp` value for `syn/syn,rst` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Host kernel in CI lacks `nft_fib_inet` module | `NFT_MSG_NEWRULE` returns `ENOENT`/`EOPNOTSUPP` in `inet` table | Probe `nft_fib_inet` in `kernelcap_linux.go` with `doctor-firewall-fib-inet-unsupported`, and enable `CONFIG_NFT_FIB_INET=y` in `deploy/kernel/runtime/kernel.config` |
| R-2 | Operator writes an impossible mask like `ack/syn,rst` (`flags & ^mask != 0`) | Rule can never match any packet | Refuse `(flags & ^mask) != 0` at `ParseTCPFlags` / Verify with a clear `opererr` naming the impossible bit |
| R-3 | Drift between this spec and `plan/post-release/features/spec-firewall-fib-type-match.md` | Duplicate or inconsistent YANG names for FIB route types | Reuse the exact YANG leaf/enum vocabulary from `spec-firewall-fib-type-match.md` (or fold `inet` + negation directly into it) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Transit-marking rule in `inet` fails to commit or wrongly marks local/broadcast/multicast traffic; MSS clamp counter miscounts. Existing firewall rules that do not use these leaves are unaffected. |
| How is it reverted? | Single commit revert restores the `FamilyInet` refusal and removes the new optional leaves and `CONFIG_NFT_FIB_INET=y`. |
| Who else touches this path? | `internal/component/firewall`, `internal/plugins/firewall/nft`, `internal/plugins/firewall/vpp`, and `plan/post-release/features/spec-firewall-fib-type-match.md`. |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `family inet` term with negated FIB destination types (`local`, `broadcast`, `multicast`) + `mark-set 0x10` | → | `ParseTables` → `ValidateTable` → `nft.lowerRule` (`expr.Fib` + `CmpOpNeq`) | `TestFirewallInetFIBNegatedTypeConfigToNetlink` |
| Term with `tcp-flags "syn/syn,rst"` + `tcp-mss-above 1360` + `tcp-mss-set 1360` | → | `ParseTCPFlags` + `MatchTCPMSSAbove` → `nft.lowerRule` | `TestFirewallMaskedTCPFlagsAndMSSAboveConfigToNetlink` |
| `ze doctor` on host missing `nft_fib_inet` | → | `nft.checkKernelFIBInet` | `TestFirewallDoctorReportsMissingFIBInet` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `family inet` prerouting chain with a term matching negated FIB destination types `[ local broadcast multicast ]` and action `mark-set 0x10` (no `accept`, so execution continues to downstream `0x1` rules). | Config validates and commits in `family inet`; transit packets to external IPs receive mark `0x10`, while packets to local, broadcast, or multicast destinations are NOT marked `0x10`. | None — both transit and local/broadcast/multicast paths verified in netns. |
| AC-2 | `destination-local true` used inside a `family inet` table. | Previously-refused config now validates and commits cleanly in `family inet` when kernel supports `nft_fib_inet`. | None — updates existing `FamilyInet` unit test to expect acceptance. |
| AC-3 | Term configured with `tcp-flags "syn/syn,rst"`, `tcp-mss-above 1360`, and `tcp-mss-set 1360`. | Lowered rule matches ECN-enabled SYNs (`SYN+ECE+CWR`), clamps SYNs with MSS `1460` to `1360` (incrementing the term counter), leaves SYNs with MSS `1200` untouched (WITHOUT incrementing the term counter), and ignores non-SYN/optionless packets. | None — verified in netns with SYN MSS 1460, SYN+ECE+CWR MSS 1460, and SYN MSS 1200. |
| AC-4 | Invalid inputs: impossible mask `tcp-flags "ack/syn,rst"`, `tcp-mss-above 0` or `65535`, empty FIB type list, or VPP data plane active. | Commit refuses at Verify with an `opererr` naming the offending value and fix; live ruleset untouched. | None. |
| AC-5 | Appliance kernel config `deploy/kernel/runtime/kernel.config` checked for `CONFIG_NFT_FIB_INET=y`, and `ze doctor` run when `nft_fib_inet` is absent. | `kernel.config` sets `CONFIG_NFT_FIB_INET=y`; missing host support reports `doctor-firewall-fib-inet-unsupported` with a fix. | None. |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Configures default transit marking (`0x10`) for non-local/broadcast/multicast destinations in `family inet` followed by `tproxy` (`0x1`) overrides | `firewall` -> `nft_fib_inet` + `mark-set 0x10` -> downstream `tproxy` overrides to `0x1` | `test/plugin/firewall-fib-inet-and-mss-parity.ci` |
| 2 | Configures per-interface and per-rule MSS clamping with `syn/syn,rst` and `tcp-mss-above 1360` and inspects clamped-packet counters via `show firewall ruleset` | `firewall` -> `nft` masked flags + `ExthdrOpTcpopt` guard + `counter` + `tcp-mss-set` | `test/plugin/firewall-fib-inet-and-mss-parity.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestValidateFIBInInetAndNegation` | `FamilyInet` acceptance for `MatchDestinationLocal` and `MatchFIBDestType`; refusal of `arp`/`bridge`/`netdev` and empty type lists | |
| `TestLowerFIBNegatedMultiType` | Verifies `expr.Fib` + sequential `CmpOpNeq` expressions for `[ local broadcast multicast ]` | |
| `TestParseTCPFlagsMasked` | Valid `syn/syn,rst`, `none/syn,rst`, bare legacy `syn`; refuses impossible `ack/syn,rst` and unknown flag names | |
| `TestParseValidateAndLowerTCPMSSAbove` | Range `1..65534`, `meta l4proto tcp` dependency, `ExthdrOpTcpopt` + `CmpOpGt` lowering before `counter` | |
| `TestFirewallVPPRefusesFIBNegatedAndMSSAbove` | VPP verifier refuses both matches | |
| `TestFirewallDoctorReportsMissingFIBInet` | Doctor check and diagnostic code registration | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `tcp-mss-above` | `1..65534` | `1`, `65534` | `0` | `65535` |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `firewall-fib-inet-and-mss-parity` | `test/plugin/firewall-fib-inet-and-mss-parity.ci` | Commits `inet` negated FIB transit-mark rule and masked-SYN `tcp-mss-above` clamp rule, checks `show firewall ruleset`, verifies refusals | |
| `TestFirewallInetFIBAndMSSGuardNetns` | `internal/plugins/firewall/nft/fib_inet_mss_linux_test.go` | Real Linux netns proof of `inet` FIB transit marking (local/bcast/mcast skipped) and clamped-only MSS counter with ECN SYN | |

### Interop Tests (Scope: protocol)
N-A — local Linux netfilter datapath feature.

## Subsystems changed
- `internal/component/firewall` - Lift `FamilyInet` refusal on FIB matches, add multi-type negated FIB destination match, extend `ParseTCPFlags` for `flags/mask`, add `MatchTCPMSSAbove`
- `internal/plugins/firewall` - Lower negated FIB multi-type and `MatchTCPMSSAbove` (`nft/`), add `nft_fib_inet` `kernelcap` probe + doctor code (`nft/`), add VPP verifier refusals (`vpp/`)
- `deploy/kernel` - Enable `CONFIG_NFT_FIB_INET=y` in `runtime/kernel.config`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/component/firewall/yang/ze-firewall-conf.yang` adds negated FIB match leaf (aligned with `spec-firewall-fib-type-match.md`), `tcp-flags` mask syntax, and `tcp-mss-above` |
| YANG validation constraints | Yes | `tcp-mss-above` `uint16` range `1..65534`; FIB route-type enumeration |
| YANG custom validators | Yes | `ParseTCPFlags` rejects impossible `(flags & ^mask) != 0` masks |
| CLI commands/flags | No | Configured via config editor; displayed via existing `show firewall ruleset` |
| CLI grammar (keyword before value) | N-A | No new CLI verb |
| Editor autocomplete | Yes | Automatic from YANG schema for FIB type enums and `tcp-mss-above` |
| Functional test for new RPC/API | Yes | `test/plugin/firewall-fib-inet-and-mss-parity.ci` |
| Pipe completeness | N-A | Uses existing `show firewall ruleset` handler |
| Env var registration | N-A | No `environment/` leaf added |
| Doctor check for runtime dependencies | Yes | `internal/plugins/firewall/nft/kernelcap_linux.go` probes `nft_fib_inet` |
| Doctor code per problem class | Yes | `doctor-firewall-fib-inet-unsupported` |
| Prometheus counters/metrics | No | Existing per-term nftables counters gain clamped-only accuracy via `tcp-mss-above` |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not a BGP feature |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/` firewall maturity record |
| 2 | Config syntax changed? | Yes | `docs/guide/firewall.md`, `docs/guide/configuration.md` |
| 3 | CLI command added/changed? | No | No new CLI verb |
| 4 | API/RPC added/changed? | No | No new RPC |
| 5 | Plugin added/changed? | No | Existing `firewall` plugin extended |
| 6 | Has a user guide page? | Yes | `docs/guide/firewall.md` |
| 7 | Wire format changed? | No | Standard Linux netfilter ABI only |
| 8 | Plugin SDK/protocol changed? | No | No SDK change |
| 9 | RFC behavior implemented, changed, or newly proven? | N-A | Local Linux netfilter feature |
| 10 | Test infrastructure changed? | No | Uses existing `.ci` and netns harnesses |
| 11 | Affects daemon comparison? | No | Unaffected |
| 12 | Internal architecture changed? | Yes | `docs/architecture/firewall/README.md`, `docs/architecture/firewall/fw-6-firewall-vpp.md` |
| 13 | Route metadata keys added/changed? | N-A | Firewall only |
| 14 | Prometheus counters added/changed? | No | No new metrics |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | No new plugin registered |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Run `./le spec citation anchors` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Update `docs/guide/firewall.md` examples for `inet` FIB matching, masked `tcp-flags`, and `tcp-mss-above` |

## Design presentation

### What changes

Operators can use FIB destination-type matching — including multi-type negation (`!= { local, broadcast, multicast }`) — directly inside `family inet` firewall tables instead of duplicating rules across `family ip` and `family ip6` tables. Operators can also write masked TCP flag matches (`syn/syn,rst`) so ECN SYNs are matched accurately, and gate MSS clamp rules with `tcp-mss-above <N>` so per-term counters count only clamped segments.

### Before and after

1. **Transit-only marking in `family inet`:** Before, `destination-local` was rejected in `family inet` (because `CONFIG_NFT_FIB_INET` was disabled) and multi-type negation did not exist. After, `family inet` prerouting rules match `destination-route-type-not [ local broadcast multicast ]` and set mark `0x10` in one dual-stack rule.
2. **ECN-safe MSS clamping with clamped-only counters:** Before, `tcp-flags` accepted only bare flags and `tcp-mss-set` terms counted every SYN even when the SYN's MSS was already below the ceiling. After, `tcp-flags "syn/syn,rst"` + `tcp-mss-above 1360` + `tcp-mss-set 1360` matches ECN SYNs and increments the counter only when clamping occurs.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Keep `destination-local` / FIB match `ip`+`ip6` only and duplicate the entire intercept chain per family | Doubles every set, bypass rule, and intercept rule for IPv4/IPv6 deployments when enabling `CONFIG_NFT_FIB_INET=y` is a single kernel config line |
| Always auto-inject `tcp option maxseg size > N` inside `ActionTCPMSS` | Changes counter semantics of existing `tcp-mss-set` rules unexpectedly; making `tcp-mss-above` explicit preserves backward compatibility while giving full counter parity |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Fold `inet` FIB + multi-type negation into `plan/post-release/features/spec-firewall-fib-type-match.md` or keep separate? | (a) Recommended: fold `CONFIG_NFT_FIB_INET=y`, lifting the `inet` restriction, and multi-type negation directly into `spec-firewall-fib-type-match.md`, leaving masked `tcp-flags` + `tcp-mss-above` as a small companion spec; (b) implement as a follow-up spec depending on `spec-firewall-fib-type-match.md` | |
| C-2 | YANG syntax for negated FIB destination-type matching | (a) Recommended: sibling leaf-list `destination-route-type-not [ local broadcast multicast ]` beside `destination-route-type [ ... ]` (matching Ze's flat match-leaf style); (b) container `destination-route-type { negate true; types [ ... ]; }` | |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- add YANG leaves, lift `FamilyInet` guard stub, add `MatchTCPMSSAbove` and masked `ParseTCPFlags` stubs, and write failing wiring tests
   - Tests: `TestFirewallInetFIBNegatedTypeConfigToNetlink`, `TestFirewallMaskedTCPFlagsAndMSSAboveConfigToNetlink`, `TestFirewallDoctorReportsMissingFIBInet`
   - Verify: wiring tests compile and fail on stubs
2. **Phase: `inet` FIB & Multi-Type Negation** -- enable `CONFIG_NFT_FIB_INET=y`, lift `FamilyInet` refusal, implement multi-type negated `expr.Fib` lowering, add `kernelcap` probe + doctor code, and VPP refusal
   - Tests: `TestValidateFIBInInetAndNegation`, `TestLowerFIBNegatedMultiType`, `TestFirewallDoctorReportsMissingFIBInet`
   - Verify: unit tests pass
3. **Phase: Masked `tcp-flags` & `tcp-mss-above`** -- extend `ParseTCPFlags` for `flags/mask` with impossible-mask validation, implement `MatchTCPMSSAbove` parsing/validation/lowering and VPP refusal
   - Tests: `TestParseTCPFlagsMasked`, `TestParseValidateAndLowerTCPMSSAbove`, `TestFirewallVPPRefusesFIBNegatedAndMSSAbove`
   - Verify: unit tests pass
4. **Phase: Netns and Functional Proofs** -- run real netns proof and `.ci` functional test
   - Tests: `TestFirewallInetFIBAndMSSGuardNetns`, `test/plugin/firewall-fib-inet-and-mss-parity.ci`
   - Verify: transit vs local/bcast/mcast marking and ECN-SYN clamped-only counters pass

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-5 has an implementation and test proof |
| Feature completeness | Works in `family inet`, `family ip`, and `family ip6` without duplicating rules |
| Correctness | Impossible masks (`flags & ^mask != 0`) rejected; `tcp-mss-above` emits before anonymous `counter`; existing `destination-local` tests updated cleanly |
| Naming | Aligned with `spec-firewall-fib-type-match.md` and kebab-case YANG conventions |
| Data flow | Zero netlink imports in `internal/component/firewall` |
| Operator errors and doctor codes | Every refusal is an `opererr` with a fix; `doctor-firewall-fib-inet-unsupported` registered via `diagnostic.Register` |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| Firewall model, parser, validator updates | `./le test unit pkg path ./internal/component/firewall` |
| Linux nftables lowering + netns proof + doctor check | `./le test unit pkg path ./internal/plugins/firewall/nft` |
| VPP verifier refusals | `./le test unit pkg path ./internal/plugins/firewall/vpp` |
| Appliance kernel config updated | `grep CONFIG_NFT_FIB_INET deploy/kernel/runtime/kernel.config` |
| Functional test | `./le test plugin firewall-fib-inet-and-mss-parity` |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Input validation | Reject impossible TCP flag masks, out-of-range `tcp-mss-above` (`0`, `65535`), and empty FIB type lists |
| Local-traffic isolation | Verify `fib daddr type != { local, broadcast, multicast }` never marks management/SSH/BGP packets destined for the router itself |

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
| Lower negated multi-type FIB match as sequential `CmpOpNeq` expressions | Allocate an anonymous nftables set per rule | Three `CmpOpNeq` expressions need zero set allocation, work on every kernel, and express `!= { local, broadcast, multicast }` directly |
| Keep `tcp-mss-above` an explicit optional match leaf | Implicitly mutate `tcp-mss-set` counter behavior | Preserves existing `tcp-mss-set` counter semantics while giving exact clamped-only counters when requested |

## Known Limitations

- Steering mark `0x10` into a Linux VRF device is owned by `plan/post-release/features/spec-vrf-0-umbrella.md`; until VRF lands, mark `0x10` routes to a named `routing-table` via Child 2.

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
- [ ] **Commit B:** `remove plan/post-release/features/spec-tproxy-intercept-4-fib-inet-and-mss-clamp-parity.md` only, in the same `./le commit create` script
