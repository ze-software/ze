# SRv6 FIB Programming

Both FIB backends read the `SRv6SID` field of a best-change entry. The kernel
backend builds a SEG6 encapsulation. The VPP backend creates a local
encapsulation policy and steers the destination prefix into it. API-model
coverage is distinct from the native packet and installed-state probes below.

## Where the SID comes from

The SID reaches the FIB through the BGP **Prefix-SID attribute**, not through a
dedicated SRv6 NLRI family. The RIB pool extracts the SID from the attribute and
the RIB manager writes it onto the selected Loc-RIB path. The route-install RPC
and sysrib's live and replay batches preserve it.

<!-- source: internal/component/bgp/plugins/rib/pool/srv6sid.go -- ExtractSRv6SID, ExtractSRv6SIDFull, ExtractSRv6SIDForFamily -->

This matters because an SRv6 NLRI family is often assumed to be the prerequisite
for SRv6 forwarding. It is not. Any change that only needs `SRv6SID` populated
can proceed on the Prefix-SID path alone.

## Kernel backend

`buildSEG6Encap` builds the encapsulation and `buildRichRoute` reaches it. The
call is gated on a valid IPv6 SID on a unicast route. A Service SID selects
IPv6 encapsulation ahead of any label field, which can contain transposed SID
bits. Without a SID, the route uses MPLS when labels are present, or plain IP.
For ECMP, each next hop carries its own encapsulation rather than inheriting a
route-level label stack. A Service SID selects SEG6 on every member; without
one, a member uses its own labels or remains plain IP. When `fib-kernel` installs
an ECMP group as `rtprotZE` Linux nexthop objects (`RTM_NEWNEXTHOP` + `RTA_NH_ID`),
each member object carries its own `NHA_ENCAP_TYPE` / `NHA_ENCAP` (`SEG6Encap`,
`MPLSEncap`, or `nextTableEncap`) and wraps `EOPNOTSUPP` via `wrapMemberNexthopError`.

An IPv4 destination can have an IPv6 gateway after recursive resolution.
`buildRichRoute` encodes that gateway as `RTA_VIA`; a same-family gateway uses
`RTA_GATEWAY` (and ECMP member nexthops set `Nhmsg.Family = AF_INET6` with
`NHA_GATEWAY`). Each ECMP member selects its gateway attribute independently and
retains its device, on-link flag, weight and encapsulation. IPv6 destinations
with IPv4 gateways are rejected. An unusable member rejects the route update,
so the kernel never receives a silently reduced group.

The seg6 encapsulation needs `CONFIG_IPV6_SEG6_LWTUNNEL`, which Ze's runtime
kernel builds in and `deploy/kernel/runtime/runtime.require` pins. A kernel without it
refuses the route with `EOPNOTSUPP` from `lwtunnel_valid_encap_type`
(`net/core/lwtunnel.c`, Linux 7.3). `addRichRoute` and `replaceRichRoute` pass
install errors through `wrapSEG6InstallError` (and `wrapMemberNexthopError` for
ECMP member nexthops). On a Service SID route, it
rewrites `EOPNOTSUPP` into an operator error naming the prefix,
`CONFIG_IPV6_SEG6_LWTUNNEL`, and `ze doctor`. Non-SEG6 routes keep their
original netlink error.

<!-- source: internal/plugins/fib/kernel/nexthop_linux.go -- buildSEG6Encap, buildRichRoute, addRichRoute, replaceRichRoute, wrapSEG6InstallError -->
<!-- source: internal/plugins/fib/kernel/nexthop_object_linux.go -- buildMultiPathTargets, addECMPNexthopRoute, replaceECMPNexthopRoute, wrapMemberNexthopError, CreateMember -->
<!-- source: deploy/kernel/runtime/runtime.require -- CONFIG_IPV6_SEG6_LWTUNNEL, CONFIG_IPV6_SEG6_FORWARD_TTL, CONFIG_IPV6_SEG6_FORWARD_FRAG -->

On a stock Linux kernel, `seg6_build_state` sets `LWTUNNEL_STATE_INPUT_REDIRECT`
on L3 modes, so forwarded packets skip `ip_forward` and `ip6_forward`
(`LL-SEG6-HEADEND-NO-TTL-DECREMENT` in
`docs/architecture/linux-limitations.md`). Ze's runtime kernel carries
`deploy/kernel/runtime/patches/0014-seg6-forward-ttl.patch` (marker
`CONFIG_IPV6_SEG6_FORWARD_TTL=y`), which sets only
`LWTUNNEL_STATE_OUTPUT_REDIRECT` on L3 modes (`encap`, `encap.red`, `inline`)
and keeps `LWTUNNEL_STATE_INPUT_REDIRECT` on L2 modes. Forwarded IPv4 and IPv6
packets then pass through `ip_forward` or `ip6_forward` before
`seg6_output_core`. They leave with their inner TTL or Hop Limit decremented
once (RFC 8986 Section 5.1 S05). A packet with TTL or Hop Limit 1 returns ICMP
Time Exceeded instead of encapsulation.

Moving forwarded L3 traffic onto the forward path brings three effects. First,
the first-SID lookup uses `ip6_route_output` (output routing with no ingress
interface) instead of `ip6_route_input`. Second, the FORWARD netfilter hook and
XFRM forward policy inspect the inner packet before encapsulation. Third,
`ip_dst_mtu_maybe_forward` and `ip6_dst_mtu_maybe_forward` subtract the seg6
headroom, so oversized DF-set IPv4 or IPv6 packets return ICMP Fragmentation
Needed or Packet Too Big to the sender. Locally originated traffic already took
`seg6_output` and owes no decrement (RFC 2473 Section 3.1).

<!-- source: deploy/kernel/runtime/patches/0014-seg6-forward-ttl.patch -- seg6_build_state, __seg6_do_srh_encap, CONFIG_IPV6_SEG6_FORWARD_TTL -->

Oversized DF-clear IPv4 packets still drop on stock and 0014-only kernels
(`LL-SEG6-HEADEND-NO-DF-CLEAR-FRAG` in
`docs/architecture/linux-limitations.md`): `ip_forward` skips `ip_exceeds_mtu`
when `IP_DF` is clear, and `lwtunnel_output` bypasses `ip_output` and
`ip_finish_output` / `ip_fragment`, so `seg6_output_core` encapsulates past the
egress MTU and `ip6_fragment` drops the outer packet. Ze's runtime kernel also
carries `deploy/kernel/runtime/patches/0015-seg6-forward-df-clear-frag.patch` (marker
`CONFIG_IPV6_SEG6_FORWARD_FRAG=y`). Inside `seg6_output_core`, oversized
DF-clear IPv4 packets (and DF-clear IPv4 GSO skbs whose segment size exceeds
the effective tunnel MTU) are fragmented at the inner IPv4 layer via Linux's
exported `ip_do_fragment` before `seg6_output_encap`, emitting unfragmented
outer IPv6+SRH packets each within the egress MTU. Pre-encapsulation inner IPv4
fragmentation is required rather than outer IPv6 fragmentation because Linux's
own `seg6_local` (`End.DT4` / `End.DX4`) hooks `LWTUNNEL_STATE_INPUT_REDIRECT`,
running `decap_and_validate` before `ipv6_frag_rcv` and dropping outer IPv6
fragments unconditionally; inner fragmentation also preserves RFC 791 IPv4
option rules, guards sub-quantum MTUs (`mtu < hlen + 8`) without livelock, and
works across anycast SIDs. Like `ip_forward`'s DF-set PMTU check,
`ip_skb_dst_mtu(sk, skb)` reflects the IPv4 route's `orig_dst`, not a separate
outer IPv6 `dst`, so split-interface routes where `orig_dst->dev->mtu` exceeds
the outer IPv6 underlay MTU or learned PMTU remain outside this bound; Ze's
`buildRichRoute` resolves the IPv4 next hop onto the underlay egress interface.

<!-- source: deploy/kernel/runtime/patches/0015-seg6-forward-df-clear-frag.patch -- seg6_output_core, seg6_output_ipv4_fragment, seg6_output_ipv4_gso, seg6_output_encap, CONFIG_IPV6_SEG6_FORWARD_FRAG -->

`fib-kernel` enrolls three degrading kernel capabilities for SRv6: `srv6-encap`
(`CONFIG_IPV6_SEG6_LWTUNNEL`), `srv6-forward-ttl`
(`CONFIG_IPV6_SEG6_FORWARD_TTL`), and `srv6-forward-frag`
(`CONFIG_IPV6_SEG6_FORWARD_FRAG`). All three trigger when `SRv6InUse` sees a
config that loads `fib-kernel`, with or without a `fib { kernel { } }` block, and
at least one BGP peer or peer group. A shared
behavioral probe (`kernelcap.SRv6Encap`, `kernelcap.SRv6ForwardTTL`,
`kernelcap.SRv6ForwardFrag`) installs a seg6 route and forwards a marked TTL
packet plus an oversized DF-clear IPv4 packet and sentinel through a TUN device
in a throwaway namespace. `ze doctor` reports missing or unknown support as
warnings under `doctor-srv6-encap-unavailable`, `doctor-srv6-encap-unknown`,
`doctor-srv6-forward-ttl-not-decremented` (naming
`LL-SEG6-HEADEND-NO-TTL-DECREMENT`), `doctor-srv6-forward-ttl-unknown`,
`doctor-srv6-forward-frag-unavailable` (naming
`LL-SEG6-HEADEND-NO-DF-CLEAR-FRAG`), and `doctor-srv6-forward-frag-unknown`,
and never refuses startup.

<!-- source: internal/plugins/fib/kernel/kernelcap_linux.go -- srv6EncapCapability, srv6ForwardTTLCapability, srv6ForwardFragCapability -->
<!-- source: internal/plugins/fib/kernel/register_doctor_codes.go -- doctorDiagnosticCodes -->
<!-- source: internal/component/kernelcap/predicate.go -- SRv6InUse -->
<!-- source: internal/component/kernelcap/probe_srv6_linux.go -- SRv6Encap, SRv6ForwardTTL, SRv6ForwardFrag -->

### A route in the table of a network instance

A route with a SID in a table of `iprule.VRFTables` (1000 to 1999) is installed only
when the `srv6-forward-ttl` probe answers that the kernel has patch
`0014-seg6-forward-ttl`. Without it the kernel looks for the SID in the table of the
instance, where it is not. A missing answer counts as a no, and is asked again after 10
seconds. The route then stays pending, and `doctor-srv6-instance-route` counts such
routes until none is left. A route in any other table does not ask.

<!-- source: internal/plugins/fib/kernel/srv6_instance_linux.go -- buildInstallRoute, srv6InstanceRefusal, srv6PatchState -->
<!-- source: internal/plugins/fib/kernel/srv6_instance.go -- trackSRv6InstanceLocked, reportSRv6InstanceLocked -->
<!-- test: internal/plugins/fib/kernel/srv6_instance_linux_test.go TestSRv6RouteInInstanceNeedsPatch -->

## VPP backend

`processEvent` selects the SRv6 path when a change carries a valid SID or its
prefix and table have owned SRv6 steering or a durable ordinary fallback from a
previous transition. `processSRv6Change` dispatches the normalized route verb.
Install and replace call `addSRv6Steer`; remove calls `delSRv6Steer`.
Unspecified and unknown actions normalize to Skip.
IPv4 and IPv6 destinations select their respective VPP steering traffic types.

The received Service SID is the policy's **only segment**, never its local
binding SID. `acquirePolicy` resolves the active local SRv6 locator prefix from
the router's top-level `segment-routing { srv6 { locator <name> { prefix <ipv6-prefix>; } } }`
block (auto-selecting a sole locator or honoring explicit
`fib { vpp { srv6 { locator <name>; } } }`), allocates a deterministic local
binding SID via `allocateBSID`, and sends `sr_policy_add` with encapsulation
enabled. `allocateBSID` scans host offsets starting at `prefix.Addr().Next()`
while `prefix.Contains(candidate)` (reserving host offset `0` and handling all
`/16`..`/126` prefixes uniformly without `uint64` overflow), skipping the
received Service SID, owned policies in `b.policies`, and live VPP policies from
`dumpPolicies()`. When zero locators are configured, when multiple locators
exist without `fib vpp srv6 locator`, when the selector names no configured
locator, or when the locator prefix is exhausted, `acquirePolicy` fails closed
with `*srv6LocatorError` before any durable state write or VPP RPC (there is no
fallback to random `fd00::/8` ULA addresses). Only after policy creation may
steering reference that policy. Prefixes sharing a SID share the policy within
the configured underlay table and active locator. Replacing one prefix installs
its new policy first, updates steering without a preceding delete, and releases
the old policy only after its last reference leaves. Before attaching another
prefix, Ze validates the cached shared policy against a fresh VPP dump; a
sequential foreign change is not accepted as the original policy. Failed API
requests return errors; reconciliation checks the actual outcome where VPP
exposes sufficient identity.

`fib-vpp` reads `segment-routing/srv6` via `ConfigReads` (without auto-loading
`fib-vpp` on kernel routers) and stores the resolved `srv6LocatorConfig`
(locator set plus optional explicit selector) in an `atomic.Pointer` outside
`fibMu`, so live locator commits and rollbacks apply immediately without
blocking on VPP reconnects or route batches. Removing locator config never
blocks withdrawals (`delSRv6Steer`) or SRv6-to-IP replacements
(`replaceSRv6WithIP`). When the active locator changes live, `addSRv6Steer`
checks `steeringMatchesCurrent` so a re-announced prefix whose current policy
lies outside the active locator does not short-circuit: it migrates
make-before-break onto a policy inside the active locator and releases the
former policy once its references drop to zero.

<!-- source: internal/component/config/segmentrouting/locator.go -- Locator, LocatorSet, ParseSRv6Section, ParseCandidate, ValidateLocatorPrefix -->
<!-- source: internal/plugins/fib/vpp/fibvpp.go -- parseFibVPPSections, parseSRv6ConfigSection, parseFibVPPSRv6Config -->
<!-- source: internal/plugins/fib/vpp/srv6.go -- srv6LocatorConfig, srv6LocatorError, resolveActiveLocator, allocateBSID, activePolicyForSID, steeringMatchesCurrent -->
<!-- test: internal/plugins/fib/vpp/srv6_locator_test.go TestSRv6AllocatorDeterministicSkipsReservedOwnedLiveAndSID, TestSRv6AllocatorExhaustionFailsBeforeMutation, TestSRv6LocatorResolutionSingleMultiExplicit, TestSRv6WithdrawAndIPReplaceSucceedWithoutLocator, TestSRv6LocatorLiveReloadAndMigration, TestSRv6RestoreMidMigrationTwoPoliciesForSameSID, TestSRv6DoctorReportsLocatorRefusal -->

VPP's policy `FibTable` selects both the binding-SID FIB and the **outer IPv6
lookup table**. Ze uses the VPP table of the main route table, the one
`fib vpp table-id` names, for every new policy. The prefix is steered in the VPP
table of its own route table: the same configured table for `254`, and the VPP
table of the same number for a network instance
(`docs/architecture/fib/fib-vpp-route-ownership.md`, "The VPP table of each route
table"). So one policy serves one SID in every table.

VPP does not check that it holds the table a steering request names. Before Ze
steers into a table other than 0, it lists VPP's tables and refuses the route
when the table is missing for the prefix's address family. The refusal is logged
and `fib-vpp-srv6` reports it. Its fix is the command that creates the table,
`vppctl ip table add <n>` or `vppctl ip6 table add <n>`, then a restart of Ze.
VPP's encapsulation source address
and SID underlay reachability must also be configured; this path does not
provision them. A withdrawal removes the route of the table it names. One that
names no table is refused, as an announcement is, and the route stays: Ze never
searches the tables for its prefix. A persisted ownership record with no route
table was written by an older Ze, which kept only the main table, so it belongs
to `254`.

<!-- source: internal/plugins/fib/vpp/tables.go -- vppChangeOf, routeTableOf, recordedRouteTable -->
<!-- test: internal/plugins/fib/vpp/tables_srv6_test.go TestVPPSRv6SteeringPerTable, TestVPPSRv6WithdrawalWithoutTableIsSkipped, TestVPPSRv6RefusesMissingTable -->
<!-- test: internal/plugins/fib/vpp/tables_former_test.go TestVPPSRv6MissingTableFixNamesTheCommand -->
<!-- source: internal/plugins/fib/vpp/fibvpp.go -- processEvent, flushRoutes -->
<!-- source: internal/plugins/fib/vpp/srv6.go -- processSRv6Change, acquirePolicy, addSRv6Steer, delSRv6Steer -->

### Ownership and restart

The existing daemon-owned state service stores policy, steering and ordinary
fallback records under the feature-registered
`meta/fib-vpp/srv6/{kind}/{identity}` key.
No extra operator option or loose state file is introduced. When no persistent
store is configured (`errSRv6StoreUnavailable`, `statestore.ErrUnavailable`, or
`rpc.StateUnavailable`), `fib-vpp` still programs and flushes plain IP routes
and MPLS pushes without the SRv6 ownership list, and `fib-vpp-srv6` stays
silent while no SRv6 service route is requested. Any SRv6 service route
arriving without durable state is refused before mutating VPP or durable state,
logged under `doctor-fib-vpp-srv6-refused`, and reported by the `fib-vpp-srv6`
runtime doctor check with `ze init` and the daemon restart as its fix until
withdrawn or replaced by a non-SRv6 route. All other storage and reconciliation
errors (corrupt or unreadable state, decode errors, conflicting VPP policies,
or unconfirmed mutations) still block route mutations and flush to preserve
forwarding, and reach `fib-vpp-srv6` under `doctor-fib-vpp-srv6-refused` with
`ze show data check` and the daemon restart as its fix. Runtime SRv6 steering,
table-selection, checkpoint and cleanup failures are likewise recorded per
`(prefix, table)` (bounded at `labelFindingsMax` findings plus an overflow
count) until cleared by a later install, replace or withdrawal. A planned
policy record precedes creation; only a successful API reply followed by
durable acknowledgement confirms ownership. Steering records retain current and
proposed binding SIDs before a replacement.

Admission reuses the production state-list contract, `rpc.StateListMax`
(4096 keys), for the **whole ownership namespace**, not per resource kind.
Every temporary policy, steering and fallback record needed by a transition
must fit before its first state or hardware mutation. For example, replacing
the last reference to a policy still needs a spare policy slot; its old record
cannot be released early. A new IP-to-SRv6 transition can need three slots.
At the limit, existing-key replay and withdrawal remain recoverable, but an
operation requiring additional records is refused. Ordinary fallback records
continue to count after a completed SRv6-to-IP transition until that ordinary
ownership is explicitly removed. No larger RPC limit, pagination protocol or
additional capacity option is introduced.

On process reconnect or restart, Ze checks durable records against VPP policy
and steering dumps. Confirmed policies must match encapsulation mode, underlay
table, weight and the single received SID. Foreign steering references or
conflicting policy contents cause an explicit error rather than adoption,
overwrite or deletion. The traffic type of a steering entry decides the family of
its prefix, because VPP returns the prefix `::/0` as `0.0.0.0/0` (Facts). A live **unconfirmed** policy is ambiguous: the API may
have succeeded before its durable confirmation failed. Ze reports its binding
SID and refuses adoption or cleanup. The operator must inspect that BSID and
the durable record before reconciling the uncertain resource; resemblance to a
desired policy is not proof of ownership. Confirmed live policies whose BSID
lies outside the currently active locator prefix are never rejected during
`restore()`: they stay owned in `b.policies` so forwarding and cleanup continue,
while only policies matching both `b.tableID` and the active locator prefix are
indexed into `b.bySID` (preventing mid-migration restarts with one former-locator
policy and one active-locator policy for the same SID from failing with
`"multiple owned SRv6 policies for SID"`). `fib-vpp-srv6` reports `*srv6LocatorError`
refusals under `doctor-fib-vpp-srv6-refused` with the exact
`set segment-routing srv6 locator` or `set fib vpp srv6 locator` fix, and warns
about remaining confirmed former-locator policies under
`doctor-fib-vpp-srv6-former-locator` until their routes migrate or withdraw.

Confirmed live ownership survives process restart; replay does not create
duplicates. **Each new connection to VPP emits an event**: `connected` for the
first one, `adopted` when Form 1 reconnects to the still-live VPP process, and
`reconnected` after loss/restart. `fib-vpp` then opens a new writer:
reconciliation removes absent ownership records and replay recreates policies
before steering. On `adopted`, the writer skips `ip_route_v2_dump` and
`MplsRouteDump`, seeds stale sets from the retired writer via
`snapshotAdoptedMarks`, requests a targeted sysrib replay (`sysribReplayToken`),
and holds the `fib-vpp` recovery condition until `system-rib/replay-complete`
arrives and queued route batches drain. One
plugin-lifetime best-change subscription precedes initial ownership restore and
survives backend replacement. Its callback shares the lifecycle lock with restore
and resolves the current writer only after that lock is acquired. An event
arriving during restore therefore reaches the replacement, never a retired
writer. This retains withdrawals that partial sysrib replay cannot recover.
VPP offers no conditional steering replacement, so external writers must not
race Ze's ownership checks with CLI changes.

A runtime restart proof must restart a real VPP, not emit a fabricated reconnect
event.

<!-- source: internal/component/vpp/runtime_stats.go -- activateRuntimeStatsGeneration -->
<!-- source: internal/component/vpp/vpp.go -- runWithOps, runOnce -->

While sysrib publishes targeted `system-rib/replay-complete` notifications for
route/label adoption sweeps, SRv6 policy/steering persistence still retains
durable-owned live references until explicit withdrawal; absence from a replay
never deletes durable SRv6 state automatically. Withdrawal removes steering
before last-reference policy cleanup. Unrelated policies are never swept.

Changing a service route back to ordinary IP persists an unconfirmed fallback
intent, installs the replacement, confirms ownership durably, then removes
steering. Changing ordinary IP to SRv6 checkpoints previously successful
ordinary ownership **before** creating a policy or steering; it removes that
older route only after steering succeeds. Restart can therefore restore the
exact prefix-and-table cleanup obligation in either direction. Ordinary
ownership, withdrawal, flush and installed-route output preserve table identity;
the same prefix in another table is not overwritten. Retained table zero is an
actual table identity, even if the configured default later changes.

Each steering and fallback record also names its **route table** (`route-table`).
A record that names none was written by an older Ze and is the main table's. After
`fib vpp table-id` changes, the main table's records are still in its former VPP
table. The next change of the main route for a prefix moves them: an announcement
programs the new VPP table and then removes the former steering and fallback, and
a withdrawal removes them too. The number of the VPP table decides nothing,
because an older configuration could give main a VPP table that is an instance's
today. An instance route for the same prefix and VPP table takes the record over.
When its SID and policy are the same, Ze saves the record and sends VPP nothing.

Steering of a main prefix that no message names stays in the former table, because
a partial replay does not prove that the route is gone. After the writer swept the
stale routes of the last network instance, 30 seconds after it started at the
earliest, `fib-vpp-srv6` starts to report each one as a warning under
`doctor-fib-vpp-srv6-former-table`. Before that it says nothing, because the
replay can still move the steering. The finding names the prefix, the table and the
fix: `vppctl sr steer del l3 <prefix> fib-table <n>`, then a restart of Ze. The
restore after that restart finds no such steering in VPP and removes the record.
A clean-up that failed is an error under `doctor-fib-vpp-srv6-refused` instead, and
it says that VPP can still forward through what is left.
<!-- source: internal/plugins/fib/vpp/tables.go -- finishReplayWindow, formerSteeringLocked, formerMainIsGone -->
<!-- source: internal/plugins/fib/vpp/doctor_srv6.go -- srv6FormerTableFindings, codeSRv6FormerTable -->
<!-- test: internal/plugins/fib/vpp/tables_former_test.go TestVPPSRv6SteeringLeftInFormerTableIsReported, TestVPPSRv6FormerTableWarningWaitsForTheReplay, TestVPPSRv6FailedFormerCleanupFinding, TestVPPInstanceTakesOverMainFallback -->

Steering of an instance keeps its old policy, and so the old underlay table,
until its route is announced again. Ze then moves it to a policy in the current
table without a removal between, and the old policy goes with its last
reference.
<!-- source: internal/plugins/fib/vpp/tables.go -- removeFormerMain, markFormerMain, recordedRouteTable -->
<!-- source: internal/plugins/fib/vpp/srv6.go -- takeOverSteering -->
<!-- test: internal/plugins/fib/vpp/tables_srv6_test.go TestVPPSRv6FormerMainTableIsCleaned -->

A known VPP rejection rolls back the IP intent without removing previous SR
forwarding. Rollback restores the previous durable fallback record when one
existed; otherwise it removes the new intent. Absence of a previous record is
a valid first transition, not an error. A lost API reply or failed durable
confirmation leaves unconfirmed IP ownership and blocks further mutation
pending operator reconciliation.
VPP's IP dumps encode the best FIB source, not an ordinary API-source route
hidden beneath SR steering. Ze therefore does **not** infer ordinary ownership
from a matching live route. Confirmed ownership is durable installation history:
other writers must not replace those owned API-source routes, even
sequentially. The API does not provide a hidden-source contents check.

Withdrawal and flush remove an owned ordinary fallback before removing SR
steering; failed API or durable-record removal retains cleanup ownership and
SR forwarding for retry. A completed SRv6-to-IP transition retains its fallback record so a
later process restart still recognizes an explicit ordinary withdrawal.
A labeled route has the same transitions: its fallback is installed, restored and
removed in the VPP table its record names, and a fallback of another table stops
no other route. A labeled route of several equal-cost paths replaces steering as
one multipath IP route, each member with its own labels, and its record is the one
of an IP route.
<!-- test: internal/plugins/fib/vpp/tables_srv6_test.go TestVPPSRv6LabeledFallbackPerTable, TestVPPSRv6ToLabeledECMPKeepsEveryPath -->

<!-- test: internal/plugins/fib/vpp/srv6_steering_family_test.go -- TestSRv6RestoreKeepsIPv6DefaultRoute, TestSRv6SteeringDumpReadsFamilyFromTrafficType -->
<!-- source: internal/plugins/fib/vpp/srv6_state.go -- restore, dumpRoutes, loadState, sameSRv6Policy, errSRv6StoreUnavailable, isSRv6StoreUnavailable -->
<!-- source: internal/plugins/fib/vpp/doctor_srv6.go -- srv6CheckDecl, srv6DoctorFindings, srv6RefusalFix, formerLocatorPoliciesLocked, srv6FormerLocatorFindings, codeSRv6Refused, codeSRv6FormerLocator -->
<!-- source: internal/plugins/fib/vpp/register.go -- srv6OwnershipKey, runFibVPPPlugin, runFibVPPWithOpener -->

The VPP writer exists only when VPP answers. With no vpp connector, or a GoVPP
channel that will not open, `fib-vpp` programs nothing and logs `no route is
programmed into VPP`, rather than running a no-op backend that reported every
route installed; the Connected and Reconnected events retry, and the replay
then installs every route. Meanwhile `show fib vpp` refuses with the cause
instead of answering an empty list.
<!-- source: internal/plugins/fib/vpp/register.go -- openFibVPPWriter, answerShowFibVPP -->
<!-- source: internal/plugins/fib/vpp/srv6_fallback.go -- reserveState, checkpointSRv6Fallback, beginSRv6Fallback, finishSRv6Fallback -->
<!-- source: internal/plugins/fib/vpp/backend.go -- addRichRoute, delRichRoute -->
<!-- source: internal/plugins/fib/vpp/reply_timeout.go -- errVPPMutationUncertain -->

The owner included policy installation and local binding-SID ownership in this
pass on 2026-10-04, superseding the 2026-10-02 separate-scope decision.
`TestRFC9252VPPServiceRouteEncapsulatesTowardTheSID` and lifecycle controls model
the API dependency. `TestVPPSRv6ServiceRouteProbe` exercises BGP input, installed
policy identity and captured packets through the production best-change consumer,
including Ze restart, shared policy references, replacement and withdrawal.
The native managed-VPP probe separately exercises VPP restart and tenant tables.
The subscription fixtures join their delivery callbacks before closing the
durable store, including on assertion failure.
The API model accepts the outgoing steering types constructed by Ze; an unknown
internal type is a `BUG` assertion rather than a simulated VPP reply. Actual API
dump values remain external input and keep their rejecting paths.
<!-- source: internal/plugins/fib/vpp/rfc9252_srv6_encap_red_test.go -- srModelRequest.ReceiveReply -->
<!-- source: internal/plugins/fib/vpp/srv6.go -- steerTypeForPrefix -->

<!-- source: internal/le/test/deployment/vpp_srv6_probe_integration_linux_test.go -- TestVPPSRv6ServiceRouteProbe -->
<!-- source: internal/plugins/fib/vpp/register_test.go -- TestSRv6SubscriptionResolvesCurrentWriter, TestSRv6SubscriptionWaitsForPublication -->

Primary semantics:
[RFC 9252 Section 1](https://www.rfc-editor.org/rfc/rfc9252#section-1),
[VPP steering](https://github.com/FDio/vpp/blob/stable/2502/src/vnet/srv6/sr_steering.c),
[VPP policy/encapsulation](https://github.com/FDio/vpp/blob/stable/2502/src/vnet/srv6/sr_policy_rewrite.c),
and [VPP IP API dumps and route source](https://github.com/FDio/vpp/blob/stable/2502/src/vnet/ip/ip_api.c).

## Trap

A spec's "current behavior" section ages. The SRv6 backend was recorded as
blocked on an SRv6 NLRI family that it never needed, and as missing an
encapsulation path that already existed and was already tested. Re-derive the
input-to-FIB chain from the code before you trust a written status.

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| FRR refuses an SRv6 SID Structure whose Transposition Length is above 20 for every route family, EVPN included, and withdraws the routes of that UPDATE. | https://github.com/FRRouting/frr f1ebf4328a bgpd/bgp_attr.c, https://github.com/FRRouting/frr f1ebf4328a bgpd/bgp_mplsvpn.h | verified: read the transposition check in bgp_attr.c and the constant BGP_PREFIX_SID_SRV6_MAX_FUNCTION_LENGTH_FOR_LABEL, which is 20 | 2026-12-07 |
| FRR reads the SRv6 L3 Service TLV of an EVPN Route Type 5 route, and its EVPN code holds no transposition of a SID. | https://github.com/FRRouting/frr f1ebf4328a bgpd/bgp_evpn.c bgp_evpn_type5_route_is_vpn | verified: read the function; a search of bgp_evpn.c for l3service, l2service and transpose_sid returned that one line | 2026-12-07 |
| VPP v26.06 looks an encapsulated packet up in the IPv6 table its SRv6 policy names (`fib_table`), whatever table the steered prefix is in, and refuses with -13 a policy whose table it does not hold. | https://github.com/FDio/vpp v26.06 src/vnet/srv6/sr_policy_rewrite.c sr_policy_add, https://github.com/FDio/vpp v26.06 src/vnet/srv6/sr_policy_rewrite.c egress_fib_table | verified: read from source, not run | 2026-12-21 |
| VPP v26.06 installs a steered prefix in the table the steering request names and does not check that it holds that table: the lookup of a missing table returns all ones, and the result goes to the route insertion as an index. | https://github.com/FDio/vpp v26.06 src/vnet/srv6/sr_steering.c sr_steering_policy, https://github.com/FDio/vpp v26.06 src/vnet/fib/ip4_fib.h ip4_fib_index_from_table_id | verified: read from source, not run | 2026-12-21 |
| VPP v26.06 removes the steering of a prefix in one table with `sr steer del l3 <prefix> fib-table <n>`, and needs no policy in that command. | https://github.com/FDio/vpp v26.06 src/vnet/srv6/sr_steering.c sr_steer_policy_command_fn | verified: read from source, not run | 2026-12-22 |
| VPP v26.06 answers the prefix of a steering entry as IPv4 when the first 12 octets of its address are zero, so `::/0` comes back as `0.0.0.0/0`. The traffic type in the same answer names the real family. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/srv6/sr_api.c send_sr_steering_pol_details, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ip/ip_types_api.c ip_address_encode | verified: read from source, not run | 2027-01-01 |
| The GoBGP API copies the Transposition Length and the Transposition Offset of an SRv6 SID Structure from the request as given. | https://github.com/osrg/gobgp e7967171 pkg/apiutil/attribute.go UnmarshalSubSubTLVs | verified: read the two assignments in UnmarshalSubSubTLVs | 2026-12-07 |
| Linux v7.3 looks an encapsulated SRv6 packet up by the routing rules and the packet's mark when its encapsulation names no table: with no ingress device on the output path, and with the ingress device on the input path. | https://github.com/torvalds/linux v7.3 net/ipv6/seg6_iptunnel.c seg6_output_dst_lookup, https://github.com/torvalds/linux v7.3 net/ipv6/seg6_iptunnel.c seg6_input_route, https://github.com/torvalds/linux v7.3 net/ipv6/seg6_iptunnel.c seg6_init_flowi6 | verified: read from source, not run | 2026-12-21 |
| Linux v6.12 looks every encapsulated SRv6 packet up by the routing rules and the packet's mark: with no ingress device on the output path, and with the ingress device on the input path. Its encapsulation has no table attribute. | https://github.com/torvalds/linux v6.12 net/ipv6/seg6_iptunnel.c seg6_output_core, https://github.com/torvalds/linux v6.12 net/ipv6/seg6_iptunnel.c seg6_input_core, https://github.com/torvalds/linux v6.12 net/ipv6/route.c ip6_route_input, https://github.com/torvalds/linux v6.12 include/uapi/linux/seg6_iptunnel.h SEG6_IPTUNNEL_MAX | verified: read from source, not run | 2026-12-22 |
| Linux v7.3 keeps the route it found for an encapsulated SRv6 packet in the encapsulation, per CPU, and gives it to later packets without comparing their marks. | https://github.com/torvalds/linux v7.3 net/ipv6/seg6_iptunnel.c seg6_output_core, https://github.com/torvalds/linux v7.3 net/ipv6/seg6_iptunnel.c seg6_input_core | verified: read from source, not run | 2026-12-21 |
| Linux v7.3 looks an encapsulated SRv6 packet up in one table alone, with no routing rule, when its encapsulation names that table (`SEG6_IPTUNNEL_TABLE`). It drops the packet when the table does not exist, and refuses an encapsulation that names table 0 with EINVAL. | https://github.com/torvalds/linux v7.3 net/ipv6/seg6_iptunnel.c seg6_table_lookup, https://github.com/torvalds/linux v7.3 net/ipv6/seg6_iptunnel.c seg6_output_dst_lookup, https://github.com/torvalds/linux v7.3 net/ipv6/seg6_iptunnel.c seg6_build_state, https://github.com/torvalds/linux v7.3 include/uapi/linux/seg6_iptunnel.h SEG6_IPTUNNEL_TABLE | verified: read from source, not run | 2026-12-21 |
| Linux v6.6, v6.18, v7.0, v7.1 and v7.2 define no table attribute in an SRv6 encapsulation, and v7.2 accepts an encapsulation with an attribute it does not know and ignores that attribute. | https://github.com/torvalds/linux v7.2 include/uapi/linux/seg6_iptunnel.h SEG6_IPTUNNEL_MAX, https://github.com/torvalds/linux v7.2 net/ipv6/seg6_iptunnel.c seg6_build_state, https://github.com/torvalds/linux v7.2 lib/nlattr.c __nla_validate_parse, https://github.com/torvalds/linux v7.2 include/net/netlink.h nla_parse_nested_deprecated | verified: read from source, not run | 2026-12-21 |
| The Go netlink library v1.3.1 writes no table attribute in an SRv6 encapsulation (`SEG6Encap`), and a route or an equal-cost member takes any value that implements its `Encap` interface. | https://github.com/vishvananda/netlink v1.3.1 route_linux.go SEG6Encap, https://github.com/vishvananda/netlink v1.3.1 route.go Encap | verified: read from source, not run | 2026-12-21 |
| The Go netlink library v1.3.1 reads only the segment header of an SRv6 encapsulation it lists, reports no error for any other attribute, and shows no SRv6 encapsulation of an equal-cost member. | https://github.com/vishvananda/netlink v1.3.1 route_linux.go SEG6Encap.Decode, https://github.com/vishvananda/netlink v1.3.1 route_linux.go deserializeRoute | verified: read from source, not run | 2026-12-21 |
| Linux v7.3 answers ESRCH to the delete of an IPv4 route with one next hop when the request names a gateway or a device and an SRv6 encapsulation that differs from the route's, in its segment header or in the table it names. It does not compare the encapsulations of equal-cost members. | https://github.com/torvalds/linux v7.3 net/ipv4/fib_semantics.c fib_nh_match, https://github.com/torvalds/linux v7.3 net/ipv4/fib_trie.c fib_table_delete, https://github.com/torvalds/linux v7.3 net/ipv6/seg6_iptunnel.c seg6_encap_cmp | verified: read from source, not run | 2026-12-21 |
| Linux v7.3 never compares an encapsulation when it deletes an IPv6 route: it matches the prefix, the table, and the metric, protocol, device and gateway the request names. | https://github.com/torvalds/linux v7.3 net/ipv6/route.c ip6_route_del | verified: read from source, not run | 2026-12-21 |
