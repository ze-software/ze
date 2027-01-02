# Doctor and Runtime Health Checks

Ze has three tiers of self-diagnosis, and they differ by WHEN they answer.

The pre-config `store-recovery-pending` check reports retained full-store
recovery staging with `doctor-storage-recovery-pending`. It reads the same
retained directory authority used to refuse a second recovery source, names
the first unresolved directory and verifies its durable ownership record. A
proven source gets a complete quoted restore command with the exact target
`--path`. The command completes recovery only after all store owners stop.
<!-- source: internal/component/doctor/doctor_checks.go -- doctorOwnedChecks -->
<!-- source: internal/component/doctor/checks_storage_recovery.go -- doctorCheckRecoveryPending -->
<!-- source: internal/component/config/storage/daemon_recovery_manual.go -- PendingRecoveryCommand -->

An unproven or partially cleaned directory gets preservation instructions.
Store owners must stop, and the operator must verify the intended live store.
The operator then moves the whole directory outside its configuration directory,
preserves every byte and overwrites no destination. This resolves
admission debt and retains unknown material for owner inspection.
<!-- source: internal/component/doctor/checks_storage_recovery.go -- doctorCheckRecoveryPending -->
<!-- source: internal/component/config/storage/daemon_recovery_manual.go -- PendingRecoveryCommand -->

Diagnosis leaves all source bytes untouched. Failure to
inspect the actual store directory is an error finding rather than a healthy
answer. See [source-owned recovery](storage-backends.md) for the shared
ownership and import protocol.
<!-- source: internal/component/doctor/doctor_checks.go -- doctorOwnedChecks -->
<!-- source: internal/component/doctor/checks_storage_recovery.go -- doctorCheckRecoveryPending -->
<!-- source: internal/component/config/storage/daemon_recovery_manual.go -- PendingRecoveryCommand -->

The `storage-filter-restore` check reports a pending configuration and filter
restore as `doctor-filter-restore-pending`. The running daemon checks for the
same retained intent. Starting Ze again lets it reconcile the installed active
version and complete the saved filter policy before starting filter owners.
The daemon also records failed attempts to settle that policy in recent
events. Ordinary firewall changes queued behind a restore are applied after
the restore releases the firewall writer. If that apply fails, recent events
reports `doctor-filter-restore-deferred-firewall` with the failure and
`ze show firewall ruleset <table>` to inspect the applied rules before retrying the
update through its owner.
<!-- source: cmd/ze/hub/register_restore_doctor.go -- checkFilterRestoreOnDisk, checkFilterRestoreRuntime -->
<!-- source: cmd/ze/hub/register_restore_doctor.go -- reportFilterRestoreSettlementFailure, reportFilterRestoreDeferredFirewallFailure -->

| Tier | Command | When the fact is produced |
|------|---------|---------------------------|
| Readiness | `ze doctor`, and its daemon form `show doctor` | At read time, by re-probing config and the environment. `show doctor` runs the producer (`doctor.Answer`) inside the daemon, and adds the `runtime`-phase checks and the checks the running plugins declared; `ze doctor` asks the running daemon for that answer and draws it, and runs the config-phase checks in the operator's own process only when no daemon answers |
| Live health | `show health` | At read time, inside the daemon, by running a registered probe now |
| Recorded setup outcome | `show plugin list` | Once, in a plugin's own `init()`, before `main()`. The `outcome` and `reason` columns replay it |

The third tier is the only one that remembers. A plugin that failed to set
itself up is often a plugin that never reached the line where it would have
registered a probe, so the first two tiers answer for it with silence, and
absence reads as "not built into this binary". The setup registry answers
because the record is written by the plugin and keyed by its name, and the row
set is derived from the plugin registry, so a plugin that recorded nothing is
listed as `unknown` rather than dropped.

The daemon consults that registry once, at the first statement of `hub.run`,
and refuses to start when a plugin recorded a HARD failure. A CLI verb never
reaches `run`, so no `ze` invocation is refused by it: the command that tells
the operator what is wrong keeps working on a host where the daemon will not
boot.

## BGP policy absences in the supplied configuration

The `bgp-policy-absence` post-config check uses the same peer walk and resolved
same-process grant graph as config validation. It reports an ordinary internal
recipient with no export policy under `doctor-bgp-learned-export-no-policy`:
Ze sends it no routes learned from other peers, while local announcements remain
permitted. An eligible explicit role and an unattached internal peer do not get
this finding. External missing directions retain their RFC8212 explanation under
`doctor-bgp-rfc8212-no-policy`.
<!-- source: internal/component/bgp/config/policy_absence_doctor.go -- doctorCheckBGPPolicyAbsences -->
<!-- source: internal/component/bgp/reactor/policy_absence.go -- PolicyAbsences -->

Each warning names the configured peer or group and the editor command that adds
its policy. A subsequent check over a supplied configuration with an explicit
accepting or rejecting policy clears the absence. The check clones the shared
saved tree before peer resolution. It reports that configuration, not live OPEN
state or external declarations; the Established warning reads the live captured
owner separately.
<!-- source: internal/component/bgp/config/policy_absence_doctor.go -- doctorCheckBGPPolicyAbsences -->
<!-- source: internal/component/bgp/config/doctor_checks.go -- bgpDoctorChecks -->
<!-- source: internal/component/bgp/reactor/policy_absence.go -- PolicyAbsences -->

## BGP problems the supplied configuration alone shows

Six more `post-config` checks of `internal/component/bgp/config` build the peers
and dynamic groups the daemon builds from the saved tree, on a clone, and report
what the reactor words for them (`reactor.ConfigFinding`), so `ze doctor` and the
daemon's log line name the same peer, cause and fix. A tree the engine refuses
yields nothing from them: `bgp-peer-config` reports that refusal.

| Check | Reports | Severity | Code | Fix |
|-------|---------|----------|------|-----|
| `bgp-prefix-data` | a family whose prefix limit data was updated over 180 days ago, by `isPrefixDataStale`, the verdict of the daemon's warning under the same code | warning | `doctor-bgp-prefix-stale` | `update bgp peer <address> prefix` |
| `bgp-peer-complete` | a peer ze leaves unstarted because its configuration lacks a `ze:required` value (`requiredFieldGaps`), or that the parser skips for another reason (`ip dynamic` on a peer, no local AS anywhere) | error | `doctor-bgp-peer-incomplete` | the `set` of the missing path, or the `delete` of `ip dynamic` |
| `bgp-peer-in-dynamic-range` | a single peer whose address is inside a dynamic group's range (`config.BGPPeersInRanges`), so `ze start` stops with the refusal | error | `doctor-bgp-peer-in-dynamic-range` | the `delete` of the peer; the message gives, for each member of the range that contains the address, the step that changes that member |
| `bgp-dynamic-group` | a dynamic group whose members resolve no router-id, so every connection it accepts is refused | error | `doctor-bgp-dynamic-peer-refused` | `set bgp router-id <address>` |
| `bgp-bfd-auth` | an EBGP peer BFD advises with no profile, or through a profile with no `auth` (RFC 5882 Section 10.2: "BFD authentication SHOULD be used"); an IBGP peer is not reported | warning | `doctor-bgp-bfd-ebgp-no-auth` | set the profile's auth type, key ID and shared key together. For a peer with no profile, also set `connection bfd profile`. If a profile already agrees with the remote peer, attach it with the last command alone |
| `bgp-default-originate` | a default-originate filter that is not `<plugin>:<filter>`, that an in-tree registration declares with the raw read, or whose export chain does not compile; the daemon fails each closed | error | `doctor-bgp-default-originate-not-sent` | the family's `default-originate-filter` set |
| `bgp-route-server-attach` | an `rs-fast-path` peer whose bus block withholds a grant the fast path needs, through the reactor's walks `RSRelayReceiveGranted` and `RSRelaySendProcess` over the delivery graph config validation compiles; an internal endpoint's alias resolves to its registration from the configuration's endpoint block | warning | `doctor-bgp-route-server-not-attached` | add `bgp:update` to a restricting allow-list and grant the relay that message in the missing direction. The suggested commands preserve existing grants and remove an explicit `none` where the new member belongs |

The daemon's own lines carry the same codes and fixes: the incomplete peer lines
of `CheckRequiredFields` and of the reactor's peer loop are errors, the accept
path logs a member its dynamic group could not build at error and counts it on
the group (`DynamicGroupConfig.Refusals`), and the route-server grant warning
names its fix. These codes describe configuration and are not raised on the
report bus, apart from `doctor-bgp-prefix-stale` and
`doctor-bgp-default-originate-not-sent`, which the daemon already raises.
<!-- source: internal/component/bgp/config/config_findings_doctor.go -- doctorCheckBGPPrefixData, doctorCheckBGPPeerComplete, doctorCheckBGPDynamicGroup, doctorCheckBGPBFDAuth, doctorCheckBGPDefaultOriginate, doctorCheckBGPRouteServerAttach, endpointRegistrationNames -->
<!-- source: internal/component/bgp/reactor/doctor_config_findings.go -- ConfigFinding, PrefixStaleFindings, DefaultOriginateShapeFindings, DynamicGroupRefusalFinding, BFDEBGPNoAuthFinding, RSRelayGrantFindings -->
<!-- source: internal/component/bgp/config/resolve.go -- CheckRequiredFields -->
<!-- source: internal/component/bgp/reactor/config.go -- PeersAndSkippedFromTree, incompleteFix -->
<!-- source: internal/component/bgp/reactor/reactor_dynamic.go -- tryCreateDynamicPeerEligible, DynamicPeerRefusals -->
<!-- test: internal/component/bgp/config/config_findings_doctor_test.go TestConfigFindingChecksRegistered -->
<!-- test: internal/component/bgp/reactor/doctor_config_findings_test.go TestDynamicPeerRefusalLoggedAtError -->

Three BGP plugins register a `post-config` check for a fault their runtime check
also reports. When the daemon checks its own configuration
(`DoctorCheckContext.DaemonConfig` true) the runtime check answers, so one fault
draws one finding. `bgp-rib` and `bgp-bmp` then report nothing from the
configuration. `bgp-gr` leaves out the omitted families alone, because its
runtime check reports no other fault of that configuration.
<!-- source: internal/component/bgp/plugins/gr/doctor.go -- checkGRCapabilityConfig, walkGRCapabilityIssues -->
<!-- source: internal/component/doctor/checks_plugin_registry.go -- runPluginRegistryChecks -->
<!-- test: internal/component/bgp/plugins/gr/doctor_daemon_config_test.go TestDoctorGRCapabilityConfigLeavesOmissionsToTheDaemon -->

| Check | Plugin | Reports | Severity | Code |
|-------|--------|---------|----------|------|
| `bgp-gr-capability` | `bgp-gr` | each graceful restart timer Ze clamps or cannot use and, without the daemon, each family Ze omits from capability 64 or 71: unknown, not storable, or over the maximum number of families | warning | `doctor-bgp-gr-capability` |
| `bgp-gr-forwarding-state-always` | `bgp-gr` | each peer and family under `forwarding-state-always` whose routes a FIB writer of this configuration programs, also when Ze adds that writer itself. The writer declares its families in `ForwardingStateFamilies`: `fib-kernel` and `fib-vpp` declare IPv4 and IPv6 unicast, and labeled unicast counts as unicast (`ribevents.LocRIBTarget`). Silent when `rib fib-withhold` holds `bgp`. It has no runtime counterpart, so the daemon reports it too. The message gives the three remedies, and the fix is `ze show diagnostic` of the code | warning | `doctor-bgp-gr-forwarding-state-always` <!-- source: internal/component/bgp/plugins/gr/doctor_forwarding_always.go -- checkForwardingAlways, judgeForwardingAlways --> <!-- test: internal/component/bgp/plugins/gr/doctor_forwarding_always_test.go TestDoctorForwardingStateAlwaysOnForwardingRouter, TestDoctorForwardingStateAlwaysFollowsTheForwardingTable --> |
| `bgp-rib-family-storage` | `bgp-rib` | each family a peer's session carries, the group's families included, that has no NLRI splitter, so its routes would not be stored. A family this process does not know is not reported, because a plugin can register it when it starts | warning | `doctor-bgp-family-unstorable` |
| `bgp-bmp-receiver-listen` | `bgp-bmp` | each `environment bmp server` address that cannot be bound, with the refusal the kernel gave | warning when the address is already in use, because a running Ze may hold it; error for every other refusal | `doctor-bmp-receiver-not-listening` |
<!-- source: internal/component/bgp/plugins/rib/doctor_config.go -- familyConfigDoctorCheck, checkConfiguredFamilies -->
<!-- source: internal/component/bgp/configjson/families.go -- SessionFamilies -->
<!-- source: internal/component/bgp/plugins/bmp/doctor_receiver.go -- bmpReceiverDoctorCheck, checkBMPReceiverListen -->
<!-- test: internal/component/bgp/plugins/rib/doctor_config_test.go TestDoctorConfiguredFamilyUnstorable -->
<!-- test: internal/component/bgp/plugins/bmp/doctor_receiver_test.go TestDoctorBMPReceiverListenProbe -->
<!-- test: internal/component/bgp/plugins/bmp/doctor_health_test.go TestDoctorBMPReceiverProbeSeverity -->

The BMP probe runs in two cases: no daemon answers `ze doctor`, or
`ze doctor config <file>` checks an explicit file. In both a running Ze can hold
the address, and the probe cannot tell that Ze from another program. An error
would then report a healthy router as not ready, so an address in use is a
warning.

Three more `post-config` checks read the configuration alone:

| Check | Plugin | Reports | Severity | Code |
|-------|--------|---------|----------|------|
| `bgp-role-config` | `bgp-role` | each peer with a role and no usable remote address, which therefore gets no Role capability and no OTC protection | error | `doctor-bgp-role-config-unapplied` |
| `bgp-watchdog-routes` | `bgp-watchdog` | each watchdog route with a duplicate key or a family the plugin does not know. `ze start` leaves the peer down and runs the others; a commit and `ze config validate` refuse the same route | error | `doctor-bgp-watchdog-route-dropped` |
| `bgp-bmp-loc-rib-identity` | `bgp-bmp` | `loc-rib true` without `bgp router-id` or `bgp session asn local`, so BMP sends nothing for the Loc-RIB | warning | `doctor-bmp-loc-rib-no-identity` |

An invalid role `import` or `export` value never reaches `bgp-role-config` from
a file. The YANG enumerations of `ze-role.yang` refuse it while the file is read,
and `ze doctor config <file>` reports `doctor-config-parse`. The plugin judges
the values again behind the schema.
<!-- source: internal/component/bgp/plugins/role/doctor.go -- checkRoleConfigUnapplied -->
<!-- source: internal/component/bgp/plugins/role/config_tx.go -- verifyRoleConfig -->
<!-- source: internal/component/bgp/plugins/watchdog/doctor.go -- checkWatchdogRoutesConfig -->
<!-- source: internal/component/bgp/plugins/bmp/doctor.go -- bmpLocRIBIdentityDoctorCheck -->
<!-- test: internal/component/bgp/plugins/role/doctor_test.go TestRoleVerifyAndDoctorRefuseInvalidRoleAndExportTokens -->
<!-- test: internal/component/bgp/plugins/watchdog/doctor_test.go TestWatchdogRouteRefusedAtVerify -->

## The runtime phase: checks only the daemon runs

Some readiness facts exist only in the running daemon: a registry its plugins
fill at runtime, such as every consumer's dns-source selection. A check over
such state registers in the `runtime` phase, through the same
`diagnostic.RegisterDoctorCheck` every other check uses, or, for a plugin,
through the `DoctorChecks` of the `sdk.Registration` it sends at Stage 1,
answered by its `OnDoctorCheck` handler. Only `show doctor` runs it:
`HandleDoctor` calls `doctor.RunRuntimeChecks`, which runs the `runtime` phase
of the in-tree registry, then asks every plugin the daemon runs for its
declared checks (`collectDoctorChecksFrom`, which calls each declared check
whatever its phase).

Each check runs once per answer, through one route. A plugin's runtime check
reads state that lives in the plugin's own process, so its one route is the
doctor callback, which reaches a forked plugin as well as an internal one. The
plugin registry refuses a `registry.DoctorCheckDef` in the `runtime` phase: its
function would run in the daemon's process, over an empty copy of a forked
plugin's state, and beside the callback. A `registry.DoctorCheckDef` therefore
carries a config phase only, and runs in whichever process answers, through
`doctor.Answer`. Stage 1 refuses a declared check whose name the plugin's
registry row already holds (`refuseDoctorCheckDeclaredTwice`), so no check
runs on both routes. The local `ze doctor` process never
runs the `runtime` phase itself (`runChecks` runs the four config phases
only), because in its process that state is empty and the check would report
a box it never looked at as healthy. It asks the daemon instead (next section).

The hub's `hub-services-not-started` check reports each service the daemon
left down because it could not serve its configuration. It also reports
invalid definitions and features left off because the data plane cannot
serve them. The start path records the
entry, logs one error line under `doctor-service-not-started` (or
`doctor-dataplane-mismatch` for a data-plane mismatch) and prints the same text
on the terminal. The check answers one error finding per recorded entry, with
the problem, why, what the start did and the fix. When a validator supplies
an operator error for a service block, the finding shows its explanation
and correction in the text report. If several settings fail, the same
finding lists each validator's correction. It tells the operator to validate the
corrected file before restarting ze. The finding omits the underlying error
chain. Other failures can carry a cause as evidence in the structured report.
It is a runtime check because the decision comes from the daemon's own
environment and command line as well as its config.

| At start | What ze does |
|----------|--------------|
| `ze.web.listen` does not parse | The web server is not started, also when `environment web` names addresses |
| `ze.mcp.listen` does not parse | MCP is not started, also when `environment mcp` names addresses |
| `ze.api-server.rest.listen` or `ze.api-server.grpc.listen` does not parse | That transport is not started, and the other one serves |
| The `environment mcp` block is inconsistent for a listener that would bind | MCP is not started |
| The REST or gRPC listener cannot be built | That transport is not started, and the other one serves |
| A server entry omits `ip` or `port`, or a list is empty, and the schema of this ze build declares no default for the leaf | That endpoint is not started. The loader logs the list, the entry, the cause and the fix under `doctor-service-not-started`. The log line is the only report: the hub's check holds no entry for it <!-- source: internal/component/config/loader_extract.go -- completeServerEntry, extractServerList --> |
| The looking-glass next-hop range list cannot be used | The looking glass serves without the range names |
| A definition such as `policy address-group bad` fails validation | Ze leaves out that entry. The report gives the definition's problem and fix. Other entries remain available. |
| A service block names a definition left out at startup | The service stays down. Its report names the block and the reference, such as `@bad`, and gives the same fix as the definition's report. |
| The `l2tp` or `pppoe` block cannot be served, or its subsystem cannot be registered | That subsystem is not started, and the other BNG subsystem and ze keep running |
| L2TP or PPPoE refuses to start: an L2TP listen address does not bind, or a PPPoE access interface cannot be prepared | That subsystem is not started as a whole, its other listeners or interfaces included. A commit that corrects `pppoe` starts it and clears the report, and a reload that PPPoE still cannot serve is refused. L2TP needs a restart, so a reload of an `l2tp` configuration that can be read is accepted with a warning <!-- source: cmd/ze/hub/bng_start_refused.go -- l2tpAvailability, pppoeAvailability --> |
| MCP, REST or gRPC has no credential to check, on any address; web in insecure mode binds a non-loopback address; or gNMI, MCP or gRPC binds a non-loopback address without TLS | Only the refused listener address is not started. With no credential, that is every address of the service, loopback included. Safe addresses and other services keep running |
| A registered service block fails validation or a `ze:reference` check (for example, `environment web certificate` naming an undefined PKI certificate) | Only that service block is dropped from the in-memory tree for this start; the stored config file stays untouched (schema evolution does not write back), other services keep running, and `ze config validate` and reload still refuse the file |
| One entry of a listener list is refused, for a bad `ip`, or for a `network-instance` its service cannot listen in | Only that entry is not started, and the service listens on its other entries. When every entry is refused, the service is not started. A commit that corrects an entry of SSH, web, the looking glass, MCP, REST, gRPC, gNMI or the Prometheus exporter starts it and clears the report. The report of an entry of any other service stays until a restart <!-- source: internal/component/config/listener_start_exclusion.go -- settleListenerEntries --> <!-- source: cmd/ze/hub/listener_migrate.go -- migratedServices --> |
| A configured feature, FIB writer, secondary backend selector, `--plugin` selection, or `ze:backend` node targets a different data plane than the primary selector (for example, `vpn ipsec`, `fib kernel` alone, `l2tp`, `gtsm`, or `--plugin ze.flowspec-firewall` under `interface backend vpp`) | That feature is left off in memory (never programmed on either data plane) and reported under `doctor-dataplane-mismatch`; the stored config file stays untouched (schema evolution does not write back), `ze` starts on its active data plane, and commit, reload, and `ze config validate` still refuse the mismatch; unreadable selector names or [retired backend names](core-design.md#design-decisions), `fib dummy` beside another FIB writer, empty-backend host verdicts, and a mismatch whose exclusion would leave out a plugin that holds the boot or prune a node under its roots (the firewall: kernel `firewall` under `interface backend vpp`, or a kernel-only firewall node under `firewall backend vpp`) still refuse start with the commit verdict and its fix |
| The `firewall` block or an `interface/wireguard` subtree fails validation, or the firewall refuses its configuration at Stage 2 (for example, a term naming an unknown policy group) | `ze start` refuses to start and exits 1 with the problem and its fix: `firewall` and `policy` hold the boot via `HoldsBoot: true`, while `interface` protects only `interface/wireguard` via narrow `BootHoldRoots: ["interface/wireguard"]` so bad WireGuard `allowed-ips` group references halt startup without blocking VPP startup pruning of kernel-only `interface/.../dhcp` and `interface/tunnel/.../gre/ttl` (`plan/records/ruling-essential-services-hold-boot.md`) |

Except for an L2TP start that was refused, a reload that carries the same
configuration is refused as a whole.
<!-- source: cmd/ze/hub/service_not_started.go -- reportServiceNotStarted, checkServicesNotStarted, serviceNotStartedDiagnostic, dataPlaneExcluded, listenUnreadable, configBlockDisplay, blockUnservable, buildFailed, lgRangesUnused -->
<!-- source: cmd/ze/hub/service_not_started.go -- excludedBlockReport -->
<!-- source: internal/component/config/service_blocks.go -- RegisterDefinitionBlock, ExcludedBlock -->
<!-- test: cmd/ze/hub/definition_report_test.go TestDefinitionBlockReport -->
<!-- test: cmd/ze/hub/definition_report_test.go TestDefinitionCausedBlockReport -->
<!-- source: cmd/ze/hub/register_services_not_started.go -- init -->
<!-- source: cmd/ze/hub/register_l2tp.go -- registerBNGSubsystems -->
<!-- source: cmd/ze/hub/api_infra.go -- planAPIListeners, resolveAPIListeners -->
<!-- source: cmd/ze/hub/mgmt_guard.go -- filterMgmtListener, filterAPIConfig -->
<!-- source: internal/component/config/service_blocks.go -- RegisterServiceBlock, excludeInvalidServiceBlocks -->
<!-- source: internal/component/config/dataplane_start_exclude.go -- ExcludedDataPlane, excludeDataPlaneMismatches, leavesOutBootHolder -->
<!-- source: internal/component/firewall/engine.go -- configureAtStart -->
<!-- source: internal/component/config/loader.go -- LoadConfigForStart -->
<!-- source: cmd/ze/hub/main_evolve.go -- applyEvolutions, unsavedExcludedEvolution -->
<!-- test: cmd/ze/hub/service_not_started_test.go TestReportServiceNotStartedLogsPrintsAndFeedsDoctor -->
<!-- test: cmd/ze/hub/service_not_started_test.go TestReportExcludedBlockLogsPrintsAndFeedsDoctor -->
<!-- test: cmd/ze/hub/service_not_started_test.go TestDataPlaneExcludedLogsPrintsAndFeedsDoctor -->
<!-- test: cmd/ze/hub/service_not_started_test.go TestPlanAPIListenersLeavesOnlyTheUnreadableTransportDown -->
<!-- test: cmd/ze/hub/service_bng_unserved_test.go TestRegisterBNGSubsystemsInvalidL2TPLeavesPPPoERegistered -->
<!-- test: cmd/ze/hub/main_evolve_start_test.go TestApplyEvolutionsSkipsWriteBackWhenSaveToStoreFalse -->
<!-- test: cmd/ze/hub/mgmt_guard_test.go TestFilterMgmtListener -->
<!-- test: cmd/ze/hub/mgmt_guard_test.go TestFilterAPIConfig -->
<!-- test: internal/component/config/dataplane_start_exclude_test.go TestLoadConfigForStartRefusesKernelFirewallOnVPP -->

The BGP RIB's `bgp-rib-selected-output` callback reads a failed selected-route
capture where that RIB runs. It declares `doctor-bgp-selected-output`, retains
the first cause, and names the configured instance's restart command as its
fix. The same code is raised through the SDK report bus after selection locks
are released. An acknowledged error raise is sent once; the runtime finding
continues to report the cause until the RIB restarts.
<!-- source: internal/component/bgp/plugins/rib/rib_advertise_diagnostic.go -- advertiseDoctorDeclaration, advertiseDoctorCheck, reportAdvertiseIssue -->

Alongside `bgp-rib-selected-output`, `bgp-rib` declares six more runtime checks
in Stage 1 `sdk.Registration.DoctorChecks` and answers them from its
`OnDoctorCheck` dispatcher (`doctorCheck`) in both internal and forked
placements: `bgp-rib-unresolved-next-hop`, `bgp-rib-unresolved-srv6-sid`,
`bgp-rib-next-hop-metrics`, `bgp-rib-received-update-dropped`,
`bgp-rib-runtime-health` and `bgp-rib-aggregate-suppressed`. Two of them work as
follows:
<!-- source: internal/component/bgp/plugins/rib/doctor_runtime.go -- ribDoctorDeclarations -->

- `bgp-rib-unresolved-next-hop` (`doctor-bgp-next-hop-unresolvable`, warning):
  reads the bounded per-RIB `unresolvedNextHopTracker`
  (`maxTrackedUnresolvedNextHops = 4096`), reports the count and bounded sample
  of routes currently excluded from Phase 2 by an unresolvable next hop with
  fix `ze show rib bgp | match next-hop-unresolvable`, and clears automatically
  on resolution, withdrawal, or peer teardown. A sampled route whose next hop
  resolves through itself carries the words "(this next hop resolves through
  itself)" after the next hop (RFC 4271 Section 9.1.2.1). Its code metadata is
  registered in `doctor_codes.go`.
- `bgp-rib-next-hop-metrics` (`doctor-bgp-next-hop-metrics`, warning): reads
  live `remoteRIB.metricFailureActive` state without issuing an engine RPC so
  `show doctor` reports an active forked `route-metrics` lookup failure
  directly alongside the SDK report bus (deduplicated with `recent-events` via
  `DoctorCheckDecl.Codes`). Its code metadata and event code remain
  single-registered in `register.go`.
<!-- source: internal/component/bgp/plugins/rib/rib_next_hop_doctor.go -- unresolvedNextHopDoctorDeclaration, nextHopMetricsDoctorDeclaration, doctorCheck, unresolvedNextHopDoctorCheck, nextHopMetricsDoctorCheck, unresolvedNextHopTracker -->
<!-- source: internal/component/bgp/plugins/rib/rib.go -- runRIBPlugin -->
<!-- source: internal/component/bgp/plugins/rib/doctor_codes.go -- codeDoctorBGPNextHopUnresolvable, registerDoctorCodes -->
<!-- source: internal/component/bgp/plugins/rib/register.go -- init -->

A `runtime` check only reads, and applies nothing. It is handed the platform
and the configuration doctor read: the tree the `post-config` phase of the same
answer judged, or no tree when that phase did not run (the configuration is
missing, does not parse, or the loader refused it), which the check reports as
what it cannot tell. That tree is the saved file the daemon route loads from
the store, never the running configuration. A runtime check uses it only to
agree with a config-phase check that read the same file, so the two do not both
report one fact, and it never reads the tree as what the daemon runs. Its
owner's live state is still read where it lives. The dns-source checks
(`doctor-dns-source-empty`, `doctor-dns-source-interface-silent`,
`doctor-dns-source-self-unserved`) are the first such checks, owned by
`internal/component/config/system`.

| In-tree runtime check | Owner | Reads | Reports | Code |
|-----------------------|-------|-------|---------|------|
| `ddos-flowspec-stopped-record` | `internal/plugins/ddos/flowspec` | the daemon's plugin snapshot, the store the daemon publishes, and the configuration doctor read | a recorded FlowSpec rule while the daemon holds no running `ddos-flowspec` process: the plugin configured and stopped, with the restart as fix; or no process of that name while that configuration names `ddos flowspec` or did not load, with `ze show config running` as fix and no withdrawal, because a plugin block of another name may hold the rule live. With the section absent from that configuration it is silent: the `post-config` check `ddos-flowspec-orphan-record` reports the record | `doctor-ddos-flowspec-orphan-announcement`, `doctor-storage-unavailable` |
| `commit-window-stuck` | `internal/component/config/confirm` | the commit window of this process | a confirmed or a monitored commit that Ze could not revert, or a monitored one whose record the store did not remove, with the error, and `commit abort` or `commit accept` of its owner as fix (error). A monitored commit that a Ze defect stopped before it was complete has `commit abort` alone. It goes when the window ends. Each failed try logs an error line with the same code | `doctor-commit-window-stuck` |
<!-- source: internal/component/config/confirm/register_doctor_codes.go -- checkCommitStuck, stuckReport -->
<!-- source: internal/component/doctor/doctor.go -- runChecks -->
<!-- source: internal/component/doctor/answer.go -- RuntimeChecks, Answer -->
<!-- source: internal/plugins/ddos/flowspec/doctor.go -- stoppedRecordCheck, judgeStoppedRecord, unrunReport, orphanRecordCheck -->
<!-- test: internal/component/doctor/doctor_test.go TestRuntimeChecksReceiveTheConfigurationDoctorRead -->
<!-- test: internal/plugins/ddos/flowspec/doctor_stopped_record_test.go TestStoppedRecordCheckWithTheSectionUnrunOffersNoWithdrawal -->
<!-- test: internal/plugins/ddos/flowspec/doctor_stopped_record_test.go TestRecordChecksRegisterAtTheirPhases -->

Plugins declare these runtime checks in their Stage 1 registration and answer
them through their doctor callbacks, because the state they read lives in each
plugin's process:

| Check | Plugin | Reports | Code |
|-------|--------|---------|------|
| `bgp-rib-selected-output` | `bgp-rib` | a failed selected-route capture, source authorization, or destination output in that RIB process (error) | `doctor-bgp-selected-output` |
| `bgp-rib-unresolved-next-hop` | `bgp-rib` | stored BGP routes currently excluded from Phase 2 best-path selection by an unresolvable next hop, with excluded count, bounded sample, and `ze show rib bgp \| match next-hop-unresolvable` as fix (warning) | `doctor-bgp-next-hop-unresolvable` |
| `bgp-rib-unresolved-srv6-sid` | `bgp-rib` | stored BGP routes currently excluded from Phase 2 by an unresolvable SRv6 Service SID (warning) | `doctor-bgp-srv6-sid-unresolvable` |
| `bgp-rib-next-hop-metrics` | `bgp-rib` | an active forked engine `route-metrics` lookup failure leaving affected next hops fail-closed until recovery (warning) | `doctor-bgp-next-hop-metrics` |
| `bgp-rib-received-update-dropped` | `bgp-rib` | received UPDATEs dropped before storage, grouped by drop reason (warning) | `doctor-bgp-received-update-dropped` |
| `bgp-rib-runtime-health` | `bgp-rib` | unstorable negotiated families, per-peer received NLRI split failures, unannounced FlowSpec or validation gates, best-change interner overflow, RFC 4271 Section 6.3 self-next-hop exclusions, owed session-ready reports, routes that the attribute tables have no room for, and a read that keeps released attributes from being freed | `doctor-bgp-family-unstorable`, `doctor-bgp-nlri-unsplittable`, `doctor-bgp-rib-gate-unannounced`, `doctor-bgp-best-change-untracked`, `doctor-bgp-next-hop-self-excluded`, `doctor-bgp-session-ready-failed`, `doctor-bgp-rib-table-full`, `doctor-bgp-rib-long-read` |
| `bgp-rib-aggregate-suppressed` | `bgp-rib` | each configured `bgp aggregate` whose contributing routes cannot form it, with the prefix and the reason (warning). A worker keeps the same warning active on the report bus until the aggregate is created or its rule is removed <!-- source: internal/component/bgp/plugins/rib/aggregate_report.go -- aggregateSuppressedDoctorCheck, runAggregateReports --> | `doctor-bgp-aggregate-suppressed` |
| `bgp-adj-rib-in-runtime` | `bgp-adj-rib-in` | terminal validation-owner stop, per-peer RPKI validation timeouts within the last hour, unannounced FlowSpec or validation gates, failed peer-up replays, owed session-ready reports, complex NLRI key-derivation failures, and received routes that the store has no room for | `doctor-bgp-adj-rib-in-stopped`, `doctor-bgp-validation-timeout`, `doctor-bgp-rib-gate-unannounced`, `doctor-bgp-peer-up-replay-incomplete`, `doctor-bgp-session-ready-failed`, `doctor-bgp-adj-rib-in-nlri-key-failed`, `doctor-bgp-adj-rib-in-store-full` |
| `bgp-rr-replay` | `bgp-rr` | per-peer optional-replay warnings, replay and output debts, work errors, and validation queue failures | `doctor-bgp-rr-replay` |
| `bgp-rr-runtime` | `bgp-rr` | unannounced gate queries, unclaimed peer-up replay role, and owed session-ready reports | `doctor-bgp-rib-gate-unannounced`, `doctor-bgp-replay-unclaimed`, `doctor-bgp-session-ready-failed` |
| `bgp-rs-lifecycle` | `bgp-rs` | per-peer replay failures, owed source releases, unknown outputs, and owed settlement | `doctor-bgp-rs-lifecycle` |
| `bgp-rs-runtime` | `bgp-rs` | received NLRI split failures, unannounced gate queries, unclaimed peer-up replay role, owed session-ready reports, and sources paused under backpressure for at least one second | `doctor-bgp-nlri-unsplittable`, `doctor-bgp-rib-gate-unannounced`, `doctor-bgp-replay-unclaimed`, `doctor-bgp-session-ready-failed`, `doctor-bgp-rs-source-paused` |
| `bgp-bmp-runtime` | `bgp-bmp` | receiver bind or accept failures, routers refused at `max-sessions` until a session is free, collectors that failed to connect or closed an established session, until the next successful connect, aborted initial Adj-RIB snapshots, inert Loc-RIB monitoring, and, when a collector is configured, established peers not reported to collectors | `doctor-bmp-receiver-not-listening`, `doctor-bmp-receiver-full`, `doctor-bmp-collector-down`, `doctor-bmp-snapshot-aborted`, `doctor-bmp-loc-rib-inert`, `doctor-bmp-peer-not-reported` |
| `bgp-ls-export-state` | `bgp-ls-export` | failed BGP-LS topology snapshot requests, each native domain (source, protocol, instance and area) whose last snapshot was refused, until a snapshot of that domain is accepted, and failed advertisements to BGP-LS peers | `doctor-bgp-ls-export-stale` |
| `bgp-filter-family-instances` | `bgp-filter-family` | peer chains referencing a family filter with no live instance | `doctor-bgp-filter-family-no-instance` |
| `bgp-filter-irr-stored-copies` | `bgp-filter-irr` | unreadable or behind IRR stored copies, unsaved interest keys, missing IRR lists after first lookup (the list of a listen range with no member yet included), full re-admission trackers, and listen-range members refused because the filter follows its limit of 4096 | `doctor-bgp-irr-stored-copy-unreadable`, `doctor-bgp-irr-stored-copy-behind`, `doctor-bgp-irr-interest-unsaved`, `doctor-bgp-irr-list-missing`, `doctor-bgp-irr-readmit-full`, `doctor-bgp-irr-members-full` |
| `irr-datasets` | `irr` | stored IRR data that cannot be read, a refresh the IRR server or PeeringDB did not answer when due, an answer too large to store, an answer not stored or not announced to its consumers, and an enforced list the server now answers no prefix for | `doctor-irr-dataset-unreadable`, `doctor-irr-refresh-overdue`, `doctor-irr-dataset-oversized`, `doctor-irr-dataset-unpublished`, `doctor-irr-list-stale` <!-- source: internal/plugins/irr/doctor.go -- datasetCheckDecl, answerDoctorCheck --> |
| `bgp-gr-runtime` | `bgp-gr` | each configured graceful restart family Ze omitted from capability 64 or 71, with the peer, the family and the reason (warning), in every network instance, whichever instance the last commit changed; LLGR egress state that is not loaded, so long-lived stale routes are withdrawn from every neighbor (error); and, for each peer, the last capability 64 or 71 that could not be read, in the peer's OPEN or in the OPEN Ze sent, until a later OPEN is read or the connection ends (warning) | `doctor-bgp-gr-capability`, `doctor-bgp-llgr-egress-unloaded`, `doctor-bgp-gr-capability-decode` |
| `bgp-healthcheck-runtime` | `bgp-healthcheck` | DOWN or timed-out healthcheck probes (a probe that decided DOWN with `interval 0` and is dormant included), probes whose last command to `bgp-watchdog` failed (no peer has the group, or the plugin did not answer), and unapplied or unremoved service IPs | `doctor-bgp-healthcheck-down`, `doctor-bgp-healthcheck-watchdog-failed`, `doctor-bgp-healthcheck-ip-unapplied` |
| `bgp-watchdog-runtime` | `bgp-watchdog` | owed session-ready reports from the watchdog plugin | `doctor-bgp-session-ready-failed` |
| `bgp-role-runtime` | `bgp-role` | routes dropped or suppressed by RFC 9234 role/OTC checks in the last hour and sessions refused with Role Mismatch | `doctor-bgp-role-routes-dropped`, `doctor-bgp-role-mismatch` |
| `bgp-rpki-runtime` | `bgp-rpki` | VRP, ASPA, or revalidation tracker tables at the 1,000,000 cap and RTR session groups with no cache in sync once a first attempt has finished or has run for more than a minute | `doctor-rpki-table-full`, `doctor-rpki-cache-down` |
| `ldp-label-entries` | `ldp` | an egress pop or transit swap LDP wants on `mpls-fib` that no writer carried out (remote bindings reach table-0 IP routes via `sysrib`, where FIB failures raise `fib-sync-failure`) | `doctor-fib-mpls-no-writer` |
| `rsvp-te-label-entries` | `rsvp-te` | a transit swap/pop or private-table facility-backup bypass (`TableID != 0`) on `mpls-fib` that a writer refused on apply or a replay did not restore, until a later apply of the same slot succeeds (table-0 ingress LSPs reach the FIB via `locrib` / `sysrib`) | `doctor-fib-mpls-no-writer` |
| `rsvp-te-dropped-messages` | `rsvp-te` | RSVP messages dropped, the last one less than an hour ago, because their IP TTL ran out in transit, because this router's addresses could not be read, or because the LSP table was full, with the count since the engine started and the last source and destination (warning). Each code is also raised as an error event, at most once in ten minutes | `doctor-rsvpte-ttl-exhausted`, `doctor-rsvpte-address-lookup-failed`, `doctor-rsvpte-lsp-table-full` |
| `ospf-sr-label-entries` | `ospf` | a Segment Routing transit swap, pop, or Adj-SID pop on `mpls-fib` that no writer carried out, or transit labels OSPF cannot program on `mpls-fib` when forked (primary Prefix-SID pushes ride on OSPF's `locrib.Path` via `routeinstall.Sink` when forked, with FIB failures under `fib-sync-failure`) | `doctor-fib-mpls-no-writer` |
| `bgp-epe-label-entries` | `bgp-epe` | a PeerNode SID label no writer installed or removed as EPE wants | `doctor-fib-mpls-no-writer` |
| `fib-vpp-label-entries` | `fib-vpp` | label entries or labeled ingress routes installed without their path MTU; a label route a previous run left in VPP that could not be removed | `doctor-fib-vpp-mpls-path-mtu`, `doctor-fib-vpp-mpls-stale-label` |
| `fib-vpp-stale-routes` | `fib-vpp` | an IP route or labeled push a previous run left in VPP that could not be removed, IP tables that could not be read, or no FIB source to mark routes with | `doctor-fib-vpp-stale-route` |
| `fib-vpp-srv6` | `fib-vpp` | an SRv6 ownership reconciliation failure blocking mutations, or an SRv6 service route refused because durable daemon state is unavailable, no active `segment-routing srv6 locator` can be resolved or the locator is exhausted (with the `set segment-routing srv6 locator` or `set fib vpp srv6 locator` fix), VPP does not hold its table, or VPP steering failed; a former main table that could not be cleaned; steering left in a former main table once the replay window is over, with the `vppctl` command that removes it (warning); confirmed live policies whose BSID lies outside the active configured locator prefix after a live locator change (warning); silent otherwise | `doctor-fib-vpp-srv6-refused`, `doctor-fib-vpp-srv6-former-table`, `doctor-fib-vpp-srv6-former-locator` |
| `fib-vpp-table-id` | `fib-vpp` | a committed `fib vpp table-id` the current VPP writer does not use yet, with both tables and a restart of Ze as fix (warning); or a non-zero writer table absent from VPP `ip_table_dump`, pausing stale-route sweep (error) | `doctor-fib-vpp-table-id-pending`, `doctor-fib-vpp-table-missing` |
| `fib-vpp-refused-routes` | `fib-vpp` | a route refused because its table, or the table its next hop is looked up in, is one no route can name, or because it names no table, with the publishing protocol and whether VPP keeps an earlier version of the route | `doctor-fib-vpp-route-refused` |
| `fib-vpp-route-failures` | `fib-vpp` | a route, or its withdrawal, that VPP refused or did not answer for, or that `fib-vpp` could not carry out, with its failure age (`firstFailed`), the reason, and a restart of Ze as fix, until a later change of the route succeeds; a route `fib-vpp-srv6` reports is left out (error) | `doctor-fib-vpp-route-failed` |
| `fib-vpp-no-writer` | `fib-vpp` | a running `fib-vpp` plugin with no open VPP FIB writer for non-socket, non-FIB-source causes (such as `vpp` not running or missing event bus), silent when `fib-vpp-stale-routes` or `doctor-vpp-unreachable` owns the fault (error) | `doctor-fib-vpp-no-writer` |
| `fib-vpp-source-priority` | `fib-vpp` | VPP holds the source of Ze's routes at the priority an older Ze registered, so every Linux route hides Ze's, with a restart of VPP as fix (warning) | `doctor-fib-vpp-source-priority` |
| `fib-vpp-linux-routes` | `fib-vpp` | a route typed by hand in Linux that VPP prefers to Ze's, with the prefix, the VPP table, whether VPP forwards by it or drops the traffic, and `ip route del <prefix>` as fix; or VPP did not list its routes, so Ze cannot tell; read from VPP at each answer (warning) | `doctor-fib-vpp-linux-route` |
| `firewall-vpp-orphan-nat` | `firewall-vpp` | surviving Ze-tagged (`ze/` or `ze-nat/`) NAT44 static mappings left in VPP after failed orphan cleanup while VPP is connected, ignoring untagged mappings (warning) | `doctor-firewall-vpp-orphan-nat` |
| `traffic-vpp-orphan` | `traffic-vpp` | surviving Ze-owned policers (`ze/<iface>/<class>`) or classify tables (`steerSessionTag` `0x5a655443`) left in VPP after failed cleanup or deleted-interface retention while VPP is connected, ignoring untagged objects (warning) | `doctor-traffic-vpp-orphan` |
| `fib-p4-refused-routes` | `fib-p4` | a route outside the main table, refused because the P4 switch has one forwarding table, or a route that names no table | `doctor-fib-p4-route-refused` |
| `ipsec-state-scope` | `ike` | a missing, partial or unreadable complete state-scope receipt with configured IPsec peers, before a Child SA attempt; the finding retains the shared installation validator's cause and native kernel-build repair commands | `doctor-ipsec-state-scope` |
| `ipsec-spd-install` | `ike` | a WAN policy-interface bind (`vpn ipsec interface`) that was unset, unresolvable, or conflicted with another SPD on the dataplane at start; the SPD catch-all (`vpn ipsec unmatched`) the dataplane refused at start, or a bound XFRM interface's own final entry it refused at start or on an address event, so that default discard is not in force (on Linux XFRM until Ze's retry, every 10 seconds, installs it); an if_id 0 exemption of a bound XFRM interface the dataplane refused on the last full install pass, so the traffic routed into that interface is dropped; an operator SPD entry the dataplane refused at start (on Linux XFRM until Ze's retry, every 10 seconds while the catch-all is in, installs it); a tunnel hold (`tunnel-hold`) that the dataplane refused at start or on a retry (`doctor-ipsec-spd-install-refused`), or did not delete when a peer left (`doctor-ipsec-spd-undo-incomplete`); a selector where a failed undo, removal, or Child SA policy change left the dataplane disagreeing with the running configuration, with its direction, selector, priority and the dataplane's answer | `doctor-ipsec-spd-interface-unresolvable`, `doctor-ipsec-spd-interface-conflict`, `doctor-ipsec-spd-catch-all-missing`, `doctor-ipsec-spd-exemption-missing`, `doctor-ipsec-spd-install-refused`, `doctor-ipsec-spd-undo-incomplete` |
| `ipsec-takeover` | `ike` | after a ze that was killed or restarted, on the Linux kernel and on VPP: a takeover of its IPsec rules that waits, so no peer starts (error), and an old rule or SA that the kernel or VPP did not remove (error). On VPP alone: an entry that Ze cannot read (warning); an interface that VPP did not release (error); and each peer whose traffic is dropped until its tunnel is back, with its networks and the command that ends it (info for the first 2 minutes, then warning) | `doctor-ipsec-takeover-waits`, `doctor-ipsec-spd-undo-incomplete`, `doctor-ipsec-tunnel-hold` |
| `ipsec-old-rules` | `ike` | in a build with VPP: VPP holds the IPsec rules of Ze, and no IPsec of this ze uses them, because `vpn ipsec` is absent, names another backend, or was left out by the start. VPP is asked at each answer, with a limit of 2 seconds, and a VPP that does not answer gives no finding here. The fix names the correction of `vpn ipsec` first, and the restart of VPP only for an operator who wants no IPsec there (warning) | `doctor-ipsec-old-rules-kept` |
| `ipsec-old-kernel-rules` | `ike` | on Linux, in `ze doctor` and `ze show doctor`: the kernel holds policies with an index of Ze's IPsec, and no engine has the sign that it uses them (warning); the process of another user has the sign (warning); `ze doctor` without the right to read them (info) | `doctor-ipsec-old-rules-kept` |
| `ipsec-source-guard` | `ike` | an IPv6 address of a bound XFRM interface whose tunnel-source guard the kernel refused, its source rule or the publish of the nft table `ze_ipsec_source_guard`, so its if_id 0 source exemption stays uninstalled and IPv6 host traffic from it routed into the interface is dropped at the DISCARD catch-all, with the interface, the address, the refused step, the cause the kernel's answer gives and that cause's fix | `doctor-ipsec-source-guard-missing` |
| `ipsec-spd-forward-bypass` | `ike` | an installed operator SPD bypass with a port, on a dataplane with a forward lookup (XFRM) whose kernel does not reassemble forwarded fragments first (no capability bit 3, or a receipt Ze could not read), whose local prefix is not one address the host holds now, so forwarded traffic on its ports misses it (RFC 4301 Section 7.4); a commit refuses such an entry and a start installs and logs it. Ze's runtime kernel gathers fragments, so the entry is projected and nothing is reported | `doctor-ipsec-spd-forward-bypass` |
| `ipsec-ike-socket-bypass` | `ike` | an IKE socket the engine holds whose per-socket IPsec bypass the kernel refused, with the socket and the kernel's answer | `doctor-ipsec-ike-socket-bypass` |
| `ddos-local-drop` | `ddos-local` | a change of the drop rule that the firewall refused or the kernel did not confirm, with the victim, the cause and `ze show firewall ruleset` as fix (error) | `doctor-ddos-local-drop-not-applied` |
| `anomaly-shape-rules` | `anomaly-shape` | a change of the source rules that the firewall refused or the kernel did not confirm, with the sources, the cause and `ze show firewall ruleset` as fix (error) | `doctor-anomaly-shape-rules-not-applied` |
| `l2tp-shaper-apply` | `l2tp-shaper` | a subscriber session whose rate the traffic backend refused at session-up, at a rate change or when traffic control loaded a backend, or that lost its rate because traffic control stopped or failed to start, with the interface, the cause and `ze show l2tp shaper` as fix, or the `tc qdisc` command that makes the interface usable; an interface whose original queueing the backend refused to restore after its session ended, with the departed subscriber, the cause, and as fix the command the backend names or else `ze show warnings` (warning) | `doctor-l2tp-shaper-not-applied`, `doctor-l2tp-shaper-not-restored` |
| `routing-rule-delete` | `routing-table` | a stale or rolled-back standalone kernel fwmark `ip rule` that failed to delete during reconcile, rollback, or shutdown, retained in `pendingDeletes` and retried until a later reconcile deletes it cleanly (warning) | `doctor-routing-rule-delete-failed` |
| `policyroute-next-hop` | `policy-routes` | each next hop of an installed policy whose route the kernel does not hold, with the table and the interface it waits for; read from the kernel at each answer, so it goes once the route is there (warning) | `doctor-policy-route-next-hop` |
| `policyroute-left` | `policy-routes` | the table `ze_pr`, routing rules and next-hop routes that no installed policy uses, each with the reason its delete failed, and the command that deletes the first; read from the kernel at each answer, whether or not the plugin is loaded; and a `ze_pr` that still matches the old device of an interface, because the firewall refused the new table (warning) | `doctor-policy-route-left` |
| `policyroute-guard-addresses` | `policy-routes` | a network instance whose addresses Ze could not read, or could not write to its sets in `ze_pr`, so a policy on it can send packets for the router away; Ze tries again every 5 seconds, and the finding goes at the first success (warning) | `doctor-policy-route-guard-addresses` |
| `policyroute-held` | `policy-routes` | an interface that a policy steers or reaches a next hop over, and that the kernel has in another network instance than the configuration, so the packets the policy steers are dropped or the next-hop route is absent; both places and the command that ends it, or the reason of a failed read or update that Ze tries again every 5 seconds; silent during a reload until it is older than 10 minutes, the longest a commit takes, when Ze looks at the interface again; or an interface that Ze could not hold when policy routing ended during the commit that moves it, reported at once (warning) | `doctor-policy-route-held` |
| `policyroute-member` | `policy-routes` | a policy of the default instance whose pattern or device name fits the device of a member of a network instance, so Ze leaves the packets of that member out of the policy; the policy, the member and the change of the policy that ends it (warning) | `doctor-policy-route-member` |
| `iface-network-instances` | `iface` | what the kernel holds of each named network instance of the applied config: its VRF device missing, down, with another table or without Ze's mark, a VRF device made by hand that has its table, its unreachable default routes, an interface that is not in its instance or is in one the config does not put it in, the l3mdev rule or the local rule missing or misplaced, and an `l3mdev_accept` setting that is not 0 (errors); an interface with no device yet, a rule of another program before 1001, a device an earlier config left, an interface that a policy names in a VRF device made by hand, and each read that failed (warnings); the rules that act after the table of a VRF device made by hand (information). With no named instance and no VRF device it reads the VRF devices only and reports nothing. With no daemon, only the kernel capability check answers for an instance | `doctor-instance-device`, `doctor-instance-member`, `doctor-instance-rules`, `doctor-instance-sockets` <!-- source: internal/component/iface/doctor_instance.go -- instanceDoctorCheck, checkInstances --> |
| `kernel-route-import` | `kernel` | a main routing table the plugin cannot open or follow, for both address families, with the cause and that cause's fix (error); a system with no such table, with `delete kernel` as fix (error); a family whose last round of reads failed, with the cause and that cause's fix (warning). A finding goes once a round of reads of the family succeeded, or, for a failed read, once no route is left to read for. The plugin answers an error while its importer does not run | `doctor-kernel-routewatch-down`, `doctor-kernel-routes-unreadable` |

The VPP interface backend, `internal/plugins/iface/vpp`, registers its checks of the
Linux devices of VPP interfaces with `diagnostic.RegisterDoctorCheck()`:

| Check | Phase | Reports | Code |
|-------|-------|---------|------|
| `vpp-lcp-netns` | `post-config` | a `vpp lcp netns` that Ze does not run in, cannot compare, or that is absent (warning) | `doctor-vpp-lcp-netns` |
| `vpp-lcp-plugin` | `post-config` | a running VPP without `linux_cp_plugin.so` (error), or one that did not answer (warning) | `doctor-vpp-lcp-plugin` |
| `vpp-lcp-name` | `post-config` | a port, VLAN or tunnel with a name VPP cannot give a Linux device (warning, or error when a BGP neighbor has its local address there) | `doctor-vpp-lcp-pair` |
| `vpp-host-routes` | `post-config` | the BGP neighbors outside every configured prefix, with no `fib kernel` block (warning) | `doctor-vpp-host-routes` |
| `vpp-lcp-netns-observed` | `runtime` | the namespace VPP uses, when Ze does not run there or cannot tell (warning) | `doctor-vpp-lcp-netns` |
| `vpp-lcp-pair` | `runtime` | each interface the last apply left without its Linux device, with the reason and its VLANs (warning) | `doctor-vpp-lcp-pair` |
| `iface-vpp-name-map` | `runtime` | a connected VPP whose interface name map failed to populate or stayed empty while interfaces are configured, silent while VPP is stopped or unreachable (error) | `doctor-iface-vpp-name-map-empty` |
| `iface-vpp-dad` | `runtime` | a connected VPP interface monitor whose `ip6_dad` setup failed or is inactive, silent when active or while VPP is stopped or unreachable (warning) | `doctor-iface-vpp-dad-inactive` |

Two checks share `doctor-vpp-lcp-pair`, and no fault is reported twice: the backend
sends no request for a refused name and records nothing for it, because the
configuration alone shows that fault.
<!-- source: internal/plugins/iface/vpp/doctor.go -- vppDoctorChecks -->
<!-- source: internal/plugins/iface/vpp/doctor_lcp_config.go -- checkVPPLCPNames, checkVPPHostRoutes -->
<!-- source: internal/plugins/iface/vpp/doctor_lcp_pair.go -- checkVPPLCPPairs -->
<!-- source: internal/plugins/iface/vpp/doctor_runtime.go -- checkIfaceVPPNameMap, checkIfaceVPPDAD -->
<!-- test: internal/plugins/iface/vpp/register_test.go TestLCPNameLimit, TestDoctorVPPHostRoutes -->
<!-- test: internal/plugins/iface/vpp/doctor_runtime_test.go TestDoctorIfaceVPPNameMapEmpty, TestDoctorIfaceVPPDADInactive -->

The VPP component registers one more kind of check for the packages that use a
VPP plugin. Each `vpp-startup-<name>` check runs when the config needs the
plugin, asks the VPP on `vpp api-socket` for its message table, and answers an
error that names the plugin and the feature when the plugin's messages are
missing. A VPP that cannot be asked is a warning. A config that needs the plugin
and has no `vpp` block is an error.

| Check | Registered by | Plugin | Code |
|-------|---------------|--------|------|
| `vpp-startup-firewall-acl` | `internal/plugins/firewall/vpp` | `acl_plugin.so` | `doctor-vpp-acl-plugin` |
| `vpp-startup-firewall-nat` | `internal/plugins/firewall/vpp` | `nat_plugin.so` | `doctor-vpp-nat-plugin` |
| `vpp-startup-vxlan-tunnel` | `internal/plugins/iface/vpp` | `vxlan_plugin.so` | `doctor-vpp-vxlan-plugin` |
| `vpp-startup-gre-tunnel` | `internal/plugins/iface/vpp` | `gre_plugin.so` | `doctor-vpp-gre-plugin` |
| `vpp-startup-firewall-limit` | `internal/plugins/firewall/vpp` | `policer_plugin.so` | `doctor-vpp-firewall-policer-plugin` |
| `vpp-startup-traffic-policer` | `internal/plugins/traffic/vpp` | `policer_plugin.so` | `doctor-vpp-traffic-policer-plugin` |
| `vpp-startup-pppoe-policer` | `internal/component/l2tp/plugins/pppoe-vpp` | `policer_plugin.so` | `doctor-vpp-pppoe-policer-plugin` |
| `vpp-startup-pppoe` | `internal/component/l2tp/plugins/pppoe-vpp` | `pppoe_plugin.so` | `doctor-vpp-pppoe-plugin` |

Each feature that needs the policer plugin has its own code, because one code
belongs to one check.
<!-- source: internal/plugins/traffic/vpp/register_startup.go -- init -->
<!-- source: internal/component/l2tp/plugins/pppoe-vpp/startup.go -- registerStartup, registerPolicerStartup -->
<!-- source: internal/component/vpp/startup_doctor.go -- registerStartupDoctor, checkStartupDoctor -->
<!-- source: internal/plugins/firewall/vpp/register_startup.go -- init -->
<!-- source: internal/plugins/iface/vpp/register_startup.go -- init -->
<!-- test: internal/test/cli/vpp_plugin_doctor_linux_test.go TestDoctorReportsMissingVPPPlugin -->

The VPP component (`internal/component/vpp`) also registers its Linux-only
host-tuning and DPDK readiness checks in `post-config`, and its
`diagnostic.Register` codes so `ze show diagnostic` explains each finding:

| Check | Reports | Codes |
|-------|---------|-------|
| `vpp-bundle` | why the last start of VPP was refused (`/run/ze-vpp/start-refusal`), a running VPP that was not checked (`/run/ze-vpp/start-check`, a warning), a running VPP without a plugin that the configuration enables (`/run/ze-vpp/start-modules` against `startup.conf`, a warning), and what would refuse the next start: no VPP in `ze` or in the folder, a folder whose bundle has another identity or whose files differ from their checksums, or a host that refuses an executable memory file. A start that lacked memory, a VPP that did not load what it was given, and a damaged VPP inside `ze` are known only once a start was tried ([vpp-direct-start.md](vpp-direct-start.md)) | `doctor-vpp-bundle-missing`, `doctor-vpp-bundle-mismatch`, `doctor-vpp-bundle-damaged`, `doctor-vpp-memory-refused`, `doctor-vpp-memory-short`, `doctor-vpp-module-missing`, `doctor-vpp-not-checked`, `doctor-vpp-process` |
| `vpp-unit` | missing `ze-vpp@.service` template unit, missing polkit rule or polkit `< 0.106` unit control, Ze VPP running outside `ze-vpp@<release>.service` (with PID, cgroup/unit, start-record/manifest match, and the command that ends that VPP and then starts the unit), or foreign VPP on Ze API socket (with PID, socket path, cgroup/unit, start-record/digest status, D-5 refusal to program/signal, and fix; never reads `/proc/<pid>/exe`) | `doctor-vpp-unit-missing`, `doctor-vpp-unit-control`, `doctor-vpp-outside-unit`, `doctor-vpp-not-ours` |
| `vpp-start-method` | detected start-method prerequisites (`CAP_NET_ADMIN`/`CAP_NET_RAW` or `RLIMIT_MEMLOCK < 256 MiB` without `CAP_IPC_LOCK` under `exec`; `ze-vpp@<release>.service` `User=` mismatch or signal-0 pidfd failure, `RestartUSec > vpp.recovery.deadline`, or `ze.service` `Requires=`/`BindsTo=`/`PartOf=` coupling under `systemd`), deferring unit/polkit faults to `vpp-unit` | `doctor-vpp-start-method` |
| `vpp-recovery` | active failure recovery (loss cause, since when, D-4 state, next step, including `ops.runOnce` crash-loop backoff), withdrawal (`recovery-deadline` or `crash-loop`, restarts inside window, next attempt), remaining crash-loop stability wait on return, or `interface backend vpp` configured while `vpp` is not running (`runtime`) | `doctor-vpp-recovery` |
| `vpp-runtime-stats` | VPP statistics socket/connection failure, degraded `vpp-stats` health probe, telemetry poll failure (`statsUp == 0`), or all stat groups disabled, staying silent before first poll or while VPP is stopped or unreachable (`runtime`) | `doctor-vpp-stats` |
| `vpp-port-absent` | configured Ethernet port (identified by `os-name` or `match mac`) absent in VPP and since when; Ze binds and brings it up when it appears (`runtime`) | `doctor-vpp-port-absent` |
| `vpp-hugepages` | missing, clamped, or insufficient boot-time hugepage reservations (per-node on multi-socket systems, global on single-node systems) | `doctor-vpp-hugepages` |
| `vpp-cpu-isolation` | VPP workers pinned to unisolated CPUs, unknown isolation, or zero CPUs left for Linux | `doctor-vpp-cpu-isolation` |
| `vpp-numa-alignment` | DPDK PCI NICs and VPP workers spanning different NUMA nodes, or active `kernel.numa_balancing` on multi-node hosts | `doctor-vpp-numa-alignment` |
| `vpp-smt-siblings` | VPP worker cores sharing an SMT physical core with an unisolated, non-worker sibling | `doctor-vpp-smt-siblings` |
| `vpp-dpdk` | missing VFIO kernel modules, absent PCI devices, unreadable original driver/override state (`doctor-vpp-dpdk`), or a configured DPDK PCI device left bound to `vfio-pci` while VPP is stopped (`doctor-vpp-dpdk-left-bound`) | `doctor-vpp-dpdk`, `doctor-vpp-dpdk-left-bound` |
| `vpp-dpdk-queues` | configured non-zero DPDK `rx-queues`/`tx-queues` whose `ETHTOOL_GCHANNELS` bounds are unreadable on a kernel-bound or unbound NIC (silent on `vfio-pci` and readable over-max NICs, which `config-semantics` reports once under `config-host-backend`) | `doctor-vpp-dpdk-queues-unreadable` |

The VPP packages register two live health rows whose manual doctor mappings are:

- `vpp-stats` (`internal/component/vpp/runtime_stats_doctor.go`) maps to `vpp-runtime-stats` (`doctor-vpp-stats`).
- `vpp` (`internal/plugins/iface/vpp/health.go`) maps to `vpp-api-socket` (`doctor-vpp-unreachable`) and `vpp-recovery` (`doctor-vpp-recovery`).

The VPP component also registers `doctor-vpp-dpdk-queues-skipped` for startup
warnings emitted when `writeStartupConf` omits an over-maximum queue directive
instead of blocking boot, and `config-semantics` maps `diagnostic.IsHostVerdict`
verifier refusals to `config-host-backend` so `ze doctor` agrees with
`ze config validate`.
<!-- source: internal/component/vpp/register_linux.go -- vppLinuxDoctorChecks -->
<!-- source: internal/component/vpp/bundle.go -- vppBundleDoctorCheck, checkVPPBundle, storedStartFindings, nextStartRefusal -->
<!-- source: internal/component/vpp/register_doctor_codes.go -- doctorDiagnosticCodes -->
<!-- source: internal/component/vpp/doctor_dpdk_linux.go -- vppDPDKDoctorCheck, checkVPPDPDK -->
<!-- source: internal/component/vpp/doctor_numa_linux.go -- vppNUMAAlignmentDoctorCheck -->
<!-- source: internal/component/vpp/doctor_smt_linux.go -- vppSMTSiblingsDoctorCheck -->
<!-- source: internal/component/vpp/doctor_queue_linux.go -- vppDPDKQueuesDoctorCheck -->
<!-- source: internal/component/vpp/doctor_recovery.go -- vppRecoveryDoctorCheck, vppStartMethodDoctorCheck, vppPortAbsentDoctorCheck -->
<!-- source: internal/component/vpp/runtime_stats_doctor.go -- checkRuntimeStats, telemetryStatsDoctorFinding -->
<!-- source: internal/component/vpp/process_identity.go -- formatOutsideUnitDiagnostic, formatNotOursDiagnostic -->
<!-- test: internal/component/vpp/doctor_codes_test.go TestEveryNewCodeIsDeclared -->
<!-- test: internal/component/vpp/doctor_dpdk_linux_test.go TestDoctorVPPDPDKLeftBound -->
<!-- test: internal/component/vpp/doctor_linux_test.go TestDoctorVPPFindingsHaveFix -->
<!-- test: internal/component/vpp/runtime_stats_doctor_test.go TestDoctorVPPStatsPollingFailure -->
<!-- test: internal/component/vpp/doctor_recovery_test.go TestRecoveryDoctorReportsEachState, TestOutsideUnitDoctorNamesProcessUnitAndFix, TestNotOursDoctorNamesStartRecordAndFix, TestPortAbsentDoctorNamesPort, TestStartMethodDoctorChecks, TestDoctorVPPRecoveryRunOnceAndStopped -->

What each finding means, and the stale-label sweep behind the
`doctor-fib-vpp-mpls-stale-label` code, are in
`docs/architecture/mpls/mpls-kernel.md`, "Doctor checks". The stale IP route
sweep behind `doctor-fib-vpp-stale-route` is in
`docs/architecture/fib/fib-vpp-route-ownership.md`. The table mapping behind
`doctor-fib-vpp-route-refused` and the record behind `doctor-fib-vpp-route-failed`
are on the same page, with the order of VPP's sources behind
`doctor-fib-vpp-source-priority` and `doctor-fib-vpp-linux-route`. The SRv6 refusal and
ownership-restore behavior behind `doctor-fib-vpp-srv6-refused`, the leftover
steering behind `doctor-fib-vpp-srv6-former-table`, and the former-locator policy
warning behind `doctor-fib-vpp-srv6-former-locator` are in
`docs/architecture/fib/fib-depth-4-srv6.md`, "Ownership and restart".
<!-- source: internal/plugins/ldp/doctor_label.go -- labelEntriesCheckDecl -->
<!-- source: internal/plugins/rsvpte/doctor_label.go -- labelEntriesCheckName -->
<!-- source: internal/plugins/rsvpte/dropped_messages.go -- droppedMessages.findings -->
<!-- source: internal/plugins/fib/vpp/doctor_label.go -- labelEntriesCheckDecl -->
<!-- source: internal/plugins/fib/vpp/doctor_route.go -- staleRoutesCheckDecl -->
<!-- source: internal/plugins/fib/vpp/doctor_srv6.go -- srv6CheckDecl, srv6DoctorFindings -->
<!-- source: internal/plugins/fib/vpp/doctor_refused.go -- refusedRoutesCheckDecl, refusedRouteDoctorFindings -->
<!-- source: internal/plugins/fib/vpp/doctor_reply_timeout.go -- routeFailuresCheckDecl, routeFailureDoctorFindings -->
<!-- source: internal/plugins/fib/vpp/route_failure.go -- routeFailure -->
<!-- source: internal/plugins/fib/vpp/doctor_no_writer.go -- noWriterCheckDecl, noWriterDoctorFindings -->
<!-- source: internal/plugins/firewall/vpp/nat_doctor_linux.go -- firewallVPPOrphanNATDoctorCheck, checkFirewallVPPOrphanNAT -->
<!-- source: internal/plugins/traffic/vpp/doctor_linux.go -- trafficVPPOrphanDoctorCheck, checkTrafficVPPOrphan -->
<!-- source: internal/plugins/fib/p4/doctor_refused.go -- refusedRoutesCheckDecl, refusedRoutes.findings -->
<!-- source: internal/component/ike/engine/doctor_state_scope.go -- stateScopeCheckDecl, answerStateScope -->
<!-- source: internal/component/ike/engine/doctor_spd_install.go -- spdInstallCheckDecl -->
<!-- source: internal/component/ike/engine/doctor_source_guard.go -- sourceGuardCheckDecl -->
<!-- source: internal/component/ike/engine/doctor_ike_socket_bypass.go -- ikeSocketBypassCheckDecl -->
<!-- source: internal/component/ike/engine/doctor_runtime.go -- engineDoctorChecks -->
<!-- source: internal/plugins/routingtable/register_doctor_codes.go -- routingRuleDeleteCheckDecl, codeRoutingRuleDeleteFailed -->
<!-- source: internal/plugins/routingtable/rule_reconcile.go -- routingRuleReconciler.doctorDeleteFindings -->
<!-- source: internal/plugins/kernel/register_doctor_codes.go -- routeImportCheckDecl -->
<!-- source: internal/plugins/kernel/doctor.go -- routeObserver.findings, noteFollowFaultFor, noteReadFaultFor, reportLostEventsFor -->
<!-- test: internal/plugins/kernel/doctor_test.go -- TestKernelDoctorReportsATableItCannotFollow, TestKernelDoctorReportsTheFamilyItCannotRead, TestKernelDoctorRefusesWhenTheImporterDoesNotRun, TestKernelReportsLostEventsOncePerInterval -->

Route events that Linux dropped are no finding of `kernel-route-import`, because the
`kernel` plugin reads the table again by itself. It raises them as an error event
under `doctor-kernel-route-events-lost`, at most once in ten minutes, with the
number of losses since it started and `ze show errors` as fix, so `recent-events`
shows them.

The `l2tp-shaper` findings are report-bus warnings the running plugin raises, so
its callback reads them. A
session's not-applied warning, its subject the subscriber ID, is cleared by a
later applied rate or by the session's session-down. The shaper keeps a session
whose rate the backend refused, so that rate can come from a rate-change event, a
confirmed CoA transaction, or the backend that traffic control loads next: the
traffic engine calls `applyOwnedRates` then. After a refused rate-change event the
shaper applies the previous rate again, and the warning says whether that rate is in
force. A refused CoA transaction raises the warning only when the previous rate is
refused too. An interface's not-restored warning,
its subject the interface, is cleared by the next successful program or restore
of that interface, and by a backend load. A rate change for a session the shaper no longer holds is no
problem site: the RADIUS CoA listener emits that event only after the shaper's
`request l2tp shaper rate` transaction committed, and `prepareRate` refuses a
subscriber the shaper does not know, so a miss is a session that ended since. It
logs at `Debug`.
<!-- source: internal/component/l2tp/plugins/shaper/doctor.go -- shaperHealthDeclaration, checkShaperHealth, reportNotApplied, reportNotRestoredTarget -->
<!-- source: internal/component/l2tp/plugins/shaper/shaper.go -- onSessionUp, onSessionRateChange, onSessionDown, applyOwnedRates, programQoS -->
<!-- source: internal/component/l2tp/plugins/shaper/rate_transaction.go -- prepareRate, applyRate -->
<!-- source: internal/component/l2tp/plugins/authradius/coa.go -- applySubscriberCoA -->
<!-- test: internal/component/l2tp/plugins/shaper/doctor_test.go TestShaperDoctorCheckAnswersRetainedWarning -->
<!-- test: internal/component/l2tp/plugins/shaper/doctor_test.go TestShaperSessionDownClearsNotAppliedOfUnshapedSession -->

The `container` plugin, in a build with `ze_container`, declares six runtime
checks over its supervisor records (`791`–`795`, `797`) plus six spanning
runtime checks (`806`–`811`). Each reads state inside the plugin's process, and
its finding names the container and the command that fixes it:

| Check | Order | Reports | Code |
|-------|-------|---------|------|
| `container-out-of-memory` | 791 | a container the kernel killed for memory | `doctor-container-out-of-memory` |
| `container-process-limit` | 792 | a container that reached its process limit | `doctor-container-process-limit` |
| `container-stop-killed` | 793 | a container that outlived its stop timeout and was killed | `doctor-container-stop-killed` |
| `container-cleanup-incomplete` | 794 | a container that left processes, a control group or a mount behind | `doctor-container-cleanup-incomplete` |
| `container-failed` | 795 | an enabled container whose last start failed, as an error, with the step, its cause and the fix that refusal names | `doctor-container-failed` |
| `container-stopped` | 797 | a container that ended on its own with a non-zero exit status and stays stopped | `doctor-container-stopped` |
| `container-image-absent` | 806 | a container in `waiting-image` whose image is not in the store, with `ze create container image reference REFERENCE` as fix | `doctor-container-image-absent` |
| `container-restarting` | 807 | a container that restarted 3 or more times since its last 60 s stable run, with `ze show container log \| limit name NAME` as fix | `doctor-container-restarting` |
| `container-store-orphan` | 808 | a writable layer or persistent volume in the store that the configuration no longer declares, with `ze clear container layer name NAME` or `ze delete container volume name VOLUME instance NAME` as fix | `doctor-container-store-orphan` |
| `container-session-process-survived` | 809 | a shell session process that survived `SIGHUP` and `SIGKILL` after its session ended, with `ze request container restart name NAME` as fix | `doctor-container-session-process-survived` |
| `container-terminal-refused` | 810 | a container that sent an invalid non-PTY-master descriptor over the console socket during shell setup, with `ze show container log \| limit name NAME` as fix | `doctor-container-terminal-refused` |
| `container-unhealthy` | 811 | a running container whose configured `health-check` reached `retries` consecutive failures past `start-period`, with `ze show container list \| limit name NAME \| extensive` as fix | `doctor-container-unhealthy` |

The six spanning checks (`container-image-absent`, `container-restarting`,
`container-store-orphan`, `container-session-process-survived`,
`container-terminal-refused`, and `container-unhealthy`) also register their
event codes on the report bus so active findings raise and clear consistently
(`docs/architecture/container/operator-surface.md`, "Spanning doctor checks";
`docs/architecture/container/runtime.md`, "Entering a running container" and
"Periodic health-check probes").
<!-- source: internal/plugins/container/doctor.go -- runtimeDoctorChecks, spanningDoctorChecks, orderImageAbsent, orderRestarting, orderStoreOrphan, orderSessionProcessSurvived, orderTerminalRefused, orderUnhealthy, codeUnhealthy, registerSpanningEventCodes, supervisor.answerDoctorCheck, supervisor.answerUnhealthy -->

Two runtime checks (`Order: 796` and `Order: 812`) read the image store
rather than the supervisor's records, through the store's seams
(`StoreChecker` and `StoreUsageChecker`), and the plugin also registers six
fetch event codes on the report bus:

| Check | Order | Reports | Code |
|-------|-------|---------|------|
| `container-store` | 796 | a store root under the data directory that cannot be used: no data directory, absent, a symbolic link, not a folder, owned by another user, open to group or others, on a read-only filesystem, or refusing writes (`checkStoreWritable`: `Fstatfs` `ST_RDONLY` + `Faccessat` `W_OK` on Linux; `Access` on non-Linux), as an error, with the store's own fix | `doctor-container-store-unwritable` |
| `container-store` | 796 | for a usable root, a filesystem holding less free space than the store's reserve (the larger of 64 MiB and 5% of the filesystem), or whose free space cannot be read, as a warning naming the free bytes and the reserve, with the store's own fix | `doctor-container-store-full` |
| `container-storage-usage` | 812 | a capped writable layer or persistent volume whose kernel ext4 project-quota usage is at or above 90% of its hard limit, as a warning naming the instance (and volume), the usage and the limit in MiB, and the fix. For a layer: `set container instance <inst> storage <MiB>` with a larger value, `ze request container restart name <inst>` when a larger cap is configured but not applied, or `ze clear container layer name <inst>` with the reason when no larger cap helps. Of a configured container only the layer of the current image is reported. For a volume: `set container instance <inst> volume <vol> size <SIZE>` | `doctor-container-storage-full` |

The checks open and inspect the store without creating or modifying any file. A
store with no folder of its own, such as the runtime's fixture store in a
functional-test build, answers no finding. The reserve is the one a fetch
refuses on, read by the same store function, and is a warning because the
images already in the store keep serving their containers. The six fetch event
codes (`doctor-container-registry-unreachable`,
`doctor-container-registry-auth-refused`, `doctor-container-image-not-found`,
`doctor-container-image-digest-mismatch`, `doctor-container-image-refused`, and
`doctor-container-fetch-no-space`) are raised at warning severity on the report
bus by `reportFetchOutcome` (`imagestore/fetch.go`) with the completed reference
as subject, and cleared on failure code change, fetch success, or image deletion
(`clearDeletedImageIssue` in `imagestore/delete.go`). IPC failures on the
report bus are logged at WARN under `diagnostic.CodeDoctorInternalDefect` with
the event code in `issue` (`docs/architecture/container/image-store.md`,
"Doctor codes").
<!-- source: internal/plugins/container/doctor_store.go -- storeDoctorChecks, registerStoreEventCodes, answerStoreUsable, answerStorageUsage, storeFinding -->
<!-- source: internal/plugins/container/imagestore/store.go -- CheckStore, CheckStoreSpace -->
<!-- source: internal/plugins/container/imagestore/quota.go -- CheckStorageUsage -->
<!-- source: internal/plugins/container/imagestore/writable_linux.go -- checkStoreWritable -->
<!-- source: internal/plugins/container/imagestore/writable_other.go -- checkStoreWritable -->
<!-- source: internal/plugins/container/imagestore/fetch.go -- isFetchEventCode, reportFetchOutcome -->
<!-- source: internal/plugins/container/imagestore/delete.go -- clearDeletedImageIssue -->

The plugin's network package declares eight runtime checks through the
plugin's sibling seam (`RegisterSiblingDoctorCheck`), orders 798 to 805,
answered in the plugin's process:

| Check | Order | Code | Severity | Reports |
|-------|-------|------|----------|---------|
| `container-port-blocked` | 798 | `doctor-container-port-blocked`, `doctor-container-port-policy-indeterminate` | warning | a published port blocked by a forward-hook drop chain with no accepting term naming the network bridge as output interface or the container address as destination (`doctor-container-port-blocked`, with `set firewall` lines), or a forward-hook drop chain whose accepting destination-address term references an unavailable sourced or dynamic policy address-group (`doctor-container-port-policy-indeterminate`) |
| `container-network-device-conflict` | 799 | `doctor-container-network-device-conflict` | error | a foreign or unmarked kernel device occupying a configured `zcn-NAME` bridge name |
| `container-network-device-state` | 800 | `doctor-container-network-device-state` | error | a non-conflict bridge apply failure, or a configured `zcn-NAME` bridge that is absent, administratively down, or missing a gateway address |
| `container-link-attach-failed` | 801 | `doctor-container-link-attach-failed` | error | a container whose veth link pair could not be created or whose previous links could not be cleaned up |
| `container-address-overlap-learned` | 802 | `doctor-container-address-overlap-learned` | warning | a non-`zcn-`, non-`zc-` host interface holding an address inside a configured container network prefix |
| `container-translation-not-applied` | 803 | `doctor-container-translation-not-applied` | error | a failure building or applying the plugin's `ze_container` or `ze_container6` translation tables |
| `container-forwarding-disabled` | 804 | `doctor-container-forwarding-disabled` | warning | `net.ipv4.conf.all.forwarding` or `net.ipv6.conf.all.forwarding` set to `0` on Linux while a configured container network uses that family |
| `container-resolver-empty` | 805 | `doctor-container-resolver-empty` | warning | a started container with neither `name-server` entries nor any non-loopback router DNS server (inherited via `dnssource.Follower`; never reads host `/etc/resolv.conf`) |

`container-port-blocked` judges the committed firewall config (plus the
firewall component's applied destinations view when a forward-hook term names a
sourced policy address-group). The remaining seven checks report bridge, link,
overlap, translation-table, forwarding, and resolver state owned by the
network package (`docs/architecture/container/network.md`, "The firewall policy
and the port-blocked check" and "Kernel enrolments and network doctor checks").
<!-- source: internal/plugins/container/network/policy.go -- checkPortBlocked, codePortBlocked, codePortPolicyIndeterminate, orderPortBlocked, portPolicy, answerPortBlocked -->
<!-- source: internal/plugins/container/network/doctor.go -- diagnosticCodes, manager.doctorChecks, answerNetworkDeviceConflict, answerNetworkDeviceState, answerLinkAttachFailed, answerAddressOverlapLearned, answerTranslationNotApplied, answerForwardingDisabled, answerResolverEmpty -->
<!-- source: internal/plugins/container/network/doctor_linux.go -- probeForwardingDisabled -->
<!-- source: internal/plugins/container/network/doctor_other.go -- probeForwardingDisabled -->
<!-- source: internal/plugins/container/sibling.go -- RegisterSiblingDoctorCheck -->

There is one phase set and one registry. A second registry of daemon-only
checks would let a check pick the one the local route happens to run, so the
phase is the only place that says when a check runs.

`internal/core/drift` also registers a `DoctorPhaseRuntime` check,
`dataplane-drift` (`Order: 860`, component `drift`), under code
`doctor-dataplane-drift`. It calls `drift.CheckAll`, which runs local drift
checkers and fans out over `ze-plugin-callback:drift-check` to every live
internal or forked plugin that declared Stage 1 `drift-subsystems` (`firewall`,
`fib-kernel`, `fib-vpp`, `interface`, `ipsec`). Each check has 15 seconds and all of
them have 30 (`docs/architecture/diagnostics/production-diagnostics.md`, "The limits
of a check"). Every
subsystem reporting `drifted` or `error` emits a warning `Diagnostic` with fix
`ze show system drift`; clean and `unavailable` subsystems emit nothing.
`CodeDoctorDataplaneDrift` is also a report-bus event code, because the
background monitor of the same package raises it as a warning for a `drifted`
subsystem (`docs/architecture/diagnostics/production-diagnostics.md`,
"Background drift monitor"). The check reads the dataplane again and answers for
the code, so one drifted subsystem gives one row in `show doctor`.
<!-- source: internal/core/drift/register.go -- CodeDoctorDataplaneDrift, checkDataplaneDrift -->
<!-- source: internal/core/drift/monitor.go -- raiseWarning -->
<!-- source: internal/core/drift/drift.go -- CheckAll, Register, RegisterRemoteCollector -->
<!-- source: internal/component/plugin/server/drift.go -- collectPluginDrift, queryPluginDrift -->

`internal/component/config/system` registers the runtime `dns-no-server` check (`doctor-dns-no-server`), which lists up to 16 waiting names (and counts the rest) when features need DNS resolution with no usable configured or learned server, emitting the `system name-server` / `system dns-source` fix or the 5-line fleet-frozen fix on a managed client and clearing once a usable server is selected. `cmd/ze/hub` registers two logging runtime checks: `log-syslog-pending` (`doctor-log-syslog-pending`) while any remote `system log syslog host` awaits DNS resolution or connection with entries buffered in `system log buffer`, and `log-syslog-restart` (`doctor-log-syslog-restart`) when a live reload changes `system log syslog` targets so running handlers and forked plugins still send to boot-time destinations until `run request restart`. In offline `ze doctor` (no running daemon), reachability probes see only configured `system name-server` entries (plus `--system-name-server` / `ze.system.name-server` overrides) and report hostname targets as `"not checked, no DNS server in the configuration"` (or `"not checked, system name-server <ip> states no source-address"`) rather than unreachable when no usable DNS server is configured.
<!-- source: internal/component/config/system/dns_no_server.go -- checkDNSNoServer, DNSNoServerDiagnostic -->
<!-- source: cmd/ze/hub/log_syslog_pending.go -- checkLogSyslogPending, syncSyslogPendingReports -->
<!-- source: cmd/ze/hub/log_restart_report.go -- checkLogSyslogRestart, reconcileLogSyslogRestartReport -->
<!-- source: internal/core/diagnostic/doctor_probe.go -- DoctorNoDNSServerReason -->

The system RIB declares `rib-routing-view` through its SDK registration. It
reports initialization, reconstruction and retained failure with
`doctor-rib-routing-view-unavailable`. A complete selected snapshot or local
authoritative scan becomes healthy after its forwarding output is acknowledged.
A reset clears readiness until reconstruction succeeds. This callback reads
the consumer's own monitor in both internal and external placement. Its fix
uses the configured instance name acknowledged by the daemon:
`ze request plugin restart <configured-name>`.
When a declared callback can no longer answer because its plugin stopped or
lost its connection, the daemon retains the `doctor-plugin-unreachable`
finding and its cause, with the same configured instance's restart command.

Each plugin generation that declares Stage 1 `DoctorChecks` owns one `doctorWorker`.
`superviseProcess` starts it through `startDoctorWorker` and joins it before
`applyFailurePolicy` (like `drainCaller`). A plugin that declares no checks
starts no worker. On `show doctor`, `collectDoctorChecksFrom` skips the calling
plugin, orders each plugin's checks by `(order, name)`, and calls
`Server.RunDoctorChecks` with no per-request goroutines.

Different plugins run concurrently across their workers, while one plugin's
checks run serially to match the SDK loop. Each worker buffers 16 requests
(`doctorWorkerQueueDepth`, twice SSH's `defaultMaxSessions = 8`). Concurrent
`show doctor` calls queue and run each check once per request. A request past
`doctorQueueWait` (5 s) or on a stopped worker reports `doctor-plugin-unreachable`
with fix `ze request plugin restart <plugin>`.

The worker discards already-expired requests unrun. From pickup, each check has
`plugin.DoctorCheckTimeout` (5 s), and all the checks of one plugin have
`plugin.DoctorBatchTimeout` (10 s) together. So the plugins take 15 s at most, the
5 s in the queue included, whatever their number and the number of their checks.
A check can have no answer for two reasons:

| What ran out | The checks with no answer | Fix |
|--------------|---------------------------|-----|
| The 5 s of one check | That check, and every later check of the plugin, which is not asked again: it answers one request at a time, so each would wait for the same handler | `ze request plugin restart <plugin>` |
| The 10 s of the plugin | The check in progress and every later one. The plugin is slow, and is not known to hang, so no restart is named | `ze show system goroutines \| limit plugin <plugin>` |

Each of them gets its own `doctor-plugin-unreachable` warning, which says `not
checked` and why (`DoctorUncheckedError`), so a check that did not run never looks
like one that passed. It also adds no `ownedCodes`, so `recent-events` stays
visible. Finally, `collectDoctorChecksFrom` sorts all assembled plugin findings by
`(Order, plugin, check)`.
<!-- source: internal/component/plugin/doctor_limits.go -- DoctorQueueWait, DoctorCheckTimeout, DoctorBatchTimeout, DoctorPluginsTimeout -->
<!-- source: internal/component/plugin/server/doctor_worker.go -- executeBatch, DoctorUncheckedError -->
<!-- source: internal/component/doctor/cmd/show.go -- failedCheckDiagnostic -->
<!-- test: internal/component/plugin/server/doctor_batch_limit_test.go TestDoctorHungPluginEndsItsBatchInOneLimit, TestDoctorSlowChecksStopAtTheBatchLimit -->
<!-- test: internal/component/doctor/cmd/show_unchecked_test.go TestShowDoctorNamesEachUncheckedCheck, TestShowDoctorDoesNotRestartASlowPlugin -->
<!-- source: internal/component/sysrib/doctor_route_view.go -- routeViewDoctorDeclarations, findings -->
<!-- source: internal/component/sysrib/register.go -- runRouteViewPlugin -->
<!-- source: internal/component/plugin/server/doctor_worker.go -- doctorWorker, startDoctorWorker, doctorWorkerQueueDepth, RunDoctorChecks -->
<!-- source: internal/component/plugin/server/failure_policy.go -- superviseProcess -->
<!-- source: internal/component/doctor/cmd/show.go -- HandleDoctor, answerDaemonDoctor, collectDoctorChecksFrom, perCheckTimeout, doctorQueueWait -->
<!-- source: pkg/plugin/rpc/types.go -- DoctorPhaseRuntime -->
<!-- source: internal/component/doctor/registry.go -- RunRuntimeChecks -->
<!-- source: internal/component/plugin/registry/doctor.go -- validateDoctorCheckDef -->
<!-- source: internal/component/plugin/server/startup.go -- refuseDoctorCheckDeclaredTwice -->
<!-- source: internal/component/config/system/doctor_dns_source.go -- dnsSourceDoctorCheck, dnsSourceFindings -->
<!-- test: internal/component/doctor/registry_test.go TestDoctorRuntimePhaseRunsOnlyThroughTheRuntimeRunner -->
<!-- test: internal/component/doctor/cmd/show_test.go TestDoctorRuntimePhaseRunsOnDaemonRoute -->
<!-- test: internal/component/doctor/cmd/show_test.go TestDoctorPluginRuntimeCheckRunsOnce -->
<!-- test: internal/component/doctor/cmd/show_test.go TestCollectDoctorChecksConcurrent -->
<!-- test: internal/component/plugin/server/doctor_worker_test.go TestDoctorWorkerLifecycle -->
<!-- test: internal/component/plugin/server/startup_doctor_test.go TestRefuseDoctorCheckDeclaredTwice -->
<!-- test: internal/component/config/system/doctor_dns_source_test.go TestDNSSourceChecksRegisterRuntimePhase -->

## The local route asks the running daemon first

`ze doctor` answers for the box, and the runtime rows exist only in the
running daemon, so the local route asks the daemon before it answers alone
(`answerLocalWith`). It resolves the daemon's SSH address as every `ze <verb>`
daemon command does (`sshclient.DaemonAddress`), probes its listener with a
connect that reads no credential (`sshclient.ProbeDaemon`), logs in with
the credentials `ze init` stored (`sshclient.LoadCredentialsNoPrompt`, which
never prompts), and sends `show doctor | raw`. When the daemon answers, its
answer, runtime and plugin rows included, is drawn by the local renderer with
the local exit code, and a typed `| json` renders it instead, with the same exit
code: 1 when the box is not ready (`exitNotReady`). doctor declares no flag, so
a flag typed after it gets the ordinary refusal of a flag the path does not
declare, with the fix `show command help "doctor"`. A daemon
"answers" only when that ask returns a doctor result of this schema: a
process that exists but refuses the login has not answered. The first three
steps are one function, `sshclient.ReachDaemon`, which answers the step it
stopped at; `ze config validate` takes the same walk before it sends a config
to the daemon, and each command words its own fix per step.

`askDaemonOverSSH` bounds the SSH ask to 67 s (`daemonDoctorTimeout`) through
`sshclient.ExecCommandRawContext`. That budget covers the connection
(`sshclient.ConnectTimeout`, 20 s), the checks of the plugins
(`plugin.DoctorPluginsTimeout`, 15 s), the drift sweep (`drift.SweepTimeout`, 30 s),
and a 2 s margin.
`dialDaemonContext` gives the TCP connection 10 s, and then the SSH key exchange and
password auth together `ze.ssh.handshake.timeout`, 10 s by default. An earlier
deadline of `ctx` bounds both. It checks
context expiry and timeouts before `*LoginRefused`, so an auth timeout never
reads as a refused login. Once connected, `execCommandContext` clears the
handshake deadline and closes the client via `context.AfterFunc` if `ctx` ends
during exec.

When no daemon answers, the local route runs its own checks and adds one
`doctor-runtime-not-checked` warning. Its message says the runtime checks need
the running daemon and why none answered; its fix line is the command that
gets an answer:

| Why no daemon answered | Fix |
|------------------------|-----|
| Nothing listens at the daemon's SSH address | `ze start` |
| A daemon listens, but this account has no stored credentials, or the login or the ask failed (including a `daemonDoctorTimeout` expiry) | `ze cli --user <name> -c "show doctor"` |
| The daemon's answer is not a doctor result this `ze` reads | `ze show doctor` |
| The daemon's SSH address could not be read from the store | `ze status` |
| `config <file>` names standard input or a file outside the daemon's config directories | `ze doctor` |

The last row keeps the answer about the file the operator named: the daemon
reads a config file only from its own config directories
(`command.CallerPath`), so it would refuse the file or answer for another.
The local route sends `show doctor config <file>` only for a file the daemon
route admits, and otherwise answers that file itself, with the row. The row is
a warning, so it never makes a box not ready on its own.

```
WARN  [doctor-runtime-not-checked] runtime checks did not run: they need the running daemon, and none answered: no daemon listens at 127.0.0.1:2222 (...); this answer holds only the checks ze doctor runs in its own process
      fix: ze start
```
<!-- source: internal/component/doctor/local_route.go -- answerLocalWith, askDaemonDoctor, askDaemonOverSSH, askDaemonOverSSHWithTimeout, daemonDoctorTimeout, runtimeNotChecked -->
<!-- source: internal/component/cli/sshclient/client.go -- DaemonAddress, ProbeDaemon, ExecCommandRawContext, execCommandContext -->
<!-- source: internal/component/cli/sshclient/answer.go -- dialDaemonContext -->
<!-- source: internal/component/cli/sshclient/reach.go -- ReachDaemon -->
<!-- test: internal/component/doctor/answer_test.go TestDoctorRuntimePhaseNotRunLocally -->
<!-- test: internal/component/doctor/answer_test.go TestDoctorLocalRouteAsksReachableDaemon -->
<!-- test: internal/component/doctor/answer_test.go TestDoctorLocalRouteNoCredentialsAnswersLocally -->
<!-- test: internal/component/doctor/answer_test.go TestAskDaemonOverSSHTimeoutFallsBackLocally -->
<!-- test: internal/component/cli/sshclient/exec_timeout_test.go TestExecCommandRawContextBoundsHandshakeAndExec -->

## Three severities

A finding carries one of three severities (`diagnostic.Severity`):

| Severity | Text tag | Readiness | Counted as |
|----------|----------|-----------|------------|
| `error` | `ERROR` | makes the box not ready, and `ze doctor` exits 1 | an error |
| `warning` | `WARN` | the box stays ready | a warning |
| `info` | `INFO` | the box stays ready | nothing: the summary line counts errors and warnings only |

An `info` row is a fact that is not a problem by itself: the checks that can
judge its impact report that impact under their own codes. A plugin's
doctor-check answer may carry any of the three; `show doctor` maps any other
severity to `warning`, and the text report draws and counts one that reaches it
anyway as a warning, so an unrecognized finding is never shown as less than a
problem. JSON carries the severity as written, under `severity`.

The daemon's capability inventory is the `info` row of the `daemon-capabilities`
runtime check, under `doctor-daemon-capability-missing`: the capabilities of
the daemon set the running daemon lacks, each with what it serves, or that Ze
cannot determine them. A config that uses nothing a missing capability serves
runs without it, so the row never warns. Its fix is
`privilege.CapabilityRemedy` for the capabilities it names, which offers the
systemd unit rewrite only when the daemon runs under `ze.service`
(`docs/architecture/system-architecture.md`, "Capabilities without root").

```
INFO  [doctor-daemon-capability-missing] The ze daemon runs without CAP_BPF (eBPF: IPsec ESP form fast path, IPsec override guard, traffic-usage). This is not a problem by itself: each configured feature that needs one checks for it and reports its own impact.
      fix: restart ze as root, or holding CAP_BPF: grant it as an ambient capability from whatever starts ze, or run sudo setcap cap_bpf+ep on the ze binary
```
<!-- source: internal/core/diagnostic/types.go -- SeverityError, SeverityWarning, SeverityInfo -->
<!-- source: internal/component/doctor/doctor.go -- outputText -->
<!-- source: internal/component/doctor/answer.go -- readyOf -->
<!-- source: internal/component/doctor/cmd/show.go -- normalizeSeverity -->
<!-- source: internal/component/doctor/checks_daemon_capabilities.go -- checkDaemonCapabilities, daemonCapabilitiesMissing, daemonCapabilitiesUnknown -->
<!-- test: internal/component/doctor/render_info_test.go TestRenderDoctorInfoIsNotAProblem -->
<!-- test: internal/component/doctor/checks_daemon_capabilities_test.go TestDaemonCapabilitiesCheck -->

## Every finding names the command that fixes it

A doctor diagnostic carries `fix`: the command or config statement the
operator runs to clear the problem, alone and with no label, as an operator
error holds its fix (`internal/core/opererr`). The text report draws it on a
line of its own under the finding, behind a `fix: ` label; JSON carries it
under the `fix` key, omitted when the finding names none, on `ze doctor '|' json`
and on `show doctor` through every surface. A plugin's doctor-check answer
carries the same `fix` key, and both plugin bridges keep it through one
mapping (`doctor.PluginDiagnostic`).

```
ERROR [doctor-fixture-down] fixture is down
      fix: ze start
```

Some causes have several remedies, and no one command clears them. The finding then
names the command that prints the remedies, `ze show diagnostic <code>`, as
`doctor-vpp-lcp-pair` does.
<!-- source: internal/plugins/iface/vpp/doctor_lcp_pair.go -- lcpPairDiagnostic -->

`fix` is not `repair` or `fix-safety`. `repair` names a candidate automated
repair an agent may apply (an id and a summary), and `fix-safety` grades how
safe that repair is. A finding may carry `fix` with neither, and `fix` never
holds a repair id.
<!-- source: internal/core/diagnostic/types.go -- Diagnostic -->
<!-- source: internal/component/doctor/doctor.go -- outputText -->
<!-- source: internal/component/doctor/checks_plugin_registry.go -- PluginDiagnostic -->
<!-- test: internal/component/doctor/render_fix_test.go TestRenderDoctorPrintsFixOnItsOwnLine -->
<!-- test: internal/component/doctor/cmd/show_test.go TestCollectPluginDoctorChecksCarriesFix -->

## Usable disk capacity

`ze doctor` warns below 5% available space on the config filesystem; exactly
5% is healthy. A filesystem reporting zero total blocks is an error, not a
healthy result. Nonpositive available block counts, including FreeBSD's signed
deficits, mean zero usable space rather than a large unsigned capacity.

Doctor, support-bundle disk accounting and the free-space helper share
allocation-free block normalization and overflow-safe arithmetic. Percentages
are rounded down and capped at 100. Support reports available space, excluding
reserved blocks, as `free-bytes`; it caps that count at the total before
calculating `used-bytes`. Byte capacities that exceed `uint64`, or a nonpositive
block size, return an error rather than wrapped capacity. Support retains its
zero-total record with zero used percentage; doctor's stricter zero-total
diagnostic remains unchanged.
<!-- source: internal/core/diskspace/accounting.go -- UsableBlocks, Percent, Bytes -->
<!-- source: internal/core/diskspace/diskspace.go -- Free -->
<!-- source: internal/component/doctor/checks_storage.go -- checkDiskSpace, checkDiskSpaceBlocks -->
<!-- source: internal/component/support/disk_unix.go -- collectDiskInfo, diskUsageFromBlocks -->

## Persistent storage smaller than its disk

On an appliance the installer grows the persistent partition and its
filesystem to the disk after it writes the whole image. A system written to its
disk another way, whose growth failed at install, or whose persistent partition
an install over a finished install kept (an in-place update neither mounts nor
grows partition 4), keeps a partition smaller than its disk. The `storage-grown`
check reports all three as a warning under `doctor-storage-not-grown`, with the
device, the size in use and the size of the disk, and `request system storage
grow` as its fix. The installer logs a failed growth under the same code. It
links no component, so it spells the code and the fix itself, and
`TestInstallerSpellsTheStorageDoctorCode` compares both with the check's.

The check has three other answers. Storage that reaches its disk reports
nothing. A system with nothing mounted on the persistent mount point reports
nothing, because it has no storage to grow. A state that cannot be read is a
warning that carries the cause, with `show host | storage` as its fix, because
storage that was not measured may be smaller than its disk.

The host component owns the state and reads it. It cannot register the check:
`internal/core/diagnostic` imports the host component for the platform type,
so the import back would be a cycle. The check and its diagnostic code are
therefore registered by `internal/plugins/host-cmd/cmd`, for the appliance
platform only, in the `pre-config` phase: it reads the disk and no config.

`DetectPersistentStorage` reads the mount table, sysfs sizes, the ext4
superblock, the GPT table, and the project-quota probe. When `Growth` is
`PersistentGrowthGrown`, the check reports nothing. When `Growth` is
`PersistentGrowthUnknown` (or reading fails with a non-absence error), the
check reports a warning carrying the cause with `show host | storage` as its
fix. When `Growth` is `PersistentGrowthNotGrown`, it reports the warning
naming the device and both sizes with `request system storage grow` as its fix.
<!-- source: internal/plugins/host-cmd/cmd/storage_grown_doctor.go -- checkStorageGrown, readPersistentStorage, binarySize, storageGrownDoctorCheck -->
<!-- source: internal/plugins/host-cmd/cmd/register_doctor_codes.go -- codeDoctorStorageNotGrown, storageNotGrownCodeMeta, init -->
<!-- source: internal/component/host/storage_linux.go -- DetectPersistentStorage, ResolvePersistentMount -->
<!-- source: internal/component/host/inventory.go -- PersistentStorage, PersistentGrowth, PersistentMount, ErrNoPersistentStorage -->
<!-- source: internal/install/disk/run.go -- reportStorageNotGrown -->
<!-- test: internal/plugins/host-cmd/cmd/storage_grown_doctor_test.go TestStorageDoctorReportsStorageSmallerThanDisk -->
<!-- test: internal/plugins/host-cmd/cmd/storage_grown_doctor_test.go TestInstallerSpellsTheStorageDoctorCode -->
<!-- test: internal/plugins/host-cmd/cmd/storage_grown_doctor_test.go TestStorageGrownCodeIsDeclaredByItsOwner -->

## Appliance kernel provenance and discrepancy check

On a Ze appliance, the `host-kernel-audit` pre-config check compares the
running Linux kernel against `/etc/ze/kernel-manifest.json` in the active
read-only root slot. It uses `host.DefaultKernelAuditDetector().DetectKernelAudit()` and registers in
`internal/plugins/host-cmd/cmd` for the same import-cycle reason as
`storage-grown`. A malformed, oversized, or incomplete manifest raises a warning
under `doctor-host-kernel-manifest-malformed` with
`show system kernel | provenance` as its fix. A mismatch in release,
architecture, ELF build-id, config SHA-256, or installed `/lib/modules` raises
a warning under `doctor-host-kernel-discrepancy` with
`show system kernel | verification` as its fix. Verified appliances and
externally managed Linux hosts (`host-managed`) produce no finding.
<!-- source: internal/plugins/host-cmd/cmd/kernel_audit_doctor.go -- checkKernelAudit, detectKernelAudit, kernelAuditDoctorCheck -->
<!-- source: internal/plugins/host-cmd/cmd/register_doctor_codes.go -- codeDoctorHostKernelManifestMalformed, codeDoctorHostKernelDiscrepancy, kernelManifestMalformedCodeMeta, kernelDiscrepancyCodeMeta, init -->
<!-- test: internal/plugins/host-cmd/cmd/kernel_audit_doctor_test.go TestKernelAuditDoctorCheck -->

## Host resources that grow toward exhaustion

The host trend monitor (`docs/architecture/host/observability.md`, "The trend
monitor") lives in the daemon, so its checks take the `runtime` phase. The
package that registers them is `internal/component/host/trend`, not the host
component, for the import cycle the section above names.

| Runtime check | Registered by | Reports | Code |
|---------------|---------------|---------|------|
| `host-trend-monitor` | the monitor's own file | the monitor not running, with the restart for this process as fix (`trend.NotRunningFix`, worded by `privilege.RestartRemedy`: `sudo systemctl restart ze` only when ze runs under ze.service, otherwise `ze signal stop`, then a start the way ze was started), because the daemon's system start starts it; and each rule whose latest read failed, naming the path and the error, with `show host trend` | `doctor-host-trend-not-running`, `doctor-host-trend-unreadable` |
| `host-trend-kernel-memory` | the kernel-memory rule's file | the rule's standing warning, with the message and the fix the report bus holds; no row while the rule is quiet, warming up or not present | `doctor-host-kernel-memory-growth` |

Every row is a warning: the box still reads ready. Because each runtime check
declares the code it reports, `recent-events` skips those warnings
(`ownedCodes`) and adds no second row. A rule check answers nothing while the
monitor is not running, so the monitor check reports that once. A new rule
registers its own check from its own file, with `ruleCheck` as the function.
<!-- source: internal/component/host/trend/register.go -- checkMonitor, ruleCheck -->
<!-- source: internal/component/host/trend/register_kernel_memory.go -- the host-trend-kernel-memory registration -->
<!-- test: internal/component/host/trend/trend_doctor_linux_test.go TestTrendDoctorCheckRowFollowsRuleState -->
<!-- test: internal/component/host/trend/trend_doctor_test.go TestTrendMonitorNotRunningIsReported -->

## Kernel capabilities: one enrolment, three callers

Configured L2TP, kernel PPPoE and PPPoE clients inspect the same positive
[compiled original-resource PPP support](../research/l2tpv2-ze-integration.md).
The registered checks retain separate role paths. A capability declaration
does not grant authority over a channel, unit or transport.
<!-- source: internal/component/l2tp/ppp/kernel/original_attachment_linux.go -- originalAttachmentDoctorCheck -->

A subsystem needs a kernel feature the host can lack. MPLS forwarding needs an
AF_MPLS table. IPsec needs the XFRM dataplane. Ze does not discover the absence
when the first labeled route or the first Child SA fails: it asks before it
starts, and it refuses.

The enrolment is `internal/component/kernelcap`. A subsystem registers from its
OWN package, and the registration carries five things: the subsystem name, the
kernel feature, the configuration that requires it, the two diagnostic codes,
and two functions. `InUse` reads the parsed config tree. `Probe` reads the host.

<!-- source: internal/component/kernelcap/kernelcap.go -- Capability, MustRegister, Evaluate, Refuse -->
<!-- source: internal/component/ike/engine/kernelcap_linux.go -- the ipsec enrolment -->
<!-- source: internal/plugins/fib/kernel/kernelcap_linux.go -- mpls, mpls-transit-mtu, srv6-encap, srv6-forward-ttl, srv6-forward-frag -->
<!-- source: internal/component/ike/dataplane/kernelcap_linux.go -- xfrmKernelCapabilities -->

The XFRM backend enrols what it needs beyond the netlink socket, all with
`Degrades`, because an IPsec configuration can still work without any one of
them:

| Subsystem | Kernel symbol | Probe |
|-----------|---------------|-------|
| `ipsec-mobike` | `CONFIG_XFRM_MIGRATE` (Linux 7.2 on) | `XFRM_MSG_MIGRATE_STATE` naming no SA: `ESRCH` is the handler running, `EINVAL` a kernel before 7.2, `ENOPROTOOPT` the handler built out |
| `ipsec-esp-ipv4`, `ipsec-esp-ipv6` | `CONFIG_INET_ESP`, `CONFIG_INET6_ESP` | `XFRM_MSG_UPDSA` of an AES-GCM SA that cannot exist: `EPROTONOSUPPORT` is no ESP type for the family |
| `ipsec-transform-<name>` | the crypto symbol of each transform | the same update carrying the transform: `ENOSYS` or `ENOENT` is the kernel lacking it |

The transform rows are DERIVED from the backend's algorithm tables
(`xfrmEncNames`, `xfrmAEADNames`, `xfrmAuthNames`), one per distinct kernel
transform, so a cipher the backend learns to install is asked about with no
edit to the enrolment. The update probes need `CAP_NET_ADMIN`. The kernel
builds the whole state, algorithms, ESP type and keyed crypto transform, before
it looks for the SA to replace, and the update names a reserved SPI (RFC 4303
Section 2.1) between documentation addresses, so `ESRCH` proves every piece
exists while nothing was installed.

<!-- source: internal/component/l2tp/kernelcap_linux.go -- l2tpKernelCapabilities -->
<!-- source: internal/component/l2tp/pppoe/kernelcap_linux.go -- pppoeKernelCapability -->
<!-- source: internal/plugins/iface/netlink/kernelcap_linux.go -- ifaceKernelCapabilities -->
<!-- source: internal/component/kernelcap/probe_family_linux.go -- GenericNetlinkFamily, PPPoXProtocol -->

The tunnel and access subsystems enroll the pieces they cannot work without, so
none carries `Degrades` and each refuses a start when its configuration is in
use. They replace the `/proc/modules` lookups the doctor once made for L2TP and
PPPoE, which read "not loaded" for a built-in module and for one the kernel
loads on demand:

| Subsystem | Kernel symbol | In use when | Probe |
|-----------|---------------|-------------|-------|
| `l2tp` | `CONFIG_L2TP` | an `l2tp` block whose `enabled` is not false | generic netlink `CTRL_CMD_GETFAMILY` for `l2tp`: `ENOENT` is no family after the controller's module request |
| `l2tp-ppp` | `CONFIG_PPPOL2TP` | the same | open and close an `AF_PPPOX` `PX_PROTO_OL2TP` socket: `EAFNOSUPPORT` or `EPROTONOSUPPORT` is absent |
| `pppoe` | `CONFIG_PPPOE` | `pppoe { enabled true }` | the same socket with `PX_PROTO_OE` |
| `wireguard` | `CONFIG_WIREGUARD` | a `wireguard` interface under the kernel backend | generic netlink family `wireguard` |
| `xfrm-interface` | `CONFIG_XFRM_INTERFACE` | an `xfrm` interface under the kernel backend | `RTM_NEWLINK` with `NLM_F_CREATE` for kind `xfrm` and interface id 0, inside a throwaway network namespace: `EINVAL` is `xfrmi_newlink` refusing id 0 after the kind resolved, `EOPNOTSUPP` is "Unknown device type" |

The kernel interface backend checks the driver for the configured link.
Dummy, veth and bridge links each have their own driver. A cross-connect needs
the `veth` driver, because its two ports are one veth pair. A unit with a
`vlan-id` needs `8021q`. An untagged unit can use an arbitrary unit number.
The nine tunnel choices use six drivers. GRE and GRETAP share `ip_gre`,
their IPv6 counterparts share `ip6_gre`, and `ip6tnl` and `ipip6` share
`ip6_tunnel`. The remaining drivers are `ipip`, `sit` and `vxlan`.
A named network instance needs `vrf`, also when the config has no
`interface` block. A VRRP group needs `macvlan`. A PPPoE client needs `pppoe` even when the
box runs no access concentrator.

Other checks follow the feature that installs a rule or opens a socket.
For example, Ze checks TCP MD5 for a peer with an effective key or a
dynamic template that supplies one. Policy rules and static routes
that use named tables require multiple tables for the address family
they select. A configured IPv4 static route with several next hops
requires IPv4 multipath support.

A module check uses the same driver name for loading and probing. A
kernel option with no independent module is checked in `/proc/config.gz`.
The owner enrols either through `kernelcap.MustRegisterModule` or
`kernelcap.MustRegisterOption`, handing a `kernelcap.Capability` literal that
spells its subsystem, kernel symbol, configuration leaf, predicate and both
codes (`doctor-<subsystem>-unavailable`, `doctor-<subsystem>-unknown`) as
literals or constants. The registration sets the probe, the module source and
the order, and registers the explanation of both codes. A code is never built
from the subsystem name at run time, because the doctor-coverage gate reads
codes from the source ("Every problem site names a doctor code"). An
enrolment derived from a table writes its codes in the table's rows, or, when
the rows are derived from another declaration, shares one pair of constants:
the NAT companions of the conntrack helpers share
`doctor-conntrack-nat-helper-unavailable` and
`doctor-conntrack-nat-helper-unknown`, as the helpers themselves share
`doctor-conntrack-helper-unavailable` and `doctor-conntrack-helper-unknown`.
A kernel that hides its configuration gives an unknown result for such
an option. Run `ze doctor` to check the active configuration or
`ze doctor kernel-capabilities` to check all registered features.

<!-- source: internal/component/kernelcap/requirements_linux.go -- MustRegisterModule, MustRegisterOption -->
<!-- source: internal/plugins/iface/netlink/register_link_requirements_linux.go -- tunnelInUse, vlanInUse -->
<!-- source: internal/component/bgp/config/register_kernelcap_linux.go -- bgpTCPMD5InUse -->
<!-- source: internal/plugins/policyroute/register_kernelcap_linux.go -- policyRuleInUse -->
<!-- source: internal/plugins/routingtable/register_kernelcap_linux.go -- routingRuleInUse -->
<!-- source: internal/plugins/static/register_kernelcap_linux.go -- staticTableInUse, staticMultipathInUse -->

The `container` plugin enrols `container-cpu-limit` (`Order: 790`,
`CONFIG_CFS_BANDWIDTH`) and `container-quota` (`Order: 791`, `CONFIG_QUOTA`),
both in `DoctorPhasePostConfig` and in use when the configuration holds a
container instance whose `enabled` is not false. Both call `sysctlPresence`:
`cpuLimitProbe` checks whether `/proc/sys/kernel/sched_cfs_bandwidth_slice_us`
exists, and `quotaProbe` checks whether `/proc/sys/fs/quota` exists (returning
`unknown` when the parent procfs directory cannot be read, never `absent`).
Data-directory ext4 project-quota enforcement is checked separately by the
post-config host check `container-storage-quota` (`Order: 792`), which calls
`checkStorageQuotaDir(storageQuotaDataDir(), storageQuotaProbe)`, walking up
to the nearest existing ancestor of the data directory (warning without probing
`"."` when unset), reporting `doctor-container-storage-quota-unavailable`
(error) for `StateNotEnforced` or `StateNoFeature` and
`doctor-container-storage-quota-unknown` (warning) otherwise, both naming
`export ZE_DATA_DIR=<ext4-with-prjquota>`. Their codes
(`doctor-container-kernel-cpu-limit-{unavailable,unknown}`,
`doctor-container-kernel-quota-{unavailable,unknown}`, and
`doctor-container-storage-quota-{unavailable,unknown}`) register from the
plugin's package, never from the always-on code table, because a build can
leave the plugin out (`docs/architecture/container/runtime.md`, "The kernel
requirement"; `docs/architecture/container/image-store.md`, "Doctor codes").
<!-- source: internal/plugins/container/kernelcap_linux.go -- containerKernelCapabilities, containerInUse, cpuLimitProbe, quotaProbe, sysctlPresence -->
<!-- source: internal/plugins/container/doctor_host_linux.go -- registerHostDoctorChecks, checkContainerStorageQuota, checkStorageQuotaDir -->

The firewall checks the selected table family and the expressions each
rule uses. These include connection tracking and marks, address translation,
logging, rate limits, reject replies and routing lookups. A masquerade
rule needs the NAT chain driver and masquerade expression. It does not
need the separate SNAT and DNAT expression. Control-plane protection,
connection-tracking helpers and container networks also declare the
kernel dependencies of the rules and links they create themselves.

<!-- source: internal/plugins/firewall/nft/register_expressions_linux.go -- firewallNATInUse, firewallCTInUse -->
<!-- source: internal/plugins/container/register_network_kernelcap_linux.go -- containerNATInUse -->
<!-- source: internal/plugins/copp/register_kernelcap_linux.go -- coppTablesInUse -->
<!-- source: internal/component/config/system/register_helper_tables_linux.go -- helperTablesInUse -->

Connection tracking helpers use an IPv4 or an inet table according to the
protocol. When a rule translates addresses, Ze also checks the NAT companion
of each selected helper that has one. For example, FTP through masquerade
needs both `nf_conntrack_ftp` and `nf_nat_ftp`. Without translation, the
tracking module alone handles FTP. Container NAT checks the families of
the network prefixes and published addresses.

Further checks in the kernel firewall backend include
`firewall-nftables` (`CONFIG_NF_TABLES`), `firewall-flowtable`
(`CONFIG_NFT_FLOW_OFFLOAD`), `firewall-tproxy` (`CONFIG_NFT_TPROXY`),
`firewall-socket` (`CONFIG_NFT_SOCKET`), `firewall-fib-inet`
(`CONFIG_NFT_FIB_INET`, modules `nft_fib_ipv4`, `nft_fib_ipv6`, and
`nft_fib_inet`, codes `doctor-firewall-fib-inet-unavailable` and
`doctor-firewall-fib-inet-unknown`), and `firewall-conntrack-zones`
(`CONFIG_NF_CONNTRACK_ZONES`, codes `doctor-firewall-conntrack-zones-unavailable`
and `doctor-firewall-conntrack-zones-unknown`).
`firewall-fib-inet` probes `nft_fib_ipv4`, `nft_fib_ipv6`, and `nft_fib_inet`
and activates whenever any term in a `family inet` firewall table uses
`destination-local` or `fib` on the `kernel` firewall backend.
`firewall-conntrack-zones` registers via `kernelcap.MustRegisterOption` and
activates whenever at least one named `network instance` is configured on the
`kernel` firewall backend (including configs without a `firewall {}` block,
which auto-load `ze_vrf_conntrack`), remaining silent for non-VRF or `vpp`
configurations.
<!-- source: internal/plugins/firewall/nft/kernelcap_linux.go -- firewallKernelCapabilities, firewallFIBInetInUse, firewallFIBInetProbe, firewallConntrackZonesInUse -->
<!-- source: internal/plugins/firewall/nft/register_kernelcap_linux.go -- init -->
<!-- source: internal/plugins/firewall/nft/register_doctor_codes.go -- codeFirewallFIBInetUnavailable, codeFirewallFIBInetUnknown -->

None of these needs a privilege except the xfrm interface probe. rtnetlink
answers `ENODEV` to a request without `NLM_F_CREATE` before it looks at the
kind, so only a create request reaches the answer, and a kernel older than the
id-0 check (Linux 6.0) would create the link. The throwaway namespace keeps
that link where nothing sees it, and creating the namespace needs
`CAP_SYS_ADMIN`; without it the row reads unknown and says why. Both probes
that need one go through `kernelcap.InThrowawayNetworkNamespace`.

`mpls-transit-mtu` asks from a throwaway network namespace too, for another
reason: the question needs a label space, and every new namespace starts with
`net.mpls.platform_labels` at 0. The probe sizes the label space inside its own
namespace and asks there, so it answers in a Docker container and on a host
where ze has not yet programmed a label, and the reader's label space is left
as it was. It also needs `CAP_SYS_ADMIN`, and a mount namespace in which
`/proc/sys` is writable; the method is
`docs/architecture/mpls/mpls-kernel.md`, "On a kernel without the patch".

`fib-kernel` also enrolls `srv6-encap` (`CONFIG_IPV6_SEG6_LWTUNNEL`),
`srv6-forward-ttl` (`CONFIG_IPV6_SEG6_FORWARD_TTL`), and `srv6-forward-frag`
(`CONFIG_IPV6_SEG6_FORWARD_FRAG`), all with `Degrades`.
`SRv6InUse` activates them when the config loads `fib-kernel` ("The predicate
decides more than the refusal" below) and has at least one BGP peer or peer
group, because IBGP always accepts Prefix-SID attributes.
One shared behavioral probe (`kernelcap.SRv6Encap`, `kernelcap.SRv6ForwardTTL`,
`kernelcap.SRv6ForwardFrag`) answers them inside `InThrowawayNetworkNamespace`.
It remounts `/proc/sys` writable and sets `net.ipv4.ip_forward`,
`net.ipv6.conf.all.forwarding`, and `net.ipv4.conf.all.send_redirects`. It then
installs a seg6 encap route on a TUN device and inspects the inner TTL and
DF-clear IPv4 fragmentation behavior of forwarded packets. Missing
`/dev/net/tun` or `CAP_SYS_ADMIN` answers `unknown`, and a confining policy
refusal answers `denied`.

<!-- source: internal/plugins/fib/kernel/kernelcap_linux.go -- srv6EncapCapability, srv6ForwardTTLCapability, srv6ForwardFragCapability -->
<!-- source: internal/component/kernelcap/predicate.go -- SRv6InUse -->
<!-- source: internal/component/kernelcap/probe_srv6_linux.go -- SRv6Encap, SRv6ForwardTTL, SRv6ForwardFrag, askSRv6InThrowawayNamespace -->

A security policy confining ze can refuse those steps. Docker's
`docker-default` AppArmor profile does both: `deny mount,` refuses the private
mount namespace, and `deny @{PROC}/sys/[^k]** w,` refuses those sysctl writes.
A step that fails with `EACCES` while `/proc/self/attr/apparmor/current`
(or `/proc/self/attr/current`) names a label other than `unconfined` reads
`denied`, not `unknown`: its reason names the module and the label, the step
and the grant. The module is AppArmor for the AppArmor file and for a
`name (mode)` label, SELinux for a `user:role:type` context, and unnamed
otherwise. An SELinux context whose type is one of the targeted policy's
unconfined domains (`unconfined_t`, `unconfined_service_t`, `kernel_t`), or
`spc_t`, the domain of a privileged container, is no confining label: Red
Hat's SELinux guide says the policy allows those domains "almost all access",
and container-selinux's `container.te` declares
`unconfined_domain_noaudit(spc_t)`, so an `EACCES` under one is not blamed on
SELinux.
`EPERM`, a missing capability, stays `unknown`, and so does `EACCES`
with no confining label. Ze ships the grant for AppArmor only, so under any
other module the reason names the steps the host's policy must grant and no
Ze profile. The AppArmor grant is the profile `ze-kernel-probe`
(`kernelcap.ProbeAppArmorProfile`). It takes `docker-default`, replaces
`deny mount,` with the three private `/proc/sys` mounts, and replaces the
`/proc/sys` write deny through `procSysWriteDeniesMulti`. That trie leaves only
`/proc/sys/net/mpls/platform_labels` and the three SRv6 forwarding sysctls
(`net.ipv4.ip_forward`, `net.ipv6.conf.all.forwarding`, and
`net.ipv4.conf.all.send_redirects`) writable. `stepFailedFor` names the failing
probe's sysctl paths in a `denied` reason. On a Docker host
`./le setup docker kernel apparmor` loads it
(`docs/architecture/testing/interop.md`, "The Docker host kernel check").

<!-- source: internal/component/kernelcap/policy_linux.go -- stepFailed, stepFailedFor, readConfiningPolicy, classifyLabel -->
<!-- source: internal/component/kernelcap/apparmor.go -- ProbeAppArmorProfile, procSysWriteDeniesMulti, probeSysctlKeepPaths -->

This is the `ze doctor` tier of the table above, not a fourth one. The verdict
is produced in the process that answers doctor (the daemon when it answers, the
operator's own process otherwise). It cannot move into the setup registry, whose
records are written before `main()` and therefore cannot see the configuration
this verdict depends on. Most probes evaluate at read time with no memory of a
start, because modules can load or sysctls can change. Probes for compiled-in
boolean kernel features (`srv6-encap`, `srv6-forward-ttl`, `srv6-forward-frag`)
memoize a definitive `present` or `absent` verdict for the process life
(`runSRv6ProbeMemoized`), because only a reboot can change it. `unknown` and
`denied` verdicts are never memoized.

<!-- source: internal/component/kernelcap/probe_srv6_linux.go -- runSRv6ProbeMemoized, isDefinitiveSRv6Verdict -->

`ProbeAll` asks the other question: does this kernel hold every enrolled
feature, whatever the configuration uses. It probes each enrolment with `InUse`
ignored and returns one `Row` per subsystem (subsystem, kernel symbol, state,
reason), and a probe that gave no verdict reads `unknown`. `ProbeSubsystems`
answers the same question narrowed to the exact subsystem names or
trailing-wildcard prefixes (`ipsec-esp-*`, `ipsec-transform-*`) that a caller
needs, refusing any selector that matches no enrolled capability so a typo
cannot silently skip a check. Full-host checks probe every enrolment; each
Docker interop suite and scenario probes only the capabilities it requires
(`docs/architecture/testing/interop.md`, "The Docker host kernel check"). The operator
reaches it as `ze doctor kernel-capabilities [subsystem <selector> ...] [| json]`,
which takes no config
file, prints the rows (as `{"ready":...,"capabilities":[...]}` under `| json`)
and exits 0 only when at least one capability is probed and every row is
`present`. An `unknown` or `denied` row is not a pass, and neither is an empty enrolment:
the owners enroll on Linux only, so off Linux the mode answers not ready.

<!-- source: internal/component/kernelcap/kernelcap.go -- ProbeAll, ProbeSubsystems, Row -->
<!-- source: internal/component/doctor/kernel_capabilities.go -- writeKernelCapabilities -->

`MustRegister` registers the doctor check too, so one call from the owner puts
the capability on all four surfaces. A second registration would be a second
declaration of the same fact.

### Four states, and the third one is why this is safe

| Probe answer | Diagnostic | What the daemon does |
|--------------|-----------|----------------------|
| Present | none | starts |
| Absent | `SeverityError`, the subsystem's absent code | refuses, exit 1 |
| Absent, capability declares `Degrades` | `SeverityWarning`, the subsystem's absent code, naming what is lost | starts |
| Cannot determine | `SeverityWarning`, the subsystem's unknown code | starts unless a required module load also failed or was blocked |
| Denied by the host's security policy | `SeverityWarning`, `doctor-kernel-capability-denied`, naming the policy and the grant | starts unless a required module load also failed or was blocked |

A capability whose absence only weakens its subsystem says so in `Degrades`,
the text the warning carries. `mpls-transit-mtu` is one: a stock kernel refuses
a path MTU on an `AF_MPLS` route, so RSVP-TE transit routes install without it
and still forward (`docs/architecture/mpls/mpls-kernel.md`, "On a kernel
without the patch"). Refusing the start there would stop a working router for
the loss of a bound.

An inconclusive or denied probe alone warns. At startup, Ze also checks the
result of loading each module the configuration requires. If a load failed,
timed out or was blocked and the probe cannot confirm support, Ze names the
module and the configuration that needs it and exits 1. A positive probe
takes precedence. A feature marked `Degrades` still only warns. Reload and
validation never treat an earlier load failure as evidence of a new one.

After a refused start, run `ze doctor`. It checks the stored configuration
locally and tells you which runtime checks need the daemon. If you started
with a separate file, use `ze doctor config <file>` to check that file.
Neither command attempts to load modules.

For module probes, Ze checks loaded modules first. When the running kernel
exports `/proc/config.gz`, it takes precedence over `modules.builtin` on
disk. Two builds can share a release name and have different features.

The probes read netlink sockets or procfs. Neither executes an external binary: a second
dependency that can be absent for its own reasons is the fault this enrolment
removes, not a way to detect it. `TestCapabilityProbeExecsNoBinary` holds the
rule over the package's source.

### Fifth action: vendor-kernel module loader

Each `kernelcap.Capability` enrolment declares its `ModuleSource` (`SourceModules`
with ordered `Modules`, `SourceBuiltIn`, or `SourceZeKernelOnly`; `MustRegister`
refuses `SourceUnspecified`). On standard vendor distribution kernels (Linux
releases not ending in `kernelrelease.Suffix`, `"-ze"`), the child package
`internal/component/kernelcap/loader` runs as a fifth action over the same
enrolments, immediately before `kernelcap.RefuseForStart` in `runYANGConfig`. Keeping
the loader in a child package preserves `TestCapabilityProbeExecsNoBinary` over
`internal/component/kernelcap/`, which retains zero `os/exec` imports.

The loader classifies `/proc/sys/kernel/osrelease` first and stops immediately
with zero execs on Ze's own `-ze` kernel (even under a vendor userland) or on an
empty or unreadable release. On a vendor kernel with in-use `SourceModules`
capabilities, it classifies `/etc/os-release` (falling back to
`/usr/lib/os-release`) into a `VendorFamily` for static fix commands, checks its
five preconditions (`environment daemon load-kernel-modules` /
`ze.daemon.load-kernel-modules`, `CAP_SYS_MODULE` in `CapEff`,
`/proc/sys/kernel/modules_disabled` equal to `0`, `/lib/modules/<release>/`, and
an executable `/proc/sys/kernel/modprobe`), skips any module present in
`/proc/modules` or `modules.builtin` (`-` and `_` normalized equal), and runs
`<modprobe> -- <module>` under a 10 s bound per module. It publishes its
`LoadRecord` via `kernelcap.SetStartLoadRecord` so `Evaluate`, `Refuse`, and
`RefuseForReload` fold loader outcomes, stderr, vendor-family install commands,
and `privilege.RestartRemedy` / `privilege.ServiceRemedy` into `opererr`
refusals while keeping `Degrades` capabilities (including Ze-kernel-only ones)
at warning severity. Setting `load-kernel-modules false` disables only automatic
`modprobe` execution and is never an override of the start gate.

The offline `ze kernel module load [--config <path>]` command invokes the same
`loader.Load` entry point over the startup configuration tree (`ReadConfigForStart`),
returns structured `KernelModuleLoadAnswer` (`ResponseData`) supporting pipe
rendering (`| json`, `| yaml`, `| table`), and exits `0` even when a module
fails to load (leaving refusal to the daemon's capability gate) while exiting
non-zero on usage or config-parse errors. When invoked as root on Linux (for
example from `ExecStartPre=+/usr/bin/ze kernel module load` or `sudo ze kernel
module load`) against a `0700` `ze:ze`-owned store, `readStoredActiveConfig`
verifies `<storeDir>/database` ownership and mode, temporarily switches
effective credentials to `ze:ze` (clearing `CapEff` while keeping `CapPrm`),
reads the active config through the unchanged `storage.OpenReadOnly` check, and
restores root before running `modprobe`.

The `kernel-module-loader` post-config doctor check (order 730, component `kernelcap`)
inspects vendor-kernel readiness without executing any binary: on a `-ze` kernel
or when no `SourceModules` capability is in use, it emits nothing; on a vendor
kernel with in-use module-backed capabilities, it reports kernel identity,
release, distribution family, modprobe path, and each required module's state
(`loaded`, `built-in`, `loadable` via `modules.dep`, or `not-shipped`). Healthy
host and module rows use `SeverityInfo` under `doctor-kernel-module-status`;
absent modules emit `SeverityError` under `doctor-kernel-module-not-shipped`
with the family's package install command; loadable modules blocked by
`modules_disabled=1` or a missing/non-executable `modprobe` emit `SeverityError`
under `doctor-kernel-modules-disabled` or `doctor-kernel-module-loader-missing`;
and unrecognised `/etc/os-release` families emit `SeverityWarning` under
`doctor-kernel-unrecognised-distribution`.
<!-- source: internal/component/kernelcap/load_record.go -- LoadRecord, LoadPrecondition, ModuleOutcome, SetStartLoadRecord, StartLoadRecord -->
<!-- source: internal/component/kernelcap/modules.go -- NormalizeModuleName, ModulesRoot, ModuleLoaded, BuiltinModules, DepModules, ReadKernelRelease, CheckModulesDisabled, InspectModprobePath -->
<!-- source: internal/component/kernelcap/vendor.go -- VendorFamily, DetectVendor, ParseOSRelease, KmodInstallCommand, ExtraModulesInstallCommand -->
<!-- source: internal/component/kernelcap/render.go -- renderAbsentDiagnostic, buildRefusalError -->
<!-- source: internal/component/kernelcap/doctor_modules.go -- kernelModulesCheck, evaluateKernelModules, ModuleReadiness -->
<!-- source: internal/component/kernelcap/register_doctor_codes.go -- CodeDoctorKernelModuleStatus, CodeDoctorKernelModuleNotShipped, CodeDoctorKernelModuleLoaderMissing, CodeDoctorKernelModulesDisabled, CodeDoctorKernelUnrecognisedDistribution -->
<!-- source: internal/component/kernelcap/loader/loader.go -- Load, LoadForStart, loadWithDeps -->
<!-- source: internal/component/kernelcap/loader/loader_linux.go -- execModprobe -->
<!-- source: internal/component/kernelcap/loader/vendor.go -- DetectVendor -->
<!-- source: internal/component/kernelcap/loader/register_cmd.go -- init -->
<!-- source: internal/component/kernelcap/loader/cmd_kernel_module.go -- runKernel, runKernelModuleLoad, KernelModuleLoadAnswer -->
<!-- source: internal/component/kernelcap/loader/store_read_linux.go -- readStoredActiveConfig, dropEffectiveToService, restoreEffectiveRoot -->
<!-- source: internal/core/kernelrelease/kernelrelease.go -- Suffix, Classify, IsZe -->

### Four callers, one verdict

| Caller | Where | What it does |
|--------|-------|--------------|
| `ze doctor` | the registered check, run by `runChecks` | renders the diagnostic; `Run` already exits 1 on any `SeverityError` |
| daemon start | `runYANGConfig`, after `applyEvolutions` and before `EnsureActiveVersion` | one stderr line, one `logStartupFailure`, `return 1` |
| config reload | `runReloadContext` (`kernelcap.RefuseForReload`), before `ReloadConfig` | refuses with the running configuration still serving, naming `sudo modprobe -- <module>` and `privilege.ServiceRemedy` for absent vendor modules |
| `ze config validate` | `runValidation` | `config-kernel-capability` at error severity |

<!-- source: cmd/ze/hub/main.go -- runYANGConfig, the kernel capability refusal -->
<!-- source: cmd/ze/hub/main_reload.go -- runReloadContext, the same gate before ReloadConfig -->
<!-- source: internal/component/config/cli/cmd_validate.go -- runValidation -->

The start refusal keeps the idiom the plugin setup refusal uses, and for the same
reason it names EVERY failing subsystem rather than the first: an operator who
repairs one fault and restarts to meet the next pays a whole boot for each fault
after the first.

`ze config validate` answers about the host running the command. A config written
for another machine and validated on a workstation is judged against the
workstation. That is why the gate is not inside `LoadConfig`, which also runs
under `ze doctor` and under offline validation.

There is no operator override, by owner decision (2026-08-14). A NOS that
half-works on a kernel missing a required feature is the hazard this removes, and
an override is what an operator reaches for under pressure.

Tests have one, and a shipped ze cannot read it. The private variable
`ze.test.kernelcap.force` is registered and read only in a build carrying the
`zetest` tag, which is the functional-test daemon and never a shipped binary;
any other build ignores it whatever the environment holds and runs every probe.
It takes `<subsystem>=<state>` entries, comma-separated, where a state is spelled as
the doctor row prints it and any state but unspecified can be forced
(`forcedStates`; the variable's description lists them), and
every reader of the enrolment (doctor, the start and reload gates, validate,
`ProbeAll`) takes the forced answer for a subsystem it names instead of running
that probe. Every forced answer says so: the row's reason and the diagnostic
carry `forced answer (ze.test.kernelcap.force)`, and a forced `present`, which a
probed present never does, reports `doctor-kernel-capability-forced` at warning
severity. A misspelt state leaves the real probe in charge. It exists so a
functional test reaches the absent and cannot-determine rows on a healthy host:
`test/ui/doctor-l2tp-kernelcap.ci`, `test/ui/doctor-pppoe-kernelcap.ci`,
`test/ui/doctor-ipsec-xfrm.ci` and `test/plugin/kernel-capability-*.ci`. A unit
test in another package, whose test binary is not a `zetest` build, forces
through `kernelcap.ForceAnswersForTest`, a Go call no operator input reaches.
<!-- source: internal/component/kernelcap/probe.go -- probe, forcedFor, forcedStates, ForceAnswersForTest -->
<!-- source: internal/component/kernelcap/probe_force_zetest.go -- forcedAnswersFromEnv -->
<!-- source: internal/component/kernelcap/probe_force_shipped.go -- forcedAnswersFromEnv -->
<!-- source: internal/component/kernelcap/kernelcap.go -- forcedPresent -->

### The predicate decides more than the refusal

`IPsecInUse` has three readers: the gate, the kernel module check and the
listener check. An empty `vpn { ipsec { } }` block installs no Security
Association, so it refuses no start, warns about no module and binds no IKE port.
Over-reporting is the same defect in all three.

`MPLSInUse` and `SRv6InUse` ask whether the config loads `fib-kernel` BEFORE they
look at anything else. A VPP or P4 backend does its own MPLS, and the plugin that
programs kernel labels is the one that carries the requirement. The answer
(`kernelFIBLoads`) is the one the engine gives:

| Config | `fib-kernel` loads |
|--------|--------------------|
| `fib { kernel { } }`, or a bus endpoint that runs `fib-kernel` | yes |
| No FIB writer chosen, a plugin that declares `NeedsDataPlane` (LDP, RSVP-TE and others), and `interface { backend }` is `kernel` or absent | yes |
| The same, and the producer is loaded by its own block in a network instance or in a routing table (`static`) | yes |
| A producer that the setting of another feature loads, such as the IGP of `bgp ls-export`, and nothing else | no |
| The same as the second row with `backend vpp` | no, the engine loads `fib-vpp` |
| Another FIB writer chosen, such as `fib { p4 { } }` | no |
| No `fib` block, and a bus endpoint or a `--plugin` that runs a foreign program under the name of a FIB plugin | no, the engine loads no writer |
| A labeled BGP family, with no FIB writer and no such plugin | no, nothing writes routes |

The second row comes from `registry.JudgeDataPlaneWriter`, the judgement boot and
reload make (`docs/architecture/plugin/plugin-system.md`), and the next two from
`registry.HeldNeedProducers`. So an `ldp { }` block
with no `fib { }` block is refused on a kernel with no MPLS. A plugin given with
`--plugin` counts as a written one, because boot loads it: `--plugin ze.fib-kernel`
beside a labeled BGP family is refused on that kernel, and `ldp { }` with
`--plugin ze.fib-dummy` is not. A command that runs offline, such as
`ze config validate`, counts only the `--plugin` of its own command line.
<!-- source: internal/component/kernelcap/predicate.go -- kernelFIBLoads -->
<!-- source: internal/component/config/fib_writers.go -- FIBWritersThatWillRun, PluginsThatWillRun -->
<!-- source: internal/component/plugin/registry/dataplane_writer.go -- JudgeDataPlaneWriter -->
<!-- source: internal/component/plugin/registry/dataplane_writer.go -- HeldNeedProducers -->
<!-- test: internal/component/doctor/capability_test.go TestKernelPredicatesFollowTheLoadedFIBWriter -->
<!-- test: internal/component/kernelcap/predicate_instance_test.go TestProducerOfAnInstanceWillRun -->

### A dead label space is repaired, not reported

`net.mpls.platform_labels` is the size of the kernel's label table and it
defaults to 0, which disables MPLS. A kernel that builds MPLS in therefore boots
with the table present and the label space empty, which is the state every ze
appliance starts in.

So the MPLS probe reads EXISTENCE only, and the fib kernel plugin writes the
label space once, immediately before it programs its first label. An operator's
own value is never overwritten: only a table reading exactly 0 is repaired.

<!-- source: internal/plugins/fib/kernel/labelspace_linux.go -- ensureLabelSpace, repairLabelSpace -->

The appliance kernel builds MPLS routing in (`deploy/kernel/runtime/runtime.config`,
enforced through `runtime.require`), so an appliance whose configuration puts
MPLS in use passes the gate. `./le test qemu mpls-boot`
(`test/appliance/appliance-mpls-qemu.ci`) proves it on a booted image: the seed
adds `set fib kernel` and `set ldp`, and `show ldp neighbor | json` must answer
over the Ze CLI, which a daemon the gate refused cannot do.

<!-- source: internal/le/test/qemu/mplsboot.go -- MPLSBoot, mplsSeedLines, askJSON -->

## An external plugin depends on two binaries, so doctor reads both

Ze starts an external plugin by giving the operator's `run` string to a shell,
`/bin/sh -c <run>`. The run string is written for a shell: it carries quoting,
and the daemon appends no argv to it. So the shell is a runtime dependency of
every external plugin, beside the binary the run string names.

`plugin-binaries` reads the first dependency and `plugin-shell` reads the second.
Both are registered by the plugin component, because it owns the two call sites
that fork: `(*Process).startExternal` for a live start, and `runQuery` for the
declaration query behind `show plugin declarations`.

<!-- source: internal/component/plugin/shell.go -- Shell, ShellAvailable -->
<!-- source: internal/component/plugin/doctor/check_shell.go -- diagnosePluginShell -->
<!-- source: internal/component/plugin/doctor/register.go -- the plugin-shell registration -->

`plugin-shell` reports `doctor-plugin-shell-missing` at error severity when the
config names at least one external plugin and the host carries no shell ze can
start. The probe asks the kernel whether THIS process may execute that path,
rather than reading the mode bits, because a mode carries three answers and only
the one for ze decides whether the fork starts: a shell with mode 0700 owned by
root has an execute bit and starts nothing under an unprivileged ze. A config
that names no external plugin forks nothing, so it depends on no shell and the
check stays silent. A gokrazy appliance image carries no shell utilities, which is the
host where this fires, and its repair is an `internal` block rather than a shell.

The two fork sites name the shell when they meet the same absence: the live
start reports it in place of the plugin's start error, and the declaration query
carries it as the `unstartable` row's reason. Without that, one missing file
reads as every external plugin failing for its own reason.

## Two tiers on one topic: locking the executable

`memlock` shows why tier one and tier three are not the same fact, and why
neither derives from the other.

| Question | Tier | What answers it |
|----------|------|-----------------|
| Can THIS HOST lock the ze executable at all? | `ze doctor`, before ze runs | The `memlock-rlimit` check compares `RLIMIT_MEMLOCK` against the size of `/proc/self/exe` |
| Did THIS PROCESS lock it? | `show plugin list`, after ze ran | The `memlock` row's `outcome`, recorded by the plugin's own `init()` |

The doctor check warns under `doctor-memlock-rlimit-low` when the limit is
below the executable's size. The file size is a FLOOR for the mapped size, so a
limit below it cannot possibly hold the executable, a limit above it still
might not, and the check claims only the first. It stays silent for a process
holding `CAP_IPC_LOCK`, which locks what it likes whatever the limit says, so
it does not warn on an appliance where ze runs as root. When it cannot read the
host it says so under `doctor-memlock-rlimit-unknown` rather than passing.

The registry cannot answer the first question, because it replays what already
happened on a host where ze already started. The doctor check cannot answer the
second: it is a config-phase check, so it reads the limit of whichever process
answers doctor (the daemon when it answers, the operator's own process
otherwise), and the limit says nothing about whether the lock was taken.
<!-- source: internal/plugins/memlock/doctor_linux.go -- checkMemlockLimit, memlockLimitDiagnostics -->
<!-- source: internal/plugins/memlock/memlock_linux.go -- init, the outcome it records -->

<!-- source: internal/component/doctor/doctor.go -- offline checks and listener collection -->
<!-- source: internal/core/health/registry.go -- runtime health registry -->
<!-- source: internal/component/plugin/registry/setup.go -- RecordSetup, SetupResults, HardSetupFailures -->
<!-- source: cmd/ze/hub/startup_gate.go -- hardSetupFailure, the refusal run applies -->

## The phase decides what a check may read

Every check declares the phase it runs in, and `runChecks` runs the phases in
order: `pre-config`, `missing-config` (only when no config is found),
`parsed-config`, `post-config`. The fifth phase, `runtime`, never runs there:
only the daemon route runs it, handed the tree `post-config` judged, which
`runChecks` returns (see "The runtime phase: checks only the daemon runs"). The phase set is declared once, in
`pkg/plugin/rpc` (`DoctorCheckPhase`), and `internal/core/diagnostic` aliases
it, so a check registered in the tree and one a plugin declares name the same
phases, and a plugin can declare every phase an in-tree check can use. Each
phase runs the `diagnostic` registry and then the plugin checks
(`runPluginRegistryChecks`), which filter on the same phase value.

Doctor runs `parsed-config` checks after syntax parsing and before validated
loading. These checks must accept invalid semantics and must not apply config.
The BGP filter-reference check uses this phase so a loader refusal cannot hide
`doctor-config-reference`. `ReadConfig` still runs all load validation; a refusal
remains an error and prevents every `post-config` check from running.

The local CA source check also runs after parsing. Offline doctor shares the
CA startup inspector and reports the effective UID that inspected the pair.
On the daemon route the parsed check compares the supplied source with the
accepted declaration. For a different source it reports host readiness as
unverified. The runtime check shows the accepted CA fingerprint, expiry or
startup refusal from retained evidence, including after privileges drop.
Legacy and downgrade-recovery startup refusals also carry their PKI code in
the last-stop record so offline doctor can show the reason after a failed start.

<!-- source: internal/component/pki/doctor.go -- checkCARoot, inspectDoctorLocalCA, localCAUnverified -->
<!-- source: internal/component/pki/local_ca_observation.go -- checkRuntimeCARoot, RecordLocalCAStartupFailure -->
<!-- source: internal/component/plugin/doctor/check_lifecycle_local.go -- dependencyRefusedRow -->

A config phase runs in whichever process answers: the operator's own process
on the local route, and the daemon on the daemon route, where `doctor.Answer`
runs `runChecks` too. So a check registers at the phase whose process holds
the state it reads. Config and kernel state read the same from both. A probe
whose answer depends on the asking process's privileges (a capability, an
rlimit, an execute permission, an eBPF load) does not: on the daemon route it
measures the daemon, the process that needs them, and on the local fallback
the operator's process; either way it takes a config phase, and its message
says which process it measured. Live daemon state exists only in the daemon,
so a check over it takes `runtime`: read from a config phase, the local route
finds it empty and reports the box healthy. State a plugin holds (its loaded
dataplane, its SA table, an apply outcome) is neither: the plugin may run
forked, so its check is a `runtime` check declared in its Stage 1 registration
and answered by its doctor callback, never a `registry.DoctorCheckDef`
(`ai/rules/plugins.md`). The IKE engine's `ipsec-esp-form-fast-path` is one: it
reads the dataplane `runEngine` loaded, which is nil in every other process.
`ipsec-child-install` is another: it reads the refusal each peer session
records (`recordChildRefused`), which exists only in the engine's process.
`ipsec-spd-install` is a third: it reports each operator `vpn ipsec policy`
entry the dataplane refused when the daemon started, which the start records
(`installSPDPoliciesAtStart`) instead of refusing the IPsec block. A reload
never leaves one behind, because a refused entry refuses the commit. On Linux XFRM
a timed retry clears such a finding too: while the catch-all is in, the address
worker tries the entry again every 10 seconds, and the message says so
(`operatorEntryRetryClause`). VPP has no such retry. It reports
first, under `doctor-ipsec-spd-catch-all-missing`, an SPD catch-all the start
could not install whole (`assertUnmatched`): the finding says the catch-all, under
`discard` the default discard, is not in force, with the dataplane's answer and
the restart for this process (`spdInstallFixRestart`, which is
`privilege.RestartRemedy`: `sudo systemctl restart ze` only under ze.service,
otherwise `ze signal stop` and a start the way ze was started, because
`ze signal restart` exits without starting a new process). It reports the same way
each bound XFRM interface whose own final entry a start, an address event or a
timed retry could not install. The reload whose catch-all goes in clears the
finding. A timed retry clears it too: the address worker tries each
refused entry again every 10 seconds, and the message says so
(`finalEntryRetryClause`). An address event also clears it, for an interface's
entry on Linux XFRM and for the catch-all on VPP.
While the timed retry holds the discard back, because a refused commit left an
operator entry of the running configuration missing, the finding names that entry
and keeps the restart as its fix (`unmatchedHeldRefusal`).
Under `doctor-ipsec-spd-exemption-missing` it reports each bound XFRM
interface with an if_id 0 exemption the last full install pass could not place
(`interfaceExemptionRefused`, rebuilt by every full pass: at a start, a reload or an
address event, and after a timed retry put an interface's final entry in), with the direction, the dataplane's answer and the same restart; the
pass that places the exemption clears it. No commit is refused for it, because
the entry fails closed. A source exemption whose tunnel-source guard the kernel
refused never reaches the dataplane, so it is not in that record: the
`ipsec-source-guard` check reports it under `doctor-ipsec-source-guard-missing`,
one finding per interface and address, from the guard's own record
(`sourceGuards.ruleRefused`, the last refused source rule, and
`publishRefused`, the last refused publish of the nft table, which leaves
unguarded each held address the table does not cover). The cause and fix come
from the classifier the Error line uses (`sourceRuleRequest`, `nftRequest`),
so the log and the doctor say the same thing; the pass that installs the step
clears it, and so does the prune that drops the address. The same
check reports, under `doctor-ipsec-spd-undo-incomplete`, each selector at which
a failed reconcile step left the dataplane disagreeing with the running
configuration: the undo of a refused install that could not restore or remove a
policy, or an accepted reload that could not remove an entry's previous form.
Each reconcile answers what it left selector by selector (`spdReconcile`), and
`recordSPDReconcile` folds it into the engine's record: a selector a later
reconcile settles is cleared, and one no later reconcile touches stays reported
until the same restart rebuilds the SPD. The same check also reports tunnel holds
(`tunnel-hold`) refused by the dataplane (`holdRefused`, under
`doctor-ipsec-spd-install-refused` and retried every 10 seconds on Linux) or left
behind when a peer's removal failed (`holds`, under
`doctor-ipsec-spd-undo-incomplete`). `ipsec-ike-socket-bypass` is a
fourth: it reports each IKE socket the engine holds whose per-socket IPsec
bypass the kernel refused, which the transport records when it opens the socket
(`exemptFromIPsec`, read through `BypassError`), with
`doctor-ipsec-ike-socket-bypass`, the cause and the fix for the kernel's
answer (`transport.BypassCause`, `transport.BypassFix`, which the socket's Warn
line names too): `EPERM` is a missing `CAP_NET_ADMIN`, fixed by
`privilege.CapabilityRemedy`; `ENOPROTOOPT` a kernel without `CONFIG_XFRM`;
`EACCES` a security module; any other answer is named as unclassified with both
fixes. Every restart in them is worded by `privilege.RestartRemedy`.
`ipsec-takeover` is a fifth, for what an earlier ze left in the Linux kernel or in VPP. It reads
the engine's records (`takeoverRefused`, `oldRules`, `releaseRefused`) and the holds that the
backend has on record (`TunnelTakeover.Holds`), and asks the kernel and VPP nothing. On VPP a hold
is how a healthy restart works, so its finding is information for the first 2 minutes
(`holdUsual`, counted from the takeover) and a warning after that. The Linux backend answers no
hold here. A takeover that waits because the bind is refused is reported by `ipsec-spd-install`
alone. A takeover that waits on the Linux kernel has one of three causes, and the finding gives
the fix for the one it met:

| Cause | Fix in the finding |
|-------|--------------------|
| The kernel does not list its policies or SAs | For a missing `CAP_NET_ADMIN`, the command that grants it (`privilege.CapabilityRemedy`). Otherwise `sudo dmesg --level=err,warn` |
| Another Ze uses the IPsec rules of this network namespace | `ps -fp <pid>`, which shows that process, or `sudo ss -xlp` when the kernel cannot name it. Stop one of the two |
| The kernel does not delete an old rule that lets packets pass | The `sudo ip xfrm policy delete` command for that rule. The next try names the next rule |

Ze tries again every 10 seconds, and the finding goes when the takeover is done.
None of these checks probes the host: the TUN device outcome is recorded by the apply
(`recordESPFormTUN`), because opening `/dev/net/tun` may create the node, and
the fast path's readiness is likewise recorded at apply (`recordESPFormFastPath`)
so an idle receiver still reports a missing capability or absent TCX support.
`ipsec-application-override` is also a runtime check in `engineDoctorChecks`,
so `show doctor` reaches the engine's recorded override state and refusal,
while an offline local run never reads empty engine state as healthy.
When the daemon checks its own configuration, its listener probe ignores
address-in-use errors. A second bind fails on a port the daemon already serves.
The serving component reports its own bind failures. An offline run or a check
of an explicit candidate configuration still reports occupied endpoints.
<!-- source: internal/component/doctor/doctor.go -- runChecks -->
<!-- source: internal/component/doctor/answer.go -- Answer -->
<!-- source: internal/component/ike/engine/doctor_runtime.go -- engineDoctorChecks, answerDoctorCheck, answerESPFormFastPath -->
<!-- source: internal/component/ike/engine/doctor_child_install.go -- childInstallCheckDecl, recordChildRefused -->
<!-- source: internal/component/ike/engine/doctor_spd_install.go -- spdInstallCheckDecl, answerSPDInstall, recordSPDReconcile -->
<!-- source: internal/component/ike/engine/tunnel_hold.go -- tunnelHolds, recordHoldApply -->
<!-- source: internal/component/ike/engine/final_entry_retry.go -- retryRefusedFinalEntries, finalEntryRetryClause, unmatchedHeldRefusal -->
<!-- test: internal/component/ike/engine/final_entry_retry_node_test.go TestFinalEntryRefusalSaysZeTriesAgain, TestVPPFinalEntryRetriedKeepsTheTunnelEntries, TestRetryHoldsTheDiscardWhileARunningEntryIsMissing -->
<!-- source: internal/component/ike/engine/doctor_source_guard.go -- sourceGuardCheckDecl, answerSourceGuard, sourceGuards.findings -->
<!-- source: internal/component/ike/engine/spd_policy.go -- installSPDPoliciesAtStart, reconcileSPDPolicies, spdReconcile, undoSPDInstall, removeReplacedSPDPolicies -->
<!-- source: internal/component/ike/engine/doctor_ike_socket_bypass.go -- ikeSocketBypassCheckDecl, answerIKESocketBypass, checkIKESocketBypass -->
<!-- source: internal/component/ike/transport/udp.go -- exemptFromIPsec, BypassError -->
<!-- test: internal/component/ike/engine/doctor_spd_diverged_test.go TestSPDPreviousFormNotRemovedIsReportedByDoctor -->
<!-- source: internal/component/ike/engine/doctor_takeover.go -- takeoverCheckDecl, answerTakeover, takeoverFindings, holdFinding -->
<!-- source: internal/component/ike/dataplane/takeover_linux.go -- kernelNotListedError, kernelInUseError, kernelPassStaysError, Holds -->
<!-- test: internal/component/ike/engine/doctor_takeover_test.go TestWaitingTakeoverIsReported, TestOldRuleThatIsLeftIsReported, TestInterfaceThatIsNotReleasedIsReported, TestTunnelHoldIsReported, TestTakeoverCheckIsDeclared -->
<!-- test: internal/component/ike/engine/doctor_spd_diverged_test.go TestSPDUndoNotTakenBackIsReportedByDoctor -->
<!-- test: internal/component/ike/engine/doctor_ike_socket_bypass_test.go TestIKESocketBypassRefusalIsReportedByDoctor -->
<!-- source: internal/component/ike/engine/apply.go -- recordESPFormTUN, recordESPFormFastPath -->
<!-- source: internal/component/ike/engine/doctor_application_override.go -- applicationOverrideCheckDecl, answerApplicationOverride -->
<!-- source: internal/component/doctor/registry.go -- runDoctorChecks -->
<!-- source: internal/component/doctor/checks_plugin_registry.go -- runPluginRegistryChecks -->
<!-- source: pkg/plugin/rpc/types.go -- DoctorCheckPhase, DoctorPhaseParsedConfig -->
<!-- source: internal/core/diagnostic/doctor_registry.go -- DoctorCheckPhase -->
<!-- source: internal/component/bgp/config/filter_reference_doctor.go -- filterReferenceDoctorCheck -->
<!-- test: internal/component/doctor/checks_plugin_registry_test.go TestRunPluginRegistryChecks_ParsedConfig -->

## Discovery beats enumeration

Listener checks are derived from the YANG schema, through
`CollectListenersWithDefaults`, which reads the default `ip` and `port` each
module refines on `zt:listener`. `CollectListeners`, which the conflict check of
`ze config validate` and of a commit reads, completes each entry from the same
defaults, so doctor probes the endpoint that check judged. A new `ze:listener`
service is then covered by doctor with no doctor code change. A service that listens although its server
list is empty says so with `RegisterListenerWhenListEmpty`, since the schema
cannot.
There is no second list: when the schema fails to load, doctor reports
`doctor-listener-set-unknown` (an error naming the cause) and probes no schema
listener. The schema is compiled into ze, so a load failure means a broken
binary, and a guessed list would report the services it misses as checked. A
schema that loads and declares no `ze:listener` service is an answer: the
linked modules carry no listener, so there is no schema listener to probe. A
service whose own check probes its endpoints says so with
`config.RegisterListenerOwnDoctorCheck`, and the generic probe leaves them to
that check; the BMP receiver is the one service that does. The protocol listeners that come
from Go extractors (BGP, BFD, IPsec, TFTP, image server, NTP) do not depend on
the schema and are still probed.

The image server is probed on the first IPv4 address of each `listen-interface`,
because it binds no other address. The device comes from
`iface.SelectedNetDevice`, which reads the `os-name` and `mac match` selectors
from the config tree, so the answer is the same in the CLI process. An interface
that gives no address is a `doctor-image-listen` warning that names it and the
commands that replace it. A selector that names no single device keeps the
severity and fix of its own finding. With no interface named, doctor probes
nothing: the config validator already refuses that block.
<!-- source: internal/component/doctor/checks_listener_image.go -- imageListeners, namedInterfaceListeners, interfaceServer.selectorFinding, interfaceServer.interfaceFinding, deviceIPv4 -->
<!-- test: internal/component/doctor/checks_listener_image_test.go TestImageServerProbesEachNamedInterface -->
<!-- test: internal/component/doctor/checks_listener_image_test.go TestImageServerReportsUnresolvedInterface -->

The TFTP server is probed through the same walk, on UDP port 69 of each
`listen-interface`. On Linux the probe binds to the kernel device with
`SO_BINDTODEVICE`, as the server does. Elsewhere it binds the address alone. The
device needs no IPv4 address. An absent device, or a selector that names no
single device, is reported under `doctor-tftp-listen`.
<!-- source: internal/component/doctor/checks_listener.go -- tftpListeners -->
<!-- source: internal/component/doctor/probe_device_linux.go -- bindDeviceProbe -->
<!-- source: internal/component/doctor/probe_device_other.go -- bindDeviceProbe -->
<!-- test: internal/component/doctor/checks_listener_tftp_test.go TestTFTPServerProbesEachNamedInterface -->

A TCP listener whose entry names a network instance is probed on the VRF device of
that instance, through `vrfnet.Listen`, the function its service uses. The same address
and port in another instance is then no conflict, and an absent device is a failed
probe. The finding names the instance after the service.
<!-- source: internal/component/doctor/probe_instance.go -- bindInstanceProbe -->
<!-- source: internal/component/doctor/checks_listener.go -- probeListener, listenerProbeFinding -->
<!-- test: internal/component/doctor/checks_listener_instance_test.go TestListenerProbedInItsInstance, TestInstanceProbeOpensATCPSocket, TestInstanceProbeFindingNamesTheInstance -->

Management services (SSH, web, looking glass, gNMI, MCP, REST, gRPC, and
Prometheus) do not bypass the daemon's listener rules in doctor. When the
compiled schema declares a management service, `collectSchemaListenersWithFindings`
clones the configuration tree, applies config-path overrides without side effects
(`config.ApplyConfigPathOverridesReadOnly`), and resolves the service through
the same `config.ResolveManagementServiceListeners` function the daemon uses
(reusing the daemon's CLI inputs on `show doctor`). A listen variable set when
the service's entries span one named instance probes in that named instance; a
listen variable or `ze.<service>.enabled` resolving to a loopback address in a
named instance emits a `doctor-listen-unavailable` error naming the variable and
its fix without probing the default instance; and a listen variable set when the
service has entries in two or more instances emits a
`doctor-listen-variable-ignored` warning naming the variable and configured
entries while probing every configured entry.
<!-- source: internal/component/doctor/checks_listener.go -- collectSchemaListenersWithFindings, managementResolveFinding -->
<!-- source: internal/component/doctor/doctor_checks.go -- doctorOwnedChecks -->
<!-- source: internal/component/config/mgmt_listener_resolve.go -- ResolveManagementServiceListeners, IgnoredListenVariable -->
<!-- test: internal/component/doctor/checks_listener_variable_test.go TestDoctorListenersAC17KeepsSingleNamedInstance, TestDoctorListenersAC17LoopbackInNamedInstanceEmitsErrorAndDoesNotProbe, TestDoctorListenersAC18MultiInstanceEmitsIgnoredWarningAndProbesConfigured, TestDoctorListenersAC19ListEntryOverrideAndCLIFlag -->

Two additional findings guard management listeners in named instances:

- `doctor-listener-instance-device` (report-bus event, warning): raised by
  `vrffollow.ReportWaiting` whenever a management listener waits for a missing
  VRF kernel device, sharing `networkinstance.MissingDeviceFix()` with
  `doctor-instance-device`, and cleared automatically when the device returns or
  the listener closes.
- `doctor-ssh-no-default-listener` (`post-config` check `ssh-default-listener`
  and SSH start/reconfigure warning): warns when SSH is enabled with listeners
  only in named network instances so local CLI invocations cannot reach it in
  the default instance, with fix `set environment ssh server local ip 127.0.0.1`.
<!-- source: internal/component/doctor/register_doctor_codes.go -- doctorDiagnosticCodes -->
<!-- source: internal/core/vrffollow/report.go -- ReportWaiting, CodeListenerInstanceDevice -->
<!-- source: internal/core/networkinstance/device_fix.go -- MissingDeviceFix -->
<!-- source: internal/component/ssh/listener_open.go -- noteWaiting -->
<!-- source: internal/component/ssh/doctor_instance.go -- sshDefaultListenerDoctorCheck, checkSSHDefaultListener, warnIfNoDefaultListener -->
<!-- source: internal/component/ssh/register_doctor_codes.go -- doctorDiagnosticCodes -->
<!-- test: internal/component/ssh/doctor_instance_test.go TestCheckSSHDefaultListener_NamedOnlyWarns, TestSSHDefaultListenerDoctorCheckRegistered -->
<!-- test: internal/component/ssh/listener_instance_test.go TestWaitingListenerRaisesAndClearsReportBus -->

A probe that fails reports the refusal the daemon reports for the same bind,
built by the same producer (`network.ListenError`, the one the BGP listener
answers at start, at reload and when an address appears;
`docs/architecture/behavior/peer-lifecycle.md`, "What a refused listener tells
the operator"). The finding keeps its listener's code and severity, names the
address, port and service, and carries the kernel's answer as evidence and the
fix in its `Fix` field: for a permission refusal on a port below
`net.ipv4.ip_unprivileged_port_start`, `CAP_NET_BIND_SERVICE` and
`privilege.CapabilityRemedy`; for a port in use, the `ss` line that finds the
holder; for an address no interface holds, the address list. When the start
cannot be read, the finding says the port may need the capability rather than
asserting it. A permission refusal depends on the process that bound, so the
finding names the pid and uid the probe ran as, which is the daemon only when
the daemon answered the request. The probe reports occupied ports when it checks
a candidate configuration or runs offline.

<!-- source: internal/component/config/listener_defaults.go -- RegisterBuiltinListenerDefaults -->
<!-- source: internal/component/config/listener.go -- CollectListenersWithDefaults, RegisterListenerWhenListEmpty, RegisterListenerOwnDoctorCheck -->
<!-- test: internal/component/doctor/listener_own_check_test.go TestDoctorBusyBMPReceiverDrawsOneFinding -->
<!-- source: internal/component/doctor/checks_listener.go -- collectSchemaListeners, listenerSetUnknown, listenerProbeFinding -->
<!-- source: internal/core/network/listen_error.go -- ListenError, IsPortPermissionRefusal -->
<!-- test: internal/component/doctor/checks_listener_test.go TestListenerProbeFindingNamesTheCapability -->

`config.YANGSchema()` succeeds with an empty schema when no YANG module is
registered, which is the context of a test run without the feature tags. Doctor
then probes no schema listener and reports nothing about it, so a doctor test
that asserts a schema listener's probe runs with the full tag set.

`ze doctor` and the daemon's `show doctor` read one request (`answerDoctor`)
and run one set of checks. The local route asks the running daemon for its
answer and runs the config-phase checks in the operator's own process only
when no daemon answers. That fallback runs the `registry.DoctorCheckDef`
functions of the plugins linked into `ze`, because `runPluginRegistryChecks`
reads the registry, and no check a plugin declared at Stage 1, because no
plugin runs there (see "The local
route asks the running daemon first"). `doctor` is an offline root, not a verb, so it
has no daemon path of its own: its registration names `show doctor` as its
daemon form (`registry.Meta.DaemonPath`), and every daemon surface offers
`show doctor` in its place. The daemon registers one RPC (`HandleDoctor`),
which runs the same producer and adds the doctor checks of every plugin the
daemon runs, so an operator or an AI on SSH, MCP, REST, gRPC or the web reads
the readiness of the daemon's host. `show doctor` declares the `config` and
`kernel-capabilities` leaves, and `ze doctor` is judged by the same leaves; every route renders through the
caller's pipe (`ze doctor '|' json` locally), and no rendering flag exists. On the
daemon route `config <file>` must lie in a config directory of the daemon's
host, and `-` (stdin) is refused. The text report and its exit code (1 when
not ready) belong to the local drawing; the daemon answers a not-ready result
as data.
<!-- source: internal/component/doctor/answer.go -- Answer, renderDoctor -->
<!-- source: internal/component/doctor/cmd/show.go -- HandleDoctor -->

## Probe the role the service actually plays

NTP is a client in ze, not a server. The reachability check sends an SNTP
probe over UDP to each configured server. A TCP connect would hit a closed port
and report a false failure. Doctor does bind UDP/123 separately, for the NTP
listener check.

The clock-skew check reads the time in a reply, so the NTP plugin owns it too.
It queries the servers configured under `environment/ntp/server` in order
(whether or not `environment ntp enabled` is `true`, skipping entries without a
usable `source-address`), using `queryWithinFrom`, and judges each reply with
`acceptReply`, the function the client uses. With no configured server (or none
with a usable source), it contacts nobody and returns no finding. A reply the
client would refuse (a kiss code, a leap alarm, a stratum above 15, another
mode, or an origin timestamp Ze did not send) gives no finding. A build without
`ze_ntp` has no clock-skew check.
<!-- source: internal/plugins/ntp/doctor_clock_skew.go -- checkClockSkew -->
<!-- source: internal/plugins/ntp/reply.go -- acceptReply -->

Injectable function variables (`httpHead`, `probeWritable`,
`ntpServerReachable`) isolate the probes in tests, which matches the existing
doctor test style. `probeWritableDir` removes its temporary file before
checking the `Close()` error, otherwise a failing close leaks the file.

## A run with no store warns and exits 0; a store it cannot read errors

On the local route (`ze doctor` with no running daemon), `runChecks` opens the
store read-only (`resolveStorageWithDiagErr`) before any check runs. When the
folder holds no store at all (`storage.ErrNoStore`) the run reports
`doctor-storage-unavailable` as a WARNING naming the folder, and each check that
needs the store then refuses its own feature by name under the same code (`local
certificate authority root: refused, this doctor run resolved no storage`, `web
TLS pair: refused, ...`), so the operator reads one warning per feature and the
run exits 0: a host that has not run `ze init` yet is not broken. A folder with
a store the process cannot read stays an ERROR: `doctor-store-permissions` for a
permission refusal, `doctor-storage-unavailable` for any other open failure, and
a corrupt key inside an open store is `doctor-store-integrity`.

On the daemon route (`show doctor` through `doctor.Answer` ->
`runChecksWithDaemon(configPath, true)`), the daemon publishes its borrowed
lifetime store via `doctor.SetDaemonStore` — covering a disk store, an in-memory
store (`storage.CreateMemory()`), or `nil` when started without a store. Doctor
distinguishes the configuration read handle (`ctx.Store`) from the target's
self-signed certificate storage capability (`ctx.TargetStore` /
`ctx.TargetStoreInspectErr`, consumed by `checkLGListeners` as
`config.LGTargetCapability`):

| Route and input | Config read handle (`ctx.Store`) | Target capability (`ctx.TargetStore` / `LGTargetCapability`) |
|-----------------|----------------------------------|--------------------------------------------------------------|
| Daemon route, active config (`configPath == ""`) | Daemon's borrowed store (disk or memory), never closed by doctor; if `nil`, emits `doctor-storage-unavailable` WARNING | `TargetStorePresent` when the daemon holds a store (disk or memory); `TargetStoreAbsent` when storeless |
| Daemon route, explicit confined `config <file>` | Read-only disk store opened beside the file (`resolveStorageWithDiagErr`, closed on return) | Preserves the running daemon's own `TargetStorePresent` or `TargetStoreAbsent` independently of the disk read handle |
| Local route, explicit non-stdin `config <file>` | Read-only disk store opened beside the file | `TargetStorePresent` (models `ze start <file>`, which opens or creates a store) |
| Local route, default active config or stdin (`-`) | Read-only disk store opened at `resolve.StoreDir(configPath)` | `TargetStorePresent` when open, `TargetStoreAbsent` on `storage.ErrNoStore`, or `TargetStoreInspectError` (carrying `InspectErr`) on any other open failure |

Keeping the read handle and `LGTargetCapability` separate ensures that a daemon
serving HTTPS from an in-memory store inspects its active configuration and
never reports a false inherited-HTTP downgrade or `config-lg-invalid` error just
because no on-disk `database/` folder exists.

<!-- source: internal/component/doctor/doctor.go -- SetDaemonStore, runChecksWithDaemon, resolveStorageWithDiag, resolveStorageWithDiagErr -->
<!-- source: internal/component/doctor/answer.go -- Answer -->
<!-- source: cmd/ze/hub/register_lg_doctor.go -- checkLGListeners -->
<!-- source: internal/component/config/lg_transport.go -- LGTargetCapability -->
<!-- source: internal/component/pki/doctor.go -- checkCARoot, the no-store refusal -->
<!-- source: internal/component/web/doctor_material.go -- webTLSMaterialDiagnostics, the no-store refusal -->

## Health checks produce warnings before reading them

`checkFirewallHealth` calls `AuditTables()` and `checkIfaceHealth` calls
`CheckAllInterfaceErrors()`. Each kernel call runs on a goroutine with a
one-second timeout, so a stuck kernel call cannot stall the health endpoint.

`AuditTables` has three outcomes, not two: it finds drift, it finds none, or it
could not read the kernel at all. The third returns an error beside its zero
finding count, and `checkFirewallHealth` reports it as degraded with the reason
"firewall audit could not run". A check that answers healthy for a kernel it
never read publishes an answer it does not have.

A desired ze_* table the kernel no longer has is DRIFT, and it raises
`firewall-drift` with the other structural differences. The apply that
installed the table returned long ago, so its absence means something outside
ze removed it, and nothing else looks for it: the `firewall-stale-table` branch
reports only tables ze does NOT want. `ze_vrrp` carries the RFC 9568 Section
6.4.3 accept filter, so the table vanishing means a non-owner router accepts
packets for the virtual address.

The `l2tp` check reads the data-plane outcome the subsystem recorded at start,
not only whether the subsystem is registered. A listener whose kernel worker
could not be built (no l2tp generic netlink family, the
`ze.l2tp.disable-kernel-dataplane` knob, a non-Linux build) still establishes
sessions on the control plane, and none of them carries traffic, so the check
reports degraded with that reason.

The `vpp` check dials the socket the running vpp component dials
(`Connector.Socket`, the configured `vpp { api-socket }`), not a fixed path.
While VPP is the interface backend, a vpp component that is not running, a
socket file that does not exist and a socket that refuses connections each
report down with the path and `ze doctor` as the next step: a VPP backend
whose daemon never started has no data plane, so it never reads healthy. A check with nothing to measure registers through
`health.RegisterWhen`: while its gate answers false the report omits the row,
and a gate that panics reports the row down.

<!-- source: internal/plugins/iface/vpp/health.go -- checkVPPHealth, vppHealthApplies, activeVPPSocket -->
<!-- source: internal/component/vpp/conn.go -- Connector.Socket -->
<!-- source: internal/core/health/registry.go -- RegisterWhen, invokeCheck -->
<!-- source: internal/component/firewall/audit.go -- firewall drift audit -->
<!-- source: internal/component/iface/health.go -- interface error counter tracking -->
<!-- source: internal/component/l2tp/health.go -- checkHealth -->
<!-- source: internal/component/l2tp/subsystem.go -- kernelDataPlane -->
<!-- source: internal/component/bgp/reactor/session_health.go -- EOR timeout and session anomaly -->

Five bounds keep the checks honest:

| Check | Bound | Reason |
|-------|-------|--------|
| Route-count anomaly | 100-prefix floor | a route-server client or a management peer holds 1 to 5 routes, and any ratio on those is noise |
| Per-family EOR | one timer per peer, expected against received family count | the warning clears only when every negotiated family has sent EOR, not on the first one |
| Firewall drift | skipped while `LastApplied() == nil` | before the first apply there is nothing to compare, so every table reads as drift |
| VPP health | registered with `health.RegisterWhen`, gated on `interface backend vpp` being the loaded backend | a host with no VPP has no row, so it neither answers 503 forever nor carries a healthy row nobody measured |
| IPsec and L2TP health | registered with `health.RegisterWhen`, gated on the configuration (`plugin/plugin-system.md`, "Whether the configuration asks for a component"). No row is hidden because its engine is down, and an L2TP that still runs after a reload removed it keeps its row | a router that configures neither has neither row, and a configured engine that does not run keeps its down or degraded row |

Prefix counting is unconditional rather than gated on a configured maximum,
because the anomaly detector needs a count on every peer. An early return in
`applyPrefixDelta` skips the family-string allocation when neither metrics nor
warnings are configured.

The FIB pending map is capped at 10000 entries, so a catastrophic backend
failure cannot grow it without bound.

## The dependency inventory is a test

`TestDoctorDependencyInventory` holds an expected total. Adding a runtime
dependency without a doctor check fails it, which forces the decision to be
made rather than forgotten.

## Every problem site names a doctor code

<!-- source: internal/le/arch/doctorcoverage/sites.go -- sitesOf, siteOf, codeAttr, resolve, findingsOf, findingSite -->
<!-- source: internal/le/arch/doctorcoverage/codes.go -- coveredCodes, checkDeclarations, addCheck -->
<!-- source: internal/le/arch/doctorcoverage/report.go -- checkLines, treeReport, judgeChange, addedSites -->
<!-- source: internal/le/arch/doctorcoverage/register.go -- changecheck.Register -->

The inventory test counts dependencies. It says nothing about the problems an
operator meets while Ze runs. `./le arch doctor-coverage` is the gate for
those. Three kinds of call are a problem site, and so is a finding the doctor
or the config validator builds:

| Site | Where the operator meets it | How it names its code |
|------|-----------------------------|-----------------------|
| A `Warn` or `Error` log line, any form (`WarnContext`, `Log` and `LogAttrs` at `slog.LevelWarn` or `slog.LevelError`), its message a literal, a constant, a concatenation, a string variable or an error's text; or a call of a wrapper that forwards its message and attributes to one | the log | a `code` attribute: `"code", diagnostic.CodeDoctorX` among the key-value arguments, or `slog.String("code", ...)`, nested in an operator error's `LogAttrs` included; a wrapper's call names it among the attributes it passes |
| `report.RaiseWarning` or `report.RaiseError` | `show warnings`, `show errors` | its code argument |
| `health.Register` or `health.RegisterWhen` | the health endpoint | none: a health row carries a name, so the audit maps it to its check by hand |
| a `diagnostic.Diagnostic` composite literal (a doctor finding), or an `rpc.DoctorCheckDiagnostic` literal (the finding a plugin's doctor callback answers) or one of its SDK alias `sdk.DoctorCheckDiagnostic`, written plainly, with `&`, as an elided element of a slice literal, through an import alias, or unqualified inside the declaring package | `ze doctor`, `show doctor`, config validation, `ze config fix --plan` | none: a finding is judged by its `Fix` field, not by a code |

The scan reads syntax, not types, so a method call on a value is a log call
only when its arguments read as one: the message is a string the source
shows (a literal, a constant, a concatenation with a string operand, a
variable an enclosing function declares as a string or with a string value,
an error's `Error()` text, a `String()` or `fmt.Sprint` call), or the
message is followed by attributes. A value's `Error(err)` with nothing after
it is no site, because `err` is no string. A wrapper is a function or method
whose last two parameters are a string message and a variadic attribute list,
and whose body passes both on, the message alone or with a prefix
concatenated (`"iface dhcp v6: "+msg`), to a `Warn` or `Error` call or to
another wrapper (dhcpserver's `warnUnserved` forwards to `warnLimited`, which
forwards to `Warn`). It is found from its body, never from its name. Each
call of a wrapper is a site of the wrapper's level, judged for the `code`
attribute that call passes, and the forwarding call inside the wrapper is
none. With no types, a name is matched as Go scopes it: a function by its
package and name, a method by its name in its package, and an exported
method by its name anywhere. A method named `Warn`, `Error` or `Log` is
judged by its own shape instead. A `Log` whose level the source does not
spell (`x.Log(ctx, level, msg)`) is no site, and neither is a wrapper that
forwards one. A call through a function value (`seg.warn = r.warnWithheld`,
then `seg.warn(...)`) names no wrapper, so the line would be judged nowhere.
A wrapper under the site roots whose name is used other than as the callee
of a judged call (stored in a field, passed as an argument, returned, or used
at all from a file outside the site roots) escapes, and it is judged in two
places. Each direct call of it stays a site, judged for the code that call
passes, as for any wrapper. Its forwarding call is a site too, standing for
the calls made through the value. A forward passes its caller's attributes
on and spells no code of its own, so that site is always uncovered: it is
listed once in the report as an uncovered site, and a commit is refused for
it only when the commit carries the file that holds the forward and that file
held no such site before it. The gate judges only the files a commit carries,
so a commit that adds the escaping use in another file, without the
wrapper's, is admitted, and so is a commit that adds a direct call with a
declared code. dhcpserver's
`warnWithheld` escapes, and its call of `warnLimited` is a site. Names are
matched without types, so a field or a local of the same name also makes a
wrapper escape, which adds its forward as a site and never loses a line. A
wrapper outside the site roots is judged only at its callers, since its
forward is in no judged file. The forwards are
marked once every wrapper is found, so a wrapper's call of another found in a
later pass is a forward too, whatever the file and declaration order.
<!-- source: internal/le/arch/doctorcoverage/wrappers.go -- findWrappers, candidateOf, forwardsOf, passesOn, escapedRefs, holds, stringValued, stringName -->
<!-- test: internal/le/arch/doctorcoverage/judge_test.go TestGateSeesWrapperAndNonLiteralWarn -->
<!-- test: internal/le/arch/doctorcoverage/judge_test.go TestGateJudgesEscapingWrapperAtItsForward -->
<!-- test: internal/le/arch/doctorcoverage/judge_test.go TestGateMarksEveryForwardWhateverThePassOrder -->
<!-- test: internal/le/arch/doctorcoverage/report_test.go TestDoctorCoverageReportListsPluginFindings -->
<!-- test: internal/le/arch/doctorcoverage/judge_test.go TestDoctorCoverageCheckRefusesPluginFindingWithoutFix -->

A site is covered when its code is one that a doctor check declares. The
gate reads the covered codes from the same parsed source the sites come from,
never from the registries linked into `le`: every composite literal of a
doctor check declaration type (`diagnostic.DoctorCheck`,
`registry.DoctorCheckDef`, `rpc.DoctorCheckDecl` and its SDK alias,
`kernelcap.Capability`, whose check `kernel-capability-<Subsystem>` declares
its `CodeAbsent` and `CodeUnknown`, and `vpp.StartupRuntime`, whose check
`vpp-startup-<name>` declares its `Code`), whatever registers it, and every
`diagnostic.EventCode` literal, whose code is declared by each
`diagnostic.DoctorCheck` literal that sets `DeclaresEventCodes: true` (see
"Event codes" below). Each code in its
`Codes` list resolves the way a site's code does (a literal, a constant of its
package, an exported constant of another tree package), and the list may be a
package-level variable. So a check in a package no composition root imports
covers its codes, and the commit form reads each side's covered set from that
side's tree: a commit that adds a check and its first use is admitted. The
gate holds no list of codes. Its list of declaration types is a second copy
of what the registries hold, so
`TestDoctorCoverageSourceHoldsEveryRegisteredCode` links the product and
fails when a registered check declares a code the source read misses. A code
must be a literal or a constant the scan can read: a code built at run time
cannot be matched to a check, and is refused like a missing one.

A doctor finding is the record the operator reads as it is, so it is covered
when it names what clears it: its `Fix` field is set to anything other than
the empty string literal. A literal with no `Fix`, or with `Fix: ""`, is
uncovered; a constant, a variable or a call counts as set, because only a
literal can be read as empty. Only the literal is read: a `Fix` a caller
assigns afterwards (`diags[i].Fix = ...` over the findings a shared helper
built) is not seen, so the helper's literal reports `no-fix` even on the path
whose caller sets one. A literal with no element at all is the zero
value a function answers beside "no finding" (`return
diagnostic.Diagnostic{}, false`), and is no site. The call sites are judged
under the three site roots, because a library's caller decides what the
operator sees; a finding is judged under every shipped tree,
`internal/core` and `internal/appliance` included, because a doctor check's
own result reaches the operator unchanged. A finding's code needs no check
declaring it. Each site's kind and status are on `Scan`'s `Site` record
(`Kind` `doctor-finding`, `Status` `fix-set` or `no-fix`), and
`Status.Covered` answers covered for a call site or a finding alike.
`ScanSide` is `Scan` over one side of a commit; `./le arch error-inventory`
reads it there, so its commit judge leaves a writer call on a line this scan
names to this gate (`docs/contributing/error-inventory.md`).
<!-- source: internal/le/arch/doctorcoverage/report.go -- ScanSide -->

| Form | What it judges | Exit |
|------|----------------|------|
| `./le arch doctor-coverage check` | the sites on the lines changed since the upstream: call sites under `internal/component`, `internal/plugins` and `cmd/ze`, findings in any shipped Go. A site with no code, a run-time code, or a code no check declares is refused, with its file and line and the cover; so is a finding with no `Fix`, whose cover is to set `Fix` to the command or config statement that clears the finding. A health row is listed but not refused | 0 clean, 1 refused, 2 could not judge |
| `./le arch doctor-coverage report` | every site in the tree that is not covered, grouped by enclosing subsystem directory (`docindex.SubsystemOf`) and owner package, with counts, the doctor findings and those with a `Fix` among them. A site the change did not add is reported here and never refused | 0, or 2 |
| `./le commit create` | the sites the commit adds: it scans the tree as the commit leaves the carried Go files and as the parent holds them, and refuses each refusable site in a carried file that the parent held fewer of, keyed by file, call (a finding's type), message and code expression. Moving an old uncovered line is no addition; a new or reworded one is, and so is a covered line whose code, or a finding whose `Fix`, the commit removes. A commit carrying no shipped Go is admitted without a scan | refused, or exit 3 when the check could not judge |

No marker comment exempts a site, because the scan never reads comments. A
transient class (a peer reset that recovers, one retry) still carries its
code: it raises its event on the report bus under that code, so the event
is reported under it rather than only logged. The `code` key is the doctor
code's: the scan reads whatever value a log call gives it as a doctor code,
so a protocol code or an exit code goes under another key, and under `code`
it is refused like an undeclared code. A line that reports nothing wrong is
not a problem site and logs at `Info` or `Debug`: a `Warn` that reports
success owes a code no check could declare. The commit form registers into
the `changecheck` seam from the package's own `register.go`, so the commit
code never names it (`docs/contributing/committing.md`). A scan that finds fewer than
1000 sites, or a covered set below 20 codes, exits 2: a call shape or a
declaration type the gate no longer matches would otherwise read as a clean
tree, or refuse every new line.

## Recent events: the report bus in show doctor

A transient problem (a peer reset that recovered, one failed retry) is no
state a check can probe after the fact. Its producer raises it on the report
bus (`internal/core/report`): an error event into the bounded error ring, or an
active warning until the producer clears it. `show errors` and `show warnings`
print that store. The `recent-events` check, owned by `internal/component/doctor`
because the bus is core and has no component, reads the same store
(`report.Errors` and `report.Warnings`) and keeps no copy of its own.

It runs in the `runtime` phase, so only `show doctor` runs it: in the local
`ze doctor` process the bus is always empty. It answers one row per producer
code and subject, error events and active warnings apart, newest first:

| Part of the row | What it holds |
|-----------------|---------------|
| Code | the event's own code, when `ze show diagnostic` describes it; otherwise `doctor-recent-events`, with the event's code written in the message |
| Severity | `warning`, whatever the event's: the event already happened and its owner may have recovered, so the row never makes the box read not ready |
| Message | the source, error event or warning, the subject, how many times it happened and when it last did (RFC 3339, UTC), and the newest event's message |
| `fix` | the fix the newest event's raise carried (`report.RaiseErrorFix`, `report.RaiseWarningFix`); when it carried none, `show errors` for error events and `show warnings` for warnings, which each list every event behind the row |

A covered error event gives no row (`report.CoverErrors`), and `show errors` still
lists it. A refused commit raises two events: one from the transaction and one from
the reload above it, which has the fix. The reload covers the transaction's event of
the same operation, so doctor shows one finding. The next accepted reload covers
the refused reloads before it, so the finding goes when a commit works. When ze puts the
earlier configuration back after a refusal, that covers nothing. State that a plugin of
a refused commit can have left behind has a subject of its own
(`config-reload-leftover`) and stays, because a later commit does not remove it. An
event with no operation id is never covered by another.
<!-- source: internal/component/plugin/server/server_events.go -- coverTransactionEvents, coverRefusedReloads -->
<!-- source: internal/component/doctor/checks_recent_events.go -- openErrors -->
<!-- test: internal/component/plugin/server/reload_refused_once_test.go TestRefusedCommitIsOneOpenEvent, TestRestoredConfigurationIsNoCommitThatWorks, TestLeftoverStateStaysOpen -->

The producer knows the command that fixes its subject, so the fix travels on
the raise (the `Issue` field `Fix`, JSON key `fix`, at most 256 bytes) rather
than in a table of codes here. `report.RaiseWarning` and `report.RaiseError`
raise with no fix.
<!-- source: internal/core/report/report.go -- Issue, RaiseWarningFix, RaiseErrorFix, validFields -->

Captured-session L2TP teardown raises `doctor-l2tp-control-send` when its control
message cannot be sent. The retained event names the actual peer and socket
failure, with `ze show errors` as the next command. Local teardown still ends
only the captured session; a stale capture performs no send and raises no event.
Peer receipt and native PPP cleanup remain separate outcomes.
<!-- source: internal/component/l2tp/diagnostic_control.go -- reportCapturedControlSendFailure -->
<!-- source: internal/component/l2tp/teardown.go -- teardownCapturedSession -->

An L2TP message with an AVP Ze could not reveal raises
`doctor-l2tp-hidden-avp-unrevealed` from `l2tp`, the subject the peer that sent
it, on the TunnelID=0 SCCRQ path and on an open tunnel alike. The fix follows
the reason: with no secret, configure `l2tp shared-secret` to the one the peer
hides AVPs under; on a length mismatch, check that the configured secret
matches the peer's; for a hidden Random Vector, or a hidden AVP with no Random
Vector before it, correct the peer, which violates RFC 2661 Section 4.3. The
warning line carries the code and the peer. A message on an open tunnel is not
rate-limited, so the event is raised at most once a minute per peer through
`report.RaiseErrorFixOnce`.
<!-- source: internal/component/l2tp/hidden.go -- hiddenLeft.log, hiddenRevealFix -->
<!-- source: internal/component/l2tp/register_hidden_diagnostic.go -- reportHiddenLeft -->
<!-- test: internal/component/l2tp/register_hidden_diagnostic_test.go TestHiddenLeftCarriesCodeAndRaisesEventForPeer -->

An idle timer that cannot read its session's receive counter raises the
warning `doctor-l2tp-idle-counter-unread` from `l2tp`, the subject the
session's subscriber ID, with the interface and the read error, and
`ze show warnings` as the fix. The session stays up, because a counter that
cannot be read is no idle time. The warning is raised once for a run of failed
reads, and it is cleared at the next good read or when the session ends. The
warning line carries the code.
<!-- source: internal/component/l2tp/register_idle_counter_diagnostic.go -- reportUnread, reportReadable, clearIdleCounterUnread -->
<!-- test: internal/component/l2tp/session_timeout_test.go TestIdleTimeoutReadFailureLogsOncePerRun -->

An L2TP call refused at `max-sessions`, or a tunnel refused at `max-tunnels`,
raises `doctor-l2tp-admission-limit` from `l2tp`, at most once a minute per
tunnel for sessions and once a minute for tunnels, through
`report.RaiseErrorFixOnce`, with `set l2tp max-sessions <count>` or
`set l2tp max-tunnels <count>` as the fix. The warning line carries the code.
A refusal whose slots are held by removed sessions with unconfirmed cleanup is
not this event: it raises a `doctor-ppp-cleanup` warning, which `show warnings`
lists beside the cleanup failures that hold the slots.
<!-- source: internal/component/l2tp/register_admission_diagnostic.go -- reportSessionLimit, reportTunnelLimit -->
<!-- source: internal/component/l2tp/session_retirement.go -- reportCleanupHeldSessionSlots, reportCleanupHeldTunnelSlots -->

A login refused because its client filled its budget of refused logins raises
`doctor-login-limited` from `login`, the subject the surface, at most once a
minute per surface through `report.RaiseErrorFixOnce`. Every surface with the
limit raises it: SSH passwords, the web interface, the gRPC API, MCP, gNMI, the
looking glass and Prometheus. The fix is the `ze show audit` query that lists the
refused logins of that surface (`LogRefusal`). Prometheus keeps no audit record,
so its fix is `ze show diagnostic doctor-login-limited` (`LogUnauditedRefusal`).
The surface writes one warning line that carries the code for each client in a
window of one minute, and `suppressed` counts the refusals of that client since
its last line that got none.
<!-- source: internal/core/authlimit/report.go -- LogRefusal, LogUnauditedRefusal -->
<!-- source: internal/component/telemetry/exporter/server.go -- checkBasicAuth -->
<!-- test: internal/core/authlimit/report_test.go TestLogRefusalIsBoundedAndCoded -->
<!-- test: internal/core/authlimit/report_test.go TestRefusalsOfOneClientShareALine -->

An L2TP subscriber that the IPv6 prefix pool refuses a delegated prefix raises
`doctor-l2tp-prefix-not-delegated` from `l2tp`, the subject the subscriber ID,
the message the pool's reason (no pool configured, the pool exhausted, or a
RADIUS-assigned prefix that could not be reserved), and `ze show l2tp pool`
as the fix. The warning line carries the code, the subscriber, the tunnel and
session IDs and the reason. The subscriber's router sends its Solicit again
every few seconds, so the session's binding reports its refusals at most once
a minute, the line and the event alike, and a report after held-back
refusals counts them.
<!-- source: internal/component/l2tp/register_prefix_diagnostic.go -- prefixRefusalLimiter.note, prefixRefusalLimiter.report -->
<!-- source: internal/component/l2tp/handler_registry.go -- BindPrefixDelegation -->
<!-- test: internal/component/l2tp/prefix_delegation_test.go TestBindPrefixDelegationReportsRefusalOncePerWindow -->
<!-- test: internal/component/l2tp/prefix_delegation_test.go TestPrefixRefusalReportedAgainAfterWindow -->

A Framed-Route or Framed-IPv6-Route text in an Access-Accept that Ze cannot
parse is skipped, and the rest of the authorization applies. The skip raises
`doctor-radius-framed-route-skipped` from `l2tp-auth-radius`, the subject the
subscriber's user name, the message the attribute name and the parse error
only, and the fix `correct the subscriber's RADIUS profile`. A profile repeats
the bad text on every Access-Accept, so the event is raised at most once a
minute per subscriber.
<!-- source: internal/component/l2tp/plugins/authradius/extract.go -- appendFramedRoutes, reportFramedRouteSkipped -->
<!-- source: internal/component/l2tp/plugins/authradius/register.go -- init -->
<!-- test: internal/component/l2tp/plugins/authradius/extract_route_diagnostic_test.go TestFramedRouteSkippedCarriesCodeAndRaisesEventForSubscriber -->

A login Ze refuses because its Access-Accept requires PPP encryption, or carries
an encryption policy or a Microsoft attribute Ze cannot read, raises
`doctor-radius-encryption-required` from `l2tp-auth-radius`, the subject the
subscriber's user name, the message which of the three it is, and the fix the
change to the RADIUS profile. No key attribute is read or copied. A refused
subscriber dials again at once, so the event is raised at most once a minute per
subscriber.
<!-- source: internal/component/l2tp/plugins/authradius/encryption_policy.go -- reportEncryptionRefusal -->
<!-- test: internal/component/l2tp/plugins/authradius/encryption_policy_test.go TestAcceptRequiringEncryptionIsRefusedWithItsReason -->

A login Ze refuses because an attribute of its Access-Accept has another length
than its RFC gives raises `doctor-radius-attribute-invalid` from
`l2tp-auth-radius`, with the same subject and limit. The message gives the
attribute and the length it had, and the fix the change to the RADIUS profile.
An Access-Accept that names a Service-Type or a Framed-Protocol Ze does not offer
raises the same code. The warning for an MS-CHAPv2 login with no usable
MS-CHAP2-Success carries that code and raises no event.
<!-- source: internal/component/l2tp/plugins/authradius/attribute_length.go -- refuseForAttributeLength -->
<!-- source: internal/component/l2tp/plugins/authradius/handler.go -- reportAttributeRefusal, raiseLoginRefusal, doRADIUS -->
<!-- test: internal/component/l2tp/plugins/authradius/rfc2865_attribute_length_test.go TestAttributeOfAWrongLengthRefusesTheLogin -->
<!-- test: internal/component/l2tp/plugins/authradius/rfc2865_empty_attribute_test.go TestEmptyAttributeRefusesTheLogin -->

An answer that is neither an Access-Accept nor an Access-Reject refuses the login
and raises `doctor-radius-unexpected-answer`, with the same subject and limit. The
warning for a login no RADIUS server decided carries `doctor-radius-unreachable`
and the fix `ze show aaa servers`. It raises no event, because the server monitor
raises `doctor-aaa-server-down` for each server. The warning for a login that
meets no RADIUS client carries the same code and the fix `ze doctor`.
<!-- source: internal/component/l2tp/plugins/authradius/handler.go -- handle, doRADIUS -->
<!-- test: internal/component/l2tp/plugins/authradius/login_warning_test.go TestEachRefusedLoginWarningHasACodeAndAFix -->

A subscriber login that ended before its answer is one Info line, with no code
and no report, for L2TP and PPPoE alike. An answer PPP refuses for another reason
raises the warning `doctor-internal-defect`, with the fix `ze show warnings`. A
second answer to one login is such a reason, also after PPP took the first one or
the session ended.
<!-- source: internal/component/l2tp/drain.go -- LogUndeliveredAnswer -->
<!-- source: internal/component/l2tp/ppp/request.go -- LoginEnded -->
<!-- source: internal/component/l2tp/ppp/manager.go -- AuthResponse, ErrLoginAnswered -->
<!-- test: internal/component/l2tp/ppp/second_answer_test.go TestSecondAnswerIsNoEndedLogin -->

An operator login that Ze refuses because the RADIUS server sent an attribute of a
length its RFC does not allow raises `doctor-radius-admin-attribute-invalid` from
`radius`, the subject the user name, at most once a minute for each user. The
message names the attribute, and the fix the change on the RADIUS server.
<!-- source: internal/component/radius/empty_attribute.go -- refusesAttributeLength -->
<!-- test: internal/component/radius/rfc2865_empty_attribute_test.go TestEmptyFilterIDRejectsTheLogin -->

Shared CLI history publishes failed reads and writes as
`doctor-cli-history-read` and `doctor-cli-history-write`, from `cli-history` on
the fixed subject `command-recall`. Missing history raises nothing. Each class
raises at most once per minute across users and modes, using
`report.RaiseErrorFixOnce` and the existing error ring as its deduplication
ledger. A write that later succeeds still leaves the earlier event. The
messages classify the operation and mode without copying commands, usernames,
uploaded content or storage error values. The next diagnostic command is
`ze show doctor`, which includes the existing storage readiness checks.

An overdue web cleanup raises `doctor-web-cleanup-overdue` from `web-server`
on `web-shutdown`, with the same minute bound across concurrent shutdown calls.
Its command is `ze show log recent | limit level err | limit component web.server`. The
service keeps joining admitted requests and accepted history publications;
the diagnostic allowance never releases their borrowed store.
<!-- source: internal/component/cli/history_diagnostic.go -- reportHistoryReadFailure, reportHistoryWriteFailure -->
<!-- source: cmd/ze/hub/service_web.go -- webService.Shutdown -->

A monitor started from an interactive SSH or `ze cli` session hands a failure
to its operator as its last line. When the operator can no longer see that
line, it raises `doctor-monitor-session-failed` from `ssh-server` on
`monitor-session`: the files its `| save` named could not be written after the
operator stopped the monitor, the handler's error arrived after that stop, or
the temporary `.ze-save-` files of a monitor that failed could not be removed.
It raises at most once per minute across sessions, without the username or the
error value, which the `ssh` log line under the same code carries. Its
command is `ze show log recent | limit level warn | limit component ssh`.
<!-- source: cmd/ze/hub/register_ssh_monitor_diagnostic.go -- raiseMonitorSessionFailed -->
<!-- source: cmd/ze/hub/ssh_monitor_session.go -- handlerMonitorSession.run, handlerMonitorSession.report -->

The browser request boundary reports a failed recall submission, including an
invalid receipt, as `doctor-web-history-unavailable`. A failed JSON delivery
uses `doctor-web-history-response`. Both come from `web-history`, on the fixed
subjects `command-recall` and `command-recall-response`. Each class raises at
most once per minute without commands, usernames or raw errors. Both name
`Open /cli and reconnect to restore command recall` as their next action.
These classes describe browser operations, separate from shared storage reads
and writes.
<!-- source: internal/component/web/register_cli_history_diagnostic.go -- reportBrowserHistoryUnavailable, reportBrowserHistoryResponseFailure -->

A failed network shutdown raises `doctor-web-network-cleanup` from `web-server`
on `web-network-cleanup`, before the service drains history. It names
`ze show log recent | limit level err | limit component web.server` and raises at most once
per minute. The service still joins history and returns both failures. Startup
cleanup and standalone shutdown rely on these constituent producers instead of
logging the joined error again.
The network grace's own expiration does not raise this event when forced
closure and request joins complete successfully. Unexpected cancellation,
transport failures and failed forced closure still raise it; route and history
cleanup failures retain their separate classifications.
<!-- source: cmd/ze/hub/register_web_history_diagnostic.go -- reportWebNetworkCleanupFailure -->
<!-- source: cmd/ze/hub/service_web.go -- webService.Shutdown, runWebOnly, startWebServer -->

An active warning whose code another `runtime` check declares in its own
`Codes` is that check's row and is not repeated here: the check reads the state
the warning mirrors, so one fault gives one row (`doctor-plugin-stopped` is
reported by `plugin-stopped`, not by `recent-events`). The same holds for a
running plugin's doctor check: `show doctor` asks the plugins first, and hands
the runtime phase the codes declared by each plugin check that answered, so a
plugin that raises a warning under a code its own check reports gives one row.
A plugin check whose callback failed reports no state, so its codes are not
handed on and the warning still renders here beside the
`doctor-plugin-unreachable` row. Error events always render, because they are
history no state check reports.
<!-- source: internal/component/doctor/checks_recent_events.go -- ownedCodes, warningsNoCheckOwns -->
<!-- source: internal/component/doctor/cmd/show.go -- answerDaemonDoctor, collectDoctorChecksFrom, pluginCheckAnswer -->
<!-- test: internal/component/doctor/checks_recent_events_test.go TestRecentEventsSkipsWarningAStateCheckOwns -->
<!-- test: internal/component/doctor/cmd/show_recent_events_test.go TestShowDoctorListsAPluginOwnedWarningOnce -->

### A problem owned by a retained resource

A daemon-owned resource can outlive the plugin process that reported its
failure. Its owner reserves one `report.ResourceWarning` slot before native
work starts. A full reservation set refuses that admission; an unrelated
warning cannot consume the reserved capacity later. The reservation and exact
failure episode remain in the daemon through process loss. Ordinary source
cleanup, warning clearance, same-key raises and warning-cap eviction cannot
delete or replace the original cause, subject, fix or first-raised time.

The owner retains one `ResourceWarningEpisode` before publishing. The episode
keeps bounded first and latest actual failure causes, its original fix and
first-raised time. `Update` changes only that same episode's latest cause.
Optional structured details preserve the original resource identity. Ze copies
the first map. Callers MUST keep mutable values inside that map unchanged.
Domain cleanup counts remain independent. Retrying its publication changes no
native state. Only its original resource's recovery proof or acknowledgement
permits `Clear`; the bus does not establish that domain fact. An old episode's
repeated clear never clears a later failure. An owner with no failure closes
its unused reservation without a synthetic raise or clear. This is
daemon-local custody; no resource pointer crosses the plugin protocol.
<!-- source: internal/core/report/resource_warning.go -- NewResourceWarning, ResourceWarning.NewEpisode, ResourceWarningEpisode.Publish, ResourceWarningEpisode.Update, ResourceWarningEpisode.Clear, ResourceWarning.Close -->


A plugin that declares `exit-confirms-cleanup` reserves its original process's
warning slot before native startup. Its terminal failure produces
`doctor-plugin-cleanup`, including the retained cause and actual exit outcome.
The host also captures a forked runner's structured final cause when log relay
is disabled. Incomplete stderr leaves cleanup unknown. Only that original
engine's confirmed zero return releases an unused reservation. A successful
replacement does not clear a failed original process's warning.
<!-- source: internal/component/plugin/process/terminal_cleanup.go -- AdmitTerminalCleanup, captureTerminalStderr, finishTerminalCleanup -->

### A full bus

The bus is bounded: `ze.report.warnings.max` active warnings, including
reserved resource slots, and
`ze.report.errors.max` error events, each clamped to 10000. Past the warning cap
`evictOldestWarning` drops the oldest ordinary warning in the remaining
capacity; reserved resource warnings stay owned. Past the error cap the ring
overwrites its oldest event. Both are counted, and `report.Losses` answers
the counts with the caps. The `report-bus-capacity` check, registered by
`internal/component/plugin/doctor` at the `runtime` phase, answers one
`doctor-report-bus-full` warning per kind of loss, naming the cap, how many
entries were lost and the fix: an export of the env key at twice the cap, or
`ze show warnings` / `ze show errors` when the cap is already at its largest.

A dropped warning is also absent from `report.Warnings`, so a `HealthProbe*` row
that filters on its code would read the absence as healthy while the condition
still holds. The bus keeps each evicted key until its owner clears it
(`ClearWarning`, `ClearSource`) or raises it again, and a probe with none of its
codes active reads degraded "report bus full" while one of them is in that set.
The set is bounded by the warning cap; past that bound every probe reads
degraded until the store is replaced. A plugin cannot drive the bus there on
its own: the `report-issue` route refuses a plugin's new warning past its
share of the cap (`rpc.ReportActiveWarningsShare`), so one plugin never evicts
another owner's warnings. A bus that never reached its caps reads as it
always did.
<!-- source: internal/core/report/report.go -- evictOldestWarning, mayHaveEvicted, Losses, evictionDoubt -->
<!-- source: internal/core/report/health_probe.go -- probe -->
<!-- source: internal/component/plugin/doctor/check_report_bus.go -- checkReportBusFull, busFullRow -->

### Event codes

The BGP RIB registers `doctor-bgp-selected-output` from its `init()` for
selected capture, source authorization and destination output failures raised
through `report-issue`. This event registration admits those reports on the
daemon's bus when the RIB runs internally or in another process. Its separate
Stage 1 `bgp-rib-selected-output` doctor declaration lets the daemon query the
RIB's live state; that declaration alone does not register a report-bus code.
<!-- source: internal/component/bgp/plugins/rib/register.go -- init -->
<!-- test: internal/component/bgp/plugins/rib/rib_selected_report_registration_test.go TestSelectedOutputReportRegistrationBothTransports -->

The BGP source authority service declares `doctor-bgp-source-lease-cleanup`
for a stopped selecting process or a permanently removed source whose revoked
final writes miss their join deadline. The event names the process or exact
source peer and gives `ze request restart` as the repair. Authority stays
revoked. A context-free source stop keeps its completion barrier closed until
the already-canceled guards finish; a report of overdue work is not a successful
join. The code is reported by the existing recent-events check.
The same process-generation barrier owns an unfinished enhanced-refresh Begin,
including an empty replay: it retires and joins that original Session. Successful
retirement adds no warning class. The existing code also reports a failure to
remove an ended selecting process's current output after retiring the captured
destination; that report gives `ze show bgp peer` as the next check.
<!-- source: internal/component/bgp/reactor/register_source_lease.go -- sourceLeaseCleanup, completeSourceLeaseRemoval -->
<!-- source: internal/component/bgp/reactor/register_source_lease.go -- sourceGenerationCleanup -->
<!-- source: internal/component/bgp/reactor/selected_cleanup.go -- retireSelectedOwner -->
<!-- source: internal/component/bgp/reactor/selected_refresh_owner.go -- joinSelectedRefreshClose -->

A BGP session raises its own problems on the bus under doctor codes the
reactor spells in `doctor_codes.go` and registers as event codes
(`sessionEventCodes`): the warnings `doctor-bgp-session-stuck` (naming the FSM
state the session waits in), `doctor-bgp-session-flap`, `doctor-bgp-eor-timeout`,
`doctor-bgp-op-queue-full`, `doctor-bgp-prefix-threshold`,
`doctor-bgp-prefix-hold`, `doctor-bgp-prefix-stale` and
`doctor-bgp-router-id-shared`, and the error events
`doctor-bgp-notification-sent`, `doctor-bgp-notification-received`,
`doctor-bgp-session-dropped`, `doctor-bgp-route-count-anomaly` and
`doctor-bgp-send-hold-expired`. The fix for a session event is
`ze show bgp peer | limit ip <address>`. The other fixes are the `set` of the peer's
`prefix maximum` for a threshold or a hold, `update bgp peer <address> prefix` for stale limit data,
a numeric `set` of `behavior op-queue-size` for a full queue, and
`set bgp session allow-shared-router-id true` for a shared router-id. At the hard
limit, reduce the operation rate and retry after the backlog drains. The event
`doctor-bgp-departed-paths-kept` names a session Ze closed because a peer of
another AS connected from a dynamic member's address and the purge of the previous
peer's retained paths failed. It gives the cause and the fix. The event
`doctor-bgp-retention-unanswered` names an idle dynamic member that stays because
`bgp-rib` did not say whether it still retains its paths, at most once in ten
minutes for one member. The reactor also
registers the `bgp` health row over its own constants of the stuck, flap and
EOR codes, so the row and the raises share one spelling. The reactor's
`bgp-runtime` check registers at the `runtime` phase beside
`bgp-source-receipt-issuer`. `recent-events` reports a dropped operation
under `doctor-bgp-op-queue-full`. If a dropped teardown leaves the current
session running after an administrative shutdown or a binding restart was
refused, `bgp-runtime` also reports the outstanding action under
`doctor-bgp-session-teardown-not-queued` and gives the command to retry it.
The prefix-hold warning serves `ze show warnings` and the login banner.
In `show doctor`, `bgp-runtime` reports the active hold as an error.
<!-- source: internal/component/bgp/reactor/register_diagnostic.go -- sessionEventCodes, init -->
<!-- source: internal/component/bgp/reactor/session_prefix.go -- peerShowFix, prefixMaximumFix, prefixRefreshFix, raiseSendHoldExpired, raisePrefixHold -->
<!-- source: internal/component/bgp/reactor/register_doctor_runtime.go -- bgpRuntimeDiagnostics -->
<!-- test: internal/component/bgp/reactor/session_health_test.go TestBGPReportCodesAreDoctorCodes -->
<!-- test: internal/component/bgp/reactor/session_health_test.go TestBGPHealthRowDegradesOnSessionStuck -->
<!-- test: internal/component/bgp/reactor/session_health_test.go TestBGPRaiseCarriesFix -->

The FlowSpec bridge registers two codes. The error event
`doctor-flowspec-rule-refused` names a route whose rule the kernel refused, at most
once a minute, with `ze show doctor kernel-capabilities` as the fix. The warning
`doctor-flowspec-rules-pending` stands while the firewall does not hold the last
FlowSpec change, with `ze show firewall ruleset` as the fix. Both go to the report
bus directly, because the bridge runs inside the daemon only.
<!-- source: internal/plugins/flowspec-firewall/register_doctor_codes.go -- doctorDiagnosticCodes -->
<!-- source: internal/plugins/flowspec-firewall/apply.go -- refuseRule, waitForFirewall -->

The VPP firewall backend (`internal/plugins/firewall/vpp`) registers two
report-bus warning codes for runtime NAT44-ED state beside the component's
VPP-restart finding (`doctor-firewall-reapply`):

| Code | Raised when | Cleared when | Fix |
|------|-------------|--------------|-----|
| `doctor-firewall-vpp-nat-pending` | A VPP NAT term names an outside interface that does not exist in VPP yet, so NAT stays inactive until `interface/created` or `interface/up` arrives | NAT is programmed on the interface, the NAT term is removed, or the backend closes | Create the interface or change `output-interface` in the NAT term, then commit |
| `doctor-firewall-vpp-nat-reapply` | Reapplying firewall tables via `firewall.ReapplyBackendWithCause` after an `interface/created` or `interface/up` event failed (for the outside interface, or for another interface while a stale NAT pool binding waited for cleanup). Ze retries every 30 seconds | Any subsequent firewall apply or commit succeeds (`clearReapplyFailure`) | The operator fix carried by the failing error (unwrapped past `sdk.ErrRunningConfigLost`), or `correct what the answer names, then commit`. Never suggests restarting the firewall plugin |

<!-- source: internal/plugins/firewall/vpp/register_doctor_codes.go -- natDoctorDiagnosticCodes, natDoctorEventCodes, codeDoctorFirewallVPPNATPending, codeDoctorFirewallVPPNATReapply -->
<!-- source: internal/plugins/firewall/vpp/nat_events_linux.go -- natEventFollower, natReapplyFix, setNATState -->
<!-- source: internal/component/firewall/reapply.go -- ReapplyBackend, ReapplyBackendWithCause, clearReapplyFailure -->

The firewall component registers the warning `doctor-firewall-interface-device`, with
one finding for each interface that a rule names and whose device Ze cannot tell
([the device of an interface](firewall/README.md#the-device-of-an-interface)). Each load of
the rules asks, and so does the look that the firewall makes every 5 seconds. The fix
follows the cause. The finding clears when Ze finds the device, or when no rule names the
interface.

`doctor-firewall-interface-pattern` reports a rule on a pattern that a commit refuses and a
start loads, because the pattern matches no packet of an interface with a `mac match` or an
`os-name`. It clears when a configuration without such a rule runs.
<!-- source: internal/component/firewall/validate_interface_pattern.go -- reportSelectedPatterns -->

`doctor-firewall-reapply` also reports rules that the dataplane did not take when Ze loaded
them again for the new device of an interface. Its subject is then the interface, and not
`dataplane`. It clears at the next load that succeeds. After a plain refusal it also clears
when the interface has its device of before again
([when a device changes](firewall/README.md#the-rules-are-loaded-again-when-a-device-changes)).
<!-- source: internal/component/firewall/binding_report.go -- deviceDoubts.report, doubtCause -->
<!-- source: internal/component/firewall/device_worker.go -- deviceWorker.reload, deviceWorker.forgetRefusal -->

The check declares `doctor-recent-events` and every event code. An owner that
raises a transient code on the bus registers it from its `init()` with
`diagnostic.RegisterEventCode(diagnostic.EventCode{Code: ...})`, the code a
literal or a constant. The registry refuses a code `ze show diagnostic` cannot
describe: its entry must be in the builtin table (`builtinCodes`, read
directly, because it registers only after `init()`) or registered already.
Two owners may register one code. The check sets `DeclaresEventCodes`, so
every listing of the doctor registry (`DoctorChecks`, `DoctorChecksForPhase`)
answers its `Codes` followed by `diagnostic.EventCodes()`: the codes are added
when the registry is read, because the owners' `init()` order is not fixed.
The doctor-coverage gate reads the same declaration from the source: an
`EventCode` literal's code is covered under every `DoctorCheck` literal that
sets `DeclaresEventCodes: true`.

A bus code nobody registered is still rendered under its own code when
`ze show diagnostic` describes it, and under `doctor-recent-events` when it
does not: so a transient class is covered either by its registration here or
by a code its own owner's check declares, and raising the event on the bus is
what makes this check report it. Registering a code whose sites only log, and
never raise, would declare a row this check never shows: every site carrying
a registered event code raises it.

The plugin infrastructure's faults that had only a log line follow that rule.
Each line carries its code and its site raises an error event under it, with
`ze show errors` as the fix:

| Code | Raised by (bus source) | What happened |
|------|------------------------|---------------|
| `doctor-internal-defect` | the plugin server (`plugin-server`): a config transaction payload it could not decode or an ack it could not emit, an engine subscription or streaming registration with no handler or prefix, a typed event payload engine code emitted that did not decode (once per event), a config diff it could not marshal, a tier process missing from the process manager | a state only a defect produces |
| `doctor-internal-defect` | the plugin package (`plugin-registry`): a plugin event or send type refused at startup, a reactor the coordinator could not attach; the event bus (`event-bus`): a typed event dropped because its payload is not the registered type (once per subscription and payload type, as `AsString` does) | the same, raised under `report.CodeInternalDefect`, the bus's copy of the code for packages `internal/core/diagnostic` depends on |
| `doctor-internal-defect` | the hub (`hub`, subject `builtin commands`): a linked command with no selector leaf, or two builtins that carry one wire method (`reportBuiltinDefect`) | the start ends. Every other failed start logs `doctor-start-refused` and raises no event, because its cause is one the operator can correct (`logStartupFailure`) |
| `doctor-internal-defect` | the managed client (`managed`, subject `hub client <name>`): a hub client built without access to the device's baseline, refused before it connects (`RunManagedClient`) | the device does not follow its hub until the defect is fixed |
| `doctor-plugin-request-refused` | `plugin-server`, subject the plugin: a command it dispatched failed, its `forward-cached` request named a malformed destination, a typed event it emitted carries a payload that does not decode as the registered type (the emit is refused and reaches nobody, whether its subscribers run in the daemon or forked), or its `report-issue` raises passed the rate or its share of active warnings. The config transaction coordinator also writes this code on the log line (it raises no event) for an acknowledgement it ignores: one a plugin sent twice, or sent for a transaction it takes no part in | the plugin did not get what it asked for; a plugin's own requests drive these events, so `refusePluginRequest` raises at most one per plugin in `rpc.ReportRaiseWindow`, reading the error ring as its ledger (`report.RaiseErrorFixOnce`); the log keeps a line for each refused emit, command and destination, and one per plugin in each report-issue rate window for each kind of `report-issue` refusal, whether or not that refusal raised the event |
| `doctor-plugin-answer-undelivered` | `plugin-server`: an answer, refusal or completion its caller never took, a plugin answer that ended before its terminator, or a plugin's answer to a command that ze could not read | the caller waits or goes on without it. For an answer ze could not read, the caller gets an error in its place, and the command may have taken effect |
| `doctor-plugin-group-signal-failed` | `plugin`, subject the plugin (`pluginGroup.signalLocked`): sending `SIGKILL` to a forked plugin's process group failed with an error other than `ESRCH` | the plugin or its child processes can keep running and hold host resources. Fix: `ze show log recent \| limit component plugin.relay` |
| `doctor-plugin-stderr-drain-unbounded` | `plugin`, subject the plugin (`closeParentStderrWrite`, `stderrRelayReader.extendDeadline`): closing the parent stderr write pipe or setting the post-reap idle read deadline failed | a child holding stderr open can delay stop or restart. `extendDeadline` warns once per reader. Fix: `ze show log recent \| limit component plugin.relay` |
| `doctor-managed-config-fetch-undelivered` | `managed-server`, subject the managed client (`ManagedServer.handleRequest`): sending a `config-fetch` answer over a live managed connection failed | the client misses its config until it retries or reconnects. The event names the client and error with no secret. Fix: `ze show fleet devices` |
| `doctor-managed-device-config-unreadable` | `managed-server`, subject the device (`deviceConfigUnreadable`), once for each device in ten minutes: the hub could not read the configuration it stores for that device while it answered a fleet command | `show fleet devices`, `show fleet device inventory`, `show fleet device health` and `show fleet health` are refused until the read succeeds, and so is any of the `show fleet device` commands that names that device |
| `doctor-fleet-facts-unreadable` | `fleet-ui`, subject the facts, such as `the last samples` (`partFailed`, registered in `internal/component/web/fleetui/register_doctor_codes.go`, so only a build with the fleet pages has it), once for each of the four kinds of device facts in ten minutes: a part of the fleet data source answered an error. A refusal of the account and a request the browser ended raise nothing | the fleet pages list every device and show these facts as missing until the read succeeds. Fix: the one the part's error names, or `ze show doctor` |
| `doctor-plugin-drain-incomplete` | `plugin-server`: a drain round with a failed or late plugin, or one a signal aborted | queued work was dropped |
| `doctor-config-reload-refused` | `plugin-server`, subject `config-reload`: pre-start in-process plugin verification (`VerifyPluginConfigMapTransition`, covering newly added roots before plugin start), a configuration transaction that did not commit, the plugins a new configuration needs that could not be resolved or did not start, a configuration refused once they started, or a configuration that declares other external plugins than the ones ze started with (`RefuseChangedDeclarations`) | the reload is refused and ze keeps the configuration it was running; raised while ze restored that configuration, the event says the restore did not complete |
| `doctor-plugin-schema-changed` | `plugin-server`, subject the plugin, raised as a warning: an external plugin started again while ze ran (a respawn, `request plugin restart`) declared other YANG modules (config, command or rpc modules) than the ones boot published for it (`refuseChangedSchema`) | the plugin is refused at Stage 1 and is not run; the published modules, the running configuration and every other plugin are unchanged. The fix is `restart ze`, and a later start with the published modules clears the warning |
| `doctor-plugin-schema-undeclared` | `plugin-server`, subject the plugin, raised as a warning by boot between the early Stage 1 and the full parse (`ReportUndeclaredSchema`): a declared external plugin gave ze no declaration, or, beside a config load refused for a name no schema defines, a declaration with no YANG module (`SchemalessRefusal`) | a config section only that plugin's schema defines is refused as an unknown keyword and the start ends, with the code on the log line beside the refusal; boot writes each such plugin to the last-stop record (`RecordUndeclaredSchemaStop`), and the local `plugin-fatal-stop` check reports it under this code until a clean start deletes the record; with no such section the daemon starts and `ze show doctor` reports the warning, which is never cleared, because the schema ze holds changes only at a restart. The fix is the conformance check of the plugin's run line |
| `doctor-plugin-schema-refused` | `plugin-server`, subject `external-plugin-schema`, raised as an error by boot when the join of the declared modules refuses one (`ReportRefusedSchema`) | the start ends with exit 1, so the event never reaches a later `ze show doctor`: the report bus is in the process that exits. The log line and the refusal on the terminal carry the join's operator error and its fix. Boot also writes the refusal to the last-stop record (`RecordRefusedSchemaStop`), and the local `plugin-fatal-stop` check reports it under this code until a clean start deletes the record |
| `doctor-build-registration-unheld` | `plugin-server`, subject `ze-build`, raised as an error by boot before the first pass when a module compiled into ze names a `ze:validate` function or a `ze:reference` source this ze does not hold (`ReportUnheldRegistration`, called by `refuseWronglyBuilt`) | the start ends with exit 1. The log line and the refusal on the terminal name the module, the extension, the name and the schema path, and say the build is wrong and the config is not at fault. Boot writes the refusal to the last-stop record (`RecordUnheldRegistrationStop`), and the local `plugin-fatal-stop` check reports it under this code until a clean start deletes the record. A command with no daemon (`validatorFromResolved`) logs the same names under this code and goes on |
| `doctor-command-handler-hung` | `plugin-server` (`command` source), subject the command name: an operator/external builtin command handler (`ctx.Process == nil`) ignored context cancellation past its execution deadline (`60s` default or its registered `HandlerTimeout` budget) plus a `100ms` grace window | `Dispatcher` returns a structured operator timeout error naming `operation-id` and `ze show system goroutines \| limit mode blocked`, records the handler in `Server.HungHandlers()` (16-slot leaf-locked ring), attaches `operation-id` to the report-bus event, and calls `flightrec.CaptureAuto("hung-command", ...)`. Cooperative caller cancellation does not raise this code. Fix: `ze show system goroutines \| limit mode blocked` |
| `doctor-daemon-stall-detected` | `internal/core/watchdog` (`watchdog` source), subject the firing probe (`scheduler`, `config-tx-lock`, or `command-handlers`): the always-on liveness watchdog (`2s` tick) observed scheduler wake-up drift (`> 5s`), `Server.txLock` held past `45s`, or active hung command handlers | subject to a `30s` cooldown, the watchdog captures bounded goroutine stacks (`256 KiB` cap) and calls `flightrec.CaptureAuto("watchdog-stall", ...)` into an 8-slot in-memory stall ring while leaving the daemon running. Fix: `ze show system watchdog` |
| `doctor-resolve-ptr-failed` | `command`, subject `ptr-resolve` (`ReverseLookup`, registered in `internal/component/resolve/cmd/register_doctor_codes.go`): the system DNS resolver returned an error during a `\| resolve` pipe lookup | the upstream command returns every row with an empty `-name` field. At most one warning and one report-bus event are sent per minute. Fix: `ze show system dns` |
| `doctor-web-editor-evict-discard-failed` | `web-editor`, subject `evict-discard` (`EditorManager.evictInactive`, registered in `internal/component/web/doctor_codes.go` and `register_cli_history_diagnostic.go`): `Discard` returned an error when it evicted an idle web editor session | the session slot is freed and saved drafts stay unchanged. At most one report-bus event is sent per minute with no config text or secrets. Fix: `ze show doctor` |
<!-- source: internal/component/plugin/process/process.go -- closeParentStderrWrite, extendDeadline, signalLocked -->
<!-- source: internal/component/managed/hub/managed_serve.go -- noteConfigFetchDeliveryFailure -->
<!-- source: internal/component/plugin/server/dispatch.go -- noteReplyDeliveryFailure -->
<!-- source: internal/component/plugin/server/request_runtime.go -- noteCollisionAbortFailure -->
<!-- source: internal/component/plugin/dispatch/doctor_codes.go -- CodeDoctorCommandHandlerHung -->
<!-- source: internal/component/plugin/server/register.go -- serverEventCodes -->
<!-- source: internal/component/plugin/dispatch/command_timeout.go -- HungHandlerRecord, HungHandlers -->
<!-- source: internal/core/watchdog/doctor_codes.go -- CodeDoctorDaemonStallDetected -->
<!-- source: internal/core/watchdog/watchdog.go -- Start, Stop, RegisterProbe, Status -->
<!-- source: internal/component/resolve/cmd/register_doctor_codes.go -- doctorDiagnosticCodes, init -->
<!-- source: internal/component/command/pipe_resolve.go -- CodeDoctorResolvePTRFailed, ReverseLookup -->
<!-- source: internal/component/web/doctor_codes.go -- codeDoctorWebEditorEvictDiscardFailed, doctorDiagnosticCodes -->
<!-- source: internal/component/web/register_cli_history_diagnostic.go -- init -->
<!-- source: internal/component/web/editor.go -- EditorManager.evictInactive -->

A refused reload is the one row whose fix is not always `ze show errors`. When
the refusal's error chain holds an operator error (`internal/core/opererr`),
the event carries that error's own fix: a plugin dependency this build does not
carry names the build that does. A plugin's verify or apply refusal reaches the
server as text over the plugin connection, so it carries no fix of its own, and
the event then names `ze show errors`. `ze config validate` is no fallback: it
takes a file path, reads only the file system, and never runs the live verify
callback of a running plugin, which is what refuses a reload. For the same
reason the transaction's line cannot tell a plugin's verify refusal from a
plugin that did not answer or an apply that rolled back, so it carries
`doctor-config-reload-refused`, never `config-plugin-verify`. A fatal plugin
whose startup the reload's tier or caller ended is left not running: the
startup phase records it through `RecordStop`, so its line carries
`doctor-plugin-stopped` and raises nothing more. Every event message passes
through `report.FitMessage`, which cuts it to the bus's message bound, because
the bus refuses a longer message and the event would be lost.
<!-- source: internal/component/plugin/server/server_events.go -- raiseReloadRefused, reloadRefusalFix, reloadRefusalMessage, configReloadSubject -->
<!-- source: internal/component/plugin/server/startup_autoload.go -- selectAutoLoad, startAutoLoaded, autoLoadRefusalProblem -->
<!-- source: internal/component/plugin/server/failure_policy.go -- stopDaemonOnStartupFailure -->
<!-- source: internal/core/report/report.go -- FitMessage -->
<!-- test: internal/component/plugin/server/reload_refused_events_test.go TestRefusedReloadRaisesEvent -->

The process manager raises one more error event of this kind, with a fix of
its own. `ProcessManager.Restart` stops the process it replaces and waits for
it to end for `Process.StopJoinBound`, that process's exit grace plus one
second: 2s for a forked plugin, whose process group `superviseExit` kills 1s
after the stop, and 1s for a plugin that runs in the daemon. The wait is
`Process.Wait`, which joins every goroutine of the process: the engine and the
event delivery loop of a plugin in the daemon, and the reaper, the stderr
relay, the exit supervisor and the delivery loop of a forked one. When it
expires, the replacement starts anyway, and `recordRestartOverlap` logs it at
WARN and raises `doctor-plugin-restart-overlap` (`plugin` source), with the
plugin as its subject.

The message says what was left, from the process's `Running` value. The engine
clears `Running` when it returns, and the reaper clears it once the forked
process is reaped. An unfinished engine or a forked process that had not exited
can hold the same resources as the replacement.
<!-- source: internal/component/plugin/process/doctor_records.go -- recordRestartOverlap, restartOverlapText -->

Otherwise only the delivery loop was left, or for a forked plugin the delivery
loop or stderr relay. The relay reads until every holder of the plugin's stderr
closes it. Nothing distinguishes those two forked-plugin cases, so the message
claims no shared resources for them.
<!-- source: internal/component/plugin/process/doctor_records.go -- restartOverlapText -->
<!-- source: internal/component/plugin/process/process.go -- Wait -->

During this restart, ze takes no further step to end what is left. A second
restart is no fix, because it replaces the new process. Terminal shutdown
retains the outgoing physical owner for its bounded join before providers stop.
<!-- source: internal/component/plugin/process/manager.go -- Restart -->
<!-- source: internal/component/plugin/process/manager_shutdown.go -- waitShutdownProcess -->

The fix is the ze command that shows what is left. For a plugin in the daemon,
`ze show system goroutines | limit mode full` shows the unfinished engine or delivery-loop
stacks. For a forked plugin, `ze show log recent | limit component plugin.relay` shows
what its processes still write to relayed stderr. Neither command names a PID.
A forked plugin's group ID is its reaped leader's PID. The kernel can already
have assigned that PID to another program.
<!-- source: internal/component/plugin/process/manager.go -- Restart, respawnJoinMargin -->
<!-- source: internal/component/plugin/process/process.go -- StopJoinBound, Wait -->
<!-- source: internal/component/plugin/process/doctor_records.go -- recordRestartOverlap, restartOverlapText -->
<!-- test: internal/component/plugin/process/restart_overlap_test.go TestRespawnRecordsAnExpiredJoin -->
<!-- test: internal/component/plugin/process/restart_overlap_test.go TestRestartOverlapTextNamesWhatWasUnfinished -->

A stop with no replacement raises its own event. At boot the plugin manager
starts each external plugin the config declares before the full parse, and
stops one that sent no declaration (`FailDeclared`), one the parsed config no
longer names (`DropDeclaredExcept`) and the held plugins of a phase that was
refused (`takeDeclared`). Each stop waits `Process.StopJoinBound` in
`Manager.stopHeldLocked`. When the wait expires, `process.RecordStopUnfinished`
logs it at WARN and raises `doctor-plugin-stop-unfinished` (`plugin` source),
with the plugin as its subject, and the manager then removes the process. The
message is built from the same fact (`Running`) and carries the same two
fixes. A forked process that had not exited was already sent the kill for its
process group, 1s after the stop, and its reaper goes on waiting for it; the
message says it may still be running. No replacement exists, so the message
claims no shared resources.
<!-- source: internal/component/plugin/manager/manager.go -- stopHeldLocked, FailDeclared, DropDeclaredExcept, takeDeclared -->
<!-- source: internal/component/plugin/process/doctor_records.go -- RecordStopUnfinished, stopUnfinishedText -->
<!-- source: internal/component/plugin/process/register.go -- processEventCodes -->
<!-- test: internal/component/plugin/process/stop_unfinished_test.go TestRecordStopUnfinishedRaisesTheEvent -->
<!-- test: internal/component/plugin/process/stop_unfinished_test.go TestStopUnfinishedTextNamesWhatWasUnfinished -->
<!-- test: internal/component/plugin/manager/declared_test.go TestFailDeclaredRaisesAStopThatOutlivedItsBound -->

The operator's goroutine dump (`request quit`) reports nothing wrong, so it
logs at `Info`.
<!-- source: internal/component/plugin/server/server_events.go -- raiseServerEvent, serverEventSource -->
<!-- source: internal/component/plugin/coordinator.go -- RegisterReactor -->
<!-- source: internal/core/events/typed.go -- raiseDrop, eventBusSource -->
<!-- source: internal/component/plugin/server/dispatch_report.go -- refusePluginRequest -->
<!-- source: internal/core/report/report.go -- RaiseErrorFixOnce, raiseErrorOnce -->
<!-- source: internal/component/plugin/server/dispatch.go -- refuseUndecodedPayload, decodeTypedPayload -->
<!-- source: internal/core/report/report.go -- CodeInternalDefect -->
<!-- test: internal/component/plugin/server/server_events_test.go TestNotProblemSitesRaiseEvents -->

A plugin raises through `sdk.Plugin.RaiseIssue`, which sends `report-issue`
to the daemon, never through `internal/core/report` directly: a forked
plugin's own bus is a copy in its process that this check never reads. The
daemon raises it under the plugin's configured name with the fix the plugin
gave, and refuses a code that is not a registered event code, so a plugin can
raise only a code this check declares (`docs/architecture/api/process-protocol.md`,
"Plugin problems").
<!-- source: internal/component/plugin/server/dispatch_report.go -- opReportIssue -->
<!-- source: pkg/plugin/sdk/report.go -- RaiseIssue, ClearIssue -->

`RaiseIssue` waits for the daemon's answer, and a plugin meets its problems on
goroutines that must not wait: the BFD express loop, a Hello sender, code that
holds a lock every received packet takes. So a plugin raises and clears through
one report queue, `internal/component/plugin/issuequeue`, which its SDK entry
starts over the SDK plugin and stops on exit, after its engines have stopped so
their final clears are sent. A raise or a clear only enqueues: a full queue
(256 reports) or a stopped one refuses it at once, and the problem's WARN line
carries `report=queued` or the `report-error`. One worker per plugin sends each
report, bounded to one second, and hands a report the daemon refused to the
caller's callback, which logs it at WARN under the problem's own code. The stop
drains what is queued under one deadline of three seconds in all, so a plugin
stopping against a daemon that does not answer stops in seconds, and each
report the drain had no time for still reaches its callback. A condition that
raises once per run (an LDP or IS-IS Hello that cannot be sent) keeps a
`RunRaises` record of the run, so a raise the daemon refused is raised again at
a later failure, at most once per the plugin's warn window. BFD, OSPF, IS-IS
and LDP report this way.

The sysctl plugin raises an error event for a kernel tunable that it cannot put back
(`doctor-sysctl-write-failed`), for two sources that want different values for one tunable
(`doctor-sysctl-default-conflict`), and for an event payload that it cannot read
(`doctor-internal-defect`, because only a plugin of Ze writes these payloads).
<!-- source: internal/component/sysctl/problems.go -- warnWriteFailed, warnDefaultConflict, warnUndecodedEvent -->
<!-- test: internal/component/sysctl/problems_test.go TestRefusedPutBackIsReported, TestDefaultConflictIsReported, TestUndecodedEventIsReported -->

The redistribute orchestrator raises an error event, `doctor-redistribute-no-table`, for a batch
with a route that states no routing table (table 0). It gives such a route to no destination, and
does the same with a withdrawal. The report takes the queue of the withdrawal reports.
<!-- source: internal/plugins/redistribute/table_diagnostic.go -- noTableMeta, reportNoTable -->
<!-- test: internal/plugins/redistribute/table_scope_test.go TestRedistributionMainTableIsOneTable -->

BFD raises `doctor-bfd-instance-loop` for the sessions whose sockets are bound to a device, the VRF
device of a named network instance or an interface in the default one: a warning while that device
does not exist or refuses their sockets, and an error event when the sockets on the old device
cannot be closed. It raises an error event when a BFD port stays open to other programs
(`doctor-bfd-port-shared`). LDP raises an error event when a session starts and the addresses of
this router cannot be listed (`doctor-ldp-addresses-unread`).
<!-- source: internal/component/bfd/problems.go -- reportWaitingLoop, reportFailedLook, raiseLoopEvent -->
<!-- source: internal/component/bfd/transport/udp_port_share.go -- warnPortShared -->
<!-- source: internal/plugins/ldp/problems.go -- reportAddressesUnread -->
<!-- test: internal/component/bfd/problems_test.go TestInstanceProblemCodesAreDeclared -->
<!-- test: internal/plugins/ldp/problems_test.go TestLDPUnreadAddressesAreReported -->

Static raises `doctor-static-bfd-untracked` as an active warning on the report
bus when BFD refuses to open a session for a static route next hop at apply time
(for example, an IPv6 peer while `bfd { bind-v6 false }` is set). The subject
uniquely identifies `(table, prefix, next-hop)`, the message names the network
instance, route prefix, next hop, and refusal reason, and the fix gives the
command that addresses it. The warning clears when the route is removed,
replaced, or a subsequent `EnsureSession` succeeds.
<!-- source: internal/plugins/static/inject.go -- setupBFDLocked, reportBFDRefusalLocked, clearBFDRefusalLocked -->
<!-- source: internal/plugins/static/register_doctor_codes.go -- doctorDiagnosticCodes -->
<!-- test: internal/plugins/static/instance_bfd_test.go TestRefusedBFDSessionIsReported -->

The interface component and its backends raise error events for an IPv6 default route that
they cannot write (`doctor-iface-default-route`), for a step of an undo that failed before the
previous config was applied (`doctor-iface-undo-step`), for a read of the kernel's interface
state that failed (`doctor-iface-netlink-read`), and for a VPP process that they cannot identify
(`doctor-vpp-process-unidentified`). A `sysctl-profile` that does not exist is a warning until
the config is corrected (`doctor-iface-sysctl-profile`).
<!-- source: internal/component/iface/doctor_report.go -- reportDefaultRouteFailed, reportUndoStepFailed, reportUnknownProfiles -->
<!-- source: internal/plugins/iface/netlink/monitor_report_linux.go -- raiseNetlinkRead -->
<!-- source: internal/plugins/iface/vpp/monitor.go -- reportUnidentified -->
<!-- test: internal/component/iface/doctor_report_test.go TestRefusedRouterRouteIsReported, TestUnknownSysctlProfileIsReportedUntilCorrected, TestFailedStepOfAnUndoIsReported -->
<!-- test: internal/plugins/iface/netlink/netlink_read_linux_test.go TestEndedAddressWatchIsReported, TestUnreadInstanceOfAddressIsReported -->
<!-- test: internal/plugins/iface/vpp/restored_test.go TestUnidentifiedProcessIsReported -->
<!-- source: internal/component/plugin/issuequeue/queue.go -- Queue, Start, Stop, Outcome -->
<!-- source: internal/component/plugin/issuequeue/raises.go -- RunRaises -->
<!-- test: internal/component/plugin/issuequeue/queue_test.go TestQueueStopBoundsTheDrainAgainstAHungDaemon -->
<!-- source: internal/core/diagnostic/event_codes.go -- EventCode, RegisterEventCode, EventCodes, describedCode -->
<!-- source: internal/core/diagnostic/doctor_registry.go -- DoctorCheck, listedDoctorCheckReg -->
<!-- source: internal/component/doctor/checks_recent_events.go -- recentEventsCheck, checkRecentEvents, groupRecentEvents, recentEventsDiagnostic -->
<!-- source: internal/component/doctor/register.go -- init -->
<!-- source: internal/core/report/report.go -- Errors, Warnings -->
<!-- test: internal/component/doctor/checks_recent_events_test.go TestDoctorRecentEventsRowsFromReportRing -->
<!-- test: internal/component/doctor/checks_recent_events_test.go TestDoctorRecentEventsCodeWithoutMetadata -->
<!-- test: internal/component/doctor/checks_recent_events_test.go TestEventCodeRegistrationDeclared -->
<!-- test: internal/component/doctor/checks_recent_events_test.go TestRecentEventsRendersRaiseFix -->

## Plugin state a runtime check reads

A runtime check is handed the platform and the configuration doctor read, and
`DoctorCheckContext` is shared core, so it carries no handle on the plugin
server. The server publishes
itself instead, in the core-leaf registry shape of `internal/core/ipsecinventory`:
`StartWithContext` publishes and `Stop` withdraws, and a check calls
`server.PluginDoctorSnapshot` for value types. Each configured plugin appears
whether or not a process runs for it, with whether it is running, the stage it
reached, whether the respawn limit disabled it, and the cause recorded for a
failed startup. With no server in the process the answer is
`ErrDoctorSnapshotNotPublished`, and before plugin startup begins
`ErrDoctorSnapshotNotStarted`: never an empty list that reads as every plugin
being fine. A configuration that runs no plugin makes no process manager, so once
its startup is complete the answer is a snapshot with no plugin in it. A startup
that failed before the first plugin answers that failure.
<!-- source: internal/component/plugin/server/doctor_snapshot.go -- PluginDoctorSnapshot, DoctorSnapshot, PluginDoctorState, publishDoctorSnapshot -->

Why ze last stopped itself survives the stop in the `meta/plugin/last-stop`
key (`docs/architecture/zefs-format.md`). `stopDaemonForPlugin` writes a
`fatal-policy` entry before it stops ze. `RecordStopCleanupLate` writes
`stop-cleanup-late` for an owner whose stop-time cleanup ran late.
<!-- source: internal/component/plugin/server/last_stop.go -- RecordLastStop, RecordStopCleanupLate -->

`RecordStartRefused` writes `start-refused` for a start that ended before Ze
served anything, with the stage and the refusal. It writes nothing when the run
already recorded the cause, so a more exact reason is recorded first. With no
store there is no record, and the log line is the only report.
<!-- source: internal/component/plugin/server/last_stop.go -- RecordStartRefused, namesCauseOf -->

At final startup publication, a startup error writes `boot-refused` only if the
server lifetime is still live and the server has recorded no stop. A stop
already recorded during startup remains the cause, so one fault gives one
entry. If Stop was admitted or parent cancellation was observed before final
publication, completion skips last-stop settlement. Completion preserves an
earlier live refusal, or records the terminal error if no earlier refusal exists.
Stop or parent cancellation after final publication does not change the
historical startup result.
<!-- source: internal/component/plugin/server/last_stop.go -- settleLastStop -->
<!-- source: internal/component/plugin/server/startup.go -- finishStartupCompletion, recordStartupFailure, startupCompletionStoppedLocked -->

Each entry carries the reason, the plugin, a detail and the time. The record
names the run that wrote it (`Run`, the start time of the ze process). It keeps
that run's first 16 entries and counts the rest. A later run's first entry
replaces the previous run's record. A start that completes cleanly deletes the
record, unless that same run recorded a stop.
<!-- source: internal/component/plugin/server/last_stop.go -- LastStop, lastStopRun, recordLastStopIn, RecordLastStop, RecordStopCleanupLate, ReadLastStop, ReadLastStopFrom, settleLastStop -->

The daemon reads the record with `ReadLastStop`. The local checks' process
registers no statestore, so those checks use `ReadLastStopFrom` with the store
they are handed.
<!-- source: internal/component/plugin/server/last_stop.go -- ReadLastStop, ReadLastStopFrom -->

A terminal stop that cannot resolve plugin dependency order retains its first
failure on the process manager and raises `doctor-plugin-shutdown-order` as an
error event. This covers a missing resolver and a selected dependency cycle.
The server persists that same failure as `shutdown-order-failed` before its
store closes. Local doctor reports the reason after the stop, with the command
that reads its cause. A valid order, including an empty resolved graph, creates
no such record. This finding does not claim cleanup ran late or left installed
state behind.
<!-- source: internal/component/plugin/process/manager_shutdown.go -- RecordShutdownOrderFailure, ShutdownOrderFailure -->
<!-- source: internal/component/plugin/server/server.go -- cleanup -->
<!-- source: internal/component/plugin/doctor/check_lifecycle_local.go -- shutdownOrderRow -->

### Plugin lifecycle checks

The process manager finds each plugin and its records by its single plugin
name.
<!-- source: internal/component/plugin/process/stopped.go -- recordStoppedLocked, raiseStoppedWarningLocked -->

Every path that leaves a configured plugin not running records it with the
process manager (`ProcessManager.RecordStop`): its failure policy
(`ignore`, or none declared) after an exit, the respawn limit, a failed
restart, and a startup handshake that did not reach running. The record holds
the cause, the policy applied, the exit status (an internal plugin's runner
code, a fork's reaped state, or, when no exit was recorded within
`exitStatusWaitMax` of the connection closing, that the process had not
ended, a value of its own that no message calls an exit) and the detail, and
it raises `doctor-plugin-stopped` on the bus, so the `plugins` health row reads
down on every one of those paths. The detail is an error's text of any
length, so the bus message is fitted to the bus bound (`report.FitMessage`)
rather than refused; the doctor row prints it whole. A generation that reaches running clears it
(`superviseProcess`, through `ClearStoppedForRunning`), unless it no longer
holds the plugin's slot or the respawn limit has disabled the plugin: the
record is then a newer one, and the manager judges and clears under one lock
so a supervisor that starts late cannot erase it. Taking the process out of its slot clears it too
(`ProcessManager.Remove`), after which a failed handshake records the plugin down
again. A reload's removal (`stopCollectedProcesses`) takes the process out of
its slot the same way, so a plugin a reload removed while it ran is not
reported down. Once a reload is accepted, `finishRemovalScope` calls
`ProcessManager.Unconfigure` for each final removal (and
`rollbackStartupProcess` drops any process stopped below `StageRunning` during
a rolled-back reload start), so the removed plugin leaves `ConfiguredNames`:
neither `plugin-stopped`, `request plugin restart`, nor its completion offers
or accepts a plugin the configuration no longer runs. While a reload is still
in flight (or after a rejected reload recovers its removals), the plugin remains
configured until the scope settles. A plugin that was already down when a
reload removes its config roots or displaces its FIB selection is recorded on
the reload acceptance scope and dropped by `ProcessManager.Unconfigure`
when the reload is accepted, clearing its configured entry, stop record,
`doctor-plugin-stopped` row, and any owed per-peer OPEN-policy record and kept
capability declarations (`clearOpenPolicyOwed`); a rejected reload preserves
all of them. While a stopped configured plugin holds kept per-peer OPEN-policy
declarations (`openPolicyOwedRecord`, surfaced as `PluginDoctorState.OpenPolicyOwed`),
`pluginStoppedRow` appends a sentence stating that peers configured with this
plugin's OPEN policy are refused until it runs again, while keeping
`ze request plugin restart <name>` alone as `Fix`. A candidate
plugin that a refused reload auto-loaded and whose startup failed at any stage
(below `StageRunning` or during generation readiness) is unconfigured
immediately without recording a stop, so neither `ConfiguredNames` nor
`doctor-plugin-stopped` retains it. `StartMore` replaces
the config of a plugin added back, so the configured set holds each plugin once.
External `bus > endpoint` declarations (and their schemas) are read at boot and
changes to them still require a restart (`RefuseChangedDeclarations`).
Compiled-in `bus > endpoint` declarations reload: `judgeReloadWriters` starts
and stops compiled-in `ProgramsFIB` endpoints as the candidate selection
changes, while leaving non-`ProgramsFIB` compiled-in endpoints untouched. While a process a restart stopped still
owes its runtime cleanup (`lateCleanupRecord`), every restart and every startup
phase naming the plugin is refused, and both the `doctor-plugin-stopped`
report-bus warning (`ze show warnings`, daemon log) and `ze show doctor`'s
`plugin-stopped` row say so from one shared declaration
(`process.StoppedMessage` / `process.StoppedFix`, reading
`PluginStop.CleanupOwed`): that cleanup had not
finished within the restart's bound, either because it waits for a call the
stopped process made into ze or because it is still running. Both keep
`ze request plugin restart <name>` alone as `Fix`, to be run again once that
cleanup has finished. Both name the last
resort as what it is: a restart of the ze daemon, which ends every call a
plugin made into it, worded for this process by `privilege.RestartRemedy`:
`sudo systemctl restart ze` only when ze runs under ze.service; otherwise
`ze signal stop`, then a start the way ze was started (`ze start`, or
`ze start <config-file>`), prefixed, when membership cannot be read, by a
sentence saying Ze could not tell. `ze signal restart` is never offered: it
writes the graceful-restart marker and exits without starting a new process,
so ze comes back only under a supervisor. Once every owed process finishes its
cleanup (`cleanupProcess` / `cleanupOwed`), `ClearCleanupOwed`
refreshes the bus warning to drop the cleanup-owed notice while keeping the
warning active until the plugin runs again.
`Remove` and `RecordCrash` also clear the ordinary warnings the plugin
raised through `report-issue` (`report.ClearSource` of its name), because only
the plugin could clear them. A warning reserved by a retained daemon resource
remains owned by that original resource until its recovery is confirmed.
<!-- source: internal/component/plugin/process/stopped.go -- RecordStop, ClearStop, ClearStoppedForRunning, SetCleanupOwed, ClearCleanupOwed, StoppedMessage, StoppedFix, DaemonRestartLastResort, RestartCommand, ExitStatus -->
<!-- source: internal/component/plugin/process/manager.go -- Remove, StartMore, ConfiguredNames, Unconfigure -->
<!-- source: internal/component/plugin/server/failure_policy.go -- superviseProcess, applyFailurePolicy -->
<!-- source: internal/component/plugin/server/startup_autoload.go -- collectProcessesForRemovedConfigPaths, stopCollectedProcesses -->
<!-- source: internal/component/plugin/server/startup_removal.go -- finishRemovalScope, rollbackStartupProcess -->
<!-- source: internal/component/plugin/server/reload_dataplane_writer.go -- judgeReloadWriters -->
<!-- source: internal/component/plugin/server/restart.go -- lateCleanupRecord, cleanupOwed, openPolicyOwedRecord, clearOpenPolicyOwed -->
<!-- source: internal/component/plugin/server/doctor_snapshot.go -- PluginDoctorState -->
<!-- source: internal/component/plugin/server/doctor_snapshot_plugin.go -- pluginStateOf -->
<!-- source: internal/component/plugin/doctor/checks_runtime.go -- pluginStoppedRow -->

| Check | Phase | Code | Reports | Fix |
|-------|-------|------|---------|-----|
| `plugin-stopped` | runtime | `doctor-plugin-stopped` (error) | each configured plugin recorded down, with the cause, policy, exit status and time, plus whether peers configured with its OPEN policy are refused until it runs again | `ze request plugin restart <name>`; while a stopped process of it owes its cleanup, the same command once that cleanup has finished, with a restart of the ze daemon named in the row as the last resort |
| `recent-events` | runtime | `doctor-plugin-crashed` (event) | each unasked exit, with its exit status (or, for a plugin that closed its connection and whose process had not ended within the wait, that it had not ended) and the policy ze applied. When ze closed the connection, because the plugin did not read a message in time, the event starts with that | `ze show errors` |
| `plugin-fatal-stop` | pre-config | `doctor-plugin-fatal-stop` (error) | each `fatal-policy` or `boot-refused` entry of the last-stop record, with plugin, detail and time | the plugin's log lines before that time, then its config change; for an entry that names no plugin (a boot refusal other than a missing dependency), ze's log before that time, with no grep |
| `plugin-fatal-stop` | pre-config | `doctor-start-refused` (error) | each `start-refused` entry of the last-stop record: the time, the stage the start reached and the refusal | the fix the refusal named, else ze's log up to that time |
| `plugin-fatal-stop` | pre-config | `doctor-plugin-schema-refused` (error) | each `schema-refused` entry of the last-stop record: the start ended because ze refused the YANG module an external plugin declared, with the time and the refusal's own text | the command the refusal named (the conformance check of the plugin's run line); ze's log before that time when it named none |
| `plugin-fatal-stop` | pre-config | `doctor-build-registration-unheld` (error) | each `build-registration-unheld` entry of the last-stop record: the start ended because a module compiled into ze names a registration this ze does not hold, with the time and the refusal's own text | the fix the refusal named (rebuild ze with the registering package); ze's log before that time when it named none |
| `plugin-fatal-stop` | pre-config | `doctor-plugin-schema-undeclared` (error) | each `schema-undeclared` entry of the last-stop record: the start ended on a configuration name no schema defines while ze held no config schema of that declared external plugin | the command the refusal named (the conformance check of the plugin's run line) |
| `plugin-fatal-stop` | pre-config | `doctor-plugin-shutdown-order` (warning) | each `shutdown-order-failed` entry: dependency ordering failed, so providers can have stopped before consumers completed | `journalctl -u ze` |
| `plugin-fatal-stop` | pre-config | `doctor-plugin-stop-cleanup-late` (warning) | each `stop-cleanup-late` entry of the last-stop record: the stop went on before that plugin finished its cleanup, so state it installs may remain | `journalctl -u ze --until <time> \| grep <plugin>` |
| `plugin-autoload` | post-config | `doctor-plugin-autoload-unresolved` (error) | the config's auto-load set that `registry.ResolveDependencies` refuses, with the boot refusal's text | the fix the refusal names |
| `plugin-setup` | pre-config | `doctor-plugin-setup-failed` (error for hard, warning for soft) | each `registry.SetupResults` failure, with the recorded reason | the remedy after the reason's last `; `, else `ze show plugin list` |
| `plugin-dataplane-writer` | post-config | `doctor-plugin-no-dataplane-writer` (error) | the plugins the config runs (its auto-load set, less any name a plugin block declares, its compiled-in plugin blocks, and the producers that own the block of a held need; a foreign `external { run }` program is none of them) hold a `NeedsDataPlane` producer, no `ProgramsFIB` plugin is selected or configured, and `registry.JudgeDataPlaneWriter` refuses the data plane the config selects, or `ConfigDataPlane` could not read it: the boot and reload refusal of `appendDataPlaneWriterWithReason` / `judgeReloadWriters`, in its words | the fix the refusal names |
| `fib-dummy-holds-routes` | post-config | `doctor-fib-dummy-holds-routes` (warning when any `NeedsDataPlane` producer is selected, naming each; info otherwise; silent without `fib dummy`) | `fib dummy` holds selected system RIB routes in memory and writes them to no forwarding table (named-table static routes, policy routing, IPsec tunnel-source guards, and interface addresses are outside the system RIB and untouched) | `delete fib dummy` |
| `recent-events` | runtime | `doctor-fib-dummy-invalid-change` (warning event, raised once for each reason via `RaiseIssue`) | `fib-dummy` received a `(system-rib, best-change)` entry carrying an invalid prefix or no route table, counted it in `invalid-changes`, and held it nowhere | `ze show fib dummy \| counters` |
| `plugin-removal-recovery` | runtime | `doctor-plugin-removal-unrecovered` (error) | each `pluginRemoval` whose restore after a refused reload failed (`recoveryErr`), with plugin and cause | `ze request reload`, which retries the restore first |
| `plugin-capability-restore` | runtime | `doctor-plugin-capabilities-not-restored` (error) | the latest failed `restoreCapabilities` after a refused reload, kept until a reload commits | `ze request reload` |
| `audit-record` | runtime | `doctor-audit-record-failed` (error) | the published audit log's last failed write (`audit.PublishedWriteFailure`): file, error, time, count, last surface, and how many refused logins of an older ze still wait in the changes file (`Unmoved`); cleared by a write that lands. A damaged refused-logins file that Ze replaced and kept under a second name raises an error event under the same code, and so does a directory that could not be synced after a write landed | `ls -ld <dir> && df -h <dir>`, then make it writable |

One command event goes through `recent-events`: a parent an ensure-exists chain
created and could not delete again (`doctor-command-ensure-rollback-failed`,
error, the subject the parent's command path, the fix the delete command with
the same selectors). The
`stop-cleanup-late` entries are written by `Server.stopTransaction` when the
config transaction does not unwind within its grace, and by `Server.cleanup`
for every engine `ProcessManager.LateCleanups` answers. Such an entry holds the
plugin's name and no network instance.
<!-- source: internal/component/plugin/doctor/check_dataplane_writer.go -- checkDataPlaneWriter, dataPlaneWriterRows -->
<!-- source: internal/plugins/fib/dummy/doctor.go -- checkFIBDummyHoldsRoutes, holdsRoutesDoctorCheck -->
<!-- source: internal/plugins/fib/dummy/register_doctor_codes.go -- holdsRoutesCodeMeta, invalidChangeCodeMeta -->
<!-- source: internal/component/plugin/doctor/check_reload_records.go -- removalUnrecoveredRows, capabilitiesNotRestoredRows -->
<!-- source: internal/component/plugin/server/doctor_reload_records.go -- PluginReloadRecords -->
<!-- source: internal/component/plugin/dispatch/command_events.go -- EnsureRollbackFailed -->
<!-- source: internal/component/plugin/server/stop_cleanup_late.go -- stopTransactionLate, recordLateEngines -->
<!-- source: internal/component/doctor/checks_audit.go -- checkAuditRecordFailed -->

`request plugin restart <name>` restarts a configured plugin, lifting a
respawn-limit disable because the operator asked for this restart. A running
plugin is stopped first through `RestartReenabled`, which joins the process it
replaces, and its failure policy is not applied because the stopped process no
longer holds the plugin's slot; the restart holds the config transaction lock, so one in flight
refuses it, and an unknown name is refused. Every wait the restart makes under
that lock has a bound, the replacement's handshake included, and a wait that
runs out answers as a failed restart (`process-protocol.md`, the restart
bounds).

The command joins any deferred peer reconstruction and runtime
restoration when it releases that lock. It checks the exact replacement's
completed restoration, current slot and admission. A doctor record from an
older process cannot make a healthy replacement fail the command.

Tab after the command offers every
configured plugin, saying which run (`completePluginRestart`, served through
`system command complete args`; `docs/architecture/cli/command-completion.md`).
<!-- source: internal/component/plugin/server/register_plugin_restart.go -- handlePluginRestart, pluginRestartRefusal, completePluginRestart -->
<!-- source: internal/component/plugin/doctor/check_lifecycle_local.go -- checkPluginFatalStop, cleanupLateRow -->
<!-- source: internal/component/plugin/doctor/register_lifecycle.go -- init -->
<!-- test: internal/component/plugin/doctor/checks_runtime_test.go TestPluginStoppedEveryDownPath -->
<!-- test: internal/component/plugin/doctor/check_setup_test.go TestPluginSetupFailedReportsRecordedOutcome -->

### External plugin and managed fleet checks

Two checks judge the `plugin external` blocks the daemon cannot start, and nine
runtime checks read what the managed config server recorded. The name check runs on the
parsed tree, before `ReadConfig`, because the commit now refuses a name of the
wrong form and the load would hide the block; a run that hands it no tree gets
a row saying the names were not checked, never the empty answer. The
in-process check reads `Registration.RunsInProcessOnly` of the registration
each external block resolves to. A start of the same block ends in the daemon
log: the plugin refuses to run as a process, and Ze relays the reason and the
same fix (`docs/architecture/cli/plugin-modes.md`). The managed server publishes its record when
`Start` applies its initial listeners (`ApplyManagedListeners`), and `Stop`
withdraws it; all nine managed runtime checks read `ManagedRuntimeHealth`. With
no managed server running, `checkManagedListenerUnbound` still reports any
recorded `StartupFailure` (`doctor-managed-server-unavailable`), and all other
managed checks stay silent because no listener was asked for and no client was
served.
<!-- source: internal/component/plugin/doctor/register_external.go -- init -->
<!-- source: internal/component/plugin/doctor/check_external.go -- checkExternalPluginNames, checkExternalInProcess -->
<!-- source: internal/component/plugin/cli/main.go -- Run, inProcessOnlyError -->
<!-- test: test/plugin/doctor-plugin-external-unsupported.ci -- the doctor row, then the refusal in the daemon log -->
<!-- source: internal/component/plugin/doctor/check_managed_runtime.go -- checkManagedListenerUnbound, checkManagedClientRejected, checkManagedDeviceRecordUnwritable, checkManagedDeviceRecordUnreadable, checkManagedCertificateRefused, checkManagedHandshakeSaturated, checkManagedHistoryCheckpoint, checkManagedHistoryCapacity, checkManagedHistoryCorrupt -->
<!-- source: internal/component/managed/hub/managed_doctor.go -- ManagedRuntimeHealth, managedDoctorState, authRefused -->

| Check | Phase | Code | Reports | Fix |
|-------|-------|------|---------|-----|
| `plugin-external-name` | parsed-config | `doctor-plugin-connect-back-refused` (error) | each external block whose name is not of the plugin name form | rename the block, then `ze config validate` |
| `plugin-external-in-process` | post-config | `doctor-plugin-external-unsupported` (error) | each external block that runs a plugin declared in-process only | the `internal` block that runs it |
| `managed-listener-unbound` | runtime | `doctor-managed-listener-unbound` (error) | each managed address whose socket or certificate could not be prepared | release the occupied port, repair or remove the named certificate reference, or restore the issuing authority, as the row specifies |
| `managed-listener-unbound` | runtime | `doctor-managed-server-unavailable` (error) | the reason the hub could not construct the managed server or read its device registry at startup | follow the reported startup repair and restart the hub |
| `managed-client-rejected` | runtime | `doctor-managed-client-rejected` (warning) | each client whose last exchange was a refusal: a second session under a connected name, a config it refused to apply, a token that is not its secret, a name the hub has no client entry for, or a remote address whose connection ended before naming a client without a certificate-rejection TLS alert (including non-certificate fatal TLS alerts, TLS version/cipher mismatches, closed connections, and non-TLS bytes; up to 16 addresses kept for one hour, plus a forgotten-count row) | the cause's own fix |
| `managed-device-record-unwritable` | runtime | `doctor-managed-device-record-unwritable` (error) | each device whose latest history write failed, or a key for an unknown device that the hub could not remove, with its underlying store error | run `ze show data check`, correct the store error and reconnect the device to retry. For an unknown device, use `ze data rm <key>` |
| `managed-device-record-unreadable` | runtime | `doctor-managed-device-record-unreadable` (error) | each stored device record the hub could not read or decode, with the key and the cause | reconnect the device to replace its record, or use `ze data rm meta/fleet/device/<name>/record` to delete its history |
| `managed-certificate-refused` | runtime | `doctor-managed-certificate-refused` (warning) | each remote address whose TLS handshake ended with one of the six RFC 8446 / IANA certificate-rejection alerts (`bad_certificate`, `unsupported_certificate`, `certificate_revoked`, `certificate_expired`, `certificate_unknown`, `unknown_ca`), naming the address, count, first/last times, alert, presented certificate, and devices last seen from that address (up to 16 addresses kept for one hour, cleared on authentication, plus a forgotten-count row) | run `ze doctor` on the device at that address, or have the hub present a certificate its devices verify (`bus hub server <block> certificate`); `show fleet devices` lists every device not connected |
| `managed-handshake-saturated` | runtime | `doctor-managed-handshake-saturated` (warning) | that all 32 unauthenticated handshake slots on the managed listener were occupied at once, naming the last time, count, and remote addresses holding slots | check firewall rules and the listed addresses for stalled or abusive connections, and run `ze show fleet devices` |
| `managed-history-checkpoint` | runtime | `doctor-managed-history-checkpoint-failed` (error) | a failed hub metric history checkpoint or deletion flush, with the failure time, error detail, and age since the last successful checkpoint; dirty samples stay in memory for retry while committed shards remain readable | run `ze show data check` and `ze show fleet sample storage`, then repair the store before the next checkpoint |
| `managed-history-capacity` | runtime | `doctor-managed-history-capacity-pressure` (warning) | that hub metric history reached its per-device or hub-wide byte budget and shortened effective retention oldest-first while retaining recent samples and latest observations | raise `bus hub history device-budget-bytes` or `hub-budget-bytes`, or lower `retention-days`, and inspect with `ze show fleet sample storage` |
| `managed-history-corrupt` | runtime | `doctor-managed-history-corrupt` (warning) | each persisted fleet metric history latest record or compressed shard that failed size, version, or integrity validation on startup load while healthy shards remained readable | inspect with `ze show fleet sample storage`; the next valid sample report replaces the damaged record |
| `managed-alarm-write` | runtime | `doctor-managed-alarm-write-failed` (error) | a failed hub fleet alarm shard persistence attempt while dirty shards remain queued for retry and durability is degraded; live alarms remain derived in memory | run `ze show data check` and `ze show fleet alarm`, then repair the daemon state store before the next alarm flush |
| `managed-alarm-corrupt` | runtime | `doctor-managed-alarm-corrupt` (warning) | persisted fleet alarm shards that failed byte-bound, version, or schema validation on startup load and were skipped while healthy shards remained readable | inspect `ze show fleet alarm` and `ze show warnings`; the next alarm state transition replaces the damaged shard |
| `managed-chain-drift` | runtime | `doctor-managed-chain-drift` (warning) | each managed client whose SHA-1 configuration hash chain failed to converge after diff resync and full replay, naming the client, UTC failure time, client and expected chain hashes, and bounded failure reason | run `ze show fleet \| status` on the client and `ze show fleet alarm` on the hub, resolve the reported cause, then let the client resync or reconnect |
| `managed-chain-unreadable` | runtime | `doctor-managed-chain-unreadable` (warning) | each hub-side persisted client chain key (`meta/managed/client/<name>/chain`) that failed read, strict JSON decode, or write; never treated as absent and healed on the next confirmed full replay | run `ze show data check`, then let the client complete a full configuration replay to rewrite the key |
| `managed-task-write` | runtime | `doctor-managed-task-write-failed` (error) | a failed hub fleet task persistence write while affected records remain in memory marked not saved | run `ze show data check` and repair the daemon state store under `meta/fleet/task/` |
| `managed-task-corrupt` | runtime | `doctor-managed-task-corrupt` (warning) | persisted hub fleet task headers, target pages, answers, or number mark keys that failed read, size, or strict JSON decode on startup load; when the mark cannot be read or is missing beside existing tasks, new tasks use random identifiers while healthy records remain readable | run `ze show data check` to inspect damaged keys under `meta/fleet/task/` |
<!-- source: internal/component/plugin/doctor/check_managed_runtime.go -- checkManagedAlarmWrite, checkManagedAlarmCorrupt, checkManagedChainDrift, checkManagedChainUnreadable, checkManagedTaskWrite, checkManagedTaskCorrupt -->
<!-- source: internal/component/plugin/doctor/register_external.go -- init, registerOrPanic -->
<!-- source: internal/component/managed/hub/doctor_codes.go -- CodeDoctorManagedChainDrift, CodeDoctorManagedChainUnreadable, CodeDoctorManagedTaskWriteFailed, CodeDoctorManagedTaskCorrupt -->

The managed client has eight checks of its own, and its hub one more, all
registered by `internal/component/managed`. Six are post-config checks, so
they report with the daemon running or stopped; two (`hub-session` and
`managed-client-chain-drift`) run in the runtime phase and read the running
daemon's hub client state. `relay-profile` runs in the parsed-config phase,
because the strict load that comes before the post-config checks refuses the
leaf it reports. That load reports the same leaf under `doctor-config-parse`.
`hub-unreachable`, `hub-client-missing` and `relay-profile` read the
configuration tree.
`managed-diverged` and `managed-chain` read the store only: the managed flag,
the active configuration hash, the baseline, and the persisted SHA-1 chain state
(`meta/managed/chain-state`). `managed-client-diverged` runs on a hub and reads
the copies the hub keeps of what holding clients run, and the serving blocks of
the tree. A client that holds is seen from its hub in that row once the hub
keeps its copy; a hold with no copy (a configuration over the bound, a copy that
failed, a client built before the copy existed) stays a config it refused to
apply, in the `managed-client-rejected` row above.
<!-- source: internal/component/managed/register.go -- init -->
<!-- source: internal/component/managed/doctor.go -- hubDoctorCheck, hubClientDoctorCheck, managedDivergedDoctorCheck, hubDivergedDoctorCheck, hubSessionDoctorCheck, managedChainDoctorCheck, managedChainDriftDoctorCheck -->

| Check | Phase | Code | Reports | Fix |
|-------|-------|------|---------|-----|
| `hub-unreachable` | post-config | `doctor-hub-unreachable` (warning) | a configuration whose first hub `client` block names a hub that does not answer a TCP probe | start the hub at that address, or correct the `address` and `port` of the block on the hub |
| `hub-session` | runtime | `doctor-hub-certificate-unverified` (warning) | the running hub client refused the hub's certificate (unknown issuer, wrong host name, outside its validity dates, a certificate on the hub's chain that breaks a rule of RFC 5280, or another verification failure) or its configuration names a `pki ca` that `pki` does not define | the repair the RFC 5280 rule names, such as reissuing a CA certificate; otherwise chosen by cause and trust anchor (`ze init --managed --force --hub-ca <file>`, `pki ca <name>`, `bus hub server <block> certificate`, or renewing `pki certificate <name>`) |
| `hub-session` | runtime | `doctor-hub-handshake-failed` (warning) | the running hub client reached the hub's TCP port and the TLS handshake failed without a certificate verification error | `ze show doctor` on the hub at that address, or correct `host` and `port` |
| `hub-session` | runtime | `doctor-hub-auth-rejected` (warning) | the running hub client completed TLS and the hub refused its authentication | `ze show doctor` on the hub (`doctor-managed-client-rejected`), then correct the `client` entry on the hub or the device's secret |
| `hub-client-missing` | post-config | `doctor-hub-client-missing` (warning) | a managed client (`meta/instance/managed` is `true`) whose configuration has no hub `client` block, so it follows no hub | add the block on the hub, then `ze init --managed --force` |
| `managed-diverged` | post-config | `doctor-managed-diverged` (warning) | a managed client whose active configuration differs from its baseline (`meta/managed/base-version`), so it holds and applies nothing its hub sends; also a managed client whose store cannot answer one of the two values. Silent on a device that is not managed, on one with no baseline, and on one whose two hashes are equal | one line that names the hub commands over the device's name and the version it runs: `show fleet divergence | limit name <client>`, then `update fleet divergence name <client> adopt version <hash>` to keep it or `request fleet divergence name <client> revert version <hash> hub-version <hub-version>` to discard it, the hub hash being the one the hub's show answers. For a configuration larger than the 1 MiB copy a hub takes, the two manual routes instead: give the hub the device's configuration, or discard it on the device (`docs/guide/fleet-config.md`, "When a Client Holds"). `ze show data check` when the store cannot answer |
| `managed-client-diverged` | post-config | `doctor-managed-client-diverged` (warning) | on a hub, each copy it keeps of the configuration a holding client runs (`meta/config/client-<name>.conf/held`), with the client, the copy's version, the version the hub serves it and when the copy was edited and received; a copy whose client no `plugin hub server` block declares is reported orphaned, because that client cannot connect. Also a copy, or the list of copies, the store cannot answer. Read from the store and the serving blocks, so it reports with the hub running or stopped, and after a hub restart | the three hub commands over the client and the copy's version, the revert also over the version the hub serves it. For an orphaned copy: declare the client again in a server block, or remove the copy with the hub stopped: `ze data rm meta/config/client-<name>.conf/held`. `ze show data check` when the store cannot answer |
| `managed-chain` | post-config | `doctor-managed-chain-unreadable` (warning) | a managed client (`meta/instance/managed` is `true`) whose persisted SHA-1 configuration hash chain key (`meta/managed/chain-state`) fails read or strict JSON decode; silent on standalone devices and when the key is absent or valid | `ze show data check`; the next successful full configuration replay overwrites and heals the key |
| `managed-client-chain-drift` | runtime | `doctor-managed-chain-drift` (warning) | a running managed client whose SHA-1 configuration hash chain did not converge with its hub after diff resync and full replay; deduplicated with the transient report-bus warning of the same code | `ze show fleet \| status` |
| `managed-audit-receipts` | post-config | `doctor-managed-audit-receipt-gap` (warning) | a device whose store of offline mode-change receipts (`meta/managed/audit-receipts`) passed 1,024 entries and lost the oldest, or cannot be read | `ze show fleet`, or `ze show data check` when the store cannot be read |
| `relay-profile` | parsed-config | `doctor-managed-relay-profile-invalid` (error) | a hub `client` block whose `relay-profile` is empty, is a name Ze reserves, has more than 256 bytes or a character that does not print, or names no authorization profile, built in or defined. The hub can run no command on the device. A start with such a leaf keeps the block and its hub connection, logs an error under this code, and the running daemon also reports the kept leaf under `doctor-service-not-started` | `set bus hub client <name> relay-profile read-only, then commit`. On a managed device, and in the log of its start: `on the hub: ze config edit client-<name>.conf, then set bus hub client <name> relay-profile read-only, then commit`. The file is named after the first `client` block, the one the device connects with |
<!-- source: internal/component/managed/relay_profile.go -- checkRelayProfile, validateRelayProfiles, ReportRelayProfile -->
<!-- test: internal/component/managed/relay_profile_test.go TestRelayProfileValidation -->
<!-- source: internal/component/managed/doctor.go -- checkHubReachable, checkHubClientDeclared, checkManagedDiverged, diagnoseManagedUncompared, managedDivergedFix, managedDivergedManualFix, checkHubClientsDiverged, diagnoseHeldClient, diagnoseHeldOrphan, checkManagedChain, checkManagedChainDrift, diagnoseManagedChainDrift -->
<!-- source: internal/component/managed/hub/managed_held.go -- HeldClients, ReadHeldRecord, HeldRecordKey -->
<!-- test: internal/component/managed/doctor_test.go TestDivergedFixNamesHubCommands -->
<!-- test: internal/component/managed/doctor_test.go TestHubDivergedCheckDeclared -->
<!-- test: internal/component/managed/doctor_test.go TestHubDivergedCheckOrphan -->
<!-- source: internal/component/managed/baseline.go -- ManagedFlag, ActiveVersion, BaselineVersion, Diverged -->
<!-- test: internal/component/managed/doctor_test.go TestDivergedDoctorCheck -->
<!-- test: internal/component/managed/doctor_test.go TestDivergedDoctorSilentWhenUnmanaged -->

Periodic fleet report failures on a managed client (collection error, oversized
payload, hub refusal, or reply timeout on `inventory-report` or `health-report`)
raise a warning under `doctor-managed-report-failed`
(`CodeDoctorManagedReportFailed`) on the report bus (`recent-events`) with the
device name, report kind, cause, and fix
(`ze show doctor; verify hub connectivity and hub version`). Configuration
synchronization and heartbeats continue unaffected, and the warning clears on
the next accepted report of that kind (an older hub answering `unknown method:`
disables that report kind for the session without raising a warning).
<!-- source: internal/component/managed/register_doctor_codes.go -- CodeDoctorManagedReportFailed -->
<!-- source: internal/component/managed/report.go -- startSessionReporter, ProjectFleetHealth -->

A configuration from the hub that fails validation on a managed client raises
the warning `doctor-managed-config-refused` from `managed`, subject
`hub configuration`. The client applies nothing and keeps its active
configuration. The validation error can quote the configuration and its secrets,
so only the client's own log line carries it: the warning names the refused
version, and its fix is the command that shows that line
(`ze show log recent | limit level warn | limit component daemon.managed`). The
warning clears when a configuration from the hub next passes validation, when
the hub answers `current`, because the hub then holds the configuration
the client runs, or when the hub answers `no-config`, because the hub then
offers none.

A hub that answers `no-config` has no configuration for the client now. The
client raises the warning `doctor-managed-config-waiting` from `managed`,
subject `configuration from the hub`, and logs one line under the same code.
Both carry the reason and the text the hub sent, and the name of the label that
is not set when that is the cause. The fix is `ze show fleet assignment`, run
on the hub, because nothing is wrong on the client. A second answer with the
same reason and label raises and logs nothing. The warning clears when the hub
gives any other answer, and when the session ends.
<!-- source: internal/component/managed/client_wait.go -- answeredNoConfig, startConfigWait, endConfigWait -->
<!-- test: internal/component/managed/client_wait_test.go TestClientWaitWarningOnce, TestClientWaitClearsRefused -->
<!-- source: internal/component/managed/handler.go -- ValidateRawConfig, clearConfigRefused -->
<!-- source: internal/component/managed/client.go -- handleCurrentFetchResponse -->
<!-- source: internal/component/managed/register_doctor_codes.go -- managedEventCodes -->
<!-- test: internal/component/managed/handler_test.go TestConfigRefusedWarningRaisesAndClears, TestConfigRefusedWarningClearsOnCurrent -->

The managed server authenticates with per-client secrets and no shared
secret. `AuthenticateWithLookup` refuses an empty expected token, so a name
with no client entry is refused whatever token it sends; before that guard, an
unknown name that sent an empty token authenticated. The refusal is recorded
under the claimed name and never with the token. A name of the plugin name
form is shown unchanged. Any other name is escaped the way `strconv.Quote`
escapes it (control characters, non-printable and bidirectional runes,
invalid bytes, the quote mark and the backslash), without the outer quote
marks, and cut to 64 octets of escaped text with `...` after the cut. An empty
claim is shown as `""`. A
configured name is recorded beside the other refusals of that client; an
unknown name is chosen by whoever connects, so only the 16 most recent are
kept.
<!-- source: internal/component/plugin/ipc/tls.go -- AuthenticateWithLookup -->
<!-- test: internal/component/managed/hub/managed_auth_refused_test.go TestManagedUnknownNameEmptyTokenRefused -->

A refused plugin connect-back is an event, not a state: the acceptor logs it
at WARN and raises `doctor-plugin-connect-back-refused` on the report bus,
where `recent-events` renders it, naming the claimed name (or the remote
address when the request named none) and never the token.
<!-- source: internal/component/plugin/ipc/connect_back_refusal.go -- reportConnectBackRefused -->

### Plugin registration and delivery checks

Nine runtime checks read what a plugin was refused or never received after it
started. Each per-plugin record lives on the plugin's `process.Process`
(`DoctorRecord`, bounded at 16 entries per list, the rest counted), so a
respawn or restart starts clean; `PluginDoctorState.Records` carries the copy.
Each string a record keeps that the plugin chose is bounded at the recorder
(`boundDoctorText`): a declared command or alias and a subscribed namespace at
128 octets, the bound of a declared doctor check name, and a refusal reason,
a parse detail and every kept error at 1024, the bound the managed config
server keeps of a client's error. A longer one is cut at a UTF-8 rune
boundary and ends `...(cut)`, so a row never presents a cut name as whole.
What has no process to live on is on the server: the recovered engine handler
panics, the enricher failures per plugin name (cleared with the plugin's
process cleanup and again when its next process registers its enrichers, and
recorded only from a call through the connection the plugin's enrichers are
registered on, so a late failure of a replaced or ended process is never
kept, whether or not its replacement declares enrichers) and the
daemon's last committed transaction. The server
lists are bounded at 16 too. Each bounded list carries its count of the rest
into the snapshot (`EnrichersDropped`, and the `...Dropped` fields of
`DoctorRecord`), and its check adds one row naming that count. Each entry
past the bound was only logged by the plugin server, with its code, and never
raised on the report bus, so the row's fix is the recent log of that
subsystem at the entry's level, `ze show log recent | limit level warn | limit component
plugin.server` (`level err` for the handler panics), which lists them while
the log buffer holds them; `ze show warnings` and `ze show errors` read only
the bus and would list none. A failing
enricher past the bound is counted once however often it fails, and leaves the
count when a call succeeds. An engine handler has no process a restart
replaces, so its panics are kept the way delivery problems are: the 16 newest,
reported while inside `HandlerPanicWindow` (five minutes), with
`HandlerPanicsTruncated` and one more row when the ring overwrote a panic still
inside it. The snapshot
also carries every finding of `deliveryDisagreements(nil)` and every role
`unbackedClaims` returns, with its claimants. When the snapshot
cannot be read, `checkPluginStopped` alone answers one warning that the state of
the plugins was not judged, and these nine answer nothing, as do
`plugin-removal-recovery` and `plugin-capability-restore`: one cause gives one
finding. A dormant bus reception is not a finding. It is the normal state of a
reception whose sender the configuration does not run, and `show event delivery`
and `| implied` show it.
<!-- source: internal/component/plugin/doctor/register_delivery.go -- init -->
<!-- source: internal/component/plugin/doctor/checks_delivery.go -- snapshotCheck -->
<!-- source: internal/component/plugin/doctor/checks_runtime.go -- checkPluginStopped -->
<!-- test: internal/component/plugin/doctor/checks_unread_test.go TestUnreadPluginStateIsOneFinding -->
<!-- source: internal/component/plugin/process/doctor_records.go -- DoctorRecord, noteBatch, boundDoctorText -->
<!-- source: internal/component/plugin/server/doctor_delivery.go -- registerProcessCommands, recordHandlerPanic, recordEnricherFailure -->
<!-- source: internal/component/plugin/server/doctor_snapshot.go -- DeliveryDisagreement, UnbackedClaim -->
<!-- test: internal/component/plugin/doctor/checks_delivery_test.go TestDoctorClassChecks -->

| Check | Code | Reports | Recorded by | Fix |
|-------|------|---------|-------------|-----|
| `plugin-commands` | `doctor-plugin-command-not-registered` (warning) | each command the registry refused, with the plugin that owns the name, or `builtin` | `registerProcessCommands` | remove or rename one of the two plugins, or the plugin that shadows a builtin |
| `plugin-subscriptions` | `doctor-plugin-subscription-dropped` (error) | each dropped subscription block: unknown namespace, no default namespace, or ready parameters that did not parse | `resolveSubscriptionNamespace`, the sinks' `readyParamsRefused` | a plugin version that subscribes in a registered namespace, then the restart |
| `plugin-delivery-agreement` | `doctor-plugin-delivery-disagreement` (warning) | each finding of `deliveryDisagreements(nil)` | computed at the snapshot | the `bus` filter change (`DeliveryDisagreement.Fix`) |
| `plugin-claims` | `doctor-plugin-claim-unbacked` (error) | each exclusive role with no claimant running, naming the claimants | computed at the snapshot | `ze request plugin restart <claimant>` |
| `plugin-poststartup` | `doctor-plugin-poststartup-undelivered` (error) | each running plugin whose post-startup callback failed; one still starting, or whose callback is in flight, is not reported | `recordPostStartupOutcome` | `ze request plugin restart <name>` |
| `plugin-panic` | `doctor-plugin-panic` (error) | a plugin's first failed event application (`projectionErr`), and each recovered engine handler panic with its namespace and event type | `deliverBatch`, `safeDeliverBatch`, `invokeHandler` | the restart, or `ze show log recent \| limit level err \| limit component plugin.server` for an engine handler, whose panics are logged and not raised on the report bus |
| `plugin-delivery` | `doctor-plugin-delivery-failed` (warning) | the batches that failed with no caller waiting, the batches over 500 ms, and producer backpressure waits at the delivery queue ceiling, in the last five minutes (`DeliveryWindow`), with the last error of a failure it counts (a slow batch whose error went to a waiting caller keeps none) | `noteBatch`, timed in `deliverBatch` for every transport; `noteBackpressureWait`, called on `eventQueue` ceiling waits | `ze request plugin restart <name>` |
| `plugin-enrichers` | `doctor-plugin-enricher-unavailable` (warning) | each `show` enricher that failed to register, or whose last call failed | `registerProxyEnrichers`, `makeProxyCall` | remove the plugin holding the same field, or the restart |
| `plugin-config-commit` | `doctor-plugin-config-unapplied` (warning) | each running plugin whose last config-committed callback failed or had no connection to go on, with the daemon's last committed transaction | `dispatchCommitted`, `subscribeCommitted` | `ze request plugin restart <name>` |

A batch of exactly 500 ms is not slow; one of 501 ms is (`isDeliverySlow`). The
window keeps the 64 newest batch problems and, in a separate 64-entry ring so
ceiling waits never evict batch failures or slow batches, the 64 newest
producer backpressure waits at the `eventQueue` ceiling (`BackpressureWaits`),
counting only entries inside `DeliveryWindow` so a failure or stall at boot
stops counting five minutes later. While a record either ring overwrote would
still be inside the window, the summary is `Truncated` and `deliveryFailedRows`
says "at least" before each count. A stopped stderr relay is an event, not a
state: the relay logs it at ERROR and raises `doctor-plugin-stderr-relay-stopped`
naming the plugin and the cause, with the restart as its fix; the end where a
descendant holds stderr after the plugin exited stays at Debug.
<!-- source: internal/component/plugin/process/doctor_records.go -- isDeliverySlow, DeliveryWindowSummary, raiseRelayStopped, noteBatch, noteBackpressureWait -->
<!-- source: internal/component/plugin/doctor/checks_delivery.go -- deliveryFailedRows -->
<!-- test: internal/component/plugin/process/doctor_records_test.go TestDeliverySlowBoundary -->
<!-- test: internal/component/plugin/doctor/checks_delivery_test.go TestDeliveryBackpressureWaitReportedByDoctor -->
<!-- test: internal/component/plugin/process/doctor_records_bounds_test.go TestDeliveryWindowSaysWhenTheRingOverwrote -->

A `plugin-config-commit` record clears when the plugin is told of a later
transaction (`RecordConfigCommit` replaces it) or when a restart replaces its
process. A reload is no fix: `reloadConfig` answers "no changes" for an
unchanged config before any transaction starts, and a changed one tells only
the plugins whose roots it changes. The restart runs the startup handshake on
the replacement, whose Stage 2 delivers the daemon's config.
<!-- source: internal/component/plugin/server/reload.go -- reloadConfig -->
<!-- source: internal/component/plugin/server/config_tx_bridge.go -- dispatchCommitted, committedTarget -->
<!-- test: internal/component/plugin/server/doctor_delivery_bounds_test.go TestConfigUnappliedClearsOnLaterCommitNotOnUnchangedReload -->
<!-- test: internal/component/plugin/server/doctor_delivery_bounds_test.go TestRestartClearsConfigUnappliedRecord -->

## Environment values ze could not use

An env getter that cannot parse a value answers its caller's default, and the
report bus replaces a cap set outside its range: either way the daemon runs on a
value the operator did not export. `internal/core/env` records each case and
judges every registered entry against its type (`env.InvalidValues`,
`docs/architecture/config/environment.md`, "Values ze could not use"). At
startup, `config.ScanEnvironmentFindings` also scans `env.StartupEnviron()` for
every `ze.*` / `ZE_*` variable and classifies unrecognized keys, non-overridable
(`config false`) YANG paths, and overlapping spellings (dot vs underscore or
canonical vs alias, where dot/canonical wins). The `env-values` check, owned by
`internal/component/doctor` because env is core and has no component, turns each
finding into one warning under four codes — `doctor-env-invalid-value`,
`doctor-env-unknown-key`, `doctor-env-non-overridable`, and
`doctor-env-key-overlap` — naming the key (withholding values for `Secret` keys),
why it did not apply or overlapped, and the exact fix (`export`, `unset`, or the
closest valid key). Normal cross-layer overrides (`CLI > env > config`) log at
`INFO` only and raise no doctor finding. It runs in the `runtime` phase: the
daemon's environment is the one the daemon runs on.
<!-- source: internal/component/doctor/checks_env_values.go -- envValuesCheck, checkEnvValues, envValueDiagnostic -->
<!-- source: internal/component/config/config_path_override.go -- ScanEnvironmentFindings, ReportBootEnvironmentScan -->
<!-- source: internal/core/diagnostic/codes_plugin_infra.go -- CodeDoctorEnvInvalidValue, CodeDoctorEnvUnknownKey, CodeDoctorEnvNonOverridable, CodeDoctorEnvKeyOverlap -->
<!-- source: internal/core/env/invalid.go -- InvalidValues -->
<!-- test: internal/component/doctor/checks_env_values_test.go TestEnvValuesCheckReportsUnusableValue -->
<!-- test: internal/component/doctor/checks_env_values_test.go TestEnvValueDiagnosticWithholdsSecret -->
<!-- test: internal/component/doctor/env_scan_doctor_test.go TestBootEnvScanWarnsAndDoctorReportsUnknownAndNonOverridable -->

## Which check a new dependency needs

The BGP source-session issuer registers `bgp-source-receipt-issuer` in the
daemon's runtime phase. It reads the daemon-wide identity clock and reports
`doctor-bgp-source-receipt-admission` if no new identity can be allocated.
Restarting the BGP subsystem cannot repair that clock; the fix is
`ze request restart`. A failure to capture a session's negotiated facts raises
the same owned code with its precise cause on the bounded recent-events bus and
closes that connection before UP is published. A healthy issuer returns no
runtime finding.

The BGP reactor also registers `bgp-next-hop-readvertise` (`Order: 737`,
`Phase: runtime`, component `bgp`) declaring code
`doctor-bgp-next-hop-readvertise`. When an in-place IPv6 link-local next-hop
re-advertisement pass fails on a destination peer (for example, an absent
receive store, a drain or refresh barrier timeout, or a failed refeed command),
`raiseReadvertiseWarning` raises one active warning per destination peer on the
report bus (`report.RaiseWarningFix`) and logs one coded `Warn` with `code` and
`fix` only when the failure begins or its cause changes. `clearReadvertiseWarning`
clears the warning on subsequent pass success, session reset
(`clearEncodingContexts`), or reactor stop (`cleanup`).
<!-- source: internal/component/bgp/reactor/register_doctor_runtime.go -- init -->
<!-- source: internal/component/bgp/reactor/readvertise_diagnostic.go -- CodeDoctorBGPNextHopReadvertise, registerReadvertiseDiagnostic, Peer.raiseReadvertiseWarning, Peer.clearReadvertiseWarning, readvertiseDiagnostics -->
<!-- test: internal/component/bgp/reactor/reactor_readvertise_test.go TestRFC2545ReadvertiseDiagnosticRaiseAndClear -->

### BGP graceful-restart storage failures

`doctor-bgp-gr-marker` reports the filesystem operation that failed. For
example, when the accepted `gr` endpoint declares graceful restart and a
marker write fails during `request restart`, Ze returns the error to the
operator and keeps the current peers running. After correcting the
filesystem problem, `ze request plugin restart gr` retries the reservation.
The operator can then repeat the original request. Doctor names the
configured endpoint when its name differs from `gr`.

An unreadable or corrupt record at startup makes BGP start cold. When the record
was read and only its use could not be saved, BGP tells its peers that it
restarted, and claims no preserved forwarding state. The diagnostic names the
failed operation in `ze show errors`. An absent record is a normal cold start. An
expired one is a restart with no permission left, and is not reported.

### The BGP engine's runtime check

The reactor registers one more runtime check, `bgp-runtime`, from its own
`init()`. The reactor always runs in the daemon's process, so the check reads
the live engine. A reactor is in the set the check reads (`doctorReactors`)
from the moment `StartWithContext` made its run live until `abortStartup` or
`cleanup` ends it. With no reactor in the set the check answers no finding: a
BGP engine that never started is the startup check's to report.

The check never reads reactor data in place. For each running reactor it takes
a snapshot (`Reactor.doctorSnapshot`), a value whose strings and slices are
copies, built under the reactor's read lock only when a check asks. The
snapshot carries the peer start barrier and its refusal, one entry per peer
(address, the name its configuration gives it, session state, the last
unanswered OPEN validation), the neighbor watch state, the listeners and
whether each accepts connections, and the occupancy of the recent-UPDATE cache
against its soft limit. `bgpRuntimeFindings` judges that value alone, so each
problem class is a block there over state the snapshot carries, and its test
needs no reactor.

Both the config-phase BGP checks (walking every top-level and named-instance
BGP block via `config.BGPBlocks`, including listener probes in
`internal/component/doctor/checks_listener.go` and kernel-capability checks in
`internal/component/kernelcap/predicate.go`) and the runtime check cover every
configured network instance: findings and fix commands for a peer or listener
in a named instance carry the `network instance <name>` form, so a
BGP-in-VRF-only router with no top-level `bgp` block is checked completely.
<!-- source: internal/component/config/bgp_blocks.go -- BGPBlocks -->
<!-- source: internal/component/doctor/checks_listener.go -- extractBGPListeners, listenerProbeFinding -->
<!-- source: internal/component/kernelcap/predicate.go -- SRv6InUse, mplsConfigured -->

| Code | Severity | Reports | Fix |
|------|----------|---------|-----|
| `doctor-bgp-peers-not-started` | error | `StartPeers` refused because a configured peer names a family that neither the engine nor a loaded plugin decodes. The report names every peer held behind the startup barrier in rows of up to eight peers. Each row carries the cause and repair. When neighbors share an address, each held endpoint includes its port. An accepted correction starts the repaired peers. Once every family has a decoder, the remaining waiting peers start | `delete bgp peer <name> session family <family>` (`delete bgp group <name> ...` for a dynamic member). Commit the correction |
| `doctor-bgp-open-validation-unavailable` | error | An OPEN was refused because a plugin that holds its policy (`bgp-role`) had no connection or did not answer. The finding names the connection, peer, plugins, time and current peer state. A provisional connection can be refused while the incumbent stays established. A later answered OPEN clears the finding | `ze show system subsystem list` |
| `doctor-bgp-prefix-stale` | warning | Each running peer and family whose prefix maximum uses data over 180 days old | `update bgp peer <address> prefix` |
| `doctor-bgp-prefix-hold` | error | A peer remains held down after the named family exceeded its maximum. The row gives the count and maximum at the decision | Raise the family's prefix maximum with the printed editor command and commit to recreate the peer |
| `doctor-bgp-peer-awaits-filter-data` | warning | A peer has waited more than one minute because an import filter has no data to judge its routes, or its plugin does not answer. The row names the peer, the time the wait began and the reason. The time counts across connections, because a member of a listen range waits at most 30 seconds on each. The row clears when the peer starts, stops or is removed, and a disable or a commit that changes its import chain also ends it. For a member of a listen range that left, the row clears when its data arrives | The command the plugin gave, or `ze request plugin restart <name>` |
| `doctor-bgp-peer-awaits-address` | warning | A peer has waited more than one minute because no interface has its local address. The row names the peer, the time the wait began, the address and the command that changes it. The row clears when the peer starts, stops, is disabled or is removed ([the wait](behavior/peer-lifecycle.md#the-wait-for-the-local-address)) <!-- source: internal/component/bgp/reactor/peer_local_address.go -- addressWaitFinding --> | `ze show interface \| summary` |
| `doctor-bgp-dynamic-peer-refused` | error | Each dynamic group that refused a member, with the count since it was installed, the last refusal and its time | The command recorded for the last refusal |
| `doctor-bgp-created-peer-removed` | error | An event, not a state: a revert, an abort or a compensation put back a configuration whose range contains the address of a peer `create bgp peer` added, and the reactor removed the peer. The event names the peer, the group and the range <!-- source: internal/component/bgp/reactor/created_peer_in_range.go -- reportYieldedPeers --> | `ze cli -c "create bgp peer <address> asn <asn>"`, once the range leaves the address out: the peer stays removed until then |
| `doctor-bgp-rfc8212-no-policy` | warning | An established dynamic member whose OPEN selected EBGP and whose group supplies no import or export policy | The group policy command for the missing direction |
| `doctor-bgp-default-originate-not-sent` | error | Each family whose latest default-route origination or configured renewal failed on the current session, with the peer address and reason. A renewed default clears the finding when its announcement is written to the session. A working condition intentionally withholding the default also clears it. A filter can become unavailable at replay commit after preparation succeeded | The family's filter command for a filter error, or `ze show bgp peer \| limit ip <address>` for a session or next-hop failure |
| `doctor-bgp-listener-down` | error | The configured passive endpoint has no accepting socket. The row names the address and port and carries the last bind failure and host guidance | Run `ze show interface` to check all local addresses or `ze show log recent \| limit component bgp` for other bind failures |
| `doctor-bgp-address-watch-stopped` | warning | The kernel stopped delivering address changes. The message gives the reason and the backend guidance | Run `ze show interface \| summary` if the backend has no address watch, or `ze show log recent \| limit component bgp` if the watch failed |
| `doctor-bgp-neighbor-watch-stopped` | warning | The kernel stopped delivering neighbor changes or the last neighbor refresh failed. The message gives the backend guidance | `ze show neighbor ipv6` |
| `doctor-bgp-bfd-unavailable` | error for strict peers, warning otherwise | The BFD service was absent, the engine refused the named peer's session, or it stopped | `ze show bfd` |
| `doctor-bgp-plugins-not-ready` | error | A selected startup plugin missed its readiness deadline or a barrier plugin missed a peer-up delivery. The peer list includes successful End-of-RIB writes while the corresponding process was missing | `ze show system subsystem list` |
| `doctor-bgp-family-not-negotiated` | warning | An established peer did not negotiate an explicitly configured family, including one allowed by mismatch policy | Enable the family remotely or apply the printed `mode disable` edit and commit. The edit uses the configured key when its registration is absent |
| `doctor-bgp-read-paused` | warning | A session waits for a read buffer at the stated shared byte budget | Increase `environment reactor forward-pool-max-bytes` |
| `doctor-bgp-session-teardown-not-queued` | error | The queue was full when Ze tried to close the current session for an administrative hold or to restart it for newly attached processes. The session still needs to close | Retry after the queue drains with `request peer <selector> disable` for a hold or `request peer <selector> teardown 6` for a binding restart |
| `doctor-bgp-cache-pressure` | warning | The recent UPDATE cache exceeds its soft limit, a recipient still owes an acknowledgement after the safety interval, or the safety valve evicted a recent entry. An API retain alone carries no plugin name | `ze show cache` |
| `doctor-bgp-paths-limit-unenforced` | warning | The named family negotiated an ADD-PATH ceiling in a direction where no loaded splitter counts paths | Load its decoder or apply the printed `mode disable` edit and commit. The edit uses the configured key when its registration is absent |
| `doctor-bgp-context-exhausted` | error | A constructed send or receive encoding context has no registry ID. The affected forwarding path skips ASN width and ADD-PATH conversion | Run `ze request restart`. The generated systemd unit and gokrazy start Ze again. If Ze runs without a supervisor, start it again after the daemon exits |
| `doctor-bgp-capture-stopped` | warning | The selected session stopped recording after it opened its capture file. The row names the file and size or I/O failure | Inspect the capture settings, disk and named file, then start a fresh capture |
| `doctor-bgp-recovery-owner-missing` | error | A source withdrawal needed route election. The recovery command has no owner or its owner cannot receive this source's UPDATEs | Apply the printed editor command to add the only compiled provider or repair the owner's grant. Commit the correction. If no single compiled-in plugin provides the command, run `ze show plugin list`. If the provider is configured already, run `ze show system subsystem list` |
| `doctor-bgp-filter-failing` | error | A member failed to evaluate or its changes could not be applied. The peer names the last member, direction, outcome, count and time | Run the displayed `show policy test` command with the UPDATE to reproduce the policy decision |
| `doctor-bgp-filter-not-compiled` | error | An active attachment has no compiled filter, or a dynamic group's template resolved to an undefined member. A corrected policy clears the row | Remove the named attachment or define its missing policy |
| `doctor-bgp-send-refused` | warning | The bus denied a process permission to send an UPDATE to this peer | Apply the indicated sender or receiver grant and commit |
| `doctor-bgp-route-not-sent`, `doctor-bgp-forward-suppressed`, `doctor-bgp-aspath-edit-skipped` | warning | The peer's refusal counts by cause, including its latest reason and time | Inspect the route, next hop or destination in the finding |
| `doctor-bgp-peer-congested` | warning | The destination's forwarding worker could not keep up, a transport write failed, or congestion forced a teardown. The row includes the current overflow depth | Inspect the named peer |
| `doctor-bgp-malformed-from-peer` | warning | Received messages counted by disposition. The first occurrence of each disposition on each connection also raises a recent event (bounded by a per-peer burst and refill budget) | Inspect the sending peer |
| `doctor-bgp-received-route-refused` | warning | Well-formed routes the peer sent that Ze does not use, counted by cause, with the latest reason and time. There are two causes. (1) A multicast prefix announced as an IPv4 or IPv6 unicast route: Ze ignores the prefix and keeps the other routes of the UPDATE. (2) A route whose only next hop is link-local and not found on a link Ze shares with the peer. Every such route is refused when the route to the peer goes through another router. When that route has a link-local gateway, Ze keeps a next hop that is that gateway or a resolved neighbor on its link | (1) Stop the peer from announcing prefixes inside 224.0.0.0/4 or ff00::/8 as unicast routes. (2) Make the peer send a global IPv6 next hop, set one in an import filter, or peer over the shared link. For both, inspect the peer with `ze show bgp peer \| limit ip <addr>` |
| `doctor-bgp-as-set-withdrawn` | warning | The number of routes replaced by withdrawals because their paths contained AS_SET or AS_CONFED_SET (outbound RFC 9774 Section 3 guard) | Inspect the peer with `ze show bgp peer \| limit ip <addr>` and remove the set segment from the route's AS_PATH or AS4_PATH |
| `doctor-bgp-config-not-in-effect` | error | A reload, rollback, peer filter rebuild or import-policy transaction failed. Each operation keeps its own outcome | Inspect `show config diff`, correct the affected configuration and commit |

A peer keeps its refusal counts for its lifetime in the reactor. A reconnect
keeps the counts. Each malformed-message disposition gets at most one
recent-event row per connection, subject to a per-peer burst and refill budget
so a flapping peer cannot evict unrelated entries from the global error ring.
The row's subject names the peer, connection ID and disposition. Each refusal
updates its count, time and reason together. A doctor read leaves those values
intact.

<!-- source: internal/component/bgp/reactor/doctor_refusals.go -- Peer.recordRefusal, Peer.refusalFindings -->
<!-- source: internal/component/bgp/reactor/doctor_refusal_message.go -- Session.recordReceivedDisposition -->
<!-- test: internal/component/bgp/reactor/doctor_runtime_incidents_test.go TestShowDoctorDistinguishesMalformedDispositionsByConnection -->
<!-- source: internal/component/bgp/reactor/doctor_policy_compilation.go -- Peer.policyCompilationFindings -->
<!-- source: internal/component/bgp/reactor/doctor_congestion.go -- fwdPool.forwardCongestionFinding -->
<!-- test: internal/component/bgp/reactor/doctor_refusals_test.go TestConcurrentPeerRefusalRecord -->
<!-- test: internal/component/bgp/reactor/doctor_refusals_test.go TestBGPRuntimeConfigNotInEffect -->

When a `send bgp ... update` batch names no next hop, the
`doctor-bgp-route-not-sent` finding shows the same family-specific text retry
template as the command error. The error tells the operator to keep the original
attributes and route sections and gives the hex or base64 form.
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- AnnounceNLRIBatch -->
<!-- source: internal/component/bgp/reactor/peer_nexthop_refusal.go -- announceNextHopMissing -->
<!-- test: internal/component/bgp/reactor/reactor_api_batch_nexthop_test.go TestAnnounceNLRIBatch_NoNextHopSharesDoctorFix -->

A failed listener address read and a failed peer next-hop address read have
independent rows under `doctor-bgp-address-read-failed`. Each clears when its
own reader succeeds. An unordered cache consumer beyond the 32 cleanup slots
has a `doctor-bgp-cache-ack-tracking` row until it unregisters. If it still
owed an UPDATE, recent events also record the delayed cleanup.

Recent events record a failed accept, an uncredited plugin readiness signal,
an outgoing next hop lacking a link-local address, a BFD start timer expiry
and a reset during route recovery. A PATHS-LIMIT incident says which routes
were dropped, which withdrawals kept their slots, or why the speaker sent
paths in arrival order. The runtime family row covers an unsupported splitter.
A capture incident names the generation, record or configuration detail lost
while writing the file.

<!-- source: internal/component/bgp/reactor/doctor_runtime_incidents.go -- reportPathsLimitIncident, reportRecoveryReset, reportAcceptFailure -->
<!-- test: internal/component/bgp/reactor/doctor_runtime_incidents_test.go TestDoctorAddressTableReadRecovery -->
<!-- test: internal/component/bgp/reactor/doctor_runtime_incidents_test.go TestDoctorUnorderedCacheTracking -->

GTSM publication failures use the GTSM component's existing
`doctor-gtsm-kernel-state` check. The kernel inspection identifies the affected
peers and missing protection. The check also reports an update of the rules
that the kernel refused, a host route it did not give up, a host route Ze could
not write again, and routes or rules of an earlier Ze process that Ze could not
read or remove. A capture that could never open its first file
uses `doctor-bgp-capture-directory`.
<!-- source: internal/component/bgp/reactor/doctor_live.go -- Reactor.liveReactorFindings, Peer.livePeerFindings, familyDisableFix -->
<!-- source: internal/component/bgp/reactor/listen_refusal.go -- listenerDoctorFailure -->
<!-- source: internal/component/bgp/reactor/reactor_address_watch.go -- Reactor.addressWatchWorker, addressWatchFix, addressWatchRemedy -->
<!-- source: internal/component/iface/show_interface.go -- ShowInterfaceQuery.matched -->
<!-- source: internal/component/plugin/server/daemon_restart.go -- handleDaemonRestart -->
<!-- source: internal/component/bgp/reactor/peer_run.go -- Peer.holdDownAfterPrefixTeardown -->
<!-- source: internal/component/bgp/reactor/session_prefix.go -- Session.reportPrefixExceeded, Session.prefixTeardownCause -->
<!-- test: internal/component/bgp/reactor/doctor_runtime_incidents_test.go TestShowDoctorReportsActivePrefixHold -->
<!-- source: internal/component/bgp/reactor/doctor_plugin_readiness.go -- Reactor.pluginReadinessFindings, Peer.noteMarkerReadiness -->
<!-- source: internal/component/bgp/reactor/doctor_cache_pressure.go -- RecentUpdateCache.pressureFinding -->
<!-- source: internal/component/bgp/reactor/doctor_recovery_owner.go -- Reactor.recoveryOwnerFindings, Reactor.recoveryProviderFix, recoveryGrantFix -->
<!-- test: internal/component/bgp/reactor/doctor_runtime_convergence_test.go TestBGPRuntimeListenerDown -->
<!-- test: internal/component/bgp/reactor/doctor_runtime_convergence_test.go TestBGPRuntimeListenerNeedsLocalAddress -->
<!-- test: internal/component/bgp/reactor/doctor_runtime_convergence_test.go TestBGPRuntimeFamilyNotNegotiatedKeepsConfiguredKey -->
<!-- test: internal/component/bgp/config/resolve_test.go TestEditorDisablesInheritedFamilyForOneMember -->
<!-- test: internal/component/bgp/config/resolve_test.go TestEditorDisablesFamilyWithMissingRegistration -->
<!-- test: internal/component/bgp/reactor/doctor_runtime_resources_test.go TestBGPRuntimePluginsNotReady -->
<!-- test: internal/component/bgp/reactor/doctor_runtime_resources_test.go TestBGPRuntimeRecoveryOwnerMissingReadsCompiledDeclarations -->
<!-- test: internal/component/bgp/reactor/doctor_cache_pressure_test.go TestDoctorCacheNamesOnlyOwedRecipients -->

The server package spells `doctor-bgp-open-validation-unavailable`, because
the reactor imports it: `askOpenValidators` logs each plugin it could not ask
under that code, the session's refusal line carries it, and `bgp-runtime`
declares it. The config reader supplies the findings already covered by the
saved tree. The runtime check matches the code, peer or group, family and
policy direction. For a default-originate condition it also matches the filter
reference and the reason it failed. A malformed filter in the saved tree and
a next-hop failure on the running peer each get their own remedy. Stale prefix
data is matched by address and family, so the matching row names the same
refresh target. With no saved tree the runtime check reports all live findings.
A dynamic group's missing router-id and the number of connections it
has refused are separate facts. The runtime check owns the active prefix-stale
warning. The error history for a failed default-route send remains in
`recent-events`.
<!-- source: internal/component/bgp/reactor/register_doctor_runtime.go -- init, bgpRuntimeDiagnostics, bgpRuntimeFindings, peersNotStartedFinding, openValidationUnavailableFinding -->
<!-- source: internal/component/bgp/reactor/doctor_snapshot.go -- doctorSnapshot, Reactor.doctorSnapshot, Peer.recordOpenValidation, undecodedFamilyRefusal, doctorReactorSet -->
<!-- source: internal/component/bgp/reactor/reactor.go -- StartWithContext, abortStartup, cleanup, validatePeerFamiliesByKey, logPeerHeldByRefusalLocked -->
<!-- source: internal/component/bgp/server/register_doctor_codes.go -- CodeDoctorBGPOpenValidationUnavailable, OpenValidationUnavailableFix -->
<!-- source: internal/component/bgp/server/validate.go -- askOpenValidators -->
<!-- test: internal/component/bgp/reactor/doctor_runtime_test.go TestBGPRuntimeCheckReadsPublishedReactor -->
<!-- test: internal/component/bgp/reactor/doctor_runtime_test.go TestBGPRuntimeCheckNoReactorAnswersNothing -->
<!-- test: internal/component/bgp/reactor/doctor_runtime_test.go TestBGPRuntimePeersNotStarted -->
<!-- test: internal/component/bgp/reactor/doctor_runtime_test.go TestBGPRuntimePeersNotStartedBoundsNamedPeers -->
<!-- test: internal/component/bgp/reactor/doctor_runtime_test.go TestBGPRuntimeOpenValidationUnavailable -->
<!-- test: internal/component/bgp/reactor/doctor_runtime_test.go TestPeerRecordsOpenValidationVerdict -->
<!-- test: internal/component/bgp/reactor/doctor_runtime_test.go TestBGPRuntimePeerStartRefusalTracksBarrier -->
<!-- test: internal/component/bgp/reactor/doctor_runtime_test.go TestAcceptedCorrectionStartsOnlyRepairedPeers -->
<!-- test: internal/component/bgp/reactor/doctor_runtime_test.go TestAcceptedCorrectionDistinguishesMaterialSettings -->
<!-- test: internal/component/bgp/reactor/doctor_runtime_test.go TestAcceptedDynamicCorrectionStartsWaitingMembers -->
<!-- test: internal/component/bgp/reactor/doctor_runtime_test.go TestRefusedPeerStartFirstAttachment -->
<!-- test: internal/component/bgp/reactor/doctor_runtime_test.go TestRefusedPeerStartFailedCompensation -->
<!-- test: internal/component/bgp/reactor/doctor_runtime_config_test.go TestBGPRuntimeOmitsSubjectTheConfigHalfReports -->
<!-- test: internal/component/bgp/reactor/doctor_runtime_config_test.go TestBGPRuntimeDynamicGroupRefusals -->
<!-- test: internal/component/bgp/reactor/doctor_runtime_config_test.go TestBGPRuntimeDynamicPolicyAbsence -->
<!-- test: internal/component/bgp/reactor/doctor_runtime_config_test.go TestBGPRuntimeDefaultOriginateRefusal -->
<!-- test: internal/component/bgp/reactor/doctor_runtime_config_test.go TestBGPRuntimeDefaultOriginateConditionalReject -->
<!-- test: internal/component/bgp/reactor/doctor_runtime_config_test.go TestBGPRuntimeDefaultOriginateRenewal -->
<!-- test: internal/component/bgp/reactor/doctor_runtime_config_test.go TestBGPRuntimeKeepsDifferentDefaultOriginateCause -->
<!-- source: internal/component/bgp/config/config_findings_doctor.go -- savedBGPDoctorFindings -->
<!-- source: internal/component/bgp/reactor/peer_initial_sync.go -- sendDefaultOriginateRoutes, defaultOriginateFilterDecision -->
<!-- source: internal/component/bgp/reactor/replay_transition.go -- handleReplayRenew, handleReplayCommit, verifyReplaySourceLive -->
<!-- source: internal/component/bgp/reactor/source_session_diagnostic.go -- sourceReceiptDiagnostics, reportSourceReceiptAdmissionFailure -->

BGP's `bgp-transport-scopes` check reads the host interface names and indices
when the configuration has a BGP block. Its
`doctor-bgp-transport-scope-unknown` warning means differently spelled TCP
interface zones cannot safely be equated. Runtime comparison refuses that alias
and raises the same code on the report bus until an interface read succeeds.
Scoped peer startup and live admission also refuse when this read fails, because
their physical duplicate/self checks cannot establish a safe binding identity.
The configured addresses and peer keys remain intact. The warning names the
host read failure and offers `ze show interface | summary` as the next inspection.
<!-- source: internal/component/bgp/reactor/register_transport_scope.go -- doctorTransportScopes, transportScopeDiagnostic -->
<!-- source: internal/component/bgp/reactor/transport_scope.go -- sameTransportAddress, readTransportInterfaces, validatePeerTransportsLocked -->

| New dependency | Doctor check |
|----------------|--------------|
| Config leaf that references a file path (cert, key, binary) | File existence check |
| Config leaf that names an external service or socket | Reachability probe |
| Kernel feature a configured subsystem cannot work without | A `kernelcap.Capability` registered from the owning package. `/proc/modules` cannot answer it: a built-in feature lists no module |
| Kernel module requirement with no configured subsystem behind it | `/proc/modules` check (Linux) |
| New listen address or port | Port bind probe |
| New UDP listener | UDP `ListenPacket` bind probe |
| New service with TLS | Certificate validity and expiry check |
| Embedded certificate material | Parse the certificate and check its validity window |
| External binary (plugin, helper) | `exec.LookPath` or `os.Stat` check |
| Procfs or sysctl dependency | Read and write probe for the exact `/proc` path |
| Netlink socket dependency | Open the specific netlink family or handle |

## Installation layout and update readiness checks

`internal/component/config/system` registers three `post-config` checks covering
how Ze was installed and whether a direct versioned installation can receive
automatic updates cleanly:

| Check | Reports | Severity | Code | Fix |
|-------|---------|----------|------|-----|
| `install-method` | detected install method (`deb`, `rpm`, `homebrew`, or `direct` when `<prefix>/share/ze/install-method` is absent) on non-gokrazy hosts; unknown or unreadable marker file fails closed | info / error | `doctor-install-method`, `doctor-install-method-unknown` | `ze show system update` (info), or reinstall Ze from its package / repair or remove the invalid marker (error) |
| `ze-home-writable` | `<prefix>/lib/ze` on a direct versioned install is not writable by the `ze` service (skipped on gokrazy and on `deb`/`rpm`/`homebrew` installs), naming the directory and its owner | warning | `doctor-ze-home-not-writable` | `sudo ze install systemd` (when user `ze` is absent) or `sudo chown -R ze:ze <zeHome>` |
| `launcher-version` | `<prefix>/bin/ze` on a non-gokrazy versioned install differs from the running release's embedded `installlayout.LauncherScript` (for example after an unprivileged self-update installed a newer release directory) | warning | `doctor-launcher-outdated` | root refresh command (`sudo ze install release ze_<release>_<os>_<arch>.tar.gz`, or package reinstall command for package-managed installs) |
| `update-backend-config` | `system { update-check { auto-apply true; } }` is enabled on a package-managed install (`deb`, `rpm`, `homebrew`), or `system/update-check` is configured on gokrazy | warning | `doctor-update-package-managed`, `doctor-config-platform-mismatch` | disable `system update-check auto-apply` and upgrade through the system package manager (or remove `system update-check` on gokrazy) |

The retired `system/update-check/auto-apply` binary-parent writability branch in
`internal/component/doctor/checks_storage.go` (`checkWritableDestinations`) is
removed because a versioned binary sits inside `<prefix>/lib/ze/<release>/`
rather than `<prefix>/lib/ze/` and package-managed installs refuse self-update.
<!-- source: internal/component/config/system/doctor.go -- systemDoctorChecks, checkUpdateBackendConfig, checkInstallMethod, checkZeHomeWritable, checkLauncherOutdated -->
<!-- source: internal/component/config/system/doctor_owner_unix.go -- defaultProbeZeHomeWritable -->
<!-- source: internal/component/config/system/register_doctor_codes.go -- codeUpdatePackageManaged, codeInstallMethod, codeInstallMethodUnknown, codeZeHomeNotWritable, codeLauncherOutdated, doctorDiagnosticCodes -->
<!-- test: internal/component/config/system/doctor_test.go TestDoctorReportsInstallMethod -->
<!-- test: internal/component/config/system/doctor_test.go TestDoctorReportsUnwritableHome -->
<!-- test: internal/component/config/system/doctor_test.go TestDoctorReportsOlderLauncher -->

## Authorization entries that decide nothing

`internal/component/config/infra` registers one `post-config` check, `authz-match`. It
answers one warning under `doctor-authz-match-unknown-command` for each authorization
entry whose `match` begins no command line: a deny entry that refuses nothing, or an
allow entry that grants nothing. One function writes the finding and the warning logged
when the profiles load, so both say the same thing. The fix is the expression that
covers the command with its value in place, or the command that lists the known ones.
The configuration alone causes the problem, so the code is raised on no report bus. An
entry with `regex true` is not judged (`docs/guide/authorization.md`).
<!-- source: internal/component/config/infra/authz_match_doctor.go -- authzMatchDoctorCheck, checkAuthzMatch -->
<!-- source: internal/component/config/infra/authz_match.go -- unknownMatchEntry.refusal -->
<!-- test: internal/component/config/infra/authz_match_refusal_test.go TestAuthzMatchDoctorCheck -->

## A saved draft that cannot be read

`internal/component/cli` registers one `pre-config` check, `config-draft-unreadable`.
It answers one error under `doctor-config-draft-unreadable` for each saved draft
(`file/active/<name>.draft`) that does not parse, or that does not open with its
header. Such a draft stops every editor of the configuration
(`config/change-file-structural-ops.md`). The check runs before the configuration
is loaded, so a refused configuration does not hide its draft.

The row names the configuration and the number of the refused line. It never holds
the text of the line, which can be a secret. A missing header is reported as line 1.
The fix is `discard saved all`, typed in the editor of that configuration.

A readable draft gives no row, and neither does a draft whose configuration is not
listed. A store that does not list or read its keys gives none here, because
`store-integrity` reports it.

A good setting of an external plugin looks like a damaged line while Ze does not hold
the schema of that plugin. That is so in a doctor with no daemon, because plugins are
asked after the `pre-config` phase, and in a daemon that a plugin sent no declaration.
When the parser refused an unknown name and the configuration declares such a plugin
(`config.PluginsNotHeld`), the row is a warning that names it, and the fix is to ask
doctor again once Ze runs with that plugin. The refusal and the question of the editor
say the same.
<!-- source: internal/component/cli/doctor_check.go -- draftDoctorCheck, checkUnreadableDrafts, savedDraftState, savedDraftRow, undecidedReason -->
<!-- source: internal/component/cli/history_diagnostic.go -- init -->
<!-- test: internal/component/cli/doctor_check_test.go TestDoctorUnreadableDraft, TestDoctorDraftOfUnknownPlugin -->

## Where each owner registers its check

<!-- source: internal/core/diagnostic -- RegisterDoctorCheck -->

| Dependency owner | Registration mechanism |
|------------------|------------------------|
| Internal plugin (registered by `registry.Register`), check over config or the host | The `Registration.DoctorChecks` field, at a config phase only. The doctor runner bridges these at execution time through `checks_plugin_registry.go`, in whichever process answers doctor. The check function takes `registry.DoctorCheckContext` and returns `[]rpc.DoctorCheckDiagnostic`, and Component is set from the plugin name. `l2tpauthradius/register.go` is the reference example. Two checks of BGP plugins call `diagnostic.RegisterDoctorCheck()` instead: `bgp-bmp-collectors` and `bgp-rpki-cache-servers`. Stage 1 compares a plugin's declared names with this field only, so it does not see a second declaration of those two |
| Any plugin, internal or forked, check over state its own process holds | A `runtime` `rpc.DoctorCheckDecl` in the `DoctorChecks` of the `sdk.Registration` it sends at Stage 1, answered by its `OnDoctorCheck` handler. `ldp/register.go` and `ike/engine/doctor_runtime.go` are reference examples |
| Web, MCP, looking-glass, or other listener component | `diagnostic.RegisterDoctorCheck()` from the owning component's `init()` |
| SSH host-key dependency | `diagnostic.RegisterDoctorCheck()` from the SSH component |
| Interface backend | `diagnostic.RegisterDoctorCheck()` from the backend owner |
| Kernel module, procfs, sysctl, netlink sockets, VPP, or platform-specific backend | `diagnostic.RegisterDoctorCheck()` from the owning backend or component, with build-tagged files where needed |
| Blob storage, platform detection, generic runner state, or a dependency with no narrower owner | `internal/component/doctor`, with a comment or test name making the absent owner explicit |

## The two tests a new check carries

| Test type | What it proves | Location |
|-----------|----------------|----------|
| Unit test | The check fires only when its config block is present, and emits the registered code | The owning package beside the registration, or `internal/component/doctor` when there is no narrower owner |
| Functional test | `ze doctor config <file> '\|' json` exposes the behavior through the user entry point | `internal/component/doctor`, or the existing functional suite for that entry point |


A failed BGP event write raises `doctor-bgp-plugin-events-undelivered` in
recent events. The issue names the plugin process and the event it missed.
Repeated failures for the same process produce one incident per minute.
Run `ze show system subsystem list` to check the recipient.
<!-- source: internal/component/bgp/server/events.go -- reportProcessWriteFailure -->
<!-- test: internal/component/bgp/server/events_process_doctor_test.go TestOnMessageReceivedWriteFailureReportsUndelivered -->

A plugin that validates OPENs and starts while sessions are up is given their
OPENs. When it refuses one, the session stays up and Ze raises
`doctor-bgp-repeated-open-refused` in recent events, once per minute for each peer
and plugin. The issue names the plugin, the peer and the reason.
Run `ze show bgp peer | limit ip <address>`, then correct the peer's configuration
that the plugin checks: the peer's next session is refused.
<!-- source: internal/component/bgp/reactor/repeated_open.go -- reportRepeatedOpenRefused -->
<!-- test: internal/component/bgp/reactor/repeated_open_test.go TestRepeatedOpenRefusalEndsNoSession -->

BGP identifier forwarding records `doctor-bgp-forward-path-origin` in the bounded
recent-event ring when an original source receipt, stable owner, physical
connection or SourceID does not resolve. The refused operation guesses no source
facts. The event retains its exact cause and `ze request restart` recovery
command, is rate-limited per peer, and leaves no active warning after recovery.
<!-- source: internal/component/bgp/reactor/forward_path_origin_diagnostic.go -- reportForwardPathOriginFailure -->

BGP import denial records two events in the same ring, from `bgp` with the
peer as subject, at most once a second per peer through
`report.RaiseErrorFixOnce`; the warning line carries the code. When Ze cannot
turn the routes a denied UPDATE announces into withdrawals, it raises
`doctor-bgp-ingress-denial-not-withdrawn`, and the fix is
`ze clear bgp rib in <peer>`, because the earlier version of those routes can
stay stored. When a partial accept's refused routes cannot be separated from
the accepted ones, the run fails closed and withdraws every route of the
UPDATE, and `doctor-bgp-ingress-denied-subset` names `ze config edit` to change
the import filter's NLRI rewrites. The reactor registers each code as an event
code from its `init()`, so the recent-events check declares it.
<!-- source: internal/component/bgp/reactor/filter_denial_diagnostic.go -- registerIngressDenialCodes, reportIngressDenialNotWithdrawn, reportIngressDeniedSubset -->
<!-- test: internal/component/bgp/reactor/filter_denial_diagnostic_test.go TestIngressDenialNotWithdrawnRaisesItsCodeForThePeer -->
<!-- test: internal/component/bgp/reactor/filter_denial_diagnostic_test.go TestIngressDeniedSubsetRaisesItsCodeForThePeer -->

The reactor logs `doctor-bgp-replay-fence-released` when a plugin that owes a peer its
first routes exited, was removed by a reload, or did not report them. The last case comes
after 150 seconds without progress. The warning then names the plugins and that time, and
says that the End-of-RIB and the later changes leave now. A peer with `manual-eor` gets no
End-of-RIB, and its warning names none. The fix resets the peer session, so that every
plugin sends the first routes again. For a peer of a named network instance the command
names that instance.
<!-- source: internal/component/bgp/reactor/peer.go -- expireReplayFence, releaseReplayFenceOwner, releaseReplayFenceAbsentOwners -->
<!-- source: internal/component/bgp/reactor/replay_progress.go -- replayFenceWarning, replayFenceFix -->
<!-- test: internal/component/bgp/reactor/replay_progress_test.go TestReplayFenceCountsFromTheLastProgress -->

The reactor logs `doctor-bgp-selection-not-reported` when a startup hold ended although
no plugin said that it selected the routes of the network instance. It comes 30 seconds
after the longest `max-delay` of all instances. The warning has the instance and the time
waited, and the fix shows the hold of that instance.
<!-- source: internal/component/bgp/reactor/register_doctor_selection.go -- warnSelectionNotReported, updateDelayFix -->
<!-- test: internal/component/bgp/reactor/rfc4724_selection_hold_test.go TestRestartHoldGivesUpOnSelection -->

The reflector declares the runtime `bgp-rr-replay` check under
`doctor-bgp-rr-replay`. It reads current original-source/destination output,
peer replay and validation obligations where the reflector runs. An absent receive
store is a warning, and its fix starts `bgp-adj-rib-in`. A read that failed and is not
repeated is an error: the message says that the peer misses stored routes until its
next session, and the fix resets the peer. Both are also raised through the SDK report
bus. A replay that is still owed is an error whose fix resets the source that the store
is behind for, or else the peer. A message about a failed replay says that, while the
replay fence is up, the peer's End-of-RIB and later changes leave when it falls. Other
required unresolved work is an error. A successful read clears the current
finding, and exact ended-source lease settlement clears only the
matching source output finding. No doctor read applies a repair or confers
forwarding authority.
<!-- source: internal/component/bgp/plugins/rr/replay_diagnostic.go -- replayDoctorCheck, reportOptionalReplay, reportStoredReplay, storedReplayFix, replayFailureFix -->
<!-- test: internal/component/bgp/plugins/rr/replay_repeat_test.go TestUnrepeatedReplayNamesItsRepair -->


The route server declares `bgp-rs-lifecycle` under `doctor-bgp-rs-lifecycle`.
Its runtime callback reads the existing original-source replay failures,
unfinished source-lease releases, unknown captured outputs and failed settlement
where that plugin runs. It never retries or clears work. The corresponding
status command is `ze show bgp rs | status`.

Refused RS input and lifecycle operations also enter the daemon's report bus
through one bounded SDK issue queue, on internal and forked transports. One
transient event per report window bounds repeated refusal traffic; each log
keeps its original cause and says whether reporting was queued, rate-limited
or refused. The worker starts before the RS engines and drains only after they
stop, before the SDK connection closes. No SDK request runs under an RS lock.
The reflector's replay code is likewise registered as a transient event code,
so the daemon accepts its existing SDK reports rather than refusing a code
that has only descriptive metadata.
<!-- source: internal/component/bgp/plugins/rs/lifecycle_diagnostic.go -- lifecycleDoctorDeclaration, lifecycleDoctorCheck, warnLifecycle -->
<!-- source: internal/component/bgp/plugins/rs/server.go -- RunRouteServer, routeServerRegistration -->
<!-- source: internal/component/bgp/plugins/rr/replay_diagnostic.go -- init -->
