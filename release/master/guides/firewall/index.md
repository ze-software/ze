# Firewall

Ze manages nftables packet filter and NAT rules from a single `firewall { }` YANG
section. The abstract data model describes matches (when) and actions (then);
the kernel firewall backend lowers them to nftables kernel expressions.

Before upgrading, rename the match block in each firewall term from
`from` to `when` in saved configurations and automation, including `set`
commands. Keep the conditions and the `then` block intact. Ze rejects the old
keyword. Removing the conditions would create a catch-all within the same scope.

<!-- source: internal/component/firewall/model.go -- Match and Action type definitions -->
<!-- source: internal/component/firewall/config.go -- parseWhenBlock, parseThenBlockForTable -->
<!-- source: internal/component/firewall/engine.go -- runEngine, OnConfigure, OnConfigApply -->
<!-- source: internal/plugins/firewall/nft/lower_linux.go -- nftables expression lowering -->

## Check a lab rule

Use an isolated table and keep console access. Pick one packet the rule
should match and one it should leave alone. Record both verdicts before
changing the rule. For a remote edit, use a
[confirmed commit](../config-editor/index.md#commit-confirmed) or a
[monitored commit](../config-editor/index.md#commit-monitored).

At the Ze prompt, use [`show firewall trace`](#cli) to evaluate both packets
against the applied rules without sending traffic. Check the verdict and
the term that matched. If another term wins, check the
[packet path and rule order](#chains-hooks-and-the-packet-path).
Remove the lab term or [restore the previous configuration](../config-editor/index.md#rollback)
and repeat both traces.

## Backend

| Backend | Platform | Default | Mechanism |
|---------|----------|---------|-----------|
| `kernel` | Linux | yes | google/nftables netlink library |
| `vpp` | Linux with VPP | no | GoVPP ACL classify pipeline and per-instance NAT44-ED ([compatibility and limits](#vpp-backend-compatibility-and-limits)) <!-- source: internal/plugins/firewall/nft/register.go -- RegisterBackend("kernel") --> <!-- source: internal/plugins/firewall/vpp/register.go -- RegisterBackend("vpp") --> |

```ze
firewall {
    backend kernel;
}
```

`backend vpp` needs the VPP component, which only a build with the `ze_vpp`
tag carries. Selecting it starts that component with the firewall and orders
the firewall after it; `backend kernel` does not start it, though the firewall
still starts after VPP when a `vpp {}` block runs it. In a build without
`ze_vpp`, `ze config validate`, a commit and daemon boot all refuse
`firewall backend vpp` before anything is applied, naming the leaf and the
`ze_vpp` tag, where the config used to pass validation and fail at apply.

Ze loads VPP's ACL plugin for `backend vpp`, its NAT plugin once a chain of
`type nat` is configured, and its policer plugin once a term has `limit-rate`.
The commit that first needs one of them restarts a VPP that Ze started, and VPP
forwards nothing until it is ready again
([VPP guide](../vpp/index.md#plugins-loaded-for-the-firewall-and-tunnels)).
<!-- source: internal/plugins/firewall/vpp/register_startup.go -- aclPluginRequired, natPluginRequired, policerPluginRequired -->

<!-- source: internal/component/firewall/register.go -- vppPlugin, backendVPP, ConfigNeeds -->
<!-- source: internal/component/config/optional_provider.go -- refuseAbsentOptionalProviders -->

`firewall backend` must match `interface backend` whenever a `firewall` block is
configured, `firewall backend` is set explicitly, or a firewall table producer
(`control-plane-protection`, `ddos-local`, `anomaly-shape`,
`flowspec-firewall` including via `--plugin`, or `firewall-wireguard` when a
WireGuard interface configures `allow-from`/`deny-from`) is active:

- Under `interface backend vpp`, leaving `firewall backend` at `kernel` is
  refused at `ze config validate`, commit, reload, and daemon start, with
  `set firewall backend vpp` as the fix (or deleting the `plugin` block /
  dropping `--plugin` for `flowspec-firewall`).
- Under `interface backend kernel`, setting `firewall backend vpp` is refused
  with `set firewall backend kernel` or `set interface backend vpp` as the fix.
- `ze doctor` reports these mismatches under `doctor-dataplane-mismatch`.

A VPP firewall configuration pairs matching selectors:

```ze
interface {
    backend vpp;
}
firewall {
    backend vpp;
}
```

See [Features by Data Plane](../dataplane-features/index.md) for the full generated
matrix of selectors, features, and `ze:backend` gates.

<!-- source: internal/component/config/dataplane_verdict.go -- evaluateDataPlaneVerdict -->

### Clean-shutdown teardown

`flush-on-shutdown` controls whether stopping the `ze` process removes ze-owned
tables from the kernel. It defaults to `true`: an orderly stop (SIGTERM, e.g.
`systemctl stop ze`) tears the tables down so a stopped daemon leaves no rules
behind. It keys off how the process exits, and is unrelated to BGP graceful
restart -- that concerns only RIB/FIB route retention while a peer re-establishes
and never restarts the daemon, so it never reaches this path.

Set it to `false` to use `ze` as a **one-shot provisioner**: apply the firewall
(and interface) configuration, let the process exit, and leave the rules running
in the kernel -- the way `nft -f` programs a ruleset and returns. Nothing is torn
down when `ze` quits.

```ze
firewall {
    backend kernel;
    flush-on-shutdown false;   # one-shot: program the rules, exit, leave them running
}
```

A crash (SIGKILL, panic, power loss) never runs the shutdown path, so ze-owned
tables **always** persist across a crash regardless of this setting. The firewall
component performs the teardown of every table as a single ordered actor, so
table removal never races the backend close.

What `flush-on-shutdown false` keeps:

| Producer | After an orderly stop | At the next start |
|----------|-----------------------|-------------------|
| firewall tables, `control-plane-protection` | The tables stay | Each table the configuration still names is replaced; one it no longer names stays |
| `policy-routes` | The `ze_pr` table, its ip rules and the routes of its next-hop tables stay | Ze moves from them to what the configuration says, and removes the rules it no longer asks for. With no policy in the configuration, it removes all of it |
| `ddos-local` | No promise: its drop rule can stay or go | It is cleared, because an attack response does not outlive the process that installed it |

The last one is on purpose, so do not use one-shot mode to keep a DDoS drop; see
[DDoS mitigation](../ddos-mitigation/index.md). Deleting a producer's configuration and
reloading always removes what it installed, whatever this option says.

If you delete the configuration of the firewall or of `control-plane-protection` while ze
is stopped, nothing clears the tables its last run left. Start ze with that
configuration, delete it, and reload. Policy routing needs no such step: each start with
no policy removes what an earlier run left, also after a crash, and logs a warning with
the code `doctor-policy-route-left`
([What stays after a stop or a crash](../policy-routing/index.md#what-stays-after-a-stop-or-a-crash)).
<!-- source: internal/plugins/policyroute/installer.go -- policyState.stop -->
<!-- source: internal/plugins/policyroute/rules_linux.go -- linuxRuleManager.held -->
<!-- source: internal/plugins/policyroute/left.go -- policyState.removeLeftAtStart -->
<!-- source: internal/plugins/ddos/local/register.go -- stopResponder, clearStaleDropRule -->

### The reconcile deadline

Ze serializes the whole firewall reconcile: a snapshot of every owner's tables
followed by one `Backend.Apply`, under one process-wide lock. The owners are the
firewall component, `control-plane-protection`, `policy-routes`, and `ddos-local`.
A dataplane call that never returns therefore does not stall one owner, it stalls
all of them.

Each backend bounds one dataplane round-trip. Neither bound can be turned off. A
value below the floor or above the ceiling clamps, and an unparseable value falls
back to the default, because an unbounded call is the failure this guard exists to
prevent. The ceiling is one shared constant, `firewall.MaxBackendDeadline`, which
the latency histogram's last finite bucket is also derived from.

| Backend | Bounds | Environment variable | Default | Range |
|---------|--------|----------------------|---------|-------|
| `kernel` | One nftables netlink round-trip | `ze.firewall.nft.netlink-timeout` | 10s | 1s to 60s |
| `vpp` | One VPP binary-API round-trip | `ze.firewall.vpp.reply-timeout` | 10s | 1s to 60s |

The VPP backend previously ran with no bound at all. govpp's default reply timeout
is 0, which govpp documents as disabling the timeout, and `Channel.ReceiveReply`
has no context arm, so a wedged VPP held the process-wide reconcile lock
indefinitely.

<!-- source: internal/plugins/firewall/nft/deadline_linux.go -- netlinkTimeout, withNetlinkDeadline -->
<!-- source: internal/plugins/firewall/vpp/timeout_linux.go -- vppReplyTimeout, newGovppOps -->
<!-- source: internal/component/firewall/backend.go -- MaxBackendDeadline, ErrKernelTimeout -->

When the deadline expires the apply fails, and ze logs an error saying the
dataplane did not answer within the backend deadline and its ruleset is now behind
the registry. That log sits outside the metrics path, so it is written whether or
not telemetry is enabled.

A commit that the firewall refuses leaves the running rules, their counters and
`flush-on-shutdown` as they were. When the answer to the commit is lost, the kernel
can hold the new rules. Ze then applies the previous rules again, which sets their
counters to zero, and the commit error says so.
<!-- source: internal/component/firewall/engine.go -- keptTablesAfterRefusal, answerRefusedApply -->
<!-- test: internal/component/firewall/engine_refused_commit_test.go TestCommitRefusedForAnotherOwnersTableKeepsTheFirewall, TestCommitWithALostAnswerAppliesThePreviousTables -->

A dataplane that is ABSENT is a different condition and is deliberately not
reported as a timeout: when VPP is not connected, `Apply` returns immediately
without waiting, Ze queues the tables and reports `doctor-firewall-pending`,
and the latency histogram records `result="queued"` rather than an error or
timeout.

| Metric | Type | Labels | Meaning |
|--------|------|--------|---------|
| `ze_firewall_apply_duration_seconds` | histogram | `result` | Time spent in `Backend.Apply`. `result` is `ok`, `queued`, `timeout`, `error`, or `panic`. |
| `ze_firewall_apply_timeout_total` | counter | | Reconciles that failed because the dataplane did not answer within the backend deadline. |
| `ze_flowspec_rules_refused_total` | counter | `reason` | FlowSpec routes received from a peer that did not become a firewall rule. `reason` is `unknown-protocol`, `unsupported-component`, `unsupported-action`, `parse`, `max-rules`, or `firewall-refused` (the kernel refused the rule). |

The `result` label is what separates a healthy-but-slow apply from one that gave
up: a backend deadline of 10s and a 10s successful reconcile land in the same
latency bucket, and only the label tells them apart. Both signals derive from one
result value, so they cannot drift apart. A backend that panics is recorded as
`panic` rather than lost or filed as healthy.

The firewall keeps no trace of a refused FlowSpec route, so `show firewall` has
nothing to render. The peer believes ze filters the traffic and ze does not,
which is what the counter reports.

<!-- source: internal/component/firewall/metrics.go -- observeApply, applyDurationBuckets -->
<!-- source: internal/plugins/flowspec-firewall/metrics.go -- countRuleRefused -->
<!-- source: internal/component/firewall/registry.go -- ApplyAll -->

## Tables and Chains

**An input chain with `policy drop` can lock you out.** It drops everything no
term accepts, your own management session included. Before you commit one, check
that its terms accept established and related traffic, the loopback interface,
ICMP, ICMPv6 (IPv6 neighbour discovery stops without it) and SSH from your
management network. Add a term for each protocol the router itself serves or
speaks, such as BGP, OSPF, DHCP or DNS. Then commit with a confirmation window,
for example `commit confirmed 120`: if you lose access and cannot type
`commit accept`, Ze restores the previous configuration by itself. See
[Commit Confirmed](../config-editor/index.md#commit-confirmed). In `ze cli` or `ze ssh`,
[`commit monitored 120`](../config-editor/index.md#commit-monitored) also finds a rule that blocks
only new SSH logins while your open session still works. It checks your own access and no
other service. The examples on this page
accept SSH from `192.0.2.0/24`: replace it with your own management network.
<!-- source: internal/component/config/confirm/monitored.go -- Window.Monitored -->

Ze owns all tables whose kernel name starts with `ze_`. A table contains one or
more chains; a base chain has a type, hook, priority, and default policy.

```ze
firewall {
    backend kernel;
    table wan {
        family inet;
        chain input {
            type filter;
            hook input;
            priority 0;
            policy drop;
            term established {
                when {
                    connection-state established,related;
                }
                then {
                    accept;
                }
            }
            term loopback {
                when {
                    input-interface lo;
                }
                then {
                    accept;
                }
            }
            term icmpv4 {
                when {
                    protocol icmp;
                }
                then {
                    accept;
                }
            }
            term icmpv6 {
                when {
                    protocol icmpv6;
                }
                then {
                    accept;
                }
            }
            term management-ssh {
                when {
                    protocol tcp;
                    source-address 192.0.2.0/24;
                    destination-port 22;
                }
                then {
                    accept;
                }
            }
        }
    }
}
```

### Tables another feature installs

A `ze_` table is not always one the `firewall { }` section declared. A feature
that needs kernel state of its own publishes a table through the same backend,
so it appears beside yours in `show firewall ruleset | limit name <name>` and is withdrawn
with the configuration that asked for it.

`system conntrack module <helper>` is another: each listed helper publishes
`ze_conntrack_helpers` (family `inet`) or `ze_conntrack_helpers_ip` (family
`ip`, for helpers the kernel registers for IPv4 only). Each holds one `ct
helper` object per kernel helper and transport, and `prerouting` and `output`
chains at priority -5 that assign it by destination port, so the assignment
runs before your own chains at priority 0. A chain of yours at a priority below
-5 sees the connection before the helper is attached. The per-helper ports are
in [the configuration guide](../configuration-model/index.md), `system conntrack`.

Whenever any named [network instance](../network-instances/index.md) is configured on
the `kernel` backend—even with no `firewall { }` or `system conntrack { }`
block—Ze automatically loads and installs `table inet ze_vrf_conntrack`
(`show firewall ruleset | limit name vrf_conntrack`). Its `prerouting` and
`output` base chains (`priority -300`, `policy accept`) isolate original-direction
conntrack tuples in each instance's numeric routing-table zone
(`ct original zone set <table-id>`) while leaving `default` and all reply tuples
in zone `0` alongside an empty `inet` `postrouting` NAT chain (`priority 105`),
so overlapping addresses across instances stay isolated and cross-instance
`next-table` or `policy route` return traffic matches cleanly.
<!-- source: internal/component/firewall/conntrack_zones.go -- BuildVRFConntrackTables -->
<!-- source: internal/plugins/firewall/nft/lower_linux.go -- lowerSetCtZone -->

One example: a BGP peer configured
with `connection { ttl { max N; } }` (RFC 5082 GTSM) gets `ze_gtsm`, an input
chain with two kinds of term for that peer.

| Term | Matches | Why |
|------|---------|-----|
| `dangerous-<peer>-listen` | TCP from the peer to Ze's listen port with a TTL (IPv4) or hop limit (IPv6) below the peer's floor, then drop | The SYN reaches the listener before the accepted socket carries its own floor, so a spoofed SYN would otherwise cost a SYN-ACK and a request socket |
| `dangerous-<peer>-type<N>-quoted-<side>` (IPv4 only) | An ICMP error which quotes that peer's BGP session and arrives below the floor | The related messages RFC 5082 Section 6.1 covers |

A GTSM dynamic group gets one listen term per range, named
`dangerous-<address>-<length>-listen`, with the range as its source and the
group template's floor. A SYN to the listen port from any other source, or
from the peer to any other port, matches no term: RFC 5082 Section 3 forbids
dropping a packet GTSM classifies as Unknown.

A link-local peer is on one interface, so its terms also match that input
interface, and their names end with it: `dangerous-fe80--1-listen_eth0`. A peer
with the same address on another interface has terms of its own, or none.

A dynamic group with a `local ip` gets connections at that address only, so its
terms also match that destination, and their names end with it:
`dangerous-10-3-0-0-24-listen__to-192-0-2-1`. When that address is link-local,
the terms also match its interface, and the name ends with
`__to-fe80--a_eth0`. With `local ip auto` or a wildcard address, the terms match
every destination.

A listen port other than 179 is in the names too, as in
`dangerous-10-3-0-0-24-listen-1790`. Two dynamic groups with one range on two
listen ports each have their own terms.
<!-- source: internal/component/gtsm/gtsm.go -- fromLink, toLocal, nameOnPort -->

A dynamic group whose range is inside a wider GTSM range on the same port owns
its own SYNs, because the listener gives the connection to that group. It gets a
`claimed-<source>-listen` term that accepts its TCP to the listen port, after
its own drop term when it has a floor and before the wider range's drop, so
the range never judges it by the range's floor. The accept ends only the
`ze_gtsm` chain; every other table still sees the packet. A prefix two
groups share at one local address and listen port is judged only by the one the listener picks,
the first of the two. At two local addresses or on two ports, each group has its own terms.
A single peer is never inside a range: that configuration is refused.
<!-- source: internal/component/gtsm/gtsm.go -- claimTerm, narrowestFirst -->
<!-- source: internal/component/bgp/reactor/gtsm.go -- gtsmRangesLocked -->

Every term carries a packet counter (the kernel firewall backend adds one to each rule),
so `show firewall ruleset | limit name gtsm` shows how many below-floor SYNs each
`dangerous-...-listen` term dropped.
<!-- source: internal/plugins/firewall/nft/backend_linux.go -- nftBatch.addChainRules -->
<!-- source: internal/plugins/firewall/nft/cmd_show.go -- handleShowFirewallRuleset -->


The ICMP terms name the session by the header the error quotes (the peer as
the quoted destination, and the BGP port), whoever sent the error. They
therefore read the quoted header as a raw payload compare
(`@th,192,32 0xc0000202` is 192.0.2.2) and carry no `ip saddr`.
`show firewall ruleset | limit name gtsm` lists the table, and removing the peer's `ttl`
block removes its terms; the table goes with the last GTSM peer. The full list of table owners is in
[table ownership](https://github.com/ze-software/ze/blob/main/docs/architecture/firewall/table-ownership-and-shutdown-flush.md).
<!-- source: internal/component/gtsm/gtsm.go -- FilterTables, peerTerms -->

When BGP peers in named [network instances](../network-instances/index.md#bgp-in-a-network-instance)
configure `ttl`, Ze publishes every instance's rules in the same `ze_gtsm` table without
cross-VRF overlap. Named-instance input terms match protocol first and then `iifname <vrf>`
ahead of one VRF-accept term and the unchanged default-instance rules, so default rules
never judge VRF traffic. Link-local GTSM peers and ranges inside a VRF run in a separate
`inet` `prerouting` chain matching the enslaved port before VRF receive rewrites `iifname`.
Each instance's `RTAX_HOPLIMIT` host routes live in that instance's routing table, and
removing one instance's `bgp` block withdraws only its slice while keeping other instances
intact.
<!-- source: internal/component/gtsm/instance.go -- SetPeersForInstance, RemoveInstance, FilterTablesForInstances -->

WireGuard source access lists (`interface wireguard <name> allow-from` and
`deny-from`, owned by the `firewall-wireguard` plugin) publish the reserved
`inet` input-hook table `ze_wireguard_source_access` (`policy accept`). Because
the kernel or VPP holds the WireGuard UDP socket rather than Ze, the plugin
lowers disjoint winning allow and deny regions per address family into
per-interface interval sets and terms matching UDP to that interface's explicit
`listen-port`: counted drop from `wg_<name>_deny_v4`/`_v6`, accept from
`wg_<name>_allow_v4`/`_v6`, and counted default drop (`wg_<name>_default_drop`)
whenever `allow-from` is written. Terms carry no connection-state match so a
newly denied peer is dropped even with an active flow. Inspect the table with
`show firewall ruleset | limit name wireguard_source_access`; removing the last
list withdraws the table. `ze doctor` checks kernel readback through
`wireguard-source-access-table` (`doctor-wireguard-access-missing`), and a
data-plane mismatch between `interface backend` and `firewall backend` refuses
commit, reload, validation, and startup. See
[Service source access lists](../source-access-lists/index.md#wireguard-source-access-through-the-firewall).
<!-- source: internal/component/firewall/plugins/wireguard/table.go -- tableName, buildTables -->
<!-- source: internal/component/firewall/plugins/wireguard/register_tables.go -- init -->
<!-- source: internal/component/firewall/plugins/wireguard/doctor.go -- checkWireguardAccessTable, doctorWireguardAccessMissingCode -->

### Table Families

`inet` (dual-stack), `ip`, `ip6`, `arp`, `bridge`, `netdev`.

A table of family `arp` sees the ARP header where the other families see the
IP header, so a match that reads the IP header or the transport header behind
it is refused there at verify: `source-address`, `destination-address`,
`source-port`, `destination-port`, `protocol`, `connection-state`,
`connection-mark`, `tcp-flags`, a named-set match, and the IRR
leaves. The error names the leaf and says "family arp carries no
IP header"; move the term to a table of family `ip`, `ip6` or `inet`.
`icmp-type`, `icmpv6-type` and `dscp` keep their own family refusals.
<!-- source: internal/component/firewall/validate.go -- validateMatch, ipHeaderMatchLeaf -->

A table name a feature installs is reserved for that feature, in every
family, whether or not the feature is configured. A table of yours whose
kernel name (`ze_` + its name) is one of them, such as `vrrp`,
`vrrp_owner_arp`, `vrrp_owner_nd`, `copp`, `iface_rpf` or
`wireguard_source_access`, is refused at
verify with the owner that holds it: two owners in one kernel table would
overwrite each other's chains. Rename the table. The reserved set depends on the
features your build includes, because a feature compiled out of the build
reserves nothing. The reserved names are listed in
[table ownership](https://github.com/ze-software/ze/blob/main/docs/architecture/firewall/table-ownership-and-shutdown-flush.md),
Rule 2.
<!-- source: internal/component/firewall/reservation.go -- refuseReservedTableNames -->

### Chains, Hooks, and the Packet Path

A chain groups ordered `term` rules inside a table. The name you give a chain (for example `chain prerouting` or `chain wan-in`) is arbitrary and is only used to identify it in configuration, in `jump` or `goto` targets, and in `show firewall` output. What attaches a chain to the Linux kernel is its `hook`.

Ze supports two kinds of chains, mirroring Linux `nftables`:

- **Base chains** declare `type`, `hook`, `policy` (`accept` or `drop`), and an optional `priority` (defaults to `0`). The kernel registers a base chain directly at the named Netfilter hook, so packets enter it automatically as they traverse the network stack. If a packet reaches the end of a base chain without matching a terminal verdict, the chain's `policy` decides its fate.
- **Regular chains** omit `type`, `hook`, `priority`, and `policy`. The kernel never delivers packets to a regular chain on its own. Another chain in the same table must invoke it with `jump` (if no term decides the packet, evaluation returns to the next term in the caller) or `goto` (evaluation does not return to the caller).

The terms of a chain run from the first to the last. To put a term in another place, use `insert` in the configuration editor: `insert firewall table wan chain input term allow-ssh before drop-all`. It works in file mode and in a session, where the new order takes effect at `commit`. [Moving a list entry](../config-editor/index.md#moving-a-list-entry) describes the command.

#### Netfilter hooks

Netfilter hooks are fixed interception points built into the Linux networking stack. Every packet passing through the kernel triggers the hooks along its path in order, and at each hook the kernel runs every attached base chain for the packet's protocol family.

```text
                                 local process
                                   ^       |
                                   |       v
                               [input]  [output]
                                   ^       |
                                   |       v (routing decision)
wire --> [ingress] --> [prerouting] --> (routing decision) --> [forward] --> [postrouting] --> [egress] --> wire
                                                                                 ^
                                                      (from [output]) -----------+
```

| Hook | Position in the Linux packet path | Table families | Typical router use |
|------|-----------------------------------|----------------|--------------------|
| `ingress` | Immediately after the NIC driver passes a frame to the kernel, before IP routing and before `prerouting` | `netdev`, `inet` (also used by `flowtable` blocks with an explicit `device` list) | Very early packet drops and `flowtable` fast-path offload |
| `prerouting` | Every incoming packet after basic L3 header validation and before the kernel's routing decision | `ip`, `ip6`, `inet`, `bridge` | Destination NAT (`dnat`, `redirect`), `tproxy` transparent interception, policy-routing packet marks (`mark-set`) that influence the routing lookup |
| `input` | Incoming packets whose routing decision chose the local router itself | `ip`, `ip6`, `inet`, `bridge`, `arp` | Control-plane protection (SSH, BGP, OSPF, management access to the router) |
| `forward` | Incoming packets whose routing decision sends them out another interface (transit traffic) | `ip`, `ip6`, `inet`, `bridge` | Transit filtering between interfaces and zones, TCP MSS clamping on forwarded flows, `flow-offload` into a flowtable |
| `output` | Packets originated by processes running on the router itself, right before or alongside the local routing decision | `ip`, `ip6`, `inet`, `bridge`, `arp` | Filtering or marking locally generated traffic, local destination NAT |
| `postrouting` | Every outgoing packet (both forwarded and locally originated) after the routing decision, right before transmission | `ip`, `ip6`, `inet`, `bridge` | Source NAT (`snat`, `masquerade`), egress DSCP marking, TCP MSS clamping |
| `egress` | Immediately before the packet is handed to the NIC driver for transmission | `netdev` | Late per-interface egress filtering at the link layer |

In family `arp`, Linux defines only the `input` and `output` hooks; Ze refuses any other hook on an `arp` table. In `netdev` and `inet`, `ingress` and `egress` base chains are per-device hooks in the kernel (Ze has no setting that binds a chain to a device, so use a flowtable or another hook; for flowtables, list the interfaces under `flowtable <name> { hook ingress; device [ ... ]; }`).

#### Chain types

Every base chain declares a `type` that tells Linux what kind of work the chain performs at its hook:

| Type | What the kernel does | Hooks and families |
|------|----------------------|--------------------|
| `filter` | Evaluates matches and applies verdicts (`accept`, `drop`, `reject`, `jump`, `goto`, `return`) or packet actions (`mark-set`, `dscp-set`, `tcp-mss`, `tcp-mss-clamp-to-pmtu`, `tproxy`, `flow-offload`) on every packet that reaches the hook. | Every hook supported by the table family. |
| `nat` | Runs address and port translation (`dnat`, `snat`, `masquerade`, `redirect`) on the first packet of each connection tracked by conntrack; subsequent packets in the same flow reuse the stored translation automatically. | `ip`, `ip6`, and `inet` tables at `prerouting`, `input`, `output`, and `postrouting`, with `priority` greater than `-200` so connection tracking runs first. See [NAT rule placement in nftables](#nat-rule-placement-in-nftables). |
| `route` | Re-runs the kernel routing lookup after the chain finishes whenever a term modified a routing-relevant field (such as a packet mark or destination address) on a locally originated packet. | `output` hook in `ip`, `ip6`, and `inet` tables. |

#### Priority and evaluation order

When more than one base chain attaches to the same hook (either in your own tables or alongside Ze's built-in feature tables such as `ze_conntrack_helpers` at `-5` or `ze_pr` at `-150`), the kernel runs them in ascending numeric `priority` order: lower numbers run first. Ze accepts integer priorities from `-400` to `400` and defaults an omitted priority to `0`.

| Standard nftables landmark | Priority | Typical role |
|----------------------------|----------|--------------|
| `raw` | `-300` | Pre-conntrack filtering and mark assignment |
| `conntrack` (kernel) | `-200` | Linux connection-tracking registration (NAT chains must use a priority above `-200`) |
| `mangle` | `-150` | Packet marking, DSCP, and `tproxy` before NAT and routing |
| `dstnat` | `-100` | Destination NAT (`dnat`, `redirect`) at `prerouting` or `output` |
| `filter` | `0` | Standard packet filtering |
| `security` | `50` | Mandatory access-control packet labelling |
| `srcnat` | `100` | Source NAT (`snat`, `masquerade`) at `postrouting` or `input` |

A `drop` or `reject` verdict terminates packet processing immediately. An `accept` verdict ends evaluation of the current base chain and passes the packet on to the next base chain registered at the same hook (if one exists with a higher priority) or to the next stage of the Linux packet path. Because multiple tables share the same hooks, dropping a packet in an earlier base chain prevents later chains from seeing it, while accepting a packet in one base chain still lets a later base chain at the same hook drop it.

#### Linux documentation references

Ze's `kernel` backend programs native Linux `nf_tables` chains directly over netlink, so the kernel's own hook and chain semantics govern packet behaviour:

- [Netfilter hooks (nftables wiki)](https://wiki.nftables.org/wiki-nftables/index.php/Netfilter_hooks) for the full Linux hook traversal diagram, family hook matrices, and standard priority definitions.
- [Configuring chains (nftables wiki)](https://wiki.nftables.org/wiki-nftables/index.php/Configuring_chains) for base chains, regular chains, chain types, and policy rules.
- [Transparent proxy support (Linux kernel documentation)](https://docs.kernel.org/networking/tproxy.html) for how `prerouting`, `socket`, `tproxy`, and local policy routing interact in Linux.
- [Netfilter's flowtable infrastructure (Linux kernel documentation)](https://docs.kernel.org/networking/nf_flowtable.html) for how `ingress` flowtables offload established forwarded flows past the `forward` hook.

<!-- source: internal/component/firewall/model.go -- Chain.Validate, parseChainHook, parseChainType -->
<!-- source: internal/component/firewall/config.go -- parseChainWithDatasets -->
<!-- source: internal/component/firewall/validate_nft_nat.go -- validateNftNATBaseChain -->
<!-- source: internal/plugins/firewall/nft/lower_linux.go -- lowerHook, lowerARPHook, lowerChainType -->

## Match Types (when block)

| Config key | Match | Example |
|------------|-------|---------|
| `source-address` | IP prefixes, hosts, `@address-group`, or `none` (a leaf-list) | `source-address 10.0.0.0/8;` or `source-address [ @noc 192.0.2.1 ];` |
| `destination-address` | IP prefixes, hosts, `@address-group`, or `none` (a leaf-list) | `destination-address 192.168.1.0/24;` or `destination-address @servers;` |
| `source-port` | Port, range, comma-list, or `@port-group` | `source-port 1024-65535;` or `source-port @ephemeral;` |
| `destination-port` | Port, range, comma-list, or `@port-group` | `destination-port 22;` or `destination-port 80,443;` or `destination-port @web;` |
| `protocol` | L4 protocol name (see below) | `protocol tcp;` |
| `input-interface` | Interface name, prefix wildcard, or `@interface-group` | `input-interface eth0;` or `input-interface @lan-ifs;` |
| `output-interface` | Interface name, prefix wildcard, or `@interface-group` | `output-interface "ppp*";` or `output-interface @wan-ifs;` |
| `input-network-instance` | Arriving network instance (`default` or named instance; `ingress`, `prerouting`, `input`, `forward`) | `input-network-instance red;` |
| `output-network-instance` | Leaving network instance (`default` or named instance; `forward`, `output`, `postrouting`, `egress` on `kernel`; `output`, `postrouting`, `egress` on `vpp`) | `output-network-instance blue;` |
| `icmp-type` | ICMP type (name or number) | `icmp-type echo-request;` |
| `icmpv6-type` | ICMPv6 type (name or number) | `icmpv6-type nd-neighbor-solicit;` |
| `hop-limit` | Exact IPv6 hop limit (0-255, `ip6`/`inet`, kernel only) | `hop-limit 255;` |
| `connection-state` | Conntrack states | `connection-state established,related;` |
| `connection-mark` | Mark value/mask | `connection-mark 0x10/0xff;` |
| `mark` | Packet mark value/mask | `mark 0x10/0xff;` |
| `dscp` | DSCP value (name or number) | `dscp ef;` |
| `tcp-flags` | TCP header flags (`<flags>`, `<flags>/<mask>`, or `none/<mask>`) | `tcp-flags syn;` or `tcp-flags syn/syn,rst;` or `tcp-flags none/syn,rst;` |
| `destination-local` | The destination is an address this router holds (no value, `kernel` backend only) | `destination-local;` |
| `fib` | Kernel FIB route-type lookup on source or destination address (`kernel` backend only) | `fib { lookup source-address; type [ local unicast ]; }` |
| `socket-transparent` | Packet belongs to an existing local transparent socket (`IP_TRANSPARENT`, `kernel` backend only) | `socket-transparent;` |

<!-- source: internal/component/firewall/config.go -- parseWhenBlock, parseNonAddressWhenBlock -->
<!-- source: internal/component/firewall/policy_group.go -- ResolveAddressLeaf, ResolvePortMatch, ResolveInterfaceMatch -->
<!-- source: test/parse/firewall-nft-accepts-basic.ci -- basic firewall config validation with chains, terms, policy groups, and port lists -->

`destination-local` matches a packet addressed to the router itself: its
destination is an address the kernel holds on one of the router's interfaces
when the packet is seen, so an address added later, such as one a DHCP client
learns, matches with no commit. A packet the router forwards to another host
does not match. A destination translation that carries it publishes a port of
the router without capturing transit traffic to the same port:

```ze
firewall {
    backend kernel;
    table publish {
        family ip;
        chain prerouting {
            type nat;
            hook prerouting;
            priority -100;
            policy accept;
            term publish-web {
                when {
                    protocol tcp;
                    destination-port 8080;
                    destination-local;
                }
                then {
                    dnat { to "192.168.10.5:80"; }
                }
            }
        }
    }
}
```

The `kernel` firewall backend lowers `destination-local` to `fib daddr type local`.
It is valid in tables of family `ip`, `ip6`, and dual-stack `inet`, and verify
refuses it in `arp`, `bridge`, and `netdev`. `destination-local` carries
`ze:backend "kernel"`, so `ze config validate`, commit, reload, daemon start,
and the VPP verifier all refuse it under `firewall backend vpp` because a VPP
ACL has no lookup of the router's own addresses. In `family inet`, `ze doctor`
and daemon startup check kernel support through the enrolled `firewall-fib-inet`
capability (`CONFIG_NFT_FIB_INET`, modules `nft_fib_ipv4`, `nft_fib_ipv6`, and
`nft_fib_inet`, diagnostic codes `doctor-firewall-fib-inet-unavailable` and
`doctor-firewall-fib-inet-unknown`).

For general kernel FIB route-type matching on either packet address, use
`when { fib { ... } }`:

```ze
firewall {
    backend kernel;
    table intercept {
        family inet;
        chain prerouting {
            type filter;
            hook prerouting;
            priority -150;
            policy accept;
            term skip-local-dst {
                when { destination-local; }
                then { accept; }
            }
            term allow-local-or-unicast-src {
                when {
                    fib {
                        lookup source-address;
                        type [ local unicast ];
                    }
                }
                then { accept; }
            }
            term allow-non-local-dst {
                when {
                    fib {
                        lookup destination-address;
                        type [ local broadcast multicast ];
                        invert true;
                    }
                }
                then { accept; }
            }
            term drop-v6-discard-src {
                when {
                    source-address 2001:db8::/32;
                    fib {
                        lookup source-address;
                        type [ blackhole unreachable prohibit ];
                    }
                }
                then { drop; }
            }
        }
    }
    table filter6 {
        family ip6;
        chain prerouting {
            type filter;
            hook prerouting;
            priority -150;
            policy accept;
            term drop-discard-src {
                when {
                    fib {
                        lookup source-address;
                        type [ blackhole unreachable prohibit ];
                    }
                }
                then { drop; }
            }
        }
    }
}
```

| Leaf | Values | Description |
|------|--------|-------------|
| `lookup` | `source-address`, `destination-address` (mandatory) | Packet address looked up in the kernel FIB (`fib saddr type` or `fib daddr type`) |
| `type` | `local`, `unicast`, `broadcast`, `multicast`, `anycast`, `blackhole`, `unreachable`, `prohibit` (min 1) | Kernel FIB route types to match (`RTN_*`) |
| `invert` | `true`, `false` (default `false`) | Negates the lookup (`!=`) to match addresses whose route type is none of the listed types |

Route-type family scope follows Linux kernel behavior under exact-or-reject:

- **`local`, `unicast`, `broadcast`, `multicast`, and `anycast`** work in `ip`,
  `ip6`, and dual-stack `inet` tables.
- **`blackhole`, `unreachable`, and `prohibit`** are IPv6-only on the `kernel`
  backend: they are accepted in `family ip6` tables and in IPv6-only terms of a
  `family inet` table (for example a term constrained by an IPv6 address,
  `icmpv6-type`, or `hop-limit` match). Verify refuses them on any IPv4-capable
  term (`family ip` or an unrestricted `family inet` term) because Linux IPv4
  `nft_fib` address-type lookup (`inet_dev_addr_type`) queries only
  `RT_TABLE_LOCAL` and never reports `blackhole`, `unreachable`, or `prohibit`.
  On IPv6, `unreachable` also matches addresses with no route.
- Like `destination-local`, `fib` is valid only in `ip`, `ip6`, and `inet`
  tables, carries `ze:backend "kernel"` (refused under `firewall backend vpp`),
  and triggers the `firewall-fib-inet` kernel capability check when used in a
  `family inet` table.
<!-- source: internal/component/firewall/yang/ze-firewall-conf.yang -- leaf destination-local, container fib -->
<!-- source: internal/component/firewall/config.go -- parseWhenBlock, parseFIBMatch -->
<!-- source: internal/component/firewall/validate.go -- validateMatch, validateFIBType, termIsIPv6Only -->
<!-- source: internal/plugins/firewall/nft/lower_linux.go -- lowerDestinationLocalMatch, lowerFIBTypeMatch -->
<!-- source: internal/plugins/firewall/nft/kernelcap_linux.go -- firewallKernelCapabilities, firewallFIBInetInUse, firewallFIBInetProbe -->
<!-- source: internal/plugins/firewall/vpp/verify.go -- verifyMatch -->

Literal source and destination prefixes must use the network address. For
example, `source-address 10.10.10.1/30` is refused because it matches the network
`10.10.10.0/30`. The error identifies the term and gives the fix,
`delete source-address 10.10.10.1/30, then set source-address 10.10.10.0/30`.
The same rule applies to IPv6. To match one host,
you may write `/32` or `/128`, or type the bare host address (`10.44.0.15` or
`2001:db8::1`); Ze stores and presents a bare host address as `/32` or `/128`.
Policy address-group references such as `source-address @trusted-hosts` resolve
from `policy { address-group ... }` and can stand alone or beside literal
prefixes.
<!-- source: internal/component/firewall/config.go -- parseAddressMatch -->
<!-- source: internal/component/firewall/policy_group.go -- ResolveAddressLeaf -->
<!-- source: internal/component/config/setparser.go -- NormalizeLeafNodeValue -->
<!-- source: test/parse/firewall-prefix-canonical-accepted.ci -- canonical prefixes, hosts, default routes, and policy group references accepted -->

Both leaves are leaf-lists, so one term can match several prefixes, hosts, and
`@address-group` references. A packet matches when its address falls in any
member:

```ze-security-term
term trusted {
    when { source-address [ @noc 82.219.212.0/24 192.168.1.0/24 10.0.0.1/32 ]; }
    then { accept; }
}
```

One member is written without brackets, `source-address 10.0.0.0/8;` or
`source-address @noc;`, as before. In the config editor,
`set ... when source-address 10.9.0.0/16` adds one member,
`delete ... when source-address 10.9.0.0/16` removes one, and `insert` places
one before or after another. Written lists hold at most 128 written entries
(group expansion does not count against the 128 written-member limit; each
expanded family holds up to 65,536 prefixes). Literal members keep their checks
and exact repair commands: verify refuses a literal with host bits set, a
literal that repeats or sits inside another literal, or literal IPv4 and IPv6
members written together (use a dual-family `policy address-group` to match
both families in one `inet` term). A lone `@group` lowers to a shared named
kernel set per usable family; a mixed list of groups and literals collapses
covered prefixes per family and lowers to a masked compare (one prefix) or an
anonymous constant interval set (several prefixes).
<!-- source: internal/component/firewall/address_list.go -- ParseAddressList, maxAddressPrefixes, splitTermFix -->
<!-- source: internal/component/firewall/policy_group.go -- ResolveAddressLeaf, LowerAddressLeafForFamily, CollapsePrefixes -->
<!-- source: internal/component/config/setparser.go -- NormalizeLeafListMember -->
<!-- source: internal/plugins/firewall/nft/lower_linux.go -- lowerAddrListMatch, addrListSetElements -->
<!-- source: test/parse/firewall-address-list-rejected.ci -- address leaf-list refusals and mixed literal + @group acceptance -->

`show firewall` and the web firewall page display an address or port list
joined with a comma and a space (`10.0.0.0/8, 192.0.2.1/32`).
<!-- source: internal/component/firewall/model.go -- DisplayListSeparator, DisplayPrefixList -->
<!-- source: internal/component/firewall/cmd/show.go -- formatPort -->
<!-- source: internal/component/web/page_firewall.go -- formatPortRanges -->

Offline validation, startup and configuration verify apply this check before
the firewall changes. A refused reload keeps the active configuration and rules.
<!-- source: internal/component/firewall/config.go -- parseAddressMatch -->
<!-- source: internal/component/firewall/engine.go -- VerifyConfig, parseConfigSections, runEngine -->

### Protocol names

`protocol` takes one of ten names. The set is the same everywhere a protocol is
matched: the firewall config, policy routes, DDoS mitigation terms and FlowSpec
routes learned from a peer all resolve against one table, so a name that commits
is a name every backend can program.

| Name | IANA number |
|------|-------------|
| `icmp` | 1 |
| `tcp` | 6 |
| `udp` | 17 |
| `gre` | 47 |
| `esp` | 50 |
| `ah` | 51 |
| `icmpv6` | 58 |
| `ospf` | 89 |
| `vrrp` | 112 |
| `sctp` | 132 |

On a host that runs IPsec, a rule on `esp` keeps deciding on the peer's bare
ESP. On a Child SA whose inbound state is UDP-encapsulated, Ze's ESP form fast
path adds a UDP header to a whole bare ESP datagram at tc ingress, which Linux
runs before every firewall hook, so a rewritten datagram would pass the rule as
UDP to port 4500. The fast path therefore rewrites only while no nftables rule
or chain policy on the input path (an `ingress`, `prerouting` or `input` base
chain) could drop the peer's ESP. A term that drops or rejects `protocol esp`
there, or a chain with `policy drop` that ESP reaches without an accept,
keeps the fast path off: bare ESP reaches the rule as ESP, and what the rule
lets through goes to the complete path, which is bounded to 5000 datagrams per
second and arrives on `ze-espform`. `show doctor` reports it as
`doctor-ipsec-esp-form-firewall`, naming the table, chain and term. To keep the
fast path, accept `protocol esp` in a term ahead of the one that could drop it.
Ze reads only the nftables ruleset, and learns of another program's commit only
after it lands, so other filters and other programs have limits of their own.
The known ones are rules loaded with iptables-legacy or with
ebtables-legacy, BPF programs attached to a netfilter hook, tc programs Ze did
not install, `ip rule` entries that select on `ipproto esp`, and commits from
other programs: [Both ESP wire forms](../ipsec/index.md#both-esp-wire-forms) lists each,
with its fix. That list holds the limits known today, not every kind of filter
a Linux host can run.

<!-- source: internal/component/ike/dataplane/espform_firewall_linux.go -- espFormFirewallBlocks, espFormBaseChains -->
<!-- source: internal/component/ike/dataplane/espform_fastpath_gate_linux.go -- publishFirewall -->
<!-- source: internal/component/ike/engine/doctor_esp_form_fast_path.go -- espFormFirewallBlocked -->
<!-- source: internal/component/ike/dataplane/espform_program_linux.go -- espFormFastPathIPv4 -->

A protocol outside this set is refused where it enters. The config editor
refuses it at commit; a FlowSpec route that names one is refused at translation,
counted, and logged with the protocol number and the route key. Ze does not
enforce a version of the rule with the protocol condition removed, because that
rule is wider than the one that was asked for.

<!-- source: internal/component/firewall/protocol.go -- ianaProtocolNumbers, ProtocolName -->

### ICMP Type Names

Symbolic names for `icmp-type`: `echo-reply`, `destination-unreachable`,
`source-quench`, `redirect`, `echo-request`, `router-advertisement`,
`router-solicitation`, `time-exceeded`, `parameter-problem`,
`timestamp-request`, `timestamp-reply`, `info-request`, `info-reply`,
`address-mask-request`, `address-mask-reply`. Numeric values (0-255)
are also accepted.

Symbolic names for `icmpv6-type`: `destination-unreachable`, `packet-too-big`,
`time-exceeded`, `parameter-problem`, `echo-request`, `echo-reply`,
`mld-listener-query`, `mld-listener-report`, `mld-listener-done`,
`nd-router-solicit`, `nd-router-advert`, `nd-neighbor-solicit`,
`nd-neighbor-advert`, `nd-redirect`, `mld2-listener-report`.
Numeric values (0-255) are also accepted.

### TCP Flags

`tcp-flags` matches TCP header flag bits from `fin`, `syn`, `rst`, `psh`, `ack`,
and `urg` in three forms:

- **`<flags>`** (for example `tcp-flags syn;` or `tcp-flags syn,ack;`): Ze sets
  the mask equal to the listed flags, so unlisted flags are ignored.
- **`<flags>/<mask>`** (for example `tcp-flags syn/syn,rst;`): Ze tests the bits
  in `<mask>` and matches when exactly the `<flags>` bits are set (all bits in
  `<flags>` must appear in `<mask>`).
- **`none/<mask>`** (for example `tcp-flags none/syn,rst;`): Ze matches TCP
  packets where none of the flags in `<mask>` are set (such as established ACK
  segments without SYN or RST).

Both the `kernel` backend and the `vpp` backend support all three forms (`leaf
tcp-flags` carries no `ze:backend` restriction). On the `kernel` backend, Ze
prepends a `meta l4proto tcp` guard before checking TCP flags, so terms without
`protocol tcp;` match TCP only. On the `vpp` backend, Ze lowers `tcp-flags` to
TCP ACL flag masks. The leaf is valid in `ip`, `ip6`, and `inet` tables, and
verify refuses it in `arp` tables. CLI text formatting (`show firewall ruleset`)
renders masked flag matches with named flags and masks (such as `tcp flags
syn/syn,rst` and `tcp flags none/syn,rst`), while the web UI renders hexadecimal
flag/mask summaries (such as `tcp flags 0x2/0x6` and `tcp flags 0x0/0x6`).
<!-- source: internal/component/firewall/yang/ze-firewall-conf.yang -- typedef tcp-flags, leaf tcp-flags -->
<!-- source: internal/component/firewall/config.go -- ParseTCPFlags, parseWhenBlock -->
<!-- source: internal/component/firewall/validate.go -- validateTCPFlags -->
<!-- source: internal/component/firewall/cmd/show.go -- formatTCPFlagsMatch -->
<!-- source: internal/component/web/page_firewall.go -- matchSummary -->
<!-- source: internal/plugins/firewall/nft/lower_linux.go -- lowerTCPFlagsMatch -->
<!-- source: internal/plugins/firewall/vpp/translate.go -- applyMatch -->

### The card of an interface

A rule names an interface of the configuration, and it acts on the card of that
interface, whatever Linux or VPP calls the card:

```ze
interface {
    ethernet uplink {
        mac { match a0:36:9f:12:34:56; }
    }
}
firewall {
    table filter {
        family inet;
        chain input {
            type filter; hook input; priority 0; policy accept;
            term no-telnet {
                when { input-interface uplink; protocol tcp; destination-port 23; }
                then { drop; }
            }
        }
    }
}
```

This holds for `input-interface`, `output-interface` and NAT, for the members of an
interface group and of a network instance, for the devices of a `flowtable`, for a VLAN
such as `uplink.100`, and for `firewall irr interface`. `show firewall group` prints
`uplink`, and so does `show firewall ruleset` for the members of an interface group. It
prints no interface for a rule. `show firewall trace` takes the name `uplink`.
`ze firewall show` reads the kernel, so it prints the name that Linux gives the card.

Ze finds the card each time that it loads the rules, at a start and at a commit. While it
runs, Ze also looks again when an interface comes or goes, at the end of each commit, and
every 5 seconds. When the card is another one, or has another name, Ze loads the rules
again by itself. So the rules act on a card that you plug in again within 5 seconds, with
no commit.

| Ze finds | The rules on `uplink` |
|---|---|
| The card | Act on it |
| No card with this MAC address | Stay in the ruleset and match no packet, also when Linux calls another card `uplink`. A flowtable and an interface group are without it |
| Two cards with this MAC address, or interfaces that cannot be read | Stay on the card that they had. After a start they have none, and match no packet. `ze show warnings` and the log have a warning with the code `doctor-firewall-interface-device` |

Two cards with the same MAC address are found while Ze runs too. The warning comes within
5 seconds after the second card, and goes when one of the two is gone.

A `flowtable` is also without a device that does not exist, such as a PPPoE client whose
session is down. Its connections take the ordinary path through the rules. Ze puts the
device into the flowtable within 5 seconds after the session is up.

What to expect when a card comes back or changes its name:

- Until Ze has loaded the rules, packets of the new card pass by the other rules of the
  table and by its policy.
- The counters of each table that names the interface start again. The other tables keep
  theirs. For a PPPoE client in a flowtable this happens once for each new session, and not
  when the session goes.
- When the kernel or VPP refuses the rules, the ones from before stay active, and they act
  on the card from before. `ze show warnings` then has `doctor-firewall-reapply` with the
  name of the interface, the cause and the fix. Ze tries again every 30 seconds, and the
  warning goes when a load succeeds. When no answer came, or when the rules were lost, the
  warning says so, and Ze loads them again also when the old card is back.

A commit that gives `uplink` another `mac match` can load the rules before the interface
changes. They are right within 1 second after the commit ends, also when the commit is
refused.
<!-- source: internal/component/firewall/binding.go -- bindTables, Table.OnDevices -->
<!-- source: internal/component/firewall/device_worker.go -- deviceWorker, refusedLoadProblem -->

### Interface Wildcard

A trailing `*` on an interface name produces a prefix match. For example,
`input-interface "ppp*"` matches any interface whose name starts with `ppp`
(ppp0, ppp1, ppp42, etc.), which is how the kernel names the sessions of Ze's
L2TP LNS. Without the `*`, the match is exact.

A PPPoE client is matched by its configured name. The session device of
`pppoe-client pppoe0` is the kernel device `pppoe0` on every session and every
reconnect, so `output-interface "pppoe0"` matches the WAN, as in a masquerade
rule. Do not write `ppp*` for the client: the kernel names `pppN` only the
subscriber sessions of an L2TP LNS or a PPPoE access concentrator, which have
no configured name. On such a box, `ppp*` matches the subscribers and never the
client.

The kernel compares a pattern with its own names, and not with those of your
configuration. So with the kernel backend a commit refuses a pattern that fits the
name of an interface with a `mac match` or an `os-name`, or the name of its VLAN,
such as `"up*"` beside `ethernet uplink { mac { match a0:36:9f:12:34:56; } }`. Put the
interface in a group and name the group:

```ze-security-term-set
set policy interface-group up-interfaces interface [ uplink ]
set firewall table filter chain input term no-telnet when input-interface @up-interfaces
```

A start does not refuse it. Ze loads every rule, and `ze show warnings` has
`doctor-firewall-interface-pattern` with the same commands. A later commit that leaves that
rule and its interfaces as they are goes through, and the warning stays until you correct the
rule. Correct it with `commit`, and not with `commit confirmed`: a configuration with such a
rule cannot come back yet when you do not confirm.
<!-- source: internal/component/firewall/validate_interface_pattern.go -- refuseSelectedPatterns, reportSelectedPatterns -->
<!-- source: internal/component/l2tp/ppp/kernel/devppp_linux.go -- DevPPPSetup -->
<!-- source: internal/plugins/firewall/nft/lower_linux.go -- lowerIfaceMatch -->

### Network Instances and Enslaved Interfaces

You filter traffic across `default` and named [network instances](../network-instances/index.md)
from the single top-level `firewall { }` block rather than per-instance firewall
sub-blocks:

- **Match by instance:** Use `input-network-instance <name>` (valid on `ingress`,
  `prerouting`, `input`, and `forward` hooks, and regular chains reachable only
  from those hooks) and `output-network-instance <name>` (valid on `forward`,
  `output`, `postrouting`, and `egress` hooks on `kernel`, or `output`,
  `postrouting`, and `egress` on `vpp`), naming `"default"` or any configured
  instance. Unknown instance names and wrong-direction hooks are refused at
  validate, commit, reload, and start.
- **Match enslaved member interfaces directly:** `input-interface` and
  `output-interface`—whether exact (`eth1`), trailing `*` wildcard (`"eth*"`), or
  `@interface-group`—work on both `default` interfaces and interfaces enslaved to
  a named instance. On Linux, Linux's VRF receive handler rewrites `iifname` to
  the VRF master before `input` and `forward` while preserving the enslaved
  member in `sdifname`. Ze lowers enslaved exact `input-interface` rules to
  positive `meta iifkind == "vrf"` + `meta sdifname` on post-L3MDEV hooks, and
  lowers wildcard and `@interface-group` rules to two mutually exclusive
  positive-guard rules (`meta iifname != { <VRF masters> }` + `iifname` and
  `meta iifkind == "vrf"` + `sdifname`, never `iifkind !=`) so kindless physical
  interfaces and `lo` continue to match with single-increment counters.
- **Automatic VRF conntrack isolation (`ze_vrf_conntrack`):** On Linux `kernel`,
  configuring any named `network instance` auto-loads `firewall` and installs
  `table inet ze_vrf_conntrack`, assigning `ct original zone set <table-id>` in
  `prerouting` and `output` raw (`-300`) while keeping reply tuples in zone `0`
  with an empty `inet` `postrouting` NAT chain (`105`). Requires
  `CONFIG_NF_CONNTRACK_ZONES` (checked by `firewall-conntrack-zones` /
  `doctor-firewall-conntrack-zones-*`).
- **Remaining default-only firewall placements:** `firewall table <t> flowtable
  <f> device`, `tproxy to-address`, and `firewall irr interface` bindings still
  refuse named-instance interfaces or addresses.

`show firewall trace` reports `input-network-instance` and
`output-network-instance` as `unevaluated` (`incomplete`), because offline packet
tracing evaluates rules without live interface membership.
<!-- source: internal/component/firewall/validate.go -- validateNetworkInstanceMatch -->
<!-- source: internal/component/firewall/conntrack_zones.go -- BuildVRFConntrackTables -->
<!-- source: internal/component/firewall/register_interface_use.go -- init -->
<!-- source: internal/component/firewall/plugins/irr/register_interface_use.go -- init -->
<!-- source: internal/plugins/firewall/nft/lower_linux.go -- lowerInputNetworkInstance, lowerOutputNetworkInstance, lowerInputInterfaceBranches, lowerSetCtZone -->
<!-- source: internal/plugins/firewall/nft/kernelcap_linux.go -- firewallConntrackZonesInUse -->

## Action Types (then block)

| Config key | Action | Example |
|------------|--------|---------|
| `accept` | Accept packet | `accept;` |
| `drop` | Drop packet | `drop;` |
| `reject` | Reject with ICMP | `reject { with icmp; code 3; }` |
| `jump` | Jump to a chain of the same table; the editor completes the table's chains and a commit naming another is refused | `jump helper;` |
| `goto` | Goto a chain of the same table, completed and checked like `jump` | `goto cleanup;` |
| `return` | Return from chain | `return;` |
| `snat` | Source NAT | `snat { to "10.0.0.1"; }` |
| `dnat` | Destination NAT | `dnat { to "10.1.1.1:8080"; }` |
| `masquerade` | Masquerade | `masquerade;` or `masquerade { port-range "1024-65535"; }` or `masquerade { random; }` |
| `redirect` | Redirect to port | `redirect { to 8080; }` |
| `tproxy` | Deliver TCP/UDP packet to a local `IP_TRANSPARENT` socket without rewriting headers (prerouting filter chains, `kernel` backend only) | `tproxy { to-port 12345; }` or `tproxy { to-address 127.0.0.1; to-port 12345; }` |
| `notrack` | Disable conntrack | `notrack;` |
| `flow-offload` | Send established flows through the kernel's software fast path. Ze does not request offload to the network card | `flow-offload { flowtable ft0; }` |
| `mark-set` | Set packet mark, outside [the marks Ze keeps](#marks-ze-keeps-for-itself) | `mark-set { value 0x10; }` |
| `connection-mark-set` | Set connmark | `connection-mark-set { value 0x20/0xff; }` |
| `dscp-set` | Set DSCP | `dscp-set 46;` |
| `tcp-mss` | Clamp TCP MSS to at most the value: a larger MSS is lowered, a smaller one is left alone, and only a SYN carries the option | `tcp-mss 1400;` |
| `tcp-mss-clamp-to-pmtu` | Clamp TCP MSS to the MTU of the packet's route less the fixed IP and TCP headers; never raises a smaller MSS. Forward, output and postrouting chains only, and not with `tcp-mss` in one term | `tcp-mss-clamp-to-pmtu;` |
| `counter` | Count packets/bytes | `counter;` |
| `log` | Log packet | `log { prefix "DROPPED"; }` |
| `limit-rate` | Rate limit | `limit-rate { rate 10/second; burst 5; }` |
| `add-to-group` | Learn packet source or destination address into a `dynamic` policy address group (filter chains, `kernel` backend only) | `add-to-group { group @recent; field source; }` |
| `exclude` | Skip NAT (Return) | `exclude;` |

### Marks Ze keeps for itself

A mark is a number on a packet that a later firewall rule or a
[routing rule](../policy-routing/index.md) can read. Ze uses two ranges of marks for its
own routing:

| Marks | Used by |
|-------|---------|
| `0x50000` to `0x5ffff` | policy routing |
| `0x5a000000` to `0x5a00ffff` | the MPLS bypass |

With `backend kernel`, a commit refuses a `mark-set` that can give a packet one
of these marks. The packet would otherwise follow a policy or a bypass that the
term does not name. The refusal holds in every chain, also when the config has
no policy route. The message names the table, the chain, the term and the range,
and gives a value to write instead.

A mask can lead into these ranges too, because a packet keeps the bits outside
the mask. `mark-set { value 0x10/0xff; }` turns the mark `0x50001` into
`0x50010`, so it is refused. `0x0/0xff`, which only clears low bits, is refused
for the same reason. There are two ways out:

| You want | Refused | Write |
|----------|---------|-------|
| Set the whole mark | `0x50001` | `0x10`, or any other mark outside both ranges |
| Set some bits | `0x10/0xff` | `0x20010/0x200ff`, or `0x10` with no mask |
| Clear some bits | `0x0/0xff` | `0x20000/0x200ff`, or `0x0` with no mask |

The value `0x20010/0x200ff` works because it also sets bit 17, and no mark of
Ze's has that bit. The bits 17, 19 to 24, 26, 29, 31 are free in this way. A rule
that matches `0x10/0xff` still finds the packet.

`connection-mark-set` takes any value, because it writes the mark of the
connection and not that of the packet. `backend vpp` does not support `mark-set`
([compatibility](#vpp-backend-compatibility-and-limits)).
<!-- source: internal/component/firewall/validate_mark.go -- refuseZeMarkSets -->
<!-- source: internal/core/iprule/marks.go -- ZeMarkRanges, ReservedMark, FreeMarkBits -->
<!-- test: internal/component/firewall/validate_mark_test.go TestMarkSetRefusedInZeRanges, TestMarkSetTextsNameZeRanges -->

### TCP MSS Clamping

`tcp-mss` sets the same fixed upper bound as in a [policy route](../policy-routing/index.md#actions-then-block).
`tcp-mss-clamp-to-pmtu` takes the
bound from the route instead: the kernel computes it for each packet as the
smaller of the MTU of the route the packet takes and the MTU of the route back
to its source, less the fixed headers (40 bytes for IPv4, 60 for IPv6, as
RFC 6691 asks). It is the nftables `tcp option maxseg size set rt mtu`, and
what VyOS writes for `adjust-mss clamp-mss-to-pmtu` on an interface.

The `lan-services` topology scenario proves `tcp-mss 1400` and
`masquerade` on a CPE converted from VyOS: a SYN offering 1460 arrives at the
server with 1400, one offering 1300 arrives unchanged, and the server sees the
CPE's WAN address as the source.
<!-- source: internal/le/interoplab/topology/check_lan.go -- checkLANServices, checkMasquerade -->

Both forms are clamps. An MSS already at or below the bound is left alone,
because the kernel skips a two-byte MSS write that would raise the value, and a
SYN without the option is not changed. A term carries one of the two, never
both.

The kernel computes the route MSS only at the forward, output and postrouting
hooks. Verify refuses the leaf in a chain of another hook, and in a regular
chain that a chain of another hook reaches through `jump` or `goto`, naming
the table, the chain, the term and the hook it found. The table family must be
`ip`, `ip6` or `inet`. The `vpp` backend refuses both actions.

A home CPE behind PPPoE clamps every SYN it forwards onto the PPPoE session in
a single dual-stack `family inet` chain. Both `tcp-mss-clamp-to-pmtu` and
`tcp-mss` clamp IPv4 and IPv6 TCP SYN packets in one `family inet` rule,
either matching `protocol tcp;` alone (since only a SYN carries the MSS option
and segments without it pass unchanged) or narrowing explicitly with masked
`tcp-flags` such as `tcp-flags syn/syn,rst;`. With the session MTU at 1492, a
SYN offering 1460 leaves with 1452 over IPv4 and 1432 over IPv6:

```ze
firewall {
    backend kernel;
    table cpe {
        family inet;
        chain forward {
            type filter;
            hook forward;
            priority 0;
            policy accept;
            term clamp {
                when {
                    output-interface "pppoe*";
                    protocol tcp;
                    tcp-flags syn/syn,rst;
                }
                then { tcp-mss-clamp-to-pmtu; }
            }
        }
    }
}
```

<!-- source: internal/component/firewall/validate.go -- validateClampTCPMSSToPMTU -->
<!-- source: internal/plugins/firewall/nft/lower_linux.go -- lowerClampTCPMSSToPMTU -->

### Transparent Proxy Interception (`tproxy` and `socket-transparent`)

Unlike `redirect`, which performs destination NAT and rewrites the packet's
destination address and port, `tproxy` hands a matched TCP or UDP packet to a
local `IP_TRANSPARENT` socket while leaving its IP and transport headers
unchanged. `socket-transparent` matches packets that already belong to an
established local transparent socket so returning or subsequent segments bypass
re-interception and still receive the policy-routing mark.

Both primitives are kernel-only (`ze:backend "kernel"`): `ze config validate`,
commit, reload, and `vpp.Verify` refuse them under `firewall backend vpp`. On
Linux, `ze doctor` and daemon start check kernel support through the enrolled
`firewall-tproxy` (`CONFIG_NFT_TPROXY`, `nf_tproxy_ipv4`, `nf_tproxy_ipv6`,
`nft_tproxy`) and `firewall-socket` (`CONFIG_NFT_SOCKET`, `nf_socket_ipv4`,
`nf_socket_ipv6`, `nft_socket`) capabilities.

Verify enforces the kernel's placement and match requirements before apply:

- **Table family:** `socket-transparent` and `tproxy` are valid in `ip`, `ip6`,
  and `inet` tables, and refused in `arp`, `bridge`, and `netdev`.
- **Chain placement:** `tproxy` is allowed only in a `type filter` base chain at
  `hook prerouting`, or in a regular chain reachable only from `prerouting`
  filter base chains. It is refused on `input`, `forward`, `output`, and
  `postrouting` hooks and on `type nat` or `type route` chains.
  `socket-transparent` is allowed only on `prerouting`, `input`, and `output`
  hooks (including regular chains reachable only from those hooks), and is
  refused on `forward`, `postrouting`, `ingress`, and `egress` hooks (matching
  Linux `nft_socket_validate`).
- **Protocol and NAT conflicts:** `tproxy` requires an explicit `protocol tcp`
  or `protocol udp` match in the same term and cannot be combined with `dnat`,
  `snat`, `masquerade`, or `redirect`.
- **Target port and address:** `to-port` is mandatory (`1..65535`). `to-address`
  is optional; when set, it must match `ip` or `ip6` table families, and in an
  `inet` table it narrows the term (and any dual-family `@address-group`
  reference in that term) to that single family. An address-less `tproxy` in an
  `inet` table lowers to one IPv4 rule and one IPv6 rule.

When a term includes `tproxy`, the kernel backend always emits expressions in
canonical order regardless of statement order in the `then` block:

1. Observability and rate actions (`counter`, `log`, `limit-rate`)
2. `tproxy`
3. Packet-marking and DSCP mutations (`mark-set`, `connection-mark-set`, `dscp-set`)
4. Terminal verdict (`accept`, `drop`, `jump`, `goto`, `return`)

Because `tproxy` runs before `mark-set`, a packet that finds no listening
`IP_TRANSPARENT` socket stops rule evaluation (`NFT_BREAK`) before the mark is
applied, preventing routing loops into the local policy-routing table.

```ze
firewall {
    backend kernel;
    table intercept {
        family inet;
        chain prerouting {
            type filter;
            hook prerouting;
            priority -150;
            policy accept;
            term existing {
                when {
                    protocol tcp;
                    socket-transparent;
                }
                then {
                    mark-set { value 0x1; }
                    accept;
                }
            }
            term redirect-http {
                when {
                    protocol tcp;
                    destination-port 80;
                }
                then {
                    tproxy { to-port 12345; }
                    mark-set { value 0x1; }
                    accept;
                }
            }
        }
    }
}
```

Pair the firewall table with a `routing { table ...; rule ...; }` configuration
that installs a local default route (`local { interface lo; }`) in a non-main
table and matches mark `0x1` with a standalone routing rule (see
[Policy Routing](../policy-routing/index.md) and the Linux kernel
[Transparent proxy support](https://docs.kernel.org/networking/tproxy.html)
documentation).

<!-- source: internal/component/firewall/config.go -- parseWhenBlock, parseTProxyAction -->
<!-- source: internal/component/firewall/validate.go -- validateMatch, validateSocketTransparent, validateTProxy -->
<!-- source: internal/component/firewall/policy_group.go -- TermFamilyConstraint -->
<!-- source: internal/plugins/firewall/nft/lower_linux.go -- lowerSocketTransparentMatch, lowerTProxy, orderTProxyActions -->
<!-- source: internal/plugins/firewall/nft/kernelcap_linux.go -- firewallKernelCapabilities -->
<!-- source: internal/plugins/firewall/vpp/verify.go -- verifyMatch, verifyAction -->

### NAT rule placement in nftables

`ze config validate` checks NAT placement before the kernel firewall backend installs the
rules. NAT base chains use family `ip`, `ip6` or `inet`, a priority greater
than `-200` so connection tracking runs first, and one of the hooks below.

| Action | Allowed hooks |
| ------ | ------------- |
| `snat` | `input`, `postrouting` |
| `masquerade` | `postrouting` |
| `dnat`, `redirect` | `prerouting`, `output` |

When a NAT term is in a regular chain, every base chain that reaches it by
`jump` or `goto` must have `type nat` and an allowed hook. A regular chain with
no entry path passes the hook and chain type checks. An `ip` or `ip6` table
requires a target address from that family. An `inet` table can use a target
from either family, and that rule translates only that family.

If a term fails validation, the error identifies its table, chain and term.
For a regular chain it names the offending base chain when an entry path
caused the refusal.
<!-- source: internal/component/firewall/validate_nft_nat.go -- validateNftNATBaseChain, validateNftNATPlacement, nftNATIncompatibleBase -->

### NAT Exclude

In a NAT chain, `exclude` emits a Return verdict so matched traffic skips
the NAT translation. This replaces the VyOS `nat destination rule N exclude`
pattern.

```ze
firewall {
    backend kernel;
    table nat-rules {
        family ip;
        chain prerouting {
            type nat;
            hook prerouting;
            priority -100;
            policy accept;
            term skip-local {
                when {
                    destination-address 10.0.0.0/8;
                }
                then {
                    exclude;
                }
            }
            term dnat-web {
                when {
                    destination-port 80;
                }
                then {
                    dnat { to "10.1.1.1"; }
                }
            }
        }
    }
}
```

### SNAT Address Ranges

A target may carry a port or a port range after a colon, from 1 to 65535. Ze refuses
`10.0.0.1:0` and `10.0.0.1:` when the configuration is validated or committed. Write
`10.0.0.1` to translate the address alone.
<!-- source: internal/component/firewall/config.go -- parseNATSpec, refuseNATPort -->

SNAT and DNAT accept address ranges for pool-based NAT:

```ze-security-snat
then {
    snat { to "10.0.0.1-10.0.0.10"; }
}
```

## Policy Groups and Generated Kernel Sets

Named address, port, and interface lists live once under `policy` instead of
being duplicated inside each firewall table. Firewall terms reference them by
`@name`, and the firewall builds the required table-local nftables sets
automatically:

```ze
policy {
    address-group trusted-nets {
        cidr [ 192.0.2.0/24 198.51.100.1 2001:db8:100::/48 ];
    }
    address-group standby { }
    address-group quarantine {
        cidr [ none ];
    }
    port-group web {
        port [ 80 443 8080-8090 ];
    }
    interface-group uplinks {
        interface [ eth0 eth1 ];
    }
}
firewall {
    backend kernel;
    table wan {
        family inet;
        chain input {
            type filter;
            hook input;
            priority 0;
            policy drop;
            term established {
                when {
                    connection-state established,related;
                }
                then {
                    accept;
                }
            }
            term loopback {
                when {
                    input-interface lo;
                }
                then {
                    accept;
                }
            }
            term icmpv4 {
                when {
                    protocol icmp;
                }
                then {
                    accept;
                }
            }
            term icmpv6 {
                when {
                    protocol icmpv6;
                }
                then {
                    accept;
                }
            }
            term management-ssh {
                when {
                    protocol tcp;
                    source-address @trusted-nets;
                    destination-port 22;
                }
                then {
                    accept;
                }
            }
            term allow-trusted {
                when {
                    input-interface @uplinks;
                    protocol tcp;
                    source-address @trusted-nets;
                    destination-port @web;
                }
                then {
                    accept;
                }
            }
            term drop-standby {
                when {
                    source-address [ @standby 10.0.0.0/8 ];
                }
                then {
                    drop;
                }
            }
            term drop-quarantine {
                when {
                    source-address @quarantine;
                }
                then {
                    drop;
                }
            }
        }
    }
}
```
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- list address-group, list port-group, list interface-group -->
<!-- source: internal/component/firewall/yang/ze-firewall-conf.yang -- grouping when-block, source-address, destination-address, source-port, destination-port, input-interface, output-interface -->
<!-- source: test/firewall/firewall-match-in-set-addr.ci -- policy address-group match lowered to nftables set lookup -->
<!-- source: test/firewall/firewall-match-in-set-port.ci -- policy port-group match lowered to inet_service set lookup -->
<!-- source: test/firewall/firewall-set-interval-cidr.ci -- IPv4 and IPv6 CIDR prefixes and bare hosts lowered to interval sets -->
<!-- source: test/firewall/firewall-vyos-feedback.ci -- bare host normalization, overlapping group warning, interface-group lookup, and IPv6 hop-limit -->

### Generated set names, flags, and dual-family twins

When a term references a lone `@group`, the firewall builds one shared named
set in that table per usable family and reuses it across terms in the same
table. The firewall selects the kernel set type and flags itself — `flags
interval` for address sets and for port sets that contain at least one range,
and no `timeout`, `dynamic`, or `constant` flag:

| Policy group kind | Kernel set name | nftables type and flags |
|---|---|---|
| `policy address-group <name>` (IPv4) | `pg4_<name>` | `ipv4_addr`, `flags interval` |
| `policy address-group <name>` (IPv6) | `pg6_<name>` | `ipv6_addr`, `flags interval` |
| `policy port-group <name>` | `pgp_<name>` | `inet_service`, `flags interval` when any entry is a range |
| `policy interface-group <name>` | `pgi_<name>` | `ifname` (exact interface names, no `*` wildcard) |
| Any group whose prefixed name exceeds 255 bytes | `pgh_<sha256-hex>` | Same type and flags; collisions between distinct origins are refused at verify |
| Present address leaf resolving to nobody (`none`, `@quarantine`, or empty complement) | `pg4__empty`, `pg6__empty` | Empty `ipv4_addr`/`ipv6_addr` interval set; always evaluates false while preserving rule position and counters |

In an `inet` table, a term whose address match resolves to both IPv4 and IPv6
emits two adjacent rules in order: `<term>` for IPv4 and `<term>_v6` for IPv6,
each keeping the term's non-address matches, actions, and counters. A term
whose table family (`ip` or `ip6`), single-family match (`icmp-type`, `dscp`,
`icmpv6-type`, `hop-limit`), single-family NAT target (`snat`/`dnat`), or
single-family peer address predicate narrows the term to one family narrows a
dual-family group to that family, and refuses any nonempty single-family group
that has zero members in that family — even beside usable literals or another
compatible group. Two address leaves whose surviving families do not intersect
are refused naming both leaves.
<!-- source: internal/component/firewall/policy_group.go -- GroupSetName, EmptyAddressSet, BuildAddressGroupSet, BuildPortGroupSet, BuildInterfaceGroupSet, ResolveTermAddressFamilies, LowerAddressLeafForFamily -->
<!-- source: internal/component/firewall/config.go -- parseTermForTableWithDatasets -->
<!-- source: internal/plugins/firewall/nft/lower_linux.go -- lowerSet, lowerAddressIntervalElements, portRangeSetElements -->

### Empty placeholders, explicit `none`, and mixed lists

- **Standby empty groups:** A defined empty `policy address-group standby { }`
  may stand beside other members (such as `[ @standby 10.0.0.0/8 ]`). It
  contributes zero prefixes until an operator adds members to `standby`, at
  which point committing the group alone updates the firewall without editing
  the term. Referencing an empty group alone is refused at commit.
- **Explicit `none`:** Writing `source-address [ none ]` or referencing a group
  whose `cidr` holds `none` (such as `@quarantine`) is accepted even on a `drop`
  or `reject` term. The firewall lowers it to a lookup against `pg4__empty` (and
  `pg6__empty` in `inet`), which matches no packet and keeps the term's place
  and counters. Beside real members, a group holding `none` contributes zero
  prefixes.
- **Overlapping prefixes:** Overlapping prefixes or host addresses inside a
  `policy address-group` (for example `10.0.0.0/8` and `10.0.0.0/16`) are
  accepted in configuration. The `kernel` backend coalesces overlapping ranges
  into sorted, non-overlapping half-open intervals in nftables so the kernel
  matches their union, and `ze doctor` reports one deduplicated warning per
  `(group, wider, narrower)` under `firewall-set-overlap`
  (`doctor-firewall-set-overlap`) — even when several firewall tables reference
  the same group — with the fix `delete policy address-group <name> cidr
  <narrower>` (or replacement CIDRs when ranges partially overlap). Adjacent
  non-overlapping prefixes produce no warning. Overlapping literal members
  written directly on a term remain refused at commit by `ParseAddressList`.
- **Commit-only semantics:** Firewall term leaves accept only static policy
  groups whose members are present in the commit (`cidr`, `port`, `interface`).
  Unused valid group definitions (including `policy mark-group` and `policy
  mac-group`, which no firewall match reads yet) create no kernel sets.
<!-- source: internal/component/firewall/doctor_overlap.go -- checkOverlappingIntervalSets, diagnoseOverlappingIntervalSetsWithExtras, formatPolicyGroupOverlapDiagnostic -->
<!-- source: internal/component/firewall/model.go -- Set.Validate, Set.OverlappingIntervals, validateFlags, validateElements, validateCIDRElement -->

If a startup configuration file holds an invalid firewall rule or references an
unknown policy group, `ze start` refuses to start and exits 1, naming the leaf,
the fault, and the fix: the firewall is an essential service, and a router that
came up without it would be unfiltered. `ze config validate` refuses the same
file with the same fix, and `ze doctor` reports it under
`config-plugin-verify`. A reload with an invalid change is refused as a whole so
active rules stay in force.
<!-- source: internal/component/firewall/engine.go -- configureAtStart, VerifyConfig -->
<!-- source: test/firewall/firewall-set-flags-validate.ci -- invalid firewall config and unknown policy group stop boot and validate with exit 1 -->
<!-- source: test/parse/firewall-address-group-term.ci -- firewall term referencing policy address-group validates -->
<!-- source: test/parse/firewall-set-list-removed.ci -- removed firewall table set list refused by schema -->
<!-- source: test/parse/firewall-address-group-empty-alone.ci -- empty policy address-group alone refused on accept and drop terms -->
<!-- source: test/parse/firewall-address-group-none.ci -- explicit none and none address-group accepted on firewall terms -->
<!-- source: test/firewall/address-group-sets.ci -- firewall policy address-group, port-group, empty set, and twin rule lowering in kernel -->
<!-- source: test/reload/firewall-address-group-edit.ci -- policy-only group edit reloads firewall kernel sets without editing terms -->
<!-- source: test/reload/group-definition-start.ci -- startup and forked delivery behavior for bad policy group definitions -->

### Converting from `firewall table <t> set <name>`

Operator-declared sets inside `firewall table <t> set <name>` are removed and
refused as an unknown node at validation and startup. Move each set definition
under `policy` by type and keep the `@<name>` reference on the firewall term:

| Former `firewall table <t> set <name>` type | Replacement under `policy` | Notes |
|---|---|---|
| `type ipv4` or `type ipv6` (with or without `flags-interval`) | `policy address-group <name> { cidr [ ... ]; }` | IPv4 and IPv6 prefixes and bare hosts may share one group; the firewall sets `flags interval` automatically. Keep prefixes canonical (no host bits). |
| `type inet-service` | `policy port-group <name> { port [ ... ]; }` | Accepts single ports (`80`) and inclusive ranges (`8080-8090`), one per entry; the firewall sets `flags interval` when any range is present. |
| `type ifname` | `policy interface-group <name> { interface [ ... ]; }` | Exact interface names of the configuration (1-15 bytes, no `*` wildcard). |
| `type mark` | `policy mark-group <name> { mark [ ... ]; }` | Unsigned 32-bit decimal or `0x` hex marks without masks (definition only; no firewall match reads it yet). |
| `type ether` | `policy mac-group <name> { mac [ ... ]; }` | Six colon-separated hex octets (definition only; no firewall match reads it yet). |

If two firewall tables previously declared sets with the same name and equal
members of the same kind, merge them into one policy group. If their members
differed, give each distinct policy group its own name and update the `@name`
references per table.

**Why per-entry `timeout` is not converted:** Static policy groups hold values
without per-entry expiry. Under Ze's whole-table reconcile model, a static
element `timeout` previously restarted on every firewall apply and never
provided durable expiry. Converting a timed set element silently into a
permanent static member would change a temporary block or allow into a
permanent rule, so timed `firewall table ... set ... element ... timeout`
blocks are refused rather than silently converted. The kernel-facing `Set`
model retains flag and timeout support for internal producers and future
dynamic sets.
<!-- source: internal/component/firewall/config.go -- parseTableWithDatasets -->
<!-- source: internal/component/firewall/model.go -- Set, SetFlags, SetElement -->
<!-- source: test/firewall/firewall-set-element-timeout.ci -- kernel-model set element timeout readback preserved via fixture -->

## Control-plane protection (CoPP)

<!-- source: internal/plugins/copp/translate.go -- translatePolicy -->
<!-- source: internal/plugins/copp/yang/ze-copp-conf.yang -- control-plane-protection bgp -->

`control-plane-protection bgp` builds its own table, `inet ze_copp`, beside
the firewall component's tables. It is an access list on TCP to the protected
ports (179 unless `protected-port` says otherwise), as RFC 7454 Section 4
recommends:

- an established or related connection is accepted;
- a connection from a `trusted-source` prefix or `@<address-group>` is accepted;
- a connection from a configured BGP neighbor is accepted: the `remote ip` of
  each static peer and the `range` of each dynamic group (including any
  `@<address-group>` in `range`), read from the `bgp` and `policy`
  configurations, so adding or removing a peer or editing a referenced group
  updates the list on reload;
- TCP to a protected port from any other source is counted and dropped.

```ze
set policy address-group noc cidr 198.51.100.0/24
set control-plane-protection bgp rate 100/second
set control-plane-protection bgp trusted-source @noc
set control-plane-protection bgp trusted-source 203.0.113.10/32
```

`trusted-source` uses the shared `policy:address-member` type. The `copp`
plugin declares `policy`, `bgp`, and `network/instance/*/bgp` in `ConfigReads`,
so policy edits and BGP peer changes in both the default instance and named
[network instances](../network-instances/index.md#bgp-in-a-network-instance) update
`ze_copp` on reload. For named instances, `ze_copp` emits per-VRF neighbor sets
and input terms matching `iifname <vrf>` followed by a VRF unknown-source drop
ahead of the default-instance neighbor terms, so a spoofed source on one VRF
cannot ride another VRF's or the default instance's neighbor list. All instances
share one configured `rate` budget.
Identical resolved prefixes (including complemented prefixes from `invert yes`)
are deduplicated into unique `trusted-<prefix>` terms. Bare host addresses
normalize to `/32` or `/128`. Literal prefixes with host bits set (such as
`198.51.100.7/24`), unknown or live-source groups, and lists holding only empty
placeholder groups are refused with an exact repair command. Explicit `none`, a
group holding `cidr [ none ]`, or an inverted group covering its whole
represented family (`Resolution.EmptyComplements`) adds no trusted terms while
keeping independent BGP neighbor rules intact. At startup, an invalid
`control-plane-protection` block is excluded as its own service block under
`doctor-service-not-started`.
<!-- source: internal/plugins/copp/register.go -- init, verifyCoppConfig -->
<!-- source: internal/plugins/copp/config.go -- parseCoppSections, parseTrustedSources, parseNeighborSources -->
<!-- source: internal/plugins/copp/translate.go -- translatePolicy -->

`rate` is optional and limits new connections from the neighbors only.
`over-limit-policy` defaults to `drop`. Set `accept` to observe a new rate
before you enforce it. Neither setting admits an unknown source. Without the
`control-plane-protection bgp` container Ze builds no access list. The chain
policy stays `accept`, so SSH, ICMP and every port the table does not name stay
reachable. `ze doctor` names any part of `ze_copp` the kernel does not hold.
When the kernel refuses a changed policy, or the deletion of one, the commit
fails and the running access list stays active.
The `copp` plugin runs inside the daemon only, because it writes to the daemon's
firewall table registry: a commit refuses `process separate;` for it.
Design: [CoPP for BGP](https://github.com/ze-software/ze/blob/main/docs/architecture/traffic/cp-survival-2-copp-port179.md).

Changed from earlier builds, for a configuration you carry forward:

| Before | Now |
|--------|-----|
| `rate` was mandatory | `rate` is optional; without it the table is the access list alone |
| `over-limit-policy` defaulted to `accept`, which counted and admitted | it defaults to `drop`; write `accept` to keep the old behavior |
| a trusted term's name carried the prefix as written, `trusted-192.0.2.0/24` | it is `trusted-192.0.2.0-24`: `/` and `:` are written `-`, because the firewall's name check refuses both |
| any source could open a connection to a protected port | only a configured neighbor or a `trusted-source` can |
<!-- source: internal/plugins/copp/config.go -- parseRateLimit -->
<!-- source: internal/plugins/copp/translate.go -- trustedTermName -->


## Global Options

The `global-options` container provides keyword toggles for common network
security defaults. Each keyword maps to a kernel sysctl. At
config apply time, the firewall component emits these as sysctl defaults via
EventBus. Explicit `sysctl { setting { ... } }` entries always override
global-options (three-layer priority: config > transient > default). A commit
that keeps an option leaves its value in the kernel. When you remove an option,
the kernel gets back the value from before Ze.

<!-- source: internal/component/firewall/config.go -- ExtractGlobalOptions, globalOptionDefs -->
<!-- source: internal/component/firewall/engine.go -- emitGlobalOptionsSysctlDefaults -->

```ze
firewall {
    backend kernel;
    global-options {
        all-ping enable;
        syn-cookies enable;
        source-validation strict;
        log-martians enable;
    }
}
```

| Keyword | Sysctl | enable | disable |
|---------|--------|--------|---------|
| `all-ping` | `net.ipv4.icmp_echo_ignore_all` | 0 (allow) | 1 (ignore) |
| `broadcast-ping` | `net.ipv4.icmp_echo_ignore_broadcasts` | 0 (allow) | 1 (ignore) |
| `syn-cookies` | `net.ipv4.tcp_syncookies` | 1 | 0 |
| `receive-redirects` | `net.ipv4.conf.all.accept_redirects` | 1 | 0 |
| `send-redirects` | `net.ipv4.conf.all.send_redirects` | 1 | 0 |
| `source-validation` | `net.ipv4.conf.all.rp_filter` | disable=0, strict=1, loose=2 | - |
| `log-martians` | `net.ipv4.conf.all.log_martians` | 1 | 0 |
| `ipv6-receive-redirects` | `net.ipv6.conf.all.accept_redirects` | 1 | 0 |
| `ipv6-src-route` | `net.ipv6.conf.all.accept_source_route` | 1 | 0 |

Note: `all-ping` and `broadcast-ping` have inverted semantics because the
underlying sysctl controls "ignore" behavior.

On a router that is the last router of an MPLS label path,
`source-validation strict` drops the IPv4 packets that arrive with a label.
`ze doctor` reports it, and [MPLS](../mpls/index.md) says how to keep strict filtering
on the other interfaces.

## IRR Prefix-List Filtering

<!-- source: internal/component/firewall/plugins/irr/irr.go -- firewall-irr plugin entry point -->

Firewall rules can match traffic by ASN or AS-SET using IRR-resolved prefix
lists. The `firewall-irr` plugin fetches nothing. The `irr` plugin fetches,
schedules and stores every list a consumer enforces, under the settings of
`system irr` (`docs/guide/irr-filtering.md`); `firewall-irr` tells it which
lists the firewall rules name, reads what it stored, and populates nftables
interval sets. `firewall-irr` runs inside the daemon only, because its sets join
the tables the daemon holds: a commit refuses `process separate;` for it. BGP
and the firewall naming the same AS-SET share one stored
copy, and the stored copy survives a restart: the firewall programs it at start
without asking the IRR server again.

### Operator Workflow

1. Fetch prefix data: `update irr asn 13335`
2. Inspect what is stored: `show irr`, and what the firewall enforces: `show firewall irr`
3. Commit a term whose when-block names the ASN. A bare ASN needs both
   `system irr` and `system peeringdb`, because Ze has no built-in server for
   either. Commit that `system` block before step 1, so the fetch has servers to
   ask:

```ze
system {
    irr {
        server whois.radb.net;
        source-address auto;
    }
    peeringdb {
        url https://www.peeringdb.com;
        source-address auto;
    }
}
firewall {
    backend kernel;
    table wan {
        family inet;
        chain input {
            type filter;
            hook input;
            priority 0;
            policy drop;
            term established {
                when {
                    connection-state established,related;
                }
                then {
                    accept;
                }
            }
            term loopback {
                when {
                    input-interface lo;
                }
                then {
                    accept;
                }
            }
            term icmpv4 {
                when {
                    protocol icmp;
                }
                then {
                    accept;
                }
            }
            term icmpv6 {
                when {
                    protocol icmpv6;
                }
                then {
                    accept;
                }
            }
            term management-ssh {
                when {
                    protocol tcp;
                    source-address 192.0.2.0/24;
                    destination-port 22;
                }
                then {
                    accept;
                }
            }
            term from-cloudflare {
                when {
                    source-asn 13335;
                }
                then {
                    accept;
                }
            }
        }
    }
}
```

4. Fetch every referenced list again now: `update irr all`

Fetch the data first. The commit is refused while the ASN or AS-SET has
nothing stored, and the refusal names the reference and the command that
fetches it. A commit sends no IRR query itself. A term reaches the kernel as two rules, one for the IPv4 prefixes and one
for the IPv6 prefixes, so the table family must be `inet`.

The prefix sets belong to the `firewall-irr` plugin, not to the table that names
them. The two arrive at different times, and that one table waits: while a rule
names a set no owner has registered, the table holding it is not programmed and
the daemon logs `table held back`. Every other table is programmed as usual. The
plugin registers the sets moments later and the table lands.

**Until the set arrives, that table filters nothing.** The whole table is
absent, its `policy drop` included, so the traffic it would drop is accepted
unless another table drops it. This happens at every daemon start until the
plugin registers its sets, and it lasts for as long as a list has no stored
data. To keep a floor under it, put a second input chain with `policy drop` and
the terms your router always needs in a table that names no ASN, AS-SET or
sourced group. Each table decides separately and a drop in either one is final,
so traffic that only the prefix list accepts must also be accepted by the
second table.

That line staying in the log means the prefixes never arrived. `show firewall
irr` says which reference is `missing`, and `update irr asn <N>` or `update irr
as-set <name>` fetches and stores it; the firewall programs the table on the
`irr` plugin's notice. On a fresh install the `irr` plugin fetches every
referenced list at its first start, and refreshes each one every
`system irr refresh-interval` seconds (3600 by default, 0 for manual only).

### Config Leaves

| Leaf | Type | Description |
|------|------|-------------|
| `source-asn` | uint32 (1-4294967294) | Match source address against IRR-resolved prefixes for this ASN |
| `source-as-set` | string | Match source address against IRR-resolved prefixes for this AS-SET |
| `destination-asn` | uint32 (1-4294967294) | Match destination address against IRR-resolved prefixes for this ASN |
| `destination-as-set` | string | Match destination address against IRR-resolved prefixes for this AS-SET |

### IRR Settings

The IRR server, the source address and the refresh period are the `irr`
plugin's, set once for BGP and the firewall (Ze carries no built-in whois or
PeeringDB default; tab completion offers `whois.radb.net`, `rr.ntt.net`, and
`rr.arin.net` for `server` and `https://www.peeringdb.com` for PeeringDB `url`):

```ze
system {
    irr {
        server whois.radb.net;
        source-address auto;
        refresh-interval 3600;  # 0 = manual only, 60-86400 = seconds
    }
}
```

The PeeringDB endpoint asked for a bare ASN is `system peeringdb url` together
with `system peeringdb source-address`.
`firewall irr` holds only the interface bindings; it has no server, URL or
interval of its own.

A commit is refused when a referenced ASN or AS-SET has nothing stored, or a
stored list holding no prefixes, with an error naming the reference and the
command to run:

```
firewall irr: nothing is stored for as-set AS-CUSTOMER-A
fix: update irr as-set AS-CUSTOMER-A
```

A daemon start reads its configuration without that check, because a commit is
what runs it. The firewall then programs what is stored, and a reference with
nothing stored is held back until the `irr` plugin stores its list.

A refresh that fails, or that succeeds without returning prefixes, keeps the
stored list in force: an empty answer never replaces a stored prefix list,
because a filter built from an empty list drops everything the operator wrote it
to accept. The `irr` plugin counts each fetch under
`ze_irr_refresh_outcomes_total`, and a fetch that panics costs that fetch, not
the plugin, and counts under its `panic` label.

One firewall set holds 500000 prefixes, and each family has that bound of its
own. A reference whose IPv4 or IPv6 list is longer is refused: the commit fails,
the apply fails, and the sets already programmed stay in force. Ze does not
program a part of the list, because a set that holds part of it drops traffic an
`accept` rule was written to pass, and passes traffic a `drop` rule was written
to block. Narrow the reference, or clear it.

`show firewall irr` reports each reference as `ok`, `stale`, `oversized`,
`unreadable` or `missing`, with the stored copy's `as-set`, `server`,
`generation`, counts, `data-age-seconds`, and `stale-since` for a stale one.
`ze doctor` reports the same conditions:

- `doctor-firewall-irr-stale-data`: a reference is enforcing prefixes the IRR
  has stopped confirming.
- `doctor-firewall-irr-no-data`: nothing is stored for a reference, or a list
  with no prefixes, so it filters nothing.
- `doctor-firewall-irr-oversized-data`: a reference is longer than a firewall
  set holds, so the rules naming it are not programmed.
- `doctor-firewall-irr-stored-copy-unreadable`, `-stored-copy-behind`,
  `-interest-unsaved` and `-not-programmed`: what the running plugin could not
  read, apply or save.

Run `ze show diagnostic <code>` for the full description. `ze_irr_data_age_seconds`
is the age of the oldest stored data.

Prefixes are removed only on purpose: `clear irr asn <N>` and `clear irr as-set
<name>` remove the stored copy, and the firewall drops the list on the notice.
Use them when an AS-SET is deregistered upstream.

<!-- source: internal/component/firewall/plugins/irr/stored.go -- storeReader -->
<!-- source: internal/component/firewall/plugins/irr/doctor.go -- checkIRRDataFreshness, answerDoctorCheck -->

### Per-Interface Source Validation

<!-- source: internal/component/firewall/plugins/irr/sets.go -- buildIfaceTables -->

Bind an AS-SET to a customer-facing interface. Packets arriving on that
interface with source addresses not in the AS-SET's IRR-resolved prefixes
are dropped (ingress source validation, BCP 38). The lists come from the server
under `system irr`, which needs `server` and `source-address`:

```ze
system {
    irr {
        server whois.radb.net;
        source-address auto;
    }
}
firewall {
    irr {
        interface eth1 {
            source-as-set AS-CUSTOMER-A;
        }
        interface eth2 {
            source-as-set AS-CUSTOMER-B;
        }
    }
}
```

The plugin generates a `ze_irr_iface` table with a prerouting base chain.
For each bound interface, accept terms match `input-interface` + `source-address
in set` for both IPv4 and IPv6, followed by a drop term for that interface.
Unconfigured interfaces pass through unfiltered (chain policy accept).

A binding whose AS-SET has no prefixes produces no terms at all, not a lone drop
term. A lone drop term would drop every packet arriving on the interface while
the apply reported success, so one unhelpful answer from an IRR server would take
a customer-facing port down. The plugin logs the skipped binding, and config
commit rejects the binding before it gets that far.

The same reasoning covers one family. A refresh that returns IPv4 prefixes and
nothing for IPv6 keeps the last known good IPv6 list, so the IPv6 accept term
stays and the drop term does not become the only rule for that family.

Same fail-closed semantics apply: config commit rejects if any bound AS-SET
has no cached prefix data. Removing an interface binding removes its filter
on the next apply.

## Sourced Address Groups (URL, DNS, and Country)

<!-- source: internal/plugins/addressgroup/owner.go -- owner, run, refreshDNSUnit, refreshRIRRegistry, rebuildCountryGroup -->
<!-- source: internal/plugins/addressgroup/fetch.go -- fetchURL -->
<!-- source: internal/plugins/addressgroup/iso3166.go -- validateCountryCodes, validateRIRImportFilename -->
<!-- source: internal/plugins/addressgroup/rir_parse.go -- parseRIRDelegatedFile, ipv4RangeToPrefixes, parseCompanionMD5 -->
<!-- source: internal/plugins/addressgroup/rir_fetch.go -- fetchRIRSource, fetchRIRHTTP, fetchRIRLocal, readRootRegularFile -->
<!-- source: internal/plugins/addressgroup/rir_store.go -- rirStore, storeFile, reconcileRegistry, gcRegistryChunks, gcUnusedAll -->
<!-- source: internal/component/firewall/sourced_reader.go -- verifyCandidate, onNotice -->
<!-- source: internal/component/firewall/sourced_group.go -- lowerSourcedAddressLeaf, resolveSourcedAddressList -->

A `policy address-group` can load members from a remote prefix list (`url`),
from DNS names (`dns`), or from Regional Internet Registry (RIR) statistics
(`country`). The `address-group` plugin downloads URL lists on a configurable
interval and resolves DNS names through the daemon's shared resolver on each
answer's TTL. It also fetches the five RIR delegated-extended files (AFRINIC,
APNIC, ARIN, LACNIC, and RIPE NCC). It stores validated raw datasets in Ze's
managed store and notifies the firewall on `address-group:dataset-stored`.
Firewall terms reference sourced groups as `@<name>` on `source-address` and
`destination-address`. The firewall follows each refresh automatically with no
config commit.

Each group carries at most one member source (`cidr`, `url`, `dns`, or
`country`). To combine two sources or combine a feed with static prefixes,
define separate groups and list them together (for example
`source-address [ @drop-list 192.0.2.0/24 ]`). An optional `invert yes` on the
group complements each represented family at the interval level in nftables. An
empty or unavailable source never produces a universal match.

### Security Considerations

- **Trust boundary:** A permit rule keyed on a `url`, `dns`, or `country`
  address group trusts the upstream feed that supplies it. For `https://` URLs
  and remote RIR feeds, Ze verifies the TLS certificate chain and hostname
  against the system trust store. It disables HTTP redirects and environment
  proxies, and it resolves non-IP hostnames exclusively through the hub DNS
  resolver (never `/etc/resolv.conf`). Ze enforces a 64 MiB decompressed body
  cap and refuses any list over 500,000 raw prefixes per family whole rather
  than truncating it. For local RIR `file` imports, Ze opens one clean filename
  under `<config-dir>/rir-import/` through `os.Root` with `O_NOFOLLOW` and
  requires a regular file. For DNS, Ze caps each name at 64 addresses per family
  and honors the hub resolver's DNSSEC setting (`DO` bit toward an upstream
  validating resolver).
- **Registration country is not physical geolocation:** RIR delegated-extended
  files record the country of the organization that registered an address block.
  They do not establish the physical location of a device or user sending a
  packet. Do not read a `country` group as physical geolocation.
- **Hold-back blast radius:** On a cold start or after `clear policy
  address-group <name>`, any firewall table referencing an unpopulated sourced
  group is held back whole until the group has a stored dataset (matching
  `dropTablesMissingAProvidedSet`). Every other table in the configuration is
  programmed normally, and the held-back table is reported with a WARN log,
  report-bus warning, and `ze doctor` finding (`doctor-firewall-sourced-group-pending`).
  Because holding back a table withholds every other rule in that same table
  until the feed lands, its `policy drop` included, traffic is unfiltered by
  that table until then. Place the baseline `policy drop` and the management
  rules in a separate firewall table from sourced-group rules.

### Operator Workflow

1. Define the sourced groups under `policy` and commit them (or let the initial
   fetch complete). A `country` group needs a source for all five registries
   under `system rir delegation-source`. Each one is a `url` with its
   `source-address`, or a local `file`. This example reads the RIPE NCC file
   from a mirror and the ARIN file from local storage:

```ze
system {
    address-group {
        refresh-interval 3600;
        country-refresh-interval 86400;
        retry-interval 60;
    }
    rir {
        delegation-source ripencc {
            url "https://mirror.example.net/delegated-ripencc-extended-latest";
            source-address auto;
            verify-md5 true;
        }
        delegation-source arin {
            file "delegated-arin-extended-latest";
            verify-md5 false;
        }
        delegation-source afrinic {
            url https://ftp.afrinic.net/pub/stats/afrinic/delegated-afrinic-extended-latest;
            source-address auto;
        }
        delegation-source apnic {
            url https://ftp.apnic.net/pub/stats/apnic/delegated-apnic-extended-latest;
            source-address auto;
        }
        delegation-source lacnic {
            url https://ftp.lacnic.net/pub/stats/lacnic/delegated-lacnic-extended-latest;
            source-address auto;
        }
    }
}
policy {
    address-group drop-list {
        url https://lists.example.net/drop.txt;
        source-address auto;
        refresh-interval 1800;
        retry-interval 60;
    }
    address-group cdn {
        dns [ api.example.com cdn.example.com ];
        ttl-floor 300;
    }
    address-group home {
        country [ NL BE ];
    }
    address-group abroad {
        country [ US ];
    }
    address-group outside-home {
        country [ NL ];
        invert yes;
    }
}
```

2. Fetch or resolve immediately (optional if the first scheduled run has
   already completed) and inspect what is stored:
   - `update policy address-group drop-list`
   - `show policy address-group drop-list`
   - `update policy address-group cdn`
   - `show policy address-group cdn`
   - `update policy address-group home`
   - `show policy address-group home`
3. Commit firewall terms referencing the groups with `@<name>`. Naming one
   group on `source-address` and another on `destination-address` creates two
   distinct sets and requires a packet to match both:

```ze-security-groups
firewall {
    backend kernel;
    table wan {
        family inet;
        chain input {
            type filter;
            hook input;
            priority 0;
            policy drop;
            term established {
                when {
                    connection-state established,related;
                }
                then {
                    accept;
                }
            }
            term loopback {
                when {
                    input-interface lo;
                }
                then {
                    accept;
                }
            }
            term icmpv4 {
                when {
                    protocol icmp;
                }
                then {
                    accept;
                }
            }
            term icmpv6 {
                when {
                    protocol icmpv6;
                }
                then {
                    accept;
                }
            }
            term management-ssh {
                when {
                    protocol tcp;
                    source-address 192.0.2.0/24;
                    destination-port 22;
                }
                then {
                    accept;
                }
            }
            term block-feed {
                when {
                    source-address @drop-list;
                }
                then {
                    drop;
                }
            }
            term from-cdn {
                when {
                    source-address @cdn;
                }
                then {
                    accept;
                }
            }
            term home-to-abroad {
                when {
                    source-address @home;
                    destination-address @abroad;
                }
                then {
                    accept;
                }
            }
            term block-outside-home {
                when {
                    source-address @outside-home;
                }
                then {
                    drop;
                }
            }
        }
    }
}
```

Populate the group before you commit a firewall term that references it. A live
commit fails while a referenced sourced group has no stored dataset for its
current source, and the error names `update policy address-group <name>`.
Editing `url`, `dns`, `country`, or `system rir delegation-source` on a
referenced group also fails at commit because the new source identity has no
stored dataset yet. Add a new group with the new source, fetch it, and switch
the references.

In an `inet` table, a term referencing a sourced group lowers to named
interval sets per family (`pg4_<name>` and `pg6_<name>`) with an adjacent
IPv6 twin rule (`<term>_v6`). For mixed lists containing any sourced group
beside literals or other groups, the firewall builds one private named
interval set per table, term, field, and family bounded at 500,000 merged
intervals per family.

### Config Leaves

| Leaf | Type | Description |
|------|------|-------------|
| `policy address-group <name> url` | string (`http://` or `https://`, 1..2048) | Plain-text address/prefix list URL (blank and `#` lines skipped; first field before whitespace or `;` parsed). Refuses userinfo and other schemes |
| `policy address-group <name> refresh-interval` | uint32 (60..604800), seconds | Seconds between URL refreshes after success. Inherits `system address-group refresh-interval` (default `3600`) |
| `policy address-group <name> retry-interval` | uint32 (10..86400), seconds | Initial URL retry delay after failure; doubles with up to 20% jitter up to `refresh-interval`. Inherits `system address-group retry-interval` (default `60`) |
| `policy address-group <name> dns` | leaf-list of DNS names (1..253) | DNS names resolved through Ze's hub resolver (`A` and `AAAA`, up to 64 addresses per name and family) |
| `policy address-group <name> ttl-floor` | uint32 (1..86400), seconds | Shortest interval Ze waits before re-querying a DNS name, even on TTL 0. Default `60` (ceiling 24 hours) |
| `policy address-group <name> country` | leaf-list of ISO 3166-1 alpha-2 codes | Assigned uppercase two-letter ISO 3166-1 alpha-2 registration country codes (for example `NL`, `BE`, `US`, `GB`). Refuses duplicates, lowercase, unknown codes, and `EU`/`AP`/`UK` |
| `system address-group refresh-interval` | uint32 (60..604800), seconds | System-wide default URL refresh interval. Default `3600` |
| `system address-group country-refresh-interval` | uint32 (60..604800), seconds | System-wide default refresh interval for the five RIR delegated-extended files used by `country` groups. Default `86400` |
| `system address-group retry-interval` | uint32 (10..86400), seconds | System-wide default initial retry delay for URL and RIR fetches. Default `60` |
| `system rir delegation-source <registry> url` | string (HTTPS or loopback HTTP) | Download URL for one RIR (`afrinic`, `apnic`, `arin`, `lacnic`, or `ripencc`). Mutually exclusive with `file`. No built-in default; requires `source-address` |
| `system rir delegation-source <registry> source-address` | `auto`, IPv4, or IPv6 | Outbound source address for downloading `<registry> url`. Required when `url` is set; forbidden without `url` (`file` needs none) |
| `system rir delegation-source <registry> file` | string (1..255, single clean filename) | Local RIR delegated-extended filename inside `<config-dir>/rir-import/`. Refuses path separators, `..`, leading `.`, and symlinks. Mutually exclusive with `url`; takes no `source-address` |
| `system rir delegation-source <registry> verify-md5` | boolean | Verify companion `.md5` (`<url>.md5` or `<file>.md5`, 4 KiB cap) for transfer consistency. Defaults to `true` |

<!-- source: internal/plugins/addressgroup/yang/ze-address-group-conf.yang -- country, url, dns, refresh-interval, retry-interval, ttl-floor, system address-group, system rir delegation-source file/verify-md5 -->
<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- system rir delegation-source url, source-address -->
<!-- source: internal/component/resolve/irr/rir.go -- RegistryTokens -->
<!-- source: internal/component/resolve/irr/known_rir_sources.go -- KnownRIRDelegationSources -->

### Registration-Country Sources (RIR Delegated Statistics)

**Registration country versus physical geolocation:** A `country` address group
reads the five free RIR delegated-extended statistics files (`afrinic`, `apnic`,
`arin`, `lacnic`, and `ripencc`). Those files record the legal country of the
organization that registered each allocation or assignment. They do not record
where a device or user sits physically. An anycast block, cloud network, or
multinational allocation can appear under its holder's registration country
rather than the packet's geographic origin.

**Country code rules (`EU`, `AP`, and `UK`):** In configuration, `country [ ... ]`
accepts only the 249 officially assigned uppercase ISO 3166-1 alpha-2 country
codes (for example `NL`, `BE`, `US`, and `GB`). Validation and commit refuse
lowercase codes, duplicates, unknown codes, and non-ISO regional or legacy RIR
markers (`EU`, `AP`, and `UK`). Typing `UK` explains that RIR `UK` rows are not
merged into `GB` and suggests `GB`. During RIR file parsing, Ze accepts rows
that carry `EU`, `AP`, `UK`, or a blank country field (`available` and
`reserved` rows). It counts them toward file summary totals and skips them for
every ISO country bucket.

**Sources, mirrors, local files, and MD5 verification:** Ze shares one download
per registry across every configured `country` group and ships no built-in RIR
download URLs. Before committing any active `country` address group, configure
all five registries under `system rir delegation-source` with either a remote
URL (`url <url>` + `source-address <ip | auto>`) over HTTPS (or loopback HTTP),
or a local file inside `<config-dir>/rir-import/` (`file <filename>`, which
contacts nobody and takes no `source-address`). Validation and commit refuse
any missing registry and print the exact suggested `set system rir
delegation-source` lines; at `ze start`, an existing stored country list stays
enforced without contacting any registry while `show doctor` reports the
missing registry lines under `config-plugin-verify`. Companion `.md5`
verification is enabled by default (`verify-md5 true`); set `verify-md5 false`
only when a trusted mirror or local import omits `.md5` files. HTTPS
certificate verification, redirect refusal, proxy disablement, the 64 MiB
decompressed cap, and strict RIR format checks remain active regardless of
`verify-md5`.

**Parsing, merging, and interval-level inversion:** Ze parses version `2` and
`2.3` RIR headers and verifies `asn`, `ipv4`, and `ipv6` summary totals across
all rows. It decomposes non-power-of-two IPv4 host counts into exact minimal
CIDR covers (failing the file on uint32 overflow past `255.255.255.255`). It
validates IPv6 prefix lengths (`0..128`) with host bits masked. Any malformed
header, summary mismatch, checksum failure, or unreadable row fails the whole
registry fetch. That registry keeps its last good copy in force while other
registries refresh as usual.

A `country` group publishes only when all five registries hold valid data
matching their configured sources. The selected codes must yield at least one
prefix across IPv4 or IPv6, and zero records refuses publication even under
`invert yes`. With `invert yes`, the owner stores raw prefixes and a raw family
bitmap. The firewall computes the complement directly at the nftables half-open
interval level (`N` disjoint intervals yield at most `N+1` intervals), so large
IPv6 countries stay compact.

<!-- source: internal/plugins/addressgroup/iso3166.go -- iso3166Entries, validateCountryCodes, validateRIRImportFilename -->
<!-- source: internal/plugins/addressgroup/rir_parse.go -- parseRIRDelegatedFile, parseRIRDataRow, isToleratedRIRCountryField, ipv4RangeToPrefixes, parseCompanionMD5 -->
<!-- source: internal/plugins/addressgroup/rir_fetch.go -- fetchRIRSource, fetchRIRHTTP, fetchRIRLocal, readRootRegularFile -->
<!-- source: internal/plugins/addressgroup/rir_store.go -- rirStore.allReady, rirStore.mergeCountries -->

### URL Conditional Requests, Parsing, and Failures

Ze stores the server's `ETag` and `Last-Modified` validators alongside the
dataset and sends `If-None-Match` and `If-Modified-Since` on subsequent
refreshes (RFC 9110 §13.1.2, RFC 9111 §4.3.1). On a matching `304 Not
Modified`, Ze updates stored validation metadata without re-parsing or
notifying consumers; on a mismatched validator in a `304`, Ze keeps the stored
dataset, records `revalidate-mismatch`, and immediately runs one unconditional
`GET`.

Invalid lines in a `200` response are skipped and counted (`unparsed-lines`
and `first-bad-line` in `show policy address-group`). A response yielding zero
usable members (`failed-empty`), exceeding the 64 MiB decompressed cap
(`failed-truncated`), exceeding 500,000 raw prefixes per family
(`failed-oversize`), returning a redirect or non-200 status, or failing TLS or
transport keeps the last good stored dataset enforced and retries with
exponential backoff up to `refresh-interval`.

### DNS Refresh Schedule and Outcomes

Each `(group, name, family)` tuple keeps its own TTL-driven schedule clamped
between `ttl-floor` and 24 hours, so an `A` record with a 60-second TTL and an
`AAAA` record with a 3600-second TTL refresh independently.

| The DNS answer | What Ze does |
|----------------|--------------|
| `NOERROR` | Replaces that name and family's addresses. An empty `NOERROR` records an empty family answer |
| `NXDOMAIN` | Empties only that name's addresses and records the change |
| `SERVFAIL`, `REFUSED`, other codes | Keeps the last good addresses for that name and family |
| Transport error or timeout | Keeps the last good addresses for that name and family |

Only authoritative `NXDOMAIN` empties a DNS name's addresses, so a DNS server
outage never empties an active firewall rule. Once every configured name and
family holds a saved empty answer, Ze publishes an empty dataset (which
remains nobody even under `invert yes`) so the rule stays installed.

### Clearing Stored Data

Run `clear policy address-group <name>` to remove a sourced group's stored
dataset, validators, and DNS answers on purpose. Ze cancels any in-flight fetch,
writes a clear tombstone that pauses polling, and emits the removal notice. Then
it waits on the firewall clear barrier so tables naming the group are withdrawn
(`doctor-firewall-sourced-group-pending`), and it reports storage and
enforcement outcomes separately. On a `country` group, clear removes only that
group's derived dataset and pointer, and it keeps the shared raw RIR manifests
and chunks for other configured `country` groups. Polling resumes only when you
run `update policy address-group <name>`, which rebuilds a `country` group from
valid stored RIR inputs or fetches missing registries first. When no `country`
group remains in configuration, garbage collection removes the unused RIR
manifests and chunks.

### Change History and Restart Recovery

Every membership change is recorded in a bounded JSON-lines history ring in
Ze's managed state store under `meta/address-group/history/{group}` (64 KiB
cap, separate from the operator audit log) and viewed with
`show policy address-group <name> | get history`. Confirming refreshes that do
not change membership write no history entry.

Datasets, pointers, validators, DNS answers, and chunked raw RIR files all live
in `statestore`. A router that restarts with upstream URLs, DNS servers, or RIR
servers unreachable programs its firewall sets from stored copies before any
network fetch runs. On restart, URL groups and RIR registries resume at their
stored next refresh time, and DNS entries re-query only after their stored
`expires-at` passes. The firewall keeps enforcing stored copies even while the
`address-group` plugin is stopped.

### Observability

- **`show policy address-group [<name>]`** reports each configured sourced
  group with `source`, `members-ipv4`, `members-ipv6`, `fetched-at`,
  `validated-at`, `last-outcome`, `next-attempt`, `stale-since`,
  `unparsed-lines`, `first-bad-line`, nested `registries`, nested `members`, and
  `history`. For `country` groups, `registries` carries `registry`, `source`,
  `fetched-at`, `file-date`, `records`, and `last-error`. Use
  `show policy address-group <name> | get members`, `| get registries`, or
  `| get history` to drill in.
- **`show firewall ruleset`** displays the supplying DNS name beside each
  address of a DNS-sourced `policy address-group` set through the `address-group`
  show enricher.
- **`ze doctor`** reports owner diagnostics (`doctor-address-group-stale`,
  `doctor-address-group-no-data`, `doctor-address-group-unreadable`,
  `doctor-address-group-unsaved`, `doctor-address-group-change-log`,
  `doctor-address-group-fetch-failed`, `doctor-address-group-oversize`). For
  `country` groups, those findings cover per-RIR fetch, checksum, parse,
  corruption, and blocked-GC failures and name the registry, redacted URL or
  file path, data age, and fix. Firewall consumer diagnostics report
  `doctor-firewall-sourced-group-pending`,
  `doctor-firewall-sourced-group-unreadable`, and
  `doctor-firewall-sourced-group-apply-failed`. Run `ze show diagnostic <code>`
  for the full explanation.
- **Prometheus metrics:** `ze_address_group_refresh_outcomes_total{source,outcome}`
  (`source` is `url`, `dns`, or `country`),
  `ze_address_group_members{group,family}`, and
  `ze_address_group_data_age_seconds{group}`.

<!-- source: internal/plugins/addressgroup/dns_schedule.go -- dnsSchedule, reset -->
<!-- source: internal/plugins/addressgroup/changelog.go -- historyStore -->
<!-- source: internal/plugins/addressgroup/doctor.go -- checkAddressGroupData, answerDoctorCheck, addressGroupDiagnosticCodes -->
<!-- source: internal/plugins/addressgroup/metrics.go -- setMetricsRegistry -->
<!-- source: internal/plugins/addressgroup/enrich.go -- enrichShow -->
<!-- source: internal/component/firewall/register_doctor_codes.go -- codeSourcedGroupPending, codeSourcedGroupUnreadable, codeSourcedGroupApplyFailed -->

## Dynamic Address Groups (Packet-Learned)

A firewall filter term can learn a matched packet's source or destination
address into a bounded, timed `policy address-group`. Other terms and chains in
the same firewall table then match that `@<name>` group immediately.

```ze
policy {
    address-group scanners {
        dynamic {
            family ipv4;
            timeout 60;
            size 4096;
        }
    }
}
firewall {
    backend kernel;
    table wan {
        family inet;
        chain detect {
            type filter;
            hook input;
            priority -10;
            policy accept;
            term learn-scanner {
                when {
                    protocol tcp;
                    destination-port 23;
                }
                then {
                    add-to-group {
                        group @scanners;
                        field source;
                    }
                    drop;
                }
            }
        }
        chain filter {
            type filter;
            hook input;
            priority 0;
            policy accept;
            term block-known-scanners {
                when {
                    source-address @scanners;
                }
                then {
                    drop;
                }
            }
        }
    }
}
```
<!-- source: internal/component/firewall/yang/ze-firewall-conf.yang -- container dynamic, container add-to-group -->
<!-- source: internal/component/firewall/dynamic_group.go -- parseDynamicPacketSet, parseAddToGroupAction, BuildDynamicAddressGroupSet -->

### Config Leaves

| Leaf | Type | Description |
|------|------|-------------|
| `policy address-group <name> dynamic family` | `ipv4` or `ipv6` (mandatory) | Single address family stored in the dynamic set. Must match the firewall table and terms that read or populate it |
| `policy address-group <name> dynamic timeout` | uint32 (`1..86400`), seconds (mandatory) | Sliding expiry lifetime in seconds for each learned address |
| `policy address-group <name> dynamic size` | uint32 (`1..65536`), entries (mandatory) | Maximum number of distinct host addresses stored in the kernel set |
| `firewall table <t> chain <c> term <n> then add-to-group group` | `@<name>` (mandatory) | Target `dynamic` policy address group. Refuses literals, `none`, unknown names, placeholders, and non-dynamic groups |
| `firewall table <t> chain <c> term <n> then add-to-group field` | `source` or `destination` (mandatory) | Packet address field to learn (`ip saddr`/`ip6 saddr` or `ip daddr`/`ip6 daddr`) |

The `dynamic` container is mutually exclusive with `cidr`, `url`, `dns`, and
`country`. A `dynamic` group starts empty and matches nobody until the first
packet insertion.
<!-- source: internal/component/firewall/yang/ze-firewall-conf.yang -- container dynamic, container add-to-group -->
<!-- source: internal/core/policygroup/packetset.go -- RegisterPacketSetSource, ParsePacketSet, ResolveWithPacketSets -->

### Sliding Expiry, Saturation, and Single-Counter Accounting

Every `add-to-group` action lowers to `expr.Dynset` with
`NFT_DYNSET_OP_UPDATE`. Each successful insertion sets the address deadline to
now plus `timeout`, and any writer chain in the table can renew the same
address. A read-only lookup never extends the deadline. A refresh of an
existing address uses no extra slot and succeeds even when the set is full.

When the set reaches `size`, the kernel rejects new addresses and never removes
existing entries. Ze places the `expr.Dynset` insertion rule in a synthetic
`_ze_dyn_` helper chain ahead of a separate final verdict rule. As a result, a
full set never skips `accept`, `drop`, or `reject`. Ze suppresses automatic
counters on synthetic dispatch and insertion rules so each matched packet
increments the operator term's counter once.
<!-- source: internal/component/firewall/dynamic_group.go -- buildTermWithDynamicHelpers -->
<!-- source: internal/plugins/firewall/nft/lower_linux.go -- lowerAddToGroup -->
<!-- source: internal/plugins/firewall/nft/backend_linux.go -- nftBatch.addChainRules -->

### Single-Table Sharing, Inversion, and Companion Actions

- **Single firewall table per group:** Linux `nf_tables` scopes every kernel
  set strictly to one table, so each `dynamic` group belongs to at most one
  firewall table. Every chain in that table shares one kernel set immediately,
  and the table must contain at least one `add-to-group` writer term. Ze
  refuses two firewall tables that reference the same `dynamic` group at
  `ze config validate`, commit, reload, and startup. Place the sharing chains
  in one `inet` table instead.
- **`invert yes` is refused:** Ze refuses `invert yes` on any `dynamic` group
  at `ze config validate`, commit, reload, and startup. Linux `nf_tables`
  negated set lookup (`NFT_LOOKUP_F_INV`) matches every packet on an empty set
  and exposes no atomic packet-path check for non-empty sets. Remove `invert
  yes` or use a non-dynamic source (`cidr`, `dns`, `url`, or `country`).
- **Allowed companion actions:** Combine `add-to-group` in the same `then`
  block with `accept`, `drop`, `reject`, `log`, `mark-set`,
  `connection-mark-set`, `dscp-set`, `counter`, or fall-through (no terminal
  verdict).
- **Refused companion actions and limits:** `add-to-group` is valid only in
  filter chains. Ze refuses `add-to-group` beside `limit-rate` (move the rate
  limit to a preceding chain), `return`, `jump`, `goto` (split into separate
  terms), or NAT and `notrack` actions. Operator chain names cannot start with
  `_ze_dyn_`. Total chain jump depth (including generated `_ze_dyn_` helper
  chains) is bounded to 16 frames (`NFT_JUMP_STACK_SIZE`).
- **Consumers and backend support:** Only firewall term matches and
  `add-to-group` accept `dynamic` groups. Service lists, policy routes, BGP,
  and route policy refuse them. Only the Linux `kernel` backend supports
  `dynamic` groups and `add-to-group`, and the `vpp` backend refuses both at
  verify and commit.
<!-- source: internal/component/firewall/dynamic_group.go -- validateDynamicSingleTable, validateDynamicTableWriters, validateAddToGroupCompanions, validateTableJumpDepth, refuseReservedDynamicChainPrefix -->
<!-- source: internal/core/policygroup/packetset.go -- PacketSetUnsupportedError -->
<!-- source: internal/plugins/firewall/vpp/verify.go -- Verify -->

### Reload Preservation, Non-Persistence, and Inspection

Unrelated firewall reloads and stored-feed refreshes update a table carrying
surviving `dynamic` sets in place inside one atomic netlink batch. Learned
entries keep their remaining deadlines, and insertions racing the reload are
retained.

- **Timeout edits:** Existing entries keep their remaining deadlines while
  later insertions and refreshes apply the new timeout.
- **Size or family edits:** Linux `nf_tables` makes `size` and key type
  immutable after set creation, so Ze recreates and flushes that set inside the
  same atomic batch.
- **Runtime-only state:** Learned membership lives only in the Linux kernel and
  does not persist across reboot or daemon shutdown.

Inspect live occupancy and remaining entry lifetimes with `show firewall group`
or `show firewall ruleset`:

```
ze show firewall group
ze show firewall group scanners
ze show firewall ruleset wan
```

For `dynamic` sets, both commands query live kernel set elements. They report
`dynamic`, `size`, `timeout`, occupancy `count`, and `elements` with each
entry's remaining `expires` duration. Synthetic `_ze_dyn_` helper chains are
hidden from `show firewall ruleset` and drift audits.
<!-- source: internal/plugins/firewall/nft/backend_linux.go -- backend.Apply, nftBatch.applyTableInPlace -->
<!-- source: internal/plugins/firewall/nft/restore_linux.go -- backend.PrepareTableRestore, stageNftRestoreBatchInPlace -->
<!-- source: internal/plugins/firewall/nft/readback_linux.go -- backend.ReadDynamicSetElements, raiseTableChains, raiseKernelSet -->
<!-- source: internal/plugins/firewall/nft/cmd_show.go -- handleShowFirewallGroup, handleShowFirewallRuleset -->

## Externally Populated Sets (`external`)

An external daemon or control-plane feed can populate a Ze-owned nftables set
directly over netlink by declaring `external` on a `policy address-group`
(`pg4_<name>` / `pg6_<name>`):

```ze
policy {
    address-group bypass-targets {
        external {
            family ipv4;
            interval true;
            size 65536;
        }
    }
}
```

| Leaf | Type | Description |
|------|------|-------------|
| `external family` | `ipv4` or `ipv6` (mandatory) | Single address family for the kernel set |
| `external interval` | boolean (default `true`) | Enables `flags interval` (CIDR prefix elements) when `true`, or exact host matching when `false` |
| `external size` | uint32 (optional) | Optional maximum element count enforced by the kernel |
| `external timeout` | uint32, seconds (optional) | Optional default element expiry timeout in seconds |

To match flows where source and destination must satisfy specific pairs, write separate firewall terms combining `source-address` and `destination-address`.

- **Single-table scoping:** Each `external` group may be referenced by at most
  one firewall table so the external writer targets one deterministic kernel
  set in `ze_<table>`. Referencing the same `external` group from two firewall
  tables is refused at `ze config validate`, commit, reload, and startup.
- **`invert yes` and consumer limits:** `external` sets start empty, so Ze
  refuses `invert yes` at commit (because `NFT_LOOKUP_F_INV` on an empty set
  matches every packet). Service ACLs (`allow-from`/`deny-from`), BGP prefix
  lists, policy routes, `add-to-group`, and `firewall backend vpp` refuse
  `external` groups.
- **In-place reload and rollback preservation:** Unrelated firewall reloads and
  restore rollbacks update the table in place (`FlushChain`), keeping surviving
  `external` sets and their live elements populated over netlink intact. Changing the
  group's own `family`, `interval`, `size`, or `timeout` in config recreates
  the set cleanly. If an out-of-band kernel set already exists under the same
  name with incompatible attributes, Ze refuses apply instead of silently wiping
  its elements.
- **Live inspection and drift:** `show firewall group`,
  `show firewall group | limit name <name>`, and `show firewall ruleset` query
  the live kernel set (`readLiveSetFromKernel`), reporting `external`, `kernel-set`,
  `interval`, `count`, and live address elements.
  Live externally populated elements do not trigger firewall drift.
<!-- source: internal/component/firewall/yang/ze-firewall-conf.yang -- container external, grouping external-set-leaves -->
<!-- source: internal/plugins/firewall/nft/backend_linux.go -- findSurvivingStatefulSets, statefulSetCompatible, incompatibleExternalSetError, applyTableInPlace -->
<!-- source: internal/plugins/firewall/nft/restore_linux.go -- PrepareTableRestore, stageNftRestoreBatchInPlace -->
<!-- source: internal/plugins/firewall/nft/readback_linux.go -- readLiveSetFromKernel, raiseKernelSet, raiseAddressIntervalElements -->
<!-- source: internal/plugins/firewall/nft/cmd_show.go -- handleShowFirewallGroup, handleShowFirewallRuleset -->

## VPP Backend: Compatibility and Limits

With `firewall backend vpp` (paired with `interface backend vpp`), Ze translates
filter chains to VPP ACL rules. It also lowers `limit-rate` terms to VPP
policers and per-`network-instance` IPv4 NAT chains (one outside interface per
instance across `default` VRF `0` and named instances `1000..1999`) to VPP
NAT44-ED. Any rule, NAT form, or producer table that VPP cannot apply faithfully
is refused at commit, validate, reload, and start. The error names the table,
chain, and term.

For NAT on VPP, Ze accepts at most one `masquerade` or `snat` action in
`postrouting` naming one outside interface in `output-interface` per
`network-instance`. It also accepts any number of `dnat` terms in `prerouting`
naming that same instance's outside interface in `input-interface`. Every other
NAT form is refused at commit. The fix sets `set firewall backend kernel` and
`set interface backend kernel` together, or deletes the unsupported match or
term. See [NAT on VPP](#nat-on-vpp) for the worked example, warnings, and limits.
<!-- source: internal/plugins/firewall/vpp/nat_plan.go -- planNAT -->
<!-- source: internal/plugins/firewall/vpp/tree_check.go -- verifyVPPNATTree -->
<!-- source: internal/plugins/firewall/vpp/nat_linux.go -- writeNAT, removeDepartedNAT -->

| Feature | `kernel` | `vpp` | Limits on VPP |
|---------|----------|-------|---------------|
| `source-address`, `destination-address` | Yes | Yes | One prefix per term. A leaf-list of more than one member is refused, so write one term per prefix. |
| `protocol`, `icmp-type`, `icmpv6-type`, `tcp-flags`, `accept`, `drop` | Yes | Yes | The matches of one term name one protocol and one address family. |
| `source-port`, `destination-port` | Yes | Yes | One port range per term, beside `protocol tcp` or `protocol udp`. |
| Tables of family `inet`, `ip`, `ip6` | Yes | Yes | A table of family `arp`, `bridge` or `netdev` is refused. |
| Several filter chains | Yes | One per direction | See [chains on VPP](#chains-on-vpp). |
| `connection-state` | Yes | Refused | A VPP ACL rule cannot test the state of a connection. |
| `mark-set` | Yes | Refused | VPP has no packet mark. |
| `limit-rate` | Yes | In bytes, IPv4, arriving packets, `policy drop` | Refused unless VPP does what the term says. See [rate limits on VPP](#rate-limits-on-vpp). |
| `snat`, `masquerade` | Yes | Yes (one outside interface per `network-instance`) | Accepted at most once per `network-instance` (`default` VRF `0` or named instances `1000..1999`), in `family ip`, `hook postrouting`, and `policy accept`, matching one exact `output-interface` (and optionally the matching `output-network-instance`; `masquerade` allows at most one configured IPv4 address). Refused with any other match, port mapping, flags, IPv6 address, wildcard, `@interface-group`, or a second source NAT action in the same instance. Fix: delete the unsupported match or option, or set `set firewall backend kernel` and `set interface backend kernel` in one commit. See [NAT on VPP](#nat-on-vpp). |
| `dnat` | Yes | Yes (same outside interface and `network-instance`) | Accepted in `family ip`, `hook prerouting`, and `policy accept`. Requires exact `input-interface` matching that instance's source NAT interface (and optional matching `input-network-instance`), one `/32` `destination-address`, `protocol tcp` or `udp`, one `destination-port`, and one IPv4 target. Refused without source NAT on that interface/instance, on duplicate `(VrfID, address, protocol, port)`, or with `source-address` or other matches. Fix: delete the unsupported match or term, or set `set firewall backend kernel` and `set interface backend kernel` in one commit. See [NAT on VPP](#nat-on-vpp). |
| `input-interface`, `output-interface` | Yes | NAT terms only | Accepted as an exact single interface name in NAT terms (`output-interface` for `snat` or `masquerade`, `input-interface` for `dnat`) in `default` or any named instance. Refused in filter chains, with wildcards, or with `@interface-group`. Fix: name one interface in NAT, use `input-network-instance`/`output-network-instance` in filter chains, delete the match, or set `set firewall backend kernel` and `set interface backend kernel` in one commit. |
| `input-network-instance`, `output-network-instance` | Yes | Filter chains and matching NAT terms | In filter chains, expands into stateless `ACL_ACTION_API_PERMIT`/`DENY` per-instance ACLs (`ze/<table>/<chain>/<instance>`, bound solely to that instance's member interfaces): `input-network-instance` on arriving hooks (`ingress`, `prerouting`, `input`, `forward`), `output-network-instance` on leaving hooks (`output`, `postrouting`, `egress`). In NAT terms, an optional `output-network-instance` (for `snat`/`masquerade`) or `input-network-instance` (for `dnat`) must match the resolved instance of the named NAT interface. Refuses `output-network-instance` on `forward`, wrong-direction hooks, `limit-rate` beside a network-instance match, and cross-instance mismatches in NAT terms. |
| `system conntrack`, `connection-mark`, `notrack`, `connection-mark-set`, `tcp-mss-clamp-to-pmtu`, `flowtable` (`flow-offload`), `tproxy`, `socket-transparent`, `destination-local`, `fib`, `external` groups | Yes | Refused | Refused by `ze:backend "kernel"` at commit, validate, reload, and start (`flow-offload` requires a declared `flowtable`, so refusal names the `flowtable` node; all `system conntrack` settings—`module`, `table-size`, and timeouts—refuse on `vpp`). |
| `reject`, `redirect`, `exclude`, `counter`, `log`, `jump`, `goto`, `return`, non-base chains, named sets, `dynamic` address groups, `add-to-group`, `dscp`, `dscp-set`, `tcp-mss` | Yes | Refused | Refused by the VPP verifier. |
| `control-plane-protection`, `firewall irr interface` bindings | Yes | Refused | Verified ahead of plugin start by the `firewall-producer-tables` tree validator at commit, validate, reload, and start. |

<!-- source: internal/plugins/firewall/vpp/verify.go -- Verify, verifyConnState, verifyOnePrefix -->
<!-- source: internal/plugins/firewall/vpp/nat_plan.go -- planNAT -->
<!-- source: internal/plugins/firewall/vpp/tree_check.go -- verifyVPPNATTree -->
<!-- source: internal/plugins/firewall/vpp/classify.go -- planTerm -->
<!-- source: internal/component/firewall/producer_verify.go -- verifyProducerTables -->

### Links wait for their firewall rules

With `firewall backend vpp`, every VPP link that Ze brings up stays admin down
until the firewall backend has bound its ACLs (along with any configured rate
limits and NAT) to that interface. Tunnels that can pass packets while admin
down carry a temporary deny-all ACL (`ze-hold/deny`) at the front of their input
ACL list until the firewall apply releases them.

Two cases are outside this guarantee:

- **VPP links already up on connect:** A link that is already admin up when Ze
  connects to a running VPP (for example, one still running across a Ze
  restart) stays up and is filtered from the first firewall apply onward.
- **Firewall plugin restart (`ze request plugin restart firewall`):** Stopping
  and restarting the firewall plugin flushes Ze's rules and puts them back.
  Links that are already up stay up without rules between the flush and the
  first apply after restart, as on the `kernel` backend, while any link asking
  to go up during that gap waits for the restarted firewall apply.
<!-- source: internal/plugins/firewall/vpp/link_hold_linux.go -- PrepareLinkHoldApply, CompleteLinkHoldApply, OnLinkHoldFlush, OnLinkHoldApplyOutcome -->
<!-- source: internal/plugins/firewall/vpp/deny_acl_linux.go -- denyACLTag, bindWaitingTunnelDenyACL, removeWaitingTunnelDenyACL, sweepWaitingTunnelDenyACLs -->
<!-- source: internal/component/vpp/link_hold.go -- LinkHold, ActiveLinkHold -->

### Chains on VPP

VPP filters a packet once where it arrives and once where it leaves. Hooks `input`,
`forward`, `prerouting` and `ingress` are the first place, `output` and
`postrouting` the second. The policy of a chain decides every packet its terms left
over, so a second chain at the same place would do nothing. `backend vpp` accepts
one filter chain for each direction per network instance (`default` and each named
[network instance](../network-instances/index.md)), counted over all tables. Two differing
chains covering the same instance (such as an `input` chain beside a `forward`
chain on `default`, or an unscoped chain colliding with an instance-scoped chain)
are refused, whereas disjoint per-instance chains (one for `red` and one for
`blue`) are accepted and bound strictly to each instance's member interfaces.

The tables that Ze's plugins write count too. The refusal then names the plugin and
the command that shows its rules. A clash with such a table is found when the
configuration is applied, not by `ze config validate`.

A table of family `ip` filters IPv4 packets and lets every IPv6 packet through, as
with the `kernel` backend. A table of family `ip6` does the reverse. A table of
family `inet` filters both, and a term with no address applies to both.
<!-- source: internal/plugins/firewall/vpp/verify.go -- refuseHiddenChains -->
<!-- source: internal/plugins/firewall/vpp/instance_acl.go -- expandChainACLTargets, aclInstanceTag -->
<!-- source: internal/plugins/firewall/vpp/translate.go -- tableACLRules -->
<!-- test: internal/plugins/firewall/vpp/exact_rules_test.go TestVerifyRefusesAHiddenChain, TestTableACLRulesByFamily -->
<!-- test: internal/plugins/firewall/vpp/network_instance_test.go TestVPPNetworkInstanceACLAndRefusals -->

An interface holds at most 255 ACLs on VPP, those of other programs included. An
apply that needs more fails and names the interface.
<!-- source: internal/plugins/firewall/vpp/backend_linux.go -- readACLBindings, refuseTooManyACLs -->
<!-- test: internal/plugins/firewall/vpp/exact_rules_linux_test.go TestApplyRefusesMoreACLsThanVPPCounts -->

A term with both `accept` and `drop` is refused. The names of the table, the chain
and, for NAT and `limit-rate`, the term go into one VPP name of at most 63
characters. The refusal of a longer one shows it.
<!-- source: internal/plugins/firewall/vpp/verify.go -- aclTagMaxLen -->
<!-- test: internal/plugins/firewall/vpp/limit_exact_test.go TestVerifyRefusesTwoVerdicts, TestVerifyNameLengths -->

Four kinds of packet are not filtered as with the `kernel` backend:

- Only the first fragment of an IPv4 packet has ports. VPP matches the later fragments
  by protocol and addresses alone, in every term with a port, an ICMP type or TCP flags.
  So `accept` for TCP port 22 accepts every later TCP fragment, and `drop` for it drops
  every one. The first term that matches decides.
- A packet with fewer than 8 bytes after its IP header skips every term that names a
  protocol. A term without one, or the chain policy, decides it.
- VPP does not forward a packet with IPv4 options. It hands it to the router itself,
  and neither the terms nor the rate limits see it.
- The terms and the rate limits do not see IPv4 packets to a multicast address.

### NAT on VPP

NAT on `backend vpp` uses VPP's NAT44-ED output feature on one outside
interface. The same `wan-nat` table below translates on both `kernel` and `vpp`
backends (paired with matching `interface backend`):

```ze
interface {
    backend vpp;
    ethernet wan0 {
        unit default { ipv4 { address [ 203.0.113.10/24 ]; } }
    }
}
firewall {
    backend vpp;
    table wan-nat {
        family ip;
        chain srcnat {
            type nat;
            hook postrouting;
            priority 100;
            policy accept;
            term out {
                when {
                    output-interface wan0;
                }
                then {
                    masquerade;
                }
            }
        }
        chain dstnat {
            type nat;
            hook prerouting;
            priority -100;
            policy accept;
            term web {
                when {
                    input-interface wan0;
                    destination-address 203.0.113.10/32;
                    protocol tcp;
                    destination-port 443;
                }
                then {
                    dnat {
                        to "10.0.0.5:8443";
                    }
                }
            }
        }
    }
}
```
<!-- source: internal/plugins/firewall/vpp/nat_plan.go -- planNAT -->

To translate from an IPv4 address pool instead of the interface address,
replace `masquerade;` with `snat { to "203.0.113.10-203.0.113.20"; }` (or a
single IPv4 address).

**WARNING: BGP neighbor sending TTL 1 on the NAT interface.** VPP NAT44-ED
drops every unicast packet arriving on the outside interface with TTL 1,
including packets for the router itself. VPP sends no ICMP message back. A
directly connected eBGP session whose neighbor sends TTL 1 does not open, and
no message says why.

Configure the neighbor to send TTL 2 or higher: in FRR, set
`neighbor <address> ebgp-multihop 2`. In BIRD, set `multihop 2`. In BIRD,
`multihop 2` changes the default `gateway` mode from `direct` to `recursive`,
so BIRD resolves route next hops through its routing table. BIRD also refuses
`gateway direct` beside `multihop 2`. Other protocols that send unicast packets
with TTL 1 to the router, such as OSPF, lose them on that interface too.

**WARNING: BGP session opened by the router beside `snat` to other addresses.**
When the `snat` pool does not hold the outside interface's own IPv4 address,
router-initiated BGP sessions leave with a pool address. A neighbor configured
for the interface's address refuses the session. Use `masquerade`, or set
`snat` to the interface's own address alone.

**WARNING: IPsec or GRE tunnel of the router beside `snat` to other addresses.**
When the pool does not hold the router's own address, ESP and GRE packets sent
by the router leave with a pool address. The remote tunnel endpoint then sees
an unexpected source address. Use `masquerade`, or set `snat` to the
interface's own address alone.
<!-- source: docs/architecture/firewall/fw-6-firewall-vpp.md -- Facts -->

#### Accepted and refused NAT forms

VPP isolates NAT44-ED pools and mappings per VRF table (`Nat44EdAddDelVrfTable`
and `Nat44EdAddDelVrfRoute` for named instances `1000..1999`, VrfID `0` for
`default`). Ze therefore accepts at most one source NAT action (`masquerade` or
`snat`) per `network-instance` across all tables, and refuses every form VPP
cannot match faithfully:

- **One source NAT per instance, no cross-instance mismatch:** `masquerade`,
  `snat`, and `dnat` work in `default` and named `network-instance` blocks. Each
  instance permits at most one outside interface with source NAT (`snat` or
  `masquerade`). An optional `output-network-instance` (on `snat`/`masquerade`)
  or `input-network-instance` (on `dnat`) is accepted only when it names the
  outside interface's own network instance; cross-instance mismatches are refused.
  Notice that non-default or multi-instance `masquerade` lowers to reactive
  single-IP `Nat44AddDelAddressRange{VrfID: T}` maintained on outside-interface
  address events (because `Nat44AddDelInterfaceAddr` carries no `VrfID`).
- **Source NAT (`masquerade` or `snat`):** Must sit in a `family ip` table on
  `hook postrouting` with `policy accept` and match exactly one interface in
  `output-interface` (no wildcard, no `@interface-group`, and no other match
  such as `source-address`, `destination-address`, `protocol`, or ports). Port
  ranges and flags on `snat` or `masquerade` are refused. A `masquerade`
  outside interface must carry at most one configured IPv4 address (`snat` to
  the wanted address is the fix when an interface holds several).
- **Destination NAT (`dnat`):** Must sit in a `family ip` table on
  `hook prerouting` with `policy accept`, and requires a source NAT term on the
  same interface. It must match exact `input-interface` (that same outside
  interface), one `/32` IPv4 `destination-address`, `protocol tcp` or `udp`,
  and one `destination-port`. It must target one IPv4 address and one port.
  Duplicate `(destination-address, protocol, destination-port)` mappings,
  `source-address` matches, and any other matches are refused.
- **NAT chain actions and policies:** `policy drop`, `drop`, `flow-offload`,
  `redirect`, `exclude`, and `destination-local` are refused in VPP NAT chains.
- **Outside interface role:** Ze registers the NAT outside interface as
  `RoleFeature`, so `ze config validate` refuses bridge or bond membership on
  it and a commit refuses deleting the interface while NAT names it.
- **Filter chains beside NAT:** On VPP, arriving packets pass input ACLs before
  NAT translates them back. Leaving packets pass output ACLs after NAT
  translates them. Beside NAT, Ze refuses arriving filter terms matching
  `destination-address` or `destination-port` unless the chain uses
  `hook prerouting` with priority below `-100`. Ze also refuses leaving filter
  terms matching `source-address` or `source-port` unless the chain uses
  `hook postrouting` with priority above `100`. This applies to plugin-written
  tables too: a FlowSpec rule matching a destination is refused beside NAT, and
  other tables stay in force.

For forms only Linux supports, the refusal fix sets both
`set firewall backend kernel` and `set interface backend kernel` in one commit,
or deletes the unsupported match or term.
<!-- source: internal/plugins/firewall/vpp/nat_plan.go -- planNAT, refuseFilterChainsBesideNAT -->
<!-- source: internal/plugins/firewall/vpp/tree_check.go -- verifyVPPNATTree -->
<!-- source: internal/plugins/firewall/vpp/interface_roles.go -- interfaceRoleUsages -->

#### Shutdown, crashes, and swapping `snat` and `masquerade`

- **Orderly stop (`flush-on-shutdown` true, the default) and
  `request plugin restart firewall`:** Ze applies an empty table set through
  VPP and deletes every Ze-owned NAT mapping, interface feature, pool binding,
  pool address, and ownership record. Translated connections end, and traffic
  leaves with its own addresses until Ze starts again. Foreign NAT objects stay
  untouched.
- **Orderly stop with `flush-on-shutdown false` and crashes (`SIGKILL`,
  panic):** All Ze-owned NAT stays in VPP and keeps translating while Ze is
  stopped. On restart, Ze reads its ownership records back from VPP and sends
  no NAT writes when the configuration is unchanged.
- **Swapping between `snat` (containing the router's own address) and
  `masquerade`:** VPP refuses to bind an interface to the pool while the pool
  holds that interface's address. Deleting the binding also removes that
  address from the pool. Ze therefore deletes the old object first, then adds
  the new one. Unlike Linux, open translated connections on that address end,
  and a new connection opened between the two calls can fail. Open `dnat`
  sessions continue.
<!-- source: internal/plugins/firewall/vpp/nat_linux.go -- writeNAT, writeNATDeleteConflicts, removeDepartedNAT -->
<!-- source: internal/component/firewall/engine.go -- flushOnStop -->

#### Runtime NAT findings

| Code | Cause | Retry | Fix |
|------|-------|-------|-----|
| `doctor-firewall-vpp-nat-pending` | The NAT outside interface does not exist in VPP yet. No packet can leave through it, so Ze writes no NAT for it and listens for `interface/created` and `interface/up`. | Automatic when the interface appears or comes up, with no second firewall commit | Create the interface or change `output-interface` in the NAT term, then commit. |
| `doctor-firewall-vpp-nat-reapply` | Reapplying firewall tables after an `interface/created` or `interface/up` event failed (for the outside interface, or for another interface while a stale NAT pool binding waited for cleanup). | Every 30 seconds until an apply or commit succeeds | Follow the fix named in the finding (or correct what VPP's answer names and commit). Never run `ze request plugin restart firewall` for this finding, because restarting the plugin flushes all Ze NAT first. |

A failed reapply after a full VPP restart keeps `doctor-firewall-reapply`.

#### Queued commits and late refusal on VPP

When `firewall backend vpp` is selected and VPP is not connected at commit time,
Ze queues the tables immediately without blocking, leaves `show firewall ruleset`
showing only what VPP last accepted, and raises `doctor-firewall-pending` (listing
any VPP links waiting admin down until VPP connects). Once VPP connects, Ze
applies the queued tables, brings the waiting links up, and clears the finding.

If VPP refuses a queued configuration commit when it connects:

- **Earlier firewall accepted:** Ze applies the previous firewall so waiting
  links come up with the previous rules (preserving management access), and
  raises `doctor-firewall-late-refusal` naming the refused tables, VPP's reason,
  and the links that came up with the previous firewall. The warning stays until
  the next accepted configuration commit clears it. Correct the refused tables
  and commit before Ze restarts, because the saved configuration still holds the
  refused rules and Ze does not start with them.
- **No earlier firewall accepted, or previous firewall also refused:** waiting
  links stay admin down, Ze publishes `interface/down` for routing protocols,
  and `doctor-firewall-late-refusal` (no earlier firewall) or
  `doctor-firewall-reapply` (previous firewall refused too) names the waiting
  links and the reason. Never restart the firewall plugin to clear these
  findings; correct what the error names and commit.
<!-- source: internal/component/firewall/reconcile_pass.go -- reportLateRefusal, reportConfigLateRefusal -->
<!-- source: internal/component/firewall/reapply.go -- raisePendingFirewall, clearPendingFirewall, clearConfigLateRefusal -->
<!-- source: internal/component/firewall/register_doctor_codes.go -- doctorDiagnosticCodes -->
<!-- test: internal/component/firewall/not_ready_test.go TestNotReadyBackendQueuesTheTables, TestLateRefusalReleasesWithThePreviousFirewall -->
<!-- source: internal/plugins/firewall/vpp/register_doctor_codes.go -- natDoctorDiagnosticCodes -->
<!-- source: internal/plugins/firewall/vpp/nat_events_linux.go -- natEventFollower, natReapplyFix, setNATState -->
<!-- source: internal/component/firewall/reapply.go -- ReapplyBackend, ReapplyBackendWithCause -->

#### Differences from Linux and known limitations

- **One source NAT per `network-instance` on VPP:** VPP isolates NAT44-ED pools
  and VRF tables per `network instance` (default VRF `0` plus named instances
  `1000..1999`), allowing two instances to translate overlapping private IPv4
  subnets independently. Each instance allows at most one `output-interface`
  source NAT term (`snat` or `masquerade`); translating multiple WAN
  interfaces inside the same network instance requires `firewall backend kernel`
  and `interface backend kernel`.
- **No IPv4 DHCP client on VPP:** `dhcp` under `ipv4` is kernel-only, so the
  outside interface needs a configured IPv4 address and each `dnat` term needs
  a numeric `/32` public address.
- **Proxy ARP for NAT addresses:** VPP answers ARP requests on the outside
  interface for every `snat` pool address and every `dnat` external address on
  that interface's subnet.
- **Shrinking an `snat` pool:** Removing addresses from an `snat` range ends
  open translated sessions on the removed addresses. Sessions on kept addresses
  and `dnat` sessions continue.
- **Non-SYN TCP packets without a session:** VPP drops leaving TCP packets of
  unknown connections that carry no SYN, so long sessions established before
  the first NAT commit or before an orderly stop break. VPP also drops arriving
  non-SYN TCP packets that match a `dnat` term without an existing session.
- **ICMP types:** VPP NAT44 drops ICMP types other than echo and ICMP errors in
  both directions, for both the router and hosts behind it. A leaving ICMP
  error that belongs to no session is dropped too.
- **Per-worker session limit:** VPP limits NAT44-ED sessions per worker thread
  (64,512 by default). At the limit (`MAX_SESSIONS_EXCEEDED` in
  `vppctl show errors`), new leaving connections and new `dnat` connections
  fail while open connections continue.
- **Brief untranslated or empty-pool windows:** When a late outside interface
  appears, packets can leave untranslated until the event-driven reapply
  finishes. The same brief window happens when an outside tunnel's endpoints
  change and Ze recreates it. Suppose a `masquerade` interface's address
  changes offline while Ze is stopped with `flush-on-shutdown false` and VPP
  runs on. New connections can then fail during startup until Ze's firewall
  apply rebuilds the interface binding.
- **Foreign NAT44 state:** If VPP holds a foreign NAT44 pool address,
  interface pool binding, or NAT interface feature, the commit is refused
  before any write. A colliding foreign static mapping is refused the same way.
  The error prints the `vppctl` command that removes the foreign object.
- **No drift check of the firewall on VPP:** Ze does not read the firewall back
  from VPP, so it does not detect a rule that VPP lost or changed. Once a
  firewall is applied, `show system drift | limit subsystem firewall` answers
  `unavailable` with the reason. To see the rules VPP holds, run
  `vppctl -s /run/ze-vpp/cli.sock show acl-plugin acl`. For NAT, run the same
  command with `show nat44 static mappings` and with `show nat44 addresses`.
<!-- source: internal/plugins/firewall/vpp/backend_linux.go -- backend.ReadbackUnavailable -->
<!-- source: internal/plugins/firewall/vpp/nat_read_linux.go -- readNATState, refuseForeignNATState -->
<!-- source: internal/plugins/firewall/vpp/nat_events_linux.go -- natEventFollower -->

### Rate limits on VPP

VPP limits the packets that the terms accept, and drops one that is over the rate.
It does not know which term accepted a packet. With the `kernel` backend, a packet
over the rate stops matching the term and goes on to what follows. So `backend vpp`
accepts `limit-rate` only where both give the same result:

- The chain has `policy drop`.
- The term has `accept`.
- No other term accepts a packet of the limited term. An earlier or a later term
  may drop some of them.
- The term takes IPv4 packets only. In an `inet` table it needs an IPv4 address or
  an `icmp-type`, because VPP would not limit its IPv6 packets. `source-address
  0.0.0.0/0` is enough. A table of family `ip` works too, but it lets every IPv6
  packet through.
- No table has a chain of type `nat`. VPP can change the addresses and ports of a
  packet after the terms accepted it and before the limit reads them. Delete the
  `nat` chains or the limits, or use the `kernel` backend.

Two terms are apart when they name different protocols, or source or destination
addresses or ports that do not overlap.

Terms that differ only in the port still share the later fragments of IPv4 packets. So a
term for TCP port 22 with a limit is refused after a term that accepts TCP port 80 without
one. Move the term with the limit first, as the error says. Its limit then also counts the
later fragments of the packets to port 80.

Do not move a limited term past a term that drops some of its packets: the firewall would
then accept them. When such a term lies between the two, the error names it. Give the two
accepting terms different protocols or addresses instead.

This table accepts SSH over IPv4 up to a rate and drops the other IPv4 packets. Its
family is `ip`, so it does not filter IPv6:

```
table wan {
    family ip;
    chain input {
        type filter;
        hook input;
        priority 0;
        policy drop;
        term ssh {
            when {
                protocol tcp;
                destination-port 22;
            }
            then {
                limit-rate { rate 125kbytes/second; }
                accept;
            }
        }
    }
}
```

With `policy accept`, the same chain is refused: the kernel would accept the
packets over the rate, and VPP would drop them.

The rate and the burst reach VPP unchanged, or they are refused:

| Refused | Write instead |
|---------|---------------|
| A rate in packets, such as `10/second`. VPP would count each packet as 256 bytes, so 1000 packets a second of 1500 bytes would be held to about 170. | A rate in bytes |
| A rate that is not a multiple of 125 bytes a second. VPP holds whole kilobits. `1mbytes/second` is 1048576 bytes, so it is refused. | The error names the nearest rate below and above, such as `1048500bytes/second` |
| A burst under 65535 bytes and 7 milliseconds of the rate. A smaller one would give less than the rate, or let a large packet pass. At 125 megabytes a second, the smallest is 918868. | The error names the smallest burst, or write no burst |
| A burst so large for its rate that VPP would hold another rate. At 125 bytes a second, that is any burst above 65535. | The error names the largest burst, or write no burst |

With no burst, VPP allows one second of the rate, or the smallest burst when that
is larger, and at most 4294967295 bytes.

The term needs a chain with an input, forward, prerouting or ingress hook, in a
table of family `inet` or `ip`. It can match a protocol, one IPv4 prefix, one
port, an ICMP type and TCP flags. A port match needs a protocol in the same term.

Two kinds of packet pass without their limit when a term accepts them:

- IPv4 behind an LLC and SNAP header, an old Ethernet format. Only a host on the same
  link can send it.
- A packet that VPP decrypted for an IPsec policy without a tunnel interface. The terms see
  the packet itself, but the limit still sees the encrypted one that carried it.

Packets can also pass without their limit when another program turns on NAT in VPP, or
bridges an interface, after Ze applied the limits. The next apply finds NAT44 and the
bridge, and fails. Ze does not look for the other NAT plugins of VPP.
<!-- source: internal/plugins/firewall/vpp/limit_layout_linux.go -- frameLayouts -->
<!-- test: internal/plugins/firewall/vpp/limit_order_linux_test.go TestPacketsThatMissTheirLimitPass -->

`ze config validate` and a commit make every refusal above. These cases
fail only when the configuration is applied:

- VPP has an interface that is not a DPDK, AF_PACKET, TAP or bond interface, or a
  VLAN on one. A limit applies to every interface, and Ze does not know where VPP
  would find the packets of the others. So a tunnel or a loopback in VPP refuses
  every `limit-rate`. The error names the interface.
- VPP has a sub-interface that takes more than one VLAN: the default one, one without an
  exact match, or one for any outer VLAN id. One for VLAN id 0 is refused too. The VLANs
  that Ze creates are exact.
- An interface is in a VPP bridge or cross-connect, where the terms see its packets and
  the limits do not. Take it out, or delete the limits.
- VPP does NAT44 on an interface although no table has a chain of type `nat`. A
  VPP that kept running from an earlier configuration retains its NAT state.
  `vppctl nat44 plugin disable` removes it, and ends every NAT44 translation of
  that VPP.
- A traffic control class with a match uses the same interface, because VPP has
  one place for both. The error names the interface.
- An interface has no room for the ACLs, as described above.
- VPP runs without its policer plugin, or refuses or does not answer a request, for
  a NAT rule included.

A failed apply never leaves a term that accepts without its limit. Ze puts the
previous rules back. When it cannot, the error says that the running configuration
was lost.

After the last limit goes, up to three empty classify tables stay in VPP until it
restarts, 1 MB each. They limit nothing, and Ze uses them again for a later limit. Do not
delete them: an interface that VPP removed can still refer to one, and a later interface
with the same index could then have no limit.
<!-- source: internal/plugins/firewall/vpp/reconcile_linux.go -- undoApply -->
<!-- source: internal/plugins/firewall/vpp/limit_place_linux.go -- limitInterfaces, ipHeaderOffset -->
<!-- test: internal/plugins/firewall/vpp/limit_order_linux_test.go TestNoAcceptWithoutItsLimit, TestIPHeaderOffset -->
<!-- source: internal/plugins/firewall/vpp/classify.go -- planTerm, refusePlace, planPolicer, policerBurstMin, limitPolicer, classifyMaskMatch -->
<!-- source: internal/plugins/firewall/vpp/limit_neighbors.go -- neighborsOf, termsShareAPacket, refuseLimitsBesideNAT, refuseLimitsSharedByChains -->
<!-- source: internal/plugins/firewall/vpp/classify_linux.go -- addLimits, removeLimits, slotTakenError -->
<!-- test: internal/plugins/firewall/vpp/limit_neighbors_test.go TestVerifyLimitNeighbors, TestVerifyLimitAfterADropAndAnAccept, TestLimitBesideNAT, TestLimitsOfTwoChains -->
<!-- test: internal/plugins/firewall/vpp/limit_linux_test.go TestLimitRefusedOnAnInterfaceVPPSwitchesOrTranslates, TestLimitsRemovedAfterZeRestartedKeepTheRoot -->

## CLI

| Command | Description |
|---------|-------------|
| `show firewall ruleset \| limit name <name>` | Display the live firewall ruleset, per-term counters, and sets (with live occupancy and elements for `dynamic` and `external` sets) for a table (`kernel` backend) |
| `show firewall group` | List applied named sets with live `count` and `kernel-set` for `dynamic` and `external` sets. `\| limit name <name>` shows static or live kernel elements (including remaining `expires`) (`kernel` backend) |
| `show firewall trace <table> ...` | Evaluate a synthetic packet read-only against applied firewall rules (`kernel` and `vpp` backends) |
| `show system conntrack` | Show the kernel connection tracking table (`kernel` backend) |
| `show firewall irr` | Show the IRR list the firewall enforces for each reference |
| `show firewall irr prefix \| limit name <name>` | List the prefixes enforced for an ASN or AS-SET |
| `update irr asn <N>` | Fetch and store the IRR prefix list of an ASN (the `irr` plugin) |
| `update irr as-set <name>` | Fetch and store the IRR prefix list of an AS-SET |
| `update irr all` | Fetch every referenced list again now |
| `clear irr asn <N>` | Remove an ASN's binding and stored list |
| `clear irr as-set <name>` | Remove an AS-SET's stored list |
| `show policy address-group [<name>]` | Show sourced (`url`, `dns`, and `country`) policy address-group status, per-RIR status rows, members, and change history |
| `update policy address-group <name>` | Fetch a URL list, resolve DNS names, or refresh RIR country inputs for a sourced policy address group immediately |
| `clear policy address-group <name>` | Clear a sourced policy address group's stored members and pause automatic polling (retaining shared RIR inputs for other country groups) |

<!-- source: internal/component/firewall/yang/ze-firewall-cmd.yang -- show firewall ruleset, group, trace, system conntrack -->

`show firewall trace` reads the rules and not the router, so some matches have
no answer there. It reports such a step as `unevaluated` with the reason, and
marks the result `incomplete`. One of them is the match on the kind of the input
interface, such as `vrf`, which only Ze's own tables use: the trace has the name
of the interface, and not the kind of its device.
<!-- source: internal/component/firewall/explain.go -- evalMatch -->

## Lifecycle

The firewall component registers with ze's engine via `registry.Register`.
On boot and config reload, the reactor parses the `firewall { }` section,
loads the selected backend, and calls `Apply([]Table)`. When a reload fails, the
previous rules stay registered, and Ze applies them again if the kernel can hold others.
<!-- source: internal/component/firewall/engine.go -- answerRefusedApply -->

On a **clean** shutdown the component removes every ze-owned table (unless
`flush-on-shutdown false`; see [Clean-shutdown teardown](#clean-shutdown-teardown)),
then closes the backend. Because the firewall component owns the shared backend,
it removes every table itself, so table removal never depends on the order the
plugins stop in. `policy-routes` also withdraws its own table, with the ip rules
and routes only it knows, unless `flush-on-shutdown` is `false`. `ddos-local`
tries to withdraw its drop rule whatever the option says. A crash bypasses this path entirely, leaving tables in place.


## Related tasks

- [Apply FlowSpec](https://ze-software.net/release/master/guides/flowspec-protected-router/)
- [Group addresses](https://ze-software.net/release/master/guides/configuration-model/#address-groups)
- [Connection tracking](https://ze-software.net/release/master/guides/configuration-model/#connection-tracking-conntrack)
- [Protect the control plane](https://ze-software.net/release/master/guides/firewall/#control-plane-protection-copp)
- [Check the session](https://ze-software.net/release/master/guides/bgp-peering/#verify-the-session)


## Feature overviews

- [Firewall](https://ze-software.net/release/master/features/#feature-firewall)
- [Control Plane Policing](https://ze-software.net/release/master/features/#feature-copp)


## Implementation evidence

- [Firewall](https://ze-software.net/release/master/reference/feature-status/#feature-firewall)
- [FlowSpec-to-Firewall Bridge](https://ze-software.net/release/master/reference/feature-status/#feature-flowspec-to-firewall-bridge)
- [Connection Tracking Management](https://ze-software.net/release/master/reference/feature-status/#feature-connection-tracking-management)
- [Policy Address Groups](https://ze-software.net/release/master/reference/feature-status/#feature-policy-address-group) — This status and test coverage apply to the whole feature.
- [Control-Plane Policing (CoPP)](https://ze-software.net/release/master/reference/feature-status/#feature-control-plane-policing)


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
