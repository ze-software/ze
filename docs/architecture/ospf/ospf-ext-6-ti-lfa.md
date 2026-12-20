# OSPF LFA and TI-LFA fast reroute

Pre-computed loop-free backup next-hops (RFC 5286) and, where no base
alternate exists, a Segment Routing repair label stack along the
post-convergence path. This is a COMPUTE, CARRY-THROUGH and INSTALL feature. RFC
5286 defines no packet.

## Decisions

- **The per-neighbour shortest-path tree is the existing computation re-rooted
  at each neighbour.** No new graph code was written.
  <!-- source: internal/plugins/ospf/spf/lfa.go -- FastRerouteConfig, SRResolver -->
  <!-- source: internal/plugins/ospf/spf/computer.go -- Computer -->
- **Base LFA applies the RFC inequalities strictly**: strict loop-free and
  node-protecting comparisons, downstream measured against the SOURCE optimum
  (Errata 2323, not the alternate's neighbour), the LSInfinity gate, the
  broadcast pseudo-node rules, and the Section 3.6 preference order of
  node-and-link, then node, then link.
- **Multi-area suppression keys off the REAL ABR and ASBR counts and the
  virtual-link state**, not a stub value, so an inter-area or external prefix in
  a leakage topology gets no backup.
  <!-- source: internal/plugins/ospf/spf/lfa_multiarea.go -- suppressLFA -->
- **TI-LFA computes the post-convergence tree on a graph CLONE with the
  protected edge or vertex removed**, then derives P-space and Q-space. A single
  PQ node gives its Prefix-SID. A disjoint pair gives Prefix-SID(P),
  Adj-SID(P to q) and Prefix-SID(destination). The repair leaves on the first next
  hop toward the P-node whose link is known. A borrowed address
  ([ospf-8-spf-rib.md](ospf-8-spf-rib.md), step 4) is never used, because its link can be
  one that RFC 5286 Section 3.5 bars. If P has no other next hop, there is no repair.
  <!-- source: internal/plugins/ospf/spf/tilfa.go -- buildTILFA, tilfaBackup -->
  <!-- test: internal/plugins/ospf/spf/rfc5286_parallel_links_test.go TestTILFANeverTakesABorrowedAddress -->
  <!-- source: internal/plugins/ospf/spf/graph.go -- Graph -->
- **A backup is PER-PRIMARY, never an ECMP sibling.** The route entry carries
  backups parallel to next-hops, the Loc-RIB path carries the backup next-hop
  and repair labels, and sysrib forwards them on a dedicated list. The kernel
  FIB does not program the backup: Linux has no standby multipath member and
  refuses `RTNH_F_LINKDOWN` from userspace, so fib-kernel sends the primary
  path alone and raises `doctor-fib-backup-not-programmed`.
  <!-- source: internal/plugins/fib/kernel/nexthop_linux.go -- buildRichRoute -->
  <!-- source: internal/plugins/ospf/spf/route.go -- RouteEntry -->
  <!-- source: internal/plugins/ospf/sr_tilfa.go -- srRemoteAdjSID -->

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| When a primary link fails, fib-kernel itself rewrites each protected kernel route to its precomputed LFA or TI-LFA backup, repair labels included, on the interface going down, and a hold-down then hands the route back to normal routing. Thomas chose "Ze rewrites" over a standby flag patched into Ze's kernel and over moving routes onto shared kernel next-hop objects | A kernel patch or a primitive only some kernels carry as the takeover mechanism. Sending a backup to the kernel as a multipath member (flagged `RTNH_F_LINKDOWN` or weighted) in steady state. Leaving traffic on a failed link until OSPF reconverges when a backup exists. Moving every route onto next-hop objects as part of this work | plan/release/fixes/spec-fib-lfa-backup-takeover.md | 2026-12-04 |
| Fast-reroute metrics are split by layer: OSPF reports the backups SPF computed as `ze_ospf_fast_reroute_backups_computed{kind}` (renamed from `ze_ospf_fast_reroute_backups_installed`), and fib-kernel reports the backups it holds armed and the takeovers it performed in metrics of its own. Thomas chose "Split by layer" over feeding FIB confirmations back to OSPF | An OSPF metric that claims a backup is installed, armed or forwarding. A new event from a FIB writer back to OSPF to drive a metric. Keeping the name `ze_ospf_fast_reroute_backups_installed` for an SPF count | plan/release/fixes/spec-fib-lfa-backup-takeover.md | 2026-12-04 |

## Constraints on callers

- **The Loc-RIB path equality INCLUDES the backup fields, and the key and
  best-path selection EXCLUDE them.** A backup-only change must re-install so
  the FIB writer sees it, while arbitration stays distance then metric.
  Equality is used only for change detection, never in arbitration, so other
  protocols are unaffected.

## Traps

- **"S is its own P-node, push a local Adj-SID" is DEAD CODE.** Any q adjacent
  to S and in Q-space already satisfies the base-LFA inequality, because E is a
  directly connected primary and the triangle inequality chains through, so base
  LFA preempts it and TI-LFA never runs. The only case where p equals S is a
  one-way link, whose next-hop cannot be resolved. **Every reachable TI-LFA
  Adj-SID repair is therefore a REMOTE Adj-SID**, which requires decoding the
  Extended Link Adj-SIDs of other routers. Do not write the local shortcut.
- **A fake that inverts the production contract hides the whole gap.** The first
  remote-Adj-SID test passed because its fake resolver returned a value for a
  remote router while the production resolver returned none. Drive such a test
  through the REAL resolver over a real LSDB, with negative guards.
- The Section 3.5 costed-out gate compares against `MaxLinkMetric` (0xffff),
  the 16-bit Router-LSA value RFC 6987 Section 3 defines, never the 24-bit
  summary LSInfinity: a link metric cannot reach 0xffffff, so a gate on it
  would let every costed-out neighbour through. The reverse cost is that of the
  neighbour's end of the same link, found by the link's subnet, else by the
  address of the next hop. Where that end is not known, it is the minimum over
  the neighbour's links back to S, as Section 3.5 says, so the neighbour is then
  excluded only when every one of them is costed out. An address alone does not
  name the end while one of the neighbour's ends is unnumbered: the neighbour
  answers there from an address that its other link can carry.
  <!-- source: internal/plugins/ospf/spf/lfa.go -- selectLFA, MaxLinkMetric, reverseLinkCost, reverseEnd, reverseP2PCost -->
- **Gap: an OSPFv3 link always takes that minimum.** The OSPFv3 Router-LSA names
  the far end of each link by its Neighbor Interface ID (RFC 5340 Section A.4.3),
  so Section 3.5 asks for that end's own cost. Ze's OSPFv3 graph drops the ID.
  With parallel links, Ze can therefore use an alternate over a link whose far
  end is costed out.
  <!-- source: internal/plugins/ospf/afstrategy_v6.go -- v6RouterLinks -->
- **A second link to the primary's own neighbour is an alternate, and its
  address does not always differ from the primary's.** An unnumbered neighbour
  answers from one donor address on every link. The primary is therefore
  recognized by address and interface together.
  <!-- source: internal/plugins/ospf/spf/lfa.go -- candLink.isHop -->
- The Section 3.6 "prefer a primary alternate" rule is inert, because no config
  leaf selects it.
