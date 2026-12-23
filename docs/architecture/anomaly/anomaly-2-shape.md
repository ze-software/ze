# Anomaly Response: Shadow-First Responder

The response tier of the behavioral security chain. It subscribes to the
`anomaly-detect` events described in [anomaly-detect](anomaly-1-detect.md) and
installs a per-source firewall action for an anomalous SOURCE, shadow first.

It mirrors `ddos/local`'s install path and adds the four safety capabilities
`ddos/local` does not have: per-entity arm, timed auto-revert, a blast-radius cap,
and a kill switch. It is a separate security domain: no `ddosevent`, and a
distinct firewall owner key.

## One mutex, whole-set replace

<!-- source: internal/plugins/anomaly/shape/responder.go -- responder state, registerTables -->
<!-- source: internal/plugins/anomaly/shape/match.go -- buildTables -->

All state (the armed map, the armed count, the killed flag, the timers) sits under
one mutex, and `firewall.ApplyTables` runs inside the lock. The event rate is low, so
the lock hold time is not on any hot path.

Every change publishes the owner `anomaly-shape` from the FULL armed map:
`applyTables(owner, buildTables(...))`. Add and remove are a whole-set replace,
never a partial diff. IPv4 and IPv6 entities go into two tables, because nftables
cannot mix families in one table.

## Auto-revert uses a responder-level generation

<!-- source: internal/plugins/anomaly/shape/responder.go -- rearm, autoRevertFire, gen -->

`rearm` bumps a responder-wide `gen` counter and binds the timer to it.
`autoRevertFire(entity, gen)` acts only when `armed[entity].gen == gen`, so a
timer superseded by a re-arm, a clear, the kill switch or `Stop` is a no-op.

The generation MUST be responder-level and not per-record. A per-record counter
resets to 1 when a cleared entity re-arms, so a stale timer from the first arming
matches the new record's generation 1 and withdraws a fresh mitigation.

Auto-revert fires whatever the detector says. It is not conditional on a `Cleared`
event. That is the safety ceiling of the whole responder.

## Injectable clock and firewall

<!-- source: internal/plugins/anomaly/shape/responder.go -- afterFunc, registerTables, applyAll -->

`afterFunc func(time.Duration, func()) stopper` is `time.AfterFunc` in production
and a recording fake in tests, which fires timers on demand. `applyTables`,
`registerTables` and `applyAll` are package variables, the same seam `ddos/local` uses. The whole state
machine is therefore unit-testable with no sleep and no kernel.

## The kill switch is the only path

<!-- source: internal/plugins/anomaly/shape/responder.go -- killSwitch -->
<!-- source: internal/plugins/anomaly/shape/register.go -- activate -->

The first version set `killed = cfg.KillSwitch` in `newResponder` and relied on
`activate()` calling `Stop()` to revert. That left `killSwitch()` and its metric
unwired in production: the feature worked through a side path and the named method
was dead.

`newResponder` now starts not-killed, and `activate()` calls `resp.killSwitch()`
when `cfg.KillSwitch` is set, so the method and
`ze_anomaly_shape_killswitch_total` are exercised on the production path.

This is a class of bug worth naming: a feature that works through a side path
leaves the named method and its metric dead. Wire the method as the single path.

## Reconfigure reverts everything

<!-- source: internal/plugins/anomaly/shape/register.go -- activate -->

`activate()` calls the OLD responder's `Stop()` before it builds the new one, so a
config change withdraws every armed action. The new one adopts the removals that the
kernel did not confirm.

## Surface

<!-- source: internal/plugins/anomaly/shape/match.go -- buildActions, buildSourceTerm -->
<!-- source: internal/plugins/anomaly/shape/show.go -- show anomaly shape -->
<!-- source: internal/plugins/anomaly/shape/metrics.go -- shape metric set -->
<!-- source: internal/plugins/anomaly/shape/doctor.go -- anomaly-shape-firewall -->

`anomaly-shape { mode armed }` arms the plugin. Each incident source gets its own
per-source term (`firewall.MatchSourceAddress`) and a TTL. Under the default
`limit` action, the term applies `firewall.Limit` with `Over: true`, then
`firewall.Counter`, then `firewall.Drop`. Packets within the rate and burst fall
through to the chain's accept policy. Excess packets increment the term counter
and drop. Under the `drop` fallback, the term applies `firewall.Counter` then
`firewall.Drop`.

`show anomaly shape` reports the mode and the armed sources. Metrics are
`ze_anomaly_shape_armed`, `ze_anomaly_shape_reverted_total`,
`ze_anomaly_shape_arm_refused_total` and `ze_anomaly_shape_killswitch_total`. The
doctor check `anomaly-shape-firewall` warns when the plugin is armed and no
firewall backend is loaded. The check `anomaly-shape-detector` warns, as
`doctor-anomaly-shape-no-detector`, when the plugin is armed and `anomaly detect
enabled` is not true, because the detector is what reports anomalies to it. Its
fix turns the detector on with the flow records it reads. On VPP, or in a build
without `flow-export`, nothing can feed the detector, so the fix is shadow mode.
<!-- source: internal/plugins/anomaly/shape/doctor.go -- checkDetector, detectorRemedy -->
<!-- test: internal/plugins/anomaly/shape/doctor_test.go TestCheckDetectorOffersWhatTheBuildHas -->

## A change the firewall did not take

<!-- source: internal/plugins/anomaly/shape/rules.go -- settle, confirm, keepWaiting, refuse, repair, retryFire, retryRefused, release, adopt -->
<!-- source: internal/plugins/anomaly/shape/doctor_rules.go -- answerRulesCheck -->
<!-- test: internal/plugins/anomaly/shape/rules_test.go TestRefusedSourceLeavesTheOthersArmed, TestRefusedSourceIsRetried, TestSourceThatStaysRefusedHoldsNoOtherBack, TestRetryOfARefusedSourceKeepsTheCap, TestSilentRefusedSourceIsGivenUp, TestWithdrawalOfEverythingEndsTheRetries, TestFailedWithdrawalWithoutASourceIsRetried, TestClearEndsTheFindingOfARefusedSource, TestUnconfirmedRuleIsOwned, TestUnconfirmedRuleThatIsRefusedLater, TestFailedRemovalIsRetried, TestLostRulesAreAppliedAgain, TestDeletedConfigurationKeepsTheOwedRemoval -->

`settle` publishes the rule of every record that is not leaving, and changes the
records only from the answer. The registry then holds exactly those rules, except
while a filter restore decides them.

| The firewall answers | What the responder does |
|----------------------|-------------------------|
| Applied | The rules that stay count as armed, and the leaving records are deleted. `ze_anomaly_shape_reverted_total` counts a TTL or a clear here |
| It refuses the rule of a new source | The new record is deleted, with no TTL, and the source waits under `refused`. The other sources stay armed |
| It refuses a set that brings no new source | The source of a rule the kernel never confirmed waits under `refused`, and the removal of its rule is owed. The other rules stay |
| The kernel does not confirm a new rule, or a filter restore is in progress | The record stays, with its TTL, and is tried again |
| A removal is refused or not confirmed | The record stays as leaving, and the removal is tried again |
| `sdk.ErrRunningConfigLost` | The responder calls `ApplyAll`, and no rule counts as armed until the retry confirms it |

One timer makes the retries, 10 seconds apart, while a record is not settled or a
source is refused. It also repeats a withdrawal that failed while the responder had no
record. Every record counts against the blast-radius cap, because the kernel can hold
the rule of each one. A leaving source that is detected again is armed again.

The refused sources wait in a queue, because the detector reports a detection once. They
are not armed, and they take no place under the cap. The timer tries them when every
record is settled, so that a refusal is about one source. Each change brings one source.
The first source that the kernel does not take ends the round. If the firewall refused
it, it goes to the back of the queue. While the cap is full, the queue waits.

The retries of a refused source end when:

- its incident clears
- the kill switch is engaged, or `Stop` runs
- no signal about it came for `auto-revert-ttl`, because the detector drops a silent
  source without a clear

The kill switch forces shadow whatever the answer is. `Stop` hands its leaving
records to the next responder. When `anomaly shape` is deleted there is no next one,
so the stopped responder stays until its removals are confirmed. When the plugin
ends, the next reconcile of any firewall owner completes them.

`show anomaly shape` answers `unconfirmed`, `withdrawing`, `refused` and `error`
beside `armed`. The runtime doctor check `anomaly-shape-rules` reports the same as
`doctor-anomaly-shape-rules-not-applied`.

The finding ends when no refused source is left and the kernel confirmed the last change.
