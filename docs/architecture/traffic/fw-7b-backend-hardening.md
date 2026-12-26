# Backend Apply-Path Hardening: Context and the Ops Seam

Two problems in the [VPP traffic backend](fw-7-traffic-vpp.md). Its Apply path
had no unit tests: only pure translation was covered, and the create, update,
undo, reconcile and orphan branches were reachable only through a `.ci` test
against a running VPP. And `Apply` synthesised its own
`context.WithTimeout(context.Background(), 5s)`, so a daemon SIGTERM during a
reload blocked for the full five seconds when VPP was unreachable.

## `Backend.Apply` takes a context

<!-- source: internal/component/traffic/backend.go -- Backend.Apply -->
<!-- source: internal/plugins/traffic/netlink/backend_linux.go -- ctx-aware Apply, documented no-op -->

The context is the FIRST parameter, across the interface and both backends. An
optional setter would leave every context-less call site valid forever.

The kernel backend accepts the context and cannot honor it, because
`vishvananda/netlink` has no context-aware syscall. Its doc block is the template
for an "accept but cannot honor" case. The VPP backend honors cancellation at
`Apply` entry, returns `traffic.ErrBackendNotReady` immediately when VPP is not
connected, and honors the context deadline in every request
([the deadline of the caller](#the-deadline-of-the-caller)).

## The context comes from the plugin's own signal handler

<!-- source: pkg/plugin/sdk/signal.go -- SignalContext -->
<!-- source: internal/component/traffic/register.go -- runCtx synthesis -->

The traffic component's `runEngine` synthesises the context from its own plugin
lifetime with `sdk.SignalContext()`, rather than waiting for a new SDK surface.
Adding a context to `OnConfigApply` would ripple through every plugin and delay
the concrete win.

`sdk.SignalContext()` is now THE way for any plugin to get a context that cancels
on SIGINT and SIGTERM, and it is wired into 41 plugin `runEngine` functions.
Centralising the signal set means a future SIGHUP lands in one place.

It only changes behavior for a subprocess-mode plugin, which now unblocks on
SIGTERM instead of dying under the default Go signal disposition. An
internal-mode plugin already unwinds through the SDK pipe close, and this is a
second safety net for it.

## The `vppOps` seam

<!-- source: internal/plugins/traffic/vpp/ops.go -- vppOps interface -->
<!-- source: internal/plugins/traffic/vpp/ops_linux.go -- govppOps production adapter -->
<!-- source: internal/plugins/traffic/vpp/timeout_linux.go -- newGovppOps, the constructor that binds the reply deadline -->
<!-- source: internal/plugins/traffic/vpp/apply_test.go -- fakeOps -->

`vppOps` is a narrow unexported interface. `govppOps` is the stateless production
adapter over a GoVPP channel. `fakeOps` records calls and scripts failures by
policer name or by an Nth-addDel counter.

Mocking the whole GoVPP `api.Channel` means eight methods spread over Channel,
RequestCtx and MultiRequestCtx. The narrow interface costs a handful of trivial
methods.

`applyWithOps(ops, desired)` is split out of `Apply` so a test injects `fakeOps`
with no connector and no channel lifecycle. `Apply` keeps the context, lock and
connector preamble.

The restart regression also drives `govppOps` through a stateful channel
consumer. Its real generated `PolicerDetails` wire replies have no index,
duplicate adds fail, and deleting a policer does not remove its output binding.
This catches the create-as-upsert mistake that a call-recording fake accepts.
The channel model covers the VPP 26.06 API contract, not live dataplane behavior.
<!-- source: internal/plugins/traffic/vpp/restart_linux_test.go -- restartChannel, TestRestartReconcilesNameOnlyPolicerDump -->

The same stateful consumer retains full policer configuration, output slots,
classify tables, sessions and interface attachments. Failed-rebind and
later-class regressions assert actual rate restoration from indexed readback,
not just unchanged backend trackers. Protocol and DSCP migration regressions
assert removal of the old output attachment and retention of the classified
policer, plus recovery when the required unbind fails. A restore-failure case
requires both apply and recovery errors to survive the backend error boundary.

The channel model answers what VPP v26.06 answers where that differs from what a
caller expects: an ignored bind over a slot in use, a refused mask length on a
table delete, a refused excess rate, one more pass through the output policer for
each bind. A deleted interface loses its output and policer-classify features and
keeps its slots. It also records what VPP would do in silence: a table or policer
deleted while a packet can still reach it. The scenario tests ask it which
policer an arriving frame goes to, so they check the effect and not the calls.
<!-- source: internal/plugins/traffic/vpp/restart_vpp_linux_test.go -- classifyModel, policerFor -->
<!-- source: internal/plugins/traffic/vpp/scenarios_linux_test.go -- mustApply, mustPolice -->

`newGovppOps` is the one place that builds the production adapter, and it
installs the reply deadline on the channel before it returns. That placement is
part of the seam contract, not an implementation detail of one call site. GoVPP
leaves a new channel on `core.DefaultReplyTimeout`, which is 0, and
`receiveReplyInternal` reads a value at or below zero as `maxInt64`.
`Channel.ReceiveReply` takes no context either, so the `ctx` that `Apply`
receives cannot end the wait, and `Apply` holds `b.mu` across the whole call. A
VPP that accepts a request and never answers would therefore stop the backend
accepting any further apply for the life of the process.

The compiler does not keep that one place the only one: `govppOps` is
unexported, so a bare `&govppOps{ch: ch}` stays legal anywhere in the package.
`TestGovppOpsIsBuiltOnlyByItsConstructor` (`ops_construction_test.go`) is what
does. It parses the package's own sources and fails on a `govppOps` built
anywhere but inside the constructor, and fails again on finding none at all, so
it cannot pass by matching nothing. The scan is build-tag blind, so it runs on
every GOOS rather than only where the backend compiles.

The guard is a ratchet against the regression that occurred, not a proof that an
unbounded facade cannot be built. It sees the three forms that name the type
directly: a composite literal, `new(govppOps)`, and a `var` declaration with no
initializer. It does not see one built as part of another value, such as the
elided inner literal in `[]govppOps{{ch: ch}}`, because that needs the type of
an expression and therefore `go/types` rather than a parse. The function's own
comment carries that list.

Binding in the constructor rather than at connect time is what makes the value
deterministic. The channel comes from a pool on the one `Connection` every
plugin shares, and `(*Channel).Reset` drains the buffers while leaving
`replyTimeout` alone, so a pooled channel arrives carrying whatever its previous
owner set. The constructor is the only code that runs once per use of a channel.

The deadline defaults to 10s and clamps to 1s..60s, read from
`ze.traffic.vpp.reply-timeout`. Zero is refused rather than honored, because
zero is GoVPP's spelling of "no deadline". The firewall VPP backend carries the
same shape under `ze.firewall.vpp.reply-timeout`, and `core-design.md` publishes
those numbers under "Firewall reconcile concurrency" for the two FIREWALL
backends. This backend is not in that table: it matches the numbers on purpose,
so an operator meets one pair of bounds across every ze dataplane, and states
them locally rather than importing `firewall.MaxBackendDeadline`. That constant
exists so three firewall things agree, the kernel firewall clamp, the vpp clamp and the last
finite bucket of the apply-latency histogram. Traffic has none of the three, so
the import would buy coupling and no agreement.

The bound is per ROUND TRIP, not per apply, and the difference is what an
operator needs to know. One `Apply` issues a sequence of requests: the interface
dump, the policer dump, then a policer create or confirmed-index update and an
output bind for each class, plus classify operations for interfaces that steer.
Each one gets its own deadline. On failure the undo list issues more. Against a VPP
that accepts every request and answers none, `b.mu` is therefore held for
roughly the request count times the deadline, which is minutes for a
many-interface configuration rather than the 10 seconds the default reads like.
What the deadline buys is termination: the apply ends, reports an error and
releases the lock, instead of never ending at all. The deadline of the caller,
below, is what bounds a whole apply. The apply at the start of Ze has none.

### The deadline of the caller

`Channel.ReceiveReply` takes no context, so `Apply` holds the deadline of its
`ctx` on the channel. `boundByDeadline` gives each request the time that is left
as its reply timeout, when that is less than the bound of one round trip. Past the
deadline it sends nothing and answers `context.DeadlineExceeded`, which counts as
a VPP that did not answer. A `ctx` with no deadline changes nothing, and only the
apply at the start of Ze passes one. A canceled `ctx` still does not end a wait for
a reply.

| The apply | Its bound |
|-----------|-----------|
| empties the backend a commit leaves | 5 seconds (`emptyTimeout`) |
| of a commit, counted from its start | 8 seconds (`programTimeout`) |
| of a rollback or a reapply | 8 seconds (`programTimeout`) |

The plugin asks for an apply budget of 10 seconds. The bound is below it, so that a
commit on a silent VPP fails with the error of VPP, and the engine lock is free
before the rollback needs it. The reapply has it because a commit waits for the
same lock. A new backend that lost its config is emptied in the rollback and not in
the commit, so that rollback takes at most 13 seconds, 5 and then 8.

The kernel backend gets no deadline (`applyWithin`). A netlink call cannot be
interrupted and does not stay silent. With many interfaces, a deadline only made a
commit fail that went well.
<!-- source: internal/component/traffic/leave.go -- programTimeout, applyWithin -->
<!-- source: internal/component/traffic/register.go -- runEngine -->
<!-- test: internal/component/traffic/missing_undo_test.go TestTrafficAppliesAreBoundedBelowTheBudget, TestApplyWithinNamesTheBound -->
<!-- test: internal/component/traffic/start_test.go TestTrafficNewBackendIsEmptiedInTheRollback, TestTrafficUndoOfAnExchangeKeepsBothDevicesShaped -->
<!-- source: internal/plugins/traffic/vpp/backend_linux.go -- applyOnChannel -->
<!-- source: internal/plugins/traffic/vpp/deadline_linux.go -- deadlineChannel, boundByDeadline -->
<!-- test: internal/plugins/traffic/vpp/deadline_linux_test.go TestApplyOnASilentVPPEndsAtTheCallersDeadline, TestDeadlineChannelSendsNothingPastTheDeadline -->

### An answer that does not come

A reply that does not come in time crosses the traffic `Backend` boundary under
`traffic.ErrDataplaneUnreachable`, with a VPP that is not connected and a
connection that breaks. One consumer reads it: a commit that leaves this backend
goes on without VPP's answer ([leaving the backend](fw-7-traffic-vpp.md#leaving-the-backend)).
The mark changes no message. Inside the backend the same timeout also means that
the request may have taken effect (`mayHaveTakenEffect`). Unlike the firewall's
`ErrKernelTimeout`, it drives no counter and includes a VPP that is absent.
<!-- source: internal/component/traffic/leave.go -- ErrDataplaneUnreachable, emptyBackend -->
<!-- source: internal/plugins/traffic/vpp/answer_linux.go -- noAnswer, unreached -->

`fakeOps.failOnNthAddDel` makes a two-interface partial-failure test
deterministic. Go map iteration is unordered, and count-based scripting is
cheaper than forcing a sorted iteration order in production code.

Any future backend with an IPC surface (netconf, gNMI, an out-of-process RPC) can
copy the `vppOps`, `govppOps`, `fakeOps` shape and get full branch coverage of
its Apply path in unit tests.

## Build-tag placement

- `ops.go` carries `//go:build linux`. Once `//nolint:unused` came off, the build
  tag is what keeps both GOOS targets consistent: `vppOps` is consumed only by
  `backend_linux.go`.
- `logger()` moved to `logger_linux.go` rather than tagging `trafficvpp.go`,
  because that file carries the package doc comment, which must stay visible on
  every GOOS.

## A test rule this produced

**Bound the latency when the mechanism under test has a natural fallback
timeout.** Historically, `TestApplyContextCancelMidWait` asserted that `Apply`
returned within 500 ms of cancellation so it could not pass by accident through
the old 5-second `WaitConnected` timeout. After `waitConnector` and
`WaitConnected` were removed, `TestApplyWithoutVPPAnswersAtOnce` keeps the same
bounded-latency principle so a reintroduced wait loop fails immediately.
