# Handover: fleet designs ready, divergence permission fixed (2026-12-27)

**Spec:** none claimed
**Branch:** `main`, committed locally, not pushed
**Goal:** implement the open fleet specs once Thomas says the wait is over. The
designs are done; the only fleet code written since is the permission fix below.

## Thomas's orders that still hold

- "keep going until all fleet specs are done and then do not implement until the
  spec to split plugin server is done". The designs are done, the split is closed,
  and he released the implementation on 2026-12-27.
- "yes fix the permission check before release". Done, see below. It covered
  package 1a of `plan/post-release/features/spec-fleet-ui-6-config-rollout-audit-admin.md`
  and nothing else.
- "push when each spec is finished". An agent session cannot give the push
  authorisation: he runs `./le commit push "push when each spec is finished"` in
  his own terminal, then the script it prints. It publishes all of local `main`,
  the commits of other sessions included.

## Decisions of Thomas

He answered every row on 2026-12-27: "Yes, I agree with all your recommendations."
The implementation started the same day, after his "ok then". The command under the
table is a separate step, and he has not run it.

| Question | Decided, as recommended | What it releases |
|----------|-------------------------|------------------|
| May the automatic undo of an unconfirmed commit return to a configuration that a restart accepts and a reload refuses? | Yes, for the undo only | Item 7 of `plan/release/fixes/spec-daemon-runtime-one-off-defects-4-hub-runtime.md` |
| Remove `--ssh-password` from the command tunnel? | Yes | `spec-cli-command-tunnel-1-ssh` |
| Download the gVisor library to this machine, to read only? | Yes. He then added: "I have no objection to onboard the gvisor code as a dependency if required." The design shows first that it is required, and gives its licence, size and binary cost | `spec-cli-command-tunnel-2-wireguard`, a skeleton until then |
| Let `ze cli` run IPsec for a command tunnel, against his ruling of 2026-12-18? | Yes | `spec-cli-command-tunnel-3-kernel-tunnels`, a skeleton until then |
| `spec-plugin-server-split` closed on 2026-12-27 (`5de71f22c3`). Asked whether the fleet work still waits for the split, Thomas said yes, before he was told it had closed. May it start now? | Yes, with `spec-fleet-ui-6` | Every fleet package below |
| Should `show doctor` hide the devices an account may not read? | No: say in the guide that it is a hub-wide command | Open item 1 |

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

1. `show doctor` on the hub names devices the account may not read. An account
   allowed `show doctor` and limited to `edge-*` meets it. Traced in code, not
   reproduced. Three findings do it: the held configurations
   (`checkHubClientsDiverged`, `internal/component/managed/doctor.go`), the
   refused clients and the refused certificates (`managedRejectedRow` and
   `managedCertRefusedRows`,
   `internal/component/plugin/doctor/check_managed_runtime.go`). A doctor check is
   not given the caller, so hiding them changes what every check receives. Decided
   on 2026-12-27: it stays, and the guide says that `show doctor` is a hub-wide
   command. The guide text is still to be written.

## Settled on 2026-12-27

- `show data cat` returning a held record is not a defect. It reads the raw
  store, which also holds the HTTPS private key and the password hashes, so it is
  registered as more than a read
  (`internal/component/config/storage/cli/register.go`). The `edge-operator`
  profile of the guide denies it.
- The whole `managed` suite passes on the Mac: 60 of 60, two Linux-only tests
  skipped. Its fixtures waited for the log subsystem `hub.managed`, which the
  daemon renamed to `daemon.managed`, and five device configurations lacked the
  `source-address` that `be76d27791` made mandatory.
- `internal/component/managed/hub` passes whole on the Mac. The panic in
  `TestManagedApplyNewAddressVerifiesAgainstRoot` was not seen: `lo0` now carries
  `127.0.0.2` to `127.0.0.6`. Not run without those addresses.

## Files already handled

- `internal/component/managed/cmd_divergence.go`: `servesVisible` is the check of
  adopt and revert.
- `internal/component/managed/cmd_divergence_show.go`: the scope is passed to the
  readers of the list and the show; `everyDevice` serves the operator's own process.
- `internal/component/managed/hub/fleet_visibility.go`: `ResolveFleetDeviceScope`,
  the one source of which devices an account may read.

## Running one fleet test

Fixtures are compiled into the runner, so build it from the working tree. A plain
`./le --name session test managed` builds one without the fixtures, and fails
with "test is a namespace"; `stress-repro` builds the right one:

```
./le --name session test stress-repro run suite "managed" test fleet-divergence-upload any-failure iterations 1
./le --name session test stress-repro run suite "managed" test fleet-hold-keeps-local-edit any-failure iterations 1
```

"not reproduced" means the test passed. About one minute each.
