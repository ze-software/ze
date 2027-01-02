# Traffic Control

Ze programs per-interface queueing disciplines, classes, and filters from a single
`traffic { control { } }` YANG section. The same config is consumed by two backends;
the operator chooses one via the `backend` leaf.

<!-- source: internal/component/traffic/register.go -- reactor wiring -->
<!-- source: internal/component/traffic/backend.go -- Backend interface, RegisterBackend, RegisterVerifier -->

## Backends

| Backend | Platform | Default | Mechanism |
|---------|----------|---------|-----------|
| `kernel` | Linux | yes | vishvananda/netlink traffic-control calls (HTB, HFSC, FQ, TBF, netem, ...) |
| `vpp` | Linux with VPP | no | GoVPP binary API (policers, classify tables and their sessions) |

Ze loads VPP's policer plugin for the VPP backend, so the commit that selects `backend vpp` can restart a
VPP that Ze started, and VPP forwards nothing until it is ready again
([VPP guide](../vpp/index.md#plugins-loaded-for-the-firewall-and-tunnels)).
<!-- source: internal/plugins/traffic/vpp/register_startup.go -- policerPluginRequired -->

Selection (matching the default `interface backend kernel`). `uplink` is an interface that you
declare under the top-level `interface` block:

```ze
traffic {
    control {
        backend kernel;
        interface uplink {
            qdisc {
                type htb;
                class fast {
                    rate 10mbit;
                    ceil 20mbit;
                }
            }
        }
    }
}
```

With VPP, pair `traffic control backend vpp` with `interface backend vpp`:

```ze
interface {
    backend vpp;
}
traffic {
    control {
        backend vpp;
        interface eth0 {
            qdisc {
                type htb;
                class fast {
                    rate 10mbit;
                    ceil 20mbit;
                }
            }
        }
    }
}
```

`traffic control backend` must match `interface backend` whenever a
`traffic control` block is configured or `backend` is set explicitly. Under
`interface backend vpp`, leaving `traffic control backend` at `kernel` is
refused at `ze config validate`, commit, reload, and daemon start with
`set traffic control backend vpp` as the fix. Under `interface backend kernel`,
setting `traffic control backend vpp` is refused with
`set traffic control backend kernel` or `set interface backend vpp` as the fix.
`ze doctor` reports these mismatches under `doctor-dataplane-mismatch`. See
[Features by Data Plane](../dataplane-features/index.md) for the full generated matrix.

<!-- source: internal/component/config/dataplane_verdict.go -- evaluateDataPlaneVerdict -->

`backend vpp` needs the VPP component, which only a build with the `ze_vpp`
tag carries. Selecting it starts that component with the traffic plugin and
orders traffic after it; `backend kernel` does not start it. In a build without
`ze_vpp`, `ze config validate`, a commit and daemon boot all refuse the config
before anything is applied:

```
config: "traffic control backend vpp" needs plugin vpp, and this build does not include it
  traffic cannot act on this setting without it, so ze refuses the config rather than run a setting that does nothing
  fix: rebuild ze with build tag ze_vpp added to its -tags list, or remove "traffic control backend vpp" from the config
```

Before this check the config passed validation and failed at apply, with
`unknown backend "vpp"` and no build tag named.

<!-- source: internal/component/traffic/register.go -- vppPlugin, backendVPP, ConfigNeeds -->
<!-- source: internal/component/config/optional_provider.go -- refuseAbsentOptionalProviders -->

An interface entry with no `qdisc` block attaches no root discipline: Ze leaves that
interface alone and limits the others. A commit that removes the block from an entry
gives the interface its original qdisc back, as a commit that deletes the entry does.
<!-- source: internal/component/traffic/config.go -- parseTrafficConfig -->
<!-- test: internal/component/traffic/start_test.go TestTrafficEntryWithNoQdiscLimitsNothing -->

Once a
`qdisc` block is present, its `type` is required, and a config that omits it is
refused naming `traffic/control/interface[<name>]/qdisc/type`.

`default-class` names the class that takes the traffic no filter classifies. It
must name a class of the same qdisc: the leaf is a YANG leafref to
`../class/name`, so a config naming a class that is not configured is refused
when it is validated or committed, with a message naming the missing class and
the classes that exist. A `default-class` naming no class used to be accepted,
and the kernel backend then ignored it in silence.

<!-- source: internal/component/traffic/yang/ze-traffic-control-conf.yang -- YANG schema -->
<!-- source: internal/component/traffic/config.go -- parseInterfaceQoS -->

## Kernel Backend: TBF Root Rate

TBF is classless on Linux. Its rate belongs to the root qdisc, not to an
invented class:

```ze
traffic {
    control {
        backend kernel
        interface uplink {
            qdisc {
                type tbf
                rate 10mbit
            }
        }
    }
}
```

For `backend kernel`, a TBF root requires `rate` and refuses `class` and
`default-class`. There is no fallback rate. A root `rate` on another qdisc type
is refused. HTB retains its class `rate` and `ceil`.

Rates in the model and readback are bits per second. Linux traffic control takes bytes per
second, so the backend divides by eight on installation and multiplies by eight
on TBF readback. Both TBF and HTB, and the ingress policer, refuse zero and
fractional-byte rates rather than truncate them. `show traffic control` reports the
TBF root as `rate-bps`; human-readable QoS formatting shows its root `rate`.

TBF's queue limit is one second of traffic in **bytes**, with a 2048-byte
minimum. Its burst is 125ms of traffic, also with a 2048-byte minimum, converted
to **scheduler ticks** for the kernel's `Buffer` field. A rate exceeding
34,359,738,360 bit/s would overflow this one-second queue's 32-bit byte limit
and is refused. A burst duration that cannot fit the scheduler's 32-bit tick
representation is also refused. These checks run at config verification and
again before dynamic subscriber apply changes the kernel.

The VPP class-policer syntax below is unchanged. VPP refuses the root `rate`
leaf at verification and apply; it never ignores it or combines it with a
class rate.

<!-- source: internal/plugins/traffic/netlink/translate_linux.go -- translateQdisc, translateClass, burstTicks -->
<!-- source: internal/plugins/traffic/netlink/verify_linux.go -- verifyDesired -->
<!-- source: internal/plugins/traffic/netlink/backend_linux.go -- ListQdiscs -->
<!-- source: internal/component/traffic/cmd/show.go -- FormatQoS -->
<!-- source: internal/component/traffic/cmd/traffic.go -- handleShowTraffic -->


## Kernel Backend: Original Qdisc Snapshot

Before Ze installs its own root qdisc on an interface, it records the one that is there. When you remove traffic control from the interface, Ze gives it back:

- **The kernel's own qdisc.** An interface that nobody configured has one, such as `noqueue` on a virtual interface or `mq` on a multi-queue card. Ze deletes its own root, and the kernel makes its default again. This needs no step from you. If you changed the sysctl `net.core.default_qdisc` in between, the interface gets the new default.
- **A qdisc you installed**, for example with `tc qdisc add` or `tc qdisc replace`. Ze installs it again with the same handle and parameters. Ze refuses one that it cannot make again: a kind it does not know in full, such as `mq` or `cake`, a classful one that has classes, which a `prio` always has, and one with another qdisc below it.

Ze also refuses either one when it has filters, because the filters would be lost. The commit then fails and names the command that gives the interface a qdisc Ze can restore, for example `tc qdisc replace dev eth0 root handle 2: fq`. In the `tc` commands on this page, `eth0` is the Linux name of the card. That command removes the classes and filters that are there.

If you changed a parameter of the kernel's own qdisc in place, with `tc qdisc change`, Ze does not keep that change.

**If you put another root qdisc in the place of Ze's**, it stays until the next commit that changes traffic control and keeps the entry of that interface. That commit records your qdisc and installs Ze's again, or fails when Ze could not restore yours. When you remove traffic control from the interface, you get yours back. If you remove it before such a commit, Ze leaves your qdisc there and removes only its own upload limit.

The upload limit of an L2TP or PPPoE session is an ingress filter with priority 200. Ze never deletes a filter that it did not install there. When another filter has that priority, whatever its kind or protocol, Ze refuses the limits of that interface before it changes anything there, and names the command that removes the filter, for example `tc filter del dev ppp0 ingress prio 200`.
<!-- source: internal/plugins/traffic/netlink/policer_linux.go -- refuseIngressFilter -->
<!-- source: internal/plugins/traffic/netlink/backend_linux.go -- keepSnapshot -->
<!-- source: internal/plugins/traffic/netlink/snapshot_linux.go -- newQdiscSnapshot, tcQdiscSnapshot.restoredByDelete -->
<!-- source: internal/plugins/traffic/netlink/backend_linux.go -- refuseClasses, refuseFilters, replaceRootFix, writeOriginal -->

The commands in Ze's errors need the iproute2 package. Ze's appliance does not have it. There, Ze installs no other root qdisc than those of traffic control, but a container that shares the host network and has the `net-admin` capability can. A reboot removes every installed one.

`clsact` and `ingress` are not configurable on any backend. Neither is a root discipline: they attach at the ingress hook, they carry no classes, and that hook belongs to port mirroring and to flow sampling, which install `clsact` at `ffff:0` themselves. The `qdisc-type` enumeration offers neither, so a config naming one is refused when it is validated. Ze still names both when it reads an interface that already carries one.
<!-- source: internal/component/traffic/yang/ze-traffic-control-conf.yang -- qdisc-type -->
<!-- source: internal/plugins/iface/netlink/mirror_linux.go -- clsactQdisc -->

## Kernel Backend: A Commit That Fails

Ze first looks at every interface that the config names. When one does not exist,
or has a qdisc that Ze could not put back later, the commit fails before Ze changed
any of them, and the error names each such interface.

Ze then programs the interfaces one by one. When the kernel refuses one, Ze puts the
config that ran before back on all of them: changed rates return, removed
interfaces are shaped again, and added ones get their original qdisc back. Ze does
this in the rollback of the commit, after the `interface` changes of the same
commit are undone, so an entry whose `os-name` the commit changed shapes its
earlier device again. A commit that another part of Ze refused is undone the same
way. The answer of the commit says how the rollback ended.

A commit that changes only the `os-name` of an interface does not move its
shaping. The device it left stays shaped until the next commit that changes
`traffic control`.

### An interface that Ze leaves out

Two kinds of interface fail a commit that changes `traffic control` and keeps their
entry: one that does not exist, and one with a qdisc that Ze could not put back
later. They fail neither a start of Ze nor a rollback. Ze then limits the other
interfaces, and `ze doctor` lists each one it left out:

| Code | The interface | What to do |
|------|---------------|------------|
| `doctor-traffic-interface-missing` | does not exist | delete its entry if it is gone for good, for example `delete traffic control interface office`, and commit |
| `doctor-traffic-interface-refused` | has a qdisc that Ze could not put back | run the `tc qdisc` command of the finding |

When the interface is back, or the command has run, Ze limits it at the next commit
that changes `traffic control`. If you have nothing else to change, delete the entry
of that interface, commit, add the entry again and commit.
<!-- source: internal/component/traffic/leave.go -- applyPresent, reportMissing -->
<!-- source: internal/component/traffic/refused.go -- reportRefused, limitLater -->

> **You do not need to restart the plugin for this.** `ze request plugin restart traffic`
> removes the limits of every L2TP and PPPoE session. The sessions stay up, and Ze
> applies their limits again as soon as the plugin runs. Until then their traffic has no
> limit. `ze doctor` lists each session that Ze could not limit again under
> `doctor-l2tp-shaper-not-applied`. The two commits above leave the sessions and their
> limits alone.
<!-- source: internal/plugins/traffic/netlink/backend_linux.go -- Close -->
<!-- source: internal/component/traffic/backend.go -- RegisterBackendObserver -->
<!-- source: internal/component/l2tp/plugins/shaper/shaper.go -- applyOwnedRates -->

### After a crash

The next start of Ze gives an interface its qdisc back when no entry names it any
more. After a start with no `traffic control` block, the first commit that adds one
does that, also when it fails and is rolled back. Until then the interface keeps its limits, unless you reboot or remove them:

- `tc qdisc del dev eth0 root` removes the limits on what the interface sends.
- `tc filter del dev eth0 ingress protocol all prio 200` removes the upload limit of a
  session, if there is one.
<!-- source: internal/component/traffic/leave.go -- restoreLeftovers -->
<!-- source: internal/component/traffic/register.go -- runEngine -->

An interface that was made again, and any interface after a reboot, gets back the
qdisc it had when Ze shaped it again. An interface that was renamed gets back the
qdisc it had before Ze.
<!-- source: internal/plugins/traffic/netlink/rename_linux.go -- followRenames -->
<!-- source: internal/plugins/traffic/netlink/backend_linux.go -- restoreOriginalLocked, ensureSnapshot -->

### A qdisc with the handle `1:0`

Ze refuses to shape an interface whose root qdisc has the handle `1:0` when it has
no record of the qdisc before it. Ze gives that handle to its own qdisc, so it
could not tell the original one. **This also refuses a root you made yourself with
`handle 1:`**, such as `tc qdisc add dev eth0 root handle 1: tbf ...`. Give your own
root another handle.

To repair it, run the command of the error, `tc qdisc del dev eth0 root`. The kernel
then uses its own qdisc there, which Ze accepts. Then commit again. If Ze refused the
qdisc when it started, do what
[An interface that Ze leaves out](#an-interface-that-ze-leaves-out) says.
<!-- source: internal/plugins/traffic/netlink/backend_linux.go -- unrecordedRootError -->
<!-- source: internal/component/traffic/leave.go -- putBack, applyPresent, undoOwedError -->
<!-- source: internal/component/traffic/register.go -- runEngine -->
<!-- source: internal/plugins/traffic/netlink/backend_linux.go -- ensureSnapshot -->

## Leaving `backend kernel`

A commit that selects another backend gives every interface its original qdisc
back. When the kernel refuses that for one, the commit goes on, and
`ze show errors` lists `doctor-traffic-left-behind` with that interface. It can
still limit traffic until you run each command of the finding. The finding names only
what is left: `tc qdisc del dev eth0 root` for the limits on what the interface sends,
and `tc filter del dev eth0 ingress protocol all prio 200` for an upload limit. Ze lists
the same finding when the traffic plugin stops, or fails to start, and cannot give an
interface back.
<!-- source: internal/component/traffic/leave.go -- reportUnrestored -->

## Kernel Backend: Filter Priorities

The kernel keeps exactly one `tcf_proto` per (parent, priority), and that instance carries a single link-layer protocol (`tcf_chain_tp_find`, `net/sched/cls_api.c`). A second filter at the same priority with a different protocol is rejected with `EINVAL`.

Ze therefore allocates one priority per link-layer protocol: the IPv4 (`ETH_P_IP`) and IPv6 (`ETH_P_IPV6`) halves of a DSCP or protocol match get distinct priorities, as does a mark filter (`ETH_P_ALL`). With a shared priority the qdisc and class were created, the IPv4 filter was accepted, and the IPv6 filter at the same priority was refused.
<!-- source: internal/plugins/traffic/netlink/translate_linux.go -- u32FilterPair, FilterMark -->

## Live Qdisc and Class Statistics

Ze reads live queueing discipline and per-class runtime statistics (`bytes`, `packets`, `qlen`, `backlog`, `drops`, `overlimits`, and `requeues`) from the Linux kernel via netlink (`RTM_GETQDISC` and `RTM_GETTCLASS`):

```
ze show traffic control                      # Summary across all interfaces
ze cli -c "show traffic control | limit name uplink | json" # Root stats and per-class stats for uplink
ze traffic control show interface uplink     # Offline human-readable QoS + stats view
```

- **Works without `traffic { control { } }` on Linux.** The `kernel` backend registers a stateless read-only `QdiscReader` at startup. Even without `traffic { control { } }` or `interface { }`, `show traffic control` reports every Linux interface with its real kernel qdisc kind and live counters.
- **Configured class names on HTB/HFSC.** When `traffic { control { } }` programs classes, readback labels each kernel class with its configured Ze class name. Unmanaged classes fall back to their kernel class handle (such as `1:1`). HTB class rates convert from bytes/s to bits/s (`rate-bps`, `ceil-bps`).
- **Prometheus `/metrics` export.** When `telemetry { prometheus { enabled true; } }` is active, a 1-second push collector runs independently of `netdata.enabled` and `traffic { control { } }`. It exports 7 `ze_traffic_qdisc_*` `GaugeVec` series (`interface`, `qdisc`, `handle`) and 7 `ze_traffic_class_*` `GaugeVec` series (`interface`, `qdisc`, `class`, `handle`). Stale label tuples are removed when interfaces or classes disappear.
- **VPP omits queue stats.** VPP has no Linux egress qdisc queue (`qlen`/`backlog`/`requeues`). Under `backend vpp`, `show traffic control` keeps configured qdisc types and class names, and omits `stats`. Prometheus emits no `ze_traffic_qdisc_*` or `ze_traffic_class_*` series rather than fake zeros.

<!-- source: internal/component/traffic/backend.go -- QdiscReader, RegisterReader, ReadQdiscs, ReadAllQdiscs -->
<!-- source: internal/component/traffic/metrics.go -- newStatsGaugeSet, qdiscMetricsPoller -->
<!-- source: internal/component/traffic/cmd/traffic.go -- handleShowTraffic, buildTrafficDetail, buildTrafficSummaryRow -->
<!-- source: internal/component/traffic/cmd/show.go -- FormatQoS, formatStatsLine -->
<!-- source: internal/plugins/traffic/netlink/backend_linux.go -- readOnlyReader, ListQdiscs, ListAllQdiscs, extractQdiscStats -->
<!-- source: internal/plugins/traffic/vpp/backend_linux.go -- ListQdiscs, ListAllQdiscs -->

## VPP Backend: Compatibility Matrix

When you run `commit now` in the configuration editor, the traffic plugin
checks the candidate before the daemon applies it. The VPP backend rejects
unsupported qdiscs and filters and names the incompatible setting.
<!-- source: internal/component/traffic/register.go -- parseAndVerifyTrafficSections -->
<!-- source: internal/plugins/traffic/vpp/verify.go -- Verify, verifyQdiscType, verifyFilter -->

| qdisc type | vpp | Notes |
|-----------|-----|-------|
| `htb` with exactly 1 class | accepted | One policer: CIR = Rate kbps, EIR = Ceil kbps (2R3C RFC 2698), bound to interface egress via `PolicerOutput`. The one class may be unfiltered: that is the interface-wide rate limit |
| `tbf` with exactly 1 class | accepted | One policer: CIR = Rate kbps with no excess rate or burst (1R2C), bound to interface egress via `PolicerOutput` |
| `htb` / `tbf` with more than 1 class | accepted when EVERY class carries a `protocol` or `dscp` steering filter | Each class steers its own traffic to its own policer through the classify pipeline. Two classes may not carry the same filter type and value: their classify sessions would collide on one match key and VPP would keep the last, silently killing a class's policing |
| `htb` / `tbf` with more than 1 class, any class unfiltered | rejected | Two unfiltered classes both bind to the egress output arc and stack IN SERIES: the effective rate becomes `min(class_rates)` rather than per-class shaping |
| `htb` / `tbf` with 0 classes | rejected | No class policer rate to program; a root `rate` is kernel-only and is refused, not ignored |
| `prio` | rejected | VPP has no priority scheduler, and a DSCP remark in its place would do something else than the config says |
| `hfsc` | rejected | Service-curve semantics have no VPP equivalent |
| `fq` / `sfq` / `fq_codel` | rejected | Fair-queue disciplines not available in VPP |
| `netem` | rejected | Network emulation not available in VPP |

**`protocol` and `dscp` filters are supported; `mark` is rejected.** A class may
carry `match protocol { value 6; }` or `match dscp { value 48; }`: the backend then builds per-family
(IPv4 + IPv6) classify tables, adds a session steering the match to the
class policer (`ClassifyAddDelSession.HitNextIndex` = policer index), and binds
the tables to the interface's `policer-classify` feature so only matching traffic
is policed. The match works on a VLAN sub-interface too, with one tag or two.
<!-- source: internal/plugins/traffic/vpp/classify_linux.go -- applyInterfaceClassify, steeringsInFrame -->

What to expect of a class with a match:

- **It limits the packets that arrive on the interface.** A class with no match
  limits those that leave it. With `backend kernel`, both limit what leaves.
- **A packet goes to one class.** When it matches a `protocol` class and a `dscp`
  class, the `protocol` class takes it.
- **`default-class` takes every IP packet that no match took.** Without it, such a
  packet is not limited.
- **A firewall `limit-rate` term excludes it.** Both need the one policer table an
  interface has for IPv4, so the commit that adds the second fails and names the
  interface.
- **A commit that changes the classes leaves a short gap.** The interface is not
  limited between the removal of the old tables and the bind of the new ones.
<!-- source: internal/plugins/traffic/vpp/classify_linux.go -- defaultClassSteerings, groupSteeringsByMask, bindClassify, slotTakenError -->

A DSCP filter polices DSCP-matched traffic. It is not a QoS remark: the
record/map/mark pipeline cannot police, so it is not the mechanism here.

| filter type | vpp | Notes |
|------------|-----|----------|
| `protocol` | accepted | Per-family classify tables bound to `policer-classify`; only matching traffic is policed. Values 0-255. |
| `dscp` | accepted | Same pipeline, matching the DiffServ Code Point. Values 0-63. |
| `mark` | rejected | VPP's classifier matches packet-header bytes, not Linux SKB metadata. `SET_METADATA` stores an opaque value for a downstream graph node, not a persistent packet mark. |
<!-- source: internal/plugins/traffic/vpp/verify.go -- verifyFilter, errFilterMarkNotSupportedByBackend -->

Rate limiting without filters is still useful for single-rate use:
one HTB or TBF class with rate/ceil values becomes one VPP policer
on interface egress that enforces the operator's rate. Multi-class steering is
supported when EVERY class on the interface carries a `protocol` or `dscp`
filter: the classes then share chained classify tables and each gets its own
policer. A multi-class config with one unfiltered class is rejected.
<!-- source: internal/plugins/traffic/vpp/verify.go -- verifyInterface, the multi-class steering rule -->

Policer name length: the backend composes a VPP policer name as
`ze/<iface>/<class>`, and VPP lists at most 63 bytes of a name back. If that
compound exceeds 63 bytes, the verifier rejects the commit with a message naming
the full name and the limit so the operator can shorten the class or
interface name. No silent truncation -- two distinct classes must never
produce the same stored policer name.

<!-- source: internal/plugins/traffic/vpp/verify.go -- rejection matrix -->
<!-- source: internal/plugins/traffic/vpp/translate.go -- parameter translation -->

## VPP Backend: Operational Notes

- **Commits while VPP is disconnected are recorded, not refused.** If VPP is not
  connected when `Apply` runs, the VPP backend returns `traffic.ErrBackendNotReady`
  immediately without waiting. Ze records the desired configuration, raises
  `doctor-traffic-pending`, and applies it automatically once VPP connects (via
  `iface.FollowDataplaneRestored`). There is no silent fallback to the kernel
  backend. Verify still runs at commit time while VPP is disconnected.
- **Rates round up.** Ze uses bps internally; VPP uses kbps. `1500 bps`
  becomes `2 kbps` at the VPP layer. Rates above approximately 4.3 Tbps
  overflow VPP's `uint32` kbps and are rejected explicitly.
- **Ze removes what the config no longer has.** Each commit takes the policers
  and classify tables of deleted classes out of VPP. The first apply after Ze
  starts removes those an earlier Ze left there, and then creates the configured
  ones. The interfaces are not limited in between.
  When VPP refuses to remove a class, the commit fails and Ze puts the previous
  config back.
<!-- source: internal/plugins/traffic/vpp/backend_linux.go -- cleanupStartupOrphans, reconcileRemovals -->
- **Leaving `backend vpp` removes its limits from VPP.** This holds for a commit
  that deletes the `traffic control` block and for one that selects another
  backend. When VPP does not answer in 5 seconds, the commit goes on, and `ze show errors`
  lists `doctor-traffic-left-behind`: if that VPP still runs, it can still limit
  traffic until you restart it.
<!-- source: internal/component/traffic/leave.go -- emptyBackend, reportLeftBehind -->
- **Interface must exist in VPP.** Names come from the config and are looked
  up via `SwInterfaceDump` each apply. An unknown interface name fails the
  apply with `interface "<name>" not present in vpp`.
- **Each VPP binary-API round trip is bounded.** govpp's own default reply
  timeout is 0, which govpp documents as disabling the timeout, and
  `Channel.ReceiveReply` has no context arm, so a wedged VPP held the apply
  indefinitely. This bound is per round trip.
- **A commit waits at most 8 seconds for VPP.** So does the apply after a VPP restart,
  and so does a rollback. The rollback of a commit that changed the backend waits at
  most 13 seconds: 5 to empty the new backend, and 8 to give the earlier one its
  config. A commit on a VPP that stays silent fails with
  `the dataplane did not take the config within 8s`. The apply at the start of Ze has
  only the bound per round trip.
<!-- source: internal/component/traffic/leave.go -- programTimeout, emptyTimeout, applyWithin -->

| Backend | Bounds | Environment variable | Default | Range |
|---------|--------|----------------------|---------|-------|
| `vpp` | One VPP binary-API round trip | `ze.traffic.vpp.reply-timeout` | 10s | 1s to 60s |

An out-of-range or unparseable value clamps to the range rather than disabling
the bound. The firewall backend publishes the same knob under
`ze.firewall.vpp.reply-timeout` (`docs/guide/firewall.md`), with the same
default and range.

<!-- source: internal/plugins/traffic/vpp/backend_linux.go -- Apply, reconcileRemovals -->
<!-- source: internal/plugins/traffic/vpp/timeout_linux.go -- vppReplyTimeout, newGovppOps -->
<!-- source: internal/component/traffic/reapply.go -- CodeDoctorTrafficPending, ReapplyBackend -->

## Failure Modes

| Symptom | Likely cause | Resolution |
|--------|-------------|------------|
| Commit fails with `<type>: not supported by backend vpp` | Config uses a qdisc/filter rejected by the vpp backend | Change the qdisc/filter to one from the accepted list, or switch to `backend kernel` |
| `ze show doctor` reports `doctor-traffic-pending` | VPP daemon is not connected yet; Ze recorded the configuration and will apply it when VPP connects | Check the VPP findings in `ze show doctor` and verify Ze can start VPP (`sudo ze install systemd` on systemd hosts, or `CAP_NET_ADMIN`/`CAP_NET_RAW` for direct exec) |
| Commit fails with `interface "<name>" not present in vpp` | Interface declared in traffic-control config is unknown to VPP | Create the interface in VPP first (via the `interface` component or manually), then retry |
| Commit fails with `interface <name> already has a policer classify table that is not traffic control's` | A firewall `limit-rate` term, or another program, holds the table VPP keeps for the interface | Delete the `match` of the classes of that interface or the `limit-rate` terms of the firewall. When another program holds the table, remove it there |
| Commit fails with `remove the previous classes:` and an error from VPP | VPP refused to unbind or delete a policer or classify table of a class the commit removes | The previous config still runs, or the `Rollback` line of the answer says what Ze did to put it back. Correct what the VPP error names, then commit again |
| Commit fails with a GoVPP reply-timeout error | VPP accepted the connection and then stopped answering, so one binary-API round trip hit `ze.traffic.vpp.reply-timeout` | Check VPP's health. Before the bound existed the apply hung instead, so a timeout here is the guard working rather than a new fault |


## Related tasks

- [Configure a link](https://ze-software.net/release/master/guides/configuration-model/#interface-configuration) — Set interface properties and addresses.
- [Account for traffic](https://ze-software.net/release/master/guides/traffic-usage/) — Track bytes on selected interfaces.
- [Inspect traffic](https://ze-software.net/release/master/guides/command-reference/#show-traffic-stat) — Read current traffic counters.


## Feature overview

- [Traffic Control](https://ze-software.net/release/master/features/#feature-traffic-control) — Apply shaping and queue settings to network traffic.


## Implementation evidence

- [Traffic Control Lifecycle](https://ze-software.net/release/master/reference/feature-status/#feature-traffic-control-lifecycle) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
