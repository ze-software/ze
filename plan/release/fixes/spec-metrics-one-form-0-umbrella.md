# Spec: metrics-one-form-0-umbrella

| Field | Value |
|-------|-------|
| Status | ready |
| Scope | plugin |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | Monitoring reports wrongly today, and a rename after the first release breaks the dashboards and alerts of every operator |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Bring every metric of Ze's own in line with two things that Thomas decided on 1 January 2027: a metric is always present for an object that exists, and every metric has one form. The source is `plan/records/ruling-metric-series-always-present.md`. The form is "Naming Policy" in `docs/plugin-development/metrics.md`.

A review read the code of all 714 metrics. 139 of them are the Netdata-compatible ones, which do not change. Of the 575 of Ze's own:

| Fault | Metrics |
|-------|---------|
| Appears late, with its first event | 297 |
| Goes while its object exists | 43 |
| One value for two situations | 47 |
| The label of a series changes | 1, and 6 more as a second fault |
| About things that nobody can know in advance, such as a client address | 6 |
| None | 181 |

For 323 of the 575 the review read the function that writes the metric. For the other 252 it saw only the line that writes it, so a child reads the function before it changes one.

After the review, another spec gave the two metrics of the drift checks the form, and they became three. They are registered in the old way, so they stay in the list of names until child 5 moves them to the shared code. That is why the list has 576 rows.

## The children

| Child | Spec | Rows | What it does |
|-------|------|------|--------------|
| 1 | `plan/release/fixes/spec-metrics-one-form-1-interfaces.md` | 27 | The shared code, the check at commit, the interfaces with DHCP and the PPPoE client, the network instances |
| 2 | BGP peers and routes | 126 | The BGP engine and its plugins |
| 3 | IPsec tunnels, OSPF and IS-IS | 144 | 16, 97 and 31. The list of interfaces for the features that do not know them all ("An interface that a plugin does not name") |
| 4 | VPP | 34 | VPP with its FIB writer, and `ze_iface_backend_timeouts_total` |
| 5 | The other services | 245 | Everything else. It removes the list of names and the exceptions of the check |

They run in this order. Child 1 comes first, because the others use its code. Child 5 comes after child 3, because three of its features need the list of interfaces that child 3 builds: `ze_flowexport_samples_total`, `ze_traffic_usage_map_entries`, and the two `ze_ldp_hello_*` counters. Child 5 is also last because it removes the list of names. Children 2, 3 and 4 do not wait for one another. Each gets its spec when its turn comes, because its design starts from the shared code as it was built.

Each row of `docs/plugin-development/metric-names.tsv` is one old name: the new name, its states and options, what it exists for, what happens to it, a note, and the child that owns it. The column `child` decides who owns a row, and the counts above come from it. A child takes its rows from there and removes them in the commit that converts them. The list is also what lets the old metrics through the check, so it can only shrink.

The list is a proposal for each name, and not the last word. Where it and the ruling or the form differ, the ruling and the form hold. Three differences are known, and the child that owns the row settles them:

- **A number without a state.** Rule 4 of the form gives each number a state under the same `about`. The list has about 250 subjects with numbers, and for about 200 it names no such state. The child gives the subject a state, or puts its numbers under a subject that has one. The second costs no line.
- **The label that comes first.** The first label of a name is its target. The `ze_queue_*` names start with the interface, and most `ze_listener_*` names with the service.
- **The cost in a note.** Some notes still count the numbers of a feature for objects that do not use it.

## What each child does

1. It reads the function that writes each of its metrics, and the faults below.
2. It declares its subjects with the shared code, and removes its own helper for series.
3. No old name stays beside a new one.
4. It changes its own pages, alerts and examples in the same commits.
5. It is tested with a Ze that runs: the metrics are read before, during and after a failure of the thing that they describe.
6. It removes its rows from the list of names.

### The faults that the review found

Worst first. Paths are below `internal/`.

| Child | Metric | Fault | Where |
|-------|--------|-------|-------|
| 2 | `ze_rib_routes_in`, `ze_rib_routes_out` | Go when the peer goes down | `component/bgp/plugins/rib/rib.go` |
| 2 | `ze_peer_session_flaps_total`, `ze_peer_sessions_established_total`, `ze_peer_notifications_*_total` and most counters of a peer | Appear with the first event, so `rate()` misses it | `component/bgp/reactor/peer_stats.go` |
| 2 | `ze_bgp_prefix_warning_exceeded` | Stays 1 after the session ended, and a new session below the limit does not clear it | `component/bgp/reactor/session_prefix.go` |
| 2 | `ze_bgp_prefix_count`, `ze_bgp_prefix_ratio` | Keep the count of the session that ended | the same |
| 2 | `ze_gr_active_peers`, `ze_gr_stale_routes` | Nothing ever sets them. They go | `component/bgp/plugins/gr/gr.go` |
| 2 | The counters of two peers on one address with two ports | Share one series, and the removal of one peer deletes that of the other | `component/bgp/reactor/reactor_peers.go` |
| 2 | The counters of a dynamic peer, `ze_bgp_open_in_established_total` | Stay after the peer left | `component/bgp/reactor/reactor_dynamic.go` |
| 2 | `ze_forward_congestion_*_total`, `ze_bgp_overflow_ratio` | Count a peer of a VRF under `default` | `component/bgp/reactor/reactor_metrics.go` |
| 2 | `ze_info` | The router ID and the AS are labels, and a reload changes them | `setInfoForInstance` in the same file |
| 2 | `ze_rpki_sessions_active`, `ze_rpki_vrps_cached` | 0 is no cache, not connected, and data too old | `component/bgp/plugins/rpki/rpki.go` |
| 3 | `ze_ipsec_tunnel_up`, `ze_ipsec_tunnel_degraded` | A tunnel stays "up" when the engine stopped or the peer was removed | `component/ike/engine/metrics.go` |
| 3 | `ze_ipsec_dataplane_drift`, `ze_ipsec_dataplane_sa_count` | Go when the kernel cannot be read | the same |
| 3 | `ze_ospf_interface_up` | 0 is down, passive and loopback | `plugins/ospf/iface/iface.go` |
| 3 | `ze_isis_adjacencies_up`, `ze_ospf_adjacencies_full` | Do not exist until an adjacency was up once | `plugins/isis/circuits.go`, `plugins/ospf/neighbor/table.go` |
| 3 | `ze_ospf_neighbors` | A state has no series until a neighbor was in it | `plugins/ospf/instance.go` |
| 3 | The `ze_ospf_*` metrics of an interface that runs two OSPF engines: OSPFv2 and OSPFv3, or two values of `instance-id` | Share one series. The last writer wins, and the counters mix | `plugins/ospf/multi_instance.go`, `plugins/ospf/register_multiaf.go` |
| 3 | `ze_ospf_interface_up`, `ze_ospf_neighbors` | Show a virtual link as an interface with the name `*vlink-` | `plugins/ospf/virtual_link.go` |
| 4 | `ze_vpp_interface_*` | Appear above 0, and go when one poll fails | `component/vpp/telemetry.go` |
| 4 | `ze_vpp_stats_up`, `ze_vpp_system_*` | 1 when no group is on; keep the last value | the same |
| 4 | The dropped packets of an interface on VPP | VPP has one count for both directions, and `out` is a 0 that nobody counted | `plugins/iface/vpp/query.go` `readVPPIfaceStats` |
| 5 | `ze_plugin_status` | Goes when Ze gives up on a plugin, which is its worst state | `component/plugin/process/manager.go` |
| 5 | `ze_vrrp_state` | Written on a change only. A group whose device is not there has none | `plugins/vrrp/telemetry.go` |
| 5 | `ze_address_group_data_age_seconds`, `ze_irr_data_age_seconds` | 0 while the data gets old; 0 is fresh data and no data | `plugins/addressgroup/datasets.go`, `plugins/irr/metrics.go` |
| 5 | `ze_host_nic_carrier` and the other `ze_host_*` | Keep the last value of a card that is gone | `component/host/metrics.go` |
| 5 | `ze_radius_up` | Exists from the first authentication | `component/l2tp/plugins/authradius/handler.go` |
| 5 | `ze_dataplane_state`, `ze_dataplane_differences`, `ze_dataplane_checks_total` | They have the form already, and keep their series when a check fails. What is left: those of a plugin that died go after ten minutes, also when the configuration still asks for it | `core/drift/monitor.go` |
| 5 | `ze_bfd_sessions` and the counters with a closed list, such as `ze_*_source_refused_total` (the one of BMP belongs to child 2) | A value has no series until it happened once | `component/bfd/metrics.go`, `core/sourceaccess/policy.go` |
| 5 | `ze_as112_listener_up`, `ze_geodns_listener_up`, `ze_pki_*`, `ze_address_group_*` | Stay after the object left | each package |

### The texts that say the opposite

Each child corrects its own.

| Child | Text |
|-------|------|
| 2 | `docs/guide/monitoring.md`, the mode of the prefix metrics |
| 3 | `docs/architecture/ike/ipsec-dataplane-inspection.md`, "a gauge with no readable kernel publishes no series". `docs/architecture/ike/ipsec-10-cli-diag.md`, "they publish nothing when it cannot be read". `docs/guide/ipsec.md`, "Absent series mean the observation is unknown". Two help texts in `internal/component/ike/engine/metrics.go` |
| 3 | The network instance on the metrics of an interface: `docs/architecture/ospf/ospf-3-ip-transport.md`, `docs/architecture/isis/isis-3-l2-transport.md`, `isis-5-adjacency.md` and `isis-10-auth.md`, `docs/guide/ospf.md`, `docs/guide/isis.md`, and `docs/plugin-development/metrics.md` where it describes `ze_ospf_*` and `ze_isis_*` |
| 3 | The names and the one series of OSPF: `docs/architecture/ospf/ospfv3-3-ipv6-transport.md`, "the two transports share one series". `docs/architecture/ospf/ospf-13-cli-diag-interop.md`, "Every engine-registered metric is `ze_ospf_*`" |
| 4 | `docs/guide/monitoring.md` and `docs/guide/vpp.md`, the groups of VPP. `docs/research/vpp-deployment-reference.md`, "Runtime statistics" |
| 5 | `docs/guide/monitoring.md`, `docs/guide/containers.md` and `docs/architecture/container/operator-surface.md` on containers. `docs/features/plugins.md`, "Absent when disabled". The comment of `deletePluginStatusLabel` in `internal/component/plugin/process/manager.go` |

| 2 | `docs/architecture/behavior/fsm.md`, the number codes of `ze_peer_fsm_state` |
| 3 | The names of IS-IS and of the debug metrics of OSPF: `docs/architecture/isis/isis-13-cli-diag-interop.md` and `docs/architecture/ospf/ospf-ext-14-debug-introspection.md`. `docs/architecture/ike/ipsec-10-cli-diag.md`, "`rekey_total` is a gauge, not a counter", and the leases of a pool: "With no engine running each reports nothing" |
| 5 | The names of L2TP and RADIUS: `docs/architecture/l2tp/l2tp-10-metrics.md`. `docs/architecture/traffic/traffic-usage.md`, "Byte totals are gauges" and "Drop an interface's metric series on detach". `docs/architecture/host/observability.md`, "The NIC carrier gauge is 1.0 or 0.0". `docs/architecture/diagnostics/production-diagnostics.md`, the ten minutes of a subsystem that is no longer declared |

Those that are design text have a `departs` row in "Design documents". A search of `docs/architecture` and `docs/research` on 1 January 2027 found 75 pages with an old name of the list, and read each statement there about the form of a name, the kind of a metric and the absence of a series. A page that only uses an old name needs no row: the child that renames the metric corrects it in the same commit. Every child repeats the search for its own names, and a text that it finds and that says why a name, a kind or an absence has to be so gets its row in the spec of that child.

### The tests that require the opposite

`ze-test-judge` judges each change.

| Child | Test |
|-------|------|
| 2 | `TestUpdateMetricsStalePeerCleanup` in `internal/component/bgp/plugins/rib/rib_metrics_test.go`, which wants `ze_rib_routes_out` gone for a peer that still exists |
| 3 | `TestDataplaneGaugesAbsentWhenKernelUnreadable` in `internal/component/ike/engine/metrics_test.go`, and `requireUnreadableDataplane` of the IPsec interop suite. `TestOSPFMetricsNamespaced` in `internal/plugins/ospf/metrics_test.go` and `TestOSPFMetricsDocumentedAndInstanceLabeled` in `metrics_doc_test.go`, which want `ze_ospf_*` and `network_instance` on each metric. `TestISISMetricsRegistered`, `TestISISMetricsDocumented` and `TestISISInstanceMetricsLabel` in `internal/plugins/isis`, which want the same of IS-IS |
| 4 | `internal/component/vpp/telemetry_test.go` and `runtime_stats_test.go`, where a failed poll deletes series |
| 5 | The case "gone for longer than the grace" in `internal/core/drift/monitor_series_test.go`. `TestPluginMetricsDeletedOnDisable` in `internal/component/plugin/process/manager_metrics_test.go`, and `stopped_restore_test.go`. `internal/plugins/container/metrics_test.go`, `health_test.go` and `test/container/container-health-check-live-reload.ci` |

### An interface that a plugin does not name

OSPF knows the interfaces that run OSPF. Its state has to be on all the others too, and the OSPF plugin can run in a process of its own. Child 3 adds this to the shared code.

Five things bind child 3, and its own design decides how they are reached:

1. `not-configured` is shown only when Ze knows that the configuration that it runs, with what the start left out of it, does not ask for the feature there. Every other case of "the plugin said nothing" is `unreadable`.
2. A refused reload leaves what was there.
3. No plugin asks for the interfaces, and neither the interface component nor the shared code names a feature.
4. A label holds nothing that can change while the object exists, and no line is there twice.
5. Two engines on one interface have a state each.

The rest of this section is what the research for this spec found in the code of today. Child 3 starts from it, and checks it again.

| Who | Gives |
|-----|-------|
| The interface component | The list of all interfaces, once. It has the objects of the subject `traffic` of child 1: each interface of the configuration, each unit with a `vlan-id`, and each device of the system that no configured interface stands for. With each object come its labels, `interface` and `unit`, and the names that mean it |
| The plugin | Only what its configuration names, under the name that stands there, with the state |
| The declaration of the subject | That the daemon fills in the rest, and the closed list of each further label that names an object, such as `family` |
| The plugin host | Which plugins the configuration asks for |

So no plugin asks for the interfaces, the interface component does not know that OSPF exists, and no shared code names a feature. Child 1 does not need it, because its own component knows both halves.

**The state of an interface that the plugin did not name.** `complete` is the word with which a plugin says that it has given every object of a subject. In `metrics-publish` it is the field of child 1. Inside the daemon, the first `Reconcile` of the subject says it.

| The plugin that owns the subject | The daemon shows |
|----------------------------------|------------------|
| The configuration does not ask for it, also not the written one when the start left something out | `not-configured` |
| The start left it out, such as a feature that VPP cannot do, or nobody can tell | `unreadable` |
| Ze refused the written configuration whole and runs an earlier one | What the earlier one says, because that is the configuration of this Ze. `ze show doctor` reports the refused one |
| The configuration asks for it, and it has not said `complete`. It did not start yet, it failed to start, or Ze started without it | `unreadable` |
| It said `complete` | `not-configured`. When the start left out a part of what the configuration asks of it, `unreadable`, because it can have missed this interface |
| It said `complete`, and then it died or Ze gave up on it | `not-configured` still, because the configuration is the same. Each interface that it named is `unreadable` (child 1) |
| It is started again after it said `complete` | What was there, until the new process says `complete` itself |
| Ze accepted a commit while no process of it ran | `unreadable`, until a new process says `complete`. Nobody can tell what the commit means for it. This is a guard: a reload first starts each plugin that is down and is refused when one does not start (`restartDownPluginsForReload`), so only a plugin that dies late in the reload gets here |
| It said `complete`, and the daemon refused one of its objects at the limit of series | `unreadable` for each interface that it did not name. So a refused object cancels `complete` |
| A reload starts it for the first time, and the commit is not accepted yet | `unreadable` until it says `complete`. A refused commit brings back what was there |
| An accepted commit drops it from the configuration | `not-configured` |
| This build does not have the feature | No line, because nothing declares the subject |
| It is a program of a third party | No line until the program has declared the subject, then as above |

A plugin says `complete` for each subject that it declares, also with no object at all. Without that, a plugin that runs only because another one needs it would leave every interface `unreadable`.

**How the daemon knows that the configuration asks for a plugin.** The declaration of a subject names its owner by the name of the registration. The plugin host tells the shared code, by the same name, which plugins are asked for. Two blocks can run one registration, and it is asked for as long as one of them is there.

`Asks` in `internal/component/plugin/runningconfig` answers the question for the health rows already, from the running configuration and, when the start left something out, from the written one. When nobody can tell, it answers yes, which gives `unreadable` here. A component asks it with a test of its own, and the registration of a plugin names the parts of the configuration that it serves. Child 3 starts from there, and not from a list of its own. What else is known, and where:

| Where | What is known there |
|-------|---------------------|
| `runPluginStartup` in `internal/component/plugin/server/startup.go`, after `startupSelectedPhases` and before the first plugin starts | Every plugin that the running configuration selects at the start. Not what the start left out, and not the plugins for an address family that no plugin claimed, which come in a later phase |
| `ProcessManager.StartAll` | Plugins that start at boot before the whole configuration was read |
| `ProcessManager.StartMore` | Each plugin that comes later, by a reload or for an address family |
| `ProcessManager.Unconfigure` | That a plugin left, or that a refused reload takes back its start. In the second case it runs before `RestoreStopped`, and no scrape may see `not-configured` between the two |
| `ProcessManager.RestoreStopped` | That a refused reload put back a plugin that was down. `HeldDown`, which child 1 extends, also saves whether the plugin had said `complete` |
| `finishRemovalScope` in `internal/component/plugin/server/startup_removal.go`, when the reload was accepted | Which plugins are asked for and have no process. Their `complete` no longer counts |

The process manager alone is not enough. It gets the plugins one phase at a time, interfaces first and OSPF later. Between the two it does not know OSPF, and every OSPF interface would show `not-configured`.

**Which object a name means.** The name in a protocol block need not be a configured interface:

| The plugin names | The object |
|------------------|------------|
| `wan0`, a configured interface | `interface="wan0"` |
| `wan0.100`, the unit of `wan0` with `vlan-id 100` | `interface="wan0"` and the name of that unit in `unit` |
| `eth0`, the device that `wan0` stands for | The one of `wan0` |
| A name that the list does not have, such as a card that is missing and that the configuration of the interfaces does not have | The name joins the list of interfaces for as long as a plugin names it. So `traffic` and `link` say `missing` for it, and every other feature says its state too |
| A second name of an interface that it has named already | No second object, and one WARN line. Two equal lines would make the whole scrape fail |

**Which labels.** An object that the daemon fills in has only labels that the list gives or that the declaration lists. So the OSPF state has `interface`, `unit` and `family`, with one object for each of the five families. It has no `network_instance`. An interface has one name in the whole configuration (`refuseDuplicateInterfaceNames`), so the label tells nothing apart. A commit can also move the interface to another network instance, and a label never holds what can change while the object exists.

One label can come from the plugin alone. OSPFv2 can run several instances on one interface (RFC 6549, the leaf-list `instance-id`), and each one has an engine of its own. One state cannot stand for two engines. So each value other than 0 is one more object, with the label `instance_id`, beside the object of the interface and never in its place. The object without that label is instance 0, and it is always there. OSPFv3 has one engine for each family and needs no such label.

**What is no interface.** A virtual link has a name that OSPF makes, `*vlink-` and more. Its state and its numbers go under the target `virtual_link`. A packet from an interface that Ze does not know is counted for the network instance.

The mechanism is not for interfaces only. A network instance that runs no OSPF has to say so too, and the interface component knows all of them (child 1 declares their state). The child that first needs the list of another target gives it in the same way.

### What is still open, by child

These are questions of the list of names that the ruling does not answer. Each child settles them in its own design, and puts to Thomas only what remains.

| Child | Question |
|-------|----------|
| 2 | `ze_peer_state` has two subjects, `session` and `lifecycle`, that overlap. One could do |
| 2 | Which transitions of a session are worth a counter |
| 2 | Whether the number of the AS is wanted as a value |
| 2 | The names `ze_peer_family_*` exist only because one name had one list of labels. The shared code allows `ze_peer_routes` with and without a family |
| 2 | Whether the BGP state is on a network instance that runs no BGP. If so, child 2 builds the list for the target `network_instance`, and child 3 extends it to the interfaces |
| 3 | Which subjects OSPF and IS-IS keep on an interface. The list gives 14 of them numbers and no state, such as `ospf-bfd`. One more state of OSPF is at least 15 lines on every interface, so most numbers belong under `ospf` and `isis` |
| 3 | Whether an interface that runs no OSPF has the states for each of the five families (75 lines, R-2), or one set of states that names no family (15 lines), which gives way to the families when the configuration turns OSPF on there. The text above describes the first. Thomas decides, with the time of a scrape that child 1 measured |
| 3 | Where the number of IS-IS neighbors of a network instance goes, since an interface no longer names its instance. OSPF has it for each area |
| 5 | Whether the numbers for each shard of the Loc-RIB are for an operator, or go |
| 5 | BFD and RSVP-TE name no session and no tunnel, so no metric says which one is down |

The buckets of a histogram are no question any more: they belong to the subject.

One subject of the list has two lists of labels under one `about`: `ze_service_responses_total` with `about="requests"`. Child 5 gives each of the two an `about` of its own.

## Required Reading

### Architecture Docs
- [ ] `plan/records/ruling-metric-series-always-present.md` - the rule and the four answers
  → Decision: the Netdata-compatible metrics do not change.
  → Decision: no value "per second" beside a total, and no sub-code of a BGP notification.
- [ ] `docs/plugin-development/metrics.md` - the form
  → Constraint: a label holds only names that Ze or its configuration lists.
  → Constraint: a number and its state have the same `about`.
- [ ] `ai/doors/system.md` - registration, process boundary
  → Constraint: no central list that each feature edits.
- [ ] `docs/architecture/ospf/ospf-ext-12-multi-instance.md` and `docs/architecture/ospf/ospf-ext-15-multi-af.md` - the engines of OSPF
  → Constraint: one OSPFv2 engine for each Instance ID, and one OSPFv3 engine for each address family.
- [ ] `docs/architecture/iface/logical-name-resolution.md` - what a name of an interface means
  → Constraint: a protocol block names an interface, a unit as `<interface>.<vlan-id>`, or a device.

**Key insights:**
- The shared code of child 1 is the only mechanism. A child that needs more extends it.
- A plugin that did not start can say nothing. So the daemon, and not the plugin, says what is known about the interfaces that it did not name.
- The list of old names is at once the work list and the exception list of the check.

## Current Behavior (MANDATORY)

**Source files read:** each child reads its own. For the shared part, child 1 names them.
- [ ] `internal/core/metrics/metrics.go` - the registry that every metric goes through today
- [ ] `internal/component/plugin/server/startup.go` - `runPluginStartup` selects the plugins of the configuration first and starts them in phases. A phase reaches the process manager only when it starts
- [ ] `internal/component/plugin/process/manager.go` - `ConfiguredConfigs` keeps a plugin that died or was given up. `RegistrationOf` gives the registration of an endpoint
- [ ] `internal/component/iface/resolve.go` - `selectedDeviceFor` takes a name as a unit, then by its MAC, then by its `os-name`, and last as a device
- [ ] `internal/plugins/ospf/multi_instance.go` - one engine for each Instance ID, and no metric of an interface that tells them apart
- [ ] `internal/plugins/ospf/virtual_link.go` - `startVirtualInterface` runs a virtual link as an interface with a name that OSPF makes, with the metrics of the interfaces

**Behavior to preserve:** the Netdata-compatible metrics, and every answer of Ze that is not a metric.

**Behavior to change:** the 575 names and the time at which each one exists.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Push-model registry | `internal/core/metrics/metrics.go` `Registry` | Creates a metric by name | Extends, in child 1. The table there has each mechanism and what it lacks |
| The word that a plugin has sent all objects | `plan/release/fixes/spec-metrics-one-form-1-interfaces.md`, "A plugin in its own process", `complete` | Child 1 removes with it the objects that left while the plugin was dead | Extends, in child 3: it also tells `not-configured` from `unreadable` |
| The plugins that the configuration asks for | `internal/component/plugin/server/startup.go` `startupSelectedPhases`, `internal/component/plugin/process/manager.go` `ConfiguredConfigs` | The first knows all of them at the start, the second from the phase of each one on | Extends, in child 3: both tell the shared code, which imports neither |
| Whether the configuration asks for a component | `internal/component/plugin/runningconfig/runningconfig.go` `Asks` | Judges the running configuration, and the written one when the start left something out | Extends, in child 3: it decides between `not-configured` and `unreadable` for a plugin that said nothing |
| The names of an interface | `internal/component/iface/resolve.go` `selectedDeviceFor` | Finds the device of a name | Extends, in child 3: the list of interfaces carries the same names, in the same order of choice |
| Helpers for series in single packages | `gaugeVecTracker` (OSPF), `setGaugeSeries` (IKE), `sessionCounts` (BFD), `heldGauge` (DHCP), and the sets in the RIB, the interfaces and VPP | Each remembers its own series | Replaced, each by its child |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/plugin-development/metrics.md` | Design decisions | owner rule | "An object that exists has every metric of its kind, always." | agrees | The state of each feature is on every interface, also when the plugin of that feature did not start. "Not configured" and "could not be read" stay two states: the daemon shows the first only when it knows it ("An interface that a plugin does not name") |
| `docs/plugin-development/metrics.md` | Design decisions | owner rule | "Every metric of Ze's own has one form" | agrees | Each new name of the list has a target and an `about`. Ze itself, the host and VPP are targets that there is only one of, so their names have no "which one", as "Naming Policy" says. Where a row breaks a rule of the form, its child settles it ("The children") |
| `docs/plugin-development/metrics.md` | Naming Policy | the states of a plugin rest on it | "3. Every set of states has `unreadable`, and `not-configured` where the subject is optional." | agrees | The table of states uses exactly these two for an interface that the plugin did not name |
| `docs/plugin-development/metrics.md` | Naming Policy | the work of each child rests on it | "4. A state says whether a number can be trusted. Both have the same word in `about`: when" | agrees | Each child gives a subject of the list its state, or moves its numbers under a subject that has one |
| `docs/architecture/ike/ipsec-dataplane-inspection.md` | Decision: a gauge with no readable kernel publishes no series | child 3 changes it | "A dataplane nobody could read publishes NO series, and every series an earlier" | departs | The ruling of 1 January 2027 is later and says it: "could not be read" is a state of its own, never 0 and never an absent metric. The reason of the page, that 0 must not mean "nobody asked", still holds, and the state `unreadable` serves it |
| `docs/architecture/ike/ipsec-10-cli-diag.md` | Decisions | child 3 changes it | "observation the engine changed across, each delete every series and set none." | departs | The same two gauges and the same reason |
| `docs/architecture/ospf/ospfv3-3-ipv6-transport.md` | Decisions | child 3 changes it | "get-or-create by name, so the two transports share one series and the" | departs | The ruling gives each situation a value of its own. Two engines on one interface write one series today, and the last one wins. Each gets its own object, told apart by `family`. That OSPFv3 is the same OSPF for an operator still holds: both stand under `about="ospf"` |
| `docs/architecture/ospf/ospf-13-cli-diag-interop.md` | Decisions | child 3 changes it | "recording registry.** Every engine-registered metric is `ze_ospf_*` (never" | departs | The form puts the target in the name and OSPF in `about`. The declaration of a subject is checked at the start of Ze, and for every subject (`TestEverySubjectHasTheForm`) |
| `docs/architecture/container/operator-surface.md` | State metrics (Table M-1) | child 5 changes it | "`1` when health status is `healthy`, `0` when `health-check` is configured and status is `starting`, `unhealthy`, or not running (deleted on container or `health-check` removal)" | departs | The ruling gives a container without `health-check` the state `not-configured`, and each situation a value of its own. Only the numbers of the checks go with `health-check` |
| `docs/research/vpp-deployment-reference.md` | Runtime statistics | child 4 changes it | "sets its own `ze_vpp_stats_group_up{group}` to `0`, clears its labeled series," | departs | The ruling: a failure changes only a value. The metrics of the group stay, and their state is `unreadable` |
| `docs/architecture/ospf/ospf-3-ip-transport.md` | Decisions | child 3 changes it | "packages. All `ze_ospf_*` transport and engine metrics carry the" | departs | The metrics of an interface lose `network_instance`. A commit can move an interface to another network instance, and the ruling forbids a label that changes while the object exists. The metrics of a network instance keep it, as their target |
| `docs/architecture/isis/isis-3-l2-transport.md` | Owned metrics | child 3 changes it | "layer. Each series carries `network_instance` (`default` for the default" | departs | The same, for the three counters of an interface |
| `docs/architecture/isis/isis-5-adjacency.md` | Owned metrics | child 3 changes it | "`network_instance` (`default` or the VRF name), track published `(level, interface)`" | departs | The same, for the neighbors of an interface. Where their number for a network instance goes is open, for child 3 |
| `docs/architecture/isis/isis-10-auth.md` | Owned metric | child 3 changes it | "`ze_isis_auth_failures_total{level,interface,network_instance}`." | departs | The same |
| `docs/architecture/behavior/fsm.md` | States | child 2 changes it | "Prometheus publishes the RFC 4273 numbers in `ze_peer_fsm_state`. The gauge" | departs | The form forbids a number code for a state. Each state of the session gets its line with its own word. The numbers of RFC 4273 stay in the table of that page, and no RFC asks for them in Prometheus |
| `docs/architecture/isis/isis-13-cli-diag-interop.md` | Decision: assert the metrics, do not register them | child 3 changes it | "and asserts the exact canonical name and label set, that none is a bare `isis_*`," | departs | The form puts the target in the name and IS-IS in `about`. Ze checks the form of each subject when it starts. That each subsystem registers what it produces still holds |
| `docs/architecture/ospf/ospf-ext-14-debug-introspection.md` | Decisions | child 3 changes it | "the v6 series cannot sit under a v4-only namespace guard. No existing series" | departs | The guard goes with the names, so the debug metrics are declared as every other subject |
| `docs/architecture/ike/ipsec-10-cli-diag.md` | Decisions | child 3 changes it | "held in engine memory and it resets when the engine restarts. A true counter" | departs | The shared code of child 1 makes a counter from a total that can start again at 0, so the number for a tunnel goes on when the engine starts again |
| `docs/architecture/ike/ipsec-10-cli-diag.md` | Decisions | child 3 changes it | "config tree holds no lease. With no engine running each reports nothing." | departs | For the metric only. A pool of the configuration keeps its number of leases, and its state says `unreadable` while no engine runs. The doctor check still reports nothing then |
| `docs/architecture/traffic/traffic-usage.md` | Byte totals are gauges | child 5 changes it | "Absolute byte totals use `GaugeVec.Set`, not a counter. Ze's `Counter` has no" | departs | The reason goes with child 1: its shared code takes readings of a total, and makes a counter of what each one gained |
| `docs/architecture/traffic/traffic-usage.md` | Build and review traps | child 5 changes it | "- Drop an interface's metric series on detach, not only through the stale" | departs | Only a detach because the configuration turned the feature off, or the interface left, takes the series away. After any other detach they stay, and the state of the interface for `about="traffic-usage"` says why. The maps that start fresh are no fault for a total that Ze adds up |
| `docs/architecture/host/observability.md` | Traps | child 5 keeps it | "- **ECC counters are exported as gauges, not Prometheus counters.** The value" | agrees | An error of the memory from before the start of Ze has to be seen. So `ze_host_errors` is a gauge with the count of the machine, and no total of Ze |
| `docs/architecture/host/observability.md` | Traps | child 5 changes it | "- **The NIC carrier gauge is 1.0 or 0.0.** Prometheus has no boolean type." | departs | The form shows each state as a line with its word. 0 is a card that is down, one that is turned off and one that could not be read today |
| `docs/architecture/diagnostics/production-diagnostics.md` | Dataplane drift (`show system drift`) | child 5 changes it | "Keeps the warning and the metrics for ten minutes, then clears them." | departs | For a plugin that the configuration no longer asks for, this stays. When the configuration still asks for it, its metrics stay too, with the state `unreadable` |
| `docs/architecture/container/operator-surface.md` | State metrics (Table M-1) | child 5 changes it | "Last exit code, or `128 + signal` (deleted when unset)" | departs | A container that never ended has the state `never` for `about="exit"`, and its number stays at 0 beside it |
| `docs/architecture/l2tp/l2tp-10-metrics.md` | Decisions | child 5 changes it | "**Names follow the `ze_<component>_*` convention.** The metric families are" | departs | The form of the ruling takes its place: the target in the name, and L2TP or RADIUS in the brackets |
| `docs/architecture/l2tp/l2tp-10-metrics.md` | Decisions | child 5 keeps it | "**A session metric names no session and no subscriber.** The byte and packet" | agrees | A subscriber is a name that nobody can know in advance, and the list has no name with one for L2TP |
| `docs/plugin-development/metrics.md` | Design decisions | owner rule | "The Netdata-compatible metrics keep the names and the labels of Netdata as they are" | agrees | No child touches them |
| `docs/plugin-development/metrics.md` | Design decisions | owner rule | "The first row above is narrowed for a feature that an object does not use." | agrees | The notes of the list that say otherwise do not hold |
| `docs/plugin-development/metrics.md` | Design decisions | owner rule | "The name from the configuration says which BGP peer a metric is about" | agrees | Child 2 |
| `docs/plugin-development/metrics.md` | Design decisions | owner rule | "A label holds only values that Ze or its configuration lists." | agrees | Child 2 drops the sub-code |
| `docs/plugin-development/metrics.md` | Design decisions | owner rule | "Ze publishes no value" | agrees | Child 1 drops the four rates |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The configuration, the system and the features, as child 1 describes.

### Transformation Path
1. As in child 1. The other children add subjects to it.
2. From child 3 on, the daemon fills in the interfaces that a plugin did not name:

```
 interface component --the list: labels and names-->+
 plugin host --the plugins that are asked for------>|  shared code      scrape
 OSPF plugin --its interfaces, and "complete"------>|  (fills in the  ------->  Prometheus
                                                    |   other ones)
```

An interface that is filled in costs no memory of its own. The scrape prints it from the list.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine ↔ Plugin | `metrics-publish`, as child 1 extends it. Child 3 adds to a declaration that the daemon fills in the rest, and for which labels | No |

### Changed-Wire Census

**Search evidence:** the umbrella changes no wire itself. Child 1 changes `metrics-publish` and has its census. The text of the scrape changes with each child, and each child has the census of its own names.

### Integration Points
- The shared code of child 1 in `internal/core/metrics` - each later child declares its subjects there from its own package
- `runPluginStartup`, `ProcessManager.StartMore`, `StartAll`, `Unconfigure` and `RestoreStopped`, and `finishRemovalScope` - tell the shared code which plugins are asked for, in child 3
- The places in `internal/component/iface` where child 1 gives the objects of `traffic` - give the list of interfaces too, so the list changes in the same step as those objects

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No duplicated functionality (extends existing, does not recreate) | Yes | One shared code, and every helper of a single package goes |
| Registration over hardcoding, inbound | Yes | Each feature declares its own subjects. The daemon finds the plugin of a subject by the owner in the declaration, and names no feature |
| No unintended coupling (components stay isolated) | Yes | The interface component, the plugin host and the plugin each tell the shared code what they know. None of them imports another for it |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The 252 metrics whose function was not read have the fault that the review gives them | The review saw the line that writes each, and its registration | A child does more or less work | Each child reads the function | unvalidated |
| A-2 | The list of names is complete | The review matched the registrations by pattern, and one by hand | A metric is left out | The first run of `./le arch metric-form report` in child 1 | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | The release comes while some children are not done, so an operator sees two forms | The list of names has rows | Each child is whole by itself. The rows that remain say what is left |
| R-2 | Large routers have many more lines. OSPF has two subjects with states on an interface, `ospf` with 10 and `ospf-ldp-sync` with 5. For five families that is 75 lines on every interface, also where OSPF does not run: 75,000 for 1,000 interfaces, more than the lines that child 1 has for them. The 71 numbers for each family come on top only where OSPF runs | The cost that child 3 measures | The states are what the ruling asks for. An interface that is filled in needs no memory. Child 3 keeps the number of subjects small, and measures a scrape of 1,000 interfaces before it adds one |
| R-4 | A plugin never says `complete` for a subject, and every interface stays `unreadable` | The functional test of a router where the plugin runs without an interface | Each plugin says it for each subject that it declares, also with no object |
| R-3 | Other sessions add metrics in the old form before the check exists | A name without a row at the first `report` | Child 1 builds the check in its third phase |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Monitoring only |
| How is it reverted? | One revert for each commit of a child |
| Who else touches this path? | Every session that adds a metric. The check tells it |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A scrape of a running Ze | → | the subjects of every child | `TestEverySubjectHasTheForm` of child 1 covers each later one with no edit |
| A configuration with OSPF on one interface of three, and a scrape | → | the list of interfaces, the owner that is asked for, `complete` | `ospf-metrics-every-interface.ci`, in child 3 |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | All children are done | Every metric of a scrape is in the one form, and the list of names is gone | The Netdata-compatible metrics and the `go_` and `process_` ones, which are not of Ze's own, and those of a plugin of another author |
| AC-2 | An object of any child fails | Its metrics are in the scrape before, during and after, and its state names the failure | The lists that nobody can know in advance, such as client addresses. Their series come with the client |
| AC-3 | The same configuration is loaded by a Ze that ran for a while and by a fresh one | Both show the same set of series | Devices of the system that one of them has and the other has not, and the lists that nobody can know in advance (AC-2) |
| AC-4 | An operator copies any alert of the guides | The alert names a metric that Ze has, and fires for the fault that it describes | Alerts on Netdata-compatible metrics, which do not change |
| AC-5 | OSPF is configured on `wan0`, and its plugin did not start yet or failed to start | `ze_interface_state` with `about="ospf"` shows `unreadable` for every interface. No interface shows `not-configured` | A build without OSPF has no such line |
| AC-6 | The configuration has no OSPF, or a commit that drops it was accepted | Every interface shows `not-configured`, and no number of OSPF is there | The other subjects of each interface do not change |
| AC-7 | OSPF runs on `wan0.100`, the unit `voice` of `wan0`, and on no other interface | The state of OSPF stands on `interface="wan0",unit="voice"`. `wan0` without a unit and every other interface show `not-configured`. No line has `network_instance` | The metrics of a network instance, where that label is the target |
| AC-8 | One interface runs OSPFv2 with the values 0 and 5 of `instance-id`, and OSPFv3 | Each engine has its own state and numbers: `family="ipv4"`, the same with `instance_id="5"`, and the family of OSPFv3 | The first one is there on every interface |
| AC-9 | The written configuration asks for a feature, and the start of Ze left it out of the running one | Each interface shows `unreadable` for it, and none shows `not-configured` | After a commit that removes the feature is accepted, each one shows `not-configured` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestEverySubjectHasTheForm` | AC-1, from child 1 on | |
| `TestStateOfAnInterfaceNobodyNamed` | AC-5, AC-6 and AC-9, one case for each row of the table of states. In child 3 | |
| `TestOwnerIsAskedForBeforeItsPhase` | AC-5: between the phase of the interfaces and the phase of OSPF, no interface is `not-configured`. In child 3 | |
| `TestNameOfAPluginFindsTheInterface` | AC-7, one case for each row of the table of names. In child 3 | |
| `TestTwoOSPFEnginesOnOneInterface` | AC-8. In child 3 | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| One scenario for each failure, in each child | `test/plugin/` and the suites of the child | The metrics before, during and after | |
| `ospf-metrics-every-interface`, in child 3 | `test/plugin/` | OSPF on one interface of three: before OSPF runs, while it runs, after it was given up, and after a reload without OSPF | |

Run with `./le test unit pkg path internal/core/metrics/` and `./le test functional plugin`.

## Subsystems changed
- `docs/plugin-development` - the list of names. The umbrella changes no code: each child names its own directories

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 14 | Prometheus counters added/changed? | Yes | `docs/plugin-development/metrics.md`. Child 5 removes "Names From Before the Form", the old tables and the list |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/monitoring.md` and the page of each feature | The names and the alerts | each child |

## Design presentation

### What changes

An operator can alert on every metric of Ze, because it is there as long as the thing that it describes. Its name follows from what the operator knows: the kind of thing, the kind of data, and in the brackets which one, and about what. A state says in a word what the situation is, "could not be read" included.

It comes in five steps, and each one is whole by itself: interfaces, BGP, IPsec with OSPF and IS-IS, VPP, and the rest. A check refuses new metrics in another form from the first step on.

### Before and after

1. A BGP peer goes down. Before, `ze_rib_routes_in` of that peer is gone. After, its number of routes is 0, and the state of its session says why.
2. The IPsec engine stops. Before, `ze_ipsec_tunnel_up` stays 1. After, the state of the tunnel is `stopped`.
3. Ze gives up on a plugin. Before, `ze_plugin_status` is gone. After, its state is `disabled`.
4. OSPF is configured on `wan0`, and its plugin does not start. Before, no metric says so. After, `ze_interface_state{about="ospf",family="ipv4",interface="wan0",state="unreadable"}` is 1. On a router without OSPF, `state="not-configured"` is 1 in its place.

Child 1 shows the text of a scrape for the interfaces.

What it costs: the state of a feature is on every interface, also where the feature does not run. For OSPF that is 75 lines on each interface, because OSPF has five address families. 1,000 interfaces have 75,000 lines for it.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| All 575 in one change | Nobody can review it, and a fault in one place holds back the rest |
| Old and new names side by side for a time | Nothing is released, so nobody needs the old ones |
| A spec for each child now | Their design depends on the shared code as it is built |
| A plugin asks for the list of interfaces and gives the state of all of them | A plugin that did not start says nothing, and each plugin would repeat the same work |
| `not-configured` for each interface that no plugin named, without a look at the plugin | A plugin that failed to start would read as one that nobody configured |
| `network_instance` on the metrics of an interface, filled in from the list | The label changes when a commit moves the interface |

### Documents departed from

The reason for all is the ruling of 1 January 2027, which is later than each of these texts. For 1, 2, 4 and 5: a state of its own says "could not be read" or "not configured", and an absent metric says nothing. For 3 and 10 to 14: one form for every name, and a value of its own for each situation. For 15 and 17: the shared code makes a counter from a total that can start again at 0. For 16, 18, 19 and 21: a failure or a thing that did not happen yet has a state, and is no absent metric. For 20: a state is a word and no number. For 6 to 9: a label never holds what can change while the object exists.

1. **`docs/architecture/ike/ipsec-dataplane-inspection.md`**, section `Decision: a gauge with no readable kernel publishes no series`. Before: "A dataplane nobody could read publishes NO series, and every series an earlier" pass published is deleted. After: the metrics of each tunnel stay, and the state for `about="ipsec-dataplane"` is `unreadable` when the kernel could not be read.
2. **`docs/architecture/ike/ipsec-10-cli-diag.md`**, section `Decisions`. Before: an unreadable kernel, and an "observation the engine changed across, each delete every series and set none." After: both give `unreadable`, and nothing is deleted.
3. **`docs/architecture/ospf/ospfv3-3-ipv6-transport.md`**, section `Decisions`. Before: OSPFv2 and OSPFv3 "share one series", and the interface and the network instance tell the traffic apart. After: each engine has its own, told apart by `family`.
4. **`docs/architecture/container/operator-surface.md`**, section `State metrics (Table M-1)`. Before: the health of a container is "deleted on container or `health-check` removal", and its 0 stands for three situations. After: the state is there for each container, with `not-configured`, `not-running`, `starting` and `unhealthy` as states of their own. The numbers of the checks go with `health-check`.
5. **`docs/research/vpp-deployment-reference.md`**, section `Runtime statistics`. Before: a group that fails "clears its labeled series". After: its metrics stay, and their state is `unreadable`.
6. **`docs/architecture/ospf/ospf-3-ip-transport.md`**, section `Decisions`. Before: "All `ze_ospf_*` transport and engine metrics carry the `network_instance` label". After: the metrics of a network instance carry it, and those of an interface do not.
7. **`docs/architecture/isis/isis-3-l2-transport.md`**, section `Owned metrics`. Before: "Each series carries `network_instance`". After: only the number of open sockets does.
8. **`docs/architecture/isis/isis-5-adjacency.md`**, section `Owned metrics`. Before: both metrics carry `network_instance`. After: the neighbors of an interface do not.
9. **`docs/architecture/isis/isis-10-auth.md`**, section `Owned metric`. Before: `ze_isis_auth_failures_total{level,interface,network_instance}`. After: the drops of an interface, with the level and without the network instance.
10. **`docs/architecture/ospf/ospf-13-cli-diag-interop.md`**, section `Decisions`. Before: "Every engine-registered metric is `ze_ospf_*`" and declares `network_instance`. After: the name has the target, such as `ze_interface_state`, and `about="ospf"`. Ze checks the form of each subject when it starts.
11. **`docs/architecture/isis/isis-13-cli-diag-interop.md`**, section `Decision: assert the metrics, do not register them`. Before: a test wants the exact `ze_isis_*` names and labels. After: the same as for OSPF, with `about="isis"`.
12. **`docs/architecture/ospf/ospf-ext-14-debug-introspection.md`**, section `Decisions`. Before: the debug metrics of OSPFv3 register in a way of their own, because of the check of the names. After: they are declared as all others.
13. **`docs/architecture/l2tp/l2tp-10-metrics.md`**, section `Decisions`. Before: the names are `ze_l2tp_*` and `ze_radius_*`. After: the name has the target, and L2TP or RADIUS stands in the brackets.
14. **`docs/architecture/behavior/fsm.md`**, section `States`. Before: `ze_peer_fsm_state` is 6 for an established session. After: `ze_peer_state{about="session",state="established"}` is 1, and each other state is 0.
15. **`docs/architecture/ike/ipsec-10-cli-diag.md`**, section `Decisions`. Before: the number of new keys of a tunnel "is a gauge, not a counter". After: it is a counter, which goes on when the engine starts again.
16. **`docs/architecture/ike/ipsec-10-cli-diag.md`**, section `Decisions`. Before: the number of leases of a pool of addresses is absent while no engine runs. After: it stays, and the state of the pool says `unreadable`.
17. **`docs/architecture/traffic/traffic-usage.md`**, section `Byte totals are gauges`. Before: the octets for each address are gauges. After: they are counters of what Ze has counted.
18. **`docs/architecture/container/operator-surface.md`**, section `State metrics (Table M-1)`. Before: the last exit code is "deleted when unset". After: it is there from the start, and the state for `about="exit"` is `never` until the container ended once.
19. **`docs/architecture/traffic/traffic-usage.md`**, section `Build and review traps`. Before: every detach from an interface takes its series away. After: only one that the configuration asked for does.
20. **`docs/architecture/host/observability.md`**, section `Traps`. Before: the link of a card is 1 or 0. After: `ze_card_state{card="eth0",about="link",state="up"}` is 1, and the other states are 0.
21. **`docs/architecture/diagnostics/production-diagnostics.md`**, section `Dataplane drift`. Before: the metrics of a plugin that died go after ten minutes. After: they stay with the state `unreadable` while the configuration asks for the plugin.

### Choices for Thomas

none

## Implementation Steps

1. **Phase: child 1** -- `plan/release/fixes/spec-metrics-one-form-1-interfaces.md`
2. **Phase: child 2** -- write its spec, then build it
3. **Phase: child 3** -- the same. It builds the list of interfaces first, with the three tests of that part, and then converts its rows
4. **Phase: child 4** -- the same
5. **Phase: child 5** -- the same, after child 3. Then remove the list of names

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | The rows that a child removed are the ones it owns, and no other row went |
| Naming | One `about` has one meaning in all children |
| Correctness | No path shows `not-configured` for a plugin that the configuration asks for and that has not said `complete` |
| States | Each subject with numbers has a state under the same `about` |

## Known Limitations
- The metrics of a third-party plugin keep the names that their author gave them. The form is for the data of Ze's own.
- The test tool `chaos` has metrics of its own, outside the registry of Ze. They are not for an operator.

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1..AC-9 demonstrated by the children
- [ ] The list of names is gone

### TDD
- [ ] Tests written, in the children
- [ ] Tests FAIL (paste output), in the children
- [ ] Tests PASS (paste output), in the children

### Closure
- [ ] Remove this spec when child 5 is closed
