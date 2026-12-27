# Spec: vpp-slaac-tap-premise

| Field | Value |
|-------|-------|
| Status | in-progress |
| Priority | P3 |
| Subsystem | vpp |
| Release reason | Post-release by owner ruling of 2026-11-28 (voice-transcribed: "VPP is for post-release"; "we do not have the time to complete VPP before the release"; `ai/META-DECISIONS.md`, Goal and scope): the first release ships the kernel dataplane and does not present VPP as supported, so this VPP work no longer holds it. It stays owed before VPP is announced as supported. Earlier release reason: Measure whether the existing VPP SLAAC refusal premise is accurate before changing the gate. |
| Scope | plugin |
| Depends | none. `spec-fixit-vpp-slaac-no-dataplane-path` landed the gate and closed on 2026-08-29 |
| Phase | 3/3 |
| Handoff | - |
| Updated | 2026-12-27 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Measure whether a VPP v26.06-owned NIC delivers IPv6 Router Advertisements to
its Linux Control Plane (LCP) tap — on both the parent port and a VLAN
sub-interface — with `accept_ra=2` and `autoconf=1` explicitly enabled on the
Linux devices and verified beside a same-container kernel control, and record
the answer.

The closed spec `spec-fixit-vpp-slaac-no-dataplane-path` gated the `autoconf`
and `accept-ra` leaves to the kernel backend on 2026-08-24. The annotation it
wrote is in `internal/component/iface/yang/ze-iface-conf.yang`, and the three
`.ci` fixtures that pin the refusal are in `test/parse/`. It landed that gate
without a controlled measurement. Later, on 2026-12-24, `bgp-named-netns`
observed on real VPP v26.06 (`ze-vpp-deployment:latest`) that VPP counted
received Router Advertisements on the parent port (`ip6-icmp-input`, `"router
advertisements received"`) while `Icmp6InRouterAdvertisements` stayed 0 in
Linux; however, that observation kept Ze's host-side guard (`accept_ra=0`,
`autoconf=0`), tested only the parent port (not a VLAN sub-interface), and had
no kernel control proving the exact same FRR advertisement produces a SLAAC
address when Linux owns the device directly.

**This spec's outcome can REVERSE that gate.** If an address appears on the
LCP tap (parent or VLAN), the two leaves work on the vpp backend, and AC-5
triggers a follow-up update to remove `ze:backend "kernel"` from `autoconf`
and `accept-ra`, rewrite the `test/parse/` refusal fixtures, and update
`docs/features/interfaces.md`. If no address appears on either the parent TAP
or the VLAN sub-interface TAP while the same-container kernel control learns
SLAAC addresses on both, AC-6 keeps the gate and records the reproducible
real-VPP v26.06 proof in `internal/le/test/deployment/`,
`docs/research/vpp-deployment-reference.md`, and `docs/features/interfaces.md`.

The earlier skeleton cited a missing `test/qemu/` tree as a blocking
prerequisite. Since then, real VPP v26.06 + FRR 10.7.1 deployment testing has
landed in `internal/le/test/deployment/vppifacebgp.go`
(`./le test deployment vpp-iface`, selectable per scenario via
`ZE_VPP_IFACE_SCENARIO=<name>`). Extending `bgpScenarios` with a `vpp-slaac-tap`
scenario reuses the exact pinned VPP v26.06 deployment container, LCP TAP
wiring, FRR RA sender, and writable `/proc/sys/net` profile without building a
new harness or QEMU image.

## Required Reading

<!-- NEVER tick [ ] to [x] -- these checkboxes are template markers, not progress.
     Capture what you learned as -> Decision: / -> Constraint: annotations, which
     survive compaction; track reading progress in the session state file. -->

### Architecture Docs
- [ ] `docs/architecture/testing/interop.md` - how `vpp-iface` deployment
  scenarios are structured, selected via `ZE_VPP_IFACE_SCENARIO`, and gated on
  Docker/AppArmor prerequisites
  → Decision: place `vpp-slaac-tap` in `bgpScenarios` (`internal/le/test/deployment/vppifacebgp.go`), run via `ZE_VPP_IFACE_SCENARIO=vpp-slaac-tap ./le test deployment vpp-iface`
  → Constraint: `vpp-iface` scenarios declare `KernelCapabilitiesNone`, use unprivileged containers with `interoplab.NetSysctlWriteArguments()` + `ze-lab-net-sysctl` AppArmor profile, and fail closed when prerequisites are missing
- [ ] `ai/digests/vpp-dataplane.md` - which surface the VPP backend owns, and how
  the Linux Control Plane tap is created
  → Constraint: `iface-vpp` pairs each enabled Ethernet port and VLAN with an LCP TAP (`port0`, `port0.100`) and Ze's `hostSideSettings.write` sets `accept_ra=0` and `autoconf=0` on each pair it creates
- [ ] `docs/research/vpp-deployment-reference.md` - Linux Control Plane pairing
  and VPP v26.06 measured facts
  → Decision: the tap shadows a VPP interface so kernel networking can bind on a VPP-owned NIC; 2026-12-24 `bgp-named-netns` observed VPP counting parent-port RAs (`ip6-icmp-input`, "router advertisements received") with `Icmp6InRouterAdvertisements=0` in Linux
  → Constraint: every observed VPP v26.06 fact (parent + VLAN + kernel control) must be recorded in `## Facts` with exact measured counts

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc4862.md` - what a host must receive before it
  configures an address without a stateful server
  → Constraint: RFC 4862 §5.5 requires Router Advertisements carrying a Prefix Information Option with the Autonomous flag to reach Linux `addrconf` on the interface; RFC4862-5.5-2 records the VPP backend gap today
- [ ] RFC 4861 defines the Router Advertisement format sent to all-nodes
  multicast `ff02::1` with hop limit 255; FRR's `ipv6 nd prefix <prefix>/64`
  with `no ipv6 nd suppress-ra` emits conforming periodic RAs
  → Constraint: the measurement advertises distinct `/64` SLAAC prefixes per link so learned SLAAC addresses are unmistakable from configured static addresses

**Key insights:** (minimal context to resume after compaction)
- The answer is two measured bits on real VPP v26.06 (`ze-vpp-deployment:latest`): does a SLAAC address appear on the parent LCP tap (`port0`) or on the VLAN 100 LCP tap (`port0.100`) when `accept_ra=2` and `autoconf=1` are read back on both devices while FRR transmits RAs on both links and VPP counts them?
- Putting a direct kernel veth + VLAN (`ctl1`, `ctl1.100`) in the exact same container (`l.ze`) as `port0` and `port0.100` — brought up in Phase B after Phase A observes `Icmp6InRouterAdvertisements` on the VPP taps alone — guarantees identical Linux kernel, `all.forwarding` state, FRR RA sender, and sysctl settings.

## Current Behavior (MANDATORY)

**Source files read:** (must read BEFORE you write this spec)
- [ ] `third_party/vpp-linux-cp/src/lcp_interface.c` - `lcp_itf_pair_add` installs `linux-cp-xc-ip4`/`linux-cp-xc-ip6` on host input, `ip4_punt_redirect_add_paths`/`ip6_punt_redirect_add_paths` on phy, and ARP phy/host nodes; no IPv6 multicast RA punt rule is added
- [ ] `internal/plugins/iface/vpp/ifacevpp.go` - `vppBackendImpl` manages interfaces, VLANs, and addresses over GoVPP; `EnsureHostSide` (`host_side.go`) creates LCP pairs for parent Ethernet ports and VLAN sub-interfaces
- [ ] `internal/component/vpp/startupconf.go` - `GenerateStartupConf` emits `linux-cp` with `lcp-sync` and `lcp-auto-subint`
- [ ] `internal/component/iface/host_side_settings.go` - `hostSideSettings.write` sets `net.ipv6.conf.<device>.accept_ra=0` and `autoconf=0` on every LCP tap Ze creates
- [ ] `internal/component/iface/config_sysctl.go` - `applyUnitSysctls` emits `net.ipv6.conf.<device>.accept_ra` and `autoconf` sysctl defaults for configured units
- [ ] `internal/component/iface/yang/ze-iface-conf.yang` - `leaf autoconf` (line 340) and `leaf accept-ra` (line 350) both carry `ze:backend "kernel"`
- [ ] `internal/component/config/backend_gate.go` - `walkBackendFeaturesTree` enforces `ze:backend` annotations at config verify, load, and doctor
- [ ] `internal/le/test/deployment/vppifacebgp.go`, `vppifacebgplab.go`, `vppifacebgpconfig.go`, `vppifacebgpproofs.go`, `vppifacebgpnetns.go`, `vppifacebgpread.go`, `vppifacebgpcheck.go`, `vppifacebgp_test.go` - `bgpScenarios` and `bgpLab` run per-scenario real VPP v26.06 + FRR 10.7.1 Docker labs with `cable0` (`tap2`), `cable0.100`, writable `/proc/sys/net`, and `ZE_VPP_IFACE_SCENARIO` selection

**Behavior to preserve:**
- Every existing `vpp-iface` scenario and its `ZE_VPP_IFACE_SCENARIO` selection behavior.
- Every other verdict of `ze:backend` in `internal/component/config/backend_gate.go` and `ze-iface-conf.yang`.
- Unprivileged container execution (`TestBGPLabContainers` enforces no `--privileged` flag and exact AppArmor/sysctl arguments).

**Behavior to change:**
- Add the `vpp-slaac-tap` scenario to `bgpScenarios` in `internal/le/test/deployment/` to perform the controlled two-phase VPP v26.06 measurement (parent port TAP, VLAN 100 TAP, independent FRR transmit + VPP receive + sysctl readback, and same-container kernel control on parent + VLAN 100).
- Update `docs/research/vpp-deployment-reference.md`, `docs/features/interfaces.md`, and `docs/architecture/testing/interop.md` with the recorded real-VPP v26.06 evidence.
- Only if the measurement is positive (AC-5): expand `## Subsystems changed` and remove `ze:backend "kernel"` from `autoconf` and `accept-ra` in `internal/component/iface/yang/ze-iface-conf.yang` and invert the three `test/parse/iface-vpp-rejects-ipv6-*.ci` fixtures.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Real VPP v26.06 + FRR scenario table | `internal/le/test/deployment/vppifacebgp.go` `bgpScenarios`, `selectVPPIfaceScenarios`, `proveBGPScenarios` | Runs isolated real-VPP v26.06 + FRR 10.7.1 Docker scenarios selected by `ZE_VPP_IFACE_SCENARIO` | Extends: adds the `vpp-slaac-tap` scenario to `bgpScenarios` instead of creating a new QEMU harness or `test/qemu/` tree |
| Per-scenario VPP + FRR lab topology | `internal/le/test/deployment/vppifacebgplab.go` `bgpLab`, `startLab`, `connect`, `moveCable`, `router` | Boots VPP v26.06 with `cable0` (`tap2`) and `cable0.100` wired to FRR, writable `/proc/sys/net` via `ze-lab-net-sysctl`, and Ze daemon control | Extends: reuses `bgpLab` directly, adding a control veth pair (`ctl0`/`ctl1` + VLAN 100) between FRR and `l.ze` for the AC-3 kernel control |
| FRR RA sender configuration | `internal/le/test/deployment/vppifacebgpconfig.go` `bgpFRRConfig`, `bgpScenario.frr` | Configures FRR to advertise `2001:db8:77::/64` RAs every 3 s on `cable0` and appends per-scenario FRR lines from `one.frr` | Extends: supplies `one.frr` with distinct SLAAC prefixes on `cable0`, `cable0.100`, `ctl0`, and `ctl0.100` |
| VPP and Linux readback helpers | `internal/le/test/deployment/vppifacebgpread.go` `decodeLinuxLinks`, `vppifacebgpproofs.go` `advertised` | Parses `ip -j addr show` and checks VPP `show errors` for `"router advertisements received"` | Extends: adds exact counter parsing for VPP RAs, `/proc/net/snmp6` `Icmp6InRouterAdvertisements`, sysctl readback, and prefix-scoped SLAAC address detection |
| YANG backend feature gate | `internal/component/config/backend_gate.go` `walkBackendFeaturesTree`, `internal/component/iface/yang/ze-iface-conf.yang` `autoconf`/`accept-ra` | Refuses `autoconf` and `accept-ra` under `backend vpp` | Does not apply under AC-6 (gate stays intact with real-VPP v26.06 evidence); modified only if AC-5 triggers on a positive measurement |
| Host-side tap SLAAC guard | `internal/component/iface/host_side_settings.go` `hostSideSettings.write` | Writes `accept_ra=0` and `autoconf=0` onto each LCP TAP Ze creates | Does not apply as a product change: the measurement explicitly writes `accept_ra=2` and `autoconf=1` after Ze setup so the test measures VPP's dataplane delivery rather than Ze's sysctl guard |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/testing/interop.md` | Design decisions | `internal/le/test/deployment` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | `vpp-slaac-tap` runs under `proveBGPScenario` with `KernelCapabilitiesNone()`, requiring no unrelated kernel features (such as SRv6 or IPsec) |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/le/test/deployment` | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | Historical ExaBGP 4.2 api-flow comparison is untouched; this spec adds only a `vpp-iface` real-VPP scenario |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/le/test/deployment` | "Repair the scoped VPN helper startup race in spec #4." | agrees | VPN helper startup is untouched; this spec adds only a `vpp-iface` real-VPP scenario |
| `docs/architecture/testing/interop.md` | The Docker host kernel check | `internal/le/test/deployment` | "Eleven more `vpp-iface` scenarios run after those, each with a VPP of its own." | agrees | Extends the `bgpScenarios` table with `vpp-slaac-tap` and updates the scenario count and table on `docs/architecture/testing/interop.md` |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/README.md` | "Publish development documentation under `release/master/`" | agrees | Website release paths are untouched; this spec only updates in-repo docs and adds a deployment scenario |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/README.md` | "Use the feature catalogue for discovery, a primary operator guide for instructions" | agrees | Feature catalogue and guide hierarchy are untouched; operator guidance stays in `docs/features/interfaces.md` |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/README.md` | "Validate rendered examples using the checkout's daemon and the CLI parser for laptop profiles." | agrees | No rendered config examples are added or modified |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/README.md` | "For Codex CLI, use the in-process adapter and verified reads." | agrees | Codex CLI hooks are untouched |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/README.md` | "`le` and `ze` are separate programs, and `le` contains no tool that loads Ze." | agrees | `vpp-slaac-tap` cross-compiles and executes the standalone `ze` daemon inside the container via `bgpLab.startZe`, never loading Ze in-process in `le` |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/README.md` | "`le` hands the building of an appliance image to `ze-host`." | agrees | No appliance image builder is added or modified; the measurement runs in Docker via `vpp-iface` |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | The measurement verifies the exact premise behind `ze:backend "kernel"` on `autoconf` and `accept-ra` and preserves the gate under AC-6 |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | Config mismatch handling is untouched under AC-6 |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set`" | agrees | Firewall verifier annotations are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | Scenario config uses `interface { backend vpp; }` and `fib { vpp { } }` |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | BGP export policy is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets`" | agrees | Policy chain syntax is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps" | agrees | Built-in BGP engine steps are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address)" | agrees | Export chain next-hop folding is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "Egress-only next-hop modes (`self`, `unchanged`, `auto`), whether written as built-in" | agrees | Policy statement next-hop handling is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | Trailing `next-hop:auto` is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "Every automatic filter-chain member Ze inserts" | agrees | Implied filter display is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "Ze always starts. The configuration of one service never makes `ze start` exit" | agrees | Daemon startup behavior is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel" | agrees | Start-time mismatch behavior is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | Essential-service boot handling is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | Plugin mandatory declarations are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "When a plugin whose `mandatory` value is `yes` fails at boot" | agrees | Management-plane boot recovery is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30 above." | agrees | Plugin failure handling is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | BGP reactor locking is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "The two reactor commands that write to a peer's session under the reactor lock" | agrees | BGP reactor write locking is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "An incomplete BGP peer definition, an undecodable peer family" | agrees | BGP peer validation is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "An accepted configuration commit retries every BGP neighbour" | agrees | BGP commit retry is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Firewall schema is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | MPLS FIB architecture is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Built-in authz profiles are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "A BGP prefix-list entry may name an address group (`policy address-group`)" | agrees | Prefix-list address groups are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "Ze accepts by default a second BGP session whose neighbor presents a router-id" | agrees | Shared router-id default is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "Ze never starts with a policy route (`policy route`) left out" | agrees | Policy route rescue is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration start path" | agrees | Config rescue path is untouched |
| `docs/research/vpp-deployment-reference.md` | Facts | real VPP v26.06 RA delivery | "VPP v26.06 keeps the multicast router advertisements that a port with a Linux Control Plane pair receives. It counts them (`ip6-icmp-input`, "router advertisements received"), and the Linux device of the port receives none." | agrees | This spec strengthens that parent-only observation into a controlled measurement with `accept_ra=2`/`autoconf=1`, VLAN 100 coverage, and a same-container kernel control |
| `ai/doors/system.md` | The core knows nothing, and everything registers | `internal/le/test/deployment` | "Shipped `ze` never links `internal/le` or `internal/test/fixture/...`." | agrees | All new harness code stays inside `internal/le/test/deployment`, preserving `TestNormalZeLinksNoInternalLe` |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `ZE_VPP_IFACE_SCENARIO=vpp-slaac-tap ./le test deployment vpp-iface` starts
  `bgpLab` with real VPP v26.06 (`ze-vpp-deployment:latest`), Ze, and FRR 10.7.1.
- FRR transmits IPv6 Router Advertisements on `ff02::1` over four links:
  `cable0` (`2001:db8:a1::/64`), `cable0.100` (`2001:db8:a2::/64`),
  `ctl0` (`2001:db8:a3::/64`), and `ctl0.100` (`2001:db8:a4::/64`).

### Transformation Path
1. **Phase A (VPP LCP taps alone in `l.ze`):** `ctl1` and `ctl1.100` stay
   administratively down so no kernel control link receives RAs during Phase A.
   Ze brings up VPP `port0` (`tap2`) and VLAN `port0.100` (`tap2.100`) with LCP
   taps `port0` and `port0.100`.
2. The scenario explicitly writes `accept_ra=2` and `autoconf=1` on `port0`
   and `port0.100`, and reads both sysctls back from `/proc/sys/net/ipv6/conf/`.
3. FRR sends periodic RAs (`ra-interval 3`) on `cable0` and `cable0.100`. The
   scenario verifies FRR transmitted RAs on both interfaces and VPP received
   ICMPv6 RA frames on both `tap2` and `tap2.100` (`show errors` `"router
   advertisements received"` counter and VPP packet trace).
4. Over an observation window of multiple RA intervals, the scenario reads
   `/proc/net/snmp6` (`Icmp6InRouterAdvertisements`), `ip -j -6 addr show` for
   `port0` and `port0.100`, and re-verifies `accept_ra=2` and `autoconf=1`
   stayed intact.
5. **Phase B (Same-container kernel control in `l.ze`):** The scenario brings
   `ctl1` and `ctl1.100` up in the exact same `l.ze` container, writes
   `accept_ra=2` and `autoconf=1` on both, reads both sysctls back, and waits
   for Linux `addrconf` to learn a SLAAC address in `2001:db8:a3::/64` on `ctl1`
   and in `2001:db8:a4::/64` on `ctl1.100`, while confirming
   `Icmp6InRouterAdvertisements` rises above 0.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| FRR ↔ VPP (`cable0` / `cable0.100` ↔ `tap2` / `tap2.100`) | TAP cable moved to FRR container; FRR transmits RAs on `ff02::1` | Yes, via FRR RA interface counters and VPP `show errors` / packet trace |
| VPP ↔ Linux TAP (`tap2` / `tap2.100` ↔ `port0` / `port0.100`) | Real VPP v26.06 `linux_cp_plugin.so` + `linux_nl_plugin.so` + `tap_plugin.so` | Measured by Phase A of `vpp-slaac-tap` |
| FRR ↔ Linux kernel control (`ctl0` / `ctl0.100` ↔ `ctl1` / `ctl1.100`) | Direct Linux veth pair in the same `l.ze` container | Measured by Phase B of `vpp-slaac-tap` |

### Changed-Wire Census

No protocol wire format, RPC payload, CLI output schema, or config syntax
changes in this spec: `vpp-slaac-tap` only adds a deployment measurement
scenario inside `internal/le/test/deployment` using existing GoVPP messages,
existing FRR RA configuration syntax, and existing Linux procfs/netlink
readback.

**Search evidence:** Inspected `internal/le/test/deployment/vppifacebgp*.go`,
`internal/component/iface/host_side_settings.go`,
`internal/component/iface/config_sysctl.go`, and
`internal/component/iface/yang/ze-iface-conf.yang` (known positive controls:
`bgpFRRConfig` RA stanza in `vppifacebgpconfig.go`, `hostSideLeaves` in
`host_side_settings.go`, and `leaf autoconf`/`leaf accept-ra` in
`ze-iface-conf.yang`). No wire message or schema changes under the measurement
and AC-6 path.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| none (no wire format changed) | writer | `internal/le/test/deployment/vppifacebgpconfig.go` `bgpFRRConfig` | Existing FRR RA sender config; `vpp-slaac-tap` appends standard FRR `ipv6 nd prefix` lines via `bgpScenario.frr` | Preserve: standard RFC 4861 RA frames on `ff02::1`, unchanged |
| none (no wire format changed) | reader | `internal/le/test/deployment/vppifacebgpread.go` `decodeLinuxLinks` | Reads Linux `ip -j addr show` JSON and `/proc/net/snmp6` | Preserve: existing readback path, no wire or schema change |

### Integration Points
- `bgpScenarios` (`internal/le/test/deployment/vppifacebgp.go`) - registers
  `vpp-slaac-tap` for `ZE_VPP_IFACE_SCENARIO=vpp-slaac-tap ./le test deployment vpp-iface`.
- `TestEveryBGPScenarioIsComplete` and `TestBGPLabContainers`
  (`internal/le/test/deployment/vppifacebgp_test.go`) - automatically validate
  container security, AppArmor/sysctl setup, and scenario metadata for every
  entry in `bgpScenarios`.
- `walkBackendFeaturesTree` (`internal/component/config/backend_gate.go`) -
  retains `ze:backend "kernel"` under AC-6 (or reversed under AC-5).

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Scenario drives real VPP v26.06 via Ze's normal config apply and reads Linux TAP state via procfs/netlink and VPP state via `vppctl` |
| No unintended coupling (components stay isolated) | Yes | Code lives solely in `internal/le/test/deployment`; shipped `ze` imports nothing from `internal/le` (`TestNormalZeLinksNoInternalLe`) |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `bgpLab`, `bgpScenarios`, `interoplab.NetSysctlWriteArguments`, and `decodeLinuxLinks` |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Deployment test harness; no packet-forwarding hot path in Go |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | No new `le` command or core switch; `vpp-slaac-tap` joins the existing `bgpScenarios` slice discovered by `selectVPPIfaceScenarios` |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Checked `internal/le/test/deployment/actions.go`, `vppiface.go`, `vppifacebgp.go`, and `vppifacebgp_test.go`: scenario selection and tests iterate `bgpScenarios` dynamically with no second list |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Real VPP v26.06 (`ze-vpp-deployment:latest`) and FRR 10.7.1 run cleanly on `Rex Claude` via `ZE_VPP_IFACE_SCENARIO=vpp-slaac-tap ./le test deployment vpp-iface` | `bgpScenarios` already ran on `ze-vpp-deployment:latest` on 2026-12-24 (`docs/research/vpp-deployment-reference.md`) and `Rex Claude` is reachable with 4 free job slots | Measurement cannot execute on `Rex Claude` and spec stays open | Ran `ZE_VPP_IFACE_SCENARIO=vpp-slaac-tap ./le test deployment vpp-iface` on `Rex Claude` at commit `518d62a451` against `ze-vpp-deployment:latest` (`sha256:a0b1d0b9bf56ab1a5e54f2f20fb24aa65e390e90d60c93e98f2ad53a15bd3d57`): `interop: [1/1] vpp-slaac-tap: pass (27s)` | confirmed |
| A-2 | A negative result is trustworthy: no address appeared because RAs never reached the TAP, not because FRR was silent, VPP dropped them before `ip6-icmp-input`, or `accept_ra`/`autoconf` remained 0 | Phase A asserts FRR transmitted RAs on both `cable0` and `cable0.100`, VPP counted/traced RAs on both `tap2` and `tap2.100`, and both sysctl keys read back `2` and `1` before and after the observation window | A negative result proves nothing and the gate stays unevidenced | Phase A on `Rex Claude` recorded `frr_out_ra=13->17` (with `vtysh show ipv6 nd ra-interfaces` active on `cable0` and `cable0.100`), `vpp_ra=1->5`, `tap2_100_rx=4->9`, `linux_in_ra=0->0`, and `accept_ra=2`, `autoconf=1`, `disable_ipv6=0` verified before and after the window on both `port0` and `port0.100` | confirmed |
| A-3 | The container's kernel and `all.forwarding` state allow Linux SLAAC when RAs actually arrive at a device with `accept_ra=2` and `autoconf=1` | Linux `addrconf` accepts RAs while forwarding when `accept_ra=2` (`docs/architecture/iface/management.md`) | A negative result in Phase A would reflect container kernel configuration rather than VPP | Phase B in the exact same `l.ze` container (`all.forwarding=0`) recorded `linux_in_ra=0->7`, `ctl1=2001:db8:a3:0:bcad:beff:fef2:70b6/64`, and `ctl1.100=2001:db8:a4:0:bcad:beff:fef2:70b6/64` | confirmed |
| A-4 | The VLAN sub-interface (`port0.100`) may or may not behave identically to the parent port (`port0`) | `lcp-auto-subint` creates a Linux VLAN device on top of the parent TAP (`lcp_interface.c`) | Parent and VLAN could disagree and need separate verdicts | Phase A and Phase B confirmed identical behavior on parent and VLAN: VPP received traffic on `tap2.100` (`tap2_100_rx=4->9`), yet neither `port0` nor `port0.100` learned any SLAAC address (retaining only static `2001:db8:77::1/64`, `2001:db8:79::1/64`, and link-local `fe80::fe:fcff:feea:6a84/64`) | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | False negative from silent FRR, wrong sysctl, or kernel forwarding | Kernel control `ctl1`/`ctl1.100` fails to learn SLAAC addresses, or VPP `show errors` RA count stays 0 | Fail the scenario whenever FRR RA transmit, VPP RA receive, sysctl readback (`2`/`1`), or kernel control SLAAC fails (AC-2, AC-3) |
| R-2 | Ze's `hostSideSettings.write` overwrites `accept_ra`/`autoconf` back to 0 during Phase A | Post-window sysctl readback sees `0` instead of `2`/`1` | Write sysctls after Ze's initial apply settles (with no further commits), and re-read sysctls both before and after the observation window |
| R-3 | Docker daemon or `ze-vpp-deployment:latest` image absent on a developer machine (macOS) | `vpp-iface` refuses/skips on host without Docker or image | Run the real measurement on `Rex Claude` via git bundle + temporary detached checkout (`ai/owner/machines.md`), and verify unit tests locally on macOS |
| R-4 | A positive result reverses the gate and is left unapplied | Phase A observes a SLAAC address in `2001:db8:a1::/64` or `2001:db8:a2::/64` on `port0` or `port0.100` | Execute AC-5: expand `## Subsystems changed`, re-judge, remove `ze:backend "kernel"` on both leaves, and update `test/parse/` and `docs/features/interfaces.md` |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Under AC-6, only a deployment test scenario and documentation change; no shipped `ze` behavior changes. A false negative would leave a valid refusal gate in place unnecessarily; a false positive (AC-5) would remove the gate and silently accept non-working SLAAC config on VPP |
| How is it reverted? | Single commit revert |
| Who else touches this path? | `internal/le/test/deployment/vppifacebgp*.go` (real-VPP scenarios); `spec-dataplane-seams-4-control-packet-rx.md` owns any future VPP multicast control-packet RX changes |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ZE_VPP_IFACE_SCENARIO=vpp-slaac-tap ./le test deployment vpp-iface` | → | `selectVPPIfaceScenarios` → `proveBGPScenario` → `(*bgpLab).proveSLAACTap` | `TestVPPIfaceSelectionIncludesSLAACTap`, `TestEveryBGPScenarioIsComplete`, `TestBGPLabContainers`, and live `ZE_VPP_IFACE_SCENARIO=vpp-slaac-tap ./le test deployment vpp-iface` on `Rex Claude` |
| FRR Router Advertisements on `cable0` (`2001:db8:a1::/64`) and `cable0.100` (`2001:db8:a2::/64`) with `accept_ra=2`, `autoconf=1` | → | Real VPP v26.06 LCP tap (`port0`, `port0.100`) and same-container kernel control (`ctl1`, `ctl1.100`) | `ZE_VPP_IFACE_SCENARIO=vpp-slaac-tap ./le test deployment vpp-iface` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Real VPP v26.06 owns `tap2` paired to LCP TAP `port0`, `accept_ra=2` and `autoconf=1` are active on `port0`, and FRR advertises `2001:db8:a1::/64` RAs on `cable0` | The scenario records the exact VPP RA counter, Linux `Icmp6InRouterAdvertisements` counter, and `port0` IPv6 addresses after multiple RA intervals, producing an unambiguous parent-port verdict | Static configured address (`2001:db8:77::1/64`) and link-local `fe80::/64` remain permitted on `port0` because Ze configures the static address and Linux assigns link-local automatically |
| AC-2 | Phase A before and after the observation window | The scenario independently asserts that FRR sent RAs on `cable0` and `cable0.100`, that VPP counted received RAs (`ip6-icmp-input`, `"router advertisements received"` > 0) and traced RA reception on both `tap2` and `tap2.100`, and that `accept_ra=2` and `autoconf=1` read back on both `port0` and `port0.100` | No survivor permitted: failure of any sender, VPP-receive, or sysctl readback check fails the run rather than recording a negative |
| AC-3 | Phase B in the exact same `l.ze` container with direct kernel veth `ctl1` and VLAN `ctl1.100`, `accept_ra=2` and `autoconf=1`, and FRR advertising `2001:db8:a3::/64` on `ctl0` and `2001:db8:a4::/64` on `ctl0.100` | `Icmp6InRouterAdvertisements` rises above 0, `ctl1` learns a global SLAAC address inside `2001:db8:a3::/64`, and `ctl1.100` learns a global SLAAC address inside `2001:db8:a4::/64` | Link-local `fe80::/64` remains permitted alongside the learned global SLAAC address because Linux assigns link-local on interface up |
| AC-4 | Real VPP v26.06 VLAN sub-interface `tap2.100` paired to `port0.100` with `accept_ra=2` and `autoconf=1` and FRR advertising `2001:db8:a2::/64` RAs on `cable0.100` | The scenario records the exact `port0.100` IPv6 addresses and VPP VLAN RA trace evidence beside the parent port's verdict | Static configured address (`2001:db8:79::1/64`) and link-local `fe80::/64` remain permitted on `port0.100` because Ze configures the static address and Linux assigns link-local automatically |
| AC-5 | Live measurement shows a SLAAC address DOES appear on `port0` or `port0.100` | Expand `## Subsystems changed`, re-judge, remove `ze:backend "kernel"` from `autoconf` and `accept-ra` in `ze-iface-conf.yang`, rewrite the three `test/parse/iface-vpp-rejects-ipv6-*.ci` fixtures to pin acceptance, and update `docs/features/interfaces.md` | None for the reversed leaves; unrelated `ze:backend "kernel"` annotations (such as `dhcp`, `dhcpv6`, `router-advertisement`) remain untouched because this measurement tests only `autoconf` and `accept-ra` |
| AC-6 | Live measurement shows NO SLAAC address appears on `port0` or `port0.100` and `Icmp6InRouterAdvertisements` stays 0 during Phase A while Phase B kernel control succeeds on both `ctl1` and `ctl1.100` | The `ze:backend "kernel"` gate on `autoconf` and `accept-ra` stays unchanged, and the verbatim real-VPP v26.06 measurement (parent, VLAN, sysctl readback, VPP/Linux counters, and kernel control addresses) is recorded in `docs/research/vpp-deployment-reference.md` (`## Facts`), `docs/features/interfaces.md`, and `docs/architecture/testing/interop.md` | Existing refusal gate (`ze-iface-conf.yang`, `TestBackendGateIPv6Autoconf`, and the three `test/parse/iface-vpp-rejects-ipv6-*.ci` fixtures) remains intact because the premise is proven |
| AC-7 | Host lacks Docker, `ze-vpp-deployment:latest`, or required runtime prerequisites | `./le test deployment vpp-iface` refuses/skips cleanly through its existing preflight without fabricating a pass; unit tests for the new parsers and scenario registration still run and pass on macOS and Linux | Unit tests pass on hosts without Docker because they exercise pure parsers and scenario metadata |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Enables `ipv6 autoconf true` or `ipv6 accept-ra 2` under `interface { backend vpp; }` | Config verify (`walkBackendFeaturesTree`) either rejects with proven VPP v26.06 evidence (AC-6) or accepts if VPP delivers RAs to the LCP tap (AC-5) | `TestBackendGateIPv6Autoconf`, `test/parse/iface-vpp-rejects-ipv6-*.ci`, and `ZE_VPP_IFACE_SCENARIO=vpp-slaac-tap ./le test deployment vpp-iface` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestParseVPPRACount` | Parses VPP `show errors` output for `"router advertisements received"`, rejecting missing or non-numeric lines | passed |
| `TestParseSNMP6Counter` | Parses `/proc/net/snmp6` for `Icmp6InRouterAdvertisements`, rejecting malformed or absent lines | passed |
| `TestParseVPPInterfaceRxPackets` | Parses VPP `show interface` `rx packets` counters for `tap2.100`, rejecting missing or non-numeric lines | passed |
| `TestLinuxLinkAddrInPrefix` | Detects a global IPv6 address inside an advertised `/64` prefix on a decoded `linuxLink` while ignoring static and link-local addresses | passed |
| `TestVPPIfaceSelectionIncludesSLAACTap` | Confirms `selectVPPIfaceScenarios("vpp-slaac-tap")` selects only `vpp-slaac-tap` and `TestEveryBGPScenarioIsComplete` + `TestBGPLabContainers` pass for it | passed |
| `TestBackendGateIPv6Autoconf` | Existing unit test in `internal/component/config/backend_gate_test.go` pinning gate verdicts | exists |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `accept-ra` (sysctl readback & YANG leaf) | 0-2 | 2 | N/A | 3 |
| `Icmp6InRouterAdvertisements` / VPP RA count | >= 0 | 0 (Phase A Linux) / >= 1 (Phase A VPP, Phase B Linux) | negative string rejected by parser | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `iface-vpp-rejects-ipv6-autoconf.ci` | `test/parse/iface-vpp-rejects-ipv6-autoconf.ci` | `ipv6 autoconf true` under `backend vpp` | exists (retained under AC-6; inverted under AC-5) |
| `iface-vpp-rejects-ipv6-accept-ra.ci` | `test/parse/iface-vpp-rejects-ipv6-accept-ra.ci` | `ipv6 accept-ra 2` under `backend vpp` | exists (retained under AC-6; inverted under AC-5) |
| `iface-vpp-rejects-ipv6-autoconf-vlan.ci` | `test/parse/iface-vpp-rejects-ipv6-autoconf-vlan.ci` | VLAN unit `ipv6 autoconf true` under `backend vpp` | exists (retained under AC-6; inverted under AC-5) |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `vpp-slaac-tap` | `internal/le/test/deployment` (`./le test deployment vpp-iface`) | FRR 10.7.1 + real VPP v26.06 (`ze-vpp-deployment:latest`) | Whether VPP v26.06 delivers IPv6 Router Advertisements to parent and VLAN LCP taps with `accept_ra=2`, `autoconf=1`, beside a same-container kernel control | passed |

## Subsystems changed
- `internal/le/test/deployment` - add the `vpp-slaac-tap` scenario (`bgpScenarios` entry, `proveSLAACTap` two-phase measurement for parent port TAP, VLAN 100 TAP, and same-container kernel control, plus pure parser and scenario-table unit tests). If the live measurement triggers AC-5, a follow-up design revision expands this list to `internal/component/iface/yang` and `internal/component/config` before editing the gate.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | Measurement-only under AC-6; existing `autoconf`/`accept-ra` leaves in `internal/component/iface/yang/ze-iface-conf.yang` change only if AC-5 triggers |
| YANG validation constraints | No | Existing `range "0..2"` and `type boolean` stay unchanged |
| YANG custom validators | No | `walkBackendFeaturesTree` stays unchanged under AC-6 |
| CLI commands/flags | No | Uses existing `ZE_VPP_IFACE_SCENARIO=vpp-slaac-tap ./le test deployment vpp-iface` |
| CLI grammar (keyword before value) | N-A | No new CLI verb or option |
| Editor autocomplete | No | No new config leaf or command |
| Functional test for new RPC/API | No | No new RPC or API; existing three `test/parse/iface-vpp-rejects-ipv6-*.ci` fixtures stay verified |
| Pipe completeness | N-A | Uses existing `vpp-iface` `ShapeDoc` report |
| Env var registration | No | Uses existing registered `ZE_VPP_IFACE_SCENARIO` (`VPPIfaceScenarioKey`) |
| Doctor check for runtime dependencies | No | No new runtime dependency in `ze`; deployment test reuses existing `vpp-iface` Docker/image preflight |
| Doctor code per problem class | No | No new diagnostic or refusal class in `ze` |
| Prometheus counters/metrics | No | No new Prometheus series |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not a BGP address family |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | `features/` unchanged under AC-6; VPP remains post-release Experimental |
| 2 | Config syntax changed? | No | Config syntax unchanged |
| 3 | CLI command added/changed? | No | Existing `./le test deployment vpp-iface` unchanged |
| 4 | API/RPC added/changed? | No | No RPC or API change |
| 5 | Plugin added/changed? | No | No plugin registration change |
| 6 | Has a user guide page? | Yes | `docs/features/interfaces.md` ("Receiving advertisements needs the kernel backend": cite the parent + VLAN + kernel-control real-VPP v26.06 measurement under AC-6, or remove restriction under AC-5) |
| 7 | Wire format changed? | No | No wire format change |
| 8 | Plugin SDK/protocol changed? | No | No SDK or process-protocol change |
| 9 | RFC behavior implemented, changed, or newly proven? | No | `standards/rfc/short/rfc4862.md` RFC4862-5.5-2 already records the VPP gap; updated only if AC-5 reverses it |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/interop.md` (add `vpp-slaac-tap` to the `vpp-iface` scenarios table and update scenario count) |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | No comparison page changes |
| 12 | Internal architecture changed? | Yes | `docs/research/vpp-deployment-reference.md` (update/add verified `## Facts` row with exact parent, VLAN, sysctl, and kernel-control counts from real VPP v26.06) |
| 13 | Route metadata keys added/changed? | No | No route metadata change |
| 14 | Prometheus counters added/changed? | No | No metric change |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | No registration change |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `./le doc pages list path internal/le/test/deployment` lists `docs/architecture/testing/interop.md` (updated here), `docs/functional-tests.md` (unaffected: describes the top-level `vpp-iface` command, not individual `bgpScenarios` names), and `website/labs/{index,l2tp-interop,vpp-dataplane}/index.html` (unaffected: anchored to `actions.go`, `gokrazyl2tp.go`, and `vppevidence*.go`, none of which change) |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Re-checked `docs/features/interfaces.md` lines 1391-1414 and `docs/architecture/testing/interop.md` lines 1873-1910 |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `none: ./le doc pages list path internal/le/test/deployment (0 features)` | VPP SLAAC gate stays unchanged under AC-6; if AC-5 triggers, re-evaluate | N-A |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/features/interfaces.md` | Section "Receiving advertisements needs the kernel backend" should state the measured parent + VLAN + kernel-control real-VPP v26.06 proof (or be removed under AC-5) | Phase 3 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `none: grep -ril "autoconf\|accept-ra\|vpp-slaac" website/ returned no page asserting VPP SLAAC; website/labs/vpp-dataplane/index.html links vppevidence.go only` | Unaffected | N-A |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `none: grep -i "slaac\|accept-ra\|autoconf" docs/comparison.md website/compare/nos.md` | Unaffected | N-A |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `docs/features/interfaces.md` follow-on if wiki mirrors it | Updated by wiki sync if needed | wiki sync |

## Design presentation

### What changes

Adds a reproducible real-VPP v26.06 deployment scenario (`vpp-slaac-tap`) to
`internal/le/test/deployment/vppifacebgp.go` (run via
`ZE_VPP_IFACE_SCENARIO=vpp-slaac-tap ./le test deployment vpp-iface`) that
directly measures IPv6 Router Advertisement delivery to Linux Control Plane
taps on both a parent port (`port0`) and a VLAN 100 sub-interface (`port0.100`)
with `accept_ra=2` and `autoconf=1` enabled, proves FRR transmitted RAs and VPP
received them on both links, and proves a direct kernel veth + VLAN control
(`ctl1`, `ctl1.100`) in the exact same container learns SLAAC addresses from the
same FRR daemon. Runs the scenario live against real VPP v26.06 on `Rex Claude`
and records the measured evidence (AC-6) or reverses the gate (AC-5).

### Before and after

1. **Before:** `spec-vpp-slaac-tap-premise.md` had no automated parent + VLAN +
   kernel-control measurement on real VPP v26.06; the only VPP v26.06 data point
   was parent-port `Icmp6InRouterAdvertisements=0` with Ze's `accept_ra=0`,
   `autoconf=0` guard active.
   **After:** `ZE_VPP_IFACE_SCENARIO=vpp-slaac-tap ./le test deployment vpp-iface`
   runs both Phase A (VPP parent `port0` + VLAN `port0.100` with `accept_ra=2`,
   `autoconf=1`) and Phase B (same-container kernel controls `ctl1` + `ctl1.100`
   learning global SLAAC addresses in `2001:db8:a3::/64` and `2001:db8:a4::/64`),
   and `docs/research/vpp-deployment-reference.md` + `docs/features/interfaces.md`
   record the measured result.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Build a new `test/qemu/` tree and gokrazy appliance QEMU image just for SLAAC | Duplicates the real VPP v26.06 + FRR 10.7.1 + LCP TAP harness that already exists and runs in seconds in `internal/le/test/deployment/vppifacebgp.go` (`ai/rules/no-layering.md`) |
| Rely on static source reading of `third_party/vpp-linux-cp/src/lcp_interface.c` or the 2026-12-24 parent-only `bgp-named-netns` observation | Source reading is not runtime evidence (`ai/rules/evidence.md`), and `bgp-named-netns` left `accept_ra=0`/`autoconf=0`, skipped VLAN 100, and had no kernel control |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| - | none | All choices are settled by `docs/architecture/testing/interop.md`, `ai/rules/no-layering.md`, and the spec's existing AC-1..AC-7 contract | none |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- add pure parser helpers and register
   `vpp-slaac-tap` in `bgpScenarios` with failing unit tests first
   - Tests: `TestParseVPPRACount`, `TestParseSNMP6Counter`,
     `TestLinuxLinkHasAddrInPrefix`, `TestVPPIfaceSelectionIncludesSLAACTap`,
     `TestEveryBGPScenarioIsComplete`, `TestBGPLabContainers`
   - Verify: unit tests fail before implementation and pass after wiring
2. **Phase: Two-phase real-VPP v26.06 measurement (`proveSLAACTap`)** --
   implement Phase A (parent `port0` + VLAN `port0.100`, explicit `accept_ra=2`
   and `autoconf=1` write + readback, FRR RA transmit check, VPP RA counter +
   trace on `tap2` and `tap2.100`, Linux `Icmp6InRouterAdvertisements` + address
   check) and Phase B (same-container kernel controls `ctl1` + `ctl1.100`
   learning SLAAC addresses in `2001:db8:a3::/64` and `2001:db8:a4::/64`)
   - Tests: unit tests locally on Mac, then commit and run
     `ZE_VPP_IFACE_SCENARIO=vpp-slaac-tap ./le test deployment vpp-iface` on
     `Rex Claude` in a detached temporary checkout (`ai/owner/machines.md`)
   - Verify: live real-VPP v26.06 run completes with verbatim measured counts
     and addresses for both phases
3. **Phase: Record the verdict and update docs (AC-6 or AC-5)** -- update
   `docs/research/vpp-deployment-reference.md` (`## Facts`),
   `docs/features/interfaces.md`, and `docs/architecture/testing/interop.md`
   with the exact measured evidence (or execute AC-5 reversal if positive), then
   run `/ze-close`

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | AC-1 through AC-7 all have concrete code, unit tests, and live real-VPP v26.06 run output |
| Correctness | Phase A verifies FRR transmit, VPP receive on both parent and VLAN, and `accept_ra=2`/`autoconf=1` readback before AND after the observation window; Phase B verifies both `ctl1` and `ctl1.100` learn SLAAC addresses in the exact same container |
| Naming | Scenario name is `vpp-slaac-tap` with no numeric prefix |
| Data flow | Measurement inspects actual Linux IPv6 addresses and `Icmp6InRouterAdvertisements` alongside VPP's `show errors` and packet trace |
| Rule: `ai/rules/evidence.md` | Verdict comes from a live real-VPP v26.06 run on `Rex Claude`, quoted verbatim |
| Rule: `ai/rules/interop-and-goal-validation.md` | Phase B kernel control proves the RA sender and kernel SLAAC stack work end to end in the same container, eliminating silent false negatives |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| `vpp-slaac-tap` scenario and unit tests | `./le test unit pkg path internal/le/test/deployment/` passes |
| Live real-VPP v26.06 measurement on `Rex Claude` | `ZE_VPP_IFACE_SCENARIO=vpp-slaac-tap ./le test deployment vpp-iface` PASS with quoted parent, VLAN, sysctl, VPP, Linux, and kernel-control readings |
| Updated architecture and feature docs | `docs/research/vpp-deployment-reference.md`, `docs/features/interfaces.md`, and `docs/architecture/testing/interop.md` carry the verified measurement and source anchors |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Unprivileged containers | `TestBGPLabContainers` proves `vpp-slaac-tap` uses no `--privileged` container and keeps exact AppArmor/sysctl confinement |
| Fail closed | Any failure in FRR RA transmit, VPP receive, sysctl write/readback, or kernel control fails the scenario and leaves `ze:backend "kernel"` intact |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Live VPP run fails or skips | Diagnose on `Rex Claude`; never treat SKIP or broken control as a negative result |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

Live real-VPP v26.06 measurement on `Rex Claude` at commit `518d62a451` against
image `ze-vpp-deployment:latest`
(`sha256:a0b1d0b9bf56ab1a5e54f2f20fb24aa65e390e90d60c93e98f2ad53a15bd3d57`)
confirmed AC-6: neither the parent port LCP tap (`port0`) nor its VLAN 100
sub-interface LCP tap (`port0.100`) receives IPv6 Router Advertisements or
learns a SLAAC address even with `accept_ra=2`, `autoconf=1`, and
`disable_ipv6=0` verified before and after the observation window, while direct
kernel interfaces (`ctl1`, `ctl1.100`) in the same `l.ze` container learn
global SLAAC addresses on both from the same FRR sender. The existing
`ze:backend "kernel"` gate on `autoconf` and `accept-ra` stands.

| Item | Verbatim live measurement (`Rex Claude`, commit `518d62a451`) |
|------|---------------------------------------------------------------|
| Command | `ZE_VPP_IFACE_SCENARIO=vpp-slaac-tap ./le test deployment vpp-iface` |
| Outcome | `interop: [1/1] vpp-slaac-tap: pass (27s)` |
| Phase A baseline | `vpp-slaac-tap Phase A baseline: all.forwarding=0 frr_out_ra=13 vpp_ra=1 tap2_100_rx=4 linux_in_ra=0` |
| Phase A FRR interfaces | `vpp-slaac-tap Phase A vtysh show ipv6 nd ra-interfaces:` (`cable0`, `cable0.100`) |
| Phase A sysctls | `accept_ra=2`, `autoconf=1`, `disable_ipv6=0` verified before and after the observation window on both `port0` and `port0.100` |
| Phase A measured | `vpp-slaac-tap: Phase A measured: all.forwarding=0 frr_out_ra=13->17 vpp_ra=1->5 tap2_100_rx=4->9 linux_in_ra=0->0 port0=[198.18.77.1/24(global), 2001:db8:77::1/64(global), fe80::fe:fcff:feea:6a84/64(link)] port0.100=[198.18.79.1/24(global), 2001:db8:79::1/64(global), fe80::fe:fcff:feea:6a84/64(link)]` |
| Phase B kernel control (same `l.ze` container, `all.forwarding=0`) | `vpp-slaac-tap: Phase B kernel control measured: linux_in_ra=0->7 ctl1=2001:db8:a3:0:bcad:beff:fef2:70b6/64 ctl1.100=2001:db8:a4:0:bcad:beff:fef2:70b6/64 port0=[198.18.77.1/24(global), 2001:db8:77::1/64(global), fe80::fe:fcff:feea:6a84/64(link)] port0.100=[198.18.79.1/24(global), 2001:db8:79::1/64(global), fe80::fe:fcff:feea:6a84/64(link)]` |

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Measure after the gate landed, not before | hold the gate until the measurement existed | Owner ruling, 2026-08-24. The parent spec's R-1 predicted the stall, and the gate removes a silent accept today on the reasoning that already governs three sibling containers |
| The spec may reverse its parent | treat the gate as settled | An annotation that refuses a working configuration is its own defect. The reversal is AC-5, written before the run, so a positive result cannot be quietly filed |
| Reuse `internal/le/test/deployment/vppifacebgp.go` (`bgpScenarios`) instead of building a new `test/qemu/` tree | Create a new gokrazy QEMU appliance scenario | `bgpScenarios` already boots real VPP v26.06 (`ze-vpp-deployment:latest`) + FRR 10.7.1 + LCP TAPs with writable `/proc/sys/net`, avoiding duplicated harness infrastructure |
| Place the AC-3 kernel control (`ctl1`, `ctl1.100`) in the exact same `l.ze` container, brought up in Phase B after Phase A | Put kernel control in a separate container or separate test | Same container guarantees identical Linux kernel, `all.forwarding`, FRR RA sender, and sysctl mechanics while keeping `Icmp6InRouterAdvertisements` isolated during Phase A |

## Known Limitations
- The spec measures VPP v26.06 (`ze-vpp-deployment:latest`) with upstream
  `linux_cp_plugin.so` and `linux_nl_plugin.so` over TAPv2 + VLAN 100. A
  different VPP version or a custom LCP plugin patch that punts `ff02::1`
  Router Advertisements could behave differently, and re-running
  `ZE_VPP_IFACE_SCENARIO=vpp-slaac-tap ./le test deployment vpp-iface` would
  immediately detect any change.

## RFC Documentation (Scope: protocol)

RFC 4862 governs the host that builds an address from a Router Advertisement, and
RFC 4861 governs the advertisement itself. Ze implements neither in this spec: it
measures whether the packets a conforming host needs reach the interface the
kernel owns. Under AC-5, the code that arranges delivery carries a comment naming
the RFC 4862 requirement the host cannot meet without the packets.

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4862 §5.5 (`RFC4862-5.5-2`) | Kernel backend supports `autoconf` and `accept-ra`; VPP backend refuses both via `ze:backend "kernel"` because VPP v26.06 LCP taps do not receive RAs | Explicit `sysctl` overrides on Linux hosts remain supported | `TestBackendGateIPv6Autoconf`, `test/parse/iface-vpp-rejects-ipv6-*.ci`, `vpp-slaac-tap` | `TestBackendGateIPv6Autoconf` (kernel backend accepted) |

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-7 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread (unit tests locally on Mac, live VPP v26.06 deployment scenario on `Rex Claude`). No agent runs any `./le verify` command
- [ ] Feature code integrated (`internal/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec
- [ ] **Commit B:** `remove plan/post-release/features/spec-vpp-slaac-tap-premise.md` only (commit A preserves the spec in history)

---

## Implementation Summary

### What Was Implemented
- Registered the `vpp-slaac-tap` scenario in `bgpScenarios` (`internal/le/test/deployment/vppifacebgp.go`) in commit `518d62a451`, selectable via `ZE_VPP_IFACE_SCENARIO=vpp-slaac-tap ./le test deployment vpp-iface`.
- Implemented the two-phase real-VPP v26.06 IPv6 Router Advertisement measurement in `internal/le/test/deployment/vppifacebgpslaac.go` (`proveSLAACTap`, `setupSLAACControlPeer`, `runSLAACPhaseA`, `runSLAACPhaseB`, `bgpSLAACFRRConfig`, and fail-closed parsers `parseVPPRACount`, `parseSNMP6Counter`, `parseVPPInterfaceRxPackets`, `linuxLinkAddrInPrefix`):
  - Phase A enables and verifies `accept_ra=2`, `autoconf=1`, `disable_ipv6=0` on both VPP parent LCP tap `port0` and VLAN 100 LCP tap `port0.100` before and after the observation window, requires FRR `Icmp6OutRouterAdvertisements` delta >= 4, VPP `ip6-icmp-input` `"router advertisements received"` delta >= 4, and `tap2.100` `rx packets` delta >= 2, captures `vtysh show ipv6 nd ra-interfaces` and `vppctl show trace`, and fails with `AC-5:` `&bgpUnmet` if Linux `Icmp6InRouterAdvertisements` rises or either LCP tap learns a SLAAC address.
  - Phase B brings up direct kernel controls `ctl1` and `ctl1.100` in the exact same `l.ze` container with `accept_ra=2`, `autoconf=1`, `disable_ipv6=0`, verifies Linux `Icmp6InRouterAdvertisements` rises and both devices learn global SLAAC addresses in `2001:db8:a3::/64` and `2001:db8:a4::/64`, and re-verifies `port0` and `port0.100` still hold zero SLAAC addresses.
- Added unit tests in `internal/le/test/deployment/vppifacebgpslaac_test.go` (`TestParseVPPRACount`, `TestParseSNMP6Counter`, `TestParseVPPInterfaceRxPackets`, `TestLinuxLinkAddrInPrefix`, `TestVPPIfaceSelectionIncludesSLAACTap`).
- Executed the live real-VPP v26.06 measurement on `Rex Claude` at commit `518d62a451` (`ZE_VPP_IFACE_SCENARIO=vpp-slaac-tap ./le test deployment vpp-iface` -> `interop: [1/1] vpp-slaac-tap: pass (27s)`), confirming AC-6 and keeping `ze:backend "kernel"` on `autoconf` and `accept-ra`.

### Bugs Found/Fixed
- None. Implementation and live real-VPP v26.06 measurement passed without product defects.

### Documentation Updates
- `docs/research/vpp-deployment-reference.md`: preserved the 2026-12-24 RA `## Facts` row verbatim and appended a verified 2026-12-27 `## Facts` row citing `internal/le/test/deployment/vppifacebgpslaac.go` `proveSLAACTap` with exact Phase A and Phase B live counts and addresses from `ze-vpp-deployment:latest` at commit `518d62a451`.
- `docs/features/interfaces.md`: updated "Receiving advertisements needs the kernel backend" with the real-VPP v26.06 (`vpp-slaac-tap`) parent + VLAN + same-container kernel control proof and added `<!-- source: internal/le/test/deployment/vppifacebgpslaac.go -- proveSLAACTap -->` (committed via hunk patch `tmp/session/2026-12-26-184624/scratch/vpp-slaac-interfaces.patch` so a concurrent session's VRF BGP hunk stays untouched).
- `docs/architecture/testing/interop.md`: added `vpp-slaac-tap` to the `vpp-iface` scenarios table with `<!-- source: internal/le/test/deployment/vppifacebgpslaac.go -- proveSLAACTap -->` while preserving the design-checked `"Eleven more \`vpp-iface\` scenarios..."` sentence verbatim and adding a follow-on sentence describing `vpp-slaac-tap`.
- `./le doc check all`: 0 findings across all edited files (`Source anchors`: 8196 code paths, 1066 packages, 533 website links, 0 hits on our files; `Documentation hierarchy is complete`; `Documentation coverage baseline check passed`; `Digest anchors`: 3238/3238 resolve; sandbox-only failure on sibling `../wiki` and `../gh-pages` directories outside workspace is verified by the main thread outside sandbox).
- Public pages: `features/` (`none`: VPP SLAAC gate unchanged under AC-6); `docs/features/interfaces.md` (updated in Commit A via `hunks`); `website/` (`none`: `grep -ril "autoconf\|accept-ra\|vpp-slaac" website/` returned only historical 2026-08-31 news posts, JSON maps, and `website/use-cases/fttp-cpe/index.md` which is kernel-only); comparison (`none`: `grep -i "slaac\|accept-ra\|autoconf" docs/comparison.md website/compare/nos.md website/compare/bgp.md` returned zero hits).
- Wiki pages left behind: `docs/features/interfaces.md` follow-on if mirrored in `../wiki` (confirmed by the main thread's `./le commit create` `wiki=` line outside sandbox).

### Deviations from Plan
- `Implementation Steps` phase 1 drafted the test name `TestLinuxLinkHasAddrInPrefix`; the `## TDD Test Plan` table and implemented test in `internal/le/test/deployment/vppifacebgpslaac_test.go` use `TestLinuxLinkAddrInPrefix` to match `linuxLinkAddrInPrefix`.
- `docs/architecture/testing/interop.md` kept the literal sentence `"Eleven more \`vpp-iface\` scenarios run after those, each with a VPP of its own."` intact so the quoted binding statement in `## Design documents` (digest `e8b6a9608122`) stays valid, and added the `vpp-slaac-tap` table row and follow-on sentence immediately below.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| none | | | | |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Measure real VPP v26.06 IPv6 RA delivery to parent LCP tap (`port0`) with `accept_ra=2` and `autoconf=1` | Done | `internal/le/test/deployment/vppifacebgpslaac.go` (`proveSLAACTap`, `runSLAACPhaseA`) | Measured live on `Rex Claude` at `518d62a451`: `vpp_ra=1->5`, `linux_in_ra=0->0`, zero SLAAC addresses on `port0` |
| Measure real VPP v26.06 IPv6 RA delivery to VLAN 100 LCP tap (`port0.100`) with `accept_ra=2` and `autoconf=1` | Done | `internal/le/test/deployment/vppifacebgpslaac.go` (`runSLAACPhaseA`) | Measured live on `Rex Claude` at `518d62a451`: `tap2_100_rx=4->9`, `linux_in_ra=0->0`, zero SLAAC addresses on `port0.100` |
| Verify same-container kernel control learns SLAAC addresses on parent and VLAN from the same FRR sender | Done | `internal/le/test/deployment/vppifacebgpslaac.go` (`setupSLAACControlPeer`, `runSLAACPhaseB`) | Measured live on `Rex Claude` at `518d62a451`: `linux_in_ra=0->7`, `ctl1=2001:db8:a3:0:bcad:beff:fef2:70b6/64`, `ctl1.100=2001:db8:a4:0:bcad:beff:fef2:70b6/64` |
| Record AC-6 verdict and keep `ze:backend "kernel"` gate on `autoconf` and `accept-ra` | Done | `docs/research/vpp-deployment-reference.md`, `docs/features/interfaces.md`, `docs/architecture/testing/interop.md` | Gate intact (`internal/component/iface/yang/ze-iface-conf.yang` `leaf autoconf` / `leaf accept-ra`; `test/parse/iface-vpp-rejects-ipv6-*.ci`) |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `internal/le/test/deployment/vppifacebgpslaac.go` (`runSLAACPhaseA`); live `vpp-slaac-tap` pass (27s) | `vpp_ra=1->5`, `linux_in_ra=0->0`, `port0` kept only static `2001:db8:77::1/64` and link-local |
| AC-2 | Done | `internal/le/test/deployment/vppifacebgpslaac.go` (`setSLAACSysctls`, `verifySLAACSysctls`, `waitSNMP6Delta`, `waitVPPRADelta`, `waitVPPInterfaceRxDelta`) | `frr_out_ra=13->17`, `vpp_ra=1->5`, `tap2_100_rx=4->9`, `accept_ra=2`, `autoconf=1`, `disable_ipv6=0` verified before and after window |
| AC-3 | Done | `internal/le/test/deployment/vppifacebgpslaac.go` (`runSLAACPhaseB`); live `vpp-slaac-tap` pass (27s) | Same `l.ze` container (`all.forwarding=0`): `linux_in_ra=0->7`, `ctl1=2001:db8:a3:0:bcad:beff:fef2:70b6/64`, `ctl1.100=2001:db8:a4:0:bcad:beff:fef2:70b6/64` |
| AC-4 | Done | `internal/le/test/deployment/vppifacebgpslaac.go` (`runSLAACPhaseA`); live `vpp-slaac-tap` pass (27s) | `tap2_100_rx=4->9`, `port0.100` kept only static `2001:db8:79::1/64` and link-local |
| AC-5 | Done (N/A branch — not triggered) | `internal/le/test/deployment/vppifacebgpslaac.go` (`slaacAC5LearnedUnmet`) | Fails closed with `AC-5:` `&bgpUnmet` if any RA reaches Linux or SLAAC address appears; Phase A stayed negative |
| AC-6 | Done | `docs/research/vpp-deployment-reference.md`, `docs/features/interfaces.md`, `docs/architecture/testing/interop.md` | Gate preserved; verbatim real-VPP v26.06 counts and addresses recorded |
| AC-7 | Done | `internal/le/test/deployment/vppifacebgpslaac_test.go`; `./le test unit pkg path ./internal/le/test/deployment/` | Unit tests pass locally on macOS without Docker (`exit 0`, 23.1s); live scenario uses existing `vpp-iface` Docker/image preflight |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestParseVPPRACount` | Done | `internal/le/test/deployment/vppifacebgpslaac_test.go` | Passed on macOS |
| `TestParseSNMP6Counter` | Done | `internal/le/test/deployment/vppifacebgpslaac_test.go` | Passed on macOS |
| `TestParseVPPInterfaceRxPackets` | Done | `internal/le/test/deployment/vppifacebgpslaac_test.go` | Passed on macOS |
| `TestLinuxLinkAddrInPrefix` | Done | `internal/le/test/deployment/vppifacebgpslaac_test.go` | Passed on macOS |
| `TestVPPIfaceSelectionIncludesSLAACTap` | Done | `internal/le/test/deployment/vppifacebgpslaac_test.go` | Passed on macOS |
| `TestBackendGateIPv6Autoconf` | Done | `internal/component/config/backend_gate_test.go` | Existing test retained untouched under AC-6 |
| `vpp-slaac-tap` interop scenario | Done | `internal/le/test/deployment/vppifacebgpslaac.go` (`proveSLAACTap`) | Passed live on `Rex Claude` at `518d62a451` (27s) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/le/test/deployment/vppifacebgp.go` | Done | Landed in `518d62a451`; registered `vpp-slaac-tap` in `bgpScenarios` |
| `internal/le/test/deployment/vppifacebgpslaac.go` | Done | Landed in `518d62a451`; two-phase measurement and parsers |
| `internal/le/test/deployment/vppifacebgpslaac_test.go` | Done | Landed in `518d62a451`; 5 unit tests |
| `docs/research/vpp-deployment-reference.md` | Done | Added verified 2026-12-27 `## Facts` row |
| `docs/architecture/testing/interop.md` | Done | Added `vpp-slaac-tap` table row and source anchor |
| `docs/features/interfaces.md` | Done | Updated "Receiving advertisements needs the kernel backend" (committed via `hunks` patch) |

### Audit Summary
- **Total items:** 20 (4 task requirements, 7 ACs, 7 TDD tests/scenarios, 6 files — counted uniquely across sections)
- **Done:** 20
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 minor documentation/naming deviations recorded in Deviations from Plan

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Measure whether VPP v26.06 delivers IPv6 RAs to parent (`port0`) and VLAN (`port0.100`) LCP taps with `accept_ra=2` and `autoconf=1` | Live real-VPP v26.06 deployment interop scenario | `ZE_VPP_IFACE_SCENARIO=vpp-slaac-tap ./le test deployment vpp-iface` on `Rex Claude` at `518d62a451` (`ze-vpp-deployment:latest`): `interop: [1/1] vpp-slaac-tap: pass (27s)`; Phase A `frr_out_ra=13->17`, `vpp_ra=1->5`, `tap2_100_rx=4->9`, `linux_in_ra=0->0`, `accept_ra=2`/`autoconf=1`/`disable_ipv6=0` verified before and after on `port0` and `port0.100`, zero SLAAC addresses learned |
| Eliminate false negatives via a same-container kernel control (`ctl1`, `ctl1.100`) | Live real-VPP v26.06 deployment interop scenario | Same run Phase B in `l.ze` (`all.forwarding=0`): `linux_in_ra=0->7`, `ctl1=2001:db8:a3:0:bcad:beff:fef2:70b6/64`, `ctl1.100=2001:db8:a4:0:bcad:beff:fef2:70b6/64` while `port0` and `port0.100` still held zero SLAAC addresses |
| Keep and document the proven `ze:backend "kernel"` refusal gate (AC-6) | Unit tests + `.ci` fixtures + docs | `internal/component/iface/yang/ze-iface-conf.yang` (`leaf autoconf`, `leaf accept-ra`), `TestBackendGateIPv6Autoconf`, `test/parse/iface-vpp-rejects-ipv6-{autoconf,accept-ra,autoconf-vlan}.ci`, `docs/research/vpp-deployment-reference.md`, `docs/features/interfaces.md`, `docs/architecture/testing/interop.md` |
| Pure parsers and scenario wiring remain tested without Docker | Scoped unit test suite | `./le test unit pkg path ./internal/le/test/deployment/` (`exit 0, 1 package ok, ran 23.1s, test time 20.139s`) covering `TestParseVPPRACount`, `TestParseSNMP6Counter`, `TestParseVPPInterfaceRxPackets`, `TestLinuxLinkAddrInPrefix`, `TestVPPIfaceSelectionIncludesSLAACTap`, `TestEveryBGPScenarioIsComplete`, `TestBGPLabContainers` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none | AC-6 completely resolved the VPP v26.06 SLAAC premise; future VPP multicast control-packet RX support is already tracked independently outside this spec's scope | `plan/post-release/features/spec-dataplane-seams-4-control-packet-rx.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/vpp-slaac-tap-premise-7ac6227b-0a8b-4039-926e-a224b10d7773.md` |
| `./le spec review check` | `review_gate: OK (3 code files, clean, hashes match tmp/review/vpp-slaac-tap-premise-7ac6227b-0a8b-4039-926e-a224b10d7773.md)` |
| Rounds | 1 |
| Reviewer lenses used | logic+wiring, security+edge-cases, style+design-docs (all 7 `docs/contributing/ze-go-style.md` checks + 37 design rows), spec-completeness (`/ze-review-spec`) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| none | CLEAN | 0 BLOCKER, 0 ISSUE across commit `518d62a451` and Phase 3 docs; 1 non-blocking NOTE (`Implementation Steps` phase 1 drafted `TestLinuxLinkHasAddrInPrefix` vs `TestLinuxLinkAddrInPrefix` in `## TDD Test Plan` and `vppifacebgpslaac_test.go`, recorded in Deviations) | `internal/le/test/deployment/vppifacebgp*.go`, `docs/research/vpp-deployment-reference.md`, `docs/architecture/testing/interop.md`, `docs/features/interfaces.md` | No code fix required |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/le/test/deployment/vppifacebgp.go` | Yes | `ls -la`: `-rw-r--r--@ 1 thomas staff 12124 26 Dec 23:57 internal/le/test/deployment/vppifacebgp.go` |
| `internal/le/test/deployment/vppifacebgpslaac.go` | Yes | `ls -la`: `-rw-r--r--@ 1 thomas staff 21256 27 Dec 00:17 internal/le/test/deployment/vppifacebgpslaac.go` |
| `internal/le/test/deployment/vppifacebgpslaac_test.go` | Yes | `ls -la`: `-rw-r--r--@ 1 thomas staff 9429 26 Dec 23:58 internal/le/test/deployment/vppifacebgpslaac_test.go` |
| `docs/research/vpp-deployment-reference.md` | Yes | `ls -la`: `-rw-r--r--@ 1 thomas staff 132094 27 Dec 00:36 docs/research/vpp-deployment-reference.md` |
| `docs/architecture/testing/interop.md` | Yes | `ls -la`: `-rw-r--r--@ 1 thomas staff 609187 27 Dec 00:36 docs/architecture/testing/interop.md` |
| `docs/features/interfaces.md` | Yes | `ls -la`: `-rw-r--r--@ 1 thomas staff 180007 27 Dec 00:36 docs/features/interfaces.md` |
| `test/parse/iface-vpp-rejects-ipv6-{autoconf,accept-ra,autoconf-vlan}.ci` | Yes | `ls -la`: all 3 files present (1247B, 1090B, 851B) and read directly |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Parent `port0` LCP tap RA counter and address verdict with `accept_ra=2`, `autoconf=1` | `vppifacebgpslaac.go` `runSLAACPhaseA`; live `Rex Claude` run at `518d62a451`: `vpp_ra=1->5`, `linux_in_ra=0->0`, `port0` holds only static `2001:db8:77::1/64` and link-local |
| AC-2 | Independent FRR transmit, VPP receive on parent+VLAN, and before/after sysctl readback | `vppifacebgpslaac.go` `setSLAACSysctls`, `verifySLAACSysctls`, `waitSNMP6Delta`, `waitVPPRADelta`, `waitVPPInterfaceRxDelta`; live run: `frr_out_ra=13->17`, `vpp_ra=1->5`, `tap2_100_rx=4->9`, `accept_ra=2`/`autoconf=1`/`disable_ipv6=0` before & after |
| AC-3 | Same-container kernel control learns SLAAC addresses on `ctl1` and `ctl1.100` | `vppifacebgpslaac.go` `runSLAACPhaseB`; live run: `linux_in_ra=0->7`, `ctl1=2001:db8:a3:0:bcad:beff:fef2:70b6/64`, `ctl1.100=2001:db8:a4:0:bcad:beff:fef2:70b6/64` |
| AC-4 | VLAN `port0.100` LCP tap verdict beside parent | `vppifacebgpslaac.go` `runSLAACPhaseA`; live run: `tap2_100_rx=4->9`, `port0.100` holds only static `2001:db8:79::1/64` and link-local |
| AC-5 | Positive-result reversal branch fails closed if RAs reach Linux | `vppifacebgpslaac.go` `slaacAC5LearnedUnmet` + `linuxRAAfter > linuxRABefore` check returns `AC-5:` `&bgpUnmet`; not triggered |
| AC-6 | Negative-result documentation and preserved `ze:backend "kernel"` gate | `git diff` verified on `docs/research/vpp-deployment-reference.md`, `docs/architecture/testing/interop.md`, and hunk in `docs/features/interfaces.md`; `TestBackendGateIPv6Autoconf` in `internal/component/config/backend_gate_test.go` |
| AC-7 | Unit tests pass without Docker; live scenario uses `vpp-iface` preflight | `./le test unit pkg path ./internal/le/test/deployment/` passed locally on macOS (`exit 0`, 23.1s); `./le go style check path` returned `go style: OK` on all 3 Go files |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ZE_VPP_IFACE_SCENARIO=vpp-slaac-tap ./le test deployment vpp-iface` -> `selectVPPIfaceScenarios` -> `proveBGPScenario` -> `(*bgpLab).proveSLAACTap` | N/A (deployment interop scenario; unit selection tested by `TestVPPIfaceSelectionIncludesSLAACTap`, `TestEveryBGPScenarioIsComplete`, `TestBGPLabContainers`; live pass on `Rex Claude` in 27s) | Yes |
| `ze config validate -` rejecting `ipv6 { autoconf true; }` on `backend vpp` | `test/parse/iface-vpp-rejects-ipv6-autoconf.ci` (read directly: asserts `exit=1` and `/interface/ethernet/eth0/unit/0/ipv6/autoconf`) | Yes |
| `ze config validate -` rejecting `ipv6 { accept-ra 2; }` on `backend vpp` | `test/parse/iface-vpp-rejects-ipv6-accept-ra.ci` (read directly: asserts `exit=1` and `/interface/ethernet/eth0/unit/0/ipv6/accept-ra`) | Yes |
| `ze config validate -` rejecting VLAN `unit 100` `ipv6 { autoconf true; }` on `backend vpp` | `test/parse/iface-vpp-rejects-ipv6-autoconf-vlan.ci` (read directly: asserts `exit=1` and `/interface/ethernet/eth0/unit/100/ipv6/autoconf`) | Yes |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `ZE_VPP_IFACE_SCENARIO=vpp-slaac-tap ./le test deployment vpp-iface` ran on `Rex Claude` against `ze-vpp-deployment:latest` at `518d62a451` and passed (`27s`) |
| A-2 | confirmed | Phase A verified `frr_out_ra=13->17`, `vpp_ra=1->5`, `tap2_100_rx=4->9`, `linux_in_ra=0->0`, and `accept_ra=2`/`autoconf=1`/`disable_ipv6=0` before and after on `port0` and `port0.100` |
| A-3 | confirmed | Phase B in the same `l.ze` container (`all.forwarding=0`) verified `linux_in_ra=0->7`, `ctl1=2001:db8:a3:0:bcad:beff:fef2:70b6/64`, and `ctl1.100=2001:db8:a4:0:bcad:beff:fef2:70b6/64` |
| A-4 | confirmed | Parent (`port0`) and VLAN 100 (`port0.100`) behaved identically: VPP received frames on `tap2.100` (`4->9`) while neither LCP tap learned a SLAAC address |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/research/vpp-deployment-reference.md` (`## Facts` 2026-12-27 row) | `internal/le/test/deployment/vppifacebgpslaac.go` `proveSLAACTap`; `./le doc check all` (0 anchor/facts issues on file) | Yes |
| `docs/features/interfaces.md` ("Receiving advertisements needs the kernel backend") | `internal/le/test/deployment/vppifacebgpslaac.go` `proveSLAACTap`; `internal/component/iface/yang/ze-iface-conf.yang` `leaf autoconf`, `leaf accept-ra`; hunk patch at `tmp/session/2026-12-26-184624/scratch/vpp-slaac-interfaces.patch` | Yes |
| `docs/architecture/testing/interop.md` (`vpp-slaac-tap` row + anchor) | `internal/le/test/deployment/vppifacebgp.go` `bgpScenarios`; `internal/le/test/deployment/vppifacebgpslaac.go` `proveSLAACTap`; `./le doc check all` (0 hits on file) | Yes |
| Non-applicable categories (features, config syntax, CLI, API, plugins, wire format, comparison, website) | `grep -i "slaac\|accept-ra\|autoconf" docs/comparison.md website/compare/nos.md website/compare/bgp.md` (0 hits); `grep -ril "autoconf\|accept-ra\|vpp-slaac" website/` (kernel-only `fttp-cpe` + historical 2026-08-31 news); `git grep "vpp-slaac-tap-premise"` (self-only, 0 external citers) | Yes |
