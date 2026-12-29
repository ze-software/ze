# Handoff: a refused commit and `ze doctor` good enough for the launch film

**Spec:** none. Thomas ordered this directly on 29 December 2026.
**Branch:** main, in the main checkout. Commit through `./le commit`. Do not push.
**Goal:** the output of a refused commit and of plain `ze doctor` can be shown
unfiltered in the launch film.

## The order

Points 1 to 6 are Thomas's order in short form.

> Make the output of a refused commit and of `ze doctor` good enough to show unfiltered in
> the launch film. [...] Work in the main checkout, commit through `./le commit`, do not push.
> Other sessions are editing internal/plugins/fib/kernel and internal/component/bgp/reactor:
> do not touch their changes.

1. A refused listener gives a real fix. Say which addresses the router has, with their
   interfaces. When exactly one is in the network of the peer's remote ip:
   `fix: set bgp peer paris connection local ip 192.0.2.1`. Otherwise no invented fix, and
   `show interface` is named as a check, not as a fix. The core package must not know BGP
   paths. Respect network instances. The table "The kernel's answer | Why | Fix" in
   `docs/architecture/behavior/peer-lifecycle.md` changes too.
2. `checkSSHHostKey` asks Ze's store, as the server does, for the legacy ed25519 name and
   the host certificate too. A store it cannot open is said, not reported as "missing".
3. `checkKernelNexthop` asks the kernel (RTM_GETNEXTHOP) and warns only when the kernel says
   it has no nexthop objects. A failed query is "could not check". Confirm in the kernel
   source that no Linux has `/proc/net/nexthop`.
4. The check `plugin-bus-dormant-receptions` leaves doctor. `show event delivery` and
   `| implied` keep the information. Update `docs/architecture/plugin/plugin-system.md`,
   `docs/guide/health-checks.md` and `test/plugin/bus-dormant-reception.ci`, which must
   still prove that the reception is visible in `show event delivery`.
5. Ten warnings "plugin startup has not begun": find out why. One cause, one finding.
6. Look, and report to Thomas before any change: `ze config validate` calls a peer with no
   `session asn remote` valid (exit 0), `commit now` blocks it, `ze doctor` calls it an
   error. Say which is right, and why.

Rules he set: read `ai/rules/user-facing-errors.md`, `ai/rules/testing.md`,
`ai/rules/documentation.md` and `docs/contributing/ze-go-style.md` first. For each fix, a
test that fails before it and passes after it. Changed expectations in existing tests need
the independent `ze-test-judge`. Do not hide findings with a filter or a lower severity.

**Done means**, shown on Linux with the full output pasted in the report:

- the commit of point 1 is refused with the `set ...` command, and typing exactly that
  command and committing again works
- on a router with NTP, DNS and one eBGP peer without policy, plain `ze doctor` shows the two
  RFC 8212 warnings with their `set ... filter import/export final accept`, and nothing false
  or useless. List every other line left, and why it is right
- after typing those two commands, those two warnings are gone
- say plainly what was not tested

## Status

Nothing is committed. No unit test has run yet. The code of points 1 to 5 is written in the
working tree, and `cmd/ze` built for linux/arm64 with it (`bin/ze-doctor-linux`, 14:20 on
29 December, before the test files were added).

| Point | Code | Evidence so far |
|-------|------|-----------------|
| 1 | written | none: the guest run of the commit story did not finish |
| 2, 3, 4, 5 | written | on the guest, a router with no BGP went from 16 warnings to 3 |

### Findings to report

- Point 3: `net/ipv4/nexthop.c` of Linux 5.3, 7.0 and 7.4 makes no `/proc` file. A kernel
  without the message answers EOPNOTSUPP (`rtnetlink_rcv_msg`). The whole tree was not
  searched. The old text was wrong a second time: without nexthop objects Ze has no "legacy
  multipath" fallback, it cannot install an ECMP route (`addECMPNexthopRoute`).
- Point 5: startup never begins. With no plugin to run, `runPluginPhase` returns at once and
  no process manager is made. The answer was the same 40 seconds after the start.
- Point 1: where no single address fits, the fix line is `set ... connection local ip
  <address>`, as `doctor-bgp-peer-awaits-address` already does, and the explanation says
  "Check with `show interface`". An operator error cannot have an empty fix: `opererr.New`
  panics, and many layers rebuild a refusal from `Fix()`. Tell Thomas this reading.
- After a refused commit, doctor shows the same refusal under two codes,
  `doctor-config-reload-refused` and `doctor-recent-events`. Report it, do not hide it.
- `rfc8212Fix` (`internal/component/bgp/reactor/rfc8212_warning.go`) leaves out the network
  instance, so its command is wrong for a peer in a VRF. Found by reading. Not changed.
- Two false refusals of the Bash hook that guards `tmp/spec-design/`: a shell line with the
  glob `tmp/*/`, and a Python script with a regular expression. Neither touched that
  directory.

### `internal/core/opererr/opererr.go`

This session added `WrapCheck` and `Check` there, then dropped the idea. Nothing uses them.
Putting the file back to HEAD was refused by the auto mode check. Do not undo it by another
route, do not use it, and keep the file out of every commit. The session that wrote this
asks for that one step again as its last action.

## Files of this work

Changed:

- `internal/core/network/`: `listen_error.go`, `connected.go`, `connected_linux.go`,
  `connected_other.go`, `address_detection_linux.go`
- `internal/component/bgp/reactor/`: `listen_refusal.go`, `listen_wait.go`, `reactor.go`
- `internal/component/doctor/checks_listener.go`, `internal/component/ssh/doctor.go`
- `internal/plugins/fib/kernel/`: `doctor_linux.go`, `register_linux.go`,
  `register_doctor_codes.go`
- `internal/component/plugin/server/doctor_snapshot.go`
- `internal/component/plugin/doctor/`: `checks_delivery.go`, `checks_runtime.go`,
  `register_delivery.go`, `register_doctor_codes.go`, `check_bus_dormant.go`

New: `internal/core/network/listen_address.go`, and these tests: `listen_address_test.go`
beside it, `reactor/listen_refusal_address_test.go`, `doctor/checks_listener_address_test.go`,
`ssh/doctor_store_test.go`, `fib/kernel/doctor_nexthop_linux_test.go`,
`plugin/server/doctor_snapshot_empty_test.go`, `plugin/doctor/checks_unread_test.go`.

`check_bus_dormant.go` holds two constants only so that the package compiles. The commit
removes it and `check_bus_dormant_test.go`.

## Remaining

1. Start a new `ze-test-judge` agent (the first was stopped in its blind stage, with no
   verdict). Name every subsystem README and primary page in its brief, or the hook refuses
   it. Units:
   - `network.TestListenErrorOtherCausesKeepTheirOwnFix` (the address row)
   - `reactor.TestBGPRuntimeListenerNeedsLocalAddress`
   - in `plugin/doctor`: `TestDormantReceptionCheckReportsMissingSender`,
     `TestDormantReceptionCheckRegistered`, `TestPluginInfraDoctorCodesDescribed` (one
     entry), `TestDeliveryChecksAnswerNotPublished`
   - `test/plugin/bus-dormant-reception.ci`
   - in `fib/kernel`: `TestCheckKernelNexthopWarnsWithoutNexthopObjects`,
     `TestCheckKernelNexthopIsSilentWithNexthopObjects`. Both use `nexthopStatPath`, which
     is gone, so that test package does not compile on Linux now.
   - `ssh.TestCheckSSHHostKey_Missing`, `_Present`, `_LegacyEd25519Present`,
     `_CertificateMissing`
2. Make the approved test edits. Run the unit tests of each package above. See each new test
   fail without its fix. Run the Linux tests of `network` and `fib/kernel` on Linux.
3. Pages: the `EADDRNOTAVAIL` row and the text around it in `peer-lifecycle.md`;
   `plugin-system.md` (three places say `show doctor` names dormant receptions);
   `doctor-and-health-checks.md`, "Plugin state a runtime check reads" and "Plugin
   registration and delivery checks" (each check no longer answers its own warning);
   `docs/guide/health-checks.md` (the SSH host key row); `docs/guide/bgp-peering.md`.
   `peer-lifecycle.md`, `plugin-system.md` and `health-checks.md` also hold edits of other
   sessions.
4. Point 6. Known: the editor calls the missing field a warning and offers `commit now
   force`; the reload path refuses it (`refuseIncompletePeers`); `ze start` starts and leaves
   the peer down; `ze config validate -v` is documented to list the peer as incomplete. Not
   run: `ze config validate` and `commit now force` on such a file.
5. Lint, independent review, commit, then the guest runs of "Done means" with the final
   build.

## The guest

Scratch directory: `tmp/session/2026-12-29-135919/scratch/`.

- `drive.py WORK SCRIPT` boots the guest and types a script. `doc2.txt` is a router with no
  BGP. `story2.txt` is the whole story: the refused commit, the fix, doctor, the two policy
  commands, doctor.
- `story2.txt` without the `192.0.2.10` line and the refused commit gives the clean router of
  the second "Done" item. That file is not written yet.
- `base/` and `new/` hold guests with the old and the new build. `base-doc.out` and
  `base-story.out` are the old output, `new-doc.out` the new one.
- `net/make.sh` and `net/init.src` make a guest with a far side that answers DNS and NTP
  (`farside/main.go`), so that those two findings are not there for want of a server.
  `bin/farside-linux` is not built, and this guest was never booted.
- A build goes through the compile queue of the machine, which can take minutes. Start it in
  the background.
