# Health Checks and System Readiness

Ze provides two complementary systems for monitoring operational health:
**offline doctor checks** (pre-start readiness) and **runtime health monitoring**
(continuous anomaly detection during operation).

## Offline: `ze doctor`

Run `ze doctor` before starting the daemon to verify the environment is ready.
Add `'|' json` after the command (`ze doctor '|' json`) for machine-readable output with stable diagnostic codes.

```
ze doctor
ze doctor '|' json
ze doctor config /path/to/config.conf '|' json
ze doctor kernel-capabilities '|' json
```

With no argument, `ze doctor` checks the active config in the store. `config
<file>` names a config file to check instead, and `config -` reads it from
stdin. The file is always the value of the `config` keyword: a bare path such as
`ze doctor router.conf` is refused with an error that names
`ze doctor config <file>`.
<!-- source: internal/component/doctor/doctor.go -- Run -->
<!-- source: internal/component/doctor/answer.go -- Answer, readDoctorRequest -->

`ze doctor kernel-capabilities` asks a different question: it probes every
kernel feature Ze enrolls, whatever the configuration uses, prints one row per
feature (subsystem, `CONFIG_` symbol, state, reason) and exits 0 only when every
row is `present`. It is how a host is checked before it runs Ze's Docker labs.
<!-- source: internal/component/doctor/kernel_capabilities.go -- writeKernelCapabilities -->

Each check produces a diagnostic with a code (e.g., `doctor-config-reference`),
severity (`error` or `warning`), and message. When a command clears the
problem, the finding also names it as its fix, drawn on a line of its own under
the message (JSON carries it under `fix`):

```
ERROR [doctor-fixture-down] fixture is down
      fix: ze start
```

Use `ze show diagnostic <code>` for remediation guidance. Packages register their own diagnostic codes at initialization. If `ze show diagnostic` reports an unknown code, that code can belong to an optional feature not compiled into this binary.
<!-- source: internal/component/doctor/doctor.go -- outputText -->
<!-- source: internal/plugins/explain/main.go -- Run -->

### Daemon Route and Plugin Concurrency

Inside the daemon, `show doctor` runs plugin checks concurrently across plugins. Each plugin runs its own checks serially in declared order. Each individual check has 5 seconds (`perCheckTimeout`), and all the checks of one plugin have 10 seconds together. After one check of a plugin gets no answer in 5 seconds, its later checks are not run. Each check without an answer gives its own warning with the words `not checked` and the reason, so it never looks like a check that passed. Each live plugin generation has a doctor worker with a queue depth of 16 requests and a 5-second queue-wait limit (`doctorQueueWait`). Findings from all plugins are sorted deterministically by check order, plugin name, and check name. A failed, timed-out, or queue-expired plugin check emits `doctor-plugin-unreachable`.
<!-- source: internal/component/doctor/cmd/show.go -- collectDoctorChecksWithTimeouts, perCheckTimeout, doctorQueueWait -->
<!-- source: internal/component/plugin/server/doctor_worker.go -- doctorWorkerQueueDepth, RunDoctorChecks -->

Local `ze doctor` queries the running daemon over SSH first under a 67-second cap (`daemonDoctorTimeout`), which leaves time for the [dataplane drift checks](../production-diagnostics/index.md#dataplane-drift) of a full routing table. When no daemon answers within that cap, `ze doctor` runs local checks in-process and adds `doctor-runtime-not-checked`. Offline `ze doctor` sees only the configured `system name-server` entries (plus `--system-name-server` / `ze.system.name-server` overrides) and cannot see dynamically learned DHCP/PPPoE/RA servers; when no usable DNS server is configured, reachability probes whose targets are hostnames report `"not checked, no DNS server in the configuration"` (or `"not checked, system name-server <ip> states no source-address"`) instead of reporting the target unreachable.
<!-- source: internal/component/doctor/local_route.go -- daemonDoctorTimeout, askDaemonOverSSHWithTimeout, runtimeNotChecked -->
<!-- source: internal/core/diagnostic/doctor_probe.go -- DoctorNoDNSServerReason, DoctorTCPReachable, DoctorHTTPReachable -->

### Checks

| Code | What it checks |
|------|----------------|
| `doctor-store-integrity` | `database/` store corruption |
| `doctor-config-missing` | Config file resolution |
| `doctor-config-parse` | The config file parses, and then passes the same load validation the daemon applies at startup. A syntax error or a load refusal is reported under this code, and no `post-config` check runs after it <!-- source: internal/component/doctor/doctor.go -- runChecks --> |
| `doctor-config-rescue` | Inside the daemon only (`show doctor`): Ze refused the startup configuration text and runs the last configuration that ran on this router instead. Reports the running version timestamp, the refused setting (and line when the parser refused it), that no change made after that version is in force, and the fix command without printing any refused value. Clears when a corrected configuration is accepted by reload, stored import, rollback, restore, or hub push <!-- source: cmd/ze/hub/register_config_rescue.go -- init --> <!-- source: cmd/ze/hub/rescue_report.go -- checkConfigRescue, buildRescueReport --> |
| `doctor-start-refused` | The last start of Ze ended before it served anything. The finding and the `startup failed` log line name the stage that failed and the cause: a configuration Ze cannot use, a missing kernel feature or privilege, or a store or file it cannot read or write. Correct the cause, then start Ze again. The next start that succeeds removes the finding. Without a store Ze keeps no record, and only the log line names the cause. A start that a defect of the build stopped carries `doctor-internal-defect` instead <!-- source: cmd/ze/hub/main.go -- logStartupFailure --> <!-- source: internal/component/plugin/doctor/check_lifecycle_local.go -- startRefusedRow --> |
| `doctor-config-downgraded` | Inside the daemon only (`show doctor`): a newer Ze release wrote the startup configuration, and this release could not load it. Ze started the newest saved configuration that it can load and made it the active one. The replaced text stays in the configuration history. Clears when a reload is accepted, or when Ze starts again <!-- source: cmd/ze/hub/earlier_config_health.go -- earlierConfigFindings --> <!-- source: cmd/ze/hub/local_ca.go -- recoverBootConfig --> |
| `doctor-config-push-not-applied` | Inside the daemon only (`show doctor`): Ze did not keep the configuration file that somebody put in the [boot inbox](../appliance/index.md#device-side-config-behavior) of an appliance. Ze runs the configuration it already had and accepts changes. When Ze took the file, it kept it as `/perm/ze/config-pushed.conf.refused`. `ze show log recent \| limit level err \| limit component config` gives the reason, and `ze config validate /perm/ze/config-pushed.conf.refused` prints the whole refusal. The row goes when Ze restarts <!-- source: cmd/ze/hub/doctor_codes.go -- CodeDoctorConfigPushNotApplied --> <!-- source: cmd/ze/pushed_inbox_report.go -- reportPushed --> |
| `doctor-config-push-not-cleared` | Inside the daemon only (`show doctor`): Ze took a file from the boot inbox, and then could not remove or rename it. That file never runs again, but Ze takes no new file while it is there. Correct the cause that the log gives, then run `rm /perm/ze/config-pushed.conf.taken` <!-- source: cmd/ze/hub/doctor_codes.go -- CodeDoctorConfigPushNotCleared --> <!-- source: cmd/ze/pushed_inbox_report.go -- pushedInbox.notCleared --> |
| `doctor-config-draft-unreadable` | The saved draft of a configuration cannot be read, so nobody can save, commit or discard changes to it. The row names the configuration and the line, and never shows the text of the line. Open that configuration with `ze config edit <name>` and type `discard saved all`, which asks before it removes anything. The row is a warning when the line can be a good setting of an external plugin whose settings Ze does not know, because no daemon runs or the plugin did not start. It names the plugin: start Ze with that plugin working and run `ze show doctor` again, before you remove anything <!-- source: internal/component/cli/doctor_check.go -- checkUnreadableDrafts --> |
| `doctor-config-reference` | A BGP filter chain names an undefined filter, or a filter that the plugin it names does not serve in that direction. A reference to a plugin that is not compiled into Ze is checked when that plugin starts, not here. Open the file with `ze config edit <file>` and correct the reference or define the intended policy. If doctor could not build the policy namespace, `ze config validate <file>` reports the load error. <!-- source: internal/component/bgp/config/filter_reference_doctor.go -- filterReferenceDoctorCheck --> |
| `doctor-config-bgp-peer` | The BGP configuration was rejected. Use the correction supplied by the peer validator. For errors that name only the offending setting, open the named configuration in the editor. <!-- source: internal/component/bgp/config/doctor_checks.go -- doctorCheckBGPPeerConfig --> |
| `doctor-bgp-peer-incomplete` | The named peer lacks a required address or AS, or uses a dynamic address in a static peer definition. Enter the editor command in the finding and commit. <!-- source: internal/component/bgp/config/config_findings_doctor.go -- doctorCheckBGPPeerComplete --> |
| `doctor-bgp-peer-in-dynamic-range` | The address of the named single peer is inside the range of the named dynamic group. A commit and a reload refuse it, and `ze start` stops with the refusal. Delete the peer with the editor command in the finding, or change the member of the range that the finding names, and commit. <!-- source: internal/component/bgp/config/register_peer_in_range_doctor.go -- doctorCheckBGPPeerInDynamicRange --> |
| `doctor-bgp-created-peer-removed` | A confirmed commit was reverted or aborted, or a reload was rejected, and the range of a dynamic group in the earlier configuration contains the address of a peer that `create bgp peer` added. Ze removed the peer, and the group accepts the neighbor. The peer stays removed. The event names the peer, the group and the range, and gives the command that creates the peer again. To run the peer again, change the range so that it leaves the address out, commit, and create the peer again. <!-- source: internal/component/bgp/reactor/created_peer_in_range.go -- reportYieldedPeers --> |
| `doctor-bgp-peers-not-started` | The daemon is running, but the named peers are waiting because a configured family has no loaded decoder. Correct the family or load its decoder, then commit. <!-- source: internal/component/bgp/reactor/register_doctor_runtime.go -- peersNotStartedFinding --> |
| `doctor-bgp-md5` | This Ze platform cannot install the peer's configured TCP MD5 key. Run the authenticated peering on Linux and check the same file there with `ze doctor config <file>`. <!-- source: internal/component/bgp/config/doctor_checks.go -- md5Unsupported --> |
| `doctor-bgp-bfd-strict-without-engine` | The listed peers wait for BFD, but the configuration has no BFD engine. In the configuration editor, run `set bfd enabled true` and commit. <!-- source: internal/component/bgp/config/bfd_strict_doctor.go -- checkBFDStrictHasEngine --> |
| `doctor-bgp-listener-down` | Inside the daemon only: BGP does not accept connections on the named local address and port. The message gives the cause and the check to run on the host. When it says that BGP waits, the address is configured and not usable yet, because VPP is still starting or IPv6 duplicate address detection still runs. The listener then opens by itself and the finding clears. If it stays, look at the interface with `ze show interface`. <!-- source: internal/component/bgp/reactor/doctor_live.go -- liveReactorFindings --> <!-- source: internal/component/bgp/reactor/listen_wait.go -- listenerWait.message --> |
| `doctor-bgp-peer-awaits-address` | Inside the daemon only: a BGP peer has waited for more than one minute because no interface has its `connection local ip`. The message names the peer, the address and the time when the wait started. The peer starts by itself when the address is there. See [A peer whose local address is absent](../bgp-peering/index.md#a-peer-whose-local-address-is-absent) |
| `doctor-bgp-neighbor-table` | BGP cannot read the IPv6 neighbor table to obtain a next hop's link-local address. The message identifies the missing component or kernel backend. After correcting it, check the table with `ze show neighbor ipv6`. <!-- source: internal/component/bgp/config/neighbor_table_doctor.go -- checkBGPNeighborTable --> |
| `doctor-bgp-learned-export-no-policy` | An internal BGP peer has a selecting owner and no export policy. Ze withholds learned routes and allows local announcements. Add an export policy and commit. <!-- source: internal/core/diagnostic/codes.go -- CodeDoctorBGPLearnedExportNoPolicy --> |
| `doctor-bgp-router-id-shared` | Two neighbors in one AS use the same router-id, and Ze accepted both. When both are one router, run `set bgp session allow-shared-router-id true` and commit. When they are two routers, change the router-id of one. <!-- source: internal/component/bgp/reactor/routerid_unique.go -- warnRouterIDShared --> |
| `doctor-bgp-op-queue-full` | A peer's route operation queue filled and Ze dropped an announcement, withdrawal, teardown, or route-refresh marker. The fix names the live-reloadable `behavior { op-queue-size }` setting to raise the limit. <!-- source: internal/component/bgp/reactor/peer.go -- raiseOpQueueFull --> |
| `doctor-bgp-gr-marker` | BGP failed to reserve, prepare, or consume its local Graceful Restart marker. Failed preparation refuses restart, reboot, or restore and keeps Ze running. When startup cannot read the marker, BGP starts without restart flags. When it read the marker and could not save that it was used, BGP sets the Restart State bit alone. <!-- source: internal/component/bgp/reactor/doctor_codes.go -- CodeDoctorBGPGRMarker --> |
| `doctor-bgp-atomic-aggregate-policy` | A BGP import or export policy changed a marked route's destinations or stripped `ATOMIC_AGGREGATE`, so Ze refused the policy result. Edit the filter to keep the marker and original routes, then commit. <!-- source: internal/component/bgp/reactor/filter_atomic_diagnostic.go -- codeAtomicAggregatePolicy --> |
| `doctor-bgp-srv6-sid-unresolvable` | One or more Adj-RIB-In routes carry an SRv6 Service SID with no covering IPv6 locator route in Loc-RIB. Ze excludes them from best-path selection until resolved (RFC 9252). <!-- source: internal/component/bgp/plugins/rib/doctor_codes.go -- codeDoctorBGPSRv6SIDUnresolvable --> |
| `doctor-bgp-rib-table-full` | The BGP RIB has no room for the attributes of routes that it received, sent or made from another route. The message says which routes, and what to do. Ze does not use a refused route, and removes the older route that it replaces. Make the peer send fewer routes, then reset its session with `ze request peer <peer> teardown 4`. `ze show metrics pool` shows which table is full. <!-- source: internal/component/bgp/plugins/rib/doctor_codes.go -- codeDoctorBGPRIBTableFull --> |
| `doctor-bgp-rib-long-read` | One read of the BGP RIB has lasted for more than 30 seconds, so the attributes of withdrawn routes stay in memory. Routes stay correct. The finding goes when the read ends. When it does not go, restart the `bgp-rib` plugin and report a defect of Ze. <!-- source: internal/component/bgp/plugins/rib/doctor_codes.go -- codeDoctorBGPRIBLongRead --> |
| `doctor-bgp-adj-rib-in-store-full` | The store of received routes has no room for routes of the named peer, so other peers do not get them from a replay. Make the peer send fewer routes, then reset its session with `ze request peer <peer> teardown 4`. <!-- source: internal/component/bgp/plugins/adj_rib_in/register_doctor_codes.go -- codeDoctorBGPAdjRIBInStoreFull --> |
| `doctor-bgp-aggregate-suppressed` | A prefix under `bgp aggregate` has contributing routes, and Ze cannot form the aggregate from them, for example because their MULTI_EXIT_DISC values differ. Ze announces no route for it. The finding names the prefix and the reason, and clears when the aggregate is created or its rule is removed. <!-- source: internal/component/bgp/plugins/rib/aggregate_report.go -- aggregateSuppressedDoctorCheck, runAggregateReports --> |
| `doctor-srv6-forward-frag-unavailable` / `doctor-srv6-forward-frag-unknown` | Warning: the kernel FIB does not fragment oversized DF-clear IPv4 packets before SRv6 seg6 encapsulation (`CONFIG_IPV6_SEG6_FORWARD_FRAG`), or the probe failed to determine support. <!-- source: internal/plugins/fib/kernel/register_doctor_codes.go -- codeDoctorSRv6ForwardFragUnavailable, codeDoctorSRv6ForwardFragUnknown --> |
| `doctor-bgp-mup-locator-mismatch` / `doctor-bgp-mup-locator-unresolved` | A received BGP-MUP DSD or ISD route failed IS-IS locator-originator validation (`mismatch`, treated as withdrawn). Or the IGP locator originator was not resolved (`unresolved`, kept unverified). <!-- source: internal/component/bgp/plugins/nlri/mup/codes.go -- codeDoctorBGPMUPLocatorMismatch, codeDoctorBGPMUPLocatorUnresolved --> |
| `doctor-tls-*` | TLS cert existence, expiry, validity |
| `doctor-plugin-missing` | Plugin binary on PATH |
| `doctor-plugin-shell-missing` | The shell an external plugin is started with. Ze runs the `run` string as `/bin/sh -c <run>`, so a host with no shell, such as a gokrazy appliance image, starts none of them <!-- source: internal/component/plugin/doctor/check_shell.go -- diagnosePluginShell --> |
| `doctor-plugin-setup-failed` | A plugin's setup step recorded a failure: an error when the failure stops ze starting, a warning when the plugin runs degraded. The fix is the remedy the failure names, else `ze show plugin list` <!-- source: internal/component/plugin/doctor/check_setup.go -- checkPluginSetup --> |
| `doctor-plugin-fatal-stop` | The last stop of ze was a plugin whose failure policy is `fatal`, or a boot ze refused: the plugin, what happened and when, read from the record the stop left <!-- source: internal/component/plugin/doctor/check_lifecycle_local.go -- checkPluginFatalStop --> |
| `doctor-plugin-schema-refused`, `doctor-plugin-schema-undeclared` | The last start of ze was refused for an external plugin's YANG: a module it declared that ze refused (config, command or rpc), or a configuration section of a plugin that gave ze no schema. The row names the time, the plugin and the cause, read from the same record, and its fix is the one the refusal named <!-- source: internal/component/plugin/doctor/check_lifecycle_local.go -- schemaRefusedRow --> |
| `doctor-build-registration-unheld` | The last start of ze was refused because this ze was built wrong: a YANG module compiled into it names a validator or a reference source no package in it registers. The row names the time, the module and the name, read from the same record; the config is not at fault <!-- source: internal/component/plugin/doctor/check_lifecycle_local.go -- buildRegistrationUnheldRow --> |
| `doctor-plugin-stop-cleanup-late` | A warning: the last stop went on before a plugin finished its cleanup, so state that plugin installs may remain. The fix searches the log up to that stop <!-- source: internal/component/plugin/doctor/check_lifecycle_local.go -- cleanupLateRow --> |
| `doctor-plugin-autoload-unresolved` | A plugin the config loads needs a plugin this build does not carry, so ze would refuse to start; the row carries the refusal ze would give <!-- source: internal/component/plugin/doctor/check_lifecycle_local.go -- checkPluginAutoload --> |
| `doctor-plugin-no-dataplane-writer` | The config loads a plugin whose routes need a data-plane writer (static, bgp-epe) and no plugin programs the data plane the config selects, this build was compiled without it, or Ze could not read which data plane the config selects, so ze would refuse to start or reload; an explicit `fib { ... }` block is never reported <!-- source: internal/component/plugin/doctor/check_dataplane_writer.go -- dataPlaneWriterRows --> |
| `doctor-plugin-removal-unrecovered` | A plugin a refused reload removed could not be restored and stays removed; `ze request reload` retries it <!-- source: internal/component/plugin/doctor/check_reload_records.go -- removalUnrecoveredRows --> |
| `doctor-plugin-capabilities-not-restored` | A refused reload could not restore the plugins' capability declarations, so a BGP OPEN may carry what it declared; kept until a reload commits <!-- source: internal/component/plugin/doctor/check_reload_records.go -- capabilitiesNotRestoredRows --> |
| `doctor-audit-record-failed` | The audit log's last write failed (file, error, time, count); the records stay in memory until a write lands <!-- source: internal/component/doctor/checks_audit.go -- auditRecordFailedRow --> |
| `doctor-plugin-stopped` | Inside the daemon only (`show doctor`): each configured plugin that is not running, with why (its failure policy after an exit, the respawn limit, a failed restart, a failed startup handshake), the exit status, since when, and whether peers wait on its OPEN check or a stopped predecessor still owes cleanup. An ended generation with no successor retires its slot and registrations (keeping per-peer OPEN-policy declarations when peers depend on its OPEN check) while keeping this stop record. An error, fixed by `ze request plugin restart <name>` <!-- source: internal/component/plugin/doctor/checks_runtime.go -- checkPluginStopped, pluginStoppedRow --> <!-- source: internal/component/plugin/server/failure_policy.go -- retireEndedGeneration --> |
| `doctor-plugin-command-not-registered` | Inside the daemon only: a command a running plugin declared was refused because another plugin, or a builtin, owns the name. A warning naming both, fixed by removing or renaming one of them <!-- source: internal/component/plugin/doctor/checks_delivery.go -- commandRefusalRows --> |
| `doctor-plugin-subscription-dropped` | Inside the daemon only: a plugin's event subscriptions were dropped (unknown namespace, no default namespace, ready parameters that did not parse), so it receives none of those events. An error <!-- source: internal/component/plugin/doctor/checks_delivery.go -- subscriptionDropRows --> |
| `doctor-plugin-delivery-disagreement` | Inside the daemon only: a participant's `bus` delivery filter and the messages a plugin declared do not meet, so the event is never delivered. A warning per finding, fixed by the `bus` filter change it names <!-- source: internal/component/plugin/doctor/checks_delivery.go -- deliveryDisagreementRows --> |
| `doctor-plugin-claim-unbacked` | Inside the daemon only: an exclusive role is claimed and no claimant runs, so nobody performs it. An error naming the role and the claimants <!-- source: internal/component/plugin/doctor/checks_delivery.go -- unbackedClaimRows --> |
| `doctor-plugin-poststartup-undelivered` | Inside the daemon only: a running plugin's post-startup callback failed, so the work it starts after startup never ran. An error, fixed by `ze request plugin restart <name>` <!-- source: internal/component/plugin/doctor/checks_delivery.go -- postStartupRows --> |
| `doctor-plugin-panic` | Inside the daemon only: a plugin failed to apply an event, or an engine event handler panicked and was recovered. An error naming the plugin, or the handler's namespace and event type, and the first error <!-- source: internal/component/plugin/doctor/checks_delivery.go -- panicRows --> |
| `doctor-plugin-delivery-failed` | Inside the daemon only: in the last five minutes, event batches failed with no caller waiting, took over 500 ms, or caused queue-ceiling backpressure waits. A warning names the counts, slowest batch, backpressure waits, and last error <!-- source: internal/component/plugin/doctor/checks_delivery.go -- deliveryFailedRows --> |
| `doctor-plugin-unreachable` | Inside the daemon only: a running plugin's doctor check failed, was not checked because the plugin did not answer in time, or expired in the 16-slot worker queue after 5 seconds. Fix: `ze request plugin restart <name>`. For a plugin that answers, but too slowly for all its checks to run in 10 seconds: `ze show system goroutines \| limit plugin <name>` <!-- source: internal/component/doctor/cmd/show.go -- collectDoctorChecksWithTimeouts --> |
| `doctor-dataplane-drift` | Inside the daemon only: a registered dataplane drift checker (`firewall`, `fib-kernel` for IP routes and MPLS labels, `fib-vpp` for IP routes and MPLS labels, `interface`, or `ipsec`) detected intent-versus-actual divergence or failed to read live dataplane state. Fix: `ze show system drift` <!-- source: internal/core/drift/register.go -- CodeDoctorDataplaneDrift, checkDataplaneDrift --> |
| `doctor-command-handler-hung` | Inside the daemon only: a built-in operator command handler exceeded its 60-second execution deadline and did not return. Fix: `ze show system goroutines \| limit mode blocked` <!-- source: internal/component/plugin/dispatch/command_timeout.go -- invokeHandlerBounded --> |
| `doctor-daemon-stall-detected` | Inside the daemon only: the always-on liveness watchdog detected scheduler wake-up drift past 5 seconds or a stalled subsystem probe (such as `config-tx-lock` held past 45 seconds or active hung command handlers). Fix: `ze show system watchdog` <!-- source: internal/core/watchdog/doctor_codes.go -- CodeDoctorDaemonStallDetected --> |
| `doctor-internal-defect` | Inside the daemon only: a task boundary (`taskguard`), around network input or a command handler, recovered a panic, or an internal BGP buffer or encoder defect occurred. The affected unit ends while Ze keeps running. Inspect with `ze show crashes` or `ze show errors`. <!-- source: internal/core/taskguard/guard.go -- Guard.record --> |
| `doctor-plugin-enricher-unavailable` | Inside the daemon only: a plugin's `show` enricher failed to register or its last call failed, so the command answers without its field. A warning naming plugin, command and key, and one counting the failing enrichers past the 16 listed <!-- source: internal/component/plugin/doctor/checks_delivery.go -- enricherRows --> |
| `doctor-plugin-config-unapplied` | Inside the daemon only: a running plugin was not told its last transaction committed, so it keeps that transaction's undo set. A warning naming the transaction and the daemon's last one, fixed by `ze request plugin restart <name>`: a reload of an unchanged config tells no plugin anything <!-- source: internal/component/plugin/doctor/checks_delivery.go -- configUnappliedRows --> |
| `doctor-hub-managed-collision` | A `bus/hub/server` block declares managed clients on the address the bus acceptor binds, so its managed listener cannot bind and its clients are refused <!-- source: internal/component/plugin/doctor/check_managed_listener.go -- diagnoseManagedListener --> |
| `doctor-managed-chain-drift` | Fleet (Experimental). Inside the daemon (`show doctor`): a managed client and its hub disagreed on their SHA-1 configuration hash chain and both diff resync and full configuration replay failed to converge (`managed-chain-drift` on the hub, `managed-client-chain-drift` on the client) <!-- source: internal/component/plugin/doctor/check_managed_runtime.go -- checkManagedChainDrift --> <!-- source: internal/component/managed/doctor.go -- checkManagedChainDrift --> |
| `doctor-managed-chain-unreadable` | Fleet (Experimental). A persisted managed configuration hash chain key (`meta/managed/chain-state` on a client via post-config `managed-chain`, or `meta/managed/client/<name>/chain` on a hub via runtime `managed-chain-unreadable`) failed storage read, write, or strict JSON decode; healed on the next confirmed full replay <!-- source: internal/component/managed/doctor.go -- checkManagedChain --> <!-- source: internal/component/plugin/doctor/check_managed_runtime.go -- checkManagedChainUnreadable --> |
| `doctor-managed-task-write-failed` | Fleet (Experimental). Inside the daemon (`show doctor`): a hub fleet task store write under `meta/fleet/task/` failed; ongoing operations continue with affected task records marked not saved (`managed-task-write` on the hub, fixed by `ze show data check`) <!-- source: internal/component/plugin/doctor/check_managed_runtime.go -- checkManagedTaskWrite --> |
| `doctor-managed-task-corrupt` | Fleet (Experimental). Persisted hub fleet task headers, target pages, answers, or high-water mark keys failed startup read, byte bound, or strict JSON validation and were skipped while healthy task records remained readable; invalid marks switch new task numbering to random identifiers (`managed-task-corrupt` on the hub, fixed by `ze show data check`) <!-- source: internal/component/plugin/doctor/check_managed_runtime.go -- checkManagedTaskCorrupt --> |
| `doctor-managed-relay-profile-invalid` | Fleet (Experimental). The `relay-profile` of a `bus hub client` block is empty, is a name Ze reserves, has more than 256 bytes or a character that does not print, or names no authorization profile, so the hub can run no command on this device. An error, fixed by `set bus hub client <name> relay-profile read-only` or by naming another profile. On a managed device the fix is made on the hub, with `ze config edit client-<name>.conf` <!-- source: internal/component/managed/relay_profile.go -- checkRelayProfile --> |
| `doctor-service-executable` | Installed systemd unit `ExecStart` points to an executable ze binary, and every `ExecReload` program exists and is executable |
| `doctor-service-user` / `doctor-service-group` | User/group referenced by installed `ze.service` exists |
| `doctor-service-stop` | The stop settings systemd applies to the installed `ze.service` (`systemctl show -p TimeoutStopUSec -p KillMode`, drop-ins included) give ze its whole stop: a timeout of at least 90 s (60 s drain ceiling plus 30 s teardown) and `KillMode=mixed`. A host with no `systemctl` is told it does not run systemd and that the unit file is stale; any other failed query carries systemctl's own error <!-- source: internal/plugins/systemd/doctor.go -- checkServiceStop, stopQueryFailure --> |
| `doctor-service-restart` | The effective systemd policy preserves clean stop, intentional restart and failure recovery: `Restart=on-failure`, `SuccessExitStatus=75`, `RestartForceExitStatus=75` and no restart-prevention override. Missing or unreadable policy is a warning with the query or reinstall command that resolves it <!-- source: internal/plugins/systemd/doctor.go -- checkServicePolicy, checkServiceRestartOutput --> |
| `doctor-ssh-hostkey-missing` | The SSH host key is not in Ze's store (the server makes one at its first start), a configured host certificate is in neither the store nor on disk, or doctor could not look. A `host-key` in a folder that is not the one of the store is an error, because SSH cannot start with it: the fix is `delete environment ssh host-key` |
| `doctor-ssh-login-mode-invalid` | `environment ssh login-mode` or `ze.ssh.login-mode` names no mode, so plain SSH logins open operational instead of the mode asked for. A warning naming the value and the fix <!-- source: internal/component/ssh/login_mode.go -- checkSSHLoginMode --> |
| `doctor-monitor-session-failed` | Inside the daemon only: a monitor started from an interactive SSH or `ze cli` session failed after its operator could no longer see it (its `\| save` files not written once the monitor was stopped, its error arriving after the stop, or its `.ze-save-` temporary files not removed). An error event, at most one per minute, fixed by reading `ze show log recent \| limit level warn \| limit component ssh` <!-- source: cmd/ze/hub/register_ssh_monitor_diagnostic.go -- raiseMonitorSessionFailed --> |
| `doctor-listen-unavailable` | A configured address and port that Ze cannot open. A listener in a [network instance](../network-instances/index.md) is tried in that instance, and the message names the instance <!-- source: internal/component/doctor/checks_listener.go -- probeListener, listenerProbeFinding --> |
| `doctor-listener-set-unknown` | The listen addresses to check cannot be derived: the YANG schema built into ze failed to load, so no web, SSH, gNMI or API listener was checked. An error, because it means an incomplete ze binary <!-- source: internal/component/doctor/checks_listener.go -- collectSchemaListeners, listenerSetUnknown --> |
| `doctor-service-not-started` | Inside the daemon only: a service, one listener entry of a service, or a named definition ze left out at start, with why and the fix <!-- source: cmd/ze/hub/service_not_started.go -- checkServicesNotStarted -->. A log line carries the same code when an incomplete ze build declares no default for the `ip` or `port` a listener omits; write both on the entry, or install a complete ze build <!-- source: internal/component/config/loader_extract.go -- completeServerEntry, extractServerList --> |
| `doctor-iface-missing` / `doctor-iface-down` | Interface existence and state |
| `doctor-iface-selector-unmatched` / `doctor-iface-selector-ambiguous` | A `mac { match }` selector names no device, or several |
| `doctor-iface-mac-override-by-name` | An ethernet overrides its MAC but binds by name, so the address lands on whichever device holds that name |
| `doctor-disk-space` | Partition free space (<5%) |
| `doctor-storage-not-grown` | On an appliance, the persistent storage is smaller than its disk: the system was not installed by the installer, or the growth failed at install. A warning naming the device and both sizes, fixed by `ze request system storage grow`. Also a warning with `show host \| storage` when the sizes cannot be read <!-- source: internal/plugins/host-cmd/cmd/storage_grown_doctor.go -- checkStorageGrown --> |
| `doctor-dns-resolver` | Name server reachability (queries each server directly through Ze's DNS client, never `/etc/resolv.conf`) <!-- source: internal/component/config/system/doctor.go -- dnsServerResponds --> |
| `doctor-dns-no-server` | Inside the daemon (`show doctor`): one or more features need DNS resolution, but no usable DNS server is configured or learned (lists up to 16 waiting names and counts the rest). Gives the exact `system name-server` / `system dns-source` fix, or the 5-line fleet-frozen fix on a managed client, and clears once a usable server is selected <!-- source: internal/component/config/system/dns_no_server.go -- checkDNSNoServer, DNSNoServerDiagnostic --> |
| `doctor-log-syslog-pending` | Inside the daemon (`show doctor`): a configured remote `system log syslog host` awaits DNS resolution, its named `network-instance` VRF device (`SyslogPendingDevice`), or connection; entries wait in the bounded `system log buffer` (`show log recent \| limit state pending`) and flush per host in chronological order once online or when `vrffollow` wakes on device creation. Clears once connected and flushed <!-- source: cmd/ze/hub/log_syslog_pending.go -- checkLogSyslogPending, syncSyslogPendingReports --> <!-- source: internal/core/slogutil/syslog.go -- SyslogPendingDevice, WakePendingSyslogInstance --> |
| `doctor-log-syslog-restart` | Inside the daemon (`show doctor`, log warning, and SSH/web commit answers): `system log syslog` changed while Ze runs, so active loggers and forked plugins still send to the boot-time targets until restart (`run request restart`). Clears after restart or reverting the config change <!-- source: cmd/ze/hub/log_restart_report.go -- checkLogSyslogRestart, reconcileLogSyslogRestartReport --> |
| `doctor-container-resolver-empty` | Inside the daemon (`show doctor`): a container started without `container instance NAME name-server` and with no usable non-loopback router DNS server, so its `/etc/resolv.conf` holds no `nameserver` line <!-- source: internal/plugins/container/network/doctor.go -- answerResolverEmpty, CodeDoctorContainerResolverEmpty --> |
| `doctor-*-unreachable` | External-service reachability probes that warn (never fail startup) when a configured peer is down: RADIUS admin (`doctor-radius-admin-unreachable`), RPKI cache (`doctor-rpki-unreachable`), BMP collector (`doctor-bmp-unreachable`), NTP (`doctor-ntp-server-unreachable`), management hub (`doctor-hub-unreachable`) <!-- source: internal/component/managed/doctor.go -- checkHubReachable / doctor-hub-unreachable --> |
| `doctor-bmp-receiver-not-listening` | An `environment bmp server` address that Ze cannot listen on, with the answer of the system. Inside the daemon it is an error. In `ze doctor` with no daemon, an address already in use is a warning, because a running Ze can hold it, and every other refusal is an error <!-- source: internal/component/bgp/plugins/bmp/doctor_receiver.go -- checkBMPReceiverListen, receiverNotListening --> |
| `doctor-bgp-family-unstorable` | The configuration gives a peer an address family whose routes Ze cannot store. Inside the daemon, the row names the families the session negotiated <!-- source: internal/component/bgp/plugins/rib/doctor_config.go -- familyConfigDoctorCheck, checkConfiguredFamilies --> |
| `doctor-rpki-cache-down` | Inside the daemon only: an RPKI session group has no cache in sync. The row waits until a first attempt finishes or has run for more than one minute <!-- source: internal/component/bgp/plugins/rpki/doctor_runtime.go -- rPKIPlugin.runtimeDoctorCheck, firstAttemptSettled --> |
| `doctor-bgp-healthcheck-down` | Inside the daemon only: a healthcheck probe is down or timed out <!-- source: internal/component/bgp/plugins/healthcheck/doctor.go -- probeManager.runtimeDoctorCheck --> |
| `doctor-bgp-role-routes-dropped` / `doctor-bgp-role-mismatch` | Inside the daemon only: the RFC 9234 role checks dropped or suppressed routes in the last hour, or refused a session because the two roles do not fit <!-- source: internal/component/bgp/plugins/role/doctor_runtime.go -- roleRuntimeDoctorDeclarations, runtimeDoctorCheck --> |
| `doctor-clock-skew` | System clock vs configured `environment ntp` servers (>5 min), queried in order in each server's configured `network-instance` whether or not the NTP client is enabled, skipping servers without a usable `source-address`. With no server configured, asks nobody and emits no finding; no answer, or an answer the NTP client would refuse, also gives no finding <!-- source: internal/plugins/ntp/doctor_clock_skew.go -- checkClockSkew --> |
| `doctor-gtsm-kernel-state` | A BGP peer or dynamic group range with `connection ttl` (RFC 5082 GTSM) whose kernel state is short: inside the daemon (`show doctor`), the host route carrying hop limit 255, or a `ze_gtsm` term the daemon published (the listen-port drop or a related-ICMP drop), is missing from the kernel. The report names each missing term and the fix, a restart of Ze worded for this process (`sudo systemctl restart ze` only when ze runs under ze.service, otherwise `ze signal stop`, then a start the way ze was started), because a reload leaves an unchanged peer set alone. When the kernel refused the host route, the report names the cause and the `ip` command that shows it: correct the cause, and Ze tries again at the next commit that changes a BGP peer. A route that Ze could not write again is reported in the same way, because its next hop can be old. A link-local peer that no rule protects, because it names no interface or an index that no interface had, is reported with the fix `ip link show`. So is the range of a dynamic group whose link-local `local ip` has such an index. It also reports an update of the `ze_gtsm` rules that the kernel refused, so older rules can still apply, a host route the kernel still holds that no peer needs, and state of an earlier run that Ze could not read or remove. When a reload removed `bgp`, a restart does not remove that state, so the fix is the `ip route` or `nft delete table` command that does. When a configuration restore holds the change back, the fix is to look again after it. In `ze doctor`, before a start, the kernel resolves no route to the peer, so that route cannot be installed at apply <!-- source: internal/component/gtsm/doctor.go -- checkKernelState, installedStateDiagnosticsForInstances, missingPiecesDiagnostic, unsettledDiagnostics, leftStateDiagnostic --> <!-- source: internal/component/gtsm/doctor_route.go -- refusedRouteDiagnosticInInstance, failedMoveDiagnosticInInstance --> |
| `doctor-wireguard-access-missing` | A WireGuard interface configures `allow-from` or `deny-from`, but the reserved `ze_wireguard_source_access` table, chain, term, or set enforcing that list is missing from the kernel firewall readback (or cannot be read). Fix: restart Ze or run `ze config validate` as reported <!-- source: internal/component/firewall/plugins/wireguard/doctor.go -- checkWireguardAccessTable, doctorWireguardAccessMissingCode --> |
| `doctor-vpp-unreachable` | VPP API socket (Linux) |
| `doctor-vpp-version` | VPP version compatibility (Linux) |
| `doctor-vpp-process` | Ze cannot prove that the VPP process is its own, or cannot record a start of VPP. The usual cause is a kernel older than Linux 6.9 ([VPP prerequisites](../vpp/index.md#system-prerequisites)). The other causes are: Ze cannot read or store its files in `/run/ze-vpp`, and `df -h /run` shows if that is full; an earlier Ze left a VPP running that Ze has to end and cannot, or whose state it cannot tell; the start record of Ze's own running VPP cannot be read; or the user of Ze may not write `/run/ze-vpp/start.lock`. Fix: run the command that the message gives, and Ze goes on by itself. Do not delete `start.lock` while a VPP runs <!-- source: internal/component/vpp/process_peer_doctor.go -- checkProcessPeerWithProbe --> <!-- source: internal/component/vpp/modulecheck.go -- settleModuleCheck --> <!-- source: internal/component/vpp/runningvpp.go -- cannotEnd, unknownOldVPP, unrecordedVPP --> <!-- source: internal/component/vpp/startcommand.go -- lockRefusal --> |
| `doctor-vpp-memory-refused` | VPP cannot start, because this host does not let programs run from memory. Fix: the message gives the command for the cause, such as `sudo sysctl -w vm.memfd_noexec=1` ([VPP guide](../vpp/index.md#when-vpp-does-not-start)) <!-- source: internal/component/vpp/memorystart.go -- memoryStartRefusal --> |
| `doctor-vpp-memory-short` | VPP cannot start, because the host has no memory left for its files. The message says how much they need. Fix: free memory, `set vpp plugins dpdk false` when no DPDK card is configured, or a higher memory limit of the service <!-- source: internal/component/vpp/memorystart.go -- memoryShortRefusal --> |
| `doctor-vpp-module-missing` | The message says which of two cases it is. "VPP is not used", an error: VPP did not load a plugin, a crypto engine or a driver that Ze gave it, so Ze stopped it and tries again. Fix: go back to [the previous Ze release](../self-update/index.md#rollback), and report the names in the message. "VPP runs without", a warning: VPP was started before the configuration enabled a plugin, and stays in use without it. Fix: at a quiet time, run the command that the message gives. It restarts VPP, which loads the plugin, and stops the traffic through VPP until it is back. When the firewall needs the plugin, Ze restarts VPP by itself <!-- source: internal/component/vpp/modulecheck.go -- checkVPPModules --> <!-- source: internal/component/vpp/absentplugins.go -- absentPluginsNotice, absentPluginFindings --> <!-- source: internal/component/vpp/runningvpp.go -- replaceForPlugins --> |
| `doctor-vpp-not-checked` | Warning: Ze restarted, found VPP running, and has no record that it can read of what that VPP was given. VPP stays in use, because it may be forwarding. Fix: at a quiet time, `sudo systemctl restart ze-vpp@<release>.service`, or `ze request restart` without systemd. The restart checks VPP, and stops the traffic through VPP until it is back <!-- source: internal/component/vpp/modulecheck.go -- notCheckedNotice --> <!-- source: internal/component/vpp/runningvpp.go -- vppRestartCommand --> |
| `doctor-vpp-outside-unit` | Inside the daemon only, warning: on a host with systemd, Ze's own VPP runs outside `ze-vpp@<release>.service`. Ze uses it while it is healthy, and its settings may be out of date. Until it runs in its unit, Ze refuses a commit that disables VPP or changes a setting that VPP reads at its start. Fix: at a quiet time, run the command that the message gives. It ends that VPP and then starts the unit, and stops the traffic through VPP until it is back. To restart the unit alone does not end that VPP <!-- source: internal/component/vpp/process_identity.go -- formatOutsideUnitDiagnostic --> <!-- source: internal/component/vpp/runningvpp.go -- moveIntoUnitCommand --> <!-- source: internal/component/vpp/stopforcommit.go -- prepareVPPStopForCommit --> |
| `doctor-vpp-lcp-plugin`, `doctor-vpp-lcp-netns` | The running VPP lacks `linux_cp_plugin.so`, or its Linux devices are in a network namespace that Ze does not run in. BGP then cannot use the addresses of VPP interfaces ([VPP guide](../vpp/index.md#how-the-two-halves-fit-together)) <!-- source: internal/plugins/iface/vpp/doctor.go -- checkVPPLCPPlugin, checkVPPLCPNetns --> |
| `doctor-vpp-lacp`, `doctor-vpp-wireguard` | An `802.3ad` bond or a WireGuard interface is configured on VPP, and `vpp plugins lacp` or `vpp plugins wireguard` is not `true` <!-- source: internal/plugins/iface/vpp/doctor.go -- doctor-vpp-lacp, doctor-vpp-wireguard --> |
| `doctor-vpp-pppoe-plugin`, `doctor-vpp-pppoe-policer-plugin` | VPP PPPoE forwarding requires `pppoe_plugin.so` (with Ze's retained API patches) and `policer_plugin.so` loaded in VPP, verified by comparing the live VPP binary API table against Ze's generated `pppoe` and `policer` messages (`ze show doctor`, `ze show diagnostic <code_>`) <!-- source: internal/component/l2tp/plugins/pppoe-vpp/startup.go -- registerStartup, registerPolicerStartup --> |
| `doctor-vpp-dpdk-left-bound` | Warning: a configured network card is still bound to `vfio-pci` while VPP is stopped. Fix: `echo <pci> \| sudo tee /sys/bus/pci/drivers/vfio-pci/unbind` <!-- source: internal/component/vpp/doctor_dpdk_linux.go -- checkVPPDPDK --> |
| `doctor-iface-vpp-name-map-empty`, `doctor-iface-vpp-dad-inactive` | Inside the daemon only: Ze is connected to VPP and could not list its interfaces (error), or VPP does not check new IPv6 addresses for duplicates (warning). Fix: `ze request plugin restart interface` <!-- source: internal/plugins/iface/vpp/doctor_runtime.go -- checkIfaceVPPNameMap, checkIfaceVPPDAD --> |
| `doctor-fib-vpp-no-writer` | Inside the daemon only: `fib-vpp` runs and cannot write routes to VPP, for a reason other than an unreachable VPP <!-- source: internal/plugins/fib/vpp/doctor_no_writer.go -- noWriterDoctorFindings --> |
| `doctor-firewall-vpp-orphan-nat`, `doctor-traffic-vpp-orphan` | Inside the daemon only, warning: NAT mappings, or policers and classify tables, that Ze made and no longer uses are left in VPP. Fix: restart Ze <!-- source: internal/plugins/firewall/vpp/nat_doctor_linux.go -- checkFirewallVPPOrphanNAT --> <!-- source: internal/plugins/traffic/vpp/doctor_linux.go -- checkTrafficVPPOrphan --> |
| Other VPP codes | The VPP guide explains them: [recovery and what Ze puts back](../vpp/index.md#after-vpp-restarts), [where VPP comes from](../vpp/index.md#where-the-vpp-program-comes-from), [a VPP that does not start](../vpp/index.md#when-vpp-does-not-start), [missing plugins](../vpp/index.md#plugins-loaded-for-the-firewall-and-tunnels) and [the host](../vpp/index.md#system-prerequisites) <!-- source: internal/component/vpp/register_doctor_codes.go -- doctorDiagnosticCodes --> |
| `doctor-vpp-lcp-pair` | A port, VLAN or tunnel of VPP gets no Linux device, so it forwards but BGP and SSH cannot use its addresses. The finding names the interface and the reason. A name VPP refuses, such as one over 15 characters, is found in the configuration, before an upgrade too, and is an error when a BGP neighbor has its local address there. The other reasons, such as a name that a Linux device already has, are warnings inside the daemon only. Fix: `ze show diagnostic doctor-vpp-lcp-pair` lists what to do for each reason <!-- source: internal/plugins/iface/vpp/doctor_lcp_config.go -- checkVPPLCPNames --> <!-- source: internal/plugins/iface/vpp/doctor_lcp_pair.go -- checkVPPLCPPairs --> |
| `doctor-vpp-host-routes` | Warning: a BGP neighbor is on no subnet of the configuration, and Linux gets no route to it, so the session does not come up over VPP. Fix: `set fib vpp`, `set fib kernel`, then commit <!-- source: internal/plugins/iface/vpp/doctor_lcp_config.go -- checkVPPHostRoutes --> |
| `doctor-fib-vpp-route-refused` | Inside the daemon only: `fib-vpp` refused a route whose table, or whose next hop's table, no route can name, or a route that names no table (shown as table 0). Fix: restart Ze. If it returns, `ze show plugin list` shows the external plugins, one of which publishes the route <!-- source: internal/plugins/fib/vpp/doctor_refused.go -- refusedRouteDoctorFindings --> |
| `doctor-fib-vpp-route-failed` | Inside the daemon only: VPP refused a route or its withdrawal, did not answer in time, or `fib-vpp` could not carry it out. VPP can then forward the prefix in another way than Ze's routes say, or drop it. The first 32 routes are named and the rest counted; `ze show fib vpp` lists them all with `skip-reason`. Fix: restart Ze, which sends every route again. If VPP refuses the route again, correct what the reason names <!-- source: internal/plugins/fib/vpp/doctor_reply_timeout.go -- routeFailureDoctorFindings --> |
| `doctor-fib-vpp-source-priority` | Inside the daemon only, warning: VPP kept running while Ze was upgraded, and still holds Ze's routes at the older priority, so a route Linux learned hides Ze's route for the same prefix. Fix: [restart VPP](../vpp/index.md#restarting-vpp-by-hand), on a systemd host with `sudo systemctl restart ze-vpp@<release>.service`. VPP stops forwarding until it is ready again <!-- source: internal/plugins/fib/vpp/doctor_source_order.go -- sourcePriorityDoctorFindings --> |
| `doctor-fib-vpp-linux-route` | Inside the daemon only, warning: a route typed by hand in Linux, a `blackhole`, `unreachable` or `prohibit` route included, hides Ze's route for the same prefix in VPP. The finding names the prefix, the VPP table, and whether VPP forwards by the Linux route or drops the traffic. Fix: `ip route del <prefix>`. A route that systemd-networkd or netplan writes must also leave that configuration, or it comes back. The finding also appears when VPP does not list its routes <!-- source: internal/plugins/fib/vpp/doctor_source_order.go -- linuxRouteDoctorFindings --> |
| `doctor-fib-p4-route-refused` | Inside the daemon only: `fib-p4` refused a route of a network instance, because it has one forwarding table. Fix: `set fib kernel`, `delete fib p4`, then commit. It also refuses a route that names no table. Fix: `ze show plugin list` shows the external plugins, one of which must send the route's `table-id` <!-- source: internal/plugins/fib/p4/doctor_refused.go -- refusedRoutes.findings --> |
| `doctor-module-missing` | Kernel modules (Linux) |
| `doctor-platform-detect` | Platform detection failure |
| `doctor-platform-unknown` | Unrecognized runtime platform |
| `doctor-platform-perm` | Gokrazy /perm not writable |
| `doctor-platform-container-ro` | Container with read-only root |

Exit code 0 means ready. Exit code 1 means at least one error-severity issue.

## Support Archive: `ze request support archive`

`ze request support archive` collects logs, configuration, state, and diagnostics into one `tar.gz` archive without external shell tools. It runs 20 static collection modules plus 10 live runtime modules (`log-ring`, `report`, `health`, `watchdog`, `bad-packets`, `drift`, `goroutines`, `event-ring`, `plugins`, and `reload-history`).

```
ze request support archive
ze request support archive --module config,routes,log-ring,watchdog
ze request support archive --exclude crashes
ze request support archive --since 1h
ze request support archive --sensitive --reason "ticket-1234"
ze request support archive '|' json
```

Secrets stay out by default unless `--sensitive` is passed. In the configuration, that covers each secret inside the text of a configuration template too, and the rest of the text stays readable. If Ze cannot load the configuration schema, the archive holds no configuration and says why. Local runs write `ze-support-<hostname>-<timestamp>.tar.gz` to disk and report `archive-path`. Remote runs over SSH, MCP, REST, or gRPC save the archive in the daemon store and return `archive-key`. Operators read the stored archive with `show data cat | limit key <key>`.
<!-- source: internal/component/support/register.go -- init -->
<!-- source: internal/component/support/sanitize.go -- maskedConfig -->
<!-- source: internal/component/support/runtime_collectors.go -- collectLogRing, collectReport, collectHealth, collectWatchdog, collectBadPackets, collectDrift, collectGoroutines -->
<!-- source: internal/component/plugin/server/support_modules.go -- registerSupportModules -->
<!-- source: internal/plugins/support/register.go -- init -->

## Runtime: `show health`

The health registry aggregates component status from the running daemon.

```
show health
show health | json
```

The `/health` HTTP endpoint returns the same data as JSON, with HTTP 503
when any component is `down`.

### Registered Components

| Component | What it monitors |
|-----------|-----------------|
| `bgp` | Session stuck, flap, EOR timeout warnings |
| `dhcp-client` | Present only while an interface asks for its address by DHCP. Degraded while one of them has none (`doctor-iface-dhcp-no-address`) <!-- source: internal/plugins/iface/dhcp/register.go -- init --> |
| `fib` | Sync failure, orphan routes, programming lag |
| `firewall` | Stale ze_* tables, chain drift vs config, a ze_* table the kernel lost, and an audit that could not read the kernel |
| `iface` | RX/TX error counter increases |
| `plugins` | Reports `down` whenever any configured plugin carries an active `doctor-plugin-stopped` warning (failure-policy exit, respawn-limit disable, failed restart, or failed startup handshake) <!-- source: internal/component/plugin/process/register.go -- init --> <!-- source: internal/component/plugin/process/stopped.go -- recordStoppedLocked --> |
| `vpp` | Present only while `interface { backend vpp; }` is the loaded backend. Down, with the socket path and `ze doctor` as the next step, when the vpp component is not running, the configured `vpp { api-socket }` does not exist, or it refuses connections <!-- source: internal/plugins/iface/vpp/health.go -- checkVPPHealth, vppHealthApplies --> |
| `ipsec` | IPsec SA state. Present only while the configuration holds a `vpn` block. Down when IPsec is configured and its IKE engine does not run <!-- source: internal/component/ike/engine/health.go -- ipsecHealthApplies, checkIPsecHealth --> |
| `pki` | Certificate expiry |
| `l2tp` | Present only while L2TP is configured (an `l2tp` block or an `environment l2tp server`, and no `l2tp enabled false`), or still runs after a reload removed it. Beside a `pppoe` block, an `l2tp` block alone does not count, because PPPoE shares its authentication and address pool: it counts with a server, or with a `relay` or `relay-realm` entry. Degraded with "subsystem not running" when L2TP is configured and does not run. <!-- source: internal/component/l2tp/health_applies.go -- healthApplies, l2tpConfigured --> Healthy means L2TP subsystem running, and every listener programming sessions into the kernel data plane. Degraded, with the reason and `ze doctor` to check the kernel modules, when the l2tp generic netlink family could not be resolved, `ze.l2tp.disable-kernel-dataplane` is set, or the platform is not Linux <!-- source: internal/component/l2tp/health.go -- checkHealth, dataPlaneHealth --> |
| `flow-export` | Exporter state and collector send errors |
| `report-bus` | Report bus registration |
| `configuration` | Present only while Ze runs an earlier configuration, because it refused the startup text or a newer release wrote it. Degraded, with the message of `ze doctor` (`doctor-config-rescue` or `doctor-config-downgraded`). A service that only the replaced text configures has no row of its own. Ends when a reload is accepted <!-- source: cmd/ze/hub/earlier_config_health.go -- runsEarlierConfig, checkEarlierConfigHealth --> |

<!-- source: internal/plugins/flowexport/health.go -- RegisterHealthCheck, checkFlowExportHealth; internal/core/report/register.go -- init -->
Each check completes within 1 second. Components report `healthy`, `degraded`,
or `down`. The overall status is the worst of all components. A component that
has nothing to measure on this host, such as `vpp` when another interface
backend is loaded, has no row at all rather than a `healthy` row nobody
measured.
<!-- source: internal/core/health/registry.go -- RegisterWhen, invokeCheck -->

### Demo: Tell an active warning from a past event

We’ll follow a warning from login to the affected neighbour. Then we’ll close a test connection and find the event in the router’s history.

[Download the asciicast recording](../../../../assets/demos/health-reports.cast?v=dd41be1b11) · [Plain-text transcript](../../../../assets/demos/health-reports.txt?v=0c1665e75e)

Recorded with Ze dev-26.51.50 on macOS and Linux using Ze recorder. Duration: 2 minutes 13 seconds.

```console
$ sshpass -e ssh ze-demo
Warning: stale-prefix-data has stale prefix data (updated 2024-01-01)
$ sshpass -e ssh ze-demo 'show health'
ipsec  down  ike engine not running
$ sshpass -e ssh ze-demo 'show warnings | limit source bgp'
bgp  prefix-stale  warning  127.0.0.2  ... 2024-01-01
$ sshpass -e ssh ze-demo 'request peer 127.0.0.2 teardown 4'
$ sshpass -e ssh ze-demo 'show errors | limit source bgp'
bgp  notification-sent  error  127.0.0.2  direction sent  code 6  subcode 4

Health reports aggregate component state. Warnings describe conditions that remain active and disappear when resolved. Errors retain discrete events. The login banner and filtered commands use the same report bus.
```


## Runtime: `show warnings` / `show errors`

The report bus surfaces individual anomalies:

- **Warnings** are state-based (raised when a condition exists, cleared when it
  resolves). Example: `doctor-bgp-session-stuck` clears when the peer reaches Established.
- **Errors** are event-based (recorded when something happens). Example:
  `fib-sync-failure` fires once per failed route install.

```
show warnings
show warnings | json
show errors
show errors | json
show warnings | limit source bgp
```

### Report Bus Codes

| Code | Source | Type | Trigger |
|------|--------|------|---------|
| `doctor-bgp-session-stuck` | bgp | warning | Peer non-Established >5 min |
| `doctor-bgp-session-flap` | bgp | warning | >3 transitions in 5 min |
| `doctor-bgp-eor-timeout` | bgp | warning | EOR incomplete after GR restart-time |
| `doctor-bgp-route-count-anomaly` | bgp | error | >50% prefix drop (min 100 prefixes) |
| `doctor-bgp-prefix-threshold` | bgp | warning | Prefix count at warning level |
| `doctor-bgp-prefix-stale` | bgp | warning | Prefix data >180 days old |
| `doctor-bgp-router-id-shared` | bgp | warning | A peer opened with a router-id that another peer of the same AS already used <!-- source: internal/component/bgp/reactor/routerid_unique.go -- warnRouterIDShared --> |
| `doctor-bgp-op-queue-full` | bgp | warning | Peer operation queue filled and dropped an operation. Fix names live-reloadable `behavior { op-queue-size }` <!-- source: internal/component/bgp/reactor/peer.go -- raiseOpQueueFull --> |
| `doctor-bgp-atomic-aggregate-policy` | bgp | error | Import or export policy altered a marked route's destinations or stripped `ATOMIC_AGGREGATE` <!-- source: internal/component/bgp/reactor/filter_atomic_diagnostic.go -- reportAtomicAggregatePolicyRefusal --> |
| `doctor-bgp-mup-locator-unresolved` | bgp-nlri-mup | warning | Received BGP-MUP DSD or ISD route kept unverified because its Prefix-SID locator originator was not resolved from IGP <!-- source: internal/component/bgp/plugins/nlri/mup/codes.go -- codeDoctorBGPMUPLocatorUnresolved --> |
| `doctor-bgp-mup-locator-mismatch` | bgp-nlri-mup | error | Received BGP-MUP DSD or ISD route treated as withdrawn because its next hop or ISD address did not match the proven IS-IS locator originator <!-- source: internal/component/bgp/plugins/nlri/mup/codes.go -- codeDoctorBGPMUPLocatorMismatch --> |
| `fib-sync-failure` | fib | error | Backend add/replace/delete failed, or `fib-kernel` refused a route change that names no table. The subject of a refused change is `<prefix> table 0`, nothing is retried, and the fix is in the external plugin that publishes the route (`ze show plugin list`) <!-- source: internal/plugins/fib/kernel/fibkernel.go -- refuseTablelessLocked --> |
| `doctor-fib-dummy-invalid-change` | runtime | warning | `fib-dummy` refused a route change with an invalid prefix, or one that names no table. Raised once for each reason. `ze show fib dummy \| counters` shows how many in `invalid-changes` <!-- source: internal/plugins/fib/dummy/register.go -- runFIBDummyPlugin --> |
| `fib-orphan` | fib | warning | Orphan routes swept at startup, one warning for each network instance: the subject is `sweep` for the default one and `sweep network-instance <name>` for the others |
| `fib-programming-lag` | fib | warning | Routes pending >30s |
| `doctor-fib-backup-not-programmed` | fib | warning | Installed routes hold a fast-reroute backup the kernel does not carry; the detail counts them. Cleared when none is left |
| `doctor-srv6-instance-route` | fib | warning | Routes with an SRv6 Service SID are in the table of a network instance, and the kernel does not answer that it has the Ze patch 0014-seg6-forward-ttl, so they are not installed. The detail counts them. The fix is `ze doctor`, which says what the kernel answers. Cleared when none is left <!-- source: internal/plugins/fib/kernel/srv6_instance.go -- reportSRv6InstanceLocked --> |
| `doctor-fib-flush-incomplete` | fib | error | `flush-on-stop` left Ze's routes in the kernel when fib-kernel stopped: a delete failed, the kernel still listed a flushed route, or the listing failed. The detail counts them and names the first; the fix is `ip route flush proto 250 table all; ip -6 route flush proto 250 table all`. Not in the `fib` health row |
| `doctor-fib-sweep-incomplete` | fib | error | The startup sweep found routes a previous run of Ze left in the kernel that no protocol announced again, and the kernel refused to delete one or more, or the kernel's routes could not be listed at startup, so nothing was swept. Each route left keeps forwarding towards a next hop nothing maintains. The detail counts the prefixes whose delete failed and names the first with the kernel's error, or carries the listing's error (operation `list`); the fix is `ip route show proto 250 table all; ip -6 route show proto 250 table all; ip route del <prefix> proto 250 table <table>`. Not in the `fib` health row |
| `doctor-iface-address-unattributed` | iface | error | The netlink monitor received an address for an interface it had not seen yet, and the kernel lookup of that interface failed, so Ze did not announce the address: its connected route is missing until the address changes. The subject is the address and the interface index, the detail carries the kernel's error; the fix is `ip -o addr show to <address>; ip addr del <address> dev <device>; ip addr add <address> dev <device>`. Raised once per lost address and never cleared, so not in the `iface` health row <!-- source: internal/plugins/iface/netlink/monitor_report_linux.go -- reportAddressUnattributed --> |
| `doctor-iface-state-unread` | iface | warning | An interface apply could not read a device's current state before it wrote its link settings, or a WireGuard device's keys and peers before it wrote them, so it wrote the configured values without knowing whether they were already in place. The subject is the device (`<device> wireguard` for a WireGuard read; on Linux that read needs CAP_NET_ADMIN, as the write does), the message carries the backend's answer; the apply reports any write that fails itself. The fix is `ze cli -c "show interface \| limit name <device> \| extensive"`. A backend that is not ready yet, or a device the read does not find by its name, raises nothing. A delegated address that could not be read back is a warning too, with the subject `<device> delegated address <address>`: Ze wrote it again. A warning that names `dhcp-auto` has no device: Ze could not list the interfaces, so it started no DHCP client. Cleared when a later apply reads that device's state <!-- source: internal/component/iface/config_apply_held.go -- linkFacts, logUnreadState, logUnreadStateAs, wireguardNeedsWrite --> |
| `doctor-instance-device` | iface | warning | Ze planned the return to the earlier config (an abort, the end of a confirmed commit, the undo of a refused reload) without a repair of the VRF devices of its network instances, because it could not read them or a device that Ze did not make was in the way. The subject is `network-instances`, the message names the device or the failed read, and the fix is the command for it, such as `ip link delete red`. The next commit that changes `network` or `interface` then makes a lost device again. Cleared when an interface apply finds no such device in the way <!-- source: internal/component/iface/instance_place.go -- reportLostInstanceKept, placeInterfaces --> |
| `doctor-listener-instance-device` | doctor | warning | A management listener or VRF-bound outbound client (`ntp`, `bgp-rpki`, `bgp-bmp`) cannot open or reconnect in its named `network-instance` because that VRF's Linux device does not exist (`vrffollow.ReportWaiting`). Shares `networkinstance.MissingDeviceFix()` with `doctor-instance-device`, and clears automatically when the VRF device returns or the endpoint closes <!-- source: internal/core/vrffollow/report.go -- ReportWaiting, CodeListenerInstanceDevice --> |
| `doctor-iface-backend-close` | iface | error | Closing the interface backend (the netlink sockets, or the connection to VPP) failed when the interface component stopped. The kernel or VPP keeps what was programmed; the message carries the backend's answer, and the fix is `ze start`, which opens a fresh backend <!-- source: internal/component/iface/register.go -- runEngine --> |
| `doctor-iface-default-route` | iface | error | An interface with `route-priority` and `ipv6 accept-ra` found a router, and the write of the IPv6 default route through it failed, so the interface has no default route through that router. The subject is the interface and the router, the message carries the system's answer. The fix is `ip -6 neigh del <router> dev <interface>`: the kernel forgets the router, and Ze writes the route at its next advertisement <!-- source: internal/component/iface/doctor_report.go -- reportDefaultRouteFailed --> |
| `doctor-iface-sysctl-profile` | iface | warning | A unit names a `sysctl-profile` that is not built in and that no `sysctl profile` block defines, so none of its settings are applied. The subject is the interface. List the profiles with `ze show sysctl profiles`, then correct the name or define the profile. Cleared when each profile that the interface names exists <!-- source: internal/component/iface/doctor_report.go -- reportUnknownProfiles --> |
| `doctor-iface-undo-step` | iface | error | A commit was undone and one step of the undo failed, but the apply of the previous interface config succeeded after it, so nothing of that config is missing. The message carries the answer of the step; the fix is `ze show interface` <!-- source: internal/component/iface/doctor_report.go -- reportUndoStepFailed --> |
| `doctor-iface-netlink-read` | iface | error | A read of the kernel's interface state over netlink failed, or a subscription to its changes ended, and Ze went on another way. The subject says which read. One event needs no action. When it repeats, look for kernel messages with `dmesg \| grep -i netlink`, and raise `net.core.rmem_max` for an ENOBUFS error. Raised at most once a minute for each subject <!-- source: internal/plugins/iface/netlink/monitor_report_linux.go -- raiseNetlinkRead --> |
| `doctor-vpp-monitor-emit` | iface | error | Ze saw a link or address of VPP change and could not tell its other parts, so BGP, OSPF or the connected routes can hold an old state. Compare `ze show interface` with `ze show doctor` <!-- source: internal/plugins/iface/vpp/register_doctor_codes.go -- codeDoctorVPPMonitorEmit --> |
| `doctor-vpp-process-unidentified` | iface | error | Ze cannot tell which VPP process it is connected to, so the next reconnect applies the whole interface config again, as after a restart. No interface is lost <!-- source: internal/plugins/iface/vpp/monitor.go -- reportUnidentified --> |
| `doctor-pppoe-backend-lost` | pppoe-lifecycle | warning | The selected PPPoE session data-plane backend disconnected or lost its supervised process; PPPoE drained active sessions without PADT, closed access leases, and holds discovery paused until the backend reconnects (`ze show doctor`, `ze show diagnostic doctor-pppoe-backend-lost`). Cleared when the backend reconnects <!-- source: internal/component/l2tp/pppoe/register_doctor_codes.go -- codeDoctorPPPoEBackendLost, reportBackendLost, clearBackendLost, checkBackendLost --> |
| `doctor-pppoe-vpp-reconcile` | pppoe-vpp | warning | Native VPP PPPoE session or control-mapping cleanup remains unconfirmed after teardown or reconnect, so Ze keeps its subscriber key or native indices reserved until VPP confirms removal or process exit is proven (`show warnings`, `ze show doctor`). Cleared when cleanup is confirmed <!-- source: internal/component/l2tp/pppoe/dataplane/vpp/doctor_codes.go -- codeDoctorPPPoEVPPReconcile --> <!-- source: internal/component/l2tp/pppoe/dataplane/vpp/reconcile_doctor.go -- reportSessionReconciliation, clearSessionReconciliation, reportMapReconciliation, clearMapReconciliation --> |
| `doctor-pppoe-vpp-socket-cleanup` | pppoe-vpp | error | Closing a canceled VPP PPPoE control socket or restoring its original network namespace failed; retained as an episode naming the interface, session ID, MAC, and native error (`show warnings`) <!-- source: internal/component/l2tp/pppoe/dataplane/vpp/doctor_codes.go -- codeDoctorPPPoEVPPSocketCleanup --> <!-- source: internal/component/l2tp/pppoe/dataplane/vpp/socket_linux.go -- publishSocketCleanupWarning --> |
| `doctor-bfd-auth-failed` | bfd | warning | A BFD session drops its peer's Control packets because they fail authentication; the subject names the peer, VRF, hop mode and local discriminator, and the fix names the profile whose auth type, key-id and secret must match the peer's. Cleared when a packet verifies again, the session's authentication changes, the session is removed, or no packet has failed for two minutes; raised at most once a minute per session <!-- source: internal/component/bfd/engine/problems.go -- warnAuthFailedLocked, clearAuthWarning, expireQuietWarnings --> |
| `doctor-bfd-client-behind` | bfd | error | A protocol that follows a BFD session (BGP, OSPF or static routes) read its state changes too slowly, so Ze discarded the oldest one. The client still gets the newest state, and is told when the discarded change was a path failure. The fix is `ze show bfd \| limit address <peer>`. An event, raised at most once a minute per session <!-- source: internal/component/bfd/engine/engine.go -- publishLocked, warnClientBehindLocked --> |
| `doctor-bfd-send-failed` | bfd | warning | The transport refused a BFD packet of a session: a Control packet (the peer takes the session Down when its Detection Time passes), an Echo packet (the session goes Down with Echo Function Failed) or the return of the peer's Echo packet (the peer's echo function fails). The subject names the peer, VRF, hop mode, local discriminator and packet kind; the fix is `ze cli -c "show interface \| limit name <interface> \| extensive"` for a session bound to an interface, which shows the subnets the peer must be on, else `ze show bfd \| limit address <peer>`. Each kind is raised at most once a minute per session and cleared when a packet of that kind is sent, the session is removed, or none has been refused for two minutes <!-- source: internal/component/bfd/engine/problems.go -- warnSendFailedLocked, clearSendWarning, expireQuietWarnings --> |
| `doctor-redistribute-no-table` | redistribute | error | A source announced or withdrew a route and did not state its routing table, so Ze gave the change to no destination. A new route is then missing at the destinations, and a withdrawn one stays there. The message names the source, the address family, the number of routes and the first one. This is a defect in the source: correct the plugin if it is your own, else report the event to the Ze maintainers. The code and its fix are in `ze show diagnostic doctor-redistribute-no-table`. An event, raised once for each batch of changes <!-- source: internal/plugins/redistribute/table_diagnostic.go -- reportNoTable --> |
| `doctor-bfd-instance-loop` | bfd | warning or error | The BFD sessions of a network instance are not on the device that their sockets are bound to: the VRF device of a named instance, or the interface that every configured single-hop session of the default instance names. A warning when the device does not exist or the sockets cannot be opened on it: Ze tries again by itself, and clears the warning when the sockets are open or nothing uses them. The message names the device. The sessions are `down` in `show bfd` until then; the fix is `ze show interface`. BFD in a process of its own can take up to a minute to see that the device exists or is gone. An error event when the sockets on the old device cannot be closed (`ze show bfd`) <!-- source: internal/component/bfd/problems.go -- reportWaitingLoop, reportFailedLook, raiseLoopEvent --> |
| `doctor-bfd-port-shared` | bfd | error | Two network instances use one BFD port, and the kernel refused to clear `SO_REUSEADDR` after Ze opened it, so a second BFD daemon on this host can open the same port and take packets of Ze. The subject is the port; the fix is `ze request restart`, which opens the sockets again <!-- source: internal/component/bfd/transport/udp_port_share.go -- warnPortShared --> |
| `doctor-ldp-addresses-unread` | ldp | error | An LDP session started while the addresses of this router could not be listed, so its labels can get a next hop that does not resolve. The message carries the answer of the system; the next session reads the list again. The fix is `ze show interface` <!-- source: internal/plugins/ldp/problems.go -- reportAddressesUnread --> |
| `doctor-ldp-neighbor-limit` | ldp | error | An LDP neighbor or interface reached a limit (256 neighbors on an interface, 1,024 addresses of a neighbor, 500,000 labels). Ze keeps what it has and ignores the rest. Check that each neighbor in `ze show ldp neighbor` is a router you know |
| `doctor-ldp-message-ignored` | ldp | error | An LDP neighbor sent a Label Mapping with no label or no prefix. Ze ignored it, told the neighbor and kept the session, and learned no label from it. Only the first such message of a session is reported. Check the LDP software of the neighbor, which `ze show ldp neighbor` lists <!-- source: internal/plugins/ldp/problems.go -- reportMessageIgnored --> |
| `doctor-bfd-auth-seq-unsaved` | bfd | error | The state store refused to save the TX sequence number of a BFD session using meticulous keyed authentication, raised once per run of refused writes and again when the session's authentication closes with its last write refused. After a restart the session starts from an older number and the peer drops its packets until it passes the one it last accepted; the subject names the peer, VRF and hop mode, and the fix is `ze doctor`, which reports why the store cannot be written <!-- source: internal/component/bfd/engine/problems.go -- reportSeqUnsaved, closeAuth --> |
| `doctor-static-bfd-untracked` | static | warning | BFD refused to open a session for a static route next hop when the route applied (for example, an IPv6 next hop while `bfd { bind-v6 false }` is set). The next hop stays active without BFD monitoring; the subject identifies `(table, prefix, next-hop)` and the message names the network instance, route prefix, next hop, reason, and fix command. Cleared when the route is removed, replaced, or a subsequent BFD session request succeeds <!-- source: internal/plugins/static/inject.go -- setupBFDLocked, reportBFDRefusalLocked, clearBFDRefusalLocked --> |
| `doctor-sysctl-write-failed` | sysctl | error | Ze could not put a kernel tunable back at the value it must have: after a write of another key changed it, after a plugin or a profile withdrew its value, or when Ze stopped. Compare the key with `ze show sysctl` <!-- source: internal/component/sysctl/problems.go -- warnWriteFailed --> |
| `doctor-sysctl-default-conflict` | sysctl | error | Two plugins or sysctl profiles ask for different values of one kernel tunable, and the configuration does not set it, so Ze uses the last one. The fix is a `set sysctl setting <key> value <value>` command: a configured value wins over both <!-- source: internal/component/sysctl/problems.go -- warnDefaultConflict --> |
| `firewall-stale-table` | firewall | warning | ze_* table in kernel not in config |
| `firewall-drift` | firewall | warning | Chain count mismatch vs config, or a ze_* table the kernel no longer has |
| `doctor-plugin-crashed` | plugin | error | Plugin process exited unexpectedly; carries the exit status and the failure policy ze applies, and clears every warning the plugin raised itself |
| `doctor-plugin-stopped` | plugin | warning | A configured plugin is down on any path (failure policy, respawn limit, failed restart, failed startup handshake); an ended generation with no successor retires its dead slot and registrations before recording the stop, while keeping per-peer OPEN-policy checks fail-closed. The fix is `ze request plugin restart <name>`, and the `plugins` health row reads down. Cleared when the plugin runs again or leaves the configuration <!-- source: internal/component/plugin/process/stopped.go -- RecordStop, StoppedMessage, StoppedFix --> |
| `doctor-plugin-stderr-relay-stopped` | plugin | error | The relay copying a plugin's stderr into ze's log stopped while the plugin runs (a read error, a line over the scanner's limit); the fix is `ze request plugin restart <name>` |
| `doctor-plugin-restart-overlap` | plugin | error | A plugin was restarted before ze finished stopping its previous process (2s after the stop for a forked plugin, 1s for one in the daemon). The message says what was left: an engine that had not returned or a process that had not exited, which may hold the same resources as the replacement, or only the event delivery or stderr relay of one that had ended. ze takes no further step to end it, and a second restart does not help, because it replaces the new process. The fix shows what is left: `ze show system goroutines \| limit mode full` for a plugin in the daemon, `ze show log recent \| limit component plugin.relay` for a forked plugin |
| `doctor-plugin-stop-unfinished` | plugin | error | An external plugin ze started at boot, before it parsed the whole configuration, was stopped (it sent no declaration, the parsed configuration no longer names it, or its startup phase was refused) and had not finished stopping within its bound (2s after the stop for a forked plugin). ze went on and removed it from the plugins it runs. The message says what was left: a process that had not exited, which ze had sent the kill and which may still be running, or only the event delivery or stderr relay of one that had ended. ze takes no further step to end it. The fix shows what is left: `ze show log recent \| limit component plugin.relay` for a forked plugin, `ze show system goroutines \| limit mode full` for a plugin in the daemon |
| `doctor-config-reload-refused` | plugin-server | error | A configuration reload was refused: pre-start in-process plugin verification (`VerifyPluginConfigMapTransition`, covering newly added roots before their plugin starts) or the transaction itself rejected the candidate, the plugins the new configuration needs could not be resolved or did not start, or the new configuration declares other external plugins than the ones ze started with (one added, removed or changed), which change only when ze restarts. ze keeps the configuration it was running; an event raised while ze restored that configuration says the restore did not complete. The fix is the refusal's own command when it names one (a plugin dependency this build does not carry, `restart ze` for changed external plugins), else `ze show errors` |
| `doctor-plugin-schema-changed` | plugin-server | warning | An external plugin was started again while ze ran (it ended, or the operator ran `request plugin restart`) and declared other YANG modules (config, command or rpc modules) than the ones ze read from it at start: another module text, name or namespace, a module where it declared none, or none where it declared one. ze refused the plugin at its first startup stage and does not run it; the running configuration, the modules ze holds and every other plugin are unchanged. The message says what differs. The fix is `restart ze`, which loads the new modules; a later start of the plugin with the modules ze started with clears the warning |
| `doctor-plugin-schema-undeclared` | plugin-server | warning | ze holds no config schema of an external plugin the configuration declares: its program could not be started, it sent no declaration within its bound, its connection ended first, or its declaration carries no YANG module. A configuration section only that plugin's schema defines is then an unknown keyword and ze refuses to start with it; the refusal on the terminal and in the log carries this code beside the unknown keyword, and `ze doctor` reports the plugin from the record that refusal leaves, until ze next starts cleanly. With no such section ze starts, the plugin that sent no declaration does not run, and the warning stays until ze restarts. The fix is the conformance check of the plugin's run line, `ze show plugin conformance run "<command>"`, which shows what the declaration lacks |
| `doctor-plugin-schema-refused` | plugin-server | error | At start ze refused the YANG module an external plugin declared: it does not compile, its name or namespace is held by another module, it defines a top-level node another module defines, it names a validator ze does not hold, or it adds nothing to the configuration schema. ze does not start with a refused module, so no daemon runs to answer `ze show doctor`. The refusal, on the terminal and in the log, names the plugin, the module, the cause and the fix; ze records it before it exits, and `ze doctor` reports it from that record until ze next starts cleanly |
| `doctor-build-registration-unheld` | plugin-server | error | This ze was built wrong: a YANG module compiled into it names a `ze:validate` function or a `ze:reference` source that no package in it registers, so that leaf would be checked by nothing or refuse every value. ze refuses to start before it reads the configuration, which is not at fault. The refusal names the module, the extension, the name and the schema path; ze records it before it exits, and `ze doctor` reports it from that record until ze next starts cleanly. The fix is a ze built with the package that registers the name |
| `doctor-managed-chain-drift` | managed | warning | Fleet (Experimental). A managed client's SHA-1 configuration hash chain disagreed with its hub and both diff-based resync and full configuration replay failed to converge. Raised on subject `chain` with fix `ze show fleet \| status` and cleared automatically when a later resync or reconnect converges (`persistChainState`) <!-- source: internal/component/managed/chain.go -- recordChainDriftFailure, persistChainState --> <!-- source: internal/component/plugin/server/register.go -- serverEventCodes --> |
| `doctor-managed-config-waiting` | managed | warning | Fleet (Experimental). The hub answered a managed client that it has no configuration for it now. The client keeps the configuration it runs, stays connected and fetches again when the hub announces one. Raised on subject `configuration from the hub`, with the reason the hub gave. The fix is `ze show fleet assignment`, run on the hub. It clears at any other answer of the hub and at the end of the session <!-- source: internal/component/managed/client_wait.go -- startConfigWait, endConfigWait --> |
| `doctor-dataplane-drift` | drift | warning | The background check of `system diagnostics drift-interval` (default 300 seconds) found that a dataplane does not hold what Ze programmed, so traffic may not follow the configuration. The subject is the subsystem. Kept while the dataplane cannot be read, and cleared when a check finds no drift, when the interval is set to 0, or when the subsystem has been gone for ten minutes. Fix: `ze show system drift` <!-- source: internal/core/drift/monitor.go -- raiseWarning, expireAbsent, withdraw --> |
| `doctor-daemon-stall-detected` | watchdog | error | The liveness watchdog detected scheduler drift past 5 seconds or a stalled subsystem probe (`config-tx-lock` past 45 seconds or active hung command handlers). Fix: `ze show system watchdog` <!-- source: internal/core/watchdog/watchdog.go -- recordStall --> |
| `doctor-command-handler-hung` | command | error | A built-in operator command handler exceeded its 60-second execution deadline and did not return. Fix: `ze show system goroutines \| limit mode blocked` <!-- source: internal/component/plugin/dispatch/command_timeout.go -- invokeHandlerBounded --> |
| `doctor-internal-defect` | `<component>` | error | A task boundary (`taskguard`), around network input or a command handler, recovered a panic, or an internal BGP buffer or encoder defect occurred. Fix names `ze show crashes \| limit name <record>` or `ze show log recent \| limit level err` <!-- source: internal/core/taskguard/guard.go -- Guard.record --> |
| `iface-errors` | iface | warning | RX/TX error counters increasing |

The bus holds at most `ze.report.warnings.max` active warnings (default 1024)
and `ze.report.errors.max` error events (default 256), both clamped to 10000.
Past the warning cap the oldest warning is dropped, and past the error cap the
oldest event is overwritten. `ze doctor` then reports `doctor-report-bus-full`
with the cap, how many entries were lost and the export that raises the cap. A
health row whose code may have been dropped reads degraded "report bus full"
rather than healthy, until the owner clears or raises that warning again.

## Adding Doctor Checks

Plugins and components extend `ze doctor` by registering their own checks.
There are two registration paths depending on whether the owner is a plugin.

### Internal plugins (preferred)

Declare checks in `registry.Registration.DoctorChecks`. The doctor runner
bridges these at execution time. Each check receives a `DoctorCheckContext`
(config tree + platform) and returns diagnostics.

```go
reg := registry.Registration{
    Name: "my-plugin",
    // ...
    DoctorChecks: []registry.DoctorCheckDef{{
        Name:         "my-plugin-reachable",
        Phase:        rpc.DoctorPhasePostConfig,
        Order:        700,
        Dependencies: []string{"config-parse"},
        Platforms:    []string{"any"},
        Codes:        []string{"doctor-my-plugin-unreachable"},
        Check:        checkMyService,
    }},
}
```

Reference example: `internal/component/l2tp/plugins/authradius/register.go`.

### Non-plugin components

Components that are not plugins (appliance, web, SSH) use
`diagnostic.RegisterDoctorCheck()` from their owning package's `init()`.

```go
func init() {
    diagnostic.RegisterDoctorCheck(diagnostic.DoctorCheck{
        Name:         "my-component-ready",
        Phase:        "post-config",
        Order:        500,
        Component:    "my-component",
        Dependencies: []string{"config-parse"},
        Platforms:    []string{"any"},
        Codes:        []string{"doctor-my-component-missing"},
        Check:        checkMyComponent,
    })
}
```

### External plugins (RPC)

External plugins declare checks in `DoctorChecks` during Stage 1
registration, then handle the `doctor-check` callback at runtime.

Declaration (in `sdk.Registration`):

```go
p.Run(ctx, &sdk.Registration{
    DoctorChecks: []rpc.DoctorCheckDecl{{
        Name:         "my-cache-reachable",
        Phase:        rpc.DoctorPhasePostConfig,
        Order:        700,
        Dependencies: []string{"config-parse"},
        Platforms:    []string{"any"},
        Codes:        []string{"doctor-my-cache-unreachable"},
    }},
})
```

Callback handler:

```go
p.OnDoctorCheck(func(name string) ([]rpc.DoctorCheckDiagnostic, error) {
    if name == "my-cache-reachable" {
        if err := pingCache(); err != nil {
            return []rpc.DoctorCheckDiagnostic{{
                Code:     "doctor-my-cache-unreachable",
                Severity: "error",
                Message:  "cache server not reachable: " + err.Error(),
                Fix:      "show my-cache status",
            }}, nil
        }
    }
    return nil, nil
})
```

The daemon invokes plugin checks during `show doctor`, and local `ze doctor`
asks the running daemon over SSH first. When no daemon answers, `ze doctor`
runs local checks and adds `doctor-runtime-not-checked`
(`docs/architecture/doctor-and-health-checks.md`).

Set `Fix` to the command that clears the finding,
alone, with no `fix:` label. A check that reads live state the daemon holds
(not the config file) declares `Phase: rpc.DoctorPhaseRuntime`; the same phase
is open to an in-tree check registered with `diagnostic.RegisterDoctorCheck`,
and only `show doctor` runs it. A plugin's runtime check is declared here and
answered by `OnDoctorCheck`, never as a `registry.DoctorCheckDef`: the plugin
registry refuses that form in the `runtime` phase, because its function would
run in the daemon's process rather than the plugin's. Each check has one
declaration: Stage 1 refuses a name the plugin's registry row already declares.
See
`docs/architecture/api/process-protocol.md` for the full protocol.

### Requirements

Every new doctor check must:

1. Use a diagnostic code with the `doctor-` prefix for a code the check
   introduces. A check that bridges another surface's validator declares the
   codes that validator emits: the semantic-validation check in
   `internal/component/config` declares `config-mcp-invalid` and its siblings,
   because a `doctor-` alias for them would be a second code for one fact. The
   registry accepts any well-formed lower-kebab code
   (`diagnostic.RegisterDoctorCheck`).
2. Register the code's metadata (`diagnostic.CodeMeta`) via
   `diagnostic.Register` from the owning package's `init()` (in
   `register_doctor_codes.go`, or from `register.go`) so `ze show diagnostic <code>`
   works. Declare the code
   once as a constant beside that table and reference that constant from the
   check and registration. Only `config-*` codes, core TLS helpers, and
   cross-cutting `doctor-*` codes shared across unrelated packages live in
   `internal/core/diagnostic/codes.go`. A code spelled a second time in the
   emitting package is a second declaration of one fact, and
   `./le arch enumeration check` refuses it.
3. Include a unit test proving the check fires when the relevant config
   is present and emits the registered code.


## Related tasks

- [Check runtime health](https://ze-software.net/release/master/guides/system-readiness/#runtime-show-health)
- [Inspect reports](https://ze-software.net/release/master/guides/operational-reports/)
- [Plugin startup](https://ze-software.net/release/master/guides/plugins/#reporting-a-setup-outcome)
- [Check before startup](https://ze-software.net/release/master/guides/system-readiness/#offline-ze-doctor)
- [Collect metrics](https://ze-software.net/release/master/guides/monitoring/#prometheus-metrics)


## Feature overviews

- [System Readiness](https://ze-software.net/release/master/features/#feature-system-readiness)
- [Health Registry](https://ze-software.net/release/master/features/#feature-health-registry)


## Implementation evidence

- [System Readiness (ze doctor)](https://ze-software.net/release/master/reference/feature-status/#feature-system-readiness)
- [Memory Lock](https://ze-software.net/release/master/reference/feature-status/#feature-memory-lock)
- [Health Registry](https://ze-software.net/release/master/reference/feature-status/#feature-health-registry)


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
