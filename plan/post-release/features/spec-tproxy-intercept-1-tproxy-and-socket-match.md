# Spec: Firewall TPROXY Action and Transparent Socket Match

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin \| config |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | New post-release capability enabling transparent TCP/UDP interception (minimum requirement 1 of 3 under `spec-tproxy-intercept-0-umbrella.md`) by adding native nftables TPROXY and transparent-socket matching to Ze's firewall engine and appliance kernel |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Updated | 2026-12-18 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Transparent-proxy gateways intercept client TCP/UDP traffic from VPN or LAN interfaces and deliver packets to local transparent-proxy listeners (such as `127.0.0.1:3128` or `127.0.0.1:8443`) without NATing the original destination address. Two nftables primitives carry that redirection in a prerouting filter/mangle chain:

1. Matching packets that belong to an already-established transparent socket (`meta l4proto tcp socket transparent 1 counter meta mark set 0x1 accept`), so established proxy flows bypass downstream intercept rules and receive the policy-routing mark.
2. Redirecting matching packets to a local transparent-proxy IP and/or port (`tproxy ip to 127.0.0.1:8443 meta mark set 0x1 accept`).

Ze's firewall component already supports `family inet`, base chains at `type filter` / `hook prerouting` / `priority -150` / `policy accept`, `input-interface` exact and wildcard matching, protocol/port/address-group matching, `mark-set`, and automatic anonymous counters. It lacks:

- A firewall match for transparent-socket ownership (`socket-transparent`).
- A firewall action for transparent proxying (`tproxy`) targeting a local IP address, a local port, or both, composable with `mark-set` and `accept` in the same term.
- The Linux kernel config options (`CONFIG_NF_TPROXY_IPV4`, `CONFIG_NF_TPROXY_IPV6`, `CONFIG_NFT_TPROXY`, `CONFIG_NF_SOCKET_IPV4`, `CONFIG_NF_SOCKET_IPV6`, `CONFIG_NFT_SOCKET`) in the appliance runtime kernel and matching runtime `kernelcap` probes and doctor codes.

This spec adds both primitives across Ze's firewall YANG schema, abstract model, validation, Linux nftables lowering, VPP refusal verifier, kernel capability checks, and appliance kernel configuration.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - Platform registration, backend ownership, and process-boundary rules
  → Decision: Firewall model lives in `internal/component/firewall`; backend lowering lives in `internal/plugins/firewall/nft` and `internal/plugins/firewall/vpp`.
  → Constraint: Never add backend-specific netlink types to `internal/component/firewall`.
- [ ] `docs/architecture/firewall/README.md` - Firewall abstract data model, table ownership, and backend contract
  → Decision: Abstract match and action types model firewall semantics, not raw nftables registers; Linux lowers them via `google/nftables`.
  → Constraint: Every new match and action must validate hook/family/protocol preconditions in `internal/component/firewall/validate.go` before lowering.
- [ ] `docs/architecture/firewall/fw-6-firewall-vpp.md` - VPP firewall capability boundary and refusal contract
  → Decision: The VPP firewall verifier (`internal/plugins/firewall/vpp/verify.go`), not a YANG `ze:backend` annotation, decides which firewall features VPP refuses.
  → Constraint: Refuse `MatchSocketTransparent` and `ActionTProxy` explicitly in `internal/plugins/firewall/vpp/verify.go` with operator-facing fixes.
- [ ] `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` - Table lifecycle and atomic netlink batching
  → Constraint: TPROXY and socket rules lower inside the existing atomic ruleset commit path with no separate nftables table or shell-out.
- [ ] `docs/architecture/doctor-and-health-checks.md` - Runtime capability probes and doctor code registration
  → Constraint: Every new kernel requirement (`nft_tproxy`, `nft_socket`) gets a `kernelcap` probe and owning-package `diagnostic.Register` code with a concrete fix.
- [ ] `docs/architecture/appliance/README.md` - Appliance kernel configuration ownership
  → Constraint: Built-in (`=y`) kernel options go into `deploy/kernel/runtime/kernel.config` so appliance images carry them without loadable modules.

**Key insights:**
- Vendored `github.com/google/nftables` v0.3.0 already implements both `expr.TProxy` (`Family`, `TableFamily`, `RegAddr`, `RegPort`) and `expr.Socket` (`Key: expr.SocketKeyTransparent`, `Register`).
- In vendored `expr.TProxy.marshalData`, `NFTA_TPROXY_REG_PORT` is always serialized unconditionally, while `NFTA_TPROXY_REG_ADDR` is omitted when `RegAddr == 0`. Lowering must always load `RegPort` (or verify whether address-only TPROXY needs a zero/omitted port register, which requires confirming kernel behavior or requiring port when lowering through vendored `expr.TProxy`).
- In Linux `nft_tproxy_eval`, if no listening socket with `IP_TRANSPARENT` matches the target address/port (or the packet's own destination when omitted), `nft_tproxy` sets `regs->verdict.code = NFT_BREAK`, terminating evaluation of the current rule BEFORE subsequent expressions in the same rule execute. Placing `tproxy` before `mark-set` and `accept` therefore ensures `mark-set` and `accept` fire ONLY when `tproxy` actually found a transparent socket (`counter tproxy ip to 127.0.0.1:8443 meta mark set 0x1 accept`).

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/firewall/model.go` - Defines `TableFamily`, `ChainHook`, `ChainType`, `Match` implementations (`MatchMark`, `MatchDestinationLocal`, `MatchTCPFlags`, etc.), and `Action` implementations (`ActionAccept`, `ActionSetMark`, `ActionTCPMSS`, etc.). Neither `MatchSocketTransparent` nor `ActionTProxy` exists.
- [ ] `internal/component/firewall/config.go` - Parses YANG `match` and `then` containers into `Rule.Matches` and `Rule.Actions`.
- [ ] `internal/component/firewall/validate.go` - Enforces family, hook, chain-type, and protocol invariants per match and action (for example `MatchDestinationLocal` and `MatchDSCP` family checks).
- [ ] `internal/component/firewall/yang/ze-firewall-conf.yang` - Declares `match` and `then` containers under `firewall table chain term`.
- [ ] `internal/plugins/firewall/nft/lower_linux.go` - Lowers abstract `Match` and `Action` slices into `[]expr.Any` (`lowerRule`, `lowerMatch`, `lowerAction`).
- [ ] `internal/plugins/firewall/nft/kernelcap_linux.go` - Probes Linux kernel nftables expression support and registers firewall doctor codes.
- [ ] `internal/plugins/firewall/vpp/verify.go` - Explicitly rejects unsupported matches and actions when the VPP data plane is selected.
- [ ] `vendor/github.com/google/nftables/expr/tproxy.go` - Provides `expr.TProxy` (`Family`, `TableFamily`, `RegAddr`, `RegPort`).
- [ ] `vendor/github.com/google/nftables/expr/socket.go` - Provides `expr.Socket` (`Key`, `Register`) with `SocketKeyTransparent`.
- [ ] `deploy/kernel/runtime/kernel.config` - Appliance Linux kernel configuration; currently enables `CONFIG_NF_TABLES`, `CONFIG_NFT_FIB_IPV4`, `CONFIG_NFT_FIB_IPV6`, `CONFIG_NETFILTER_XT_TARGET_TCPMSS`, etc., but lacks all `TPROXY` and `SOCKET` netfilter options.

**Behavior to preserve:**
- All existing firewall matches, actions, NAT/filter/route chains, counter formatting, `show firewall ruleset`, and VPP refusal messages remain unchanged.
- Existing `mark-set` and `accept` lowering order for terms without `tproxy` remains identical.

**Behavior to change:**
- Add `socket-transparent` match under `firewall table <t> chain <c> term <n> match`.
- Add `tproxy` action container under `firewall table <t> chain <c> term <n> then`.
- Enable kernel TPROXY and socket match support in the appliance kernel config and add runtime capability probes + doctor codes.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Firewall abstract model and config parser | `internal/component/firewall/model.go`, `internal/component/firewall/config.go` (`Match`, `Action`, `ParseTables`) | Parses YANG `match` and `then` blocks into typed `Match` and `Action` slices | Extends: adds `MatchSocketTransparent` and `ActionTProxy` to the same model and parser |
| Firewall semantic validator | `internal/component/firewall/validate.go` (`ValidateTable`, `validateMatch`, `validateAction`) | Rejects invalid hook/family/chain-type/protocol combinations before backend apply | Extends: adds prerouting/filter/L4/family checks for `MatchSocketTransparent` and `ActionTProxy` |
| Linux nftables expression lowering | `internal/plugins/firewall/nft/lower_linux.go` (`lowerRule`, `lowerMatch`, `lowerAction`) | Lowers abstract matches and actions into `[]expr.Any` using vendored `google/nftables` | Extends: lowers `MatchSocketTransparent` via `expr.Socket` and `ActionTProxy` via `expr.TProxy` |
| Firewall kernel capability probing | `internal/plugins/firewall/nft/kernelcap_linux.go` | Probes kernel netfilter expression support and reports doctor diagnostics when missing | Extends: adds probes and doctor codes for `nft_socket` and `nft_tproxy` |
| VPP firewall verifier | `internal/plugins/firewall/vpp/verify.go` | Refuses Linux-only firewall features when VPP is the active data plane | Extends: refuses `MatchSocketTransparent` and `ActionTProxy` on VPP with operator fixes |
| Appliance kernel config | `deploy/kernel/runtime/kernel.config` | Pins built-in Linux kernel options for Ze appliance images | Extends: enables `CONFIG_NF_TPROXY_IPV4`, `CONFIG_NF_TPROXY_IPV6`, `CONFIG_NFT_TPROXY`, `CONFIG_NF_SOCKET_IPV4`, `CONFIG_NF_SOCKET_IPV6`, `CONFIG_NFT_SOCKET` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | `internal/component/firewall` | "Where a package lives follows dependency direction" | agrees | Adds model/YANG/validation in `internal/component/firewall` and lowering only in `internal/plugins/firewall/nft` |
| `docs/architecture/firewall/README.md` | Component vs. backend-plugin boundary | `internal/component/firewall` | "Ze splits the firewall along dependency direction so neither the firewall engine nor any table producer imports a dataplane backend directly" | agrees | Exposes semantic `MatchSocketTransparent` and `ActionTProxy` without leaking nftables registers |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/firewall/vpp` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | Keeps `socket-transparent` and `tproxy` free of `ze:backend` and refuses them in `internal/plugins/firewall/vpp/verify.go` |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Rule 1: `ze` owns tables it creates | `internal/plugins/firewall/nft` | "all Ze-managed firewall state commits through netlink batches owned by the firewall plugin" | agrees | Emits `expr.Socket` and `expr.TProxy` inside the existing netlink ruleset batch |
| `docs/architecture/doctor-and-health-checks.md` | Kernel capabilities: one enrolment, three callers | `internal/plugins/firewall/nft` | "Every runtime kernel dependency registers a doctor check and diagnostic code with a fix" | agrees | Registers `doctor-firewall-tproxy-unsupported` and `doctor-firewall-socket-unsupported` |

## Data Flow (MANDATORY)

### Entry Point
- Configuration enters via `firewall table <name> chain <name> term <name> match socket-transparent` and `firewall table <name> chain <name> term <name> then tproxy { to-address <ip>; to-port <port>; }` (final target syntax confirmed in Choices for Thomas).
- Format at entry: YANG-validated config tree parsed by `internal/component/firewall`.

### Transformation Path
1. YANG compiler and config validator check types, port range (`1..65535`), and IPv4/IPv6 syntax on `socket-transparent` and `tproxy`.
2. `internal/component/firewall/config.go` builds `MatchSocketTransparent{Value bool}` and `ActionTProxy{Family, Address, Port}` inside `Rule.Matches` and `Rule.Actions`.
3. `internal/component/firewall/validate.go` enforces preconditions:
   - `MatchSocketTransparent`: permitted in `family ip`, `family ip6`, and `family inet`; requires a base chain (or jump target reachable from a base chain) at `hook prerouting` or `hook input` with `type filter` (Linux `nft_socket` hook constraint); rejects incompatible families (`arp`, `bridge`, `netdev`).
   - `ActionTProxy`: permitted in `family ip`, `family ip6`, and `family inet`; requires `hook prerouting` and `type filter` (Linux `nft_tproxy` rejects other hooks/types with `EOPNOTSUPP`); requires `protocol tcp` or `protocol udp` in the same term (Linux `nft_tproxy_validate` / runtime requires L4 TCP/UDP); requires at least one of `to-address` or `to-port`; in `family inet`, requires an explicit address family when `to-address` is omitted (or infers IPv4/IPv6 from `to-address`), and refuses IPv4 address in `family ip6` or IPv6 address in `family ip`.
   - `ActionTProxy` cannot be combined in the same term with `drop`, `reject`, `dnat`, `snat`, `masquerade`, or `redirect`. It CAN be combined with `mark-set` and `accept` (or `return`/`jump`).
4. On Linux (`internal/plugins/firewall/nft/lower_linux.go`):
   - `lowerMatch` for `MatchSocketTransparent`: emits `expr.Socket{Key: expr.SocketKeyTransparent, Register: 1}` followed by `expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{1}}` (or `0` when false).
   - `lowerRule` places non-terminating actions in deterministic order: `tproxy` runs BEFORE `mark-set` and BEFORE terminal `accept` (and after counter, matching `counter tproxy ... meta mark set 0x1 accept`). Because kernel `nft_tproxy_eval` returns `NFT_BREAK` when no transparent listening socket matches, placing `tproxy` ahead of `mark-set` ensures packets with no matching local proxy socket do NOT get marked `0x1` or accepted early.
   - `lowerAction` for `ActionTProxy`: in `family inet`, emits `expr.Meta{Key: expr.MetaKeyNFPROTO, Register: 1}` + `expr.Cmp` matching IPv4 or IPv6 when an address family is specified; loads `to-address` (4 or 16 bytes) into register 1 (if set) and `to-port` (2-byte big-endian) into register 2 (if set); emits `expr.TProxy{Family: nfproto, TableFamily: tblFamily, RegAddr: addrReg, RegPort: portReg}`.
5. On VPP (`internal/plugins/firewall/vpp/verify.go`): refuses any table containing `MatchSocketTransparent` or `ActionTProxy` during Verify, returning an `opererr` error naming the term and stating that VPP does not support Linux TPROXY / socket matching.
6. On Linux startup / `ze doctor` (`internal/plugins/firewall/nft/kernelcap_linux.go`): probes `nft_socket` and `nft_tproxy` support via a non-destructive netlink test batch or kernel capability probe and reports missing kernel support under registered doctor codes.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config YANG ↔ `internal/component/firewall` | Config tree parsed in `ParseTables` and validated in `ValidateTable` | No |
| `internal/component/firewall` ↔ `internal/plugins/firewall/nft` | In-process `Table` slice passed to `Backend.ApplyAll` | No |
| `internal/plugins/firewall/nft` ↔ Linux kernel netfilter | Netlink `NFT_MSG_NEWRULE` batch via `google/nftables` | No |
| `internal/component/firewall` ↔ `internal/plugins/firewall/vpp` | `Verify` rejects unsupported matches/actions before apply | No |

### Changed-Wire Census

**Search evidence:** Searched `internal/component/firewall/`, `internal/plugins/firewall/`, and `vendor/github.com/google/nftables/expr/` for `TProxy`, `Socket`, `lowerAction`, `lowerMatch`, and `firewall-ruleset` command serialization. Positive controls: `ActionSetMark` in `internal/component/firewall/model.go` and `lowerAction` in `internal/plugins/firewall/nft/lower_linux.go`, plus `show firewall ruleset` rendering in `internal/plugins/firewall/`. No BGP or plugin IPC wire protocol changes; the only wire boundary is Linux netlink nftables expressions (already standardized by the Linux kernel ABI) and the firewall config tree.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Linux netlink `NFTA_EXPR_DATA` (`tproxy`, `socket`) | writer | `internal/plugins/firewall/nft/lower_linux.go` (`lowerMatch`, `lowerAction`) via `vendor/github.com/google/nftables/expr` (`expr.TProxy`, `expr.Socket`) | `expr.TProxy` and `expr.Socket` exist in vendored v0.3.0; currently unused by Ze | Add new lowering cases; existing expression encodings unchanged |
| Linux netlink `NFTA_EXPR_DATA` (`tproxy`, `socket`) | reader | Linux kernel `net/netfilter/nft_tproxy.c` and `net/netfilter/nft_socket.c` (outside repo) | Standard Linux netfilter ABI enabled via `CONFIG_NFT_TPROXY` and `CONFIG_NFT_SOCKET` | Preserved; enabled in `deploy/kernel/runtime/kernel.config` |
| Firewall config tree (`firewall` YANG root) | writer / reader | `internal/component/firewall/yang/ze-firewall-conf.yang`, `internal/component/firewall/config.go` (`ParseTables`) | Existing `match` and `then` containers parse per-leaf into `Match`/`Action` | Additive optional leaves; all existing configs parse identically |

### Integration Points
- `internal/component/firewall/model.go` - Add `MatchSocketTransparent` and `ActionTProxy` implementing `Match` and `Action`.
- `internal/component/firewall/validate.go` - Add semantic validation cases for `MatchSocketTransparent` and `ActionTProxy`, plus mutual-exclusion checks with NAT/drop/reject actions.
- `internal/plugins/firewall/nft/lower_linux.go` - Add lowering in `lowerMatch`, `lowerAction`, and deterministic action ordering in `lowerRule`.
- `internal/plugins/firewall/nft/kernelcap_linux.go` - Add kernel probes and doctor codes (`doctor-firewall-tproxy-unsupported`, `doctor-firewall-socket-unsupported`).
- `internal/plugins/firewall/vpp/verify.go` - Add explicit VPP refusal cases.
- `deploy/kernel/runtime/kernel.config` - Enable the six kernel options as built-in (`=y`).

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Config -> YANG -> `firewall.Table` model -> `ValidateTable` -> backend (`nft` or `vpp`) |
| No unintended coupling (components stay isolated) | Yes | `internal/component/firewall` remains backend-agnostic; `google/nftables` stays confined to `internal/plugins/firewall/nft` |
| No duplicated functionality (extends existing, does not recreate) | Yes | Extends existing `Match`, `Action`, `lowerRule`, `kernelcap`, and VPP verifier |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Not on the BGP hot path; uses value types (`netip.Addr`, `uint16`) |
| Registration over hardcoding, outbound | Yes | Uses existing firewall YANG, plugin, and doctor registrations; no new core fields |
| Registration over hardcoding, inbound | Yes | No core switch or parser learns TPROXY; only firewall's own model/validator/backends handle it |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Vendored `google/nftables` v0.3.0 `expr.TProxy` marshals `NFTA_TPROXY_REG_PORT` unconditionally even when `RegPort == 0`, so port-omitted (`to-address` only) TPROXY may fail netlink validation unless `expr.TProxy` omits `RegPort` when 0 or Ze requires `to-port` (or checks kernel behavior). | `vendor/github.com/google/nftables/expr/tproxy.go` (`marshalData`) | An address-only `tproxy` rule would fail kernel commit with `EINVAL` | Kernel netns test in `internal/plugins/firewall/nft/` testing address+port, port-only, and address-only TPROXY | unvalidated |
| A-2 | Linux `nft_tproxy_eval` returns `NFT_BREAK` when no transparent socket matches, so placing `tproxy` before `mark-set` and `accept` in the same nftables rule prevents marking unmatched packets. | Linux `net/netfilter/nft_tproxy.c` semantics (`counter tproxy ip to 127.0.0.1:8443 meta mark set 0x1 accept`) | Packets without a listener would be wrongly marked `0x1` or fail to mark when matched | Netns integration test with and without an `IP_TRANSPARENT` TCP listener | unvalidated |
| A-3 | Linux `nft_tproxy` in an `inet` table requires `expr.TProxy.Family` to be set to `NFPROTO_IPV4` or `NFPROTO_IPV6` (matching `tproxy ip to ...` / `tproxy ip6 to ...`) and a preceding `meta nfproto` guard. | Linux `nft_tproxy_init` (`table inet tproxy`, `tproxy ip to 127.0.0.1:8443`) | Kernel rejects `inet` TPROXY rule with `EOPNOTSUPP` or `EINVAL` | Netns integration test installing `tproxy` inside `family inet` | unvalidated |
| A-4 | On Linux, `socket transparent 1` in `inet` prerouting matches IPv4 and IPv6 packets belonging to an already-established `IP_TRANSPARENT` socket when `CONFIG_NFT_SOCKET=y`, `CONFIG_NF_SOCKET_IPV4=y`, and `CONFIG_NF_SOCKET_IPV6=y` are built in. | `vendor/github.com/google/nftables/expr/socket.go` (`SocketKeyTransparent`) | Established transparent flows fail to match and re-enter intercept rules | Netns end-to-end TCP TPROXY test exchanging payload after handshake | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Host kernel in CI or developer workstation lacks `nft_tproxy` or `nft_socket` modules | Kernel probe returns `ENOENT`/`EOPNOTSUPP` in netns test | Probe capability at test start (skip only if kernel module genuinely absent on host, while appliance kernel builds `=y`), and surface clear doctor code on target hosts |
| R-2 | `lowerRule` reorders `mark-set` ahead of `tproxy` (if all non-terminating actions run in arbitrary order) | Packet with no listening transparent socket still gets marked `0x1` | Enforce explicit action ordering in `lowerRule` (`counter` -> `tproxy` -> `mark-set` -> `accept`) and assert expression order in unit test + runtime behavior in netns test |
| R-3 | Operator configures `tproxy` in `hook input` or `hook forward` or without `protocol tcp`/`udp` | Kernel rejects the entire atomic firewall batch | Catch all hook, chain-type, family, and protocol violations in `ValidateTable` with `opererr` fixes before touching netlink |
| R-4 | Operator combines `tproxy` with `dnat`/`redirect`/`drop` in one term | Ambiguous or kernel-rejected rule | Reject mutually exclusive action combinations in `ValidateTable` |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Firewall config commit rejected on rulesets using `tproxy` or `socket-transparent`, or mis-ordered actions marking non-proxied packets. Existing firewall tables that do not configure `tproxy` or `socket-transparent` are unaffected. |
| How is it reverted? | Single commit revert removes the new YANG leaves, model types, lowering cases, and kernel config lines; no migration needed for configs that do not use them. |
| Who else touches this path? | `internal/plugins/firewall/nft`, `internal/plugins/firewall/vpp`, `internal/component/firewall`, and Children 3 & 4 of `spec-tproxy-intercept-0-umbrella.md`. |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `firewall table <t> chain <c> term <n> match socket-transparent` + `then tproxy` in config | → | `ParseTables` → `ValidateTable` → `nft.lowerRule` → Linux kernel netlink batch | `TestFirewallTProxyAndSocketTransparentConfigToNetlink` |
| `firewall` config with `tproxy` or `socket-transparent` under `dataplane vpp` | → | `vpp.Verify` | `TestFirewallVPPRefusesTProxyAndSocketTransparent` |
| `ze doctor` on host missing `nft_tproxy` or `nft_socket` | → | `nft.checkKernelTProxyAndSocket` | `TestFirewallDoctorReportsMissingTProxyAndSocket` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Config defines an `inet` prerouting filter chain with a term matching `input-interface eth0`, `protocol tcp`, `socket-transparent true`, and actions `mark-set 0x1`, `accept`. | Config validates, commits to Linux nftables with `expr.Socket{Key: SocketKeyTransparent}` before `mark-set` and `accept`, and `show firewall ruleset` renders the rule. | None — every expression in the lowered rule is deterministic and asserted. |
| AC-2 | Config defines a term matching `protocol tcp`, `destination-port 443`, with `then tproxy { to-address 127.0.0.1; to-port 8443; }` and `mark-set 0x1` and `accept`. | Config validates and commits to Linux nftables with `meta nfproto ipv4`, anonymous `counter`, `expr.TProxy` (`127.0.0.1:8443`), `meta mark set 0x1`, and `accept` in that exact order. | None — expression order is load-bearing because `nft_tproxy` breaks out when no transparent socket listens. |
| AC-3 | End-to-end Linux netns test sends a TCP SYN and payload to a non-local remote IP (`203.0.113.10:443`) with a local `IP_TRANSPARENT` listener on `127.0.0.1:8443` and policy routing (`fwmark 0x1 -> local 0.0.0.0/0 dev lo table 100`). | The local listener accepts the connection with the original remote destination preserved, subsequent packets hit the `socket-transparent` rule and receive mark `0x1`, and packets to a port with no transparent listener are NOT marked `0x1`. | None — proves real kernel datapath delivery and non-listener non-marking. |
| AC-4 | Invalid combinations: `tproxy` in `hook input`, `tproxy` in `type nat`, `tproxy` without `protocol tcp` or `udp`, IPv4 `to-address` in `family ip6`, `tproxy` combined with `dnat` or `drop`, or `socket-transparent` in `family bridge`. | Commit fails at validation with an `opererr` message naming the table, chain, term, constraint violated, and exact fix; live ruleset is untouched. | None — every invalid combination must fail before netlink commit. |
| AC-5 | VPP data plane configured with any term using `tproxy` or `socket-transparent`. | Verify fails via `internal/plugins/firewall/vpp/verify.go` naming the unsupported feature and telling the operator to use the Linux nftables backend or remove the term. | None — VPP never silently drops TPROXY or socket-transparent terms. |
| AC-6 | Appliance kernel config `deploy/kernel/runtime/kernel.config` checked for TPROXY and socket options, and `ze doctor` run when kernel lacks `nft_tproxy` or `nft_socket`. | `kernel.config` enables `CONFIG_NF_TPROXY_IPV4=y`, `CONFIG_NF_TPROXY_IPV6=y`, `CONFIG_NFT_TPROXY=y`, `CONFIG_NF_SOCKET_IPV4=y`, `CONFIG_NF_SOCKET_IPV6=y`, `CONFIG_NFT_SOCKET=y`; missing kernel support surfaces `doctor-firewall-tproxy-unsupported` / `doctor-firewall-socket-unsupported` with a fix. | None — kernel config and doctor checks cover both appliance and host Linux deployments. |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Configures a prerouting mangle chain with `socket-transparent true` and `tproxy` rules targeting `127.0.0.1:3128` and `127.0.0.1:8443` and commits | YANG -> `firewall.ParseTables` -> `ValidateTable` -> `nft.ApplyAll` -> kernel nftables | `test/plugin/firewall-tproxy.ci` |
| 2 | Sends TCP traffic from a client netns through the Ze router toward an external IP (`203.0.113.10:443`) while a transparent proxy listens on `127.0.0.1:8443` | Prerouting `tproxy` -> `mark-set 0x1` -> policy route table 100 local delivery -> `IP_TRANSPARENT` socket -> established packets hit `socket-transparent` | `TestFirewallTProxyEndToEndNetns` |
| 3 | Runs `ze show firewall ruleset` after commit | Firewall plugin -> backend dump -> formatted ruleset output showing `socket-transparent` and `tproxy` | `test/plugin/firewall-tproxy.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestParseAndValidateTProxy` | Parsing and validation of valid IPv4/IPv6/inet `tproxy` rules and rejection of invalid hook, chain type, protocol, family mismatch, empty target, and conflicting actions | |
| `TestParseAndValidateSocketTransparent` | Parsing and validation of `socket-transparent true/false` and family/hook constraints | |
| `TestLowerTProxyExpressionOrder` | Verifies `nft.lowerRule` emits `meta nfproto` (for `inet`), `counter`, `expr.TProxy`, `meta mark set`, and `accept` in exact order | |
| `TestLowerSocketTransparent` | Verifies `nft.lowerMatch` emits `expr.Socket{Key: SocketKeyTransparent}` + `expr.Cmp` | |
| `TestFirewallVPPRefusesTProxyAndSocketTransparent` | Verifies VPP verifier rejects both features with operator fixes | |
| `TestFirewallDoctorReportsMissingTProxyAndSocket` | Verifies doctor check findings and registered diagnostic codes | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `tproxy to-port` | `1..65535` | `1`, `65535` | `0` | `65536` |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `firewall-tproxy` | `test/plugin/firewall-tproxy.ci` | Commits `inet` prerouting chain with `socket-transparent` and `tproxy` + `mark-set`, verifies ruleset via `show firewall ruleset`, and verifies validation refusals on invalid hooks/protocols | |
| `TestFirewallTProxyEndToEndNetns` | `internal/plugins/firewall/nft/tproxy_linux_test.go` | Real Linux network namespace test with `IP_TRANSPARENT` TCP listener proving transparent interception, `socket-transparent` hit on established flow, and non-marking when no listener binds the target port | |

### Interop Tests (Scope: protocol)
N-A — firewall packet interception is local Linux netfilter datapath behavior, not a network routing protocol wire exchange.

## Subsystems changed
- `internal/component/firewall` - YANG schema (`ze-firewall-conf.yang`), abstract model (`MatchSocketTransparent`, `ActionTProxy`), config parser, and semantic validator
- `internal/plugins/firewall` - Linux nftables lowering (`nft/`), kernel capability probes and doctor codes (`nft/`), ruleset display, and VPP verifier refusal (`vpp/`)
- `deploy/kernel` - Appliance runtime kernel config (`runtime/kernel.config`) enabling `CONFIG_NF_TPROXY_*`, `CONFIG_NFT_TPROXY`, `CONFIG_NF_SOCKET_*`, `CONFIG_NFT_SOCKET`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/component/firewall/yang/ze-firewall-conf.yang` adds `socket-transparent` under `match` and `tproxy` container under `then` |
| YANG validation constraints | Yes | `to-port` uses `zt:port` (`1..65535`), `to-address` uses `zt:ip-address`, `socket-transparent` uses `boolean` |
| YANG custom validators | No | Native YANG types plus `internal/component/firewall/validate.go` semantic checks cover all cross-leaf hook/family/protocol rules |
| CLI commands/flags | No | Configured through existing `firewall` config editor hierarchy; displayed by existing `show firewall ruleset` |
| CLI grammar (keyword before value) | N-A | No new operational CLI command added |
| Editor autocomplete | Yes | Automatic from YANG schema for `socket-transparent`, `tproxy`, `to-address`, `to-port` |
| Functional test for new RPC/API | Yes | `test/plugin/firewall-tproxy.ci` covers config commit, display, and refusals |
| Pipe completeness | N-A | Uses existing `show firewall ruleset` pipe-complete handler |
| Env var registration | N-A | No `environment/` leaf added |
| Doctor check for runtime dependencies | Yes | `internal/plugins/firewall/nft/kernelcap_linux.go` probes `nft_tproxy` and `nft_socket` and registers codes via `diagnostic.Register` |
| Doctor code per problem class | Yes | `doctor-firewall-tproxy-unsupported` and `doctor-firewall-socket-unsupported` (host/runtime capability phase) |
| Prometheus counters/metrics | No | Existing per-term nftables packet/byte counters already cover TPROXY and socket-transparent terms |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not a BGP feature |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/` firewall maturity record |
| 2 | Config syntax changed? | Yes | `docs/guide/firewall.md`, `docs/guide/configuration.md` |
| 3 | CLI command added/changed? | No | No new CLI verb; `show firewall ruleset` output updated in `docs/guide/firewall.md` |
| 4 | API/RPC added/changed? | No | No new RPC |
| 5 | Plugin added/changed? | No | Existing `firewall` plugin extended, no new plugin registered |
| 6 | Has a user guide page? | Yes | `docs/guide/firewall.md` (add Transparent Proxy / TPROXY and `socket-transparent` section) |
| 7 | Wire format changed? | No | Standard Linux netfilter netlink ABI only |
| 8 | Plugin SDK/protocol changed? | No | No SDK or IPC change |
| 9 | RFC behavior implemented, changed, or newly proven? | N-A | Not an RFC protocol feature |
| 10 | Test infrastructure changed? | No | Uses existing `.ci` and netns test helpers |
| 11 | Affects daemon comparison? | No | Firewall comparison unaffected |
| 12 | Internal architecture changed? | Yes | `docs/architecture/firewall/README.md`, `docs/architecture/firewall/fw-6-firewall-vpp.md` |
| 13 | Route metadata keys added/changed? | N-A | Firewall only |
| 14 | Prometheus counters added/changed? | No | No new metrics |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | No registry entry changed |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Run `./le spec citation anchors`; expected anchors in `docs/architecture/firewall/README.md`, `docs/architecture/firewall/fw-6-firewall-vpp.md`, `docs/guide/firewall.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Update `docs/guide/firewall.md` examples to show `socket-transparent` + `tproxy` + `mark-set` |

## Design presentation

### What changes

Operators can configure transparent-proxy interception natively in Ze's `firewall` hierarchy using `match { socket-transparent true; }` and `then { tproxy { to-address 127.0.0.1; to-port 8443; } mark-set 0x1; accept; }` inside a prerouting filter chain. On Linux, Ze lowers these to native `nft_socket` and `nft_tproxy` netlink expressions in the exact order required so unmatched flows are never marked, and builds the required netfilter options directly into the appliance kernel. On VPP, commit refuses both features cleanly with an operator fix.

### Before and after

1. **Matching established transparent sockets:** Before, Ze had no `socket-transparent` match, making it impossible to short-circuit established TPROXY flows ahead of intercept rules. After, `match { input-interface eth0; protocol tcp; socket-transparent true; } then { mark-set 0x1; accept; }` lowers directly to `iifname "eth0" meta l4proto tcp socket transparent 1 counter meta mark set 0x1 accept`.
2. **Redirecting to a local transparent proxy:** Before, Ze had only NAT actions (`dnat`, `redirect`) which rewrite packet headers and lose the original destination unless conntrack `SO_ORIGINAL_DST` is used. After, `then { tproxy { to-address 127.0.0.1; to-port 8443; } mark-set 0x1; accept; }` delivers packets unmodified to the `IP_TRANSPARENT` listener while marking only matched packets `0x1`.
3. **Appliance kernel and diagnostics:** Before, `deploy/kernel/runtime/kernel.config` omitted `CONFIG_NFT_TPROXY` and `CONFIG_NFT_SOCKET`, and `ze doctor` had no probe for them. After, the appliance kernel builds all six options in and `ze doctor` reports missing host kernel support clearly.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Use `redirect` / `dnat` instead of `tproxy` | Rewrites destination IP/port (breaks `IP_TRANSPARENT` proxies that inspect `getsockname` directly without `SO_ORIGINAL_DST`, and requires conntrack state for every flow) |
| Shell out to `nft -f` in a bespoke intercept plugin | Violates Ze's single-owner netlink firewall architecture (`docs/architecture/firewall/table-ownership-and-shutdown-flush.md`) and duplicates firewall validation, counters, and reload transactions |
| Mark `socket-transparent` and `tproxy` with `ze:backend kernel` in YANG | Departs from `docs/architecture/firewall/fw-6-firewall-vpp.md`, which keeps VPP firewall refusals in `internal/plugins/firewall/vpp/verify.go` |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | YANG syntax for `tproxy` target under `then` | (a) Recommended: `tproxy { to-address 127.0.0.1; to-port 8443; }` matching Ze's existing `dnat { to-address ...; to-port ...; }` naming; (b) single-leaf `tproxy-to 127.0.0.1:8443` | |
| C-2 | Port-only and address-only `tproxy` support | (a) Recommended: support `to-address` + `to-port` and `to-port`-only (`tproxy ip to :8443`), and test whether vendored `google/nftables` needs a patch if `to-address`-only (`RegPort == 0`) is desired; (b) require `to-port` whenever `tproxy` is set | |
| C-3 | Explicit `family` leaf inside `tproxy` for port-only `inet` rules | (a) Recommended: infer IPv4/IPv6 from `to-address`, and add optional `family ipv4\|ipv6` leaf required only when `to-address` is omitted inside a `family inet` table; (b) infer from `source-address`/`destination-address` or require `to-address` in `inet` tables | |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- add YANG nodes, model structs, stub parser/validator/lowering/VPP/doctor entries, and failing wiring tests
   - Tests: `TestFirewallTProxyAndSocketTransparentConfigToNetlink`, `TestFirewallVPPRefusesTProxyAndSocketTransparent`, `TestFirewallDoctorReportsMissingTProxyAndSocket`
   - Verify: wiring tests compile and fail because stubs do not lower or validate yet
2. **Phase: Model, YANG, and Semantic Validation** -- implement `MatchSocketTransparent` and `ActionTProxy` parsing, full hook/family/protocol/conflict validation, and boundary tests
   - Tests: `TestParseAndValidateTProxy`, `TestParseAndValidateSocketTransparent`
   - Verify: unit tests fail then pass; all invalid combinations return `opererr` messages with fixes
3. **Phase: Linux nftables Lowering, Ordering, and VPP Refusal** -- implement `expr.Socket` and `expr.TProxy` lowering with guaranteed `counter -> tproxy -> mark-set -> accept` order, ruleset rendering, and VPP verifier refusals
   - Tests: `TestLowerTProxyExpressionOrder`, `TestLowerSocketTransparent`, `TestFirewallVPPRefusesTProxyAndSocketTransparent`
   - Verify: expression order and VPP refusals pass
4. **Phase: Kernel Config, Capability Probes, and End-to-End Proofs** -- add the six kernel config options to `deploy/kernel/runtime/kernel.config`, implement `kernelcap` probes and doctor codes, and run real netns TPROXY test and `.ci` functional test
   - Tests: `TestFirewallDoctorReportsMissingTProxyAndSocket`, `TestFirewallTProxyEndToEndNetns`, `test/plugin/firewall-tproxy.ci`
   - Verify: real `IP_TRANSPARENT` TCP session intercepts cleanly, established flow hits `socket-transparent`, non-listening port stays unmarked

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-6 has an implementation and test proof |
| Feature completeness | Every user story reaches Linux nftables from YANG config and renders in `show firewall ruleset` |
| Correctness | `tproxy` always emits BEFORE `mark-set` and `accept` in `lowerRule`; `inet` table emits `meta nfproto` guard before `expr.TProxy`; `NFTA_TPROXY_REG_PORT` handling matches kernel expectations |
| Naming | YANG leaves match existing `dnat`/`snat` naming (`to-address`, `to-port`) and kebab-case (`socket-transparent`) |
| Data flow | Zero netlink/nftables imports inside `internal/component/firewall` |
| Operator errors and doctor codes | Every validation refusal and VPP refusal is an `opererr` with a fix on the last line; `doctor-firewall-tproxy-unsupported` and `doctor-firewall-socket-unsupported` registered via `diagnostic.Register` |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| YANG + model + validator for `socket-transparent` and `tproxy` | `./le test unit pkg path ./internal/component/firewall` |
| Linux nftables lowering + netns TPROXY proof + doctor probes | `./le test unit pkg path ./internal/plugins/firewall/nft` |
| VPP refusal proof | `./le test unit pkg path ./internal/plugins/firewall/vpp` |
| Appliance kernel config updated | `grep -E 'CONFIG_(NF|NFT)_(TPROXY|SOCKET)' deploy/kernel/runtime/kernel.config` |
| Functional test | `./le test plugin firewall-tproxy` |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Input validation | Reject port `0`, invalid IP literals, and cross-family IPv4/IPv6 mismatches before netlink serialization |
| Misrouted traffic / fail-open marking | Verify `tproxy` precedes `mark-set` so traffic with no bound transparent socket is never marked `0x1` and looped to `lo` |
| Privilege / backend bypass | Verify VPP refuses `tproxy` and `socket-transparent` rather than silently omitting the rule |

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
| Emit `tproxy` ahead of `mark-set` and `accept` in the same nftables rule | Emit `mark-set` before `tproxy` | Kernel `nft_tproxy_eval` breaks rule evaluation when no listening `IP_TRANSPARENT` socket matches; placing `tproxy` first prevents marking traffic that has no local proxy listener |
| Refuse `tproxy` and `socket-transparent` in `internal/plugins/firewall/vpp/verify.go` | YANG `ze:backend kernel` annotation | Matches Ze's documented VPP firewall contract (`docs/architecture/firewall/fw-6-firewall-vpp.md`) |

## Known Limitations

- Delivery of marked packets to the local socket requires policy routing (`ip rule fwmark 0x1 lookup 100`) and a `local 0.0.0.0/0 dev lo` route in table 100, which are specified in `plan/post-release/features/spec-tproxy-intercept-2-mark-routing-rules-and-local-routes.md`.
- Full VRF redirection of non-intercepted transit traffic is owned by `plan/post-release/features/spec-vrf-0-umbrella.md`.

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
- [ ] AC-1..AC-N all demonstrated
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
- [ ] **Commit B:** `remove plan/post-release/features/spec-tproxy-intercept-1-tproxy-and-socket-match.md` only, in the same `./le commit create` script
