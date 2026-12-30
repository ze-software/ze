# OSPF plugin registration and config

The config-to-engine backbone: the plugin root, the YANG config tree, the SDK
lifecycle callbacks, transport enrollment and config validation.

## Decisions

- **OSPF is a self-contained plugin under `internal/plugins/ospf`, not a central
  component.** Protocol runtime, YANG, doc anchors and tests stay together, as
  they do for IS-IS and LDP.
  <!-- source: internal/plugins/ospf/register.go -- runOSPFEngine -->
- **Initial engine activation waits for `OnRoutingActivate`.** OSPF registers
  `RoutingDistance: {Key: "ospf"}` (default `rib distance ospf` 110).
  `OnConfigure` stages the initial configuration. `OnStarted` reads the saved
  state, wires redistribution and the default-route watcher, and leaves raw
  sockets closed. `OnRoutingActivate` then calls `inst.start` for OSPFv2 and
  `v6.start` for OSPFv3 when the plugin server reaches OSPF's distance-ordered
  boot slot. Neither waits for a disk write: the boot count that cryptographic
  authentication needs is saved by a worker
  ([ospf-12-auth.md](ospf-12-auth.md)).
  <!-- source: internal/plugins/ospf/register.go -- registerOSPF, runOSPFEngine -->
- **The plugin, the OSPFv2 transport and the OSPFv3 transport log through one
  logger.** The registration's logger hook (`ConfigureEngineLogger` in process,
  `ConfigLogger` when forked) makes it once and hands it to the component and
  to each transport's `SetLogger`. A transport's own default discards, so a
  transport left out of the hook loses every warning it logs. A second
  `slogutil.Logger` call for `ospf` would register a second level, and
  `request log level ospf` would then reach only the logger made last.
  <!-- source: internal/plugins/ospf/register.go -- registerOSPF -->
  <!-- source: internal/plugins/ospf/transport_logger_test.go -- TestOSPFRegistrationLogsTransportWarnings -->
- **Areas bind per interface, not by `network <prefix> area`.** Ze config names
  the interface that owns OSPF state. Hidden prefix matching is rejected.
  <!-- source: internal/plugins/ospf/config.go -- parseOSPFConfig -->
- **Router-id and area-id validators live in the central config package.** The
  config package owns custom YANG validation and cannot import the OSPF plugin
  without an import cycle.
  <!-- source: internal/component/config/validators.go -- ospfRouterIDValidator, ospfAreaIDValidator -->
- **One SDK transaction owns runtime and export undo.** `sdk.ConfigTx` retains
  the parsed OSPF configuration, its compiled export chain and its Segment
  Routing blocks together. After
  an accepted apply, rollback restores the previous interfaces, instance set,
  address families, export chain and Segment Routing configuration through the
  same installer. Segment Routing is installed before the engines reconcile,
  because their origination, Adj-SIDs and SPF runs read it. A failed
  install restores its own partial changes before returning. If that repair
  fails, `ErrRunningConfigLost` makes rollback retry the running configuration,
  with a plugin restart when it cannot recover. An explicit empty OSPF section
  removes its configuration. A delivery without that root installs nothing.
  Startup and verify use the same BFD, interface and Segment Routing checks.
  <!-- source: internal/plugins/ospf/config_transaction.go -- ospfTransactionConfig, parseOSPFTransactionSections, installSegmentRouting -->
  <!-- source: internal/plugins/ospf/register.go -- runOSPFEngine -->
  <!-- source: pkg/plugin/sdk/config_tx.go -- ConfigTx.Apply, ConfigTx.Rollback -->
  The [combined daemon rollback test](../../../test/reload/igp-runtime-rollback.ci)
  checks candidate acceptance and restored live cost/instances after a later
  participant refuses the same reload, alongside IS-IS level/metric restoration.
  <!-- source: internal/test/fixture/register_igp_runtime_rollback.go -- runIGPRuntimeRollback -->
- **The dispatcher validates by the RECEIVING interface area, not by the
  declared area alone.** ISM, NSM and LSDB code must never see a packet from the
  wrong area on a valid interface.
  <!-- source: internal/plugins/ospf/dispatcher.go -- dispatcher -->
- **A packet in the receiving interface's area must come from that interface's
  network (OSPFv2, RFC 2328 section 8.2 case 1).** The engine masks the IP
  source and the interface address with the interface mask and drops the packet
  when they differ. Point-to-point interfaces skip the comparison, because the
  two ends' addresses are assigned independently. An interface with no IPv4
  address has no network, so every such packet is dropped rather than compared
  under a zero mask. A backbone packet over a virtual link fails the area match
  and is judged by the virtual-link rule instead. OSPFv3 has no such check.
  <!-- source: internal/plugins/ospf/receive_source.go -- sourceOnInterfaceNetworkLocked -->
  <!-- source: internal/plugins/ospf/instance.go -- acceptsArea -->
  <!-- source: internal/plugins/ospf/iface/iface.go -- Network -->
- **The engine's interface address and mask come from the iface component.**
  `interfaceNetworkMask` and `interfaceIPv4Address` read the live addresses
  when the interface runtime starts, and the receive check above reads that same
  pair. Kernel-address integration tests run on `lo` with the kernel backend
  blank-imported. Host-independent engine tests install an isolated iface backend
  through the same registry, not a test-only engine field.
  <!-- source: internal/plugins/ospf/interface_addr.go -- interfaceNetworkMask, interfaceIPv4Address -->
  <!-- source: internal/plugins/ospf/rfc7474_apad_source_test.go -- installOSPFAddressBackend -->
- **The first IPv4 address and prefix bind the adjacency; other prefixes
  supply reachability.** The primary address still supplies Hellos, source
  validation, DR identity and numbered/unnumbered point-to-point selection.
  Each OSPFv2 topology pass derives its primary address, mask and other IPv4
  prefixes from one live inventory read. The paired address and mask therefore
  cannot come from separate reads with different outcomes.
  Subnet stub links include each distinct usable subnet. Multiple addresses in
  the same subnet produce one. Host127 and other non-unicast or link-local
  addresses do not supply stub reachability. A neighbor on a secondary subnet
  still fails the primary subnet's source check. Use another interface, such
  as a VLAN, to run a separate adjacency on that subnet.
  <!-- source: internal/plugins/ospf/interface_addr.go -- interfaceNetworkMask, interfaceIPv4Address -->
  <!-- source: internal/plugins/ospf/interface_addr.go -- readInterfaceIPv4Inventory -->
  <!-- source: internal/plugins/ospf/lsdb/origination.go -- appendIPv4StubLinks, appendIPv4Stub -->
  <!-- source: internal/plugins/ospf/yang/ze-ospf-conf.yang -- list interface, key name -->
- **An explicit loopback network type originates zero-cost host stubs.**
  Each usable IPv4 address becomes a /32, even when its kernel prefix is
  shorter (RFC 2328 Section 12.4.1). A passive interface with a broadcast
  network type advertises its configured subnets at the interface cost.
  <!-- source: internal/plugins/ospf/lsdb/origination.go -- routerLinks -->
- **An unread inventory preserves the last complete area advertisements.**
  A failed IPv4 inventory read preserves the area's existing Router and
  Network LSAs, including its Network-LSA flush state. The area remains in
  ABR accounting, and healthy areas can continue to publish. Runtime doctor
  reads only enrolled interfaces. Warning state coalesces repeated failures
  and clears on successful reads or interface removal; addresses are not cached.
  Topology-only snapshots without a live interface runtime do not enqueue
  warnings or start a maintenance worker.
  <!-- source: internal/plugins/ospf/interface_addr_error.go -- recordInterfaceAddressRead, interfaceAddressDoctorFindings -->
  <!-- source: internal/plugins/ospf/lsdb/origination.go -- OriginateFromTopology -->

- **The Go parser enforces the IPv4 range as well as YANG.** Unit tests and SDK
  paths call the resolver directly, outside native YANG validation.
- **Keyed list decoding fails closed on non-map entries while accepting empty
  objects (`{}`).** An empty OSPF area (`area 0.0.0.0 {}`) arrives from
  `Tree.ToPluginMap` as an empty JSON object and resolves with default area
  parameters. A non-map list value or a non-map entry value (such as `null`, a
  scalar or an array) returns an error from `keyedList` rather than being
  silently skipped.
  <!-- source: internal/plugins/ospf/config.go -- keyedList, applyTree, parseArea, parseVirtualLinks, parseNBMANeighbors, parseKeyChain -->
  <!-- source: internal/plugins/ospf/sr_config.go -- parseSegmentRouting, extractSRConfigs, validateSRConfig -->
- **One function answers what an interface costs, and every consumer calls it.**
  The Router-LSA topology, the `show ospf interface` runtime config, the
  LDP-sync restore value and the RFC 3630 TE metric fallback each need the same
  number, and each of them held its own copy of the "cost, or 1 when unset"
  rule before auto-cost existed. Auto-cost has two more cases (an unknown link
  speed and an unset reference bandwidth), so four copies would have been four
  chances to price a link differently from the LSA that advertises it.
  <!-- source: internal/plugins/ospf/interface_cost.go -- interfaceCost -->
- **The auto-cost numerator is one router-wide number, inherited by every
  address family.** `reference-bandwidth` is declared in the top-level container
  and the RFC 5838 `ospf-af-topology` grouping carries no leaf of its own, so an
  address-family sub-config holds the seeded default until `parseOSPFConfig`
  inherits the parent value into it, beside the Router ID, the Router
  Information, Graceful Restart and Fast Reroute. The inheritance is
  unconditional because no sub-config can state one. Without it the OSPFv2 and
  OSPFv3 Router-LSAs advertise two different costs for the same physical link,
  and no configuration makes them agree.
  <!-- source: internal/plugins/ospf/config.go -- parseOSPFConfig -->
- **The link speed is read on each origination pass, not cached.** A link
  renegotiates while OSPF runs, and a cached speed needs an invalidation path
  from the iface component into the plugin that nothing else in the plugin
  needs. Re-reading costs two sysfs reads per interface, beside the
  netlink address dumps `lsdbTopology` already performs on the same pass.
  <!-- source: internal/plugins/ospf/interface_cost.go -- interfaceLinkSpeedMbps -->
- **Every recover in the engine goes through the engine's taskguard, so no panic
  is silent.** A registered consumer's callback (opaque consumer, Router
  Information TLV builder, Extended Link or Prefix sub-TLV codec) runs in the
  `consumer` task, and a show-command decoder or renderer in the `show-decode`
  task. The guard logs the panic at ERROR with its stack, counts it in
  `ze_task_panics_total{component="ospf"}` and writes a crash record, then the
  caller drops that one contribution and steps its own error counter. Before,
  a caller with no counter to hand (the sub-TLV renderer) swallowed the panic
  with no trace. These recovers isolate the consumer, not a neighbor, so they
  stay beside the receive boundary rather than replacing it.
  <!-- source: internal/plugins/ospf/panic_guard.go -- enginePanics, onContained -->
- **The receive worker never holds `e.mu` without `defer` across a lookup keyed
  by peer input.** The interface demux (`receiveTarget`), the authentication
  lookup (`enrolledInterfaceName`), the Grace-LSA lookups (`interfaceDRIs`,
  `runningInterface`) and the virtual-link send route (`virtualLinkRoute`) each
  unlock by `defer`, so a panic contained at the worker's boundary cannot leave
  the engine's mutex held and wedge every later packet, timer and show command.
  <!-- source: internal/plugins/ospf/instance.go -- receiveTarget, enrolledInterfaceName -->
- **A panic while the receive worker handles one packet takes only that
  packet's neighbor Down.** The worker (`startReceiveLoop`, shared by OSPFv2 and
  OSPFv3) runs passes of `receivePackets`, each deferring the engine guard's
  `receive` task once, never once per packet. A contained panic is logged,
  counted in `ze_task_panics_total{component="ospf",task="receive"}` and
  crash-recorded; `endReceivePanic` then reads the sender's Router ID and Area
  ID from the raw header octets (no second decode), finds the neighbor the way
  the handlers do (`receiveTarget`, virtual links included) and raises KillNbr
  on it (RFC 2328 Section 10.3), with nothing sent first. The worker starts its
  next pass at once, so every other neighbor on every interface keeps its
  state, and the Down neighbor's next Hello brings it back. The guard is one
  per plugin, so its registry is set by `setMetricsRegistry`, not per engine.
  <!-- source: internal/plugins/ospf/panic_guard.go -- receivePackets, endReceivePanic, describeReceivePanic -->
  <!-- source: internal/plugins/ospf/register.go -- setMetricsRegistry -->
- **A transient problem is raised through the SDK, never through
  `internal/core/report`.** `runOSPFEngine` starts the plugin report queue
  (`issuequeue.Start`) over its `sdk.Plugin` before it builds an engine, and
  stops it after every engine has shut down; each raise only enqueues, and the
  queue's worker sends `report-issue` to the daemon
  (`docs/architecture/doctor-and-health-checks.md`, "Recent events"). No raise
  waits for the daemon: the IPsec installer raises with its lock held, and every
  received Hello takes that lock. A forked OSPF has its own copy of the
  process-local bus, which no doctor check reads. Each site WARNs with what, why
  and the fix under the code it raises, and the line says whether the queue took
  the raise (`report=queued`, or `report-error`); a raise the daemon refuses
  later is logged at WARN under the same code with the same fix.
  These sites raise an error event: an event the bus refused to publish and a
  BFD session the BFD engine refused to release, both under
  `doctor-internal-defect`, because only a Ze defect reaches them; an IPsec
  entry the installer could not delete, under
  `doctor-ospfv3-ipsec-entry-left` (`ospf-ext-16-ipsec-auth.md`); and, for
  graceful restart (`ospf-ext-9-graceful-restart.md`), an incomplete restart
  drain, under `doctor-ospf-drain-grace-incomplete`, and a prepared restart that
  did not take place, under `doctor-ospf-graceful-restart-lapsed`.
  Two sites raise a warning, which they clear when the condition ends: an OSPFv3
  interface that stays down because its IPsec could not be set up, under
  `doctor-ospfv3-ipsec-interface-down` (`ospf-ext-16-ipsec-auth.md`), and interfaces
  that send nothing because their boot count is not saved yet, under
  `doctor-ospf-boot-count-pending` (`ospf-12-auth.md`).
  <!-- source: internal/plugins/ospf/boot_count.go -- bootCounter.report, clearEngineReport -->
  <!-- source: internal/plugins/ospf/issues.go -- issueQueue, internalDefectRaiseFailed, ipsecEntryLeftRaiseFailed, drainGraceIncompleteRaiseFailed, preparedRestartLapsedRaiseFailed, bootCountReportFailed -->
  <!-- source: internal/plugins/ospf/events.go -- warnEmitRefused -->
  <!-- source: internal/plugins/ospf/bfd_client.go -- warnBFDReleaseRefused -->
- **Stop drain is configured by `ospf drain-on-shutdown` and steers both transit
  and injected prefixes before exit.** The leaf `ospf drain-on-shutdown`
  (uint32 seconds, default `0`) replaces the removed `max-metric router-lsa
  on-shutdown` leaf and applies to OSPFv2 and every OSPFv3 address family.
  `validateConfigAFWithPath` refuses values above `ospfDrainBudgetSeconds`
  (`rpc.DrainCeilingSeconds`) with an operator error naming the leaf, value,
  limit, and fix. The plugin registers `OnDrain` with `DrainBudget:
  ospfDrainBudgetSeconds`. On kind `stop` (or `restart` when the restarter role
  is disabled), `wait == 0` replies immediately; otherwise `activateStopDrain`
  sets `engine.draining`, re-originates self-LSAs with RFC 6987 `MaxLinkMetric`
  (`0xffff`) on non-stub links plus `MaxMetricStub` (`0xffff` on OSPFv2 type-3
  stub links including loopback and PtMP host stubs, and on OSPFv3
  Router-referencing Intra-Area-Prefix-LSAs while leaving DR Network-referencing
  Intra-Area-Prefix-LSAs untouched), and replays injected externals via
  `reconcileExternalImports` with `drainExternalMetric` (`0xfffffe` for E2,
  `0x7fffff` for E1 across `injectExternalLocked`, `v6InjectExternal`,
  `originateDefaultExternal`, and both `applyNSSADefaults` closures, leaving
  `translateNSSA` untouched). Active drain state feeds every subsequent
  self-origination and external reconciliation during the wait.
  A broadcast or NBMA link has a metric to raise only while it has a transit
  description, which needs a Full adjacency (RFC 5340 Section 4.4.3.2,
  `lsdb.TransitAdjacent`). A router alone on its link has no Router-LSA metric
  to raise, only its prefix and external metrics. The OSPFv3 drain test
  therefore runs a second Ze daemon as the Full neighbor and reads the transit
  metric move from 10 to 65535.
  <!-- test: test/ospfv3/ospfv3-drain-on-shutdown.ci -- transit link metric 10, then 65535, on a live daemon -->
  <!-- source: internal/plugins/ospf/drain.go -- drainOSPF, drainOSPFStop, activateStopDrain, drainExternalMetric -->
  <!-- source: internal/plugins/ospf/register.go -- runOSPFEngine -->
  <!-- source: internal/plugins/ospf/config.go -- validateConfigAFWithPath -->
  <!-- source: internal/plugins/ospf/lsdb/origination.go -- OriginInput, routerLinks -->
  <!-- source: internal/plugins/ospf/origination_v6.go -- v6OriginateSelf, v6InterfacePrefixes -->
- **Single-process multi-VRF OSPF runtime (`ospfRuntime` / `vrfOSPF`).** Under
  Option B2, one `ospf` plugin process serves the default network instance and
  every configured named instance under `network { instance <name> { ospf } }`
  by maintaining `map[string]*vrfOSPF`. Each `vrfOSPF` owns its own RFC 6549
  `instanceManager`, its own RFC 5838 `v6EngineSet`, its per-table
  redistribution `Consumer` and `Source`, and its per-table Loc-RIB or forked
  `routeinstall.NewForTable` sink. Named instances refuse default-only features
  (`segment-routing`, `fast-reroute mode ti-lfa`, `opaque`, `extended-prefix`,
  `extended-link`, `router-address`, `router-information`, `traffic-engineering`,
  `ldp-sync`, and OSPFv3 `ipsec`) during config verification.
  <!-- source: internal/plugins/ospf/vrf_runtime.go -- ospfRuntime, vrfOSPF, applyConfig, startAll, activateAll -->
  <!-- source: internal/plugins/ospf/config_transaction.go -- ospfTransactionConfig, parseOSPFTransactionSections -->

## Dynamic network-instance lifecycle (drain, pre-teardown retire, rollback)

OSPF registers `ConfigOperations` declaring `rpc.OperationSectionRetire` on its
instance-bearing root (`network/instance/*/ospf`) with `Decompose: false`:

- **Instance-scoped drain (`OnDrain`)**: when `input.NetworkInstances` is
  non-empty (`input.IsInstanceScoped()`), `drainTargetsFor` selects only the
  default/named OSPFv2 and OSPFv3 engines belonging to those instances and
  floods RFC 6987 `MaxLinkMetric` / Q-8 external drain metrics across them
  without affecting `default` or surviving VRFs and without stopping the plugin.
  Empty `NetworkInstances` preserves whole-daemon drain.
- **Pre-Zone-2 retire (`OnConfigOperationApply`)**: `retireInstancesForTx`
  closes matching `vrfOSPF` instances (tearing down OSPFv2/OSPFv3 engines and
  sockets, redistribution consumers, and `vrffollow` device watches while the
  kernel VRF and table still exist) and retains an immutable rollback snapshot
  keyed by transaction ID (overwritten on any later retire so aborts without
  `OnConfigApply` never retain stale snapshots).
- **Rollback and commit (`OnConfigOperationRollback` / `OnConfigCommitted`)**:
  if the commit aborts after Zone 2 VRF restoration, `rollbackRetired` rebuilds
  and activates the retired `vrfOSPF` instances against their restored tables;
  `OnConfigCommitted` clears the snapshot once Zone 5 finishes.

<!-- source: internal/plugins/ospf/register.go -- registerOSPF, retiredInstanceNames -->
<!-- source: internal/plugins/ospf/vrf_runtime.go -- drainTargetsFor, retireInstancesForTx, rollbackRetired, clearRetired -->
<!-- test: internal/plugins/ospf/dynamic_instance_test.go TestOSPFScopedInstanceDrain, TestOSPFLiveInstanceRetireRollbackAndRecreate -->

## Constraints on callers

- `ze config validate` needs a static allow-list entry for each new top-level
  config root. A new YANG module alone does not make it validate through the
  CLI.
- OSPF depends on `interface`, `sysctl` and the policy plugin, and declares
  `NeedsDataPlane` rather than naming `fib-kernel`, so the engine loads the FIB
  writer of the configured backend (`fib-kernel` or `fib-vpp`). Router-id
  derivation calls the iface backend during config verification when the
  operator omits `router-id`. Default-instance OSPF keeps reading the interfaces
  of the default network instance (`iface.ListDefaultInstanceInterfaces`), so no
  address of a named instance becomes the default Router ID; each named
  `vrfOSPF` reads its own instance's interfaces via
  `iface.ListInstanceInterfaces(name)` (and falls back to the candidate
  interface config of that instance's own members via
  `iface.ConfiguredInstanceInterfaces` during offline validation or before the
  kernel VRF device exists, in `instanceRouterIDSource`), so no address
  outside that instance becomes its Router ID. A list that cannot be read is
  logged at WARN under `doctor-ospf-router-id-missing`, the code of the
  `ospf-config-sanity` finding that the same parse then gives.
  <!-- source: internal/plugins/ospf/config.go -- deriveRouterID -->
  <!-- source: internal/plugins/ospf/instance_config.go -- instanceRouterIDSource -->
  <!-- test: internal/plugins/ospf/host_address_test.go TestUnlistedInterfacesAreReportedAsAMissingRouterID -->
- The transport exposes link-up and link-down callbacks because engine running
  state tracks interface lifecycle across carrier flaps and config reloads,
  rather than every raw socket instance. When a control-plane device is
  replaced (such as a recreated VPP linux-cp TAP under a new kernel ifindex),
  the OSPFv2 transport swaps the socket in place with no down or up callback,
  and the OSPFv3 transport preserves the active Interface ID, swaps the secured
  socket in place with no down or up callback, and invokes `OnInterfaceMoved`
  after retiring the old socket so old-ifindex IPsec policies are cleaned up
  only after the old socket closes.
  <!-- source: internal/plugins/ospf/transport/transport.go -- Transport.rebindIfMoved -->
  <!-- source: internal/plugins/ospf/v3/transport/transport.go -- Transport.rebindIfMoved, Transport.OnInterfaceRebinding, Transport.OnInterfaceMoved -->
  <!-- source: internal/plugins/ospf/instance.go -- engine.onInterfaceRebinding, engine.onInterfaceMoved -->
  <!-- source: internal/plugins/ospf/gr_preserve.go -- engine.grPreserveInterfaceID -->
  <!-- source: internal/plugins/ospf/ipsec_install.go -- ipsecInstaller.retireMoved -->

## Traps

- A reload-added interface must call `startReceiveLoop` from `openInterface`,
  not only at startup. A config that starts empty otherwise opens sockets that
  dispatch nothing.
  <!-- source: internal/plugins/ospf/transport/transport.go -- Transport -->
- Area IDs need duplicate detection after canonical parsing. `area 0` and
  `area 0.0.0.0` are distinct YANG keys and the same OSPF area.
  <!-- source: internal/plugins/ospf/area.go -- area -->
- `zt:ip-prefix` accepts IPv4 and IPv6. OSPFv2 range leaves use
  `zt:prefix-ipv4` and the Go parser still rejects IPv6.
- `0.0.0.0` passes a naive dotted-quad validator and is the zero `RouterID`
  value in Go. The custom validator rejects the unspecified router id.
- A slow `HandleLinkUp` races `DisableInterface`. Recheck `enabled` under the
  transport lock before publishing the socket, or the interface stays joined
  after removal.
- A `reference-bandwidth` change or an interface `cost` leaf change MUST NOT
  restart the interface. This includes adding an explicit cost and removing it
  to restore auto-cost, in every address family (owner decision, 2026-09-10).
  `interfaceParamsEqual` excludes cost from its restart comparison.
  `repriceInterfaceLocked` replaces the enrolled config in `e.running` and
  updates the runtime cost without clearing neighbors or DR state.
  `lsdbTopology` reads that enrolled config on every origination pass, so both
  explicit and automatic costs reach subnet stubs in the self-LSAs. Loopback
  host stubs keep metric zero. Router ID, area type, and the other interface restart
  boundaries remain unchanged.
  <!-- source: internal/plugins/ospf/instance.go -- interfaceParamsEqual, interfaceGlobalParamsChanged, repriceInterfaceLocked, lsdbTopology -->
- `reconcile` attempts self-LSA origination before it returns. RFC 2328 Section
  12.4 requires a new instance when the described contents change, but
  MinLSInterval can defer publication. The one-second maintenance worker retries
  from the current topology, including passive-only and loopback-only configs.
  Initial enrollment and reload-added enrollment both start that worker.
  Unchanged LSA bodies do not flood.
  <!-- source: internal/plugins/ospf/instance.go -- reconcile, openInterfaces, openConfiguredInterface, startNeighborRetransmitLoop -->
  <!-- source: internal/plugins/ospf/lsdb/origination.go -- OriginateRouter, OriginateNetwork -->
- Which synthetic device reports a link speed is the kernel's decision, and it
  is not "none of them". A veth reports 10000 because its driver declares 10
  Gbit/s, which is what lets a Docker container observe auto-cost at all and is
  why the `ospf-auto-cost-frr` interop scenario exists. That scenario is what
  proves the veth. The other synthetic devices are kernel behavior no test in
  this tree reads: a loopback and a dummy report nothing, and a bridge reports
  -1. What the tree does prove is the mapping, because `parseLinkSpeedDuplex`
  turns an absent, unparseable or negative value into 0, and all three then take
  cost 1. A unit test that wants a speed therefore replaces `interfaceLinkSpeedMbps`,
  because a test that forgets to depends on the host and usually exercises the
  unknown-speed branch instead.
  <!-- source: internal/plugins/ospf/interface_cost_test.go -- stubLinkSpeed -->
  <!-- source: internal/plugins/iface/netlink/show_linux.go -- parseLinkSpeedDuplex -->
- A fake raw-socket backend does not isolate interface addresses. On Linux,
  including Colima, `eth0` can exist with a nonzero mask even when the transport
  is fake. The reload tests install the registered `192.0.2.1/24` fixture before
  configuring the engine and opening interfaces, and their Hellos carry that
  fixture's mask. Repricing reads the unmodified production topology; changing
  only the LSDB topology cannot fix a Hello's runtime mask mismatch. The
  area-type reload test separately checks a wrong mask, a wrong E-bit and a
  matching Hello, so isolating the fixture does not bypass either guard.
  <!-- source: internal/plugins/ospf/interface_cost_test.go -- TestReferenceBandwidthReloadKeepsNeighborAndReprices, TestExplicitCostReloadKeepsNeighborAndReprices -->
  <!-- source: internal/plugins/ospf/rfc6549_instance_test.go -- TestOSPFReconcileAreaTypeRefreshesRuntime -->

The `ospf-auto-cost-frr` checker also reloads an explicit cost of 17 after Full
and then removes it to restore auto-cost 47. It reads both metrics from FRR's
LSDB and rejects Ze's `ll-down` event counter, which records interface resets
even if the adjacency has already recovered. Both configurations enable
Prometheus so the command can read those counters.
<!-- source: internal/le/interoplab/bgp/check_extras.go -- scenarioExtras ospf-auto-cost-frr -->
<!-- source: internal/plugins/ospf/neighbor/table.go -- interfaceDown, recordEventLocked -->
