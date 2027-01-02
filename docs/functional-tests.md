# Ze Functional Test System

## Overview

Functional tests exercise release-gate behavior across BGP wire encoding and decoding, plugin behavior, config parsing, reloads, UI/editor flows, managed config, L2TP, firewall, policy routing, LDP, RSVP-TE, IS-IS, OSPF, OSPFv3, BFD, the DHCP server, VRRP, web UI, and install flows.

> For how the runner schedules and executes tests (the three execution engines, concurrency, reporting) and the web `.wb` test format, see [`architecture/testing/runner-architecture.md`](architecture/testing/runner-architecture.md).

```bash
# Quick start
./le test functional gating             # Run all release-gate suites
./le test functional preview             # Which suites a gating run would start, and why
./le test functional encode             # Encoding tests only
./le test functional plugin             # Plugin tests only
./le test functional reload             # Reload tests only
```

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| In Ze mode, a migration allowance requires the declared diagnostic in the refused migration process’s stderr, and a wire allowance requires the mock to complete the fixture. | internal/test/cli/cmd_exabgp_old.go judgeExaBGPAllowed, internal/test/cli/cmd_exabgp.go migrateExaBGPConfig, internal/test/cli/cmd_exabgp_old_test.go TestExaBGPAllowedDiagnosticCannotExcuseLaterWireFailure | verified: the runner checks the migration refusal and its stderr substring or a successful wire verdict. The regression puts that diagnostic in a later wire failure and requires the runner to report the failure. | 2026-11-30 |

## Release Gate Coverage

The stage list is **not reproduced here**. It lives in `stagesForMode`
(`internal/le/verify/engine/stages.go`) and nowhere else. Each shard of
`.github/workflows/verify.yml` reads that same list through
`./le verify list full`, so a gate absent from the Go table runs
nowhere and a gate added to it needs no duplicate list in this page. Run
`./le verify list full` to read the current full-mode list.

An earlier version of this paragraph enumerated the stages and went eight
stages out of date. Keep the producer in Go and the prose at this level.

Broadly, Thomas's release check, `./le verify current`, runs the static gates first, then
`./le verify deps vulnerability` before unit, functional, and ExaBGP stages.
Its fast form, `./le verify current fast`, is Thomas's release check too and substitutes changed-only lint and unit
stages. Both modes run the same vulnerability scan. It needs network access to
the live Go vulnerability database. `TestStagesForModeBranchesAgree` and
`TestStagesForModeMatchesGolden` in `internal/le/verify/engine` pin the two lists.

Both modes use the shared admission code in `internal/le/job`. A verify run continues across top-level stage
failures and writes:

Each run writes its artifacts into its OWN directory, `tmp/verify/<mode>-<random>/`
(`os.MkdirTemp` in `runMode`), so two sessions that verify at the same time never
overwrite each other's stage logs. The `run-dir` key in the failure index names
the directory. Nothing removes old run directories. Each stage log is written the
moment its stage ends, which is what `./le verify reds` reads while a run is in
flight, and a run holding a job slot copies each finished stage to the slot's
progress log, which a waiting session follows. The documented paths below are
COPIES, written whole to a temporary file and renamed into place when the run
ends (`atomicWrite`), so a reader never meets a half-written one and the newest
run to end owns each path. A worktree run copies its certificate, manifest and
failure index to the checkout before the worktree is removed, and on a red run
rewrites the index's log paths to the saved copy under
`tmp/verify-worktree-logs/<name>/`.
<!-- source: internal/le/verify/engine/run.go -- runMode -->
<!-- source: internal/le/verify/engine/artifacts.go -- writeRunArtifacts, PublishFailureIndex -->
<!-- source: internal/le/verify/engine/status.go -- atomicWrite, CopyCertificate -->

| Artifact | Purpose |
|----------|---------|
| `tmp/verify/<mode>-<random>/` | One run's own artifacts: the combined log, the stage logs, and the failure index |
| `tmp/ze-verify.log` | Combined log of the newest run |
| `tmp/verify/<mode>-<random>/<nn>-<stage>.log` | Full log for one stage of that run. The failure index names it in `detail-log` |
| `tmp/ze-verify-failures.log` | Compact failure index to read first |
| `tmp/ze-verify-failures.json` | Machine-readable failure routing index |
| `tmp/ze-verify-full.json` | The same index, written by the FULL mode only, so the newest full run's index survives a cheaper run: a `./le verify current fast` run that Thomas starts elsewhere republishes the shared path. It is kept for a reader; no gate and no commit step reads it, since a red never refuses a commit (`docs/contributing/committing.md`, "The keywords") |
| `tmp/ze-verify.status` | Freshness fingerprint for the last run |
| `tmp/ze-verify-stage-times.tsv` | One line per reached stage of every run, appended at the checkout; the next uncut run orders its stages from it (`docs/contributing/running-commands.md`, "Stage times, and stopping at the first red") |
| `tmp/ze-verify-manifest.txt` | One fingerprint per path that differs from `HEAD`, so a session can ask about its own file list rather than the whole tree |

Several sessions share this checkout, so a whole-tree answer is STALE almost
always, and almost always for somebody else's file. What the scoped answer
covers, and the four conditions it never widens, is
[`docs/architecture/testing/verify-freshness-scope.md`](architecture/testing/verify-freshness-scope.md).

A scoped run also judges fewer Staticcheck matrix rows.
`./le go staticcheck check` derives one row per feature tag in
`feature-gates.txt` plus `all_features` and `core_only`, 38 rows today, and each
row is a full-module analysis. `scopeFeatureMatrix`
(`internal/le/go/staticcheck.Answer`) keeps a row when it omits no tag
or omits a tag the change reached, so a change local to `ze_ssh` judges 3 rows
rather than 38. `all_features` and `core_only` judge the combinations Ze ships
and are never subtracted. Running the target on its own, with
`ZE_VERIFY_SCOPE_TAGS` unset, judges every row.

Those rows are also CUT across six stages, `check part 1 of 6` through
`check part 6 of 6`. `Matrix.Part` deals them round robin, so each row is judged
by one piece and CI runs the six pieces on six shards. The rules, the four
inputs that widen the scope back to 38, and the measured cost are
[`architecture/testing/verify-freshness-scope.md`](architecture/testing/verify-freshness-scope.md).

Suite selection is scoped by the SUITE MAP. `go list -deps ./cmd/ze` links 562
of the module's 646 packages, so no static signal attributes a `.ci` file to a
package: the map is derived instead, by observing which packages each suite
reaches when it runs.

`selectSuites` (`internal/le/test/functional/suitemap.go`) reads
`tmp/ze-suite-map.json` and intersects it with the change set. A suite runs when
the map records it as reaching a changed package, and it also runs when the map
does not name it at all. Every route that cannot answer widens to every suite:
an absent or malformed map, a package the map never recorded, a package a commit
has touched since the recording, and a change-set selector that refused the
checkout. The full rule and the reason for each branch are
[`architecture/testing/verify-freshness-scope.md`](architecture/testing/verify-freshness-scope.md).
<!-- source: internal/le/test/functional/suitemap.go -- suiteMap, selectSuites, suitesFor -->

`./le test functional preview` prints the run list a gating run would start for this
checkout, and runs nothing. It names the suites that run, the suites the map
ruled out, and the suites `ZE_SKIP_SUITES` left out, and it says which package
it could not answer for when the run widened.
<!-- source: internal/le/test/functional/actions.go -- previewVerb -->

A gating run under `ZE_COVER=1` writes that artifact and runs every suite
whatever the map says. Only a full gating run may publish, so a narrowed
recording run never refreshes the map. Each suite records into
its own `GOCOVERDIR`, and `reduceCoverage` (`internal/le/test/functional/run.go`)
reduces the directory to the packages that suite REACHED: a package it covered
outside `register.go` and outside every `func init()` body. A suite that records
nothing is left OUT of the map, so the next reader knows nothing about it and
runs it. Only a run that ran every gating suite publishes, so neither
`./le test functional encode` nor a run under `ZE_SKIP_SUITES` writes a map naming
the few suites it happened to run.
<!-- source: internal/le/test/functional/reach.go -- reachedPackages, packagesInProfile -->
<!-- source: internal/le/test/functional/suitemap.go -- suiteRecording, publish -->

`ZE_SKIP_SUITES` outranks the map, and the closing report names each suite it
left out.

The functional test target runs 28 suites: encode, plugin, parse, decode, reload,
ui, editor, managed, l2tp, firewall, policy, ipsec, ldp, rsvpte, isis, ospf, ospfv3,
web, installer, appliance, l2tp-wire, isis-wire, ospf-wire, runner, bfd, dhcp, vrrp,
smoke.

`./le repo check` is a fast (~0.2s) post-verify check that catches recurring
implementation mistakes: stale source anchors, line-number anchors, unwired
exported symbols, and incomplete spec AC tables. Run it after the scoped tests
of what you changed pass, before presenting work as complete.
<!-- source: internal/le/verify/engine/stages.go -- StagesForMode -->
<!-- source: internal/le/verify/deps/actions.go -- Actions -->
<!-- source: internal/le/repo/actions.go -- Answer -->
<!-- source: internal/le/verify/engine/run.go -- RunMode, RunPart -->
<!-- source: internal/le/job/answer.go -- Answer -->
<!-- source: internal/le/verify/status/answer.go -- Answer -->
<!-- source: internal/le/go/staticcheck/actions.go -- Answer -->
<!-- source: internal/le/test/functional/actions.go -- Answer -->
<!-- source: internal/le/test/functional/suites.go -- Gating, Suites -->

The following shipped test suites are **not in the default release gate** and
must be run manually:

| Suite | Runner | Why not gated |
|-------|--------|---------------|
| Static routes | `./le test functional static` | Separate route-installation fixture |
| Traffic control | `./le test functional traffic` | Requires traffic-control platform support |
| Flow export | `./le test functional flow-export` | Requires Linux packet-sampling support for release evidence |
| VPP | `./le test functional vpp` | Uses the Go VPP stub in `internal/test/vppstub/` (wrapped by `internal/test/cli/cmd_vpp_stub.go`) |
| PPPoE | `./le test functional pppoe` | Discovery/data-plane tests retain the PPPoE runner's netns/runtime-kernel requirements; use `./le test qemu pppoe` for that evidence |
| L2TP wire | `./le test functional l2tp-wire` | Wire-level fixture separate from release-gate L2TP daemon scenarios |
| OSPFv2 wire | `./le test functional ospf-wire` | Wire-level codec fixture separate from release-gate OSPF runtime scenarios |
| IS-IS wire | `./le test functional isis-wire` | Wire-level codec fixture separate from release-gate IS-IS runtime scenarios |
| BGP interop | `./le test integration interop` (`INTEROP_SCENARIO=<name>` for one) | Requires Docker peer daemons and image builds. The runner fails when Docker is unavailable |
| IPsec interop | `IPSEC_INTEROP_SCENARIO=<name> ./le test integration interop-ipsec` | Requires Docker and Linux XFRM; strongSwan receives `NET_ADMIN`, with additional network-sysctl access for scenarios that need it. <!-- source: internal/le/interoplab/ipsec/ipsec.go -- prepareScenario --> |
| Topology interop | `./le test integration interop-topology scenario <name>` (or `TOPOLOGY_INTEROP_SCENARIO=<name>`) | Several Ze nodes and any suite's registered images on named VLAN links in one scenario (`docs/architecture/testing/interop.md`, "The topology suite"). Requires Docker, `NET_ADMIN` and, for PPPoE, the host's `/dev/ppp` <!-- source: internal/le/test/integration/gates.go -- interop-topology verb --> |
| RADIUS interop | `RADIUS_INTEROP_SCENARIO=<name> ./le test integration interop-radius` | Ze's admin login against a real FreeRADIUS server at a pinned tag. Requires Docker, and no kernel module: the admin path is a UDP socket and ze's own listeners |
| Live RPKI | `./le test integration live-rpki` | `TestLiveRPKIValidation`, `TestLiveASPAValidation` and `TestLiveRTRv2DowngradeToV1` (tag `live`) against a real stayrtr started through `labtest.Start`: Cloudflare's public RPKI data, and a synthetic ASPA set the test serves. Needs Docker and internet access. The verb sets `ZE_REQUIRE_DOCKER=1`, so an absent Docker or an unpullable image fails; run ad hoc with `go test -tags live`, either skips |
| Docker peers | `./le test integration docker-peers` | Every package test tagged `docker`: a real server started through `labtest.Start`, with `ZE_REQUIRE_DOCKER=1`. Includes `TestRegistryInteropDistribution` (CNCF Distribution `v3.1.4` and the runnable `hello` fixture container) and `TestRegistryInteropRedis` (seeded from `cache/container-seed/redis`). The `live`-tagged `TestRegistryLivePublicPull` runs ad hoc with `-tags "... live"` against `hello.pin` or `redis.pin`. Needs Docker and no Ze kernel |
| Chaos web | `./le test functional web` | Browser and dashboard scenarios |
| Fleet review web | `./le test functional fleet-web` | Builds isolated `ze` (`ze_fleet_ui,ze_fleet_ui_sample` and `ze_fleet_ui` without the sample) and `le`, runs the `fleet-` `.wb` cases against both builds (`option=needs-build-tag:value=ze_fleet_ui`), runs `TestFleetPagesNarrowAndKeyboard` (`integration ze_fleet_ui ze_fleet_ui_sample`), and runs the real-build `-race` tagged Go tests of `./cmd/ze/hub/` (`TestDevicesCardAgreesWithFleetHealth`, `TestFleetPages*`, `TestTreeView*`, `TestBuildTag_FleetUI_Present`) <!-- source: internal/le/test/functional/fleetweb.go -- runFleetWeb, fleetWebCommands --> <!-- source: internal/test/runner/build_tags.go -- developmentBuildTags, DUTAdmission --> <!-- test: internal/le/test/functional/fleetweb_test.go TestRunFleetWebBuildsSampleAndRealAndRunsBoth, TestRunFleetWebRealBuildHubGoFailureNamesRerun --> |

Every suite action routes through `internal/le/job`, which runs it now,
queues it behind a heavy job already in flight, or attaches it to an equivalent
run. `./le test functional <suite>` runs that suite's declared full population;
extra words select more suite actions, not individual tests. For one test,
queue the native runner instead:
`./le job run label <label> command bin/le test runner <exact-test-name>`.
For a BGP suite the native form is
`./le job run label <label> command bin/le test bgp <suite> <exact-test-name>`.
Use the command in the suite inventory below, not the functional action name,
before adding a runner selector.
<!-- source: internal/le/test/functional/actions.go -- suiteRunner, Answer -->
<!-- source: internal/le/test/functional/suites.go -- Suite.Command, Suites -->
<!-- source: internal/test/runner/selection.go -- Select -->

Thomas runs clean release-candidate evidence with `./le verify evidence release-candidate`.
The action refuses a dirty worktree, clones the repository into an ephemeral
Docker container, mirrors the CI dependency setup, and runs
`./le verify current` there.

`ze-deployment-*` targets are deployment-grade external evidence. Some use
Docker because the local runner needs a Linux system service; Docker-specific
targets say so in the target name.

Real VPP daemon evidence is separate from the stub-backed VPP functional suite.
`./le test deployment vpp` starts VPP in a Docker container with `NET_ADMIN`,
`/dev/net/tun`, and `/dev/vhost-net`, never `--privileged`. It adds `SYS_ADMIN`
only for netns-backed scenarios (`firewall-nat44`, `firewall-links-wait`,
`firewall-limit-rate`, and `ipsec-vpp-tunnel`). The suite proves `fib-vpp` FIB
updates, traffic policers, the IKE VPP backend, NAT44-ED (`firewall-nat44`),
firewall link-hold (`firewall-links-wait`), `limit-rate`
(`firewall-limit-rate`), and end-to-end VPP IPsec tunnels (`ipsec-vpp-tunnel`).

- `firewall-links-wait` drives a continuous 1 ms denied+permitted UDP sender
  across VPP veth/AF_PACKET links to prove zero denied packets across boot
  (with and without `snat`), commits enabling VPP or adding `firewall backend
  vpp`, adding a third link (with and without new rules and under concurrent
  BGP FlowSpec churn), killing VPP with `SIGKILL` (verifying the VPP link and
  Linux LCP TAP stay down during wait), adding IPIP/GRE/WireGuard tunnels whose
  far ends already send, external VPP commits keeping the same PID while
  removing `limit-rate` or removing `firewall` (and leaving no `ze-hold/deny`
  ACL), committing a link with IPv4 and IPv6 BGP sessions while the link is
  down, and OSPF reporting its interface down only after a firewall refusal,
  plus an unprotected control confirming the same sender delivers denied packets
  when no ACL is bound.
- `firewall-links-wait-pppoe` (default 17-scenario suite) exercises 1 and 100
  concurrent PPPoE subscribers sending from PPP-up and records the maximum
  PPP-up to first-permitted latency.
- `ipsec-vpp-tunnel` (opt-in, omitted from default `all` so the 17 default
  scenarios stay pure-VPP on stock Linux). Select it with `./le test deployment
  vpp scenario ipsec-vpp-tunnel`. It probes Linux IPsec kernel capabilities
  (`ipsec`, `ipsec-esp-*`, `ipsec-transform-*`) at pre-flight and needs Ze's
  `XFRMA_ZE_CAPS` runtime kernel. It runs two unmodified `ze` daemons in the
  single VPP v26.06 container: Ze #1 (`vpn ipsec backend vpp`, `interface tap52`)
  in root netns, which starts VPP itself, and Ze #2 (`vpn ipsec backend kernel`) in
  `ipsec-peer`. It proves
  real IKEv2 negotiation, VPP-only SA install with zero default-netns XFRM
  state, 5/5 encrypted ICMP echoes across VPP and Linux XFRM, and live `show vpn
  ipsec` and `show vpn ipsec dataplane sa/policy/drift` readback. Then it proves that
  VPP keeps nothing of the tunnel after a commit deletes the peer, nothing of IPsec
  after a commit deletes `vpn ipsec`, and that VPP ends with Ze #1.
- `ipsec-wireguard-vpp-memory` (opt-in) runs a `ze` that carries VPP and starts it
  from memory, in a container without a file of VPP. It sends packets both ways
  through an IPsec and a WireGuard tunnel, then kills `ze` under traffic. It needs
  IPsec, WireGuard and `XFRMA_ZE_CAPS` in the host's kernel.
- `vpp-memory-without-readlink` (opt-in) starts VPP from memory with a library that
  leaves `readlink` unanswered. VPP then has no crypto engine, and `ze` must refuse it.
  Both are described in [interop.md](architecture/testing/interop.md).
- `firewall-limit-rate` verifies real-VPP `limit-rate` packet traces (ACL
  before policer, NAT after ACL, and records the observed NAT vs policer order
  and `ip4-unicast` feature arc), proves denied floods consume no permitted
  rate, holds later IPv4 fragments and 802.1Q VLAN ID 0 frames on a main
  interface within 10 % of the configured byte rate when offered twice the
  rate, and confirms packets missing every classify table pass unthrottled.
<!-- source: internal/le/test/deployment/vppevidencescenarios.go -- VPPScenarioFirewallLinksWait, VPPScenarioFirewallLinksWaitPPPoE, VPPScenarioFirewallLimitRate -->
<!-- source: internal/le/test/deployment/vppevidencefirewallwait.go -- VPP.runFirewallLinksWait, vppFWWaitConfig, hasFlowSpecPassBetweenCommitParts -->
<!-- source: internal/le/test/deployment/vppevidencefirewallwait_advanced.go -- VPP.checkFWWaitTunnels, VPP.checkFWWaitExternalVPP, VPP.checkFWWaitBGPDualStack, VPP.checkFWWaitOSPFRefusal, VPP.checkFWWaitPPPoE -->
<!-- source: internal/le/test/deployment/vppevidencelimitrate.go -- VPP.runFirewallLimitRate, parseVPPTraceNodes, traceOrderFault, withinRateTolerance -->
<!-- source: internal/le/test/deployment/vppevidenceipsec_tunnel.go -- VPP.runIPsecVPPTunnel, vppIPsecTunnelGWConfig, vppIPsecTunnelPeerConfig -->
<!-- test: internal/le/test/deployment/vppevidencefirewallwait_test.go TestVPPFirewallWaitConfigsAndProbes, TestHasFlowSpecPassBetweenCommitParts, TestVPPTraceAndRateParsers, TestFWWaitCLIParsersAndPPPoELatency -->
<!-- test: internal/le/test/deployment/vppevidenceipsec_tunnel_test.go TestVPPIPsecTunnelScenarioWiringAndCapabilities, TestVPPIPsecTunnelConfigs, TestParseIPsecTunnelShowJSON, TestParseIPsecTunnelDataplaneJSON, TestParseIPsecTunnelVPPAndXFRMOutputs -->

External L2TP peer evidence is separate from the in-tree L2TP fixture suite:
`./le test deployment l2tp` starts Ze and a real `xl2tpd` LAC in a
Docker container that holds `NET_ADMIN` and `/dev/ppp` and never runs
`--privileged`, then proves the control tunnel and incoming-call
session are established. Full PPP/NCP/kernel dataplane peer evidence is a
separate Linux-only target: `./le test deployment l2tp-ppp` creates Ze and
LAC network namespaces joined by a veth underlay, then requires `xl2tpd`,
`pppd`, `ping`, `/dev/ppp`, `iproute2`, and PPPoL2TP kernel support.
`./le test deployment docker-l2tp-ppp` runs a peer-isolated Docker lab with Ze,
a real `xl2tpd`/`pppd` peer, FRR for BGP redistribution, and an independent Go
RADIUS peer. Its four scenarios cover Ze as LNS and initiator, PPP LCP/IPCP,
kernel `pppN` interfaces, dataplane traffic, route redistribution, and RADIUS
accounting attributes. The lab refuses to run a PPP scenario when `/dev/ppp`,
`ip l2tp`, or the `l2tp_ppp`/`pppol2tp` module is missing. A single scenario is
selected with `ZE_L2TP_INTEROP_SCENARIO=<name>`.

`./le test deployment docker-pppoe-accel` runs two PPPoE roles against independent
peers. Ze acts as a client against the Alpine
[accel-ppp](https://accel-ppp.org/) access concentrator, then as an access
concentrator against `pppd` with the `rp-pppoe` plugin. The checkers require
PADI/PADO/PADR/PADS discovery, bidirectional LCP, CHAP-MD5 acceptance and
refusal, IPCP address assignment, kernel `pppN` state, dataplane traffic, and
clean teardown. The Docker form needs host-kernel `/dev/ppp` and `pppoe`
support. `ZE_PPPOE_INTEROP_SCENARIO=<name>` selects one role. See
`docs/labs/pppoe-interop.md`.

`./le test deployment docker-compose` walks the [Docker guide](guide/docker.md)'s
Compose journey with `deploy/docker/compose.yaml` itself. It builds `deploy/docker/Dockerfile`
from the checkout under a run-unique tag (or runs a loaded image given as
`image <reference>`, such as the local tag a loaded preview image was given),
runs `ze init` and
`ze config import` on the project's named volume, starts the daemon, logs in
over SSH with the initialized password, commits `set system log level
warn` in the SSH editor, removes the container with `down`, starts a new one,
and requires the same login, the same SSH host key, a refused wrong password
and the committed value in `show config running`. A pass prints
`DEPLOYMENT-COMPOSE: PASS authenticated edit retained across a new container on
the same persistent volume`. A second Compose file merged over the user's file
changes only what a shared Docker daemon forces: the image reference, the
published ports (SSH on a loopback port the daemon picks, no port 179) and owner
labels on the container, the network and the `ze-data` volume. The project name
is run-unique and starts `ze-compose-`, and teardown removes its containers,
network, volume and built image by name, then lists anything the project label
still names. A run killed before teardown leaves the volume, which holds the
operator's credential hash and the SSH host key, and `./le test integration
clean` never removes a volume. So each run first lists the marked volumes named
`ze-compose-*` that are not its own and judges each one's owner labels with the
check the orphan cleanup applies to every lab resource. A volume whose owner is
proven gone and whose Compose project holds no container is named as an
interrupted run's store, with what it holds and the command that removes it
(`docker volume rm <name>`). Any other, an owner still running, one that cannot
be judged, or a project that still holds a container, may be a proof running
now in another session, whose volume is unmounted between its `down` and its
second `up`: it is named as possibly in use, with no removal command. The
notices are also in the report's `earlier-volumes`. They never fail the run,
and the proof removes nothing it did not create.

Two counterfactuals each MUST answer `DEPLOYMENT-COMPOSE: FAIL` at their own
step, so the action refuses them together. `break-volume` mounts no volume at
the store path, so the store `ze init` wrote goes with its one-off container
and the run fails at `import`. `break-commit` runs the whole journey, but
imports `deploy/docker/ze.conf` again between `down` and the second `up`. An import
over an existing config replaces it as a new active version and leaves the
rest of the store alone, so the credential and host key survive and the run
fails at `second-login`, the persistence assertion: `DEPLOYMENT-COMPOSE: FAIL
(counterfactual: committed change overwritten) second-login: the new container's
running configuration holds system log level = , not the committed warn`.

The live run proves persistence only. Its override drops the published
`179:179`, so the documented port, capability and network settings are proven by
a check of `deploy/docker/compose.yaml` against the Docker guide
(`TestComposeFileMatchesTheDockerGuide`), not by the run.
<!-- source: internal/le/test/deployment/compose.go -- composeProof.steps, overwriteCommit, noticeEarlierVolumes, teardown -->
<!-- source: internal/le/test/deployment/composeaction.go -- refuseCombinedCounterfactuals -->
<!-- source: internal/le/test/deployment/compose_test.go -- TestComposeFileMatchesTheDockerGuide -->
<!-- source: internal/le/interoplab/compose.go -- ComposeOverrideFile, ComposeResidue, ComposeProofVolumes -->
<!-- source: internal/component/config/cli/cmd_import.go -- cmdImportWithStorage -->

`./le test qemu vrrp-keepalived` runs the VRRP interop lab against keepalived
2.3.1 on one L2 segment. Three network namespaces are bridged so a passive
observer can prove the virtual IP moves at layer 2. The action boots Ze's
runtime kernel through the native QEMU harness and uses the shared verified
kernel cache.
Keepalived state is read from its `notify_*` markers and every timing assertion
is measured from tcpdump wire timestamps against fixed acceptance bands, never
from wall clock.

The Linux-only VRRP runtime `.ci` tests carry `option=needs-linux`: they skip on
Darwin and unprivileged Linux, then run inside `./le test qemu all`.

`./le test qemu debian-guest test <TestName>` boots Debian 13 with its own v6.12
kernel. It proves that Ze loads the module `vrf`, and it runs one test of
policy routing or of the nftables firewall there. No workflow runs it. See
[The Debian 13 guest](architecture/testing/qemu-integration.md#the-debian-13-guest).
<!-- source: internal/le/test/qemu/debianguest.go -- runDebianGuestHere -->

### Which pipeline runs each QEMU lab

`.github/workflows/qemu-nightly.yml` invokes the registered `./le test qemu`
actions. `./le test qemu all` covers the Linux functional suites;
`vrrp-keepalived`, `pppoe-accel`, and `pppoe` own their protocol
labs. `TestEveryWorkflowNativeActionExists` checks the other direction: every
`./le` action a workflow names is registered in the Go action tables. Nothing
today refuses a REGISTERED action that no workflow reaches, so a new lab needs
its workflow job added by hand. The full workflow map is
`docs/architecture/testing/ci-workflows.md`.

<!-- source: .github/workflows/qemu-nightly.yml -- protocol-labs, runtime-kernel-labs -->
<!-- source: internal/le/workflowcheck/workflowcheck_test.go -- TestEveryWorkflowNativeActionExists -->

<!-- source: internal/le/test/harnesstool/harnesstool.go -- Answer, SuiteAnswer -->
<!-- source: internal/test/cli/cmd_bgp.go -- chaos-web suite -->
<!-- source: internal/le/verify/evidence/actions.go -- Actions -->
<!-- source: internal/le/test/qemu/actions.go -- Actions -->
<!-- source: internal/le/test/qemu/alltests.go -- allTestsRun -->

---

## Quick Start

```bash
# List available tests with run number, total, one-based id, and name
le test bgp encode --list
le test ui --list

# List only the tests a selection would run
le test bgp plugin --pattern lg- --list

# Run specific tests by id or exact name
le test bgp encode 4 5 6
le test ui 4

# Run all tests
le test bgp encode --all
le test ui --all

# Resume a suite after a timeout or interrupted run
le test bgp plugin --start 42
le test editor --start 42

# Stress test selected tests
le test bgp encode --count 10 1 2

# Run tests under development from test/draft/<suite> instead of test/<suite>
le test bgp plugin --draft --all
```
<!-- source: internal/test/cli/cmd_bgp.go -- zeTestParseRunCLI, zeTestPrintRunUsage -->
<!-- source: internal/test/cli/ci_runner.go -- RunCISubcommand common options -->
<!-- source: internal/test/cli/cmd_editor.go -- cmdEditorMain common options -->

---
## Writing a Test: Draft First

**Never write or iterate on a `.ci` inside `test/<suite>/`.** That directory is
live: every release check Thomas runs over the checkout (`./le verify current`)
runs it, and so does every suite run by other
sessions working on unrelated things, who then have to work out whether your
half-written test is their regression. The same applies to CHANGING an existing
test.

Drafts live in `test/draft/<suite>/`, which is gitignored and skipped by every
repo-wide gate:

```bash
$EDITOR test/draft/plugin/my-test.ci        # 1. write
le test bgp plugin --draft -a               # 2. run only drafts
./le test stress-repro run suite "plugin --draft" test 1 any-failure
mv test/draft/plugin/my-test.ci test/plugin/  # 3. promote when green
le test bgp plugin -a                       # 4. now it is real
```

`--draft` swaps the discovery root; without it you always get the real tests.

**`./le test stress-repro run` builds the `ze` it drives from the working
tree**, unless `ZE_BIN` pins one, so its verdict is about the code in hand and
never about a `bin/ze` some earlier build left behind. It builds the
`ze-fakefilter` test plugin beside that `ze`, as `./le test` does, so a test
that forks `run "ze-fakefilter"` finds it; a `ZE_BIN` you pin needs it beside
it too. A run in which every
finished invocation failed, or none finished, answers exit 2 with no verdict
rather than "not reproduced": nothing passed, so nothing was tested. Pass
`any-failure` when that failure is the reproduction.
<!-- source: internal/le/test/stressrepro/run.go -- run, buildDaemon -->

Each run creates a new capture file under `tmp/stress-repro/`, even when the
selection and timestamp match an earlier run. Its filename has a bounded
readable prefix, a SHA-256 of the complete suite and selector input, and an
exclusive-creation suffix. Long selector lists and names that sanitize to the
same prefix therefore neither exceed the filesystem component limit nor
overwrite earlier evidence. The capture's `argv=` line is a JSON array of the
exact child arguments after the executable, including registered suite options
and quoted selectors containing spaces. Quote a selector inside the `test`
value to keep it one child argument, for example `test "'a selector with spaces'"`.
<!-- source: internal/le/test/stressrepro/run.go -- run, runSlug -->
<!-- source: internal/le/test/stressrepro/process.go -- invocation.argv, realProcessRunner.Invoke -->

**Type the runner's own verb, and read the log rather than the exit code.** Not
every suite sits under `bgp`: `plugin`, `encode`, `decode`, `parse` and `reload`
do, and `ui`, `editor`, `web` and the protocol suites are typed bare, as
`le test ui -a`. `internal/le/test/functional/suites.go` carries the argv for each
one, and it is the only place that answers this. `./le test stress-repro run`
takes the suite's NAME from that table (`suite plugin`, `suite ui`) and runs the
argv the table gives it, so `suite plugin` launches `le test bgp plugin`; words
after the name, such as `--draft`, follow that argv, and a name the table does
not hold is refused with the list of valid ones before any load starts.
PPPoE is registered there as a non-gating suite too:
`suite "pppoe --draft"` launches `le test pppoe --draft`. This does not
override a test's platform or namespace requirements; kernel-dependent PPPoE
tests still need the runtime-kernel QEMU path.

For a kernel-dependent live or draft CI, use the selected guest action inside
Ze's own-system `docker-lab harness` boot:

```text
<GuestBinaryEnvironment> tmp/qemu/linux-<arch>/le test qemu all test test/draft/plugin/<stable-name>.ci stress 80 stress-parallel 4
```

This prepares the selected test's declared namespace and conntrack once, then
reuses stress-repro with the prepared binaries and environment. `stress` takes
1..1000 iterations; `stress-parallel` takes 1..4 workers and defaults to one.
The phase passes only after every requested invocation executed and passed that
one test: skips, empty selections, interrupted or incomplete runs and any child
failure fail the phase. The report and capture retain the exact command and
requested, completed and executed counts. Its checked whole-run budget grows
with the number of batches and the configured invocation timeout; give the host
boot a timeout that covers the complete planned sequence and preparation, as
described in [the QEMU selected-stress contract](architecture/testing/qemu-integration.md#running-one-ci-test-in-a-ze-guest).
<!-- source: internal/le/test/qemu/alltests_stress.go -- allTestsRun.selectedStressPhase -->

A runner given a verb it does not know prints its usage and **exits 0**, so
`le test bgp ui --draft` reads as a pass and runs nothing (`ai/rules/commands.md`). The check is a `--- PASS` or
`VERIFY STEP` line naming your test.
<!-- source: internal/le/test/stressrepro/run.go -- harnessArgs -->

**A `.ci` whose fixture is compiled into `le test` needs `le test` rebuilt, not
just `ze`.** `le test fixture <name>` resolves the name in the binary's own
registry (`internal/test/fixture`, `Register`), so a fixture you added this
session is absent from a stale binary while the daemon under test is current.
`./le test functional <suite>` rebuilds both.
Suite discovery is a non-recursive glob, so the incubator is invisible to it for
free; the six gates that walk `test/` recursively each skip it explicitly, and
`TestDraftDirIsInvisibleToRepoGates` fails if one of them stops. Adding a new
repo-wide `.ci` scanner means skipping `test/draft/` in it and adding a row to
that test.

Nothing in the incubator is gated, so promote early rather than polishing for
days against no accept-only check, no sleep ratchet, and no frame-length
validation. Full contract and workflow: `test/draft/README.md`, or the
`/ze-test` skill.
<!-- source: internal/test/runner/draft_dir.go -- SuiteDir, isDraftPath, DraftDirName -->
<!-- source: internal/test/runner/draft_dir_test.go -- TestDraftDirIsInvisibleToRepoGates ratchet -->

### The DUT's store

A ze DUT runs on an in-memory config store by default. The runner sets
`ze.test.storage=memory` for every process a test starts, and the DUT build
(the `zetest` tag, `cmd/ze/register_store_zetest.go`) then creates an absent
store with `storage.CreateMemory` instead of the live tree on disk, printing
`created memory store (test build)`. A memory store syncs nothing, so a DUT's
start never waits behind another writer on the disk. A store the test seeded
before the DUT (`ze init`, a fixture) exists on disk, so it is opened, never
replaced. A shipped build has no such path: the key is read only under `zetest`.

`ze.test.config.pushed.path` names the boot inbox of such a DUT build, in place of
`/perm/ze/config-pushed.conf`, which a test cannot write. The `.taken` and
`.refused` names follow from it. Only `cmd/ze/register_pushed_path_zetest.go`
registers the key, so a shipped build neither reads it nor lists it.
<!-- source: cmd/ze/register_pushed_path_zetest.go -- testPushedPathKey -->

The key is read only where `ze start <file>` finds no store
(`createAbsentStore`, `cmd/ze/ze_core_start.go`); the runner turns
`ze -:stdin=<block>` into `ze start <path>`, so that form counts. A test
whose ze never gets there (no daemon, `ze start --web-only`, a store `ze init`
seeded first) is unaffected by the choice.

A test that restarts ze in the same work directory, reads the store after the
DUT, or runs `ze data`, `ze init`, an offline `ze config` verb or `ze config
edit` against the DUT's store in another process needs the disk store, and
says so. `ze config edit`
counts because it opens the store by path to find the config name before it
edits over SSH (`cmdEditWithStorage`), so it cannot see a store that lives in
the DUT's memory:

```
option=storage:value=disk
```

`value=memory` states the default; any other value is refused at parse time.
The option line in each file says which tests use the disk.
<!-- source: internal/test/runner/record_dut_store.go -- dutStore, parseOptionStorage, env -->
<!-- source: internal/test/runner/runner_exec.go -- runTest, runOrchestrated -->

The `test/parse` suite is the exception. Its own execution sets neither the
store selector nor the config root on a child, so an absent store there is the
disk store, and `option=storage` is not in its dialect (a parse file that
carries it fails at discovery). A parse `.ci` that seeds the store through a
fixture names the root itself, `option=env:var=ze.config.dir:value=.`, because
the fixture's opener refuses an environment with no root (below).
<!-- source: internal/test/runner/parsing.go -- runOneCommand, ciDirectives -->
<!-- test: test/parse/cli-config-history.ci -->

The store lives under the child's config root, `ze.config.dir`: the test's
work directory, or the daemon's config directory in an orchestrated test. A
child holds that key under one spelling only. `env.Get` reads `ze.config.dir`,
`ze_config_dir` and `ZE_CONFIG_DIR` as one key and prefers a dotted spelling
whatever the order. So the runner removes every earlier spelling before it sets
the root, the store selector and each `option=env` entry. A root inherited from
the developer's shell never reaches any test child (`droppedFromChild`). A `.ci` that declares
`option=env:var=ZE_CONFIG_DIR:value=.` decides as surely as one that spells it
`ze.config.dir`. `ze init` (seed) and `ze start` then resolve the same root.
A step the runner anchors at the repository root (`go`, or an `le` action that
is no harness command) gets a relative root joined to the test's directory, so
`value=.` names the test's directory on every step
(`docs/architecture/testing/ci-format.md`, "A non-harness `le` step runs at the
repository root").
<!-- source: internal/test/runner/record_dut_store.go -- dutEnv, withEntry, anchorRelativeDirectory -->
<!-- source: internal/test/runner/harness_exec.go -- droppedFromChild -->
<!-- source: internal/test/runner/record_dut_store_root_test.go -- TestDUTRootIsOneAcrossSpellings -->

A compiled fixture that seeds or reads the store a ze daemon persists opens
it through one helper (`internal/test/fixture/daemon_store.go`:
`openDaemonStore`, `openDaemonStoreReadOnly`, `openDaemonTree`,
`createDaemonStore`, `createDaemonStorePopulated`). Each takes the daemon's
environment and the directory, except `openDaemonTree`, which takes the
environment and opens the store in the current directory, where every
caller's daemon keeps it. Each refuses three ways before it touches the
disk:

- the environment selects the memory store under any spelling of
  `ze.test.storage`, so the error names `option=storage:value=disk`;
- the environment names no `ze.config.dir`, so the daemon would open the
  operator's store beside its binary;
- the root that environment resolves (`env.LookupIn`, the reading `env.Get`
  makes, so a dotted spelling wins) is another directory.

A fixture that reads the runner's DUT passes its own environment, which the
runner built with `dutEnv`, so every `.ci` reaching such a fixture declares the
disk store, and a missing declaration is a refusal rather than a read of an
absent store. A fixture that starts its own daemon builds that daemon's
environment with `daemonEnvironment(base, root, store)`, which replaces every
spelling of the root and sets or strips the selector: `daemonStoreDisk` for a
daemon whose store the fixture seeds or reads, `daemonStoreMemory` for one
that persists nothing, which keeps its memory isolation and which no opener
accepts. `daemonOverrides(root)` is the disk form as a map, for the builders that
take one (`extra1Environment`, `miscEnvironment`). A fixture that only needs its
daemon or CLI to resolve a root, and reads no store itself, uses
`daemonRootEnvironment(base, root)`, which replaces every spelling of the root
and leaves the selector to the `.ci`. Appending `ZE_CONFIG_DIR=` (or any
spelling of the root) onto `os.Environ()` is refused by
`TestNoFixtureAppendsAConfigRootOntoTheInheritedEnvironment`: the inherited
dotted root wins in the child, so seed and start resolved two roots.
`start-refuses-loose-mode` needs a disk tree to change its permissions, and
`init-from-refused` needs one for its existing-store check. The other two
startup refusal cases, `start-refuses-blob` and `start-refuses-unfinished-import`,
prepare a blob or an import intent and keep the memory default.
`data-restore-full-resume` and `offline-file-without-store` also keep that default.
<!-- source: internal/test/fixture/daemon_store.go -- requireDaemonRoot, daemonEnvironment, daemonRootEnvironment, daemonOverrides -->
<!-- source: internal/test/fixture/daemon_store_guard_test.go -- TestNoFixtureAppendsAConfigRootOntoTheInheritedEnvironment -->
<!-- source: internal/core/env/env.go -- LookupIn, effectiveValues -->
<!-- source: internal/test/fixture/one_off_proof_test.go -- TestPersistenceFixturesUseOneEffectiveStore -->

### Looking-glass certificate persistence

The LG TLS fixture seeds a known certificate and key through `openDaemonStore`,
under the disk daemon environment it starts ze with, after `ze init`, then
closes the store before startup. Its HTTPS request checks
the actual peer certificate's DER SHA-256 fingerprint against that seed.
After shutdown, it reopens the store and requires both PEM values to match
exactly. These checks supplement the HTTPS banner, API `router_id`, handshake,
and plaintext opt-out checks. A root mismatch fails the fingerprint check even
when a memory store generates a usable certificate.
<!-- source: internal/test/fixture/plugin_fixture_09_shell.go -- lgTLSDefaultOn09, lgTLSStatusBody09, lgTLSSeed09, lgTLSPersisted09 -->

Initialization and both explicit config files use the fixture's owned `admin`
directory. The child environment is `daemonEnvironment(os.Environ(), admin,
daemonStoreDisk)`: every case, dot, underscore and hyphen spelling of
`ze.config.dir` and of `ze.test.storage` is removed, and the one root is set,
so the seed, the start and the read after shutdown resolve one store on disk.
`TestLGServedCertificateIsTheSeededOne` proves the seed refuses a memory daemon
environment, the read back refuses a pair never seeded, and the HTTPS check
refuses a served certificate other than the seeded one.
<!-- source: internal/test/fixture/plugin_fixture_09_shell.go -- lgTLSDefaultOn09 -->
<!-- source: internal/test/fixture/one_off_proof_test.go -- TestLGServedCertificateIsTheSeededOne -->

### Readiness markers between fixture processes

`le test fixture plugin/wait-file <path>` waits for the named regular file.
The observer and the wait step MUST use the same run-relative path: both inherit
the runner's fresh working directory, so a marker from a previous run cannot
release the current run. The wait is bounded by its context and 201 polls spaced
100 milliseconds apart; absence is an error, not a successful setup step.

`plugin/attach-process-dynamic-group-wait` is a separate no-argument helper.
It waits for the fixed marker written by its own dynamic-group observer, not a
caller-selected file. Export fixtures use `plugin/wait-file` with their own
markers so the source peer cannot start before the intended observer releases it.

<!-- source: internal/test/fixture/plugin_fixture_02_events.go -- waitFileDriver02, dynamicGroupWait02, waitForMarker02 -->

### Renegotiating LCP on a live L2TP session

The scripted LAC peer that `test/l2tp/radius-acct-wire.ci` drives can also
renegotiate LCP on the session it established, the way pppd does when it
receives or sends a Configure-Request on an open link. Two fixtures use it:
`l2tp/renegotiation-preserves-session` for a session under no periodic
re-authentication, and `l2tp/renegotiation-reauth` for a CHAP session under
`authentication reauth-interval`. Each has a RADIUS mock registered under its
name with `/radius` appended. That mock is the accounting one, and its optional
third argument puts that many seconds of Session-Timeout in every
Access-Accept.

The peer opens the proxy-LCP call, completes CHAP and IPCP, and waits for the
first Access-Request and Accounting-Start. Eight seconds later it sends an LCP
Configure-Request carrying the MRU and Magic-Number its proxy LCP AVPs
announced, so nothing but the renegotiation changes. It acknowledges ze's new
Configure-Request and records the Authentication-Protocol that request names.
It answers any CHAP Challenge ze sends, then renegotiates IPCP from Initial,
asking for the address it held. A Configure-Nak or Configure-Reject of its LCP
request fails the run. Three seconds after IPCP reopens, it prints one
`OBSERVED:` line: the Authentication-Protocol, the CHAP Challenges, the address,
and how many Access-Requests, Accounting-Starts and Accounting-Stops the RADIUS
server decoded. It then returns every violated expectation together, so a
failing run names the whole defect at once.

The session's end depends on the peer's optional second argument, which must
match the mock's Session-Timeout. With it, the peer keeps answering until ze
ends the session. The Stop must carry Acct-Terminate-Cause 5 and arrive between
one second before and four seconds after the deadline, counted from the first
Accounting-Start. Without it, the peer goes silent. The Stop must then carry
Lost Carrier and an Acct-Session-Time counted from the first activation. Either
way the Stop must close the first Start's Acct-Session-Id. After the Stop, the
log must hold one Accounting-Start and one Accounting-Stop. It must hold one
Access-Request for `renegotiation-preserves-session` and two for
`renegotiation-reauth`, each for the admitted User-Name.

The answers to ze's LCP Configure-Request and Configure-Ack are armed only by
the renegotiation. Every other mode of this peer still ignores them, as it
always has on a proxy-LCP call.

<!-- source: internal/test/fixture/tunnel_fixture_l2tp_renegotiation.go -- tunnelL2TPRenegotiation, checkRenegotiation, checkSessionTimeoutEnd, checkLostCarrierEnd -->
<!-- source: internal/test/fixture/tunnel_fixture_l2tp_ppp.go -- renegotiateLCP, answerLCPConfigure, sendLCPConfigureRequest -->
<!-- source: internal/test/fixture/tunnel_fixture_l2tp_radius.go -- tunnelRadiusAccounting, tunnelRadiusDescribe -->
<!-- source: internal/test/fixture/register_l2tp_renegotiation.go -- init -->

### RADIUS accounting, CoA and Disconnect-Request on a PPPoE session

Four fixtures bring one PPPoE subscriber up and follow it through RADIUS:
`pppoe/accounting-lifecycle`, `pppoe/coa-rate-change`, `pppoe/coa-cos-change`
and `pppoe/coa-disconnect`. Each runs as the bus endpoint inside ze, and each
serves RADIUS itself on the port its config names, so it reads every
Accounting-Request it answered without a log file shared between processes.
The arguments are the veth end, the RADIUS port and the shared key, and for the
three Dynamic Authorization fixtures ze's `coa-port` last.

The Access-Accept assigns 10.99.25.10 and carries two Class attributes, the
first holding NUL, DEL, 0x80 and 0xff so that any text conversion of an echo
shows up. The CoA fixture's Access-Accept also carries Filter-Id
`rate:20mbit/5mbit`. The subscriber authenticates by PAP, negotiates IPCP for
that address, and reads ze's end of the point-to-point address from the kernel.
It answers ze's LCP Echo-Requests for the whole run and acknowledges an LCP
Terminate-Request; one that arrives before the fixture itself ended the session
fails the run.

`pppoe/accounting-lifecycle` waits for the Accounting-Start, exchanges ten ICMP
Echo pairs with ze's address, waits for the first Interim-Update, exchanges ten
more, sends PADT and waits for the Stop. Every record must carry the Start's
Acct-Session-Id and both Class attributes octet for octet, in order. The Start
carries no counter. The Interim-Update and the Stop carry the four octet and
packet counters, each at least what the Echo-Replies prove crossed the link and
at most the Echo-Requests sent plus a slack of eight control frames, and no
Gigawords. The Stop counts more packets than the Interim-Update and carries
User Request. The server must hold exactly one Start and one Stop.

`pppoe/coa-rate-change` takes the Acct-Session-Id from the Start and reads the
rate in two places: the row `show l2tp shaper` lists for the session's PPP
interface, and the root TBF qdisc the kernel holds on it, over netlink. It
waits for the Filter-Id rate, sends a CoA-Request for `rate:40mbit/10mbit` that
must draw a CoA-ACK and install that rate, then one for `rate:40gbit/10mbit`,
whose byte rate the kernel TBF cannot hold. That one must draw CoA-NAK with
Error-Cause 506 and leave 40mbit in place.

`pppoe/coa-cos-change` runs the subscriber on `veth-sub.100`, so the PPPoE
server binds `veth-bng.100` and that VLAN is the session's access interface,
whose 802.1p maps the class-of-service plugin writes. Its Access-Accept names
no profile, and the VLAN must hold no map once the Start arrived. A
CoA-Request carrying Filter-Id `cos:gold` must draw a CoA-ACK, and when the
ACK arrives the kernel must already hold the gold profile's maps on the VLAN
(ingress 5:5, egress 3:6 and 5:5), read over netlink; `show interface | limit
name veth-bng.100 | extensive` must then list the same maps. A CoA-Request for
`cos:bronze`, a profile the config does not define, must draw CoA-NAK with
Error-Cause 506 and leave the gold maps in both places. Every value of the
profile is non-zero because the kernel reports only a VLAN's non-zero map
entries.

`pppoe/coa-disconnect` sends a Disconnect-Request naming the Start's
Acct-Session-Id. It must draw a Disconnect-ACK, a PADT for the session's ID on
the discovery socket, and one Stop carrying Admin Reset, and the session must
leave `show pppoe session`.

Each request is signed by `tunnelRadiusDynamicRequest`: the
Message-Authenticator first, then the Request Authenticator over it (RFC 5176
Sections 2.3 and 3.4). `tunnelRadiusDynamicExchange` refuses an answer whose
Identifier or Response Authenticator does not match the request.
`l2tp/radius-coa-listener` uses the same two helpers.

<!-- source: internal/test/fixture/pppoe_radius_lifecycle_linux.go -- pppoeRadiusDriver, pppoeRadiusServer, openPPPoELifecycleSession, checkPPPoECounters, checkPPPoEClasses -->
<!-- source: internal/test/fixture/pppoe_radius_lifecycle_scenarios_linux.go -- pppoeAccountingLifecycle, pppoeCoARateChange, pppoeCoADisconnect, checkShaperRate, waitPADT -->
<!-- source: internal/test/fixture/pppoe_radius_cos_linux.go -- pppoeCoACoSChange, checkPPPoEAccessShownQoS, checkPPPoEAccessKernelQoS -->
<!-- source: internal/test/fixture/tunnel_fixture_l2tp_radius.go -- tunnelRadiusDynamicRequest, tunnelRadiusDynamicExchange, tunnelRadiusAttributes, tunnelRadiusCoA -->
<!-- source: internal/test/fixture/register_pppoe_radius_lifecycle_linux.go -- init -->

### The container registry fixture and the seeded Redis image

`le test fixture container/registry <port> [redis|v2|seed:<name>]...` starts the
in-process test registry (`internal/test/ociregistry`) on `127.0.0.1:<port>`,
with the hub's anonymous bearer challenge. A daemon under test reaches it as
the mirror of every registry through `ze.test.container.registry.port`. It
serves:

| Image | Content | Needs |
|-------|---------|-------|
| `library/hello:latest` | One text file, built by the fixture | Nothing |
| `library/probe:latest` | The container test probe as entrypoint, built by the fixture (with optional `v2` mode adding `ZE_PROBE_GEN=v2` for a distinct manifest digest used by update/rollback/volume-survival tests) | `ze-containerprobe` on the step's `PATH` |
| `library/redis:latest` (and any `seed:<name>`) | Published pinned images for linux/amd64 and linux/arm64, served under the repository derived from `index.json`'s `io.containerd.image.name` annotation | The seed (below) |

Pinned images live in `test/interop-container/*.pin` (including `redis.pin`).
Each file's stem must match `^[a-z0-9][a-z0-9-]*$` and its content holds one
line and nothing else, `<registry>/<repository>@sha256:<hex>`, ended by a
newline. A new release of an image changes nothing until its pin file moves.

`./le test container-seed fetch [name...]` is the only step that needs the
network. With no extra arguments, it discovers every `*.pin` file under
`test/interop-container/` in sorted order; with explicit pin name(s), it fetches
only those pins and refuses unknown or invalid names. For each pin, it copies
the pinned index, the linux/amd64 and linux/arm64 manifests, their
configurations and their layers from the public registry into an OCI layout
folder, `cache/container-seed/<name>` in the checkout
(`ociregistry.SeedLayoutDirFor`; `ociregistry.SeedLayoutDir` delegates to
`"redis"`). `cache` is the checkout's link to the developer cache
(`~/.cache/ze`), outside the tracked tree, and the QEMU guest reaches the same
folder as `/workspace/cache`, through the cache export the guest harness
already mounts. The action checks every object against its digest and size,
does not fetch again an object the folder holds with the right digest, and
writes `index.json` last, naming the pinned index under the `latest` tag and
recording its full reference in `io.containerd.image.name`. It prints the
folder and each object, fetched or already there.

In `.github/workflows/qemu-nightly.yml`, `actions/cache/restore` and
`actions/cache/save` cache `cache/container-seed` keyed on
`${{ runner.os }}-container-seed-${{ hashFiles('test/interop-container/*.pin') }}`.
`./le test container-seed fetch` still runs on a cache hit so every cached blob
is verified locally with zero registry requests.

The fixture serves `cache/container-seed/redis` opportunistically when present,
and refuses to start if a required seed is absent, malformed, missing
`io.containerd.image.name`, or missing `runtime.GOARCH`. Pass `redis` (backward
compatible) or repeatable `seed:<name>` arguments after the port:

```
cmd=background:seq=1:exec=le test fixture container/registry $PORT2 redis:name=registry:ready=REGISTRY: listening on
cmd=background:seq=1:exec=le test fixture container/registry $PORT2 seed:redis seed:other:name=registry:ready=REGISTRY: listening on
```

With `redis` or `seed:<name>` and no usable seed the fixture refuses to start
and names `./le test container-seed fetch`, so the test fails. It never skips:
a skip would read as the test having passed.

<!-- source: internal/test/fixture/register_container_registry.go -- containerRegistry, containerRegistryWords, containerRegistryLoadSeeds, containerRegistrySeedImage, repositoryFromImageName -->
<!-- source: internal/test/ociregistry/layout.go -- PutLayout, SeedLayoutDir, SeedLayoutDirFor, LayoutImageName, SeedCommand, LayoutBlobPath, AnnotationImageName -->
<!-- source: internal/le/test/containerseed/seed.go -- run, seed, seedCheckout, seedCheckoutInRoot, discoverPins, selectPins, parsePin, seedPlatforms -->
<!-- source: internal/le/test/qemu/run.go -- cacheShare -->
<!-- test: internal/test/ociregistry/layout_test.go TestPutLayoutServesTagAndDigest, TestPutLayoutAnswersBearerChallenge, TestPutLayoutStreamsBlobFromDisk, TestPutLayoutRefusesBrokenLayout, TestSeedLayoutDirForValidatesName -->
<!-- test: internal/le/test/containerseed/seed_test.go TestSeedCopiesPinnedPlatforms, TestSeedFetchesNothingAlreadyThere, TestSeedRefusesWrongBytes, TestParsePinReadsTheTrackedPin, TestSeedCheckoutDiscoversMultiplePins -->
<!-- test: internal/test/fixture/register_container_registry_test.go TestContainerRegistryServesMultipleSeedsAndKeepsRedisCompat -->

### Waiting for a daemon state over SSH

`ready=` holds one substring of one background process's output, so it cannot
wait for a state that no output line orders against the later steps. A plugin
that exits after startup completes is one: the daemon may print `Ze running.`
before or after it records the stop. `le test fixture daemon/await-answer
<needle> <command>` runs `ze cli -c <command>` until the command exits zero
with `<needle>` in its stdout, so the step after it starts only once the daemon
answers over SSH and the answer shows the state:

```
cmd=background:seq=1:exec=ze start running.conf:name=daemon:ready=Ze running.
cmd=foreground:seq=2:exec=le test fixture daemon/await-answer doctor-plugin-stopped "show warnings | json"
cmd=foreground:seq=3:exec=ze cli -c "show doctor | json":exit=0
```

The client takes the daemon's address and credentials from the environment the
runner gave the test (`option=env:var=ze.ssh.port:value=$PORT` and the
username and password), as a `ze cli` step does. A refused connection, a
nonzero exit and an answer without the needle all count as "not yet". Attempts
are 250 milliseconds apart, and the wait is bounded by half the test's budget
(`WaitBudget`). When the state never arrives, the step fails with the last
complete answer, its exit code, stdout and stderr. Choose a needle and a
command other than the ones the next steps assert on, so the barrier does not
make an assertion true by itself: the example waits on the bus warning, and
its later steps assert the doctor row and the health row.

<!-- source: internal/test/fixture/daemon_await_answer_fixture.go -- daemonAwaitAnswer, awaitAnswerFailure -->
<!-- test: internal/test/fixture/daemon_await_answer_fixture_test.go TestDaemonAwaitAnswer -->

### Comparing two spellings of one command

A shorthand such as `show bgp peer edge1` must answer exactly what its pipe form
`show bgp peer | limit name edge1` answers. `le test fixture daemon/same-answer
<needle> <pipe-form> <shorthand>` runs `ze cli -c <pipe-form>`, then
`ze cli -c <shorthand>`, then the pipe form again. The shorthand sits between
the two pipe-form runs so a state that moves while the test runs (an uptime, a
counter) cannot make two honest answers differ: only when both pipe-form runs
exit zero with the same stdout is the shorthand judged, and it must then exit
zero with those same bytes, or the step fails at once, naming the first octet
where the answers part.

The needle is text only the expected answer carries. It keeps two identical
refusals, or two empty answers, from passing as "the same answer", and an
empty needle is refused. When the pipe form moved between its two runs, or
does not yet hold the needle, the three runs repeat, bounded by a share of the
test's budget (`WaitBudget`); a budget that ends with no stable pair of
pipe-form answers fails the step, never passes it. The client takes the
daemon's address and credentials from the environment, as
`daemon/await-answer` does. The runner has no backslash escapes, so a needle
holding double quotes is single-quoted:

```
cmd=foreground:seq=5:exec=le test fixture daemon/same-answer '"name":"edge1"' "show bgp peer | limit name edge1 | select name address | json compact" "show bgp peer edge1 | select name address | json compact":exit=0
```

<!-- source: internal/test/fixture/daemon_same_answer_fixture.go -- daemonSameAnswer, judgeSameAnswer, sameAnswerMismatch -->
<!-- test: internal/test/fixture/daemon_same_answer_fixture_test.go TestDaemonSameAnswer, TestJudgeSameAnswer -->

### Steps that replace a shell helper

A `.ci` runs no shell or Python helper of its own
(`docs/architecture/testing/ci-format.md`, "A step never runs a script of its
own"). Five fixtures cover what most of those helpers did. Each one refuses a
wrong argument with its usage line, and each failure of the fixture itself
carries the `ZE-OBSERVER-FAIL` sentinel, so it fails the test whatever `exit=`
says.

**`runner/run-to-file [stdout <file>] [stderr <file>] [status <file>] run
<argv...>`** starts a program and keeps what it wrote. Each stream reaches the
fixture's own stream of the same name, and its file as the program writes it.
The fixture exits with the program's status. A program that a signal ended has
no status, so it counts as 128 plus the signal number. `status` writes the
number by rename once the program ended. A SIGTERM, which `cmd=stop` sends with
`signal=term`, goes to the program, and the fixture waits for its end, so a
daemon still drains. A program that cannot start, and a capture that lost
output, are failures of the fixture. The program inherits the step's
environment and standard input. With a file for a stream, the step ends only once
every process that holds the stream closed it, a grandchild included.

```
cmd=foreground:seq=1:exec=le test fixture runner/run-to-file stdout abort.stdout run ze start abort.conf:exit=1
expect=file:path=abort.stdout:not-contains=Ze running.
```

**`runner/expand-workdir <src> <dst>`** writes `<src>` to `<dst>` with each
`@WORKDIR@` replaced by the absolute work directory, symbolic links resolved. A
source with no `@WORKDIR@` is refused. Give the source a name that does not end
in `.conf`: the repository config sweep validates every `.conf` block that no
step loads, and the placeholder is not an absolute path.

**`runner/fill-file <path> <octets>`** writes exactly that many `x`, with no
newline, up to 64 MiB. Use it to pass a size limit by one octet.

**`daemon/signal-plugin <name> KILL|STOP|CONT`** reads `show system subsystem
list | json` once through `ze cli`, requires that the plugin runs as its own
process, and signals the pid the daemon reports. It prints `signalled <name>
<signal> pid=<n>`. After `KILL` it returns once the process ended. The daemon
records that end a moment later, so a step that asserts on the stopped plugin
waits for it with `daemon/await-answer doctor-plugin-stopped "show warnings |
json"`.

**`runner/after-files <file>... run <argv...>`** waits until every file exists,
then becomes the program: it keeps the standard streams, the pid and the parent.
Use it to hold back a program that has no way to wait, such as a script of
another project. The wait is bounded by nine tenths of the test's budget, so it
also serves a step that waits for a slow peer, where `plugin/bus-wait-file` gives
up after 15 seconds.

```
cmd=foreground:seq=3:exec=le test fixture runner/after-files peer.status run cmp peer.status peer.passed:exit=0
```

<!-- source: internal/test/fixture/run_to_file_fixture.go -- parseRunToFile, runToFile, childStatus, teeStream -->
<!-- source: internal/test/fixture/expand_workdir_fixture.go -- expandWorkdir -->
<!-- source: internal/test/fixture/fill_file_fixture.go -- fillFile -->
<!-- source: internal/test/fixture/signal_plugin_fixture.go -- signalPlugin, pluginProcessID, awaitProcessEnd -->
<!-- test: internal/test/fixture/run_to_file_fixture_test.go TestParseRunToFile, TestRunToFile, TestRunToFileReportsALostCapture, TestRunToFileLetsTheChildDrain, TestRunToFileProcess -->
<!-- test: internal/test/fixture/workdir_files_fixture_test.go TestExpandWorkdir, TestFillFile -->
<!-- test: internal/test/fixture/signal_plugin_fixture_test.go TestPluginProcessID, TestSignalPlugin -->
<!-- source: internal/test/fixture/after_files_fixture.go -- parseAfterFiles, awaitFiles, afterFilesDriver -->

### Steps for kernel modules, dropped privileges, the local CA and first boot

**`plugin/fake-modprobe append|record [missing <module>]`** writes a stand-in's absolute path to
`proc/sys/kernel/modprobe` in the work directory. The stand-in is `le` started under another name. It
adds its arguments to `modprobe.log`. `append` also adds the module to `proc/modules`, and a `missing`
module exits 1 with kmod's text. `record` starts the stand-in once and removes the log it wrote, so a
test that asserts `modprobe.log:absent=true` knows that the stand-in could have written it.

**`plugin/privilege-drop-setup-daemon`** and **`-setup-store`** prepare, and **`-check-daemon`**,
**`-check-store`**, **`-check-restarted`**, **`-check-stopped`** and **`-check-root-store`** judge, a ze
that starts as root and drops to `sshd`. A process check reads the four uids, the four gids and the
inheritable, permitted, effective and ambient sets of the process `cfg/daemon.pid` names and of each
of its threads. `check-store` and `check-restarted` also judge the external plugin and its child while
they run, so the config runs `ze exabgp plugin ... dd of=/dev/null`. A helper that runs as root before
the daemon needs a `ZE_CRASH_DIR` of its own, or it makes the daemon's crash directory as root.
`check-store` also requires that `sshd` owns every file under `cfg`, the crash log of the plugin included.

**`runner/expand-local-ca <directory> <src> <dst>`** writes `<src>` to `<dst>` with the PEM a local CA
directory holds. `@CA-CERTIFICATE@` is the certificate and `@CA-BUNDLE@` the certificate, then the key.
`@CA-CERTIFICATE-QUOTED@` and `@CA-BUNDLE-QUOTED@` give one double-quoted string with `\n`. A source
with none of them is refused. Name the source `.template`, as for `runner/expand-workdir`.
**`plugin/pki-inline-check`**, **`plugin/pki-legacy-refused`** and **`plugin/pki-legacy-export`** serve
the two local CA tests.

**`install/init-automatic-bootstrap <dir>`** judges what `ze init --automatic` wrote,
**`install/init-automatic-snapshot <dir> <file>`** records it for a `diff`, and
**`install/init-automatic-safety`** requires seven refusals that change nothing.

**`ipsec/certificate-http <address:port> <log> <file>...`** serves each file under its name, writes each
GET to the log before it answers, and prints `CERT_HTTP_READY` once bound.

<!-- source: internal/test/fixture/fake_modprobe_fixture.go -- fakeModprobe, runFakeModprobe -->
<!-- source: internal/test/fixture/privilege_drop_fixture.go -- privilegeDropStep -->
<!-- source: internal/test/fixture/privilege_drop_process.go -- judgeProcessStatus, checkForkedPlugin -->
<!-- source: internal/test/fixture/expand_local_ca_fixture.go -- expandLocalCA -->
<!-- source: internal/test/fixture/pki_local_ca_cases_fixture.go -- judgePKIInline, pkiLegacyRefused, pkiLegacyExport -->
<!-- source: internal/test/fixture/init_automatic_fixture.go -- initAutomaticBootstrap, initAutomaticSnapshot, initAutomaticSafety -->
<!-- source: internal/test/fixture/certificate_http_fixture.go -- certificateHTTPDriver -->

### An ExaBGP script in a functional test

A test of a migrated ExaBGP config needs a program on the other side of the
wrapper. `le test fixture exabgp/script <steps-file>` is that program. It reads
ExaBGP events on standard input, writes commands on standard output, and does
what a steps file says, one step a line. Blank lines and lines that start with
`#` are skipped. The ExaBGP config names it as it would name an operator's
script:

```
process helper {
	run le test fixture exabgp/script helper.steps;
	encoder json;
}
```

```
tmpfs=helper.steps:terminator=EOF_HELPER
wait-file edge1.up
send announce route 203.0.113.0/24 next-hop 10.0.0.2
answer done
touch-file helper.done
drain
EOF_HELPER
```

| Step | What it does |
|------|--------------|
| `wait-file <path>` | Waits until the file exists. Every `wait-file` step of one start gives up at the same moment, 80 percent of the budget of the test after that start. A step that begins later looks once |
| `touch-file <path>` | Writes the marker of `plugin/bus-touch-file` |
| `send <line>` | Writes one command in one write, which the wrapper takes as one batch |
| `answer done\|error [alone] [into <file>]` | Reads to the line `done` or `error`, and fails on the other one. `alone` refuses any line before it. `into` stores the whole answer. JSON events that arrive before the terminator are kept for a later `until` |
| `until <text> into <file>` | Stores the first line that holds the text, kept events first. A kept event that a step took is gone, so two steps need two events |
| `until-update <text> from <address> into <file>` | Stores the first UPDATE event that holds the text, kept events first. If that event is from another peer, the script fails |
| `lines <count> into <file>` | Stores exactly that many lines as they arrive |
| `record into <file> [mark <text> [then <text>] touch <path>]` | Appends every line to the file until the input ends, and writes the marker once the texts arrived in order, each on its own line |
| `ppid into <file>` | Appends the pid of the wrapper that started the script |
| `once <path> else <steps-file>` | The first start writes the path and goes on. A later start runs the other file instead of the steps that remain |
| `exit <status>` | Ends at once with that status |
| `drain` | Reads and drops every line until the wrapper closes the input. A file with no ending step drains too |

`record`, `exit` and `drain` end a script, so a step after one is refused. The
whole file is read before the first step runs, so a misspelled line fails at the
start. A script that fails names the line of its step and what it read, with the
`ZE-OBSERVER-FAIL` sentinel, which reaches the daemon's stderr through the
wrapper and fails the test. The end of the input, or a SIGTERM, ends a
draining script with status 0.

**`exabgp/check-migrated <file> <checks-file>`** checks what `ze exabgp migrate`
wrote. Keep the output with `runner/run-to-file`, check it, then validate it:

```
cmd=foreground:seq=1:exec=le test fixture runner/run-to-file stdout migrated.conf run ze exabgp migrate old.conf:exit=0
cmd=foreground:seq=2:exec=le test fixture exabgp/check-migrated migrated.conf migrated.checks:exit=0
expect=stdout:contains=OK: migrated.conf holds 3 checks
cmd=foreground:seq=3:exec=ze config validate migrated.conf:exit=0
```

Each line of the checks file is one check: `has <text>`, `lacks <text>`,
`matches <regular expression>`, `endpoint <name> has|lacks <text>` inside that
endpoint's block alone, or `section <name> has|lacks <text>` from the line that
opens that top-level block to the end of the file. An endpoint or a section that
is not in the file fails its check, a `lacks` included. The failure names the
first check that does not hold and prints the file. To add a peer or an endpoint
to the migrated config, append a second `bgp` or `bus` block with
`plugin/bus-assert-implied merge-config`. The blocks merge, but an entry of a
list replaces the entry that has the same key, so a fragment cannot add a leaf
to a peer the migration wrote.

**`exabgp/created-peer-grants <address> granted <endpoint>... refused
<endpoint>...`** reads `show config running | implied | json` once, after a script
created the peer with `create neighbor`. Each granted endpoint must hold a
`bgp:update` send rule to the address whose source is the peer's creation. Each
refused endpoint must be in the report and hold no such rule from any source.

Six checks read what such scripts stored, or what the wrapper did. Each one reads
its input once, after the step that waited for it, and names the file and what it
holds when it fails.

| Fixture | What it requires |
|---------|------------------|
| `exabgp/refusal-shape json\|text <file>` | Two lines: the reason in the form of API 6 (`{"error": "<why>"}`) or API 4 (`error: <why>`), then `error`. An empty reason fails |
| `exabgp/wrapper-pids two-distinct\|exactly-one <file>` | The file that `ppid into` wrote holds two starts with two pids, or one start |
| `exabgp/base64-events <json> <consolidated> <text>` | The events `test/plugin/exabgp-base64.ci` sends, in each of the three forms, every value compared whole |
| `exabgp/show-neighbor-answers <directory>` | Each answer `test/plugin/exabgp-bridge-show-neighbor.ci` stores under its fixed name |
| `exabgp/endpoint-events <events> <ack> <other-ack> <other-extra>` | One UPDATE with a segmented AS_PATH in the first file, `done` alone in both acks, and no peer event in the last file |
| `exabgp/standalone-driver <want-status> <argv...>` | `ze exabgp plugin` over argv, with no hub, announces 203.0.113.0/24, takes nothing back and exits with that status while its input is still open. The driver answers the startup stages and each command |

Two fixtures belong to `test/plugin/bgpls-vpn-exabgp-single.ci`, which runs a
real ExaBGP. **`exabgp/pinned-run <port> else <argv...>`** sets ExaBGP's
environment for the port and becomes ExaBGP. With an `exabgp` on `PATH` it runs
the words of argv from `exabgp` on, and with none it runs argv, which fetches the
pinned commit. With neither it fails with `SETUP ERROR`.
**`exabgp/ls-vpn-reader <up-file>`** is the helper that ExaBGP runs. It reads
what ExaBGP decoded, confirms the first node, and asks ExaBGP to shut down once
it saw both announcements, the withdrawal and both control routes. ExaBGP changes
to `/` before it starts a helper, so the config gives it an absolute path through
`runner/expand-workdir`.

<!-- source: internal/test/fixture/exabgp_script_steps.go -- loadExaBGPSteps, parseExaBGPStep -->
<!-- source: internal/test/fixture/exabgp_script_fixture.go -- runExaBGPScript, judgeExaBGPAnswer, exabgpUpdateFrom, recordLines -->
<!-- source: internal/test/fixture/exabgp_check_migrated_fixture.go -- parseMigratedCheck, migratedEndpoint, migratedSection -->
<!-- source: internal/test/fixture/exabgp_created_peer_grants_fixture.go -- judgeCreatedPeerGrants -->
<!-- test: internal/test/fixture/exabgp_script_fixture_test.go TestLoadExaBGPStepsRefuses, TestExaBGPScriptAnswer, TestExaBGPScriptUntil, TestExaBGPScriptUntilConsumes, TestExaBGPScriptWaitFileBudget, TestExaBGPScriptFiles, TestExaBGPScriptEnd -->
<!-- test: internal/test/fixture/exabgp_check_migrated_fixture_test.go TestJudgeMigrated, TestParseMigratedChecksRefuses, TestExaBGPCheckMigratedDriver, TestJudgeCreatedPeerGrants, TestParseCreatedPeerGrants -->
<!-- source: internal/test/fixture/exabgp_refusal_shape_fixture.go -- refusalReason -->
<!-- source: internal/test/fixture/exabgp_wrapper_pids_fixture.go -- judgeWrapperPIDs -->
<!-- source: internal/test/fixture/exabgp_base64_events_fixture.go -- judgeBase64Parsed, judgeBase64Consolidated, judgeBase64Text -->
<!-- source: internal/test/fixture/exabgp_show_neighbor_answers_fixture.go -- showNeighborAnswers -->
<!-- source: internal/test/fixture/exabgp_endpoint_events_fixture.go -- judgeEndpointEvent, judgeEndpointExtra -->
<!-- source: internal/test/fixture/exabgp_standalone_driver_fixture.go -- runStandalone, standaloneReply, judgeStandalone -->
<!-- source: internal/test/fixture/exabgp_pinned_run_fixture.go -- parsePinnedRun, choose, pinnedRunEnvironment -->
<!-- source: internal/test/fixture/exabgp_ls_vpn_reader_fixture.go -- runLSVPNReader, lsVPNSeen.update -->
<!-- test: internal/test/fixture/exabgp_answers_fixture_test.go TestJudgeBase64Events, TestShowNeighborAnswers, TestEndpointEvents, TestRefusalReason, TestWrapperPIDs -->
<!-- test: internal/test/fixture/exabgp_standalone_driver_fixture_test.go TestStandaloneDriver, TestJudgeStandalone, TestAfterFiles -->
<!-- test: internal/test/fixture/exabgp_ls_vpn_reader_fixture_test.go TestLSVPNReader, TestPinnedRun -->

### Checking bus wiring from a functional test

`le test fixture plugin/bus-assert-implied <mode> ...` checks how the running
daemon wires its bus participants. Each mode below asks the daemon once, with no
retry, so a check that must hold before a peer connects cannot pass later. A
check that does not hold exits 1 and prints what the daemon reported.

| Mode and arguments | Passes when |
|--------------------|-------------|
| `rule <participant> send\|receive <message> <origin> [<target>...] [--source-contains <text>] [--replaced <path>] [--allowed true\|false] [--dormant]` | `show config running \| implied` has that rule with that origin. Targets, when given, are the whole set. `--dormant` also needs the dormant flag and a reason |
| `endpoint <name>` | The implied endpoints hold one of that name, or one that runs the compiled-in plugin of that name |
| `delivery-edge <receiver> <message> <origin> [from <sender>] [only]` | `show event delivery` has that edge. `only` also refuses every edge of the message to the receiver that has another origin, whoever sends it |
| `snapshot-implied <file>` | The implied report was read and stored as JSON |
| `compare-implied-ignore-origin <file> <file>... <participant>` | The participant's rules are equal in every snapshot. The origins and sources are not compared |
| `same-wiring <file-a> <path-a> <file-b> <path-b> requires-send <message>` | Two participants, one from each snapshot, send and receive the same messages with the same origins and targets, and the message is among the sends |

`same-wiring` compares two names of one plugin, such as a plugin in the daemon
and the same plugin under an alias in its own process:

```
cmd=foreground:seq=2:exec=le test fixture plugin/bus-assert-implied snapshot-implied baseline.json:exit=0
cmd=foreground:seq=8:exec=le test fixture plugin/bus-assert-implied snapshot-implied aliased.json:exit=0
cmd=foreground:seq=9:exec=le test fixture plugin/bus-assert-implied same-wiring baseline.json /bus/endpoint/ddos-flowspec aliased.json /bus/endpoint/my-ddos requires-send bgp:update:exit=0
```

The required send is there because two participants with no rule are equal too.

<!-- source: internal/test/fixture/bus_implied_fixtures.go -- busAssertImpliedDriver, parseImpliedRuleQuery, judgeImpliedRule, readRunningImplied, busCompareImpliedIgnoreOrigin -->
<!-- source: internal/test/fixture/bus_implied_wiring.go -- judgeDeliveryEdge, judgeSameWiring, judgeImpliedEndpoint -->
<!-- test: internal/test/fixture/bus_implied_wiring_test.go TestParseDeliveryEdgeQuery, TestJudgeDeliveryEdge, TestJudgeSameWiring, TestBusAssertSameWiringFiles, TestJudgeImpliedEndpoint, TestJudgeImpliedRuleDormant -->

### The show rib checks and the BMP feeder

Seven tests of `show rib bgp` and `show rib bmp` judge whole JSON answers, which
a substring match cannot do. Each check is one fixture, and the `.ci` waits for
the state with `daemon/await-answer-all` before it starts one. A check then runs
each `ze cli -c <command>` once and never again, so an answer that is wrong at
that moment is the verdict. Its failure names the command and quotes the end of
the answer. The checks take no arguments: the routes they expect are the ones
the same `.ci` announces.

| Fixture | What it requires |
|---------|------------------|
| `plugin/show-rib-ndjson-shape` | `show rib bgp \| ndjson` prints one route object a line, all with the same keys, then one line holding the three counters and nothing else: at zero rows, at 4, at 260 (past the 256 rows at which the answer streams), and under `\| sort prefix`. `\| first 5 \| ndjson` is one document with its `pipe` metadata. `\| ndjson \| count` and `\| ndjson \| last 1` never read the counters line |
| `plugin/show-rib-selected-families` | For `ipv4/unicast`, `ipv4/mpls-vpn`, `l2vpn/evpn` and `ipv4/flow`, the received rows and `\| candidates` hold one route of each peer, with `selected` and `attributes.best` true on the winner and false on the loser. `\| best` holds the winner alone |
| `plugin/show-rib-silent-store` | With the forked `adj-rib-in` stopped by SIGSTOP, `show rib bgp \| limit rpki invalid` is refused within 20 seconds, names the problem, the eligibility command and `ze doctor`, and carries no `routes`. The store is resumed before the check returns, failed or not, and the next run must answer the route |
| `plugin/bmp-peer-keys` | Each `rib-peer` key that `show bmp \| peers` prints, the post-policy feed's included, selects exactly that peer's and feed's routes under `show rib bmp \| limit peer <key>` |

**`client/bmp-feeder <port> <router-name> provider|shared`** is the monitored
router of the three BMP tests. It connects once to the receiver on
`127.0.0.1:<port>`, sends an Initiation that names the router, a Peer Up for
each of two peers and their Route Monitoring messages, prints
`BMP-FEEDER: sent` on stderr and holds the session, so the routes stay
installed until the daemon closes it or the runner stops the step. `provider`
carries five routes of four prefixes, with a MED, communities and one
post-policy copy. `shared` carries the four prefixes once each, with no
optional attribute.

```
cmd=background:seq=3:name=feeder:exec=le test fixture client/bmp-feeder $PORT3 bmp-router provider:ready=BMP-FEEDER: sent
```

**`plugin/validation-gate-store <go-file> <ready-file> <done-file>`** is an
external receive store that enables the validation gate and then stops. A config
runs it as an endpoint. It writes `<ready-file>` once every plugin is ready,
waits for `<go-file>`, announces `bgp-rib:validation-gate` and waits until every
receiver applied it, writes `<done-file>`, closes its connection and exits 0.
It declares the failure policy `ignore`, so the daemon keeps running with a
gate whose owner is gone. The daemon records that stop a moment later, so wait
for it with `daemon/await-answer doctor-plugin-stopped "show warnings | json"`
before a step that asserts on the stopped store.

<!-- source: internal/test/fixture/show_rib_answer.go -- showRIBAnswer, showRIBCheck -->
<!-- source: internal/test/fixture/show_rib_ndjson_shape_fixture.go -- showRIBNDJSONShape, judgeNDJSONRows -->
<!-- source: internal/test/fixture/show_rib_selected_families_fixture.go -- showRIBSelectedEveryFamily, judgeBothPaths, judgeWinnerAlone -->
<!-- source: internal/test/fixture/show_rib_silent_store_fixture.go -- showRIBSilentStore, askSilentStore, judgeSilentStoreRefusal -->
<!-- source: internal/test/fixture/bmp_peer_keys_fixture.go -- bmpPeerKeys, requirePeerRoutes -->
<!-- source: internal/test/fixture/bmp_feeder_fixture.go -- bmpFeeder, bmpFeederProvider, bmpFeederShared -->
<!-- source: internal/test/fixture/validation_gate_store_fixture.go -- validationGateStore, announceValidationGate -->
<!-- test: internal/test/fixture/show_rib_checks_fixture_test.go TestShowRIBNDJSONShape, TestJudgeNDJSONRows, TestShowRIBSelectedEveryFamily, TestJudgeSelectedPaths, TestShowRIBSilentStore, TestJudgeSilentStoreRefusal, TestBMPPeerKeys -->
<!-- test: internal/test/fixture/bmp_feeder_fixture_test.go TestBMPFeederFrames, TestBMPFeeder, TestBMPFeederRefuses -->
<!-- test: internal/test/fixture/validation_gate_store_fixture_test.go TestAnnounceValidationGate -->

### Reading the MRT files a stopped daemon left

`le test fixture plugin/mrt-peer-filter-dump covered|none` runs after the
`cmd=stop` of the daemon, when its dump files are complete. It belongs to
`test/plugin/mrt-peer-filter-address-group.ci` and reads the file names that
test's two configs write. `covered` requires a received and a sent message of
127.0.0.2 in the updates file, a message of it in the other file, and no message
of any other peer in either. `none` requires no record in the updates file, which
may be absent, and no message in the other. Both require the state changes of
127.0.0.2 and 127.0.0.4, which the peer filter does not select.

The fixture has its own RFC 6396 reader. The plugin writes its records with
`internal/mrt`, so a format error there would read back as correct through the
same package. A record the reader cannot read whole, or a BGP4MP subtype it does
not know, fails the step.
<!-- source: internal/test/fixture/mrt_peer_filter_dump_fixture.go -- mrtPeerFilterDump, parseMRTDump -->

### Starting ze on a config with blocks it leaves out

`le test fixture parse/startup-exclusions <config> peers|looking-glass` is the
daemon half of two `test/parse` files. That suite leases no port and stops no
daemon, so the fixture does both. It reserves free ports, replaces the literal
ones of the config, starts ze and waits for `Ze running.`. Then it asks once for
each thing the excluded blocks must not take with them: the looking glass help
page, `ze doctor` with exit status 1, and for `peers` the one BGP peer that is
left. It stops ze, and prints the daemon's stderr under `--- DAEMON STDERR ---`
and the doctor's answer under `--- DOCTOR STDOUT ---`, where the `.ci` asserts
which block each of them names. A ze that ends before the fixture stops it fails
the step.
<!-- source: internal/test/fixture/startup_exclusions_fixture.go -- startupExclusions, readStartupExclusions -->
<!-- source: test/parse/bgp-address-group-startup.ci -- peers -->
<!-- source: test/parse/lg-next-hop-range-address-group.ci -- looking-glass -->

### Reading a link inside another process's network namespace

The host namespace cannot show the peer end of a link whose other end is in
another network namespace. `le test fixture iface/peer-end <pid-key> <command>
<link>` runs `ze cli -c <command>` once, with the client environment the
runner gave the step, and takes the process id from the first run of digits
after `<pid-key>` in the answer, which matches the JSON and the table
renderings alike. It opens that process's network namespace, reads `<link>`
through a netlink socket opened there, and prints one line per fact: `name`,
`state` (`up` or `down`), `mtu`, `mac`, one `address` per address and one
`default via` per default route. A command that exits nonzero, an answer
without the key, a namespace that cannot be opened and a missing link are each
an error, never an empty answer. The fixture is built on Linux only, and its
step needs `sys-admin` to open another process's namespace.

Run it after a `daemon/await-answer` barrier on the same command, so the
answer already carries the process id:

```
cmd=foreground:seq=2:exec=le test fixture daemon/await-answer link-accepted "show fakeowner outcome":exit=0
cmd=foreground:seq=4:exec=le test fixture iface/peer-end link-pid "show fakeowner outcome" eth0:exit=0
expect=stdout:contains=address 192.0.2.2/24
expect=stdout:contains=default via 192.0.2.1
```

<!-- source: internal/test/fixture/iface_peer_end_linux.go -- ifacePeerEnd, printPeerEnd -->
<!-- source: internal/test/fixture/register_iface_peer_end_linux.go -- init -->

Test-peer idle timeouts do not discard partially received BGP frames. The reader
retains header and body bytes until a complete frame can reach the checker or
echo consumer, including while a check peer lingers. Cancellation still runs
between bounded read attempts; fixtures must assert complete wire messages,
not treat a read timeout as an acknowledgement or a message boundary.
<!-- source: internal/test/peer/message.go -- messageReader.readMessage -->
<!-- test: internal/test/peer/message_timeout_test.go -- TestMessageLoopPreservesPartialFrame, TestHoldSessionPreservesPartialFrame, TestPartialFrameTimeoutCancellation -->

### A fixture a config runs as an endpoint answers the declaration query

`ze config validate` starts every program a config names under `external { run ...; }` in declare mode (`ZE_PLUGIN_MODE=declare`) and refuses the config when one writes no Stage 1 declaration. A compiled fixture run that way answers before it connects: it builds the registration it passes to `Run` (through `mergeObserverSends` when it runs through `runObserver`), hands it to `answerQuery`, which writes it through `sdk.RunOrDeclare` and connects nothing, and only then calls `newObserver`. `Observe` does this for every observer built on it. Because `sdk.Plugin.Run` derives `DrainHandler` from `OnDrain`, and no plugin exists under a query, a fixture that registers a drain handler sets `DrainHandler: true` in its registration. Under a query `newObserver` refuses, naming the fix. `TestEndpointFixturesAnswerDeclarationQuery` walks the fixture registry, finds every run string a `.ci` config under `test/` starts a registered fixture with (ports expanded by the runner, endpoints read by the config first pass), and queries each one through `plugin.QueryDeclaration`, the fork validate uses. It requires a declaration and a clean exit 0 within the query budget. One worker process runs every fixture in declare mode first, and the query replays what the fixture wrote, because a start of the race-built test binary costs seconds and the corpus holds over a thousand run strings. The worker reads a fixture through a pipe, as the query does, so a fixture that leaves a child holding its stdout has no answer there. One whose body takes a tenth of the budget or more has none either, because the budget also covers the start of its process. A fixture with no answer, or whose replay is not a clean declaration, is queried again in a process of its own, and that query is the verdict. The first run string always takes the second route. A registered fixture that no config runs as an endpoint is only ever an `exec=` step, and validate never queries it.
<!-- source: internal/test/fixture/fixture.go -- answerQuery, newObserver, observeConfigured -->
<!-- test: internal/test/fixture/endpoint_declaration_query_test.go -- TestEndpointFixturesAnswerDeclarationQuery -->

### External plugin YANG fixtures

`le test fixture plugin/external-yang <variant>` runs a real external plugin process built on `pkg/plugin/sdk` that answers declare mode (`sdk.RunOrDeclare`), connects back over TLS, declares YANG modules from `internal/test/externalyang` at Stage 1, prints received Stage 2 configure, verify, apply, and command lines to stderr, and turns an unexpected acceptance into `ZE-OBSERVER-FAIL`. Variants select the module set and behavior: `valid`, `valid-config-refused`, `valid-environment`, `redeclare`, `invalid`, `clash`, `augment`, `unheld-validate`, `commands`, `commands-redeclare`, `command-clash`, and `command-unserved`.
<!-- source: internal/test/fixture/plugin_fixture_external_yang.go -- externalYANGDriver, externalYANGVariants -->
<!-- source: internal/test/fixture/plugin_fixture_external_yang_unheld.go -- unheld-validate variant -->
<!-- source: internal/test/fixture/register_external_yang.go -- init -->

The `address` variant imports `policy:address-member` in its own module
and in an augment. It requests only `acme-access`. Each callback prints
the `resolved` field when present, including `[]` when the last answer
is removed. The `address-wrong-root` variant requests only `policy` to
check that Ze refuses the missing request for `acme-access`.
<!-- source: internal/test/externalyang/register_address.go -- AddressConfig, AddressRules -->
<!-- source: internal/test/fixture/plugin_fixture_external_yang.go -- externalYANGFinish -->

`le test fixture storage/address-restore-live <ssh-port>` restores
`group.conf`, `both.conf`, `other.conf` and `clear.conf` into the running
daemon's `access.conf` through SSH. Each source changes the referenced
group, both the group and the plugin settings, an unrelated group, or
removes the reference. The test checks the callbacks on the same process
across all four restores.
<!-- source: internal/test/fixture/storage_address_restore.go -- storageAddressRestore -->

Five UI session fixtures start a daemon with `plugin/external-yang` and drive an interactive SSH terminal or `show` commands against the published external module set: `ui/external-yang-session-editor` (editor completion, `?`, range refusal), `ui/external-yang-daemon-schema` (`show schema list`, `show yang tree config`), `ui/external-yang-session-save` (commit in a session, stop, and restart on the same disk store), `ui/external-yang-command-help` (YANG command help precedence over Stage 1 help), and `ui/external-yang-command-completion` (Tab completion of plugin commands and argument leaves).
<!-- source: internal/test/fixture/ui_fixture_external_yang_session.go -- externalYANGSessionEditor, externalYANGDaemonSchema -->
<!-- source: internal/test/fixture/ui_fixture_external_yang_save.go -- externalYANGSessionSave -->
<!-- source: internal/test/fixture/ui_fixture_external_yang_command_help.go -- externalYANGCommandHelp, externalYANGCommandCompletion -->

`le test fixture plugin/show-rib-provider` is an external plugin process built on `pkg/plugin/sdk` that declares at Stage 1 a protocol provider on `show rib` for `fakeredist`, the protocol the zetest build registers and no in-tree plugin provides. Its hidden command `show provider-fixture rib` is the one command it declares, a `ze:hidden` node of the `-cmd` module it brings (`externalyang.FixtureCommands`). It answers one route whose next hop, 198.51.100.77, no other source answers, and whose `provider-pipe` names the declared operations the forwarded call carried, in order, or `none`, so a test sees what the dispatcher handed the provider. `test/plugin/show-rib-external-provider.ci` runs it.
<!-- source: internal/test/fixture/show_rib_provider_fixture.go -- showRIBProviderRegistration, showRIBProviderAnswer, showRIBProviderPipe -->
<!-- source: internal/test/fixture/register_show_rib_provider.go -- init -->

### Plugins that fail on cue, and steps that read several daemon answers

`plugin/restart-generation` answers `show restart-generation status` with the
number of the process that answers. Two arguments act before it connects back,
at a live start only, because a declaration query is answered first:

- `exit-when <file> <code>` ends the process with that status when the file
  exists. A step arms it with `plugin/bus-touch-file <file>`.
- `stall-second <name>` lets the first start through and holds the second. The
  second start writes `<name>.stalled`, which a step awaits with
  `plugin/bus-wait-file`, and connects back once a step has written
  `<name>.release`. With no release it fails after 28 seconds, under the 30
  seconds the daemon waits for a connect-back.

`plugin/crash-loop <deaths>` declares the `restart` failure policy. Each of its
first `<deaths>` processes completes the startup, answers post-startup and exits
with status 0. The next one stays and answers `show crash-loop status` with
`crash-loop-alive`.

`plugin/raw-no-inspect` is an external plugin with no SDK loop. It frames the
five startup stages itself, writes one marker line to stderr, and refuses every
later callback but `bye` as an unknown method. Every SDK plugin answers
`runtime-inspect`, so only a plugin like this one reaches the host fallback.

`plugin/startup-withhold <message>` is an SDK plugin whose connection goes
silent at one startup message: `configure-answer`, `declare-capabilities`, or
`nothing` for a plugin that starts. It stays connected, so only the daemon's own
bound ends its startup. It writes `startup-withhold.withheld` when it withholds
the message, and a started one answers `show startup-withhold status` with
`startup-withhold-started`.

Four steps ask the daemon several commands and judge the answers together,
because a pid or an operation ID from one answer is what the next must hold.
Each fails when a fact does not hold, and prints the command and its answer. A
refusal counts only when the command exits with a failure and its
text says why.

| Step | It reads |
|------|----------|
| `plugin/runtime-inspect-check` | `\| limit plugin <name>` for `in-hostname`, `my-ddos` and `ext-norpc` |
| `plugin/subsystem-list-check` | the process mode and pid of `in-hostname` and `my-ddos` |
| `plugin/diag-correlation` | the watchdog, then one applied and one refused reload by operation ID. It copies `applied.conf` and `rejected.conf` over `running.conf` |
| `plugin/diag-drift <bgp-port> <mcp-port> <mcp-secret>` | dataplane drift, a bad BGP header it sends, the MCP diagnostics resource and both support archive routes |

<!-- source: internal/test/fixture/plugin_fixture_restart_generation_start.go -- parseRestartGeneration, restartGenerationStall -->
<!-- source: internal/test/fixture/crash_loop_fixture.go -- crashLoopDriver -->
<!-- source: internal/test/fixture/raw_no_inspect_fixture.go -- rawNoInspectDriver -->
<!-- source: internal/test/fixture/startup_withhold_fixture.go -- startupWithholdDriver, withholdingConn -->
<!-- source: internal/test/fixture/live_answer_fixture.go -- liveAnswer, askLiveJSON -->
<!-- source: internal/test/fixture/runtime_inspect_check_fixture.go -- runtimeInspectCheck -->
<!-- source: internal/test/fixture/subsystem_list_check_fixture.go -- subsystemListCheck -->
<!-- source: internal/test/fixture/diag_correlation_fixture.go -- diagCorrelation -->
<!-- source: internal/test/fixture/diag_drift_fixture.go -- diagDrift -->
<!-- test: internal/test/fixture/plugin_fixture_restart_generation_start_test.go TestParseRestartGeneration, TestRestartGenerationExitsWithItsCode, TestRestartGenerationStall -->
<!-- test: internal/test/fixture/raw_no_inspect_fixture_test.go TestRawNoInspectWire -->
<!-- test: internal/test/fixture/live_answer_fixture_test.go TestLiveAnswerRefused, TestJudgeSubsystemRows -->

### Final-policy wire probes

`bgp-best-route-transit-default.ci` exercises ordinary transit with explicit
RIB attachments and export policy, in both internal and forked placements.
It establishes the original source and destination sockets, proves local API
output, then requires an elected iBGP route and its withdrawal to reach the
external destination. A final API fence and established-session checks detect
damage to unrelated output.

`bgp-best-route-needs-export-policy.ci` uses the same two placements with an
internal destination. With export policy absent, an elected learned route must
remain unsent while local API output survives. Adding policy by parsed-config
reload must release that retained selection on the original socket, without a
new source announcement. The final withdrawal and API fence must still arrive.
<!-- source: internal/test/fixture/bgp_best_route_transit.go -- bgpBestRouteTransit, bgpBestRouteExportPolicy -->

The fixture `plugin/policy-final-disposition` exercises import and export decisions
separately. Its API-originated export probes name `nhop set` even when the raw
attribute block already contains NEXT_HOP: the command's next-hop policy is a
separate input. An accepted probe must report one announced NLRI, then satisfy
the destination's prefix and attribute assertions. A command acknowledgement
alone is not evidence that the peer received a route.

The passing and early-reject epochs reach their reject-asn lists through named
`match` instances with `action accept`. A passing match continues to the final
decision; it does not accept the route early. The rejecting match still refuses
the route before a final accept. The reject-asn plugin serves match conditions,
not directly callable chain filters.

The import checks run before restoring the accepting policy: a rejected route
must be absent while the rejecting policy still applies. The source session
negotiates RFC 2918 Route Refresh. Restoring a rejecting final decision requests
both negotiated families on that original socket, and the source replies with
its complete per-family Adj-RIB-Out. The observer waits for the replay marker, received UPDATE counter
and quiesce before checking the restored route and its original attributes.
An empty IPv6 Adj-RIB-Out sends no UPDATE; the last epoch replays both IPv6
prefixes as well as every previously advertised IPv4 prefix. The source replays
no API-originated export probe, so this replay cannot hide an export leak.

Ze keeps the record of an API route that export policy refused, and offers the
route again when a reload makes the policy accept it
(`docs/architecture/bgp/structural-forwarding.md`, "Withheld routes are withdrawn").
Each refused epoch therefore withdraws its probe before it restores the accepting
policy. The destination requires that withdrawal, which Ze writes on a session that
has advertised a route, although the peer never held the probe. It still rejects
every announcement of the probe. This fixture does not cover the new offer itself.
<!-- source: internal/test/fixture/policy_final.go -- policyFinalCase -->
<!-- source: internal/component/bgp/reactor/origin_direct.go -- offerWithheldOrigins, withdrawDirectWithOwnership -->
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- withdrawBatchFromPeers -->
<!-- test: internal/component/bgp/reactor/withheld_review_test.go TestReview4FinalRejectThenAccept -->

Each epoch ends with acknowledged withdrawals of its permitted probe and fence.
Otherwise the next final-reject reload would correctly withdraw those older
advertisements while the peer script expected only the next epoch. The reload
fixture `bgp-policy-final-reload` deliberately retains advertisements instead, and
requires their withdrawal and restoration without new source UPDATEs. Its
destination uses the existing echo peer: the observer reconstructs the received
route set from reflected UPDATE events and checks every announcement's ORIGIN,
AS_PATH, NEXT_HOP, MED and communities. Echoed routes are not attached to the
receive store or the selecting RIB's receive path, so they cannot become recovery
candidates. The echo-only iBGP endpoint explicitly disables AIGP: none of the
probes carries it, and its default enablement would require received-route
delivery to the selecting RIB. A denied retained candidate can send a withdrawal
for an already absent key before the permitted alternate is elected; this is not
a failure to restore. A denied-path announcement, wrong attributes, a missing alternate,
withdrawal of the installed alternate during the preferred-path probe, a source
UPDATE during reconciliation, or a session reset still fails the fixture.
Both fixtures edit parsed configuration trees, not source-text substrings.

The `bgp-policy-final-frr` interop scenario adds a community on import and
originates MED on export. FRR must receive both changes alongside the original
AS path and community, then lose and regain the routes across final-only reloads
without a source UPDATE or a session reset. Its checker reads MED from the route
path, not a next-hop metric with the same JSON field name.

<!-- source: internal/le/interoplab/bgp/check_policy_final.go -- checkPolicyFinalFRR, requirePolicyFinalFRRRoute -->

<!-- source: internal/test/fixture/policy_final.go -- policyFinalCase -->
<!-- source: internal/test/fixture/policy_final_reload.go -- policyFinalReloadScenario -->

### Driving the SSH session editor from a script

`le test fixture plugin/session-editor <ssh-port> <config> <script> [user <name>] [no-daemon] [client ze-cli|ze-ssh|go-ssh [<ze option>...]]`
initializes a private local client store with `ze init`, using `admin` or the user
named by `user <name>`, and password `testpass`. The daemon is on `127.0.0.1`.
`<ssh-port>` can be `<address>:<port>` instead, for a client that `ip netns exec`
starts in another network namespace. `ze init` does not contact the daemon. The driver polls `ze cli -c "show version"` over SSH until
the daemon answers, then opens `ze config edit <config>` over a PTY and runs the
script, so a `.ci` states both its typing and its assertions on the running daemon.
The script is usually a `tmpfs=` block. One step per line, a verb then its text; blank lines
and `#` lines are skipped:

| Verb | Step |
|------|------|
| `send` | type the text and press Enter |
| `wait` | read the editor's output until the text appears, for at most 60 seconds; output after it stays for the next `wait` |
| `cli` | name the `ze cli -c` command the following `has` and `lacks` run |
| `has` | run that command until its output holds the text |
| `lacks` | run that command until its output no longer holds the text |
| `input` | type the text with no Enter, so a `key` step acts on a partial line; the text is trimmed, so it cannot end in a space |
| `key` | press the named key with no Enter: `ctrl-d` ends the editor's paste mode (`load terminal`), `tab` completes the line or opens its completion box (`session-editor-commit-completion.ci`), `escape` dismisses a question, and `enter` comes between an `escape` and the next command, because a terminal can join Escape to the letter that follows it. To answer a question with a letter, use `input` |
| `redraw` | change the width of the terminal by one column, so the program draws its whole screen again and a `wait` after it finds a line that would otherwise arrive in parts; takes no text |
| `exited` | wait until the program ends by itself with status 0, as it does after an answered quit question; takes no text, and no step may type into that editor after it. The driver then types no `quit` |
| `lost` | wait until the program ends because its daemon is gone, for at most 60 seconds and with any exit status, then ask the daemon `show version`. The step fails when a daemon answers, or takes the question and never answers it. Takes no text, and no step may type into that editor after it. The `.ci` ends the daemon, and starts the next one only after the script has ended, or the question reaches that one. A program that ended by itself just before its daemon passes too |
| `kill` | kill the editor's SSH client, as a dropped connection does; takes no text, and no `send`, `input`, `wait` or `key` may follow it |
| `stop` | stop the daemon with `ze signal stop`; takes no text, follows a `kill`, and is the last step. It does not wait for the exit: a `.ci` that starts a second daemon on the same store runs `le test fixture daemon/await-exit` first, as `session-editor-commit-confirmed-restart.ci` does |
| `hold <seconds> has <text>` | run the `cli` command again and again for that many seconds (1 to 120), and fail at the first answer that does not hold the text, or that cannot be read. The last run starts after the seconds have passed |
| `hold <seconds> lacks <text>` | the same, for a text that must stay absent |
| `open <name> user <user>` | open one more editor over SSH as that user, beside the editors already open, and call it `<name>` (lower-case letters, digits, hyphens). At most eight are open at once |
| `@<name> <step>` | run a `send`, `wait`, `input`, `key`, `redraw`, `exited`, `lost` or `kill` step in the editor `open <name>` started. A line with no `@` addresses the editor the driver opened from its arguments |

The helpers of a `.ci` run one after another, so two driver lines can never
hold two users connected at the same moment. `open` does: the script keeps the
driver's own editor and each named editor connected until its `kill`, and
addresses each by name. `session-editor-live-force-two-users.ci` holds bob's
editor open while admin forces a commit over his change, then reads the
discard notice in bob's editor. Every named editor ends with its own
`@<name> kill`: a script that leaves one open is refused when it is read. A
name can be opened again after its kill, which is a reconnect. The `cli`,
`has`, `lacks`, `hold` and `stop` steps act on the daemon, as the user the
driver logged in as, and take no `@<name>`. A failing step of a script with
more than one editor carries each editor's transcript under its name.

`has` and `lacks` wait for a state to arrive. `hold` proves a state did not
leave: a value that a deadline would change (an unconfirmed commit reverting,
a countdown expiring) is read on the far side of that deadline. Give the hold
more seconds than the deadline it has to outlast, as
`session-editor-commit-confirmed-accept-outlasts-window.ci` does. The duration
is the subject of such a test, so it is not a sleep waiting for something to
settle.

With a trailing `no-daemon`, the driver starts no editor against a running
daemon. It fails if anything already answers on the port, opens the editor,
which starts a daemon of its own for the config, runs the script against it,
and fails unless that daemon has stopped once the editor quit
(`config-edit-no-daemon.ci`).

With a trailing `client ze-cli`, the script types into an interactive `ze cli`, and with
`client ze-ssh` into `ze ssh`, whose screen the daemon draws. With `client go-ssh` it
types into `le test fixture plugin/go-ssh-terminal <address>:<port> <user>`, for a test
that needs a client that is not Ze's. That client is the one of the Go SSH library with
nothing added: it announces nothing to the daemon, answers a global request that it does
not know with a failure, and does not follow a `redraw`. It is not OpenSSH, which the
test guest does not have, so a test that uses it proves nothing about OpenSSH itself. All
three open in operational mode, so the script sends
`configure` before an editor command, and ends with `kill`, `exited` or `lost`. Words after
`ze-cli` or `ze-ssh` are options of `ze` and go before the verb: `client ze-cli
--system-ssh-heartbeat-loss-limit 20` runs `ze --system-ssh-heartbeat-loss-limit 20 cli`.
The `cli`, `has`, `lacks` and `hold` steps still use `ze cli -c`, without those options.
<!-- source: internal/test/fixture/plugin_fixture_session_editor_client.go -- sessionEditorClientArg, command -->
<!-- source: internal/test/fixture/go_ssh_terminal_fixture.go -- goSSHTerminal, goSSHSession -->
<!-- source: internal/test/fixture/plugin_fixture_session_editor_lost.go -- awaitLost -->

`le test fixture plugin/confirm-window-writers <refused|accepted> <rest-port> <gnmi-port> <owner> <router-id>`
is the config writers outside the editors, for a `.ci` whose window an SSH
editor opened. `refused` commits a REST config session and sends a gNMI Set of
`bgp router-id`, requires each to be refused with "a confirmed commit by
`<owner>` is pending", and requires gNMI Get to still answer `<router-id>`.
`accepted` requires a REST config session that sets `<router-id>` to commit
and gNMI Get to answer it (`session-editor-window-refuses-other-writers.ci`).
<!-- source: internal/test/fixture/plugin_fixture_confirm_window_writers.go -- confirmWindowWriters -->

`has` and `lacks` poll, because the daemon applies a commit after the editor
reports it. `wait` matches the raw PTY stream, and the editor redraws only the
part of a line that changed: a status line that shares its start with the one
before it arrives as its differing tail alone, so its full text never appears.
Put a command with a different status between two such lines, as
`session-editor-deactivate-activate.ci` does with `show | changes`. A failing step names its number and carries the editor transcript.
The driver types `quit` after the last step and fails when the editor exits
non-zero; after a `kill` it types nothing, because the client is gone. `kill`
reads the client's terminal to the end before reaping it: output the script
never waited for (a countdown redrawn during a run of `has` polls) fills the
terminal, and a killed client cannot exit until that output is read. With
changes still pending, `quit` asks for confirmation and the editor never exits,
so a script that leaves its changes pending ends with `kill`, as both users in
`session-editor-load-conflict.ci` do. The `test/plugin/session-editor-*.ci` files use it.

Every step that waits for an answer has its own bound of 60 seconds
(`sessionEditorWaitBound`): a `wait` for its text, an editor started by the
driver or by `open` for its first frame, and each `ze` command a `has`,
`lacks`, `hold` or `stop` runs against the daemon. Without it, a text that
never appears holds the driver until the runner's case timeout, and the runner
ends the driver with SIGKILL, so the failure carries no transcript. A `wait`
that reaches the bound fails with its step number, the session, the text, the
bound and the last 4096 bytes of that session's output, and its last line says
what to check. A daemon command that reaches the bound is killed, and the step
fails with the command that gave no answer; a `has` or `lacks` does not poll
again after such a read. The bound is three times the 20-second bound that
once expired while the editor wrote its durable config under load, the same
widening the runner gives a test budget under parallel load, and a third of
the 3-minute budget a 60-second test gets in a parallel run. No script waits
on a timed event longer than a few seconds, so no step sets a bound of its own.
After typing `quit`, the driver requires the client to close its terminal within
the separate 20-second drain bound. A client that stays alive fails with the
terminal transcript and is killed and reaped; the driver does not ignore that
read timeout and then wait indefinitely for process exit.
<!-- source: internal/test/fixture/plugin_fixture_session_editor.go -- sessionEditorRun, sessionEditorWaitFor -->
<!-- source: internal/test/fixture/plugin_fixture_session_editor_bound.go -- sessionEditorWaitBound, sessionEditorWaitFailure, sessionEditorDaemonRead -->
<!-- test: internal/test/fixture/plugin_fixture_session_editor_bound_test.go -- TestSessionEditorWaitFailsAtItsBound, TestSessionEditorWaitFailsAtItsBoundInANamedSession, TestSessionEditorFirstFrameFailsAtItsBound, TestSessionEditorDaemonReadFailsAtItsBound -->
<!-- source: internal/test/fixture/plugin_fixture_04_cli.go -- readPTYUntil04, readPTYUntilContext04 -->
<!-- source: internal/test/runner/runner_exec.go -- runOrchestrated -->

The client environment removes every case and separator spelling of an overridden
key before setting it. Otherwise the runner's dotted `ze.config.dir` outranks
`ZE_CONFIG_DIR` and sends client initialization into the daemon's locked store.
<!-- source: internal/test/fixture/plugin_fixture_04_cli.go -- overrideEnv04 -->

Other subprocess fixtures use `childEnvironment` or
`childEnvironmentAssignments` when overriding their private configuration store
or repository root. These helpers remove aliases before applying overrides;
appending `ZE_CONFIG_DIR` or `ZE_REPO_ROOT` alone does not isolate the child.
<!-- source: internal/test/fixture/fixture.go -- childEnvironment, childEnvironmentAssignments -->

The IRR-over-SSH reload fixture puts SSH and its BGP peer on different loopback
addresses so the runner's existing two-port lease also covers the IRR mock.
<!-- source: test/reload/bgp-filter-irr-loaded-over-ssh.ci -->

<!-- source: internal/test/fixture/plugin_fixture_session_editor.go -- sessionEditorDriver, sessionEditorArgs, parseSessionEditorScript, sessionEditorParseOpen, sessionEditorParseHold, sessionEditorHoldRead, sessionEditorKeys, sessionEditorRun, killSessionEditor -->
<!-- test: internal/test/fixture/plugin_fixture_session_editor_sessions_test.go -- TestParseSessionEditorScriptSessions, TestParseSessionEditorScriptHold, TestSessionEditorHoldRead, TestSessionEditorArgs -->

### Changing a live test that already passes

An edit to a `.ci` or `.et` under `test/` that removes an `expect=`, empties a
needle, or inverts a `reject=` is a weakening.
`internal/le/test/weakened` detects it, and a whole `.ci` file is one test, named by
its file stem.

Before the edit, an independent agent running the `ze-test-judge` skill judges
it, never the maintainer. On APPROVE the judge records its verdict with
`./le test weakened approve unit <dir>.<stem> reason "<the judge's verdict>"`, the edit is
made, and the commit carries one `Weakening-approved:` line for the test. The
full route is in `docs/contributing/testing.md`, "When a test must be weakened".

An RFC-tagged test is stricter still: any behavior change to it needs a
`ze-test-judge` approval recorded through `./le rfc approve`, and that approval also accepts the
test's weakening. See "RFC Requirement Tags"
below.

---
## Functional Suite Inventory

### Route policy and system-RIB placement

Route-policy daemon tests must exercise the configured system RIB in both
placements. The shared observer checks authenticated daemon identity, the
configured owner's state and the actual `ze plugin rib` descendant process.
An internal case requires no such child. Each case checks useful routes and
commands as well as placement, so an idle subprocess cannot establish parity.
<!-- source: internal/test/fixture/sysrib_execution_fixture.go -- sysribExecutionDriver, sysribExecutionPluginPlacement, sysribExecutionPluginChildren -->

The import drivers preserve the central and static subjects, then add kernel
observations, stored distance/tag values and policy reload. Connected tests
create real interface addresses and read their connected candidates. Main-table
static and central tests load both the interface monitor and connected producer
before requiring their gateway cover. Kernel absence checks sit beside a
permitted installed control and before/after cleanup checks.
<!-- source: internal/test/fixture/rib_import_daemon_fixture.go -- importPolicyDriver, importCentralKernel, importStaticReload, importConnectedDriver, importTagDriver -->

The companion system-RIB drivers cover runtime health, recursive next hops,
multipath/replay, distance apply/rollback and process restart. A source or
fixture test does not replace a daemon/kernel run. These drivers' `.ci`
carriers, and the import-chain ones above, live in `test/plugin/`. Each declares `option=needs-linux:caps=net-admin` and a private
`netns-link`, so the runner skips it outside the per-test namespace launcher,
and it runs in `./le test qemu netns suites plugin`, which names every one in
`netnsSelections`. Feature run records remain the authority for completed
real-path evidence.
<!-- source: internal/le/test/qemu/netns_linux.go -- netnsSelections -->
<!-- source: internal/test/fixture/sysrib_health_daemon_fixture.go -- sysribHealthDriver -->
<!-- source: internal/test/fixture/sysrib_recursive_daemon_fixture.go -- sysribRecursiveDriver -->
<!-- source: internal/test/fixture/sysrib_ecmp_daemon_fixture.go -- sysribECMPDriver -->
<!-- source: internal/test/fixture/sysrib_distance_daemon_fixture.go -- sysribDistanceDriver -->
<!-- source: internal/test/fixture/sysrib_restart_daemon_fixture.go -- sysribRestartDriver -->
<!-- source: internal/le/feature/runrecord.go -- RunRecord -->

The following additional carriers run in the same subset. Their fixture
source defines the assertion targets below.

| Carrier | Assertion target |
|---------|------------------|
| `sysrib-forked-producer-kernel` | Kill actual external static and independent SDK producers. Require scoped candidate/FIB withdrawal, survivor controls and useful recovery. |
| `sysrib-bgp-metric-callers` and `-forked` | Exercise actual internal/external BGP-RIB callers, recursive cost, resolved zero, missing/present AIGP and retained-input winner/kernel changes. |
| `sysrib-slow-reader-reset` | Stop the real external reader, acknowledge 8209 input routes, require daemon fencing while stopped, then recover current snapshot/replay and health in the same process. |
<!-- source: internal/test/fixture/sysrib_producer_daemon_fixture.go -- sysribProducerDriver -->
<!-- source: internal/test/fixture/sysrib_bgp_metrics_daemon_fixture.go -- sysribBGPMetricDriver -->
<!-- source: internal/test/fixture/sysrib_slow_reader_daemon_fixture.go -- sysribSlowDriver, sysribSlowCount -->

### Choosing functional tests

Native `le test <suite>` and `le test bgp <suite>` runners use the same
selection contract after the suite name: `--list`, `--all`, `--start ID`,
`--pattern TEXT`, or positional `ID_OR_NAME...`. This is not the
`le test functional <suite>` action surface: a suite action runs its whole
suite under its budget and takes no selector. `./le test functional plugin
--pattern data-` is refused before anything builds, and the refusal names the
suite's own runner, `./le test bgp plugin --pattern TEXT`. Type that form to run
some tests of a suite. A positional name selects that exact test; `--pattern`
selects every test whose id or name contains `TEXT` exactly as typed, in every
runner. It is not a regex or a glob, so `a|b` or `lg-*` matches no test, and it
never matches the `.ci` file path: the path starts with the checkout location,
so a pattern found there would select the whole suite. To run several named
tests, give each name as its own argument. A pattern that matches no test is
refused with `no tests matching pattern "TEXT"`, never run as an empty
selection, and the refusal names the rule and those two forms.
`--start` selects the named test and every later test in suite order.
`--list` prints each test as `N/TOTAL ID NAME`; ids are one-based positions,
so use the test name in saved commands. With no other selector it lists every
test of the suite, under a header opening with `Available`. With `--pattern`,
`--start`, `--all` or test names it lists exactly the tests that line would
run, in the order a run takes them, under a header opening with `Selected`:
`./le test bgp plugin --pattern lg- --list` answers which tests `--pattern
lg-` runs. There `N/TOTAL` counts the listed tests and `ID` stays the suite
id. A selector that matches nothing is refused as a run refuses it, never
listed as empty or as the whole suite. `--short-list` prints the ids of the
same tests.
<!-- source: internal/test/runner/selection.go -- Tests.Listed, TestSet.Listed, patternForms -->
<!-- source: internal/test/runner/base.go -- writeTestListHeader -->
<!-- source: internal/test/runner/record_collection.go -- Tests.List -->
<!-- test: internal/test/cli/cmd_bgp_selection_test.go TestListAloneListsEveryTest, TestListWithPatternListsOnlyTheMatches, TestListWithAnUnmatchedSelectorIsRefused, TestListWithTestNamesListsThoseTests, TestListWithStartListsFromThatTest, TestShortListWithPatternListsOnlyTheMatches -->
 Each run prints one completion line
per test with elapsed time, `N/TOTAL`, result, id and name, plus periodic
progress while tests are still running.
A direct `./le test <suite>` run executes the launcher's build of HEAD, so when a
fixture file it links differs in the working tree it prints a `stale le:` notice
before the first test, naming the files and the two commands that run the tree's
code (`docs/architecture/testing/runner-architecture.md`, "Which binaries a
fixture reaches").
<!-- source: internal/test/runner/stale.go -- findStaleBuild -->
<!-- source: internal/test/runner/selection.go -- Selection -->
<!-- source: internal/test/runner/selection.go -- patternMatches, errNoPatternMatch -->
<!-- source: internal/le/test/functional/actions.go -- refusedSelector -->
<!-- source: internal/le/test/functional/suites.go -- Suite.SelectCommand -->
<!-- source: internal/test/runner/display.go -- Status, TestFinished -->
<!-- source: internal/test/cli/cmd_web.go -- webMain parallel via ParallelRunner -->

| Suite | Command | Files | How it works |
|-------|---------|-------|--------------|
| Encode | `le test bgp encode` | `test/encode/*.ci` | Builds Ze and `le test peer`, starts peers, then checks BGP wire output from configured routes. |
| Plugin | `le test bgp plugin` | `test/plugin/*.ci` | Runs Ze with embedded process/API fixtures, injects commands or plugin events, then checks BGP, stdout/stderr, syslog, HTTP, decoded storage keys, or exported files. Live RFC 9552 BGP-LS receive-path proofs live here rather than in `test/decode/`, which accepts only offline `ze bgp decode` commands. `test/plugin/rfc7606-54-bgpls-override-propagates.ci` proves opaque propagation of unknown Link-State NLRI types (RFC 9552 Section 5.2). `test/plugin/bgp-ls-malformed-nlri.ci` proves skipable Link-State NLRI discard (TLV overrun, Section 5.1 descending TLV order, and Section 5.2.1.4 duplicate Node Descriptor sub-TLV) with survivor relay. It also proves BGP-LS Attribute (code 29) discard via `ATTR_TOMBSTONE` (code 252) and mixed-session NOTIFICATION 3/9 reset on Total NLRI Length overrun. Its `routeServerReplay13` observer shuts down cleanly after the `10.0.0.0/24` fence. |
| Parse | `le test bgp parse` | `test/parse/*.ci` | Runs foreground config validation commands and checks exit code plus stdout/stderr expectations. The RFC 4301 IPsec leaves are judged here without a dataplane: `ipsec-df-bit-treatment` (copy and clear accepted; set, a transport-mode peer and IPv6 endpoints refused), `ipsec-dscp-map` (copy, 0 and 63 accepted; 64 and a transport-mode peer refused), `ipsec-icmp-error-check` (true and false accepted, false kept by `ze config fmt`, which prints it as `disable`, a non-boolean refused) and `ipsec-icmp-type-selector-refused` (an ICMP type and code range accepted; a type under protocol 6, beside a port, above 255, a code with no type, a reversed code range, and an ICMP protocol of the other address family on an SPD entry or a peer traffic-selector refused). Two more judge the operator SPD: `ipsec-spd-order-total` (two overlapping `vpn ipsec policy` entries left at the default order 1000 refused, naming both entries and the `order` command that separates them; the same entries at distinct orders, or with disjoint local prefixes, accepted; two entries with one selector in one direction refused whatever their orders, per RFC 4301 Section 4.4.1 total ordering) and `ipsec-spd-discard-beside-default-peer` (a discard entry with the default direction and protocol accepted beside a policy-based peer with the default `icmp-error-check`; a bypass that carries ICMP errors in clear to that peer's remote selectors still refused). |
| Decode | `le test bgp decode` | `test/decode/*.{ci,test}` | Feeds BGP message bytes to decode commands and compares JSON output with volatile fields normalized. |
| Reload | `le test bgp reload` | `test/reload/*.ci` | Starts Ze, rewrites config, sends SIGHUP, then checks post-reload behavior. |
| UI | `le test ui` | `test/ui/*.ci` | Runs foreground CLI commands and checks terminal output and exit status. The three `bgp-decode-pcap-*` tests carry their capture as a base64 `tmpfs=` block, because `test/decode/` cannot express them: its driver pipes only a hexadecimal `stdin=` block, one line, to the `exec=` command. `bgp-decode-pcap-stdin` and `bgp-decode-stdin-hex` cover the standard-input forms: since 2026-09-07 the runner pipes a stdin block whenever the `-` belongs to a verb rather than to a daemon config argument (`routeStdinBlock`, `internal/test/runner/runner_exec_util.go`). Before that it replaced the first `-` in argv with a file and piped nothing, so `bgp-decode-stdin-hex` failed on a path where hexadecimal was expected and `bgp-decode-pcap-stdin` passed for a reason it does not assert (`plan/journal/green-that-could-not-have-been-red.md`). |
| Editor | `le test editor` | `test/editor/**/*.et` | Runs headless editor keystroke scripts through the CLI testing harness. |
| Managed | `le test managed` | `test/managed/*.ci` | Exercises managed config, hub, auth, and fleet workflows through `.ci` process tests. |
| L2TP | `le test l2tp` | `test/l2tp/*.ci` | Runs L2TP control-plane scenarios over loopback UDP with fake test plugins where needed. |
| Firewall | `le test firewall` | `test/firewall/*.ci` | Exercises firewall configuration and daemon behavior through `.ci` process tests. |
| Policy | `le test policy` | `test/policy/*.ci` | Exercises policy-routing configuration and daemon behavior through `.ci` process tests. |
| IPsec | `le test ipsec` | `test/ipsec/*.ci` | Exercises the `vpn ipsec` show, monitor, and clear surfaces and the IKEv2 SA lifecycle through `.ci` process tests. `ipsec-eap-nak-unacceptable-type` reads the daemon log after an authenticator offered an EAP method the peer does not run, so an operator sees the type Ze asked for instead of a dead SA. `ipsec-eap-md5-challenge` runs `authentication { mode eap-md5 }` on both daemons, so an operator reaches EAP MD5-Challenge and the tunnel establishes. Its AUTH payloads come from SK_pi and SK_pr, which RFC 7296 Section 2.16 prescribes for a method that establishes no shared key. The tests that read the kernel XFRM tables declare `option=needs-linux:caps=net-admin`, run under QEMU, and share the `ipsec-xfrm` exclusive group described below. Two of them read Ze's own kernel read-back surface: `ipsec-show-dataplane-kernel` asserts that `show vpn ipsec dataplane sa` names the ESP transform and the addresses the test configured, and stops naming them after `clear vpn ipsec sa`, which is a transition rather than a state; `ipsec-show-sa-counters` asserts that `show vpn ipsec` reports `counters-known` true and NUMERIC byte counters, where 0 is the kernel's true count for a tunnel no packet crossed and null is the failure it discriminates. `ipsec-dataplane-show` is their unprivileged sibling: under the noop backend every dump reports that the backend cannot enumerate, which is reachability evidence and never kernel evidence. Three cover the RFC 4301 per-SA options and the ICMP selector on a real kernel: `ipsec-sa-options-kernel` reads `df-bit` clear and `dscp-map` 0 back from the outbound state and `icmp-error-check` false from the inbound one, each from the kernel's own flags; `ipsec-dscp-map-linux-refused` reloads a peer with `dscp-map 46` and expects the commit refused, because Linux XFRM writes the outer DSCP only as a copy or 0; `ipsec-icmp-type-selector` reads two operator `vpn ipsec policy` entries back from the SPD with their `icmp-type` and `icmp-code`, a code range held as one masked block. `ipsec-spd-forward-bypass-projected` covers RFC 4301 Section 7.4 on Ze's kernel, whose K1 receipt carries capability bit 3: a reload that adds a port-scoped bypass for a protected subnet is accepted, and `show vpn ipsec dataplane policy` reads back its FWD decision with its port and its FWD gate. The refusal on a kernel without bit 3 is proven by unit tests over dataplane doubles, because every QEMU guest boots Ze's kernel. |
| Web | `le test web` | `test/web/*.wb` | Runs `.wb` browser scripts in parallel (cap 4) with a per-test server and an isolated `agent-browser --session`. `option=server:kind=` picks which of Ze three htmx interfaces the test drives: the web UI (default), the looking glass (a daemon plus a `le test peer` sink, so its pages have a session to report), the looking glass with a failing engine (`lg-no-engine`, served by `le mock lg`), the chaos dashboard (`le chaos run`), the web UI on a running daemon (`daemon`, whose commits reach the confirmed-commit window), or the web UI of a hub with one connected managed device (`fleet-hub`). `recorded-config-save.wb` is also the web-config demo's validator/recorder journey: real login, edit, Save, reviewed diff, confirmation and fresh readback; recording alone adds a settled WebP capture. |
| Install | `le test install` | `test/install/*.ci` | Exercises offline install command and installer helper behavior. |
| Static | `le test static` | `test/static/*.ci` | Exercises static route installation and reload add/remove behavior. |
| Traffic | `le test traffic` | `test/traffic/*.ci` | Exercises traffic-control configuration and daemon behavior. |
| Flow export | `le test flow-export` | `test/flow-export/*.ci` | Exercises sFlow, NetFlow, and IPFIX export behavior. |
| BFD | `le test bfd` | `test/bfd/*.ci` | Exercises the BFD surface an operator reaches on a running daemon. `bfd-detection-interval` reads back the RFC 5880 Section 6.8.4 detection time and the Section 6.8.3 slow-start transmit interval of a configured session through `show bfd \| limit address <peer>`. The suite exists so an RFC 5880 / 5881 / 5883 requirement has a `.ci` home whose verify tier the run list grants; the BFD tests that predate it stay in `test/plugin/`. |
| DHCP server | `le test dhcp` | `test/dhcp/*.ci` | Exercises the DHCP server's address-pool surface through `ze config validate`, which is where the plugin's in-process config verifier runs. `dhcp-range-inside-subnet` accepts a pool and a static mapping inside their subnet and refuses each way out of it. A live DHCP exchange needs a privileged bind on UDP 67 and is not reachable from an unprivileged gating run. |
| VRRP | `le test vrrp` | `test/vrrp/*.ci` | Exercises the vrrp YANG augment under interface units, the plugin's cross-leaf verifier (mandatory vrid and its 1..255 range, duplicate vrid or virtual-address per unit+family, the operator-assigned priority 255 rejection, the version-dependent interval encodings, accept-mode as VRRPv3-only, the `checksum` leaf (rfc5798-compatible valid on VRRPv3, refused beside version 2, an unknown form refused), the IPv6 first-address link-local rule, `track` on the address-owner group, a zero `priority-decrement`, and the VPP backend rejection), and the doctor/explain surface. Five tests read the macvlan of a group and its address back from the kernel after a reload or a change of the card: `vrrp-group-added-by-commit.ci`, `vrrp-refused-commit-keeps-the-gateway.ci`, `vrrp-interface-renamed.ci`, `vrrp-bridge-deleted-with-its-group.ci` and `vrrp-card-replaced.ci`, where a second Ze is the other router. `vrrp-accept-mode.ci` and `vrrp-track.ci` read the dataplane: the first reads the `ze_vrrp` drop rules back and probes the virtual address with a UDP datagram, the second flaps a tracked veth and reads the advertised priority byte off an AF_PACKET capture on the parent's veth peer (`vrrp/vrrp-track-setup` and `vrrp/vrrp-track-driver`, `internal/test/fixture/vrrp_track_linux.go`). Each command asserts its own exit code via `cmd=...:exit=N`, because `expect=exit:code=` only ever reaches a file's last quick-exit `ze` command. Tests that boot a daemon carry `option=needs-linux` and run only under QEMU. |
| Containers | `le test container` | `test/container/*.ci` | The suite of the containers Ze runs from OCI images. The QEMU guest runs it serially, as root in the guest's root namespace (`vmSuites` in `internal/le/test/qemu/alltests.go`), because its tests share the control group parent and the mount directory. A test that starts a container carries `option=needs-linux:caps=sys-admin`, and its test store lives under `/run/ze-container-test-$PORT`. The suite supplies release evidence and is not in the gating run. |
| VPP | `le test vpp` | `test/vpp/*.ci` | Runs stub-backed VPP scenarios and checks the stub request log. |
| L2TP wire | `le test wire l2tp` | `test/l2tp-wire/*.ci` | Exercises L2TP wire-level encode/decode and malformed-packet handling. |
| IS-IS wire | `le test wire isis` | `test/isis-wire/*.ci` | Exercises IS-IS wire-level decode and malformed-PDU handling. |
| OSPFv2 wire | `le test wire ospf` | `test/ospf-wire/*.ci` | Exercises OSPFv2 packet/LSA wire-level decode and malformed-packet handling. |
| OSPF | `le test ospf` | `test/ospf/*.ci` | Exercises release-gate OSPF config validation, interface ISM config leaves including passive and loopback records, NSM config leaves including `mtu-ignore`, LSDB flooding/retransmit/purge logic, SPF route installation via Loc-RIB/sysrib ECMP membership updates, inter-area ABR Type 3/4 summary origination, area ranges, summary withdraw, border-router snapshots, daemon route snapshot wiring, distance arbitration, and raw-socket doctor diagnostics, the RFC 3101 NSSA default route through the operator's `show ospf database \| limit type nssa-external` subview (`ospf-nssa-abr-default.ci` for the border-router default with no `default-originate` leaf, `ospf-nssa-internal-default.ci` for the forwarding-address precondition on an internal router, and `test/ospfv3/ospfv3-nssa-abr-default.ci` for the OSPFv3 `0x2007` NSSA-LSA), plus the RFC 5250 opaque carrier, RFC 3630/5392 Traffic Engineering, the RFC 7770 Router Information LSA (`ospf-ri-*.ci`, and `test/ospfv3/ospfv3-ri-originate.ci` and `test/ospfv3/ospfv3-ri-receive.ci` for the v3 engine), and the RFC 7684 Extended Prefix/Link Opaque LSAs (`ospf-ext-register.ci`, `ospf-ext-prefix-originate.ci`, `ospf-ext-link-originate.ci`, `ospf-ext-prefix-receive.ci`, `ospf-ext-subtlv-hook.ci`, `ospf-ext-decode.ci`), with FRR interop scenarios (`ospf-ri-frr`, `ospfv3-ri-frr`, `ospf-ext-prefix-link-frr`) run under QEMU. |
| Chaos | `le test bgp chaos` | `test/chaos/*.ci` | Runs Ze plus chaos peers end-to-end through the BGP `.ci` runner. Each test execs `le chaos run`; the run compiles the le personality (`ze_le` and every gate `feature-gates.txt` declares) into its temp directory. The daemon `le chaos run` forks is the runner's own `ze`, found as `ze` on the child PATH. |
| Chaos web | `le test bgp chaos-web` | `test/chaos-web/*.ci` | Runs chaos dashboard HTTP endpoint checks through the BGP `.ci` runner. Each test execs `le chaos run --in-process --web`, against the same le build as the chaos suite. |
| ExaBGP compatibility | `le test exabgp` | `test/exabgp-compat/{encoding,api,old-4.2,old-5.0}/*.ci` | Runs the ExaBGP compatibility fixtures through the Go `le test` runner, starts the mock BGP peer, runs the ExaBGP wrapper client, and checks the expected wire output. |
| Runner | `le test runner` | `test/runner/*.ci` | Exercises the `.ci` orchestration grammar and the native verify-freshness, a commit never refused for a red (`commit-not-refused-for-a-red`), the derived push debt (`commit-push-needs-no-verify-record` and `commit-push-script-rechecks` drive `./le commit push` and its push-only script with no verify record, `verify-worktree-cut-sweep` writes the green record a full or cut verification earns, `verify-records-at-asking-root` shows the green and scoped records land at the asking root and change nothing a push owes, `commit-attest-empty-commit` and `commit-review-owed-trailer` answer a person act from the commit trailers), in-flight failure-query, change-set-selection and derived-artifact fixtures (`le-derived-artifact-lifecycle` drives `le ai hooks` over a scratch checkout: session startup leaves the artifact absent, its first named read renders it, a write to one of its inputs removes it, and a later named read rebuilds it before that command runs; `le-rfc-ledger-is-derived` walks the same loop for the five RFC outputs, and runs `./le rfc check` over a tree holding none of them to prove the gate judges the summaries rather than a page). The compiled Go fixtures use throwaway Git repositories and need no interpreter. |
| Smoke | `le test smoke run` | `<plugin package>/testdata/smoke.ci` | Starts each selected registered plugin from its own fixture against a race-instrumented `ze` binary in in-daemon (`internal`) and separate-process (`external`) modes. Verifies `show system subsystem list \| json` before and after the hold window. Fails on crash records, runtime crash signatures, startup refusals, mid-hold exits, or unclean stops. See [`architecture/testing/smoke-run.md`](architecture/testing/smoke-run.md). |
<!-- source: internal/test/cli/cmd_bgp.go -- BGP suite routing -->
<!-- source: internal/le/test/smoke/actions.go -- actions, RunSmoke -->
<!-- source: internal/test/cli/ci_runner.go -- shared .ci suites -->
<!-- source: internal/test/cli/cmd_editor.go -- .et suite runner -->
<!-- source: internal/test/cli/cmd_web.go -- .wb suite runner -->
<!-- source: internal/test/cli/cmd_vpp.go -- VPP stub-backed suite runner -->
<!-- source: internal/test/cli/cmd_exabgp.go -- ExaBGP compatibility runner -->
<!-- source: internal/test/fixture/plugin_fixture_13.go -- routeServerReplay13 -->

The `le-rules-answers` UI fixture selects each child checkout after removing
every case and dot/underscore spelling of the inherited repository-root key.
Its registered renderer must change the selected fixture's authored rule bytes,
not an inherited checkout. The focused native regression supplies both roots
and checks that the foreign rule stays unchanged; it does not attribute the
historical render-update failure.
<!-- source: internal/test/fixture/ui_fixture_le_rules_answers.go -- uiLeRulesAnswersSetEnv -->
<!-- source: internal/test/fixture/one_off_proof_test.go -- TestRulesFixtureRootAliasesReachOnlyOwnedTree -->

An editor `.et` test's `option=timeout:value=<duration>` is its wall-clock
budget, 30s when the file declares none. `le test editor` and
`TestFunctionalETFiles` run the tests concurrently, so both multiply the budget
by `ParallelTimeoutHeadroom` (x3). The native suite owns one child process per
case. Cancellation first asks it to stop and capture diagnostics, then kills its
process group after the cooperative grace. The parent waits for actual reaping
and work-directory cleanup before publishing a result. Failure artifacts survive
outside the work directory. A kernel-stuck child is reported as cleanup-incomplete
while the foreground owner remains attached; it does not release its slot or
claim reaping. An invalid authored timeout fails instead of using a default.
<!-- source: internal/component/cli/testing/runner.go -- testBudget, runTestCase, timedOutError -->
<!-- source: internal/test/cli/cmd_editor.go -- runner.ParallelTimeoutHeadroom -->
<!-- source: internal/test/editorcase/parent.go -- Run, wait, finish -->

The internal `le mock editor-case` helper accepts an authored snapshot, an
absolute deadline and parent-owned resources through inherited descriptors.
It closes its models and store before writing its result. Its cooperative
cancellation cannot interrupt a blocked command. In-process `RunETFile` callers
retain synchronous ownership instead: their cooperative deadline cannot stop a
blocked command, and they never return while an abandoned worker keeps running.
Their timeout stacks are captured after model/store closure in a separate
`ze-editor-hang-stacks-*.txt` file, which survives working-directory removal.
The [runner architecture](architecture/testing/runner-architecture.md) describes
the descriptor protocol.
<!-- source: internal/test/editorcase/worker.go -- Main, run -->
<!-- source: internal/test/cli/cmd_editor.go -- runEditorTests -->

The checks, RFC, inventory, spec-status, consistency, discovery and doc-validity
UI fixtures execute the suite's native `le` binary over owned inputs instead of
rebuilding it or repeatedly scanning the moving checkout.
Selftest rows must be named, unique and passing; action help must retain the
required operations and their effects. Spec-status owns its specs and Git
history, checking records, ordering, dates, stale markers and argument refusal.
Inventory owns committed filesystem inputs and derives its plugin and schema
registries from the same resolved commit, rather than the running binary.
RFC action checks own a summary and tagged unit, stamp their audit through the
native CLI, and compare independent copies for writer parity. Tracked-build
rendering checks compile an owned committed module in
every production matrix flavor at the unchanged default package floor.

Consistency and discovery assert authored finding and package identities, not
minimum corpus sizes. Documentation validity freezes local registration
sources once while retaining the complete embedded YANG/RPC contract, and
checks valid and drifted claims. Discovery owns real Git history covering
committed-unpushed, staged, unstaged and untracked paths. Independent source,
documentation, publication, RFC and tracked-build gates still judge the full
repository; fixture isolation neither narrows those gates nor raises deadlines.
The placement fixture still runs its gates against the real checkout and
rejects repository violations.
<!-- source: internal/test/fixture/ui_fixture_le_checks_answers.go -- runLEChecksAnswers, leChecksPassedRows, leChecksBuildTree -->
<!-- source: internal/test/fixture/ui_fixture_le_rfc_answers.go -- leRFCAnswers, leRFCAnswersTree, leRFCAnswersCopyTree -->
<!-- source: internal/test/fixture/ui_fixture_le_inventory_answers.go -- runLEInventoryAnswers, inventoryOverAStillTree, leInventoryTree -->
<!-- source: internal/test/fixture/ui_fixture_le_spec_status_answers.go -- leSpecStatusAnswers, leSpecStatusTree, leSpecStatusExpectedRecords -->
<!-- source: internal/test/fixture/ui_fixture_le_consistency_answers.go -- runLEConsistencyAnswers -->
<!-- source: internal/test/fixture/ui_fixture_le_docvalid_answers.go -- leDocvalidAnswers, leDocvalidTree -->
<!-- source: internal/test/fixture/ui_fixture_le_discovery_answers.go -- leDiscoveryAnswers, leDiscoveryTree, leDiscoveryWiringTree -->
<!-- source: internal/test/fixture/ui_fixture_le_placement_answers.go -- lePlacementAnswers -->

The generator behavior fixture invokes `yang glue update` and
`plugin imports update` through the native `le` supplied on `PATH`. It then
runs the generated composition root in an authored module with no external
dependencies. It checks plugin initialization and the exact source bytes in the
generated YANG declarations. Adding a nested plugin and schema repeats the
proof. Module and toolchain downloads are disabled.
<!-- source: internal/test/fixture/one_off_proof_test.go -- TestToolFixturesReachTheirProducer, toolGeneratorSources, toolGeneratorRunProgram -->

### Plugin Smoke Suite (`./le test smoke`)

`./le test smoke` exercises every registered shipped plugin against a
race-instrumented `ze` binary (`-race`, `CGO_ENABLED=1`) using each plugin's
own `<package>/testdata/smoke.ci` fixture. It accepts four fixed verbs:

```bash
./le test smoke run                          # Run plugins reached by the change set
./le test smoke run plugin bgp-rib           # Run named registered plugin(s)
./le test smoke check                        # Verify every shipped plugin has a valid smoke.ci
./le test smoke selftest                     # Prove every fakecrash fault mode goes red
./le test smoke all                          # Run all shipped plugins + combined case (release/CI only)
```

For each runnable plugin, the harness executes both in-daemon (`internal`) and
separate-process (`external`, injecting
`bus { endpoint <name> { internal <name>; process separate; } }`) cases. Plugins
declaring `RunsInProcessOnly: true` run in-daemon and report separate-process
as `SKIP` (`RunsInProcessOnly`). Full architecture, selection rules, directives,
and verdict priorities are in
[`architecture/testing/smoke-run.md`](architecture/testing/smoke-run.md).
<!-- source: internal/le/test/smoke/actions.go -- actions, Answer, RunSmoke -->
<!-- source: internal/le/test/smoke/discover.go -- CheckFixtures -->
<!-- source: internal/le/test/smoke/selftest.go -- RunSelftest -->

### Per-suite wall-clock budget

Each suite runs under `timeout`, so a stuck subprocess cannot hold the run open.
`timeout` puts the suite in its own process group and signals the whole group,
which kills leaked `ze` daemons and mock servers with it.

| Variable | Default | What it sets |
|----------|---------|--------------|
| `ZE_SUITE_TIMEOUT` | `600s` | The budget a suite gets when it has no budget of its own. `timeout` accepts a bare number of seconds or an `s`, `m`, `h`, or `d` suffix |
| `ZE_SUITE_TIMEOUT_PLUGIN` | `1500s` | The `plugin` suite's own budget |
| `ZE_SUITE_TIMEOUT_APPLIANCE` | `840s` | The `appliance` suite's own budget |
| `ZE_SUITE_TIMEOUT_UI` | `1080s` | The `ui` suite's own budget |
| `ZE_SUITE_TIMEOUT_SMOKE` | `1260s` | The `smoke` suite's own budget |
| `ZE_SUITE_KILL_AFTER` | `10s` | How long after SIGTERM the group gets SIGKILL |
| `ZE_SUITE_WARN_PERCENT` | `80` | The percentage of the budget that makes a green suite print a warning |
| `ZE_COVER` | unset | Builds the subjects with `-cover` and gives each suite its own `GOCOVERDIR`, then reduces it to the packages the suite reached once the suite ends. It applies to a single suite and to `gating` alike, because both take the directory from one producer (`suiteCoverage`, `internal/le/test/functional/run.go`). Only a whole `gating` run publishes `tmp/ze-suite-map.json` |

Override any of them on the command line:

```bash
ZE_SUITE_TIMEOUT=1200s ./le test functional gating
ZE_SUITE_TIMEOUT_PLUGIN=1800s ./le test functional plugin
```

#### One suite's budget is its own

`ZE_SUITE_TIMEOUT` protects every other suite, so a slow suite must not raise
it for all of them. A suite that needs more wall clock gets a
`ZE_SUITE_TIMEOUT_<SUITE>` of its own instead, and `Suite.budget` answers with
that budget everywhere: the `timeout` that kills the suite, the runtime line,
the warning arithmetic, and the variable name the reports tell you to raise.

Four suites have such a budget today, `plugin`, `appliance`, `ui` and `smoke`. `plugin` holds 663
`.ci` tests, and it measured 855s on 2026-08-19 against the 600s shared cap that
had been killing it. The budget is derived from that measurement: the warning
point (80% of the budget) must sit 40% above 855s, or a busy box warns on every
run and the warning names no creep. That gives 855 * 1.40 / 0.80 = 1496s,
rounded up to the whole minute. The kill then lands at 1.75x the measurement,
which is a wedged suite and not a busy box.

The `appliance` suite's four QEMU proofs build and boot a real image. The suite
measured 469s alone on 2026-10-16, after the 600s shared cap had killed it. The
same derivation gives 469 * 1.40 / 0.80 = 821s, rounded up to 840s.

The `ui` suite keeps the 1080s it was given when five of its tests each ran
`le rfc check` over a private export of HEAD. They run it over a tree of one or
two RFCs now. In verify run 50208795881 on GitHub's 4-vCPU runner every other
`ui` test had finished after 711s, beside those five, so the suite should need
less than that. A complete measured run replaces the figure when one exists.

The `smoke` suite's 1260s is arithmetic, not a measurement. In the same run its
race build took about 230s and its 185 cases then ran one at a time at about 8s,
3s of it the hold. Six plugins run at once now, and a case that takes two of the
four cores for its other 5s gives 463s of cases, 693s in all, and
693 * 1.40 / 0.80 = 1213s, rounded up to the whole minute.

Adding a suite to that family is one line: a `budgetDefaults` entry in
`internal/le/test/functional/budget.go`. Setting `ZE_SUITE_TIMEOUT_<SUITE>` in
the environment gives any suite one with no edit at all, because the variable
name is derived from the suite's name.

The retired orchestration required four edits that a test had to hold in step,
since the budget could be spelled in one place and not another: the run would
then say 1500s while the kill landed at 600s.

`./le test functional gating` prints one runtime line per suite, and a table of all
of them at the end:

```
      suite plugin took 855s of its 1500s budget (57%)
      suite encode took 431s of its 600s budget (71%)

──── suite runtimes (default budget 600s, warning level 80%) ────
  plugin 855s of 1500s (57%)
  encode 431s of 600s (71%)
```

Two conditions get their own line. A suite that uses `ZE_SUITE_WARN_PERCENT` of
its budget prints `BUDGET WARNING` and stays green. A suite that reaches its
budget is killed, `timeout` returns 124, and the run prints `BUDGET EXPIRED`
with the suite name, the budget, and the variable that owns it:

```
BUDGET EXPIRED  suite plugin reached its 1500s wall-clock budget (ZE_SUITE_TIMEOUT_PLUGIN) and was killed. The test failures above are that kill, not the product.
```

Read that line before you read the test failures above it. A killed suite
reports the tests that were still running as failures, and those failures say
nothing about the product. The same expiry lands in
`tmp/ze-verify-failures.json` as a group of kind `timeout`.

A budget that is raised and never watched creeps back to its cap, so the
warning exists to make the creep visible while the suite is still green.
<!-- source: internal/le/test/functional/actions.go -- Answer -->

#### Stopping a run

A SIGINT or SIGTERM stops `gating` and a single suite where they are. Each
suite's `timeout` heads a process group of its own, and the stop kills that
whole group, so a suite or a daemon that ignores SIGTERM stops with it, and le
waits up to five seconds for the group to empty, naming any member left. The
in-flight suite's raw coverage is removed, no later suite starts, no suite map
is published, and the run's own throwaway binary set is removed. The run then
prints `functional: interrupted during suite <name>; <n> suite(s) not started`
and exits 130. The first signal restores the default handling, so a second
Ctrl-C ends le at once. A SIGKILL or the OOM killer runs none of this, and the
set is then left for the store trim, which removes a `testbin-pid-<pid>-<label>/`
whose run is over (`docs/contributing/running-commands.md`, "Scratch files"). The suite's group is
not the terminal's foreground group, so a suite reads no stdin.
<!-- source: internal/le/test/functional/actions.go -- signalRooted -->
<!-- source: internal/le/test/functional/run.go -- Execute, runPrepared, interrupted -->
<!-- source: internal/le/test/functional/actions.go -- Answer -->

---


## Unit Tests

Unit tests are standard Go `_test.go` files throughout the codebase. Running
all ~349 packages with `-race` takes ~5 minutes. During development, use
component-group targets to test only the area you changed:

| Command | Scope | Approximate time |
|---------|-------|------------------|
| `./le test unit bgp` | `./internal/component/bgp/...` | about 1:30 |
| `./le test unit core` | `./internal/core/...` | about 30 seconds |
| `./le test unit plugins` | `./internal/plugins/...` | about 40 seconds |
| `./le test unit config` | `./internal/component/config/...` | about 20 seconds |
| `./le test unit cli` | `./internal/component/cli/...` | about 10 seconds |
| `./le test unit installer` | `./internal/install/...` behind the `ze_installer` tag | about 10 seconds |

The first five groups run with the test-only `CGO_ENABLED=1 go test -race` path
on Linux and Darwin. These race-built test executables never ship or serve as
release/build evidence.

The `installer` group carries no `-race` flag and targets Linux. On another
host `go test` cross-compiles a Linux binary it cannot start, so the group runs
`go vet` over the same files. `./le test qemu all` runs them for real inside
the Alpine virtual machine.

### Property-based tests (stdlib `testing/quick`)

Invariant checks over generated inputs, using the standard library's
`testing/quick` (no third-party property engine). Each uses a fixed RNG seed and
a bounded iteration count so CI runs are deterministic and cannot time out. They
run in the ordinary unit passes (no build tag):

| Test | Package | Invariant |
|------|---------|-----------|
| `TestListenerConflictProperties` | `internal/component/config` | listener-conflict symmetry, port/family/protocol independence, wildcard dominance, `FindListenerConflict` ↔ pairwise equivalence (conflict is provably NOT transitive; `TestListenerConflictNotTransitive` pins the wildcard counterexample). |
| `TestMigrationRoundTripProperty` | `internal/exabgp/migration` | any valid ExaBGP config → migrate → serialize re-parses as valid Ze config with every neighbor preserved. |
| `TestForwardPoolOrderingProperty` | `internal/component/bgp/reactor` | batch order preservation, supersede-key determinism, malformed-body robustness, and exactly-once delivery under concurrent dispatch (`-race`). |
| `TestFilterChainRandomUpdatesProperty` | `internal/component/bgp/reactor` | `buildModifiedPayload` never panics and only emits well-formed UPDATE bodies over random payloads+ops; `LessOrder` is a strict total order. |

### Evidence / release-tier stress and perf tests (build-tagged, out of Thomas's release check)

Resource-heavy, host-dependent tests stay out of the pre-commit gate. Their
native integration actions supply the required build tags:

| Command | Test | Tag | What it drives |
|---------|------|-----|----------------|
| `./le test integration stress-web` | `TestWebConcurrentEditStress` | `stress` | Concurrent editor sessions mutate and commit one config under the race detector |
| `./le test integration stress-fleet` | `TestFleetManyClientsPerf`, `TestFleetHistorySetQueryCost` | `fleetperf` | 2,000 managed clients hold simultaneous sessions (`TestFleetManyClientsPerf`), and a 4,096-device 1-week history store serves two concurrent estate set-query streams alongside arriving sample reports (`TestFleetHistorySetQueryCost`) |
<!-- source: internal/le/test/integration/gates.go -- Table -->

The BGP route stress harness is a native integration action. It creates two
network namespaces, starts Ze or BIRD, and drives the exact five-scenario
registry with `le test peer --mode inject`. It needs root, `ip`, `ethtool`,
`tcpdump`, and BIRD for the baseline scenario.

```bash
./le test integration stress
STRESS_SCENARIO=03-session-flap ./le test integration stress
STRESS_SCENARIO=05-profile-1m ZE_PPROF=1 ./le test integration stress
STRESS_SCENARIO=05-profile-1m STRESS_PREFIXES=20000 ZE_PPROF=1 ./le test integration stress
```

The registry covers four bulk route counts from 100,000 to 1,000,000, sequential
IPv4 and IPv6 peers, ten flap cycles followed by a final injection, the BIRD
baseline, and the 1,000,000-route CPU, heap, and goroutine profile run.

Every Ze scenario runs a daemon built from the checkout at the start of the run,
into `tmp/stress/ze`, with the gate tags `feature-gates.txt` declares. The runner
never starts `bin/ze`, so a result always belongs to the tree it was run from,
and the report's `binary` field names the build. The first run as root compiles
with a cold build cache and takes minutes. A build that fails reports its exit
status and the last 20 lines it printed, from stderr, or from stdout when stderr
is empty.

Cleanup deletes both namespaces after every run, including a run that failed
before it created them. A deletion that fails counts as a cleanup error only
when the namespace's file under `/run/netns` is still there, and the report's
`cleanup-errors` then names the namespace left behind.

Every process the stress gates start (ze, BIRD, the test peers, tcpdump, the
profile curl, and the short commands such as `ip`, `birdc` and the DUT build)
runs in a process group of its own, and the kernel SIGKILLs it if the harness
dies, however the harness dies. A stop or a timeout signals the whole group, so
a child that started children of its own stops with them. Both gates, `stress`
and `stress-bird`, run their teardown when the harness receives SIGINT or
SIGTERM. A harness killed outright runs no teardown, so its two namespaces and
its `/tmp` files stay behind, holding no process. Nothing sweeps them yet.
<!-- source: internal/le/test/integration/stressbird_system.go -- realStressBirdSystem.Start, Run, realStressBirdProcess.Terminate, Kill -->
<!-- source: internal/le/test/integration/actions.go -- stressBirdGate, runStressGate -->
<!-- test: internal/le/test/integration/stressbird_death_linux_test.go -- TestStressHarnessKilledOutrightTakesItsChildren, TestStressStopReachesTheChildsWholeGroup, TestStressChildLivesWhileItsHarnessLives, TestStressRunTimeoutReachesTheWholeGroup -->
<!-- test: internal/le/test/integration/stressbird_test.go -- TestStressBirdGateRunsUnderTheSignalContext -->

The profile scenario, `05-profile-1m`, drives the three paths perf round 3
changed (`docs/architecture/perf-round-3.md`), which a lone injector into a DUT
that keeps its routes never reaches:

| Path | What the scenario does |
|------|------------------------|
| Every per-UPDATE path below | the injector sends one prefix per UPDATE (`--inject-per-update 1`), and each UPDATE carries its own MED and COMMUNITIES, both derived from the message index (`--inject-vary-attrs`), so no two UPDATEs share an attribute set |
| Filter delta, import and export | `STRESS-IMPORT` and `STRESS-EXPORT` modify policies rewrite every UPDATE |
| eBGP forwarding with the local AS prepended | `bgp-rs` relays every route to `receiver`, an eBGP `le test peer --mode sink` at 172.31.0.4, AS 65200 |
| `Community.AppendText` | once the injector has sent its last byte, the runner probes the best table through the looking glass (`/api/looking-glass/routes/table/ipv4%2Funicast?limit=1`) once a second until it holds a route, then fetches the whole table, which renders the communities the import policy added |

The filter, the payload rebuild and the forwarding run once per UPDATE, not
once per prefix. Packed to the 4096-octet limit, 20,000 prefixes travel in 21
UPDATEs and those paths never show in a CPU profile, which is why the scenario
sends one prefix per message. The full run is 1,000,000 UPDATEs plus the
End-of-RIB, 65 octets each (19 of header, 4 of length fields, 38 of
attributes, 4 of NLRI), about 65 MB on the wire; a `prefixes 20000` smoke is
20,000 UPDATEs. The report's `rounds[].metrics.messages` counts them, the End-of-RIB included.

The probe exists because the last byte reaches the DUT's socket before the RIB
has stored a route: a fetch made at that moment renders an empty table. The
report lists the fetch under `queries`, with the bytes it answered and the
route total under `routes`. A table still empty when the round's timeout runs
out fails the run, and so does a fetch that fails or answers no bytes. `STRESS_PREFIXES` replaces every Ze round's prefix
count, for a smoke run that proves the wiring without the full load. It does
not change the BIRD baseline, and a measurement leaves it unset.
<!-- source: internal/le/test/integration/stress.go -- native scenario registry and runner -->
<!-- source: internal/le/test/integration/stress.go -- buildZe, stressReach, queryRIB, awaitBestRoutes -->
<!-- source: internal/test/peer/inject.go -- InjectSpec.PerUpdate, InjectSpec.VaryAttrs, writeVaryAttrs -->
<!-- source: test/stress/scenarios/05-profile-1m/ze.conf -- profile scenario policies and receiver -->
<!-- source: internal/le/test/integration/stressbird.go -- BIRD baseline runner -->
<!-- source: internal/le/test/integration/stress.go -- stressBuildFailureMessage -->
<!-- source: internal/le/test/integration/stressbird.go -- cleanup, stressNamespacePath -->

A host that has no network namespaces or no root, macOS in particular, runs the
same harness inside the QEMU guest. One command boots the guest, runs the
scenario there as root, and copies the JSON report, every profile the report
lists and the DUT binary into an empty host directory:

```bash
./le test qemu stress scenario 05-profile-1m pprof output tmp/perf-ac1
./le test qemu stress scenario 05-profile-1m prefixes 20000 pprof output tmp/stress-smoke
```

It refuses a host whose hypervisor it cannot open rather than measure under
software emulation. The guest, its packages and the macOS status are in
`docs/architecture/testing/qemu-integration.md`, "Running the BGP stress
harness in the guest".
<!-- source: internal/le/test/qemu/stress.go -- stressAction, runStressGuest, copyStressEvidence -->

### netlab template render check (`./le test netlab check`, out of Thomas's release check)

`deploy/netlab/` mirrors the netlab daemon integration: the daemon definition, the
Jinja2 templates that emit ze configuration, one reference topology, and the committed
render under `deploy/netlab/golden/`. The check builds a scratch lab from that mirror
and runs `netlab create`. It then compares each rendered node configuration against its
golden file, and runs `ze config validate` on each golden. It never writes to the
golden file. `./le test netlab update` rewrites the golden files.

It is out of Thomas's release check, `./le verify current`, because it needs netlab installed, and that check must run on
a machine that has neither netlab nor Jinja2. **A missing netlab is an error exit, not a
skip:** a check that passes without its dependency reports "no drift" about a render it
never performed. `NETLAB=/path/to/netlab` names a specific install.

`test/plugin/netlab-lab-profile.ci` is the second half and runs inside the normal plugin
suite, because it needs no netlab. It reads `deploy/netlab/golden/r3.conf` through
`ZE_REPO_ROOT`, starts a daemon from it, logs in as the user that render declared, and
parses `show bgp peer | json compact` with `json.loads`. The render check proves the
templates still emit what ze accepts. The functional test proves ze still runs what they
emitted.
<!-- source: internal/le/test/netlab/actions.go -- Actions -->
<!-- source: test/plugin/netlab-lab-profile.ci -- golden read, daemon start, json compact -->

### Allocation-ceiling gate (`./le verify deps alloc`)

`./le verify deps alloc` runs the curated hot-path `ReportAllocs`
benchmarks registered in `perf.PerfSamples` with `-benchmem` at a bounded
benchtime and enforces each sample's `allocs/op` and `B/op` ceilings.
Allocation counts and bytes per operation are machine-independent. A hot-path
benchmark opts in through a single row in `perf.PerfSamples` (which also
populates `perf.AllocCeilings` and `allocPackages`); the gate fails closed when
a registered benchmark is absent from the output.

The filter entries run the compiled export chain in
`internal/component/bgp/reactor/filter_library_test.go`, not the removed text filter.
`BenchmarkFilterDispatch_ZeroAlloc` reads LOCAL_PREF and requires acceptance
without a wire override; a negative control also proves that its member rejects
a nonmatching value. `BenchmarkFilterModifyEgress` sets LOCAL_PREF, strips
private ASNs and prepends the local AS twice, then requires the complete expected
UPDATE bytes, including the retained AS_SET, communities and NLRI. Both check
that the received bytes remain unchanged. Compilation and fixture construction
stay outside their measured loops. Their retained allocation ceilings are zero
and six; historical text-path timings are not measurements of these producers.
<!-- source: internal/component/bgp/reactor/filter_library_test.go -- BenchmarkFilterDispatch_ZeroAlloc, BenchmarkFilterModifyEgress, libraryModifyBody -->

Timing regressions run separately through `./le perf samples record` /
`./le perf samples report` (for fast Go hot-path loops) and
`./le perf track --check` (for the Docker DUT suite via `./le perf run`).
<!-- source: internal/perf/allocgate.go -- AllocCeilings, checkAllocCeilings -->
<!-- source: internal/perf/samples.go -- PerfSamples, SamplePackages, CheckSampleCeilings -->
<!-- source: internal/le/verify/deps/verifydeps.go -- allocPackages -->
<!-- source: internal/le/verify/deps/actions.go -- Actions -->
<!-- source: internal/le/perf/actions.go -- perf run, perf samples, perf track -->

### Privileged kernel-state tests under QEMU (`option=needs-linux`)

Editor `.et` tests also accept `option=needs-linux[:caps=<tokens>][:lacks-caps=<tokens>]` and
`option=exclusive:group=<name>` through the shared resource parser. An unavailable
capability skips the case before editor startup. Malformed declarations and
invalid or overflowing timeouts fail discovery. If capability probing fails,
admission reports the probe cause as a failure rather than guessing presence or
absence. The editor runner does not
select a guest or grant capabilities automatically. Its exclusive lease remains
held until the owned child is reaped and case cleanup finishes.
<!-- source: internal/test/cli/cmd_editor.go -- discoverEditorTests, runEditorTests -->
<!-- source: internal/test/runner/record_parse_option.go -- ParseResourceOption -->

`.ci` tests tagged `option=needs-linux` skip on non-Linux hosts and unprivileged
Linux, then run as root inside `./le test qemu all`. CAP_NET_ADMIN and real
interfaces are available in that guest. The skip reason ends with the host
command that boots the guest for that one test,
`./le test qemu ci test test/<dir>/<name>.ci`. `TestCapabilityGatedTestsHaveANativeVMHome`
fails when a capability-gated test has no registered QEMU path. A test that
proves what an unprivileged daemon meets declares the capabilities ze must not
hold instead, `option=needs-linux:lacks-caps=net-bind`, and skips wherever ze
would hold one, the QEMU guest included
(`docs/architecture/testing/ci-format.md`, "Capabilities the daemon must not
hold").
<!-- source: internal/le/test/qemu/alltests.go -- allTestsRun -->
<!-- source: internal/test/runner/record_parse_option.go -- parseOptionNeedsLinux, capability gate -->
<!-- source: internal/test/runner/record_parse_option.go -- parseOptionNeedsLinux, caps=net-admin gate and skip reason -->

`caps=` takes a comma-separated list, and `capsRequired`
(`internal/test/runner/caps.go`) is the one table that maps each token to the
capability bits the probe tests.

| Token | Capability | What needs it |
|-------|-----------|---------------|
| `net-admin` | CAP_NET_ADMIN | interfaces, netlink sockets, nftables |
| `net-bind` | CAP_NET_BIND_SERVICE | binding a port below 1024, which `le mock dns` does on 53 |
| `net-raw` | CAP_NET_RAW | raw and packet sockets (ping, traceroute) |
| `bpf` | CAP_BPF | loading eBPF programs and creating maps |
| `sys-time` | CAP_SYS_TIME | setting the system clock, which the NTP restart carrier does |

<!-- source: internal/test/runner/caps.go -- capsRequired -->

The probe reads the runner's own effective set, which is the answer while the
runner and ze share one credential. The per-test netns mode breaks that: the
runner is root and ze is dropped to `ZE_TEST_UID`, holding only the file
capabilities the QEMU harness writes on its copies of `ze` and `ze-stripped`.
That grant is the set the systemd unit gives a non-root daemon:
`netnsDaemonCapBits` (`internal/test/runner/caps.go`) derives it from
`privilege.DaemonCapabilities` (`internal/core/privilege/capabilities.go`),
`NetnsDaemonSetcap` derives the setcap text from it, currently
`cap_net_admin,cap_net_raw,cap_net_bind_service,cap_bpf+ep`, and in that mode
the gate also judges each declared token against it. A test that declares a
capability outside the grant (today only `sys-time`) is skipped before ze
starts, with a reason naming the missing capability and the declaration to
edit. `cap_bpf` is in the grant because the IPsec plugin's default `vpn ipsec
application-override deny` guard creates an eBPF map; without it the XFRM tests
that declare `caps=net-admin,bpf` failed at stage Config with EPERM.
<!-- source: internal/test/runner/caps.go -- netnsDaemonCapBits, daemonCapBits, NetnsDaemonSetcap, netnsDaemonMissing -->
<!-- source: internal/core/privilege/capabilities.go -- DaemonCapabilities -->
<!-- source: internal/test/runner/record_parse_option.go -- applyNetnsDaemonCapsGate -->
<!-- test: internal/test/runner/caps_netns_test.go -- TestNetnsDaemonSetcapNamesTheGrant, TestNetnsModeGateRefusesACapOutsideTheGrant -->

The private `le` fixture copy receives that same set plus `CAP_KILL` and
`CAP_SYS_PTRACE`, through `NetnsFixtureSetcap`. The first permits cancellation
and reaping of an owned privileged helper; the second permits direct procfs
identity reads of a nondumpable setcap daemon. Both belong only to the test
process controller; neither daemon copy receives them, and `caps=` continues
to judge the daemon's production grant. The namespace role always uses numeric
UID1000, while the guest's cidata account has the host owner's UID. Direct
inspection therefore works even when UID1000 has no passwd or sudo account.

In that mode every process of a test runs as `ZE_TEST_UID`, as every process
of a test runs as one user on a developer's host: ze, and every helper the
runner starts (scripts, interpreters, `le` fixtures, the peer, background
processes). A helper that runs `ze cli` therefore opens the store the daemon
created as its owner; as root it was refused with `database owner 1000, caller
0: run maintenance as owner 1000`. Each helper also holds the `le` copy's grant
above as ambient capabilities, so `ip link set lo up` or a fixture that programs
the namespace keeps the authority it held as root, while ze gets the credential
alone and keeps its file capabilities. A `go test` over the module's packages
runs in the checkout, shares nothing with the daemon and writes the runner's
build cache, so it keeps the runner's credential. A test that declares
`option=needs-linux:daemon=root` keeps every process root.
<!-- source: internal/test/runner/netns_child.go -- netnsTestDropped, netnsChildDropped, dropNetnsChild -->
<!-- source: internal/test/runner/netns_child_linux.go -- grantHelperCapabilities -->
<!-- test: internal/test/runner/netns_child_test.go -- TestANetnsHelperOfADroppedTestRunsAsTheTestUser, TestADaemonRootTestKeepsEveryChildRoot, TestOutsideNetnsModeNoChildIsDropped, TestARepositoryStepOfADroppedTestKeepsTheRunnerCredential -->
<!-- test: internal/test/runner/netns_child_linux_test.go -- TestADroppedHelperHoldsTheFixtureGrantAndZeOnlyItsOwn, TestTheFixtureGrantBitsAreTheDaemonGrantPlusProcessControl -->
<!-- source: internal/test/runner/caps_fixture.go -- FixtureProcessControlCapability, NetnsFixtureSetcap -->
<!-- source: internal/test/runner/caps_fixture_inspection.go -- FixtureProcessInspectionCapability -->
<!-- test: internal/test/runner/caps_fixture_test.go -- TestNetnsFixtureSetcapAddsOnlyProcessControl, TestNetnsFixtureSetcapKeepsTheDaemonGrant -->
<!-- test: internal/test/runner/caps_fixture_inspection_test.go -- TestNetnsFixtureSetcapCarriesAccountIndependentInspection -->
<!-- test: internal/le/test/qemu/netns_fixture_capabilities_test.go -- TestNamespacePreparationKeepsFixtureProcessControlOffDaemons -->
<!-- test: internal/le/test/qemu/netns_fixture_inspection_test.go -- TestNamespacePreparationMakesInspectionIndependentOfAccounts -->

Route-policy fixture link and foreign-route mutations pass only the observer's
existing `CAP_NET_ADMIN` to their owned `ip` child as an ambient capability.
The child keeps the observer's numeric identity. This also supplies the
inheritable capability iproute2 checks before retaining network authority.
Each mutation takes ten percent of the published case budget, with a fifteen
second fallback for a standalone fixture; earlier caller and cleanup deadlines
still win. The child owner joins cleanup and limits each mutation-command stream
to 8192 bytes. Kernel inspection commands
retain their complete table output and remain independent assertions.
<!-- source: internal/test/fixture/rib_import_command_fixture.go -- importCommandOutputLimit, importCommandCapture -->
<!-- source: internal/test/fixture/rib_import_command_linux.go -- importCommandAttributes -->
<!-- test: internal/test/fixture/rib_import_command_linux_test.go -- TestImportCommandRetainsOnlyNetworkAdministration -->
<!-- test: internal/test/runner/server_process_attributes_linux_test.go -- TestServerProcessPreservesCallerCredential -->

Route-policy process observers retain the same exact executable, ancestry and
NUL-delimited argument checks in this mode. A setcap daemon can be nondumpable,
so Linux may refuse its executable link to a non-root observer even when both
have the same UID. `sysribProcessExecutable` first reads that numeric PID's
`/proc/<pid>/exe` directly, using the fixture's inspection grant in namespace
runs. Outside that grant, only an `EACCES` refusal invokes the native guest's
`sudo -n readlink` identity primitive against the same path where the caller's
account permits it. The owned
helper first requires root ownership or effective `CAP_KILL`, so cancellation
can stop its privileged child; an absent or unreadable grant refuses before
starting sudo. It has a deadline of at most fifteen seconds, respects an earlier
observer deadline, caps each output stream at 8,192 bytes and accepts one exact absolute
executable path. Missing sudo, a refused command or malformed output fails the
observation; none means that the process is absent. Successful privileged reads
retain a warning explaining the original permission refusal. This test-only
inspection adds no daemon capability.
<!-- source: internal/test/fixture/sysrib_process_executable_fixture.go -- sysribProcessExecutable, readSysribProcessExecutable, runSysribExecutableCommand -->
<!-- test: internal/test/fixture/sysrib_process_executable_fixture_test.go -- TestSysribExecutablePermissionReadsSameNumericProcess, TestSysribExecutableOnlyPermissionEscalates, TestSysribExecutablePrivilegedReadKeepsParentDeadline -->
<!-- source: internal/test/fixture/sysrib_process_executable_control.go -- requireSysribExecutableChildControl -->
<!-- source: internal/test/fixture/sysrib_process_executable_control_linux.go -- sysribExecutableKillCapability -->
<!-- test: internal/test/fixture/sysrib_process_executable_control_test.go -- TestSysribExecutableMissingKillRefusesChild, TestSysribExecutableUnknownKillRefusesChild -->

The Linux integration cancellation case runs the fixture binary as a non-root
user with that fixture grant. Its real sudo child proves it became root,
publishes its identity and stops itself. The test checks the owned process
group, cancels the actual inspector and requires the pinned root process to
have exited after the join. A pidfd also reclaims that child if an ownership
assertion fails. A host that cannot provide the fixture grant reports a skip;
that is not the native guest's required execution evidence.
<!-- test: internal/test/fixture/sysrib_process_executable_cancellation_integration_linux_test.go -- TestSysribExecutablePrivilegedCancellationJoinsRootChild -->

#### A clamped path built by the test itself

A `.ci` that needs a path with a known MTU runs the daemon through the
compiled fixture `le test fixture plugin/clamped-path netns <prefix> [route-mtu
<octets>] [far-daemon <conf>]... [ipv6] [peer <namespace> <script>]...
[peer-after <file> <namespace> <script>]... [without-net-raw] run <argv...>`
(`internal/test/fixture/plugin_fixture_clamped_path_linux.go`). The fixture
builds three named network namespaces (`<prefix>-s`, `-r`, `-f`: sender,
router, far) joined by two veth pairs over netlink, the router's far link set
to 1400, forwarding on in the router, then forks the `run` command from a
thread it placed in the sender namespace, so the daemon inherits it. The near
link is 1600 so a 1528-octet probe leaves the sender and the ROUTER refuses
it, which is the answer under test. The fixture's exit is the daemon's, an
error when the daemon exits non-zero, and it removes the namespaces on every
exit. It is the last `cmd=` line under `expect=exit:code=0`, so the runner
waits for it, and the fixture plugin inside the daemon (`le test fixture
plugin/ping-do-not-fragment`) dispatches `show ping` and reads the payload.
`without-net-raw` drops `CAP_NET_RAW` from the fixture thread's bounding
set with `PR_CAPBSET_DROP` while keeping uid 0. The fixture first copies the
selected executable's bytes into a private directory. The guest's original
binary requests `CAP_NET_RAW` through its file capabilities, so Linux would
refuse to execute it after the drop. The copy has no file capabilities and
stays available until namespace teardown. The fixture reads the child's
`CapEff` from `/proc`, printing `DROPPED:` or refusing with `GUARD:` when the
bit is still held.

The clamped path widens the sender namespace's `ping_group_range`. The doctor
test uses `plugin/isolated-netns` to keep the kernel default in a fresh
namespace. It sets `option=env:var=DOCTOR_PIPE:value=|` and passes
`run ze doctor config probe.conf $DOCTOR_PIPE json` to the fixture. The
fixture expands the variable after le parses its own pipe chain, so ze
receives the literal pipe. No shell, `ip` or `capsh` is involved, which is what the
repository contract `TestNoPythonLeRemains` (`internal/le/contract_test.go`)
requires of a tracked `.ci`. The three tests are
`test/plugin/ping-do-not-fragment-reports-mtu.ci`,
`ping-do-not-fragment-unprivileged.ci` and `doctor-icmp-probe-missing.ci`,
which run in the QEMU guest. The ping tests declare
`option=needs-linux:caps=net-admin,net-raw,sys-admin:daemon=root` and the
doctor test `option=needs-linux:caps=net-admin,sys-admin:daemon=root`, so the
fixture runs as root and can create its namespaces and bring loopback up; a
fixture dropped to the test user cannot.
<!-- source: internal/test/fixture/plugin_fixture_clamped_path_linux.go -- clampedPathDriver, isolatedNetnsDriver, withoutFileCaps, runInNetns, confirmNetRawDropped -->
<!-- source: internal/le/le/root/leroot.go -- splitChain -->
<!-- source: internal/test/fixture/fixture.go -- Run -->
<!-- source: internal/test/fixture/plugin_fixture_ping_df.go -- pingDoNotFragment -->

The same fixture carries a BGP relay over a real routed hop. `ipv6` adds an
IPv6 plane: `2001:db8:99:1::/64` on the near link, `2001:db8:99:2::/64` on the
far one, a fixed Link-Local address on each veth end (`fe80::99:1:1` on the
sender's `sr0`, `fe80::99:1:2` and `fe80::99:2:2` on the router,
`fe80::99:2:1` on the far `fr0`), the routes both ways, and IPv6 forwarding in
the router, every address added NODAD so it is usable at once. `peer
<namespace> <script>` runs `le test peer <script>` in `sender`, `router` or
`far` before the command; `peer-after <file> <namespace> <script>` runs it
after the command, once `<file>` exists, which is how a sender waits for a
receiver whose script declares `option=established-file:path=<file>` (written
on the daemon's first UPDATE, its End-of-RIB). With any peer declared, the
peers decide the verdict: the fixture waits for each, prints `PEER-PASSED:
peer <namespace> <script>` as each exits zero, fails on the first non-zero
exit, fails when the command exits while a peer is still owed, and then stops
the command. `test/plugin/linklocal-only-multihop-withdraw.ci` uses it: an
injector in the router namespace, on Ze's link, relays a route twice through
Ze (route server, `next-hop:unchanged` export policy) to a receiver in the far namespace,
one router away; the receiver asserts the Global generation, then a withdrawal
of the Link-Local-only one, then a control route
(draft-ietf-idr-linklocal-capability Section 4).
<!-- source: internal/test/fixture/plugin_fixture_clamped_path_linux.go -- parseNetnsRunArgs, wireIPv6, runWithPeers -->

`plugin/rfc2545-joint-subnet case <name>` takes the same `netns`, `peer`,
`peer-after` and `run` arguments for a fixed three-namespace BGP matrix:
`same-link`, `split-link`, `entity-off-link` and `recipient-off-link`.
Here `sender` is speaker S, `router` is recipient P and `far` is announcer N.
The positive joins S's two veth ports through a bridge; the split case gives S
separate A/B prefixes, and each routed negative places one entity behind the
other. Before starting traffic the fixture reads back address ownership, prefix
lengths, veth peer indices and bridge attachments. S never owns N's advertised
Global or Link-Local. These are configured topology facts, not ND or liveness
requirements. N's link generates no Link-Local of its own, so `fe80::9` is the
only one it holds, and in `same-link` the fixture seeds S's neighbor table with
permanent entries for N's two addresses. There the control route names N's Global
alone, and S must add `fe80::9` to it (RFC 2545 Section 3), an address S reads
from that table only.

Both peer scripts MUST use `option=linger:value=true`. The source starts after
P's establishment marker, and P checks the complete MP_REACH field for the
subject and a subsequent different-MED control route. The control prevents a
timeout from standing in for completion; its different attributes prevent
coalescing with the subject. A bounded output observer reads the peer's existing
success and rejection markers, keeps both sessions open until completion, and
joins all children and output copiers before accepting the verdict. An internal
80-second deadline leaves ten seconds below the carrier's hard command deadline
for joining children and removing namespaces. Setup or deadline failures are not
protocol violations. This fixture does not exercise third-party origination's
missing Link-Local source, RFC2545-3-6.
<!-- source: internal/test/fixture/plugin_fixture_rfc2545_joint_subnet_linux.go -- jointSubnetDriver, configure, assertOwnership, seedAnnouncerNeighbor -->
<!-- source: internal/test/fixture/plugin_fixture_rfc2545_joint_subnet_process_linux.go -- runJointSubnetPeers, jointSubnetOutput -->

The closed `case replay` uses the same common-link construction with
S=`2001:db8::254`, N=`2001:db8::1`/`fe80::1` and P=`2001:db8::2`.
Its replay carrier retains the original complete live and replay UPDATE
assertions, rather than replacing the pair with a global-only expectation.
The plugin observer requests replay after the live sent counter advances, then
holds until teardown; only both peers' completed wire assertions release the
namespace fixture. This avoids treating the daemon's sent counter as proof that
the recipient has consumed either copy.
<!-- source: internal/test/fixture/plugin_fixture_01_adj_rib.go -- plugin01ReplayRFC2545 -->

`plugin/rfc2545-joint-subnet-frr` is a separate, fixture-specific independent
recipient for `same-link` and `split-link`; it does not replace the native
exact-wire carrier. Its ordered arguments are
`case NAME netns PREFIX port PORT runtime DIR output DIR ze PATH le PATH zebra PATH bgpd PATH vtysh PATH tcpdump PATH`.
The execution owner supplies a leased nonzero port, installed executable paths,
a fresh short local runtime directory for Unix sockets, and a fresh retained
output directory. The CLI parser converts the case token to a local numeric
scenario and the port to a 16-bit value. Capture/oracle checks use those typed
values directly; text is rendered only for human output and command/config or
legacy topology boundaries. Missing and unknown scenarios never select
split-link behavior. The fixture reuses the same S/P/N topology and ownership
readback, starts zebra and bgpd in P, and disables bgpd's learned-route kernel
installation with `-n`. It waits for the FRR recipient to establish and receive
an initial UPDATE before starting the lingering injector.
Socket existence alone is not configuration readiness: FRR 10.2.1 queues
configuration loading separately, and its neighbor query returns `{}` while
the default BGP instance does not exist. That documented state remains pending
under the existing deadline; it is never evidence of establishment. An explicit
`bgpNoSuchNeighbor: true` response is a recipient configuration/setup failure,
whereas null, unknown nonempty responses or missing/wrongly typed neighbor
fields fail as unsupported schemas. Injection still requires the configured
neighbor's `Established` state and a positive received-UPDATE count.
<!-- source: internal/test/fixture/plugin_fixture_rfc2545_joint_subnet_frr_oracle_linux.go -- jointSubnetFRRNeighborReady -->

The FRR oracle queries the subject and a separate completion prefix carrying
exactly community `65001:7`, requiring one path from S and exactly the expected
global address, plus `fe80::9` only in the common-link case. The control uses
RFC 1997's optional-transitive COMMUNITIES attribute: received MED cannot be
this external-hop marker because RFC 4271 Section 5.1.4 forbids propagating it
to another neighboring AS. FRR 10.2.1 reports the marker in
`paths[].community.list`; the object, list and singleton string must be present,
non-null and correctly typed, with exactly the explicit nondefault value.
These are received BGP fields, not next-hop reachability or FIB claims.
The parser follows FRR's documented
JSON and `bgp_route.c`/`bgp_vty.c` fields. Required fields must be present,
non-null and correctly typed before semantic checks; only an empty JSON object
means route absence. Unsupported installed schemas are setup failures, not RFC
failures. Version, raw JSON, generated configs, daemon logs and recipient PCAP
remain in the evidence directory. Capture uses tcpdump's `--immediate-mode`
for kernel delivery and `-U` for per-record savefile flushing; `-U` alone does
not drain libpcap's kernel queue. After JSON receipt, a separate capture-state
fence reads only changed, bounded savefile snapshots (at most 1 MiB), reuses
the existing TCP sequence reassembler, and requires one contiguous S-to-P
stream from OPEN through complete subject and control UPDATEs. It checks the
complete MP_REACH fields and exact control community, not marker substrings.
Incomplete PCAP records, partial BGP frames or TCP holes cannot pass; malformed
frames (including the OPEN version/length envelope and completion attribute
flags), capture truncation limits and unexpected withdrawals fail. Reordered
segments and identical retransmissions use TCP sequence reassembly, not arrival
order. The existing deadline bounds this fence without a sleep or extra traffic.

Only after that fence may the successful path stop capture. Long-lived children
are detached from execution-context cancellation: only the fixture's bounded
cleanup owner signals and joins them, rather than `exec.CommandContext` issuing
an automatic SIGKILL. Short-lived query commands retain their command deadlines.
Every exit path signals capture with SIGINT and allows three seconds to flush and join,
then forces termination with a further two-second join bound. Cleanup failures
retain the original oracle/setup error and are separately reported; a forced
capture termination cannot produce a passing evidence verdict. The execution
owner must additionally inspect the complete capture for exact wire fields and
absence of scoped withdrawals: the retained-route oracle alone cannot prove
that historical property. A queued child exit or an expired deadline cannot be
overridden by a ready predicate. Normal teardown joins children before removing
namespaces; non-capture children receive SIGTERM with a three-second join bound,
then SIGKILL with a further two-second bound if necessary. Forced termination or
a failed join is an evidence failure. The execution deadline is 90 seconds plus
bounded capture and child cleanup; the passing sentinel is emitted only after
both, and cancellation during either cleanup stage still makes the verdict fail.
<!-- source: internal/test/fixture/plugin_fixture_rfc2545_joint_subnet_frr_linux.go -- jointSubnetFRRDriver, runJointSubnetFRR -->
<!-- source: internal/test/fixture/plugin_fixture_rfc2545_joint_subnet_frr_oracle_linux.go -- jointSubnetFRRReady, jointSubnetFRRReceived, assertJointSubnetFRRRoute -->
<!-- source: internal/test/fixture/plugin_fixture_rfc2545_joint_subnet_frr_capture_linux.go -- jointSubnetFRRCaptureReady, jointSubnetFRRCaptured, jointSubnetFRRCapturedUpdate -->

The `show mtu` namespace tests use the same fixture, each with its own namespace
prefix and config names because the runner writes every test's `tmpfs=`
files into one directory. `test/plugin/show-mtu-host.ci` measures the far
address at 1400 `via ICMP` and lists every probe under `detail`;
`show-mtu-exhaustive.ci` passes `route-mtu 1300`, a host route to the far
address at that MTU in the sender namespace, so the honor-cache run answers
1300 `via local iface MTU` and the `exhaustive` run 1400 with the stale 1300
named beside it; `show-mtu-json.ci` checks the document every pipe renders
from; `show-mtu-no-ipsec-component.ci` checks a registered inventory holding
no tunnel answers `no-tunnels` (the not-registered half is a unit test,
because one `ze` links every component); `show-mtu-oversized-tunnels.ci`
passes two `far-daemon` configurations, which the fixture starts in the far
namespace on the noop dataplane before the sender, each from a copy of its
file in a directory of its own because a live store sits beside its
configuration file and admits one owner. The two far peers initiate IKE
without offering MOBIKE, so the sender can probe both established SAs using
unmarked IKE. Each Child SA negotiates aes128gcm and binds to a separate
1500-octet XFRM interface. The test checks the 154-octet excess on both
interfaces and the commands to correct it. It also checks that a reference
on the far side produces circuit-clamped advice and that both live IKE SAs
confirm 1388 octets, the aes256-cbc grid point below the 1400-octet clamp.
`show-mtu-ike-probe.ci`
uses the same two peers to check the padded IKE exchange. Both fixtures allow
IPv4 Echo Requests to each measured address, Echo Replies back from it, and
Fragmentation Needed from the router to the sender. The kernel in the far
namespace answers a 1400-octet probe. The router reports the 1400 ceiling
when a larger probe reaches it, and one octet above the ceiling is refused.
Only after ICMP has measured the path does the live SA confirm it with IKE.
The filtered-ICMP case is the interop scenario `ike-padded-probe-strongswan`
(`docs/architecture/testing/interop.md`). The namespace tests need
`net-admin` and `net-raw`. These two IKE fixtures also need `bpf` for the
application-override guard. Their observers are in
`internal/test/fixture/plugin_fixture_show_mtu.go`.
<!-- source: test/plugin/show-mtu-oversized-tunnels.ci -- far-daemon -->
<!-- source: internal/test/fixture/plugin_fixture_show_mtu.go -- showMTUOversized, showMTUIKEProbe, showMTUIKEProbeRow -->

The `traffic` suite is enrolled
in `allTestsRun.Run` in `internal/le/test/qemu/alltests.go`; `test/traffic/traffic-boot-qdisc-tc.ci` and
`traffic-reload-qdisc-tc.ci` assert real `tc qdisc show` kernel state after boot and
after a reload (the check `001`/`002` document as deferred). The chaos iface
fault family (`iface-link-flap`, `iface-addr-remove`) has a netns-scoped
integration tests supplied by the applicable `./le test integration` action, plus
the `test/chaos/iface-link-flap.ci` scenario.

Suites that mutate shared, un-namespaced kernel state run serially in
`./le test qemu all`. The guest is a throwaway VM, so nothing any suite
programs reaches the operator's own kernel.

Four suites go further and take a fresh network namespace for each test:
`firewall`, `policy`, `ospf` and `ospfv3`. The guest ROOT namespace is where
the SSH session carrying the run lives, and a nat prerouting chain installed
there cut that session on 2026-09-05. Each row of `vmSuites` now states the
namespace its tests run in, and a row that states none is refused before the
run starts.
<!-- source: internal/le/test/qemu/netns.go -- networkNamespace, verifyNamespaces -->
<!-- source: internal/le/test/qemu/alltests.go -- vmSuites -->

Dropping a whole suite to `-p 1` is not always the right tool. When only a
*cluster* of tests inside a large suite contends, they declare
`option=exclusive:group=<name>`: members of one group never run concurrently with
each other across participating runner processes on the same host and effective
user, including separate stress-repro children. Every unrelated test keeps
running in parallel. Group leases share the protected `/tmp/le-port-locks-<uid>`
directory with port leases, independently of `TMPDIR`, checkout, and session.
The group is acquired before a concurrency slot, so waiting members do not
starve unrelated tests. Cancellation stops the wait with a visible failure;
acquisition errors never fall back to running without exclusion.
All participating runners MUST be rebuilt to use cross-process group leases:
older runners' in-memory gates do not participate. Isolated `/tmp` filesystems,
different users, and processes that do not use this runner are outside the
advisory-lock contract.
<!-- source: internal/test/runner/exclusive.go -- leaseExclusiveGroup, waitExclusiveGroup -->
<!-- source: internal/test/runner/parallel.go -- parallelRunner.Run -->

The `plugin` suite is 690 tests and five clusters inside it contend, so serializing
all of it would cost minutes per QEMU run.

The ddos tests are the motivating case (`option=exclusive:group=ddos-flood`). Each
one floods a victim address and its daemon's detector picks the victim by
top-destination-bytes over the *interface* those counters belong to, which in the
VM's single root namespace is the same loopback for every test. Unique victim
addresses do not partition that view -- they only stop the `EADDRINUSE` bind
collision -- so a sibling's concurrent flood is indistinguishable from the test's
own: `ddos-detect-characterize` resolved `127.0.0.4`, which belongs to
`ddos-detect-mitigate`, and `ddos-direction` resolved no victim at all and fell
back to `direction=remote`. Non-overlap is the only property that fixes it.
`TestContendingFunctionalTestsDeclareExclusiveGroup` ratchets the invariant so a
new needs-linux ddos test cannot land without it.

The BFD cluster (`option=exclusive:group=bfd-ports`) is the same shape with a
different shared resource, and it contends on every host rather than only in the
VM. BFD listens on the ports RFC 5881 and RFC 5883 *fix* -- 3784 for control and
3785 for echo -- so every BFD test's daemon binds the same wildcard tuple. They
co-exist only because `ze.bfd.test-parallel=true` sets `SO_REUSEPORT`, and the
kernel then hashes each inbound datagram to one socket in that group: a control
reply or a reflected echo meant for one daemon is delivered to a sibling's
instead. `bfd-echo-handshake` was the visible casualty, failing in CI with
`ze_bfd_echo_rtt_us histogram has no buckets` because its reflections were landing
on another BFD test's daemon. A port number an RFC fixes is precisely the address
unique config cannot partition. Membership is "declares `ze.bfd.test-parallel`",
which is the same ratchet's third cluster.
<!-- source: internal/component/bfd/transport/udp_linux.go -- applySocketOptions, SO_REUSEPORT under ze.bfd.test-parallel -->

The ipsec cluster (`option=exclusive:group=ipsec-xfrm`) contends on the kernel's
own tables. `ip xfrm state` and `ip xfrm policy` are shared by everything in one
network namespace, so a test that reads them cannot tell its own SPIs and
selectors from a sibling's. `./le test qemu all` runs each ipsec test in a
namespace of its own, because a real-XFRM daemon's default SPD catch-all DISCARD
would otherwise drop the run's SSH session
(`docs/architecture/testing/qemu-integration.md`, "Suites that do not run in the
guest root namespace"); the group still serializes a run that shares one
namespace, such as `./le test ipsec` on a Linux host. The two rekey
tests watch the SPI set for a make-before-break replacement arriving, and
`ipsec-teardown-leaves-nothing` asserts both tables are *empty*, which any
concurrent tunnel falsifies. `ipsec-show-dataplane-kernel` and
`ipsec-show-sa-counters` join the cluster for the same reason from the other
side: they read the SAD back through `show vpn ipsec dataplane sa` and through
the counters on `show vpn ipsec`, and a sibling's SPIs are in that dump too. Unique prefixes partition the policy reads and
nothing partitions the state reads, because an SPI is random. Run together before
the group existed, `ipsec-child-rekey-xfrm` read the narrowing test's replacement
SPIs and reported `POLICY-MOVED`, while `ipsec-child-rekey-xfrm-narrowing` read
that test's SPIs and reported `REKEY-ACCEPTED`. Both verdicts were about the other
test's kernel state. Membership is "declares
`option=needs-linux:caps=net-admin`", which is the same ratchet's fourth cluster.

The firewall-irr cluster (`option=exclusive:group=firewall-irr-nft`) contends on
two node-wide resources at once. The first is the nftables ruleset. These tests
cannot vary the table names they program: `ifaceTableName` is the Go constant
`ze_irr_iface`, and the config-derived tables collide as `ze_wan` and `ze_lan`.
The backend's `Apply` lists the node's tables and deletes every `ze_*` table it is
about to program, so one daemon removes a sibling's live table and the sibling
then reads back terms it never wrote. The second is the persisted prefix store.
`DefaultConfigDir` derives it from the running binary's path, so every daemon in
the run opens one `database/` store, and a sibling that fetches `AS-TEST` destroys
the cold-cache precondition `firewall-irr-cold-cache-recovers` asserts on its
first line. Measured on 2026-08-22 in one privileged container: run in parallel 2
of 12 failed, run serially 12 of 12 pass. Membership is "declares
`option=needs-linux:caps=net-admin`", which is the same ratchet's fifth cluster.
<!-- source: internal/component/firewall/plugins/irr/sets.go -- ifaceTableName, the constant no .ci can vary -->
<!-- source: internal/plugins/firewall/nft/backend_linux.go -- Apply, ListTables then DelTable over the desired ze_* names -->
<!-- source: internal/core/paths/paths.go -- DefaultConfigDir, binary-derived config dir shared by every daemon in the run -->

The FlowSpec cluster (`option=exclusive:group=flowspec-nft`) is the ratchet's
sixth and seventh rows and one group, because two suites program one object. The
FlowSpec bridge names its table `ze_flowspec` and nothing in a `.ci` can vary
that name, so every member that reaches the kernel writes and deletes the same
table: two at once delete each other's table mid-assertion. The `firewall` row
seeds `table inet flowspec`, the name an older ze build wrote, and any concurrent
ze daemon removes it on its first reconcile. Two `plugin` siblings stay outside
the selector on purpose: `flowspec-fw-add` and `flowspec-fw-withdraw` assert wire
bytes and touch no kernel. One exposure stays open and is cheaper than closing
it: the `firewall-irr` cluster holds a different group, and two groups do not
serialize against each other, so an irr daemon's sweep can still take a seeded
table. Each seeding test requires the daemon IT launched to log the removal, so
that race fails the test rather than passing it.
<!-- source: internal/plugins/flowspec-firewall/state.go -- tableName, the constant no .ci can vary -->
<!-- source: internal/component/firewall/legacy_tables.go -- legacyTables, the names any ze daemon removes once -->

The conntrack helper cluster (`option=exclusive:group=conntrack-helpers`) is the
ratchet's eighth row. `system conntrack module` lowers to one table,
`ze_conntrack_helpers`, a name no `.ci` can vary, and every member removes it
again: the reload tests withdraw it on purpose, and flush-on-shutdown deletes it
when a fixture stops its daemon. Run together on 2026-11-07 in one QEMU guest,
`conntrack-helper-ftp-assigned` and `conntrack-helper-block-deleted-on-reload`
passed and removed the table, and `conntrack-helper-removed-on-reload` then
polled `nft list table` for 3 s against a table that no longer existed.
Membership is "declares `option=needs-linux:caps=net-admin`".
<!-- source: internal/component/firewall/conntrack_helpers.go -- conntrackHelperTableInet, the constant no .ci can vary -->
<!-- source: internal/component/firewall/registry.go -- flushOnShutdown, a clean stop removes ze-owned tables -->

The withdrawal-removal observer first checks both selected rules, sends its
unique wire marker, and checks that only the withdrawn rule left both hooks.
It then stops only the `le test peer` process running from its own case
directory and the same harness executable, before requiring the final FlowSpec
table to disappear. A sibling case's peer or another executable is never a
candidate for that stop.
<!-- source: internal/test/fixture/plugin_fixture_07_flowspec.go -- peerPIDs07, flowSpecWithdrawTable07 -->
<!-- test: internal/test/fixture/plugin_fixture_07_peer_lookup_linux_test.go -- TestFlowSpecPeerLookupUsesCaseProcess -->

Related: a test that binds a *chosen* port must take it from the runner's per-test
range (`$PORT`, `$PORT2`, `$PORT3`), never a literal. `bfd-echo-handshake` hardcoded
telemetry port 19274, which sits outside every range the runner hands out, so a
sibling whose shifted range covered it collided and ze logged `metrics server
failed to start: address already in use` -- a red with nothing to do with the
subject of the test.
<!-- source: internal/test/runner/record_parse_option.go -- parseOptionExclusive, option=exclusive parsing, ExclusiveGroup -->
<!-- source: internal/test/runner/parallel.go -- per-group lock taken before the concurrency semaphore -->
<!-- source: internal/test/runner/exclusive_group_test.go -- TestContendingFunctionalTestsDeclareExclusiveGroup ratchet -->
<!-- source: internal/plugins/policyroute/translate.go -- policyRoutingTable = "ze_pr" -->
<!-- source: internal/plugins/policyroute/marks.go -- fwmarkBase deterministic per process -->
<!-- source: test/traffic/traffic-boot-qdisc-tc.ci -- needs-linux tc qdisc assertion -->
<!-- source: internal/chaos/peer/simulator_actions_iface_linux.go -- iface fault executor -->

#### An LDP neighbor on a veth pair

The `ldp` suite's live-neighbor tests run the daemon through `le test fixture
ldp/neighbor-link netns <prefix> run <argv...>`
(`internal/test/fixture/ldp_neighbor_linux.go`). The fixture builds two network
namespaces, `<prefix>-z` for the daemon and `<prefix>-n` for the neighbor,
joins them with one veth pair (`ldpz0` at 10.99.0.2/24 on Ze's side, `ldpn0` at
10.99.0.1/24 on the neighbor's), runs argv in `<prefix>-z`, and removes both
namespaces when argv exits. Both namespaces are needed. In one namespace the
neighbor's Hello arrives from an address that namespace owns, and Linux drops
it as a martian. In the guest root namespace, where the `ldp` suite runs, every
LDP daemon binds 224.0.0.2:646, and with `IP_MULTICAST_ALL` on by default each
of them would hear this neighbor's Hellos. The namespaces also keep the fixed
ports 646 apart, so these tests need no exclusive group.

The neighbor is the observer plugin the daemon forks. It opens its Hello socket
and its TCP 646 listener inside `<prefix>-n` (`inNamedNetns`), and speaks
RFC 5036 through its own encoder, because `internal/plugins/ldp` is gated by
`ze_ldp` and the fixture package is always-on. Its transport address is the
lower one, so Ze plays the active role and dials. The scenario subscribes to
the `ldp` namespace's session-up and session-down with an envelope, reads `show
ldp neighbor` for the daemon's view, and either brings Ze's session to
operational or rejects Ze's Initialization with a fatal Session
Rejected/Parameters Max PDU Length Notification. The neighbor's sockets are
closed only after the daemon stopped, so a session a scenario leaves
operational ends with the daemon and never as a failed setup attempt.

`test/ldp/ldp-session-end-clears-backoff.ci` ends an operational session and
requires Ze to dial again on the first Hello after `show ldp neighbor` reads
`discovered`. `test/ldp/ldp-setup-failure-publishes-no-session-down.ci` rejects
the first attempt and requires the event history to be the next session's up
and down alone. Both declare `option=needs-linux:caps=net-admin` and run as
root in the QEMU guest.
<!-- source: internal/test/fixture/ldp_neighbor_linux.go -- ldpNeighborLinkDriver, wireLDPNeighborLink, openLDPNeighbor, inNamedNetns, ldpNeighborSession -->
<!-- source: internal/test/fixture/ldp_session_end_linux.go -- ldpSessionEndClearsBackoff, ldpSetupFailurePublishesNoSessionDown, ldpSessionEventLog -->

### How a suite's concurrency is chosen

A `.ci` suite runs `-p N` tests at once. Where N comes from depends on the suite:

| Suite | Source of `-p` | Value |
|-------|----------------|-------|
| `plugin`, `encode` | `ZE_PLUGIN_PARALLEL`, `ZE_ENCODE_PARALLEL` (`internal/le/test/functional.Parallel`) | derived from the host: the core count, floored at 8 |
| `reload`, `managed` | the native suite table in `internal/le/test/functional/suites.go` | 1. They share the kernel routing table |
| `vpp` | the command's own default | 1 |
| the other bgp-runner suites | `runner.DefaultParallelConcurrent` | 20 |
| the 24 suite commands (`harnesstool.SuiteAnswer`) | `runner.DefaultSuiteConcurrency` | 2x the core count, floored at 8 |

The floor is 8 for both derivations, and it is one measured figure rather than a
round number: it is what the `plugin` suite has been running at on GitHub's
4-vCPU hosted runner. A host at or below it therefore gets exactly what CI runs
today, which is why deriving the value changed nothing in CI.

The two derivations differ above the floor, and the difference is the shape of
the suite. `DefaultSuiteConcurrency` scales at 2x the core count because a
WAIT-bound suite spends most of its wall clock waiting for daemons, and because
its predecessor was "all at once": every suite declared 0, a non-positive
`Parallel` means `len(selected)`, and `le test ospf --all` launched 97 daemons
until a GitHub job died mid-suite on 2026-07-26 (exit 143, the runner agent
itself killed). `plugin` is CORE-bound instead, so it caps at 1x. Measured on a
32-core box against the suite's 4545s sum of per-test medians:

| `-p` | wall clock | speedup | parallel efficiency |
|------|-----------|---------|---------------------|
| 8 | 589.5s | 7.7x | 96% |
| 16 | 322.5s | 14.1x | 88% |
| 32 | 216.5s / 166.0s | 23.8x | 74% |
| 64 | 196.5s | 23.1x | 36% |

64 sits inside the two-run spread at 32, buys no measurable wall clock, and costs
pass rate. Neither figure transfers to the 24 suite commands: that sweep
never measured them.

An explicit value still wins over the derivation:
`ZE_PLUGIN_PARALLEL=8 ./le test functional plugin` pins the suite, and `-p 0`
on the runner command line selects every test at once. `ZE_SUITE_CORES` replaces
the core count the derivation reads, so a large host can run the two suites as a
4-vCPU runner does. A value that is not a number is the floor, because an empty
`-p` would select every test at once.

Raising concurrency moves flakes before it moves wall clock, so a deadline the
harness cannot see is fixed first. `ParallelTimeoutHeadroom` widens every budget
the runner measures a child against, and it cannot reach a deadline the child
enforces INSIDE its own binary: `le test mcp` waited a fixed 10s for the daemon's
listener, and six of one 32-way run's failures were that one message. The runner
publishes two values into every `cmd=` child's environment so such a deadline
scales from the same source of truth. `ze.test.parallel.factor` is the multiplier
for a child that owns the duration it is scaling. `ze.test.budget` is the resolved
per-test budget, headroom included, for a child that has no duration of its own to
scale: a compiled fixture asks `WaitBudget` for a percentage of it rather than
writing a constant, so the fixture and its `.ci` can no longer disagree about how
long the daemon has. Both are written in the underscore spelling that `env.Get`
reads as the same key, `ze_test_budget` and `ze_test_parallel_factor`: a daemon
starts a plugin's `run` string through `/bin/sh -c`, and dash drops a variable
whose name is not a shell identifier, so the dot spelling never reached a
fixture that runs as a plugin. `env.Get` reads a dot, an underscore and a hyphen
as one separator, and the daemon now renames every ze key to its shell spelling
before it forks a plugin (`env.ShellSafe`).

Stress reproduction publishes the existing `ze.test.parallel.factor` for the
actual invocation batch. A batch with concurrent invocations publishes x3. One
invocation keeps x1 unless an enclosing runner already published a larger
factor. The child runner uses the larger of its local and inherited factors
for measured deadlines and published child budgets. Nested concurrency applies
x3 once, so a selected test does not lose headroom from sibling invocations.
An isolated single-test debug run keeps its authored deadlines.
<!-- source: internal/le/test/stressrepro/run.go -- run, actual invocation batch -->
<!-- source: internal/le/test/stressrepro/process.go -- realProcessRunner.Invoke -->
<!-- source: internal/test/runner/runner_exec_util.go -- parallelFactor, parallelFactorEnv, testBudgetEnv -->

The stress command's explicit `timeout` remains its invocation limit. Choose a
limit that covers the selected tests' contention-derived budgets and cleanup;
the stress command does not multiply an operator's explicit limit.
<!-- source: internal/le/test/stressrepro/process.go -- realProcessRunner.Invoke, invocation timeout -->

The runner does NOT read the job-admission budget. `defaultSlots`
(`internal/le/job/job.go`) gives the machine one job slot for each core share it
holds, which is four slots on the 32-core development box. Each admitted suite
still sizes itself for all 32 cores, so four `plugin` runs at `-p 32` start 128
tests at once on 32 cores. Closing that gap means the derivation reads the slot
count, and no code does that today.

<!-- source: internal/le/test/functional/budget.go -- Parallel, cores, ParallelFloor -->
<!-- source: internal/le/job/job.go -- defaultSlots -->
<!-- source: internal/test/runner/parallel.go -- SuiteConcurrencyFloor, DefaultSuiteConcurrency, ParallelTimeoutHeadroom, ParallelFactorEnv, TestBudgetEnv, ChildTestBudget -->
<!-- source: internal/test/fixture/budget.go -- WaitBudget, WaitAttempts -->
<!-- source: internal/test/cli/cmd_bgp.go -- the bgp runner's -p default -->
<!-- source: internal/test/cli/cmd_vpp.go -- the vpp suite's -p default of 1 -->
<!-- source: internal/test/cli/cmd_mcp.go -- the MCP readiness deadline, scaled by ChildParallelFactor -->

### Netns launch mode for kernel `.ci` suites (host-safe firewall/policy/OSPF)

The kernel functional suites (`firewall`, `policy`, `ospf`, `ospfv3`, and any
suite whose `ze` daemon needs `CAP_NET_ADMIN` for nft/FIB) carry
`option=skip-os:value=darwin` and program real kernel state. Run unprivileged the
kernel firewall backend hard-fails; run with caps in the host namespace they reprogram the
operator's real firewall. An **opt-in per-test network-namespace launch mode**
makes them runnable host-safely on Linux:

```bash
./le test qemu netns
./le test qemu netns suites firewall
```

The native action provisions capabilities, runs each suite in a disposable
network namespace, and proves the guest's root nftables state is unchanged.

A test that declares `option=netns-link` runs **only** in this mode. The option is
a prerequisite, not a hint: the links it names (`eth0`, `eth1`, `nbma0`, `ptmp0`)
are provisioned inside the throwaway namespace and must never be created on a real
host, so off netns mode the test is SKIPped with a reason naming these targets.
That covers, among others, the 10 `test/ospf` and 3 `test/ospfv3` tests named in
`netnsSelections` in `internal/le/test/qemu/netns_linux.go`; they carry `needs-linux` as well and
use the same registered QEMU action path.

<!-- source: internal/test/runner/caps.go -- applyNetnsLinkGate, skipReasonNetnsLink -->

#### Kernel-capability plugin subset

The `system-kernel-log-show` plugin test opens `/dev/kmsg` and needs
`CAP_SYSLOG`. It runs in the privileged guest population through
`./le test qemu all`; an unprivileged host run skips it with the required
capability in the reason.

The namespace runner locks its goroutine to one OS thread, enters a disposable
network namespace, and starts every child from that thread. The Go fixture
drivers inherit that namespace with the daemon. Cleanup restores the original
namespace and deletes the disposable one, so host firewall and link state stay
unchanged. `runOrchestrated` stops the children before that cleanup runs: the
foreground daemon gets its self-stop grace first, then the other background
processes are stopped.

<!-- source: internal/test/runner/netns_linux.go -- enterTestNetns, testNetnsName -->
<!-- source: internal/test/runner/netns_linux_test.go -- TestNetnsLaunchChildInheritsNamespace -->
<!-- source: internal/test/runner/runner_exec.go -- runOrchestrated -->
<!-- source: internal/le/test/qemu/actions.go -- Actions -->

#### Judging what the kernel holds

Four fixtures let a kernel `.ci` read the kernel back with no shell. Each one
reads once and never polls, so run it after a step that proves the daemon
applied its config. It fails with the `ZE-OBSERVER-FAIL` sentinel, naming what
did not hold.

| Fixture | Arguments | Passes when |
|---------|-----------|-------------|
| `netfilter/nft-check` | `<table> <checks-file>` | every check of the file holds on `nft -n list table inet <table>` |
| `firewall/large-ruleset-config` | `<table> <terms> <base> <out>` | it wrote a firewall whose term N accepts TCP to port `<base>` + N |
| `firewall/large-ruleset-check` | `<table> <terms> <base>` | chain `input` holds exactly those rules, in order. An accept of a port range, of a set or of two ports is a rule too, and fails |
| `iface/wireguard-peer-ips` | `<device> <public-key> exact\|has\|empty [prefix...]` | the peer holds these allowed-ips in the kernel |

`nft-check` and `large-ruleset-check` take the kernel's table name, with its
`ze_` prefix. `large-ruleset-config` takes the name the config gives the table.

A checks file is a `tmpfs=` block with one check a line. Blank lines and lines
that open with `#` are skipped:

```
table has|lacks <text>
set <name> has|lacks <text>
set <name> empty
chain <name> has <match>
chain <name> order <match> < <match>
rule <match> count|at-least <n>
rule <match> packets zero|nonzero
rule <match> packets save|equals|above <file>
ip-rule 4|6 lookup <table> mark-of <match>
ip-rule 4|6 lookup <table> absent
```

`has` finds whole words: `set pgp_web has 80` does not pass on `8080-8090`.
`lacks` refuses the text anywhere. A check on a set or a chain the table does
not hold fails.

A `<match>` selects rules. It is one or more clauses joined by `&&`, and each
clause is a text the rule holds, `any-of <text> || <text>`, or `not <text>`.
Use `any-of` where nftables can print one match in two ways.

- `order` requires every rule on the left to stand before every rule on the
  right, with at least one rule on each side.
- `packets zero` and `packets nonzero` judge every rule the match selects.
- `packets save` writes a counter to a file, and a later step compares with it
  through `equals` or `above`. The match must select exactly one rule.
- `mark-of` requires an ip rule to the table whose fwmark is the mark the
  selected nftables rule sets.

`nft-check` prints the listing, then `OK: <n> checks of <file>`. Expect that
line in full: `TestNFTCheckFilesOfTheSuites` compares the number with the file
on any host, so a lost or misspelled check is found without a guest.

`iface/await-device <device>...` is not one of the four, because it waits. It passes when
the kernel has every named device, so it can follow the start of the daemon with no step
between them, and it names the missing devices when its share of the test budget is spent.
<!-- source: internal/test/fixture/iface_await_device_fixture.go -- awaitDevices -->

`iface/await-output <seconds> <text> <command>...` runs a command of the host until its
output holds the text, and fails when that takes longer than the seconds, which are part
of the assertion. `iface/hold-output` takes the same arguments and proves the opposite: it
runs the command for all those seconds and fails at the first run that does not show the
text, or that fails. `iface/tcp-silent <address> <port>` passes when a TCP connection gets
no answer in 2 seconds. A host that accepts or refuses it fails the step.
<!-- source: internal/test/fixture/iface_await_output_fixture.go -- awaitOutput, holdOutput, tcpSilent -->

`iface/wireguard-peer-ips` runs `ze interface scan --managed --config`, which
reads the device from the kernel. `exact` compares the whole list in any order.
A missing device or peer fails every mode, `empty` included.
<!-- source: internal/test/fixture/netfilter_nft_check_fixture.go -- nftCheckTable, parseNFTChecks, parseNFTMatch, nftHoldsWords -->
<!-- source: internal/test/fixture/firewall_large_ruleset_fixture.go -- largeRulesetConfig, largeRulesetCheck -->
<!-- source: internal/test/fixture/iface_wireguard_peer_ips_fixture.go -- wireguardPeerIPs, wireguardScanPeerIPs -->
<!-- test: internal/test/fixture/netfilter_nft_check_fixture_test.go -- TestNFTChecksJudge, TestNFTCheckFilesOfTheSuites -->

### In-process integration tests (feeds that can't cross the plugin boundary)

Some chains are driven by `internal/core/observation`, a **process-local** feed
(a `.ci` cannot inject into it, because a config-loaded plugin runs isolated from
the engine's in-engine consumers). These are proven by in-process Go integration
tests that compose the real production types in one process and drive them with
synthetic observations. The anomaly facts→judgment→response chain
(`trafficfeature` → `anomaly/detect` → `anomaly/shape`) is proven this way by
`TestChainFactsToResponse`; it is `-short`-skippable (drives real 1s ticks).
<!-- source: internal/plugins/anomaly/detect/chain_integration_test.go -- TestChainFactsToResponse -->

### Development Workflow

Use the narrowest test scope that covers your change, then widen to the
component group and the functional suite the change reaches, in the main
checkout:

```
single test  →  single package  →  component group  →  functional suite
```

```bash
./le job run label one-config-test command go test ./internal/component/config/system/... -run TestMyThing
./le test unit config
```

No agent runs any `./le verify` command, `./le verify changed` included:
GitHub CI verifies the pushed commit. `./le verify current`, the full
verification, is Thomas's release check: it runs only when stdin and stdout are
both terminals.

#### Test binaries are isolated from the development binary

Every native functional action builds `ze`, `le test`, `ze-stripped`,
`ze-stripped-flow` and `ze-upgrade` into a session-owned temporary `bin/`
directory.
`ze-stripped` carries `ze_core ze_ssh` only. `ze-stripped-flow` adds flow
export, DDoS and anomaly detection (`ze_ddos ze_anomaly ze_flowexport`) and
never `ze_bgp`, so a test can show a present plugin's setting refused because
the BGP subsystem it needs is compiled out
(`test/ui/ze-stripped-optional-provider.ci`). `ze-upgrade` is the DUT's
exact build stamped with the fixed release `runner.UpgradeRelease`, so
`test/ui/native-install-upgrade.ci` can upgrade an installed `ze` to a binary
whose bytes and reported version both differ. In this set `ze` itself stays
unstamped and prints `ze dev`. A direct `le test` run (`runner.Build`) stamps
`ze` with the build day and builds `ze-upgrade` beside it, so the two releases
differ there too. The QEMU guest builds the same four daemons (`PrepareGuest`) and places
each in its `PATH` by that name. It sets the binary paths before the
suite starts, freezes that set for the run, and removes it afterward. Editing
or rebuilding `bin/ze` cannot change a suite already in flight.

Three suites name a fourth binary in the suite table, and the run then compiles
it into the same directory: the native `le` binary (`le`, built with `ze_le`
and every gate `feature-gates.txt` declares). The `ui` and `runner` suites drive
it, and the `web` suite starts the chaos dashboard with it as
`le chaos run --in-process`. A suite that names no extra binary pays for no
extra compile.

The binaries must live below a directory named `bin` or `sbin`, because Ze
derives its config and database directory from its executable path. The runner
prepends the isolated directory to `PATH`, so `.ci` fixtures continue to invoke
the canonical bare names.

<!-- source: internal/le/test/functional/binaries.go -- Prepare, Release, buildCommands -->
<!-- source: internal/le/test/functional/binaries.go -- daemonBuildCommands, strippedFlowTags, PrepareGuest -->
<!-- source: internal/le/test/qemu/alltests.go -- shim, zeStrippedFlowName -->
<!-- source: internal/test/runner/upgrade_binary.go -- UpgradeBinary, UpgradeRelease, UpgradeLDFlags -->
<!-- source: internal/le/test/functional/suites.go -- Suite -->
<!-- source: internal/test/runner/runner.go -- prebuilt binary environment -->
<!-- source: internal/test/runner/runner_exec.go -- bare-name resolution -->

`./le verify current` is the full verification, a release check Thomas starts
only at a terminal. It runs in a fresh detached worktree at
HEAD, as Thomas's release check `./le verify worktree` does, so it judges the last commit; `./le verify
current fast` judges the working tree in place. Its unit stages run a two-pass
strategy:
1. Cached full pass (all packages, no `-race`; completes quickly when nothing changed)
2. Race pass on changed groups only (detects data races in what you touched)
3. All functional test suites
4. ExaBGP compatibility

On failure, read `tmp/ze-verify-failures.log` first. It is a compact routing
index with one block per failing stage and group. Each group names its `Rerun`
command, `Detail log`, and `Parallel` value, so a reader can choose related
failures without opening the full combined log. Open the `Detail log` path it
names for full evidence for that group. That path is inside the run's own
directory, so it stays correct after another session's run publishes its own
failure index. Use
`tmp/ze-verify.log` only when the whole combined run is needed.
Automation should read `tmp/ze-verify-failures.json`.
<!-- source: internal/le/test/unit/actions.go -- Actions -->
<!-- source: internal/le/verify/engine/run.go -- RunMode, RunPart -->

---

## RFC Requirement Tags

A test that enforces an RFC 2119 MUST-level requirement tags itself, so the
coverage gate can bind the requirement to the proof that enforces it. The tag
names a stable requirement id (allocated in `standards/rfc/short/*.md`, e.g.
`RFC7606-7.1-1` is §7.1, first requirement) and a mandatory polarity, `positive`
or `negative`. In Go tests the tag is a `//` comment; place it on the function
doc comment when the function tests one requirement, or inline at the table case
when one function covers many:

```go
// RFC requirement: RFC7606-7.1-1 positive -- valid ORIGIN length 1 is accepted
func TestRFC7606OriginValueIGP(t *testing.T) {

// RFC requirement: RFC7606-7.1-1 negative -- ORIGIN length 2 is treated as withdraw
func TestRFC7606MalformedOriginLength(t *testing.T) {
```

In a `.ci` file the tag is a line-start `#` comment with the same fields, and
must not sit inside a `terminator=` block (there `#` is raw file content, not a
comment):

```
# RFC requirement: RFC7606-7.1-1 negative -- malformed ORIGIN withdraws the route
```

Rules the gate enforces:

- **Polarity is mandatory and never inferred.** A tag with no `positive` or
  `negative` word fails to parse.
- **Every gated MUST needs BOTH polarities.** A negative-only test passes if the
  code rejects everything; a positive-only test passes if it accepts everything.
  Only the pair pins behavior to the requirement. A requirement that is genuinely
  testable only one way carries a `{single-polarity: positive|negative; why}`
  annotation on its summary line instead.
- **Partial scope does not prove the whole sentence.** A
  `{partial: tested "<span>"; gap "<span>"; <reason with path.go::Symbol>}`
  marker retains the full RFC quote and scopes every standing tag to Tested.
  Both polarities are still required. Independent partial judgment needs a
  current native mutant/revert record per tagged cover; no-break is not proof.
  Scope edits stale the audit, not unchanged historical observations.
  Everything outside Tested stays unmet or unproven, with zero whole credit.
- **`./le rfc check` is the gate.** For every MUST-level requirement of an
  enrolled RFC (its summary's `## Meta` table declares `Enrolment: enrolled`) it
  requires the positive/negative pair, or a reasoned `{gap}` /
  `{not-applicable}` / `{single-polarity}` / `{lower-layer}` /
  `{feature-declined}` annotation. It scans
  Go `_test.go` files and `.ci` files under `internal/`, `pkg/`, and `test/`.
  `./le rfc update` renders each RFC's requirement to test rows into
  `standards/rfc/requirements/<stem>.md`, and the index over them into
  `ai/RFC-REQUIREMENTS.md`. Neither file is tracked: both are registered in
  `internal/le/derived` from `internal/le/rfc/register.go`, so writing a tagged
  test removes them and a shell command naming one rebuilds it. The gate reads
  the summaries and the tags rather than either file, so running it after a
  tagged test moves needs no regeneration and owes no commit.
- **Do not edit a tagged test to make it pass.** Once a test carries an
  `RFC requirement:` tag its behavior cannot change without a `ze-test-judge` approval.
  The lock covers the tagged units HEAD records, so a test you have not
  committed yet stays yours to repair. Fix the code instead. When an
  independent `ze-test-judge` agent approves, it records its verdict with
  `./le rfc approve unit <package>.<TestName> reason "<the judge's verdict>"`: the
  native weakening check reads that session file and blocks the edit until a
  row names the unit, and the commit carries the row as an `RFC-approved:`
  trailer (`docs/contributing/rfc-implementation-guide.md`).

<!-- source: internal/le/test/weakened/proposed.go -- RFC-tagged carrier approval -->

### What the tags do not cover

Tags bind the requirements a summary **lists**. Nothing in the paragraphs above
can see an obligation nobody wrote down, so a green gate is bounded by what was
extracted. That boundary is closed separately, by a per-RFC **extraction
sign-off** at `standards/rfc/extraction/<stem>.json`: every normative site of the RFC's own
text is mapped to a requirement id or excluded with a reason, and the gate
re-derives the site inventory from the source and re-checks the arithmetic on
every run.

```
./le rfc extraction create stem rfcNNNN    # skeleton to session scratch; classify, then move it in
./le rfc extraction classify decisions <path>  # apply a whole walk's decisions from one file
./le rfc check                    # re-derives and judges
./le rfc extraction report        # JSON counts, per register, plus the backlog
```

Only dispositions are authored: sites, sections, quotes and the register are
derived, so a hand-typed count cannot exist and an unclassified site cannot be
hidden. The skeleton writer emits only unclassified entries, so generating
artifacts makes the gate redder rather than greener. A sign-off is required
before enrolling a stem that was not enrolled at HEAD; RFCs enrolled earlier are
grandfathered and published as a counted backlog in `ai/RFC-REQUIREMENTS.md`.
Contract: `standards/rfc/extraction/README.md`.

<!-- source: internal/le/rfc/actions.go -- Answer -->

### What the tags cannot say: the audit record

A tag proves a LINK exists. Nothing in it can say whether the test would FAIL if the
implementation stopped complying. That judgement is what a compliance claim actually rests on.
It is recorded per requirement in `standards/rfc/audit/<rfc>/<requirement-id>.json` by `/ze-rfc-audit`, and the gate
now reads it.

The verdict is one of five closed values. `enforced` is the only one that means proven, and it
requires a cited test and both polarities. `weak` (tagged and green but cannot fail on
non-compliance), `wrong` (asserts something the RFC does not say), `unimplemented` (the code does
not comply — needs a `code` map naming the producing function) and `not-applicable` (no reachable
code path can satisfy or violate it — needs a `no_code_path` reason and an agreeing
`{not-applicable}` or `{feature-declined}` annotation) each subtract the requirement from the published **proven** count
in `ai/RFC-REQUIREMENTS.md` while still exiting 0.

That split is deliberate. Recording a finding is free and green. Erasing one is red. Two moves
are therefore blocked:

- A `weak` or `wrong` verdict cannot be deleted, and it cannot be silently upgraded to `enforced`.
- A verdict that existed at HEAD cannot vanish.

Audit coverage is monotonic per requirement id, because otherwise deleting the verdict is the
cheapest route from red to green.

<!-- source: internal/le/rfc/actions.go -- Answer -->

A verdict goes stale when what it judged changes, in one of three ways, and only one of them
wants a human:

```
./le rfc reseal stem <rfc>        # clears SHIFTED in that RFC only: a line shift or a sibling edit
/ze-rfc-audit <rfc>                  # clears STALE: the tagged test itself changed
```

The gate needs no re-render after either one: `./le rfc check` judges the
summaries, the tags and the audits, and reads no generated page.

The five derived outputs are a separate question, and they need one step.
`standards/rfc/audit/` and `standards/rfc/discrimination/` are inputs to them, but `reseal`,
`audit-stamp`, `record` and `rename` write those directories from Go. The invalidation hook
runs for an agent's `Write` or `Edit` alone (`postInvalidateDerived`,
`internal/le/hookruntime/postwrite.go`), so it never sees a write a native
action made. An output the tree happens to hold is therefore left present and
stale. Run `./le rfc update` after any of them to re-render the five.
An output the tree does NOT hold is unaffected: the next shell command that
names one builds it from the tree as it now stands.

<!-- source: internal/le/hookruntime/postwrite.go -- postInvalidateDerived -->
<!-- source: internal/le/rfc/register.go -- feedsRFCLedger -->

A run that re-stamped something ends its own report with that command
(`ResealReport.Text`, `internal/le/rfc/reseal.go`), so the reminder does not
depend on this page being read.

<!-- source: internal/le/rfc/reseal.go -- ResealReport.Text -->

`SHIFTED` means the tagged unit is byte-identical and only the file around it
moved. The unit is the enclosing top-level Go function or the whole `.ci`,
`.et`, or native interop fixture.

`./le rfc reseal stem <rfc>` is the only thing that re-stamps a recorded
verdict nobody re-judged. It writes only the stems named (the keyword repeats),
so a shift another session's edit caused in another RFC stays as it was. `./le rfc audit-stamp stem <stem> from <path>` adds new verdicts an
author judged in a pending file outside `standards/rfc/audit/`, computing their
fingerprints, and refuses a requirement that already has one. With
`mode rejudge` it replaces the verdicts a judge re-made after re-reading the
tests. Each id MUST already have a verdict, and each new entry takes the place of
the old one with fresh fingerprints. An `upgrade_reason` is accepted in this mode
alone, on any `weak`, `wrong` or `partial` verdict raised to `enforced`. It is
required there when every tagged unit is byte-identical, and refused on any
move that is not such an upgrade.
<!-- source: internal/le/rfc/audit_stamp.go -- auditStamp -->
<!-- source: internal/le/rfc/audit_stamp.go -- rejudgeRefusal -->
`./le rfc check` is read-only, and `./le rfc update` writes the five derived
outputs alone (`IndexUpdate`, `internal/le/rfc/write.go`): `ai/RFC-REQUIREMENTS.md`,
`standards/rfc/requirements/`, `standards/rfc/enrolled.txt`, `standards/rfc/not-enrolled.txt` and
`docs/features/rfc-status.md`. None of the five is tracked. A re-stamp can
therefore never happen as a side effect of unrelated work.

<!-- source: internal/le/rfc/actions.go -- Answer -->

The definition of "the tagged unit" lives in one place, `internal/le/rfc.Answer`, which
both this gate and the edit-time `rfc-tagged-test` guard import. A second copy that drifted would
let the gate re-seal a verdict against a fingerprint the guard does not compute.

<!-- source: internal/le/rfc/actions.go -- Answer -->

### What a verdict cannot replay: the discrimination record

An audit verdict is a person's judgement, written on the day they read the test.
`standards/rfc/discrimination/<stem>/<requirement-id>.json` records a machine-replayable answer to the same
question: a named break of the producing code, and the observation that the tagged unit
went RED under that break and green again after it. `./le rfc check` replays the
fingerprints on every run, so a rewritten unit, a reworded claim or a moved producer
voids the record instead of outliving it.

`./le rfc record` is the only writer, and it writes only a red it observed
itself. For a `.ci` tag it disables the producing function, runs ONE test of ONE suite,
requires a failure that NAMES that test, and puts the producer back byte for byte. That
is the walk `docs/contributing/testing.md` prescribes under "A test that exists is not a
test that gates", with the result kept. For an interop tag it runs the one scenario the
checker declares, and the record cites the numbered assertion it rests on.

A tag you ADD owes a record in the same change. The two proof routes, the closed escape
vocabulary and the refusals are in `docs/contributing/rfc-conformance-gates.md`.

<!-- source: internal/le/rfc/discriminate_action.go -- recordDiscrimination -->

Full authoring guidance: `ai/skills/ze-rfc.md` (id allocation and annotations),
`ai/skills/ze-rfc-audit.md` (letter-and-spirit audit, the verdict vocabulary and the four
freshness states), and `docs/contributing/rfc-implementation-guide.md`.

---

## Test Types

### 1. Encode Tests (`test/encode/`)

Static route tests - routes defined in config, sent at session establishment.

**Files:**
- `*.ci` - Expected messages and config reference
- `*.conf` - Ze configuration

### 2. Parse Tests (`test/parse/`)

Config parsing tests verify configurations parse correctly.

**Files:** All parse tests use `.ci` format with embedded config.

Parse coverage configs live in `test/parse/coverage-*.ci`. They are positive
parse/validate coverage for realistic multi-feature configurations, such as
IXP peering, large peer sets, RPKI policy, and redistribution. Run a specific
coverage case by name, for example
`./le job run label parse-ixp command bin/le test bgp parse coverage-ixp-peering`.

BGP interop scenarios live under descriptively named directories in
`test/interop/scenarios/`. Run all with `./le test integration interop`, or one with
`INTEROP_SCENARIO=<name> ./le test integration interop`. Scenario files use the
default `172.30.0.x` lab prefix, then render into an available `/24`. Concurrent
runs retry successive subnets. Use `ZE_INTEROP_SUBNET_INDEX=N` or
`ZE_INTEROP_SUBNET_PREFIX=A.B.C.` to force a prefix. A scenario whose config
enables BMP gets the compiled collector personality on the run's `.6` address
before Ze starts.
`rpki-server` starts `le mock rpki --bind 0.0.0.0` on the run's `.7` address.
`irr-server` starts `le mock irr` on `.16`, and `peeringdb-server` starts
`le mock peeringdb` on `.17`, in the same way.

The tree is not BGP-only. A scenario that includes `keepalived.conf` gets a real
keepalived on the run's `.8` address, and `vrrp-mastership-keepalived` is the
scenario that uses it: Ze at priority 200 and keepalived at 100 contend for one
virtual IP on the run's `.100` address. It asserts who owns that address, read
with `ip -o -f inet addr` inside each container, over three phases -- Ze holds it
alone for longer than keepalived's Active_Down_Interval, keepalived takes it over
inside Skew_Time when Ze is sent SIGTERM (which is Ze's RFC 9568 Section 6.4.3
Priority 0 advertisement being accepted, not a timeout), and Ze preempts and
takes it back. Before it existed, VRRP had 150 unit tags and no executed interop.

`vrrp-v2-owner-keepalived` covers the VRRPv2 address owner. Ze owns the run's
`.60` address (a real eth0 address and the group's only virtual address), and
keepalived claims the same VRID and address at priority 255 over unicast from
`.8`. keepalived is unicast so that it never hears Ze: keepalived 2.3.1 lowers
itself to 254 when a second owner advertises to it. RFC 3768 Section 7.1 has the
owner discard every advertisement, and without the discard keepalived's equal
priority from a greater address demotes Ze. The scenario requires the `/32` on
Ze's virtual-MAC interface, keepalived holding the address, the same `/32`
still there eight seconds later, and at least three `owner` entries under
`packet-errors` in `show vrrp | statistics`. With the discard removed, Ze never
keeps the `/32` and assertion 1 fails. The owned `.60` sits above keepalived's
`.8` and Ze sends from `.2`, so the discard-removed run is red only while the
tie-break compares the sender with the address Ze sends from; a tie-break
against the first virtual address would keep Ze Master and hide the missing
discard. The scenario's QEMU path is `v2-owner-keeps-the-address` under
`./le test qemu vrrp-keepalived`, with the same assertions on the runtime
kernel (`docs/architecture/testing/qemu-integration.md`).

<!-- source: internal/le/interoplab/bgp/checkers.go -- vrrp-mastership-keepalived -->
<!-- source: internal/le/test/qemu/vrrp_owner_linux.go -- runOwnerKeepsTheAddress -->

A scenario that includes `dnsmasq.conf` gets a dnsmasq DHCPv4 server on the
run's `.20` address, and `dnsmasq-b.conf` adds a second one on `.21`. Ze runs
`dhcp { enabled true }` on eth0 beside the static address docker assigned it.
Each pool holds the one address `.50`, with dnsmasq's minimum lease of 120 s
and options 58 and 59 at T1 20 s and T2 40 s. The checkers read dnsmasq's own
log (`log-dhcp`) and Ze's interface:

- `dhcpv4-renew-nak-dnsmasq` requires Ze to hold `.50` across seven renewals
  with a single DHCPDISCOVER. Seven T1 periods outlast the 120 s lease, so a
  client that renews but never extends its deadlines expires first. The checker then writes a reservation of `.51`
  into dnsmasq's `dhcp-hostsfile` and sends SIGHUP. dnsmasq NAKs the next
  RENEW, and the scenario requires a second DHCPDISCOVER, an ACK of `.51`, and
  `.51` on Ze's eth0 with `.50` gone.
- `dhcpv4-rebind-two-servers-dnsmasq` stops the server whose log holds the
  lease ACK. Ze's RENEW then goes unanswered, and the scenario requires the
  other server to log a DHCPREQUEST and a DHCPACK for `.50`, then, once the
  first lease has run out, `.50` still on Ze's eth0 and no DHCPDISCOVER after
  the stop.
- `dhcpv4-ntp-servers-late-dnsmasq` serves a lease of one hour that names an NTP
  server (option 42) to a Ze with no `ntp` block. A reload then adds a block that
  names no server. The scenario requires `show system ntp peers` to list the
  server of the lease, with one DHCPACK in dnsmasq's log, so no renewal can have
  named it again.

<!-- source: internal/le/interoplab/bgp/check_dhcp.go -- checkDHCPRenewNak, checkDHCPRebind -->
<!-- source: internal/le/interoplab/bgp/check_dhcp_ntp.go -- checkDHCPNTPLate -->
<!-- source: internal/le/interoplab/bgp/prepare.go -- dnsmasq sidecars -->

**Positive tests** (expect success):
```
# test/parse/simple-v4.ci
stdin=config:terminator=EOF_CONF
bgp {
    peer peer1 {
        connection {
            remote { ip 127.0.0.1; }
            local { ip 127.0.0.1; }
        }
        session {
            asn { local 65533; remote 65533; }
            router-id 10.0.0.2;
        }
    }
}
EOF_CONF

cmd=foreground:seq=1:exec=ze config validate -:stdin=config
expect=exit:code=0
```

**Negative tests** (expect failure):
```
# test/parse/route-refresh-no-process.ci
stdin=config:terminator=EOF_CONF
bgp {
    peer peer1 {
        connection {
            remote { ip 10.0.0.1; }
            local { ip 192.0.2.1; }
        }
        session {
            asn { local 65001; remote 65002; }
            router-id 1.2.3.4;
            capability { route-refresh enable; }
        }
        bus { receive { from none; } }
    }
}
EOF_CONF

cmd=foreground:seq=1:exec=ze config validate -:stdin=config
expect=exit:code=1
expect=stdout:contains=route-refresh requires an endpoint permitted to send bgp:update or bgp:raw
```

### 3. MCP Tests (`test/plugin/mcp-*.ci`)

End-to-end scenarios for the MCP transport. The runner launches a ze
daemon with `--mcp <port> --mcp-secret <secret>` in the background and
`le test mcp --token <token>` in the foreground; assertions come from
`expect=exit:code=...` and `expect=stdout|stderr:contains=...`. A daemon with no
credential opens no MCP listener.

`le test mcp` speaks MCP revision `2026-07-28`. Every message it sends is its
own HTTP POST to `/mcp` carrying the `MCP-Protocol-Version`, `Mcp-Method` and
(where required) `Mcp-Name` headers plus a `params._meta` block: there is no
handshake, no session id, and no GET stream to set up.

<!-- source: internal/test/cli/cmd_mcp.go -- le test mcp driver -->

Driver flags:

| Flag | Purpose |
|------|---------|
| `--port <port>` | MCP server port (required) |
| `--token <token>` | Bearer token, sent on every request |
| `--timeout <duration>` | Connection timeout (default 10s) |
| `--tasks` | Declare the `io.modelcontextprotocol/tasks` extension in every request's `_meta.clientCapabilities` |
| `--elicit <modes>` | Declare the `elicitation` capability in every request. `form`, `url`, `form,url`, or `empty` for the `{}` shape the specification equates with form mode only. Omitted, the capability is not declared at all |

<!-- source: internal/test/cli/cmd_mcp.go — cmdMcp flag set -->
<!-- source: internal/test/cli/cmd_mcp_mrtr.go — parseElicitCapability -->

`--elicit` takes modes, not a bare boolean, because the capability is
mode-structured. A client that declares `url` supports elicitation, and a server
must never send it a form-mode request. `--elicit url` and `--elicit form` are
therefore different tests, not two spellings of one.

There is no `--resources` flag. `resources` is a `ServerCapabilities` member,
not one of the five `ClientCapabilities` members (`experimental`, `roots`,
`sampling`, `elicitation`, `extensions`). A conformant client therefore never
declares `resources`, and the daemon serves `resources/list` and
`resources/read` to every caller.

<!-- source: internal/component/mcp/resources.go — resourcesList, resourcesRead -->

There is no `--ui` flag either. The MCP Apps extension is declared per request
through `probe-meta clientCapabilities`, because its settings object is what the
test is usually varying:

```
probe-meta clientCapabilities {"extensions":{"io.modelcontextprotocol/ui":{}}}
probe tools/list
```

<!-- source: internal/component/mcp/apps.go — clientSupportsUIApps -->

**Multi Round-Trip Requests.** When the daemon answers
`resultType: "input_required"`, the client builds `inputResponses` from the
queued answer. The client then retries the ORIGINAL request under a new JSON-RPC
id, up to four rounds. Without a queued answer the call fails instead. No round
trip is therefore taken by accident. A test that did not ask for one still sees
the interim result as a failure.

| Directive | Effect |
|-----------|--------|
| `elicit-answer accept <value>` | Supply `<value>` under the property name the server's `requestedSchema` declares |
| `elicit-answer decline` / `cancel` | Answer with that action. Both are terminal |
| `elicit-answer omit` | Retry carrying an empty `inputResponses`, which drives the server's re-ask path |
| `elicit-answer none` | Forget the queued answer |
| `elicit-extra <key>` | Also send an `inputResponses` entry under `<key>`, which no server asked for. `-` clears it |

The client reads the answer's field name off the server's `requestedSchema`, and
it assumes no name. The client also refuses to answer an elicitation whose
`mode` it did not declare. Both rules keep the client an independent reading of
the protocol, not a restatement of the daemon. A server that sent a form-mode
request to a url-only client therefore fails the run with a named error. The
client does not accommodate it quietly.

<!-- source: internal/test/cli/cmd_mcp_mrtr.go — send retry loop, answerElicitRequest, elicitDirective -->

`tools-order-stable [<calls>]` calls `tools/list` `<calls>` times (default 3) <!-- doc-links: ignore (JSON-RPC method name, not a path) -->
against an unchanged daemon and prints
`tools-order stable=<true|false> calls=<n> tools=<n> digest=<hex>`. The
comparison is over the RAW bytes of the `tools` array, not over the tool names.
A wobbling action enum or a drifting description leaves every name in place, and
it still defeats client caching. Names alone would therefore under-assert the
acceptance criterion (a byte-identical array, "including every action enum and
every description string"). The digest on the stable line is a SHA-256 prefix
over that array, so a `.ci` can assert the byte comparison actually ran.

On drift the line names the diverging call. It then names the first differing
tool index with both name sequences. When the names are identical and only the
payload moved, it names the byte offset and both digests instead.

The driver compares the responses, and a `.ci` expectation does not, because
Go's RE2 has no backreference. "These two responses are identical" cannot be
written as a pattern.

<!-- source: internal/test/cli/cmd_mcp_calls.go — toolsOrderStable, toolsList, toolsDigest, firstDifference -->

`tools-size` calls `tools/list` once and prints one summary line: <!-- doc-links: ignore (JSON-RPC method name, not a path) -->
`tools-size count=<n> bytes=<total> largest=<tool> largest-bytes=<n> max-schema-bytes=<n> max-depth=<n> bare-enum=<n> combinators=<n>`.
Every byte figure is a length of the bytes the server sent, never of a
re-encoding: `bytes` is the whole `tools` array, `largest-bytes` the largest
single tool, `max-schema-bytes` the largest `inputSchema`. `bare-enum` counts
`enum` keywords with no sibling `type`, and `combinators` counts `oneOf`,
`allOf` and `anyOf` keywords, both over the whole catalog.

Depth counts schema levels, not JSON nesting. The input schema is level 1, and
each subschema (a `properties` value, an `items` schema, a combinator member)
is one level below its parent, so an object of flat typed properties is depth 2.

After the summary comes one `tools-size violation tool=<name> limit=<limit> value=<value>`
line per tool per broken limit. The limits are those of REA's compact input
schema profile, the ones strict clients are known to enforce:

| `limit=` | Broken when |
|----------|-------------|
| `schema-bytes` | the tool's `inputSchema` is above 13312 bytes |
| `depth` | the schema is deeper than 10 levels |
| `bare-enum` | any `enum` has no sibling `type` |
| `combinators` | any `oneOf`, `allOf` or `anyOf` appears |

A value exactly at a numeric limit is within it. The verb exits 0 even when
violation lines print, so a `.ci` decides with `reject=stdout:contains=tools-size violation`.
A malformed answer fails the verb with an error naming the tool and what could
not be read. `test/plugin/mcp-tools-list-structural-limits.ci` runs it against
a daemon.

<!-- source: internal/test/cli/cmd_mcp_calls.go — measureToolsSize, measureSchemaShape, toolsSizeReport -->

**Colons in expectation values.** `ParseKVPairs` splits a `.ci` directive on
`:`, but only where a colon introduces a real key token. A real key token is a
letter, then letters, digits, `-` or `_`, then `=`. An ordinary colon stays in
the value, so `contains=error: no such peer` asserts the whole sentence.
`json=`, `text=`, `hex=` and `pattern=` are consumed whole and keep everything
after them.

The shape that still splits is a value carrying something that looks like a key:
`contains=note:level=high` breaks at `:level=`. That split is deliberate,
because it is how the engine-step form `contains=aes-cbc:timeout=25` keeps
working. A needle of that shape therefore needs `pattern=`. `pattern=` must come
last on the line, because it consumes the remainder.

**This was not always so, and the history is the reason to keep the rule in
mind.** Until 2026-07-30 every colon split, so a `contains=` needle was silently
cut at its first colon: `contains="cacheScope":"public"` asserted only
`"cacheScope"`. A sweep found **203 assertions across 15 suites** weakened that
way. The re-armed assertions then exposed a security test,
`test/appliance/appliance-push-image-escape.ci`, that had never once exercised
the path-traversal guard it was named for. Its symlink resolved to a nonexistent
file, so the code returned "not found" long before the escape check. And the
truncated needle `error` accepted that result.

<!-- source: internal/test/ci/ciformat.go — ParseKVPairs complexKeys, splitOnKeyBoundary -->


### 3c. Task Tests (`test/plugin/task-*.ci`)

Eight files cover the `io.modelcontextprotocol/tasks` extension:
`task-cancel.ci`, `task-extension-advertised.ci`, `task-forbidden.ci`,
`task-identity-scope.ci`, `task-no-extension.ci`, `task-removed-methods.ci`,
`task-rib-routes.ci` and `task-update-ack.ci`.

Most pass the `--tasks` flag to `le test mcp`, which declares the
`io.modelcontextprotocol/tasks` identifier under
`_meta.clientCapabilities.extensions` on every request.
`task-no-extension.ci` deliberately omits the flag. It is the A/B twin of
`task-rib-routes.ci`, with the same peer and the same tool. It asserts that a
client which never declared the extension still gets its answer synchronously,
not a task handle.

Task creation is server-directed. The client sends an ordinary `tools/call`, and <!-- doc-links: ignore (JSON-RPC method name, not a path) -->
the daemon decides from the command's `ze:task-support` YANG annotation whether
to answer with a task handle. There is no per-call opt-in field to set.

| Directive | Purpose |
|-----------|---------|
| `task-call <tool> [<args>]` | Ordinary `tools/call` the server must answer with `resultType: "task"`. Prints the taskId | <!-- doc-links: ignore (JSON-RPC method name, not a path) -->
| `call-sync <tool> [<args>]` | Ordinary `tools/call` the server must answer synchronously (`resultType: "complete"`, no taskId) | <!-- doc-links: ignore (JSON-RPC method name, not a path) -->
| `task-get <id>` | Call `tasks/get`, print the status |
| `task-result <id>` | Print the result a terminal task carries, read off `tasks/get` |
| `task-update <id> [<json>]` | Call `tasks/update` with optional `inputResponses`. Requires an empty acknowledgement |
| `task-cancel <id>` | Call `tasks/cancel`. Requires an empty acknowledgement |
| `task-wait <id> <state>` | Poll `tasks/get` until the state matches |

<!-- source: internal/test/cli/cmd_mcp.go -- taskDirective -->

`$LAST` substitutes the most recent directive output (usually the taskId from
`task-call`). `task-update` and `task-cancel` deliberately do not update it,
because both return an empty acknowledgement rather than an identifier.

Tasks are polled, never pushed. `2026-07-28` has no server-to-client stream on
this transport, so `task-wait` polls `tasks/get` and does not wait on a
notification. The surviving method set is exactly `tasks/get`, `tasks/update`
and `tasks/cancel`. `tasks/list` and `tasks/result` are gone, and the terminal
payload now rides on `tasks/get`. `task-removed-methods.ci` asserts that the two
removed names answer as unknown methods, and it probes the surviving three in
the same run.

<!-- source: internal/component/mcp/streamable_tools.go -- callTool, createTask, tasksUpdate -->
<!-- source: internal/component/mcp/tasks.go -- TaskInfo.toWire -->

### 3d. Conformance Probes (`probe-*` directives)

The conformance surface -- header validation, version rejection, malformed
`_meta`, and the 405 on GET and DELETE -- is driven with the driver's
`probe-*` directives, which build deliberately-malformed requests that the
ordinary directives cannot express.

Each `probe-*` line queues one deviation; the next `probe` applies every queued
deviation, prints one result line, then clears the queue. A `probe` with nothing
queued sends a fully conformant request, which is how a test asserts the success
shape (`resultType`, `serverInfo`).

| Directive | Purpose |
|-----------|---------|
| `probe-header <name> <value\|->` | Set a request header verbatim, with no sentinel encoding; `-` omits the header |
| `probe-meta <key> <value\|->` | Set a `params._meta` field; `-` omits it. Short keys expand to their `io.modelcontextprotocol/` names |
| `probe-method <verb>` | HTTP verb for the next probe (default POST) |
| `probe-body <json\|->` | Send this exact request body; `-` sends an empty body |
| `probe <method> [<json params>]` | Send one request; prints `probe status=<http> code=<jsonrpc\|ok\|none> [data=<json>] [result=<json>] message=<text>` |

`MCP-Protocol-Version` is derived from the `_meta` protocolVersion value, so
`probe-meta protocolVersion <old>` sends a consistent pair that tests version
rejection (`-32022`), while `probe-header MCP-Protocol-Version <old>` sends a
header/body mismatch that tests `-32020`.

<!-- source: internal/test/cli/cmd_mcp.go -- probe-* stdin directives -->

### Forward-Path Claims

Claims about forwarding, per-destination egress filters, or wire-visible
re-advertisement must drive a real forward path. In practice that means the
`.ci` file must load a plugin that calls `ForwardUpdate()` or
`ForwardUpdatesDirect()` (for example `bgp-rs`) and then assert on the
destination peer with `expect=bgp:...` or another deterministic wire-visible
signal.

A two-peer setup by itself is not evidence. If no forwarding-capable plugin is
loaded, a destination `le test peer` may establish while no egress filter ever runs.
Those files must be marked `partial` or `blocked` instead of claiming full wire
coverage.

There is also a known single-`le test peer` multi-IP timing limitation for some
multi-destination scenarios. When a test needs one `le test peer` process to keep
multiple local-IP sessions alive long enough for deterministic wire assertions
and that timing remains flaky, the file should name that exact blocker and stay
`partial`/`blocked` until the fixture support exists.

### Test-Only Internal Plugins (`internal/test/plugins/`)

Some `.ci` tests need a synthetic Go-side producer to drive features whose
real producer requires privileged or external infrastructure. `fakel2tp`, for
example, drives L2TP route-change events without requiring kernel L2TP, PPP,
or a peer daemon. These plugins live under `internal/test/plugins/<name>/`
and are loaded only by DUT builds compiled with the `zetest` tag. Normal
production builds do not import `internal/test/plugins/all` and do not expose
these registry entries.

First occupant: `internal/test/plugins/fakeredist/`. Pattern:

| File | Role |
|------|------|
| `fakeredist.go` | Package state, command parser, batch builder/emitter |
| `store.go` | Current-set tracking + `reemitAll` for redistribute late-join replay |
| `register.go` | Plugin registration + `OnExecuteCommand` dispatcher + `ReplayRequest` subscription |
| `fakeredist_test.go` | Unit tests for the command surface |
| `yang/ze-fakeredist-cmd.yang` | The command tree, hidden, at the paths the plugin registers (`request fakeredist emit`, `show fakeredist consumed`), declaring every word each handler reads |

A test plugin's commands are judged like any plugin's: the dispatcher reads
the words after the command against the leaves its YANG declares at that same
path, and refuses a word the model does not declare before the plugin is asked
(`docs/architecture/api/commands.md`, "Every route validates", route R9). So
each test plugin that declares a command ships a `-cmd` module whose `request`
and `show` containers mirror its `CommandDecl` names, with `ze:command` at each,
and declare its arguments: `fakeredist`, `fakel2tp`, `fakeas112`, `fakefib`,
`fakeowner`, `fakeenrich`, `fakeopenpolicy` and `fakelifecycleignore` do. A
command with no node is refused at Stage 1 when the plugin runs forked
(`commands-are-nodes`), and the daemon that judges a forked test plugin is the
same `zetest` binary, so it holds the module compiled in through
`internal/test/plugins/all`. `TestEveryTestPluginCommandIsItsNodePath`
(`internal/test/plugins/all`) fails for a test plugin command with no node, as
`TestEveryPluginCommandIsItsNodePath` does for a shipped one. The plugin is
sent the words as typed, keywords included.
`TestFakeSenderLinesValidateAtThePluginPath` (`internal/test/plugins/all`)
runs each line shape the fixtures send through that judgment.
<!-- source: internal/test/plugins/all/command_nodes_test.go -- TestEveryTestPluginCommandIsItsNodePath -->

fakeredist tracks the routes it has emitted (`store.go`) and subscribes to
`redistevents.ReplayRequest`, re-emitting its current live set tagged with the
echoed `ReplayID` so the late-join `.ci` tests (`redistribute-late-join*.ci`) can
drive a peer-up replay in-process, the same way the real producers (static,
connected, l2tp) do.

The aggregator at `internal/test/plugins/all/all.go` blank-imports every
test-only internal plugin. `cmd/ze/plugins_zetest.go` imports that aggregator
only under the `zetest` build tag so functional tests can exercise fakeredist
and fakel2tp without polluting normal `cmd/ze` builds.

<!-- source: internal/test/plugins/fakeredist/register.go -- pattern reference -->
<!-- source: internal/test/plugins/all/all.go -- test-only aggregator -->
<!-- source: cmd/ze/plugins_zetest.go -- zetest-only import -->

`fakeowner` calls the interface and firewall engine operations the way a
feature plugin that owns kernel state would. Its `init()` grants it the device
name prefix `zfo` and reserves the table `ze_fakeowner`. Once started it
declares the bridge `zfo-wire` (MTU 1500, `192.0.2.1/24`), contributes the
table `fakeowner` with one input base chain, and asks for a link from that
bridge into a network namespace it holds. The namespace holder is the ze binary
re-run as `ze plugin fakeowner hold-namespace` in a new network namespace,
which needs `CAP_SYS_ADMIN`. `show fakeowner outcome` answers one token per
request, `bridge-accepted` or `bridge-refused: <reason>` and the same for
`table` and `link`, which is the barrier the container wiring tests wait on
before they read the kernel. A forked fakeowner must be declared under the
name `fakeowner`, because the engine judges the authenticated process name.

<!-- source: internal/test/plugins/fakeowner/register.go -- init -->
<!-- source: internal/test/plugins/fakeowner/fakeowner.go -- makeRequests, dispatchCommand -->
<!-- source: internal/test/plugins/fakeowner/namespace_linux.go -- startNamespaceHolder -->

`fakecrash` (`internal/test/plugins/fakecrash`) is the `zetest`-only fault
plugin for `./le test smoke selftest`. `ZE_TEST_FAKECRASH_MODE`
(`ze.test.fakecrash.mode`) selects its mode in both in-daemon and
separate-process runs. Crash modes inject unrecovered goroutine panics
(`mode-a`), recovered `taskguard` panics (`mode-b`), immediate exit without
handshake (`mode-c`), and data races (`mode-d`). Lifecycle modes inject
configure refusal (`refuse`), mid-hold exit (`mid-hold-exit`), unclean stop
(`unclean-stop`), and a passing baseline (`clean`).
<!-- source: internal/test/plugins/fakecrash/fakecrash.go -- runPlugin, startFault -->
<!-- source: internal/test/plugins/fakecrash/register.go -- EnvModeKey, init -->

### Kernel Capability and Module-Loader Fixture Overrides

Functional tests that exercise kernel-capability gating, `ze doctor` kernel
readiness checks, or the vendor-kernel module loader without altering the host
kernel redirect procfs and module-tree reads through private environment
variables:

| Variable | Build tag | Overrides |
|----------|-----------|-----------|
| `ze.test.doctor.procfs-root` | always registered (private) | `/proc` root for `kernelcap.ProcPath` (`sys/kernel/osrelease`, `sys/kernel/modprobe`, `sys/kernel/modules_disabled`, `modules`, `config.gz`) and doctor procfs reads |
| `ze.test.doctor.modules-file` | always registered (private) | `/proc/modules` path for `kernelcap.LoadedModules`. Setting it alone isolates `kernelcap.ProbeModules` from host `/lib/modules/<release>/modules.builtin` and host `/proc/config.gz` unless `ze.test.kernelcap.modules-root` or `ze.test.doctor.procfs-root` is also set |
| `ze.test.kernelcap.force` | `zetest` only | Comma-separated `<subsystem>=<present\|absent\|unknown\|denied>` probe overrides for enrolled capabilities; ignored by shipped builds |
| `ze.test.kernelcap.os-release` | `zetest` only | `/etc/os-release` (and `/usr/lib/os-release`) path read by `kernelcap.DetectVendor` for distribution-family classification; ignored by shipped builds |
| `ze.test.kernelcap.modules-root` | `zetest` only | `/lib/modules` root directory whose `<root>/<release>/modules.{builtin,dep}` files the vendor loader, `ProbeModules`, and `ze doctor` read; ignored by shipped builds |
| `ze.test.kernelcap.self-status` | `zetest` only | `/proc/self/status` path read by `internal/component/kernelcap/loader` to check `CAP_SYS_MODULE` (`CapEff` bit 16); ignored by shipped builds |

<!-- source: internal/component/kernelcap/probe.go -- procRootEnv, forceEnv, testOSReleaseEnv, testModulesRootEnv, testSelfStatusEnv, ProcPath -->
<!-- source: internal/component/kernelcap/probe_force_zetest.go -- TestOSReleasePath, TestModulesRoot, TestSelfStatusPath -->
<!-- source: internal/component/kernelcap/probe_force_shipped.go -- TestOSReleasePath, TestModulesRoot, TestSelfStatusPath -->
<!-- source: internal/component/kernelcap/modules_linux.go -- modulesFileEnv, LoadedModules -->
<!-- source: internal/component/kernelcap/probe_module_linux.go -- ProbeModules -->

VPP host-tuning and DPDK queue functional tests override topology and NIC
queue bounds hermetically through these registered private keys:

| Variable | Build tag | Overrides |
|----------|-----------|-----------|
| `ze.test.vpp.cpu.root` | always registered (private) | `/sys/devices/system/cpu` root read by VPP CPU isolation and worker placement checks |
| `ze.test.vpp.host.root` | always registered (private) | Filesystem root (`/proc`, `/sys`) read by `vpp-numa-alignment`, `vpp-smt-siblings`, multi-node `vpp-hugepages` fallback, and VPP sysctl floor/NUMA helpers |
| `ze.test.vpp.dpdk-queues.force` | `zetest` only | Comma-separated `<pci>=<rx>:<tx>|<max>|vfio-pci|unreadable` DPDK NIC channel bound overrides; ignored by shipped builds |

<!-- source: internal/component/vpp/cpuset.go -- cpuRootEnv, hostRootEnv, vppHostRoot, cpuSysfsDir -->
<!-- source: internal/component/vpp/queue_check_force_zetest.go -- dpdkQueuesForceEnv, forcedDPDKQueueProbe -->
<!-- source: internal/component/vpp/queue_check_force_prod.go -- forcedDPDKQueueProbe -->

`optionalboot` registers a pair that proves the boot rule for a plugin only an
optional dependency loads (`docs/architecture/api/process-protocol.md`, "A
plugin only an optional dependency loads"). `fake-optional-owner` owns the
`fake-optional-owner { }` section, and its one edge to `fake-optional-provider`
is in its `OptionalDependencies`. `fake-optional-provider` owns the
`fake-optional-provider { }` section and refuses every configuration it is
sent, so its start fails at Stage 2 every time. A config that writes only the
owner's section loads the provider through the optional edge alone: ze starts,
logs `fake-optional-owner running`, and reports the provider under
`doctor-plugin-stopped`. A config that also writes the provider's section names
it, and ze exits 1. Neither plugin declares a failure policy or
`FatalOnConfigError`, so only the boot rule tells the two outcomes apart. The
unit tests refuse a change to that shape.

<!-- source: internal/test/plugins/optionalboot/register.go -- init -->
<!-- source: internal/test/plugins/optionalboot/optionalboot.go -- runOwner -->
<!-- source: internal/test/plugins/optionalboot/provider/register.go -- init -->
<!-- source: internal/test/plugins/optionalboot/provider/provider.go -- runProvider, RefuseConfiguration -->
<!-- test: internal/test/plugins/optionalboot/optionalboot_test.go TestOwnerReachesProviderThroughOneOptionalEdge, TestProviderRefusesEveryConfiguration -->

The pool reload test uses the same internal `fakel2tp` plugin as a synthetic
subscriber. Its hidden `request fakel2tp pool address id <id> pool <default|name>`
and `request fakel2tp pool prefix id <id> pool <default|name>` commands invoke
the production pool handlers. The observer consumes the sole boot address,
widens its range with SIGHUP, and requires the next allocation to use the added
address while the first remains reserved. It also requests an address from a
new named pool and prefixes from the new default and named IPv6 blocks. Its
final `show l2tp pool` read requires both named pools to report their exact
ranges and reservation counts. The same reservation lifecycle also proves
transport identity: a PPPoE subscriber
uses the L2TP subscriber's exact numeric pair, receives a different named-pool
address, and retains it through another SIGHUP. The hidden
`request fakel2tp pool pppoe-address id <id> pool <default|name>` command supplies
the explicit PPPoE identity; `request fakel2tp pool release access <l2tp|pppoe> id <id>`
emits the real subscriber teardown topic. After each transport releases, the
observer requires the other transport's original address and exactly one live
reservation. After the final release it requires zero named IPv4 reservations.
This portable test proves
the daemon's reload and handler wiring; the existing Linux IPCP and interop
scenarios prove the wire and kernel paths. These commands require `fakel2tp`
to run internally and are absent from production builds.
<!-- source: internal/test/plugins/fakel2tp/pool.go -- poolAddress, poolPrefix -->
<!-- source: internal/test/fixture/l2tp_pool_reload.go -- l2tpPoolReload -->

`l2tp-pool-external-refuses.ci` checks an external alias with `ze doctor`, then
starts the actual pool process over TLS. It requires the pool-specific refusal,
the handler reason, the doctor code and the correction command. A transport
failure or nonzero exit alone cannot pass. The companion unit test requires
refusal before the first SDK declaration write.
<!-- source: test/plugin/l2tp-pool-external-refuses.ci -- doctor alias and TLS refusal -->
<!-- source: internal/component/l2tp/plugins/pool/external_mode_test.go -- TestPoolExternalRefusesBeforeDeclaration -->

`l2tp-pool-internal-reloads.ci` runs the same allocation and reload observer
with explicit internal placement. The unchanged `l2tp-pool-range-reload.ci`
separately checks automatic loading. These permitted modes share the daemon's
allocator, so external refusal cannot hide a refusal of every placement.
<!-- source: test/plugin/l2tp-pool-internal-reloads.ci -- explicit internal pool -->
<!-- source: test/reload/l2tp-pool-range-reload.ci -- automatically loaded pool -->

### BGP learned-export diagnostics and explicit roles

`bgp-policy-diagnostics-internal.ci` and its forked twin each start a real
ordinary RIB, reflector and route server. The driver asks the actual
`ze config validate` and `ze doctor` commands about supplied saved configurations:
C has no export policy, then an accepting policy, then a rejecting policy,
then the original absence again. C's learned-only finding clears for either
explicit policy, D's genuine reflector role is exempt and E retains its
external RFC8212 finding. Doctor uses supplied standard input, so it cannot
borrow a running daemon's different saved file.
<!-- source: internal/test/fixture/bgp_policy_diagnostics.go -- bgpPolicyDiagnosticsConfigs, bgpPolicyDiagnosticsReports, bgpPolicyDiagnosticsDoctor -->

Each carrier independently requires the daemon's Established C and E warnings,
including the editor fixes, and rejects a D warning. Actual sockets prove
ordinary output to B, local API output to C, external-source non-reflection at
D and a distinct genuine iBGP reflection at D with its originator and cluster
attributes. C's API fence and E's explicit End-of-RIB fence detect forbidden
routes on the same sockets after quiescence. No elapsed-time assertion decides
the absence. The two carriers keep a warning in one placement from satisfying
the other placement's log assertion.
<!-- source: internal/test/fixture/bgp_policy_diagnostics.go -- bgpPolicyDiagnosticsWire, bgpPolicyDiagnosticsRouteValue -->

### 4. Reload Tests (`test/reload/`)

Config reload tests - verify SIGHUP-triggered reload behavior end-to-end.

**Files:** All reload tests use `.ci` format with embedded config and tmpfs alternate configs.

**How they work:**
1. Daemon starts with initial config, establishes BGP session
2. Test peer verifies initial messages
3. `action=rewrite` replaces config file with alternate version in tmpfs
4. `action=sighup` sends SIGHUP to daemon PID (read from `daemon.pid` in tmpfs)
5. Daemon reloads config — peers restart if settings changed
6. Test peer verifies reconnection and new messages

**Example:**
```
# Initial config establishes session with one route
stdin=ze-bgp:terminator=EOF_CONF
bgp { peer loopback { remote { ip 127.0.0.1; } ... nlri { ipv4/unicast add 192.168.1.0/24; } } }
EOF_CONF

# Alternate config with two routes
tmpfs=config2.conf:terminator=EOF_CONF2
bgp { peer loopback { remote { ip 127.0.0.1; } ... nlri { ipv4/unicast add 192.168.1.0/24; ipv4/unicast add 10.0.0.0/24; } } }
EOF_CONF2

option=tcp_connections:value=2
expect=bgp:conn=1:seq=1:hex=...   # Initial route
action=rewrite:conn=1:seq=2:source=config2.conf:dest=ze-bgp.conf
action=sighup:conn=1:seq=2
expect=bgp:conn=2:seq=1:hex=...   # Both routes after reload
```

Each concurrent daemon has a separate tree store. The first stdin block keeps
`ze-bgp.conf` in the test work directory for existing rewrite fixtures; further
blocks use numbered `daemon-N/` directories, reused across that daemon's restarts.
An explicit file is authoritative at every start. A successful SIGHUP must
therefore be checked against the rewritten source and the post-reload behaviour;
a reload log alone does not prove that the intended bytes were applied.
<!-- source: internal/test/runner/runner_config.go -- zeConfigFileName -->

A reload is not a start. To prove that a daemon STARTED on the file a first
daemon left behind behaves as required, run the two daemons in sequence:
`cmd=foreground:seq=N:exec=le test fixture daemon/await-exit` waits until the
daemon named in `daemon.pid` has exited, and the next command,
`exec=ze start ze-bgp.conf`, starts a fresh daemon on that file. The runner
does not reap the first daemon before the test ends, so the barrier reads the
process state (state `Z` or no process) rather than `kill(pid, 0)`. A runner
waits only on a non-ze foreground command that is not the last one, which is
what makes the barrier block. The file usually names the same observer plugin,
so the plugin tells its two runs apart with a marker file it writes first.
Each `expect=stderr` line binds to the command above it, and the file-level
`expect=exit` asserts the LAST daemon only: every step of the first daemon
needs its own `OK:` line. `test/plugin/api-peer-save.ci` and
`test/plugin/api-peer-create-delete-rib.ci` use it.
<!-- source: internal/test/fixture/daemon_await_exit_fixture.go -- daemonAwaitExit -->
<!-- source: internal/test/runner/runner_exec.go -- runOrchestrated -->

The exit barrier derives its poll count from 75 percent of the runner's
published test budget and spaces attempts by 100 ms. An earlier
caller cancellation still ends the wait. Without a published budget, a
standalone invocation retains the 600-attempt fallback.
<!-- source: internal/test/fixture/daemon_await_exit_fixture.go -- daemonAwaitExit -->
<!-- source: internal/test/fixture/budget.go -- WaitAttempts -->

#### Service clients that read what a daemon serves

A log line written beside an install does not prove that the service answers
with the new config. A reload test of a service plugin asks the service itself,
through one of three `client/*` fixtures, so it asserts what a user receives.
Each client asks for one thing until the answer contains the expected text,
then prints `OK: <what> served <text> from <server>` on stderr, which the `.ci`
asserts with `expect=stderr:contains=OK: ...`.

| Fixture | Arguments | One attempt |
|---------|-----------|-------------|
| `client/dns-query` | `[tls://]<address:port> <name> <type> <expected text>` | one query; the text is matched against the rcode on the first line, then each answer record in presentation form. A bare address is asked over UDP; a `tls://` address over DNS over TLS (RFC 7858), for a server that answers on an unprivileged port only there. The client accepts the self-signed certificate Ze generates when no `cert-file` is set: it proves what the server answers, never who it is |
| `client/http-get` | `<url> <expected text>` | one GET; the text is matched against the body of a 200 answer. Any other status is a failed attempt |
| `client/tftp-get` | `<address:port> <file> <expected text>` | one octet-mode RRQ (RFC 1350), each ACK sent to the port the DATA came from; the text is matched against the file content. An ERROR packet, such as file not found, is a failed attempt |

The client polls because it starts beside the reload trigger and cannot know
when the reload lands. It tries up to 75 times, 200 ms apart, so it waits at
most 15 s, inside the 20 s daemon timeout every reload `.ci` sets; one request
is bounded at 1 s. An HTTP body is bounded at 4 MiB, which holds the `/metrics`
of a host with 256 CPUs and 512 interfaces, and a TFTP file at 64 KiB. A longer
answer is an error that names the limit. A daemon that keeps serving the old
config never matches, and the client fails with an error naming the last
failed attempt or the last answer it read, never a success the server did not
give.

```
cmd=foreground:seq=3:exec=le test fixture client/dns-query 127.0.0.1:$PORT b.example. SOA b.example.
expect=stderr:contains=OK: dns SOA b.example. served b.example.
```

`test/reload/geodns-reload.ci`, `as112-reload.ci` (DNS over TLS on `[::1]`),
`tftpserver-reload.ci` and `imageserver-reload.ci` use them.
<!-- source: internal/test/fixture/service_client_fixture.go -- serviceClientAwait, httpGetBody, tftpRead -->
<!-- source: internal/test/fixture/register_service_client.go -- init -->
<!-- test: internal/test/fixture/service_client_fixture_test.go TestHTTPGetBodyRefusesABodyPastItsLimit -->

Two more clients ask once and never poll. Their tests read what the config in
force answers, so a second attempt would accept a wrong answer that a later one
replaced. The `.ci` puts its own readiness step in front, and the step's
`exit=0` is the verdict. Both print their `OK:` line on stdout.

| Fixture | Arguments | What it requires |
|---------|-----------|------------------|
| `client/dns-client-subnet` | `<address:port> <name> <client address> <expected A address>` | one A query over UDP with the whole client address in the EDNS client subnet option (RFC 7871), /32 or /128. The answer is a response to that query, NOERROR, with exactly one A record, the expected one. `le dns query` sends no client subnet |
| `client/lg-next-hop-name` | `<port> <prefix> <next hop> <name>`, or `none <text>` for a name | the row a `POST /lg/search` answers for the prefix and the node of `GET /lg/graph?mode=nexthop&format=text` both show the next hop under that name. With `none`, both show the address alone, and `<text>`, the name of another next hop of the test, stands nowhere in the row |

```
cmd=foreground:seq=5:exec=le test fixture client/dns-client-subnet 127.0.0.1:$PORT app.geodns.example. 192.0.2.9 10.10.0.1:exit=0
cmd=foreground:seq=6:exec=le test fixture client/lg-next-hop-name $PORT2 10.60.1.0/24 192.0.2.7 IX:exit=0
cmd=foreground:seq=7:exec=le test fixture client/lg-next-hop-name $PORT2 10.60.2.0/24 203.0.113.9 none IX:exit=0
```

`test/plugin/geodns-source-address-group.ci`, `address-group-consumer-reload.ci`
and `lg-next-hop-range-address-group.ci` use them.
<!-- source: internal/test/fixture/dns_client_subnet_fixture.go -- dnsClientSubnet, judgeDNSClientSubnet -->
<!-- source: internal/test/fixture/lg_next_hop_name_fixture.go -- lgNextHopName, judgeLGNextHopRow, judgeLGNextHopNode -->

#### Clients that connect from one source address

A service with `allow-from` or `deny-from` answers some sources and closes the
others before it sends an octet. BGP answers a neighbor it refuses with one
NOTIFICATION. Four fixtures let a `.ci` ask that question from any loopback
address. Each one prints one line on stdout and exits 0, or fails with the
`ZE-OBSERVER-FAIL` sentinel.

| Fixture | Arguments | Passes when | Prints |
|---------|-----------|-------------|--------|
| `client/source-admitted` | `<tcp\|tls> <source> <addr:port> <request> <want>` | the answer starts with `<want>`, or is an HTTP/2 SETTINGS frame when `<want>` is `h2-settings` | `OK: <source> admitted` |
| `client/source-refused` | `<tcp\|tls> <source> <addr:port> <request>` | the connect succeeds, then the connection ends with zero octets read, by a close or a reset | `OK: <source> refused` |
| `client/bgp-rejected` | `<source> <addr:port>` | the connect succeeds, the client says nothing, and it reads one Cease, Connection Rejected (6/5) with no data, then a close | `OK: <source> rejected` |
| `client/port-closed` | `<tcp\|udp> <port>` | a TCP connect to `127.0.0.1` is refused, or a UDP bind of `0.0.0.0` succeeds | `OK: <port> closed` |

`<request>` is `none` (the client says nothing), `h2-preface` (the HTTP/2 client
preface, RFC 9113 Section 3.4) or `http-get <path>`. Over `tls` the client
speaks TLS 1.3 and accepts any certificate: it proves who is served, never who
serves. A refused TLS client sends its ClientHello and never gets to the
request, so give it `none`.

The connect, the TLS handshake, and the request with its answer each have 5
seconds. All three look once, so run them after the step that proves the daemon
serves: a listener that is not bound yet fails both source clients. A connection
that the daemon keeps open in silence fails them too, because it is no answer and
no refusal.

Two steps from one source print the same line, and an `expect=stdout:` under an
earlier step reads to the end of the run. Give every step its own `exit=0`.

```
cmd=foreground:seq=2:exec=le test fixture client/source-admitted tcp 127.0.0.1 127.0.0.1:$PORT http-get /mcp HTTP/1.:exit=0
expect=stdout:contains=OK: 127.0.0.1 admitted
cmd=foreground:seq=3:exec=le test fixture client/source-refused tcp 127.0.0.2 127.0.0.1:$PORT http-get /mcp:exit=0
expect=stdout:contains=OK: 127.0.0.2 refused
```

The `test/plugin/source-access-*.ci` files use them, and
`bgp-dynamic-range-address-group.ci` uses `client/bgp-rejected`.
<!-- source: internal/test/fixture/source_access_client_fixture.go -- sourceAdmitted, sourceRefused, judgeSourceRefused, portClosed -->
<!-- source: internal/test/fixture/bgp_rejected_client_fixture.go -- bgpRejected, judgeBGPRejected -->
<!-- source: internal/test/fixture/register_source_access_client.go -- init -->
<!-- test: internal/test/fixture/source_access_client_fixture_test.go TestSourceAdmittedJudgesTheAnswer, TestSourceRefusedJudgesTheClose, TestPortClosedProbes -->
<!-- test: internal/test/fixture/bgp_rejected_client_fixture_test.go TestJudgeBGPRejected, TestBGPRejectedReadsToTheClose -->

#### Source clients for UDP, BMP and a held connection

A UDP service that refuses a source says nothing, and so does a port that nobody
holds. Run the source that expects an answer first. Its answer proves that the
service listens, so the silence of the next step is a refusal. Then read the
refusal counter with `client/http-get`, which proves that the request arrived.

| Fixture | Arguments | Passes when | Prints |
|---------|-----------|-------------|--------|
| `client/source-l2tp` | `<admitted\|silent> <source> <addr:port>` | `admitted`: an SCCRP answers the SCCRQ. `silent`: no datagram comes back for 1 second | `OK: <source> got an SCCRP`, or `got no answer` |
| `client/source-coa` | `<nak\|silent> <source> <addr:port> <secret>` | `nak`: a Disconnect-NAK answers a signed Disconnect-Request for a session that does not exist. `silent`: no datagram comes back for 1 second | `OK: <source> got a Disconnect-NAK`, or `got no answer` |
| `client/source-tftp` | `<source> <addr:port> <file> data <text>`, or `error <code>` | the one answer to the RRQ is DATA block 1 that holds the text, or an ERROR with that code | `OK: <source> got the file`, or `got ERROR <code>` |
| `client/source-bmp` | `<source> <addr:port> <router>` | the collector reads an Initiation that names the router and a Termination, sends nothing, and closes without a reset | `OK: <source> ended a BMP session` |
| `client/source-keepalive` | `<source> <addr:port> <go-file> <result-file>` | `GET /metrics` answers 200 with a body twice on one TCP connection, before and after the go file exists | `HOLDING_CONN` after the first answer |
| `plugin/source-access-hub-dropped` | none | the running config holds `bus.hub.client.test-remote`, and no `server` and no `allow-from` beside it | `OK: bus hub holds client test-remote, no server and no allow-from` |

Each UDP client sends its request once. A source that expects an answer waits 5
seconds for it. A daemon binds these ports before it prints `Ze running.`, so a
request without an answer is a failure of the daemon and never a reason to ask
again. A `silent` source adds exactly 1 to the refusal counter.

`client/source-keepalive` runs in the background with `ready=HOLDING_CONN`. It
never connects again, so its second answer proves that the connection outlived
the config change. Its result file holds `OK: <source> kept its connection` or
`FAIL: <reason>`:

```
cmd=background:seq=3:name=holder:exec=le test fixture client/source-keepalive 127.0.0.2 127.0.0.1:$PORT2 group-edited holder.result:ready=HOLDING_CONN
cmd=foreground:seq=6:exec=le test fixture plugin/bus-touch-file group-edited:exit=0
cmd=foreground:seq=7:exec=le test fixture plugin/bus-wait-file holder.result:exit=0
cmd=foreground:seq=8:exec=le test fixture plugin/bus-assert-implied file-contains holder.result "OK: 127.0.0.2 kept its connection":exit=0
```

`test/reload/source-access-reload.ci` is that test.
<!-- source: internal/test/fixture/source_datagram_client_fixture.go -- sourceL2TP, sourceCoA, sourceTFTP, sourceDatagramCall.silent, sourceDatagramCall.exchange -->
<!-- source: internal/test/fixture/source_bmp_client_fixture.go -- sourceBMP, sourceClientCall.endBMPSession -->
<!-- source: internal/test/fixture/source_keepalive_client_fixture.go -- sourceKeepalive, heldConnection.getMetrics -->
<!-- source: internal/test/fixture/source_access_hub_dropped_fixture.go -- sourceAccessHubDropped, judgeSourceAccessHubDropped -->
<!-- test: internal/test/fixture/source_datagram_client_fixture_test.go TestJudgeSourceL2TPAnswer, TestJudgeSourceCoAAnswer, TestJudgeSourceTFTPAnswer, TestSourceDatagramAskFailsOnADroppedRequest, TestSourceDatagramSilentSendsOnce -->
<!-- test: internal/test/fixture/source_bmp_client_fixture_test.go TestSourceBMPJudgesTheClose, TestSourceBMPFailsOnAReset -->
<!-- test: internal/test/fixture/source_keepalive_client_fixture_test.go TestSourceKeepalive, TestSourceKeepaliveWaitsForTheGoFile -->
<!-- test: internal/test/fixture/source_access_hub_dropped_fixture_test.go TestJudgeSourceAccessHubDropped -->

### 5. VPP Tests (`test/vpp/`)

VPP functional tests are outside the default release gate. Run them with:

```bash
./le test functional vpp
```

The suite uses the compiled Go VPP API stub. Each test gets a fresh Unix socket,
so it needs no DPDK, vfio, root, or Python helper. The stub retains stateful
inventory for loopbacks (including `sw_interface_set_mac_address` updates), VLAN sub-interfaces (`create_vlan_subif` / `delete_subif`,
refusing admin-up while the parent is down), IPIP tunnels (`ipip_add_tunnel`, `ipip_del_tunnel`, `ipip_tunnel_dump`), the
ACL and stats-counter messages (`acl_add_replace`, `acl_del`, `acl_dump`,
`acl_interface_list_dump`, `acl_interface_set_acl_list`,
`acl_stats_intf_counters_enable`), IP tables seeded with default IPv4 table 0
and IPv6 table 0 (`ip_table_add_del`, `ip_table_dump`), IP routes and neighbors
(`ip_route_add_del`, `ip_route_add_del_v2`, `ip_route_v2_dump`,
`ip_route_lookup_v2`, `ip_neighbor_add_del`, `ip_neighbor_dump`), stateful SRv6
policies and steering (`sr_policy_add`, `sr_policy_del`, `sr_policies_dump`,
`sr_steering_add_del`, `sr_steering_pol_dump`), interface event subscriptions
(`want_interface_events` pushing `sw_interface_event`), tunnels and LCP
(`gre_tunnel_*`, `vxlan_add_del_tunnel_v3`, `vxlan_tunnel_v2_dump`, `wireguard_interface_*`,
`wireguard_peer_*`, `sw_interface_span_enable_disable`, `lcp_itf_pair_*`,
`add_node_next`), QoS/policing/classify/feature/uRPF (`policer_*`,
`classify_*`, `feature_*`, `qos_*`, `urpf_*`), NAT44-ED (`nat44_*`), and
Bond/LACP/L2/IPsec/PPPoE/VRRP (`bond_*`, `bridge_domain_*`,
`sw_interface_set_l2_bridge`, `ipsec_*`, `pppoe_*`, `vrrp_vr_*`; the IPsec
answers are in "What the stub refuses for IPsec" below). WireGuard and
IPsec private/preshared/crypto/integrity key bytes are redacted from the stub's
JSONL log. Pass `--strict` to exit non-zero on shutdown if any request hit the
generic fallback rather than an explicit handler. The emulator core lives in
`internal/test/vppstub`, backing both `le test vpp stub` (`CmdVPPStub` in
`internal/test/cli/cmd_vpp_stub.go`) and in-process `ze_vpp` reload conformance
tests (`internal/component/plugin/all/reload_conformance_vpp_test.go`).
`./le repo check` (`checkVPPStubParity`) walks all `api.RequestMessage` structs
constructed under `internal/` (outside tests and `le`) and fails if any lacks
a stub handler or binapi import under `internal/test/vppstub/vppstub*.go`.
<!-- source: internal/test/cli/cmd_vpp_stub.go -- CmdVPPStub -->
<!-- source: internal/test/vppstub/vppstub.go -- Start, RunCLI, runVPPStub -->
<!-- source: internal/test/vppstub/vppstub_acl.go -- vppStubACLTable, serveACLDump -->
<!-- source: internal/test/vppstub/vppstub_interfaces.go -- vppStubInterfaceTable.mutate, serveInterfaceDump -->
<!-- source: internal/test/vppstub/vppstub_srv6.go -- vppStubSRv6Table, serveSRv6Dump -->
<!-- source: internal/test/vppstub/vppstub_routes.go -- vppStubRouteTable, serveRouteOrNeighborDump -->
<!-- source: internal/test/vppstub/vppstub_tunnels.go -- vppStubTunnelTable, serveTunnelDump, serveLCPPairGetV2 -->
<!-- source: internal/test/vppstub/vppstub_traffic_nat.go -- vppStubTrafficTable, serveTrafficDump -->
<!-- source: internal/test/vppstub/vppstub_nat44.go -- vppStubNAT44Table, serveNAT44Dump -->
<!-- source: internal/test/vppstub/vppstub_protocols.go -- vppStubProtocolTable, serveProtocolDump -->
<!-- source: internal/test/vppstub/vppstub_ipsec_pppoe_vrrp.go -- vppStubProtocolTable.pppoeAddDelSession, vppStubProtocolTable.vrrpVRAddDel, serveIPsecPPPoEVRRPDump -->
<!-- source: internal/le/repo/vpp_stub_parity.go -- checkVPPStubParity -->
<!-- test: internal/test/vppstub/vppstub_test.go TestVPPStubRoutesAndInterfaceEvents -->
<!-- test: internal/test/vppstub/vppstub_acl_test.go TestVPPStubACLRoundTripAndLogging, TestVPPStubACLEdgeCasesAndInterfaceDeleteCleanup, TestVPPStubVLANSubifIPIPAndClassifyTableIDs -->
<!-- test: internal/test/vppstub/vppstub_srv6_test.go TestVPPStubSRv6PolicySteeringAndDump, TestVPPStubSRv6FaultInjectionAndMalformedBodies -->
<!-- test: internal/test/vppstub/vppstub_protocols_test.go TestVPPStubTunnelsWireguardTrafficNAT44Protocols -->
<!-- test: internal/le/repo/vpp_stub_parity_test.go TestVPPStubParityFailsOnMissingAndIgnoresNonRequest -->
<!-- source: internal/test/cli/cmd_vpp.go -- CmdVpp -->

#### What the stub refuses for IPsec

The stub gives the answers that the Facts of
[ipsec-8-ikev2-child-xfrm.md](architecture/ike/ipsec-8-ikev2-child-xfrm.md)
record for VPP v26.06. Its log holds the `retval` of each of these changes.

| Request | Answer |
|---------|--------|
| Add an SPD or an SA with a number in use | -116 |
| Delete an unknown SPD or SA | -6 |
| Delete an SA that a `PROTECT` entry names | 0. The SA stays until the entry goes |
| Delete an SPD | 0. The SPD leaves each interface, and the SAs of its entries stay |
| Add a `PROTECT` entry whose SA is absent | -11 |
| Add a `RESOLVE` entry | -9 |
| Bind an SPD to an interface that has one, the same SPD too | -12 |
| Bind to, or unbind from, a number that no interface has | -2 |

Entries are compared by their whole content, so the final entries of IPv4 and IPv6
are two entries. `ipsec_spd_dump` answers "IPv4" for an IPv6 address whose first 12
octets are zero. `ipsec_spd_interface_dump` answers the place of the SPD in the pool
of VPP, and not its number.

A bind turns on the four IPsec features of the interface, which `feature_is_enabled`
answers. An interface that is deleted leaves its binding. A new interface with the
same number is then listed as bound while its features are off.

`vpp-ipsec-takeover` kills ze alone, leaves the stub running and starts ze again. The
next ze must show the same rules in force, and the log must show one SPD that never
left its interface. `vpp-ipsec-takeover-unwanted` does the same, and deletes `vpn ipsec`
before the second start: the rules must stay as they are in the same stub, and
`show doctor` must report `doctor-ipsec-old-rules-kept`.
<!-- source: internal/test/vppstub/vppstub_ipsec.go -- ipsecSADAddDel, ipsecSPDAddDel, ipsecSPDEntryAddDel, ipsecInterfaceAddDelSPD, serveIPsecSPDInterfaceDump -->
<!-- source: internal/test/vppstub/vppstub_traffic_nat.go -- setIPsecFeatures -->
<!-- source: internal/test/fixture/vpp_ipsec_takeover_fixture.go -- vppIPsecTakeoverDriver, vppIPsecUnwantedDriver, judgeVPPTakeoverLog -->
<!-- test: internal/test/vppstub/vppstub_ipsec_test.go TestVPPStubIPsecSPDNumbers, TestVPPStubIPsecSAReferences, TestVPPStubIPsecBindings, TestVPPStubIPsecDeadBinding -->

#### Faults on demand

To inject deterministic VPP faults per message, start the stub with `--inject`:

- `--inject <message>:no-reply:while=<path>`: while the file at `<path>` exists,
  the stub reads that request, writes it to its log with `"withheld": true`,
  makes no change, and sends no reply. It answers every other request, the
  health ping included, so the connection stays up.
- `--inject <message>:refuse:while=<path>`: while the file at `<path>` exists,
  the stub reads that request, writes it to its log with `"refused": true`,
  makes no change, and replies with `VNET_API_ERROR_UNSPECIFIED` (`-1`) encoded
  in that message's registered `<message>_reply` layout.
- `--inject <message>:retval=<N>:after=<K>[:while=<path>]`: answers the first `K` calls normally,
  and starting on call `K+1` refuses with `int32` error code `N` and
  logs `"refused": true` with `"retval": N` until shutdown or trigger removal.

Remove the file and the stub answers normally again (use `while=` triggers
when recovery is tested). Repeat `--inject` for
another message. The stub refuses to start on a message it does not know, on one
without a `<message>_reply` (a dump ends with a ping the stub answers, so a
silent dump reads as an empty one), or on a `:refuse` or `:retval=` target whose reply carries
no `Retval` field.
<!-- source: internal/test/vppstub/vppstub_inject.go -- vppStubSilence, parseVPPStubRetvalAfterFault, refusalReplyBody, refusalReplyBodyWithRetval -->
<!-- test: internal/test/vppstub/vppstub_inject_test.go TestVPPStubInjectWithholdsOneReplyWhileItsFileExists, TestVPPStubInjectRefusesOneReplyWhileItsFileExists, TestVPPStubInjectRefusesWhatItCannotMake, TestVPPStubStrictAndRetvalAfterInjection -->

A listing of VPP is a dump, and `--inject` refuses the name of one. To leave every
listing without an answer, use `--inject control_ping:no-reply:while=<path>`: that
message ends each dump. The health ping is the same message, so such a test sets a long
`alive-time`, or Ze drops the connection. `iface-metrics-listing-fails` does this.
It also uses `--stats-traffic-file <path>`, which adds the octets in that file to
those that `eth0` received.
<!-- source: internal/test/fixture/vpp_fixture_metrics_listing.go -- metricsListingFails, metricsListingHangs -->
<!-- source: internal/test/vppstub/vppstub_stats_linux.go -- syncTrafficLocked -->

Three tests of the plugin suite use a silent reply: `vpp-wedged-fib-reports`,
`vpp-wedged-static-reports` and `vpp-wedged-iface-commit-reports`. Each sets the
reply limit to one second and checks the report, the counter against the number
of withheld requests, that Ze still answers commands, and the recovery.
<!-- source: internal/test/fixture/vpp_fixture_wedged_drivers.go -- wedgedFIBReports, wedgedStaticReports, wedgedIfaceCommitReports -->

Nine `test/vpp/vpp-firewall-*.ci` tests exercise the VPP firewall link hold
against the stub: boot (`vpp-firewall-links-wait-boot`), commit
(`vpp-firewall-links-wait-commit`), VPP restart
(`vpp-firewall-links-wait-restart`), disconnected queuing
(`vpp-firewall-pending`), no-firewall pass-through
(`vpp-firewall-none-no-wait`), late refusal fallback
(`vpp-firewall-late-refusal`), firewall plugin restart
(`vpp-firewall-links-wait-plugin-restart`), external VPP manager replacement
(`vpp-firewall-external-commits`), and unanswered-vs-refused retries with an
`interface:up`/`interface:down` EventBus observer
(`vpp-firewall-one-unanswered`). They parse the stub's JSONL log to prove every
`sw_interface_set_flags` admin-up follows a non-empty
`acl_interface_set_acl_list` on the same interface, parent before VLAN, and
tunnel deny-ACL removal before admin-up when the firewall leaves VPP.
<!-- source: internal/test/fixture/register_vpp_firewall_wait.go -- init -->
<!-- source: internal/test/fixture/vpp_fixture_firewall_wait.go -- startVPPFWRig, vppFWIfaceObserver, vppFWReadIfaceEvents -->
<!-- source: internal/test/fixture/vpp_fixture_firewall_wait_log.go -- vppFWAssertACLBeforeAdminUp, vppFWAssertParentUpBeforeVLAN, vppFWAssertDenyACLRemovedBeforeUp -->
<!-- source: internal/test/fixture/vpp_fixture_firewall_wait_drivers.go -- vppFWLinksWaitBoot, vppFWLinksWaitCommit, vppFWLinksWaitRestart, vppFWPending, vppFWNoneNoWait, vppFWLinksWaitPluginRestart -->
<!-- source: internal/test/fixture/vpp_fixture_firewall_wait_fault_drivers.go -- vppFWLateRefusal, vppFWExternalCommits, vppFWOneUnanswered -->
<!-- test: internal/test/fixture/vpp_fixture_firewall_wait_test.go TestVPPFWAssertACLBeforeAdminUp, TestVPPFWAssertParentUpBeforeVLAN, TestVPPFWAssertNoACLBind, TestVPPFWAssertDenyACLRemovedBeforeUp, TestVPPFWAssertNewACLBoundBeforeUp, TestVPPFWReadAndCountIfaceEvents -->

Two tests on the same rig ask which port of VPP the firewall acts on when an
interface finds its port by `mac match`. `firewall-vpp-follows-mac-match` asks it
at a start, for a masquerade, a port forward and a member of a network instance.
`firewall-vpp-card-arrives` asks it for a port that VPP gets later. In both, VPP
calls another port by the name of the interface.

The ports come from `--late-iface <name>:when=<path>`: the stub has the port from
the first dump after the file at `<path>` exists. Ports that appear together get
their indexes in the order of the command line, and each has the MAC address
`02:fe:00:00:<index>`, with the index in the last two bytes. The log entry of that
dump lists them under `revealed`, with `name`, `sw_if_index` and `mac`. The stub
sends no event for such a port, and cannot take it away again.

The cable switch comes from `--no-carrier <port>:while=<path>`: while the file at
`<path>` exists, `<port>` has no link. If `<port>` is admin up, creating the file
clears the link-up flag on `<port>` and its sub-interfaces in dumps and sends one
`sw_interface_event` with flags `0` for `<port>`; removing the file restores the
link-up flag and sends one `sw_interface_event` with `LINK_UP` alone for `<port>`.
<!-- source: internal/test/vppstub/vppstub_interfaces.go -- parseVPPStubLateIface, materializeLateInterfacesLocked, parseVPPStubNoCarrier, applyCarrierState -->
<!-- source: internal/test/fixture/vpp_fixture_firewall_mac_match.go -- vppFWFollowsMACMatch, vppFWCardArrives -->
<!-- test: internal/test/vppstub/vppstub_port_log_test.go TestVPPStubLateIfacesAreLoggedInOrder, TestVPPStubStaticMappingLog -->
<!-- test: internal/test/vppstub/vppstub_carrier_test.go TestVPPStubCarrierSwitch -->
<!-- test: internal/test/fixture/vpp_fixture_firewall_mac_match_test.go TestVPPFWNATPorts, TestVPPFWPortIndex, TestVPPFWPortsWithLobbyACL -->

The shutdown question, at
`test/vpp/vpp-shutdown.ci`, starts the normal hub with the stub and waits
for the hub's ready file after interface configuration. It requests SIGTERM,
requires the daemon's raw zero exit and normal completion message, rejects
declared cleanup failures, and checks the stub's final exit. A forced kill
fails acceptance while best-effort cleanup still owns both children. Run the
test through `./le test qemu ci test test/vpp/vpp-shutdown.ci`; this checks
the normal daemon lifecycle in Ze's system, not physical VPP forwarding or
deletion of configured interfaces.
<!-- source: internal/test/fixture/misc_fixture_vpp_shutdown.go -- vppShutdownDriver, vppShutdownReady, vppShutdownStopZe, vppShutdownCleanup -->
<!-- source: cmd/ze/hub/main.go -- writeReadyFile, runYANGConfig -->

The telemetry stat-groups test, at `test/vpp/vpp-telemetry-groups.ci`, starts
the normal hub against `le test vpp stub --stats-socket` (serving a VPP v26.06
memfd statseg in the same OS process for `SO_PEERPIDFD` pinning) and proves
selectable `vpp stats groups`, `per-node-counters`, AC-7 disabled refusal,
AC-3 commit/`show doctor` warning, Poll 2+ symlink `/err/` updates, per-group
failure isolation, hot-reload without VPP restart, and `show vpp` / `show vpp |
telemetry` equivalence across SSH and REST.
<!-- source: internal/test/fixture/vpp_telemetry_groups.go -- vppTelemetryGroupsDriver -->

The loopback MAC test, at `test/vpp/vpp-loopback-mac.ci`, seeds
`meta/instance/machine-id` in the DUT's disk store, starts the normal hub
against `le test vpp stub` with `dummy lo0 {}` and
`dummy lo1 { mac { address 02:aa:bb:cc:dd:ee; } }`, proves that
`create_loopback` and `show interface | json` carry the deterministic
host-unique locally-administered unicast MAC derived from `(machine-id, name)`
(never `de:ad:00:00:00:00`) and the explicit override on `lo1`, and reloads via
SIGHUP removing `mac { address }` on `lo1` to prove `sw_interface_set_mac_address`
and `show interface | json` restore `lo1` to its derived MAC.
<!-- source: internal/test/fixture/vpp_loopback_mac_fixture.go -- vppLoopbackMACDriver -->
<!-- test: internal/test/vppstub/vppstub_test.go TestVPPStubSetMACAddress -->

Two additional FIB scenarios in `test/vpp/` verify VPP route path encoding against
the stub: `test/vpp/vpp-blackhole-drop.ci` proves an authorized RFC 7999
BLACKHOLE route emits `FIB_API_PATH_TYPE_DROP` while an unauthorized prefix
stays `FIB_API_PATH_TYPE_NORMAL`, and `test/vpp/vpp-fib-lfa-backup.ci` proves
that primary (`preference 0`) and backup (`preference 1` with uniform repair
labels) paths are emitted together in `ip_route_add_del_v2` and then updated
atomically to a 1-path route (`preference 0`) with no intervening withdrawal
when the backup is removed. Under
`test/plugin/`, `test/plugin/fib-kernel-vpp-parity.ci` runs identical RIB
scenarios across `interface backend kernel` (`rtprotZE` Linux nexthop objects)
and `interface backend vpp` (`vpp stub`) and asserts effective route-set parity
and clean flush-on-stop.
<!-- source: internal/test/fixture/vpp_blackhole_drop_fixture.go -- vppBlackholeDropDriver, validateVPPBlackholeStates -->
<!-- source: internal/test/fixture/vpp_fib_lfa_backup_fixture.go -- vppFIBLFABackupDriver, vppFIBLFABackupScenario -->
<!-- source: internal/test/fixture/fib_kernel_vpp_parity_linux.go -- runKernelParityRun, readKernelParityTable -->

Twelve `option=needs-linux` functional scenarios in `test/vpp/` (required by
Linux `SO_PEERPIDFD` + `pidfs` validation on VPP API sockets in
`internal/component/vpp/process_peer_other.go`) exercise the remaining stub
surface end to end with `--strict` validation:
- `vpp-iface-loopback`, `vpp-iface-tunnel`, `vpp-iface-wireguard` (key-redacted
  log verification), `vpp-iface-mirror-lcp`, and `vpp-iface-monitor-event`
  (`want_interface_events` -> `sw_interface_event`)
- `vpp-fib-withdraw` (paired with `ze-peer` `option=update:value=withdraw-route:prefix=...[:after-file=...]`),
  `vpp-restart`, `vpp-route-dump`, and `vpp-fault-injection`
  (`--inject <msg>:retval=<N>:after=<K>`)
- `vpp-traffic-apply`, `vpp-firewall-acl-nat`, and `vpp-traffic-reply-timeout`
  (accepted-but-unanswered `policer_add_del` reply timeout while VPP keepalives
  and CLI remain responsive, followed by clean recovery on trigger removal)
<!-- source: internal/test/fixture/register_vpp_stub_scenarios.go -- init -->
<!-- source: internal/test/fixture/vpp_fixture_stub_iface.go -- vppIfaceLoopbackStubDriver, vppIfaceTunnelStubDriver, vppIfaceWireguardStubDriver, vppIfaceMirrorLCPStubDriver, vppIfaceMonitorEventStubDriver -->
<!-- source: internal/test/fixture/vpp_fixture_stub_routing.go -- vppFibWithdrawStubDriver, vppRestartStubDriver, vppRouteDumpStubDriver, vppFaultInjectionStubDriver -->
<!-- source: internal/test/fixture/vpp_fixture_stub_dataplane.go -- vppTrafficApplyStubDriver, vppFirewallACLNATStubDriver, vppTrafficReplyTimeoutStubDriver -->
<!-- source: internal/test/peer/peer.go -- Peer.flushReadyWithdrawals -->
<!-- test: internal/test/peer/withdraw_route_test.go TestPeerWithdrawRoute -->
<!-- test: internal/test/cli/cmd_peer_test.go TestPeerWithdrawRouteReachesConfig -->

Real-daemon evidence uses `./le test deployment vpp`. It starts VPP in Docker
and checks FIB, traffic, MPLS, IKE/IPsec, and VPP telemetry stat-groups
behavior.
`./le test deployment vpp-iface` checks the interfaces Ze makes in a real VPP:
what VPP holds after a commit, after a removal, and after Ze restarts beside a
VPP that kept running.
<!-- source: internal/le/test/deployment/actions.go -- Actions -->
<!-- source: internal/le/test/deployment/vppifacerestart.go -- proveZeRestart -->

### 6. Backend Apply-Path Unit Tests (Go `_test.go`)

Backends that talk to an out-of-process IPC surface (VPP GoVPP, a netconf server,
any future RPC-backed kernel) expose a narrow unexported operation interface
(`vppOps`, `netconfOps`, ...) with only the methods the Apply path needs. The
production adapter wraps the live transport; unit tests substitute a scripted
fake that records calls and can fail on the Nth request.

`internal/plugins/traffic/vpp/` is the reference implementation:

- `ops.go` defines `vppOps` (6 methods: `dumpInterfaces`, `dumpPolicers`,
  `policerAddDel`, `policerDel`, `policerDeleteByName`, `policerOutput`).
- `backend_linux.go` exposes an internal `applyWithOps(ops, desired)` entry
  point; `ops_linux.go` holds the `govppOps{ch api.Channel}` production
  adapter. `Apply` builds one through `newGovppOps` (`timeout_linux.go`)
  around the channel it opened and calls `applyWithOps`. The constructor
  installs the GoVPP reply deadline before it returns, so no request goes out on
  an unbounded channel. `ops_construction_test.go` is what keeps the constructor
  the only builder: it parses the package's own sources and fails on a
  `govppOps` built outside it. That scan reads the three forms that name the
  type directly and says so in its own comment, so it is a ratchet against the
  inline literal this replaced rather than a proof of impossibility.
- `apply_test.go` defines `fakeOps` (records a `[]string` of labeled calls,
  supports `failOnNthAddDel` for deterministic partial-failure tests) and
  covers the create/update/undo/reconcile/orphan branches without a running
  VPP daemon.

Use this pattern when adding a new backend whose Apply path would otherwise
require full-stack integration tests to cover every undo / reconcile branch.

<!-- source: internal/plugins/traffic/vpp/ops.go -- vppOps interface -->
<!-- source: internal/plugins/traffic/vpp/backend_linux.go -- applyWithOps, Apply -->
<!-- source: internal/plugins/traffic/vpp/ops_linux.go -- govppOps adapter -->
<!-- source: internal/plugins/traffic/vpp/timeout_linux.go -- newGovppOps, the constructor Apply uses -->
<!-- source: internal/plugins/traffic/vpp/apply_test.go -- fakeOps + Apply-path tests -->

### 7. Decode Tests (`test/decode/`)

BGP message decoding tests verify that wire bytes decode to the expected JSON.
They use `.ci` files for command-based tests and still accept legacy `.test`
fixtures. The runner executes the `exec=` line as written, with `ze` replaced by
the binary under test and the named `stdin=` block piped to it as one line, so a
flag `ze show bgp decode` does not know fails the test. The line ends in `| json`,
and the runner compares the Ze event of the one message the `bgp-decode`
envelope carries. A legacy `.test` or `decode=` file names a message type
rather than a command, so the runner builds
`ze show bgp decode --<type> [-f <family>] <hex> | json` for it and refuses a type it has no
flag for.
<!-- source: internal/test/runner/decoding.go -- DecodingTests.Discover, DecodingRunner.Run -->
<!-- source: internal/test/runner/decoding_ci.go -- parseDecodeCmdLine, legacyDecodeArgs -->

**Format:**
```
stdin=payload:hex=<hex-encoded-bgp-message>
cmd=foreground:seq=1:exec=ze show bgp decode --family <family> - | json:stdin=payload
expect=json:json=<expected-json>
```

JSON validation compares parsed objects field by field with key order ignored,
volatile fields removed, and `peer`/`neighbor` naming normalized.
<!-- source: internal/test/runner/decoding.go -- compareJSON, normalizeNeighborSection -->

### Install Tests (`test/install/`)

Install functional tests cover the offline install surface and the appliance
kernel, initrd, and ISO actions. The kernel builder is native Go in
`internal/appliance/kernelbuilder`; Docker and QEMU are backends of the same
driver.

```bash
./le test functional installer
./le test qemu installer
./le test qemu installer-iso
./le test qemu installer-scenarios
./le test qemu installer-ventoy
```

The QEMU actions self-skip with one visible line when the operator-supplied
installer kernel or a required host tool is unavailable. A real failure exits
non-zero.

Every kernel builds on a host of its own arch, so the suite tests a target arch
only on a CPU of that arch. A fixture whose arch is incidental asks for the
host's arch (`hostKernelArch`), and runs on every host. A test that needs a
build for one arch, such as `test/appliance/appliance-build-arm64-goarch.ci`,
carries `option=needs-arch:value=arm64` and reports SKIP on any other host, with
a reason naming both arches (`docs/architecture/testing/ci-format.md`, Options).
A test that only names an arch runs everywhere: `kernel-qemu-arch-alias.ci`
proves `aarch64` is read as arm64 by path validation on an arm64 host and by the
host-arch refusal naming arm64 elsewhere, and
`test/appliance/appliance-kernel-cache-arch-identity.ci` only queries the cache.

The compiled install fixture models Docker's create, attached start and exact-ID
removal separately. It checks that the build container is removed before the
ownership-repair container is created, and that the repair container is removed
before the build returns, while keeping the worker's fragment, mount and
provenance assertions. It is not daemon-lifetime evidence.

The synthetic worker uses compiled `make` and `merge_config.sh` stand-ins that
validate command arguments and preserve the seeded resolved config and artifacts.
The worker's real required-symbol checks still read that config and its manifests.
This proves worker orchestration and manifest enforcement. Kernel compilation
and guest boot require their own proofs.
<!-- source: internal/test/fixture/install_worker_commands.go -- installWorkerMake, installWorkerMergeStub -->
<!-- source: internal/test/fixture/install_fixture.go -- runSyntheticWorker -->

`TestKernelContainerCancellationJoinsBeforeRepair` supplies that separate
lifecycle proof against a real Docker daemon when
`KERNEL_CONTAINER_PROOF_IMAGE` names a locally cached image containing `/bin/sh`,
`sleep`, `chown`, `cat` and `touch`; it never pulls an image. Its heartbeat must
stop before output repair, the owned container must be gone when `Build`
returns, the originating cancellation must remain detectable, and a foreign
sentinel must still be running. This proves container lifecycle only, not a
kernel compilation, guest boot or architecture result.

`TestKernelCommandInterruptRemovesOwnedContainers` (`internal/appliance`) takes
the same image and the same worker one layer up, through the operator's stop of
`ze appliance kernel --builder docker`: the test runs the command in its own
process over a minimal installer registry and sends itself SIGINT once the
worker beats. The command must exit with status 1, name the cancellation on
stderr, print no `kernel ready` line, and remove every container its build
created before it returns, while the foreign sentinel keeps running. The only
substitution is a unique builder image tag, so the shared `ze-kernel-builder`
image is never retagged. Without the variable it skips.

<!-- source: internal/appliance/kernelbuilder/container_lifetime_proof_test.go -- TestKernelContainerCancellationJoinsBeforeRepair -->
<!-- source: internal/appliance/kernel_container_cancel_test.go -- TestKernelCommandInterruptRemovesOwnedContainers -->

<!-- source: internal/le/test/install/register.go -- the install suite command -->
<!-- source: internal/test/fixture/install_fixture.go -- hostKernelArch, syntheticBuildRequest -->
<!-- source: internal/appliance/kernelbuilder/driver.go -- Build -->
<!-- source: internal/appliance/kernelbuilder/worker.go -- RunWorker -->
<!-- source: internal/le/test/functional/actions.go -- Actions -->
<!-- source: internal/le/test/qemu/actions.go -- Actions -->

### IS-IS Tests (`test/isis/`)

IS-IS functional tests cover the native IS-IS component (ISO/IEC 10589, RFC 1195
/ 5305 / 5301): config parse -> YANG schema -> NET/system-id validation ->
component startup. They exercise the config-wiring surface only; live adjacency,
LSDB, SPF, and FRR interop run as QEMU integration tests (raw L2 needs
`CAP_NET_RAW` on a Linux veth) and are owned by the runtime sibling specs.

| File | What it verifies |
|------|------------------|
| `isis-config.ci` | A valid `isis { net ... }` block validates through the real YANG schema and the `isis-net` custom validator; a structurally invalid NET is rejected |
| `isis-adjacency.ci` | The per-interface adjacency leaves (circuit-type, hello-interval, hold-multiplier, priority, level) validate on a point-to-point and a broadcast circuit; a hold-multiplier of 0 is rejected by the YANG range. Live adjacency (two nodes reaching Up) is proven by the `TestISISAdjacencyUp` unit test and the `adjacency_integration_linux_test.go` QEMU integration test |
| `isis-doctor-raw-socket.ci` | The `isis-raw-socket` doctor check reports the raw-socket / `CAP_NET_RAW` readiness of the transport |
| `isis-flooding.ci` | The CSNP and PSNP PDUs the flooding child builds for LSDB synchronisation (whole-range CSNP with a TLV 9 LSP-entry; PSNP ack/request TLV 9) decode through `ze isis decode`. Live reliable flooding (a three-node line converging, the SRM flood timer, CSNP/PSNP request/ack, the P2P initial CSNP, purge re-flood) is proven by the in-memory engine wiring tests (`TestISISLSDBSync`, `TestISISFloodSRMTimer`, `TestISISCSNPGapRequest`, `TestISISPSNPAck`) plus the QEMU integration tests and the FRR interop scenarios (isis-13) |
| `isis-auth.ci` | The authentication config surface validates through the real YANG schema: named `key-chains` with a `key-id`, an algorithm enum (cleartext / hmac-md5 / hmac-sha-256), a `$9$`-encoded secret, and per-level (area/domain) + per-interface (IIH) `key-chain` references; an invalid algorithm enum is rejected. Live sign-on-send / verify-on-receive, wrong-key rejection, TLV-10-first ordering, the LSP checksum-after-sign interaction, authenticated purges, hitless rotation, and constant-time compare are proven by the unit tests (`TestISISAuthSignVerify*`, `TestISISAuthReject`, `TestISISAuthLSPChecksumAfterSign`, `TestISISAuthPurge`, `TestISISAuthRotation`, `TestISISAuthSecretEncoding`) plus the QEMU integration tests and the `isis-auth-frr` interop scenario (isis-13) |
| `isis-redist-bgp.ci` | The redistribution config surface validates through the real YANG schema: `redistribute { destination bgp { import isis } }` is accepted (the single source name `isis` is registered with the source registry, so the `redistribute-source` validator/completion accept it), and `redistribute { destination isis { import connected/static/bgp } }` is accepted (`destination isis` is a runtime-validated free-form list key); `destination isis { import isis }` validates but is a runtime no-op (loop prevention). Live route flow (an IS-IS SPF route in the BGP RIB; a connected/static/BGP prefix as a TLV 135 entry in an IS-IS LSP and in a peer's RIB) is proven by the unit tests in `internal/plugins/isis/redistribute` (`TestISISProducerRegistered`, `TestISISRegisterSource`, `TestISISRedistSourceToBGP`, `TestISISRedistSourceWithdrawToBGP`, `TestISISRedistConsumerConnected`/`Static`/`BGP`/`Withdraw`/`UpDownBit`/`Name`/`LogsFailure`, `TestISISConnectedAdvertise`, `TestISISRedistSelfImportRejected`, `TestISISRedistRegistrationOrder`, `TestISISRedistMetricBoundary`) plus the QEMU `isis-redist-frr` interop scenario |
| `isis-ipv6.ci` | A dual-stack `isis { ... }` config (per-interface `address-family ipv6-unicast`) validates through the real YANG schema, the IPv6 SPF + install pass is wired (a second `BuildRoutesV6` over the shared tree feeding an IPv6-family Loc-RIB Installer), and `show rib isis \| limit family ipv6/unicast` returns an empty list with no adjacency (no phantom IPv6 routes). Live dual-stack flow (TLV 232 link-local in the Hello, TLV 236 in the LSP, an fe80:: next-hop IPv6 route in the kernel, IPv6 redistribution both ways) is proven by the unit tests (`TestISISOriginateTLV236`, `TestISISOriginateTLV232Scope`, `TestISISProtocolsSupportedDualStack`, `TestISISIIHTLV232LinkLocal`, `TestISISIPv6SPFNextHop`, `TestISISIPv6LinkLocalNextHop`, `TestISISIPv6RouteLocRIBInsert`, `TestISISIPv6MetricAboveMaxIgnored`, `TestISISRedistConsumerIPv6`, `TestISISRedistSourceIPv6`) plus the QEMU `isis-dualstack-frr` interop scenario (isis-13) |
| `isis-show.ci` | The full `show isis <noun>` / `clear isis <action>` surface dispatches through the engine: with a NET and a passive interface (so the engine starts without `CAP_NET_RAW`), `show isis neighbor` returns an empty array, `show isis database` carries the own LSP, `show isis database \| recursive` expands TLVs, `show rib isis` is present, `show isis interface` reports the passive circuit, `show isis hostname` maps the local System ID to the configured name (TLV 137), `show isis spf-log` is present, the bare `clear isis adjacency` is refused naming `clear isis adjacency all`, and `clear isis adjacency all` / `clear isis counters` return a status payload (no `unknown command`). Proxy arg-rejection and render shape are unit-tested in `cmd_show_test.go` / `show_test.go` |
| `isis-doctor.ci` | The IS-IS doctor codes are explainable (`ze show diagnostic doctor-isis-net-missing` / `doctor-isis-system-id-mismatch` / `doctor-isis-raw-socket`), and `ze doctor '\|' json` against a config whose `system-id` disagrees with the NET emits `doctor-isis-system-id-mismatch`. The net-missing and raw-socket firing paths are unit-tested (`doctor_test.go`, isis-3 `transport/doctor_test.go`) |

The nine FRR interop scenarios (`test/interop/scenarios/isis-{p2p,lan-dis,dualstack,auth,convergence,redist,purge-reorig,max-metric,per-level-hello}-frr`)
exercise the protocol against a live FRR `isisd` over the shared Docker bridge: P2P
adjacency + convergence, LAN DIS election + pseudo-node LSP, IPv4+IPv6 reachability,
HMAC-MD5 authentication, link-down reconvergence, IS-IS<->BGP redistribution,
re-origination above a purge of Ze's own LSP (ISO/IEC 10589 clause 7.3.16.4 c),
maximum-link-metric SPF exclusion, and per-level hello timers.
`isis-purge-reorig-frr` floods a purge of Ze's own LSP at a sequence Ze never
issued, and FRR must end up holding Ze's LSP at a HIGHER sequence with a live
holdtime, with Ze still in FRR's Level-1 topology.
`isis-max-metric-frr` advertises Ze's eth0 at the maximum link metric 2^24 - 1,
and Ze must not install the FRR prefix that link is the only path to (RFC 5305
section 3), while the adjacency stays Up and FRR still decodes the metric.
`isis-per-level-hello-frr` gives one broadcast circuit a different
`hello-interval` and `hold-multiplier` under each level container, and FRR must
read back one holding time per level: 9 seconds at Level-1 and 120 at Level-2,
against a circuit-wide pair that advertises 30 at both.
They are the goal-validation evidence for the IS-IS umbrella and run under the
Linux Docker interop harness (`test/interop/daemons` has `isisd=yes`), not on darwin.

Run with `./le test functional isis`. The offline wire-decode suite is separate:
`./le test functional isis-wire`.
<!-- source: internal/le/interoplab/bgp/check_special.go -- checkISISOwnLSPPurge, checkISISMaxLinkMetric, checkISISPerLevelHelloTimers -->
<!-- source: internal/le/interoplab/bgp/check_isis.go -- checkISISMaxLinkMetric, checkISISPerLevelHelloTimers -->
<!-- source: internal/le/test/isis/register.go -- the isis suite command -->
<!-- source: test/isis/isis-config.ci -- config validation evidence -->
<!-- source: test/isis/isis-adjacency.ci -- adjacency config-surface evidence -->
<!-- source: test/isis/isis-flooding.ci -- flooding evidence -->
<!-- source: test/isis/isis-auth.ci -- authentication evidence -->
<!-- source: test/isis/isis-ipv6.ci -- dual-stack evidence -->

The OSPF FRR interop scenarios exercise the unified OSPF engine against a live FRR
`ospfd`/`ospf6d` over the shared Docker bridge. The OSPFv3 set proves a P2P and a broadcast
(DR/BDR + Network-LSA + Link-LSA) adjacency, ABR inter-area summary install
(`ospfv3-multiarea-frr`: FRR installs Ze's area-1 prefix `2001:db8:a1::/64` as an inter-area
route), stub-area ABR default origination (`ospfv3-stub-frr`: FRR installs the Ze-originated
`::/0`, no Type-5 leak), broadcast DR route install (`ospfv3-broadcast-frr`), a route between two LAN routers that are
neither DR nor BDR (`ospfv3-lan-dr-others-frr`), the flooding of a received Link-LSA by a Ze
Designated Router (`ospfv3-lan-ze-dr-frr`), and ASBR
redistribution into AS-External / NSSA Type-7. Route assertions on the shared LAN use a
passive dummy interface carrying a unique global prefix that exists only on Ze, since a
segment prefix connected on both sides cannot be asserted as a route. They run under the
Linux Docker interop harness only (raw IPv6 proto 89 over `ff02::5`), not on darwin.
<!-- source: internal/le/interoplab/bgp/checkers.go -- OSPFv3 scenario checks -->
<!-- source: internal/le/interoplab/bgp/check_extras.go -- OSPFv3 database checks -->
<!-- source: internal/plugins/ospf/origination_v6_stub.go -- v6 stub default origination (v6ApplyAreaTypePolicy) -->

---

## CLI Reference

Common suite form:

```
le test bgp <suite> [options] [ID_OR_NAME...]
le test <suite> [options] [ID_OR_NAME...]
```

Common selection options:

| Option | Meaning |
|--------|---------|
| `--list`, `-l` | List as `N/TOTAL ID NAME`, with one-based ids, the tests the other selectors select, or every test when there is none |
| `--all`, `-a` | Run all tests in the suite |
| `--start ID` | Run the test matching `ID` or exact name, then every later test in suite order |
| `--pattern TEXT` | Run tests whose id or name contains `TEXT` as typed, not a regex or a glob |
| `ID_OR_NAME...` | Run only the listed tests |

Common run options:

| Option | Meaning |
|--------|---------|
| `-t`, `--timeout N` | Timeout per test for `.ci` BGP/VPP runners |
| `-p`, `--parallel N` | Max concurrent tests for `.ci` runners |
| `-v`, `--verbose` | Show verbose failure output |
| `-q`, `--quiet` | Minimal output |
| `-s`, `--save DIR` | Save logs for BGP/VPP and shared `.ci` suite runners |
| `--port N` | Base port for BGP/VPP `.ci` runners |
| `-c`, `--count N` | BGP `.ci` stress mode, run each selected test N times |
| `--server ID`, `--client ID` | BGP `.ci` manual split-debug modes |
<!-- source: internal/test/cli/cmd_bgp.go -- zeTestParseRunCLI, zeTestPrintRunUsage -->
<!-- source: internal/test/cli/ci_runner.go -- runCISubcommandInner -->
<!-- source: internal/test/cli/cmd_vpp.go -- zeTestParseVPPCLI, zeTestPrintVPPUsage -->
<!-- source: internal/test/cli/cmd_editor.go -- cmdEditorMain -->
<!-- source: internal/test/cli/cmd_web.go -- cmdWebMain -->

`--save` also preserves failures before the normal assertion checks, including a
foreground helper's failure or timeout and a failed `await=stderr` fence with or
without `then=stop`. After the child owners stop and join every output writer,
the orchestrated runner saves both stdout and stderr streams for peers and
clients, plus the expected and received wire messages, once. The original
failure remains the verdict; teardown output is diagnostic evidence, not a
substitute for the missing assertion. A save failure is reported as a warning
without replacing the test's original result.
<!-- source: internal/test/runner/runner_exec.go -- runOrchestrated -->
<!-- source: internal/test/runner/runner_output.go -- saveTestOutput -->
<!-- test: internal/test/runner/last_helper_test.go TestFailedOrchestratedRunSavesLateOutput, TestEarlySaveWaitsForOwnedWriterJoin -->

### Replaying a captured BGP session

`le test replay` is a tool root, not a suite: it takes one capture file instead
of test ids.

```
le test replay [--json] [--local-as N] [--peer-as N] [--router-id N] <capture-file|->
```

A capture file of `-` is read from stdin, so a capture piped from the machine
that produced it needs no temporary file.

The file comes from a peer with `capture { enabled true; }` set
(`docs/guide/configuration.md`, Protocol Event Capture). Replay opens a
`Session`, gives it a fake clock, and feeds every captured message through
`Session.ReadAndProcess`, the same function the daemon's read loop calls. It
then reports the FSM states, the prefixes each UPDATE announced and withdrew,
the config operations the capture recorded, and any NOTIFICATION the session
sent back.

The session identity comes from the capture header. The three flags override it
and exist for a file written before the header carried one; a wrong local AS
turns an iBGP session into an eBGP one and the replay stops reproducing the run.

`--json` emits the report as one object, which is what a developer diffs between
two builds to bisect a fix.

<!-- source: internal/test/cli/cmd_replay.go -- runReplay, replayIdentity -->
<!-- source: test/plugin/bgp-capture-replay.ci -- capture then replay, end to end -->

---

## Test IDs

Each test has a one-based decimal id printed by `--list`. The id is the stable
selector to pass positionally or to `--start`; in a full-suite list or run it
matches the `N` in `N/TOTAL`. A line like `42/120  42  bgp-open` means "test id
42 is the 42nd test in a 120-test suite."
<!-- source: internal/test/runner/record.go -- GenerateNick -->
<!-- source: internal/test/runner/record_collection.go -- Tests.List -->

**Examples:**
```bash
# Run test id 4
le test bgp encode 4

# Run tests 1, 41, and 42
le test bgp encode 1 41 42

# Resume at id 42
le test bgp encode --start 42
```

---

## .ci File Format

The `.ci` file is the **source of truth** for bidirectional testing. Full format documentation: [`docs/architecture/testing/ci-format.md`](architecture/testing/ci-format.md)

```
# Tmpfs: embed config inline
tmpfs=test.conf:terminator=EOF_CONF
peer test-peer { remote { ip 127.0.0.1; } ... }
EOF_CONF

# Options
option=file:path=test.conf
option=asn:value=65000

# Commands and expectations
cmd=api:conn=1:seq=1:text=update text next-hop 10.0.1.1 nlri add 10.0.0.0/24
expect=bgp:conn=1:seq=1:hex=FFFF...
expect=json:conn=1:seq=1:json={...}
```

### Line Types

| Action | Example | Description |
|--------|---------|-------------|
| `tmpfs=` | `tmpfs=file.conf:terminator=EOF` | Embed file content inline |
| `option=` | `option=file:path=test.conf` | Test configuration |
| `cmd=` | `cmd=api:conn=1:seq=1:text=...` | API command |
| `cmd=background:...:name=` | `cmd=background:seq=1:exec=ze -:name=responder` | Start a background process under a handle |
| `cmd=stop:` | `cmd=stop:seq=3:name=responder[:signal=kill\|term][:await=<text>]` | Terminate a named background process mid-test (SIGKILL default), with `await=` only once it has printed the text |
| `expect=bgp:` | `expect=bgp:conn=1:seq=1:hex=...` | Expected wire bytes. `prefix=`, `contains=`, `announced=`, `withdrawn=` and `ordered=` expect part of a message: when none arrives, the failure says `Missing: the received message does not match <key>=<hex>`, not a decode error (`docs/architecture/testing/ci-format.md`, "BGP Wire Expectations") |
| `expect=json:` | `expect=json:conn=1:seq=1:json=...` | Expected JSON |
| `expect=stdout:` | `expect=stdout:contains=text` | Substring match in the stdout of the `cmd=` above it, never its stderr |
| `expect=stderr:` | `expect=stderr:pattern=...` or `contains=...` | Regex or substring match in the stderr of the `cmd=` above it |
| `expect=syslog:` | `expect=syslog:pattern=...` | Regex pattern in syslog |
| `reject=stdout:` | `reject=stdout:contains=text` or `pattern=...` | Fail if the output (stdout or stderr) of the `cmd=` above it contains the substring, or matches the regex |
| `reject=stderr:` | `reject=stderr:contains=text` or `pattern=...` | `contains=`: fail if the output (stdout or stderr) of the `cmd=` above it contains the substring. `pattern=`: fail if the whole run's stderr matches the regex, wherever the line sits |
| `reject=syslog:` | `reject=syslog:pattern=...` | Fail if syslog matches regex |
| `action=notification:` | `action=notification:conn=1:seq=1:text=...` | Send NOTIFICATION |
| `action=rewrite:` | `action=rewrite:conn=1:seq=2:source=config2.conf:dest=ze-bgp.conf` | Rewrite config file |
| `action=sighup:` | `action=sighup:conn=1:seq=2` | Send SIGHUP to daemon |
| `action=sigterm:` | `action=sigterm:conn=1:seq=2` | Send SIGTERM to daemon |

### Waiting without sleep (the quiesce barrier)

Prefer a completion signal over a fixed `time.sleep` (the ci-sleep ratchet in
`internal/le/doc/wiring.Answer` counts sleeps in `test/**/*.ci`). Existing
options: `ze_api.wait_for_event` / `wait_for_shutdown` / `wait_for_post_startup`
(block on a delivered event / bye / post-startup RPC), `expect=event`, and
`http=wait`.

For "I changed something, now assert its downstream effect", use the **quiesce
barrier**: `ze_api.quiesce()` (or the `request quiesce` command) sends
`ze-plugin:system-quiesce`, which blocks until every registered subsystem has drained
its pending async work (the BGP forward pool among them) and then replies. So
`send(route); quiesce()` guarantees the route is on the peer wire with no sleep.
See `docs/architecture/api/commands.md` "Quiesce Barrier".

<!-- source: internal/test/fixture/misc_fixture_observers.go -- quiesce -->
<!-- source: internal/component/plugin/server/quiesce.go -- ze-plugin:system-quiesce handler -->

`fixture.Observe` requires a successful quiesce after its scenario. A sent
UPDATE event or `updates-sent` counter can precede TCP flush, so it does not replace this
barrier. A transport error, engine refusal or non-done status fails the observer.
The observer reports `ZE-OBSERVER-FAIL` before it requests shutdown, while the
daemon can still relay the report.
<!-- source: internal/test/fixture/fixture.go -- observeConfigured, ReportFailure -->

The runner gives a daemon that its test stops itself a share of the test's
budget (`selfStopGrace`) to exit before it signals it; otherwise it signals the daemon as soon as the peers
are done, which in a test with no peer is about a second after start. It knows
the daemon stops itself in two ways. An observer script the `.ci` embeds carries
`request shutdown` in its own text. A compiled fixture carries the command in
its Go body, which no text of the `.ci` shows, so it declares it at
registration: `Register(name, driver, StopsDaemon)`. The runner reads both: it
scans the embedded files for the command, and it finds every fixture the `.ci`
starts, in the `run` of an `external` plugin block in any embedded
configuration and in an `exec=` step, and asks that declaration. Every
registration whose driver reaches `request shutdown`, through `Observe` or by
dispatching it itself, declares `StopsDaemon`, and no other one does: a unit
test of the fixture package
(`TestEveryDaemonStoppingRegistrationDeclaresStopsDaemon`) follows each
driver a registration passes through the functions, methods and variables of
the package it names, and refuses a declaration missing or undue. A helper
that registers a driver its caller passes in (`registerFixture`,
`registerPassed`) takes a final `properties ...Property` parameter and hands
it on, so the caller declares; the test refuses a helper that drops them.
<!-- source: internal/test/fixture/fixture.go -- Register, StopsDaemon -->
<!-- test: internal/test/fixture/register_stops_daemon_guard_test.go -- TestEveryDaemonStoppingRegistrationDeclaresStopsDaemon, TestStopsDaemonWalkJudgesEveryShape -->
<!-- source: internal/test/fixture/register_live_stages.go -- init -->
<!-- source: internal/test/fixturedecl/fixturedecl.go -- DeclareStopsDaemon, StopsDaemon, FixtureOf -->
<!-- source: internal/test/runner/self_stop_fixture.go -- recordStartsSelfStoppingFixture -->
<!-- source: internal/test/runner/runner_exec_util.go -- tmpfsRequestsDaemonShutdown, selfStopGrace -->
<!-- test: internal/test/runner/self_stop_fixture_test.go -- TestRecordStartsSelfStoppingFixture -->
<!-- test: internal/test/fixture/register_live_stages_test.go -- TestLiveStagesDeclaresItStopsTheDaemon -->
<!-- source: internal/test/fixture/plugin_fixture_05.go -- p05RunActivePlugin, p05CustomFlowspecPlugin, p05DDoSFlowspecAnnounce -->

Custom observers that stop the daemon also need a checked quiesce after their
last sent-event or sent-counter gate. An initial source End-of-RIB does not
complete a later destination write. `rsObserver04`, `medRawDrop09` and
`accumulatorIsolation09` use `plugin01Quiesce` at that final boundary.
`runPlugin13` owns this barrier for every successful scenario whose shutdown
flag is true, including `routeServerReplay13` and `opaqueWithdraw13`.
<!-- source: internal/test/fixture/plugin_fixture_04_route_server.go -- rsObserver04 -->
<!-- source: internal/test/fixture/plugin_fixture_09_bgp.go -- medRawDrop09, accumulatorIsolation09 -->
<!-- source: internal/test/fixture/plugin_fixture_13.go -- runPlugin13, routeServerReplay13, opaqueWithdraw13 -->
<!-- source: internal/test/fixture/plugin_fixture_01.go -- plugin01Quiesce -->

Plugin registration readiness is not BGP establishment. Before requesting
shutdown, an observer waits for the peer state or sent-payload counter its wire
assertions require. The check peer must linger while observer work remains.
`plugin/filter-irr-update` uses the existing peer-progress wait before its manual
refresh, then quiesces before shutdown. An IRR status reply alone must not end a
still-opening scripted peer.
<!-- source: internal/test/fixture/plugin_fixture_07_irr.go -- filterIRRUpdate07 -->

The package-wide observer lifecycle guard,
`TestPluginObserversWaitForTheScriptedPeer`, follows invoked scenario callbacks
from both named driver functions and inline drivers. A callback passed to
`Observe` reaches its scenario's peer waits; a wait merely named or passed to a
helper that ignores it does not count.
Package callback and invoker names are resolved against their lexical
declarations: a same-named local or parameter never credits an unused package
function. An unrelated inner shadow that has left scope hides nothing.
It follows a callable type-switch alias only while both the original callback
and that case's alias remain stable. Ignored or discarded callbacks and aliases
that are reassigned, shadowed or address-taken do not count. Peer-command string
concatenation is recognized only when every operand resolves to a literal,
package constant or stable bound argument; an unknown operand or an unsent
command supplies no peer wait.
<!-- source: internal/test/fixture/plugin_fixture_peer_wait_test.go -- observerWalk.invoke, observerWalk.handedOn, observerPackage.packageFunction, observerPackage.paramUseBody, observerPackage.stringValue -->
<!-- test: internal/test/fixture/plugin_fixture_peer_wait_guard_test.go -- TestPluginObserverPeerWaitGuardRefusesFalsePasses -->
<!-- test: internal/test/fixture/plugin_fixture_peer_wait_test.go -- TestPluginObserversWaitForTheScriptedPeer -->

A count wait covers every scripted peer only when it counts distinct peers and
requires at least as many peers as the `.ci` scripts. The guard credits
`rsObserver04` as a count wait only when `requireReplay` is the literal `true`.
<!-- source: internal/test/fixture/plugin_fixture_peer_wait_test.go -- observerWalk.readWait, scriptedPeer.waitedOnBy -->
<!-- source: internal/test/fixture/plugin_fixture_04_route_server.go -- rsObserver04 -->

`plugin/filter-irr-readmit` removes the IRR list under the running session and
then releases the peer's script. The peer sends an End-of-RIB after its initial
announcement, and the fixture waits for `eor-received` before refreshing the
missing list. The session
finishes the preceding UPDATE's synchronous filter decision and held-route
tracking before it counts that marker; `updates-received` alone advances before
the filter decides. The peer then checks the ROUTE-REFRESH bytes before sending
the route again, and the observer waits for that accepted announcement before
requesting shutdown.
<!-- source: internal/test/fixture/plugin_fixture_07_irr.go -- filterIRRReadmit07 -->

A fixture proving a plugin-originated End-of-RIB sets
`behavior { manual-eor true }`, waits for Established, then quiesces initial
sync before sending its marker. Disabling graceful restart does not suppress
Ze's initial-sync marker.
<!-- source: internal/component/bgp/reactor/peer_initial_sync.go -- sendInitialRoutes -->
<!-- source: internal/component/bgp/reactor/reactor_api_forward.go -- AnnounceEOR -->

BFD log observers own their stderr pipe independently of `exec.Cmd.Wait`.
After requesting shutdown they reap the child and join the scanner through
EOF, including late forbidden lines. A pipe that stays open after child exit
has a bounded drain and reports failure; an early reader close is not accepted
as successful teardown.
<!-- source: internal/test/fixture/plugin_fixture_03_bfd.go -- runZeUntilLogsRejecting03 -->

#### Payload-predicate waits

The FlowSpec orphan scenarios use compiled drivers. The restore-cause driver
copies the test's original configuration over the active input, requests a
reload and uses `daemon/await-answer` to require an authenticated BGP answer
with the peer established. The repair drivers take the fix from the orphan
diagnostic itself, split its quoted command into literal argv and execute it.
The removed-section case then executes the record-removal command named by
that same diagnostic while the daemon owns the store, and requires a second
answered doctor report without the orphan or runtime-not-checked diagnostic.
They never edit the daemon's store directly.
<!-- source: internal/test/fixture/ddos_flowspec_native.go -- ddosFlowspecRestoreCause, ddosFlowspecRunRestart, ddosFlowspecClearOrphan -->

The fatal-plugin driver owns a real `ze start running.conf` subprocess and
waits for it before the next local doctor command. It forwards stdout and
stderr separately and succeeds only after reaping a normal child exit 1.
Cancellation, a signal, a start failure and every other status fail the driver.
The functional test retains the fatal-stop log and persistent-record assertions.
<!-- source: internal/test/fixture/doctor_plugin_fatal_stop.go -- doctorPluginFatalStop, doctorPluginFatalWait -->

When the wait is "block until an *observed payload* matches a condition" (not a
one-shot barrier), use a payload-predicate wait so the test blocks exactly until
the condition holds instead of a guessed duration:

- `ze_api.wait_until(predicate, attempts=20, delay=0.25)` — poll an arbitrary
  `predicate()` (e.g. kernel FIB state via `ip route show`) until true.
- `api.dispatch_until(cmd, predicate)` — re-dispatch `cmd` until
  `predicate(result)` is true; returns the winning result dict.
  `dispatch_until_done(cmd)` is the `status=="done"` special case.
- `api.wait_for_event(timeout, predicate)` — return the first delivered event
  whose decoded (JSON) form satisfies `predicate` (`predicate=None` keeps the
  legacy "first event of any type" behavior).

The symmetric first-class form for `.ci` engine steps is the declarative
predicate grammar `expect=output:matches=<regexp>` / `absent=<substr>` /
`json=<path>=<value>` (and `expect=stream:matches=`); see
`docs/architecture/testing/ci-format.md` "Engine Steps".

<!-- source: internal/test/fixture/fixture.go -- Poll, Dispatch -->
<!-- source: internal/test/runner/engine_steps.go -- parseEngineExpectContains, engineOutputSatisfied -->

#### Reading a record answer

Every `dispatch-command` answer is a sequence of lines. The Go SDK and fixture
drivers read the document head, records, and terminator through the framed RPC
connection. The record-answer fixtures use `sdk.Records`, so the engine and the
test share the production framing implementation.
<!-- source: internal/test/fixture/plugin_fixture_11.go -- record answer fixture -->
<!-- source: pkg/plugin/rpc/answer_write.go -- WriteDocumentAnswer -->

#### Declaring a pipe alias

`ze_api.declare_pipe(command, name, expansion, description="")` adds one entry to
the `pipes` list of the Stage 1 message. It names a CLI pipe alias over one of
this plugin's own commands, so call it after `declare_command` for that command
and before `declare_done`.

The alias only SELECTS among the keys the command answers with, so the fake
plugin must answer with a payload that carries them. Register the answer with
`api.on_execute_command(handler)`. Type the alias with `ze cli -c`, which is
where the daemon resolves the chain. `ze cli` with no command argument resolves
it in the client process, where no declared alias is registered.

A bad declaration fails the plugin's whole Stage 1 registration. The engine then
stops the plugin before it can report the refusal, so assert it in the daemon
log.
`test/plugin/plugin-pipe-alias.ci` drives the accepted path, and
`test/plugin/plugin-pipe-alias-collision.ci` drives the refusal.
<!-- source: internal/test/fixture/plugin_fixture_11.go -- pipe alias fixtures -->
<!-- source: pkg/plugin/rpc/types.go -- PipeDecl -->

#### Writing a record answer: the Go SDK test plugin

`le mock record-plugin` is a Go SDK plugin whose command handlers answer with a
walk. A `.ci` spawns it the way it spawns the engine-step executor:

```
bus {
	endpoint record-plugin {
		external {
			run "le mock record-plugin";
		}
		encoding json;
	}
}
```

It registers seven commands. Six are each one property of the record path, and
the seventh is one property of the plugin route's argument judgment.

| Command | What it produces |
|---------|------------------|
| `show test records walk` | 300 rows of 60000 bytes, so the walk streams AND the collection is wider than one 16 MB wire message |
| `show test records fault` | 12 rows, one of them wider than any line can carry, so the answer reports 11 applied and 1 rejected |
| `show test records document` | 2 rows that each fit one line and collapse into a document that does not, so the DOCUMENT is what the answer rejects |
| `show test engine answer` | what the plugin read from the engine's own streamed answer to `system command list` |
| `show test records table` | 300 rows against a declared column schema, so the head says `tab` and each row is a positional array |
| `show test records object` | the same 300 rows with no schema declared, so the head says `map` and each row carries its own names |
| `show config cat` | a JSON object whose `received` member is `record-plugin received: ` and the arguments it was sent (an object, because the engine refuses a bare JSON string as a plugin's finished answer). The model declares a mandatory `id` of 1..128 characters at this path and no daemon builtin serves it, so the engine's plugin route (`Dispatcher.routeToProcess`) is the only judge of what reaches the plugin |
<!-- source: internal/test/cli/cmd_record_plugin.go -- CmdRecordPlugin, recordRows, recordColumnRows, recordTableColumns, engineAnswerReader, recordArgumentCommand -->

`records object` and `records table` are a PAIR, and neither means anything alone. They answer the same
data through handlers that differ only in `plugin.Records.Fields`, so the
document an operator receives from one is the document they receive from the
other. That equality is what says the head carried the column names and the
consumer zipped each positional row against them.

Seven `.ci` files drive it from the operator's seat over `ze cli`.

| Test | Proves |
|------|--------|
| `test/plugin/plugin-owned-command-streams.ci` | every row of a plugin-owned command's walk reaches the operator, one line each |
| `test/plugin/plugin-reads-engine-answer.ci` | a plugin reads a streamed engine answer through `Plugin.DispatchCommandAnswer` and acts on it |
| `test/plugin/plugin-command-partial-fault.ci` | applied rows and rejected rows reach the operator together |
| `test/plugin/plugin-command-document-too-wide.ci` | a collapsed document no line can carry is rejected by name, and the answer still reaches its terminator |
| `test/plugin/answer-payload-unchanged.ci` | every row an operator receives, on both wire shapes, is byte for byte the bytes `recordRow.AppendTo` wrote |
| `test/plugin/stream-answer-renders-table.ci` | a declared column schema reaches the head, the rows travel as values alone, and the operator renders them as a table |
| `test/ui/cli-argument-refused-plugin-route.ci` | the plugin route refuses an over-long or missing `id` before the plugin is asked, and an `id` at the bound reaches the plugin |

`answer-payload-unchanged.ci` is the one that reads the PAYLOAD rather than the
frame. `recordRow.AppendTo` writes each row with no marshaler, so the test builds
the expected bytes from the two numbers the walk is sized by. It then compares
them literally. What it exists to catch is a frame that parses cleanly and hands
the operator a byte the producer never wrote.

`| raw` is the rendering it uses. `| ndjson` decodes and re-encodes each record
on purpose, which alphabetizes the producer's key order.
<!-- source: internal/component/command/render_records.go -- writeRecordJSON -->

The row sizes are load-bearing, and each test states its own preconditions. The
two readings of a walk are the same document by design, so a fixture of ordinary
rows would pass with the record path removed. A collection wider than one wire
message, and a row wider than one line, are the two payloads whose readings
differ. A short walk whose rows each fit and whose collapse does not is the
third, and it separates the bound on a row from the bound on the document.
<!-- source: pkg/plugin/rpc/answer_write.go -- WriteRecordAnswer, boundedRecord -->

The engine holds answer lines for a consumer that has not been scheduled yet,
and readLoop never waits for that consumer. The queue is bounded by BYTES
(`answerQueueMaxBytes`, four maximum-size messages), not by lines. Until
2026-09-24 it was a line bound derived from the producer's burst
(`AnswerBufferThreshold + 3`), and that abandoned whole answers of active
consumers that were merely not scheduled in time: `plugin-reads-engine-answer.ci`
and `answer-many-records.ci` went red under suite load with
`answer queue full: consumer fell behind, answer abandoned`. A late consumer now
receives the whole answer. Only a consumer that leaves 64 MiB unread loses it,
and it sees `ErrAnswerQueueFull` and a truncated verdict.

`stream-answer-renders-table.ci` reads through `| first 100`. It measures the column schema it was written
for rather than the queue.
<!-- source: pkg/plugin/rpc/mux.go -- answerQueueMaxBytes, answerCall, ErrAnswerQueueFull -->
<!-- source: pkg/plugin/rpc/message.go -- AnswerBufferThreshold, the burst the queue is sized from -->

#### Reading the exec channel's answer frame

The SSH exec channel puts the rendering on stdout and opts into the stderr
answer frame only when the client sends `ZE_ANSWER_FRAME=1`. A plain `ssh`
client leaves that variable unset and receives clean rendered output and JSON on
stdout with zero answer frame lines on stderr. `ze cli` sets `ZE_ANSWER_FRAME=1`,
consumes the frame, and shows an operator the rendering. A test that drives
`ze cli` therefore sees what the frame became, never the raw frame bytes.
<!-- source: internal/component/ssh/session.go -- execAnswerFramed -->
<!-- source: internal/component/ssh/answer.go -- answerFrame, writeExecRecords, writeExecDocument -->

To check both plain and framed OpenSSH sessions, drive the daemon with OpenSSH
instead:

1. Generate an ed25519 key pair in the test.
2. Put the public half in the user's `public-keys` block.
3. Run `ssh -i ./testkey -p <port> <user>@127.0.0.1 "<command>"` without
   `ZE_ANSWER_FRAME` to verify plain stdout and zero frame lines on stderr.
4. Run the same command with `ZE_ANSWER_FRAME=1` in the client environment and
   `-o SendEnv=ZE_ANSWER_FRAME`. Keep stdout and stderr apart.
5. Add `-o LogLevel=ERROR`. Without it the client's own known-hosts notice
   lands on the same stream.

With `-o SendEnv=ZE_ANSWER_FRAME` and `ZE_ANSWER_FRAME=1`, `ssh` parses nothing
and its stderr carries the daemon's byte-counted answer frame, byte for byte.

`test/plugin/exec-answer-unconditional.ci` drives the native driver and frame
checker. It proves that plain `ssh` receives clean rendered output and JSON with
zero frame lines on stderr, and that an opt-in `ZE_ANSWER_FRAME=1` session
receives byte-counted frames while rejecting malformed document, stream, error,
and unknown-command frames.
<!-- source: internal/test/fixture/plugin_fixture_06_shell.go -- fixture06ExecAnswerDriver, fixture06CheckPlainResult, fixture06CheckFramedResult -->
<!-- source: internal/test/fixture/plugin_fixture_06_decoder.go -- fixture06FrameCheck -->

| Test | Proves |
|------|--------|
| `test/plugin/exec-answer-unconditional.ci` | plain `ssh` receives clean rendered output and JSON with zero answer frame lines on stderr, while a client sending `-o SendEnv=ZE_ANSWER_FRAME` with `ZE_ANSWER_FRAME=1` receives the daemon's byte-counted answer frame on stderr with the kind at offset zero and every count a count of bytes |

<!-- source: internal/component/ssh/session.go -- execAnswerFramed -->
<!-- source: internal/component/ssh/answer.go -- answerFrame, writeExecRecords, writeExecDocument -->
<!-- source: test/plugin/ssh-pubkey-auth.ci -- the key pair this reuses -->

### Pending BGP refusal delivery

The pending-refusal driver owns two sequential real daemons with the same
configuration. The first runs under `le test fail-syscall syscall write errno
EIO length 21`; the second runs without the filter. The driver itself stays
outside the filtered process tree. This filter refuses every daemon or child
`write(2)` of exactly 21 bytes, regardless of descriptor, so the scenario keeps
the established session at negotiated HoldTime zero and sends its inputs from
the unfiltered driver.

Each run establishes one passive peer, sends a valid OPEN on a second TCP
connection from that peer, and waits for that connection to close. The filtered
case must deliver no NOTIFICATION and must retain one
`doctor-bgp-pending-refusal-undelivered` event in both `show errors` and
`show doctor`, naming the second connection's endpoint, `write NOTIFICATION`,
the EIO cause and `ze show bgp peer`. The unfiltered control must send the
exact 21-byte Cease / Connection Collision response and retain no such event.
Both runs then send an UPDATE over the original socket and require the received
route, one connection establishment, no dropped connection and Established
state. The `.ci` separately asserts the production WARN output.

<!-- source: internal/test/fixture/pending_refusal_daemon_fixture.go -- pendingRefusalDaemon, pendingRefusalRun, pendingRefusalReports -->

### Tmpfs (Virtual File System)

Tmpfs allows embedding config files directly in `.ci` files:

```
tmpfs=peer.conf:terminator=EOF_CONF
peer test-peer {
    remote {
        ip 127.0.0.1;
        as 65533;
    }
    local-as 65533;
}
EOF_CONF

option=file:path=peer.conf
```

At runtime, Tmpfs files are written to a temp directory. This enables self-contained tests without separate `.conf` files.

### Directive Placement

Test directives belong to one of two scopes:

| Scope | Consumer | Placement |
|-------|----------|-----------|
| Test runner | The `le test` process itself (seeds `proc.Env`, drives orchestration) | File level, outside any `stdin=...` block |
| `le test peer` stdin | The `le test peer` subprocess reading its stdin at runtime | Inside the `stdin=peer:terminator=X` block |

Which directives are valid inside a `stdin=peer:` block is not listed here. `le test peer`'s own parser is the definition of that set, `ClaimLine` (`internal/test/peer/expect.go`) is the function that answers it, and the runner's peer-block guard reads that answer rather than a second list (`internal/test/runner/peer_contract.go`). A list beside it drifts, and it did: it omitted `option=asn`, `option=bind`, `option=linger`, `option=silent`, `option=await_eor` and `reject=bgp`, and it named `option=timeout`, which the test runner consumes rather than `le test peer`. The directives and their keys are documented in `docs/architecture/testing/ci-format.md`.

A directive `le test peer` claims must stay in-block, so the subprocess receives it. A directive the RUNNER consumes must stay outside, so the runner sees it.

`option=conn_map:value=router-id` sorts each accepted connection batch by the BGP router ID in OPEN. `option=conn_map:value=remote-ip` sorts each batch by the TCP source address, which stays stable when reload tests intentionally change router IDs. With `conn_map`, `option=tcp_connections:value=N` is the batch size; if expectations remain after one batch, `le test peer` accepts another batch and continues with the next `conn=N` rules.

`option=stop-reading:value=true[:conn=N]` makes a check peer stop reading connection N after the daemon's first UPDATE, while it keeps the connection open and keeps sending KEEPALIVEs. Use it to test what ze does when a peer stops accepting data: `option=silent` stops the peer's writes and keeps its reads, and closing the connection is a different event. The peer lets go of that connection only once ze has closed it, so a later connection proves ze dropped the session (`test/plugin/session-peer-stops-reading.ci`). The keys and the refusals are in `docs/architecture/testing/ci-format.md`.

**`option=env:var=K:value=V` is consumed by the test runner (it appends to `proc.Env` when spawning `ze`/`le test peer`/helper processes) and therefore MUST live at file level, outside any `stdin=peer:` block.** Placing it inside the block used to be silently dropped — the directive would be handed to `le test peer`, which ignores it, and the target process would never see the variable. The parser now rejects this at `bin/le test <suite> -list` time with an error naming the exact directive and pointing at this section.

<!-- source: internal/test/runner/record_parse.go — parseAndAdd peer-block loop -->

**Correct placement:**

```
# option=env belongs ABOVE the stdin=peer block.
option=env:var=ze.log.bgp.server:value=debug

stdin=peer:terminator=EOF_PEER
option=timeout:value=15s
option=open:value=inspect-open-message
expect=bgp:conn=1:seq=1:hex=FFFF...
EOF_PEER
```

**Rejected at parse time:**

```
stdin=peer:terminator=EOF_PEER
option=timeout:value=15s
option=env:var=ze.log.bgp.server:value=debug   # <-- PARSE ERROR
expect=bgp:conn=1:seq=1:hex=FFFF...
EOF_PEER
```

### Logging Tests

Tests can verify logging behavior using `option=env:`, `expect=stderr:`, `reject=stderr:`, and `expect=syslog:`.

**Example: Verify server subsystem logs to stderr**
```
option=file:path=mytest.conf
option=env:var=ze.bgp.log.server:value=debug

expect=bgp:conn=1:seq=1:hex=FFFF...
cmd=background:seq=1:exec=le test peer --port $PORT:stdin=peer
cmd=foreground:seq=2:exec=ze -:stdin=ze-bgp:timeout=10s
expect=stderr:pattern=subsystem=server
```

An expected stderr pattern reads the stderr of the `cmd=` line above it, so a
pattern about the daemon's log sits under the line that runs the daemon.

**Example: Verify DEBUG messages are filtered at INFO level**
```
option=file:path=mytest.conf
option=env:var=ze.bgp.log.server:value=info

expect=bgp:conn=1:seq=1:hex=FFFF...
cmd=background:seq=1:exec=le test peer --port $PORT:stdin=peer
cmd=foreground:seq=2:exec=ze -:stdin=ze-bgp:timeout=10s
reject=stderr:pattern=level=DEBUG
```

A `reject=stderr:pattern=` is a log check over the whole run's stderr: it
reads every command's stderr wherever it sits in the file, so it also sees a
daemon started after it. Every other reject reads both streams of the command
above it.

**Example: Verify syslog backend**
```
option=file:path=mytest.conf
option=env:var=ze.bgp.log.server:value=debug

expect=bgp:conn=1:seq=1:hex=FFFF...
expect=syslog:pattern=subsystem=server
```

When `expect=syslog:` is present, the test runner automatically:
1. Starts a test-syslog UDP server on a dynamic port
2. Sets `ze.log.destination=127.0.0.1:<port>` and `ze.log.source-address=auto`
3. Validates patterns against captured syslog messages after test

#### Syslog Testing Architecture

```
┌──────────────────────────────────────────────────────────────────┐
│                      TEST RUNNER (runner.go)                      │
│                                                                   │
│  1. Parse .ci file                                                │
│     └── Found: expect:syslog:subsystem=server                     │
│                                                                   │
│  2. Start testsyslog server (UDP, dynamic port)                   │
│     └── syslog.New(0).Start(ctx) → port 54321                 │
│                                                                   │
│  3. Auto-inject env vars for ze-bgp:                               │
│     └── ze.log.destination=127.0.0.1:54321                         │
│     └── ze.log.source-address=auto                                 │
│     └── ze.log.server=debug  (from option:env:)                    │
│                                                                   │
│  4. Start ze bgp with config                                       │
└──────────────────────────────────────────────────────────────────┘
                                │
                                ▼
┌──────────────────────────────────────────────────────────────────┐
│                           ZEBGP                                   │
│                                                                   │
│  slogutil.Logger("server") reads env vars:                        │
│    - ze.bgp.log.server=debug → enabled at DEBUG                    │
│    - ze.bgp.log.backend=syslog → use syslog handler                │
│    - ze.bgp.log.destination=127.0.0.1:54321 → UDP target           │
│                                                                   │
│  logger.Debug("msg", "subsystem", "server", ...)                  │
│         │                                                         │
│         ▼                                                         │
│  slog.TextHandler → syslog.Writer → UDP packet                    │
└──────────────────────────────────────────────────────────────────┘
                                │
                      UDP: "<14>... subsystem=server ..."
                                │
                                ▼
┌──────────────────────────────────────────────────────────────────┐
│                      TESTSYSLOG SERVER                            │
│                                                                   │
│  Receives: "<14>Jan 19 ... ze-bgp: level=DEBUG subsystem=server"   │
│  Stores in: srv.messages[]                                        │
└──────────────────────────────────────────────────────────────────┘
                                │
                                ▼
┌──────────────────────────────────────────────────────────────────┐
│                   VALIDATION (after test)                         │
│                                                                   │
│  validateLogging() checks each expect:syslog: pattern:            │
│    if !syslogSrv.Match("subsystem=server"):                       │
│        return error("pattern not found")                          │
│                                                                   │
│  Match() does regex search across all captured messages           │
└──────────────────────────────────────────────────────────────────┘
```

**Key components:**

| Component | Location | Purpose |
|-----------|----------|---------|
| `syslog.Server` | `internal/test/syslog/` | UDP server capturing syslog messages |
| `option:env:` | `.ci` file | Sets env vars (e.g., `ze.bgp.log.server=debug`) |
| `expect:syslog:` | `.ci` file | Regex pattern to match in captured messages |
| Auto-injection | `runner_exec.go` | Adds `backend=syslog`, `destination=host:port`, and `source-address=auto` |
| `validateLogging()` | `runner.go` | Checks patterns after test completes |

<!-- source: internal/test/syslog/testsyslog.go -- syslog UDP server -->
<!-- source: internal/test/runner/runner.go -- auto-injection and validateLogging -->

**Message format:** Syslog messages use Go's `slog.TextHandler` format with syslog framing:
```
<priority>timestamp hostname ze-bgp: level=DEBUG subsystem=server msg="..." key=value
```

Patterns should match the key=value pairs (e.g., `subsystem=server`, `level=DEBUG`).

### Raw Message Format

```
MARKER:LENGTH:TYPE:PAYLOAD
```

- MARKER: 16 bytes (all FF)
- LENGTH: 2 bytes (total message length)
- TYPE: 1 byte (1=OPEN, 2=UPDATE, 3=NOTIFICATION, 4=KEEPALIVE)
- PAYLOAD: Variable

### JSON Validation Format

The `N:json:` lines use ZeBGP plugin format (not ExaBGP envelope format):

**Unicast:**
```json
{"meta":{"version":"1.0.0","format":"ze-bgp"},"message":{"type":"update"},"origin":"igp","ipv4/unicast":[{"next-hop":"10.0.1.254","action":"add","nlri":["10.0.0.0/24"]}]}
```

**FlowSpec:**
```json
{"meta":{"version":"1.0.0","format":"ze-bgp"},"message":{"type":"update"},"origin":"igp","ipv4/flowspec":[{"action":"add","nlri":{"next-hop":"1.2.3.4","destination-ipv4":["192.168.0.1/32"],"string":"flow destination-ipv4 192.168.0.1/32"}}]}
```

**Supported families:** `ipv4/unicast`, `ipv6/unicast`, `ipv4/flowspec`, `ipv6/flowspec`

**Key differences from ExaBGP envelope:**
- Flat structure (no `neighbor.message.update` nesting)
- `meta.format` = "ze-bgp" (not `exabgp` version)
- Family arrays at top level with `action` field
- FlowSpec: `nlri` is object with components; unicast: `nlri` is string array

**Context fields ignored:** `peer`, `direction` (test-environment dependent)

---

## Test Execution Flow

### Encode Tests

```
1. Runner builds ze + ze-peer to temp dir
2. Starts ze-peer on unique port with .ci expectations
3. Starts ze bgp with config
4. ze bgp connects, sends OPEN, receives OPEN
5. ze bgp sends UPDATE messages (from static routes)
6. ze-peer validates messages against expectations
7. ze-peer prints "successful" or error
```

---

## Display Output

### Progress and per-test lines

During execution, TTY status updates include overall progress, longest-running
test timer, pass/running/fail/timeout counts, and pending ids. Non-TTY logs emit
periodic progress lines while tests are running.

```
progress 12/42 [5/20s] passed 12 running 4 [12, 13, 14, 15] pending 26
5.0s      12/42   4/8  running  12(5.0s), 13(5.0s), 14(5.0s), 15(5.0s)
```

Every completed test emits one line:

```
812ms    13/42  PASS  12  route-refresh-basic
```

| Field | Meaning |
|-------|---------|
| `progress N/TOTAL` | Completed tests, including skipped tests, out of selected tests |
| `[N/Ms]` | Longest running test: N seconds elapsed, M timeout |
| `running N [IDs]` | N tests currently executing, ids shown when at most five are running |
| `13/42` | One-based run number out of selected total for a completion line |
| `PASS  12  route-refresh-basic` | Result, decimal id, and test name |
<!-- source: internal/test/runner/display.go -- Status, TestFinished -->

### Section Header

Each test suite is framed by a section header, including top-level suites such
as `ui`, `managed`, `l2tp`, `firewall`, `policy`, `web`, and `install`:
```
═══════════════════════ encode ════════════════════════════════════════════════
```
<!-- source: internal/test/cli/cmd_bgp.go -- BGP suite headers -->
<!-- source: internal/test/cli/ci_runner.go -- top-level .ci suite headers -->

### Summary

On success:
```
pass  42/42  100.0%  3.2s
```

On failure:
```
fail  40/42  95.2%  3.2s  failed 2 [4, 9]  timeout 1 [12]
```

When zero tests executed (empty selection or every selected test skipped):
```
examined nothing: 5 selected, 5 skipped  (needs-linux=5)
```

An examined-nothing run exits `3` on `.ci` runners (`-h`/`help`/`--list` stay
`0`). Gating functional suites report `<n> executed, <m> skipped` and fail when
zero tests executed unless their `Suite` row declares native non-`.ci`
reporting or the host skip condition (`contributing/testing.md`, "A gate reports
the population it judged").
<!-- source: internal/test/runner/display.go -- Summary, ExaminedNothing -->
<!-- source: internal/le/test/functional/run.go -- judgeSuiteOutcome -->

| Field | Format | Meaning |
|-------|--------|---------|
| Verdict | `pass` or `fail` | Green if all passed, red otherwise |
| Ratio | `N/M` | Passed / total completed tests |
| Rate | `N.N%` | Pass percentage |
| Time | `N.Ns` or `Nms` | Wall-clock elapsed |
| Failed | `failed N [ids]` | Only shown when greater than zero |
| Timeout | `timeout N [ids]` | Only shown when greater than zero |
<!-- source: internal/test/runner/display.go -- Summary -->

### Verify Failure Groups

In `ZE_VERIFY_MODE=1`, failed `.ci` suites emit native failure groups before
the full `TEST FAILURE` blocks. A group records the suite label, group id,
failure kind, related ids, compact summary, exact rerun command, detail log,
and parallelization hint. The top-level verify runner copies only bounded group
metadata into `tmp/ze-verify-failures.log`; the full evidence remains in the
stage log.
<!-- source: internal/test/runner/failure_group.go -- native functional groups -->
<!-- source: internal/test/runner/report.go -- detailed failure reports -->
<!-- source: internal/test/runner/display.go -- summary and debug hints -->

Verify mode has one Boolean meaning: the registered `ze.verify.mode`
setting, read through `env.IsEnabled` by `runner.VerifyModeEnabled`.
`ZE_VERIFY_MODE=1` enables it; unset, empty and unrecognized values disable it.
The reader also accepts `true`, `yes`, `on`, `enable` and `enabled`,
case-insensitively. This mode changes verification reporting and the
mode-dependent failure policy; it is not a test selector.
<!-- source: internal/test/runner/parallel.go -- verifyModeEnabled, VerifyModeEnabled -->
<!-- source: internal/core/env/env.go -- IsEnabled -->

### Stress Test Mode

Use `--count N` (`-c N`) to run tests multiple times for benchmarking or detecting flaky tests:

```bash
# Run test C 10 times with timing
le test bgp plugin -c 10 C

# Run all encoding tests 5 times
le test bgp encode -c 5 -a
```

**Per-iteration timing** is shown during execution:
```
==> Iteration 1/10
==> Iteration 1: 5.2s

==> Iteration 2/10
==> Iteration 2: 4.8s
```

**Summary** shows per-test stats and overall timing:
```
STRESS TEST SUMMARY
═══════════════════════════════════════════════════════════════════════════════
Iterations: 10

ID       Pass   Fail    T/O        Min        Avg        Max    Rate
---------------------------------------------------------------------------
0          10      0      0      108ms      332ms      764ms  100.0%
1           8      2      0      115ms      400ms      900ms   80.0%
═══════════════════════════════════════════════════════════════════════════════
Iteration timing: min=4.8s avg=5.1s max=5.7s total=51.2s
Total: 20 iterations, 18 passed, 2 failed, 0 timed out (90.0% pass rate)
```

**Key metrics:**
- Per-test min/avg/max duration
- Per-test pass rate (color-coded: green=100%, yellow≥50%, red<50%)
- Iteration timing: min/avg/max/total wall-clock time

---

## Debugging Tests

### Run a single test

Native suite actions isolate their binaries. For one selection, queue the
runner through `./le job run`; set `ZE_BIN` only when testing an explicitly
pinned `ze`. The harness is always the `le` you run.

`ZE_BIN` alone names WHERE the runner puts `ze`, not a binary it keeps: without
`LE_TEST_NO_BUILD=1` the runner still compiles the working tree into that path
(`Runner.Build`), overwriting the binary you pinned. A discrimination run
against an overlay or mutant build therefore sets both, or it silently measures
the unmodified tree:
`ZE_BIN=$PWD/bin/ze-mutant LE_TEST_NO_BUILD=1 ./le test bgp reload --pattern <test>`.
<!-- source: internal/test/runner/runner.go -- Build, verifyPrebuilt -->

BGP suites use the `le test bgp <suite>` command shape:

```bash
le test bgp encode --timeout 60s --verbose 4
le test bgp plugin --server 4
le test bgp plugin --client 4
```

Top-level `.ci` suites use `le test <suite>` without the `bgp` prefix:

```bash
le test ui 4
le test managed 4
le test firewall 4
```

Resume from the last printed id after a timeout or interrupted run:

```bash
le test bgp plugin --start 42
le test ui --start 42
le test editor --start 42
```
<!-- source: internal/test/runner/selection.go -- Selection.Start -->

The compact verify index emits the smallest useful rerun command for each
failure group. Use that command before widening scope.

### Decode message bytes

```bash
# Decode UPDATE payload
ze bgp decode update 0000001540010100400200400304650165014005040000006400

# Decode full message
ze bgp decode raw FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF002D02...
```

---

## Adding New Tests

### Adding a local-data command

A command registered with `command.MustRegisterLocalData` owes runtime
evidence, and `TestEveryLocalDataRegistrationHasAFunctionalCase`
(`internal/component/command/registry`) enforces it: the test derives every
production registration from the Go AST and fails when one has no row. Four
places move together, and three of them carry a count.

| Place | What to add |
|-------|-------------|
| `internal/test/localdatacoverage.Evidence()` | One `{Command, Evidence}` row. The command MUST carry a real pipe, and `Evidence` MUST be the exact registered path |
| The walk in `internal/test/localdatacoverage/` | An assertion over what the command answered. A row with no assertion proves the command ran, not that it answered anything |
| `localdatacoverage.CompletionMarker` and the two totals in `TestLocalDataCoverageEvidenceIsNonVacuousAndComplete` | The new counts |
| `test/ui/pipe-local-command.ci` | The new `COVERED: <evidence> [done]` line, in sorted order, before the completion marker |

Change that scenario through `test/draft/ui/pipe-local-command.ci` first, following
the draft, cost-report and proof under load described above. Its question is delivery
from the actual `ze cli -c` process through a real pipe. The standalone walk
checks returned configuration trees, detached-source preservation, diagnostic
labels, useful documents, literal codec bytes and refusals. It does not contact
a daemon; daemon transport and authorization need their own reached scenarios.
The AST census remains authoritative when the count changes: a new registration
cannot borrow a child path's marker or disappear behind a revised total.

The command owes no `wire-methods.snapshot` row, because it registers no RPC.
<!-- source: internal/test/localdatacoverage/localdatacoverage.go -- Evidence, CompletionMarker -->
<!-- source: internal/test/localdatacoverage/standalone_commands.go -- runStandaloneCommands -->
<!-- source: internal/component/command/registry/local_data_functional_coverage_test.go -- TestEveryLocalDataRegistrationHasAFunctionalCase -->

### Display pipe narrowing (`test/ui/limit-*.ci`)

Seven UI functional tests cover operational display narrowing through `| limit <key> <value>` and `| extensive` end to end through the live daemon:

| Scenario | What it proves |
|----------|----------------|
| `test/ui/limit-bare-peer-answers-all.ci` | Bare `show bgp peer` returns peer rows for every configured peer and keeps lazy branches summarized |
| `test/ui/limit-narrows-to-one-peer.ci` | `show bgp peer` narrows the raw response by `name`, remote `ip`, or remote `asn` (including name and IP shorthand) before serialization, keeps AS-shaped names literal under `name`, and refuses a misplaced IP under `name`, a name under `ip`, `as<N>` under `asn`, and the retired `peer` key. |
| `test/ui/limit-peer-combinations.ci` | `show bgp peer` composes `name`, `ip`, `asn`, and `family` limits (AS-shaped literal names, dotted ASNs, canonical IPv6, IPv4 globs, comma lists, `!` exclusions, four-key intersections, `\| session-facts`, and `\| history`) over SSH and refuses invalid exclusions, host:port under `ip`, and unmatched ASNs. |
| `test/ui/limit-then-shape-chains.ci` | `show bgp peer \| limit name <name>` works with `\| capabilities`, `\| statistics` and `\| json`. Ze refuses a limit after the format. |
| `test/ui/limit-completes-after-pipe.ci` | Interactive Tab completion over SSH offers the peer views after `show bgp peer \|` and the registered keys after `\| limit `, including `name`, `ip`, `asn` and `family` on `show bgp peer` and `peer` on `show rib bgp`. |
| `test/ui/limit-class-k-and-rib.ci` | `show rib bgp \| limit peer <sel>` across the `bgp-rib` bus and Class K commands (`show bfd profile`, `show env get`, `show skill`, `show interface`) narrow by registered key and refuse unknown keys |
| `test/ui/limit-old-form-is-refused.ci` | Retired display spellings (`show bgp peer list`, `show bgp peer <sel> detail`, `show bgp peer <sel> history`, `show rib bgp \| peer <sel>`, `show policy chain peer <sel>`, `show interface name <n> detail`) fail without compatibility aliases |
<!-- source: internal/component/command/pipe_partition.go -- partitionPipeChain, validateKeyedDeclaredArgument -->
<!-- source: internal/component/command/completer.go -- completePipeForCommand, completePipeArg, completePipeKeys -->
<!-- source: internal/test/fixture/register_ui_limit_completes_after_pipe.go -- limitCompletesAfterPipe -->

### Option 1: Tmpfs (Recommended)

Single self-contained `.ci` file with embedded config:

```
# test/encode/mytest.ci
tmpfs=mytest.conf:terminator=EOF_CONF
peer loopback {
    remote {
        ip 127.0.0.1;
        as 1;
    }
    router-id 1.2.3.4;
    local-address 127.0.0.1;
    local-as 1;

    family {
        ipv4/unicast;
    }
    announce {
        ipv4 {
            unicast 10.0.0.0/24 next-hop 1.2.3.4;
        }
    }
}
EOF_CONF

option=file:path=mytest.conf
cmd=api:conn=1:seq=1:text=update text next-hop 1.2.3.4 nlri add 10.0.0.0/24
expect=bgp:conn=1:seq=1:hex=FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF002D020000001540010100...
```

### Option 2: Separate Files

```
# test/encode/mytest.conf
peer loopback {
    remote {
        ip 127.0.0.1;
        as 1;
    }
    router-id 1.2.3.4;
    local-address 127.0.0.1;
    local-as 1;

    family {
        ipv4/unicast;
    }
    announce {
        ipv4 {
            unicast 10.0.0.0/24 next-hop 1.2.3.4;
        }
    }
}
```

```
# test/encode/mytest.ci
option=file:path=mytest.conf
cmd=api:conn=1:seq=1:text=update text next-hop 1.2.3.4 nlri add 10.0.0.0/24
expect=bgp:conn=1:seq=1:hex=FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF002D020000001540010100...
```

### Generate expected bytes

Run with ExaBGP first to capture correct bytes, or use `ze bgp decode` to verify.

### Adding Negative Parsing Tests

To test that invalid configs are rejected with specific errors, create a `.ci` file:

```
# test/parse/my-error.ci
stdin=config:terminator=EOF_CONF
bgp {
    peer test-peer {
        remote {
            ip 10.0.0.1;
            as 65002;
        }
        router-id 1.2.3.4;
        local-as 65001;
        # ... invalid configuration ...
    }
}
EOF_CONF

cmd=foreground:seq=1:exec=ze config validate -:stdin=config
expect=exit:code=1
expect=stderr:contains=specific error message substring
```

**Regex match** (for variable parts like IPs, line numbers):
```
expect=stderr:pattern=peer \d+\.\d+\.\d+\.\d+: route-refresh requires
```

The test passes if:
- `ze bgp validate` exits with code 1
- Stderr contains the expected substring OR matches the regex pattern

### Tagging tests to an RFC requirement

A test that enforces an RFC MUST can bind itself to the requirement so the coverage
gate can see it. Add an `RFC requirement:` tag naming the requirement id and the
polarity it exercises. It works in both test styles:

```go
// RFC requirement: RFC7606-7.1-1 negative -- ORIGIN length 2 is treated as withdraw
func TestRFC7606MalformedOriginLength(t *testing.T) { ... }
```

```
# test/plugin/rfc7606-withdraw.ci  -- must be a '#' comment at the start of a line
# RFC requirement: RFC7606-7.1-1 negative
```

- `polarity` is mandatory and must be `positive` or `negative`; a gated MUST needs
  both. Text after `--` is an optional note.
- In `.ci` files the tag is only recognised as a line-start `#` comment; `#` inside a
  `terminator=` block is file content, not a tag, and is skipped.
- On a table-driven test, put the tag on the line of the enforcing case, not only on
  the function, so deleting that case re-opens the coverage.
- Once tagged, a test's behaviour must not be edited without a `ze-test-judge` approval. The
  native weakening check blocks it. Fix the code, not the test.
  <!-- source: internal/le/hookruntime/writeedit.go -- writeWeakening -->

`./le rfc check` verifies every enrolled MUST has its pair of tags, or a reasoned
annotation. It judges the summaries, the tags and the audits directly, and reads
no generated output at all: `standards/rfc/requirements/<stem>.md`, the requirement → test
map for one RFC, and `ai/RFC-REQUIREMENTS.md`, the index over them, are derived
and untracked, so there is no committed copy for a freshness check to compare
against.
See `docs/contributing/rfc-implementation-guide.md` §9.7 and `ai/skills/ze-rfc.md`.

---

## Architecture

### Package: `internal/test/runner/`

| File | Purpose |
|------|---------|
| `color.go` | TTY-aware ANSI colors |
| `decode.go` | BGP message decoding for failure reports |
| `display.go` | Live progress display |
| `json.go` | JSON validation: transform envelope → plugin format |
| `limits.go` | ulimit check and auto-raise |
| `ports.go` | Dynamic port range allocation |
| `record.go` | Test record with state machine, Tmpfs file storage |
| `report.go` | AI-friendly failure reports |
| `runner.go` | Test execution engine, Tmpfs runtime support |
| `stress.go` | Iteration stats and timing for -c/--count |
| `timing.go` | Per-test timing baseline with auto-timeout |
| `timing_test.go` | Timing baseline tests |
| `parallel.go` | Parallel test execution |
| `tmpfs_test.go` | Tmpfs parsing integration tests |

<!-- source: internal/test/runner/color.go -- ANSI colors -->
<!-- source: internal/test/runner/decode.go -- BGP message decoding -->
<!-- source: internal/test/runner/display.go -- live progress display -->
<!-- source: internal/test/runner/json.go -- JSON validation -->
<!-- source: internal/test/runner/limits.go -- ulimit check -->
<!-- source: internal/test/runner/ports.go -- port allocation -->
<!-- source: internal/test/runner/record.go -- test record state machine -->
<!-- source: internal/test/runner/report.go -- failure reports -->
<!-- source: internal/test/runner/runner.go -- test execution engine -->
<!-- source: internal/test/runner/stress.go -- stress iteration stats -->
<!-- source: internal/test/runner/timing.go -- per-test timing baseline -->
<!-- source: internal/test/runner/parallel.go -- parallel test execution -->

### Package: `internal/test/tmpfs/`

| File | Purpose |
|------|---------|
| `tmpfs.go` | Tmpfs parser and writer. `WriteTo` is the one writer, so every suite honors `mode=` |
| `limits.go` | Configurable limits from environment |
| `security.go` | Path validation (traversal, escape) |

### Entry Point: `internal/test/cli/*.go`

<!-- source: internal/le/test/harnesstool/harnesstool.go -- Answer, the le command each handler becomes -->
<!-- source: internal/test/cli/cmd_bgp.go -- bgp test subcommand -->
<!-- source: internal/test/cli/cmd_syslog.go -- syslog server subcommand -->
<!-- source: internal/test/mock/rpki/rpki.go -- RPKI mock RTR subcommand -->

Subcommand-based CLI with `bgp` for BGP test execution, `syslog` for syslog server, and `rpki` for deterministic RPKI mock RTR server.

### le mock rpki

Deterministic RTR (RFC 8210) cache server for RPKI functional tests. Auto-generates VRPs for all /8 prefixes based on the first octet modulo 3:

| First octet % 3 | VRP | Result (AS 65001) |
|-----------------|-----|-------------------|
| 0 | ASN=65001, maxLen=/32 | Valid |
| 1 | ASN=65099, maxLen=/32 | Invalid |
| 2 | No VRP | NotFound |

Usage: `le mock rpki --port 3323 [--valid-asn 65001] [--invalid-asn 65099]`

### le mock irr

Deterministic IRR whois server for firewall and BGP IRR functional tests. It
answers RPSL `!i` (AS-SET expansion) and `!a4`/`!a6` (prefix lookup) queries for
three known AS-SETs and one AS number, and answers `D` (key not found) for
everything else. No prefix is in two of them, so a route says which one judged
it. The names are
matched in upper case.

| Query | Reply |
|-------|-------|
| `!iAS-TEST` | members AS65001, AS65002, AS65003 |
| `!a4AS-TEST` | 10.0.0.0/24, 10.0.1.0/24, 172.16.0.0/16 |
| `!a6AS-TEST` | 2001:db8::/32 |
| `!iAS-V4ONLY` | member AS65004 |
| `!a4AS-V4ONLY` | 192.0.2.0/24 |
| `!iAS64500:AS-CUSTOMERS` | member AS65001 |
| `!a4AS64500:AS-CUSTOMERS` | 198.51.100.0/24 |
| `!a4AS65004` | 203.0.113.0/24, the prefixes registered to an AS that has no AS-SET |
| anything else | `D` |

`--empty-after-first` answers each query once with its data and then with `D`
forever after. It models an IRR server that has a bad minute after a good
refresh, which is the case ze must not let empty a live filter.

`--empty-first N` answers the first N queries with `D` and every later one
normally. A refresh of one AS-SET sends two queries, one for each address
family. It models a server that loses an AS-SET Ze already stored and then holds
it again: over a store seeded with an old copy, the daemon's first due refresh
is empty and the next one is good.

`--fail-first N` answers the first N queries with `F` (query failed) and every
later one normally. It models an IRR server that is down when ze starts and
then recovers. `test/plugin/filter-irr-readmit.ci` uses it: its peer waits until
`update irr all` stores the list the first query failed to give.

`--delay-first D` holds the answer to the first query for D, then answers it
normally. It models a slow IRR server, which is how
`test/plugin/filter-wire-irr-unresolved.ci` gets an UPDATE judged while the
fetch of its missing list is in flight.

`--query-log FILE` appends every query the mock receives to FILE, one line
each, before it answers. A relative FILE lands in the test's work directory,
where an observer counts the lines: it is how `test/plugin/irr-restart-keeps-bgp-list.ci`
proves a restart sent no whois query (`internal/test/fixture/irr_owner_fixture.go`).

`--bind ADDRESS` sets the listen address, `127.0.0.1` by default. An interop
container passes `0.0.0.0`, because Ze runs in another one.

Usage: `le mock irr --port 4343 [--bind 127.0.0.1] [--empty-after-first] [--empty-first N] [--fail-first N] [--delay-first D] [--query-log FILE]`

<!-- source: internal/test/mock/irr/irr.go -- IRR mock whois subcommand -->

### le mock dns

Deterministic DNS server for any functional test that resolves a name. It
answers A and AAAA on 127.0.0.1 over UDP, from a fixed zone.

| Name | Rcode | A | AAAA | TTL |
|------|-------|---|------|-----|
| `web.example.test` | NOERROR | 203.0.113.10 | 2001:db8::10 | 0 |
| `v4only.example.test` | NOERROR | 198.51.100.10 | none | 0 |
| `cached.example.test` | NOERROR | 203.0.113.20 | none | 300 |
| `broken.example.test` | SERVFAIL | none | none | - |
| `refused.example.test` | REFUSED | none | none | - |
| any other name | NXDOMAIN | none | none | - |

A name the zone carries, queried for a record type it does not hold, answers
NOERROR with an empty answer section (RFC 2308 Section 2.2). `v4only.example.test`
is that case for AAAA, and it is the answer a caller must not read as NXDOMAIN:
`refreshDNSUnit` (`internal/plugins/addressgroup/owner.go`)
empties a name's contribution to a sourced `policy address-group` on NXDOMAIN
and keeps its last good answer on SERVFAIL and REFUSED. For URL-sourced
`policy address-group` tests, compiled fixtures drive an in-process HTTP/HTTPS
fixture server (serving `ETag` and `Last-Modified` validators through Go's
`http.ServeContent` and mutable list payloads) beside the DNS stub so
conditional `304 Not Modified`, `200 OK` refreshes, and restart recovery run
deterministically without external network access.
<!-- source: internal/plugins/addressgroup/owner.go -- refreshDNSUnit -->
<!-- source: internal/test/fixture/netfilter_fixture_address_group.go -- addressGroupDNSUpdate, addressGroupClear, addressGroupShow -->
<!-- source: internal/test/fixture/netfilter_fixture_address_group_restart.go -- addressGroupRestartKeepsAnswers -->

A TTL of 0 keeps the answer out of the daemon's resolver cache, so a second
lookup reaches the stub rather than the cache. That is what lets a test change an
answer and observe the change with no cache-clearing command.

The stub has two forms. `le mock dns --port <N>` is the process a `.ci` starts
with `cmd=background`, and `dns.Start` plus `Server.Set` is the in-process form a
compiled fixture uses when it must change an answer while the test runs.
`test/plugin/dns-stub-lookup.ci` drives the first and
`test/plugin/dns-stub-answer-change.ci` the second.

A daemon is pointed at the stub through `system name-server`, which is declared
`type zt:ip-address` and carries no port, so such a test runs the stub on port 53
and declares `option=needs-linux:caps=net-bind` plus
`option=exclusive:group=dns-stub-port-53`.

A test whose question is not the leaf itself needs no port 53. The
`ze.system.name-server` variable and the `--system-name-server` option both
take a port, so the stub listens on a leased port and the test runs on every
host: `option=env:var=ze.system.name-server:value=127.0.0.1:$PORT3 source-address auto`.
<!-- source: internal/component/config/config_path_override.go -- applyValidatedNodeOverride -->
<!-- source: internal/core/network/source/nameserver.go -- ParseNameServerSpecs -->

`le mock cymru` is a separate DNS server. It synthesizes a Team Cymru TXT record
from the queried ASN and shares no answer with this zone.

Four flags shape what a resolver under test meets, and each has an in-process
twin on `Server`:

| Flag | Method | Effect |
|------|--------|--------|
| `--log-queries` | `LogQueries(w)` | One stderr line per question received, `le mock dns: query <name> <type>`, the name lowercased and fully qualified. A dropped question is logged too, so a test tells "never sent" from "sent, unanswered" |
| `--delay <name>=<ms>` | `Delay(name, d)` | Every answer for the name waits that long, up to 60000 ms. Other names answer at once. Repeatable |
| `--drop <name>` | `Drop(name)` | Every query for the name is read and never answered, so the resolver times out. Repeatable |
| `--drop-first <name>=<count>` | `DropFirst(name, count)` | The first count queries for the name (1 to 1000) are read and never answered, and every one after them is answered, so a test sees the resolver time out and then recover. `--drop` wins for the same name. Repeatable |

`--address <ip>` is the address the stub listens on, 127.0.0.1 when absent.
Linux answers the whole of 127.0.0.0/8 on lo, so two stubs share one port on
127.0.0.2 and 127.0.0.3 and a resolver with two forward servers meets one of
each. The log line carries no address, so a test tells the two apart by giving
`--log-queries` to one of them (`test/plugin/dns-resolver-failover.ci`).

`le mock dns help` prints the usage and exits 0, the same as `--help`. Any
other word after the flags is refused with the flag list.

Usage: `le mock dns --port 53 [--address <ip>] [--log-queries] [--delay <name>=<ms>]... [--drop <name>]... [--drop-first <name>=<count>]...`

<!-- source: internal/test/mock/dns/dns.go -- le mock dns subcommand, parseDelay, parseDropFirst -->
<!-- source: internal/test/mock/dns/zone.go -- the zone table above -->
<!-- source: internal/test/mock/dns/server.go -- Start, Set, Close, LogQueries, Delay, Drop, DropFirst -->
<!-- test: internal/test/mock/dns/server_test.go TestMockDropFirst -->
<!-- test: internal/test/mock/dns/dns_test.go TestDropFirstAndAddressFlagRefusals, TestAddressReachesTheBind -->

### le dns query

DNS client for a functional test that judges a Ze DNS service by its reply
header, which the daemon's own stub resolver never prints. It sends one query
with the header bits and OPT its flags name, and prints the reply one field per
line:

| Line | Holds |
|------|-------|
| `rcode <RCODE>` | the reply's RCODE mnemonic (`NOERROR`, `SERVFAIL`, `REFUSED`, ...) |
| `flags <bits>` | the header bits set, in wire order, from `qr aa tc rd ra ad cd` |
| `size <n>` | the reply's size on the wire, in octets |
| `edns size <n> do <0 or 1>` | the reply's OPT, only when it carries one |
| `question`, `answer`, `authority`, `additional` | one record per line in presentation form, tabs turned to spaces |

No field line holds a colon, so a `.ci` needle can match it whole (the runner
splits a directive on `:`). A record line still holds one when it carries an
IPv6 address; match its name and its address in two needles.

| Flag | Meaning |
|------|---------|
| `--server <ip>[:port]` | destination, port 53 when absent; IPv6 with a port is `[ip]:port`. Required |
| `--name <name>`, `--type <mnemonic>` | the question; `--type` defaults to `A`. `--name` is required |
| `--source <ip>` | the address the query is sent from, for an `allow-from` test. Linux answers the whole of 127.0.0.0/8 on `lo`, so `127.0.0.2` is a second loopback client |
| `--tcp` | TCP instead of UDP |
| `--rd`, `--cd`, `--ad` | set RD, CD or AD in the query header |
| `--do` | set DO in the OPT; refused with `--no-edns` |
| `--edns <size>` | the UDP payload size the OPT offers, 512 to 65535, default 1232 |
| `--no-edns` | send no OPT |
| `--opcode <n>` | the OPCODE, 0 to 15, default 0 (QUERY) |
| `--wait <duration>` | keep retrying an unanswered query for this long |

Each attempt waits two seconds. `--wait` exists because a `cmd=background`
daemon does not hold back the next step: the first datagram can reach a port
the plugin has not bound yet, and `--wait 25s` retries every 100 ms, each time
with a new ID on a new socket, so a late reply to an earlier attempt is never
taken for the current one.

The command exits 0 on any reply, whatever its RCODE, so a test asserts the
RCODE on stdout. It exits 1 with `error: no reply from <server>: <reason>` on
stderr when no reply arrives within `--wait`, and with `error: <reason>` for a
command line it refuses. The LAN resolver's functional tests drive it against
`service dns-resolver`, with `le mock dns` as the upstream.

Usage: `le dns query --server 127.0.0.1:5353 --name web.example.test --rd --wait 25s`.
`le dns query help` (or `--help`) prints the flags.

<!-- source: internal/test/dnsquery/query.go -- parseArgs, exchange, writeReply -->
<!-- source: internal/le/dns/query/register.go -- le dns query registration -->

### Observing unconfigured outbound queries (`default-config-contacts-nobody`)

To prove that a router with a default configuration contacts no built-in
external service, a functional test runs the daemon in a Linux test network
namespace with a recording stub DNS server on loopback port 53 and pairs every
negative assertion with a positive control:

1. Declare `option=needs-linux:caps=net-bind` and
   `option=exclusive:group=dns-stub-port-53`, then start
   `le mock dns --port 53 --log-queries` in the background (`ready=le mock dns: listening on port`)
   and point the daemon at it with `system { name-server 127.0.0.1 { source-address auto; } dns { resolv-conf-path ""; } }`.
2. Start a sink BGP peer (`le test peer --mode sink --port $PORT`) and `ze`
   with only default services enabled (one BGP peer, open looking glass, and no
   `system irr`, `system peeringdb`, `system rir`, `system asn-lookup`,
   `environment ntp`, `ddos flowtriq`, or `container registry` entries).
3. Exercise every surface that could emit a hidden lookup: fetch `/lg/peers`
   (asserting HTTP 200 and the peer's AS number) and run `ze doctor`.
4. Send a positive-control query with
   `le dns query --server 127.0.0.1:53 --name v4only.example.test --type A --rd`
   and assert both `rcode NOERROR` and `le mock dns: query v4only.example.test. A`
   on stderr, so a dead or unreached recorder cannot make the negative checks pass.
5. Reject any query naming an unconfigured external service
   (`reject=stderr:contains=` for `pool.ntp.org`, `asn.cymru.com`,
   `whois.radb.net`, `peeringdb.com`, `flowtriq.com`, and `docker.io`).

Companion source-address and zero-contact tests use `--peer-log <file>` on
`le mock irr`, `le mock peeringdb`, `le mock httpd`, and the `container/registry`
fixture, `--zone` and `--log-queries` on `le mock cymru`, and the
`flowtriq/server` and `ntp/mock-server` fixtures to observe exact client source
IPs and confirm zero requests when a service is unconfigured or closed at start.

<!-- source: internal/test/mock/dns/dns.go -- le mock dns --log-queries -->
<!-- source: internal/test/mock/dns/server.go -- LogQueries -->
<!-- source: internal/test/mock/cymru/cymru.go -- --zone, --log-queries -->
<!-- source: internal/test/mock/irr/irr.go -- --peer-log -->
<!-- source: internal/test/mock/peeringdb/peeringdb.go -- --peer-log -->
<!-- source: internal/test/cli/cmd_static_http.go -- --peer-log -->
<!-- source: internal/test/fixture/register_container_registry.go -- peer-log -->
<!-- source: internal/test/fixture/register_flowtriq_server.go -- flowtriq/server -->
<!-- source: internal/test/fixture/register_ntp_mock.go -- ntp/mock-server -->

### Proving zero `/etc/resolv.conf` queries (`resolv_decoy.go`)

Tests that prove Ze never reads or queries `/etc/resolv.conf` use the decoy DNS
fixture in `internal/test/fixture/resolv_decoy.go`:

1. `EnterResolvDecoyUserns` enters an isolated Linux user, network, and mount
   namespace so bind-mounting `/etc/resolv.conf` never touches the host.
2. `StartResolvDecoy` starts a local UDP DNS server (default `127.0.0.53:53`,
   answering A queries with `198.51.100.250` and AAAA queries with
   `2001:db8::250`) and immediately executes the mandatory Risk R-4 startup
   self-check: it queries `selfcheck.decoy.invalid.` and verifies both the
   expected decoy answer and that the recorder observed the query before
   resetting the query slice. A dead or unreached recorder fails startup rather
   than passing negative assertions silently.
3. With `MountResolvConf: true`, `StartResolvDecoy` writes a private
   `resolv.conf` naming the decoy (plus any optional `ResolvConfExtra` marker
   for support-archive leakage checks) and bind-mounts it over
   `/etc/resolv.conf` inside the mount namespace.
4. `RunWithResolvDecoy` runs `ze` under the decoy, and `AssertDecoySilent`
   fails the test (wrapping `ErrResolvDecoyReceivedQueries`) if any DNS query
   reached the decoy while Ze ran.

<!-- source: internal/test/fixture/resolv_decoy.go -- StartResolvDecoy, RunWithResolvDecoy, ResolvDecoy.AssertDecoySilent, ResolvDecoy.selfCheck -->
<!-- source: internal/test/fixture/resolv_decoy_linux.go -- EnterResolvDecoyUserns, mountResolvConf -->

### Security

- Path traversal protection on `option:file:` fixture paths
- Process isolation via `Setpgid`
- Context timeouts on all execution
- Dynamic port allocation prevents conflicts

### ExaBGP Compatibility Test Ports

ExaBGP compatibility tests (`./le test functional exabgp`) use OS-assigned
dynamic ports. The compiled `le test interop-bgp exabgp-server` personality
binds port 0 and prints `PORT <N>`. The Go runner passes that port to the
migrated Ze client. Use `--server ID --port N` and `--client ID --port N` for
split-terminal debugging.
<!-- source: internal/le/interoplab/bgp/exabgp_server.go -- wire server and PORT readiness -->
<!-- source: internal/test/cli/cmd_exabgp.go -- waitExaBGPPort and split debug modes -->

Both ordinary runs and `--server` debugging launch the compiled wire helper
through the current runner's exact executable path, never a `le` found on PATH.
When that executable has another basename, the child argv includes the explicit
`le` root that its dispatcher needs. Arguments remain separate, including a
`--save` directory containing spaces, and the requested build identity stays in
the server's environment. The `conf-watchdog` compatibility case drives its
migrated process script and checks the resulting announcements and withdrawals
on the real BGP session; helper startup alone does not satisfy that case.
<!-- source: internal/test/cli/cmd_exabgp.go -- exaBGPServerArgs, startExaBGPServer, runExaBGPServerForeground -->

The RFC2545 pair `conf-llnh-update` / `conf-llnh-lla-only` needs explicit
loopback provisioning: `fd00::2/128`, `fd00::3/127`, and `fe80::1` (any
prefix length; macOS carries it as `/64` from boot) on the same interface.
`./le setup install` and the verify workflow provision it; `./le setup check`
checks ownership, the exact unique-local prefixes, and bindability. See
[developer setup](guide/developer-setup.md#linux) for the privileged commands.
The connected `fd00::2/127` contains the speaker/next-hop owner `fd00::2`
and peer `fd00::3`; the owned `fe80::1` is the second address in the positive's
exact 32-byte next-hop field. Separate host routes for `fd00::2` and `::1`
do not meet that condition. The negative uses identical session addresses,
link-local configuration and capability 77, changing only the global next hop
to off-link `2001:db8::ffff`, and asserts exactly 16 bytes. Neither fixture
proves neighbor discovery, liveness, or forwarding.

The native `le test exabgp` compatibility runner has its own discovery/parser:
it does **not** support `--draft` or provision `option=netns-link`. Do not use
those ordinary `.ci` runner features here. For a comment-only `.ci` correction,
stage it under `test/draft/exabgp-compat/encoding/`, exercise the unchanged live
wire assertions against the corrected config and explicitly provisioned
environment, then promote the comments after proof. The mock listener's
existing wildcard bind and OS-assigned port are unchanged.

`conf-vpn` explicitly enables `ipv4 mpls-vpn` before checking its expected
VPN UPDATE frames. This does not test ExaBGP's implicit family default:
migration must also turn an omitted or empty family block into the families
registered in the running binary, while preserving an explicit restricted set.
<!-- source: internal/exabgp/migration/migrate_family.go -- convertFamilyToList -->
<!-- source: internal/exabgp/migration/migrate_family_registry_test.go -- TestMigrateImplicitFamilies -->

### How an ExaBGP Compatibility Case Passes

The mock BGP server judges a case, and it reads the `.ci` the way upstream's
own mock (`test/exabgp-compat/bin/bgp`, `Checker.group_messages`) reads it.
The mock prints `successful` after the last step of the last session. The runner
requires that exact final line and a successful mock exit. In release proof
each group must match its recorded frames. In Ze mode a case may declare exact
differences from the release. The mock must account for every declared
difference and every ordinary frame before the runner reports SKIP.

| Line | Meaning |
|------|---------|
| `<n>:raw:<hex>` | A frame ze owes, as hex, with or without colons between the header fields |
| `<L><n>:raw:<hex>` | The same, on session `L` (`A` is the first, `B` the next one ze opens) |
| `<n>:json:<doc>` | The ExaBGP document the raw UPDATE above it owes; its number is not read |
| `<n>:signal:<NAME>` | The runner signals ze (a reload) once every earlier group has matched |
| `<n>:notification:<text>` | The mock closes the session with a Cease NOTIFICATION carrying `<text>` as an RFC 9003 Shutdown Communication |
| `<n>:announce:<prefix>`, `<n>:withdraw:<prefix>` | `old-4.2` only: an IPv4 route ze owes in the NLRI or the withdrawn routes of an UPDATE, matched on the decoded route as the 4.2 mock (`BGPHandler.routes`) matches it. An End-of-RIB and an UPDATE with no IPv4 route field are skipped, a route the group does not name fails the case, and the routes of one UPDATE left over when a group completes go to the next group. A case is written in routes or in raw frames, never both |
| `<n>:cmd:`, `<n>:jsv4:`, `<n>:jsv6:` | Documentation: the API line a frame was generated from, and documents for other ExaBGP versions |

A bare number `<n>` is a sequence number of session A, never a session: `1:`
then `2:` are two groups on one wire. Steps with the same sequence form one
group. Groups run in numeric order. Within a group, frames may arrive in any
order unless a historical Ze fixture requests the ordered prefix described below.
A frame that arrives before its group is a failure. A signal or notification is
alone in its group. The mock accepts as many sessions as the script names, and
the sessions run from `A` with none missing. ze binds each letter to its own
connection and refuses an action inside a frame group, where upstream is
looser: its checker keeps one list of groups across every session, so a letter
only orders the groups, and it performs an action whenever the action reaches
the head of its group. A group whose frames never arrive fails with its
sequence and the first frame it still owed, once ze has sent nothing for the
case's `option=timeout:` seconds or the session's 60 seconds have passed.

When a matched frame is a ROUTE-REFRESH, the mock sends back every UPDATE ze
sent on that session, End-of-RIB markers excepted, then a KEEPALIVE, as
upstream's mock does; `api-rr` reads them back. The replay is per session,
where upstream's list spans every session of the run.

| Option | Read by | Meaning |
|--------|---------|---------|
| `file:`, `tcp_connections:`, `serial` | the runner | The configs ze runs, how many sessions ze opens, and that the case runs alone |
| `allowed:<reason>` | the runner | Why Ze differs from the release. Pair it with exact wire declarations or an expected migration diagnostic |
| `env:<key>=<value>` | the runner | Set a fixture-local variable for config migration and daemon startup, including reload configs |
| `allowed-wire-window:ordered-prefix interleave <ordinals>` | the mock and runner | Check the ordered historical Ze prefix through its final repeated UPDATE. Each comma-separated ordinal names a non-terminal positive required exactly once by that UPDATE |
| `allowed-error:<text>` | the runner | Diagnostic text from a refused migration |
| `allowed-wire:<declaration>` | the mock and runner | Exact difference in a Ze wire comparison. The runner requires a reason and the mock checks every declaration and ordinary step |
| `asn:<n>` | the mock | The AS the mock opens with, instead of the config's `peer-as` |
| `update:send-default-route` | the mock | The mock announces 0.0.0.0/32 once the session is up |
| `open:send-unknown-capability` | the mock | The mock's OPEN carries capability 66, which ze does not implement |
| `open:inspect-open-message` | the mock | Each session's first step is ze's OPEN, compared byte for byte; an OPEN step is refused without it |
| `open:send-unknown-message` | the mock | `old-5.0`: a header-only message of type 255 follows the mock's OPEN and KEEPALIVE, as the 5.0 mock sends it. That KEEPALIVE makes ze Established, so its End-of-RIB can reach the wire before its answer to the type 255 message: the mock passes over an End-of-RIB the group does not name, and still holds the case to the answer |
| `notification:send-notification` | the mock | `old-4.2`: the mock answers every message after the OPEN exchange with a Cease, subcode 0, carrying "closing session because we can", and the case passes when ze closes the session, whatever the script still names, as the 4.2 mock does. ze keeping the session until the message timeout fails it |
| `bind:ipv6` | the mock | The mock listens on IPv6 alone, on every IPv6 address where upstream binds `::1`, because `conf-llnh-update` and `conf-llnh-lla-only` connect to `fd00::3`; without it, on every address, where upstream listens on 127.0.0.1 |
| `timeout:<seconds>` | the mock | How long ze may send nothing, at most the session's 60 seconds |
| `frames:none` | the mock | The case asserts no frame from ze (below) |

Any other `option=` directive is refused by both the runner at discovery
(`parseExaBGPCI`) and the mock BGP server (`readExaBGPOption`), naming the
file, line, option, and fix, because an option nobody reads makes the case run
as if it were absent.

The mock refuses a case before it listens when the script could pass without
asserting anything: no step at all, no `raw:` frame, a session letter skipped,
or a line of an unknown kind or shape. A case that genuinely asserts no frame
states `option=frames:none`, with a comment saying why; `api-notification` is
the one that does, because the route its script announces may or may not cross
before the mock's NOTIFICATION. The runner then reports that the mock exited
before listening and prints the mock's stderr, which says why: it names the
line when one line is the cause, and the session or option when the whole
script is.

Until 2026-10-17 the mock skipped a `raw:` line written without colons, read a
bare number as a session it never served, and passed a script with no frame on
the OPEN exchange alone, so a case could go green with ze sending nothing it
expected.
<!-- source: internal/test/cli/cmd_exabgp.go -- parseExaBGPCI, isKnownExaBGPMockOption -->
<!-- test: internal/test/cli/cmd_exabgp_test.go -- TestParseExaBGPCIRefusesUnknownOption -->
<!-- source: internal/le/interoplab/bgp/exabgp_case.go -- readExaBGPCase, readExaBGPOption, readExaBGPStep, orderExaBGPCase, exabgpCasePosition, exabgpEndOfRIB -->
<!-- source: internal/le/interoplab/bgp/exabgp_server.go -- runExaBGPServer, serveExaBGPConnection, matchExaBGPFrames, exabgpReplay, addExaBGPUnknownCapability -->
<!-- source: internal/le/interoplab/bgp/exabgp_old.go -- matchExaBGPRoutes, exabgpLegacyRoutes, notifyExaBGPUntilClosed -->
<!-- test: internal/le/interoplab/bgp/exabgp_case_old_test.go TestExaBGPCaseMatchesDecodedRoutes, TestExaBGPCaseRefusesAnUnexpectedRoute, TestExaBGPCaseNotifiesUntilTheSpeakerCloses, TestExaBGPCaseNotificationNeedsTheClose, TestExaBGPCaseSendsTheUnknownMessage -->
<!-- test: internal/le/interoplab/bgp/exabgp_case_test.go TestExaBGPCaseRefusesAScriptThatAssertsNothing, TestExaBGPCaseRefusesAFrameAGroupEarly, TestExaBGPCaseSendsTheUnknownCapability, TestExaBGPCaseNamesTheStalledFrame -->

### ExaBGP Verify Output

The compatibility runner is integrated into `le test`, so it uses the same
`--list`, `--all`, `--start`, `--pattern`, per-test result lines, progress, and
summary format as the other functional suites. The public action is:

```bash
./le test functional exabgp
```
<!-- source: internal/test/cli/cmd_exabgp.go -- native selection and progress output -->

The stage runs the `encoding` and `api` populations, and only those, under two
ExaBGP pins, `5.0.15` (the last 5.0 release) and `main` (a recorded commit of
ExaBGP main, the unreleased 6.0),
each through `uv run --no-project --python 3.12 --with paramiko --with <pin>`,
so `uv` must be on PATH. `./le setup install` does not install it; the CI runner
installs it in `.github/workflows/verify.yml`. Without it the stage exits 127,
and the report names the child that could not start.

| Child | Runs |
|-------|------|
| `version-<pin>` | prints the ExaBGP version the pin resolved; the report names it on a line `pin <pin> ran ExaBGP <version>`. A probe that prints nothing fails the stage, and its error names the probe and the command to run by hand |
| `exabgp-<pin>-encoding`, `exabgp-<pin>-api` | `le test exabgp <suite> --all` under that pin |

The `exabgp` distribution is the predecessor's own Python code, and one case
runs it: `api-healthcheck-module` imports `exabgp.application.healthcheck` and
drives ze through the API line protocol that module writes. Each pin is exact
(`exaBGPPins`), because a new release can change the healthcheck's option set
or its announce line, which changes what the case drives. The main pin is a
commit, not the nightly zipapp: ExaBGP's workflow replaces the zipapp asset
and moves the `nightly` tag each night main changes, so no recorded digest of
it stays fetchable.

Every uv child runs with `PYTHONPATH` set empty and `--python 3.12` named, so
the shell that started the stage cannot change what it drives. Before
2026-10-18 a `PYTHONPATH` pointing at an ExaBGP checkout replaced the pin with
that checkout, and uv chose the interpreter itself, a CPython 3.8 on one
workstation that the healthcheck cannot run on.
<!-- source: internal/le/test/functional/exabgp.go -- exaBGPPins, exaBGPPython, exaBGPCommands, exaBGPUVRun and exaBGPReport.Text -->

`le test exabgp <suite> --dut exabgp` is the proof mode: it runs the selected
cases with the ExaBGP on PATH as the daemon instead of ze, started as
`exabgp server <conf>...` on the unmigrated configs, as ExaBGP's own functional
runner starts it. A case that passes there expects what that ExaBGP does, so a
case added for ExaBGP behaviour is proven under each pin before ze is held to
it:

```bash
uv run --no-project --python 3.12 --with paramiko --with exabgp==5.0.15 \
  ./le test exabgp api --dut exabgp api-fast
```

A case naming several configs tests a reload. Proof mode hands ExaBGP every
config in fixture order, as ExaBGP's runner does, and passes each signal step
on to the ExaBGP process by the name the fixture gives (`SIGUSR1`): ExaBGP then
loads the next config from its list. Against ze the runner rewrites ze's config
and sends `SIGHUP` instead. The stage does not run proof mode:
the work that adds or changes a case proves it and records the run.
<!-- source: internal/test/cli/cmd_exabgp.go -- exabgpDUT, parseExaBGPDUT, startExaBGPDaemon -->
<!-- source: internal/test/cli/cmd_exabgp_process.go -- deliverExaBGPDaemonSignals, deliverExaBGPReloads -->
<!-- test: internal/test/cli/cmd_exabgp_dut_test.go TestParseExaBGPCLIDUT, TestStartExaBGPDaemonHandsEveryConfig, TestDeliverExaBGPDaemonSignals -->
<!-- test: internal/le/test/functional/exabgp_test.go TestExaBGPMainPinCommands, TestExaBGPStageClearsPythonPath -->

The `old-4.2` and `old-5.0` populations are ExaBGP's copies of the 4.2 and 5.0
branches' encoding tests (ExaBGP `qa/old/<branch>`, taken from the main pin's
commit). They hold the configurations and helper programs a 4.2 or 5.0
deployment runs, so they show those still announce and withdraw what they did
when ze runs them. Each population keeps its configs and helpers in an `etc/`
of its own, copied unchanged from the branch's `etc/exabgp/`, because their <!-- doc-links: ignore (etc/exabgp/ is a path in the ExaBGP repository's 4.2 and 5.0 branches, not in Ze) -->
names collide with the `api` population's and their contents differ; a
population with no `etc/` uses the shared `test/exabgp-compat/etc/`. Each case
is the branch's `.ci` (the configs it loads) and `.msg` (what the peer must
receive) joined into one file, with `option:` spelt `option=`.

A historical fixture keeps its release recording. `option=allowed:<reason>`
explains a deliberate difference in Ze. A fixture that expects migration to
refuse its config pairs the reason with `option=allowed-error:<text>`. The
runner searches for that text only in the diagnostic from the migration
process's error exit. A successful run makes the allowance obsolete and fails
the case. A crash, timeout, or a different refusal also fails the case.

For a wire difference, pair the reason with one or more declarations:

```text
option=allowed-wire:<position> <occurrence> <release> => <ze>
```

The position is the session and sequence group of the step. Each side names a
`raw:<hex>`, `announce:<prefix>` or `withdraw:<prefix>` value. The occurrence
identifies one copy of a repeated release expectation. A dash on the Ze side
declares an omission. A dash on the release side declares an extra item. When
a replacement carries a document expectation, append ` | json:<document>`.
For example, a fixture whose second group announces a different IPv4 prefix
can declare the substitution with one line:

```text
option=allowed-wire:2 1 announce:192.0.2.0/24 => announce:198.51.100.0/24
```

Before starting a daemon, discovery checks that each declaration binds to its
group and that migration and wire allowances are separate. The mock in Ze
mode checks each alternate and every remaining ordinary step. An omitted
item keeps the group under observation through its message deadline or
expected session close. A frame from a later group arriving during that
interval fails the case. An entirely matched wire allowance produces SKIP
with its reason. A stale declaration, a different substitution or a later
failure makes the case fail. `--dut exabgp` checks the release recording.

The historical 4.2 `api-flow` helper can restart. Its fixture selects
`option=allowed-wire-window:ordered-prefix interleave 1,3` to end the Ze comparison at the
first reannouncement of the withdrawn flow. Number the positive UPDATEs from
one in release-file order after applying the fixture’s allowances. Numbers
1 and 3 identify FlowSpec End-of-RIB and the independent `255.255.255.255/32`
flow B. The mock requires the port-3128 flow A to be announced, withdrawn
and restored in order. It accepts End-of-RIB and B exactly once each anywhere
before that restoration. Receiving the restoring A while either is still
owed fails immediately. Every other non-KEEPALIVE frame must match the next
ordered expectation. The receiver checks the BGP marker and message length
before comparing frames, including the 19-octet length of a KEEPALIVE. These
checks also apply throughout the ordinary omission interval. The option
requires one session and a final raw UPDATE
group with an explicit omission and a repeated, unchanged positive at its end.
A changed release value that could also match that terminal UPDATE makes the
boundary ambiguous. An addition has no release position and is refused. The pinned release still
owes all seven original frames. The separate acknowledged-command case
keeps observing the wire for the whole omission interval.

If End-of-RIB or B is missing at restoration, report the missing fixture
expectation. Keep the failure even if a subsequent frame would satisfy it.
A protocol-conforming exchange can miss this historical cutoff. Before
attributing a defect to Ze, check the peer bytes alongside the helper’s
commands, pipe reads and respawns, origin admission and selected-writer
receipts. Check the pinned release and the independently acknowledged case
through its full observation window.

The runner passes `--dut ze` to `le test interop-bgp exabgp-server` for a Ze
comparison. Direct helper invocations default to the release recording.
`le test exabgp <suite> --draft` discovers fixtures under
`test/draft/exabgp-compat/<suite>/` and uses the same release configs and
helpers as the normal suite.

The `exabgp` stage runs both populations once, under the last pin's
environment, since their helpers import no ExaBGP. The mock is `le`
itself, so a run after an edit to it names a session build,
`./le --name <name> test exabgp old-4.2 --all`, or it runs the stale shared
binary. Each allowance carries its reason; the documented ExaBGP differences
that remain are listed in `docs/exabgp/exabgp-differences.md`.

```bash
./le test exabgp old-5.0 --all
```
<!-- source: internal/test/cli/cmd_exabgp_old.go -- exabgpConfigDir, checkExaBGPAllowedPair, judgeExaBGPAllowed -->
<!-- source: internal/le/test/functional/exabgp.go -- exaBGPOldSuites -->
<!-- test: internal/test/cli/cmd_exabgp_old_test.go TestExaBGPConfigDirPrefersThePopulationsOwn, TestParseExaBGPCIAllowed, TestJudgeExaBGPAllowed, TestDiscoverExaBGPOldPopulations -->

The `api` population carries ExaBGP's `exabgp_api.py` helper module from the
main commit the pin names (`test/exabgp-compat/etc/run/`), since 2026-10-18,
because `api-on-exit` and `api-disable`, ported from ExaBGP's `qa/api`, wait on
its event barriers.

---

## Per-Test Timing Baseline

`le test` maintains a rolling timing baseline in `tmp/test-timings.json` that enables two features:
<!-- source: internal/test/runner/timing.go -- TimingEntry, LoadTimings, Timings.Save -->

**Auto-timeout:** Each test's timeout is calculated as `min(global_timeout, max(5s, 5x baseline_avg))`. A test that normally takes 500ms gets a 5s timeout instead of the default 15s. This catches hangs in seconds rather than waiting for the global timeout. Explicit `option=timeout:value=` in the `.ci` file always takes precedence.

**Slow detection:** Tests exceeding 2x their baseline average are flagged in the summary output. Investigate performance regressions before ignoring these warnings.

The baseline uses an exponential moving average (EMA, alpha=0.3) and requires 3 samples before it is used for auto-timeout. The timings file is capped at 10 MB; if it grows beyond that, timing data is reset.

---

## Route Delivery Synchronization

Plugin fixtures dispatch `request quiesce` through the Go SDK before they
inspect route delivery.
<!-- source: internal/test/fixture/misc_fixture_observers.go -- quiesce -->
<!-- source: internal/component/plugin/server/quiesce.go -- request quiesce / quiesceAll / registerReactorQuiescer -->
<!-- source: internal/component/bgp/reactor/reactor_api.go -- DrainPeerSync (bgp-peer-sync quiescer) -->
<!-- source: internal/component/bgp/reactor/forward_pool_barrier.go -- forward pool flush barrier -->

**When writing new plugin tests:**

| Pattern | Use |
|---------|-----|
| After a batch of `send()` calls | Call `wait_for_ack()` before checking results or sending dependent commands |
| Between independent `send()` calls | No synchronization needed (FIFO ordering per peer is guaranteed) |
| Before `wait_for_shutdown()` | Call `wait_for_ack()` to ensure all routes hit the wire |

**Do NOT use `time.sleep()` for forward delivery synchronization.** The flush barrier is deterministic and does not depend on timing. Use `time.sleep()` only for non-forward-pool concerns (session establishment, RPKI cache, event propagation).

---

## Editor Tests (.et format)

Editor tests run through `./le test functional editor`; select one with `./le job run label editor-one command bin/le test editor ID_OR_NAME`.

<!-- source: internal/component/cli/testing/parser.go -- .et file parser -->
<!-- source: internal/test/cli/cmd_editor.go -- cmdEditorMain selection flags -->

### Key Directives

| Directive | Example | Purpose |
|-----------|---------|---------|
| `tmpfs=` | `tmpfs=test.conf:terminator=EOF` | Embed test files |
| `option=file:path=` | `option=file:path=test.conf` | Config file to load |
| `option=mode:value=` | `option=mode:value=command` | Command-only mode (no editor) |
| `option=history:store` | `option=history:store` | Persist history in the same tree as config |
| `option=storage:value=` | `option=storage:value=blob` | `tree` (default), the live store's contract held in memory (`storage.CreateMemory`), or `blob`, an on-disk backup artifact edited as `ze config edit --backup` does; other values are refused |
| `input=type:text=` | `input=type:text=show` | Type text |
| `input=enter/up/down/tab` | `input=enter` | Press named key |
| `expect=input:value=` | `expect=input:value=show` | Assert input buffer content |
| `expect=mode:is=` | `expect=mode:is=command` | Assert editor mode |
| `expect=key:path=` | `expect=key:path=file/active/test.conf:contains=65001` | Assert a decoded persistent value |
| `expect=key:glob=` | `expect=key:glob=object/*:count=3` | Match keys with `path.Match` under the glob's literal prefix; `count`, `contains` and `not-contains` apply to the matched set, as in `.ci` key expectations |
| `restart=` | `restart=editor` | Simulate exit + relaunch with the same store; a session keeps its id and loads a saved draft |
| `session=` | `session=alice:user=alice,origin=ssh,start=2026-01-01T00:00:00Z` | Open a session editor built as an SSH session's is; `session=<name>` switches to it, `session=initial` to the editor the test started with |
| `option=reload:mode=` | `option=reload:mode=success` | Simulate the daemon's reload: `success` promotes the staged candidate, `fail` refuses it; every editor of the test gets it |
| `option=confirm-window` | `option=confirm-window` | Give every session editor the daemon's confirmed-commit window (needs `option=reload`) |
| `fixture=api-set:path=...:value=...` | `fixture=api-set:path=bgp router-id:value=192.0.2.1` | Prepare a candidate through the API's editor writer, to exercise commit-time validation |
| `fixture=commit:path=...:value=...` | `fixture=commit:path=bgp router-id:value=9.9.9.9` | Commit a value to the active configuration behind every session's back, as an API config session does |

An API candidate fixture runs at its authored step on the selected editor.
It names a full setting path from the root and keeps its value exactly as
written after `:value=`. It lets a test reach commit-time validation of a
value the interactive `set` command would refuse immediately. It uses the
real `Editor.SetValue`; a subsequent typed command performs normal product
validation. A commit fixture instead publishes its value into the active
configuration, so a session that changed the same leaf meets a STALE conflict.
The grammar is documented in
[API candidate fixtures](architecture/testing/ci-format.md#api-candidate-fixtures),
and the sessions and simulated daemon in
[Sessions and the simulated daemon](architecture/testing/ci-format.md#sessions-and-the-simulated-daemon).
<!-- source: internal/component/cli/testing/fixture.go -- parseFixture, applyFixture, commitOutOfBand -->

Config fixtures are seeded once, and session drafts, versions and history use
the same lifetime store owner. File expectations still inspect loose fixtures
and exports; persistent assertions use `expect=key`, which rejects unreadable
or corrupt values rather than treating them as absent. A tree-mode store is in
memory and closes with the test, so `expect=key` is the only way to see what a
commit stored; nothing remains on disk to reopen. The memory store runs the
storage package's own name mapping, guards, versions and observers over a map,
and passes the same conformance table the tree and the blob pass. It exists
because the suite runs tests in parallel and an on-disk tree syncs every frame
and directory a commit writes: on a loaded machine (2026-10-17) tests timed out
with their workers in `fsync`.
<!-- source: internal/component/cli/testing/runner_store.go -- createRunnerStore -->
<!-- source: internal/component/config/storage/memory.go -- CreateMemory -->

Discrimination runs retain the compatible runner while reverting or mutating
product behaviour. An older runner rejecting `expect=key` is a setup failure,
not evidence that a storage assertion detects a product regression.
<!-- source: internal/component/cli/testing/runner.go -- runTestCaseIn -->
<!-- source: internal/component/cli/testing/expect.go -- checkKey -->

---

## Fuzz Testing

Ze includes 90 fuzz targets covering all wire parsers, NLRI codecs, config
parsing, cryptographic operations, protocol state machines, IGP packet decoders
(IS-IS, OSPF), and receiver/server-facing parsers (BMP, RADIUS, DHCP, VRRP).
Fuzz tests catch crashes, panics, and memory corruption on malformed input.

The target list is not maintained at all. `./le test fuzz` walks `internal/` for
`func Fuzz` when it runs, and emits one anchored `-fuzz=^<Name>$` invocation
per target against that target's exact package. A new fuzzer is included by the
existing action.

Each invocation also carries `-run=^<Name>$` (a named run, `-run=<FUZZ>`), so
the package's unit tests stay out of it. Without that, `go test -fuzz` runs
every test in the package first, under the same `-timeout`, and a package whose
unit tests take a minute times out before it fuzzes anything.
<!-- source: internal/le/test/fuzz/discover.go -- Target.Command -->
<!-- source: internal/le/test/fuzz/sweep.go -- namedArgv -->

```bash
./le test fuzz run                               # every target, 10s each
./le test fuzz list                              # what would run, and where
FUZZ=FuzzParseNLRIs PKG=./internal/component/bgp/wireu/ TIME=30s ./le test fuzz run

```

`./le test fuzz run` discovers the targets and runs them through the native Go
action.
<!-- source: internal/le/test/fuzz/actions.go -- Actions -->

Fuzz tests are not part of Thomas's release check, `./le verify current` (they're time-bounded, not pass/fail
in the traditional sense). Run them periodically or before releases.

### Fuzz Target Areas

| Area | Targets | Examples |
|------|---------|---------|
| BGP messages | 6 | `FuzzParseHeader`, `FuzzUnpackOpen`, `FuzzUnpackUpdate`, `FuzzUnpackNotification` |
| BGP attributes | 7 | `FuzzParseOrigin`, `FuzzParseMED`, `FuzzParseASPath`, `FuzzParseCommunity` |
| NLRI codecs | 16 | `FuzzParseVPN`, `FuzzParseEVPN`, `FuzzParseFlowSpec`, `FuzzParseBGPLS`, `FuzzParseMUP` |
| Wire encoding | 5 | `FuzzParseIPv4Prefixes`, `FuzzParseIPv6Prefixes`, `FuzzParsePrefixes`, `FuzzASPathEditRecord`, `FuzzParseNLRIs` |
| IS-IS | 3 | `FuzzISISDecodePDU`, `FuzzISISTLVIterator`, `FuzzISISRoundTrip` |
| OSPF | 7 | `FuzzOSPFDecodePacket`, `FuzzOSPFLSAIterator`, `FuzzOSPFTEBody`, `FuzzOSPFExtLinkBody` |
| Config parser | 2 | `FuzzConfigParser`, `FuzzTokenizer` |
| L2TP | 4 | `FuzzParseMessageHeader`, `FuzzAVPIterator`, `FuzzHiddenDecrypt`, `FuzzOnReceiveSequence` |
| BFD | 3 | `FuzzParseControl`, `FuzzParseAuth`, `FuzzAuthDigest` |
| PPP | 7 | `FuzzParseLCPPacket`, `FuzzParseLCPOptions`, `FuzzParseCHAPResponse`, `FuzzParsePAPRequest`, `FuzzParseFrame` |
| TACACS+ | 2 | `FuzzTacacsPacketUnmarshal`, `FuzzTacacsEncryptDecrypt` |
| Receiver/server parsers | 5 | `FuzzDecodeBMPTLV`, `FuzzDecodeRADIUSVSA`, `FuzzDHCPHandle`, `FuzzFindOption` (DHCP option overload), `FuzzDecode` (VRRP) |
| Other | 6 | `FuzzHandleRoundTrip`, `FuzzInvalidHandle`, `FuzzParseAttributes`, `FuzzEncodeDecode`, `FuzzScanner`, `FuzzFSMEventSequence` |
<!-- source: internal/plugins/isis/packet/fuzz_test.go -- IS-IS packet fuzz targets -->
<!-- source: internal/plugins/ospf/packet/rfc7684_fuzz_test.go -- OSPF packet fuzz targets -->
<!-- source: internal/le/test/fuzz/actions.go -- Answer -->
<!-- source: internal/component/bgp/message/fuzz_test.go -- BGP message fuzz targets -->
<!-- source: internal/component/bgp/plugins/bmp/fuzz_test.go -- FuzzDecodeBMPTLV -->
<!-- source: internal/component/radius/fuzz_test.go -- FuzzDecodeRADIUSVSA -->
<!-- source: internal/plugins/dhcpserver/fuzz_test.go -- FuzzDHCPHandle -->
<!-- source: internal/plugins/dhcpserver/fuzz_test.go -- FuzzFindOption -->
<!-- source: internal/core/bgp/attribute/builder_parse_fuzz_test.go -- attribute parser fuzz targets -->
<!-- source: internal/component/bgp/wireu/prefix_fuzz_test.go -- NLRI prefix fuzz targets -->
<!-- source: internal/component/config/fuzz_test.go -- config parser fuzz targets -->
<!-- source: internal/component/l2tp/ -- L2TP wire fuzz targets -->
<!-- source: internal/component/bfd/ -- BFD packet/auth fuzz targets -->
<!-- source: internal/component/l2tp/ppp/ -- PPP frame/protocol fuzz targets -->

### Writing a New Fuzz Target

```go
func FuzzParseMyProtocol(f *testing.F) {
    // Seed with known-good wire bytes
    f.Add([]byte{0x01, 0x02, 0x03})

    f.Fuzz(func(t *testing.T, data []byte) {
        // Must not panic on any input
        result, err := ParseMyProtocol(data)
        if err != nil {
            return  // Parse errors are expected
        }
        // Optionally: round-trip check
        encoded := result.Marshal()
        // ...
    })
}
```

---

## Live Tests (Docker + Internet)

Live tests run against real external infrastructure inside Docker containers.
They are **not** part of Thomas's release check, `./le verify current`, and require both Docker and internet access.

<!-- source: internal/component/bgp/plugins/rpki/rpki_live_test.go -- TestLiveRPKIValidation -->

```bash
./le test integration live-rpki
```

### Build Tag

Live tests use `//go:build live`. Normal unit, functional, and pre-commit runs
exclude them. `./le test integration live-rpki` supplies the tag and the
external infrastructure.

### RPKI Live Test

Starts a [stayrtr](https://github.com/bgp/stayrtr) container that fetches real-world
RPKI data, connects ze's RTR client, and validates known prefixes:

| Prefix | Origin AS | Expected | Owner |
|--------|-----------|----------|-------|
| `1.1.1.0/24` | 13335 | Valid | Cloudflare DNS |
| `8.8.8.0/24` | 15169 | Valid | Google DNS |
| `82.212.0.0/16` | 64496 | NotFound | No ROA coverage |
| `1.1.1.0/24` | 64496 | Invalid | Wrong origin for covered prefix |

**Cache version:** stayrtr runs with `-protocol 1 -enforce.version=true`, as the
interop lab image does. StayRTR v0.6.4 with its default negotiation answers ze's v2
Reset Query with an Error Report carrying version 0 instead of its own version 1,
so a router that retries at the version the report names, as draft-ietf-sidrops-8210bis
Section 7 asks, is sent to v0. Pinned at v1, the report carries 1 and ze falls back
to v1. v0.6.4 does not speak v2, so `TestLiveASPAValidation` syncs the ROA and skips
its ASPA assertions.
**Requirements:** Docker, internet access (fetches ~5 MB rpki.json from Cloudflare).
**Timeout:** 180s (includes image pull, data fetch, RTR sync).
**Skip behavior:** Test skips gracefully if Docker is unavailable or image cannot be pulled.

---

## Integration Tests (Network Namespaces)

Integration tests exercise Linux dataplane packages against the real kernel inside
ephemeral network namespaces. They require `CAP_NET_ADMIN` (typically root) and are
excluded from all normal test targets.

<!-- source: internal/component/iface/integration_helpers_linux_test.go -- withNetNS, waitForEvent -->
<!-- source: internal/component/iface/config_integration_linux_test.go -- iface config ownership and rollback integration tests -->
<!-- source: internal/plugins/fib/kernel/integration_linux_test.go -- route ownership integration tests -->
<!-- source: internal/plugins/firewall/nft/integration_linux_test.go -- nft table ownership integration tests -->
<!-- source: internal/plugins/traffic/netlink/integration_linux_test.go -- tc qdisc restore integration tests -->

### Running on Linux

```bash
./le test integration iface
./le test integration fib
./le test integration firewall
./le test integration traffic
./le test integration kernel-module
./le test integration geodns
```

Each row runs one race-instrumented `go test` of its packages under the tags
`IntegrationTags` derives: `ze_core`, `integration`, then every `ze_` gate
`feature-gates.txt` declares. The packages' `//go:build integration` files join
their ordinary unit tests, and both link the feature set `./le test unit`
builds them under, so a feature-gated backend the tests reach (the `kernel`
interface backend, for one) registers. The QEMU guest's integration pass takes
its tags from the same function. A checkout whose manifest cannot be read makes
the row refuse rather than build with every gate compiled out.
<!-- source: internal/le/test/integration/gates.go -- IntegrationTags, kernelSuiteArgv -->
<!-- test: internal/le/test/integration/kernel_suite_test.go -- TestEveryKernelRowRunsItsDeclaredSuite, TestKernelRowsRefuseWithoutTheFeatureManifest -->

`kernel-module` proves the vendor-kernel module loader runs the host's own
`modprobe` to load `act_police`. It needs root on a distribution kernel and
skips on Ze's runtime kernel, and when `act_police` is already loaded, so the
QEMU guest, which boots Ze's kernel, does not run it. `geodns` queries the
GeoDNS server with BIND's `dig`, which must be on `PATH`; the guest image does
not carry it, so the guest does not run it either.
<!-- source: internal/component/kernelcap/loader/loader_vendor_integration_linux_test.go -- TestLoaderLoadsActPoliceOnVendorKernel -->
<!-- source: internal/plugins/geodns/rfc7871_dig_test.go -- TestGeoDNSClientSubnetWithDig -->

The iface package's ten PPPoE client end-to-end tests attach PPP channels
through Ze's original-resource PPP support, which only Ze's runtime kernel
carries. On a stock distribution kernel where the probe reports that support
absent, those ten tests skip and name it. Every other test in the package runs.
On Ze's kernel, on an unclassified kernel release, or when the probe cannot
inspect the kernel, those tests fail rather than skip. They
reach their verdict in Ze's QEMU guest, under the same 600 s cap, as the nightly
runs them through `test qemu all`
(`docs/architecture/testing/ci-workflows.md` says where each part runs).
<!-- source: internal/component/iface/pppoe_config_integration_linux_test.go -- skipWithoutOriginalPPPSupport -->
<!-- source: internal/component/l2tp/ppp/kernel/original_attachment_linux.go -- OriginalPPPSupportAbsent -->

### Running on macOS (QEMU)

macOS cannot run these tests natively. They run in Ze's own QEMU guest, which
boots Ze's runtime kernel and mounts the checkout. `./le test qemu all` is the
action that runs inside that guest; it refuses on the host. From the host, one
skipped `.ci` runs with:

```bash
./le test qemu ci test test/<dir>/<name>.ci
```

That is the command each `needs-linux` skip reason ends with, with the test's
path filled in. The whole Linux population, the integration packages included,
runs through the own-system carrier with the guest Go tree it needs: the
full-suite command is in [testing/qemu-integration.md](architecture/testing/qemu-integration.md#a-run-boots-zes-kernel-when-it-is-given-one).

See [testing/qemu-integration.md](architecture/testing/qemu-integration.md) for
details on how to write QEMU integration tests and add new packages.

The `trafficusage` eBPF/TCX tests in `internal/plugins/trafficusage/` carry
`//go:build integration && linux`. `./le test qemu all` runs them inside the
guest with the registered integration population.
The attachment and metrics cases retain that privileged path: an experiment
under `userns.Enter` stopped at their existing memlock prerequisite with
`EPERM`, before TCX attachment or accounting ran. Enter creates no delegated
BPF token, and its namespace capabilities do not grant initial-user-namespace
BPF authority. The original prerequisite checks and accounting assertions remain.
<!-- source: internal/plugins/trafficusage/program_test.go -- BPF_PROG_TEST_RUN eBPF program tests -->
<!-- source: internal/plugins/trafficusage/attach_integration_linux_test.go -- veth + AF_PACKET + /metrics scrape -->

### Deployment Evidence

Thomas runs `./le verify evidence release-candidate` at a terminal. The
deployment and install tests run with:

```bash
./le test deployment l2tp
./le test deployment l2tp-ppp
./le test qemu installer
./le test qemu installer-iso
./le test deployment docker-l2tp-ppp
```

These actions are external evidence and declare their own prerequisites.
`./le verify evidence release-candidate` refuses before its container starts when
the Docker daemon's kernel lacks a feature Ze enrolls (see "The Docker host
kernel check" in [testing/interop.md](architecture/testing/interop.md)).
The L2TP peer actions require `xl2tpd`, `pppd`, `/dev/ppp`, `iproute2`, and
PPPoL2TP kernel support.

`./le test deployment vpp` and `./le test deployment vpp-iface` run Ze against a
real VPP. The first release supports VPP beside the Linux kernel data plane.

### Build Tag

Integration tests use `//go:build integration && linux`. Normal unit,
functional, and pre-commit runs exclude them. The native `./le test integration`
and `./le test qemu` actions supply the integration tag where their scenarios need
it.

### How They Work

Each test calls `withNetNS(t, func() { ... })` which:

1. Locks the goroutine to its OS thread (`runtime.LockOSThread`)
2. Creates a named network namespace (`netns.NewNamed`)
3. Switches into it (`netns.Set`)
4. Runs the test function (creating interfaces, addresses, etc.)
5. Restores the original namespace and deletes the test namespace in `t.Cleanup`

If namespace creation fails (missing `CAP_NET_ADMIN`), the test is skipped with `t.Skip`.

### Test Categories

| File | Covers | Tests |
|------|--------|-------|
| `manage_integration_linux_test.go` | Interface CRUD, addresses, MTU | 9 tests |
| `config_integration_linux_test.go` | Config apply ownership scope, reload deletion scope, rollback of created links | 3 tests |
| `monitor_integration_linux_test.go` | Netlink event monitoring | 5 tests |
| `sysctl_integration_linux_test.go` | Real /proc/sys writes | 2 tests |
| `mirror_integration_linux_test.go` | tc qdisc/filter setup | 5 tests |
| `dhcp_integration_linux_test.go` | DHCPv4 with in-process server | 2 tests |
| `migrate_integration_linux_test.go` | Make-before-break migration | 2 tests |

Additional dataplane integration packages:

| File | Covers | Tests |
|------|--------|-------|
| `internal/plugins/fib/kernel/integration_linux_test.go` | FIB route add/remove/replace, restart sweep, producer protocol isolation, flush-on-stop, metric ranking against a competing owner. Each test reads the kernel's forwarding decision for a destination (`RTM_GETROUTE` with `RTM_F_FIB_MATCH`, as `ip route get fibmatch`) beside the netlink route read-back, so a route the kernel holds but never selects fails | 9 tests |
| `internal/plugins/firewall/nft/integration_linux_test.go` | nft table ownership, same-instance cleanup, restart reapply preservation | 2 tests |
| `internal/component/firewall/plugins/wireguard/kernel_integration_linux_test.go` | WireGuard `allow-from` and `deny-from` lists against real WireGuard peers: an allowed peer passes tunnel traffic, a denied peer is dropped although its flow was already tracked, an unlisted host meets the default drop, and withdrawing the lists removes the table. Runs in the QEMU guest (`./le test qemu all`), not under `./le test integration firewall` | 1 test |
| `internal/plugins/traffic/netlink/integration_linux_test.go` | real tc qdisc snapshot, persisted restore after backend restart | 1 test |
| `internal/plugins/iface/netlink/vlanqoslab_integration_linux_test.go` | VLAN QoS wire-level: egress PCP on wire, ingress PCP classification, DSCP-to-PCP full chain | 3 tests |
| `internal/plugins/trafficusage/program_test.go` | Pure-Go eBPF programs via BPF_PROG_TEST_RUN and veth TCX: IPv4 and IPv6 per-IP and per-(port, protocol) accounting, ICMP/ICMPv6 and extension-header port-0, non-IP/truncated pass-through, accumulation | 23 tests |
| `internal/plugins/trafficusage/attach_integration_linux_test.go` | Real TCX attach on a veth pair, AF_PACKET IPv4 and IPv6 frame injection, clean Stop detach, `ze_traffic_usage_*` `/metrics` scrape | 3 tests |

### Shared Helpers

`integration_helpers_linux_test.go` provides:

| Helper | Purpose |
|--------|---------|
| `withNetNS(t, fn)` | Ephemeral namespace wrapper |
| `waitForEvent(t, bus, topic, timeout)` | Poll collectingBus for an event |
| `linkExists(name)` | Check if interface exists via netlink |
| `hasAddress(iface, cidr)` | Check if address is on interface |
| `requireLinkUp(t, name)` | Assert link is UP |
| `createDummyForTest(t, name)` | Create dummy with cleanup |
| `createVethForTest(t, name, peer)` | Create veth pair with cleanup |

---

## L2TP Tests

L2TP functional tests (`test/l2tp/`) verify tunnel lifecycle, session
negotiation, authentication, IP pool, and teardown over real loopback UDP.
Run with `./le test functional l2tp`.

> **In the default release gate.** The in-tree L2TP `.ci` tests are included in
> `./le test functional gating` and can be selected with `./le test functional l2tp`.
> External-peer and PPP dataplane evidence use separate deployment actions.

```bash
le test l2tp --list    # List available tests
le test l2tp --all     # Run all tests
```

For external-peer evidence, run `./le test deployment l2tp`. It uses a
real `xl2tpd` LAC to establish the L2TP control tunnel and incoming-call session
against Ze. It intentionally does not claim full PPP/NCP dataplane proof when
the Docker host lacks the `l2tp_ppp` kernel module.

For full PPP/NCP peer evidence, run `./le test deployment l2tp-ppp` on a
Linux host or target runner with `xl2tpd`, `pppd`, `ping`, `/dev/ppp`,
`iproute2`, and PPPoL2TP kernel support. The target refuses skip-kernel-probe
mode, creates peer-isolated Ze and LAC network namespaces, starts Ze as LNS,
drives a real `xl2tpd`/`pppd` LAC across the veth underlay, waits for PPP
LCP/IPCP completion, verifies log field correctness (assigned address and pppN
interface name), checks the resulting Ze and LAC `pppN` address state, pings
the LNS through the PPP tunnel from the LAC namespace to prove dataplane
connectivity, observes subscriber route injection, and verifies teardown
returns both namespaces' kernel L2TP/PPP state to their initial snapshots.

The native `l2tp-ppp` and `gokrazy-l2tp-ppp` actions carry one SIGINT/SIGTERM
context through kernel preparation, builds, image injection and verification,
network setup and running peers.
Cancellation joins each owned process group before returning a non-success
answer, starts no later phase and prints no protocol verdict for an interrupted
proof. Cleanup uses an uncanceled context for this run's resources; unrelated
processes and labs are not cleanup targets. These routes inherit an enclosing
`le job run` admission rather than creating another scheduler slot.
A run that cannot perform a step, the skip-kernel-probe refusal included,
also answers 1 with no verdict: the error goes to stderr, and `| json` prints
an empty object.
<!-- source: internal/le/test/deployment/actions.go -- signalRooted, runL2TPPPPAt, runL2TPPPP, notReached -->
<!-- source: internal/le/test/deployment/report.go -- proofNotReached -->
<!-- source: internal/le/test/deployment/l2tpppp.go -- Run, observe -->
<!-- source: internal/le/test/deployment/nativeprocess.go -- runNativeCommand -->
<!-- source: internal/appliance/cmd_build.go -- InjectDatabase, injectZeFS -->

On macOS, `./le test deployment docker-l2tp-ppp` runs that same proof in
Linux containers with `NET_ADMIN` and `/dev/ppp`. Docker is a Linux userspace wrapper here: the
test still fails unless the Docker host kernel has `/dev/ppp`, Generic Netlink
L2TP, and PPPoL2TP support.
<!-- source: internal/le/interoplab/l2tp/l2tp.go -- zePeer, lacPeer -->

The named `lcp-restart-timer-pppd` scenario checks configured LCP retransmission
and exhaustion after a real pppd session has carried traffic. It observes exact
wire counts and timing through the transparent relay; see the
[L2TP interop lab](labs/l2tp-interop.md#lcp-restart-timer-pppd).
<!-- source: internal/le/interoplab/l2tp/lcp_restart.go -- checkLCPRestart -->

The named `l2tp-renegotiation-xl2tpd` and `l2tp-renegotiation-reauth-xl2tpd`
scenarios inject one LCP Configure-Request on a live RADIUS-authenticated pppd
session. They require LCP and IPCP to reopen on the same address with traffic
flowing, and the RADIUS backend to hold one Accounting-Start and one Stop with
the same `Acct-Session-Id`. Authentication must not run again, unless
`reauth-interval` is set, when one fresh CHAP round must; see the
[L2TP interop lab](labs/l2tp-interop.md#l2tp-renegotiation-xl2tpd-and-l2tp-renegotiation-reauth-xl2tpd).
<!-- source: internal/le/interoplab/l2tp/lcp_renegotiation.go -- runLCPRenegotiation -->

For appliance evidence, run `./le test deployment gokrazy-l2tp-ppp` on a
Linux host with QEMU and PPPoL2TP support. The native appliance kernel action
materializes the verified runtime kernel from its durable cache or builds it
through `internal/appliance/kernelbuilder`. The proof then builds a temporary
gokrazy image, boots it under QEMU, drives a real `xl2tpd` and `pppd` LAC, and
checks PPP/IPCP state, dataplane reachability, and route withdrawal.
<!-- source: internal/le/test/deployment/actions.go -- Actions -->
<!-- source: internal/appliance/kernelbuilder/driver.go -- Build -->
<!-- source: internal/component/l2tp/kernelcap_linux.go -- l2tpKernelCapabilities -->

A ze appliance that dies before serving reports the reason on the serial
console: every fatal pre-serve startup failure is mirrored onto the slog
backend as `msg="startup failed"` with a `stage` attribute, and the appliance
logs through kmsg, which the kernel prints to the configured console. Without
this the failure was only on stderr, which the gokrazy supervisor captures
away from serial, and a first-boot crash-loop was undiagnosable from the
console.
<!-- source: cmd/ze/hub/main.go -- logStartupFailure -->
<!-- source: deploy/appliance/ze/config.json -- ze.system.log.kmsg.enabled=true, ze.system.log.stderr.enabled=true -->

The `test/ui/startup-failure-slog.ci` functional test pins the slog mirror
from the user entry point: a daemon started with an unparsable
`ze.web.listen` exits 1 with both the stderr print and the
`startup failed` slog line.

### Tunnel lifecycle

| Test | File | What it verifies |
|------|------|-----------------|
| SCCRQ handshake | `test/l2tp/handshake-sccrq.ci` | Python client sends SCCRQ hex, receives SCCRP |
| Full handshake | `test/l2tp/handshake-full.ci` | SCCRQ/SCCRP/SCCCN/ZLB exchange with challenge/response |
| Bad challenge | `test/l2tp/bad-challenge-response.ci` | Wrong challenge response triggers StopCCN RC=4 |

### Session lifecycle

| Test | File | What it verifies |
|------|------|-----------------|
| Incoming session (LNS) | `test/l2tp/session-incoming-lns.ci` | ICRQ/ICRP/ICCN exchange establishes session |
| CDN teardown | `test/l2tp/session-cdn-teardown.ci` | CDN tears down one session cleanly |
| StopCCN cascade | `test/l2tp/session-stopccn-cascade.ci` | StopCCN tears down tunnel and all its sessions |

### Authentication and IP pool

| Test | File | What it verifies |
|------|------|-----------------|
| Auth + pool | `test/l2tp/session-auth-pool.ci` | Full session with auth-local + pool allocation |
| Auth-local config | `test/l2tp/auth-local-config.ci` | Static user config parsed and auth works |
| RADIUS basic | `test/l2tp/auth-radius-basic.ci` | RADIUS Access-Request sent, session authenticated |
| RADIUS reject | `test/l2tp/auth-radius-reject.ci` | RADIUS Access-Reject fails the session |
| Pool basic | `test/l2tp/pool-basic.ci` | Pool allocates and releases addresses |
| Pool minimal range | `test/l2tp/pool-minimal-range.ci` | Single-address pool boundary case |
| Re-auth interval | `test/l2tp/reauth-interval-clamp.ci` | Safety floor clamps the re-auth interval |

### Config parsing

| Test | File | What it verifies |
|------|------|-----------------|
| Minimal config | `test/parse/l2tp-minimal.ci` | `l2tp { server main { port 1701 } }` parses |
| Bad port | `test/parse/l2tp-bad-port.ci` | `port 0` rejected |
| Unknown field | `test/parse/l2tp-unknown-field.ci` | Unknown key rejected with suggestion |
| Max sessions | `test/parse/l2tp-max-sessions.ci` | `max-sessions` value accepted |
| Auth policy | `test/parse/l2tp-auth-policy.ci` | `auth-method` and `allow-no-auth` values accepted |
| Hello retries | `test/parse/l2tp-hello-retries-parse.ci` | `hello-retries` (dead-peer threshold) accepted |
| Hello retries range | `test/parse/l2tp-hello-retries-range.ci` | `hello-retries 256` rejected (uint8 range) |

<!-- source: internal/le/test/l2tp/register.go -- the l2tp suite command -->
<!-- source: internal/test/runner/record_parse.go -- .ci discovery and directive parsing -->

### L2TP scale tests

Scale tests (`internal/le/test/deployment/l2tpscale.go`) validate Ze's L2TP control plane at
2000 concurrent sessions across 10 tunnels. They run on loopback (no
root, no Docker, no kernel modules) and measure session establishment
rate, RADIUS round-trip handling, pool allocation correctness, and
teardown completeness.

The test tooling lives in `le test scale l2tp`, which bundles a Go LAC
simulator (speaking the L2TP wire protocol) and an embedded mock RADIUS
server. The native deployment action starts Ze, runs the four-scenario
registry, checks each result, and retains the simulator's exact result bytes.
SIGINT and SIGTERM cancel the invocation's daemon, simulator and startup waits.
Both commands use the runner's shared process-group owner. Deferred daemon
cleanup closes the group immediately rather than waiting through the shared
server's graceful-stop budget; it joins the sole reaper and output readers
before reporting a verdict. Simulator cancellation likewise joins its owned
group before returning. Nonzero simulator exit codes and exact output bytes
remain part of the scenario report; unexpected startup and lifecycle errors fail
the run.

Each scenario's Ze reads its configuration from stdin and keeps its config
store in a directory the run owns: a fresh empty live store under
`tmp/evidence/l2tp-scale-<scenario>-*`, named by `ze.config.dir` (every
inherited spelling of that variable, `ZE_CONFIG_DIR` included, is replaced).
Without it Ze would open the store beside `bin/ze`, which is the operator's own
`etc/ze`. The directory is removed once that Ze has stopped. The text form
prints the summary line, then one line for each failed scenario with the same
failure text the `| json` form carries in that scenario's `failure` field.

```bash
./le test deployment l2tp-scale
L2TP_SCALE_SCENARIO=2k-sessions ./le test deployment l2tp-scale
le test scale l2tp --help
```

| Scenario | Native checker | What it validates |
|----------|----------------|-------------------|
| 2k sessions | `checkL2TPScale2K` | All 2000 sessions established |
| Clean teardown | `checkL2TPScaleCleanTeardown` | No resource leaks after teardown |
| Pool exhaustion | `checkL2TPScalePoolExhaustion` | Sessions beyond pool size rejected |
| Slow RADIUS | `checkL2TPScaleSlowRADIUS` | Sessions established under 500ms RADIUS delay |

<!-- source: internal/test/cli/cmd_l2tp_scale.go -- LAC simulator + mock RADIUS -->
<!-- source: internal/le/test/deployment/l2tpscale.go -- native scale registry and runner -->
<!-- source: internal/le/test/deployment/l2tpscale.go -- runL2TPScaleScenario, zeStore, l2tpScaleReport.Text -->

---

**Updated:** 2026-08-27

### Retained ordinary-route validation

The `bgp-best-route-retained-validation-*` scenarios use real source and
recipient TCP sockets, a GR-capable source OPEN and the mock RTR cache. They
run End-of-RIB purge and protocol-timer expiry variants with internal and
forked plugin placements. The recipient connects after the original physical
source goes down. An initial NotFound rejection keeps its route absent; synchronization
and later ROA changes must announce, withdraw and restore that same original
received route through the ordinary deciding RIB.

The observer reads GR timer status by the recorded source owner and checks
its displayed address. It compares the stored source owner, physical
connection, Session receipt, message ID and received bytes through every
retained validation phase. The purge variant reconnects with Restart State
and Forwarding State set. The original route must remain unchanged until the
successor sends End-of-RIB without re-announcing that route. The observer
requires received-route absence before closing the empty successor, then joins
its DOWN before the later useful reconnect. Retirement must remove the received
route and withdraw its actual wire output. Later cache callbacks withdraw and
restore a separate live source, proving they ran after retirement; an API fence on the original
recipient socket detects any obsolete resurrection. A new connection at the
old source address then supplies useful fresh output with a different
connection, receipt and UPDATE ID. The expiry scenario waits for authoritative
absence caused by the advertised 45-second GR timer, rather than a sleep.

A session that comes up while a route is selected for it receives that route
and then End-of-RIB: the marker waits for the routes that `bgp-rib` owed when the
session came up, and not for a route that is selected after that
([what the marker orders](architecture/behavior/peer-lifecycle.md#what-the-end-of-rib-marker-orders-and-what-it-does-not)).
In the expiry scenarios the observer therefore requires exactly those two UPDATEs, in that order,
from the control session and the reconnected source, and refuses any other route,
a withdrawal or a repeated marker. The purge scenarios let `bgp-rib` send to the
destination alone, so there the marker is all either session receives. On the reconnected source an API fence
must be the next UPDATE after them, so a retired route cannot follow unseen.
<!-- source: internal/test/fixture/bgp_best_route_retained_validation.go -- bgpRetainedScenario -->

---

### Interactive plugin and container shell tests

Two plugin tests exercise the interactive command protocol end-to-end with an
external plugin fixture (`le test fixture plugin/interactive-echo`, registered
in `internal/test/fixture/register_interactive.go`):

- `test/plugin/interactive-command-external-plugin.ci` proves Stage 1 schema
  join, dynamic interactive registration (`interactive-one-shot: bounded`),
  input forwarding, echoed output, and the bounded JSON record (`exit-status`,
  `truncated`, `timed-out`, `duration`).
- `test/plugin/interactive-command-plugin-dies.ci` runs the fixture with
  `die-on-input` and `failure-policy: ignore`, proving connection loss triggers
  `EndPluginSessions`, reports `plugin stopped during interactive command`, and
  keeps the daemon running with `doctor-plugin-stopped`.

The 16 Linux container shell tests (`test/container/container-shell-*.ci`)
exercise terminal, piped, `ze cli`, held, and bounded REST, MCP (`2026-07-28`),
and web terminal sessions using `ze-containerprobe`:

- `internal/test/containerprobe/shell_modes.go` provides the container-side
  mini-shell (`runProbeShell`, invoked as `/bin/sh` or `shell-run`) with
  deterministic commands (`echo`, `pid`, `tty`, `size`, `confinement`, `sleep`,
  `cat`, `flood`, `stderr`, `check-fds`, `poison-pts`, `ignore-hup`, `exit`).
- `internal/test/containerprobe/shell_client.go` provides the host-side
  clients (`runSSHTTY`, `runSSHPipe`, `runCLITTY`, `runSSHHold`,
  `runRESTBounded`, `runMCPBounded`, `runWebBounded`) driving SSH PTY/piped
  exec, host-PTY `ze cli`, held sessions, and bounded HTTP endpoints
  (`/api/v1/execute`, `/mcp`, `/cli/terminal`).
<!-- source: internal/test/fixture/register_interactive.go -- init -->
<!-- source: internal/test/fixture/plugin_fixture_interactive.go -- interactiveEchoDeclaration, interactiveEchoServe -->
<!-- source: internal/test/containerprobe/shell_modes.go -- runProbeShell, execShellCommand -->
<!-- source: internal/test/containerprobe/shell_client.go -- runSSHTTY, runSSHPipe, runCLITTY, runSSHHold, runRESTBounded, runMCPBounded, runWebBounded -->
