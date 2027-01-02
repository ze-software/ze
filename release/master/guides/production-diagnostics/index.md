# Troubleshooting

Record the time, affected peer or interface, and last change. Choose the
first check according to what you can reach.

- **Ze answers.** Run `show system diagnostics` at the Ze prompt for a
  [snapshot](#live-system-diagnostics) before you make changes.
- **You cannot log in.** [Check SSH and the listener](#15-cli-ssh-unresponsive)
  from another session or the host console. If Ze answers and refuses you,
  see [login refused](#15a-login-refused-after-connecting).
- **Ze won't start.** Read the [startup log](../operations/index.md#daemon-wont-start).
- **Ze stopped.** [Check the exit status and kernel log](#9-process-killed-oom-signal).
<!-- source: internal/component/cmd/show/diagnostics.go -- handleShowSystemDiagnostics -->
<!-- source: internal/component/ssh/yang/ze-ssh-conf.yang -- SSH listeners -->

Run commands that start with `ze` in a host shell. Replace values in
angle brackets with your own. If you need help, [prepare a report](#get-help).

## Quick Reference

| Symptom | First Command |
|---------|--------------|
| [Full incident snapshot](#live-system-diagnostics) | `show system diagnostics` |
| [BGP peer down](#1-bgp-session-wont-establish) | `show bgp peer` |
| [BGP established but no routes](#3-bgp-routes-not-received) | `show policy chain import \| limit peer <name> \| json` |
| [Peer missing our routes](#4-bgp-routes-not-advertised) | `show policy chain export \| limit peer <name> \| json` |
| [OSPF or IS-IS neighbor down](#4a-ospf-or-is-is-neighbor-down) | `show ospf neighbor` or `show isis neighbor` |
| [Interface down or link flapping](#10-interface-down-link-flap) | `show interface` |
| [VRRP keeps changing state](#10a-vrrp-keeps-changing-state) | `show vrrp` |
| [Route missing from the kernel](#11-kernel-route-missing) | `show route lookup <destination-ip>` |
| [No Internet from the LAN](#11a-no-internet-from-the-lan) | `show interface` |
| [LAN client gets no address](#11b-a-lan-client-gets-no-address) | `ze doctor` |
| [LAN clients cannot resolve names](#12a-lan-clients-cannot-resolve-names) | `show dns resolver` |
| [IPsec tunnel down](#13b-ipsec-peers-never-establish) | `show vpn ipsec` |
| [L2TP or PPPoE login fails](#13c-l2tp-or-pppoe-login-fails) | `show log recent \| limit level warn` |
| [SSH does not answer](#15-cli-ssh-unresponsive) | `show errors` in another session or `ss -ltnp` on the Linux host |
| [Login refused after connecting](#15a-login-refused-after-connecting) | `show audit \| limit action auth-fail` in another session |
| [Config commit fails](#13-config-commit-failure) | `commit verify` in the configuration session |
| [Upgrade failed](#14a-upgrade-failed) | `show system update history` |
| [Appliance does not boot](#14b-the-appliance-does-not-boot) | Read the serial console |
| [Ze won't start](../operations/index.md#daemon-wont-start) | Check terminal output or run `systemctl status ze.service` on a systemd host |
| [Web UI unreachable](#16-web-ui-unreachable) | `show system sockets tcp state listen` |
| [Path or routing issue](#18-latency-and-reachability) | `show traceroute <destination>` or `monitor traceroute <destination>` |
| [BGP session flapping](#2-bgp-session-flapping) | `show system kernel log \| limit level warning \| first 50` |
| [High CPU](#5-high-cpu-usage) | `show system profile cpu duration 10s \| summary` |
| [Lock or channel contention](#heap-allocation-mutex-and-block-profiles) | `show system profile mutex \| summary` or `show system profile block \| summary` |
| [Memory leak](#6-memory-leak-high-memory) | `show system profile heap \| summary` |
| [FD exhaustion](#7-file-descriptor-exhaustion) | `show system file-descriptors \| summary` |
| [Goroutine leak](#8-goroutine-leak) | `show system goroutines \| limit mode summary` |
| [Daemon stall or hung command](#daemon-watchdog-and-hung-command-handlers) | `show system watchdog` |
| [Execution trace window](#flight-recorder) | `show system trace` |
| [Reload history and correlation](#reload-history-and-operation-correlation) | `show system reload \| history` |
| [Dataplane drift](#dataplane-drift) | `show system drift` |
| [Firewall packet decision](#firewall-decision-trace) | `show firewall trace table <name> ...` |
| [Malformed wire frames](#bad-packet-reproducers) | `show system bad-packets` |
| [Kernel audit and build provenance](#kernel-audit-and-build-provenance) | `show system kernel \| status` |
| [DNS failure](#12-dns-resolution-failure) | `show dns lookup <name> type A` |
| [Latency or reachability](#18-latency-and-reachability) | `monitor ping <destination>` |
| [Process killed](#9-process-killed-oom-signal) | Check the service log and `journalctl -k -b` on a systemd host |
| [Route, link, or address changes](#2-bgp-session-flapping) | `monitor system netlink all` |
| [Packet-level debugging](#live-packet-capture) | `show capture interface uplink format text tcp port 179 \| first 10` |
| [Config commits but does nothing](#13a-config-accepted-but-the-feature-does-nothing) | `ze doctor '\|' json` (look for `doctor-config-root-unclaimed`) |

<!-- source: internal/component/bgp/plugins/cmd/policy/handler.go -- handleShowPolicyChain -->
<!-- source: internal/component/cmd/show/sockets_linux.go -- handleShowSystemSockets -->
<!-- source: internal/plugins/diag/yang/ze-diag-cmd.yang -- diagnostic commands -->
<!-- source: internal/core/privilege/membership.go -- ServiceUnit -->

## Failure Categories

### 1. BGP Session Won't Establish

Check the peer state and last error first. If the session is established,
go to [missing routes](#3-bgp-routes-not-received).

**Two-peer lab.** From a shell in the repository root, open the CLI on
r1. If the login fails, check the [lab logs](../quickstart/index.md#if-a-check-fails).

```bash
ZE_SSH_PASSWORD=lab ./ze cli --remote 127.0.0.1:2221 --user lab
```
<!-- source: internal/component/cli/client/main.go -- runBGP -->
<!-- source: examples/quickstart/r1.conf -- lab account and SSH endpoint -->

**At the Ze prompt on r1**, check the state of r2.

```
show bgp peer | limit name r2 | vertical
```
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes -->

If the session is down, test the BGP listener on r2 from the same prompt.

```
show tcp-check 127.0.0.2 2179
```
<!-- source: examples/quickstart/r1.conf -- r2 connection -->
<!-- source: examples/quickstart/r2.conf -- BGP listener -->
<!-- source: internal/plugins/diag/cmd/tcp_check.go -- HandleTCPCheck -->

**For another peer**, run these checks at the Ze prompt. Replace
`<name>`, `<peer-ip>` and `<port>` with the peer name, remote address
and configured BGP port.

```
show bgp peer
show bgp peer | limit name <name> | vertical
show tcp-check <peer-ip> <port>
```
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes -->
<!-- source: internal/plugins/diag/cmd/tcp_check.go -- parseTCPCheckArgs -->

Read the `error` field on failure. For `refused`, check the address and
listener first. For `timeout`, check the route in both directions and
the firewall rules. A `connected` result confirms TCP reachability only.
Compare both peers' local and remote AS numbers and inspect the last BGP error.
<!-- source: internal/plugins/diag/cmd/tcp_check.go -- HandleTCPCheck -->

**Trace the path to the peer:**

```
show traceroute <peer-ip>
```

If hops stop before the peer, check the next link and return path.
An intermediate router can forward traffic without replying to a probe.

**Check sockets for existing connections:**

```
show system sockets tcp state ESTABLISHED port <port>
```
<!-- source: internal/component/cmd/show/sockets_linux.go -- handleShowSystemSockets -->

**Check DNS resolution of peer hostname:**

```
show dns lookup <peer-hostname>
```

**Inspect raw BGP messages:**

```
show capture raw action start protocol bgp
```

Wait for one connection attempt, then dump the capture and stop it. If the
attempt never comes, stop the capture anyway.

```
show capture raw action dump protocol bgp format pcap
show capture raw action stop protocol bgp
```
<!-- source: internal/plugins/diag/yang/ze-diag-cmd.yang -- show/capture/raw -->
<!-- source: internal/plugins/diag/cmd/capture_raw.go -- handleCaptureRaw, captureRawStart, captureRawDump -->

### 2. BGP Session Flapping

Compare the times of BGP resets with link changes and BFD transitions.
If the link drops first, restore the link before you change BGP timers.
If the link stays up, inspect the peer's last error and [BFD session](../bfd/index.md#troubleshoot-a-session).
<!-- source: internal/plugins/host-cmd/cmd/show_kernel_log_linux.go -- handleShowSystemKernelLog -->
<!-- source: internal/component/bfd/cmd/bfd.go -- handleShowBFD -->

**Check kernel log for link events:**

```
show system kernel log | limit level warning | first 50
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
```

After one flap, or at the end of your observation window, run both commands.

```
show capture raw action dump protocol bgp format pcap
show capture raw action stop protocol bgp
```

If BFD monitors the peer, you can capture its control packets separately.
Start the capture before the next flap, then dump it while the ring is active.

```
show capture raw action start protocol bfd
```

After the flap, dump the capture and stop it even if you saw no packets.

```
show capture raw action dump protocol bfd format pcap
show capture raw action stop protocol bfd
```

The dump returns a base64-encoded pcap in `bfd-pcap`. If the BFD plugin is
unavailable, the start command reports why it could not start the capture.
<!-- source: internal/plugins/diag/yang/ze-diag-cmd.yang -- show/capture/raw -->
<!-- source: internal/plugins/diag/cmd/capture_raw.go -- captureRawStartRefusal, captureRawDump -->

#### Live packet capture

Replace `uplink` and `179` with the interface and TCP port used by the peer.
Choose the text summary for a quick look or a timed capture for later analysis.
Capture filters accept IPv4/IPv6 addresses, CIDR prefixes, port names (such as
`bgp`), and hardware addresses, and refuse hostnames before BPF compilation so
live capture never performs a DNS lookup.

```
show capture interface uplink format text tcp port 179 | first 20
show capture interface uplink duration 10s format pcap tcp port 179
```
<!-- source: internal/plugins/diag/cmd/capture_interface_linux.go -- handleCaptureInterface, compileBPF -->

### 3. BGP Routes Not Received

BGP session established but no routes? Check the address family and
import policy, then look for the exact prefix you expect.

**Two-peer lab.** If you are still in the host shell, open r1's CLI
from the repository root.

```bash
ZE_SSH_PASSWORD=lab ./ze cli --remote 127.0.0.1:2221 --user lab
```
<!-- source: internal/component/cli/client/main.go -- runBGP -->
<!-- source: examples/quickstart/r1.conf -- lab account and SSH endpoint -->

**At the Ze prompt on r1**, check the session with r2 and the prefix
that r2 advertises.

```
show bgp peer | limit name r2 | vertical
show policy chain import | limit peer r2 | json
show rib bgp | limit peer r2 | limit exact 198.51.100.0/24 | received
```
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes -->
<!-- source: internal/component/bgp/plugins/cmd/policy/handler.go -- handleShowPolicyChain -->
<!-- source: internal/component/bgp/plugins/cmd/rib/show_rib_provider.go -- ribProviderKeys, ribProviderViews -->
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline_covering.go -- exactRead.read -->

In the [original lab](../quickstart/index.md#verify-a-session-and-received-routes),
expect an established session, `ipv4/unicast`, an import policy that
accepts the route and a row for `198.51.100.0/24`. If the session is up
but the row is missing, check for a filter on r1 and
[check what r2 advertises](#4-bgp-routes-not-advertised).
<!-- source: examples/quickstart/r1.conf -- r2 family and import policy -->
<!-- source: examples/quickstart/r2.conf -- advertised prefix -->

**For another peer**, replace `transit-a` with its name at the Ze prompt.

```
show bgp peer | limit name transit-a | vertical
show policy chain import | limit peer transit-a | json
show rib bgp | limit peer transit-a | received | first 20
```

1. If the peer is down, [check the session](#1-bgp-session-wont-establish).
   If the expected family is missing, configure that family on both ends.
2. If you see `final-source: rfc8212`, the external peer has no explicit
   import policy. [Configure and verify an import policy](../bgp-policy/index.md#verify-policy)
   for the prefixes you intend to accept. Check any existing filters before
   changing the final action.
3. The last command shows a sample. To check one prefix, use
   `show rib bgp | limit peer transit-a | limit exact 198.51.100.0/24 | received`.
   If Ze accepted the route but traffic fails, [check the kernel table](#11-kernel-route-missing).
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes -->
<!-- source: internal/component/bgp/plugins/cmd/policy/handler.go -- handleShowPolicyChain, toPolicyChain -->
<!-- source: internal/component/bgp/reactor/rfc8212_warning.go -- RFC8212Absences -->
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline_covering.go -- convertExactPrefix, receivedWalk -->

**Multicast prefixes.** Ze ignores a prefix inside 224.0.0.0/4 or ff00::/8 that
a peer announces as an `ipv4/unicast` or `ipv6/unicast` route. It does not store
or relay the prefix, no policy can accept it, and it is absent from the
pre-policy view. The session stays up, and Ze keeps the other routes of the
UPDATE. The log has a warning that names the peer, the family and the first
prefix ignored, at most once a minute for each peer:

```
prefix ignored: multicast address announced as a unicast route
```

Stop the peer from announcing the prefix as a unicast route. If it is meant for
multicast routing, exchange it in `ipv4/multicast` or `ipv6/multicast`. To see
how many prefixes Ze ignored, run `ze show doctor` and look for
`doctor-bgp-received-route-refused`.
<!-- source: internal/component/bgp/reactor/session_multicast_prefix.go -- ignoreMulticastPrefixes, logIgnoredPrefix -->
<!-- source: internal/component/bgp/reactor/doctor_refusals.go -- refusalFindings, receivedMulticastPrefix -->

If you retain routes before import, compare
`show rib bgp | limit peer transit-a | pre-policy` with the received
routes. A prefix present only before import points to local filtering.
Otherwise check the remote router's exports. If no pre-policy data is
available, an empty result cannot tell you what the peer sent.
<!-- source: internal/component/bgp/plugins/adj_rib_in/pre_policy_view.go -- show -->
<!-- source: internal/component/bgp/plugins/cmd/rib/show_rib_provider.go -- ribProviderViews -->

If you still need to see the UPDATE, start a capture before the next
expected announcement.

```
show capture raw action start protocol bgp
```

After the announcement or a short observation window, dump and stop the
capture. Stop it even if the dump fails.

```
show capture raw action dump protocol bgp format pcap
show capture raw action stop protocol bgp
```

Decode the base64 value of `bgp-pcap` and inspect the UPDATE messages in
a packet analyzer. Look for the expected prefix in the announcements or
withdrawals. The JSON summary shows only time, direction and byte count.
An unchanged route can predate the capture.
<!-- source: internal/plugins/diag/cmd/capture_raw.go -- captureRawStart, captureRawDump, captureRawStop -->

### 4. BGP Routes Not Advertised

**Two-peer lab.** If r1 lacks `198.51.100.0/24`, check the sender, r2.
Run these commands in a host shell from the repository root. Look for
the prefix in the last result and compare it with
[the received routes on r1](#3-bgp-routes-not-received).

```bash
ZE_SSH_PASSWORD=lab ./ze cli --remote 127.0.0.1:2222 --user lab -c "show policy chain export | limit peer r1 | json"
ZE_SSH_PASSWORD=lab ./ze cli --remote 127.0.0.1:2222 --user lab -c "show rib bgp | limit peer r1 | advertised"
```
<!-- source: examples/quickstart/r2.conf -- SSH endpoint, export policy and prefix -->
<!-- source: internal/component/cli/client/main.go -- runBGP -->
<!-- source: internal/component/bgp/plugins/cmd/policy/handler.go -- handleShowPolicyChain -->
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline.go -- newOutboundSource -->
<!-- source: internal/component/bgp/plugins/rib/rib_peer_name.go -- selectsDestination, selectsPeer -->

**For another peer**, check the session, export policy and advertised
routes at the sender's Ze prompt. Replace `transit-a` with the peer name.

```
show bgp peer | limit name transit-a | vertical
show policy chain export | limit peer transit-a | json
show rib bgp | limit peer transit-a | advertised | first 20
```

Check that the expected prefix is eligible for export and its family is
negotiated. If `final-source` is `rfc8212` or `learned-export-policy`,
[set an explicit export policy](../bgp-policy/index.md#verify-policy) for the routes
you intend to share. Verify the advertisement again. If Ze lists the
prefix, check import policy on the receiving router. The sample above stops
at 20 routes, so check the full result before ruling out a prefix.
<!-- source: internal/component/bgp/plugins/cmd/policy/handler.go -- handleShowPolicyChain -->
<!-- source: internal/component/bgp/reactor/policy_absence.go -- PolicyAbsences, learnedExportAbsences -->
<!-- source: internal/component/bgp/plugins/cmd/rib/show_rib_provider.go -- ribProviderViews -->

### 4a. OSPF or IS-IS Neighbor Down

For OSPF:

```
show ospf neighbor
show ospf interface | recursive
show metrics | limit name ze_ospf_packets_dropped_total
```

The normal state is `full`. On a broadcast link, `2-way` is also normal
between two routers that are neither the DR nor the BDR. For OSPFv3, use
`show ospf ipv6 neighbor` and `show ospf ipv6 interface`.
<!-- source: internal/plugins/ospf/neighbor/neighbor.go -- stateNameTwoWay, stateNameFull -->

- **No neighbor**. Check that the interface is listed and is not `passive`.
  Compare the area, network type, hello interval and dead interval with
  the other router.
- **A drop counter rises**. The `reason` label names the setting to compare.
  Examples are `hello-interval`, `dead-interval` and `network-mask`.
- **The state stays at `exstart`**. Compare the interface MTU on both routers.
<!-- source: internal/plugins/ospf/iface/iface.go -- Snapshot, validateHelloLocked -->
<!-- source: internal/plugins/ospf/transport/metrics.go -- newTransportMetrics -->
<!-- source: internal/plugins/ospf/neighbor/dd.go -- mtu-mismatch -->

For IS-IS:

```
show isis neighbor
show isis interface
show metrics | limit name ze_isis_auth_failures_total
```

The normal state is `up`. If the neighbor is absent, check that the
interface is listed and is not passive. Compare the level and circuit type
with the other router. Two level 1 routers also need a common area. A
rising authentication counter means that the keys do not match.
<!-- source: internal/plugins/isis/show_views.go -- showNeighbor, showInterface -->
<!-- source: internal/plugins/isis/adjacency/fsm.go -- L1 area mismatch -->

If no packet arrives, check the [link](#10-interface-down-link-flap).
Correct the setting and confirm that the neighbor returns to its normal
state. See [OSPF authentication](../ospf/index.md#authentication),
[IS-IS authentication](../isis/index.md#authentication) and the
[IS-IS readiness checks](../isis/index.md#readiness-checks).

### 5. High CPU Usage

Capture a short profile while CPU usage is high. Compare the top functions
with a quiet period. If an optional workload dominates, reduce that load
and repeat the measurement. If CPU stays high at idle, [report](#get-help)
the repeated hot functions and the workload.
<!-- source: internal/component/cmd/show/profile.go -- profileCPU -->

**Capture CPU profile:**

```
show system profile cpu duration 10s | summary
```

See [CPU Profile](#cpu-profile) for the full profile.

**Check goroutine distribution:**

```
show system goroutines | limit mode summary
```

Use the profile to identify busy functions. The number of running goroutines alone does not identify a hot loop.

**Check system metrics:**

```
show system cpu
```

### 6. Memory Leak / High Memory

Compare two samples under similar route and session loads. If the heap
continues to grow after load drops, compare the largest allocations in
both samples. Reduce the workload responsible and [report](#get-help)
persistent growth with the sample times.
<!-- source: internal/component/cmd/show/profile.go -- profileSnapshot -->

**Capture heap profile:**

```
show system profile heap | summary
```

**Check process memory from the kernel's perspective:**

```
show system memory
```

Compare the Linux resident size (`vm-rss-kb`, in KiB) with the Go heap
(`heap-in-use`, in bytes).

```
show runtime memory
```

The two measurements cover different memory. Check stacks and other
mappings before attributing the difference to a leak.
<!-- source: internal/component/cmd/show/memory_map_linux.go -- parseProcSelfStatus -->
<!-- source: internal/component/cmd/show/system.go -- handleShowSystemMemory -->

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

If `total` approaches `soft-limit`, compare `by-type` across several
samples. For example, if socket counts grow with new management sessions,
close unused sessions and check whether the count falls. Report a
descriptor type that keeps growing after its workload stops.
<!-- source: internal/component/cmd/show/fd_linux.go -- handleShowSystemFD -->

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

Compare counts at the same load. A temporary increase during route churn
can be normal. Repeat the check after the work finishes.

**Find blocked goroutines:**

```
show system goroutines | limit mode blocked
```

Idle workers can wait in `chan receive` or `select`. Look for a group
that grows each time you repeat one operation and never returns to its
baseline. Stop repeating that operation and [report](#get-help) its
steps and the common stack frames.

A goroutine in the state `sync.Mutex.Lock`, `sync.RWMutex.Lock` or
`sync.RWMutex.RLock` waits for a lock. Its stack names the work that waits, not
the work that holds the lock. One that stays there each time you repeat the
command waits for a lock that nothing releases.
<!-- source: internal/component/cmd/show/goroutines.go -- handleShowSystemGoroutines, goroutinesFiltered, blockedStates -->

**Full stack dump for analysis:**

```
show system goroutines | limit mode full
```

### 9. Process Killed (OOM / Signal)

**Start on the host**, even if the service has restarted. On a systemd
host, check the service exit status and compare the service and kernel
logs for the same time. These commands show the current boot. For an
incident in the previous boot, use `-b -1` in both journal commands.

```bash
systemctl status ze.service --no-pager
journalctl -u ze.service -b -n 100 --no-pager
journalctl -k -b --no-pager
```
<!-- source: internal/core/privilege/membership.go -- ServiceUnit -->

For a foreground process, check its terminal or log file and the host
kernel log. Look for "Out of memory" or "Killed process" messages that
name Ze. A signal alone does not identify the cause. If Ze ran out of
memory, free memory before you restart it.

**If Ze is still down**, run `ze show crashes` on the affected host to
look for [stored crash records](../operations/index.md#crash-capture). If there
is no record, keep the host logs. If Ze fails to start again, check the
[first startup error](../operations/index.md#daemon-wont-start).
<!-- source: internal/plugins/crashes/register.go -- offlineShowCrashes -->

**Once Ze answers**, check current memory use and recent errors at the
Ze prompt. For an out-of-memory incident, [check memory growth](#6-memory-leak-high-memory).

```
show system kernel log | limit level err
show system memory
show warnings
show errors
show crashes
```
<!-- source: internal/plugins/host-cmd/cmd/show_kernel_log_linux.go -- handleShowSystemKernelLog -->
<!-- source: internal/component/cmd/show/memory_map_linux.go -- handleShowSystemMemoryMap -->
<!-- source: internal/plugins/crashes/cmd/show.go -- handleShowCrashes -->

### 10. Interface Down / Link Flap

```
show interface
show system kernel log | limit level warning
monitor system netlink link
```

Press Esc to stop the monitor. If the interface is disabled, check the
intended configuration before enabling it. For repeated carrier changes
on an enabled port, check the cable, optics and remote port. Verify the
link stays up on both ends.
<!-- source: internal/component/iface/cmd/monitor_netlink_linux.go -- streamNetlinkMonitor -->
<!-- source: internal/component/iface/show_interface.go -- ShowInterfaceCommand -->

### 10a. VRRP Keeps Changing State

Ze logs each state change at `info`, below the default level. Raise the
level, wait for the next change, then read the log.

```
show vrrp
show vrrp | statistics
request log level vrrp info
show log recent | limit component vrrp
monitor system netlink link
```

The `vrrp: state change` entry gives `from`, `to` and `reason`. In
`show vrrp`, compare `priority` with `effective-priority`, and read
`tracked-down`.
<!-- source: internal/plugins/vrrp/engine.go -- emitStateChange -->
<!-- source: internal/plugins/vrrp/cmd_show.go -- show vrrp -->
<!-- source: internal/plugins/vrrp/vrrp.go -- InstanceView -->

- **`effective-priority` changes**. A tracked interface goes down and comes
  back. Repair [that link](#10-interface-down-link-flap).
- **Both routers are master**. Their advertisements do not reach each other,
  or one router rejects them. Check that the LAN passes VRRP multicast. Then
  compare the VRRP version, `vrid` and [checksum mode](../vrrp/index.md#diagnostics).
- **`packet-errors` rises**. The other router sends advertisements that this
  group rejects. Compare the settings of the two groups.
- **`filters-waiting` is present**. The firewall did not take a filter of this
  group. If a master lists `backup-discard`, hosts lose traffic through it. Run
  `ze doctor` and correct what its message names.

Confirm that `since` stops changing. Then restore the log level with
`request log level vrrp warn`. See [VRRP operation](../vrrp/index.md#operating) and
[choosing a version](../vrrp/index.md#choosing-a-version).

### 11. Kernel Route Missing

```
show route lookup <destination-ip>
show route
show system drift
monitor system netlink route
```

Check the matching prefix, next hop and outgoing interface. If another
route wins, compare prefix lengths and route preference. If the intended
route never appears, check next-hop reachability and [dataplane drift](#dataplane-drift).
Correct the cause and repeat the lookup. The quickstart peers exchange
routes only in the control plane, so their example prefixes do not need
to appear in the kernel.

These commands read the default [network instance](../network-instances/index.md). If the
traffic arrives on an interface of the instance `red`, use
`show network instance red route lookup <destination-ip>` and
`show network instance red route`.
<!-- source: internal/component/iface/cmd/route_instance.go -- routeInstance -->
<!-- source: internal/component/iface/cmd/show_route.go -- handleShowRoute -->
<!-- source: internal/component/iface/cmd/show_route_lookup.go -- handleRouteLookup -->
<!-- source: internal/component/iface/cmd/monitor_netlink_linux.go -- streamNetlinkMonitor -->
<!-- source: internal/component/cmd/show/drift.go -- handleShowSystemDrift -->
<!-- source: examples/quickstart/r1.conf -- control-plane lab -->

### 11a. No Internet From the LAN

First find out whether the router itself reaches the Internet. Use the
address of an Internet host that answers ping.

```
show interface
show interface pppoe-client
show route lookup <internet-ip>
show ping <internet-ip>
```

These commands test the default [network instance](../network-instances/index.md). If the WAN
interface is in the instance `red`, use
`show network instance red route lookup <internet-ip>`. `show ping` cannot send from
`red`, so test from a host on a network of `red`.

- **The WAN interface is down or has no address**. Check the
  [link](#10-interface-down-link-flap). A working PPPoE client shows the state
  `up` and a `local-ip`. If its state is different, run
  `show log recent | limit level warn` and read the error in the
  `pppoe-client: session ended, reconnecting` entry.
- **The lookup fails or uses the wrong interface**. Check the
  [default route](#11-kernel-route-missing).
- **The ping fails but the route is correct**. Ping the next hop. If it
  answers, the fault is beyond it.
<!-- source: internal/component/iface/cmd/show_pppoe_client.go -- handleShowInterfacePPPoEClient -->
<!-- source: internal/component/iface/pppoe_client.go -- run, stateString -->
<!-- source: internal/component/iface/cmd/show_route_lookup.go -- handleRouteLookup -->

If the router reaches the Internet, check what it does with LAN traffic. Run
these commands, open a new connection from a LAN client, then run them again.

```
show firewall ruleset
show system conntrack
```

- **The `masquerade` or `snat` term does not count packets**. New connections
  do not reach it. Check its `output-interface` and source match. Then look
  for an earlier term that drops the traffic. See the
  [firewall decision trace](#firewall-decision-trace).
- **The term counts packets but no reply arrives**. Check the forward chain
  for a term that drops the return traffic.
- **`count` is close to `max`**. The connection table is almost full, and
  Linux drops new connections when it is full.
- **No term counts packets**. Check the client's address and default gateway.
  On a Linux host, also check that `sysctl net.ipv4.ip_forward` returns 1.
<!-- source: internal/plugins/firewall/nft/cmd_show.go -- handleShowFirewallRuleset, buildRulesetTable -->
<!-- source: internal/component/firewall/cmd_show_conntrack.go -- handleShowSystemConntrack -->

`show firewall ruleset` reads the kernel firewall backend only. See
[NAT rule placement](../firewall/index.md#nat-rule-placement-in-nftables) and the
[PPPoE client](../configuration-model/index.md#pppoe-client).

Repeat the test from the LAN client. If an address works and a name does
not, go to [LAN name resolution](#12a-lan-clients-cannot-resolve-names).

### 11b. A LAN Client Gets No Address

These steps apply when Ze is the DHCP server. In a host shell, run:

```
ze doctor
```

- **`doctor-dhcp-iface`**. The listen interface is absent, or its selector
  does not match one device. Correct `listen-interface` or the interface.
- **`doctor-dhcp-segment-address`**. The interface has no address in a
  configured subnet, so Ze answers relayed clients only. Give the interface
  an address in the subnet.
<!-- source: internal/plugins/dhcpserver/register_doctor_codes.go -- DHCP doctor codes -->
<!-- source: internal/plugins/dhcpserver/doctor.go -- DHCP interface checks -->

Ze logs why it did not answer a client at `info`, below the default level.
At the Ze prompt, raise the level. Make the client ask for an address again
before you read the log.

```
request log level dhcpserver info
show log recent | limit component dhcpserver
show errors
```

- **`no free address`**. The pool is full. Add a [range](../configuration-model/index.md#dhcp-server)
  or make the current one larger.
- **`client selected another DHCP server`**. Another server answers on this
  LAN. The `selected-server-id` value gives its address.
- **`not for our subnet`**. The client asks for an address outside the
  subnets of this LAN. Compare its VLAN with the server configuration.
- **`dhcpserver: lease`**. Ze gave the client an address. Check the client.
- **`doctor-dhcp-reply-write-failed` in `show errors`**. Ze could not send
  the reply. Read the error in the entry.
- **No entry for the client's MAC address**. The request did not reach Ze.
  Check the link, the VLAN and the relay.
<!-- source: internal/plugins/dhcpserver/register.go -- logExchange -->

No command lists DHCP leases. The `dhcpserver: lease` entries are the record
of the addresses given since you raised the level.

Confirm that the client has an address. Then restore the log level with
`request log level dhcpserver warn`.

### 12. DNS Resolution Failure

Every Ze name lookup routes strictly through Ze's own DNS client (never
`/etc/resolv.conf`). `show dns lookup` and `| resolve` refuse when no DNS
client or usable server is configured rather than falling back to the host
resolver. Inside the daemon, `show doctor` reports `doctor-dns-no-server` when
one or more features need DNS with no usable server; `ze doctor` also probes
each configured `system name-server` directly through Ze's DNS client
(`doctor-dns-resolver`), and offline `ze doctor` reports hostname reachability
targets as `"not checked, no DNS server in the configuration"` instead of
unreachable when no usable DNS server is configured.
<!-- source: internal/component/config/system/doctor.go -- dnsServerResponds -->
<!-- source: internal/component/config/system/dns_no_server.go -- checkDNSNoServer -->
<!-- source: internal/core/diagnostic/doctor_probe.go -- DoctorNoDNSServerReason -->

**Test resolution directly:**

```
show dns lookup <hostname> type A
```

**Check cache state:**

```
show dns cache list | statistics
show dns cache list
```

Check the answer and remaining TTL against the expected record. Cache
misses alone cannot distinguish a new name from an upstream failure.
<!-- source: internal/component/resolve/cmd/show_dns.go -- handleDNSCacheList, getDNSCacheEntries -->

**Inspect a specific cached name:**

```
show dns cache record | limit name <hostname>
```

If one cached answer is stale, clear that record and repeat the lookup.
Reserve `clear dns cache all` for cases where you intend to flush all names.

```
clear dns cache record <hostname> type A
show dns lookup <hostname> type A
```
<!-- source: internal/component/resolve/cmd/clear_caches.go -- answerClear -->
<!-- source: internal/component/resolve/cmd/show_dns.go -- handleDNSLookup -->

**Verify socket connectivity to resolver:**

```
show tcp-check <dns-server> 53
```

If the connection fails, check the path and DNS access rules. A TCP
connection by itself does not verify DNS over UDP. Confirm recovery by
repeating the failed lookup.
<!-- source: internal/plugins/diag/cmd/tcp_check.go -- HandleTCPCheck -->

### 12a. LAN Clients Cannot Resolve Names

These steps apply when clients use Ze as their DNS server. The commands in
section 12 test the router's own resolver, which is a different service.

```
show dns resolver
show system dns
```

Make a client look up a name, then run `show dns resolver` again.

- **`running` or `enabled` is false**. Enable the
  [LAN DNS resolver](../dns-resolver/index.md#quick-start).
- **A listener is `down`**. Run `ze doctor` in a host shell. Check the listen
  address and look for another program on the port.
- **`queries` does not rise**. The client asks another server, or the firewall
  blocks it. Check the DNS server that the client received. For Ze's DHCP
  server, `show system dns` lists the servers each subnet hands out.
- **`refused-not-allowed` rises**. Add the client's prefix to `allow-from`.
- **`refused-denied` rises**. A `deny-from` prefix matches the client.
- **`upstreams` is empty**. Set a `forward server`, or check that the WAN
  supplied DNS servers.
- **`upstream-queries` counts failures**. Check the route and firewall between
  Ze and the upstream servers.
<!-- source: internal/plugins/dnsresolver/show.go -- resolver.show -->
<!-- source: internal/plugins/system-dns-cmd/cmd/show_dns.go -- show system dns -->

Repeat the lookup from the client. See the resolver's
[counters](../dns-resolver/index.md#show-and-clear) and
[doctor checks](../dns-resolver/index.md#doctor).

### 13. Config Commit Failure

In the same configuration session, inspect the candidate and validate
it before trying again.

```
show | compare
commit verify
```

Correct the path named in the refusal. If validation succeeds but the
change fails to apply, use a separate operational session to identify
the failing plugin and read its error.

```
show errors
show system reload | history | first 5
```

Fix the reported dependency or configuration and run `commit verify`
again. Review the [pending changes](../config-editor/index.md#editor-commands)
before you commit.
<!-- source: internal/component/cli/model_commands_show.go -- Model.compareView -->
<!-- source: internal/component/cli/model_commands_commit.go -- cmdCommitVerify -->
<!-- source: internal/component/cmd/show/reload_history.go -- reloadHistoryData -->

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
that is not in this binary or did not start; check with `ze show plugin list`.
If the owner is missing, use a build that includes it. If it failed to
start, resolve its startup error and rerun the doctor check.
<!-- source: internal/component/plugin/register.go -- dataPlugins, pluginRows -->

<!-- source: internal/component/doctor/checks_config_claims.go -- checkConfigClaims -->

### 13b. IPsec Peers Never Establish

At the Ze prompt, check the tunnel and the recent refusals.

```
show vpn ipsec | status
show vpn ipsec
show log recent | limit level warn | match ike
show vpn ipsec dataplane drift
```

In `show vpn ipsec`, a working peer has the state `established` and a
`child-sa`. During an attempt, the row shows an earlier state.

- **`AUTHENTICATION_FAILED` in the log**. Compare the pre-shared secret or
  certificate, and the identities, on both ends.
- **`NO_PROPOSAL_CHOSEN` in the log**. Compare the IKE group, ESP group and
  traffic selectors on both ends.
- **Not established, and no refusal in the log**. Ze logs a peer that does not
  answer at `info`. Run `request log level ike info`, wait for the next
  attempt and read the log again. Check the route to the peer, and UDP ports
  500 and 4500.
- **Established, with no `child-sa`**. The peers agree on IKE but not on ESP. Compare
  the ESP group and traffic selectors.
- **Drift names the peer**. The kernel does not hold the expected Child SAs.
  Run `clear vpn ipsec sa peer <name>` to negotiate them again.
- **The tunnel is up but `packets-in` does not rise**. Check the routes and
  firewall on both ends. If small packets pass and large packets do not, run
  [`show mtu`](../ipsec/index.md#path-mtu-of-a-tunnel).
<!-- source: internal/component/ike/cmd/show_ipsec.go -- handleShowVPNIPsec, showVPNIPsecStatus, saToMap -->
<!-- source: internal/component/ike/cmd/show_dataplane.go -- handleShowVPNIPsecDataplaneDrift -->
<!-- source: internal/component/ike/engine/fsm.go -- runInitiator, handleAuthResponse -->
<!-- source: internal/component/ike/engine/reconcile.go -- peer session ended, reconnecting -->

After a change, watch the tunnel return. Look for `sa-up` and `child-up`,
then press Esc.

```
monitor vpn ipsec
```
<!-- source: internal/component/ike/cmd/monitor_ipsec.go -- streamIPsecMonitor -->

If you raised the log level, restore it with `request log level ike warn`.
See the [IPsec commands](../ipsec/index.md#cli) and
[a WAN address that comes and goes](../ipsec/index.md#a-wan-address-that-comes-and-goes).

**Check the interface and configuration.** In a host shell, run:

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
find. Omit the `interface` leaf if you do not use it. At startup, peers with
`local-address auto` (and `respond` peers without `local-address`) wait for
the interface's IPv4 address (`ipsec-interface-address`). Peers with a stated IP
`local-address` start independently. An initiating peer with no `local-address`,
`0.0.0.0`, `::`, or a family mismatch is held down and reported under
`doctor-service-not-started` with the `set` command to fix it.
<!-- source: internal/component/ike/engine/doctor.go -- checkIPsecInterface -->
<!-- source: internal/component/ike/engine/apply.go -- applyConfig -->

The doctor check looks up the name in the host's interface table. The IKE
runtime resolves a logical name through the configured interface backend.
If the check reports a missing device, account for any `os-name` or MAC
selector, or a VPP interface, when comparing it with the runtime result.
<!-- source: internal/component/ike/engine/doctor.go -- ipsecInterfaceExists -->
<!-- source: internal/component/ike/engine/register.go -- resolveInterfaceAddr -->

### 13c. L2TP or PPPoE Login Fails

These steps apply when Ze terminates the subscriber sessions. For a PPPoE
client on Ze's own WAN, see [no Internet from the LAN](#11a-no-internet-from-the-lan).
Ask the subscriber to connect again, then read the log.

```
show log recent | limit level warn
show l2tp session
show l2tp pool
show pppoe interfaces
show pppoe session
```

A failed login leaves no session, so start with the log. Read `reason` in the
`ppp: session failed` entry.
<!-- source: internal/component/l2tp/ppp/session_run.go -- fail -->
<!-- source: internal/component/l2tp/cmd/l2tp.go -- show l2tp session -->
<!-- source: internal/component/l2tp/pppoe/cmd/pppoe.go -- show pppoe -->

- **The reason contains `auth rejected`**. Check the user name and password in
  the local users or on the RADIUS server. If the text names RADIUS as
  unreachable, check the path to the server.
- **`authentication policy refused peer`**. The two ends share no
  authentication method. Compare the methods that each end allows.
- **The reason starts with `ncp` or `ipcp`**. The login passed but the address
  setup failed. Look for `l2tp-pool: pool exhausted` in the log. In
  `show l2tp pool`, check that `available` is not 0.
- **No entry for a PPPoE subscriber**. Check that `show pppoe interfaces` lists
  the access interface, and compare `sessions` with `max-sessions`. Then run
  `show metrics | limit name ze_pppoe_discovery_refusals_total`. Its label
  gives the reason for each refusal.
- **No entry for an L2TP subscriber**. Run `show l2tp tunnel`. If the tunnel is
  absent, check the path to the LAC.
<!-- source: internal/component/l2tp/ppp/auth.go -- refuseAuthMethod -->
<!-- source: internal/component/l2tp/plugins/pool/register.go -- pool exhausted, poolIPv4ShowResult -->

Confirm that the subscriber appears in `show l2tp session` or
`show pppoe session`. See [L2TP authentication](../l2tp/index.md#authentication) and
[PPPoE subscriber authentication](../pppoe/index.md#subscriber-authentication).

### 14. Plugin Crash / Restart Loop

```
show system diagnostics
show errors | first 20
show warnings
show system goroutines | limit mode summary
show system kernel log | limit level err | first 20
```

In the `plugins` section, identify the unhealthy plugin. Compare the first
error with the last configuration change or upgrade. If a required file,
dependency or permission is missing, restore it and check the plugin state
again. For repeated crashes, preserve the first error and [get help](#get-help).
<!-- source: internal/component/cmd/show/diagnostics.go -- handleShowSystemDiagnostics -->

### 14a. Upgrade Failed

```
show system update
show system update history
show version
show version list
```

- **The new version is not running**. Read `last-error` and `download-status`,
  and the `result` of the last attempt. Look up the message in
  [self-update troubleshooting](../self-update/index.md#troubleshooting).
- **`staged-version` is set**. The new version is installed but Ze still runs
  the old one. Restart Ze to use it.
- **The new version runs but has a fault**. On an install that keeps versions
  side by side, run `update system firmware rollback`. This command changes
  nothing. It prints the three host commands that remove the running version
  and start the previous one. See [rollback](../self-update/index.md#rollback).
- **A package manager owns Ze**. Use the package manager to install the
  previous version.
- **The router is an appliance**. The update history is empty, because you push
  a complete image from the build host. See
  [appliance updates](../appliance/index.md#updating).
<!-- source: internal/component/config/system/selfupdate.go -- Rollback, recordEvent -->
<!-- source: internal/component/config/system/backend_gokrazy.go -- Status, History -->
<!-- source: internal/component/config/system/backend_package.go -- package-managed backend -->

Confirm the running version with `show version`. Then check peers and routes.

### 14b. The Appliance Does Not Boot

No Ze command can help until the appliance starts. Work in this order.

1. Connect to the serial console at 115200 baud. Power-cycle the appliance and
   record the last lines it prints.
2. If the fault followed `push --testboot`, reboot once more. That boot selects
   the previous root slot. A push without `--testboot` selects the new slot
   permanently, so a reboot does not return to the previous one.
3. If it still does not boot, start it from the
   [installer media](../appliance/index.md#iso-installer-media). On a finished Ze install
   with a usable `/perm`, the installer updates the system and keeps `/perm`.
   Read [what the installer erases](../ze-install/index.md#what-an-appliance-install-erases)
   before you start.
<!-- source: internal/appliance/cmd_push.go -- runPush, doPushUpdater -->
<!-- source: internal/install/disk/judge.go -- judgeDisk, judgeRunLayout -->

Do not write the raw `.img` file to the disk with `dd` to repair an
appliance. That erases `/perm`, which holds the configuration.

After the appliance starts, check `show version`, `show crashes` and the
configuration. The previous root slot does not undo configuration changes.
See [appliance updates](../appliance/index.md#updating) and
[kernel crash capture](../appliance/index.md#kernel-crash-capture).

### 15. CLI / SSH Unresponsive

Keep any working management session open. Note whether SSH refused the
connection, timed out, or refused the login after it connected.

**No other management session.** Use the host or appliance console.
Check the [service status and startup log](../operations/index.md#daemon-wont-start).
If Ze is running, use `ss -ltnp` in a Linux host shell to look for the
configured SSH address and port. If the listener is present, check the
network path, firewall and [SSH source access lists](../operations/index.md#ssh-source-access-lists).
<!-- source: internal/component/ssh/yang/ze-ssh-conf.yang -- SSH listeners -->

**Another management session works.** Run these commands in that session.

```
show system sockets tcp state listen
show errors
```

For a missing listener, check that SSH is enabled on the address and port
you used. If SSH connects and then refuses the login, go to
[login refused](#15a-login-refused-after-connecting). For a stalled interactive
session, check whether the daemon is running out of file descriptors.
<!-- source: internal/component/ssh/yang/ze-ssh-conf.yang -- SSH listeners -->
<!-- source: internal/component/cmd/show/sockets_linux.go -- handleShowSystemSockets -->
<!-- source: internal/component/cmd/show/fd_linux.go -- handleShowSystemFD -->

```
show system goroutines | limit mode blocked
show system sockets
show system file-descriptors | summary
```

If capacity is available, compare blocked stacks across samples. Check
[daemon watchdog](#daemon-watchdog-and-hung-command-handlers) reports
for hung commands.
<!-- source: internal/component/cmd/show/watchdog.go -- handleShowSystemWatchdog -->

### 15a. Login Refused After Connecting

The listener answers, but Ze refuses the user. In another management session,
or on the console, read the audit log.

```
show audit | limit action auth-fail | last 20
```

The newest entry is the last one. Check the user name, the client address and the `surface`, which names the
service that refused the login.
<!-- source: internal/component/cmd/show/audit.go -- show audit filters -->
<!-- source: internal/component/ssh/ssh.go -- recordAuthFailure -->

- **An entry for each attempt**. Check that the user exists in the
  [running configuration](../authentication/index.md#adding-a-user) or on the central
  server, and that the password or public key is correct. If a
  [login service](../authentication/index.md#login-service-authorization) set excludes
  this service, the user gets the same refusal as for a wrong password.
- **The entries stop but the login still fails**. After 10 refused logins in a
  minute, Ze refuses more passwords from that client without a check and
  without an audit entry. Every service with this limit logs
  `doctor-login-limited` once a minute for each client, and `suppressed` counts
  the refusals not logged since the last line. Wait one minute, then try
  once. Behind a reverse proxy, all its clients share this limit. See
  [refused-login rate limiting](../authentication/index.md#refused-login-rate-limiting).
- **A central server is configured**. If it answers and refuses the password,
  Ze does not try the local password. If it does not answer, the first login
  waits, by default 21 seconds for each silent RADIUS server and 5 seconds for
  each silent TACACS+ server. Ze then marks the server down, and later logins go
  to the other servers, or straight to the local account when every server is
  down. Run `show aaa servers` to see which servers are down and why. Ten logins
  sent during that first wait fill the limit of their address, and Ze then
  refuses a correct local password from it until they end. Use an SSH public
  key, or run `ze cli` on the router. If Ze has no local user, every login waits
  for the servers. The super-admin that `ze init` creates counts as a local user.
- **Prometheus refuses a scrape**. Prometheus writes no audit entry for a wrong
  credential. Look for `doctor-login-limited` in the log.
- **The login works but a command is refused**. Check the user's
  [profile](../operator-access-rbac/index.md).
<!-- source: internal/component/ssh/passwordauth.go -- authenticatePasswordResult -->
<!-- source: internal/component/aaa/login_profiles.go -- CheckLoginService -->
<!-- source: internal/core/authlimit/report.go -- LogRefusal, LogUnauditedRefusal -->

SSH writes the reason for a refusal to the service log, not to
`show log recent`. On a systemd host, run `journalctl -u ze.service`.

If no login works, use the host or appliance console. See
[bootstrap credentials](../authentication/index.md#diagnosing-bootstrap-credentials).
Confirm the repair with a new login before you close the working session.

### 16. Web UI Unreachable

Check the address and port you configured. The [web setup example](../web-interface/index.md#starting-the-web-server)
uses `ze start --web 8443`. A standalone `--web-only` server defaults to
3443 and has no daemon for operational commands. In that case, check its
startup output and the browser URL directly.
<!-- source: cmd/ze/ze_core_start.go -- cmdStart, flagStartWebOnly -->

For a running daemon, use a working CLI session. Replace 8443 with your
port in both checks. Use the configured listener address in the TCP check.

```
show system sockets tcp state listen port 8443
show tcp-check <router-ip> 8443
show errors
```

- **No listener**. Check [web startup errors](../web-interface/index.md#when-the-web-server-cannot-start).
  Correct the listen address, port conflict or certificate error and
  check the listener again.
- **TCP connects locally but the browser times out**. The probe runs on
  the router. Verify the client can reach that address. Check the route,
  firewall and [service access rules](../source-access-lists/index.md). A listener
  on `127.0.0.1` accepts local connections only.
- **The browser reaches TLS or the login page**. Check the certificate
  name or [web authentication](../web-interface/index.md#authentication) before
  changing network settings. Retry the same URL from the affected client.
<!-- source: internal/component/cmd/show/sockets_linux.go -- handleShowSystemSockets -->
<!-- source: internal/plugins/diag/cmd/tcp_check.go -- HandleTCPCheck -->
<!-- source: cmd/ze/hub/service_web.go -- startWebServer -->
<!-- source: internal/component/web/auth.go -- authMiddleware -->

### 17. Telemetry / Metrics Gaps

```
show metrics list
show metrics | limit name ze_peer_state
show system sockets
```

Use the missing metric's name in place of the BGP example. If it is
absent locally, check that the component is running and has an object
to measure, such as a configured peer. If the value is present locally,
check the collector's target address, port, credentials and most recent
scrape error. Confirm that a fresh sample arrives after the fix.
<!-- source: internal/component/bgp/reactor/reactor_metrics.go -- ze_peer_state -->
<!-- source: internal/component/bgp/reactor/peer_stats.go -- updatePeerStateMetric -->

### 18. Latency and Reachability

Choose one command at a time. Stop it before you try another. Both commands send from
the default [network instance](../network-instances/index.md). To test the path of another
instance, use a host on its network.

**Continuous ping to measure latency and loss:**

```
monitor ping <destination>
monitor ping <destination> interval 500ms
```

Shows live stats: Sent, Recv, Loss%, Last, Min, Avg, Max, StDev. Use `| log` for scrollback output suitable for correlation with other events.

**Continuous traceroute to observe path changes:**

```
monitor traceroute <destination>
monitor traceroute <destination> | log | origin
```

mtr-style display with per-hop loss and latency statistics. `| log | origin`
appends one line per round and annotates hops with ASN names, useful for
identifying which network a path change occurs in. `| log | resolve` adds
reverse DNS hostnames instead.

Check whether the loss persists to the destination. A single intermediate
hop that seldom replies while later hops respond does not prove a forwarding
fault. If the destination is affected too, inspect the first link where
loss persists and compare the return path. Repeat the same probes after
the repair.
<!-- source: internal/component/cli/model_traceroute.go -- traceroute monitor model -->
<!-- source: internal/component/cli/model_ping.go -- ping monitor model -->

### Demo: See where packets go

We’ll trace the path to a host through a lab router, then monitor the same path to see how the response times change.

[Download the asciicast recording](../../../../assets/demos/traceroute.cast?v=514b0e2748) · [Plain-text transcript](../../../../assets/demos/traceroute.txt?v=218424e1bb)

Recorded with Ze dev-26.51.50 in a Linux namespace lab using Ze recorder. Duration: 32 seconds.

```console
$ ssh ze-demo
ze> show traceroute 192.0.2.53
ze> monitor traceroute 192.0.2.53

The destination and router live in an isolated Linux network-namespace lab. Ze sends real ICMP probes, then shows the same path as a one-shot trace and as a continuously refreshed loss and latency table. No public DNS or Internet route is used.
```


## Live System Diagnostics

`show system diagnostics` returns one bounded JSON snapshot of live daemon state. It gets only leaf locks, so it continues to answer during a configuration reload wedge.

```
show system diagnostics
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
<!-- source: internal/component/cmd/show/diagnostics.go -- handleShowSystemDiagnostics, diagnosticsMaxErrors, diagnosticsMaxWarnings, diagnosticsMaxCrashes, diagnosticsMaxLogs, diagnosticsRuntime -->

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
<!-- source: internal/component/plugin/dispatch/command_timeout.go -- DefaultHandlerTimeout, invokeHandlerBounded -->
<!-- source: internal/component/plugin/server/command_timeout.go -- txLockStallThreshold, registerWatchdogProbes -->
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

`show system drift` runs read-only intent-versus-actual checks across registered dataplane subsystems. A subsystem is listed when its plugin runs:

| Subsystem | What is compared |
|-----------|------------------|
| `firewall` | The firewall tables Ze applied |
| `fib-kernel` | The IP routes and MPLS labels Ze installed in the Linux kernel |
| `fib-vpp` | The IP routes and MPLS labels Ze installed in VPP |
| `interface` | The interfaces Ze configured |
| `ipsec` | The Child SAs of each connected IPsec peer. A Child SA that should exist and does not is a finding. An old one beside it is not, because a rekey holds both for a moment |
<!-- source: internal/component/plugin/server/drift.go -- listPluginDriftSubsystems, collectPluginDrift -->
<!-- source: internal/component/ike/engine/drift_check.go -- answerDriftCheck -->
<!-- source: internal/plugins/fib/vpp/drift.go -- checkDriftWhile -->

```
show system drift
show system drift | limit subsystem firewall
show system drift | limit subsystem fib-kernel
show system drift | limit subsystem fib-vpp
show system drift | limit subsystem interface
show system drift | limit subsystem ipsec
```

Each subsystem check has 15 seconds, which is enough for a full table on VPP, and returns up to 64 findings (`missing`, `extra`, or `mismatch`). All the checks of one run have 30 seconds together. A plugin that does not answer in time gives `error` for its own subsystems, and the others are still checked. When you interrupt a check, one that waits for its turn is not run, and one that already reads goes on to its end. Divergences and read errors also surface as `doctor-dataplane-drift` warnings in `show doctor`.

With `firewall backend vpp`, the `firewall` check answers `unavailable` once tables are applied, because Ze does not read the firewall back from VPP. The answer names the `vppctl` commands that show what VPP holds.
<!-- source: internal/plugins/firewall/vpp/backend_linux.go -- backend.ReadbackUnavailable -->

The `fib-kernel` check compares every route table. For a route, it compares the metric and, for each path, the next hop and the MPLS labels pushed on it. A route with labels is shown as `192.0.2.1 push 16001/24001`, and one with several paths as `192.0.2.1; 192.0.2.2`. A finding names a route of the main table by its prefix alone, and any other route by its prefix and table, such as `10.0.0.0/8 table 1001`. It names a label as `mpls label 1001`. `checked` counts routes and labels together, and the 64 findings cover both, routes first.
<!-- source: internal/plugins/fib/kernel/drift.go -- checkDriftWhile -->
<!-- source: internal/plugins/fib/kernel/mplsdrift.go -- checkLabelDrift -->
<!-- source: internal/plugins/fib/kernel/routepaths.go -- wantedForwarding, pathForwarding -->
<!-- source: internal/plugins/fib/kernel/routekey.go -- routeKey.String -->
<!-- source: internal/core/drift/drift.go -- CheckAll, Check, MaxFindingsPerSubsystem, CheckTimeout, SweepTimeout -->
<!-- source: internal/component/plugin/server/drift.go -- collectPluginDriftWithin, queryPluginDrift -->
<!-- source: pkg/plugin/sdk/sdk_dispatch.go -- handleBridgeCallback -->
<!-- source: internal/core/drift/register.go -- CodeDoctorDataplaneDrift, checkDataplaneDrift -->
<!-- source: internal/component/cmd/show/drift.go -- handleShowSystemDrift -->

### Background checks

Ze also checks for drift by itself, every 300 seconds unless you change it, and
raises the warning `doctor-dataplane-drift` when one finds drift. Read the warning
with `show warnings`, and the findings with `show system drift`.

```ze
set system diagnostics drift-interval 60
```

The range is 0 to 86400 seconds, and 0 turns the background checks off. The
variable `ze.system.diagnostics.drift-interval` overrides the configuration, and the
option `--system-diagnostics-drift-interval` overrides both. A commit applies a new
interval at once, with no restart. The first check runs one full interval after
Ze starts or after the interval changes, so a router that is still installing its
routes is not reported.

**On a router that forwards with VPP:** on Ze's patched VPP (`0114-fib-mp-safe-route-dumps`),
`fib-vpp` drift checks and `show doctor` (`fib-vpp-linux-routes`) run their FIB dumps MP-safe without
taking the worker barrier, so dedicated worker threads keep forwarding traffic uninterrupted. Two
caveats remain: on a multi-worker VPP, a full 1,000,000-route dump still keeps the control-plane main
thread busy for ~4.5 seconds (delaying concurrent route installs or VRF teardown commits during the
dump); and on a single-threaded VPP (`workers 0`), the main thread also forwards packets. Set
`drift-interval 0` on a single-threaded VPP with a full table to turn off periodic sweeps, and check on
demand with `show system drift | limit subsystem fib-vpp`.
<!-- source: internal/plugins/fib/vpp/drift.go -- checkDriftWhile, compareWithVPP -->
<!-- source: internal/component/plugin/server/drift.go -- collectPluginDriftWithin, manualDriftReport -->
<!-- source: internal/component/cmd/show/diagnostics.go -- diagnosticsDoctor -->
<!-- source: internal/component/mcp/resources.go -- readDiagnosticsResource -->
<!-- source: internal/component/support/runtime_collectors.go -- collectDrift -->

| The check finds | The warning |
|-----------------|-------------|
| Drift | Is raised, one for each subsystem, and updated when the number of findings changes |
| No drift | Is cleared |
| A dataplane it could not read | Stays as it was, because nothing shows that the drift ended |
| A subsystem that is gone, because its plugin was removed or stopped | Is cleared after ten minutes |

With `drift-interval 0`, Ze withdraws these warnings at once, because nothing
would correct them. The metrics of the background checks, and the alerts to write on
them, are in [Prometheus metrics](../monitoring/index.md#dataplane-drift-metrics).
<!-- source: internal/core/drift/monitor.go -- SetInterval, sweep, raiseWarning, expireAbsent, withdraw -->
<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- leaf drift-interval -->
<!-- source: cmd/ze/hub/main_system.go -- applyDriftInterval -->

## Firewall Decision Trace

`show firewall trace` evaluates a synthetic packet against the rulesets currently applied by the firewall component (`firewall.LastApplied()`).

```
show firewall trace table <name> protocol tcp source-address 192.0.2.10 destination-address 198.51.100.20 destination-port 443
show firewall trace table <name> chain input protocol udp source-port 53000 destination-port 53 input-interface eth0 connection-state new
```

Supported arguments are `table` (required), `chain`, `protocol` (`tcp`, `udp`, `icmp`, `icmpv6`), `source-address`, `destination-address`, `source-port`, `destination-port`, `input-interface`, `output-interface`, and `connection-state` (`new`, `established`, `related`, `invalid`).

Predicates that require live kernel packet state (such as `tcp-flags`, `icmp-type`, or `ipsec-transform`) are not guessed. They are marked `unevaluated: true` on the step and `incomplete: true` on the result.
<!-- source: internal/component/firewall/cmd_trace.go -- handleShowFirewallTrace, parseTraceQuery -->
<!-- source: internal/component/firewall/explain.go -- EvaluatePacket, evalMatch -->

## Bad-Packet Reproducers

Ze keeps a 16-entry circular ring of offending wire frames (up to 4 KiB per frame, stored as hex) captured on cold error and panic paths. It records BGP RFC 7606 malformed UPDATEs, BGP header and length errors, and raw wire frames attached to recovered `taskguard` panics.

When a malformed NLRI forces a BGP session reset, the captured `packets` entry also includes the optional `family` (such as `l2vpn/evpn`) and `route-hex` (hexadecimal octets of the offending route) fields alongside `peer`, `action` (`session-reset`), `reason`, and the full UPDATE `hex`.

```
show system bad-packets
show system bad-packets | first 10
show system bad-packets | limit protocol bgp
```
<!-- source: internal/core/badpacket/badpacket.go -- PacketRecord, Record, RecordWithRouteInInstance, Snapshot, MaxRecords, MaxPayloadBytes -->
<!-- source: internal/component/cmd/show/bad_packets.go -- handleShowSystemBadPackets -->
<!-- source: internal/core/taskguard/guard.go -- Guard.record -->

## Recovered Task Panics

Tasks that handle network input, and the handler of each command, use `taskguard` so a Ze defect ends only the affected session, peer, request, or command while the daemon keeps running. A command that failed this way answers `command failed inside Ze` and names its crash record. The failed command may have left a lock held: `ze show system goroutines | limit mode blocked` shows what waits for a lock, and a restart of `ze` clears it. Each recovered panic logs an error, writes a crash file, and triggers an automatic flight-recorder snapshot. It also saves any attached wire frame in the bad-packet ring and raises `doctor-internal-defect` on the report bus so `show errors`, `show doctor`, and `show system diagnostics` report it.
<!-- source: internal/core/taskguard/guard.go -- Task.Contain, Guard.record -->

## Support Archive

Collect an archive only if the [report](#get-help) needs more evidence.
`request support archive` collects diagnostic data into one `tar.gz` file.
From a host shell, list the modules available in your build first.

```bash
ze request support archive --list-modules
```

Keep the archive private. A bundle can contain configuration, addresses,
logs and packet data even with default secret redaction.
<!-- source: internal/component/support/support.go -- Answer, parseArchiveRequest -->
<!-- source: internal/plugins/support/register.go -- init -->

Choose one command for the evidence you need.

| Scope | Host shell command |
|-------|--------------------|
| Specific modules | `ze request support archive --module config,routes,log-ring,watchdog` |
| Last hour of logs, plus other diagnostics | `ze request support archive --since 1h` |
| Everything except crashes | `ze request support archive --exclude crashes` |
| All available modules | `ze request support archive` |
<!-- source: internal/component/support/support.go -- Answer, parseArchiveRequest -->

The `routes` module has the kernel routes of every [network instance](../network-instances/index.md):
the default one first, and the named ones under `instances`. If one of them could not be
read, its block has `error`. If the instances themselves cannot
be read, `instances-error` says why, beside the default routes. The module holds at most 50000 routes in all, and a block that
was cut has `truncated`.
<!-- source: internal/component/support/support.go -- collectRoutes -->

When run locally, the command writes the archive to disk and reports `archive-path`. When run over a remote surface (SSH, MCP, REST, or gRPC), the daemon stores the archive in its database and returns `archive-key`. Retrieve the stored archive with `show data cat | limit key <key>`.
<!-- source: internal/component/support/register.go -- init -->
<!-- source: internal/component/support/runtime_collectors.go -- collectLogRing, collectReport, collectHealth, collectWatchdog, collectBadPackets, collectDrift, collectGoroutines -->
<!-- source: internal/component/plugin/server/support_modules.go -- registerSupportModules -->
<!-- source: internal/plugins/support/register.go -- init -->

## Get help

For help interpreting a result, [ask on Discord](https://discord.gg/T8s7CjPDne).
For a reproducible bug, [open a GitHub issue](https://github.com/ze-software/ze/issues).
If you suspect a vulnerability, use the [private reporting instructions](../../../../security/index.md)
before sharing details. See [Help and reporting](../../faq/#help)
for the available channels.
<!-- source: website/faq/faq.md -- help -->
<!-- source: SECURITY.md -- vulnerability reporting -->

Start with a short report that another engineer can reproduce.

- Give the output of `ze version`, the platform, and how you installed Ze.
- Describe the intended result, the actual symptom and when it first appeared.
  Include the time zone and any recent configuration change.
- Give the smallest steps that reproduce the problem, the exact error,
  and the checks you tried. Include only the relevant sanitized lines.
- Replace identifying addresses, names and prefixes consistently. Remove
  credentials, tokens, private keys and customer information. Do not post
  a raw archive, packet capture or configuration. If more evidence is
  needed, agree on a private transfer with the maintainer first.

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

## Kernel Audit and Build Provenance

`show system kernel` is a strictly read-only audit command that needs no OS
shell access. It separates live runtime facts read from `/proc` and `/sys`
(`runtime`) from root-slot build provenance in `/etc/ze/kernel-manifest.json`
(`provenance`) and running-versus-installed checks (`verification`).

```
show system kernel
show system kernel | status
show system kernel | mitigations
show system kernel | mitigations | where status == vulnerable
show system kernel | verification
show system kernel | json
```

Every missing, unreadable, or unmounted source appears in `unavailable` with a
reason. Sensitive `/proc/cmdline` parameters are replaced with `<redacted>`,
and `provenance.security-backports` lists only explicit patch headers rather
than inferring vulnerability resolution from a kernel version number.

On Ze appliances, `ze doctor` and `show doctor` run the `host-kernel-audit`
pre-config check. A corrupt or oversized manifest raises
`doctor-host-kernel-manifest-malformed` (fix:
`show system kernel | provenance`), and a running-versus-manifest or
`/lib/modules` mismatch raises `doctor-host-kernel-discrepancy` (fix:
`show system kernel | verification`). Verified appliances and externally
managed Linux hosts (`host-managed`) emit no warning.

<!-- source: internal/plugins/host-cmd/cmd/show_system_kernel.go -- handleShowSystemKernel -->
<!-- source: internal/component/host/kernel_audit.go -- detectKernelAuditFromRoot -->
<!-- source: internal/component/host/kernel_audit_verify.go -- readKernelManifest, verifyKernelAudit -->
<!-- source: internal/plugins/host-cmd/cmd/kernel_audit_doctor.go -- checkKernelAudit, kernelAuditDoctorCheck -->
<!-- source: internal/plugins/host-cmd/cmd/register_doctor_codes.go -- codeDoctorHostKernelManifestMalformed, codeDoctorHostKernelDiscrepancy -->

## Platform Detection

`show host | platform` reports the runtime platform type and capability flags:

```
show host | platform
show host | platform | json
```

Detected platforms: **gokrazy**, **systemd**, **container**, **plain-linux**, **darwin**.

Capability flags: `read-only-root`, `perm-available`, `systemd-available`, `gokrazy-update-socket`, `gokrazy-ui-available`, `reboot-allowed`, `persistent-storage-writable`, `fd-limit-soft-current`, `fd-limit-hard-max`, `fd-limit-raisable`.

`persistent-storage-writable` says whether `/perm` is mounted read-write. The user that runs the command does not change it.

<!-- source: internal/component/host/platform_linux.go -- isMountedReadWrite -->

Platform information is also included in `ze doctor` checks (for example, gokrazy `/perm` writability) and `request support archive` bundles (as the `platform` module).

## Platform Notes

Commands that read `/proc` (`sockets`, `kernel`, `kernel log`, `file-descriptors`, `memory`) are Linux-only. On other platforms they return "not available on this platform". The remaining commands (`tcp-check`, `traceroute`, `goroutines`, `dns`, `profile`, `diagnostics`, `trace`, `watchdog`, `bad-packets`, `drift`, `firewall trace`) work on all platforms, though `traceroute` requires `CAP_NET_RAW` and Linux dataplane drift checkers require Linux.


## Related tasks

- [Report a problem](https://ze-software.net/release/master/guides/production-diagnostics/#get-help)
- [Diagnose a symptom](https://ze-software.net/release/master/guides/production-diagnostics/#quick-reference)
- [Inspect reports](https://ze-software.net/release/master/guides/operational-reports/)
- [Resource trends](https://ze-software.net/release/master/guides/command-reference/#show-host-trend)
- [Check the tunnel MTU](https://ze-software.net/release/master/guides/ipsec/#path-mtu-of-a-tunnel)
- [Collect a support archive](https://ze-software.net/release/master/guides/production-diagnostics/#support-archive)


## Feature overviews

- [Tech-Support Bundle](https://ze-software.net/release/master/features/#feature-support-archive)
- [Production Diagnostics](https://ze-software.net/release/master/features/#feature-production-diagnostics)


## Implementation evidence

- [Tech-Support Bundle (ze request support archive)](https://ze-software.net/release/master/reference/feature-status/#feature-tech-support-bundle)
- [Core Diagnostics](https://ze-software.net/release/master/reference/feature-status/#feature-core-diagnostics)
- [Packet Capture and Decode](https://ze-software.net/release/master/reference/feature-status/#feature-packet-capture-and-decode)
- [Runtime Diagnostics](https://ze-software.net/release/master/reference/feature-status/#feature-runtime-diagnostics)
- [Don't Fragment probes](https://ze-software.net/release/master/reference/feature-status/#feature-dont-fragment-probes)
- [Path MTU diagnostic for IPsec tunnels](https://ze-software.net/release/master/reference/feature-status/#feature-path-mtu-diagnostic-for-ipsec-tunnels)


## Check the configuration

- [BGP peering](https://ze-software.net/release/master/guides/bgp-peering/) — Check the peer settings on both ends.
- [BGP policy](https://ze-software.net/release/master/guides/bgp-policy/) — Find which policy accepted or rejected a route.
- [Web interface](https://ze-software.net/release/master/guides/web-interface/) — Check the listener address, port and login.
- [SSH and access control](https://ze-software.net/release/master/guides/operator-access-rbac/) — Check who can log in and run a command.


## Get help

- [FAQ and support](https://ze-software.net/release/master/faq/#help) — Ask the community or report a bug.
- [Security policy](https://ze-software.net/security/) — Report vulnerabilities privately.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
