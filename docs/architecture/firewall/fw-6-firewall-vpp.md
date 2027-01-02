# VPP Firewall Backend

A second firewall backend beside kernel, registered as
`firewall.RegisterBackend("vpp", ...)`, translating ze `Match` and `Action` types
to VPP ACL rules.

## What VPP programs, everything else rejected at commit

<!-- source: internal/plugins/firewall/vpp/verify.go -- Verify, verifyTerm, verifyAction -->
<!-- source: internal/plugins/firewall/vpp/nat_plan.go -- planNAT -->
<!-- source: internal/plugins/firewall/vpp/tree_check.go -- verifyVPPNATTree -->
<!-- source: internal/plugins/firewall/vpp/interface_roles.go -- interfaceRoleUsages -->
<!-- source: internal/component/firewall/backend.go -- Verifier, RegisterVerifier, RunVerifier -->

A filter chain lowers to VPP's ACL plugin, which covers source and destination
prefix, port range, protocol, ICMP type and code, TCP flags, and the permit and
deny verdicts. [Exact ACL rules](#exact-acl-rules) says which terms, tables and
chains that covers.

Two things beyond the ACL plugin are accepted:

- **NAT, in a chain of type `nat`, through VPP's NAT44-ED plugin.** At most one
  source NAT action (`snat` or `masquerade`) per routing instance (`default`
  VRF `0` or a named `network-instance` table ID `1000..1999`) names one
  outside interface in `output-interface` (and optional matching
  `output-network-instance`). It sits in `family ip` on `hook postrouting`
  with `policy accept`. Any number of non-duplicate `dnat` terms per instance
  sit in `family ip` on `hook prerouting` with `policy accept`. Each `dnat` term
  names that instance's outside interface in `input-interface` (with optional
  matching `input-network-instance`), one `/32` `destination-address`,
  `protocol tcp` or `udp`, one `destination-port`, and one IPv4 target.
  `planNAT` validates all tables for `Verify` and `Apply`. `verifyVPPNATTree`
  limits each instance's `masquerade` outside interface to one IPv4 address,
  and `interfaceRoleUsages` registers it as `RoleFeature`. Every other NAT
  form, cross-instance NAT mismatch, and conflicting filter chain beside NAT
  is refused at commit with its fix
  ([NAT44-ED translation and ownership](#nat44-ed-translation-and-ownership)).
- **`limit-rate`, in a filter chain, through a VPP policer.** A classify table
  sends the packets of the term to the policer ([Rate limits](#rate-limits)).

`mark-set` is refused: VPP has no packet mark that a later rule could read. The
verifier and the apply ask the same function, `planTerm`, so a term that one of
them refuses never passes the other.

A filter term with neither `accept` nor `drop` is refused too, because an ACL rule
must do one of them.

<!-- source: internal/plugins/firewall/vpp/nat_read_linux.go -- readNATState -->
<!-- source: internal/plugins/firewall/vpp/nat_linux.go -- writeNAT, removeDepartedNAT -->
<!-- source: internal/plugins/firewall/vpp/classify.go -- planTerm, soleLimit -->
<!-- test: internal/plugins/firewall/vpp/verify_test.go TestVerifyRejectsSetMarkInFilterChain -->
<!-- test: internal/plugins/firewall/vpp/limit_linux_test.go TestApplyRefusesMarkSet -->
<!-- test: internal/plugins/firewall/vpp/limit_neighbors_test.go TestVerifyRefusesATermWithoutAVerdict -->

Everything else rejects at commit with a message naming the unsupported
expression: mark, connection-mark and DSCP matching, the other packet
modifications (`set-dscp`, connection-mark set, TCP MSS), reject, redirect,
notrack, counters, log, named sets, flowtables, and chain traversal (non-base
chains, jump, goto, return). This is exact-or-reject
(`ai/rules/protocol.md`). A conntrack helper (`system conntrack module`, which
lowers to `ct helper` objects and `ct helper set` assignments in the
`ze_conntrack_helpers` tables) is refused too: VPP has no conntrack helper or
ALG, so the helper would never see a connection. `flow-offload` carries no
`ze:backend` annotation of its own, yet stays refused on VPP because the action
must name a flowtable its table declares and the `flowtable` list carries
`ze:backend "kernel"`, which the commit-time walk refuses before the verifier
runs.

The `destination-local` match (`MatchDestinationLocal`, a destination address
this router holds) is refused as well: a VPP ACL rule matches a fixed prefix
and has no lookup of the router's own addresses. The refusal names the kernel
backend, or `destination-address` with the router's addresses written out.
The match on the kind of the input device (`MatchInputInterfaceKind`) is refused
in filter and NAT chains, because VPP has no Linux device kinds.

`connection-state` is refused for every state. It carries no `ze:backend`
annotation, so the verifier decides (`verifyConnState`). A VPP ACL rule compares
header fields and has no test of the state. Its permit+reflect action is not one:
the rule permits every packet its other fields match, new connections included,
and opens a session for the replies, so VPP rules emit only stateless
`ACL_ACTION_API_PERMIT` and `ACL_ACTION_API_DENY`. All `system conntrack`
settings (`table-size`, timeouts, helpers) carry `ze:backend "kernel"` in
`ze-system-conf.yang`, and `SetCtZone` (`ct zone`) actions are refused by
`verifyAction`.

Filter terms may match `input-network-instance` on arriving hooks (`ingress`,
`prerouting`, `input`, `forward`) and `output-network-instance` on leaving hooks
(`output`, `postrouting`, `egress`). Wrong-direction matches (such as
`output-network-instance` on `forward`) and `network-instance` matches beside
`limit-rate` are refused at verify.

The matches that only Ze's own tables use are refused one by one, each with its
reason: a TTL or hop limit floor, the packet quoted in an ICMP error, the
operation and the sender address of ARP, and the target address of neighbor
discovery. `applyMatch` returns an error for a match it has no case for, so a new
match type never becomes a rule that leaves it out.
<!-- source: internal/plugins/firewall/vpp/verify.go -- verifyMatch, refuseMatch, verifyConnState, verifyAction, verifyNetworkInstanceTerm -->
<!-- source: internal/plugins/firewall/vpp/translate.go -- applyMatch -->
<!-- test: internal/plugins/firewall/vpp/exact_rules_test.go TestVerifyRefusesConnectionState, TestVerifyNamesTheMatchVPPHasNoFieldFor, TestTranslateRefusesAnUnknownMatch -->
<!-- test: internal/plugins/firewall/vpp/network_instance_test.go TestVPPNetworkInstanceACLAndRefusals -->

## Exact ACL rules

VPP accepts rules that match other packets than the term they come from. The
verifier refuses each such term, and `translateTerm` returns an error for it too.

| Refused | What VPP would do |
|---------|-------------------|
| A port match with no protocol | It compares ports only for a rule with a protocol, so the rule takes every port |
| A port match beside a protocol other than `tcp` or `udp`, SCTP included | It reads the ports of TCP and UDP only, and compares zeros for any other protocol |
| Matches of two protocols, such as `protocol udp` with `tcp-flags` | A rule holds one protocol, so the last match would win |
| Matches of two address families in one term, or of a family its table never sees | A rule holds one family, and refuses two prefixes of different families |
| A table of family `arp`, `bridge` or `netdev` | It would apply the rules to IPv4 and IPv6 packets |

<!-- source: internal/plugins/firewall/vpp/families.go -- refuseMatchesTogether, refusePorts, refuseTermOutsideTable, tableFamilies -->
<!-- test: internal/plugins/firewall/vpp/exact_rules_test.go TestVerifyPortNeedsAProtocolVPPReadsPortsOf, TestVerifyRefusesTwoProtocolsInOneTerm, TestVerifyTableFamilies, TestVerifyRefusesAddressFamiliesThatNoPacketHas -->

### Later fragments

Only the first fragment of an IPv4 packet holds ports. VPP takes a later fragment for
a rule on its protocol and addresses alone, whatever port, ICMP type or TCP flags the
rule names (`l4_match_nonfirst_fragment`, which `acl_init` sets, in
`single_acl_match_5tuple`). So `accept` for TCP port 22 accepts every later TCP
fragment, and `drop` for that port drops every one. The first rule that takes the
fragment decides it, as for any packet. This is true of every rule with a port, with
or without a limit, and Ze does not refuse such a rule.

### Address families

A VPP rule matches one address family, and a rule with no address is an IPv4 rule.
So a term becomes one rule for each family it can match in its table:

| Table | A term with no address, and the chain policy | The other family |
|-------|----------------------------------------------|------------------|
| `inet` | An IPv4 rule and an IPv6 rule | None |
| `ip` | An IPv4 rule | A last rule permits every IPv6 packet |
| `ip6` | An IPv6 rule | A last rule permits every IPv4 packet |

The last rule is needed because VPP drops a packet that no rule of a bound ACL
matches. The kernel never shows an IPv6 packet to an `ip` table, so that table
does not drop it.

An address limits a term to its family, `0.0.0.0/0` included. `icmp-type` limits it
to IPv4 and `icmpv6-type` to IPv6. `protocol icmp` and `protocol icmpv6` limit
nothing, because the kernel backend compares the protocol number alone.
<!-- source: internal/plugins/firewall/vpp/translate.go -- tableACLRules -->
<!-- source: internal/plugins/firewall/vpp/families.go -- aclRule, inFamilies, termFamilies -->
<!-- test: internal/plugins/firewall/vpp/exact_rules_test.go TestTableACLRulesByFamily -->
<!-- test: internal/plugins/firewall/vpp/exact_rules_linux_test.go TestApplySendsRulesOfBothFamilies -->

### One filter chain in each direction

VPP filters a packet where it arrives (hooks `input`, `forward`, `prerouting` and
`ingress`) or where it leaves (`output` and `postrouting`). It reads the ACLs of
all the chains bound to an interface in one pass, and the policy at the end of
the first chain matches every packet, so a later chain on the same interface
would never decide one. The verifier therefore evaluates collisions per network
instance (`default` and each configured `network instance`) and accepts one filter
chain in each direction per instance, counted over the tables of every owner.
Disjoint per-instance chains (such as one filter chain matching
`input-network-instance red` and another matching `input-network-instance blue`)
are accepted, while differing chains covering the same instance — or an unscoped
global chain colliding with an instance-scoped chain — are refused. Chains with
the same effective terms and the same policy, in tables of the same family,
count as one. FlowSpec writes such a pair, on `forward` and on `input`.

The refusal names every chain and, when instance-scoped chains collide, the
colliding network instance. For a table that a plugin writes, it also names the
plugin, what decides the rules, and the command that shows them. A commit checks
the tables of the operator and those of each producer apart, so a clash between
the two is refused when the tables are applied.
<!-- source: internal/plugins/firewall/vpp/verify.go -- refuseHiddenChains -->
<!-- source: internal/plugins/firewall/vpp/instance_acl.go -- desiredInstanceScopes, expandChainACLTargets -->
<!-- source: internal/component/firewall/producer_verify.go -- verifyProducerTables -->
<!-- test: internal/plugins/firewall/vpp/exact_rules_test.go TestVerifyRefusesAHiddenChain, TestVerifyNamesTheWriterOfAHiddenChain -->
<!-- test: internal/plugins/firewall/vpp/network_instance_test.go TestVPPNetworkInstanceACLAndRefusals -->

## The verifier

The firewall component gained the per-backend verifier for this, matching the
traffic component: `firewall.RegisterVerifier` and `RunVerifier` wired into
`parseAndVerifyFirewallSections`. The YANG `ze:backend` gate handles the
leaf-level annotation, and the verifier handles per-expression rejection.

## Startup ordering

The firewall declares `vpp` as an optional dependency, with a config need on
`firewall backend vpp`. Like the `StartAfter` edge it replaced, the edge orders
the firewall after VPP whenever both components are selected, so VPP completes
its startup tier before firewall configuration applies ACLs.
The VPP manager starts from `OnStarted`; putting both components in one tier
would make firewall configuration wait for a connection whose manager cannot
start until that configuration returns.

This ordering does not load VPP for a kernel-only configuration: the need holds
only when the backend leaf is `vpp`, and then dependency resolution pulls the
VPP component even with no `vpp {}` block. A build without `ze_vpp` refuses
`firewall backend vpp` at validate, commit and boot, naming the tag. A VPP that
is not connected does not refuse the apply and does not wait under
`reconcileMu`: `Apply` returns `firewall.ErrBackendNotReady` immediately, Ze
queues the tables in the registry without changing `LastApplied`, reports
`doctor-firewall-pending`, and applies them when VPP connects. Any link that has
no rules yet stays admin down until that apply succeeds. Verify still refuses
unsupported tables while VPP is not connected, and a firewall that VPP refuses
at boot still fails the start.
<!-- source: internal/component/firewall/register.go -- init -->
<!-- source: internal/component/vpp/register.go -- runVPPEngine -->
<!-- source: internal/plugins/firewall/vpp/backend_linux.go -- backend.Apply -->
<!-- test: internal/plugins/firewall/vpp/link_hold_linux_test.go TestApplyWithoutVPPAnswersAtOnce -->
<!-- test: internal/component/firewall/not_ready_test.go TestNotReadyBackendQueuesTheTables -->

## The VPP plugins the firewall loads

Ze writes `plugin default { disable }` in the startup.conf of a VPP it starts,
so this backend registers what it needs with the VPP component:

| Startup feature | Plugin | Loaded when | Doctor code |
|-----------------|--------|-------------|-------------|
| `firewall-acl` | `acl_plugin.so` | `firewall backend vpp` is active | `doctor-vpp-acl-plugin` |
| `firewall-nat` | `nat_plugin.so` | an active chain of type `nat` is under it as well | `doctor-vpp-nat-plugin` |
| `firewall-limit` | `policer_plugin.so` | an active term with `limit-rate` is under it as well | `doctor-vpp-firewall-policer-plugin` |

The backend choice alone loads the ACL plugin. Every apply lists VPP's ACLs
first, a NAT-only one included, and other components add tables that the
`firewall` block does not show. No plugin here needs a startup.conf section.
<!-- source: internal/plugins/firewall/vpp/register_startup.go -- init, aclPluginRequired, natPluginRequired -->
<!-- test: internal/plugins/firewall/vpp/startup_test.go TestFirewallConfigEnablesACLPlugin, TestNATConfigEnablesNATPlugin -->

VPP loads plugins only when it starts, so the commit that first needs one
restarts a VPP that Ze started, and forwarding stops until it is ready
([VPP guide](../../guide/vpp.md#plugins-loaded-for-the-firewall-and-tunnels)).

**Ze does not run VPP without these plugins.** The apply programs its rules whole or not
at all, so without any one of the three no term that drops or translates works. That holds
for the policer too, although it only limits a rate. Each of the three features therefore
sets `NeededBy`. When a `ze` comes back to a VPP that was started before the configuration
needed one of them, it ends that VPP and starts one that has the plugin. It programs
nothing in the old one. Until then the old VPP forwards as it did while no `ze` ran, and
the links of the new one [wait for their ACLs](#links-wait-for-their-acls). A commit that
makes the firewall need a plugin that the running VPP lacks replaces VPP in the same way
([starting VPP](../vpp-direct-start.md#an-adopted-vpp-that-lacks-a-plugin)).
<!-- source: internal/plugins/firewall/vpp/register_startup.go -- firewallNeeds, init -->
<!-- source: internal/component/vpp/runningvpp.go -- replaceForPlugins -->
<!-- test: internal/plugins/firewall/vpp/startup_test.go TestFirewallNeedsItsPlugins -->
<!-- test: internal/component/vpp/absentplugins_test.go TestAdoptedVPPWithoutTheFirewallPluginIsReplaced -->

A commit that removes the firewall restarts VPP without the ACL plugin. The
flush that follows then finds no ACL messages, which means no ACL is left to
remove, and it succeeds. With any table to program, the same answer fails the
apply.
<!-- source: internal/plugins/firewall/vpp/backend_linux.go -- flushesAbsentACLPlugin -->

The `limit` action uses VPP's policer, which v26.06 moved from its core into
`policer_plugin.so`. Only the operator's own terms select that plugin. A term
with a limit the verifier refuses selects it as well, which has no effect: such a
config is never committed. Tables that other components build do not count: this
backend refuses the form of each of their limits, so none reaches VPP. Traffic
control and PPPoE select the same plugin, and startup.conf names it once.
<!-- source: internal/plugins/firewall/vpp/register_startup.go -- policerPluginRequired -->
<!-- test: internal/plugins/firewall/vpp/startup_test.go TestLimitConfigEnablesPolicerPlugin, TestInactiveLimitNeedsNoPolicerPlugin -->

## Read-merge-write ACL bindings

<!-- source: internal/plugins/firewall/vpp/backend_linux.go -- ACL binding merge, orphan cleanup -->

The configuration parser prefixes table names with `ze_` before handing them
to a backend. For unscoped chains, VPP builds its ACL tag as `ze/<table>/<chain>`:
configuration table `wan`, chain `input`, produces `ze/ze_wan/input`. Chains with
terms matching `input-network-instance` or `output-network-instance` expand via
`expandChainACLTargets` into per-instance ACLs tagged `ze/<table>/<chain>/<instance>`,
stripping the `network-instance` match from each term. When a per-instance tag
exceeds VPP's 63-byte `aclTagMaxLen` ceiling, `aclInstanceTag` compacts the
prefix deterministically with a 16-hex-character SHA-256 digest of `(table,
chain, instance)` so the tag stays within 63 bytes, keeps the `ze/` prefix, and
remains unique across reloads and restarts. When every term in a chain names a
network instance, only those instances receive ACLs; when unscoped terms appear
beside instance-scoped terms, `default` and every configured instance in
`Table.Topology` receive an expanded ACL preserving chain term order. Native
readback checks use that normalized identity for installation, restart and
orphan removal.
<!-- source: internal/component/firewall/config.go -- parseTableWithDatasets -->
<!-- source: internal/plugins/firewall/vpp/verify.go -- aclTag, aclTagMaxLen -->
<!-- source: internal/plugins/firewall/vpp/instance_acl.go -- expandChainACLTargets, aclInstanceTag -->
<!-- source: internal/le/test/deployment/vppevidencescenarios.go -- VPPFirewallACLTag -->

`ACLInterfaceSetACLList` REPLACES the entire ACL vector on an interface. The
backend therefore reads the existing bindings with `ACLInterfaceListDump`, strips
the ze-owned indexes, merges in the new ze ACLs whose instance scope matches that
interface (`interfaceInstanceMap` takes the
[device of each member](README.md#the-device-of-an-interface) and finds its VPP
`SwIfIndex` by the native name first and the `ze:<name>` tag second, defaulting unassigned interfaces to
`default`), and writes back. That preserves an ACL some other system bound to
the same interface and keeps each VRF's ACLs isolated to its own member
interfaces while live reloads add, update, unbind, or delete per-instance ACLs
without disturbing `default` rules.

Input and output ACLs go in ONE vector with `nInput` marking the boundary.
Separate per-direction calls overwrite each other. The first implementation made
that mistake and review caught it.

VPP counts the vector in one octet, input and output together, so an interface
holds at most 255 ACLs. An apply that needs more fails with the interface, both
counts and the limit. `readACLBindings` counts only the Ze ACLs that target each
interface's network instance alongside its foreign ACLs before writing the first
binding, so no binding changes on refusal and one interface's foreign ACL count
never blocks another instance.
<!-- source: internal/plugins/firewall/vpp/backend_linux.go -- readACLBindings, interfaceInstanceMap, refuseTooManyACLs -->
<!-- source: internal/plugins/firewall/vpp/reconcile_linux.go -- planACLs, bindACLs, restoreInterfaceACLListLocked -->
<!-- test: internal/plugins/firewall/vpp/exact_rules_linux_test.go TestApplyRefusesMoreACLsThanVPPCounts -->
<!-- test: internal/plugins/firewall/vpp/network_instance_linux_test.go TestVPPNetworkInstanceSelectiveBindingAndReload -->

## Links wait for their ACLs

Because VPP binds ACLs to existing interfaces, the interface component applies
before the firewall. Without coordination, interfaces go admin up before VPP
holds any ACL. To close that window, the `firewall-acl` startup feature declares
`StartupLinkHold` (`register_startup.go`), which turns on the process-scoped
`vpp.LinkHold` whenever `firewall backend vpp` is active.

The VPP firewall backend implements the optional `firewall.LinkHoldBackend`
interface (`link_hold_linux.go`):

- **Ticketed marking (`PrepareLinkHoldApply`, `CompleteLinkHoldApply`):**
  Before `Backend.Apply` lists interfaces, `PrepareLinkHoldApply` takes a
  `LinkTicket` from `LinkHold`. `reconcileWithOps` clears `lastBoundIndexes`
  at entry and records the sorted `SwIfIndex`es it bound only after every step
  (limits, ACLs, interface bindings, NAT, and removed replacements) succeeds, so
  a failed pass marks nothing. When `mayMark` is true, `CompleteLinkHoldApply`
  calls `LinkHold.MarkFiltered` (skipping any index created or deleted since the
  ticket and skipping open-commit links unless `isConfigApply` is true), calls
  `LinkHold.ReleaseWaiting(conn, true)`, and sweeps orphaned waiting-tunnel deny
  ACLs for interfaces no longer waiting.
- **Release failure classification:** If any waiting link fails to raise with
  `vpp.RaiseNoAnswer`, `CompleteLinkHoldApply` returns an error wrapping
  `firewall.ErrKernelTimeout` so retry logic knows a raise went unanswered
  without triggering terminal `interface/down`. If failures are only
  `vpp.RaiseRefused`, `ReleaseWaiting` has already published terminal
  `interface/down` once; the backend logs and records the refused failures
  (cleared on the next clean release) and returns `nil` so the pass still
  answers `ReconcileApplied` because VPP holds the rules.
- **Flush and refusal outcomes (`OnLinkHoldFlush`, `OnLinkHoldApplyOutcome`):**
  `FlushAllTables` invokes `OnLinkHoldFlush` to drop all filtered marks while
  leaving already-up links untouched. `OnLinkHoldApplyOutcome` notifies
  `LinkHold.NotifyRulesRefused` only on real rule refusals (never on
  `ErrKernelTimeout`, `ErrApplyUnconfirmed`, `core.ErrReplyTimeout`,
  not-connected states, broken sockets, or another owner's pre-config verifier
  refusal).

### Waiting-tunnel deny ACL and shared `aclMu`

Tunnels can pass packets while admin down. When a tunnel waits in `LinkHold`,
`bindWaitingTunnelDenyACL` (`deny_acl_linux.go`) creates or reuses a deny-all
ACL (IPv4 `0.0.0.0/0` deny and IPv6 `::/0` deny) tagged `ze-hold/deny` (distinct
from the `ze/` table-ACL prefix so `discoverACLs` never treats it as an orphan
table ACL) and prepends it at index 0 of the tunnel's input ACL vector.

Because VPP's `ACLInterfaceSetACLList` replaces the entire ACL vector of an
interface in one call, one package-level mutex (`aclMu`) serializes every
interface ACL list read-merge-write: `bindACLs` and its undo closure
(`restoreInterfaceACLListLocked`), `bindWaitingTunnelDenyACL`,
`removeWaitingTunnelDenyACL`, and `sweepWaitingTunnelDenyACLs`. `aclMu` is a
leaf lock for VPP ACL list I/O and is never held across `LinkHold` or
`iface/vpp` calls. During every pass (including flushes and non-marking passes),
`bindACLs` preserves any `ze-hold/deny` ACL at index 0 of the input vector ahead
of foreign and `ze/` ACLs.

`removeWaitingTunnelDenyACL` and `sweepWaitingTunnelDenyACLs` operate directly
on the VPP `*vpp.Connector` without needing a running firewall plugin. When a
waiting tunnel is released, `removeWaitingTunnelDenyACL` strips `ze-hold/deny`
while preserving foreign and `ze/` ACLs and deletes the deny ACL object once no
interface still binds it. When the firewall leaves VPP (`HoldsLinks` turns off),
`sweepWaitingTunnelDenyACLs` removes every leftover `ze-hold/deny` ACL.
<!-- source: internal/plugins/firewall/vpp/link_hold_linux.go -- PrepareLinkHoldApply, CompleteLinkHoldApply, OnLinkHoldFlush, OnLinkHoldApplyOutcome -->
<!-- source: internal/plugins/firewall/vpp/deny_acl_linux.go -- denyACLTag, aclMu, bindWaitingTunnelDenyACL, removeWaitingTunnelDenyACL, sweepWaitingTunnelDenyACLs -->
<!-- source: internal/component/vpp/link_hold.go -- LinkHold, ActiveLinkHold, MarkFiltered, FlushMarks -->
<!-- source: internal/component/vpp/link_hold_release.go -- LinkHold.ReleaseWaiting, LinkHold.NotifyRulesRefused -->
<!-- source: internal/component/firewall/backend.go -- LinkHoldBackend -->
<!-- test: internal/plugins/firewall/vpp/link_hold_linux_test.go TestApplyMarksOnlyWhatItBound, TestDenyACLAndAPassShareOneLock, TestDenyACLGoesWithTheFirewall, TestWaitingTunnelKeepsTheDenyACL, TestUnansweredRaiseIsAMissingAnswer -->

## The order of an apply

An ACL that accepts the packets of a term with `limit-rate` is never live without
the limit. An apply therefore goes in this order:

1. Plan every limit, every ACL, and NAT (`planLimits`, `planACLs`, `planNAT`),
   and read what VPP holds: the interfaces, the ACLs and their rules, the ACL
   list of each interface, the limits, and live NAT44 state (`readNATState`).
   Incompatible NAT44 modes, multi-address `masquerade` interfaces, and foreign
   NAT44 state are refused here before any write. Nothing is written, except
   that the first apply of a Ze deletes the `ze-fw/` policers no table uses.
2. With a limit in the config, read which interfaces VPP bridges, cross-connects or
   translates. Add the new limits in front of the previous ones, and claim the policer
   slots.
3. Write the ACLs, then bind them to the interfaces.
4. Program NAT (`writeNAT`, steps 1 to 6 of the NAT write phase), registering
   an undo closure for every mutation.
5. Delete the ACLs that are no longer bound, the previous limits, and departed
   NAT objects (`removeDepartedNAT`, step 7 of the NAT write phase).

A failure in steps 2 to 4 is taken back from the last write to the first. So the
NAT writes undo first, and the previous ACLs are back before the new limits go.
An undo that fails stops there and joins the undo error onto the apply error.
<!-- source: internal/plugins/firewall/vpp/backend_linux.go -- reconcileWithOps -->
<!-- source: internal/plugins/firewall/vpp/reconcile_linux.go -- planACLs, programACLs, undoApply, removeReplaced -->
<!-- source: internal/plugins/firewall/vpp/nat_read_linux.go -- readNATState -->
<!-- source: internal/plugins/firewall/vpp/nat_linux.go -- writeNAT, removeDepartedNAT -->
<!-- test: internal/plugins/firewall/vpp/limit_order_linux_test.go TestNoAcceptWithoutItsLimit -->
<!-- test: internal/plugins/firewall/vpp/limit_linux_test.go TestLimitFailedApplyKeepsThePrevious, TestLimitAfterAFailedRollback -->

The error says which config VPP holds
([transaction protocol](../config/transaction-protocol.md)):

| Failure | VPP holds | The error wraps `sdk.ErrRunningConfigLost` |
|---------|-----------|--------------------------------------------|
| In step 1 | The previous config | No |
| In step 2, 3, or 4, and the undo succeeds | The previous config (for a `snat`/`masquerade` swap on the interface address, addresses and bindings are restored, not ended sessions) | No |
| In step 2, 3, or 4, and the undo fails | Parts of both | Yes |
| In step 5 | The new rules, and some of the previous objects | Yes |

One window is left. The slot claim adds a table, deletes it and adds it again. When
a new Ze takes over an interface that already has limits, that interface has no
limit between the second and the third call. An apply in the same Ze process makes
no slot call for an interface that is already bound.

## Startup adoption and orphan cleanup

Every reconciliation discovers the live ACL tags and their actual VPP indexes.
For each desired owned tag, the backend adopts the lowest existing index and
updates that ACL in place. A same-configuration daemon restart therefore preserves
the ACL identity instead of creating another ACL with the same tag.

The complete discovered owned-index set includes stale tags and legacy duplicate
indexes. The backend reads every live interface's ACL vector, removes those
owned indexes, and merges the desired input and output ACLs in one write.
Foreign ACL order and the input/output boundary are preserved. Only after all
interface writes succeed does it delete detached stale and duplicate ACLs.
This also runs for an empty desired configuration after a daemon restart.

Discovery, binding and deletion failures fail the apply rather than reporting
successful cleanup, except for the flush of a VPP that has no ACL plugin
(above). A failed or timed-out write does not prove that VPP left the interface
unchanged, so its undo runs as well. A created ACL is deleted only after the
previous lists are back on every interface. When that fails, the ACL stays owned.
The next reconciliation rediscovers live state rather than trusting a
successful-apply cache. Desired ACLs are never deleted and recreated merely to
recover their identity.

Native readback requires exactly one occurrence of the owned tag after install
and after the restarted daemon reports its configuration applied. Cleanup still
requires the tag to be absent.

## After a VPP restart

A VPP that restarts while Ze runs holds no ACL. Because the new VPP process
drops every link-hold mark (`LinkHold.OnConnected`), interfaces recreated on it
stay admin down (and tunnels carry the `ze-hold/deny` ACL) until the firewall
reapplies. One long-lived worker (`restoredFollower` in `restored_linux.go`)
serializes firewall reapplies (`firewall.ReapplyBackend("vpp")`) across three
triggers:

1. **Restored interfaces (`iface.FollowDataplaneRestored`):** runs after a VPP
   reconnect (`vpp/reconnected`) or form-1 adoption (`vpp/adopted`) once the
   interface component has put interfaces back, so ACLs bind to the interfaces
   VPP holds at that moment. Because each reconciliation reads the live ACLs and
   `forgetRestartedProcess` drops stale rate-limit state on a new process while
   preserving rate-limit tracking on an adopted process, no index of the old
   process is used in a new one.
2. **PPPoE / non-commit link wakes (`LinkHold.SubscribeWake`):** runs when a
   runtime link outside any configuration commit (such as a PPPoE subscriber
   session) begins waiting. Concurrent wakes coalesce on one buffered channel so
   many subscribers connecting together share one apply.
3. **30-second missing-answer retry (`reapplyRetryInterval`):** armed whenever
   any pass (from `ReapplyBackend`, an operator commit, or another owner such as
   FlowSpec) or link raise (`CompleteLinkHoldApply`) ends with
   `firewall.IsMissingAnswer(err)` true while non-open-commit links wait and VPP
   remains connected. `firewall.IsMissingAnswer` checks `ErrKernelTimeout` and
   `ErrApplyUnconfirmed` even when wrapped in `sdk.ErrRunningConfigLost` (NAT
   write failure, `removeReplaced` failure, or failed undo), separately from
   `refusedTables` so queued-table fallback still runs while retries and
   `doctor-firewall-reapply` report "no answer" rather than a refusal.

The 30-second retry stops and does not arm after a clean pass with no raise
error, after an answered refusal (which publishes terminal `interface/down` once
instead of retrying), when no non-open-commit links wait (including when only
open-commit links wait), when VPP is not connected or the socket broke during
the pass or raise (reconnect brings the next signal, with no `interface/down`),
or when the worker stops (`Close`).

Any failed pass or unanswered link raise while non-open-commit links wait raises
`doctor-firewall-reapply` from `applyPass` after releasing `reconcileMu` (naming
the waiting links, distinguishing "no answer" with 30-second retries from a
refusal, never claiming traffic is unfiltered while links are down, and giving
the fix `correct what the error names, then commit`), and clears it only when a
pass succeeds with no link-raise error. For form-2 VPP lifecycle recovery-end
checks (`D-4`), `firewall-vpp` also registers `checkFirewallVPPRecovery` with
`vpp.RegisterRecoveryCondition` (`register_linux.go`): an unanswered pass
(`ErrKernelTimeout`, `ErrApplyUnconfirmed`, or `core.ErrReplyTimeout`) keeps
recovery pending via `unansweredApply`, whereas an answered VPP refusal clears
`unansweredApply` so a refusal never holds recovery open (`AC-43`).
<!-- source: internal/plugins/firewall/vpp/restored_linux.go -- restoredFollower, followRestoredInterfaces, newRestoredFollower, reapplyRetryInterval, forgetRestartedProcess, checkFirewallVPPRecovery -->
<!-- source: internal/plugins/firewall/vpp/register_linux.go -- init -->
<!-- source: internal/plugins/firewall/vpp/link_hold_linux.go -- OnLinkHoldApplyOutcome, WaitingLinkNames, IsLinkHoldDisconnected -->
<!-- source: internal/component/firewall/reapply.go -- IsMissingAnswer, ReapplyBackend, raiseReapplyFailure -->
<!-- source: internal/component/firewall/reconcile_pass.go -- reportLinkHoldOutcome, recordPassReports, reportLateRefusal -->
<!-- test: internal/plugins/firewall/vpp/restored_linux_test.go TestApplyAfterAVPPRestartCreatesAndBindsAgain, TestReapplyTriesAgainAfterNoAnswer, TestFirewallVPPAdoptedReappliesTables, TestFirewallVPPRecoveryConditionUnansweredVsRefusal -->
<!-- test: internal/component/firewall/not_ready_test.go TestMissingAnswerIsNotTheFallbackTest, TestReapplyFindingFromAnyPassWhileLinksWait -->

The same reapply runs on `vpp/adopted` when the VPP process lost only its API
connection. The ACLs are then replaced in place, and so are the rate limits.
Before each apply the backend compares the connected VPP process with the one it
programmed, and only a different process makes it forget the policer and table
indexes.
<!-- test: internal/plugins/firewall/vpp/limit_linux_test.go TestLimitAppliedTwice, TestLimitAfterVPPRestartedEmpty -->

The `restoredFollower` also remembers for which connection it applied the firewall to
the restored interfaces. `InterfacesSettled` (`firewall.SettlingBackend`) compares that
with the connection of now. It answers false while VPP is away, and after it came back
until this pass ended, whatever its result. Meanwhile the
[worker that follows the devices](README.md#the-rules-are-loaded-again-when-a-device-changes)
does not look: a tunnel that VPP has not made again yet would read as one that is gone.
A backend that loads while VPP is connected starts settled.
<!-- source: internal/plugins/firewall/vpp/backend_linux.go -- backend.InterfacesSettled, backend.connectionGeneration -->
<!-- source: internal/plugins/firewall/vpp/restored_linux.go -- restoredFollower.settled -->
<!-- test: internal/plugins/firewall/vpp/settled_linux_test.go TestInterfacesAreSettledAfterTheRestore, TestInterfacesAreSettledWithoutABus -->

## No readback, so no drift check

`ListTables` answers the tables of the last successful apply. It does not ask VPP for
its ACLs or its NAT, so the backend declares `firewall.RecordOnlyBackend`. Once tables
are applied, `show system drift` answers `unavailable` for `firewall`, with the reason
and the `vppctl` commands that list what VPP holds. Ze does not detect an ACL that VPP
lost or changed.
<!-- source: internal/plugins/firewall/vpp/backend_linux.go -- backend.ListTables, backend.ReadbackUnavailable -->
<!-- test: internal/plugins/firewall/vpp/apply_test.go TestVPPBackendDeclaresNoReadback -->

## NAT44-ED translation and ownership

### Shared planner, tree check, and interface role provider

One pure planner (`planNAT` in `nat_plan.go`) decides every accepted and
refused NAT form over the merged tables of all owners. `Verify`,
`interfaceRoleUsages`, `verifyVPPNATTree`, and `reconcileWithOps` all call
`planNAT` so commit validation and runtime apply cannot disagree.

- **Per-instance NAT44-ED planner, ownership, and VRF isolation:** At most
  one source NAT action (`masquerade` or `snat`) is accepted per routing
  instance (`default` VRF `0`, or a named `network instance` table ID
  `1000..1999`). It sits in `family ip`, `hook postrouting`, `policy accept`,
  matching one exact `output-interface` (and optional matching
  `output-network-instance`). Each `dnat` term sits in `family ip`,
  `hook prerouting`, `policy accept`, references the same instance's outside
  interface in `input-interface` (with optional matching
  `input-network-instance`), matches one `/32` IPv4 `destination-address`,
  `protocol tcp` or `protocol udp`, and one `destination-port`, with one IPv4
  target address and port. Duplicate external `(vrf, address, protocol, port)`
  mappings and tags over 63 bytes are refused. Multiple instances can run
  concurrently with identical overlapping internal IPv4 subnets (e.g.,
  `10.0.0.0/24`), while cross-instance `dnat` / `*-network-instance` mismatches
  are refused by `planNAT`.
- **Filter chains beside NAT:** On VPP, arriving packets hit input ACLs before
  NAT44 translates them back, and leaving packets hit output ACLs after NAT44
  translates them. `refuseFilterChainsBesideNAT` refuses arriving filter terms
  matching `destination-address` or `destination-port` outside `hook prerouting`
  with priority below `-100`. It also refuses leaving filter terms matching
  `source-address` or `source-port` outside `hook postrouting` with priority
  above `100` (including plugin-owned tables such as FlowSpec).
- **Whole-tree masquerade check:** `verifyVPPNATTree` (`tree_check.go`,
  registered with `config.RegisterTreeValidator`) attaches candidate
  `network-instance` topology (via `planNATFromTree`) and refuses any
  instance's `masquerade` outside interface with more than one configured IPv4
  address.
- **Interface role registration:** `interfaceRoleUsages` (`interface_roles.go`,
  registered with `vpp.RegisterInterfaceRoleProvider`) emits one `RoleFeature`
  usage for each active NAT instance's outside interface. Validate and commit
  therefore refuse bridge or bond conflicts and interface deletion while NAT
  references any instance's outside interface.
<!-- source: internal/plugins/firewall/vpp/nat_plan.go -- planNAT, refuseFilterChainsBesideNAT -->
<!-- source: internal/plugins/firewall/vpp/tree_check.go -- verifyVPPNATTree -->
<!-- source: internal/plugins/firewall/vpp/interface_roles.go -- interfaceRoleUsages, planNATFromTree -->

### Ownership records inside VPP

VPP pool addresses, interface-bound pool entries, and interface features carry
no tag, while static mappings carry a 64-byte tag. Ze writes two unmatchable
static mappings (IP protocol `255`, `NAT_IS_OUT2IN_ONLY`, non-zero port — VPP
looks up non-TCP/UDP/ICMP packets with port 0) to mark ownership inside VPP:

| Record tag | Key fields | Meaning |
|------------|------------|---------|
| `ze-nat/outside` | Interface-bound (`ExternalSwIfIndex`), instance `VrfID`, protocol `255`, port `65535`, local `127.0.0.1` | Marks the VPP interface index and VRF ID as Ze-owned for output features, VRF NAT table/route creation, and interface-bound pool entries |
| `ze-nat/pool` | `ExternalAddr` = range start, `LocalAddr` = range end, instance `VrfID`, protocol `255`, lowest free port in `1..65534` | Marks every IPv4 address in `[start, end]` inside `VrfID` (or global `^0` in single-default mode) as Ze-owned in VPP's NAT44 pool |
| `ze/<table>/<chain>/<term>` | TCP or UDP, `NAT_IS_OUT2IN_ONLY`, instance `VrfID`, external `/32` + port to local host + port | Marks a Ze-owned `dnat` static mapping |

Records are written before the objects they cover and deleted after them, so an
interrupted apply always leaves records covering a superset. VPP lists an
interface-bound `ze-nat/outside` mapping twice when its interface has an
address (once with `ExternalSwIfIndex` and once resolved with
`ExternalSwIfIndex == ^0`). `classifyMappings` keeps the interface-bound entry
and ignores the resolved duplicate. Multiple leftover records after an interrupted replacement are unified on the
next apply. A new range that shares its first address with a leftover record
takes the lowest free port in `1..65534`.
<!-- source: internal/plugins/firewall/vpp/nat_read_linux.go -- readNATState, classifyMappings, makeOutsideRecord, makePoolRecord, pickFreePoolRecordPort -->

### Read phase, foreign-state refusals, and pending interface

`readNATState` runs in step 1 of `reconcileWithOps`, before any ACL, limit, or
NAT write. It dumps the running NAT44 config, pool addresses (with `VrfID`),
interface-bound pool entries, static mappings, interface features, output
interfaces, and VRF NAT tables (`nat44EdVrfTablesDump`).

- When no NAT is wanted and `nat_plugin.so` is absent or NAT44 is disabled,
  `readNATState` marks the NAT step skipped so non-NAT firewalls succeed on a
  VPP without `nat_plugin.so`.
- When NAT is wanted, `readNATState` refuses non-default NAT44-ED plugin flags
  or non-zero global plugin `insideVrf`/`outsideVrf`, while permitting Ze-owned
  per-instance VRF NAT tables (`Nat44EdAddDelVrfTable` /
  `Nat44EdAddDelVrfRoute`) matching `ze-nat/outside` ownership records. It finds
  each instance's outside interface by the device that the pass bound to it
  (`natInstancePlan.OutsideDevice`), compared with VPP's native name and then
  with Ze's `ze:<name>` tag (`vpp.InterfaceTagName`). A bound device is the
  native name, so the port that VPP calls `ipip0` is found although the operator
  named another tunnel `ipip0`, and so is a DPDK port with a `mac match`, which
  has no tag. The tag finds an interface whose device is still its configured
  name ([the device of an interface](README.md#the-device-of-an-interface)). It also refuses any live
  `masquerade` interface with more than one IPv4 address.
- Any configured outside interface that no device has, or that does not exist in
  VPP yet, is added to `pendingOutsideIfaces` under its configured name, skips writes for that instance alone, and `setNATState`
  raises `doctor-firewall-vpp-nat-pending`.
- Any foreign VRF table/route, pool address, interface-bound pool entry, or NAT
  interface feature outside Ze's records refuses the apply before any write. Any
  foreign static mapping colliding on a wanted `(vrfID, externalAddr, protocol,
  externalPort)` refuses it too. Each refusal prints a length-bounded label and
  the exact `vppctl` removal command.
<!-- source: internal/plugins/firewall/vpp/nat_read_linux.go -- readNATState, refuseForeignNATState, boundVPPText -->
<!-- source: internal/plugins/firewall/vpp/backend_linux.go -- findVPPInterface -->
<!-- test: internal/plugins/firewall/vpp/binding_linux_test.go TestVPPFindsThePortOfAMacMatch -->
<!-- source: internal/component/vpp/interface_tag.go -- InterfaceTagName -->

### Write, swap, `-6` check, stale records, and undo order

`writeNAT` (steps 1 to 6, during step 4 of `reconcileWithOps`) and
`removeDepartedNAT` (step 7, during step 5 of `reconcileWithOps`) apply only
the difference, so an unchanged configuration sends no NAT write and preserves
open sessions:

1. **Enable NAT44-ED and forwarding:** Enable NAT44 if off, then enable
   forwarding before any interface carries the output feature so packets to the
   router itself are never dropped during setup.
2. **Write missing ownership records and VRF tables:** Reuse matching existing
   `ze-nat/outside` and `ze-nat/pool` records (carrying instance `VrfID`), or
   write missing ones first, then create any missing intra-VRF NAT44-ED VRF
   table (`Nat44EdAddDelVrfTable`) and route (`Nat44EdAddDelVrfRoute{TableVrfID:
   T, VrfID: T}`) for each resolved non-default instance.
3. **Delete conflicting Ze objects:** Delete modified Ze `dnat` mappings sharing
   `(vrfID, externalAddr, protocol, externalPort)`, incompatible global `^0`
   vs explicit `VrfID: 0` pool scopes during single/multi-instance transitions,
   and conflicting interface-bound vs explicit `snat` pool entries.
4. **Add pool runs or interface binding:** In single-instance `default` mode, add
   maximal contiguous missing runs (`missingAddressRuns`) at global `^0` for
   `snat` or bind `Nat44AddDelInterfaceAddr` for `masquerade`. In multi-instance
   or non-default mode, add explicit `VrfID` pool runs for `snat` and lower
   `masquerade` to reactive single-IP `Nat44AddDelAddressRange{VrfID: T}`
   maintained on interface address events.
5. **Enable output feature:** Add the NAT44 output feature on each resolved
   outside interface if absent.
6. **Add missing `dnat` mappings:** Add each wanted `dnat` mapping per instance
   (`VrfID`) not already present with identical fields.
7. **Remove departed objects (`removeDepartedNAT`):** Delete departed Ze `dnat`
   mappings, interface features, live interface-bound pool entries, departed
   pool runs (`contiguousRuns` per `VrfID`), departed `ze-nat/pool` and
   `ze-nat/outside` records, and finally departed non-default VRF routes and
   tables. NAT44 itself stays enabled after the last chain so foreign NAT state
   is never wiped.

Three VPP behaviors shape steps 3, 4, and 7:

- **`snat` and `masquerade` swap on the interface address:** VPP refuses an
  interface-bound entry while the pool holds that interface's address, and
  deleting the entry removes that address from the pool. Step 3 removes the old
  object before step 4 adds the new one. Sessions on that address end, while
  `dnat` sessions continue.
- **`-6` (`NO_SUCH_ENTRY`) on interface-binding deletion:** When an
  interface-bound entry's address is not in the pool, VPP removes the binding
  and still answers `-6`. `deleteInterfaceAddr` re-dumps
  `nat44InterfaceAddrDump` after `-6` and succeeds when the index is gone.
- **Stale outside record after interface deletion:** VPP refuses to delete an
  interface-bound pool entry while no interface holds its index. Step 7 retains
  the `ze-nat/outside` record and sets `hasStaleInterfaceRecord`, and the next
  apply after any new interface reuses that index deletes the entry and record.

Every mutation in steps 1 to 6 appends an undo closure. If a pool range add
fails partway through, `undoAddedPoolRun` re-dumps VPP's pool and deletes only
the newly added addresses. Lost-answer undo closures tolerate `NO_SUCH_ENTRY`
or `VALUE_EXIST`. An orderly stop with default `flush-on-shutdown` true applies
an empty table set through step 7 and removes all Ze NAT. `flush-on-shutdown
false` and crashes leave NAT in VPP for the next Ze to adopt.
<!-- source: internal/plugins/firewall/vpp/nat_linux.go -- writeNAT, writeNATDeleteConflicts, removeDepartedNAT, deleteInterfaceAddr, undoAddedPoolRun, missingAddressRuns, contiguousRuns -->

### Interface events, reapply cause, and 30-second retry

`natEventFollower` (`nat_events_linux.go`) runs one long-lived worker goroutine
subscribed to `interface/created` and `interface/up` on the EventBus. It
triggers `firewall.ReapplyBackendWithCause` in two cases:

- The event names the outside interface, under its configured name or under the
  name that VPP gives its port (`setOutsideDevices`). The finding has the
  configured name (handling late creation, an
  interface coming up, or a tunnel deleted and recreated when its endpoints
  change, which strips VPP's output feature).
- The backend holds a stale outside record (`hasStaleInterfaceRecord`) and any
  interface appears, so a reused index has its old pool binding cleaned up.

Failures raise `doctor-firewall-vpp-nat-reapply` naming the interface, VPP's
answer, and the error's operator fix (unwrapping past `sdk.ErrRunningConfigLost`
and never suggesting a plugin restart). The worker retries every 30 seconds
until any apply or commit succeeds, which clears the finding and stops the
timer. A full VPP restart continues to use `firewall.ReapplyBackend` and
`doctor-firewall-reapply`.

The follower stays for a port that comes back under its name. The firewall engine has a
worker of its own, which loads the rules when an interface has another port
([when a device changes](README.md#the-rules-are-loaded-again-when-a-device-changes)).
Both can load after one event. The second load then finds nothing to change.
<!-- source: internal/plugins/firewall/vpp/nat_events_linux.go -- natEventFollower, followNATInterfaceEvents, natReapplyFix, setNATState -->
<!-- source: internal/plugins/firewall/vpp/register_doctor_codes.go -- natDoctorDiagnosticCodes, natDoctorEventCodes -->
<!-- source: internal/component/firewall/reapply.go -- ReapplyBackend, ReapplyBackendWithCause, ReapplyCause, clearReapplyFailure -->

## Rate limits

Each term with `limit-rate` becomes one policer, and sessions in a
[chain of classify tables](#one-chain-of-tables-per-interface). VPP runs the policers
on arriving IPv4 packets, after the input ACLs: on the `ip4-unicast` arc,
`acl-plugin-in-ip4-fa` runs before `ip4-policer-classify`. So the policer counts only
the packets that the ACLs accept.

### Packets that pass without their limit

A packet that the ACLs accepted always passes the tables unless a limit drops it. So a
packet whose IP header is not where Ze looks for it passes at any rate. Two are known:

| Packet | Why the limit misses it |
|--------|-------------------------|
| IPv4 behind an LLC and SNAP header | Its IP header starts 8 octets later. VPP takes the frame (`llc-input`, then `snap-input`). Only a host on the same link can send it |
| A packet that IPsec decrypted in policy mode | `esp4-decrypt` and `esp6-decrypt` hand it to `ip4-input-no-checksum` and keep its receive interface, so it goes through the ACLs and the policers of that interface a second time (`esp_decrypt_post_crypto`, `ip4_input_set_next`). The ACLs read the packet itself. The policer reads from the first octet of the buffer (`b0->data` in `policer_classify_inline`), which is still the outer frame |

The second row is also why the tables end without a drop. Behind an outer IPv6 packet, no
table matches the frame, so a drop there would lose every packet the tunnel brings.
Behind an outer IPv4 packet the tables see that packet both times, so a limit counts it
twice when the limit takes the outer packet, and not at all when it takes the inner one.

Ze refuses the limits where it can see that VPP would pass packets by them: beside NAT, and
on a bridged or cross-connected interface ([What is refused](#what-is-refused)). It looks
only during an apply. When another program turns on NAT44, or bridges an interface, after
the apply, packets pass without their limit until the next apply, which then fails. Ze asks
about the NAT44-ED plugin alone. It does not ask about the other NAT plugins of VPP, such as
`nat44-ei` and `det44`, which only another program can turn on.
<!-- source: internal/plugins/firewall/vpp/limit_layout_linux.go -- frameLayouts -->
<!-- test: internal/plugins/firewall/vpp/limit_order_linux_test.go TestPacketsThatMissTheirLimitPass -->

### Packets that neither the rules nor the limits see

| Packet | What VPP does |
|--------|---------------|
| Fewer than 8 octets after its IP header | It skips every ACL rule that names a protocol (`single_acl_match_5tuple`). A later rule without a protocol, or the policy, decides |
| IPv4 options | It goes to `ip4-options`, which hands it to the router itself. It is not forwarded, and it reaches neither the ACLs nor the policers |
| IPv4 multicast destination | It takes the multicast arc, which has neither feature |

### What is refused

The verifier and the apply both ask the plan of a term, a pure function. The plan
finds most of the faults below. The verifier alone finds two of them, a term that
also takes IPv6 packets and a name that is too long. Each refusal names the table,
the chain, the term and the fix:

| Refused | Why |
|---------|-----|
| A match other than protocol, one IPv4 prefix, one port, ICMP type or TCP flags | A session compares fixed octets of an IPv4 header without options |
| A port match that an ACL rule would misread | See [Exact ACL rules](#exact-acl-rules) |
| Hook `output`, `postrouting` or `egress` | VPP polices classified packets only when they arrive |
| A table of a family other than `inet` or `ip` | The session is laid out for IPv4 |
| A term of an `inet` table that also takes IPv6 packets | The policer would not see those packets. The fix is an IPv4 address in the term. Family `ip` is the other fix, and the table then lets every IPv6 packet through |
| A chain of type `nat` in any table | See [Limits and NAT](#limits-and-nat) |
| `drop` or no verdict in the same term, or a second `limit-rate` | The ACL drops every packet or has no rule, or one packet would need two policers |
| A rate in packets | VPP turns it into octets at 256 per packet, so 1000 packets a second of 1500 octets are held to about 170 |
| A rate that is not a whole number of kilobits a second | The policer holds whole kilobits, and rounding 126 bytes a second up would make it 250 |
| A burst too small for the rate | VPP would give less than the rate, or let a large packet pass, see below |
| A burst too large for the rate | VPP would hold another rate, see below |
| A chain whose policy is not `drop` | See below |
| A term that shares a packet with another term | See below |
| A policer name of more than 63 octets | VPP cuts it when it lists the policer, so Ze would not find it again |

A term with both `accept` and `drop` is refused with or without a limit. The kernel
stops at the first of the two, and an ACL rule holds one. An ACL tag or a NAT tag
of more than 63 octets is refused as well.
<!-- source: internal/plugins/firewall/vpp/translate.go -- refuseTwoVerdicts -->
<!-- source: internal/plugins/firewall/vpp/verify.go -- aclTagMaxLen -->
<!-- test: internal/plugins/firewall/vpp/limit_exact_test.go TestVerifyRefusesTwoVerdicts, TestVerifyNameLengths, TestTermOfOneFamily -->

VPP adds tokens to the bucket once each period of 2^17 clock ticks, and keeps no
more than the burst. A burst below one period of the rate loses the rest at every
period. VPP also turns the length of a packet into tokens in 32 bits, scaled so
that the burst fits. The tokens of a packet larger than the burst can wrap to a
small number, and the packet then passes at any rate. So the smallest burst is one
period of the rate and 65535 octets, the largest IPv4 packet. The 2^17 ticks are VPP's
constant (`POLICER_TICKS_PER_PERIOD_SHIFT`). How long they last depends on the clock, and
on 64-bit ARM VPP counts the generic timer, which runs far below the CPU clock. Ze
computes the period for 19.2 MHz, which makes it 6.8 milliseconds. That clock is Ze's
assumption about the slowest common board: on a slower one, a limit with a burst near the
smallest gets less than its rate. At 125 megabytes a second the smallest burst is 918868.

An absent burst becomes one second of the rate, or the smallest burst when that is
larger, up to the 32 bits VPP keeps.
<!-- source: internal/plugins/firewall/vpp/classify.go -- policerBurstMin, limitPolicer -->
<!-- test: internal/plugins/firewall/vpp/limit_exact_test.go TestPolicerBurstMinimum -->

VPP adds a whole number of tokens a period, and drops the fraction. It picks the
size of a token so that the burst fits in 32 bits, so a large burst leaves few
tokens a period. Ze refuses a burst that would leave fewer than 100 on an 8 GHz
clock, the fastest VPP expects, because the rate could then be more than one
percent off. At 125 bytes a second the largest burst is 65535, which is also the
smallest. The one Ze chooses is always within both bounds.
<!-- source: internal/plugins/firewall/vpp/classify.go -- policerBurstMax -->
<!-- test: internal/plugins/firewall/vpp/exact_rules_test.go TestPolicerBurstBound, TestVerifyLimitOnBothFamilies -->

An apply plans every limit before its first write to VPP, so a limit it refuses
leaves no ACL that accepts the packets of the term.
<!-- source: internal/plugins/firewall/vpp/backend_linux.go -- reconcileWithOps -->
<!-- test: internal/plugins/firewall/vpp/exact_rules_linux_test.go TestApplyPlansLimitsBeforeTheFirstWrite -->

An apply also refuses a limit when its policer slot holds a table that is not the
firewall's, or when VPP has an interface of a type where Ze does not know the place
of the IP header. The policer reads from the first octet of the packet buffer. That
is the received frame on DPDK, AF_PACKET, TAP and bond interfaces and on their
VLANs, and a limit is placed on those alone. After a VXLAN or GRE tunnel the buffer
still starts with the outer packet, and after a loopback it starts with whatever
the first interface received. A limit binds to every interface, so one tunnel or
loopback in VPP refuses every limit.

`ze config validate` and the check of a commit do not see this. The verifier gets the
tables and no interface, and an external VPP can have interfaces the config does not name.

An apply refuses a limit as well when an interface is a member of a bridge domain or
receives for a cross-connect. VPP runs the ACLs on the layer 2 path of such an interface
(`acl-plugin-in-ip4-l2`), and that path has no `ip4-policer-classify`. So the ACLs would
accept its packets and nothing would limit them. Two dumps answer this for all interfaces.

A sub-interface must also get frames with one number of VLAN tags. So a limit is refused
when VPP holds one that is the default sub-interface, that is not an exact match, that has
no tag, or whose outer VLAN id is 0 or any. Those that Ze makes are exact, with one tag of
id 1 to 4095.
<!-- source: internal/plugins/firewall/vpp/limit_place_linux.go -- limitInterfaces, ipHeaderOffset, holdsOneTagCount -->
<!-- test: internal/plugins/firewall/vpp/limit_order_linux_test.go TestIPHeaderOffset -->
<!-- source: internal/plugins/firewall/vpp/classify.go -- planTerm, refusePlace, planPolicer, classifyMaskMatch, limitPolicer, limitToKbps -->
<!-- test: internal/plugins/firewall/vpp/classify_limit_test.go TestPlanTermRefusals, TestLimitPolicerRefusesARateVPPCannotHold, TestLimitPolicerUnits -->

### Limits and NAT

The nodes of NAT44-ED and `ip4-policer-classify` all run after the ACLs on the
`ip4-unicast` arc, and VPP names no order between them. NAT can therefore change the
addresses and ports of a packet after an ACL accepted it and before the policer reads it.
A limited term would then miss packets, and packets of another term could meet its limit.
On VPP v26.06, packet traces from `firewall-limit-rate` observe
`acl-plugin-in-ip4-fa` -> `nat-pre-in2out` -> `nat44-ed-in2out` -> `ip4-policer-classify`
(`nat-before-policer`) on the `ip4-unicast` arc, confirming that NAT44-ED translates
addresses before `ip4-policer-classify` inspects them.
<!-- source: internal/le/test/deployment/vppevidencelimitrate.go -- checkLRTraceACLBeforeNATAndOrder -->

So the verifier and the apply refuse every limit while any table has a chain of type
`nat`. The fix is to delete the `nat` chains or the limits, or to use the `kernel` backend.

VPP can also translate with no `nat` chain in the config. An external VPP keeps the NAT
that an earlier config turned on, and another program can turn it on. So an apply with a
limit asks VPP which interfaces have NAT44, and refuses the limit when one does. The fix
in that message is `vppctl nat44 plugin disable`, which ends every NAT44 translation of
that VPP. A VPP that Ze started has no such rest: it restarts without the NAT plugin when
the last `nat` chain goes.
<!-- source: internal/plugins/firewall/vpp/limit_neighbors.go -- refuseLimitsBesideNAT -->
<!-- source: internal/plugins/firewall/vpp/limit_place_linux.go -- limitInterfaces -->
<!-- source: internal/plugins/firewall/vpp/ops_limit_linux.go -- natInterfaces, natOutputInterfaces, switchedInterfaces -->
<!-- test: internal/plugins/firewall/vpp/limit_neighbors_test.go TestLimitBesideNAT -->
<!-- test: internal/plugins/firewall/vpp/limit_linux_test.go TestLimitRefusedOnAnInterfaceVPPSwitchesOrTranslates, TestNATOutputInterfaces -->

### What may stand beside a limit

In the config language, a packet over the rate stops matching the term and goes on
to what follows. VPP polices a packet after the ACLs accepted it, without knowing
which term did, and drops it when it is over the rate. The two agree when no other
term accepts the packet, so the plan compares the limited term with every other
term of the chain. When the two can match the same packet:

| The other term | Result | Why |
|----------------|--------|-----|
| Comes later and accepts, with or without a limit | Refused | The kernel would accept the packet over the rate |
| Comes earlier and accepts | Refused | The kernel would never count the packet, and VPP would |
| Comes earlier and drops | Accepted | The ACL drops the packet before the policer counts it |
| Comes later and drops | Accepted | The packet over the rate is dropped either way |

Two terms that share no packet can still share [later fragments](#later-fragments): TCP
port 80 and TCP port 22 do. The first of the two terms takes them all. When that is an
earlier term that accepts without a limit, the limited term is refused, because the
tables would apply the rate to fragments that the earlier term lets through. The fix in
the message is to move the limited term first. Its limit then also counts every later
fragment of the same protocol and addresses, those of the other term's packets included.
An earlier term with a limit of its own is accepted: its limit counts them.

Moving the limited term can also carry it past a term that drops some of its packets, and
the firewall would then accept them. The message names such a term, and offers other
protocols or addresses instead of the move.

A term that drops can take every later fragment of the limited term before the accepting
term does. `drop` for TCP port 25 does so for TCP port 443 after `accept` for TCP port 80.
VPP drops all those fragments, so the limited term is accepted. The plan sees this only when
each protocol and address match of the drop covers one of the limited term.

The chain policy follows the last term, so it must be `drop`. A chain with
`policy accept` is refused even when a last term drops everything.

Two terms are apart only when two of their matches exclude each other: another
protocol (an ICMP type and TCP flags name one), another ICMP type, or prefixes or
port ranges that do not overlap. Any other match sets nothing apart.

All the chains share one policer slot on an interface, so two limits in different
chains that can match one packet are refused as well. The fix is one chain with the terms
of both, because VPP reads [one filter chain](#one-filter-chain-in-each-direction) in each
direction anyway.
<!-- source: internal/plugins/firewall/vpp/limit_neighbors.go -- neighborsOf, termsShareAPacket, termsShareAFragment, takesFragmentsOf, matchesExclude, refuseLimitsSharedByChains -->
<!-- test: internal/plugins/firewall/vpp/limit_neighbors_test.go TestVerifyLimitNeighbors, TestVerifyLimitAfterADropAndAnAccept, TestLimitsOfTwoChains -->

### One chain of tables per interface

An interface holds one policer table for IPv4. VPP answers success to a second
binding and ignores it. So all the terms go in one chain of tables: a packet that
misses in a table goes on to the next, and the first session it hits decides.

| Step | Hits | What it does |
|------|------|--------------|
| root | Nothing | It is what the interface is bound to |
| first | A packet with a TCP, UDP or ICMP header that a term limits | Sends it to the policer of the term |
| gate | Every other packet with fragment offset 0 | Lets it pass |
| later | A later fragment with the protocol and addresses of a limited term | Sends it to the policer of the term |

A packet that hits nothing passes. The gate is needed because the tables of `later`
compare no port: without it, they would limit a whole packet to another port.

VPP has no "stop here, no limit": a hit always goes to a policer. So the gate sends its
packets to one more policer, `ze-fw/pass`, whose three actions all transmit. Every packet
that reaches the gate updates that policer, and all workers share its one cache line.
Ze accepts that cost, and nobody has measured it.

In `first` and `later`, terms share a table only when they follow each other and compare
the same octets, which keeps the order of the terms.

VPP reads from the start of the frame. The IP header sits behind 14 octets of
Ethernet header and 4 for each VLAN tag, so interfaces with a different number of
tags get a different chain. A main interface also gets frames with one tag of VLAN id 0,
which carries a priority alone, and VPP leaves the tag in the buffer. So each step of its
chain has tables for both forms. Interfaces with the same offset share one chain. When all
the terms compare the same octets, that is 7 tables for main interfaces and 4 for VLANs.
<!-- source: internal/plugins/firewall/vpp/limit_layout_linux.go -- frameLayouts, layoutTables, firstFragments, laterFragments, passPolicer -->
<!-- source: internal/plugins/firewall/vpp/classify_linux.go -- limitChain, addLimits, addLimitChain -->
<!-- test: internal/plugins/firewall/vpp/limit_layout_linux_test.go TestTablesOfOneLimit, TestTablesOfTwoLimits, TestLaterFragmentsTakeTheFirstTerm, TestInFrame -->
<!-- test: internal/plugins/firewall/vpp/limit_linux_test.go TestLimitSeveralTermsOnOneInterface, TestLimitDisjointTermsApplied, TestLimitOnAVLANSubInterface -->

To learn whether a slot is free, the backend adds its table, deletes it and adds
it again. The delete is the one call for which VPP compares the tables.
<!-- source: internal/plugins/firewall/vpp/ops_limit_linux.go -- claimPolicerSlot -->
<!-- test: internal/plugins/firewall/vpp/limit_linux_test.go TestClaimPolicerSlot, TestLimitRefusesASlotOfAnotherOwner -->

### Which objects are the firewall's

| Object | How Ze knows it after a restart of Ze |
|--------|----------------------------------------|
| Policer | Its name starts with `ze-fw/`. Traffic control names its own `ze/<interface>/<class>` and deletes every other policer named `ze/...` when it starts |
| Classify table | It holds a session whose opaque index is `0x5a654657` |
| Root table | It has no session, and its mask holds the offset of the IP header and the mark `0x5a654657` |
| Table with no session yet | A miss goes on to a table of one of the rows above |

An interface is bound to a root table, one for each offset of the IP header. VPP changes
where a table sends its misses in one call, so a reload replaces the tables with no slot
call and no moment without a limit: the new tables of `first` and `later` go in front of
the previous ones, and the previous ones go after the ACLs changed. The root and the gate
stay.

A create that VPP carries out and does not answer leaves a table whose index Ze does not
know. The last row finds it, because Ze creates each table in front of another of its
own. The last table of a new chain has none behind it, so it goes on to the root until
the chain is whole, and only then is the root linked to the chain. The undo of a failed
create deletes the lost table before the one behind it, so no table is left that goes on
to a deleted one. A lost root goes on to no table, and the next apply uses it as its own.
When the undo gets no answer either, the next apply finds all that is left. It deletes
first what no other table goes on to.
<!-- source: internal/plugins/firewall/vpp/ops_limit_linux.go -- recognizeLimitTables -->
<!-- source: internal/plugins/firewall/vpp/classify_linux.go -- addNewChain, deleteUnansweredTable, adoptChain, frontToBack -->
<!-- test: internal/plugins/firewall/vpp/limit_layout_linux_test.go TestRecognizeLimitTables -->
<!-- test: internal/plugins/firewall/vpp/limit_order_linux_test.go TestApplyAfterAFailedOne -->

Within one Ze process the backend remembers the indexes. A policer that is
already right is left alone, because an update fills its bucket and clears its
counters. A changed one is updated in place, and an undo writes its previous rate
back.

The first apply of a new Ze, and the first after a failed undo, reads the limits
from VPP. They hold until the ACLs that need them are replaced, as in any reload.

VPP keeps the policer slot of an interface it deletes, and gives the index to a later
interface. It clears a slot only for a caller that names the table in it, refuses that call
while no interface has the index, and lists no slots. Two things follow:

- A slot can still hold a root of the deleted interface, for another offset of the IP
  header. When a claim fails, Ze therefore releases each root it knows from that slot, and
  claims it again. Only a slot that holds none of them belongs to another owner.
- Ze never deletes a root it bound. With the root gone, nothing could clear the slot, and
  the later interface could have no limit. When the last limit goes, the root loses the
  tables behind it and stays.

So up to three empty tables, one for each offset of the IP header, stay in VPP after the
last limit until VPP restarts. Each keeps its 1 MB heap. A later limit uses them again.
<!-- source: internal/plugins/firewall/vpp/classify_linux.go -- limitChain, adoptLimits, addLimitChain, bindRoot, removeLimits -->
<!-- test: internal/plugins/firewall/vpp/limit_order_linux_test.go TestRefusedFirstApplyKeepsTheLimitsOfAnEarlierZe -->
<!-- test: internal/plugins/firewall/vpp/limit_linux_test.go TestLimitAfterZeRestarted, TestLimitRemoved, TestLimitOnAReusedInterfaceIndex, TestLimitOnAReusedInterfaceIndexAfterZeRestarted, TestLimitsRemovedAfterZeRestartedKeepTheRoot -->

## Traps

<!-- source: internal/plugins/firewall/vpp/binapi_imports.go -- blank-import anchor -->

- **The GoVPP ACL binapi is not vendored by default.** Same trap as the traffic
  backend's policer binapi. The fix is a blank-import anchor file and then
  `go mod vendor`.
- **`resetBackends()` in tests must clear the verifiers map too.** Adding
  `verifiers` to the same mutex-protected state as `backends` means the test
  reset has to cover both.
- **`./le repo update` rewrites `all.go`.** The codegen script discovers the plugin
  package. A manual edit is overwritten.
- The plugin path is `internal/plugins/firewall/vpp/`, not `firewallvpp/`,
  matching `traffic/vpp/`, `firewall/nft/` and `fib/vpp/`.

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| VPP v26.06 `acl_plugin` evaluates every ACL bound to an interface in `acl_vector` order and stops at the first matching rule across all bound ACLs, so a catch-all default-policy rule in an earlier ACL hides every later ACL on that interface. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/acl/public_inlines.h, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/acl/hash_lookup.c | verified: `linear_multi_acl_match_5tuple` and `multi_acl_match_get_applied_ace_index` read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` | 2026-12-18 |
| VPP v26.06 `acl_plugin` provides per-interface per-rule combined packet and byte counters via `acl_stats_intf_counters_enable` in `acl.api` and `am->combined_acl_counters` in the VPP stats segment. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/acl/acl.api, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/acl/public_inlines.h | verified: `acl_stats_intf_counters_enable` (lines 493-499) and `acl_plugin_match_5tuple_inline_and_count` (lines 675-714) read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` | 2026-12-18 |
| VPP v26.06 `flow.api` exposes `flow_add_v2`, `flow_enable`, `flow_disable`, and `flow_del`; there is no `flow_disable_v2` RPC and no binary API RPC to dump installed flows or read per-flow hit counters. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/flow/flow.api, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/flow/flow_api.c | verified: `flow.api` and `flow_api.c` read in full from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` | 2026-12-18 |
| VPP v26.06 `src/drivers/octeon/flow.c` unconditionally attaches `ROC_NPC_ACTION_TYPE_COUNT` to every installed hardware flow, hardcodes `attr.priority = 1` with no accept/pass action in `flow.api`, supports N-tuple IPv4/IPv6 with TCP/UDP/SCTP/ESP plus masked ports, supports `FLOW_TYPE_GENERIC_V2` with hex-ASCII `spec`/`mask` parsing Ethernet, dot1q/dot1ad VLAN tags (`ROC_NPC_ITEM_TYPE_VLAN`), IPv4/IPv6/MPLS, and L4 headers (ESP, UDP, TCP including TCP flags, SCTP, ICMP, ICMPv6, IGMP, GRE), reads hit counts in `oct_flow_query()` for CLI display only, and rejects `VNET_DEV_PORT_CFG_GET_RX_FLOW_COUNTER` in `oct_flow_validate_params` and `oct_flow_ops_fn`. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/drivers/octeon/flow.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/drivers/octeon/format.c | verified: `flow.c` (lines 139-144, 185, 240-444, 575-615, 685-762, 824-826, 867-918) and `format.c` (lines 167-183) read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` | 2026-12-18 |
| On a Marvell OCTEON 10 CN103 (Asterfusion ET2700-2P2S), the NPC hardware MCAM drop-rule capacity and sustainable 64-byte hardware drop rate (target ~74 Mpps / 50 Gbps alongside 50 Gbps IMIX forwarding) are unknown until measured on a loan unit. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/drivers/octeon/flow.c | unverified: manual VPP CLI hardware-flow capacity and 64-byte packet-generator drop-rate test on a real CN103 unit settles capacity and confirms ~74 Mpps before implementing hardware drop offload | 2026-12-18 |
| On a Marvell OCTEON 10 CN103, whether packets dropped by an NPC hardware flow rule still increment the port RX packet and byte counters returned by `roc_nix_stats_get` (`rx_ucast`/`rx_octs` vs `rx_drop`) is unknown until measured on a loan unit. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/drivers/octeon/counter.c | unverified: sending matched traffic through an active CN103 `flow add ... drop` rule while reading `show hardware-interfaces` and VPP stats-segment RX counters settles whether hardware drops leave the RX counter | 2026-12-18 |
| The NAT44-ED output feature of VPP v26.06, on one interface alone, runs NAT on what arrives there and on what leaves there. A leaving packet with no session gets one from the address pool, and an arriving packet that matches a static mapping gets one from the mapping. Each session holds both directions, so replies are translated back. No interface has to be marked inside. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed_in2out.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed_out2in.c | verified: `nat44_ed_add_output_interface`, `slow_path_ed`, `nat_ed_alloc_addr_and_port` and `create_session_for_static_mapping_ed` read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`, and measured with packets through one VPP v26.06 on Linux 7.4, with at most one worker thread: with the feature on one TAP alone, TCP, UDP and ping from an inside host left with the outside address and were answered, and a TCP connection to the port of a static mapping reached the inside host and was answered | 2026-12-24 |
| With NAT44-ED forwarding on in VPP v26.06 and the output feature on an interface, a connection from outside to the router's own address, with no static mapping, reaches the router when its packets arrive with a TTL above 1, and its answers leave untranslated. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed_out2in.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed_in2out.c | verified: `create_bypass_for_fwd` and `nat_not_translate_output_feature_fwd` read that way, and measured with TCP through one VPP v26.06 on Linux 7.4, with at most one worker thread: an outside host got its answer from VPP's own TCP stack, and held a session of several exchanges with a Linux listener behind linux-cp, which saw the client's real address | 2026-12-24 |
| VPP v26.06 accepts a NAT44-ED static mapping of any IP protocol number, and looks up the mapping of a packet that is not TCP, UDP or ICMP with port 0. So a mapping of protocol 255 with a port other than 0 matches no packet. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed_out2in.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed_in2out.c | verified: `nat44_ed_add_static_mapping_internal`, `nat44_ed_is_unk_proto`, `nat44_ed_out2in_slowpath_unknown_proto` and `nat44_ed_in2out_slowpath_unknown_proto` read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`, and measured on one VPP v26.06: a mapping of protocol 255 port 1 was accepted and listed, a packet of protocol 255 to its address made no session and arrived nowhere, and a control mapping of protocol 253 port 0 delivered its packet | 2026-12-24 |
| The VPP v26.06 binary API lists the NAT44-ED pool addresses, the interfaces whose address follows into the pool, the static mappings with their tag, the inside and outside interfaces, and the output interfaces, each with a request of its own. Identity mappings and load-balanced mappings are not in the static mapping list: each has a list of its own. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed_api.c | verified: the handlers `nat44_address_dump`, `nat44_interface_addr_dump`, `nat44_static_mapping_dump`, `nat44_interface_dump` and `nat44_ed_output_interface_get` read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`, and measured on one VPP v26.06: one object of each kind was made and shown by its own list, and the static mapping list showed neither the identity mapping nor the load-balanced one | 2026-12-24 |
| When a VPP v26.06 interface is bound to the NAT44-ED pool, the pool takes one address of it. VPP ignores an address that is added while the pool holds one, and takes no other address when that one is removed. So removing the old address before adding the new one moves the pool, and adding the new one first leaves the pool empty. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed.c | verified: `nat44_ed_add_del_interface_address_cb` read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`, and measured on one VPP v26.06 with no other traffic: with the old address removed first, a new connection carried the new address; with the new address added first, the pool was empty and a new connection failed | 2026-12-24 |
| When a VPP v26.06 interface is bound to the NAT44-ED pool and has an address that the pool does not hold, the request that deletes the binding answers -6 (`NO_SUCH_ENTRY`) although it removes the binding. Binding the interface again puts its address into the pool. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed.c nat44_ed_del_interface_address | verified: `nat44_ed_del_interface_address` drops the record of the binding and then fails to delete an address that the pool does not hold, and measured on one VPP v26.06: the delete answered -6, the list of bound interfaces no longer held the interface, and after a new binding a new connection carried its address | 2026-12-24 |
| On VPP v26.06 with the NAT44-ED output feature on an interface, a TCP connection that the router itself opens through that interface works when the answers arrive with a TTL above 1, from VPP's own TCP stack and from a Linux TAP paired by linux-cp. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed_in2out.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/linux-cp/lcp_node.c | verified: `lcp_xc_inline` starts the output features of the physical interface for what Linux sends, and measured through one VPP v26.06 on Linux 7.4, with at most one worker thread: one connection from each of the two completed, and the outside host saw the outside address | 2026-12-24 |
| The VPP v26.06 static mapping list gives both addresses, both ports, the protocol, the table, the flags and the tag of a mapping. A mapping bound to an interface that has an address is listed twice with the same tag: once with the interface index, and once with the address in its place. The entry with the interface index does not say whether the mapping is for arriving connections only. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed_api.c | verified: `send_nat44_static_mapping_details` and `send_nat44_static_map_resolve_details` read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`, and measured on one VPP v26.06: a mapping was listed with every field that was written; one bound to an interface was listed once with the interface index, external address 0.0.0.0 and flags `NAT_IS_NONE`, and once with the resolved address, index 4294967295 and `NAT_IS_OUT2IN_ONLY` | 2026-12-24 |
| In VPP v26.06, a new connection that leaves through a NAT44-ED output interface while the address pool is empty is dropped. With forwarding off, which is the state after NAT44 is enabled, a TCP or UDP packet that arrives there with no session and no mapping is dropped, one to the router's own address included. Only DHCP answers pass, and a ping to the address of that interface. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed_in2out.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed_out2in.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed.c | verified: `slow_path_ed`, `nat_ed_alloc_addr_and_port`, `nat44_plugin_enable`, and the slow path and the ICMP path of `nat44_ed_out2in.c` read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`. Measured on one VPP v26.06: a new connection failed while the pool was empty. The state with forwarding off was read and not measured | 2026-12-24 |
| On VPP v26.06 with the NAT44-ED output feature on an interface, NAT translates an arriving packet after the ACLs on arriving packets have read it, and a leaving packet before the ACLs on leaving packets read it. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed.c | verified: the `VNET_FEATURE_INIT` entries read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`: on the arc `ip4-unicast` the NAT nodes run after `acl-plugin-in-ip4-fa`, and on the arc `ip4-output` they run before `acl-plugin-out-ip4-fa`. Not measured | 2026-12-24 |
| When an address is removed from the NAT44-ED pool of VPP v26.06, VPP deletes each session that uses this address, except the sessions that a static mapping made. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed.c nat44_ed_del_address | verified: `nat44_ed_del_address` read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`: it skips a session with the static mapping flag and frees the others. Measured on one VPP v26.06: an open connection ended when its address left the pool, and one on another address continued. The exception for static mappings was read and not measured | 2026-12-24 |
| A VPP v26.06 request that adds a range of NAT44-ED pool addresses stops at the first address that the pool already holds and answers an error. The addresses before it stay in the pool. A request that deletes a range stops the same way at the first address that the pool does not hold. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed_api.c vl_api_nat44_add_del_address_range_t_handler | verified: the handler and `nat44_ed_add_address` read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`. Measured on one VPP v26.06 through its command line: a range whose first address the pool held was refused, and the address after it was not added. That the addresses before it stay, and the delete of a range, were read and not measured | 2026-12-24 |
| VPP v26.06 refuses to bind an interface to the NAT44-ED pool while the pool holds the first address of that interface, and then keeps no binding. When a binding is deleted, VPP also removes the first address of the interface from the pool. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed.c | verified: `nat44_ed_add_interface_address` and `nat44_ed_del_interface_address` read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`: the first drops its own record when `nat44_ed_add_address` answers that the address exists. Measured on one VPP v26.06: the binding was refused and not listed while the pool held the address, it worked after the address was deleted, and deleting it took the address out of the pool | 2026-12-24 |
| VPP v26.06 refuses to delete the binding of an interface to the NAT44-ED pool while no interface has that index. The binding stays when VPP deletes the interface, and it applies to a later interface that gets the same index. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed_api.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed.c | verified: `vl_api_nat44_add_del_interface_addr_t_handler` checks the index before anything else, `nat44_ed_sw_interface_add_del` removes interface features and no binding, and `nat44_ed_add_del_interface_address_cb` compares the index alone. Read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`. Measured on one VPP v26.06: the binding stayed after its interface was deleted, its delete answered -2, and a new interface with the same index got its address into the pool. The binding could then be deleted, and the address left the pool with it | 2026-12-24 |
| VPP v26.06 holds one NAT44-ED static mapping for each external address, external port and protocol. It refuses a second one with the same three values. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed.c nat44_ed_add_static_mapping_internal | verified: `nat44_ed_add_static_mapping_internal` read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`: it looks up these values, with the table that a mapping for arriving connections has, and answers that the value exists. Measured on one VPP v26.06 with mappings of protocol 255: a second one with the same address and port answered -81, and one with another port was taken. A mapping bound to an interface with that address behaved the same | 2026-12-24 |
| On VPP v26.06 with the NAT44-ED output feature on an interface, a leaving TCP packet with no session is dropped unless it opens a connection (SYN without ACK). An arriving TCP packet with no session is dropped when it matches a static mapping and does not open a connection. One that matches no mapping passes when forwarding is on. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed_in2out.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed_out2in.c | verified: `slow_path_ed` with the error `NAT_IN2OUT_ED_ERROR_NON_SYN`, the slow path of `nat44_ed_out2in.c` with the error `NAT_OUT2IN_ED_ERROR_NON_SYN`, and `create_bypass_for_fwd` read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`. Measured on one VPP v26.06 with forwarding on: a leaving SYN arrived outside and a leaving ACK did not, an arriving ACK for a mapping did not reach the inside host, and an arriving ACK for the router got a RST back | 2026-12-24 |
| VPP v26.06 answers ARP requests for each NAT44-ED pool address and for the external address of each static mapping, on an interface with the output feature, when the asker is on the subnet of that interface. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/arp/arp.c | verified: `nat44_ed_add_fib_entry_reg` adds a local, connected /32 route on the interface for each such address, and `arp_reply` with `arp_dst_fib_check` answers for a route of that kind. Read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`. Measured on one VPP v26.06 from a host on the subnet: a pool address and the external address of a mapping were answered, and neither was answered before NAT was set up | 2026-12-24 |
| With NAT44-ED forwarding on in VPP v26.06, the output feature on an interface, and the address of that interface as the only pool address, packets for the router's own address that arrive with a TTL above 1 reach it: UDP is answered from that address, GRE arrives, and ESP reaches VPP's own IPsec input. UDP that the router starts is answered when the answer arrives with a TTL above 1, and ESP and GRE that it sends leave with its own address. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed_out2in.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed_in2out.c | verified: `nat44_ed_out2in_slowpath_unknown_proto` lets an arriving packet of another protocol pass when no mapping matches and forwarding is on. Measured on one VPP v26.06 with a Linux TAP paired by linux-cp as the router, first without NAT and then with it, with the same result both times: a Linux listener behind the TAP answered UDP, an outside host answered UDP that the router started, three of three GRE packets to the router arrived, and three of three ESP and three of three GRE packets from it arrived. The node `ipsec4-tun-input` counted three of three ESP packets to the router. No IPsec tunnel was configured, so decryption beside NAT was not measured | 2026-12-24 |
| With NAT44-ED forwarding on in VPP v26.06 and the output feature on an interface, a TCP or UDP connection from outside to a host behind the router that no static mapping matches works, with both addresses unchanged. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed_out2in.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed_in2out.c | verified: `create_bypass_for_fwd` makes a session that `nat_not_translate_output_feature_fwd` finds for the answer. Measured on one VPP v26.06: the inside host saw the address of the outside host, and the outside host got its answer from the address it called, over TCP and over UDP | 2026-12-24 |
| On VPP v26.06 with the NAT44-ED output feature on an interface, an ICMP packet that is not an echo request, an echo reply or an ICMP error is dropped, whether it arrives or leaves there. A leaving ICMP error that belongs to no session is dropped too. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed_out2in.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed_in2out.c | verified: both fast paths drop such a type with the error `BAD_ICMP_TYPE`, the arriving side before any session lookup, and `icmp_in2out_ed_slow_path` drops the error with no session. Read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`. Measured on one VPP v26.06: an ICMP timestamp request passed in each direction without NAT and in neither with it, and an echo request passed in both. A later run showed the drop of a leaving ICMP error: VPP made time exceeded messages for an outside host, the host received none, and VPP counted leaving packets under this error | 2026-12-24 |
| VPP v26.06 limits the NAT44-ED sessions of each worker thread, to 64512 when NAT44 is enabled without a number. At the limit it drops a new leaving connection when it finds no expired session to delete, and it drops a new arriving connection for a static mapping. An arriving packet that matches no mapping still passes when forwarding is on, and gets no session. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed_inlines.h, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed_in2out.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed_out2in.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed.c | verified: `nat44_ed_maximum_sessions_exceeded` compares all sessions of one thread with the limit of the table, and `slow_path_ed`, `nat_lru_free_one`, `create_session_for_static_mapping_ed`, `create_bypass_for_fwd` and `nat44_plugin_enable` read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`. Not measured | 2026-12-24 |
| VPP v26.06 accepts a NAT44-ED static mapping whose local and external address are the same, lists it with both addresses, and deletes it. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed.c nat44_ed_add_static_mapping_internal | verified: `nat44_ed_add_static_mapping_internal` does not compare the two addresses, and measured on one VPP v26.06 with a mapping of protocol 255 for arriving connections only, from the address of the outside interface to itself: it was taken, listed with both addresses, and deleted | 2026-12-24 |
| When VPP v26.06 deletes an interface, a NAT44-ED static mapping bound to it stays. The mapping can be deleted while no interface has that index. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed.c | verified: `nat44_ed_sw_interface_add_del` touches no static mapping, and `nat44_ed_del_static_mapping` does not check that the interface exists. Measured on one VPP v26.06: the mapping was still listed after its interface was deleted, its delete was accepted, and it was then listed no more | 2026-12-24 |
| When VPP v26.06 deletes an interface, it removes the NAT44-ED features of that interface. An interface that is made later has none, also when it gets the same index. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed.c nat44_ed_sw_interface_add_del | verified: `nat44_ed_sw_interface_add_del` removes the inside, outside and output features, and measured on one VPP v26.06: a TAP with the output feature was deleted and made again with the same index, and the list of NAT interfaces did not hold it | 2026-12-24 |
| On VPP v26.06 with the NAT44-ED output feature on an interface, a unicast packet that arrives there with TTL 1 goes no further, also when it is for the router's own address. When the packet belongs to no NAT session, its sender gets no ICMP time exceeded message: VPP makes one, and NAT drops it on its way out. Without NAT, VPP lets a packet with TTL 1 in for its own address. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed_out2in.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed_in2out.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ip/ip4_input.h | verified: the fast path and the slow path of `nat44_ed_out2in.c` test the TTL before any session, mapping or forwarding test, with no exception for a local address, and `ip4_input.h` refuses only a TTL below 1. `icmp_in2out_ed_slow_path` drops a leaving ICMP error that belongs to no session. Read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`. Measured on one VPP v26.06 with a Linux TAP paired by linux-cp as the router: with TTL 1, a TCP connection to the router and one from it whose answers have TTL 1 worked without NAT and failed with it, and with TTL 2 both worked with NAT. For its connection with TTL 1 to the router, the outside host received no time exceeded message, while VPP counted 12 made in the whole run and 6 leaving ICMP packets dropped as `unsupported ICMP type`. By reading, the message leaves when the packet belongs to a session, as the answer to a connection that the router opened does. That was not measured | 2026-12-24 |
| On VPP v26.06 with the NAT44-ED output feature on an interface and an address pool that does not hold the router's own address, ESP, GRE and UDP that the router starts through that interface leave with a pool address when no session with the same far host exists. The answer to that UDP comes back to the router. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed_in2out.c nat44_ed_in2out_slowpath_unknown_proto, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed_in2out.c nat_ed_alloc_addr_and_port | verified: neither function has an exception for a packet of the router itself. For a protocol other than TCP, UDP and ICMP, VPP first tries the address of a session with the same far host, and then the pool. Read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`. Measured on one VPP v26.06 with a Linux TAP paired by linux-cp as the router, and one pool address that is not the router's: three of three ESP and three of three GRE packets arrived with the pool address, and UDP left with it and was answered. After UDP from another outside host to the router, three of three ESP packets to that host left with the router's own address. By reading, a TCP connection that the router opens gets its address from the same function as UDP (`slow_path_ed`). That was not measured | 2026-12-24 |
| In VPP v26.06, no mode of NAT44-ED or of the plugin `nat44-ei` lets an arriving packet with TTL 1 through. The inside, outside and output features of both plugins test the TTL of arriving packets, with no exception for the router's own address. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed_in2out.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed_out2in.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ei/nat44_ei_in2out.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ei/nat44_ei_out2in.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ei/nat44_ei.c nat44_ei_add_output_interface | verified: read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`: both `in2out` files skip the test only for packets that leave through the output feature, both `out2in` files never skip it, and the output feature of both plugins runs the `out2in` nodes on arriving packets. Only the NAT44-ED output feature was measured, which the row on TTL 1 above holds | 2026-12-24 |
| The plugin `cnat` of VPP v26.06 does not test the TTL of a packet. It can give leaving connections one source address, which can follow the address of an interface, and it can send arriving connections to another address and port. It translates TCP, UDP, SCTP, ICMP echo and ICMP errors, and lets a packet of another protocol, ESP and GRE included, pass untranslated. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/cnat/cnat_node_feature.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/cnat/cnat_node.h, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/cnat/cnat_inline.h, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/cnat/cnat_snat_policy.c | verified: the plugin's code has no TTL test, `cnat_if_addr_add_del_snat_cb` follows the interface, and `cnat_make_buffer_5tuple`, `cnat_translation_ip4` and `cnat_lookup_create_or_return` know these protocols alone. Read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`. Not measured | 2026-12-24 |
| The binary API and the command line of the VPP v26.06 plugin `cnat` set one IPv4 source address for each forwarding table, and take no range of addresses. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/cnat/cnat_api.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/cnat/cnat_snat_policy.c cnat_set_snat | verified: both request handlers and the command `cnat_set_snat_cli` call `cnat_set_snat` with prefix length 32. The function itself takes a shorter prefix, which only another VPP plugin can give. Read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`. Not measured | 2026-12-24 |
| The VPP v26.06 plugin `cnat` gives a leaving connection a source address only when its lookup node saw the packet on the interface where it arrived. So each inside interface needs the `cnat` feature too. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/cnat/cnat_node_feature.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/cnat/cnat_types.c cnat_sw_interface_enable_disable | verified: the output node makes a translation for a packet in the state new alone, and only the lookup node on the arc `ip4-unicast` sets that state. Read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`. Not measured | 2026-12-24 |
| The VPP v26.06 binary API gives no object of the plugin `cnat` a tag. Its list of source addresses does not give the policy, the interfaces or the excluded prefixes that belong to them, and its list of translations leaves out their flags. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/cnat/cnat.api, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/cnat/cnat_api.c | verified: `vl_api_cnat_snat_addresses_dump_t_handler` and `cnat_translation_send_details` read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`. Not measured | 2026-12-24 |
| VPP v26.06 declares the plugin `cnat` as in development, and the NAT and `abf` plugins as production. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/cnat/FEATURE.yaml, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/FEATURE.yaml, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/abf/FEATURE.yaml | verified: the `state` line of each file read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` | 2026-12-24 |
| A policy of the VPP v26.06 plugin `abf` selects packets by an ACL, and an ACL rule cannot match a TTL. A selected packet goes to the path of the policy and skips the input features that come later. VPP declares no order between `abf` and NAT44-ED for arriving packets. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/abf/abf_itf_attach.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/abf/abf.api, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/acl/acl_types.api, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed.c | verified: `abf_input_inline`, the fields of an `abf` policy and of an ACL rule, and the `VNET_FEATURE_INIT` entries of both plugins read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`. Not measured | 2026-12-24 |
| FRR 10.7.1 sends TTL 1 to an eBGP neighbour by default, and TTL 255 to an iBGP neighbour. `neighbor X ebgp-multihop 2` makes it send TTL 2. `neighbor X ttl-security hops N` makes it send TTL 255 and refuse packets that arrive with a TTL below 256 minus N, and FRR refuses it beside `ebgp-multihop`. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgpd.h BGP_DEFAULT_TTL, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgpd.c, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_network.c bgp_set_socket_ttl | verified: `BGP_DEFAULT_TTL`, `peer_ebgp_multihop_set`, `peer_ttl_security_hops_set` and `bgp_set_socket_ttl` read from the tag `frr-10.7.1`. Not measured | 2026-12-24 |
| BIRD 3.4.1 sends TTL 1 to an eBGP neighbour by default. `multihop 2` makes it send TTL 2 and changes the default of `gateway` from `direct` to `recursive`, and BIRD refuses a configured `gateway direct` beside it. `ttl security yes` makes it send TTL 255 and refuse packets that arrive with a TTL below 255. | https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c | verified: the defaults of `multihop` and `gateway`, the check of `gateway direct`, and the TTL that a session sends and accepts read from the tag `v3.4.1`. Not measured | 2026-12-24 |
| In VPP v26.06, `nat44_show_running_config` sets `NAT44_IS_ENDPOINT_DEPENDENT` in `flags` even when `sm->enabled` is 0. `nat44_plugin_disable` zeroes `sessions` and keeps `translation_buckets`. `nat44_plugin_enable` sets `sessions` non-zero (default 64512) with `sm->enabled = 1`, so `sessions > 0` shows enabled state. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed_api.c vl_api_nat44_show_running_config_t_handler, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed.c nat44_plugin_enable, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/nat/nat44-ed/nat44_ed.c nat44_plugin_disable | verified: read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` and observed on live VPP v26.06. Treating `flags != 0` as enabled skipped enable and returned `VNET_API_ERROR_UNSUPPORTED` (-126) on static mapping add. | 2026-12-26 |
