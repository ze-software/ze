# Healthcheck Plugin

The healthcheck plugin monitors service availability with a shell command and
controls BGP route announcement through watchdog groups. It has feature parity
with ExaBGP's `healthcheck.py`, and it diverges from it in four places on
purpose.

<!-- source: internal/component/bgp/plugins/healthcheck/healthcheck.go -- plugin entry point -->
<!-- source: internal/component/bgp/plugins/healthcheck/fsm.go -- states and transitions -->
<!-- source: internal/component/bgp/plugins/healthcheck/probe.go -- probe execution -->
<!-- source: internal/component/bgp/plugins/healthcheck/hooks.go -- hook execution -->
<!-- source: internal/component/bgp/plugins/healthcheck/ip.go -- IP management through iface -->
<!-- source: internal/component/bgp/plugins/healthcheck/config.go -- config parsing and the disable leaf -->

## The decisions

**One watchdog group with a MED override per health state.** Multiple route
definitions per probe were rejected. Route attributes live in BGP config and
only the MED varies per state. The `med` argument of `request bgp watchdog
announce` is reusable by any plugin that needs per-dispatch MED control.

**Per-state community and AS_PATH variation was dropped.** ExaBGP's per-state
AS_PATH carries a defect: it reads `options.as_path` instead of the resolved
variable. An operator who needs per-state communities defines separate watchdog
groups.

**Labels were dropped from ip-setup.** Ze uses netlink sockets and tracks its addresses
internally. It does not shell out to `ip`.

**Disable is a config reload, not a polled file.** `ze config set ... disable
true` fits the config-driven model. ExaBGP polls a file.

**A reload or a `reset` stops a probe without waiting for its exit.** The probe
set is one config transaction: verify parses and validates the candidate, apply
makes it the running set, and rollback reinstalls the previous set. An
unchanged probe keeps running. A removed or changed probe is canceled, and its
exit withdraws the route through `request bgp watchdog withdraw` and removes its
addresses on its own. Apply does not wait for that, because bgp-watchdog is
another participant of the same transaction and the round trip can take 5 s.
`clear bgp healthcheck <name>` works the same way, so its reply can return
before the old probe's withdraw has run: a caller that reads the route straight
after the reply can still see it announced.

The probe that replaces a canceled one, by name or by watchdog group, waits for
that probe's exit before it adds an address or dispatches, so a late withdraw
never lands after its announce. The wait is a sum: one predecessor can take its
in-flight check (`timeout`), its in-flight hooks (30 s each) and the 5 s exit
dispatch, and a chain of reloads adds one such term for each generation. A
probe canceled while it waits does nothing. A rollback restarts the previous
probes with a fresh FSM, so rise and fall progress is not restored.
<!-- source: internal/component/bgp/plugins/healthcheck/healthcheck.go -- applyConfig, retire, startProbe, runProbe, handleReset -->
<!-- source: internal/component/bgp/plugins/healthcheck/config_tx.go -- newHealthcheckConfigTx -->

**The group is the last word of every command a probe sends, after its keyword.**
bgp-watchdog binds words by keyword, so a group named `peer`, `name` or
`if-exists` typed bare would be read as that keyword. A probe sends
`announce med <N> name <group>` and `withdraw name <group>`.

**Only the exit withdraw says `if-exists`.** One reload can remove a probe and
its pool, and bgp-healthcheck and bgp-watchdog apply it in either order. When the
pool goes first, the reload withdraws the routes, and the probe's
`withdraw if-exists name <group>` finds nothing and succeeds. When the probe goes
first, or the reload keeps the pool, the probe's withdraw moves the routes. In
every other state a missing pool is a fault, and bgp-watchdog refuses the command.
<!-- source: internal/component/bgp/plugins/healthcheck/healthcheck.go -- dispatchStateAction, announceArgs, handleExit -->
<!-- test: internal/component/bgp/plugins/healthcheck/watchdog_dispatch_test.go TestGroupNamedLikeAKeywordReachesTheWatchdog -->
<!-- test: internal/component/bgp/plugins/watchdog/pool_request_test.go TestHealthcheckExitWithdrawAroundAReload -->

**With `interval 0` the probe goes dormant once its state is decided.** It checks
every `fast-interval` while it is RISING or FALLING, sends its command when it
reaches UP or DOWN, then enters END. ExaBGP's zero interval does the same: it
exits after the first announcement. RISING and FALLING send nothing, so a probe
that went dormant there would never move its route.
<!-- source: internal/component/bgp/plugins/healthcheck/healthcheck.go -- runProbe -->
<!-- test: internal/component/bgp/plugins/healthcheck/watchdog_dispatch_test.go TestRefusedCommandIsSentAgainUntilCarriedOut -->

**A dormant probe shows END and is judged by the state it decided.** END says that
the checks are over, not how the service is. The probe keeps the state it left
for END, and `| status`, `| summary` and the runtime doctor check count that one.
Otherwise a service that failed its only checks would read as healthy. A
`clear bgp healthcheck` or a reload that changes the probe starts a new one, which
has decided nothing yet.
<!-- source: internal/component/bgp/plugins/healthcheck/healthcheck.go -- enterEnd, decidedState, handleShowWithPipes -->
<!-- source: internal/component/bgp/plugins/healthcheck/doctor.go -- probeDownFinding -->
<!-- test: internal/component/bgp/plugins/healthcheck/interval_zero_test.go TestDormantProbeKeepsTheStateItDecided -->

**A refused watchdog command is sent again until it succeeds.** A pool that a
later reload adds therefore gets the probe's state with no state change. A probe
in UP or DOWN sends the command after its next check, with `debounce` too. A
disabled probe sends it every `interval`. A probe with `interval 0`, disabled or
not, sends it every `fast-interval`, without running its check again, and enters
END once it succeeds. There is no attempt limit, because the pool can arrive at any time.
Stopping the probe ends the resend.
<!-- source: internal/component/bgp/plugins/healthcheck/healthcheck.go -- runProbe, resendRefusedCommand -->
<!-- test: internal/component/bgp/plugins/healthcheck/watchdog_dispatch_test.go TestRefusedCommandIsSentAgainUntilCarriedOut -->
<!-- test: internal/component/bgp/plugins/healthcheck/watchdog_dispatch_test.go TestStoppedProbeEndsItsResend -->

**The plugin reports a refused command once per state change.** The first refusal
in a state is logged and raised as `doctor-bgp-healthcheck-watchdog-failed`, and
the runtime check `bgp-healthcheck-runtime` reports the last one under the same
code until a command succeeds. The plugin logs nothing for the repeats. The
engine does: it logs one `dispatch-command-args failed` error for each refusal,
the repeats included, and raises `doctor-plugin-request-refused` at most once a
minute. That limit is per plugin, so a lasting refusal can hide another refused
request of bgp-healthcheck.
<!-- source: internal/component/bgp/plugins/healthcheck/doctor.go -- reportWatchdogDispatchFailed, runtimeDoctorCheck -->
<!-- source: internal/component/bgp/plugins/healthcheck/healthcheck.go -- enterState, recordWatchdogFailure, clearWatchdogFailure -->
<!-- source: internal/component/plugin/server/dispatch.go -- dispatchCommandArgsResponseInInstance -->
<!-- test: internal/component/bgp/plugins/healthcheck/watchdog_dispatch_test.go TestWatchdogFailureReportedOncePerStateChange -->

**Metric mode is the default**, matching ExaBGP. Withdraw-on-down is opt-in.

**`show bgp healthcheck` answers a `{"probes": [...]}` envelope and declares
the `tab` shape with a 10-column order.** Narrow to one probe with
`show bgp healthcheck | limit name <name>`, or view `| status` or `| summary`.
The handler walks probe names in ascending order rather than in map order.
`| first` and `| last` therefore select the same probe on every call.
<!-- source: internal/component/bgp/plugins/healthcheck/healthcheck.go -- handleShowWithPipes, commandDecls, pipeDecls -->

External plugins cannot use ip-setup. The configure and config-verify callbacks
reject it.

## Constraints

**MED override bypasses watchdog dedup.** The pool tracks announced and
withdrawn state, not command content. Without the bypass, a MED change on an
already-announced route is dropped in silence.

**Config change detection compares `ProbeConfig` with `reflect.DeepEqual`.**
Reordering a leaf-list therefore triggers a reconfigure. Config reordering is
rare, so this is accepted.

**Shell execution uses the `cmd.Cancel` process-group kill pattern** for both
probe and hook timeouts. Any future shell execution in a plugin uses the same
pattern, or it leaks children on timeout.

The YANG schema was written with every leaf of every phase present from the
start. This front-loaded the work and removed cross-phase schema migrations.
