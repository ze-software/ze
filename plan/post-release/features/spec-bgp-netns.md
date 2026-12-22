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
| Updated | 2026-12-22 |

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

Per Thomas's 2026-11-24 ruling, change the default to `""` in all three places. With an empty value Ze names no namespace, so VPP decides. If VPP holds no default namespace, the TAPs stay in the namespace VPP runs in, which is Ze's own when Ze starts VPP.

VPP can hold a default namespace that Ze did not give it. It comes from `default netns` in a `startup.conf` that Ze did not write (`vpp.external true` today), or from the VPP command `lcp default netns <name>`. That command can stand in a startup command file, such as the operator's `vpp startup-cli-file`, which Ze runs at each start of a VPP it starts, or be typed on the running VPP. The TAPs then go to that namespace. A pair also stays in the namespace it was created in, so emptying the setting moves no pair of a VPP that keeps running. In both cases Ze must read the pairs back as VPP reports them, and `ze doctor` must name the namespace they landed in. Update the doctor code's description, the tests and the documentation with it.

The doctor check finds the pairs through the record Ze keeps of them, and today Ze loses that record: applying the interface configuration again adds the LCP pair of an existing dummy interface again, VPP refuses the second add, and Ze drops the record of the live pair and fails the whole apply. Removing a pair drops the record before VPP confirms, so a refused delete loses it as well. This spec fixes both: Ze reads the pair from VPP before it acts on it. The same read shows whether the VPP index Ze holds still belongs to the interface Ze created, so Ze does not set up or delete a pair on an interface that took over the index (rows 7 and 9 of Behavior to change).

An explicit non-empty `vpp.lcp.netns` keeps its behavior, its validation and its doctor warnings, for named namespaces and for the `"host"` and `"root"` markers. Only the `fix` of three of those warnings changes: today it prints an explanation, and it becomes the statement that clears them (row 8).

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
- When VPP holds no default namespace, the runtime already supports an empty setting: `validateNetns` accepts it, `GenerateStartupConf` omits `default netns`, `lcpPairNetns` sends an empty field, `GetLCPPair` matches it, and `checkVPPLCPNetns` is silent on it.
- When VPP holds a default namespace that Ze did not give it, it does not: VPP puts the TAP in that namespace and reports its name, `GetLCPPair` refuses the name because it differs from the empty setting, and `ze doctor` says nothing. Today's default hides this, because Ze then asks VPP for `dataplane` by name. Only an explicit empty leaf meets it today, and after this change every omitted leaf can.
- Such a default can exist whoever starts VPP, so nothing here depends on `vpp.external`.
- The second apply of a configuration with an enabled dummy interface fails today on the VPP backend with LCP enabled, and loses the record of the pair. VPP deletes a pair together with its interface, whoever deletes that. So a pair that carries the recorded TAP name marks the interface Ze created, and a record without such a pair is a sign that the index may belong to another interface.
- What remains is the three `"dataplane"` defaults, the readback and doctor behavior for the second case, the lost pair record, comments and descriptions, tests, and the documentation pages.
- An omitted leaf and an empty leaf mean the same thing after this change. They differ today.
- LCP pairs exist today for dummy and bond interfaces only. Ethernet and VLAN pairs arrive with `plan/post-release/features/spec-vrf.md` (its AC-10), so this change alone does not let BGP bind on every VPP interface.

## Current Behavior (MANDATORY)

**Source files read (against the working tree on 2026-12-21):**

- [ ] `internal/component/vpp/yang/ze-vpp-conf.yang` - the leaf `vpp/lcp/netns` is a `string` with default `"dataplane"`. Its description says that an absent leaf seeds `"dataplane"` while an empty one omits the line, and its `ze:help` says that routing daemons run in this namespace.
- [ ] `internal/component/vpp/config.go` - `ParseSettings` seeds `LCP.Netns` with `"dataplane"`. `parseLCP` overwrites the seed when the leaf is present, an empty value included. `validateNetns` accepts an empty name, and refuses path separators, spaces, unprintable characters and names over 255 bytes. Its comment says an omitted leaf still means `"dataplane"`.
- [ ] `internal/component/vpp/startupconf.go` - `GenerateStartupConf` writes `default netns <name>` for a non-empty name and omits the line for an empty one. With LCP enabled it also loads `tap_plugin.so`, `linux_cp_plugin.so` and `linux_nl_plugin.so`.
- [ ] `internal/plugins/iface/vpp/lcp.go` - `SetupLCPPair` and `RemoveLCPPair` send `lcpPairNetns` of the setting: empty, `"host"` and `"root"` become empty, and any other name passes through. `SetupLCPPair` records the pair before it asks VPP for it, over any record the interface already has, and drops the record when VPP refuses. VPP refuses the add of a pair it already holds, so a repeated call drops the record of a live pair. `RemoveLCPPair` drops the record before it asks VPP to delete the pair, so a delete that VPP refuses or does not answer loses the record too.
- [ ] `internal/plugins/iface/vpp/lcp_query.go` - `GetLCPPair` refuses a pair whose reported namespace differs from the configured one. Empty matches empty, so an empty setting refuses every pair that VPP placed in its own default namespace. The exchange it uses, `readLCPPair`, takes a VPP interface index and keeps VPP's error code, so a caller can tell "VPP holds no pair for this index" from every other failure.
- [ ] `internal/component/vpp/vpp.go` - with `vpp.external true`, `Run` writes no `startup.conf` and `runOnce` starts no VPP. The LCP settings are published to the interface backend in both modes.
- [ ] `internal/component/vpp/startup_cli.go` - when Ze starts VPP and `vpp startup-cli-file` is set, `activateManagedRuntime` runs that file of VPP commands at each start, before VPP is ready for the interface backend. With `vpp.external true` it does not run it. The path is not published to the interface backend.
- [ ] `internal/component/iface/lcp_pair.go`, `internal/component/l2tp/pppoe/dataplane/vpp/prepare.go`, `internal/component/l2tp/pppoe/dataplane/vpp/prepare_linux.go` - the PPPoE access path is the one production caller of `GetLCPPair`. It validates the reported namespace, opens it by name, and reads the TAP there, so it works in any namespace VPP reports.
- [ ] `internal/component/l2tp/pppoe/subsystem_access.go` - `prepareAccessConfiguration` refuses PPPoE accesses whose control namespaces differ from each other.
- [ ] `internal/component/doctor/registry.go` - `RunRuntimeChecks` runs the `runtime` doctor checks in the daemon only. They read live state, and may use the saved configuration only to agree with a check that read the same file.
- [ ] `internal/plugins/iface/vpp/lcp_query_test.go` - covers the readback of a matching name, of a wrong name under an explicit setting, and of an empty name under an empty setting. No test covers a reported name under an empty setting.
- [ ] `internal/plugins/iface/vpp/doctor.go` - `checkVPPLCPNetns` reads the configuration and the host's namespace directory, never the running VPP. It uses `"dataplane"` when the leaf is omitted. It is silent on an empty value, gives a marker one warning, warns on any other name when `bgp` is configured, and on Linux warns when the named namespace is absent or cannot be probed.
- [ ] `internal/plugins/iface/vpp/register_doctor_codes.go` - the description of `doctor-vpp-lcp-netns` says netns-aware BGP binding is "specced but not implemented". That is no longer true: the wrapper that would have done it was dropped on 2026-12-21.
- [ ] `internal/component/bgp/reactor/reactor.go`, `internal/core/network/network.go` - `newListenerFactory` and `RealListenerFactory.Listen` bind in the namespace the Ze process runs in.
- [ ] `internal/component/iface/config_apply.go`, `internal/component/iface/config_bond_apply.go`, `internal/component/iface/register_kind_dummy.go` - the callers of `SetupLCPPair`, for dummy and bond interfaces. Each apply calls `CreateDummy` for every enabled dummy, tolerates its `ErrInterfaceExists`, and then calls `SetupLCPPair` whether or not the dummy was new. A failure fails the whole apply and rolls it back. The dummy's recreate step makes the same two calls. A bond gets its pair only when the apply created the bond.
- [ ] `internal/plugins/iface/vpp/ifacevpp.go`, `internal/plugins/iface/vpp/bond.go` - the readers of the pair record: `RemoveLCPPair` and `DeleteInterface` remove the recorded pair, `BondAddMember` refuses an interface that has one, and `SetupLCPPair` refuses a TAP name that another interface holds.
- [ ] `internal/plugins/iface/vpp/monitor.go` - when VPP reports that an interface was deleted, `handleEvent` removes its name from the name map and leaves its pair record in place. The event carries the VPP index and no name, and `handleEvent` finds the name by that index. When VPP has already given the index to a new interface that Ze named, a late event therefore removes the name of the new one.
- [ ] `internal/component/iface/operation.go` - `applyIfaceOperation` removes a dummy with `DeleteInterface`, and its undo calls `CreateDummy` alone. After a rolled back commit the dummy has no pair until the next apply. `DeleteInterface` fails with "unknown interface" when the dummy has a pair record and Ze has already handled VPP's report of its deletion.
- [ ] `internal/component/vpp/config_test.go`, `internal/component/vpp/managed_startup_test.go`, `internal/plugins/iface/vpp/register_test.go`, `test/ui/doctor-vpp-lcp-netns.ci` - pin `"dataplane"` as the meaning of an omitted leaf.
- [ ] `docs/guide/vpp.md`, `docs/research/vpp-deployment-reference.md` - document `"dataplane"` as the default. The guide's "How the two halves fit together" also describes BGP binding inside a named namespace as specced.

**Behavior to preserve:**

- An explicit non-empty `vpp.lcp.netns` keeps its name through parsing, validation, `default netns <name>` in `startup.conf`, pair creation and pair readback. A pair that VPP reports in any other namespace is still refused.
- An explicit empty `vpp.lcp.netns` parses as empty, passes validation, omits `default netns` from a `startup.conf` that Ze writes, and gives no finding from `checkVPPLCPNetns`.
- `"host"` and `"root"` get the single marker warning, without the host probe. Any other name gets the BGP warning when `bgp` is present and the host warning on Linux when its namespace is absent or cannot be probed.
- Every existing `doctor-vpp-lcp-netns` text satisfies `lcpNetnsRequiredAdvice` and `lcpNetnsBannedAdvice` in `register_test.go`: it names the leaf and both working remedies, and never advises `"host"` or `"root"`. No message text of an explicit name changes. The `fix` of three of them does (row 8).
- `vpp.lcp.enabled false` skips namespace validation, omits the `linux-cp` and `linux-nl` sections, and yields no `doctor-vpp-lcp-netns` finding.
- BGP listener code is untouched.
- A dummy or bond that an apply creates still gets its pair, and removing the interface still removes the pair first. When VPP refuses the pair of an interface that has none, the apply still fails and Ze still keeps no record.

**Behavior to change:**

| # | Change | Producer | Why |
|---|--------|----------|-----|
| 1 | The default of `vpp/lcp/netns` becomes `""`, and its description and `ze:help` say so | `internal/component/vpp/yang/ze-vpp-conf.yang` | The 2026-11-24 ruling |
| 2 | The omitted-leaf seed becomes `""`, and the `validateNetns` comment follows | `ParseSettings` in `internal/component/vpp/config.go` | Omitting the leaf must omit `default netns` |
| 3 | The omitted-leaf fallback becomes `""`, and the comment beside it follows | `checkVPPLCPNetns` in `internal/plugins/iface/vpp/doctor.go` | A default configuration must not be reported |
| 4 | The code description drops the "specced" claim, states the default, and gives the likely causes of a TAP in a named namespace under an empty setting, with what clears them. It also says what to do with the answer of `sudo vppctl show lcp`. "The runtime check `vpp-lcp-netns-observed`" below gives both lists | `internal/plugins/iface/vpp/register_doctor_codes.go` | No spec for netns-aware binding exists any more, and row 6 reports under this code |
| 5 | With an empty setting, readback accepts the namespace VPP reports and returns that name. With any other setting, `"host"` and `"root"` included, it still demands exactly that name. This is the one comparison of a reported namespace with the setting, for readback and for set-up (row 7) alike | `GetLCPPair` and `lcpPairFromDetails` in `internal/plugins/iface/vpp/lcp_query.go` | An empty setting asks for no namespace, so no reported name contradicts it. The PPPoE caller needs the real name, and refusing it would break PPPoE over a VPP that has its own default |
| 6 | A new `runtime` doctor check, `vpp-lcp-netns-observed`, reads each LCP pair Ze created. It warns under `doctor-vpp-lcp-netns` when the running setting is empty and VPP reports a pair in a named namespace that Ze does not run in, or when Ze cannot judge a pair. It reads live state only, never the saved configuration. The section named in row 4 specifies it | `internal/plugins/iface/vpp/doctor.go` | Ze does not know why a TAP is in a named namespace, but it can read where VPP put it |
| 7 | `SetupLCPPair` and `RemoveLCPPair` read the pair from VPP before they add or delete one, and change nothing when the answer does not fit the record. A pair that VPP already holds is kept, and `SetupLCPPair` then answers with an error that wraps `iface.ErrInterfaceExists`, as `CreateDummy` does for an existing dummy. The apply and recreate steps of a dummy treat that answer as success, and the apply's rollback removes only a pair that the same apply created. "How Ze keeps the pair record" below specifies it | `SetupLCPPair` and `RemoveLCPPair` in `internal/plugins/iface/vpp/lcp.go`, `DeleteInterface` in `internal/plugins/iface/vpp/ifacevpp.go`, the create methods of that backend, the dummy step in `internal/component/iface/config_apply.go`, `Recreate` in `internal/component/iface/register_kind_dummy.go`, the comment on both methods in `internal/component/iface/backend.go` | Today the second apply fails, and a repeated add or a refused delete loses the record of a live pair, which hides it from the check of row 6 and from the other readers of the record |
| 8 | The three explicit-name findings whose `fix` only prints an explanation (the marker warning, the BGP warning and the failed probe) carry `delete vpp lcp netns` as their `fix`. The finding on an absent namespace keeps `sudo ip netns add <name>`. The comment on `fixShowLCPNetns` follows | `lcpNetnsMarkerDiagnostic`, `lcpNetnsConfigDiagnostic` and `lcpNetnsHostDiagnostic` in `internal/plugins/iface/vpp/doctor.go`, `internal/plugins/iface/vpp/register_doctor_codes.go` | With the default empty, deleting the leaf clears these findings, so one statement exists and `fix` must carry it. The other remedy, running Ze in the namespace, stays in the message |
| 9 | A deletion report whose index still holds the pair Ze recorded for that name does not remove the name | `handleEvent` in `internal/plugins/iface/vpp/monitor.go` | The report is then about an earlier interface that had the same index. Removing the name would make Ze lose a live interface |
| 10 | Undoing the removal of a dummy on the VPP backend creates the dummy and its pair | `applyIfaceOperation` in `internal/component/iface/operation.go` | Today the undo leaves the dummy without a TAP |

### How Ze keeps the pair record

This section is the design's own choice, not a ruling of Thomas's. The record says under which TAP name Ze set up the pair of an interface. VPP deletes a pair with its interface and can then give the index to another interface, so a pair with the recorded TAP name shows that the index still belongs to the interface Ze created. Ze reads it through the exchange `GetLCPPair` already uses (`readLCPPair`, under the same limit of 5 seconds). When the backend creates an interface of any kind, it first drops a record left under that name by an interface that is gone.

**Setting a pair up.** `SetupLCPPair` first refuses a TAP name that is recorded for another interface, as today. It then reads the pair on the interface's index.

| VPP's answer | What Ze does |
|--------------|--------------|
| A pair with the expected TAP name, in a namespace the setting accepts (row 5) | Writes the record, sends no add, and answers `ErrInterfaceExists` |
| No pair, and Ze has no record | Sends the add, and writes the record when VPP accepts it. When VPP refuses or does not answer, there is no record and the apply fails |
| No pair, although Ze has a record | Fails the apply. The index may belong to another interface now |
| A pair with another TAP name | Fails the apply, for the same reason |
| A pair with the expected TAP name, in a namespace the setting does not accept | Fails the apply |
| No answer, or any other error | Fails the apply |

A failure in the last four rows sends VPP no add and leaves the record as it was. The error names the interface, what Ze expected and what VPP reports.

**Removing a pair.** With no record, `RemoveLCPPair` does nothing, as today. When Ze has a record and no index for the name, a deletion report took the name away because the pair was no longer on the index: Ze drops the record, `DeleteInterface` sends nothing, and the removal succeeds. A backend that is not ready is not this case, and still fails as today. Otherwise Ze reads the pair, and only its TAP name counts, not its namespace. With the recorded name, Ze sends the delete and drops the record when VPP confirms it, and the interface is deleted next, as today. With any other answer, or when VPP refuses the delete, `DeleteInterface` stops, deletes nothing and keeps the record.

**A deletion report.** `handleEvent` finds the name by the index. When that name has a record, it reads the pair on the index. If the pair has the recorded TAP name, or VPP does not answer, the name stays. If not, the name goes, as today. The record stays in both cases, and what the monitor announces does not change. A name without a record is removed, as today.

**What the errors tell the operator to do.** The remedy is to stop Ze, restart VPP, and then start Ze, in that order. When Ze starts VPP, restarting Ze does all of it. Forwarding stops meanwhile. VPP then holds none of the old interfaces and Ze none of the old indexes, so the remedy is safe whoever the index belongs to. Ze must be stopped first, because a Ze that starts over a running VPP can create a dummy a second time, and the two can then share one TAP (R-5). Three answers differ:

- When VPP did not answer, or refused the delete, the error gives VPP's answer and says to commit again first, and to use the remedy above if it fails again.

- For a setting of `"host"` or `"root"` whose namespace does not match, the fix is `delete vpp lcp netns`, and no restart is asked for.
- A startup command file can hold an `lcp create` line that makes the unexpected pair again. The errors about another TAP name or another namespace say to take that line out first.

No error tells the operator to delete the interface and add it again: when the index belongs to another interface, that delete would be meant for the wrong one.

**What this costs.** A pair that someone deleted by hand in VPP looks the same as an index that was given away. Ze then refuses each apply that keeps that dummy, and each removal of that dummy or bond, until the restart. Today the next apply would add a dummy's pair again.

**VPP restarts, or Ze reconnects.** The interface backend is then a new one with no records. A VPP that restarted holds none of Ze's pairs, so the apply that creates an interface again creates its pair. Over a VPP that kept running, a dummy whose Ze name is also its native VPP name is found with its pair, and the pair is recorded again. The others are a known limitation.

### The runtime check `vpp-lcp-netns-observed`

This check, and every choice in this section, is the design's own, not a ruling of Thomas's.

**What it reads.** Four live facts, all in the daemon's process: the running LCP setting (`GetActiveLCPSettings`), the pairs the active VPP backend holds a record of, VPP's answer for each pair, and the network namespace Ze runs in. It ignores the configuration tree the doctor hands it, so it gives the same answer when it is handed none. It reports nothing when the setting is unavailable, when LCP is disabled, when the setting is not empty (`checkVPPLCPNetns` judges those values), when the active backend is not VPP's, and when it holds no record. The interface plugin declares `RunsInProcessOnly`, so the backend and its records are in the daemon's process, which is where this check runs.

**How it finds each pair.** The backend records a pair under the Ze interface name, with the TAP name it asked for. `GetLCPPair` takes VPP's native name instead (`BondEthernet0` for a bond, `loop0` for a dummy once its link has been read), so a call with the Ze name would fail on a healthy pair. The check does not translate names. It takes the VPP interface index that the backend's name map holds for the Ze name, and reads the pair by that index through the same exchange `GetLCPPair` uses. It then requires the TAP name VPP reports to be the recorded one, so an index that VPP gave to another interface is not taken for Ze's pair.

**How it decides that a named namespace is Ze's own.** It compares the identity (device and inode) of `/var/run/netns/<name>` with that of the namespace of the thread that runs the check. Names are not compared, because one namespace can have several.

**What it answers.** Every finding is a warning.

| VPP's answer | Finding |
|--------------|---------|
| No namespace name | None |
| A name that is Ze's own namespace | None |
| A name that is another namespace | One for each namespace, naming its interfaces: the pair is misplaced |
| Anything Ze cannot judge: a name whose `/var/run/netns/<name>` is absent or unreadable, a name that breaks the limits of `validateNetns`, no pair, no answer, an error, another TAP name, or an interface for which Ze holds no VPP index | One for all such pairs, naming each interface with its cause. It says that Ze cannot tell where those TAPs are, and what the operator does next, as below. It claims neither that a pair is misplaced nor that it is sound |

The message on a misplaced pair is one text, whoever starts VPP. It says, in this order:

1. VPP reports the TAPs of these interfaces in namespace `<name>`, and Ze does not run there. `vpp lcp netns` is empty, so Ze does not ask for that name now.
2. A Ze service that listens on an address of those interfaces, BGP included, is not reached through those TAPs. PPPoE opens its sockets in the namespace VPP reports, so it works as long as all its accesses are in one namespace.
3. Ze does not know what put the TAPs there. The likely causes are these, and there can be others:
   - A `default netns` line in the `linux-cp` section of a `startup.conf` that Ze did not write.
   - An `lcp default netns` line, or an `lcp create` line with a `netns` of its own, in a VPP startup command file: the one `vpp startup-cli-file` names, or the one an operator's `startup.conf` names.
   - An earlier value of `vpp lcp netns`, or a namespace that someone or another program set on the running VPP. A pair stays in the namespace it was created in.
4. The first remedy is to take out any such line, then stop Ze, restart VPP, and start Ze, in that order. When Ze starts VPP, restarting Ze does all of it. Forwarding stops meanwhile. If the warning comes back, something still names the namespace.
5. The second remedy is to run Ze in that namespace, with the same order of stop, VPP restart and start.

The message does not say that VPP holds a default namespace, because an earlier value of the setting gives the same answer: `delete vpp lcp netns` (row 8) leaves the pairs where they were over a VPP that Ze does not start.

The message on a pair Ze cannot judge tells the operator to run `sudo vppctl show lcp`, which prints one row for each pair, and to find the row with the interface's TAP name. It then says what each answer asks for:

| The row | What the operator does |
|---------|------------------------|
| Has no namespace name | The TAP is in VPP's own namespace, as the empty setting asks, so nothing is owed for it. Run `ze doctor` again. If the warning comes back, use the first remedy above |
| Has a namespace name | Run `sudo ip netns pids <name>`; the message gives Ze's own process id. If the list holds it, Ze runs there and nothing is owed. If not, or if the command prints an error, use one of the two remedies above |
| Is missing, or the command does not answer | Take out an `lcp create` line for that interface, if a startup command file holds one, and use the first remedy above |

**Its `fix`.** Both findings carry `ze show diagnostic doctor-vpp-lcp-netns` as their `fix`. Its text gives the same causes, remedies and answers. It prints the remedy and does not clear the problem: Ze's running settings do not say what put the TAPs there, and the remedy can be an edit of a file the operator owns. The field cannot stay empty, because `./le arch doctor-coverage` refuses a new finding with no `fix`.

**What it costs.** The check does not ask whether a service listens on the interface, so a router that runs only PPPoE over such a VPP sees the warning too. The message says when PPPoE works there, and a warning does not make the box not ready.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| VPP LCP netns leaf | `internal/component/vpp/yang/ze-vpp-conf.yang` (`vpp/lcp/netns`) | Declares a string with default `"dataplane"` | Extends: the default becomes `""`, with its description and `ze:help` |
| VPP settings parser and validator | `internal/component/vpp/config.go` (`ParseSettings`, `parseLCP`, `validateNetns`) | Seeds `"dataplane"` for an omitted leaf and already accepts an empty one | Extends: the seed becomes `""`. `parseLCP` and the accepted set of `validateNetns` do not change |
| `startup.conf` generator | `internal/component/vpp/startupconf.go` (`GenerateStartupConf`) | Omits `default netns` for an empty name | Reused unchanged: `TestGenerateStartupConfEmptyNetnsOmitsDirective` covers the empty path |
| LCP pair creation and readback | `internal/plugins/iface/vpp/lcp.go` (`SetupLCPPair`, `lcpPairNetns`), `internal/plugins/iface/vpp/lcp_query.go` (`GetLCPPair`) | Sends an empty field for an empty name. Readback refuses any reported name that differs from the setting | Extends both. Creation and removal first read the pair, through the readback's own exchange (`readLCPPair`). Readback under an empty setting accepts the name VPP reports |
| Pair records and name map | `internal/plugins/iface/vpp/ifacevpp.go` (`lcpHosts`), `internal/plugins/iface/vpp/naming.go` (`lookupIndex`, `lookupNativeIndex`) | Hold the TAP name of each pair under the Ze interface name, and the VPP index of each Ze name and of each native name. A repeated `SetupLCPPair` or a refused delete drops the record of a live pair | Reused: the new check goes from the Ze name to the index. The dropped record is fixed (AC-8) |
| Interface deletion event | `internal/plugins/iface/vpp/monitor.go` (`handleEvent`) | Removes the name of an interface VPP deleted, found by its index, and keeps its pair record | Extends: a name whose recorded pair is still on that index stays |
| Interface operations | `internal/component/iface/operation.go` (`applyIfaceOperation`) | Removes a dummy, and recreates it without its pair when the commit is undone | Extends: the undo also sets up the pair, on the VPP backend |
| Existing-interface answer | `internal/component/iface/backend.go` (`ErrInterfaceExists`), `internal/plugins/iface/vpp/ifacevpp.go` (`CreateDummy`) | Tells the apply that the backend kept an interface an earlier apply made, so the apply's undo leaves it alone | Extends: `SetupLCPPair` gives the same answer for a pair VPP already holds |
| Operator-owned VPP | `internal/component/vpp/vpp.go` (`Run`), `vpp.external` | Ze writes no `startup.conf`, so the operator's `default netns` applies | Does not apply: rows 5 and 6 look at the empty setting and at what VPP reports, never at who starts VPP |
| VPP startup command file | `internal/component/vpp/startup_cli.go` (`activateManagedRuntime`, `ExecuteStartupCLI`), `vpp startup-cli-file` | Runs the operator's VPP commands at each start of a VPP that Ze starts, so an `lcp default netns` line there sets a default namespace each time | Reused unchanged: the file belongs to the operator, and the new warning names it as one place to look |
| Runtime doctor checks | `internal/component/doctor/registry.go` (`RunRuntimeChecks`), `internal/core/diagnostic` (`RegisterDoctorCheck`) | Run registered checks in the daemon, over live state; `ze doctor` asks the daemon for them | Reused: the new check registers in the backend's own `vppDoctorChecks` table |
| Namespace of the calling thread | `internal/component/l2tp/pppoe/discovery_namespace_linux.go` (`Current`, `Named`) | Opens the calling thread's namespace and a named one for PPPoE discovery | Not called: it belongs to PPPoE and moves threads. The new check reads the same two paths and compares them, and never changes a thread's namespace |
| LCP netns doctor check and code | `internal/plugins/iface/vpp/doctor.go` (`checkVPPLCPNetns`), `internal/plugins/iface/vpp/register_doctor_codes.go` (`doctor-vpp-lcp-netns`) | Silent on an empty value, warns on every other one, and reads an omitted leaf as `"dataplane"` | Extends: the omitted leaf reads as empty, the description changes, three findings on an explicit name get a `fix` that clears them, and a second check reports what VPP did with an empty setting |
| LCP plugin doctor check | `internal/plugins/iface/vpp/doctor.go` (`checkVPPLCPPlugin`) | Probes the running VPP for `linux_cp_plugin.so` | Does not apply: it does not read the namespace |
| BGP listener factory | `internal/component/bgp/reactor/reactor.go` (`newListenerFactory`), `internal/core/network/network.go` (`RealListenerFactory`) | Binds in the namespace of the Ze process | Does not apply: the TAPs move to the namespace the listener already uses. Listeners bound to a routing instance belong to `plan/post-release/features/spec-vrf-0-umbrella.md` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | always | "Config is YANG-modeled, and `ConfigProvider` is its single authority" | agrees | The leaf keeps its one YANG definition, and the parser and the doctor check take the same default |
| `docs/research/vpp-deployment-reference.md` | Network Namespace | `// Design:` of `internal/component/vpp/config.go` and `internal/plugins/iface/vpp/lcp.go`; modified by this spec | "All LCP TAPs are created in the `dataplane` netns. This isolates the forwarding plane from the management plane." | departs | Thomas's 2026-11-24 ruling changes the default to VPP's own namespace. The page is updated in the same change to keep `dataplane` as IPng's deployment and state Ze's default beside it |
| `docs/guide/vpp.md` | How the two halves fit together | `// Design:` of `internal/component/vpp/managed_startup_test.go`; modified by this spec | "LCP creates them in the namespace named by `vpp.lcp.netns`, which defaults to `dataplane`, following the IPng production convention that isolates the forwarding plane from the management plane." | departs | Thomas's 2026-11-24 ruling changes the default to VPP's own namespace. The page is updated in the same change |
| `docs/research/vpp-deployment-reference.md` | Architecture | `// Design:` of `internal/component/vpp/config.go` and `internal/plugins/iface/vpp/lcp.go`; modified by this spec | "VPP interface (TenGigabitEthernet3/0/0) <---> Linux TAP (in dataplane netns)" | departs | The diagram shows Ze's BGP on a TAP in `dataplane`. With the 2026-11-24 ruling the default TAP is in VPP's own namespace, so the diagram says that |
| `docs/research/vpp-deployment-reference.md` | Network Namespace | `// Design:` of `internal/plugins/iface/vpp/lcp_query.go`; modified by this spec | "explicit final reply, with matching identity and the configured global namespace." | departs | An empty setting configures no namespace, so readback has none to match and returns the one VPP reports. A name must still match (AC-6). This is the design's own choice, with its reason in Key Design Decisions |
| `docs/guide/vpp.md` | Every leaf, what it does, what it defaults to | `// Design:` of `internal/component/vpp/managed_startup_test.go`; modified by this spec | "An EMPTY value is the exception: it clears VPP's global `default netns` and the TAPs stay in VPP's own namespace. `ze doctor` reports `doctor-vpp-lcp-netns` for every other value." | departs | The 2026-11-24 ruling makes this exception the default, so the Default cell of the `vpp.lcp.netns` row, `dataplane` today, becomes empty. An empty value does not clear a default namespace that VPP was given elsewhere, and `ze doctor` can then report it (AC-6) |
| `docs/guide/vpp.md` | Implementation status | `// Design:` of `internal/component/vpp/managed_startup_test.go`; modified by this spec | "So with the default `vpp.lcp.netns` of `dataplane`, BGP reaches an LCP TAP only if ze itself runs in that namespace (see "How the two halves fit together")." | departs | The default changes. The work the row stands for, a listener that binds in a named namespace, was dropped on 2026-12-21 |
| `ai/rules/repo-maintenance.md` | Directives | `// Design:` of `internal/plugins/iface/vpp/doctor.go` | "A change that adds or changes a surface future agents use, verify, document, or avoid MUST update its canonical discovery sources in the same work" | agrees | Both pages, their source anchors and the doctor code description change with the default, and the new runtime check is added to the "In-tree runtime check" table of `docs/architecture/doctor-and-health-checks.md` |
| `docs/architecture/doctor-and-health-checks.md` | The runtime phase: checks only the daemon runs | `// Design:` of `internal/plugins/iface/vpp/register_doctor_codes.go`; modified by this spec | "it never reads the tree as what the daemon runs" | agrees | `vpp-lcp-netns-observed` reads the running setting, the backend's pairs, VPP's answers and Ze's namespace. It ignores the tree, so a missing one hides nothing from it. Its row is added to that section's table |
| `docs/architecture/doctor-and-health-checks.md` | Every finding names the command that fixes it | `// Design:` of `internal/plugins/iface/vpp/register_doctor_codes.go` | "A doctor diagnostic carries `fix`: the command or config statement the operator runs to clear the problem, alone and with no label" | departs | The `fix` of the two new findings prints the causes and remedies and clears nothing, because no single command can clear them ("The runtime check `vpp-lcp-netns-observed`" says why). This is the design's own choice, and it holds for those two findings only. The findings on an explicit name each carry a statement or command that clears a problem (row 8 of Behavior to change) |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | `// Design:` of files under `internal/component/vpp` | "it warns and still starts VPP" | agrees | No resource check changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of files under both directories | "the operator accepts that Ze may terminate and restart it" | agrees | Process supervision does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of files under both directories | "through a systemd unit, or by starting the binary directly" | agrees | The way VPP is started does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` of files under both directories | "Ze reconnects and can read the state it configured" | agrees | An explicit name is still compared exactly. With an empty setting Ze reads the namespace VPP reports, so pairs in VPP's default namespace stay readable (AC-6) |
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
| `docs/research/vpp-deployment-reference.md` | Facts | `// Design:` of files under both directories | "In VPP v26.06, with no `default netns` in the `linux-cp` section and an empty `netns` in `lcp_itf_pair_add_del`, `lcp_itf_pair_create` gives `tap_create_if` no host namespace, so the TAP is created in the network namespace of the VPP process. A non-empty default is opened as `/var/run/netns/<name>`." | agrees | The new default rests on this: when nothing gives VPP a default namespace, an empty value puts the TAP where VPP runs (A-1) |
| `docs/research/vpp-deployment-reference.md` | Facts | `// Design:` of files under both directories | "In VPP v26.06, `lcp_itf_pair_create` replaces an empty `netns` with the `linux-cp` default namespace before it stores the pair, and `lcp_itf_pair_details` reports the stored name. A pair created with an empty `netns` therefore reads back with the name of the default when one is set, and with an empty name when none is." | agrees | Readback and the runtime doctor check rest on this when VPP has a default namespace (A-4) |
| `docs/research/vpp-deployment-reference.md` | Facts | `// Design:` of files under both directories | "VPP v26.06 `linux_nl_plugin.so` opens its netlink sockets in the `linux-cp` default namespace, or in the network namespace of the VPP process when no default is set. It opens the notification socket when the first LCP pair is added and applies the route changes announced from then on; it dumps the routes that already exist only when it resynchronizes after a socket error." | agrees | With the new default the plugin follows the host's route changes (R-4) |
| `docs/research/vpp-deployment-reference.md` | Facts | `// Design:` of files under both directories | "VPP v26.06 `linux_nl_plugin.so` copies into the VPP FIB the Linux unicast routes whose next-hop interface maps to a VPP interface (the TAP of an LCP pair, or a VLAN or tunnel interface the plugin tracks), and the blackhole, unreachable and prohibit routes whatever their interface. It skips routes of protocol `kernel` and of the Linux `local` table. Routes of protocol `static` or lower take the FIB source `lcp-rt` at priority 0x10, and other protocols take `lcp-rt-dynamic` at 0x11. The lower priority value wins, so for the same prefix both hide a route from a source at 0x80, the priority of `FIB_SOURCE_API`." | agrees | Ze's source `ze-fib-vpp` is at 0x80, so a copied route hides Ze's for the same prefix. R-4 and Landing order cover it |
| `docs/research/vpp-deployment-reference.md` | Facts | `// Design:` of files under both directories | "VPP v26.06 can change the `linux-cp` default namespace while it runs: the handler of the API message `lcp_default_ns_set` calls `lcp_set_default_ns`, which replaces the default and touches no existing pair. `lcp_itf_pair_create` reads the default at each creation, so the new value applies only to the pairs created after it." | agrees | R-7 and the `lcp_default_ns_set` alternative rest on this, and so does the message on a misplaced pair: a pair stays where it was created (AC-6) |
| `docs/research/vpp-deployment-reference.md` | Facts | `// Design:` of files under both directories; row added with this spec | "In VPP v26.06 the CLI command `lcp default netns <name>` calls `lcp_set_default_ns`, so it sets the `linux-cp` default namespace as the API message does. It can stand in a file of CLI commands that VPP runs when it starts: the file that `exec <file>` or `startup-config <file>` names in the `unix` section of `startup.conf`." | agrees | A VPP that Ze starts can have a default namespace too, through `vpp startup-cli-file`. The warning names startup command files as a place to look (AC-6) |
| `docs/research/vpp-deployment-reference.md` | Facts | `// Design:` of files under both directories; row added with this spec | "In VPP v26.06 the CLI command `show lcp [phy <interface>]` prints the `linux-cp` default namespace, or `<unset>` when there is none, and then the LCP pairs, or the one pair of the named interface. A pair stored with a namespace is printed with its name." | agrees | The warning about a pair Ze cannot judge names this command (AC-7) |
| `docs/research/vpp-deployment-reference.md` | Facts | `// Design:` of files under both directories; row added with this spec | "In VPP v26.06, `lcp_itf_pair_create` refuses an interface that already has an LCP pair with `VNET_API_ERROR_VALUE_EXIST`, and leaves the existing pair as it is." | agrees | This is why a second add loses the record of a live pair today (AC-8) |
| `docs/research/vpp-deployment-reference.md` | Facts | `// Design:` of files under both directories; row added with this spec | "In VPP v26.06, `lcp_itf_pair_get_v2` for one interface and the delete of `lcp_itf_pair_add_del` both answer `VNET_API_ERROR_INVALID_SW_IF_INDEX` when that interface has no LCP pair, and also when VPP has no such interface." | agrees | Ze reads this answer as "no pair", and any other failure as no answer (AC-8, AC-10) |
| `docs/research/vpp-deployment-reference.md` | Facts | `// Design:` of files under both directories; row added with this spec | "In VPP v26.06, deleting an interface also deletes its LCP pair." | agrees | This is why a pair with the recorded TAP name marks the interface Ze created (AC-9, AC-10) |
| `docs/research/vpp-deployment-reference.md` | Facts | `// Design:` of files under both directories; row added with this spec | "In VPP v26.06, the add of `lcp_itf_pair_add_del` for an index that no VPP interface has is refused with `VNET_API_ERROR_INVALID_SW_IF_INDEX`, and no TAP is created." | agrees | An add for an index that is no longer in use fails the apply, so the dummy is not left without a TAP in silence |
| `docs/research/vpp-deployment-reference.md` | Facts | `// Design:` of files under both directories; row added with this spec | "In VPP v26.06, `lcp_itf_pair_create` does not check whether the TAP name is in use, and `tap_create_if` opens a multi-queue TAP when Linux offers one and never sets `IFF_TUN_EXCL`. Linux v6.18 `tun_set_iff` attaches such an open to an existing multi-queue TAP of that name, so the add can succeed and two VPP interfaces then share one TAP. When the device of that name is not a multi-queue TAP, `tun_set_iff` refuses and the add fails." | agrees | R-5 rests on this, and so does the order of the remedy: Ze is stopped before VPP restarts |
| `docs/research/vpp-deployment-reference.md` | Facts | `// Design:` of files under both directories; row added with this spec | "In VPP v26.06 one LCP pair can be given a namespace of its own, which VPP uses in place of the `linux-cp` default: the `netns` field of `lcp_itf_pair_add_del` names it, and so does the CLI command `lcp create <interface> host-if <name> netns <namespace>`." | agrees | The warning names an `lcp create` line as a likely cause, and claims no complete list (AC-6) |
| `docs/research/vpp-deployment-reference.md` | Facts | `// Design:` of files under both directories; row added with this spec | "VPP v26.06 can give the index of a deleted interface to an interface created later, because both come from one pool of free indexes. The `sw_interface_event` message that reports a deletion carries the index and no name." | agrees | This is why Ze reads the pair before it trusts an index it holds (AC-10) |
| `docs/research/vpp-deployment-reference.md` | Facts | `// Design:` of files under both directories; row added with this spec | "In VPP v26.06 each pair that `show lcp` prints is one row, which holds the VPP interface, the VPP side of the TAP, the Linux name of the TAP, its Linux index and, for a pair stored with a namespace, `netns <name>`." | agrees | The operator finds the row of an interface by its TAP name, and reads the namespace in it (AC-7) |
| `docs/research/vpp-deployment-reference.md` | Facts | `// Design:` of files under both directories; row added with this spec | "`ip netns pids <name>` of iproute2 v6.12.0 prints the id of each process whose `/proc/<pid>/ns/net` has the device and inode of the file that names the namespace, so a second name for the same namespace gives the same list. It prints an error when it cannot open that file." | agrees | The operator can tell from it whether Ze runs in the namespace that `show lcp` names (AC-7) |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "we should use/store the hash of the yang we pre-compiled" | agrees | The schema cache is regenerated from the changed YANG module as for any YANG change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated file is added to Git |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "The interactive CLI and config editor follow shell key conventions" | agrees | No editor key changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "The settings a client gives feature X" | agrees | The leaf stays in VPP's own module, and no other module gains a VPP setting |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | No BFD leaf changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "Standardize all BFD clients on the BGP form" | agrees | No BFD leaf changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "offers adoption when it opens" | agrees | Editor sessions do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "The adoption offer is by identity (account and origin)" | agrees | Editor sessions do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "Adopting requires the `config set` permission" | agrees | Editor sessions do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "Only the sessions of the same user and the same origin are offered" | agrees | Editor sessions do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "The config editor's session verbs are verb first" | agrees | Editor sessions do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "The allow and deny source lists of a service are checked by the service itself" | agrees | No source list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "WireGuard, whose socket the kernel holds" | agrees | WireGuard does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "is Ze's one named list of addresses and prefixes" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "that names an empty address group is refused at commit" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "may stand alone in any address list and means nobody" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "is accepted and blocks nobody: writing `none` is explicit" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "is superseded where it refuses a blocking rule naming a group" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "Every named definition a config references by `@name` lives under `policy`" | agrees | No named definition is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "names each source of its members by the form of its entries" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "A list may name a defined empty group alongside other members" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "`interface-group` with `interface`" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "is refused even beside usable literals or groups" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "The longest matching prefix wins across service" | agrees | No source list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "Equal-length matches on both service lists deny access" | agrees | No source list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "requires a confirmed commit with automatic rollback" | agrees | Confirmed commits do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "root against data-plane pruning at startup" | agrees | Startup pruning does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "Investigate chained set lookups and XFRM marks" | agrees | IPsec does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "has at most one membership source among" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "accepts HTTP and HTTPS without a scheme warning" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "modifier for the complement of membership" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "Refuse inversion on an empty placeholder or explicit `none`" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "is narrowed under the Linux `nf_tables` limit" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "stay separate from unary `address-group` so BGP prefix-lists" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "The two 2026-12-18 rows above are superseded" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "When the same YANG structure or type is needed in two places" | agrees | The leaf keeps its one YANG definition |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source anchors to `internal/component/iface` | "for the fixed MSS in firewall and policy routing rules" | agrees | No such leaf changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "The pipe wins: a command path names the subject and stops" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "It may narrow that answer, extend it, transform it, or deliver it somewhere, such as to a file" | agrees | No pipe changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "reserve storage for its restart marker before it is needed" | agrees | Graceful restart does not change |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "a record holding scalar keys beside a nested list" | agrees | No output layout changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "are retired into `show bgp`" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "are declarative through configuration editing and `commit`" | agrees | No interface command is added |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "they change the machine's state directly, in place of the Unix commands" | agrees | The shell commands do not change |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "Each operational subject owns one rich, logically nested data tree" | agrees | No command output changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "are standard pipe commands across subjects" | agrees | No pipe changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "fits the terminal horizontally" | agrees | No output layout changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "Identity-keyed maps no longer exist" | agrees | No command output changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "field names across all five `show bgp` peer-row commands" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "Uniform route payload shape and pipe lookup" | agrees | No route output changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "keys declares one default selector" | agrees | No selector changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "When the one word typed after a command names a view" | agrees | No view changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "A word left over after a command's declared grammar" | agrees | No command grammar changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "You should have a default key for each limit for each command" | agrees | No selector changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "is a registered BGP address-family name only" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "Ze owes no backward compatibility to its own earlier command spellings" | agrees | No command spelling changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "A command may not register a view" | agrees | No view is registered |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "A configured object whose name is the word of a child command" | agrees | No command or name check changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "is an IP form and only an IP form" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "is pre-processing: it narrows the command's own data" | agrees | No pipe changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "The BGP peers are their own subject" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "answers the peer rows themselves, a list, not the overview record" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "answers the BGP summary as the summary command of the other NOSes does" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "the state cell of each peer of" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "names the configured peer in `name`, not `peer`" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "Every operational JSON key and every displayed CLI table heading is plain English" | agrees | No JSON key or heading is added |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "On `show bgp peer`, the default key is `name`" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "we also want to be able to filter per the destination ip" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "selects peers in remote AS 65001" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "`name` selects a configured name only" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of files under `internal/component/iface` | "A named commit holds announcements through its own action" | agrees | No BGP command changes |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | source anchor to `internal/component/iface` | "starts each declared external program in query mode" | agrees | Offline validation does not change |
| `docs/architecture/fleet-config.md` | Design decisions | `// Design:` of a file under `internal/component/iface` | "installs it on the running listener at that reload" | agrees | Managed listeners do not change |
| `docs/architecture/fleet-config.md` | Design decisions | `// Design:` of a file under `internal/component/iface` | "Allow first provisioning and later edits from the device’s web Config tab" | agrees | Fleet editing does not change |
| `docs/architecture/update-building.md` | Design decisions | `// Design:` of a file under `internal/component/iface` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | BGP UPDATE building does not change |
| `docs/architecture/update-building.md` | Design decisions | `// Design:` of a file under `internal/component/iface` | "A condition-flip rebuild of a direct row" | agrees | BGP UPDATE building does not change |
| `docs/features/dns-resolver.md` | Design decisions | `// Design:` of a file under `internal/component/iface` | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | DNS does not change |
| `standards/rfc/short/rfc2516.md` | Compliance Checklist | PPPoE client tests under `internal/component/iface` | "[RFC2516-5.1-2] [MUST] The Host sends the PADI packet with the DESTINATION_ADDR set to the broadcast address. (§5.1)" | agrees | No PPPoE frame changes. Readback only tells PPPoE which namespace holds the control device it sends and receives discovery on |

## Data Flow (MANDATORY)

### Entry Point
- An operator configuration with `vpp { enabled true; ... }`, whose `vpp/lcp/netns` is omitted, empty, or a name, with or without `bgp { ... }`.
- It reaches the VPP component as the JSON `vpp` section, and `ze doctor` as the config tree.

### Transformation Path
1. **Schema:** the YANG leaf declares the default `""`. Validation and commit accept an omitted leaf as before.
2. **Settings:** `ParseSettings` starts from an empty `LCP.Netns`, and `parseLCP` replaces it when the leaf is present. `Validate` runs `validateNetns` when LCP is enabled.
3. **startup.conf:** when Ze writes the file, `GenerateStartupConf` omits `default netns` for an empty name, so the file gives VPP no default namespace. The operator's `vpp startup-cli-file`, which Ze runs after VPP starts, can still set one. With `vpp.external true` Ze writes no file and runs none, and VPP holds the default the operator gave it, if any.
4. **Pair creation:** `SetupLCPPair` reads the pair of the interface. If VPP holds the expected one, Ze adds nothing and records it. If VPP holds none and Ze has no record, Ze adds one with an empty namespace. With no default, VPP creates the TAP in its own namespace, which is Ze's when Ze starts VPP. With a default, VPP creates it there and stores that name with the pair.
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
- `SetupLCPPair` of the `Backend` interface - its answer for a pair VPP already holds, which the apply and recreate steps of a dummy accept.
- `applyIfaceOperation` - the undo of a removed dummy, which gives the dummy its pair back.
- `GetLCPPair` - the readback of the PPPoE access path. `SetupLCPPair`, `RemoveLCPPair`, `handleEvent` and the new doctor check share its VPP exchange (`readLCPPair`) and start from the VPP index instead of a native name.
- `vppDoctorChecks` - the table that registers the new runtime check.
- `doctor-vpp-lcp-netns` - the text `ze show diagnostic` prints.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The value still flows from YANG through `ParseSettings` to `startup.conf` and the interface backend |
| No unintended coupling (components stay isolated) | Yes | BGP and `internal/core/network` are untouched |
| No duplicated functionality (extends existing, does not recreate) | Yes | Each new read of a pair goes through the exchange `GetLCPPair` already uses, and the check reports under the existing code. The answer for a kept pair is the existing `ErrInterfaceExists` |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Configuration and doctor paths only |
| Registration over hardcoding, outbound (`ai/rules/plugins.md`) | Yes | The new check registers from the backend's own `vppDoctorChecks` table. No command, handler or core switch case is added |
| Registration over hardcoding, inbound (`ai/rules/principles.md`) | Yes | The one new name is the check `vpp-lcp-netns-observed`. The doctor registry finds it by phase, so no other list names it |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | With no `default netns` line and an empty per-pair namespace, VPP creates the TAP in its own namespace | `lcp_get_default_ns`, `lcp_set_default_ns` and `lcp_itf_pair_create` in `third_party/vpp-linux-cp/src/` (v25.10), and the same functions in upstream VPP v26.06 | TAPs would land elsewhere, or pair creation would fail | Source read of both versions. `TestVPPBondLACPDeployment` creates a pair with an empty namespace on real VPP v26.06; it does not check which namespace holds the TAP | confirmed by source |
| A-2 | An empty string default is valid on a `string` leaf in Ze's schema builder | `validateLeafDefaults` and `checkModuleDefault` in `internal/component/config/yang_schema.go`; `internal/component/config/system/yang/ze-system-conf.yang` already declares one | The schema would record a build error | The config and VPP unit tests | confirmed by read |
| A-3 | Nothing outside `internal/component/vpp`, `internal/plugins/iface/vpp` and `test/ui/doctor-vpp-lcp-netns.ci` relies on an omitted leaf meaning `"dataplane"` | The search under Changed-Wire Census: the PPPoE and LCP readback fixtures and `test/parse/vpp-config-full.ci` set the name, `test/parse/vpp-config-minimal.ci` only validates | Another test turns red | The scoped tests | confirmed by search |
| A-4 | VPP reports the default namespace's name for a pair created with an empty namespace | `lcp_itf_pair_create`, `lcp_itf_pair_add` and `send_lcp_itf_pair_details` in `third_party/vpp-linux-cp/src/` (v25.10), and the same functions in upstream VPP v26.06 | The runtime check would stay silent on a misplaced TAP, and PPPoE would look for it in the wrong namespace | Source read of both versions. `TestVPPLCPDefaultNetnsDeployment` proves it on real VPP v26.06 | confirmed by source |
| A-5 | The interface backend, with its pair records, is the same one from one apply to the next | `applyPendingConfig` in `internal/component/iface/register.go` loads a backend only when the configured backend changes; a VPP reconnection loads another one (`reconcileOnVPPReady`) | The second apply would create a second loopback instead of meeting the pair of the first | Read. `TestApplyExistingDummyKeepsLCPPair` applies twice on one backend | confirmed by read |
| A-6 | VPP answers `VNET_API_ERROR_INVALID_SW_IF_INDEX`, and nothing else, when it holds no pair for an index | `vl_api_lcp_itf_pair_get_v2_t_handler` and `lcp_itf_pair_delete` in upstream VPP v26.06 and in `third_party/vpp-linux-cp/src/` (v25.10) | The first apply of every dummy would fail, because Ze would read the answer as a failed read | Source read of both versions. `TestVPPLCPDefaultNetnsDeployment` creates its first pairs on real VPP v26.06 | confirmed by source |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A configuration that omits the leaf and expects `"dataplane"` now gets its TAPs in the host namespace | The tests that pin the old default turn red until updated | Thomas ruled for the change, and no release has shipped VPP. An operator who wants the isolation writes `netns dataplane` |
| R-2 | The reworded description breaks the advice rules | `TestDoctorLCPNetnsCodeDescription` or `TestDoctorLCPNetnsRemediation` turns red | Keep both remedies and never advise `"host"` or `"root"` |
| R-3 | The functional tests cover only one of the silent and warning paths | One of the two `.ci` files is missing | `doctor-vpp-lcp-netns.ci` sets `netns dataplane`; `doctor-vpp-lcp-netns-default.ci` omits the leaf |
| R-4 | With the new default, VPP's `linux-nl` plugin follows the host's route changes. It copies unicast routes through an LCP TAP, and every blackhole, unreachable and prohibit route, into the VPP FIB under a source that outranks Ze's own (`fibSourcePriority` in `internal/plugins/fib/vpp/routesource.go`). The cited Facts rows give the details, read from source and not run | A route in VPP's FIB from source `lcp-rt` or `lcp-rt-dynamic` hides the `ze-fib-vpp` one | Owned by `plan/post-release/features/spec-vrf.md` (its R-2 and AC-9), which must settle it for the pinned v26.06. Land this change with or after that fix (Landing order). An explicit `vpp.lcp.netns` keeps the plugin off the host's routes |
| R-5 | A TAP takes the Ze interface's name, so in the host namespace it can meet a device that already has that name. When the device is not a multi-queue TAP, the add fails. When it is one, such as the TAP of another pair of the same VPP, the add can succeed and two interfaces share one TAP (Facts of `docs/research/vpp-deployment-reference.md`; not run) | LCP pair creation fails at apply for that interface, or `sudo vppctl show lcp` prints two rows with one TAP name | For the failure, rename the Ze interface or remove the device. Ze refuses a TAP name it has recorded for another interface, so the sharing needs a pair Ze has no record of, as after Ze starts or reconnects over a running VPP (Known Limitations). It happens so today, and each remedy in this spec stops Ze before VPP restarts to avoid it |
| R-6 | VPP puts TAPs in a namespace that Ze did not name, or still holds pairs made under an earlier setting, so an empty setting does not put the TAPs where Ze runs. Without rows 5 and 6 of Behavior to change, PPPoE access preparation would fail and `ze doctor` would say nothing | `doctor-vpp-lcp-netns` naming a namespace the configuration does not name | Readback accepts and returns the name VPP reports, and the runtime check names it with both remedies (AC-6) |
| R-7 | An empty setting no longer proves that all pairs share one namespace: the default of a running VPP can be changed between two pair creations (Facts of `docs/research/vpp-deployment-reference.md`) | The runtime check names more than one namespace, or PPPoE refuses the access | `prepareAccessConfiguration` already refuses PPPoE accesses in different namespaces, so discovery does not run over a mixture. The message of the runtime check says that PPPoE needs one namespace |
| R-8 | The runtime check warns an operator whose router runs only PPPoE and needs nothing changed | A report of a `doctor-vpp-lcp-netns` warning on a PPPoE-only router | Accepted by this design: the message says when PPPoE works there, and a warning leaves the box ready |
| R-9 | The rollback of a failed apply removes a pair that an earlier apply made, so BGP loses the address it is bound on | `TestApplyExistingDummyKeepsLCPPair` turns red | The backend answers `ErrInterfaceExists` for a kept pair instead of plain success, so the apply knows that it created nothing and its undo removes nothing (AC-8) |
| R-10 | Reading the pair in the monitor delays the reports behind it by up to 5 seconds when VPP does not answer | Interface events arrive late while VPP is not answering, and GoVPP drops one when 64 are waiting | Accepted: Ze reads a pair only for a deletion report about an interface with a record. A dropped deletion report is the case of AC-10 (b) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | On a VPP configuration that omits the leaf: LCP pairs fail to be created or land where Ze cannot bind, or `ze doctor` reports a sound configuration, or stays silent on an explicit name. Over a VPP with its own default namespace, PPPoE cannot prepare its accesses. If the kept-pair answer is wrong, a dummy interface has no TAP, or a rollback removes a live one |
| How is it reverted? | One commit revert. An operator can also set `vpp.lcp.netns dataplane`. No stored state changes |
| Who else touches this path? | `plan/post-release/features/spec-vrf-0-umbrella.md`, `plan/post-release/features/spec-vrf.md` and `plan/post-release/features/spec-vrf-management-listeners.md` need this default. `plan/post-release/features/spec-pppoe-vpp-dataplane.md` still names `dataplane` as the default in its reading notes and its A-5 (Owed corrections) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze doctor config <file>` with `bgp` and `vpp { lcp { enabled true } }`, `netns` omitted | → | `checkVPPLCPNetns` with the omitted-leaf fallback | `test/ui/doctor-vpp-lcp-netns-default.ci` |
| `ze doctor config <file>` with `bgp` and `vpp { lcp { enabled true; netns dataplane } }` | → | `checkVPPLCPNetns` to `lcpNetnsConfigDiagnostic` | `test/ui/doctor-vpp-lcp-netns.ci` |
| A delivered `vpp { enabled true }` section, `lcp.netns` omitted | → | `ParseSettings` to `GenerateStartupConf` | `TestManagedStartupDefaultsAndExplicitHugepagesPreserveOutput` |
| `ze doctor` with a daemon running over a VPP that has its own default namespace, `lcp.netns` omitted | → | `vpp-lcp-netns-observed` in the `runtime` phase, to `readLCPPair` | `TestDoctorLCPNetnsObserved` (the registered check, read from the registry the daemon runs), `TestVPPLCPDefaultNetnsDeployment` (real VPP) |
| A second commit of an interface section that keeps an enabled dummy, on the VPP backend with LCP enabled | → | the dummy step of the interface apply, to `SetupLCPPair` | `TestApplyExistingDummyKeepsLCPPair`, `TestVPPLCPDefaultNetnsDeployment` (real VPP) |
| VPP reports that it deleted a dummy interface, and the interface configuration is then applied again | → | `CreateDummy`, then `SetupLCPPair` over the old record | `TestApplyAfterVPPDeletedDummyMakesNewPair`, `TestVPPLCPDefaultNetnsDeployment` (real VPP) |
| VPP reports a deletion for an index that a new interface of Ze's already has | → | `handleEvent`, to `readLCPPair` | `TestLateDeletionReportKeepsLiveName` |
| A commit that removes a dummy interface, or its undo | → | `applyIfaceOperation`, to `DeleteInterface` or to `CreateDummy` and `SetupLCPPair` | `TestDeleteInterfaceChecksPair`, `TestUndoRemoveDummyRestoresLCPPair` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | The `vpp/lcp/netns` leaf of the VPP YANG schema | The leaf has the default `""`, the schema builds, and its description and help say that an omitted or empty leaf leaves the LCP TAPs in VPP's own namespace, unless something other than this leaf gives VPP a default namespace. The schema default, the seed of `ParseSettings` and the fallback of `checkVPPLCPNetns` are the same value | Explicit names stay valid, because an operator may run Ze inside a named namespace |
| AC-2 | `ParseSettings` given an enabled VPP section, with no `lcp` block or with one that omits `netns` | `LCP.Netns` is empty, `Validate` accepts it, and `GenerateStartupConf` writes a `linux-cp` section that holds `lcp-sync` and `lcp-auto-subint` and no `default netns` line | An explicit name is kept as written and still gives `default netns <name>`, for the same operator |
| AC-3 | `ze doctor` given `bgp` and `vpp { lcp { enabled true } }` with `netns` omitted, and no daemon running, so only the configuration is judged | `ze doctor` prints its complete JSON report, `checkVPPLCPNetns` returns zero findings even when the namespace directory can be probed, and the report holds no `doctor-vpp-lcp-netns` | Other doctor findings stay, such as `doctor-vpp-lcp-plugin` and `doctor-runtime-not-checked`, because they report other conditions. The second says that the check of AC-6 did not run |
| AC-4 | `ze doctor` given `bgp` and an explicit `netns dataplane`, `netns host` or `netns root` | `dataplane` gives `doctor-vpp-lcp-netns` with the name and "is not root-reachable", and on Linux a second finding when the namespace is absent. `host` and `root` give the one marker warning. The `fix` of the marker warning, of the BGP warning and of a failed probe is `delete vpp lcp netns`, and the configuration without the leaf gives none of these findings. The `fix` of the absent namespace stays `sudo ip netns add dataplane`. `ze show diagnostic doctor-vpp-lcp-netns` prints both working remedies and the new default | These warnings stay because Ze still runs in one namespace and cannot bind in another |
| AC-5 | `docs/guide/vpp.md` and `docs/research/vpp-deployment-reference.md` after the change | Both pages state that `vpp.lcp.netns` defaults to empty, which leaves the TAPs in VPP's own namespace unless VPP was given a default namespace elsewhere. They name those places (an operator's `startup.conf`, and an `lcp default netns` line in a startup command file, `vpp startup-cli-file` included), say that changing the leaf moves no pair of a VPP that keeps running, and name `network { instance }` as the way routing is separated. Both say which interface kinds have an LCP pair, and the other rows of Owed corrections are done. Neither page, nor the doctor code description, says that netns-aware BGP binding is specced | The IPng reference values keep `dataplane`, because they describe IPng's deployment and not Ze's default |
| AC-6 | A running VPP has the default namespace `dataplane`, from its own `startup.conf` or from `lcp default netns dataplane` in the file `vpp startup-cli-file` names. Ze's leaf is omitted or empty, and Ze has created LCP pairs for a bond and a dummy interface | `GetLCPPair` returns each pair with the namespace `dataplane`, so PPPoE can open its control device there. `ze doctor` gives one `doctor-vpp-lcp-netns` warning that names both interfaces and `dataplane`, says that the setting is empty, says that a service listening on their addresses, BGP included, is not reached through those TAPs and that PPPoE works while its accesses share one namespace, and gives the likely causes and both remedies as "The runtime check `vpp-lcp-netns-observed`" lists them. It says that there can be other causes, and it does not say that VPP holds a default namespace. Its `fix` is `ze show diagnostic doctor-vpp-lcp-netns`, which prints the same causes and remedies. The answer is the same whoever starts VPP, with and without `bgp` in the configuration, and with no configuration tree | No warning when Ze runs in that namespace, because Ze can bind there, or when the pair is in VPP's unnamed namespace. With an explicit leaf that differs from the reported name, readback still refuses the pair, because the operator asked for one namespace and got another |
| AC-7 | The case of AC-6, but Ze cannot compare the reported namespace with its own, or cannot read a pair back | `ze doctor` gives one `doctor-vpp-lcp-netns` warning for all such pairs. It names each interface with its cause, names `sudo vppctl show lcp`, and says what the operator does for each answer, as the table in "The runtime check `vpp-lcp-netns-observed`" lists them, with Ze's process id for `sudo ip netns pids`. Its `fix` is that of AC-6, and the text it prints says the same. It claims neither that a pair is misplaced nor that it is sound. A healthy bond or dummy pair is never reported as unreadable | No warning when Ze has created no pair, because there is nothing to read |
| AC-8 | The interface configuration is applied a second time, with an enabled dummy interface that the first apply created, on the VPP backend with LCP enabled. The dummy's recreate step meets the same case | The apply succeeds and sends VPP no second pair add. Ze still holds the pair's record, so deleting the dummy removes the pair first, a bond still refuses the dummy as a member, another interface still cannot take its TAP name, and the check of AC-6 still reads the pair. When a later step of that apply fails, its rollback leaves the pair in place | A dummy that the apply itself created gets its pair, and a rollback removes both. A pair VPP refuses for an interface that has none still fails the apply, because the interface would have no TAP |
| AC-9 | The pair of a dummy and Ze's record of it part ways: (a) the dummy was deleted outside Ze and Ze has handled VPP's report of it; (b) VPP refuses or does not answer the delete of a pair; (c) VPP restarted, or Ze reconnected to a VPP that kept running; (d) a commit that removed the dummy is undone | (a) The next apply creates the dummy and a new pair, whether VPP gives the dummy its old index or another. A commit that removes the dummy instead succeeds and sends VPP no delete. (b) The removal fails and Ze keeps the record and the interface. (c) Over a restarted VPP, the apply that creates the dummy creates its pair. Over a VPP that kept running, a pair VPP reports for the dummy under its own TAP name is recorded, and no second add is sent. (d) The dummy has a pair and a record again | After a reconnection a pair Ze cannot match to a Ze name stays unrecorded (Known Limitations) |
| AC-10 | VPP gave the index of a deleted dummy or bond to another interface, and (a) the report of the deletion reaches Ze after Ze named the new interface and made its pair, or (b) the report did not reach Ze, which still holds the index under the old name | (a) The new interface keeps its name and its record, and a removal reaches it. If the configuration still has the deleted interface, Ze still holds the index under its old name too, and (b) applies to it. (b) An apply that sets up the dummy's pair, and a removal of the dummy or bond, both fail: Ze sends no pair add, no pair delete and no interface delete, and the record stays. The error names the interface and what VPP reports, and tells the operator to stop Ze, restart VPP and start Ze. No message of this spec tells the operator to delete the interface and add it again | A report handled between the creation of an interface and that of its pair still removes the name, and other uses of an index are not checked, because no pair marks the interface there (Owned journal rows) |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|---------------------|-----------------------|
| 1 | Enables VPP and BGP without naming a namespace, and runs `ze doctor` | YANG default to `ParseSettings` to `startup.conf`, and config tree to `checkVPPLCPNetns` | `test/ui/doctor-vpp-lcp-netns-default.ci`, `TestManagedStartupDefaultsAndExplicitHugepagesPreserveOutput` |
| 2 | Sets `netns dataplane` beside BGP and runs `ze doctor` | config tree to `checkVPPLCPNetns` to the warning with both remedies | `test/ui/doctor-vpp-lcp-netns.ci`, `TestDoctorLCPNetnsIsolated` |
| 3 | Runs `ze show diagnostic doctor-vpp-lcp-netns` after that warning | the registered code description | `TestDoctorLCPNetnsCodeDescription` |
| 4 | Runs VPP from a `startup.conf` with `default netns dataplane`, points Ze at it without naming a namespace, and runs `ze doctor` | an empty field to VPP, the reported name through `readLCPPair` to the runtime check | `TestDoctorLCPNetnsObserved`, `TestVPPLCPDefaultNetnsDeployment` |
| 5 | Commits a change to an interface configuration that already has a dummy interface, over VPP | the interface apply to `CreateDummy` and `SetupLCPPair`, both of which keep what exists | `TestApplyExistingDummyKeepsLCPPair`, `TestSetupLCPPairAsksVPP` |
| 6 | Commits again after someone deleted the dummy interface in VPP | the deletion event to the monitor, which drops the name, then the interface apply, which creates the dummy and its pair | `TestApplyAfterVPPDeletedDummyMakesNewPair`, `TestVPPLCPDefaultNetnsDeployment` |
| 7 | Removes a dummy interface whose VPP index now belongs to another interface | the commit to `DeleteInterface`, which reads the pair, deletes nothing and says how to recover | `TestDeleteInterfaceChecksPair` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestParseSettings` (minimal case) | `internal/component/vpp/config_test.go` | An omitted leaf parses as empty (AC-2) | update |
| `TestEmptyNetnsSurvivesParseAndValidate` | `internal/component/vpp/config_test.go` | Omitted and empty both parse as empty and validate; an explicit name is kept (AC-2) | update |
| `TestManagedStartupDefaultsAndExplicitHugepagesPreserveOutput` | `internal/component/vpp/managed_startup_test.go` | The default output has no `default netns` line (AC-2) | update |
| `TestGenerateStartupConfEmptyNetnsOmitsDirective` and the explicit `dataplane` cases | `internal/component/vpp/startupconf_test.go` | An explicit name still gives `default netns <name>` (AC-2) | keep |
| `TestDoctorLCPNetnsDefaultSilent` | `internal/plugins/iface/vpp/register_test.go` | Takes the place of `TestDoctorLCPNetnsDefaultIsolated`, whose asserted default Thomas's ruling reverses: an omitted leaf gives no finding, with a live probe directory (AC-3) | replace |
| `TestDoctorLCPNetnsIsolated`, `TestDoctorLCPNetnsRootMarkerWarns`, `TestDoctorLCPNetnsMarkerWithLiveProbe`, `TestDoctorLCPNetnsEmptyLeafSilent`, `TestDoctorLCPNetnsNoBGP`, `TestDoctorLCPNetnsDisabled`, `TestDoctorLCPNetnsAbsentFromHost`, `TestDoctorLCPNetnsPresentOnHost`, `TestDoctorLCPNetnsProbeError`, `TestDoctorLCPNetnsRemediation`, `TestDoctorLCPNetnsCodeDescription` | `internal/plugins/iface/vpp/register_test.go` | Which findings an explicit value gives, and their messages, do not change (AC-4) | keep |
| `TestDoctorLCPNetnsExplicitFix` | `internal/plugins/iface/vpp/register_test.go` | The marker warning, the BGP warning and a failed probe carry `delete vpp lcp netns`, and an absent namespace carries `sudo ip netns add <name>`. The same tree without the leaf gives no finding (AC-4) | new |
| `TestLCPNetnsDefaultsAgree` | `internal/plugins/iface/vpp/register_test.go`, a package that can read all three | The default is written three times, because YANG cannot name a Go value. The test reads the leaf's default from the compiled YANG module, and fails when the leaf is missing, declares no default, or declares one that is not empty. It then requires `ParseSettings` of an omitted leaf to give that value, and `checkVPPLCPNetns` on an omitted leaf to give the findings it gives for that value written out. Changing any one of the three alone turns it red (AC-1) | new |
| `TestGetLCPPairEmptySettingReturnsReportedNamespace` | `internal/plugins/iface/vpp/lcp_query_test.go` | An empty setting and a pair reported in `dataplane` give the pair with that name (AC-6) | new |
| `TestLCPPairReadRefusesIncompleteReadback` ("wrong namespace"), `TestLCPPairReadPreservesEmptyNamespace` | `internal/plugins/iface/vpp/lcp_query_test.go` | An explicit setting still refuses another name, and an unnamed namespace still reads back as empty (AC-6) | keep |
| `TestDoctorLCPNetnsObserved` | `internal/plugins/iface/vpp/register_test.go` | Finds the check in the registry's `runtime` phase and runs it over a faked pair readback. One warning for `dataplane`, with the likely causes, the statement that there can be others, both remedies and the `fix` of AC-6, and no claim that VPP holds a default namespace. The same warning with `vpp.external` true and false, and with a tree that holds `bgp`, a tree without it, and no tree. None for an unnamed namespace, for the namespace Ze runs in, with an explicit setting, with LCP disabled, or with no pair (AC-6) | new |
| `TestDoctorLCPNetnsObservedNativeNames` | `internal/plugins/iface/vpp/register_test.go` | A bond whose native name is `BondEthernet0`, and a dummy whose link read has recorded `loop0`, are both read back and judged by their namespace, never reported as unreadable (AC-7) | new |
| `TestDoctorLCPNetnsObservedCannotTell` | `internal/plugins/iface/vpp/register_test.go` | An absent namespace path, an unreadable one, a VPP that holds no pair, a VPP that does not answer, and a pair whose TAP name is not the recorded one each give one warning with its cause, with what to do for each answer of `show lcp`, and with no claim that the pair is misplaced. Two such pairs give one warning that names both causes (AC-7) | new |
| `TestSetupLCPPairAsksVPP` | `internal/plugins/iface/vpp/apply_test.go` | One case for each row of the table in "How Ze keeps the pair record", with and without an earlier record. A pair VPP holds: no add, `iface.ErrInterfaceExists`, and a record, a new backend included. No pair and no record: one add and a new record, or no record when VPP refuses the add. Each other row: an error with its fix, no add, the record unchanged. The `host` setting has its own fix, and no error advises to delete the interface (AC-8, AC-9, AC-10) | new |
| `TestDeleteInterfaceChecksPair` | `internal/plugins/iface/vpp/apply_test.go` | For a dummy and a bond. The recorded pair: the pair is deleted, then the interface. No pair, another TAP name, no answer, or a refused pair delete: an error, no interface delete, the record kept. A record without an index: success, nothing sent, the record gone. No record: as today (AC-9, AC-10) | new |
| `TestApplyAfterVPPDeletedDummyMakesNewPair` | `internal/plugins/iface/vpp/monitor_replay_test.go` | A deletion event for a dummy whose pair is gone drops the name. `CreateDummy` and `SetupLCPPair` then create a loopback and a pair, once on the old index and once on another (AC-9) | new |
| `TestLateDeletionReportKeepsLiveName` | `internal/plugins/iface/vpp/monitor_replay_test.go` | A deletion event for an index that holds the recorded pair keeps the name, and so does one for which VPP does not answer the read. With another pair or none, the name goes. An interface without a record loses its name as today, with no read (AC-10) | new |
| `TestUndoRemoveDummyRestoresLCPPair` | `internal/component/iface/operation_test.go` | The undo of a removed dummy creates the dummy and sets up its pair on the VPP backend, and sets up none on the kernel backend (AC-9) | new |
| `TestApplyExistingDummyKeepsLCPPair` | `internal/component/iface/config_apply_test.go` | Two applies of one dummy on the VPP backend, with a fake that answers `ErrInterfaceExists` for the second pair as the real backend does: the second succeeds, a failure in a later step rolls back without removing the pair, and `Recreate` succeeds. In a first apply the rollback still removes the pair (AC-8) | new |
| `TestApplyLoopbackLCPPairOnVPP` | `internal/component/iface/config_apply_test.go` | The first creation of a dummy and its pair does not change (AC-8) | keep |
| `TestSetupLCPPairCreate`, `TestSetupLCPPairNetnsPassthrough`, `TestRemoveLCPPair`, `TestDeleteInterfaceRemovesLCPPair`, `TestSetupLCPPairCollision` and the bond test that sets up a pair | `internal/plugins/iface/vpp/apply_test.go`, `internal/plugins/iface/vpp/verify_test.go`, `internal/plugins/iface/vpp/bond_test.go` | Each gains a faked "no pair" answer to the new read. The add and delete requests they assert do not change (AC-8) | update |
| `TestVPPDoctorCodesRegistered` | `internal/plugins/iface/vpp/doctor_codes_test.go` | Covers the `runtime` phase as well | update |

### Boundary Tests (numeric inputs)
N/A: no numeric input changes. `TestValidateNetnsRefusesWhatVPPCannotCarry` covers the string limits of `validateNetns`.

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `doctor-vpp-lcp-netns-default` | `test/ui/doctor-vpp-lcp-netns-default.ci` | `ze doctor` on BGP and VPP with the leaf omitted prints its report without `doctor-vpp-lcp-netns` (AC-3). A positive assertion on the report keeps the rejection from passing on empty output | new |
| `doctor-vpp-lcp-netns` | `test/ui/doctor-vpp-lcp-netns.ci` | `ze doctor` on BGP and VPP with `netns dataplane` prints the warning (AC-4). The file's header comments, which explain why it omits the leaf, change with it | update |
| `TestVPPLCPDefaultNetnsDeployment` | `internal/plugins/iface/vpp/bond_deployment_integration_linux_test.go` | Real VPP v26.06 in a container, started from a `startup.conf` with `default netns dataplane` while Ze's setting is empty. The bond and dummy pairs Ze creates are in `dataplane`, `GetLCPPair` returns that name for each native name, and the runtime check gives one warning that names both (AC-6, AC-7). A second `SetupLCPPair` for the dummy leaves its pair readable (AC-8). After `vppctl` deletes the dummy's loopback and the event arrives, creating the dummy and its pair again gives a readable pair (AC-9). The compiled VPP stub answers no LCP message, so `./le test functional vpp` cannot cover this | new |

### Interop Tests
N/A (Scope: config): no wire-visible behavior changes.

## Subsystems changed
- `internal/component/iface` - the apply and recreate steps of a dummy interface, which accept an LCP pair that VPP already holds, the undo of a removed dummy, which sets up its pair, and the comment on `SetupLCPPair` and `RemoveLCPPair` in the `Backend` interface.
- `internal/component/vpp` - the default, description and `ze:help` of `vpp/lcp/netns` in the component's YANG module, the omitted-leaf seed in the settings parser, and the comment that states it.
- `internal/plugins/iface/vpp` - the omitted-leaf fallback of the `vpp-lcp-netns` doctor check and the `fix` of three of its findings, pair creation, interface deletion and the handling of a deletion report, which read the pair from VPP first, pair readback under an empty setting, the runtime check `vpp-lcp-netns-observed`, the description of the `doctor-vpp-lcp-netns` code, and the comments that say Ze always writes VPP's default namespace, which is false when an operator gives VPP one.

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
| Doctor code per problem class | Yes | The existing `doctor-vpp-lcp-netns` description changes, and three of its findings get a `fix` that clears them. The new check reports the same problem, TAPs outside Ze's namespace, under the same code |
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
| 6 | Has a user guide page? | Yes | `docs/guide/vpp.md`: "How the two halves fit together", the leaf table row, the source anchor that quotes the default, and the `(netns)` row of Implementation status. "Running against an externally supervised VPP" and the text on `vpp startup-cli-file` also say that a default namespace set there places the TAPs, and how `ze doctor` reports it |
| 7 | Wire format changed? | No | See Changed-Wire Census |
| 8 | Plugin SDK/protocol changed? | No | None |
| 9 | RFC behavior implemented, changed, or newly proven? | N-A | Not a protocol change |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/interop.md`: name `TestVPPLCPDefaultNetnsDeployment` beside `TestVPPBondLACPDeployment`, with the command that runs it |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | `docs/comparison.md`, `website/compare/bgp.md` and `website/compare/nos.md` name no LCP namespace |
| 12 | Internal architecture changed? | Yes | `docs/research/vpp-deployment-reference.md`: `### Network Namespace`, its readback paragraph included, and the diagram under `### Architecture`. The IPng tables stay. `docs/architecture/doctor-and-health-checks.md` changes as row 15 says |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/architecture/doctor-and-health-checks.md`, "The runtime phase: checks only the daemon runs": the "In-tree runtime check" table gains a row for `vpp-lcp-netns-observed` with its owner `internal/plugins/iface/vpp`, what it reads, what it reports and the code `doctor-vpp-lcp-netns`, with a source anchor to the check. "Every finding names the command that fixes it" gains the sentence that Documents departed from states |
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
An omitted `vpp.lcp.netns` now means that Ze names no namespace, instead of naming one called `dataplane`. When Ze starts VPP, the LCP TAPs of VPP interfaces and Ze's routing protocols then share a namespace with no setting, and `ze doctor` stops reporting a configuration that never named one. An explicit name, `dataplane` included, works and warns as before. Three of its warnings now carry the statement that clears them, `delete vpp lcp netns`, where their `fix` only printed an explanation.

VPP can still put TAPs in a namespace Ze did not name, for example because the operator's own `startup.conf` or a startup command file sets a default. Ze then accepts the namespace VPP reports, so PPPoE finds its control device, and `ze doctor` warns when Ze does not run in that namespace. The warning says what VPP reports, the likely causes and both remedies. It does not claim to know the cause, so its `fix` prints the remedies and clears nothing. It reads the running daemon and VPP, not the saved configuration, so a router that runs only PPPoE sees it too. When Ze cannot tell where a TAP is, the warning says that instead. This part is the design's own choice, not a ruling of Thomas's: an empty setting asks for no namespace, so no reported name contradicts it, and refusing the pair would break PPPoE over a VPP the operator set up.

The change also repairs a defect of today. On the VPP backend with LCP enabled, the second commit of an interface configuration that has a dummy interface fails: Ze adds the dummy's LCP pair again and VPP refuses it. Ze then forgets the live pair. After the change Ze reads the pair from VPP before it adds or deletes one, and keeps a pair that VPP holds.

The same read closes a second hole. VPP can give the index of a deleted interface to a new one, and Ze today trusts the index it holds. The pair with the recorded TAP name shows that the index still belongs to Ze's interface. Without it, Ze sets up no pair, deletes nothing, and tells the operator to stop Ze, restart VPP and start Ze. The cost is that a pair someone deleted by hand in VPP is refused in the same way until that restart. An interface that has no LCP pair has nothing to read, so that part of the defect stays, in a journal row this spec owns. Both repairs are the design's own choice.

This does not by itself give every VPP interface a TAP: Ze creates LCP pairs for dummy and bond interfaces today, and `plan/post-release/features/spec-vrf.md` adds Ethernet and VLAN. It also has one consequence that spec must settle: VPP's `linux-nl` plugin will follow the host's route changes and can copy some of those routes into VPP ahead of Ze's own (R-4). The agent recommendation is to land this change with or after that fix.

### Before and after
1. **BGP and a VPP that Ze starts, with `vpp { enabled true; lcp { enabled true } }`, no `netns`:**
   - **Before:** `startup.conf` holds `default netns dataplane`. The TAPs go to `/var/run/netns/dataplane`, where Ze cannot bind, or pair creation fails when it is absent. `ze doctor` reports `doctor-vpp-lcp-netns`.
   - **After:** `startup.conf` holds no `default netns` line. The TAPs are in VPP's own namespace, where Ze binds. `ze doctor` does not report `doctor-vpp-lcp-netns`.
2. **The same with an explicit `netns dataplane`:**
   - **Before:** `default netns dataplane`, and the `doctor-vpp-lcp-netns` warning, whose `fix` line is `ze show diagnostic doctor-vpp-lcp-netns`.
   - **After:** the same, with the `fix` line `delete vpp lcp netns`. Committing that statement restarts a VPP that Ze starts, and the TAPs Ze then creates are placed as in 1. A VPP that Ze does not start keeps its pairs in `dataplane` until it is restarted, and `ze doctor` then warns as in 4 for each pair Ze has a record of.
3. **`ze show diagnostic doctor-vpp-lcp-netns`:**
   - **Before:** says that netns-aware BGP binding is specced but not implemented.
   - **After:** says that the leaf defaults to empty, that a name puts the TAPs outside Ze's namespace unless Ze runs in it, and gives the same two remedies: leave the leaf empty, or run Ze in the named namespace. It adds the likely causes of a TAP in a named namespace when the leaf is empty, with what clears them, and what to do for each answer of `sudo vppctl show lcp`.
4. **`vpp { enabled true; external true }`, no `netns`, with or without BGP, over a VPP whose own `startup.conf` holds `default netns dataplane`:**
   - **Before:** Ze's default asks VPP for `dataplane` by name, so the TAPs go there whatever name the operator's file holds, and pair creation fails when that namespace is absent. In 5 it is the same. With an explicit empty `netns`, the TAPs go to the operator's namespace, readback refuses every pair, and PPPoE cannot start. A configuration with BGP that writes out `lcp { enabled true }` gets a `doctor-vpp-lcp-netns` warning about a name it never set; one with no `lcp` block, as here, gets none.
   - **After:** the TAPs go to the operator's namespace, whatever its name. Readback returns that name and PPPoE uses it. While the daemon runs, `ze doctor` gives one `doctor-vpp-lcp-netns` warning that says Ze's setting is empty, names the interfaces and the namespace VPP reports, says what that means for BGP and for PPPoE, and gives the likely causes and both remedies: take out the line that names the namespace, stop Ze, restart VPP and start Ze, or run Ze in that namespace. Its `fix` line is `ze show diagnostic doctor-vpp-lcp-netns`. When Ze already runs there, it gives none.
5. **`vpp { enabled true; startup-cli-file <path> }`, no `netns`, with `lcp default netns dataplane` in that file:**
   - **Before:** as in 4.
   - **After:** as in 4, with the same warning. Restarting Ze alone does not clear it, because Ze runs the file again.
6. **A second commit of an interface configuration that has a dummy interface, on the VPP backend with LCP enabled:**
   - **Before:** the commit fails at the dummy's LCP pair and is rolled back.
   - **After:** the commit succeeds, and the pair stays. If the dummy was deleted in VPP in between and Ze has handled the report, the commit creates it and its pair again.
7. **A commit that removes a dummy interface whose VPP index now belongs to another interface, because Ze missed the report of its deletion:**
   - **Before:** Ze asks VPP to delete the pair of that index. If the other interface has one, Ze deletes that pair and goes on to delete the interface. If it has none, the removal fails and Ze has lost its record, so the next removal deletes the other interface when it is a loopback or a sub-interface.
   - **After:** the removal fails, nothing is deleted, and the error says to stop Ze, restart VPP and start Ze.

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
| Work out which cause applies, and give a remedy and a command for that one only | Ze would have to read files it does not own and guess their paths. A name set on the running VPP, or held by the setting when the pair was made, is in none of them |
| Give a dummy its pair only when the apply created the dummy, as a bond gets its pair | A dummy that an operation created has no pair when the apply reaches it, so it would never get one |
| Let `SetupLCPPair` answer plain success for a pair VPP already holds | The apply could not tell that it created nothing, so the rollback of a later failure would remove a live pair |
| Add the pair when VPP holds none although Ze has a record | If VPP gave the index away, Ze would put the dummy's TAP on another interface |
| Mark each interface Ze creates in VPP, and check the mark at each use of an index | It would close the whole class, for interfaces with no pair too. It changes each create method and each use of an index in the backend, which this spec's goal does not need. The journal row this spec owns asks for it |

### Documents departed from
1. `docs/guide/vpp.md`, section `How the two halves fit together`, states: "LCP creates them in the namespace named by `vpp.lcp.netns`, which defaults to `dataplane`, following the IPng production convention that isolates the forwarding plane from the management plane." After this work it states that the leaf defaults to empty, so the TAPs are in VPP's own namespace, where Ze binds; that a name still puts them under `/var/run/netns/<name>` and is reported by `ze doctor`; and that routing is separated with `network { instance }`, not with namespaces.
2. `docs/research/vpp-deployment-reference.md`, section `Network Namespace`, states: "All LCP TAPs are created in the `dataplane` netns. This isolates the forwarding plane from the management plane." After this work it keeps `dataplane` as IPng's deployment and states Ze's default beside it: the TAPs are in VPP's own namespace, with Ze's protocols, unless VPP was given a default namespace elsewhere.
3. `docs/research/vpp-deployment-reference.md`, section `Architecture`, states: "VPP interface (TenGigabitEthernet3/0/0) <---> Linux TAP (in dataplane netns)". After this work the diagram shows the TAP in VPP's own namespace, which is Ze's default.
4. `docs/research/vpp-deployment-reference.md`, section `Network Namespace`, states that the pair readback must contain one details message and its "explicit final reply, with matching identity and the configured global namespace." After this work it states that a configured name must match, and that with an empty setting the readback returns the namespace VPP reports.
5. `docs/guide/vpp.md`, section `Every leaf, what it does, what it defaults to`, gives the `vpp.lcp.netns` row the default `dataplane` and states: "An EMPTY value is the exception: it clears VPP's global `default netns` and the TAPs stay in VPP's own namespace. `ze doctor` reports `doctor-vpp-lcp-netns` for every other value." After this work the row gives the default as empty, and says that an empty value leaves the TAPs in VPP's own namespace unless VPP was given a default namespace elsewhere, which `ze doctor` then reports.
6. `docs/guide/vpp.md`, section `Implementation status`, states: "So with the default `vpp.lcp.netns` of `dataplane`, BGP reaches an LCP TAP only if ze itself runs in that namespace (see "How the two halves fit together")." After this work the row says that BGP binds in the namespace Ze runs in, that the default leaves the TAPs there when Ze starts VPP, and that no netns-aware listener is planned, because routing is separated with `network { instance }`.
7. `docs/architecture/doctor-and-health-checks.md`, section `Every finding names the command that fixes it`, states: "A doctor diagnostic carries `fix`: the command or config statement the operator runs to clear the problem, alone and with no label". After this work it keeps that sentence and adds that, when no single command can clear a problem, `fix` is the command that prints its remedies, as the two findings of the runtime check `vpp-lcp-netns-observed` do. This is the design's own choice, not a ruling of Thomas's.

### Choices for Thomas
none

## Implementation Steps

1. **Phase 1: Wiring (failing tests first)** -- update the tests that pin the old default, and add the new tests of the TDD plan.
   - Tests: `TestParseSettings`, `TestEmptyNetnsSurvivesParseAndValidate`, `TestManagedStartupDefaultsAndExplicitHugepagesPreserveOutput`, `TestDoctorLCPNetnsDefaultSilent`, `TestLCPNetnsDefaultsAgree`, `test/ui/doctor-vpp-lcp-netns-default.ci` for the default; `TestGetLCPPairEmptySettingReturnsReportedNamespace`, `TestDoctorLCPNetnsObserved`, `TestDoctorLCPNetnsObservedNativeNames`, `TestDoctorLCPNetnsObservedCannotTell`, `TestVPPLCPDefaultNetnsDeployment` for a VPP with its own default namespace; `TestSetupLCPPairAsksVPP`, `TestDeleteInterfaceChecksPair`, `TestApplyAfterVPPDeletedDummyMakesNewPair`, `TestLateDeletionReportKeepsLiveName`, `TestApplyExistingDummyKeepsLCPPair`, `TestUndoRemoveDummyRestoresLCPPair` for the pair record; `TestDoctorLCPNetnsExplicitFix` for the `fix` of the explicit names
   - Verify: the first group fails while the default is still `"dataplane"`, the second while readback refuses the reported name and no runtime check exists, the third while Ze adds and deletes pairs without reading them first (`TestApplyAfterVPPDeletedDummyMakesNewPair` passes before too, and guards the change), and the last while three findings print an explanation as their `fix`. `test/ui/doctor-vpp-lcp-netns.ci`, with its explicit name, passes before and after.
2. **Phase 2: The default, the readback, the pair record and the runtime check** -- change the three defaults together, the comments that state them, the code description, and the `fix` of the three explicit-name findings. Let `GetLCPPair` accept the reported namespace under an empty setting, with its comment. Make `SetupLCPPair`, `RemoveLCPPair`, `DeleteInterface` and `handleEvent` do what "How Ze keeps the pair record" says, the apply and recreate steps of a dummy accept a kept pair, and the undo of a removed dummy set up its pair. Register `vpp-lcp-netns-observed`.
   - Tests: those of Phase 1, `TestVPPDoctorCodesRegistered`, and the tests the plan marks `keep`
   - Verify: the main thread runs `./le test unit pkg path ./internal/component/vpp/`, `./le test unit pkg path ./internal/plugins/iface/vpp/`, `./le test unit pkg path ./internal/component/iface/`, `./le test unit pkg path ./internal/component/config/`, `./le yang glue check`, `./le test functional ui`, and `./le go lint run` with the scope of each changed package. It runs `TestVPPLCPDefaultNetnsDeployment` as `docs/architecture/testing/interop.md` runs `TestVPPBondLACPDeployment`, against the image `./le build vpp deployment` builds.
3. **Phase 3: Documentation** -- update the pages of the documentation checklist and make the owed corrections.
   - Verify: the main thread runs `./le doc check all`.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | The YANG leaf, `ParseSettings` and `checkVPPLCPNetns` agree on `""` |
| Feature completeness | An omitted leaf is clean in both `startup.conf` and `ze doctor`; an explicit name still reaches both. Over a VPP with its own `default netns`, the pair reads back and the runtime check names the namespace |
| Correctness | No remaining comment, help text or page says that an omitted leaf means `"dataplane"`, or that netns-aware BGP binding is specced |
| Data flow | No edit in BGP or `internal/core/network` |
| Operator errors and doctor codes | The description and the existing messages satisfy `lcpNetnsRequiredAdvice` and `lcpNetnsBannedAdvice`, and every finding carries its fix. The new warnings cannot tell the operator to leave the leaf empty, because it is. Each says what "The runtime check `vpp-lcp-netns-observed`" lists for it, and claims no complete list of causes. Both satisfy only `lcpNetnsBannedAdvice`. Each remedy that restarts VPP stops Ze first, and no message advises to delete an interface and add it again |
| Runtime check | It reads no configuration tree, names no other component and does not ask who starts VPP. A pair or a namespace it cannot judge gives a warning that says so, never silence and never a claim |
| Pair record | Ze reads the pair before each pair add, and before it deletes an interface that has a record. VPP's "no pair" code alone counts as no pair. A second apply sends no pair add. No rollback removes a pair that an earlier apply made |
| Reported namespace | `SetupLCPPair` and `GetLCPPair` share the one comparison of row 5 of Behavior to change |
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
- VPP resolves the namespace on two levels: an empty per-pair namespace falls back to the global `default netns`. Both must be empty for a TAP to stay in VPP's own namespace. Ze controls the per-pair field alone. It writes the global default only into a `startup.conf` of its own, and an operator's startup command file can still replace it there.
- `linux-nl` follows the same global default, so whatever sets that default decides which namespace's routes the plugin follows as well as where the TAPs are (R-4).
- The case of an operator's `startup.conf` outlives `vpp.external`. `plan/post-release/features/spec-vpp-failure-lifecycle.md` (its D-1) removes that leaf and keeps files Ze did not write. Nothing here depends on the leaf.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `plan/journal/identifier-reused-after-its-owner-is-gone.md` | 2026-12-22 | iface vpp backend: `nameMap`, `handleEvent` (`monitor.go`) |

This spec settles that row for interfaces that have an LCP pair. The rest needs a mark on each interface Ze creates. Before this spec closes, the row moves to the spec that takes that work.

The pair that a second apply adds again (row 7 of Behavior to change) is of the class of `plan/journal/apply-re-adds-what-the-data-plane-already-holds.md`. Its row is added there with the fix, in Commit A.

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Default `vpp.lcp.netns` to `""` | Keep `"dataplane"` with a BGP-only leaf, or with a full-stack wrapper | Thomas's ruling of 2026-11-24. He dropped the wrapper on 2026-12-21, and the VRF umbrella builds on this default |
| With an empty setting, accept and return the namespace VPP reports, and warn from the running daemon. The design's own choice | Clear VPP's default through the API; keep `"dataplane"` for an external VPP; refuse the pair and only report it | An empty setting asks for no namespace, so no reported name contradicts it. PPPoE, the one production caller, opens the namespace by the reported name, and `prepareAccessConfiguration` still refuses mixed namespaces |
| The runtime check reads live facts only and does not ask which services run. The design's own choice | Gate it on `bgp` in the saved configuration; gate it on live BGP state | The saved configuration is not what the daemon runs. The TAP's place is the fact, and it affects every service that listens there. The cost is a warning on a router that runs only PPPoE, which the message answers |
| One message states what VPP reports and the likely causes, with a `fix` that prints the remedies. The design's own choice | Work out the cause and give a command that clears it | Ze's running settings do not say which cause applies, and the remedy can be an edit of a file the operator owns |
| A pair with the recorded TAP name is Ze's mark on an interface. Ze reads it before it adds a pair, deletes the interface or believes a deletion report. The design's own choice | Trust the index; add a pair whenever there is none; mark each interface in VPP | VPP deletes a pair with its interface, so the pair goes when the index is given away. The read exists already, and it costs one short exchange for each dummy at each apply |
| `SetupLCPPair` answers `ErrInterfaceExists` for a pair VPP holds. The design's own choice | Plain success | It is what `CreateDummy` already does one step earlier, and it tells the apply that its rollback has nothing to remove |
| Three explicit-name findings carry `delete vpp lcp netns`. The design's own choice | Keep the printing `fix` and declare a second departure from the doctor page | With the default empty, one statement clears them, and the change is one line for each finding |
| Two `.ci` files, one per value of the leaf | Both commands in one file | Each file delivers one configuration and has one verdict, so the silent case cannot be hidden by the warning case |

## Known Limitations
- Ze binds in one namespace. An operator who sets a non-empty `vpp.lcp.netns`, or gives VPP a default namespace elsewhere, must run Ze inside it.
- The pair records live in the interface backend. After Ze restarts, or reconnects to a VPP that kept running, the new backend holds no record of the pairs made before, and the runtime check does not see them. The next apply records again only the pair of a dummy whose Ze name is also its native VPP name. For any other dummy it creates a second loopback, as today, and the two can share one TAP (R-5). Taking over what a running VPP holds belongs to `plan/post-release/features/spec-vpp-failure-lifecycle.md`.
- The pair marks an interface only while VPP keeps it. A report handled between the creation of an interface and that of its pair still removes the name, and the index can change hands between the read and the message that follows it. A pair of the same TAP name that another program made on a reused index looks like Ze's. An address, an MTU or an admin state is still sent to the index Ze holds, with no check (Owned journal rows).
- When a bond is deleted in VPP and is then taken out of the configuration too, no step removes it, so Ze keeps its record, and the runtime check says that it cannot judge that pair until Ze restarts.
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
- [ ] AC-1..AC-10 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests of Implementation Steps pass, run in the main checkout by the main thread
- [ ] Feature code integrated (`internal/component/iface`, `internal/component/vpp`, `internal/plugins/iface/vpp`), not library-only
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
