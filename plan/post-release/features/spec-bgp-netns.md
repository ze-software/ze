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

Per Thomas's 2026-11-24 ruling, change the default to `""` in all three places. With an empty value Ze names no namespace, so VPP decides. When Ze wrote `startup.conf`, VPP holds no default either, and the TAPs stay in the namespace VPP runs in, which is Ze's own when Ze starts VPP. When the operator wrote `startup.conf` (`vpp.external true` today), its `default netns`, if it has one, still takes the TAPs. In that case Ze must read the pairs back as VPP reports them, and `ze doctor` must name the namespace they landed in. Update the doctor code's description, the tests and the documentation with it. An explicit non-empty `vpp.lcp.netns` keeps its behavior, its validation and its doctor warnings, for named namespaces and for the `"host"` and `"root"` markers.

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
- When Ze wrote `startup.conf`, the runtime already supports an empty namespace: `validateNetns` accepts it, `GenerateStartupConf` omits `default netns`, `lcpPairNetns` sends an empty field, `GetLCPPair` matches it, and `checkVPPLCPNetns` is silent on it.
- When the operator wrote `startup.conf` with a `default netns`, it does not: VPP puts the TAP in that namespace and reports its name, `GetLCPPair` refuses the name because it differs from the empty setting, and `ze doctor` says nothing. Today's default hides this whenever the operator's namespace is also called `dataplane`.
- What remains is the three `"dataplane"` defaults, the readback and doctor behavior for that second case, comments and descriptions, tests, and the documentation pages.
- An omitted leaf and an empty leaf mean the same thing after this change. They differ today.
- LCP pairs exist today for dummy and bond interfaces only. Ethernet and VLAN pairs arrive with `plan/post-release/features/spec-vrf.md` (its AC-10), so this change alone does not let BGP bind on every VPP interface.

## Current Behavior (MANDATORY)

**Source files read (against the working tree on 2026-12-21):**

- [ ] `internal/component/vpp/yang/ze-vpp-conf.yang` - the leaf `vpp/lcp/netns` is a `string` with default `"dataplane"`. Its description says that an absent leaf seeds `"dataplane"` while an empty one omits the line, and its `ze:help` says that routing daemons run in this namespace.
- [ ] `internal/component/vpp/config.go` - `ParseSettings` seeds `LCP.Netns` with `"dataplane"`. `parseLCP` overwrites the seed when the leaf is present, an empty value included. `validateNetns` accepts an empty name, and refuses path separators, spaces, unprintable characters and names over 255 bytes. Its comment says an omitted leaf still means `"dataplane"`.
- [ ] `internal/component/vpp/startupconf.go` - `GenerateStartupConf` writes `default netns <name>` for a non-empty name and omits the line for an empty one. With LCP enabled it also loads `tap_plugin.so`, `linux_cp_plugin.so` and `linux_nl_plugin.so`.
- [ ] `internal/plugins/iface/vpp/lcp.go` - `SetupLCPPair` and `RemoveLCPPair` send `lcpPairNetns` of the setting: empty, `"host"` and `"root"` become empty, and any other name passes through.
- [ ] `internal/plugins/iface/vpp/lcp_query.go` - `GetLCPPair` refuses a pair whose reported namespace differs from the configured one. Empty matches empty, so an empty setting refuses every pair that VPP placed in its own default namespace.
- [ ] `internal/component/vpp/vpp.go` - with `vpp.external true`, `Run` writes no `startup.conf` and `runOnce` starts no VPP. The LCP settings are published to the interface backend in both modes.
- [ ] `internal/component/iface/lcp_pair.go`, `internal/component/l2tp/pppoe/dataplane/vpp/prepare.go`, `internal/component/l2tp/pppoe/dataplane/vpp/prepare_linux.go` - the PPPoE access path is the one production caller of `GetLCPPair`. It validates the reported namespace, opens it by name, and reads the TAP there, so it works in any namespace VPP reports.
- [ ] `internal/component/l2tp/pppoe/subsystem_access.go` - `prepareAccessConfiguration` refuses PPPoE accesses whose control namespaces differ from each other.
- [ ] `internal/component/doctor/registry.go` - `RunRuntimeChecks` runs the `runtime` doctor checks in the daemon only. They read live state, and may use the saved configuration only to agree with a check that read the same file.
- [ ] `internal/plugins/iface/vpp/lcp_query_test.go` - covers the readback of a matching name, of a wrong name under an explicit setting, and of an empty name under an empty setting. No test covers a reported name under an empty setting.
- [ ] `internal/plugins/iface/vpp/doctor.go` - `checkVPPLCPNetns` reads the configuration and the host's namespace directory, never the running VPP. It uses `"dataplane"` when the leaf is omitted. It is silent on an empty value, gives a marker one warning, warns on any other name when `bgp` is configured, and on Linux warns when the named namespace is absent or cannot be probed.
- [ ] `internal/plugins/iface/vpp/register_doctor_codes.go` - the description of `doctor-vpp-lcp-netns` says netns-aware BGP binding is "specced but not implemented". That is no longer true: the wrapper that would have done it was dropped on 2026-12-21.
- [ ] `internal/component/bgp/reactor/reactor.go`, `internal/core/network/network.go` - `newListenerFactory` and `RealListenerFactory.Listen` bind in the namespace the Ze process runs in.
- [ ] `internal/component/iface/config_apply.go`, `internal/component/iface/config_bond_apply.go`, `internal/component/iface/register_kind_dummy.go` - the callers of `SetupLCPPair`, for dummy and bond interfaces.
- [ ] `internal/component/vpp/config_test.go`, `internal/component/vpp/managed_startup_test.go`, `internal/plugins/iface/vpp/register_test.go`, `test/ui/doctor-vpp-lcp-netns.ci` - pin `"dataplane"` as the meaning of an omitted leaf.
- [ ] `docs/guide/vpp.md`, `docs/research/vpp-deployment-reference.md` - document `"dataplane"` as the default. The guide also describes BGP binding inside a named namespace as specced.

**Behavior to preserve:**

- An explicit non-empty `vpp.lcp.netns` keeps its name through parsing, validation, `default netns <name>` in `startup.conf`, pair creation and pair readback. A pair that VPP reports in any other namespace is still refused.
- An explicit empty `vpp.lcp.netns` parses as empty, passes validation, omits `default netns` from a `startup.conf` that Ze writes, and gives no finding from `checkVPPLCPNetns`.
- `"host"` and `"root"` get the single marker warning, without the host probe. Any other name gets the BGP warning when `bgp` is present and the host warning on Linux when its namespace is absent or cannot be probed.
- Every existing `doctor-vpp-lcp-netns` text satisfies `lcpNetnsRequiredAdvice` and `lcpNetnsBannedAdvice` in `register_test.go`: it names the leaf and both working remedies, and never advises `"host"` or `"root"`.
- `vpp.lcp.enabled false` skips namespace validation, omits the `linux-cp` and `linux-nl` sections, and yields no `doctor-vpp-lcp-netns` finding.
- BGP listener code is untouched.

**Behavior to change:**

| # | Change | Producer | Why |
|---|--------|----------|-----|
| 1 | The default of `vpp/lcp/netns` becomes `""`, and its description and `ze:help` say so | `internal/component/vpp/yang/ze-vpp-conf.yang` | The 2026-11-24 ruling |
| 2 | The omitted-leaf seed becomes `""`, and the `validateNetns` comment follows | `ParseSettings` in `internal/component/vpp/config.go` | Omitting the leaf must omit `default netns` |
| 3 | The omitted-leaf fallback becomes `""`, and the comment beside it follows | `checkVPPLCPNetns` in `internal/plugins/iface/vpp/doctor.go` | A default configuration must not be reported |
| 4 | The code description drops the "specced" claim, states the default, and describes a VPP whose own `startup.conf` names a namespace | `internal/plugins/iface/vpp/register_doctor_codes.go` | No spec for netns-aware binding exists any more, and row 6 reports under this code |
| 5 | With an empty setting, readback accepts the namespace VPP reports and returns that name. With an explicit setting it still demands that name | `GetLCPPair` and `lcpPairFromDetails` in `internal/plugins/iface/vpp/lcp_query.go` | An empty setting asks for no namespace, so no reported name contradicts it. The PPPoE caller needs the real name, and refusing it would break PPPoE over an operator's VPP |
| 6 | A new `runtime` doctor check, `vpp-lcp-netns-observed`, reads each LCP pair Ze created. It warns under `doctor-vpp-lcp-netns` when the running setting is empty and VPP placed a pair in a named namespace that Ze does not run in. It reads live state only, never the saved configuration. The next section specifies it | `internal/plugins/iface/vpp/doctor.go` | Ze cannot read the operator's `startup.conf`, but it can read where VPP put the TAPs |

### The runtime check `vpp-lcp-netns-observed`

This check, and every choice in this section, is the design's own, not a ruling of Thomas's.

**What it reads.** Four live facts, all in the daemon's process: the running LCP setting (`GetActiveLCPSettings`), the pairs the active VPP backend recorded when it created them, VPP's answer for each pair, and the network namespace Ze runs in. It ignores the configuration tree the doctor hands it, so it gives the same answer when it is handed none. It reports nothing when the setting is unavailable, when LCP is disabled, when the setting is not empty (`checkVPPLCPNetns` judges those values), when the active backend is not VPP's, and when Ze created no pair. The interface plugin declares `RunsInProcessOnly`, so the backend and its records are in the daemon's process, which is where this check runs.

**How it finds each pair.** The backend records a pair under the Ze interface name, with the TAP name it asked for. `GetLCPPair` takes VPP's native name instead (`BondEthernet0` for a bond, `loop0` for a dummy once its link has been read), so a call with the Ze name would fail on a healthy pair. The check does not translate names. It takes the VPP interface index that the backend's name map holds for the Ze name, and reads the pair by that index through the same exchange `GetLCPPair` uses. It then requires the TAP name VPP reports to be the recorded one, so an index that a restarted VPP gave to another interface is never taken for Ze's pair.

**How it decides that a named namespace is Ze's own.** It compares the identity (device and inode) of `/var/run/netns/<name>` with that of the namespace of the thread that runs the check. The process's main thread is not used, because a worker that entered another namespace may have left it there. Names are not compared, because one namespace can have several.

**What it answers.** Every finding is a warning.

| VPP's answer | Finding | `fix` |
|--------------|---------|-------|
| No namespace name | None | - |
| A name that is Ze's own namespace | None | - |
| A name that is another namespace | One for each namespace, naming its interfaces | When something else starts VPP: `sudo sed -i 's/default netns [^ }]*//' /etc/vpp/startup.conf && sudo systemctl restart vpp`. When Ze starts VPP: the restart of Ze that `privilege.RestartRemedy` gives |
| A name Ze cannot compare: `/var/run/netns/<name>` is absent or unreadable, or the name breaks the limits of `validateNetns` | One for each name. It says that Ze cannot tell whether it runs there, and why. It does not claim that a service is unreachable | `sudo ip netns identify <pid>`, with the process number of the running Ze. It prints the names of the namespace Ze runs in |
| No answer, an error, or another TAP name | One for all such pairs, naming the interfaces and the cause. It does not claim that a pair is misplaced | `vppctl show lcp`, which lists the pairs VPP holds |

The third row's message says, in this order: VPP created the TAPs of these interfaces in namespace `<name>`, and Ze does not run there; `vpp lcp netns` is empty, so VPP chose the namespace; a Ze service that listens on an address of those interfaces, BGP included, cannot be reached there, while PPPoE access is not affected; and the two remedies. The first remedy is to remove `default netns` from the `linux-cp` section of VPP's `startup.conf` and restart VPP, which stops its forwarding while it restarts. The second is to run Ze in that namespace. When Ze starts VPP its file holds no such line, so the default was changed on the running VPP, and the first remedy is to restart Ze.

The third row's `fix` clears the problem, because VPP then holds no default and Ze creates the pairs again when it reconnects. The file and the unit are those of VPP's own packages (Facts of the deployment reference). Ze does not know the path or the unit of any other installation, so the message also states the remedy in words. The `fix` of the last two rows answers the question Ze could not, because nothing is yet known to need clearing. The existing `vpp-lcp-plugin` check does the same with `vppctl show plugins`.

**What it costs.** The check does not ask whether a service listens on the interface, so a router that runs only PPPoE over an operator's VPP sees the warning too. The message says that PPPoE is not affected, and a warning never makes the box not ready. The alternative, reading the live BGP state, is set aside: it would put BGP knowledge in the VPP backend, and it would miss SSH, the web interface and every other service that listens on the address.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| VPP LCP netns leaf | `internal/component/vpp/yang/ze-vpp-conf.yang` (`vpp/lcp/netns`) | Declares a string with default `"dataplane"` | Extends: the default becomes `""`, with its description and `ze:help` |
| VPP settings parser and validator | `internal/component/vpp/config.go` (`ParseSettings`, `parseLCP`, `validateNetns`) | Seeds `"dataplane"` for an omitted leaf and already accepts an empty one | Extends: the seed becomes `""`. `parseLCP` and the accepted set of `validateNetns` do not change |
| `startup.conf` generator | `internal/component/vpp/startupconf.go` (`GenerateStartupConf`) | Omits `default netns` for an empty name | Reused unchanged: `TestGenerateStartupConfEmptyNetnsOmitsDirective` covers the empty path |
| LCP pair creation and readback | `internal/plugins/iface/vpp/lcp.go` (`SetupLCPPair`, `lcpPairNetns`), `internal/plugins/iface/vpp/lcp_query.go` (`GetLCPPair`) | Sends an empty field for an empty name. Readback refuses any reported name that differs from the setting | Creation is reused unchanged. Readback is extended: an empty setting accepts the name VPP reports |
| Pair records and name map | `internal/plugins/iface/vpp/ifacevpp.go` (`lcpHosts`), `internal/plugins/iface/vpp/naming.go` (`lookupIndex`, `lookupNativeIndex`) | Hold the TAP name of each pair under the Ze interface name, and the VPP index of each Ze name and of each native name | Reused unchanged: the new check goes from the Ze name to the index |
| Operator-owned VPP | `internal/component/vpp/vpp.go` (`Run`, `GetActiveVPPExternal`), `vpp.external` | Ze writes no `startup.conf`, so the operator's `default netns` applies | Reused only to choose the `fix` of the new check. Whether rows 5 and 6 accept or report a pair depends on the empty setting and on what VPP reports, never on this mode |
| Runtime doctor checks | `internal/component/doctor/registry.go` (`RunRuntimeChecks`), `internal/core/diagnostic` (`RegisterDoctorCheck`) | Run registered checks in the daemon, over live state; `ze doctor` asks the daemon for them | Reused: the new check registers in the backend's own `vppDoctorChecks` table |
| Restart remedy | `internal/core/privilege/membership.go` (`RestartRemedy`) | Words how to restart this Ze process, under systemd or not | Reused unchanged as the `fix` when Ze starts VPP |
| Namespace of the calling thread | `internal/component/l2tp/pppoe/discovery_namespace_linux.go` (`Current`, `Named`) | Opens the calling thread's namespace and a named one for PPPoE discovery | Not called: it belongs to PPPoE and moves threads. The new check reads the same two paths and compares them, and never changes a thread's namespace |
| LCP netns doctor check and code | `internal/plugins/iface/vpp/doctor.go` (`checkVPPLCPNetns`), `internal/plugins/iface/vpp/register_doctor_codes.go` (`doctor-vpp-lcp-netns`) | Silent on an empty value, warns on every other one, and reads an omitted leaf as `"dataplane"` | Extends: the omitted leaf reads as empty, the description changes, and a second check reports what VPP did with an empty setting |
| LCP plugin doctor check | `internal/plugins/iface/vpp/doctor.go` (`checkVPPLCPPlugin`) | Probes the running VPP for `linux_cp_plugin.so` | Does not apply: it does not read the namespace |
| BGP listener factory | `internal/component/bgp/reactor/reactor.go` (`newListenerFactory`), `internal/core/network/network.go` (`RealListenerFactory`) | Binds in the namespace of the Ze process | Does not apply: the TAPs move to the namespace the listener already uses. Listeners bound to a routing instance belong to `plan/post-release/features/spec-vrf-0-umbrella.md` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | always | "Config is YANG-modeled, and `ConfigProvider` is its single authority" | agrees | The leaf keeps its one YANG definition, and the parser and the doctor check take the same default |
| `docs/research/vpp-deployment-reference.md` | Network Namespace | `// Design:` of `internal/component/vpp/config.go` and `internal/plugins/iface/vpp/lcp.go`; modified by this spec | "All LCP TAPs are created in the `dataplane` netns. This isolates the forwarding plane from the management plane. Ze's BGP reactor, SSH, web UI all run in this netns." | departs | Thomas's 2026-11-24 ruling changes the default to VPP's own namespace. The page is updated in the same change to keep `dataplane` as IPng's deployment and state Ze's default beside it |
| `docs/guide/vpp.md` | How the two halves fit together | `// Design:` of `internal/component/vpp/managed_startup_test.go`; modified by this spec | "LCP creates them in the namespace named by `vpp.lcp.netns`, which defaults to `dataplane`, following the IPng production convention that isolates the forwarding plane from the management plane." | departs | Thomas's 2026-11-24 ruling changes the default to VPP's own namespace. The page is updated in the same change |
| `docs/research/vpp-deployment-reference.md` | Architecture | `// Design:` of `internal/component/vpp/config.go` and `internal/plugins/iface/vpp/lcp.go`; modified by this spec | "VPP interface (TenGigabitEthernet3/0/0) <---> Linux TAP (in dataplane netns)" | departs | The diagram shows Ze's BGP on a TAP in `dataplane`. With the 2026-11-24 ruling the default TAP is in VPP's own namespace, so the diagram says that |
| `docs/research/vpp-deployment-reference.md` | Network Namespace | `// Design:` of `internal/plugins/iface/vpp/lcp_query.go`; modified by this spec | "explicit final reply, with matching identity and the configured global namespace." | departs | An empty setting configures no namespace, so readback has none to match and returns the one VPP reports. A name must still match (AC-6). This is the design's own choice, with its reason in Key Design Decisions |
| `docs/guide/vpp.md` | Every leaf, what it does, what it defaults to | `// Design:` of `internal/component/vpp/managed_startup_test.go`; modified by this spec | "An EMPTY value is the exception: it clears VPP's global `default netns` and the TAPs stay in VPP's own namespace. `ze doctor` reports `doctor-vpp-lcp-netns` for every other value." | departs | The 2026-11-24 ruling makes this exception the default, so the Default cell of the `vpp.lcp.netns` row, `dataplane` today, becomes empty. With an operator's `startup.conf`, an empty value clears nothing, and `ze doctor` can report it (AC-6) |
| `docs/guide/vpp.md` | Implementation status | `// Design:` of `internal/component/vpp/managed_startup_test.go`; modified by this spec | "So with the default `vpp.lcp.netns` of `dataplane`, BGP reaches an LCP TAP only if ze itself runs in that namespace (see "How the two halves fit together"). Specced, not implemented; `ze doctor` reports `doctor-vpp-lcp-netns` meanwhile." | departs | The default changes, and the work this row calls specced was dropped on 2026-12-21 |
| `ai/rules/repo-maintenance.md` | Directives | `// Design:` of `internal/plugins/iface/vpp/doctor.go` | "A change that adds or changes a surface future agents use, verify, document, or avoid MUST update its canonical discovery sources in the same work" | agrees | Both pages, their source anchors and the doctor code description change with the default, and the new runtime check is added to the "In-tree runtime check" table of `docs/architecture/doctor-and-health-checks.md` |
| `docs/architecture/doctor-and-health-checks.md` | The runtime phase: checks only the daemon runs | `// Design:` of `internal/plugins/iface/vpp/register_doctor_codes.go`; modified by this spec | "it never reads the tree as what the daemon runs" | agrees | `vpp-lcp-netns-observed` reads the running setting, the backend's pairs, VPP's answers and Ze's namespace. It ignores the tree, so a missing one hides nothing from it. Its row is added to that section's table |
| `docs/architecture/doctor-and-health-checks.md` | Every finding names the command that fixes it | `// Design:` of `internal/plugins/iface/vpp/register_doctor_codes.go` | "A doctor diagnostic carries `fix`: the command or config statement the operator runs to clear the problem, alone and with no label" | agrees | The new finding on a misplaced pair carries the command that clears it. The two findings that say Ze cannot tell carry the command that gives the missing answer. This spec does not change the `fix` of the existing findings |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | `// Design:` of files under `internal/component/vpp` | "it warns and still starts VPP" | agrees | No resource check changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of files under both directories | "the operator accepts that Ze may terminate and restart it" | agrees | Process supervision does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of files under both directories | "through a systemd unit, or by starting the binary directly" | agrees | The way VPP is started does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of files under both directories | "Ze reconnects and can read the state it configured" | agrees | An explicit name is still compared exactly. With an empty setting Ze reads the namespace VPP reports, so pairs in an operator's `default netns` stay readable (AC-6) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of files under both directories | "makes sure IGP and BGP peers are updated" | agrees | Failure reporting does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of files under both directories | "Ze continues from where it is only through form (1) below" | agrees | No liveness timer changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of files under both directories | "a systemd unit it drives does not restart VPP itself" | agrees | The restart path does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of files under both directories | "a full readback of what it installed" | agrees | A pair Ze created with an empty setting reads back in VPP's own namespace and in VPP's default namespace alike (AC-6) |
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
| `docs/research/vpp-deployment-reference.md` | Facts | `// Design:` of files under both directories | "In VPP v26.06, with no `default netns` in the `linux-cp` section and an empty `netns` in `lcp_itf_pair_add_del`, `lcp_itf_pair_create` gives `tap_create_if` no host namespace, so the TAP is created in the network namespace of the VPP process. A non-empty default is opened as `/var/run/netns/<name>`." | agrees | The new default rests on this when Ze wrote `startup.conf`: with no `default netns`, an empty value puts the TAP where VPP runs (A-1) |
| `docs/research/vpp-deployment-reference.md` | Facts | `// Design:` of files under both directories | "In VPP v26.06, `lcp_itf_pair_create` replaces an empty `netns` with the `linux-cp` default namespace before it stores the pair, and `lcp_itf_pair_details` reports the stored name. A pair created with an empty `netns` therefore reads back with the name of the default when one is set, and with an empty name when none is." | agrees | Readback and the runtime doctor check rest on this when the operator wrote `startup.conf` (A-4) |
| `docs/research/vpp-deployment-reference.md` | Facts | `// Design:` of files under both directories | "VPP v26.06 `linux_nl_plugin.so` opens its netlink sockets in the `linux-cp` default namespace, or in the network namespace of the VPP process when no default is set. It opens the notification socket when the first LCP pair is added and applies the route changes announced from then on; it dumps the routes that already exist only when it resynchronizes after a socket error." | agrees | With the new default the plugin follows the host's route changes (R-4) |
| `docs/research/vpp-deployment-reference.md` | Facts | `// Design:` of files under both directories | "VPP v26.06 `linux_nl_plugin.so` copies into the VPP FIB the Linux unicast routes whose next-hop interface maps to a VPP interface (the TAP of an LCP pair, or a VLAN or tunnel interface the plugin tracks), and the blackhole, unreachable and prohibit routes whatever their interface. It skips routes of protocol `kernel` and of the Linux `local` table. Routes of protocol `static` or lower take the FIB source `lcp-rt` at priority 0x10, and other protocols take `lcp-rt-dynamic` at 0x11. The lower priority value wins, so for the same prefix both hide a route from a source at 0x80, the priority of `FIB_SOURCE_API`." | agrees | Ze's source `ze-fib-vpp` is at 0x80, so a copied route hides Ze's for the same prefix. R-4 and Landing order cover it |
| `docs/research/vpp-deployment-reference.md` | Facts | `// Design:` of files under both directories | "VPP v26.06 can change the `linux-cp` default namespace while it runs: the handler of the API message `lcp_default_ns_set` calls `lcp_set_default_ns`, which replaces the default and touches no existing pair. `lcp_itf_pair_create` reads the default at each creation, so the new value applies only to the pairs created after it." | agrees | R-7 and the `lcp_default_ns_set` alternative rest on this. It is also why a VPP that Ze starts can report a named namespace |
| `docs/research/vpp-deployment-reference.md` | Facts | `// Design:` of files under both directories | "The systemd unit in VPP v26.06's own Debian and RPM packaging is `vpp.service`, and it starts `/usr/bin/vpp -c /etc/vpp/startup.conf`." | agrees | The `fix` of the runtime check names this file and this unit |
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
3. **startup.conf:** when Ze writes the file, `GenerateStartupConf` omits `default netns` for an empty name, so VPP holds no default namespace. With `vpp.external true` Ze writes nothing, and VPP holds the default the operator gave it, if any.
4. **Pair creation:** `SetupLCPPair` sends an empty namespace. With no default, VPP creates the TAP in its own namespace, which is Ze's when Ze starts VPP. With a default, VPP creates it there and stores that name with the pair.
5. **Pair readback:** with an empty setting, `GetLCPPair` accepts the namespace VPP reports, empty or not, and returns it. With an explicit setting it refuses any other name, as today.
6. **Doctor on the configuration:** `checkVPPLCPNetns` reads an omitted leaf as empty and returns no finding. Any other value takes the existing marker, BGP and host paths.
7. **Doctor on the running VPP:** `vpp-lcp-netns-observed` runs in the daemon and reads live state only. When LCP is enabled and the running setting is empty, it reads each pair Ze created by its VPP index, and answers as the table in "The runtime check `vpp-lcp-netns-observed`" says.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Operator config to `internal/component/vpp` | JSON section to `ParseSettings` | Yes (read 2026-12-21) |
| `internal/component/vpp` to the VPP process | the `linux-cp` section of `startup.conf`, read by VPP's `lcp_itf_pair_config` | Yes (read 2026-12-21, vendored v25.10 and upstream v26.06) |
| `internal/component/vpp` to `internal/plugins/iface/vpp` | `GetActiveLCPSettings` | Yes (read 2026-12-21) |
| `internal/plugins/iface/vpp` to the VPP binary API | `LcpItfPairAddDel`, `LcpItfPairGetV2` | Yes (read 2026-12-21) |
| Config tree to `ze doctor` | `checkVPPLCPNetns` | Yes (read 2026-12-21) |
| Daemon state to `ze doctor` | `RunRuntimeChecks`, which the daemon runs when `ze doctor` asks it | Yes (read 2026-12-21) |
| `internal/plugins/iface/vpp` to the PPPoE access path | `iface.LCPPair.Namespace` | Yes (read 2026-12-21) |

### Changed-Wire Census

No wire changes: no protocol message, RPC envelope, binary API message or config grammar changes format. Only the value an omitted leaf stands for changes.

**Search evidence:** `git grep` over `internal/`, `test/`, `docs/`, `ai/`, `website/`, `plan/` and `third_party/vpp-linux-cp/` for `"dataplane"`, `LCP.Netns`, `GetActiveLCPSettings`, `lcpPairNetns`, `default netns`, `validateNetns` and `doctor-vpp-lcp-netns`, with `ParseSettings` and `lcp_itf_pair_create` as known hits. Every carrier already takes an empty namespace in its present format: the `startup.conf` line is optional, the `Netns` string field of the two binary API messages may be empty, and the leaf keeps its name and its string type.

### Integration Points
- The `vpp/lcp/netns` leaf in `ze-vpp-conf.yang` - the default that validation, CLI help and the schema readers see.
- `ParseSettings` - the seed the running component uses when the section carries no `netns`.
- `checkVPPLCPNetns` - the fallback `ze doctor` uses when the tree carries no `netns`.
- `GetLCPPair` - the readback of the PPPoE access path. The new doctor check shares its VPP exchange (`readLCPPair`) and starts from the VPP index instead of a native name.
- `vppDoctorChecks` - the table that registers the new runtime check.
- `doctor-vpp-lcp-netns` - the text `ze show diagnostic` prints.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The value still flows from YANG through `ParseSettings` to `startup.conf` and the interface backend |
| No unintended coupling (components stay isolated) | Yes | BGP and `internal/core/network` are untouched |
| No duplicated functionality (extends existing, does not recreate) | Yes | The new check reads pairs through the exchange `GetLCPPair` already uses and reports under the existing code |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Configuration and doctor paths only |
| Registration over hardcoding, outbound (`ai/rules/plugins.md`) | Yes | The new check registers from the backend's own `vppDoctorChecks` table. No command, handler or core switch case is added |
| Registration over hardcoding, inbound (`ai/rules/principles.md`) | Yes | The one new name is the check `vpp-lcp-netns-observed`. The doctor registry finds it by phase, so no other list names it |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | With no `default netns` line and an empty per-pair namespace, VPP creates the TAP in its own namespace | `lcp_get_default_ns`, `lcp_set_default_ns` and `lcp_itf_pair_create` in `third_party/vpp-linux-cp/src/` (v25.10), and the same functions in upstream VPP v26.06 | TAPs would land elsewhere, or pair creation would fail | Source read of both versions. `TestVPPBondLACPDeployment` creates a pair with an empty namespace on real VPP v26.06; it does not check which namespace holds the TAP | confirmed by source |
| A-2 | An empty string default is valid on a `string` leaf in Ze's schema builder | `validateLeafDefaults` and `checkModuleDefault` in `internal/component/config/yang_schema.go`; `internal/component/config/system/yang/ze-system-conf.yang` already declares one | The schema would record a build error | The config and VPP unit tests | confirmed by read |
| A-3 | Nothing outside the two changed subsystems and `test/ui/doctor-vpp-lcp-netns.ci` relies on an omitted leaf meaning `"dataplane"` | The search under Changed-Wire Census: the PPPoE and LCP readback fixtures and `test/parse/vpp-config-full.ci` set the name, `test/parse/vpp-config-minimal.ci` only validates | Another test turns red | The scoped tests | confirmed by search |
| A-4 | VPP reports the default namespace's name for a pair created with an empty namespace | `lcp_itf_pair_create`, `lcp_itf_pair_add` and `send_lcp_itf_pair_details` in `third_party/vpp-linux-cp/src/` (v25.10), and the same functions in upstream VPP v26.06 | The runtime check would stay silent on a misplaced TAP, and PPPoE would look for it in the wrong namespace | Source read of both versions. `TestVPPLCPDefaultNetnsDeployment` proves it on real VPP v26.06 | confirmed by source |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A configuration that omits the leaf and expects `"dataplane"` now gets its TAPs in the host namespace | The four tests that pin the old default turn red until updated | Thomas ruled for the change, and no release has shipped VPP. An operator who wants the isolation writes `netns dataplane` |
| R-2 | The reworded description breaks the advice rules | `TestDoctorLCPNetnsCodeDescription` or `TestDoctorLCPNetnsRemediation` turns red | Keep both remedies and never advise `"host"` or `"root"` |
| R-3 | The functional tests cover only one of the silent and warning paths | One of the two `.ci` files is missing | `doctor-vpp-lcp-netns.ci` sets `netns dataplane`; `doctor-vpp-lcp-netns-default.ci` omits the leaf |
| R-4 | With the new default, VPP's `linux-nl` plugin follows the host's route changes. It copies unicast routes through an LCP TAP, and every blackhole, unreachable and prohibit route, into the VPP FIB under a source that outranks Ze's own (`fibSourcePriority` in `internal/plugins/fib/vpp/routesource.go`). The cited Facts rows give the details, read from source and not run | A route in VPP's FIB from source `lcp-rt` or `lcp-rt-dynamic` hides the `ze-fib-vpp` one | Owned by `plan/post-release/features/spec-vrf.md` (its R-2 and AC-9), which must settle it for the pinned v26.06. Land this change with or after that fix (Landing order). An explicit `vpp.lcp.netns` keeps the plugin off the host's routes |
| R-5 | A TAP takes the Ze interface's name, so in the host namespace it can meet a kernel device that already has that name. Not tested | LCP pair creation fails at apply for that interface | Rename the Ze interface or remove the leftover device |
| R-6 | An operator-owned VPP has its own `default netns`, so an empty setting does not put the TAPs where Ze runs. Without rows 5 and 6 of Behavior to change, PPPoE access preparation would fail and `ze doctor` would say nothing | `doctor-vpp-lcp-netns` naming a namespace the configuration does not name | Readback accepts and returns the name VPP reports, and the runtime check names it with both remedies: remove `default netns` from the `linux-cp` section of VPP's `startup.conf` and restart VPP, or run Ze in that namespace (AC-6) |
| R-7 | An empty setting no longer proves that all pairs share one namespace: the default of a running VPP can be changed between two pair creations (Facts of `docs/research/vpp-deployment-reference.md`) | The runtime check names more than one namespace, or PPPoE refuses the access | `prepareAccessConfiguration` already refuses PPPoE accesses in different namespaces, so discovery never runs over a mixture |
| R-8 | The runtime check warns an operator whose router runs only PPPoE and needs nothing changed | A report of a `doctor-vpp-lcp-netns` warning on a PPPoE-only router | Accepted by this design: the message says that PPPoE is not affected, and a warning leaves the box ready |
| R-9 | The `fix` for an operator's VPP edits the file and restarts the unit of VPP's own packages. On an installation laid out another way it fails, or restarts VPP without removing the line | The command fails, or the warning is still there after it | The message states the remedy in words, for whatever file and process the operator uses. When Ze starts VPP the command is never offered, because it would start a second VPP |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | On a VPP configuration that omits the leaf: LCP pairs fail to be created or land where Ze cannot bind, or `ze doctor` reports a sound configuration, or stays silent on an explicit name. Over a VPP whose own `startup.conf` names a namespace, PPPoE cannot prepare its accesses |
| How is it reverted? | One commit revert. An operator can also set `vpp.lcp.netns dataplane`. No stored state changes |
| Who else touches this path? | `plan/post-release/features/spec-vrf-0-umbrella.md`, `plan/post-release/features/spec-vrf.md` and `plan/post-release/features/spec-vrf-management-listeners.md` need this default. `plan/post-release/features/spec-pppoe-vpp-dataplane.md` still names `dataplane` as the default in its reading notes and its A-5 (Owed corrections) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze doctor config <file>` with `bgp` and `vpp { lcp { enabled true } }`, `netns` omitted | → | `checkVPPLCPNetns` with the omitted-leaf fallback | `test/ui/doctor-vpp-lcp-netns-default.ci` |
| `ze doctor config <file>` with `bgp` and `vpp { lcp { enabled true; netns dataplane } }` | → | `checkVPPLCPNetns` to `lcpNetnsConfigDiagnostic` | `test/ui/doctor-vpp-lcp-netns.ci` |
| A delivered `vpp { enabled true }` section, `lcp.netns` omitted | → | `ParseSettings` to `GenerateStartupConf` | `TestManagedStartupDefaultsAndExplicitHugepagesPreserveOutput` |
| `ze doctor` with a daemon running over a VPP that has its own `default netns`, `lcp.netns` omitted | → | `vpp-lcp-netns-observed` in the `runtime` phase, to `readLCPPair` | `TestDoctorLCPNetnsObserved` (the registered check, read from the registry the daemon runs), `TestVPPLCPDefaultNetnsDeployment` (real VPP) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | The `vpp/lcp/netns` leaf of the VPP YANG schema | The leaf has the default `""`, the schema builds, and its description and help say that an omitted or empty leaf leaves the LCP TAPs in VPP's own namespace, unless a `startup.conf` that Ze did not write names a `default netns`. The schema default, the seed of `ParseSettings` and the fallback of `checkVPPLCPNetns` are the same value | Explicit names stay valid, because an operator may run Ze inside a named namespace |
| AC-2 | `ParseSettings` given an enabled VPP section, with no `lcp` block or with one that omits `netns` | `LCP.Netns` is empty, `Validate` accepts it, and `GenerateStartupConf` writes a `linux-cp` section that holds `lcp-sync` and `lcp-auto-subint` and no `default netns` line | An explicit name is kept as written and still gives `default netns <name>`, for the same operator |
| AC-3 | `ze doctor` given `bgp` and `vpp { lcp { enabled true } }` with `netns` omitted, and no daemon running, so only the configuration is judged | `ze doctor` prints its complete JSON report, `checkVPPLCPNetns` returns zero findings even when the namespace directory can be probed, and the report holds no `doctor-vpp-lcp-netns` | Other doctor findings stay, such as `doctor-vpp-lcp-plugin` and `doctor-runtime-not-checked`, because they report other conditions. The second says that the check of AC-6 did not run |
| AC-4 | `ze doctor` given `bgp` and an explicit `netns dataplane`, `netns host` or `netns root` | `dataplane` gives `doctor-vpp-lcp-netns` with the name and "is not root-reachable", and on Linux a second finding when the namespace is absent. `host` and `root` give the one marker warning. `ze show diagnostic doctor-vpp-lcp-netns` prints both working remedies and the new default | These warnings stay because Ze still runs in one namespace and cannot bind in another |
| AC-5 | `docs/guide/vpp.md` and `docs/research/vpp-deployment-reference.md` after the change | Both pages state that `vpp.lcp.netns` defaults to empty, which leaves the TAPs in VPP's own namespace unless VPP's own `startup.conf` names a `default netns`, and name `network { instance }` as the way routing is separated. Both say which interface kinds have an LCP pair, and the other rows of Owed corrections are done. Neither page, nor the doctor code description, says that netns-aware BGP binding is specced | The IPng reference values keep `dataplane`, because they describe IPng's deployment and not Ze's default |
| AC-6 | A running VPP whose `startup.conf` Ze did not write holds `default netns dataplane`. Ze's leaf is omitted or empty, and Ze has created LCP pairs for a bond and a dummy interface | `GetLCPPair` returns each pair with the namespace `dataplane`, so PPPoE can open its control device there. `ze doctor` gives one `doctor-vpp-lcp-netns` warning that names both interfaces and `dataplane`, says that the setting is empty, says that a service listening on their addresses, BGP included, cannot be reached there and that PPPoE is not affected, and gives both remedies of R-6. Its `fix` is the command that removes the line and restarts VPP. The answer is the same with and without `bgp` in the configuration, and with no configuration tree | No warning when Ze runs in that namespace, because Ze can bind there, or when the pair is in VPP's unnamed namespace. With an explicit leaf that differs from the reported name, readback still refuses the pair, because the operator asked for one namespace and got another |
| AC-7 | The case of AC-6, but Ze cannot compare the reported namespace with its own, or cannot read a pair back | `ze doctor` gives one `doctor-vpp-lcp-netns` warning that says what Ze could not tell and why, with the matching `fix` of "The runtime check `vpp-lcp-netns-observed`". It claims neither that the pair is misplaced nor that it is sound. A healthy bond or dummy pair is never reported as unreadable | No warning when Ze has created no pair, because there is nothing to read |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|---------------------|-----------------------|
| 1 | Enables VPP and BGP without naming a namespace, and runs `ze doctor` | YANG default to `ParseSettings` to `startup.conf`, and config tree to `checkVPPLCPNetns` | `test/ui/doctor-vpp-lcp-netns-default.ci`, `TestManagedStartupDefaultsAndExplicitHugepagesPreserveOutput` |
| 2 | Sets `netns dataplane` beside BGP and runs `ze doctor` | config tree to `checkVPPLCPNetns` to the warning with both remedies | `test/ui/doctor-vpp-lcp-netns.ci`, `TestDoctorLCPNetnsIsolated` |
| 3 | Runs `ze show diagnostic doctor-vpp-lcp-netns` after that warning | the registered code description | `TestDoctorLCPNetnsCodeDescription` |
| 4 | Runs VPP from a `startup.conf` with `default netns dataplane`, points Ze at it without naming a namespace, and runs `ze doctor` | an empty field to VPP, the reported name through `readLCPPair` to the runtime check | `TestDoctorLCPNetnsObserved`, `TestVPPLCPDefaultNetnsDeployment` |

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
| `TestLCPNetnsDefaultsAgree` | `internal/plugins/iface/vpp/register_test.go`, a package that can read all three | The default is written three times, because YANG cannot name a Go value. The test reads the leaf's default from the compiled YANG module, and fails when the leaf is missing, declares no default, or declares one that is not empty. It then requires `ParseSettings` of an omitted leaf to give that value, and `checkVPPLCPNetns` on an omitted leaf to give the findings it gives for that value written out. Changing any one of the three alone turns it red (AC-1) | new |
| `TestGetLCPPairEmptySettingReturnsReportedNamespace` | `internal/plugins/iface/vpp/lcp_query_test.go` | An empty setting and a pair reported in `dataplane` give the pair with that name (AC-6) | new |
| `TestLCPPairReadRefusesIncompleteReadback` ("wrong namespace"), `TestLCPPairReadPreservesEmptyNamespace` | `internal/plugins/iface/vpp/lcp_query_test.go` | An explicit setting still refuses another name, and an unnamed namespace still reads back as empty (AC-6) | keep |
| `TestDoctorLCPNetnsObserved` | `internal/plugins/iface/vpp/register_test.go` | Finds the check in the registry's `runtime` phase and runs it over a faked pair readback. One warning for `dataplane`, with both remedies, and the `fix` of each of the two ways VPP is started. The same warning with a tree that holds `bgp`, a tree without it, and no tree. None for an unnamed namespace, for the namespace Ze runs in, with an explicit setting, with LCP disabled, or with no pair (AC-6) | new |
| `TestDoctorLCPNetnsObservedNativeNames` | `internal/plugins/iface/vpp/register_test.go` | A bond whose native name is `BondEthernet0`, and a dummy whose link read has recorded `loop0`, are both read back and judged by their namespace, never reported as unreadable (AC-7) | new |
| `TestDoctorLCPNetnsObservedCannotTell` | `internal/plugins/iface/vpp/register_test.go` | An absent namespace path, an unreadable one, a VPP that does not answer, and a pair whose TAP name is not the recorded one each give one warning with its cause and its `fix`, and no claim that the pair is misplaced (AC-7) | new |
| `TestVPPDoctorCodesRegistered` | `internal/plugins/iface/vpp/doctor_codes_test.go` | Covers the `runtime` phase as well | update |

### Boundary Tests (numeric inputs)
N/A: no numeric input changes. `TestValidateNetnsRefusesWhatVPPCannotCarry` covers the string limits of `validateNetns`.

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `doctor-vpp-lcp-netns-default` | `test/ui/doctor-vpp-lcp-netns-default.ci` | `ze doctor` on BGP and VPP with the leaf omitted prints its report without `doctor-vpp-lcp-netns` (AC-3). A positive assertion on the report keeps the rejection from passing on empty output | new |
| `doctor-vpp-lcp-netns` | `test/ui/doctor-vpp-lcp-netns.ci` | `ze doctor` on BGP and VPP with `netns dataplane` prints the warning (AC-4). The file's header comments, which explain why it omits the leaf, change with it | update |
| `TestVPPLCPDefaultNetnsDeployment` | `internal/plugins/iface/vpp/bond_deployment_integration_linux_test.go` | Real VPP v26.06 in a container, started from a `startup.conf` with `default netns dataplane` while Ze's setting is empty. The bond and dummy pairs Ze creates are in `dataplane`, `GetLCPPair` returns that name for each native name, and the runtime check gives one warning that names both (AC-6, AC-7). The compiled VPP stub answers no LCP message, so `./le test functional vpp` cannot cover this | new |

### Interop Tests
N/A (Scope: config): no wire-visible behavior changes.

## Subsystems changed
- `internal/component/vpp` - the default, description and `ze:help` of `vpp/lcp/netns` in the component's YANG module, the omitted-leaf seed in the settings parser, and the comment that states it.
- `internal/plugins/iface/vpp` - the omitted-leaf fallback of the `vpp-lcp-netns` doctor check, pair readback under an empty setting, the runtime check `vpp-lcp-netns-observed`, the description of the `doctor-vpp-lcp-netns` code, and the comments that say Ze always writes VPP's default namespace, which is false for an operator's `startup.conf`.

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
| Doctor check for runtime dependencies | Yes | The existing `vpp-lcp-netns` check takes the new default, and `vpp-lcp-netns-observed` checks the running VPP |
| Doctor code per problem class | Yes | The existing `doctor-vpp-lcp-netns` description changes. The new check reports the same problem, TAPs outside Ze's namespace, under the same code |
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
| 6 | Has a user guide page? | Yes | `docs/guide/vpp.md`: "How the two halves fit together", the leaf table row, the source anchor that quotes the default, and the `(netns)` row of Implementation status. "Running against an externally supervised VPP" also says that the operator's `default netns` then places the TAPs, and how `ze doctor` reports it |
| 7 | Wire format changed? | No | See Changed-Wire Census |
| 8 | Plugin SDK/protocol changed? | No | None |
| 9 | RFC behavior implemented, changed, or newly proven? | N-A | Not a protocol change |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/interop.md`: name `TestVPPLCPDefaultNetnsDeployment` beside `TestVPPBondLACPDeployment`, with the command that runs it |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | `docs/comparison.md`, `website/compare/bgp.md` and `website/compare/nos.md` name no LCP namespace |
| 12 | Internal architecture changed? | Yes | `docs/research/vpp-deployment-reference.md`: `### Network Namespace`, its readback paragraph included, and the diagram under `### Architecture`. The IPng tables stay. `docs/architecture/doctor-and-health-checks.md` changes as row 15 says |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/architecture/doctor-and-health-checks.md`, "The runtime phase: checks only the daemon runs": the "In-tree runtime check" table gains a row for `vpp-lcp-netns-observed` with its owner `internal/plugins/iface/vpp`, what it reads, what it reports and the code `doctor-vpp-lcp-netns`, with a source anchor to the check |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `docs/guide/vpp.md` and `docs/research/vpp-deployment-reference.md` change as rows 6 and 12 say, and `docs/architecture/doctor-and-health-checks.md` as row 15 says. `ai/rules/repo-maintenance.md` states no LCP default and lists no check, so it does not change |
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
An omitted `vpp.lcp.netns` now means that Ze names no namespace, instead of naming one called `dataplane`. When Ze starts VPP, the LCP TAPs of VPP interfaces and Ze's routing protocols then share a namespace with no setting, and `ze doctor` stops reporting a configuration that never named one. An explicit name, `dataplane` included, works and warns exactly as before.

An operator who starts VPP from their own `startup.conf` may have set `default netns` there. VPP then puts the TAPs in that namespace whatever Ze's empty setting says. Ze accepts the namespace VPP reports, so PPPoE finds its control device, and `ze doctor` warns, with both remedies, when Ze does not run in that namespace. This part is the design's own choice, not a ruling of Thomas's. Its reason is that an empty setting asks for no namespace, so no reported name contradicts it, and refusing the pair would break PPPoE over a VPP whose file the operator owns.

The warning rests only on what the running daemon and VPP report, never on the saved configuration. It therefore does not ask whether BGP is configured, and a router that runs only PPPoE sees it too, with a message that says PPPoE is not affected. When Ze cannot tell where a TAP is, the warning says that instead.

This does not by itself give every VPP interface a TAP: Ze creates LCP pairs for dummy and bond interfaces today, and `plan/post-release/features/spec-vrf.md` adds Ethernet and VLAN. It also has one consequence that spec must settle: VPP's `linux-nl` plugin will follow the host's route changes and can copy some of those routes into VPP ahead of Ze's own (R-4). The agent recommendation is to land this change with or after that fix.

### Before and after
1. **BGP and a VPP that Ze starts, with `vpp { enabled true; lcp { enabled true } }`, no `netns`:**
   - **Before:** `startup.conf` holds `default netns dataplane`. The TAPs go to `/var/run/netns/dataplane`, where Ze cannot bind, or pair creation fails when it is absent. `ze doctor` reports `doctor-vpp-lcp-netns`.
   - **After:** `startup.conf` holds no `default netns` line. The TAPs are in VPP's own namespace, where Ze binds. `ze doctor` does not report `doctor-vpp-lcp-netns`.
2. **The same with an explicit `netns dataplane`:**
   - **Before:** `default netns dataplane`, and the `doctor-vpp-lcp-netns` warning.
   - **After:** unchanged.
3. **`ze show diagnostic doctor-vpp-lcp-netns`:**
   - **Before:** says that netns-aware BGP binding is specced but not implemented.
   - **After:** says that the leaf defaults to empty, that a name puts the TAPs outside Ze's namespace unless Ze runs in it, and gives the same two remedies: leave the leaf empty, or run Ze in the named namespace. It adds the remedy for a VPP whose own `startup.conf` names a namespace.
4. **`vpp { enabled true; external true }`, no `netns`, with or without BGP, over a VPP whose own `startup.conf` holds `default netns dataplane`:**
   - **Before:** the TAPs go to `dataplane`, and readback matches only because Ze's default has the same name. With any other name in the operator's file, readback refuses every pair and PPPoE cannot start. A configuration with BGP that writes out `lcp { enabled true }` gets a `doctor-vpp-lcp-netns` warning about a name it never set; one with no `lcp` block, as here, gets none.
   - **After:** the TAPs go to the operator's namespace, whatever its name. Readback returns that name and PPPoE uses it. While the daemon runs, `ze doctor` gives one `doctor-vpp-lcp-netns` warning that says Ze's setting is empty, names the interfaces and the namespace VPP reports, says that services listening there, BGP included, cannot be reached and that PPPoE is not affected, and gives both remedies: remove `default netns` from the `linux-cp` section of VPP's `startup.conf` and restart VPP, or run Ze in that namespace. Its `fix` line is the command that does the first. When Ze already runs there, it gives none.

### Alternatives set aside
| Alternative | Why set aside |
|-------------|---------------|
| Keep `"dataplane"` and add a BGP-only `bgp { listen { netns } }` leaf | Rejected by Thomas on 2026-11-24. It would also cover BGP alone |
| Keep `"dataplane"` and give Ze a full-stack `netns <name> { ... }` wrapper | Dropped by Thomas on 2026-12-21 in favor of `network { instance }` (`plan/post-release/features/spec-vrf-0-umbrella.md`) |
| Remove `vpp.lcp.netns` | It would take the setting from operators who run Ze inside a named namespace, as IPng runs its daemons |
| Over an operator's `startup.conf`, clear VPP's default with `lcp_default_ns_set` | It would override a file the operator owns, and change where VPP puts the later pairs of any other client |
| Keep `"dataplane"` as the default for an external VPP only | One leaf would have two defaults, and `dataplane` would still be a guess about the operator's file |
| With an empty setting, refuse a pair in a named namespace and only report it | PPPoE could not start over an operator's VPP that has a `default netns`, although it can open that namespace by name |
| Warn only when `bgp` is in the saved configuration | The saved configuration is not what the daemon runs, and a runtime check may not read it as if it were (`docs/architecture/doctor-and-health-checks.md`) |
| Warn only when the live BGP state shows a listener or a peer | A router that runs only PPPoE would see no warning, but the VPP backend would have to know BGP, and SSH, the web interface and every other listening service would be missed |
| Call `GetLCPPair` for each pair, after a link read that finds the native name | It adds a VPP exchange and a second name for each pair, when the backend already holds the index |

### Documents departed from
1. `docs/guide/vpp.md`, section `How the two halves fit together`, states: "LCP creates them in the namespace named by `vpp.lcp.netns`, which defaults to `dataplane`, following the IPng production convention that isolates the forwarding plane from the management plane." After this work it states that the leaf defaults to empty, so the TAPs are in VPP's own namespace, where Ze binds; that a name still puts them under `/var/run/netns/<name>` and is reported by `ze doctor`; and that routing is separated with `network { instance }`, not with namespaces.
2. `docs/research/vpp-deployment-reference.md`, section `Network Namespace`, states: "All LCP TAPs are created in the `dataplane` netns. This isolates the forwarding plane from the management plane. Ze's BGP reactor, SSH, web UI all run in this netns." After this work it keeps `dataplane` as IPng's deployment and states Ze's default beside it: the TAPs are in VPP's own namespace, with Ze's protocols, unless a `startup.conf` that Ze did not write names a `default netns`.
3. `docs/research/vpp-deployment-reference.md`, section `Architecture`, states: "VPP interface (TenGigabitEthernet3/0/0) <---> Linux TAP (in dataplane netns)". After this work the diagram shows the TAP in VPP's own namespace, which is Ze's default.
4. `docs/research/vpp-deployment-reference.md`, section `Network Namespace`, states that the pair readback must contain one details message and its "explicit final reply, with matching identity and the configured global namespace." After this work it states that a configured name must match, and that with an empty setting the readback returns the namespace VPP reports.
5. `docs/guide/vpp.md`, section `Every leaf, what it does, what it defaults to`, gives the `vpp.lcp.netns` row the default `dataplane` and states: "An EMPTY value is the exception: it clears VPP's global `default netns` and the TAPs stay in VPP's own namespace. `ze doctor` reports `doctor-vpp-lcp-netns` for every other value." After this work the row gives the default as empty, and says what an empty value means for a VPP that Ze starts and for one with its own `startup.conf`.
6. `docs/guide/vpp.md`, section `Implementation status`, states: "So with the default `vpp.lcp.netns` of `dataplane`, BGP reaches an LCP TAP only if ze itself runs in that namespace (see "How the two halves fit together"). Specced, not implemented; `ze doctor` reports `doctor-vpp-lcp-netns` meanwhile." After this work the row says that BGP binds in the namespace Ze runs in, that the default leaves the TAPs there when Ze starts VPP, and that no netns-aware listener is planned, because routing is separated with `network { instance }`.

### Choices for Thomas
none

## Implementation Steps

1. **Phase 1: Wiring (failing tests first)** -- update the four tests that pin the old default, and add the new tests of the TDD plan.
   - Tests: `TestParseSettings`, `TestEmptyNetnsSurvivesParseAndValidate`, `TestManagedStartupDefaultsAndExplicitHugepagesPreserveOutput`, `TestDoctorLCPNetnsDefaultSilent`, `TestLCPNetnsDefaultsAgree`, `test/ui/doctor-vpp-lcp-netns-default.ci` for the default; `TestGetLCPPairEmptySettingReturnsReportedNamespace`, `TestDoctorLCPNetnsObserved`, `TestDoctorLCPNetnsObservedNativeNames`, `TestDoctorLCPNetnsObservedCannotTell`, `TestVPPLCPDefaultNetnsDeployment` for a VPP with its own `default netns`
   - Verify: the first group fails while the default is still `"dataplane"`, and the second fails while readback refuses the reported name and no runtime check exists. `test/ui/doctor-vpp-lcp-netns.ci`, with its explicit name, passes before and after.
2. **Phase 2: The default, the readback and the runtime check** -- change the three defaults together, the comments that state them, and the code description. Let `GetLCPPair` accept the reported namespace under an empty setting, with its comment, and register `vpp-lcp-netns-observed`.
   - Tests: those of Phase 1, `TestVPPDoctorCodesRegistered`, and the tests the plan marks `keep`
   - Verify: the main thread runs `./le test unit pkg path ./internal/component/vpp/`, `./le test unit pkg path ./internal/plugins/iface/vpp/`, `./le test unit pkg path ./internal/component/config/`, `./le yang glue check`, `./le test functional ui`, and `./le go lint run` with the scope of each changed package. It runs `TestVPPLCPDefaultNetnsDeployment` as `docs/architecture/testing/interop.md` runs `TestVPPBondLACPDeployment`, against the image `./le build vpp deployment` builds.
3. **Phase 3: Documentation** -- update the pages of the documentation checklist and make the owed corrections.
   - Verify: the main thread runs `./le doc check all`.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | The YANG leaf, `ParseSettings` and `checkVPPLCPNetns` agree on `""` |
| Feature completeness | An omitted leaf is clean in both `startup.conf` and `ze doctor`; an explicit name still reaches both. Over a VPP with its own `default netns`, the pair reads back and the runtime check names the namespace |
| Correctness | No remaining comment, help text or page says that an omitted leaf means `"dataplane"`, or that netns-aware BGP binding is specced |
| Data flow | No edit in BGP or `internal/core/network` |
| Operator errors and doctor codes | The description and the existing messages satisfy `lcpNetnsRequiredAdvice` and `lcpNetnsBannedAdvice`, and every finding carries its fix. The new warnings cannot tell the operator to leave the leaf empty, because it is. The one on a misplaced pair gives the two remedies of R-6, and all of them satisfy only `lcpNetnsBannedAdvice` |
| Runtime check | It reads no configuration tree and names no other component. A pair or a namespace it cannot judge gives a warning that says so, never silence and never a claim |
| Readback | Only an empty setting accepts a reported name that differs. `"host"` and `"root"` are explicit names and still demand a match |
| Rule: `ai/rules/testing.md` | The replaced doctor test and the changed `.ci` file keep the coverage of the explicit value |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Empty YANG default | `./le test unit pkg path ./internal/component/config/` and `./le yang glue check` |
| `startup.conf` with no `default netns` by default | `./le test unit pkg path ./internal/component/vpp/` |
| Doctor check silent on an omitted leaf, warning on explicit values | `./le test unit pkg path ./internal/plugins/iface/vpp/` |
| Both doctor paths from the command line | `./le test functional ui` |
| Readback and runtime check under an empty setting | `./le test unit pkg path ./internal/plugins/iface/vpp/` |
| The same over a real VPP with its own `default netns` | `TestVPPLCPDefaultNetnsDeployment`, run as in Phase 2 |
| Pages and anchors consistent | `./le doc check all` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | `validateNetns` refuses the same names as before. The name VPP reports is input too: `validateControlPair` checks it before PPPoE opens it, and the runtime check applies `validateNetns`'s limits before it builds a path from it |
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
- VPP resolves the namespace on two levels: an empty per-pair namespace falls back to the global `default netns`. Both must be empty for a TAP to stay in VPP's own namespace. Ze derives both from this one leaf only when it writes `startup.conf`; with an operator's file it sets the per-pair field alone.
- `linux-nl` follows the same global default, so whatever sets that default decides which namespace's routes the plugin follows as well as where the TAPs are (R-4).
- The case of an operator's `startup.conf` outlives `vpp.external`. `plan/post-release/features/spec-vpp-failure-lifecycle.md` (its D-1) removes that leaf and keeps files Ze did not write, so no verdict here depends on the leaf. Only the `fix` of the runtime check asks who starts VPP, today through `GetActiveVPPExternal`. The spec that removes the leaf must keep that answer available: under its `exec` method with an operator's `startup-conf`, the remedy is to edit that file and restart Ze.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Default `vpp.lcp.netns` to `""` | Keep `"dataplane"` with a BGP-only leaf, or with a full-stack wrapper | Thomas's ruling of 2026-11-24. He dropped the wrapper on 2026-12-21, and the VRF umbrella builds on this default |
| With an empty setting, accept and return the namespace VPP reports, and warn from the running daemon. The design's own choice | Clear VPP's default through the API; keep `"dataplane"` for an external VPP; refuse the pair and only report it | An empty setting asks for no namespace, so no reported name contradicts it. PPPoE, the one production caller, opens the namespace by the reported name, and `prepareAccessConfiguration` still refuses mixed namespaces |
| The runtime check reads live facts only and does not ask which services run. The design's own choice | Gate it on `bgp` in the saved configuration; gate it on live BGP state | The saved configuration is not what the daemon runs. The TAP's place is the fact, and it affects every service that listens there. The cost is a warning on a router that runs only PPPoE, which the message answers |
| Two `.ci` files, one per value of the leaf | Both commands in one file | Each file delivers one configuration and has one verdict, so the silent case cannot be hidden by the warning case |

## Known Limitations
- Ze binds in one namespace. An operator who sets a non-empty `vpp.lcp.netns`, or a `default netns` in their own `startup.conf`, must run Ze inside it.
- An external VPP can itself run in another namespace, with no `default netns`. VPP then reports an empty name, so Ze cannot tell that the TAPs are not in its own namespace, and `ze doctor` is silent.
- An external VPP can also see other files under `/var/run/netns/` than Ze does, as in a container. Ze then judges the namespace that has the reported name on its own side, as PPPoE does.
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
- [ ] AC-1..AC-7 all demonstrated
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
