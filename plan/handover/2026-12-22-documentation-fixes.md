# Documentation claims made true: what is left

Thomas asked for every claim the website and the guides make to be checked, and
for each wrong one to be fixed, in the product first. Almost all of the code,
tests and pages are written. On 2026-12-22 he moved development to another
machine, so the work was committed before all of it had run. No spec owns it.

Rules he set for it: homepage wording and text published under his name are
proposed to him, not edited. VPP is described as "works but is not supported in
the first release". Published prose holds no em dash.

## State of each piece

| Piece | Where | State on 2026-12-22 |
|-------|-------|---------------------|
| Offline plugin declarations | `internal/component/plugin`, `internal/component/config`, `config/cli` | Units pass for plugin, conformance, doctor, support, config/schema/cli, config/system, kernelcap/loader. `plugin/server` hit its 20 minute limit on a loaded machine; run it by name. `localdatacoverage` and `cmd/ze/internal/cmdutil` not run |
| Login limits | `internal/core/authlimit` and each management surface | Units pass for authlimit, slogutil, radius, tacacs, aaa, ssh, api (rest, grpc). gnmi, lg, mcp, telemetry not run |
| Audit log | `internal/core/audit`, `cmd/show`, `doctor/checks_audit.go` | Units pass for audit, cmd/show, api/grpc. Functional tests not run |
| Named commits | `bgp/transaction`, `plugins/cmd/commit`, `plugins/cmd/update`, `bgp/reactor` | transaction and update pass. Four tests of `commit_report_test.go` are red: the per-peer report is unfinished. reactor not run |
| IS-IS authentication | `internal/plugins/isis` | Never compiled or run in its last form |
| OSPF authentication | `internal/plugins/ospf` | Never compiled or run in its last form |
| DDoS, anomaly, VPP route table | `internal/plugins/ddos`, `anomaly/detect`, `fib/vpp`, `plugin/registry` | Last round never run |
| Installation | `internal/core/installlayout`, `internal/plugins/local`, `systemd`, `cmd/ze/install`, `internal/le/build/preview` | Last round never run |

Decisions Thomas took: Ze never accepts an invalid authentication
configuration. A commit, a reload, `ze config validate` and a start refuse the
same faults. A valid configuration still starts when the clock is wrong. The one
fault an IS-IS start logs instead of refusing is a gap between two send
lifetimes, because that check reads the clock.

## Open items

1. **Named commits: finish the per-peer report of `request commit end` and
   `eor`.** It exists at the parent of this work and is documented, so it stays.
   `internal/component/bgp/types/peer_report.go` holds the rows, and the
   withdrawal path fills them when `NLRIBatch.Report` is set. Nothing sets it.
   - Add `NLRIGroup.Report` and pass it in `DispatchNLRIGroups`.
   - Give End-of-RIB a per-peer outcome: down peer is `not-established` and no
     loss, because the session's own initial sync sends its marker.
   - In the commit handler use one report per commit. The answer regains
     `peers` (a map keyed by address) and `updates-sent`. A withdrawal a peer
     lost makes the command fail and gives a retry naming the peer and routes.
   - Remove the report methods that stay unused. Delete `const jsonKeyPeers`
     from `send_test.go` when `commit.go` declares it.
   - `TestWithdrawNLRIBatch_RejectsNLRIsTooLargeForBuildBuffer` fails, because
     900 IPv6 host routes are now split and sent. Use one unsplittable NLRI of
     5000 octets instead, and have the change judged.
   - Pages: `docs/architecture/api/commands.md` (named commits; the 16 MiB bound
     also counts selectors and attribute blocks; a withdrawal for a down peer is
     queued), `api/architecture.md`, `update-building.md`,
     `docs/guide/route-injection.md`, `command-reference.md`,
     `docs/features/api-commands.md`.
2. **Judge `transaction.TestTransaction_AddPathCancellation`.** A judge refused
   it because no case withdrew an explicit path zero without an identifier. The
   case is added and needs a fresh verdict.
3. **OSPF.** Run the units, `./le rfc record` for RFC7474-4-2 in both
   polarities, `./le rfc check`, and the draft. Check that every page says a
   start refuses a faulty file.
4. **IS-IS.** Run `./le yang glue update`, the units and the drafts. The schema
   may refuse an unknown algorithm before the plugin does, with its own words:
   then narrow "the same message" in `docs/guide/isis.md` and `isis-10-auth.md`.
   Amend `spec-single-owner-reload-reconcile-5-isis-identity-purge` to the
   System ID purge that is built; its FRR scenario stays owed.
5. **Drafts tracked in `test/draft/`.** They have never passed. Run each with
   `--draft`, prove it with `./le test stress-repro`, then `mv` it to its suite
   and remove its line from `.gitignore`. `isis-auth.ci` and
   `isis-drain-on-shutdown-over-budget.ci` replace the live files, and
   `isis-reload-over-budget-refused.ci` lands in the same commit as the second.
   `plugin-restart-removed-down.ci` replaces the live file too.
   `login-limit-remote-client.ci` must pass, not skip, under
   `./le test qemu ci test <path>`.
6. **Functional runs owed.** `audit-persistence`, `audit-auth-fail`,
   `audit-config-commit`, `gnmi-user-commit-audited`, `ssh-pubkey-auth`,
   `gnmi-refused-login-limit`, `lg-refused-login-limit`,
   `mgmt-guard-api-env-started-settings-survive`, `commit-end-per-peer-report`,
   the `external-yang-*` and `bus-*` tests, `./le test ui` for the native
   install and version tests, `./le test install`, `./le test functional vpp`.
7. **RFC 6585.** Take the record again for RFC6585-4-1 with
   `internal/core/authlimit/http.go::SetRefusalHeaders` as its producer.
8. **Checks owed.** Lint of each changed package, `./le cli grammar check`,
   `./le arch tier check`, `./le arch doctor-coverage check`,
   `./le arch operator-error check`, `./le test weakened check`,
   `./le doc check all`, `./le feature check`, and `TestRepositoryConfigsValidate`.
9. **Installer and nightly bundle.** `./le test qemu installer` with an installer
   kernel, and `./le build preview run` then `check` on its output.
10. **Performance history.** `./le perf track --check` is red until a second run
    is recorded on the Mac with `./le perf record evidence` and committed.
11. **Smaller points.** The gNMI server sets no metadata limit.
    `report.FitMessage` walks back without a bound. The plugin and fleet token
    check has no login limit. Key-file permission tests fail under umask 0002.
    Offline commands ignore Ctrl-C while they query a plugin.
    `internal/plugins/local` launchers installed by an older version still
    delete on `--dry-run`. `spec-wire-or-delete-unreached-code` still lists
    `QueueAnnounce` as open.

## What Thomas answered on 2026-12-22

- **Website pages:** he looked at the website and likes it. He gave no order to
  push or publish.
- **MCP without a login:** no access at all. He said (transcribed): "MCP without
  a login should be access nothing. It's a security issue." Not built yet. The
  decision is in `docs/architecture/mcp/overview.md`, "Design decisions".
- **REST, gRPC and gNMI without a login:** no access either. Asked whether they
  should also refuse anyone without a login, he answered "yes". Not built yet.
  The decision is in `docs/architecture/api/architecture.md`.
- **RADIUS or TACACS+ servers that do not answer:** he said "Okay, copy Nokia and
  document it. Yes, for both radius and T+." Not built yet. The proposal he
  agreed to is in `docs/architecture/aaa-tacacs.md`, "Design decisions".

Nothing waits for Thomas.
