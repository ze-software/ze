# Control-Plane Policing for BGP

A DDoS aimed at the router's own address, a TCP/179 connection flood, can
saturate the CPU, starve BGP keepalive processing, and stop the router from
sending the FlowSpec and RTBH signals that would clear it. The firewall component
had the parts (input-hook chains, the `Limit` action, a destination-port match,
the kernel firewall backend) and no construct that protects host-bound BGP traffic.

The `copp` plugin generates a managed nftables input chain.

## Decisions

### A system plugin, not a firewall extension

<!-- source: internal/plugins/copp/register.go -- plugin registration, lifecycle -->
<!-- source: internal/plugins/copp/register_table_builder.go -- buildCoppTablesFromTree -->

CoPP is domain policy over the firewall datapath. Removing the plugin directory
must remove all of CoPP, which is what plugin self-containment requires.

At start it calls `firewall.ApplyTables`, and for a commit `firewall.ReplaceTables`.
The shared firewall registry handles several owners coexisting on one table set. It also registers `buildCoppTablesFromTree` (which parses the
candidate tree and calls `translatePolicy`) as a config table builder with the
firewall component from `init()`. The firewall component's
`firewall-producer-tables` original-tree validator runs every registered
builder over the candidate tree under the candidate's firewall backend and runs
that backend's verifier over the result at commit, at `ze config validate`, and
in `LoadConfig` at start and reload, so an unsupported CoPP table under VPP is
refused with the verifier's message before any plugin starts. The rules that
keep those owners' tables visible, verified and reconciled are in
[firewall table ownership](../firewall/table-ownership-and-shutdown-flush.md).

copp declares `RunsInProcessOnly`, because it calls that registry directly. A
copp process of its own would fill a registry of its own and program the kernel
from it, under the operating system's default backend whatever
`firewall { backend ...; }` says. The daemon would neither reconcile `ze_copp`
nor flush it at a clean stop, and copp leaves that flush to the daemon. Config
validation therefore refuses `process separate;` for copp, and `ze plugin copp`
says why it stops.
<!-- test: internal/plugins/copp/register_process_test.go TestCoppRunsInProcessOnly -->

### A failed commit leaves the running protection in place

After a commit fails, the registry holds the policy of the running config. The
next reconcile of any firewall owner therefore applies that policy. This is also
true for a refused deletion of the section, and when the kernel refused the
table of another owner.

| The apply of a commit failed with | What copp does |
|-----------------------------------|----------------|
| A refusal, or `ErrKernelTimeout` alone | Nothing more. The kernel still holds the running policy |
| `ErrApplyUnconfirmed`: the answer was lost | Applies the running policy once. The error then says whether that policy is active or waits (because a filter restore is in progress or VPP is not connected). If the second apply fails too, the error carries `sdk.ErrRunningConfigLost` |
| `sdk.ErrRunningConfigLost` | Leaves the repair to the rollback, which applies the running policy |

A rollback that fails returns its cause, and the engine restarts the plugin.

At start there is no earlier policy in the config to go back to. A refusal fails
the start of the plugin. A kernel that does not answer does not. The policy stays
registered and the plugin runs. An error line under `doctor-copp-missing` says that
the protection is not confirmed active.

The next firewall reconcile applies the policy that stayed registered. If the kernel
refuses the policy then, Ze takes it out and raises `doctor-firewall-late-refusal`. copp has
no retry of its own.
<!-- source: internal/component/firewall/reconcile_pass.go -- applyOnce, reportLateRefusal -->
<!-- source: internal/plugins/copp/apply.go -- coppEngine.apply, startPolicy, replacePolicy -->
<!-- source: internal/plugins/copp/register.go -- applyStagedPolicy -->
<!-- test: internal/plugins/copp/refused_policy_test.go TestRefusedCommitKeepsTheRunningPolicy, TestCommitRefusedForAnotherOwnersTableKeepsTheRunningPolicy, TestRefusedFirstPolicyLeavesNothing, TestStartWithoutAnAnswerKeepsThePolicyRegistered, TestCommitWithALostAnswerPutsTheRunningPolicyBack, TestRollbackInstallsThePolicyACommitLost, TestRefusedRollbackRegistersThePolicyItGoesBackTo -->
<!-- test: internal/plugins/copp/queued_reason_test.go TestQueuedTextsNameTheReason -->

### The neighbors come from the bgp roots copp reads

<!-- source: internal/plugins/copp/register.go -- bgpConfigRoot, instanceBGPConfigRoot, ConfigReads -->
<!-- source: internal/plugins/copp/config.go -- parseCoppSections, parseCoppSectionsWithLookup, parseInstanceNeighborSources -->
<!-- source: internal/component/config/bgp_neighbor_sources.go -- BGPNeighborSources -->

RFC 7454 Section 4 asks for an ACL that discards traffic to port 179 "sourced
from an address not known or permitted to become a BGP neighbor". copp learns
those addresses from the configuration, never from the reactor. It lists both
`bgp` and `network/instance/*/bgp` under `ConfigReads`, not `ConfigRoots`: the
engine delivers the top-level `bgp` section and every configured named
instance's `bgp` section beside `control-plane-protection` at start and whole
on every reload that changes any of those roots, and a configuration that holds
only `bgp` or `network/instance/*/bgp` does not load copp, so CoPP stays opt-in.

Each `bgp` section (default and per-VRF) is read by `config.BGPNeighborSources`,
the one reader of a peer's `connection > remote` container, which the BGP
config resolve and the reactor's peer parse also call. Each static peer becomes
a host prefix of its remote address, and each dynamic group contributes its
`range` entries. A `bgp` section the BGP parse would refuse refuses the CoPP
policy too, because a set built from part of it would drop a configured
neighbor. The reader lives in the config component because copp (`ze_copp`)
does not depend on BGP (`ze_bgp`). Both config-time verification
(`buildCoppTablesFromTree`) and the doctor check (`expectedTable`) request the
same `network/instance/*/bgp` sections alongside `bgp`.

### The chain policy is always accept

<!-- source: internal/plugins/copp/translate.go -- chain policy, term order -->

A base input chain whose policy is `drop` discards every packet that reaches the
end of the chain. The CoPP terms name TCP to the protected ports and nothing
else. Such a policy would take SSH, ICMP and every other service with it. The
operator would lose the box on the first apply. The policy is therefore `accept`
under both settings of `over-limit-policy`.

The drop that the ACL needs is a term instead, and it names TCP to a protected
port only.

### The ACL: neighbors in, every other source out

<!-- source: internal/plugins/copp/translate.go -- translatePolicy, neighborChainTerms, instanceNeighborTerm, intervalElements -->
<!-- source: internal/plugins/copp/config.go -- parseRateLimit -->
<!-- test: internal/plugins/copp/vrf_copp_test.go TestCoppJudgesOneInstance -->

When only the default instance configures BGP (zero named instances with a
`bgp` block), `ze_copp` emits no VRF terms or per-instance sets, keeping the
table byte-identical to a non-VRF router. When any named network instance
configures a `bgp` block, the `input` base chain holds, in this order:

| Term | Matches | Action |
|------|---------|--------|
| `established` | connection state established or related | accept |
| `trusted-<prefix>` | TCP to a protected port from one `trusted-source` prefix (`/` and `:` written as `-`) | accept |
| `bgp-neighbor-<instance>-ipv4`, `bgp-neighbor-<instance>-ipv6` | TCP arriving on `iifname <vrf>` to a protected port from a source in that instance's family neighbor set (emitted in sorted instance order) | jump to `bgp-neighbor` |
| `unknown-source-drop-vrf` | TCP arriving on any VRF device (`iifkind "vrf"`) to a protected port, any source, any state | count, drop |
| `bgp-neighbor-ipv4`, `bgp-neighbor-ipv6` | TCP to a protected port from a source in the default instance's family neighbor set | jump to `bgp-neighbor` |
| `unknown-source-drop` | TCP to a protected port, any source, any state | count, drop |

The default neighbor sets are interval sets named `bgp-neighbor-ipv4` and
`bgp-neighbor-ipv6`, and each named instance with BGP neighbors gets its own
interval sets named `bgp-neighbor-<instance>-ipv4` and
`bgp-neighbor-<instance>-ipv6`, one per family that has a neighbor. A dynamic
group's range inside the range of another is folded into the wider one, because
the kernel refuses overlapping intervals. A family with no neighbor gets no set
and no term. `unknown-source-drop-vrf` stands ahead of the default-instance
neighbor terms so an unknown or cross-VRF source arriving on a VRF device is
dropped and counted before it can match a default-instance neighbor set or
spend the shared rate budget.

The single regular chain `bgp-neighbor` holds the limiter, when `rate` is set,
then an accept. One limiter serves both families and all network instances, so
`rate` is one budget for all neighbors, as the operator wrote it. Only a source
the input chain found in a neighbor set reaches it, so a flood from an unknown
source is dropped before it can spend the neighbors' budget (RFC 7454 Section
4: "In addition to strict filtering, rate-limiting MAY be configured for
accepted BGP traffic."). A `trusted-source` never meets the limiter.

`rate` is optional. Without it the table carries the ACL and no limiter.
`over-limit-policy` rides the limiter, as the nftables limiter and its inversion
flag. `drop`, the default, emits `limit rate over N` and then `drop`: that rule
matches only once the bucket is empty, so an over-limit connection is dropped
and an under-limit one falls through to the accept. `accept` emits
`limit rate N` and then `accept`: the over-limit connection falls through to
the same accept, so the limit reports load and stops nothing. Neither setting
changes the ACL.

The drop catches every connection state, because an unknown source cannot own
an established session: the `established` term has already accepted every live
one. A `drop` setting never closes a session that is already up.

### Term order is fixed by construction

The append sequence is established, trusted, neighbors, drop. It is not
configurable, because the wrong order is the dangerous failure mode and an
operator has no reason to want a different one.

### CoPP stays opt-in

RFC 7454 Section 4 notes that "Some routers automatically program such an ACL
upon BGP configuration." Ze does not: a configuration without
`control-plane-protection bgp` gets no ACL, so an upgrade never adds an
implicit deny to a deployment that did not ask for one.

### One dual-stack table

<!-- source: internal/plugins/copp/model.go -- coppPolicy -->

`FamilyInet` covers IPv4 and IPv6 in one input chain. Separate `ip` and `ip6`
tables would double the state for no behavioral difference.

### `ParseRateSpec` is exported from the firewall package

<!-- source: internal/component/firewall/config.go -- ParseRateSpec -->

CoPP and the firewall use the same YANG type, `zt:rate-spec`, and the same
parser, `firewall.ParseRateSpec`. The rate is optional for CoPP and required
inside a firewall `limit-rate` action.
<!-- source: internal/component/config/yang/coreyang/ze-types.yang -- typedef rate-spec -->
<!-- source: internal/plugins/copp/yang/ze-copp-conf.yang -- leaf rate -->
<!-- source: internal/component/firewall/yang/ze-firewall-conf.yang -- container limit-rate, leaf rate -->

## Consequences

<!-- source: internal/plugins/copp/doctor.go -- checkCoppInputChain, expectedTable, missingFromKernel -->

- Any future control-plane protection (OSPF, LDP, SSH) extends this plugin with
  another protocol block under `control-plane-protection { ... }`.
- The copp table uses priority 0, the standard filter priority. A drop in any
  base chain at a hook is final, so the `unknown-source-drop` term stands
  wherever the operator's own input chains sit.
- The `copp-input-chain` doctor check (code `doctor-copp-missing`) builds the
  table this configuration asks for with `translatePolicy`, reads the kernel's
  tables back through the firewall backend, and names each part the kernel does
  not hold: the whole table, a chain, a term by name, or a set. It names a
  restart of Ze as the fix (`restoreHint`, worded for this process by
  `privilege.RestartRemedy`: `sudo systemctl restart ze` only when ze runs under ze.service, otherwise `ze signal stop`, then a start the way ze was started), because a reload that changes neither root
  copp reads does not reach copp. When the kernel tables cannot be read, it
  says so rather than reporting the table present.
