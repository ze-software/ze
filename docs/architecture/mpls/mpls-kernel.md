# MPLS in the Linux Kernel FIB

Ze programs MPLS forwarding into the Linux kernel through netlink. Labeled
system-RIB routes and native label-distribution entries have separate ownership.

| Path | Producer | Kernel form |
|------|----------|-------------|
| Table-0 IP push (BGP-LU, OSPF SR, RSVP-TE ingress LSP, LDP-decorated IGP/static) | a labeled best-change entry from `sysrib`, through the rich-route path | an IP route with an `RTA_ENCAP` MPLS label stack |
| Transit swap and pop (LDP, RSVP-TE, OSPF SR, BGP EPE) | `mplsfib` forwarding entries | an `AF_MPLS` route keyed by in-label |
| Egress pop with no next hop (LDP, RSVP-TE, the OSPF SR router's own Prefix-SID) | `mplsfib` forwarding entries | an `AF_MPLS` route keyed by in-label, out of `lo` |
| RSVP bypass control push | acknowledged `mplsfib` entry with a private table (`TableID != 0`) | a mark-selected IP route with an MPLS stack |

The writer of a data plane owns all of its forwarding state, labels included.
LDP and RSVP-TE name no writer: each declares `Registration.NeedsDataPlane`,
and the engine loads the writer of the data plane `interface { backend }`
selects, `fib-kernel` for `kernel` and `fib-vpp` for `vpp`
(`appendDataPlaneWriterWithReason`). Both data-plane writers subscribe to
`(mpls-fib, entry)` and judge each entry with the one validation in
`internal/core/mplsfib` (`ValidateEntry`, `ValidateOutLabels`). `fib-dummy`
subscribes too and refuses every entry addressed to it so no label source
advertises a label nothing forwards, and each source's own doctor check reports
the refusal. The VPP form is in "Label entries on VPP" below.

<!-- source: internal/core/mplsfib/label.go -- the shared label validation -->
<!-- source: internal/plugins/fib/kernel/mplsentry.go -- the transit swap and pop entry path -->

## Decision: reuse the IP-route plumbing for the push

`processEvent` inspects the entry's labels and routes a labeled change through
the existing rich-route path, which imposes the stack as an MPLS encapsulation.
The alternative, a separate MPLS code path, was rejected: push, withdraw and
relabel then reuse the IP-route plumbing instead of duplicating it.

A push with an empty label stack is an LSP whose downstream label was
Implicit NULL, which RFC 3032 Section 2.1 says "never actually appears in the
encapsulation". On table 0 such a route is a plain IP route, and what drops the
label depends on who received it:

| Received by | Where label 3 is dropped |
|-------------|--------------------------|
| OSPF SR (`ActionPHP`), RSVP-TE | in the producer: its `locrib` path carries no label 3 |
| LDP | in `sysrib`: a binding of 3 withdraws the peer's label for the prefix |
| BGP labeled unicast | in `sysrib` `fibChange` (`imposedLabels`): the `locrib` path keeps the received stack |

BGP keeps label 3 in `locrib` because `show rib` answers the label the neighbor
sent. `fibChange` renders every entry the FIB is sent, for a live change, a
next-hop cascade, a permission change and a replay, so each FIB backend gets the
stack without label 3: on the primary, on each equal-cost member and on the
fast-reroute backup. A stack such as `100 3` is pushed as `100`. Explicit NULL
(0 for IPv4, 2 for IPv6) does travel, so it is pushed like any other label. A
stack that still holds 3 after that is a producer defect, and
`ValidateOutLabels` refuses it with that reason in two places. The system RIB's
publication check calls it first, for the primary and for each equal-cost and
backup member. A refusal there refuses the whole batch and stops the system
RIB's plugin. A FIB writer that receives such a stack refuses that one entry.

The interop scenario `bgp-labeled-implicit-null-frr` receives label 3 from FRR
and reads `show rib` and the kernel table for it
(`docs/architecture/testing/interop.md`).

On a private bypass table (`TableID != 0`), `addMPLSEntryLocked` installs a push
with an empty stack as a plain IP route via the next hop in that private table,
and a withdraw removes it the same way as a labeled private push. A swap still refuses an empty stack, because a transit with nothing to
impose programs a pop.

<!-- source: internal/plugins/fib/kernel/mplsentry.go -- addMPLSEntryLocked -->
<!-- source: internal/component/sysrib/ldp_binding.go -- imposedLabels -->
<!-- source: internal/component/sysrib/fibimport.go -- fibChange -->
<!-- source: internal/component/sysrib/route_view_output.go -- routeViewValidateOutputTarget -->
<!-- source: internal/component/sysrib/route_view_worker.go -- fail -->
<!-- test: internal/component/bgp/plugins/rib/rfc3032_implicit_null_fib_test.go TestReceivedImplicitNullReachesTheFIBUnlabeled -->
<!-- test: internal/component/sysrib/implicit_null_test.go TestSysRIBImposesNoImplicitNull, TestSysRIBGroupImposesNoImplicitNull -->

## Constraint: the pushed label carries the IP TTL

RFC 3032 Section 2.4.3: "When an IP packet is first labeled, the TTL field of
the label stack entry MUST BE set to the value of the IP TTL field." The push
encapsulation `buildMPLSEncap` writes the label stack and no
`MPLS_IPTUNNEL_TTL`, so Linux `mpls_xmit` (`net/mpls/mpls_iptunnel.c`) chooses
the TTL itself: the IP TTL while `net.mpls.ip_ttl_propagate` is 1, and
`net.mpls.default_ttl` when it is 0. The kernel's default is 1 and Ze never
writes the key, so the sysctl registration refuses 0 from config verify, a
transient `set sysctl` and a plugin default alike, with an error that names the
RFC section (`refuseMPLSTTLNoPropagate`).

That refusal covers only what Ze writes. Another program (`sysctl -w`, a boot
script) can still write 0, so fib-kernel registers the `post-config` doctor
check `mpls-ttl-propagate`, which reads the key back through `sysctl.Read`.
It asks only when the config makes the kernel FIB push labels
(`kernelcap.MPLSInUse`, the predicate the MPLS capability rows use, which is
true for `ldp { }` with no `fib { }` block on the kernel backend), so a box
with no MPLS, or one whose labels go to VPP, is never asked. A 0 is
`doctor-mpls-ttl-propagate-off`, an error that names RFC 3032 Section 2.4.3,
with the fix `sysctl -w net.mpls.ip_ttl_propagate=1`. A key it cannot read,
or a value other than 0 or 1, is `doctor-mpls-ttl-propagate-unknown`, a
warning that carries the reason: a read that fails is never taken as a pass.

<!-- source: internal/plugins/fib/kernel/nexthop_linux.go -- buildMPLSEncap -->
<!-- source: internal/core/sysctl/known_linux.go -- refuseMPLSTTLNoPropagate -->
<!-- source: internal/plugins/fib/kernel/doctor_mplsttl_linux.go -- checkMPLSTTLPropagate -->
<!-- test: internal/plugins/fib/kernel/doctor_mplsttl_linux_test.go TestCheckMPLSTTLPropagateReportsZero -->

## Constraint: strict reverse path filtering drops an egress pop

A default-table egress pop (`TableID` 0 or 254, with no next hop) is an `AF_MPLS`
route out of `lo`, so Linux puts the popped IPv4 packet back into IP receive on
`lo`. By contrast, a VRF egress `OpPop` (`TableID` in `1000..1999`, with no next
hop) resolves the single owning `*netlink.Vrf` master device (`vrf.Table ==
popTableID`, failing closed when zero or multiple VRF devices match rather than
falling back to `lo`) and installs out of that `l3mdev`, so Linux strips the
label and performs the inner IPv4/IPv6 FIB lookup directly in that VRF routing
table without re-entering through `lo`.

For default-table egress pops through `lo`, the route to the packet's source is
never through `lo`, so strict filtering (`rp_filter` 1) drops the packet
(`__fib_validate_source`, `net/ipv4/fib_frontend.c`). Linux uses the higher of
`net.ipv4.conf.all.rp_filter` and `net.ipv4.conf.lo.rp_filter`
([`LL-IPV4-CONF-ALL-WINS`](../linux-limitations.md#ll-ipv4-conf-all-wins)):

| `all` | `lo` | Filter on `lo` | Egress pop |
|-------|------|----------------|------------|
| 1 | 0 or 1 | strict | dropped |
| 0 | 1 | strict | dropped |
| 1 | 2 | loose | delivered |
| 2 | any | loose | delivered |
| 0 | 0 | off | delivered |

Loose filtering still drops a packet whose source has no route at all. A pop
toward a next hop, a VRF egress pop into a `*netlink.Vrf`, a swap and a push do
not use `lo` and lose nothing.

The firewall option `source-validation strict` writes 1 to `all`. An interface's
own `rpf-check strict` writes only that interface's key, and does not reach `lo`.

fib-kernel registers the `post-config` doctor check `mpls-egress-pop-filter`. It
asks under `kernelcap.MPLSInUse`, reads both keys through `sysctl.Read`, and
reports strict filtering as `doctor-mpls-egress-pop-filtered`. The severity is a
warning, because the predicate is also true for a router that only pushes. The
fix is `sysctl -w net.ipv4.conf.lo.rp_filter=2`: 2 is the highest value, so it
wins over `all`, and the other interfaces keep their filtering. A 0 on `lo` would
lose to a 1 on `all`. A key it cannot read, or a value other than 0, 1 or 2, is
the warning `doctor-mpls-egress-pop-filter-unknown`. Ze does not write the key:
the filter is the operator's.

<!-- source: internal/plugins/fib/kernel/mplsentry_linux.go -- resolvePopDevice, resolveVRFDevice, addMPLSSwap -->
<!-- source: internal/plugins/fib/kernel/doctor_egresspop_linux.go -- checkEgressPopFilter -->
<!-- source: internal/component/firewall/config.go -- sourceValidationKey -->
<!-- source: internal/component/iface/config_sysctl.go -- applySysctl -->
<!-- test: internal/plugins/fib/kernel/l3vpn_test.go TestKernelL3VPNPop -->
<!-- test: internal/plugins/fib/kernel/l3vpn_integration_linux_test.go TestMPLSIntegration_L3VPN -->
<!-- test: internal/plugins/fib/kernel/doctor_egresspop_linux_test.go TestCheckEgressPopFilterFollowsTheHigherValue, TestCheckEgressPopFilterReportsNoAnswer -->
<!-- test: internal/plugins/fib/kernel/doctor_egresspop_integration_linux_test.go TestMPLSIntegration_EgressPopFilterCheckAgreesWithTheKernel -->

## Constraint: the push shares the FIB with other writers

Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` (owner decision
of 2026-11-28), so `sysrib` is the single IP-table arbiter for both `fib-kernel`
and `fib-vpp` and a table-0 route is replaced only when a better route wins or
the winning route's own attributes change:

- **OSPF Segment Routing** attaches outgoing Prefix-SID labels directly onto
  OSPF's own `locrib.Path` during SPF install.
- **RSVP-TE** competes in `locrib` under `rib { distance { rsvp-te } }`
  (default `100`), carrying its label stack and `PathMTU` through `sysrib`.
- **LDP** publishes remote FEC-to-label bindings on `(mpls-fib, label-binding)`
  and `sysrib` decorates unlabeled winners whose protocol declares
  `redistevents.RegisterLDPDecoratable` (`ospf`, `isis`, `static`) when the
  resolved next hop matches the advertising LDP peer (RFC 5036 Section 3.5.7).

`(mpls-fib, entry)` carries only `AF_MPLS` transit `OpSwap`/`OpPop` entries and
RSVP-TE private-table facility-backup bypasses (`OpPush` with `TableID != 0`);
`mplsfib.ValidateEntry` refuses `OpPush` with `TableID == 0`. Table-0 IP pushes
keep `fib-kernel`'s normal non-clobber rule against foreign-protocol routes
through `processEvent` (`RouteAdd` on first install, `RouteReplace` on updates
of Ze's own route).

An `AF_MPLS` label is owned by its distribution source, not implicitly by every
Ze protocol. Its first installation uses `RouteAdd` and refuses an existing
foreign label. A replacement or withdrawal must match the recorded source.
Same-source replacement remains necessary for RSVP local repair, where the
incoming label stays fixed while its outgoing stack changes. The backend also
checks kernel ownership before replacing or deleting an installed label.

<!-- source: internal/plugins/fib/kernel/mplsentry.go -- source-owned label dispatch -->
<!-- source: internal/plugins/fib/kernel/mplsentry_linux.go -- first installation and owned replacement -->

A swap or pop toward an IPv6 link-local next hop names its outgoing link as the
zone of `Entry.NextHop`, because the entry has no interface field and the
address can repeat on every link. The zone is the Ze interface name, or an
ifindex: the kernel writer resolves the name through the interface resolver, as
it does for an IP route's interface, writes the address without its zone in
`RTA_VIA` and the link as the route's device, and refuses a link-local next hop
that carries no zone. The interface resolver answers inside the daemon only, and
a label source learns through a Go callback (`EntryBatch.Acknowledge`) that its
entry is installed. `fib-kernel` therefore declares `RunsInProcessOnly`: config
validation refuses `process separate;` for it, and `ze plugin fib-kernel` exits
1 with the `internal` endpoint to write
([registration fields](../plugin/plugin-system.md#registration-fields)).

<!-- source: internal/plugins/fib/kernel/mplsentry_linux.go -- resolveMPLSNextHop, mplsZoneIndex -->
<!-- source: internal/plugins/fib/kernel/register.go -- init, runFIBKernelPlugin -->
<!-- source: internal/core/mplsfib/events.go -- EntryBatch.Acknowledge -->
<!-- test: internal/plugins/fib/kernel/register_external_test.go TestFIBKernelRunsInProcessOnly, TestFIBKernelEngineRefusesASeparateProcess -->

`mplsfib.Apply` waits for the data plane's writer to accept the batch
synchronously. Publishing a batch without an accepting writer is an error, as
is a rejected kernel or VPP operation. Callers must not advertise forwarding
that the writer refused.

For L3VPN PE customer VRFs, `bgp-rib` allocates one distinct MPLS VPN label per
`(VRF table, AF)` (`"0.0.0.0/0"` for IPv4 and `"::/0"` for IPv6) from the
partitioned range `100000..1048575` under `mplsfib.SourceL3VPN` (`6`), so Linux
`l3mdev` and VPP DEAG `OpPop` (which binds `mr_eos_proto` from `e.FEC`) share
one control-plane allocator. Both in-process and forked `bgp-rib` deployments
install, replay on `(mpls-fib, replay-request)`, and retire those `OpPop`
entries synchronously through `ze-plugin:mpls-fib-apply` (`mpls-fib:entry`),
skipping `EEXIST` collisions up to a bounded retry count and raising
`doctor-bgp-l3vpn-label` on exhaustion or writer refusal without holding
allocator locks across RPCs.

<!-- source: internal/core/mplsfib/events.go -- SourceL3VPN -->
<!-- source: pkg/plugin/rpc/mplsfib.go -- MethodMPLSFIBApply, MPLSFIBEntry -->
<!-- source: pkg/plugin/sdk/mplsfib.go -- ApplyMPLSEntries, ApplyMPLSReplayEntries, RemoveMPLSLabelSource -->
<!-- source: internal/component/plugin/server/dispatch_mpls.go -- opMPLSFIBApply -->
<!-- source: internal/component/bgp/plugins/rib/rib_l3vpn_label.go -- l3vpnLabelAllocator, EnsureVRFLabels, HandleReplayRequest, ReleaseVRFLabels, ReleaseAllLabels -->
<!-- source: internal/component/bgp/plugins/rib/rib_l3vpn_doctor.go -- codeDoctorBGPL3VPNLabel, l3vpnLabelConfigDoctorCheck -->
<!-- test: internal/component/plugin/server/dispatch_mpls_test.go TestMPLSFIBApplyRPCAcknowledgedInProcessAndForked -->
<!-- test: internal/component/bgp/plugins/rib/rib_l3vpn_label_test.go TestL3VPNLabelAllocatorCollisionAndReplay -->

A writer that opens late holds none of the entries: VPP connects after LDP has
already programmed its egress pops or reconnects after losing its FIB, or a
reload starts `fib-kernel` or `fib-dummy` while label sources already run. Such
a writer emits `(mpls-fib, replay-request)` with a token from
`mplsfib.NewReplayToken`, and LDP, RSVP-TE, OSPF Segment Routing and BGP EPE
answer with `mplsfib.ApplyReplay`, re-applying every entry they want installed
in a batch tagged with that token (RSVP-TE wants no entry whose reservation it
rejected and applies a refused one again at the reservation's next refresh).
Only the writer that holds the token consumes and acknowledges a tagged batch
(`EntryBatch.Addresses`); any other writer ignores a batch tagged with another
writer's token, so it never re-installs what it already holds. After a reload
stops a displaced `ProgramsFIB` writer, `stopCollectedProcesses` emits
`(mpls-fib, writer-stopped)`, and each remaining data-plane writer
(`fib-kernel`, `fib-vpp`) emits one more targeted `(mpls-fib, replay-request)`
with its own token so live adds that met the stopping writer's refusal during
the reload window clear and settle.

`mplsfib.RemoveLabelSource` retires the native owner's retained `AF_MPLS`
swap/pop labels for one source. A replacement producer can use it even when its
own label list was lost. The operation uses the same synchronous acknowledgment
as an entry batch: no accepting owner is an error, and every failed deletion
keeps its source claim for a later retry. Successfully removed labels stay
removed; other sources and prefix-keyed push contexts are not swept. A producer
must complete this cleanup before reassigning its retained labels to new peers.

`TestMPLSIntegration_SourceResetRetainsFailedDeletes` exercises partial cleanup
against a live kernel, preserves a foreign replacement and another source's
forwarding, and refuses label reuse until a successful cleanup retry.

RSVP bypass push entries use private tables in the `0x5a000000/0xffff0000`
packet-mark namespace. An exact-mark selector chooses the table; an unreachable
guard prevents a missing context from falling through to ordinary IP routing.
The owner acknowledges a context only after its route and selector are usable.
Each context is withdrawn independently, and shutdown removes private routes
and selectors regardless of the ordinary `flush-on-stop` setting.
The two fixed namespace guards remain for the network namespace's lifetime and
are reused on owner restart. Plugin shutdown is concurrent: removing the guards
would let a sender that already resolved its bypass race route deletion and
escape through the ordinary FIB. These guards reserve the mark namespace; they
do not retain any bypass route or exact-mark selector.

The selector is at priority 1010 and the guard at 1011, on every router, in
[the one table of rule priorities](../policyroute/policy-routing.md#one-table-of-rule-priorities).
They sit after the l3mdev rule and after both places of the local rule, so
`ensureMPLSSelector` accepts those with any protocol: a local rule at 0 or at 1001 that has
no selector (`iprule.Local.Is`), and the l3mdev rule at 1000. It
refuses the context when any other rule up to 1011 can match the packets of the bypass,
and the error names the priority of that rule. A rule behind 1011 stops it too when it
asks for the mark of the bypass or leads to its private table. A guard that an older Ze left at 2 is not
looked for: it needs a reboot, or the two commands of
[the guide](../../guide/policy-routing.md#routing-rule-priorities).

<!-- source: internal/core/mplsfib/events.go -- Apply -->
<!-- source: internal/plugins/fib/kernel/mplscontext_linux.go -- context installation, rollback and cleanup, ensureMPLSSelector, checkMPLSSelectorRules -->
<!-- test: internal/plugins/fib/kernel/mplsrules_linux_test.go TestMPLSRulesStayInPlace, TestMPLSConflictCheckPassesLayoutRules -->

## Constraint: a labeled path must be non-comparable

The unified Loc-RIB `Path` is a value type. Adding the label slice made it
non-comparable, so best-path change detection uses `Equal` rather than `!=`. That
`Equal` must compare labels: without it a relabel to the same next hop is
silently suppressed and the kernel keeps the old stack.

## Path MTU and label overhead

`mplsfib.Entry.PathMTU` carries the downstream frame payload budget, including
labels. A zero value leaves the output device MTU as the bound. The forwarding
owner writes a nonzero value as `RTA_METRICS/RTAX_MTU` on IP push routes, and on
`AF_MPLS` transit routes (swap, pop and facility backup) when the kernel accepts
the attribute there; a replacement updates the metric with the labels and next
hop. Private push contexts use the same field and retain their
acknowledgement and mark-guard lifecycle.

For an outgoing stack of N bytes, the inner datagram limit is the smaller of
the downstream frame budget and output device MTU, minus N. There is no
additional configured initially-labeled datagram cap. Transit counts retained
labels as well as newly imposed labels, so the forwarding owner cannot
subtract the overhead when it installs the route.

Linux already fragments IPv4 before MPLS LWT encapsulation and subtracts LWT
headroom from the IP MTU. Ze passes the frame budget unchanged to preserve
that accounting. The runtime patch also makes forwarded IPv6 honour the
route metric, bounds the metric by the current device MTU, and preserves the
explicit LSP bound when a local socket probes PMTU. IPv6 errors report the
resulting inner limit even when label overhead takes it below 1280.
If the resulting IPv4 limit cannot hold the packet's actual header and an
eight-byte fragment payload, fragmentation returns `EMSGSIZE`. This check
precedes subtraction and rounding, so small physical MTUs and IP options
cannot produce an underflow or an endless stream of empty fragments.

Upstream `mpls_forward` drops an oversized labeled frame without fragmenting it
or sending ICMP (Linux limitation `LL-MPLS-FORWARD-NO-PMTU`,
`docs/architecture/linux-limitations.md`). The runtime kernel applies
`deploy/kernel/runtime/patches/0002-mpls-ip-mtu.patch` through the existing patch
series. Its native transit path uses the complete constructed label stack,
fragments DF-clear IPv4 with the kernel's IP fragment helpers, and sends
each fragment through the original MPLS next hop. DF-set IPv4 produces ICMP
Destination Unreachable code 4, and IPv6 produces Packet Too Big, with the
inner datagram limit in the MTU field. The normal ICMP senders retain their
error suppression, source selection and return-route policy. IPv4 transit
supplies an input-route context; the ICMP sender performs the return lookup
with its reflected mark and ICMP protocol. No preliminary ordinary-IP lookup
can veto a policy-selected return route.

Transit fragmentation preserves the original IPv4 options in the first
fragment. Later fragments omit options whose copy bit is clear. Validation
must not consume Record Route or Timestamp slots without filling them.
For DF-set errors, option processing uses the attached input-route context
before the normal ICMP sender builds its reply.

`CONFIG_MPLS_IP_MTU` identifies the patched capability in the runtime kernel
requirements. An upstream host kernel that can install MPLS routes is
insufficient evidence for this behaviour.

### On a kernel without the patch

Upstream Linux refuses `RTA_METRICS` on an `AF_MPLS` route
(`LL-MPLS-FORWARD-NO-PMTU`). Sending the path MTU there would fail every RSVP-TE
transit install whose PATH carried an ADSPEC, so no transit LSP would come up.

Before its first transit route that has a path MTU, the forwarding owner asks
the kernel once (`kernelcap.MPLSIPMTUInThisNamespace`), in its own network
namespace, whose label space it has already sized. The probe sends two `RTM_NEWROUTE`
requests for label 16 with `NLM_F_EXCL` and no `NLM_F_CREATE`, which can only
fail and so change nothing: a control without the metric, then the same request
carrying `RTAX_MTU`. The control must reach the label lookup (`ENOENT` or
`EEXIST`). The metric request reaching it as well means the patched kernel;
`EINVAL` on the metric alone means a stock kernel. Any other answer, including
`EPERM` without `CAP_NET_ADMIN` or an empty label space, is "cannot determine".

Only a "present" answer puts the MTU on transit routes. On any other answer the
swap and pop routes install without it, the LSP comes up and forwards, and the
kernel bounds labeled frames by the outgoing device MTU alone: an oversized
frame is dropped instead of fragmented or answered with ICMP Fragmentation
Needed or Packet Too Big. Push routes keep their metric, because IP routes
accept it on every kernel. The forwarding owner logs the answer once, as a
warning when enforcement is lost. `ze doctor` reports the same probe as the
`mpls-transit-mtu` kernel capability when RSVP-TE runs on the kernel FIB:
`doctor-mpls-transit-mtu-unenforced` for a stock kernel and
`doctor-mpls-transit-mtu-unknown` when it could not ask, both warnings that never
refuse a start. Ze's appliance kernel carries the patch and keeps full
enforcement.

The capability asks the same question from a network namespace of its own
(`kernelcap.MPLSIPMTU`), because the reader's namespace may hold no label space:
every new namespace starts with `net.mpls.platform_labels` at 0, so a Docker
container, or a host where ze has not yet programmed a label, cannot address
label 16. The probe unshares a throwaway network namespace on a locked thread,
sets the label space there to 17, makes a private writable copy of `/proc/sys`
in a mount namespace of its own (Docker mounts it read-only), and asks. Both
namespaces die with the thread, so the caller's label space is never changed.
This needs `CAP_SYS_ADMIN` as well as `CAP_NET_ADMIN`, which is why the
forwarding owner, running without `CAP_SYS_ADMIN`, asks in its own namespace
instead. A container under Docker's `docker-default` AppArmor profile, which
denies `mount` and writes under `/proc/sys/net`, cannot make the copy or size
the label space, and the row reads `denied`, naming the profile and the grant
(`docs/architecture/doctor-and-health-checks.md`). Ze's `ze-kernel-probe`
profile grants the private `/proc/sys` mounts and the exact sysctl writes that
Ze's namespace probes need (MPLS `platform_labels` and the three SRv6 forwarding
sysctls). The Docker kernel check runs its probe under it.

A push metric is also a hazard on an older kernel. A forwarded IPv4 packet on a
push route is bounded by `ip_dst_mtu_maybe_forward`: `RTAX_MTU` minus the
lwtunnel label headroom. With path MTU 68 and eleven labels that leaves 24
bytes, so a 68-byte DF-clear datagram enters `ip_do_fragment` with four bytes of
data space after its 20-byte header. `ip_frag_next` caps each fragment at four
bytes and, because that is less than what remains, rounds it down to a multiple
of eight: zero. The remaining length never shrinks, and the loop sends empty
fragments through `mpls_xmit` forever, in the softirq that the sending thread
runs. That thread never returns to user space to take a signal, and the host
needs a reboot. Linux 7.3 refuses that case: `ip_do_fragment` returns
`EMSGSIZE` when the MTU cannot hold the header and one fragment
(`docs/architecture/linux-limitations.md`, "Considered and left out"). A host
kernel without that check still loops, so the floor below stays.

Ze therefore never produces a nonzero path MTU below
`mplsfib.PathMTUMinimum`: RFC 791's 68-octet IPv4 minimum (a 60-octet header
and one 8-octet fragment) plus four octets for each entry of the deepest label
stack the forwarding owner installs (`mplsfib.MaxLabelStack`, 16), which is 132.
A floor-sized frame under any stack Ze can push still leaves fragmentation a
whole header and eight data octets. RSVP-TE applies it where a peer's value
enters: a PATH whose composed ADSPEC MTU, bounded by the outgoing link, is under
the floor is answered with a PathErr (Error Code 21, Bad Adspec value) and is
neither stored nor forwarded, and a RESV whose M would put the push or swap
metric under it gets a ResvErr (Error Code 21, Bad Flowspec value). An ingress
whose outgoing link MTU is under the floor does not originate the PATH. The value is
refused rather than raised to the floor, because a larger MTU would claim frames
the path cannot carry. IPv6 needs no floor of its own here: a router never
fragments IPv6, so an oversized IPv6 datagram is answered with Packet Too Big.

<!-- source: internal/component/kernelcap/probe_linux.go -- MPLSIPMTU, MPLSIPMTUInThisNamespace, classifyMPLSIPMTU -->
<!-- source: internal/component/kernelcap/namespace_linux.go -- InThrowawayNetworkNamespace -->
<!-- source: internal/component/kernelcap/apparmor.go -- ProbeAppArmorProfile, probeSysctlKeepPaths -->
<!-- source: internal/plugins/fib/kernel/mplsentry_linux.go -- transitRouteMTU, askTransitMTU -->
<!-- source: internal/plugins/fib/kernel/kernelcap_linux.go -- transitMTUCapability -->
<!-- source: internal/core/mplsfib/events.go -- Entry.PathMTU -->
<!-- source: internal/core/mplsfib/pathmtu.go -- PathMTUMinimum, MaxLabelStack -->
<!-- source: internal/plugins/rsvpte/mtu.go -- pathMTUBelowFloor, onwardPathMTU -->
<!-- source: internal/plugins/fib/kernel/nexthop_linux.go -- buildRichRoute -->
<!-- source: deploy/kernel/runtime/patches/0002-mpls-ip-mtu.patch -- native IP MTU enforcement -->

`TestMPLSIntegration_PathMTU` installs entries through `mplsfib.Apply` and
injects packets over a veth pair. It checks push and transit, exact-fit
IPv4/IPv6 datagrams, complete fragment reassembly, and both ICMP errors with
their MTU, quotation and checksum. Its downstream-path and local-link cases
make different bounds decisive; the transit case retains an inner label.
IPv4 errors must also traverse an ICMP-only routing rule and honour inbound
source-address policy over a conflicting preferred source.
`TestMPLSIntegration_FragmentProgress` follows packets with unusable fragment
budgets with a forwarded marker on the same veth queue, covering rounding to
zero, physical-link underflow and the maximum IPv4 option header.
The carrier must run inside a guest booted with the rebuilt runtime kernel.
Rounding to zero and the option header livelock a stock kernel as described
above, so this test runs only when the probe answers "present", and
skips on "absent" or "unknown" with the answer in the skip message. The other
patch-only cases skip only on "absent": they fragment at budgets of 1280 bytes
and above, which always leave a whole fragment quantum.
Both gates ask `kernelcap.MPLSIPMTUInThisNamespace` in the test's own network
namespace, after its label space is sized, never `kernelcap.MPLSIPMTU`: the
throwaway-namespace probe binds `/proc/sys`, which a user namespace refuses,
so inside `userns.Enter` it answers "unknown", and the patch-only cases then
ran and failed on the hosted runner's stock kernel (evidence-nightly run
41298258262). `TestMPLSIntegration_PatchGateAnswersInAUserNamespace` pins the
gate to a "present" or "absent" answer there.
A capability skip leaves the behaviour unverified.

Evidence, 2026-10-08: `./le test qemu run` booted the runtime kernel
(`tmp/kernel/build/vmlinuz`, `uname -r` 7.2.0, `CONFIG_MPLS_IP_MTU=y`) and ran
`go test -tags integration -run TestMPLSIntegration ./internal/plugins/fib/kernel/`
in the guest. The probe answered "present" and the transit routes carried MTU
1400. `TestMPLSIntegration_PathMTU` (all four cases),
`TestMPLSIntegration_FragmentProgress` (all three),
`TestMPLSIntegration_TransitIPv4Options` (both) and
`TestMPLSIntegration_TransitPathMTUFollowsTheProbe` passed with no skip.
`TestMPLSIntegration_EgressPopNoNextHop` failed in the same run, which is
recorded in `plan/journal/kernel-refuses-what-the-installer-sends.md`.
`TestMPLSIntegration_TransitPathMTUFollowsTheProbe` runs on any kernel: it
installs a transit swap and pop carrying a path MTU, requires the probe to
answer, checks each route carries the MTU exactly when the answer is "present",
and forwards a frame through the swap.
`TestMPLSIntegration_TransitIPv4Options` checks Record Route and Timestamp
slots across exact-fit forwarding, first-fragment preservation, later-fragment
omission and DF-set ICMP quotation.

<!-- source: internal/plugins/fib/kernel/rfc3209_mplsmtu_integration_linux_test.go -- TestMPLSIntegration_PathMTU, mplsIPMTUGateProbe -->
<!-- source: internal/plugins/fib/kernel/mplstransitmtu_integration_linux_test.go -- TestMPLSIntegration_TransitPathMTUFollowsTheProbe -->

## Label entries on VPP

`fib-vpp` is the label writer of the VPP data plane. Its `(mpls-fib, entry)`
subscription lives as long as the plugin, so while it holds no VPP writer
(VPP unreachable, channel refused) it acknowledges every batch with an error
naming the cause, and `Apply` fails. It programs MPLS table 0, the label space
every MPLS-enabled VPP interface looks up, never `fib.vpp.table-id`, which is
an IP table. It creates table 0 with `MplsTableAddDel` before its first label
route and never deletes it.

One swap or pop entry becomes two VPP routes, one per value of the S bit
(RFC 3032 Section 2.1), because VPP keys a label route on its end-of-stack bit:

| Entry | S=1 route | S=0 route |
|-------|-----------|-----------|
| Swap via next hop N | payload of N's family, path via N imposing the whole stack | payload MPLS, the same path |
| Pop via next hop N (penultimate hop) | payload of N's family, path via N with the single label Implicit NULL (3), which VPP reads as a pop | payload MPLS, the same path |
| Pop, no next hop (egress, default `TableID == 0`) | payload of the FEC's family, a lookup in IP table `fib.vpp.table-id` | payload MPLS, a lookup in MPLS table 0 |
| Pop, no next hop (VRF DEAG, `TableID` in `1000..1999` or `254`) | payload of the FEC's family, a DEAG lookup in `vppTableOf(e.TableID, srv6TableID)` (`FibPath.TableID` preserved via `hasIPTable: true`) | payload MPLS, a lookup in MPLS table 0 |
| Pop with neither next hop nor FEC | refused, naming RFC 3032 Section 2.2 | refused |

For a swap or penultimate pop naming a next hop `N`,
`govppMPLSBackend.addLabelRoutes` resolves `N` in the IP table selected below
(`r.ipTableID`) via `IPRouteLookupV2` (`resolveNextHopSwIfIndex`): when VPP
holds a normal unlabeled path with an outgoing interface (`FIB_API_PATH_TYPE_NORMAL`,
`NLabels == 0`), it sends an attached next-hop (`sw_if_index`, `TableID` 0) so
VPP stacks MPLS label imposition directly onto the `VNET_LINK_MPLS` adjacency
instead of leaving recursive MPLS label stacks unresolved (`dpo-drop mpls`) over
plain IP neighbor/interface routes. When no attached normal path exists (such
as recursive LSP-over-LSP resolution, an egress pop with no next hop, or a VRF
DEAG lookup), the label path carries `sw_if_index` ~0 (no interface: VPP treats
any other value as an attached next hop on that interface, and 0 is `local0`)
and names the IP table `fib.vpp.table-id` selects (or `vppTableOf(e.TableID,
f.srv6TableID)` when `e.TableID != 0`, preserved via `hasIPTable: true`).
<!-- source: internal/plugins/fib/vpp/mpls.go -- govppMPLSBackend.addLabelRoutes, govppMPLSBackend.resolveNextHopSwIfIndex, labelPath -->
<!-- test: internal/plugins/fib/vpp/tables_test.go TestVPPLabelSwapPathNamesMainTable -->
<!-- test: internal/plugins/fib/vpp/l3vpn_test.go TestVPPL3VPNLabelRoute -->
<!-- test: internal/plugins/fib/vpp/rfc3032_mplsentry_test.go TestFibVPPLabelSwapResolvesAttachedInterface -->
Every imposed label is uniform mode, so VPP copies the TTL rather than writing
a fixed one; the labeled best-change push uses uniform mode too. In VPP v26.06
the uniform disposition is inserted only for attached-next-hop and lookup
(DEAG) paths, so an egress pop (and any directly connected penultimate pop
promoted via `resolveNextHopSwIfIndex`) copies the TTL back, while an
unresolved recursive pop via a bare next hop pops without copying it.

VPP has no per-route MTU, so neither a label entry's `PathMTU` on
`(mpls-fib, entry)` nor a labeled ingress route's `BestChangeEntry.PathMTU`
on `(system-rib, best-change)` (for example an RSVP-TE ingress LSP) is
installed: both share one once-per-writer warning and one
`doctor-fib-vpp-mpls-path-mtu` finding in `fib-vpp-label-entries` stating
that labeled frames are bounded by the interface MTU alone. Discard routes
clear `PathMTU` in `vppChangeOf` alongside labels and SRv6 SIDs so they raise
no warning. A push entry with a private table (an RSVP-TE facility-backup
control context selected by packet mark) has no VPP form and is refused with
an error naming the table. Alongside `fib-vpp`'s runtime refusal of
nonzero-`TableID` `OpPush` entries (`applyLabelEntryLocked`), `rsvp-te bypass`
carries `ze:backend "kernel"` on `list bypass` so it is refused earlier at
validate, commit, reload, and `ze doctor` (`doctor-dataplane-mismatch`), hidden
in VPP CLI completion, and excluded alone under `LoadConfigForStart` while
`tunnel/fast-reroute` remains accepted on `vpp`.
<!-- source: internal/plugins/fib/vpp/mplsentry.go -- applyLabelEntryLocked, warnPathMTULocked -->
<!-- source: internal/plugins/fib/vpp/fibvpp.go -- applyChange, processMPLSChange -->
<!-- source: internal/plugins/fib/vpp/tables.go -- vppChangeOf -->
<!-- source: internal/plugins/rsvpte/yang/ze-rsvp-te-conf.yang -- list bypass -->

### Label routes a previous run left in VPP

A VPP that runs on without Ze keeps its FIB, and `fib-vpp` does not flush on stop, so the
label routes a previous writer installed in MPLS table 0 survive a Ze restart
and keep forwarding while no source remembers them. A new writer removes them
with fib-kernel's stale-mark-then-sweep (`startupSweep`, `sweepInstance`) applied
to the label table:

1. When it opens on `vpp/connected` or `vpp/reconnected`, after creating table
   0 and before asking for replay, the writer declares a long read around
   `MplsRouteDump` and records every unicast route whose in-label is not
   reserved (RFC 3032 Section 6 reserves 0 to 15, and VPP installs its own
   entries for them). On `vpp/adopted` (Form 1 reconnect with live VPP intact),
   it issues **no** `MplsRouteDump`; instead `markStaleLabelsFromRetiredLocked`
   seeds stale marks directly from the retired writer's live label positions.
2. The sources re-apply what they want (`requestLabelReplay`). An in-label a
   source installs, from the replay or otherwise, is the source's from then on,
   and the sweep never touches it.
3. After it swept the IP routes of the last network instance, the writer removes
   each recorded route, at its own stack position, that no source re-claimed. That
   is 30 seconds (`labelSweepDelay`) after the writer started when BGP defers its
   route selection in no instance and the system RIB has answered the writer's
   first replay request, and later otherwise
   (`docs/architecture/fib/README.md`, "One stale sweep for each network
   instance"). A leftover label can carry traffic into an instance that still
   waits, and its VPP entry names no instance.
<!-- source: internal/plugins/fib/vpp/mplsstale.go -- markStaleLabelsFromRetiredLocked -->
<!-- test: internal/plugins/fib/vpp/mplsstale_test.go TestAdoptedSweepsLabelWithdrawnWhileFenced -->

VPP carries no owner mark on a label route, so every unreserved unicast label
route in table 0 counts as Ze's: `fib-vpp` is the only writer of MPLS table 0
on the VPP Ze supervises. The sweep reads table 0 only. A push is a labeled IP
route, not a label route: it is installed under fib-vpp's own VPP FIB source
like every other IP route fib-vpp installs, and the stale IP route sweep
removes one a previous run left
(`docs/architecture/fib/fib-vpp-route-ownership.md`).

A route that VPP refuses to remove or does not answer for, a route the sweep did
not reach because the connection to VPP was gone, and a table 0 that could not be
read are reported by the runtime doctor check below, which a successful re-claim of
the in-label clears.

### The drift check of label entries on VPP

`show system drift` lists the label routes of VPP under the subsystem `fib-vpp`, with the
IP routes and the pushes. The check reads MPLS table 0 and compares it with what
`sendLabelRoute` recorded when VPP acknowledged each route. Each stack position is judged
alone, so a label that lost only one of its two routes is reported, as
`label <n> eos <0 or 1>`. An unreserved unicast label route that Ze did not send is
`extra`, because `fib-vpp` is the only writer of table 0.

| Entry | Compared |
|-------|----------|
| Swap or penultimate pop, both positions | gateway, interface or the table the gateway is looked up in, labels |
| Egress pop, S=1 | payload protocol, and the IP table, VPP table 0 included |
| Egress pop, S=0 | that the next label is looked up in MPLS table 0 |

Ze sends the single label Implicit NULL for each pop. VPP gives it back for a penultimate
pop and no label for an egress pop, so the check reads it as no label on both sides.

The reserved labels 0 to 15 are VPP's own. A leftover of a previous run, and one VPP would
not remove, are left out: the doctor check below reports them. The rest of the check,
its cost for forwarding included, is in
[fib-vpp-route-ownership.md](../fib/fib-vpp-route-ownership.md#the-drift-check).
<!-- source: internal/plugins/fib/vpp/mpls.go -- sendLabelRoute, dumpLabelTable -->
<!-- source: internal/plugins/fib/vpp/drift.go -- compareWithVPP -->
<!-- source: internal/plugins/fib/vpp/drift_record.go -- routeForm, appendPath -->
<!-- test: internal/plugins/fib/vpp/drift_test.go TestFibVPPIPAndMPLSDrift, TestFibVPPDriftLeavesOutWhatIsReportedElsewhere -->
<!-- test: internal/plugins/fib/vpp/drift_deployment_integration_linux_test.go TestVPPDriftDeployment -->

### Label routes a previous run left in the kernel

Linux keeps protocol-250 `AF_MPLS` entries when `fib-kernel` stops with
`flush-on-stop false` (or crashes), and `rtm_protocol` 250 does not record
which Ze label source (LDP, RSVP-TE, OSPF-SR, BGP-EPE) owns each incoming
label. `fib-kernel` therefore persists each in-label's source ID in bucketed
daemon state keys under `meta/fib-kernel/label-owner/in-label/{bucket}`
(`bucket = inLabel / 256`, at most 4096 buckets for 20-bit labels, fitting
within the SDK's 4096-key list bound and 1 MiB value bound) and runs the same
stale-mark-then-sweep lifecycle on `AF_MPLS`:

1. **Three-pass batching and store resilience.** Under `f.mu` before
   acknowledging a batch, `handleMPLSEntry` saves every bucket for fresh
   `OpSwap`/`OpPop` adds in Pass 1 (at most one write per bucket) before
   Pass 2 writes to the kernel; Pass 3 writes once each bucket whose ownership
   changed after Pass 2 (dropping refused adds and successful deletes, and
   removing empty bucket keys). On the first store error or timeout (5-second
   SDK bound), store calls stop for that batch, remaining touched buckets are
   marked dirty, `fib-label-owner-unsaved` is raised, and kernel writes and
   acknowledgement proceed; dirty buckets are retried on the next batch and at
   stop (whatever `flush-on-stop` says), clearing the warning once all succeed.
2. **Open listing and reconcile.** `startupSweep` lists protocol-250 `AF_MPLS`
   in-labels (`listZeMPLSSwaps` through `mplsListBackend`, beside
   `mplsBackend`), loads the saved buckets via SDK `StateKeys` (called from
   `OnStarted` onward), attaches each saved source to matching listed in-labels
   in `f.staleMPLS`, and drops unlisted saved entries from the store (writing
   each changed bucket once, with zero kernel writes). A kernel with no
   `AF_MPLS` table counts as an empty one here. If the kernel listing
   itself fails, reconcile is skipped so saved owners are kept intact. Any
   failed listing, unreadable/corrupt bucket, or unattributed leftover in-label
   is reported under `doctor-fib-sweep-incomplete` with the exact
   `ip -f mpls route del <label>` fix.
3. **Saved-source reclaim and refusal.** A leftover in-label whose saved source
   matches is replaced in place (`addMPLSSwap(..., replace=true)`, with
   `mplsSwapOwned` rechecking kernel protocol ownership) and moved to
   `f.mplsSwaps`; removal and `ActionRemoveLabelSource` treat attributed stale
   in-labels of that source as its own. Another source's add is refused with
   `EEXIST` without touching the kernel and records that a post-sweep replay is
   owed. An unattributed leftover is refused with `EEXIST` naming
   `doctor-fib-sweep-incomplete` without touching the kernel.
4. **Sweep and post-sweep replay.** `OnStarted` starts `waitAndSweepStale`
   whenever either IP stale routes or `f.staleMPLS` is non-empty. It sweeps the
   IP routes of each network instance when that instance is due, and the labels
   once, in `sweepShared`, after the last instance: a leftover in-label can carry
   traffic into an instance BGP has not finished with, and its kernel entry names
   no instance. There `sweepStaleMPLSLocked` deletes every remaining attributed
   stale in-label via `delMPLSSwap` (leaving any entry taken over by another
   kernel protocol untouched via `mplsSwapOwned`, and leaving unattributed
   in-labels untouched), forgets removed entries in Pass 3, and reports failed
   deletes under `doctor-fib-sweep-incomplete` with the
   `ip -f mpls route del <label>` fix. After `sweepShared` releases `f.mu`, if a
   live add was refused over an attributed leftover, `waitAndSweepStale` calls
   `emitLabelReplayRequest` once outside `f.mu`.
5. **Stop flush.** When `flush-on-stop` is true, `flushRoutes` deletes every
   live `f.mplsSwaps` entry and every attributed stale in-label via
   `delMPLSSwap`, forgets removed entries in Pass 3, leaves unattributed stale
   in-labels untouched, and counts unattributed entries and failed deletes in
   `doctor-fib-flush-incomplete` with the `ip -f mpls route del <label>` fix.
   When `flush-on-stop` is false, `fib-kernel` removes no IP route and no
   `AF_MPLS` entry and flushes any dirty store buckets once.

<!-- source: internal/plugins/fib/kernel/mplsowner.go -- labelOwnerStateStore, writeLabelBucketsLocked, flushLabelBucketsLocked, flushDirtyLabelOwnerBuckets -->
<!-- source: internal/plugins/fib/kernel/mplsstale.go -- mplsListBackend, startupMPLSSweep, sweepStaleMPLSLocked, emitPostSweepLabelReplay, flushMPLSLocked -->
<!-- source: internal/plugins/fib/kernel/mplsentry_linux.go -- listZeMPLSSwaps -->
<!-- source: internal/plugins/fib/kernel/register.go -- labelOwnerStateKey -->

### The drift check of the kernel's label entries

The `fib-kernel` drift check (`show system drift`) compares the swap and pop
entries Ze installed with the protocol-250 `AF_MPLS` routes the kernel lists,
after the IP routes of the same check. `f.mplsSwaps` keeps, for each in-label, the
source that owns it and what the kernel was last asked to do. A write the kernel
refused changes neither. A finding names `mpls label <in-label>` and is `missing`,
`extra` or `mismatch`. A mismatch lists the fields that differ in `detail`:

| Field | What Ze asked for | What the kernel lists |
|-------|-------------------|-----------------------|
| `out-labels` | the outgoing stack, empty for a pop | `RTA_NEWDST`, absent for a pop |
| `next-hop` | the next hop without its zone | `RTA_VIA` |
| `interface` | the zone of the next hop, when it has one | `RTA_OIF` |
| `pop-table` | the table of a pop with no next hop | the table of the device in `RTA_OIF`: the main table for `lo`, its own for a VRF device |
| `next-hop-count` | one next hop | `RTA_MULTIPATH`, which Ze never writes |

These are not compared, because a difference there is not drift:

- the device of a next hop with no zone, which the kernel chose
- the path MTU, which a stock kernel refuses and Ze then leaves out
- whether the kernel marks the next hop down
- a device that is no longer listed, and a zone that names no link any more

Three rules keep the check from reporting a healthy router:

- **Leftovers of a previous run are not `extra`.** An in-label in `f.staleMPLS` has
  its own report, `doctor-fib-sweep-incomplete`, or goes with the sweep. The same
  holds for an IP route in `f.staleRoutes` until a protocol announces it again or the
  sweep removes it. A route the kernel refused to remove stays there.
- **A change during the read is left to the next check.** The kernel is read without
  `f.mu`. An entry written or withdrawn since the check started is dropped. When
  anything was written in that time, the kernel is asked once more before an entry
  nobody wants is reported. The IP routes follow the same rule. A commit can be that
  change, because the check runs beside the other callbacks of the plugin. A commit of
  `fib kernel` does not wait for it. A commit that removes a network instance can wait
  for the listing that runs, because both use one netlink socket. The routes of a network instance that the commit retires leave
  `f.installed`, and the ones a rollback installs again get a new epoch. A removal of the
  plugin waits for the listing that runs, and the check starts no other one.
- **No MPLS in the kernel is not an empty table.** The listing answers
  `errMPLSNotSupported` when the kernel refuses the family, or lists nothing while
  `net.mpls.platform_labels` is absent. With no label entry wanted, the result of
  the IP routes stands. With one wanted, the status is `unavailable`. A listing
  that failed for another reason is `error` with its cause. In both cases the
  report still carries the findings of the IP routes.

The 64 findings of a report cover routes and labels together, routes first, and
`checked` and `drifted` count both.

#### The labels of a push

A push is an IP route, so the IP half of the check compares its labels, with its next
hop and metric. Each side is written as one text, the gateway of each path and the
labels pushed on it, such as `192.0.2.1 push 16001/24001; 192.0.2.2 push 16002`. Two
texts that differ are one `mismatch`, with the wanted text in `expected` and the
kernel's in `actual`. A label where Ze wants none counts, and so does a label that is
gone.

| Form | Where the kernel's side is read |
|------|---------------------------------|
| One path | `RTA_ENCAP`, and `RTA_GATEWAY` or, for a next hop of the other address family, `RTA_VIA` |
| Several paths, as a group of nexthop objects | the objects themselves, because the route names no gateway and no label when `net.ipv4.nexthop_compat_mode` is 0 |
| Several paths without objects, which another program wrote | `RTA_MULTIPATH` |

What Ze leaves out of the request is not expected back: the labels of a discard route
and of a route with a Service SID, its gateway for a discard route, and a fast-reroute
backup. Implicit NULL is gone before the route reaches the writer. These are not
compared:

- the weight and the device of a path, so a group that loses one of two paths with the
  same gateway and labels on different devices looks whole
- the path MTU, the Service SID, and the table a route redirects to
- a bypass push in a private table, because the route listing leaves those tables out

A nexthop object that the kernel does not list, or whose encapsulation does not decode,
is named as unreadable in `actual`. It never passes for a path without labels.

<!-- source: internal/plugins/fib/kernel/drift.go -- checkDriftWhile, checkRouteDrift, unmovedRoutes, compareRoute -->
<!-- source: internal/plugins/fib/kernel/nexthop_object_linux.go -- nexthopManager.dumpAndSync -->
<!-- test: internal/plugins/fib/kernel/nexthop_dump_race_linux_test.go TestListingKeepsAGroupCreatedDuringIt -->
<!-- test: internal/plugins/fib/kernel/drift_beside_commit_test.go TestFIBKernelCommitDoesNotWaitForTheDriftCheck, TestFIBKernelDriftCheckBesideARetire, TestFIBKernelDriftCheckStops -->
<!-- source: internal/plugins/fib/kernel/routepaths.go -- wantedForwarding, pathForwarding, joinPathForwarding -->
<!-- source: internal/plugins/fib/kernel/backend_linux.go -- listZeRoutes, listedForwarding -->
<!-- source: internal/plugins/fib/kernel/nexthop_object_linux.go -- enrichListedRoutesWithNexthops, nexthopForwarding -->
<!-- source: internal/plugins/fib/kernel/mplsdrift.go -- checkLabelDrift, mplsDifferences, unmovedLabels, recordMPLSSwapLocked, errMPLSNotSupported -->
<!-- source: internal/plugins/fib/kernel/mplsentry_linux.go -- listZeMPLSSwaps, installedSwapOf, listMPLSDevices, mplsZoneIndex -->
<!-- test: internal/plugins/fib/kernel/mplsdrift_test.go TestFIBKernelDriftMPLS, TestFIBKernelDriftMPLSUnread, TestFIBKernelDriftIgnoresChangesDuringTheRead, TestFIBKernelDriftMPLSAndIPWiring -->
<!-- test: internal/plugins/fib/kernel/mplsdrift_integration_linux_test.go TestMPLSIntegration_DriftCheck, TestMPLSIntegration_PushDriftOverIPv6 -->
<!-- test: internal/plugins/fib/kernel/routepaths_test.go TestFIBKernelDriftPushLabels, TestFIBKernelDriftPushFormsClean -->
<!-- test: internal/plugins/fib/kernel/routepaths_linux_test.go TestListedForwarding, TestDriftReadsBackWhatTheBackendWrites -->

### Doctor checks

Every label source and the VPP writer answer a runtime doctor check from their
own process, declared in the `DoctorChecks` of the Stage 1 registration they
send, so `ze show doctor` reaches them whether they run in the daemon or
forked:

| Check | Answered by | Reports | Code |
|-------|-------------|---------|------|
| `ldp-label-entries` | LDP | each `mpls-fib` pop or transit swap no writer carried out, with the writer's cause, until a later apply of the same in-label succeeds (remote label bindings flow through `(mpls-fib, label-binding)` and `sysrib`, where FIB failures report `fib-sync-failure`) | `doctor-fib-mpls-no-writer` (error) |
| `rsvp-te-label-entries` | RSVP-TE | each `mpls-fib` transit swap, pop, or private-table facility bypass (`TableID != 0`) a writer refused on apply or a replay did not restore, until a later apply of the same slot succeeds (table-0 ingress LSPs flow through `locrib`/`sysrib`, where FIB failures report `fib-sync-failure`) | `doctor-fib-mpls-no-writer` (error) |
| `ospf-sr-label-entries` | OSPF | each Segment Routing transit swap, pop, or Adj-SID pop of any OSPFv2 instance or OSPFv3 family that no writer carried out: refused on apply, not installed by a replay, or unprogrammable because OSPF runs forked with no event bus (primary SR pushes flow through `locrib` / `routeinstall.Sink` and `sysrib`, including when OSPF runs forked, with FIB failures reported under `fib-sync-failure`) | `doctor-fib-mpls-no-writer` (error) |
| `bgp-epe-label-entries` | `bgp-epe` | each PeerNode SID label no writer installed, a removal no writer carried out, or a label a replay did not restore, until the data plane holds what EPE wants | `doctor-fib-mpls-no-writer` (error) |
| `fib-vpp-label-entries` | `fib-vpp` | label entries or labeled ingress routes installed without their path MTU | `doctor-fib-vpp-mpls-path-mtu` (warning) |
| `fib-vpp-label-entries` | `fib-vpp` | a label route a previous run left that `fib-vpp` could not remove, or a table 0 the writer could not read | `doctor-fib-vpp-mpls-stale-label` (error) |
| `fib-vpp-stale-routes` | `fib-vpp` | an IP route or labeled push a previous run left that `fib-vpp` could not remove, IP tables the writer could not read, or no FIB source to mark routes with (`docs/architecture/fib/fib-vpp-route-ownership.md`) | `doctor-fib-vpp-stale-route` (error) |

The four label sources keep one shared record, `mplsfib.Refusals`: an entry
per data-plane slot (a private-table bypass push by FEC and table, a swap or
pop by in-label) with the writer's cause, cleared when a later apply of the slot
succeeds. A writer's refusal, `fib-kernel`'s included, returns to the source
through the acknowledgement, so the source's check is where it is reported.

Each check lists at most 32 entries or label routes, one finding each, and
counts the rest in one more finding. With no
writer open, `fib-vpp-label-entries` answers no finding: VPP being unreachable
is the vpp component's own report.

<!-- source: internal/plugins/fib/vpp/mplsstale.go -- markStaleLabelsLocked, sweepStaleLabels, reclaimStaleLabelLocked, labelSweepDelay -->
<!-- source: internal/plugins/fib/vpp/mpls.go -- dumpLabelRoutes, delLabelRoute, reservedLabelsMax -->
<!-- source: internal/plugins/fib/vpp/fibvpp.go -- requestLabelReplay, run, newSweepSchedule -->
<!-- source: internal/plugins/fib/vpp/doctor_label.go -- labelEntriesCheckDecl, labelDoctorFindings, staleLabelFindingsLocked -->
<!-- source: internal/plugins/fib/vpp/register.go -- engineRegistration, answerLabelDoctorCheck -->
<!-- source: internal/plugins/ldp/doctor_label.go -- labelDoctorFindings -->
<!-- source: internal/plugins/rsvpte/doctor_label.go -- the rsvp-te-label-entries check -->
<!-- source: internal/plugins/ospf/sr_doctor_label.go -- srLabelEntriesCheckDecl, srLabelDoctorFindings, errSRNoEventBus -->
<!-- source: internal/component/bgp/plugins/epe/epe_doctor_label.go -- labelEntriesCheckDecl, forgetSettledLocked -->
<!-- source: internal/core/mplsfib/refusal.go -- Refusals, Findings -->
<!-- source: internal/core/mplsfib/doctor.go -- CodeDoctorNoWriter -->

`mpls { enabled true; }` under `backend vpp` reaches VPP through the iface
backend's whole-set `ReplaceMPLSInput`: the VPP backend creates table 0, reads
the enabled set back with `MplsInterfaceDump`, enables only what VPP does not
already report, and disables once an interface the set no longer names. The
enable is reference-counted in VPP, which is why it is never sent twice. VPP
also reports the host TAP of an LCP pair as enabled, because linux-cp copies the
interface's state to it, so the backend reads the pairs and never disables
their TAPs. Whenever VPP allocates a fresh `sw_if_index` (in
`finishCreateLocked` and `CreateVLAN`), `clearNewInputFeaturesLocked` queries
`mplsEnabledInterfaces` and clears any residual MPLS input enablement left on a
reused index by an external delete or crash before `ReplaceMPLSInput` runs. LDP
control-plane discovery resolves its Linux socket interface through
`iface.ResolveLinuxControl`, binding the settled `placeOwn` LCP TAP device in
Ze's network namespace on VPP and refusing with `vpp lcp enabled true` when no
LCP pair exists. The kernel backend accepts the set and installs nothing,
because the sysctl already enables the kernel.

<!-- source: internal/plugins/fib/vpp/mplsentry.go -- the VPP label consumer -->
<!-- source: internal/plugins/fib/vpp/mpls.go -- the two S routes, table 0, uniform labels -->
<!-- source: internal/plugins/fib/vpp/register.go -- subscribeFibVPPLabels -->
<!-- source: internal/plugins/iface/vpp/mplsinput.go -- ReplaceMPLSInput -->
<!-- source: internal/plugins/iface/vpp/delete.go -- clearNewInputFeaturesLocked -->
<!-- source: internal/plugins/iface/vpp/lcp_taps.go -- lcpHostTAPs -->
<!-- source: internal/plugins/ldp/register.go -- resolveDiscoveryInterface -->

## Operator surface

`show mpls forwarding` reads the data plane that the accepted config selects
at `interface { backend }`. It reads that data plane's table, never a daemon's
memory. The owner of each data plane registers a reader in
`internal/core/mplsfib` under the backend's name, and the command looks the
reader up by that name, so the command names no FIB plugin:

| Data plane | Reader | What it reads |
|------------|--------|---------------|
| `kernel` | `internal/component/mpls` | The kernel AF_MPLS table (swap, pop), and the IP routes with `rtm_protocol` 250 that carry an MPLS encap (push) |
| `vpp` | `fib-vpp` | VPP MPLS table 0 (swap, pop), and every IP table's routes whose path carries a label stack (push) |

A push row of the kernel reader names the route table of its IP route in
`table-id`, 254 for the main table, because one prefix can be a labeled route in
two tables at once. The reader lists the main table and the tables 1000 to 1999,
which Ze gives to network instances, and leaves out a labeled route of any other
table. Default-table swap and pop rows carry no `table-id` (their label is
looked up in the one kernel label table), while a VRF egress `OpPop` row whose
`LinkIndex` points to a `*netlink.Vrf` master device in `1000..1999`
(`iprule.VRFTables`) reports that VRF's table in `table-id`. The VPP reader
names the VPP table in `table-id` on push rows (`0` included: the one `fib vpp
table-id` names for the main table) and on VRF DEAG `pop` rows whose
`MrPaths[0].TableID` lies in `1000..1999` (`dumpLabelForwarding`), while
default-table swap and pop rows carry no `table-id`.
<!-- source: internal/component/mpls/forwarding_linux.go -- buildLinkMaps, appendMPLSLabelEntries -->
<!-- source: internal/plugins/fib/vpp/mplsforwarding.go -- dumpLabelForwarding, dumpPushForwarding -->
<!-- test: internal/component/mpls/forwarding_linux_test.go TestMPLSForwardingRowsNameTheTable, TestDumpMPLSRoutesVRFPopTableID -->
<!-- test: internal/plugins/fib/vpp/tables_test.go TestMPLSForwardingRowsNameTheTable -->
<!-- test: internal/plugins/fib/vpp/l3vpn_test.go TestVPPL3VPNLabelRoute -->

The rows otherwise have the same shape on both data planes. Under VPP, one Ze entry is
two VPP routes, one per value of the S bit, and the reader shows it as one row
built from the S=1 route. An egress pop has no next hop, because its path is
a lookup in an IP table. A path that fib-vpp writes names no interface, so its
`device` is empty. A path that names one shows VPP's interface name. VPP marks
no route with an owner, so the reader shows every unicast label route with an
unreserved in-label, and every labeled IP route, as Ze's, which is the same
assumption the restart sweep makes.

A reader that cannot read its table refuses with the cause and the fix. Such a
reader is the VPP one when the vpp component has no connection or a dump
fails, or the non-Linux kernel stub. The command also refuses when the build
has no reader for the selected data plane, or when the accepted configuration
cannot be read. It never falls back to the kernel table, and it never answers
an empty table: an empty table would read as "no MPLS routes" on a box where
Ze could not read the table at all. OpenBSD's kernel has MPLS, but Ze does not
read its table.

<!-- source: internal/component/mpls/show_forwarding.go -- configuredDataPlane, readerForDataPlane -->
<!-- source: internal/core/mplsfib/forwarding.go -- RegisterForwardingReader, ForwardingReaderFor, LabelOperation -->
<!-- source: internal/component/mpls/forwarding_linux.go -- the kernel AF_MPLS table reader -->
<!-- source: internal/component/mpls/forwarding_other.go -- the non-Linux refusal -->
<!-- source: internal/plugins/fib/vpp/mplsforwarding.go -- readMPLSForwarding, dumpLabelForwarding, dumpPushForwarding -->

Per-interface MPLS input is enabled through the iface YANG (`mpls { enabled }`,
which sets `net.mpls.conf.<iface>.input`), not through a standalone MPLS module.
The global label-space size is `net.mpls.platform_labels`.

## Trap: unit tests that drive the FIB directly prove nothing about the daemon

The kernel MPLS code was complete and unit-tested while the production path was
broken: labels were dropped in the Loc-RIB, so a labeled-unicast route installed
a plain IP route. The tests drove the FIB backend with a hand-built struct and
never crossed the BGP-to-Loc-RIB boundary where the loss happened. A protocol
feature is not proven until a test enters at the user or wire entry point. The
QEMU integration test is that evidence for the push path; it drives a labeled
change through `processEvent` to a live kernel and asserts push, relabel,
withdraw, and non-clobber of a foreign route.

## Trap: an AF_MPLS entry that reads back proves nothing about forwarding

The kernel accepts a labeled frame only on an interface whose
`net.mpls.conf.<iface>.input` sysctl is set. A table of correct swap and pop
entries therefore forwards nothing on a router that never set it, and a
read-back of the table looks the same either way. So the swap and pop
integration tests inject a labeled frame on the peer end of a veth pair and
read what the kernel sends back: the swapped label stack and the next hop's
hardware address for a swap, the bare inner packet for a pop with a next hop,
and the datagram a local socket receives for an egress pop through loopback.
Each carries a control that injects the same frame with `input` unset and
asserts the kernel forwards nothing. The tests write the sysctl themselves,
because the product writes it through the iface component and the sysctl
plugin, which the FIB package cannot reach.

The testbed also turns reverse path filtering off in its namespace
(`disableReversePathFilter`). A new namespace takes `rp_filter` from the host, so
on a host with strict filtering the egress pop test was red while Ze was right.
The test of the doctor check turns strict filtering on again for itself.

<!-- source: internal/plugins/fib/kernel/mplsframe_integration_linux_test.go -- the veth harness, disableReversePathFilter and the labeled frame -->
<!-- source: internal/plugins/fib/kernel/mplsentry_integration_linux_test.go -- the swap and pop forwarding proofs -->

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| Linux `AF_MPLS` pop routes whose `RTA_OIF` resolves to a VRF master device (`*netlink.Vrf`) strip the bottom MPLS label and perform IPv4/IPv6 FIB lookup in that VRF routing table, whereas `lo` egress pops look up in the main routing table. | https://git.kernel.org/pub/scm/linux/kernel/git/torvalds/linux.git v7.3 net/mpls/af_mpls.c mpls_forward | verified: settled live on Rex Claude Linux kernel 7.4.0-ze by TestMPLSIntegration_L3VPN (1.18s) and test/plugin/ni-l3vpn-dataplane.ci (12.7s and 80/80 QEMU stress) | 2026-12-27 |
| In VPP v26.06 (`mpls_route_add_del`), an EOS=1 MPLS `pop` route whose unicast `FibPath` carries `SwIfIndex = ~0`, `NLabels = 1` (`implicitNullLabel` 3), and `FibPath.TableID = vrfIPTable` acts as a DEAG lookup path that pops the VPN label and routes the inner IPv4/IPv6 packet in VPP IP table `vrfIPTable` when that table exists. | https://github.com/FDio/vpp v26.06 src/vnet/mpls/mpls_api.c vl_api_mpls_route_add_del_t_handler | verified: settled live on Rex Claude VPP v26.06 by TestVPPL3VPNDeployment (9.14s, IPv4/IPv6 DEAG pop and [16001, 80000] VRF push packet proofs) and test/vpp/vpp-ni-l3vpn-dataplane.ci (4.6s and 80/80 stress) | 2026-12-27 |
