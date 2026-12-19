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
| `vpp` | Linux with VPP | no | GoVPP binary API (policers, QoS egress maps, classifier sessions) |

Selection (matching the default `interface backend kernel`):

```ze
traffic {
    control {
        backend kernel;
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

An interface entry with no `qdisc` block attaches no root discipline. Once a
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
        interface eth0 {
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

Before installing its own root qdisc, the kernel backend snapshots the interface's existing one so the interface can be restored exactly. A qdisc whose parameters this backend cannot reproduce is refused rather than approximated, and the apply fails naming it (`protocol.md`).

`noqueue` is snapshotted and restored. It is the default root on every virtual interface (veth, dummy, bridge, and anything else the kernel gives no real queue), so it is the state a QoS config is most often applied *from*. It carries no reconstructable parameters, but it is the *absence* of a discipline, so it is exactly restorable: the restore deletes whatever root Ze installed rather than replacing it, which returns the interface to `noqueue`. Adding a qdisc named `noqueue` is not the inverse operation, and a snapshot restored by deletion fails closed if a caller routes it down the replace path.

Other `GenericQdisc` types (`mq`, `clsact`, ...) stay rejected: those carry state this backend cannot reproduce.
<!-- source: internal/plugins/traffic/netlink/snapshot_linux.go -- newQdiscSnapshot, tcQdiscSnapshot.restoredByDelete -->

`clsact` and `ingress` are not configurable on any backend. Neither is a root discipline: they attach at the ingress hook, they carry no classes, and that hook belongs to port mirroring and to flow sampling, which install `clsact` at `ffff:0` themselves. The `qdisc-type` enumeration offers neither, so a config naming one is refused when it is validated. Ze still names both when it reads an interface that already carries one.
<!-- source: internal/component/traffic/yang/ze-traffic-control-conf.yang -- qdisc-type -->
<!-- source: internal/plugins/iface/netlink/mirror_linux.go -- clsactQdisc -->

## Kernel Backend: Filter Priorities

The kernel keeps exactly one `tcf_proto` per (parent, priority), and that instance carries a single link-layer protocol (`tcf_chain_tp_find`, `net/sched/cls_api.c`). A second filter at the same priority with a different protocol is rejected with `EINVAL`.

Ze therefore allocates one priority per link-layer protocol: the IPv4 (`ETH_P_IP`) and IPv6 (`ETH_P_IPV6`) halves of a DSCP or protocol match get distinct priorities, as does a mark filter (`ETH_P_ALL`). With a shared priority the qdisc and class were created, the IPv4 filter was accepted, and the IPv6 filter at the same priority was refused.
<!-- source: internal/plugins/traffic/netlink/translate_linux.go -- u32FilterPair, FilterMark -->

## Live Qdisc and Class Statistics

Ze reads live queueing discipline and per-class runtime statistics (`bytes`, `packets`, `qlen`, `backlog`, `drops`, `overlimits`, and `requeues`) from the Linux kernel via netlink (`RTM_GETQDISC` and `RTM_GETTCLASS`):

```
ze show traffic control                      # Summary across all interfaces
ze show traffic control | limit name eth0 | json   # Root stats and per-class stats for eth0
ze traffic control show interface eth0       # Offline human-readable QoS + stats view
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

VPP works, but it is not supported in the first release, which supports only
the `kernel` backend. This section and the next describe the VPP backend for
those who try it.

When you run `commit now` in the configuration editor, the traffic plugin
checks the candidate before the daemon applies it. The VPP backend rejects
unsupported qdiscs and filters and names the incompatible setting.
<!-- source: internal/component/traffic/register.go -- parseAndVerifyTrafficSections -->
<!-- source: internal/plugins/traffic/vpp/verify.go -- Verify, verifyQdiscType, verifyFilter -->

| qdisc type | vpp | Notes |
|-----------|-----|-------|
| `htb` with exactly 1 class | accepted | One policer: CIR = Rate kbps, EIR = Ceil kbps (2R3C RFC 2698), bound to interface egress via `PolicerOutput`. The one class may be unfiltered: that is the interface-wide rate limit |
| `tbf` with exactly 1 class | accepted | One policer: CIR = EIR = Rate kbps (1R2C), bound to interface egress via `PolicerOutput` |
| `htb` / `tbf` with more than 1 class | accepted when EVERY class carries a `protocol` or `dscp` steering filter | Each class steers its own traffic to its own policer through the classify pipeline. Two classes may not carry the same filter type and value: their classify sessions would collide on one match key and VPP would keep the last, silently killing a class's policing |
| `htb` / `tbf` with more than 1 class, any class unfiltered | rejected | Two unfiltered classes both bind to the egress output arc and stack IN SERIES: the effective rate becomes `min(class_rates)` rather than per-class shaping |
| `htb` / `tbf` with 0 classes | rejected | No class policer rate to program; a root `rate` is kernel-only and is refused, not ignored |
| `prio` | rejected | The class-index to DSCP-value mapping needs an explicit design (deferred) |
| `hfsc` | rejected | Service-curve semantics have no VPP equivalent |
| `fq` / `sfq` / `fq_codel` | rejected | Fair-queue disciplines not available in VPP |
| `netem` | rejected | Network emulation not available in VPP |

**`protocol` and `dscp` filters are supported; `mark` is rejected.** A class may
carry `match protocol { value 6; }` or `match dscp { value 48; }`: the backend then builds per-family
(IPv4 + IPv6) classify tables, adds a session steering the match to the
class policer (`ClassifyAddDelSession.HitNextIndex` = policer index), and binds
the tables to the interface's `policer-classify` feature so only matching traffic
is policed. Protocol matches the packet at absolute frame offset 23 for IPv4
protocol and 20 for IPv6 next-header. DSCP matches the DiffServ Code Point at its
own absolute offset: IPv4 TOS byte 15 with mask 0xFC, IPv6 traffic-class bytes 14
and 15 with masks 0x0F and 0xC0. The initial fw-7 attempt matched
the wrong offset and never attached the table (silent no-op); the current
pipeline is golden-vector tested and validated against real VPP v25.10.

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
`ze/<iface>/<class>` and VPP caps names at 64 bytes. If that compound
exceeds 64 bytes, the verifier rejects the commit with a message naming
the full name and the limit so the operator can shorten the class or
interface name. No silent truncation -- two distinct classes must never
produce the same stored policer name.

<!-- source: internal/plugins/traffic/vpp/verify.go -- rejection matrix -->
<!-- source: internal/plugins/traffic/vpp/translate.go -- parameter translation -->

## VPP Backend: Operational Notes

- **VPP must be running when traffic-control config applies.** If VPP is not
  reachable, `Apply` waits up to 5 seconds for the GoVPP connection and then
  returns `vpp not connected after 5s`. The commit fails and the operator is
  expected to start VPP and retry. There is no silent fallback.
- **Rates round up.** Ze uses bps internally; VPP uses kbps. `1500 bps`
  becomes `2 kbps` at the VPP layer. Rates above approximately 4.3 Tbps
  overflow VPP's `uint32` kbps and are rejected explicitly.
- **No reconciliation by the backend.** The traffic component tracks the
  previous config and invokes `Apply` with the new full desired state on
  every reload. The backend diffs against the last applied policers and
  unbinds/deletes ones no longer referenced.
- **Interface must exist in VPP.** Names come from the config and are looked
  up via `SwInterfaceDump` each apply. An unknown interface name fails the
  apply with `interface "<name>" not present in vpp`.
- **Each VPP binary-API round trip is bounded.** govpp's own default reply
  timeout is 0, which govpp documents as disabling the timeout, and
  `Channel.ReceiveReply` has no context arm, so a wedged VPP held the apply
  indefinitely. The bound is per round trip, not per apply: an apply that
  touches many interfaces can run to request count times the deadline.

| Backend | Bounds | Environment variable | Default | Range |
|---------|--------|----------------------|---------|-------|
| `vpp` | One VPP binary-API round trip | `ze.traffic.vpp.reply-timeout` | 10s | 1s to 60s |

An out-of-range or unparseable value clamps to the range rather than disabling
the bound. The firewall backend publishes the same knob under
`ze.firewall.vpp.reply-timeout` (`docs/guide/firewall.md`), with the same
default and range.

<!-- source: internal/plugins/traffic/vpp/backend_linux.go -- Apply, WaitConnected, reconcileRemovals -->
<!-- source: internal/plugins/traffic/vpp/timeout_linux.go -- vppReplyTimeout, newGovppOps -->
<!-- source: internal/component/vpp/conn.go -- Connector.WaitConnected -->

## Failure Modes

| Symptom | Likely cause | Resolution |
|--------|-------------|------------|
| Commit fails with `<type>: not supported by backend vpp` | Config uses a qdisc/filter rejected by the vpp backend | Change the qdisc/filter to one from the accepted list, or switch to `backend kernel` |
| Commit fails with `vpp not connected after 5s` | VPP daemon not running or unreachable | Start VPP, wait for its API socket to be ready, retry commit |
| Commit fails with `interface "<name>" not present in vpp` | Interface declared in traffic-control config is unknown to VPP | Create the interface in VPP first (via the `interface` component or manually), then retry |
| Commit fails with a GoVPP reply-timeout error | VPP accepted the connection and then stopped answering, so one binary-API round trip hit `ze.traffic.vpp.reply-timeout` | Check VPP's health. Before the bound existed the apply hung instead, so a timeout here is the guard working rather than a new fault |
