# Spec: metrics-one-form-1-interfaces

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | plugin |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | Monitoring reports wrongly today, and a rename after the first release breaks the dashboards and alerts of every operator |
| RFC gaps | - |
| Depends | - |
| Phase | 5/7 |
| Handoff | - |
| Updated | 2027-01-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

First child of `plan/release/fixes/spec-metrics-one-form-0-umbrella.md`. It builds three things:

1. The shared code that makes all the metrics of an object appear when the configuration adds the object, changes only values after that, and takes them away when the object leaves.
2. The check that refuses a commit with a metric outside the one form.
3. The metrics of the interfaces, with DHCP, in that form.

What is wrong today for an interface:

- A configured interface whose card is missing has no metric. An alert on it never fires.
- When Ze cannot list the interfaces, every number keeps its last value. The graph looks healthy.
- No metric of Ze's own says whether the link of an interface is up.
- `ze_iface_dhcp_address_held` exists only for a unit with DHCP. Its 0 means "has had none yet" and also "lost it".
- A client that never got a delegated prefix has no `ze_iface_delegated_prefixes_held`. The alert that the monitoring guide prints never fires for it.
- The label `mode` of the two bond metrics changes when the bond changes. The old series stops.
- A counter of link events appears with its first event, so `increase()` misses that event.

The rule is `plan/records/ruling-metric-series-always-present.md`. The form is "Naming Policy" in `docs/plugin-development/metrics.md`. This spec does not repeat them.

This child owns 27 rows of `docs/plugin-development/metric-names.tsv`. The column `child` of that list decides: these rows have `1` there. Two rows that start like them belong to others:

| Row | Goes to | Why |
|-----|---------|-----|
| `ze_iface_owned_devices` | child 5, the other services | Its target is the plugin |
| `ze_iface_backend_timeouts_total` | child 4, VPP | Its target is the data plane |

## Required Reading

### Architecture Docs
- [ ] `plan/records/ruling-metric-series-always-present.md` - the rule, whole
  → Decision: the state of a feature is on every object. Its numbers are only where the configuration turns the feature on.
  → Constraint: a metric goes when its object leaves the configuration or the system, and for no other reason.
- [ ] `docs/plugin-development/metrics.md` - "Design decisions", "Facts", "A Series Is Always Present", "Naming Policy", "Raw Counters and Netdata Names", "A plugin run in its own process"
  → Constraint: a number and the state that says whether to trust it have the same `about`. So no subject is without states.
  → Constraint: the kernel can set its counters back. So the traffic totals do not show that count. They are counters of what Ze has counted from it.
  → Constraint: a forked plugin publishes over `metrics-publish`. The daemon knows its metrics only from there.
- [ ] `docs/architecture/config/transaction-protocol.md` - "Completion"
  → Constraint: a commit that works in one plugin can still be refused by another. `config-complete` says to each owner whether the whole reload was accepted.
- [ ] `docs/architecture/decisions/001-pull-model-metrics.md` - the metrics model
  → Constraint: the code that knows a value pushes it. A scrape calls no feature.
- [ ] `docs/architecture/module-tiers.md` - where a package lives
  → Constraint: `internal/core` imports nothing from a component. The owner of a metric registers downwards.
- [ ] `docs/architecture/plugin/plugin-system.md` - registration, process boundary, the SDK
  → Constraint: the SDK stays generic. An external program never borrows a compiled declaration by its name.
- [ ] `docs/architecture/le-tooling.md` - where a check lives
  → Constraint: `le` does not load Ze. The check reads Go source, and a test that asks Ze's own registry lives with Ze.
- [ ] `ai/doors/system.md` - registration, process boundary, compile tags
  → Constraint: a feature registers from `init()` and edits no central list. A build without the feature still compiles.
- [ ] `docs/architecture/iface/README.md` - the pages of the interfaces
  → Constraint: a leaf that only VPP has comes from the VPP module. No subject here depends on one.

**Key insights:**
- One number stored for a whole set of states makes "two states at 1" impossible. A scrape then needs no lock over several metrics.
- The label list belongs to the subject (`about`) and not to the name. So no list of names is needed.
- What a commit removes is not gone until the whole reload is accepted. So objects are added at the apply, and taken away at the end of the reload.
- iface, iface-dhcp and iface-ra run inside the daemon only (`RunsInProcessOnly`). The forked case needs the fixture plugin as its proof.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/core/metrics/prometheus.go` - `GaugeVec` and the other five answer a known name with the first metric made under it, whatever labels the second caller passes. `SeedGaugeSeries` holds `seedMu` while it sets the first value, and `promGaugeVec.Collect` holds it while it hands over the series.
- [ ] `internal/core/metrics/series_custody.go` - `SeriesCustody` counts the holders of one series and refuses to delete it while one remains
- [ ] `internal/core/metrics/shape.go` - `Shape` says with which kind, labels and buckets a name was made
- [ ] `vendor/github.com/prometheus/client_golang/prometheus/registry.go` - `Registry.Register` refuses a second label list under one name for a collector that describes itself, and accepts it from one that describes nothing ("unchecked"). `Gather` takes metrics from a channel that holds 1,000 (`capMetricChan`) and reads each value when it takes it out (`processMetric`). One name must have one help text.
- [ ] `internal/component/iface/rate.go` - `rateTracker.collect` runs each second. It returns at once when there is no backend or when `ListInterfaces` fails. `cleanStaleIfaceMetrics` deletes the series of a device that left the listing.
- [ ] `internal/component/iface/instance_metric.go` - counts the members of each named network instance. A missing VRF device and an empty instance both give 0. It reads the published configuration from `runningConfig`.
- [ ] `internal/component/iface/config_apply.go` - `applyAndPublish` publishes the new configuration and then applies it. `applyOrRepublish` publishes the running one again when the apply failed. An undo calls `applyAndPublish` directly (`instance_undo.go`, `instance_owed.go`, `backend_switch.go`). `applyOwedConfig` applies a configuration that was put off, and publishes nothing.
- [ ] `internal/component/iface/resolve.go` - `resolver.selectedDeviceFor` finds the device of a configured name. `setResolverConfig` is the only place that changes the published configuration, `runningConfig`.
- [ ] `internal/component/iface/register.go` - `applyPendingConfig` stops the clients that the new configuration drops, applies it, and starts clients. `OnConfigComplete` learns with `Accepted` whether the whole reload was accepted, and `members.completed` answers there whether the last open reload ended. `reconcileDHCP` starts and stops the DHCP clients. It returns at once without a client factory, and skips a client that could not be created, with one WARN line.
- [ ] `internal/plugins/iface/dhcp/dhcp_address_fault_linux.go` - `familyState` knows what one address family of a client has. `heldGauge` keeps its values until a registry is there.
- [ ] `internal/plugins/iface/dhcp/register.go` - the clients run in the interface plugin, and not in a process of iface-dhcp
- [ ] `internal/plugins/iface/vpp/query.go` - `attachVPPIfaceStats` leaves `Stats` nil when the counters were not read
- [ ] `internal/component/l2tp/pppoeclient/metrics.go` - `recordIPv6CPOpened`, which only a client with `ipv6 enabled` reaches, and `countRenegotiation`
- [ ] `internal/component/vpp/lifecycle_metrics.go` - `recordVPPLifecycleState` writes each state of the list, one after the other
- [ ] `internal/component/bgp/reactor/reactor_metrics.go` - `seedInstanceSeries` makes five counters at 0 when an instance appears
- [ ] `internal/component/plugin/server/dispatch_metrics.go` - `pluginMetricSet` holds what forked plugins publish, by the name of the block. `opMetricsPublish` applies the changes one by one, outside the lock. An update of a counter carries the increase, and one below 0 is refused. Nothing marks the values of a plugin that died.
- [ ] `pkg/plugin/sdk/metrics.go` - `MetricsPublisher.publish` takes one snapshot and sends it in one or more requests. `seriesForLocked` refuses a series past the limit.
- [ ] `pkg/plugin/rpc/metrics.go` - the limits: 512 names, 4,096 series
- [ ] `internal/component/plugin/process/manager.go` - `RecordCrash`, called with the name of the block for every unexpected exit of a plugin that ran; `RegistrationOf`, which gives the registration of a block; `restart`, which takes the old process out of its slot, waits for its end, starts the new one, and gives up after too many starts; `Unconfigure`
- [ ] `internal/component/plugin/process/stopped.go` - `HeldDown` saves what the manager holds for a plugin that is down, two gauges among it. `RestoreStopped` puts it back, and ends with `recordStoppedLocked`
- [ ] `internal/component/plugin/server/startup_optional.go` - a reload reads `HeldDownOf` before it starts such a plugin. `restoreHeldDown` puts it back when the reload was refused
- [ ] `internal/component/plugin/server/failure_policy.go` - `superviseProcess`, `applyFailurePolicy` and its early returns
- [ ] `internal/component/plugin/registry/registry.go` - `SetMetricsRegistry` hands the registry to each plugin once
- [ ] `internal/le/commit/changecheck/changecheck.go` - `Register` adds a check that `./le commit create` runs on the files of the commit
- [ ] `internal/le/arch/refusebydefault/change.go` - the model of such a check

**Behavior to preserve:**
- `ze show interface rate` and the other readers of `rateTracker` keep their rates. Only the metrics go.
- The DHCP fault in `ze show doctor`, its grace of one minute and its texts.
- The Netdata-compatible metrics: names, labels and values.
- The raw registry methods, for the metrics that later children convert and for the Netdata collectors.

**Behavior to change:**
- The 27 old names go. The new ones are in "The subjects of an interface".
- The traffic totals are counters of what Ze has counted, and no longer gauges with the count of the kernel.
- A plugin of its own process may hold 262,144 series, and its states become `unreadable` when it dies.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Push-model registry | `internal/core/metrics/metrics.go` `Registry` | Six ways to create a metric by name | Extends: a subject is a seventh, an additive capability as `ShapeReader` is. About 30 test doubles implement `Registry`, so the interface itself does not change |
| First value before a scrape | `internal/core/metrics/prometheus.go` `SeedGaugeSeries` | No scrape sees the 0 that a new gauge starts with | Not enough for a state. It guards one series, and the lock ends when `Collect` returns. `Gather` reads the values later, from a channel that holds 1,000. So two series of a set can be read before and after a change. The BGP child removes it with its last caller |
| Shared custody of a series | `internal/core/metrics/series_custody.go` `SeriesCustody`, `SeriesRetainer` | Deletes a series after its last holder let go | Does not apply: a subject has one owner. It knows nothing of states or of first values. It stays for third-party plugins |
| Shape of a name | `internal/core/metrics/shape.go` `Shape` | Refuses a forked plugin that uses a name in another way | Extends: a name of a subject has a kind of its own, so a raw metric under that name is refused |
| Counters at 0 for an instance | `internal/component/bgp/reactor/reactor_metrics.go` `seedInstanceSeries` | Makes five series when an instance appears | The model for numbers. The BGP child replaces it |
| One series for each state | `internal/component/vpp/lifecycle_metrics.go` `recordVPPLifecycleState` | Writes every state | The model for states. It lacks the single step and the value `unreadable`. The VPP child replaces it |
| Values kept until a registry is there | `internal/plugins/iface/dhcp/dhcp_address_fault_linux.go` `heldGauge` | One map and one lock for one metric | Replaced: the shared code does it for every subject |
| End of a reload, and its answer | `internal/component/iface/register.go` `OnConfigComplete`, `internal/component/iface/instance_owed.go` `openReloads`, `internal/component/iface/commit_hold.go` `commitHolds.end` | Each owner learns whether the whole reload was accepted. The interfaces keep what a refused commit must give back until then | Extends: the objects that a commit drops leave at the same point. No other mechanism says that a reload is accepted |
| State of a plugin that was down before a reload | `internal/component/plugin/process/stopped.go` `HeldDown`, `HeldDownOf`, `RestoreStopped`; `internal/component/plugin/server/startup_optional.go` `restoreHeldDown` | A refused reload puts back the configuration, the recorded stop, the restarts and two gauges of a plugin that it had started | Extends: it also holds the objects of that plugin, with their states and numbers, and for each subject whether the plugin had said `complete` |
| Metrics of a forked plugin | `pkg/plugin/sdk/metrics.go` `MetricsPublisher`, `internal/component/plugin/server/dispatch_metrics.go` `pluginMetricSet` | Sends declarations, deletions and changes | Extends the same message. It lacks states, the death of the plugin, and the objects that left while it was dead |
| Checks at commit | `internal/le/commit/changecheck` `Register` | Runs each registered check on the files of a commit | Extends with one check |
| List that only shrinks | `docs/architecture/module-tiers.md` "What the gate enforces" | A new violation and a stale row both fail | The same rule, with the list of old names as the list |

## Design documents

The rows that bear on this design come first. The others are on pages that the derivation lists because `internal/component/iface`, `internal/component/plugin/server` and `pkg/plugin/sdk` are large packages. "Not touched" means that this design changes nothing of what the row decides.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/plugin-development/metrics.md` | Design decisions | decision row | "An object that exists has every metric of its kind, always." | agrees | The series of an object are made in one step and removed in one step. Each situation has a state: a feature that is off, one that is configured and has no client, and one that nobody can read |
| `docs/plugin-development/metrics.md` | Design decisions | decision row | "Every metric of Ze's own has one form" | agrees | The shared code builds the name from the target and the type, so no owner can write another |
| `docs/plugin-development/metrics.md` | Design decisions | decision row | "The Netdata-compatible metrics keep the names and the labels of Netdata as they are" | agrees | The check lets the package of these metrics through. Its code is not edited |
| `docs/plugin-development/metrics.md` | Design decisions | decision row | "The first row above is narrowed for a feature that an object does not use." | agrees | An object that is off has the state and no number |
| `docs/plugin-development/metrics.md` | Design decisions | decision row | "The name from the configuration says which BGP peer a metric is about" | agrees | No BGP metric is changed. An interface also has its configured name |
| `docs/plugin-development/metrics.md` | Design decisions | decision row | "A label holds only values that Ze or its configuration lists." | agrees | Each option is in the declaration. A value outside it is refused |
| `docs/plugin-development/metrics.md` | Design decisions | decision row | "Ze publishes no value" | agrees | The four rates of an interface go |
| `docs/plugin-development/metrics.md` | Naming Policy | the words in `about` rest on it | "The words are those of the configuration." | agrees | The configuration says `ipv4 { dhcp }`, `ipv6 { dhcpv6 }` and `pppoe-client`, so the subjects are `dhcp`, `dhcpv6` and `pppoe-client`. The page shows `address-ipv4` as its example, which no metric has. The example becomes `dhcp` |
| `docs/plugin-development/metrics.md` | Naming Policy | rule 4, on which each subject rests | "A state says whether a number can be trusted." | agrees | Every subject has states, and its numbers stand under the same `about`. A declaration without states is refused |
| `docs/plugin-development/metrics.md` | Facts | the unchecked collector rests on it | "A collector of `client_golang` that describes no metric is unchecked: `Registry.Register` compares its label names and its help text with no other collector, and `Gather` checks no descriptor for it, so two lists of labels can stand under one name." | agrees | The shared code is one such collector |
| `docs/plugin-development/metrics.md` | Facts | what the shared code must check itself | "For every collector, an unchecked one included, `client_golang` demands one help text and one kind for all metrics under a name, and refuses a second metric with the same name and the same labels. `Gather` then returns an error." | agrees | The shared code makes the help text from the name, refuses a second kind, and every line has an `about` with one owner |
| `docs/plugin-development/metrics.md` | Naming Policy | the target `daemon` rests on it | "A thing that there is only one of has no "which one", because there is nothing to tell apart." | agrees | The names of Ze itself have `about` and the options in the brackets, and no label for the target |
| `docs/plugin-development/metrics.md` | A Series Is Always Present | the start of a raw total rests on it | "Never write 0 for something that could not be read." | agrees | A raw total is what Ze has counted for the object. Before the first reading that is 0, and the state beside it is `unreadable` |
| `docs/plugin-development/metrics.md` | Facts | one value for a set of states rests on it | "`Gather` of `client_golang` takes the metrics of a collector from a channel that holds 1,000, and reads the value of each when it takes it out, so a value can change after the collector handed the metric over." | agrees | The shared code copies the one value before it prints the set |
| `docs/plugin-development/metrics.md` | Facts | a counter after a restart of Ze rests on it | "The page on functions of Prometheus says of `rate()` and `increase()` that breaks in monotonicity, such as counter resets due to target restarts, are automatically adjusted for." | agrees | Every counter starts at 0 with Ze, and for no other reason |
| `docs/plugin-development/metrics.md` | Facts | two lists of labels in one query | "The data model page of Prometheus says that labels with an empty label value are considered equivalent to labels that do not exist." | agrees | A label that does not apply is not written |
| `docs/plugin-development/metrics.md` | Facts | the limit in AC-22 | "The default of `scrape_timeout` of Prometheus is 10 seconds." | agrees | A scrape with 1,000 interfaces must take a tenth of it |
| `docs/architecture/decisions/001-pull-model-metrics.md` | Decision | the design rests on it | "Do not introduce a half pull-model beside the registry model." | agrees | Features push each change into the shared code. A scrape prints what was pushed and calls no feature |
| `docs/architecture/decisions/001-pull-model-metrics.md` | Consequences | the design rests on it | "Metric names remain local to the owning component or plugin for now." | agrees | Each owner declares its subject in its own package |
| `docs/plugin-development/metrics.md` | Raw Counters and Netdata Names | the kind of a raw total | "therefore exports raw kernel and VPP error counters as `GaugeVec` with the" | departs | A raw total of a subject is a counter in the scrape. The reason of the page is that the count of the kernel can fall. The shared code adds up what each reading gained, and that never falls. See "Documents departed from" |
| `standards/rfc/short/rfc5072.md` | Compliance Checklist | the state `opened` rests on it | "[RFC5072-2-1] [MUST] Before any IPv6 packets may be communicated, PPP MUST reach the network-layer protocol phase, and the IPv6 Control Protocol MUST reach the Opened state." | agrees | `opened` is this state and `down` is every other one, as in the metric of today. No protocol of a peer is changed, so no other standard bears on this work |
| `docs/architecture/module-tiers.md` | What the gate enforces | the design rests on it | "can only shrink. An empty baseline means zero exceptions." | agrees | The list of old names follows it |
| `docs/architecture/plugin/plugin-system.md` | The SDK stays generic | the design rests on it | "carries no plugin-specific code." | agrees | The SDK gets the types of a subject, and no subject |
| `docs/architecture/le-tooling.md` | Design decisions | decision row | "are separate programs, and `le` contains no tool that loads Ze." | agrees | The check reads Go source. The test that lists the linked subjects lives with Ze |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision row | "Every engine operation names the message it carries or `none` with a reason" | agrees | No operation is added. `metrics-publish` gains fields |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision row | "Every shipped optional feature is default-on and compile-out-able" | agrees | A subject is declared in the package that holds its configuration, so it leaves the build with that package. No always-on code imports a gated one |
| `docs/architecture/plugin/component-boundaries.md` | Design decisions | decision row | "the code should only import subsystem/plugin which are used" | agrees | Every owner imports `internal/core/metrics` only |
| `docs/architecture/config/transaction-protocol.md` | Design decisions | decision row | "A commit or a reload that fails leaves everything as it was" | agrees | What a commit drops leaves only when the whole reload ended and was accepted. After a refusal the objects of before are there with the numbers that Ze counted, and the new ones go. A plugin that was down gets its objects back with its other state |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision row | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | A declaration starts nothing |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision row | "runs as one VRF-aware process serving all network instances" | agrees | One plugin has one set of subjects, and the instance is a label |
| `docs/architecture/core-design.md` | Design decisions | decision row | "Keep existing plugin failure handling." | agrees | A plugin that dies is handled as today. The metrics only say it |
| `docs/features/interfaces.md` | Design decisions | decision row | "MTU, MAC address, and interface/IP migration are declarative" | agrees | Nothing here changes an interface |
| `docs/features/interfaces.md` | Design decisions | decision row | "claims every discovered device by default" | agrees | Not touched: a device in the metrics is not claimed |
| `docs/features/interfaces.md` | Design decisions | decision row | "takes only an explicit answer" | agrees | Not touched |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision row | "A refresh that fails keeps the stored list" | agrees | Not touched: a later child converts that metric |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision row | "A peer filtered by IRR does not start until its list is downloaded." | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision row | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Not touched: metrics go the other way |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision row | "At boot, a plugin that only an optional dependency edge loads" | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision row | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | Not touched |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision row | "is a dependent gate of `ze_bgp`" | agrees | Not touched |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision row | "Proactive dataplane drift sweep interval is configured by YANG leaf" | agrees | Not touched |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision row | "drift checks compare `missing`, `extra`, and `mismatch`" | agrees | Not touched |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision row | "Dataplane drift checks use one subsystem name per dataplane owner" | agrees | Not touched |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision row | "Drift is checked periodically, and by hand once at any time." | agrees | Not touched |
| `docs/architecture/le-tooling.md` | Design decisions | decision row | "Publish development documentation under" | agrees | Not touched |
| `docs/architecture/le-tooling.md` | Design decisions | decision row | "Use the feature catalogue for discovery" | agrees | Not touched |
| `docs/architecture/le-tooling.md` | Design decisions | decision row | "Validate rendered examples using the checkout's daemon" | agrees | Not touched |
| `docs/architecture/le-tooling.md` | Design decisions | decision row | "For Codex CLI, use the in-process adapter and verified reads." | agrees | Not touched |
| `docs/architecture/le-tooling.md` | Design decisions | decision row | "hands the building of an appliance image to `ze-host`" | agrees | Not touched |
| `docs/architecture/le-tooling.md` | Design decisions | decision row | "When a child spec closes, a page corrected in a commit of its own umbrella counts as corrected." | agrees | Not touched: each phase corrects its own pages |
| `docs/architecture/core-design.md` | Design decisions | decision row | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | Not touched: no configuration is added |
| `docs/architecture/core-design.md` | Design decisions | decision row | "A configuration that holds such a mismatch is refused at daemon start" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision row | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision row | "Every data-plane selector names the plane it programs" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision row | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision row | "Egress export chains configure next-hop rewriting through one underlying" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision row | "are BGP engine steps compiled into `policychain.Chain`" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision row | "Within an export chain, explicit next-hop sets" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision row | "Explicit next-hop addresses in" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision row | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision row | "Every automatic filter-chain member Ze inserts" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision row | "Ze always starts. The configuration of one service never makes" | agrees | Only a defect of Ze in a declaration stops the start, and no configuration can cause one |
| `docs/architecture/core-design.md` | Design decisions | decision row | "Traffic that the configuration sends through a tunnel goes through the tunnel, or Ze drops it." | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision row | "The rule of 2026-11-23 above, that a configuration which holds a feature" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision row | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision row | "Each plugin registers its own implied entry in" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision row | "fails at boot, ze keeps only the management plane running" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision row | "reaches the peers without the reactor lock" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision row | "The two reactor commands that write to a peer's session under the reactor lock" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision row | "An incomplete BGP peer definition, an undecodable peer family" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision row | "An accepted configuration commit retries every BGP neighbour" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision row | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision row | "Table-0 MPLS ingress pushes flow through" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision row | "authorization profiles that `docs/guide/authorization.md` promises" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision row | "A BGP prefix-list entry may name an address group" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision row | "Ze accepts by default a second BGP session whose neighbor presents a router-id" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision row | "left out because its configuration was refused, and refusing to start is not the answer either" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision row | "rows above stand with the earlier-configuration start path: a service" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision row | "By default a long-lived stale route is to be withheld" | agrees | Not touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision row | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support." | agrees | Not touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision row | "Interface and neighbor change re-advertisement runs the first flip immediately" | agrees | Not touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision row | "The unit of an interface or neighbor change re-advertisement is the candidate family" | agrees | Not touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision row | "A peer's link scope is published by the watch fan-out" | agrees | Not touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision row | "A commit that removes an address BGP uses is refused." | agrees | Not touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision row | "The loss of its local address does not stop an established session." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "The pipe wins: a command path names the subject and stops" | agrees | No command of `ze` is added or changed. This holds for every row of this page |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "A pipe operation works on the answer of the command before it." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "When BGP graceful restart is enabled, reserve storage for its restart marker" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "a record holding scalar keys beside a nested list" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "are retired into `show bgp`" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "are declarative through configuration editing and `commit`; no `request interface` command" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "stay: they change the machine's state directly" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "Each operational subject owns one rich, logically nested data tree." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "are standard pipe commands across subjects." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "fits the terminal horizontally." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "Identity-keyed maps no longer exist in" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "field names across all five `show bgp` peer-row commands" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "Uniform route payload shape and pipe lookup" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "keys declares one default selector" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "When the one word typed after a command names a view that command registers" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "A word left over after a command's declared grammar" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "keys, the type of the key's value, and has its default key" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "the value is a registered BGP address-family name only" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | Not touched. The metrics follow the same rule: no old name stays |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "A command may not register a view" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "A configured object whose name is the word of a child command" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "is an IP form and only an IP form, as on other routers" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "is pre-processing: it narrows the command's own data" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "The BGP peers are their own subject" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "answers the peer rows themselves, a list, not the overview record" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "answers the BGP summary as the summary command of the other NOSes does" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "the state cell of each peer of" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "A transition row of" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "Every operational JSON key and every displayed CLI table heading is plain English" | agrees | Not touched: Prometheus names take no hyphen, and the form of a metric is its own decision |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "the default key is `name`." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "we also want to be able to filter per the destination ip (ip)" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "selects peers in remote AS 65001." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "selects a configured name only." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision row | "A named commit holds announcements through its own action" | agrees | Not touched |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision row | "The token-position rule for operational commands stays unchanged." | agrees | Not touched |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision row | "The BGP Egress Peer Engineering and link-state exporter configuration paths" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "we should use/store the hash of the yang we pre-compiled" | agrees | The YANG of `metrics-publish` changes, and its compiled form is generated again. No configuration changes, which holds for every row of this page |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "A fresh download generates the built-in YANG cache on its first build." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "follow shell key conventions" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "The settings a client gives feature X" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "offers adoption when it opens" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "The adoption offer is by identity (account and origin)." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "Adopting requires the `config set` permission" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "Only the sessions of the same user and the same origin" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "The config editor's session verbs are verb first" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "The allow and deny source lists of a service are checked by the service itself" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "WireGuard, whose socket the kernel holds" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "is Ze's one named list of addresses and prefixes." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "may stand alone in any address list and means nobody" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "A deny, drop or reject rule whose own address list is the literal" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "is superseded where it refuses a blocking rule naming a group" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "Every named definition a config references by" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "An address group names each source of its members by the form of its entries" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "A list may name a defined empty group alongside other members." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "Keep `address-group` with `cidr`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "A nonempty group with no address of the table’s family is refused" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "The longest matching prefix wins across service" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "Equal-length matches on both service lists deny access." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "A management access change that would lock out the committing session" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "root against data-plane pruning at startup." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "Investigate chained set lookups and XFRM marks" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "An address group has at most one membership source" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "accepts HTTP and HTTPS without a scheme warning." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "modifier for the complement of membership." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "Refuse inversion on an empty placeholder" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "address groups at commit, while keeping `invert yes` on" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "2-tuples stay separate from unary" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "The two 2026-12-18 rows above are superseded" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "When the same YANG structure or type is needed in two places" | agrees | The `about` leaf of the two lists comes from the grouping `metric-series` that both use |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "for the fixed MSS in firewall and policy routing rules" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "Every service that contacts a configured server states the source address" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "The source address of the row above is set on each server" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "Ze has no built-in server." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "An IPsec peer that Ze connects to follows the source address rule" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "Completion lists the well-known public DNS servers" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "On a service that binds its own listeners" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "root protection row above stands with the earlier-configuration start path" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "The shared draft of the session editor keeps the full text" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "Pending changes carry no numbers" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "When Ze cannot tell what the operator meant" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "An entry renamed, saved, and renamed again" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "When you delete an entry in which a colleague had saved an edit" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "clears a shared draft that Ze cannot read." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "confirms a discard that Ze stopped." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "Resuming a session that clashes with the current one" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision row | "exchanges heartbeats over the SSH connection of the session" | agrees | Not touched |
| `docs/architecture/fleet-config.md` | Design decisions | decision row | "A reload that changes the certificate a serving hub's managed listener presents" | agrees | Not touched |
| `docs/architecture/fleet-config.md` | Design decisions | decision row | "Allow first provisioning and later edits from the device’s web Config tab" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision row | "Ze refuses to run VPP unmanaged." | agrees | Not touched: how VPP is started, lost and recovered does not change, which holds for every row of this page |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision row | "Ze knows how to manage and restart an external VPP" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision row | "After a failure, when the VPP process is alive, forwarding continued" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision row | "When VPP could have crashed or stopped forwarding, Ze reflects it in its own model" | agrees | A listing that VPP does not answer gives `unreadable`. The model of the interfaces is not changed |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision row | "One timer: the alive test and the loss declaration use the same time" | agrees | Not touched: `unreadable` declares no loss |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision row | "As soon as a loss is declared, Ze makes sure the process is terminal" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision row | "has exactly two forms. (1) Inside the single timer" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision row | "Blackholing during the restart is accepted." | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision row | "systemd configuration: Ze cannot be sure" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision row | "Two limits. The alive test and the loss declaration" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision row | "Form (1) adopts on the presence of data" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision row | "A recovery deadline and a crash-loop limit" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision row | "After a withdrawal Ze keeps retrying recovery" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision row | "The VPP loss itself triggers no withdrawal" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision row | "is reported under `doctor-vpp-outside-unit` and used while it works" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision row | "Ze's own VPP build is always shipped with Ze" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision row | "Ze starts only its own VPP, the one installed with Ze." | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision row | "Every Ze patch is ported to VPP version 26" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision row | "test images included, by one path and with no setting that leaves it out. In Thomas's words" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision row | "nFPM stays the tool that assembles the package" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision row | "VPP is post-release. The first release ships the Linux kernel data plane" | agrees | Not touched. A later row supersedes it, and this work covers both data planes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision row | "Ze starts VPP only in a way that it controls" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision row | "Who starts VPP and which VPP runs are two questions." | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision row | "program carries Ze's VPP and the hashes of its files" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision row | "Without Ze's own VPP, Ze refuses to run the VPP backend." | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision row | "A DEB, an RPM and every other package carry the same single" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision row | "Ze does not work with a VPP that is not its own" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision row | "The time between two tries to start VPP doubles" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision row | "After a withdrawal for repeated crashes" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision row | "Ze detects how to start VPP, and no configuration setting chooses it." | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision row | "When a new Ze finds the VPP that an older Ze release started" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision row | "Every appliance image carries Ze's VPP unless its appliance.json says" | agrees | Not touched |
| `docs/architecture/provisioning/image-server.md` | Design decisions | decision row | "An enabled image server names the interfaces it listens on" | agrees | Not touched |
| `docs/architecture/update-building.md` | Design decisions | decision row | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | Not touched |
| `docs/architecture/update-building.md` | Design decisions | decision row | "A condition-flip rebuild of a direct row" | agrees | Not touched |
| `docs/architecture/update-building.md` | Design decisions | decision row | "Preserve LLGR_STALE on every further advertisement" | agrees | Not touched |
| `docs/architecture/update-building.md` | Design decisions | decision row | "Toward an IBGP neighbour without LLGR" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision row | "The short form at the edge of the tree is a screen display only." | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision row | "A list the printer groups into one multi-entry block" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision row | "A validation hint whose line is the line that opens a context" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision row | "A deactivated list entry never shares its key with another entry" | agrees | Not touched. It also means that two interfaces never have one name |
| `docs/architecture/config/syntax.md` | Design decisions | decision row | "refuses a config name the folder's store holds as a stored config" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision row | "of a BGP peer, a group and a dynamic group holds `password` alone." | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision row | "A BGP configuration where the address of a single peer is inside" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision row | "A duplicate watchdog route, or a watchdog route of an address family" | agrees | Not touched |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | decision row | "rule must declare an explicit disposition" | agrees | Not touched |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | decision row | "then remove order from policy route once insert is done" | agrees | Not touched |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision row | "D-1, a VPP API loss with the process alive, is resolved by the VPP lifecycle rules" | agrees | Not touched: this is the server side. Only the PPPoE client is edited |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision row | "When Ze adopts the VPP, retained owners are read back by exact identity" | agrees | Not touched |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision row | "Adoption happens only inside the single VPP loss timer: a reconnect" | agrees | Not touched |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision row | "resolves on the VPP lifecycle's two recovery forms." | agrees | Not touched |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision row | "E-1 (unknown-outcome PPPoE session creation during a Form 1 reconnect)" | agrees | Not touched |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision row | "C-1 (configured subscriber rate for PPPoE on VPP and kernel)" | agrees | Not touched |
| `docs/architecture/cli/command-completion.md` | Design decisions | decision row | "key that declares a value check completes its value from that declaration" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision row | "modifies an existing config line" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision row | "Everything on the bus is a participant named by its configuration path." | agrees | Not touched: no message of the bus is added |
| `docs/architecture/api/architecture.md` | Design decisions | decision row | "list written on a participant replaces the destinations" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision row | "list limits who may address a participant." | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision row | "A send and a receive allow-list of message names" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision row | "What is written on the participant and what is written in the" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision row | "The bus does not arbitrate between participants" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision row | "One display shows every registered default" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision row | "Keep allowing plaintext gNMI on loopback" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision row | "REST, gRPC and gNMI give no access to a caller that did not log in" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision row | "Route distribution that is not normal BGP distribution" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision row | "An origin NLRI that carries an explicit" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision row | "The dissemination role graph is compiled once per input generation" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision row | "An API config session (REST, gRPC, gNMI) commits its recorded changes" | agrees | Not touched |
| `docs/architecture/appliance/device-config.md` | Design decisions | decision row | "A valid pushed file runs once and is removed" | agrees | Not touched |
| `docs/architecture/appliance/device-config.md` | Design decisions | decision row | "Ze runs with a fault only when it has nothing better to run." | agrees | Not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | decision row | "The proposed alarm defaults apply together." | agrees | Not touched: the alarms of the fleet pages do not read a metric that changes here |
| `docs/architecture/fleet-interface.md` | Design decisions | decision row | "Thomas chose the following rule for Resource high at reconnect." | agrees | Not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | decision row | "When a critical alarm becomes visible again after its cause clears" | agrees | Not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | decision row | "For Force complete on a staged rollout" | agrees | Not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | decision row | "Thomas chose “Add the device Alarms tab”." | agrees | Not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | decision row | "Do not build the fleet interface in ze by default" | agrees | Not touched |
| `docs/architecture/route-selection.md` | Design decisions | decision row | "The BGP RIB resolves next hops against directly connected networks" | agrees | Not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | decision row | "Start interfaces first, then configured SSH independently of BGP" | agrees | Not touched: the order of the start stays. A subject holds its values until a registry is there |
| `docs/architecture/hub-architecture.md` | Design decisions | decision row | "Start eligible routing protocols in ascending order" | agrees | Not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | decision row | "Start configured SSH without waiting for VPP firewall programming." | agrees | Not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | decision row | "Stagger eligible routing protocol starts by one second" | agrees | Not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | decision row | "The three ordering decisions of 2026-12-13 govern" | agrees | Not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | decision row | "Order BGP in the routing configuration apply sequence" | agrees | Not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | decision row | "A Ze that runs as root on its own store refuses a change" | agrees | Not touched |
| `docs/architecture/aaa-tacacs.md` | Design decisions | decision row | "A RADIUS or TACACS+ server that stops answering" | agrees | Not touched |
| `docs/architecture/aaa-tacacs.md` | Design decisions | decision row | "Nothing goes to a TACACS+ server for a command that no operator gave" | agrees | Not touched |
| `docs/architecture/storage-backends.md` | Design decisions | decision row | "Configuration restore uses the active saved filter records" | agrees | Not touched: no metric is stored |
| `docs/architecture/storage-backends.md` | Design decisions | decision row | "During a live configuration restore, stage the selected configuration" | agrees | Not touched |
| `docs/architecture/storage-backends.md` | Design decisions | decision row | "Keep the BGP graceful-restart marker beside the database" | agrees | Not touched |
| `docs/architecture/meta/role.md` | Design decisions | decision row | "Follow the RFC, BIRD and FRR for a private-ASN OTC" | agrees | Not touched |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | decision row | "The RIB owes no order between different prefixes" | agrees | Not touched |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | decision row | "The RIB code the reactor code are based on the same commit" | agrees | Not touched |
| `docs/architecture/address-group-owner.md` | Design decisions | decision row | "with an address group: a list fed by DNS names" | agrees | Not touched |
| `docs/architecture/address-group-owner.md` | Design decisions | decision row | "Move the bounded change log for sourced address groups" | agrees | Not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision row | "answers a route refresh the way ExaBGP does" | agrees | Not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision row | "Use the 5.0 format for API 4 neighbor inspection." | agrees | Not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision row | "An ExaBGP script is an ordinary bus endpoint" | agrees | Not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision row | "The routes of a migrated ExaBGP script skip the RIB" | agrees | Not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision row | "ExaBGP wrapper endpoints request" | agrees | Not touched |
| `docs/architecture/behavior/peer-lifecycle.md` | Design decisions | decision row | "we should treat process creating routes like peers" | agrees | Not touched |
| `docs/architecture/resolve.md` | Design decisions | decision row | "Ze itself never reads or uses" | agrees | Not touched |
| `docs/architecture/resolve.md` | Design decisions | decision row | "Ze CLI commands obtain their DNS servers from the local Ze configuration" | agrees | Not touched |
| `docs/architecture/resolve.md` | Design decisions | decision row | "Local CLI DNS configuration lives in the standard" | agrees | Not touched |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision row | "Record the exact count, latest reason and time for each peer" | agrees | Not touched |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision row | "When next-hop self resolves to an IPv6 address" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision row | "Static policy groups hold values without per-entry expiry." | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision row | "All firewall tables referencing a dynamic policy group" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision row | "Refresh the shared expiry of a learned address" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision row | "The 2026-12-13 cross-table row above is narrowed" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision row | "group entries and remaining timeouts across unrelated firewall reloads" | agrees | Not touched |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | decision row | "runs inside the daemon only, for now" | agrees | Not touched |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | decision row | "The traffic of a configured tunnel goes through the tunnel or is dropped" | agrees | Not touched |
| `docs/architecture/config/environment.md` | Design decisions | decision row | "Whenever a setting has an environment variable, precedence is strictly" | agrees | Not touched: no setting is added, which holds for every row of this page |
| `docs/architecture/config/environment.md` | Design decisions | decision row | "Configuration settings remain in their own configuration blocks" | agrees | Not touched |
| `docs/architecture/config/environment.md` | Design decisions | decision row | "The precedence order in the first 2026-12-24 row above is superseded" | agrees | Not touched |
| `docs/architecture/config/environment.md` | Design decisions | decision row | "An environment-only bootstrap variable" | agrees | Not touched |
| `docs/architecture/config/environment.md` | Design decisions | decision row | "Syslog accepts hostnames as well as addresses" | agrees | Not touched |
| `docs/architecture/config/environment.md` | Design decisions | decision row | "Logging configuration lives under" | agrees | Not touched |
| `docs/architecture/config/environment.md` | Design decisions | decision row | "supports multiple syslog hosts" | agrees | Not touched |
| `docs/architecture/config/environment.md` | Design decisions | decision row | "is legacy and is to be removed: no setting is added to it" | agrees | Not touched |
| `docs/architecture/diagnostics/procfs-diagnostics.md` | Design decisions | decision row | "The kernel log is" | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision row | "An install of Ze that is not a package lives under /usr/local" | agrees | Not touched: no file is installed, which holds for every row of this page |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision row | "The launcher runs the latest installed version" | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision row | "The systemd unit that ze install systemd writes runs the launcher." | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision row | "Old versions are kept: installing a version removes no other." | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision row | "The version commands take the spelling the CLI grammar requires" | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision row | "There is no install.sh." | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision row | "Ze does not require root to run." | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision row | "A first-release version directory holds ze alone: the VPP folder" | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision row | "On vendor Linux kernels, the generated ze.service unit" | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision row | "VPP is supported in the first release alongside the Linux kernel dataplane" | agrees | The subjects cover the interfaces of both data planes |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The configuration: the interface plugin gets it at a start and at a reload, and learns at the end of each reload whether the reload was accepted.
- The system: `rateTracker.collect` gets the list of devices each second.
- A feature that learns something: a DHCP client, a PPPoE client, the sender of router advertisements, the link queue.

### Transformation Path
1. Each owner declares its subjects once, from a package variable or `init()`.
2. The objects follow the configuration in two steps ("When an object comes and when it goes"): an apply that worked adds (`Extend`), and the end of the reload takes away (`Reconcile`). A missing card is no error of the apply: it logs the interface as not present and goes on. An apply that VPP still owes is no error either.
3. The owner of a fact sets the state of one object, or changes one of its numbers.
4. A scrape asks the shared code for its series. The shared code prints each set of states from the one value that it stores.
5. In a process of its own, `MetricsPublisher` sends what changed. `pluginMetricSet` puts it into the same shared code in the daemon.

```
 apply worked   --> new objects ---------Extend--->+
 reload ended   --> published config --Reconcile-->|
 kernel / VPP   --> rateTracker -----state,number->|  subjects         scrape
 DHCP client    ---------------------state-------->|  (one value for  ------->  Prometheus
 link queue     ---------------------number------->|   each object)
                                                   |
 forked plugin  --> MetricsPublisher               |
                    --metrics-publish--> daemon -->+
 process manager --plugin died: unreadable-------->+
```

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine ↔ Plugin | `ze-plugin-engine:metrics-publish`, JSON, with the fields of "What the message gains" | No |
| Daemon → Prometheus | text over HTTP, by `PrometheusRegistry.Handler` | No |

### Changed-Wire Census

**Search evidence:** for the message: `metrics-publish` and `MetricsPublish` in `internal`, `pkg`, `cmd`, `docs`, `ai`, `test`, `website`, `features`, every file type. Control: the search finds the known writer `MetricsPublisher.publish` and the known reader `opMetricsPublish`. For the scrape text: `ze_interface_`, `ze_iface_`, `ze_network_instance_interfaces` and `ze_pppoe_client_` in `.go`, `.md`, `.ci`, `.yaml`, `.yml`, `.json`, `.py`, `.sh`, `.html`, `.yang`, `.templ` of the same folders. Control: it finds `rate.go` and the alerts of the monitoring guide. No shell, Python or dashboard file of the repository reads either. `ze_iface_rpf` and `ze_iface_mss` are names of firewall tables and not metrics.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `metrics-publish` | writer | `pkg/plugin/sdk/metrics.go` `MetricsPublisher.publish`, `collect`, `takeUpdate`, and the size bounds `metricsPublishSizeBound`, `metricDeclarationSizeBound`, `metricSeriesSizeBound` | read | Changes: writes the new fields |
| `metrics-publish` | reader | `internal/component/plugin/server/dispatch_metrics.go` `opMetricsPublish`, `pluginMetricSet.publish` | read | Changes: reads the new fields |
| `metrics-publish` | reader | `pkg/plugin/rpc/metrics.go` `ValidateMetricsPublish`, used on both sides | read | Changes: checks the new fields and limits |
| `metrics-publish` | reader | `internal/core/ipc/yang/ze-plugin-engine.yang` `rpc metrics-publish` | read | Changes: the fields, and `max-elements` of the three lists. `compiled.go` is generated from it |
| `metrics-publish` | writer | A third-party plugin in any language, from `docs/plugin-development/protocol.md` | the door names this party | Preserved: every new field is optional, and a message of today keeps its meaning |
| Scrape text of the 27 names | writer | `rate.go` `bindMetricsRegistry`, `instance_metric.go` `updateInstanceMetrics`, `delegated_lease.go` `publishHeld`, `dhcp_address_fault_linux.go` `heldGauge`, `ra/ifacera.go` `SetMetricsRegistry`, `pppoeclient/metrics.go` `bindClientMetrics` | read, `delegated_lease.go` by its symbol list | Changes: the old names go, and the traffic totals change their type from gauge to counter |
| Scrape text of the 27 names | reader | `test/plugin/iface-dhcp-no-address-metric.ci`, `test/plugin/iface-link-flap-during-commit.ci`, `internal/test/fixture/plugin_fixture_08_flap.go` | search | Changes with the names |
| Scrape text of the 27 names | reader | Prometheus of an operator, with the alerts of `docs/guide/monitoring.md` | search | Changes: nothing is released, so no old name stays. The printed alerts change in the same work |
| Scrape text of the 27 names | reader | `show metrics`, through `PrometheusRegistry.Names` and `Handler` | read | Preserved: `Names` also lists the names of the subjects |

### Integration Points
- `registry.SetMetricsRegistry` - binds the subjects to the registry when it is made. An owner needs no `ConfigureMetrics` for them
- `withForkedMetrics` in `internal/component/plugin/cli/cli.go` - binds the subjects of a forked plugin to its publisher
- `OnConfigComplete` of the interface plugin - the end of a reload. The SDK gives the same callback to a plugin in the daemon and to one in its own process
- `ProcessManager.RecordCrash`, `restart`, `recordStoppedLocked` and `Unconfigure` - tell the shared code what happened to a plugin ("When nobody can tell")
- `ProcessManager.HeldDownOf` and `RestoreStopped` - hold the objects of a plugin that was down and what it had said of `complete`, and put them back after a refused reload

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Owner, shared code, registry, scrape |
| No unintended coupling (components stay isolated) | Yes | Every owner imports `internal/core/metrics` only |
| No duplicated functionality (extends existing, does not recreate) | Yes | `heldGauge`, `cleanStaleIfaceMetrics`, `cleanStaleBondMetrics` and `updateInstanceMetrics` go. The end of a reload and the state of a plugin that was down use what exists |
| Zero-copy preserved where applicable (refs, not copies) | N-A | No packet path |
| Registration over hardcoding, outbound | Yes | A subject registers from its own package |
| Registration over hardcoding, inbound | Yes | No list of names, targets or subjects exists. The check reads only the list of old names, which goes at the end |

## The shared code

It lives in `internal/core/metrics`. A Go plugin outside the repository gets the same types from `pkg/plugin/sdk`, as it gets `SeriesRetainer` today.

### What an owner declares

A **subject** is one `about` of one target. Its owner declares it once.

| Field | Meaning | Refused when |
|-------|---------|--------------|
| target | `interface`, `network_instance`, `daemon` | It is not lower case with `_`, or it starts with `ze` |
| about | `dhcp` | It is empty or has a character that a word of the configuration cannot have |
| labels | The labels that name one object, the target first: `interface`, `unit` | The first is not the target. A target that exists once has none |
| states | The closed list, in order | It is empty, it lacks `unreadable`, or it has a word twice |
| numbers | For each: the type, the kind, and each detail label with its closed list of options | See the next table |
| owner | The name under which the plugin is registered in whose process the values are known | It is empty |
| fresh for | How long a value read by a poll can be trusted. 0 for a subject that is told of each change | It is negative |

| Kind of a number | When | Name | In the scrape |
|------------------|------|------|---------------|
| counter | Ze counts it itself | must end in `_total` | counter |
| raw total | The kernel or VPP counts it and can set it back | must end in `_total` | counter. Ze adds up what each reading gained over the one before |
| gauge | It can fall | must not end in `_total` | gauge |

**A raw total is what Ze has counted for the object, and not the count of the kernel.** The owner gives the shared code each reading, and the shared code keeps the last one:

| The reading | What it adds |
|-------------|--------------|
| The first one of the object | Nothing. It is the start from which Ze counts |
| The first one after the device was missing, or of another device than before | Nothing. It is a new start |
| One that is not lower than the last | The difference |
| One that is lower, because the kernel or VPP began again | The whole reading |

So the number is there at 0 with its object, and nothing in it is untrue: before the first reading, Ze has counted nothing. It never falls. If it showed the count of the kernel, it would jump from 0 to that count with the first reading, and a graph of `rate()` would show traffic that never was. It also ends a clash: OSPF and IS-IS count their own packets under `ze_interface_packets_total`, and one name has one kind in the scrape.

What it costs: the number is not the one that `ip -s link` prints. `ze show interface` and the Netdata-compatible metrics still give that one.

Histograms come with the first child that has one. The buckets will belong to the subject, as the labels do.

A second declaration of the same target and `about` is a defect of Ze and stops the start. So is a declaration outside the form. Every test that links the package meets it.

Every subject has states, also one whose numbers Ze counts itself. A counter of a plugin that died looks healthy, and only the state beside it says that it is not.

### How a name gets its list of labels

The registry of today gives one list to one name, because it finds a metric by its name alone. The shared code finds it by the name and the `about`:

- Each subject has its own list of labels, fixed by its one owner.
- Two subjects can stand under one name with two lists. Prometheus reads a label that is absent as an empty one, so `sum by (interface)` works over both. The traffic of a unit with a `vlan-id` is in the count of its interface too, so a sum over `traffic` takes `unit=""`.
- A label with an empty value is not written.
- The kind and the help text belong to the name. The shared code makes the help text from the name. A second subject with another kind in the scrape under the same name is a defect of Ze and stops the start.

Nothing has to know all the lists. These cases follow:

| Case | Result |
|------|--------|
| A build without a feature | Its subject is not declared. The others do not change |
| A third-party plugin that links only its own subjects | It sends its own list. The daemon compares it with no other subject |
| A later child that needs one more label | It changes its own subject only |

In the Prometheus client, the shared code is one collector that describes nothing. The client accepts two lists of labels only from such a collector. The client then no longer checks the lists, so the shared code does, when a subject is declared. What the client still demands of all subjects under one name: the same help text, the same kind, and no line that is there twice. One fault of these makes the whole scrape fail.

### What an owner does

| Step | Effect |
|------|--------|
| `Extend` with objects | Adds each one that is not there, and raises the use of one that stays. It takes nothing away and lowers no use |
| `Reconcile` with all configured objects of the subject | The table below, in one step. What is not in the list goes |
| `Reconcile` with all devices of the subject | The same for the devices that a listing found |
| add one device | For a link event that names a device before any listing has it |
| set the state of an object | Stores one value. A state outside the list is a defect of Ze and panics. Answers false for an object that is not there |
| add to or set a number | Through a handle that is taken once for each object. The handle of an object that left does nothing |
| mark all objects unreadable | One step, for each object that is `on` |

Each object that is given to `Extend` or `Reconcile` carries how the configuration uses the subject there: `off`, `disabled` or `on`. The order of these three is from low to high.

| The object | Use before and after | State after the step | Numbers after the step |
|------------|---------------------|----------------------|------------------------|
| is new | `off` | `not-configured` | none |
| is new | `disabled` | `disabled` | all, at 0 |
| is new | `on` | `unreadable` | all, at 0 |
| stays | the same | unchanged | unchanged |
| stays | `off` to `on` | `unreadable` | all, at 0 |
| stays | `off` to `disabled` | `disabled` | all, at 0 |
| stays | `disabled` to `on` | `unreadable` | unchanged |
| stays | `on` to `disabled` (`Reconcile` only) | `disabled` | unchanged |
| stays | any to `off` (`Reconcile` only) | `not-configured` | gone |
| is not in the list (`Reconcile` only) | any | gone | gone |

So a change of the configuration keeps the values of an object that stays, because it is compared and not made again.

A subject that is not optional has no `not-configured`. Both steps refuse `off` for it. One that nobody can turn off, such as `link-resync`, has no `disabled` either, and both steps refuse that use for it. A refused use is a defect of Ze and panics, as a state outside the list does.

**The word `complete`.** With it a plugin says that it has given every object of a subject that its configuration names. The shared code keeps it for each subject.

| Question | Answer |
|----------|--------|
| What says it inside the daemon | The first `Reconcile` with the configured objects after the plugin started. `Extend` does not say it, and neither does a listing |
| What says it in a process of its own | The field `complete` of the message ("A plugin in its own process") |
| How long it holds | It stays when the plugin dies. It goes when the plugin is removed |

So an owner reconciles each subject that it declares, also when the subject has no object. Without that, an owner with no object looks like one that has not spoken yet. No line of this child shows the difference. The later children need it for an interface that a plugin does not name (the umbrella, "An interface that a plugin does not name").

**Two parts.** The objects of a subject have a configured part and a device part. The configuration writes only the first, and the listing and the link events write only the second. An object stays as long as one part has it, and its use is the higher one of the two. So a listing never takes a configured object away, and a commit never takes a device away.

**A listing from before a commit.** Each change of the configured part, and each device that a link event adds, raises a number. The listing notes that number before it begins. When the number has changed at its end, the listing writes nothing: it can have the device of an old configuration for a name. The next one comes a second later.

### When an object comes and when it goes

What a commit removes is not gone until the whole reload is accepted, because another plugin can still refuse it. The interface plugin learns that in `OnConfigComplete`. `members.completed` answers there when the last open reload has ended.

| Moment | Where | What happens to the objects |
|--------|-------|-----------------------------|
| A configuration was applied at the start | `OnConfigure`, after `applyAtStart` | `Extend` and `Reconcile` at once, for each subject of the plugin, also one with no object. No commit waits |
| A reload was applied | `applyPendingConfig`, after the apply worked and before the clients start | `Extend`. New objects are there, so a client that starts has its object |
| The apply failed | the same function returns early | Nothing |
| The last open reload ended, accepted or refused | `OnConfigComplete` | `Reconcile` with the configuration that Ze publishes then (`runningConfig`) |

The end needs no question about accepted or refused. After an accepted reload, the published configuration is the new one, and what it dropped goes. After a refused one, `applyAndPublish` or `applyOrRepublish` has published the one from before, so what the commit had added goes, and what it wanted to drop never left.

| Case | Why it holds |
|------|--------------|
| The undo of a refused commit fails | The undo publishes the old configuration before it applies it. The objects follow the publication, and the states say what is there |
| An undo applies directly (`instance_undo.go`, `instance_owed.go`, `backend_switch.go`) | It is inside a reload, or it applies the configuration that is published already. The end of the reload settles the objects |
| `applyOwedConfig` applies later, in `commit_hold.go` or when VPP connects | It publishes nothing, so the objects are those of the published configuration already |
| A reload applies whole sections and has no name of its own | It ends with any completion (`openReloads.complete`) |
| Two reloads are open, one on the other | Nothing goes before both have ended |
| The answer for a reload gets lost | The next accepted reload ends it too |

Between the two steps:

- An object that the commit dropped keeps what it had. Nobody writes it.
- A listing writes values, and adds or removes no device. So the device of a dropped interface does not appear beside it.
- A client that Ze stops for the commit writes nothing when it ends. When the commit is refused, Ze starts the client again, and the new client writes its state. Its object and the numbers that Ze counts never left.

An owner in another plugin does the same with the same callback.

### What a scrape shows

- One value stands for a whole set of states. The shared code copies it once for each scrape and prints one line for each state from the copy. So exactly one line of a set has 1.
- `Extend`, `Reconcile` and a scrape take the same lock of the subject. A scrape shows the subject before the change or after it, and nothing between. Two subjects are not changed together: a scrape can show `traffic` after a commit and `dhcp` from before it.
- When "fresh for" has passed since the last poll of the subject, the scrape shows `unreadable` for each object that is `on`. One that is `off` or `disabled` keeps its state, because the configuration says it and no poll. This covers a listing that never returns. The numbers keep their last value.

### When nobody can tell

| What happens | Who says it | What the scrape shows |
|--------------|-------------|-----------------------|
| The listing of the interfaces fails, or there is no backend | `rateTracker.collect` marks the subjects that it reads | `unreadable`, numbers as last read |
| The listing hangs | the shared code, by "fresh for" (5 seconds) | `unreadable`, numbers as last read |
| The counters of one interface were not read (`Stats` is nil) | `rateTracker.collect`, for `traffic` of that interface | `unreadable` for it alone. `link` keeps its state |
| A plugin dies, in the daemon or in its own process | the process manager. The plugin cannot do it | `unreadable` for each object that is `on`, numbers as last known |
| A plugin is started again, by an operator or after it died | the process manager, when the old process has ended and before the new one starts | `unreadable` until the new process sets its states |
| The new process fails before it runs, or Ze gives up on the plugin | the process manager, when it records the stop | `unreadable` |
| The plugin comes back | the plugin | its states again, numbers go on |
| An accepted reload removed the plugin | the process manager, in `Unconfigure` | its objects go |
| A refused reload had removed the plugin | the plugin, which Ze starts again | its objects never left: `Unconfigure` does not run for it |
| A refused reload had started a plugin that was down | the process manager, in `RestoreStopped` | the objects of before, with their states and numbers |

`owner` is the plugin in whose process the values are known. For DHCP that is `interface`, because the clients run there.

**Which objects.** The process manager knows a plugin by the name of its block. `owner` is the name of its registration, which differs for `endpoint x { internal y; }`. `RegistrationOf` gives the second from the first.

| The plugin runs | Objects of one block |
|-----------------|----------------------|
| in the daemon | All objects of the subjects with that owner. When a second block runs the same registration in the daemon, the end of one marks the objects of both until the other writes again, because nobody can tell who wrote what. They go when the last of these blocks goes |
| in its own process | The objects that this block sent, and no other |

The process manager makes the mark in three functions. `RecordCrash` alone is not enough:

| Function | Why it is needed |
|----------|------------------|
| `RecordCrash` | Every unexpected end of a plugin that ran |
| `restart` | An operator starts a healthy plugin again. Its old process leaves the slot first, so `applyFailurePolicy` returns early and records no crash |
| `recordStoppedLocked` | Every recorded stop. A new process can set its states while it is configured and fail after that. A new object that is `unreadable` from the start does not cover this |

**A plugin that was down before the reload.** A reload that needs such a plugin starts it. When the reload is refused, Ze stops it, drops it with `Unconfigure` and holds it down again with `RestoreStopped`. Today `HeldDown` saves two gauges for this case. It now also saves each object of the plugin with its use, its state and its numbers, and for each subject whether the plugin had said `complete`. So a plugin that had not said it before the reload has not said it after, also when the process that the reload started did say it. `HeldDownOf` reads them before the start, and `RestoreStopped` puts them back as its last step, after `recordStoppedLocked`. So the mark in that function does not touch them. When another block runs the same registration in the daemon, its live objects stay as they are, and nothing is put back over them. What comes back is what was there: `unreadable` for each object that was `on`, because the plugin was down then too.

The other early returns of `applyFailurePolicy` leave nothing that looks healthy for long. When the daemon ends, the scrape ends with it. While a removal is pending, the lines keep their last value until the removal is settled: then the objects go, or the plugin is started again, or the stop is recorded.

A process that is not the live one of its name can no longer publish: the daemon refuses its message. An old plugin inside the daemon that outlives the time it has to stop can still write, and Ze already reports that overlap.

### A plugin in its own process

- The feature code is the same. The publisher sends the objects, the states and the numbers.
- In the daemon they go into the same shared code. When the daemon has the subject compiled in, the two declarations must be equal, and the sender must be the plugin that owns it. An external program that only has the name of that plugin is refused, as it borrows no other compiled declaration. A refusal is one WARN line, as for a wrong shape today.
- The message does not carry the use of an object. The daemon takes it from the state: `not-configured` is `off`, `disabled` is `disabled`, and every other state is `on`.
- A plugin that starts again sends all its objects. `complete` names each subject whose objects it has now sent. The publisher puts a subject there once in the life of the process, in the last request of the flush that carries the first `Reconcile` of that subject. When the daemon did not take the flush whole, the next flush carries it. A subject with no object is named too, and a flush that has nothing else to carry is sent for it.
- The daemon then removes the objects of that subject that this process did not send. So an object that left while the plugin was dead goes, and no object is absent for a moment.
- Until the new process has reconciled a subject, the subject is not in `complete`. Its objects stay, and each one that is `on` stays `unreadable` until the process sets its state. When the process fails before that, they stay so.

| Limit of one plugin | Today | New | Why |
|---------------------|-------|-----|-----|
| series | 4,096 | 262,144 | OSPF needs 73 for each interface and family: 71 numbers, and 2 sets of states that count as one each (R-2 of the umbrella). 1,000 interfaces need 73,000 with one family and 219,000 with three. A plugin that needs more runs in the daemon, where no limit holds |
| octets of all label values | none of its own; the other limits allow 16 MiB | 16 MiB | The worst case for the memory of the daemon stays what it is |
| names | 512 | 512, where a name with another `about` counts again | Enough for the 97 names of OSPF |

Both sides enforce the limits, as today. `MetricsPublishMax` is computed from them. The YANG of the message takes the same numbers.

### What the message gains

| Where | Field | Type | Meaning |
|-------|-------|------|---------|
| declare | `kind` | one more value, `state-vec` | A set of states for each object |
| declare | `about` | string | The subject. Two declarations with one name and another `about` are two metrics |
| declare | `states` | list of strings | The states, in order. Only for `state-vec` |
| delete, update | `about` | string | Which subject of the name is meant |
| update | `value` | number, as today | For `state-vec`: the place of the state in `states`, from 0 |
| input | `complete` | list of target and `about` | The subjects of which this process has now sent every object |

A raw total needs nothing of its own: the plugin counts it, and sends the increase as for every counter. One update carries a whole set of states. So the daemon changes it in one step, and it counts as one series against the limit.

## The subjects of an interface

### What an interface is

| Object | Name in the metric | Appears | Goes |
|--------|--------------------|---------|------|
| Interface of the configuration, of every kind, `pppoe-client` and loopback included | its name in the configuration | when the configuration has it, also without its card | when a reload that drops it is accepted |
| Device of the system that no configured interface stands for, such as `lo` or the end of a container link | its name in the kernel or in VPP | when a listing has it, or a link event names it | when a listing that worked does not have it |

A device that a configured interface stands for (`os-name`, a MAC match, or the same name) is not shown a second time. When a device has the name of a configured interface and is not its device, the configured interface has the name, and the device is not shown.

Where a subject has the label `unit`, its objects are:

| Subject | Objects |
|---------|---------|
| `traffic` | The interface itself, with no `unit`, and each unit that has a device of its own because it has a `vlan-id` |
| `dhcp`, `dhcpv6`, `delegated-prefix`, `router-advertisement` | Each unit. An interface or a device that has no unit stands once, with no `unit` |

Two units of one interface can both ask for a delegated prefix. Each has its own client, so each has its own state and its own number, and `sum by (interface)` gives the interface.

A DHCP client does not know these names. For a unit with a `vlan-id` it gets the name of the device, such as `wan0.100` (`configuredDHCP`), and a `pppoe-client` gets the unit `0`, which its configuration does not have. So `reconcileDHCP` gives each client the object that it writes to: `wan0` with the unit, or the `pppoe-client` with no unit. The sender of router advertisements gets its object in the same way.

### Where a subject is on

| Subject | `on` where the configuration has |
|---------|----------------------------------|
| `dhcp`, `dhcpv6` of a unit | the block, and it is enabled |
| `dhcpv6` of a `pppoe-client` | `ipv6` enabled, and in it `dhcpv6` enabled |
| `delegated-prefix` | `dhcpv6` on, by the two rows above, with the block `pd` (`PDRequested`) |
| `router-advertisement` | the block in the unit, and it is enabled |
| `bond` | a bond |
| `pppoe-client` | a `pppoe-client` |
| `pppoe-ipv6cp` | a `pppoe-client` with `ipv6` enabled. Without it the client negotiates no IPv6CP |
| `traffic`, `link` | every interface. They are never `off` |

A subject is `disabled` where that interface or unit is disabled, and `off` everywhere else.

`on` is what the configuration asks for, and never what runs. Whoever should start a client or a sender and does not, sets `missing`: there is no factory in this build, there is no event bus, or the start failed. Today `reconcileDHCP`, `reconcileRA` and `reconcilePPPoEClients` return at once without a factory.

### dhcp-auto

`dhcp-auto` asks for a DHCP client and names no interface. Ze looks for the first Ethernet interface (`discoverPrimaryEthernet`) and can find none. So two objects carry it:

| Object | Exists | State |
|--------|--------|-------|
| `ze_daemon_state` with `about="dhcp-auto"` | always | `present`: an interface was found. `missing`: none was found, or this build has no DHCP client. `unreadable`: the interfaces could not be listed. `disabled`: the leaf is set, and an explicit DHCP block turns it off. `not-configured`: the leaf is not set |
| `dhcp` of the interface that was found, with no `unit`, because the configuration writes none | as long as the configuration asks for `dhcp-auto` and this interface is the one that was found last | that of its client. `missing` when the client could not start |

The second object is in the configured part. When a configured interface stands for the device that was found, the object has the name of that interface (AC-13). `reconcileDHCP` keeps the name that it found last, and every later `Extend` and `Reconcile` of `dhcp` carries that object. This is needed because `releaseDepartedState` lets this client run on across a commit. When a later search finds another interface or none, the old object is no longer in the list, and its `on` goes at the end of the reload.

### The list

| about | labels | states | numbers | Who knows it |
|-------|--------|--------|---------|--------------|
| `traffic` | interface, unit | `present`, `missing`, `disabled`, `unreadable` | `bytes_total`, `packets_total`, `errors_total`, `drops_total`, each with `direction` `in` and `out`. Raw totals, shown as counters | `rateTracker.collect` |
| `link` | interface | `up`, `down`, `missing`, `disabled`, `unreadable` | `events_total` with `result` `coalesced`, `queued-while-blocked`, `worker-waited`, `resolver-dropped`, `route-metric-repaired`. Counters | `rateTracker.collect` for the state, from `InterfaceInfo.State`. The link queue and the resolver for the numbers |
| `dhcp` | interface, unit | `not-configured`, `disabled`, `waiting`, `present`, `missing`, `unreadable` | none | the DHCP client |
| `dhcpv6` | interface, unit | the same, and `prefix-only` | none | the DHCP client |
| `delegated-prefix` | interface, unit | `not-configured`, `disabled`, `waiting`, `present`, `missing`, `unreadable` | `prefixes`, a gauge | the DHCP client, in `settleFamily`, from the leases it holds. `delegations.publishHeld` goes: its table knows no unit |
| `router-advertisement` | interface, unit | `not-configured`, `disabled`, `present`, `missing`, `unreadable` | `messages_total` with `reason` `periodic` and `solicited`. Counters | `reconcileRA` for the state, the sender for the numbers |
| `bond` | interface | `not-configured`, `disabled`, `present`, `missing`, `unreadable` | `members` with `member` `configured` and `active`. Gauges | the configuration, and `rateTracker.collect` |
| `pppoe-client` | interface | `not-configured`, `disabled`, `disconnected`, `discovery`, `up`, `missing`, `unreadable` | `events_total` with `result` `renegotiated`. A counter | `PPPoEClient` in the interface component for the state, `countRenegotiation` for the number |
| `pppoe-ipv6cp` | interface | `not-configured`, `disabled`, `down`, `opened`, `unreadable` | none | the PPPoE client |

All of them are declared in `internal/component/iface`, which holds the configuration of every one, the PPPoE client included. The DHCP client, the sender of router advertisements and the PPPoE client import that package already, and run in its process. They set a state or a number through functions that it exports. A build without `ze_l2tp` has no PPPoE client. A `pppoe-client` in the configuration then shows `missing`.

What each state means:

| about | State | It holds when |
|-------|-------|---------------|
| `traffic`, `link` | `disabled` | The configuration disables the interface or the unit |
| `traffic`, `link`, `bond` | `missing` | A listing that worked does not have the device |
| `traffic` | `present` | The device is there and its counters were read |
| `link` | `up`, `down` | What the listing says of the device. A device that is turned off by hand is `down`. A word that is neither of the two is `unreadable` |
| `dhcp`, `dhcpv6` | `waiting` | The client asks and has never had an address (`familyState.started` is set; `addressed`, `lost` and `ended` are false; `off` is empty) |
| `dhcp`, `dhcpv6` | `present` | An address of the lease is on the interface |
| `dhcpv6` | `prefix-only` | The server gave a prefix and has never given an address |
| `dhcp`, `dhcpv6` | `missing` | There should be an address and there is none: it was lost, the client gave up or could not be made, or the system refused the address. `ze show doctor` says which |
| `delegated-prefix` | `waiting`, `present`, `missing` | No prefix yet; one or more; none after there was one, or no client |
| `router-advertisement` | `present`, `missing` | The sender runs; it should run and does not |
| `bond` | `present` | The listing has the bond |
| `pppoe-client` | `disconnected`, `discovery`, `up` | The client waits for the next try; it asks for a session; the session is up. The client knows three more words (`lcp`, `authenticating`, `ncp`) and never sets them: from the first request to the session that is up, it says `discovery` |
| `pppoe-client` | `missing` | No client runs: this build has none, or the client stopped for good |
| `pppoe-ipv6cp` | `opened`, `down` | IPv6 passes on the session; it does not |

A missing card does not take a number away or set it to 0. The state beside it says that the number is old.

A link event for a device that is not an object yet adds it first, with the step "add one device". The name comes with the event.

### The other targets

| Name | about | States and options | Object |
|------|-------|--------------------|--------|
| `ze_network_instance_state` | `interfaces` | `present`, `missing` (the VRF device is gone), `unreadable` | Each network instance, `default` included, which is always `present` once a listing worked |
| `ze_network_instance_interfaces` | `interfaces` | a gauge | the same |
| `ze_daemon_state` | `dhcp-auto` | `not-configured`, `disabled`, `present`, `missing`, `unreadable` | Ze itself. See "dhcp-auto" |
| `ze_daemon_state` | `link-resync` | `present` (the interface plugin runs and counts), `unreadable` (it died) | Ze itself |
| `ze_daemon_events_total` | `link-resync` | `result`: `queued-while-blocked`, `worker-waited` | Ze itself. Today these two are counted for an interface with the name `(resync)` |
| `ze_daemon_state` | `interfaces` | `present`, `unreadable`, as for `link-resync` | Ze itself |
| `ze_daemon_applies_total` | `interfaces` | `result`: `started` | Ze itself |

### What it costs

Computed from the list, for an interface with one unit that uses none of the optional features:

| about | Lines of states | Lines of numbers | Values stored |
|-------|-----------------|------------------|---------------|
| `traffic` | 4 | 8 | 9 |
| `link` | 5 | 5 | 6 |
| `dhcp` | 6 | 0 | 1 |
| `dhcpv6` | 7 | 0 | 1 |
| `delegated-prefix` | 6 | 0 | 1 |
| `router-advertisement` | 5 | 0 | 1 |
| `bond` | 5 | 0 | 1 |
| `pppoe-client` | 7 | 0 | 1 |
| `pppoe-ipv6cp` | 5 | 0 | 1 |
| Sum | 50 | 13 | 22 |

| | One interface | 100 | 1,000 |
|---|---|---|---|
| Lines of states | 50 | 5,000 | 50,000 |
| Lines of numbers | 13 | 1,300 | 13,000 |
| All lines | 63 | 6,300 | 63,000 |
| Lines today | 12 | 1,200 | 12,000 |
| Values stored (a set of states is one) | 22 | 2,200 | 22,000 |
| Text, at about 90 octets a line, before compression | 5.7 kB | 570 kB | 5.7 MB |

Router advertisements add 2 lines for a unit, a delegated prefix 1, a bond 2, a PPPoE client 1. Ze itself has 12 lines: 9 of states and 3 of numbers. The size of the text is an estimate. Phase 7 measures the time of a scrape and the memory. Each second the listing is compared with the objects through one index, so the work grows with the number of interfaces and not with its square.

## The check at commit

The command is `./le arch metric-form`, with `check` and `report`. It is registered with `changecheck.Register`, so `./le commit create` runs it. It reads Go source and does not load Ze.

**What it reads.** Go files below `internal`, `pkg` and `cmd`, without `_test.go`, `testdata`, `internal/test`, `internal/le` and `internal/core/metrics`.

**How it knows a registration.** It loads no types. It takes a call of one of these methods with exactly the number of arguments that the method of `Registry` has: 2 for `Counter` and `Gauge`, 3 for `CounterVec`, `GaugeVec` and `Histogram`, 4 for `HistogramVec`. So `counter.Histogram()` in `internal/core/rib/ribrows` and in the BGP RIB, which has no argument, is none.

**How it reads a name.** The first argument is a literal, a constant, or a sum of these. The constant can stand in another file of the package, or in another package of Ze, such as `RejectedMetricName` of `dnssource` and `MetricName` of `taskguard`. The check finds that package through the import of the file, and reads its source.

| The name in the call | Answer |
|----------------------|--------|
| is empty | accepted. It is a placeholder on a `NopRegistry`, and no registry can show a metric without a name. OSPF and IS-IS have most of the 98 |
| is in the list of old names | accepted until its child converts it |
| is anything else | refused. The text names the page with the form, and says to declare a subject |
| cannot be read | refused, unless the place is in the small list of the check |

The small list names a place and a reason. An entry that matches nothing is refused, as in `./le arch name-resolution`. It holds:

| Place | Reason | Goes |
|-------|--------|------|
| the package `internal/component/telemetry/collector` | The Netdata-compatible metrics. The configuration can change the start of their names, so no name there can be read | never |
| `pluginMetricSet.create` in `internal/component/plugin/server/dispatch_metrics.go` | It forwards what a plugin declared | never |
| `newStatsGaugeSet` in `internal/component/traffic/metrics.go` | It puts seven names together from a start and an end | with child 5 |

The form of a subject needs no check here, because a wrong one stops the start of Ze. A test of Ze lists every subject that the daemon links.

**How the old metrics get through, and how the list shrinks.** `docs/plugin-development/metric-names.tsv` has one row for each old name. It is the list of the check, so there is no second one. Of its seven columns the check reads two:

| Column | What the check does with it |
|--------|-----------------------------|
| `old name` | The name that a registration may still have |
| `child` | `report` counts the rows that each child still has to convert. A row without a number there is refused |

The other five are for the reader. A subject does not write its whole name in the code, so a new name that is equal to an old one, such as `ze_network_instance_interfaces`, is no registration of the old one.

Two places run the check. The commit judges only what it adds or takes away, from the two sides that `changecheck` gives (`Before` and `After`), so the unfinished work of another session does not count. The stage in the verification of a pushed commit, beside `arch exposed-surface`, judges the whole tree.

| Change | At commit | In the whole tree |
|--------|-----------|-------------------|
| A new registration whose name has no row | refused | refused |
| A row is added | refused, because `Before` does not have it: an old name cannot come back | cannot be seen |
| A registration goes, and its row stays | refused, when a file of the commit had the name before and no file of it has it after | refused, when no code has the name |
| A row goes, and its registration stays | refused, when a file of the commit has the name | refused |
| The file is gone | the same rules, with an empty list | the same |

The first commit of this work carries the list itself. The check is not there yet, so nothing refuses its rows.

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The Prometheus client accepts two lists of labels under one name from a collector that describes nothing | The first two rows of "Facts" in `docs/plugin-development/metrics.md` | The list must belong to the name, and every owner has to know the others | Read in the source. `TestTwoSubjectsUnderOneName` stays the first test of phase 1 | confirmed |
| A-2 | Prometheus stores an absent label and an empty one as the same | The row on the data model in "Facts" of the same page | A query over both subjects misses one | The page of Prometheus | confirmed |
| A-3 | `ProcessManager.RecordCrash` runs for a plugin inside the daemon too | `runPluginPhase` and `restartHandshake` start `superviseProcess` for each process that runs, on both transports. It ends in `applyFailurePolicy`, which calls `RecordCrash` | States of a dead internal plugin stay | Read in the source. `TestPluginDeathMarksItsSubjects` has both kinds | confirmed |
| A-4 | An apply that VPP still owes, because it is not connected yet, returns no error from `applyAndPublish` | `applyConfig` returns nil for a pass that is put off | The interfaces are missing from the metrics until VPP connects | Read in the source. `TestOwedApplyHasItsObjects` | confirmed |
| A-5 | A DHCPv6 client gets a delegated prefix exactly when its configuration asks for one | `v6Worker.payload` marks each prefix with `Delegated`, under the interface of the client. The client asks for one only when `PDRequested` is set | `delegated-prefix` is `on` where no prefix can come | Read in the source. `TestDelegatedPrefixOfTwoUnits` | confirmed |
| A-6 | `allIfaceEntries` with the PPPoE clients and the loopback names every configured interface | It asks each registered kind for its entries, and leaves out a kind that gives none | An interface has no metric | A test with one interface of each kind in the YANG | unvalidated |
| A-7 | The small list of the check is complete: the collectors, the forwarding of the daemon, and `newStatsGaugeSet` | The main session searched every registration outside the tests. All other names are literals, constants or empty | The check refuses code that is right today | The search. The first run of `report` shows it again | confirmed |
| A-8 | The fixture with a VPP that stops answering can also leave the listing without an answer, and then answer again | `wedgedIfaceCommitReports` in `internal/test/fixture/vpp_fixture_wedged_drivers.go` does it for an address. `fail-syscall` cannot serve: its filter stays for the life of the process | The functional test needs another way to fail the listing | Read in phase 4: silence on the listing itself cannot serve, because a dump without rows reads as an empty list. Silence on `control_ping`, which ends each dump, does it, with a long `alive-time` | wrong as written; `iface-metrics-listing-fails.ci` uses the other way |
| A-9 | The interface plugin gets one `config-complete` for each reload in which it took part, accepted or refused | `sendTransactionReceipt` sends it to each participant that declared the callback, and `completeRolledBack` sends it with false after a rollback. `openReloads.complete` says when the last one ended | An object that a commit dropped stays until the next reload | Read in the source. `TestEndOfReloadSettlesTheObjects` | confirmed |
| A-10 | Only `setResolverConfig` changes the published configuration | It is the only writer of `runningConfig` in `internal/component/iface` | The objects follow a configuration that Ze does not publish | A search of the package. `TestFailedUndoShowsThePublishedConfiguration` | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Two subjects print the same line, and the client answers the whole scrape with an error | HTTP 500 from `/metrics` | `about` is in every line and has one owner. A raw metric under the name of a subject is refused |
| R-2 | 63,000 lines make a scrape slow | The measurement of phase 7 | The label texts are built once, when the object appears, and not at each scrape |
| R-3 | The lock of a subject delays a hot counter | A profile of a later child | A handle changes its number without the lock of the subject |
| R-4 | A first publish of a large forked plugin needs many requests | The forked test with 262,144 series | The publisher splits it already. `complete` comes after the last one |
| R-5 | Devices of containers come and go, and with them 63 lines each | The scrape of a host with many containers | It is the rule: the device is an object of the system |
| R-6 | A wrong declaration stops the start of Ze | Any test that links the package | The same as a wrong environment variable or address family today |
| R-7 | Another session edits `internal/component/iface` at the same time (`spec-iface-apply-on-device-appear.md`) | A conflict in `register.go` | This work adds one call in `applyPendingConfig`, one in `OnConfigure` and one in `OnConfigComplete`, and edits `rate.go` |
| R-8 | VPP has one count of dropped packets for both directions, so `out` is a 0 that nobody counted | Known today, from `readVPPIfaceStats` | It is so today under the old name. The VPP child owns it (umbrella, child 4) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Monitoring. A scrape can fail as a whole (R-1). Forwarding and sessions do not depend on it |
| How is it reverted? | One revert for each commit. No stored data and no configuration changes |
| Who else touches this path? | The later children, `spec-iface-apply-on-device-appear.md`, `spec-dataplane-drift-coverage-and-monitoring.md` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A configuration with an interface whose card is missing | → | `OnConfigure`, `Extend`, the scrape | `test/plugin/iface-metrics-card-missing.ci` |
| A reload that adds, keeps and drops interfaces | → | `Extend`, `OnConfigComplete`, `Reconcile` | `test/plugin/iface-metrics-reload.ci` |
| A reload that the interfaces apply and another plugin refuses | → | the undo, `OnConfigComplete`, `Reconcile` | `test/plugin/iface-metrics-reload-refused.ci` |
| A unit that asks for an address by DHCP | → | `DHCPClient.settleFamily`, the subject `dhcp` | `test/plugin/iface-dhcp-no-address-metric.ci` |
| A forked plugin that declares a subject, is killed and comes back | → | `MetricsPublisher`, `pluginMetricSet`, `ProcessManager` | `test/plugin/plugin-metrics-forked-state.ci` |
| `./le commit create` with a new `ze_` metric in the old way | → | the check | `TestCommitCreateRefusesAMetricOutsideTheForm` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Ze starts with `wan0` in the configuration, and no listing was made yet | A scrape shows `traffic` and `link` of `wan0` with `unreadable` at 1 and their other states at 0, and their 13 numbers at 0 | The other subjects of `wan0` show what the configuration says, because that is known |
| AC-2 | `wan0` is configured and its card is missing | `traffic` and `link` show `missing` at 1. All their lines are there, as after a start with the card | The numbers stay, because the interface is still configured |
| AC-3 | The listing fails while `wan0` has traffic, then works again | `unreadable` is 1 within 2 seconds, and `present` and `up` are 1 within 2 seconds after it works. The numbers keep their last value. The first listing that works adds the traffic of the time between | The states of DHCP and PPPoE do not change, because they do not come from the listing |
| AC-4 | The listing hangs | `unreadable` is 1 at most 6 seconds after the last listing that worked | The same as in AC-3. An interface that is disabled keeps `disabled` |
| AC-5 | A DHCP client asks, gets an address, and loses it | `dhcp` shows `waiting`, then `present`, then `missing`. `ze show doctor` has the same fault as today | The fault after one minute stays, because the metric does not replace it |
| AC-6 | A unit without DHCP, and a unit with DHCP that is disabled | `dhcp` shows `not-configured` for the first and `disabled` for the second | Both have all six lines, because the state belongs to every interface |
| AC-7 | A reload adds `lan1`, keeps `wan0` and drops `lan0`, and is accepted | `lan1` has all its lines, `lan0` has none, and the numbers and states of `wan0` are those from before | A device that is still in the system after `lan0` left the configuration stays, under its device name. `lan0` itself stays until the reload is accepted |
| AC-8 | A reload turns `router-advertisement` on for a unit, and a later one turns it off | The two numbers appear at 0 with the reload and go with the later one. The state is there all the time | The state with `not-configured`, by the rule |
| AC-9 | States change and a commit runs while 1,000 scrapes are made | In each scrape, every object has exactly one state at 1 for each `about` | None: two or no state at 1 is the fault that the design removes |
| AC-10 | Two subjects with different labels stand under `ze_interface_state` | One scrape shows both, and answers 200 | A label that one of them does not have is absent from its lines |
| AC-11 | A declaration is outside the form, has no states, or repeats a target and `about` | The start stops with a text that names the target, the `about` and what is wrong | A second `about` under one target, which is normal |
| AC-12 | `lo` is not configured, and a device `test0` is made and deleted | `lo` is there. `test0` appears with a listing and goes with a listing that lacks it | `test0` also stays while listings fail, because nobody knows that it left |
| AC-13 | `wan0` stands for the device `eth0` by `os-name` | `wan0` counts the traffic of `eth0`. No line of Ze's own has `interface="eth0"` | `eth0` in the Netdata-compatible metrics, which do not change |
| AC-14 | `wan0` has a unit with `vlan-id 100` | `traffic` has one object for `wan0` and one for the unit, each with its own numbers | The traffic of the unit is in both, as the kernel counts it |
| AC-15 | The VRF device of the instance `red` is deleted | `ze_network_instance_state` of `red` shows `missing`. An instance with no interface shows `present` and the number 0 | `default` stays `present` |
| AC-16 | A forked plugin with a subject is killed | Each of its objects that is `on` shows `unreadable`, and its numbers stay | An object that is `off` keeps `not-configured`, because the configuration says that |
| AC-17 | That plugin starts again and has one object less | The states come back, the missing object goes, and no scrape lacks an object that stayed | The numbers go on from the value in the daemon, as today |
| AC-18 | A forked plugin holds 262,144 series and asks for one more | The first 262,144 are shown. The next is refused with one WARN line | Changes of the series that it holds go on |
| AC-19 | A commit adds a registration of `ze_new_total` in the old way | `./le commit create` refuses it and names the page with the form | A registration in the package of the Netdata-compatible metrics and an old name of the list are accepted |
| AC-20 | A commit adds a row to the list of names, or leaves a row whose name has gone | `./le commit create` refuses it and names the row | A commit that only removes rows of converted names is accepted |
| AC-21 | The work is done | The scrape has the new names, and none of the 27 old metrics. `ze show interface rate` still prints rates | `ze_network_instance_interfaces`, which is an old name and a new one: it has the label `network_instance` and an `about`, and no label `instance`. The two rows that go to other children |
| AC-22 | 1,000 interfaces with one unit each | A scrape has 63,000 lines about them and takes less than 1 second on the development machine, a tenth of the 10 seconds that Prometheus waits by default. A change of a state allocates nothing | A higher number of lines where optional features are on |
| AC-23 | A reload drops `lan0` and adds `lan1`. The interfaces apply it, and another plugin refuses it | No scrape lacks `lan0`. Its counters of link events and of router advertisements do not fall. `lan1` is gone when the refusal is reported | A client that Ze stopped for the commit starts again, and its state says what it does now. The traffic totals of a device that Ze made again keep their value and grow from there |
| AC-24 | The undo of a refused reload fails | The objects are those of the configuration from before, which Ze publishes | States such as `missing`, because the undo did not bring everything back |
| AC-25 | A reload starts a plugin that was down, and is refused | The objects of the plugin are those from before the reload, with the same states and numbers. For each subject, the shared code says the same as before about `complete` | Each of them that was `on` is `unreadable`, because the plugin was down before too |
| AC-26 | `dhcp-auto` is set and there is no Ethernet interface. Then one is there and its client cannot start | First `ze_daemon_state` with `about="dhcp-auto"` shows `missing`. Then it shows `present`, and `dhcp` of that interface shows `missing` | An explicit DHCP block in the configuration gives `disabled` |
| AC-27 | A `pppoe-client` without `ipv6` enabled, whose session comes up and is lost | `pppoe-client` shows `discovery`, `up` and `disconnected`. `pppoe-ipv6cp` shows `not-configured` all the time | `pppoe-ipv6cp` of a client with `ipv6` enabled shows `down` or `opened` |
| AC-28 | The cable of `wan0` is pulled and put back | `link` shows `down`, then `up`. `traffic` stays `present` | `link` is `missing` and not `down` when the card itself is gone |
| AC-29 | `wan0` has 10 GB in the kernel when Ze starts, and the first listing comes after a scrape. Then the kernel sets its total back to 0 and counts 5 MB more | The counter shows 0 before and after the first listing, then only what was counted since. After the setting back it is 5 MB higher than before, and it never fell | `ze show interface` shows the count of the kernel |
| AC-31 | The card of `wan0` is taken out, and another one with 3 GB in its count takes its place | The counter keeps its value and grows from there, and the 3 GB are not in it | None |
| AC-30 | A plugin starts for the first time, in the daemon or in a process of its own, and one of its subjects has no object | Before its first `Reconcile`, the shared code says that no subject of the plugin is complete. After the start, it says that each subject that the plugin declares is complete, also the one with no object | The scrape has no line for the subject with no object, because nothing is there to show |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Pulls the network card of a configured interface and waits for the alert | device gone -> listing -> `missing` -> scrape -> alert | `test/plugin/iface-metrics-card-missing.ci` |
| 2 | Alerts on an interface that has no address by DHCP | client -> `missing` or `waiting` -> scrape | `test/plugin/iface-dhcp-no-address-metric.ci` |
| 3 | Adds an interface and sees it in the graph at once | commit -> `Extend` -> scrape | `test/plugin/iface-metrics-reload.ci` |
| 4 | Runs a plugin of another author that dies | plugin dies -> process manager -> `unreadable` -> scrape | `test/plugin/plugin-metrics-forked-state.ci` |
| 5 | Commits a change that a routing plugin refuses, and keeps the graph | refusal -> undo -> end of the reload -> scrape | `test/plugin/iface-metrics-reload-refused.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestTwoSubjectsUnderOneName` | AC-10, A-1 | written, `internal/core/metrics/subject_scrape_test.go` |
| `TestDeclarationOutsideTheFormIsRefused` | AC-11, one case for each row of the table of fields and for each kind of number. Two subjects with a counter and a raw total under one name are accepted, and a counter and a gauge are not | written, `internal/core/metrics/subject_declare_test.go` |
| `TestRawTotalCountsWhatWasGained` | AC-29 and AC-31, one case for each row of the table of readings, in the daemon and from a forked plugin | written, `internal/core/metrics/subject_number_test.go` and `pkg/plugin/sdk/metrics_subjects_test.go` |
| `TestReconcileFollowsTheUse` | Each row of the table of `Extend` and `Reconcile` | written, `internal/core/metrics/subject_objects_test.go` |
| `TestExtendTakesNothingAway` | `Extend` with a shorter list and with a lower use | written, `internal/core/metrics/subject_objects_test.go` |
| `TestFirstReconcileIsComplete` | AC-30 in the daemon: a `Reconcile` with no configured object says `complete`. `Extend` and a listing do not. It stays when the plugin dies | written, `internal/core/metrics/subject_objects_test.go` |
| `TestObjectStaysWhileOnePartHasIt` | The configured part and the device part, and the higher use of the two | written, `internal/core/metrics/subject_objects_test.go` |
| `TestScrapeShowsOneStateAtOne` | AC-9, with the race detector | written, `internal/core/metrics/subject_scrape_test.go` |
| `TestStaleReadingIsUnreadable` | AC-4, with a test clock. An object that is `off` or `disabled` keeps its state | written, `internal/core/metrics/subject_objects_test.go` |
| `TestHandleOfARemovedObjectDoesNothing` | A late count does not bring the object back | written, `internal/core/metrics/subject_number_test.go` |
| `TestSubjectBeforeTheRegistry` | Values from before the registry are in its first scrape | written, `internal/core/metrics/subject_scrape_test.go` |
| `TestRawMetricUnderASubjectNameIsRefused` | R-1 | written, `internal/core/metrics/subject_scrape_test.go` |
| `TestInterfaceObjects` | AC-1, AC-12 to AC-14, A-6 | written, `internal/component/iface/metric_traffic_test.go` |
| `TestListingFailureMarksUnreadable` | AC-3, and that DHCP does not change | written, `internal/component/iface/metric_traffic_test.go` |
| `TestListingFromBeforeACommitWritesNothing` | A listing that began before a commit, and one that began before a link event added a device | written, `internal/component/iface/metric_traffic_test.go` |
| `TestLinkStates` | AC-28, and a word that is neither `up` nor `down` | written, `internal/component/iface/metric_link_test.go` |
| `TestInstanceStateTellsGoneFromEmpty` | AC-15 | written, `internal/component/iface/instance_metric_test.go` |
| `TestRefusedCommitKeepsTheObjects` | A failed apply changes no object, no state and no number | written, `internal/component/iface/metric_reload_test.go` |
| `TestEndOfReloadSettlesTheObjects` | AC-7, AC-23, A-9: accepted, refused, two open reloads, and an apply of whole sections | written, `internal/component/iface/metric_reload_test.go` |
| `TestFailedUndoShowsThePublishedConfiguration` | AC-24, A-10 | written, `internal/component/iface/metric_reload_test.go` |
| `TestOwedApplyHasItsObjects` | A-4, and that `applyOwedConfig` changes no object | written, `internal/component/iface/metric_reload_test.go` |
| `TestDHCPStates` | AC-5 and AC-6, for each state of the table | |
| `TestDHCPClientThatCannotStartIsMissing` | The path of `reconcileDHCP` that only logs today, a build without the factory, and no event bus. The same for router advertisements | |
| `TestDHCPAutoStates` | AC-26, and that the object stays when a commit lets the client run on | |
| `TestDelegatedPrefixOfTwoUnits` | Two clients of one interface, one with a `vlan-id`: each has its own state and number under the configured name | |
| `TestPPPoEClientStates` | AC-27, and `missing` without a client | |
| `TestInterfacePluginReconcilesEverySubject` | AC-30: after a start with a configuration that has no interface, each subject whose owner is `interface` is complete | |
| `TestPluginDeathMarksItsSubjects` | AC-16, for a plugin in the daemon and one in its own process, and for a block whose name is not that of its registration | written, `internal/component/plugin/process/metric_objects_test.go` |
| `TestFailedRestartMarksItsSubjects` | An operator starts a healthy plugin again. The new process sets its states and then fails before it runs | written, `internal/component/plugin/process/metric_objects_test.go` |
| `TestHeldDownPluginGetsItsObjectsBack` | AC-25, for a plugin that had said `complete` and for one that had not | written, `internal/component/plugin/process/metric_objects_test.go` |
| `TestCompleteRemovesWhatWasNotSent` | AC-17. AC-30 in a process of its own: a subject with no object is in `complete` | written, `internal/core/metrics/subject_sent_test.go` and `internal/component/plugin/server/dispatch_metrics_subjects_test.go` |
| `TestOldPublishKeepsItsMeaning` | A message without the new fields | written, `internal/component/plugin/server/dispatch_metrics_subjects_test.go` |
| `TestMetricFormCheck` | AC-19 and AC-20, one case for each row of the two tables. Also: an empty name is accepted, a constant of another file and of another package is read, and `counter.Histogram()` with no argument is no registration | written, `internal/le/arch/metricform/metricform_test.go` |
| `TestEverySubjectHasTheForm` | Every subject that the daemon links | written: `internal/component/plugin/all/metric_subjects_test.go` |
| `BenchmarkScrapeThousandInterfaces` | AC-22 | |
| `TestSetStateDoesNotAllocate` | AC-22 | written, `internal/core/metrics/subject_objects_test.go` |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| series of one plugin | 0 to 262,144 | 262,144 | N/A | 262,145 |
| octets of all label values | 0 to 16,777,216 | 16,777,216 | N/A | 16,777,217 |
| place of a state | 0 to the number of states less 1 | the last state | -1 | the number of states |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `iface-metrics-card-missing` | `test/plugin/iface-metrics-card-missing.ci` | The card of a configured interface goes and comes back. Scrapes before, during and after | written, `test/plugin/iface-metrics-card-missing.ci` |
| `iface-metrics-reload` | `test/plugin/iface-metrics-reload.ci` | AC-7 and AC-8 | |
| `iface-metrics-reload-refused` | `test/plugin/iface-metrics-reload-refused.ci` | AC-23, with the fixture plugin that refuses its part of the reload | written, `test/plugin/iface-metrics-reload-refused.ci` |
| `iface-metrics-listing-fails` | `test/plugin/iface-metrics-listing-fails.ci` | VPP does not answer the listing (A-8), then answers again | written: `test/plugin/iface-metrics-listing-fails.ci` |
| `iface-dhcp-no-address-metric` | `test/plugin/iface-dhcp-no-address-metric.ci` | Exists. Gets the new name and the state `waiting` | |
| `iface-link-flap-during-commit` | `test/plugin/iface-link-flap-during-commit.ci` | Exists. Gets the new names | written: `test/plugin/iface-link-flap-during-commit.ci` |
| `plugin-metrics-forked-state` | `test/plugin/plugin-metrics-forked-state.ci` | AC-16 and AC-17, with the fixture plugin | written, `test/plugin/plugin-metrics-forked-state.ci` |

Existing tests change their names and expectations with the metrics: `rate_test.go`, `rate_bond_test.go`, `instance_metric_test.go`, `delegated_metrics_test.go`, `dhcp_address_fault_linux_test.go`, `ifacera_test.go`, and the two metrics tests of `pppoeclient`. `rate_bond_test.go` requires that the label `mode` moves, which the ruling forbids. `ze-test-judge` judges these changes.

## Subsystems changed
- `internal/core/metrics` - the subjects, their collector, and the kind of a name of a subject
- `internal/component/iface` - declares the subjects of the interfaces, gives them their objects at an apply and at the end of a reload, writes what the listing and the PPPoE session know
- `internal/plugins/iface/dhcp` - the state of each address family of a client
- `internal/plugins/iface/ra` - the numbers of the router advertisements
- `internal/component/l2tp/pppoeclient` - the state of IPv6CP and the renegotiations of a PPPoE client
- `internal/component/plugin/server` - what a forked plugin publishes goes into the subjects
- `internal/component/plugin/process` - tells the subjects that a plugin died or was removed, and holds the objects of a plugin that was down
- `pkg/plugin/rpc` - the new fields and limits of `metrics-publish`
- `pkg/plugin/sdk` - the publisher sends subjects, and a third-party plugin can declare one
- `internal/component/plugin/registry` - binds the subjects when the daemon makes its registry
- `internal/component/plugin/cli` - binds the subjects of a forked plugin to its publisher
- `internal/core/ipc/yang` - the message `metrics-publish`
- `internal/le/arch/metricform` - the check at commit, a new package
- `internal/le/verify/engine` - one stage that runs the check on the whole tree

`internal/le/register.go` gets one blank import of the new package. The forked fixture in `internal/test/fixture` declares a subject, for the test plan above.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/core/ipc/yang/ze-plugin-engine.yang`, `rpc metrics-publish`. No configuration |
| YANG validation constraints | Yes | `max-elements`, the enumeration of `kind`, `length` of `about` and of each state |
| YANG custom validators | No | The native ones are enough |
| CLI commands/flags | No | `show metrics` prints the new names with no change |
| CLI grammar (keyword before value) | N-A | No `ze` command is added |
| Editor autocomplete | N-A | No configuration |
| Functional test for new RPC/API | Yes | `test/plugin/plugin-metrics-forked-state.ci` |
| Pipe completeness | N-A | No command |
| Env var registration | N-A | None |
| Doctor check for runtime dependencies | N-A | No new dependency |
| Doctor code per problem class | No | No new problem for an operator. The DHCP fault keeps its code. A refused series of a plugin keeps its WARN line of today |
| Prometheus counters/metrics | Yes | "The subjects of an interface" |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP |

Discovery: `ai/INDEX.md` gets the command of the check in the row of the metrics. `ai/patterns/plugin.md` and `ai/patterns/registration.md` show a subject where they show a raw metric. The check prevents a regression.

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/interfaces.md`, `features/ipv6-router-advertisements.md`: the names |
| 2 | Config syntax changed? | No | - |
| 3 | CLI command added/changed? | No | - |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/process-protocol.md`, "Plugin metrics" |
| 5 | Plugin added/changed? | No | - |
| 6 | Has a user guide page? | Yes | `docs/guide/monitoring.md`: the tables and both alerts. `docs/guide/configuration.md`: the three places that name a metric |
| 7 | Wire format changed? | No | No protocol of a peer |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/plugin-development/protocol.md`, `docs/plugin-development/metrics.md`, `ai/rules/plugins.md` where it shows a raw metric |
| 9 | RFC behavior implemented, changed, or newly proven? | No | - |
| 10 | Test infrastructure changed? | No | - |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | See Public Pages |
| 12 | Internal architecture changed? | Yes | `docs/architecture/decisions/001-pull-model-metrics.md`: the subjects, and that "only a measurement publishes one" is about `RetainSeries` alone |
| 13 | Route metadata keys added/changed? | No | - |
| 14 | Prometheus counters added/changed? | Yes | `docs/plugin-development/metrics.md`: the pattern, with the two steps for the objects; the inventory; the example of "Naming Policy", whose `address-ipv4` becomes `dhcp`; "Raw Counters and Netdata Names", which says that a raw total of a subject is a counter of what Ze has counted |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | - |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `docs/features/interfaces.md`, `docs/architecture/iface/logical-name-resolution.md`, `docs/architecture/iface/management.md`, `docs/architecture/l2tp/cpe-1-pppoe-client.md`, `docs/architecture/traffic/traffic-usage.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | The alerts of `docs/guide/monitoring.md` |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/interfaces.md`, `features/ipv6-router-advertisements.md` | The names | 4, 5 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/monitoring.md`, `docs/guide/configuration.md`, `docs/features/interfaces.md` | The names, the labels, the type of the traffic totals, the alerts | 4, 5 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/developers/index.md`, which names `metrics-publish` | Check the sentence | 2 |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | none: search for `ze_interface_`, `ze_iface_`, `/metrics` in those pages | - | - |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `configuration-interfaces.md`, `feature-inventory.md`, `iface-netlink.md`, `interface.md`, by a search for the old names | The names | wiki sync |

## Design presentation

### What changes

Every configured interface is in the metrics from the moment it is configured, and stays there when its card is missing or Ze cannot read it. What changes is the value. Each thing that an interface can have, such as its link, an address by DHCP or a PPPoE session, has a state that says in words what the situation is. A plugin that dies no longer leaves values that look healthy. A commit that is refused takes no interface out of the graph. A commit to the repository that adds a metric in another form is refused.

Ze holds one value for each set of states, and prints one line for each state from it. The metrics of a feature are declared in the package that holds its configuration, and no central list exists.

An object is added when the configuration is applied, and taken away when the whole reload has ended. So nothing leaves before Ze knows that every plugin accepted the change.

The words in the brackets are those of the configuration. So the state of an address by DHCP is `about="dhcp"`, and `about="dhcpv6"` for IPv6. The example that Thomas approved with the form says `address-ipv4`. No metric has that name, so the page gets `dhcp` in its place.

### Before and after

1. The card of `wan0` is missing.

   Before, nothing:
   ```
   (no line with wan0)
   ```
   After:
   ```
   ze_interface_state{about="traffic",interface="wan0",state="present"} 0
   ze_interface_state{about="traffic",interface="wan0",state="missing"} 1
   ze_interface_state{about="traffic",interface="wan0",state="disabled"} 0
   ze_interface_state{about="traffic",interface="wan0",state="unreadable"} 0
   ze_interface_bytes_total{about="traffic",direction="in",interface="wan0"} 812345
   ```

2. The unit 0 of `wan0` lost its address from DHCP.

   Before, the same as when it never had one:
   ```
   ze_iface_dhcp_address_held{family="ipv4",interface="wan0",unit="0"} 0
   ```
   After:
   ```
   ze_interface_state{about="dhcp",interface="wan0",state="not-configured",unit="0"} 0
   ze_interface_state{about="dhcp",interface="wan0",state="disabled",unit="0"} 0
   ze_interface_state{about="dhcp",interface="wan0",state="waiting",unit="0"} 0
   ze_interface_state{about="dhcp",interface="wan0",state="present",unit="0"} 0
   ze_interface_state{about="dhcp",interface="wan0",state="missing",unit="0"} 1
   ze_interface_state{about="dhcp",interface="wan0",state="unreadable",unit="0"} 0
   ```

3. The alert for an interface without an address.

   Before: `ze_iface_dhcp_address_held == 0`

   After: `ze_interface_state{about="dhcp",state=~"waiting|missing|unreadable"} == 1`

4. The traffic of an interface in bytes for each second.

   Before: `ze_interface_rx_bytes_per_second{name="eth0"}`

   After: `rate(ze_interface_bytes_total{interface="wan0",unit="",about="traffic",direction="in"}[5m])`

   The number holds what Ze has counted since the interface is there, and not the count that `ip -s link` prints. `unit=""` leaves out the units with a `vlan-id`, whose traffic is in the count of the interface already.

5. A commit that adds a metric in the old way.

   Before: it is accepted.

   After: `./le commit create` refuses it, names the metric and the file, says that every metric of Ze is declared as a subject, and points to "Naming Policy" in `docs/plugin-development/metrics.md`.

6. The number of times that Ze began to apply the interfaces. It is about Ze itself, and the word for that is `daemon`. There is only one, so the brackets do not say which.

   Before: `ze_iface_config_apply_started_total 3`

   After: `ze_daemon_applies_total{about="interfaces",result="started"} 3`

7. The alert for a link that is down. Before, no metric of Ze's own says it.

   After: `ze_interface_state{about="link",state="down"} == 1`

8. The type of a traffic total, which a scrape prints above it.

   Before: `# TYPE ze_interface_rx_bytes_total gauge`

   After: `# TYPE ze_interface_bytes_total counter`

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| A helper over the gauges of today: one gauge for each state, changed under a lock as `SeedGaugeSeries` does | The client reads the values after the lock is gone, so a scrape can show two states or none. A forked plugin would send each state by itself, against a limit that counts each |
| One list of labels for each name, with empty values where a label does not apply | Every feature has to know the labels of all the others, or a central table does. A build without a feature, or a third-party plugin, has another list |
| The first caller decides the list of a name | The result depends on the order of the start |
| The registry asks each feature for its values at a scrape | The decision on the metrics model sets that aside, and a forked plugin cannot be asked |
| A baseline file of its own for the check | The list of old names has the same rows already |
| The plugin itself writes `unreadable` when it ends | A plugin that is killed writes nothing |
| Take an object away when the interfaces have applied a commit, and bring it back at an undo | Its counters start again at 0 after a commit that another plugin refused. A refused commit has to leave everything as it was |
| Change no object before the reload has ended | A client that starts during the apply would have no object to write to |
| Leave raw totals gauges | OSPF and IS-IS count under the same names, and one name has one kind. Prometheus expects a counter in `rate()` |
| Show the count of the kernel as the counter | Before the first reading it would be a 0 that is not true, and the jump after it would look like traffic |
| Show a raw total only after its first reading | The ruling wants each number of an object from the start |

### Documents departed from

`docs/plugin-development/metrics.md`, "Raw Counters and Netdata Names".

- It says now: totals that the kernel or VPP counts are gauges with a name in `_total`, because they can be set back to 0, and a counter of the Go client panics when it falls.
- It says now too that the values "match the dataplane counters directly".
- It says after this work: a raw total of a subject is a counter. It holds what Ze has counted for the object since the object is there, added up from the readings, so it never falls. `ze show interface` and the Netdata-compatible metrics give the count of the kernel. A raw total that is still registered in the old way stays a gauge until its child converts it.
- Why: the ruling wants the number from the start, and the count of the kernel is not known then. A 0 that jumps to that count would look like traffic. And one name has one kind: OSPF and IS-IS count their packets and drops under the names that the totals of the kernel have.

### Choices for Thomas

none

## Implementation Steps

Each phase edits its own pages and removes its own rows from the list of names.

1. **Phase: Wiring (MANDATORY FIRST)** -- the subject with its collector, bound in `SetMetricsRegistry`, and the subject `traffic` with its objects: added after an apply that worked, settled at the end of a reload
   - Tests: `TestTwoSubjectsUnderOneName` first, because A-1 carries the design. Then `iface-metrics-card-missing.ci`, `TestEndOfReloadSettlesTheObjects`, `TestRefusedCommitKeepsTheObjects`, `TestFailedUndoShowsThePublishedConfiguration`, `TestOwedApplyHasItsObjects` and `iface-metrics-reload-refused.ci`
   - Verify: the functional test fails before the change, because a missing card has no line
2. **Phase: shared code whole** -- `Extend`, `Reconcile`, the two parts, "fresh for", handles, the three kinds of numbers, the forked plugin, the death of a plugin, a plugin that was down, the limits
   - Tests: the unit tests from `TestRawTotalCountsWhatWasGained` to `TestRawMetricUnderASubjectNameIsRefused`, those of the plugin, and `plugin-metrics-forked-state.ci`
   - Verify: kill the fixture plugin and read `unreadable`
3. **Phase: the check** -- `./le arch metric-form`
   - Tests: `TestMetricFormCheck`, `TestCommitCreateRefusesAMetricOutsideTheForm`, `TestEverySubjectHasTheForm`
   - Verify: `report` on the tree lists the old names and nothing else
4. **Phase: what the listing knows** -- `traffic` whole, `link`, `bond`, the network instances, `link-resync` and `interfaces` of Ze itself
   - Tests: `TestInterfaceObjects`, `TestListingFailureMarksUnreadable`, `TestListingFromBeforeACommitWritesNothing`, `TestLinkStates`, `TestInstanceStateTellsGoneFromEmpty`, `iface-metrics-listing-fails.ci`, `iface-link-flap-during-commit.ci`
   - Verify: the rates are gone from the scrape, and `ze show interface rate` works
5. **Phase: what the clients know** -- `dhcp`, `dhcpv6`, `dhcp-auto`, `delegated-prefix`, `router-advertisement`, the two of PPPoE
   - Tests: `TestDHCPStates`, `TestDHCPClientThatCannotStartIsMissing`, `TestDelegatedPrefixOfTwoUnits`, `TestDHCPAutoStates`, `TestPPPoEClientStates`, `TestInterfacePluginReconcilesEverySubject`, `iface-dhcp-no-address-metric.ci`, `iface-metrics-reload.ci`
   - Verify: a restart of a client after a change of its settings does not take a line away
6. **Phase: pages** -- what no earlier phase edited, and the search for the 27 old names over the whole repository
   - Verify: the search finds them only in records and in the history, and `ze_network_instance_interfaces` also as the new name
7. **Phase: cost** -- the benchmark with 100 and 1,000 interfaces, and the forked plugin at its limit
   - Verify: the measured numbers replace the estimates in "What it costs", with the machine named

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Each state of each subject has code that writes it, and a test that shows it |
| Correctness | No path writes `present` or `up` from old data. A failed read never writes 0 |
| Naming | `about` and the states are words of the configuration where it has one |
| Data flow | Only these make or remove an object of an interface: an apply that worked and the search of `dhcp-auto` add one, the end of a reload takes one away, and the listing does both for devices. A link event can add a device. No client and no sender does |
| Operator errors and doctor codes | The refusal of the check has the fix on its last line |
| Rule: no-layering | No old name stays beside a new one |
| Rule: goroutine-lifecycle | No goroutine is added |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| 27 rows gone from the list of names | `cut -f7 docs/plugin-development/metric-names.tsv` prints no line that is `1` |
| The check runs at commit | `./le arch metric-form check` exits 0 |
| No helper of its own for series in the changed packages | `grep -rnE "heldGauge\|cleanStale" internal/component/iface internal/plugins/iface` finds nothing |
| The pages | `./le doc check all` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | The place of a state, the length of each text and each limit of a message from a forked plugin. The daemon trusts none of them |
| Resource exhaustion | The limit of series and of octets holds on the side of the daemon |
| Ownership | A plugin changes only the subjects that it declared, and cannot take one that another plugin holds |

### Failure Routing

| Failure | Route To |
|---------|----------|
| `TestTwoSubjectsUnderOneName` fails | DESIGN: the list of labels has to belong to the name |
| A scrape answers 500 | R-1 |
| An object of a dropped interface stays after an accepted reload | A-9: the end of the reload did not arrive |
| Lint failure | Fix inline |
| A functional test fails | Read the AC: a wrong AC goes to DESIGN, a correct one to IMPLEMENT |
| 3 fix attempts failed | STOP. Report the three, and ask |

## State of the work (2027-01-02)

Thomas agreed to the plan of the umbrella and to its four recommendations. Once its judge approved, each child is implemented with no further word from him. He forbade a push and Docker on the Mac for this work. Phases 1 to 4 are written.

| Phase | State | Commit |
|-------|-------|--------|
| 1 and 2, shared code; traffic; forked plugins | done | e2e163e648, ccd09ffe05, e5bac471b5 |
| 3, the check | done. `TestEverySubjectHasTheForm` came with phase 4 | fe5938fd6a |
| 4, link, bond, network instances, Ze itself | done | 1051f60851 |
| 5, DHCP, router advertisements, PPPoE, `dhcp-auto` | next, nothing written | |
| 6, pages no phase edited | open | |
| 7, cost with 100 and 1,000 interfaces, and the fork at its limit (AC-18, AC-22) | open | |

**Phase 5 starts from this.** Six rows of `docs/plugin-development/metric-names.tsv` have 1 in the last column, and go. `interfaceSubjects` in `internal/component/iface/metric_objects.go` gets a row for each subject of an interface. `metric_link.go` and `metric_bond.go` are the models, and `docs/plugin-development/metrics.md`, "How an Owner Writes One", is the page. In that page the example `about="address-ipv4"` becomes `about="dhcp"`: the word for it is decided. A subject whose owner is not the listing needs no mark when a listing fails. An object must exist before its client starts (`extendMetricObjects` runs before that). A listing, an event or a client can write before the first configuration is applied, and then nothing may break: that was a crash in phase 4. `TestInterfacePluginReconcilesEverySubject` is not written; `TestStartGivesEverySubjectItsObjects` covers the subjects of phase 4.

**Owed at the closure.** Pages got new decision rows since the judge approved, so `./le spec design check` lists owed rows. The assumptions of the first table need their last status. Metrics of other sessions in the form exist already: `internal/component/bgp/plugins/adj_rib_in/refused_route_metric.go` belongs to child 2.

**After this spec.** Children 2 to 5 (BGP; IPsec, OSPF and IS-IS; VPP; the other services) each get a spec and a judge. Child 3 brings Thomas one decision, with the measured time of a scrape: 75 lines or 15 for an interface without OSPF. On VPP the state of `link` follows the admin state until `plan/release/fixes/spec-vpp-link-follows-the-cable.md` is implemented. The session that wrote both proposed that one before phase 5 and told Thomas; he did not object.

## Design Insights
- A lock around the collection of a metric does not cover the reading of its value. `Gather` reads it after the collector returned.
- An owner that has applied its part of a commit does not know yet whether the commit stands. Only the end of the reload says it.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| One stored value for a set of states | One gauge for each state | Exactly one state is 1, in the daemon and over the process boundary |
| The labels belong to the subject | The labels belong to the name | No owner needs to know another |
| Every subject has states | Numbers that Ze counts itself without a state | Rule 4 of "Naming Policy". The counters of a plugin that died look healthy |
| Objects are added at the apply and taken away at the end of the reload | Both at the apply | A commit that another plugin refuses leaves the objects and their counters as they were |
| The objects follow the published configuration | The configuration that was applied | After an undo that failed, Ze publishes the old one. An apply that was owed publishes nothing |
| A poll has an end of trust | Only an explicit failure | A listing that hangs reports no failure |
| The process manager marks a dead plugin | The plugin does it | A dead plugin cannot |
| A raw total is a counter of what Ze has counted | The count of the kernel, as a gauge or as a counter | It is there from the start and true, it never falls, and one name has one kind |
| The list of old names is the list of the check | A second file | One fact, one place |
| The word for Ze itself is `daemon` (main session, 2027-01-01) | `system`, `ze` | An operator can read `system` as the whole machine. `ze` gives `ze_ze_applies_total` |
| `delegated-prefix` has the label `unit` | The interface alone | Two units can have a client each. One state for both would have two writers |
| `dhcp-auto` has a state of Ze itself beside that of the interface | Only the interface that was found | When none is found, there is no interface to name |

## Known Limitations
- While any interface is selected by its MAC, a link event for an unknown device adds no object, because the event has no MAC and the device can be the card of that interface. The next listing adds it. What is counted for it before that is lost.
- A bond that the listing has, and whose members could not be read, is `unreadable` and not `present`: nobody knows its active members (`BondInfo.MembersUnread`).
- On VPP a network instance is `present` when its IPv4 and its IPv6 table are there, because VPP has no VRF device. Ze reads the tables with every fifth listing, and at once after a commit.
- A card that a commit drops from the configuration, and that the system still has, comes back as a device of the system with the next listing: up to a second later, and with its totals from 0. AC-7 says that it stays.
- A device of the system that has the name of a configured interface, and is not its device, is not shown. `ze show interface` lists it.
- After a refused commit, a DHCP client, a PPPoE client or a sender that Ze had stopped for it starts again. Its state then says what it does, and not what the client before it had reached. The object and the numbers that Ze counts stay.
- The traffic between the end of one Ze and the first listing of the next is in no counter of Ze's own. The same holds for the second before the first listing of a new object. The Netdata-compatible metrics have it.
- The list for `interface` gets `not-configured` for OSPF, IS-IS and IPsec with their child. The umbrella says how the daemon fills in the interfaces that a plugin does not name.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-31 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test unit pkg path <dir>/` for each directory of "Subsystems changed", and `./le test functional plugin` for the scenarios named above
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features: N-A, no protocol of a peer changes

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec
- [ ] **Commit B:** `remove` this spec, in the same `./le commit create` script
