# DDoS Detection and Auto-Mitigation: Architecture

Ze had mitigation levers (FlowSpec origination, firewall) and no automatic
decision of when to pull them. This subsystem ports the Flowtriq ftagent decision
logic onto ze primitives: a two-stage detector, a local nftables responder, a
FlowSpec/RTBH upstream responder with a leak probe, and an incident store.

Related pages: [characterization and the responder split](cp-survival-5-detect-5-characterization.md),
[bandwidth trigger, baseline persistence and confidence](ddos-detect-enhancements.md).

## Packages

<!-- source: internal/core/ddosevent/event.go -- AttackDetected, AttackCharacterized, AttackFamily, VectorTuple -->

| Package | Role |
|---------|------|
| `internal/core/ddosevent` | the shared event contract, a core leaf, and the delivery a responder uses to hear it from any process (`DetectorReceives`, `Deliver`, `LocalBus`) |
| `internal/plugins/ddos/detect` | the two-stage detector |
| `internal/plugins/ddos/local` | the on-host nftables responder |
| `internal/plugins/ddos/flowspec` | the FlowSpec and RTBH upstream responder |
| `internal/plugins/ddos/observe` | the incident store |
| `internal/plugins/ddos/flowtriq` | the Flowtriq report client |

The event contract sits in a core leaf so a responder imports the leaf and never
the detector. The plugin packages are independent and individually removable.

A responder never subscribes on the daemon's EventBus, a Go value a forked
plugin is never handed. It declares the four events as receptions
(`DetectorReceives`, on its registration and its Stage 1 declaration), the
daemon delivers them over the plugin protocol in the daemon and when forked
alike, and its `OnEvent` re-emits each one on its own `LocalBus` (`Deliver`),
where its handlers subscribe. `ddos-flowspec` and `ddos-flowtriq` both do.
<!-- source: internal/core/ddosevent/delivery.go -- LocalBus, DetectorReceives, Deliver -->

## Decisions

### EventBus broadcast, not DirectBridge

Detection is a broadcast to every interested responder, not a directed call to
one. The detector emits on the EventBus (1:N). DirectBridge is request and
response (1:1) and would make the detector name its consumers.

### Two stages, not continuous per-IP monitoring

Stage 1 is a cheap rate trigger. Each evaluation takes the highest packet rate and
the highest bandwidth of any interface, and compares each with one baseline for the
whole router. No interface has a baseline of its own, so the busiest one sets the
threshold for all. Stage 2 is pattern analysis, and it runs only after stage 1
triggers. Steady-state cost is therefore near zero. Continuous per-IP monitoring
pays the analysis cost on every tick, whether or not anything is happening.
<!-- source: internal/plugins/ddos/detect/detector.go -- tickRates, applyTick -->

### The threshold is computed BEFORE the sample joins the baseline

<!-- source: internal/plugins/ddos/detect/baseline.go -- Add, Threshold -->
<!-- source: internal/plugins/ddos/detect/detector.go -- onRates trigger order -->

ftagent adds the sample first. That order poisons the baseline on the exact tick
that should trigger: the spike raises p99 and the comparison then finds nothing
above it. Ze checks the threshold first, and `baseline.Add` excludes samples taken
while a rate is above its threshold or the detector is in an attack.

The exclusion admits one sample per `slowAdaptSamples` consecutive above-threshold
samples, and any sample below the threshold restarts that run. Without a way back
the guard latches on a permanent rise in offered load, which is not an attack and
never ends. The damping factor is the whole separation between the two cases, so
`baseline.go` states the timescale it implies.

This was implemented in the wrong order once, and the symptom was a detector that
never triggered.

### The leak probe clears a FlowSpec mitigation

<!-- source: internal/plugins/ddos/flowspec/probe.go -- leak probe -->

Ze has no inbound flow collector, and an upstream drop blinds every local sensor.
A passive clear therefore has no signal to read. The decision is that the responder
instead lets a bounded trickle through and measures it. That trickle is the only
honest evidence that the attack has stopped.

**The code does not carry this out yet.** Four parts are missing or differ:

| The decision needs | The code today |
|--------------------|----------------|
| The probe narrows the rule to `probe-rate` | `probeTick` does nothing on `probeActionProbe`, and on `probeActionReTighten` it writes a log line. Nothing is announced again |
| The probe advances while the upstream drops the attack | Only `AttackOngoing` drives it, and the detector emits that event only on an evaluation above its threshold. When the drop works, the events stop and the probe stops with them |
| The probe measures the trickle | It reads the receive rate of the busiest interface, all traffic included |
| `probe-rate` is in bits per second, as its YANG says | It is compared with `AttackOngoing.CurrentBps`, which is in bytes per second |

`onCleared` ignores the detector's clear, so `max-mitigation-duration` is what ends
a rule in the normal case, and with `0` that rule has no time limit. The probe can
withdraw a rule only while the detector still sees the attack, which is the opposite
of its purpose.
<!-- source: internal/plugins/ddos/flowspec/responder.go -- probeTick, onOngoing, onCleared, enforceMaxDuration -->
<!-- source: internal/plugins/ddos/detect/detector.go -- applyTick -->
<!-- source: internal/component/iface/rate.go -- rateDelta -->

### The backend seams are replaceable

<!-- source: internal/plugins/ddos/local/responder.go -- registerTables -->
<!-- source: internal/plugins/ddos/local/drop.go -- applyTables, reconcileAll, firewallBackend -->
<!-- source: internal/plugins/ddos/flowspec/responder.go -- routeDispatcher, newResponder -->

`firewall.ApplyTables()` returns an error when no backend is loaded, which is the
state of a plain unit test, so the responder does not call it directly. The local
responder holds the firewall seam as package-level function variables
(`applyTables`, `reconcileAll`, `firewallBackend`, `registerTables`),
matching the existing `getActiveConnector` pattern. The flowspec responder takes a `routeDispatcher` at
construction, so a test drives announce and withdraw with no BGP session.

### A drop the firewall did not take

<!-- source: internal/plugins/ddos/local/drop.go -- publishDrop, withdrawDrop, startClock, installDrop, dropWasRefused, removePrevious, removeMitigation, retryWaiting -->
<!-- source: internal/plugins/ddos/local/responder.go -- stopForwardDrop, capReached -->
<!-- source: internal/plugins/ddos/local/doctor_drop.go -- answerDropCheck -->
<!-- test: internal/plugins/ddos/local/drop_test.go TestRefusedNarrowingKeepsTheDrop, TestRefusedFirstDropIsRetried, TestUnconfirmedDropIsOwned, TestFailedRemovalIsRetried, TestRefusedDropAfterAFailedRemovalIsRetried, TestUnrepairedLossConfirmsNothing, TestDropWithoutABackendWaits, TestRefusedRetryAfterALossKeepsTheWiderDrop, TestRefusedDropForAnotherAttackIsRetried, TestLossAtAnotherVictimForgetsTheEarlierDrop, TestCapOfARefusedDropCountsFromItsInstall, TestCapOfAnUnconfirmedDropCountsFromTheAttempt, TestDropForAnotherVictimStartsItsOwnCap, TestForwardDropEndsWhileAnIngressDropWaits, TestRemovalAfterTheBackendClosedReachesTheKernel, TestRetriedRemovalOnANewBackendReachesTheKernel, TestDropWaitsWhenAnotherOwnerLoadsTheBackend, TestRefusedRetryOfAnUnconfirmedNarrowingRegistersTheWideDrop -->

The local responder changes its rule with one `firewall.ApplyTables` call. `active`
and `target` describe the drop the kernel confirmed last, and a change it did not
confirm is kept beside them. `fallback` says whether a refused change goes back to
`target`: not once its removal was asked for, and still after the kernel lost it. A drop
for another victim or on another hook has no fallback, because the one before it belongs
to an earlier attack.

| The firewall answers | What the responder does |
|----------------------|-------------------------|
| It refuses a new rule for the victim and the hook of the active drop | The previous drop stays, in the kernel and in the registry |
| It refuses a new rule for another victim or another hook | The previous drop is withdrawn, and the worker tries the new rule again |
| It refuses the first rule | Nothing stays registered, and the worker tries the rule again. The detector reports an attack once, so no later event would |
| It refuses a new rule while the removal of an old one waits | Nothing stays registered, and the worker tries the new rule again. The old one is never registered again |
| The kernel does not confirm a new rule, or no backend is loaded | The rule stays registered and the responder owns it, so a clear withdraws it. The worker tries again |
| It refuses the retry of a rule that replaces a drop which is still wanted | The previous drop is registered again, and the worker applies it |
| The kernel does not confirm a removal, or refuses it | Nothing stays registered, `active` stays true, and the worker tries again |
| The kernel lost its rules (`sdk.ErrRunningConfigLost`) | One `firewall.Reconcile` follows. When the kernel takes it, a new rule counts as refused and a removal as done. When it fails or is queued behind a filter restore, nothing is confirmed: `active` is false after a new rule, and the worker tries the change again |

After a timeout the event handler does not apply again, because a second apply waits out
one more deadline. It applies again after a loss, and to withdraw the previous drop after
a refusal. The worker that checks the cap makes the retries, 10 seconds apart. A config
apply hands a waiting change to the new responder. `show ddos local` answers it under
`waiting` and `waiting-target`, with the reason under `error`, and the doctor reports
`doctor-ddos-local-drop-not-applied`.

The `max-mitigation-duration` of a drop counts from the moment the kernel confirms the
rule. If the answer is unclear, it counts from the attempt, because the kernel can hold
the rule already. A refused rule has no age, so the cap does not end its retries. A
narrower rule for the same victim and hook keeps the clock of the first one.

A backend deletes a `ze_` table only when it applied that table itself. The responder
therefore remembers which backend took its drop (`heldBy`). When none is loaded at a
withdrawal, or another one is, the responder first claims the table name and then
withdraws it, as the sweep at start does.

`forward-mitigation false` removes a drop on the FORWARD hook. When an INPUT drop waits
to replace that one, the responder tries the INPUT drop at once. It takes the place of
the FORWARD drop, and if the firewall refuses it, the FORWARD drop is withdrawn.

When the plugin stops, its worker is gone. A removal that fails then is completed by
the next successful reconcile of any firewall owner, if the backend that took the drop
is still loaded. Otherwise the drop stays until ddos-local starts again.

### A blind detector is a runtime doctor check over the rate feed

The detector's input is the per-interface receive rate (`trafficstat`
`SubscribeRates`; `trafficstat.EnsureGlobal` creates the service on first use,
so there is no second feed). `traffic-usage` and `flow-export` only characterize an attack
after detection, so the config-time `ddos-detect-flow-source` check cannot see
a dead rate feed. A feed with no traffic leaves `(*baseline).Ready` true, since
it counts samples and not their values, and the threshold at the floor, so the
detector looks armed and can never fire.

`blind.go` watches the feed under `d.mu`: the time of the last sample, the
length of the current all-zero run and the interface count of the last sample.
The window is `baseline-window` times `check-interval` feed samples, the moment
the baseline holds only zeros, so an idle box warns no earlier than its
baseline is blind. The check is declared in the SDK registration
(`ddos-detect-rate-feed`, code `doctor-ddos-detect-blind`) and answered by the
plugin's `OnDoctorCheck` callback, as OSPF's `ospf-state` is, because only the
running plugin holds the detector: a check in the daemon's registry runs in the
daemon process and sees no detector when the plugin runs external. An external
plugin's own trafficstat service ticks over an empty interface list, so its
samples would read as "no interface": `arm` records `p.IsInternal()`, and an
external detector reports that it runs external, from the moment it is armed,
with the config block to remove. The finding is a warning, the log marks each edge once, and nothing latches: the first
sample with traffic clears it.
<!-- source: internal/plugins/ddos/detect/blind.go -- feedWatch, observeFeed, rateFeedFinding -->
<!-- source: internal/plugins/ddos/detect/doctor.go -- checkRateFeed, rateFeedCheckDecl -->
<!-- source: internal/plugins/ddos/detect/register.go -- runEngine -->

### Flowtriq requires explicit `api-base` and `source-address`

`ddos flowtriq` carries no built-in endpoint URL: `api-base` has no YANG
default, and `source-address` (`uses zt:source-address`) is registered via
`config.RegisterSourceAddress` alongside a closed block and scoped tree
validator on `ddos/flowtriq/api-base`. When `enabled true`, both `api-base`
and `source-address` are required (missing both yields one combined error
naming both `set ddos flowtriq` commands); setting either leaf without the
other is refused even when `enabled false`. `newClient` refuses an empty
`api-base` and binds every outbound HTTPS connection to `source-address` via
`network.RealDialer` without opening a socket on an unstated or unusable
source. At `ze start`, missing `api-base` or `source-address` stays closed so
detection and local mitigation run normally, Flowtriq posts nothing, and
`ze doctor` reports `doctor-service-not-started` with the fix commands.
<!-- source: internal/plugins/ddos/flowtriq/yang/ze-ddos-flowtriq-conf.yang -- container flowtriq -->
<!-- source: internal/plugins/ddos/flowtriq/config.go -- Config, DefaultConfig, Validate, readyForReporting -->
<!-- source: internal/plugins/ddos/flowtriq/validate.go -- validateFlowtriqAPIBaseTree -->
<!-- source: internal/plugins/ddos/flowtriq/register.go -- init, runEngine -->
<!-- source: internal/plugins/ddos/flowtriq/client.go -- ErrEmptyAPIBase, newClient -->
<!-- test: internal/plugins/ddos/flowtriq/no_builtin_server_test.go TestEmptyServerIsRefused, TestFlowtriqValidationAndClosedStart, TestForkedReporterStartsQuietlyWithoutAddress -->

## Traps

- The detector's input is `onRates`, which receives packets and bytes per
  second already computed by the trafficstat service, not cumulative counters.
  A test drives it with the rate it wants each tick to carry.
- The firewall constants are not what a guess produces: `FamilyIP`, not
  `FamilyIPv4`; `ChainFilter`, not `ChainTypeFilter`; `HookInput`, not
  `ChainHookInput`.
- `sdk.ConfigSection.Data` is a JSON string, not a `map[string]any`. `ParseConfig`
  unmarshals from the string and then extracts the config-root key.
