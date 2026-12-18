# Spec: tproxy-intercept-1-tproxy-and-socket-match

| Field | Value |
|-------|-------|
| Status | ready |
| Scope | feature |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Post-release feature work (Child 1 of `spec-tproxy-intercept-0-umbrella.md`); adds firewall `tproxy` action and `socket-transparent` match for Linux transparent proxy interception. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-18 |

## Task

Add two Linux `nf_tables` primitives to Ze's firewall YANG model, typed Go model, validator, kernel backend, CLI/trace/web renderers, and kernel capability checks:

1. **Match `socket-transparent`** (`when { socket-transparent; }`) -> `firewall.MatchSocketTransparent{}` -> `expr.Socket{Key: expr.SocketKeyTransparent, Register: 1}` + `expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{1}}`.
2. **Action `tproxy`** (`then { tproxy { to-port <port>; to-address <ip>; } }`) -> `firewall.TProxy{Address netip.Addr, Port uint16}` -> `expr.Immediate` load(s) + `expr.TProxy{Family, TableFamily, RegAddr, RegPort}` on Linux prerouting chains.

Both primitives are kernel-only (`ze:backend "kernel"`), refused cleanly on VPP by both the unified data-plane compatibility gate and `vpp.Verify`, enrolled in `kernelcap` (`CONFIG_NFT_TPROXY`, `CONFIG_NFT_SOCKET`), and pinned in `deploy/kernel/runtime/{kernel.config,kernel.require,runtime.require}`.

### User Stories
1. **Transparent TCP/UDP interception:** An operator writes a `family inet` prerouting mangle term with `when { protocol tcp; ... }` and `then { tproxy { to-port 12345; } mark-set { value 0x1; } accept; }` so matched transit packets are handed to a local `IP_TRANSPARENT` socket and marked only when a matching socket exists (`NFT_BREAK` on miss skips `mark-set`).
2. **Already-intercepted socket bypass:** An operator writes an earlier prerouting term `when { protocol tcp; socket-transparent; } then { mark-set { value 0x1; } accept; }` so packets belonging to an already-established transparent socket are marked for local loopback delivery immediately without re-running downstream rules.
3. **Inspection and tracing:** Operators inspect configured terms via `FormatTables`, `show firewall trace`, and the web firewall workbench page, seeing clear `socket-transparent` and `tproxy to <addr>:<port>` / `tproxy to :<port>` summaries (note: `show firewall ruleset` renders counter rows `{name, packets, bytes}` only and is unchanged).

## Required Reading

### Architecture Docs
- [x] `ai/doors/system.md` - platform-wide registration and component/backend separation
- [x] `docs/architecture/firewall/README.md` - Component vs. backend-plugin boundary
- [x] `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` - 1:1 kernel tables and atomic batches
- [x] `docs/architecture/doctor-and-health-checks.md` - Kernel capabilities: one enrolment, three callers
- [x] `docs/architecture/core-design.md` - `## Design decisions` (data-plane selector, VPP refusal, firewall essential boot)
- [x] `docs/architecture/config/yang-config-design.md` - `## Design decisions`
- [x] `docs/architecture/web-interface.md` - `## Design decisions` and workbench rendering
- [x] `docs/architecture/le-tooling.md` - `vendorpatch` conventions
- [x] `standards/rfc/short/rfc4787.md` - derived governing standard for `internal/plugins/firewall/nft`

### Producing Source Read
- [x] `internal/component/firewall/yang/ze-firewall-conf.yang` - `grouping when-block`, `container when`, `container then`, `mark-set`, `dnat`/`snat`/`redirect`
- [x] `internal/component/firewall/model.go` - `Match`, `Action`, `Term`, `SetMark`, `Redirect`, `DNAT`, `SNAT`
- [x] `internal/component/firewall/config.go` - `ParseFirewallConfig`, `parseWhenBlock`, `parseThenBlockForTable`
- [x] `internal/component/firewall/validate.go` - `ValidateTables`, `validateMatch`, `validateAction`, hook/family checks
- [x] `internal/component/firewall/policy_group.go` - `TermFamilyConstraint`
- [x] `internal/component/firewall/explain.go` - `evalMatch`, `evalTermActions`
- [x] `internal/component/firewall/cmd/show.go` - `formatMatch`, `matchTypeName`, `formatAction`
- [x] `internal/component/web/page_firewall.go` - `matchSummary`, `actionSummary`
- [x] `internal/plugins/firewall/nft/lower_linux.go` - `lowerTerm`, `lowerTermForNFProto`, `lowerMatch`, `lowerAction`, `nfprotoGuard`
- [x] `internal/plugins/firewall/nft/kernelcap_linux.go` & `internal/plugins/firewall/nft/register_doctor_codes.go`
- [x] `internal/plugins/firewall/vpp/verify.go` - `Verify`
- [x] `internal/component/ike/dataplane/espform_firewall_linux.go` - `espFormExcludesESP`, `espFormHarmless`
- [x] `vendor/github.com/google/nftables/expr/tproxy.go` & `vendor/github.com/google/nftables/expr/socket.go`
- [x] `deploy/kernel/runtime/kernel.config`, `deploy/kernel/runtime/kernel.require`, `deploy/kernel/runtime/runtime.require`

## Current Behavior (MANDATORY)

- `internal/component/firewall/yang/ze-firewall-conf.yang` defines `grouping when-block` (`container when`) and `container then`. Neither `socket-transparent` nor `tproxy` exists. `mark-set` is a container (`mark-set { value 0x1; }`). `dnat`/`snat` use `leaf to { type nat-spec; }` and `redirect` uses `leaf to { type zt:port; }`.
- `parseThenBlockForTable` appends `SetMark` before terminal/NAT actions, and `lowerTermForNFProto` emits actions in raw slice order.
- `vendor/github.com/google/nftables/expr/tproxy.go` (`marshalData`) emits 4-byte big-endian `NFTA_TPROXY_FAMILY` and unconditionally marshals `NFTA_TPROXY_REG_PORT` even when `RegPort == 0`, while `unmarshal` decodes `NFTA_TPROXY_FAMILY` with `ad.Uint8()` (failing on a 4-byte attribute; `NFTA_TPROXY_REG_PORT` and `NFTA_TPROXY_REG_ADDR` already use `ad.Uint32()`).
- `internal/component/ike/dataplane/espform_firewall_linux.go` classifies `*expr.Socket` as harmless (`espFormHarmless`) and `*expr.TProxy` + `SetMark` as unsafe; `espFormExcludesESP` inspects only the first two expressions (`exprs[0..1]`).
- `internal/plugins/firewall/nft/kernelcap_linux.go` enrols `firewall-nftables` (`CONFIG_NF_TABLES`) and `firewall-flowtable` (`CONFIG_NFT_FLOW_OFFLOAD`); `TestFirewallKernelCapabilitiesAreEnrolled` asserts the exact enrolled set; `TestEnrolledKernelSymbolsAreInRuntimeRequire` asserts every enrolled symbol is in `deploy/kernel/runtime/runtime.require`.

**Behavior to preserve:** All existing firewall matches, actions, NAT placement checks, dynamic-group lowering, VPP refusals, and IPsec ESP fast-path detection.

**Behavior to change:** Add `MatchSocketTransparent` and `TProxy` end-to-end with kernel validation, canonical action ordering (`Counter`/`Log`/`Limit` -> `TProxy` -> `SetMark` -> terminal verdict), ESP-safe expression ordering (`meta l4proto` before `nfprotoGuard`), `TermFamilyConstraint` narrowing, CLI/trace/web formatting, `kernelcap` enrolment, and appliance kernel pinning.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Firewall abstract model & switches | `internal/component/firewall` (`model.go`, `config.go`, `validate.go`, `policy_group.go`, `explain.go`, `cmd/show.go`) + `internal/component/web/page_firewall.go` | Typed `Match` and `Action` interfaces parsed from `when`/`then` blocks, validated, traced, and rendered | Extends: adds `MatchSocketTransparent` and `TProxy` to every exhaustive switch and `TermFamilyConstraint` |
| Kernel nftables lowering | `internal/plugins/firewall/nft/lower_linux.go` (`lowerTermForNFProto`, `lowerMatch`, `lowerAction`) | Lowers `Term` to `[]expr.Any` per NF proto (splitting `family inet` into v4+v6 rules when family-specific expressions appear) | Extends: lowers `MatchSocketTransparent` and `TProxy`, enforces canonical `TProxy`-before-`SetMark` order, places `l4proto` guard first |
| Unified VPP refusal | `ze:backend "kernel"` + `internal/plugins/firewall/vpp/verify.go` | Refuses kernel-only firewall nodes uniformly across commit/reload/validate/doctor and defense-in-depth `vpp.Verify` | Extends: tags `socket-transparent` and `tproxy` with `ze:backend "kernel"` and rejects both in `vpp.Verify` |
| Kernel capability enrolment & appliance pinning | `internal/plugins/firewall/nft` (`kernelcap_linux.go`, `register_doctor_codes.go`), `deploy/kernel/runtime` (`kernel.config`, `kernel.require`, `runtime.require`) | Probes host kernel support, raises `CodeAbsent`/`CodeUnknown` doctor codes, and pins `=y` in appliance kernel builds | Extends: enrols `firewall-tproxy` (`CONFIG_NFT_TPROXY`) and `firewall-socket` (`CONFIG_NFT_SOCKET`) with dual doctor codes and pins all 6 symbols |
| Vendor patch mechanism | `internal/le/vendorpatch/` | Reproducible patches applied over `vendor/` packages | Extends: fixes `expr.TProxy.unmarshal` `NFTA_TPROXY_FAMILY` `Uint8()`->`Uint32()` bug (and `marshalData` `RegPort == 0` if optional `to-port` is chosen in C-1) |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | Firewall component vs kernel/vpp backends and web UI | "Every plugin, ours included, runs either internal (a goroutine in the daemon) or external (a forked subprocess that talks only over TLS and RPC)." | agrees | `MatchSocketTransparent` and `TProxy` live in `internal/component/firewall`; nftables lowering stays in `internal/plugins/firewall/nft` behind `firewall.Backend`. |
| `docs/architecture/firewall/README.md` | Component vs. backend-plugin boundary | Defines firewall model vs kernel/vpp plugin responsibilities | "Ze splits the firewall along dependency direction so neither the firewall engine nor any table producer imports a dataplane backend directly:" | agrees | Abstract model, parsing, and validation stay in `internal/component/firewall`; nftables expressions stay in `internal/plugins/firewall/nft`. |
| `docs/architecture/doctor-and-health-checks.md` | Kernel capabilities: one enrolment, three callers | Enrols `CONFIG_NFT_TPROXY` and `CONFIG_NFT_SOCKET` | "The enrolment is `internal/component/kernelcap`. A subsystem registers from its OWN package, and the registration carries five things: the subsystem name, the kernel feature, the configuration that requires it, the two diagnostic codes, and two functions." | agrees | `internal/plugins/firewall/nft/kernelcap_linux.go` enrols `firewall-tproxy` and `firewall-socket`, each with `CodeAbsent` + `CodeUnknown` in `register_doctor_codes.go`. |
| `standards/rfc/short/rfc4787.md` | Compliance Checklist | Derived governing standard for `internal/plugins/firewall/nft` | "[RFC4787-4.3-2] [MUST] REQ-6: The NAT mapping Refresh Direction MUST have a "NAT Outbound refresh behavior" of "True"." | agrees | `lowerSNAT`, `lowerDNAT`, and `lowerMasquerade` are untouched; TPROXY operates on prerouting filter chains without modifying NAT or conntrack UDP translation behavior. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | Vendored `expr.TProxy` netlink attribute marshaling/unmarshaling behavior | "Vendored `google/nftables/expr/tproxy.go` `marshalData` emits 4-byte big-endian `NFTA_TPROXY_FAMILY` and unconditionally emits `NFTA_TPROXY_REG_PORT` even when `RegPort == 0`, while `unmarshal` reads `NFTA_TPROXY_FAMILY` with `ad.Uint8()` (failing on a 4-byte attribute) and `NFTA_TPROXY_REG_PORT`/`NFTA_TPROXY_REG_ADDR` with `ad.Uint32()`." | agrees | Mandatory `to-port` (Choice C-1 A) avoids `RegPort == 0`, and a `vendorpatch` fixes `NFTA_TPROXY_FAMILY` decoding in `unmarshal`. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | Linux `tproxy` and `socket` kernel contract assumptions | "Linux `nf_tables` `tproxy` and `socket` rules require `prerouting` filter chains and TCP/UDP L4 matching for `tproxy`, use `Family: AF_INET`/`AF_INET6` in `inet` tables and `0` (`NFPROTO_UNSPEC`) in `ip`/`ip6` tables, return `NFT_BREAK` when no matching `IP_TRANSPARENT` socket exists (skipping trailing expressions such as `meta mark set`), and store 1-byte `1` for `NFT_SOCKET_TRANSPARENT`." | agrees | Marked `unverified` in `Facts`; settled by Wave 1 Linux netns integration test `TestTProxyEndToEndNetNS` against Ze's runtime kernel. |
| `docs/architecture/core-design.md` | Design decisions | Data-plane compatibility on VPP | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP." | agrees | Both `socket-transparent` and `tproxy` carry `ze:backend "kernel"` so commits on VPP fail cleanly. |
| `docs/architecture/core-design.md` | Design decisions | Unified data-plane verdict across doors | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | Using `ze:backend "kernel"` ensures commit, reload, validate, and start share one verdict. |
| `docs/architecture/core-design.md` | Design decisions | VPP verifier vs `ze:backend` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | `connection-state` and `mark-set` annotations are untouched; `tproxy` and `socket-transparent` have no VPP equivalent and carry `ze:backend "kernel"` plus explicit `vpp.Verify` refusals. |
| `docs/architecture/core-design.md` | Design decisions | Data-plane selector naming (`kernel` vs `vpp`) | "Every data-plane selector names the plane it programs, `kernel` or `vpp`:" | agrees | New YANG nodes annotate `ze:backend "kernel"`, never an implementation name. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No BGP policy changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | No BGP export chain changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps" | agrees | No BGP engine steps changed. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding" | agrees | No export chain folding changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }` and `policychain.Sets.NextHop` support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No BGP next-hop changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | No BGP route origination changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Every automatic filter-chain member Ze inserts" | agrees | No filter-chain insertions changed. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Ze always starts. The configuration of one service never makes `ze start` exit" | agrees | Unchanged; firewall stays an essential service under the 2026-11-29 row below. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "is superseded for the start: ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix." | agrees | Non-essential kernel-only features follow this rule; firewall itself holds boot per the row below. |
| `docs/architecture/core-design.md` | Design decisions | Essential services hold boot | "The essential services, which are the interfaces, the firewall, the FIB, the RIB, the IGPs (OSPF, IS-IS), BGP, static routes and every BGP filter, hold the boot:" | agrees | Firewall stays `HoldsBoot: true`; invalid `tproxy`/`socket-transparent` configs or missing kernel capabilities refuse start rather than silently dropping rules. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | No plugin mandatory changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running:" | agrees | Superseded by 2026-12-14 row below; no new recovery mode added. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30 above." | agrees | Keeps existing firewall plugin failure handling unchanged. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | No BGP reactor changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "An incomplete BGP peer definition, an undecodable peer family" | agrees | No BGP peer changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "An accepted configuration commit retries every BGP neighbour" | agrees | No BGP retry changes. |
| `docs/architecture/core-design.md` | Design decisions | Firewall address leaf-list | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Preserved; `tproxy` `to-address` is a single optional local listener IP, not an address match list. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | No MPLS changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | No authz changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "A BGP prefix-list entry may name an address group (`policy address-group`)" | agrees | No BGP prefix-list changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "we should use/store the hash of the yang we pre-compiled" | agrees | Schema regeneration via `./le yang glue update` preserves hash check. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "A fresh download generates the built-in YANG cache on its first build." | agrees | No generated YANG cache committed to git. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "The interactive CLI and config editor follow shell key conventions:" | agrees | No interactive keybinding changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Feature owns its YANG nodes | "The settings a client gives feature X (the BFD timers or the BFD profile a BGP peer uses) are X's configuration." | agrees | `socket-transparent` and `tproxy` are firewall nodes defined in `ze-firewall-conf.yang`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`): Move them together with BGP BFD" | agrees | No BGP/BFD changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes:" | agrees | No BFD changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "A session editor (SSH, attached console) offers adoption when it opens:" | agrees | No session editor changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "The adoption offer is by identity (account and origin)." | agrees | No adoption changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "Adopting requires the `config set` permission" | agrees | No permission changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "Only the sessions of the same user and the same origin are offered" | agrees | No session scoping changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "The config editor's session verbs are verb first:" | agrees | No editor verb changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "The allow and deny source lists of a service are checked by the service itself" | agrees | No service source-list changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | No WireGuard changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "`policy { address-group <name> }` is Ze's one named list of addresses and prefixes." | agrees | `TermFamilyConstraint` narrows `@address-group` references cleanly when `TProxy.Address` fixes the IP family. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "Refuse the commit: a deny, drop or reject rule that names an empty address group is refused at commit" | agrees | Empty-group refusal logic is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "One keyword, `none`, may stand alone in any address list and means nobody:" | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "A deny, drop or reject rule whose own address list is the literal `[ none ]` is accepted" | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "a deny, drop or reject rule that names an address group holding `none` is accepted and blocks nobody, as the literal `[ none ]` is:" | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "Every named definition a config references by `@name` lives under `policy`, and the firewall keeps none of its own:" | agrees | Child 1 adds no named definitions inside firewall tables. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "An address group names each source of its members by the form of its entries:" | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "A list may name a defined empty group alongside other members." | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group` with `interface`, `mark-group` with `mark` and `mac-group` with `mac` under `policy`." | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "A nonempty group with no address of the table’s family is refused even beside usable literals or groups." | agrees | `TermFamilyConstraint` preserves family checking for terms carrying `TProxy`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "The longest matching prefix wins across service `allow-from` and `deny-from`." | agrees | No service ACL changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "Equal-length matches on both service lists deny access." | agrees | No service ACL changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "A management access change that would lock out the committing session requires a confirmed commit" | agrees | No management lockout logic changed. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "Investigate chained set lookups and XFRM marks before setting any expansion limit on local IPsec" | agrees | No IPsec expansion changes; `l4proto` guard ordering preserves existing ESP fast path. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "An address group has at most one membership source among `cidr`, `dns`, `url`, `country` and `dynamic`." | agrees | Child 1 adds no group source. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "An address group `url` accepts HTTP and HTTPS without a scheme warning." | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "Use the group-level `invert yes` modifier for the complement of membership." | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`." | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "The 2026-12-12 row above is narrowed under the Linux `nf_tables` limit: refuse `invert yes` on `dynamic` address groups" | agrees | Unchanged. |
| `docs/architecture/address-group-owner.md` | Design decisions | Derived address-group decision row | "Replace `firewall domain-group` with an address group:" | agrees | Unchanged. |
| `docs/architecture/address-group-owner.md` | Design decisions | Derived address-group decision row | "Move the bounded change log for sourced address groups" | agrees | Unchanged. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | Derived firewall table decision row | "Static policy groups hold values without per-entry expiry." | agrees | Unchanged. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | Derived firewall table decision row | "All firewall tables referencing a dynamic policy group share its learned addresses." | agrees | Unchanged. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | Derived firewall table decision row | "Refresh the shared expiry of a learned address on each successful insertion." | agrees | Unchanged. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | Derived firewall table decision row | "The 2026-12-13 cross-table row above is narrowed under the Linux `nf_tables` limit: restrict each `dynamic` address group to at most one firewall table" | agrees | Keeps Ze's 1:1 kernel table model. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | Derived firewall table decision row | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads" | agrees | In-place chain updates continue to work identically for chains containing `TProxy` / `MatchSocketTransparent`. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "The pipe wins: a command path names the subject and stops;" | agrees | No new CLI subcommands or positional arguments. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "A pipe operation works on the answer of the command before it." | agrees | No pipe changes. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "When BGP graceful restart is enabled, reserve storage for its restart marker" | agrees | No BGP GR changes. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "In `\| text` and `\| table` output, a record holding scalar keys beside a nested list" | agrees | Existing firewall show/trace formats follow shared rendering. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | No BGP CLI changes. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative" | agrees | No interface CLI changes. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay:" | agrees | No shell interface changes. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "Each operational subject owns one rich, logically nested data tree." | agrees | No operational tree split. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "`\| status` and `\| summary` are standard pipe commands across subjects." | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally." | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze." | agrees | No identity-keyed map introduced. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "`peer` vs `address` field names across all five `show bgp` peer-row commands:" | agrees | No BGP show changes. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "Uniform route payload shape and pipe lookup: every BGP route row" | agrees | No route payload changes. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "Every command that has `\| limit` keys declares one default selector:" | agrees | No command limit changes. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "When the one word typed after a command names a view that command registers" | agrees | No command view changes. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "A word left over after a command's declared grammar" | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "Every command declares, for each of its `\| limit` keys, the type of the key's value" | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "On `show bgp` and `show bgp rib`, whose `\| limit family` key has the BGP address family" | agrees | No BGP command changes. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | No legacy spelling aliases added. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | No new views registered. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "A configured object whose name is the word of a child command" | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "The one word typed after `show bgp rib` is an IP form and only an IP form" | agrees | No BGP RIB CLI changes. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "`\| limit` is pre-processing: it narrows the command's own data" | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "The BGP peers are their own subject, `show bgp peer`, singular as every command is:" | agrees | No BGP CLI changes. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "`show bgp peer` answers the peer rows themselves, a list, not the overview record" | agrees | No BGP CLI changes. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "`show bgp \| summary` answers the BGP summary as the summary command of the other NOSes does" | agrees | No BGP CLI changes. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "In `\| text` and `\| table`, the state cell of each peer of `show bgp \| summary` takes the Junos" | agrees | No BGP CLI changes. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "A transition row of `show bgp peer \| history` names the configured peer in `name`" | agrees | No BGP CLI changes. |
| `docs/architecture/api/commands.md` | Design decisions | Lowercase kebab-case keys | "Every operational JSON key and every displayed CLI table heading is plain English, lowercase, hyphen-connected (`kebab-case`)" | agrees | All new YANG leaves (`socket-transparent`, `tproxy`, `to-port`, `to-address`) and doctor/trace fields are lowercase kebab-case. |
| `docs/architecture/api/process-protocol.md` | Design decisions | Derived process-protocol decision row | "Every engine operation names the message it carries or `none` with a reason" | agrees | No new process-protocol operations. |
| `docs/architecture/api/process-protocol.md` | Design decisions | Derived process-protocol decision row | "Engine-to-plugin event delivery never drops events on queue overflow;" | agrees | No event-bus delivery changes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | Derived process-protocol decision row | "At boot, a plugin that only an optional dependency edge loads" | agrees | Firewall stays mandatory/essential; no optional edge changes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | Derived process-protocol decision row | "Narrow exception to the 2026-11-23 bus-filter profile rule: `process.NewProcess` mints one internal, non-wire boolean grant" | agrees | No ExaBGP grant changes. |
| `docs/architecture/web-interface.md` | Design decisions | Derived web decision row | "No default: refuse to start Looking Glass unless auth-mode (open, token, or user) is explicitly configured." | agrees | Only `page_firewall.go` match/action text formatters are extended; no auth changes. |
| `docs/architecture/web-interface.md` | Design decisions | Derived web decision row | "Login form + session cookie (matching the web UI), plus header auth for scripts/programs." | agrees | No auth changes. |
| `docs/architecture/web-interface.md` | Design decisions | Derived web decision row | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | No API auth changes. |
| `docs/architecture/web-interface.md` | Design decisions | Derived web decision row | "Enforce each authenticated user's RBAC profile against the underlying show commands" | agrees | No RBAC changes. |
| `docs/architecture/web-interface.md` | Design decisions | Derived web decision row | "A browser that presents no credential to the web UI, or to a looking glass in `user` mode" | agrees | No login flow changes. |
| `docs/architecture/web-interface.md` | Design decisions | Derived web decision row | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret`" | agrees | No auth-mode changes. |
| `docs/architecture/web-interface.md` | Design decisions | Derived web decision row | "The looking glass is a public service that needs neither TLS nor authentication." | agrees | No LG changes. |
| `docs/architecture/web-interface.md` | Design decisions | Derived web decision row | "The RFC 8522 API follows the same rule as the rest of the looking glass:" | agrees | No LG API changes. |
| `docs/architecture/fleet-interface.md` | Design decisions | Derived web/fleet decision row | "The proposed alarm defaults apply together." | agrees | No fleet UI changes. |
| `docs/architecture/fleet-interface.md` | Design decisions | Derived web/fleet decision row | "Thomas chose the following rule for Resource high at reconnect." | agrees | No fleet UI changes. |
| `docs/architecture/fleet-interface.md` | Design decisions | Derived web/fleet decision row | "When a critical alarm becomes visible again after its cause clears" | agrees | No fleet UI changes. |
| `docs/architecture/fleet-interface.md` | Design decisions | Derived web/fleet decision row | "For Force complete on a staged rollout, Thomas chose" | agrees | No fleet UI changes. |
| `docs/architecture/fleet-interface.md` | Design decisions | Derived web/fleet decision row | "Thomas chose “Add the device Alarms tab”." | agrees | No fleet UI changes. |
| `docs/architecture/fleet-interface.md` | Design decisions | Derived web/fleet decision row | "Do not build the fleet interface in ze by default;" | agrees | No fleet build-tag changes. |
| `docs/architecture/cli/command-completion.md` | Design decisions | Derived completion decision row | "A keyed `\| limit` key that declares a value check completes its value from that declaration:" | agrees | No completion changes. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | Derived TLS decision row | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | No TLS listener changes. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | Derived TLS decision row | "The web and looking glass use the shared `listenerTLSMaterial` precedence." | agrees | No TLS precedence changes. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | Derived TLS decision row | "A certificate that cannot be presented never stops ze from starting." | agrees | No certificate handling changes. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | Derived TLS decision row | "In `open` mode the RFC 8522 API under `/.well-known/looking-glass/` answers on every listener" | agrees | No LG API changes. |
| `docs/architecture/api/architecture.md` | Design decisions | Derived API decision row | "When `\| implied` modifies an existing config line" | agrees | No implied-display changes. |
| `docs/architecture/api/architecture.md` | Design decisions | Derived API decision row | "Everything on the bus is a participant named by its configuration path." | agrees | No bus participant changes. |
| `docs/architecture/api/architecture.md` | Design decisions | Derived API decision row | "A `send > to` list written on a participant replaces the destinations" | agrees | No bus routing changes. |
| `docs/architecture/api/architecture.md` | Design decisions | Derived API decision row | "A `receive > from` list limits who may address a participant." | agrees | No bus receive changes. |
| `docs/architecture/api/architecture.md` | Design decisions | Derived API decision row | "A send and a receive allow-list of message names (`send > allow`, `receive > allow`) exist" | agrees | No bus allow-list changes. |
| `docs/architecture/api/architecture.md` | Design decisions | Derived API decision row | "What is written on the participant and what is written in the `bus` section compile into one filter" | agrees | No bus compilation changes. |
| `docs/architecture/api/architecture.md` | Design decisions | Derived API decision row | "The bus does not arbitrate between participants:" | agrees | No bus arbitration changes. |
| `docs/architecture/api/architecture.md` | Design decisions | Derived API decision row | "One display shows every registered default beside what the operator wrote" | agrees | No bus display changes. |
| `docs/architecture/api/architecture.md` | Design decisions | Derived API decision row | "Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::1) only" | agrees | No gNMI changes. |
| `docs/architecture/api/architecture.md` | Design decisions | Derived API decision row | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No BGP distribution changes. |
| `docs/architecture/api/architecture.md` | Design decisions | Derived API decision row | "An origin NLRI that carries an explicit `path-information`" | agrees | No ADD-PATH changes. |
| `docs/architecture/api/architecture.md` | Design decisions | Derived API decision row | "The dissemination role graph is compiled once per input generation" | agrees | No role graph changes. |
| `docs/architecture/api/architecture.md` | Design decisions | Derived API decision row | "An API config session (REST, gRPC, gNMI) commits its recorded changes" | agrees | No API config session changes. |
| `docs/features/interfaces.md` | Design decisions | Derived interface decision row | "`ze init` claims every discovered device by default" | agrees | No init changes. |
| `docs/features/interfaces.md` | Design decisions | Derived interface decision row | "`ze init --confirm` takes only an explicit answer:" | agrees | No init changes. |
| `docs/features/interfaces.md` | Design decisions | Derived interface decision row | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative through configuration editing and `commit`; no `request interface` mutation command" | agrees | No interface RPC changes. |
| `docs/architecture/le-tooling.md` | Design decisions | Derived `internal/le` decision row | "For Codex CLI, use the in-process adapter and verified reads." | agrees | Only adds a reproducible `vendorpatch` patch file; no hook adapter changes. |
| `docs/architecture/config/syntax.md` | Design decisions | Derived config syntax decision row | "The short form at the edge of the tree is a screen display only." | agrees | `tproxy` and `socket-transparent` use standard YANG container/leaf syntax compatible with edge folding and canonical save. |
| `docs/architecture/config/syntax.md` | Design decisions | Derived config syntax decision row | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | Unchanged. |
| `docs/architecture/config/syntax.md` | Design decisions | Derived config syntax decision row | "A validation hint whose line is the line that opens a context" | agrees | Unchanged. |
| `docs/architecture/config/syntax.md` | Design decisions | Derived config syntax decision row | "A deactivated list entry never shares its key with another entry of the same list." | agrees | Unchanged. |
| `docs/architecture/config/syntax.md` | Design decisions | Derived config syntax decision row | "`ze config edit -f` refuses a config name the folder's store holds as a stored config" | agrees | Unchanged. |

## Data Flow (MANDATORY)

### Entry Point
Config block under `firewall { table <name> { chain <name> { term <name> { when { socket-transparent; } then { tproxy { to-port <port>; to-address <ip>; } } } } } }`.

### Transformation Path
1. **YANG schema (`internal/component/firewall/yang/ze-firewall-conf.yang`):**
   - In `grouping when-block`: add `leaf socket-transparent { type empty; ze:backend "kernel"; description "Match packets belonging to an existing local transparent socket (IP_TRANSPARENT)."; }`.
   - In `container then`: add `container tproxy { presence "Transparently redirect packet to local IP_TRANSPARENT socket"; ze:backend "kernel"; leaf to-port { type zt:port; mandatory true; } leaf to-address { type zt:ip-address; } }` (pending Choice C-1 on whether `to-port` is mandatory or optional).
2. **Model & Parsing (`model.go`, `config.go`, `policy_group.go`):**
   - Add `MatchSocketTransparent struct{}` (`matchMarker()`) and `TProxy struct { Address netip.Addr; Port uint16 }` (`actionMarker()`).
   - Parse `socket-transparent` in `parseWhenBlock` and `tproxy` in `parseThenBlockForTable`.
   - Extend `TermFamilyConstraint` in `policy_group.go` so `TProxy` with an IPv4 `Address` constrains the term to `FamilyIPv4` and IPv6 `Address` constrains to `FamilyIPv6` (narrowing dual-family `@address-group` references cleanly in `family inet`).
3. **Validation (`validate.go` + `vpp/verify.go`):**
   - **`MatchSocketTransparent`:** allowed on `ip`, `ip6`, and `inet` tables (refused on `bridge`/`arp`/`netdev`); allowed on `prerouting`, `input`, `forward`, `output`, `postrouting` filter/route chains.
   - **`TProxy`:**
     - Allowed only in `ip`, `ip6`, or `inet` tables.
     - Allowed only on base chains with `hook prerouting` and `type filter` (or regular chains reachable only from `prerouting` filter chains — consistent with NAT placement checks). Refused on `input`, `forward`, `output`, `postrouting`, and on `type nat` chains (Linux `nft_tproxy_validate` rejects non-prerouting hooks and NAT chains).
     - Requires an explicit `MatchProtocol` matching `tcp` or `udp` (Linux `nft_tproxy_eval` inspects L4 ports; without an explicit TCP/UDP match it silently fails or breaks).
     - `Address` (when set) must match the table family (`ip` -> v4, `ip6` -> v6; `inet` accepts either and lowers only that family). `Port` must be `1..65535` (when mandatory per C-1).
     - Cannot combine with `DNAT`, `SNAT`, `Masquerade`, or `Redirect` in the same term.
   - **`vpp/verify.go`:** Explicitly refuse `MatchSocketTransparent` and `TProxy` with clear errors (defense in depth beside `ze:backend "kernel"`).
4. **nftables Lowering (`internal/plugins/firewall/nft/lower_linux.go`):**
   - **`MatchSocketTransparent`:** emits `expr.Socket{Key: expr.SocketKeyTransparent, Register: 1}` followed by `expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{1}}`.
   - **`TProxy`:**
     - For `family inet` with unspecified `Address`: emits TWO rules (one per NFProto: IPv4 with `TableFamily: TableFamilyINet, Family: unix.AF_INET` and IPv6 with `TableFamily: TableFamilyINet, Family: unix.AF_INET6`), each loading `Port` in network byte order (`binary.BigEndian.PutUint16`) into register 2 (`RegPort: 2`, `RegAddr: 0`).
     - For `family inet` with IPv4 (or IPv6) `Address`: emits ONE rule for that family, loading `Address.AsSlice()` into register 1 (`RegAddr: 1`) and `Port` into register 2 (`RegPort: 2`).
     - For `family ip` / `family ip6`: emits ONE rule with matching `TableFamily` and `Family: 0` (per Linux `nft_tproxy_init` which requires `NFTA_TPROXY_FAMILY == NFPROTO_UNSPEC` on non-inet tables, and `AF_INET`/`AF_INET6` on `inet` tables — verified against kernel `nft_tproxy_init` in netns test).
   - **Canonical Action Ordering in `lowerTermForNFProto`:** When a term contains `TProxy`, emit actions in strict order:
     1. Non-mutating observability/rate actions (`Counter`, `Log`, `Limit`)
     2. `TProxy` (so `NFT_BREAK` on no listening transparent socket short-circuits the rule BEFORE packet marking)
     3. `SetMark` / `SetConnMark` / `SetDSCP`
     4. Terminal verdict (`Accept`, `Drop`, `Jump`, `Goto`, `Return`)
   - **IPsec ESP Fast-Path Preservation (`espform_firewall_linux.go`):** When lowering a term containing `TProxy`, emit the `meta l4proto == tcp|udp` expression pair as the first two expressions (`exprs[0..1]`) BEFORE `nfprotoGuard` so `espFormExcludesESP` sees L4 protocol exclusion immediately and keeps the IPsec ESP fast path enabled.
5. **CLI, Trace, Web UI, Vendor Patch, Kernelcap & Appliance Kernel Pins:**
   - Update `explain.go` (`evalMatch` reports `MatchSocketTransparent` as unevaluated/host-socket-dependent; `evalTermActions` records `tproxy`), `cmd/show.go` (`formatMatch`, `matchTypeName`, `formatAction`), and `internal/component/web/page_firewall.go` (`matchSummary`, `actionSummary`).
   - Patch `vendor/github.com/google/nftables/expr/tproxy.go` (`unmarshal`) via `internal/le/vendorpatch/` so `NFTA_TPROXY_FAMILY` is decoded with `byte(ad.Uint32())` instead of `ad.Uint8()` (preserving round-trip readback).
   - Enrol `firewall-tproxy` (`CONFIG_NFT_TPROXY`, codes `doctor-firewall-tproxy-unavailable` + `doctor-firewall-tproxy-unknown`) and `firewall-socket` (`CONFIG_NFT_SOCKET`, codes `doctor-firewall-socket-unavailable` + `doctor-firewall-socket-unknown`) in `internal/plugins/firewall/nft/kernelcap_linux.go` and `register_doctor_codes.go`, updating `TestFirewallKernelCapabilitiesAreEnrolled`.
   - Add `CONFIG_NFT_TPROXY=y`, `CONFIG_NFT_SOCKET=y`, `CONFIG_NF_TPROXY_IPV4=y`, `CONFIG_NF_TPROXY_IPV6=y`, `CONFIG_NF_SOCKET_IPV4=y`, `CONFIG_NF_SOCKET_IPV6=y` to `deploy/kernel/runtime/kernel.config`, pin all 6 in `deploy/kernel/runtime/kernel.require`, and add `CONFIG_NFT_TPROXY` and `CONFIG_NFT_SOCKET` to `deploy/kernel/runtime/runtime.require`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| YANG config -> `firewall` component | `ParseFirewallConfig`, `ValidateTables`, `TermFamilyConstraint` | No (unit tests) |
| `firewall` component -> `kernel` / `vpp` backends | `firewall.Backend` / `firewall.Verifier` interfaces | No (unit + netns tests) |
| `kernel` backend -> Linux `nf_tables` | `google/nftables` netlink batch (`expr.Socket`, `expr.TProxy`) | No (Linux netns integration test) |
| `firewall` component -> `web` / `cmd` / `explain` | Type switches on `firewall.Match` and `firewall.Action` | No (unit tests) |
| `kernel` backend -> `kernelcap` / `doctor` / `appliance` | `kernelcap.MustRegister`, `register_doctor_codes.go`, `runtime.require` | No (unit tests) |

### Changed-Wire Census

**Search evidence:** Ran `rg -n 'MatchDestinationLocal|firewall\.Redirect' internal/ cmd/` and read `model.go`, `config.go`, `validate.go`, `policy_group.go`, `explain.go`, `cmd/show.go`, `web/page_firewall.go`, `nft/lower_linux.go`, `vpp/verify.go`, `espform_firewall_linux.go`.

| Wire | Role (writer / reader) | Carrier | Source evidence | Migration or preservation disposition |
|------|------------------------|---------|-----------------|---------------------------------------|
| `when { socket-transparent; }` -> `firewall.MatchSocketTransparent` | writer | `internal/component/firewall/config.go` (`parseWhenBlock`) | `config.go`, `parseWhenBlock` | New match leaf; additive. |
| `when { socket-transparent; }` -> `firewall.MatchSocketTransparent` | reader | `validate.go`, `explain.go`, `cmd/show.go`, `web/page_firewall.go`, `nft/lower_linux.go`, `vpp/verify.go` | Exhaustive switch census | All 6 consumers updated; VPP refuses via `ze:backend` + `Verify`. |
| `then { tproxy { to-port; to-address; } }` -> `firewall.TProxy` | writer | `internal/component/firewall/config.go` (`parseThenBlockForTable`) | `config.go`, `parseThenBlockForTable` | New action container; additive. |
| `then { tproxy { to-port; to-address; } }` -> `firewall.TProxy` | reader | `validate.go`, `policy_group.go` (`TermFamilyConstraint`), `explain.go`, `cmd/show.go`, `web/page_firewall.go`, `nft/lower_linux.go`, `vpp/verify.go` | Exhaustive switch census | All 7 consumers updated; canonical order emits `TProxy` before `SetMark`. |
| `expr.TProxy` netlink attributes (`NFTA_TPROXY_FAMILY`, `NFTA_TPROXY_REG_PORT`) | writer | `nft/lower_linux.go` + `vendor/github.com/google/nftables/expr/tproxy.go` (`marshalData`) | `tproxy.go`, `marshalData` | Mandatory `to-port` keeps `RegPort != 0`; `vendorpatch` fixes `NFTA_TPROXY_FAMILY` in `unmarshal`. |
| `expr.TProxy` netlink attributes (`NFTA_TPROXY_FAMILY`, `NFTA_TPROXY_REG_PORT`) | reader | Linux `nf_tables` (`nft_tproxy_init`) + `google/nftables` (`unmarshal`) | `tproxy.go`, `unmarshal` | Verified via netns round-trip readback test. |
| `kernelcap` enrolments (`firewall-tproxy`, `firewall-socket`) | writer | `internal/plugins/firewall/nft/kernelcap_linux.go` + `register_doctor_codes.go` | `kernelcap_linux_test.go`, `TestFirewallKernelCapabilitiesAreEnrolled` | Dual doctor codes per capability; enrolled test updated. |
| `kernelcap` enrolments (`firewall-tproxy`, `firewall-socket`) | reader | `internal/component/kernelcap`, `ze doctor`, `internal/appliance` (`TestEnrolledKernelSymbolsAreInRuntimeRequire`) | `deploy/kernel/runtime/runtime.require` | Both symbols added to `kernel.config`, `kernel.require`, and `runtime.require`. |

## Wiring Test (MANDATORY)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `firewall` config with `socket-transparent` and `tproxy` + `mark-set` | → | `ParseFirewallConfig` -> `ValidateTables` -> `nft.Apply` -> live `IP_TRANSPARENT` socket delivery | `internal/plugins/firewall/nft/tproxy_integration_linux_test.go` + `test/firewall/tproxy-and-socket-match.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `family inet` prerouting filter chain with `when { protocol tcp; socket-transparent; } then { mark-set { value 0x1; } accept; }` and `when { protocol tcp; destination-port 80; } then { tproxy { to-port 12345; } mark-set { value 0x1; } accept; }` | Parses, validates, applies cleanly on Linux; `FormatTables`, `show firewall trace`, and web workbench display `socket-transparent` and `tproxy to :12345` | None |
| AC-2 | Lowered expression order for term with `tproxy` + `mark-set` + `accept` | `meta l4proto` sits as the first two expressions (passing `espFormExcludesESP`); `expr.TProxy` sits BEFORE `expr.Meta{Key: MARK, SourceRegister: true}` so `NFT_BREAK` on missing listener skips marking | None |
| AC-3 | Live Linux netns test with `IP_TRANSPARENT` TCP+UDP listener on port 12345 + `ip rule fwmark 0x1 lookup 100` + `local` route on `lo` | (a) When listener is bound, transit TCP and UDP packets to a remote IP:80 arrive at the transparent listener with original source/dest addresses intact and packet counter increments; (b) when listener is closed, `tproxy` misses (`NFT_BREAK`), packet is NOT marked, and does not loop | None |
| AC-4 | Invalid placements: `tproxy` on `input`/`forward`/`output`/`postrouting` hook, on `type nat` chain, without `protocol tcp`/`udp`, combined with `dnat`/`snat`/`masquerade`/`redirect`, or with IPv6 `to-address` in `family ip` table | Refused at verify/commit with clear error naming the constraint | None |
| AC-5 | `tproxy { to-address 127.0.0.1; to-port 12345; }` with dual-family `@address-group` in `family inet` | `TermFamilyConstraint` narrows the term to IPv4 and lowers cleanly without IPv6 mismatch errors | None |
| AC-6 | Config containing `tproxy` or `socket-transparent` under VPP backend (`firewall backend vpp` or `interface backend vpp`) | Refused by unified data-plane compatibility gate (`ze:backend "kernel"`) and `vpp.Verify` | None |
| AC-7 | `kernelcap` + appliance kernel manifests | `firewall-tproxy` and `firewall-socket` pass `TestFirewallKernelCapabilitiesAreEnrolled` and `TestEnrolledKernelSymbolsAreInRuntimeRequire`; all 6 symbols pinned in `kernel.config` and `kernel.require` | None |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis | If wrong | Validated by | Status |
|----|-----------|-------|----------|--------------|--------|
| A-1 | Linux `nft_tproxy_init` requires `Family: AF_INET`/`AF_INET6` on `family inet` tables and `Family: 0` (`NFPROTO_UNSPEC`) on `family ip`/`ip6` tables | Linux kernel `net/netfilter/nft_tproxy.c` | Adjust `expr.TProxy.Family` in `lowerTProxy` | Netns integration test applying `ip`, `ip6`, and `inet` tables | unvalidated (proven in Wave 1 netns test) |
| A-2 | Linux `nft_socket_eval` for `NFT_SOCKET_TRANSPARENT` returns 1-byte `[]byte{1}` | `net/netfilter/nft_socket.c` (`nft_reg_store8`) | Adjust `expr.Cmp.Data` width | Netns integration test matching transparent socket | unvalidated (proven in Wave 1 netns test) |

## Subsystems changed

- `internal/component/firewall` - YANG schema, model, parser, validator, `TermFamilyConstraint`, trace/explain, CLI `show` formatting
- `internal/component/web` - `page_firewall.go` `matchSummary` and `actionSummary`
- `internal/plugins/firewall/nft` - `MatchSocketTransparent` and `TProxy` lowering, canonical action order, ESP-safe expression order, `kernelcap` enrolment + doctor codes
- `internal/plugins/firewall/vpp` - explicit refusal in `Verify`
- `internal/le/vendorpatch` - fix `expr.TProxy.unmarshal` `NFTA_TPROXY_FAMILY` `Uint8()`->`Uint32()` decode bug
- `deploy/kernel/runtime` - pin `CONFIG_NFT_TPROXY`, `CONFIG_NFT_SOCKET`, `CONFIG_NF_TPROXY_IPV4/6`, `CONFIG_NF_SOCKET_IPV4/6` in `kernel.config`, `kernel.require`, and `runtime.require`

## Design presentation

### What changes

Operators gain two kernel-only firewall primitives for transparent proxy interception:

```
firewall {
    table intercept {
        family inet;
        chain prerouting {
            type filter;
            hook prerouting;
            priority -150;
            policy accept;

            term existing {
                when { protocol tcp; socket-transparent; }
                then { mark-set { value 0x1; } accept; }
            }
            term redirect-to-proxy {
                when { protocol tcp; destination-port 80; }
                then { tproxy { to-port 12345; } mark-set { value 0x1; } accept; }
            }
        }
    }
}
```

Lowering enforces `meta l4proto` as the first two expressions (keeping IPsec ESP fast-path exclusion intact) and emits `expr.TProxy` before `SetMark` so a missing transparent listener (`NFT_BREAK`) never marks the packet. Both capabilities are enrolled in `kernelcap` and pinned in the appliance kernel manifests.

### Before and after

- **Before:** Ze's firewall cannot match existing transparent sockets or hand packets to a local `IP_TRANSPARENT` listener without modifying packet headers (`redirect` performs DNAT and destroys the original destination address).
- **After:** Operators declare `socket-transparent` and `tproxy` directly in `when`/`then` blocks; Ze validates hook/protocol/family rules at commit, refuses them on VPP, probes kernel support in `ze doctor`, and lowers them atomically.

### Alternatives set aside

- **Overloading `redirect` with a `transparent` flag:** `redirect` is a `type nat` action that rewrites destination IP/port via conntrack, whereas `tproxy` is a `type filter` prerouting action that leaves headers untouched and requires a separate `IP_TRANSPARENT` socket + policy routing. Mixing them would conflate hook/chain/NAT validation rules.
- **Accepting `tproxy` without `protocol tcp|udp`:** Linux `nft_tproxy_eval` requires TCP or UDP headers; silently lowering without an L4 protocol match would break IPsec ESP fast-path exclusion and produce silent packet drops.

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | `tproxy` port requirement and `vendorpatch` scope | **(A, recommended)** Require `to-port` mandatory inside `tproxy { to-port <port>; to-address <ip>; }` (matches every real TPROXY listener binding a dedicated proxy port, avoids `RegPort == 0` from vendored `google/nftables/expr/tproxy.go` `marshalData`, and patches only the `NFTA_TPROXY_FAMILY` `ad.Uint8()`->`ad.Uint32()` bug in `unmarshal` via `internal/le/vendorpatch/`); or **(B)** Allow optional `to-port` (preserve original destination port) by patching both `marshalData` (`RegPort != 0` guard) and `unmarshal` (`NFTA_TPROXY_FAMILY`) in `internal/le/vendorpatch/`. | pending |

Unverified Linux kernel fact this design rests on: "Linux `nf_tables` `tproxy` and `socket` rules require `prerouting` filter chains and TCP/UDP L4 matching for `tproxy`, use `Family: AF_INET`/`AF_INET6` in `inet` tables and `0` (`NFPROTO_UNSPEC`) in `ip`/`ip6` tables, return `NFT_BREAK` when no matching `IP_TRANSPARENT` socket exists (skipping trailing expressions such as `meta mark set`), and store 1-byte `1` for `NFT_SOCKET_TRANSPARENT`." — settled by Wave 1 Linux netns integration test `TestTProxyEndToEndNetNS` against Ze's runtime kernel.

## TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestParseAndValidateTProxyAndSocketTransparent` | `internal/component/firewall/tproxy_test.go` | AC-1, AC-4, AC-5 (parse, valid/invalid hooks, NAT conflict, protocol requirement, `TermFamilyConstraint`) | |
| `TestLowerTProxyAndSocketTransparent` | `internal/plugins/firewall/nft/lower_tproxy_test.go` | AC-2 (expression bytes, `l4proto` first passing `espFormExcludesESP`, `TProxy` emitted before `SetMark`, `inet` v4+v6 split vs address-pinned single rule) | |
| `TestFormatAndWebTProxyAndSocketTransparent` | `internal/component/firewall/cmd/show_test.go`, `internal/component/web/page_firewall_test.go`, `internal/component/firewall/explain_test.go` | AC-1 (CLI, trace, web formatting) | |
| `TestVPPVerifyRejectsTProxyAndSocketTransparent` | `internal/plugins/firewall/vpp/verify_test.go` | AC-6 (`vpp.Verify` refusal) | |
| `TestFirewallKernelCapabilitiesAreEnrolled` + `TestEnrolledKernelSymbolsAreInRuntimeRequire` | `internal/plugins/firewall/nft/kernelcap_linux_test.go`, `internal/appliance/` | AC-7 (enrolment + `runtime.require` parity) | |

### Integration / Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `TestTProxyEndToEndNetNS` | `internal/plugins/firewall/nft/tproxy_integration_linux_test.go` | AC-3 (live `IP_TRANSPARENT` TCP+UDP listener, readback round-trip, `NFT_BREAK` non-marking on closed listener) | |
| `tproxy-and-socket-match` | `test/firewall/tproxy-and-socket-match.ci` | AC-1, AC-4, AC-6 end-to-end daemon commit/show/refusal proof | |

## Implementation Steps

1. **Phase: Vendor patch + YANG + Model + Validation:** Patch `expr.TProxy` via `vendorpatch`; add `socket-transparent` and `tproxy` to `ze-firewall-conf.yang` (regen glue), `model.go`, `config.go`, `validate.go`, `policy_group.go`, `vpp/verify.go`.
2. **Phase: Lowering + Renderers:** Implement `lowerSocketTransparent`, `lowerTProxy`, canonical action ordering, and ESP-safe `l4proto` placement in `nft/lower_linux.go`; update `explain.go`, `cmd/show.go`, `web/page_firewall.go`.
3. **Phase: Kernelcap + Appliance Pins + Proofs:** Enrol `firewall-tproxy` and `firewall-socket` with dual doctor codes; pin all 6 symbols in `deploy/kernel/runtime/{kernel.config,kernel.require,runtime.require}`; run unit, Linux netns, and `.ci` tests; update `docs/guide/firewall.md`.

## Checklist
- [ ] AC-1..AC-7 all verified
- [ ] Scoped unit tests, Linux netns integration test, and `.ci` test pass
- [ ] `docs/guide/firewall.md` updated
