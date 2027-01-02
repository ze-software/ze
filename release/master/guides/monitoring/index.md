# Monitoring

Ze provides real-time BGP event monitoring and a live peer dashboard through the CLI. Commands follow verb-first syntax: `monitor <module>`.
<!-- source: internal/component/bgp/plugins/cmd/monitor/ -- monitor streaming RPCs -->

## Live Peer Dashboard

Start an interactive session with `ze cli` (or SSH to the router) and type:

```
monitor bgp
```

Only the bare `monitor bgp` opens the dashboard. A line with anything after
it, such as `monitor bgp | limit peer 192.0.2.1` or `monitor bgp 192.0.2.1`,
streams BGP events narrowed by its filters (see [Filters](#filters)), the same
stream `ssh router 'monitor bgp | limit peer 192.0.2.1'` prints. Every other
monitor typed in an interactive session runs that monitor's own stream too:
`monitor system netlink` shows kernel events and `monitor event` events of
every namespace. Outside an interactive session, `ze cli -c "monitor bgp"`
streams BGP events.
<!-- source: cmd/ze/hub/ssh_monitor_session.go -- sshMonitorSessionFactory -->
<!-- source: internal/component/cli/model_monitor.go -- startMonitorSession -->

The dashboard, and the `monitor ping` and `monitor traceroute` views, are
authorized as the command you typed, the same way the streams are: a user
whose authorization profile denies `monitor bgp` sees the authorization
refusal and no dashboard opens, even when the profile allows the `show bgp peer`
the dashboard reads. The
command is recorded in the accounting log from the moment the view opens to
the moment it closes.
<!-- source: cmd/ze/hub/ssh_monitor_session.go -- sshLiveViewAdmission -->
<!-- source: internal/component/cli/view_admission.go -- openTypedView, viewAccounting -->


The dashboard refreshes every second and shows router identity plus a sortable, color-coded peer table with update rates. Keys: j/k moves, s/S sorts, Enter opens detail, and Esc exits.

The State column shows the BGP session FSM. The Reason column shows the reason
code and, while a retry is pending, the seconds remaining at the last poll.
For example, an Idle peer can show `connect-refused (retry 12s)`. The dashboard
keeps State and Reason visible before uptime, counters, and the update rate
when space is limited.

Addresses sort numerically, so 10.0.0.9 comes before 10.0.0.10 and every IPv4 peer comes before every IPv6 one. Uptime sorts by duration, so 59s comes before 1m0s. State uses the session order from RFC 4273: Idle, Connect, Active, OpenSent, OpenConfirm, Established. Reason sorts by code. Rows that hold the same value in the sorted column come out in address order. The highlighted peer stays under the cursor from one refresh to the next, and when you change the sort column or reverse the direction.
<!-- source: internal/component/cli/model_dashboard.go -- isDashboardCommand, dashboardPollInterval -->
<!-- source: internal/component/cli/model_dashboard_sort.go -- comparePeers -->
<!-- source: internal/component/cli/model_dashboard_render.go -- dashboardReason, visibleColumns -->

In the browser CLI, enter `run monitor bgp` in configuration mode, or
`monitor bgp` in operational mode. The live view offers buttons for sorting,
selection, detail, returning to peers and help. **Stop** or Ctrl+C ends updates
and leaves the input ready for another command. A new command also ends the
active view. These controls drive the same dashboard state and use your signed-in
account for its reads and detail requests.
<!-- source: internal/component/cli/register_view_dashboard.go -- dashboardBrowserControls -->
<!-- source: internal/component/web/assets/cli.js -- initTerminal -->


## Event Streaming

```
ze cli -c "monitor event"
ze cli -c "monitor network instance red bgp"
ze cli -c "monitor network instance red event"
```

Bare `monitor bgp` and `monitor event` stream events from the default instance.
Put `network instance <name>` directly after `monitor` to stream BGP events for
one named [network instance](../network-instances/index.md#bgp-in-a-network-instance)
alone. Authorization judges the bare command while START/STOP accounting
records the full instance-form line.
<!-- source: internal/component/bgp/plugins/cmd/monitor/monitor.go -- StreamMonitorInInstance -->

In an interactive CLI session, command output and log-style monitors retain the
most recent 512 KiB of display text. When older output is removed, the view starts
with `[earlier output omitted]`. The limit includes that notice and the text
produced by terminal sanitization. `clear` empties the scrollback and removes the
notice. Ping and traceroute log views use the same allowance.

This limits the interactive display. Streaming output from `ze cli -c` and the
bytes written by a supported `| save` pipe keep their existing complete-output
behavior. Save the output when you need a record longer than the visible tail.
<!-- source: internal/component/cli/model_output.go -- outputBuffer -->
<!-- source: internal/component/cli/model_ping.go -- handlePingPipedPoll -->
<!-- source: internal/component/cli/model_traceroute.go -- handleTraceroutePipedPoll -->

### Filters

A stream is narrowed by `| limit` operations after the command, each key given
at most once:

| Filter | Example | Description |
|--------|---------|-------------|
| `peer` | `\| limit peer upstream1` | Show events by peer address, name, address list, glob or remote AS (`as65001`). Prefix a name or address with `!` to exclude it. <!-- source: internal/component/plugin/dispatch/command.go -- selectorMatchesPeer --> |
| `event` | `\| limit event update,state` | Keep the listed event types (comma-separated) |
| `event` | `\| limit event !keepalive` | Leave the listed event types out |
| `direction` | `\| limit direction received` | Only received or sent events |

One word after `monitor event` is the event selection: `monitor event update`
streams as `monitor event | limit event update`.
<!-- source: internal/component/bgp/plugins/cmd/monitor/register.go -- registerMonitorLimits -->

Combine filters:

```
ze cli -c "monitor event | limit peer upstream1 | limit event update | limit direction received"
```

### Event Types

| Event | Has Direction | Description |
|-------|---------------|-------------|
| `update` | Yes | Route announcements and withdrawals |
| `open` | Yes | OPEN message exchange |
| `notification` | Yes | Session error notifications |
| `keepalive` | Yes | Keepalive exchanges |
| `refresh` | Yes | Route refresh requests |
| `state` | No | Peer state changes (up/down) |
| `negotiated` | No | Capability negotiation results |
| `eor` | Yes | End-of-RIB markers |
| `rpki` | Yes | RPKI validation results |
<!-- source: internal/component/bgp/event.go -- event type definitions -->

### Output Formats

Pipe the output through format operators:

```
ze cli -c "monitor event | json"      # Full JSON envelope
ze cli -c "monitor event | table"     # Tabular format
ze cli -c "monitor event | match rx"  # Regex filter on output
```
<!-- source: internal/component/command/ -- ApplyJSON, ApplyTable pipe operators -->

## JSON Event Format

All events follow the ze-bgp JSON envelope:

```json
{
  "type": "bgp",
  "bgp": {
    "peer": {
      "address": "10.0.0.1",
      "local": {"address": "10.0.0.2", "as": 65000},
      "remote": {"address": "10.0.0.1", "as": 65001}
    },
    "message": {
      "id": 42,
      "direction": "received",
      "type": "update"
    }
  }
}
```

### UPDATE Event

```json
{
  "type": "bgp",
  "bgp": {
    "peer": {"address": "10.0.0.1", "local": {"address": "10.0.0.2", "as": 65000}, "remote": {"address": "10.0.0.1", "as": 65001}},
    "message": {"id": 1, "direction": "received", "type": "update"},
    "update": {
      "ipv4/unicast": [
        {
          "next-hop": "10.0.0.1",
          "action": "add",
          "nlri": ["10.0.0.0/24", "10.0.1.0/24"]
        }
      ]
    },
    "origin": "igp",
    "as-path": [65001, 65002],
    "local-preference": 100
  }
}
```

### State Event

```json
{
  "type": "bgp",
  "bgp": {
    "peer": {"address": "10.0.0.1", "local": {"address": "10.0.0.2", "as": 65000}, "remote": {"address": "10.0.0.1", "as": 65001}},
    "message": {"type": "state"},
    "state": "up"
  }
}
```

## Programmatic Access

Plugins declare the messages they receive via the SDK and receive them by
default once declared under `bus { endpoint ... }`. Add a `receive` filter only
when narrowing which messages or senders reach the endpoint. Replace
`./my-plugin` with your installed plugin's path.

```ze-bus-external
bus {
    endpoint my-plugin {
        external { run "./my-plugin"; }
        encoding json;
        receive {
            allow [ bgp:update bgp:state ];
        }
    }
}
```

The plugin receives events through its `OnEvent` callback. See [Plugins guide](../plugins/index.md) for details.
<!-- source: internal/component/plugin/server/ -- event dispatch to plugins -->

## Prometheus Metrics

Ze exposes Prometheus metrics when `telemetry { prometheus { ... } }` is configured. BGP metrics are refreshed every 10 seconds. By default the HTTP listener binds to `127.0.0.1:9273`; configure one or more `server <name> { ip; port; network-instance; }` entries to expose it to remote scrapers or bind it inside a named network instance (such as `mgmt`). Adding, changing, or removing `server` entries and toggling `enabled` apply live on reload without restarting `ze`, closing removed sockets immediately and keeping the exporter alive so re-enabling or rollback reopens them.

Without BGP, Ze installs the metrics registry before plugins start and binds
the HTTP listeners after network-instance devices are up, so startup counters
share the same registry that the exporter serves.
<!-- source: cmd/ze/hub/main.go -- runYANGConfig; cmd/ze/hub/main_system.go -- prepareStandaloneTelemetry -->
<!-- source: internal/component/telemetry/exporter/server.go -- server.Reconfigure -->

For the system RIB, `show doctor` includes `rib-routing-view` in both plugin
placements. It reports an initializing or unavailable routing view and names
the configured plugin's restart command. `ze_rib_view_ready` becomes one after
the authoritative view and its output synchronize. `ze_rib_view_resync_total`
counts reconstruction attempts, and `ze_rib_view_pending_prefixes` shows
prefixes held for snapshot or forwarding reconciliation.
<!-- source: internal/component/sysrib/doctor_route_view.go -- findings, newRouteViewHealth -->

The `netdata` block only controls Netdata-compatible OS collector metrics. It does not rename Ze-native metrics such as `ze_bgp_*`, `ze_bfd_*`, or `ze_l2tp_*`. The Netdata-compatible names and labels do not change, so dashboards built for Netdata keep working. How Ze's own metrics are designed is in [Plugin Metrics](../../developers/plugins/metrics/index.md#naming-policy).

PPP cleanup failures remain visible in `show doctor` as `doctor-ppp-cleanup`
and in the `ppp-cleanup` health row. Resource failures name the created interface,
its native index and the backend error. A failed realm admission handback names
the retained subscriber, access interface index, realm and cause; it does not
invent native interface identity. `show warnings` shows the retained details.
Network-resource cleanup and session-owner release retain separate
causes when both fail for the same interface. Repair the reported backend and confirm resource removal before
restarting service. A later successful session does not clear this finding;
report-bus eviction is reported as uncertainty rather than recovery.
L2TP kernel cleanup warnings retain the original tunnel/session IDs, descriptor
and valid session Birth when available. A confirmed retry of that same native
Delete clears only its deletion warning. An unknown descriptor Close or channel
release remains unconfirmed; another session's successful cleanup cannot clear
it, even when the kernel reuses its descriptor number. Use `ze show warnings`
to inspect the retained Linux cause.
<!-- source: internal/component/l2tp/ppp/cleanup_health.go -- ReportCleanupFailure -->
<!-- source: internal/component/l2tp/kernel_cleanup_report_linux.go -- reportKernelCleanupFailure, clearKernelSessionDeleteWarning, clearKernelTunnelDeleteWarning -->
<!-- source: internal/component/l2tp/doctor_cleanup.go -- checkPPPCleanup -->
<!-- source: internal/component/l2tp/pppoe/server.go -- closeAdmitted, closeSession, closeTransport -->
<!-- source: internal/component/l2tp/pppoe/realm_bridge_release.go -- realmHandoff.reportBridgeReleaseFailure -->

```ze
telemetry {
    prometheus {
        enabled true;
        server main {
            ip 0.0.0.0;
            port 9273;
        }
        path /metrics;
        basic-auth {
            enabled true;
            username prometheus;
            plaintext-password "secret";
        }
        netdata {
            enabled true;
            prefix netdata;
            interval 1;
            collector diskspace {
                enabled false;
            }
            collector snmp6 {
                interval 10;
            }
        }
    }
}
```

| Path | Default | Description |
|------|---------|-------------|
| `enabled` | false | Enable Prometheus HTTP endpoint |
| `server` | `127.0.0.1:9273` | Listener list. Explicit `0.0.0.0` binds all interfaces |
| `allow-from` | unset | Allowed scraper hosts, prefixes, `@group` references, or lone `none` ([Service source access lists](../source-access-lists/index.md)) |
| `deny-from` | unset | Denied scraper hosts, prefixes, `@group` references, or lone `none` (longest-prefix wins; deny wins ties) |
| `path` | `/metrics` | HTTP metrics path |
| `basic-auth/enabled` | false | Require HTTP Basic Authentication for metrics and health endpoints |
| `basic-auth/realm` | `ze prometheus` | Basic Auth realm |
| `basic-auth/username` | unset | Basic Auth username |
| `basic-auth/password` | unset | Hashed Basic Auth password: bcrypt, or a SHA-crypt `$6$`/`$5$` hash kept from another system |
| `basic-auth/plaintext-password` | unset | Write-only password input, hashed at commit and at load |
| `netdata/enabled` | true | Enable Netdata-compatible OS collectors |
| `netdata/prefix` | `netdata` | Prefix for Netdata-compatible OS collector metrics only |
| `netdata/interval` | 1 | Netdata-compatible OS collector sampling interval (1-60s) |
| `netdata/collector` | -- | Per-Netdata-collector enable and interval overrides |

### HTTP Basic Authentication

When `basic-auth/enabled` is true, Ze requires HTTP Basic Authentication for every handler on the Prometheus service, including both `/metrics` and `/health`. The password is stored as a bcrypt hash in the persisted config. Use `plaintext-password` when you edit the config and Ze replaces it with `password` at commit. If automation already has a hash from `ze passwd`, set `password` directly. A SHA-crypt hash (`$6$` or `$5$`) copied from another system is also accepted as given (see `docs/guide/authentication.md`, "Migrated accounts keep their SHA-crypt hash").

After 10 refused credentials in a minute from one client, Ze answers that client HTTP `429` with `Retry-After` until the minute ends, the right password included. A credential still being checked counts too. One more from the same client waits up to 2 seconds for a check to end, and is refused with a `Retry-After` of 1 second if none does. At most 64 requests of one client wait. A request with no credential is not counted, and a loopback client is never limited.

Ze logs these refusals with the code `doctor-login-limited`, at most one line a minute for each client. The Prometheus service writes no audit record, neither for a wrong credential nor for a request refused at the limit, so that log line is the only trace of them. See [refused-login rate limiting](../authentication/index.md#refused-login-rate-limiting).
<!-- source: internal/component/telemetry/exporter/server.go -- basicAuthMiddleware, checkBasicAuth -->
<!-- source: internal/core/authlimit/report.go -- LogUnauditedRefusal -->

A config file loaded at daemon start or at SIGHUP gets the same transform. Ze hashes the leaf in memory and leaves your file as you wrote it. It warns that the plaintext is still on disk.
<!-- source: internal/component/config/loader.go -- LoadConfig, warnPlaintextOnDisk -->

Prometheus scrape configuration:

```yaml
scrape_configs:
  - job_name: ze
    static_configs:
      - targets: ["router.example.net:9273"]
    basic_auth:
      username: prometheus
      password: secret
```

Basic Auth does not provide transport encryption. Keep the listener on loopback, use a trusted management network, or put TLS in front of the service if the scrape crosses an untrusted network.

Per-collector overrides:

```ze
telemetry {
    prometheus {
        netdata {
            collector diskspace { enabled false; }
            collector snmp6 { interval 10; }
        }
    }
}
```
<!-- source: internal/component/bgp/reactor/reactor_metrics.go -- initReactorMetrics, metricsUpdateLoop -->
<!-- source: internal/component/telemetry/exporter/yang/ze-telemetry-conf.yang -->

### OS Metrics (Netdata-compatible)

Ze exports OS metrics from `/proc` and `/sys` named and labeled after Netdata's Prometheus exporter (its `/api/v1/allmetrics?format=prometheus` endpoint), so dashboards built on Netdata's metric names can read them. No test compares the names, the values or the metric count against a running Netdata.

Metric name format: `{prefix}_{context}_{units}_average{chart="...",dimension="...",family="..."}`, where `{prefix}` is `telemetry.prometheus.netdata.prefix`.

| Collector | /proc or /sys source | Charts exposed |
|-----------|---------------------|----------------|
| CPU | /proc/stat | `system.cpu`, `cpu.cpu<N>` |
| cpufreq | /sys/devices/system/cpu/cpu*/cpufreq | `cpufreq.cpufreq`, `cpu.core_throttling` |
| cpuidle | /sys/devices/system/cpu/cpu*/cpuidle | `cpuidle.cpu<N>_cpuidle` |
| Memory | /proc/meminfo | `system.ram`, `system.swap`, `mem.available`, `mem.committed`, `mem.kernel`, `mem.slab`, `mem.thp`, `mem.writeback`, `mem.hugepages`, `mem.reclaiming`, `mem.swap_cached`, `mem.cma`, `mem.directmaps`, `mem.hwcorrupt`, `mem.zswap` |
| Load | /proc/loadavg | `system.load` |
| Processes | /proc/stat | `system.processes`, `system.forks`, `system.ctxt`, `system.intr` |
| Interrupts | /proc/softirqs | `system.softirqs` |
| Pressure (PSI) | /proc/pressure/* | `system.{cpu,memory,io}_{some,full}_pressure` |
| Network (per-iface) | /proc/net/dev, /sys/class/net | `net.net`, `net.packets`, `net.errors`, `net.drops`, `net.fifo`, `net.compressed`, `net.events`, `net.speed`, `net.duplex`, `net.operstate`, `net.carrier`, `net.mtu` |
| Network (aggregate) | /proc/net/dev, snmp, snmp6 | `system.net`, `system.ipv4`, `system.ipv6` |
| IPv4 | /proc/net/snmp | `ipv4.packets`, `ipv4.errors`, `ipv4.tcppackets`, `ipv4.tcperrors`, `ipv4.tcphandshake`, `ipv4.tcpsock`, `ipv4.udppackets`, `ipv4.udperrors`, `ipv4.icmp`, `ipv4.icmpmsg`, `ipv4.fragsout`, `ipv4.fragsin` |
| IPv4 netstat | /proc/net/netstat | `ipv4.mcast`, `ipv4.mcastpkts`, `ipv4.bcast`, `ipv4.bcastpkts`, `ipv4.ecnpkts`, `ip.tcpconnaborts`, `ip.tcpmemorypressures`, `ip.tcpreorders`, `ip.tcpofo` |
| IPv6 | /proc/net/snmp6 | `ipv6.packets`, `ipv6.errors`, `ipv6.udppackets`, `ipv6.udperrors`, `ipv6.mcast`, `ipv6.fragsout`, `ipv6.fragsin` |
| Sockets | /proc/net/sockstat, sockstat6 | `ip.sockstat_sockets`, `ipv4.sockstat_tcp_sockets`, `ipv4.sockstat_tcp_mem`, `ipv4.sockstat_udp_sockets`, `ipv4.sockstat_udp_mem`, `ipv6.sockstat6_*` |
| Conntrack | /proc/net/stat/nf_conntrack | `netfilter.conntrack_sockets`, `_new`, `_changes`, `_errors`, `_search`, `_expect` |
| Softnet | /proc/net/softnet_stat | `system.softnet_stat`, `cpu.cpu<N>_softnet_stat` |
| Disk I/O | /proc/diskstats | `disk.io`, `disk.ops`, `disk.mops`, `disk.iotime`, `disk.busy`, `disk.backlog`, `disk.await`, `disk.svctm`, `disk.avgsz`, `disk.qops`, `system.io` |
| Disk space | /proc/mounts + statfs | `disk_space.<mount>` |
| mdstat | /proc/mdstat | `md.health`, `md.disks`, `md.mismatch_cnt` |
| ZFS | /proc/spl/kstat/zfs/arcstats | `zfs.arc_size`, `zfs.reads`, `zfs.hits`, `zfs.hits_rate`, `zfs.l2_size`, `zfs.l2_hits_rate`, `zfs.memory_ops` |
| btrfs | /sys/fs/btrfs/*/allocation | `btrfs.disk`, `btrfs.data`, `btrfs.metadata`, `btrfs.system` |
| VMstat | /proc/vmstat | `mem.pgfaults`, `system.pgpgio`, `mem.swapio`, `mem.oom_kill`, `mem.numa`, `mem.balloon`, `mem.zswapio`, `mem.ksm_cow`, `mem.thp_faults`, `mem.thp_collapse` |
| SCTP | /proc/net/sctp/snmp | `sctp.snmp` |
| IPVS | /proc/net/ip_vs_stats | `ipvs.net` |
| Wireless | /proc/net/wireless | `net_wireless.*` |
| Other | /proc/uptime, /proc/sys/kernel/random/entropy_avail, /proc/sys/fs/file-nr | `system.uptime`, `system.entropy`, `system.file_nr_used` |

Collectors whose data sources are absent (no ZFS loaded, no btrfs mounts, no wireless NICs, etc.) skip silently.

Side-by-side validation against Netdata:

```
curl -s http://localhost:9273/api/v1/allmetrics?format=prometheus | grep "^netdata_" | sed 's/ .*//' | sort -u > nd.txt
curl -s http://localhost:9274/metrics | grep "^netdata_" | sed 's/ .*//' | sort -u > ze.txt
diff nd.txt ze.txt
```
<!-- source: internal/component/telemetry/collector/ -- Netdata-compatible OS collectors -->

### Host Inventory Metrics
<!-- source: internal/component/host/metrics.go -- RegisterMetrics, collectFrom -->

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `ze_host_memory_total_bytes` | gauge | - | Total physical memory in bytes |
| `ze_host_memory_available_bytes` | gauge | - | Available physical memory in bytes |
| `ze_host_cpu_logical_count` | gauge | - | Number of logical CPUs |
| `ze_host_cpu_physical_cores` | gauge | - | Number of physical CPU cores |
| `ze_host_uptime_seconds` | gauge | - | Host uptime in seconds |
| `ze_host_ecc_correctable_errors_total` | gauge | - | ECC correctable error count |
| `ze_host_ecc_uncorrectable_errors_total` | gauge | - | ECC uncorrectable error count |
| `ze_host_nic_link_speed_mbps` | gauge | `name` | NIC link speed in Mbps |
| `ze_host_nic_carrier` | gauge | `name` | NIC carrier state (1=up, 0=down) |
| `ze_host_storage_size_bytes` | gauge | `name` | Block device size in bytes |
| `ze_host_thermal_temp_mc` | gauge | `name`, `device` | Thermal sensor reading in millicelsius |

Ze collects host metrics once when the exporter starts and again every 30 seconds. The detector caches an inventory for 60 seconds, so a value can be up to a minute old. Neither interval is configurable. Linux only; on other platforms no host metrics are registered.
<!-- source: internal/component/bgp/config/loader_create.go -- NewCachedDetector 60s, StartRefresh 30s -->

### Dataplane Drift Metrics

The [background drift checks](../production-diagnostics/index.md#background-checks) publish
three metrics for each dataplane that a configured plugin checks: `firewall`,
`fib-kernel`, `fib-vpp`, `interface` or `ipsec`. In each of them, `about` is `drift`.

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `ze_dataplane_state` | gauge | `dataplane`, `about`, `state` | One series for each state: 1 for the one that holds, 0 for the others |
| `ze_dataplane_differences` | gauge | `dataplane`, `about` | Differences between what Ze programmed and what the dataplane holds, from the last check that could read it |
| `ze_dataplane_checks_total` | counter | `dataplane`, `about`, `result` | Background checks by result: `clean`, `drifted`, `unavailable` or `unreadable` |

```
ze_dataplane_state{dataplane="fib-vpp",about="drift",state="drifted"} 1
ze_dataplane_state{dataplane="fib-vpp",about="drift",state="clean"} 0
ze_dataplane_differences{dataplane="fib-vpp",about="drift"} 3
ze_dataplane_checks_total{dataplane="fib-vpp",about="drift",result="drifted"} 1
```

| State | Meaning |
|-------|---------|
| `clean` | The last check found no difference |
| `drifted` | The last check found differences |
| `unreadable` | The last check failed, or the plugin did not answer or is not running |
| `unavailable` | The dataplane cannot be checked now, for example before VPP connects. For the firewall on VPP this lasts, because Ze does not read the firewall back from VPP |
| `not-checked` | The checks are on, and none has run since Ze started or since the plugin came back |
| `not-configured` | `system diagnostics drift-interval` is 0, so the checks are off |

The series are there as soon as the plugin runs, before the first check. A check that
cannot read the dataplane changes the state and leaves `ze_dataplane_differences` at its
last value, so trust that number only in the states `clean` and `drifted`. With an
interval of 0 the state stays, and the other two metrics go. They come back at 0 when you
turn the checks on. `show system drift` changes none of them.

The series stay for as long as the plugin is in the configuration:

| What happens to the plugin | What you see |
|----------------------------|--------------|
| It stops or crashes | The state is `unreadable` at once, not at the next check. The numbers keep their values |
| It starts again | The state is `not-checked` until the next check |
| Ze gives up on it, or it fails while it starts | The state is `unreadable` until you fix the plugin or remove it. After a failed start it can be `not-checked` until the first check |
| A reload removes it | Its series go at once |

A plugin that fails before it told Ze which dataplane it checks has no series, because Ze
does not know the name. `ze show doctor` names each plugin that is down.

Alert on drift, and on a dataplane that nobody could read:

```
- alert: DataplaneDrift
  expr: ze_dataplane_state{about="drift",state="drifted"} == 1
- alert: DataplaneNotRead
  expr: sum without (state) (ze_dataplane_state{about="drift",state=~"unreadable|unavailable"}) >= 1
  for: 15m
```

The second alert fires 15 minutes after a plugin failed for good, or up to one check
interval later if it failed while it started, and stays until the plugin runs again or is
removed. A plugin that only restarts does not fire it. For a check
that fails, 15 minutes are three checks at the default interval of 300 seconds. With
`firewall backend vpp`, add `dataplane!="firewall"` to the second alert, because that
state does not end.

A scrape that falls into a change of the state can show two states that hold, or none. The
next scrape is right, and `for` keeps such a moment out of an alert.
<!-- source: internal/core/drift/monitor.go -- run, sweep -->
<!-- source: internal/core/drift/monitor_metrics.go -- dataplaneStates, monitorSeries, newMonitorVectors -->
<!-- test: internal/core/drift/monitor_series_test.go TestDriftSeriesArePresentBeforeTheFirstSweep, TestDriftSeriesFollowEachOutcome, TestDriftSeriesFollowTheInterval, TestDriftSeriesSurviveAPluginRestart -->
<!-- test: internal/core/drift/monitor_configured_test.go TestDriftSeriesOutliveAPluginThatFailedForGood, TestDriftSeriesOfARestartingPluginHaveNoGap, TestDriftSeriesOfAPluginThatNeverAnswered -->
<!-- test: internal/component/plugin/server/drift_configured_test.go TestDriftSeriesOutliveTheRespawnLimit, TestDriftSeriesGoWithAReload -->

### Contained Panics
<!-- source: internal/core/taskguard/guard.go -- MetricName, Guard.SetMetricsRegistry, Guard.Task -->

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `ze_task_panics_total` | counter | `component`, `task` | Panics recovered at a task boundary. Each one ended one unit (a session, a neighbor, a request, a connection, a command) while Ze kept running |

Any value above zero is a Ze defect. The ERROR log line of each panic names the
unit and the stack, and `ze show crashes` lists its crash record with kind
`recovered`: attach that record to the bug report. A component's tasks appear
at zero from the moment the component has a metrics registry.

| `component` | `task` | The unit one panic ends |
|-------------|--------|-------------------------|
| `bgp` | `read` | One BGP session: the peer is sent Cease / Unspecific and reconnects after its backoff |
| `bgp` | `cancel` | One BGP session's connection, closed when the session ends |
| `bgp` | `connect` | One connection cycle of a peer (dial, OPEN setup): the peer retries after its backoff |
| `bgp` | `delivery` | One BGP session whose received UPDATEs could not reach the plugins: Cease / Unspecific |
| `bgp` | `accept` | One accepted TCP connection: the listener keeps accepting |
| `bgp` | `filter` | One BGP session whose import filters are asked the last question before Established: Cease / Unspecific, and the peer reconnects after its backoff |
<!-- source: internal/component/bgp/reactor/panic_guard.go -- bgpPanics -->
| `rpki` | `rtr-read` | One RTR sync with one cache: the cache is sent an Error Report Internal Error, the connection closes, the next cache in preference order takes the load, and this cache is asked again after its Retry Interval |
<!-- source: internal/component/bgp/plugins/rpki/panic_guard.go -- rpkiPanics -->
| `bmp` | `receive` | One monitored router's BMP session: it closes with no message sent back, the router's routes are withdrawn, and the router reconnects under its own configuration |
<!-- source: internal/component/bgp/plugins/bmp/panic_guard.go -- bmpPanics -->
| `ldp` | `session` | One LDP session: the peer is sent an Internal Error Notification, the session closes, and the neighbor's next Hello sets it up again |
| `ldp` | `discovery` | One received Hello, dropped: discovery reads the next one on the same socket |
<!-- source: internal/plugins/ldp/panic_guard.go -- ldpPanics -->
| `rsvp-te` | `signaling` | The LSPs one received RSVP message names: each loses its state as if it had timed out (the forwarding entry it installed, its label and admission charge released, no teardown message sent). A transit or egress LSP is set up again by the upstream's next PATH refresh; a tunnel or bypass this router heads is signaled again only when the configuration is next committed. The engine handles the next message at once |
| `rsvp-te` | `receive` | One received RSVP datagram, dropped: the receiver reads the next one on the same socket |
<!-- source: internal/plugins/rsvpte/panic_guard.go -- rsvpPanics, endHandling -->
| `ospf` | `interface-read` | One OSPFv2 interface's socket reader: the interface leaves OSPF, its neighbors go Down, and the 30-second rescan reopens it |
| `ospf` | `interface-fan-in` | The same interface, when the transport's per-interface fan-in panicked: same recovery |
<!-- source: internal/plugins/ospf/transport/panic_guard.go -- receivePanics -->
| `ospfv3` | `interface-read` | One OSPFv3 interface's socket reader: the interface leaves OSPFv3, its neighbors go Down, and the 30-second rescan reopens it |
| `ospfv3` | `interface-fan-in` | The same interface, when the OSPFv3 transport's per-interface fan-in panicked: same recovery |
<!-- source: internal/plugins/ospf/v3/transport/panic_guard.go -- receivePanics -->
| `ospf` | `consumer` | One call into a callback another package registered with the OSPF engine (an opaque LSA consumer, a Router Information TLV builder, an Extended Link or Prefix sub-TLV codec): its contribution to that one LSA or origination is dropped, its own error counter rises, and it is called again on the next one |
| `ospf` | `show-decode` | One LSA body decoded or rendered for a `show ospf database` command: that row is shown undecoded |
| `ospf` | `receive` | One received OSPFv2 or OSPFv3 packet: it is dropped and its sending neighbor goes Down (KillNbr), its next Hello brings it back, and every other neighbor keeps its state |
<!-- source: internal/plugins/ospf/panic_guard.go -- enginePanics -->
| `isis` | `interface-read` | One IS-IS circuit's socket reader: the circuit leaves IS-IS, its adjacencies go Down, and the 30-second rescan reopens it |
| `isis` | `interface-fan-in` | The same circuit, when the transport's per-circuit fan-in panicked: same recovery |
<!-- source: internal/plugins/isis/transport/panic_guard.go -- receivePanics -->
| `isis` | `receive` | One received IS-IS PDU: it is dropped and the adjacencies of the neighbor that sent it, on that circuit only, go Down; its next Hello brings them back, and every other adjacency keeps its state |
<!-- source: internal/plugins/isis/panic_guard.go -- enginePanics -->
| `l2tp` | `control` | One L2TP tunnel: it is cleared with a StopCCN (Result Code 1, General request to clear control connection), its sessions end, the LAC sets it up again, and the other tunnels keep running |
| `l2tp` | `auth-handler` | One session's authentication, refused: the subscriber's PPP retries it |
| `l2tp` | `pool-handler` | One session's address request, refused: the subscriber's PPP retries it |
<!-- source: internal/component/l2tp/panic_guard.go -- newL2TPPanicTasks, clearTunnelAfterPanic -->
| `pppoe` | `discovery` | One discovery frame: the session its PADR was admitting ends (removed with no frame sent before the PADS, a PADT after it), the host starts discovery again, and the reader serves every other host |
| `pppoe` | `auth-handler` | One session's authentication, refused: the subscriber's PPP retries it |
| `pppoe` | `pool-handler` | One session's address request, refused: the subscriber's PPP retries it |
<!-- source: internal/component/l2tp/pppoe/panic_guard.go -- newPPPoEPanicTasks, endAdmissionAfterPanic -->
| `ike` | `inbound` | One received IKE datagram, dropped: the socket's dispatch goroutine reads the next one, and the peer retransmits its request |
| `ike` | `established` | One IKE SA: the peer is sent a Delete for it (unless it stopped answering), its Child SAs go with it, and Ze sets it up again through IKE_SA_INIT and IKE_AUTH; every other SA keeps running |
<!-- source: internal/component/ike/engine/panic_guard.go -- newIKEPanicTasks, deliverDatagram, handleOwnedInboundGuarded -->
| `plugin` | `rpc-read` | One plugin connection, when its reader panicked: the connection closes and the engine releases the plugin as it does one whose process exited; every other plugin keeps its connection |
| `plugin` | `rpc-route` | The same connection, when the reader that routes answers and requests panicked: same recovery, and the plugin's calls in flight fail |
<!-- source: pkg/plugin/rpc/panic_guard.go -- readerPanics -->
| `plugin` | `connect-back` | One external plugin's connect-back, before its handshake: the connection closes, and that plugin fails to start as one that never connected |
<!-- source: internal/component/plugin/ipc/panic_guard.go -- acceptorPanics -->
| `plugin` | `run` | One in-process plugin: it ends as if it had returned, and the engine releases it as it does any plugin that exited |
<!-- source: internal/component/plugin/process/panic_guard.go -- runnerPanics -->
| `plugin` | `engine-op` | One request a plugin sent the engine: it is answered with an error and is not applied; the plugin keeps its connection and its other requests are served |
| `command` | `handler` | One command: its caller gets an error that names the crash record, and Ze and every other command keep running. Changes the command had begun can be partly made. The failed command may have left a lock held: `ze show system goroutines \| limit mode blocked` shows what waits for a lock, and a restart of `ze` clears it |
<!-- source: internal/component/plugin/dispatch/panic_guard.go -- commandPanics -->
| `stream` | `web` | One live web-terminal or relayed stream: its caller gets an error naming the crash record, and Ze and every other stream keep running. The failed monitor may have left a lock held, cleared only by a restart of `ze` (`ze show system goroutines \| limit mode blocked` shows waiters) |
| `stream` | `ssh-interactive` | One live monitor in an interactive SSH session or `ze cli`: an error line naming the crash record ends that monitor and abandons any `\| save` files, while the session stays open. The failed monitor may have left a lock held, as above |
| `stream` | `api` | One REST or gRPC monitor stream: the stream closes with an internal error naming the crash record (without exposing the panic text), and Ze and every other stream keep running. The failed monitor may have left a lock held, as above |
<!-- source: cmd/ze/hub/panic_guard.go -- streamPanics -->
| `managed` | `relay-command` | One command the hub of this device sent: the hub gets an error that names the crash record, and Ze, the connection to the hub and every other command keep running. The command may have left a lock held, as for `command` / `handler` |
| `managed` | `relay-control` | The connection of this device to its hub: it closes, and the device connects again on its own schedule |
<!-- source: internal/component/managed/relay_panic.go -- relayPanics -->
| `plugin` | `managed-client` | One managed client's connection: it closes and the client's name is released; the client connects again on its own schedule, and every other client keeps its connection |
<!-- source: internal/component/plugin/server/panic_guard.go -- engineOpPanics -->
<!-- source: internal/component/managed/hub/panic_guard.go -- managedPanics -->
| `bfd` | `receive` | One received BFD packet, dropped: the socket reader reads the next one, and no session changes state |
<!-- source: internal/component/bfd/transport/panic_guard.go -- receiveGuard -->
| `bfd` | `express` | The BFD session the loop was serving, when it was serving one: it goes Down with diagnostic 0 (No Diagnostic) and comes back Up through the three-way handshake; every other session on the loop keeps running |
<!-- source: internal/component/bfd/engine/panic_guard.go -- expressGuard, endServedSession -->
| `vrrp` | `receive` | One received advertisement, dropped: the virtual router's socket reader reads the next one, and its state is unchanged |
<!-- source: internal/plugins/vrrp/transport/panic_guard.go -- receiveGuard -->
| `vrrp` | `advertisement` | One virtual router: it runs Shutdown (an Active router resigns with Priority 0) and Startup, re-entering as Backup, or as Active when it owns the address; every other virtual router is untouched |
<!-- source: internal/plugins/vrrp/panic_guard.go -- advertPanics, restartAfterDefect -->
| `radius` | `read` | One answer from a RADIUS server, dropped: the client's reader reads the next one, and the request it answered retransmits and fails over as on a timeout |
<!-- source: internal/component/radius/panic_guard.go -- readTask -->
| `radius-coa` | `request` | One CoA-Request or Disconnect-Request: answered with a NAK carrying Error-Cause 506 (Resources Unavailable) when it had been authenticated, dropped otherwise; the listener serves the next one |
<!-- source: internal/component/l2tp/plugins/authradius/panic_guard.go -- coaRequestTask -->
| `radius-auth` | `request` | One subscriber login, denied with `internal error`; every other login is served as before |
<!-- source: internal/component/l2tp/plugins/authradius/panic_guard.go -- authRequestTask -->
| `radius-auth` | `accounting` | One session's Start and Interim-Update records: none follow, the session stays up, and its Stop record is still sent when it ends; every other session accounts as before |
<!-- source: internal/component/l2tp/plugins/authradius/panic_guard.go -- accountingTask -->
| `dhcp` | `request` | One DHCP request, unanswered: the client retransmits it, and the listener serves the next one |
<!-- source: internal/plugins/dhcpserver/panic_guard.go -- requestTask -->
| `tftp` | `request` | One TFTP request: its client is sent an ERROR (code 0), and the listener serves the next request |
| `tftp` | `transfer` | One file transfer: its client is sent an ERROR (code 0) on the transfer's socket and the transfer ends; every other transfer runs on |
<!-- source: internal/plugins/tftpserver/panic_guard.go -- requestTask, transferTask -->
| `tacacs` | `request` | One TACACS+ authentication, authorization or accounting request: it fails as if the server were unreachable, so the AAA chain moves to its next backend, and the connection it used is closed |
<!-- source: internal/component/tacacs/panic_guard.go -- requestTask -->
| `ssh` | `session` | One SSH session, interactive or exec: its user is told on the session that an internal defect ended it and which `ze show crashes` command finds the record, and it exits with status 1; the listener and every other session keep running |
| `ssh` | `auth` | One login attempt, refused: the client sees an authentication failure and can try again; every other login and session keeps running |
<!-- source: internal/component/ssh/panic_guard.go -- sessionTask, authTask, endSessionAfterPanic -->
| `gnmi` | `rpc` | One gNMI call (Capabilities, Get, Set) or one Subscribe stream: it ends with status `Internal` and a plain message naming the `ze show crashes` command, and a Set's uncommitted edits are discarded; the listener and every other call and stream keep running |
<!-- source: internal/component/gnmi/panic_guard.go -- rpcTask, endRPCAfterPanic -->
| `config-confirm` | `write` | One config write on the commit-confirm worker (a gNMI Set, an SSH, web or API commit, an accept, an abort, a managed push): its caller gets an error saying the write may be partly applied and naming the `ze show crashes` command; the worker serves the next write and the open window's deadline. A `commit monitored` is rolled back at once, and its answer says so. A rollback of a `commit monitored` that itself ends this way counts here too, and is tried again |
| `config-confirm` | `heartbeat` | One heartbeat of a `commit monitored`: Ze treats the connection as closed and rolls the change back; the worker serves the next write |
<!-- source: internal/component/config/confirm/panic_guard.go -- writeTask, writeEndedByPanic, heartbeatTask -->

### Interface Traffic Metrics

Every interface of the configuration is in the metrics, also while its network card is
missing, and under the name that the configuration gives it. A device of the system that no
configured interface stands for, such as `lo`, is there under its own name for as long as the
system has it. A unit with a `vlan-id` has a device of its own, so it has its own lines with
the label `unit`. Its traffic is in the count of the interface too, so add `unit=""` where you
add up interfaces.

| Metric | Type | Meaning |
|--------|------|---------|
| `ze_interface_state{interface,unit,about="traffic",state}` | gauge | 1 for the state that holds and 0 for the others. `present`: Ze reads the counters. `missing`: the system has no such device. `disabled`: the configuration disables the interface or the unit. `unreadable`: Ze could not read the counters, so the numbers below are old |
| `ze_interface_bytes_total{interface,unit,about="traffic",direction}` | counter | Bytes, `in` and `out` |
| `ze_interface_packets_total` | counter | Packets, with the same labels |
| `ze_interface_errors_total` | counter | Errors, with the same labels |
| `ze_interface_drops_total` | counter | Dropped packets, with the same labels. VPP has one count for both directions, and it is under `in` |

The totals hold what Ze has counted since the interface is there, and not the count that
`ip -s link` prints. They do not fall when the kernel or VPP begins again at 0.
`ze show interface` shows the count of the system.

The traffic of an interface in bytes for each second:

```
rate(ze_interface_bytes_total{interface="wan0",unit="",about="traffic",direction="in"}[5m])
```

An alert on a card that is gone, or that Ze cannot read:

```
- alert: InterfaceMissing
  expr: ze_interface_state{about="traffic",state=~"missing|unreadable"} == 1
  for: 1m
```
<!-- source: internal/component/iface/metric_traffic.go -- trafficDeclaration, interfaceListing.publish -->
<!-- source: internal/component/iface/metric_objects.go -- configuredInterfaces -->

### Interface Link Metrics

The same interfaces and devices have the state of their link. Exactly one state is 1:

| State of `ze_interface_state{interface,about="link",state}` | Meaning |
|-------|---------|
| `up` | The link is up |
| `down` | The device is there and its link is not up: the cable is out, the other side is off, or somebody turned the device off by hand |
| `missing` | The system has no such device: the network card is gone |
| `disabled` | The configuration disables the interface |
| `unreadable` | Ze could not read the devices of the system, or the interface plugin died. Nobody knows what the link does |

So a pulled cable, a card that is gone, an interface that you disabled and a system that does
not answer are four different states. While the cable is out, `about="traffic"` stays
`present`, because Ze still reads the counters.

With `interface backend vpp`, `up` says only that the interface is turned on in VPP. It stays
`up` while the cable is out.
<!-- source: internal/component/iface/metric_link.go -- linkSubject, linkStateOf -->
<!-- source: internal/plugins/iface/netlink/show_linux.go -- linkToInfo -->
<!-- source: internal/plugins/iface/vpp/query.go -- detailsToInfo -->
<!-- test: internal/component/iface/metric_link_test.go TestLinkStates -->

An alert on a link that is down:

```
- alert: InterfaceLinkDown
  expr: ze_interface_state{interface=~"wan0|lan0",about="link",state="down"} == 1
  for: 1m
```

Name the interfaces that must be up, because the devices that no configured interface stands
for have this metric too. A card that is gone is not `down`: the alert `InterfaceMissing`
above finds it.

`ze_interface_events_total{interface,about="link",result}` is a counter of what happened to
the link events on their way. They change the metric of the default route of an interface. One
event can count under two results, so do not add them up:

| `result` | Meaning |
|----------|---------|
| `coalesced` | A later event replaced this one before Ze acted on it. A link that flaps during a commit gives many of these, and Ze still acts on the last state |
| `queued-while-blocked` | The event came while a commit held it up |
| `worker-waited` | Ze had to wait for a commit before it could act on this event |
| `resolver-dropped` | A part of Ze that follows the interface, such as OSPF, was too slow and lost an older event. It still gets the last state |
| `route-metric-repaired` | The metric of the default route did not agree with the link, and Ze repaired it. An event was lost, or a write of the route failed |

An interface has one link, so there is no label `unit`: an event of the device of a unit with
a `vlan-id` counts for the interface.

Ze lists the devices of the system each second. A device that no configured interface stands
for gets its lines with that listing, or before it with the first link event that names it.
While the configuration selects any interface by its MAC address (`mac match`), such a device
gets its lines with the next listing only, and its events before that are not counted. The
event does not say the MAC address, so the device can be the card of that interface.
<!-- source: internal/component/iface/metric_link.go -- noteLinkDevice, countLinkEvent, countLinkEventByName -->
<!-- source: internal/component/iface/link_queue.go -- linkEventQueue.push, resyncCarrierState -->
<!-- test: internal/component/iface/metric_link_test.go TestLinkEventCountsForTheInterfaceOfItsDevice -->

### Bond Metrics

| Metric | Type | Meaning |
|--------|------|---------|
| `ze_interface_state{interface,about="bond",state}` | gauge | 1 for the state that holds and 0 for the others. Every interface and device has it |
| `ze_interface_members{interface,about="bond",member}` | gauge | `configured`: the members that the configuration gives the bond. `active`: those that carry traffic now. Only a bond of the configuration has these two |

| State | Meaning |
|-------|---------|
| `not-configured` | The interface is no bond in the configuration |
| `disabled` | The configuration disables the bond |
| `present` | Ze reads the members of the bond |
| `missing` | The system has no such device |
| `unreadable` | Ze could not read the devices of the system or the members of this bond, or the interface plugin died |

With `802.3ad`, a member is active only while LACP both collects and distributes on it, so a
cable that is in but has no LACP partner does not count. `active` is right in the state
`present` only. In the others it can be an old value, or 0 when the bond was never read. So
ask for that state in an alert on a bond that lost a member:

```
- alert: BondMemberLost
  expr: |
    ze_interface_members{about="bond",member="active"}
      < ignoring(member) ze_interface_members{about="bond",member="configured"}
    and ignoring(state) ze_interface_state{about="bond",state="present"} == 1
  for: 1m
```

A bond whose own device is gone does not fire it: `InterfaceMissing` above does.
`ze show doctor` says which member is not active, as `doctor-iface-bond-degraded`. The mode of
the bond is not in the metrics, because you can change it while the bond exists.
<!-- source: internal/component/iface/metric_bond.go -- bondSubject, writeConfiguredMembers, writeBond -->
<!-- source: internal/component/iface/doctor_bond.go -- bondMemberIsActive, checkBondInterfaces -->
<!-- test: internal/component/iface/rate_bond_test.go TestBondMetricsGauges -->
<!-- test: internal/component/iface/metric_link_test.go TestInterfaceObjectsHaveALinkAndABond -->

### Network Instance Metrics

Each [network instance](../network-instances/index.md) of the configuration has these two, and so has
`default`, which every router has:

| Metric | Type | Meaning |
|--------|------|---------|
| `ze_network_instance_state{network_instance,about="interfaces",state}` | gauge | 1 for the state that holds and 0 for the others. `present`: the VRF device of the instance is there. `missing`: the VRF device that Ze made is gone. `unreadable`: Ze could not read the devices of the system, or the interface plugin died |
| `ze_network_instance_interfaces{network_instance,about="interfaces"}` | gauge | The interfaces that the system has in the instance |

An instance with no interface is `present` with the number 0. An instance that lost its VRF
device is `missing` with the number 0. `default` needs no device, so it is `present` once Ze
has read the system.

`default` counts every interface that is in no VRF device, also those that the configuration
does not name, such as `lo`. A port of a bridge or a bond that is in an instance does not
count, because the bridge or the bond counts for it.

VPP has no VRF device. With `interface backend vpp` an instance is its IPv4 and its IPv6 table:
`missing` says that one of them is gone, and the number counts the interfaces that are in both.
An interface that is in only one of them is on its way and counts nowhere, and a port of a
bridge counts for `default`. Ze asks VPP for the tables every five seconds, and at once after a
commit. When VPP does not answer, every instance is `unreadable` and keeps its number.
<!-- source: internal/component/iface/instance_metric.go -- instanceSubject, instanceListing.writeInstances, instanceListing.instanceOf -->
<!-- source: internal/component/iface/instance_metric_tables.go -- readInstanceTables, countByTables -->
<!-- test: internal/component/iface/instance_metric_test.go TestInstanceStateTellsGoneFromEmpty, TestDefaultInstanceCountsWhatNoInstanceHas, TestInstanceMetricFollowsTheTables -->

### Interface Work of Ze Itself

Two kinds of work are about all interfaces together, so they count for Ze itself and no label
names an interface. `link-resync` is the check that compares the routes of each interface with
its link every second. `interfaces` is the apply of a configuration to the interfaces.

| Metric | Type | Meaning |
|--------|------|---------|
| `ze_daemon_state{about="link-resync",state}`, `ze_daemon_state{about="interfaces",state}` | gauge | `present`: the interface plugin runs. `unreadable`: it died, so the numbers below stand still |
| `ze_daemon_events_total{about="link-resync",result}` | counter | Checks that met a commit: `queued-while-blocked` came while a commit held up the link events, and `worker-waited` had to wait for one |
| `ze_daemon_applies_total{about="interfaces",result="started"}` | counter | Applies that began to work on the DHCP clients and the router advertisements |

When you reload a changed interface configuration and the number of applies stands still, Ze
refused the change or did not come that far. A reload that changes nothing does not count. One
reload can count more than once, because the undo of a refused one also starts an apply. So
does the card of a network instance that comes back after the commit, with no reload at all.
Nothing counts the end, so an apply that hangs looks like one that ended.
<!-- source: internal/component/iface/metric_daemon.go -- linkResyncSubject, applySubject, countBlocked, countConfigApply -->
<!-- source: internal/component/iface/register.go -- runEngine -->
<!-- test: internal/component/iface/config_applies_test.go TestConfigAppliesCounterIsRegisteredAndCounts -->

### DHCP Client Address Metric

Each interface unit that asks for its address by DHCP publishes one series for each
address family:

| Metric | Type | Meaning |
|--------|------|---------|
| `ze_iface_dhcp_address_held{interface,unit,family}` | gauge | 1 while the client holds a lease and the address is on the interface, 0 while it has none. `family` is `ipv4` or `ipv6`. For IPv6, a delegated prefix counts as long as the interface never had an address of its own |

The value is 0 from the start of the client to its first lease, so give an alert a
short delay:

```
- alert: DHCPAddressMissing
  expr: ze_iface_dhcp_address_held == 0
  for: 2m
```

The series goes when DHCP is removed from the interface. `ze show doctor` says why there is
no address, under `doctor-iface-dhcp-no-address`.
<!-- source: internal/plugins/iface/dhcp/dhcp_address_fault_linux.go -- heldGauge, addressGauge -->

### PPPoE Client IPv6 Metrics

A home CPE on a PPPoE WAN publishes whether IPv6 reached the WAN and whether
the WAN holds a prefix for the LAN, one series per `pppoe-client` name:

| Metric | Type | Meaning |
|--------|------|---------|
| `ze_pppoe_client_ipv6cp_opened{name}` | gauge | 1 while IPv6CP is Opened and IPv6 passes on the session; 0 before it opens, after the access concentrator rejects or closes it, during an LCP restart, and once the session ends |
| `ze_iface_delegated_prefixes_held{name}` | gauge | The delegated prefixes the client's DHCPv6 lease holds. 0 means no LAN unit whose `ipv6 delegated-prefix` names this client has a /64 |
| `ze_pppoe_client_renegotiations_total{name}` | counter | Network-phase LCP renegotiations the client started |

An alert on `ze_pppoe_client_ipv6cp_opened == 1 and
ze_iface_delegated_prefixes_held == 0` finds a WAN with IPv6 whose ISP has not
delegated a prefix. `show interface pppoe-client` shows the prefixes and the
lifetimes that remain.

<!-- source: internal/component/l2tp/pppoeclient/metrics.go -- bindClientMetrics, recordIPv6CPOpened -->
<!-- source: internal/component/iface/delegated_lease.go -- delegations.record, publishHeld -->

### Loc-RIB Import Policy Metrics

An import chain (`<protocol> filter import`, `rib filter import`) can hide a
path: the Loc-RIB keeps it but never selects it. These two series count what
the chains hid, labelled by the protocol that offered the path. What each
hidden path is and which chain hid it: `show rib <prefix>`
([route policy](../route-policy/index.md)).

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `ze_rib_policy_hidden_paths` | gauge | `source` | Paths of that source the Loc-RIB holds hidden now |
| `ze_rib_policy_rejected_total` | counter | `source`, `chain` (`source` or `central`) | Rejections. Every route a protocol offers that a chain rejects counts once; a reload counts a stored path again only when its verdict changes |
<!-- source: internal/core/rib/locrib/policy_metrics.go -- SetPolicyMetricsRegistry, accountStored, accountRemoved -->

### IRR Refresh Metrics

The `irr` plugin fetches every IRR prefix list, for BGP and for the firewall. A
refresh that fails keeps the old list in force, so these series and `ze doctor`
are how you learn that a list is not refreshed
([IRR filtering](../irr-filtering/index.md)).

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `ze_irr_refresh_outcomes_total` | counter | `result` | Fetches of an AS-SET by outcome, and PeeringDB questions that failed |
| `ze_irr_data_age_seconds` | gauge | | Age of the oldest prefix data stored for the configured server, as of the plugin's last pass |

| `result` | Meaning | What stays in force |
|----------|---------|---------------------|
| `stored` | The server answered with prefixes, and the list was stored | The new list |
| `empty` | The server answered with no prefixes | The old list, marked stale; `ze doctor` reports `doctor-irr-list-stale` |
| `error` | The server did not answer | The old list; `ze doctor` reports `doctor-irr-refresh-overdue` |
| `store-failed` | The answer was too large, or could not be stored | The old list |
| `discovery-failed` | PeeringDB did not answer which AS-SET an AS number uses | The AS-SET chosen before; `ze doctor` reports `doctor-irr-refresh-overdue` |
| `panic` | A defect stopped the fetch or the question | The old list and AS-SET |

One refresh can count twice: `discovery-failed` for the PeeringDB question, and
the outcome of the list's own fetch.
<!-- source: internal/plugins/irr/metrics.go -- setMetricsRegistry, countOutcome, publishMetrics -->
<!-- source: internal/plugins/irr/owner.go -- refreshSet, discoverASN -->

### Service Source Access Refusal Metrics

Every socket service with `allow-from` and `deny-from` exports a counter vector
labeled by `reason` (`denied` when a `deny-from` prefix wins or ties, or
`not-allowed` when no `allow-from` prefix matches or the peer address is
unreadable). Refusals are counted rather than logged at warn or error level per
connection so floods do not saturate logs. WireGuard source-access drops are
enforced in the firewall and counted on each term in
`show firewall ruleset | limit name wireguard_source_access`.

| Service | Metric | Labels | Notes |
|---------|--------|--------|-------|
| SSH | `ze_ssh_source_refused_total` | `reason` | Closed before SSH banner |
| Web UI | `ze_web_source_refused_total` | `reason` | Closed before TLS |
| Fleet UI | `ze_web_fleet_streams_open` | none | Open fleet live-event streams |
| Fleet UI | `ze_web_fleet_render_failures_total` | none | Failed fleet page/fragment renders |
| REST API | `ze_rest_source_refused_total` | `reason` | Closed before HTTP |
| gRPC API | `ze_grpc_source_refused_total` | `reason` | Closed before HTTP/2 |
| gNMI | `ze_gnmi_source_refused_total` | `reason` | Closed before HTTP/2 |
| MCP | `ze_mcp_source_refused_total` | `reason` | Closed before HTTP |
| Looking glass | `ze_lg_source_refused_total` | `reason` | Closed before TLS |
| Prometheus exporter | `ze_prometheus_source_refused_total` | `reason` | Closed before HTTP |
| Plugin hub | `ze_plugin_hub_source_refused_total` | `reason` | Closed before TLS (forked plugins always admitted) |
| BMP collector | `ze_bmp_source_refused_total` | `reason` | Closed before BMP session |
| Image server | `ze_image_server_source_refused_total` | `reason` | Closed before HTTP |
| TFTP server | `ze_tftp_server_source_refused_total` | `reason` | Answered TFTP `ERROR 2` |
| L2TP | `ze_l2tp_source_refused_total` | `reason` | Silently dropped on listening UDP socket |
| RADIUS CoA / DM | `ze_radius_coa_source_refused_total` | `reason` | Silently discarded (RFC 5176 Section 6.1) |
| AS112 | `ze_as112_source_refused_total` | `reason` | Silently dropped (HTTP `403` on DoH) |
| GeoDNS | `ze_geodns_source_refused_total` | `reason` | Answered `RCODE REFUSED` |
| LAN DNS resolver | `ze_dns_resolver_source_refused_total` | `reason` | Answered `RCODE REFUSED`; `ze_dns_resolver_refused_total{reason="acl"}` counts both reasons together |

<!-- source: internal/core/sourceaccess/policy.go -- Counters.Admit -->
<!-- source: internal/component/ssh/metrics.go -- countSSHSourceRefusal -->
<!-- source: internal/component/web/metrics.go -- countWebSourceRefusal -->
<!-- source: internal/component/api/rest/metrics.go -- countRESTSourceRefusal -->
<!-- source: internal/component/api/grpc/metrics.go -- countGRPCSourceRefusal -->
<!-- source: internal/component/gnmi/metrics.go -- initGNMIMetrics, sourceRefusedTotal -->
<!-- source: internal/component/mcp/metrics.go -- CountSourceRefusal -->
<!-- source: internal/component/lg/metrics.go -- countLGSourceRefusal -->
<!-- source: internal/component/telemetry/exporter/server.go -- ze_prometheus_source_refused_total -->
<!-- source: internal/component/plugin/ipc/source_access.go -- SetHubAccessMetrics -->
<!-- source: internal/component/bgp/plugins/bmp/metrics.go -- metricBMPSourceRefused -->
<!-- source: internal/plugins/imageserver/metrics.go -- metricImageServerSourceRefused -->
<!-- source: internal/plugins/tftpserver/metrics.go -- ze_tftp_server_source_refused_total -->
<!-- source: internal/component/l2tp/reader_metrics.go -- countSourceRefusal -->
<!-- source: internal/component/l2tp/plugins/authradius/metrics.go -- coaSourceRefused -->
<!-- source: internal/plugins/as112/metrics.go -- sourceRefused -->
<!-- source: internal/plugins/geodns/metrics.go -- sourceRefused -->
<!-- source: internal/plugins/dnsresolver/metrics.go -- buildMetrics, countSourceRefusal -->

### AAA Login-Service and Management Login Refusal Metrics

Ze counts every login attempt refused by `system authorization login-service` as well as per-surface credential and rate-limit refusals on gNMI and the looking glass, so operators can spot misconfigured sets, blocked automation, or online credential-guessing directly.

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `ze_aaa_login_service_refused_total` | counter | `service` | Login attempts refused by `system/authorization/login-service`, labeled by target login service (`ssh`, `web`, `looking-glass`, `rest`, `grpc`, `gnmi`, `mcp`, or `unknown` when unnamed) |
| `ze_gnmi_login_refused_total` | counter | `reason` | Total gNMI login attempts refused, labeled by `reason` (`credential` for missing/malformed/invalid credentials or login-service exclusion, `limit` for the refused-login limit of one client, answered `ResourceExhausted`) |
| `ze_lg_login_refused_total` | counter | `reason` | Total looking-glass login attempts refused, labeled by `reason` (`credential` for wrong secret/password, unknown user, or login-service exclusion, `limit` for the refused-login limit of one client, answered HTTP `429`) |
<!-- source: internal/component/aaa/login_profiles.go -- registerAAAMetrics, bindAAAMetrics, countLoginServiceRefused, refuseLoginService -->
<!-- source: internal/component/gnmi/metrics.go -- initGNMIMetrics, loginRefusedTotal -->
<!-- source: internal/component/lg/metrics.go -- bindLGMetrics, countLGLoginRefused -->

### BGP Metrics
<!-- source: internal/component/bgp/reactor/reactor_metrics.go -- initReactorMetrics, metricLabelNetworkInstance -->

Every per-instance and per-peer BGP reactor, BGP RIB, Adj-RIB-In, RPKI
validation, community-filter, and redistribute-replay Prometheus metric carries
the `network_instance` label, set to `"default"` on the default instance and to
the VRF name on named [network instances](../network-instances/index.md#bgp-in-a-network-instance).
Process-wide gauges (`ze_uptime_seconds`, `ze_cache_entries`,
`ze_forward_workers_active`, `ze_bgp_pool_used_ratio`, `ze_attr_pool_*`,
`ze_rpki_vrps_cached`, `ze_rpki_sessions_active`) report the shared single
process across all instances and omit `network_instance`. Removing a named
instance's `bgp` block deletes its per-instance gauge series.

#### Instance

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `ze_info` | gauge | `version`, `router_id`, `local_as`, `network_instance` | Instance info |
| `ze_uptime_seconds` | gauge | - | Seconds since reactor started |
| `ze_peers_configured` | gauge | `network_instance` | Number of configured peers |
| `ze_cache_entries` | gauge | - | UPDATE cache entry count |

#### Selected output

The deciding BGP RIB exposes its current output obligations without creating a
time series per route or Session. These gauges use the RIB's existing ten-second
refresh. A failed batch remains owed until final reconciliation; completed
suppression counts as a completed batch because its old output was retired.

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `ze_rib_selected_current_keys` | gauge | `network_instance` | Current selected native keys |
| `ze_rib_selected_destinations` | gauge | `network_instance` | Admitted destination Sessions |
| `ze_rib_selected_pending_keys` | gauge | `network_instance` | Pending reconciliation keys across current destinations |
| `ze_rib_selected_inflight_keys` | gauge | `network_instance` | Keys in final-writer batches currently in flight |
| `ze_rib_selected_failed_destinations` | gauge | `network_instance` | Current destinations with an unresolved output failure. A route refresh that waits a few seconds at the start of a session is not counted |
| `ze_rib_selected_batches_total` | counter | `outcome`, `network_instance` | Batches by `outcome`: `completed` or `failed` |

<!-- source: internal/component/bgp/plugins/rib/rib.go -- SetMetricsRegistry -->
<!-- source: internal/component/bgp/plugins/rib/rib_selected_metrics.go -- updateSelectedMetrics, recordSelectedBatch -->

#### Per-Peer

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `ze_peer_state` | gauge | `peer`, `network_instance` | Peer lifecycle (0=stopped, 1=connecting, 2=passive, 3=established, 4=idle-hold) |
| `ze_peer_fsm_state` | gauge | `peer`, `network_instance` | BGP session state using RFC 4273 numbering (1=Idle, 2=Connect, 3=Active, 4=OpenSent, 5=OpenConfirm, 6=Established) |
| `ze_peer_filter_data_wait` | gauge | `peer`, `network_instance` | 1 while an import filter without its data keeps the peer from starting, before Ze dials or before it sends its OPEN; 0 otherwise |
| `ze_peer_address_wait` | gauge | `peer`, `network_instance` | 1 while the peer does not start because no interface has its local address; 0 otherwise |
| `ze_peer_messages_received_total` | counter | `peer`, `type`, `network_instance` | Messages received (type: update, keepalive, open, notification, refresh, eor) |
| `ze_peer_messages_sent_total` | counter | `peer`, `type`, `network_instance` | Messages sent (type: update, keepalive, open, notification, refresh, eor) |

The label of `ze_peer_fsm_state`, `ze_peer_filter_data_wait` and
`ze_peer_address_wait` identifies the remote endpoint, including the BGP port
(`192.0.2.7:179` or `[2001:db8::7]:179`). A configured or learned peer without an
attached session reports Idle. Ze removes the three series when the peer leaves
the reactor.

A new peer can wait for a short time while its lists are fetched. After one
minute `ze show doctor` also reports it as `doctor-bgp-peer-awaits-filter-data`, with
the reason and the command that repairs it. A peer that waits one minute for its
local address is reported as `doctor-bgp-peer-awaits-address`.
<!-- source: internal/component/bgp/reactor/peer_local_address.go -- setAddressWaitLocked, addressWaitFinding -->
<!-- source: internal/component/bgp/reactor/reactor_metrics.go -- initReactorMetrics, bindPeerGauges, deletePeerGauges -->
<!-- source: internal/component/bgp/reactor/peer_readiness.go -- setFilterWaitLocked, filterWaitFinding -->
<!-- source: internal/core/bgp/fsmstate/fsmstate.go -- State.Number -->

#### Received Routes Refused For Room

`bgp-adj-rib-in` keeps the routes that each peer sent. When it has no room for one, it
does not store it, and removes the older route that it replaces. These metrics are there for
each peer of the configuration, before its first session, and go when the peer leaves the
configuration.

| Metric | Type | Meaning |
|--------|------|---------|
| `ze_bgp_peer_routes_total{bgp_peer,network_instance,about="adj-rib-in",direction="in",result="refused"}` | counter | Received routes that were refused. It counts each of them, and the log line and the report come once a minute at most |
| `ze_bgp_peer_state{bgp_peer,network_instance,about="adj-rib-in",state}` | gauge | 1 for the state that holds and 0 for the other. `present`: the plugin runs. `unreadable`: it died, so the count is old |

`bgp_peer` is the name that the configuration gives the peer, and not its address. The
members of a dynamic group have no name there, so they are counted together under the name of
the group. A peer that has the name of a dynamic group shares its count. A peer that was made
by a command is not in the configuration, and has no count: `ze show doctor` reports its
refused routes too.

An alert on refused routes:

```
- alert: BGPRoutesRefused
  expr: increase(ze_bgp_peer_routes_total{about="adj-rib-in",result="refused"}[5m]) > 0
```

`ze show doctor` has the reason and the fix, as `doctor-bgp-adj-rib-in-store-full`.

`bgp-rib`, which chooses the best routes, has the same two metrics with `about="rib"`. They
count the received routes that it refused because its attribute tables have no room. The
report is `doctor-bgp-rib-table-full`. An alert without the `about` label covers both.
<!-- source: internal/component/bgp/plugins/rib/refused_route_metric.go -- ribRoutesSubject, countRefusedRoute -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/refused_route_metric.go -- receivedRoutesSubject, metricPeers, countRefusedRouteLocked -->
<!-- test: internal/component/bgp/plugins/adj_rib_in/refused_route_test.go TestRefusedRouteCounterExistsFromConfiguration -->

#### Session Lifecycle

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `ze_peer_sessions_established_total` | counter | `peer`, `network_instance` | Times the session reached Established |
| `ze_peer_session_flaps_total` | counter | `peer`, `network_instance` | Sessions dropped from Established |
| `ze_peer_state_transitions_total` | counter | `peer`, `from`, `to`, `network_instance` | Peer lifecycle transitions. The state labels are `stopped`, `connecting`, `passive`, `established` and `idle-hold`. |
| `ze_peer_notifications_sent_total` | counter | `peer`, `code`, `subcode`, `network_instance` | NOTIFICATION messages sent |
| `ze_peer_notifications_received_total` | counter | `peer`, `code`, `subcode`, `network_instance` | NOTIFICATION messages received |
| `ze_peer_session_duration_seconds` | gauge | `peer`, `network_instance` | Seconds since the session established |
| `ze_bgp_open_in_established_total` | counter | `peer`, `network_instance` | OPEN messages refused because the connection was already in Established or OpenConfirm |
| `ze_bgp_open_rejected_bad_peer_as_total` | counter | `peer`, `network_instance` | OPEN messages refused with NOTIFICATION 2/2 Bad Peer AS |
| `ze_bgp_connect_retry_counter` | gauge | `peer`, `network_instance` | RFC 4271 ConnectRetryCounter: times this peer has tried to establish a session since the last operator start or stop |

Match `passive` in lifecycle transition queries that used to match `active`.

A non-zero `ze_bgp_open_in_established_total` names a peer that tried to
re-negotiate mid-session. Ze answers it with a Finite State Machine Error
(code 5, subcode 2 or 3) and closes the connection.

A nonzero `ze_bgp_open_rejected_bad_peer_as_total` means Ze refused the AS in a peer's OPEN.
Check the remote AS on both routers. For example, with
`session { asn { local 64500; remote 64501; } }`, Ze expects the peer to announce AS 64501.
During an iBGP migration, `session > asn > migration` lets the peer use either AS in the migration pair
(RFC 7705 Section 4.2). Ze always rejects AS 0 (RFC 7607 Section 2).
After a refusal, Ze closes the connection and the peer retries.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- session asn -->
<!-- source: internal/component/bgp/reactor/session_open_as.go -- rejectOpenPeerAS -->

`ze_bgp_connect_retry_counter` is mandatory session attribute 2 of RFC 4271
Section 8, "the number of times a BGP peer has tried to establish a peer
session". The BGP FSM raises it by one on each teardown RFC 4271 Section 8.2.2
gives an increment clause: a hold-timer expiry, a header or OPEN error, a
NOTIFICATION, an UPDATE error, a mid-session TCP failure, and any event the
state does not expect. Two events set it back to zero, and only these two: the
operator starts the peer, and the operator stops it. A reconnect does not,
which is what makes the value a history rather than a flag.

It is a GAUGE, not a counter. Those operator resets make the value go down, and
a Prometheus counter that goes down reads as a counter reset to `rate()`. Use
the value directly, not a rate: it already IS a count.

Read the same number per peer with `show bgp peer | limit ip <address>`, field
`connect-retry-counter`.
<!-- source: internal/component/bgp/reactor/reactor_metrics.go -- initReactorMetrics -->
<!-- source: internal/component/bgp/reactor/session_handlers.go -- handleOpen -->
<!-- source: internal/component/bgp/fsm/connect_retry_counter.go -- ConnectRetryCounter -->

#### Startup and Connection Timing

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `ze_plugin_startup_seconds` | histogram | - | WaitForPluginStartupComplete duration |
| `ze_api_ready_seconds` | histogram | - | WaitForAPIReady duration |
| `ze_peer_dial_seconds` | histogram | `peer`, `result`, `network_instance` | TCP dial duration (result: ok, fail) |
| `ze_peer_connect_attempt_seconds` | histogram | `peer`, `network_instance` | Full connection attempt (runOnce) duration |
| `ze_peer_connect_attempts_total` | counter | `peer`, `network_instance` | Connection attempts |
| `ze_peer_backoff_seconds` | histogram | `peer`, `network_instance` | Backoff wait duration before retry |
<!-- source: internal/component/bgp/reactor/reactor_metrics.go -- initReactorMetrics -->

#### Forward Pool / Congestion

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `ze_forward_workers_active` | gauge | - | Active forward pool workers |
| `ze_bgp_pool_used_ratio` | gauge | - | Global overflow pool utilization (0.0 = empty, 1.0 = full) |
| `ze_bgp_overflow_items` | gauge | `peer`, `network_instance` | Items in per-destination overflow buffer |
| `ze_bgp_overflow_ratio` | gauge | `source`, `network_instance` | Per-source overflow ratio: overflowed / (forwarded + overflowed) |

#### Attribute Index

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `ze_bgp_update_span_spill_total` | counter | `peer`, `network_instance` | Received UPDATEs whose attribute count exceeded the inline span capacity |
| `ze_bgp_update_nlri_malformed_total` | counter | `peer`, `action`, `network_instance` | Received typed NLRIs (BGP-MUP) with a malformed body: `withdrawn` when treated as withdrawn, `discarded` when no route key forms to withdraw them by |

Ze indexes the path attributes of every received UPDATE once, on the receive
goroutine, and holds the first 8 spans inline. A 9th attribute puts the remainder
on the heap and increments this counter. A public-internet corpus of 112M routes
has a maximum of 10 attributes and 99.9% at 8 or fewer, so a steady rate here
means either an unusual peer or an attribute set worth raising the inline size
for.

The count is taken over the attributes Ze publishes, not over the attributes the
peer sent. Ordinary sessions first drop unrecognized non-transitive attributes;
route-server client sessions retain them. Thus a nine-attribute UPDATE with two
such attributes stays below the inline limit on an ordinary session, but not
necessarily on a route-server client session. Partial-bit normalization and
other publication-time repairs also precede index construction. This counter
does not measure the untouched wire attribute set.
<!-- source: internal/core/bgp/attribute/span.go -- SpanInline -->
<!-- source: internal/component/bgp/reactor/session_validation.go -- publishBase -->

#### Egress Modification Failures

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `ze_bgp_update_modify_failed_total` | counter | `reason`, `network_instance` | An egress modification could not be applied to a route |

A non-zero value means a configured modification (a next-hop rewrite, a community
strip, a private-ASN removal) did not fit the route it applied to. The `reason`
label set is closed: `malformed`, `overflow`, `attr-length-range`,
`withdrawn-size`, `no-handler`, `handler-fault`, and `truncated`.
The `no-failure` sentinel must never be emitted as a failure. An unnamed internal
reason raises a `BUG` assertion instead of producing an `unclassified` label.
<!-- source: internal/component/bgp/reactor/forward_modify_failure.go -- modifyFailure -->

Treat any increment as a policy that did not take effect. Ze counts the failure
at the point the modification is built, on all five paths that build one: the
forward rail, the route-server rail, the ingress and egress policy chains, and
the RFC 9494 stale re-advertise rail.
<!-- source: internal/component/bgp/reactor/forward_build.go -- buildModifiedPayload -->

#### Well-Known Community Suppressions

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `ze_bgp_wellknown_community_suppressed_total` | counter | `community`, `network_instance` | A route was withheld from one destination peer by an RFC 1997 well-known community |

An increment means a route ze received carrying NO_EXPORT, NO_ADVERTISE or
NO_EXPORT_SUBCONFED was not advertised to a peer that community forbids. One
observation is one destination, so a route withheld from 20 peers counts 20. The
suppression is not configurable and is never logged per route, so this counter is
the only place an operator sees it.
<!-- source: internal/component/bgp/reactor/forward_wellknown.go -- wellKnownAllowsEgress -->

#### Adj-RIB-Out Silences

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `ze_bgp_adj_rib_out_suppressed_total` | counter | `peer`, `network_instance` | Routes not sent to the peer because it already held them with the same attributes |
| `ze_bgp_adj_rib_out_withheld_total` | counter | `peer`, `network_instance` | Route withdrawals not sent to the peer because the session had advertised nothing for them to name |
| `ze_bgp_adj_rib_out_held_for_rib_total` | counter | `peer`, `network_instance` | Direct route withdrawals held back from the peer because the RIB's selected route holds the prefix |

Each counter names one reason a route produced no UPDATE toward a peer, so a
peer that received nothing can be told apart from a route that was dropped.
A suppression is a duplicate: the announcement matches what the peer already
holds, and resending it would change nothing. A withheld withdrawal arrives
before the session advertised any route, so there is nothing for it to
withdraw (RFC 4271 Section 4.3); `send bgp` answers it with a warning naming the
peer. A withdrawal held for the RIB is a direct withdrawal of a prefix whose
route on the peer is the RIB's selection, not a direct one, so the withdrawal
has nothing of its own to take away; the command answers that the RIB's
selected route holds this prefix on the peer.

The counters are refreshed with the other periodic peer metrics, so a scrape
can trail the event by one refresh interval. They keep counting across session
resets and are removed with the peer.
<!-- source: internal/component/bgp/reactor/reactor_metrics.go -- exportAdjRIBOutCounters, updatePeriodicMetrics -->
<!-- source: internal/component/bgp/reactor/adj_rib_out.go -- recordSuppressed, recordWithheld, recordHeldForRIB -->

#### AS_SET Withdrawals

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `ze_bgp_as_set_withdrawn_total` | counter | `network_instance` | A route was written to a peer as a withdrawal because its AS_PATH or AS4_PATH held an AS_SET or AS_CONFED_SET |

RFC 9774 Section 3 forbids advertising a set, so the writer sends the
withdrawal form of such an UPDATE instead, whatever produced it (a static route
with a raw `attribute`, `update hex`, a plugin). The counter adds the number of
routes the UPDATE announced. A warning line, at most one a second for each
peer, names the peer and the route count and says to remove the set segment.
<!-- source: internal/component/bgp/reactor/session_rfc9774.go -- writeUpdateAsWithdrawal -->

The `community` label set is closed and holds three values: `no-advertise`,
`no-export-subconfed`, `no-export`. A route carrying more than one is counted
under the strictest, so one suppressed route is always one observation.
<!-- source: internal/component/bgp/wireu/wellknown.go -- WellKnown.BlockingName -->

The counter says nothing about withdrawals. RFC 1997 forbids ADVERTISING such a
route, so a suppressed destination still receives the withdrawals of the same
UPDATE and keeps no route ze cannot take back.

#### Announces Refused For Size

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `ze_bgp_announce_dropped_oversize_total` | counter | `rail`, `stage` | An announce did not fit its build buffer and was not sent to that peer |

An increment means a route never reached one peer. Ze queries the encoded size
before it writes, so no truncated UPDATE goes out: the announce is abandoned
whole. Nothing else reports this to the operator, because the peer is not
notified and the session is not disturbed.
<!-- source: internal/component/bgp/reactor/announce_metrics.go -- recordAnnounceDroppedOversize -->

Both label sets are closed. `rail` is `batch` for an announce built from the API
and `queued` for one built from the RIB. `stage` is `nlri` when the prefix block
did not fit and `attributes` when the path-attribute block did not.
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- logAnnounceTooLarge -->
<!-- source: internal/component/bgp/reactor/peer_rib_routes.go -- logRIBRouteTooLarge -->

A `batch` increment also reaches the caller: `AnnounceNLRIBatch` returns
`errAnnounceTooLarge`, which the dispatcher turns into a `StatusError` response,
so a plugin sees its own announce refused. A `queued` increment has no such
channel and the counter is the only signal besides the log line. Act on either by
sending fewer prefixes per announce, or by reducing the attributes on the route.

#### Sends Refused By The Bus Filter

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `ze_bus_send_refused_total` | counter | `participant`, `message` | Counts sends refused by the compiled bus filter. |

For a BGP send, `participant` identifies the endpoint and `message` is
`bgp:update`, `bgp:refresh` or `bgp:raw`. A command aimed at several peers
increments the counter once for each refused peer. The others can still receive
the message. The accompanying warning names the refused peer and the filter
change that would permit the send. A command with no sender increments the
counter once with participant `unset` and reaches no peer.

Look for a changed peer selector or a narrowed bus filter when a series starts
rising. The same counter records other refused bus messages, so select the BGP
message when investigating peer output. An operator's BGP command is authorized
through AAA and bypasses the plugin send filter.
<!-- source: internal/component/bgp/reactor/send_permission.go -- filterPermittedPeers, sendPermissionDenied, sendNoSenderDenied -->
<!-- source: internal/component/plugin/dispatch/bus_refusal.go -- RecordBusSendRefused, ReportBusSendRefusal -->

#### Prefix Limits (RFC 4486)

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `ze_bgp_prefix_count` | gauge | `peer`, `family`, `mode`, `network_instance` | Current prefix count |
| `ze_bgp_prefix_maximum` | gauge | `peer`, `family`, `network_instance` | Configured hard maximum |
| `ze_bgp_prefix_warning` | gauge | `peer`, `family`, `network_instance` | Warning threshold |
| `ze_bgp_prefix_warning_exceeded` | gauge | `peer`, `family`, `mode`, `network_instance` | 1 if count >= warning |
| `ze_bgp_prefix_ratio` | gauge | `peer`, `family`, `mode`, `network_instance` | count / maximum (0.0 to 1.0+) |
| `ze_bgp_prefix_maximum_exceeded_total` | counter | `peer`, `family`, `mode`, `network_instance` | Times maximum exceeded |
| `ze_bgp_prefix_teardown_total` | counter | `peer`, `network_instance` | Sessions torn down for prefix limit |
| `ze_bgp_prefix_stale` | gauge | `peer`, `network_instance` | 1 if prefix data older than 6 months |

The `mode` label carries the closed per-family counting mode (`offered` or `installed`) configured via `session { family { <afi/safi> { prefix { count offered|installed; } } } }`. Static limit gauges (`ze_bgp_prefix_maximum`, `ze_bgp_prefix_warning`) and peer-level metrics (`ze_bgp_prefix_teardown_total`, `ze_bgp_prefix_stale`) omit `mode`. When a peer is removed or reloaded with a different `count` mode, obsolete `(peer, family, mode)` series are deleted so scrapes reflect only the active mode.

**PromQL migration:** Existing selectors matching `{peer, family}` continue to match unchanged after the `mode` label is added. Aggregations grouped with `by (peer, family)` should include `mode` (`by (peer, family, mode)`) when separating or surfacing which counting mode produced a peer's series.
<!-- source: internal/component/bgp/reactor/reactor_metrics.go -- initReactorMetrics -->
<!-- source: internal/component/bgp/reactor/session_prefix.go -- setPrefixCountMetric, deletePeerPrefixMetrics -->

### Managed Fleet Metrics

A hub serving managed clients exports fleet session, fetch, hash-chain, and registry
persistence metrics:

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `ze_managed_clients_declared` | gauge | | Managed clients declared in the running hub configuration |
| `ze_managed_clients_connected` | gauge | | Managed clients currently connected to the hub |
| `ze_managed_handshakes_pending` | gauge | | Unauthenticated managed handshakes in progress (capped at 32) |
| `ze_managed_config_fetch_total` | counter | `result` | Config fetch requests (`served`, `current`, `no-config`, `error`) |
| `ze_managed_config_changed_pushed_total` | counter | | `config-changed` notifications pushed to connected clients |
| `ze_managed_device_records_written_total` | counter | `result` | Persisted device history writes (`ok` or `failed`) |
| `ze_managed_config_held_total` | counter | `result` | Held config uploads recorded on the hub |
| `ze_managed_chain_mismatches_total` | counter | | Managed configuration SHA-1 hash chain mismatches observed by the hub on client messages and replies |
| `ze_managed_chain_resyncs_total` | counter | `method`, `result` | Hub hash chain resync outcomes (`method`: `diff`, `full`, `reanchor`, `result`: `ok`, `failed`) |
<!-- source: internal/component/managed/hub/managed_serve.go -- NewManagedServer -->

A managed client exports its local hash-chain counters on its own Prometheus endpoint:

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `ze_managed_client_chain_mismatches_total` | counter | | Configuration hash chain mismatches detected by the managed client |
| `ze_managed_client_resyncs_total` | counter | `method`, `result` | Configuration resync attempts performed by the managed client (`method`: `diff`, `full`, `result`: `applied`, `fallback`, `failed`) |
<!-- source: internal/component/managed/chain.go -- newClientChainMetrics -->

### Traffic Control Qdisc and Class Metrics

Whenever `telemetry { prometheus { enabled true; } }` is active on Linux, a 1-second push collector exports live kernel queueing discipline and class statistics. This collector runs independently of `netdata.enabled` and requires no `traffic { control { } }` block.

Cumulative kernel counters use the `_total` suffix as gauges because Linux traffic control counters reset on qdisc replacement and wrap at 32 bits. Stale label tuples are removed automatically when interfaces, qdiscs, or classes disappear. Read failures raise `doctor-traffic-qdisc-metrics-read-failed`. Under the VPP data plane, Ze omits these series instead of publishing fake zeros.

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `ze_traffic_qdisc_bytes_total` | gauge | `interface`, `qdisc`, `handle` | Qdisc transmitted bytes (raw kernel counter) |
| `ze_traffic_qdisc_packets_total` | gauge | `interface`, `qdisc`, `handle` | Qdisc transmitted packets (raw kernel counter) |
| `ze_traffic_qdisc_qlen` | gauge | `interface`, `qdisc`, `handle` | Qdisc instantaneous queued packets |
| `ze_traffic_qdisc_backlog_bytes` | gauge | `interface`, `qdisc`, `handle` | Qdisc instantaneous queued bytes |
| `ze_traffic_qdisc_drops_total` | gauge | `interface`, `qdisc`, `handle` | Qdisc dropped packets (raw kernel counter) |
| `ze_traffic_qdisc_overlimits_total` | gauge | `interface`, `qdisc`, `handle` | Qdisc rate-limit overlimit events (raw kernel counter) |
| `ze_traffic_qdisc_requeues_total` | gauge | `interface`, `qdisc`, `handle` | Qdisc requeued packets (raw kernel counter) |
| `ze_traffic_class_bytes_total` | gauge | `interface`, `qdisc`, `class`, `handle` | Class transmitted bytes (raw kernel counter) |
| `ze_traffic_class_packets_total` | gauge | `interface`, `qdisc`, `class`, `handle` | Class transmitted packets (raw kernel counter) |
| `ze_traffic_class_qlen` | gauge | `interface`, `qdisc`, `class`, `handle` | Class instantaneous queued packets |
| `ze_traffic_class_backlog_bytes` | gauge | `interface`, `qdisc`, `class`, `handle` | Class instantaneous queued bytes |
| `ze_traffic_class_drops_total` | gauge | `interface`, `qdisc`, `class`, `handle` | Class dropped packets (raw kernel counter) |
| `ze_traffic_class_overlimits_total` | gauge | `interface`, `qdisc`, `class`, `handle` | Class rate-limit overlimit events (raw kernel counter) |
| `ze_traffic_class_requeues_total` | gauge | `interface`, `qdisc`, `class`, `handle` | Class requeued packets (raw kernel counter) |
<!-- source: internal/component/traffic/metrics.go -- newStatsGaugeSet, qdiscMetricsPoller -->

### Access and Security Protocol Metrics

Untrusted wire parse errors and IKE datagram send failures are counted here rather than emitted as per-packet warnings:

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `ze_ipsec_malformed_inbound_total` | gauge | - | Cumulative inbound IKE packets that failed wire parsing and were dropped while SA state stayed unchanged (RFC 7296 Section 2.4) |
| `ze_ipsec_send_failures_total` | gauge | `peer`, `kind` | Cumulative IKE datagram send failures on established sessions and path probes (`kind`: `ike`, `path-probe-df-clear`) |
| `ze_ppp_malformed_frames_total` | counter | `protocol`, `reason` | Malformed PPP frames or control packets discarded by the session parser. `protocol` is `frame`, `lcp`, `ipcp`, or `ipv6cp`. `reason` is `parse-error` or `echo-missing-magic`. |
| `ze_pppoe_discovery_parse_errors_total` | counter | - | Malformed PPPoE discovery frames discarded by `dispatchDiscovery` before server handling (separate from well-formed `ze_pppoe_discovery_refusals_total`) |

<!-- source: internal/component/ike/engine/metrics.go -- RegisterMetrics, countMalformedInbound, countSendFailure -->
<!-- source: internal/component/l2tp/ppp/metrics.go -- initPPPMetrics, countMalformedFrame -->
<!-- source: internal/component/l2tp/pppoe/metrics.go -- initPPPoEMetrics, countDiscoveryParseError -->

### Container Metrics

In builds with the `ze_container` tag, the `container` plugin exports runtime
state, health-check, and out-of-memory kill metrics for configured container
instances. Per-instance series are removed when a container leaves the
configuration, and health-check series are also removed when `health-check` is
removed on reload. See [Containers](../containers/index.md#prometheus-metrics) for
operator context.

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `ze_container_instances` | gauge | `state` | Count of configured containers in each of the six states (`running`, `waiting-image`, `restarting`, `stopped`, `disabled`, `failed`), including `0` for unused states |
| `ze_container_instance_running` | gauge | `name` | `1` while the container is `running`, `0` otherwise |
| `ze_container_instance_restarts_total` | counter | `name` | Total automatic restarts after the first start |
| `ze_container_instance_last_exit_status` | gauge | `name` | Last recorded exit code, or `128 + signal` when ended by a signal (deleted when unset) |
| `ze_container_instance_oom_kills_total` | counter | `name` | Total out-of-memory kills recorded in each container's control group |
| `ze_container_instance_healthy` | gauge | `name` | `1` when health status is `healthy`, `0` when `health-check` is configured and status is `starting`, `unhealthy`, or not running |
| `ze_container_instance_health_checks_total` | counter | `name`, `result` | Total completed health-check probes by outcome (`healthy`, `unhealthy`, `timeout`, `error`) |

<!-- source: internal/plugins/container/metrics.go -- bindMetrics, syncStateMetrics, deleteInstanceMetrics, setInstanceHealthy, incInstanceHealthCheck, deleteInstanceHealthMetrics, addOOMKills, incRestarts -->

### VPP Metrics

In builds with the `ze_vpp` tag and `vpp { enabled true; }`, Ze polls the VPP
stats segment on `vpp.stats.poll-interval` (default 30s) and exports selectable
stat groups to the shared Prometheus registry. When `vpp.stats.groups` is
omitted, Ze polls six default groups (`interfaces`, `nodes`, `system`,
`errors`, `buffer-pools`, `memory`); `workers` is opt-in. Selecting any group
replaces the default six, and changes to `groups` or `poll-interval` apply live
without restarting managed VPP. See [VPP Data Plane](../vpp/index.md#observing-what-vpp-is-doing)
for configuration, `per-node-counters`, and commit/doctor checks.

Each enabled group polls independently. A failing group sets
`ze_vpp_stats_group_up{group}` to `0`, clears its stale labeled series, and
raises `doctor-vpp-stats` while healthy groups keep updating and
`ze_vpp_stats_up` stays `1`. Disabled groups emit no series and have their
`ze_vpp_stats_group_up` label deleted. `ze_vpp_error_count_total` uses a
`GaugeVec` with `_total` because VPP statseg error counters are raw cumulative
dataplane counters summed across worker threads that reset on VPP restart.

| Metric | Type | Labels | Group | Description |
|--------|------|--------|-------|-------------|
| `ze_vpp_stats_up` | gauge | - | connection | `1` while the stats segment is connected and at least one enabled group succeeded; `0` when disconnected or every enabled group failed |
| `ze_vpp_stats_group_up` | gauge | `group` | all enabled | `1` when the named group's last poll succeeded; `0` on poll failure (deleted when the group is disabled) |
| `ze_vpp_interface_rx_packets` | counter | `interface` | `interfaces` | VPP interface received packets |
| `ze_vpp_interface_tx_packets` | counter | `interface` | `interfaces` | VPP interface transmitted packets |
| `ze_vpp_interface_rx_bytes` | counter | `interface` | `interfaces` | VPP interface received bytes |
| `ze_vpp_interface_tx_bytes` | counter | `interface` | `interfaces` | VPP interface transmitted bytes |
| `ze_vpp_interface_drops` | counter | `interface` | `interfaces` | VPP interface dropped packets |
| `ze_vpp_interface_rx_errors` | counter | `interface` | `interfaces` | VPP interface receive errors |
| `ze_vpp_interface_tx_errors` | counter | `interface` | `interfaces` | VPP interface transmit errors |
| `ze_vpp_node_clocks` | gauge | `node` | `nodes` | VPP graph node clock cycles (requires `vpp stats per-node-counters true` to populate) |
| `ze_vpp_node_vectors` | gauge | `node` | `nodes` | VPP graph node vectors processed (requires `vpp stats per-node-counters true` to populate) |
| `ze_vpp_node_calls` | gauge | `node` | `nodes` | VPP graph node calls (requires `vpp stats per-node-counters true` to populate) |
| `ze_vpp_system_vector_rate` | gauge | - | `system` | VPP system vector rate |
| `ze_vpp_system_input_rate` | gauge | - | `system` | VPP system input rate |
| `ze_vpp_error_count_total` | gauge | `node`, `reason` | `errors` | VPP `/err/<node>/<reason>` dataplane error counters summed across worker threads (raw cumulative dataplane counter) |
| `ze_vpp_buffer_pool_cached` | gauge | `pool` | `buffer-pools` | VPP buffer pool cached buffers |
| `ze_vpp_buffer_pool_used` | gauge | `pool` | `buffer-pools` | VPP buffer pool used buffers |
| `ze_vpp_buffer_pool_available` | gauge | `pool` | `buffer-pools` | VPP buffer pool available buffers |
| `ze_vpp_memory_heap_total_bytes` | gauge | `heap` | `memory` | VPP memory heap total size in bytes (`heap`: `main`, `stat-segment`) |
| `ze_vpp_memory_heap_used_bytes` | gauge | `heap` | `memory` | VPP memory heap used size in bytes (`heap`: `main`, `stat-segment`) |
| `ze_vpp_memory_heap_free_bytes` | gauge | `heap` | `memory` | VPP memory heap free size in bytes (`heap`: `main`, `stat-segment`) |
| `ze_vpp_worker_vector_rate` | gauge | `worker` | `workers` | Opt-in per-worker vector rate (`worker`: `"0"` for main thread, `"1"`.. for worker threads) |
| `ze_vpp_losses_total` | counter | `cause` | lifecycle | VPP dataplane losses declared by cause (`alive-test`, `transport`, `process-exit`) |
| `ze_vpp_restarts_total` | counter | `method`, `starter` | lifecycle | VPP process restarts by start method (`exec`, `systemd`) and starter (`ze`, `systemd`) |
| `ze_vpp_adoptions_total` | counter | - | lifecycle | VPP form (1) same-process adoptions completed (`vpp/adopted`) |
| `ze_vpp_withdrawals_total` | counter | `reason` | lifecycle | VPP dataplane withdrawals declared by reason (`recovery-deadline`, `crash-loop`) |
| `ze_vpp_lifecycle_state` | gauge | `state` | lifecycle | Active VPP failure lifecycle state (`1` for active state among `starting`, `ready`, `lost`, `verifying`, `terminating`, `restarting`, `reconfiguring`, `backoff`, `withdrawn`, `stabilizing`; `0` otherwise) |

<!-- source: internal/component/vpp/lifecycle_metrics.go -- activeLifecycleMetrics, recordVPPLifecycleState, recordVPPLossMetric, recordVPPRestartMetric, recordVPPAdoptionMetric, recordVPPWithdrawalMetric -->

Run `show vpp | telemetry` (or `show vpp | json`) on CLI, SSH, web, REST, gRPC,
or MCP to inspect stats-segment connectivity, active `poll-interval`,
`per-node-counters`, and per-group health (`ok`, `empty`, `error`, `disabled`,
`pending`, or `disconnected`).
<!-- source: internal/component/vpp/telemetry.go -- newVPPMetrics, statGroupRegistry, statsPoller.poll -->
<!-- source: internal/component/vpp/show_status.go -- VPPStatusPayload, handleShowVPP -->

---

## Single Command

For scripting, use `-c` to execute a single command and exit:

```
ze cli -c "show bgp peer"
ze cli -c "show rib bgp | received"
ze cli -c "show bgp rpki | status"
```

A monitor given to `-c` runs until you stop it. Ctrl+C, or a SIGTERM from a
script, ends it: every `| save` file then holds the events shown, and `ze cli`
exits 0. A save file is written whole when the monitor ends, never while it
runs; a stream the daemon or the connection breaks writes no file.

```
ze cli -c "monitor event | limit event state | match up | save events.log"
```
<!-- source: internal/component/cli/client/main.go -- Run, Execute, StreamMonitor -->


## Related tasks

- [OS metrics](https://ze-software.net/release/master/guides/monitoring/#os-metrics-netdata-compatible) — Find the Netdata-compatible names and labels.
- [Check runtime health](https://ze-software.net/release/master/guides/system-readiness/#runtime-show-health) — Find a component reporting a failure.
- [Account for traffic](https://ze-software.net/release/master/guides/traffic-usage/) — Track bytes on selected interfaces.


## Feature overview

- [Prometheus Telemetry](https://ze-software.net/release/master/features/#feature-prometheus) — Scrape router and operating system metrics into a monitoring service.


## Implementation evidence

- [Netdata-compatible OS Telemetry](https://ze-software.net/release/master/reference/feature-status/#feature-netdata-compatible-os-telemetry) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
