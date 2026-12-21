# Spec: bgp-netns -- Default VPP LCP namespace to host

| Field | Value |
|-------|-------|
| Status | design |
| Scope | config |
| Priority | P3 |
| Subsystem | vpp |
| Release reason | Post-release by owner ruling of 2026-11-28 (voice-transcribed: "VPP is for post-release"; "yes we do not have the time to complete VPP before the release"; `docs/research/vpp-deployment-reference.md`, Design decisions): the first release ships the Linux kernel data plane and carries no VPP, so this work holds no release. It is owed before a release presents VPP as supported, because the current default puts the LCP TAPs in the `dataplane` namespace, where Ze's BGP cannot bind. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-21 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Owner decisions

| Topic | Decision | Date and record |
|-------|----------|-----------------|
| Default of `vpp { lcp { netns } }` | Change it from `"dataplane"` to `""`, the host namespace, so the LCP TAPs and Ze's routing protocols share a namespace without per-protocol namespace settings. This superseded the 2026-07-16 ruling that kept `"dataplane"`. The decision was recorded for the v1.0 of that time; VPP has since become post-release, so it applies to the first release that ships VPP | 2026-11-24, recorded in this spec; kept on 2026-12-21 in `plan/post-release/features/spec-vrf-0-umbrella.md` |
| A BGP-only `bgp { listen { netns } }` leaf | Rejected | 2026-11-24, recorded in this spec |
| The full-stack `netns <name> { ... }` wrapper, chosen on 2026-11-24 in place of that leaf | Dropped: "netns - drop". Routing separation is `network { instance <name> { ... } }`, built on Linux VRF devices in one namespace and on VPP FIB tables | 2026-12-21, recorded in the Disposition of `plan/post-release/features/spec-bgp-listen-netns.md` (OBSOLETE) and in `plan/post-release/features/spec-vrf-0-umbrella.md` |
| VPP and the first release | VPP is post-release | 2026-11-28, `docs/research/vpp-deployment-reference.md`, Design decisions |

## Task

VPP's Linux Control Plane (LCP) creates a Linux TAP that mirrors a VPP interface, so a routing protocol can bind an ordinary Linux socket on it. Today an omitted `vpp.lcp.netns` means `"dataplane"`, seeded in three places: the VPP YANG schema, the VPP settings parser, and the VPP interface backend's doctor check. Ze itself runs in the host namespace. The default therefore puts the TAPs under `/var/run/netns/dataplane`, where Ze cannot bind, fails LCP pair creation when that namespace does not exist, and makes `ze doctor` report `doctor-vpp-lcp-netns` on a configuration that never named a namespace.

Per Thomas's 2026-11-24 ruling, change the default to `""` in all three places. An empty value leaves the TAPs in the namespace VPP runs in, which is Ze's own when Ze starts VPP. Update the doctor code's description, the tests and the documentation with it. An explicit non-empty `vpp.lcp.netns` keeps its behavior, its validation and its doctor warnings, for named namespaces and for the `"host"` and `"root"` markers.

Routing separation is not part of this spec. It belongs to `plan/post-release/features/spec-vrf-0-umbrella.md`, which needs this default for its VPP listeners.

## Landing order

This is an agent recommendation, not a ruling of Thomas's. Land this change together with, or after, the `linux-nl` route fix that `plan/post-release/features/spec-vrf.md` owns (its R-2 and AC-9). If this change lands first, `linux-nl` follows the host's routes and can hide Ze's own routes in VPP until that fix lands (R-4).

`Depends` stays `-`, because `spec-vrf.md` names this spec as its prerequisite and the two would block each other. The order can be kept in two ways: land both changes in one push, or land the `linux-nl` part of `spec-vrf.md` on its own first.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform boundaries and the YANG schema's authority
  → Constraint: a config default lives in the owning component's YANG and parser, and a doctor check lives in the plugin that owns the dependency.
- [ ] `internal/component/vpp/README.md`, `internal/plugins/iface/README.md` - the two subsystems this change lands in
  → Constraint: LCP semantics stay in `internal/component/vpp` and `internal/plugins/iface/vpp`. BGP and the core packages learn nothing about VPP.
- [ ] `docs/research/vpp-deployment-reference.md` - startup.conf reference, the LCP section, Facts and Design decisions
  → Constraint: `### Network Namespace` and the diagram under `### Architecture` describe the IPng `dataplane` deployment as if it were Ze's. Both must separate IPng's deployment from Ze's default.
- [ ] `docs/guide/vpp.md` - the operator guide
  → Constraint: its namespace text appears in "How the two halves fit together", the `vpp.lcp.netns` row of the leaf table, the source anchor that quotes the default, and the `(netns)` row of Implementation status. All four change together.
- [ ] `docs/architecture/vpp-host-tuning.md` - host resources and VPP
  → Constraint: Ze warns about resources and still starts VPP. This change touches no resource check.
- [ ] `docs/architecture/testing/ci-format.md` - `.ci` assertions
  → Constraint: a stream assertion is scoped to the `cmd=` line above it, and a `reject=stdout:contains=` reads both streams of that command's span.
- [ ] `third_party/vpp-linux-cp/README.md`, `third_party/vpp-linux-cp/src/lcp.c`, `third_party/vpp-linux-cp/src/lcp_interface.c` - vendored VPP v25.10 linux-cp source
  → Decision: with no `default netns` line, `lcp_get_default_ns` returns NULL, and an empty per-pair namespace makes `lcp_itf_pair_create` create the TAP without entering any namespace. The same functions read in the pinned VPP v26.06 behave the same way.

**Key insights:**
- The runtime already supports an empty namespace: `validateNetns` accepts it, `GenerateStartupConf` omits `default netns`, `lcpPairNetns` sends an empty field, `GetLCPPair` matches it, and `checkVPPLCPNetns` is silent on it.
- What remains is the three `"dataplane"` defaults, comments and descriptions that state them, tests, and two documentation pages.
- An omitted leaf and an empty leaf mean the same thing after this change. They differ today.
- LCP pairs exist today for dummy and bond interfaces only. Ethernet and VLAN pairs arrive with `plan/post-release/features/spec-vrf.md` (its AC-10), so this change alone does not let BGP bind on every VPP interface.

## Current Behavior (MANDATORY)

**Source files read (against the working tree on 2026-12-21):**

- [ ] `internal/component/vpp/yang/ze-vpp-conf.yang` - the leaf `vpp/lcp/netns` is a `string` with default `"dataplane"`. Its description says that an absent leaf seeds `"dataplane"` while an empty one omits the line, and its `ze:help` says that routing daemons run in this namespace.
- [ ] `internal/component/vpp/config.go` - `ParseSettings` seeds `LCP.Netns` with `"dataplane"`. `parseLCP` overwrites the seed when the leaf is present, an empty value included. `validateNetns` accepts an empty name, and refuses path separators, spaces, unprintable characters and names over 255 bytes. Its comment says an omitted leaf still means `"dataplane"`.
- [ ] `internal/component/vpp/startupconf.go` - `GenerateStartupConf` writes `default netns <name>` for a non-empty name and omits the line for an empty one. With LCP enabled it also loads `tap_plugin.so`, `linux_cp_plugin.so` and `linux_nl_plugin.so`.
- [ ] `internal/plugins/iface/vpp/lcp.go` - `SetupLCPPair` and `RemoveLCPPair` send `lcpPairNetns` of the setting: empty, `"host"` and `"root"` become empty, and any other name passes through.
- [ ] `internal/plugins/iface/vpp/lcp_query.go` - `GetLCPPair` refuses a pair whose reported namespace differs from the configured one. Empty matches empty.
- [ ] `internal/plugins/iface/vpp/doctor.go` - `checkVPPLCPNetns` uses `"dataplane"` when the leaf is omitted. It is silent on an empty value, gives a marker one warning, warns on any other name when `bgp` is configured, and on Linux warns when the named namespace is absent or cannot be probed.
- [ ] `internal/plugins/iface/vpp/register_doctor_codes.go` - the description of `doctor-vpp-lcp-netns` says netns-aware BGP binding is "specced but not implemented". That is no longer true: the wrapper that would have done it was dropped on 2026-12-21.
- [ ] `internal/component/bgp/reactor/reactor.go`, `internal/core/network/network.go` - `newListenerFactory` and `RealListenerFactory.Listen` bind in the namespace the Ze process runs in.
- [ ] `internal/component/iface/config_apply.go`, `internal/component/iface/config_bond_apply.go`, `internal/component/iface/register_kind_dummy.go` - the callers of `SetupLCPPair`, for dummy and bond interfaces.
- [ ] `internal/component/vpp/config_test.go`, `internal/component/vpp/managed_startup_test.go`, `internal/plugins/iface/vpp/register_test.go`, `test/ui/doctor-vpp-lcp-netns.ci` - pin `"dataplane"` as the meaning of an omitted leaf.
- [ ] `docs/guide/vpp.md`, `docs/research/vpp-deployment-reference.md` - document `"dataplane"` as the default. The guide also describes BGP binding inside a named namespace as specced.

**Behavior to preserve:**

- An explicit non-empty `vpp.lcp.netns` keeps its name through parsing, validation, `default netns <name>` in `startup.conf`, pair creation and pair readback.
- An explicit empty `vpp.lcp.netns` parses as empty, passes validation, omits `default netns`, and is silent in `ze doctor`.
- `"host"` and `"root"` get the single marker warning, without the host probe. Any other name gets the BGP warning when `bgp` is present and the host warning on Linux when its namespace is absent or cannot be probed.
- Every `doctor-vpp-lcp-netns` text satisfies `lcpNetnsRequiredAdvice` and `lcpNetnsBannedAdvice` in `register_test.go`: it names the leaf and both working remedies, and never advises `"host"` or `"root"`.
- `vpp.lcp.enabled false` skips namespace validation, omits the `linux-cp` and `linux-nl` sections, and yields no `doctor-vpp-lcp-netns` finding.
- BGP listener code is untouched.

**Behavior to change:**

| # | Change | Producer | Why |
|---|--------|----------|-----|
| 1 | The default of `vpp/lcp/netns` becomes `""`, and its description and `ze:help` say so | `internal/component/vpp/yang/ze-vpp-conf.yang` | The 2026-11-24 ruling |
| 2 | The omitted-leaf seed becomes `""`, and the `validateNetns` comment follows | `ParseSettings` in `internal/component/vpp/config.go` | Omitting the leaf must omit `default netns` |
| 3 | The omitted-leaf fallback becomes `""`, and the comment beside it follows | `checkVPPLCPNetns` in `internal/plugins/iface/vpp/doctor.go` | A default configuration must not be reported |
| 4 | The code description drops the "specced" claim and states the default | `internal/plugins/iface/vpp/register_doctor_codes.go` | No spec for netns-aware binding exists any more |

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| VPP LCP netns leaf | `internal/component/vpp/yang/ze-vpp-conf.yang` (`vpp/lcp/netns`) | Declares a string with default `"dataplane"` | Extends: the default becomes `""`, with its description and `ze:help` |
| VPP settings parser and validator | `internal/component/vpp/config.go` (`ParseSettings`, `parseLCP`, `validateNetns`) | Seeds `"dataplane"` for an omitted leaf and already accepts an empty one | Extends: the seed becomes `""`. `parseLCP` and the accepted set of `validateNetns` do not change |
| `startup.conf` generator | `internal/component/vpp/startupconf.go` (`GenerateStartupConf`) | Omits `default netns` for an empty name | Reused unchanged: `TestGenerateStartupConfEmptyNetnsOmitsDirective` covers the empty path |
| LCP pair creation and readback | `internal/plugins/iface/vpp/lcp.go` (`SetupLCPPair`, `lcpPairNetns`), `internal/plugins/iface/vpp/lcp_query.go` (`GetLCPPair`) | Sends an empty field for an empty name and matches it on readback | Reused unchanged |
| LCP netns doctor check and code | `internal/plugins/iface/vpp/doctor.go` (`checkVPPLCPNetns`), `internal/plugins/iface/vpp/register_doctor_codes.go` (`doctor-vpp-lcp-netns`) | Silent on an empty value, warns on every other one, and reads an omitted leaf as `"dataplane"` | Extends: the omitted leaf reads as empty, and the description changes |
| LCP plugin doctor check | `internal/plugins/iface/vpp/doctor.go` (`checkVPPLCPPlugin`) | Probes the running VPP for `linux_cp_plugin.so` | Does not apply: it does not read the namespace |
| BGP listener factory | `internal/component/bgp/reactor/reactor.go` (`newListenerFactory`), `internal/core/network/network.go` (`RealListenerFactory`) | Binds in the namespace of the Ze process | Does not apply: the TAPs move to the namespace the listener already uses. Listeners bound to a routing instance belong to `plan/post-release/features/spec-vrf-0-umbrella.md` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | always | "Config is YANG-modeled, and `ConfigProvider` is its single authority" | agrees | The leaf keeps its one YANG definition, and the parser and the doctor check take the same default |
| `docs/research/vpp-deployment-reference.md` | Network Namespace | `// Design:` of `internal/component/vpp/config.go` and `internal/plugins/iface/vpp/lcp.go`; modified by this spec | "All LCP TAPs are created in the `dataplane` netns. This isolates the forwarding plane from the management plane. Ze's BGP reactor, SSH, web UI all run in this netns." | departs | Thomas's 2026-11-24 ruling changes the default to VPP's own namespace. The page is updated in the same change to keep `dataplane` as IPng's deployment and state Ze's default beside it |
| `docs/guide/vpp.md` | How the two halves fit together | `// Design:` of `internal/component/vpp/managed_startup_test.go`; modified by this spec | "LCP creates them in the namespace named by `vpp.lcp.netns`, which defaults to `dataplane`, following the IPng production convention that isolates the forwarding plane from the management plane." | departs | Thomas's 2026-11-24 ruling changes the default to VPP's own namespace. The page is updated in the same change |
| `ai/rules/repo-maintenance.md` | Directives | `// Design:` of `internal/plugins/iface/vpp/doctor.go` | "A change that adds or changes a surface future agents use, verify, document, or avoid MUST update its canonical discovery sources in the same work" | agrees | Both pages, their source anchors and the doctor code description change with the default |
| `docs/architecture/doctor-and-health-checks.md` | Every finding names the command that fixes it | `// Design:` of `internal/plugins/iface/vpp/register_doctor_codes.go` | "A doctor diagnostic carries `fix`: the command or config statement the operator runs to clear the problem, alone and with no label" | agrees | Every `doctor-vpp-lcp-netns` finding keeps its fix |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | `// Design:` of files under `internal/component/vpp` | "it warns and still starts VPP" | agrees | No resource check changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of files under both directories | "the operator accepts that Ze may terminate and restart it" | agrees | Process supervision does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of files under both directories | "through a systemd unit, or by starting the binary directly" | agrees | The way VPP is started does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of files under both directories | "Ze reconnects and can read the state it configured" | agrees | Pair readback compares an empty namespace the way it compares a name |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of files under both directories | "makes sure IGP and BGP peers are updated" | agrees | Failure reporting does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of files under both directories | "Ze continues from where it is only through form (1) below" | agrees | No liveness timer changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of files under both directories | "a systemd unit it drives does not restart VPP itself" | agrees | The restart path does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of files under both directories | "a full readback of what it installed" | agrees | An LCP pair in VPP's own namespace reads back as a match |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of files under both directories | "Ze updates IGP and BGP peers only then" | agrees | Route withdrawal does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of files under both directories | "Ze cannot be sure that an OS update will not change the unit's settings" | agrees | No unit setting is read or required |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of files under both directories | "A second, separate limit then bounds the reconnect-and-verify attempt" | agrees | Neither limit changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of files under both directories | "Form (1) adopts on the presence of data" | agrees | Adoption and reconciliation do not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of files under both directories | "The default values are proposed at design review" | agrees | No recovery limit changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of files under both directories | "keeps retrying recovery with a growing backoff" | agrees | The retry does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of files under both directories | "The VPP loss itself triggers no withdrawal" | agrees | No protocol timer changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of files under both directories | "is reported, never refused or killed" | agrees | The process identity check does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of files under both directories | "One package carries ze and the VPP files" | agrees | Packaging does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of files under both directories | "a VPP at /usr/bin/vpp is never started in its place" | agrees | The choice of binary does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of files under both directories | "that one version is used everywhere" | agrees | The empty-namespace behavior was read in v26.06, the version Ze uses, and no patch is needed |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of files under both directories | "by one path and with no setting that leaves it out" | agrees | Image contents do not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of files under both directories | "nFPM stays the tool that assembles the package" | agrees | Package assembly does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of files under both directories | "The first release ships the Linux kernel data plane and carries no VPP" | agrees | This spec is post-release and holds no release |
| `docs/research/vpp-deployment-reference.md` | Facts | `// Design:` of files under both directories | "In VPP v26.06, with no `default netns` in the `linux-cp` section and an empty `netns` in `lcp_itf_pair_add_del`, `lcp_itf_pair_create` gives `tap_create_if` no host namespace, so the TAP is created in the network namespace of the VPP process. A non-empty default is opened as `/var/run/netns/<name>`." | agrees | The new default rests on this: an empty value puts the TAP where VPP runs (A-1) |
| `docs/research/vpp-deployment-reference.md` | Facts | `// Design:` of files under both directories | "VPP v26.06 `linux_nl_plugin.so` opens its netlink sockets in the `linux-cp` default namespace, or in the network namespace of the VPP process when no default is set. It opens the notification socket when the first LCP pair is added and applies the route changes announced from then on; it dumps the routes that already exist only when it resynchronizes after a socket error." | agrees | With the new default the plugin follows the host's route changes (R-4) |
| `docs/research/vpp-deployment-reference.md` | Facts | `// Design:` of files under both directories | "VPP v26.06 `linux_nl_plugin.so` copies into the VPP FIB the Linux unicast routes whose next-hop interface maps to a VPP interface (the TAP of an LCP pair, or a VLAN or tunnel interface the plugin tracks), and the blackhole, unreachable and prohibit routes whatever their interface. It skips routes of protocol `kernel` and of the Linux `local` table. Routes of protocol `static` or lower take the FIB source `lcp-rt` at priority 0x10, and other protocols take `lcp-rt-dynamic` at 0x11. The lower priority value wins, so for the same prefix both hide a route from a source at 0x80, the priority of `FIB_SOURCE_API`." | agrees | Ze's source `ze-fib-vpp` is at 0x80, so a copied route hides Ze's for the same prefix. R-4 and Landing order cover it |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | source anchors to `internal/component/vpp` | "a live VPP that Ze cannot adopt is killed and restarted" | agrees | PPPoE recovery does not change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | source anchors to `internal/component/vpp` | "Using a new connection whose peer is not proven the same process" | agrees | Owner readback does not change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | source anchors to `internal/component/vpp` | "Adoption happens only inside the single VPP loss timer: a reconnect" | agrees | Adoption does not change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | source anchors to `internal/component/vpp` | "resolves on the VPP lifecycle's two recovery forms" | agrees | Neither recovery form changes |
| `docs/architecture/testing/interop.md` | Design decisions | source anchor to `internal/plugins/iface/vpp` | "checks only the kernel capabilities it actually requires" | agrees | No interop suite changes |
| `docs/architecture/testing/interop.md` | Design decisions | source anchor to `internal/plugins/iface/vpp` | "End the historical 4.2 api-flow comparison" | agrees | No ExaBGP comparison changes |
| `docs/architecture/testing/interop.md` | Design decisions | source anchor to `internal/plugins/iface/vpp` | "Repair the scoped VPN helper startup race" | agrees | No VPN helper changes |
| `docs/features/interfaces.md` | Design decisions | `// Design:` of files under `internal/plugins/iface/vpp` | "claims every discovered device by default" | agrees | `ze init` does not change |
| `docs/features/interfaces.md` | Design decisions | `// Design:` of files under `internal/plugins/iface/vpp` | "takes only an explicit answer" | agrees | `ze init` does not change |
| `docs/features/interfaces.md` | Design decisions | `// Design:` of files under `internal/plugins/iface/vpp` | "are declarative through configuration editing and `commit`" | agrees | The namespace stays a configuration leaf, and no command is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | source anchor to `internal/plugins/iface/vpp` | "Every engine operation names the message it carries" | agrees | No engine operation changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | source anchor to `internal/plugins/iface/vpp` | "never drops events on queue overflow" | agrees | No event delivery changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | source anchor to `internal/plugins/iface/vpp` | "a plugin that only an optional dependency edge loads" | agrees | No plugin dependency changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | source anchor to `internal/plugins/iface/vpp` | "mints one internal, non-wire boolean grant" | agrees | No plugin grant changes |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of a file under `internal/plugins/iface/vpp` | "Two host-side uses stay accepted" | agrees | No feature gains or loses a data plane, and `fib kernel` beside `fib vpp` stays accepted |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of a file under `internal/plugins/iface/vpp` | "by one verdict that is the same at each" | agrees | No data-plane verdict changes |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of a file under `internal/plugins/iface/vpp` | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | The firewall does not change |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of a file under `internal/plugins/iface/vpp` | "Every data-plane selector names the plane it programs" | agrees | No selector changes |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of a file under `internal/plugins/iface/vpp` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | BGP policy does not change |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of a file under `internal/plugins/iface/vpp` | "Egress export chains configure next-hop rewriting through one underlying" | agrees | BGP policy does not change |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of a file under `internal/plugins/iface/vpp` | "are BGP engine steps compiled into" | agrees | BGP policy does not change |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of a file under `internal/plugins/iface/vpp` | "use standard last-write-wins folding" | agrees | BGP policy does not change |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of a file under `internal/plugins/iface/vpp` | "Egress-only next-hop modes" | agrees | BGP policy does not change |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of a file under `internal/plugins/iface/vpp` | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | BGP policy does not change |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of a file under `internal/plugins/iface/vpp` | "is published through one queryable implied-filter seam" | agrees | No filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of a file under `internal/plugins/iface/vpp` | "The configuration of one service never makes `ze start` exit or refuse to start" | agrees | No start refusal is added, and an omitted leaf stays accepted |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of a file under `internal/plugins/iface/vpp` | "ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix" | agrees | No data-plane mismatch handling changes |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of a file under `internal/plugins/iface/vpp` | "hold for the additional services only" | agrees | No service changes whether it holds the boot |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of a file under `internal/plugins/iface/vpp` | "Each plugin registers its own implied entry" | agrees | No plugin registration changes |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of a file under `internal/plugins/iface/vpp` | "ze keeps only the management plane running" | agrees | Boot failure handling does not change |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of a file under `internal/plugins/iface/vpp` | "Keep existing plugin failure handling" | agrees | Plugin failure handling does not change |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of a file under `internal/plugins/iface/vpp` | "reaches the peers without the reactor lock" | agrees | The BGP reactor does not change |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of a file under `internal/plugins/iface/vpp` | "choose their peers under the lock, release it, and then write" | agrees | The BGP reactor does not change |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of a file under `internal/plugins/iface/vpp` | "is reported for the affected peers" | agrees | BGP peer loading does not change |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of a file under `internal/plugins/iface/vpp` | "retries every BGP neighbour whose effective definition requires re-establishment" | agrees | BGP reload does not change |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of a file under `internal/plugins/iface/vpp` | "so the config editor adds, removes and places one member at a time" | agrees | No firewall leaf changes |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of a file under `internal/plugins/iface/vpp` | "Table-0 MPLS ingress pushes flow through" | agrees | No route or label programming changes |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of a file under `internal/plugins/iface/vpp` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Authorization does not change |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of a file under `internal/plugins/iface/vpp` | "A BGP prefix-list entry may name an address group" | agrees | BGP policy does not change |

## Data Flow (MANDATORY)

### Entry Point
- An operator configuration with `vpp { enabled true; ... }`, whose `vpp/lcp/netns` is omitted, empty, or a name, with or without `bgp { ... }`.
- It reaches the VPP component as the JSON `vpp` section, and `ze doctor` as the config tree.

### Transformation Path
1. **Schema:** the YANG leaf declares the default `""`. Validation and commit accept an omitted leaf as before.
2. **Settings:** `ParseSettings` starts from an empty `LCP.Netns`, and `parseLCP` replaces it when the leaf is present. `Validate` runs `validateNetns` when LCP is enabled.
3. **startup.conf:** `GenerateStartupConf` omits `default netns` for an empty name, so VPP holds no default namespace.
4. **Pair creation and readback:** `SetupLCPPair` sends an empty namespace. VPP creates the TAP in its own namespace, which is Ze's when Ze starts VPP. `GetLCPPair` reads an empty namespace back and matches it.
5. **Doctor:** `checkVPPLCPNetns` reads an omitted leaf as empty and returns no finding. Any other value takes the existing marker, BGP and host paths.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Operator config to `internal/component/vpp` | JSON section to `ParseSettings` | Yes (read 2026-12-21) |
| `internal/component/vpp` to the VPP process | the `linux-cp` section of `startup.conf`, read by VPP's `lcp_itf_pair_config` | Yes (read 2026-12-21, vendored v25.10 and upstream v26.06) |
| `internal/component/vpp` to `internal/plugins/iface/vpp` | `GetActiveLCPSettings` | Yes (read 2026-12-21) |
| `internal/plugins/iface/vpp` to the VPP binary API | `LcpItfPairAddDel`, `LcpItfPairGetV2` | Yes (read 2026-12-21) |
| Config tree to `ze doctor` | `checkVPPLCPNetns` | Yes (read 2026-12-21) |

### Changed-Wire Census

No wire changes: no protocol message, RPC envelope, binary API message or config grammar changes format. Only the value an omitted leaf stands for changes.

**Search evidence:** `git grep` over `internal/`, `test/`, `docs/`, `ai/`, `website/`, `plan/` and `third_party/vpp-linux-cp/` for `"dataplane"`, `LCP.Netns`, `GetActiveLCPSettings`, `lcpPairNetns`, `default netns`, `validateNetns` and `doctor-vpp-lcp-netns`, with `ParseSettings` and `lcp_itf_pair_create` as known hits. Every carrier already takes an empty namespace in its present format: the `startup.conf` line is optional, the `Netns` string field of the two binary API messages may be empty, and the leaf keeps its name and its string type.

### Integration Points
- The `vpp/lcp/netns` leaf in `ze-vpp-conf.yang` - the default that validation, CLI help and the schema readers see.
- `ParseSettings` - the seed the running component uses when the section carries no `netns`.
- `checkVPPLCPNetns` - the fallback `ze doctor` uses when the tree carries no `netns`.
- `doctor-vpp-lcp-netns` - the text `ze show diagnostic` prints.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The value still flows from YANG through `ParseSettings` to `startup.conf` and the interface backend |
| No unintended coupling (components stay isolated) | Yes | BGP and `internal/core/network` are untouched |
| No duplicated functionality (extends existing, does not recreate) | Yes | The empty-namespace path already exists in every consumer |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Configuration and doctor paths only |
| Registration over hardcoding, outbound (`ai/rules/plugins.md`) | Yes | No command, handler or core switch case is added |
| Registration over hardcoding, inbound (`ai/rules/principles.md`) | Yes | No new name is introduced, so no list has one to learn |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | With no `default netns` line and an empty per-pair namespace, VPP creates the TAP in its own namespace | `lcp_get_default_ns`, `lcp_set_default_ns` and `lcp_itf_pair_create` in `third_party/vpp-linux-cp/src/` (v25.10), and the same functions in upstream VPP v26.06 | TAPs would land elsewhere, or pair creation would fail | Source read of both versions. `TestVPPBondLACPDeployment` creates a pair with an empty namespace on real VPP v26.06; it does not check which namespace holds the TAP | confirmed by source |
| A-2 | An empty string default is valid on a `string` leaf in Ze's schema builder | `validateLeafDefaults` and `checkModuleDefault` in `internal/component/config/yang_schema.go`; `internal/component/config/system/yang/ze-system-conf.yang` already declares one | The schema would record a build error | The config and VPP unit tests | confirmed by read |
| A-3 | Nothing outside the two changed subsystems and `test/ui/doctor-vpp-lcp-netns.ci` relies on an omitted leaf meaning `"dataplane"` | The search under Changed-Wire Census: the PPPoE and LCP readback fixtures and `test/parse/vpp-config-full.ci` set the name, `test/parse/vpp-config-minimal.ci` only validates | Another test turns red | The scoped tests | confirmed by search |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A configuration that omits the leaf and expects `"dataplane"` now gets its TAPs in the host namespace | The four tests that pin the old default turn red until updated | Thomas ruled for the change, and no release has shipped VPP. An operator who wants the isolation writes `netns dataplane` |
| R-2 | The reworded description breaks the advice rules | `TestDoctorLCPNetnsCodeDescription` or `TestDoctorLCPNetnsRemediation` turns red | Keep both remedies and never advise `"host"` or `"root"` |
| R-3 | The functional tests cover only one of the silent and warning paths | One of the two `.ci` files is missing | `doctor-vpp-lcp-netns.ci` sets `netns dataplane`; `doctor-vpp-lcp-netns-default.ci` omits the leaf |
| R-4 | With the new default, VPP's `linux-nl` plugin follows the host's route changes. It copies unicast routes through an LCP TAP, and every blackhole, unreachable and prohibit route, into the VPP FIB under a source that outranks Ze's own (`fibSourcePriority` in `internal/plugins/fib/vpp/routesource.go`). The cited Facts rows give the details, read from source and not run | A route in VPP's FIB from source `lcp-rt` or `lcp-rt-dynamic` hides the `ze-fib-vpp` one | Owned by `plan/post-release/features/spec-vrf.md` (its R-2 and AC-9), which must settle it for the pinned v26.06. Land this change with or after that fix (Landing order). An explicit `vpp.lcp.netns` keeps the plugin off the host's routes |
| R-5 | A TAP takes the Ze interface's name, so in the host namespace it can meet a kernel device that already has that name. Not tested | LCP pair creation fails at apply for that interface | Rename the Ze interface or remove the leftover device |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | On a VPP configuration that omits the leaf: LCP pairs fail to be created or land where Ze cannot bind, or `ze doctor` reports a sound configuration, or stays silent on an explicit name |
| How is it reverted? | One commit revert. An operator can also set `vpp.lcp.netns dataplane`. No stored state changes |
| Who else touches this path? | `plan/post-release/features/spec-vrf-0-umbrella.md`, `plan/post-release/features/spec-vrf.md` and `plan/post-release/features/spec-vrf-management-listeners.md` need this default. `plan/post-release/features/spec-pppoe-vpp-dataplane.md` still names `dataplane` as the default in its reading notes and its A-5 (Owed corrections) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze doctor config <file>` with `bgp` and `vpp { lcp { enabled true } }`, `netns` omitted | → | `checkVPPLCPNetns` with the omitted-leaf fallback | `test/ui/doctor-vpp-lcp-netns-default.ci` |
| `ze doctor config <file>` with `bgp` and `vpp { lcp { enabled true; netns dataplane } }` | → | `checkVPPLCPNetns` to `lcpNetnsConfigDiagnostic` | `test/ui/doctor-vpp-lcp-netns.ci` |
| A delivered `vpp { enabled true }` section, `lcp.netns` omitted | → | `ParseSettings` to `GenerateStartupConf` | `TestManagedStartupDefaultsAndExplicitHugepagesPreserveOutput` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | The `vpp/lcp/netns` leaf of the VPP YANG schema | The leaf has the default `""`, the schema builds, and its description and help say that an omitted or empty leaf leaves the LCP TAPs in VPP's own namespace | Explicit names stay valid, because an operator may run Ze inside a named namespace |
| AC-2 | `ParseSettings` given an enabled VPP section, with no `lcp` block or with one that omits `netns` | `LCP.Netns` is empty, `Validate` accepts it, and `GenerateStartupConf` writes a `linux-cp` section that holds `lcp-sync` and `lcp-auto-subint` and no `default netns` line | An explicit name is kept as written and still gives `default netns <name>`, for the same operator |
| AC-3 | `ze doctor` given `bgp` and `vpp { lcp { enabled true } }` with `netns` omitted | `ze doctor` prints its complete JSON report, `checkVPPLCPNetns` returns zero findings even when the namespace directory can be probed, and the report holds no `doctor-vpp-lcp-netns` | Other doctor findings stay, such as `doctor-vpp-lcp-plugin`, because they report other conditions |
| AC-4 | `ze doctor` given `bgp` and an explicit `netns dataplane`, `netns host` or `netns root` | `dataplane` gives `doctor-vpp-lcp-netns` with the name and "is not root-reachable", and on Linux a second finding when the namespace is absent. `host` and `root` give the one marker warning. `ze show diagnostic doctor-vpp-lcp-netns` prints both working remedies and the new default | These warnings stay because Ze still runs in one namespace and cannot bind in another |
| AC-5 | `docs/guide/vpp.md` and `docs/research/vpp-deployment-reference.md` after the change | Both pages state that `vpp.lcp.netns` defaults to empty, VPP's own namespace, and name `network { instance }` as the way routing is separated. Both say which interface kinds have an LCP pair, and the other rows of Owed corrections are done. Neither page, nor the doctor code description, says that netns-aware BGP binding is specced | The IPng reference values keep `dataplane`, because they describe IPng's deployment and not Ze's default |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|---------------------|-----------------------|
| 1 | Enables VPP and BGP without naming a namespace, and runs `ze doctor` | YANG default to `ParseSettings` to `startup.conf`, and config tree to `checkVPPLCPNetns` | `test/ui/doctor-vpp-lcp-netns-default.ci`, `TestManagedStartupDefaultsAndExplicitHugepagesPreserveOutput` |
| 2 | Sets `netns dataplane` beside BGP and runs `ze doctor` | config tree to `checkVPPLCPNetns` to the warning with both remedies | `test/ui/doctor-vpp-lcp-netns.ci`, `TestDoctorLCPNetnsIsolated` |
| 3 | Runs `ze show diagnostic doctor-vpp-lcp-netns` after that warning | the registered code description | `TestDoctorLCPNetnsCodeDescription` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestParseSettings` (minimal case) | `internal/component/vpp/config_test.go` | An omitted leaf parses as empty (AC-2) | update |
| `TestEmptyNetnsSurvivesParseAndValidate` | `internal/component/vpp/config_test.go` | Omitted and empty both parse as empty and validate; an explicit name is kept (AC-2) | update |
| `TestManagedStartupDefaultsAndExplicitHugepagesPreserveOutput` | `internal/component/vpp/managed_startup_test.go` | The default output has no `default netns` line (AC-2) | update |
| `TestGenerateStartupConfEmptyNetnsOmitsDirective` and the explicit `dataplane` cases | `internal/component/vpp/startupconf_test.go` | An explicit name still gives `default netns <name>` (AC-2) | keep |
| `TestDoctorLCPNetnsDefaultSilent` | `internal/plugins/iface/vpp/register_test.go` | Takes the place of `TestDoctorLCPNetnsDefaultIsolated`, whose asserted default Thomas's ruling reverses: an omitted leaf gives no finding, with a live probe directory (AC-3) | replace |
| `TestDoctorLCPNetnsIsolated`, `TestDoctorLCPNetnsRootMarkerWarns`, `TestDoctorLCPNetnsMarkerWithLiveProbe`, `TestDoctorLCPNetnsEmptyLeafSilent`, `TestDoctorLCPNetnsNoBGP`, `TestDoctorLCPNetnsDisabled`, `TestDoctorLCPNetnsAbsentFromHost`, `TestDoctorLCPNetnsPresentOnHost`, `TestDoctorLCPNetnsProbeError`, `TestDoctorLCPNetnsRemediation`, `TestDoctorLCPNetnsCodeDescription` | `internal/plugins/iface/vpp/register_test.go` | The behavior for explicit values does not change (AC-4) | keep |

### Boundary Tests (numeric inputs)
N/A: no numeric input changes. `TestValidateNetnsRefusesWhatVPPCannotCarry` covers the string limits of `validateNetns`.

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `doctor-vpp-lcp-netns-default` | `test/ui/doctor-vpp-lcp-netns-default.ci` | `ze doctor` on BGP and VPP with the leaf omitted prints its report without `doctor-vpp-lcp-netns` (AC-3). A positive assertion on the report keeps the rejection from passing on empty output | new |
| `doctor-vpp-lcp-netns` | `test/ui/doctor-vpp-lcp-netns.ci` | `ze doctor` on BGP and VPP with `netns dataplane` prints the warning (AC-4). The file's header comments, which explain why it omits the leaf, change with it | update |

### Interop Tests
N/A (Scope: config): no wire-visible behavior changes.

## Subsystems changed
- `internal/component/vpp` - the default, description and `ze:help` of `vpp/lcp/netns` in the component's YANG module, the omitted-leaf seed in the settings parser, and the comment that states it.
- `internal/plugins/iface/vpp` - the omitted-leaf fallback of the `vpp-lcp-netns` doctor check, and the description of the `doctor-vpp-lcp-netns` code.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/component/vpp/yang/ze-vpp-conf.yang`: default, description and help. No new leaf |
| YANG validation constraints | No | `validateNetns` keeps the accepted set, and an empty value is valid |
| YANG custom validators | No | None added |
| CLI commands/flags | No | None changed |
| CLI grammar (keyword before value) | No | None changed |
| Editor autocomplete | No | The leaf's path and type do not change |
| Functional test for new RPC/API | Yes | The two `test/ui` files of the TDD plan |
| Pipe completeness | No | No output handler changes |
| Env var registration | No | None changed |
| Doctor check for runtime dependencies | Yes | The existing `vpp-lcp-netns` check takes the new default |
| Doctor code per problem class | Yes | The existing `doctor-vpp-lcp-netns` description changes. No new problem class |
| Prometheus counters/metrics | No | None changed |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP protocol surface changes |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | A default changes; no feature is added |
| 2 | Config syntax changed? | No | The leaf and its syntax do not change |
| 3 | CLI command added/changed? | No | None |
| 4 | API/RPC added/changed? | No | None |
| 5 | Plugin added/changed? | No | None |
| 6 | Has a user guide page? | Yes | `docs/guide/vpp.md`: "How the two halves fit together", the leaf table row, the source anchor that quotes the default, and the `(netns)` row of Implementation status |
| 7 | Wire format changed? | No | See Changed-Wire Census |
| 8 | Plugin SDK/protocol changed? | No | None |
| 9 | RFC behavior implemented, changed, or newly proven? | N-A | Not a protocol change |
| 10 | Test infrastructure changed? | No | None |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | `docs/comparison.md`, `website/compare/bgp.md` and `website/compare/nos.md` name no LCP namespace |
| 12 | Internal architecture changed? | Yes | `docs/research/vpp-deployment-reference.md`: `### Network Namespace` and the diagram under `### Architecture`. The IPng tables stay |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | The code's name and registration do not change |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `docs/guide/vpp.md` and `docs/research/vpp-deployment-reference.md` change. `ai/rules/repo-maintenance.md` and `docs/architecture/doctor-and-health-checks.md` state no LCP default and do not change |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/vpp.md`: check its VPP examples against the new default |
| 18 | Does a page written only for the website cover this area? | No | `website/labs/vpp-dataplane/` and `website/use-cases/fttp-cpe/` cover VPP and name no LCP namespace |

### Owed corrections
Text that is wrong today, or that this change makes wrong, outside the namespace passages named above. The documentation phase corrects each one.

| Page | What it says | What it must say |
|------|--------------|------------------|
| `docs/guide/vpp.md`, "How the two halves fit together" | LCP "mirrors every VPP interface as a TAP device" | Ze creates LCP pairs for dummy and bond interfaces, plus any kind added by the time this lands |
| `docs/research/vpp-deployment-reference.md`, `### Architecture` | "LCP creates TAP mirrors in Linux for every VPP interface" | The same |
| `plan/post-release/features/spec-pppoe-vpp-dataplane.md`, the `docs/guide/vpp.md` constraint in Required Reading, and A-5 | `vpp.lcp.netns` has the default `dataplane` | The default is empty, VPP's own namespace. Nothing is owed if that spec has closed by then |

## Design presentation

### What changes
An omitted `vpp.lcp.netns` now means VPP's own namespace, the one Ze runs in when it starts VPP, instead of a namespace called `dataplane`. The LCP TAPs of VPP interfaces and Ze's routing protocols then share a namespace with no setting, and `ze doctor` stops reporting a configuration that never named one. An explicit name, `dataplane` included, works and warns exactly as before.

This does not by itself give every VPP interface a TAP: Ze creates LCP pairs for dummy and bond interfaces today, and `plan/post-release/features/spec-vrf.md` adds Ethernet and VLAN. It also has one consequence that spec must settle: VPP's `linux-nl` plugin will follow the host's route changes and can copy some of those routes into VPP ahead of Ze's own (R-4). The agent recommendation is to land this change with or after that fix.

### Before and after
1. **BGP and VPP with `vpp { enabled true; lcp { enabled true } }`, no `netns`:**
   - **Before:** `startup.conf` holds `default netns dataplane`. The TAPs go to `/var/run/netns/dataplane`, where Ze cannot bind, or pair creation fails when it is absent. `ze doctor` reports `doctor-vpp-lcp-netns`.
   - **After:** `startup.conf` holds no `default netns` line. The TAPs are in VPP's own namespace, where Ze binds. `ze doctor` does not report `doctor-vpp-lcp-netns`.
2. **The same with an explicit `netns dataplane`:**
   - **Before:** `default netns dataplane`, and the `doctor-vpp-lcp-netns` warning.
   - **After:** unchanged.
3. **`ze show diagnostic doctor-vpp-lcp-netns`:**
   - **Before:** says that netns-aware BGP binding is specced but not implemented.
   - **After:** says that the leaf defaults to empty, that any name puts the TAPs outside Ze's namespace, and gives the same two remedies: leave the leaf empty, or run Ze in the named namespace.

### Alternatives set aside
| Alternative | Why set aside |
|-------------|---------------|
| Keep `"dataplane"` and add a BGP-only `bgp { listen { netns } }` leaf | Rejected by Thomas on 2026-11-24. It would also cover BGP alone |
| Keep `"dataplane"` and give Ze a full-stack `netns <name> { ... }` wrapper | Dropped by Thomas on 2026-12-21 in favor of `network { instance }` (`plan/post-release/features/spec-vrf-0-umbrella.md`) |
| Remove `vpp.lcp.netns` | It would take the setting from operators who run Ze inside a named namespace, as IPng runs its daemons |

### Documents departed from
1. `docs/guide/vpp.md`, section `How the two halves fit together`, states: "LCP creates them in the namespace named by `vpp.lcp.netns`, which defaults to `dataplane`, following the IPng production convention that isolates the forwarding plane from the management plane." After this work it states that the leaf defaults to empty, so the TAPs are in VPP's own namespace, where Ze binds; that a name still puts them under `/var/run/netns/<name>` and is reported by `ze doctor`; and that routing is separated with `network { instance }`, not with namespaces.
2. `docs/research/vpp-deployment-reference.md`, section `Network Namespace`, states: "All LCP TAPs are created in the `dataplane` netns. This isolates the forwarding plane from the management plane. Ze's BGP reactor, SSH, web UI all run in this netns." After this work it keeps `dataplane` as IPng's deployment and states Ze's default beside it: the TAPs are in VPP's own namespace, with Ze's protocols.

### Choices for Thomas
none

## Implementation Steps

1. **Phase 1: Wiring (failing tests first)** -- update the four tests that pin the old default, and add `test/ui/doctor-vpp-lcp-netns-default.ci`.
   - Tests: `TestParseSettings`, `TestEmptyNetnsSurvivesParseAndValidate`, `TestManagedStartupDefaultsAndExplicitHugepagesPreserveOutput`, `TestDoctorLCPNetnsDefaultSilent`, `test/ui/doctor-vpp-lcp-netns-default.ci`
   - Verify: each fails while the default is still `"dataplane"`. `test/ui/doctor-vpp-lcp-netns.ci`, with its explicit name, passes before and after.
2. **Phase 2: The default** -- change the three defaults together, the comments that state them, and the code description.
   - Tests: those of Phase 1, and the tests the plan marks `keep`
   - Verify: the main thread runs `./le test unit pkg path ./internal/component/vpp/`, `./le test unit pkg path ./internal/plugins/iface/vpp/`, `./le test unit pkg path ./internal/component/config/`, `./le yang glue check`, `./le test functional ui`, and `./le go lint run` with the scope of each changed package.
3. **Phase 3: Documentation** -- update the two pages of the documentation checklist and make the owed corrections.
   - Verify: the main thread runs `./le doc check all`.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | The YANG leaf, `ParseSettings` and `checkVPPLCPNetns` agree on `""` |
| Feature completeness | An omitted leaf is clean in both `startup.conf` and `ze doctor`; an explicit name still reaches both |
| Correctness | No remaining comment, help text or page says that an omitted leaf means `"dataplane"`, or that netns-aware BGP binding is specced |
| Data flow | No edit in BGP or `internal/core/network` |
| Operator errors and doctor codes | The description and messages satisfy `lcpNetnsRequiredAdvice` and `lcpNetnsBannedAdvice`, and every finding carries its fix |
| Rule: `ai/rules/testing.md` | The replaced doctor test and the changed `.ci` file keep the coverage of the explicit value |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Empty YANG default | `./le test unit pkg path ./internal/component/config/` and `./le yang glue check` |
| `startup.conf` with no `default netns` by default | `./le test unit pkg path ./internal/component/vpp/` |
| Doctor check silent on an omitted leaf, warning on explicit values | `./le test unit pkg path ./internal/plugins/iface/vpp/` |
| Both doctor paths from the command line | `./le test functional ui` |
| Pages and anchors consistent | `./le doc check all` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | `validateNetns` refuses the same names as before |
| Isolation an operator asked for | An explicit name is never replaced by the default |
| Exposure from the new default | Services that listen on all addresses in the host namespace become reachable through the TAPs. The guide states where the TAPs are, so the operator can filter them |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation or YANG schema error | Fix in Phase 2 |
| An advice test fails | Fix the wording in the doctor code description |
| Another test assumed the old default | Read it: change it if it tests the default, and give it an explicit name if it tests isolation |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights
- VPP resolves the namespace on two levels: an empty per-pair namespace falls back to the global `default netns`. Both must be empty for a TAP to stay in VPP's own namespace, and Ze derives both from this one leaf.
- `linux-nl` follows the same global default, so the leaf decides which namespace's routes that plugin follows as well as where the TAPs are (R-4).

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Default `vpp.lcp.netns` to `""` | Keep `"dataplane"` with a BGP-only leaf, or with a full-stack wrapper | Thomas's ruling of 2026-11-24. He dropped the wrapper on 2026-12-21, and the VRF umbrella builds on this default |
| Two `.ci` files, one per value of the leaf | Both commands in one file | Each file delivers one configuration and has one verdict, so the silent case cannot be hidden by the warning case |

## Known Limitations
- Ze binds in one namespace. An operator who sets a non-empty `vpp.lcp.netns` must run Ze inside it.
- LCP pairs exist for dummy and bond interfaces only, until `plan/post-release/features/spec-vrf.md` adds Ethernet and VLAN.
- With the new default, `linux-nl` follows the host's route changes, and its copies outrank Ze's routes until the same spec settles it (R-4).

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of feature code, not only tests
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry positive testable assertions and Permitted Survivors
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist and Documentation Update Checklist answered Yes/No/N-A with evidence

### Goal Gates (MUST pass)
- [ ] AC-1..AC-5 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests of Implementation Steps pass, run in the main checkout by the main thread
- [ ] Feature code integrated (`internal/component/vpp`, `internal/plugins/iface/vpp`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional `.ci` tests pass (`doctor-vpp-lcp-netns-default.ci` and `doctor-vpp-lcp-netns.ci`)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `./le spec review record`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/features/spec-bgp-netns.md` only, in the same `./le commit create` script

## Review Gate

### Run 1 (initial)
| # | Severity | Finding | Location | Action |
|---|----------|---------|----------|--------|

### Final status
- [ ] `/ze-review` re-run shows 0 BLOCKER, 0 ISSUE
- [ ] All NOTEs recorded above (or explicitly "none")
