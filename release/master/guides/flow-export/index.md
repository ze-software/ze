# Flow Export

<!-- source: internal/plugins/flowexport/exporter.go -- newExporter, collectorState, ProtocolEncoder, per-collector senders -->
<!-- source: internal/plugins/flowexport/yang/ze-flowexport-conf.yang -- YANG config -->
<!-- source: internal/plugins/flowexport/cmd_show.go -- ze-flowexport:show-flow-export RPC -->
<!-- source: internal/plugins/flowexport/metrics.go -- ze_flowexport_* Prometheus metrics -->

Ze exports interface counters and per-flow records to external collectors over
UDP. The `flowexport` component is a registered component: it loads only when a
`flow-export { }` section is present in the config. Counter polling is driven by
the interface rate tracker's snapshot callback; per-flow records come from
packet sampling and from periodic conntrack table dumps.

Because counter export consumes the interface rate tracker, configuring
`flow-export { }` automatically pulls in the interface plugin (a registered
dependency). You do not need to add a separate `interface { }` section just to
get counter datagrams flowing.

Three export protocols are supported, selected per collector:

| Protocol | Reference | Carries |
|----------|-----------|---------|
| `sflow` | sFlow v5 | Interface counters, packet samples (flow samples) |
| `netflow9` | NetFlow v9 (RFC 3954) | Interface counters, per-flow records (template-based) |
| `ipfix` | IPFIX (RFC 7011) | Interface counters, per-flow records (template-based) |

## Configuration

All flow export configuration lives under a single `flow-export { }` section.

### Collectors

A collector is an export endpoint. Each collector names one protocol; you may
configure several collectors at once (for example one sFlow and one IPFIX).

| Field | Default | Description |
|-------|---------|-------------|
| `name` | - | Collector name (list key) |
| `address` | - | Collector IP address (mandatory) |
| `port` | 6343 | Collector UDP port |
| `protocol` | - | `sflow`, `netflow9`, or `ipfix` (mandatory) |
| `polling-interval` | 20 | Maximum time between two counter polls, in seconds (1-3600). Snapshots arrive once a second, so Ze polls from one second before the interval ends |
| `template-refresh` | 600 | Template refresh interval in seconds, NetFlow v9 / IPFIX (1-86400) |
| `sub-agent-id` | 0 | sFlow sub-agent identifier. Every sflow collector exports every interface, so all sflow collectors MUST name the same value |
| `observation-domain` | 0 | IPFIX / NetFlow v9 observation domain ID |
| `agent-address` | - | sFlow agent address (the device's own stable IP, for example a loopback). Mandatory for `sflow`. `0.0.0.0` and `::` are refused, and all sflow collectors MUST name the same address. Ze compares the parsed addresses, so `2001:db8::1` and `2001:DB8:0::1` are one address. Ze logs a warning when no interface of the default network instance holds the address, or when the router has more than one routed interface and the address is not on a loopback or dummy interface |
| `source-address` | (required) | Local source IP for the collector's UDP socket, or `auto` (`0.0.0.0` and `::` are refused) |
| `max-datagram-size` | 464 | Maximum UDP payload bytes, including protocol padding (464-1400) |
<!-- source: internal/plugins/flowexport/yang/ze-flowexport-conf.yang -- collector -->

The default reserves IPv6 and UDP headers within a 512-byte packet when the
path MTU is unknown. Raise it only when the path MTU is known, after subtracting
all IP, UDP and tunnel headers. Encoders split batches or cap sampled headers
to this bound. Oversized sends return an error.
<!-- source: internal/plugins/flowexport/sender.go -- DatagramSizeDefault, Sender.Send -->

sFlow uses expanded counter and flow samples for every interface, preserving
full-width interface indexes without mixing compact and expanded formats.
<!-- source: internal/plugins/flowexport/sflow/counter.go -- writeCounterSample -->
<!-- source: internal/plugins/flowexport/sflow/flow.go -- writeFlowSample -->

An sFlow counter collector:

```ze
flow-export {
    collector edge-sflow {
        address 192.0.2.10;
        port 6343;
        source-address auto;
        protocol sflow;
        polling-interval 20;
        sub-agent-id 0;
        agent-address 198.51.100.1;
    }
}
```

The agent address is how a collector tells this router from every other
agent. sFlow v5 asks a router with several routed interfaces to use a loopback
address, which does not go away when one interface goes down. When the plugin
applies the config, it compares the address with the router's interfaces and
logs a warning that names the fix:

```
flow-export: sflow agent-address 203.0.113.1 is on routed interface eth0, not on a loopback interface. ...
flow-export: sflow agent-address 198.51.100.1 is not configured on any interface of the default network instance. ...
```

A dummy interface counts as a loopback, so
`create interface dummy name agent0 address 198.51.100.1/32` silences both.
The warning never refuses the config: the export runs either way.
<!-- source: internal/plugins/flowexport/sflow/agent_address.go -- classifyAgentAddress, agentAddressAdvice -->

A NetFlow v9 collector plus an IPFIX collector on the same device:

```ze
flow-export {
    collector nf9 {
        address 192.0.2.20;
        port 2055;
        source-address auto;
        protocol netflow9;
        polling-interval 30;
        template-refresh 600;
        observation-domain 1;
    }
    collector ipfix {
        address 192.0.2.21;
        port 4739;
        source-address auto;
        protocol ipfix;
        polling-interval 30;
        template-refresh 600;
        observation-domain 1;
    }
}
```

<!-- source: internal/plugins/flowexport/exporter.go -- exportEpoch -->

NetFlow v9 `sysUpTime`, with the `FIRST_SWITCHED` and `LAST_SWITCHED` of
each flow record, and the sFlow v5 datagram `uptime` count the milliseconds
since the router booted, read from the Linux boot clock (`CLOCK_BOOTTIME`).
A config reload or a daemon restart does not restart them; only a reboot
does. Both fields are 32 bits wide, so they wrap after about 49.7 days of
uptime, as the formats define. IPFIX carries absolute times instead. When
the boot clock cannot be read, which happens only off Linux, the exporter
counts from its own start and logs `doctor-flowexport-boot-clock-unread`.
`ze doctor` reports the same warning, with its fix, for a config that names
a collector.

### Sampling

Packet sampling uses the Linux `tc sample` action plus the kernel `psample`
module and exports sampled packet headers as sFlow flow samples. For each
sampled interface, Ze reports `sample_pool` as a per-source accumulated rate
estimate that wraps modulo `2^32`. It never saturates at `0xFFFFFFFF`, which
sFlow v5 reserves for an unavailable counter, and resets with `sequence_number`
when the encoder restarts.
<!-- source: internal/plugins/flowexport/sflow/flow_adapter.go -- FlowEncoder.EncodeFlowSample, sourceState -->

What a collector receives for a sampled packet:

| Case | What the sample says |
|------|----------------------|
| Ethernet interface | The Ethernet frame (`header_protocol` 1). `frame_length` and `stripped` count the 4 octets of the frame check sequence, which the network card removed |
| WireGuard, tun, PPP, IPIP, SIT or GRE interface | The IP packet (`header_protocol` 11 for IPv4, 12 for IPv6), with nothing stripped. Any other packet on these interfaces, such as MPLS, is not exported |
| Interface of another link type, such as InfiniBand | Nothing. Ze logs `flow-export: tc sample setup failed` with the name of the interface, and `ze show errors` lists it under `doctor-flowexport-sampling-setup-failed` |
| Frame with a VLAN tag | The frame without its outer tag, and a `frame_length` without the 4 octets of that tag. Linux removes the tag before it samples the frame, and does not tell Ze the VLAN |
| Receive offload (GRO) is on | One packet as long as all the frames Linux merged, which can be far longer than the MTU. The rate then counts merged packets, not frames. Set `offload { gro false; }` on the interface to sample frames as they arrived, at a cost in CPU time. A network card can also merge frames itself (LRO), which `lro false` turns off |

`drops` counts the samples that Linux took and Ze did not receive, and
`sample_pool` counts the packets they stood for. Linux numbers the samples of a
`group`, not of an interface, so Ze can count drops only for an interface that is
alone in its group. Interfaces that share a group, as they do with the default,
report 0, and their `sample_pool` leaves out the packets of lost samples. **Give each sampled interface its own `group` to see its drops.**
Use a group that no other program on the host samples into. From the first sample
of another program in the group, Ze can no longer tell whose samples are lost, and
`drops` keeps the value it had until the next flow-export reload. When Linux takes
samples on several CPUs, two of them can arrive in the wrong order. `drops` then
counts the late one, and leaves out the next loss to correct it.
<!-- source: internal/plugins/flowexport/sampling_source.go -- groupSequence, samplingWorker.flowSample -->

An interface that is deleted and created again, such as a PPP interface that
reconnects, is sampled again when it comes back. An interface that does not exist
yet is sampled when it appears. Neither needs a reload. A flow-export reload stops
sampling for a moment, and then samples with the new settings. When another part of
Ze refuses the commit, flow export goes back to the settings it had.
<!-- source: internal/plugins/flowexport/sampling_worker.go -- samplingWorker.linkChanged -->
<!-- source: internal/plugins/flowexport/register.go -- exporterRun.activate -->

Linux gives Ze only the low 16 bits of the interface index. Ze finds the whole
index among the interfaces it samples into the same `group`. If the indexes of two
of them differ by a multiple of 65536, Ze cannot tell which one a sample is from and
does not export it: give each of the two interfaces its own `group`.
<!-- source: internal/plugins/flowexport/sampling_source.go -- samplingWorker.ownLink -->

Ze also exports the samples that another program takes on the same host, such as
Open vSwitch, when it can tell their interface. A packet that the other program
samples as it leaves is exported under the interface it leaves by. Its input is the
interface it arrived on, or 0 when the host sent it or Ze cannot tell. Open vSwitch
gives a probability in place of a rate, and Ze exports the nearest whole 1-in-N rate.
<!-- source: internal/plugins/flowexport/sampling_source.go -- samplingWorker.foreignLink, samplingWorker.otherEnd -->
<!-- source: internal/plugins/flowexport/sampling/psample.go -- rateOfProbability -->

Because packet sampling installs a Linux kernel traffic-control filter,
configuring `flow-export sampling` under `interface backend vpp` is refused at
`ze config validate`, commit, reload, and daemon start (and reported by
`ze doctor` under `doctor-dataplane-mismatch`), with the fix
`set interface backend kernel`.
<!-- source: internal/plugins/flowexport/register.go -- samplingDataPlaneInUse -->

| Field | Default | Description |
|-------|---------|-------------|
| `name` | - | Interface to sample (list key) |
| `rate` | - | Sampling rate, 1-in-N packets (1-1000000) |
| `trunc-size` | 128 | Bytes of each sampled packet header to capture (64-1500) |
| `group` | 1 | psample group ID (1-2147483647). Use one group per interface to count its drops |

Here `uplink` is an interface that you declare under `interface`:

```ze
flow-export {
    sampling {
        interface uplink {
            rate 1024;
            trunc-size 128;
            group 1;
        }
    }
}
```

When Ze cannot read a sample from Linux, or cannot tell its interface or its
header, collectors do not receive it. Ze logs
`flow-export could not read a packet sample from Linux` with the last cause, the
fix and the number of failed reads: at the first failure, then at most once a
minute, and when sampling stops if some failures are not told yet. Run
`ze show errors` to see the same failures, under
`doctor-flowexport-sample-read-failed`.
<!-- source: internal/plugins/flowexport/sampling_worker.go -- readFailures -->

### Conntrack

Conntrack-based per-flow records are exported via NetFlow v9 and IPFIX. The
exporter walks the conntrack table on a fixed interval and emits one record per
tracked flow.

Flow export also listens for the kernel's connection teardown events to capture
flows that end between dumps. If the kernel refuses that subscription, flow
export continues with periodic dumps. Run `ze show warnings` to see the
reason under `doctor-flowexport-conntrack-destroy-unavailable`. Flows that
start and end between dumps may be missed while that warning is active.
<!-- source: internal/plugins/flowexport/conntrack_worker.go -- conntrackWorker.Start, conntrackWorker.Stop -->
<!-- source: internal/plugins/flowexport/register.go -- exporterRun.activate -->

The Linux kernel conntrack table sees none of the flows VPP forwards. Setting
`flow-export conntrack enabled true` under `interface backend vpp` is refused at
`ze config validate`, commit, reload, and daemon start (and reported by
`ze doctor` under `doctor-dataplane-mismatch`), with the fix
`set interface backend kernel` or turning conntrack export off. Counter-only
flow export (with neither sampling nor conntrack records enabled) commits on
both `kernel` and `vpp`. See [Features by Data Plane](../dataplane-features/index.md).
<!-- source: internal/plugins/flowexport/register.go -- conntrackDataPlaneInUse -->
<!-- source: internal/component/config/dataplane_verdict.go -- evaluateDataPlaneVerdict -->

| Field | Default | Description |
|-------|---------|-------------|
| `enabled` | false | Export per-flow records from the conntrack table |
| `active-timeout` | 60 | Seconds between conntrack table dumps (1-3600) |
| `recent-flow-ring` | 4096 | Capacity of the recent-flow ring in flow records (64-65536). Allocated only when `enabled` is true. Feeds `show flow recent` and on-box DDoS characterization |
<!-- source: internal/plugins/flowexport/yang/ze-flowexport-conf.yang -- conntrack -->

```ze
flow-export {
    conntrack {
        enabled true;
        active-timeout 60;
        recent-flow-ring 4096;
    }
}
```

### Enrichment

Flow records can be enriched from the BGP RIB. With `bgp true`, the exporter
consumes the RIB best-change event and attaches the next-hop for each flow's
destination prefix.

| Field | Default | Description |
|-------|---------|-------------|
| `bgp` | false | Enrich flow records with the BGP next-hop |

```ze
flow-export {
    enrichment {
        bgp true;
    }
}
```

The BGP RIB is the `bgp-rib` plugin, which only a build with the `ze_bgp` tag
carries. Turning `bgp true` on starts it when the build has it, even with no
`bgp {}` block; with enrichment off, flow export never starts it. A build
without `ze_bgp` still runs flow export, and refuses `bgp true` at
`ze config validate`, at commit, at daemon start and at SIGHUP reload, before
any plugin starts. The refusal names the setting, says why, and gives the fix
on its own line. `ze config validate` prints:

```
configuration invalid: flow.conf

Errors:
  config: "flow-export enrichment bgp true" needs plugin bgp-rib, and this build does not include it
  flow-export cannot act on this setting without it, so ze refuses the config rather than run a setting that does nothing
  fix: rebuild ze with build tag ze_bgp added to its -tags list, or remove "flow-export enrichment bgp true" from the config
```

Set `bgp false` (or leave the leaf out) to run flow export on that build.
Before this refusal existed, such a build accepted the setting and the exporter
silently received no RIB data.

<!-- source: internal/plugins/flowexport/register.go -- ConfigNeeds, bgpRIBPlugin -->
<!-- source: internal/component/config/optional_provider.go -- refuseAbsentOptionalProviders, unmetNeedMessage -->

## Operational Command

`show flow export` reports per-collector export statistics. Without a pipe it
lists every collector; with `| limit name <collector>` it returns that one
collector, or an error if the name is not configured. When no `flow-export`
section is configured the command returns `{"status": "not-configured"}`.

```
ze cli -c 'show flow export | json'
```

The `| json` pipe asks for that shape. Without it the answer is rendered in the
format `environment cli format default` names, whose registered value is `text`.

```json
{
  "collectors": [
    {
      "name": "edge-sflow",
      "address": "192.0.2.10",
      "port": 6343,
      "protocol": "sflow",
      "datagrams-sent": 1842,
      "bytes-sent": 1325760,
      "errors": 0,
      "sequence": 1842,
      "last-export-time": 1748430000
    }
  ]
}
```

| Field | Description |
|-------|-------------|
| `name` | Collector name |
| `address` | Collector IP address |
| `port` | Collector UDP port |
| `protocol` | Export protocol |
| `datagrams-sent` | UDP datagrams sent to this collector |
| `bytes-sent` | Total bytes sent to this collector |
| `errors` | Send errors |
| `sequence` | Shared collector sequence: successful data records for IPFIX, successful packets for NetFlow v9, generated datagrams for sFlow |
| `last-export-time` | Unix timestamp of the most recent successful counter poll (omitted before the first successful poll) |

The command answers structured data, rendered in the format
`environment cli format default` names. The registered value is `text`. The full
set of pipe operators selects another one.

Datagram and byte totals include successfully sent templates and any packets
sent before a later error in the same batch. A failed template blocks its data
batch until a subsequent template attempt succeeds. Counter and flow exporters
share the sequence; a configuration reload creates a new transport session.
<!-- source: internal/plugins/flowexport/exporter.go -- collectorState.recordSent, notifySnapshot, exportFlows, status -->

### Recent Flows

`show flow recent` returns recent conntrack flow records from the bounded
recent-flow ring, under `flows`, ordered oldest to newest up to the configured
`recent-flow-ring` capacity. Without a pipe it lists all records currently in
the ring. With `| limit dst <prefix>` it filters to flows whose destination falls
inside that CIDR prefix or bare IP address (treated as `/32` or `/128`).

```
ze cli -c 'show flow recent'
ze cli -c 'show flow recent | limit dst 203.0.113.0/24 | json'
```

When no `flow-export` section is configured, the command returns
`{"status": "not-configured"}`. The ring is populated only while
`flow-export conntrack enabled true` is active. Each record contains `src-addr`,
`dst-addr`, `src-port`, `dst-port`, `protocol`, `bytes`, `packets`, `tcp-state`,
`first-ms`, and `last-ms`, plus `src-as` and `dst-as` when non-zero.
<!-- source: internal/plugins/flowexport/cmd_show.go -- handleShowFlowRecent, renderFlow -->

## Prometheus Metrics

The component registers the following metrics:

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `ze_flowexport_datagrams_total` | counter | collector, protocol | Flow export datagrams sent |
| `ze_flowexport_bytes_total` | counter | collector, protocol | Flow export bytes sent |
| `ze_flowexport_errors_total` | counter | collector, protocol | Flow export send errors |
| `ze_flowexport_samples_total` | counter | interface | Packet samples received and exported |
| `ze_flowexport_flows_total` | counter | collector | Per-flow records exported |
| `ze_flowexport_flows_active` | gauge | - | Conntrack flows currently tracked for export |
| `ze_flowexport_recent_ring_drops` | gauge | - | Recent-flow ring entries overwritten before a reader reads them (cumulative) |
<!-- source: internal/plugins/flowexport/metrics.go -- BindMetrics -->

## Limitations

- **BGP enrichment** attaches next-hop, origin AS, and the AS path from the RIB
  best-change event to flow records. Full-table replay events omit the AS data
  (the stored best-path record does not keep the AS-path handle); those entries
  are corrected by the next incremental best-path change.
- **Extended sFlow `if_counters`.** ifType, ifIndex, status, octet/packet/
  error/discard counters, promiscuous mode, ifSpeed, ifDirection (duplex), and
  inbound multicast packets are populated. ifSpeed and ifDirection come from
  sysfs (`/sys/class/net/<if>/speed` and `/duplex`) and read zero / unknown for
  virtual or down links, where the kernel does not report them. Outbound
  multicast, broadcast and unknown-protocol counts carry `0xFFFFFFFF`, the
  unavailable-counter value: Linux does not expose these counters through
  `rtnl_link_stats64`. IPFIX packet totals use the original 64-bit receive and
  transmit counts, without the sFlow sentinels.
  <!-- source: internal/plugins/flowexport/register.go -- interfaceCountersFrom -->
  <!-- source: internal/plugins/flowexport/ipfix/data.go -- writeCounterRecord -->
- **Conntrack export combines periodic dumps with destroy events.** Records
  are emitted on each table dump (`active-timeout`), and a
  `NFNLGRP_CONNTRACK_DESTROY` netlink multicast listener exports each torn-down flow's
  residual counters immediately, so flows that begin and end between two dumps
  are not lost. The destroy listener needs `CAP_NET_ADMIN` and the
  `nf_conntrack_netlink` module; without them the worker logs that it is
  running in dump-only mode and continues with the periodic path alone.
- **Sampling requires Linux with `CAP_NET_ADMIN` and the kernel `psample`
  module.** On platforms without these, the sampling worker degrades and no
  flow samples are produced.

## Scale: conntrack vs sampling

Conntrack per-flow export gives **exact** per-flow accounting and suits edge /
moderate scale (up to low-thousands of new flows per second). Its cost scales
with flow **churn**: the delta tracker holds one entry per recently-seen flow,
the kernel table dump serializes every tracked flow over netlink each
`active-timeout`, and the destroy-event socket must keep up with the teardown
rate. A torn-down flow's tracking state is reclaimed within a few seconds of its
destroy event (or at `2 × active-timeout` if the event is missed), so memory is
bounded by `churn × residency`. Raising `active-timeout` on a busy device
lengthens residency for any flow whose destroy event is missed, so keep it
modest under high churn.

For **high-rate** links (100G internet mix, tens of thousands to millions of new
flows per second), do **not** rely on conntrack per-flow export: the table dump,
the destroy-event rate, and the export bandwidth all become bottlenecks. Use
**packet sampling** instead (`sampling { }`, sFlow flow samples), whose cost is
independent of flow rate because it processes only 1-in-N packets. Sampling is
the scalable mechanism for line-rate flow visibility; conntrack export is for
exact accounting where flow rates are modest.

## Security

The export protocols (sFlow, NetFlow v9, IPFIX) are unencrypted UDP and carry
no authentication. Run flow export over a dedicated management VLAN, and keep
the collector endpoints off any untrusted path.


## Related tasks

- [Select a source address](https://ze-software.net/release/master/guides/configuration-model/#outbound-source-address) — Bind an outgoing connection to a local IP.
- [Connection tracking](https://ze-software.net/release/master/guides/configuration-model/#connection-tracking-conntrack) — Choose helpers and tune the connection table.
- [Account for traffic](https://ze-software.net/release/master/guides/traffic-usage/) — Track bytes on selected interfaces.


## Feature overview

- [Flow Export](https://ze-software.net/release/master/features/#feature-flow-export) — Send sampled packets or connection records to a collector.


## Implementation evidence

- [Flow Export](https://ze-software.net/release/master/reference/feature-status/#feature-flow-export) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
