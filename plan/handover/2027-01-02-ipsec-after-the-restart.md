# Handover: IPsec after the restart work, and VPP from the DEB package

Written 2 January 2027 for a new session, by session `e1a09bfa-651d-4429-b02b-2e3e254676ee`.
Checkout: the `main` checkout on Thomas's Mac, branch `main`.

Everything below is relative to that checkout. `S` stands for
`tmp/session/2026-12-31-080658/scratch`, `ST` for `tmp/session/2026-12-31-080658/state`.
The long record of the old session, with every detail, is
`ST/session-state-vpp-runs-from-the-ze-binary-e1a09bfa-651d-4429-b02b-2e3e254676ee.md` (its end is the newest).

## Standing orders of Thomas

- He pushes `main` and the wiki, publishes the website and posts to Discord himself. The session
  prepares and commits. Never ask him about a push, a date or a publication. The wiki
  (`../wiki`) has two local commits that he has not pushed.
- Asked about tunnel traffic that could leave in the clear: "It's better to drop packet than to
  leak information ... If you must go through the tunnel, you must go through the tunnel".
  It is a design rule (`docs/architecture/core-design.md`).
- VPP stops when Ze stops.
- No strongest model tier and no advisor tool unless he names it.

## Done and committed today

| Commit | What |
|---|---|
| 12ea086003 | A committed log level works at once |
| 00f05d4b99, 5601e94957, d3976cdfe5 | Restart, discard and listing tests in the suite, pages say what was run |
| 95564bbd91, 169136d50d | Spec on two branches with different priorities closed |
| fe74cb1869 | The packaged Ze gets its addresses on the ports of VPP (the unit of VPP lost `CAP_IPC_LOCK`). Debian guest 24 of 24 |
| e9d31fd044 | A root Ze makes no `/perm` on a system without one |
| ed0888c283 | Use case, VyOS page and guide: a route-based tunnel needs `unmatched bypass` for now |
| ff99eabdd8 | The IPsec rules leave the interface of VPP before they are emptied |
| 0b07f66b3c | Packet tests from the LAN, two defects measured, guide section "All traffic of a LAN through one tunnel" |
| ec8e7f257c | Plan: going back to what ran is judged as a start (approved by the judge) |

## Next, in this order

1. **Two specs were corrected after their judges refused them.** Both agents have finished, and no
   agent of the old session runs any more.
   - `plan/release/fixes/spec-ipsec-tunnel-for-every-address-drops-the-lan.md`: complete and committed
     with its guide section. It needs a fresh `ze-design-judge` that checks the fixes and the seven
     items at the top of `ST/spec-every-address-rework-2027-01-02.md`. One of them: a commit and
     `ze doctor config <file>` print these warnings, and `ze config validate` cannot.
   - `plan/release/fixes/spec-ipsec-route-based-replies-reach-the-lan.md`: corrected and NOT
     committed. Nor are `standards/rfc/short/rfc4301.md`, `standards/rfc/extraction/rfc4301.json` and
     `standards/rfc/corrections/rfc4301.md`, which carry a new row for RFC 4301 Section 5.2, last
     paragraph. Run `./le rfc check` before they are committed.

   **The route-based spec: read `ST/spec-route-based-rework-2027-01-02.md` before anything else.** All
   points of the judge are in its text, but the repair grew to four commits and about 32 files,
   because Ze would guess which interface is the LAN. It still leaks where an uplink has no default
   route (a BGP router with a full table) and during a failover. Recommended instead: the operator
   names the networks, by the local prefix of the `traffic-selector` or a leaf `local-network`.
   Question 5 below decides it, so do not build or judge the guessing form first. The new RFC row
   5.2-12 reverses an earlier ruling (R15, 2026-09-29): somebody who did not write it confirms it.
2. **Build the repair of route-based tunnels (P0, release).** Under the default
   `unmatched discard` no answer reaches a host of the LAN. The way is measured
   (`ST/mark-measured-2027-01-02.log`): the inbound SA marks what it decrypts, and one OUT entry for
   each LAN network matches mark, network and interface. Two commits: first the reserved bit, then
   the mark and the entries. Two rows of `TestAllTrafficOfALANThroughATunnel` are red until then, on purpose.
3. **Build phase 2 of the every-address spec:** say at commit, in `ze doctor` and in the log that
   such a tunnel cuts the LAN off. Its phase 3 (refuse) goes into
   `spec-ipsec-tunnel-traffic-never-in-clear` and is shown to Thomas first.
4. **Two server runs that never started** (my script waited for itself; both are stopped and repaired).
   One after the other, because they share one checkout:
   - `./le coord host run host claude agent e1a09bfa-vpplab purpose "VPP: delete IPsec under traffic" command bash S/remote113b.sh`
     runs the VPP lab with the new check `ipsec-deleted-under-traffic`, then the systemd guest with
     the rules taken out on purpose. It answers whether the wrong order explained the 5.3 seconds
     without any packet. Then correct "written and not run yet" in `docs/architecture/testing/interop.md`.
   - `./le coord host run host claude agent e1a09bfa-vppunit purpose "packet tests of the LAN configuration with two breaks" command bash S/remote114b.sh`
     Its two breaks have to make the policy-based rows of `TestAllTrafficOfALANThroughATunnel` red.
     A bare `PASS` with no `---` line means that no test ran.
5. **Close `spec-ipsec-rules-outlive-a-planned-restart`.** What blocked it, AC-5, is proven now:
   Debian guest, `ze request restart` and a killed Ze beside VPP in its systemd unit, no clear
   packet, all checks green. With the rules taken out the check fails, because VPP then forwards
   nothing, and not by a leak. `ST/restart-closure-2027-01-02.md` lists what the closing agent needs,
   a new design judgment among it. AC-8 on VPP is the first run of point 4.
6. **Close `spec-ipsec-hold-before-delivery`.** Its four missing packet tests are green, and each
   was seen red (commit 0b07f66b3c). Then `spec-ipsec-rules-outlive-ze-in-vpp`,
   `spec-ipsec-vpp-final-entry-before-bind`, and the VPP spec that the old session claimed
   (`plan/release/features/spec-vpp-runs-from-the-ze-binary.md`), with
   `plan/handover/2026-12-31-vpp-runs-from-the-ze-binary.md`.
7. **After Thomas answered question 1:** build `spec-commit-return-is-never-refused` (approved,
   phase 1 first). The six small faults for the implementer are in
   `ST/spec-commit-return-approved-2027-01-02.md`. Its red test is the draft
   `test/draft/plugin/commit-confirmed-returns-to-a-started-config.ci`, with the control
   `commit-confirmed-returns-control.ci`. Tell session 14573 when it is in: it builds on it. Then
   `spec-ipsec-tunnel-traffic-never-in-clear` (approved; order of its phases 1, 4, 3), and last
   `spec-ipsec-refused-commits-keep-the-rules` (refused once, corrected, needs a new judge).
8. **Two stale RFC verdicts:** RFC4301-5.2-1 and RFC4301-5.2-9, because ff99eabdd8 changed
   `releaseSPD` (`internal/component/ike/engine/apply.go`). `./le rfc reseal` refuses them. An agent
   that did not write the change audits both again with the skill `ze-rfc-audit`. Session 18937
   found this and leaves both to this work.
9. **The nightly BGP scenario `l3vpn-pe-vpp-frr` is red** (run 53131353538 on bc78e9a42c, 1 January):
   the Ze of the lab carries no VPP, says "bundle missing, leaving VPP stopped", and leaves the
   `/usr/bin/vpp` of the image unused, as it should since 2db8b98f33. So the lab has to get a Ze that
   carries Ze's own VPP. Nothing in `test/interop` or `internal/le/interoplab/bgp` changed since that
   run. Start at `internal/le/interoplab/bgp/prepare_l3vpn_pe_vpp_frr.go` and
   `test/interop/Dockerfile.ze`, and look how the VPP labs of `internal/le/test/deployment` get
   theirs. Check also why the appliance build of the nightly found no bundle on its runner: that can
   have the same cause, and nobody has looked. The log is `tmp/ci-triage/n53131353538.txt`. Reported
   by the CI triage session (59534) at Thomas's request.
10. **Smaller:** the Ubuntu guest of `./le test qemu vpp-unit` is red, because the stock kernel of
   24.04 (6.8) cannot run VPP under Ze. `plan/release/validation/spec-vpp-direct-start-other-hosts.md`
   wants the newest kernel there. The help text of `vpp-unit` does not name the new guest. The
   fixes for the review of 12ea086003 were not reviewed again.

## Questions that wait for Thomas

| # | Question | Recommended |
|---|---|---|
| 1 | May Ze leave a service that cannot run switched off, and report it, when it goes back to an earlier configuration? Today it refuses to go back, and the operator stays cut off. One exception: a trial that had repaired IPsec stays | Yes. Blocks point 7 |
| 2 | Should tunnel traffic stay blocked after Ze stops, `systemctl restart ze` and package upgrades included? It reverses his decision of October | Yes |
| 3 | Names `down-action` (`discard` or `reroute`) and `remote-network`, default `discard`, for a route-based tunnel that is down | Yes |
| 4 | `local-address auto` with no address yet: the commit goes through and only that tunnel waits. Tell session 14573 the answer | Yes |
| 5 | How does Ze know which networks are behind it, for a route-based tunnel under `unmatched discard`? (a) The operator names them: the local prefix of the `traffic-selector`, or, when that is every address, a leaf such as `local-network [ 10.2.0.0/16 ]` beside `vti bind`. (b) Ze guesses from its interfaces and routes | (a). It is smaller, it cannot take an uplink for a LAN, and a network behind a second router works too. Blocks point 2 |

Files that only he can delete, because agents may not remove them. The first and the fourth make
tests of the daemon fail for everyone:

```
! rm cmd/ze/hub/started_from_earlier_test.go internal/component/vpp/leftovers.go internal/component/vpp/leftovers_test.go internal/component/plugin/runningconfig/zz_temporary_started_from_earlier.go internal/component/ike/engine/rules_sign_retry_test.go
```

## Traps

- On the server `claude` the old session owns one worktree, `.claude/worktrees/e1a09bfa-lab13`.
  Remove it when the runs of point 4 are done: its disk is small. Never `--privileged`, never
  change the server, never touch Docker or colima on the Mac.
- A `pgrep -f NAME` inside `ssh host "... NAME ..."` finds itself. That is how point 4 got stuck.
- `./le test unit pkg path ./x/ vet` runs no test. `./le test qemu ci test X` exits 0 on a FAIL:
  read the PASS or FAIL line.
- Deliberate breaks belong on the server, on a commit, and never into the shared tree.
- Agents have about 100 tool calls each, and an edit under `plan/` costs 25 to 50 reads. Use a fresh
  agent for each rework, and name the README and the design page of each folder in its brief.
- Clean room: whoever writes Go or tests never opens the source of Linux, VPP or strongSwan.
- Commits only through `./le commit create`, then the printed script. Never change its message file
  afterwards. When a page holds another session's text, commit your part with `hunks`.
