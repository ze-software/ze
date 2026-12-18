# Spec: tproxy-intercept-3-composite-and-external-sets

| Field | Value |
|-------|-------|
| Status | ready |
| Scope | feature |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Post-release feature work (Child 3 of `spec-tproxy-intercept-0-umbrella.md`); adds correlated `(source, destination)` address-pair groups over Linux PIPAPO concatenated interval sets and an `external` group source preserved across reloads and rollbacks. |
| RFC gaps | - |
| Depends | `plan/post-release/features/spec-tproxy-intercept-1-tproxy-and-socket-match.md` |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-18 |

## Task

Add two Linux `nf_tables` set capabilities to Ze's policy-group and firewall architecture:

1. **Correlated `(source, destination)` address-pair groups (`policy { address-pair-group <name> { ... } }`, referenced as `when { source-destination-address @<name>; }`):**
   - Unlike matching `source-address @a` AND `destination-address @b` (which evaluates the Cartesian product `A × B`), an `address-pair-group` matches only explicitly paired `(source-cidr, destination-cidr)` tuples.
   - Lowered on Linux to a **concatenated interval (`PIPAPO`) `nf_tables` set** per IP family (`pg2v4_<name>` and `pg2v6_<name>`, avoiding `pgp_` which is already taken by `port-group`):
     - **IPv4 pair (8 bytes):** load `ip saddr` (offset 12, len 4) into `unix.NFT_REG32_00` (`8`) and `ip daddr` (offset 16, len 4) into `unix.NFT_REG32_01` (`9`), then `expr.Lookup{SourceRegister: unix.NFT_REG32_00}` (NOT `NFT_REG_1`/`NFT_REG_2`, which are 16-byte registers!).
     - **IPv6 pair (32 bytes):** load `ip6 saddr` (offset 8, len 16) into `unix.NFT_REG_1` (`1`) and `ip6 daddr` (offset 24, len 16) into `unix.NFT_REG_2` (`2`), then `expr.Lookup{SourceRegister: unix.NFT_REG_1}`.
     - **PIPAPO interval encoding:** inclusive `[Key, KeyEnd]` with `IntervalEnd: false` (NOT half-open `[start, end+1)`), and NEVER `SetFlagConstant` on concatenated sets (avoids `google/nftables` `AddSet` double-`NFTA_SET_DESC` bug).
   - Note on Kconfig: upstream Linux >=5.6 compiles `nft_set_pipapo.o` unconditionally into `nf_tables` with no `CONFIG_NFT_SET_PIPAPO` Kconfig symbol (recorded as `unverified` in `table-ownership-and-shutdown-flush.md` `Facts`, settled by runtime kernel Kconfig check and Wave 2 netns test). Do NOT pin a non-existent Kconfig symbol; instead enrol `firewall-concat-interval` in `kernelcap` with `Kernel: "CONFIG_NF_TABLES"`, `ModuleSource: kernelcap.SourceModules`, `Modules: []string{"nf_tables"}` (already in `runtime.require`), dual doctor codes (`doctor-firewall-concat-interval-unavailable` + `doctor-firewall-concat-interval-unknown`), and a behavioral concat+interval probe.
2. **Externally populated firewall sets (`external` source augmented onto `policy address-group` and `policy address-pair-group` by `ze-firewall-conf.yang`):**
   - Defined in `ze-firewall-conf.yang` via `augment "/policy:policy/policy:address-group"` (and `augment "/policy:policy/policy:address-pair-group"`) and registered via `policygroup.RegisterPacketSetSource("external", ...)` (following the exact `dynamic` pattern so non-firewall builds carry zero `external` YANG nodes, obeying `yang-config-design.md` client-setting ownership).
   - Follows Linux `nf_tables` constraints established for `dynamic` sets:
     - **Refuses `invert yes` at commit** (`external` sets start empty; `NFT_LOOKUP_F_INV` on an empty set would match every packet).
     - **Single-table scoping (Decision 14):** each `external` group may be referenced by at most one firewall table (`1:1` kernel table model), so an external daemon populates one deterministic kernel set (`pg4_<name>`, `pg6_<name>`, `pg2v4_<name>`, `pg2v6_<name>`) in `inet ze_<table-name>`.
     - **In-place reload AND rollback preservation (Decision 15):** unrelated firewall reloads and `restore_linux.go` rollbacks update chains/rules in place without deleting the table or flushing surviving `external` sets; an incompatible pre-existing external set in the kernel (mismatched key type/flags/size) is refused rather than silently wiped; live elements are readable via `show firewall group`.

### User Stories
1. **Correlated source/destination interception:** An operator declares `policy { address-pair-group intercept-pairs { pair p1 { source 192.0.2.0/24; destination 198.51.100.0/24; } pair p2 { source 192.0.2.128/25; destination 203.0.113.0/24; } } }` and writes `when { source-destination-address @intercept-pairs; }` in a `family inet` chain without cross-matching `192.0.2.1 -> 203.0.113.1`.
2. **External control-plane feed:** An operator declares `policy { address-group bypass-targets { external { family ipv4; interval true; size 65536; } } }` (or an `external` pair group), references `@bypass-targets` from one firewall table, populates elements via netlink from an external proxy/controller, reloads unrelated firewall rules, and sees all externally populated entries survive intact and appear in `show firewall group`.

## Required Reading

### Architecture Docs
- [x] `ai/doors/system.md` - platform boundaries and registration
- [x] `docs/architecture/firewall/README.md` - Component vs. backend-plugin boundary
- [x] `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` - `## Design decisions` (Decisions 11–15: single-table scoping, in-place reload preservation)
- [x] `docs/architecture/config/yang-config-design.md` - `## Design decisions` (client settings via `augment`, `policy` groups, closed 5-source list, `invert yes` refusal on empty-at-start sets)
- [x] `docs/architecture/address-group-owner.md` - `## Design decisions`
- [x] `docs/architecture/doctor-and-health-checks.md` - Kernel capabilities: one enrolment, three callers
- [x] `docs/architecture/core-design.md` - `## Design decisions`
- [x] `docs/architecture/api/commands.md` - `## Design decisions`
- [x] `docs/architecture/api/process-protocol.md` - `## Design decisions`
- [x] `docs/architecture/plugin/plugin-system.md` - `## Design decisions`
- [x] `docs/architecture/rib/unified-locrib.md` - `## Design decisions`
- [x] `docs/architecture/config/syntax.md` - `## Design decisions`
- [x] `docs/architecture/web-interface.md` - `## Design decisions`
- [x] `plan/records/ruling-policy-address-group-everywhere.md` - `## Decision`
- [x] `standards/rfc/short/rfc4787.md` - derived governing standard for `internal/plugins/firewall/nft`

### Producing Source Read
- [x] `internal/core/policygroup/packetset.go` - `PacketSetSpec`, `RegisterPacketSetSource`
- [x] `internal/component/policy/yang/ze-policy-conf.yang` - `address-group`, `address-member`, typed groups
- [x] `internal/component/firewall/yang/ze-firewall-conf.yang` - `augment "/policy:policy/policy:address-group"` (`dynamic`), `grouping when-block`
- [x] `internal/component/firewall/policy_group.go` - `GroupSetPrefixPort` (`pgp_`), `GroupSetName`, `TermFamilyConstraint`
- [x] `internal/component/firewall/accessor.go` - `deepCopyTables`
- [x] `internal/component/firewall/model.go`, `config.go`, `validate.go`, `explain.go`, `cmd/show.go`
- [x] `internal/component/web/page_firewall.go` - `matchSummary`
- [x] `internal/plugins/firewall/nft/lower_linux.go`, `restore_linux.go`, `readback_linux.go`, `cmd_show.go`, `kernelcap_linux.go`, `register_doctor_codes.go`
- [x] `internal/plugins/firewall/vpp/verify.go`

## Current Behavior (MANDATORY)

- `internal/component/policy/yang/ze-policy-conf.yang` defines five typed groups (`address-group`, `port-group`, `interface-group`, `mark-group`, `mac-group`) using `address-member`, `zt:address`, `zt:ip-prefix` (no `zt:prefix`). There is no `address-pair-group`.
- `internal/core/policygroup/packetset.go` (`RegisterPacketSetSource`) lets `internal/component/firewall` register `dynamic` as a kernel-resident packet-set source augmented onto `/policy:policy/policy:address-group` by `internal/component/firewall/yang/ze-firewall-conf.yang`.
- `internal/component/firewall/policy_group.go` already reserves `GroupSetPrefixPort = "pgp_"` for port groups (`pg4_`, `pg6_`, `pgp_`, `pgi_`, `pgh_`, `pg4m_`, `pg6m_`).
- `internal/plugins/firewall/nft/backend_linux.go` and `internal/plugins/firewall/nft/restore_linux.go` perform in-place chain updates (`FlushChain`) for tables carrying surviving `SetFlagDynamic` sets, and `internal/plugins/firewall/nft/cmd_show.go` reads live elements from kernel sets implementing `dynamicSetReader`. `internal/plugins/firewall/nft/readback_linux.go` raises single-key sets (`raiseSetType`, `raiseKernelSet`) but does not yet decode concatenated pair sets.

**Behavior to preserve:** All existing `address-group` sources (`cidr`, `dns`, `url`, `country`, `dynamic`), `invert yes` rules, single-table `dynamic` scoping and reload preservation, VPP refusals, and `pgp_` port-group naming.

**Behavior to change:** Add `policy address-pair-group` + `when { source-destination-address @<name>; }` lowered via Linux PIPAPO concatenated interval sets (`NFT_REG32_00`/`01` for IPv4, `NFT_REG_1`/`2` for IPv6, inclusive `[Key, KeyEnd]`, `pg2v4_`/`pg2v6_` prefixes), add the firewall-augmented `external` source with single-table scoping and in-place reload/restore preservation + live `show firewall group` readback, and enrol behavioral `firewall-concat-interval` in `kernelcap`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Policy typed-group registry & reference sources | `internal/component/policy` (`register_reference.go`, `typed_group.go`, `address_group.go`) | Registers `ze:reference` sources, entry tree validators, and definition blocks for `address-group`, `port-group`, `interface-group`, `mark-group`, and `mac-group` | Extends: registers `policy-address-pair-group` reference source, entry validator, and definition block for `policy address-pair-group` |
| Packet-set source registration & YANG augment | `internal/core/policygroup/packetset.go` (`RegisterPacketSetSource`), `internal/component/firewall/yang/ze-firewall-conf.yang` | Augments `dynamic` onto `/policy:policy/policy:address-group` only when firewall is compiled in; refuses `invert yes` and prefix-only readers | Extends: registers `"external"` via the same mechanism on `address-group` and `address-pair-group` |
| In-place reload & restore for stateful sets | `internal/plugins/firewall/nft` (`backend_linux.go`, `restore_linux.go`, `cmd_show.go`) | Preserves `SetFlagDynamic` sets across unrelated reloads and rollbacks and reads live elements for `show firewall group` | Extends: generalizes surviving-set preservation and live readback to `SetFlagExternal` (refusing incompatible pre-existing external sets instead of silently deleting them) |
| Policy group set naming | `internal/component/firewall/policy_group.go` (`GroupSetName`) | Deterministic table-local kernel set names (`pg4_`, `pg6_`, `pgp_`, `pgi_`, `pgh_`) | Extends: adds `pg2v4_` and `pg2v6_` prefixes for IPv4/IPv6 pair sets |
| Behavioral `kernelcap` enrolment | `internal/plugins/firewall/nft` (`kernelcap_linux.go`, `register_doctor_codes.go`) | Enrols kernel features with `Kernel`, `ModuleSource`, `Modules`, and `CodeAbsent` + `CodeUnknown` doctor codes | Extends: enrols `firewall-concat-interval` (`Kernel: "CONFIG_NF_TABLES"`, `ModuleSource: kernelcap.SourceModules`, `Modules: []string{"nf_tables"}`) with a behavioral concat+interval probe |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | Policy vs firewall vs kernel/vpp separation | "Every plugin, ours included, runs either internal (a goroutine in the daemon) or external (a forked subprocess that talks only over TLS and RPC)." | agrees | `policy` defines `address-pair-group` schema/registry; `firewall` augments `external` and lowers sets via the `kernel` backend without cross-importing backends. |
| `docs/architecture/firewall/README.md` | Component vs. backend-plugin boundary | Firewall model vs kernel/vpp plugin boundary | "Ze splits the firewall along dependency direction so neither the firewall engine nor any table producer imports a dataplane backend directly:" | agrees | Abstract pair/external set specs live in `internal/core/policygroup` and `internal/component/firewall`; PIPAPO lowering and kernel set preservation live in `internal/plugins/firewall/nft`. |
| `docs/architecture/doctor-and-health-checks.md` | Kernel capabilities: one enrolment, three callers | Enrols behavioral concat+interval probe | "The enrolment is `internal/component/kernelcap`. A subsystem registers from its OWN package, and the registration carries five things: the subsystem name, the kernel feature, the configuration that requires it, the two diagnostic codes, and two functions." | agrees | `internal/plugins/firewall/nft/kernelcap_linux.go` enrols `firewall-concat-interval` with `Kernel: "CONFIG_NF_TABLES"`, `ModuleSource: kernelcap.SourceModules`, `Modules: []string{"nf_tables"}`, dual doctor codes, and a behavioral probe. |
| `standards/rfc/short/rfc4787.md` | Compliance Checklist | Derived governing standard for `internal/plugins/firewall/nft` | "[RFC4787-4.3-2] [MUST] REQ-6: The NAT mapping Refresh Direction MUST have a "NAT Outbound refresh behavior" of "True"." | agrees | NAT lowering is untouched; concatenated and external sets are match-only filter primitives that do not alter UDP NAT translation behavior. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | Vendored `Conn.AddSet` double-`NFTA_SET_DESC` behavior and `unix` register constants | "Vendored `google/nftables/set.go` `Conn.AddSet` emits a first `NFTA_SET_DESC` attribute when `Set.Constant` is true and a second `NFTA_SET_DESC` when `Set.Size > 0` or `Set.Concatenation` is true; `vendor/golang.org/x/sys/unix/ztypes_linux.go` defines 16-byte `NFT_REG_1..4` (`0x1..0x4`) and 4-byte `NFT_REG32_00..15` (`0x8..0x17`)." | agrees | Concatenated sets keep `Constant: false` (avoiding duplicate `NFTA_SET_DESC`) and pack IPv4 pairs into `NFT_REG32_00`/`NFT_REG32_01` and IPv6 pairs into `NFT_REG_1`/`NFT_REG_2`. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | Linux PIPAPO inclusive framing, nested-pair refusal, register packing, and Kconfig presence | "Linux `nf_tables` concatenated interval (PIPAPO) sets compile unconditionally into `nf_tables` with no `CONFIG_NFT_SET_PIPAPO` Kconfig option, take inclusive `[Key, KeyEnd]` elements (`IntervalEnd: false`), reject nested pairs in `nft_pipapo_insert` (`ENOTEMPTY`), and match 2x4-byte IPv4 concat loads in `NFT_REG32_00`/`NFT_REG32_01` and 2x16-byte IPv6 concat loads in `NFT_REG_1`/`NFT_REG_2`." | agrees | Verified by `TestPIPAPOAndExternalSetPreservationNetNS` on Linux `7.3.0-ze`, Ze 7.3 runtime kernel `.config` inspection, and `nft_pipapo_insert` nested-pair rejection enforced at verify time. |
| `plan/records/ruling-policy-address-group-everywhere.md` | Decision | Governs named address lists under `policy` | "The main session stated its reading back to him and he confirmed it: `policy { address-group <name> }` is Ze's single named address list, and every config place where an operator writes addresses or prefixes to match accepts `@name`, firewall terms included." | departs | Proposes `policy { address-pair-group <name> }` beside `address-group` for correlated `(source, destination)` CIDR tuples, which unary `address-group` cannot represent (presented in Choice C-1 for Thomas's decision). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Named address list ruling | "`policy { address-group <name> }` is Ze's one named list of addresses and prefixes. Every config leaf where an operator writes addresses or prefixes to match, in every protocol and every other part of the configuration, firewall terms included, accepts a member `@name` that names a group, and gains it by using one shared YANG type that carries the group reference. In Thomas's words (voice-transcribed): "Yes, using a policy statement is a good idea, but it means that we should effectively use it in BGP as well the specification make sure that we are going to reference it from all protocols and other section of the code". The main session stated the reading above back to him and he confirmed it." | departs | Adds `policy { address-pair-group <name> }` for ordered `(source, destination)` address-prefix pairs, referenced via `@name` from `when { source-destination-address @<name>; }` through a shared `policy-address-pair-group` reference source (Choice C-1). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Typed group list names under `policy` | "Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group` with `interface`, `mark-group` with `mark` and `mac-group` with `mac` under `policy`." | departs | Extends the `policy` typed-group family with `address-pair-group` holding `pair { source; destination; }` entries (Choice C-1). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Closed 5-source list for address groups | "An address group has at most one membership source among `cidr`, `dns`, `url`, `country` and `dynamic`. A placeholder has none. Members of a bracketed match list are alternatives (OR). Different match conditions in one block must all hold (AND)." | departs | Adds a 6th firewall-augmented membership source `external` (mutually exclusive with `cidr`, `dns`, `url`, `country`, `dynamic`) for sets whose elements are managed out-of-band via netlink (Choice C-2). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Feature owns client YANG settings | "The settings a client gives feature X (the BFD timers or the BFD profile a BGP peer uses) are X's configuration." | agrees | `external` is defined in `ze-firewall-conf.yang` via `augment`, never in `ze-policy-conf.yang`, so non-firewall builds never carry it. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | All named `@name` definitions live under `policy` | "Every named definition a config references by `@name` lives under `policy`, and the firewall keeps none of its own:" | agrees | Both `address-pair-group` and `external`-sourced groups live under `policy` and are referenced as `@<name>` in firewall terms; no firewall-local `set` blocks are added. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Refuse `invert yes` on empty-at-start sets | "The 2026-12-12 row above is narrowed under the Linux `nf_tables` limit: refuse `invert yes` on `dynamic` address groups" | agrees | `external` sets start empty like `dynamic`, so `invert yes` is refused on `external` groups at commit for the same Linux `NFT_LOOKUP_F_INV` reason. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Policy `address-pair-group` decision | "Add `policy { address-pair-group <name> { pair <id> { source <cidr\|host>; destination <cidr\|host>; } } }` beside `address-group`, `port-group`, `interface-group`, `mark-group` and `mac-group`" | agrees | Implements this exact approved `policy address-pair-group` shape and `when { source-destination-address @<name>; }` reference. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Firewall-augmented `external` source decision | "Add `external` as a 6th mutually exclusive firewall-augmented membership source (`external { family ipv4\|ipv6; interval true\|false; size <n>; timeout <sec>; }`)" | agrees | Implements this exact approved firewall-augmented `external` source with single-table scoping, `invert yes` refusal, and reload/rollback preservation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "we should use/store the hash of the yang we pre-compiled" | agrees | Schema regenerated via `./le yang glue update`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "A fresh download generates the built-in YANG cache on its first build." | agrees | No generated YANG cache committed. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "The interactive CLI and config editor follow shell key conventions:" | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`): Move them together with BGP BFD" | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes:" | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "A session editor (SSH, attached console) offers adoption when it opens:" | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "The adoption offer is by identity (account and origin)." | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "Adopting requires the `config set` permission" | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "Only the sessions of the same user and the same origin are offered" | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "The config editor's session verbs are verb first:" | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "The allow and deny source lists of a service are checked by the service itself" | agrees | Unchanged; prefix-only service readers reject `external` and `address-pair-group`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "Refuse the commit: a deny, drop or reject rule that names an empty address group is refused at commit" | agrees | Blocking rules referencing an empty static `address-pair-group` are likewise refused. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "One keyword, `none`, may stand alone in any address list and means nobody:" | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "A deny, drop or reject rule whose own address list is the literal `[ none ]` is accepted" | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "a deny, drop or reject rule that names an address group holding `none` is accepted and blocks nobody, as the literal `[ none ]` is:" | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "An address group names each source of its members by the form of its entries:" | agrees | `cidr` and `dns` names remain unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "A list may name a defined empty group alongside other members." | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "A nonempty group with no address of the table’s family is refused even beside usable literals or groups." | agrees | Enforced identically for `address-pair-group` (refuses v6-only pair group in `family ip` table and vice versa). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "The longest matching prefix wins across service `allow-from` and `deny-from`." | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "Equal-length matches on both service lists deny access." | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "A management access change that would lock out the committing session requires a confirmed commit" | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | `external` and `address-pair-group` live under `policy`, so VPP startup refuses rather than silently pruning policy. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "Investigate chained set lookups and XFRM marks before setting any expansion limit on local IPsec" | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "An address group `url` accepts HTTP and HTTPS without a scheme warning." | agrees | Unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "Use the group-level `invert yes` modifier for the complement of membership." | agrees | Static `address-pair-group` may use `invert yes` where non-empty; `external` refuses `invert yes`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Derived YANG decision row | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`." | agrees | Narrowed by the 2026-12-14 row below; `external` follows `dynamic`'s refusal. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | Derived firewall decision row | "Static policy groups hold values without per-entry expiry." | agrees | Static `address-pair-group` holds pairs without per-entry expiry. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | Derived firewall decision row | "All firewall tables referencing a dynamic policy group share its learned addresses." | agrees | Narrowed by Decision 14 below. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | Derived firewall decision row | "Refresh the shared expiry of a learned address on each successful insertion." | agrees | Dynamic expiry behavior unchanged. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | Single-table scoping (Decision 14) | "The 2026-12-13 cross-table row above is narrowed under the Linux `nf_tables` limit: restrict each `dynamic` address group to at most one firewall table" | agrees | Each `external` group is likewise restricted to at most one firewall table, keeping Ze's 1:1 kernel table model. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | In-place reload preservation (Decision 15) | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads" | agrees | Extends the exact same in-place reload and `restore_linux.go` preservation to `external` sets; recreates only on own `family`/`size`/`interval`/`timeout` change. |
| `docs/architecture/address-group-owner.md` | Design decisions | Derived address-group decision row | "Replace `firewall domain-group` with an address group:" | agrees | Unchanged. |
| `docs/architecture/address-group-owner.md` | Design decisions | Derived address-group decision row | "Move the bounded change log for sourced address groups" | agrees | Unchanged. |
| `docs/architecture/core-design.md` | Design decisions | VPP refusal for kernel-only sets | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP." | agrees | `external` and `source-destination-address` carry `ze:backend "kernel"` plus `vpp.Verify` refusals. |
| `docs/architecture/core-design.md` | Design decisions | Unified data-plane verdict | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | Enforced via `ze:backend "kernel"`. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | Unchanged. |
| `docs/architecture/core-design.md` | Design decisions | Data-plane selector naming | "Every data-plane selector names the plane it programs, `kernel` or `vpp`:" | agrees | Uses `ze:backend "kernel"`. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Unchanged. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | Unchanged. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps" | agrees | Unchanged. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding" | agrees | Unchanged. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }` and `policychain.Sets.NextHop` support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Unchanged. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | Unchanged. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Every automatic filter-chain member Ze inserts" | agrees | Unchanged. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Ze always starts. The configuration of one service never makes `ze start` exit" | agrees | Unchanged. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "is superseded for the start: ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix." | agrees | Unchanged. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "The essential services, which are the interfaces, the firewall, the FIB, the RIB, the IGPs (OSPF, IS-IS), BGP, static routes and every BGP filter, hold the boot:" | agrees | Firewall stays `HoldsBoot: true`. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | Unchanged. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running:" | agrees | Superseded by 2026-12-14 row below. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30 above." | agrees | Unchanged. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | Unchanged. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "An incomplete BGP peer definition, an undecodable peer family" | agrees | Unchanged. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "An accepted configuration commit retries every BGP neighbour" | agrees | Unchanged. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Unchanged; `source-destination-address` is also a leaf-list accepting `@<pair-group>`. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | Unchanged. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Unchanged. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "A BGP prefix-list entry may name an address group (`policy address-group`)" | agrees | BGP prefix-lists stay unary and reject `external` and `address-pair-group`. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "The two reactor commands that write to a peer's session under the reactor lock `r.mu` (`sendRouteRefreshContext`, `SoftClearPeer`)" | agrees | No BGP reactor changes. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "The pipe wins: a command path names the subject and stops;" | agrees | Live external elements appear through existing `show firewall group \| limit name <group>`. |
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
| `docs/architecture/api/commands.md` | Design decisions | Lowercase kebab-case keys | "Every operational JSON key and every displayed CLI table heading is plain English, lowercase, hyphen-connected (`kebab-case`)" | agrees | All new leaves and `show firewall group` keys (`external`, `source-destination-address`, `address-pair-group`, `kernel-set`) are lowercase kebab-case. |
| `docs/architecture/api/process-protocol.md` | Design decisions | Derived process-protocol decision row | "Every engine operation names the message it carries or `none` with a reason" | agrees | Unchanged. |
| `docs/architecture/api/process-protocol.md` | Design decisions | Derived process-protocol decision row | "Engine-to-plugin event delivery never drops events on queue overflow;" | agrees | Unchanged. |
| `docs/architecture/api/process-protocol.md` | Design decisions | Derived process-protocol decision row | "At boot, a plugin that only an optional dependency edge loads" | agrees | Unchanged. |
| `docs/architecture/api/process-protocol.md` | Design decisions | Derived process-protocol decision row | "Narrow exception to the 2026-11-23 bus-filter profile rule: `process.NewProcess` mints one internal, non-wire boolean grant" | agrees | Unchanged. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | Derived plugin-system decision row | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | Unchanged. |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | Derived RIB decision row | "The RIB code the reactor code are based on the same commit compile" | agrees | No RIB changes. |
| `docs/architecture/config/syntax.md` | Design decisions | Derived config syntax decision row | "The short form at the edge of the tree is a screen display only." | agrees | `address-pair-group` uses standard YANG list/leaf syntax compatible with edge folding and canonical save. |
| `docs/architecture/config/syntax.md` | Design decisions | Derived config syntax decision row | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | Unchanged. |
| `docs/architecture/config/syntax.md` | Design decisions | Derived config syntax decision row | "A validation hint whose line is the line that opens a context" | agrees | Unchanged. |
| `docs/architecture/config/syntax.md` | Design decisions | Derived config syntax decision row | "A deactivated list entry never shares its key with another entry of the same list." | agrees | Applies automatically to `address-pair-group`. |
| `docs/architecture/config/syntax.md` | Design decisions | Derived config syntax decision row | "`ze config edit -f` refuses a config name the folder's store holds as a stored config" | agrees | Unchanged. |
| `docs/architecture/config/syntax.md` | Design decisions | Derived config syntax decision row | "`connection md5` of a BGP peer, a group and a dynamic group holds `password` alone." | agrees | No BGP MD5 changes. |
| `docs/architecture/web-interface.md` | Design decisions | Derived web decision row | "No default: refuse to start Looking Glass unless auth-mode (open, token, or user) is explicitly configured." | agrees | Only `page_firewall.go` `matchSummary` is extended; no auth changes. |
| `docs/architecture/web-interface.md` | Design decisions | Derived web decision row | "Login form + session cookie (matching the web UI), plus header auth for scripts/programs." | agrees | Unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | Derived web decision row | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | Unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | Derived web decision row | "Enforce each authenticated user's RBAC profile against the underlying show commands" | agrees | Unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | Derived web decision row | "A browser that presents no credential to the web UI, or to a looking glass in `user` mode" | agrees | Unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | Derived web decision row | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret`" | agrees | Unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | Derived web decision row | "The looking glass is a public service that needs neither TLS nor authentication." | agrees | Unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | Derived web decision row | "The RFC 8522 API follows the same rule as the rest of the looking glass:" | agrees | Unchanged. |
| `docs/architecture/fleet-interface.md` | Design decisions | Derived web/fleet decision row | "The proposed alarm defaults apply together." | agrees | Unchanged. |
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

## Data Flow (MANDATORY)

### Entry Point
1. `policy { address-pair-group <name> { pair <id> { source <cidr|host>; destination <cidr|host>; } | external { family ipv4|ipv6; interval true|false; size <n>; timeout <sec>; } } }`
2. `policy { address-group <name> { external { family ipv4|ipv6; interval true|false; size <n>; timeout <sec>; } } }`
3. `firewall { table <t> { chain <c> { term <n> { when { source-destination-address @<pair-group>; } ... } } } }`

### Transformation Path
1. **YANG Schema (`ze-policy-conf.yang`, `ze-firewall-conf.yang`):**
   - `ze-policy-conf.yang` adds `list address-pair-group { key "name"; leaf name; leaf description; leaf invert { type enumeration { enum yes; enum no; } default "no"; } list pair { key "name"; leaf name { type string; } leaf source { type zt:address; mandatory true; } leaf destination { type zt:address; mandatory true; } } }` (matching `address-group`'s `enum yes`/`enum no` `invert` leaf and accepting bare hosts or CIDR prefixes on `source`/`destination` via `zt:address`, normalized to `/32` or `/128` via the shared member parser) and `typedef address-pair-member` carrying `ze:reference "policy-address-pair-group"`.
   - `ze-firewall-conf.yang` augments `container external { presence "..."; ze:backend "kernel"; leaf family { type enumeration { enum ipv4; enum ipv6; } mandatory true; } leaf interval { type boolean; default true; } leaf size { type uint32; } leaf timeout { type uint32; } }` onto BOTH `/policy:policy/policy:address-group` and `/policy:policy/policy:address-pair-group`, and adds `leaf-list source-destination-address { type policy:address-pair-member; ze:backend "kernel"; }` to `grouping when-block`.
2. **Core Group Resolution & Firewall Model (`internal/core/policygroup`, `internal/component/firewall`):**
   - Register `"external"` via `policygroup.RegisterPacketSetSource("external", ...)` (reusing mutual exclusivity, `invert yes` refusal, and prefix-only reader rejection).
   - Register `policy-address-pair-group` reference source, entry validator, and definition block in `internal/component/policy/register_reference.go`; enforce refusing `invert yes` on empty static `address-pair-group` (matching `address-group` Decision 10a) AND refusing `invert yes` on `external` groups (matching Decision 13).
   - Add `SetTypeIPv4Pair`, `SetTypeIPv6Pair`, `SetFlagExternal`, `SetElementPair{Src, Dst netip.Prefix}`, and `MatchInSet` field `SetFieldSrcDstAddr` (or `MatchSrcDstPairSet`) to `firewall/model.go`; clone any slice fields in `accessor.go` (`deepCopyTables`).
   - Assign kernel set names `pg2v4_<name>` and `pg2v6_<name>` in `policy_group.go` (`GroupSetName`) — distinct from `pgp_` (port-group).
   - Enforce single-table scoping in `validate.go` for `SetFlagExternal` sets (same rule as `SetFlagDynamic`: at most one firewall table per `external` group), reject empty static pair groups in blocking rules, reject mismatched-family pairs (`source` v4 with `destination` v6), and refuse `SetFlagExternal` / pair matches in `vpp/verify.go`.
3. **PIPAPO & External Preservation Lowering (`internal/plugins/firewall/nft/`):**
   - **Concatenated set creation (`lowerSet`):**
     - `SetTypeIPv4Pair`: `KeyType: nftables.MustConcatSetType(nftables.TypeIPAddr, nftables.TypeIPAddr)`, `Interval: true` (for static pair sets or when `external { interval true; }`), `Concatenation: true`, `Constant: false` (NEVER `SetFlagConstant` on concatenated sets!).
     - `SetTypeIPv6Pair`: `KeyType: nftables.MustConcatSetType(nftables.TypeIP6Addr, nftables.TypeIP6Addr)`, same flags.
     - Elements encoded as inclusive `[Key, KeyEnd]` with `IntervalEnd: false`: `Key = concat(srcFirst, dstFirst)`, `KeyEnd = concat(srcLast, dstLast)`.
   - **Pair lookup (`lowerMatch`):**
     - IPv4 (`family ip`, or IPv4 branch of `family inet`):
       - `Payload{DestRegister: unix.NFT_REG32_00, Base: PayloadBaseNetworkHeader, Offset: 12, Len: 4}` (`ip saddr`)
       - `Payload{DestRegister: unix.NFT_REG32_01, Base: PayloadBaseNetworkHeader, Offset: 16, Len: 4}` (`ip daddr`)
       - `Lookup{SourceRegister: unix.NFT_REG32_00, SetName: setName, SetID: setID, Invert: invert}`
     - IPv6 (`family ip6`, or IPv6 branch of `family inet`):
       - `Payload{DestRegister: unix.NFT_REG_1, Base: PayloadBaseNetworkHeader, Offset: 8, Len: 16}` (`ip6 saddr`)
       - `Payload{DestRegister: unix.NFT_REG_2, Base: PayloadBaseNetworkHeader, Offset: 24, Len: 16}` (`ip6 daddr`)
       - `Lookup{SourceRegister: unix.NFT_REG_1, SetName: setName, SetID: setID, Invert: invert}`
   - **External set preservation (`backend_linux.go`, `restore_linux.go`, `readback_linux.go`, `cmd_show.go`):**
     - Generalize `findSurvivingDynamicSets` to surviving stateful sets (`SetFlagDynamic | SetFlagExternal`). When an `external` set already exists in the kernel with identical key type, interval/timeout flags, and size, preserve it in place (`FlushChain` for chains/rules) across both normal reloads (`Apply`) AND rollback restores (`restore_linux.go`).
     - When an existing kernel set has the same name as an `external` set but incompatible key type, flags, or size, refuse apply/verify with a clear diagnostic rather than silently wiping externally managed elements (recreate only when the operator explicitly changes the group's own `family`/`interval`/`size`/`timeout` in config, matching Decision 15).
     - Extend `readback_linux.go` (`raiseSetType`, `raiseKernelSet`) to decode concatenated `TypeIPAddr.TypeIPAddr` and `TypeIP6Addr.TypeIP6Addr` sets, and extend `nft/cmd_show.go` (`show firewall group`) to read live kernel elements for `SetFlagExternal` sets alongside `SetFlagDynamic`.
   - **Renderers & Kernelcap:**
     - Update `explain.go`, `cmd/show.go`, and `web/page_firewall.go` (`matchSummary`).
     - Enrol `firewall-concat-interval` (`Kernel: "CONFIG_NF_TABLES"`, `ModuleSource: kernelcap.SourceModules`, `Modules: []string{"nf_tables"}`, dual doctor codes `doctor-firewall-concat-interval-unavailable` + `doctor-firewall-concat-interval-unknown`) using a behavioral probe over netlink (no nonexistent `CONFIG_NFT_SET_PIPAPO` pin).

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `policy` -> `core/policygroup` -> `firewall` | Shared reference source (`policy-address-pair-group`) + `RegisterPacketSetSource("external")` | No (unit tests) |
| `firewall` -> `kernel` / `vpp` | `SetTypeIPv4Pair`/`SetTypeIPv6Pair`, `SetFlagExternal`, `MatchInSet` | No (unit + Linux netns tests) |
| External process -> Linux `nf_tables` set | Deterministic table-scoped set name (`ze_<table>` / `pg4_<name>` / `pg2v4_<name>`) preserved across reload/rollback | No (Linux netns integration test) |

### Changed-Wire Census

**Search evidence:** Read `internal/core/policygroup/packetset.go`, `internal/component/policy/yang/ze-policy-conf.yang`, `internal/component/firewall/{policy_group.go,accessor.go,explain.go,cmd/show.go}`, `internal/component/web/page_firewall.go`, `internal/plugins/firewall/nft/{restore_linux.go,readback_linux.go,cmd_show.go}`, and `vendor/golang.org/x/sys/unix/ztypes_linux.go`.

| Wire | Role (writer / reader) | Carrier | Source evidence | Migration or preservation disposition |
|------|------------------------|---------|-----------------|---------------------------------------|
| `policy address-pair-group` + `when { source-destination-address @<name>; }` | writer | `internal/component/policy`, `internal/component/firewall/config.go`, `policy_group.go` | `ze-policy-conf.yang`, `policy_group.go` | New pair group & `pg2v4_`/`pg2v6_` set names (`pgp_` stays port-group). |
| `policy address-pair-group` + `when { source-destination-address @<name>; }` | reader | `validate.go`, `accessor.go`, `explain.go`, `cmd/show.go`, `web/page_firewall.go`, `nft/lower_linux.go`, `nft/readback_linux.go`, `vpp/verify.go` | Exhaustive consumer census | Lowers via PIPAPO (`NFT_REG32_00`/`01` IPv4, `NFT_REG_1`/`2` IPv6, inclusive `[Key, KeyEnd]`); VPP refuses. |
| `external` group source (`SetFlagExternal`) | writer | `ze-firewall-conf.yang` (`augment`) + `policygroup.RegisterPacketSetSource("external")` | `packetset.go`, `RegisterPacketSetSource` | Firewall-augmented only; refuses `invert yes` and multi-table use. |
| `external` group source (`SetFlagExternal`) | reader | `nft/backend_linux.go`, `nft/restore_linux.go`, `nft/readback_linux.go`, `nft/cmd_show.go`, `vpp/verify.go` | `restore_linux.go`, `cmd_show.go` | In-place preservation across reloads & rollbacks; live element readback in `show firewall group`. |
| Behavioral `kernelcap` enrolment `firewall-concat-interval` | writer | `internal/plugins/firewall/nft/{kernelcap_linux.go,register_doctor_codes.go}` | `kernelcap_linux_test.go` | `Kernel: "CONFIG_NF_TABLES"`, `ModuleSource: kernelcap.SourceModules`, `Modules: []string{"nf_tables"}` (already in `runtime.require`) + dual doctor codes. |
| Behavioral `kernelcap` enrolment `firewall-concat-interval` | reader | `internal/component/kernelcap`, `ze doctor`, `internal/appliance` | `deploy/kernel/runtime/runtime.require` | Verified by `TestFirewallKernelCapabilitiesAreEnrolled` and `TestEnrolledKernelSymbolsAreInRuntimeRequire`. |

## Wiring Test (MANDATORY)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `policy address-pair-group` + `external` group + `firewall` `family inet` term | → | `kernel` PIPAPO lowering + external set element write over netlink + unrelated reload/rollback preservation | `internal/plugins/firewall/nft/concat_external_set_integration_linux_test.go` + `test/firewall/pair-and-external-sets.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `policy address-pair-group` with IPv4 and IPv6 `(source, destination)` CIDR pairs referenced by `when { source-destination-address @pairs; }` in `family inet` | Matches exact paired `(saddr, daddr)` flows for both IPv4 and IPv6; does NOT match cross-paired `(saddr_1, daddr_2)` flows; reads back cleanly via `readback_linux.go` | None |
| AC-2 | `external` address group and `external` address-pair-group referenced by one firewall table; an external client populates elements over netlink, then Ze performs an unrelated firewall reload AND a failed-apply rollback | Externally populated elements survive both reload and rollback intact; `show firewall group` lists the live elements | None |
| AC-3 | Invalid configs: `external` with `invert yes`; empty static `address-pair-group` with `invert yes`; `external` referenced by two firewall tables; mixed v4/v6 inside one pair (`source 192.0.2.0/24; destination 2001:db8::/32;`); `external` or `address-pair-group` under VPP; `external` referenced by a service ACL or BGP prefix-list | Refused at verify/commit with clear diagnostic naming the rule and fix | None |
| AC-4 | Kernel set name prefix isolation | Pair sets use `pg2v4_<name>` / `pg2v6_<name>`, never colliding with `pgp_<name>` port groups | None |
| AC-5 | `kernelcap` enrolment `firewall-concat-interval` | Behavioral probe succeeds on Linux with PIPAPO; `TestFirewallKernelCapabilitiesAreEnrolled` and `TestEnrolledKernelSymbolsAreInRuntimeRequire` pass without pinning any nonexistent `CONFIG_NFT_SET_PIPAPO` symbol | None |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis | If wrong | Validated by | Status |
|----|-----------|-------|----------|--------------|--------|
| A-1 | Linux 7.3 `nf_tables` accepts `NFT_REG32_00`/`NFT_REG32_01` two-load IPv4 concat lookup and `NFT_REG_1`/`NFT_REG_2` IPv6 concat lookup against PIPAPO `Interval: true, Concatenation: true` sets with inclusive `[Key, KeyEnd]` | `vendor/golang.org/x/sys/unix/ztypes_linux.go` register definitions + Linux `nft_set_pipapo.c` | Adjust register/interval encoding | Linux netns integration test in Wave 2 | unvalidated (proven in Wave 2 netns test) |

## Subsystems changed

- `internal/core/policygroup` - `"external"` packet-set metadata/parsing support and pair-group resolution helpers
- `internal/component/policy` - `address-pair-group` YANG schema, registry, and `policy-address-pair-group` reference source
- `internal/component/firewall` - `ze-firewall-conf.yang` (`augment` `external` + `source-destination-address`), model (`SetTypeIPv4Pair`/`SetTypeIPv6Pair`, `SetFlagExternal`), `policy_group.go` (`pg2v4_`/`pg2v6_`), `accessor.go`, `validate.go`, `explain.go`, `cmd/show.go`
- `internal/component/web` - `page_firewall.go` (`matchSummary`)
- `internal/plugins/firewall/nft` - PIPAPO lowering (`NFT_REG32_00/01` + `NFT_REG_1/2` + inclusive `[Key, KeyEnd]`), in-place preservation in `backend_linux.go` + `restore_linux.go`, `readback_linux.go`, `cmd_show.go` live readback, behavioral `kernelcap` enrolment + dual doctor codes
- `internal/plugins/firewall/vpp` - `Verify` refusal for pair sets and `external` groups

## Design presentation

### What changes

1. **Correlated address-pair groups (`policy address-pair-group`):**
   ```
   policy {
       address-pair-group intercept-pairs {
           pair p1 { source 192.0.2.0/24; destination 198.51.100.0/24; }
           pair p2 { source 2001:db8:1::/48; destination 2001:db8:2::/48; }
       }
   }
   ```
   Referenced in firewall terms as `when { source-destination-address @intercept-pairs; }` and lowered to per-family Linux `nf_tables` PIPAPO concatenated interval sets (`pg2v4_intercept-pairs`, `pg2v6_intercept-pairs`).
2. **Externally populated firewall sets (`external` source augmented by firewall):**
   ```
   policy {
       address-group bypass-targets {
           external { family ipv4; interval true; size 65536; }
       }
   }
   ```
   Creates the empty table-scoped kernel set in the referencing firewall table, refuses `invert yes` and multi-table references (matching `dynamic` Decisions 13–14), preserves externally populated elements in place across unrelated reloads and rollbacks (matching Decision 15), and exposes live elements in `show firewall group`.

### Before and after

- **Before:** Operators can only approximate paired rules with `N` separate firewall terms (or inaccurate Cartesian `source-address @a; destination-address @b;`), and any set populated out-of-band by a companion daemon is wiped whenever Ze reloads the firewall.
- **After:** Correlated `(source, destination)` CIDR pairs match in O(1) PIPAPO lookup in one rule, and externally populated sets survive Ze reloads and rollbacks intact.

### Alternatives set aside

- **Unrolling pairs into `N` individual firewall terms:** Scales linearly with pair count, breaks atomic external updates, and explodes rule counts for large interception matrices.
- **Table-local `firewall { table t { set s { ... } } }`:** Explicitly forbidden by the 2026-12-12 `policy` ruling (`yang-config-design.md`). Placing `address-pair-group` and augmented `external` under `policy` preserves one global registry of `@name` definitions.
- **Pinning `CONFIG_NFT_SET_PIPAPO` in `kernel.require`:** Symbol does not exist in upstream Linux 6.x/7.x Kconfig (PIPAPO is compiled unconditionally into `nf_tables`), so pinning it would break the appliance kernel build.

### Documents departed from

1. **`docs/architecture/config/yang-config-design.md` (`## Design decisions`, 2026-12-11 and 2026-12-12 rows)** & **`plan/records/ruling-policy-address-group-everywhere.md` (`## Decision`)**: Adding `policy { address-pair-group <name> }` beside `policy { address-group <name> }` (`cidr`), `port-group`, `interface-group`, `mark-group`, and `mac-group` to represent correlated `(source, destination)` CIDR tuples (Choice C-1).
2. **`docs/architecture/config/yang-config-design.md` (`## Design decisions`, 2026-12-12 row)**: Adding `external` as a 6th mutually exclusive membership source (firewall-augmented, same pattern as `dynamic`) alongside `cidr`, `dns`, `url`, `country`, and `dynamic` (Choice C-2).

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Naming correlated `(source, destination)` pair lists (departs from `yang-config-design.md` unary-group rows) | **(A, recommended)** Add `policy { address-pair-group <name> { pair <id> { source ...; destination ...; } } }` referenced via `when { source-destination-address @<name>; }` (clean separation: unary `@address-group` consumers like BGP prefix-lists and service ACLs never encounter 2-tuples); or **(B)** Keep only `policy address-group` and add a `pair` source inside it (requires every unary consumer to guard against pair-sourced groups). | pending |
| C-2 | Adding `external` as a 6th address-group source (departs from `yang-config-design.md` 5-source row) | **(A, recommended)** Add firewall-augmented `external { family ...; interval ...; size ...; timeout ...; }` source (refusing `invert yes`, single-table scoped, in-place reload/rollback preservation, live `show firewall group` readback); or **(B)** Do not support externally populated sets via netlink (require all updates to go through Ze config commits or `dynamic` packet learning). | pending |

Unverified Linux kernel fact this design rests on: "Linux `nf_tables` concatenated interval (PIPAPO) sets compile unconditionally into `nf_tables` with no `CONFIG_NFT_SET_PIPAPO` Kconfig option, take inclusive `[Key, KeyEnd]` elements (`IntervalEnd: false`), and match 2x4-byte IPv4 concat loads in `NFT_REG32_00`/`NFT_REG32_01` and 2x16-byte IPv6 concat loads in `NFT_REG_1`/`NFT_REG_2`." — settled by runtime kernel Kconfig inspection and Wave 2 Linux netns integration test `TestPIPAPOAndExternalSetPreservationNetNS`.

## TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestParseAndValidatePairAndExternalGroups` | `internal/component/policy/pair_group_test.go`, `internal/component/firewall/pair_external_test.go` | AC-1, AC-3, AC-4 (pair parsing, v4/v6 mix refusal, `invert yes` refusal on `external`, single-table scoping, `pg2v4_`/`pg2v6_` prefix isolation, VPP refusal) | |
| `TestLowerPIPAPOAndExternalSets` | `internal/plugins/firewall/nft/lower_pair_external_test.go` | AC-1, AC-2 (`NFT_REG32_00`/`01` IPv4, `NFT_REG_1`/`2` IPv6, inclusive `[Key, KeyEnd]`, `Constant: false`, `SetFlagExternal` preservation) | |
| `TestFirewallKernelCapabilitiesAreEnrolled` + `TestEnrolledKernelSymbolsAreInRuntimeRequire` | `internal/plugins/firewall/nft/kernelcap_linux_test.go`, `internal/appliance/` | AC-5 (behavioral `firewall-concat-interval` enrolment) | |

### Integration / Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `TestPIPAPOAndExternalSetPreservationNetNS` | `internal/plugins/firewall/nft/concat_external_set_integration_linux_test.go` | AC-1, AC-2 (live IPv4+IPv6 correlated pair traffic match, non-matching cross-pair rejection, external netlink write surviving reload + rollback, `readback_linux.go` round-trip) | |
| `pair-and-external-sets` | `test/firewall/pair-and-external-sets.ci` | AC-1..AC-3 end-to-end daemon commit/show/reload/refusal proof | |

## Implementation Steps

1. **Phase: Policy & Firewall YANG + Model + Validation:** Add `address-pair-group` to `ze-policy-conf.yang` and `policy` registry; augment `external` and `source-destination-address` in `ze-firewall-conf.yang`; register `"external"` in `policygroup`; update `firewall` model, `policy_group.go` (`pg2v4_`/`pg2v6_`), `accessor.go`, `validate.go`, `vpp/verify.go`.
2. **Phase: PIPAPO Lowering + External Preservation + Renderers:** Implement PIPAPO set/lookup lowering (`NFT_REG32_00/01`, `NFT_REG_1/2`, inclusive `[Key, KeyEnd]`); extend `backend_linux.go`, `restore_linux.go`, `readback_linux.go`, and `cmd_show.go` for `SetFlagExternal` preservation and live readback; update `explain.go`, `cmd/show.go`, `web/page_firewall.go`.
3. **Phase: Behavioral Kernelcap + Proofs + Docs:** Enrol `firewall-concat-interval` with dual doctor codes; run unit, Linux netns, and `.ci` tests; update `docs/guide/firewall.md` and `docs/guide/configuration.md`.

## Checklist
- [ ] AC-1..AC-5 all verified
- [ ] Scoped unit tests, Linux netns integration test, and `.ci` test pass
- [ ] `docs/guide/firewall.md` and `docs/guide/configuration.md` updated
