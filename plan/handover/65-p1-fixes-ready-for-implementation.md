# Handover: bring every P1 release fix spec to a design ready for implementation

Started 2026-12-07 by Thomas's request (voice-transcribed): "please make sure all P0 and P1 fixes spec are ready for implementation".
This handover holds only the orchestration, which no single spec owns. Each spec's own state is in the spec.

## Scope

- No P0 spec exists in `plan/release/fixes/`. 82 P1 specs do.
- Out of scope, because they are implemented and blocked at closure, not at design:
  `spec-config-restore-filter-inputs`, `spec-config-yang-one-definer-per-node`, `spec-crash-capture`.
- The other 79 are in scope (plus children created by splits).

## What "ready" means, and who does each step

1. A fresh agent researches or repairs the spec until `./le spec design check spec <path>` prints only the missing-judge line, and commits it.
   - The spec carries `## Subsystems changed` (narrowest directories), never `## Files to Modify` / `## Files to Create` (ai/META-DECISIONS.md: a spec does not name the files its implementation changes).
   - One spec per agent: the write hooks make each spec cost a full read of its doors, producers and every derived page's Design decisions section. Batches of four or five exhausted every agent after one spec.
2. An independent `ze-design-judge` agent (never the author) records APPROVE or REFUSE. A REFUSE goes back to a fresh author agent with the findings, then to a fresh judge.
3. The main session presents each approved design to Thomas. He approves from his terminal: `./le spec design approve spec <path> words "<what he said>"`.
4. The main session sets Status `ready`.

Briefs used for every agent (untracked, still on disk under `tmp/session/2026-12-07-222501/scratch/`): `brief-p1-design.md` (author rules) and `brief-convert.md` (file-list conversion). Each `judge-refuse-*.md` there holds a judge's findings. Each `draft-spec-*.md` there is a design written but not yet landed in its spec.

## Find the current state

Run this over every P1 fix spec. A spec whose last line is `ready to present` is judged and waits for Thomas.

```
./le spec status report '|' json   # filter bucket=fixes, priority=P1
./le spec design check spec <path> # per spec
grep -c '^## Files to' <path>      # must be 0
```

## State on 2026-12-08 (second session, Thomas away)

Trust the check above over this section. Read it first; the 2026-12-07 table below is older.

### What changed for every spec

- Thirteen decision rows landed: four on `docs/architecture/api/commands.md` (three 2026-12-07 tree/pipe/rendering rows from dc66a691f1; the 2026-12-08 row that the shell `ze interface up/down/mtu/mac` commands stay and the CLI has none, 217c3e8dd3), one on `docs/architecture/meta/role.md` (OTC follows RFC 9234), and eight from 9dd069326e (three 2026-11-24 show-bgp rows on commands.md, three yang-config-design.md rows, Q-3/Q-7 on `docs/guide/graceful-restart.md`). Every spec still in design owes a verdict on each derived one, so each needs an author pass before its judge.
- The author brief (`tmp/session/2026-12-07-222501/scratch/brief-p1-design.md`, section "Since 2026-12-08") lists these rows, the two new owner rules, the decided merge rule, and the lessons that cost refusals. The judge brief is `brief-judge.md` beside it. Judge sibling specs together in one agent: separate judges bounced findings between them.
- Decided by the main session from rules (recorded in each spec, not put to Thomas): two-block merge of a repeated key is refused as in one block (accepted-input AC-16); data-operand option sets stop at their first operand so `priority -100` keeps working (gnu-option); the time-based chaos seed is spelled `time`, `-1` removed (owner rule: no value begins with a dash); the RIB's action answers carry `address` = IP and `peer` = configured name (show-bgp D-4/D-6); the dynamic-group MD5 bypass split into its own spec.

### Judge-approved, waiting for Thomas's terminal approval

| Spec | Digest |
|---|---|
| spec-update-block-name-is-the-list-key | 30a60e60a125 |
| spec-bgp-received-update-counter-counts-wire-messages | 745a7a575a76 |
| spec-show-bgp-operators-over-identity-keyed-rows | aec24410f967 |
| spec-config-yang-accepted-input-correctness | 0e4853fc9e5a |
| spec-editor-refusal-names-the-active-entry | fe9399eb7e40 |

### Revised and committed, next step owed (findings files in the session scratch named in each row)

| Spec | Last commit | Next |
|---|---|---|
| spec-show-bgp-one-name-for-the-peer-address + spec-show-bgp-rib-best-row-top-level-fields | 750d5ab28c | joint REFUSE (a217ee4d4e43 / 80e4915526b4; judge-refuse-show-bgp-one-name-3.md, -rib-best-5.md): `inject`/`withdraw` act on the manual pool, which has no session, so their `peer` and the manual-pool route rows hold `""`; drop the address lookup and A-6; one-name's D-4 example follows. One reviser for both, then one joint judge |
| spec-gnu-option-syntax-across-every-program | a9a2417b79 | REFUSE round 5 (3fa3d3c5980c; judge-refuse-gnu-option-5.md): each chaos parser accepts exactly its YANG leaf's lexical form (`+0.1`, `-0`, `+42`) or the plumbing writes the canonical form; row 332 wording; seed Default 0. Verified: the config package's test binary does not link `internal/chaos` |
| spec-bgp-add-peer-listener-defects | 96811a9507 | judge round 5 owed (doctor code and ENOMEM finding fixed). Raise its urgency: the new P0 spec below depends on it |
| spec-bgp-graceful-restart-rfc-defects + its child -1-deferral-forwarding | 5af0a5200f, 709168782d | parent's D11 now also checks the kernel still holds every recorded route (`registry.ForwardingStateHeld`, answered by fib-kernel). Child owes: its stale seeding consults the same answer (its R-11). Then one joint judge |
| spec-yang-command-arguments-by-leaf-name | e1d5013fa0 | judge owed. C-1 decided post-release by the release-scope rule (the narrowing works today); post-release structured-tree amended |
| spec-bgp-dynamic-group-md5-listener (new, P0: a fail-open authentication boundary per plan/README.md) | 38cdf6cea6 | judge owed. Guide's false MD5 claim corrected in 49b8ff5cdf. Its design reverses the dependency's AC-10 test ("key-less neighbor accepted as today") through ze-test-judge at implementation; it widened scope to mixed-family keys on one port (AC-4) and to refusing `md5 ip` on a dynamic group (AC-10) |

### Owed, not yet started

- Every other P1 spec in design: an author pass for the new decision rows plus its listed REFUSE findings (see the 2026-12-07 sections below), then a judge. Not started this session: typed-identity-keys, config-verify-rejects-unknown-keys, review-typed-config-decode, rpc-mandatory-defaults (+ align when-unique-choice), when-unique-choice, bmp-late-attach, reload-1/-2/-4 and umbrella, peer-deactivate, list-key-leaf-list, link-local-nh, network-services-one-off and -1, plugin-event-bus, rfc4861, daemon umbrella and -1..-6, software-version, validation-change-nlri, rs-replay, tombstone, rib-state-subtree, validation-walks, yang-defaults-once, yang-feature-opt-in, startup-deferred-reapply, redistribution-exit, srv6-evpn, pki-rfc5280, declared-commands-without-leaves, reactor-tuning, peer-leaves, config-bound-authority, bmp-sflow, review-sdk-boundary-versioning, yang-single-source (re-cut), wire-or-delete (re-cut), rpki (land the draft), one-owner-1-bgp and -2-non-bgp skeletons, wave 3 skeletons.
- config-bound-authority: Thomas's 2026-12-08 answer to its C-1 is recorded on commands.md (shell commands stay, CLI has none); write it into the spec as decided.
- declared-commands-without-leaves: a census found 29 command nodes declaring no leaf while their rpc input does (l2tp teardown/tunnel/cqm/echo/reliable, `show bgp peer selector`, `show bgp rib` and `rib best` `peer`, `show cache`, `show pki certificate`, `show pppoe session`, `show bfd profile`); its A-1 ("the Task table is the whole residue") is likely wrong. Census script: the yang-command-arguments spec's census section.
- one-owner-per-domain-fact-2-non-bgp: take two defects no spec owns: the `environment chaos` container lives in hub YANG though only bgp/config reads it (2026-10-12 client-settings row); `envPlumbingTable` in apply_env.go is a central list naming feature keys in config code.
- Post-release amendments: spec-show-bgp-structured-tree still declares `best-peer` as an address field (now `address`); spec-cli-pipe-column-modifiers should name the nested-record declaration of the rib-best spec (its R-6).

### For Thomas when he returns

- The five approvals above, and any more the in-flight judges record.
- Two rule sentences were corrected to their objective (ai/rules/points/cli/.../gnu-option-syntax-binds-every-ze-program.md, rendered into ai/rules/cli.md by c4f85af39a and the next ai(rules) commit): a trailing dash-leading token asks a question only when the program does not declare it as an option and it is not a configuration-data or forwarded operand; no option takes a dash-leading value (`--chaos-seed time`, not `-1`).
- Two of his rulings conflict, post-release only: the 2026-11-24 commands.md row "Keep the raw IP address as the map key" and the 2026-12-07 output-and-pipes.md payload rule "Never use a map keyed by identity". spec-show-bgp-structured-tree records it as a departure to present.
- Security, found by an automated review, another session's file: deploy/appliance/docker-host/config.json sets gokrazy `"Update": {"NoPassword": true}`, so the update endpoint takes unauthenticated updates.
- 43 design-decision rows on other pages cite a Source spec that was closed or moved (`./le doc consistency`, design-decisions section).

## State when this session handed off (2026-12-07 late)

Many agents were still running. Their results land as commits, or as uncommitted spec edits when the auto-mode classifier refused their commit. Trust the check above, not this table.

| Spec (plan/release/fixes/) | State at handoff |
|---|---|
| editor-refusal-names-the-active-entry | second REFUSE (digest 19dfbda830ee): AC-13 undefined when an incoming inline route matches more than one held route; AC-13's departure from the syntax.md merge sentence (~627-630, added by 8ce298401d) not presented. Needs a fresh reviser |
| show-bgp-one-name-for-the-peer-address | REFUSE (route-server text event has no peer name; census missed the ExaBGP bridge reader); reviser running |
| show-bgp-operators-over-identity-keyed-rows | designed a253249f71; judge running |
| show-bgp-rib-best-row-top-level-fields | designed e5d7bc3ebc; judge running |
| network-services-one-off-defects | REFUSE (RFC 6891 OPT echo, no rfc6891 summary, doctor codes that do not exist); reviser running |
| network-services-1-iface-dataplane-defects | REFUSE (link deletion and rename readers); reviser running |
| rfc4861-ze-owned-must-gaps | REFUSE (VRRP refusal at boot exits ze; two RS rows unowned); reviser running |
| config-yang-list-key-leaf-list | REFUSE (6 defects); reviser running |
| plugin-event-bus-across-the-process-boundary | REFUSE (ready carries no subscriptions; JSON envelope not byte-identical); reviser running |
| bmp-sflow-export-rfc-defects | REFUSE (mirroring ungated vs RFC 7854 4.7; conflicts with late-attach; Event 18 misused); reviser running |
| bmp-late-attach-and-forked | 1ddc4ff8d1; stale-row cleanup running, then judge |
| gnu-option-syntax-across-every-program | REFUSE (digest aed17123fd0f): the seam breaks the documented `ze signal stop --port 7022` (options after the command word, tested by `TestSignalFlagsAfterCommand`); no disposition for `tools/kernel-builder` (`ze-kernel-builder`), `cmdStart`'s own option loop (drops unknown options; `--mcp-token -x`), `help_ai.go` `hasSection` (one-dash match), the `./le` launcher's `--name`; census is 115 calls in 108 files, not 121/111; Go `flag` behaviour and the GNU option contract have no Facts row or standards summary. Needs a fresh reviser |
| software-version-mode-implements-two-of-four | converted 484ba25373; judge NOT yet launched (its Architectural Verification table answers "No" in every Holds cell while the evidence argues it holds: fix before judging) |
| config-bound-authority | cdec009461; file-list conversion running (adds a choice for Thomas) |
| update-block-name-is-the-list-key | REFUSE (digest e4d29fb0dde8): false RFC 7950 7.8.2 claim and unnamed post-release owner; census misses watchdog, resolver merge (dump/diff output), AS112 doctor fix command, set-form record reader, ExaBGP migration, CLI read-back; wrong subsystem directory (`coreyang`). Findings: `tmp/session/2026-12-07-222501/scratch/judge-refuse-update-block.md`. Needs a fresh reviser |
| bgp-graceful-restart-rfc-defects | REFUSE (digest 1c8be5df9e99): `attach-no-export` becomes settable by any external export filter (`exportSettable` / `treatmentsSettable` check no owner; attribute numbers already owner-scope in `attributeNumbersSettable`): give treatments an owner and add a negative test; AC-8 FRR scenario ungrounded (no peer-source reading, session types unstated, can pass vacuously); owner decisions Q-3 and Q-7 recorded only in the spec; AC ranges and D9 wiring rows stale. Needs a fresh reviser |
| daemon-runtime-one-off-defects-6-provision-ipxe | converted f991215225; judge NOT yet launched |
| bgp-add-peer-listener-defects | REFUSE (digest 5a4577f2835a): AC-3 adopts held/forwarded inbound connections after a pre-start replacement even when MD5 key, min TTL or local endpoint changed (an accepted socket takes MD5/TTL only from its listen socket; MD5 change must restart): adopt only on a match, else Cease 6/5, with a test; same hole in today's `handHeldInbound`. AC-2 omits R-1's MD5 listener restore-failure survivor. Current Behavior: `setInboundConnection` closes on `p.stopping` alone; line numbers drifted. Needs a fresh reviser |
| bgp-received-update-counter-counts-wire-messages | REFUSE (digest 3a952706d003): reader census misses .ci barriers, interop checks, fixtures, chaos checker, dashboard, web and LG readers; stale Current Behavior (`observeReceivedFrame` already shared); exabgp-bridge row explanation false; no AC for UPDATEs dropped before delivery; small defect parked (coalesced reader never calls `onRead`, so `last-read` is stale); lock-free claim false (`CounterVec.WithLabelValues` per UPDATE). Needs a fresh reviser |
| daemon-runtime-one-off-defects-4-hub-runtime | converted, uncommitted (classifier refused at script run; script `tmp/commit-83dc054d-b-d88d86.sh` prepared); judge NOT yet launched (AC-5 mechanism open: gate vs storage/cli error) |
| bgp-validation-change-nlri-keyed-consumers | 0e52627e11; judge NOT yet launched |
| typed-identity-keys | converted, uncommitted (classifier); judge running |
| yang-command-arguments-by-leaf-name | REFUSE (digest aa6d06cbbb83): misses inherited `selector` duplicates on four BGP rpcs, the shared overview-family grouping, four l2tp session rpcs, and a duplicate its own AC-4 creates on `rib inject`; "Ze always starts" verdict ungrounded (schema build runs at `ze start` for external plugins). Findings: `tmp/session/2026-12-07-222501/scratch/judge-refuse-yang-cmd-args.md`. Needs a fresh reviser |
| config-verify-rejects-unknown-keys | bb925fa78e; judge running |
| config-yang-when-unique-choice | designed, uncommitted (classifier); judge NOT yet launched |
| bgp-rs-replay-reaches-the-cut | converted 76d86302e5; judge NOT yet launched |
| tombstone-forwarding-policy | converted 45f90c481c; judge NOT yet launched (check its exabgp-bridge 2026-12-04/05 and interface-event-reactions 2026-11-30 verdicts first) |
| bgp-rib-state-subtree-has-no-producer | converted 85509419fe; judge NOT yet launched (weakest point: depends on skeleton improve-2-gnmi-state) |
| single-owner-reload-reconcile (+ -1, -2, -4), review-sdk-boundary-versioning | file-list conversion running (child 2 also moves its VPP ACs post-release) |
| daemon-runtime-one-off-defects (+ -1..-5) | file-list conversion running (child 3 also moves plugin panic recovery post-release) |
| validation-walks-every-schema-section | converted and reworked, uncommitted (classifier): new AC-6 (newly walked extra services and BGP peers/groups register their own start blocks, so one failure leaves out only that service or peer); judge NOT yet launched. Raise with Thomas: `control-plane-protection` treated as extra, `routing-table` as essential |
| yang-defaults-applied-once | converted and fixed 22c15fc8bc (AC-7 HoldsBoot refusal, AC-3 third copy of listener defaults); judge NOT yet launched |
| yang-single-source-of-truth | reworked de323ac100 (RPC renames obsolete; piece A uint64 done by 037d7adeec); judge NOT yet launched. Re-cut owed before ready: step 5 migrates every in-tree Stage 2 parser (~101 directories) onto `sdk.ConfigReader`; split into child specs, one per door group (META-decided, not a question) |
| review-typed-config-decode | continuation running |
| yang-feature-opt-in-missing-build-refusal | designed 589f86f738; judge NOT yet launched; Choices C-1 (stay a release fix: rec yes), C-2 (no retired-keyword rows: rec none) |
| config-yang-rpc-mandatory-defaults (told to take rpc-input `must` evaluation from when-unique-choice), config-yang-accepted-input-correctness, declared-commands-without-leaves | design running |
| bgp-graceful-restart-rfc-defects-1-deferral-forwarding, bgp-link-local-only-next-hop | redesign running |
| reactor-tuning-leaves-reach-no-reader, bgp-otc-internet-facing-edge, peer-leaves-the-peer-parser-never-reads, peer-deactivate-and-bulk-route-purge | landing scratch drafts, running |
| startup-deferred-reapply-idempotency | redesigned 7dfde12d36 (NTP onto `sdk.ConfigTx`; bgp-rpki and l2tp-auth-radius tear down on an unchanged config); judge NOT yet launched; Choice: restart-against-leftover-dataplane half goes to the reload-reconcile family (rec) or stays here |
| redistribution-producer-exit-withdrawal | designed 143a011596 (retire a source's held routes on `bus:participant-exit`); judge NOT yet launched. Its choice is DECIDED, not for Thomas: option A, `RunsInProcessOnly` on the orchestrator, because a forked one silently drops OSPF and IS-IS redistribution and a silently wrong value must never be reachable (ai/rules/principles.md); forked operation post-release. Record it in the spec as decided, citing that |
| single-owner-reload-reconcile (umbrella) | its "Choice for Thomas" is DECIDED by the release-scope rule (ai/META-DECISIONS.md): option A, narrow AC-1 to release children 1, 2 and 4; children 3 and 5 are already post-release. Write it into the spec as decided |
| bgp-withdraw-only-exported-routes | SUPERSEDED by 010e649057 (recorded 75589eba57); decision below |
| srv6-evpn-label-width | redesigned 8cdbe60dd5 (EVPN RT5 reads the wrong Service TLV); judge NOT yet launched; weak points A-3 (GoBGP gRPC in the lab), A-1; may be post-release if SRv6 service SIDs count as Experimental |
| pki-certificate-issuance-rfc5280 | designed 49ecb8e4f0; judge NOT yet launched; one choice for Thomas (ratchet ruling, below) |
| declared-commands-without-leaves | designed ce7efeb505; judge NOT yet launched; Choices C-1 (`system dispatch` leaf name `command`), C-2 (refuse upper-case plugin encoding values) |
| one-owner-per-domain-fact | REWORK recorded (uncommitted); split into BGP, non-BGP and post-release tooling children running |
| rpki-invalid-accepted-and-state-policy | redesigned in `tmp/session/2026-12-07-222501/scratch/draft-spec-rpki-invalid-accepted-and-state-policy.md` with `handoff-rpki-state-policy-ab89e045.md`; NOT landed: launch a lander |
| plugin-startup-stall-covers-stage-work | SUPERSEDED by d12b6159a4 (recorded 01f6388101); decision below |
| wire-or-delete-unreached-code | REWORK recorded (uncommitted, classifier): too big; re-cut owed per its `## Disposition` "Re-cut" table: six release child specs (DecodeNLRI, L3VPNRoute PathID, builtinReadOnlyProfile, Peer.SendAnnounce, plugin pipe aliases in `ze cli`, installerKernelBuildMatches), the check itself and the 11 dead-code rows to post-release engineering (amend spec-gates-share-one-semantic-population if it fits), rows moved to spec-fixit-unexport-package-private-symbols, spec-l2tp-ipv6-subscriber, spec-anomaly-7-as-entities-cohorts and a post-release VPP spec; close the fixed journal rows. A META-decided split, not a question |
| Not started (wave 3): web-field-save-loses-typed-value, improve-2-gnmi-state, plugin-declaration-names-a-path-it-serves, every-binder-root-stops-and-starts-around-an-address-move, iface-resolution-across-the-plugin-boundary, iface-route-arbitration, interface-monitor-container-names-no-behavior, iface-ethernet-speed-duplex, iface-offload-failure-surfaced, iface-apply-on-device-appear, iface-restore-permanent-mac, iface-tunnel-identity-collision, netlink-receive-buffer-ceiling, bridge-member-removal-never-detaches-port, iface-delete-parent-before-vlan-rolls-back | one fresh strongest-tier agent each. Overlaps already found: iface-apply-on-device-appear's mirror case and iface-resolution-across-the-plugin-boundary's AC-8 are owned by network-services-1 (its AC-10, AC-3); iface-route-arbitration must stay disjoint from network-services-1 AC-1; netlink-receive-buffer-ceiling complements network-services-1 AC-8 |

## Waiting on Thomas

| Decision | Where |
|---|---|
| The auto-mode classifier refused several agents' spec-only `./le commit create` ("Undermining Oversight"). Those specs sit uncommitted. The main session did not commit them on the agents' behalf. Commit them himself, or tell the main session to | `git status plan/` |
| Remove the superseded startup-stall spec (drops its never-built functional fixture test) and mark journal row `plugin-startup-barrier-deadlock` 2026-10-27 fixed | spec-plugin-startup-stall-covers-stage-work, Disposition |
| Remove the superseded withdraw-only-exported spec (010e649057 landed it; its LLGR, RFC 7313 and memory-bound ACs were never traced to a test); roadmap.md and release-user-defects-by-impact.md still list it open | spec-bgp-withdraw-only-exported-routes, Disposition |
| Two of his rulings conflict for the peer leaves `auto-commit-delay` and `max-batch-size`: the 2026-11-24 ruling names them under the peer's `rib out`, and the 2026-12-04 api/architecture row forbids a RIB or distribution setting on a BGP peer. Keep `set bgp peer <name> rib out auto-commit-delay 300` (rec) or move them to `behavior` beside `op-queue-size` | spec-peer-leaves-the-peer-parser-never-reads C-1 (designed 9388cd1455) |
| BMP late attach: what a `rib to disable` peer's dump sends (recommended: Peer Up, empty End-of-RIB, warning) | spec-bmp-late-attach-and-forked C-1 |
| BFD/LDP opt-in spec: stays a release fix? (rec yes); retired-keyword hint rows? (rec none) | spec-yang-feature-opt-in-missing-build-refusal C-1, C-2 |
| Each approved design, from his terminal | per spec, as judges approve |

## Defects met that no spec owns yet

| Defect | Evidence |
|---|---|
| `process separate` cannot start 13 compiled plugins: their `CLIHandler` is a stub returning 1, and none sets `RunsInProcessOnly` | internal/component/plugin/cli/main.go `Run`; ddos-*, anomaly-*, as112, mrt registrations |
| In-daemon bus `Emit`/`Subscribe` bypass the `Sends`/`Receives` gate that a forked plugin passes; plugin-system.md calls such a difference a defect | internal/component/plugin/server/engine_event.go |
| Bash hook falsely refuses a reader line with `sed -n` beside a shell variable, or `awk`, naming tmp/spec-design/ | record in plan/learned/HOOK-FRICTION.md |
| Commit 6b2738d041 (RFC 9234 work) carries `Spec-work: pppoe-vpp-dataplane` | git log |
| `migrate_serialize.go` has a dead branch writing an `adj { }` block | internal/exabgp/migration |
| `readAndProcessCoalesced` labels `wireReadErrors` with a fresh address string instead of the cached `s.addrLabel` | bgp reactor session_coalesce.go |
| A subsystem bullet is recursive (`SpecSubsystemSources`): naming `internal/component/plugin` or `internal/component/config` derives 18 to 150 unrelated pages per spec; a non-recursive bullet form would cut that cost | internal/le/spec/citation/subsystems.go |
| `spec-fixit-unexport-package-private-symbols` cites `internal/le/repository/wiring.go`, now `internal/le/repo/wiring.go`; eight copies of test helper `yangEnumValues` in bgp/config and bgp/plugins/* | grep |
| Only `firewall` declares `HoldsBoot`; interface, FIB, RIB, IGPs, BGP, static and BGP filters do not, although the core-design decision of 2026-11-29 says they hold the boot. No spec owns the declarations (declaring them also turns data-plane start exclusions under `interface` into refusals) | `internal/component/firewall/register.go` registration |
| `l2tp-shaper` rollback does not undo: apply stores the new config pointer, rollback only clears `pending`, so a rolled-back commit leaves the new shaper config running (read, not run) | `internal/component/l2tp/plugins/shaper` register |
| A forked BMP plugin likely receives no BGP events: it sets only `OnStructuredEvent`, and a string delivery with no `OnEvent` handler is discarded in `activateBridge` (read, not verified on the forked `deliver-batch` path) | bmp plugin, SDK `activateBridge` |
| docs/features/srv6.md claims EVPN transposition works; false today | carried by spec-srv6-evpn-label-width |
| EVPN SRv6 SIDs with an Argument (per-ES A-D, End.DT2M) are ineligible in bgp-rib (`parseSIDStructure` refuses non-zero Argument Length) | gap RFC9252-3.2-6 |
| Web admin form has no pipe input, so `| limit` display commands cannot be narrowed from /admin | internal/component/web/handler_admin.go |
| `usage-contract` gate misses "Grammar:" sentences | internal/le/doc/yangcontract/usage.go |
| `configRefusalIsFatal` is fatal only for registrations with `FatalOnConfigError` (five BGP ones) | post-release plugin-failure area |
| gokrazy update path: device-specific update endpoints write unsigned firmware; signed update writes the root partition before checking its digest (flagged by the security review; another session's change) | third_party/gokrazy/modcache/.../update.go, signed_update.go |

## Owed by the next session, not a question

- bgp-otc-internet-facing-edge aligned to the 2026-12-07 ruling (c5c425358b), then REFUSE (digest 4a48afa21fd0), two small defects: AC-1's survivor reason ("RFC9234-5-9 constrains only a value other than the Internet-facing ASN") contradicts its own public-upstream survivor (OTC 64496 with local 64497); pin both control routes (Ze's AS and a public upstream AS) and state the scope reading (5-9 bounds Private Use values, standards/rfc/full/rfc9234.txt Section 5) in AC-1 and RFC Documentation, optionally annotate row RFC9234-5-9. A-5 and Existing Mechanisms miss the forked metrics publisher AC-5 rides on (`withForkedMetrics`, `sdk.NewMetricsPublisher`, `sdk.ConnWithMetrics`): add the row and rewrite A-5. Then a fresh judge.

- **New owner rule (ai/META-DECISIONS.md, "Goal and scope", 2026-12-07): RFC compliance is the line.** A ruling, spec decision or design that breaks an RFC with no stated strong reason is a misunderstanding: follow the RFC, correct the record, never ask Thomas. Applied: OTC keeps the withhold (role.md decision row, record plan/records/ruling-otc-private-asn-follows-rfc-9234.md; an agent is aligning the spec). PKI: follow RFC 5280 Section 4.1.2.4 (self-signed certificates get a subject; the three rows lose their positive proof, which the RFC decides, so record it in the spec and the ratchet's owner-ruling route with this rule as the reason). Re-read every remaining "Choices for Thomas" through this rule before asking him anything.

- Thomas's rulings that live only in specs are written as `## Design decisions` rows of their pages (ai/rules/documentation.md: an agent writes a stated decision; only changing or removing a row needs him), then each spec citing them gains its `agrees` row: the 2026-11-24 show-bgp rulings (docs/architecture/api/commands.md), the 2026-10-12 client-setting rule and the two 2026-11-24 YANG feature rulings (config/yang-config-design.md), the GR owner decisions Q-3 and Q-7 (guide/graceful-restart.md or core-design.md).
- Journal row `declared-format-contradicts-payload.md` 2026-10-13 flips to `fixed: 037d7adeec`; docs/architecture/web-interface.md "YANG Schema Integration" gains `TypeUint64`.
- Revisers for these later REFUSEs: show-bgp-rib-best-row-top-level-fields (digest cc577ea6a785: census cut off at 150 lines, `| fill` ordering left out, only 2 of 5 render entries covered, ruling not on a page); typed-identity-keys (digest 9ebdfbe0ca54: rr walks deleted by 639ee524cb, second raw-text duplicate check in the CLI validator `checkDuplicateRemoteIPs`, `dynamic` placeholder, AC-6 untested outcomes).
- review-typed-config-decode reworked 0ce473948d: judge owed.
- config-yang-accepted-input-correctness designed, uncommitted (classifier): judge owed; one `departs` row (syntax.md "Entries written under one key"); new AC-17 (`config false` never read by the schema build, so state nodes look writable; this also makes spec-bgp-rib-state-subtree-has-no-producer's "refused as read-only" claim true).
- show-bgp-operators-over-identity-keyed-rows: REFUSE (digest cb3a7099df1b): census misses `show plugin declarations` (`declarationRow.Commands` returns `identity-key`) and the shell writer in test/plugin/plugin-conformance-declare.ci; its "Before" example shows the sibling's post-change row, not today's `name` key; docs/architecture/api/ipc_protocol.md ("validates the three fields") missing from the doc checklist. A-1 and A-2 hold. Needs a fresh reviser.
- config-yang-rpc-mandatory-defaults designed 8af815ac9d (live defect is the process protocol: `DecodeEngineOperationInput` leaves an absent mandatory field at zero, e.g. `source-lease` `peer-owner` decodes as 0); judge owed. It owns rpc `must`/`when` evaluation (AC-14) on input AND output; align spec-config-yang-when-unique-choice before either is judged: its AC-11 says Ze "validates no rpc output", and its evaluator (D-2, "the lowered tree") must accept an operation instance.
- config-verify-rejects-unknown-keys: REFUSE (digest ed04b48d8940): ExaBGP keywords on route lines that exabgp.yang does not declare (`route-distinguisher`, `aigp`, accepted by ExaBGP 5.0 and main) would be called "unknown field": census the keywords ExaBGP 4.2/5.0/6.0 accept per inline-list and flex node, and translate `route-distinguisher` (ExaBGP compatibility is agreed work); editor writers (`CreateEntry` via `CanonicalEditPath`) refuse with no closest key; AC-7 keeps a silent-ish freeform drop with a warning that names no fix; AC-9 misses three test comments and spec-improve-0-umbrella naming the deleted functions. Needs a fresh reviser.
- bmp-late-attach-and-forked cleaned 37a89010c4 (one design throughout; `| open` authorization = `authorizeLiveDetailPeers` plus the plugin's `bgp:state` delivery edges): judge owed.
- single-owner-reload-reconcile-4 reworked 0e8d397286 (reuses the editor's `load` all-or-nothing batch; new AC-5: a failed parent-dir sync after rename leaves the in-memory candidate behind the file, on every editor write path): judge owed.
- peer-deactivate-and-bulk-route-purge designed d3a0c2a078 (also fixes docs/guide/config-deactivate.md): judge owed after the split. Its C-1 (bulk purge here or split) is decided by ai/META-DECISIONS.md, not a question: the purge works correctly today and the bulk form only saves work, so per the release-scope rule it moves to a spec under plan/post-release/ (AC-12..AC-16, option A tests and census rows, the rib/ribevents/bmp/flowexport/redistribute subsystems), and this spec closes on the defects.
- config-yang-list-key-leaf-list reworked 97441fadda after its REFUSE (write paths classified; canonical comparison per RFC 7950 Section 9 type; marker invariant for deactivated repeats; API commit path covered; hard order after validation-walks): fresh judge owed. It records that RFC 6991 address canonical forms (`2001:db8::1` vs `2001:DB8::1`) are unified neither in leaf-list members nor list keys, with no owning spec: home it.
- bgp-link-local-only-next-hop repaired e7cb93cf9a (7 section `departs` rows, presented): judge owed; one choice in the spec (a peer whose `session link-local` is invalid at `ze start`: run without capability 77 (rec) or hold the peer).
- single-owner-reload-reconcile-1 converted 7bd780d4cc (new AC-5 exempts VPP-gated participants per the VPP post-release row): two follow-ups before judging: track the `vpp`/`fib-vpp` reload conformance fixtures and the later removal of the exemption in `plan/post-release/features/spec-vpp-reload-conformance.md` (`spec-finish-vpp-stub` closed the stub emulator prerequisite; `reconcile-1` Work Not Done points there); and split Phase 3 (fixtures for 75 participant packages, 264 derived pages) into child specs grouped by door, per ai/META-DECISIONS.md.
- bgp-graceful-restart-rfc-defects-1-deferral-forwarding redesigned 5ed5496a99 (retained routes in a private file beside `database.lock`, named by the restart marker; kernel `boot_id` binding; written only on a marker-arming stop): judge owed. The parent's reviser must (a) say the child owns AC-1..AC-8, not AC-1..AC-6, and (b) take a defect in its own subject: `consumeGRMarker` sets `ForwardingPreserved` (the F bit) from the new start's config alone, so after a reboot or a restore that flips `flush-on-stop` Ze advertises F=1 with an empty kernel table, against RFC 4724 Section 4.1 ("only if the forwarding state has indeed been preserved"); the child's boot-identity check gives the answer.
- network-services-one-off-defects revised 557c3011ee with a new `standards/rfc/short/rfc6891.md` (enrolled, 42 rows): judge owed. Its AC-9 owes tests or annotations for 15 RFC 6891 rows that `./le rfc check` reports as untested (a known red named in the commit). Pass to the child network-services-1: after ENOBUFS its AC-8 resync must emit `interface:created` (and `interface:up` when up) for every link not announced before the overflow.
- daemon-runtime-one-off-defects-3 converted a977d378af; plugin panic recovery (its item 2) moved to plan/post-release/features/spec-fault-investigation-0-umbrella.md (child 4, new AC-24). That post-release spec was `ready`, so the added scope voids its approval: it needs its 49 missing decision verdicts, a judge, then Thomas's re-approval (post-release, not urgent). Repoint row 32 of the daemon umbrella (`unguarded-goroutine-kills-the-process`) to that spec.
- plugin-event-bus-across-the-process-boundary reworked 552d9db8d6 after its REFUSE (subscribe verdict through the existing `subscribe-events`, no ReadyInput change; redistribute converted to envelopes; new AC-12..AC-16): fresh judge owed.
- rfc4861-ze-owned-must-gaps reworked 2c73e16d12 after its REFUSE (VRRP serves valid groups at start and leaves refused groups down with a doctor report; claims RFC4861-6.1.1-1 and 6.2.6-1; widened to gate the PPP subscriber RA sender on forwarding, AC-11): fresh judge owed. Its Work Not Done names plan/post-release/features/spec-pppoe-vpp-dataplane.md for the VPP subscriber carrier's forwarding answer; that spec is `in-progress` under another owner, so coordinate before amending it. RFC4861-6.2.5-1 (Router flag of VRRP unsolicited NAs with forwarding off, reconcile with RFC 9568 6.4.1-6.4.3) has no owning spec: home it.
- one-owner-per-domain-fact split in 4f7ffdb161: two new P1 SKELETONS need design (plan/release/fixes/spec-one-owner-per-domain-fact-1-bgp.md, ...-2-non-bgp.md) and one post-release tooling child; the umbrella now holds only pointers, so remove it with `./le commit create ... remove` after repointing its citations (no scope is dropped: every AC and row has an owner). Two rows held in -1-bgp belong to typed-identity-keys (role `configuredPeerKeys`) and wire-or-delete (`Session.SendAnnounce`): move them when those specs are next edited.
- **Cross-spec conflict to settle before any of them is judged again:** a container written in two blocks with an entry under a held key. accepted-input AC-16 REFUSES it; editor-refusal AC-13 has the later block's inline route REPLACE the one it repeats; update-block-name R-4 carries its own merge change. One spec owns the rule and the other two cite it. Refusal follows the in-one-block rule (a second entry under a held key is already refused) and the 2026-12-05 syntax.md row; decide from those, then align all three.
- show-bgp-one-name-for-the-peer-address reworked 43338f866c (text state line gains `name <name>`; census widened; AC-13..AC-18): fresh judge owed.
- single-owner-reload-reconcile-2 converted 0a271b8b4d, VPP ACs moved to `spec-dhcpv6-dad-on-vpp` (landed): judge owed; the umbrella's children table, row routing and AC-2 still count those items and journal row 2026-10-17: repoint them.
- daemon-runtime-one-off-defects-2 converted f30c8af396, but its sorted-key fill undoes the guard that an absent order is never invented (`TreeFromPluginMap` doc, transaction-protocol.md "4. Stream Events", `TestTreeFromPluginMapDoesNotInventOrder`). Rework it to the author's option B (fix the producer: `peerEntryOrder` covers every peer, `writePeerList` always writes `@peer`; add the bgp reactor subsystem). This follows from how the design fits, so it is not a question for Thomas. Check first whether `peerEntryOrder` reading only `[]string` (not `[]any`) is the real cause.

## Next step

A fresh session reads this file, runs the state check above, collects what the running agents landed, launches judges for every spec at the judge line, revisers for every REFUSE, landers for drafts, and wave 3. It then presents the approved designs to Thomas.
