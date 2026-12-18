# Spec: tproxy-intercept-0-umbrella

| Field | Value |
|-------|-------|
| Status | ready |
| Scope | umbrella |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Post-release feature work enabling transparent proxy (TPROXY) interception and policy-routed loopback delivery end to end; nothing shipped is broken without it. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-18 |

## Task

Enable a Ze router running the Linux kernel data plane to transparently intercept forwarded IPv4 and IPv6 TCP/UDP flows to a local `IP_TRANSPARENT` proxy process — and route reply traffic back through local delivery — using declarative Ze configuration alone, with zero raw nft commands or `ip rule`/`ip route` side-scripts.

Transparent proxy interception on Linux requires four composable dataplane capabilities that Ze lacks or partially restricts today:

1. **Firewall `tproxy` action and `socket-transparent` match** (Child 1): prerouting interception to a local transparent socket (`expr.TProxy`), combined with packet marking and `socket transparent` (`expr.Socket`) bypass for already-intercepted flows.
2. **Routing-table static local routes and standalone mark-based routing rules** (Child 2): top-level `list routing-table <name>` carrying nested `static { route <prefix> { local { interface lo; } } }` routes (`RTN_LOCAL`, `SCOPE_HOST`, `rtproto.Static`), plus standalone mark/input-interface `ip rule` policy routing (`IP_MULTIPLE_TABLES` / `IPV6_MULTIPLE_TABLES`) without requiring `firewall` or `policy/route` conntrack machinery.
3. **Composite `(source, destination)` address-pair groups and externally populated firewall sets** (Child 3): correlated `(source, destination)` CIDR-pair matching over Linux `nf_tables` concatenated interval (PIPAPO) sets, plus an `external` group source whose table-scoped kernel set survives unrelated firewall reloads in place while an external daemon populates elements via netlink.
4. **`family inet` FIB address-type match and `tcp-flags` / MSS-clamp parity** (Child 4): lifting FIB address-type matching (`destination-local;` and general `fib` lookup) into `family inet` tables (pinning `CONFIG_NFT_FIB_INET`), adding `tcp-flags none/<mask>` parsing and masked display formatting (backing `tcp-flags none/syn,rst` on both kernel and VPP), and proving MSS clamping parity across IPv4/IPv6 in `family inet`.

### End-to-End Target Operator Configuration (Illustrative)

```
routing-table tproxy {
    id 100;
    static {
        route 0.0.0.0/0 { local { interface lo; } }
        route ::/0 { local { interface lo; } }
    }
}

routing-rule tproxy-v4 {
    priority 100;
    family ipv4;
    mark 0x1;
    mark-mask 0x1;
    table tproxy;
}

routing-rule tproxy-v6 {
    priority 100;
    family ipv6;
    mark 0x1;
    mark-mask 0x1;
    table tproxy;
}

policy {
    address-group bypass-targets {
        external { family ipv4; interval true; }
    }
    address-pair-group intercept-pairs {
        pair p1 { source 192.0.2.0/24; destination 198.51.100.0/24; }
    }
}

firewall {
    table intercept {
        family inet;
        chain prerouting {
            type filter;
            hook prerouting;
            priority -150;
            policy accept;

            term bypass-local {
                when { destination-local; }
                then { accept; }
            }
            term bypass-external {
                when { destination-address @bypass-targets; }
                then { accept; }
            }
            term existing-transparent {
                when { protocol tcp; socket-transparent; }
                then { mark-set { value 0x1; } accept; }
            }
            term intercept-tcp {
                when { protocol tcp; source-destination-address @intercept-pairs; }
                then { tproxy { to-port 12345; } mark-set { value 0x1; } accept; }
            }
        }
        chain forward {
            type filter;
            hook forward;
            priority -150;
            policy accept;

            term clamp-mss {
                when { protocol tcp; tcp-flags syn/syn,rst; }
                then { tcp-mss-clamp-to-pmtu; }
            }
        }
    }
}
```

## Child Specs

| # | Spec | Scope | Wave | Depends On | Status |
|---|------|-------|------|------------|--------|
| 1 | `spec-tproxy-intercept-1-tproxy-and-socket-match` | Firewall `tproxy` action, `socket-transparent` match, canonical action ordering, IPsec ESP fast-path preservation, `kernelcap` + appliance kernel pins | Wave 1 | - | done |
| 2 | `spec-tproxy-intercept-2-mark-routing-rules-and-local-routes` | Top-level `list routing-table` with nested `static { route ... { local { interface ...; } } }`, cycle-free `ConfigNeed` auto-loading, `internal/core/iprule` v4/v6+iif support, standalone mark routing rules | Wave 1 | - | done |
| 3 | `spec-tproxy-intercept-3-composite-and-external-sets` | `policy address-pair-group` (`source-destination-address @<name>` over PIPAPO concat+interval sets) and `external` group source with in-place reload/restore preservation | Wave 2 | Child 1 | closed |
| 4 | `plan/post-release/features/spec-tproxy-intercept-4-fib-inet-and-mss-clamp-parity.md` | `family inet` FIB address-type match (`CONFIG_NFT_FIB_INET`), `tcp-flags none/<mask>` grammar + display fix, MSS clamping parity, superseding stale `spec-firewall-fib-type-match.md` | Wave 2 | - | design |

## Required Reading

### Architecture Docs
- [x] `ai/doors/system.md` - platform-wide registration, single-command-registry, and dataplane boundaries
- [x] `docs/architecture/firewall/README.md` - component vs. backend-plugin firewall boundary
- [x] `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` - 1:1 kernel tables, dynamic/in-place reload preservation
- [x] `docs/architecture/static-routes.md` - named routing tables, `rtproto.Static`, Loc-RIB bypass for non-zero tables
- [x] `docs/architecture/policyroute/policy-routing.md` - fwmark allocation (`0x50000-0x5FFFF`), priorities (`100+`), `iprule` ownership
- [x] `docs/architecture/config/yang-config-design.md` - `policy` groups, client-settings ownership via `augment`, `BootHoldRoots`

## Current Behavior (MANDATORY)

**Source files read:**
- [x] `internal/component/firewall/model.go` - `Match`, `Action`, `Set` types; no `TProxy`, no `MatchSocketTransparent`, no pair set match
- [x] `internal/plugins/firewall/nft/lower_linux.go` - `lowerMatch`, `lowerAction`, `lowerDestinationLocalMatch`, `lowerTCPFlagsMatch`
- [x] `internal/plugins/routingtable/yang/ze-routing-table-conf.yang` - `container routing-table { list table ... }`
- [x] `internal/plugins/static/register.go` - `ConfigRoots: ["static"]`, `ConfigReads: ["routing-table"]`, `Dependencies: ["routing-table", ...]`
- [x] `internal/core/iprule/iprule.go` - `Mark`, `Source`, `ZeTableRanges`, `IPsecSourceGuardPriority` (`30000`)
- [x] `internal/plugins/policyroute/register.go` - hard `Dependencies: ["firewall"]`, `ConfigReads: ["policy"]`

**Behavior to preserve:** All existing firewall tables, NAT rules (`dnat`, `snat`, `masquerade`, `redirect`), dynamic address groups, static routes in main table, `policy route` PBR, IPsec ESP fast-path exclusion, and VPP dataplane refusals remain intact.

**Behavior to change:** Add the four child capabilities and prove their composition end-to-end in an isolated Linux network namespace with a live `IP_TRANSPARENT` TCP/UDP listener.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Small core + registration | `ai/doors/system.md`, `internal/component/plugin/registry` | Components and plugins register schemas, commands, backends, and `ConfigNeed` hooks via `init()` | Extends: each child registers its YANG augments, backend lowering, `kernelcap` checks, and `ConfigNeed` edges without cross-importing backends |
| Firewall multi-owner engine | `internal/component/firewall`, `internal/plugins/firewall/nft` | Lowers abstract `Table`/`Chain`/`Term` to Linux `nf_tables` batches with in-place updates for stateful sets | Extends (Children 1, 3, 4): adds `TProxy`, `MatchSocketTransparent`, concat/external sets, and `family inet` FIB |
| Named routing tables and static routes | `internal/plugins/routingtable`, `internal/plugins/static`, `internal/core/iprule` | Maps table names to numeric IDs and installs `rtproto.Static` routes and `ip rule` entries | Extends (Child 2): promotes `routing-table` to top-level list with augmented `static` block, `local` routes, and standalone mark rules |
| Policy groups and packet-set sources | `internal/component/policy`, `internal/core/policygroup` | Owns global `@name` groups (`address-group`, `port-group`, `interface-group`, `mark-group`, `mac-group`) and firewall-augmented packet-set sources (`dynamic`) | Extends (Child 3): adds `address-pair-group` and firewall-augmented `external` packet-set source |
| Kernel capability enrolment & appliance pinning | `internal/component/kernelcap`, `internal/plugins/firewall/nft`, `deploy/kernel/runtime` | Enrols host kernel capabilities with dual doctor codes and pins `=y` in `kernel.config`, `kernel.require`, and `runtime.require` | Extends (Children 1, 3, 4): enrols `firewall-tproxy`, `firewall-socket`, `firewall-concat-interval`, and `firewall-fib-inet` and pins runtime kernel symbols |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | Umbrella coordinates changes across firewall, policy, routing-table, static, web, and appliance kernel manifests | "Every plugin, ours included, runs either internal (a goroutine in the daemon) or external (a forked subprocess that talks only over TLS and RPC)." | agrees | Every child keeps backend-specific lowering in `internal/plugins/firewall/nft` and `internal/plugins/static`, communicates across plugins via config delivery and `internal/core/*`, and preserves process-boundary behavior. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | Vendored `expr.TProxy` marshaling/unmarshaling behavior referenced in R-1 | "Vendored `google/nftables/expr/tproxy.go` `marshalData` emits 4-byte big-endian `NFTA_TPROXY_FAMILY` and unconditionally emits `NFTA_TPROXY_REG_PORT` even when `RegPort == 0`, while `unmarshal` reads `NFTA_TPROXY_FAMILY` with `ad.Uint8()` (failing on a 4-byte attribute) and `NFTA_TPROXY_REG_PORT`/`NFTA_TPROXY_REG_ADDR` with `ad.Uint32()`." | agrees | Child 1 avoids `RegPort == 0` via mandatory `to-port` (Choice C-1) and patches `NFTA_TPROXY_FAMILY` `unmarshal` via `internal/le/vendorpatch/`. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | Linux `tproxy`/`socket` contract relied on by Child 1 and umbrella Data Flow | "Linux `nf_tables` `tproxy` requires `prerouting` filter chains and TCP/UDP L4 matching, while `socket` (`nft_socket_validate`) is valid on `prerouting`, `input`, and `output` chains (and rejected on `forward` and `postrouting`). Both use `Family: AF_INET`/`AF_INET6` in `inet`, `ip`, and `ip6` tables; `tproxy` returns `NFT_BREAK` when no matching `IP_TRANSPARENT` socket exists (skipping trailing expressions such as `meta mark set`), and `socket` stores 1-byte `1` for `NFT_SOCKET_TRANSPARENT`." | agrees | Verified by `TestTProxyEndToEndNetNS` on Linux `7.3.0-ze` inside Ze's QEMU guest. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | Linux PIPAPO Kconfig/framing assumption referenced in R-3 | "Linux `nf_tables` concatenated interval (PIPAPO) sets compile unconditionally into `nf_tables` with no `CONFIG_NFT_SET_PIPAPO` Kconfig option, take inclusive `[Key, KeyEnd]` elements (`IntervalEnd: false`), reject nested pairs in `nft_pipapo_insert` (`ENOTEMPTY`), and match 2x4-byte IPv4 concat loads in `NFT_REG32_00`/`NFT_REG32_01` and 2x16-byte IPv6 concat loads in `NFT_REG_1`/`NFT_REG_2`." | agrees | Marked `unverified` in `Facts` and settled by runtime kernel Kconfig inspection and Wave 2 netns test `TestPIPAPOAndExternalSetPreservationNetNS`; Child 3 uses a behavioral probe under `CONFIG_NF_TABLES` rather than pinning a nonexistent symbol and refuses nested or duplicate pairs at verify. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | `family inet` FIB address-type contract relied on by Child 4 and umbrella Data Flow | "`lowerDestinationLocalMatch` compares `expr.Fib{ResultADDRTYPE: true}` against a 4-byte host-order `uint32` `unix.RTN_LOCAL` (`binaryutil.NativeEndian.PutUint32`), and `CONFIG_NFT_FIB_INET` enables `expr.Fib` address-type lookups in `family inet` tables across hooks. On Linux IPv4 (`net/ipv4/netfilter/nft_fib_ipv4.c` `nft_fib4_eval_type` -> `inet_dev_addr_type`), address-type lookup queries only `RT_TABLE_LOCAL` and never reports `RTN_BLACKHOLE`, `RTN_UNREACHABLE`, or `RTN_PROHIBIT`; on IPv6 (`nft_fib6_eval_type`), all three are reported and `RTN_UNREACHABLE` also matches addresses with no route." | agrees | 4-byte host-order `uint32` compare and `nft_fib4_eval_type` / `inet_dev_addr_type` source are verified; `family inet` hook and IPv6 `blackhole`/`unreachable`/`prohibit` behavior under `CONFIG_NFT_FIB_INET` is marked `unverified` and settled by Wave 2 Linux netns test `TestFIBInetTCPFlagsAndMSSNetNS`. |
| `docs/architecture/static-routes.md` | Table selection and interface-only next hops | Umbrella Task and Child 2 place named-table static routes under `routing-table <name>` | "Main-table routes live under `static { table default { route ... } }` (table 0), while named-table static routes live inside top-level `routing-table <name> { id <n>; static { route ... } }` (augmented onto `ze-routing-table-conf` by `ze-static-conf.yang`)." | agrees | Child 2 landed this top-level `routing-table <name> { static { ... } }` layout with `ConfigNeed` auto-loading; the umbrella coordinates it with Children 1, 3, and 4. |
| `plan/records/ruling-policy-address-group-everywhere.md` | Decision | Umbrella Task and AC-1/AC-2 include `address-pair-group` | "The main session stated its reading back to him and he confirmed it: `policy { address-group <name> }` is Ze's single named address list, and every config place where an operator writes addresses or prefixes to match accepts `@name`, firewall terms included." | departs | Umbrella Task and AC-1/AC-2 coordinate Child 3's proposed `policy { address-pair-group <name> }` beside `address-group` for correlated `(source, destination)` pairs (Child 3 Choice C-1). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Umbrella Task and AC-1 include `address-pair-group` | "`policy { address-group <name> }` is Ze's one named list of addresses and prefixes. Every config leaf where an operator writes addresses or prefixes to match, in every protocol and every other part of the configuration, firewall terms included, accepts a member `@name` that names a group, and gains it by using one shared YANG type that carries the group reference. In Thomas's words (voice-transcribed): "Yes, using a policy statement is a good idea, but it means that we should effectively use it in BGP as well the specification make sure that we are going to reference it from all protocols and other section of the code". The main session stated the reading above back to him and he confirmed it." | departs | Umbrella coordinates Child 3's `policy { address-pair-group <name> }` for 2-tuple `(source, destination)` matching referenced as `@<name>` (Child 3 Choice C-1). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Umbrella Task includes `address-pair-group` | "Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group` with `interface`, `mark-group` with `mark` and `mac-group` with `mac` under `policy`." | departs | Umbrella coordinates Child 3 adding `address-pair-group` under `policy` beside the existing five typed groups (Child 3 Choice C-1). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Umbrella Task and AC-2 include `external` group source | "An address group has at most one membership source among `cidr`, `dns`, `url`, `country` and `dynamic`. A placeholder has none. Members of a bracketed match list are alternatives (OR). Different match conditions in one block must all hold (AND)." | departs | Umbrella coordinates Child 3 adding a 6th firewall-augmented `external` membership source for sets populated out-of-band over netlink (Child 3 Choice C-2). |

## Data Flow (MANDATORY)

### Entry Point
Operator commits a single Ze configuration combining `routing-table`, standalone mark routing rules, `policy` address/pair/external groups, and `firewall` prerouting/forward `family inet` chains.

### Transformation Path
1. Child 2 creates the named kernel routing table's `RTN_LOCAL` `0.0.0.0/0` and `::/0` routes on `lo` (`rtproto.Static = 251`) and installs IPv4/IPv6 `fwmark` policy rules pointing to that table.
2. Child 3 creates the table-scoped PIPAPO `(saddr, daddr)` set and `external` set in `inet ze_<table-name>`, preserving `external` elements across unrelated firewall reloads.
3. Child 4 lowers `when { destination-local; }` (and general FIB checks) in `family inet` using `CONFIG_NFT_FIB_INET` and 4-byte native-endian `uint32` route-type comparisons, and lowers `tcp-flags none/<mask>` + MSS clamping.
4. Child 1 lowers `when { socket-transparent; }` and `then { tproxy { ... } mark-set { ... } }` in canonical order (`tproxy` before `mark-set`, `l4proto` guard first to preserve IPsec ESP fast path).
5. On a matching transit packet: prerouting matches the flow, `tproxy` binds the packet to the local `IP_TRANSPARENT` socket, `mark-set` marks it, the `fwmark` `ip rule` routes it to the `local` route on `lo`, and the kernel delivers the packet to the local proxy socket without modifying packet addresses.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config engine -> `routing-table` / `static` / `policy` / `firewall` plugins | YANG schema compilation + `ConfigReads` / `ConfigNeed` transaction delivery | No (verified per child + umbrella netns test) |
| Firewall / static / routing-rule backends -> Linux netlink (`nf_tables`, `rtnetlink`) | Atomic nftables batch + `vishvananda/netlink` route/rule calls | No (verified in Linux netns integration tests) |

### Changed-Wire Census

**Search evidence:** Umbrella introduces no new wire of its own beyond the wires declared in Children 1–4. Each child owns its own Changed-Wire Census covering every new YANG node, model struct, nftables expression, and CLI/web display consumer.

| Wire | Role (writer / reader) | Carrier | Source evidence | Migration or preservation disposition |
|------|------------------------|---------|-----------------|---------------------------------------|
| Child 1–4 wires (delegated) | writer | Child specs 1–4 (`spec-tproxy-intercept-1..4`) | Umbrella scope table | Each child spec carries its complete writer/reader census and tests. |
| Child 1–4 wires (delegated) | reader | End-to-end TPROXY netns proof (`test/firewall/tproxy-intercept-e2e.ci`) | AC-1 | Umbrella proof exercises all four children together after Wave 2 closes. |

## Wiring Test (MANDATORY)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| End-to-end TPROXY config combining Children 1–4 | → | `tproxy` + `socket-transparent` + `routing-table` `local` + mark `routing-rule` + PIPAPO/external sets + `inet` FIB | `test/firewall/tproxy-intercept-e2e.ci` (umbrella integration proof) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | All four child specs implemented and closed; isolated Linux netns running an `IP_TRANSPARENT` TCP+UDP echo listener on `lo` with forwarded transit traffic | Forwarded IPv4 and IPv6 TCP/UDP connections whose `(saddr, daddr)` match the pair group (and not the externally populated bypass set or local destination) are intercepted by the local transparent listener with original peer/destination addresses intact; bypassed and local-destination flows are NOT intercepted | None |
| AC-2 | Unrelated firewall rule reload while an external writer holds entries in the `external` bypass set | External set elements survive reload intact and bypass continues working with zero packet drop to the proxy | None |
| AC-3 | Every kernel symbol enrolled across Children 1–4 | Present in `deploy/kernel/runtime/kernel.config`, `kernel.require`, and (for enrolled `kernelcap` symbols) `runtime.require`; `TestEnrolledKernelSymbolsAreInRuntimeRequire` and `TestFirewallKernelCapabilitiesAreEnrolled` pass | None |

## Risks & Assumptions

### Risks
- **R-1 (Vendored `google/nftables` `expr.TProxy` bug):** `vendor/github.com/google/nftables/expr/tproxy.go` (`marshalData`) unconditionally marshals `NFTA_TPROXY_REG_PORT` even when `RegPort == 0`, and `unmarshal` reads `NFTA_TPROXY_FAMILY` with `ad.Uint8()` instead of `ad.Uint32()` (whereas `NFTA_TPROXY_REG_PORT` already uses `ad.Uint32()`). Child 1 handles this via mandatory `to-port` and `internal/le/vendorpatch/`.
- **R-2 (`static` <-> `routing-table` dependency cycle on `ConfigNeed`):** Child 2 breaks the cycle cleanly by removing unused `"routing-table"` from `static.Dependencies` (keeping `ConfigReads: ["routing-table"]`).
- **R-3 (`CONFIG_NFT_SET_PIPAPO` does not exist in Linux 6.x/7.x Kconfig):** Upstream Linux folds `nft_set_pipapo.o` unconditionally into `nf_tables`. Child 3 uses a behavioral netns probe instead of pinning a nonexistent Kconfig symbol.
- **R-4 (Blast radius of promoting `routing-table` to top-level list):** Verified `rg` found 78 files referencing `routing-table` (including 6 `.ci` tests under `test/static/` and `test/reload/`). Child 2 migrates all of them atomically in one spec (pre-1.0, no backward-compat alias).

## Design presentation

### What changes

This umbrella coordinates four composable Linux dataplane specs that together enable declarative transparent proxy interception on Ze without raw nft commands or `ip` side-scripts:

1. **Child 1** adds firewall `tproxy` action and `socket-transparent` match (`when { socket-transparent; }`, `then { tproxy { to-port ...; } }`), canonical action ordering (`tproxy` before `mark-set`), IPsec ESP fast-path preservation, and `kernelcap` + appliance kernel pins.
2. **Child 2** promotes `routing-table` to a top-level list (`routing-table <name> { id ...; static { route ... { local { interface lo; } } } }`), adds `RTN_LOCAL` static routes (`rtproto.Static`), extends `internal/core/iprule` for IPv4/IPv6 + `iif`, and adds standalone mark-based routing rules.
3. **Child 3** adds `policy address-pair-group` (`source-destination-address @<name>` lowered to Linux `nf_tables` PIPAPO concatenated interval sets) and an `external` group source preserved across unrelated reloads and rollbacks.
4. **Child 4** lifts FIB address-type matching (`destination-local;` and general `fib`) into `family inet` (`CONFIG_NFT_FIB_INET`, 4-byte native-endian `uint32` compare), adds `tcp-flags none/<mask>` parsing + display fixes, and proves MSS clamping parity across IPv4/IPv6.

### Before and after

- **Before:** Operators cannot declare transparent proxy interception in Ze: firewall has no `tproxy` or `socket` expressions, `static` has no `local` route action or nested per-table block, there are no standalone fwmark `ip rule` entries independent of `policy/route` + `firewall`, there are no correlated `(saddr, daddr)` or externally populated sets, and `destination-local` is rejected in `family inet`.
- **After:** A single declarative Ze config expresses the full TPROXY datapath end-to-end across IPv4 and IPv6, verified in an isolated Linux network namespace.

### Alternatives set aside

- **Single monolithic spec:** Too large across 9 subsystems and mixes independent wave-1 kernel primitives (`tproxy`, `iprule`/`local`) with wave-2 set and FIB features. Splitting into 4 children lets Wave 1 (Children 1 & 2) and Wave 2 (Children 3 & 4) land cleanly with focused reviews.
- **External shell hook scripts (nft commands + `ip rule`):** Breaks Ze's declarative ownership, drift auditing, atomic reload/rollback, and `ze doctor` kernel capability checks.

### Documents departed from

1. **`docs/architecture/config/yang-config-design.md` (`## Design decisions`, 2026-12-11 and 2026-12-12 unary-group rows)** & **`plan/records/ruling-policy-address-group-everywhere.md` (`## Decision`)** — *Before:* `policy` holds five typed groups (`address-group`, `port-group`, `interface-group`, `mark-group`, `mac-group`) and only unary `address-group` for addresses/prefixes. *After:* Child 3 adds `policy { address-pair-group <name> }` for correlated `(source, destination)` CIDR pairs, referenced via `@<name>` (Child 3 Choice C-1).
2. **`docs/architecture/config/yang-config-design.md` (`## Design decisions`, 2026-12-12 5-source row)** — *Before:* an address group has at most one source among `cidr`, `dns`, `url`, `country`, and `dynamic`. *After:* Child 3 adds a 6th firewall-augmented source `external` for sets populated out-of-band via netlink (Child 3 Choice C-2).

### Choices for Thomas

All concrete design choices live in Children 1–4:
- **Child 1 C-1:** `tproxy { to-port <port>; to-address <ip>; }` with mandatory `to-port` (recommended) vs optional `to-port` (requires patching `marshalData` in `vendor/github.com/google/nftables/expr/tproxy.go`).
- **Child 2 C-1:** Standalone mark routing rules as top-level `routing-rule <name>` owned by `routing-table` (recommended — zero firewall dependency, clean VPP semantics) vs under `policy { routing-rule }` in `policyroute` (hard `firewall` dependency + `policy` `BootHoldRoots`).
- **Child 3 C-1 / C-2:** `policy address-pair-group` + `external` 6th source (explicit departures from `docs/architecture/config/yang-config-design.md`, `## Design decisions`) vs alternatives.
- **Child 4 C-1:** General `when { fib { ... } }` + `family inet` `destination-local;` superseding stale `spec-firewall-fib-type-match.md` (recommended) vs minimal `destination-local;` only.
- **Verified Linux kernel fact relied on by Child 1:** "Linux `nf_tables` `tproxy` requires `prerouting` filter chains and TCP/UDP L4 matching, while `socket` (`nft_socket_validate`) is valid on `prerouting`, `input`, and `output` chains (and rejected on `forward` and `postrouting`). Both use `Family: AF_INET`/`AF_INET6` in `inet`, `ip`, and `ip6` tables; `tproxy` returns `NFT_BREAK` when no matching `IP_TRANSPARENT` socket exists (skipping trailing expressions such as `meta mark set`), and `socket` stores 1-byte `1` for `NFT_SOCKET_TRANSPARENT`." — verified by Wave 1 Linux netns integration test `TestTProxyEndToEndNetNS` against Ze's runtime kernel.
- **Unverified Linux kernel fact relied on by Child 3 (settled before Wave 2 ships):** "Linux `nf_tables` concatenated interval (PIPAPO) sets compile unconditionally into `nf_tables` with no `CONFIG_NFT_SET_PIPAPO` Kconfig option, take inclusive `[Key, KeyEnd]` elements (`IntervalEnd: false`), reject nested pairs in `nft_pipapo_insert` (`ENOTEMPTY`), and match 2x4-byte IPv4 concat loads in `NFT_REG32_00`/`NFT_REG32_01` and 2x16-byte IPv6 concat loads in `NFT_REG_1`/`NFT_REG_2`." — settled by runtime kernel Kconfig inspection and Wave 2 Linux netns integration test `TestPIPAPOAndExternalSetPreservationNetNS`.
- **Unverified Linux kernel fact relied on by Child 4 (settled before Wave 2 ships):** "`lowerDestinationLocalMatch` compares `expr.Fib{ResultADDRTYPE: true}` against a 4-byte host-order `uint32` `unix.RTN_LOCAL` (`binaryutil.NativeEndian.PutUint32`), and `CONFIG_NFT_FIB_INET` enables `expr.Fib` address-type lookups in `family inet` tables across hooks. On Linux IPv4 (`net/ipv4/netfilter/nft_fib_ipv4.c` `nft_fib4_eval_type` -> `inet_dev_addr_type`), address-type lookup queries only `RT_TABLE_LOCAL` and never reports `RTN_BLACKHOLE`, `RTN_UNREACHABLE`, or `RTN_PROHIBIT`; on IPv6 (`nft_fib6_eval_type`), all three are reported and `RTN_UNREACHABLE` also matches addresses with no route." — `lowerDestinationLocalMatch` and `nft_fib4_eval_type` / `inet_dev_addr_type` source are verified; `family inet` `CONFIG_NFT_FIB_INET` hook behavior and IPv6 `blackhole`/`unreachable`/`prohibit` matching on `7.3.0-ze` are settled by Wave 2 Linux netns integration test `TestFIBInetTCPFlagsAndMSSNetNS`.

## Implementation Steps

1. **Wave 1 (parallelizable after approval):** Claim, implement, verify, review, and close Child 1 (`spec-tproxy-intercept-1`) and Child 2 (`spec-tproxy-intercept-2`).
2. **Wave 2 (after Wave 1):** Claim, implement, verify, review, and close Child 3 (`spec-tproxy-intercept-3`) and Child 4 (`spec-tproxy-intercept-4`).
3. **Umbrella closure:** Add and run `test/firewall/tproxy-intercept-e2e.ci` on Linux, confirm AC-1..AC-3 pass, then close the umbrella.

## Checklist

- [ ] All four child specs approved by Thomas and closed
- [ ] `test/firewall/tproxy-intercept-e2e.ci` passes on Linux (IPv4 + IPv6 TCP/UDP TPROXY + reload preservation)
- [ ] Docs (`docs/guide/firewall.md`, `docs/guide/static-routes.md`, `docs/guide/policy-routing.md`) updated by their owning children
