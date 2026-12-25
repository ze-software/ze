# Spec: bgp-netns -- BGP over the ports VPP owns, with the default configuration

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | config |
| Priority | P3 |
| Subsystem | vpp |
| Release reason | Post-release by owner ruling of 2026-11-28 (voice-transcribed: "VPP is for post-release"; "yes we do not have the time to complete VPP before the release"; `docs/research/vpp-deployment-reference.md`, Design decisions): the first release ships the Linux kernel data plane and carries no VPP, so this work holds no release. It is owed before a release presents VPP as supported, because BGP cannot use a VPP port today. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-25 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Owner decisions

| Topic | Decision | Date and record |
|-------|----------|-----------------|
| Default of `vpp { lcp { netns } }` | Change it from `"dataplane"` to `""`, the host namespace, so the Linux side of VPP's ports and Ze's routing protocols share a namespace with no setting of their own. This superseded the 2026-07-16 ruling that kept `"dataplane"`. The ruling was made for the v1.0 of that time. VPP has since become post-release, so it applies to the first release that ships VPP | 2026-11-24, recorded in this spec; kept on 2026-12-21 in `plan/post-release/features/spec-vrf-0-umbrella.md` |
| A BGP-only `bgp { listen { netns } }` leaf | Rejected | 2026-11-24, recorded in this spec |
| The full-stack `netns <name> { ... }` wrapper, chosen on 2026-11-24 in place of that leaf | Dropped: "netns - drop". Routing separation is `network { instance <name> { ... } }` | 2026-12-21, recorded in the Disposition of `plan/post-release/features/spec-bgp-listen-netns.md` (OBSOLETE) and in `plan/post-release/features/spec-vrf-0-umbrella.md` |
| VPP and the first release | VPP is post-release | 2026-11-28, `docs/research/vpp-deployment-reference.md`, Design decisions |

Every other choice in this spec is an agent's design. Thomas has not reviewed it.

## Task

An operator who runs Ze with VPP and writes only the ports, their addresses and a BGP neighbor must get a working BGP session, and the routes learned over it must reach VPP. Today that fails, for four reasons:

1. **Wrong namespace.** VPP's Linux Control Plane plugin (`linux-cp`) gives a VPP interface a Linux side: a TAP device in Linux, joined to the VPP interface as an "LCP pair". Ze's default puts the TAPs in a namespace named `dataplane`. Ze does not run there, so BGP cannot bind.
2. **No Linux side.** Ze asks for a pair for dummy and bond interfaces only. An Ethernet port, a VLAN on it and a tunnel have none, so Linux never sees a packet sent to the router's address on them.
3. **BGP stops the start.** Ze reaches VPP after BGP has started. A BGP neighbor accepts connections by default, so BGP opens a listener on an address that no Linux device holds yet, Linux refuses it, and the start of BGP fails.
4. **Linux routes win in VPP.** VPP's `linux-nl` plugin copies Linux routes into VPP under a source that VPP prefers to Ze's. Once the TAPs share Ze's namespace, a Linux route for a prefix hides the route Ze learned.

This spec fixes the four, and proves them together on a real VPP with another BGP implementation. It also fixes two defects that stop BGP over WireGuard and do not depend on BGP: VPP has no route to a WireGuard peer ("WireGuard: a route in VPP to each peer"), and it sends the handshake from no address ("WireGuard: the address VPP sends from").

**Not in this spec:**
- OSPF, IS-IS and VRRP open their sockets with VPP's interface index as if it were a Linux one. `plan/post-release/features/spec-dataplane-seams-2-backend-typed-index.md` owns that. BGP binds by address, so it is proven without that fix.
- Network instances (VRFs) on VPP. `plan/post-release/features/spec-vrf.md` adds them on top of this spec ("What waits for the VRF work").

## What is already done

Commits landed since the previous version of this spec did part of its work. Checked against `HEAD` on 2026-12-24:

| Earlier claim | State |
|---------------|-------|
| A second apply of a dummy adds its pair again, fails and loses its record | Done: `SetupLCPPair` answers `ErrInterfaceExists` for a pair VPP holds, and the undo removes only a pair the same apply made |
| Nothing reads all the pairs of a VPP | Done in part: `lcpHostTAPs` reads them all, and keeps only the index of each TAP |
| Emptying the leaf needs a restart of Ze, because dummies and bonds are not made again | Done: after VPP restarts, the whole interface configuration is applied again |
| A Ze that starts beside a running VPP makes dummies and bonds a second time | Done: Ze reads its names back from the tags it writes |
| The default is `"dataplane"`, in three places | Still true |
| Readback under an empty setting refuses a pair in a named namespace | Still true |
| `RemoveLCPPair` forgets the pair before VPP has deleted it | Still true |
| The pair record is empty after a Ze restart | Still true for a kept bond |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform boundaries, registration and the YANG schema's authority
  → Constraint: BGP learns nothing about VPP and does not import the interface component. What it must know crosses a core package that the owner fills.
- [ ] `docs/architecture/module-tiers.md` - core-leaf registries
  → Constraint: a core package that needs state of a higher component defines a registry there, and the owner registers into it.
- [ ] `internal/component/vpp/README.md`, `internal/plugins/iface/README.md`, `internal/component/iface/README.md`, `internal/plugins/fib/README.md`, `internal/component/bgp/README.md`, `internal/core/README.md` - the subsystems this change lands in
  → Constraint: LCP semantics stay in the VPP component and the VPP interface backend.
- [ ] `docs/research/vpp-deployment-reference.md` - the LCP section, Facts and Design decisions
  → Constraint: `### Network Namespace`, `### TAP Interface Naming` and the diagram under `### Architecture` describe IPng's deployment as if it were Ze's.
- [ ] `docs/guide/vpp.md` - the operator guide
  → Constraint: its namespace text appears in "How the two halves fit together", in the `vpp.lcp.netns` row of the leaf table and in the `(netns)` row of Implementation status. All change together.
- [ ] `docs/architecture/fib/fib-vpp-route-ownership.md` - the VPP source of Ze's routes
  → Constraint: the page states the priority `0x80` twice, and gives the reason for it. It also relies on SRv6 steering hiding the IP route of the same prefix.
- [ ] `docs/architecture/fib/fib-depth-4-srv6.md` - SRv6 steering and the IP route beneath it
  → Constraint: a change between an IP route and SRv6 holds both in VPP for a moment, and steering must win. So Ze's IP routes stay behind the source `FIB_SOURCE_SR`.
- [ ] `docs/architecture/static-routes.md` - which plugin writes a static route
  → Constraint: a static route of the main table goes through the system RIB to a FIB plugin. Only one of a named table is written by the static plugin itself.
- [ ] `docs/architecture/firewall/fw-6-firewall-vpp.md` - the firewall on VPP
  → Constraint: one filter chain in each direction, applied where a packet arrives or leaves, and no connection state. So the chain for forwarded traffic also filters what is for the router itself.
- [ ] `docs/architecture/l2tp/bng-5-pppoe.md` - PPPoE sessions on VPP
  → Constraint: subscriber routes have a source of their own, `ze-pppoe`, at priority `0x80`. It does not change.
- [ ] `docs/architecture/behavior/peer-lifecycle.md`, `docs/architecture/bgp/interface-event-reactions.md` - when a listener opens and what a refused one says
  → Decision: Ze already opens a listener when its address appears, and tries again for an address Linux cannot bind yet. This spec uses that watch.
- [ ] `docs/architecture/vpp-host-tuning.md` - host resources and VPP
  → Constraint: Ze warns about resources and still starts VPP. No resource check changes.
- [ ] VPP v26.06 source, `src/plugins/linux-cp/` and `src/vnet/fib/` - recorded in the Facts of `docs/research/vpp-deployment-reference.md`
  → Constraint: the status of each row says whether it was measured or only read. A probe ran the ones this design rests on, on 2026-12-24 (Phase 1).

**Key insights:**
- VPP copies an address to the TAP when the address is added. It does not copy the addresses an interface already has when its pair is made. So the pair comes before the addresses wherever the order allows it.
- A packet Linux sends on a TAP leaves by the paired port, with the Ethernet header Linux wrote. VPP makes no route lookup for it. So Linux itself must know how to reach the neighbor. For a neighbor on the port's own subnet it does, from the address on the TAP.
- BGP watches the Linux address table and not VPP's, so an address that VPP copies to a TAP is an event BGP already acts on.

## Current Behavior (MANDATORY)

**Source files read (against the working tree on 2026-12-24):**

- [ ] `internal/component/vpp/yang/ze-vpp-conf.yang` - the leaf `vpp/lcp/netns` has the default `"dataplane"`. `lcp/enabled`, `lcp/sync` and `lcp/auto-subint` default to true.
- [ ] `internal/component/vpp/config.go` - `ParseSettings` seeds `LCP.Netns` with `"dataplane"`. `validateNetns` accepts an empty name.
- [ ] `internal/component/vpp/startupconf.go` - with LCP enabled it loads `tap_plugin.so`, `linux_cp_plugin.so` and `linux_nl_plugin.so`, and it omits `default netns` for an empty name.
- [ ] `internal/component/vpp/startup_cli.go` - `ExecuteStartupCLI` sends VPP one command over the API, on the connection it was given, and waits for its result. The one command it sends today runs the operator's file.
- [ ] `internal/component/vpp/vpp.go`, `internal/component/vpp/startup_lifecycle.go` - the interface backend reads the LCP settings of the running VPP. A commit that changes how VPP starts replaces the VPP process.
- [ ] `internal/plugins/iface/vpp/lcp.go` - `SetupLCPPair` does nothing when LCP is off, refuses a bond member and a Linux name over 15 bytes, always asks for a TAP, and answers `ErrInterfaceExists` for the pair VPP already holds. It refuses a pair with another Linux name. `RemoveLCPPair` drops its record before it asks VPP.
- [ ] `internal/plugins/iface/vpp/wireguard.go` - `ConfigureWireguardDevice` removes the peers VPP holds and adds those of the configuration with their `allowed-ips`. It adds no route, so VPP has none that leads to a peer. The request that makes the interface names no source address, so VPP sends the handshake from `0.0.0.0`.
- [ ] `internal/plugins/iface/vpp/bond.go` - `BondAddMember` refuses a port that has a recorded pair.
- [ ] `internal/plugins/iface/vpp/lcp_query.go`, `internal/component/iface/lcp_pair.go` - `GetLCPPair` refuses a pair whose reported namespace differs from the setting, an empty setting included, and a pair that is not a TAP.
- [ ] `internal/component/l2tp/pppoe/dataplane/vpp/prepare.go`, `internal/component/l2tp/pppoe/dataplane/vpp/prepare_linux.go`, `internal/component/l2tp/pppoe/subsystem_access.go` - PPPoE is the caller of `GetLCPPair`. It opens the Linux device in the namespace the pair names, or in its own when the name is empty, and refuses a device whose name or index is not the pair's.
- [ ] `internal/plugins/iface/vpp/lcp_taps.go` - `lcpHostTAPs` reads every pair VPP holds, resumes a paused read, and answers the TAP indexes only.
- [ ] `internal/plugins/iface/vpp/kept.go` - `adoptKept` restores the deleter of each interface an earlier Ze made and the members of a bond. It restores no pair.
- [ ] `internal/plugins/iface/vpp/delete.go` - `DeleteInterface` removes the recorded pair before the interface, and makes it again when VPP refuses the delete.
- [ ] `internal/plugins/iface/vpp/ifacevpp.go` - `CreateVLAN` names the VLAN after its parent and id. `AddAddress` answers after VPP has added the address.
- [ ] `internal/plugins/iface/vpp/interface_roles.go` - `appendLCPUsages` declares the paired role for enabled dummies and bonds. That role conflicts with being a member or a mirror destination.
- [ ] `internal/plugins/iface/vpp/doctor.go`, `internal/plugins/iface/vpp/register_doctor_codes.go` - `checkVPPLCPNetns` uses `"dataplane"` for an omitted leaf, and is silent only for an empty one. Every finding of `doctor-vpp-lcp-netns` has the fix `ze show diagnostic doctor-vpp-lcp-netns`.
- [ ] `internal/component/doctor/registry.go` - `RunRuntimeChecks` runs the checks that read live state, in the daemon only.
- [ ] `internal/component/iface/config_apply.go`, `internal/component/iface/config_bond_apply.go`, `internal/component/iface/register_kind_dummy.go`, `internal/component/iface/backend.go` - the apply makes dummies, tunnels, bonds and bridges, then releases and adds members, then sets MTU and MAC and makes VLANs, then sets the MPLS and source checks, then brings interfaces up, then adds addresses. Only the dummy and bond steps ask for a pair.
- [ ] `internal/component/iface/operation.go`, `internal/component/iface/config_bond_verify.go` - a commit on a running router is split into operations. An address on an interface that the configure operation makes, an Ethernet port included, is added by that operation. An address on a dummy, or on a port the configuration already had, is added by an operation of its own, before the configure operation and so before any pair step. A bond member is an Ethernet port.
- [ ] `internal/plugins/fib/vpp/routesource.go` - Ze's routes go under the source `ze-fib-vpp`, registered with priority `0x80`. A source VPP already holds under that name is used as it is.
- [ ] `internal/plugins/fib/vpp/srv6.go` - an SRv6 route is a steering entry of VPP, which VPP keeps under its own source `FIB_SOURCE_SR`.
- [ ] `internal/component/l2tp/pppoe/dataplane/vpp/api_routes.go` - subscriber routes go under the source `ze-pppoe`, priority `0x80`, registered when a session needs it.
- [ ] `internal/plugins/static/vpp/backend.go` - the static routes of a named table go under VPP's API source, `0x80`. Those of the main table do not come here: the system RIB gives them to `fib-vpp`.
- [ ] `internal/component/iface/config_sysctl.go`, `internal/component/sysctl/register.go`, `internal/component/sysctl/sysctl.go` - the interface component hands `autoconf` and `accept-ra` to the sysctl component as an event. That component writes them in the namespace Ze runs in, and in no other. `setDefault` returns the error of a write, and the handler of the event only logs it. For a device that is missing it returns no error and waits.
- [ ] `internal/component/vpp/process_peer_linux.go` - `captureProcessWitness` holds a kernel handle of the process at the other end of VPP's API socket. Nothing asks in which network namespace that process runs.
- [ ] `internal/component/bgp/reactor/reactor.go` - `startMultiListeners` opens a listener for each local address that accepts connections, and the first refusal stops the start of BGP.
- [ ] `internal/component/bgp/reactor/reactor_iface.go` - `handleAddressAdded` opens the listeners of an address that appears, and keeps trying one that Linux cannot bind yet.
- [ ] `internal/core/network/addresses.go`, `internal/core/network/network.go` - the registry through which BGP learns of address changes, filled by the kernel interface backend, and the listener, which binds in the namespace Ze runs in.

**Behavior to preserve:**
- An explicit non-empty `vpp.lcp.netns` keeps its name through parsing, validation, `startup.conf`, pair creation and readback. It keeps its `doctor-vpp-lcp-netns` findings and their text, unless it names the namespace Ze runs in: then there is no such finding ("The namespace").
- `vpp.lcp.enabled false` makes no pair, writes no `linux-cp` or `linux-nl` section and gives no LCP finding.
- A BGP local address that the configuration gives to no interface still stops the start and still refuses a reload, with today's error.
- With the Linux kernel backend nothing changes, except the wait for an IPv6 address in duplicate address detection (AC-13).
- A dummy and a bond get their pair as today, also from a VPP that runs in another network namespace than Ze, and a pair VPP refuses for one of them still fails the commit. One case is new: Ze asks for no pair when another Linux device has the name ("Which interfaces get a Linux side").
- A configuration that started and forwarded before the change starts and forwards after it. One is refused instead: a WireGuard interface on VPP with no `source-address`. Its tunnel never came up ("WireGuard: the address VPP sends from").
- SRv6 steering hides the IP route of its prefix, whether Ze or Linux gave that route.

**Behavior to change:** the Design section below, item by item.

## Design

### The namespace

An omitted `vpp.lcp.netns` means the empty name, in the YANG default, in `ParseSettings` and in `checkVPPLCPNetns`. Ze then names no namespace to VPP. A VPP that Ze starts makes the TAPs in its own namespace, which is Ze's.

| The operator's file says | What happens after the upgrade |
|--------------------------|--------------------------------|
| nothing about `netns` | The TAPs move to Ze's namespace when VPP next starts |
| `netns dataplane`, or another name | The TAPs stay there, and so does the warning, unless Ze runs in that namespace. When Ze can open it, ports, VLANs and tunnels newly get a Linux side there, and the devices of dummies and bonds stop listening to router advertisements ("Linux must add nothing of its own"). IPng runs its daemons this way |
| `netns ""` | The TAPs stay where they are. Ports, VLANs and tunnels newly get a Linux side beside them |

An operator can also give VPP a default namespace outside Ze: in a `startup.conf` Ze does not write (`vpp.external true`), or with the command `lcp default netns` in the file `vpp startup-cli-file` names. VPP then puts the TAPs there. An empty setting asks for no namespace, so no reported name contradicts it: Ze accepts the pair, readback returns the reported name, and PPPoE opens its device there. BGP still cannot bind there, and `ze doctor` says so ("What `ze doctor` says").

**An empty name means VPP's namespace, which need not be Ze's.** A VPP that Ze starts as its own process runs where Ze runs. A VPP that Ze did not start can run elsewhere, such as in a systemd unit that has a network namespace of its own. With no default, that VPP reports an empty name too, and its TAPs are where Ze cannot see them.

**In this spec, "a VPP that Ze did not start" is always Ze's own build of VPP, in a systemd unit that Ze can drive** (`vpp.external true`). Thomas's rulings of 2026-12-24 accept no other VPP. How Ze recognizes its own build, drives the unit and refuses another VPP belongs to `plan/post-release/features/spec-vpp-embedded-runtime.md` and `plan/post-release/features/spec-vpp-failure-lifecycle.md`. This spec adds none of that.

So before Ze makes pairs, it settles where they would go:

1. A name in the setting is the namespace. With an empty setting, Ze asks VPP for its default (`lcp_default_ns_get`), and a name in the answer is the namespace.
2. With no name at all and a VPP that Ze started, the namespace is Ze's own.
3. With no name and a VPP that Ze did not start, Ze compares its own namespace with that of the process at the other end of VPP's API socket. Ze already holds a kernel handle of that process, which cannot come to mean another one, and asks the kernel for the process's network namespace through it. A kernel older than Linux 6.11 has no such request. There Ze reads `/proc` by the process's number, and then checks through the handle that the process still runs. Two namespaces are the same when their device and inode are the same.

| The pairs would go in | A port, a VLAN or a tunnel | A dummy or a bond | What `ze doctor` says |
|-----------------------|----------------------------|-------------------|-----------------------|
| Ze's own namespace, by its name or with no name | gets its Linux side | gets its pair as today, and the settings of "Linux must add nothing of its own" | nothing about the namespace |
| another named one, which Ze can open | gets its Linux side there | the same | `doctor-vpp-lcp-netns` |
| a named one that Ze cannot open | none, no request is sent, and it forwards as today | asks for its pair as today, and Ze changes nothing in Linux | `doctor-vpp-lcp-netns`, and `doctor-vpp-lcp-pair` for each port, VLAN and tunnel |
| VPP's own, which is not Ze's | none, no request is sent, and it forwards as today | gets its pair as today, and Ze changes nothing in Linux | `doctor-vpp-lcp-netns`: VPP runs in another network namespace, so BGP cannot bind there. The remedy is to run both in one, by taking the network namespace out of the unit of VPP |
| VPP's own, and Ze cannot tell whether that is its own | the same | the same | `doctor-vpp-lcp-netns`: Ze cannot tell, and why |

- **A name for the namespace Ze runs in gives no `doctor-vpp-lcp-netns` finding,** whether the operator wrote it or VPP reported it, and `host` and `root` are no exception. Every other written name keeps the findings and the text of today. The check needs no connection to VPP: on Linux it compares the file `/var/run/netns/<name>` with the network namespace of its own process, by device and inode. It cannot compare when the file is absent or cannot be read, or on another system than Linux. It then gives the finding of today. The answer is about the process that runs the check, so `ze doctor config <file>` has to run in the namespace where Ze will run.
- **Why a port gets no Linux side there:** one in a place Ze cannot reach serves neither BGP nor any other service of Ze, and Ze could not see whether its name is in use, nor stop router advertisements. An operator who wants one for another daemon in that namespace makes it by hand as today, and Ze keeps it.
- **One name can mean two namespaces.** When Ze and VPP do not see the same files, each can have its own `/var/run/netns/dataplane`. So after VPP has made the pair of a port or a tunnel, Ze looks in the namespace it opened for a device with the name and the index that VPP reports. When there is none, Ze looked in the wrong place. It removes the pair, and the port is one that gets no Linux side.
- **PPPoE does not change.** It already checks the name and the index of the device it opens, so it refuses a pair that is not in the namespace it looks in.

### Which interfaces get a Linux side

With `interface backend vpp` and `vpp lcp enabled` (the default), Ze asks for a pair for every enabled interface of the configuration that can hold an address:

| Interface | Linux side | Linux name |
|-----------|------------|------------|
| Ethernet | TAP | the interface's name in the configuration |
| VLAN unit | VLAN device on the parent's TAP | the parent's Linux name, a dot, the VLAN id |
| Dummy, bond | TAP, as today, unless the name is in use | the interface's name |
| VXLAN and other tunnels that carry Ethernet | TAP | the interface's name |
| GRE, IPIP and WireGuard | TUN, because VPP refuses a TAP on an interface that carries no Ethernet | the interface's name |
| Bond member, mirror destination | none: it carries another interface's traffic and holds no address | - |

A bridge needs no row: the configuration refuses `interface bridge` on the VPP backend.

- **The name comes from the configuration.** An Ethernet entry `wan0` with `os-name` names its VPP device by the selector, and its TAP is `wan0`. An operator then finds the same name in `ip link` as in the configuration.
- **A name VPP cannot give a device gets no Linux side.** VPP takes 1 to 15 characters, each a letter, a digit or one of `-`, `_`, `%`, `@`, `:` and `.`. The configuration refuses an interface name of more than 15 characters, whatever the kind, so only a VLAN can exceed the length: its Linux name is the parent's name, a dot and the id. It does not refuse every character VPP refuses, so that can happen on any kind. Ze sends no request for such a name, and `ze doctor` names it ("A port that gets no Linux side").
- **A name that is in use is left to its owner.** VPP does not check the name: it can join a TAP that exists, and it takes any existing device as the Linux side of a VLAN. The device of a port that Linux keeps, such as one VPP opens with `af-packet` or a Mellanox port, has the name the operator is likely to give the entry. A Linux host often has a `dummy0` or a `bond0` of its own too, and with `netns` omitted the TAP of a dummy or a bond now goes beside it. So before Ze asks for any pair, it looks in the namespace the pair would go in ("The namespace") for a device of that name. When there is one, Ze asks for no pair, whatever the kind of the interface. VPP still makes the interface, with its addresses, and it forwards. The commit succeeds, and `doctor-vpp-lcp-pair` names both. An entry with another name gets its Linux side, for an Ethernet port with an `os-name`.
- **The device of the interface's own pair is not a name in use.** Ze reads the pairs VPP holds first. A device that has the name and the index VPP reports for this interface is the TAP VPP made for it earlier, and the pair is kept.
- **The look is part of the pair request in the VPP interface backend,** so every caller has it: the apply, the recreation of a dummy or a bond, and the undo. An interface with no pair has no record, so its removal asks VPP for nothing. Where Ze cannot open the namespace it cannot look: a port gets no pair there, and a dummy or a bond asks for its own as today.
- **A VLAN added to an interface that already has its Linux side is the exception.** With `auto-subint` on, VPP makes the VLAN's Linux side by itself as soon as the VLAN exists, and would take the device that has the name. So Ze looks before it makes the VLAN, and fails that commit when the name is in use. What ran before the commit keeps running.
- **A tunnel accepts packets of TTL 1.** An external BGP session sends them. VPP hands them to the TUN also when other pairs exist, and Ze sends VPP no request for it. That was measured for IPIP over IPv4 (A-9), and for GRE, WireGuard and IPIP over IPv6 (A-11). WireGuard also needs routes in VPP ("WireGuard: a route in VPP to each peer"). `bgp-over-tunnel` proves all of them with BGP.
- **A VXLAN tunnel names VPP's `ethernet-input` node.** The request that makes the tunnel carries the number of the node that gets the packets out of it. With 0, VPP drops them all. With "unset", they go to bridging, which serves no address on the tunnel. So Ze asks VPP for the number of `ethernet-input` and sends that. A tunnel an earlier Ze made without it is made again (the Facts row on `vxlan_add_del_tunnel_v3` in `docs/research/vpp-deployment-reference.md`).
- **`vpp lcp auto-subint` keeps its meaning.** When it is true, Ze asks for the pair of each VLAN by name. A pair VPP already made by itself has the same name, and is kept. Asking makes a failure visible, where VPP's own step hides it. When it is false, a VLAN gets no Linux side.
- **A pair somebody else made on a port is kept.** An operator can have made one by hand for PPPoE, under another Linux name. On an interface Ze did not make, Ze uses that pair, logs its name, and never deletes it. On a dummy, bond or tunnel, which Ze made, another name is refused as today.

### A port that gets no Linux side

Today Ze asks for no pair on an Ethernet port, a VLAN or a tunnel, so a router can forward over them where no pair can be made. That router must forward after the upgrade too. So on these three kinds a pair that cannot be made never fails a start, and fails a commit in two cases only: a VLAN whose name is in use on a port that has its Linux side (above), and a VPP that does not answer (below). Otherwise the interface keeps its state, its addresses and its forwarding, it has no Linux device, and `ze doctor` names it. A dummy and a bond ask for a pair today, and one that VPP refuses fails the commit as today. For them only a name in use is handled as for a port, because the new default can bring their TAP to a namespace where that name is taken.

| What stands in the way | What Ze does on a port, a VLAN or a tunnel | Finding |
|------------------------|--------------------------------------------|---------|
| The namespace has a name, and Ze cannot open it, because it does not exist or only VPP can see it | No request is sent | `doctor-vpp-lcp-pair`, fix `ip netns add <name>` with a VPP that Ze starts, otherwise `ze show diagnostic doctor-vpp-lcp-pair` |
| VPP runs in another network namespace than Ze and names none, or Ze cannot tell | No request is sent | `doctor-vpp-lcp-netns`, once for all of them ("The namespace") |
| The device VPP reports is not in the namespace Ze opened, or one of the two kernel settings cannot be written | Ze removes the pair it has just made | `doctor-vpp-lcp-pair`, with the reason |
| A VPP that Ze did not start, of Ze's own build, does not load `linux_cp_plugin.so`, because the `startup.conf` of its unit leaves it out | Ze asks once whether VPP has the request, then makes no pair on any of them | `doctor-vpp-lcp-plugin`, as today. Its text no longer says that every commit fails |
| The Linux name of a VLAN has more than 15 characters, or the name of any of the three kinds has a character VPP refuses | No request is sent | `doctor-vpp-lcp-pair`, from the configuration, so `ze doctor config <file>` shows it before the upgrade |
| A Linux device already has the name | No request is sent, and the device is not touched. A dummy and a bond do the same | `doctor-vpp-lcp-pair`. It names both, and the remedies: another name for the interface in the configuration, or the removal of a Linux device that nothing uses |
| The parent of a VLAN has no Linux side | No request is sent for the VLAN | Named in the finding of the parent |
| VPP refuses for another reason | No pair, the interface forwards | `doctor-vpp-lcp-pair`, with VPP's answer |
| VPP does not answer | The commit fails, as every request without an answer does today: Ze cannot know what VPP did. At a start the interface apply is tried again when VPP connects | As today |

- **Ze tries again** at each commit and each time it connects to VPP. The finding clears when the pair is made or the interface leaves the configuration.
- **The finding is a warning.** One finding can be an error: a name that is too long or holds a character VPP refuses, on an interface that has the local address of a BGP neighbor. It is judged from the configuration, which holds both. Every other one comes from the running daemon, where the interface backend does not know the BGP neighbors. There `doctor-bgp-listener-down` is the error. A neighbor that only Ze connects to has no listener, so for it the warning stands alone.
- **A commit on a running Ze does not wait for such an address, and a start does.** While Ze runs, the interfaces no longer owe the address when their apply has ended, so a commit that adds a peer on it is refused as today. At a start the interface component goes on owing the address until every plugin is ready. A VPP that is already up lets the interface apply end before BGP opens its listeners, and without this rule BGP would then refuse to start. BGP runs with its other peers, and the listener that waits goes on waiting after the start. `doctor-bgp-listener-down` names the address, and the finding of the table above says why it does not come. The same holds for the address of a dummy or a bond whose pair is in a namespace Ze does not run in, or that has no pair because its name is in use.

### When the pair is made

One new step of the interface apply makes the pairs. It runs after members are released and added and VLANs exist, and before MPLS input, admin state and addresses. Then:

- VPP copies each address to the TAP while Ze waits for VPP's answer to the address request, so Linux holds the address when that request returns.
- VPP copies MPLS input to the TAP in either order, so that step needs no place of its own and stays where it is, after the pair.
- VPP makes a VLAN interface down, and drops what arrives for it until it is up. So Ze sets a VLAN up as soon as it has made it, before it asks for its pair, and the Linux device is up with it. The first apply after a start also sets up a VLAN that an earlier Ze left down.

Its counterpart, which removes the pairs an interface must no longer have, runs before members are added, because VPP takes no bond member that has a pair. The step for dummies and bonds stays where it is.

**An interface that already has addresses** when its pair is made is the exception, because VPP does not copy those. There are three cases:
- A commit gives a new dummy its address, or gives a new address to a port that leaves a bond. The commit adds that address by an operation of its own, before the operation that makes the pair.
- Ze is upgraded beside a VPP that keeps running (applies when C-21 of `plan/post-release/features/spec-vpp-failure-lifecycle.md` keeps the running unit VPP across an upgrade rather than restarting it).
- LCP is turned on in the `startup.conf` of a systemd unit running Ze's own VPP (`vpp.external true`).

In each, after the pairs are made, and only when a newly paired interface held an address in VPP and `vpp lcp sync` is true, Ze sends VPP the command `lcp lcp-sync on` over the API request `ExecuteStartupCLI` uses. VPP then copies the state of every pair. The command changes no setting, because sync is already on.

**Linux must add nothing of its own.** The configuration refuses `autoconf` and `accept-ra` on VPP. A TAP takes the kernel's default, which can accept router advertisements. VPP v26.06 keeps the multicast advertisements a paired port receives, so the TAP gets none. This was measured on 2026-12-24: FRR sent 24, VPP counted 18 as received, and the Linux namespace of the TAP counted 0. The two settings are therefore a guard and not the thing that stops the advertisements today. Ze keeps them, because the refusal of the configuration must hold on the device too, and not rest on what one version of VPP passes to Linux. A default route learned from an advertisement would steer the router's own packets, and would reach VPP wherever Ze has no default route of its own, on a port that had no TAP before the upgrade. So Ze turns both off on each Linux side it made, before the interface goes up, in each namespace it can reach. The apply waits for the result:

| The TAP is in | How Ze writes the two settings |
|---------------|--------------------------------|
| the namespace Ze runs in | by a call to the sysctl component that returns its error. The call sets the same default as today's event does, so an operator's own `sysctl` setting still wins, and a device that is made again gets its values again |
| another namespace | the VPP interface backend writes them from a worker that enters that namespace and is then discarded, as PPPoE already does to read a device there. The sysctl component cannot: it writes where Ze runs |

- **Why not the event.** The interface component sends its other settings to the sysctl component as an event. A write that fails is then only logged, and the apply never learns of it. The new call crosses a registry in `internal/core/sysctl`, beside the write guards: the sysctl component registers the function, and the interface component calls it. A device that is missing counts as a failure here, because the pair was just made. When nothing is registered, no operator setting can apply either, and the worker writes in Ze's own namespace too.
- **Each write is read back.** The value must be off, or be the operator's own.
- **What the lab can prove.** An advertisement reached VPP, both settings read 0 on the TAP, and the TAP has no address or default route it was not given. It cannot prove that the settings stop an advertisement, because none reaches the TAP.
- **A kernel with no IPv6** has neither setting, and learns nothing. Ze writes nothing there, and that is no failure.
- **When a write fails on a port, a VLAN or a tunnel,** Ze removes the pair it has just made, and the interface is one that gets no Linux side.
- **When it fails on a dummy or a bond,** the pair stays, because it works today without the two settings. `doctor-vpp-lcp-pair` says that the device can still learn an address or a route from a router advertisement.

### Removal, reload and restart

| Event | What Ze does |
|-------|--------------|
| A dummy, bond, tunnel or VLAN leaves the configuration | The pair goes before the interface, as today |
| An Ethernet port leaves the configuration or is disabled | VPP keeps the port. Ze removes the pairs of its VLANs, then its own. The other order can make VPP delete the VLANs themselves, because Linux removes them with the TAP and `linux-nl` follows Linux |
| A port becomes a bond member or a mirror destination | Its pair goes before it is added |
| A port leaves a bond, or is a mirror destination no longer | It gets its pair in the same apply |
| A commit fails | The undo removes only a pair the same apply made, and makes again only a pair the same apply removed |
| VPP refuses to delete a pair, or does not answer | Ze keeps its record, so a later delete finds the pair. "No such pair" counts as deleted |
| Ze restarts beside a running VPP | On connecting, Ze reads every pair and records those of the interfaces it knows. Membership checks, name collisions and deletes then work as before the restart |
| VPP restarts | Its TAPs go with it. BGP closes the listeners of the lost addresses, Ze applies the configuration again, and the listeners open again. Both steps exist |

### BGP waits for an address the interfaces still owe

The interface component knows the addresses its configuration gives to interfaces, and which of them are in place. It answers one question through a registry in `internal/core/network`, beside the address watcher: "is this address still owed?" An address is owed from the moment a configuration that holds it is accepted, or its commit starts, until the interface apply for that configuration has ended well. The address of an interface that got no Linux side, or got one outside Ze's namespace, is not owed after that, with one exception: at a start it stays owed until every plugin is ready, so BGP finds it owed whichever of the two is first. BGP asks when Linux refuses to bind because no device holds the address.

| Linux answers "no device holds this address", and | BGP |
|---------------------------------------------------|-----|
| the interfaces still owe it | waits. The peer is configured, the listener opens when the address appears |
| the address table holds it, in duplicate address detection | waits the same way |
| neither, or nothing registered an answer | refuses, as today |

- BGP applies the same table at the start and when a reload adds a peer, because a commit can add an address and its peer together. The answer differs for the address of an interface with no Linux side where Ze runs: a start still owes it, so the listener waits, and a commit does not once its interface apply has ended, so the peer is refused ("A port that gets no Linux side"). A listener that already waits is not closed when the address stops being owed.
- A listener that waits is recorded as a refused one is today, so `ze doctor` reports `doctor-bgp-listener-down` until it opens. The message says that the address is configured and not in place yet.
- BGP's address watch acts on addresses that are new to it. An address in duplicate address detection was in the table BGP read first, so BGP MUST take the address of a waiting listener out of what it has acted on. Without that the listener never opens.
- With the kernel backend the addresses are in place before BGP starts, so nothing is owed and nothing changes.
- An essential service is not cut down: BGP runs with its whole configuration, and the interface it waits for is reported by its own findings when its apply fails.

### Ze's routes win in VPP

`ze-fib-vpp` is registered with priority `0x10`. VPP prefers the lower number, and between two sources of one priority the one registered first. From the most preferred:

| Priority | Source |
|----------|--------|
| `0x03` | VPP's own interface routes. They stay ahead of Ze's |
| `0x10`, built in | SRv6 steering. It stays ahead of Ze's IP routes |
| `0x10`, registered when VPP starts | `lcp-rt`: Linux routes typed by hand, and those of protocol `static`. A route counts when it goes through a TAP, and a `blackhole`, `unreachable` or `prohibit` route always counts, because it goes through no interface |
| `0x10`, registered when Ze connects | `ze-fib-vpp`, after this change: every route the system RIB selects for the main table, Ze's static routes among them |
| `0x11` | `lcp-rt-dynamic`: every other Linux route, from DHCP, router advertisements, another routing daemon, and the copies `fib kernel` gives Linux |
| `0x80` | API clients: PPPoE's subscriber routes (`ze-pppoe`), and the static routes of a named routing table, which the static plugin writes itself. `ze-fib-vpp` is here today |
| `0x81` | the VPP command line |
| `0x90` | `ze-wireguard`, new: the routes to WireGuard peers |
| `0xb0` | DHCP |

**No priority is ahead of every Linux copy and behind steering,** because VPP gives both `0x10`. At `0x0f` an IP route would hide steering: while a prefix changes between an IP route and SRv6, and after a restart that left an IP route behind, Ze would send service traffic without its SRv6 header. So Ze takes `0x10`, and one kind of Linux route stays ahead of Ze's: a route somebody wrote in Linux by hand. There are two forms:

- **A route through a port.** VPP forwards by its next hop.
- **A `blackhole`, `unreachable` or `prohibit` route.** Administrators write these to protect the host itself. No interface is in the route, so VPP copies it whatever its purpose, and then drops the traffic it forwards for that prefix too. Until now such a route reached VPP only from the namespace `dataplane`. After this change VPP hears those of the namespace Ze runs in, from the first pair on.

Preferring a static route to a learned one is the usual order between protocols, but Ze did not choose that route. `ze doctor` therefore names each prefix where it happens, with its table and what VPP does with it, in `doctor-fib-vpp-linux-route`. The fix is `ip route del <prefix>`. That does not last for a route that systemd-networkd or netplan writes from its own configuration, so the message says to remove the route there too. A discard route that another daemon wrote is behind Ze's routes, like every other route of a daemon.

- **PPPoE:** `ze-pppoe` stays at `0x80`, now behind `ze-fib-vpp`. Today the two share a priority and the first to register wins. That is `ze-fib-vpp`, which registers when Ze connects, where `ze-pppoe` registers when a session first needs it. So the usual order does not change, and no longer depends on time.
- **Ze's static routes of the main table** go through the system RIB to `fib-vpp`, so they move to `0x10` with the learned routes. Only the static routes of a named routing table keep VPP's API source, and a Linux route of that same table is still ahead of them (Known Limitations).

This is choice (a) of the VPP part of `plan/post-release/features/spec-vrf.md`. `linux-nl` stays loaded, so it keeps opening VPP to the multicast that OSPF and VRRP need: when an address appears on the TAP of a pair, it makes VPP accept `224.0.0.0/24`, or `ff00::/8`, on the paired interface. The choice holds whether Ze spawns VPP itself or delegates starting Ze's own VPP to a systemd unit, whatever that unit's `startup.conf` says, which choice (b), leaving the plugin out, does not.

- VPP fixes the priority of a source when it is registered. A VPP that kept running across the upgrade (applies when C-21 of `plan/post-release/features/spec-vpp-failure-lifecycle.md` does not restart the unit at upgrade) keeps `0x80` until it restarts. Ze reads the priority with the source, and `ze doctor` reports the older one with the restart that clears it.
- For a prefix that Ze has no route for, a Linux route through a TAP still reaches VPP. That is wanted: it is what an operator who runs another daemon beside Ze expects.

### The way back to the neighbor

Linux sends BGP's packets, so Linux needs a route to the neighbor.

- **Neighbor on the port's subnet:** the address on the TAP gives Linux that route. The default configuration is enough.
- **Neighbor further away,** a loopback peer for example: Linux has no route, and would use the management port's default route. The operator writes `fib kernel` beside `fib vpp`, and Ze then gives Linux its routes too. Thomas's ruling of 2026-11-23 accepts that pair of blocks for the router's own traffic.
- `ze doctor` warns when the configuration has a BGP neighbor outside every configured interface prefix, on VPP, with no `fib kernel`. The warning names the neighbors, and its fix is `set fib vpp` and `set fib kernel`.

### WireGuard: a route in VPP to each peer

A GRE or IPIP tunnel has one far end, so VPP sends it whatever Linux writes to the TUN. A WireGuard interface can have many peers, so VPP looks up a route instead. The only one is the route of the interface's own prefix, and VPP treats that as the prefix of a LAN: it would first ask for the neighbor's address there. WireGuard has nothing that answers, so the packet is dropped. VPP ties an address to a peer only when some route has that address as its next hop.

**This is a defect today, without BGP.** Traffic that the router forwards to a peer's tunnel address looks up the same route, so VPP drops it too. That follows from the VPP source and was not measured. On Linux the prefix of the interface is enough. The fix therefore does not depend on `vpp lcp enabled` (AC-26).

The VPP interface backend adds the missing routes, because it alone holds both the addresses and the peers of the interface:

| Question | Answer |
|----------|--------|
| Which addresses | For each enabled peer, the part of its `allowed-ips` that lies inside a prefix of the interface. With `10.0.0.1/24` on the interface, a peer with `10.0.0.2/32` gets that route |
| `allowed-ips` that hold the whole prefix, such as `0.0.0.0/0` | Two routes, one for each half of the interface's prefix. A route for the prefix itself would stay hidden behind VPP's own |
| The path | The WireGuard interface, with an address of the route's prefix as the next hop that is not Ze's own. VPP finds the peer by that address. A half with no such address needs no route |
| `allowed-ips` outside the interface's prefixes | No route, as on Linux: the operator or a protocol gives it |
| Under which source | One of its own, `ze-wireguard`, at priority `0x90`, in the VPP table the interface is in |
| Another route for the same prefix, from the operator, a protocol, Linux or `vppctl` | That one wins, because each of them has a lower number. Ze's comes back into use when the other goes. This is what happens on Linux, where a route to one address is ahead of the interface's prefix |
| When they change | After each change of the peers or the addresses, Ze compares the wanted routes with those it holds, and sends only the difference. A route goes before its peer, its address or the interface does |
| After a Ze restart | On connecting, Ze reads the routes of `ze-wireguard` back, keeps the wanted ones and removes the others |
| A route VPP refuses | The apply fails with VPP's answer, as for a refused peer |

### WireGuard: the address VPP sends from

**This is a second defect of today, found by the lab.** Ze makes the interface with no source address. VPP then sends the handshake from `0.0.0.0`, so no tunnel ever comes up (also when the peer initiates the handshake and the VPP peer has no endpoint, measured on VPP v26.06 in the Facts of `docs/research/vpp-deployment-reference.md`). Linux chooses the address by its routes, and VPP does not. The operator names it with a new leaf, for example `interface { backend vpp; wireguard wg0 { listen-port 51820; source-address 192.0.2.1; } }`. The leaf is defined in the `ze_vpp`-gated module `internal/plugins/iface/vpp/yang/ze-iface-vpp-conf.yang` augmenting `/iface:interface/iface:wireguard` (imported only via `internal/component/plugin/all/all_ze_vpp.go`), so builds compiled without `ze_vpp` do not carry it at all.

| Question | Answer |
|----------|--------|
| When it is required | Always under `backend vpp` (even when peers initiate the handshake, because without `src_ip` VPP sends from `0.0.0.0` and no handshake completes). A configuration without it is refused at commit, reload, `ze config validate`, and startup config load (at `ze start`, `excludeInvalidServiceBlocks` returns this unscoped `interface` refusal, so Ze falls back to the last accepted configuration recorded on the router under `doctor-config-rescue` and exits 1 only when no valid earlier configuration is recorded), with the command that sets it: `set interface wireguard <name> source-address <address of this router>` |
| Which addresses are refused | The unspecified address, a multicast address, and an IPv4 address in IPv6 form |
| Endpoints of the enabled peers | Of the family of the source, because VPP keeps one address for the interface. Two families need two interfaces |
| What is not judged | An inactive interface, and an inactive or disabled peer |
| A change of the address | The interface is made again |
| `backend kernel` | Refuses the leaf (via `ze:backend "vpp"` on a `ze_vpp` build, and as an unknown field on a build without `ze_vpp`), because it would have no effect |

There is no `auto`: Ze does not choose the address ("Alternatives set aside").

### What `ze doctor` says

| Case | Finding |
|------|---------|
| A default configuration | None about the namespace |
| An explicit name of the namespace Ze runs in | None about the namespace |
| Any other explicit name, or one Ze cannot compare with its own | `doctor-vpp-lcp-netns`, as today |
| The setting is empty, and VPP reports a pair in a namespace Ze does not run in | `doctor-vpp-lcp-netns`, warning, from the running daemon: it names the TAP and the namespace, and says that a file VPP reads at its start gives VPP that default. Ze compares the two namespaces as files, so it is silent when Ze runs there. When the read fails, it says that it cannot tell |
| The setting is empty, VPP names no namespace, and VPP runs in another one than Ze, or Ze cannot tell | `doctor-vpp-lcp-netns`, from the running daemon, one finding for all interfaces ("The namespace"). It is a warning |
| BGP cannot bind yet | `doctor-bgp-listener-down`, as above |
| A neighbor Linux cannot reach through VPP | `doctor-vpp-host-routes`, new, warning, from the configuration |
| Ze's routes have the older priority | `doctor-fib-vpp-source-priority`, new, warning, from the running daemon. Fix: restart VPP |
| A Linux route typed by hand hides a route of Ze in VPP, a `blackhole`, `unreachable` or `prohibit` route of the host included | `doctor-fib-vpp-linux-route`, new, warning, from the running daemon. It names the prefix, the table, and whether VPP forwards by the Linux route or drops the traffic. Fix: `ip route del <prefix>`. The message adds that a route systemd-networkd or netplan writes must also leave that configuration, or it comes back |
| A port, VLAN or tunnel gets no Linux side, a dummy or bond gets none because its name is in use, or a dummy or bond keeps one that can still learn from router advertisements | `doctor-vpp-lcp-pair`, new: a name fault from the configuration, any other from the running daemon. Fix: `ip netns add <name>` for a namespace that a VPP Ze starts does not find, otherwise `ze show diagnostic doctor-vpp-lcp-pair` |

### What waits for the VRF work

`plan/post-release/features/spec-vrf.md` builds on this and is not needed by it. This spec leaves it three fixed points: one step of the apply that makes every pair before the addresses it adds, the Linux name of each pair, and one priority for the routes of `ze-fib-vpp` in every VPP table. That spec then puts each TAP in the Linux VRF device of its instance between the pair and the addresses, gives each instance its tables, and binds listeners in them. The Ethernet and VLAN half of its AC-10 is met here, except for the per-table proof.

Its AC-9 is met in part only. It says that `fib-vpp` routes "are never overridden by `linux-nl`". After this spec, no route that Linux learned overrides one, and local multicast still arrives. A route somebody typed in Linux still does, a discard route included, because VPP has no priority between it and SRv6 steering. The static routes of a named table are behind every Linux copy of that table. That spec has to reword AC-9 to say so, or find another way (Owed corrections).

### What VPP does with a pair

Each statement is a dated row in the Facts of `docs/research/vpp-deployment-reference.md`, with the VPP function it was read in. A probe ran most of them on a real VPP v26.06 on 2026-12-24, and the status of each row says what was measured and what was only read. "Run by" names the assumption whose probe line or test runs it.

| What this design rests on | Run by |
|---------------------------|--------|
| With no default namespace, the TAP is in VPP's own | A-1 |
| VPP tells its default namespace before any pair exists, and tells an empty one when it has none, wherever it runs | A-12 |
| `linux-nl` makes VPP accept local multicast on a paired interface when an address appears on its TAP | `bgp-route-wins` (AC-15) |
| `linux-nl` copies `blackhole`, `unreachable` and `prohibit` routes of Linux, whatever their interface | `bgp-route-wins` (AC-15) |
| A new Linux device gets the MAC, MTU and link state of its VPP interface and no address. With `lcp-sync`, an address added or removed later reaches it before VPP answers | A-2 |
| `lcp lcp-sync on` copies the state and the addresses of every pair | A-3 |
| VPP offers Linux no checksum offload on the TAP, so Linux completes the checksum | A-4 |
| ARP replies and IPv6 neighbor advertisements reach both VPP and the TAP | A-4, by a session in each family |
| VPP keeps the multicast router advertisements a paired port receives, and the TAP gets none | `bgp-named-netns` (AC-18), measured on 2026-12-24 |
| VPP makes a VLAN interface down and drops what arrives for it until it is up. The Linux device takes the state the interface has when the pair is made | `bgp-session` (AC-16), by its sessions over the VLAN |
| A VXLAN tunnel hands its packets to the node whose number the request gives. Only `ethernet-input` serves an address on the tunnel | `bgp-over-tunnel` (AC-17) |
| TCP and UDP packets to the router's address that VPP does not serve itself go to the TAP. A packet from the TAP leaves by the paired port with no route lookup | A-4 |
| The order of the FIB sources, SRv6 included | A-5 |
| A TAP is refused on an interface without Ethernet, and a TUN is accepted | A-7 |
| A packet of TTL 1 for the router's address on a tunnel reaches its TUN, beside the pairs of other interfaces | A-9 for IPIP over IPv4, A-11 for IPv6, GRE and WireGuard |
| The connected prefix of a WireGuard interface reaches no peer. A route whose next hop the peer's `allowed-ips` hold reaches it | A-11, A-13 |
| A namespace VPP cannot open, or a name of 16 characters, fails the pair and touches nothing else | A-10 |
| VPP does not check whether a name is in use | Not run. Ze looks first, for every kind of interface, and asks for no name in use in a namespace it can open |
| MPLS input reaches the TAP whichever came first, the pair or the setting | The MPLS scenarios of `vpp-iface` |

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| LCP namespace leaf and parser | `internal/component/vpp/yang/ze-vpp-conf.yang` (`vpp/lcp/netns`), `internal/component/vpp/config.go` (`ParseSettings`) | Default `"dataplane"` | Extends: the default becomes empty |
| `startup.conf` writer | `internal/component/vpp/startupconf.go` | Omits `default netns` for an empty name | Reused unchanged |
| Pair creation and removal | `internal/plugins/iface/vpp/lcp.go` (`SetupLCPPair`, `RemoveLCPPair`) | One TAP pair by name, kept when VPP holds it | Extends: a TUN for an interface without Ethernet, a foreign pair on a port, and a record that outlives a refused delete |
| Read of one pair | `internal/plugins/iface/vpp/lcp_query.go` (`GetLCPPair`) | Refuses another namespace | Extends: under an empty setting it returns the reported namespace |
| Read of all pairs | `internal/plugins/iface/vpp/lcp_taps.go` (`lcpHostTAPs`) | Answers the TAP indexes | Extends: the same read answers the whole pair, for the record after a restart and for the runtime check |
| Restore after a restart | `internal/plugins/iface/vpp/kept.go` (`adoptKept`) | Restores deleters and bond members | Extends: restores the pair record |
| Pair step of the apply | `internal/component/iface/config_apply.go`, dummy and bond steps | Makes the pair with an undo | Extends: a second step for the other kinds |
| Interface role registry | `internal/plugins/iface/vpp/interface_roles.go` | A paired interface cannot be a member or a mirror destination | Reused: a port with one of those roles gets no pair, so no new conflict appears |
| BGP address watch | `internal/component/bgp/reactor/reactor_iface.go` (`handleAddressAdded`) | Opens a listener when its address appears | Reused, with the waiting address left as new |
| Refused listener finding | `doctor-bgp-listener-down` | Reports a configured listener with no socket | Reused for a listener that waits |
| Address watcher registry | `internal/core/network/addresses.go` (`RegisterAddressWatcher`) | Lets an interface backend serve BGP without an import | The new question takes the same shape beside it |
| Source of Ze's routes | `internal/plugins/fib/vpp/routesource.go` | Finds or registers the source | Extends: another priority, and the priority of a found source is read |
| WireGuard on VPP | `internal/plugins/iface/vpp/wireguard.go` (`ConfigureWireguardDevice`), `internal/plugins/iface/vpp/yang/` | Makes the interface and its peers, with no source address and no route; `internal/plugins/iface/vpp/yang/` already holds the `ze_vpp`-gated VPP interface YANG package | Extends: adds `source-address` in `ze-iface-vpp-conf.yang` augmenting `/iface:interface/iface:wireguard` under `ze_vpp` (absent from always-on `ze-iface-conf.yang` and builds without `ze_vpp`), passes it to VPP, and adds the routes to the peers |
| A FIB source of Ze's own | `internal/plugins/fib/vpp/routesource.go` (`openRouteSource`), `internal/component/l2tp/pppoe/dataplane/vpp/api_routes.go` (`routeSource`) | Each finds its source by name or registers it, and writes routes under it | Does not apply as code, because the interface backend can import neither. `ze-wireguard` follows the pattern, with the read back after a restart |
| SRv6 steering | `internal/plugins/fib/vpp/srv6.go` (`addSRv6Steer`), `docs/architecture/fib/fib-depth-4-srv6.md` | Hides the IP route of its prefix | Reused unchanged: Ze's IP routes stay behind it |
| Sysctl event | `internal/component/iface/config_sysctl.go` (`applySysctl`), `internal/component/sysctl/register.go` | Sets the kernel values of an interface where Ze runs, and only logs a write that fails | Does not apply to a new TAP, because the apply must learn of the failure. The event stays for every setting it carries today |
| Sysctl store | `internal/component/sysctl/sysctl.go` (`setDefault`) | Sets a default under the operator's own value, and returns the error of the write | Extends: the interface component reaches it by a call that gives the error back |
| Registry beside the known kernel settings | `internal/core/sysctl/guard.go` (`RegisterWriteGuard`) | Lets a component refuse a write without an import | The new call takes the same shape beside it |
| Identity of the VPP process | `internal/component/vpp/process_peer_linux.go` (`captureProcessWitness`) | Holds a kernel handle of the process at the other end of the API socket | Extends: the same handle answers in which network namespace that process runs |
| Worker inside a namespace | `internal/component/l2tp/pppoe/dataplane/vpp/prepare_linux.go` (`readControlLink`) | Reads one device in the pair's namespace | Does not apply as code, because the interface backend cannot import PPPoE. The new write follows its pattern |
| Plugin finding | `doctor-vpp-lcp-plugin` | Says that the apply fails without the plugin | Extends: true for dummies and bonds only, and the text says so |
| Command request of VPP | `internal/component/vpp/startup_cli.go` (`ExecuteStartupCLI`) | Runs the operator's file | Extends: the same request and checks also send one fixed command |
| `fib kernel` beside `fib vpp` | `docs/architecture/core-design.md`, Design decisions | Gives Linux Ze's routes | Reused unchanged |
| Real-VPP lab | `internal/le/test/deployment/vppifacescenarios.go` | Runs Ze against a real VPP in one container | Extends: scenarios with a second container for the neighbor |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | always | "Config is YANG-modeled, and `ConfigProvider` is its single authority" | agrees | The leaf keeps one YANG definition, and the parser and doctor take the same default |
| `ai/doors/system.md` | The core knows nothing, and everything registers | always | "BGP is a subsystem, and the engine has no BGP knowledge." | agrees | BGP asks a core registry about an address and never names VPP or the interface component |
| `docs/architecture/module-tiers.md` | The three tiers | `internal/core/network` | "Invert upward dependencies through core-leaf registries" | agrees | The interface component registers the answer to "is this address owed" |
| `standards/rfc/short/rfc4271.md` | Compliance Checklist | `internal/component/bgp/reactor` | "[RFC4271-8.2.1-2] [MUST] A BGP implementation MUST connect to and listen on TCP port 179 (§8.2.1)" | agrees | A listener that waits opens on port 179 when its address appears, and Ze still connects out meanwhile (AC-12, AC-16) |
| `standards/rfc/short/rfc4862.md` | Compliance Checklist | `internal/component/iface` | "[RFC4862-5.4.5-1] [MUST NOT] A tentative address that is determined to be a duplicate as described above MUST NOT be assigned to an interface (§5.4.5)" | agrees | BGP opens no listener on an address whose detection failed (AC-13). What VPP itself does for such an address does not change, and the summary records that gap |
| `docs/research/vpp-deployment-reference.md` | Network Namespace | modified by this spec | "Ze's `vpp.lcp.netns` is empty by default: Ze names no netns, and VPP creates the TAPs in its own, which is Ze's when Ze starts VPP." | agrees | Already updated in earlier commits of this spec to match Thomas's 2026-11-24 ruling: the page keeps `dataplane` as IPng's deployment and states Ze's empty default beside it |
| `docs/research/vpp-deployment-reference.md` | Network Namespace | modified by this spec | "When `vpp.lcp.netns` holds a name, the pair must be in that namespace. When it is empty, the answer carries the namespace VPP reports." | agrees | Already updated in earlier commits of this spec: an explicit name must match, and an empty setting returns the namespace VPP reports (AC-3) |
| `docs/research/vpp-deployment-reference.md` | Architecture | modified by this spec | "VPP interface (TenGigabitEthernet3/0/0) <---> Linux TAP wan0 (in Ze's netns)" | agrees | Already updated in earlier commits of this spec: the diagram and prose show which interfaces get a Linux side, the configured name, and Ze's namespace |
| `docs/research/vpp-deployment-reference.md` | TAP Interface Naming | modified by this spec | "LCP takes the name of the Linux device from the request for the pair, and refuses one over 15 characters. It never shortens a name." | agrees | Already updated in earlier commits of this spec: Ze sends the configured name, VPP refuses names over 15 characters without shortening them, and a refused name gets no Linux side with `doctor-vpp-lcp-pair` (AC-14) |
| `docs/research/vpp-deployment-reference.md` | Facts | modified by this spec | "In VPP v26.06 the source of the best route for a prefix is the one with the lowest priority, and between two sources of one priority the one registered first. VPP's interface routes are at 0x03, SRv6 steering (`FIB_SOURCE_SR`) at 0x10, API clients at 0x80, the command line at 0x81 and DHCP at 0xb0. SRv6 steering is built in, and `linux-cp` registers `lcp-rt` (0x10) and `lcp-rt-dynamic` (0x11) when its plugin starts, so a source that an API client registers at 0x10 is behind SRv6 steering and `lcp-rt` and ahead of `lcp-rt-dynamic`. `fib_source_add` always makes a new source, and no API message changes the priority of one." | agrees | This is the order the priority of Ze's routes is chosen from (AC-15, AC-22) |
| `docs/guide/vpp.md` | How the two halves fit together | modified by this spec | "A port, a VLAN or a tunnel still forwards, but BGP cannot use its addresses. A dummy or a bond fails the WHOLE apply at the binary-API layer" | agrees | Already updated in earlier commits of this spec: a dummy or a bond still fails the apply without the plugin, while a port, a VLAN or a tunnel keeps forwarding without its Linux side and `ze doctor` names the missing plugin (AC-23) |
| `docs/guide/vpp.md` | How the two halves fit together | modified by this spec | "`vpp.lcp.netns` is empty by default: ze names no namespace, and VPP creates the TAPs in its own." | agrees | Already updated in earlier commits of this spec to match Thomas's 2026-11-24 ruling |
| `docs/guide/vpp.md` | Every leaf, what it does, what it defaults to | modified by this spec | "Empty means that ze names none, and VPP creates the TAPs in its own namespace unless a file it reads at its start gives it another default." | agrees | Already updated in earlier commits of this spec: empty is the default, a VPP startup file can still set a default namespace (AC-4), and a name for Ze's own namespace gives no finding (AC-2) |
| `docs/guide/vpp.md` | Implementation status | modified by this spec | "The default `vpp.lcp.netns` is empty, so the TAPs of a VPP that ze starts are in ze's own namespace, and BGP works over its ports." | agrees | Already updated in earlier commits of this spec: the default is empty, BGP works over VPP ports by default, and network instances do not work with `backend vpp` |
| `docs/architecture/fib/fib-vpp-route-ownership.md` | The mark: a VPP FIB source of fib-vpp's own | modified by this spec | "`fib_source_add` (priority `0x10`)" | agrees | Already updated in earlier commits of this spec: the priority is `0x10`, behind VPP's interface routes and SRv6 steering and ahead of Linux routes copied by `lcp-rt-dynamic` (AC-15, AC-22) |
| `docs/architecture/fib/fib-vpp-route-ownership.md` | The sweep | modified by this spec | "Its steering would hide the leftover IP route, and nothing would remove that route later." | agrees | Ze's IP routes stay behind steering, which is why the priority is not `0x0f` (AC-22) |
| `docs/architecture/fib/fib-depth-4-srv6.md` | Ownership and restart | `internal/plugins/fib/vpp` | "VPP's IP dumps encode the best FIB source, not an ordinary API-source route hidden beneath SR steering." | agrees | An IP route is still hidden beneath steering, and Ze still infers nothing from a live route (AC-22) |
| `docs/architecture/static-routes.md` | A main-table route reaches the FIB through the Loc-RIB | `internal/plugins/fib/vpp` | "**A main-table route needs a FIB plugin, and the operator does not have to ask" | agrees | The static routes of the main table are routes of `fib-vpp`, so they move to `0x10` with the rest. Those of a named table do not change |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | One filter chain in each direction | `internal/plugins/iface/vpp` | "therefore accepts one filter chain in each direction, counted over the tables of" | agrees | The firewall does not change. The guide says that the one chain also filters what arrives for the router itself |
| `docs/architecture/behavior/peer-lifecycle.md` | What a refused listener tells the operator | modified by this spec | "One refusal is not returned. When no device holds the address, and the interfaces still owe it or IPv6 duplicate address detection still runs on it, the listener waits." | agrees | Already updated in earlier commits of this spec: every other bind refusal still fails the start or reload, while an owed or tentative address waits (AC-12, AC-13) |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "Ze excludes BGP route-flap dampening (RFC 2439)" | agrees | None is added |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "runs the first flip immediately, then coalesces bursts" | agrees | Re-advertisement does not change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "is the candidate family toward the peer whose answer changed" | agrees | Re-advertisement does not change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "is published by the watch fan-out, the configuration reload and the establishment" | agrees | The link scope and its reader do not change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "A commit that removes an address BGP uses is refused" | agrees | Owned and implemented by `spec-bgp-local-address-lifecycle`. AC-7 and AC-8 move or remove only interfaces whose addresses no BGP peer uses |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "The loss of its local address does not stop an established session" | agrees | Owned and implemented by `spec-bgp-local-address-lifecycle`. This spec changes only the listener wait for an address not yet delivered and neither stops established sessions nor adds or changes outgoing retries |
| `docs/architecture/doctor-and-health-checks.md` | The runtime phase: checks only the daemon runs | modified by this spec | "it never reads the tree as what the daemon runs" | agrees | No runtime finding of this spec reads the configuration tree or asks for the BGP neighbors. `doctor-vpp-lcp-netns` in the running daemon, for an observed namespace and for a VPP elsewhere, reads what VPP answers, the settings VPP was started with and the namespace of its process. `doctor-vpp-lcp-pair` reads the reason the interface backend recorded when it made no pair or could not write a kernel setting. `doctor-fib-vpp-source-priority` and `doctor-fib-vpp-linux-route` read the sources and routes VPP holds, and the routes `fib-vpp` holds. Nothing in the code gives a check outside BGP the running neighbors, so each of these is a warning. The error for a listener that is not open is BGP's own `doctor-bgp-listener-down`, which reads the live reactor |
| `docs/architecture/doctor-and-health-checks.md` | Every finding names the command that fixes it | modified by this spec | "Some causes have several remedies, and no one command clears them. The finding then names the command that prints the remedies, `ze show diagnostic <code>`, as `doctor-vpp-lcp-pair` does." | agrees | Already updated in earlier commits of this spec: `doctor-vpp-lcp-netns` and `doctor-vpp-lcp-pair` name `ze show diagnostic <code>` where no single command clears the cause |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | `internal/component/vpp` | "it warns and still starts VPP" | agrees | No resource check changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/vpp` | "the operator accepts that Ze may terminate and restart it" | agrees | Supervision does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/vpp` | "through a systemd unit, or by starting the binary directly" | agrees | The way VPP starts does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/vpp` | "Ze reconnects and can read the state it configured" | agrees | Ze now reads its pairs back too (AC-10) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/vpp` | "makes sure IGP and BGP peers are updated" | agrees | Failure reporting does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/vpp` | "Ze continues from where it is only through form (1) below" | agrees | No recovery timer changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/vpp` | "a systemd unit it drives does not restart VPP itself" | agrees | The restart path does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/vpp` | "a full readback of what it installed" | agrees | A pair reads back in the namespace VPP reports (AC-3) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/vpp` | "Ze updates IGP and BGP peers only then" | agrees | Withdrawal does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/vpp` | "Ze cannot be sure that an OS update will not change the unit's settings" | agrees | No unit setting is read |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/vpp` | "A second, separate limit then bounds the reconnect-and-verify attempt" | agrees | Neither limit changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/vpp` | "Form (1) adopts on the presence of data" | agrees | The read of the pairs restores a record and is no condition of adoption |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/vpp` | "The default values are proposed at design review" | agrees | No recovery limit changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/vpp` | "keeps retrying recovery with a growing backoff" | agrees | The retry does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/vpp` | "The VPP loss itself triggers no withdrawal" | agrees | No interface state or protocol timer changes. The TAPs go with VPP, as those of dummies and bonds do today; losing the local address on a TAP does not stop an established BGP session (dormant-peer handling is owned by `spec-bgp-local-address-lifecycle`) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/vpp` | "is reported, never refused or killed" | agrees | The process identity check does not change. Narrowed by the 2026-12-24 ruling below to Ze's own VPP started outside the unit |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/vpp` | "One package carries ze and the VPP files" | agrees | Packaging does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/vpp` | "a VPP at /usr/bin/vpp is never started in its place" | agrees | The choice of binary does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/vpp` | "that one version is used everywhere" | agrees | The design rests on v26.06 and needs no patch |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/vpp` | "by one path and with no setting that leaves it out" | agrees | Image contents do not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/vpp` | "nFPM stays the tool that assembles the package" | agrees | Packaging does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/vpp` | "The first release ships the Linux kernel data plane and carries no VPP" | agrees | This spec holds no release |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/vpp` | "Ze starts VPP only in a way that it controls: it spawns the process itself" | agrees | This spec adds no unmanaged VPP mode; "a VPP that Ze did not start" here is Ze's own VPP in a systemd unit Ze can drive |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/vpp` | "Who starts VPP and which VPP runs are two questions" | agrees | Accepts systemd-delegated starting of Ze's own VPP build and relies on no OS VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/vpp` | "On a Linux server the `ze` program carries Ze's VPP and the hashes of its files" | agrees | Packaging and extraction belong to `plan/post-release/features/spec-vpp-embedded-runtime.md`; not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/vpp` | "Without Ze's own VPP, Ze refuses to run the VPP backend" | agrees | VPP binary admission belongs to `plan/post-release/features/spec-vpp-embedded-runtime.md`; not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/vpp` | "A DEB, an RPM and every other package carry the same single `ze` program, with VPP inside it" | agrees | Packaging is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/vpp` | "Ze does not work with a VPP that is not its own: it reports it and does not use it" | agrees | This spec neither adopts nor programs a non-Ze VPP; refusing a non-Ze VPP belongs to `plan/post-release/features/spec-vpp-failure-lifecycle.md` and `plan/post-release/features/spec-vpp-embedded-runtime.md` |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/vpp` | "The time between two tries to start VPP doubles, up to a maximum that is not long" | agrees | Restart backoff belongs to `plan/post-release/features/spec-vpp-failure-lifecycle.md`; not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/vpp` | "After a withdrawal for repeated crashes, the VPP-backed interfaces come up in Ze's model only when VPP has stayed up for a wait" | agrees | Post-withdrawal return wait belongs to `plan/post-release/features/spec-vpp-failure-lifecycle.md`; not touched |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `internal/component/vpp` | "a live VPP that Ze cannot adopt is killed and restarted" | agrees | PPPoE recovery does not change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `internal/component/vpp` | "Using a new connection whose peer is not proven the same process" | agrees | Owner readback does not change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `internal/component/vpp` | "Adoption happens only inside the single VPP loss timer: a reconnect" | agrees | Adoption does not change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `internal/component/vpp` | "resolves on the VPP lifecycle's two recovery forms" | agrees | Neither form changes |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/plugins/iface/vpp` | "checks only the kernel capabilities it actually requires" | agrees | The new scenarios declare what they need |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/plugins/iface/vpp` | "End the historical 4.2 api-flow comparison" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/plugins/iface/vpp` | "Repair the scoped VPN helper startup race" | agrees | Not touched |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "claims every discovered device by default" | agrees | `ze init` does not change |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "takes only an explicit answer" | agrees | `ze init` does not change |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "are declarative through configuration editing and `commit`" | agrees | Pairs follow the committed configuration, and no command is added |
| `docs/architecture/provisioning/image-server.md` | Design decisions | `internal/component/iface` | "names the interfaces it listens on, one or several" | agrees | The image server still names its interfaces. The guide tells the operator which listeners a port now reaches |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/iface` | "Every engine operation names the message it carries" | agrees | No engine operation changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/iface` | "never drops events on queue overflow" | agrees | Event delivery does not change |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/iface` | "a plugin that only an optional dependency edge loads" | agrees | No dependency changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/iface` | "mints one internal, non-wire boolean grant" | agrees | No grant changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "Two host-side uses stay accepted" | agrees | The return route to a distant neighbor uses `fib kernel` beside `fib vpp`, as this row allows |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "by one verdict that is the same at each" | agrees | No data-plane verdict changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "Every data-plane selector names the plane it programs" | agrees | No selector changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | BGP policy does not change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "Egress export chains configure next-hop rewriting through one underlying" | agrees | BGP policy does not change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "are BGP engine steps compiled into" | agrees | BGP policy does not change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "use standard last-write-wins folding" | agrees | BGP policy does not change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "Egress-only next-hop modes" | agrees | BGP policy does not change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | BGP policy does not change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "is published through one queryable implied-filter seam" | agrees | No filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "The configuration of one service never makes `ze start` exit or refuse to start" | agrees | One BGP listener start refusal goes (AC-12). The new WireGuard `source-address` check (AC-27) is an unscoped original-tree validator under `interface`, which is an essential service (row of 2026-11-29 below), so `excludeInvalidServiceBlocks` refuses the configuration text at start rather than pruning `interface`; the earlier-configuration start path handles that refusal (row of 2026-12-24 below) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix" | agrees | Mismatch handling does not change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "hold for the additional services only" | agrees | BGP starts with its whole configuration; a listener waits only for an address the accepted configuration gives to an interface, and any other absent address still fails the start. `interface` is an essential service too, so `verifyWireguardSourceTree` refuses an invalid VPP WireGuard `source-address` as an unscoped tree validator rather than leaving `interface` out |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "Each plugin registers its own implied entry" | agrees | No registration of that kind changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "ze keeps only the management plane running" | agrees | Boot failure handling does not change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "Keep existing plugin failure handling" | agrees | Plugin failure handling does not change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "reaches the peers without the reactor lock" | agrees | That subscriber does not change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "choose their peers under the lock, release it, and then write" | agrees | No session write changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "is reported for the affected peers" | agrees | A waiting listener is reported for its peers, and BGP stays in service |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "retries every BGP neighbour whose effective definition requires re-establishment" | agrees | BGP reload does not change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "so the config editor adds, removes and places one member at a time" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/vpp` | "Table-0 MPLS ingress pushes flow through" | agrees | What the system RIB selects does not change, only the source priority in VPP |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "A BGP prefix-list entry may name an address group" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "Ze accepts by default a second BGP session whose neighbor presents a router-id" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "Ze never starts with a policy route" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration start path" | agrees | A waiting listener is no refused configuration, so no earlier version is run for it. A VPP WireGuard interface without a usable `source-address` (AC-27) is refused by `verifyWireguardSourceTree` through `excludeInvalidServiceBlocks` during startup config load, so Ze falls back to the last accepted configuration recorded on the router under `doctor-config-rescue` and exits 1 only when no earlier accepted configuration is recorded or that earlier version is refused too |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "we should use/store the hash of the yang we pre-compiled" | agrees | The cache is generated again from the changed module |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated file is added to Git |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "The interactive CLI and config editor follow shell key conventions" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "The settings a client gives feature X" | agrees | `vpp/lcp/netns` stays in VPP's module, BGP gains no VPP setting, and the VPP-only WireGuard `source-address` leaf is defined in `internal/plugins/iface/vpp/yang/ze-iface-vpp-conf.yang` augmenting `/iface:interface/iface:wireguard` (imported only via `internal/component/plugin/all/all_ze_vpp.go` under `ze_vpp`), never in always-on `ze-iface-conf.yang`, so builds without `ze_vpp` do not carry it at all |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Standardize all BFD clients on the BGP form" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "offers adoption when it opens" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "The adoption offer is by identity (account and origin)" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Adopting requires the `config set` permission" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Only the sessions of the same user and the same origin are offered" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "The config editor's session verbs are verb first" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "The allow and deny source lists of a service are checked by the service itself" | agrees | The lists work unchanged on connections that arrive by a TAP |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "WireGuard, whose socket the kernel holds" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "is Ze's one named list of addresses and prefixes" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "that names an empty address group is refused at commit" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "may stand alone in any address list and means nobody" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "is accepted and blocks nobody: writing `none` is explicit" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "is superseded where it refuses a blocking rule naming a group" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Every named definition a config references by `@name` lives under `policy`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "names each source of its members by the form of its entries" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "A list may name a defined empty group alongside other members" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "`interface-group` with `interface`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "is refused even beside usable literals or groups" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "The longest matching prefix wins across service" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Equal-length matches on both service lists deny access" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "requires a confirmed commit with automatic rollback" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "root against data-plane pruning at startup" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Investigate chained set lookups and XFRM marks" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "has at most one membership source among" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "accepts HTTP and HTTPS without a scheme warning" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "modifier for the complement of membership" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Refuse inversion on an empty placeholder or explicit `none`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "is narrowed under the Linux `nf_tables` limit" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "stay separate from unary `address-group` so BGP prefix-lists" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "The two 2026-12-18 rows above are superseded" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "When the same YANG structure or type is needed in two places" | agrees | No YANG is written twice |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "for the fixed MSS in firewall and policy routing rules" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Every service that contacts a configured server states the source address of its packets" | agrees | No service gains a server. A WireGuard interface on VPP always requires an explicit `source-address` with no `auto`, because VPP v26.06 holds one `src_ip` per interface and sends handshakes from `0.0.0.0` without it so no handshake completes (AC-27; Facts in `docs/research/vpp-deployment-reference.md`) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "The source address of the row above is set on each server, not once for the service" | agrees | Applies to client services that contact configured servers. WireGuard on VPP takes one `source-address` on the interface itself and requires it even when peers initiate the handshake, because VPP's `wireguard_interface_create` carries one `src_ip` per interface and drops both initiated and peer-initiated handshakes without it (AC-27; Facts in `docs/research/vpp-deployment-reference.md`) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Ze has no built-in server" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "An IPsec peer that Ze connects to follows the source address rule of a server" | agrees | IPsec is not touched. WireGuard on VPP requires an explicit `source-address` per interface with no `auto` for the VPP `src_ip` reason above (AC-27) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Completion lists the well-known public DNS servers" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "On a service that binds its own listeners" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "root protection row above stands with the earlier-configuration start path" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/iface` | "The short form at the edge of the tree is a screen display only" | agrees | No printer changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/iface` | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | No printer changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/iface` | "is not shown in the view under that context's path" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/iface` | "A deactivated list entry never shares its key with another entry of the same list" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/iface` | "refuses a config name the folder's store holds as a stored config" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/bgp/reactor` | "of a BGP peer, a group and a dynamic group holds `password` alone" | agrees | A listener that opens later takes its passwords when it opens, as today |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/bgp/reactor` | "is inside the `range` of a dynamic group is refused" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/bgp/reactor` | "A duplicate watchdog route, or a watchdog route of an address family Ze does not know" | agrees | Not touched; watchdog route validation and peer startup exclusion do not change |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/component/iface` | "The token-position rule for operational commands stays unchanged" | agrees | No command changes |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/component/iface` | "configuration paths are `bgp epe` and `bgp ls-export`" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "The pipe wins: a command path names the subject and stops" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "It may narrow that answer, extend it, transform it, or deliver it somewhere, such as to a file" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "reserve storage for its restart marker before it is needed" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "a record holding scalar keys beside a nested list" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "are retired into `show bgp`" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "are declarative through configuration editing and `commit`" | agrees | No interface command is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "they change the machine's state directly, in place of the Unix commands" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "Each operational subject owns one rich, logically nested data tree" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "are standard pipe commands across subjects" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "fits the terminal horizontally" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "Identity-keyed maps no longer exist" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "field names across all five `show bgp` peer-row commands" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "Uniform route payload shape and pipe lookup" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "keys declares one default selector" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "When the one word typed after a command names a view" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "A word left over after a command's declared grammar" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "You should have a default key for each limit for each command" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "is a registered BGP address-family name only" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "Ze owes no backward compatibility to its own earlier command spellings" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "A command may not register a view" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "A configured object whose name is the word of a child command" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "is an IP form and only an IP form" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "is pre-processing: it narrows the command's own data" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "The BGP peers are their own subject" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "answers the peer rows themselves, a list, not the overview record" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "answers the BGP summary as the summary command of the other NOSes does" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "the state cell of each peer of" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "names the configured peer in `name`, not `peer`" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "Every operational JSON key and every displayed CLI table heading is plain English" | agrees | No key or heading is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "On `show bgp peer`, the default key is `name`" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "we also want to be able to filter per the destination ip" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "selects peers in remote AS 65001" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "`name` selects a configured name only" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "A named commit holds announcements through its own action" | agrees | No command changes |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/iface` | "starts each declared external program in query mode" | agrees | Not touched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/bgp/reactor` | "runs as one VRF-aware process serving all network instances (Option B2)" | agrees | Not touched; this spec runs in the default network instance and spawns no per-VRF routing plugin process |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/iface` | "installs it on the running listener at that reload" | agrees | Not touched |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/iface` | "Allow first provisioning and later edits from the device’s web Config tab" | agrees | Not touched |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp/reactor` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | UPDATE building does not change |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp/reactor` | "A condition-flip rebuild of a direct row" | agrees | UPDATE building does not change |
| `docs/features/dns-resolver.md` | Design decisions | `internal/component/iface` | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | Not touched |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `internal/component/bgp/reactor` | "Record the exact count, latest reason and time for each peer and route refusal class" | agrees | Not touched |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `internal/component/bgp/reactor` | "The RIB owes no order between different prefixes it sends together" | agrees | Not touched |
| `docs/architecture/route-selection.md` | Design decisions | `internal/component/bgp/reactor` | "The BGP RIB resolves next hops against directly connected networks" | agrees | The proof uses it: the learned next hop is on the port's subnet, and no `connected` block is written |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "it keeps the line intact and places an inline" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "Everything on the bus is a participant named by its configuration path" | agrees | No bus message is added |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "list written on a participant replaces the destinations its messages have by registration" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "list limits who may address a participant" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "A send and a receive allow-list of message names" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "compile into one filter per participant" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "The bus does not arbitrate between participants" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "One display shows every registered default beside what the operator wrote" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "Keep allowing plaintext gNMI on loopback" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "REST, gRPC and gNMI give no access to a caller that did not log in" | agrees | The rule protects these listeners on the ports too |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "goes to a destination peer on the direct rail" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "The dissemination role graph is compiled once per input generation" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "commits its recorded changes (delta against its starting configuration)" | agrees | Not touched |
| `docs/architecture/meta/role.md` | Design decisions | `internal/component/bgp/reactor` | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet edge" | agrees | Not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/reactor` | "answers a route refresh the way ExaBGP does" | agrees | Not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/reactor` | "Use the 5.0 format for API 4 neighbor inspection" | agrees | Not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/reactor` | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | Not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/reactor` | "The routes of a migrated ExaBGP script skip the RIB" | agrees | Not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/reactor` | "ExaBGP wrapper endpoints request `base64`" | agrees | Not touched |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | `internal/component/bgp/reactor` | "A peer filtered by IRR does not start until its list is downloaded" | agrees | Not touched |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | `internal/component/bgp/reactor` | "Lists refresh at the configured interval" | agrees | Not touched |
| `docs/architecture/aaa-tacacs.md` | Design decisions | `internal/core/network` | "A RADIUS or TACACS+ server that stops answering is handled as Nokia SR OS handles it" | agrees | Not touched |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/reactor` | "use symmetric `short-lived` and `long-lived` containers inside `graceful-restart`" | agrees | Not touched |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/reactor` | "Preserve LLGR_STALE on every further advertisement" | agrees | Not touched |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/reactor` | "Toward an IBGP neighbour without LLGR whose" | agrees | Not touched |
| `docs/architecture/config/environment.md` | Design decisions | `internal/core/network` | "Whenever a setting has an environment variable, precedence is strictly" | agrees | No environment variable is added |
| `docs/architecture/config/environment.md` | Design decisions | `internal/core/network` | "Configuration settings remain in their own configuration blocks" | agrees | No environment variable is added |
| `docs/architecture/config/environment.md` | Design decisions | `internal/core/network` | "The precedence order in the first 2026-12-24 row above is superseded" | agrees | No environment variable is added |
| `docs/architecture/config/environment.md` | Design decisions | `internal/core/network` | "An environment-only bootstrap variable" | agrees | Not touched |
| `docs/architecture/config/environment.md` | Design decisions | `internal/core/network` | "Syslog accepts hostnames as well as addresses" | agrees | Not touched |
| `docs/architecture/config/environment.md` | Design decisions | `internal/core/network` | "Logging configuration lives under" | agrees | Not touched |
| `docs/architecture/config/environment.md` | Design decisions | `internal/core/network` | "supports multiple syslog hosts" | agrees | Not touched |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | `internal/component/bgp/reactor` | "The RIB code the reactor code are based on the same commit compile" | agrees | Not touched |
| `docs/architecture/mcp/overview.md` | Design decisions | `internal/core/network` | "MCP gives no access to a caller that did not log in" | agrees | The rule protects MCP on the ports too |

## Data Flow (MANDATORY)

### Entry Point
- An operator configuration with `interface { backend vpp; ... }`, `vpp { enabled true; ... }` and `bgp { ... }`, at start and at each commit.

### Transformation Path
1. **Settings:** the `vpp` section gives an empty LCP namespace unless it names one, and `startup.conf` then has no `default netns` line.
2. **BGP start:** Linux refuses the listener's address. BGP asks the core registry, the interface component answers that it owes the address, and the listener waits.
3. **VPP connects:** the interface component applies its configuration. Interfaces, then pairs, then addresses.
4. **Address:** VPP copies the address to the TAP. The kernel reports it, and BGP's address watch opens the listener.
5. **A packet to the router:** the port receives it, VPP finds the address is its own, and hands the packet to the TAP. BGP reads it from its socket.
6. **The answer:** Linux finds the neighbor on the TAP's subnet and sends the frame to the TAP. VPP sends it out by the paired port.
7. **A learned route:** the BGP RIB, the system RIB and `fib-vpp` pass it to VPP under `ze-fib-vpp`, where it is behind SRv6 steering and VPP's interface routes, and ahead of what Linux learned.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Interface component to BGP | A question in `internal/core/network`, answered with an address and a yes or no | AC-12 |
| Ze to VPP | The LCP pair request with host type TAP or TUN, the address request, the FIB source and route requests, and the command request. All exist | AC-5, AC-11, AC-15, AC-17, AC-26 |
| VPP to Linux | TAP and TUN devices and their addresses, made by VPP | AC-5, AC-16 |
| Ze to Linux | A look for a device of the wanted name, two kernel settings of the new device in the namespace the pair is in, and the namespace of the VPP process | AC-18, AC-24, AC-25 |
| Interface component to the sysctl component | A call through a registry in `internal/core/sysctl`, answered with an error or none | AC-18 |

### Changed-Wire Census

No protocol message, RPC envelope or VPP API message changes its format. The configuration grammar gains one `ze_vpp`-gated leaf, `interface wireguard <name> source-address` (augmented onto `/iface:interface/iface:wireguard` by `internal/plugins/iface/vpp/yang/ze-iface-vpp-conf.yang`, absent from builds without `ze_vpp`). Values change: the default of one leaf, the host type of a pair request, the source address of a WireGuard interface, the next node of a VXLAN tunnel, the priority of a FIB source, and one new source, `ze-wireguard`, with its routes.

**Search evidence:** `git grep` over `internal/`, `test/`, `docs/` and `plan/` for `"dataplane"`, `SetupLCPPair`, `lcpHostTAPs`, `GetLCPPair`, `fibSourcePriority`, `startListenerForAddressPort` and `RegisterAddressWatcher`. Callers of `SetupLCPPair` outside the backends: the dummy step, the bond steps, the dummy's recreate and the backend's own delete. The one reader of `fibSourcePriority` outside its file is `internal/plugins/fib/vpp/routesource_test.go`. The one reader of `lcpHostTAPs` is the MPLS input step.

### Integration Points
- `SetupLCPPair` and `RemoveLCPPair` of the interface backend - called by the new pair step.
- `internal/core/network` - the new registry beside the address watcher.
- `internal/core/sysctl` - the new registry beside the write guards.
- `startListenerForAddressPort` - the one place a BGP listener is born, so the wait is decided there for the start and the reload.
- `vppDoctorChecks` and the doctor table of `fib-vpp` - the new checks.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Pairs are made by the interface backend, routes by `fib-vpp`, sockets by BGP |
| No unintended coupling (components stay isolated) | Yes | BGP asks a core registry, and imports neither the interface component nor VPP. The interface component reaches the sysctl component the same way |
| No duplicated functionality (extends existing, does not recreate) | Yes | The existing reads, watch, findings and pair functions are extended |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Configuration and listener paths only |
| Registration over hardcoding, outbound (`ai/rules/plugins.md`) | Yes | The interface component registers its answer, and each doctor check registers from its owner's table |
| Registration over hardcoding, inbound (`ai/rules/principles.md`) | Yes | No other list names the new checks or the new registry |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | With no default namespace, VPP makes the TAP in its own namespace | Facts: `lcp_itf_pair_create` | BGP cannot bind | probe, 2026-12-24: the TAP and the VLAN device are in the namespace VPP runs in, and VPP names no default. Then `bgp-session` (AC-16) | confirmed |
| A-2 | An address added after the pair is on the TAP when VPP answers | Facts: `lcp_interface_sync.c` | The listener opens later, still from the watch | probe, 2026-12-24: IPv4 and IPv6 addresses of a port and a VLAN are on the Linux device when VPP answers, and an address removed in VPP is gone from Linux. Then `bgp-session` | confirmed |
| A-3 | `lcp lcp-sync on` copies the addresses an interface already has, and does no harm to a pair that is in step | Facts: `lcp_set_sync` | A new dummy's address, and an upgrade beside a running VPP, need another way to copy | probe, 2026-12-24: a new pair does not hold the older address, the command copies it, and the other two pairs keep theirs. Then `bgp-pair-late` (AC-11) | confirmed |
| A-4 | TCP works both ways between Linux and a neighbor over a port and over a VLAN, in IPv4 and IPv6, and every TCP packet leaves with a valid checksum | Facts: VPP makes the TAP with no checksum offload, and hands ARP and neighbor answers to the TAP | The session does not establish | probe, 2026-12-24: TCP works both ways on both, in both families, and over the port with TTL or hop limit 1. 1374 packets of the port and 666 of the VLAN have a valid checksum. Then `bgp-session` | confirmed |
| A-5 | A source registered at `0x10` by an API client is behind SRv6 steering, VPP's interface routes and the Linux routes typed by hand, and ahead of every other Linux copy | Facts: `foreach_fib_source`, `fib_source_reg_init` | Ze's route stays hidden, or hides steering or a connected route | probe, 2026-12-24: that order in each case, for a Linux route of protocol 186 as the learned one. Steering stays ahead of a route added after it, and the hidden route forwards again when the one ahead goes. Then `bgp-route-wins` (AC-15, AC-22) | confirmed |
| A-6 | Moving `ze-fib-vpp` ahead of the API source changes the order of no static route against a learned one. In the main table the system RIB gives `fib-vpp` one best route for a prefix, static or learned. The static routes of a named table are the only ones the static plugin writes to VPP itself, and `fib-vpp` writes no learned route into that table | `docs/architecture/static-routes.md`, "A main-table route needs a FIB plugin", and `internal/plugins/static/vpp/backend.go` | A BGP route would win over a better static one in VPP | unit test `TestStaticWinnerLeavesNoFibVPPRoute` (`internal/component/sysrib/sysrib_test.go`), and a static route of each kind in `bgp-route-wins` (`internal/le/test/deployment/vppifacebgpproofs.go`, passed at `75159bd33a`) | confirmed |
| A-7 | VPP refuses a TAP on an IPIP tunnel, and a TUN on it holds the tunnel's address and carries TCP both ways | Facts: `lcp_itf_pair_create` | Tunnels leave this spec's table or need a change to VPP, and Phase 6 is designed again | probe, 2026-12-24: all of it, over IPv4. Then `bgp-over-tunnel` (AC-17) | confirmed |
| A-8 | VPP answers `INVALID_SW_IF_INDEX` when an interface has no pair | Facts: `lcp_itf_pair_delete` | A delete of a missing pair would fail a commit | probe, 2026-12-24: the delete answers -2, which is that error. Then `TestRemoveLCPPairKeepsRecordUntilGone` and `bgp-bond-move` | confirmed |
| A-9 | A TTL 1 packet to the router's address on an IPIP tunnel reaches Linux beside an existing port pair, with no request of Ze's for it | Facts: the row on the node `linux-cp-punt-l3` | An external BGP session over a tunnel needs a TTL above 1 | probe, 2026-12-24: TCP with TTL 1 over IPv4 works beside the pair of a port, and the probe did not enable the node. Then `bgp-over-tunnel` | confirmed |
| A-10 | A pair VPP refuses, for its namespace or for its name, leaves the port forwarding and answering | Facts: `lcp_itf_pair_create` | The upgrade can stop a port, and "A port that gets no Linux side" is designed again | probe, 2026-12-24: a missing namespace gives -12 and a name of 16 characters -73, nothing is left of either pair, the port still answers, and the paired port still carries TCP. Then `bgp-port-without-pair` (AC-23) | confirmed |
| A-11 | GRE and WireGuard interfaces do as IPIP does in A-7 and A-9 | GRE and IPIP are point-to-point, WireGuard is not, read in v26.06 `src/plugins/gre/gre.c`, `src/vnet/ipip/ipip.c`, `src/plugins/wireguard/wireguard_if.c`. The first probe ran IPIP over IPv4 only. For WireGuard VPP looks up the route of what Linux sends, where a point-to-point tunnel needs none, read in v26.06 `src/plugins/linux-cp/lcp_node.c` | The kind that differs leaves this spec's table, or Phase 6 is designed again for it | probe `lcpprobe2.sh`, 2026-12-24. GRE, and IPIP between IPv6 addresses: VPP refuses a TAP, the TUN holds both addresses, and TCP works both ways in both families, also with TTL or hop limit 1. WireGuard: the same for the TAP and the TUN. TCP failed until VPP had a route to the peer by the interface, and with the routes of A-13 it works both ways in both families, also with TTL or hop limit 1. Then `bgp-over-tunnel` (AC-17) | confirmed, for WireGuard with the routes that "WireGuard: a route in VPP to each peer" adds |
| A-12 | Ze can tell whether a VPP it did not start runs in its own network namespace, and learns VPP's default namespace before the first pair | Linux v6.11 `fs/pidfs.c`, the request `PIDFD_GET_NET_NAMESPACE` on the handle that `SO_PEERPIDFD` gives, which needs the right to read that process. Facts: the row on `lcp_default_ns_get` | Such a VPP is treated as "Ze cannot tell": no pair on a port, and the finding. BGP over a VPP that Ze did not start then needs another sign that the two share a namespace | probe `lcpprobe2.sh`, 2026-12-24: the kernel gives the namespace of the process behind the API socket, a peer in our own namespace compares as the same, the TAP is in VPP's namespace and not in the host's, VPP reports an empty default, and it reports a default it was given before any pair is made with it. Then `bgp-vpp-elsewhere` (AC-25) | confirmed |
| A-13 | A route for half of the interface's prefix, with one address of it as the next hop, reaches a WireGuard peer whose `allowed-ips` is `0.0.0.0/0` or `::/0` | Facts: the row on WireGuard and the connected prefix | `allowed-ips` that hold the whole prefix need a static route to the peer, and `ze doctor` has to say so | probe `lcpprobe2.sh`, 2026-12-24, the line `A-11 WireGuard`: with these `allowed-ips`, one route in each family for the half that holds the peer, `10.91.5.2/31` of a /30 and `2001:db8:a5::/65` of a /64, each with the peer's address as the next hop and added with `vppctl`. TCP works both ways. The probe did not run the other half, a next hop that is not the peer's address, forwarded traffic, or the source `ze-wireguard` at `0x90`. `bgp-over-tunnel` (AC-26) proves those | confirmed, for the half that holds the peer, by the peer's address |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Services that listen on every address become reachable through the ports | A port scan of a VPP port shows SSH | It is what the same configuration does on Linux ports. Source lists and logins apply as there. The VPP firewall applies in its own way, and the guide says how where it states the default |
| R-10 | A firewall chain on `forward` that drops by default also drops BGP and SSH to the router, because VPP filters every arriving packet by its one chain | The session does not establish, and the counter of the chain's policy rises | The guide says which terms that chain needs, replies included, because VPP keeps no connection state. Such a router has no BGP over VPP's ports today, so nothing that works stops |
| R-11 | Ze and a VPP that does not see the same files each have a namespace of one name, and a TAP of the wanted name is in VPP's | `doctor-vpp-lcp-pair` | Ze finds that the device VPP reports is not where it looked, and removes the pair. VPP can have joined that TAP for a moment (Known Limitations) |
| R-2 | A pair takes the name, or the device, of something else in Linux | A Linux device changes its address or link state after a commit | VPP does not check, so Ze looks before it asks, for a dummy and a bond too, and asks for nothing when the name is in use (AC-24). In a namespace Ze cannot open it cannot look (Known Limitations) |
| R-3 | A TAP learns an address or route from a router advertisement, and `linux-nl` copies it to VPP. VPP v26.06 passes no multicast advertisement to the TAP, so this needs another version or another way in | An address on a TAP that the configuration does not hold | As a guard, Ze turns both kernel settings off before the interface goes up, in either namespace, by a write whose error the apply receives. It removes the pair of a port, VLAN or tunnel when it cannot (AC-18) |
| R-8 | A route typed by hand in Linux hides one of Ze. A `blackhole` that protects the host makes VPP drop the traffic it forwards for that prefix | `doctor-fib-vpp-linux-route` | No free priority is ahead of it and behind steering. `ze doctor` names the prefix and the command that removes the route (AC-15) |
| R-9 | An operator does not notice that a port got no Linux side | `doctor-vpp-lcp-pair` stays | `doctor-bgp-listener-down` is an error beside it once a BGP neighbor that can connect to Ze uses the port. The guide says to run `ze doctor` before and after the upgrade (AC-23) |
| R-4 | A listener waits for ever because an interface apply fails | `doctor-bgp-listener-down` stays | The interface apply has its own error and finding. The BGP finding says which address it waits for |
| R-5 | Making pairs for many VLANs slows a commit | The apply time in the lab with 100 VLANs | One request for each new pair and none for a pair already recorded. A pair that failed is asked for once at each commit |
| R-6 | A pair step before the MPLS and address steps breaks the order a later step needs | The MPLS and VLAN scenarios of the lab turn red | The whole `vpp-iface` proof runs, not only the new scenarios |
| R-7 | Another session changes the interface apply at the same time | Conflicts in `internal/component/iface/config_apply.go` | Each new step is one function called from one place |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | On VPP: a commit fails at a pair, BGP does not start or does not bind, or an IP route or an SRv6 route is hidden. On the kernel backend: only a BGP bind Linux refuses for an absent address reaches changed code |
| How is it reverted? | One revert for each phase. `vpp lcp enabled false` stops every pair, and `netns dataplane` restores the old place. The routes to WireGuard peers do not depend on either. No stored state changes |
| Who else touches this path? | `plan/post-release/features/spec-vrf.md`, `plan/post-release/features/spec-vrf-0-umbrella.md` and `plan/post-release/features/spec-vrf-management-listeners.md` build on it. `plan/post-release/features/spec-vpp-failure-lifecycle.md` owns what happens when VPP is lost. `plan/post-release/features/spec-vpp-slaac-tap-premise.md` measures router advertisements on a TAP, and can turn AC-18's setting on for a unit that asks |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze start` with an Ethernet port on VPP, an address and a BGP neighbor, nothing else | → | namespace, pair step, listener wait, route priority | lab scenario `bgp-session` of `./le test deployment vpp-iface` |
| `ze doctor config <file>` with `bgp` and `vpp { lcp { enabled true } }`, `netns` omitted | → | `checkVPPLCPNetns` | `test/ui/doctor-vpp-lcp-netns-default.ci` |
| `ze doctor config <file>` with a distant BGP neighbor and no `fib kernel` | → | the host routes check | `test/ui/doctor-vpp-host-routes.ci` |
| `ze doctor config <file>` with a VLAN whose Linux name has 16 characters | → | the name check | `test/ui/doctor-vpp-lcp-name.ci` |
| `ze start` with a port on VPP and `netns` naming no namespace | → | the pair step and `doctor-vpp-lcp-pair` | lab scenario `bgp-port-without-pair` |
| `ze start` with a WireGuard interface and a peer on VPP, and no route in the configuration | → | the routes under `ze-wireguard` | lab scenario `bgp-over-tunnel` |
| A configuration with a WireGuard interface on VPP and no `source-address` | → | the check in `internal/plugins/iface/vpp/verify_wireguard_source.go` | `test/parse/iface-vpp-wireguard-source-address.ci` |
| Start of BGP while the interfaces owe its address | → | `startListenerForAddressPort`, then `handleAddressAdded` | `TestListenerWaitsForOwedAddress` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | An enabled `vpp` section with no `lcp netns` | The YANG default, `ParseSettings` and the doctor check all answer the empty name, and `startup.conf` has `lcp-sync` and `lcp-auto-subint` and no `default netns` line | An explicit name still gives `default netns <name>`: the operator asked for it |
| AC-2 | `ze doctor` on a configuration with `bgp`, for `netns` omitted, `dataplane`, `host` and `root` | Omitted gives a complete report with no `doctor-vpp-lcp-netns`. Each of the three names gives none either when `ze doctor` runs in the namespace of that name. Otherwise it gives the findings and text of today, also when the namespace is absent or cannot be read | The findings of a name that is another namespace: Ze still cannot bind there. Those of a name Ze cannot compare: nothing shows that it is Ze's own |
| AC-3 | The setting is empty and VPP reports a pair in the namespace `dataplane` | `GetLCPPair` answers the pair with the namespace `dataplane`, and PPPoE prepares its access with it | With an explicit name, a pair in any other namespace is still refused: it contradicts the setting |
| AC-4 | The case of AC-3 with the daemon running | `ze doctor` gives one `doctor-vpp-lcp-netns` warning naming each TAP and its namespace, or one that says it cannot tell when the read fails | No warning when Ze runs in that namespace: BGP can bind there |
| AC-5 | A commit gives an address to an Ethernet port on VPP, and to a VLAN on it | Each has a Linux device with the configured name, in Ze's namespace, that holds the address when the commit returns. A second commit of the same configuration succeeds and sends no pair request | With `vpp lcp enabled false` no device exists. With `auto-subint false` the VLAN has none: the operator turned them off |
| AC-6 | A port that is a bond member or a mirror destination | It has no pair, and the commit succeeds | The bond itself has one: it holds the addresses |
| AC-7 | A commit moves a paired port whose address no BGP peer uses into a bond, and a later one takes it out and gives it an address | The first removes the pair before the port is added. The second makes the pair, and its TAP holds the address when the commit returns | None on the member: the bond's device carries the traffic. A commit that removes an address a configured BGP peer uses is refused by the BGP local-address lifecycle check (`spec-bgp-local-address-lifecycle`) |
| AC-8 | A commit takes an Ethernet port with a VLAN (whose addresses no BGP peer uses) out of the configuration, or disables it | Both Linux devices are gone, and VPP still has the port | A pair on that port that Ze did not make stays: its owner made it. A commit that removes an address a configured BGP peer uses is refused by the BGP local-address lifecycle check (`spec-bgp-local-address-lifecycle`) |
| AC-9 | A commit fails after the pair step | Exactly the pairs that existed before the commit exist, with their addresses | None made by the failed commit: its undo removes them. A pair VPP refuses on a port is no failed commit (AC-23) |
| AC-10 | Ze restarts beside a running VPP that holds pairs for a port, a VLAN and a bond | Ze records the three. Adding the port to a bond removes its pair, and deleting the bond removes its pair | A pair of an interface the configuration does not name is left in VPP: Ze cannot tell who made it |
| AC-11 | A pair is made on an interface that already has an address in VPP: a dummy added with its address by one commit, and a port of a VPP that kept running across an upgrade (applies when C-21 of `plan/post-release/features/spec-vpp-failure-lifecycle.md` keeps the running unit VPP rather than restarting it) | The Linux device holds the address when the apply ends | With `vpp lcp sync false` it does not: the operator turned the copy off |
| AC-12 | BGP starts, or a reload adds a peer, while the configuration gives the local address to an interface and no device holds it yet | BGP runs with every peer, `ze doctor` reports `doctor-bgp-listener-down` naming the address, and the listener opens when the address appears, which clears the finding | A local address that no configured interface has still fails the start and the reload with today's error: nothing will bring it |
| AC-13 | The local address is IPv6 and in duplicate address detection when the listener is opened, at the start and at a reload | The listener opens when the kernel reports the address usable | If detection fails, the listener stays closed and `ze doctor` reports it: another host has the address |
| AC-14 | A VLAN on VPP whose Linux name (parent, dot, id) would have 16 characters, or a port, VLAN or tunnel whose name has a character VPP refuses, with LCP enabled. Only a VLAN can reach 16, because the configuration refuses a longer interface name | Start, commit and reload succeed, the interface forwards, and VPP gets no request for that name. `ze doctor` and `ze doctor config <file>` give one `doctor-vpp-lcp-pair` naming the interface, the Linux name and the rule. It is an error when the same configuration gives a BGP neighbor its local address there, otherwise a warning. A name of 15 characters gets its Linux side and no finding | With LCP disabled, or on the kernel backend, there is no finding: no such device is wanted |
| AC-15 | Linux has a route for a prefix that Ze also has, learned or as a static route of the main table: a route through a TAP with another next hop, or a `blackhole`, `unreachable` or `prohibit` route | A route Linux learned, from DHCP or another daemon: VPP forwards by Ze's next hop, and by the Linux one after Ze withdraws. A route typed by hand through a TAP: VPP forwards by the Linux one. A `blackhole`, `unreachable` or `prohibit` route typed by hand after the first pair: VPP drops the traffic. In both typed cases `ze doctor` gives `doctor-fib-vpp-linux-route` with the prefix, the table, what VPP does and the fix `ip route del <prefix>`. Its message says that a route systemd-networkd or netplan writes must leave that configuration too. After that command VPP forwards by Ze's route and the finding is gone. A connected prefix keeps VPP's interface route. A packet to `224.0.0.5` that arrives on a paired port reaches its TAP | The route typed by hand stays ahead: VPP has no priority between it and SRv6 steering. On a VPP that kept the older source every Linux route wins until VPP restarts, and `ze doctor` reports `doctor-fib-vpp-source-priority` |
| AC-16 | A real VPP v26.06 with `vpp` defaults, one Ethernet port, one VLAN, and another BGP implementation on each, over IPv4 and IPv6 | The sessions reach Established with Ze accepting the connection and with Ze opening it. A prefix learned on each is in VPP's FIB under `ze-fib-vpp`, and a packet to it leaves by the right port. The sessions come back after a Ze restart and after a VPP restart | The sessions are down while Ze or VPP restarts: the TAP or the socket is gone |
| AC-17 | A GRE, an IPIP, a WireGuard and a VXLAN interface on VPP with an address | Each has a Linux device, a TUN for the first three, and a BGP session over each reaches Established, with packets of TTL 1 and while an Ethernet port has a pair too | None: every tunnel kind of the table is proven |
| AC-18 | A router on the port's network sends router advertisements, with the TAP in Ze's namespace and with it in a named one | VPP counts the advertisements as received. On the TAP `accept_ra` and `autoconf` read 0, it keeps the configured addresses and its link-local one, and Linux routes only by them. The settings are a guard: VPP v26.06 keeps the advertisements, so no run on it shows them stopping one. When either kernel setting cannot be written, in either namespace, the commit succeeds, the pair of a port, VLAN or tunnel is removed, the interface forwards, and `ze doctor` gives `doctor-vpp-lcp-pair` with the kernel's error | The link-local address: IPv6 needs one on every device. An operator's own `sysctl` setting for the device wins: the operator asked for it. The pair of a dummy or a bond stays when the write fails, with the finding: it works today without the settings |
| AC-19 | VPP refuses or does not answer the delete of a pair | The commit fails with VPP's answer, the record stays, and the next delete sends the request again | When VPP says the interface has no pair, the delete succeeds: the wanted state holds |
| AC-20 | A BGP neighbor outside every configured interface prefix, on VPP | Without `fib kernel`, `ze doctor` gives one `doctor-vpp-host-routes` warning naming the neighbor, with the fix `set fib vpp` and `set fib kernel`. With both blocks the session reaches Established | No warning with both blocks: Linux has the route |
| AC-21 | The pages of the documentation checklist | They state the empty default, which interfaces have a Linux side, when one gets none, when a neighbor needs `fib kernel`, which services the ports now reach, that a firewall chain for forwarded traffic also filters what is for the router and which terms it then needs, what works with a VPP in another network namespace, that a WireGuard interface on VPP needs a `source-address`, and what an operator must do at the upgrade | The IPng tables keep `dataplane`: they describe IPng |
| AC-22 | A prefix has SRv6 steering in VPP, and also an IP route of Ze or a Linux route through a TAP: at rest, while the route changes from IP to SRv6 and back, and after a Ze restart that left the IP route behind | At rest and after the restart, VPP sends each packet of the prefix with its SRv6 header. During the change every packet goes by the old route or by the new one. When steering is removed, VPP uses Ze's IP route | The IP route stays in VPP beneath steering, as today: it carries no packet |
| AC-23 | A configuration that starts today, with Ethernet ports only, where no pair can be made: `netns` names a missing namespace, a VPP of Ze's own build that Ze did not start does not load `linux_cp_plugin.so`, or VPP refuses the pair | Start, commit and reload succeed, the port has its address in VPP and forwards, and `ze doctor` gives the finding and fix of "A port that gets no Linux side". After the cause is gone, the next commit or connection to VPP makes the pair and clears the finding. With a BGP neighbor on that port, a start keeps BGP and its other peers running, and a commit that adds the neighbor is refused | A dummy or a bond in the same case fails the commit, as today. A VPP that does not answer fails it too: Ze cannot know what VPP did |
| AC-24 | A Linux device already has the name a port, a VLAN, a tunnel, a dummy or a bond would get, such as one opened with `af-packet` or of a Mellanox port, or a `dummy0` or `bond0` of the host | Start, commit and reload succeed, and VPP gets no pair request. VPP has the interface with its addresses, and it forwards. The Linux device keeps its index, addresses and link state. `ze doctor` gives one `doctor-vpp-lcp-pair` naming both and the remedies. An entry with another name gets its Linux side, for a port with an `os-name`. A second commit, and a Ze restart beside the running VPP, keep the TAP VPP already made for an interface and give no such finding | A commit that adds such a VLAN to an interface that has its Linux side is refused before the VLAN is made: VPP would take the device at once |
| AC-25 | `vpp.external true`, an empty `netns`, and a VPP of Ze's own build, with no default namespace, in a network namespace of its own, such as that of a systemd unit, with an Ethernet port, a dummy and a bond | Start, commit and reload succeed. The port forwards and VPP gets no pair request for it. The dummy and the bond have their pairs in VPP's namespace, as today, and no device or setting of Ze's namespace changes. `ze doctor` gives one `doctor-vpp-lcp-netns` warning that says VPP runs in another namespace and what to do. With a BGP neighbor on one of these interfaces, `doctor-bgp-listener-down` is the error, and BGP keeps running with its other peers. With the same VPP in Ze's namespace, each interface has its Linux side and there is no finding | When Ze cannot tell where VPP runs, the port gets no pair either and the finding says why: a pair in a place Ze cannot check is worse than none |
| AC-26 | A WireGuard interface on VPP with an IPv4 and an IPv6 address, and one peer whose `allowed-ips` name its tunnel addresses, then one with `0.0.0.0/0` and `::/0`, each with `vpp lcp enabled` true and false | A packet from another port of the router to the peer's tunnel address arrives at the peer, in both families, with no route in the configuration. With LCP on, TCP between the router and the peer works both ways. VPP holds the routes under `ze-wireguard`. A static or learned route for the same prefix wins while it exists. A commit that removes the peer, the address or the interface removes the routes, and a Ze restart leaves exactly the wanted ones | A destination outside the interface's prefixes still needs a route: it does on Linux too |
| AC-27 | A WireGuard interface under `backend vpp`: with a `source-address`; with none; with the unspecified address, a multicast address or an IPv4 address in IPv6 form; and with an enabled peer whose endpoint is of the other family. Also the leaf under `backend kernel`, and builds without `ze_vpp` | The `source-address` leaf lives in `ze_vpp`-gated `internal/plugins/iface/vpp/yang/ze-iface-vpp-conf.yang` augmenting `/iface:interface/iface:wireguard` (not in always-on `ze-iface-conf.yang`), so builds without `ze_vpp` do not carry it at all. On a `ze_vpp` build with a valid address, VPP sends the handshake from it, and it completes against a peer on another host. A commit that changes the address makes the interface again. Each other case (including `source-address` under `backend kernel`) is refused at commit, reload, `ze config validate`, and startup config load (at `ze start`, Ze falls back to the last accepted configuration recorded on the router under `doctor-config-rescue` and exits 1 only when no valid earlier configuration is recorded). On VPP the refusal names the interface and the command that fixes it | An inactive interface and an inactive or disabled peer are not judged: Ze programs none of them |

## End-to-End User Stories

| Story | Path | Evidence |
|-------|------|----------|
| As a WireGuard user on VPP, I reach my peer's tunnel address with no static route, as on Linux, and run BGP to it | WireGuard interface with its `source-address`, route to the peer, TUN | AC-17, AC-26, AC-27 |
| As an operator, I give a VPP port an address and a BGP neighbor, and traffic follows the learned routes | configuration, pair, TAP, BGP, RIB, VPP | AC-16 |
| As an operator, I use a neighbor's loopback for iBGP, and `ze doctor` tells me what is missing | doctor, `fib kernel` | AC-20 |
| As an operator, I move a port into a bond with one commit | pair removal, bond | AC-7 |
| As an operator who runs VPP's Linux side in `dataplane`, I upgrade and it stays there. My ports get a Linux side there too | explicit `netns` | AC-1, AC-2, AC-18 |
| As a BNG operator whose systemd unit starts Ze's VPP, my PPPoE accesses work with no `netns` in Ze | readback | AC-3 |
| As an operator who forwards over VPP and runs no BGP, I upgrade and every port still forwards | a port that gets no Linux side | AC-14, AC-23, AC-24 |
| As an operator of SRv6 services, I upgrade and no packet loses its SRv6 header | the source priority | AC-22 |
| As an operator whose VPP runs in a systemd unit with a network namespace of its own, I upgrade, my dummies and bonds work as before, and `ze doctor` tells me why BGP cannot use the ports | the namespace of VPP's process | AC-25 |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestParseSettings`, `TestManagedStartupDefaultsAndExplicitHugepagesPreserveOutput` (changed) | `internal/component/vpp/config_test.go`, `internal/component/vpp/managed_startup_test.go` | AC-1 | |
| `TestLCPNetnsDefaultsAgree` | `internal/plugins/iface/vpp/register_test.go` | AC-1, the three defaults are one value | |
| `TestDoctorLCPNetnsDefaultSilent` | `internal/plugins/iface/vpp/register_test.go` | AC-2, `netns` omitted | |
| `TestDoctorLCPNetnsOwnNamespaceSilent` | `internal/plugins/iface/vpp/register_test.go` | AC-2, for `dataplane`, `host` and `root`: silent for the namespace of the process, and the findings of today for another one, an absent one and one that cannot be read | |
| `TestGetLCPPairEmptySettingReturnsReportedNamespace` | `internal/plugins/iface/vpp/lcp_query_test.go` | AC-3, the readback | |
| `TestVPPPrepareUsesReportedNamespace` | `internal/component/l2tp/pppoe/dataplane/vpp/prepare_test.go` | AC-3, the PPPoE half: the control device is read in the namespace the pair reports. `TestNativeVPPAccessControlReadbackKeepsCallerNamespace` exists and proves that read on Linux | |
| `TestDoctorLCPNetnsObserved` | `internal/plugins/iface/vpp/register_test.go` | AC-4 | |
| `TestApplyPairsPortsBeforeAddresses` | `internal/component/iface/config_apply_test.go` | AC-5, the order of the requests, and no pair request on a second apply | |
| `TestApplySkipsPairForMembersAndMirrors` | `internal/component/iface/config_apply_test.go` | AC-6 | |
| `TestApplyMovesPairWithBondMembership` | `internal/component/iface/config_apply_test.go` | AC-7 | |
| `TestApplyRemovesPairOfDroppedPort` | `internal/component/iface/config_apply_test.go` | AC-8 | |
| `TestApplyUndoKeepsEarlierPairs` | `internal/component/iface/config_apply_test.go` | AC-9 | |
| `TestConnectRestoresPairRecord` | `internal/plugins/iface/vpp/kept_test.go` | AC-10 | |
| `TestLatePairAsksForSync` | `internal/plugins/iface/vpp/lcp_test.go` | AC-11, sent once for an apply, and only when an address was there and sync is on | |
| `TestListenerWaitsForOwedAddress`, `TestListenerRefusesUnownedAddress` | `internal/component/bgp/reactor/reactor_listener_owed_test.go` | AC-12, at the start and at a reload | |
| `TestListenerOpensAfterDuplicateAddressDetection` | `internal/component/bgp/reactor/reactor_listener_owed_test.go` | AC-13, with the address in the first read of the table | |
| `TestOwedAddressRegistry` | `internal/core/network/addresses_test.go` | AC-12, an unregistered owner answers no | |
| `TestOwedAddressesFollowTheApply` | `internal/component/iface/config_apply_test.go` | AC-12, owed from the accepted configuration until its apply has ended well | |
| `TestStartWithholdsWhatACommitWithdraws` | `internal/component/iface/address_owed_test.go` | AC-23, AC-25: the address of an interface with no Linux side where Ze runs is owed until every plugin is ready, and not after a commit on a running Ze | |
| `TestLCPNameLimit` | `internal/plugins/iface/vpp/register_test.go` | AC-14, 15 and 16 characters, a refused character, and the severity with and without a BGP neighbor | |
| `TestFibSourcePriorityBehindSteering`, `TestFibSourceOlderPriorityReported` | `internal/plugins/fib/vpp/routesource_test.go` | AC-15, AC-22 | |
| `TestFibLinuxStaticRouteReported` | `internal/plugins/fib/vpp/routesource_test.go` | AC-15, found and cleared, for a route with a next hop and for each of the three discard routes | |
| `TestVPPSRv6SteeringStaysAheadOfIPRoute` | `internal/plugins/fib/vpp/tables_srv6_test.go` | AC-22, both directions of the change and a leftover after a restart, on a model that orders sources as VPP does | |
| `TestPortPairRefusalKeepsForwarding` | `internal/component/iface/config_apply_test.go` | AC-23, for a port, a VLAN and a tunnel, and the failure of a dummy and of a missing answer | |
| `TestPairNameInUse` | `internal/plugins/iface/vpp/lcp_test.go` | AC-24, for a port, a VLAN, a tunnel, a dummy and a bond: no request sent, no error, and the reason recorded for `ze doctor`. The TAP of the interface's own pair is no name in use, and a device of that name with another index is one. Also the refused VLAN of a paired port | |
| `TestPairSettingsInNamedNamespace` | `internal/plugins/iface/vpp/lcp_integration_linux_test.go` | AC-18, the write in a named namespace, and its error when the write or the read back fails | |
| `TestDefaultNowReturnsTheWriteError`, `TestDefaultNowKeepsOperatorValue` | `internal/component/sysctl/sysctl_test.go` | AC-18 in Ze's own namespace: a refused write and a missing device give an error, and an operator's value stays | |
| `TestApplyRemovesPairWhenSettingFails` | `internal/component/iface/config_apply_test.go` | AC-18, in Ze's own namespace and in a named one: the pair of a port, a VLAN and a tunnel goes and the apply succeeds, and that of a dummy and a bond stays with its finding | |
| `TestPeerNetworkNamespace` | `internal/component/vpp/process_peer_integration_linux_test.go` | A-12, AC-25: a peer in this namespace, a peer in another one, the way through `/proc`, and a peer whose namespace cannot be read | |
| `TestNoPortPairOutsideReach` | `internal/plugins/iface/vpp/lcp_test.go` | AC-25: no port request for another namespace, for one Ze cannot tell and for a name Ze cannot open, and the unchanged request of a dummy and a bond | |
| `TestPairInOtherNamespaceOfSameNameRemoved` | `internal/plugins/iface/vpp/lcp_test.go` | R-11, the device VPP reports is not in the namespace Ze opened | |
| `TestDoctorLCPNetnsVPPElsewhere` | `internal/plugins/iface/vpp/register_test.go` | AC-25, both texts, each a warning | |
| `TestWireguardPeerRoutesWanted` | `internal/plugins/iface/vpp/wireguard_routes_test.go` | AC-26: an address, a prefix inside, the whole prefix as two halves, prefixes outside, a disabled peer, a /31 and a /127, both families, and a next hop that is never Ze's own address | |
| `TestWireguardPeerRoutesFollowPeersAndAddresses`, `TestWireguardPeerRoutesAfterRestart` | `internal/plugins/iface/vpp/wireguard_routes_test.go` | AC-26: only the difference is sent, a route goes before its peer, address or interface, and a leftover of an earlier Ze is removed | |
| `TestVerifyWireguardSource` | `internal/plugins/iface/vpp/verify_wireguard_source_test.go` | AC-27, the refusals and what is not judged | |
| `TestIfaceVPPConfOwnsWireguardSourceAddress` | `internal/plugins/iface/vpp/yang/self_containment_test.go` | AC-27, `source-address` is declared in `ze_vpp`-gated `ze-iface-vpp-conf.yang` augmenting `/iface:interface/iface:wireguard` and absent from always-on `ze-iface-conf.yang` | |
| `TestWireguardSourceOnVPP` | `internal/plugins/iface/vpp/kept_test.go` | AC-27, the address in the request to VPP, and an interface made again when it changes | |
| `TestStaticWinnerLeavesNoFibVPPRoute` | `internal/component/sysrib/sysrib_test.go` | A-6 | |
| `TestSetupLCPPairHostType`, `TestSetupLCPPairKeepsForeignPairOnPort` | `internal/plugins/iface/vpp/lcp_test.go` | AC-17, AC-8 | |
| `TestApplyStopsRouterAdvertisementsOnPair` | `internal/component/iface/config_apply_test.go` | AC-18 | |
| `TestRemoveLCPPairKeepsRecordUntilGone` | `internal/plugins/iface/vpp/lcp_test.go` | AC-19 | |
| `TestDoctorVPPHostRoutes` | `internal/plugins/iface/vpp/register_test.go` | AC-20 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Length of a Linux device name | 1 to 15 | 15 | N/A, an empty name is refused before | 16 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `doctor-vpp-lcp-netns-default` | `test/ui/doctor-vpp-lcp-netns-default.ci` | A default configuration gets no namespace warning | |
| `doctor-vpp-lcp-netns` (changed) | `test/ui/doctor-vpp-lcp-netns.ci` | An explicit `netns dataplane` is still reported. The file omits the leaf today, so it now names it | |
| `doctor-vpp-host-routes` | `test/ui/doctor-vpp-host-routes.ci` | A distant neighbor with no `fib kernel` | |
| `doctor-vpp-lcp-name` | `test/ui/doctor-vpp-lcp-name.ci` | 16 characters are reported before the upgrade, 15 are not | |
| `iface-vpp-wireguard-source-address` | `test/parse/iface-vpp-wireguard-source-address.ci` | A WireGuard interface on VPP with no `source-address`, or with a peer of the other family, is refused with the fix. So is the leaf on the kernel backend | |

### Interop Tests
All run on a real VPP v26.06 on the Linux server, in the `vpp-iface` deployment proof, with the `vpp` block that proof uses for the container and no `lcp` setting. The neighbor is a second container with FRR, joined to the VPP port.

| Test | Location | Peer Daemon | Validates | Status |
|------|----------|-------------|-----------|--------|
| `bgp-session` | `internal/le/test/deployment/vppifacebgp.go` | FRR | AC-5, AC-12, AC-13, AC-16, AC-18 in Ze's namespace for a port and a VLAN, and AC-10 by its Ze restart | |
| `bgp-named-netns` | `internal/le/test/deployment/vppifacebgp.go` | FRR | AC-18 in a named namespace: VPP counts the router advertisements of FRR as received, both settings read 0 on the TAP, and it has no address or default route it was not given | |
| `bgp-setting-refused` | `internal/le/test/deployment/vppifacebgp.go` | none | AC-18 where the settings cannot be written, in Ze's namespace and in a named one: the pair of a port goes and the port forwards, a dummy keeps its pair, and `ze doctor` names the refusal | |
| `bgp-route-wins` | `internal/le/test/deployment/vppifacebgp.go` | FRR | AC-15 with a learned and a typed Linux route, a host `blackhole`, a static route of each kind and a packet to `224.0.0.5`, AC-22 at rest with a Linux route and real packets | |
| `bgp-srv6-change` | `internal/le/test/deployment/vppifacebgpsrv6.go` | FRR + second Ze | AC-22 change (IP to SRv6 and back) and Ze-restart parts with real packets; runs no Linux route | |
| `bgp-vpp-elsewhere` | `internal/le/test/deployment/vppifacebgp.go` | FRR | AC-25: VPP in a network namespace of its own and Ze outside it, with traffic through the port, then both in one namespace with a session. The lab gives VPP that namespace with a container, as a stand-in for a systemd unit. The image is VPP v26.06 with Ze's patches | |
| `bgp-port-without-pair` | `internal/le/test/deployment/vppifacebgp.go` | none | AC-14 with a VLAN whose Linux name has 16 characters beside one of 15, AC-23, AC-24, each with traffic through the port before and after the cause is gone. AC-24 also with a `dummy0` and a `bond0` that Linux has before Ze starts | |
| `bgp-pair-late` | `internal/le/test/deployment/vppifacebgp.go` | none | AC-11, for a dummy in one commit, and for an address given by `vppctl` before the pair | |
| `bgp-bond-move` | `internal/le/test/deployment/vppifacebgp.go` | none | AC-7, AC-8 | |
| `bgp-over-tunnel` | `internal/le/test/deployment/vppifacebgp.go` | FRR | AC-17, and AC-26 with a packet forwarded from another port, before and after a Ze restart, with `vpp lcp enabled` true and false, with both forms of `allowed-ips`, and with a static route that wins while it exists. AC-27 by the handshake with the WireGuard interface of the neighbor's container | |
| `bgp-far-neighbor` | `internal/le/test/deployment/vppifacebgp.go` | FRR | AC-20 | |

## Subsystems changed
- `internal/component/vpp` - the default, description and help of `vpp/lcp/netns`, the seed in the settings parser, the one fixed command that copies the state of the pairs, and the network namespace of the process Ze is connected to.
- `internal/component/sysctl` - the call that sets a default and returns the error of the write.
- `internal/core/sysctl` - the registry through which the interface component reaches that call.
- `internal/component/iface` - the pair steps of the apply, their undo, the pairs of dropped ports, reading the WireGuard `source-address` leaf into `WireguardSpec`, and the answer to which addresses are still owed.
- `internal/plugins/iface/vpp` - host type, foreign pairs, record and readback of pairs, where a pair would go, the look at the name before a request, the two kernel settings of a new device, the routes to WireGuard peers, the `ze_vpp`-gated YANG augment defining `source-address` on `/iface:interface/iface:wireguard` (`ze-iface-vpp-conf.yang`), passing it to VPP, the check that refuses a configuration without a usable one, and the doctor checks.
- `internal/plugins/fib/vpp` - the priority of `ze-fib-vpp`, the finding on an older one, and the finding on a Linux route typed by hand.
- `internal/component/bgp/reactor` - a listener that waits for its address.
- `internal/core/network` - the registry for the addresses still owed.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/component/vpp/yang/ze-vpp-conf.yang`: default, descriptions and help, no new leaf. `internal/plugins/iface/vpp/yang/ze-iface-vpp-conf.yang` (`ze_vpp`-gated via `internal/component/plugin/all/all_ze_vpp.go`): augments `/iface:interface/iface:wireguard` with the VPP-only leaf `source-address` (absent from always-on `ze-iface-conf.yang` and builds without `ze_vpp`) |
| YANG validation constraints | Yes | The new leaf is `zt:ip-address` with `ze:backend "vpp"`, so `backend kernel` refuses it on `ze_vpp` builds and builds without `ze_vpp` do not declare it at all. A name VPP cannot use must not stop a configuration that starts today, so it is a doctor finding |
| YANG custom validators | Yes | `iface-vpp-wireguard-source`, in `internal/plugins/iface/vpp/verify_wireguard_source.go` |
| CLI commands/flags | No | None changed |
| CLI grammar (keyword before value) | No | None changed |
| Editor autocomplete | Yes | The editor offers the new leaf from its YANG, and no code is needed. The path and type of `vpp/lcp/netns` do not change |
| Functional test for new RPC/API | Yes | The five `.ci` files of the test plan |
| Pipe completeness | No | No output handler changes |
| Env var registration | No | None changed |
| Doctor check for runtime dependencies | Yes | `vpp-lcp-netns` changes. New: the observed namespace, a VPP in another namespace, the host routes, the source priority, a port with no Linux side or a pair whose kernel settings failed, a Linux route that hides one of Ze |
| Doctor code per problem class | Yes | `doctor-vpp-lcp-netns`, `doctor-vpp-lcp-plugin` and `doctor-bgp-listener-down` are reused, with their long text corrected. New: `doctor-vpp-host-routes`, `doctor-vpp-lcp-pair`, `doctor-fib-vpp-source-priority`, `doctor-fib-vpp-linux-route` |
| Prometheus counters/metrics | No | None changed |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP protocol surface changes |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `docs/features/interfaces.md`: which VPP interfaces have a Linux side, and in "WireGuard Configuration" the routes Ze adds on VPP and the source address VPP needs |
| 2 | Config syntax changed? | Yes | The new leaf `source-address` of a WireGuard interface: `docs/features/interfaces.md`, "Source address on VPP", and `docs/guide/vpp.md`, "WireGuard peers" |
| 3 | CLI command added/changed? | No | None |
| 4 | API/RPC added/changed? | No | None |
| 5 | Plugin added/changed? | No | None |
| 6 | Has a user guide page? | Yes | `docs/guide/vpp.md`: "How the two halves fit together", the leaf table, "After VPP restarts", Implementation status, a worked BGP example, when to add `fib kernel`, what the ports expose and how the firewall filters it, a host `blackhole` route that VPP copies, that BGP needs Ze and VPP in one network namespace, which WireGuard destinations need a route, the `source-address` a WireGuard interface needs, and the VPP restart after the upgrade |
| 7 | Wire format changed? | No | See Changed-Wire Census |
| 8 | Plugin SDK/protocol changed? | No | None |
| 9 | RFC behavior implemented, changed, or newly proven? | N-A | No protocol behavior changes |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/interop.md`: the new scenarios of `vpp-iface` and their second container |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | The comparison pages name no LCP behavior |
| 12 | Internal architecture changed? | Yes | `docs/research/vpp-deployment-reference.md` (Network Namespace, Architecture, TAP Interface Naming), `docs/architecture/fib/fib-vpp-route-ownership.md` (the priority and its reason), `docs/architecture/iface/management.md` (the pair steps), `docs/architecture/bgp/interface-event-reactions.md` and `docs/architecture/behavior/peer-lifecycle.md` (the wait) |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/architecture/doctor-and-health-checks.md` and `docs/guide/health-checks.md`: the new checks and codes |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | The pages of rows 6, 12 and 15 |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/vpp.md` |
| 18 | Does a page written only for the website cover this area? | Yes | `website/use-cases/site-to-site-vpn/index.md`, "WireGuard constraints": a WireGuard interface on VPP needs a `source-address`. `website/labs/vpp-dataplane/` names no LCP namespace and needs no change |

### Public Pages (BLOCKING when an operator sees the change)
| Page | What changes |
|------|--------------|
| `docs/guide/vpp.md` | As row 6 above, when an interface gets no Linux side, and the checks to run before the upgrade: `ze doctor config <file>`, in the namespace where Ze will run, and `ip link show <name>` for the name of each interface |
| `docs/features/interfaces.md` | As row 1 above |
| `docs/guide/health-checks.md` | The four new codes, and the wait in `doctor-bgp-listener-down` |
| `website/use-cases/site-to-site-vpn/index.md` | As row 18 above |

### Owed corrections
| Page | What it says | What it must say |
|------|--------------|------------------|
| `docs/guide/vpp.md`, "How the two halves fit together" | LCP "mirrors every VPP interface as a TAP device" | The table of "Which interfaces get a Linux side" |
| `docs/research/vpp-deployment-reference.md`, `### Architecture` | "LCP creates TAP mirrors in Linux for every VPP interface" | The same |
| `plan/post-release/features/spec-pppoe-vpp-dataplane.md` | `vpp.lcp.netns` has the default `dataplane` | The default is empty. Nothing is owed if that spec has closed |
| `plan/post-release/features/spec-vrf.md`, the `linux_nl_plugin.so` choice and AC-9, AC-10 | The choice is open, AC-9 says that `fib-vpp` routes "are never overridden by `linux-nl`", and AC-10 adds the Ethernet and VLAN pairs | The choice is made here. AC-9 excepts a Linux route typed by hand, a discard route included, which `ze doctor` names, and keeps the proof for each table. AC-10 keeps the VRF part |

## Design presentation

### What changes
BGP works over VPP's ports with nothing extra in the configuration. Four things make it so. The Linux side of each port is made where Ze runs. Every port, VLAN and tunnel with an address has a Linux side that holds the address. BGP waits for an address that the configuration promises and VPP has not delivered yet, in place of failing the start. And Ze's routes are ahead of the ones Linux learned, and still behind SRv6 steering. A route somebody typed in Linux by hand stays ahead of Ze's, and `ze doctor` names it. That includes a `blackhole` meant for the host only: VPP then drops the traffic it forwards for that prefix.

A router that forwards over VPP today forwards after the upgrade, unless its configuration has a WireGuard interface with no `source-address`: that configuration is refused until the address is written (at `ze start`, Ze runs the last accepted configuration recorded on the router under `doctor-config-rescue`, and exits 1 only when no valid earlier configuration is recorded). Where the Linux side of a port cannot be made, the port works as before without one, and `ze doctor` says why. The same holds for a dummy or a bond whose name another Linux device already has.

BGP needs Ze and VPP in one network namespace. That is so when Ze starts VPP. When Ze's VPP runs in a systemd unit that has a network namespace of its own, it keeps forwarding, and its dummies and bonds keep the Linux side they have there. BGP cannot use its ports, and `ze doctor` says so.

SSH, the web interface and every other service of the router that listens on all addresses become reachable through VPP's ports, as they are through a Linux port. Logins and source lists apply to them as on a Linux port.

The firewall does not. On Linux a `forward` chain filters only what the router passes on. VPP has one chain for everything that arrives, whether its hook is `input`, `forward`, `prerouting` or `ingress`, so a `forward` chain also filters what is for the router itself. If it drops by default, it blocks BGP and SSH to the router until it accepts them. VPP keeps no connection state either, so the chain must also accept the replies to what the router opens itself, by address and port. The guide shows these terms for BGP and SSH.

An operator who named a namespace keeps it. After the upgrade VPP must restart once (subject to C-21 of `plan/post-release/features/spec-vpp-failure-lifecycle.md`), because VPP fixes the priority of Ze's routes when it first sees them. `ze doctor` says so while it is owed.

A BGP neighbor on the port's own subnet needs nothing else. A neighbor further away needs `fib kernel` beside `fib vpp`, so that Linux knows the way back, and `ze doctor` names each neighbor that needs it.

A WireGuard peer is reachable at its tunnel address with no static route, as on Linux. Today VPP has no route that leads to a peer, so it drops that traffic, BGP or not. Ze adds the missing routes from the `allowed-ips` of the peers, behind every route of the operator or of a protocol.

A WireGuard interface on VPP needs a `source-address`, an address of the router. VPP does not choose one, so without it no tunnel comes up. Ze now refuses such a configuration and names the command that sets the address.

### Before and after
1. **Start with `interface { backend vpp; ethernet wan0 { unit default { ipv4 { address [ 192.0.2.1/30 ]; } } } }`, `vpp { enabled true; }` and a BGP peer with local address 192.0.2.1 and remote address 192.0.2.2:**
   - **Before:** Linux has no device for `wan0`. BGP cannot bind 192.0.2.1, and its start fails.
   - **After:** `ip address` shows `wan0` with 192.0.2.1/30. BGP waits until VPP is up, opens its listener, and the session establishes. The learned routes are in VPP.
2. **The same with `unit v100 { vlan-id 100; ... }`:**
   - **Before:** no Linux device.
   - **After:** `wan0.100`, with its address.
3. **`vpp { lcp { netns dataplane; } }`:**
   - **Before:** the TAPs are in `dataplane`, and `ze doctor` warns that BGP cannot bind there.
   - **After:** the same place and the same warning, and each port has its TAP there. When Ze itself runs in `dataplane`, the warning is gone, because BGP binds there.
4. **`netns` omitted, over Ze's own VPP in a systemd unit whose `startup.conf` has `default netns dataplane`:**
   - **Before:** the TAPs are in `dataplane` because Ze names it.
   - **After:** the TAPs are in `dataplane` because VPP was told so. PPPoE works. `ze doctor` names the TAPs and the namespace.
5. **A commit that adds `wan0` to a bond:**
   - **Before:** `wan0` has no pair, and nothing changes in Linux.
   - **After:** the Linux device `wan0` goes away and the bond's device carries the addresses.
6. **A Linux route through `wan0` for 203.0.113.0/24, a prefix BGP also learned:**
   - **Before:** `wan0` has no Linux side, so there is no such route.
   - **After, learned by Linux** from DHCP or another daemon: VPP uses the BGP route.
   - **After, typed by hand** as `ip route add 203.0.113.0/24 via 192.0.2.9`: VPP uses the typed one. `ze doctor` warns with `doctor-fib-vpp-linux-route` and the fix `ip route del 203.0.113.0/24`. If netplan or systemd-networkd writes the route, it must leave that configuration too, and the message says so.
   - **After, `ip route add blackhole 203.0.113.0/24`,** typed to protect the host: VPP drops the traffic it forwards to that prefix, where before it used the BGP route. `ze doctor` gives the same finding and fix, and says that the traffic is dropped.
7. **A BGP peer with remote address 198.51.100.7, on no subnet of the router, and no `fib kernel`:**
   - **Before:** no session, and no reason given.
   - **After:** `ze doctor` warns with `doctor-vpp-host-routes` and the fix. With `fib { kernel { } vpp { } }` the session establishes.
8. **`ssh admin@192.0.2.1` from the network of `wan0`, with SSH listening on 0.0.0.0:**
   - **Before:** no answer. SSH is reachable through Linux ports only.
   - **After:** SSH answers and asks for the login, unless its source list refuses the client.
   - **After, with a firewall chain on `forward` that drops by default:** no answer until that chain accepts TCP port 22 to the router.
9. **`netns core` where no namespace `core` exists, on a router with Ethernet ports only:**
   - **Before:** it starts and forwards, and `ze doctor` gives `doctor-vpp-lcp-netns`.
   - **After:** it starts and forwards, with that finding. The ports have no Linux side, and `ze doctor` also gives `doctor-vpp-lcp-pair` with `ip netns add core`.
10. **`vpp { external true; }` over Ze's own VPP, in a unit whose `startup.conf` does not load `linux_cp_plugin.so`, on such a router:**
    - **Before:** it forwards, and `ze doctor` reports the plugin.
    - **After:** the same.
11. **`ethernet frankfurt-edge` with `vlan-id 100`, 18 characters in Linux:**
    - **Before:** both forward.
    - **After:** both forward. The port has its Linux side, and the VLAN has none. `ze doctor config <file>` says so before the upgrade.
12. **`ethernet ens1f0` over a Mellanox port that stays in Linux as `ens1f0`:**
    - **Before:** it forwards, and Linux has its own `ens1f0`.
    - **After:** the same, and Ze does not touch that device. `ze doctor` names it. BGP over the port needs an entry with another name and `os-name`.
13. **A prefix with an SRv6 service, for which Linux or Ze also has an IP route:**
    - **Before:** VPP adds the SRv6 header.
    - **After:** the same.
14. **`vpp { external true; }` over Ze's own VPP, in a systemd unit with a network namespace of its own, with a port, a dummy and a BGP peer on the port:**
    - **Before:** the port forwards, the dummy's TAP is in the namespace `dataplane` when VPP can open one, and BGP fails its start.
    - **After:** the port forwards, and the dummy's TAP is in the namespace of the unit. BGP runs with its other peers. `ze doctor` says that VPP runs in another network namespace, and to run both in one. When the unit no longer has a namespace of its own, the session establishes.
15. **`wireguard wg0` with 10.0.0.1/24 and a peer whose `allowed-ips` is 10.0.0.2/32, and a host behind another port that sends to 10.0.0.2:**
    - **Before:** VPP drops the packet, unless the operator wrote a route to 10.0.0.2/32 by `wg0`. This was read in the VPP source and measured for the router's own packets only.
    - **After:** the packet reaches the peer. A route the operator wrote still wins.
16. **`dummy dummy0` with `netns` omitted, on a host that has a `dummy0` of its own:**
    - **Before:** VPP's TAP `dummy0` is in the namespace `dataplane`, when that exists, away from the `dummy0` of the host.
    - **After:** VPP has the dummy and its address, and it forwards. It has no Linux side, the `dummy0` of the host is not touched, and `ze doctor` gives `doctor-vpp-lcp-pair`. Under another name the dummy gets its TAP in Ze's namespace.
17. **`wireguard wg0` on VPP with no `source-address`:**
    - **Before:** the configuration is accepted, and the tunnel never comes up: VPP sends the handshake from `0.0.0.0`.
    - **After:** the configuration is refused at commit, reload, `ze config validate`, and startup config load (at `ze start`, Ze runs the last accepted configuration recorded on the router under `doctor-config-rescue` and exits 1 only when no valid earlier configuration is recorded), with the fix `set interface wireguard wg0 source-address <address of this router>`. With an address of the router the tunnel comes up.

### Alternatives set aside
| Alternative | Why set aside |
|-------------|---------------|
| Leave the route to a WireGuard peer to the operator, with a finding | On Linux the same configuration works with no route |
| Let Ze choose the source address of a WireGuard interface, or accept `auto` | VPP keeps the address it got when the interface was made. A choice made then from the routes goes wrong when they change, and the tunnel stops with no message |
| Pair the ports also in a namespace Ze cannot reach | No service of Ze could use them. Ze could not see a name that is in use there, nor stop router advertisements |
| Let Ze enter the namespace of the VPP process and work there | It needs rights over the namespace of another process, and BGP would still not bind there: a listener in another namespace was dropped on 2026-12-21 |
| Refuse Ze's own VPP when it runs in another namespace than Ze | It forwards today, and would stop at the upgrade. This spec refuses no VPP. The refusal of a VPP that is not Ze's own is a ruling of 2026-12-24, and belongs to `plan/post-release/features/spec-vpp-failure-lifecycle.md` and `plan/post-release/features/spec-vpp-embedded-runtime.md` |
| Write the two kernel settings by the sysctl event, as for other interfaces | A failed write is only logged, so the apply could not remove the pair |
| Priority `0x0f` for Ze's routes, ahead of every Linux copy | It is ahead of SRv6 steering too, so service traffic would lose its header while a route changes |
| Fail the commit or the start when the Linux side of a port cannot be made, or the Linux name of a VLAN is too long | A router that forwards today would not start after the upgrade |
| Shorten a long name | Two VLANs could get one name, and the operator would not find the name in the configuration |
| Keep `"dataplane"` with a BGP-only `listen netns` leaf, or a namespace wrapper for all of Ze | Rejected and dropped by Thomas, 2026-11-24 and 2026-12-21 |
| Remove `vpp.lcp.netns` | It would take the setting from operators who run Ze inside a named namespace |
| Leave `linux_nl_plugin.so` out, so that no Linux route is copied | It also opens VPP to local multicast, so OSPF would stop. It does not hold when a systemd unit's `startup.conf` starts Ze's VPP with the plugin enabled |
| Rely on VPP's `lcp-auto-subint` for VLANs | It acts only when the VLAN is made, and hides a failure |
| Pair every interface VPP reports, whether configured or not | A port the operator did not configure would appear in Linux |
| Make BGP wait for any absent address | A mistyped local address would start a router with a dead listener. Today's refusal is kept for it |
| Start BGP only after VPP is up | A VPP that does not come up would hold BGP on every other interface |
| Bind BGP to an address Linux does not hold, with a free-bind option | A mistyped address would look healthy, on the kernel backend too |
| Give Linux Ze's routes by default | It doubles the route table of every VPP router for peers most do not have, and changes what `fib kernel` means |
| Copy addresses to a late pair by removing and adding them | It would cut forwarding on the interface for that time |

### Documents departed from
none

### Choices for Thomas
none

## Implementation Steps

The order matters: Ze's routes must be ahead of Linux's before the TAPs share its namespace. Each phase leaves the tree working and can land alone.

1. **Phase 1: Measure, then wiring (failing tests first)** -- before any code, a probe of a real VPP v26.06 answers A-1, A-2, A-3, A-4, A-5, A-7, A-8, A-9 and A-10 with one line each. A second one, `lcpprobe2.sh`, answers A-11 with three lines and A-12 with one. Then the lab scenario `bgp-session` with its FRR neighbor, and the unit and `.ci` tests of Phases 2 to 5.
   - Verify: the first probe is done, on 2026-12-24: nine PASS lines, each recorded in the Assumptions table and in the Facts it proves. The second ran the same day: PASS for GRE, IPv6 and A-12, FAIL for WireGuard, which gave the design its routes to WireGuard peers. With a route for half of the prefix added to its WireGuard part (A-13), it ran again and gave four PASS lines. A FAIL changes the design before the phase that rests on it. Then `bgp-session` fails because BGP does not start.
2. **Phase 2: Ze's routes win in VPP** -- the priority, its finding, and the page.
   - Verify: `./le test unit pkg path ./internal/plugins/fib/vpp/`, and `bgp-route-wins` in the lab, with the TAP of a dummy and `netns ""`.
3. **Phase 3: The namespace** -- the three defaults, readback, the runtime check.
   - Verify: `./le test unit pkg path ./internal/component/vpp/`, `./le test unit pkg path ./internal/plugins/iface/vpp/`, `./le test functional ui`.
4. **Phase 4: Ports and VLANs** -- where a pair would go, the pair steps, a port that gets no Linux side and its finding, the record after a restart, the look at the name, the late pair, the call to the sysctl component, and the kernel settings of a TAP in both namespaces.
   - Verify: `./le test unit pkg path ./internal/component/iface/`, `./le test unit pkg path ./internal/component/sysctl/`, `./le test unit pkg path ./internal/core/sysctl/`, `./le test unit pkg path ./internal/component/vpp/`, `./le test unit pkg path ./internal/plugins/iface/vpp/`, `./le test functional ui`, `bgp-port-without-pair`, `bgp-vpp-elsewhere` without its session, and the whole `vpp-iface` proof.
5. **Phase 5: BGP waits** -- the core registry, the interface component's answer, the listener.
   - Verify: `./le test unit pkg path ./internal/component/bgp/reactor/`, `./le test unit pkg path ./internal/core/network/`, then `bgp-session` and the whole of `bgp-vpp-elsewhere` pass. This phase completes the operator's goal for ports and VLANs.
6. **Phase 6: Tunnels and distant neighbors** -- the source address of a WireGuard interface and the routes to its peers first, because they fix defects that need no TUN, then the TUN, and the host routes check.
   - Verify: `./le test unit pkg path ./internal/plugins/iface/vpp/`, `./le test functional parse`, `bgp-over-tunnel` and `bgp-far-neighbor`.
7. **Phase 7: Documentation** -- every page of the checklist, and the owed corrections.
   - Verify: `./le doc check all`. It does not judge what a page says, so the closure also lists each statement of AC-21 with the page and the section that make it.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every interface kind of the table in "Which interfaces get a Linux side" has a test |
| Order | Pair removal, members, VLANs (each set up as it is made), pair, MPLS input, admin state, address. An address that an operation adds earlier reaches the TAP by the sync command. A route to a WireGuard peer is added after its peer and its address, and goes before either |
| Undo | Only what this apply made is removed, and only what it removed is made again |
| Wait | The wait is decided in one place. An address nobody owes is refused as today |
| Address watch | The address of a waiting listener is acted on when the kernel next reports it, although an earlier read held it |
| Kernel backend | No request, setting or finding of this spec reaches a router on the kernel backend, apart from AC-13 |
| Process boundary | With the interface plugin in another process the registry has no owner in the daemon, and BGP refuses as today. With no sysctl component in the interface component's process, the backend's worker writes the two settings itself, and its error reaches the apply |
| Where a pair would go | Decided once for each apply, before the first request, and again when Ze connects to VPP. A failure to read the namespace of the VPP process is "cannot tell", never "the same" |
| Rule: `ai/rules/testing.md` | The changed doctor tests keep their coverage of an explicit value |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| A BGP session and a learned route over a VPP port by default | `bgp-session` in the report of `./le test deployment vpp-iface` |
| The empty default in three places | `TestLCPNetnsDefaultsAgree` |
| Ze's routes ahead of Linux's | `bgp-route-wins` |
| Doctor findings | `./le test functional ui` |
| Pages and anchors | `./le doc check all` |
| The statements of AC-21 | A list in the closure: each statement, its page and its section, read there |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Exposure | The guide states which listeners the ports reach, and that the firewall on VPP filters the router's own traffic by the chain that filters forwarded traffic. No login, source list or firewall rule is bypassed for a TAP |
| Identity of the VPP process | Its namespace is asked through the kernel handle of the API socket's peer. The way through `/proc` checks that handle after the read, so another process with the same number is never taken for VPP |
| Input validation | A namespace name VPP reports is checked as a configured one before a path is built from it. The name of a device cannot leave its request field |
| Isolation an operator asked for | An explicit namespace is never replaced by the default |
| Command to VPP | One fixed text, with no value from outside |
| Untrusted neighbors | A router advertisement changes nothing on a TAP |

### Failure Routing
| Failure | Route To |
|---------|----------|
| VPP does not behave as "What VPP does with a pair" says | Correct the table and the assumption, then the step that rests on it. Do not work around it in the test |
| A checksum or offload fault on the TAP path (A-4) | Turn the offload off on the TAP in the backend, with the evidence in the page |
| An existing `vpp-iface` scenario turns red | A pair step runs at the wrong place: Phase 4 |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights
- The default namespace alone would not have helped: with no Linux side on a port there is nothing to bind to, and with one, BGP had already failed its start.

## Owned journal rows
none

## Key Design Decisions
| Decision | Reason |
|----------|--------|
| One pair step, after the VLANs and before the addresses the apply adds | VPP copies an address only to a pair that exists, and the VRF work needs the same point |
| The Linux name is the configured name | It is the name the operator knows, and it fits Linux where VPP's own port names do not |
| Raise Ze's priority to `0x10` in place of leaving `linux-nl` out | It keeps multicast, holds when a systemd unit starts Ze's VPP, and stays behind SRv6 steering |
| A port, VLAN or tunnel with no Linux side forwards, with a finding | It forwards today, and only BGP and the router's own services need the Linux side |
| BGP waits only for an address that is owed | A mistake in the configuration is still refused, and essential services are still not cut down |
| The answer crosses `internal/core/network` | BGP already gets the address watch there, and neither side learns of the other |
| An empty setting accepts the namespace VPP reports | It asks for none, so nothing contradicts it, and PPPoE can use the pair |
| Ze compares its namespace with that of the VPP process before it pairs a port | An empty name means VPP's namespace, which is Ze's only when both run in one |
| Where Ze cannot reach the namespace, a port gets no pair, and a dummy or a bond gets the one it has today | The port forwards without one, and what works today keeps working |
| A dummy or a bond whose name is in use gets no pair, and the commit succeeds | The new default can bring its TAP beside a device of that name, and a router that starts today must start after the upgrade |
| A runtime finding outside BGP is a warning | Only BGP knows its running neighbors, and it has its own error for a listener that is not open |
| The two kernel settings are written by a call that returns its error | The apply can remove a pair only when it learns that the write failed |
| The VPP interface backend routes a WireGuard interface's own prefix to its peers, at `0x90` | It holds the peers and the addresses. Behind every route of an operator or a protocol, these fill a gap and override nothing |
| The operator names the source address of a WireGuard interface on VPP, and a configuration without it is refused | VPP chooses none, so the tunnel cannot come up. A refusal that names the command is better than a tunnel that stays down with no message |

## Known Limitations
- When the `allowed-ips` of two WireGuard peers overlap, VPP sends by the first peer that matches, where Linux takes the longest prefix. That is so for every route over WireGuard on VPP today.
- A Linux route typed by hand stays ahead of Ze's route for the same prefix, because VPP has no priority between it and SRv6 steering. That holds for a route through a port and for a `blackhole`, `unreachable` or `prohibit` route. `ze doctor` names it.
- Every Linux copy in a named routing table is ahead of Ze's static routes of that table, because the static plugin writes those under VPP's API source.
- BGP does not work over the ports of a VPP that runs in another network namespace than Ze. `ze doctor` says so (AC-25).
- When Ze and a VPP that does not see the same files each have a namespace of one name, Ze sees that only after VPP has made the pair. It then removes the pair. If VPP's namespace held a device of the wanted name, VPP can have changed the state of that device in between.
- In a namespace Ze cannot open, Ze cannot see whether a name is in use. A dummy or a bond still asks for its pair there, as today, so VPP can join a TAP of that name.
- `ze doctor` compares a named namespace with that of the process that runs the check. Run from a shell in another namespace than Ze, `ze doctor config <file>` answers for that shell.
- On VPP one firewall chain filters everything that arrives, for the router and through it. That is how the VPP firewall works today, and this spec does not change it.
- OSPF, IS-IS and VRRP do not work over VPP ports yet, although the Linux side is there: `plan/post-release/features/spec-dataplane-seams-2-backend-typed-index.md`.
- With `vpp lcp sync false`, no address reaches Linux and BGP cannot bind. The guide says so beside the leaf.
- When VPP restarts, the TAPs and their addresses go away, so BGP sessions over the ports end and come back. `plan/post-release/features/spec-vpp-failure-lifecycle.md` owns what the neighbors see.
- After the upgrade, a VPP that keeps running (applies when C-21 of `plan/post-release/features/spec-vpp-failure-lifecycle.md` keeps the running unit VPP rather than restarting it) keeps the older priority until it restarts, and `ze doctor` reports it.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of feature code, not only tests
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry positive testable assertions and Permitted Survivors
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist and Documentation Update Checklist answered Yes/No/N-A with evidence

### Goal Gates (MUST pass)
- [ ] AC-1..AC-27 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests of Implementation Steps pass, run in the main checkout by the main thread
- [ ] Feature code integrated in every directory of Subsystems changed, not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional `.ci` tests pass

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `./le spec review record`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/features/spec-bgp-netns.md` only, in the same `./le commit create` script

## Implementation Summary

### What Was Implemented
- **Default LCP namespace (`internal/component/vpp`, `internal/plugins/iface/vpp`):** Changed `vpp/lcp/netns` default from `"dataplane"` to `""` in `internal/component/vpp/yang/ze-vpp-conf.yang`, `ParseSettings` (`internal/component/vpp/config.go`), and `checkVPPLCPNetns` (`internal/plugins/iface/vpp/doctor.go`). `GetLCPPair` (`internal/plugins/iface/vpp/lcp_query.go`) returns the namespace VPP reports under an empty setting. `peerNetnsMatch` (`internal/component/vpp/process_peer_netns_linux.go`) determines VPP's network namespace via `PIDFD_GET_NET_NAMESPACE` with `/proc/<pid>/ns/net` fallback verified by `w.descriptor.Exited()`. `ExecuteLCPSync` (`internal/component/vpp/lcp_sync.go`) runs fixed `"lcp lcp-sync on"` when newly paired interfaces already hold addresses and `vpp.lcp.sync` is true.
- **Linux side for ports, VLANs, tunnels, dummies and bonds (`internal/component/iface`, `internal/plugins/iface/vpp`, `internal/core/sysctl`, `internal/component/sysctl`):** Added the host-side apply/removal/undo steps (`internal/component/iface/host_side.go`, `host_side_apply.go`, `host_side_settings.go`) and VPP pair planning/state/readback (`internal/plugins/iface/vpp/host_side.go`, `host_side_state.go`, `host_netns.go`, `host_netns_linux.go`, `lcp.go`, `lcp_netns.go`, `lcp_taps.go`, `kept.go`). Ethernet ports, VLANs, dummies, bonds and VXLAN tunnels get TAPs; GRE, IPIP and WireGuard get TUNs. VXLAN tunnels resolve and pass VPP's `ethernet-input` node index. Before creating any pair Ze checks name legality (1..15 chars, allowed charset) and existing Linux devices; collisions leave the existing Linux device untouched and record `doctor-vpp-lcp-pair`. Added synchronous `sysctl.SetDefaultNow` (`internal/core/sysctl/default_now.go`, `internal/component/sysctl/default_now.go`) and namespace worker (`internal/plugins/iface/vpp/host_netns_linux.go`) to enforce `accept_ra=0` and `autoconf=0` with readback.
- **BGP listener wait (`internal/core/network`, `internal/component/iface`, `internal/component/bgp/reactor`):** Added core registry `network.RegisterOwedAddressCheck` / `network.AddressOwed` (`internal/core/network/address_owed.go`) and IPv6 DAD tentative detection (`internal/core/network/address_detection_linux.go`). Interface component tracks owed addresses (`internal/component/iface/address_owed.go`) from config acceptance through apply (and across boot until plugins are ready). `startListenerForAddressPort` (`internal/component/bgp/reactor/listen_wait.go`) waits on owed or tentative addresses, reports `doctor-bgp-listener-down`, and clears the address from seen-addresses so `handleAddressAdded` opens the listener as soon as it becomes usable.
- **VPP FIB route priority and doctor checks (`internal/plugins/fib/vpp`, `internal/plugins/iface/vpp`):** Raised `fibSourcePriority` (`internal/plugins/fib/vpp/routesource.go`) to `0x10` (behind VPP interface routes `0x03`, SRv6 steering `0x10`, and static `lcp-rt` `0x10`; ahead of `lcp-rt-dynamic` `0x11`). Added `doctor-fib-vpp-source-priority` and `doctor-fib-vpp-linux-route` (`internal/plugins/fib/vpp/doctor_source_order.go`), plus `doctor-vpp-lcp-pair`, `doctor-vpp-host-routes`, observed/remote-netns `doctor-vpp-lcp-netns`, and updated `doctor-vpp-lcp-plugin` (`internal/plugins/iface/vpp/doctor_lcp_config.go`, `doctor_lcp_netns.go`, `doctor_lcp_pair.go`, `register_doctor_codes.go`).
- **WireGuard peer routes and VPP `source-address` (`internal/plugins/iface/vpp`, `internal/plugins/iface/vpp/yang`, `internal/component/iface`):** Added `ze_vpp`-gated `source-address` augment in `internal/plugins/iface/vpp/yang/ze-iface-vpp-conf.yang` (registered via `internal/component/plugin/all/all_ze_vpp.go`), validator `verifyWireguardSourceTree` (`internal/plugins/iface/vpp/verify_wireguard_source.go`), VPP creation/recreation handling (`internal/plugins/iface/vpp/wireguard.go`), and peer-route programming under `ze-wireguard` at priority `0x90` (`internal/plugins/iface/vpp/wireguard_routes.go`).
- **Real-VPP deployment proofs (`internal/le/test/deployment`):** Added 11 real-VPP + FRR interop scenarios (`bgp-route-wins`, `bgp-session`, `bgp-port-without-pair`, `bgp-pair-late`, `bgp-bond-move`, `bgp-vpp-elsewhere`, `bgp-setting-refused`, `bgp-named-netns`, `bgp-over-tunnel`, `bgp-far-neighbor`, `bgp-srv6-change`) in `vppifacebgp*.go`.

### Bugs Found/Fixed
- **Live VPP backend tracking across restarts (`54c4f387be`):** Active VPP backend reference could outlive a closed backend instance. Fixed in `internal/component/iface` and `internal/plugins/iface/vpp`, covered by `TestActiveVPPBackendTracksLiveLifecycle`.
- **Port LCP pair replacement when configured name changes (`a85281edb3`):** Changing an Ethernet port's configured name left the earlier LCP pair in place. Fixed in `internal/component/iface/host_side_apply.go` (`TestApplyRenamesPortHostSide`).
- **Doctor `vpp.lcp` default when block is omitted (`647c151368`):** Omitting the `vpp.lcp` container skipped the `doctor-vpp-lcp-plugin` check instead of honoring the YANG default `enabled true`. Fixed in `internal/plugins/iface/vpp/doctor.go` (`TestCheckVPPLCPPluginMissingWhenLCPBlockOmitted`).
- **VPP bond member `MasterIndex` and Ze bond name preservation (`9bd659135a`, `c57506d16e`):** `GetLink` and `GetInterface` omitted `MasterIndex` on adopted bond members, and `fillBondInfos` overwrote the Ze bond name needed for `GetLink` lookups. Fixed in `internal/plugins/iface/vpp` (`TestVPPGetLinkReportsAdoptedBondMemberMaster`).
- **GTSM TTL leaf classification (`35025453da`):** `gtsm` treated any `ttl set 1..254` (such as eBGP over tunnel `ttl set 1`) as kernel GTSM rather than only `ttl set 255`. Fixed in `internal/component/gtsm` (`TestGTSMInUseFollowsTTLLeaves`).
- **Lab harness sequencing bugs (`6a0f0f5260`, `5bc67ca591`, `75159bd33a`):** Reset VPP between fresh-start sub-steps in `bgp-port-without-pair`, and ordered WireGuard IPv6 address + `fe80::9/64` link-local assignment on the FRR peer container in `bgp-over-tunnel`.
- **Stale VXLAN/WireGuard sentence in `docs/guide/vpp.md` (Commit A):** Replaced "BGP over VXLAN and over WireGuard has the same Linux device, and is not proven yet." with the verified `bgp-over-tunnel` proof statement.

### Documentation Updates
- **Architecture & reference docs updated:** `docs/research/vpp-deployment-reference.md`, `docs/architecture/fib/fib-vpp-route-ownership.md`, `docs/architecture/iface/README.md`, `docs/architecture/iface/management.md`, `docs/architecture/iface/logical-name-resolution.md`, `docs/architecture/bgp/interface-event-reactions.md`, `docs/architecture/behavior/peer-lifecycle.md`, `docs/architecture/core-design.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/architecture/gtsm.md`, `docs/architecture/testing/interop.md`.
- **Public pages updated (matching `### Public Pages`):**
  - `docs/guide/vpp.md` — updated in earlier `spec-bgp-netns` commits and finalized in Commit A (repaired stale VXLAN/WireGuard sentence).
  - `docs/features/interfaces.md` — updated in earlier `spec-bgp-netns` commits; `features/interfaces.md` `Doc review` renewed on 2026-12-25 in Commit A.
  - `docs/guide/health-checks.md` — updated in earlier `spec-bgp-netns` commits (`doctor-vpp-lcp-pair`, `doctor-vpp-host-routes`, `doctor-fib-vpp-source-priority`, `doctor-fib-vpp-linux-route`, `doctor-bgp-listener-down`).
  - `docs/guide/dataplane-features.md` — updated in `54c4f387be` (dataplane feature matrix refreshed).
  - `website/use-cases/site-to-site-vpn/index.md` — updated in earlier `spec-bgp-netns` commits (`source-address` constraint on VPP WireGuard).
- **News fragment:** `website/changes/fragments/bgp-netns.md` (Commit A), listing all 7 changed public/reference pages under `pages:` and confirming `checked:` for unchanged owed pages (`docs/guide/pppoe.md`, `website/compare/nos.md`, `website/use-cases/fttp-cpe/index.md`) after reading each in full.
- **`./le doc check all` result:** Zero findings in any `spec-bgp-netns` page, anchor, YANG description, coverage, or digest (unrelated foreign working-tree findings from other sessions: `show log levels` catalog drift, `docs/functional-tests.md`, `docs/guide/configuration.md`, `internal/exabgp`).
- **Wiki pages behind (`./le doc pages list spec bgp-netns`):** 8 pages owed to the next `/ze-doc-update` wiki sync: `architecture.md`, `configuration-interfaces.md`, `dataplane-features.md`, `health-checks.md`, `iface-dhcp.md`, `iface-netlink.md`, `interface.md`, `vpp.md`.

### Deviations from Plan
- **`ze-iface-vpp-conf.yang` augment (`1ba09a5a97`, `8d8b7f5643`):** The initial draft considered placing `source-address` in `ze-iface-conf.yang`. Aligned with `docs/architecture/config/yang-config-design.md` (client settings live in the feature's gated module) by declaring `source-address` in `ze_vpp`-gated `internal/plugins/iface/vpp/yang/ze-iface-vpp-conf.yang` augmenting `/iface:interface/iface:wireguard`, verified by `TestIfaceVPPConfOwnsWireguardSourceAddress`.
- **Additional lab-discovered fixes:** Fixed `gtsm` TTL-255 classification (`35025453da`), adopted bond `MasterIndex` / name preservation (`9bd659135a`, `c57506d16e`), omitted `vpp.lcp` block doctor check (`647c151368`), and port rename LCP replacement (`a85281edb3`), each discovered while bringing the 11 real-VPP BGP deployment scenarios to 19/19 green.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | A-11 initially assumed WireGuard on VPP routes tunnel traffic like point-to-point GRE/IPIP without per-peer FIB routes | VPP WireGuard treats the interface prefix as a LAN and drops peer traffic unless a FIB route points to each peer's `allowed-ips` next hop | Phase 1 `lcpprobe2.sh` probe on real VPP v26.06 (2026-12-24) | Added `ze-wireguard` FIB source (`0x90`) and `wireguard_routes.go` (AC-26), verified by A-13 and `bgp-over-tunnel` |
| approach | Initial `source-address` leaf was considered on always-on `ze-iface-conf.yang` | `docs/architecture/config/yang-config-design.md` requires VPP-only leaves to live in `ze_vpp`-gated `ze-iface-vpp-conf.yang` so non-VPP builds never carry them | Design review alignment (`1ba09a5a97`, `8d8b7f5643`) | Moved leaf into `internal/plugins/iface/vpp/yang/ze-iface-vpp-conf.yang` with `TestIfaceVPPConfOwnsWireguardSourceAddress` |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| 1. Default LCP namespace changed from `"dataplane"` to `""` | Done | `internal/component/vpp/yang/ze-vpp-conf.yang`, `internal/component/vpp/config.go` (`ParseSettings`), `internal/plugins/iface/vpp/doctor.go` (`checkVPPLCPNetns`) | Verified by `TestLCPNetnsDefaultsAgree` and `doctor-vpp-lcp-netns-default.ci` |
| 2. Linux side (TAP/TUN) for ports, VLANs, tunnels, dummies and bonds | Done | `internal/component/iface/host_side_apply.go`, `internal/plugins/iface/vpp/host_side.go`, `internal/plugins/iface/vpp/lcp.go` | Verified by unit tests and `bgp-session`, `bgp-over-tunnel`, `bgp-bond-move`, `bgp-port-without-pair` |
| 3. BGP waits for owed and tentative addresses instead of failing start | Done | `internal/core/network/address_owed.go`, `internal/component/iface/address_owed.go`, `internal/component/bgp/reactor/listen_wait.go` | Verified by `TestListenerWaitsForOwedAddress`, `TestListenerOpensAfterDuplicateAddressDetection`, `bgp-session` |
| 4. Ze's routes win over Linux dynamic copies in VPP while staying behind SRv6 steering | Done | `internal/plugins/fib/vpp/routesource.go` (`fibSourcePriority = 0x10`), `internal/plugins/fib/vpp/doctor_source_order.go` | Verified by `TestFibSourcePriorityBehindSteering`, `bgp-route-wins`, `bgp-srv6-change` |
| 5. WireGuard peer routes in VPP (`ze-wireguard` at `0x90`) | Done | `internal/plugins/iface/vpp/wireguard_routes.go` | Verified by `TestWireguardPeerRoutesWanted`, `TestWireguardPeerRoutesAfterRestart`, `bgp-over-tunnel` |
| 6. WireGuard VPP `source-address` (`ze_vpp` YANG augment + validator + VPP creation) | Done | `internal/plugins/iface/vpp/yang/ze-iface-vpp-conf.yang`, `internal/plugins/iface/vpp/verify_wireguard_source.go`, `internal/plugins/iface/vpp/wireguard.go` | Verified by `TestIfaceVPPConfOwnsWireguardSourceAddress`, `TestVerifyWireguardSource`, `iface-vpp-wireguard-source-address.ci`, `bgp-over-tunnel` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestParseSettings`, `TestManagedStartupDefaultsAndExplicitHugepagesPreserveOutput`, `TestLCPNetnsDefaultsAgree` | Empty default in YANG, parser, doctor |
| AC-2 | Done | `TestDoctorLCPNetnsDefaultSilent`, `TestDoctorLCPNetnsOwnNamespaceSilent`, `doctor-vpp-lcp-netns-default.ci`, `doctor-vpp-lcp-netns.ci` | Own namespace silent; foreign/absent keeps warning |
| AC-3 | Done | `TestGetLCPPairEmptySettingReturnsReportedNamespace`, `TestVPPPrepareUsesReportedNamespace` | PPPoE opens device in reported namespace |
| AC-4 | Done | `TestDoctorLCPNetnsObserved` | Runtime finding for observed foreign TAP namespace |
| AC-5 | Done | `TestApplyPairsPortsBeforeAddresses`, `bgp-session` | Port + VLAN paired before addresses; idempotent reapply |
| AC-6 | Done | `TestApplySkipsPairForMembersAndMirrors` | Bond members and mirror destinations get no pair |
| AC-7 | Done | `TestApplyMovesPairWithBondMembership`, `bgp-bond-move` | Pair removed before enslaving, restored on release |
| AC-8 | Done | `TestApplyRemovesPairOfDroppedPort`, `TestSetupLCPPairKeepsForeignPairOnPort`, `bgp-bond-move` | Dropped port pair removed; foreign pair preserved |
| AC-9 | Done | `TestApplyUndoKeepsEarlierPairs` | Failed commit undoes only pairs created/removed by that apply |
| AC-10 | Done | `TestConnectRestoresPairRecord`, `bgp-session` | Ze restart adopts pair records on running VPP |
| AC-11 | Done | `TestLatePairAsksForSync`, `bgp-pair-late` | Fixed `lcp lcp-sync on` copies pre-existing addresses |
| AC-12 | Done | `TestListenerWaitsForOwedAddress`, `TestListenerRefusesUnownedAddress`, `TestOwedAddressRegistry`, `TestOwedAddressesFollowTheApply`, `bgp-session` | Owed address waits; unowned refused |
| AC-13 | Done | `TestListenerOpensAfterDuplicateAddressDetection`, `bgp-session` | Tentative IPv6 address cleared from seen map and opened after DAD |
| AC-14 | Done | `TestLCPNameLimit`, `doctor-vpp-lcp-name.ci`, `bgp-port-without-pair` | 15-char succeeds, 16-char / illegal char skipped with `doctor-vpp-lcp-pair` |
| AC-15 | Done | `TestFibSourcePriorityBehindSteering`, `TestFibSourceOlderPriorityReported`, `TestFibLinuxStaticRouteReported`, `bgp-route-wins` | Priority `0x10`, multicast preserved, static/discard Linux routes reported |
| AC-16 | Done | `bgp-session` (real VPP v26.06 + FRR, pass 1m50s at `75159bd33a`) | IPv4+IPv6 BGP over port + VLAN, traffic, Ze restart + VPP restart |
| AC-17 | Done | `TestSetupLCPPairHostType`, `bgp-over-tunnel` (real VPP v26.06 + FRR, pass 6m20s at `75159bd33a`) | GRE, IPIP, WireGuard (TUN) and VXLAN (TAP) with TTL 1 |
| AC-18 | Done | `TestApplyStopsRouterAdvertisementsOnPair`, `TestDefaultNowReturnsTheWriteError`, `TestDefaultNowKeepsOperatorValue`, `TestPairSettingsInNamedNamespace`, `TestApplyRemovesPairWhenSettingFails`, `bgp-named-netns`, `bgp-setting-refused` | `accept_ra=0`/`autoconf=0` in Ze's and named namespaces; refusal rollback |
| AC-19 | Done | `TestRemoveLCPPairKeepsRecordUntilGone` | Failed delete retains pair record; `INVALID_SW_IF_INDEX` clears it |
| AC-20 | Done | `TestDoctorVPPHostRoutes`, `doctor-vpp-host-routes.ci`, `bgp-far-neighbor` | Distant peer warned without `fib kernel`, establishes with both |
| AC-21 | Done | Documentation Verified table below + `docs/guide/vpp.md`, `docs/features/interfaces.md`, `docs/guide/health-checks.md`, `website/use-cases/site-to-site-vpn/index.md` | Every required statement verified against published page + section |
| AC-22 | Done | `TestVPPSRv6SteeringStaysAheadOfIPRoute`, `bgp-route-wins`, `bgp-srv6-change` (pass 1m50s at `75159bd33a`) | SRv6 steering stays ahead at rest, across IP/SRv6 transitions, and after Ze restart |
| AC-23 | Done | `TestPortPairRefusalKeepsForwarding`, `TestStartWithholdsWhatACommitWithdraws`, `bgp-port-without-pair` (pass 2m39s at `75159bd33a`) | Port forwards without pair; doctor reports cause and clears on recovery |
| AC-24 | Done | `TestPairNameInUse`, `bgp-port-without-pair` | Existing Linux device untouched for ports, VLANs, tunnels, dummies, bonds |
| AC-25 | Done | `TestPeerNetworkNamespace`, `TestNoPortPairOutsideReach`, `TestPairInOtherNamespaceOfSameNameRemoved`, `TestDoctorLCPNetnsVPPElsewhere`, `bgp-vpp-elsewhere` (pass 35s at `75159bd33a`) | VPP in foreign netns skips port pairs, keeps dummy/bond pairs, warns clearly |
| AC-26 | Done | `TestWireguardPeerRoutesWanted`, `TestWireguardPeerRoutesFollowPeersAndAddresses`, `TestWireguardPeerRoutesAfterRestart`, `bgp-over-tunnel` | Forwarded + router traffic reaches WireGuard peers with LCP on and off |
| AC-27 | Done | `TestIfaceVPPConfOwnsWireguardSourceAddress`, `TestVerifyWireguardSource`, `TestWireguardSourceOnVPP`, `iface-vpp-wireguard-source-address.ci`, `bgp-over-tunnel` | `ze_vpp`-gated `source-address` required on VPP, refused on kernel, handshake completes |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| All 48 planned unit tests | Done | `internal/component/vpp/`, `internal/plugins/iface/vpp/`, `internal/plugins/iface/vpp/yang/`, `internal/component/iface/`, `internal/component/bgp/reactor/`, `internal/core/network/`, `internal/plugins/fib/vpp/`, `internal/component/sysctl/`, `internal/component/sysrib/`, `internal/component/l2tp/pppoe/dataplane/vpp/` | Verified present by `git grep`; Linux unit suites passed (`5bc67ca591`, `647c151368`) |
| 5 regression unit tests added during lab verification | Done | `TestActiveVPPBackendTracksLiveLifecycle`, `TestApplyRenamesPortHostSide`, `TestCheckVPPLCPPluginMissingWhenLCPBlockOmitted`, `TestVPPGetLinkReportsAdoptedBondMemberMaster`, `TestGTSMInUseFollowsTTLLeaves` | Cover every real bug found during lab runs |
| All 5 functional `.ci` tests | Done | `test/ui/doctor-vpp-lcp-netns-default.ci`, `test/ui/doctor-vpp-lcp-netns.ci`, `test/ui/doctor-vpp-host-routes.ci`, `test/ui/doctor-vpp-lcp-name.ci`, `test/parse/iface-vpp-wireguard-source-address.ci` | All 5 read and verified; 8 WireGuard `.ci` tests passed on Linux (`a85281edb3`) |
| All 11 real-VPP deployment interop scenarios | Done | `internal/le/test/deployment/vppifacebgp*.go` | `./le test deployment vpp-iface` passed 19/19 (8 shared + 11 BGP) on Linux VPP v26.06 at `75159bd33a` |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/vpp/` (`yang/ze-vpp-conf.yang`, `config.go`, `lcp_sync.go`, `process_peer_netns*.go`) | Done | Default, sync command, peer netns identity |
| `internal/component/sysctl/default_now.go`, `internal/core/sysctl/default_now.go` | Done | Synchronous default writer registry |
| `internal/core/network/` (`address_owed.go`, `address_detection_*.go`) | Done | Owed-address registry and IPv6 DAD detection |
| `internal/component/iface/` (`host_side*.go`, `address_owed.go`, `config_apply.go`, `resolve_kernel.go`) | Done | Pair steps, undo, owed tracking, WireGuard source-address spec |
| `internal/plugins/iface/vpp/` (`host_side*.go`, `host_netns*.go`, `lcp*.go`, `kept.go`, `wireguard*.go`, `verify_wireguard_source.go`, `doctor*.go`, `yang/ze-iface-vpp-conf.yang`) | Done | VPP LCP, name/netns safety, WireGuard routes & source-address, doctor checks |
| `internal/plugins/fib/vpp/` (`routesource.go`, `doctor_source_order.go`) | Done | Priority `0x10`, older-priority and Linux-route doctor checks |
| `internal/component/bgp/reactor/listen_wait.go` | Done | Waiting listener for owed and tentative addresses |
| `internal/le/test/deployment/vppifacebgp*.go` | Done | 11 real-VPP + FRR interop proofs |
| `test/ui/doctor-vpp-*.ci`, `test/parse/iface-vpp-wireguard-source-address.ci` | Done | 5 functional `.ci` proofs |
| Docs & news fragment (`docs/guide/vpp.md`, `docs/features/interfaces.md`, `features/interfaces.md`, `website/changes/fragments/bgp-netns.md`, architecture/guide/website pages) | Done | All updated and verified |

### Audit Summary
- **Total items:** 27 ACs + 6 task requirements + 48 planned unit tests (+5 regression unit tests) + 5 functional `.ci` tests + 11 real-VPP interop scenarios + 18 documentation checklist items
- **Done:** All
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 recorded in Deviations (`ze-iface-vpp-conf.yang` augment; 5 lab-discovered bug fixes)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Default VPP config brings up BGP over Ethernet ports and VLANs, installs learned routes into VPP, forwards traffic, and survives Ze and VPP restarts | real-VPP interop (`./le test deployment vpp-iface` at `75159bd33a`) | `bgp-session`: pass (1m50s) against FRR on real VPP v26.06 with default `vpp` block and omitted `lcp.netns` |
| Ze's routes win over Linux dynamic copies in VPP while staying behind SRv6 steering and preserving local multicast; doctor names manual/discard Linux routes | real-VPP interop (`./le test deployment vpp-iface` at `75159bd33a`) | `bgp-route-wins`: pass (3m17s), verbatim: `traffic through a VPP with 300000 more routes. Alone: 5000 answers to 5000 packets, the slowest after 13.060 ms. While show doctor ran 18 times: 5000 answers to 5000 packets, the slowest after 116.281 ms`; `bgp-srv6-change`: pass (1m50s) |
| BGP works over GRE, IPIP, VXLAN, and WireGuard tunnels on VPP with TTL 1, WireGuard handshake completes from configured `source-address`, and WireGuard peers are reachable with no manual static route before and after Ze restart | real-VPP interop (`./le test deployment vpp-iface` at `75159bd33a`) + functional `.ci` | `bgp-over-tunnel`: pass (6m20s), verbatim: `a restart of Ze kept the WireGuard peer in VPP`; `test/parse/iface-vpp-wireguard-source-address.ci` |
| Distant BGP neighbors get actionable `doctor-vpp-host-routes` warning without `fib kernel` and establish with `fib vpp` + `fib kernel` | real-VPP interop (`./le test deployment vpp-iface` at `75159bd33a`) + functional `.ci` | `bgp-far-neighbor`: pass (24s); `test/ui/doctor-vpp-host-routes.ci` |
| Ports without a Linux side (16-char VLAN, missing netns, missing plugin, Linux name collision, VPP in foreign netns, read-only sysctl) keep forwarding with clear doctor diagnostics and recover when fixed | real-VPP interop (`./le test deployment vpp-iface` at `75159bd33a`) + functional `.ci` | `bgp-port-without-pair` (2m39s), `bgp-vpp-elsewhere` (35s), `bgp-setting-refused` (53s), `bgp-named-netns` (32s), `bgp-pair-late` (26s), `bgp-bond-move` (1m23s) — all pass (19/19 total including 8/8 shared VPP interface proofs); `test/ui/doctor-vpp-lcp-name.ci`, `test/ui/doctor-vpp-lcp-netns-default.ci`, `test/ui/doctor-vpp-lcp-netns.ci` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| OSPF, IS-IS, and VRRP socket binding over VPP ports | Explicitly out of scope in Task: those protocols pass VPP's `sw_if_index` as a Linux ifindex and need backend-typed interface indexes | `plan/post-release/features/spec-dataplane-seams-2-backend-typed-index.md` |
| Network instances (VRFs) on VPP (placing TAPs into Linux VRF devices and per-table proofs) | Explicitly out of scope in Task: builds on this spec's three fixed points | `plan/post-release/features/spec-vrf.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/bgp-netns-fe0a1b5d-cb7c-4432-93d0-3708fbb44360.md` |
| `./le spec review check` | clean |
| Rounds | 1 |
| Reviewer lenses used | `ze-close-inline(logic+wiring,security+edge-cases,design-docs+go-style+spec-audit)` |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| doc-1 | ISSUE | Stale sentence stated "BGP over VXLAN and over WireGuard has the same Linux device, and is not proven yet." despite `bgp-over-tunnel` passing on VPP v26.06 | `docs/guide/vpp.md` (`### Which interfaces get a Linux side`) | Updated sentence in Commit A to state BGP over GRE, IPIP, VXLAN, and WireGuard is proven by `bgp-over-tunnel` (`internal/le/test/deployment/vppifacebgptunnel.go`, `proveOverTunnel`) |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/bgp/reactor/listen_wait.go`, `reactor_listener_owed_test.go` | Yes | `ls -la`: 6112 bytes, 10758 bytes |
| `internal/component/iface/address_owed.go`, `address_owed_test.go`, `host_side.go`, `host_side_apply.go`, `host_side_apply_test.go`, `host_side_fake_test.go`, `host_side_settings.go`, `resolve_kernel.go`, `resolve_kernel_test.go` | Yes | `ls -la`: 5174, 9002, 6320, 17092, 27261, 9492, 5317, 1629, 2078 bytes |
| `internal/component/sysctl/default_now.go`, `internal/core/sysctl/default_now.go`, `default_now_test.go` | Yes | `ls -la`: 2765, 2897, 2021 bytes |
| `internal/component/vpp/lcp_sync.go`, `lcp_sync_test.go`, `process_peer_netns.go`, `process_peer_netns_linux.go`, `process_peer_netns_test.go` | Yes | `ls -la`: 1438, 2249, 3674, 4046, 4586 bytes |
| `internal/core/network/address_owed.go`, `address_detection_linux.go`, `address_detection_linux_test.go`, `address_detection_other.go` | Yes | `ls -la`: 1868, 2609, 1974, 421 bytes |
| `internal/plugins/fib/vpp/doctor_source_order.go`, `internal/plugins/fib/kernel/nexthop_index_linux_test.go` | Yes | `ls -la`: 11715, 2030 bytes |
| `internal/plugins/iface/vpp/doctor_lcp_config.go`, `doctor_lcp_netns.go`, `doctor_lcp_netns_test.go`, `doctor_lcp_pair.go`, `host_netns.go`, `host_netns_linux.go`, `host_netns_other.go`, `host_side.go`, `host_side_state.go`, `lcp_integration_linux_test.go`, `lcp_netns.go`, `lcp_pair_test.go`, `lcp_test.go`, `linux_index_test.go`, `verify_wireguard_source.go`, `verify_wireguard_source_test.go`, `wireguard_routes.go`, `wireguard_routes_test.go` | Yes | `ls -la`: 13649, 6294, 11771, 2163, 7172, 3415, 544, 27912, 8491, 3967, 2621, 1392, 31842, 1735, 5940, 3871, 24984, 23087 bytes |
| `internal/plugins/iface/vpp/yang/ze-iface-vpp-conf.yang`, `self_containment_test.go` | Yes | `ls -la`: 1224, 1452 bytes |
| `internal/le/test/deployment/vppifacebgp*.go` (10 files) | Yes | `ls -la`: `vppifacebgp.go` (11266), `vppifacebgp_test.go` (13728), `vppifacebgpcheck.go` (16380), `vppifacebgpconfig.go` (9739), `vppifacebgplab.go` (15117), `vppifacebgpnetns.go` (5483), `vppifacebgpproofs.go` (25649), `vppifacebgpread.go` (5319), `vppifacebgpsrv6.go` (12238), `vppifacebgptunnel.go` (23894) |
| `test/ui/doctor-vpp-lcp-netns-default.ci`, `test/ui/doctor-vpp-lcp-netns.ci`, `test/ui/doctor-vpp-host-routes.ci`, `test/ui/doctor-vpp-lcp-name.ci`, `test/parse/iface-vpp-wireguard-source-address.ci` | Yes | `ls -la`: 989, 3254, 1883, 1452, 2104 bytes |
| `website/changes/fragments/bgp-netns.md` | Yes | `ls -la`: 2795 bytes |
| `vendor/go.fd.io/govpp/binapi/vlib/vlib.ba.go`, `vlib_rpc.ba.go` | Yes | `ls -la`: 24530, 3438 bytes |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Empty `vpp.lcp.netns` default in YANG, parser, doctor | `git grep` verified `TestLCPNetnsDefaultsAgree` (`internal/plugins/iface/vpp/doctor_lcp_netns_test.go`), `TestParseSettings` (`internal/component/vpp/config_test.go`), `TestManagedStartupDefaultsAndExplicitHugepagesPreserveOutput` (`internal/component/vpp/managed_startup_test.go`); passed on Linux |
| AC-2 | Doctor silent on omitted and own namespace, warns on foreign/absent | `TestDoctorLCPNetnsDefaultSilent`, `TestDoctorLCPNetnsOwnNamespaceSilent` (`internal/plugins/iface/vpp/doctor_lcp_netns_test.go`); read `test/ui/doctor-vpp-lcp-netns-default.ci` and `doctor-vpp-lcp-netns.ci` |
| AC-3 | Empty setting returns reported namespace to PPPoE | `TestGetLCPPairEmptySettingReturnsReportedNamespace` (`internal/plugins/iface/vpp/lcp_query_test.go`), `TestVPPPrepareUsesReportedNamespace` (`internal/component/l2tp/pppoe/dataplane/vpp/prepare_test.go`) |
| AC-4 | Runtime doctor warns on observed foreign TAP namespace | `TestDoctorLCPNetnsObserved` (`internal/plugins/iface/vpp/doctor_lcp_netns_test.go`) |
| AC-5 | Port and VLAN paired before addresses; idempotent reapply | `TestApplyPairsPortsBeforeAddresses` (`internal/component/iface/host_side_apply_test.go`); real-VPP `bgp-session` pass (1m50s) |
| AC-6 | Bond member and mirror destination get no pair | `TestApplySkipsPairForMembersAndMirrors` (`internal/component/iface/host_side_apply_test.go`) |
| AC-7 | Moving port into and out of bond removes and recreates pair | `TestApplyMovesPairWithBondMembership` (`internal/component/iface/host_side_apply_test.go`); real-VPP `bgp-bond-move` pass (1m23s) |
| AC-8 | Dropping/disabling port removes its pairs; foreign pair kept | `TestApplyRemovesPairOfDroppedPort`, `TestSetupLCPPairKeepsForeignPairOnPort`; real-VPP `bgp-bond-move` pass (1m23s) |
| AC-9 | Failed commit undoes only pairs added/removed by that apply | `TestApplyUndoKeepsEarlierPairs` (`internal/component/iface/host_side_apply_test.go`) |
| AC-10 | Ze restart restores pair records on running VPP | `TestConnectRestoresPairRecord` (`internal/plugins/iface/vpp/kept_test.go`); real-VPP `bgp-session` pass (1m50s) |
| AC-11 | Late pair on addressed interface triggers fixed `lcp lcp-sync on` | `TestLatePairAsksForSync` (`internal/plugins/iface/vpp/lcp_test.go`), `lcpSyncCommand` (`internal/component/vpp/lcp_sync.go`); real-VPP `bgp-pair-late` pass (26s) |
| AC-12 | BGP waits for owed address, refuses unowned | `TestListenerWaitsForOwedAddress`, `TestListenerRefusesUnownedAddress`, `TestOwedAddressRegistry`, `TestOwedAddressesFollowTheApply`; real-VPP `bgp-session` pass (1m50s) |
| AC-13 | BGP waits for tentative IPv6 DAD address and opens when usable | `TestListenerOpensAfterDuplicateAddressDetection` (`internal/component/bgp/reactor/reactor_listener_owed_test.go`); real-VPP `bgp-session` pass (1m50s) |
| AC-14 | 15-char name paired; 16-char / illegal name skipped with `doctor-vpp-lcp-pair` | `TestLCPNameLimit` (`internal/plugins/iface/vpp/doctor_lcp_netns_test.go`), `test/ui/doctor-vpp-lcp-name.ci`, real-VPP `bgp-port-without-pair` pass (2m39s) |
| AC-15 | `ze-fib-vpp` at `0x10` beats dynamic Linux routes, keeps multicast, reports manual/discard Linux routes | `fibSourcePriority = 0x10` (`internal/plugins/fib/vpp/routesource.go`), `TestFibSourcePriorityBehindSteering`, `TestFibSourceOlderPriorityReported`, `TestFibLinuxStaticRouteReported`; real-VPP `bgp-route-wins` pass (3m17s) |
| AC-16 | Real VPP v26.06 + FRR IPv4/IPv6 BGP over port and VLAN with restarts | `./le test deployment vpp-iface` `bgp-session` pass (1m50s) at `75159bd33a` |
| AC-17 | GRE, IPIP, WireGuard (TUN) and VXLAN (TAP) BGP with TTL 1 | `TestSetupLCPPairHostType`, `TestGTSMInUseFollowsTTLLeaves`; real-VPP `bgp-over-tunnel` pass (6m20s) at `75159bd33a` |
| AC-18 | `accept_ra=0` and `autoconf=0` in both namespaces with readback and refusal rollback | `TestApplyStopsRouterAdvertisementsOnPair`, `TestDefaultNowReturnsTheWriteError`, `TestDefaultNowKeepsOperatorValue`, `TestPairSettingsInNamedNamespace`, `TestApplyRemovesPairWhenSettingFails`; real-VPP `bgp-named-netns` (32s) and `bgp-setting-refused` (53s) pass |
| AC-19 | Refused delete retains pair record; `INVALID_SW_IF_INDEX` clears it | `TestRemoveLCPPairKeepsRecordUntilGone` (`internal/plugins/iface/vpp/lcp_test.go`) |
| AC-20 | Distant neighbor warned without `fib kernel`, establishes with both | `TestDoctorVPPHostRoutes`, `test/ui/doctor-vpp-host-routes.ci`; real-VPP `bgp-far-neighbor` pass (24s) |
| AC-21 | All required operator statements present in published docs | Verified page+section by reading each file in Documentation Verified table below |
| AC-22 | SRv6 steering stays ahead of IP/Linux routes across transitions and restarts | `TestVPPSRv6SteeringStaysAheadOfIPRoute`; real-VPP `bgp-route-wins` (3m17s) and `bgp-srv6-change` (1m50s) pass |
| AC-23 | Missing netns / missing plugin / refused pair keeps port forwarding with doctor finding and recovery | `TestPortPairRefusalKeepsForwarding`, `TestStartWithholdsWhatACommitWithdraws`, `TestCheckVPPLCPPluginMissingWhenLCPBlockOmitted`; real-VPP `bgp-port-without-pair` pass (2m39s) |
| AC-24 | Existing Linux device name untouched for all kinds; finding recorded | `TestPairNameInUse` (`internal/plugins/iface/vpp/lcp_test.go`); real-VPP `bgp-port-without-pair` pass (2m39s) |
| AC-25 | VPP in foreign netns skips port pairs, keeps dummy/bond pairs, reports `doctor-vpp-lcp-netns` | `TestPeerNetworkNamespace`, `TestNoPortPairOutsideReach`, `TestPairInOtherNamespaceOfSameNameRemoved`, `TestDoctorLCPNetnsVPPElsewhere`; real-VPP `bgp-vpp-elsewhere` pass (35s) |
| AC-26 | WireGuard peer routes under `ze-wireguard` (`0x90`) work with LCP on/off and survive restart | `TestWireguardPeerRoutesWanted`, `TestWireguardPeerRoutesFollowPeersAndAddresses`, `TestWireguardPeerRoutesAfterRestart`; real-VPP `bgp-over-tunnel` pass (6m20s, verbatim: `a restart of Ze kept the WireGuard peer in VPP`) |
| AC-27 | `ze_vpp`-gated `source-address` required on VPP, refused on kernel, handshake completes | `TestIfaceVPPConfOwnsWireguardSourceAddress`, `TestVerifyWireguardSource`, `TestWireguardSourceOnVPP`, `test/parse/iface-vpp-wireguard-source-address.ci`; real-VPP `bgp-over-tunnel` pass (6m20s) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ze start` with Ethernet port on VPP, address, and BGP neighbor | lab scenario `bgp-session` (`internal/le/test/deployment/vppifacebgpproofs.go`) | Yes — read scenario and verified pass (1m50s) at `75159bd33a` |
| `ze doctor config <file>` with `bgp` and `vpp { lcp { enabled true } }`, `netns` omitted | `test/ui/doctor-vpp-lcp-netns-default.ci` | Yes — read file; asserts `doctor-vpp-lcp-netns` absent and check passes |
| `ze doctor config <file>` with explicit `vpp { lcp { netns dataplane } }` | `test/ui/doctor-vpp-lcp-netns.ci` | Yes — read file; asserts explicit `dataplane` still raises `doctor-vpp-lcp-netns` |
| `ze doctor config <file>` with distant BGP neighbor and no `fib kernel` | `test/ui/doctor-vpp-host-routes.ci` | Yes — read file; asserts `doctor-vpp-host-routes` warning and fix, silent with `fib kernel` |
| `ze doctor config <file>` with 16-char VLAN Linux name | `test/ui/doctor-vpp-lcp-name.ci` | Yes — read file; asserts 16-char warns/errors (`doctor-vpp-lcp-pair`) and 15-char is clean |
| `ze start` with port on VPP and missing netns / collision / plugin | lab scenario `bgp-port-without-pair` (`internal/le/test/deployment/vppifacebgpproofs.go`) | Yes — read scenario and verified pass (2m39s) at `75159bd33a` |
| `ze start` with WireGuard interface and peer on VPP, no manual route | lab scenario `bgp-over-tunnel` (`internal/le/test/deployment/vppifacebgptunnel.go`) | Yes — read scenario and verified pass (6m20s) at `75159bd33a` |
| Config with WireGuard on VPP missing `source-address` / mismatched family / on kernel backend | `test/parse/iface-vpp-wireguard-source-address.ci` | Yes — read file; asserts all refusal cases and valid VPP `source-address` acceptance |
| Start of BGP while interfaces owe its address | `TestListenerWaitsForOwedAddress` (`internal/component/bgp/reactor/reactor_listener_owed_test.go`) | Yes — verified test exercises `startListenerForAddressPort` and `handleAddressAdded` |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | 2026-12-24 VPP v26.06 probe + `bgp-session` pass (1m50s) at `75159bd33a` |
| A-2 | confirmed | 2026-12-24 VPP v26.06 probe + `bgp-session` pass (1m50s) at `75159bd33a` |
| A-3 | confirmed | 2026-12-24 VPP v26.06 probe + `bgp-pair-late` pass (26s) at `75159bd33a` |
| A-4 | confirmed | 2026-12-24 VPP v26.06 probe (1374 port + 666 VLAN valid checksums) + `bgp-session` pass (1m50s) |
| A-5 | confirmed | 2026-12-24 VPP v26.06 probe + `bgp-route-wins` pass (3m17s) + `bgp-srv6-change` pass (1m50s) |
| A-6 | confirmed | `TestStaticWinnerLeavesNoFibVPPRoute` (`internal/component/sysrib/sysrib_test.go`) + `bgp-route-wins` static routes of both kinds pass (3m17s) at `75159bd33a` |
| A-7 | confirmed | 2026-12-24 VPP v26.06 probe + `bgp-over-tunnel` pass (6m20s) at `75159bd33a` |
| A-8 | confirmed | 2026-12-24 VPP v26.06 probe (`-2`) + `TestRemoveLCPPairKeepsRecordUntilGone` + `bgp-bond-move` pass (1m23s) |
| A-9 | confirmed | 2026-12-24 VPP v26.06 probe + `bgp-over-tunnel` pass (6m20s) at `75159bd33a` |
| A-10 | confirmed | 2026-12-24 VPP v26.06 probe (`-12`, `-73`) + `bgp-port-without-pair` pass (2m39s) |
| A-11 | confirmed (with `ze-wireguard` routes) | 2026-12-24 `lcpprobe2.sh` probe + `bgp-over-tunnel` pass (6m20s) at `75159bd33a` (GRE, IPIP IPv6, WireGuard) |
| A-12 | confirmed | 2026-12-24 `lcpprobe2.sh` probe + `TestPeerNetworkNamespace` + `bgp-vpp-elsewhere` pass (35s) at `75159bd33a` |
| A-13 | confirmed | 2026-12-24 `lcpprobe2.sh` probe + `bgp-over-tunnel` pass (6m20s) at `75159bd33a` (both halves, forwarded traffic, `ze-wireguard` at `0x90`) |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| AC-21: Empty `vpp.lcp.netns` default | `docs/guide/vpp.md` ("How the two halves fit together", "Every leaf, what it does, what it defaults to", "Implementation status"); `docs/research/vpp-deployment-reference.md` ("Network Namespace") | Yes |
| AC-21: Which interfaces get a Linux side and when one gets none | `docs/guide/vpp.md` ("Which interfaces get a Linux side", "When an interface gets no Linux side"); `docs/features/interfaces.md` ("VPP (opt-in, via GoVPP)"); `docs/research/vpp-deployment-reference.md` ("Architecture", "TAP Interface Naming") | Yes |
| AC-21: When a BGP neighbor needs `fib kernel` | `docs/guide/vpp.md` ("BGP over VPP ports", "When a BGP neighbor is further away"); `docs/guide/health-checks.md` (`doctor-vpp-host-routes`) | Yes |
| AC-21: Which services the ports now reach & VPP firewall chain terms | `docs/guide/vpp.md` ("What VPP ports expose to the network", "Firewall rules for BGP and SSH on VPP") | Yes |
| AC-21: What works with a VPP in another network namespace | `docs/guide/vpp.md` ("Ze and VPP in different network namespaces") | Yes |
| AC-21: WireGuard `source-address` and peer routes on VPP | `docs/guide/vpp.md` ("WireGuard peers"); `docs/features/interfaces.md` ("Source address on VPP", "Routes to the peers on VPP"); `website/use-cases/site-to-site-vpn/index.md` ("WireGuard constraints") | Yes |
| AC-21: Operator upgrade steps (doctor before/after, `ip link show`, VPP restart for `0x10`) | `docs/guide/vpp.md` ("Before and after upgrading", "After VPP restarts", "Linux routes and VPP route priority") | Yes |
| Security Review Checklist (6/6 rows) | Verified in source: `process_peer_netns_linux.go` (`PIDFD_GET_NET_NAMESPACE` + `/proc` + post-read `w.descriptor.Exited()`), `lcp_sync.go` (fixed `const lcpSyncCommand = "lcp lcp-sync on"`), `lcp_netns.go` + `host_netns.go` (`ValidateLCPNetns` before path join, locked worker thread discarded), `host_side.go` (`checkHostName` + `checkSettingLeaf`), `host_side_settings.go` (`accept_ra=0`/`autoconf=0` with readback), `docs/guide/vpp.md` exposure + firewall terms | Yes |
| Unchanged owed pages checked (`docs/guide/pppoe.md`, `website/compare/nos.md`, `website/use-cases/fttp-cpe/index.md`) | Read all 3 in full; no stale LCP netns, TAP, or VPP WireGuard statements; listed under `checked:` in `website/changes/fragments/bgp-netns.md` | Yes |
| No-rows (CLI/API/Plugin/SDK/RFC/Route-metadata/Prometheus) | Confirmed via `git log --grep='Spec-work: bgp-netns' --stat`: zero new CLI verbs, RPCs, plugins, SDK types, RFC behaviors, route-metadata keys, or Prometheus counters | Yes |
| `features/interfaces.md` `Doc review` renewed + `./le doc check all` clean | `features/interfaces.md` renewed 2026-12-25; `./le doc check all` reported 0 issues in all `spec-bgp-netns` files | Yes |
