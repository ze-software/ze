# Spec: tproxy-intercept-4-fib-inet-and-mss-clamp-parity

| Field | Value |
|-------|-------|
| Status | ready |
| Scope | feature |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Post-release feature work (Child 4 of `spec-tproxy-intercept-0-umbrella.md`); lifts FIB address-type matching into `family inet`, completes `tcp-flags none/<mask>` grammar/formatting, and verifies MSS clamping parity across IPv4/IPv6. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-18 |

## Task

Complete three closely related firewall dataplane capabilities needed for single-table `family inet` transparent proxy interception and transit forwarding:

1. **`family inet` FIB address-type matching (`CONFIG_NFT_FIB_INET`):**
   - Lift `when { destination-local; }` (already `type empty;` on `ip`/`ip6`) to work in `family inet` tables (removing the `validate.go` `FamilyInet` rejection), AND (under Choice C-1 Option A, approved) add a general `when { fib { lookup source-address|destination-address; type [ local unicast broadcast multicast anycast blackhole unreachable prohibit ]; invert true|false; } }` match — keeping all 8 enum values in YANG, backed by a `uint16` route-type bitmask (`MatchFIBType`, avoiding slice-cloning overhead in `accessor.go`), lowering to `expr.Fib{Register: 1, FlagDADDR/FlagSADDR: true, ResultADDRTYPE: true}` compared against **4-byte native-endian `uint32`** `unix.RTN_*` values (`binaryutil.NativeEndian.PutUint32`, NOT 1-byte), superseding the stale skeleton `plan/post-release/features/spec-firewall-fib-type-match.md`.
   - Under Choice C-2 Option A (chosen by Thomas on 2026-12-18):
     - **Allow `local`, `unicast`, `broadcast`, `multicast`, and `anycast`** on `family ip`, `family ip6`, and dual-stack `family inet` (including lifting `destination-local;` to `family inet`).
     - **Refuse `blackhole`, `unreachable`, and `prohibit` at commit/verify** on any term that can match IPv4 (`family ip` tables, or `family inet` terms that are not restricted to IPv6 — checked in `validate.go` via `TermFamilyConstraint` and IPv6-only match predicates on `term.Matches`), returning a clear `*opererr.Error` explaining that Linux IPv4 `nft_fib` address-type lookup (`inet_dev_addr_type`) queries only `RT_TABLE_LOCAL` and never reports `blackhole`, `unreachable`, or `prohibit`, and showing the exact fix (move the term to a `family ip6` table or restrict the term to IPv6). Live RIB/`rtnetlink`-fed IPv4 per-type matching (Option C) is tracked separately in `plan/post-release/features/spec-firewall-ipv4-fib-route-type-sets.md`.
     - **Allow `blackhole`, `unreachable`, and `prohibit` on IPv6** (`family ip6` tables, or IPv6-only terms in `family inet`), and document in YANG `description`/`ze:help` and `docs/guide/firewall.md` that IPv6 `unreachable` also matches addresses with no route.
   - Enrol `firewall-fib-inet` (`CONFIG_NFT_FIB_INET`, codes `doctor-firewall-fib-inet-unavailable` + `doctor-firewall-fib-inet-unknown`) in `internal/plugins/firewall/nft/kernelcap_linux.go` + `register_doctor_codes.go`, update `TestFirewallKernelCapabilitiesAreEnrolled`, pin `CONFIG_NFT_FIB_IPV4`, `CONFIG_NFT_FIB_IPV6`, and `CONFIG_NFT_FIB_INET` in `deploy/kernel/runtime/kernel.config` and `kernel.require` (updating the stale comment in `kernel.require`), and add `CONFIG_NFT_FIB_INET` to `deploy/kernel/runtime/runtime.require`.
2. **`tcp-flags <flags>/<mask>` and `none/<mask>` grammar, validation, and display fix:**
   - Both `internal/plugins/firewall/nft/lower_linux.go` (`lowerTCPFlagsMatch`) and `internal/plugins/firewall/vpp/translate.go` ALREADY support masked `MatchTCPFlags` including `Flags == 0` with non-zero `Mask` (e.g., `none/syn,rst`) and treat `Mask == 0` (when `Flags != 0`) as `Mask = Flags`. However, `typedef tcp-flags` in `ze-firewall-conf.yang` and `ParseTCPFlags` in `config.go` currently accept only unmasked comma-separated `<flags>` (neither `<flags>/<mask>` nor `none/<mask>`). `leaf tcp-flags` MUST remain free of `ze:backend` (enforced by `internal/component/firewall/yang/tcp_flags_test.go`).
   - Extend `typedef tcp-flags` in `ze-firewall-conf.yang` (and update `tcp_flags_test.go`) to accept `<flags>`, `<flags>/<mask>`, and `none/<mask>`; update `ParseTCPFlags` in `config.go` to parse `<flags>/<mask>` and `none/<mask>` -> `MatchTCPFlags{Flags: 0, Mask: mask}`; add `case MatchTCPFlags:` in `validate.go` refusing ONLY `(Flags == 0 && Mask == 0)` and `(Mask != 0 && (Flags &^ Mask) != 0)` (preserving the existing `Mask == 0` shorthand when `Flags != 0`); and fix the existing display bug in `internal/component/firewall/cmd/show.go` (`formatMatch`) which currently drops `v.Mask` and prints an empty string when `v.Flags == 0`.
3. **MSS clamping (`SetTCPMSS` / `tcp-mss-set`, `ClampTCPMSSToPMTU` / `tcp-mss-clamp-to-pmtu`) parity in `family inet`:**
   - Verify and prove in a Linux netns test that `tcp-mss-clamp-to-pmtu;` and `tcp-mss-set <n>;` clamp both IPv4 and IPv6 TCP SYN MSS options cleanly in a single `family inet` forward mangle chain alongside `tcp-flags syn/syn,rst` and `tcp-flags none/syn,rst`.

### User Stories
1. **Single-table `inet` local bypass:** An operator writes `when { destination-local; } then { accept; }` (or `when { fib { lookup destination-address; type [ local ]; } }`) inside a `family inet` prerouting chain so both IPv4 and IPv6 traffic addressed to the router itself bypasses TPROXY interception.
2. **IPv6 discard-route filtering with exact-or-reject on IPv4:** An operator writes `when { fib { lookup source-address; type [ blackhole unreachable prohibit ]; } } then { drop; }` in a `family ip6` table (or an IPv6-only `family inet` term) to drop traffic from discarded or unrouted IPv6 sources, while accidentally placing those three types on an IPv4-capable term is refused cleanly at verify/commit with the exact fix.
3. **Negative TCP flag matching:** An operator writes `when { protocol tcp; tcp-flags none/syn,rst; }` in `family inet` (on kernel or VPP) and sees `tcp flags none/syn,rst` rendered cleanly in CLI and web views, matching ACK-only packets while skipping SYN and RST packets.
4. **Dual-stack MSS clamping:** An operator writes `when { protocol tcp; tcp-flags syn/syn,rst; } then { tcp-mss-clamp-to-pmtu; }` in `family inet` forward mangle and observes both IPv4 and IPv6 SYN MSS options clamped to path MTU in an isolated netns.

## Required Reading

### Architecture Docs
- [x] `ai/doors/system.md` - platform boundaries and registration
- [x] `docs/architecture/firewall/README.md` - Component vs. backend-plugin boundary
- [x] `docs/architecture/doctor-and-health-checks.md` - Kernel capabilities: one enrolment, three callers
- [x] `docs/architecture/core-design.md` - `## Design decisions` (data-plane selector, VPP refusal, firewall essential boot)
- [x] `docs/architecture/config/yang-config-design.md` - `## Design decisions`
- [x] `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` - `## Design decisions`
- [x] `docs/architecture/web-interface.md` - `## Design decisions`
- [x] `standards/rfc/short/rfc4787.md` - derived governing standard for `internal/plugins/firewall/nft`

### Producing Source Read
- [x] `internal/component/firewall/yang/ze-firewall-conf.yang` & `internal/component/firewall/yang/tcp_flags_test.go`
- [x] `internal/component/firewall/model.go` - `MatchDestinationLocal`, `MatchTCPFlags`, `SetTCPMSS`, `ClampTCPMSSToPMTU`
- [x] `internal/component/firewall/config.go` - `parseWhenBlock`, `parseTCPFlags`
- [x] `internal/component/firewall/validate.go` - `validateMatch` (`MatchDestinationLocal` `FamilyInet` refusal, missing `MatchTCPFlags` validation)
- [x] `internal/component/firewall/accessor.go` - `deepCopyTables` / `cloneMatch`
- [x] `internal/component/firewall/explain.go` - `evalMatch`
- [x] `internal/component/firewall/cmd/show.go` - `formatMatch` (`MatchTCPFlags` mask-drop bug), `matchTypeName`
- [x] `internal/component/web/page_firewall.go` - `matchSummary`, `actionSummary`
- [x] `internal/plugins/firewall/nft/lower_linux.go` - `lowerDestinationLocalMatch` (4-byte native-endian `uint32` compare), `lowerTCPFlagsMatch`
- [x] `internal/plugins/firewall/nft/kernelcap_linux.go` & `internal/plugins/firewall/nft/register_doctor_codes.go`
- [x] `internal/plugins/firewall/vpp/translate.go` & `internal/plugins/firewall/vpp/verify.go`
- [x] `deploy/kernel/runtime/kernel.config`, `deploy/kernel/runtime/kernel.require`, `deploy/kernel/runtime/runtime.require`
- [x] `plan/post-release/features/spec-firewall-fib-type-match.md` (stale 2026-11-08 skeleton)

## Current Behavior (MANDATORY)

- `internal/component/firewall/yang/ze-firewall-conf.yang` defines `leaf destination-local { type empty; }` inside `grouping when-block` WITHOUT a `ze:backend "kernel"` annotation today (relying only on `internal/plugins/firewall/vpp/verify.go`). `internal/component/firewall/validate.go` refuses `MatchDestinationLocal` in `FamilyInet` tables because `CONFIG_NFT_FIB_INET` was not yet pinned or enrolled in `kernelcap`.
- `internal/plugins/firewall/nft/lower_linux.go` (`lowerDestinationLocalMatch`) already emits `expr.Fib{Register: 1, FlagDADDR: true, ResultADDRTYPE: true}` followed by `expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: binaryutil.NativeEndian.PutUint32(unix.RTN_LOCAL)}` (4-byte host-order `uint32`).
- `deploy/kernel/runtime/kernel.config` sets `CONFIG_NFT_FIB_IPV4=y` and `CONFIG_NFT_FIB_IPV6=y` but NOT `CONFIG_NFT_FIB_INET=y`; `deploy/kernel/runtime/kernel.require` has a stale comment saying Ze emits no `CONFIG_NFT_FIB*` expressions.
- `internal/plugins/firewall/nft/lower_linux.go` (`lowerTCPFlagsMatch`) and `internal/plugins/firewall/vpp/translate.go` ALREADY lower masked `MatchTCPFlags` including `Flags == 0, Mask != 0` and treat `Mask == 0` (with `Flags != 0`) as `Mask = Flags`; `internal/component/firewall/yang/tcp_flags_test.go` enforces that `leaf tcp-flags` has no `ze:backend` restriction. However, `typedef tcp-flags` and `ParseTCPFlags` accept only unmasked comma-separated `<flags>` (neither `<flags>/<mask>` nor `none/<mask>`), `internal/component/firewall/validate.go` has no `(Flags == 0 && Mask == 0)` / `(Mask != 0 && Flags &^ Mask != 0)` guard, and `internal/component/firewall/cmd/show.go` (`formatMatch`) drops `v.Mask` and prints an empty flag list when `v.Flags == 0`.
- `plan/post-release/features/spec-firewall-fib-type-match.md` is an unimplemented 2026-11-08 skeleton referencing retired `from` syntax and defunct `ai/doors/forwarding.md`.

**Behavior to preserve:** Existing `destination-local;` behavior on `ip`/`ip6`, existing `tcp-flags <flags>` and `MatchTCPFlags` `Mask == 0` shorthand on both kernel and VPP, existing `tcp-mss-set`/`tcp-mss-clamp-to-pmtu` lowering, and VPP refusals for kernel-only FIB matches.

**Behavior to change:** Add `ze:backend "kernel"` to `destination-local`, allow `MatchDestinationLocal` in `family inet`, add general `MatchFIBType` (C-1 Option A) with C-2 Option A family enforcement (allowing `local`/`unicast`/`broadcast`/`multicast`/`anycast` on `ip`/`ip6`/`inet`, allowing `blackhole`/`unreachable`/`prohibit` on `family ip6` and IPv6-only `family inet` terms, and refusing `blackhole`/`unreachable`/`prohibit` on IPv4-capable terms at verify/commit with `*opererr.Error`), pin and enrol `CONFIG_NFT_FIB_INET` (plus pin `CONFIG_NFT_FIB_IPV4`/`IPV6`), add `<flags>/<mask>` and `none/<mask>` to `typedef tcp-flags` + `ParseTCPFlags` + `internal/component/firewall/validate.go` + `internal/component/firewall/cmd/show.go`, and prove `family inet` FIB + IPv6 discard FIB types + `none/syn,rst` + MSS clamping in a Linux netns test.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| `MatchDestinationLocal` lowering | `internal/plugins/firewall/nft/lower_linux.go` (`lowerDestinationLocalMatch`) | Emits `expr.Fib{FlagDADDR, ResultADDRTYPE}` + 4-byte native-endian `uint32` `RTN_LOCAL` compare | Extends: allows `FamilyInet` and generalizes to `MatchFIBType` (saddr/daddr, 8 route types, invert, set/compare) |
| `MatchTCPFlags` dual-backend lowering | `internal/plugins/firewall/nft/lower_linux.go` (`lowerTCPFlagsMatch`), `internal/plugins/firewall/vpp/translate.go` | Lowers `Flags` + `Mask` on both kernel and VPP | Extends: adds `none/<mask>` YANG/parser syntax, `validate.go` check, and `internal/component/firewall/cmd/show.go` masked formatting without restricting VPP |
| `SetTCPMSS` / `ClampTCPMSSToPMTU` | `internal/plugins/firewall/nft/lower_linux.go` | Lowers TCP MSS rewrite/clamp to `expr.Rt` + `expr.Exthdr` | Preserves & proves: adds dual-stack `family inet` netns proof alongside `tcp-flags` |
| Kernel capability enrolment & appliance pins | `internal/plugins/firewall/nft/{kernelcap_linux.go,register_doctor_codes.go}`, `deploy/kernel/runtime/{kernel.config,kernel.require,runtime.require}` | Enrols kernel capabilities with dual doctor codes and pins `=y` in runtime kernel | Extends: enrols `firewall-fib-inet` (`CONFIG_NFT_FIB_INET`) and pins `CONFIG_NFT_FIB_{IPV4,IPV6,INET}` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | Firewall component vs kernel/vpp backends and web UI | "Every plugin, ours included, runs either internal (a goroutine in the daemon) or external (a forked subprocess that talks only over TLS and RPC)." | agrees | FIB model and `tcp-flags` parser stay in `internal/component/firewall`; nftables/VPP lowering stays in their plugins behind `firewall.Backend`. |
| `docs/architecture/firewall/README.md` | Component vs. backend-plugin boundary | Separates model/validation from kernel/vpp backends | "Ze splits the firewall along dependency direction so neither the firewall engine nor any table producer imports a dataplane backend directly:" | agrees | `MatchFIBType` and `MatchTCPFlags` validation live in `internal/component/firewall`; `expr.Fib` lowering stays in `internal/plugins/firewall/nft`. |
| `docs/architecture/doctor-and-health-checks.md` | Kernel capabilities: one enrolment, three callers | Enrols `CONFIG_NFT_FIB_INET` | "The enrolment is `internal/component/kernelcap`. A subsystem registers from its OWN package, and the registration carries five things: the subsystem name, the kernel feature, the configuration that requires it, the two diagnostic codes, and two functions." | agrees | `internal/plugins/firewall/nft/kernelcap_linux.go` enrols `firewall-fib-inet` with `CodeAbsent` + `CodeUnknown` in `register_doctor_codes.go`. |
| `standards/rfc/short/rfc4787.md` | Compliance Checklist | Derived governing standard for `internal/plugins/firewall/nft` | "[RFC4787-4.3-2] [MUST] REQ-6: The NAT mapping Refresh Direction MUST have a "NAT Outbound refresh behavior" of "True"." | agrees | NAT lowering is untouched; FIB type matching and TCP flag/MSS rules do not alter NAT or conntrack UDP translation behavior. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | `lowerDestinationLocalMatch` 4-byte host-order `uint32` compare and Linux IPv4 vs IPv6 `nft_fib` behavior | "`lowerDestinationLocalMatch` compares `expr.Fib{ResultADDRTYPE: true}` against a 4-byte host-order `uint32` `unix.RTN_LOCAL` (`binaryutil.NativeEndian.PutUint32`), and `CONFIG_NFT_FIB_INET` enables `expr.Fib` address-type lookups in `family inet` tables across hooks. On Linux IPv4 (`net/ipv4/netfilter/nft_fib_ipv4.c` `nft_fib4_eval_type` -> `inet_dev_addr_type`), address-type lookup queries only `RT_TABLE_LOCAL` and never reports `RTN_BLACKHOLE`, `RTN_UNREACHABLE`, or `RTN_PROHIBIT`; on IPv6 (`nft_fib6_eval_type`), all three are reported and `RTN_UNREACHABLE` also matches addresses with no route." | agrees | Under Choice C-2 Option A and exact-or-reject, `local`/`unicast`/`broadcast`/`multicast`/`anycast` are allowed on `ip`, `ip6`, and `inet`, while `blackhole`/`unreachable`/`prohibit` are allowed on IPv6 (`family ip6` and IPv6-only `family inet` terms, documenting no-route matching for `unreachable`) and refused at verify/commit on IPv4-capable terms (with follow-up Option C in `plan/post-release/features/spec-firewall-ipv4-fib-route-type-sets.md`); Wave 2 `TestFIBInetTCPFlagsAndMSSNetNS` settles `family inet` `CONFIG_NFT_FIB_INET` and IPv6 `blackhole`/`unreachable`/`prohibit` behavior on `7.3.0-ze`. |
| `docs/architecture/core-design.md` | Design decisions | VPP refusal for kernel-only FIB match | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP." | agrees | This spec adds `ze:backend "kernel"` to `leaf destination-local` (which lacked it) as well as new `container fib`; `tcp-flags` remains backend-agnostic because VPP supports masked TCP flags. |
| `docs/architecture/core-design.md` | Design decisions | Unified data-plane verdict across doors | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | `ze:backend "kernel"` enforces one verdict across start, commit, reload, and validate. |
| `docs/architecture/core-design.md` | Design decisions | VPP verifier vs `ze:backend` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | Leaves `connection-state` and `mark-set` untouched; `vpp.Verify` also refuses `MatchFIBType` beside `ze:backend "kernel"`. |
| `docs/architecture/core-design.md` | Design decisions | Data-plane selector naming | "Every data-plane selector names the plane it programs, `kernel` or `vpp`:" | agrees | Uses `ze:backend "kernel"`. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No BGP changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | No BGP changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps" | agrees | No BGP changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding" | agrees | No BGP changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }` and `policychain.Sets.NextHop` support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No BGP changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | No BGP changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Every automatic filter-chain member Ze inserts" | agrees | No BGP filter-chain changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Ze always starts. The configuration of one service never makes `ze start` exit" | agrees | Firewall remains essential under the 2026-11-29 row below. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "is superseded for the start: ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix." | agrees | Firewall itself holds boot per the row below. |
| `docs/architecture/core-design.md` | Design decisions | Essential services hold boot | "The essential services, which are the interfaces, the firewall, the FIB, the RIB, the IGPs (OSPF, IS-IS), BGP, static routes and every BGP filter, hold the boot:" | agrees | Firewall keeps `HoldsBoot: true`; missing `CONFIG_NFT_FIB_INET` when `family inet` FIB is configured refuses start cleanly. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | No mandatory changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running:" | agrees | Superseded by 2026-12-14 row below. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30 above." | agrees | Unchanged. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | No BGP changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "The two reactor commands that write to a peer's session under the reactor lock `r.mu` (`sendRouteRefreshContext`, `SoftClearPeer`)" | agrees | No BGP changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "An incomplete BGP peer definition, an undecodable peer family" | agrees | No BGP changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "An accepted configuration commit retries every BGP neighbour" | agrees | No BGP changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Unchanged; `fib { type [ ... ]; }` also uses a leaf-list so individual route types can be edited one at a time. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | No MPLS changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | No authz changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "A BGP prefix-list entry may name an address group (`policy address-group`)" | agrees | No BGP prefix-list changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "we should use/store the hash of the yang we pre-compiled" | agrees | Schema regenerated via `./le yang glue update`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "A fresh download generates the built-in YANG cache on its first build." | agrees | No generated YANG cache committed to git. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "The interactive CLI and config editor follow shell key conventions:" | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Feature owns its YANG nodes | "The settings a client gives feature X (the BFD timers or the BFD profile a BGP peer uses) are X's configuration." | agrees | `fib` and `tcp-flags` live in `ze-firewall-conf.yang`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`): Move them together with BGP BFD" | agrees | No BGP/BFD changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes:" | agrees | No BFD changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "A session editor (SSH, attached console) offers adoption when it opens:" | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "The adoption offer is by identity (account and origin)." | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "Adopting requires the `config set` permission" | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "Only the sessions of the same user and the same origin are offered" | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "The config editor's session verbs are verb first:" | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "The allow and deny source lists of a service are checked by the service itself" | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "`policy { address-group <name> }` is Ze's one named list of addresses and prefixes." | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "Refuse the commit: a deny, drop or reject rule that names an empty address group is refused at commit" | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "One keyword, `none`, may stand alone in any address list and means nobody:" | agrees | Unchanged (`tcp-flags none/<mask>` uses `none` for zero TCP flags set, distinct from address lists). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "A deny, drop or reject rule whose own address list is the literal `[ none ]` is accepted" | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "a deny, drop or reject rule that names an address group holding `none` is accepted and blocks nobody, as the literal `[ none ]` is:" | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "Every named definition a config references by `@name` lives under `policy`, and the firewall keeps none of its own:" | agrees | Child 4 adds no named definitions inside firewall tables. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "An address group names each source of its members by the form of its entries:" | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "A list may name a defined empty group alongside other members." | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group` with `interface`, `mark-group` with `mark` and `mac-group` with `mac` under `policy`." | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "A nonempty group with no address of the table’s family is refused even beside usable literals or groups." | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "The longest matching prefix wins across service `allow-from` and `deny-from`." | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "Equal-length matches on both service lists deny access." | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "A management access change that would lock out the committing session requires a confirmed commit" | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "Investigate chained set lookups and XFRM marks before setting any expansion limit on local IPsec" | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "An address group has at most one membership source among `cidr`, `dns`, `url`, `country` and `dynamic`." | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "An address group `url` accepts HTTP and HTTPS without a scheme warning." | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "Use the group-level `invert yes` modifier for the complement of membership." | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`." | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "The 2026-12-12 row above is narrowed under the Linux `nf_tables` limit: refuse `invert yes` on `dynamic` address groups" | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "Add `policy { address-pair-group <name> { pair <id> { source <cidr\|host>; destination <cidr\|host>; } } }` beside `address-group`, `port-group`, `interface-group`, `mark-group` and `mac-group`" | agrees | Unchanged; Child 4 adds no address-pair-group changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "Add `external` as a 6th mutually exclusive firewall-augmented membership source (`external { family ipv4\|ipv6; interval true\|false; size <n>; timeout <sec>; }`)" | agrees | Unchanged; Child 4 adds no external address-group changes. |
| `docs/architecture/address-group-owner.md` | Design decisions | Derived address-group decision row | "Replace `firewall domain-group` with an address group:" | agrees | Unchanged. |
| `docs/architecture/address-group-owner.md` | Design decisions | Derived address-group decision row | "Move the bounded change log for sourced address groups" | agrees | Unchanged. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | Derived firewall table decision row | "Static policy groups hold values without per-entry expiry." | agrees | Unchanged. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | Derived firewall table decision row | "All firewall tables referencing a dynamic policy group share its learned addresses." | agrees | Unchanged. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | Derived firewall table decision row | "Refresh the shared expiry of a learned address on each successful insertion." | agrees | Unchanged. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | Derived firewall table decision row | "The 2026-12-13 cross-table row above is narrowed under the Linux `nf_tables` limit: restrict each `dynamic` address group to at most one firewall table" | agrees | Unchanged. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | Derived firewall table decision row | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads" | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "The pipe wins: a command path names the subject and stops;" | agrees | No new CLI subcommands. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "A pipe operation works on the answer of the command before it." | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "When BGP graceful restart is enabled, reserve storage for its restart marker" | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "In `\| text` and `\| table` output, a record holding scalar keys beside a nested list" | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative" | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay:" | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "Each operational subject owns one rich, logically nested data tree." | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "`\| status` and `\| summary` are standard pipe commands across subjects." | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally." | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze." | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "`peer` vs `address` field names across all five `show bgp` peer-row commands:" | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "Uniform route payload shape and pipe lookup: every BGP route row" | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "Every command that has `\| limit` keys declares one default selector:" | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "When the one word typed after a command names a view that command registers" | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "A word left over after a command's declared grammar" | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "Every command declares, for each of its `\| limit` keys, the type of the key's value" | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "On `show bgp` and `show bgp rib`, whose `\| limit family` key has the BGP address family" | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "A configured object whose name is the word of a child command" | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "The one word typed after `show bgp rib` is an IP form and only an IP form" | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "`\| limit` is pre-processing: it narrows the command's own data" | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "The BGP peers are their own subject, `show bgp peer`, singular as every command is:" | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "`show bgp peer` answers the peer rows themselves, a list, not the overview record" | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "`show bgp \| summary` answers the BGP summary as the summary command of the other NOSes does" | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "In `\| text` and `\| table`, the state cell of each peer of `show bgp \| summary` takes the Junos" | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "A transition row of `show bgp peer \| history` names the configured peer in `name`" | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Lowercase kebab-case keys | "Every operational JSON key and every displayed CLI table heading is plain English, lowercase, hyphen-connected (`kebab-case`)" | agrees | All new YANG leaves (`fib`, `lookup`, `source-address`, `destination-address`, `type`, `invert`) and doctor codes are lowercase kebab-case. |
| `docs/architecture/api/process-protocol.md` | Design decisions | Derived process-protocol decision row | "Every engine operation names the message it carries or `none` with a reason" | agrees | No new process-protocol operations. |
| `docs/architecture/api/process-protocol.md` | Design decisions | Derived process-protocol decision row | "Engine-to-plugin event delivery never drops events on queue overflow;" | agrees | Unchanged. |
| `docs/architecture/api/process-protocol.md` | Design decisions | Derived process-protocol decision row | "At boot, a plugin that only an optional dependency edge loads" | agrees | Unchanged. |
| `docs/architecture/api/process-protocol.md` | Design decisions | Derived process-protocol decision row | "Narrow exception to the 2026-11-23 bus-filter profile rule: `process.NewProcess` mints one internal, non-wire boolean grant" | agrees | Unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | Derived web decision row | "No default: refuse to start Looking Glass unless auth-mode (open, token, or user) is explicitly configured." | agrees | Only `page_firewall.go` match formatting is extended; no auth changes. |
| `docs/architecture/web-interface.md` | Design decisions | Derived web decision row | "Login form + session cookie (matching the web UI), plus header auth for scripts/programs." | agrees | Unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | Derived web decision row | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | Unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | Derived web decision row | "Enforce each authenticated user's RBAC profile against the underlying show commands" | agrees | Unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | Derived web decision row | "A browser that presents no credential to the web UI, or to a looking glass in `user` mode" | agrees | Unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | Derived web decision row | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret`" | agrees | Unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | Derived web decision row | "The looking glass is a public service that needs neither TLS nor authentication." | agrees | Unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | Derived web decision row | "The RFC 8522 API follows the same rule as the rest of the looking glass:" | agrees | Unchanged. |
| `docs/architecture/fleet-interface.md` | Design decisions | Derived web/fleet decision row | "The proposed alarm defaults apply together." | agrees | No fleet UI changes. |
| `docs/architecture/fleet-interface.md` | Design decisions | Derived web/fleet decision row | "Thomas chose the following rule for Resource high at reconnect." | agrees | Unchanged. |
| `docs/architecture/fleet-interface.md` | Design decisions | Derived web/fleet decision row | "When a critical alarm becomes visible again after its cause clears" | agrees | Unchanged. |
| `docs/architecture/fleet-interface.md` | Design decisions | Derived web/fleet decision row | "For Force complete on a staged rollout, Thomas chose" | agrees | Unchanged. |
| `docs/architecture/fleet-interface.md` | Design decisions | Derived web/fleet decision row | "Thomas chose “Add the device Alarms tab”." | agrees | Unchanged. |
| `docs/architecture/fleet-interface.md` | Design decisions | Derived web/fleet decision row | "Do not build the fleet interface in ze by default;" | agrees | Unchanged. |
| `docs/architecture/cli/command-completion.md` | Design decisions | Derived completion decision row | "A keyed `\| limit` key that declares a value check completes its value from that declaration:" | agrees | Unchanged. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | Derived TLS decision row | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | Unchanged. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | Derived TLS decision row | "The web and looking glass use the shared `listenerTLSMaterial` precedence." | agrees | Unchanged. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | Derived TLS decision row | "A certificate that cannot be presented never stops ze from starting." | agrees | Unchanged. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | Derived TLS decision row | "In `open` mode the RFC 8522 API under `/.well-known/looking-glass/` answers on every listener" | agrees | Unchanged. |
| `docs/architecture/api/architecture.md` | Design decisions | Derived API decision row | "When `\| implied` modifies an existing config line" | agrees | Unchanged. |
| `docs/architecture/api/architecture.md` | Design decisions | Derived API decision row | "Everything on the bus is a participant named by its configuration path." | agrees | Unchanged. |
| `docs/architecture/api/architecture.md` | Design decisions | Derived API decision row | "A `send > to` list written on a participant replaces the destinations" | agrees | Unchanged. |
| `docs/architecture/api/architecture.md` | Design decisions | Derived API decision row | "A `receive > from` list limits who may address a participant." | agrees | Unchanged. |
| `docs/architecture/api/architecture.md` | Design decisions | Derived API decision row | "A send and a receive allow-list of message names (`send > allow`, `receive > allow`) exist" | agrees | Unchanged. |
| `docs/architecture/api/architecture.md` | Design decisions | Derived API decision row | "What is written on the participant and what is written in the `bus` section compile into one filter" | agrees | Unchanged. |
| `docs/architecture/api/architecture.md` | Design decisions | Derived API decision row | "The bus does not arbitrate between participants:" | agrees | Unchanged. |
| `docs/architecture/api/architecture.md` | Design decisions | Derived API decision row | "One display shows every registered default beside what the operator wrote" | agrees | Unchanged. |
| `docs/architecture/api/architecture.md` | Design decisions | Derived API decision row | "Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::1) only" | agrees | Unchanged. |
| `docs/architecture/api/architecture.md` | Design decisions | Derived API decision row | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | Unchanged. |
| `docs/architecture/api/architecture.md` | Design decisions | Derived API decision row | "An origin NLRI that carries an explicit `path-information`" | agrees | Unchanged. |
| `docs/architecture/api/architecture.md` | Design decisions | Derived API decision row | "The dissemination role graph is compiled once per input generation" | agrees | Unchanged. |
| `docs/architecture/api/architecture.md` | Design decisions | Derived API decision row | "An API config session (REST, gRPC, gNMI) commits its recorded changes" | agrees | Unchanged. |
| `docs/features/interfaces.md` | Design decisions | Derived interface decision row | "`ze init` claims every discovered device by default" | agrees | Unchanged. |
| `docs/features/interfaces.md` | Design decisions | Derived interface decision row | "`ze init --confirm` takes only an explicit answer:" | agrees | Unchanged. |
| `docs/features/interfaces.md` | Design decisions | Derived interface decision row | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative through configuration editing and `commit`; no `request interface` mutation command" | agrees | Unchanged. |
| `docs/architecture/config/syntax.md` | Design decisions | Derived config syntax decision row | "The short form at the edge of the tree is a screen display only." | agrees | `fib` uses standard YANG container/leaf-list syntax compatible with edge folding and canonical save. |
| `docs/architecture/config/syntax.md` | Design decisions | Derived config syntax decision row | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | Unchanged. |
| `docs/architecture/config/syntax.md` | Design decisions | Derived config syntax decision row | "A validation hint whose line is the line that opens a context" | agrees | Unchanged. |
| `docs/architecture/config/syntax.md` | Design decisions | Derived config syntax decision row | "A deactivated list entry never shares its key with another entry of the same list." | agrees | Unchanged. |
| `docs/architecture/config/syntax.md` | Design decisions | Derived config syntax decision row | "`ze config edit -f` refuses a config name the folder's store holds as a stored config" | agrees | Unchanged. |
| `docs/architecture/config/syntax.md` | Design decisions | Derived config syntax decision row | "`connection md5` of a BGP peer, a group and a dynamic group holds `password` alone." | agrees | Unchanged. |

## Data Flow (MANDATORY)

### Entry Point
1. `when { destination-local; }` in `family ip`, `ip6`, or `inet`.
2. `when { fib { lookup destination-address | source-address; type [ local | unicast | broadcast | multicast | anycast | blackhole | unreachable | prohibit ]; invert true|false; } }` (Choice C-1 Option A + Choice C-2 Option A: `local`/`unicast`/`broadcast`/`multicast`/`anycast` on `ip`/`ip6`/`inet`; `blackhole`/`unreachable`/`prohibit` on `family ip6` or IPv6-only `family inet` terms).
3. `when { protocol tcp; tcp-flags none/syn,rst; }` (and `<flags>/<mask>`) and `then { tcp-mss-clamp-to-pmtu; | tcp-mss-set <n>; }`.

### Transformation Path
1. **YANG & Parsing (`ze-firewall-conf.yang`, `model.go`, `config.go`, `yang/tcp_flags_test.go`):**
   - Add `ze:backend "kernel";` to existing `leaf destination-local` in `ze-firewall-conf.yang`, and lift `MatchDestinationLocal` to accept `FamilyInet` in `validate.go`.
   - Under Choice C-1 Option A, add `container fib { presence "..."; ze:backend "kernel"; leaf lookup { type enumeration { enum source-address; enum destination-address; } mandatory true; } leaf-list type { type enumeration { enum local; enum unicast; enum broadcast; enum multicast; enum anycast; enum blackhole; enum unreachable; enum prohibit; } min-elements 1; } leaf invert { type boolean; default false; } }` inside `grouping when-block`, parsed into value-type `MatchFIBType{Side FIBSide, Types FIBTypeMask, Invert bool}` (`FIBTypeMask` is a `uint16` bitmask so `accessor.go` `cloneMatch` needs no slice allocation). Document in YANG `description`/`ze:help` that `blackhole`, `unreachable`, and `prohibit` are IPv6-only on the `kernel` backend and that IPv6 `unreachable` also matches addresses with no route.
   - Extend `typedef tcp-flags` pattern to accept `<flag>(,<flag>)*`, `<flag>(,<flag>)*/<flag>(,<flag>)*`, and `none/(<flag>(,<flag>)*)`, keeping `leaf tcp-flags` free of `ze:backend`; update `tcp_flags_test.go` and `ParseTCPFlags` (`<flags>/<mask>` and `none/<mask>` -> `MatchTCPFlags{Flags: 0, Mask: mask}`).
2. **Validation (`validate.go`, `vpp/verify.go`):**
   - `MatchDestinationLocal` & `MatchFIBType`: allow `ip`, `ip6`, and `inet` tables (refuse `bridge`, `arp`, `netdev`); validate non-empty `Types` bitmask; reject on VPP in `vpp.Verify` (defense in depth beside `ze:backend "kernel"`).
   - **Option A IPv4 discard-type refusal:** When `MatchFIBType.Types` includes `blackhole`, `unreachable`, or `prohibit`, verify in `validate.go` whether the term can match IPv4 (`tbl.Family == FamilyIP`, or `tbl.Family == FamilyInet` where the term is not restricted to IPv6 — derived from `TermFamilyConstraint` in `policy_group.go` plus IPv6-only match predicates on `term.Matches`, including IPv6 `MatchSourceAddress`/`MatchDestinationAddress`, IPv6/IPv6-pair `MatchInSet`, `MatchICMPv6Type`, `MatchHopLimit`, `MatchIPv6HopLimitBelow`, and `MatchNDTargetAddress`). If the term can match IPv4, return a clear `*opererr.Error` explaining that Linux IPv4 `nft_fib` address-type lookup (`inet_dev_addr_type`) queries only `RT_TABLE_LOCAL` and never reports `blackhole`, `unreachable`, or `prohibit`, and naming the exact fix (move the term to a `family ip6` table or restrict the term to IPv6). Allow `blackhole`, `unreachable`, and `prohibit` on `family ip6` tables and IPv6-only `family inet` terms. Live RIB/`rtnetlink`-fed IPv4 per-type matching (Option C) is deferred to `plan/post-release/features/spec-firewall-ipv4-fib-route-type-sets.md`.
   - `MatchTCPFlags`: add `case MatchTCPFlags:` refusing `(Flags == 0 && Mask == 0)` and `(Mask != 0 && Flags &^ Mask != 0)`, while keeping `Mask == 0` valid when `Flags != 0` (matching the existing `model.go`/`lower_linux.go`/`vpp/translate.go` shorthand `Mask = Flags`).
3. **nftables Lowering (`internal/plugins/firewall/nft/lower_linux.go`):**
   - `lowerDestinationLocalMatch` works unchanged on `inet` once `CONFIG_NFT_FIB_INET` is loaded.
   - `lowerFIBTypeMatch` emits `expr.Fib{Register: 1, FlagDADDR/FlagSADDR: true, ResultADDRTYPE: true}` followed by:
     - Single route type: `expr.Cmp{Op: CmpOpEq / CmpOpNeq, Register: 1, Data: binaryutil.NativeEndian.PutUint32(rtn)}` (4-byte host-order `uint32`).
     - Multiple route types: anonymous constant `uint32` set holding each 4-byte host-order `uint32` `unix.RTN_*` value + `expr.Lookup{SourceRegister: 1, Invert: m.Invert}`.
   - `lowerTCPFlagsMatch` already lowers `Flags == 0, Mask != 0` accurately (`payload -> bitwise(mask) -> cmp(eq, 0)`).
4. **Renderers, Kernelcap, Docs & Appliance Kernel Pins:**
   - Update `internal/component/firewall/cmd/show.go` (`formatMatch`, `matchTypeName`) to format `MatchFIBType` AND fix `MatchTCPFlags` so when `v.Mask != 0 && v.Mask != v.Flags` it prints `none/<mask>` (when `Flags == 0`) or `<flags>/<mask>` instead of dropping `Mask`.
   - Update `explain.go` (`evalMatch`: `MatchFIBType` unevaluated) and `internal/component/web/page_firewall.go` (`matchSummary`).
   - Enrol `firewall-fib-inet` (`CONFIG_NFT_FIB_INET`, codes `doctor-firewall-fib-inet-unavailable` + `doctor-firewall-fib-inet-unknown`) in `internal/plugins/firewall/nft/kernelcap_linux.go` and `register_doctor_codes.go`, update `TestFirewallKernelCapabilitiesAreEnrolled`.
   - Add `CONFIG_NFT_FIB_INET=y` to `deploy/kernel/runtime/kernel.config`, pin `CONFIG_NFT_FIB_IPV4`, `CONFIG_NFT_FIB_IPV6`, and `CONFIG_NFT_FIB_INET` in `deploy/kernel/runtime/kernel.require` (updating the stale comment), and add `CONFIG_NFT_FIB_INET` to `deploy/kernel/runtime/runtime.require`.
   - Update `docs/guide/firewall.md` to document `family inet` `destination-local` / `fib` matching, IPv6-only scope for `blackhole`/`unreachable`/`prohibit`, and that IPv6 `unreachable` also matches addresses with no route.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| YANG config -> `firewall` component | `ParseFirewallConfig`, `ValidateTables` | No (unit tests) |
| `firewall` component -> `kernel` / `vpp` backends | `lowerFIBTypeMatch`, `lowerTCPFlagsMatch`, `vpp/translate.go`, `vpp/verify.go` | No (unit + netns tests) |
| `firewall` component -> CLI / web / trace | `internal/component/firewall/cmd/show.go`, `explain.go`, `web/page_firewall.go` | No (unit tests) |
| `kernel` backend -> `kernelcap` / `appliance` | `kernelcap.MustRegister`, `kernel.require`, `runtime.require` | No (unit tests) |

### Changed-Wire Census

**Search evidence:** Ran `rg -n 'MatchDestinationLocal|MatchTCPFlags' internal/ cmd/` and read `model.go`, `config.go`, `validate.go`, `policy_group.go`, `accessor.go`, `explain.go`, `internal/component/firewall/cmd/show.go`, `web/page_firewall.go`, `yang/tcp_flags_test.go`, `nft/lower_linux.go`, `vpp/translate.go`, `vpp/verify.go`, `deploy/kernel/runtime/{kernel.config,kernel.require,runtime.require}`.

| Wire | Role (writer / reader) | Carrier | Source evidence | Migration or preservation disposition |
|------|------------------------|---------|-----------------|---------------------------------------|
| `when { destination-local; }` + `when { fib { ... } }` -> `MatchDestinationLocal` / `MatchFIBType` | writer | `internal/component/firewall/config.go` (`parseWhenBlock`) | `config.go`, `parseWhenBlock` | `destination-local` lifted to `inet`; `MatchFIBType` uses value-type `uint16` bitmask. |
| `when { destination-local; }` + `when { fib { ... } }` -> `MatchDestinationLocal` / `MatchFIBType` | reader | `validate.go`, `explain.go`, `internal/component/firewall/cmd/show.go`, `web/page_firewall.go`, `nft/lower_linux.go`, `vpp/verify.go` | Exhaustive switch census | All 6 consumers updated; `validate.go` refuses IPv4-capable `blackhole`/`unreachable`/`prohibit` terms with `*opererr.Error`; the `kernel` backend emits 4-byte host-order `uint32` `RTN_*` compare/set. |
| `when { tcp-flags <flags>/<mask> \| none/<mask>; }` -> `MatchTCPFlags` | writer | `ze-firewall-conf.yang` (`typedef tcp-flags`) + `config.go` (`ParseTCPFlags`) | `yang/tcp_flags_test.go` | Adds both `<flags>/<mask>` and `none/<mask>` grammar; no `ze:backend` added (VPP already supports it). |
| `when { tcp-flags <flags>/<mask> \| none/<mask>; }` -> `MatchTCPFlags` | reader | `validate.go`, `internal/component/firewall/cmd/show.go` (`formatMatch`), `nft/lower_linux.go`, `vpp/translate.go`, `web/page_firewall.go` | `rg` census + `show.go` | Fixes `show.go` mask-drop bug and adds `validate.go` check (preserving `Mask == 0` shorthand when `Flags != 0`); `kernel` and `vpp` already handle it. |
| `kernelcap` enrolment `firewall-fib-inet` (`CONFIG_NFT_FIB_INET`) | writer | `internal/plugins/firewall/nft/{kernelcap_linux.go,register_doctor_codes.go}` | `kernelcap_linux_test.go` | Dual doctor codes; `CONFIG_NFT_FIB_{IPV4,IPV6,INET}` pinned in `kernel.require`, `CONFIG_NFT_FIB_INET` in `runtime.require`. |
| `kernelcap` enrolment `firewall-fib-inet` (`CONFIG_NFT_FIB_INET`) | reader | `internal/component/kernelcap`, `ze doctor`, `internal/appliance` (`TestEnrolledKernelSymbolsAreInRuntimeRequire`) | `deploy/kernel/runtime/runtime.require` | Verified by enrolment and runtime-require unit tests. |

## Wiring Test (MANDATORY)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `family inet` table with `destination-local;`, `fib { ... }`, `tcp-flags none/syn,rst;`, and `tcp-mss-clamp-to-pmtu;` | → | `ParseFirewallConfig` -> `ValidateTables` -> `nft.Apply` -> IPv4+IPv6 traffic proof | `internal/plugins/firewall/nft/fib_inet_mss_integration_linux_test.go` + `test/firewall/fib-inet-and-tcp-flags.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `family inet` chains with `when { destination-local; }` and `when { fib { lookup source-address\|destination-address; type [ local unicast broadcast multicast anycast ]; } }`, and IPv6 terms (`family ip6` or IPv6-only `family inet` terms) with `when { fib { lookup ...; type [ blackhole unreachable prohibit ]; } }` | Validates and applies on Linux; `destination-local;` and `fib { type [ local unicast ... ]; }` work dual-stack in `family inet` for IPv4 and IPv6; `fib { type [ blackhole unreachable prohibit ]; }` works on IPv6 (`family ip6` and IPv6-only `family inet` terms, with `unreachable` matching both unreachable routes and unrouted addresses) | None |
| AC-2 | Invalid configs at verify/commit: `fib { type [ blackhole \| unreachable \| prohibit ]; }` on any IPv4-capable term (`family ip` table or `family inet` term not restricted to IPv6), invalid FIB table families (`bridge`/`arp`/`netdev`), VPP backend FIB configs, and invalid programmatic `MatchTCPFlags` (`Flags == 0 && Mask == 0`, or `Mask != 0 && Flags &^ Mask != 0`) | Refused cleanly at verify/commit; IPv4-capable `blackhole`/`unreachable`/`prohibit` refusal returns `*opererr.Error` explaining Linux IPv4 `nft_fib` (`inet_dev_addr_type`) never reports those three types and giving the exact fix (move to `family ip6` or restrict the term to IPv6), while `Mask == 0` with `Flags != 0` remains valid | None |
| AC-3 | Each of the 8 route types (`local`, `unicast`, `broadcast`, `multicast`, `anycast`, `blackhole`, `unreachable`, `prohibit`), single and multi-type, normal and `invert true` | Lowered to 4-byte native-endian `uint32` `unix.RTN_*` compare or anonymous constant set lookup; proven per type in unit tests | None |
| AC-4 | `when { protocol tcp; tcp-flags syn/syn,rst; }` and `when { protocol tcp; tcp-flags none/syn,rst; }` | Accepted by YANG (without `ze:backend`), parses to `MatchTCPFlags{Flags: SYN, Mask: SYN\|RST}` and `{Flags: 0, Mask: SYN\|RST}`, formats as `tcp flags syn/syn,rst` and `tcp flags none/syn,rst` in `internal/component/firewall/cmd/show.go`, accepted by VPP translator, and in Linux netns `none/syn,rst` matches ACK-only packets while skipping SYN and RST | None |
| AC-5 | `family inet` forward mangle chain with `when { protocol tcp; tcp-flags syn/syn,rst; } then { tcp-mss-clamp-to-pmtu; }` and `tcp-mss-set 1360;` | Clamps TCP MSS option on both IPv4 and IPv6 SYN packets in Linux netns | None |
| AC-6 | `kernelcap` + appliance manifests | `firewall-fib-inet` enrolled with dual doctor codes; `TestFirewallKernelCapabilitiesAreEnrolled` and `TestEnrolledKernelSymbolsAreInRuntimeRequire` pass; `CONFIG_NFT_FIB_{IPV4,IPV6,INET}` pinned in `kernel.config` and `kernel.require` | None |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis | If wrong | Validated by | Status |
|----|-----------|-------|----------|--------------|--------|
| A-1 | Linux `nft_fib_inet` accepts `ResultADDRTYPE` with no interface flag on `prerouting`, `input`, `forward`, `output`, `postrouting` | `lowerDestinationLocalMatch` comment referencing `nft_fib_validate` | Restrict hook list in `validate.go` to exact kernel-accepted hooks | Linux netns integration test across hooks | unvalidated (proven in Wave 2 netns test) |
| A-2 | Linux IPv6 `nft_fib6_eval_type` reports `RTN_BLACKHOLE`, `RTN_UNREACHABLE` (including unrouted addresses), and `RTN_PROHIBIT` in `family ip6` and IPv6-only `family inet` tables on `7.3.0-ze` | Linux `net/ipv6/netfilter/nft_fib_ipv6.c` (`nft_fib6_eval_type`) | Narrow allowed IPv6 types in `validate.go` to exact kernel-supported set | Wave 2 `TestFIBInetTCPFlagsAndMSSNetNS` on `7.3.0-ze` | unvalidated (proven in Wave 2 netns test) |

## Subsystems changed

- `internal/component/firewall` - YANG (`fib` + `tcp-flags none/<mask>`), model (`MatchFIBType`), parser, validator (`FamilyInet` lift, IPv4-capable `blackhole`/`unreachable`/`prohibit` `*opererr.Error` refusal via `TermFamilyConstraint`/IPv6 predicates, and `MatchTCPFlags`), `explain.go`, `internal/component/firewall/cmd/show.go` (fix `Mask` display)
- `internal/component/web` - `page_firewall.go` (`matchSummary` for `MatchFIBType` and masked `MatchTCPFlags`)
- `internal/plugins/firewall/nft` - `lowerFIBTypeMatch`, `kernelcap` enrolment for `firewall-fib-inet` + dual doctor codes
- `internal/plugins/firewall/vpp` - `Verify` refusal for `MatchFIBType`
- `deploy/kernel/runtime` - pin `CONFIG_NFT_FIB_IPV4`, `CONFIG_NFT_FIB_IPV6`, `CONFIG_NFT_FIB_INET` in `kernel.config`, `kernel.require`, and `runtime.require`

## Design presentation

### What changes

1. **FIB address-type matching in `family inet` and IPv6 discard-route matching (Choices C-1 A + C-2 A):**
   - `when { destination-local; }` and `when { fib { lookup source-address|destination-address; type [ local unicast broadcast multicast anycast ]; invert true|false; } }` work across `family ip`, `family ip6`, and dual-stack `family inet`.
   - `when { fib { lookup ...; type [ blackhole unreachable prohibit ]; } }` works on IPv6 (`family ip6` tables and IPv6-only `family inet` terms, with `unreachable` also matching addresses with no route), while IPv4-capable terms (`family ip` or unrestricted `family inet`) using those three types are refused at verify/commit with `*opererr.Error` (follow-up live RIB/`rtnetlink`-fed IPv4 per-type sets are tracked in `plan/post-release/features/spec-firewall-ipv4-fib-route-type-sets.md`):
   ```
   firewall {
       table intercept {
           family inet;
           chain prerouting {
               type filter; hook prerouting; priority -150; policy accept;
               term skip-local {
                   when { destination-local; }
                   then { accept; }
               }
               term skip-local-src {
                   when { fib { lookup source-address; type [ local ]; } }
                   then { accept; }
               }
           }
       }
       table filter6 {
           family ip6;
           chain prerouting {
               type filter; hook prerouting; priority -150; policy accept;
               term drop-blackhole-src {
                   when { fib { lookup source-address; type [ blackhole unreachable prohibit ]; } }
                   then { drop; }
               }
           }
       }
   }
   ```
2. **`tcp-flags <flags>/<mask>` and `none/<mask>` + display fix + `family inet` MSS parity:** Operators can write `tcp-flags syn/syn,rst;` and `tcp-flags none/syn,rst;` on both kernel and VPP (both backends already lower `Mask` + `Flags`), CLI formatting displays the mask properly (`tcp flags none/syn,rst`), and dual-stack `tcp-mss-clamp-to-pmtu;` / `tcp-mss-set` is proven in `family inet`.
3. **Kernel enrolment & pins:** `CONFIG_NFT_FIB_INET` is enrolled in `kernelcap` (`firewall-fib-inet`) and pinned beside `CONFIG_NFT_FIB_IPV4`/`IPV6` in `kernel.config`, `kernel.require`, and `runtime.require`.

### Before and after

- **Before:** `destination-local;` lacks `ze:backend "kernel"` and is refused in `family inet`, general FIB route-type matching is unimplemented, neither `tcp-flags <flags>/<mask>` nor `tcp-flags none/<mask>` can be written in YANG and `internal/component/firewall/cmd/show.go` silently drops the TCP flag mask, and `CONFIG_NFT_FIB_INET` is unpinned.
- **After:** Operators use `destination-local;` and `fib` (`local`, `unicast`, `broadcast`, `multicast`, `anycast`) dual-stack in a single `family inet` table, use `fib` (`blackhole`, `unreachable`, `prohibit`) on IPv6 (`family ip6` or IPv6-only `family inet` terms) while IPv4-capable discard-type terms are refused cleanly at commit under exact-or-reject, and combine masked `tcp-flags` (`<flags>/<mask>` and `none/<mask>`) with dual-stack `tcp-mss-clamp-to-pmtu;` / `tcp-mss-set` with unified VPP refusal and kernel capability verification.

### Alternatives set aside

- **1-byte FIB compare:** Linux `nft_fib_eval` stores a 4-byte host-order `uint32`; 1-byte compare fails on little-endian/big-endian mismatch or kernel length check. Matching existing `lowerDestinationLocalMatch` (`binaryutil.NativeEndian.PutUint32`) is exact.
- **Accepting IPv4 `blackhole`/`unreachable`/`prohibit` via native `expr.Fib`:** Linux `nft_fib4_eval_type` calls `inet_dev_addr_type`, which queries only `RT_TABLE_LOCAL` and never reports those three route types; accepting them would silently never match IPv4 packets and violate exact-or-reject. Synthesizing live LPM-subtracted IPv4 sets (Option C) is deferred to `plan/post-release/features/spec-firewall-ipv4-fib-route-type-sets.md`.
- **Marking `tcp-flags` as `ze:backend "kernel"`:** Wrong and breaks `tcp_flags_test.go`, because VPP already supports masked `MatchTCPFlags`.

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Scope of FIB match and disposition of stale `plan/post-release/features/spec-firewall-fib-type-match.md` | **(A, recommended)** Implement both `family inet` `destination-local;` AND the general `when { fib { lookup source-address\|destination-address; type [ ... ]; invert ...; } }` match here (with `uint16` bitmask) and retire/remove the outdated 2026-11-08 skeleton `spec-firewall-fib-type-match.md` (which still uses retired `from` syntax); or **(B)** Keep Child 4 minimal (`destination-local;` in `family inet` + `tcp-flags none/<mask>` + MSS parity only) and leave general multi-type FIB matching for a refreshed `spec-firewall-fib-type-match.md`. | A (approved) |
| C-2 | Handling of Linux IPv4 `nft_fib4_eval_type` never reporting `blackhole`, `unreachable`, or `prohibit` | **(A, chosen)** Keep all 8 enum values in YANG; allow `local`/`unicast`/`broadcast`/`multicast`/`anycast` on `ip`/`ip6`/`inet`; allow `blackhole`/`unreachable`/`prohibit` on IPv6 (`family ip6` and IPv6-only `family inet` terms, documenting IPv6 `unreachable` no-route matching); refuse `blackhole`/`unreachable`/`prohibit` at commit/verify on IPv4-capable terms with `*opererr.Error`; and add follow-up skeleton spec `plan/post-release/features/spec-firewall-ipv4-fib-route-type-sets.md` for Option C (live RIB/`rtnetlink`-fed IPv4 per-type interval sets); **(B)** Drop `blackhole`/`unreachable`/`prohibit` from YANG; or **(C)** Implement live RIB/`rtnetlink`-fed IPv4 sets inside Child 4 now. | A + Option C skeleton spec (`spec-firewall-ipv4-fib-route-type-sets.md`), chosen by Thomas on 2026-12-18 ("I think we will do A and add a spec for C") |

Unverified Linux kernel fact this design rests on: "`lowerDestinationLocalMatch` compares `expr.Fib{ResultADDRTYPE: true}` against a 4-byte host-order `uint32` `unix.RTN_LOCAL` (`binaryutil.NativeEndian.PutUint32`), and `CONFIG_NFT_FIB_INET` enables `expr.Fib` address-type lookups in `family inet` tables across hooks. On Linux IPv4 (`net/ipv4/netfilter/nft_fib_ipv4.c` `nft_fib4_eval_type` -> `inet_dev_addr_type`), address-type lookup queries only `RT_TABLE_LOCAL` and never reports `RTN_BLACKHOLE`, `RTN_UNREACHABLE`, or `RTN_PROHIBIT`; on IPv6 (`nft_fib6_eval_type`), all three are reported and `RTN_UNREACHABLE` also matches addresses with no route." — `lowerDestinationLocalMatch` and `nft_fib4_eval_type` / `inet_dev_addr_type` source are verified; `family inet` `CONFIG_NFT_FIB_INET` hook behavior and IPv6 `blackhole`/`unreachable`/`prohibit` matching on `7.3.0-ze` are settled by Wave 2 Linux netns integration test `TestFIBInetTCPFlagsAndMSSNetNS`.

## TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestFIBInetAndGeneralFIBMatch` | `internal/component/firewall/fib_test.go`, `internal/plugins/firewall/nft/lower_fib_test.go` | AC-1, AC-2, AC-3 (4-byte host-order `uint32` compare/set for all 8 route types, `invert`, dual-stack `inet` acceptance for `local`/`unicast`/`broadcast`/`multicast`/`anycast`, IPv6 `family ip6` and IPv6-only `family inet` acceptance for `blackhole`/`unreachable`/`prohibit`, `*opererr.Error` refusal of `blackhole`/`unreachable`/`prohibit` on `family ip` and unrestricted `family inet` terms, and `bridge`/`arp`/`netdev`/VPP refusals) | |
| `TestTCPFlagsNoneMask` | `internal/component/firewall/yang/tcp_flags_test.go`, `internal/component/firewall/config_test.go`, `internal/component/firewall/validate_test.go`, `internal/component/firewall/cmd/show_test.go`, `internal/plugins/firewall/vpp/translate_test.go` | AC-2, AC-4 (`none/syn,rst` YANG, parse, invalid `Flags`/`Mask` refusals, `show.go` mask output, VPP parity) | |
| `TestFirewallKernelCapabilitiesAreEnrolled` + `TestEnrolledKernelSymbolsAreInRuntimeRequire` | `internal/plugins/firewall/nft/kernelcap_linux_test.go`, `internal/appliance/` | AC-6 (`firewall-fib-inet` enrolment and `runtime.require` parity) | |

### Integration / Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `TestFIBInetTCPFlagsAndMSSNetNS` | `internal/plugins/firewall/nft/fib_inet_mss_integration_linux_test.go` | AC-1, AC-4, AC-5 (dual-stack IPv4+IPv6 `destination-local` & `fib { type [ local unicast ]; }` in `family inet`, IPv6 `blackhole`/`unreachable`/`prohibit` in `family ip6` and IPv6-only `family inet` including unrouted addresses matching `unreachable`, `none/syn,rst` packet matching, dual-stack MSS clamping) | |
| `fib-inet-and-tcp-flags` | `test/firewall/fib-inet-and-tcp-flags.ci` | AC-1, AC-2, AC-4 daemon commit/show/refusal proof (including refusal of IPv4-capable `fib { type [ blackhole ]; }`) | |

## Implementation Steps

1. **Phase: YANG + Model + Validation + Renderers:** Lift `MatchDestinationLocal` to `FamilyInet`; add `MatchFIBType` (C-1 A) with YANG `description`/`ze:help` noting IPv6-only `blackhole`/`unreachable`/`prohibit` and IPv6 `unreachable` no-route matching; enforce C-2 Option A IPv4-capable refusal in `validate.go` (using `TermFamilyConstraint` + IPv6-only match predicates, returning `*opererr.Error`); add `none/<mask>` to `typedef tcp-flags` + `parseTCPFlags` + `validate.go` + `internal/component/firewall/cmd/show.go` mask fix + `web/page_firewall.go` + `explain.go` + `vpp/verify.go`.
2. **Phase: Lowering + Kernelcap + Appliance Pins:** Implement `lowerFIBTypeMatch`; enrol `firewall-fib-inet` with dual doctor codes; pin `CONFIG_NFT_FIB_{IPV4,IPV6,INET}` in `kernel.config`, `kernel.require`, and `runtime.require`.
3. **Phase: Proofs + Docs:** Run unit, Linux netns, and `.ci` tests; update `docs/guide/firewall.md` (including IPv4 vs IPv6 FIB route-type support and IPv6 `unreachable` no-route semantics) and remove superseded `spec-firewall-fib-type-match.md`.

## Checklist
- [ ] AC-1..AC-6 all verified
- [ ] Scoped unit tests, Linux netns integration test, and `.ci` test pass
- [ ] `docs/guide/firewall.md` updated
