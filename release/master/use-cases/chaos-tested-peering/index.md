# Chaos-Tested BGP Peering

Use `le chaos run` before deployment to check that a peer configuration converges, survives selected faults, and produces a reproducible failure record when it does not.

**RFC completion:** the [BGP session operations coverage page](../../quality/rfc-compliance/profiles/bgp-session-ops/) shows which requirements have passed the recorded test checks for this use case.

## Start from a validated peer

Build the intended peer or group with the [BGP peering guide](../../guides/bgp-peering/). Validate the configuration and run ordinary interop or lab checks first. Once those pass, chaos testing can check how the deployment recovers from faults.

## Run one complete reproducible scenario

Use a fixed seed and keep the generated configuration beside the event log.
This sequence first makes the configuration inspectable, validates it, then
runs the same four-peer topology:

```console
mkdir -p evidence/seed-42
./le chaos run --config-only --seed 42 --peers 4 --config-out evidence/seed-42/ze.conf
ze config validate evidence/seed-42/ze.conf
./le chaos run --event-log evidence/seed-42/run.ndjson --seed 42 --peers 4 --duration 60s
```

For a deterministic in-process run that also varies route activity:

```console
./le chaos run --in-process --event-log evidence/seed-42/in-process.ndjson --seed 42 --duration 60s --chaos-rate 0.1 --route-rate 0.05
```

Replay the captured run before accepting the result:

```console
./le chaos run --replay evidence/seed-42/run.ndjson
```

If replay preserves a failure, reduce it to the smallest event sequence:

```console
./le chaos run --shrink evidence/seed-42/run.ndjson
```

Keep `ze.conf`, the event logs, the seed, the Ze version, and the final command
output as one evidence bundle. See the
[chaos testing guide](../../guides/chaos-testing/) for pipeline, FRR, BIRD,
and dashboard modes.
<!-- source: internal/chaos/orchestrator/cli.go -- CLIRun, writeConfig -->
<!-- source: internal/chaos/scenario/config.go -- GenerateConfig -->

## State the properties

A useful scenario has explicit properties rather than a general expectation that the daemon remains running. Typical properties include:

- all intended sessions eventually establish;
- every announced route reaches every eligible destination;
- withdrawals remove the route everywhere;
- a restarted session converges before its deadline;
- no route crosses a policy or family boundary;
- the final RIB agrees with the final peer state;
- warning and error output contains no unexplained event.
<!-- source: internal/chaos/validation/property.go -- AllPropertiesWithReachability, SelectProperties -->

Choose deadlines from the intended timers and route volume. A deadline copied from a small lab is not evidence for a full table.

## Inject meaningful faults

Select faults that exercise the deployment's real risks:

- connection failure and reconnect;
- partial reads or writes;
- session reset during an update stream;
- route churn during restart;
- slow consumers and backpressure;
- malformed messages on an untrusted peer;
- plugin delay or failure where policy depends on a plugin.
<!-- source: internal/chaos/engine/action.go -- ActionTCPDisconnect, ActionDisconnectDuringBurst, ActionMalformedUpdate, ActionSlowRead, ActionRouteFlap -->
<!-- source: internal/chaos/mocknet/fault_conn.go -- FaultConn -->

Run one type of fault at a time before combining them. This makes failures easier to trace and helps the tool reduce a failing run to the events that caused it.

## Replay and shrink

When a scenario fails:

```console
./le chaos run --replay run.ndjson
./le chaos run --shrink run.ndjson
```

Replay checks whether the failure repeats with the same input. Shrink removes unrelated events until the smallest useful reproduction remains. Keep the seed, event log, configuration, binary version, and final report together.
<!-- source: internal/chaos/replay/replay.go -- Run -->
<!-- source: internal/chaos/shrink/shrink.go -- Run, binarySearch, singleStepEliminate -->

## Checks before deployment

Before accepting the peer configuration:

1. The ordinary session and route checks pass.
2. Every declared chaos property passes for repeated fixed seeds.
3. A deliberately broken configuration or handler makes the relevant property fail.
4. Replay reproduces a captured failure.
5. The final route and peer state is clean after recovery.
6. The test records the Ze version and scenario inputs.

A scenario must fail when the behavior it is meant to protect is deliberately broken. Otherwise, a passing result cannot establish that the behavior works.
