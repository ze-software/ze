# CLI Command Namespacing

How operational and config commands are rooted (`show ip route` vs `show router
route-table` vs `show route`), why vendors diverge, where Ze sits, and the rule
that filters are keyword grammar in YANG, never `--flags`.

## The question

A Layer-3 lookup such as "show the routing table" has to be reached through some
keyword path. Vendors disagree on what the *first* keyword after the verb should
encode:

- the **address family** (`show ip route`, `show ipv6 route`)
- the **routing instance** (`show router route-table`)
- the **object** being inspected (`show route`)

The choice is not cosmetic. It decides whether the command tree is duplicated per
family, scoped per VRF, or flat, and it decides what becomes a *filter* versus
what becomes *structure*.

## Three philosophies

| Root encodes | Vendors | Family is | Instance is | Cost |
|---|---|---|---|---|
| Address family (`ip` / `ipv6`) | Cisco IOS/IOS-XE, Arista EOS, FRR | the namespace root | a filter (`vrf X`) | every L3 command duplicated across `ip` and `ipv6` |
| Routing instance (`router`) | Nokia SR OS | a filter (`ipv6`) | the namespace root | verbose for the single-instance case |
| Object / function | Juniper JunOS, Linux iproute2 | a filter / table name | a filter / qualifier | grouping is implicit, less "discoverable by family" |

### Cisco: address-family-rooted (`ip` / `ipv6`)

`show ip route`, `show ip arp`, `show ip ospf`, `show ip bgp`; parallel `show
ipv6 route`, `show ipv6 neighbors`, `show ipv6 ospf`. Config mirrors it: `ip
route`, `ip name-server`, `ip access-list`, `ipv6 route`.

The logic is historical. IOS grew up when IPv4 was *one Layer-3 protocol among
several competing ones*: IPX (`ipx route`), AppleTalk (`appletalk`), CLNS
(`clns`). The `ip` keyword delimited the IPv4 protocol stack from those peers.
When IPv6 arrived it was modelled the same way, as another protocol, so it got
its own parallel `ipv6` root. VRF support was added later and bolted on as a
filter: `show ip route vrf RED`.

Consequence: the namespace encodes *address family*; routing instance is
secondary; and every L3 command exists twice (`ip` and `ipv6`).

### Nokia SR OS: routing-instance-rooted (`router`)

SR OS is a service-provider OS designed so one node hosts **many independent
routing contexts at once**. The namespace is ordered by what disambiguates a
lookup, and on a provider edge box that is "which context?", not "which family?".

The grammar is `show router [<instance>] <object> [<family/filter>]`:

```
show router route-table          # defaults to the Base instance
show router "Base" route-table   # explicit Base
show router 100 route-table      # the VPRN with service-id 100
show router "management" interface
show router route-table ipv6     # family is a trailing qualifier
```

The contexts are the **Base** instance (the provider's own infrastructure: IGP,
LDP/RSVP, the global BGP table; literally named `"Base"`), the **management**
instance (out-of-band port), and one **VPRN** instance per L3VPN, each with its
own RIB and FIB. `<object>` is `route-table`, `arp`, `neighbor`, `bgp`, `ospf`,
`isis`, `fib`, `interface`, `tunnel-table`, `static-route`, ... A parallel `show
service ...` view exists for the L2/service angle; a VPRN appears in both because
it is a *service* that contains a *router* instance.

The logic is overlapping address space. With thousands of customer VPRNs,
`10.0.0.0/8` can exist in customer A and customer B simultaneously, so "show me
route 10.0.0.0/8" is meaningless until the instance is named. The instance is the
**mandatory disambiguator**, so it goes first; family is secondary because every
instance has the same families. This is the exact inversion of Cisco's
family-first reasoning (one global table, several competing L3 protocols), which
is why Cisco appends VRF as a late filter while Nokia elevates it to the root.
Nokia still splits `arp` (IPv4) from `neighbor` (IPv6 ND) by name, because ARP is
inherently IPv4; family-as-filter does not erase that.

This maps cleanly onto a tree. Modern SR OS uses **MD-CLI**, a YANG-modeled CLI
where `configure router "Base" ...` and `configure service vprn "X" ...` are
sibling branches: the instance is a literal tree node, the object hangs under it,
the family is a leaf/filter. Same tree-plus-filter philosophy as Ze, except SR OS
roots the tree at the *instance* and Ze roots it at the *object* (the protocols of
Ze run in one instance).

Consequence: one command grammar, reused per instance; family is a parameter;
scales to thousands of VRFs without duplicating the tree; overlapping address
space is always unambiguous. The price is verbosity when there is only one router
(you carry the `router` word even with a single context), and `router` does
double duty as both the instance-introducing keyword and the path to Base.

### Juniper / Linux: object-rooted

JunOS: `show route`, `show arp`, `show ospf neighbor`, `show bgp summary`. Both
family and instance are qualifiers: `show route table inet.0` (IPv4 unicast),
`inet6.0` (IPv6), `<instance>.inet.0`. The root encodes the *thing inspected*,
not a protocol or a context.

Linux iproute2: `ip route`, `ip neigh`, `ip addr`, `ip link`. Here `ip` is the
*binary name*, the object (`route`, `neigh`) is the subcommand, and family is a
global flag (`ip -6 route`) or filter (`ip route show table main`). One unified
neighbour table covers both ARP and IPv6 ND (`ip neigh`).

## Where Ze sits

Ze is **object-rooted with family-as-filter** (the Juniper / Linux camp), not the
Cisco address-family-rooted camp. Every operational command roots at the **object**
it inspects, and the object *is* the owning component or plugin: `route` and
`neighbor` belong to the iface component, `ospf` to the ospf plugin, `bgp` to the
BGP engine, and so on. This is the same registration model the rest of the system
uses, so the command tree mirrors the plugin tree. There is no shared `ip`
container and no parallel `show ipv6 ...` tree.

Address family is a filter on the object, never a namespace. On a table it is a
`| limit` key the object declares; OSPF, whose family picks one of two protocol
versions rather than rows of one table, takes it as a selector word below the
object:

| Command | Meaning |
|---|---|
| `show route` / `show route \| limit prefix <cidr>` / `show route \| limit prefix default` | kernel routing table (iface) |
| `show route lookup <ip>` | longest-prefix-match lookup |
| `show neighbor` / `show neighbor \| limit family ipv4` / `show neighbor \| limit family ipv6` | ARP + ND table; family filter |
| `show arp` | IPv4-only shortcut for `show neighbor \| limit family ipv4` |
| `show ospf ...` / `show ospf ipv6 ...` / `clear ospf ...` | OSPF (one unified engine); bare = OSPFv2/IPv4, `ipv6` selector = OSPFv3 |

Three points this settles:

1. **No `show ip` / `show ipv6` split.** That is the Cisco model Ze deliberately
   did not adopt. One tree, one `family` filter.
2. **`arp` is IPv4-only, by design.** ARP is IPv4 by definition (RFC 826); IPv6
   uses Neighbor Discovery. So `show neighbor` is the honest name for the unified
   both-families table (the Linux `ip neigh` model), and `show arp` is kept as the
   familiar IPv4-only shortcut (`= show neighbor | limit family ipv4`).
3. **OSPFv2 and OSPFv3 share one `ospf` object.** Ze runs a single unified OSPF
   engine (IPv4 + IPv6 via an address-family strategy), so the family is a
   selector on `ospf`, not a separate object: bare `show ospf <noun>` is IPv4
   (OSPFv2), and `show ospf ipv6 <noun>` is IPv6 (OSPFv3). This rejects both
   Cisco's `show ipv6 ospf` family-prefix and the Juniper/Nokia `ospf3` second
   object: one engine, one object, family as filter.

This replaced an earlier transitional layout that grouped a few reads under a
shared `show ip` container (`show ip route`, `show ip arp`, `show ip ospf`). That
container conflated "address family" with "object group" and was the one place the
command tree broke plugin self-containment (iface and ospf both reached into a
shared `ip` parent). Object-rooting removes the shared parent: each plugin owns its
root outright.

### Why the shipped CLI isn't `router`-rooted, and what VRF changes

Most routing protocols and services of Ze that remain default-only (non-unicast
BGP families, the BMP receiver, firewall rules, and default-only services such
as REST, `bus hub`, `as112`, `geodns`, `dns-resolver` listeners, DHCP, TFTP,
and L2TP) still run in the default instance only, while all seven remote
management services (SSH, web, looking glass, gRPC, gNMI, MCP, and Prometheus)
can listen in named network instances, outbound management clients (RADIUS,
TACACS+, NTP, syslog, `system name-server`, `system irr`, `dns-resolver forward`,
RPKI `cache-server`, and BMP sender `collector`) bind to named instances via
`network-instance`, BFD can run single-hop sessions in a named one, and IS-IS,
OSPF, and unicast BGP run inside named network instances (`network { instance
<name> { isis | ospf | bgp } }`) within single VRF-aware processes (Option B2).
An instance-rooted namespace (`show router ...`) would still tax the single-
instance default path with verbosity on every command, so the default instance
keeps the bare object-rooted form (`show route`, `show bgp peer`, `show isis neighbor`, `show ospf neighbor`) while
named instances use the instance-first prefix (`show network instance <name>
<object>`).
<!-- source: internal/component/config/listener_instance.go -- RegisterListenerInstances -->
<!-- source: internal/plugins/isis/instance.go -- isisRuntime, vrfISIS -->
<!-- source: internal/plugins/ospf/vrf_runtime.go -- ospfRuntime, vrfOSPF -->
<!-- source: internal/component/config/source_address.go -- SourceAddressRegistration.SupportsNetworkInstance -->

VRF / network-instance support is designed in
[Network Instances](../../guide/network-instances.md) (`spec-vrf-0-umbrella`, closed; agreed
with user), and it **adopts the instance-first form**: `show network instance
<name> <object>` (e.g. `show network instance surfprotect route`, `show network
instance red isis neighbor`) and matching mutating commands (`clear network
instance <name> <object>`, `request network instance <name> <object>`), with
the default instance keeping the bare, unwrapped command (`show route`, `clear
bgp peer ...`, `clear isis adjacency all`). This is deliberately the
instance-first ordering rather than a trailing `show route network-instance
<name>` filter, so operators disambiguate both read and mutating operations
identically (for example, clearing a BGP peer or IS-IS adjacency in `red` when
`default` has the same peer address or System ID). Under the Option B2
single-process architecture, one VRF-aware process of each shared component and
routing plugin (`iface`, `locrib`, `sysrib`, `fib-kernel`, `fib-vpp`,
`firewall`, `static`, `sysctl`, `isis`, `ospf`, and the remaining routing
plugins as their instance specs land) serves all configured instances and
answers commands forwarded for `<name>`. Config lives under
`network { instance <name> { ... } }`; interfaces stay VRF-free under top-level
`interface`, services stay under `environment`, and `firewall` stays one
top-level block matching on `network-instance`. **Family remains a trailing
filter** (`show network instance red ospf ipv6`). So Ze lands on instance-first
prefix -> object -> family-as-filter, and the default instance keeps the bare
object-rooted form so the single-instance case pays no verbosity tax. Plugin
self-containment holds because the `network instance` node wraps or filters
child trees without children reaching up into it.

The form is built, for every verb. `SplitInstance` takes the three words out of the
line in one place, so no command declares a second path: the dispatcher, the streams,
the interactive sessions and completion all work on the bare command and carry the
name beside it. A command answers in an instance only when it declares it
(`CommandDecl.Instance`, or `RegisterInstanceCommand` for a builtin or a stream). Any
other is refused by name, never answered with the data of the default instance. Today
`show rib`, `show rib connected`, `show rib static`, `show rib isis`,
`show rib ospf`, `show rib bgp`, `show rib rpf`, `show route`, `show route lookup`, `show mtu`,
all BGP operational, lifecycle, streaming, and route-mutation commands (`show bgp*`, `show policy*`,
`show announcements`, `show cache`, `clear bgp rib*`, `request peer*`, `request bgp reset*`,
`request commit`, `request cache*`, `request bgp rib*`, `monitor bgp`, `monitor event`,
`update bgp peer prefix`, `update bgp config`, `create bgp peer`, `delete bgp peer`, `send bgp*`),
all IS-IS operational commands (`show isis`, `show isis neighbor`,
`show isis database`, `show isis interface`, `show isis hostname`,
`show isis spf-log`, `clear isis adjacency`, `clear isis counters`), and all
OSPF operational commands (`show ospf*`, `show ospf ipv6*`, `clear ospf*`,
`request ospf graceful-restart`, and OSPF debug commands) declare it.
When an operator runs any of those commands in a named instance, every printed
fix hint includes `network instance <name>`, and `update` commands write strictly
under `network instance <name> bgp`.
`show network instance red`, with no word after the name, stays the command
that shows one instance. `show network instance` declares the form too: run in one
instance, as it is for an endpoint pinned to it, it answers the row of that instance
alone.
<!-- source: internal/plugins/networkinstance/cmd_show.go -- commandDecls, heldInstances -->
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- init -->
<!-- source: internal/component/bgp/plugins/cmd/peer/instance.go -- instanceCommand, bgpConfigPath -->
<!-- source: internal/plugins/ospf/register.go -- commandDecls -->
<!-- source: internal/plugins/ospf/register_shapes.go -- init -->

`ze interface network instance <name> routes` is the same form with the offline root
`interface` in the place of the verb. It takes the words out with `SplitInstance` too, and
refuses every other subcommand of that root.
<!-- source: internal/component/iface/cli/main.go -- Run -->
<!-- source: internal/component/command/instance_line.go -- SplitInstance, RegisterInstanceCommand, AnswersInInstance -->
<!-- source: internal/component/plugin/dispatch/instance_command.go -- InstanceRefusal -->

The `network-instance` plugin owns the `network` block and `show network
instance`, which lists the interfaces of each instance. A named instance runs on
Linux with the `kernel` data plane, or on `vpp` (`ze_vpp`, post-release). The
check of the block refuses a correct one on a non-Linux system, as its last
step, and `networkInstanceDataPlane` allows `kernel` and `vpp`.
<!-- source: internal/plugins/networkinstance/validate.go -- validateNetworkInstanceTree, systemRefusal -->
<!-- source: internal/plugins/networkinstance/dataplane.go -- networkInstanceDataPlane -->

The row of `default` comes from the config: every configured interface in no named
instance. On `backend kernel`, the row of a named instance comes from the kernel,
which the plugin reads itself, because it can run in another process than the
interface component. On `backend vpp`, `forwardShowNetworkInstance` queries the
daemon's `iface` `TableInstanceBackend` via `showOnVPP` (`ip_table_dump` and
`sw_interface_get_table`) when the `network-instance` plugin is registered. In
both backends, the row lists the live interfaces bound to that instance; a
member that did not join is therefore in no row. The state is `active`, or
`failed` when the kernel has no device that Ze made for the instance (or has it
with another table) or when VPP lacks either the IPv4 or IPv6 FIB table for the
instance. When the kernel or VPP does not answer, the command is refused.

A router with no `network` block does not run the plugin, and the command answers
`default` from the running config. When the plugin does not run and the running
config names an instance, the command is refused and names `ze show doctor`.

A feature that works in the default instance only, and names an interface or a
local address in the config, registers an `InterfaceUse`. The check of the
`network` block then refuses a value that names an interface of a named instance,
by its configured name or by its kernel device. A feature that connects to a
configured server registers the interface that the server address names, `eth0` in
`fe80::1%eth0`, and `ServerInterfaceUse` reads it from an address, a host with a
port or a URL. `InterfaceUse.InInstance` lists the interfaces that a feature uses
in a named instance, and the check refuses one that is outside it, or that is the name
of an instance, its own included. Outbound management clients that take `network-instance`
(RADIUS, TACACS+, NTP, syslog, `system name-server`, `system irr`, `dns-resolver forward`,
RPKI `cache-server`, and BMP sender `collector`) split both their local `source-address`
(`SourceAddressRegistration.SupportsNetworkInstance`) and any link-local `%<iface>` target
zone into `Values` for `default` and `InInstance` for named instances, so a local address
or link-local zone must belong to the client entry's own `network-instance`. A static route
uses both: `Values` for the default instance, `InInstance` for the `static` block of
each named one. A feature that
sends packets out of the interface it names, as a static route does, sets
`InterfaceUse.SendsPackets`. The check then also refuses the name of an instance,
because the kernel device of the instance has that name. The package
`networkinstance`
lists no feature: one that is not in the build registers nothing. Listen addresses
are not registered. `refuseListenerAddresses` takes them from every `ze:listener` list
of the schema, so a new service is covered with no code of its own. It judges each
entry in the instance that the entry names, and its refusal is of that entry alone. The
endpoints that have no entry, such as a published container port, go through
`listenAddressUse` into the check of the default instance.
`TestInterfaceUsesCoverSchemaLeaves` walks the schema. It fails for a leaf that can
name an interface, a local address or a server, and that is neither registered nor
excused in the test with a reason.
<!-- source: internal/component/config/infra/interface_use_coverage_test.go -- TestInterfaceUsesCoverSchemaLeaves -->
<!-- source: internal/plugins/networkinstance/kernel.go -- newKernelInstances, kernelInstances.interfaces -->
<!-- source: internal/plugins/networkinstance/cmd_show.go -- instanceView.rows, showWithoutPlugin -->
<!-- source: internal/plugins/networkinstance/listener_address.go -- refuseListenerAddresses, listenerJudge -->
<!-- source: internal/plugins/networkinstance/validate.go -- listenAddressUse -->
<!-- source: internal/core/networkinstance/interface_use.go -- InterfaceUse, RegisterInterfaceUse, ValidateInterfaceUses -->
<!-- source: internal/core/networkinstance/server_zone.go -- ServerInterfaceUse -->

An `AddressSource` is the other direction: a feature whose config puts an address on
an interface registers one, as VRRP does for its virtual addresses. `AddressesOf`
answers the addresses that a config gives the interfaces of one instance, those of the
units and those of the sources together. It leaves out a disabled interface or unit,
and finds the instance of each, so a source states only what is written. It has two
readers. One is the check of BGP that refuses a commit which removes an address in use
([Reactions to interface address changes](../bgp/interface-event-reactions.md#a-commit-that-removes-an-address-bgp-uses)).
The other is the check of the listener entries, which also asks
`InstanceAddresses.Elsewhere` for the instance that has an address. The check of the
registered uses does not read the sources.
<!-- source: internal/core/networkinstance/address_source.go -- AddressSource, RegisterAddressSource -->
<!-- source: internal/core/networkinstance/instance_addresses.go -- AddressesOf, InstanceAddresses -->
<!-- test: internal/core/networkinstance/instance_addresses_test.go TestInstanceAddresses, TestFeatureAddressesOfInstance, TestAddressesElsewhere -->

<!-- source: internal/plugins/networkinstance/yang/ -- the network block and the show network instance node -->
<!-- source: internal/core/networkinstance/validate.go -- ValidateName, ValidateTableID, ValidateInterfaceCollisions -->

## Token naming: hyphen for one name, space for a namespace

Object-rooting decides the *shape* of the tree; it also decides how a single token is
spelled. A hyphen inside a command token joins words that name **one indivisible
thing** (a term of art like `as-set` or `graceful-restart`, an LSA/object name like
`opaque-area`, a single attribute like `max-prefix`). When the left part is really an
**object with members**, it is a namespace, so it gets its own token and becomes a
container node, exactly like every other object root here: `show traffic stat`, not
`show traffic-stat`; `show bgp rpki`, not `show bgp-rpki`. That keeps completion
able to enumerate the members and keeps the command tree mirroring the plugin tree.

Two traps this closes:

- A shared prefix is not a namespace. `flow-export` (NetFlow/IPFIX) and `flow-recent`
  (conntrack ring) share "flow" by coincidence; there is no `flow` object, so they stay
  compound names, not `show flow {export,recent}`.
- A split namespace needs one owning module. When two components share the prefix, one
  owns the container and the others augment it (`trafficusage` augments `traffic`),
  never a shared parent multiple plugins reach up into: that is the self-containment
  break the retired `show ip` grouping caused.

| Incorrect | Correct | Why |
|-----------|---------|-----|
| `show traffic-stat` | `show traffic stat` | `traffic` is a real namespace (traffic-cmd owns it, trafficusage augments it); `stat` is a member |
| `show bgp-rpki` | `show bgp rpki` | `bgp` is the object namespace |
| `show interface-rate` | `show interface rate` | `interface` is a real namespace (iface owns it); `rate` is a member |
| `show l2tp session-history` | `show l2tp session history` | `session` is a real container under `l2tp` |
| `resolve peeringdb as-set` | `resolve peeringdb as-set` (unchanged) | `as-set` is one IRR object with no `as` sibling, so the hyphen stays |

The rule and its automated check (R9, sibling-collision) live in
[`ai/rules/cli.md`](../../../ai/rules/cli.md) ("Compound Token vs
Namespace Split").

The same rule over the ROOT namespace, and the gate that enforces it, live in
[`root-namespace-grammar.md`](root-namespace-grammar.md).

The development tool `le` follows the same rule, subject first:
`le go lint`, not `le go-lint`. A bare `le` namespace token answers its
members with exit 0, and an old le command name answers `unknown command` and
exit 2, because the rename finished and no alias survives. Both are described in
[`core-design.md`](../core-design.md).

## Filters are keyword grammar, never `--flags`

The through-line across every vendor above: the family / instance / table
qualifier is a **keyword in the command language** (`vrf RED`, `family ipv6`,
`table inet.0`, `-6`). It is part of the grammar, not a typed-out option string.

In Ze that grammar is declared, never parsed by hand. A selector that picks
which command runs is a YANG keyword (a container or leaf consumed as a keyword,
per [`ai/rules/cli.md`](../../../ai/rules/cli.md)), as `ipv6` is in
`show ospf ipv6 database`. A filter that narrows the rows of an answer is a
`| limit` key the owning plugin declares with the command
(`command.RegisterPipeFilters`, or the `pipes[]` of its Stage 1 declaration). For
example, the address-family filter on the neighbor table is
`show neighbor | limit family ipv6`, the `family` key the iface component
declares on `show neighbor`
([`output-and-pipes.md`](output-and-pipes.md), "The pipe language: Nushell, but
simpler").

The `--flag` form (`--family ipv6`, `--limit 50`) is a **presentation artifact of
the offline `cmd/ze/` Go flag tooling** (`flag.NewFlagSet`). It is how that one
front-end renders options. It is not part of the command model and **must never
appear in a `.yang` file**, including in `description` text or comments.

Why this separation matters:

- YANG is the single source of the command grammar, completion tree, and RPC
  dispatch. If a filter is real grammar, it must be a node in the tree so
  completion and dispatch see it. A `--flag` baked into a description is invisible
  to all of that; it is documentation lying about structure.
- The same command is reached from multiple front-ends (SSH CLI, RPC, offline
  `ze` subcommands). Only the offline flag tooling uses `--flags`. Putting a
  `--flag` spelling in YANG wrongly couples the shared model to one front-end.
- Filters belong to the model; rendering belongs to the front-end. Keep them
  apart.

### Correct vs incorrect

| Incorrect (in YANG) | Correct (in YANG) |
|---|---|
| description: "Filter with `--family` ipv4 or ipv6" | `family` selector node; description: "Filter by address family (ipv4, ipv6, any)" |
| description: "Use `--limit` N for large tables" | `limit` leaf (`uint32`); description: "Maximum number of rows" |

### Mechanical check (must return nothing)

```
grep -rnE '\-\-[a-z]' internal --include='*.yang' | grep -vE 'urn:|http|xml'
```

The rule and this check live in [`ai/rules/cli.md`](../../../ai/rules/cli.md)
("No Flag Syntax in YANG"). `--flags` are legitimate only in the offline
`cmd/ze/` flag tooling described in [`ai/rules/cli.md`](../../../ai/rules/cli.md).

## Which register a token belongs to

A filter is keyword grammar because of a wider model. Every token an operator
types belongs to one of three registers. The register decides its spelling.
The daemon states the cut in the operator error it returns when a flag reaches
it: the problem names the flag, the why says `flags are interpreted by the
client, not the daemon`, and the fix is the local `ze` command as typed when
the command also has a local-data handler, or else the command's help
(`show command help "<command>"`), because a daemon-only command takes no flag
and the daemon cannot tell which words were the flag's value
(`firstFlagToken`, `flagRefusal`, `internal/component/plugin/dispatch/command.go`).

Apply these tests in order. The first that answers yes places the token.

| Test | Register | Form |
|------|----------|------|
| Does it name the command's subject, sub-section, action selector (`request peer <sel> teardown`, `clear interface name <n> counters`), or computation input (`show route lookup <ip>`, `show rib rpf family <afi/safi> address <ip>`)? | Command grammar | bare keyword, declared in YANG or a `CommandDecl` |
| Does it narrow a display command's answer, extend its detail server-side, or render/reduce the answer? | Pipe operator | `\| limit <key> <val>`, `\| history`, `\| summary`, `\| json`, `\| count`, `\| match` |
| Does it change how this process STARTS, before any command exists? Which config, daemon, credentials, plugins, listener or colors | Process option | `--flag` |

A subject filter or computation input belongs to Command grammar, while display
narrowing (`| limit <key> <val>`) and a view that works out data server-side
(`show bgp peer | history`) belong to the Pipe operator register (matching
[`docs/architecture/api/commands.md`](../api/commands.md)). Neither belongs to
Process options: `show bgp peer | limit family ipv6/unicast` or `show interface |
limit name eth0`, never `--family ipv6` or `--name eth0`.

### What a `--flag` is never

| Not this | Why | Use instead |
|----------|-----|-------------|
| A command name | A flag that dispatches is a verb in disguise. It enters no tree, so completion, `ze help command` and the grammar feeders never see it | a registered root, or a path under a read verb |
| One of a mutually exclusive set | Several booleans, exactly one legal, is a closed keyword set the type system does not check | one keyword slot |
| A second spelling of a pipe operator | `--json` and `\| json` are one job under two names. Only the operator composes. One shape is allowed: a session default that lowers into the operator, as `commandWithFormat` does | `\| json`, over an answer registered through `command.MustRegisterLocalData` |
| A filter that exists as grammar elsewhere | The operator learns one concept twice, and the two surfaces then disagree about it | the keyword |
| Silently ignored when unknown | The operator's intent is dropped and the exit code reports it was honored | name the token in the error and exit non-zero |

Rendering belongs to the pipe layer on every command. Whether a command reaches
that layer is a fact about how it was registered. It is therefore the defect,
never the exemption: register the answer, then delete the flag.

Feeder 7 of the grammar gate checks all of this.
[`root-namespace-grammar.md`](root-namespace-grammar.md) records what each of
its four findings means.

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| Go's `flag` package reads `-name` and `--name` as the same flag, looks a flag up by its exact name only, so `-abc` is one flag named `abc` and no prefix of a name is accepted, and takes the word after a flag that is not boolean as its value whatever that word begins with. | https://go.googlesource.com/go go1.27.4 src/flag/flag.go FlagSet.parseOne | verified: read the package comment ("One or two dashes may be used; they are equivalent.") and `parseOne`, which strips one or two dashes, looks the rest up in `f.formal` and takes `f.args[0]` as the value, in the GOROOT of go1.27.4 | 2026-12-08 |
| Go's `flag` package stops parsing at the first operand or after `--`, so an option written after an operand is left among the operands, unparsed. | https://go.googlesource.com/go go1.27.4 src/flag/flag.go FlagSet.parseOne | verified: read the package comment ("Flag parsing stops just before the first non-flag argument ("-" is a non-flag argument) or after the terminator "--".") and `parseOne`'s return on a word that is not dash-leading, in the GOROOT of go1.27.4 | 2026-12-08 |
| Go's `flag` package answers an undeclared `-h`, `--h`, `-help` or `--help` as a help request (`ErrHelp`), and a set with `ExitOnError` exits the process with status 0 for it and 2 for any other parse error. | https://go.googlesource.com/go go1.27.4 src/flag/flag.go FlagSet.Parse | verified: read the `name == "help" \|\| name == "h"` branch of `parseOne` and the `ExitOnError` case of `Parse`, in the GOROOT of go1.27.4 | 2026-12-08 |
| Go's `FlagSet.PrintDefaults` prints every declared flag with one dash, `-name`, whatever its length. | https://go.googlesource.com/go go1.27.4 src/flag/flag.go FlagSet.PrintDefaults | verified: read its `fmt.Fprintf(&b, "  -%s", flag.Name)` line in the GOROOT of go1.27.4 | 2026-12-08 |
| GNU's conventions read an argument as an option when it begins with a dash, a one-dash token as a cluster of one-letter options (`-abc` is `-a -b -c`), an option argument either as the next token or joined to its letter (`-o foo` or `-ofoo`), a long option as `--name` or `--name=value`, a lone `-` as an ordinary operand, and `--` as the end of options, after which every argument is an operand even when it begins with a dash. | https://sourceware.org/glibc/manual latest html_node/Argument-Syntax.html | verified: read section 26.1.1 "Program Argument Syntax Conventions" of the GNU C Library manual on 2026-12-08 | 2026-12-08 |
| GNU's `getopt` and `argp_parse` reorder argv so options written among or after operands are parsed as if they came first, unless the `_POSIX_OPTION_ORDER` environment variable is defined, and GNU lets a user abbreviate a long option to any unique prefix. | https://sourceware.org/glibc/manual latest html_node/Argument-Syntax.html | verified: read section 26.1.1 of the GNU C Library manual on 2026-12-08, which calls the reordering "nonstandard" | 2026-12-08 |
| FRR 10.7.1 takes the AS number of the BGP of a VRF from the command that opens it, `router bgp` with the AS number and `vrf` with the name. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_vty.c router_bgp | verified: read at the frr-10.7.1 tag, not run | 2026-12-24 |
| In FRR 10.7.1 the BGP or the OSPF of a VRF uses the router ID stated for it, and without one the router ID that zebra has for that VRF. Zebra takes that one from the configuration of the VRF or from the addresses of the interfaces in it, and never from the default VRF. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgpd.c bgp_router_id_zebra_bump, https://github.com/FRRouting/frr frr-10.7.1 ospfd/ospfd.c ospf_process_refresh_data, https://github.com/FRRouting/frr frr-10.7.1 zebra/router-id.c router_id_get, https://github.com/FRRouting/frr frr-10.7.1 zebra/router-id.c router_id_add_address | verified: read the four functions at the frr-10.7.1 tag, not run | 2026-12-24 |
| In the BGP of a VRF, FRR 10.7.1 refuses each IPv4 and IPv6 address family except unicast, multicast and EVPN, so it refuses VPN, labeled unicast and flowspec. It makes the state of BGP link-state for the default instance only. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_vty.c address_family_ipv4_safi, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_vty.c address_family_ipv6_safi, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_ls.c bgp_ls_init | verified: read the three functions at the frr-10.7.1 tag, not run | 2026-12-24 |
| FRR 10.7.1 writes the redistribution into BGP inside the BGP instance, and that instance then gets the routes of its own VRF. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_vty.c bgp_redistribute_ipv4, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_zebra.c bgp_redistribute_set | verified: read both functions at the frr-10.7.1 tag, not run | 2026-12-24 |
| BIRD 3.4.1 moves routes between two routing tables with a `pipe` protocol, which names two different tables of one type. | https://gitlab.nic.cz/labs/bird v3.4.1 proto/pipe/pipe.c pipe_postconfig, https://gitlab.nic.cz/labs/bird v3.4.1 proto/pipe/pipe.c pipe_rt_notify | verified: read both functions at the v3.4.1 tag, not run | 2026-12-24 |
| FRR 10.7.1 finds a route map by its name, and a prefix list by its address family and name, with no VRF in the lookup. BIRD 3.4.1 defines a named filter as a symbol of the configuration, with no VRF. | https://github.com/FRRouting/frr frr-10.7.1 lib/routemap.c route_map_lookup_by_name, https://github.com/FRRouting/frr frr-10.7.1 lib/plist.c prefix_list_lookup, https://gitlab.nic.cz/labs/bird v3.4.1 filter/config.Y filter_def | verified: read at the frr-10.7.1 and v3.4.1 tags, not run | 2026-12-24 |
| BIRD 3.4.1 names the VRF of a protocol with the option `vrf` of that protocol. | https://gitlab.nic.cz/labs/bird v3.4.1 nest/config.Y proto_item | verified: read at the v3.4.1 tag, not run | 2026-12-24 |

## Design decisions

| Decision | It forbids | Source | Date |
|---|---|---|---|
| The token-position rule for operational commands stays unchanged. BGP family selection folds from `show bgp family <afi> <safi>` into `show bgp \| limit family <afi/safi>`, and `show bgp` exposes `\| summary` across both views. | Accepting an AFI beside subcommands immediately after `show bgp`. Accepting a literal subcommand in a declared value position, or keeping `show bgp family <afi> <safi>` as a subcommand. | plan/records/ruling-bgp-family-keyword.md, plan/records/ruling-cli-structured-tree-and-pipes.md | 2026-12-08 |
| The BGP Egress Peer Engineering and link-state exporter configuration paths are `bgp epe` and `bgp ls-export`. | Sibling top-level configuration blocks `bgp-epe` and `bgp-ls-export`. | plan/records/ruling-nest-bgp-feature-config.md | 2026-12-01 |

**`--version`, `-V`, `--help` and `-h` stay additive beside `ze version` and
`ze help`, and registered environment settings derive global GNU process
options automatically.** Every Unix program answers `--version`/`-V` and
`--help`/`-h` before any help exists to say otherwise. Alongside them, the
process-option register on `cmd/ze` parses GNU `--<kebab>` options (plus
`--no-<kebab>` for booleans and declared `CLIAliases`) derived automatically
from registered `env.EnvEntry` keys and overridable YANG paths under
`CLI > env > config > default` before any verb runs
(`docs/architecture/config/environment.md`). Daemon/YANG commands and rendering
flags remain strictly flag-free.
<!-- source: cmd/ze/ze_core_dispatch.go -- zeParseGlobalFlags, buildCLIEnvFlagTable, lookupCLIEnvOrConfigFlag -->
