# Traffic Usage

<!-- source: internal/plugins/trafficusage/monitor.go -- reconcile, lifecycle, poller -->
<!-- source: internal/plugins/trafficusage/yang/ze-traffic-usage-conf.yang -- traffic-usage config -->
<!-- source: internal/plugins/trafficusage/show.go -- ze-trafficusage:show-traffic-usage RPC -->
<!-- source: internal/plugins/trafficusage/metrics.go -- ze_traffic_usage_* Prometheus metrics -->

Ze accounts per-(port, protocol) and, optionally, per-IP byte totals on
operator-selected interfaces using eBPF programs attached via TCX. The counters
are exported as Prometheus metrics and viewed with `show traffic usage`. The
`trafficusage` plugin loads only when a `traffic { usage { } }` section is present in
the config.

Traffic usage is **monitoring only**. The eBPF programs read packet headers and
update counters; they never drop, redirect, or modify traffic, and they leave
each packet to the programs and tc filters that follow them on the interface, so
a traffic-control policer, an sFlow sampler or a mirror on the same interface
still runs. Accounting covers IPv4 and IPv6. The plugin is Linux only and is a
no-op on other platforms.

## How It Works

The plugin attaches one ingress and one egress eBPF program to each configured
interface using TCX (the kernel's traffic-control express attach point, kernel
6.6 and later). Each packet's IPv4 or fixed 40-byte IPv6 base header is
inspected and a byte count is added to per-key maps:

- **Per-port (always on):** ingress traffic is keyed by destination port and
  protocol, egress traffic by source port and protocol, across both IPv4 and
  IPv6. Packets with no L4 port (ICMP, ICMPv6, other non-port protocols, or IPv6
  packets carrying extension headers before TCP/UDP) aggregate under port `0`
  with their protocol or first `Next Header` number.
- **Per-IP (opt-in via `track-ip`):** ingress traffic is additionally keyed by
  source IP address, egress traffic by destination IP address, using separate
  4-byte IPv4 (`tu_ip_in`, `tu_ip_out`) and 16-byte IPv6 (`tu_ip6_in`,
  `tu_ip6_out`) LRU maps. This is off by default to bound metric cardinality and
  kernel map memory.

A user-space poller reads the maps on a fixed interval (`interval`), publishes
the absolute byte totals as Prometheus gauges, and removes metric series that
have not been seen within `stale-timeout` so that `/metrics` cardinality stays
bounded. Each map is an LRU of capacity `max-entries`; when a map fills, the
kernel evicts the least-recently-used keys, so the live keys are the current top
talkers.

### Pure-Go eBPF

The eBPF programs are assembled in **pure Go** as `asm.Instructions` using the
`github.com/cilium/ebpf` library and loaded from memory. There is no C source,
no committed `.o` object file, and no `clang`/`LLVM` toolchain in the build. This
deliberately differs from the L2TP XDP-policing plugin, which commits `bpf2go`
generated `.o` files. The cost of the pure-Go approach is hand-written assembly,
which is validated by `BPF_PROG_TEST_RUN` tests that feed crafted packets through
the loaded programs and assert on the resulting map state.
<!-- source: internal/plugins/trafficusage/program_linux.go -- pure-Go asm.Instructions program assembly -->

## Configuration

All traffic usage configuration lives under a single `traffic { usage { } }` section.

```ze
traffic {
    usage {
        enabled true
        interfaces {
            interface eth0 {
            }
            interface wan {           # a ze interface name (resolved to its OS device)
                track-ip false        # override the global track-ip just for wan
                max-entries 65536     # and give it a larger top-talker map
            }
        }
        interval 1000
        track-ip true                 # global default, inherited by eth0
        stale-timeout 300000
        max-entries 10240
    }
}
```

Each entry under `interfaces` names a logical interface from the `interface`
block. Ze resolves that name to a kernel device before it attaches the eBPF
programs. To select an Ethernet device, set `os-name` or specify its hardware
address under the Ethernet interface, for example `mac { match 00:11:22:33:44:55; }`.
<!-- source: internal/plugins/trafficusage/monitor.go -- resolveBinding -->
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- interface-l2 mac match -->

`track-ip`, `stale-timeout`, and `max-entries` are global defaults that each
interface inherits unless it sets its own value, so you can (for example) track
top-talker IPs with a large map on the WAN while leaving the LAN to port/protocol
counters only. `interval` is global (a single poll loop). Changing an
interface's `track-ip` or `max-entries` rebuilds and re-attaches its eBPF program
(its counters reset); changing `interval` takes effect on the next poll.

| Field | Type | Default | Range | Description |
|-------|------|---------|-------|-------------|
| `enabled` | boolean | `false` | - | Enable accounting. |
| `interfaces` / `interface <name>` | keyed list | - | - | ze interface names to account on, resolved to their OS devices. |
| `interfaces` / `interface <name>` / `enabled` | boolean | `true` | - | Account traffic on this interface. |
| `interfaces` / `interface <name>` / `track-ip` | boolean | global | - | Per-interface override of `track-ip`. |
| `interfaces` / `interface <name>` / `stale-timeout` | uint32 (ms) | global | 0 disables | Per-interface override of `stale-timeout`. |
| `interfaces` / `interface <name>` / `max-entries` | uint32 | global | 1..4294967295 | Per-interface override of `max-entries`. |
| `interval` | uint32 (ms) | `1000` | 100..3600000 | Map poll interval in milliseconds (global). |
| `stale-timeout` | uint32 (ms) | `300000` | 0 disables | Global default: remove a metric series unseen for this long. |
| `track-ip` | boolean | `false` | - | Global default: also account per source (ingress) / destination (egress) IP address (IPv4 and IPv6). Off by default to bound metric cardinality. |
| `max-entries` | uint32 | `10240` | 1..4294967295 | Global default: per-map LRU capacity; the kernel evicts the least-recently-used keys (top-talker retention) when a map fills. |
<!-- source: internal/plugins/trafficusage/yang/ze-traffic-usage-conf.yang -- traffic-usage -->

## Operational Command

`show traffic usage` reports the accounted byte totals. With nothing after it,
it lists every monitored interface; `show traffic usage | limit name <interface>`,
or the interface alone after the command (`show traffic usage eth0`), returns
one interface. An interface traffic usage does not monitor is refused, listing
the monitored ones. Output is structured per interface: `ingress-ports`,
`egress-ports`, and (only when `track-ip` is enabled) `ingress-ips` and
`egress-ips`, plus `map-entries` reporting per-map fill levels.

```
ze cli -c 'show traffic usage'
ze cli -c 'show traffic usage | limit name eth0'
```

The command answers structured data, which `ze cli -c` renders in the format
`environment cli format default` names. The registered value is `text`. Append
`| json`, `| table`, `| yaml` or `| ndjson` to select another one, and the full
set of pipe operators applies.
<!-- source: internal/plugins/trafficusage/show.go -- ze-trafficusage:show-traffic-usage -->

The terminal lab enables accounting on `traffic0` through a live SSH commit.
Real ICMP and HTTP requests establish a baseline for source `10.77.0.2`
and TCP destination port `8080`. A heavier burst must increase those
specific byte totals, not merely create more map entries. The validator also
requires positive exported metrics filtered to that source, TCP/8080 and
ICMP/0. The lab sizes both finite send counts for the recording container's
one-hour budget: ICMP runs at 10 requests per second with a matching wall-time
bound, and HTTP at no more than 20 requests per second with a two-second limit
per request. The visible stop control terminates only the owned sender PIDs,
leaving the HTTP server and Ze running; lab cleanup also owns those senders.
After the stop, the validator requires a stable two-second window within ten
seconds. The totals remain cumulative: stopping traffic does not reset them to
zero.
<!-- source: internal/le/site/terminaldemo/scenarios_showcase_network.go -- startShowcaseTraffic -->
<!-- source: internal/le/site/terminaldemo/validate_topic_traffic.go -- checkTopicTrafficUsage -->

### Demo: Find the source of a traffic spike

We’ll measure a quiet link, start a large transfer and use the change in byte counts to identify the sender and the service it’s using.

[Download the asciicast recording](../../../../assets/demos/traffic-anomaly.cast?v=847e92a92f) · [Plain-text transcript](../../../../assets/demos/traffic-anomaly.txt?v=1167c1c9c9)

Recorded with Ze a16790b4c3 in a Linux namespace lab using Ze recorder. Duration: 2 minutes 20 seconds.

```console
Traffic usage live attribution walkthrough

Lab: traffic0 at 10.77.0.1, real sender 10.77.0.2 and HTTP server port 8080.
$ ze-demo card topic-traffic overview
$ cat /src/tmp/terminal-demos/state/showcase-lab/ze.pid
$ ze cli -c 'show traffic usage | no-more'

Load: bounded eBPF accounting and traffic0 attachment in one SSH candidate.
$ sshpass -e ssh ze-demo
ze> configure
ze# load file absolute merge topics/traffic/1-accounting.conf
ze# show | compare
ze# load file absolute merge topics/traffic/2-interface.conf
ze# show | compare
ze# commit now

Proof: real ping and curl populate source, ICMP and TCP/8080 byte totals.
Long shell commands below quote their first painted-row prefix, not invented output.
$ ze-demo card topic-traffic proof
$ ip netns exec traffic-peer ping -c 3 -W 2 10.77.0.1
$ ip netns exec traffic-peer curl --fail --silent --show-error --max-time 5
$ ze cli -c 'show traffic usage | limit name traffic0 | no-more'

Failure: bounded heavier senders increase those specific totals in successive snapshots; filtered metrics identify the source.
$ ze-demo card topic-traffic failure
$ ze-demo run showcase-lab control traffic burst
$ ze cli -c 'show traffic usage | limit name traffic0 | no-more'
$ ze cli -c 'show traffic usage | limit name traffic0 | no-more'
$ ze cli -c 'show metrics label interface traffic0 label src_ip 10.77.0.2 | limit name ze_traffic_usage_ingress_bytes_total | no-more'
$ ze cli -c 'show metrics label interface traffic0 label dst_port 8080 label protocol tcp | limit name ze_traffic_usage_ingress_port
$ ze cli -c 'show metrics label interface traffic0 label dst_port 0 label protocol icmp | limit name ze_traffic_usage_ingress_port

Fix: stop the senders and require cumulative totals to settle for two seconds within ten seconds, without resetting counters or replacing Ze.
$ ze-demo card topic-traffic fix
$ ze-demo run showcase-lab control traffic stop
$ ze cli -c 'show traffic usage | limit name traffic0 | no-more'
$ ze cli -c 'show traffic usage | limit name traffic0 | no-more'
$ cat /src/tmp/terminal-demos/state/showcase-lab/ze.pid
$ ze-demo card topic-traffic recap
```


## Prometheus Metrics

The plugin registers the following metrics. All are GaugeVec carrying absolute
cumulative byte totals.

| Metric | Type | Labels | When | Description |
|--------|------|--------|------|-------------|
| `ze_traffic_usage_ingress_port_bytes_total` | GaugeVec | interface, dst_port, protocol | always | Ingress bytes per destination port and protocol. |
| `ze_traffic_usage_egress_port_bytes_total` | GaugeVec | interface, src_port, protocol | always | Egress bytes per source port and protocol. |
| `ze_traffic_usage_ingress_bytes_total` | GaugeVec | interface, src_ip | track-ip only | Ingress bytes per source IP (IPv4 or IPv6). |
| `ze_traffic_usage_egress_bytes_total` | GaugeVec | interface, dst_ip | track-ip only | Egress bytes per destination IP (IPv4 or IPv6). |
| `ze_traffic_usage_map_entries` | GaugeVec | interface, map | always | Live entry count per BPF map (`port_ingress`, `port_egress`, and with `track-ip`: `ip_ingress`, `ip_egress`, `ip6_ingress`, `ip6_egress`). |

The `protocol` label is one of `tcp`, `udp`, `icmp`, `gre`, `esp`, `ah`, or
`icmpv6`; unknown protocols render as their decimal protocol number. ICMP,
ICMPv6, other packets with no L4 port, and IPv6 packets carrying extension
headers aggregate under `dst_port`/`src_port` `0`.
<!-- source: internal/plugins/trafficusage/metrics.go -- BindMetrics -->

## Doctor Check

`show doctor` reports, for each interface `traffic-usage` is configured to
account, what the daemon's own attach established. The daemon attaches when it
starts and on every reload that touches `traffic usage`, and again each second
for an interface that comes up. Nothing is checked while `traffic-usage` is
disabled, and an attached or down interface reports nothing.

| Code | What the daemon met | Fix |
|------|---------------------|-----|
| `doctor-traffic-usage-attach-refused` | the kernel refused it permission to load or attach the programs: the daemon lacks `CAP_BPF` or `CAP_NET_ADMIN` | the systemd repair when ze established that the daemon runs as the ze service, otherwise the capabilities to start ze with |
| `doctor-traffic-usage-tcx-absent` | the kernel or build has no TCX attach point (Linux 6.6 or later with `CONFIG_NET_XGRESS` is needed), so the plugin runs inert | `set traffic usage enabled false` |
| `doctor-traffic-usage-attach-unknown` | the attach failed with an answer that does not say why; the finding carries it | `ze show log recent \| limit level error \| limit component traffic.usage` |
| `doctor-traffic-usage-interface-missing` | no interface by the configured name exists; ze attaches when it appears | `delete traffic usage interfaces interface <name>` |

The daemon logs each of these once, when the outcome changes, under the same
code. It does not retry a refusal or a missing TCX attach point each second,
because neither changes while the daemon runs; a reload retries them. The
check reads the daemon's memory, so a `ze doctor` that no daemon answers
cannot run it, and says so with `doctor-runtime-not-checked`.
<!-- source: internal/plugins/trafficusage/doctor.go -- attachCheckDecl, classifyAttachError, doctorFindings -->
<!-- source: internal/plugins/trafficusage/monitor.go -- reconcileLocked, recordLocked, attachOutcome.settled -->

## Limitations

- **IPv6 extension headers.** The eBPF programs inspect only the fixed 40-byte
  IPv6 base header. Packets carrying IPv6 extension headers before TCP or UDP
  still count per-IP (when `track-ip` is enabled) and aggregate under port `0`
  with the first `Next Header` protocol number.
- **Monitoring only.** The eBPF programs only read headers and update counters.
  They never drop, redirect, or modify traffic, and they never end the
  interface's tc filter hook: the filters after them still run.
- **Per-IP requires `track-ip`.** The `ze_traffic_usage_ingress_bytes_total` and
  `ze_traffic_usage_egress_bytes_total` series are only produced when `track-ip`
  is enabled. Per-port accounting is always on.
- **Linux >= 6.6, no-op elsewhere.** TCX attach requires Linux 6.6 or later, plus
  `CAP_BPF` and `CAP_NET_ADMIN`. On other platforms the plugin is a no-op. `show doctor` reports
  `doctor-traffic-usage-tcx-absent` when the kernel cannot support the
  feature.
- **Bounded cardinality.** Stale metric series (unseen within `stale-timeout`)
  are deleted, and each map is an LRU capped at `max-entries`; under high key
  churn only the current top talkers are retained.
- **IPsec bare ESP can be counted as UDP to port 4500.** On a link where Ze's
  IPsec ESP form fast path runs, the program counts some ingress ESP under
  `udp`; [Bare ESP counted as UDP to port 4500](#bare-esp-counted-as-udp-to-port-4500)
  says when, and how to read the figures.

## Bare ESP counted as UDP to port 4500

A Child SA on UDP port 4500 receives ESP in both forms, and Ze's ESP form fast
path turns the peer's bare ESP into ESP in UDP at tc ingress, before XFRM
decrypts it ([Both ESP wire forms](../ipsec/index.md#both-esp-wire-forms)). The fast
path attaches its program at the head of the interface's TCX chain. The
traffic-usage program attaches behind it, so it counts the datagram after the
rewrite: in `ze_traffic_usage_ingress_port_bytes_total`, bare ESP for that
Child SA is counted under `protocol="udp"` and `dst_port="4500"`, not under
`esp`, and each datagram counts 8 bytes more, the UDP header the rewrite added.

Only ingress is affected, and only while the fast path rewrites: ESP for an SPI
no Child SA on UDP port 4500 uses, and all bare ESP while the fast path is off
(`show doctor` says when it is), stays under `esp`. The per-IP series are keyed
by the peer's address either way. Ingress UDP to port 4500 from an IPsec peer
then holds both its IKE messages and its ESP. The Child SA's own counters,
`bytes-in` and `packets-in` in `ze show vpn ipsec`, count its ESP in either
form.

<!-- source: internal/plugins/trafficusage/attach_linux.go -- the ingress link.AttachTCX with no anchor -->
<!-- source: internal/component/ike/dataplane/espform_fastpath_linux.go -- linkAdded, the link.Head() anchor -->
<!-- source: internal/component/ike/dataplane/espform_program_linux.go -- espFormFastPathPorts, espFormFastPathNext -->


## Related tasks

- [Read usage totals](https://ze-software.net/release/master/guides/traffic-usage/#operational-command) — Inspect the counters on a monitored link.
- [Collect metrics](https://ze-software.net/release/master/guides/monitoring/#prometheus-metrics) — Configure a Prometheus scrape.
- [Configure a link](https://ze-software.net/release/master/guides/configuration-model/#interface-configuration) — Set interface properties and addresses.


## Feature overview

- [Traffic Usage](https://ze-software.net/release/master/features/#feature-traffic-usage) — Measure how much traffic crosses selected interfaces.


## Implementation evidence

- [Traffic Usage](https://ze-software.net/release/master/reference/feature-status/#feature-traffic-usage) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
