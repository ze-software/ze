# Plugin Metrics

Register metrics in the process that performs the work. Plugins whose engines
produce the observations use the existing `ConfigureMetrics` callback in the
`Registration` struct. Code that runs in the daemon independently of its plugin
process uses the deferred daemon hook described below.

<!-- source: internal/component/plugin/registry/registry.go -- Registration.ConfigureMetrics -->

## Implementation Pattern

A new metric is a subject ("How an Owner Writes One"). The pattern below is that of
the metrics that still wait for the form. Each plugin follows the same three steps,
as bgp-rib and bgp-gr do:

1. **Registration:** Set `ConfigureMetrics` in the `Registration` struct inside
   `init()`. The callback receives a typed `metrics.Registry`; no assertion is
   needed.

2. **Storage:** Declare a package-level `atomic.Pointer` holding a metrics struct.
   The struct contains the counters and gauges created from the registry.

3. **Usage:** At metric update points, load the pointer. If nil (metrics disabled),
   skip. Otherwise update the metric.

<!-- source: internal/component/bgp/plugins/rib/register.go -- ConfigureMetrics callback -->
<!-- source: internal/component/bgp/plugins/rib/rib.go -- ribMetrics struct, metricsPtr, SetMetricsRegistry -->

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| An object that exists has every metric of its kind, always. The value changes, and never the set of series. Each situation has a value of its own, "not configured", "missing" and "could not be read" among them. A series goes only when its object leaves the configuration or the system. The wording is the main session's | A series that appears or goes with the state of its object or with a feature that the object does not use; an absent series that stands for a situation; one value for two situations; a label whose value changes while the object exists | plan/records/ruling-metric-series-always-present.md | 2027-01-01 |
| Every metric of Ze's own has one form: `ze_<target>_<type>{<target>="<which one>", about="<subject>", <detail>="<option>"}`. What a target has in common is told apart inside the brackets, and not by another name. He approved the form and its rules as "Naming Policy" states them. The wording is the main session's | A name for each state, direction or subject of one target; a number code for a state; two units under one name; a word in the brackets that the configuration calls something else | plan/records/ruling-metric-series-always-present.md | 2027-01-01 |
| The Netdata-compatible metrics keep the names and the labels of Netdata as they are, because products that read Netdata's data read Ze's too. The form is for the data of Ze's own | Renaming or relabelling a Netdata-compatible metric to fit the form, or adding a label to one | plan/records/ruling-metric-series-always-present.md | 2027-01-01 |
| The first row above is narrowed for a feature that an object does not use. The object has the state of that feature, which says "not configured". The numbers of the feature appear at 0 when the configuration turns it on for that object, and go when it turns it off. Thomas agreed to it when he was shown that the first row gives about 20,000 values to 100 interfaces that use neither OSPF nor IS-IS. The wording is the main session's | A number that appears with its first event, or that goes with a failure; an absent state for a feature that the object does not use | plan/records/ruling-metric-series-always-present.md | 2027-01-01 |
| The name from the configuration says which BGP peer a metric is about, beside its network instance. The wording is the main session's | The address of a peer, which can change while the peer exists, as the label that names it | plan/records/ruling-metric-series-always-present.md | 2027-01-01 |
| A label holds only values that Ze or its configuration lists. The sub-code of a BGP notification, which the peer sends, is not a label. The wording is the main session's | A label whose values another router chooses | plan/records/ruling-metric-series-always-present.md | 2027-01-01 |
| Ze publishes no value "per second" beside a total, because Prometheus works it out from the total. The wording is the main session's | A rate that repeats a total that Ze publishes | plan/records/ruling-metric-series-always-present.md | 2027-01-01 |

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| A collector of `client_golang` that describes no metric is unchecked: `Registry.Register` compares its label names and its help text with no other collector, and `Gather` checks no descriptor for it, so two lists of labels can stand under one name. | vendor/github.com/prometheus/client_golang/prometheus/registry.go Registry.Register, vendor/github.com/prometheus/client_golang/prometheus/registry.go Registry.Gather | verified: read both functions in the vendored source | 2027-01-01 |
| For every collector, an unchecked one included, `client_golang` demands one help text and one kind for all metrics under a name, and refuses a second metric with the same name and the same labels. `Gather` then returns an error. | vendor/github.com/prometheus/client_golang/prometheus/registry.go processMetric, vendor/github.com/prometheus/client_golang/prometheus/registry.go checkMetricConsistency | verified: read both functions in the vendored source | 2027-01-01 |
| `Gather` of `client_golang` takes the metrics of a collector from a channel that holds 1,000, and reads the value of each when it takes it out, so a value can change after the collector handed the metric over. | vendor/github.com/prometheus/client_golang/prometheus/registry.go capMetricChan, vendor/github.com/prometheus/client_golang/prometheus/registry.go processMetric | verified: read both in the vendored source | 2027-01-01 |
| The page on functions of Prometheus says of `rate()` and `increase()` that breaks in monotonicity, such as counter resets due to target restarts, are automatically adjusted for. | https://prometheus.io/docs/prometheus/latest/querying/functions/ as-read-2027-01-01 rate | verified: the page was fetched and the sentence read | 2027-01-01 |
| The data model page of Prometheus says that labels with an empty label value are considered equivalent to labels that do not exist. | https://prometheus.io/docs/concepts/data_model/ as-read-2027-01-01 labels | verified: the page was fetched and the sentence read | 2027-01-01 |
| The default of `scrape_timeout` of Prometheus is 10 seconds. | https://prometheus.io/docs/prometheus/latest/configuration/configuration/ as-read-2027-01-01 scrape_timeout | verified: the page was fetched and the default read | 2027-01-01 |

## A Series Is Always Present

Somebody who watches a metric has to see it change. So give each object all its
series when it enters the configuration, before anything is known about it, and
take them away only when the object goes. An interface that does not use DHCP
has the DHCP state too, and it says that DHCP is not configured.

The numbers of a feature, such as its packets and its errors, belong to the
feature on that object. They appear at 0 when the configuration turns the
feature on there, before the first event, and go when it turns it off. A
failure, a missing card or a restart of the feature changes only their value.

Show a state as one series for each state that is possible. All of them are
present: 1 for the one that holds, 0 for the others. A subject stores one value
for the whole set, so each scrape shows exactly one that holds ("How an Owner
Writes One"). A set that is written as one gauge for each state changes one after
the other, and a scrape that falls into a change can see two that hold, or none.

Never put the state in a label of a single series. When the state changes, that
series stops and another one starts, and an alert on the first one never fires.
Never write 0 for something that could not be read.

When the object goes, its series go too. The test is a reboot: at any time Ze
shows the series that a fresh start would show. An interface in the
configuration keeps its series while its card is missing, because a fresh start
has them. A peer that was removed takes its series with it.

Metrics written before 1 January 2027 do not all follow this.

## Naming Policy

Every metric of Ze's own answers five questions, in one form:

```
ze_<target>_<type>{<target>="<which one>", about="<subject>", <detail>="<option>"}  <value>
```

| Part | Question | Examples |
|------|----------|----------|
| target | What kind of thing is it? Name what an operator knows, and not the plugin that holds the code | `interface`, `peer`, `tunnel`, `plugin` |
| type | What kind of data is it? `state`, or the unit of a number | `state`, `bytes_total`, `routes`, `seconds` |
| which one | Which of them? | `interface="wan0"` |
| about | Which subject of the target? | `about="dhcp"`, `about="session"` |
| detail | Which state, direction or other option? | `state="missing"`, `direction="in"` |

There are two kinds. A **state** has one series for each possible state, and exactly one of
them is 1:

```
ze_interface_state{interface="wan0",about="dhcp",state="not-configured"} 0
ze_interface_state{interface="wan0",about="dhcp",state="disabled"} 0
ze_interface_state{interface="wan0",about="dhcp",state="waiting"} 0
ze_interface_state{interface="wan0",about="dhcp",state="present"} 0
ze_interface_state{interface="wan0",about="dhcp",state="missing"} 1
ze_interface_state{interface="wan0",about="dhcp",state="unreadable"} 0
```

A **number** has one unit for each name:

```
ze_interface_bytes_total{interface="wan0",about="traffic",direction="in"} 812345
ze_interface_bytes_total{interface="wan0",about="traffic",direction="out"} 99120
```

The rules:

1. Everything is there from the start. The states of a target appear with it and go with it. The
   numbers of a feature do so with the configuration of that feature ("A Series Is Always
   Present").
2. The brackets hold names, and never something that changes. What changes is the value.
3. Every set of states has `unreadable`, and `not-configured` where the subject is optional.
4. A state says whether a number can be trusted. Both have the same word in `about`: when
   `about="traffic"` is `unreadable` in `ze_interface_state`, the bytes of that interface are
   not to be trusted. Something that is not configured has its state and no number.
5. One name has one unit, because Prometheus adds up what stands under a name. A number that
   only rises ends in `_total`, and holds what Ze counted. A count of the machine that has to
   show what happened before Ze started, such as the errors of the memory, is a gauge and has no
   `_total`.
6. The words are those of the configuration. `network instance red` is `network_instance="red"`.
7. The brackets hold no free text. The reason for a fault belongs in `ze show doctor`: each new
   text would be a new series.

Prometheus sorts the brackets by name when it shows them, so their order here is for the reader
of this page.

Three kinds of data cannot follow all of it:

- A thing that there is only one of has no "which one", because there is nothing to tell apart.
  Ze itself is such a target, and its word is `daemon`:
  `ze_daemon_applies_total{about="interfaces",result="started"}`.
- The Netdata-compatible OS metrics keep Netdata's names and labels, always (below). Whether Ze
  could read a group of them belongs in a metric of Ze's own beside them.
- A list that nobody can know in advance, such as the traffic of each client address, gets its
  series as the clients appear.

### How an Owner Writes One

A **subject** is one `about` of one target, such as the traffic of an interface. Its owner
declares it once, in a package variable, with `metrics.MustDeclareSubject`. The declaration
has the target, the labels that name one object, the list of states, the numbers with their
options, and the name under which the owner is registered. The shared code builds the names
and the help texts from it, and a declaration outside the form stops the start of Ze. The
daemon shows every subject that it has linked, so an owner binds no registry.

The objects follow the configuration in two steps, because a commit that works in one plugin
can still be refused by another:

| Moment | Call | What it does |
|--------|------|--------------|
| A configuration was applied at a start | `Reconcile` with every object of the configuration | The objects are those. Call it also when there is none: it says that the owner has spoken |
| The owner has applied its part of a reload | `Extend` with every object of the new configuration | Adds what is new and takes nothing away. Do it before something starts that writes to an object |
| The last open reload ended, accepted or refused (`OnConfigComplete`) | `Reconcile` with the objects of the configuration that Ze publishes then | Takes away what an accepted reload dropped, or what a refused one had added |

An object that stays keeps its state and its numbers in each step. A new one is `unreadable`,
with its numbers at 0. Each object comes with its use: off, disabled or on. The states
`not-configured` and `disabled` follow from the use. The code that knows another state sets
it with `SetState`.

An owner that reads the system at intervals also finds devices that the configuration does
not have. It calls `StartListing` before it asks the system, and `Listing.Reconcile` with
those devices after that. An answer of false says that a commit came in between, and then the
owner writes nothing from that listing. When the system does not answer, it calls
`MarkUnreadable`. `FreshFor` in the declaration says how long a listing can be trusted, for
one that never returns.

One listing can serve several subjects. The owner then starts one `Listing` for each of them
before it asks the system, and writes only when each `Listing.Reconcile` answered true.

An event can name a device before a listing has it. `AddDevice` adds that one device and
answers whether it was new. A listing that runs at that moment then writes nothing, because it
can lack the device. Where the name in the event can be that of a configured object, leave the
device to the next listing, or it stands there twice.

`extendMetricObjects`, `settleMetricObjects`, `interfaceListing.publish` and `noteLinkDevice`
of the interfaces are the model.
<!-- source: internal/core/metrics/subject_declare.go -- SubjectDeclaration, MustDeclareSubject -->
<!-- source: internal/core/metrics/subject_objects.go -- Subject.Extend, Subject.Reconcile, Subject.AddDevice, Subject.StartListing, Listing.Reconcile -->
<!-- source: internal/component/plugin/registry/registry.go -- SetMetricsRegistry -->
<!-- source: internal/component/iface/metric_objects.go -- extendMetricObjects, settleMetricObjects -->
<!-- source: internal/component/iface/metric_traffic.go -- trafficDeclaration, startListings, interfaceListing.publish -->
<!-- source: internal/component/iface/metric_link.go -- noteLinkDevice, interfaceListing.addDevice -->

### Names From Before the Form

Metrics from before 1 January 2027 are named `ze_{scope}_{subject}_{detail}`, where the scope is
the plugin or the area. They take the form when they are brought in line with "A Series Is Always
Present". Do not add one: `./le arch metric-form check` refuses it, at commit and in the
verification. `./le arch metric-form report` lists those that still wait, from
`metric-names.tsv`. The tables below are for reading them.

<!-- source: internal/component/bgp/plugins/rib/rib.go -- ze_rib_* metric names -->
<!-- source: internal/component/bgp/plugins/gr/gr.go -- ze_gr_* metric names -->
<!-- source: internal/component/bgp/reactor/reactor_metrics.go -- ze_peer_* metric names -->
<!-- source: internal/component/plugin/ipc/filter_batch_metrics.go -- SetFilterMetrics -->
<!-- source: internal/component/bgp/policychain/metrics.go -- SetMetricsRegistry, countSetRefusal -->
<!-- source: internal/component/bgp/filterapi/metrics.go -- ze_bgp_attr_mod_* metric names -->

### Raw Counters and Netdata Names

**A raw total of a subject is a counter.** The kernel and VPP count the traffic of an
interface, and can set their count back to 0. Ze adds up what each reading gained over the
one before, and shows that sum: what Ze has counted since the object is there. It is 0
before the first reading, and it never falls. The first reading of an object, or of another
device than before, adds nothing. So it is not the number that `ip -s link` prints.
`ze show interface` and the Netdata-compatible metrics have that one.
<!-- source: internal/core/metrics/subject_number.go -- RawTotal.Read, Subject.SetDevice -->
<!-- source: internal/component/iface/metric_traffic.go -- trafficNumbers.write -->

**Raw cumulative counters from before the form (`GaugeVec` with `_total`):**
Counters read from the OS kernel (`ze_traffic_qdisc_*_total` and
`ze_traffic_class_*_total`) or from VPP's
shared-memory stats segment (`ze_vpp_error_count_total{node,reason}`) can reset
to zero on link bounce, qdisc replace, or VPP restart and can wrap at `uint32`.
Prometheus `Counter` values must increase monotonically within a process. Ze
therefore exports raw kernel and VPP error counters as `GaugeVec` with the
`_total` suffix so resets do not panic and exported values match the dataplane
counters directly. Instantaneous queue depth and byte-backlog gauges (`qlen`,
`backlog_bytes`) carry no `_total` suffix.
<!-- source: internal/component/traffic/metrics.go -- newStatsGaugeSet -->
<!-- source: internal/component/vpp/telemetry.go -- newVPPMetrics, updateErrorMetrics -->

**OS metrics Netdata naming contract:** Host OS metrics exported by Ze follow
Netdata's metric and label naming so dashboards built for Netdata work against
Ze's Prometheus endpoint. No automated test compares Ze's exporter against a
running Netdata instance: renaming an OS metric or label breaks external
dashboards, and guides must not publish a hand-counted fixed metric total that
drifts from the exporter.

### Label Rules

Use labels for runtime dimensions. Never encode variable data in metric names.

| Label | When to use | Example |
|-------|-------------|---------|
| `peer` | Per-peer breakdown | `ze_rib_routes_in{peer="10.0.0.1",network_instance="default"}` |
| `network_instance` | Per-network-instance (VRF) breakdown (`default` for the default instance, or the VRF name) | `ze_rib_routes_in_total{network_instance="red"}` |
| `family` | Per-address-family breakdown | `ze_rib_route_inserts_total{family="ipv4/unicast",network_instance="default"}` |
| `pool` | Per-attribute-pool breakdown, under the name `show metrics pool` prints | `ze_attr_pool_slots_used{pool="as-path"}` |
| `operation` | Error categorization | `ze_fibkernel_errors_total{operation="add"}` |
| `result` | Outcome categorization | `ze_rpki_validation_outcomes_total{result="valid",network_instance="default"}` |

### Scope-to-Prefix Mapping

| Plugin (Registration Name) | Metric scope | Rationale |
|-----------------------------|-------------|-----------|
| `bgp-rib` | `rib` | Established; `bgp` prefix would be redundant |
| `bgp-adj-rib-in` | `adjribin` | `bgp` prefix redundant; hyphens stripped |
| `bgp-bmp` | `bmp` | `bgp` prefix redundant |
| `bgp-gr` | `gr` | Established |
| `fib-kernel` | `fibkernel` | Hyphen stripped |
| `fib-dummy` | `fibdummy` | Hyphen stripped |
| `rib` (sysrib) | `systemrib` | Registration name is `rib` but `ze_rib_` is taken by bgp-rib; `systemrib` reads naturally |
| `bgp-watchdog` | `watchdog` | `bgp` prefix redundant |
| `bgp-rpki` | `rpki` | `bgp` prefix redundant |
| `bgp-role` | `role` | `bgp` prefix redundant |
| `bgp-filter-path-asn` | `filter_path_asn` | The package name. The `bgp` prefix is redundant on a BGP filter, and the hyphen-stripped `bgpfilterpathasn` cannot be read |
| `bgp-filter-community` | `filter_community` | The package name, for the same reason |

### Full Inventory

| Metric Name | Type | Labels | Owner |
|-------------|------|--------|-------|
| `ze_task_panics_total` | CounterVec | component, task | every component with a network-input task, through its `taskguard.Guard`: one per panic recovered at the task boundary |
| `ze_dataplane_state` | GaugeVec | dataplane, about, state | background drift monitor: 1 for the state of the dataplane that holds, 0 for the others, for each dataplane that a configured plugin declares <!-- source: internal/core/drift/monitor_metrics.go -- newMonitorVectors, dataplaneStates --> |
| `ze_dataplane_differences` | GaugeVec | dataplane, about | background drift monitor: differences that the last check which could read the dataplane found. Absent while `drift-interval` is 0 |
| `ze_dataplane_checks_total` | CounterVec | dataplane, about, result | background drift monitor: checks by result. Absent while `drift-interval` is 0 |
| `ze_rib_routes_in_total` | GaugeVec | network_instance | bgp-rib |
| `ze_rib_routes_out_total` | GaugeVec | network_instance | bgp-rib |
| `ze_rib_routes_in` | GaugeVec | peer, network_instance | bgp-rib |
| `ze_rib_routes_out` | GaugeVec | peer, network_instance | bgp-rib |
| `ze_rib_route_inserts_total` | CounterVec | peer, family, network_instance | bgp-rib |
| `ze_rib_route_withdrawals_total` | CounterVec | peer, family, network_instance | bgp-rib |
| `ze_rib_l3vpn_labels_active` | Gauge | | bgp-rib: active per-`(VRF, AF)` L3VPN MPLS `OpPop` labels acknowledged in the data plane <!-- source: internal/component/bgp/plugins/rib/rib_l3vpn_label.go -- SetL3VPNMetricsRegistry, l3vpnLabelMetrics --> |
| `ze_rib_l3vpn_label_collisions_total` | Counter | | bgp-rib: MPLS `EEXIST` label collisions skipped while allocating L3VPN VRF labels |
| `ze_rib_l3vpn_apply_errors_total` | Counter | | bgp-rib: synchronous `ze-plugin:mpls-fib-apply` errors while installing, replaying, or removing L3VPN VRF labels |
| `ze_adjribin_routes_filtered` | GaugeVec | peer, network_instance | bgp-adj-rib-in: import-filtered pre-policy routes retained per peer (RFC 7947 Section 2.1) <!-- source: internal/component/bgp/plugins/adj_rib_in/metrics.go -- SetMetricsRegistry, setFilteredRoutesMetricInInstance --> |
| `ze_adjribin_nlri_key_errors_total` | CounterVec | peer, family, operation, network_instance | bgp-adj-rib-in: complex NLRI announcements (`install`) or withdrawals (`remove`) whose route key failed. Warnings are rate-limited per peer, family, and operation under `doctor-bgp-adj-rib-in-nlri-key-failed` <!-- source: internal/component/bgp/plugins/adj_rib_in/metrics.go -- SetMetricsRegistry, incNLRIKeyErrorMetricInInstance --> |
| `ze_bgp_peer_state` | subject | bgp_peer, network_instance, about="adj-rib-in", state | bgp-adj-rib-in: `present` while the plugin runs, so the count below can be trusted, and `unreadable` when it died. `bgp_peer` is the name of the peer in the configuration, or of the group for a group of dynamic peers. The target is not `peer`, because the reactor still has a metric of its own named `ze_peer_state` <!-- source: internal/component/bgp/plugins/adj_rib_in/refused_route_metric.go -- receivedRoutesSubject, metricPeers --> |
| `ze_bgp_peer_routes_total` | subject | bgp_peer, network_instance, about="adj-rib-in", direction="in", result="refused" | bgp-adj-rib-in: received routes that the store refused, each of them, also where the log line and `doctor-bgp-adj-rib-in-store-full` are limited to one a minute. At 0 from the configuration on. bgp-rib declares both subjects too, with about="rib", for the routes that its attribute tables refused (`doctor-bgp-rib-table-full`) <!-- source: internal/component/bgp/plugins/adj_rib_in/refused_route_metric.go -- countRefusedRouteLocked --> <!-- source: internal/component/bgp/plugins/rib/refused_route_metric.go -- ribRoutesSubject, countRefusedRoute --> |
| `ze_bmp_route_inject_errors_total` | CounterVec | peer | bgp-bmp: BMP receiver Route Monitoring UPDATEs that failed injection into the BGP RIB. Warnings are rate-limited per peer key under `doctor-bmp-rib-sync-failed` <!-- source: internal/component/bgp/plugins/bmp/metrics.go -- SetMetricsRegistry, incRouteInjectErrorMetric --> |
| `ze_bmp_message_drops_total` | CounterVec | collector, message, reason | bgp-bmp: BMP sender messages dropped because collector delivery failed (`disconnected`, `queue-overflow`, or `write-error`). Warnings are rate-limited per collector and message kind under `doctor-bmp-sender-delivery-failed`; a `disconnected` drop (the collector is not connected yet) is counted with no warning <!-- source: internal/component/bgp/plugins/bmp/metrics.go -- SetMetricsRegistry, incMessageDropMetric --> <!-- source: internal/component/bgp/plugins/bmp/error_report.go -- countSenderDrop --> |
| `ze_attr_pool_intern_total` | GaugeVec | pool | bgp-rib |
| `ze_attr_pool_dedup_hits_total` | GaugeVec | pool | bgp-rib |
| `ze_attr_pool_slots_used` | GaugeVec | pool | bgp-rib |
| `ze_peer_fsm_state` | GaugeVec | peer, network_instance | bgp reactor: RFC 4273 `bgpPeerState` (1=idle, 2=connect, 3=active, 4=opensent, 5=openconfirm, 6=established), labeled by remote host and port and network instance <!-- source: internal/component/bgp/reactor/reactor_metrics.go -- initReactorMetrics, bindPeerGauges --> |
| `ze_peer_filter_data_wait` | GaugeVec | peer, network_instance | bgp reactor: 1 while an import filter without its data keeps the peer from starting, before the dial or before Ze's OPEN, 0 otherwise, labeled by remote host and port and network instance <!-- source: internal/component/bgp/reactor/reactor_metrics.go -- initReactorMetrics, bindPeerGauges, filterWaitGaugeValueLocked --> |
| `ze_peer_address_wait` | GaugeVec | peer, network_instance | bgp reactor: 1 while the peer does not start because no interface has its local address, 0 otherwise, labeled by remote host and port and network instance <!-- source: internal/component/bgp/reactor/reactor_metrics.go -- initReactorMetrics, bindPeerGauges --> <!-- source: internal/component/bgp/reactor/peer_local_address.go -- addressWaitGaugeValueLocked --> |
| `ze_bgp_paths_limit_refused_total` | CounterVec | peer, family, network_instance | bgp reactor (receive ceiling): one per received path refused over Ze's advertised PATHS-LIMIT |
| `ze_bgp_paths_limit_election_failed_total` | CounterVec | peer, family, network_instance | bgp reactor (send admission): one per contested prefix whose paths no RIB could rank under the peer's PATHS-LIMIT, so arrival order stood |
| `ze_bgp_attr_mod_remove_buffer_refused_total` | CounterVec | attribute | bgp reactor (filterapi) |
| `ze_bgp_rs_prepend_applied_total` | CounterVec | network_instance | bgp reactor (route-server forward) |
| `ze_bgp_rs_large_control_community_stripped_total` | CounterVec | network_instance | bgp reactor (route-server forward) |
| `ze_bgp_redistribute_events_received` | Counter | | redistribute-orchestrator |
| `ze_bgp_redistribute_announcements` | Counter | | redistribute-orchestrator |
| `ze_bgp_redistribute_withdrawals` | Counter | | redistribute-orchestrator |
| `ze_bgp_redistribute_filtered_protocol_total` | Counter | | redistribute-orchestrator |
| `ze_redistribute_chain_rejected_total` | CounterVec | destination, source | redistribute-orchestrator |
| `ze_bgp_redistribute_replay_total` | CounterVec | source, network_instance | redistribute-orchestrator |
| `ze_gr_active_peers` | GaugeVec | network_instance | bgp-gr |
| `ze_gr_stale_routes` | GaugeVec | peer, network_instance | bgp-gr |
| `ze_gr_timer_expired_total` | CounterVec | peer, network_instance | bgp-gr |
| `ze_fibkernel_routes_installed` | Gauge | | fib-kernel |
| `ze_fibkernel_route_installs_total` | Counter | | fib-kernel |
| `ze_fibkernel_route_updates_total` | Counter | | fib-kernel |
| `ze_fibkernel_route_removals_total` | Counter | | fib-kernel |
| `ze_fibkernel_errors_total` | CounterVec | operation | fib-kernel |
| `ze_fibvpp_routes_installed` | Gauge | | fib-vpp <!-- source: internal/plugins/fib/vpp/stats.go -- SetMetricsRegistry, fibVPPMetrics --> |
| `ze_fibvpp_route_installs_total` | Counter | | fib-vpp |
| `ze_fibvpp_route_updates_total` | Counter | | fib-vpp |
| `ze_fibvpp_route_removals_total` | Counter | | fib-vpp |
| `ze_fibvpp_reply_timeouts_total` | Counter | | fib-vpp: requests of the writer that VPP did not answer in time, for routes, labels, SRv6 and the sweeps; a request not sent because the connection is gone is not counted <!-- source: internal/plugins/fib/vpp/reply_timeout.go -- countReplyTimeout --> |
| `ze_vpp_stats_up` | Gauge | | vpp: `1` while the stats segment is connected and at least one enabled stat group succeeded, `0` when disconnected or every enabled group failed <!-- source: internal/component/vpp/telemetry.go -- newVPPMetrics, statGroupRegistry, statsPoller.poll --> |
| `ze_vpp_stats_group_up` | GaugeVec | group | vpp: per-group poll health (`1` on success, `0` on failure; deleted when the group is disabled) |
| `ze_vpp_interface_rx_packets` | CounterVec | interface | vpp (`interfaces` group): VPP interface received packets |
| `ze_vpp_interface_tx_packets` | CounterVec | interface | vpp (`interfaces` group): VPP interface transmitted packets |
| `ze_vpp_interface_rx_bytes` | CounterVec | interface | vpp (`interfaces` group): VPP interface received bytes |
| `ze_vpp_interface_tx_bytes` | CounterVec | interface | vpp (`interfaces` group): VPP interface transmitted bytes |
| `ze_vpp_interface_drops` | CounterVec | interface | vpp (`interfaces` group): VPP interface dropped packets |
| `ze_vpp_interface_rx_errors` | CounterVec | interface | vpp (`interfaces` group): VPP interface receive errors |
| `ze_vpp_interface_tx_errors` | CounterVec | interface | vpp (`interfaces` group): VPP interface transmit errors |
| `ze_vpp_node_clocks` | GaugeVec | node | vpp (`nodes` group): graph node clock cycles (populates when `vpp stats per-node-counters true`) |
| `ze_vpp_node_vectors` | GaugeVec | node | vpp (`nodes` group): graph node vectors processed (populates when `vpp stats per-node-counters true`) |
| `ze_vpp_node_calls` | GaugeVec | node | vpp (`nodes` group): graph node calls (populates when `vpp stats per-node-counters true`) |
| `ze_vpp_system_vector_rate` | Gauge | | vpp (`system` group): system-wide vector rate |
| `ze_vpp_system_input_rate` | Gauge | | vpp (`system` group): system-wide input rate |
| `ze_vpp_error_count_total` | GaugeVec | node, reason | vpp (`errors` group): raw cumulative `/err/<node>/<reason>` dataplane error counters summed across worker threads |
| `ze_vpp_buffer_pool_cached` | GaugeVec | pool | vpp (`buffer-pools` group): buffer pool cached buffers |
| `ze_vpp_buffer_pool_used` | GaugeVec | pool | vpp (`buffer-pools` group): buffer pool used buffers |
| `ze_vpp_buffer_pool_available` | GaugeVec | pool | vpp (`buffer-pools` group): buffer pool available buffers |
| `ze_vpp_memory_heap_total_bytes` | GaugeVec | heap | vpp (`memory` group): heap total size in bytes (`main`, `stat-segment`) |
| `ze_vpp_memory_heap_used_bytes` | GaugeVec | heap | vpp (`memory` group): heap used size in bytes (`main`, `stat-segment`) |
| `ze_vpp_memory_heap_free_bytes` | GaugeVec | heap | vpp (`memory` group): heap free size in bytes (`main`, `stat-segment`) |
| `ze_vpp_worker_vector_rate` | GaugeVec | worker | vpp (opt-in `workers` group): per-worker vector rate (`"0"` for main thread, `"1"`.. for worker threads) |
| `ze_fibdummy_routes_held` | Gauge | | fib-dummy <!-- source: internal/plugins/fib/dummy/register.go -- SetMetricsRegistry, fibDummyMetrics --> |
| `ze_fibdummy_route_installs_total` | Counter | | fib-dummy |
| `ze_fibdummy_route_replaces_total` | Counter | | fib-dummy |
| `ze_fibdummy_route_removals_total` | Counter | | fib-dummy |
| `ze_fibdummy_label_entries_refused_total` | Counter | | fib-dummy <!-- source: internal/plugins/fib/dummy/labels.go -- handleMPLSEntry --> |
| `ze_systemrib_routes_best` | Gauge | | rib (sysrib) |
| `ze_systemrib_route_changes_total` | CounterVec | action | rib (sysrib) |
| `ze_systemrib_events_received_total` | Counter | | rib (sysrib) |
| `ze_watchdog_peers_up` | Gauge | | bgp-watchdog |
| `ze_watchdog_route_announcements_total` | Counter | | bgp-watchdog |
| `ze_watchdog_route_withdrawals_total` | Counter | | bgp-watchdog |
| `ze_rpki_vrps_cached` | Gauge | | bgp-rpki |
| `ze_rpki_sessions_active` | Gauge | | bgp-rpki |
| `ze_rpki_validation_outcomes_total` | CounterVec | result, network_instance | bgp-rpki |
| `ze_rpki_aspa_outcomes_total` | CounterVec | result, network_instance | bgp-rpki |
| `ze_rpki_updates_refused_total` | CounterVec | reason, network_instance | bgp-rpki: JSON UPDATEs refused before validation, with `unknown-peer-as` or `malformed-peer-as` |
| `ze_irr_refresh_outcomes_total` | CounterVec | result | irr: one per fetch of an AS-SET (`stored`, `empty`, `error`, `store-failed`, `panic`) and one per PeeringDB question that failed (`discovery-failed`) |
| `ze_irr_data_age_seconds` | Gauge | | irr |
| `ze_role_route_rejects_total` | CounterVec | reason, network_instance | bgp-role |
| `ze_role_route_suppressions_total` | CounterVec | reason, network_instance | bgp-role |
| `ze_filter_path_asn_rejects_total` | CounterVec | direction, position, reason, network_instance | bgp-filter-path-asn |
| `ze_filter_community_value_scrubbed_total` | CounterVec | width, network_instance | bgp-filter-community |
| `ze_filter_community_relation_tag_written_total` | CounterVec | network_instance | bgp-filter-community |
| `ze_filter_community_blackhole_guard_added_total` | CounterVec | community, network_instance | bgp-filter-community |
| `ze_isis_adjacencies_up` | GaugeVec | level, interface, network_instance | isis |
| `ze_isis_adjacencies_total` | GaugeVec | level, network_instance | isis |
| `ze_isis_lsp_change_events_refused_total` | CounterVec | network_instance | isis (events) |
| `ze_isis_lsps` | GaugeVec | level, network_instance | isis (lsdb) |
| `ze_isis_lsp_fragments` | GaugeVec | level, network_instance | isis (lsdb) |
| `ze_isis_lsp_originations_total` | CounterVec | level, network_instance | isis (lsdb) |
| `ze_isis_sequence_wraps_total` | CounterVec | level, network_instance | isis (lsdb) |
| `ze_isis_purges_total` | CounterVec | level, network_instance | isis (lsdb) |
| `ze_isis_lsps_received_total` | CounterVec | level, network_instance | isis (flooding) |
| `ze_isis_lsps_transmitted_total` | CounterVec | level, network_instance | isis (flooding) |
| `ze_isis_csnp_sent_total` | CounterVec | level, network_instance | isis (flooding) |
| `ze_isis_csnp_received_total` | CounterVec | level, network_instance | isis (flooding) |
| `ze_isis_psnp_sent_total` | CounterVec | level, network_instance | isis (flooding) |
| `ze_isis_psnp_received_total` | CounterVec | level, network_instance | isis (flooding) |
| `ze_isis_srm_resends_total` | CounterVec | level, network_instance | isis (flooding) |
| `ze_isis_lsps_dropped_total` | CounterVec | level, reason, network_instance | isis (flooding) |
| `ze_isis_dis_elections_total` | CounterVec | level, network_instance | isis (dis) |
| `ze_isis_pseudonode_lsps` | GaugeVec | level, network_instance | isis (dis) |
| `ze_isis_auth_failures_total` | CounterVec | level, interface, network_instance | isis (auth) |
| `ze_isis_redist_injected_total` | CounterVec | source, afi, network_instance | isis (redistribute) |
| `ze_isis_redist_withdrawn_total` | CounterVec | source, afi, network_instance | isis (redistribute) |
| `ze_isis_redist_inject_failures_total` | CounterVec | source, network_instance | isis (redistribute) |
| `ze_isis_lsp_reoriginations_total` | CounterVec | level, network_instance | isis (redistribute) |
| `ze_isis_spf_runs_total` | CounterVec | level, network_instance | isis (spf) |
| `ze_isis_spf_duration_seconds` | HistogramVec | level, network_instance | isis (spf) |
| `ze_isis_spf_nodes` | GaugeVec | level, network_instance | isis (spf) |
| `ze_isis_routes_installed` | GaugeVec | level, afi, network_instance | isis (spf) |
| `ze_isis_frames_sent_total` | CounterVec | interface, network_instance | isis (transport) |
| `ze_isis_frames_received_total` | CounterVec | interface, network_instance | isis (transport) |
| `ze_isis_frames_dropped_total` | CounterVec | interface, reason, network_instance | isis (transport) |
| `ze_isis_sockets_open` | GaugeVec | network_instance | isis (transport) |
| `ze_ldp_sessions_active` | Gauge | | ldp |
| `ze_ldp_sessions_total` | Counter | | ldp |
| `ze_ldp_bindings_active` | Gauge | | ldp (LIB) |
| `ze_ldp_bindings_total` | Counter | | ldp (LIB) |
| `ze_ldp_hello_send_errors_total` | CounterVec | interface | ldp (discovery): one per Hello that failed to send; the first after a success is logged and raised as `doctor-ldp-hello-send-failed` |
| `ze_ldp_hello_discards_total` | CounterVec | interface | ldp (discovery): one per malformed datagram discarded on the discovery port; the first after a quiet minute is logged and raised as `doctor-ldp-hello-discarded` |
| `ze_ospf_packets_sent_total` | CounterVec | interface, type, network_instance | ospf, ospfv3 (transport) |
| `ze_ospf_packets_received_total` | CounterVec | interface, type, network_instance | ospf, ospfv3 (transport) |
| `ze_ospf_packets_dropped_total` | CounterVec | interface, reason, network_instance | ospf, ospfv3 (transport) |
| `ze_ospf_sockets_open` | GaugeVec | network_instance | ospf, ospfv3 (transport) |
| `ze_ospf_interface_up` | GaugeVec | area, interface, network_instance | ospf (iface) |
| `ze_ospf_dr_elections_total` | CounterVec | interface, network_instance | ospf (iface) |
| `ze_ospf_neighbors` | GaugeVec | area, interface, state, network_instance | ospf (neighbor) |
| `ze_ospf_adjacencies_full` | GaugeVec | area, network_instance | ospf (neighbor) |
| `ze_ospf_nsm_events_total` | CounterVec | event, network_instance | ospf (neighbor) |
| `ze_ospf_lsdb_lsas` | GaugeVec | area, type, network_instance | ospf (lsdb) |
| `ze_ospf_lsa_originations_total` | CounterVec | type, network_instance | ospf (lsdb) |
| `ze_ospf_lsa_refreshes_total` | CounterVec | type, network_instance | ospf (lsdb) |
| `ze_ospf_lsa_purges_total` | CounterVec | type, network_instance | ospf (lsdb) |
| `ze_ospf_lsupdates_sent_total` | CounterVec | interface, network_instance | ospf (lsdb) |
| `ze_ospf_lsupdates_received_total` | CounterVec | interface, network_instance | ospf (lsdb) |
| `ze_ospf_lsacks_sent_total` | CounterVec | interface, network_instance | ospf (lsdb) |
| `ze_ospf_retransmissions_total` | CounterVec | area, network_instance | ospf (lsdb) |
| `ze_ospf_spf_runs_total` | CounterVec | area, network_instance | ospf (spf) |
| `ze_ospf_spf_duration_seconds` | HistogramVec | area, network_instance | ospf (spf) |
| `ze_ospf_routes_installed` | GaugeVec | type, af, network_instance | ospf (spf) |
| `ze_ospf_abr` | GaugeVec | network_instance | ospf (spf) |
| `ze_ospf_summary_lsas` | GaugeVec | area, network_instance | ospf (spf) |
| `ze_ospf_asbr` | GaugeVec | network_instance | ospf (engine) |
| `ze_ospf_external_lsas` | GaugeVec | network_instance | ospf (engine) |
| `ze_ospf_redist_injected_total` | CounterVec | source, network_instance | ospf (redistribute) |
| `ze_ospf_redist_withdrawn_total` | CounterVec | source, network_instance | ospf (redistribute) |
| `ze_ospf_nssa_translations_total` | CounterVec | area, network_instance | ospf (engine) |
| `ze_ospf_auth_failures_total` | CounterVec | interface, reason, network_instance | ospf (engine) |
| `ze_ospf_af_instances` | GaugeVec | af, network_instance | ospf (RFC 5838 multi-AF) |
| `ze_ospf_af_bit_mismatch_total` | CounterVec | af, network_instance | ospf (RFC 5838 multi-AF) |
| `ze_traffic_usage_ingress_port_bytes_total` | GaugeVec | interface, dst_port, protocol | traffic-usage (IPv4 and IPv6) |
| `ze_traffic_usage_egress_port_bytes_total` | GaugeVec | interface, src_port, protocol | traffic-usage (IPv4 and IPv6) |
| `ze_traffic_usage_ingress_bytes_total` | GaugeVec | interface, src_ip | traffic-usage (track-ip, IPv4 and IPv6) |
| `ze_traffic_usage_egress_bytes_total` | GaugeVec | interface, dst_ip | traffic-usage (track-ip, IPv4 and IPv6) |
| `ze_traffic_usage_map_entries` | GaugeVec | interface, map | traffic-usage (`port_*`, plus `ip_*` and `ip6_*` when track-ip is enabled) |
| `ze_container_instance_oom_kills_total` | CounterVec | name | container: out-of-memory kills observed in each container's control group (`memory.events` `oom_kill`) <!-- source: internal/plugins/container/metrics.go -- metricOOMKillsTotal, bindMetrics, addOOMKills --> |
| `ze_container_instance_healthy` | GaugeVec | name | container: `1` when health status is `healthy`, `0` when `health-check` is configured and status is `starting`, `unhealthy`, or not running <!-- source: internal/plugins/container/metrics.go -- metricInstanceHealthy, bindMetrics, setInstanceHealthy, deleteInstanceHealthMetrics --> |
| `ze_container_instance_health_checks_total` | CounterVec | name, result | container: total completed health-check probes by outcome (`healthy`, `unhealthy`, `timeout`, `error`) <!-- source: internal/plugins/container/metrics.go -- metricInstanceHealthChecksTotal, healthCheckResultLabels, bindMetrics, incInstanceHealthCheck, deleteInstanceHealthMetrics --> |
| `ze_container_shell_sessions_open` | GaugeVec | name | container: currently open shell sessions per container <!-- source: internal/plugins/container/metrics.go -- metricShellSessionsOpen, bindMetrics, setShellSessionsOpen --> |
| `ze_container_shell_sessions_started_total` | CounterVec | name | container: total shell sessions started per container <!-- source: internal/plugins/container/metrics.go -- metricShellSessionsStartedTotal, bindMetrics, incShellSessionsStarted --> |
| `ze_container_shell_sessions_ended_total` | CounterVec | reason | container: total shell sessions ended across containers, by end reason <!-- source: internal/plugins/container/metrics.go -- metricShellSessionsEndedTotal, bindMetrics, incShellSessionsEnded --> |
| `ze_container_shell_bytes_in_total` | CounterVec | name | container: total input bytes relayed into shell sessions per container <!-- source: internal/plugins/container/metrics.go -- metricShellBytesInTotal, bindMetrics, addShellBytesIn --> |
| `ze_container_shell_bytes_out_total` | CounterVec | name | container: total output bytes relayed out of shell sessions per container <!-- source: internal/plugins/container/metrics.go -- metricShellBytesOutTotal, bindMetrics, addShellBytesOut --> |
| `ze_traffic_qdisc_bytes_total` | GaugeVec | interface, qdisc, handle | traffic (1s push collector): qdisc transmitted bytes (raw kernel counter) <!-- source: internal/component/traffic/metrics.go -- newStatsGaugeSet, qdiscMetricsPoller --> |
| `ze_traffic_qdisc_packets_total` | GaugeVec | interface, qdisc, handle | traffic (1s push collector): qdisc transmitted packets (raw kernel counter) |
| `ze_traffic_qdisc_qlen` | GaugeVec | interface, qdisc, handle | traffic (1s push collector): qdisc instantaneous queued packets |
| `ze_traffic_qdisc_backlog_bytes` | GaugeVec | interface, qdisc, handle | traffic (1s push collector): qdisc instantaneous queued bytes |
| `ze_traffic_qdisc_drops_total` | GaugeVec | interface, qdisc, handle | traffic (1s push collector): qdisc dropped packets (raw kernel counter) |
| `ze_traffic_qdisc_overlimits_total` | GaugeVec | interface, qdisc, handle | traffic (1s push collector): qdisc rate-limit overlimit events (raw kernel counter) |
| `ze_traffic_qdisc_requeues_total` | GaugeVec | interface, qdisc, handle | traffic (1s push collector): qdisc requeued packets (raw kernel counter) |
| `ze_traffic_class_bytes_total` | GaugeVec | interface, qdisc, class, handle | traffic (1s push collector): class transmitted bytes (raw kernel counter) |
| `ze_traffic_class_packets_total` | GaugeVec | interface, qdisc, class, handle | traffic (1s push collector): class transmitted packets (raw kernel counter) |
| `ze_traffic_class_qlen` | GaugeVec | interface, qdisc, class, handle | traffic (1s push collector): class instantaneous queued packets |
| `ze_traffic_class_backlog_bytes` | GaugeVec | interface, qdisc, class, handle | traffic (1s push collector): class instantaneous queued bytes |
| `ze_traffic_class_drops_total` | GaugeVec | interface, qdisc, class, handle | traffic (1s push collector): class dropped packets (raw kernel counter) |
| `ze_traffic_class_overlimits_total` | GaugeVec | interface, qdisc, class, handle | traffic (1s push collector): class rate-limit overlimit events (raw kernel counter) |
| `ze_traffic_class_requeues_total` | GaugeVec | interface, qdisc, class, handle | traffic (1s push collector): class requeued packets (raw kernel counter) |
| `ze_managed_clients_declared` | Gauge | | managed (hub server): managed clients declared in the running configuration |
| `ze_managed_clients_connected` | Gauge | | managed (hub server) |
| `ze_managed_handshakes_pending` | Gauge | | managed (hub server): unauthenticated managed handshakes in progress (capped at 32) |
| `ze_managed_config_fetch_total` | CounterVec | result | managed (hub server) |
| `ze_managed_config_changed_pushed_total` | Counter | | managed (hub server) |
| `ze_managed_device_records_written_total` | CounterVec | result | managed (hub server): device history writes (`ok` or `failed`) |
| `ze_managed_config_held_total` | CounterVec | result | managed (hub server): held configuration copies received (`stored` or `refused`) |
| `ze_managed_chain_mismatches_total` | Counter | | managed (hub server): SHA-1 configuration hash chain mismatches observed on client messages and replies <!-- source: internal/component/managed/hub/managed_serve.go -- NewManagedServer, incChainMismatches --> |
| `ze_managed_chain_resyncs_total` | CounterVec | method, result | managed (hub server): configuration hash chain resync outcomes by `method` (`diff`, `full`, `reanchor`) and `result` (`ok`, `failed`) <!-- source: internal/component/managed/hub/managed_serve.go -- NewManagedServer, incChainResync --> |
| `ze_managed_client_chain_mismatches_total` | Counter | | managed (client): SHA-1 configuration hash chain mismatches detected on hub replies <!-- source: internal/component/managed/chain.go -- newClientChainMetrics, checkReplyChain --> |
| `ze_managed_client_resyncs_total` | CounterVec | method, result | managed (client): configuration resync attempts by `method` (`diff`, `full`) and `result` (`applied`, `fallback`, `failed`) <!-- source: internal/component/managed/chain.go -- newClientChainMetrics, recordResync --> |
| `ze_plugin_write_watchdog_total` | CounterVec | transport | plugin (server) |
| `ze_plugin_delivery_failures_total` | CounterVec | plugin | plugin (process): event batches sent with no caller waiting that failed to reach the plugin |
| `ze_plugin_delivery_slow_batches_total` | CounterVec | plugin | plugin (process): event batches that took over 500 ms to deliver, on any transport |
| `ze_plugin_delivery_queue_depth` | GaugeVec | plugin | plugin (process): current number of events queued in the plugin's lossless `eventQueue` waiting for delivery |
| `ze_plugin_delivery_backpressure_waits_total` | CounterVec | plugin | plugin (process): producer waits when the plugin event delivery queue reached its configured ceiling |
| `ze_plugin_filter_batch_routes` | Histogram | | plugin (ipc): the routes one filter-update exchange with a forked plugin carried, buckets 1 to 64 (`rpc.FilterUpdateBatchMax`); a plugin running internal is called through its filter slot and observes nothing |
| `ze_plugin_filter_slot_routes_total` | Counter | | plugin (ipc): routes for which the typed in-process filter slot returned a non-nil verdict without an error; closed slots and evaluator errors do not count. The batch histogram's `_sum` counts routes sent through the encoded transport instead |
| `ze_plugin_filter_route_enqueues_total` | Counter | | plugin (ipc): routes successfully sent to the encoded filter-update queue, including routes whose later exchange fails. Closed connections and canceled waits that enqueue nothing do not count. Unlike the batch histogram, this advances while an earlier exchange is still in flight |
| `ze_policy_route_set_refusals_total` | CounterVec | filter | bgp library chains (policychain): one per route a plugin filter failed by answering a set Ze refused (undeclared, not settable at the attachment, unknown, or of the wrong shape), whichever `on-error` then decided the route. `filter` is the chain reference, `<plugin>:<filter>` |
| `ze_static_vpp_reply_timeouts_total` | Counter | | static: requests for a named-table route that VPP did not answer in time; a route static then did not send is not counted <!-- source: internal/plugins/static/metrics.go -- SetMetricsRegistry --> |
| `ze_iface_backend_timeouts_total` | Counter | | iface: requests of the interface backend that VPP did not answer in time, of a commit or of anything else; a request that Ze did not send is not counted <!-- source: internal/component/iface/rate.go -- publishBackendTimeouts --> |
| `ze_interface_state` | subject | interface, unit, about, state | iface, about `traffic`: `present`, `missing`, `disabled`, `unreadable` <!-- source: internal/component/iface/metric_traffic.go -- trafficDeclaration --> |
| `ze_interface_state` | subject | interface, about, state | iface, about `link`: `up`, `down`, `missing`, `disabled`, `unreadable` <!-- source: internal/component/iface/metric_link.go -- linkSubject --> |
| `ze_interface_state` | subject | interface, about, state | iface, about `bond`: `not-configured`, `disabled`, `present`, `missing`, `unreadable` <!-- source: internal/component/iface/metric_bond.go -- bondSubject --> |
| `ze_interface_bytes_total`, `ze_interface_packets_total`, `ze_interface_errors_total`, `ze_interface_drops_total` | subject, raw total | interface, unit, about, direction | iface, about `traffic`: what Ze has counted for the interface, or for a unit with a `vlan-id`, `in` and `out` <!-- source: internal/component/iface/metric_traffic.go -- trafficCounts --> |
| `ze_interface_events_total` | subject, counter | interface, about, result | iface, about `link`: `coalesced`, `queued-while-blocked`, `worker-waited`, `resolver-dropped`, `route-metric-repaired` <!-- source: internal/component/iface/metric_link.go -- linkSubject, countLinkEvent, countLinkEventByName --> |
| `ze_interface_members` | subject, gauge | interface, about, member | iface, about `bond`: `configured` and `active`, for a bond of the configuration <!-- source: internal/component/iface/metric_bond.go -- writeConfiguredMembers, writeBond --> |
| `ze_network_instance_state` | subject | network_instance, about, state | iface, about `interfaces`: `present`, `missing`, `unreadable`. `default` is always there <!-- source: internal/component/iface/instance_metric.go -- instanceSubject --> |
| `ze_network_instance_interfaces` | subject, gauge | network_instance, about | iface, about `interfaces`: the interfaces that the kernel has in the instance <!-- source: internal/component/iface/instance_metric.go -- instanceListing.writeInstances --> |
| `ze_daemon_state` | subject | about, state | iface, about `link-resync` and `interfaces`: `present` while the interface plugin runs, `unreadable` when it died; about `dhcp-auto`: `not-configured`, `disabled`, `present`, `missing`, `unreadable` <!-- source: internal/component/iface/metric_daemon.go -- linkResyncSubject, applySubject, startDaemonMetrics --> <!-- source: internal/component/iface/metric_dhcp.go -- dhcpAutoSubject --> |
| `ze_daemon_events_total` | subject, counter | about, result | iface, about `link-resync`: `queued-while-blocked`, `worker-waited` <!-- source: internal/component/iface/metric_daemon.go -- countBlocked --> |
| `ze_daemon_applies_total` | subject, counter | about, result | iface, about `interfaces`: `started` <!-- source: internal/component/iface/metric_daemon.go -- countConfigApply --> |
| `ze_interface_state` (dhcp) | subject | interface, unit, about, state | iface + iface-dhcp, about `dhcp`: `not-configured`, `disabled`, `waiting`, `present`, `missing`, `unreadable` <!-- source: internal/component/iface/metric_dhcp.go -- dhcpSubject, ReportDHCPv4State --> |
| `ze_interface_state` (dhcpv6) | subject | interface, unit, about, state | iface + iface-dhcp, about `dhcpv6`: `not-configured`, `disabled`, `waiting`, `present`, `prefix-only`, `missing`, `unreadable` <!-- source: internal/component/iface/metric_dhcp.go -- dhcpv6Subject, ReportDHCPv6State --> |
| `ze_interface_state`, `ze_interface_prefixes` | subject, gauge | interface, unit, about, state | iface + iface-dhcp, about `delegated-prefix`: state (`not-configured`, `disabled`, `waiting`, `present`, `missing`, `unreadable`) and `prefixes` count when `pd` is configured <!-- source: internal/component/iface/metric_dhcp.go -- delegatedPrefixSubject, ReportDelegatedPrefixState --> |
| `ze_interface_state`, `ze_interface_messages_total` | subject, counter | interface, unit, about, state, reason | iface + iface-ra, about `router-advertisement`: state (`not-configured`, `disabled`, `present`, `missing`, `unreadable`) and `reason=periodic` / `reason=solicited` counts <!-- source: internal/component/iface/metric_ra.go -- raSubject, CountRAPeriodic, CountRASolicited --> |
| `ze_interface_state`, `ze_interface_events_total` (pppoe-client) | subject, counter | interface, about, state, result | iface + l2tp-pppoe-client, about `pppoe-client`: state (`not-configured`, `disabled`, `disconnected`, `discovery`, `up`, `missing`, `unreadable`) and `result=renegotiated` count <!-- source: internal/component/iface/metric_pppoe.go -- pppoeClientSubject, CountPPPoERenegotiation --> |
| `ze_interface_state` (pppoe-ipv6cp) | subject | interface, about, state | iface + l2tp-pppoe-client, about `pppoe-ipv6cp`: `not-configured`, `disabled`, `down`, `opened`, `unreadable` <!-- source: internal/component/iface/metric_pppoe.go -- pppoeIPv6CPSubject, RecordPPPoEIPv6CPOpened --> |
| `ze_iface_owned_devices` | GaugeVec | owner | iface (owned-device registry) |
| `ze_radius_unsigned_eap_discards_total` | Counter | | radius (client) |
| `ze_radius_unsigned_response_discards_total` | CounterVec | server | radius (client): one per Access answer discarded for carrying no Message-Authenticator |
| `ze_aaa_login_service_refused_total` | CounterVec | service | aaa (login-service gate): login attempts refused by `system/authorization/login-service`, labeled by target login service (or `unknown` when omitted) <!-- source: internal/component/aaa/login_profiles.go -- registerAAAMetrics, bindAAAMetrics, countLoginServiceRefused --> |
| `ze_dns_resolver_queries_total` | CounterVec | transport, rcode | dnsresolver: one per query answered |
| `ze_dns_resolver_refused_total` | CounterVec | reason | dnsresolver: one per REFUSED answer, `acl` or `rd-clear` |
| `ze_dns_resolver_rate_limited_total` | Counter | | dnsresolver: one per query dropped by `limit per-client-rate` |
| `ze_dns_resolver_dropped_total` | Counter | | dnsresolver: one per query dropped at `limit outstanding` |
| `ze_dns_resolver_outstanding` | Gauge | | dnsresolver: resolutions in progress |
| `ze_dns_resolver_cache_entries` | GaugeVec | cache | dnsresolver: entries in the `answer` and `negative` caches |
| `ze_dns_resolver_cache_hits_total` | Counter | | dnsresolver: one per query answered from the cache |
| `ze_dns_resolver_upstream_queries_total` | CounterVec | result | dnsresolver: one per upstream exchange, `answered`, `timeout`, `error`, `failure` or `truncated` |
| `ze_dns_resolver_listener_up` | GaugeVec | protocol, address | dnsresolver: 1 while a listener socket is bound, by protocol and address with port |
| `ze_dns_tcp_connection_refused_total` | Counter | | DNS server harness: one per TCP connection closed at accept because its listener, or its source, held its most connections |
| `ze_dns_source_snapshots_rejected_total` | CounterVec | consumer | dnsresolver (`dns-resolver`) and dhcpserver (`dhcpserver`): one per system-dns snapshot the consumer received and could not apply; it keeps its previous learned resolvers, logs the cause at WARN and goes on to the next snapshot |
| `ze_dhcp_reply_write_errors_total` | CounterVec | interface | dhcpserver: one per failed UDP reply write on the listen interface. The first failure each minute also logs WARN and raises `doctor-dhcp-reply-write-failed` <!-- source: internal/plugins/dhcpserver/register.go -- configureMetrics, replyWriteErrorsCounter, serveRequests --> |
| `ze_dns_source_records` | GaugeVec | origin | system-dns registry (`config/system` `Resolvers.SetMetrics`): the learned resolver records each origin holds, zero once its leases are withdrawn |
| `ze_dns_source_selection_changes_total` | CounterVec | consumer | system-dns registry: one per change of a consumer's published dns-source selection after its first, the router's under consumer `system` |
| `ze_<service>_source_refused_total` | CounterVec | reason | service source access lists (`ssh`, `web`, `rest`, `grpc`, `gnmi`, `mcp`, `lg`, `prometheus`, `plugin_hub`, `bmp`, `image_server`, `tftp_server`, `l2tp`, `radius_coa`, `as112`, `geodns`, `dns_resolver`): one per connection, query, or datagram refused (`reason=denied` or `not-allowed`) <!-- source: internal/core/sourceaccess/policy.go -- Counters.Admit --> |

The results of `ze_interface_events_total{about="link"}` answer one question from
different points on the path of an event, and none of them reports a lost final
state. One event can be counted under two of them, so their sum says nothing.

| `result` | What it says when it rises |
|----------|----------------------------|
| `coalesced` | A later event replaced this one in the queue before the worker took it. The worker fell behind the kernel, which a commit causes because it holds the lock that the worker takes. Nothing is lost: the queue keeps the state that each interface ended in |
| `queued-while-blocked` | The event came while the worker waited for that lock |
| `worker-waited` | The worker had to wait for the lock before it could take this entry. One commit gives one such wait, and mostly for the resync, so this number alone does not say that an event met a commit |
| `resolver-dropped` | A subscriber of the interface was too slow, so the resolver took the oldest event out of its channel to make room for the newest. The subscriber lost the middle of a burst and still sees the state that the interface ended in |
| `route-metric-repaired` | The metric of a default route contradicted the carrier, and Ze moved the route. An event was lost, a write of the route failed, or the device was already down at the start |

Read `coalesced` and `route-metric-repaired` together. The first one rising while the
second stays flat is the healthy shape under load: the worker was behind, and each
interface still came to its final state.

An event counts for the interface of the configuration that stands for its device,
also when the device is that of a unit with a `vlan-id`. An event of a device that no
interface stands for counts for the device. The router events of an interface go through
the same queue and count in the same way. An event about an object that left counts
nowhere and does not bring it back.

The resync is a check of all interfaces each second, and is about none of them alone. So
its `queued-while-blocked` and `worker-waited` are counted for Ze itself, in
`ze_daemon_events_total{about="link-resync"}`.

`ze_daemon_applies_total{about="interfaces",result="started"}` rises when an apply starts to
work on the DHCP clients and the router advertisements, before it takes the lock. An
apply that was refused before that is not in it, and neither is a reload without a change.
Nothing counts the end, so an apply that hangs looks like one that ended.

<!-- source: internal/component/bgp/plugins/rpki/rpki.go -- SetMetricsRegistry, handleEvent -->
<!-- source: internal/component/iface/rate.go -- ownedDevices gauge registration -->
<!-- source: internal/component/iface/metric_link.go -- countLinkEvent, countLinkEventByName -->
<!-- source: internal/component/iface/metric_daemon.go -- countBlocked, countConfigApply -->
<!-- source: internal/component/iface/link_queue.go -- linkEventQueue.push, resyncCarrierState -->
<!-- source: internal/component/iface/resolve.go -- onLinkEvent and sendLatest, the count of what was dropped -->
<!-- test: internal/component/iface/metric_link_test.go TestLinkEventCountsForTheInterfaceOfItsDevice -->
<!-- source: internal/component/iface/device_owner.go -- updateOwnedDeviceGauge -->
<!-- source: internal/component/iface/metric_ra.go -- raSubject, CountRAPeriodic, CountRASolicited -->
<!-- source: internal/plugins/iface/ra/sender_linux.go -- send call sites -->
<!-- source: internal/component/iface/metric_dhcp.go -- dhcpSubject, dhcpv6Subject, delegatedPrefixSubject, dhcpAutoSubject -->
<!-- source: internal/plugins/iface/dhcp/dhcp_address_fault_linux.go -- settleFamily, reportFamilyMetrics -->
<!-- source: internal/component/iface/metric_pppoe.go -- pppoeClientSubject, pppoeIPv6CPSubject, CountPPPoERenegotiation, RecordPPPoEIPv6CPOpened -->
<!-- source: internal/component/l2tp/pppoeclient/ipv6cp_client.go -- applyIPv6CP -->
<!-- source: internal/component/l2tp/pppoeclient/network_phase.go -- keepaliveLoop -->
<!-- source: internal/component/managed/hub/managed_serve.go -- NewManagedServer metric registration -->
<!-- source: internal/component/plugin/server/server.go -- NewServer write-watchdog hook -->
<!-- source: internal/component/plugin/process/manager.go -- SetMetricsRegistry, wireMetrics -->
<!-- source: pkg/plugin/rpc/conn.go -- fireWatchdog, SetWriteWatchdogHook -->

`ze_interface_messages_total{about="router-advertisement"}` splits unsolicited and
solicited Router Advertisements by `reason`: `reason="periodic"` counts only
unsolicited advertisements (excluding solicited ones), and `reason="solicited"`
counts advertisements that answered a Router Solicitation. A rise in `solicited`
with a flat `periodic` rate means hosts are joining the link.

`ze_interface_prefixes{about="delegated-prefix"}` counts the delegated prefixes
held by a unit or PPPoE client whose DHCPv6 configuration asks for prefix
delegation (`pd`), paired with `ze_interface_state{about="delegated-prefix"}`.
`ze_interface_state{about="pppoe-ipv6cp"}` tracks whether IPv6CP is `opened` or
`down` on IPv6-enabled PPPoE clients, and
`ze_interface_events_total{about="pppoe-client",result="renegotiated"}` counts
network-phase LCP renegotiations. Read together: `pppoe-ipv6cp` `opened` beside
`delegated-prefix` `waiting` or `missing` shows IPv6 up on the WAN with no
delegation for the LAN.

`ze_interface_members{about="bond"}` has two numbers for each bond of the
configuration. `configured` is what the configuration says, and it is there
before the first listing. `active` comes from the listing of each second, also
when the listing has no traffic counters for the bond. It is counted with
`bondMemberIsActive`, which `doctor-iface-bond-degraded` uses too. For
`802.3ad`, a member counts as active only when `mii-status` is `up` (when
reported) and `actor-state` contains both `collecting` and `distributing`. No
label has the mode of the bond, because the mode can change while the bond
exists. A bond without its device is `missing`, and one whose members the
listing does not have is `unreadable`. `active` keeps its last value in both
cases, so trust it in the state `present` only. Every other interface has the
state `not-configured` and no number, also a bond that somebody made by hand.
<!-- source: internal/component/iface/metric_bond.go -- bondObjects, writeConfiguredMembers, writeBond -->
<!-- source: internal/component/iface/doctor_bond.go -- bondMemberIsActive -->
<!-- test: internal/component/iface/rate_bond_test.go TestBondMetricsGauges -->

`ze_network_instance_interfaces` counts the interfaces whose master is the VRF
device that Ze made for the instance. `default` counts the interfaces that are in
no VRF device. The VRF devices count nowhere. An interface under a bridge or a bond
that is in a VRF device counts nowhere either, because the bridge or the bond
stands for it. When the VRF device is gone, the state is `missing` and the number is 0.
The listing of VPP has no VRF device. So with `interface backend vpp` each named
instance is `missing` with 0, and its interfaces count for `default`.
<!-- source: internal/component/iface/instance_metric.go -- instanceListing.writeInstances, instanceListing.instanceOfVRF, instanceListing.instanceOf -->
<!-- source: internal/plugins/iface/vpp/query.go -- vppInterfaceType -->
<!-- test: internal/component/iface/instance_metric_test.go TestInstanceMetricFollowsTheKernel, TestInstanceStateTellsGoneFromEmpty, TestDefaultInstanceCountsWhatNoInstanceHas -->

The LAN resolver's `ze_dns_resolver_queries_total` counts answered queries
only: a query dropped by the rate or the outstanding bound gets no reply and
is counted by `ze_dns_resolver_rate_limited_total` or
`ze_dns_resolver_dropped_total` instead. `ze_dns_resolver_cache_entries` is
published by the resolver's sweeper every 10 seconds and by a cache clear, so
it can lag the cache by that interval. What each label value means is in
[the LAN resolver design](https://github.com/ze-software/ze/blob/main/docs/architecture/dns/lan-resolver.md#metrics).

<!-- source: internal/plugins/dnsresolver/metrics.go -- buildMetrics, countQuery, cacheGauges -->

`ze_plugin_write_watchdog_total` increments when a plugin RPC write on a
transport that does not support `SetWriteDeadline` (SSH channels, `io.Pipe`)
stalls past the write-watchdog window (default 30s); the connection is then
closed (fail-fast). Deadline-capable transports (`net.Conn`) use write
deadlines instead and never contribute to this counter. The `transport` label
is a low-cardinality bucket (`stream`, `pipe`, `file`).

<!-- source: internal/plugins/trafficusage/metrics.go -- BindMetrics -->

<!-- source: internal/plugins/ospf/spf/computer.go -- SetMetrics -->
<!-- source: internal/plugins/ospf/spf/install.go -- SetMetrics and publishCounts -->

`ze_ospf_packets_dropped_total` counts transport drops before packet dispatch or
after a failed send. The Linux receive path currently emits reason
`malformed-ipv4` when a raw datagram is too short for an IPv4 header or its IHL
overruns the received bytes; `SendPacket` emits reason `send-error` when the
backend transmit call fails.
<!-- source: internal/plugins/ospf/transport/backend_linux.go -- deliverDatagram -->
<!-- source: internal/plugins/ospf/transport/transport.go -- SendPacket -->

Every per-instance and per-peer BGP reactor, BGP RIB, Adj-RIB-In, RPKI
validation, community-filter, and redistribute-replay series carries the
`network_instance` label (`default` for the default instance, or the VRF name
for a named network instance). When a named instance's `bgp` block is removed,
the BGP reactor and `bgp-rib` delete its gauge label cells so removed VRFs
leave no stale gauges behind. Shared process-wide cache gauges
(`ze_attr_pool_*`, `ze_rpki_vrps_cached`, `ze_rpki_sessions_active`) omit
`network_instance`. Each `ze_attr_pool_*` gauge has one series per pool of
`pool.AllNamedPools`, `labels` and `rib-out` included.
<!-- source: internal/component/bgp/plugins/rib/rib.go -- updatePoolMetrics -->
<!-- test: internal/component/bgp/plugins/rib/pool_metrics_test.go -- TestEveryRIBPoolHasGauges -->
<!-- source: internal/component/bgp/reactor/reactor_metrics.go -- initReactorMetrics, deleteInstanceSeries -->
<!-- source: internal/component/bgp/plugins/rib/rib.go -- SetMetricsRegistry, updateInstanceMetrics -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/metrics.go -- SetMetricsRegistry -->
<!-- source: internal/component/bgp/plugins/rpki/rpki.go -- SetMetricsRegistry -->
<!-- source: internal/component/bgp/plugins/filter_community/metrics.go -- buildMetrics -->
<!-- source: internal/plugins/redistribute/redistribute.go -- setMetricsRegistry -->

Every `ze_ospf_*` series carries the `network_instance` label (`default` for the
default network instance, or the VRF name for a named network instance). When a
named network instance is removed on reload or rollback, OSPF deletes its gauge
label cells so removed VRFs leave no stale gauges behind.
<!-- source: internal/plugins/ospf/instance.go -- metricInstance, deleteInstanceGauges -->

The two `ospf (iface)` series track the OSPFv2 Interface State Machine:
`ze_ospf_interface_up{area,interface,network_instance}` is 1 for active
point-to-point or broadcast interfaces and 0 for Down, passive, or loopback
records; `ze_ospf_dr_elections_total{interface,network_instance}` increments
when a broadcast interface's elected DR or BDR changes. The three
`ospf (neighbor)` series track the Neighbor State Machine:
`ze_ospf_neighbors{area,interface,state,network_instance}` gauges neighbours by
NSM state, `ze_ospf_adjacencies_full{area,network_instance}` gauges Full
adjacencies, and `ze_ospf_nsm_events_total{event,network_instance}` counts
state-machine events.

The eight `ospf (lsdb)` series track the RFC 2328 Section 13 flooding and
Section 14 aging machinery: `ze_ospf_lsdb_lsas{area,type,network_instance}`
gauges current LSDB entries, `ze_ospf_lsa_originations_total{type,network_instance}`,
`ze_ospf_lsa_refreshes_total{type,network_instance}`, and
`ze_ospf_lsa_purges_total{type,network_instance}` count self-LSA lifecycle
events, `ze_ospf_lsupdates_sent_total{interface,network_instance}` and
`ze_ospf_lsupdates_received_total{interface,network_instance}` count flooding
packets, `ze_ospf_lsacks_sent_total{interface,network_instance}` counts explicit
acknowledgements, and `ze_ospf_retransmissions_total{area,network_instance}`
counts retransmit-list resends.
<!-- source: internal/plugins/ospf/lsdb/lsdb.go -- SetMetrics, DeleteInstanceGauges -->
<!-- source: internal/plugins/ospf/lsdb/flooding.go -- ReceiveUpdate, RetransmitTick, sendAck -->

`ReceiveUpdate` increments the received-packet counter on entry, before interface
lookup and per-LSA validation. A packet whose LSAs all fail checksum, opaque-body
alignment, or the registered receive validator still increments this counter.
Those LSAs are skipped before installation, acknowledgement, or reflooding, so
the received count is not an accepted-LSA count.
<!-- source: internal/plugins/ospf/lsdb/flooding.go -- ReceiveUpdate -->
<!-- source: internal/plugins/ospf/instance.go -- setMetrics -->
<!-- source: internal/plugins/ospf/iface/iface.go -- setUpLocked, runElectionLocked -->
<!-- source: internal/plugins/ospf/neighbor/table.go -- setStateLocked, recordEventLocked -->

The five `ospf (spf)` series track route computation and install state:
`ze_ospf_spf_runs_total{area,network_instance}` and
`ze_ospf_spf_duration_seconds{area,network_instance}` report SPF scheduling and
runtime, `ze_ospf_routes_installed{type,af,network_instance}` reports the current
Loc-RIB-owned route count by OSPF path type, address family (RFC 5838), and
network instance, `ze_ospf_abr{network_instance}` is 1 only while this router
has an active backbone attachment and at least one other active area in that
instance, and `ze_ospf_summary_lsas{area,network_instance}` reports current
self-originated Summary-LSA count by area and network instance.
<!-- source: internal/plugins/ospf/spf/computer.go -- SetMetrics, Run, DeleteInstanceGauges -->
<!-- source: internal/plugins/ospf/spf/install.go -- SetMetrics, publishCounts, DeleteInstanceGauges -->

The two `isis (dis)` series are the Designated IS / pseudo-node metrics (broadcast
LANs): `ze_isis_dis_elections_total` counts DIS elections that changed the elected
DIS per level, and `ze_isis_pseudonode_lsps` gauges the pseudo-node LSPs this node
currently originates as the elected DIS per level. Every `ze_isis_*` series carries
the `network_instance` label (`default` for the default instance, or the VRF name
for a named network instance), and removing a named instance zeroes and deletes its
gauge label cells so no stale non-zero gauges linger.

The `isis (events)` series `ze_isis_lsp_change_events_refused_total{network_instance}` counts the
`lsp-change` events the event bus refused to publish. The bus refuses only an
event it does not know, so any sample above zero is a defect in Ze: the first
refusal per engine is also logged at WARN under `doctor-internal-defect` and raised as an
error event, and the later ones are only counted here.
<!-- source: internal/plugins/isis/events.go -- noteLSPChangeRefused -->

The `isis (auth)` series `ze_isis_auth_failures_total` counts IS-IS PDUs rejected
because authentication verification failed, by level, receiving interface, and
network instance. It
is incremented at the receive verify site (a PDU with no, wrong, or misordered
authentication TLV under configured auth) and is the operator's signal for a
key mismatch, a downgrade attempt, or a spoofed purge.

The four `isis (redistribute)` series track redistribution into IS-IS:
`ze_isis_redist_injected_total{source,afi,network_instance}` and
`ze_isis_redist_withdrawn_total{source,afi,network_instance}` count routes imported into IS-IS LSPs
(as TLV 135 IPv4 reachability or TLV 236 IPv6 reachability) and withdrawn, by
originating source (`connected`, `static`, `bgp`), address family
(`afi=ipv4`|`ipv6`), and network instance; `ze_isis_redist_inject_failures_total{source,network_instance}` counts
injections whose LSP re-origination failed; and
`ze_isis_lsp_reoriginations_total{level,network_instance}` counts the own-LSP re-originations that
redistribution drove, by level and network instance. Exporting IS-IS routes *out* to BGP uses the
generic `redistribute-orchestrator` counters, not an IS-IS-specific series.

The six `redistribute-orchestrator` series track the generic dispatch every
protocol shares. `ze_bgp_redistribute_events_received` counts route-change
batches taken off the bus. `_announcements` and `_withdrawals` count the entries
dispatched to a consumer. `_filtered_protocol_total` counts batches the loop
guard skipped. `ze_redistribute_chain_rejected_total{destination,source}`
counts the routes an import rule covers and its policy chain rejected, on the
incremental and the replay path; a route no import rule names into that
destination is not a chain's verdict and is not counted.

`ze_bgp_redistribute_replay_total{source}` counts routes replayed to a party
that arrived after a producer emitted. That party is either a BGP peer whose
session just established, or a destination protocol's consumer that just
registered. One counter serves both, labeled by the producing source rather than
by which of the two triggered it.
<!-- source: internal/plugins/redistribute/redistribute.go -- setMetricsRegistry -->

The four `isis (spf)` series track the shortest-path computation and its Loc-RIB
install: `ze_isis_spf_runs_total{level,network_instance}` counts Dijkstra runs per level and instance,
`ze_isis_spf_duration_seconds{level,network_instance}` is a histogram of each run's wall-clock
duration (buckets span 50us..500ms), `ze_isis_spf_nodes{level,network_instance}` gauges the node
count of the last run's graph, and `ze_isis_routes_installed{level,afi,network_instance}` gauges
the prefixes currently installed into the instance's Loc-RIB by level, address
family (`afi=ipv4`|`ipv6`), and network instance. The IPv6 install pass runs over the same shared SPF
tree, so the gauge is the only SPF series carrying an `afi` label.

The four `isis (transport)` series track the raw Layer-2 socket I/O:
`ze_isis_frames_sent_total{interface,network_instance}` and
`ze_isis_frames_received_total{interface,network_instance}` count frames transmitted and received
per circuit and network instance, `ze_isis_frames_dropped_total{interface,reason,network_instance}` counts frames
dropped on receive by reason, and `ze_isis_sockets_open{network_instance}` gauges the number of
open IS-IS raw L2 sockets per network instance.

The four `ospf (transport)` series track raw IPv4 and IPv6 protocol 89 socket
I/O: `ze_ospf_packets_sent_total{interface,type,network_instance}` and
`ze_ospf_packets_received_total{interface,type,network_instance}` count OSPF
packets transmitted and received per interface and network instance,
`ze_ospf_packets_dropped_total{interface,reason,network_instance}` counts
receive rejects and send failures, and `ze_ospf_sockets_open{network_instance}`
gauges open OSPF raw sockets per network instance. The `ospf (iface)` and
`ospf (neighbor)` series track interface state, DR/BDR election changes, NSM
states, Full adjacencies, and NSM events.

Dual-stack IPv6 (RFC 5308) adds **no new IS-IS series**: it sets `afi=ipv6` on the
labelled series above and on the SPF route-install gauge
`ze_isis_routes_installed{level,afi,network_instance}`. IPv4 uses `afi=ipv4`; the IPv6 install pass
runs over the same shared SPF tree.

## When ConfigureMetrics Runs

The hook does **not** fire while the plugin is being spawned. `runPluginPhase`
starts every process of a startup phase before it runs the tier-ordered
handshake, and the Prometheus registry is not created until the bgp plugin's
stage-2 `OnConfigure` builds the reactor, so at spawn time there is usually no
registry yet. `registry.InjectPluginMetrics` therefore defers the hook and
`registry.SetMetricsRegistry` drains the deferred set the moment a registry
exists; whichever of the two happens second performs the injection, exactly once
per plugin.

<!-- source: internal/component/plugin/registry/registry.go -- InjectPluginMetrics, SetMetricsRegistry -->
<!-- source: internal/component/plugin/server/startup.go -- runPluginPhase spawns before the tier handshake -->

Two consequences for a plugin author:

- Do not read your metrics struct during `init()` or at the top of `RunEngine`;
  load the atomic pointer at each metric update point, as step 3 above says.
- Declaring a `Dependency` on `bgp` does not order the injection. Dependencies
  order the 5-stage handshake, not the spawn the hook used to be bound to.

### Metrics owned by daemon callbacks

A callback that runs in the daemon registers its metrics with
`registry.InjectPluginMetrics` from its owner's `init()`, as the crash-capture
plugin does. The same deferred injection creates its counters when the daemon's
registry becomes available; without a registry, no exporter is created.

The `reject-asn` match condition uses this form: its list is compiled into the
daemon's BGP chain even when the plugin's command process runs forked.
`bgp-filter-path-asn` therefore declares no process `ConfigureMetrics` callback
for these counters. The command process must not publish a second copy of
daemon-owned observations.
<!-- source: internal/plugins/crashes/register.go -- init -->
<!-- source: internal/component/bgp/plugins/filter_path_asn/register.go -- init -->
<!-- source: internal/component/bgp/plugins/filter_path_asn/metrics.go -- setMetricsRegistry, rejectCounter -->


### A plugin run in its own process

A plugin the daemon forks (`bus { endpoint <name> { external { run ...; } } }`) cannot
reach the daemon's registry. Its runner, `cli.RunPlugin`, calls the same
`ConfigureMetrics` before `RunEngine`, with an `sdk.MetricsPublisher`: a
`metrics.Registry` that creates each metric in the daemon under the same name
and shape, over the `metrics-publish` RPC. The plugin's code does not change,
and a scrape of the daemon shows the same names and values as in-process.

The plugin decides how often the daemon learns of changes:

- a declaration is published at once, as soon as the plugin is running, so
  every name exists in the daemon from the start;
- updates accumulate in the plugin and are published every interval:
  `MetricsIntervalDefault` (5 seconds), or what the plugin sets with
  `Plugin.SetMetricsInterval` before `Run` (100 ms to one hour);
- `Plugin.FlushMetrics` publishes at once, and the last updates are published
  before the plugin acknowledges its removal (`bye`). A daemon stop closes the
  connection with no `bye`, so the changes of its last interval are not sent;
  the daemon is stopping, and nothing scrapes it.

What the plugin holds is bounded whatever the update rate: a counter's sum
since the last publish, a gauge's value, and one count and one sum per
histogram bucket. Deletion tracking holds only the labeled series the daemon
acknowledged, at most `rpc.MetricsSeriesMax`; repeated creation and deletion
between publishes does not accumulate a deletion log. Recreating a deleted
label replaces its previous value, and handles kept from the deleted series
cannot change its replacement.

A flush takes one snapshot and splits it into finite requests when necessary
to fit the RPC frame limit, applying declarations before deletions before
updates. A request the daemon did not take (an error, or no registry yet)
keeps its changes and the unsent tail for the next flush; requests already
acknowledged are not replayed. An increment made during startup is not lost.
Per plugin the daemon holds at most `rpc.MetricsDeclaredMax` names and
`rpc.MetricsSeriesMax` labeled series, with `rpc.MetricsOctetsMax` octets in all
their label values. A series past a limit, a label value
longer than `rpc.MetricLabelValueMax` octets, a name without the `ze_` prefix,
a name the daemon holds with another shape, a declaration too wide to fit an
RPC frame even alone, and a value that is not finite are not forwarded, each
with one WARN line. A name the daemon refuses gives back its labeled series and
its declared slot, and its handles update nothing. The plugin remembers
`rpc.MetricsDeclaredMax` refused names, so a repeat stays one WARN line. Past
that, a name the daemon refuses is remembered in the declared slot it keeps, and
a name the plugin itself refuses is not held: one further WARN line says later
refused names go unnamed. A name longer than `rpc.MetricNameMax` is never held
either. One WARN line covers all such names, showing the name cut at the limit.
Declaration admission uses its encoded size, not an
arbitrary label-name length limit; a fitting singleton is left to the actual
request writer. The label-value boundary is inclusive: 256 octets are accepted.
A restarted plugin declares its metrics again and carries on from the daemon's
values. A Go plugin outside this repository gets the same registry from
`Plugin.MetricsRegistry`.

**Subjects.** The code of a subject is the same in both places. The publisher
sends the subjects whose owner is the plugin that runs in the process, in the
flush that carries the other metrics, so no owner calls it. Each flush reads
the subjects and sends what the daemon does not have: a new object whole, then
what changed, and a raw total as the increase. What the daemon did not take goes
with the next flush. After the first `Reconcile` of a subject, the flush says
once that it is complete, also when it has no object. The daemon then removes
what an earlier process had sent and this one did not.

When the process ends, the daemon shows `unreadable` for each object that is on,
until a new process sets its states. The numbers stay and go on. The message and
each case are in `docs/architecture/api/process-protocol.md`, "Plugin metrics".

A Go plugin outside this repository declares a subject with
`Plugin.DeclareSubject` before `Run`, and gets the same `Subject`. Its owner is
the plugin itself:

```go
reach, err := plugin.DeclareSubject(sdk.SubjectDeclaration{
	Target: "probe", About: "reach", Labels: []string{"probe"},
	States:  []string{"up", "down", "unreadable"},
	Numbers: []sdk.NumberDeclaration{{Type: "runs_total", Kind: sdk.NumberCounter}},
})
```

The daemon refuses a subject that Ze or another plugin has, with one WARN line.
A set of states counts as one series in the limits, and a name counts again for
each `about`.

Label values MUST be valid UTF-8: the publisher refuses malformed bytes before
JSON can replace them and change a series' identity. A valid empty-string
label and the Unicode replacement character are accepted normally. `Delete`
returns false for malformed values or a label-value count that does not match
the vector; it cannot delete another valid label by resolving the same key.

The publisher also refuses an addition or observation if its resulting pending
aggregate cannot be represented as a finite `float64`. It logs the refusal
without changing the previously accepted value or histogram count. While a
request is unacknowledged, admission includes the values that request would
restore if it failed. Those retained changes remain bounded; an overflowing
operation cannot poison other labels or metrics. Once the request is
acknowledged, its values no longer constrain later deltas against a possible
restoration. A gauge can replace its value with `Set`. This is a transport
boundary, not parity with native Prometheus's support for infinite aggregates:
`metrics-publish` carries no non-finite JSON number.

<!-- source: internal/component/plugin/cli/cli.go -- withForkedMetrics -->
<!-- source: pkg/plugin/sdk/metrics.go -- MetricsPublisher, SetMetricsInterval, FlushMetrics, flushMetricsAtBye -->
<!-- source: internal/component/plugin/server/dispatch_metrics.go -- pluginMetricSet -->
<!-- source: pkg/plugin/sdk/metrics_subjects.go -- PublishSubjects, collectSubjects -->
<!-- source: pkg/plugin/sdk/metrics_subject_types.go -- DeclareSubject -->
<!-- source: internal/component/plugin/process/metric_objects.go -- metricObjects -->

## System RIB routing-view metrics

The existing `ze_systemrib_events_received_total` counter counts each accepted
nonempty authoritative selected-change batch, including a duplicate input that
produces no FIB change. Malformed batches and empty selected-feed idle polls do
not count. Route-change counters count the emitted forwarding effects separately.
Both placements retain their existing metrics registration and transport.
<!-- source: internal/component/sysrib/route_view_forwarding.go -- applySelectedBatch -->

The system RIB's routing-view monitor creates three scalar metrics through
`Plugin.MetricsRegistry` before `Run`. The SDK's existing publisher carries
them in both placements; the monitor starts no publisher of its own.
<!-- source: internal/component/sysrib/doctor_route_view.go -- newRouteViewHealth -->

| Metric | Meaning |
|--------|---------|
| `ze_rib_view_resync_total` | Reconstruction attempts after the initial consumer starts, including selected-view reset and local capture overflow. |
| `ze_rib_view_pending_prefixes` | Distinct prefixes held in an incomplete selected snapshot or collected forwarding work awaiting reconciliation. |
| `ze_rib_view_ready` | One after the view and its forwarding output synchronize; zero during initialization, reconstruction, failure or shutdown. |
<!-- source: internal/component/sysrib/doctor_route_view.go -- beginResync, setPending, markSynchronized, fail, stop -->

These names have no labels, so route prefixes and session tokens cannot grow
their series. The `ze_rib_view_` names describe the shared routing-view
transport; the existing system RIB metrics retain `ze_systemrib_`.
<!-- source: internal/component/sysrib/doctor_route_view.go -- newRouteViewHealth -->
<!-- source: internal/component/sysrib/route_view_worker.go -- readSelected -->
<!-- source: internal/component/sysrib/route_view_worker_operations.go -- reopen, collect -->

## NopRegistry Fallback

When telemetry is disabled in config, plugins receive a `NopRegistry` that returns
no-op metric implementations. The nil-check on the atomic pointer handles the case
where `ConfigureMetrics` is never called at all (plugin loaded without a metrics
registry). A forked plugin always receives its publisher; with telemetry
disabled the daemon creates the published metrics in the `NopRegistry`, so
they vanish there exactly as an in-process plugin's do.

<!-- source: internal/core/metrics/nop.go -- NopRegistry -->

## The Task Panic Counter

A plugin with a task that handles network input (a receive goroutine, a
session read loop, a request handler) guards it with `internal/core/taskguard`,
and the guard owns `ze_task_panics_total{component,task}`. The plugin does not
declare the metric itself:

1. Build one `taskguard.Guard` per component with `taskguard.New(component, log)`,
   and declare each task once with `Guard.Task(name, restart)`. `restart` says in
   plain words what brings the unit back.
2. Call `Guard.SetMetricsRegistry(reg)` from `ConfigureMetrics`. A panic
   recovered before the registry arrived is added then, so none is lost.
3. Defer `task.Contain(describe, end)` directly at the top of the task. It logs,
   counts and writes the crash record, then calls `end` to tear the unit down.

The name and labels are one declaration (`taskguard.MetricName`), so every
component registering it shares one vector. The log line and the crash record
are described in `docs/architecture/diagnostics/crash-capture.md`, "Recovered
panics".

<!-- source: internal/core/taskguard/guard.go -- New, Guard.Task, Guard.SetMetricsRegistry, Task.Contain -->

## Which Plugins Need Metrics

Not every plugin needs metrics. NLRI codec plugins (flowspec, evpn, labeled, etc.)
are stateless encoders/decoders with no runtime state to observe. Only plugins
with state machines, caches, or I/O operations benefit from metrics.

| Has metrics | No metrics needed |
|-------------|-------------------|
| Plugins with route state (rib, sysrib, persist) | NLRI codecs (bgp-nlri-*) |
| Plugins with external I/O (fib-kernel, rpki) | Pure capability-only plugins |
| Plugins with timers/state machines (gr, watchdog) | Format/encoding plugins |
| Plugins that drop or withhold routes (bgp-role, bgp-filter-path-asn) | |
| Plugins that rewrite received routes (bgp-filter-community) | |

A plugin that can refuse a route needs metrics even if it holds no state: a
suppression is invisible to the operator otherwise. `bgp-role` was once listed
as capability-only, but it filters every UPDATE on ingress and egress, so each
of its refusal paths carries a reason-labeled counter.

A route filter is the same case. `bgp-filter-path-asn` refuses a route whose
AS_PATH carries a listed ASN. A match naming a list that is not defined is
refused at config load, so no fail-closed reject reaches the counter, and its
`reason` label has the one value `listed-asn`. A `position` label says where in
the path the match was, so an operator reads which rule is eating the routes
rather than only how many. The peer is in the log line: a peer address in a label would grow the
series count with the session count.

<!-- source: internal/component/bgp/plugins/role/metrics.go -- recordDrop -->
<!-- source: internal/component/bgp/plugins/role/otc.go -- decideOTCIngress, OTCEgressFilter -->
<!-- source: internal/component/bgp/plugins/filter_path_asn/metrics.go -- rejectCounter -->

A filter that rewrites a received route is the same case again: the route is
the only trace of the rewrite. `bgp-filter-community` counts the values its
own-GA scrub removes (RFC 7454 Section 11), labelled `width` (`standard` or
`large`); the routes its RFC 8195 relation tag is written to; and the BLACKHOLE
routes its RFC 7999 Section 3.2 guard adds a propagation community to, labelled
`community` with the YANG keyword (`no-export` or `no-advertise`). Each is
counted after the rebuild that applies it succeeded, never where the change is
only computed. The registry arrives through the plugin's
`Registration.ConfigureMetrics` hook (`filter_community/register.go`), before
the plugin's engine runs.

The route server counts the control-community edits it makes for its clients.
`ze_bgp_rs_prepend_applied_total` counts the UPDATEs written to a client that
carry the AS_PATH prepend a route's large control community requested for that
client (RFC 7947 Section 2.2.2.1), and
`ze_bgp_rs_large_control_community_stripped_total` counts the LARGE_COMMUNITY
values in the route server's own namespace removed from them. Both rails count
each UPDATE once it is queued for the client: a client the egress filters
refused, a failed rebuild and a withdrawal count nothing, and a received UPDATE
split into several sections counts once per section, because each section
carries the edit.

<!-- source: internal/component/bgp/plugins/filter_community/metrics.go -- recordScrub, recordRelationTag, recordBlackholeGuard -->
<!-- source: internal/component/bgp/plugins/filter_community/register.go -- ConfigureMetrics -->
<!-- source: internal/component/bgp/reactor/forward_rs_community.go -- recordRSCommunityEdits -->

## Reference Implementation

The bgp-rib plugin (`internal/component/bgp/plugins/rib/`) is the reference
implementation. It demonstrates all aspects: registration callback, metrics struct,
atomic pointer, periodic update loop, and per-peer label cleanup.

## Shared local series holders

SDK gauge and histogram vector handles expose the optional
`sdk.SeriesRetainer` capability. A Go plugin imports
`github.com/ze-software/ze/pkg/plugin/sdk` to name both `sdk.SeriesRetainer` and
its `sdk.SeriesLease` result. These public aliases expose the canonical
retention contract; they introduce no wrapper or separate lease type.
The registry and vector interfaces do not require the optional capability,
so check it before starting work that depends on shared series cleanup:

```go
vector := p.MetricsRegistry().GaugeVec("ze_login_quality", "Login quality.", []string{"login"})
retainer, ok := vector.(sdk.SeriesRetainer)
if !ok {
    return fmt.Errorf("login quality metrics require sdk.SeriesRetainer")
}
lease, err := retainer.RetainSeries(username)
if err != nil {
    return err
}
defer lease.Release() // after this holder's final update
vector.With(username).Set(0.25)
```

`RetainSeries` borrows the original family and label set without changing the
metric publication protocol. Acquire successfully before the first `With`
update and release after the last one. Ordinary `Delete` refuses while any
holder remains; the final release uses the existing deletion publication.
Copies of a lease share release state, so repeated `Release` calls are safe
and cannot release a later holder of the same labels. A zero lease has no
effect.

`RetainSeries` returns an error for invalid labels, refused families or the
publisher's series limit. The error preserves the actual declaration,
label-count, UTF-8, label-size or capacity refusal so the caller can report its
cause. Retention returns that error without invoking a logging callback;
ordinary `With` keeps its existing warning policy. Both use the same admission
producer and preserve the UTF-8 and label-size boundaries. A reservation publishes
no value; ordinary `With` makes it visible. On an unsupported capability or
failed admission, return the error before starting the dependent work; do not
continue with unchecked deletion or treat the refusal as disabled telemetry.
The publisher keeps no released label sets in its custody map.
<!-- source: pkg/plugin/sdk/metrics_series.go -- SeriesRetainer, SeriesLease -->
<!-- source: pkg/plugin/sdk/metrics.go -- publishedVec.RetainSeries -->
