<!-- Design: plan/spec-diag-core.md -- symptom-based diagnostic guide -->

# Production Diagnostics Guide

Symptom-based troubleshooting using Ze's built-in diagnostic commands. `ze doctor`, health checks, warning/error reports, support bundles, crash capture, and runtime probes are part of the product, so operators can start from evidence before reaching for external Linux tools. The commands below also work on gokrazy appliances without a host shell toolbox.

## Quick Reference

| Symptom | First Command |
|---------|--------------|
| Full incident snapshot | `show system triage` |
| BGP session will not establish | `show tcp-check <peer-ip> 179` |
| Path or routing issue | `show traceroute <dest>` or `monitor traceroute <dest>` |
| BGP session flapping | `show system kernel-log \| limit level warning \| first 50` |
| High CPU | `show system profile cpu duration 10s \| summary` |
| Lock or channel contention | `show system profile mutex \| summary` or `show system profile block \| summary` |
| Memory leak | `show system profile heap \| summary` |
| FD exhaustion | `show system file-descriptors \| summary` |
| Goroutine leak | `show system goroutines \| limit mode summary` |
| Daemon stall or hung command | `show system watchdog` |
| Execution trace window | `show system trace` |
| Reload history and correlation | `show system reload \| history` |
| Dataplane drift | `show system drift` |
| Firewall packet decision | `show firewall trace table <name> ...` |
| Malformed wire frames | `show system bad-packets` |
| DNS failure | `show dns lookup <name> type A` |
| Latency or reachability | `monitor ping <target>` |
| Process killed | `show system kernel-log \| limit level err` |
| Route, link, or address changes | `monitor system netlink all` |
| Packet-level debugging | `show capture interface eth0 tcp port 179 format text \| first 10` |
| Config commits but does nothing | `ze doctor '\|' json` (look for `doctor-config-root-unclaimed`) |

## Failure Categories

### 1. BGP Session Won't Establish

**Verify TCP connectivity:**

```
show tcp-check <peer-ip> 179
```

If "refused": peer is not listening. If "timeout": firewall or routing issue.

**Trace the path to the peer:**

```
show traceroute <peer-ip>
```

If hops stop before the peer, there is a routing or firewall issue at that hop.

**Check sockets for existing connections:**

```
show system sockets tcp state ESTABLISHED port 179
```

**Check DNS resolution of peer hostname:**

```
show dns lookup <peer-hostname>
```

**Inspect raw BGP messages:**

```
show capture raw action start protocol bgp
# Wait for connection attempt, then:
show capture raw action dump protocol bgp
show capture raw action stop protocol bgp
```
<!-- source: internal/plugins/diag/yang/ze-diag-cmd.yang -- show/capture/raw -->
<!-- source: internal/plugins/diag/cmd/capture_raw.go -- handleCaptureRaw, captureRawStart, captureRawDump -->

### 2. BGP Session Flapping

**Check kernel log for link events:**

```
show system kernel-log | limit level warning | first 50
```

**Stream live link/route events to correlate with flaps:**

```
monitor system netlink all
```

**Check socket state churn:**

```
show system sockets tcp port 179
```

**Inspect raw packets during flap:**

```
show capture raw action start protocol bgp
show capture raw action dump protocol bgp format pcap
show capture raw action stop protocol bgp
```

If BFD monitors the peer, you can capture its control packets separately.
Start the capture before the next flap, then dump it while the ring is active.

```
show capture raw action start protocol bfd
show capture raw action dump protocol bfd format pcap
show capture raw action stop protocol bfd
```

The dump returns a base64-encoded pcap in `bfd-pcap`. If the BFD plugin is
unavailable, the start command reports why it could not start the capture.
<!-- source: internal/plugins/diag/yang/ze-diag-cmd.yang -- show/capture/raw -->
<!-- source: internal/plugins/diag/cmd/capture_raw.go -- captureRawStartRefusal, captureRawDump -->

**Live packet capture on the interface (replaces tcpdump):**

```
show capture interface eth0 tcp port 179 format text | first 20
show capture interface eth0 tcp port 179 duration 10s format pcap
```

### 3. BGP Routes Not Received

```
show bgp peer | limit name <name>
show capture raw action start protocol bgp
show capture raw action dump protocol bgp format json
```
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes -->

Check UPDATE messages in the capture for the expected NLRI.

### 4. BGP Routes Not Advertised

```
show bgp peer | limit name <name>
```
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes -->

Check advertised route counts, filter configuration, and export policy.

### 5. High CPU Usage

**Capture CPU profile:**

```
show system profile cpu duration 10s
```

Decode the base64 output with `go tool pprof`.

**Check goroutine distribution:**

```
show system goroutines | limit mode summary
```

A large count in one state (e.g., "running") suggests a hot loop.

**Check system metrics:**

```
show system cpu
```

### 6. Memory Leak / High Memory

**Capture heap profile:**

```
show system profile heap
```

**Check process memory from the kernel's perspective:**

```
show system memory
```

Compare VmRSS with Go's heap-in-use from `show runtime memory`:

```
show runtime memory
```

If VmRSS is much larger than heap-in-use, memory is held outside Go's heap (cgo, mmap).

**Check goroutines for leaks:**

```
show system goroutines | limit mode summary
show system goroutines | limit mode blocked
```

### 7. File Descriptor Exhaustion

**Check FD usage and limits:**

```
show system file-descriptors | summary
```

If total is close to soft-limit, the process is near exhaustion.

**Inspect individual FDs:**

```
show system file-descriptors | recursive
```

Look for unexpected socket or pipe accumulation.

**Cross-reference with sockets:**

```
show system sockets
```

### 8. Goroutine Leak

**Get current count and distribution:**

```
show system goroutines | limit mode summary
```

Normal count depends on configuration. A steadily increasing count indicates a leak.

**Find blocked goroutines:**

```
show system goroutines | limit mode blocked
```

Large numbers stuck in "chan receive" or "select" with the same stack suggest leaked goroutines.

**Full stack dump for analysis:**

```
show system goroutines | limit mode full
```

### 9. Process Killed (OOM / Signal)

**Check kernel log for OOM killer or signal events:**

```
show system kernel-log | limit level err
```

Look for "Out of memory" or "Killed process" messages.

**Check current memory state:**

```
show system memory
```

**Review warnings and errors:**

```
show warnings
show errors
```

### 10. Interface Down / Link Flap

```
show interface
show system kernel-log | limit level warning
monitor system netlink link
```

`monitor system netlink link` streams live link state changes (up/down/create/delete). Press Esc to stop.

### 11. Kernel Route Missing

```
show route
show system sockets
monitor system netlink route
```

`monitor system netlink route` streams live kernel route changes to observe additions and deletions in real time.

### 12. DNS Resolution Failure

**Test resolution directly:**

```
show dns lookup <hostname> type A
```

**Check cache state:**

```
show dns cache list | statistics
show dns cache list
```

High miss rate with low hit rate suggests upstream resolver issues. `list`
shows all cached entries with remaining TTL, useful for spotting stale or
unexpectedly short-lived records.

**Inspect a specific cached name:**

```
show dns cache record | limit name <hostname>
```

**Flush and start fresh:**

```
clear dns cache all
```

**Verify socket connectivity to resolver:**

```
show tcp-check <dns-server> 53
```

### 13. Config Commit Failure

```
show errors
show config diff
```

### 13a. Config Accepted But The Feature Does Nothing

A config block that commits cleanly and changes no behavior usually reaches
nobody. Ze picks the plugins for a config change by matching the changed path
against the config roots each plugin declares. A path that matches nothing is
stored and delivered to no one.

```
ze doctor '|' json
ze show diagnostic doctor-config-root-unclaimed
```

`doctor-config-root-unclaimed` names the subtree. The usual cause is a plugin
that is not in this binary or did not start; check with `ze plugin list`.

<!-- source: internal/component/doctor/checks_config_claims.go -- checkConfigClaims -->

### 13b. IPsec Peers Never Establish

```
ze doctor '|' json
ze show diagnostic doctor-ipsec-iface
```

Run `ze config validate` to check the IPsec configuration. The IKE verifier
parses the candidate configuration before checking its policy and PKI
references. If the doctor interface check encounters a parse error, it
reports the cause and asks you to validate the configuration.
<!-- source: internal/component/ike/engine/config.go -- validateIPsecSections, parseVPNSections -->
<!-- source: internal/component/ike/engine/doctor.go -- checkIPsecInterface -->

For a parsed configuration, `doctor-ipsec-iface` reports an explicitly empty
interface name, a name the host cannot accept, or a named device it cannot
find. Omit the `interface` leaf if you do not use it. At startup, peers that
depend on the interface for their local address wait for its IPv4 address.
Peers with an explicit `local-address` can start independently.
<!-- source: internal/component/ike/engine/doctor.go -- checkIPsecInterface -->
<!-- source: internal/component/ike/engine/apply.go -- applyConfig -->

The doctor check looks up the name in the host's interface table. The IKE
runtime resolves a logical name through the configured interface backend.
If the check reports a missing device, account for any `os-name` or MAC
selector, or a VPP interface, when comparing it with the runtime result.
<!-- source: internal/component/ike/engine/doctor.go -- ipsecInterfaceExists -->
<!-- source: internal/component/ike/engine/register.go -- resolveInterfaceAddr -->

### 14. Plugin Crash / Restart Loop

```
show errors | first 20
show warnings
show system goroutines | limit mode summary
show system kernel-log | limit level err | first 20
```

### 15. CLI / SSH Unresponsive

**If the daemon is reachable via another path (web, MCP):**

```
show system goroutines | limit mode blocked
show system sockets
show system file-descriptors | summary
```

Look for goroutines stuck in "semacquire" or "IO wait".

### 16. Web UI Unreachable

```
show tcp-check <router-ip> 3443
show system sockets tcp port 3443
show system goroutines | limit mode summary
show errors
```

### 17. Telemetry / Metrics Gaps

```
show metrics | limit name ze_peer_state
show system sockets
show system profile cpu duration 5s
```

### 18. Latency and Reachability

**Continuous ping to measure latency and loss:**

```
monitor ping <target>
monitor ping <target> interval 500ms
```

Shows live stats: Sent, Recv, Loss%, Last, Min, Avg, Max, StDev. Use `| log` for scrollback output suitable for correlation with other events.

**Continuous traceroute to observe path changes:**

```
monitor traceroute <target>
monitor traceroute <target> | log | origin
```

mtr-style display with per-hop loss and latency statistics. `| log | origin`
appends one line per round and annotates hops with ASN names, useful for
identifying which network a path change occurs in. `| log | resolve` adds
reverse DNS hostnames instead.

### Demo: See where packets go

We’ll trace the path to a host through a lab router, then monitor the same path to see how the response times change.

[Download the asciicast recording](../../assets/demos/traceroute.cast?v=514b0e2748) · [Plain-text transcript](../../assets/demos/traceroute.txt?v=218424e1bb)

Recorded with Ze dev-26.51.50 in a Linux namespace lab using Ze recorder. Duration: 32 seconds.

```console
$ ssh ze-demo
ze> show traceroute 192.0.2.53
ze> monitor traceroute 192.0.2.53

The destination and router live in an isolated Linux network-namespace lab. Ze sends real ICMP probes, then shows the same path as a one-shot trace and as a continuously refreshed loss and latency table. No public DNS or Internet route is used.
```


## Live Runtime Triage

`show system triage` returns one bounded JSON snapshot of live daemon state. It gets only leaf locks, so it continues to answer during a configuration reload wedge.

```
show system triage
```

The snapshot contains ten top-level sections:

| Section | Contents and bounds |
|---------|---------------------|
| `version` | Build identity, Go version, OS, architecture, and appliance image metadata |
| `health` | Overall status and per-component health rows |
| `doctor` | Live `show doctor` findings when available |
| `errors` | Up to 32 newest report-bus error events plus ring overwrite count |
| `warnings` | Up to 64 newest active warnings plus eviction count |
| `crashes` | Up to 16 newest crash records |
| `plugins` | Counts of configured, running, down, and disabled plugins, plus compact rows for unhealthy plugins |
| `reload` | Reload generation, last outcome, timestamp, and `last-operation-id` |
| `recent-logs` | Up to 32 newest `warn` and `error` log entries (excludes `info` and `debug`) |
| `runtime` | Goroutines, CPU, Go heap stats, `watchdog-running`, `stall-count`, `hung-handler-count`, and `bad-packet-count` |

Unavailable sections return `available: false` with a reason instead of failing the call. Capped lists return `total-count` and `truncated` so callers know when older entries were omitted.
<!-- source: internal/component/cmd/show/triage.go -- handleShowSystemTriage, triageMaxErrors, triageMaxWarnings, triageMaxCrashes, triageMaxLogs, triageRuntime -->

## Flight Recorder

By default, Ze runs Go's execution trace flight recorder with a 10-second, 4 MiB rolling window and a 4-snapshot ring buffer. Disable it with `environment { flight-recorder false; }` (or `ze.flight-recorder=false`, default `true`) when you want to avoid runtime execution-trace overhead. Automatic captures run under a 30-second cooldown when Ze detects recovered task panics, slow plugin deliveries, hung command handlers, or watchdog stalls.

```
show system trace
show system trace | limit id <id>
request system trace snapshot
```

`show system trace` lists flight-recorder status and retained snapshot metadata. `show system trace | limit id <id>` returns one snapshot as base64 (`go-trace-base64`) for `go tool trace`. `request system trace snapshot` captures the current window immediately and bypasses the automatic cooldown.
<!-- source: internal/core/flightrec/flightrec.go -- Start, CaptureAuto, CaptureNow, defaultMinAge, defaultMaxBytes, maxSnapshots, defaultAutoCooldown -->
<!-- source: internal/component/cmd/show/trace.go -- handleShowSystemTrace, handleRequestSystemTraceSnapshot -->

## Plugin Runtime Inspection

Five diagnostic commands accept the `| limit plugin <name>` pipe filter to inspect a running plugin endpoint instead of the daemon:

- `show system goroutines | limit plugin <name>`
- `show system profile type heap | limit plugin <name>` (composable with `| summary`)
- `show runtime memory | limit plugin <name>`
- `show system memory | limit plugin <name>`
- `show log recent | limit plugin <name>` (composable with `| limit operation <id>`)

```
show system goroutines | limit mode summary | limit plugin bgp-rib
show system profile type cpu duration 10s | limit plugin bgp-rib | summary
show runtime memory | limit plugin bgp-rib
show system memory | limit plugin bgp-rib
show log recent | limit level warn | limit plugin bgp-rib
```

Each plugin serves runtime inspection on an independent SDK worker so inspection does not wait behind busy event handlers. When an external plugin RPC fails or times out, Ze never sends `SIGQUIT` to the child. Instead, Ze returns a non-lethal host snapshot with `fallback: true`, `fallback-reason` (`timeout`, `unsupported`, or `transport-error`), Linux `/proc/<pid>` host statistics, and up to 32 `stderr-tail` lines.
<!-- source: internal/component/cmd/show/plugin_inspect.go -- pluginLimitPipeFilter, inspectPluginGoroutines, inspectPluginProfile, inspectPluginRuntimeMemory, pluginInspectFallbackResponse -->
<!-- source: internal/component/plugin/server/runtime_inspect.go -- InspectPlugin, InspectPluginHost, fallbackReasonTimeout, fallbackReasonUnsupported, fallbackReasonTransportError -->
<!-- source: internal/component/plugin/process/host_inspect.go -- HostInspect, stderrTailMaxLines -->

## Daemon Watchdog and Hung Command Handlers

Ze runs an always-on liveness watchdog that ticks every 2 seconds. It flags scheduler wake-up drift more than 5 seconds, a configuration transaction lock (`txLock`) held past 45 seconds (`config-tx-lock`), and active hung command handlers (`command-handlers`).

```
show system watchdog
```

When a stall occurs outside the 30-second cooldown window, the watchdog captures up to 256 KiB of goroutine stacks into an 8-record ring. It also triggers an automatic flight-recorder snapshot and raises `doctor-daemon-stall-detected`.

Built-in operator command handlers run with a 60-second execution deadline. A handler that does not return before its deadline is recorded in `hung-handlers`, triggers a flight-recorder capture, and raises `doctor-command-handler-hung`.
<!-- source: internal/core/watchdog/watchdog.go -- Start, Status, defaultInterval, defaultStallThreshold, defaultCooldown, maxStallRecords, maxStackBytes -->
<!-- source: internal/component/plugin/server/command_timeout.go -- defaultHandlerTimeout, txLockStallThreshold, invokeHandlerBounded, registerWatchdogProbes -->
<!-- source: internal/component/cmd/show/watchdog.go -- handleShowSystemWatchdog -->

## Reload History and Operation Correlation

Configuration reloads assign an operation ID that links entries across daemon rings.

```
show system reload | status
show system reload | history | first 10
show system reload | history | limit operation <id>
show log recent | limit operation <id>
show log recent | limit plugin <name> | limit operation <id>
show event recent | limit operation <id>
show errors | limit operation <id>
show audit | limit operation <id>
```

`show system reload | status` reports the reload generation, last outcome, completion time, and `last-operation-id`. `show system reload | history [| first <1..32>]` lists recent reload transactions newest first. Use `| limit operation <id>` across `show log recent`, `show event recent`, `show errors`, `show audit`, and `show system reload | history` to correlate one transaction across all five surfaces.
<!-- source: internal/component/cmd/show/reload_status.go -- handleShowSystemReload, reloadStatusData -->
<!-- source: internal/component/cmd/show/reload_history.go -- reloadHistoryData, maxReloadHistoryLimit -->
<!-- source: internal/component/cmd/show/show.go -- init, handleShowErrors, handleShowEventRecent -->
<!-- source: internal/plugins/log/cmd/handlers.go -- handleLogRecent -->

## Dataplane Drift

`show system drift` runs read-only intent-versus-actual checks across registered dataplane subsystems (`firewall`, `fib-kernel`, and `interface`).

```
show system drift
show system drift | limit subsystem firewall
show system drift | limit subsystem fib-kernel
show system drift | limit subsystem interface
```

Each subsystem check runs with a 5-second timeout and returns up to 64 findings (`missing`, `extra`, or `mismatch`). Divergences and read errors also surface as `doctor-dataplane-drift` warnings in `show doctor`.
<!-- source: internal/core/drift/drift.go -- CheckAll, Check, MaxFindingsPerSubsystem, defaultCheckTimeout -->
<!-- source: internal/core/drift/register.go -- CodeDoctorDataplaneDrift, checkDataplaneDrift -->
<!-- source: internal/component/cmd/show/drift.go -- handleShowSystemDrift -->

## Firewall Decision Trace

`show firewall trace` evaluates a synthetic packet against the rulesets currently applied by the firewall component (`firewall.LastApplied()`).

```
show firewall trace table <name> protocol tcp source-address 192.0.2.10 destination-address 198.51.100.20 destination-port 443
show firewall trace table <name> chain input protocol udp source-port 53000 destination-port 53 input-interface eth0 connection-state new
```

Supported arguments are `table` (required), `chain`, `protocol` (`tcp`, `udp`, `icmp`, `icmpv6`), `source-address`, `destination-address`, `source-port`, `destination-port`, `input-interface`, `output-interface`, and `connection-state` (`new`, `established`, `related`, `invalid`).

Predicates that require live kernel packet state (such as `tcp-flags`, `icmp-type`, or `ipsec-transform`) are not guessed. They are marked `unevaluated: true` on the step and `incomplete: true` on the result. The kernel nftables dataplane ships in the first release. VPP dataplane support is post-release.
<!-- source: internal/component/firewall/cmd_trace.go -- handleShowFirewallTrace, parseTraceQuery -->
<!-- source: internal/component/firewall/explain.go -- EvaluatePacket, evalMatch -->

## Bad-Packet Reproducers

Ze keeps a 16-entry circular ring of offending wire frames (up to 4 KiB per frame, stored as hex) captured on cold error and panic paths. It records BGP RFC 7606 malformed UPDATEs, BGP header and length errors, and raw wire frames attached to recovered `taskguard` panics.

```
show system bad-packets
show system bad-packets | first 10
show system bad-packets | limit protocol bgp
```
<!-- source: internal/core/badpacket/badpacket.go -- Record, Snapshot, MaxRecords, MaxPayloadBytes -->
<!-- source: internal/component/cmd/show/bad_packets.go -- handleShowSystemBadPackets -->
<!-- source: internal/core/taskguard/guard.go -- Guard.record -->

## Recovered Task Panics

Network-input task boundaries use `taskguard` so a Ze defect ends only the affected session, peer, or request while the daemon keeps running. Each recovered panic logs an error, writes a crash file, and triggers an automatic flight-recorder snapshot. It also saves any attached wire frame in the bad-packet ring and raises `doctor-internal-defect` on the report bus so `show errors`, `show doctor`, and `show system triage` report it.
<!-- source: internal/core/taskguard/guard.go -- Task.Contain, Guard.record -->

## Support Archive

`request support archive` collects diagnostic data into one `tar.gz` bundle without external shell tools. It runs 20 static modules plus 10 live runtime modules (`log-ring`, `report`, `health`, `watchdog`, `bad-packets`, `drift`, `goroutines`, `event-ring`, `plugins`, and `reload-history`).

```
ze request support archive
ze request support archive --module config,routes,log-ring,watchdog
ze request support archive --exclude crashes
ze request support archive --since 1h
```

When run locally, the command writes the archive to disk and reports `archive-path`. When run over a remote surface (SSH, MCP, REST, or gRPC), the daemon stores the archive in its database and returns `archive-key`. Retrieve the stored archive with `show data cat | limit key <key>`.
<!-- source: internal/component/support/register.go -- init -->
<!-- source: internal/component/support/runtime_collectors.go -- collectLogRing, collectReport, collectHealth, collectWatchdog, collectBadPackets, collectDrift, collectGoroutines -->
<!-- source: internal/component/plugin/server/support_modules.go -- registerSupportModules -->
<!-- source: internal/plugins/support/register.go -- init -->

## Profiling Workflow

`show system profile` supports six profile types: `cpu`, `heap`, `goroutine`, `allocs`, `mutex`, and `block`. Append `| summary` to any profile command to return top functions directly as JSON. You do not need to decode base64 pprof output.

### CPU Profile

```
show system profile cpu duration 10s
show system profile cpu duration 10s | summary
```

To inspect the full pprof profile locally, decode the base64 output and open it with `go tool pprof`:

```bash
echo '<base64-data>' | base64 -d > cpu.pprof
go tool pprof cpu.pprof
```

### Heap, Allocation, Mutex, and Block Profiles

```
show system profile heap
show system profile heap | summary
show system profile allocs | summary
show system profile goroutine | summary
show system profile mutex | summary
show system profile block | summary
```

The `mutex` and `block` profiles include their active `sampling-rate` metadata. Decode base64 payloads and analyze them with `go tool pprof` when full call graphs are needed.
<!-- source: internal/component/cmd/show/profile.go -- handleShowSystemProfile, profileCPU, profileSnapshot, addProfileSamplingRate -->

### Concurrent Profiling

CPU profiling is mutex-protected. A second concurrent request returns an error. This prevents resource contention from overlapping profiles.

## Platform Detection

`show host | platform` reports the runtime platform type and capability flags:

```
show host | platform
show host | platform | json
```

Detected platforms: **gokrazy**, **systemd**, **container**, **plain-linux**, **darwin**.

Capability flags: `read-only-root`, `perm-available`, `systemd-available`, `gokrazy-update-socket`, `gokrazy-ui-available`, `reboot-allowed`, `persistent-storage-writable`, `fd-limit-soft-current`, `fd-limit-hard-max`, `fd-limit-raisable`.

Platform information is also included in `ze doctor` checks (for example, gokrazy `/perm` writability) and `request support archive` bundles (as the `platform` module).

## Platform Notes

Commands that read `/proc` (`sockets`, `kernel-log`, `file-descriptors`, `memory`) are Linux-only. On other platforms they return "not available on this platform". The remaining commands (`tcp-check`, `traceroute`, `goroutines`, `dns`, `profile`, `triage`, `trace`, `watchdog`, `bad-packets`, `drift`, `firewall trace`) work on all platforms, though `traceroute` requires `CAP_NET_RAW` and Linux dataplane drift checkers require Linux.
