# DDoS Characterization and the Responder Split

Stage 2 of the detector: resolve the victim prefix, classify the attack family,
and split what the local responder and the upstream responder act on. The
subsystem overview is in [the umbrella page](cp-survival-5-detect-0-umbrella.md).

## Why stage 2 exists

The detector once emitted `AttackDetected` with an empty `Target.DstPrefix`. The
`ddos-local` responder gates its nftables drop on a valid prefix, so the whole chain
was wired and inert: no mitigation ever installed.

## Resolving the victim

<!-- source: internal/plugins/ddos/detect/characterize.go -- characterizeTarget, parseTopDestination, dominantDestination -->

The detector reaches trafficusage through `Plugin.DispatchCommand`, the
engine-routed text RPC, with `show traffic usage | limit name <iface>`. A
DirectBridge was planned and does not work: an out-of-process plugin reaches a
sibling plugin through the engine command router.

The victim is the destination with the most bytes, taken as a host prefix (/32
for IPv4, /128 for IPv6). `ddos-local` drops a single victim, so a heuristic
aggregate buys nothing. trafficusage counts IPv4 and IPv6 addresses on each
interface whose `track-ip` is true.

The pick is unreliable, for four reasons:

- **Only the egress program counts destinations.** The ingress program keys the
  source address. An address the router owns leaves by no interface, so
  trafficusage never names it. A forwarded victim is counted on its exit
  interface only. Loopback is the exception, because its traffic both leaves and
  arrives there, so a test on `lo` does not show this.
- **The attacked interface is asked first.** Its egress list holds what leaves it,
  such as the router's own replies. The detector asks every interface
  (`characterizeTargetBoxWide`) only when that list is empty, so unrelated
  traffic can be taken for the victim.
- **The bytes are totals since the programs were attached.** `Counts` gives the
  content of the maps, not the bytes of the attack. A destination that was busy
  for days can win.
- **An interface that trafficusage does not monitor ends the search.** The command
  answers an error, and the detector does not ask for the others. The doctor
  checks are satisfied by any one listed interface, so they do not report it.

When trafficusage names nobody, `dominantDestination` takes the victim from the
recent-flow ring: the destination with the most packets inside
`characterize-window`. Conntrack holds the destination of every tracked flow, so
this can find an address the router owns. It does not correct a wrong victim,
because `queryRecentFlows` limits the query to the address already chosen.

A wrong victim is remote, so `ddos-local` installs nothing for it while
`forward-mitigation` is false, the default, and the attack continues. With
`forward-mitigation` true the FORWARD drop can hit an innocent address.
`ddos-flowspec` in enforce can announce a rule for one from `onDetected`, with
`blackhole-fallback` on a critical attack, and from `onCharacterized` at any
severity. The spec `plan/post-release/features/spec-ddos-victim-address-wrong-or-missing.md`
holds the defect.
<!-- source: internal/plugins/ddos/detect/characterize.go -- characterizeTargetBoxWide, bestDestinationBytes, queryRecentFlows -->
<!-- source: internal/plugins/trafficusage/program_linux.go -- buildCollectionSpec -->
<!-- source: internal/plugins/ddos/local/responder.go -- hookForDirection -->

`classifyDirection` asks the network instance that holds the attacked interface whether it
has the victim. Only when that interface cannot be placed does it ask the default instance
first and then the named ones by name, and the first that has the address wins. Both events
and the incident carry the name in `network-instance`, which is empty for the default
instance and for a remote victim. An address that no route reaches is not local, and that
is an answer. A read that fails is none: if no instance has the address, the victim is remote
and `doctor-ddos-detect-direction-fallback` names each failed read. The responders do not read
the name: `buildDropTerm` and the FlowSpec match hold the address and no instance, so a
drop acts in every instance that has it
([the guide](../../guide/ddos-mitigation.md#an-address-in-two-network-instances)).
<!-- source: internal/plugins/ddos/detect/detector.go -- detector.classifyDirection, detector.reportDirectionFallback -->
<!-- source: internal/core/ddosevent/event.go -- AttackDetected, AttackCharacterized -->
<!-- source: internal/plugins/ddos/local/match.go -- buildDropTerm -->
<!-- source: internal/plugins/ddos/flowspec/match.go -- buildMatch -->

The fallback is the pre-stage-2 behavior: an empty target and
`FamilyGenericFlood`, used when the dispatch is nil, the source errors, or the
source returns no destination. The change is never worse than no stage 2.

## Characterization runs off the rate tick

<!-- source: internal/plugins/ddos/detect/detector.go -- onAttackStart, wg, ctx, stopped -->

The engine round trip runs on its own goroutine with a bounded timeout, so
neither the rate tick nor `d.mu` waits for it. `AttackDetected` is therefore
emitted ASYNCHRONOUSLY, while `Ongoing` and `Cleared` are emitted synchronously
from `onRates`. A subscriber that assumes an order must account for that split.

`detector.Stop()` cancels `d.ctx` and waits on `d.wg`, at shutdown and before a
reconfigure replaces the detector.

"Rate tick" here means one EVALUATION, and `check-interval` decides how many feed
samples make one. The detector folds that many samples and evaluates their peak,
so at the default of 1 an evaluation is a feed sample and at any higher value it
is not. The trigger that starts characterization can therefore fire only once per
`check-interval`.
<!-- source: internal/plugins/ddos/detect/detector.go -- tick, intervalPeak -->

## The two locks, and why the second one exists

<!-- source: internal/plugins/ddos/detect/detector.go -- emitMu, d.mu, attackGen -->
<!-- source: internal/plugins/ddos/detect/characterize.go -- markDetectedEmitted -->

Lock order is `emitMu` then `d.mu`. Never take `emitMu` while holding `d.mu`.

The EventBus fan-out is synchronous and sequential on the emitting goroutine, and
it reaches responders that reconcile the kernel inside the handler
(`ddos-local onDetected` calls `firewall.ApplyTables` which calls the netlink API). Holding
`d.mu` across that parks the detector's whole state behind a netlink round trip,
because the rate tick, `Stop` and the baseline save all take `d.mu`.

`attackGen` is the generation guard. It bumps on every activate and every clear.
`emitDetected` and `emitCharacterized` compare it and emit under `emitMu`. The
tick stages its `Cleared` under `d.mu`, which advances the generation, and
publishes it under `emitMu` as well. A `Cleared` can therefore never interleave
between a stale check and its emit: either it wins the generation race and the
check drops the emit, or it waits for `emitMu` and lands after.

What `emitMu` does not give back is atomicity between a state write and the
generation it belongs to, because `attackGen` moves under `d.mu`. Any state an
emitter records after its fan-out re-checks the generation under `d.mu`.
`markDetectedEmitted` is the only such write.

The reason this matters: a stale `Detected` that lands after a `Cleared` installs a
drop that its own `Cleared` no longer removes. `ddos-local` has a backstop: its
worker removes a rule that has reached `max-mitigation-duration`, one hour by
default. Until then the victim stays blocked for an attack that ended, and with
the leaf at 0 there is no cap. The hour starts when the kernel confirms the rule, or
at the attempt when the answer is unclear. A rule that the firewall refuses is tried
again with no limit in time, and its hour starts only when the kernel takes it.
<!-- source: internal/plugins/ddos/local/register.go -- startMaxDurationWorker -->
<!-- source: internal/plugins/ddos/local/responder.go -- enforceMaxDuration, capReached, onCleared -->

The first version of this guard checked the generation under `d.mu`, released it,
then emitted. That is a TOCTOU hole, and adversarial review found it, not a test.

## Classification

<!-- source: internal/plugins/ddos/detect/characterize.go -- classifyFlows, filterByWindow, sourceEntropy -->
<!-- source: internal/plugins/flowexport/recent.go -- bounded recent-flow ring, snapshot -->

The classifier reads a bounded recent-flow ring that flowexport keeps, over the
`show flow recent | limit dst <prefix>` RPC, without the filter when no victim is
known.

- **The RPC filters by destination prefix, not by interface.** `ConntrackFlow`
  carries no ingress interface, because conntrack is host-global. The victim
  destination is what the characterizer needs anyway.
- **SYN flood is detected from the conntrack TCP STATE, not from header flags.**
  `ConntrackFlow` has no TCP flags. The netlink library exposes
  `ProtoInfoTCP.State`, and a SYN flood is a dominance of the half-open states
  SYN_SENT, SYN_RECV and SYN_SENT2. The `TCPState` field is carried through
  reader, `FlowEntry`, delta and `ConntrackFlow`, and the classifier sets
  `VectorTuple.TCPFlags = SYN` for the responders.
- **A fragment flood classifies as generic.** Conntrack runs after IP defrag, so
  it never sees a fragment, and the sampling path retains nothing on-box. The
  `FamilyFragFlood` enum stays for a future sampling-based classifier.
- **`filterByWindow` keeps a flow with no timestamp** (`LastMs == 0`). Absence of
  a timestamp is not evidence of staleness, and a window filter using
  `time.Now()` would otherwise drop every synthetic flow.
- **`classifyFlows` counts each flow at least once.** A SYN flood's half-open
  conntrack entries often report zero cumulative packets, and a raw packet-share
  ranking hides them.

Families and their vectors: reflection (protocol plus source port), syn-flood
(protocol plus SYN), icmp-flood (protocol), udp-flood (protocol plus destination
port), generic (best effort).

## The responder split

<!-- source: internal/plugins/ddos/local/responder.go -- applyMitigation, MitigationTable, onDetected, onCharacterized -->
<!-- source: internal/plugins/ddos/local/match.go -- buildDropTerm -->
<!-- source: internal/component/firewall/model.go -- MatchTCPFlags -->
<!-- source: internal/plugins/ddos/flowspec/responder.go -- onDetected, onCharacterized -->

`ddos-local` narrows in place. `applyMitigation(target)` is shared by
`onDetected`, which installs the coarse drop, and `onCharacterized`, which
re-registers the same nft table narrowed and with TCP flags.

`ddos-flowspec` announces on `AttackCharacterized`, not on `AttackDetected`.
Announcing upstream blinds the box behind the filter, so the rule has to be right
the first time. `onDetected` only engages the RTBH `blackhole-fallback`, and only
on `critical` severity with the policy leaf set.

A responder acts only on the events that reach it, so one in enforce beside a
detector that is off never acts. Each responder reports that itself:
`ddos-local-detector` (`doctor-ddos-local-no-detector`), and the FlowSpec check
below (`doctor-ddos-flowspec-no-detector`). The fix turns the detector on together
with the sources the responder needs, so that one paste does not lead to the next
finding. Where the build or the data plane lets the responder do nothing even
then, the fix removes it. The events stay inside one daemon, but any plugin of
that daemon can publish them. The message says that the warning does not apply
then.
<!-- source: internal/plugins/ddos/local/doctor.go -- checkDetector, detectorRemedy -->
<!-- source: internal/plugins/ddos/flowspec/doctor_flow_data.go -- detectorOffFinding, detectorOffRemedy -->
<!-- source: internal/core/ddosevent/flowsource.go -- DetectorOffCause -->
<!-- test: internal/plugins/ddos/local/doctor_test.go TestDetectorCheckOffersWhatTheBuildHas -->
<!-- test: internal/plugins/ddos/flowspec/doctor_flow_data_build_test.go TestDetectorOffFixEndsEveryFinding -->

The two responders need different sources of flow data, and each side
reports its own gap in `ze doctor`. The detector's `ddos-detect-flow-source`
check is satisfied by `traffic usage` with `track-ip`, which names a victim for
the local drop, or by `flow-export conntrack`. `traffic usage` counts only when a
listed interface that is not disabled has an effective `track-ip` of true: its
own value, or the global one. That rule belongs to the traffic-usage plugin, and
`ddosevent.TrafficUsageNamesVictim` restates it once for both checks, because a
plugin does not import another. The FlowSpec responder's
`ddos-flowspec-flow-data` check accepts `flow-export conntrack` only, because the
characterized event is built from flow records and `traffic usage` holds none.
Both checks read the `enabled` leaves: a container that is present and not
enabled feeds nothing.

The FlowSpec check words its message from `response-level` and
`blackhole-fallback`. In `alert` nothing is ever announced, so the response level
is the reason it gives. In `enforce` the fallback rule is promised only when
`traffic usage` names a victim: the fallback acts on `AttackDetected`, whose
target comes from `traffic usage` alone, and `announce` refuses a rule with no
victim. A responder that conntrack feeds and whose fallback has no victim is
reported under a code of its own, `doctor-ddos-flowspec-fallback-no-victim`,
because its other rules are announced.

With `characterize-enable` false the detector reads no flow record, so conntrack
names no victim. The detector's check then accepts `traffic usage` alone, because
`ddos-local` refuses a drop with no victim. The message names `ddos local` only
when it is configured, and says what its `response-level` does: enforce refuses
every drop, and alert, the default, only logs the attack.

A fix holds only commands the operator can paste as they are.
`ddosevent.TrafficUsageVictimFix` answers commands for the first listed
interface that is not disabled, and none when there is no such interface. No
command is complete without one: traffic-usage refuses `enabled true` with no
interface, and a global `track-ip true` counts nothing. The fix is then the
conntrack source, and the message asks for the interface. Where conntrack cannot
help, the fix is `ze show interface`: a starved fallback whose other rules are
fed, or a build without `flow-export`.

A fix also names only commands the build has. Both checks ask the plugin
registry. With one source missing they offer the other one's commands. The rules
`ddos-flowspec` builds from flow data have one source, so without `flow-export`
the message names its tag through `registry.BuiltWithoutAll`, unless `traffic
usage` can still feed a starved fallback. A build with neither source refuses
`ddos detect enabled true` (`ConfigNeeds`), and doctor stops at that refusal, so
neither flow source check has a case for it. The no-detector checks do: they run
while the detector is off.
<!-- source: internal/plugins/ddos/detect/doctor.go -- flowSourceRemedy -->
<!-- source: internal/plugins/ddos/flowspec/doctor_flow_data.go -- fallbackRemedy, remedyWithoutFlowExport -->
<!-- source: internal/core/ddosevent/flowsource.go -- TrafficUsageVictimFix -->
<!-- source: internal/plugins/trafficusage/config.go -- Validate -->
<!-- test: internal/plugins/ddos/detect/doctor_build_test.go TestCheckFlowSourceOffersWhatTheBuildHas -->
<!-- test: internal/plugins/ddos/flowspec/doctor_flow_data_build_test.go TestFlowDataCheckOffersWhatTheBuildHas -->

On VPP neither source sees the forwarded traffic, and conntrack is refused at
commit. Both checks ask `config.PrimaryDataPlaneIs` first. They say that Ze has
no source of flow records there, and their fix turns the detector off or removes
the responder. The detector's message adds that detection and its events continue,
and that the command is for an operator who needs a response. It warns also when
`traffic usage` names a victim, because the configuration does not say which
interfaces the kernel sees.
<!-- source: internal/component/config/primary_dataplane.go -- PrimaryDataPlaneIs -->
<!-- source: internal/plugins/ddos/detect/doctor.go -- checkFlowSource -->
<!-- source: internal/core/ddosevent/flowsource.go -- TrafficUsageNamesVictim -->
<!-- source: internal/plugins/ddos/flowspec/doctor_flow_data.go -- flowDataCheck, checkFlowData, flowDataMessage -->
<!-- test: internal/plugins/trafficusage/ddos_victim_rule_test.go TestDDoSVictimRuleMatchesParsedConfig -->

Severity is derived, not stored: `ddosevent.GradeSeverity(peak, threshold)` grades
1x, 2x and 5x to medium, high and critical from a ratio the detector already
holds.

## Traps

<!-- source: internal/plugins/ddos/detect/doctor.go -- doctor-ddos-detect-no-flow-source -->

- `sync.WaitGroup.Go` can race `Wait` at shutdown. trafficstat invokes its
  subscribers OUTSIDE its mutex, so a rate tick can reach `onAttackStart` after
  `UnsubscribeRates` returns. An Add during a `Wait` panics with "WaitGroup
  reused". A `stopped` flag under `d.mu` fences `onAttackStart`, and the
  unsubscribe happens before `Stop`, not after.
- The recent-flow ring is allocated only when conntrack export is enabled,
  because nothing else feeds it. `NewExporter` gates on `cfg.Conntrack.Enabled`,
  and a nil or zero-size ring is inert, so `RecentFlows` returns empty off Linux.
- A doctor check needs a non-empty `Dependencies` or registration fails at init
  with "invalid doctor check: missing dependencies". A config-reading check uses
  `Dependencies: []string{"config-loaded"}`.
