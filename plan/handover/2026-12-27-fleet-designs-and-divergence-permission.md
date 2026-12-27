# Handover: fleet designs ready, divergence permission fixed (2026-12-27)

**Spec:** none claimed
**Branch:** `main`, committed locally, not pushed
**Goal:** implement the open fleet specs once Thomas says the wait is over. The
designs are done; the only fleet code written since is the permission fix below.

## Thomas's orders that still hold

- "keep going until all fleet specs are done and then do not implement until the
  spec to split plugin server is done". The designs are done. Do not implement
  the rest before he says the wait is over.
- "yes fix the permission check before release". Done, see below. It covered
  package 1a of `plan/post-release/features/spec-fleet-ui-6-config-rollout-audit-admin.md`
  and nothing else.
- "push when each spec is finished". An agent session cannot give the push
  authorisation: he runs `./le commit push "push when each spec is finished"` in
  his own terminal, then the script it prints. It publishes all of local `main`,
  the commits of other sessions included.

## Decisions only Thomas can make

| Question | Recommendation | What waits on it |
|----------|----------------|------------------|
| May the automatic undo of an unconfirmed commit return to a configuration that a restart accepts and a reload refuses? | Yes, for the undo only | Item 7 of `plan/release/fixes/spec-daemon-runtime-one-off-defects-4-hub-runtime.md` |
| Remove `--ssh-password` from the command tunnel? | Yes | `spec-cli-command-tunnel-1-ssh` |
| Download the gVisor library to this machine, to read only? | Yes | `spec-cli-command-tunnel-2-wireguard`, a skeleton until then |
| Let `ze cli` run IPsec for a command tunnel, against his ruling of 2026-12-18? | Yes | `spec-cli-command-tunnel-3-kernel-tunnels`, a skeleton until then |
| Does the rest of the fleet work still wait for the plugin server split? | His call | Every fleet package below |

Before packages 9a, 9b and 10 to 14 of `spec-cli-command-tunnel-1-ssh`, he runs
this in his own terminal, with his decision as the last value:
`./le rfc scope stem rfc4254 profile management use "serves SSH direct-tcpip channel opens on the hub's SSH server and opens them as a client" words "<his decision>"`

## Status

- Done: every fleet design is `ready` and approved by the design judge:
  `spec-fleet-0`, `-2`, `-5`, `-9`, `spec-fleet-ui-0`, `-2`, `-3`, `-4`, `-6`,
  `-9`, and `spec-cli-command-tunnel-1-ssh`.
- Done: package 1a of `spec-fleet-ui-6`. The four divergence commands act in the
  daemon only on the devices the caller's profile may read. Tests:
  `TestDivergenceCommandsHideOtherDevices`, `test/managed/fleet-divergence-scope.ci`.
  The spec does not say so yet: its edit hook asks for about 90 source files to be
  read first. Mark 1a as landed when the spec is claimed; 1c, 1d and 3a no longer
  wait for it.
- In progress: nothing. No uncommitted file belongs to this work.
- Remaining, once Thomas releases it: the packages of the specs above, in the
  order of their "Waits for" columns.

## Open, and owned by no spec

1. `show doctor` on the hub still names a device the account may not read, with
   its two hashes, its times and the adopt and revert lines
   (`checkHubClientsDiverged`, `internal/component/managed/doctor.go`; its caller
   `HandleDoctor`, `internal/component/doctor/cmd/show.go`, passes no device
   scope). An account allowed `show doctor` and limited to `edge-*` meets it.
   Found by review and traced in code, not reproduced. Older than the fix above.
   The other doctor checks that name fleet devices were not read.
2. `show data cat | limit key meta/config/client-<name>.conf/held` returns a whole
   held record, configuration included, with no device check. It is judged as an
   edit command, so an account whose `edit` section allows everything may reach
   it. Suspected by review, not reproduced. Settle first whether the raw store
   commands are meant to be limited by device at all.
3. `test/managed/fleet-divergence-upload.ci` (two runs out of two) and
   `test/managed/fleet-hold-keeps-local-edit.ci` (one run) are red. Both wait for
   log lines of the subsystem `hub.managed`, and the device now logs as
   `daemon.managed`. The edits below are not tried yet. Other tests that wait
   through `cachedBootSubsystem` were not run.
4. `TestManagedApplyNewAddressVerifiesAgainstRoot`
   (`internal/component/managed/hub`) panics on macOS, which has no `127.0.0.2`,
   and the panic hides every later test of that package. Not run on Linux here.

## Files already handled

- `internal/component/managed/cmd_divergence.go`: `servesVisible` is the check of
  adopt and revert.
- `internal/component/managed/cmd_divergence_show.go`: the scope is passed to the
  readers of the list and the show; `everyDevice` serves the operator's own process.
- `internal/component/managed/hub/fleet_visibility.go`: `ResolveFleetDeviceScope`,
  the one source of which devices an account may read.

## Edits

EDIT 1 (item 3): `internal/test/fixture/misc_fixture_managed_cached_boot.go`,
constant `cachedBootSubsystem`: replace `"hub.managed"` with `"daemon.managed"`.

EDIT 2 (item 3): `internal/test/fixture/misc_fixture_managed_fleet_status.go`,
constant `envLogHubManaged`: replace `"ze.log.hub.managed"` with
`"ze.log.daemon.managed"`. The device warns that the old name has no effect.

Then search `internal/test/fixture` for `hub.managed-server`: the daemon now logs
`daemon.managed.server`, and the test data in
`misc_fixture_managed_fleet_leave_test.go` and
`misc_fixture_managed_config_change_live_test.go` still has the old name.

## Then

Fixtures are compiled into the runner, so build it from the working tree. A plain
`./le --name session test managed` builds one without the fixtures, and fails
with "test is a namespace"; `stress-repro` builds the right one:

```
./le --name session test stress-repro run suite "managed" test fleet-divergence-upload any-failure iterations 1
./le --name session test stress-repro run suite "managed" test fleet-hold-keeps-local-edit any-failure iterations 1
```

"not reproduced" means the test passed. About one minute each.
