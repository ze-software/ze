# Core Diagnostics

## Meta

| Field | Value |
|-------|-------|
| Name | Core Diagnostics |
| Kind | daemon |
| Subsystem | daemon |
| Scope | complete |
| Level | experimental |
| Components | internal/plugins/diag, internal/core/privilege, internal/component/iface/cmd/monitor_netlink_linux.go |
| Real-path tests | test/plugin/system-sockets-show.ci, test/plugin/system-kernel-log-show.ci, test/plugin/system-goroutines-show.ci, test/plugin/tcp-check-show.ci, test/plugin/traceroute-show.ci, test/plugin/monitor-traceroute.ci, test/plugin/capture-interface-show.ci, test/plugin/system-profile-show.ci, test/plugin/system-fd-show.ci, test/plugin/runtime-memory-show.ci, test/plugin/monitor-system-netlink.ci, test/ui/monitor-ping-pipe-resolve-log.ci |
| Docs | docs/guide/production-diagnostics.md |
| Doc review | 2026-11-28: ze-diag-cmd.yang offers BFD for raw capture. The decoded command offers BGP and L2TP, matching the protocol filters in capture_common.go. Missing daemon capabilities appear in the startup debug log and as information in the daemon-capabilities doctor check. |
| Defect review | 2026-11-28: the 2026-09-14 capture protocol defect is resolved by exposing the existing BFD raw capture through the command schema. |
| Extra criteria | supported: show capture raw selects BFD alone = test/plugin/capture-raw-bfd.ci |

## Description

Built-in diagnostic commands replacing ss, dmesg, lsof, dig, nc, traceroute, mtr, ping, tcpdump, and pprof on gokrazy appliances: `show system sockets` (TCP/UDP state), `show system kernel-log` (dmesg), `show system goroutines` (dump with singleflight dedup), `show tcp-check` (port probe), `show traceroute` (ICMP path trace with per-hop RTT, IPv4/IPv6), `monitor traceroute` (live mtr-style continuous trace with `\| log \| resolve` and `\| log \| origin` enrichment), `monitor ping` (continuous ICMP ping with live stats), `show capture interface` (AF_PACKET live capture with BPF filters, pcap or text output), `show system file-descriptors` (FD counts and limits), `show dns lookup/cache` (DNS resolution, cache listing, selective delete, flush, stats reset), `show system profile` (cpu/heap pprof), `show system memory` (/proc/self/status OS view). `monitor system netlink` streams kernel route/link/address change events as JSON (replaces `ip monitor`). `show capture raw action start protocol bfd` starts a BFD-only capture. Omit `protocol` to capture all available protocols. The decoded `show capture` command offers BGP and L2TP. At startup Ze logs at debug which capabilities of the daemon set it lacks, and `show doctor` shows them as information; each configured feature that needs one reports its own impact. See [Production Diagnostics Guide](guide/production-diagnostics.md). <!-- source: internal/component/iface/cmd/monitor_netlink_linux.go -- streamNetlinkMonitor --> <!-- source: internal/plugins/diag/cmd/capture_raw.go -- captureRawStart, captureRawDump --> <!-- source: internal/core/privilege/check_linux.go -- CheckPrivileges -->
