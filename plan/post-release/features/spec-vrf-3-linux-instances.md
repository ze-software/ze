# Spec: vrf-3-linux-instances -- A named network instance on Linux

| Field | Value |
|-------|-------|
| Status | design |
| Scope | config |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Full VRF isolation is not offered yet; this phase makes a named instance real on Linux and waits for the two phases before it |
| RFC gaps | - |
| Depends | spec-vrf-1-config-delivery.md, spec-vrf-2-route-tables.md |
| Phase | 3 |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Updated | 2026-12-22 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Phase 1 lets an operator write `network { instance red { table 1001; interface [ eth0.100 ]; } }` and then refuses it. Phase 2 gives every route a table. This spec is the Linux half of Phase 3: it makes the named instance real on a Linux router. Ze creates the kernel device of the instance, gives it its table, puts the interfaces of the instance in it, orders the routing rules so that instances stay apart, and gives later phases a way to open a socket inside an instance.

The work comes from `plan/post-release/features/spec-vrf-0-umbrella.md`, whose agreed table binds it, and from `plan/post-release/features/spec-vrf.md`. It takes these acceptance criteria of `spec-vrf.md`: AC-1 to AC-6, the Linux half of AC-7, AC-12, and AC-15 to AC-20.

**Words used here.** An *instance* is a named one, such as `red`; the *default instance* is the main table. A *member* is an interface an instance lists. The *instance device* is the kernel's VRF device.

**Not in this spec, with the owner of each:**
- VPP: the other half of AC-7, and AC-8, AC-9, AC-10, AC-13 and AC-14. A later child of Phase 3 owns them, and it needs `plan/post-release/features/spec-bgp-netns.md`. Until then a VPP router refuses a named instance.
- AC-11, the VPP bridge fix. It needs no instance, so it can be a spec of its own.
- Protocols, static routes and services inside an instance, and per-instance commands: `plan/post-release/features/spec-vrf-4-protocols-and-services.md` and `plan/post-release/features/spec-vrf-management-listeners.md`.
- The kernel patch for `next-table`: `plan/post-release/features/spec-vrf-6-redistribution.md`, the first phase that has a user for it.
- Firewall rules that name an instance, and conntrack zones: `plan/post-release/features/spec-vrf-7-firewall-and-conntrack.md`.

This split is a proposal of the main session. Thomas has not agreed to it: it is choice C-1.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/iface/management.md` - the interface component, and the kernel facts this design rests on
  → Constraint: a device Ze owns carries its mark in the interface alias, and a device without the mark is never deleted
- [ ] `docs/architecture/policyroute/policy-routing.md` - policy routing, operator rules and the reserved ranges
  → Constraint: marks `0x50000..0x5FFFF` and tables `2000..2999` belong to policy routing
- [ ] `docs/architecture/cli/command-namespacing.md` - the `network` block and its command
  → Decision: the default instance keeps the bare commands; per-instance commands come in Phase 4
- [ ] `docs/architecture/bfd.md` - BFD already has a VRF notion
  → Constraint: a link belongs to the VRF its master chain ends in
- [ ] `docs/architecture/rib/unified-locrib.md` - the Loc-RIB and the connected provider
  → Constraint: a connected path names no next hop, and one provider answers for it
- [ ] `docs/architecture/fib/fib-depth-4-srv6.md` - how the kernel looks up an encapsulated packet
  → Constraint: a kernel without patch 0014 uses the input device in that lookup
- [ ] `docs/architecture/firewall/README.md` - the address-type match exists already
  → Constraint: a match needs its kernel capability registered
- [ ] `docs/architecture/doctor-and-health-checks.md` - doctor checks and kernel capabilities
  → Constraint: each problem class has its own code, registered by its owner

### RFC Summaries (Scope: protocol)
- [ ] None. A VRF device is a kernel object, and no wire format changes.

**Key insights:**
- The kernel adds the l3mdev rule once for each network namespace. If Ze removed it, a later instance would have none.
- A routing rule sees the instance device as input interface, never the member.
- Joining or leaving takes a running interface down and up, and drops the routes over it that Ze wrote. Its IPv4 addresses stay, and the kernel announces nothing.
- BGP reads no address event. A commit stops and starts it by the disturbed addresses of the operation plan, so a change of instance has to be in that plan.
- A member's prefixes must leave every place that speaks for the default instance. The kernel does this for forwarding. Ze's own readers do not know it yet.
- Every reader of an address event speaks for the default instance today, so the event keeps that meaning.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/networkinstance/validate.go` - `validateNetworkInstanceTree` checks names, tables and collisions, then `unsupportedInstanceRefusal` refuses every named instance
- [ ] `internal/plugins/networkinstance/register.go` - an unscoped tree validator, so a start refuses what a commit refuses
- [ ] `internal/plugins/networkinstance/cmd_show.go` - rows of name, table id and state; answers for the default instance even when the plugin does not run
- [ ] `internal/component/iface/register.go` - runs in the daemon only, owns `interface`, reads `class-of-service` and `policy`; writes IPv6 default routes with no table
- [ ] `internal/component/iface/config_apply.go` - creates devices, properties and VLAN units, bond and bridge members, sysctls, admin up, then addresses, each step with its undo; `reconcileOwnedDevices` manages devices marked by alias
- [ ] `internal/component/iface/backend.go` - `Backend.AddRoute` and `RemoveRoute` name no table
- [ ] `internal/component/iface/pppoe_client.go` - the device of a PPPoE client is new on every session; its addresses and default route follow the bring-up
- [ ] `internal/component/iface/interface_reference.go` - the peer of a veth is a special case in the list of configured names
- [ ] `internal/plugins/fib/kernel/mplscontext_linux.go` - selector at priority 1, guard at 2, and a conflict check that lets only the kernel's local rule at 0 pass
- [ ] `internal/core/iprule/iprule.go` - rule encoders, reserved tables, IPsec priority 30000
- [ ] `internal/plugins/policyroute/translate.go` - one priority from 100 up for each marking rule, with no upper bound
- [ ] `internal/plugins/routingtable/register.go` - operator rules, refused on VPP by a data-plane feature of their own
- [ ] `internal/plugins/connected/connected.go` - connected prefixes keyed by prefix alone, each with the set of addresses that cover it
- [ ] `internal/core/network/network.go` - `RealDialer` and `RealListenerFactory` set MD5 and TTL in one control callback
- [ ] `internal/core/network/connected.go` - `InterfacePrefixes` reads every interface of the host
- [ ] `internal/core/sourceaccess/commit_guard.go` - `CheckCommitLockout` judges source lists, not interfaces
- [ ] `internal/component/config/validators.go` - a validator that refuses the unused leaf `vrf` of an interface unit
- [ ] `internal/appliance/kernelreq.go` - none of the three VRF options is required
- [ ] `internal/component/iface/operation.go` - `decomposeIfaceOperations` plans a commit only when `interface` changed; `add-address` waits 5 seconds for `addr-added`
- [ ] `internal/component/config/transaction/operation.go` - `DisturbedAddresses` reads only the operations that destroy an address; a decompose request carries one root
- [ ] `internal/component/plugin/server/reload_tx.go` - the first pass of the planner asks the roots with a diff, and the second also those that bind to a disturbed address
- [ ] `internal/component/bgp/plugin/operation.go` - `decomposeBGPOperations` stops and starts a peer whose local address is disturbed, and every peer that lets the kernel choose its source
- [ ] `internal/plugins/iface/netlink/address_watch_linux.go` - `watchKernelAddresses`, the watch BGP uses, signals on kernel address messages only
- [ ] `internal/component/config/listener.go` - `CollectListeners` returns the listen addresses of a config tree
- [ ] `internal/component/iface/static_ipv6.go` - `restoreStaticIPv6` writes again a configured IPv6 address that is missing on a device that is up

**Behavior to preserve:**
- A router with no named instance keeps the routing rules Ze writes for it, their priorities and its three socket values. Its policy routing table gains one match that changes no verdict. One config that was accepted is not any more: an operator rule at 1000 to 1019 (below).
- `interface veth` is unchanged.
- MPLS bypass traffic is never sent by the ordinary table while its rules move.
- Marks `0x50000..0x5FFFF` and IPsec priority 30000 stay.
- The answers of `show network instance` for the default instance keep their three keys, and gain one.

**Behavior to change:**
- A named instance is accepted on a Linux router with the kernel data plane, and Ze creates it.
- The unused leaf `vrf` of an interface unit, its validator and its test go. A config that still holds the word is refused on every path: by the text parser, which knows no such leaf, and, for a tree that no text parser built, by the interface component when it reads the unit. That refusal stays, because the section walk of a commit skips a leaf it does not know.
- On every router, with or without an instance: an operator rule at 1000 to 1019 is refused, as one at 30000 is today. These numbers are Ze's, so the first instance finds them free.
- With a named instance: the local rule moves to 1001, the MPLS rules to 1010 and 1011, operator rules start at 1020, and policy routing holds at most 900 rules.
- A member belongs to no feature that serves the default instance, and a config that says otherwise is refused.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Devices Ze owns | `internal/component/iface/config_apply.go` (`reconcileOwnedDevices`) | Creates, repairs and removes marked macvlans, bridges and links | Extends: the instance device is one more owned kind, with its own spec (name and table) |
| Interface kinds | `internal/component/iface/register_kind_veth.go` (`ifaceKind`) | Each kind registers its parser, names and rules | Extends: `cross-connect` is one more kind, and a kind gives its own further device names, so the special case for a veth peer goes |
| Rule encoder | `internal/core/iprule/iprule.go` (`Mark`, `Source`) | Builds the rules of policy routing, operator rules and IPsec | Extends: an l3mdev rule, a local rule, a listing that reports l3mdev, and the one table of priorities |
| Kernel capability | `internal/component/kernelcap` (`MustRegisterModule`) | Refuses a start or reload, and feeds `ze doctor`, when a used option is absent | Extends: one capability for the instance device |
| Required kernel options | `internal/appliance/kernelreq.go` (`runtimeKernelRequirements`) | A build fails when an option is missing | Extends: three options |
| Data-plane verdict | `internal/component/plugin/registry` (`DataPlaneFeature`) | A feature says which planes it needs | Extends: a named instance needs the kernel plane |
| Boot hold | `internal/component/plugin/registry` (`BootHoldRoots`) | A mismatch under such a root refuses the start | Extends: `network/instance`, because a start without it would put a member in the default instance |
| Whole-config checks | `internal/plugins/networkinstance/validate.go` (`validateNetworkInstanceTree`) | Judges a config over several roots | Extends: it also compares the members with the registered uses |
| Address-type match | `internal/component/firewall` (`MatchFIBType`) | Matches packets for a local address | Extends: policy routing uses it for its guard |
| Learned routes | `internal/component/iface/backend.go` (`AddRoute`, `RemoveRoute`, `ListRoutes`) | Write DHCP, router-advertisement and PPP default routes in the main table | Does not change: new calls that name a table stand beside them, for router advertisements and the PPPoE client |
| Sockets with options | `internal/core/network/network.go` (`RealDialer`, `RealListenerFactory`) | Set MD5 and TTL before bind or connect | Extends: a device, set in the same callback by the function of `internal/core/vrfnet` |
| Commit lockout guard | `internal/core/sourceaccess/commit_guard.go` (`CheckCommitLockout`) | Refuses a plain commit that shuts out its own session | Extends: a registered check judges the interface the session uses |
| Sysctl defaults | `internal/component/iface/config_sysctl.go`, the `(sysctl, default)` event | An owner asks for a kernel value | Extends: three values, asked for while an instance exists |
| Sysctl write guard | `internal/core/sysctl` (`RegisterWriteGuard`) | An owner refuses a write that breaks it | Extends: refuses to open the three values while an instance exists |
| End of a reload | `internal/component/iface/register.go` (`OnConfigComplete`) | Runs once for a whole reload, after every participant has applied or rolled back; the interface component drops its undo there | Extends: the rules of the other layout go there. `OnConfigCommitted` does not fit: it closes only the section apply, and the interface component applies by operations |
| End of a start | `pkg/plugin/sdk` (`OnAllPluginsReady`), used by `internal/component/ike/engine/register.go` | Runs once every plugin is ready | Extends: the same step for a start, which has no reload. `OnRoutingActivate`, which the static plugin uses, does not fit: it says that routing may start, not that every owner of a rule has configured |
| Roots a participant reads | `internal/component/plugin/registry` (`ConfigReads`), `internal/component/config/transaction/orchestrator.go` (`checkOperationRootCoverage`) | A participant gets a root it reads. A participant that plans one root it *owns* and leaves another owned root out of the plan aborts the commit | Extends: `network` joins `class-of-service` and `policy` in the `ConfigReads` of the interface component, and never its `ConfigRoots`. So the check does not count it against the plan, and `network-instance` stays its one owner |
| BFD's VRF | `internal/component/bfd` (`vrfMembership`) | Binds to the device named as the VRF | Does not change: the instance device has the name BFD expects |
| Operations of a commit | `internal/component/iface/operation.go` (`decomposeIfaceOperations`), `internal/component/plugin/server/reload_tx.go` (`decomposeRoots`) | An owner turns a changed root into ordered operations | Extends: the interface component also plans from the `network` root, and has three more operations |
| Disturbed addresses | `internal/component/config/transaction/operation.go` (`DisturbedAddresses`) | An address that an operation removes makes BGP stop before and start after | Extends without a change of the function: joining or leaving is planned as a removal and an addition of each address |
| Settlement | `internal/component/iface/operation.go` (`iface-add-address-settles-addr-added`) | An added address counts as applied once its event arrives | Extends: one more rule, for an address added in an instance |
| Listen addresses of a config | `internal/component/config/listener.go` (`CollectListeners`) | Finds every list the schema marks as a listener | Extends: the network-instance check reads it |
| Lost IPv6 addresses | `internal/component/iface/static_ipv6.go` | Writes a configured address again when a device is up | Does not change: it also repairs a VLAN unit whose parent joins or leaves |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | Ze is a platform, and other people's code runs against it | every directory | "A change under `pkg/` is a change to a published contract." | agrees | No type under `pkg/` changes. Two event names are added, and the old names keep their meaning for a third-party reader |
| `docs/architecture/cli/command-namespacing.md` | Why the shipped CLI isn't `router`-rooted, and what VRF changes | `internal/plugins/networkinstance` | "Ze refuses every named instance until it can create one." | departs | Linux creates it, VPP refuses it |
| `docs/architecture/cli/command-namespacing.md` | Why the shipped CLI isn't `router`-rooted, and what VRF changes | `internal/plugins/networkinstance` | "object-rooted form so the single-instance case pays no verbosity tax" | agrees | No command path is added; the bare commands stay the default instance's |
| `docs/architecture/rib/unified-locrib.md` | Authoritative selected views | `internal/plugins/connected` | "at the distance configured for connected, and `table` is `default`" | departs | `table` names the instance of the prefix |
| `docs/architecture/policyroute/policy-routing.md` | Reserved ranges by construction | `internal/core/iprule` | "Ze reserves three table ranges" | agrees | The VRF range keeps its numbers and gets its producer. The rule priorities join it in the same package, under the same disjointness test |
| `docs/architecture/policyroute/policy-routing.md` | Standalone mark-based routing rules (`routing { rule <name> }`) | `internal/plugins/routingtable` | "Each rule declares `priority` (`1..32765`, refusing `iprule.IPsecSourceGuardPriority`" | departs | 1000 to 1019 is refused on every router, as the umbrella says, and with an instance the range starts at 1020 |
| `docs/architecture/policyroute/policy-routing.md` | Reserved ranges by construction | `internal/plugins/policyroute` | "The fwmark range is `0x50000` to `0x5FFFF`." | agrees | WireGuard now refuses a mark of that range, as operator rules do |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Both ESP forms on one inbound state | `internal/component/ike` | "the kernel's priority-0 `local` rule in place (`ensureMPLSSelector`)" | departs | With an instance the local rule is at 1001. No rule of Ze's selects ESP by protocol, so the fast path stays right |
| `docs/guide/ipsec.md` | Both ESP wire forms | `internal/component/ike` | "Ze adds no `ipproto` rule and never moves the `local` rule" | departs | The first half stays true, the second does not |
| `docs/architecture/config/apply-ordering.md` | The binding context | `internal/component/iface` | "Ze has no VRF support today. This is a constraint on the design. It is not a" | departs | Ze has it on Linux |
| `docs/architecture/config/apply-ordering.md` | The binding context | `internal/component/iface` | "unchanged. A VRF change is a disturbance of its own." | agrees | The plan of the commit removes each address of an interface that changes instance and adds it again. Its removal from the default instance, or its return there, is a disturbed address, so BGP stops before and starts after (AC-28). No binder is in an instance yet; Phase 4 owns that |
| `docs/architecture/config/apply-ordering.md` | When an address is disturbed | `internal/component/iface` | "An address is disturbed when the commit removes it, when it changes interface," | agrees | A change of instance is applied as a removal and an addition too, so the same function reports it |
| `docs/architecture/config/transaction-protocol.md` | Decomposition ownership | `internal/component/plugin` | "`OperationDecomposerFor(root)` per affected root and collects the results." | departs | The registration of a decomposer can name further roots it plans from. The interface component names `network`, so a commit that changes only an instance has a plan |
| `docs/architecture/config/transaction-protocol.md` | Decomposition ownership | `internal/component/config` | "config root name, the active and candidate JSON for that root, the diff, and the" | departs | The request also carries both sides of the further roots |
| `docs/guide/bfd.md` | Multi-VRF and interface binding | `internal/component/bfd` | "Non-default VRFs bind the socket to the VRF device name" | agrees | The instance device has the instance's name |
| `docs/architecture/iface/management.md` | Facts | `internal/component/iface` | "Linux v7.3 adds the l3mdev routing rule at priority 1000 when the first VRF device of a network namespace is created: for IPv4 and IPv6, and for the IPv4 and IPv6 multicast rules when the kernel is built with several multicast tables for that family. It never adds the rule again in that namespace, and the deletion of a VRF device never removes it." | agrees | Ze deletes the IPv4 and IPv6 rules with the last instance, as the umbrella says, so Ze and not the kernel adds them for the next one. It leaves the multicast rules alone: Ze routes no multicast in an instance |
| `docs/architecture/iface/management.md` | Facts | `internal/component/iface` | "Linux v7.3 cannot change the table of a VRF device: the VRF driver has no change operation, and the kernel answers such a request with "operation not supported"." | agrees | A changed table means a new device (AC-11) |
| `docs/architecture/iface/management.md` | Facts | `internal/component/bfd` | "In Linux v7.3 a socket bound to a device holds the index of that device, and the deletion of the device does not change it. A device made again with the same name gets a new index, so the socket stays bound to the device that is gone." | agrees | BFD opens its loops of the instance again (AC-22) |
| `docs/architecture/iface/management.md` | Facts | `internal/component/iface` | "When an interface joins or leaves a VRF, Linux v7.3 keeps its IPv4 addresses and sends no netlink address message for them." | agrees | The reason the plan of the commit reports the change, and the monitor reads the master of a device |
| `docs/architecture/iface/management.md` | Facts | `internal/component/iface` | "A VLAN device of Linux v7.3 follows the state of its parent in deferred work, which reads the state of the parent when it runs. A parent that is down and up again before the work runs leaves the VLAN device up. A parent that stays down takes the VLAN device down with it, and up again when the parent is up. The VLAN device keeps its own master when its parent joins a VRF." | agrees | A unit over a member stays where it is; when it does go down, the existing repair writes its IPv6 addresses again (R-1) |
| `docs/architecture/iface/management.md` | Facts | `internal/component/iface` | "In Linux v7.3 a network device has at most one master, whatever its kind (a bridge, a bond or a VRF device). A second one is refused with "device or resource busy"." | agrees | A port of a bridge or bond is refused as a member (AC-2) |
| `docs/architecture/iface/management.md` | Facts | `internal/core/iprule` | "The rule for the local table that Linux v7.3 adds at priority 0, for IPv4 and IPv6, is not a permanent rule. It can be deleted, and added again at another priority." | agrees | Ze moves it to 1001 and back (AC-3) |
| `docs/architecture/iface/management.md` | Facts | `internal/component/iface` | "A lookup of Linux v7.3 that finds no route in the table of one routing rule continues with the next rule. An unreachable route ends the lookup, and the sender of a forwarded packet gets an ICMP unreachable message. The kernel's VRF guide gives an unreachable default route at metric 4278198272 for this purpose: any other default route of the table wins over it." | agrees | Each instance table gets that route (AC-8) |
| `docs/architecture/iface/management.md` | Facts | `internal/plugins/iface/netlink` | "In Linux v7.3 `CONFIG_NET_VRF` can be built in or be the module `vrf`. It depends on `CONFIG_NET_L3_MASTER_DEV`, on `CONFIG_IP_MULTIPLE_TABLES` and, in a kernel with IPv6, on `CONFIG_IPV6_MULTIPLE_TABLES`." | agrees | The capability names the option and the module (AC-9) |
| `docs/architecture/iface/management.md` | Facts | `internal/component/l2tp` | "A VRF of Linux v7.3 acts on layer 3 and above only. Programs and protocols of layer 2, such as LLDP, work on a member as on any other interface." | agrees | The reason readers that work on frames are kept in the table of readers |
| `docs/architecture/iface/management.md` | Facts | `internal/core/network` | "In Linux v7.3 a socket bound to a member of a VRF, or to the VRF device, receives a packet that arrives on that member. A socket bound to no device receives it only when the l3mdev value of its protocol is 1. The same address and port can be open once in a VRF and once outside it. IPv6 neighbour discovery (router and neighbour solicitations and advertisements, and redirects) is the exception: the packet stays on the member, so a raw socket bound to no device receives it whatever the value, and a socket bound to the VRF device does not." | agrees | With the three values at 0 the instances stay apart, but for neighbour discovery (AC-7, AC-16). The one socket of Ze that reads it, the router-advertisement sender's, is bound to its interface, so it takes no packet of another one |
| `docs/architecture/iface/management.md` | Facts | `internal/plugins/iface/netlink` | "In Linux v7.3 a raw IPv6 socket bound to a member of a VRF receives the packets that arrive on that member, neighbour discovery included, with `raw_l3mdev_accept` 0." | agrees | The router-advertisement sender answers solicitations on a member (A-5). Learned default routes need no such socket: Ze learns them from the kernel's netlink messages |
| `docs/architecture/iface/management.md` | Facts | `internal/plugins/iface/netlink` | "Linux v7.3 sends a link message (`RTM_NEWLINK`) when a device gets or loses its master." | agrees | The monitor and the address watch learn a change of instance from it |
| `docs/architecture/iface/management.md` | Facts | `internal/component/iface` | "Linux v7.3 looks the outer packet of a GRE, GRETAP, IPIP, SIT or IPv6 tunnel up by the underlay device and the mark the tunnel names, that of a WireGuard interface by no device but its mark, and that of a VXLAN interface by its underlay device and the mark of the inner packet. A VRF the tunnel or WireGuard interface itself is in has no part in that lookup." | agrees | The outer packets of a member stay in the default instance (AC-14); an underlay that is a member is refused (AC-17). A marked packet that leaves by VXLAN has its outer packet looked up in the table of the mark, with or without an instance (Known Limitations) |
| `docs/architecture/iface/management.md` | Facts | `internal/plugins/policyroute` | "When a match of an nftables rule fails, Linux v7.3 leaves that rule and evaluates the next rule of the chain." | agrees | The guard changes nothing but the mark (AC-24) |
| `docs/architecture/iface/management.md` | Facts | `internal/component/iface` | "Linux v7.3 takes a running interface down and up again when it joins or leaves a VRF device, and the deletion of a VRF device does so to every member. It refuses `lo`, another VRF device, and an interface that is already in a VRF." | agrees | A move releases first; only changed members are touched (R-1) |
| `docs/architecture/iface/management.md` | Facts | `internal/component/iface` | "When an interface joins a VRF, Linux v7.3 moves the local and connected routes of its addresses to the VRF table and drops every other route over the interface. Its global IPv6 addresses are lost when it goes down, unless `keep_addr_on_down` is set." | agrees | The address step runs after the members join, and Ze writes its learned routes again |
| `docs/architecture/iface/management.md` | Facts | `internal/plugins/routingtable` | "For a packet received on a member of a VRF, Linux v7.3 compares the input interface of a routing rule with the VRF device, not with the member. The netfilter prerouting hook sees the packet twice, first with the member and then with the VRF device, and the input hook sees the VRF device." | agrees | The reason `input-interface` and firewall rules on a member are refused (AC-17), and policy routing on one is not |
| `docs/architecture/iface/management.md` | Facts | `internal/plugins/policyroute` | "The nftables match `fib daddr type` of Linux v7.3 looks the address up in the table of the VRF when the packet's device is a VRF device or a member of one, and in the local table otherwise." | agrees | One guard is right for the default instance and for each other (AC-5) |
| `docs/architecture/iface/management.md` | Facts | `internal/component/iface` | "In Linux v7.3 `raw_l3mdev_accept` is 1 by default, so a raw socket bound to no device receives the packets of every VRF. `tcp_l3mdev_accept` and `udp_l3mdev_accept` are 0 by default." | agrees | Ze sets the three to 0 with an instance (AC-7) |
| `docs/architecture/iface/management.md` | Facts | `internal/core/network` | "A TCP MD5 key set in Linux v7.3 without an interface index matches a peer in any VRF, so a socket bound to a VRF device needs no other form of the option." | agrees | The MD5 call is unchanged (AC-16) |
| `docs/architecture/iface/management.md` | Facts | `internal/core/iprule` | "Vendored `vishvananda/netlink` `Rule` has no field for the l3mdev attribute of a routing rule, and `RuleList` drops the attribute, so a listed l3mdev rule reads as a rule with no table." | agrees | Ze lists and writes the rule with the library's low-level request |
| `docs/architecture/fib/fib-depth-4-srv6.md` | Facts | `internal/plugins/fib/kernel` | "Linux v7.3 looks an encapsulated SRv6 packet up by the routing rules and the packet's mark when its encapsulation names no table: with no ingress device on the output path, and with the ingress device on the input path." | agrees | The reason an SRv6 route in an instance needs patch 0014 (AC-23) |
| `docs/architecture/core-design.md` | Facts | `internal/plugins/fib/kernel` | "Linux looks the gateway of a new route up in the route's own table when that table is not main, and falls back to a full lookup when that fails. A route in table 1001 whose gateway only a device route of table 1001 covers is therefore accepted." | agrees | The learned default route of a member is written after its connected route (AC-18) |
| `standards/rfc/short/rfc2385.md` | Compliance Checklist | `internal/core/network` | "[RFC2385-2.0-3] [MUST] A failing comparison must result in the segment being dropped and must not produce any response back to the sender. (§2.0)" | agrees | The kernel does this on a socket bound to an instance device as on any other, because the key is set on that same socket before it connects or listens (AC-16) |
| `standards/rfc/short/rfc5082.md` | Compliance Checklist | `internal/core/network` | "[RFC5082-3-1] [MUST] The TTL field in all IP packets used for transmission of messages associated with GTSM-enabled protocol sessions MUST be set to 255 (§3)" | agrees | The TTL is set on the same socket, in the same callback as the device (AC-16) |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | `internal/plugins/connected` | "external plugin which may need what the RIB need are out of scope ATM" | agrees | Connected routes in an instance need nothing from a forked RIB beyond Phase 2 |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel` | "Table-0 MPLS ingress pushes flow through" | agrees | Ingress pushes stay in the main table; only the priority of the bypass rules moves |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel` | "Two host-side uses stay accepted, so that mixed setups remain possible once VRFs are added" | agrees | Neither host-side use names an instance, and both stay |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | A named instance on VPP is such a mismatch (AC-10) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "The VPP firewall verifier, not a YANG annotation, decides whether" | agrees | No VPP firewall behaviour changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "Every data-plane selector names the plane it programs" | agrees | No selector changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/config` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No BGP export changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/config` | "Egress export chains configure next-hop rewriting through one underlying" | agrees | No BGP export changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/config` | "are BGP engine steps compiled into" | agrees | No BGP export changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/config` | "use standard last-write-wins folding while the auto-appended trailing" | agrees | No BGP export changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/config` | "Explicit next-hop addresses in" | agrees | No BGP policy changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/config` | "applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes" | agrees | No BGP export changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/config` | "is published through one queryable implied-filter seam" | agrees | No filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Ze always starts. The configuration of one service never makes" | agrees | An instance is part of the interfaces, which the later row makes an essential service, not one of the services this row speaks of |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "is superseded for the start: ze starts, that feature stays off" | agrees | The later row takes the essential services out of it. Leaving an instance off would put its members in the default instance |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "hold for the additional services only. The essential services" | agrees | A named instance holds the boot as `interface` does (AC-10) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Each plugin registers its own implied entry in" | agrees | No plugin failure handling changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "ze keeps only the management plane running" | agrees | No plugin failure handling changes. The management plane stays in the default instance |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Keep existing plugin failure handling. This supersedes both plugin proposals" | agrees | No plugin failure handling changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/config` | "reaches the peers without the reactor lock" | agrees | The reactor is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/config` | "choose their peers under the lock, release it, and then write" | agrees | The reactor is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/config` | "An incomplete BGP peer definition, an undecodable peer family" | agrees | No BGP peer handling changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/config` | "An accepted configuration commit retries every BGP neighbour" | agrees | No BGP peer handling changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | No firewall schema changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Ze provides the built-in" | agrees | No authorization changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "A BGP prefix-list entry may name an address group" | agrees | No policy changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/iface` | "Every engine operation names the message it carries or" | agrees | No engine operation is added. The three new operations of a commit are steps the interface component plans and runs inside the daemon, and they carry no plugin message |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "An install of Ze that is not a package lives under /usr/local, as the Filesystem Hierarchy Standard says" | agrees | No install changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "The launcher runs the latest installed version, unless an environment variable" | agrees | No install changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "The systemd unit that ze install systemd writes runs the launcher." | agrees | No install changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "Old versions are kept: installing a version removes no other." | agrees | No install changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "The version commands take the spelling the CLI grammar requires (ai/rules/cli.md)" | agrees | No command is added |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "There is no install.sh. The Linux tarball holds its files under the paths where they are installed" | agrees | No install changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "Ze does not require root to run. It runs as the ze user, provided the capabilities its programs need are available" | agrees | The new steps are netlink requests of the interface component, which writes links and rules today, and no program is started as root |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "A first-release version directory holds ze alone" | agrees | No install changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "On vendor Linux kernels, the generated ze.service unit emits the root-privileged kernel-module loading pre-step" | agrees | The capability of the instance device names the module `vrf`, so both paths of that decision, the loading step and the refusal with its command, treat it as any other module |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin` | "answers a route refresh the way ExaBGP does" | agrees | No ExaBGP behaviour changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin` | "Use the 5.0 format for API 4 neighbor inspection." | agrees | No ExaBGP behaviour changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin` | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | No ExaBGP behaviour changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin` | "The routes of a migrated ExaBGP script skip the RIB, and the switch is on the bus, never on the BGP peer." | agrees | No ExaBGP behaviour changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin` | "ExaBGP wrapper endpoints request `base64`" | agrees | No ExaBGP behaviour changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/iface` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | The connected plugin relies on it: each added address has its removal |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/iface` | "a plugin that only an optional dependency edge loads" | agrees | No load handling changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/iface` | "mints one internal, non-wire boolean grant" | agrees | No grant changes |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/iface` | "starts each declared external program in query mode, never its run loop" | agrees | No offline validation of a program changes |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` | "Start interfaces first, then configured SSH independently of BGP" | agrees | The devices and members are part of the interface step, so later steps find them |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` | "Start eligible routing protocols in ascending order of configured" | agrees | No start order changes |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` | "Start configured SSH without waiting for VPP firewall programming" | agrees | No start order changes |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` | "Stagger eligible routing protocol starts by one second" | agrees | No start order changes |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` | "The three ordering decisions of 2026-12-13 govern configuration apply order" | agrees | The interface component applies first, as today. Only the old local rule goes after every other apply |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` | "Order BGP in the routing configuration apply sequence by" | agrees | No apply order changes |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | `internal/plugins/fib/kernel` | "fib-kernel itself rewrites each protected kernel route to its precomputed LFA or TI-LFA backup" | agrees | The bypass keeps its marks and tables; only its two priorities move |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | `internal/plugins/fib/kernel` | "Fast-reroute metrics are split by layer" | agrees | No fast-reroute metric changes |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `internal/component/bgp/plugins/rib` | "The RIB owes no order between different prefixes it sends together" | agrees | BGP output is untouched |
| `docs/architecture/route-selection.md` | Design decisions | `internal/core/network` | "The BGP RIB resolves next hops against directly connected networks without the operator writing a" | agrees | A member's network is no longer directly connected for BGP, which runs in the default instance (AC-20) |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | `internal/appliance` | "Every Ze installer (the ISO, PXE and ONIE installers), run on a disk that already holds a finished Ze install, updates it" | agrees | No installer changes; the runtime kernel gains three options |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | `internal/appliance` | "The ext4 format of the persistent partition carries metadata checksums" | agrees | No installer changes |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | `internal/appliance` | "installs the A/B layout: a boot partition, two root slots and one shared persistent partition" | agrees | No installer changes |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | `internal/appliance` | "An installer never reformats the persistent partition without telling the operator first" | agrees | No installer changes |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | `internal/appliance` | "The ISO and PXE installers erase a disk that holds data other than a Ze install only when" | agrees | No installer changes |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | `internal/appliance` | "The partition table of an appliance disk is grown in an order that leaves the kernel a table to read after every write" | agrees | No installer changes |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | `internal/appliance` | "is formatted at image build on the build host" | agrees | No image layout changes |
| `docs/architecture/appliance/docker-host.md` | Design decisions | `internal/appliance` | "The QEMU test guest carries Python and ExaBGP, as test-only contents of the docker-host image" | agrees | No guest content changes but its kernel options |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | `internal/appliance` | "When Ze does not believe the host has enough resources for VPP to remain stable, it warns and still starts VPP" | agrees | No VPP behaviour changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze refuses to run VPP unmanaged" | agrees | No VPP supervision changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "through a systemd unit, or by starting the binary directly" | agrees | No VPP supervision changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "and Ze reconnects and can read the state it configured" | agrees | No VPP supervision changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze reflects it in its own model and makes sure IGP and BGP peers are updated" | agrees | No VPP supervision changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "One timer: the alive test" | agrees | No VPP supervision changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "As soon as a loss is declared, Ze makes sure the process is terminal" | agrees | No VPP supervision changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "has exactly two forms. (1) Inside the single timer" | agrees | No VPP supervision changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Blackholing during the restart is accepted. Routes are withdrawn" | agrees | No VPP supervision changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "systemd configuration: Ze cannot be sure that an OS update will not change the unit's settings" | agrees | No VPP supervision changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Two limits. The alive test and the loss declaration use the same time" | agrees | No VPP supervision changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Form (1) adopts on the presence of data" | agrees | No VPP supervision changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "A recovery deadline and a crash-loop limit (N restarts inside a window) bound recovery" | agrees | No VPP supervision changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "After a withdrawal Ze keeps retrying recovery with a growing backoff" | agrees | No VPP supervision changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "The VPP loss itself triggers no withdrawal" | agrees | No VPP supervision changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "A process on VPP's API socket whose pidfd does not resolve to the configured systemd unit" | agrees | No VPP supervision changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "no installation of Ze is without it" | agrees | No packaging changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze starts only its own VPP, the one installed with Ze" | agrees | No packaging changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Every Ze patch is ported to VPP version 26" | agrees | No VPP patch is added |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Every appliance image carries Ze's VPP, test images included" | agrees | No packaging changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "nFPM stays the tool that assembles the package" | agrees | No packaging changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "VPP is post-release. The first release ships the Linux kernel data plane and carries no VPP" | agrees | The Linux half comes first, and this spec is post-release |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "The pipe wins: a command path names the subject and stops" | agrees | No command path is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "It may narrow that answer, extend it, transform it, or deliver it somewhere" | agrees | No pipe changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "reserve storage for its restart marker before it is needed" | agrees | No restart handling changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | No rendering changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "are retired into" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "interface/IP migration are declarative through configuration editing" | agrees | A member moves by a config edit; no move command is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "they change the machine's state directly, in place of the Unix commands" | agrees | No interface command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "Each operational subject owns one rich, logically nested data tree" | agrees | The members join the rows of `show network instance`, not a new command |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "Generic row filtering and shaping follow a simpler Nushell-inspired set" | agrees | The new column is filtered by the generic pipes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "switches to transposed layout (items across the top, fields down the left)" | agrees | No rendering changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "Identity-keyed maps no longer exist in" | agrees | `interfaces` is a list of names |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "Carry both fields with distinct meanings on all five commands" | agrees | No BGP row changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/connected` | "Uniform route payload shape and pipe lookup" | agrees | Connected rows keep the shared keys; `table` holds the instance's name |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/networkinstance` | "declares one default selector: one of its" | agrees | `show network instance` keeps its default selector, `name` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "Ze runs that view: the dispatcher rewrites the line into the pipe form" | agrees | No view is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "A word left over after a command's declared grammar" | agrees | No command grammar changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "the type of the key's value, and has its default key" | agrees | `vrf` joins the values of the existing `type` key; no key is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "the address-family registry lookup with no shorthand expansion" | agrees | No family key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | No former spelling is recognised |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | No view is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "It is a warning and never a refusal: the configuration keeps the name" | agrees | Phase 1's name rules stand; none is added for command words |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "is an IP form and only an IP form, as on other routers" | agrees | No selector changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "is pre-processing: it narrows the command's own data, in the daemon or the plugin" | agrees | The two `limit` keys of the command work as they do |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "The BGP peers are their own subject" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "answers the peer rows themselves, a list, not the overview record" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "answers the BGP summary as the summary command of the other NOSes does" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "an administratively disabled peer reads" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "A transition row of" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/networkinstance` | "Every operational JSON key and every displayed CLI table heading is plain English" | agrees | The new key is `interfaces` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "you index them by peer name not peer peer" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "we also want to be able to filter per the destination ip" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "selects peers in remote AS 65001" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "selects a configured name only. A remote address, list or address pattern belongs to" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "A named commit holds announcements through its own action" | agrees | No BGP commit command changes |
| `docs/architecture/cli/command-completion.md` | Design decisions | `internal/component/config` | "completes its value from that declaration" | agrees | Port and instance names complete from their reference types |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/plugins/networkinstance` | "The token-position rule for operational commands stays unchanged" | agrees | No command path changes |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/plugins/networkinstance` | "The BGP Egress Peer Engineering and link-state exporter configuration paths are" | agrees | No BGP configuration path changes |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/plugins/policyroute` | "a list fed by DNS names becomes a member source of" | agrees | No address group changes |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/plugins/policyroute` | "Move the bounded change log for sourced address groups" | agrees | No address group changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "it keeps the line intact and places an inline" | agrees | No implied display changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "Everything on the bus is a participant named by its configuration path" | agrees | No participant is added |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "replaces the destinations its messages have by registration; it never adds to them" | agrees | No bus filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "limits who may address a participant" | agrees | No bus filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "A send and a receive allow-list of message names" | agrees | The two new event names are declared like the old ones, so an allow-list can name them |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "compile into one filter per participant" | agrees | No bus filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "The bus does not arbitrate between participants" | agrees | No arbitration is added |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "One display shows every registered default beside what the operator wrote" | agrees | No implied display changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "Keep allowing plaintext gNMI on loopback" | agrees | No listener changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No distribution switch is added |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "goes to a destination peer on the direct rail, outside the RIB's election" | agrees | No BGP rail changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "The dissemination role graph is compiled once per input generation" | agrees | No dissemination changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "commits its recorded changes (delta against its starting configuration)" | agrees | No config session changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/networkinstance` | "The short form at the edge of the tree is a screen display only" | agrees | No config printing changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/networkinstance` | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | No config printing changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/networkinstance` | "A validation hint whose line is the line that opens a context" | agrees | No editor changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/networkinstance` | "A deactivated list entry never shares its key with another entry of the same list" | agrees | `cross-connect` is an ordinary keyed list |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/networkinstance` | "refuses a config name the folder's store holds as a stored config" | agrees | No editor changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/networkinstance` | "The password of a configured peer is always bound to the peer's own address" | agrees | The MD5 key keeps its peer address when a socket is bound to an instance device |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "we should use/store the hash of the yang we pre-compiled" | agrees | The changed YANG is regenerated through the existing cache |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated file is tracked |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "The interactive CLI and config editor follow shell key conventions" | agrees | No editor changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bfd` | "The settings a client gives feature X" | agrees | No client setting is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bfd` | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | Only the type of one BFD leaf changes, not its place |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bfd` | "Standardize all BFD clients on the BGP form" | agrees | No client's form changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | No editor session changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "The adoption offer is by identity (account and origin)" | agrees | No editor session changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Adopting requires the" | agrees | No editor session changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | No editor session changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "The config editor's session verbs are verb first" | agrees | No editor session changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/core/sourceaccess` | "The allow and deny source lists of a service are checked by the service itself" | agrees | No service list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/core/sourceaccess` | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | WireGuard's outer socket stays in the default instance, so its lists work as today |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "is Ze's one named list of addresses and prefixes" | agrees | No address list is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "a deny, drop or reject rule that names an empty address group is refused at commit" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "may stand alone in any address list and means nobody" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "A deny, drop or reject rule whose own address list is the literal" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "is superseded where it refuses a blocking rule naming a group that holds" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Every named definition a config references by" | agrees | An instance a BFD session names must exist, by the reference type of Phase 1 |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "An address group names each source of its members by the form of its entries" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "A list may name a defined empty group alongside other members" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "A nonempty group with no address of the table" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/core/sourceaccess` | "The longest matching prefix wins across service" | agrees | No service list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/core/sourceaccess` | "Equal-length matches on both service lists deny access" | agrees | No service list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/core/sourceaccess` | "A management access change that would lock out the committing session requires a confirmed commit" | agrees | Moving the session's own interface is one more such change (AC-21) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Protect the entire" | agrees | No start pruning changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/ike` | "Investigate chained set lookups and XFRM marks before setting any expansion limit" | agrees | No IPsec policy changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "An address group has at most one membership source among" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "accepts HTTP and HTTPS without a scheme warning" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "Use the group-level" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "Empty or unavailable source data must never yield a universal match" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "The 2026-12-12 row above is narrowed under the Linux" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "so BGP prefix-lists and service ACLs never encounter pairs" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "The two 2026-12-18 rows above are superseded where they add" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "When the same YANG structure or type is needed in two places" | agrees | A cross-connect port uses the unit grouping of the other kinds, and BFD imports the instance-name type |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/policyroute` | "for the fixed MSS in firewall and policy routing rules" | agrees | No such leaf changes, and the guard leaves the MSS alone |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "No default: refuse to start Looking Glass unless auth-mode" | agrees | No looking-glass changes |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "Login form + session cookie (matching the web UI)" | agrees | No looking-glass changes |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "Gate the JSON API under the same per-user authentication as HTML pages" | agrees | No looking-glass changes |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "Enforce each authenticated user's RBAC profile against the underlying show commands" | agrees | `show network instance` keeps its authorization |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "is sent to the login page and returned to the page it asked for after login" | agrees | No web changes |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "The shared-secret authentication mode, and the leaf that holds its value" | agrees | No authentication changes |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | No looking-glass changes |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | No looking-glass changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | No listener changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "The web and looking glass use the shared" | agrees | No listener changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "A certificate that cannot be presented never stops ze from starting" | agrees | No listener changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "answers on every listener the operator configures, HTTP or HTTPS, and the people calling it choose which to use" | agrees | No listener changes |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/config` | "installs it on the running listener at that reload" | agrees | No fleet changes |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/config` | "Allow first provisioning and later edits from the device" | agrees | No fleet changes |
| `docs/architecture/fleet-alarms.md` | Design decisions | `internal/component/config` | "For a declared device that has never connected" | agrees | No fleet changes |
| `docs/architecture/meta/role.md` | Design decisions | `internal/component/bgp/config` | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet edge" | agrees | No BGP role changes |
| `docs/architecture/resolve.md` | Design decisions | `internal/component/config` | "Ze itself never reads or uses" | agrees | No resolver changes |
| `docs/features/dns-resolver.md` | Design decisions | `internal/component/config` | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | No resolver changes |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "`ze init` claims every discovered device by default, including the ones another program owns. `ze init --confirm` asks about each discovered device and writes only the ones the operator confirms" | agrees | `ze init` does not change: a VRF device it finds is claimed, as an Ethernet entry, as today |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "takes only an explicit answer:" | agrees | The answers are unchanged |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "interface/IP migration are declarative through configuration editing" | agrees | A member moves by a config edit |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/core/network` | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support" | agrees | No BGP reaction changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/core/network` | "Interface and neighbor change re-advertisement runs the first flip immediately" | agrees | An interface that leaves the default instance is such a change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/core/network` | "The unit of an interface or neighbor change re-advertisement is the candidate family toward the peer whose answer changed" | agrees | No BGP reaction changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/core/network` | "A peer's link scope is published by the watch fan-out, the configuration reload and the establishment" | agrees | The same reader gives the addresses; it leaves out members |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `internal/plugins/iface/netlink` | "D-1, a VPP API loss with the process alive, is resolved by the VPP lifecycle rules" | agrees | No subscriber session changes |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `internal/plugins/iface/netlink` | "When Ze adopts the VPP, retained owners are read back by exact identity" | agrees | No subscriber session changes |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `internal/plugins/iface/netlink` | "Adoption happens only inside the single VPP loss timer: a reconnect to the same pidfd-proven process whose full readback matches (option C) keeps the sessions" | agrees | No subscriber session changes |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `internal/plugins/iface/netlink` | "D-1 (a VPP API loss with the process alive) resolves on the VPP lifecycle's two recovery forms" | agrees | No subscriber session changes |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `internal/component/bgp/plugins/rib` | "Record the exact count, latest reason and time for each peer and route refusal class" | agrees | No BGP refusal accounting changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/policyroute` | "Static policy groups hold values without per-entry expiry" | agrees | No group changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/policyroute` | "All firewall tables referencing a dynamic policy group share its learned addresses" | agrees | No group changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/policyroute` | "Refresh the shared expiry of a learned address on each successful insertion" | agrees | No group changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/policyroute` | "The 2026-12-13 cross-table row above is narrowed" | agrees | No group changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/policyroute` | "Preserve learned" | agrees | No group changes |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | `internal/component/ike` | "runs inside the daemon only, for now" | agrees | IKE stays in the daemon and in the default instance |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `internal/component/config` | "is a dependent gate of" | agrees | No gate changes |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `internal/component/config` | "Every shipped optional feature is default-on and compile-out-able" | agrees | A feature that is compiled out registers no interface use, so the check names only what is in the build |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "Configuration restore uses the active saved filter records in an existing backup" | agrees | No storage changes |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "During a live configuration restore, stage the selected configuration with its filter inputs" | agrees | No storage changes |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "Keep the BGP graceful-restart marker beside the database" | agrees | No storage changes |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/ike` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | No interop scenario is added |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/config` | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal" | agrees | No interop scenario changes |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/ike` | "Repair the scoped VPN helper startup race in spec #4" | agrees | No interop scenario changes |
| `docs/architecture/config/system-update.md` | Design decisions | `internal/component/config` | "A Ze release is named YY.WW.DR" | agrees | No release naming changes |
| `docs/architecture/config/system-update.md` | Design decisions | `internal/component/config` | "R in YY.WW.DR is the build's number within its UTC day" | agrees | No release naming changes |
| `docs/architecture/appliance/self-update.md` | Design decisions | `internal/component/config` | "The automatic update is for Linux only" | agrees | No update changes |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/config` | "use symmetric `short-lived` and `long-lived` containers inside `graceful-restart`" | agrees | No Graceful Restart changes |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/plugins/rib` | "Preserve LLGR_STALE on every further advertisement of a route" | agrees | No BGP advertisement changes |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/plugins/rib` | "the Section 4.6 NO_EXPORT the GR egress filter adds is not dropped by the Suppress" | agrees | No BGP advertisement changes |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp/plugins/rib` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in" | agrees | No UPDATE building changes |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp/plugins/rib` | "is a same-session write that carries the stored sent receipt and no replay marker" | agrees | No BGP replay changes |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `network { instance <name> { table <1000..1999>; interface [ <unit> ... ]; } }`, at a commit, a reload or a start, in the form Phase 1 defines.
- `interface { cross-connect <name> { port <a> { ... } port <b> { ... } } }`.

### Transformation Path
1. **Checks.** Phase 1's checks run first: name, table, unknown interface, one instance for each unit. New checks follow.
   - The data plane is the kernel, and the build is for Linux.
   - No feature of the default instance uses a member. Each feature registers in `internal/core/networkinstance` the uses that are refused on a member. A use has the schema paths it covers, a kind (interface name, name pattern or local address), and a reader that lists the values in a config with the path of each. The `network-instance` validator compares them with the members and refuses the first match. A feature that is not in the build registers nothing. A use that is accepted on a member needs no code: it stands, with its reason, on the list of `TestInterfaceUsesCoverSchemaLeaves` (R-4).
   - No configured local or listen address is one that only members hold. The validator takes the listen addresses from `CollectListeners`, and the others from the registered uses. An address that an interface of the default instance also holds is accepted, and a wildcard is accepted. An address with a zone, such as `fe80::1%eth0`, is judged by the interface the zone names.
   - A member is not a port of a bridge or a bond, because a device has one master. An unnumbered interface and the interface it borrows from are in one instance. So are a unit with a delegated prefix and the PPPoE client that prefix comes from.
   - On every router, no operator rule has a priority of 1000 to 1019 or 30000. With an instance, every operator rule has a priority of 1020 or more, and policy routing needs 900 rules or fewer.
   - `sysctl` does not open one of the three socket values.
2. **Lockout.** A plain commit is refused when it newly puts in an instance the interface through which the committing session is reached. The check asks the kernel for the route to the session's address, and compares its device with the new members; a link-local address names its device itself. An address that is missing or a lookup that fails refuses too. `commit confirmed` is accepted. A surface that cannot confirm, such as an API, is told to make the change with `commit confirmed` from an SSH or web session, as the guard says today. The guard knows the address of the far end only, so a session that arrives on another interface than its answers leave by is judged by the second.
3. **Apply, in the interface component.** The first instance of a router runs all of these steps. A later one runs steps b to e.
   - a. Ask for the three socket values. Add the local rule at 1001 for IPv4 and IPv6. The rule at 0 stays.
   - b. Create the instance device with its table, and mark it as Ze's. The kernel adds the l3mdev rule at 1000 with the first device of a namespace. Ze then lists the IPv4 and IPv6 rules, and adds the rule itself where one lacks it. The multicast rules the kernel may add beside them are left alone: Ze routes no multicast in an instance.
   - c. Write the unreachable default route of the table, IPv4 and IPv6, at metric 4278198272. Set the device up.
   - d. Release each interface that leaves an instance, then add the new members. An interface that moves to another instance, or whose device is made again, is set down first, so it never runs in the default instance. One that leaves for the default instance is not set down by Ze, so the VLAN units over it stay up as far as the kernel lets them (R-1).
   - e. The address step adds the configured addresses, IPv6 included. Then the interface component writes again the default routes it holds, in their new table.

   Steps a to d are one function of the interface component, and running it twice changes nothing. The plan of a commit runs it before any address is added (below). The apply pass runs it again before its address step, for the interfaces that pass creates itself: VLAN units, tunnels and WireGuard. A start runs it at the same place. The pass over owned devices runs later, after interfaces are up: it only checks and repairs, for a reconcile outside a commit.

   **The plan of a commit.** Ze applies a commit as ordered operations, and BGP stops and starts by the addresses those operations remove. So a change of instance is planned as a move of each address:
   - *Who plans.* The interface component plans today when `interface` changed. Its registration now also names the `network` root, so the planner asks it when only `network` changed, and gives it both sides of that root. `network` is a root this component reads (`ConfigReads`) and does not own, so a commit that changes both roots passes `checkOperationRootCoverage`, which counts owned roots only. Other owners are asked as today.
   - *Moved addresses.* For each configured address an interface keeps while its instance, or the table of its instance, changes, the plan has a removal before the move and an addition after it. In the default instance these are today's `remove-address` and `add-address`. In an instance they are two new operations, `remove-instance-address` and `add-instance-address`.
   - *Disturbed addresses.* An operation inside an instance names no address it produces, so a change of `red` stops nobody in the default instance. The one exception is the removal of an address that goes back to the default instance: it names the address, so that a BGP peer with an automatic source chooses again. Joining is a `remove-address`, which names it as today.
   - *Order.* The new operation `place-interfaces` runs steps a to d. It runs after every removal of an address and every `add-interface`, and before every addition of an address and `configure-interfaces`. So the order of a commit is: BGP peers stop, addresses go, interfaces take their place, addresses return, BGP peers start. An interface made in the same commit joins before it has an address.
   - *Settlement.* `add-address` waits for `addr-added` as today. `add-instance-address` waits for `instance-addr-added`, by the same rule with the same 5 seconds.
   - *Undo.* Each of the three operations has its own journal, as the existing ones do, and a rollback runs them in reverse.

   A start has no plan. After a restart an interface can hold its addresses before it joins. Nothing listens then: the interface component applies its config before the plugins that bind start.
4. **Address events.** `addr-added` and `addr-removed` speak for the default instance. A new pair, `instance-addr-added` and `instance-addr-removed`, carries the table and the same fields. The netlink monitor is the one writer of both. While an instance exists it reads the master of the device for each address message, and remembers the table it announced each address in. A removal goes out under that table. When a link message shows another master, the monitor announces each address it still holds for that device as removed from the old table and added to the new one: the kernel says nothing itself. That covers a change outside a commit and an address the kernel learned. The address watch that BGP uses also signals when the master of a device changes, so BGP reads the prefixes again. The connected plugin reads both pairs, and inserts each prefix in the Loc-RIB of its table.
5. **Rules of the other owners.** In the same commit, `fib-kernel`, `policy-routes` and `routing-table` read the `network` section and move to the layout below.
6. **End of the commit.** Once every participant has applied, or has rolled back, the interface component deletes the rules that the running config does not want: the local rule at 0 with an instance; the local rule at 1001 and the l3mdev rule at 1000 without one. Until then both local rules exist, so no rule of another owner can take a packet meant for the router, in either layout. The signal is the completion of the whole reload (`OnConfigComplete`), accepted or not. At a start there is no reload, and the signal is that all plugins are ready. A rule that cannot be deleted is reported under `doctor-instance-rules`, and the next apply tries again.

**The rules with at least one instance:**

| Priority | Rule | Owner | Without an instance |
|----------|------|-------|---------------------|
| 100 to 999 | Policy routing, at most 900 rules. It never marks a packet for an address of the router | `policy-routes` | From 100, no upper bound. The same guard, which changes nothing there because the local rule comes first |
| 1000 | l3mdev: the table of the packet's instance | the kernel adds the first; the interface component adds and deletes it after that | Absent, unless a VRF device that is not Ze's exists |
| 1001 | Local table | the interface component | At 0 |
| 1010, 1011 | MPLS selector and guard | `fib-kernel` | At 1 and 2 |
| 1020 to 32765, not 30000 | Operator rules | `routing-table` | 1 to 32765, not 1000 to 1019 and not 30000 |
| 30000 | IPsec source guard | the IKE engine | The same |
| 32766 | Main table | the kernel | The same |

**The policy routing guard is always present.** It is an address-type match on each marking rule, so a packet for the router is never marked. Because it is there before the first instance, no packet is lost when the local rule moves. A marking rule that also sets the TCP MSS sets it in a rule of its own, without the guard, so the MSS of such a packet stays as it is today.

**The last instance goes.** The interface component adds the local rule at 0, marked as the kernel's own so that every check accepts it. It releases the members and deletes the device. The other owners move back. At the end of the commit the rules at 1001 and 1000 go. The rule at 1000 stays while a VRF device that is not Ze's exists, because that device needs it. The kernel adds the rule only once for a namespace, so for the next instance step b adds it.

**The MPLS rules move, and a guard is always there.** `fib-kernel` holds its lock. Towards the new layout it adds the guard at 1011 and deletes the one at 2, then moves the selectors one table at a time, each deleted at 1 before it is added at 1010. Back to the old layout it moves the selectors first, then adds the guard at 2 and deletes the one at 1011. While the selector of a table moves, a packet marked for that table is answered unreachable. It is never sent by the ordinary table. The conflict check accepts two more rules: l3mdev at 1000, whoever added it, and local at 0 or 1001.

**A member that moves** from `red` to `blue` leaves `red` and joins `blue` in one commit. It is set down before its release, and up again once it is in `blue`. Its addresses stay in the config, and its connected routes follow it.

**A table that changes** means a new device: the kernel cannot change the table of one. The members are set down and released, the device is deleted and made again, and the members join it.

**A PPPoE client** as a member has a new device on each session. The session's bring-up puts the device in the instance before it sets the device up and writes its addresses. If that fails, the session ends with the reason: an uplink never runs in the wrong instance.

**Crash, restart and foreign devices:**

| What Ze finds at an apply | What it does |
|---------------------------|--------------|
| A VRF device with an instance's name, Ze's mark and the right table | Keeps it, and compares members, routes and rules |
| The same, with another table | Makes it again |
| A VRF device with the name, the right table and no alias at all | Takes it and marks it. A crash between the creation and the mark leaves this, as for a macvlan today |
| Any other device with the name | Refuses the apply and says which device holds the name. It never deletes the device |
| A VRF device with Ze's mark and no instance | Deletes it, once its members are released |
| A VRF device with no alias, and no instance of its name | Leaves it: nothing says that Ze made it. A crash between the creation and the mark, followed by a start without the instance, is the one way Ze leaves such a device, and it has no member |
| Local rule at 1001 and no instance in the config | Restores the rule at 0, then deletes the ones at 1001 and 1000 as for the last instance |

When Ze stops, the devices, rules and members stay, so traffic continues, as for the other interfaces of Ze.

**A failed apply** is undone by the journal of the interface component: each step above has its exact reverse. The undo leaves both local rules in place, and step 6 deletes the one the restored config does not want, once the other owners have moved back too.

**Sockets.** The new package `internal/core/vrfnet` holds one function that binds a socket to an instance device, and the `Listen` and `Dial` that use it for the services and clients of Phase 4. `RealDialer` and `RealListenerFactory` gain the name of an instance device, and call that function in the callback that sets MD5 and TTL, before bind or connect. For the default instance the name is empty and nothing is bound. A missing device is an error, never a socket in the default instance. This phase adds no user of it but its tests; BFD keeps its own binding.

**BFD.** The instance device has the instance's name, so BFD's binding, its membership and its metric label are right as they are. Two checks are new: `vrf` must name a configured instance, and a session of the default instance must not name a member. A device that is made again leaves a bound socket on the old one, so the BFD plugin opens the loops of that instance again when the device returns.

**SRv6.** Ze's kernel looks up an encapsulated packet with no input device, so the instance has no part in it. A kernel without Ze's patch 0014 uses the input device, and would look for the SID in the instance's table, where it is not. No configuration of this phase puts an SRv6 route in an instance; a plugin can, over the route contract. `fib-kernel` does not install such a route on a kernel whose probe does not answer that the patch is present. It reports the route as failed, with a doctor code of its own.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config to the owners | The `network` section reaches `interface`, `fib-kernel`, `policy-routes` and `routing-table` beside their own | No |
| Interface component to kernel | Netlink: device, master, routes, rules, through the backend | No |
| Planner to the interface component | The `network` root in the decompose request, and the operations it returns | No |
| Interface component to BGP | The disturbed addresses of the plan | No |
| Netlink monitor to the connected plugin | The new address events, over the event bus | No |
| Connected plugin to the Loc-RIB | Phase 2's table on each path | No |

### Changed-Wire Census

**Search evidence:** searched `internal/`, `cmd/`, `pkg/` and `test/` for `EventAddrAdded`, `AddrPayload`, `addr-added`, `InterfaceAddrs`, `ConnectedPrefixes`, `InterfacePrefixes`, `RuleAdd`, `RuleDel`, `RuleList`, `MasterIndex`, `LinkSetMaster`, `AddRoute(`, `RemoveRoute(`, `ListKernelRoutes`, `RouteLookup`, `AddressIsLocal`, `SO_BINDTODEVICE`, `table-id`, `DecomposeRequest`, `DisturbedAddresses`, `iface-add-address-settles`, `address-replay-request`, `net.Interfaces()` and `InterfaceByName(`, and every config schema under `internal/` for leaves and lists that name an interface, a device, or a source, local or listen address. Positive control: `internal/plugins/iface/netlink/monitor_linux.go` writes `addr-added` and `internal/plugins/connected/eventbus.go` reads it, and both were found.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `addr-added`, `addr-removed` | writer | `internal/plugins/iface/netlink/monitor_linux.go`, its start dump included | Sends every address of the host | Change: sends an address of a member under the new names instead |
| `addr-added`, `addr-removed` | reader | `internal/component/config/transaction/executor.go`, by the rule `iface-add-address-settles-addr-added` of `internal/component/iface/operation.go` | An `add-address` waits 5 seconds for `addr-added`, then fails the commit | Preserved for the default instance; `add-instance-address` has a rule of its own on `instance-addr-added` |
| Operations of the interface component | writer | `internal/component/iface/operation.go` | `add-interface`, `remove-interface`, `add-address`, `remove-address`, `configure-interfaces` | Change: gains `place-interfaces`, `add-instance-address` and `remove-instance-address`, for its own callback only |
| Operations of the interface component | reader | `OnConfigOperationApply` and its rollback in `internal/component/iface/register.go`; the order rules in `operation.go` | Apply by type, and refuse an unknown one | Change: apply and undo the three, and order them |
| Decompose request | writer | `internal/component/plugin/server/reload_tx.go` (`decomposeRoots`) | One root, both sides, the diff and the disturbed addresses | Change: also the further roots a registration names |
| Decompose request | reader | `decomposeIfaceOperations`, `decomposeBGPOperations`, and an external decomposer through `internal/component/plugin/server/config_tx_bridge.go` | They read their own root | Change for the interface component only. Nothing is added to the message an external plugin gets |
| Disturbed addresses | writer | `internal/component/config/transaction/operation.go` (`DisturbedAddresses`) | From operations that destroy an address | Preserved: the moved addresses are such operations |
| Disturbed addresses | reader | `internal/component/bgp/plugin/operation.go` | Stops and starts the peers bound to them | Preserved |
| Kernel address watch | writer | `internal/plugins/iface/netlink/address_watch_linux.go` | Signals on address messages | Change: also signals when the master of a device changes |
| Kernel address watch | reader | The BGP reactor, `internal/component/bgp/reactor/reactor_address_watch.go` | Reads the prefixes again; stops and starts listeners | Preserved: the prefixes it reads leave out members |
| `addr-added`, `addr-removed` | writer | `internal/plugins/iface/vpp/ifacevpp.go` | Sends VPP addresses | Preserved: VPP refuses instances |
| `addr-added`, `addr-removed` | reader | `internal/plugins/connected/eventbus.go` | Takes the address as the main table's | Preserved: the meaning is kept |
| `addr-added`, `addr-removed` | reader | `internal/component/ike/engine/dynamic_wan.go` | Takes the address as the default instance's | Preserved: the meaning is kept |
| `addr-added`, `addr-removed` | reader | `internal/component/iface/unnumbered_donor.go` | Reads the addresses of a donor interface | Change: reads both pairs, because a donor inside an instance still lends its address there |
| `addr-added`, `addr-removed` | reader | `internal/plugins/ospf/transport/transport.go` | Wakes the interfaces OSPF runs on | Preserved: OSPF is refused on a member |
| `addr-added`, `addr-removed` | reader | Third-party plugins that subscribe | They take the address as the router's | Preserved: they never see a member's address under this name |
| `instance-addr-added`, `instance-addr-removed` | writer | `internal/plugins/iface/netlink/monitor_linux.go` alone, its answer to `address-replay-request` included | New | Declared beside the old names in `internal/core/iface/events` |
| `instance-addr-added`, `instance-addr-removed` | reader | `internal/component/config/transaction/executor.go`, by the new settlement rule | New | An `add-instance-address` waits 5 seconds for `instance-addr-added` |
| `instance-addr-added`, `instance-addr-removed` | reader | `internal/plugins/connected/eventbus.go` and `internal/component/iface/unnumbered_donor.go` | New | The connected plugin keeps its prefixes by table and prefix, and withdraws from the table it inserted in |
| Rows of `show network instance` | writer | `internal/plugins/networkinstance/cmd_show.go` | Name, table id, state | Change: gains `interfaces`; `state` is `active`, or `failed` when the device is missing |
| Rows of `show network instance` | reader | The CLI, REST, gRPC, gNMI and MCP, by the declared answer shape | They render the declared columns | Change: the shape declares one more column |
| Rows of `show rib connected` | writer | `internal/plugins/connected/show_rib_provider.go` | `table` is `default` | Change: the instance's name, with `table-id`, as Phase 2 defines both |
| Rows of `show rib connected` | reader | `internal/component/sysrib` (`show rib`) | Merges the rows of a provider | Preserved: Phase 2 reads both keys |

### Integration Points
- `applyConfigPass` in `internal/component/iface` - two new steps, for devices and members, before addresses and before interfaces go up.
- `decomposeIfaceOperations` and `OnConfigOperationApply` of the interface component - the plan of a change of instance, and its three operations.
- `RegisterOperationDecomposer` in `internal/component/config/transaction` and `decomposeRoots` in `internal/component/plugin/server` - the further roots a decomposer plans from.
- `reconcileOwnedDevices` - one more owned kind, to check, repair and remove.
- `OnConfigComplete` of the interface component, which exists - deletes the rules the running config does not want.
- The backend of the interface component - an optional capability, found as the bond drain one is: create and check an instance device, set and clear a member, and add, remove and list a route in a named table. Only the netlink backend offers it. `AddRoute`, `RemoveRoute` and `ListRoutes` keep their form and mean the main table, so DHCP, VPP and L2TP sessions do not change.
- `mplsContextState` in `internal/plugins/fib/kernel` - the layout in use, under its lock.
- `CheckCommitLockout` - the registered check.

### Everyone who meets what this design adds or moves

| Thing | Who meets it today | What each does after this work |
|-------|--------------------|--------------------------------|
| Local rule | `ensureMPLSSelector` lets it pass at 0 | Passes it at 0 and at 1001 |
| Local rule | IPsec source guard at 30000, operator rules | Nothing: they stay behind it |
| l3mdev rule | `ensureMPLSSelector` and the guard check list rules through a library that hides it | Read it through the listing of `internal/core/iprule`, and pass it at 1000 |
| l3mdev rule | `policy-routes` and `routing-table` recognise their own rules by mark and shape | Nothing: neither matches it |
| MPLS rules at 1 and 2, or 1010 and 1011 | The start of `fib-kernel`, after a crash in either layout | Moves its own rules of the other layout, found by mark, mask and protocol, in the order of a transition |
| Policy routing priorities | `policy-routes` adds, removes and recognises them | The same numbers; the check counts them |
| Operator rules | `show routing rule`, the reconciler, the doctor check of a failed delete | Unchanged; the check applies the floor |
| Instance device | `reconcileOwnedDevices` | Creates, repairs, adopts and removes it |
| Instance device | Discovery, used by `ze init` | Unchanged: `ze init` claims every device, and writes a VRF device as an Ethernet entry, as today |
| Instance device | `show interface`, interface metrics, SNMP and flow export | Listed with type `vrf`. The type joins the known types and the type filter, so `\| limit type vrf` works. Discovery reads neither |
| Instance device | Bridge and bond code that reads the master of a port | Compares it with its own device only, and is unchanged. The release step releases a member from an instance device of Ze only |
| Master of a member | BFD `vrfMembership` | Right as it is |
| Unreachable default routes | The sweep, drift check and monitor of `fib-kernel` | They carry the interface component's protocol number, so none of the three takes them |
| Unreachable default routes | Kernel route import into the Loc-RIB | Skips them: they are Ze's. A test holds it, because an import would offer a default route |
| Unreachable default routes | A default route of the instance, at any usual metric | Wins: the metric is near the highest there is |
| Members' prefixes | `network.InterfacePrefixes` and `ConnectedPrefixes`, read by BGP next-hop and link scope, and by `isis` | They leave out members, by reading each device's master |
| Members' prefixes | Direct readers of the host's addresses in `internal/component/ike/engine`, `internal/component/bgp/plugins/rib`, `internal/plugins/ldp`, `internal/plugins/rsvpte`, `internal/plugins/ospf`, `internal/plugins/flowexport`, `internal/plugins/container` and `internal/core/selfcert` | Move to `network.InterfacePrefixes`, so one function knows members |
| Operations of a commit | The planner, its graph and executor, and the plan summary of a commit | They order and run operations by what each declares; none lists the types |
| Members' prefixes | Redistribution of connected routes | Only the default instance's are sent, until Phase 6 |
| Learned default routes | The DHCP handlers for link loss and return | Always the main table: DHCP is refused on a member |
| Learned default routes | The router-advertisement handlers: router found, router lost, link down, link up, metric change, the cleanup of stale routes, and the return to the kernel's own handling | Take the table of the unit now. A change of membership removes the route from the old table first |
| Learned default routes | The PPPoE client | Takes the client's table |
| Learned default routes | L2TP sessions | Unchanged: always the main table. A session is no configured interface, so no instance lists one |
| `show ip route` commands, the support bundle, the web route page | `ListKernelRoutes` | The main table, as today. Known Limitations names the owner of the rest |
| DDoS detection, `show mtu`, route lookup | `AddressIsLocal`, `RouteLookup` | The default instance, as today. The same limitation |
| ESP fast path of IPsec | Relies on Ze's own rules never selecting ESP by protocol | Still true. The two pages that say the local rule never moves change |
| Table names | `\| limit table` of `show rib` | Resolves instance names, as Phase 2 foresaw. An operator table with an instance's name is refused |

### Every reader of an interface, an address or an address event

*Refused* means a config in which it names a member is refused (AC-17). *Changed* means its code learns about members. *Kept* means it stays as it is, for the reason given.

| Reader | Verdict | Why, or what changes |
|--------|---------|----------------------|
| Firewall rules, `input-interface` and `output-interface`, patterns and `policy interface-group` included; flowtable `device`; `firewall irr interface` | Refused | The input hook sees the instance device. Phase 7 owns rules on members |
| `routing rule input-interface` | Refused | The rule sees the instance device, whose name is accepted |
| VRRP; OSPF and its version for IPv6; IS-IS; LDP; RSVP-TE interfaces | Refused | They run in the default instance until Phase 4 |
| Static routes, by next-hop interface or local delivery interface | Refused | The route would be in main. Phase 4 |
| DHCP client and server, image server and TFTP server `listen-interface` | Refused | Their sockets and routes are the default instance's |
| `dns-source received-interface`, in each of its six places: `system`, the DNS servers of a router advertisement, the IPv4 and the IPv6 pool of L2TP, the DHCP server and the DNS resolver | Refused | It names an interface Ze learned DNS servers on. What Ze learns on a member is not given to the default instance, so the leaf would name nothing |
| IPsec interface, `local-address` and `vti bind`; XFRM `dev`; the underlay interface or local address of a tunnel | Refused | The outer packets are the default instance's. `vti bind` names the XFRM interface of a peer, and the umbrella refuses IPsec on a member |
| PPPoE access server interface | Refused | Its sessions and their routes are in main |
| BGP healthcheck `ip-setup interface` | Refused | It adds a service address that BGP then announces from the default instance |
| BFD sessions of the default instance, by interface or `local`; `bfd interface` of a BGP peer | Refused | The session would look in main. `vrf red` is the way to name a member |
| An unnumbered interface and its donor in two instances | Refused | The borrowed address is not in the other table |
| `ipv6 delegated-prefix source`, which names a PPPoE client, on a unit of another instance | Refused | The prefix is routed to the client's instance, so no answer reaches the unit |
| The zone of an address, such as `fe80::1%eth0` in `local ip` or `remote ip` of a BGP peer | Refused when the zone names a member | The session is the default instance's |
| BGP `local ip`, link-local addresses and `next-hop` of an aggregate; LDP `transport-address`; RSVP-TE `router-id`, which its socket binds; firewall `tproxy to-address`; DHCP server `server-identifier`; `source-address` of RADIUS, TACACS+, IRR, RPKI, the BMP collectors, the flow-export collectors, the plugin hub and L2TP RADIUS; container `public-address` | Refused when only members hold the address | Nobody in the default instance could reach it or bind to it |
| Every listen address the schema marks as a listener: web, API servers, SSH, gNMI, MCP, looking glass, telemetry, BMP, L2TP, plugin hub, DNS services | Refused when only members hold the address | The same. `spec-vrf-management-listeners.md` owns listeners in an instance |
| `network.InterfacePrefixes` and `ConnectedPrefixes`: BGP next-hop and link scope, IS-IS | Changed | Leave out members |
| Direct readers of host addresses: the IKE engine (`mobike.go`, `spd_forward_bypass.go`, `dynamic_wan.go`), BGP aggregates, LDP `local.go`, the BGP address watch | Changed | Read the function above, or signal on a new master |
| RSVP-TE `LocalAddresses`, which lists every host address | Changed | Leaves out members, so a message for a member's address is not taken as its own |
| OSPF default router ID, sFlow agent address advice, names in the self-signed certificate, the container network overlap check | Changed | Leave out members |
| `interface dhcp-auto`, which takes the first Ethernet device it finds and names none | Changed | Leaves out members, as a DHCP client on one is refused |
| Netlink monitor, connected plugin, unnumbered donor | Changed | See the census |
| Router-advertisement handlers and the PPPoE client | Changed | Take the table of the unit. DNS servers learned on a member are not given to the resolver of the default instance |
| IKE dynamic WAN, OSPF transport, third-party subscribers of `addr-added` | Kept | The event keeps its meaning |
| `add-address` settlement | Kept | A member's address has its own operation and rule |
| BGP peers with an automatic source | Kept | The plan of the commit stops and starts them |
| Policy routing by interface | Kept | The prerouting hook sees the member first |
| Traffic control, traffic mirror, flow export sampling, traffic usage, packet capture, PPPoE client `source-interface`, bridge and bond ports, router-advertisement sender, interrupt affinity and hardware settings | Kept | They act on frames or on the device, below the instance |
| VRRP `track interface` | Kept | It reads the link state only |
| Route policy match on an outgoing interface | Kept | It selects routes of the default instance. No route there leaves by a member, so it matches none |
| CoPP, MPLS input setting, `fib-kernel` and RSVP-TE on link up and down, BFD link membership, BGP zone names, NTP on a DHCP lease | Kept | They read a name or a link state, or an event that a member does not send |
| Discovery, show commands, web pages, health, metrics, rate and fleet samples, support bundle, probes | Kept | They report the interfaces of the host. A member is one |
| `show mtu`, DDoS check for local addresses, route lookup | Kept | They answer for the default instance (Known Limitations) |
| L2TP sessions, `ze init`, provisioning and installer programs, test programs | Kept | No instance can name a session; the others run before or beside a configured router |
| VPP address events and interface readers | Kept | VPP refuses an instance |

**How the list of leaves was derived.** Four searches over the YANG of the source tree give every candidate, and each was then compared with the table above. The type searches name every typedef and grouping that holds such a value, and the third search gives the users of a grouping, in other modules too. `TestInterfaceUsesCoverSchemaLeaves` repeats the comparison on the compiled schema, where groupings and typedefs are resolved. Each search is `git grep -nE '<pattern>'` and ends with the same paths, which leave out test schemas and command schemas: `-- '*.yang' ':!*testdata*' ':!internal/test' ':!*-api.yang' ':!*-cmd.yang' ':!internal/core/ipc' ':!internal/exabgp'`.

1. By name: `^[[:space:]]*(leaf|leaf-list|list|container) ([a-z0-9-]*-)?(interface|interfaces|dev|device|devices|unnumbered|iface|ifname|nic|bind|donor|underlay|uplink|parent|port|ports|member|members|wan|lan|oif|iif|physical|veth|peer|master|bridge|local|source|listen|listener|public|transport|advertise|agent|host|address|addresses|ip|server|servers|loopback|gateway|router-id|egress|ingress|outgoing|incoming|received|zone)(-[a-z0-9-]*)? *\{`
2. By type or grouping: `(configured-interface|collector-source-address|os-device-name|vrrp-track-interface|ze:listener|uses zt:listener)`
3. Groupings and their users: `^[[:space:]]*(grouping|uses|augment) `
4. By help text, with `-i`, for a leaf whose name says nothing, such as `next-hop` of an aggregate: `ze:help +"[^"]*(interface|device|nic|bind|listen|local (ip|addr)|source (ip|addr|v))`

**Leaves the searches find that are no use of a member,** each on the list of the test with its reason:
- They name a device or an address of the interface itself: `os-name`, the `peer` of a veth, the addresses of a unit, MAC addresses, the VRRP `virtual-address` and the healthcheck `ip`, whose interface is judged.
- They are the membership itself: `network instance interface`.
- They name another machine: remote, peer, server, neighbour and gateway addresses, DHCP reservations, trusted sources, DNS answers.
- They match or describe traffic or routes: source and destination of firewall and policy rules, IPsec traffic selectors, FlowSpec, EVPN, MUP and SR policy data, the hop and link prefix of RSVP-TE, `mtu reference-address`.
- They are numbers in a message, and no socket binds them: router IDs of BGP, OSPF and IS-IS, the sFlow `agent-address`, the TE `router-address`, `local-id`.
- They name hardware or an object that is no network interface: serial console, container `device`, P4 `device-id`.
- They are a word or a number, not a name: `local` for an AS number, `source` for a protocol, ports, BFD `bind-v6`, MCP `bind-remote`.
- They exist on VPP only, which refuses an instance: the `interface` list of `vpp`.
- They belong to a network Ze makes itself: the addresses of a container network, the `gateway` of an L2TP pool.
- The WireGuard listener has a port and no address, so it is a wildcard.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Devices go through the interface backend; connected routes go through the Loc-RIB |
| No unintended coupling (components stay isolated) | Yes | Each owner moves its own rules after the config. None calls another; the shared numbers are in a core leaf |
| No duplicated functionality (extends existing, does not recreate) | Yes | See Existing Mechanisms. One function binds a socket to an instance device, and both dial paths call it |
| Zero-copy preserved where applicable (refs, not copies) | N/A | No packet or wire path |
| Registration over hardcoding, outbound | Yes | The kind, capability, data-plane need, lockout check and interface uses all register |
| Registration over hardcoding, inbound | Yes | The validator holds no feature name: it reads the registry. The special case for `veth` in `configuredInterfaceNames` goes; each kind gives its names |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The kernel behaves as the Linux facts of 2026-12-22 in `docs/architecture/iface/management.md` say | Read in the v7.3 source, not run | The order of steps changes | `ni-enslave.ci` and the kernel integration tests run each one | unvalidated |
| A-2 | The interface component gets `OnConfigComplete` after every participant has applied or rolled back, for each reload that changes `network`, and `OnAllPluginsReady` after every rule owner has configured | The comment of `OnConfigComplete` in `pkg/plugin/sdk`, and `docs/architecture/config/transaction-protocol.md` | The old local rule would go too early, or stay | `TestLocalRuleLeavesAfterEveryApply`, and `ni-last-instance.ci` for a start | unvalidated |
| A-3 | A policy rule whose match fails lets the next rule judge the packet, so the guard changes nothing but the mark | The nftables Facts row of `docs/architecture/iface/management.md`, and `internal/plugins/policyroute/translate.go` | A packet for the router would meet another verdict | `TestPolicyGuardKeepsLaterTerms` | unvalidated |
| A-4 | A tunnel whose device is a member sends its outer packet in the default instance | The umbrella's agreed table, and the Facts row on outer packets, read for each kind and not run | AC-14 fails for that kind, which is then refused | `ni-tunnel-overlay.ci`, one case for each tunnel kind and WireGuard | unvalidated |
| A-5 | The router-advertisement sender, whose raw socket is bound to its interface, still gets solicitations on a member with `raw_l3mdev_accept` 0 | The Facts row on raw IPv6 sockets, read and not run | Hosts on a member wait for the next periodic advertisement | A case in `ni-ra-default-route.ci`: a host on a member solicits and is answered | unvalidated |
| A-6 | Distribution kernels ship `CONFIG_NET_VRF` as the module `vrf` | The option is tristate | The refusal names the wrong fix | The capability test on a distribution kernel | unvalidated |
| A-7 | A config that still holds the removed leaf `vrf` is refused on every path | The text parsers refuse an unknown field (`parser.go`, `parser_list.go` and `setparser.go` of `internal/component/config`). The section walk skips one (`validate_sections.go`), so the interface component refuses the key itself when it reads a unit | The leaf would load and do nothing, and a unit meant for an instance would run in the default one | A case in `ni-member-refusals.ci`, for a file, an API commit and a start | unvalidated |
| A-8 | A VLAN unit over an interface that changes instance stays in its own instance. When the parent joins, or leaves for the default instance, the unit keeps running and keeps its addresses. When the parent moves between instances, or its device is made again, the unit can go down and lose its IPv6 addresses, and they return | The Facts row on VLAN devices, and `restoreStaticIPv6` | The unit is down for longer, or an address does not return: Ze then runs the address step for the units over the parent too | A case in `ni-enslave.ci`: `eth0` joins and later leaves, and `eth0.200` answers on both its addresses after each commit. It does not ask whether the unit went down in between | unvalidated |
| A-9 | A plan made for a commit that changes only `network` leaves the plans of all other owners as they are | `decomposeRoots` asks per root, and only the interface component names a further root | Another owner would apply twice or not at all | `TestPlannerAsksReaderOfChangedRoot` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A commit that changes the instance of an interface interrupts its traffic: the kernel takes it down and up. The VLAN units over it stay up when it joins or leaves for the default instance. When it moves between instances, or its device is made again, they can go down with it and lose their IPv6 addresses until the existing repair writes them | Link events in the log | Only interfaces whose instance or device changes are touched, and the guide says so |
| R-2 | Both local rules exist while the first instance is added, while the last one is removed, and at each start with an instance until all plugins are ready. A packet from a member for an address the default instance also holds is then taken by the default instance | A short burst at that commit or start | The time between steps. For the first instance, the guide says to create it with an empty member list, then add the members in a second commit. At a start the rule at 0 is there from the kernel, and deleting it earlier would put operator rules before local delivery. The guide says so |
| R-3 | Another program deletes the l3mdev rule or the local rule, or Ze cannot delete the local rule at 0 | `ze doctor`, a runtime check | The next apply repairs it. Without l3mdev, traffic of an instance would leave by the main table, and with a local rule at 0 equal addresses would meet, so the check is an error |
| R-4 | A feature added later uses an interface and registers no use | It runs on a member in the default instance | `TestInterfaceUsesCoverSchemaLeaves` walks every config leaf and list by type and by name, and fails on one that is neither registered nor on its list of leaves that are no use, with a reason; the plugin pattern page names the duty |
| R-5 | A third-party plugin names a member in its own config | Ze cannot know | Stated in Known Limitations |
| R-6 | A rule written by hand with `ip rule` below 1001 now runs before local delivery | Lost packets for the router | The doctor check lists each such rule that is not Ze's |
| R-7 | An operator rule below 1000 is moved in the commit that adds the first instance. Until `routing-table` applies, the old rule can take a member's packet with its mark before l3mdev does | A short burst at that commit | The new rule is added before the old one goes, as today. The guide advises to move the rule in a commit before the one that adds the instance |
| R-8 | After the last instance went, another program creates a VRF device. The kernel does not add the l3mdev rule again, because Ze deleted it | That program's VRF does not work | Follows from the agreed table. Known Limitations and the guide give the command that adds the rule. Ze keeps the rule while such a device exists |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | On a router with an instance: local delivery, MPLS bypass or isolation. On a router without one: policy routing, by its new guard; tests hold that its verdicts are the same |
| How is it reverted? | Delete the instances and commit: the router returns to the old layout. The code reverts as commits, with no stored state |
| Who else touches this path? | `spec-dhcp-learned-routes-table-and-next-hop.md` (learned routes), `spec-vrf-2-route-tables.md` (the connected producer), the VPP child of Phase 3, and Phase 4 |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `network { instance red { table 1001; interface [ eth0.100 ]; } }` | → | Instance device, member, rules, default routes | `test/plugin/ni-enslave.ci` |
| `interface { cross-connect x { port a { } port b { } } }` | → | The kind's parser and the veth pair | `test/plugin/ni-cross-connect.ci` |
| `show network instance` | → | The row with `interfaces` | `test/plugin/ni-show-interfaces.ci` |
| A commit over SSH that moves its own interface | → | The registered lockout check | `test/plugin/ni-commit-lockout.ci` |
| A route of a third-party plugin in table 1001 with an SRv6 SID | → | The refusal in `fib-kernel` | `test/plugin/ni-srv6-kernel-refusal.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `network { instance red { table 1001; interface [ eth0.100 ]; } }` committed on Linux (AC-1 of `spec-vrf.md`) | The kernel holds an up VRF device `red` with table 1001, Ze's mark, and `eth0.100` as its member. The addresses of `eth0.100`, IPv6 included, answer from `red`. The leaf `interface ... unit ... vrf` is refused on every path: in a text as an unknown word, and in a tree no text parser built by the interface component, whose message says to list the unit in `network instance red interface` | An instance with no interface is accepted and has a device: Phase 4 can fill it later |
| AC-2 | A wrong name, table or interface; a unit in two instances; a member that is a port of a bridge or bond; a device `red` that Data Flow calls foreign: another kind, another alias, or another table with no mark (AC-2) | Each is refused with the value, the reason and the fix. The first cases are refused by `ze config validate` too. The last one is refused at the apply, which leaves the device and the running config as they were | Validation offline cannot see the kernel, so it accepts the last case |
| AC-3 | First instance committed, then the last one deleted, with an MPLS bypass, a policy route, an operator rule at 1500 and an IPsec guard running (AC-3) | The rules are those of the table in Data Flow after the first commit. After the second they are those the router had before, and an instance created after that has the rule at 1000 again. Packets for the router's addresses in the default instance arrive throughout, and no marked packet leaves by the ordinary table | The rule at 1000 stays while a VRF device that is not Ze's exists. The l3mdev rules of the multicast families, which the kernel adds when it has several multicast tables, stay: Ze neither adds nor deletes them. A marked packet can be answered unreachable while its selector moves |
| AC-4 | The same address `10.0.0.1/24` on a unit of `red`, a unit of `blue` and a unit of the default instance (AC-3) | A host on each segment reaches the router's address of its own segment, and the reply leaves by that segment | The addresses are equal on purpose; Ze refuses equal addresses only inside one instance, where it does today |
| AC-5 | A policy route with a member as interface, to a table and to a next hop (AC-3) | Matching packets take the policy's table. Packets for the router's own addresses in `red` are delivered to the router | Policy routing can send a packet of `red` out of `red`: the operator wrote that table |
| AC-6 | An operator rule at 1000 and one at 1019, on a router with an instance and on one without. With an instance: an operator rule at 999, and policy routing that needs 901 rules (AC-3) | Each is refused at commit and by `ze config validate`. The refusal of a rule names it and says which priorities it may take: from 1020 with an instance; without one, any from 1 to 32765 but 1000 to 1019 and 30000. The last gives the count and the limit | 1020 and 900 are accepted everywhere. With no instance 1, 999 and 901 policy routing rules are accepted, as today |
| AC-7 | An instance in the config, and an unbound UDP, TCP and raw socket in the default instance (AC-4) | The three l3mdev values read 0, and each socket receives the packets of the default instance and none of `red`. `sysctl` lines that set one of them to 1 are refused with the reason | Without an instance Ze asks for none of the three, so the kernel's defaults stay. An unbound raw ICMPv6 socket still receives the neighbour discovery of `red`, whatever the value: the kernel leaves those packets on the member. No socket of Ze reads neighbour discovery unbound |
| AC-8 | A packet from a member to a prefix `red` has no route for, while main has a default route (AC-5) | The sender gets ICMP unreachable, for IPv4 and IPv6, and the packet leaves by no interface | A real default route in `red` wins, because its metric is lower |
| AC-9 | The runtime kernel build, and a host whose kernel lacks `CONFIG_NET_VRF` (AC-6) | The build fails when one of the three options is off. On such a host a commit, a reload and a start with an instance are refused, naming the option and, on a distribution kernel, the module to load. `ze doctor` gives the same finding | A config with no instance runs on such a host |
| AC-10 | A start with an instance on a router whose data plane is VPP, or a build for another system | Commit, `ze config validate` and start refuse. VPP: "network instances need the kernel data plane", with the two fixes, the backend or `delete network instance red`. Other system: "network instances need Linux" | A `network` block with no named instance is accepted everywhere |
| AC-11 | A member moved from `red` to `blue`; the table of `red` changed from 1001 to 1003 | After the commit the member, its connected routes and its learned default route are in the new table, and the old table holds none of them | Other members of `red` go down and up when its table changes, because its device is made again |
| AC-12 | Ze is killed after each step of an apply, then started with the new config, with the old one, and with no instance | Each start reaches the state its config describes, with one device for each instance and the right rules. The router answers on its default addresses throughout | A foreign device of the name still refuses, as in AC-2. A device whose mark was not yet written stays when the start has no instance of its name: it has no member, and Ze cannot tell that it made it |
| AC-13 | An apply that another participant refuses, for a first instance and for the last one | The rollback restores devices, members, addresses and rules, and the answer names the refusal | Interfaces whose membership changed go down and up a second time |
| AC-14 | WireGuard and each tunnel kind as a member; WireGuard with `fwmark` in `0x50000..0x5FFFF` or `0x5a000000..0x5a00ffff` (AC-7, Linux half) | The inner traffic is in `red`, the outer traffic in the default instance. The marks are refused, because policy routing or an MPLS bypass would take the tunnel's packets | Other marks are accepted. A tunnel whose underlay interface is a member is refused by AC-17. The outer packet of a VXLAN member takes the mark of its inner packet, so a packet that policy routing or an MPLS bypass marked is looked up in the table of that mark, as today without an instance (Known Limitations) |
| AC-15 | `interface cross-connect x` with two ports, one in `red` and one in `blue`, with addresses; with VLAN units; with ports in a bridge (AC-12) | The two ports are one veth pair. `red` and `blue` reach each other over it. Deleting the entry deletes both ports. Each port and VLAN unit can be named where a configured interface is asked for | `interface veth` is unchanged. On VPP `cross-connect` is refused until the VPP child |
| AC-16 | A dial and a listener with the device of `red`, with MD5 and minimum TTL, for IPv4 and IPv6 (AC-15) | The connection is made in `red`, both options hold, and the same address and port can be open in the default instance at the same time. A missing device gives an error that names it | With no device named, the socket is as today |
| AC-17 | A member named by any reader the table of readers in Data Flow marks *Refused*: by exact name, by a pattern such as `eth0*`, or by a configured local, source or listen address that only members hold, such as `local ip` of a BGP peer or the listen address of the web server (AC-16, AC-18, AC-19) | Each is refused at commit, by `ze config validate` and at start. The message names the member, its instance and the path of the use, and gives a fix | The readers marked *Changed* or *Kept* are accepted: policy routing by interface, because it runs before the member's packets change device; traffic control, mirror, flow export and usage, because they act on frames. `input-interface red` is accepted, because the rule sees that device. An address that an interface of the default instance also holds is accepted, and so is a wildcard. A learned address, and a listen address set by an environment variable, are not in the config, so neither is judged |
| AC-18 | An uplink in `red` that learns an IPv6 default route, or a PPPoE client in `red` (AC-17) | The route is in table 1001 and never in main. Link loss, link return, router loss and a metric change act on that route | DHCP on a member is refused by AC-17, so its route is always in main |
| AC-19 | `show network instance` with `red` holding `eth0.100` (AC-20) | `red` lists `eth0.100`; `default` lists every configured interface in no instance. Both filters of Phase 1 work. An instance whose device is missing has state `failed`. `show interface \| limit type vrf` lists `red` | `ze init` claims a VRF device as an Ethernet entry, as today. The list is what the kernel says for a named instance, so a member that failed to join is absent |
| AC-20 | `show rib connected`, BGP next-hop checks, IS-IS, LDP and a BGP aggregate, with a prefix that only a member holds | `show rib connected` lists the prefix with table `red`. The others treat it as not connected and not local | The same prefix on an interface of the default instance counts there, as today |
| AC-21 | A commit over SSH, web or an API that puts the session's own interface in an instance | A plain commit is refused and says to use `commit confirmed`, on an API from an SSH or web session. A confirmed one is applied, and rolls back when it is not confirmed | A console session commits plainly: it uses no interface. A session that arrives on another interface than its answers leave by is judged by the second (Known Limitations) |
| AC-22 | BFD with `vrf green` and no such instance; with `vrf red`; and `red` made again | The first is refused. The second comes up over a member of `red`. After the third the session comes up again with no restart of Ze | The `interface` leaf stays ignored in an instance, as the guide says |
| AC-23 | A plugin installs an SRv6 route in table 1001 on a kernel without patch 0014, and on Ze's kernel | The first is not installed: it is reported as failed, with its reason and a doctor code. The second is installed | An SRv6 route in main is installed on both, as today |
| AC-24 | A router with no instance, before and after this work | `ip rule`, the verdict of every policy route and the three socket values are the same | An operator rule at 1000 to 1019 is refused now, and was accepted (AC-6). The policy routing table holds the guard. `show network instance` gains `interfaces`, as Phase 1 said it would |
| AC-25 | A running instance `red`, and then by hand: the device deleted, a member taken out, the l3mdev rule deleted, a rule added below 1001 | `ze doctor` reports each one under its code of the Integration Checklist, with its fix. `ze_network_instance_interfaces{instance="red"}` counts the members the kernel has. The next apply restores all but the foreign rule | Ze never deletes a rule it did not make |
| AC-26 | A commit that adds an IPv4 and an IPv6 address to `eth0.100`, which is already in `red` | The commit succeeds, both addresses answer in `red`, and `show rib connected` lists their prefixes with table `red`. The BGP sessions of the default instance keep running | The commit fails after 5 seconds when the kernel never shows the address, as today |
| AC-27 | One commit that creates a dummy interface with an address and puts it in `red` | The address answers in `red`, and its first and only announcement is `instance-addr-added` with table 1001. `addr-added` is not sent for it, and main never holds its route | At a start after a crash, an interface that exists already can hold its address before it joins. Nothing listens yet |
| AC-28 | `eth0` joins `red` in a commit that also moves `local ip` of a BGP peer from an address of `eth0` to one of `eth1`; then a commit that does the reverse. A commit that changes only `network` is tried too, with a peer whose `local ip` is `auto` | The session stops before the address leaves the default instance, and is established again after the addresses are in place, in both directions. The peer with `auto` restarts once in each commit | A peer whose `local ip` stays on the member is refused by AC-17. A peer bound to another address keeps its session |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Separates a customer: creates `red`, puts a VLAN in it | Commit, checks, device, member, rules, connected route in table 1001 | `ni-enslave.ci` |
| 2 | Uses the same addresses for two customers | l3mdev before local | `ni-overlapping-addresses.ci` |
| 3 | Joins two instances with a cable inside the router | `cross-connect`, one port in each | `ni-cross-connect.ci` |
| 4 | Gives a customer its own uplink | Router advertisement or PPPoE, default route in its table | `ni-ra-default-route.ci`, `ni-pppoe-uplink.ci` |
| 5 | Removes the last customer | Members out, device gone, old rules back | `ni-last-instance.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestRuleLayout` | The one table of priorities, with and without an instance | |
| `TestL3mdevRuleRoundTrip` | The encoder and the listing agree on an l3mdev rule | |
| `TestInstanceStepsOrderAndUndo` | Order of the steps and the exact reverse (AC-3, AC-13) | |
| `TestLocalRuleLeavesAfterEveryApply` | The rules of the other layout go only at the end of a reload, accepted or rolled back, and of a start (AC-3, AC-13) | |
| `TestL3mdevRuleReturns` | Deleted with the last instance, kept beside a foreign VRF device, added by Ze for the next instance (AC-3) | |
| `TestInstanceDoctorChecks` | Each code and the metric (AC-25) | |
| `TestVRFInterfaceType` | The type filter knows `vrf`; discovery for `ze init` answers as before (AC-19) | |
| `TestInstanceDeviceAdoption` | Each row of the table of found devices (AC-2, AC-12) | |
| `TestInstanceDefaultRouteNotImported` | Kernel route import skips the unreachable default (AC-8) | |
| `TestMPLSRulesMoveBehindGuard` | A guard at every step, a selector deleted before its replacement, in both directions and after a crash (AC-3, AC-12) | |
| `TestMPLSConflictCheckPassesLayoutRules` | l3mdev and both local rules pass; a foreign rule is still refused (AC-3) | |
| `TestPolicyGuardKeepsLaterTerms`, `TestPolicyRuleCapWithInstance` | The guard, the MSS and the cap (AC-5, AC-6, AC-24) | |
| `TestOperatorRulePriorities` | 1000 to 1019 refused with and without an instance; the floor of 1020 only with one (AC-6, AC-24) | |
| `TestUnitVRFLeafRefusedInTree` | The interface component refuses a unit that holds the key `vrf`, in a tree no text parser built (AC-1) | |
| `TestInterfaceUsesCoverSchemaLeaves` | Walks every leaf, leaf-list and list key of the compiled schema that one of the searches of "How the list of leaves was derived" would find: by type, by a word of its name or its parent's name, or by its help text. Each must be covered by a registered use or a listener, or stand on the test's list of accepted leaves with a reason. As a positive control it names the leaves of OSPF, LDP, VRRP, static routes and the firewall, whose type is a plain string, the IPsec `vti bind` and the container `public-address`: it removes each registration in turn, and must fail and name that leaf (R-4) | |
| `TestMemberUseRefused` | One case for each *Refused* row of the table of readers, by name, pattern and address, with its message; and one accepted case for each *Survivor* of AC-17 | |
| `TestInstanceChangeMovesAddresses` | The plan of joining, leaving, moving and a changed table: which addresses are removed and added, by which operation, and which are disturbed (AC-28) | |
| `TestPlaceInterfacesRunsBeforeAddresses` | The order in the graph: removals and new interfaces before it, additions and the configure step after it (AC-27) | |
| `TestInstanceAddressSettles` | `add-instance-address` completes on `instance-addr-added`, not on `addr-added`, and fails after 5 seconds without it (AC-26) | |
| `TestInstanceAddressDisturbsNobody` | An address changed inside `red` gives an empty disturbed set (AC-26) | |
| `TestPlannerAsksReaderOfChangedRoot` | A commit that changes only `network` gets a plan from the interface component, and the same one as today from each other owner (AC-28) | |
| `TestAddressWatchSignalsNewMaster` | The watch BGP uses signals when a device gets or loses its master (AC-20) | |
| `TestHostAddressReadersLeaveOutMembers` | RSVP-TE, LDP, IKE, BGP aggregates and each other *Changed* reader of host addresses (AC-20) | |
| `TestSocketValuesGuarded` | A write of 1 is refused only while an instance exists (AC-7) | |
| `TestAddressEventsOfMember` | Old names never carry a member; the new ones carry its table. A new master sends each held address as removed under the old table and added under the new one, once (AC-20, AC-27) | |
| `TestConnectedPrefixesLeaveOutMembers` | `internal/core/network` (AC-20) | |
| `TestConnectedKeyedByTable` | One prefix in two tables, withdrawn from one (AC-11) | |
| `TestLearnedRouteTakesUnitTable` | Router advertisement and PPPoE, all handlers (AC-18) | |
| `TestDialAndListenOnDevice` | Device, MD5 and TTL in one socket (AC-16) | |
| `TestLockoutChecksInterfaceOfSession` | New member, unchanged member, link-local address, failed lookup, console, a surface that cannot confirm (AC-21) | |
| `TestCrossConnectKind` | Two ports exactly, names, units, collisions (AC-15) | |
| `TestWireguardMarkRefused` | Both ranges (AC-14) | |
| `TestSRv6RouteInInstanceNeedsPatch` | Present, absent and unknown probe answers (AC-23) | |
| `TestNetworkInstanceNeedsKernelPlane` | VPP and another system (AC-10) | |
| `TestInstanceRowsWithInterfaces` | Default and named rows, state `failed` (AC-19) | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `network instance table` | 1000 to 1999 | 1999 | 999 | 2000 |
| Instance name length | 1 to 15 bytes | 15 | 0 | 16 |
| Policy routing rules, with an instance | 0 to 900 | 900 | N/A | 901 |
| Operator rule priority, with an instance | 1020 to 32765, not 30000 | 32765 | 1019 | 32766 |
| Operator rule priority, without an instance | 1 to 32765, not 1000 to 1019 and not 30000 | 32765; `999` and `1020` beside the gap | 0; `1000` at the start of the gap | 32766; `1019` at the end of the gap |
| Ports of a cross-connect | 2 | 2 | 1 | 3 |
| WireGuard `fwmark` near policy routing | outside `0x50000..0x5FFFF` | `0x4FFFF`, `0x60000` | `0x50000` | `0x5FFFF` |
| WireGuard `fwmark` near the MPLS bypass | outside `0x5a000000..0x5a00ffff` | `0x59ffffff`, `0x5a010000` | `0x5a000000` | `0x5a00ffff` |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ni-enslave` | `test/plugin/ni-enslave.ci` | First instance: device, member, routes, socket values, table miss | |
| `ni-overlapping-addresses` | `test/plugin/ni-overlapping-addresses.ci` | One address in three instances | |
| `ni-last-instance` | `test/plugin/ni-last-instance.ci` | MPLS, policy route, operator rule and IPsec guard over both transitions | |
| `ni-policy-route` | `test/plugin/ni-policy-route.ci` | Policy routing inside `red`, and packets for the router | |
| `ni-member-move` | `test/reload/ni-member-move.ci` | `red` to `blue`, and a new table | |
| `ni-member-address` | `test/reload/ni-member-address.ci` | An address added to a member, and a new dummy that joins with its address (AC-26, AC-27) | |
| `ni-bgp-local-address` | `test/reload/ni-bgp-local-address.ci` | An interface joins and leaves while a BGP peer changes its local address, and a peer with `auto` (AC-28) | |
| `ni-restart` | `test/plugin/ni-restart.ci` | Kill and start, foreign device, and `ze doctor` after a change by hand | |
| `ni-member-refusals` | `test/plugin/ni-member-refusals.ci` | One refused config for each feature of AC-17, offline too | |
| `ni-cross-connect` | `test/plugin/ni-cross-connect.ci` | Two instances, VLAN units, a bridge of three | |
| `ni-tunnel-overlay` | `test/plugin/ni-tunnel-overlay.ci` | WireGuard and each tunnel kind as a member | |
| `ni-ra-default-route` | `test/plugin/ni-ra-default-route.ci` | IPv6 uplink in `red` | |
| `ni-pppoe-uplink` | `test/plugin/ni-pppoe-uplink.ci` | PPPoE uplink in `red`, over two sessions | |
| `ni-show-interfaces` | `test/plugin/ni-show-interfaces.ci` | The command, its filters and `show rib connected` | |
| `ni-commit-lockout` | `test/plugin/ni-commit-lockout.ci` | A session that moves its own interface | |
| `ni-bfd-session` | `test/plugin/ni-bfd-session.ci` | A session in `red`, and its return after the device is made again | |
| `ni-srv6-kernel-refusal` | `test/plugin/ni-srv6-kernel-refusal.ci` | The refused SRv6 route | |
| `ni-vpp-refused` | `test/plugin/ni-vpp-refused.ci` | A VPP router refuses an instance at commit and at start | |

Each kernel test says it needs Linux and its capabilities, and carries a positive control: the same probe answers in the instance where it must.

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| None | N/A | N/A | No wire format changes and no protocol runs in an instance yet. Phase 4 owns the interop of each protocol | |

## Subsystems changed
- `deploy/kernel/runtime` - the three kernel options
- `internal/appliance` - the required option list of the runtime kernel
- `internal/core/iprule` - the l3mdev and local rules, the listing that sees them, and the one table of rule priorities
- `internal/core/network` - the device a socket is bound to, and the prefixes of the default instance
- `internal/core/vrfnet` - new: binding a socket to an instance device
- `internal/core/networkinstance` - the registry of features that use an interface, and the table of a member
- `internal/core/sourceaccess` - one more check of the commit lockout guard
- `internal/core/iface/events` - the two new address events
- `internal/core/selfcert` - the addresses a self-signed certificate names
- `internal/plugins/networkinstance` - the refusals, the data-plane declaration, the reference source and the show command
- `internal/plugins/iface/netlink` - the VRF device, its members, its default routes and its kernel capability
- `internal/component/iface` - the apply order, the rule transition, learned routes, address events, cross-connect, doctor checks and the metric
- `internal/plugins/policyroute` - the guard for the router's own addresses, and the cap
- `internal/plugins/routingtable` - the priority floor and the input interface
- `internal/plugins/fib/kernel` - the move of the MPLS rules, and the SRv6 refusal
- `internal/plugins/connected` - the table of a connected route
- `internal/component/config` - the stub validator goes, a decompose request carries the roots its owner reads, and the use of an interface in `system dns-source`
- `internal/component/plugin` - the planner asks a reader of a changed root, and the plugin hub client's use of a source address
- `internal/component/bfd` - the instance name, and its use of an interface or address
- `internal/component/firewall` - its use of an interface or address, the IRR part included
- `internal/component/ike` - its use of an interface or address, `vti bind` included, and the addresses it reads
- `internal/component/bgp/config` - its use of an interface or address
- `internal/component/bgp/plugins/bmp` - its use of a source address
- `internal/component/bgp/plugins/healthcheck` - its use of an interface
- `internal/component/bgp/plugins/rpki` - its use of a source address
- `internal/component/bgp/plugins/rib` - the local addresses an aggregate reads
- `internal/component/l2tp` - the PPPoE access server's use of an interface, a source address, and the interfaces its address pool learned DNS servers on
- `internal/component/radius` - its use of a source address
- `internal/component/tacacs` - its use of a source address
- `internal/plugins/ldp` - its use of an interface or address, and the prefixes it reads
- `internal/plugins/rsvpte` - its use of an interface or address, and the host addresses it reads
- `internal/plugins/ospf` - its use of an interface, and the interfaces its default router ID comes from
- `internal/plugins/isis` - its use of an interface
- `internal/plugins/static` - its use of an interface or address
- `internal/plugins/vrrp` - its use of an interface
- `internal/plugins/dhcpserver` - its use of an interface or address
- `internal/plugins/dnsresolver` - its use of the interfaces it learned DNS servers on
- `internal/plugins/imageserver` - its use of an interface
- `internal/plugins/tftpserver` - its use of an interface
- `internal/plugins/flowexport` - its use of a source address, and the addresses its sFlow advice reads
- `internal/plugins/irr` - its use of a source address
- `internal/plugins/container` - its use of a public address, and the host addresses its overlap check reads

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/component/iface/yang`: `cross-connect` added, `vrf` removed. `internal/plugins/routingtable/yang`: the priority of an operator rule reserves 1000 to 1019 beside 30000 |
| YANG validation constraints | Yes | Exactly two ports, interface-name type; `ze:backend "kernel"` on `cross-connect`; the BFD leaf `vrf` takes the instance-name type of Phase 1 |
| YANG custom validators | Yes | One removed with the leaf `vrf`; the interface component refuses the key itself when it reads a unit. The new rules need several sections, so they are in the tree validator |
| CLI commands/flags | No | No command is added |
| CLI grammar (keyword before value) | N/A | No command is added |
| Editor autocomplete | Yes | From the reference types: port names, instance names |
| Functional test for new RPC/API | Yes | `test/plugin/ni-show-interfaces.ci` |
| Pipe completeness | Yes | The new column is in the declared shape, so every pipe sees it |
| Env var registration | N/A | No leaf under `environment` |
| Doctor check for runtime dependencies | Yes | The kernel capability of the instance device, in `internal/plugins/iface/netlink` |
| Doctor code per problem class | Yes | Codes, registered by their owner. Before a start: `doctor-iface-vrf-unavailable` and `doctor-iface-vrf-unknown`. At run time, in `internal/component/iface`: `doctor-instance-device` (missing, wrong table, foreign), `doctor-instance-member` (an interface not in its instance) and `doctor-instance-rules` (l3mdev or local rule missing or misplaced, a foreign rule before local delivery). At run time, in `internal/plugins/fib/kernel`: `doctor-srv6-instance-route` |
| Prometheus counters/metrics | Yes | `ze_network_instance_interfaces{instance}`, the members the kernel reports. The existing interface metrics show the instance device by name |
| BGP family surface (new SAFI / capability / attribute) | N/A | No BGP family |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/network-instance.md`: its scope, and "cannot run a named one" |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`, `docs/architecture/config/syntax.md`, `docs/features/interfaces.md` |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md`: the new column |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md`: the new column |
| 5 | Plugin added/changed? | Yes | `docs/guide/plugins.md` |
| 6 | Has a user guide page? | Yes | New `docs/guide/network-instances.md`; `docs/guide/policy-routing.md`, `docs/guide/bfd.md`, `docs/guide/ipsec.md` |
| 7 | Wire format changed? | No | None |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md`: the two events |
| 9 | RFC behavior implemented, changed, or newly proven? | No | None |
| 10 | Test infrastructure changed? | No | The tests use the existing runner |
| 11 | Adds, completes or removes something a comparison with other router software lists? | Yes | `docs/comparison.md`: VRF on Linux, without protocols yet |
| 12 | Internal architecture changed? | Yes | `docs/architecture/iface/management.md`, `docs/architecture/policyroute/policy-routing.md`, `docs/architecture/mpls/mpls-kernel.md`, `docs/architecture/cli/command-namespacing.md`, `docs/architecture/rib/unified-locrib.md`, `docs/architecture/bfd.md`, `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, `docs/architecture/fib/fib-depth-4-srv6.md`, `docs/architecture/config/apply-ordering.md` (a change of instance as disturbed addresses), `docs/architecture/config/transaction-protocol.md` (the three operations, the settlement rule, the further roots of a decomposer), `docs/architecture/static-routes.md` ("a later VRF feature"), `internal/plugins/networkinstance/README.md` ("creates no device, table or rule") |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | Yes | `docs/plugin-development/metrics.md` |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/plugin-overview.md`, `docs/features/plugins.md` |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived at implementation with `./le spec citation anchors` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Routing rules below 1020 in `docs/guide/policy-routing.md` gain a note; `docs/guide/operations.md` says "Future VRF/netns support" |
| 18 | Does a page written only for the website cover this area? | Yes | `website/compare/nos.md`: two statements that Ze has no VRF interface binding |

## Design presentation

### What changes

On a Linux router an operator can now create a network instance and put interfaces in it. The instance has its own routes and its own addresses, which may be the same as another instance's. Traffic of one instance never falls through to another. Routing protocols, static routes and services inside an instance come in the next phase, so for now an instance holds connected networks, an IPv6 or PPPoE uplink, policy routing, and links to other instances. A feature that cannot work on such an interface yet is refused by name. A router that uses no instance keeps its behaviour, but for examples 7, 8 and 9 below. A router on VPP still refuses one.

### Before and after

1. **Creating an instance.** Before: `network { instance red { table 1001; interface [ eth0.100 ]; } }` is refused, because this version of Ze supports no named instance. After: the commit is accepted, and `show network instance` answers `red`, table 1001, `active`, `eth0.100`.
2. **An operator rule in the way.** Before: `routing { rule tproxy { priority 500; ... } }` is accepted. After, on a router with no instance: the same. After, in a config that holds an instance: "routing rule tproxy has priority 500, and with a network instance priorities below 1020 belong to Ze. Give it a priority from 1020 to 32765."
3. **A feature on a member.** After: a firewall rule on `eth0*` is refused with "interface eth0.100 is in network instance red, and firewall rules cannot match an interface of an instance yet", with the path of the rule and the command that deletes it.
4. **A VPP router.** After: the instance is refused with "network instances need the kernel data plane".
5. **Moving your own session.** After: a plain commit over SSH that puts the session's interface in `red` is refused, and the message says to use `commit confirmed`. The same commit over an API is refused too, and says to make it from an SSH or web session.
6. **Two instances joined.** After: `interface { cross-connect rb { port rb-red { unit 0 { ... } } port rb-blue { unit 0 { ... } } } }` gives one link with an end for each instance.
7. **The unused leaf.** Before: `interface ethernet eth0 unit 100 vrf red` is refused as not implemented. After: it is still refused, as an unknown word. `network { instance red { interface [ eth0.100 ]; } }` is the way to say it.
8. **A WireGuard mark.** Before: `fwmark 0x50001` is accepted, and can send the tunnel by a policy route's table. After: it is refused, with the reserved range.
9. **An operator rule at 1010.** Before: `routing { rule tproxy { priority 1010; ... } }` is accepted. After, on every router: "routing rule tproxy has priority 1010, and priorities 1000 to 1019 belong to Ze", with the priorities it may take.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| One network namespace for each instance | Thomas set it aside on 2026-12-21: one namespace with VRF devices |
| A second dial path for BGP in `internal/core/vrfnet` | It would need its own MD5 and TTL code. The existing path calls the one bind function of that package instead |
| A table on `AddRoute` and `RemoveRoute` | DHCP, VPP and L2TP sessions would change for a value that is always the main table |
| Leaving the l3mdev rule after the last instance | The agreed table deletes it, and the rules are then those the router had before |
| One owner that moves every rule, with a lock across plugins | Each plugin knows its own rules and how to undo them. Keeping both local rules until the commit ends removes the need for an order |
| Deleting the local rule at 0 as the interface component applies | An operator rule or the MPLS guard may still be at its old priority then, before local delivery |
| The policy routing guard only when an instance exists | It would arrive in the same commit as the move, and a rebuild of the table is one more thing that commit can fail on |
| A table on the existing address event | Every reader, third-party ones included, would have to learn to skip members. One that did not would put a customer's address in the default instance |
| A list of feature names in the network-instance check | A new feature would have to be added by hand, and a build without the feature would still name it |
| Telling BGP of a change of instance by the address events | BGP reads none. It stops and starts by the disturbed addresses of the plan, before the change and not after it |
| The interface component plans for the `network` root by a registration on that root | The `network-instance` plugin owns the root, and a root has one decomposer |
| Letting a start on VPP leave the instance out | The member would run in the default instance, which breaks the separation without a word |
| Asking the operator to change priorities before the first instance | The commit that adds the instance can change them too, and the refusal says which |

### Documents departed from

- `docs/architecture/cli/command-namespacing.md`: "Ze refuses every named instance until it can create one." Afterwards the page says that Linux creates it and VPP refuses it.
- `docs/architecture/policyroute/policy-routing.md`: the priority range of an operator rule, which loses 1000 to 1019 on every router and starts at 1020 with an instance, and VRF tables with "no producer yet". Afterwards it holds the table of priorities, and the interface component is the producer.
- `docs/architecture/rib/unified-locrib.md`: `table` is `default` in every row of `show rib connected`. Afterwards it names the instance of the prefix.
- `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`: the installer of the MPLS rules leaves the local rule at priority 0. Afterwards the page says that Ze moves it to 1001 while an instance exists, and that Ze's own rules do not select ESP.
- `docs/guide/ipsec.md`: Ze "never moves the `local` rule". Afterwards the same statement, and the advice for a rule written by hand below 1001.
- `docs/architecture/config/apply-ordering.md`: "Ze has no VRF support today." Afterwards the page says that Ze has it on Linux, that a change of instance removes and adds each address in the plan of the commit, and that no listener is bound in an instance before Phase 4.
- `docs/architecture/config/transaction-protocol.md`: the planner asks a decomposer for the root it registered, and gives it that root alone. Afterwards a registration can name further roots. A change of one of them asks that decomposer too, and the request carries both sides of them. Example: a commit that only adds `eth0` to `network instance red` is planned by the interface component, so BGP stops before the addresses of `eth0` leave the default instance. The message to an external plugin does not change.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Is Phase 3 cut in two, Linux first? Example: `network { instance red { table 1001; interface [ eth0.100 ]; } }` works on a Linux router, and a VPP router refuses it until the second half | (a) Yes, recommended: the Linux half needs nothing from VPP, and Phase 4 can start on it. (b) No: both halves in one spec, which then waits for `spec-bgp-netns.md` | |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the capability, data-plane declaration, `cross-connect` schema, the new column and the interface-use registry, each reachable; the refusal of named instances stays until step 5
   - Tests: the Wiring Test table, failing
   - Verify: each entry point is reached and answers "not yet"
2. **Phase: Kernel and core** -- the three options and the required list; the rule layout, l3mdev and local rules in `internal/core/iprule`; the bind function in `internal/core/vrfnet` and its call in `internal/core/network`; prefixes without members
   - Tests: `TestRuleLayout`, `TestL3mdevRuleRoundTrip`, `TestDialAndListenOnDevice`, `TestConnectedPrefixesLeaveOutMembers`
   - Verify: tests fail → implement → tests pass
3. **Phase: Other owners** -- MPLS rules, policy routing guard and cap, operator floor, SRv6 refusal, connected routes by table, address events
   - Depends: 2
   - Tests: the MPLS, policy, operator, SRv6, event and connected tests
   - Verify: with no instance every existing test of these packages passes; only the policy routing tests that list the matches of a marking rule gain the guard
4. **Phase: Device and members** -- the owned device, the steps and their undo, the plan of a commit with its operations and settlement rule, learned routes, socket values, doctor checks, the metric
   - Depends: 2, 3
   - Tests: the step, plan, settlement, adoption, local-rule, learned-route and socket-value tests
   - Verify: each step's reverse restores the state before it
5. **Phase: Accept** -- every use registers, the checks run, the lockout check, BFD's two checks; then the refusal of Phase 1 goes, with the stub leaf
   - Depends: 3, 4
   - Tests: `TestMemberUseRefused`, `TestInterfaceUsesCoverSchemaLeaves`, `TestLockoutChecksInterfaceOfSession` and every functional test above but the cross-connect one
   - Verify: no commit on `main` accepts an instance before all its checks exist
6. **Phase: Cross-connect** -- the kind and its names
   - Depends: 1
   - Tests: `TestCrossConnectKind`, `ni-cross-connect.ci`
7. **Phase: Pages** -- the documents of the checklist
   - Depends: 5, 6

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Every user story has a working path, no broken links |
| Correctness | Both transitions, in both families, with every other rule owner active |
| Naming | JSON key `interfaces`; event names as in the census; metric label `instance` |
| Data flow | Only the interface component touches the device and the local rule; only `fib-kernel` touches the MPLS rules |
| Operator errors and doctor codes | Every refusal is an `opererr` error with its fix on the last line, every `Warn`/`Error` line and raise names a code of the Integration Checklist, and each doctor check carries `Fix` |
| Rule: no change without an instance | Compare the routing rules of a router with no instance, before and after |
| Rule: registration | No feature name in `internal/plugins/networkinstance` |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| Three options in the runtime kernel | `grep CONFIG_NET_VRF deploy/kernel/runtime/runtime.require internal/appliance/kernelreq.go` |
| Refusal of Phase 1 gone | `grep -rn unsupportedInstanceRefusal internal` finds nothing |
| Stub leaf gone | `grep -rn unimplementedVRFValidator internal` finds nothing |
| No direct reader of host addresses that speaks for the default instance | `grep -rn 'net.InterfaceAddrs' internal` finds only `internal/core/network` |
| Functional tests | `ls test/plugin/ni-*.ci` |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Isolation | No path lets a packet of an instance use the main table: rule missing, table miss, start on another data plane, failed member |
| Fail closed | A socket whose device is missing is an error; a member that cannot join stops the apply |
| Firewall | No rule on a member is accepted and then ignored, by pattern included |
| Input validation | Instance names reach the kernel as device names: the checks of Phase 1 and the interface-name check both hold |
| Foreign objects | Ze never deletes a device, rule or route it did not make |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| A kernel fact of `management.md` proves wrong | Correct the fact row, then return to DESIGN for the step that used it |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights
- Keeping the old and the new local rule until a commit ends makes the order of the other rule owners irrelevant.
- An event that has always meant "the router's address" is best left with that meaning, and given a sibling.
- `spec-dhcp-learned-routes-table-and-next-hop.md` depends on this work and not the reverse. The calls that name a table land here; DHCP on a member stays refused until that spec.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| The device has the instance's name | A prefix such as `vrf-red` | BFD, `input-interface` and every kernel tool then use the operator's word; Phase 1 already keeps the names apart |
| The interface component owns the device and the local rule | The `network-instance` plugin | Members, addresses and the undo journal are there |
| The library's low-level netlink request writes and reads the l3mdev rule | A patch of the vendored library | No vendor patch to carry; the library exports the attribute's number |
| A member that cannot join stops the apply | A warning | A member left outside would run in the default instance |
| `NF_CONNTRACK_ZONES` is set now, with no user in this phase | Phase 7 | The agreed table orders it here, and one kernel rebuild serves both |
| The three socket values are asked for only with an instance | Always | A router with no instance must not change |

## Known Limitations
- No protocol, static route or service runs in an instance: `plan/post-release/features/spec-vrf-4-protocols-and-services.md`.
- `show ip route` commands, the route lookup, `show rib rpf`, `show mtu` and the DDoS check for local addresses answer for the default instance. `spec-vrf-4-protocols-and-services.md` owns per-instance commands; its Task does not name these readers yet.
- WireGuard and tunnels keep their outer packets in the default instance.
- Ze cannot see that a third-party plugin's own config names a member.
- A listen address set by an environment variable, such as `ze.web.listen`, is not in the config, so it is not checked against the members. `spec-vrf-management-listeners.md` owns listeners and instances.
- A firewall rule cannot match a member: `plan/post-release/features/spec-vrf-7-firewall-and-conntrack.md`.
- VPP refuses an instance: the VPP child of Phase 3.
- The lockout check knows the far end of a session, not the interface it arrived on. With asymmetric routes it can miss a session's own interface.
- After the last instance goes, a VRF device that another program creates has no l3mdev rule until the operator adds one, because the kernel adds it once for a namespace (R-8).
- The outer packet of a VXLAN interface is looked up with the mark of its inner packet. When policy routing or an MPLS bypass marked a packet that leaves by VXLAN, the table of that mark carries the outer packet, with or without an instance. The kernel does this, and this spec does not change it.
- An unbound raw ICMPv6 socket of another program receives the neighbour discovery of every instance: the kernel does not pass those packets to the instance device.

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
- [ ] AC-1..AC-28 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests, the component groups and functional suites `./le repo changed scope print both` reaches. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit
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
- [ ] Functional `.ci` tests for end-to-end behavior: `./le test functional plugin` and `./le test functional reload`
- [ ] Interop tests for protocol features (N-A: no protocol runs in an instance yet)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)
