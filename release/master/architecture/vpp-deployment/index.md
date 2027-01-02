# VPP Deployment Reference

The first release of Ze supports VPP beside the Linux kernel. This page is
background research: it describes how other operators deploy VPP and what Ze
generates. The [VPP guide](../../guides/vpp/index.md) says how to use it.

Source: 83 blog articles from ipng.ch (Pim van Pelt / IPng Networks, AS8298 / AS50869),
VyOS VPP integration, and GoVPP documentation.

Consolidated notes: `docs/research/vpp-deployment-notes.md`
Feasibility analysis: `docs/research/ze-vpp-analysis.md`

## Production Architecture (IPng AS8298)

IPng Networks runs VPP as the production forwarding plane on all 12 backbone routers across
Europe and US. VPP replaces Linux kernel routing, achieving 8-35x forwarding performance.

| Layer | Technology |
|-------|-----------|
| Forwarding | VPP (custom .deb packages from source) |
| Control plane | Bird2 (custom-built) |
| Config tool | vppcfg (Python, YAML-based declarative config) |
| OS | Debian 12 Bookworm |
| Monitoring | SNMP AgentX (Python) + Prometheus exporter (C) |
| Network namespace | `dataplane` (SSH, SNMP, Bird, all run inside it) |
| LCP plugin | Custom `lcpng` fork with MPLS, sFlow, sub-interface improvements |

## startup.conf Reference

### Production Values (Supermicro SYS-5018D-FN8T, Xeon D1518 4C)

| Section | Key | Value | Rationale |
|---------|-----|-------|-----------|
| unix | nodaemon | (flag) | VPP runs in foreground under process supervisor |
| unix | cli-listen | /run/vpp/cli.sock | vppctl debugging socket |
| unix | log | /var/log/vpp/vpp.log | Process log |
| unix | full-coredump | (flag) | Crash debugging |
| cpu | main-core | 0 | Core 0 for VPP main thread (HT sibling core 4 for Linux) |
| cpu | corelist-workers | 1-3 | Cores 1-3 for VPP workers. `isolcpus=1,2,3,5,6,7` keeps Linux off. |
| buffers | buffers-per-numa | 128000 | 128K buffers. Formula: expected_packets_in_flight * 2. Proven for full DFZ at 10G. |
| buffers | default data-size | 2048 | Packet data bytes, excluding buffer metadata and alignment. Ze fixes this at 2048. |
| buffers | page-size | default-hugepage | Omitted/explicit `2M` uses kernel default hugepages. Explicit `1G` uses `1G`; explicit `default` uses native base pages. <!-- source: internal/component/vpp/startupconf.go -- pageSize --> |
| [memory](https://github.com/FDio/vpp/blob/v26.06/src/vpp/vnet/main.c) | main-heap-size | 1536M (1.5G) | Enough for ~958K IPv4 + ~198K IPv6 full DFZ FIB. |
| statseg | size | 1G | Stats segment shared memory for per-interface/node counters. |
| statseg | page-size | default-hugepage | Uses the same explicit page mode as buffers, including native base pages. <!-- source: internal/component/vpp/startupconf.go -- GenerateStartupConf --> |
| dpdk | dev <pci> { name, num-rx-queues, num-tx-queues } | Per-NIC | See NIC table below. |
| plugins | plugin default { disable } | (block) | Disable all, enable specific. |
| plugins | plugin dpdk_plugin.so { enable } | (line) | Enabled by default. Explicit `vpp.plugins.dpdk false` omits it and is refused with configured DPDK interfaces. <!-- source: internal/component/vpp/managed_startup.go -- VPPSettings.managedStartupPlugins --> |
| plugins | plugin af_packet_plugin.so { enable } | (line) | Emitted only for explicit `vpp.plugins.af-packet true`; default false. <!-- source: internal/component/vpp/startupconf.go -- GenerateStartupConf --> |
| plugins | plugin tap_plugin.so { enable } | (line) | TAP device plugin required by LCP in VPP v26.06 with `plugin default { disable }`. <!-- source: internal/component/vpp/startupconf.go -- GenerateStartupConf --> |
| plugins | plugin linux_cp_plugin.so { enable } | (line) | LCP. Enable when control-plane connectivity needed. |
| plugins | plugin linux_nl_plugin.so { enable } | (line) | Netlink socket listener. Enable with LCP. |
| plugins | plugin acl_plugin.so, nat_plugin.so, vxlan_plugin.so, gre_plugin.so { enable } | (line each) | Each is emitted only when the config uses its feature: a firewall on VPP, a NAT chain, a vxlan tunnel, a gre or gretap tunnel. None has a section of its own here. <!-- source: internal/plugins/firewall/vpp/register_startup.go -- init --> <!-- source: internal/plugins/iface/vpp/register_startup.go -- init --> |
| plugins | plugin policer_plugin.so { enable } | (line) | Emitted once when a firewall `limit-rate`, `traffic control backend vpp` or PPPoE access on VPP needs it, however many do. VPP v26.06 moved policers out of its core. <!-- source: internal/plugins/traffic/vpp/register_startup.go -- init --> <!-- source: internal/component/l2tp/plugins/pppoe-vpp/startup.go -- registerPolicerStartup --> |
| linux-cp | lcp-sync | (flag) | VPP state changes propagate to Linux TAP mirrors. |
| linux-cp | lcp-auto-subint | (flag) | Auto-create sub-TAPs for dot1q/QinQ sub-interfaces. |
| linux-cp | default netns | dataplane | LCP TAPs created in `dataplane` netns. Routing daemons run there. |
| linux-nl | nl-rx-buffer-size | 67108864 | 64MB requested netlink receive buffer. Kernel limits still apply. |

### Generated grammar and upstream consumers

Ze targets the [VPP v26.06 startup format](https://github.com/FDio/vpp/blob/v26.06/src/vpp/conf/startup.conf).
The consumer functions, rather than a third-party template, define the accepted
directives. These links are release-pinned; they cover every section emitted by
`GenerateStartupConf`, including optional settings.
<!-- source: internal/component/vpp/startupconf.go -- GenerateStartupConf, confBuilder.devEntry, pageSize -->

| Section | Generated directives | Upstream v26.06 consumer |
|---------|----------------------|-------------------------|
| `unix` | `nodaemon`, `cli-listen`, `log`, `full-coredump`, optional `poll-sleep-usec` | [`unix_config`](https://github.com/FDio/vpp/blob/v26.06/src/vlib/unix/main.c) |
| `api-segment` | `prefix ze-vpp` | [`api_segment_config`](https://github.com/FDio/vpp/blob/v26.06/src/vpp/api/api.c) |
| `socksvr` | `socket-name` | [`socksvr_config`](https://github.com/FDio/vpp/blob/v26.06/src/vlibmemory/socket_api.c) |
| `cpu` | Optional `main-core`, `corelist-workers` | [`cpu_config`](https://github.com/FDio/vpp/blob/v26.06/src/vlib/threads.c) |
| `buffers` | `buffers-per-numa`, `default data-size 2048`, `page-size` | [`vlib_buffers_configure`](https://github.com/FDio/vpp/blob/v26.06/src/vlib/buffer.c) |
| `dpdk` | `dev <pci>` with optional block containing `name`, `num-rx-queues`, `num-tx-queues` | [`dpdk_config`, `dpdk_device_config`](https://github.com/FDio/vpp/blob/v26.06/src/plugins/dpdk/device/init.c) |
| `plugins` | `plugin default { disable }`; `plugin <name> { enable }` for DPDK, uRPF, the plugins the `vpp` block switches on (Linux CP/NL, WireGuard, LACP, AF_PACKET) and those the registered startup features select | [`vlib_plugin_config`, `config_one_plugin`](https://github.com/FDio/vpp/blob/v26.06/src/vlib/unix/plugin.c) |
| `linux-cp` | Optional `lcp-sync`, `lcp-auto-subint`, `default netns` | [`lcp_itf_pair_config`](https://github.com/FDio/vpp/blob/v26.06/src/plugins/linux-cp/lcp_interface.c) |
| `linux-nl` | `nl-rx-buffer-size 67108864` | [`lcp_itf_pair_config`](https://github.com/FDio/vpp/blob/v26.06/src/plugins/linux-cp/lcp_nl.c) |
| `memory` | `main-heap-size` | [`main` early configuration pass](https://github.com/FDio/vpp/blob/v26.06/src/vpp/vnet/main.c) |
| `statseg` | `size`, `page-size`, optional `socket-name`, optional `per-node-counters` | [`statseg_config`](https://github.com/FDio/vpp/blob/v26.06/src/vlib/stats/init.c) |

Both page-size directives use
[`unformat_log2_page_size`](https://github.com/FDio/vpp/blob/v26.06/src/vppinfra/std-formats.c):
Ze's `2M` setting emits `default-hugepage`, `1G` emits `1G`, and explicit
`default` emits native base pages. The default remains `2M`; no failed allocation
changes the requested mode.
<!-- source: internal/component/vpp/startupconf.go -- pageSize -->
`default-hugepage-size` is a separate key in the `memory` section, not a
page-size value. Ze does not emit that key or set the main heap's page size.
VPP's main heap therefore retains the upstream OS-page default.

The buffer directive has a space in `default data-size`; `default-data-size`
is rejected. The Linux netlink socket directive requires the `nl-` prefix;
`rx-buffer-size` is rejected. Unit contracts pin the corrected sections, but
source matching does not establish native startup. A native run must still
prove the installed plugin set, memory allocation, CPU affinity, device access,
namespace access and API connection on the deployment host.
<!-- source: internal/component/vpp/startupconf_test.go -- TestStartupConfConsumerGrammar -->


### startup.conf Syntax

Forwarding features register their additional startup requirements with
`RegisterStartupFeature`. Each declaration supplies its plugin, section flags
and the config roots its predicate reads. The registration extends the VPP
plugin's `ConfigReads`; the SDK delivery list derives from the same declarations.
`ParseConfigSections` selects immutable requirements from the delivered candidate,
and `GenerateStartupConf` renders only the selected requirements. The VPP
component does not enumerate the forwarding features that consume it.

The section is optional. A plugin that reads no startup.conf section, such as
the ACL, NAT, VXLAN, GRE and policer ones, is only loaded, and flags without a
section are refused at registration. Several features can select one plugin:
startup.conf names it once, and at most one of them may bring its section.

`TestBackendPluginAPIsAreDeclared` reads the product source and fails when a
package uses a plugin's binary API that no registered feature declares. It
takes plugin or core from the header of the generated binding, which names the
VPP release GoVPP was generated from (`v26.06`, pinned commit
`c3200b88dc46bd380f00a49ca3392a102cc1980b`). An API that moved into a plugin
after that release would still read as core there until `movedToPlugin` tracks
it; for the pinned `v26.06` bindings `movedToPlugin` is empty. The test is tied
to the VPP commit that Ze builds, so a new VPP checks the locations again.
<!-- source: internal/component/vpp/startup_feature.go -- validateStartupSection, RegisteredStartupFeatures -->
<!-- test: internal/le/build/vpp/declared_test.go TestBackendPluginAPIsAreDeclared -->
<!-- source: internal/component/vpp/register_startup_feature.go -- RegisterStartupFeature -->
<!-- source: internal/component/vpp/startup_feature.go -- ParseConfigSections, startupConfigRoots -->
<!-- source: internal/component/vpp/startupconf.go -- GenerateStartupConf -->

A feature can also declare `StartupLinkHold` (`LinkHold` on `StartupFeature`)
when VPP links must wait before going admin up until that feature has applied
its rules. Registration requires all three deny-ACL callbacks (`BindDenyACL`,
`RemoveDenyACL`, `SweepDenyACLs`) to be non-nil and retains them in the
startup-feature registry so they remain callable even after a commit removes the
feature from `VPPSettings`. Selected settings keep only an immutable boolean so
`VPPSettings.HoldsLinks()` reports whether any active feature holds links while
identical candidates still compare equal. `LinkHold` (`link_hold.go`) owns the
published link-hold coordination API across manager lifetimes.
<!-- source: internal/component/vpp/startup_feature.go -- StartupLinkHold, VPPSettings.HoldsLinks -->
<!-- source: internal/component/vpp/link_hold.go -- LinkHold, ActiveLinkHold, RegisterLinkRaiser, RaiseOutcome, RaiseResult -->
<!-- test: internal/component/vpp/startup_link_hold_test.go TestStartupFeatureLinkHoldValidation, TestStartupFeatureLinkHoldPropagationAndEquality, TestLinkHoldWiringPassThroughAndDenyACLHooks -->

A feature can also declare `StartupRuntime` with its generated binary API
messages and its own diagnostic code. Registration copies each message's name,
CRC and type. The compatibility check reads the message table supplied by the
VPP instance on the configured API socket. It therefore tests the loaded
plugin's API, including patched layouts, rather than a library on disk.
<!-- source: internal/component/vpp/startup_runtime.go -- newStartupRuntime, VPPSettings.checkStartupRuntime, VPPSettings.checkStartupAPI -->

Each runtime declaration registers a doctor check with the same requirements.
An answered API mismatch is an error. A connection that cannot be queried is
a warning, because it does not prove a plugin is absent. The check opens and
closes its own API client and never starts or stops the VPP process.
<!-- source: internal/component/vpp/startup_doctor.go -- registerStartupDoctor, checkStartupDoctor, probeStartupRuntime -->

When `vpp.startup-cli-file` is configured for managed VPP, the manager first
compares the retained API Unix peer with the supervised child's atomic process descriptor, then
executes that exact file once through a synchronous CLI request on the same
connector generation. The native reply,
stream close, caller context and generation must all succeed before statistics
and readiness. Generated startup.conf omits asynchronous unix exec for this
setting. Native failure kills and reaps the original child before runOnce
returns. The independent retained pidfd observer alone proves physical death;
notification may precede reap. External supervision owns its own bootstrap.
<!-- source: internal/component/vpp/startup_cli.go -- ExecuteStartupCLI, VPPManager.activateManagedRuntime -->

`SyncLCPPairs` sends one fixed command, `lcp lcp-sync on`, by the same request
and with the same checks. VPP then copies the addresses that its interfaces
have already to their Linux devices, which a new device does not get by itself.
The caller must not send it when `vpp lcp sync` is false, because the command
turns the copy on.
<!-- source: internal/component/vpp/lcp_sync.go -- SyncLCPPairs -->
<!-- source: internal/component/vpp/startup_cli.go -- executeCLI -->
<!-- source: internal/component/vpp/vpp.go -- VPPManager.runOnce -->

The manager checks selected runtime requirements after publishing statistics
and before announcing readiness. A refusal closes the statistics owner and
the candidate API connection. The plugin's startup callback waits for this
answer, so a dependent plugin cannot start against an unchecked connection.
Each ready lifetime emits one disconnected event when it ends, including a
configuration replacement. A candidate that fails before readiness emits no
disconnected event.
<!-- source: internal/component/vpp/runtime_stats.go -- VPPManager.activateRuntimeStats -->
<!-- source: internal/component/vpp/startup_readiness.go -- VPPManager.notifyStartup, VPPManager.retireReadiness -->

Configuration applies use the SDK's existing transaction. The lifecycle
cancels and joins the previous manager before starting a replacement, then
waits for the replacement's readiness. If the candidate fails after confirmed
cleanup, it reinstalls the previous settings before answering the failed apply.
Unresolved native cleanup retains the joined original manager and its exact
binder receipt instead. The failed apply leaves the transaction broken and
starts neither a candidate nor restoration. Each later configuration operation
or stop makes at most one retry against that same receipt before admitting a
replacement. Confirmed driver restoration clears that custody; an unresolved
child-cleanup result remains a separate barrier. If restoration also fails,
the transaction retains the original settings for a later retry.
Selected startup settings contain immutable requirements; registry predicates
are used during selection and do not make equal settings compare unequal.

A candidate that differs only in which features need the plugins already
loaded, or in telemetry polling settings (`vpp.stats.groups` and
`vpp.stats.poll-interval`), starts the same VPP, so it restarts nothing. The
lifecycle checks the candidate's messages on the live VPP, adopts its
requirements (which a later crash restart checks as well), and hot-reloads the
active telemetry poller in place. Changing `vpp.stats.segment-size`,
`vpp.stats.socket-path`, or `vpp.stats.per-node-counters` alters `startup.conf`
and takes the ordinary replacement. Missing messages refuse the commit, and the
running VPP keeps its settings. When the live VPP cannot be asked, the
lifecycle takes the ordinary replacement.
<!-- source: internal/component/vpp/startup_requirements.go -- startupRequirements.adopt, startsSameVPP -->
<!-- test: internal/component/vpp/startup_requirements_test.go TestVPPMovedPluginNeedKeepsRunningVPP, TestVPPMovedPluginNeedRefusedKeepsPreviousSettings, TestStartsSameVPPHotReloadStats -->
<!-- source: internal/component/vpp/register.go -- runVPPEngine, runConfiguredVPP -->
<!-- source: internal/component/vpp/startup_lifecycle.go -- newVPPConfigTx, vppLifecycle.Install, vppLifecycle.replace -->
<!-- source: internal/component/vpp/runtime_stats.go -- updateActiveStatsSettings, runtimeStats.UpdateStatsSettings -->
<!-- source: internal/component/vpp/cleanup_outcome.go -- nativeCleanupReceipt.retry -->

VPP's startup.conf uses a custom format (not INI, not YAML):

```
section-name {
  key value
  key value value
  flag-without-value
  nested-section {
    key value
  }
}
```

String values are unquoted. Multi-word keys such as `default data-size` and
`default netns` use spaces. The emitted boolean directives are bare flags
(present = true); this is not a rule for every VPP option.
Dev entries use PCI address as the key with a nested block for per-device options.

## Runtime statistics

The VPP manager connects the statistics segment after the binary API handshake
and the configured managed bootstrap's successful completion,
even when no metrics exporter is configured. Before publishing the connection
and emitting `connected` or `reconnected`, it probes the active enabled stat
groups (`probeInitialGroups`): a singly failing or unselected group does not
prevent publication when another enabled group succeeds, while generation,
disconnect, or `SO_PEERPIDFD` mismatch aborts immediately. Subscriber
accounting therefore has the same counter source with or without telemetry. A
failed connection or group read remains explicitly unavailable; it is never
interpreted as zero traffic or idle time. Each enabled stat group in
`statGroupRegistry` (`interfaces`, `nodes`, `system`, `errors`, `buffer-pools`,
`memory`, and opt-in `workers`) is polled independently so one failing group
sets its own `ze_vpp_stats_group_up{group}` to `0`, clears its labeled series,
and raises `doctor-vpp-stats` for its subject while every other enabled group
continues updating. The runtime doctor and health row retain
`doctor-vpp-stats`, with the underlying failure in `show warnings`, and the
companion post-config check `vpp-stats-per-node-counters` reports
`doctor-vpp-stats-per-node-counters` when `nodes` is explicitly selected while
`per-node-counters` is `false`. An unavailable statistics segment does not
restart an otherwise usable VPP API.
<!-- source: internal/component/vpp/runtime_stats.go -- VPPManager.activateRuntimeStats, runtimeStats.probeInitialGroups -->
<!-- source: internal/component/vpp/telemetry.go -- statGroupRegistry, statsPoller.poll, statsPoller.clearAll -->
<!-- source: internal/component/vpp/runtime_stats_doctor.go -- checkRuntimeStats, reportRuntimeStatsFailure, checkStatsPerNodeCounters -->

A session retains its binary API connector and connection generation.
`InterfaceCountersForGeneration` accepts only the statistics connection published
for that pair and checks the generation again after reading. A replaced VPP
process cannot answer an older session's counter request. Statistics reads are
serialized because GoVPP updates cached statistics directories. When telemetry
is configured, its one poller uses that same owner. Shutdown cancels and joins
the poller, withdraws the statistics publication, deletes the active poller's
labeled Prometheus series (`statsPoller.clearAll`) so a replacement generation
with fewer enabled groups never inherits orphaned series on the shared registry,
and disconnects the stats client before closing the binary API connection. A
success clears only the same live owner's statistics category, and a confirmed
new statistics connection clears its own connection failure.
<!-- source: internal/component/vpp/runtime_stats.go -- statsForGeneration, runtimeStats.readLocked, runtimeStats.read, runtimeStats.Close -->

Per-session counters come from one shared snapshot, not one dump per session.
`InterfaceCountersForGeneration` answers one interface index from the
statistics owner's latest dump, indexed by interface, and takes a new dump
only when that one started before the caller's freshness bound. Reading every
subscriber within one interval therefore costs one dump and one lookup per
session. A fresh read (the bound set to the call time) still shares the one
dump that starts after it, with every other fresh read waiting behind it. The
snapshot belongs to the statistics owner of one API generation, and every
answer re-checks that generation, so a replaced VPP process never answers from
it. A request with no bound is refused, a failed dump discards the snapshot so
the failure reaches the next caller, and a missing or duplicated interface row
is an error.
<!-- source: internal/component/vpp/runtime_stats_counters.go -- InterfaceCountersForGeneration, runtimeStats.interfaceCounters, runtimeStats.refreshCountersLocked -->
<!-- source: internal/component/vpp/vpp.go -- VPPManager.runOnce -->

## System Prerequisites

| Requirement | Value | How to set |
|-------------|-------|-----------|
| Hugepages | 3072 x 2MB (6GB) | `echo 3072 > /sys/kernel/mm/hugepages/hugepages-2048kB/nr_hugepages` |
| IOMMU | Enabled | BIOS: enable VT-d/AMD-Vi. Kernel: `intel_iommu=on iommu=pt` |
| CPU isolation | Worker cores | `isolcpus=<worker-cores>` kernel param (prevents Linux scheduler interference) |
| Netlink socket buffer | 64MB | `sysctl net.core.rmem_default=67108864` |
| Min hardware | 4 cores, 8GB RAM | 1 main + N workers + hugepage memory |

### Hugepage Sizing

| Use case | Hugepage count (2MB) | Total memory |
|----------|---------------------|-------------|
| Lab/small | 1024 | 2GB |
| Production 10G | 3072 | 6GB |
| Full DFZ + large buffers | 4096 | 8GB |

Formula: `main_heap + buffers * data_size + statseg + overhead`. Round up generously.

## NIC Support and Driver Binding

### Driver Matrix

| NIC | Chip | Speed | Driver | Binding method |
|-----|------|-------|--------|---------------|
| Intel X710/XL710 | i40e | 10G/40G | vfio-pci | Standard DPDK bind |
| Intel E810 | ice | 25G/100G | vfio-pci | Standard DPDK bind |
| Intel X520/X540 | ixgbe | 10G | vfio-pci | Standard DPDK bind |
| Intel i350 | igb | 1G | vfio-pci | Standard DPDK bind |
| Intel i210 | igb | 1G | vfio-pci | Standard DPDK bind |
| Mellanox ConnectX-5+ | mlx5 | 25G/100G | RDMA (bifurcated) | NO vfio. `create interface rdma`. |
| VirtIO | virtio | Variable | VPP native | No DPDK bind needed. |

### DPDK Bind Sequence (vfio-pci)

Ze loads `vfio`, `vfio_pci` and `vfio_iommu_type1`, then handles only the
configured PCI addresses:

1. Read the current `driver` symlink. An already-vfio device remains borrowed;
   Ze does not acquire custody of its existing attachment or override.
2. Read the exact original override from `driver_override_raw` when available,
   otherwise an unambiguous legacy `driver_override`, and retain both original
   values in the binder's process-local receipt. An empty original driver is
   meaningful state.
3. Unbind the original driver when present, select `vfio-pci` in that device's
   `driver_override`, then write that exact PCI address to
   `/sys/bus/pci/drivers/vfio-pci/bind`. Verify the resulting driver.
4. On teardown, detach only the owned VFIO attachment. If an original driver
   existed, temporarily select it in `driver_override` and bind the exact
   address to it. Restore the original override after the driver is restored.
   An originally driverless device remains driverless.

Every retry reads the same device's actual driver and override. A completed
detach, driver bind or override write is not repeated. The receipt is removed
only after complete restoration; failed native calls remain wrapped causes.
A failed later input preserves both its primary error and any failed rollback.
No on-disk recovery journal or native hardware restoration proof is implied by
the portable operation-table tests.
<!-- source: internal/component/vpp/dpdk.go -- DPDKBinder, bindPCIWithOps, restoreDPDKDevice -->

Only absence of `driver_override_raw` allows legacy fallback. A failed raw read
keeps its original cause, while a legacy `(null)` is refused before device
mutation because it does not identify the original override. The reader removes
only one final newline; spaces, tabs and carriage returns remain policy bytes.
Restoration writes a nonempty value without an added newline and clears an
unset override with exactly one newline. An ambiguous legacy host needs a
kernel that provides the raw getter before Ze can bind the NIC.
<!-- source: internal/component/vpp/dpdk.go -- readDriverOverrideAt, setDriverOverrideAt, readSysfsValue -->

The configured-device doctor check uses the binder's same read-only original
state capture. It skips missing devices and borrowed VFIO attachments, reports
capture failure with its original path and cause, and changes no device state.
Portable file and operation-table controls do not establish raw-getter kernel
support or physical NIC restoration.
<!-- source: internal/component/vpp/doctor_dpdk_linux.go -- checkVPPDPDK, dpdkOriginalStateDiagnostic -->
<!-- source: internal/component/vpp/dpdk.go -- readDPDKOriginalState -->

The earlier vendor/device-wide `new_id` path could attach an unconfigured
matching driverless NIC: Linux v7.3 `do_pci_add_dynid` calls `driver_attach`,
which walks every bus device and attempts matching probes. Removing that ID
does not detach those devices. Ze therefore uses per-device override and exact
bind, with no `new_id`, `remove_id` or bus rescan. The pinned consumers are
[PCI dynamic IDs and override matching](https://github.com/torvalds/linux/blob/v7.3/drivers/pci/pci-driver.c),
[driver attachment](https://github.com/torvalds/linux/blob/v7.3/drivers/base/dd.c),
[exact-address bind and override attribute](https://github.com/torvalds/linux/blob/v7.3/drivers/base/bus.c),
and the [PCI sysfs ABI](https://github.com/torvalds/linux/blob/v7.3/Documentation/ABI/testing/sysfs-bus-pci).

The manager classifies an expected kill from the original command's actual
reaped `ProcessState`, never from an error string or cancellation alone. A
separate failed native cleanup remains a typed cause and stops child restart.
Deferred DPDK restoration errors are joined into the terminal manager result.
The independent retained-pidfd observer still supplies physical process-exit
proof; neither cancellation nor that proof alone confirms NIC restoration.
<!-- source: internal/component/vpp/cleanup_outcome.go -- nativeCleanupError, expectedVPPKill, managedChildCleanup -->
<!-- source: internal/component/vpp/vpp.go -- runWithOps, runOnce, waitVPPConnection -->

### Mellanox RDMA Exception

mlx5 NICs use bifurcated driver mode. The kernel `mlx5_core` driver stays loaded. VPP creates
the interface via `create interface rdma host-if <pci-addr>` instead of a DPDK dev entry.

This means:
- No vfio binding step
- No driver save/restore
- DPDK section in startup.conf does NOT include mlx5 devices
- Interface creation uses GoVPP `RdmaCreate` API instead of DPDK auto-discovery
- Performance is equivalent to DPDK for mlx5

This describes VPP's general Mellanox handling. Ze's own VPP integration does not yet
implement RDMA/mlx5 interface creation (there is no `RdmaCreate` call in the codebase);
this section is background for a future deployment path.

### NIC-Specific Quirks

| NIC | Issue | Workaround |
|-----|-------|-----------|
| Intel X710 (early VPP 21.06) | DPDK driver failures with vfio-pci and igb_uio | Upgrade VPP. Fixed in later releases. |
| Intel i40e (some firmware) | RSS problems with flow-director enabled | Disable flow-director in DPDK dev config. |
| Any NIC with jumbo frames | Default buffer size (2048) too small for one buffer | External startup.conf can set `default data-size 9216`; Ze's generated configuration fixes it at 2048. |

## LCP (Linux Control Plane) Plugin

### Architecture

LCP creates a device in Linux for each VPP interface it is asked to pair, and for no other.
Ze asks for a pair for each enabled Ethernet port, VLAN, tunnel, WireGuard interface, dummy
and bond of its configuration. A bond member and a mirror destination get none. The device is
a TAP, a TUN for a GRE, IPIP or WireGuard interface, and a VLAN device on the TAP of the
parent for a VLAN. Routing daemons (ze's BGP) run in Linux and see these devices. VPP's
netlink route plugin syncs kernel route changes to VPP's FIB.
<!-- source: internal/plugins/iface/vpp/host_side.go -- EnsureHostSide -->

```
VPP interface (TenGigabitEthernet3/0/0) <---> Linux TAP wan0 (in Ze's netns)
                                                  |
                                              ze BGP reactor (TCP bind on TAP)
```

### lcpng vs Upstream LCP

| Feature | Upstream LCP (VPP 25.02+) | lcpng (IPng fork) |
|---------|--------------------------|-------------------|
| Basic TAP mirroring | Yes | Yes |
| lcp-sync (VPP to Linux) | Yes | Yes |
| lcp-auto-subint | Yes | Yes |
| MPLS interface enable | No | Yes |
| MPLS route sync | No | Yes |
| sFlow hooks | No | Yes |
| Sub-interface fixes | Partial | Full |

**Recommendation for ze:** Start with upstream LCP. Evaluate lcpng when vpp-3 (MPLS) needs
LCP MPLS support.

### TAP Interface Naming

LCP takes the name of the Linux device from the request for the pair, and refuses one over
15 characters. It never shortens a name. Ze sends the name of the interface in its
configuration, so the port `TenGigabitEthernet3/0/0`, configured as `wan0`, has the TAP
`wan0`. The device of a VLAN is the name of its parent, a dot and the VLAN id. A port, a
VLAN or a tunnel with a name VPP refuses gets no Linux device, and `ze doctor` reports it
under `doctor-vpp-lcp-pair`.
<!-- source: internal/plugins/iface/vpp/lcp.go -- checkHostName -->
<!-- source: internal/plugins/iface/vpp/doctor_lcp_config.go -- checkVPPLCPNames -->

### Network Namespace

IPng creates its LCP TAPs in a `dataplane` netns, which isolates the forwarding plane
from the management plane. Ze's `vpp.lcp.netns` is empty by default: Ze names no
netns, and VPP creates the TAPs in its own, which is Ze's when Ze starts VPP. Ze does
not enter a network namespace by itself: BGP, SSH and the web UI bind in the namespace
the ze process runs in. With a name in `vpp.lcp.netns`, start Ze in that namespace
when they must listen on LCP TAPs.
<!-- source: internal/component/vpp/config.go -- LCPNetnsDefault -->
<!-- source: internal/component/vpp/startupconf.go -- default netns in the linux-cp section -->

Ze's interface backend exposes actual pair readback through
`iface.LCPPairReader.GetLCPPair`. The caller MUST first resolve the device through
that backend's link read. Exact VPP link readback records the native name and
index without replacing the configured logical name used by interface events.
Pair lookup reads this existing native identity directly, then uses an owned
context-bound stream; it never starts the shared channel's lazy interface dump.
An unresolved name is a failed lookup, not proof that a pair is absent. The
targeted `lcp_itf_pair_get_v2` exchange must contain one details message and its
explicit final reply, with matching identity. When `vpp.lcp.netns` holds a name, the
pair must be in that namespace. When it is empty, the answer carries the namespace VPP
reports. In both cases the reported name must pass the check of a configured one,
because a caller builds a path from it.

<!-- source: internal/component/iface/lcp_pair.go -- LCPPairReader -->
<!-- source: internal/plugins/iface/vpp/query.go -- detailsByNameLocked -->
<!-- source: internal/plugins/iface/vpp/naming.go -- learnNativeName, lookupNativeIndex -->
<!-- source: internal/plugins/iface/vpp/lcp_query.go -- GetLCPPair, readLCPPair -->

## VPP Interface Role Registry and Validation

Ze validates cross-feature VPP interface roles and referenced-interface
deletions before apply without `internal/component/vpp` enumerating its
consumers. Mirroring `RegisterStartupFeature`, each `ze_vpp`-gated feature
package registers a pure, concurrent-safe candidate-tree reader through
`vpp.RegisterInterfaceRoleProvider`.
<!-- source: internal/component/vpp/verify_refs.go -- RegisterInterfaceRoleProvider, verifyVPPInterfaceRefs, vppInterfaceInUseConflicts, vppInterfaceInUseDoctorCheck, incompatibleRoles, collectDeclaredTargets, detectReferencedDeletions -->
<!-- source: internal/plugins/iface/vpp/interface_roles.go -- interfaceRoleUsages -->
<!-- source: internal/plugins/traffic/vpp/interface_roles.go -- interfaceRoleUsages -->
<!-- source: internal/plugins/firewall/vpp/interface_roles.go -- interfaceRoleUsages -->
<!-- source: internal/component/l2tp/plugins/pppoe-vpp/startup.go -- registerStartup, interfaceRoleUsages -->

The VPP verifier registers with `config.RegisterCandidateVerifier` (always-on
`internal/component/config`, zero import of `vpp`). `VerifyPluginConfigMapTransition`
and `Server.reloadConfig` invoke `config.RunCandidateVerifiers` over
`(previous, candidate)`, covering `ze config validate`, editor/web/API commits,
and daemon reloads uniformly. `LoadConfigForStart` does not run candidate
verifiers, so `ze start` stays unblocked by pre-existing conflicts; instead,
the parsed-config `ze doctor` check `vpp-interface-in-use` reports them under
`doctor-vpp-interface-in-use`.
The verifier reads the primary data-plane selector first and accepts every
candidate that does not select VPP, including one in a build whose plugins
declare no selector.
<!-- source: internal/component/vpp/verify_refs.go -- verifyVPPInterfaceRefs, isVPPDataPlaneMap, selectsVPP -->
<!-- source: internal/component/config/plugin_verify.go -- RegisterCandidateVerifier, RunCandidateVerifiers, VerifyPluginConfigMapTransition -->
<!-- source: internal/component/plugin/server/reload.go -- Server.reloadConfig -->
<!-- source: internal/component/vpp/register_doctor_codes.go -- doctorVPPInterfaceInUseCode, doctorDiagnosticCodes -->

### Incompatible Role Matrix

Each provider emits `(Interface, Role, Source)` entries using
`InterfaceRoleKind`. `incompatibleRoles` evaluates pairs symmetrically:

| Role pair | Verdict | Notes |
|-----------|---------|-------|
| `RoleMember` vs `RoleFeature`, `RoleMirrorDestination`, `RoleLCPPaired` | Conflict | Bridge or bond members are exclusive L2 ports |
| `RoleMember` vs `RoleMember` | Conflict when `Source` differs | Rejects membership in two bonds or in both a bond and a bridge |
| `RoleMirrorDestination` vs `RoleFeature`, `RoleMember`, `RoleLCPPaired` | Conflict | SPAN mirror destinations are exclusive capture sinks |
| `RoleLCPPaired` vs `RoleFeature` | Compatible | PPPoE requires LCP and LCP-paired interfaces may carry QoS |

`firewall/vpp`'s provider (`interfaceRoleUsages`) binds filter ACLs globally
across live interfaces and emits no usages for filter chains. When VPP NAT44-ED
is active, `interfaceRoleUsages` emits one `RoleFeature` usage for the outside
interface and source NAT term (`firewall NAT <location>`). Role validation
refuses bridge, bond, and SPAN mirror conflicts on that interface. It also
prevents deleting that interface while NAT references it.
`iface/vpp` keeps `refuseIfBondMember` in `bond.go` as runtime defense-in-depth.
<!-- source: internal/plugins/firewall/vpp/interface_roles.go -- interfaceRoleUsages, planNATFromTree -->

### Transition Deletion Rules

When `previous != nil`, `collectDeclaredTargets` walks the compiled `interface`
schema lists dynamically (never a hardcoded kind list) to collect active
physical, dummy, `veth` (and its `peer`), the ports of a `cross-connect`, bond, wireguard, bridge, and tunnel
(`gre`, `gretap`, `ipip`, `vxlan`) interfaces plus every active
`<parent>.<vlan-id>` VLAN sub-interface with its parent attribution.
`detectReferencedDeletions` refuses removing any target still referenced in the
candidate tree:

- Self-owned `RoleLCPPaired` entries are excluded so deleting an unreferenced
  LCP-paired `dummy` or `bond` remains allowed.
- Removing a referenced `<parent>.<vlan-id>` unit while its parent stays names
  the exact sub-interface and referencing feature.
- Deleting a parent interface whose `<parent>.<vlan-id>` unit is still
  referenced names both the deleted parent and the referenced sub-interface.
- Static single-file configs (`previous == nil`) naming an unmanaged device
  outside `interface {}` (such as `traffic control` on an undeclared `eth0`)
  remain accepted.

## GoVPP Connection

Resource owners capture `Connector.ConnectionGeneration` when they acquire
VPP state and use `NewStreamForGeneration` for later operations. The epoch
changes on successful connection publication and every close. Checking it and
selecting the connection share the connector mutex, so a retained session or
LCP-map lease cannot send its cleanup to a replacement connection through the
same connector object. Each returned stream remains the caller's resource
and must be closed.
<!-- source: internal/component/vpp/conn.go -- Connector.ConnectionGeneration, Connector.NewStreamForGeneration, Connector.Close -->

`Connector.NewChannel` puts a time limit on every channel before it hands it
out: 10 seconds, or `ze.vpp.reply-timeout` between 1 and 60 seconds. GoVPP itself
waits forever, and it hands closed channels out again with the limit of their
last user. A request that VPP does not answer in time fails with
`core.ErrReplyTimeout`. The FIB, firewall and traffic writers then put the limit
of their own variable on their channel.
<!-- source: internal/component/vpp/reply_timeout.go -- ReplyTimeout -->
<!-- source: internal/component/vpp/conn.go -- Connector.NewChannel -->

The interface backend gives each request a channel of its own and counts each
request that VPP leaves unanswered. Its error matches `iface.ErrBackendTimeout`
beside `core.ErrReplyTimeout`. A read of an LCP pair uses a stream, which has a
limit of 5 seconds and counts in the same way. A request that the lost connection
kept from being sent, or from being answered, matches
`iface.ErrBackendNotConnected` instead and is not counted.
<!-- source: internal/plugins/iface/vpp/channels.go -- channelSet.explain, channelSet.take -->
<!-- source: internal/plugins/iface/vpp/lcp_query.go -- readLCP -->
<!-- test: internal/plugins/iface/vpp/channels_test.go TestChannelSetMarksMissingAnswer -->

`OpenCommitView` answers a view of that backend for one step of a commit. The view
works on one connection. After the first missing answer or lost connection it
sends nothing more, and it answers every later request with that first error. The
undo of the step reopens the view, which then sends each request, but only to the
VPP process the step worked on. `show interface` and the monitor do not use the
view, so an answer they miss does not reach the commit.
<!-- source: internal/plugins/iface/vpp/apply_view.go -- OpenCommitView, commitChannel -->
<!-- test: internal/plugins/iface/vpp/channels_test.go TestCommitViewKeepsFirstMissingAnswer, TestCommitViewAfterLostConnection -->

### Socket Transport

GoVPP connects via Unix socket at `/run/ze-vpp/api.sock`. Pure Go, no CGo.

Ze uses synchronous `core.Connect`, with at most ten attempts separated by one
second when the manager starts a connection. Each successful connection owns
one health worker. A failed bounded control-ping probe invalidates the published
generation before notifying the manager. Closing the connector cancels and joins
that worker. GoVPP's `AsyncConnect` is deliberately avoided: its internal redial
could otherwise replace the underlying socket while Ze still held an older
generation. Existing streams must remain tied to their original Unix connection.
<!-- source: internal/component/vpp/conn.go -- Connector.Connect, Connector.closeConnection -->
<!-- source: internal/component/vpp/conn_health.go -- connectVPPOnce, Connector.connectionLost, stopConnectorHealth -->

A stream context does not interrupt GoVPP's native Unix socket write. Bounded
shutdown also requires the retained
[`govpp-socket-bounded-close.patch`](https://github.com/ze-software/ze/blob/main/internal/le/vendorpatch/patches/govpp-socket-bounded-close.patch).
Its separate deadline mutex prevents an ordinary writer from extending or
clearing the shutdown deadline, while the client-delete handshake remains
allowed. A failed partial write closes that connection before another request
can use it. Apply the diff to the vendored module through `./le setup install`
before claiming this native shutdown bound. The public-adapter tests in
`govpp_socket_transport_test.go` exercise a real Unix peer that withholds reads,
concurrent sends during disconnect, and the healthy client-delete request.

On API loss, the manager kills and waits for the exact VPP child it supervised
before returning or restarting. Managed startup obtains an owned process
descriptor atomically with child creation (`SysProcAttr.PidFD`) and compares its
pidfs identity with the actual API socket peer before the startup CLI barrier,
statistics and readiness. Other process attributes remain intact. A claimed
PID has no authority, including across PID namespaces.

Statistics capture the actual Unix socket that transfers the mapped segment,
disable automatic socket replacement, and retain that peer. API and statistics
must name the same live pidfs device and 64-bit inode before any initial read,
before atomic provider installation under the original connector lock, and
before and after subsequent reads. A different statistics process refuses
readiness. Unsupported or unknown physical identity refuses with a diagnostic;
neither a pathname, integer PID nor boot timestamp repairs it.

The manager disconnects statistics before closing its original API transport.
A late old child wait cannot close a newer generation. A completed wait alone
never publishes `ProcessExit`: the retained physical witness is the sole
notifier and requires kernel-confirmed whole-process exit. Notification may
precede the original child's reap; the manager still joins that child before
runOnce returns. Retained `ProcessLease` owners validate the sealed exact
physical proof before releasing obligations. `Covers` checks the logical epoch
only and cannot replace that validation.

One bounded worker covers each retained API lifetime, including after its
manager disconnects. Owners retain a lease before their first native mutation
and keep it through unresolved cleanup. Ordinary `Close` releases its mutex
before joining final descriptor cleanup; a notification uses nonjoining
`Retire`. A proof also covers other retained epochs of the same physical
process, but cannot retire a live foreign peer. Observation failure remains
unknown. At most 1,024 physical API lifetimes and 131,072 references per lifetime
are retained; no reconnect history accumulates. `ze doctor` probes the actual
socketpair/pidfs capability, and `doctor-vpp-process` retains observation and
descriptor-close failures. The server must create its own listeners: inheriting
another process's listener does not change its original kernel peer owner.

`Connector.PeerNetworkNamespace` asks through the same handle whether the VPP
process runs in Ze's own network namespace. The answer is "same", "other", or
"unknown" with the reason. It compares the device and the inode of the two
namespaces. A kernel older than Linux 6.11 has no request for it on a pidfd.
Ze then reads the PID that the handle has in `/proc/self/fdinfo`, and
`/proc/<pid>/ns/net`. In both cases the handle must show after the read that
the process still runs. Every other failure is "unknown", and never "same". For
Ze's own namespace it reads that of the calling thread
(`/proc/thread-self/ns/net`), because the main thread can stay in a namespace
that a worker entered on it.
<!-- source: internal/component/vpp/process_peer_netns.go -- PeerNetworkNamespace, Connector.PeerNetworkNamespace -->
<!-- source: internal/component/vpp/process_peer_netns_linux.go -- peerNetworkNamespace, peerNetworkNamespaceFromProc, ownNetworkNamespacePath -->
<!-- test: internal/component/vpp/process_peer_integration_linux_test.go -- TestPeerNetworkNamespace -->
<!-- source: internal/component/vpp/process_peer.go -- ProcessLease, Connector.checkStatsProcessLocked -->
<!-- source: internal/component/vpp/process_peer_linux.go -- captureProcessWitness -->
<!-- source: internal/component/vpp/process_managed_linux.go -- startManagedProcess -->
<!-- source: internal/component/vpp/vpp.go -- waitVPPConnection, VPPManager.runOnce -->
<!-- source: internal/component/vpp/process_exit.go -- ProcessExit, Connector.bindManagedProcess, Connector.retireManagedConnection -->

External supervision mode was removed (`config.MustRegisterDeletedLeaf` rejects
`vpp.external`): Ze manages every VPP it runs via `exec` or `systemd`
(`ze-vpp@<release>.service`). On API loss (`alive-time` / declared
`long-read-time`, `transport`, or `process-exit`), `VPPManager` emits
`vpp/lost` before `vpp/disconnected`, tries form (1) same-process adoption
within `verify-time` (`vpp/adopted`), and otherwise terminates the retained
pidfd witness, awaits kernel exit proof, restarts, and reconfigures. Passing
`deadline` or `crash-loop.count` emits `vpp/withdrawn`, withdraws VPP
interfaces, continues backoff restarts (capped at 60 s), and emits
`vpp/recovered` once healthy (after a 60 s–600 s stability wait for crash-loop
withdrawals). `ze doctor` exposes active recovery, start-method prerequisites,
late-port waits, and outside-unit / foreign-VPP identity checks (`vpp-recovery`,
`vpp-start-method`, `vpp-port-absent`, `vpp-unit`).
<!-- source: internal/component/vpp/lifecycle.go -- VPPManager.runLifecycle, VPPManager.runLifecycleWithOps -->
<!-- source: internal/component/vpp/doctor_recovery.go -- vppRecoveryDoctorCheck, vppStartMethodDoctorCheck, vppPortAbsentDoctorCheck -->

### API Clients

GoVPP provides typed RPC service clients generated from VPP's `.api.json` files:

| Client | Purpose | Key APIs |
|--------|---------|----------|
| ip.RPCService | IPv4/IPv6 routes | IPRouteAddDel, IPRouteDump |
| mpls.RPCService | MPLS labels | MplsRouteAddDel, MplsInterfaceEnableDisable |
| interfaces.RPCService | Interface mgmt | SwInterfaceSetFlags, SwInterfaceAddDelAddress, SwInterfaceDump |
| vxlan.RPCService | VXLAN tunnels | VxlanAddDelTunnelV3 |
| lcp.RPCService | LCP pairs | LcpItfPairAddDelV3, LcpItfPairGet |
| acl.RPCService | ACLs | AclAddReplace, AclInterfaceSetAclList |
| policer.RPCService | Policers | PolicerAddDel |
| sflow.RPCService | sFlow | SflowEnableDisable, SflowSamplingRateSet |

### Stats Client (separate from binary API)

Stats use shared memory, not the binary API socket. Separate connection:

| Stat type | Method | Data |
|-----------|--------|------|
| InterfaceStats | GetInterfaceStats | rx/tx packets/bytes, drops, errors per interface |
| NodeStats | GetNodeStats | clocks/packet, vectors/call per graph node |
| SystemStats | GetSystemStats | vector rate, input rate |

Stats socket default: `/run/ze-vpp/stats.sock`

## Performance Reference

| Metric | Value | Hardware | Source |
|--------|-------|----------|--------|
| IPv4/IPv6 forwarding | ~35 Mpps total | Xeon D1518 4C, 3 workers, 6x10G | IPng production |
| MPLS forwarding | 18-20 Mpps/thread | Same | IPng MPLS series |
| L2 cross-connect | >14.88 Mpps/thread | Same | IPng VLL benchmark |
| VXLAN (IPv4 underlay) | ~14 Mpps/thread | Same | IPng VLL benchmark |
| Clocks/packet (1 Mpps) | ~660 | Same | IPng monitoring |
| Route loading (via netlink) | ~175K routes/sec | Same | IPng LCP Part 5 |
| Route loading (binary API) | ~250K calls/sec | GoVPP estimated | Benchmark needed |
| sFlow overhead | 11 CPU cycles/packet | VPP 25.02 | IPng sFlow Part 2 |
| Power consumption | ~45W fully loaded | Supermicro SYS-5018D-FN8T | IPng hardware review |

### Efficiency Under Load

VPP gets more efficient as load increases due to instruction/data cache reuse in the
vector processing model. `vectors_per_call` metric shows this: 1.00 = idle (one packet
at a time), 256 = saturated (processing full vectors). Production typically 4-16.

## Hardware Reference

| Device | CPU | NICs | VPP Perf (64B) | Power | Price |
|--------|-----|------|----------------|-------|-------|
| Supermicro 5018D-FN8T | Xeon D1518 4C 2.2GHz | 2x10G + 6x1G + add-in | ~35 Mpps | ~45W | ~$800 |
| Netgate 6100 | Atom C-3558 4C 2.2GHz | 2x10G + 4x2.5G + 2x1G | 5 Mpps (1 worker) | 19W | $699 |
| GoWin R86S | Pentium N6005 4C 2GHz | OCP + 3x2.5G | 13.4 Mpps | 17-20W | ~$314 |
| Gowin 1U N305 | i3-N305 8C 3GHz | OCP 2x25G + 2x2.5G + 3x1G | 18.34 Mpps | 47.5W | - |

## What VPP Does NOT Provide

- No routing protocols (BGP, OSPF, IS-IS). Ze's job.
- No firewall (nftables/iptables bypassed). VPP ACLs are basic match/action.
- No hierarchical QoS. VPP policers are flat token buckets, not HTB/HFSC.
- No kernel features on fast path (traffic control, XDP, conntrack, eBPF).
- DPDK/RDMA NIC drivers only (not all hardware supported).
- Minimum 4 physical CPU cores, 8 GB RAM.

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| VPP v26.06 `sflow_plugin.so` attaches on the `device-input` feature arc before `ip4-inacl`/`ip6-inacl`, selects packets using an O(1) per-worker skip counter whose cost does not grow with flow count, and delivers sampled packet headers over Linux `psample` generic netlink multicast (`PSAMPLE_CMD_SAMPLE`), whereas `flowprobe` maintains a per-flow hash table. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/sflow/node.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/sflow/sflow_netlink.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/flowprobe/node.c | verified: `sflow/node.c`, `sflow/sflow.c`, `sflow/sflow_netlink.c`, and `flowprobe/node.c` read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` | 2026-12-18 |
| VPP v26.06 `src/plugins/sflow/sflow.api` defines `sflow_enable_disable` (per `hw_if_index`), global settings `sflow_sampling_rate_set`/`_get`, `sflow_header_bytes_set`/`_get`, `sflow_direction_set`/`_get`, `sflow_drop_monitoring_set`/`_get`, `sflow_polling_interval_set`/`_get`, and `sflow_interface_dump`/`_details`; `sflow_node_ingress_egress` populates `sample.input_if_index` from `vnet_get_sup_hw_interface`'s `hw_if_index` (falling back to `sw_if_index[VLIB_RX]`), and `send_packet_sample` emits `PSAMPLE_CMD_SAMPLE` carrying `PSAMPLE_ATTR_SAMPLE_GROUP`, `PSAMPLE_ATTR_IIFINDEX`, `PSAMPLE_ATTR_OIFINDEX`, `PSAMPLE_ATTR_ORIGSIZE`, `PSAMPLE_ATTR_GROUP_SEQ`, `PSAMPLE_ATTR_SAMPLE_RATE`, `PSAMPLE_ATTR_DATA`, and `PSAMPLE_ATTR_PROTO`. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/sflow/sflow.api, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/sflow/node.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/sflow/sflow.c | verified: `sflow.api` (lines 37-284), `node.c` (lines 103-127), and `sflow.c` (lines 308-350) read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` | 2026-12-18 |
| VPP v26.06 `linux-cp` punts locally destined IPv4/IPv6 control-plane packets (such as BGP TCP/179) to the paired Linux TAP interface without decrementing IPv4 TTL or IPv6 Hop-Limit, and injects locally originated replies onto the physical port without decrementing TTL/Hop-Limit. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/ | unverified: reading pinned VPP v26.06 `src/plugins/linux-cp/` punt/inject nodes and running Child 1's real-VPP `TestVPPBGPCoPPAndGTSMWiring` test (sending TTL=255 and TTL=254 BGP packets across `ze-vpp-deployment`) settles TTL/Hop-Limit preservation | 2026-12-18 |
| VPP v26.06 native `vnet/dev` devices are configured in `startup.conf` under `devices { dev pci/<addr> { driver <name> port <n> { ... } } }` or attached via `src/vnet/dev/dev.api` (`dev_attach`, `dev_detach`, `dev_create_port_if`, `dev_remove_port_if`); `dev-config` logs parse or attach errors without aborting VPP startup. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/dev/config.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/dev/dev.api | verified: `src/vnet/dev/config.c` (lines 225-295) and `src/vnet/dev/dev.api` read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` | 2026-12-18 |
| VPP v26.06 registers the OCTEON 10 native driver as `octeon` only when built with `VPP_PLATFORM_NAME=octeon10` (or `octeon9`) and Marvell's `octeon-roc` headers and static library (`libocteon-roc.a`); its `eth_pause_frame` device and port argument defaults to `false` (`is_pause_frame_enable = false`), and `oct_port_pause_flow_control_init()` runs only when explicitly enabled. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/drivers/octeon/CMakeLists.txt, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/drivers/octeon/init.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/drivers/octeon/port.c | verified: `CMakeLists.txt` (lines 4-20), `init.c` (lines 79-83, 113-117, 585-588), and `port.c` (lines 140, 148-150, 248-253) read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` | 2026-12-18 |
| On an Asterfusion ET2700-2P2S (Marvell OCTEON 10 CN103, 8 Neoverse N2 cores, 16-48 GB RAM), the real sustainable IMIX forwarding rate with a full BGP table (at least 1.2M IPv4 and 300k IPv6 routes), both one-way and bidirectional, is unknown until measured on a loan unit. | third_party/vpp-patches-v26.06/Dockerfile | unverified: full-table IMIX forwarding benchmark (unidirectional and bidirectional) on a real ET2700-2P2S loan unit settles the forwarding rate | 2026-12-18 |
| `vendor/go.fd.io/govpp/binapi/` carries the `bond` and `lacp` generated binary-API packages from `go.fd.io/govpp v0.13.0` (commit `d5d2eb17a2`), with CRCs matching VPP v26.06-release (`bond.api` v2.1.0 `0xa03f5330`, `lacp.api` v2.0.0 `0xe1609dab`). | vendor/go.fd.io/govpp/binapi, d5d2eb17a2 | verified: compared module CRCs against `/usr/share/vpp/api/{core/bond,plugins/lacp}.api.json` in `ze-vpp-deployment:latest` | 2026-12-21 |
| VPP v26.06 `src/vnet/bonding/bond.api` defines `bond_create2` (`id`, `use_custom_mac`, `mac_address`, `mode` in round-robin/active-backup/xor/broadcast/lacp, `lb` in L2/L34/L23/RR/BC/AB, `numa_only`, `gso`), `bond_delete`, `bond_add_member` (`sw_if_index`, `bond_sw_if_index`, `is_passive`, `is_long_timeout`), `bond_detach_member`, `sw_bond_interface_dump`, and `sw_member_interface_dump`, with no API fields for `min_links`, active-backup `primary`, `ad_actor_sys_prio`, `ad_select`, `fail_over_mac`, `miimon`, or `encap2+3`/`encap3+4`/`vlan+srcmac` hash policies; `src/plugins/lacp/lacp.api` (`lacp_plugin.so`) defines `sw_interface_lacp_dump`/`sw_interface_lacp_details` exposing actor/partner system priority, system ID, key, port priority, port number, and state bitmasks (and no LACPDU packet counters). | internal/plugins/iface/vpp/bond_deployment_integration_linux_test.go TestVPPBondLACPDeployment | verified: `TestVPPBondLACPDeployment` against `ze-vpp-deployment:latest` (`vpp v26.06-release`) PASS (3.73s) created `BondEthernet0` (`mode: lacp`, `load balance: l34`), added `host-veth0`/`host-veth1`, read back `ListInterfaces` bond metadata and LACP actor state with nil LACPDU counters, created LCP pair on `bond0` while refusing LCP on enslaved `host-veth0`, detached both members, and deleted `BondEthernet0` | 2026-12-21 |
| VPP v26.06 takes only the load balance values `L2`, `L34` and `L23` in `bond_create2`. It answers `Invalid argument (-73)` to `RR`, `BC` and `AB` in each mode. In the modes round-robin, active-backup and broadcast it ignores the hash it was given, and reads back the load balance of the mode. | internal/plugins/iface/vpp/bond.go mapVPPBondModeAndLB | verified: measured on `ze-vpp-deployment:latest` (`vpp v26.06-release`) with each mode and each value over the binary API, and read back with `show bond` | 2026-12-24 |
| VPP v26.06 keeps the multicast router advertisements that a port with a Linux Control Plane pair receives. It counts them (`ip6-icmp-input`, "router advertisements received"), and the Linux device of the port receives none. | internal/le/test/deployment/vppifacebgpproofs.go advertised | verified: measured on `ze-vpp-deployment:latest` (`vpp v26.06-release`) in the scenario `bgp-named-netns`: FRR sent 24, VPP counted 18, and `Icmp6InRouterAdvertisements` stayed 0 in the namespace of the Linux device | 2026-12-24 |
| VPP v26.06 delivers zero IPv6 Router Advertisements to either a parent port LCP tap (`port0`) or its VLAN 100 sub-interface LCP tap (`port0.100`), and Linux learns zero SLAAC addresses on either device even with `accept_ra=2`, `autoconf=1`, and `disable_ipv6=0` active on both, while a direct kernel veth and VLAN 100 in the same container learn SLAAC addresses on both from the same FRR sender. | internal/le/test/deployment/vppifacebgpslaac.go proveSLAACTap | verified: measured on `ze-vpp-deployment:latest` (`sha256:a0b1d0b9bf56ab1a5e54f2f20fb24aa65e390e90d60c93e98f2ad53a15bd3d57`, VPP v26.06) at commit `518d62a451` via `ZE_VPP_IFACE_SCENARIO=vpp-slaac-tap ./le test deployment vpp-iface` (PASS, 27s): Phase A (`all.forwarding=0`, `accept_ra=2`, `autoconf=1`, `disable_ipv6=0` verified before and after on `port0` and `port0.100`) recorded FRR `Icmp6OutRouterAdvertisements` 13->17, VPP `ip6-icmp-input` RA count 1->5, `tap2.100` rx 4->9, Linux `Icmp6InRouterAdvertisements` 0->0, and zero SLAAC addresses on `port0` and `port0.100`; Phase B in the same `l.ze` container recorded `Icmp6InRouterAdvertisements` 0->7, `ctl1` -> `2001:db8:a3:0:bcad:beff:fef2:70b6/64`, and `ctl1.100` -> `2001:db8:a4:0:bcad:beff:fef2:70b6/64` while `port0` and `port0.100` still held zero SLAAC addresses | 2026-12-27 |
| VPP v26.06 creates a VLAN sub-interface admin down, and drops what arrives for it until it is set up. The Linux device gets the admin state that the interface has when the pair is made. | internal/component/iface/config_apply.go applyConfigPass, internal/component/iface/instance_ports_test.go TestStartRaisesAVLANThatWasThere | verified: found on `ze-vpp-deployment:latest` (`vpp v26.06-release`) in the scenario `bgp-session`, where BGP came up over the port and not over its VLAN until Ze set the VLAN up (commit d698e5f00f) | 2026-12-24 |
| In VPP v26.06-release with `plugin default { disable }`, `linux_cp_plugin.so` requires `plugin tap_plugin.so { enable }` to create TAP LCP pairs; omitting `tap_plugin.so` fails `lcp_itf_pair_add_del` with `Feature disabled by configuration (-30)`. | internal/component/vpp/startupconf.go GenerateStartupConf, internal/plugins/iface/vpp/bond_deployment_integration_linux_test.go TestVPPBondLACPDeployment | verified: reproduced `-30` against `ze-vpp-deployment:latest` (`vpp v26.06-release`) without `tap_plugin.so` and verified `SetupLCPPair` succeeded once `tap_plugin.so` was enabled | 2026-12-21 |
| In VPP v26.06, with no `default netns` in the `linux-cp` section and an empty `netns` in `lcp_itf_pair_add_del`, `lcp_itf_pair_create` gives `tap_create_if` no host namespace, so the TAP is created in the network namespace of the VPP process. A non-empty default is opened as `/var/run/netns/<name>`. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp.c lcp_get_default_ns, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp.c lcp_set_default_ns, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface.c lcp_itf_pair_create, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/tap/tap.c tap_create_if | verified: measured on VPP v26.06 with `lcpprobe.sh`, for a VPP with no default; read `lcp_itf_pair_create`. A non-empty default was read, not measured | 2026-12-21 |
| In VPP v26.06, `lcp_itf_pair_create` replaces an empty `netns` with the `linux-cp` default namespace before it stores the pair, and `lcp_itf_pair_details` reports the stored name. A pair created with an empty `netns` therefore reads back with the name of the default when one is set, and with an empty name when none is. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface.c lcp_itf_pair_create, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface.c lcp_itf_pair_add, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_api.c send_lcp_itf_pair_details | verified: read from source at the pinned v26.06 commit; not run on a live VPP | 2026-12-21 |
| VPP v26.06 can change the `linux-cp` default namespace while it runs: the handler of the API message `lcp_default_ns_set` calls `lcp_set_default_ns`, which replaces the default and touches no existing pair. `lcp_itf_pair_create` reads the default at each creation, so the new value applies only to the pairs created after it. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_api.c vl_api_lcp_default_ns_set_t_handler, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp.c lcp_set_default_ns, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface.c lcp_itf_pair_create | verified: read from source at the pinned v26.06 commit; not run on a live VPP | 2026-12-21 |
| In VPP v26.06 the CLI command `lcp default netns <name>` calls `lcp_set_default_ns`, so it sets the `linux-cp` default namespace as the API message does. It can stand in a file of CLI commands that VPP runs when it starts: the file that `exec <file>` or `startup-config <file>` names in the `unix` section of `startup.conf`. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_cli.c lcp_default_netns_command_fn, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vlib/unix/main.c unix_config | verified: read from source at the pinned v26.06 commit; not run on a live VPP | 2026-12-21 |
| In VPP v26.06 the CLI command `show lcp [phy <interface>]` prints the `linux-cp` default namespace, or `<unset>` when there is none, and then the LCP pairs, or the one pair of the named interface. A pair stored with a namespace is printed with its name. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_cli.c lcp_itf_pair_show_cmd, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface.c lcp_itf_pair_show, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface.c format_lcp_itf_pair | verified: read from source at the pinned v26.06 commit; not run on a live VPP | 2026-12-21 |
| In VPP v26.06, `lcp_itf_pair_create` refuses an interface that already has an LCP pair with `VNET_API_ERROR_VALUE_EXIST`, and leaves the existing pair as it is. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface.c lcp_itf_pair_create | verified: read from source at the pinned v26.06 commit; not run on a live VPP | 2026-12-21 |
| In VPP v26.06, `lcp_itf_pair_get_v2` for one interface and the delete of `lcp_itf_pair_add_del` both answer `VNET_API_ERROR_INVALID_SW_IF_INDEX` when that interface has no LCP pair, and also when VPP has no such interface. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_api.c vl_api_lcp_itf_pair_get_v2_t_handler, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_api.c vl_api_lcp_itf_pair_add_del_t_handler, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface.c lcp_itf_pair_delete | verified: measured on VPP v26.06 with `lcpprobe.sh`, for the delete on an interface with no pair (-2); the rest was read, not measured | 2026-12-21 |
| In VPP v26.06, deleting an interface also deletes its LCP pair. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface.c lcp_itf_interface_add_del | verified: read from source at the pinned v26.06 commit; not run on a live VPP | 2026-12-21 |
| In VPP v26.06, the add of `lcp_itf_pair_add_del` for an index that no VPP interface has is refused with `VNET_API_ERROR_INVALID_SW_IF_INDEX`, and no TAP is created. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_api.c vl_api_lcp_itf_pair_add_del_t_handler, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface.c lcp_itf_pair_create, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vlibapi/api_helper_macros.h vnet_sw_if_index_is_api_valid | verified: read from source at the pinned v26.06 commit; not run on a live VPP | 2026-12-21 |
| In VPP v26.06, `lcp_itf_pair_create` does not check whether the TAP name is in use, and `tap_create_if` opens a multi-queue TAP when Linux offers one and never sets `IFF_TUN_EXCL`. Linux v6.18 `tun_set_iff` attaches such an open to an existing multi-queue TAP of that name, so the add can succeed and two VPP interfaces then share one TAP. When the device of that name is not a multi-queue TAP, `tun_set_iff` refuses and the add fails. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface.c lcp_itf_pair_create, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/tap/tap.c tap_create_if, https://github.com/torvalds/linux v6.18 drivers/net/tun.c tun_set_iff | verified: read from source at the pinned v26.06 commit and at Linux v6.18; not run on a live VPP | 2026-12-22 |
| In VPP v26.06 one LCP pair can be given a namespace of its own, which VPP uses in place of the `linux-cp` default: the `netns` field of `lcp_itf_pair_add_del` names it, and so does the CLI command `lcp create <interface> host-if <name> netns <namespace>`. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_api.c vl_api_lcp_itf_pair_add, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_cli.c lcp_itf_pair_create_command_fn, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface.c lcp_itf_pair_create | verified: read from source at the pinned v26.06 commit; not run on a live VPP | 2026-12-22 |
| VPP v26.06 can give the index of a deleted interface to an interface created later, because both come from one pool of free indexes. The `sw_interface_event` message that reports a deletion carries the index and no name. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/interface.c vnet_delete_sw_interface, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/interface.c vnet_create_sw_interface_no_callbacks, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/interface_api.c send_sw_interface_event | verified: read from source at the pinned v26.06 commit; not run on a live VPP | 2026-12-21 |
| In VPP v26.06 each pair that `show lcp` prints is one row, which holds the VPP interface, the VPP side of the TAP, the Linux name of the TAP, its Linux index and, for a pair stored with a namespace, `netns <name>`. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface.c format_lcp_itf_pair | verified: read from source at the pinned v26.06 commit; not run on a live VPP | 2026-12-21 |
| `ip netns pids <name>` of iproute2 v6.12.0 prints the id of each process whose `/proc/<pid>/ns/net` has the device and inode of the file that names the namespace, so a second name for the same namespace gives the same list. It prints an error when it cannot open that file. | https://github.com/iproute2/iproute2 v6.12.0 ip/ipnetns.c netns_pids | verified: read from source at v6.12.0; not run | 2026-12-21 |
| In VPP v26.06, `lcp_itf_pair_get` sends one `lcp_itf_pair_details` for each LCP pair, whoever created the pair, and then its reply. Each details message holds the name of the TAP and the namespace stored with the pair. When VPP must stop before the last pair, the reply carries `VNET_API_ERROR_EAGAIN` and the cursor from which the next request continues. After the last pair it carries no error and the cursor `~0`. With no pair at all VPP sends the reply alone, with no error, and does not set its cursor, so the end of the read shows in the absence of an error and not in the cursor. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_api.c vl_api_lcp_itf_pair_get_t_handler, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vlibapi/api_helper_macros.h REPLY_AND_DETAILS_MACRO_END | verified: read from source at the pinned v26.06 commit; not run on a live VPP | 2026-12-22 |
| In VPP v26.06, a request of `lcp_itf_pair_get` that continues from a cursor is answered with `VNET_API_ERROR_INVALID_VALUE` when the pair at the cursor and every pair after it were deleted, while other pairs remain. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_api.c vl_api_lcp_itf_pair_get_t_handler, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vlibapi/api_helper_macros.h REPLY_AND_DETAILS_MACRO_END | verified: read from source at the pinned v26.06 commit; not run on a live VPP | 2026-12-22 |
| In VPP v26.06 with `lcp-auto-subint` on, creating a VLAN sub-interface of an interface that has an LCP pair also creates a pair for the VLAN. Its Linux side is a VLAN device on the parent's TAP, named as that TAP followed by a dot and the sub-interface id. It goes in the namespace stored with the parent's pair or, when that pair is stored with none, in the `linux-cp` default of that moment. When that default was set after the parent's pair was made, Linux looks in it for the parent's TAP by an index of another namespace, so the VLAN device is not made, or is made on another device that has that index. VPP does this only when the VLAN is created, so a VLAN that exists before its parent has a pair stays without one, and VPP does not return a failure to the program that creates the VLAN. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface_sync.c lcp_itf_interface_add_del, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface.c lcp_itf_pair_create, https://github.com/torvalds/linux v6.18 net/8021q/vlan_netlink.c vlan_newlink | verified: read from source at the pinned v26.06 commit and at Linux v6.18; not run on a live VPP | 2026-12-22 |
| In VPP v26.06, deleting the LCP pair of an interface deletes its TAP, and Linux v6.18 then removes the VLAN devices on that TAP. VPP still lists the pairs of the interface's VLANs until each VLAN, or the interface itself, is deleted. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface.c lcp_itf_pair_delete_by_index, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface.c lcp_itf_interface_add_del, https://github.com/torvalds/linux v6.18 net/8021q/vlan.c vlan_device_event | verified: read from source at the pinned v26.06 commit and at Linux v6.18; not run on a live VPP | 2026-12-22 |
| In VPP v26.06 an LCP pair joins one VPP interface to one Linux device: a TAP, or for a VLAN sub-interface a VLAN device on the TAP of its parent. VPP passes to that device the IP and ARP packets of the interface that are for the host, and sends out of the interface what Linux transmits on the device. VPP creates a pair only when an API client or a CLI command asks for one, or for a new VLAN when `lcp-auto-subint` is on, so any other new interface, a bond included, has none. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface.c lcp_itf_pair_add, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_node.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_api.c vl_api_lcp_itf_pair_add, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_cli.c lcp_itf_pair_create_command_fn, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface_sync.c lcp_itf_interface_add_del | verified: read from source at the pinned v26.06 commit; not run on a live VPP | 2026-12-22 |
| In VPP v26.06, `lcp_itf_pair_create` gives the TAP the name in the request, not the name of the VPP interface, and never shortens it. It refuses a name of 16 characters or more, and a name with any character other than a letter, a digit, `-`, `_`, `%`, `@`, `:` or `.`, with `VNET_API_ERROR_INVALID_ARGUMENT`, and creates no pair. The name VPP builds for the pair of a VLAN passes the same check. The name field of `lcp_itf_pair_add_del` holds 15 characters. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface.c lcp_validate_if_name, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface.c lcp_itf_pair_create, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_api.c vl_api_lcp_itf_pair_add, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface_sync.c lcp_itf_interface_add_del | verified: measured on VPP v26.06 with `lcpprobe.sh`, for the requested name and the refusal of 16 characters (-73) over the command line; the rest was read, not measured | 2026-12-22 |
| In VPP v26.06 the add of an LCP pair fails, and no TAP is created, when VPP cannot open the namespace the pair is to go in, as when no namespace has that name. The pair of a VLAN fails in the same case. `lcp_set_default_ns` accepts a default namespace that cannot be opened, so only the creation of a pair shows the fault. The VPP process opens the namespace in the file system it sees: a name that starts with `/` is a path, `pid:<n>` is the namespace of process `<n>`, and any other name is `/var/run/netns/<name>`. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/tap/tap.c tap_create_if, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface.c lcp_itf_pair_create, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp.c lcp_set_default_ns, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vppinfra/linux/netns.c clib_netns_open | verified: measured on VPP v26.06 with `lcpprobe.sh`, for a port and a missing namespace (-12); the rest was read, not measured | 2026-12-22 |
| VPP v26.06 holds its interfaces, its LCP pairs and the `linux-cp` default namespace in the memory of its process, and saves none of them. A VPP that starts again has only what `startup.conf`, the command files it names, and later API and CLI requests create. The TAP of a pair is not persistent, so Linux v6.18 removes it when the VPP process ends. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface.c lcp_itf_pair_pool, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp.c lcp_set_default_ns, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/interface.c vnet_create_sw_interface_no_callbacks, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/tap/tap.c tap_create_if, https://github.com/torvalds/linux v6.18 drivers/net/tun.c __tun_detach | verified: read from source at the pinned v26.06 commit and at Linux v6.18; not run on a live VPP | 2026-12-22 |
| In VPP v26.06 each `create_loopback` request, and each `bond_create2` request with the id `~0`, makes a new interface. Neither message carries a name, so VPP cannot tell that a client asks a second time for an interface it already made. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/interface_api.c vl_api_create_loopback_t_handler, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ethernet/interface.c vnet_create_loopback_interface, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/bonding/cli.c bond_create_if | verified: read from source at the pinned v26.06 commit; not run on a live VPP | 2026-12-22 |
| In Linux v6.18 a new process stays in the network namespace of the thread that starts it, unless that thread asks for a new one, and a socket belongs to the namespace of the thread that creates it. TCP looks for the listener of a connection in the namespace of the device that received the packet, so a listener is not reached through a device in another namespace. | https://github.com/torvalds/linux v6.18 kernel/nsproxy.c copy_namespaces, https://github.com/torvalds/linux v6.18 net/socket.c sock_create, https://github.com/torvalds/linux v6.18 net/ipv4/tcp_ipv4.c tcp_v4_rcv, https://github.com/torvalds/linux v6.18 net/ipv6/tcp_ipv6.c tcp_v6_rcv | verified: read from source at Linux v6.18; not run | 2026-12-22 |
| In Linux v6.18 the device and inode of a namespace file, such as `/proc/<pid>/ns/net` or a bind mount of it under `/var/run/netns/`, identify the namespace: two such files with the same device and inode are the same namespace, whatever their names. | https://github.com/torvalds/linux v6.18 fs/nsfs.c ns_match | verified: read from source at Linux v6.18; not run | 2026-12-22 |
| `ip netns add <name>` of iproute2 v6.12.0 creates a new network namespace and mounts it at `/var/run/netns/<name>`. It fails when a file of that name exists there. | https://github.com/iproute2/iproute2 v6.12.0 ip/ipnetns.c netns_add | verified: read from source at v6.12.0; not run | 2026-12-22 |
| The systemd unit in VPP v26.06's own Debian and RPM packaging is `vpp.service`, and it starts `/usr/bin/vpp -c /etc/vpp/startup.conf`. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/pkg/debian/vpp.service, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b extras/rpm/vpp.service | verified: both unit files read at the pinned v26.06 commit; no package was installed | 2026-12-21 |
| VPP v26.06 `linux_nl_plugin.so` opens its netlink sockets in the `linux-cp` default namespace, or in the network namespace of the VPP process when no default is set. It opens the notification socket when the first LCP pair is added and applies the route changes announced from then on; it dumps the routes that already exist only when it resynchronizes after a socket error. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_nl.c lcp_nl_open_socket, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_nl.c lcp_nl_open_sync_socket, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_nl.c lcp_nl_pair_add_cb, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_nl.c nl_route_process | verified: read from source at the pinned v26.06 commit; not run on a live VPP | 2026-12-21 |
| VPP v26.06 `linux_nl_plugin.so` copies into the VPP FIB the Linux unicast routes whose next-hop interface maps to a VPP interface (the TAP of an LCP pair, or a VLAN or tunnel interface the plugin tracks), and the blackhole, unreachable and prohibit routes whatever their interface. It skips routes of protocol `kernel` and of the Linux `local` table. Routes of protocol `static` or lower take the FIB source `lcp-rt` at priority 0x10, and other protocols take `lcp-rt-dynamic` at 0x11. The lower priority value wins, so for the same prefix both hide a route from a source at 0x80, the priority of `FIB_SOURCE_API`. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_router.c lcp_router_route_add, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_router.c lcp_router_route_path_parse, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_router.c lcp_router_route_path_add_special, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_router.c lcp_router_init, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/fib/fib_source.h foreach_fib_source, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/fib/fib_source.c fib_source_cmp | verified: read from source at the pinned v26.06 commit; not run on a live VPP | 2026-12-21 |
| In VPP v26.06 the source of the best route for a prefix is the one with the lowest priority, and between two sources of one priority the one registered first. VPP's interface routes are at 0x03, SRv6 steering (`FIB_SOURCE_SR`) at 0x10, API clients at 0x80, the command line at 0x81 and DHCP at 0xb0. SRv6 steering is built in, and `linux-cp` registers `lcp-rt` (0x10) and `lcp-rt-dynamic` (0x11) when its plugin starts, so a source that an API client registers at 0x10 is behind SRv6 steering and `lcp-rt` and ahead of `lcp-rt-dynamic`. `fib_source_add` always makes a new source, and no API message changes the priority of one. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/fib/fib_source.h foreach_fib_source, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/fib/fib_source.c fib_source_reg_init, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/fib/fib_source.c fib_source_get_prio, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/fib/fib_api.c vl_api_fib_source_add_t_handler, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/srv6/sr_steering.c sr_steering_policy, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_router.c lcp_router_init | verified: measured on VPP v26.06 with `lcpprobe.sh`, for one API source at 0x10 against interface routes, SRv6 steering, `lcp-rt` and `lcp-rt-dynamic`; read `foreach_fib_source` and `fib_source_reg_init`. The places of the API clients, the command line and DHCP were read, not measured | 2026-12-24 |
| In VPP v26.06 with `lcp-sync` on, an address added to or removed from an interface that has an LCP pair is written to the Linux device inside the request, before VPP answers it. When Linux refuses the address, VPP logs a warning and answers success. `lcp_itf_pair_create` gives the Linux device the MAC address, the MTU and the link state of the VPP interface, and no address the interface already has. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface_sync.c lcp_itf_ip4_add_del_interface_addr, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface_sync.c lcp_itf_ip6_add_del_interface_addr, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface.c lcp_itf_pair_create | verified: measured on VPP v26.06 with `lcpprobe.sh`, for the addresses of a port and a VLAN and for a pair made after the address; read `lcp_itf_pair_create`. The MAC address, the MTU, the link state and an address Linux refuses were read, not measured | 2026-12-24 |
| In VPP v26.06 the CLI command `lcp lcp-sync on` copies the admin state, the MTU and every address of each paired interface to its Linux device, also when `lcp-sync` is on already. With `lcp-sync` on, a change of the admin state or of the MTU of a paired interface does the same for that interface and its sub-interfaces. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp.c lcp_set_sync, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface_sync.c lcp_itf_pair_sync_state_all, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface_sync.c lcp_itf_admin_state_change, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface_sync.c lcp_itf_mtu_change | verified: measured on VPP v26.06 with `lcpprobe.sh`, for the addresses, with `lcp-sync` on already; read `lcp_set_sync`. The admin state, the MTU and the second sentence were read, not measured | 2026-12-24 |
| In VPP v26.06, `lcp_itf_pair_create` refuses a TAP with `VNET_API_ERROR_INVALID_ARGUMENT` for an interface whose hardware class is not Ethernet, and accepts a TUN there. The request names the kind: `LCP_API_ITF_HOST_TAP` or `LCP_API_ITF_HOST_TUN`. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface.c lcp_itf_pair_create, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp.api lcp_itf_host_type | verified: measured on VPP v26.06 with `lcpprobe.sh`, on an IPIP tunnel, where the TUN carried TCP over IPv4 both ways, and with `lcpprobe2.sh` on GRE, WireGuard and IPIP over IPv6; read `lcp_itf_pair_create` | 2026-12-24 |
| In VPP v26.06 the pair of a VLAN needs the pair of its parent, and is refused with `VNET_API_ERROR_INVALID_SW_IF_INDEX` without it. When a Linux device of the requested name already exists in the namespace, `lcp_itf_pair_create` makes no VLAN device and takes the existing one as the Linux side, whatever that device is. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface.c lcp_itf_pair_create | verified: read from source at the pinned v26.06 commit; not run on a live VPP | 2026-12-24 |
| VPP v26.06 `linux-cp` asks `tap_create_if` for no checksum or segmentation offload on the TAP it makes, so VPP turns the offloads of the TAP off (`TUNSETOFFLOAD` 0), and Linux completes the TCP checksum before VPP reads the frame. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface.c lcp_itf_pair_create, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/tap/tap.c tap_create_if | verified: measured on VPP v26.06 with `lcpprobe.sh`: 658 IPv4 and 685 IPv6 TCP packets that left by a port, and 338 and 343 by a VLAN, all had a valid checksum; read `lcp_itf_pair_create` and `tap_create_if` for the reason | 2026-12-24 |
| In VPP v26.06 an ARP reply received on a paired interface is copied to the TAP, and VPP learns from it too. An IPv6 neighbor advertisement received there is first read by VPP, which learns the neighbor, and is then punted, and the pair sends punted packets of that interface to the TAP. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_node.c lcp_arp_phy_node, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ip6-nd/ip6_nd.c icmp6_neighbor_solicitation_or_advertisement, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ip6-nd/ip6_nd.c ip6_icmp_neighbor_advertisement_node, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface.c lcp_itf_pair_add | verified: read from source at the pinned v26.06 commit. `lcpprobe.sh` measured on VPP v26.06 that TCP works from Linux to a neighbor over a port and a VLAN in both families, and did not follow the ARP and neighbor packets themselves | 2026-12-24 |
| VPP v26.06 with `linux-cp` loaded punts the TCP and UDP packets for its own addresses whose port VPP does not serve, and the pair sends those of its interface to the Linux device. A packet Linux sends on a TAP leaves by the paired interface with the Ethernet header Linux wrote, and VPP makes no route lookup for it. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface.c lcp_interface_init, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface.c lcp_itf_pair_add, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_node.c lcp_xc_inline | verified: measured on VPP v26.06 with `lcpprobe.sh`, for TCP both ways over a port and a VLAN, IPv4 and IPv6, and over the port with a TTL or hop limit of 1; read `lcp_interface_init` and `lcp_xc_inline`. UDP and the absence of a route lookup were read, not measured | 2026-12-24 |
| In VPP v26.06 the node `linux-cp-punt-l3`, which carries a packet to a TUN past VPP's TTL decrement, is enabled on the arcs `ip4-punt` and `ip6-punt` only when the TUN's pair is the one pair in the `linux-cp` default namespace at that moment. With the pairs of a port, a VLAN and a loopback made before that of an IPIP tunnel, and no request that enables the node, TCP packets of TTL 1 for the router's IPv4 address on the tunnel still reach Linux. The API messages `feature_is_enabled` and `feature_enable_disable` read and set the node on an arc. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface.c lcp_itf_pair_add, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_node.c lcp_punt_l3_node, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/feature/feature.api feature_is_enabled | verified: the second sentence measured on VPP v26.06 with `lcpprobe.sh`, and it disproves the drop this row inferred before; the rest read in `lcp_itf_pair_add` and `lcp_punt_l3_node`. `lcpprobe2.sh` measured the same for GRE, for IPIP over IPv6, and for WireGuard with a route to the peer, in both families | 2026-12-24 |
| In VPP v26.06, MPLS on a paired interface enables MPLS on its TAP and, with `lcp-sync` on, writes the Linux setting `net/mpls/conf/<device>/input`. VPP does so when MPLS is enabled on the interface, and also when the pair is made on an interface that has MPLS already. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_mpls_sync.c lcp_mpls_sync_pair_add_cb | verified: read from source at the pinned v26.06 commit; not run on a live VPP | 2026-12-24 |
| In VPP v26.06 with `lcp-auto-subint` on, `linux_nl_plugin.so` answers the removal of a Linux VLAN device whose pair VPP still holds by deleting the pair and the VPP sub-interface. Linux removes the VLAN devices of a TAP with the TAP, so deleting the pair of a port before the pairs of its VLANs can delete the VLANs in VPP. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_router.c lcp_router_link_del | verified: read from source at the pinned v26.06 commit; not run on a live VPP | 2026-12-24 |
| VPP v26.06 refuses to set a sub-interface up while its parent is down. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/interface.c | verified: measured on VPP v26.06 with `fwprobe.sh`; read `vnet_sw_interface_set_flags_helper` | 2026-12-24 |
| With `lcp-sync` on, VPP v26.06 sets a VPP link up when the Linux TAP of its LCP pair is set up, and the TAP follows a VPP link that goes up. Making the pair of a link that is down does not set the link up, not for a moment, and leaves the TAP down. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_router.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface.c | verified: measured on VPP v26.06 with `fwprobe.sh`, ten pairs; read `lcp_router_link_add` and `lcp_itf_pair_create` | 2026-12-24 |
| VPP v26.06 sends `sw_interface_event` without the admin-up flag and with `deleted` false when an interface is created. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/interface_api.c | verified: measured on VPP v26.06 with `fwprobe.sh`, on a loopback; read `sw_interface_add_del_function` and `send_sw_interface_event` | 2026-12-24 |
| In `sw_interface_details` of VPP v26.06 the admin-up flag is that of the interface itself. The link-up flag is that of the hardware interface under it, for a sub-interface and the end of a pipe too. Setting the hardware interface admin down clears its link-up flag. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/interface_api.c send_sw_interface_details, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/interface_funcs.h vnet_get_sup_hw_interface, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/devices/pipe/pipe.c pipe_create_sub_interface, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/interface.c vnet_sw_interface_set_flags_helper | verified: read in the VPP v26.06 source by a research agent, not run | 2027-01-02 |
| In VPP v26.06 the node `vnet_interface_output_node` drops a packet for an interface whose link-up flag is not set. Tunnels that send through `tunnel-output` were not read, and their link-up flag follows admin up. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/interface_output.c vnet_interface_output_node | verified: read in the VPP v26.06 source by a research agent, not run | 2027-01-02 |
| In VPP v26.06 the link-up flag of a DPDK port is the state of its PHY, read when the port goes admin up and then every 3 seconds. That of a bond needs admin up and at least one active member. That of a loopback, a tunnel, a WireGuard interface, a pipe, an AF_PACKET port and a TAP follows admin up. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/dpdk/device/device.c dpdk_interface_admin_up_down, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/dpdk/device/init.c dpdk_update_link_state, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/dpdk/device/dpdk.h DPDK_LINK_POLL_INTERVAL, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/bonding/cli.c bond_hw_if_set_flags_cb, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/bonding/device.c bond_interface_admin_up_down, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ethernet/interface.c simulated_ethernet_admin_up_down, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/gre/interface.c gre_interface_admin_up_down, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipip/ipip.c ipip_interface_admin_up_down, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/vxlan/vxlan.c vxlan_interface_admin_up_down, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/wireguard/wireguard_if.c wg_if_admin_up_down, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_itf.c ipsec_itf_admin_up_down, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/pppoe/pppoe.c pppoe_interface_admin_up_down | verified: read in the VPP v26.06 source by a research agent, not run. `link-state-poll-interval` in the startup configuration changes the 3 seconds | 2027-01-02 |
| When only the link of a port changes, VPP v26.06 sends `sw_interface_event` for the index of the port, and for no sub-interface or pipe end over it. The flags of the event say what changed, and not what the state is: 0 when the link is lost, and link-up without admin-up when it is back. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/interface_api.c link_up_down_function, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/interface_api.c send_sw_interface_event, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/interface.c vnet_hw_interface_set_flags_helper | verified: read in the VPP v26.06 source by a research agent, not run. That sub-interfaces get none follows from these functions: none of them walks the sub-interfaces | 2027-01-02 |
| VPP v26.06 joins the changes of one interface that fall in one batch into one event, so a link that goes up and down at once can give an event that reads as up. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/interface_api.c link_state_process | verified: read in the VPP v26.06 source by a research agent, not run | 2027-01-02 |
| In VPP v26.06 the event for a sub-interface that goes admin up, and the one for the first admin-up of an AF_PACKET port or a TAP, carries admin-up without link-up. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/interface_api.c admin_up_down_function, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/interface.c vnet_sw_interface_set_flags_helper, internal/plugins/iface/vpp/link_carrier_deployment_integration_linux_test.go TestVPPLinkFollowsTheCableDeployment | verified: observed live on VPP v26.06 (`vpp v26.06-release`) via `TestVPPLinkFollowsTheCableDeployment` on Rex Claude: `host-veth0` first admin-up sent `SwInterfaceEvent` `Flags=IF_STATUS_API_FLAG_ADMIN_UP` (`0x1`, `link_up=false`); `bond0.100` creation sent `Flags=0x0` and admin-up sent `Flags=IF_STATUS_API_FLAG_ADMIN_UP` (`0x1`, `link_up=false`) | 2027-01-02 |
| A static bond of VPP v26.06 whose members are all set admin down keeps its admin-up flag and loses its link-up flag. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/bonding/node.c bond_sw_interface_up_down, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/bonding/cli.c bond_disable_collecting_distributing, internal/plugins/iface/vpp/link_carrier_deployment_integration_linux_test.go TestVPPLinkFollowsTheCableDeployment | verified: observed live on VPP v26.06 (`vpp v26.06-release`) via `TestVPPLinkFollowsTheCableDeployment` on Rex Claude: setting `host-veth0` and `host-veth1` down left `bond0` (`BondEthernet0`) and `bond0.100` `AdminStateUp` and `State=down` with `SwInterfaceEvent` `Flags=0x0` on `BondEthernet0` (`sw_if_index=3`), and setting `host-veth0` up emitted `Flags=0x2` (`IF_STATUS_API_FLAG_LINK_UP`) and restored `State=up` on both | 2027-01-02 |
| Turning an already-up VPP interface admin up a second time produces no `sw_interface_event`. | internal/plugins/iface/vpp/link_carrier_deployment_integration_linux_test.go TestVPPLinkFollowsTheCableDeployment | verified: observed live on VPP v26.06 (`vpp v26.06-release`) via `TestVPPLinkFollowsTheCableDeployment` on Rex Claude: calling `SetAdminUp("bond0")` while `bond0` was already up emitted no `SwInterfaceEvent` within 300ms | 2027-01-02 |
| VPP v26.06 sets a new PPPoE session interface up when it creates it, and the PPPoE decapsulation code does not name the admin state. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/pppoe/pppoe.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/pppoe/pppoe_decap.c | verified: read session creation, searched the decapsulation code for `admin`; not measured | 2026-12-24 |
| VPP v26.06 binds an ACL to an interface that is down, and the ACL filters from the first packet after the interface goes up. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/acl/acl.c | verified: measured on VPP v26.06 with `fwprobe.sh`: 1107 permitted and 0 denied packets; read `acl_interface_set_inout_acl_list` | 2026-12-24 |
| VPP v26.06 passes the packets that arrive through an IPIP tunnel whose interface is down. An input ACL that denies everything stops them. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipip/node.c | verified: measured on VPP v26.06 with `fwprobe.sh`: 776 packets without the ACL, 0 with it; searched `ipip/node.c` for `admin`, no match. GRE and WireGuard not measured | 2026-12-24 |
| VPP v26.06 `linux_nl_plugin.so` opens VPP to local multicast. When Linux announces the first address of a family on the device of a paired interface, it makes the VPP interface accept `224.0.0.0/24`, or `ff00::/8` for IPv6, and it takes that away with the last address. It also gives those groups a local path in each VPP table that it handles a Linux route of. `linux-cp` alone does neither. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_router.c lcp_router_link_addr_add_del, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_router.c lcp_router_ip4_mroutes_add_del, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_router.c lcp_router_ip6_mroutes_add_del, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_router.c lcp_router_table_add_or_lock | verified: read from source at the pinned v26.06 commit; not run on a live VPP | 2026-12-24 |
| The VPP v26.06 API request `lcp_default_ns_get` answers the `linux-cp` default namespace at that moment, before any pair exists too. The name is empty when VPP has none. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_api.c vl_api_lcp_default_ns_get_t_handler, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp.c lcp_get_default_ns | verified: measured on VPP v26.06 with `lcpprobe2.sh`, with no default and with one that no pair used yet; read both functions | 2026-12-24 |
| In Linux v6.11 and later, the ioctl `PIDFD_GET_NET_NAMESPACE` on a pidfd answers a descriptor of the network namespace the process runs in. The caller needs the right to read that process (`ptrace_may_access`), and a process that is gone gives an error. | https://github.com/torvalds/linux v6.11 fs/pidfs.c pidfd_ioctl | verified: read from source at Linux v6.11, and measured with `lcpprobe2.sh`: the namespace of the process behind VPP's API socket, and of a peer in the caller's own namespace | 2026-12-24 |
| In VPP v26.06 the connected prefix of a WireGuard interface reaches no peer. The interface is not point-to-point, so `linux-cp` sends what Linux writes to its TUN through a route lookup, as forwarded traffic is. The connected prefix is a glean route, with no next hop. WireGuard ties an adjacency to a peer only when a neighbor adjacency exists for a next hop that the peer's `allowed-ips` cover, and it takes the first such peer, not the one with the longest prefix. The API request that adds a peer adds no route. A route to the peer's address with that address as the next hop on the interface makes the adjacency. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_node.c lcp_xc_l3_inline, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ip/ip4_forward.c ip4_add_interface_prefix_routes, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/wireguard/wireguard_if.c wg_if_update_adj, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/wireguard/wireguard_peer.c wg_peer_if_adj_change, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/wireguard/wireguard_peer.c wg_peer_fill | verified: measured on VPP v26.06 with `lcpprobe2.sh`: TCP between Linux and the peer fails both ways in both families with the connected prefix, and works with a route to the peer's address. It also works with a route for the half of the connected prefix that holds the peer, `10.91.5.2/31` of a /30 and `2001:db8:a5::/65` of a /64, with the peer's address as the next hop and `allowed-ips` of `0.0.0.0/0` and `::/0`. The routes were added on the command line; read the functions named for the reason. Forwarded traffic, the other half of the prefix, and a next hop that is not the peer's address were not measured | 2026-12-24 |
| A WireGuard interface that VPP v26.06 made with no source address sends its handshakes from `0.0.0.0`, and none completes. A handshake that the peer starts does not complete either, also when the VPP peer has no endpoint. With an address of the router as `src_ip` in `wireguard_interface_create` it completes in both cases. | internal/plugins/iface/vpp/wireguard.go ensureWireguardInterfaceLocked | verified: measured on VPP v26.06 against a Linux WireGuard device that starts the handshake, with the source `0.0.0.0` and with an address of the router, each with and without an endpoint on the VPP peer: no handshake with `0.0.0.0`, and a handshake and ping with the address | 2026-12-24 |
| VPP v26.06 drops every packet it takes out of a VXLAN tunnel that `vxlan_add_del_tunnel_v3` made with `decap_next_index` 0, and it sends into that tunnel all the same. With the value that stands for "unset", 0xffffffff, a packet goes to `l2-input`, which serves a bridge or a cross-connect and not an address on the tunnel. With the number of `ethernet-input`, all three work. `add_node_next` answers that number for the node `vxlan4-input` or `vxlan6-input`, and the same one each time. | internal/plugins/iface/vpp/vxlan.go vxlanDecapNext | verified: measured on VPP v26.06 against a Linux VXLAN device: ping to an address of the tunnel with each of the three values, over IPv4 and IPv6 for `ethernet-input`, and through a cross-connect and a bridge for `ethernet-input` | 2026-12-24 |
| In VPP v26.06, `ethernet-input` (`eth_input_tag_lookup`) demultiplexes 802.1Q and 802.1ad VLAN frames without consulting `ETHERNET_INTERFACE_FLAG_ACCEPT_ALL` (promiscuous mode); new VLAN sub-interfaces start admin down and drop frames with `ETHERNET_ERROR_DOWN` until set up. `sw_interface_set_promisc` calls `ethernet_set_flags`, which clears `ETHERNET_INTERFACE_FLAG_STATUS_L3` and calls `ei->cb.flag_change`; AF_PACKET, loopback, and bond parents leave `cb.flag_change` NULL so `sw_interface_set_promisc` fails with `-1` (`~0`) on them. For DPDK SR-IOV VF drivers with `.program_vlans = 1`, `dpdk_subif_add_del_function` programs `rte_eth_dev_vlan_filter` automatically on VLAN sub-interface create and delete, and DPDK physical PFs do not enable `RTE_ETH_RX_OFFLOAD_VLAN_FILTER`. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ethernet/node.c eth_input_tag_lookup, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ethernet/interface.c ethernet_set_flags, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/af_packet/, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/bonding/, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/dpdk/device/driver.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/dpdk/device/device.c dpdk_subif_add_del_function, d698e5f00f, internal/le/test/deployment/vppifacebgpproofs.go proveSession | verified: read pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` (`ethernet/node.c`, `ethernet/interface.c`, `af_packet`, `bonding`, `dpdk` `driver.c`/`device.c`); live VLAN forwarding without promiscuous mode proven on `ze-vpp-deployment:latest` (`vpp v26.06-release`) by `bgp-session` once Ze sets the VLAN sub-interface admin up (commit `d698e5f00f`) | 2026-12-25 |
| In VPP v26.06, deleting an interface without first turning off MPLS input and receive IPv4 uRPF leaves the per-`sw_if_index` MPLS enable count and uRPF mode populated in VPP's tables while VPP tears down the interface's feature-arc nodes (`mpls-not-enabled`, `ip4-not-enabled`); a later interface allocated that reused `sw_if_index` then appears enabled in `mpls_interface_dump` and `urpf_interface_dump`, so `ReplaceMPLSInput` and `ReplaceIPv4RPF` skip programming it until `clearNewInputFeaturesLocked` scrubs it. Sending `sw_interface_set_mpls_enable(enable=false)` on a `sw_if_index` whose enable count is already zero returns `retval: -3` (`VNET_API_ERROR_NO_SUCH_FIB`) when MPLS table 0 does not exist, and with MPLS table 0 present returns `retval: 0` while underflowing the per-index enable count so `mpls_interface_dump` reports the clean interface as enabled; scrubbing must therefore query `mpls_interface_dump` first and disable only indices reported enabled. | internal/plugins/iface/vpp/delete.go clearNewInputFeaturesLocked, internal/plugins/iface/vpp/delete.go releaseInputFeatures, internal/plugins/iface/vpp/mplsinput.go ReplaceMPLSInput, internal/plugins/iface/vpp/rpf.go ReplaceIPv4RPF, internal/le/test/deployment/vppifacedelete.go proveInterfaceDelete, plan/journal/identifier-reused-after-its-owner-is-gone.md | verified: measured live on `ze-vpp-deployment:latest` (`vpp v26.06-release`) via `vat2` + `vppctl`: after enabling MPLS and `URPF_API_MODE_STRICT` on `loop0` (`sw_if_index 1`), externally deleting `loop0`, and recreating a loopback reusing `sw_if_index 1`, `show interface features loop0` reported `mpls-not-enabled` and `ip4-not-enabled` while `mpls_interface_dump` still returned `sw_if_index 1` and `urpf_interface_dump` still returned `URPF_API_MODE_STRICT`, and scrubbing with `sw_interface_set_mpls_enable(enable=false)` and `urpf_update(URPF_API_MODE_OFF)` cleared both (`retval: 0`); on clean `loop1` (`sw_if_index 2`, count 0), `sw_interface_set_mpls_enable(enable=false)` returned `retval: -3` without MPLS table 0 and `retval: 0` with MPLS table 0 while causing `sw_if_index 2` to appear in `mpls_interface_dump` | 2026-12-26 |
| In VPP v26.06, `ethernet_vlan_header_get_priority_net_order` returns `bytes[0] >> 4` — the 4-bit `(PCP << 1) \| DEI` value (`0..15`) rather than 3-bit PCP alone — and `ethernet_vlan_header_set_priority_net_order` writes `(qos0 & 0xf) << 4` back into the 802.1Q TCI; VLAN QoS egress map rows therefore key and emit `(PCP << 1) \| DEI`. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ethernet/packet.h, internal/plugins/iface/vpp/qos_vlan.go installVLANQoSMark, internal/le/test/deployment/vppifaceqos.go proveVLANQoSReload | verified: read `src/vnet/ethernet/packet.h` (lines 109-124) at pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`, and observed on live VPP v26.06 in `vlan-qos-reload` that writing `row.Outputs[5] = 3` left slot `10` (`5<<1`) at `0` and emitted wire tag `8100 00c9` (`PCP=0`) | 2026-12-26 |
| In VPP v26.06 with `lcp-auto-subint` on and `linux_nl_plugin.so` loaded, `lcp_itf_pair_delete_by_index` removes a VLAN pair from VPP's pair table before calling `lcp_netlink_del_link` (`rtnl_link_delete`) on the Linux VLAN device. Deleting an administratively up Linux VLAN emits `RTM_NEWLINK` (down) before `RTM_DELLINK`; because `linux-nl` batches notifications (`NL_BATCH_DELAY_MS_DEF` = 50 ms), when `DeleteSubif` removes the VPP sub-interface before `nl-route-process` drains `RTM_NEWLINK`, `lcp_router_link_add` finds no pair for the vif, sees a VLAN on the still-paired parent, and calls `vnet_create_sub_interface`, which triggers `lcp_interface_sync` to recreate the VPP sub-interface, host sub-TAP, and a new Linux VLAN device. Bringing the Linux VLAN down while its pair still exists and waiting for `linux-nl` to clear `ADMIN_UP` on the VPP sub-interface lets `linux-nl` consume `RTM_NEWLINK` before pair deletion, so `rtnl_link_delete` emits only `RTM_DELLINK`. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface.c lcp_itf_pair_delete_by_index, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_router.c lcp_router_link_add, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_interface_sync.c lcp_itf_interface_add_del, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_nl.c, internal/plugins/iface/vpp/host_side.go quiesceVLANPairHost | verified: read all four files at pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`, and observed live in `interface-delete` (`vpp v26.06-release`) where `pair_del` of `loop0.200` (`vif:13`) was followed 15 ms later by `failed create vlan: gone0.200 on tap4096` and a resurrected down `loop0.200` paired with a new Linux `gone0.200` (`vif:15`) | 2026-12-26 |
| In VPP v26.06, `stat_directory_type_t` defines `STAT_DIR_TYPE_GAUGE` as enum value `9`, sharing the scalar `uint64_t value` union slot with `STAT_DIR_TYPE_SCALAR_INDEX` (`1`). VPP registers `/buffer-pools/%v/{cached,used,available}`, `/sys/vector_rate`, and `/sys/num_worker_threads` (`n_vlib_mains - 1`) via `vlib_stats_add_gauge`. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vlib/stats/shared.h stat_directory_type_t, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vlib/buffer.c vlib_buffer_main_init, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vlib/stats/init.c vlib_stats_init, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vlib/threads.c vlib_thread_init, internal/le/test/deployment/vppevidencetelemetry.go runTelemetryStatGroups | verified: read from source at pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` and proven live on `ze-vpp-deployment:latest` (`vpp v26.06-release`) by `./le test deployment vpp scenario telemetry-stat-groups` (`cd01cfa3b5`), which exported non-zero gauge buffer pools, main+stat-segment heaps, and system rate | 2026-12-26 |
| In VPP v26.06, every per-node error counter `/err/%v/%U` is registered as a statseg symlink (`STAT_DIR_TYPE_SYMLINK = 6`) via `vlib_stats_add_symlink(em->stats_err_entry_index, n->error_heap_index + i, ...)` pointing into the shared error counter vector. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vlib/error.c vlib_register_errors, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vlib/stats/shared.h stat_directory_type_t, internal/le/test/deployment/vppevidencetelemetry.go runTelemetryStatGroups | verified: read from source at pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` and proven live on `ze-vpp-deployment:latest` (`vpp v26.06-release`) by `./le test deployment vpp scenario telemetry-stat-groups` (`cd01cfa3b5`), where Poll 2+ updated `null-node`/`blackholed packets` from 0 to 10 after injecting 10 frames on `pg0` | 2026-12-26 |
| In VPP v26.06, `/sys/vector_rate_per_worker` is a `STAT_DIR_TYPE_COUNTER_VECTOR_SIMPLE` (`2`) validated at `vlib_stats_validate(d->entry_index, 0, n_threads - 1)` — a `[1][n_threads]` layout where `counters[0][i]` holds thread `i` (`0` = main thread, `1..n_threads-1` = worker threads). | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vlib/stats/init.c vector_rate_collector_fn, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vlib/stats/init.c vlib_stats_init, internal/le/test/deployment/vppevidencetelemetry.go runTelemetryStatGroups | verified: read from source at pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` and proven live on `ze-vpp-deployment:latest` (`vpp v26.06-release`) by `./le test deployment vpp scenario telemetry-stat-groups` (`cd01cfa3b5`), which exported `ze_vpp_worker_vector_rate` for both `worker="0"` and `worker="1"` after hot-reload | 2026-12-26 |
| In VPP v26.06, `statseg_config` accepts `per-node-counters on` (`sm->node_counters_enabled = 1`) and `per-node-counters off` (`0`), defaulting to `0` (off). `stat_segment_collector_process` creates `/sys/node/names` and `/sys/node/{clocks,vectors,calls,suspends}` only when `sm->node_counters_enabled != 0`; when off, `/sys/node/` holds zero entries so `GetNodeStats` succeeds with an empty `Nodes` slice. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vlib/stats/init.c statseg_config, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vlib/stats/collector.c stat_segment_collector_process, internal/le/test/deployment/vppevidencetelemetry.go runTelemetryStatGroups | verified: read from source at pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` and proven live on `ze-vpp-deployment:latest` (`vpp v26.06-release`) by `./le test deployment vpp scenario telemetry-stat-groups` (`cd01cfa3b5`): off reported `nodes` state `empty` with `ze_vpp_stats_up=1`; enabling `per-node-counters true` restarted VPP (pid 122 -> 353), wrote `per-node-counters on`, populated non-zero `ze_vpp_node_{calls,vectors,clocks}`, and reported `nodes` state `ok` | 2026-12-26 |
| In VPP v26.06, `create_loopback` and `create_loopback_instance` (`vnet_create_loopback_interface`) assign `de:ad:00:00:00:<instance & 0xff>` whenever `mac_address` is all-zero, and copy any non-zero `mac_address` verbatim without checking unicast or locally-administered bits. A loopback attached to a bridge domain as a BVI (`set_int_l2_mode`) installs its MAC into the L2FIB with `L2FIB_ENTRY_RESULT_FLAG_BVI \| L2FIB_ENTRY_RESULT_FLAG_STATIC`, so frames arriving on another bridge port with that same source MAC drop with `L2LEARN_ERROR_MAC_MOVE_VIOLATE` (`l2learn_process`). | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ethernet/interface.c vnet_create_loopback_interface, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/interface_api.c vl_api_create_loopback_t_handler, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/l2/l2_input.c set_int_l2_mode, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/l2/l2_learn.c l2learn_process, internal/le/test/deployment/vppifacelcp.go proveLCPPair | verified: read from source at pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`; non-zero `mac_address` retention on `create_loopback` (and propagation to the LCP TAP) proven live on `ze-vpp-deployment:latest` (`vpp v26.06-release`) by `ZE_VPP_IFACE_SCENARIO=lcp-pair ./le test deployment vpp-iface` (`22534579f9`); BVI L2FIB drop read from source, not measured live | 2026-12-26 |
| In VPP v26.06, `sw_interface_set_mac_address` (`vl_api_sw_interface_set_mac_address_t_handler`) validates `sw_if_index` via `VALIDATE_SW_IF_INDEX` (returning `VNET_API_ERROR_INVALID_SW_IF_INDEX` for an unknown index), then calls `vnet_hw_interface_change_mac_address`, mapping any error (such as an interface without `hw_address` or a driver refusing the change) to `VNET_API_ERROR_UNIMPLEMENTED`. For loopbacks (`simulated_ethernet_mac_change` and `ethernet_mac_change`), it updates L2FIB and copies the 6-byte `mac_address` verbatim without checking unicast or locally-administered bits. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/interface_api.c vl_api_sw_interface_set_mac_address_t_handler, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/interface.c vnet_hw_interface_change_mac_address_helper, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ethernet/interface.c simulated_ethernet_mac_change ethernet_mac_change, internal/plugins/iface/vpp/mac_deployment_integration_linux_test.go TestVPPMACChangeCapabilityDeployment | verified: read from source at pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` and proven live on `ze-vpp-deployment:latest` (`vpp v26.06-release`) by `TestVPPMACChangeCapabilityDeployment` at commit `33a3429089` (PASS, 5.78s): loopback `dum0` accepted and read back `02:aa:bb:cc:dd:ee`, while zero-`L2Address` interfaces `local0` (`InterfaceDevType="local"`) and `ipip0` (`InterfaceDevType="IPIP tunnel device"`) returned `VPPApiError: Unimplemented (-9)` | 2026-12-27 |
| VPP v26.06 includes core IPv6 Duplicate Address Detection (`src/vnet/ip6-nd/ip6_dad.api` v1.0.0, `ip6_dad.c`, `ip6_dad_api.c`), disabled by default (`dad_enabled = false`, RFC 4862 defaults `dad_transmits_default = 1`, `dad_retransmit_delay_default = 1.0`). Enabling DAD via `ip6_dad_enable_disable` runs DAD on every added non-loopback, non-multicast IPv6 interface address and link-local change through the `ip6_dad_delegate_vft` link delegate; `want_ip6_dad_events` subscribes to `ip6_dad_event` notifications carrying `IP6_DAD_STATE_TENTATIVE`, `IP6_DAD_STATE_PREFERRED`, and `IP6_DAD_STATE_DUPLICATE`. On conflict, `handle_dad_conflict` emits `IP6_DAD_STATE_DUPLICATE` and leaves the duplicate IPv6 address configured on the interface, so the control plane must remove it. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ip6-nd/ip6_dad.api, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ip6-nd/ip6_dad.h, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ip6-nd/ip6_dad.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ip6-nd/ip6_dad_api.c, internal/plugins/iface/vpp/dad_deployment_integration_linux_test.go TestVPPDHCPv6DADDeployment | verified: read `ip6_dad.api`, `ip6_dad.h`, `ip6_dad.c`, and `ip6_dad_api.c` from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` and proven live on `ze-vpp-deployment:latest` (`vpp v26.06-release`) by `TestVPPDHCPv6DADDeployment` at commit `458c4b9cd1` (PASS, 61.4s): all 7 `ip6_dad` CRCs accepted, pre-monitor `DADReported==false`, unique IPv6 `Tentative->preferred` + idempotent renewal, and peer NA conflict removed from VPP with `EventAddrRemoved` | 2026-12-27 |
| VPP v26.06 `ip_address_details` carries only `sw_if_index` and `prefix` with no address lifetime or DAD flags. `ip6_add_del_interface_address` (`src/vnet/ip/ip6_forward.c`) returns `VNET_API_ERROR_DUPLICATE_IF_ADDRESS` (`-127`) when adding an IPv6 address already present on the interface, `VNET_API_ERROR_ADDRESS_NOT_FOUND_FOR_INTERFACE` (`-60`) when deleting an absent address, and `VNET_API_ERROR_ADDRESS_NOT_DELETABLE` when deleting the interface's link-local address. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ip/ip6_forward.c ip6_add_del_interface_address, vendor/go.fd.io/govpp/binapi/ip/ip.ba.go IPAddressDetails | verified: read `ip6_forward.c` at pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` and vendored `ip.ba.go` | 2026-12-27 |
| In VPP v26.06 `icmp6_neighbor_solicitation_or_advertisement` (`src/vnet/ip6-nd/ip6_nd.c`), any received Neighbor Advertisement invokes `ip6_dad_na_received_dp` for its target address to fail an in-progress tentative DAD entry, and a received Neighbor Solicitation with a non-unspecified source address does the same; a Neighbor Solicitation with unspecified source (`::`) does not invoke `ip6_dad_na_received_dp`. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ip6-nd/ip6_nd.c icmp6_neighbor_solicitation_or_advertisement | verified: read `src/vnet/ip6-nd/ip6_nd.c` from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` | 2026-12-27 |
| VPP v26.06 ships `vrrp_plugin.so` implementing VRRPv3 (`src/plugins/vrrp/vrrp.api` v1.1.1, `VersionCrc = 0x674aea12`, already generated in pinned `go.fd.io/govpp v0.13.0` as `go.fd.io/govpp/binapi/vrrp`, `// source: plugins/vrrp.api.json`). It exposes `vrrp_vr_add_del`, `vrrp_vr_start_stop`, `vrrp_vr_update`, `vrrp_vr_del`, `vrrp_vr_track_if_add_del`, `vrrp_vr_dump` (`vrrp_vr_details` carrying `config`, `runtime.{state,master_adv_int,skew,master_down_int,mac,tracking}`, and `addrs`), `vrrp_vr_track_if_dump`, and `want_vrrp_vr_events` (`vrrp_vr_event`), with `vrrp_vr_flags` (`PREEMPT`, `ACCEPT`, `UNICAST`, `IPV6`), `interval` in centiseconds, and `vrrp_vr_state` (`INIT=0`, `BACKUP=1`, `MASTER=2`, `INTF_DOWN=3`). It has no VRRPv2 mode, no preemption hold-down timer (`preempt-delay-seconds`), and no per-VR advertisement counter RPC. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/vrrp/vrrp.api, https://github.com/FDio/govpp v0.13.0 binapi/vrrp/vrrp.ba.go, internal/plugins/vrrp/vpp/vrrp_deployment_integration_linux_test.go TestVPPVRRPDeployment | verified: read pinned `go.fd.io/govpp@v0.13.0/binapi/vrrp/{vrrp.ba.go,vrrp_rpc.ba.go}` and proven live on `ze-vpp-deployment:latest` (`vpp v26.06-release`) by `TestVPPVRRPDeployment` at commit `8619b2ef89` (PASS, 7.54s): all 11 `binapi/vrrp` message CRCs matched, IPv4/IPv6 `VrrpVrEvent` reached `MASTER`, `Snapshots()`/`Statistics()` read back live timers, tracked interface decrement moved `150 -> 110 -> 150`, in-place priority update reached `180`, and `Stop()` left zero leaked VRs | 2026-12-27 |
| In VPP's `vrrp_plugin.so` (`src/plugins/vrrp/vrrp_packet.c`, `vrrp_adv_csum`), VRRPv3 checksum computation includes the IPv4 or IPv6 pseudo-header (RFC 5798 Section 5.2.8) for both families rather than RFC 9568 Section 5.2.8's IPv4 message-only checksum; IPv4 VRRPv3 on VPP therefore matches `checksum rfc5798-compatible` only. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/vrrp/vrrp_packet.c vrrp_adv_csum vrrp_adv_l3_build, internal/plugins/vrrp/vpp/vrrp_deployment_integration_linux_test.go TestVPPVRRPDeployment | verified: read `vrrp_adv_csum` and `vrrp_adv_l3_build` from FDio/vpp `src/plugins/vrrp/vrrp_packet.c` and proven live on `ze-vpp-deployment:latest` (`vpp v26.06-release`) by `TestVPPVRRPDeployment` at commit `8619b2ef89` (PASS, 7.54s): captured live wire IPv4 proto 112 advertisement from `peer0` (`00:00:5e:00:01:2a`, TTL 255, `192.0.2.2 -> 224.0.0.18`) passed `packet.ChecksumRFC5798Compatible` and failed `packet.ChecksumRFC9568` with `ErrChecksum` | 2026-12-27 |
| In VPP v26.06 `vrrp_plugin.so` (`src/plugins/vrrp/vrrp.c`, `vrrp_intf_is_up` and `vrrp_intf_ip_up`), a tracked interface configured via `vrrp_vr_track_if_add_del` counts as up only when `admin_up && link_up && ip_up` all hold (`vrrp_intf_ip_up` checks `ip_interface_get_first_ip` for IPv4 or `ip6_link_is_enabled` for IPv6); an admin-up tracked interface with no IP address of the VR's family applies its priority decrement immediately. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/vrrp/vrrp.c vrrp_intf_is_up, internal/plugins/vrrp/vpp/vrrp_deployment_integration_linux_test.go TestVPPVRRPDeployment | verified: read `src/plugins/vrrp/vrrp.c` (lines 1145-1203) at commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` and measured live on `ze-vpp-deployment:latest` (`vpp v26.06-release`) in `TestVPPVRRPDeployment`: an unaddressed `loop0` stayed decremented (`150 -> 110`) at `df48c7e8d1`, and adding `198.51.100.1/32` to `loop0` at `8619b2ef89` restored `150 -> 110 -> 150` across `loop0` down/up (PASS, 7.54s) | 2026-12-27 |
| VPP v26.06 `pipe` (`src/vnet/devices/pipe/pipe.c`, `pipe_create_sub_interface`, `/usr/share/vpp/api/core/pipe.api.json`) creates two L2/L3 pipe sub-interfaces (`pipe0`, `pipe1`) via `pipe_create` and does not support tagged traffic (`/* from discussion with Neale - we do not support the tagged traffic. So assume a simple ethernet header */`); `pipe.api` v1.0.1 (`vl_api_version` `0xc159134a`) in `ze-vpp-deployment:latest` matches pinned `go.fd.io/govpp@v0.13.0/binapi/pipe/pipe.ba.go` (`PipeCreate` `0xbb263bd3`, `PipeCreateReply` `0xb7ce310c`, `PipeDelete` `0xf9e6675e`, `PipeDeleteReply` `0xe8d4e804`, `PipeDump` `0x51077d14`, `PipeDetails` `0xc52b799d`). | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/devices/pipe/pipe.c pipe_create_sub_interface, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/devices/pipe/pipe.api, https://github.com/FDio/govpp v0.13.0 binapi/pipe/pipe.ba.go | verified: read `pipe.c` at commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`, inspected `/usr/share/vpp/api/core/pipe.api.json` inside `ze-vpp-deployment:latest`, and compared against pinned `go.fd.io/govpp@v0.13.0` `binapi/pipe/pipe.ba.go`; live `pipe_create`/`pipe_delete` forwarding settled in Stage 4 deployment proof | 2026-12-27 |
| In VPP v26.06 (`src/vnet/interface_api.c`, `src/vnet/ip/ip_api.c`, `/usr/include/vnet/error.h`), `vl_api_sw_interface_set_table_t_handler` calls `ip_table_bind`, returning `VNET_API_ERROR_NO_SUCH_FIB` when the target table does not exist and `VNET_API_ERROR_ADDRESS_FOUND_FOR_INTERFACE` (`-114`) when `foreach_ip_interface_address` finds any IP address already on the interface before calling `fib_table_bind`/`mfib_table_bind`; `vl_api_ip_table_add_del_t_handler` creates (`ip_table_create`, `is_api=1`, `create_mfib=1`) or deletes (`ip_table_delete`) an IPv4 or IPv6 FIB table. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/interface_api.c ip_table_bind, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ip/ip_api.c vl_api_ip_table_add_del_t_handler, vendor/go.fd.io/govpp/binapi/interface/interface.ba.go SwInterfaceSetTable, vendor/go.fd.io/govpp/binapi/ip/ip.ba.go IPTableAddDel | verified: read `interface_api.c`, `ip_api.c`, `/usr/include/vnet/error.h` in `ze-vpp-deployment:latest`, and vendored bindings; live rebind with addresses settled in `vpp-vrf-rebind` | 2026-12-27 |
| In VPP v26.06, tunnel and WireGuard encapsulation lookups separate the inner interface's FIB binding (`sw_interface_set_table`) from the underlay lookup table via `WireguardPeer.TableID` (`wg_peer_fill` -> `fib_table_find`), `GreTunnel.OuterTableID` ("Encap FIB table ID" -> `t->fib_index`), `ipip.IpipTunnel.TableID` (`ipip_tunnel_key_t.fib_index`), and `VxlanAddDelTunnelV3.EncapVrfID` ("Encap route table FIB index" -> `encap_fib_index`). | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/wireguard/wireguard_peer.c wg_peer_fill, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/gre/gre.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipip/ipip.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/vxlan/vxlan.c, vendor/go.fd.io/govpp/binapi/wireguard/wireguard.ba.go WireguardPeer, vendor/go.fd.io/govpp/binapi/gre/gre.ba.go GreTunnel, vendor/go.fd.io/govpp/binapi/ipip/ipip.ba.go IpipTunnel, vendor/go.fd.io/govpp/binapi/vxlan/vxlan.ba.go VxlanAddDelTunnelV3 | verified: read VPP v26.06 sources, `.api.json` definitions in `ze-vpp-deployment:latest`, and vendored GoVPP structs | 2026-12-27 |
| In VPP v26.06-release (`src/vnet/fib/fib_api.c`), `ip_route_add_del_v2` stores `FibPath.Preference` (`0` for primary, `1` for LFA/TI-LFA backup) on the route's path-list; in `show ip fib`, VPP forwards over the resolved `pref=0` path in steady state, fails over to the resolved `pref=1` backup path when the primary interface goes admin-down (dropping `oper-flags:resolved` from `pref=0`), and fails back to `pref=0` when the primary interface returns admin-up, without requiring a control-plane `ip_route_add_del_v2` rewrite. | internal/plugins/fib/vpp/backend.go govppBackend.buildRichFibPath, internal/plugins/fib/vpp/backup_deployment_integration_linux_test.go TestVPPFibBackupFailoverDeployment | verified: measured live on `ze-vpp-deployment:latest` (`vpp v26.06-release`) by `TestVPPFibBackupFailoverDeployment` (PASS, 13.52s) for `198.51.100.0/24`: steady state installed `pref=0` (`10.10.1.2 pg1`, resolved, forwarding `[0]`) + `pref=1` (`10.10.2.2 pg2`, resolved); `pg1` admin-down removed `oper-flags:resolved` from `pg1` and switched forwarding to `10.10.2.2 pg2`; `pg1` admin-up restored `oper-flags:resolved` and switched forwarding back to `10.10.1.2 pg1` | 2026-12-28 |
| In VPP v26.06-release (`ze-vpp-deployment:latest`), `pipe_create` with `user_instance=0` yields all-zero MAC `00:00:00:00:00:00` on `pipe0.0`/`pipe0.1` whereas non-zero `user_instance` (`10`/`11`/`12`) yields non-zero distinct MACs (`00:00:00:00:00:0a`/`0b`/`0c`), and `set interface mac address` fails on `pipe` sub-interfaces (`mac address change is not supported for interface index 0`); placing `pipe10.1`/`pipe11.1`/`pipe12.1` in a `learn 1 forward 1 uu-flood 1 flood 1` bridge-domain populates dynamic `show l2fib` entries and switches 20 steady-state unicast pings `bdA -> bdB` with `0` unicast packets transmitted on `pipe12.1` (`tx 3`, multicast IPv6 RS/ND only), and `bridge_domain_dump` returns all three `sw_if_details`. | vendor/go.fd.io/govpp/binapi/pipe/pipe.ba.go PipeCreate, vendor/go.fd.io/govpp/binapi/l2/l2.ba.go BridgeDomainAddDelV2 BridgeDomainDump | verified: measured live on `ze-vpp-deployment:latest` (`vpp v26.06-release`, Spike A): `pipe10.1 tx 23`, `pipe11.1 tx 22`, `pipe12.1 tx 3` over 20 pings; `show l2fib verbose` listed all endpoint MACs on `pipe10.1`/`pipe11.1`/`pipe12.1` and `bridge_domain_dump` returned all 3 members | 2026-12-28 |
| In VPP v26.06-release (`ze-vpp-deployment:latest`), `lcp_itf_pair_add_del_v2` succeeds (`retval: 0`) on parent `pipe0` (`IF_API_TYPE_HARDWARE`) but crashes VPP (`SIGSEGV` in `pipe_rx + 0x685`) when called directly on `pipe0.0`/`pipe0.1` (`IF_API_TYPE_SUB`); wrapping each `pipe` end in a 2-port `bridge-domain` paired with a BVI `loopback` (`L2_API_PORT_TYPE_BVI`) and attaching `lcp_itf_pair_add_del_v2` to the `loopback` succeeds (`retval: 0`) with zero VPP C patch and preserves both `TTL=1` and `TTL=255` ICMP packets end-to-end between Linux namespaces (`tcpdump` on remote LCP host TAP confirmed `ttl 1`). | vendor/go.fd.io/govpp/binapi/lcp/lcp.ba.go LcpItfPairAddDelV2, vendor/go.fd.io/govpp/binapi/l2/l2.ba.go L2APIPortType | verified: measured live on `ze-vpp-deployment:latest` (`vpp v26.06-release`, Spike B): direct `pipe0.0` LCP pair triggered `SIGSEGV` in `pipe_rx + 0x685`, whereas `tap20 <-> pipe20.0 <-> [pipe20.1 + loop0 bvi] <-> lcp xloop1` and remote `loop1 <-> lcp xloop2` forwarded `TTL=1` and `TTL=255` ICMP cleanly | 2026-12-28 |
| In VPP v26.06-release (`ze-vpp-deployment:latest`), `nat44_ed_add_del_vrf_table`, `nat44_ed_add_del_vrf_route` (`table_vrf_id == vrf_id`), `nat44_add_del_address_range` (`flags: NAT_IS_NONE`, per-tenant `vrf_id`), `nat44_ed_add_del_output_interface`, `set interface nat44 in <in> out <out>`, and `nat44_add_del_static_mapping` (`vrf_id`) all return `retval: 0` (and clean up with `is_add: false`, `retval: 0`) while isolating overlapping `10.0.0.2/24` LANs across tables `1001` and `1002` (`198.51.100.10` / `203.0.113.10` SNAT observed on `tcpdump` and `show nat44 sessions` `fib 1`/`fib 2`); `nat44_address_dump` and `nat44_static_mapping_dump` report exact `vrf_id`, whereas `nat44_ed_vrf_tables_dump` returns `table_vrf_id: 0` and little-endian byte-swapped `vrf_ids` (`3909287936` for `1001`, `3926065152` for `1002`), and `nat44_ed_vrf_tables_v2_dump` erroneously replies with `nat44_ed_vrf_tables_details` so Ze calls `nat44_ed_vrf_tables_dump`. | vendor/go.fd.io/govpp/binapi/nat44_ed/nat44_ed.ba.go Nat44EdAddDelVrfTable Nat44EdAddDelVrfRoute Nat44EdVrfTablesDump Nat44AddDelAddressRange Nat44AddDelStaticMapping | verified: measured live on `ze-vpp-deployment:latest` (`vpp v26.06-release`, Spike C): two concurrent overlapping `10.0.0.2/24` pings (`nat_in1 -> 198.51.100.2`, `nat_in2 -> 203.0.113.2`) created isolated `fib 1`/`fib 2` SNAT sessions (`198.51.100.10` and `203.0.113.10` captured via `tcpdump`), and all `is_add: false` deletes returned `retval: 0` | 2026-12-28 |
| In VPP v26.06-release (`ze-vpp-deployment:latest`), `pipe` L3 sub-interfaces (`pipeN.0`/`pipeN.1`) do not populate `ipv4-glean` ARP adjacencies and instead install `ipv4 via 0.0.0.0 pipeN` rewrites with `dst_mac = 00:00:00:00:00:00`; when the far ends of three `cross-connect` pipes share an L2 bridge domain, promoting each L3 partner end into a private 2-port `ze-xc-bvi:<port>` bridge domain with a `L2_API_PORT_TYPE_BVI` loopback restores Ethernet ARP/glean so bridge L2FIB learns every peer MAC cleanly. | internal/plugins/iface/vpp/pipe_bvi.go ensurePipeEndBVILocked, internal/plugins/iface/vpp/bridge.go BridgeAddPort | verified: observed pre-ping `show ip fib table 1003` (`ipv4 via 0.0.0.0 pipe2.1 ... 0000000000000000000000020800`) on live `ze-vpp-deployment:latest`, and verified pipe-BVI promotion + 0-flood switching in `TestVPPIfaceCrossConnectBridge3NIDeployment` | 2026-12-28 |
| In VPP v26.06 the binary API runs on the main thread and handles the messages of one socket in order. A handler that is not marked thread safe runs under the worker barrier, and that is the default. Workers forward while the main thread is stuck outside the barrier, and all stop while it is stuck inside. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vlibmemory/memclnt_api.c | verified: read from source at the pinned v26.06 commit, without Ze's patches; not run on a live VPP | 2026-12-24 |
| In VPP v26.06 `ControlPing` is marked thread safe, so its answer proves that the API process of the main thread ran, and says nothing about the workers. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vlibmemory/memclnt_api.c vl_api_set_msg_thread_safe | verified: read from source at the pinned v26.06 commit, without Ze's patches; not run on a live VPP | 2026-12-24 |
| Nothing in VPP v26.06 bounds a main thread that hangs. `BARRIER_SYNC_TIMEOUT`, 1 s in a release build, bounds only the time the main thread waits for the workers to reach the barrier. VPP has no watchdog. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vlib/threads.h BARRIER_SYNC_TIMEOUT | verified: read from source at the pinned v26.06 commit, without Ze's patches; not run on a live VPP | 2026-12-24 |
| In upstream VPP v26.06, `ip_table_dump`, `ip_route_dump`, `ip_route_v2_dump`, `ip_route_lookup`, `ip_route_lookup_v2`, `mpls_route_dump`, and `fib_source_dump` are not marked thread safe (`is_mp_safe = 0`), so a route dump holds the worker barrier and stops packet forwarding for its whole run, and a `ControlPing` behind it waits on main thread 0. Ze's patch `0114-fib-mp-safe-route-dumps.patch` marks all seven read-only FIB query handlers `is_mp_safe = 1` (`vl_api_set_msg_thread_safe`), so VPP worker threads keep forwarding packets uninterrupted during full-table `fib-vpp` drift checks and `fib-vpp-linux-routes` doctor checks (main thread 0 still runs one API dump at a time; single-threaded `workers 0` VPP still shares thread 0). `sw_interface_dump`, `ip_address_dump`, and `ip_route_add_del_v2` are already thread safe upstream (route add/delete take the barrier only when a pool grows), and no `linux-cp` message is. | third_party/vpp-patches-v26.06/0114-fib-mp-safe-route-dumps.patch, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ip/ip_api.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/mpls/mpls_api.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/fib/fib_api.c, internal/plugins/fib/vpp/drift_deployment_integration_linux_test.go TestVPPDriftDoesNotStopForwarding, internal/le/test/deployment/vpplifecycle/exec_scenarios.go runFreezeAdoptScenario, internal/le/test/deployment/vpplifecycle/fulltable_scenario.go runSystemdFullTableDump | verified: read pinned v26.06 `ip_api.c`, `mpls_api.c`, and `fib_api.c` (plus `fib_entry_alloc` main-thread-only assertion in `fib_entry.c`); counterfactual live RED/GREEN on VPP v26.06 with worker `vpp_wk_0` (`150,000` `ze-fib-vpp` + `60,000` `lcp-rt` routes, 10 ms `ping -D`): unpatched image (`2026-12-28`) paused forwarding across both dumps (`fib-vpp` `took=603.7ms`, `max_gap=588.5ms`, `max_rtt=588ms`; `fib-vpp-linux-routes` `took=362.1ms`, `replies_during=0`, `max_gap=362.1ms`), whereas rebuilt `ze-vpp-deployment:latest` with `0114` (`2027-01-02`) forwarded uninterrupted with 0% loss (`101/101`, `fib-vpp` `took=554.9ms`, `replies_during=50`, `max_gap=12.0ms`, `max_rtt=557us`; `fib-vpp-linux-routes` `took=250.6ms`, `replies_during=23`, `max_gap=11.0ms`, `max_rtt=564us`) | 2027-01-02 |
| VPP v26.06 never closes a live, well-behaved client of its API socket, sends it no keepalive, and buffers its replies without a bound. A disconnect removes only the event registrations of the client: routes, interfaces and LCP pairs stay, and `want_interface_events` must be sent again. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vlibmemory/socket_api.c vl_api_call_reaper_functions, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vlibapi/api_helper_macros.h pub_sub_handler | verified: read from source at the pinned v26.06 commit, without Ze's patches; not run on a live VPP | 2026-12-24 |
| In VPP, a process of the main thread writes `/sys/heartbeat` at each stats update interval, 10 s by default, and the workers write the interface counters in place. The per-node counters, when they are on, stop with the main thread. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vlib/stats/collector.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vlib/stats/init.c | unverified: read at v25.10, and the per-node part was not read again at v26.06. Reading both files at v26.06, and reading the stats segment of a VPP whose main thread is stopped while traffic flows, settles it. That VPP has no per-node counter unless `per-node-counters on` is set is a verified row of this table | 2026-12-24 |
| In VPP v26.06 SIGTERM only sets a flag that the main loop reads, so a main thread that hangs does not exit on it, and a SIGTERM that arrives before the main loop runs is ignored. With `full-coredump` set, a crash writes the hugepage mappings to the core before the process exits. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vlib/unix/main.c unix_signal_handler, internal/component/vpp/startupconf.go | verified: read from source at the pinned v26.06 commit, without Ze's patches; not run on a live VPP | 2026-12-24 |
| VPP v26.06 publishes no figure for how long a handler, a dump or a start takes, and the Ze tree holds no measured start time of VPP. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b docs, internal/component/vpp | verified: searched VPP's source and documentation, and Ze's logs and tests, and found none | 2026-12-24 |
| A start request that systemd receives while the unit is activating merges with the running job: there is no second start, and nothing is charged to the start limit. | https://github.com/systemd/systemd 5049191 job.c job_install, https://github.com/systemd/systemd 5049191 job.c jobs_may_late_merge | verified: read from source at main 5049191; not run | 2026-11-23 |
| A start request that systemd receives while the unit waits in auto-restart skips the `RestartSec=` wait, restarts the units bound to it, and is charged to the start limit. | https://github.com/systemd/systemd 5049191 service.c service_start | verified: read from source at main 5049191; not run | 2026-11-23 |
| The systemd behavior of the row above starts with version 257. On 252 to 256 the start request waits for the timer and merges. | https://github.com/systemd/systemd 5049191 service.c service_start | unverified: the record of the reading names main 5049191 and no release tag. Reading `service_start` at v252, v256 and v257 settles it, or one start request sent to a unit in auto-restart on each | 2026-11-23 |
| The D-Bus call `GetUnitByPIDFD` exists since systemd 253. | https://github.com/systemd/systemd 5049191 NEWS | verified: read in the entry of version 253 | 2026-11-23 |
| Debian 12 and RHEL 9 ship systemd 252, and Ubuntu 22.04 ships 249. | https://github.com/systemd/systemd 5049191 NEWS | unverified: no package source was recorded, and the NEWS file dates the call and not the packages. The package index of each distribution settles it | 2026-11-23 |
| systemd defaults: `RestartSec=` 100 ms, `StartLimitIntervalSec=` 10 s, `StartLimitBurst=` 5. Automatic restarts count toward the start limit. At the limit the unit is failed with Result `start-limit-hit`, and a start fails until the window passes or the unit is reset. A reset clears the limit and sets `NRestarts` to zero. | https://github.com/systemd/systemd 5049191 constants.h, https://github.com/systemd/systemd 5049191 service.c | verified: read from source at main 5049191; not run | 2026-11-23 |
| In systemd, SIGKILL of the main process gives Result `signal`. The `Restart=` values `on-failure`, `on-abnormal`, `on-abort` and `always` restart the unit then, and `no`, `on-success` and `on-watchdog` do not. `InvocationID` changes at every start. `Restart`, `RestartUSec` and the start-limit properties change only on a daemon reload. | https://github.com/systemd/systemd 5049191 service.c | verified: read from source at main 5049191; not run | 2026-11-23 |
| systemd's automatic restart of a unit also restarts the units that have `Requires=`, `BindsTo=` or `PartOf=` on it, and `BindsTo=` stops a unit when the main process of the other one is killed. A plain start of an inactive unit touches no unit that depends on it. | https://github.com/systemd/systemd 5049191 JOB_RESTART_DEPENDENCIES | verified: read from source at main 5049191; not run | 2026-11-23 |
| `CAP_IPC_LOCK` lets a process lock memory with no limit. Without it, `RLIMIT_MEMLOCK` bounds what the process can lock, and a child inherits that limit. | internal/plugins/memlock/doctor_linux.go | verified: that file quotes mlock(2) for the capability and for the limit. The inheritance is the rule of resource limits in Linux, and was not run | 2026-12-28 |
| VPP v26.06 started, made a TAP and moved traffic with no `CAP_IPC_LOCK` and no hugepages. | internal/le/test/deployment/vppiface.go, internal/le/test/deployment/vpppppoe/plan.go | verified: `vppiface.go` records the run on an amd64 Linux host. The PPPoE lab raises the locked-memory limit to 256 MiB in place of the capability. Both labs run VPP as the root user of a container, not as Ze's user | 2026-12-28 |
| VPP v26.06 works with hugepages, and with a physical/VFIO-PCI card, under a raised `RLIMIT_MEMLOCK` and with no `CAP_IPC_LOCK`. | internal/le/test/deployment/vpplifecycle/systemd_scenarios.go runCapIPCLock | verified: live Debian 13 (Linux 6.12) KVM proof `vpp-cap-ipc-lock` ran `ze` and `vpp_main` under `exec` (`TemporaryFileSystem=/run/systemd`) as unprivileged user `ze` with `LimitMEMLOCK=infinity` (`RLIMIT_MEMLOCK=unlimited`) and `CapEff=0000000000003000` (`CAP_NET_ADMIN` and `CAP_NET_RAW` only, zero `CAP_IPC_LOCK`): Run 1 allocated 2 MiB hugepages cleanly, and Run 2 bound an emulated IOMMU `virtio-pci` NIC to `vfio-pci` (`/dev/vfio/<group>` held open by `vpp_main`), brought up LCP TAP `zedpdk0`, and forwarded bidirectional ICMP pings | 2026-12-31 |

## Design decisions

The row of 2026-11-28 that begins "VPP is post-release" no longer holds. The decision of
2026-12-30 in `docs/architecture/cli/plugin-modes.md` supersedes it: the first release
supports VPP beside the Linux kernel. So work on VPP, its tests and its evidence belong to
the first release, and the rows about Ze's own VPP build hold for that release too.

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| Ze refuses to run VPP unmanaged. When VPP is external, the operator accepts that Ze may terminate and restart it | A mode where Ze only connects to a VPP it may not kill or restart, leaving recovery to the operator or another supervisor | plan/release/fixes/spec-vpp-failure-lifecycle.md | 2026-11-23 |
| Ze knows how to manage and restart an external VPP: through a systemd unit, or by starting the binary directly, as it does with the embedded runtime | An enabled VPP with no restart method Ze can run itself | plan/release/fixes/spec-vpp-failure-lifecycle.md | 2026-11-23 |
| After a failure, when the VPP process is alive, forwarding continued, and Ze reconnects and can read the state it configured, Ze continues from where it is | Killing, rebuilding or tearing down sessions and adjacencies over a VPP proven alive, forwarding and still holding Ze's state | plan/release/fixes/spec-vpp-failure-lifecycle.md | 2026-11-23 |
| When VPP could have crashed or stopped forwarding, Ze reflects it in its own model and makes sure IGP and BGP peers are updated | Leaving VPP-backed interfaces up in Ze, or leaving IGP and BGP peers to learn of the failure only from their own timers | plan/release/fixes/spec-vpp-failure-lifecycle.md | 2026-11-23 |
| One timer: the alive test and the loss declaration use the same time, and a probe missed inside it is not a loss. This narrows the row "After a failure, when the VPP process is alive": Ze continues from where it is only through form (1) below, inside the timer, and a declared loss is never adopted | Declaring a loss on one probe missed inside the timer, or a second window after the declaration in which a live VPP is kept, reconnected to or adopted | plan/release/fixes/spec-vpp-failure-lifecycle.md | 2026-11-23 |
| As soon as a loss is declared, Ze makes sure the process is terminal (kill through the retained pidfd, then wait for the exit proof), then restarts and reconfigures VPP. Ze is the only restarter: a systemd unit it drives does not restart VPP itself (Restart=no) | Restarting before the exit proof, killing by PID, or leaving the restart to systemd or another supervisor | plan/release/fixes/spec-vpp-failure-lifecycle.md | 2026-11-23 |
| "Recovered" has exactly two forms. (1) Inside the single timer Ze reconnects to the same pidfd-proven process and a full readback of what it installed (interfaces, LCP pairs, owned routes, PPPoE sessions) matches: Ze continues, with no kill and no withdrawal. Any mismatch means form (1) failed. (2) A forced restart (kill through the retained pidfd, exit proof) followed by a correct reconfiguration, exactly as at boot. Routes are withdrawn only when neither form succeeds within the recovery deadline and the crash-loop limit | Adopting after the timer expired, adopting on a partial or mismatched readback or a process not proven the same, or withdrawing while either form can still succeed | plan/release/fixes/spec-vpp-failure-lifecycle.md | 2026-11-23 |
| Blackholing during the restart is accepted. Routes are withdrawn (VPP-backed interfaces down in Ze's model, so IGP and BGP react) only when neither recovery form succeeds within the recovery deadline and the crash-loop limit. This narrows the row "When VPP could have crashed or stopped forwarding": Ze updates IGP and BGP peers only then | Withdrawing routes or taking VPP-backed interfaces down while a restart is recovering, or keeping them advertised once Ze cannot recover VPP | plan/release/fixes/spec-vpp-failure-lifecycle.md | 2026-11-23 |
| systemd configuration: Ze cannot be sure that an OS update will not change the unit's settings, so it detects the settings and adapts. No unit policy is required: Ze reads the unit's effective settings each time it acts on VPP, and adapts its restart to them. This supersedes the second sentence of the row "As soon as a loss is declared" (Ze the only restarter, Restart=no) and its forbids clause "or leaving the restart to systemd or another supervisor"; correcting that row needs Thomas's decision-change | Requiring or refusing a Restart= value, or any other unit setting, as a condition of running VPP, and acting on unit settings read earlier than the action | plan/release/fixes/spec-vpp-failure-lifecycle.md | 2026-11-23 |
| Two limits. The alive test and the loss declaration use the same time: a probe missed inside it is not a loss, and a failed alive test is the loss declaration. A second, separate limit then bounds the reconnect-and-verify attempt of form (1). When that limit expires without form (1), Ze makes the process terminal (kill through the retained pidfd, then wait for the exit proof), then restarts and reconfigures VPP. This supersedes the row "One timer" (its single timer, "a declared loss is never adopted" and its forbids clause "a second window after the declaration"), and narrows the row "As soon as a loss is declared": the kill follows the second limit, not the declaration | Declaring a loss on one probe missed inside the alive-test time, killing before the reconnect-and-verify limit expires without form (1), a reconnect attempt with no bound, restarting before the exit proof, or killing by PID | plan/release/fixes/spec-vpp-failure-lifecycle.md | 2026-11-23 |
| Form (1) adopts on the presence of data ("We should take the presence of data as a sign that the software is still running and reconciliation may be then happening in the background."). Inside the reconnect-and-verify limit, the same pidfd-proven process answering over the API with the data Ze configured is the sign it is alive: Ze adopts it, with no kill and no withdrawal, and reconciles in the background, as the fib-vpp replay and sweep and the iface reconcile do. A mismatch the background reconciliation finds is repaired, not treated as a loss. Form (2) stays a forced restart followed by a correct reconfiguration, exactly as at boot. This narrows the row "Recovered has exactly two forms": a full readback match is no longer required, and a mismatch no longer fails form (1) | Holding form (1) until a full readback completes, killing a VPP that answers with its configured data because a dump is slow, declaring a loss over a mismatch background reconciliation can repair, or adopting a process not proven the same | plan/release/fixes/spec-vpp-failure-lifecycle.md | 2026-11-23 |
| A recovery deadline and a crash-loop limit (N restarts inside a window) bound recovery. Past either, Ze withdraws: VPP-backed interfaces go down in Ze's model, so IGP and BGP react, and ze doctor reports it. Blackholing while Ze restarts inside both limits is accepted. The default values are proposed at design review for Thomas's approval. This adopts the recovery deadline and the crash-loop limit that the rows "Recovered has exactly two forms" and "Blackholing during the restart is accepted" carried as proposals, and narrows the row "When VPP could have crashed or stopped forwarding": Ze updates IGP and BGP peers only past a limit | Withdrawing routes or taking VPP-backed interfaces down while a restart is inside both limits, or restarting with no bound while VPP-backed interfaces stay up in Ze's model | plan/release/fixes/spec-vpp-failure-lifecycle.md | 2026-11-23 |
| After a withdrawal Ze keeps retrying recovery with a growing backoff. When VPP recovers, the VPP-backed interfaces come up in Ze's model and the routes return by themselves, and ze doctor reports the state throughout. This narrows the crash-loop limit: past it Ze withdraws and keeps restarting | Stopping recovery after a withdrawal, waiting for an operator command to bring VPP back, or a withdrawn state ze doctor does not report | plan/release/fixes/spec-vpp-failure-lifecycle.md | 2026-11-23 |
| The VPP loss itself triggers no withdrawal: no VPP-backed interface goes down in Ze's model while Ze recovers. Ze's own protocol timers (BFD detection, OSPF and IS-IS dead intervals, BGP hold) keep running during recovery, as their RFCs say | Holding, extending or suspending Ze's own protocol timers while VPP recovers, or a withdrawal caused by the VPP loss itself | plan/release/fixes/spec-vpp-failure-lifecycle.md | 2026-11-23 |
| Ze's own VPP started outside `ze-vpp@<release>.service` (proven via `/run/ze-vpp/start-record`) is reported under `doctor-vpp-outside-unit` and used while it works; any VPP that is not Ze's own on `/run/ze-vpp/api.sock` is reported under `doctor-vpp-not-ours` and never used, programmed, or signalled ("We should report but not refuse if the customers have changed the software, for example. It may mean that we have an out of date configuration. We should make sure the customer updates it but not cause a routing outage." narrowed by 2026-12-24: "We changed the requirement because the patching situation of VPP changed and is probably going to get more patched. Therefore, we cannot make sure the software works if it's not our version") | Admitting or programming a non-Ze VPP on the API socket, or failing to report Ze's own VPP running outside its configured systemd unit | plan/records/ruling-vpp-control-and-recovery.md | 2026-12-24 |
| Ze's own VPP build is always shipped with Ze: on the appliance the image build places the built VPP bundle as files in `/usr/lib/ze/vpp` of the root file system; on Linux the single `ze` binary (`ze_vpp_runtime`) embeds the compressed VPP bundle and its SHA-256 manifest, starts VPP from those bytes in memory only when VPP is configured, verifies file hashes at every start, writes no VPP file to disk, and ships no VPP files beside `ze` in DEB/RPM/tarball packages (packages provide `ze-vpp@.service`, card helper, and polkit setup) ("embedded file system into the Z binary so it can be extracted", "We can install VPP as the user", "VPP should only be installed if the configuration is used", "On Debian or RPM or all other things we want to keep the same single binary and use a Debian install steps to set up the system"; on 2026-12-31: "the idea would be to not have to unpack it for some usages", "I want you to try to pass it through directly") | Shipping unpacked VPP files beside `ze` in Linux packages, unpacking the VPP inside `ze` to disk, embedding VPP inside the appliance root without `ZE_FOLDER=/usr/lib/ze`, or running unverified VPP binaries outside Ze's bundle manifest | plan/records/ruling-vpp-control-and-recovery.md, plan/records/ruling-vpp-runs-from-the-ze-binary.md | 2026-12-31 |
| Ze starts only its own VPP, the one installed with Ze. When Ze finds no VPP in its own folder it starts none: a VPP at /usr/bin/vpp is never started in its place. In Thomas's words (voice-transcribed), asked whether a VPP at /usr/bin/vpp is ever started when Ze finds none in its folder: "No, the only start is on VPP." This withdraws the fallback to an operator-installed /usr/bin/vpp that he kept on 2026-11-19 | A managed start that runs /usr/bin/vpp, or any VPP that was not installed with Ze, when Ze's own VPP is not found | plan/release/delivery/spec-vpp-embedded-runtime.md | 2026-11-28 |
| Every Ze patch is ported to VPP version 26, and that one version is used everywhere. In Thomas's words (voice-transcribed), asked which patched VPP is ours, (a) v26.06 with the IPsec patch, (b) v25.10 with the PPPoE patches, or (c) both patch sets on one version before the first release: "Oh, we should port all our patches to version 26 and use that version everywhere. C" | A Ze patch that exists only on another VPP version. A second patched VPP version built or used beside v26.06 | plan/release/delivery/spec-vpp-embedded-runtime.md | 2026-11-28 |
| Every appliance image carries Ze's VPP, test images included, by one path and with no setting that leaves it out. In Thomas's words (voice-transcribed), asked whether every image carries VPP, test images included, (a) yes, one path and no setting, or (b) a field in the appliance config leaves it out: "A" | A field, a flag or a build mode that leaves Ze's VPP out of an appliance image | plan/release/delivery/spec-vpp-embedded-runtime.md | 2026-11-28 |
| The DEB "built the usual Debian way" of the row "Ze's own VPP build is always installed with Ze" means this: nFPM stays the tool that assembles the package, the package follows Debian Policy, and the APT and DNF repository comes after the first release. In Thomas's words (voice-transcribed), asked what "the usual Debian packaging method in repos" changes, (A) nFPM stays, the package follows Debian Policy for file locations, maintainer scripts and configuration kept on removal, and the APT and DNF repository stays after the first release, (B) the repository in the first release, or (C) debhelper in place of nFPM: "a" | Replacing nFPM with debhelper to build the package. An APT or DNF repository as a condition of the first release | plan/release/delivery/spec-release-build.md | 2026-11-28 |
| VPP is post-release. The first release ships the Linux kernel data plane and carries no VPP: no package, tarball or appliance image of the first release holds Ze's VPP, and no first-release page presents VPP as a supported data plane. The rows of this section about Ze's own VPP build, the port of its patches to v26.06 and the appliance image carrying it apply from the first release that ships VPP. In Thomas's words (voice-transcribed): "VPP is for post-release", "yes we do not have the time to complete VPP before the release" | A first-release artifact that carries Ze's VPP. VPP work, tests or evidence that hold the first release. A first-release page that calls VPP a supported data plane | plan/post-release/features/spec-vpp-embedded-runtime.md | 2026-11-28 |
| Ze starts VPP only in a way that it controls: it spawns the process itself, which the appliance needs, or it drives a systemd unit, which a Linux server needs. An operator who starts VPP themselves accepts that Ze takes control of its restart when it crashes. In Thomas's words (voice-transcribed): "We should not accept a solution where we don't have a starting mechanism we control or understand", "they should accept that we will take control of the restart of the software if it crashes" | An accepted configuration in which Ze has no way of its own to start VPP, or leaving a failed VPP down because an operator started it | plan/records/ruling-vpp-control-and-recovery.md | 2026-12-24 |
| Who starts VPP and which VPP runs are two questions. Ze controls how VPP runs and starts, and may delegate the starting to systemd. While Ze patches VPP, only Ze's own VPP is accepted, also when systemd manages it; a VPP that needs no patch of Ze could come from the operating system. The appliance always carries Ze's own. In Thomas's words (voice-transcribed): "It may not have to start itself, it may delegate the starting to systemd", "If we patch it, we should not accept the built-in of the OS. However, we may accept the management to be done by systemd" | Accepting the VPP of the operating system while Ze patches VPP, or refusing a systemd unit because Ze does not spawn the process itself | plan/records/ruling-vpp-control-and-recovery.md | 2026-12-24 |
| On a Linux server the `ze` program carries Ze's VPP and the hashes of its files, so one file is deployed. Ze starts VPP from those bytes, in memory, and writes no VPP file to disk. It checks the hashes at every start. The appliance and `ZE_FOLDER` keep VPP as files. The installation gives that user the right to control the VPP service. In Thomas's words (voice-transcribed): "embedded file system into the Z binary so it can be extracted", "We can install VPP as the user", "VPP should only be installed if the configuration is used"; on 2026-12-31: "the idea would be to not have to unpack it for some usages", "I want you to try to pass it through directly". This supersedes, for a Linux server, the clause of the row "Ze's own VPP build is always installed with Ze" that forbids the embedding; the appliance image keeps VPP as files. Correcting that row needs Thomas's decision-change | On a Linux server, writing the VPP inside `ze` to disk, a second file to deploy, or running VPP files that do not match the hashes | plan/records/ruling-vpp-control-and-recovery.md, plan/records/ruling-vpp-runs-from-the-ze-binary.md | 2026-12-31 |
| Without Ze's own VPP, Ze refuses to run the VPP backend. In Thomas's words (voice-transcribed): "if the user doesn't install our VPP, we refuse to run the backend" | Running the backend on another VPP, or using the kernel in its place without saying so | plan/records/ruling-vpp-control-and-recovery.md | 2026-12-24 |
| A DEB, an RPM and every other package carry the same single `ze` program, with VPP inside it, and the install steps of the package set up the system. In Thomas's words (voice-transcribed): "On Debian or RPM or all other things we want to keep the same single binary and use a Debian install steps to set up the system" | A package that ships the files of VPP beside `ze`, a separate package for VPP, or a `ze` program that differs between a package and a tarball in what it carries | plan/records/ruling-vpp-control-and-recovery.md | 2026-12-24 |
| Ze does not work with a VPP that is not its own: it reports it and does not use it. In Thomas's words (voice-transcribed): "We changed the requirement because the patching situation of VPP changed and is probably going to get more patched. Therefore, we cannot make sure the software works if it's not our version". This narrows the row "A process on VPP's API socket whose pidfd does not resolve to the configured systemd unit": it now holds only for Ze's own VPP started outside the unit. Correcting that row needs Thomas's decision-change | Adopting or programming a VPP that Ze did not build because it answers on the API socket | plan/records/ruling-vpp-control-and-recovery.md | 2026-12-24 |
| The time between two tries to start VPP doubles, up to a maximum that is not long. In Thomas's words (voice-transcribed): "The doubling should to have a maximum as well because we don't want the time to be too long between try" | A delay between two tries that grows without a maximum, or that leaves a repaired VPP waiting long for its next start | plan/records/ruling-vpp-control-and-recovery.md | 2026-12-24 |
| After a withdrawal for repeated crashes, the VPP-backed interfaces come up in Ze's model only when VPP has stayed up for a wait. The wait starts at 60 s, doubles, and is at most 10 minutes. The log does not repeat the same entry at each attempt. In Thomas's words (voice-transcribed): "we need a maximum", "The exponential back of proposed works" | A return as soon as VPP answers after repeated crashes, a wait with no maximum, or a log that fills with the same entry | plan/records/ruling-vpp-control-and-recovery.md | 2026-12-24 |
| Ze detects how to start VPP, and no configuration setting chooses it. The systemd unit `ze-vpp@<release>.service` starts VPP on a host that runs systemd; Ze starts VPP itself on the appliance, in a container and on a host without systemd. `vpp { enabled true; }` is enough, and `show vpp` reports the method in use. Thomas selected this among three options (Ze detects it, the operator writes it, or detection with an override) and added no words of his own | A configuration setting that chooses or overrides the way Ze starts VPP, or refusing an enabled VPP because its configuration names no method | plan/records/ruling-vpp-control-and-recovery.md | 2026-12-28 |
| When a new Ze finds the VPP that an older Ze release started, and its files differ from the ones the new Ze ships, that VPP counts as Ze's own: Ze stops it and starts the VPP of the new release, once. The cost is one outage of all VPP traffic at the upgrade, and PPPoE subscribers redial. Ze must first prove that an earlier Ze release started it. Thomas selected this over reporting that VPP in `ze doctor`, neither using nor stopping it, and waiting for an operator. He added no words of his own | Leaving the VPP of an older Ze release running and waiting for an operator to stop it, or stopping a VPP that Ze did not prove to be from another Ze release | plan/records/ruling-vpp-control-and-recovery.md | 2026-12-28 |
| Every appliance image carries Ze's VPP unless its appliance.json says `"vpp": false` under `image`. That image then needs neither the VPP bundle nor Docker to build, and the build says that it has no VPP. A `./ze` compiled from a checkout carries VPP when the bundle is there, which `./le setup` provides, and otherwise builds without it and says so. This replaces the 2026-11-28 row "Every appliance image carries Ze's VPP, test images included, by one path and with no setting that leaves it out". The downloads of a release have no such setting. In Thomas's words (voice-transcribed): "a user should have an option to opt-out"; "if there is developement tools to be installed they should be installed with le setup and if they are not here ./ze should inform the user that the compiled version has no vpp" | An appliance build that cannot leave VPP out, a local build that fails or says nothing when it has no VPP, and a release download without VPP | ai/META-DECISIONS.md "Goal and scope" | 2026-12-31 |
