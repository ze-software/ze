# Close the old handovers

On 2026-12-30 Thomas was shown the 14 handover pages nobody worked on, and
ordered: "can you work on these we need to close them". No spec owns this. He has
not ordered a push, and said not to start Docker.

## RESUME HERE

State on 2026-12-31. Everything an agent could do without an answer or a condition
is committed. Eleven of the 14 pages are gone, both CI pages among them. What is
left is "Questions for Thomas" and "Pages". Remove this page when the questions are
answered or recorded in the spec they belong to, and each page below has its own
owner or is gone.

## Questions for Thomas

None. All six are answered.

## Answered on 2026-12-31

| Answer | State |
|---|---|
| Delete the 14 November backup and `tmp/access-close/` on the server once nothing in them is unique | Done 2026-12-31: every added line of the backup's 155 files is in the history of main, and the folder held six lab logs of 11 November. Nothing of `plan/records/host-leftovers-2026-12-30.md` is left on the server; its Docker image on the Mac was not looked for |
| Work on the two updater risks | Both real, fixed in 589e2fd987. `./le test qemu appliance-ota` passes from that commit on the Linux server |
| VPP runs from the ze binary under systemd, without being unpacked (`plan/records/ruling-vpp-runs-from-the-ze-binary.md`, with the side test) | Not this session's work. Handed over with its working side test in `plan/handover/2026-12-31-vpp-runs-from-the-ze-binary.md` |
| A pushed configuration file runs once and is removed, with no automatic undo (`plan/records/ruling-pushed-config-runs-once.md`) | Done: from 3cbc081d9f to c6a92fcebe, proven on Linux, and its spec is closed. `docs/architecture/appliance/device-config.md`, "Boot inbox", says how it works |
| An appliance that accepted an update refuses another until it reboots | Done: 5a07f0b9d3, proven on Linux |
| Rename `show system kernel-log` to `show system kernel log`, with no alias | Done: caa101e775, 6ae180d2de, proven on Linux |
| Add the missing functional test of the startup-stall spec, then remove the spec | Done: fe03505dcc, ef45ff3545, 762a94411a, proven on Linux |
| The Linux server for the `bgp-protocol` feature run | In a shared slot, every plugin test and 6 of the 15 labs passed at c4ed95ce6d, then a lab step ran out of time on the loaded host. The run stops at its first failure and records nothing. The Antigravity controller (Rex window 1) was asked for one more exclusive window |

## Pages

| Page | What still holds it |
|---|---|
| `2026-12-21-website-comparisons-and-command-equivalents.md` | The site check and the browser tests, tied to the next weekly update by Thomas. Item 6 is done but for the lint of the YANG contract checks |
| `2026-11-30-first-release-bgp-bmp-7.md` | The `bgp-protocol` feature run (the table above) |
| `2026-12-30-test-sleeps-and-pool-shards.md` | A quiet Mac, and Docker for its second item |

## Left from the packages

- spec-rfcgate-2-deferred-unrun-interop-trees and spec-bgp-deferred-confederation-otc
  hold edits the tool refuses: neither has an "Existing Mechanisms" section. The
  journal page `unwired-feature` waits with the first.
- The one-owner-per-domain-fact umbrella can be removed once it has an independent
  review record.
- The documentation guard refuses a script under `plan/` or `private/` whatever page
  names it, because its index takes no reference to those folders.
- `TestNoPythonLeRemains` names one file, the `vppcard.sh` helper of the VPP work
  (fc0890d4cc). That work owns the answer.
- A password without quotes that holds a `;` is cut there, and the refusal prints the
  rest: `password hunter;secret2;` gives `unknown field in user: secret2`, on the
  terminal and, when the start judges the text, in the log. Older than this work, run
  on 2026-12-31 with `ze config validate`. No spec owns it. `MaskUnreadText`
  (`internal/component/config/mask_unread_text.go`) already hides that text when a
  configuration is shown.
- A commit of `environment daemon user` on a Ze that runs as root with its store on disk,
  as on an appliance, makes each later start end with exit 1: `guardLatePrivilegeDrop`
  (`cmd/ze/hub/drop_guard.go`) refuses the stored text, and no earlier configuration
  takes over. The router then has no interfaces and no SSH. Read in the code on
  2026-12-31, not run, and no search was made for a check that refuses such a commit.
  Older than the pushed-file work. No spec owns it. Two ways to repair it: refuse the
  commit, or let the earlier configuration run as for any other refused text.
- Three reload tests fail on Linux, also before the pushed-file work:
  `boot-bgp-ibgp-distance-order`, `boot-management-before-routing` and
  `live-commit-management-before-routing`. Their fixture
  (`internal/test/fixture/apply_order_fixtures.go`) raises log levels with variables
  such as `ze.log.bgp.reactor`, which Ze reports as unrecognized, so the lines they wait
  for are not written. Other sessions were changing the logging on 2026-12-31.
- A plugin that only an address family loads can fail at a start and Ze runs on without
  it: `runPluginStartup` (`internal/component/plugin/server/startup.go`) records no
  startup failure for that phase. `plan/records/ruling-optional-plugin-boot-failure.md`,
  point 2, calls the owner of a configured family required. No shipped family plugin has
  a configuration step, so none refuses its configuration; one that crashes meets it.
  Read in the code on 2026-12-31, not run. No spec owns it.
- `mgmt-guard-reload-refuses-nonloopback` stays red (`plan/journal/silent-fall-through.md`,
  2026-08-12). Run by hand on 2026-12-31: MCP stays on 127.0.0.1, and Ze does not say
  that it ignored the address.
- `./le lab pin check` lists newer releases than the lab images hold. Raising them
  needs Docker.

## Corrections owed by two post-release specs

The pushed-file work changed what these two specs build on. The Edit hook asked for 9 and
33 source files before an edit, so the corrections wait here. Whoever claims a spec
inserts its note and removes it from this page.

**`plan/post-release/features/spec-install-9-cloud-init.md`**, "Re-map notes
(2026-07-22)", item 5, after "for the loose-file inbox.". In the same item, "applied by
`checkPushedConfig` (`cmd/ze/pushed_config.go`)" becomes "taken by `pushedInbox.take`
(`cmd/ze/pushed_inbox.go`)". The note:

> Corrected 2026-12-31 (`docs/architecture/appliance/device-config.md`, "Boot inbox"),
> and it wins over the text below: a start tries the file once and removes it, or keeps
> it as `config-pushed.conf.refused`. Only a start reads the inbox, so SIGHUP does not
> apply the file: the agent must restart Ze where this spec sends SIGHUP (step 11, the
> race section, AC-10, the checks and the alternatives). The `cloud-init-done` marker
> stays necessary: without it the agent would write the file at each boot, and each boot
> would undo later commits.

**`plan/post-release/features/spec-doctor-coverage-11-hub-engine.md`**, directly under
"### Managed configuration and pushed configs (P5)". The note:

> Corrected 2026-12-31 (`docs/architecture/appliance/device-config.md`, "Boot inbox"),
> and it wins over every mention of the monitor or the pushed keys in this spec. The 30
> second monitor (`HealthRevert`, `cmd/ze/health_revert.go`), `checkPushedConfig`,
> `writeConfigActiveHash` and the keys `KeyConfigActiveHash`, `KeyConfigLastGoodPushed`
> and `KeyConfigPreviousActive` are gone. So AC-30 and AC-31 are void, with their two
> codes and their tests. AC-29 loses `config-active-hash`. Its code exists already, as an
> event that `ze show doctor` reports until Ze restarts. What is left of AC-29 is a
> lasting row for a file that an earlier start refused. It can read
> `/perm/ze/config-pushed.conf.refused` in place of a push outcome key, and its fix names
> that file.
