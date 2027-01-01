# IPsec Dataplane Inspection

Every other IPsec surface reports what the IKE engine believes at install time.
This one reads the active dataplane back: the Security Association Database, the
Security Policy Database, and the difference between the two beliefs.

The read path uses the `Dataplane` backend that installs Child SAs. Linux XFRM
and VPP both implement SAD and SPD inspection. Only `noop` returns
`ErrNotSupported` from the public SAD and SPD reads. The engine-belief siblings
are documented in [`ipsec-10-cli-diag.md`](ipsec-10-cli-diag.md), and the
install side is [`ipsec-8-ikev2-child-xfrm.md`](ipsec-8-ikev2-child-xfrm.md).
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- ListSAs, ListPolicies -->
<!-- source: internal/component/ike/dataplane/vpp_readback.go -- ListSAs, ListPolicies -->
<!-- source: internal/component/vpp/runtime_stats_ipsec.go -- IPsecSACountersForGeneration -->
<!-- source: internal/component/ike/dataplane/vpp_real_readback_integration_test.go -- TestVPPRealReadbackProbe -->
<!-- source: internal/component/ike/dataplane/noop.go -- ListSAs, ListPolicies -->

| Concern | File |
|---------|------|
| `show vpn ipsec dataplane sa / policy / drift` | `internal/component/ike/cmd/show_dataplane.go` |
| Kernel record to report mapping | `internal/component/ike/dataplane/xfrm_linux.go` |
| VPP record to report mapping | `internal/component/ike/dataplane/vpp_readback.go` |
| VPP `/net/ipsec/sa` counter read | `internal/component/vpp/runtime_stats_ipsec.go` |
| Reported shapes | `internal/component/ike/dataplane/dataplane.go` |
| Health signal | `internal/component/ike/engine/health_drift.go` |
| The `ipsec` answer of `show system drift` | `internal/component/ike/engine/drift_check.go` |

<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- ListSAs, saInfoFromState, ListPolicies, policyInfoFromKernel -->
`PolicyInfo.Action` reports all three dispositions of RFC 4301 Section 4.4.1
(`protect`, `bypass`, `discard`) on Linux XFRM, plus `SPActionResolve`
(`"resolve"`) for foreign VPP SPD entries that carry
`IPSEC_API_SPD_ACTION_RESOLVE`. Ze never installs `resolve` policies, and Linux
XFRM rows keep only the three RFC 4301 dispositions.
A kernel `block` policy is read back as DISCARD on its own action rather than
on an empty template list, because the kernel accepts and ignores a template
beside a block policy: reading such a policy as a protect entry would tell the
operator their traffic is encrypted while it is being dropped.

<!-- source: internal/component/ike/dataplane/dataplane.go -- SAInfo, PolicyInfo, SPActionResolve -->
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- policyInfoFromKernel -->
<!-- source: internal/component/ike/dataplane/vpp_readback.go -- vppSPDActionFromVPP -->
<!-- source: internal/component/ike/cmd/show_dataplane.go -- policyActionName -->

## Decision: a failed read is an error, never an empty table

An empty list answers "is my tunnel programmed?" with "no". That answer is wrong
whenever the truth is "nobody asked the kernel". The causes are distinct and an
operator acts differently on each, so each one gets its own message and none of
them collapses into an empty result. A read the kernel refused is classified by
its errno, the same way every NETLINK_XFRM refusal of the engine is
(`engine.XFRMRequestCause`), and the message ends with the fix for that cause.

| Cause | What the operator sees |
|-------|------------------------|
| No backend is loaded | the ike component never started, or no backend registered |
| `ErrNotSupported` | the active backend cannot enumerate this table, or a caller asked VPP `ListSAs` to filter by a non-zero XFRM `if_id` (VPP has no XFRM `if_id`) |
| `ErrVPPRead` | a VPP binary-API dump, `/net/ipsec/sa` stats read, reply bounds check, or connection-generation check failed. The message reports the VPP cause and asks the operator to check VPP daemon status and stats socket access rather than blaming Linux XFRM netlink |
| `EPERM` | ze lacks CAP_NET_ADMIN, which `xfrm_user_rcv_msg` asks of every NETLINK_XFRM request, dumps included; the fix is the capability remedy for this process |
| `EACCES` | a security module (SELinux or AppArmor) refused the request, which no capability changes; the fix lists the denials in the journal, then repeats the command |
| `EPROTONOSUPPORT` | the kernel is built without `CONFIG_XFRM_USER`; the fix boots a kernel with it, then restarts Ze |
| any other answer | the read failed for a cause Ze does not classify; the message names the kernel's error and says to remove that cause, then repeat the command |

<!-- source: internal/component/ike/cmd/show_dataplane.go -- activeDataplane, dataplaneReadError -->
<!-- source: internal/component/ike/dataplane/dataplane.go -- ErrVPPRead -->
<!-- source: internal/component/ike/dataplane/vpp_readback.go -- ListSAs, ListPolicies -->
<!-- source: internal/component/ike/engine/netlink_refusal.go -- netlinkRequest.faultOf, XFRMRequestCause, XFRMRequestFix -->

The Linux backend also reads each SA's complete directional state scope into
`SAInfo.Scope`. `StateScopeRead` distinguishes a read legacy state, whose scope
is nil, from a backend that did not inspect this field. The conversion validates
every kernel record and owns its prefix values. Invalid scope data, or a second
scope attribute on one state, refuses the whole dump rather than returning a partial list or reporting a missing scope.
These backend fields do not add scope columns to the command output.
<!-- source: internal/component/ike/dataplane/dataplane.go -- SAInfo -->
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- ListSAs -->
<!-- source: internal/component/ike/dataplane/xfrm_state_scope_abi_linux.go -- xfrmStateScopeFromAttrs, parseXFRMStateScope -->

The same rule shapes the counter columns of `show vpn ipsec`. That command
reports engine belief and must keep working when the kernel cannot be read, so a
failed dump is recorded as "not known" and every counter renders as null. A zero
is a measurement; a null is the absence of one.

Counter and drift lookups use the SPI, destination, protocol, and XFRM interface
identifier. Another SA with the same SPI does not satisfy the lookup.
`SAIdentity` stores the destination as a normalized `netip.Addr`, so the join
accepts both Go IPv4 representations without allocating address strings.
`PeerSession.Info` builds each expected key from the Child SA's installed
endpoint, ESP protocol, SPI and interface identifier. After MOBIKE moves the
installed pair, a snapshot reads the two updated endpoint addresses together
under the session lock. This keeps the lookup on the new path even when the
configured peer address still names the old one.
<!-- source: internal/component/ike/engine/mobike.go -- migrateMobikePair -->

<!-- source: internal/component/ike/dataplane/dataplane.go -- SAIdentity, IdentityOf -->
<!-- source: internal/component/ike/engine/reconcile.go -- PeerInfo, Info, setChildSA -->
<!-- source: internal/component/ike/engine/child.go -- installChildSA -->

<!-- source: internal/component/ike/cmd/show_ipsec.go -- sadCounters, readSADCounters -->

## Decision: drift is compared in one direction only

Drift is an SA the engine counts as installed that the kernel SAD does not
hold. The opposite case is not drift: RFC 7296 Section 2.8 keeps the old and the
new Child SA alive together until the old one is deleted, so a rekey window
legitimately holds an SA the engine no longer names.

An unreadable SAD makes drift unknown, not clean. Health must report that it
cannot determine dataplane state rather than report healthy.

`ObserveDataplane` records a generation before reading peer belief and checks it
after the SAD dump. Child publication and peer-roster changes advance that
generation. Installation and removal also advance it and hold a writer count
until the backend operation returns, including failure and rollback. The count
permits concurrent peer actors and nested pair/half removals; parity alone would
mistake two writers for an idle dataplane.
A Child SA whose removal has started also remains inconclusive while it is still
published as the live pair. Publication of its replacement or removal closes that
interval; a successful reinstallation clears the flag on the same Child SA.

A changed generation or any outstanding writer makes the comparison unknown.
The drift CLI returns an error, health reports degraded with an unknown-state
reason, and the counter display keeps engine belief with null counters and
`counters-known: false`. Health and both dataplane gauges compare the peer map
from this same observation. Raw SA and policy dumps still read the backend
directly, so an operator can inspect old/new-SA coexistence during rekey.

<!-- source: internal/component/ike/engine/health_drift.go -- ObserveDataplane, beginDataplaneWrite, endDataplaneWrite, driftingPeers, absentChildSAsFrom, driftingPeersFrom, driftDetail -->
<!-- source: internal/component/ike/engine/health.go -- checkIPsecHealth -->

## Decision: `show system drift` asks the engine, and only a running engine

The engine declares the drift subsystem `ipsec` in its Stage 1 registration and
answers it from the same observation as health. `show system drift`, the
`doctor-dataplane-drift` check and the background drift monitor all read that
answer. Health, the drift gauge and this answer share one comparison,
`absentChildSAsFrom`, so they cannot disagree on which SA is absent. The check
writes nothing to the dataplane.

| State | Status | What the answer carries |
|-------|--------|-------------------------|
| Every expected SA is present | `clean` | `checked` counts the peers that hold a Child SA |
| An expected SA is absent | `drifted` | One `missing` finding for each peer, sorted by name. `expected` lists the SPIs that are absent, and `detail` says inbound, outbound or both. The first 64 are listed, `drifted` counts all, and `truncated` says that some are not listed |
| A Child SA is being installed or removed | `unavailable` | The reason |
| No backend is loaded, or the engine has no SA table | `unavailable` | The reason |
| The read failed, or the backend cannot list SAs | `error` | The cause, and the fix where Ze knows one |

A read that failed is never `clean`. An SA that no peer expects is never a
finding, for the rekey reason above. No finding carries key material.

**A router that configures no IPsec has no `ipsec` row.** Only the `vpn` root
starts the engine, and the declaration is part of the engine's own registration.
So nothing answers for `ipsec` there, and nothing dumps the SAD. An
`unavailable` row was the alternative. It would name a missing check on each
router that never asked for IPsec. The `ipsec` health row follows the same rule.

<!-- source: internal/component/ike/engine/drift_check.go -- answerDriftCheck, driftReadFailure, driftAnswerFrom, absentChildFinding -->
<!-- source: internal/component/ike/engine/health_drift.go -- absentChildSAsFrom -->
<!-- source: internal/component/ike/engine/register.go -- init ConfigRoots, runEngine OnDriftCheck and DriftSubsystems -->
<!-- source: internal/component/ike/engine/health.go -- ipsecHealthApplies -->
<!-- test: internal/component/ike/engine/drift_check_test.go TestIKEDriftCheckCleanMissingAndChanging, TestIKEDriftCheckUnreadDataplaneIsNeverClean, TestIKEDriftCheckFindingsBound, TestIKEDriftCheckWiring -->

## Decision: a gauge with no readable kernel publishes no series

`ze_ipsec_dataplane_sa_count{if_id}` reports how many SAs the kernel SAD holds
under each if_id. `ze_ipsec_dataplane_drift{peer}` reports 1 for a peer whose
believed Child SA the kernel does not hold, and 0 when its SAs are present.
Both are published by `IPsecMetrics.Update`, which runs on a 5 second
ticker.

A dataplane nobody could read publishes NO series, and every series an earlier
pass published is deleted. A drift of 0 there says "no drift" on the strength of
a question nobody asked, which is the false green this whole surface exists to
remove. Prometheus spells "unknown" as the absence of a series, so both metrics
are a `GaugeVec` even where one label value would do: a `Gauge` cannot be
deleted.
An inconclusive generation follows the same rule and clears both gauge families.

The same rule covers a label that stops appearing. A peer that leaves
`peerInfoMap`, and an if_id the kernel no longer holds, each lose their series
rather than keep the value the last pass left there.

The dump is skipped when `ActiveTable()` is nil. A daemon that runs no IKE engine
has no belief to contradict, and it must not issue a netlink dump every 5 seconds
to learn that.

The label is `if_id`, not the `if-id` the JSON keys use. A Prometheus label name
matches `[a-zA-Z_][a-zA-Z0-9_]*`, so a hyphen is refused at registration and
takes the daemon down at startup rather than at a scrape.

<!-- source: internal/component/ike/engine/metrics.go -- publishDataplaneGauges, clearDataplaneGauges, setGaugeSeries -->

## Decision: the counters come from the kernel

The IKE engine never sees ESP payload, so a userspace count reports zero
forever. On Linux XFRM, `BytesCurrent` and `PacketsCurrent` hold the kernel SA
counts. `BytesHard` and `PacketsHard` hold the lifetime ceilings, where zero
means no limit.

On VPP, `ListSAs` reads metadata with `IpsecSaV5Dump` and zeroes key buffers in
place on each reply. It then releases `vppBackend.mu` and reads live per-SA
packet and byte counters from `/net/ipsec/sa` through generation-bound
`vpp.IPsecSACountersForGeneration`. Any stats read error, out-of-bounds
`StatIndex`, or connection-generation change fails `ListSAs` with `ErrVPPRead`
instead of returning zero counters.

VPP `ipsec_sa_t` holds no byte or packet lifetime ceilings, so VPP sets
`SAInfo.LimitsUnknown` to true. `show vpn ipsec dataplane sa` then emits `null`
for `bytes-hard` and `packets-hard` instead of `0`, while Linux XFRM leaves
`LimitsUnknown` false and keeps `0` for unlimited. When a backend sets
`SAInfo.CountersUnknown` to true, `show vpn ipsec dataplane sa` emits `null`
for `bytes` and `packets`, and `show vpn ipsec` emits `null` child counters
with `counters-known: false`.
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- saInfoFromState, hardLimitFromKernel -->
<!-- source: internal/component/vpp/runtime_stats_ipsec.go -- IPsecSACountersForGeneration -->
<!-- source: internal/component/ike/dataplane/vpp_readback.go -- ListSAs, dumpRawSAs, saInfoFromVPP -->
<!-- source: internal/component/ike/cmd/show_dataplane.go -- saInfoRow -->
<!-- source: internal/component/ike/cmd/show_ipsec.go -- sadCounters.lookup, addChildCounters -->

## Decision: the per-SA options come from the kernel too

`SAInfo.Options` carries the DF treatment (RFC 4301 Section 8.1), the outer
DSCP treatment (Section 5.1.2.1) and the ICMP error payload check (Section
6.2) the SA holds, and the SA row renders them as `df-bit`, `dscp-map` and
`icmp-error-check`. They are read back, never taken from the peer's config
(configured group settings are never reported as negotiated or installed state,
because reading config instead of the kernel hides what the dataplane actually
enforces).
The kernel can hold something else: `__xfrm_init_state`
(`net/xfrm/xfrm_state.c`) sets `XFRM_STATE_NOPMTUDISC` on every IPv4 state
not flagged inbound while `net.ipv4.ip_no_pmtu_disc` is set, so a `df-bit
copy` peer's SA reads `clear` there, and that is what its tunnel header
carries.

`saOptionsFromState` inverts the install projection: `XFRM_STATE_NOPMTUDISC`
reads as `clear` and its absence as `copy`, `XFRM_SA_XFLAG_DONT_ENCAP_DSCP` as
a fixed `0` and its absence as `copy`, and `XFRM_STATE_ICMP` as the check. The
dump carries all three flags, so a Linux row always sets `OptionsRead`.

`copy` and `false` are real treatments and the zero values of the fields, so
`OptionsRead` guards them: a backend that did not read the options back leaves
it false, and the row carries `options-known: false` with the three keys null,
the shape `counters-known` gives an unread counter. On VPP, `saInfoFromVPP` sets
`OptionsRead` to true for tunnel-mode SAs by decoding `entry.tunnel` flags
(`ENCAP_COPY_DF`, `ENCAP_COPY_DSCP`) and `Dscp`, with `ICMPErrorCheck` false.
Transport-mode SAs leave `OptionsRead` false because VPP encodes `entry.tunnel`
only when `IS_TUNNEL` is set.
<!-- source: internal/component/ike/dataplane/vpp_readback.go -- saInfoFromVPP, vppTunnelOptionsFromVPP -->

Each option rides on one side of the SA: the ICMP error payload check on the
state that decrypts, the DF and outer DSCP treatments on the state that
encapsulates. The SA row's `direction` key is read only from the state's
`XFRMA_SA_DIR` attribute (`saDirFromKernel`): `in` or `out` when the state was
installed with a direction, `unknown` otherwise. When the direction is known,
the side that cannot carry an option renders it null rather than its zero
value: an `in` row has `df-bit` and `dscp-map` null, an `out` row has
`icmp-error-check` null. With `unknown`, every option is shown as read, since
guessing the side would hide a flag the kernel holds. Ze installs each Child
SA state with its direction (`xfrmStateFromParams` maps `SAParams.Dir` to
`XFRMA_SA_DIR`), so its rows read `in` or `out`. A row reads `unknown` for the
RFC 4552 OSPFv3 multicast states, which serve both directions and carry none,
for a state another program installed without one, and on a kernel older than
6.10, which ignores the attribute. No direction is derived from addresses or
policies.

The policy row carries `icmp-error-return`, the RFC 4301 Section 6.2 mapping of
an outbound ICMP error onto the SA that carries the return traffic, as the
dataplane holds it on the entry: on Linux the `XFRM_POLICY_ICMP` flag read
back from the dump, never taken from config. Ze sets it on the outbound
protect entry of a peer whose `icmp-error-check` is true, so only those rows
read `true`. The VPP backend refuses the mapping at install, so its rows read
`false`. The same flag on a BLOCK policy is read as `icmp-error-yield`, never
as `icmp-error-return`: Ze sets it on the catch-all's inbound discard alone,
where Ze's kernel lets the inbound payload check deliver an ICMP error whose
reversed payload matches its SA (`catchAllYieldsToICMPErrorCheck`). An
operator discard row reads `false`, and every VPP row does. On a
template-free forward allow the same flag is read as `icmp-error-payload`: Ze
sets it on the FWD policies of an operator bypass alone (its FWD transit gate,
and the FWD decision of an `in` or `both` bypass), where Ze's kernel judges a forwarded ICMP error that arrived on an SA by the policy its payload
selects (`spdTransitPolicies`, K1 bit 7). Every other row reads `false`.

A policy row also carries `displaced-final-entry` and `displaced-final-action`.
A peer that negotiated the wildcard of a family holds the kernel identity of its
SPD's catch-all, so the kernel holds the peer's PROTECT policy and no catch-all
row for that direction and family. That PROTECT row then reads `catch-all` or
`interface-catch-all`, with the disposition Ze puts back when the policy is
removed (`PolicyInfo.Displaced`, from the XFRM ownership ledger). The OUT PROTECT row of a
tunnel that names its networks reads `tunnel-hold` and `discard`: that entry takes its place
when the tunnel goes. Every other row reads `none` in both.
<!-- source: internal/component/ike/dataplane/policy_final.go -- DisplacedFinalEntry, yield, takeOver -->
<!-- source: internal/component/ike/engine/spd_policy.go -- spdTransitPolicies -->
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- saOptionsFromState, saDirFromKernel, policyInfoFromKernel -->
<!-- source: internal/component/ike/dataplane/policy_role.go -- catchAllYieldsToICMPErrorCheck -->
<!-- source: internal/component/ike/cmd/show_dataplane.go -- saInfoToMap, policyInfoToMap -->

**Each SA row reports the installed ESN state from the dataplane.** `saInfoRow`
writes `SAInfo.ESN` to the `esn` JSON key and table column right after
`replay-window` in `ColumnOrder` (`cmdShowVPNIPsecDataplaneSA`, RFC 4303 Section
3.3.3). Linux XFRM populates `SAInfo.ESN` from `XFRM_STATE_ESN` in
`saInfoFromState`. VPP populates `SAInfo.ESN` from `IPSEC_API_SAD_FLAG_USE_ESN`
in `saInfoFromVPP`.
<!-- source: internal/component/ike/cmd/show_dataplane.go -- cmdShowVPNIPsecDataplaneSA, saInfoRow -->
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- saInfoFromState -->
<!-- source: internal/component/ike/dataplane/vpp_readback.go -- saInfoFromVPP -->

## Decision: a policy says whether ze owns it

The kernel SPD holds every policy on the node, including ones another daemon or
the operator installed. `PolicyInfo` carries `Owner` and a separate `OwnerKnown`
flag. An unresolved owner renders as `unknown` with `owner-known: false`, which
also distinguishes it from a peer named `unknown`.
<!-- source: internal/component/ike/cmd/show_dataplane.go -- policyInfoToMap, policyOwnerName -->

Readback preserves kernel port masks, including policies Ze did not install.
The policy command reports `src-port` and `dst-port` as `any` for a zero mask,
or as a decimal port for mask `0xffff`, including `0` for exact port zero.
Partial masks use `<decimal-port>/0x<four-lowercase-hex-digits>`, such as
`4608/0xff00`. Both the structured response and its public renderings keep this
spelling, so a masked selector cannot appear as one exact port.
An ICMP (1) or ICMPv6 (58) policy also reports `icmp-type` and `icmp-code`, in
the same spelling, because the kernel holds the message type in the source port
and the code in the destination port (RFC 4301 Section 4.4.1.1).

On VPP, foreign SPD entries can carry inclusive address or port ranges outside
a single CIDR prefix or an exact/any port. `vppRangeToCIDR` and
`vppPortRangeToMatch` store exact prefixes and exact/any ports in `Src`, `Dst`,
`SrcPort`, and `DstPort`. Non-CIDR address ranges and non-exact, non-any port
ranges stay verbatim as `"<start>-<stop>"` in `SrcRange`, `DstRange`,
`SrcPortRange`, and `DstPortRange`. `policyInfoToMap` renders those range
strings verbatim and does not widen them, including `icmp-type` and `icmp-code`
on ICMP and ICMPv6 rows. Linux XFRM leaves those four fields empty.
<!-- source: internal/component/ike/dataplane/vpp_readback.go -- vppRangeToCIDR, vppPortRangeToMatch -->
<!-- source: internal/component/ike/cmd/show_dataplane.go -- prefixOrRangeString, portOrRangeString, portString, policyInfoToMap -->

VPP does not say whether an SPD entry is IPv4 or IPv6, and it returns an IPv6
address whose first 12 octets are zero as an IPv4 address (Facts). So an entry
for all of IPv6, which every router with IPsec on VPP has by default, comes back
with the IPv4 start `0.0.0.0` and an IPv6 stop. `vppRestoreSPDFamily` puts the
family back before the ranges are read:

| What the entry shows | How Ze reads it |
|----------------------|-----------------|
| Ze installed it | The family that Ze recorded |
| One of the four addresses is IPv6 | All four are IPv6. A range that starts outside `0.0.0.0/8` in IPv4 makes the entry malformed, and the read is refused |
| All four read as IPv4, and a range lies in `0.0.0.0/8` | Both, because nothing decides: `src` and `dst` read `0.0.0.1/32 or ::1/128` |
| All four read as IPv4, and no range lies there | IPv4. A foreign entry between two ranges of `::/96` reads the same and is shown as IPv4, because RFC 4291 Section 2.5.5.1 deprecates those addresses |

Ze looks up the role and the owner of an entry by the form that VPP returns, so
an IPv6 entry of Ze keeps both. The tunnel addresses of an SA are not affected:
VPP stores their family.
<!-- source: internal/component/ike/dataplane/vpp_readback.go -- vppRestoreSPDFamily, recordedSPDEntriesLocked, vppSelectorOfFamily -->
<!-- test: internal/component/ike/dataplane/vpp_readback_family_test.go -- TestVPPListPoliciesKeepsRolesOfIPv6Entries, TestVPPListPoliciesRestoresForeignFamily, TestVPPListPoliciesTakesFamilyFromRecord -->

Wildcard prefixes use the same normalized identity at installation and lookup.
<!-- source: internal/component/ike/dataplane/policy_owner.go -- policyKey, cidrKey -->
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- policyInfoFromKernel -->

## Decision: a policy names its SPD and its role

Ze holds more than one SPD: the kernel keeps one per XFRM if_id, if_id 0 is the
node-wide SPD, and every XFRM interface a peer binds with `vti bind` is a
further SPD at its own if_id. Each policy row therefore carries three keys
beside the selector:

| Key | Value |
|-----|-------|
| `spd` | `node` for XFRM if_id 0, the bound XFRM interface name for a bound if_id, `if-id <n>` for an unbound if_id, or `socket` for a per-socket policy. On VPP, Ze's bound WAN interface name (`b.spdID`) or `vpp-spd-<spd_id>` for foreign or unbound SPDs |
| `role` | The job Ze installed the entry for: `catch-all` (the final entry `unmatched` configures on XFRM if_id 0 or VPP's bound WAN SPD), `interface-catch-all` (an XFRM interface SPD's final DISCARD entry), `interface-exemption` (the if_id 0 BYPASS that hands traffic routed into a bound interface on to its SPD), `ike-bypass` (the per-socket bypass each of Ze's IKE sockets carries, SPD `socket`, or Ze's VPP IKE bypass entries), `tunnel-encap-bypass` (Ze's VPP outbound-only endpoint-pinned ESP/AH bypass for encapsulated tunnel packets re-entering `ipsec4/6-output-feature`), `child-sa`, `tunnel-hold` (the entry that drops the traffic of a tunnel while that is down, see [the holds](ipsec-8-ikev2-child-xfrm.md#the-holds)), `operator` (a `vpn ipsec policy` entry), `ospf` (an OSPFv3 RFC 4552 manual-SA policy, or with SPD `socket` the requirement on an OSPFv3 socket), `ospf-catch-all` (an OSPFv3 RFC 4552 manual-key per-interface proto-89 final DISCARD entry), `esp-form-socket` (the ESP form reader's own socket policy), `socket-override` (any other process's socket policy), or `unknown` for an entry Ze did not install |
| `if-index` | The selector's interface index. Zero matches every interface. On VPP, Ze's SPD carries the bound WAN `sw_if_index`, and foreign or unbound SPDs carry 0 |

VPP has no XFRM `if_id` and no node-wide SPD, so every VPP policy carries
`IfID == 0`. `PolicyInfo.SPDName` checks `PolicyInfo.SPDLabel` ahead of
`IfID == 0`, so VPP rows render Ze's bound WAN interface name (for `b.spdID`)
or `"vpp-spd-<spd_id>"` (for foreign or unbound SPDs) instead of `"node"`.
Linux XFRM leaves `SPDLabel` empty and keeps its existing `if_id` naming.
<!-- source: internal/component/ike/dataplane/policy_role.go -- PolicyInfo.SPDName -->
<!-- source: internal/component/ike/dataplane/vpp_readback.go -- policyInfoFromVPP, vppForeignSPDLabel -->

The role is recorded where the entry is built, never inferred from its
priority: an operator `order` can take any priority. The dataplane keeps it
against the selector for every entry Ze installs, template-free ones included,
from the moment the kernel accepts the entry until the kernel confirms its
removal, and joins it back on each read. A Child SA policy carries no interface
name, so its `spd` is taken from the interface catch-all Ze recorded at the same
if_id; a foreign entry at that if_id is named the same way. The role names live
in one table, `policyRoleNames`.

A per-socket policy is the exception to recording the role at install: it lives
on a socket, not in the SPD, and the kernel dumps it with direction
`XFRM_POLICY_MAX` plus its direction (3 to 5) and no owner. `policyDirFromKernel`
maps those back to `in`, `out` and `fwd` with `PerSocket` set, and a value outside
the six to no direction at all, so no socket row reads `unknown`. Its role comes
from the priority Ze writes as a mark on its own ESP form socket policy
(`socketPolicyRole`); see the application override guard in
`ipsec-8-ikev2-child-xfrm.md`.
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- policyDirFromKernel, policyInfoFromKernel -->
<!-- source: internal/component/ike/dataplane/policy_role.go -- PolicyRole, policyRoleNames, SPDName, nameInterfaceSPDs -->
<!-- source: internal/component/ike/dataplane/policy_owner.go -- label, annotate, deleteThenRelease -->
<!-- source: internal/component/ike/cmd/show_dataplane.go -- policyInfoToMap -->
<!-- source: test/ipsec/dataplane-policy-spd-role.ci -- the SPD and role of each row of a real kernel dump, the IKE socket bypass included -->
<!-- source: test/ipsec/ipsec-spd-forward-bypass-projected.ci -- the forward decision and gate of an operator bypass, read back row by row -->

## Trap: SPI zero is refused as a selector

RFC 4303 Section 2.1 reserves SPI value zero for local use and forbids sending
it on the wire, so zero is never a real SA. Accepting it as "every SPI" would
make a typo look like a successful full dump.

The dispatcher refuses it before the handler runs. `| limit spi` is judged by
the `ipsec-spi` value kind, and one word after `show vpn ipsec dataplane sa`
is the value of that key. The kind's check and the handler share one parse,
`parseIPsecSPI`, so `0`, a value
more than 4294967295 and a non-decimal word are refused with the RFC 4303 reason.

<!-- source: internal/component/ike/cmd/show_dataplane.go -- parseIPsecSPI, checkIPsecSPI -->

## Trap: an empty kernel makes a read-only test vacuous

A dump command passes on an empty kernel with its body deleted. Every kernel
assertion names an SPI or an address the test itself installed, and asserts a
transition (present, then absent) rather than a state.

## Trap: the records are sorted, not the rendered rows

The kernel dump order is not stable between calls. The SAD handler sorts records
by SPI before mapping them. The SPD handler retains kernel order. Each handler
returns `plugin.Map`; `command.ApplyPipes` renders the table and the `| json` form.
<!-- source: internal/component/ike/cmd/show_dataplane.go -- handleShowVPNIPsecDataplaneSA, handleShowVPNIPsecDataplanePolicy -->

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| VPP v26.06 stores the addresses of an SPD entry with no family beside them, and `ipsec_spd_dump` answers each one as IPv4 when its first 12 octets are zero. So `::` comes back as `0.0.0.0` and `::1` as `0.0.0.1`, whatever the other three addresses are. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_api.c send_ipsec_spd_details, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ip/ip_types_api.c ip_address_encode, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ip/ip46_address.h ip46_address_is_ip4 | verified: read in the source, and a VPP v26.06 on amd64 answered a final entry for all of IPv6 with an IPv4 start and an IPv6 stop | 2027-01-01 |
| VPP v26.06 keeps the family of an SPD entry in the type of its policy, taken from the start of the remote range when the entry is added. `ipsec_spd_details` sends only whether the entry is outbound, so no field of it tells the family. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_api.c vl_api_ipsec_spd_entry_add_del_v2_t_handler, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_api.c send_ipsec_spd_details, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_spd.h foreach_ipsec_spd_policy_type | verified: read from source, not run | 2027-01-01 |
| VPP v26.06 stores the family of the tunnel addresses of an SA, and `ipsec_sa_v5_dump` answers that stored family. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/tunnel/tunnel_types_api.c tunnel_encode, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ip/ip_types_api.c ip_address_encode2 | verified: read from source, not run | 2027-01-01 |
| Outside its fast path, VPP v26.06 adds an SPD entry again when it holds the same one already, and a delete removes one copy. The delete of an entry it does not hold answers 0. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_spd_policy.c ipsec_add_del_policy | verified: read from source, not run | 2027-01-01 |
