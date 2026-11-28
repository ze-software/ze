# Handover: first-release scope, BGP and BMP evidence (2026-11-28)

Thomas set the first-release scope in this session: BGP and BMP are brought to
Supported, every other capability ships Experimental (fleet management
included), and work runs core, BGP, BMP, then L2TP, IS-IS, VRRP
(ai/META-DECISIONS-SITUATIONAL.md, "Release scope and spec planning",
commit af4447482d). The session passed its context budget; this file carries
everything still open.

## Landed

| Commit | What |
|--------|------|
| af4447482d | Scope rule; fleet management no longer a first-release feature |
| 5c7ecc97d5 .. 622ad8f71a | 55 Experimental specs moved from plan/release/ to plan/post-release/features/ (Priority P3), citers updated |
| c984957e5d | bmp-frr checker read a file nothing wrote; collector and checker now share one status path, collector gets a listener readiness probe |
| 6a871162af | bmp-locrib-pmacct needle matched an older pmacct; now matches pmacct v1.8.0 |
| ce54be25a7 | First recorded green BMP delivery run (features/runs/bmp-delivery.json) |

## Open, in priority order

1. **BGP selects nothing without `connected { }` (release blocker, fix written, not committed).**
   Thomas chose option A: bgp-rib resolves next hops against directly connected
   networks without the operator writing `connected { }`, loading the connected
   source as its own registration's dependency, shown as implied.
   Uncommitted files: internal/component/bgp/plugins/rib/register.go,
   register_connected_linux.go, register_connected_other.go,
   internal/plugins/connected/register.go (comment),
   internal/component/plugin/all/bgp_rib_connected_test.go,
   docs/architecture/route-selection.md (new Design decisions row),
   docs/guide/redistribution.md, docs/architecture/plugin/plugin-relationships.md,
   docs/architecture/bgp/interface-event-reactions.md,
   plan/records/ruling-bgp-rib-loads-connected.md; draft test
   test/draft/plugin/bgp-rib-next-hop-connected-implied.ci (untracked).
   Evidence so far: show-rib-under-frr-load red at HEAD ("0 rows, expected 50"),
   green with the fix (Mac docker). bgp-addpath-best-path-pmacct moved from
   assertion 2 to a new red at assertion 15 (Loc-RIB winner from 172.30.0.9).
   Unit reds seen with the fix, cause not yet compared against HEAD:
   plugin/all TestPositionalListOrderChangesInFullBuild, bgp/plugins/rib
   TestRFC8212SourcePolicyRIBWriteRefusedFailsPhase (apply and abort).
   Open design points to put to Thomas before commit: the edge is Linux-only
   (interface refuses boot off Linux with no backend); every Linux bgp-rib
   daemon now also starts connected, interface, sysctl and policy; 59 .ci files
   carry 127.x next hops that now resolve; removing a written connected block at
   reload stops it although bgp-rib depends on it; | implied does not list it
   when bgp-rib is a written bus endpoint; the ruling record and the Design
   decisions row wording need his confirmation.
2. **Route-server quiesce failure (possible Ze defect).** On the server at
   e722c67e0f, test/plugin/role-incoming-open-isolation-forked.ci failed once in
   a feature run after passing earlier: "ZE-OBSERVER-FAIL: observer quiesce:
   quiesce failed for: plugin-event-delivery ... Plugin rs did not finish",
   after bgp.rs "original source native departure remains owed ... outbound work
   belongs to a retired session". Diagnosed (read, not yet reproduced): a Ze
   defect in bgp-rs. When a destination client drops just before a source, the
   departure withdrawal is refused by the engine and bgp-rs records it as an
   unknown output that nothing ever clears (rs.unknownOutputs in
   rs/source_lifetime.go; joinedOutputError recognises only two typed errors),
   so settlement fails at quiesce and the stale entry gates later source work
   until restart. Owned by AC-15 of
   plan/release/fixes/spec-bgp-one-off-defects-2-bgp-plugins.md and journal row
   2026-11-20 in plan/journal/definite-non-delivery-kept-as-unknown-outcome.md;
   AC-15 needs this test added as a carrier and its fix plan amended (drop
   entries whose target is no longer live, at session down and at settlement).
   Measure first on Linux: ./le test bgp plugin --count 20
   role-incoming-open-isolation-forked, and the same for
   role-incoming-open-isolation.
3. **Lab docker run deadline.** `docker run -d` hit its 60s bound twice on the
   idle server (bgp-med-ibgp-ordinary-post-selection-removal-gobgp,
   bgp-routes-from-bird); a rerun of the first passed. dockerRunTimeout in
   internal/le/interoplab/docker.go exists to catch a wedged daemon; each
   scenario builds a fresh ze image. Measure the start time, then size the bound.
4. **Record BGP evidence.** All 18 BGP .ci and all 10 counted BGP interop
   scenarios passed at e722c67e0f in separate runs; no whole run is recorded.
   Rerun ./le feature run feature bgp-protocol after item 1 lands. The Mac
   cannot: its arm64 runtime kernel build needs 40G free on ~/.colima (22.5G).
   The server has a detached evidence worktree at
   ~/Code/github.com/ze-software/ze/main/.claude/worktrees/bgp-bmp-evidence;
   remove it with git worktree remove and git worktree prune --expire now when
   done.
5. **15 specs that would not move** (hooks judged the moved file as a new
   design). Thomas chose to teach the hooks to recognise a plain move. A hook
   agent was editing internal/le/hookruntime (specrelocation.go and others) at
   handoff. It finished: the rule is specstatus.Relocated
   (internal/le/spec/status/relocation.go), used by the pre-write hooks
   (internal/le/hookruntime/specrelocation.go and the gates in writeedit.go,
   specdoors.go, specmechanisms.go, specready.go, lifecycle.go), by
   validate-spec, and by the commit gate (internal/le/commit/specmechanisms.go,
   which held its own byte-identical copy of the judgement). Also changed:
   specstatus.go, specpath.go (ReferenceExpression moved there), speccitation.go,
   docs/contributing/spec-workflow.md, .claude/hooks/README.md,
   plan/learned/HOOK-FRICTION.md, plus new tests. Uncommitted and untested.
   Owed, in order: ./le test unit pkg path for ./internal/le/spec/status/,
   ./internal/le/spec/path/, ./internal/le/spec/citation/,
   ./internal/le/hookruntime/, ./internal/le/commit/; ./le ai hooks unit; scoped
   lint on those packages; ./le doc index update then ./le doc check all. Then
   commit, and retry the stuck moves (hooks run le built from HEAD, so only
   after the commit). Open points: the "no section is exempt" wording in
   ai/META-DECISIONS.md and the gate points need the relocation exception
   stated (owner rule text, show Thomas the wording); writeSpecWIP is not
   exempt; relative citations are not recognised. Stuck specs: doctor-coverage-13-routing-protocols,
   rfc-evidence-deferred-unbootable-suite-musts, network-services-3-ldp-rsvpte-defects,
   rsvp-refresh-timing, rsvp-routing-and-interface-integration,
   rsvp-message-validation, ike-eap-one-off-defects, ipsec-remote-access,
   ipsec-esp-dual-form-receive, ipsec-rfc9190,
   rfcgate-1b-rfc7296-pilot-deferred-eap-identifier,
   l2tp-proxied-pap-interop-and-identity,
   pppoe-subscribers-produce-no-accounting-or-telemetry,
   rfc5176-remaining-defect-classes, rfcgate-2-deferred-unrun-interop-trees.
   Skipped because other sessions were editing them: vrrp-owner-arp-rfc-defects,
   network-services-2-firewall-policyroute-defects. About 20 citations stayed
   stale for the same hook reason (spec-daemon-drain-before-stop,
   spec-rsvp-routing-and-interface-integration, spec-mpls-9-rsvp-te-one-to-one-backup,
   spec-liveness-event-tears-down-bgp-peer, spec-runtime-drain-and-undrain,
   spec-firewall-dnssec-membership-validation, spec-typed-identity-keys,
   spec-ipsec-11-mobike), plus rfc/short/rfc4301.md and rfc/audit/rfc4301/
   rows whose judge hashes depend on the text. Procedure and per-spec notes:
   tmp/session/2026-11-28-141208/scratch/experimental-move-handoff.md.
6. **BMP to Supported.** Remaining: 4 open specs (bmp-late-attach-and-forked,
   bmp-locrib-dump-end-of-rib-before-routes, bmp-sflow-export-rfc-defects,
   bgp-one-off-defects-2-bgp-plugins), a journal re-review
   (help-text-describes-superseded-behaviour row 2026-11-10), and the missing
   test/plugin/bmp-slow-collector-reset.ci. Two small findings belong to
   bmp-locrib-dump-end-of-rib-before-routes: a false "could not deliver" WARN at
   every start with loc-rib on, and test/plugin/bmp-locrib.ci accepting the
   End-of-RIB as its route (it proves no Loc-RIB route).
7. **Tooling trap.** Right after a commit, ./le served the previous build while
   publishing the new one, so a run tested old code (seen twice). Running
   ./le help first avoided it. Needs a journal row under the spec that owns the
   launcher.
